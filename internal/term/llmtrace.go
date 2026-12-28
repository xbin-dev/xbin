package term

// llmtrace.go — an agent session's model requests through the workspace's
// LLM connector, kept for its person's "Diagnose context" (D354;
// internal/agenttrace keeps them, sealed). What term does of it:
//
//   - attribution: a session's id exists before its LLM key is minted, and
//     the key names it (KeyGrant.Session): every call made with the key is
//     that session's, a sub-agent's are its own;
//   - the switch, decided when the session starts: the workspace's policy
//     (the connector's sessions.keep), the person's preference
//     (agent prefs keepRequests) — off, nothing of the session is kept,
//     and its connector notice says so; xbin Agent's calls are kept by its
//     own engine, never here;
//   - where: beside the session's history entry — the same path under
//     data/agent-trace/ that the entry has under data/agent-history/ — and
//     deleted with it: an entry deleted, pruned past the newest N,
//     superseded by its resume, a partition wiped, a person deleted;
//   - who reads (ConnectorTraceAdmit): the session's own person, signed in
//     as themselves — never an admin's pass, never view-as, never a tile's
//     or a session's credential.

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// LLMCapture is the keeping of agent sessions' model requests (boot wires
// internal/agenttrace's Store). nil ⇒ nothing is kept.
type LLMCapture interface {
	// Open begins keeping a new session's calls; an error: nothing is
	// kept of it (no vault to seal them with).
	Open(s TraceSession) error
	// Close ends it: kept says its history entry was saved (else what was
	// kept goes too); title is its name then.
	Close(id, title string, kept bool)
	// Drop deletes what is kept of session id at path.
	Drop(id, path string)
	// Forget forgets every capture under dir, which the caller removes.
	Forget(dir string)
	// SetPerson turns keeping user's running sessions' calls on or off.
	SetPerson(user string, on bool)
	// Admit decides, against the capture's own header, whether p may read
	// session id's (path: an ended session's file); asked last.
	// ErrTraceNotKept (wrapped) when nothing is kept; any other error
	// refuses p.
	Admit(p auth.Principal, id, path string) error
}

// TraceSession is a session whose calls are to be kept (agenttrace's
// Session).
type TraceSession struct {
	ID, Path                     string
	User                         string // the connector's name of its person (llmOwner for the root token)
	Provider, Name, Tile, Parent string
	ToolCall                     string
	Created                      time.Time
}

// LLMSessionMinter is an LLMConnector that names the session a key is
// minted for (KeyGrant.Session). One that doesn't (Mint alone) mints keys
// whose calls are attributed to no session, and kept for none.
type LLMSessionMinter interface {
	MintFor(session, user, tile, deployment, label string, refused func(status int, code, message string)) (token string, revoke func(), err error)
}

// TraceHook is the Manager's share of keeping sessions' requests: what
// boot wires.
type TraceHook struct {
	// LLMCapture keeps sessions' model requests (nil: none).
	LLMCapture LLMCapture
	// KeepRequests answers a person's preference (agent prefs
	// keepRequests; nil or "": on, the default).
	KeepRequests func(userID string) bool
}

// The capture's directory, beside the history's.
const (
	historyTree = "agent-history"
	traceTree   = "agent-trace"
	traceExt    = ".trace"
)

// tracePathOf is where the capture of the history entry at histPath (a
// .json under data/agent-history) lives: the same path under
// data/agent-trace.
func (m *Manager) tracePathOf(histPath string) string {
	data := filepath.Join(m.Root, "data")
	rel, err := filepath.Rel(filepath.Join(data, historyTree), histPath)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return ""
	}
	return filepath.Join(data, traceTree, strings.TrimSuffix(rel, ".json")+traceExt)
}

// traceDirOf is the capture directory beside history directory dir: a
// directory INSIDE the history tree — never the tree's own root, whose
// twin is everyone's captures (traceRemoveDir removes what this names).
func (m *Manager) traceDirOf(dir string) string {
	data := filepath.Join(m.Root, "data")
	rel, err := filepath.Rel(filepath.Join(data, historyTree), dir)
	if err != nil || rel == "." || rel == "" || !filepath.IsLocal(rel) {
		return ""
	}
	return filepath.Join(data, traceTree, rel)
}

// keepsRequests decides whether a new agent session of prov's on rel keeps
// its model requests, and why not ("" it does).
func (m *Manager) keepsRequests(o openOpts, prov *agentProv) string {
	switch {
	case m.LLMCapture == nil:
		return "not kept here"
	case prov == nil || prov.id == sdkacp.XbinAgentID:
		return "xbin Agent keeps its own" // its engine's capture (the agent template)
	case o.llm == nil || o.llm.token == "":
		return "not on the connector"
	case !o.llm.offer.Keep:
		return "the workspace keeps none"
	case m.KeepRequests != nil && !m.KeepRequests(o.userID):
		return "you switched keeping them off"
	}
	return ""
}

// agentProv is what keepsRequests needs of a provider.
type agentProv struct{ id, name string }

// traceOpen begins keeping s's model requests, when it keeps them: said
// in its connector notice (llmHello) either way.
func (m *Manager) traceOpen(o openOpts, s *Session, prov agentProv) {
	st := s.agent
	why := m.keepsRequests(o, &prov)
	if why == "" {
		err := m.LLMCapture.Open(TraceSession{ID: s.ID, Path: m.tracePathOf(filepath.Join(m.sessionHistoryDir(s), s.ID+".json")),
			User: llmUser(o), Provider: prov.id, Name: prov.name, Tile: m.tileOf(s), Parent: s.parentID(), Created: s.born})
		if err != nil {
			why = "this workspace has no vault to seal them with"
			slog.Debug("agent session: its model requests are not kept", "id", s.ID, "err", err)
		}
	}
	if st.llm != nil {
		st.llm.mu.Lock()
		st.llm.keeps, st.llm.keepWhy = why == "", why
		st.llm.mu.Unlock()
	}
}

// keepNote is what the session's connector notice says of its requests.
func (l *llmSession) keepNote() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case l.keeps:
		return " Its model requests are kept, sealed, for your Diagnose context (yours alone; Settings, Coding agents)."
	case l.keepWhy == "you switched keeping them off" || l.keepWhy == "the workspace keeps none":
		return " Its model requests are not kept for Diagnose context: " + l.keepWhy + "."
	}
	return ""
}

// traceClose ends s's capture with its history entry (saved: one was).
func (m *Manager) traceClose(s *Session, saved bool) {
	if m.LLMCapture == nil || s.agent == nil || s.agent.llm == nil {
		return
	}
	l := s.agent.llm
	l.mu.Lock()
	keeps := l.keeps
	l.keeps = false
	l.mu.Unlock()
	if !keeps {
		return
	}
	s.mu.Lock()
	name := s.name
	s.mu.Unlock()
	m.LLMCapture.Close(s.ID, name, saved)
}

// traceDrop deletes the capture of the history entry at histPath.
func (m *Manager) traceDrop(histPath string) {
	if m.LLMCapture == nil {
		return
	}
	if p := m.tracePathOf(histPath); p != "" {
		m.LLMCapture.Drop(strings.TrimSuffix(filepath.Base(histPath), ".json"), p)
	}
}

// traceRemoveDir removes the captures beside history directory dir, which
// is being removed whole.
func (m *Manager) traceRemoveDir(dir string) {
	d := m.traceDirOf(dir)
	if d == "" {
		return
	}
	if m.LLMCapture != nil {
		m.LLMCapture.Forget(d)
	}
	if err := os.RemoveAll(d); err != nil {
		slog.Warn("agent sessions' kept model requests not removed", "dir", d, "err", err)
	}
}

// DropPersonTraces deletes every model request kept of home's sessions:
// their own history's and their partition history's (the person asked, or
// was deleted). Removing directories, not walking them.
func (m *Manager) DropPersonTraces(home string) {
	h := OwnHistory(home)
	for _, root := range []string{m.historyRoot(h.Home), m.partitionHistoryRoot(h)} {
		if root != "" {
			m.traceRemoveDir(root)
		}
	}
}

// KeepRequestsChanged is a person's preference changed: their running
// sessions follow it at once.
func (m *Manager) KeepRequestsChanged(userID string, on bool) {
	if m.LLMCapture != nil {
		m.LLMCapture.SetPerson(llmUser(openOpts{userID: userID}), on)
	}
}

// ErrTraceNotKept: nothing of the session's model requests is kept (404).
var ErrTraceNotKept = errors.New("nothing of this session's model requests is kept")

// ConnectorTraceAdmit decides whether p may read session id's model
// requests as the connector kept them — a running session, or an ended
// one in p's own history — and nobody else: the route asks it before
// ConnectorTrace. ErrNoSession or ErrTraceNotKept (404), ErrForbidden
// (403).
func (m *Manager) ConnectorTraceAdmit(p auth.Principal, id string) error {
	if m.LLMCapture == nil {
		return ErrTraceNotKept
	}
	if p.ViewAs() || p.ReadOnly() {
		return fmt.Errorf("%w: viewing as someone reads none of their sessions' model requests", ErrForbidden)
	}
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	path := ""
	if s != nil {
		if s.kind != KindAgent || s.homeKey != HomeKey(p) {
			return fmt.Errorf("%w: a session's model requests are its person's alone", ErrForbidden)
		}
		if s.several() && m.severalBar(s, p) != "" || !s.several() && !p.CanTerminalTileVia(m.tileOf(s)) {
			return fmt.Errorf("%w: terminal access to this tile was revoked", ErrForbidden)
		}
	} else {
		hp, _, err := m.historyPath(HistoryOf(p), id)
		if err != nil {
			return err
		}
		if path = m.tracePathOf(hp); path == "" {
			return ErrTraceNotKept
		}
	}
	if err := m.LLMCapture.Admit(p, id, path); err != nil {
		if errors.Is(err, ErrTraceNotKept) { // (boot's adapter answers it for nothing kept)
			return ErrTraceNotKept
		}
		return fmt.Errorf("%w: %s", ErrForbidden, err.Error())
	}
	return nil
}
