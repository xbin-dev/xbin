package term

// restartwish.go — a restart that waits for the turn's end: AgentRestart
// .WhenIdle, POST …/restart {when: "idle"}. More tiles, or another sign-in,
// asked for while the agent works. xbind keeps the wish with the session, so
// it comes true whoever still watches; it is no client's.
//
//   - It is judged when it is asked for, as any restart is (judgeRestart:
//     refused then with the session running, the question which home asked
//     then), and again when it comes true, for its person as they are then
//     (auth.Still). Refused then, the session goes on, says why, and what
//     waited goes in.
//   - One a session. A later one, and a restart at once, takes from the one
//     that waited what it doesn't name itself (withWish): a tile added and
//     then another sign-in chosen are both meant. What ends the session ends
//     its wish; CancelRestart takes it back.
//   - It comes true once the turn is over, however it ended, and nothing is on
//     its way into the session (atWorkLocked).
//   - While it waits, a message is held, also where the agent would take it
//     mid-turn, and what is held doesn't go in: it goes into the session that
//     takes this one's place, before anything else (restartmove.go).

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// EvRestart is a session's restart in its log ({waits?, to?};
// docs/protocol/agents.md): the wish that waits after each change of it, and,
// as the session's last event, the session that took its place.
const EvRestart = "restart"

// ErrNoWish: there is no restart to take back.
var ErrNoWish = errors.New("no restart waits for this session's turn to end")

// RestartWish is what a session is opened again with once its turn ends, as
// its row, its events and its tail page say it.
type RestartWish struct {
	At     int64       `json:"at"`               // unix ms, when it was asked for
	Tiles  []string    `json:"tiles,omitempty"`  // every tile it has then, the first first; absent: the ones it has
	Signin *WishSignin `json:"signin,omitempty"` // what it signs in with then; absent: what it does
}

// WishSignin is a sign-in chosen for a session: a saved one's id with its
// name, "home" or "connector".
type WishSignin struct {
	Use  string `json:"use"`
	Name string `json:"name,omitempty"` // not in a session its person's workspace agent started: the agent reads the row
}

// restartData is EvRestart's payload.
type restartData struct {
	Waits *RestartWish `json:"waits,omitempty"`
	To    string       `json:"to,omitempty"`
}

// heldWish is the wish as it was asked for.
type heldWish struct {
	p     auth.Principal
	r     AgentRestart
	shows RestartWish
}

// atWorkLocked: a turn runs, or something is on its way into one (st.mu held).
func (st *agentState) atWorkLocked() bool {
	return st.busyLocked() || st.det.Running() || st.hold.pending > 0 || st.flushing || st.prompting.Load() || st.move.taking > 0
}

// withWish is r with what waits for the session, where r doesn't name it
// itself. A sign-in is its person's alone to choose (switchWho).
func (st *agentState) withWish(p auth.Principal, r AgentRestart) AgentRestart {
	st.mu.Lock()
	defer st.mu.Unlock()
	w := st.move.wish
	if w == nil {
		return r
	}
	if r.Tiles == nil {
		r.Tiles = w.r.Tiles
	}
	if r.Signin == "" && SigninOwnAct(p) {
		r.Signin = w.r.Signin
	}
	return r
}

// beginRestart is the moment a restart is decided, in one step with what goes
// into the session: it keeps pl as the wish of a session at work (waits), or
// begins, and nothing more goes in (restartmove.go).
func (m *Manager) beginRestart(pl *restartPlan) (waits bool, err error) {
	shows := m.wishOf(pl)
	st := pl.st
	st.mu.Lock()
	defer st.mu.Unlock()
	switch {
	case st.move.to != "" || st.killed.Load():
		return false, ErrMoved
	case pl.r.WhenIdle && st.atWorkLocked():
		st.move.wish = &heldWish{p: pl.p, r: pl.r, shows: shows}
		return true, nil
	}
	m.beginMoveLocked(pl.s)
	return false, nil
}

// wishOf is pl as clients are told of it.
func (m *Manager) wishOf(pl *restartPlan) RestartWish {
	w := RestartWish{At: time.Now().UnixMilli()}
	if pl.r.Tiles != nil {
		w.Tiles = pl.set.all()
	}
	if use := pl.r.Signin; use != "" {
		w.Signin = &WishSignin{Use: use}
		if use != SwitchHome && use != SwitchConnector && pl.s.origin == "" {
			w.Signin.Name = m.switchName(pl.p.UserID, pl.provider, use)
		}
	}
	return w
}

// wishLocked is the wish as it is told (nil: none).
func (st *agentState) wishLocked() *RestartWish {
	if st.move.wish == nil {
		return nil
	}
	w := st.move.wish.shows
	return &w
}

// sayWish tells every client what waits now, or that nothing does any more.
func (s *Session) sayWish(m *Manager) {
	s.agent.mu.Lock()
	w := s.agent.wishLocked()
	s.agent.mu.Unlock()
	s.logEvent(m, agent.New(EvRestart, restartData{Waits: w}))
	m.changed("rename", s) // its row moved: clients read it again
}

// CancelRestart takes back the restart that waits for session id's turn to
// end: who may restart it may (its creator).
func (m *Manager) CancelRestart(p auth.Principal, id string) error {
	s, st, err := m.agentOf(id)
	if err != nil {
		return err
	}
	if s.homeKey != HomeKey(p) {
		return fmt.Errorf("%w: only the session's creator can restart it", ErrForbidden)
	}
	st.mu.Lock()
	had := st.move.wish != nil && st.move.to == ""
	if had {
		st.move.wish = nil
	}
	st.mu.Unlock()
	if !had {
		return ErrNoWish
	}
	s.sayWish(m)
	m.kickQueue(s) // (the turn may have ended meanwhile)
	return nil
}

// wishDueLocked: a restart waited, and the turn is over (st.mu held).
func (st *agentState) wishDueLocked() bool {
	return st.move.wish != nil && st.move.to == "" && !st.killed.Load() && sdkacp.TurnOver(st.status) && !st.atWorkLocked()
}

// grantWish makes the wish of s come true, whose restart has begun
// (kickQueue).
func (m *Manager) grantWish(s *Session) {
	st := s.agent
	st.mu.Lock()
	w := st.move.wish
	st.mu.Unlock()
	pl, release, err := m.wishNow(s, w)
	if err == nil {
		defer release()
		if _, _, _, err = m.replaceAgent(pl); err != nil { // (said in the old session: moved)
			slog.Warn("agent session: the restart that waited for its turn's end failed", "id", s.ID, "err", err)
		}
		return
	}
	m.stayOn(s)
	s.logEvent(m, agent.New(EvNotice, noticeData{Text: notRestarted(w.shows, err)}))
	m.kickQueue(s)
}

// stiller is the part of Tokens that says who a principal is by now.
type stiller interface {
	Still(auth.Principal) (auth.Principal, bool)
}

var _ stiller = (*auth.Auth)(nil)

// wishNow judges w again, for its person as they are now.
func (m *Manager) wishNow(s *Session, w *heldWish) (*restartPlan, func(), error) {
	p := w.p
	if a, ok := m.Tokens.(stiller); ok {
		if !sessionToken(p) {
			p.Gen = "" // its person, whether or not the browser it was asked from is still signed in
		}
		if p, ok = a.Still(p); !ok && sessionToken(w.p) {
			return nil, nil, errors.New("the terminal that asked for it has ended")
		} else if !ok {
			return nil, nil, errors.New("whoever asked for it has no account here any more")
		}
	}
	pl, _, err := m.judgeRestart(p, s.ID, w.r, true)
	if err != nil {
		return nil, nil, err
	}
	release, _, err := m.admitRestart(pl)
	return pl, release, err
}

// notRestarted says why a restart that waited didn't happen.
func notRestarted(w RestartWish, err error) string {
	what := ""
	if len(w.Tiles) > 0 {
		what = fmt.Sprintf(" on %d tiles", len(w.Tiles))
		if len(w.Tiles) == 1 {
			what = " on " + w.Tiles[0]
		}
	}
	if w.Signin != nil {
		if what += " with another sign-in"; w.Signin.Name != "" {
			what = strings.TrimSuffix(what, "another sign-in") + w.Signin.Name
		}
	}
	return "Not restarted" + what + " when the turn ended: " + strings.TrimPrefix(err.Error(), "this session keeps running: ")
}
