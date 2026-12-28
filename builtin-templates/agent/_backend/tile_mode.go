// tile_mode.go — tile mode (D342): the same backend started as a TILE'S
// CODING AGENT, "xbin Agent" in the launchers. xbind starts it as an agent
// session's process inside the tile's sandbox, like the other coding agents
// (XBIN_AGENT_MODE=tile, from xbind's own provider catalog), and the process
// is then a third product with the same engine:
//
//   - it serves no HTTP and holds no partition: it is an ACP agent on its
//     own stdin and stdout (tile_rpc.go), for one person, and ends with its
//     session; stderr is the session's text log;
//   - its conversations live in sqlite files of its own, one per ACP
//     session, in the person's home (~/.local/state/xbin-agent/,
//     tile_session.go);
//   - its file and command tools work in the sandbox it runs in, directly —
//     there is no sandbox manager between them;
//   - its model is the workspace's LLM connector, reached with the session's
//     own key (tile_llm.go).
//
// Files: tile_mode.go the entry point, the environment and the state
// folder; tile_rpc.go the ACP agent side (frames, methods); tile_session.go
// one ACP session (its database, engine, turns, cancel, steering);
// tile_updates.go engine events as session/update; tile_tools.go what a
// tool call looks like in ACP, the todo tool, the repair of malformed
// calls; tile_perm.go "Ask before changes" and questions to the person;
// tile_llm.go the connector as the engine's model; tile_prompt.go the
// coding prompt, the environment block and the instruction files;
// tile_local.go the sessions over the local file and command tools;
// tile_several.go a session on several tiles.
//
// Outside tile mode nothing here is reachable.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// tileModeValue is XBIN_AGENT_MODE's value for a tile's coding agent
// (detectWsMode reads it).
const tileModeValue = "tile"

var tileModeOn atomic.Bool

// tileMode: this process is a tile's coding agent.
func tileMode() bool { return tileModeOn.Load() }

// tileMain runs the process as a tile's coding agent and returns its exit
// code: 0 when its client closed stdin (or it was told to stop), 2 when
// it can't start.
func tileMain() int {
	log.SetOutput(os.Stderr) // stdout carries ACP frames and nothing else
	// read (detectWsMode): the commands this agent runs don't inherit it — an
	// agent template built and run in the sandbox would start as a tile agent
	_ = os.Unsetenv(wsModeEnv)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	return tileServe(ctx, os.Stdin, os.Stdout, readTileEnv(os.Getenv))
}

// tileEnv is what a tile agent takes from its environment at start. xbind
// promises the session's sandbox variables (internal/term/sandboxenv.go)
// and the connector's: XBIN_LLM_URL (the OpenAI base, ending in /v1),
// XBIN_LLM_KEY (the session's key), XBIN_LLM_MODEL (the default model's
// id; may be absent) and XBIN_LLM_MODELS (a JSON array of sdk/acp's
// ConnectorModel; may be absent).
type tileEnv struct {
	Home     string // $HOME: the person's home here
	StateDir string // where the sessions' databases live
	// The connector: LLMURL "" means no model is connected.
	LLMURL, LLMKey, LLMModel string
	LLMModels                []acp.ConnectorModel // nil: absent or unreadable — the list is asked for (GET …/models)
	Tile                     string               // XBIN_COMPONENT: the tile's path in the workspace
	Workspace                string               // XBIN_WORKSPACE: the workspace's root as the sandbox sees it
	Deployment               string               // XBIN_DEPLOYMENT: a named deployment the session targets ("" the primary)
	API                      bool                 // XBIN_TOKEN is set: the session has the tile's API; on several tiles, one of theirs
	NoAPI                    []string             // XBIN_TILES: the tiles of a session on several whose API it doesn't have
	// NetNone: the session has no network beyond the model's door — its
	// connector URL is xbind's door on the sandbox gateway, which only a
	// session in network scope none is given (internal/term/llmhook.go).
	NetNone bool
	Shell   string // $SHELL, for the prompt's environment block
	// NoWorkflows: the person switched workflows off for their agents
	// (XBIN_AGENT_WORKFLOWS=off).
	NoWorkflows bool
	// WorkflowWarn, WorkflowMax: what the person set for their workflows'
	// tokens (D418; XBIN_AGENT_WORKFLOW_WARN_TOKENS, …_MAX_TOKENS); 0: not set.
	WorkflowWarn, WorkflowMax int
}

// tileLLMDoorPort is the port of the model's door a session with no
// network reaches the connector through (internal/term/llmhook.go
// llmDoorPort): its URL is the one sign of network scope none the session
// is given.
const tileLLMDoorPort = "4180"

func readTileEnv(getenv func(string) string) tileEnv {
	e := tileEnv{
		Home:       getenv("HOME"),
		LLMURL:     strings.TrimSpace(getenv(acp.ConnectorURLEnv)),
		LLMKey:     getenv(acp.ConnectorKeyEnv),
		LLMModel:   strings.TrimSpace(getenv("XBIN_LLM_MODEL")),
		Tile:       getenv("XBIN_COMPONENT"),
		Workspace:  getenv("XBIN_WORKSPACE"),
		Deployment: getenv("XBIN_DEPLOYMENT"),
		API:        getenv("XBIN_TOKEN") != "",
		Shell:      getenv("SHELL"),
	}
	var tokens map[string]string // a session on several tiles: each one's token ("" without its API)
	if json.Unmarshal([]byte(getenv("XBIN_TILES")), &tokens) == nil {
		for tile, tok := range tokens {
			e.API = e.API || tok != ""
			if tok == "" {
				e.NoAPI = append(e.NoAPI, tile)
			}
		}
		sort.Strings(e.NoAPI)
	}
	e.NoWorkflows = getenv("XBIN_AGENT_WORKFLOWS") == "off"
	e.WorkflowWarn, _ = strconv.Atoi(getenv("XBIN_AGENT_WORKFLOW_WARN_TOKENS"))
	e.WorkflowMax, _ = strconv.Atoi(getenv("XBIN_AGENT_WORKFLOW_MAX_TOKENS"))
	if raw := strings.TrimSpace(getenv("XBIN_LLM_MODELS")); raw != "" {
		var ms []acp.ConnectorModel
		if json.Unmarshal([]byte(raw), &ms) == nil {
			e.LLMModels = []acp.ConnectorModel{} // present, even when empty: no request is made
			for _, m := range ms {
				if strings.TrimSpace(m.ID) != "" {
					e.LLMModels = append(e.LLMModels, m)
				}
			}
		} else {
			log.Printf("xbin agent: XBIN_LLM_MODELS is not a JSON list of models — the connector's list is asked for instead")
		}
	}
	if u, err := url.Parse(e.LLMURL); err == nil && u.Port() == tileLLMDoorPort {
		e.NetNone = true
	}
	state := getenv("XDG_STATE_HOME")
	if state == "" && e.Home != "" {
		state = filepath.Join(e.Home, ".local", "state")
	}
	if state != "" {
		e.StateDir = filepath.Join(state, "xbin-agent")
	}
	return e
}

// tileServe is tileMain over any pair of streams (tests run it over
// pipes): the ACP agent until in ends or ctx does.
func tileServe(ctx context.Context, in io.Reader, out io.Writer, env tileEnv) int {
	if env.StateDir == "" {
		log.Printf("xbin agent: no HOME to keep its sessions in — refusing to start")
		return 2
	}
	if err := os.MkdirAll(env.StateDir, 0o700); err != nil {
		log.Printf("xbin agent: %s: %v — refusing to start", env.StateDir, err)
		return 2
	}
	tileSetup(env)
	tileLocalStart(env) // the file and command tools, here (tile_local.go)
	pruneTileState(env.StateDir, time.Now())
	return newTileServer(ctx, in, out, env).serve()
}

// --- the state folder ---------------------------------------------------------

// What the state folder keeps: a session unused this long goes, and at
// most this many are kept (the newest). Pruned at each start, a bounded
// number at a time; one open in a process (its lock held) is never taken.
const (
	tileKeepFor    = 60 * 24 * time.Hour
	tileKeepCount  = 200
	tilePruneBatch = 64
)

// tileSessionFiles are a session's files in the state folder, by suffix
// after its id (the lock last: it is held while the rest go).
var tileSessionFiles = []string{".db", ".db-journal", ".db-wal", ".db-shm"}

// tileSessionDir is a session's own folder beside its database: the bytes
// of the images its prompts carried (tileBlobs).
func tileSessionDir(state, id string) string { return filepath.Join(state, id+".files") }

// pruneTileState removes old sessions from the state folder: it lists that
// folder alone (and removes a pruned session's own files folder), at most
// tilePruneBatch sessions a start.
func pruneTileState(dir string, now time.Time) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type sess struct {
		id   string
		used time.Time
	}
	var all []sess
	for _, e := range ents {
		id, ok := strings.CutSuffix(e.Name(), ".db")
		if !ok || e.IsDir() || !validTileSessionID(id) {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		all = append(all, sess{id, fi.ModTime()})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].used.After(all[j].used) })
	removed := 0
	for i, s := range all {
		if removed >= tilePruneBatch {
			break
		}
		if i < tileKeepCount && now.Sub(s.used) < tileKeepFor {
			continue
		}
		lockPath := filepath.Join(dir, s.id+".db.engine")
		lock, err := lockTileSession(lockPath)
		if err != nil {
			continue // open somewhere: kept
		}
		for _, suf := range tileSessionFiles {
			_ = os.Remove(filepath.Join(dir, s.id+suf))
		}
		_ = os.RemoveAll(tileSessionDir(dir, s.id))
		_ = os.Remove(lockPath)
		unlockTileSession(lock)
		removed++
	}
}

// errTileSessionBusy: another process holds the session's lock.
var errTileSessionBusy = errors.New("this conversation is open in another session right now — close that one first, or start a new session")

// lockTileSession takes the engine lock of a session's database
// (<db>.engine, owner.go's file) without waiting: a session open in
// another process is refused at once rather than waited for. The engine
// itself is then given no lock path — this lock is its lock — and keeps
// its epoch fence.
func lockTileSession(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err != syscall.EINTR {
			break
		}
	}
	if err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errTileSessionBusy
		}
		return nil, fmt.Errorf("lock %s: %w", filepath.Base(path), err)
	}
	return f, nil
}

func unlockTileSession(f *os.File) {
	if f != nil {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}
}

// validTileSessionID: a session id this agent made ("xa-" and lower-case
// hex), and so a safe file name — session/load takes the id from its
// client.
func validTileSessionID(id string) bool {
	if len(id) < 4 || len(id) > 64 || !strings.HasPrefix(id, "xa-") {
		return false
	}
	for _, c := range id[3:] {
		if !(c >= 'a' && c <= 'f' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}
