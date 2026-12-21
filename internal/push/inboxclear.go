package push

// inboxclear.go — the inbox's clearing push (D347; native/spec/push.md
// §4.1, docs/protocol/notifications.md §The push payload). When a person's
// rows leave unread — read or dismissed on the web or another device,
// resolved or read at their source, expired, put away past the inbox's
// bound — a background push names them to each of the person's
// registrations that listed the kind `inbox`, so a phone takes them off
// without waiting to be opened. Best-effort: iOS rations background pushes
// and delivers none to an app the person force-quit; the app's sweep
// (§4.2) is the mechanism, this is the shortcut.
//
// Per registration, at most one push every 30 s with up to 24 ids: a
// registration out of its window gets the change's newest 24 at once and
// opens a window; ids arriving inside it wait for the next push, which
// carries the newest badge and seq; past 24 waiting, the newest 24 stay.
// What waits is held in memory — bounded per registration and in total,
// dropped on restart (the sweep catches up) — with one timer per
// registration in its window, never one per row. Nothing of this is on the
// change's path: the inbox's hook hands the change to a worker of its own
// and returns, so a route answers before any push work (and a relay that
// hangs delays nothing but these pushes).

import (
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/inbox"
)

// KindInboxClear is the clearing push's kind (a registration of `inbox`
// takes it).
const KindInboxClear = "inbox.clear"

const (
	clearEvery   = 30 * time.Second // a registration's window
	maxClearIDs  = 24               // ids one push names, and ids waiting per registration
	maxClearRegs = 4096             // registrations in their window, in total
	clearBacklog = 1024             // changes waiting for the worker
)

// PayloadInbox is an inbox.clear's `inbox` member: the rows handled
// elsewhere and the person's seq after the change.
type PayloadInbox struct {
	V   int      `json:"v"`
	IDs []string `json:"ids"`
	Seq uint64   `json:"seq"`
}

// clearNote is what one inbox.clear names, and who changed each row (its
// via: the trail's cleared, once the relay took the push — trail.go).
type clearNote struct {
	ids   []string
	seq   uint64
	badge int
	via   map[string]string
}

// payload is the push's JSON: today's fields empty, the badge, the member.
// 24 ids fit the sealed limit many times over; were they ever too many, the
// oldest would go first.
func (c *clearNote) payload(ws string) ([]byte, error) {
	badge := c.badge
	p := Payload{V: 1, WS: ws, Kind: KindInboxClear, Badge: &badge, Inbox: &PayloadInbox{V: 1, IDs: c.ids, Seq: c.seq}}
	for {
		b, err := marshalPayload(p)
		if err != nil || len(b) <= maxSealed || len(p.Inbox.IDs) <= 1 {
			return b, err
		}
		p.Inbox.IDs = p.Inbox.IDs[1:]
	}
}

// takesInbox reports a registration that listed the kind (`inbox` or
// `inbox.clear`). One that listed no kinds takes every alert, but not
// this background push: only an app that reads it registers it (an older
// app never did).
func takesInbox(kinds []string) bool { return len(kinds) > 0 && kindAllowed(kinds, KindInboxClear) }

type clearKey struct{ user, device string }

// clearReg is a registration inside its window: what waits for its next
// push (newest last) and the window's timer.
type clearReg struct {
	ids   []string
	badge int
	seq   uint64
	via   map[string]string // id → who changed the row
}

// clears is the coalescer: the worker's backlog and the registrations in
// their window.
type clears struct {
	s  *Service
	in chan inbox.Cleared

	mu     sync.Mutex
	regs   map[clearKey]*clearReg
	timers map[clearKey]func() bool // each window's timer (its Stop)
	closed bool
	// after starts a window's timer (time.AfterFunc; tests: a fake clock's)
	after func(time.Duration, func()) func() bool
}

func newClears(s *Service) *clears {
	return &clears{s: s, in: make(chan inbox.Cleared, clearBacklog), regs: map[clearKey]*clearReg{}, timers: map[clearKey]func() bool{},
		after: func(d time.Duration, f func()) func() bool { return time.AfterFunc(d, f).Stop }}
}

// inboxCleared is the inbox's hook (inbox.Store.OnCleared), on the
// change's own path: it hands the change to the worker and never waits —
// a full backlog drops it (the sweep catches up).
func (s *Service) inboxCleared(ch inbox.Cleared) {
	select {
	case <-s.done:
		return
	default:
	}
	select {
	case s.clr.in <- ch:
	default:
		s.snd.dropped.Add(1)
	}
}

// runClears is the worker, until Close.
func (s *Service) runClears() {
	for {
		select {
		case <-s.done:
			return
		case ch := <-s.clr.in:
			s.inboxClear(ch)
		}
	}
}

// inboxClear queues what ch took off unread for each of the person's
// registrations that takes the kind, but the device whose own session made
// the change (it knows): a row changed by `device:<id>` isn't named to
// that registration. Nothing is held while push is off, for a disabled
// person, for one without such a registration, or with a relay that lists
// no background pushes.
func (s *Service) inboxClear(ch inbox.Cleared) {
	if ch.User == "" || len(ch.Rows) == 0 || !s.Enabled() {
		return
	}
	if _, ok := s.account(ch.User); !ok {
		return
	}
	e := s.currentEpoch()
	var devs []string
	for _, d := range s.devices(ch.User) {
		if !d.stale(e) && takesInbox(d.Kinds) {
			devs = append(devs, d.DeviceID)
		}
	}
	if len(devs) == 0 || !s.relayHas(featureBackground) {
		return
	}
	via := make(map[string]string, len(ch.Rows))
	for _, r := range ch.Rows {
		via[r.ID] = r.Via
	}
	for _, dev := range devs {
		ids := make([]string, 0, len(ch.Rows))
		for _, r := range ch.Rows {
			if by, ok := strings.CutPrefix(r.Via, "device:"); !ok || by != dev {
				ids = append(ids, r.ID)
			}
		}
		if len(ids) > 0 {
			s.clr.add(clearKey{ch.User, dev}, ids, ch.Badge, ch.Seq, via)
		}
	}
}

// add takes ids (oldest first) for k: out of its window, the newest 24 go
// now, the window opens and up to 24 more wait; inside it they wait with
// those already waiting (the newest 24 of all stay).
func (c *clears) add(k clearKey, ids []string, badge int, seq uint64, via map[string]string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	if r := c.regs[k]; r != nil {
		r.ids = slices.Clone(newestIDs(append(slices.DeleteFunc(r.ids, func(id string) bool { return slices.Contains(ids, id) }), ids...)))
		if seq >= r.seq {
			r.badge, r.seq = badge, seq
		}
		r.via = viaOf(r.ids, r.via, via)
		return
	}
	if len(c.regs) >= maxClearRegs {
		c.s.snd.dropped.Add(1)
		return
	}
	now := newestIDs(ids)
	wait := slices.Clone(newestIDs(ids[:len(ids)-len(now)]))
	c.regs[k] = &clearReg{ids: wait, badge: badge, seq: seq, via: viaOf(wait, nil, via)}
	c.timers[k] = c.after(clearEvery, func() { c.tick(k) })
	c.send(k, now, badge, seq, viaOf(now, nil, via))
}

// viaOf is who changed each of ids: the newer word (b) over the older (a).
func viaOf(ids []string, a, b map[string]string) map[string]string {
	out := make(map[string]string, len(ids))
	for _, id := range ids {
		if v, ok := b[id]; ok {
			out[id] = v
		} else {
			out[id] = a[id]
		}
	}
	return out
}

// tick ends k's window: what waits goes, and a new window opens; with
// nothing waiting, k is forgotten.
func (c *clears) tick(k clearKey) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r := c.regs[k]
	if c.closed || r == nil {
		return
	}
	if len(r.ids) == 0 {
		delete(c.regs, k)
		delete(c.timers, k)
		return
	}
	ids, via := r.ids, r.via
	r.ids, r.via = nil, nil
	c.timers[k] = c.after(clearEvery, func() { c.tick(k) })
	c.send(k, ids, r.badge, r.seq, via)
}

// send hands one push to the sender (never waits: a full queue drops it).
func (c *clears) send(k clearKey, ids []string, badge int, seq uint64, via map[string]string) {
	c.s.enqueue(note{user: k.user, kind: KindInboxClear, background: true, device: k.device,
		clear: &clearNote{ids: slices.Clone(ids), seq: seq, badge: badge, via: via}})
}

// close stops every window; what waits is dropped.
func (c *clears) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	for _, stop := range c.timers {
		stop()
	}
	clear(c.regs)
	clear(c.timers)
}

// newestIDs is the last maxClearIDs of ids.
func newestIDs(ids []string) []string { return ids[max(0, len(ids)-maxClearIDs):] }
