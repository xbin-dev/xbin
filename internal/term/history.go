package term

// AGENT SESSION HISTORY: an agent session's transcript outlives it. When the
// session ends (or the daemon stops), its event log and a little metadata are
// written to data/agent-history/<user>/<tile>/<id>.json — per user and per
// tile, like the prefs store (its whole log is kept beside it as it goes,
// <id>.events/: agentkept.go) — so a finished conversation can be read back
// (GET /agent/history/{id}/events renders it exactly like a live one) and,
// where the agent advertised loadSession, reopened (POST /term/sessions with
// resume:<id> → session/load). Retention keeps the newest historyKeep per
// tile; a resumed session supersedes the entry it reopened. A session that
// never took a prompt (an eager-created tab closed unused) is not kept.
// History stays per tile, whichever deployment a session targeted: it is a
// conversation about the tile's one work tree. Each entry names its
// session's target deployment, when it had one, in `deployment`.
//
// On a partitioned tile a person's session is their partition's, and so is
// its history (PD-22): data/agent-history/.partitions/<pkey>/<TileKey>/,
// keyed by the person's partition id — a person deleted and recreated
// under the same id never reads the old one's — and deleted with the
// partition (a mode switch: WipePartitionTile). The routes below merge it
// with the person's own (partitionHistoryRoot) — never for an admin viewing
// as them (HistoryScope.ViewAs).

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/util"
)

// HistoryScope is whose past agent sessions a history call reads: Home's
// own (their home key, HomeKey) and, unless ViewAs, their partition history
// (partitionHistoryRoot). ViewAs is an admin viewing as the person (a
// read-only principal): view-as never opens a partition (PD-08), nor its
// history (PD-09).
type HistoryScope struct {
	Home   string
	ViewAs bool
	// notSeveral keeps out the past sessions on several tiles: they are
	// their person's alone, read signed in as themselves (severalhist.go).
	notSeveral bool
}

// HistoryOf is p's history scope.
func HistoryOf(p auth.Principal) HistoryScope {
	return HistoryScope{Home: HomeKey(p), ViewAs: p.ViewAs(), notSeveral: p.ViewAs() || p.Agent != "" || p.Component != ""} // a preview reads the person's own history (D234)
}

// OwnHistory is home's scope as the person themselves.
func OwnHistory(home string) HistoryScope { return HistoryScope{Home: home} }

const (
	historyKeep    = 20 // past sessions kept per (user × tile), runs of scheduled jobs aside
	historyKeepJob = 10 // runs kept per scheduled job (D346)

	historyKeepSeveral = 40 // past sessions on several tiles kept per person
)

// HistoryMeta is one past session (GET /api/xbin/agent/history).
type HistoryMeta struct {
	ID  string `json:"id"`
	Cwd string `json:"cwd"`
	// Tiles: every tile of a session on several (several.go), the first —
	// Cwd's — first; absent for one on a single tile
	Tiles        []string `json:"tiles,omitempty"`
	Provider     string   `json:"provider"`
	Mode         string   `json:"mode,omitempty"`
	Name         string   `json:"name,omitempty"`
	Created      string   `json:"created"`
	Ended        string   `json:"ended"`
	Turns        uint64   `json:"turns"`
	Preview      string   `json:"preview,omitempty"`      // the first prompt, one line
	ACPSessionID string   `json:"acpSessionId,omitempty"` // the agent's own id for it
	Loadable     bool     `json:"loadable"`               // the agent can reopen it (resume)
	Deployment   string   `json:"deployment,omitempty"`   // the session's named target (D127p); absent: it followed the primary
	// Origin is "agent" for a session the person's workspace agent opened
	// (delegate.go); Agent names that component (kept in the file only).
	Origin string `json:"origin,omitempty"`
	Agent  string `json:"agent,omitempty"`
	// Signin: the session ran on its person's saved sign-in (D230). Its
	// transcript holds whatever its tools printed, so it is the person's
	// alone: an admin viewing as them reads neither it nor its first prompt
	// (ErrSigninHistory), as with the live session.
	Signin bool `json:"signin,omitempty"`
	// Home is "fresh" for a session that ran on its tile's fresh home
	// (D255, home.go) — "copy" for one that ran on D245's copy, whose layer
	// became that home: its coding agent's own session files are there, so
	// a resume stays on it. Absent: the real home.
	Home string `json:"home,omitempty"`
	// HomeKept is where that home was kept (resumehome.go, D271): "plain",
	// or "encrypted:<instance>" — its coding agent's own copy of the
	// conversation is there. Absent before D271, and where no store decided
	// it. Kept in the file only: the routes leave it out.
	HomeKept string `json:"homeKept,omitempty"`
	// Parent is the session that started this one as its sub-agent, and
	// Label the words it was given (D345, subagent.go); absent otherwise.
	Parent string `json:"parent,omitempty"`
	// ResumeGone is never kept: the routes say with it why a resume would
	// not find the coding agent's copy of the conversation now
	// (Manager.ResumeGone).
	ResumeGone string `json:"resumeGone,omitempty"`
	// Job: the scheduled job the session was a run of (D346). A job's runs
	// are kept apart from the person's own sessions: historyKeepJob of each
	// job, never pushing theirs out.
	Job string `json:"job,omitempty"`
}

// ErrSigninHistory refuses an admin viewing as a person on a past session
// that ran on the person's saved sign-in.
var ErrSigninHistory = errors.New("viewing as someone opens no past session that ran on their saved sign-in")

// ErrEncHomeHistory refuses an admin viewing as a person on a past session
// whose home was kept encrypted for that person (HistoryMeta.HomeKept: their
// home, or their home on the tile). Live, viewing as someone opens no such
// session (viewAsBarred): what it shows is theirs — and its transcript,
// kept whole beside its entry (agentkept.go), is what it showed.
var ErrEncHomeHistory = errors.New("viewing as someone opens no past session whose home was kept encrypted for them")

// encKept reports a past session whose home was kept encrypted.
func encKept(meta HistoryMeta) bool { return strings.HasPrefix(meta.HomeKept, homeKeptEnc) }

// ViewAsBarsHistory reports a refusal of someone viewing as a person on a
// past session that is the person's alone (the routes answer 403).
func ViewAsBarsHistory(err error) bool {
	return errors.Is(err, ErrSigninHistory) || errors.Is(err, ErrEncHomeHistory)
}

type historyFile struct {
	Meta   HistoryMeta   `json:"meta"`
	Events []agent.Event `json:"events"`
}

func (m *Manager) historyRoot(homeKey string) string {
	return filepath.Join(m.Root, "data", "agent-history", homeKey)
}

func (m *Manager) historyDir(homeKey, cwd string) string {
	return filepath.Join(m.historyRoot(homeKey), util.CompKey(cwd))
}

// partitionHistoryRoot is h's partition history root: their partition
// id's; "" while they have none, for view-as, or with no hook installed.
// h.Home is the person's id (validated ids are their own home keys).
func (m *Manager) partitionHistoryRoot(h HistoryScope) string {
	if m.PersonPartitionKey == nil || h.Home == ownerHomeKey || h.ViewAs {
		return ""
	}
	if key := m.PersonPartitionKey(h.Home); key != "" {
		return filepath.Join(m.Root, "data", "agent-history", partHistoryDir, key)
	}
	return ""
}

// sessionHistoryDir is where s's transcript goes: its partition's on a
// partitioned tile, else its person's own per tile.
func (m *Manager) sessionHistoryDir(s *Session) string {
	if s.several() { // a place of their own (severalhist.go)
		return m.severalHistoryDir(s.homeKey, s.partKey())
	}
	if s.part.key != "" {
		return filepath.Join(m.Root, "data", "agent-history", partHistoryDir, s.part.key, util.TileKey(s.part.tile))
	}
	return m.historyDir(s.homeKey, s.Cwd)
}

// saveHistoryEntry persists a session's transcript and meta: saveHistory
// (agentkept.go), when the session ends (agentPump) and on shutdown
// (FlushAgents). It reports whether it saved one.
func (m *Manager) saveHistoryEntry(s *Session) bool {
	st := s.agent
	if st == nil {
		return false
	}
	evs, _ := st.log.Since(0)
	st.mu.Lock()
	turns, prov, mode, acpID, loadable, resumed := st.turn, st.provider.ID, st.mode, st.acpID, st.loadable, st.resumed
	st.mu.Unlock()
	if turns == 0 {
		return false // never prompted: nothing worth keeping
	}
	s.mu.Lock()
	name, born := s.name, s.born
	s.mu.Unlock()
	f := historyFile{Meta: HistoryMeta{
		ID: s.ID, Cwd: s.Cwd, Tiles: s.set().named(), Provider: prov, Mode: mode, Name: name,
		Created: born.UTC().Format(time.RFC3339), Ended: time.Now().UTC().Format(time.RFC3339),
		Turns: turns, Preview: firstPrompt(evs), ACPSessionID: acpID, Loadable: loadable && acpID != "",
		Deployment: s.target.Deployment, Origin: originOf(s.origin), Agent: s.origin,
		Signin: s.carriesSignin(), Home: s.historyHome(), HomeKept: s.homeKept(), Parent: s.parentID(), Job: st.job,
	}, Events: evs}
	dir := m.sessionHistoryDir(s)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		slog.Warn("agent history: mkdir", "id", s.ID, "err", err)
		return false
	}
	bts, _ := json.Marshal(f)
	if err := fsutil.WriteFileAtomic(filepath.Join(dir, s.ID+".json"), bts, 0o644); err != nil {
		slog.Warn("agent history: save", "id", s.ID, "err", err)
		return false
	}
	if resumed != "" && resumed != s.ID { // this session continued that one: one entry, not two
		_ = m.DeleteHistory(OwnHistory(s.homeKey), resumed)
	}
	m.pruneHistory(dir)
	return true
}

// firstPrompt is the transcript's first user line, for the listing.
func firstPrompt(evs []agent.Event) string {
	for _, e := range evs {
		if e.Type != agent.EvMessageDelta {
			continue
		}
		var d struct {
			Role, Text  string
			Attachments []agent.AttachmentInfo
		}
		if json.Unmarshal(e.Data, &d) != nil || d.Role != "user" {
			continue
		}
		line := strings.TrimSpace(d.Text)
		if line == "" && len(d.Attachments) > 0 { // a prompt of files only: name them
			names := make([]string, len(d.Attachments))
			for i, a := range d.Attachments {
				names[i] = a.Name
			}
			line = "[" + strings.Join(names, ", ") + "]"
		}
		if i := strings.IndexByte(line, '\n'); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		if len(line) > 120 {
			line = line[:120] + "…"
		}
		return line
	}
	return ""
}

// readHistoryMeta reads a past session's meta — the file's head: saveHistory
// writes {"meta":…,"events":[…]} in that order, so listing a tile's twenty
// sessions reads twenty metas, not twenty transcripts of up to 8 MiB each
// (D130). A file with its events first still reads, the slow way.
func readHistoryMeta(path string) (HistoryMeta, bool) {
	f, err := os.Open(path)
	if err != nil {
		return HistoryMeta{}, false
	}
	defer f.Close()
	return historyMetaFrom(f)
}

func historyMetaFrom(r io.Reader) (HistoryMeta, bool) {
	dec := json.NewDecoder(r)
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return HistoryMeta{}, false
	}
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return HistoryMeta{}, false
		}
		if k != "meta" {
			var skip json.RawMessage
			if dec.Decode(&skip) != nil {
				return HistoryMeta{}, false
			}
			continue
		}
		var meta HistoryMeta
		if dec.Decode(&meta) != nil || meta.ID == "" {
			return HistoryMeta{}, false
		}
		return meta, true
	}
	return HistoryMeta{}, false
}

// ListHistory is a user's past sessions, newest first — all tiles, or one
// when cwd != "" — minus the tiles they may no longer open a terminal on
// (`may` as in ListFor; nil = no filter). Never nil.
func (m *Manager) ListHistory(h HistoryScope, cwd string, may func(rel string) bool) []HistoryMeta {
	return m.ListHistoryOf(h, cwd, false, may)
}

// ListHistoryOf is ListHistory; several: with cwd, also the sessions on
// several tiles that had cwd's among their others.
func (m *Manager) ListHistoryOf(h HistoryScope, cwd string, several bool, may func(rel string) bool) []HistoryMeta {
	out := []HistoryMeta{}
	type dir struct{ path, cwd string } // cwd: only entries of that cwd (a partition dir holds its tile's sub-paths too)
	var dirs []dir
	part := m.partitionHistoryRoot(h)
	if cwd != "" {
		dirs = []dir{{path: m.historyDir(h.Home, cwd)}}
		if part != "" {
			tile := cwd
			if m.TilePartitioned != nil {
				if t, on := m.TilePartitioned(cwd); on {
					tile = t
				}
			}
			dirs = append(dirs, dir{filepath.Join(part, util.TileKey(tile)), cwd})
		}
		for _, d := range m.severalHistoryDirs(h) { // the entry says which tiles
			dirs = append(dirs, dir{d, cwd})
		}
	} else {
		for _, root := range []string{m.historyRoot(h.Home), part} {
			if root == "" {
				continue
			}
			ents, _ := os.ReadDir(root)
			for _, e := range ents {
				if e.IsDir() && !(h.notSeveral && e.Name() == severalHistoryDirName) {
					dirs = append(dirs, dir{path: filepath.Join(root, e.Name())})
				}
			}
		}
	}
	for _, d := range dirs {
		ents, _ := os.ReadDir(d.path)
		for _, e := range ents {
			if !strings.HasSuffix(e.Name(), ".json") {
				continue
			}
			meta, ok := readHistoryMeta(filepath.Join(d.path, e.Name()))
			if !ok || (may != nil && !m.HistoryMay(meta, may)) || d.cwd != "" && meta.Cwd != d.cwd && !(several && slices.Contains(meta.Tiles, d.cwd)) {
				continue
			}
			if h.ViewAs && (meta.Signin || encKept(meta)) {
				meta.Preview = "" // listed, as its live row was; nothing of what was said in it
			}
			out = append(out, meta)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Ended > out[j].Ended })
	return out
}

// historyPath finds a past session's file by id across the user's tiles:
// their own history, then their partition history (partitionHistoryRoot) —
// fromPart says it is the latter.
func (m *Manager) historyPath(h HistoryScope, id string) (path string, fromPart bool, err error) {
	if id == "" || strings.ContainsAny(id, "/\\.") { // ids are hex tokens
		return "", false, ErrNoSession
	}
	for i, root := range []string{m.historyRoot(h.Home), m.partitionHistoryRoot(h)} {
		if root == "" {
			continue
		}
		if matches, _ := filepath.Glob(filepath.Join(root, "*", id+".json")); len(matches) > 0 {
			if h.notSeveral && filepath.Base(filepath.Dir(matches[0])) == severalHistoryDirName {
				return "", false, ErrNoSession
			}
			if h.ViewAs { // never a session that ran on the person's saved sign-in — meta, transcript or removal
				if meta, ok := readHistoryMeta(matches[0]); !ok {
					return "", false, ErrNoSession
				} else if meta.Signin {
					return "", false, ErrSigninHistory
				} else if encKept(meta) { // nor one whose home was kept encrypted for them, as live
					return "", false, ErrEncHomeHistory
				}
			}
			return matches[0], i == 1, nil
		}
	}
	return "", false, ErrNoSession
}

// HistoryMeta is one past session's meta alone (the file's head).
func (m *Manager) HistoryMeta(h HistoryScope, id string) (HistoryMeta, error) {
	meta, _, err := m.historyMetaFrom(h, id)
	return meta, err
}

// historyMetaFrom is HistoryMeta, and whether the entry is partition
// history (historyPath).
func (m *Manager) historyMetaFrom(h HistoryScope, id string) (HistoryMeta, bool, error) {
	path, fromPart, err := m.historyPath(h, id)
	if err != nil {
		return HistoryMeta{}, false, err
	}
	meta, ok := readHistoryMeta(path)
	if !ok {
		return HistoryMeta{}, false, ErrNoSession
	}
	return meta, fromPart, nil
}

// ReadHistory is one past session: its meta and full transcript.
func (m *Manager) ReadHistory(h HistoryScope, id string) (HistoryMeta, []agent.Event, error) {
	path, _, err := m.historyPath(h, id)
	if err != nil {
		return HistoryMeta{}, nil, err
	}
	bts, err := os.ReadFile(path)
	if err != nil {
		return HistoryMeta{}, nil, ErrNoSession
	}
	var f historyFile
	if err := json.Unmarshal(bts, &f); err != nil {
		return HistoryMeta{}, nil, err
	}
	if f.Events == nil {
		f.Events = []agent.Event{}
	}
	return f.Meta, f.Events, nil
}

// DeleteHistory removes a past session.
func (m *Manager) DeleteHistory(h HistoryScope, id string) error {
	path, _, err := m.historyPath(h, id)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	m.removeKept(keptDirOf(path)) // its kept log (agentkept.go)
	m.traceDrop(path)             // what its session sent its model goes with it (llmtrace.go, D354)
	return nil
}

// pruneHistory keeps the newest historyKeep entries in a tile's dir — and,
// apart from them, the newest historyKeepJob runs of each scheduled job
// (D346): a job that runs every quarter of an hour never pushes its
// person's own sessions out.
func (m *Manager) pruneHistory(dir string) {
	ents, _ := os.ReadDir(dir)
	type ent struct{ path, ended string }
	groups := map[string][]ent{} // "" the person's own; a job's id its runs
	names := map[string]bool{}
	for _, e := range ents {
		names[e.Name()] = true
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if meta, ok := readHistoryMeta(p); ok {
			groups[meta.Job] = append(groups[meta.Job], ent{p, meta.Ended})
		}
	}
	for job, all := range groups {
		keep := historyKeep
		if filepath.Base(dir) == severalHistoryDirName {
			keep = historyKeepSeveral
		}
		if job != "" {
			keep = historyKeepJob
		}
		sort.Slice(all, func(i, j int) bool { return all[i].ended > all[j].ended })
		for _, e := range all[min(len(all), keep):] {
			_ = os.Remove(e.path)
			delete(names, filepath.Base(e.path))
			m.traceDrop(e.path) // its session's kept requests with it (llmtrace.go, D354)
		}
	}
	m.sweepKept(dir, names) // the pruned entries' kept logs, and any left without an entry (agentkept.go)
}

// FlushAgents persists every live agent session — on shutdown, so an
// update/restart turns open conversations into history, not losses — and
// drops what each keeps outside its sandbox: the private snapshot dir and,
// with isolation off, the attachments and door directories (the agent
// hosts go with xbind, and the sessions' own teardown will not run).
func (m *Manager) FlushAgents() {
	defer m.CloseTraceReaders() // past sessions' trace readers end with xbind (tracehist.go)
	defer m.CloseAnalyses()     // and, first, the analyses' hidden sessions (analysis.go, D356)
	for _, s := range m.sorted() {
		if s.agent != nil {
			m.traceClose(s, m.saveHistory(s)) // its kept requests with it (llmtrace.go)
			s.agent.snap.discard(2 * time.Second)
			if s.agent.attachDir != "" {
				_ = os.RemoveAll(s.agent.attachDir)
			}
			if s.agent.doorDir != "" { // the door's socket directory (agentdoor.go)
				_ = os.RemoveAll(s.agent.doorDir)
			}
		}
	}
}
