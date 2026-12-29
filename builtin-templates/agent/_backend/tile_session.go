// tile_session.go — one ACP session of a tile's coding agent (D342).
//
// A session is a conversation of the engine in a database of its own
// (<state>/<session id>.db, in the person's home): one top-level run, the
// tile class (tile_prompt.go), an engine that owns the file under the
// engine lock (<db>.engine, taken here without waiting) and its epoch
// fence. One database per session, not one per person: xbind starts one
// process per session, and several run at once for one person (two tiles,
// two sessions on one tile) — the engine's lock and fence let exactly one
// process drive a database, so a shared one would stall or fence out
// every process but one.
//
// A prompt is a message queued in the run's inbox; its ACP turn lasts
// until the run rests (idle, done, error, cancelled) with nothing queued
// and nothing works below it (tile_turn.go; the sub-agents' side of the
// protocol is tile_kids.go, and of the files tile_kids_files.go).
// Meanwhile a park for the person is answered through the client: an
// approval in "Ask before changes" by session/request_permission, a
// question (ask_user) by elicitation/create (tile_perm.go). A cancel is
// the engine's interrupt; a steer is one more message queued, which the
// engine delivers at its next step boundary (deliverBoundary) or answers
// in the same turn when it came as the turn was ending (endTurnIfQuiet).
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"mime"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// originTile is runs.origin of a tile session's conversation.
const originTile = "tile"

// The session's modes (D312: working without asking is the default in a
// sandbox).
const (
	tileModeAuto = "auto"
	tileModeAsk  = "ask"
)

// Settings a session keeps in its database.
const (
	setTileRoot  = "tile_root" // the conversation's run id
	setTileID    = "tile_session"
	setTileMode  = "tile_mode"  // auto | ask
	setTileAllow = "tile_allow" // "allow for this session": JSON list of rule keys (tile_perm.go)
	setTilePlan  = "tile_plan"  // the todo list (tile_tools.go)
)

type tileSessKey struct{}

// Test seams, nil in production: tileOpened sees each session as it opens,
// before its engine starts; tileTurnRead sees what a prompt's follower
// (runTurn) read, before it acts on it.
var (
	tileOpened   func(ss *tileSession)
	tileTurnRead func(ss *tileSession, run *Run, waiting bool)
)

// tileSessOf is the session whose engine ctx belongs to (every turn's and
// tool's context derives from its engine's base); nil outside tile mode.
func tileSessOf(ctx context.Context) *tileSession {
	s, _ := ctx.Value(tileSessKey{}).(*tileSession)
	return s
}

type tileSession struct {
	srv   *tileServer
	id    string
	cwd   string
	tiles tileSet // the tiles of a session on several; nil: on one (tile_several.go)
	lock  *os.File
	db    *DB
	ag    *Agent
	eng   *Engine
	root  int64

	kick chan struct{} // the run moved: the turn's loop looks again
	tr   tileTranslator
	mode atomic.Value // string: tileModeAuto | tileModeAsk

	mu        sync.Mutex
	turnOpen  bool
	cancelled bool
	stopNote  string              // the last turn was stopped: what the next prompt says of it (tileStoppedNote)
	cancelCh  chan struct{}       // closed by cancel() (one per turn)
	waiting   map[*tileCall]int64 // requests waiting on the person, and the run each is for
	rules     map[string]bool     // allowed for this session (tile_perm.go)
	models    []tileModel
	closed    bool
	// the system prompt as rendered for this process (tileSystemPrompt) and
	// the MCP servers' section it carries now (refreshMCP)
	basePrompt, mcpBlock string

	files tileFiles      // who read and changed which file (tile_kids_files.go)
	tidy  sync.WaitGroup // commands of an ended sub-agent being stopped
}

func newTileSessionID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "xa-" + hex.EncodeToString(b[:])
}

// --- session/new and session/load ---------------------------------------------------

type tileOpenParams struct {
	SessionID  string            `json:"sessionId"`
	Cwd        string            `json:"cwd"`
	More       []string          `json:"additionalDirectories"` // the other tiles of a session on several
	MCPServers []json.RawMessage `json:"mcpServers"`
}

func (s *tileServer) sessionNew(ctx context.Context, params json.RawMessage) (any, *acp.Error) {
	var p tileOpenParams
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: "bad params: " + err.Error()}
	}
	cwd, aerr := tileCwd(p.Cwd)
	if aerr != nil {
		return nil, aerr
	}
	models, def, err := tilePrefetch(ctx)
	if err != nil {
		return nil, &acp.Error{Code: acp.CodeInternal, Message: err.Error()}
	}
	ss, err := s.open(newTileSessionID(), cwd, true)
	if err != nil {
		return nil, &acp.Error{Code: acp.CodeInternal, Message: err.Error()}
	}
	ss.models = models
	ss.setTiles(tileSetOf(s.env, cwd, p.More))
	ss.basePrompt = tileSystemPrompt(s.env, cwd, ss.tiles)
	cfg := tileConfig(s.env, ss.basePrompt, def)
	run, err := ss.ag.startRunOpts(runOpts{Title: "New session", Hold: true, Cfg: cfg,
		Stamp: runStamp{Visibility: visPrivate, TeamRole: roleViewer, Origin: originTile, TitleSrc: "clip"}})
	if err == nil {
		ss.root = run.ID
		err = errors.Join(ss.db.putSetting(setTileRoot, itoa(run.ID)), ss.db.putSetting(setTileID, ss.id),
			ss.db.putSetting(setTileMode, tileModeAuto))
	}
	if err != nil {
		ss.close()
		return nil, &acp.Error{Code: acp.CodeInternal, Message: "starting the session: " + err.Error()}
	}
	ss.mode.Store(tileModeAuto)
	ss.mcpServers(p.MCPServers) // the session's own (tile_tools.go)
	if aerr := s.register(ss); aerr != nil {
		return nil, aerr
	}
	ss.eng.takeOver()
	return map[string]any{"sessionId": ss.id, "modes": ss.modes(), "configOptions": ss.configOptions()}, nil
}

// errTileNotKept: session/load names a session this home doesn't keep.
func errTileNotKept(id string) *acp.Error {
	return &acp.Error{Code: acp.CodeResourceNotFound,
		Message: fmt.Sprintf("xbin Agent doesn't keep the conversation %q here any more (it keeps the newest %d, for %d days) — start a new session", id, tileKeepCount, int(tileKeepFor.Hours()/24))}
}

func (s *tileServer) sessionLoad(ctx context.Context, params json.RawMessage) (any, *acp.Error) {
	var p tileOpenParams
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: "bad params: " + err.Error()}
	}
	if !validTileSessionID(p.SessionID) {
		return nil, errTileNotKept(p.SessionID)
	}
	if s.session(p.SessionID) != nil {
		return nil, &acp.Error{Code: acp.CodeInvalidRequest, Message: "this session is already open in this agent process"}
	}
	cwd, aerr := tileCwd(p.Cwd)
	if aerr != nil {
		return nil, aerr
	}
	if _, err := os.Stat(filepath.Join(s.env.StateDir, p.SessionID+".db")); err != nil {
		return nil, errTileNotKept(p.SessionID)
	}
	models, _, err := tilePrefetch(ctx)
	if err != nil {
		return nil, &acp.Error{Code: acp.CodeInternal, Message: err.Error()}
	}
	ss, err := s.open(p.SessionID, cwd, false)
	if err != nil {
		return nil, &acp.Error{Code: acp.CodeInternal, Message: err.Error()}
	}
	ss.models = models
	ss.setTiles(tileSetOf(s.env, cwd, p.More))
	ss.tr.quiet = true // what settling the conversation does is said by the replay, in order
	if err := ss.reopen(s.env, cwd, p.MCPServers); err != nil {
		ss.close()
		return nil, &acp.Error{Code: acp.CodeInternal, Message: "reopening the session: " + err.Error()}
	}
	if n := localJobsResumed(ss.db); n > 0 { // what the earlier process left running ended with it (local_exec.go)
		log.Printf("xbin agent: %d job(s) of the earlier process are recorded as ended", n)
	}
	if aerr := s.register(ss); aerr != nil {
		return nil, aerr
	}
	ss.eng.takeOver()
	ss.settle(ctx, 10*time.Second)
	ss.replay()
	return map[string]any{"modes": ss.modes(), "configOptions": ss.configOptions()}, nil
}

// tileCwd checks session/new's cwd (absolute, an existing directory).
func tileCwd(cwd string) (string, *acp.Error) {
	if cwd == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", &acp.Error{Code: acp.CodeInvalidParams, Message: "no cwd"}
		}
		cwd = wd
	}
	if !filepath.IsAbs(cwd) {
		return "", &acp.Error{Code: acp.CodeInvalidParams, Message: "cwd must be an absolute path"}
	}
	if fi, err := os.Stat(cwd); err != nil || !fi.IsDir() {
		return "", &acp.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("cwd %s is not a directory here", cwd)}
	}
	return filepath.Clean(cwd), nil
}

func (s *tileServer) register(ss *tileSession) *acp.Error {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		ss.close()
		return &acp.Error{Code: acp.CodeInternal, Message: "the agent is shutting down"}
	}
	s.sessions[ss.id] = ss
	s.mu.Unlock()
	return nil
}

// open makes a session's engine over its database (made when fresh).
func (s *tileServer) open(id, cwd string, fresh bool) (*tileSession, error) {
	dir := s.env.StateDir
	path := filepath.Join(dir, id+".db")
	lock, err := lockTileSession(path + ".engine")
	if err != nil {
		return nil, err
	}
	db, err := openDB(path)
	if err != nil {
		unlockTileSession(lock)
		if fresh {
			_ = os.Remove(path)
		}
		return nil, fmt.Errorf("opening the session's database: %w", err)
	}
	db.features = false // no projects, CI or usage tables' work here
	ag := &Agent{db: db, repl: newReplRegistry(), toolSem: make(chan struct{}, maxToolsGlobal),
		blobs: tileBlobs{dir: tileSessionDir(dir, id)}, blobCache: newBlobCache(8 << 20), noGateway: true}
	eng := newEngine(db, ag, newTileLLM(), "") // the lock above is its lock
	ss := &tileSession{srv: s, id: id, cwd: cwd, lock: lock, db: db, ag: ag, eng: eng,
		kick: make(chan struct{}, 1), waiting: map[*tileCall]int64{}, rules: map[string]bool{}}
	ss.tr.s = ss
	ss.mode.Store(tileModeAuto)
	eng.base = context.WithValue(eng.base, tileSessKey{}, ss)
	eng.hub.tap = ss.onEvent
	if tileOpened != nil {
		tileOpened(ss)
	}
	return ss, nil
}

// reopen readies a session another process left: its conversation at
// rest, with everything below it (a turn that process was in the middle of
// is cancelled, and what waited in an inbox dropped — nobody's prompt is
// open for it, so nothing goes on before the next one), its
// config renewed for this process (the prompt for this environment, this
// build's profile, the client's MCP servers), its mode and session rules.
func (ss *tileSession) reopen(env tileEnv, cwd string, mcp []json.RawMessage) error {
	root, err := strconv.ParseInt(ss.db.getSetting(setTileRoot), 10, 64)
	if err != nil {
		return fmt.Errorf("the database names no conversation")
	}
	run, err := ss.db.getRun(root)
	if err != nil {
		return err
	}
	ss.root = root
	if _, err := ss.db.q.Exec(`DELETE FROM inbox WHERE run_id=? AND delivered_at=0 AND kind IN ('user','wake','watch','compact','approve','interrupt')`, root); err != nil {
		return err
	}
	const ended = "the agent's process ended before this turn finished"
	if active(run.Status) {
		if _, _, err := ss.db.enqueue(root, inboxCancel, inboxBody{Reason: ended}, ""); err != nil {
			return err
		}
	}
	ss.stopNote = ss.db.getSetting(setTileStopped)
	if words := ss.stopBelowFor(ended); words != "" {
		ss.stopNote = fmt.Sprintf(tileEndedNote, words)
		_ = ss.db.putSetting(setTileStopped, ss.stopNote)
	}
	cfg, err := ss.db.runConfig(root)
	if err != nil {
		return err
	}
	model := cfg.Pick
	ss.basePrompt = tileSystemPrompt(env, cwd, ss.tiles)
	cfg = tileConfig(env, ss.basePrompt, model)
	if old, _ := ss.db.runConfig(root); old.Effort != "" {
		cfg.Effort = old.Effort
	}
	raw, _ := json.Marshal(cfg)
	if _, err := ss.db.q.Exec(`UPDATE runs SET config=? WHERE id=?`, string(raw), root); err != nil {
		return err
	}
	if m := ss.db.getSetting(setTileMode); m == tileModeAsk {
		ss.mode.Store(tileModeAsk)
	}
	ss.loadRules()
	ss.files.load(ss.db, root)
	ss.mcpServers(mcp)
	return nil
}

// close stops the session's engine and lets go of its database.
func (ss *tileSession) close() {
	ss.mu.Lock()
	if ss.closed {
		ss.mu.Unlock()
		return
	}
	ss.closed = true
	if ss.cancelCh != nil && !ss.cancelled {
		ss.cancelled = true
		close(ss.cancelCh)
	}
	ss.mu.Unlock()
	ss.eng.Shutdown(2 * time.Second)
	ss.ag.endSessionMCPServers(ss.root)    // its stdio servers stop with it (mcp_session.go)
	forgetTraceStore(ss.db, 2*time.Second) // the trace of its last calls first (trace_store.go)
	_ = ss.db.sql.Close()
	unlockTileSession(ss.lock)
	ss.srv.mu.Lock()
	if ss.srv.sessions[ss.id] == ss {
		delete(ss.srv.sessions, ss.id)
	}
	ss.srv.mu.Unlock()
}

// --- a prompt and its turn -----------------------------------------------------------

func (ss *tileSession) kickTurn() {
	select {
	case ss.kick <- struct{}{}:
	default:
	}
}

func (ss *tileSession) prompt(ctx context.Context, params json.RawMessage) (any, *acp.Error) {
	var p struct {
		Prompt []acp.ContentBlock `json:"prompt"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: "bad params: " + err.Error()}
	}
	text, files, err := ss.promptInput(ctx, p.Prompt)
	if err != nil {
		return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: err.Error()}
	}
	ss.mu.Lock()
	switch {
	case ss.closed:
		ss.mu.Unlock()
		return nil, &acp.Error{Code: acp.CodeInternal, Message: "the session has ended"}
	case ss.turnOpen:
		ss.mu.Unlock()
		return nil, &acp.Error{Code: acp.CodeInvalidRequest, Message: "a turn is already running in this session — cancel it, or send the message as a steer"}
	}
	ss.turnOpen, ss.cancelled = true, false
	ss.cancelCh = make(chan struct{})
	cancelCh := ss.cancelCh
	body := inboxBody{Text: text, Files: files, Source: "human"}
	body.Stopped = ss.takeStopNote()
	ss.mu.Unlock()
	ss.firstTitle(text)
	ss.refreshMCP(ctx)
	if _, _, err := ss.ag.queue(ss.root, inboxUser, body, ""); err != nil {
		ss.mu.Lock()
		ss.turnOpen = false
		ss.mu.Unlock()
		return nil, &acp.Error{Code: acp.CodeInternal, Message: "queueing the prompt: " + err.Error()}
	}
	ss.kickTurn()
	reason := ss.runTurn(ctx, cancelCh)
	ss.files.keep(ss.db, ss.root)
	return map[string]any{"stopReason": reason}, nil
}

// refreshMCP brings the prompt's MCP section up to date before a turn: a
// discovery (bounded; the turn's own then finds it done) starts the
// session's servers and so reads their instructions, and the
// conversation's config takes the section when it changed — the turn
// reads the config at its start.
func (ss *tileSession) refreshMCP(ctx context.Context) {
	cfg, err := ss.db.runConfig(ss.root)
	if err != nil {
		return
	}
	dctx, cancel := context.WithTimeout(withMCPConversation(ctx, ss.root), 30*time.Second)
	ss.ag.mcpTools(dctx, cfg)
	cancel()
	if analystMode() { // the analyst's instructions are its system prompt alone (tile_analyst.go, D356)
		return
	}
	block := tileMCPBlock(ss.ag.sessionMCPInstructions(ss.root))
	ss.mu.Lock()
	base, same := ss.basePrompt, block == ss.mcpBlock
	ss.mu.Unlock()
	if same {
		return
	}
	tileMCPSecs(base, block) // the prompt's sections, for the trace (trace_sections.go)
	if err := ss.updateConfig(func(c *Config) { c.System = base + block }); err == nil {
		ss.mu.Lock()
		ss.mcpBlock = block
		ss.mu.Unlock()
	}
}

// firstTitle names a conversation by its first prompt until the titler
// names it after its first answer (title.go).
func (ss *tileSession) firstTitle(text string) {
	if t := clip(strings.Join(strings.Fields(text), " "), 80); t != "" {
		_, _ = ss.db.q.Exec(`UPDATE runs SET title=? WHERE id=? AND title_src='clip' AND title='New session'`, t, ss.root)
	}
}

// steer is _session/steering: a message for the running turn, queued for
// its next step boundary. With no turn running it is handed back
// (promptRequired: the client sends it as the next prompt). A question or
// permission request of the conversation's still open is withdrawn: the
// message answers it. A sub-agent's stays: the message isn't for it.
func (ss *tileSession) steer(params json.RawMessage) (any, *acp.Error) {
	var p acp.SteerParams
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: "bad params: " + err.Error()}
	}
	text, files, err := ss.promptInput(ss.srv.ctx, p.Prompt)
	if err != nil {
		return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: err.Error()}
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if !ss.turnOpen || ss.cancelled || ss.closed {
		return map[string]any{"outcome": acp.SteerPromptRequired, "reason": "noRunningTurn"}, nil
	}
	if _, _, err := ss.ag.queue(ss.root, inboxUser, inboxBody{Text: text, Files: files, Source: "human"}, ""); err != nil {
		return nil, &acp.Error{Code: acp.CodeInternal, Message: "queueing the message: " + err.Error()}
	}
	for c, run := range ss.waiting {
		if run == ss.root {
			c.withdraw()
		}
	}
	return map[string]any{"outcome": acp.SteerInjected}, nil
}

// --- a prompt's content --------------------------------------------------------------

// Bounds of a prompt's content: an embedded file's text, an image.
const (
	tilePromptFileMax  = 256 << 10
	tilePromptImageMax = 8 << 20
)

// promptInput is a prompt's blocks as the message the model reads: the
// text, each embedded file under its path, each linked file named with
// where it is (the agent reads it with its tools), each image as a file
// of the conversation (shown to a model that sees images: attach.go).
func (ss *tileSession) promptInput(ctx context.Context, blocks []acp.ContentBlock) (string, []string, error) {
	var parts, files []string
	images := 0
	for _, b := range blocks {
		switch b.Type {
		case "text":
			if strings.TrimSpace(b.Text) != "" {
				parts = append(parts, b.Text)
			}
		case "resource":
			if b.Resource == nil {
				continue
			}
			text := b.Resource.Text
			if len(text) > tilePromptFileMax {
				text = strings.ToValidUTF8(text[:tilePromptFileMax], "") + "\n…(cut — read the rest from the file)"
			}
			parts = append(parts, fmt.Sprintf("Attached %s:\n```\n%s\n```", uriPath(b.Resource.URI), strings.TrimRight(text, "\n")))
		case "resource_link":
			what := orStr(b.Name, filepath.Base(uriPath(b.URI)))
			if b.MimeType != "" {
				what += ", " + b.MimeType
			}
			if b.Size > 0 {
				what += ", " + humanBytes(int(b.Size))
			}
			parts = append(parts, fmt.Sprintf("[Attached file: %s — at %s]", what, uriPath(b.URI)))
		case "image":
			data, err := base64.StdEncoding.DecodeString(b.Data)
			if err != nil || len(data) == 0 || len(data) > tilePromptImageMax {
				parts = append(parts, "[an image was attached that couldn't be read]")
				continue
			}
			images++
			name := "image-" + strconv.Itoa(images) + extFor(b.MimeType)
			f, err := ss.ag.acceptUpload(ctx, ss.root, name, b.MimeType, strings.NewReader(string(data)))
			if err != nil {
				parts = append(parts, "[an image was attached that couldn't be kept: "+err.Error()+"]")
				continue
			}
			files = append(files, f.Path)
		case "audio":
			parts = append(parts, "[an audio clip was attached: this agent can't listen to audio]")
		}
	}
	text := strings.Join(parts, "\n\n")
	if strings.TrimSpace(text) == "" && len(files) == 0 {
		return "", nil, errors.New("the prompt is empty")
	}
	return text, files, nil
}

// uriPath is a file:// URI's path (any other URI as it is).
func uriPath(uri string) string {
	if u, err := url.Parse(uri); err == nil && u.Scheme == "file" {
		return u.Path
	}
	return uri
}

func extFor(mimeType string) string {
	if exts, _ := mime.ExtensionsByType(mimeType); len(exts) > 0 {
		return exts[0]
	}
	return ""
}

// --- modes and options ---------------------------------------------------------------

func (ss *tileSession) currentMode() string {
	m, _ := ss.mode.Load().(string)
	return orStr(m, tileModeAuto)
}

// modes is the session's modes as session/new and session/load answer them.
func (ss *tileSession) modes() acp.SessionModes {
	auto := "Edits the tile's files and runs commands in its sandbox without stopping to ask."
	if ss.tiles != nil {
		auto = "Edits the tiles' files and runs commands in their sandbox without stopping to ask."
	}
	return acp.SessionModes{CurrentModeID: ss.currentMode(), AvailableModes: []acp.ModeEntry{
		{ID: tileModeAuto, Name: "Work without asking", Description: auto},
		{ID: tileModeAsk, Name: "Ask before changes", Description: "Asks you before each file change, each command and each tool that changes something."},
	}}
}

func (ss *tileSession) setMode(params json.RawMessage) (any, *acp.Error) {
	var p acp.SetModeParams
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: "bad params: " + err.Error()}
	}
	if p.ModeID != tileModeAuto && p.ModeID != tileModeAsk {
		return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("no mode %q: %s or %s", p.ModeID, tileModeAuto, tileModeAsk)}
	}
	ss.mode.Store(p.ModeID)
	if err := ss.db.putSetting(setTileMode, p.ModeID); err != nil {
		return nil, &acp.Error{Code: acp.CodeInternal, Message: err.Error()}
	}
	return map[string]any{}, nil
}

// effortChoices are the effort option's values: the model's own, then the
// engine's ladder (llm_effort.go), sent only to a model that reasons.
var effortChoices = []acp.ConfigValue{{Value: effortDefault, Name: "Default", Description: "The model's own"},
	{Value: "none", Name: "None"}, {Value: "minimal", Name: "Minimal"}, {Value: "low", Name: "Low"}, {Value: "medium", Name: "Medium"},
	{Value: "high", Name: "High"}, {Value: "xhigh", Name: "Extra high"}, {Value: "max", Name: "Max"}}

// configOptions is the session's settings: its model (the connector's
// list) and the model's effort.
func (ss *tileSession) configOptions() []acp.ConfigOption {
	cfg, _ := ss.db.runConfig(ss.root)
	models := make([]acp.ConfigValue, 0, len(ss.models))
	for _, m := range ss.models {
		models = append(models, acp.ConfigValue{Value: m.ID, Name: m.Name})
	}
	return []acp.ConfigOption{
		{ID: "model", Name: "Model", Category: "model", Type: "select", CurrentValue: cfg.Pick, Options: models},
		{ID: "effort", Name: "Effort", Category: "thought_level", Type: "select", CurrentValue: orStr(cfg.Effort, effortDefault), Options: effortChoices},
	}
}

func (ss *tileSession) setConfig(params json.RawMessage) (any, *acp.Error) {
	var p acp.SetConfigParams
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: "bad params: " + err.Error()}
	}
	switch p.ConfigID {
	case "model":
		if aerr := ss.pickModel(p.Value); aerr != nil {
			return nil, aerr
		}
	case "effort":
		if p.Value != effortDefault && effortRank(p.Value) < 0 {
			return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("no effort %q", p.Value)}
		}
		if err := ss.updateConfig(func(c *Config) { c.Effort = p.Value }); err != nil {
			return nil, &acp.Error{Code: acp.CodeInternal, Message: err.Error()}
		}
	default:
		return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("no option %q: model or effort", p.ConfigID)}
	}
	return map[string]any{"configOptions": ss.configOptions()}, nil
}

func (ss *tileSession) setModel(params json.RawMessage) (any, *acp.Error) {
	var p struct {
		ModelID string `json:"modelId"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: "bad params: " + err.Error()}
	}
	if aerr := ss.pickModel(p.ModelID); aerr != nil {
		return nil, aerr
	}
	return map[string]any{}, nil
}

// pickModel sets the session's model (from the next model call on).
func (ss *tileSession) pickModel(id string) *acp.Error {
	if !tileHasModel(ss.models, id) {
		return &acp.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("the connector offers no model %q", id)}
	}
	if err := ss.updateConfig(func(c *Config) { c.Pick, c.Model = id, id }); err != nil {
		return &acp.Error{Code: acp.CodeInternal, Message: err.Error()}
	}
	return nil
}

// updateConfig changes the conversation's config (read by the engine at
// each turn's start).
func (ss *tileSession) updateConfig(f func(*Config)) error {
	return ss.eng.fenced(func(t *DB) error {
		cfg, err := t.runConfig(ss.root)
		if err != nil {
			return err
		}
		f(&cfg)
		raw, err := json.Marshal(cfg)
		if err != nil {
			return err
		}
		_, err = t.q.Exec(`UPDATE runs SET config=? WHERE id=?`, string(raw), ss.root)
		return err
	})
}
