package inbox

// trail.go — a row's push trail (D391, docs/protocol/notifications.md §The
// push trail): what became of the notification's push, written by the push
// plane. Content-free: a state, a code, xbind's sentence, counts and times —
// never a title or a body. A row is born with it when its sender knew it then
// (Note.Push: push off, no phone, quiet…, or on its way), in the add's own
// transaction; the plane's later word — the relay's answers, an alert taken
// back — lands with SetPush, which the person's clients hear of as of any
// change (a new seq, the event, op "push") while the row keeps its state,
// updated, at and place in the list, and the counts don't move.

import (
	"fmt"
	"strings"
	"time"

	bolt "go.etcd.io/bbolt"
)

// Push is a row's push trail. Why is "" unless State is none or failed.
type Push struct {
	State     string       `json:"state"`             // pushed | none | failed | pending
	Why       string       `json:"why"`               // none, failed: one code (Why*)
	Words     string       `json:"words"`             // xbind's sentence, shown verbatim
	Devices   int          `json:"devices"`           // registrations it was handed to
	Delivered int          `json:"delivered"`         // registrations Apple accepted it for
	At        int64        `json:"at"`                // when it last changed (unix s)
	Cleared   *PushCleared `json:"cleared,omitempty"` // xbind told the phones to take the alert back
}

// PushCleared is when xbind told the phones to take a row's alert back, and
// why (Via as on the row: web, device:<id>, source, auto, limit).
type PushCleared struct {
	At    int64  `json:"at"`
	Via   string `json:"via"`
	Words string `json:"words"`
}

// The trail's states.
const (
	PushPushed  = "pushed"  // Apple accepted it for at least one registration
	PushNone    = "none"    // never handed to the relay
	PushFailed  = "failed"  // handed over, nobody accepted it
	PushPending = "pending" // queued or being retried
)

// The codes of a trail that is none or failed (docs/protocol/devices.md §The
// trail's codes).
const (
	WhyOff      = "off"       // push is off for the workspace
	WhyNoDevice = "no-device" // the person has no registration
	WhyStale    = "stale"     // every registration needs a new relay handle
	WhyKinds    = "kinds"     // no registration takes this kind
	WhyMuted    = "muted"     // the person capped the source quiet (a muted tile)
	WhyQuiet    = "quiet"     // a quiet row is never pushed
	WhyBudget   = "budget"    // a budget held it back
	WhyQueue    = "queue"     // the send queue was full
	WhyRelay    = "relay"     // the relay refused it, or could not be reached (retries spent)
	WhyApple    = "apple"     // Apple refused it
	WhyGone     = "gone"      // Apple says the phone no longer takes them: the registration went
	WhyRestart  = "restart"   // failed: xbind restarted while it was on its way (read so: Shown)
	WhyResolved = "resolved"  // none: it stopped waiting for the person while held for their agent's turn
	// WhyTurn is a pending trail's code while the workspace agent's push is
	// held until its turn ends (D383): "" for any other pending.
	WhyTurn = "turn"
)

// PendingWords is a pending trail's sentence.
const PendingWords = "On its way to your phone."

// PushWords is xbind's sentence for a code; detail is the relay's code
// (relay) or Apple's reason (apple).
func PushWords(why, detail string) string {
	switch why {
	case WhyOff:
		return "Not sent to a phone: phone notifications are off for this workspace."
	case WhyNoDevice:
		return "Not sent to a phone: none of your phones is registered here."
	case WhyStale:
		return "Not sent to a phone: your phone has to register again (it does when the app next opens)."
	case WhyKinds:
		return "Not sent to a phone: your phones don't take this kind of notification."
	case WhyMuted:
		return "Not sent to a phone: you muted this tile."
	case WhyQuiet:
		return "Not sent to a phone: it is a quiet notification."
	case WhyBudget:
		return "Not sent to a phone: too many notifications in a short time."
	case WhyQueue:
		return "Not sent to a phone: xbin was sending too many at once."
	case WhyRelay:
		return "Not delivered: the notification relay refused it (" + orUnknown(detail) + ")."
	case WhyApple:
		return "Not delivered: Apple refused it (" + orUnknown(detail) + ")."
	case WhyGone:
		return "Not delivered: your phone no longer accepts notifications from this app."
	case WhyRestart:
		return "Not known: xbin restarted before it had an answer."
	case WhyResolved:
		return "Not sent to a phone: it stopped waiting for you before your agent finished its turn."
	case WhyTurn:
		return "Waiting for your agent to finish its turn."
	}
	return ""
}

func orUnknown(s string) string {
	if s == "" {
		return "no reason given"
	}
	return s
}

// PushedWords is a pushed trail's sentence: the registrations Apple took it
// for.
func PushedWords(n int) string {
	if n == 1 {
		return "Sent to 1 phone."
	}
	return fmt.Sprintf("Sent to %d phones.", n)
}

// ClearedWords is the sentence of an alert taken back, by who changed the
// row.
func ClearedWords(via string) string {
	switch {
	case via == ViaWeb:
		return "Taken back from your phone: read on the web."
	case strings.HasPrefix(via, "device:"):
		return "Taken back from your phone: read on another device."
	case via == ViaSource:
		return "Taken back from your phone: handled where it came from."
	case via == ViaAuto:
		return "Taken back from your phone: it expired."
	case via == ViaLimit:
		return "Taken back from your phone: your inbox was full."
	}
	return "Taken back from your phone."
}

// NonePush is a trail that was never handed to the relay, for why.
func NonePush(why string, at int64) Push {
	return Push{State: PushNone, Why: why, Words: PushWords(why, ""), At: at}
}

// PendingPush is a trail on its way to n registrations.
func PendingPush(n int, at int64) Push {
	return Push{State: PushPending, Words: PendingWords, Devices: n, At: at}
}

// TurnPush is a trail held until the workspace agent's turn ends (D383),
// then on its way to n registrations.
func TurnPush(n int, at int64) Push {
	return Push{State: PushPending, Why: WhyTurn, Words: PushWords(WhyTurn, ""), Devices: n, At: at}
}

// Shown is p as it reads at now: a trail still pending stale seconds after
// it last changed — longer than any push of a running xbind can be on its
// way (the push plane says how long: SetPushStale) — was cut off by a
// restart, and reads failed, restart. Nothing is written for it: a restart
// walks nothing, and the next change of the row writes what it is then.
// stale 0: never.
func (p *Push) Shown(now, stale int64) *Push {
	if p == nil || p.State != PushPending || stale <= 0 || now-p.At <= stale {
		return p
	}
	c := p.clone()
	c.State, c.Why, c.Words, c.Delivered = PushFailed, WhyRestart, PushWords(WhyRestart, ""), 0
	return c
}

// SetPushStale says how long a push can be on its way while xbind runs
// (the push plane's sender: every retry's longest wait): a pending trail
// older reads as cut off by a restart (Push.Shown). 0: never.
func (s *Store) SetPushStale(d time.Duration) {
	if s != nil {
		s.pushStale.Store(int64(d / time.Second))
	}
}

// shown is r as a read answers it: its trail, and its button's act, as they
// read now.
func (s *Store) shown(r Row) Row {
	r.Acted = r.Acted.shown(s.o.Now().Unix())
	r.Push = r.Push.Shown(s.o.Now().Unix(), s.pushStale.Load())
	return r
}

// Same reports two trails that say the same (when aside).
func (p *Push) Same(q *Push) bool {
	if p == nil || q == nil {
		return p == q
	}
	a, b := *p, *q
	a.At, b.At, a.Cleared, b.Cleared = 0, 0, nil, nil
	if a != b || (p.Cleared == nil) != (q.Cleared == nil) {
		return false
	}
	return p.Cleared == nil || p.Cleared.Via == q.Cleared.Via && p.Cleared.Words == q.Cleared.Words
}

// clone is a copy of p that shares nothing with it.
func (p *Push) clone() *Push {
	if p == nil {
		return nil
	}
	c := *p
	if p.Cleared != nil {
		x := *p.Cleared
		c.Cleared = &x
	}
	return &c
}

// birthPush is the trail a row is born with: the sender's (n.Push: its gate,
// as if the row were pushed) when it is pushed, else why it is not — the
// flood bound, the person's cap, the sender's own quiet (n.QuietWhy when the
// sender says why it asked quiet). nil when the sender gave none.
func birthPush(n Note, pushed, flood, capped bool, at int64) *Push {
	if n.Push == nil {
		return nil
	}
	var t Push
	switch {
	case pushed:
		t = *n.Push.clone()
		t.Cleared = nil
	case flood:
		t = NonePush(WhyBudget, at)
	case capped:
		t = NonePush(WhyMuted, at)
	case n.QuietWhy != "":
		t = NonePush(n.QuietWhy, at)
	default:
		t = NonePush(WhyQuiet, at)
	}
	t.At = at
	return &t
}

// PushChange is one row's trail as the push plane last knew it.
type PushChange struct {
	ID string
	// Push is the trail now (the row's Cleared is kept when it has none);
	// nil: only Cleared.
	Push *Push
	// Cleared: the alert was taken back (set on the row's trail; a row
	// without one is left alone).
	Cleared *PushCleared
}

// apply is r's trail after c; changed false when it says the same.
func (c PushChange) apply(r *Row) (*Push, bool) {
	t := r.Push.clone()
	if c.Push != nil {
		n := c.Push.clone()
		if n.Cleared == nil && t != nil {
			n.Cleared = t.Cleared
		}
		t = n
	}
	if c.Cleared != nil && t != nil {
		x := *c.Cleared
		t.Cleared = &x
	}
	return t, !t.Same(r.Push)
}

// SetPush writes the trails the push plane learned since its rows were
// made. Each row keeps its state, updated, at and place, and the counts
// don't move; its seq moves (a sweep re-sends it) and the event says op
// "push". Rows gone meanwhile, and trails that say what the row says, are
// skipped — and when nothing is left, nothing is written. It answers how
// many rows changed.
func (s *Store) SetPush(user string, ch []PushChange) (int, error) {
	if s == nil || user == "" || len(ch) == 0 {
		return 0, nil
	}
	found := false
	err := s.viewDB(func(tx *bolt.Tx) error {
		p := s.personR(tx, user)
		if p == nil {
			return nil
		}
		for _, c := range ch {
			if r := p.get(c.ID); r != nil {
				if _, changed := c.apply(r); changed {
					found = true
					return nil
				}
			}
		}
		return nil
	})
	if err != nil || !found {
		return 0, err
	}
	created, _ := s.account(user)
	n := 0
	_, err = s.update(user, created, func(p *person) error {
		for _, c := range ch {
			r := p.get(c.ID)
			if r == nil {
				continue
			}
			t, changed := c.apply(r)
			if !changed {
				continue
			}
			r.Push = t
			p.op = opPush
			if err := p.save(r, r.State); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}

// A registration's words where it isn't a code's: accepted, and no answer
// yet within POST /push/test's bound.
const (
	DeviceOKWords = "Sent to this phone."
	NoAnswerWords = "No answer yet: it may still arrive."
)
