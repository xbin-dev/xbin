package term

// The session DIRECTORY (D73): which live sessions are a user's, per tile,
// with the tab name and the pickers each was opened with. Sessions were
// always owned per user server-side (homeKey); what the browser remembered —
// which ids belong on which tile — lived in its localStorage, so a session
// was reachable only from the browser that opened it and a user switch on
// one browser inherited the previous user's tab list. Now the server answers
// "what are mine here", tells the owner's other browsers when that changes
// (OnChange → a `term` event), and a tab's name lives on the session.

import (
	"slices"
	"sort"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
)

// SessionInfo is one row of the directory (GET /api/xbin/term/sessions).
type SessionInfo struct {
	ID  string `json:"id"`
	Cwd string `json:"cwd"`
	// Tiles: every tile of a session on several (several.go), the first —
	// Cwd's — first, the others sorted; absent for one on a single tile
	Tiles      []string `json:"tiles,omitempty"`
	Net        string   `json:"net"`
	Label      string   `json:"label"`
	Scopes     []Scope  `json:"scopes"`
	GPU        string   `json:"gpu"`
	API        bool     `json:"api"`
	Deployment string   `json:"deployment,omitempty"` // the session's target, echoed (Manager.echoOf); absent: it follows the primary, or has no API
	Name       string   `json:"name"`
	Created    string   `json:"created"`
	LastActive string   `json:"lastActive"`
	Clients    int      `json:"clients"` // sockets attached right now (another browser, a second tab)
	EnvHeld    bool     `json:"envHeld"` // this session holds the tile's persistent layer
	Kind       string   `json:"kind"`    // shell | agent (agent.go, D74)
	VM         bool     `json:"vm"`      // a VM sandbox (vm.go)
	Provider   string   `json:"provider,omitempty"`
	Mode       string   `json:"mode,omitempty"`
	Model      string   `json:"model,omitempty"`     // the agent's current model option, when it exposes one
	Status     string   `json:"status,omitempty"`    // starting | idle | running | waiting_permission | error | exited
	Pending    int      `json:"pending,omitempty"`   // unanswered permission requests
	Questions  int      `json:"questions,omitempty"` // unanswered questions (elicitation.request)
	// NeedsSignin: a session the person's workspace agent started whose
	// coding agent says it is signed out — it waits for its person to sign
	// in, the brief held until they do (signinwait.go, D267)
	NeedsSignin bool `json:"needsSignin,omitempty"`
	// LLM is who serves an agent session's model calls where the workspace
	// has an LLM connector (llmhook.go): "connector" or "own"; absent
	// without one, and until the session's sandbox settled it.
	LLM string `json:"llm,omitempty"`
	// LLMOffered, with LLM "connector": the connector is the CLI's default
	// but nothing holds it there — no rule gives the session the connector
	// alone, and the harness keeps the person's and the project's own
	// providers (opencode), whose config can leave it out. Absent when the
	// rule holds the session to the connector or the harness's connector
	// configuration replaces theirs (codex).
	LLMOffered bool `json:"llmOffered,omitempty"`
	// Partition is what the session acts in on a partitioned tile:
	// "user:<id>" or "global" (partition.go); absent on every other tile.
	Partition string `json:"partition,omitempty"`
	// Purpose is set by xbind only: "signin" for a guided sign-in's shell,
	// which no tab shows (purpose.go); absent on every other session.
	Purpose string `json:"purpose,omitempty"`
	// Origin is set by xbind only: "agent" for a session the person's
	// workspace agent opened for them (delegate.go); absent when they
	// opened it themselves.
	Origin string `json:"origin,omitempty"`
	// Signin is what an agent session signs in with, once its sandbox
	// settled it (signin.go, D230): {source: saved | home | connector |
	// none, id?, name?, why?} — why a saved sign-in of the person's isn't
	// used. Absent before, for a shell, and where xbind keeps no sign-ins.
	Signin *SessionSignin `json:"signin,omitempty"`
	// Home is which home the session mounts, fixed at its start (home.go,
	// D255): {mode: own | fresh, why?, kept?, ask?, choice?, trusted?,
	// unsandboxed?, confined?, trust?, docs} — "home: yours", or "home:
	// fresh here" on a tile whose source its person has not trusted.
	// Absent where xbind decides nothing (no rule wired).
	Home *SessionHome `json:"home,omitempty"`
	// Parent is set by xbind only: the session that started this one as its
	// sub-agent (subagent.go, D345); absent on every other session.
	Parent string `json:"parent,omitempty"`
	// Job is set by xbind only: the scheduled job this session is a run of
	// (D346, GET /agent/jobs/<id>); absent on every other session.
	Job string `json:"job,omitempty"`
	// Restart is the restart that waits for the running turn's end
	// (restartwish.go), Was the sessions this one goes on from in a restart,
	// the newest first (restartmove.go); each absent otherwise.
	Restart  *RestartWish `json:"restart,omitempty"`
	Was      []string     `json:"was,omitempty"`
	personal bool         // a person's session on a partitioned tile, or on several (Personal)
}

// Personal reports a person's session on a partitioned tile — in their
// partition, or in global when it targets a non-primary deployment — or on
// several tiles: its name stays out of every listing but its person's own
// (PD-09).
func (si SessionInfo) Personal() bool { return si.personal }

func (s *Session) info() SessionInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	scopes := s.Scopes
	if scopes == nil {
		scopes = []Scope{}
	}
	si := SessionInfo{
		ID: s.ID, Cwd: s.Cwd, Tiles: s.set().named(), Net: s.Net, Label: s.Label, Scopes: scopes,
		GPU: s.gpu, API: s.api, Name: s.name, Kind: KindShell, VM: s.vm, Purpose: s.purpose, Origin: originOf(s.origin),
		Created:    s.born.UTC().Format(time.RFC3339),
		LastActive: s.hub.LastActive().UTC().Format(time.RFC3339),
		Clients:    s.hub.Clients(), EnvHeld: s.envKey != "",
		Partition: s.part.part, personal: s.part.personal() || s.several(),
	}
	if s.kind == KindAgent {
		si.Signin = s.signinView()
	}
	if st := s.agent; st != nil {
		st.mu.Lock()
		si.Kind, si.Provider, si.Mode, si.Model, si.Status = KindAgent, st.provider.ID, st.mode, st.model, st.status
		si.Job = st.job // a scheduled job's run (D346)
		si.NeedsSignin = st.waitsSigninLocked(s.origin)
		si.Restart, si.Was = st.wishLocked(), st.move.was
		st.mu.Unlock()
		si.LLM, si.LLMOffered = st.llmServes(), st.llmOffered()
		si.Pending = st.perms.Count()
		si.Questions = len(st.drv.PendingElicitations())
		si.Parent = s.parentID()
	}
	return si
}

// sorted returns the live sessions ordered by creation (m.sessions is a map).
func (m *Manager) sorted() []*Session {
	m.mu.Lock()
	sessions := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		sessions = append(sessions, s)
	}
	m.mu.Unlock()
	sort.Slice(sessions, func(i, j int) bool {
		if sessions[i].born.Equal(sessions[j].born) {
			return sessions[i].ID < sessions[j].ID
		}
		return sessions[i].born.Before(sessions[j].born)
	})
	return sessions
}

// ListFor is the directory for one user: their live sessions (all tiles, or
// one when cwd != ""), oldest first — minus the tiles they may no longer open
// a terminal on (`may` is the caller's CanTerminalTile; nil = no filter, for
// an admin listing another user's sessions). Never nil.
func (m *Manager) ListFor(homeKey, cwd string, may func(rel string) bool) []SessionInfo {
	return m.listFor(homeKey, cwd, false, func(s *Session) bool {
		if may == nil {
			return true
		}
		return !slices.ContainsFunc(m.setOf(s).all(), func(t string) bool { return !may(t) }) // the tile's level, not its directory's (sessiondir.go)
	})
}

// ListSeen is ListFor for the reader p, of homeKey's sessions: a session on
// several tiles is there for its person alone (severalBar) — and, named by
// nothing (Personal), for an admin who lists another's sessions, or views
// as them: that it runs, whose it is and on what is an admin's to know.
// several: with cwd, also those that have cwd's tile among their others.
func (m *Manager) ListSeen(p auth.Principal, homeKey, cwd string, several bool, may func(rel string) bool) []SessionInfo {
	return m.listFor(homeKey, cwd, several, func(s *Session) bool {
		switch {
		case s.several():
			return m.severalBar(s, p) == "" || p.Agent == "" && (p.IsAdmin() && homeKey != HomeKey(p) || p.ViewAs())
		case may == nil:
			return true
		}
		return may(m.tileOf(s))
	})
}

func (m *Manager) listFor(homeKey, cwd string, several bool, shown func(*Session) bool) []SessionInfo {
	out := []SessionInfo{}
	for _, s := range m.sorted() {
		if s.homeKey != homeKey || cwd != "" && s.Cwd != cwd && !(several && s.other(cwd) != nil) || !shown(s) {
			continue
		}
		out = append(out, m.row(s))
	}
	return out
}

// List returns session metadata for the status API, ordered by creation time
// (m.sessions is a map, so without sorting the admin view would reshuffle).
func (m *Manager) List() []map[string]any {
	out := []map[string]any{}
	for _, s := range m.sorted() {
		s.mu.Lock()
		row := map[string]any{
			"id": s.ID, "cwd": s.Cwd, "net": s.Net, "clients": s.hub.Clients(),
			"user": s.homeKey, "kind": s.kind, "vm": s.vm,
			"created": s.born.UTC().Format(time.RFC3339),
			"label":   s.Label, "scopes": s.Scopes, "name": s.name,
		}
		s.mu.Unlock()
		if s.purpose != "" { // a guided sign-in's shell (purpose.go)
			row["purpose"] = s.purpose
		}
		if d := m.echoOf(s); d != "" { // the session's target (target.go)
			row["deployment"] = d
		}
		if s.part.personal() { // a person's session on a partitioned tile: no name in an admin's listing (PD-09)
			row["partition"], row["name"] = s.part.part, ""
		}
		if s.several() { // that it runs, whose it is and on what; its name is its person's
			row["tiles"], row["name"] = s.set().named(), ""
		}
		out = append(out, row)
	}
	return out
}

// Rename sets a session's tab name. false = no such session. Empty clears.
// The reserved name, and a guided sign-in's session, are left as they are
// (RenameRefused says why, purpose.go).
func (m *Manager) Rename(id, name string) bool {
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	if s == nil {
		return false
	}
	if ReservedName(name) || s.purpose == PurposeSignin {
		return true
	}
	s.mu.Lock()
	s.name = name
	s.mu.Unlock()
	if s.agent != nil {
		s.agent.titled.Store(false) // a name someone gave it, not its coding agent's title (activity.go)
	}
	m.changed("rename", s)
	return true
}

// Owner reports whose session id is ("" = none) — for the rename gate.
func (m *Manager) Owner(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.sessions[id]; s != nil {
		return s.homeKey
	}
	return ""
}

// mayReattach is the reattach gate: the creator or an admin, and — for a
// non-admin — still terminal-level on the tile (a revoked level closes the
// door to sessions already open there; the session itself lives on until
// killed or reaped). On a partitioned tile (partitioned) an admin has no
// pass into another person's session, nor view-as into any (PD-09). "" =
// allowed, else the refusal. The level is the tile's s is on, never the
// one of the directory it opened in (sessiondir.go).
func (m *Manager) mayReattach(s *Session, p auth.Principal) string {
	if s.several() { // its person's alone, on each of its tiles (several.go)
		why := m.severalBar(s, p)
		if why == "" && p.Component != "" { // a terminal is a person's to sit at: no token attaches, on one tile either
			why = "a terminal is attached to by its person themselves, not with a session's token"
		}
		return why
	}
	return s.mayReattach(p, m.partitioned(s))
}

func (s *Session) mayReattach(p auth.Principal, partitioned bool) string {
	tile := s.onTileOrCwd()
	if partitioned && p.ReadOnly() {
		return viewAsRefusal(tile)
	}
	if s.realHome() && s.homeKey != HomeKey(p) {
		// it has its person's real home: typing there is writing that home
		// (home.go) — on any tile, an admin too
		if p.IsAdmin() {
			return realHomeRefusal
		}
		return "session belongs to another user"
	}
	if s.home.enc != nil && s.homeKey != HomeKey(p) && !partitioned {
		// its home is an encrypted person's — their real home or one of
		// their tile homes, inside their volume: typing there is reading
		// what the encryption keeps from everyone else, an admin included
		// (on a partitioned tile the partition's own refusal below says it)
		if p.IsAdmin() {
			return encHomeRefusal
		}
		return "session belongs to another user"
	}
	if p.IsAdmin() && (!partitioned || s.homeKey == HomeKey(p)) {
		return ""
	}
	if s.homeKey != HomeKey(p) {
		if partitioned && p.IsAdmin() {
			return notYours(tile)
		}
		return "session belongs to another user"
	}
	if !p.CanTerminalTile(tile) {
		return "terminal access to this tile was revoked"
	}
	return ""
}

// changed tells the directory's listeners (the server publishes a `term`
// event to the owner's browsers) that a session was opened, closed or
// renamed. Nil-safe; never called under m.mu.
func (m *Manager) changed(op string, s *Session) {
	if op == "open" {
		m.noteSet(s)
	}
	if m.OnChange != nil {
		if s.several() { // whoever is told asks who may see it (SeveralOf), of a closed one too
			defer m.leave(s)()
		}
		m.OnChange(op, s.homeKey, s.ID, m.tileOf(s)) // announced on its tile (a shell token's events are its tile's)
	}
}
