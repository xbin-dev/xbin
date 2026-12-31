package term

// restartmove.go — a session is opened again as another (agentrestart.go),
// and everything of it goes on there: who shows it, what it holds, who writes
// to it. For every restart, whoever asked for it.
//
//   - From the moment a restart begins (beginMoveLocked) nothing more goes
//     into the session. The id of the one that takes its place is made then:
//     the session's last event says it ({to}), and Manager.WentOn afterwards.
//   - What it held goes along, in order, files and all, and is the first
//     thing to go in there: a prompt made meanwhile is refused as while a
//     turn runs (ReservePrompt).
//   - A message, a Stop or an end sent to it meanwhile, or by a client that
//     hasn't heard, is the new one's: the routes ask SessionNow first, which
//     waits for a restart under way.
//   - The new one's row says which sessions it goes on from (was), so a
//     listing alone is enough to keep a tab where it was.

import (
	"context"
	"errors"
	"sync"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/util"
)

// ErrMoved: the session is being opened again as another, or was. The route
// asks SessionNow and tries there.
var ErrMoved = errors.New("this session is being opened again: try again in a moment")

const (
	maxWas   = 8   // the sessions a row says it goes on from
	keptMove = 512 // the restarts remembered: a client that was away longer finds an ended session
)

// moveState is a session's part in a restart (under the agentState's mu; was
// and first are fixed before it is listed).
type moveState struct {
	wish   *heldWish   // it waits for the turn's end (restartwish.go)
	taking int         // messages on their way into the session (AgentQueue)
	to     string      // its restart has begun: the session that takes its place
	stop   bool        // its person ended it meanwhile: none does
	took   bool        // hand has what it held
	hand   []queueItem // what it held, for the new one
	was    []string    // the sessions it goes on from, the newest first
	first  bool        // what it holds came with it, and goes in first
	talk   talk        // what was said before it, its agent doesn't know (restarttalk.go)
}

// goesOnFrom is what a new session takes over from the one it replaces.
type goesOnFrom struct {
	id   string // its own
	was  []string
	hold []queueItem
	wish *heldWish // xbind's own restart: what its person waits for still waits
	talk talk
	tell tellState // its last turn ended by itself: what xbind has to say goes to the new one (agenttell.go)
}

// moves are the restarts of this boot: which session went on as which.
type moves struct {
	mu    sync.Mutex
	by    map[string]*move
	order []string // oldest first
}

type move struct {
	home string        // whose
	next string        // the id of the one that is to take its place
	done chan struct{} // closed once it is known how it went
	to   string        // read after done; "": it runs on, or the restart failed
}

// beginMoveLocked begins s's restart (st.mu held).
func (m *Manager) beginMoveLocked(s *Session) {
	s.agent.move.to = util.RandomToken(8)
	v := &m.moves
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.by == nil {
		v.by = map[string]*move{}
	}
	if v.by[s.ID] == nil {
		v.order = append(v.order, s.ID)
	}
	v.by[s.ID] = &move{home: s.homeKey, next: s.agent.move.to, done: make(chan struct{})}
	for len(v.order) > keptMove {
		delete(v.by, v.order[0])
		v.order = v.order[1:]
	}
}

// endMove says how s's restart went: to the session that took its place, or
// "" where none did.
func (m *Manager) endMove(id, to string) {
	v := &m.moves
	v.mu.Lock()
	defer v.mu.Unlock()
	if mv := v.by[id]; mv != nil {
		mv.to = to
		close(mv.done)
	}
}

// stayOn: s's restart was refused before it ended. It runs on, and what
// waited for it goes.
func (m *Manager) stayOn(s *Session) {
	s.agent.mu.Lock()
	had := s.agent.move.wish != nil
	s.agent.move.to, s.agent.move.wish = "", nil
	s.agent.mu.Unlock()
	m.endMove(s.ID, "")
	if had {
		s.sayWish(m)
	}
}

// moved is the end of a restart whose session has ended: to took its place,
// or err says why none did, which the session's last status says as it does
// for a start that failed.
func (m *Manager) moved(s *Session, to string, err error) {
	if err == nil {
		m.endMove(s.ID, to)
		return
	}
	st := s.agent
	st.mu.Lock()
	n, stopped := len(st.move.hand), st.move.stop
	st.move.hand = nil
	st.mu.Unlock()
	m.endMove(s.ID, "")
	if stopped {
		return
	}
	why := "It could not be opened again: " + err.Error()
	if n > 0 {
		why += ". " + notSent(n)
	}
	s.logEvent(m, agent.New(EvRestart, restartData{}))
	s.logEvent(m, agent.New(agent.EvStatus, map[string]any{"status": agent.StatusExited, "why": why}))
	m.ended.note(s.ID, s.homeKey, why)
}

// sayNext is a session's last event (the pump, its log still kept): the
// session it goes on as. What it held is handed over then.
func (s *Session) sayNext(m *Manager) {
	st := s.agent
	st.mu.Lock()
	to, wished := st.move.to, st.move.wish != nil
	if st.move.stop {
		to = ""
	}
	st.mu.Unlock()
	if to != "" || wished {
		s.logEvent(m, agent.New(EvRestart, restartData{To: to})) // (a wish ends with its session)
	}
}

// handOver puts what a session being replaced holds aside for the new one
// (dropQueue); false: it isn't being replaced.
func (s *Session) handOver(m *Manager) bool {
	st := s.agent
	st.mu.Lock()
	if st.move.to == "" || st.move.stop {
		st.mu.Unlock()
		return false
	}
	st.move.hand, st.move.took, st.queue = st.queue, true, nil
	n := len(st.move.hand)
	st.mu.Unlock()
	if n > 0 {
		s.logEvent(m, agent.New(EvQueue, queueData{Items: []Queued{}}))
	}
	return true
}

// goesOn is what the session of pl leaves to the one that takes its place;
// an error where its person ended it meanwhile.
func (m *Manager) goesOn(pl *restartPlan) (*goesOnFrom, error) {
	st := pl.st
	st.mu.Lock()
	defer st.mu.Unlock()
	v := &st.move
	if v.stop {
		return nil, errors.New("the session was ended while it was being opened again")
	}
	from := &goesOnFrom{id: v.to, was: append([]string{pl.s.ID}, v.was...), hold: v.hand, tell: tellState{well: st.hold.tell.well, row: st.hold.tell.row}}
	from.was = from.was[:min(len(from.was), maxWas)]
	if !pl.asked {
		from.wish = v.wish
	}
	return from, nil
}

// closing: a restart of it has begun.
func (st *agentState) closing() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.move.to != ""
}

// closedTo: a prompt made now would go in past what goes first: its restart
// has begun, the messages that came with it still wait, or held ones are on
// their way in.
func (st *agentState) closedTo() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.move.to != "" || st.flushing || st.move.first && len(st.queue) > 0
}

// into gives st, before its session is listed, what it takes over.
func (g *goesOnFrom) into(st *agentState) {
	if g == nil {
		return
	}
	st.queue = g.hold
	st.move.was, st.move.first, st.move.wish, st.move.talk = g.was, len(g.hold) > 0, g.wish, g.talk
	st.hold.tell = g.tell
}

// newID is the id of the session o opens: the one a restart made for it.
func (o openOpts) newID() string {
	if o.from != nil {
		return o.from.id
	}
	return util.RandomToken(8)
}

// sayFrom tells the clients of a session that took another's place what it
// brought: the messages that wait for it, and what waits for its turn.
func (s *Session) sayFrom(m *Manager) {
	st := s.agent
	st.mu.Lock()
	items, w, told := st.queuedLocked(), st.wishLocked(), st.move.talk
	st.mu.Unlock()
	told.say(s, m)
	if len(items) > 0 {
		s.logEvent(m, agent.New(EvQueue, queueData{Items: items}))
	}
	if w != nil {
		s.logEvent(m, agent.New(EvRestart, restartData{Waits: w}))
	}
}

// endedByHand marks a session that somebody ends (Kill): nothing takes its
// place where it is being replaced, and its last status is no crash's
// (lastWords).
func (s *Session) endedByHand() {
	if s.agent == nil {
		return
	}
	s.agent.mu.Lock()
	s.agent.move.stop, s.agent.ends.meant = true, true
	s.agent.mu.Unlock()
}

func (m *Manager) moveOf(id string) *move {
	m.moves.mu.Lock()
	defer m.moves.mu.Unlock()
	return m.moves.by[id]
}

// StandsFor is standsFor of a restart that is over.
func (m *Manager) StandsFor(id string) string { return m.standsFor(context.Background(), id, false) }

// standsFor is the session that stands for id now: itself, or the one it was
// opened again as. wait: a restart under way is waited for, as long as ctx
// lets it.
func (m *Manager) standsFor(ctx context.Context, id string, wait bool) string {
	for range keptMove {
		mv := m.moveOf(id)
		if mv == nil {
			break
		}
		select {
		case <-mv.done:
		default:
			if !wait {
				m.mu.Lock()
				there := m.sessions[mv.next] != nil // it is listed a moment before the restart is over
				m.mu.Unlock()
				if !there {
					return id
				}
				id = mv.next
				continue
			}
			select {
			case <-mv.done:
			case <-ctx.Done():
				return id
			}
		}
		if mv.to == "" {
			break
		}
		id = mv.to
	}
	return id
}

// SessionNow is standsFor for a request of p's about session id, waiting for
// a restart under way. For a person and what acts as them: a workspace
// agent's approvals name the session they were given for.
func (m *Manager) SessionNow(ctx context.Context, p auth.Principal, id string) string {
	if mv := m.moveOf(id); mv == nil || mv.home != HomeKey(p) || p.Agent != "" {
		return id
	}
	return m.standsFor(ctx, id, true)
}

// WentOn is the session that p's session id was opened again as ("": none,
// or it isn't p's).
func (m *Manager) WentOn(p auth.Principal, id string) string {
	if mv := m.moveOf(id); mv == nil || mv.home != HomeKey(p) {
		return ""
	}
	if to := m.standsFor(context.Background(), id, false); to != id {
		return to
	}
	return ""
}
