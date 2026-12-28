package term

// agentkept.go — an agent session's KEPT LOG (internal/agent journal.go):
// its event log written to disk as the session goes, so the Agent tab (and
// any client of the page read) scrolls a long conversation back to its
// first message instead of ending where the in-memory ring does.
//
// It is the session's history entry, kept early, under exactly the
// history's rules (history.go):
//
//   - where: beside the entry — data/agent-history/<home>/<tile>/<id>.events/
//     (a partition's session: its partition's history directory) — so
//     whatever removes or moves a history directory whole (a tile deleted,
//     a partition wiped, a person removed) takes it along;
//   - what: only what history keeps — a session that takes a prompt (it
//     starts at the first; a resume at once, its replay being the
//     conversation), removed when the session ends unsaved;
//   - deletion: with its entry — deleted, pruned past the newest 20,
//     superseded by its resume — and, in a history directory the session
//     ended in, one left without an entry and no live session (an xbind
//     that crashed, or a downgraded one that deleted the entry) goes at
//     the next prune there; never a walk of anything else;
//   - who reads: the session's person, as their history is read
//     (keptReader): never an admin through their pass into the session,
//     never someone viewing as the person a session on their saved sign-in
//     or a partition's, a session's own token only one of its own kind of
//     home. Anyone else who may follow the session gets the ring, as
//     before, its oldest page truncated by "reader";
//   - sealing: none, as history's own entry has none — both are plain
//     files in xbind's data directory, outside the person's home (an
//     encrypted home included).
//
// The .json entry is still written when the session ends, with the ring's
// events as before: an xbind before the kept log reads it as it always
// did, and ignores the directory beside it.

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
)

// keptExt names a session's kept log beside its history entry.
const keptExt = ".events"

// keptLog is a session's kept log (under agentState.mu).
type keptLog struct {
	ready  chan struct{} // closed once its start was tried; nil: never started
	closed bool          // the session ended: no start any more
	j      *agent.Journal
	err    error
}

// keptDir is where s's kept log is.
func (m *Manager) keptDir(s *Session) string {
	return filepath.Join(m.sessionHistoryDir(s), s.ID+keptExt)
}

// keptDirOf is the kept log of the history entry at path (a .json).
func keptDirOf(path string) string { return strings.TrimSuffix(path, ".json") + keptExt }

// keepLog starts keeping s's log (once; off the caller's path: a slow disk
// holds up no prompt).
func (m *Manager) keepLog(s *Session) {
	st := s.agent
	if st == nil || m.Root == "" {
		return
	}
	st.mu.Lock()
	if st.kept.ready != nil || st.kept.closed {
		st.mu.Unlock()
		return
	}
	ready := make(chan struct{})
	st.kept.ready = ready
	st.mu.Unlock()
	release := agent.HoldForJournal(st.log) // from now: the ring keeps every event until the journal has it
	go func() {
		defer close(ready)
		if testKeepLogStart != nil {
			testKeepLogStart(s.ID)
		}
		j, err := agent.StartJournal(m.keptDir(s), st.log, agent.JournalOptions{})
		if err != nil {
			release()
			slog.Warn("agent session: its log is not kept", "id", s.ID, "err", err)
		}
		st.mu.Lock()
		st.kept.j, st.kept.err = j, err
		st.mu.Unlock()
	}()
}

// testKeepLogStart, in tests: called as a kept log's start begins, off the
// caller's path — where a slow disk holds it.
var testKeepLogStart func(id string)

// keptOf is s's kept log now (nil: none yet), and why it stopped or never
// began.
func (st *agentState) keptOf() (*agent.Journal, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.kept.j != nil && st.kept.err == nil {
		return st.kept.j, st.kept.j.Err()
	}
	return st.kept.j, st.kept.err
}

// closeKept ends s's kept log — what the ring holds still is written —
// before its history entry is saved; it reports whether one was begun.
func (m *Manager) closeKept(s *Session) bool {
	st := s.agent
	if st == nil {
		return false
	}
	st.mu.Lock()
	st.kept.closed = true
	ready := st.kept.ready
	st.mu.Unlock()
	if ready == nil {
		return false
	}
	<-ready
	if j, _ := st.keptOf(); j != nil {
		j.Close()
	}
	return true
}

// saveHistory persists a session's transcript and meta (history.go) once
// its kept log is complete; a session not saved keeps no log either.
func (m *Manager) saveHistory(s *Session) bool {
	began := m.closeKept(s)
	saved := m.saveHistoryEntry(s)
	if began && !saved {
		m.removeKept(m.keptDir(s))
	}
	return saved
}

// removeKept removes a kept log directory.
func (m *Manager) removeKept(dir string) {
	if err := os.RemoveAll(dir); err != nil {
		slog.Warn("agent session: its kept log not removed", "dir", dir, "err", err)
	}
}

// sweepKept removes, in a history directory, the kept logs whose entry is
// gone and whose session is not live (pruneHistory: its ReadDir's names).
func (m *Manager) sweepKept(dir string, names map[string]bool) {
	for n := range names {
		id, ok := strings.CutSuffix(n, keptExt)
		if !ok || names[id+".json"] {
			continue
		}
		m.mu.Lock()
		_, live := m.sessions[id]
		m.mu.Unlock()
		if !live {
			m.removeKept(filepath.Join(dir, n))
		}
	}
}

// keptReader reports whether p reads s's kept log: whether s's history
// entry, once saved, would be p's to read (historyPath, the history
// routes' scope): the person's own scope, a partition's session by the
// person whose partition it is now and never view-as, never view-as of a
// session on their saved sign-in or one whose home is kept encrypted for
// them, a session's own token only one of its own kind of home, a tile
// they may still open a terminal on.
func (m *Manager) keptReader(p auth.Principal, s *Session) bool {
	h := HistoryOf(p)
	if s.several() && m.severalBar(s, p) != "" {
		return false
	}
	if h.Home != s.homeKey || !(p.CanTerminal() || p.Via == "terminal") {
		return false
	}
	if key := s.partKey(); key != "" && m.partitionHistoryRoot(h) != filepath.Join(m.Root, "data", "agent-history", partHistoryDir, key) {
		return false
	}
	if h.ViewAs && (s.carriesSignin() || s.home.enc != nil) { // the person's alone, as live (viewAsBarred) and as past (historyPath)
		return false
	}
	if f := m.HistoryHomeFilter(p); f != nil && !f(HistoryMeta{Home: s.historyHome()}) {
		return false
	}
	return p.IsAdmin() || s.several() || p.CanTerminalTileVia(m.tileOf(s))
}

// readsKept is s's kept log where p reads it (keptReader), nil where p has
// the ring alone. Whatever is read of a session's log for someone goes by
// it: a page, one event.
func (m *Manager) readsKept(p auth.Principal, s *Session, st *agentState) *agent.Journal {
	if j, _ := st.keptOf(); j != nil && m.keptReader(p, s) {
		return j
	}
	return nil
}

// AgentPageFor is a page of a live session's log as p reads it: one older
// than the ring comes from the session's kept log when p reads that
// (keptReader); for anyone else the ring's oldest page is truncated, by
// "reader".
func (m *Manager) AgentPageFor(p auth.Principal, id string, a agent.PageAsk) (agent.Page, error) {
	s, st, err := m.agentOf(id)
	if err != nil {
		return agent.Page{}, err
	}
	var pg agent.Page
	if j := m.readsKept(p, s, st); j != nil {
		pg = st.log.PageKept(j, a, st.snap.Open())
	} else {
		j, jerr := st.keptOf()
		pg = st.log.Page(a, st.snap.Open())
		if pg.Truncated && j != nil {
			pg.TruncatedBy = agent.CutReader
		} else if pg.Truncated && jerr != nil && !errors.Is(jerr, agent.ErrJournalExists) && m.keptReader(p, s) {
			pg.TruncatedBy = agent.CutDisk
		}
	}
	m.tailState(s, st, a.Before, &pg)
	return pg, nil
}

// AgentEventFor is one event of a live session's log as p reads it: from
// where p's pages come from, and nowhere else. agent.ErrNoEvent: there never
// was one; agent.ErrEventGone: it is not kept any more, or not for p.
func (m *Manager) AgentEventFor(p auth.Principal, id string, seq uint64) (agent.Event, error) {
	s, st, err := m.agentOf(id)
	if err != nil {
		return agent.Event{}, err
	}
	if j := m.readsKept(p, s, st); j != nil {
		return st.log.AtKept(j, seq)
	}
	return st.log.At(seq)
}

// HistoryPage is one page of a past session: from its kept log, or — an
// entry an xbind before the kept log saved — cut from the entry's events.
func (m *Manager) HistoryPage(h HistoryScope, id string, a agent.PageAsk) (HistoryMeta, agent.Page, error) {
	meta, path, err := m.historyEntry(h, id)
	if err != nil {
		return HistoryMeta{}, agent.Page{}, err
	}
	if pg, ok := agent.KeptPage(keptDirOf(path), a); ok {
		return meta, pg, nil
	}
	meta, evs, err := m.ReadHistory(h, id)
	if err != nil {
		return HistoryMeta{}, agent.Page{}, err
	}
	return meta, agent.PageOf(evs, nil, a, agent.Open{}), nil
}

// HistoryEvent is one event of a past session, from its kept log or its
// entry's own events (a log the disk refused ends before them); the entry's
// meta with it even when the event isn't there (AgentEventFor's errors).
func (m *Manager) HistoryEvent(h HistoryScope, id string, seq uint64) (HistoryMeta, agent.Event, error) {
	meta, path, err := m.historyEntry(h, id)
	if err != nil {
		return HistoryMeta{}, agent.Event{}, err
	}
	kept := agent.ErrNoEvent
	if dir := keptDirOf(path); agent.HasJournal(dir) {
		var e agent.Event
		if e, kept = agent.KeptAt(dir, seq); kept == nil {
			return meta, e, nil
		}
	}
	meta, evs, err := m.ReadHistory(h, id)
	if err != nil {
		return HistoryMeta{}, agent.Event{}, err
	}
	e, err := agent.EventIn(evs, seq)
	if errors.Is(kept, agent.ErrEventGone) && err != nil {
		err = kept
	}
	return meta, e, err
}

// historyEntry is a past session's meta and its entry's file, where h may
// read it.
func (m *Manager) historyEntry(h HistoryScope, id string) (HistoryMeta, string, error) {
	path, _, err := m.historyPath(h, id)
	if err != nil {
		return HistoryMeta{}, "", err
	}
	meta, ok := readHistoryMeta(path)
	if !ok {
		return HistoryMeta{}, "", ErrNoSession
	}
	return meta, path, nil
}
