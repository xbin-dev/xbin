package inbox

// actions.go — the buttons of a tile's notification (D423,
// docs/protocol/notifications.md §Buttons). What a button is called and how
// it looks (Action) is on the row, for its person's devices and the web;
// what it does (ActionCall: a request to the tile's own API) is xbind's
// alone, in a bucket of its own beside the rows, and never leaves it.
//
// An act is one call per send: BeginAct marks the row running in the same
// transaction that checks it — the row is live, the button is one of its,
// the notification the person saw is the one the row still is (its count),
// nothing ran or runs for it — so of two taps on two phones one runs. A
// failure frees it: the person may press again, by hand. FinishAct writes
// how it ended; done, the row is resolved.

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	bolt "go.etcd.io/bbolt"
)

// Action is a button of a notification as a device and the web see it.
type Action struct {
	ID          string       `json:"id"`
	Label       string       `json:"label"`
	Icon        string       `json:"icon,omitempty"`
	Destructive bool         `json:"destructive,omitempty"`
	Unlock      bool         `json:"unlock,omitempty"` // a phone asks to be unlocked first (Destructive and Input do by themselves)
	Input       *ActionInput `json:"input,omitempty"`  // it takes the person's words first
	Open        string       `json:"open,omitempty"`   // it opens this place (as the row's link) and calls nothing
}

// ActionInput is what an action that takes words says.
type ActionInput struct {
	Placeholder string `json:"placeholder,omitempty"`
	Button      string `json:"button,omitempty"`
}

// ActionCall is what a button does: a request to the tile's own API, its
// path canonical (util.TileAPIPath). xbind's alone.
type ActionCall struct {
	Method string          `json:"method"`
	Path   string          `json:"path"`
	Body   json.RawMessage `json:"body,omitempty"`
}

// Button is an action with its call, as a sender hands it over (Note).
// Call nil: an action that opens.
type Button struct {
	Action
	Call *ActionCall
}

// Acted is what became of a notification's button.
type Acted struct {
	Action string `json:"action"`
	State  string `json:"state"` // running | done | failed
	Via    string `json:"via"`   // who pressed it: web | device:<id>
	At     int64  `json:"at"`    // when it reached the state
	Why    string `json:"why,omitempty"`
}

// The states of an act.
const (
	ActRunning = "running"
	ActDone    = "done"
	ActFailed  = "failed"
)

// ActLimit is how long an act may take; one still marked running longer
// after it began was cut off by a restart.
const ActLimit = 2 * time.Minute

const actCut = int64((ActLimit + 30*time.Second) / time.Second)

// actRestart is the why of an act a restart cut off.
const actRestart = "Not known whether it was done: xbin restarted before the tile answered."

// shown is a as it reads now: an act no xbind can still be running failed.
func (a *Acted) shown(now int64) *Acted {
	if a == nil || a.State != ActRunning || now-a.At <= actCut {
		return a
	}
	return &Acted{Action: a.Action, State: ActFailed, Via: a.Via, At: a.At, Why: actRestart}
}

// calls is what the calls bucket keeps of a row: the calls by action, the
// send they came with (Row.Count) and which tile sent them (Note.TileIs).
type calls struct {
	Count int                   `json:"count"`
	Of    string                `json:"of,omitempty"`
	Calls map[string]ActionCall `json:"calls"`
}

var bCalls = []byte("calls")

// putCalls keeps the calls of r's buttons, or drops an earlier send's.
func (p *person) putCalls(r *Row, buttons []Button, of string) error {
	c := calls{Count: r.Count, Of: of, Calls: map[string]ActionCall{}}
	for _, b := range buttons {
		if b.Call != nil {
			c.Calls[b.ID] = *b.Call
		}
	}
	if len(c.Calls) == 0 {
		return p.dropCalls(r.ID)
	}
	raw, err := json.Marshal(&c)
	if err != nil {
		return err
	}
	b, err := p.b.CreateBucketIfNotExists(bCalls)
	if err != nil {
		return err
	}
	return b.Put([]byte(r.ID), raw)
}

func (p *person) dropCalls(id string) error {
	b := p.b.Bucket(bCalls)
	if b == nil || b.Get([]byte(id)) == nil {
		return nil
	}
	return b.Delete([]byte(id))
}

func (p *person) callsOf(id string) (c calls) {
	if b := p.b.Bucket(bCalls); b != nil {
		if v := b.Get([]byte(id)); v != nil {
			_ = json.Unmarshal(v, &c)
		}
	}
	return c
}

// faces are the buttons as the row shows them.
func faces(buttons []Button) []Action {
	var out []Action
	for _, b := range buttons {
		out = append(out, b.Action)
	}
	return out
}

// ActError is why an act isn't run.
type ActError struct {
	Code string // gone | action | stale | acted | live
	Msg  string
	Row  *Row // the row as it is (nil: none of theirs)
}

func (e *ActError) Error() string { return e.Msg }

// Act is a button about to be pressed (LookAct) or being pressed (BeginAct).
type Act struct {
	Row    Row
	Action Action
	Call   ActionCall
	Of     string // which tile sent it (Note.TileIs)
}

// lookAct judges one press: the row, live and still the send count names;
// the action, one that calls; nothing run or running for it.
func (p *person) lookAct(id, action string, count int) (*Row, Act, error) {
	refuse := func(r *Row, code, msg string) (*Row, Act, error) {
		e := &ActError{Code: code, Msg: msg}
		if r != nil {
			row := p.s.shown(*r)
			e.Row = &row
		}
		return nil, Act{}, e
	}
	var r *Row
	if p != nil && validID(id) {
		r = p.get(id)
	}
	if r == nil {
		return nil, Act{}, &ActError{Code: "gone", Msg: "no such notification of yours"}
	}
	var a *Action
	for i := range r.Actions {
		if r.Actions[i].ID == action {
			a = &r.Actions[i]
		}
	}
	did := r.Acted.shown(p.now)
	switch {
	case count != r.Count:
		return refuse(r, "stale", "this notification changed since: look at it as it is now")
	case did != nil && did.State == ActRunning:
		return refuse(r, "acted", "a button of this notification is being carried out: "+labelOf(r, did.Action))
	case did != nil && did.State == ActDone:
		return refuse(r, "acted", "this notification was answered: "+labelOf(r, did.Action))
	case r.Sender != SenderTile || a == nil:
		return refuse(r, "action", "this notification has no such button")
	case a.Open != "":
		return refuse(r, "action", "this button opens a place in the tile: it calls nothing")
	case !r.State.Live() || p.gone(r): // (expired by now, whether anything touched the inbox since or not)
		return refuse(r, "live", "this notification is no longer in your inbox")
	}
	c := p.callsOf(r.ID)
	call, ok := c.Calls[action]
	if !ok || c.Count != r.Count {
		return refuse(r, "action", "this notification has no such button")
	}
	return r, Act{Row: *r, Action: *a, Call: call, Of: c.Of}, nil
}

// gone reports a live row that has ended by itself by now.
func (p *person) gone(r *Row) bool { st, _ := p.lapsed(r); return st != "" }

func labelOf(r *Row, action string) string {
	for _, a := range r.Actions {
		if a.ID == action {
			return a.Label
		}
	}
	return action
}

// LookAct judges a press without beginning it: an *ActError when it can't
// be. The caller judges the tile (is it the one that sent it, may the
// person open it) before BeginAct.
func (s *Store) LookAct(user, id, action string, count int) (Act, error) {
	if s == nil {
		return Act{}, ErrOff
	}
	var act Act
	err := s.viewDB(func(tx *bolt.Tx) error {
		var err error
		_, act, err = s.personR(tx, user).lookAct(id, action, count)
		return err
	})
	return act, err
}

// BeginAct marks user's row id as being acted on: judged again in the write
// that marks it, so one press of a send runs, whoever else presses.
func (s *Store) BeginAct(user, id, action string, count int, via string) (Act, error) {
	if s == nil {
		return Act{}, ErrOff
	}
	created, _ := s.account(user)
	var act Act
	_, err := s.update(user, created, func(p *person) error {
		r, a, err := p.lookAct(id, action, count)
		if err != nil {
			return err
		}
		r.Acted = &Acted{Action: action, State: ActRunning, Via: via, At: p.now}
		act = a
		act.Row = *r
		return p.save(r, r.State)
	})
	return act, err
}

// FinishAct writes how the act begun as a ended — why "" is done: the row
// is resolved, by who pressed it. A failure changes nothing else of the
// row. An act of a send taken over since leaves the row alone: what it says
// now is another notification. late: who pressed it stopped waiting (a
// 202), so the device it was pressed on is told of the row's end like the
// person's others. It answers the row as it is.
func (s *Store) FinishAct(user string, a Act, why string, late bool) (Row, Counts, uint64, error) {
	if s == nil {
		return Row{}, Counts{}, 0, ErrOff
	}
	created, _ := s.account(user)
	var row Row
	var seq uint64
	counts, err := s.update(user, created, func(p *person) error {
		r := p.get(a.Row.ID)
		if r == nil {
			return &ActError{Code: "gone", Msg: "no such notification of yours"}
		}
		if was := a.Row.Acted; r.Acted != nil && was != nil && *r.Acted == *was && r.Count == a.Row.Count {
			did := &Acted{Action: was.Action, State: ActDone, Via: was.Via, At: p.now}
			if why != "" {
				did.State, did.Why = ActFailed, clean(why, 300)
			}
			r.Acted = did
			err := error(nil)
			switch {
			case why == "" && r.State.Live():
				if err = p.dropCalls(r.ID); err == nil {
					n := len(p.cleared)
					if err = p.setState(r, Resolved, was.Via); late && len(p.cleared) > n {
						p.cleared[n].Via = ""
					}
				}
			case why == "":
				if err = p.dropCalls(r.ID); err == nil {
					err = p.save(r, r.State)
				}
			default:
				err = p.save(r, r.State)
			}
			if err != nil {
				return err
			}
		}
		row, seq = p.s.shown(*r), p.m.Seq
		return nil
	})
	return row, counts.On(SurfaceOf(a.via())), seq, err
}

// via is who pressed a.
func (a Act) via() string {
	if a.Row.Acted == nil {
		return ViaWeb
	}
	return a.Row.Acted.Via
}

// IsActError reports err's *ActError.
func IsActError(err error) (*ActError, bool) {
	var e *ActError
	ok := errors.As(err, &e)
	return e, ok
}

// ActionText is a person's words for an action that takes them: no control
// characters but line breaks and tabs.
func ActionText(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\n' && r != '\t' || r == 0x7f {
			return -1
		}
		return r
	}, strings.ReplaceAll(s, "\r\n", "\n")))
}
