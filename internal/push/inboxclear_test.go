package push

import (
	"crypto/ecdh"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/inbox"
)

// fakeTimers is the coalescer's clock in tests: windows open and end only
// when the test moves it (advance), never by the wall clock.
type fakeTimers struct {
	mu  sync.Mutex
	now time.Duration
	ts  []*fakeTimer
}

type fakeTimer struct {
	due     time.Duration
	f       func()
	stopped bool
}

func (ft *fakeTimers) after(d time.Duration, f func()) func() bool {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	t := &fakeTimer{due: ft.now + d, f: f}
	ft.ts = append(ft.ts, t)
	return func() bool {
		ft.mu.Lock()
		defer ft.mu.Unlock()
		was := !t.stopped && slices.Contains(ft.ts, t)
		t.stopped = true
		return was
	}
}

// advance moves the clock by d and runs the timers due by then, in order.
func (ft *fakeTimers) advance(d time.Duration) {
	ft.mu.Lock()
	ft.now += d
	var due []*fakeTimer
	ft.ts = slices.DeleteFunc(ft.ts, func(t *fakeTimer) bool {
		if !t.stopped && t.due <= ft.now {
			due = append(due, t)
			return true
		}
		return t.stopped
	})
	ft.mu.Unlock()
	slices.SortStableFunc(due, func(a, b *fakeTimer) int { return int(a.due - b.due) })
	for _, t := range due {
		t.f()
	}
}

// alicePad is another of alice's phones: what it puts away goes from the
// others.
var alicePad = auth.Principal{UserID: "alice", Via: "device", DeviceID: "her-pad", Gen: "d.her-pad"}

// the app's kinds where the workspace lists inbox/1
var appKinds = []string{"agent", "tile", "account", "test", "inbox"}

// clearRig is an inbox rig whose relay lists features, whose coalescer runs
// on a fake clock, with the person's state routes.
func clearRig(t *testing.T, mod func(*Options), features ...string) (*inboxRig, *fakeTimers) {
	t.Helper()
	r := newInboxRig(t, mod)
	r.relay.set(func() { r.relay.features = features })
	ft := &fakeTimers{}
	r.s.clr.mu.Lock()
	r.s.clr.after = ft.after
	r.s.clr.mu.Unlock()
	r.mux.HandleFunc("POST /notifications/read", r.ib.APIState(inbox.OpRead))
	r.mux.HandleFunc("POST /notifications/dismiss", r.ib.APIState(inbox.OpDismiss))
	return r, ft
}

// rowsFor adds n unread rows for user, each from a tile of its own (no
// budget lowers them), oldest first.
func (r *inboxRig) rowsFor(user string, n int) []string {
	r.t.Helper()
	var out []string
	for i := range n {
		res, err := r.ib.Add(inbox.Note{User: user, Sender: inbox.SenderTile, Tile: fmt.Sprintf("apps/t%d-%d", len(out), i), Kind: "tile", Title: fmt.Sprint("row ", i)})
		if err != nil || !res.Stored {
			r.t.Fatalf("add: %+v %v", res, err)
		}
		out = append(out, res.ID)
	}
	return out
}

// clearsOf opens the relay's inbox.clear pushes, checking each is a
// background push at priority 5 with nothing shown.
func (r *rig) clearsOf(got []relayPush) []Payload {
	r.t.Helper()
	var out []Payload
	for _, g := range got {
		p := r.open(g)
		if p.Kind != KindInboxClear {
			continue
		}
		if g.Type != "background" || g.Priority != 5 || g.CollapseID != "" || p.Title != "" || p.Body != "" || p.Link != "" ||
			p.CollapseID != "" || p.Badge == nil || p.Inbox == nil || p.Inbox.V != 1 || p.ID != "" || p.Level != "" {
			r.t.Fatalf("an inbox.clear: %+v %+v", g, p)
		}
		out = append(out, p)
	}
	return out
}

// pending is what waits for k, and whether k is inside its window.
func (c *clears) pending(k clearKey) (ids []string, inWindow bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if r := c.regs[k]; r != nil {
		return slices.Clone(r.ids), true
	}
	return nil, false
}

// waitPending waits until n ids wait for (user, device).
func (r *rig) waitPending(user, device string, n int) {
	r.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ids, _ := r.s.clr.pending(clearKey{user, device}); len(ids) == n {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	ids, in := r.s.clr.pending(clearKey{user, device})
	r.t.Fatalf("%s/%s: %d ids wait (in window %v), want %d", user, device, len(ids), in, n)
}

// The note's case (D347): 30 rows put away on a phone make one inbox.clear
// with the newest 24 at once and, 30 s later, one with the other 6; a
// change inside a window waits for its end, with the newest badge and seq;
// a window with nothing waiting ends and the next change goes at once.
// Only the registration that lists `inbox` gets them; an added row, unread,
// names nothing.
func TestInboxClearCoalesces(t *testing.T) {
	r, ft := clearRig(t, nil, "background")
	r.register(alice, "phone", "handle-phone", appKinds...)
	r.register(alice, "tablet", "handle-tablet", "agent", "tile", "account", "test") // an app before inbox/1
	r.register(alice, "old", "handle-old")                                           // no kinds: every alert, but not this
	ids := r.rowsFor("alice", 30)

	code, out, _ := r.call(alicePad, "POST", "/notifications/dismiss", map[string]any{"all": true})
	if code != 200 || out["changed"] != float64(30) {
		t.Fatalf("put away: %d %v", code, out)
	}
	got := r.clearsOf(r.relay.waitPushes(1))
	if len(got) != 1 || !slices.Equal(got[0].Inbox.IDs, ids[6:]) || *got[0].Badge != 0 || got[0].Inbox.Seq != uint64(out["seq"].(float64)) ||
		got[0].WS != r.s.Workspace() {
		t.Fatalf("the first push names the newest 24: %+v", got)
	}
	r.waitPending("alice", "phone", 6)
	ft.advance(29 * time.Second)
	if w, _ := r.s.clr.pending(clearKey{"alice", "phone"}); len(w) != 6 {
		t.Fatalf("inside the window: %d wait", len(w))
	}
	ft.advance(time.Second)
	got = r.clearsOf(r.relay.waitPushes(2))
	if len(got) != 2 || !slices.Equal(got[1].Inbox.IDs, ids[:6]) {
		t.Fatalf("30 s later, the other 6: %+v", got[1])
	}

	// two changes inside the next window: one push at its end, the newest
	// badge and seq; a row added meanwhile names nothing
	more := r.rowsFor("alice", 3)
	if code, _, _ := r.call(alicePad, "POST", "/notifications/dismiss", map[string]any{"ids": more[:1]}); code != 200 {
		t.Fatal(code)
	}
	code, out, _ = r.call(alicePad, "POST", "/notifications/dismiss", map[string]any{"ids": more[1:2]})
	if code != 200 {
		t.Fatal(code)
	}
	r.waitPending("alice", "phone", 2)
	ft.advance(30 * time.Second)
	got = r.clearsOf(r.relay.waitPushes(3))
	if !slices.Equal(got[2].Inbox.IDs, more[:2]) || *got[2].Badge != 1 || got[2].Inbox.Seq != uint64(out["seq"].(float64)) {
		t.Fatalf("the merged push: %+v %+v (answer %v)", got[2], got[2].Inbox, out)
	}
	// a window with nothing waiting ends; the next change goes at once
	ft.advance(30 * time.Second)
	if _, in := r.s.clr.pending(clearKey{"alice", "phone"}); in {
		t.Fatal("an idle window was kept")
	}
	if code, _, _ := r.call(alicePad, "POST", "/notifications/dismiss", map[string]any{"ids": more[2:]}); code != 200 {
		t.Fatal(code)
	}
	all := r.relay.waitPushes(4)
	if got = r.clearsOf(all); len(got) != 4 || !slices.Equal(got[3].Inbox.IDs, more[2:]) {
		t.Fatalf("after the window: %+v", got)
	}
	for _, g := range all {
		if g.Handle != "handle-phone" {
			t.Fatalf("a registration without `inbox` got one: %s", g.Handle)
		}
	}
}

// What one phone puts away goes from the others, never from itself (it
// knows). What the web does goes from the phones only where it ends the row:
// a quiet one it read or put away. A row put away there that isn't quiet
// stays on every phone, and so does its badge.
func TestInboxClearWhoIsTold(t *testing.T) {
	r, _ := clearRig(t, nil, "background")
	r.register(alice, "phone", "handle-phone", appKinds...)
	r.register(alice, "pad", "handle-pad", "inbox")
	ids := r.rowsFor("alice", 3)
	phone := auth.Principal{UserID: "alice", Via: "device", DeviceID: "phone", Gen: "d.phone"}
	if code, out, _ := r.call(phone, "POST", "/notifications/dismiss", map[string]any{"ids": ids[:1]}); code != 200 || out["counts"].(map[string]any)["badge"] != 2.0 {
		t.Fatal(code, out)
	}
	got := r.relay.waitPushes(1)
	if p := r.clearsOf(got); got[0].Handle != "handle-pad" || !slices.Equal(p[0].Inbox.IDs, ids[:1]) || *p[0].Badge != 2 {
		t.Fatalf("put away on the phone: %+v %+v", got[0], p)
	}
	// the web opens one and puts one away: they stand on the phones
	for op, id := range map[string]string{"read": ids[1], "dismiss": ids[2]} {
		code, out, _ := r.call(alice, "POST", "/notifications/"+op, map[string]any{"ids": []string{id}})
		if c := out["counts"].(map[string]any); code != 200 || out["changed"] != 1.0 || c["badge"] != 2.0 || c["app"] != 2.0 {
			t.Fatalf("%s on the web: %d %v", op, code, out)
		}
	}
	// a quiet one read there is read here: the next thing any phone hears of,
	// so nothing went for the two before it
	res, err := r.ib.Add(inbox.Note{User: "alice", Sender: inbox.SenderTile, Tile: "apps/q", Kind: "tile", Title: "q", Level: inbox.Quiet,
		Push: &inbox.Push{State: inbox.PushPushed}})
	if err != nil {
		t.Fatal(err)
	}
	if code, _, _ := r.call(alice, "POST", "/notifications/read", map[string]any{"ids": []string{res.ID}}); code != 200 {
		t.Fatal(code)
	}
	r.waitPending("alice", "pad", 1)
	got = r.relay.waitPushes(2)
	if p := r.clearsOf(got[1:]); got[1].Handle != "handle-phone" || !slices.Equal(p[0].Inbox.IDs, []string{res.ID}) || *p[0].Badge != 2 {
		t.Fatalf("a quiet one read on the web: %+v %+v", got[1], p)
	}
}

// A relay that lists no background pushes gets none, and nothing is held
// for it. Nothing goes while push is off.
func TestInboxClearNeedsBackgroundRelay(t *testing.T) {
	r, _ := clearRig(t, nil) // no features: an older relay
	r.register(alice, "phone", "handle-phone", appKinds...)
	ids := r.rowsFor("alice", 2)
	// the worker's step, here on the test's goroutine: done when it returns
	r.s.inboxClear(inbox.Cleared{User: "alice", Rows: []inbox.ClearedRow{{ID: ids[1], Via: inbox.ViaWeb}}, Badge: 1, Seq: 9})
	if _, in := r.s.clr.pending(clearKey{"alice", "phone"}); in {
		t.Fatal("held for a relay without background pushes")
	}
	// the same relay once it lists them
	r.relay.set(func() { r.relay.features = []string{"background"} })
	r.s.fmu.Lock()
	r.s.featAt = time.Time{} // read again
	r.s.fmu.Unlock()
	r.s.inboxClear(inbox.Cleared{User: "alice", Rows: []inbox.ClearedRow{{ID: ids[1], Via: inbox.ViaWeb}}, Badge: 1, Seq: 9})
	got := r.clearsOf(r.relay.waitPushes(1))
	if len(got) != 1 || !slices.Equal(got[0].Inbox.IDs, ids[1:]) || len(r.relay.pushes()) != 1 {
		t.Fatalf("pushes: %+v", got)
	}
	// push off: nothing held, nothing sent
	off, _ := clearRig(t, func(o *Options) { o.RelayURL, o.RelayKey = "", "" }, "background")
	off.register(alice, "phone", "handle-phone", appKinds...)
	oid := off.rowsFor("alice", 1)
	off.s.inboxClear(inbox.Cleared{User: "alice", Rows: []inbox.ClearedRow{{ID: oid[0], Via: inbox.ViaWeb}}})
	if _, in := off.s.clr.pending(clearKey{"alice", "phone"}); in {
		t.Fatal("held while push is off")
	}
}

// The route answers before any push work: a relay that hangs — on its
// features and on every push — delays no POST /notifications/dismiss.
func TestInboxClearNeverDelaysTheRoute(t *testing.T) {
	r, _ := clearRig(t, nil, "background")
	r.register(alice, "phone", "handle-phone", appKinds...)
	ws, push := make(chan struct{}), make(chan struct{})
	r.relay.set(func() { r.relay.blockWS = ws })
	r.relay.block = push
	released := false
	release := func() {
		if !released {
			released = true
			close(ws)
			close(push)
		}
	}
	defer release()
	// answers fails unless the route answers while the relay still hangs
	// (well inside the 15 s a features read may take)
	answers := func(ids []string) {
		t.Helper()
		done := make(chan int)
		go func() {
			code, _, _ := r.call(alicePad, "POST", "/notifications/dismiss", map[string]any{"ids": ids})
			done <- code
		}()
		select {
		case code := <-done:
			if code != 200 {
				t.Fatal(code)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("POST /notifications/dismiss waited on a hanging relay")
		}
	}
	ids := r.rowsFor("alice", 3)
	answers(ids[:1])
	// the worker now waits on the relay's features
	deadline := time.Now().Add(5 * time.Second)
	for {
		var probes int
		r.relay.set(func() { probes = r.relay.probes })
		if probes > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the worker never asked the relay")
		}
		time.Sleep(2 * time.Millisecond)
	}
	answers(ids[1:])
	// released, the first change's push goes (the second waits in the window)
	release()
	if got := r.clearsOf(r.relay.waitPushes(1)); !slices.Equal(got[0].Inbox.IDs, ids[:1]) {
		t.Fatalf("after the relay came back: %+v", got)
	}
	r.waitPending("alice", "phone", 2)
}

// 24 ids of xbind's shape, the largest badge and seq: the payload fits the
// sealed limit with room to spare, and seals under the relay's 3200.
func TestInboxClearPayloadFits(t *testing.T) {
	var ids []string
	for i := range maxClearIDs {
		ids = append(ids, fmt.Sprintf("n_%020d", i))
	}
	c := &clearNote{ids: ids, seq: ^uint64(0), badge: 9999}
	pt, err := c.payload("Zm9vYmFyYmF6cXV4Zm9vYmFy")
	if err != nil || len(pt) > maxSealed || len(pt) > 1000 {
		t.Fatalf("payload of %d bytes (limit %d): %v", len(pt), maxSealed, err)
	}
	if !strings.HasPrefix(string(pt), `{"v":1,"ws":"Zm9vYmFyYmF6cXV4Zm9vYmFy","kind":"inbox.clear","title":"","body":"","link":"","collapseId":"","badge":9999,"inbox":{"v":1,"ids":["n_`) {
		t.Fatalf("payload: %s", pt)
	}
	k, _ := ecdh.X25519().GenerateKey(nil)
	env, err := Seal(k.PublicKey().Bytes(), nil, pt)
	if err != nil || len(env.CT) > 3200 {
		t.Fatalf("sealed: %d %v", len(env.CT), err)
	}
	// were they ever too many, the oldest go first
	var many []string
	for i := range 200 {
		many = append(many, fmt.Sprintf("n_%020d", i))
	}
	pt, _ = (&clearNote{ids: many}).payload("w")
	if len(pt) > maxSealed || !strings.Contains(string(pt), many[199]) || strings.Contains(string(pt), many[0]+`"`) {
		t.Fatalf("too many: %d bytes", len(pt))
	}
}

// Bounded memory: 10,000 changes for one person whose device can't be
// reached hold at most 24 ids for it, one window, and a bounded sender
// queue — however often windows end; a person with no registration that
// takes the kind holds nothing; the hook never waits, its backlog bounded.
func TestInboxClearBounded(t *testing.T) {
	r, ft := clearRig(t, func(o *Options) { o.QueueSize, o.Workers = 8, 1 }, "background")
	r.register(alice, "phone", "handle-phone", appKinds...)
	r.relay.block = make(chan struct{}) // the relay never answers a push
	defer close(r.relay.block)
	k := clearKey{"alice", "phone"}
	for i := range 10_000 {
		r.s.inboxClear(inbox.Cleared{User: "alice", Rows: []inbox.ClearedRow{{ID: fmt.Sprintf("n_%020d", 2*i), Via: inbox.ViaWeb},
			{ID: fmt.Sprintf("n_%020d", 2*i+1), Via: inbox.ViaWeb}}, Badge: i, Seq: uint64(i)})
		if i%500 == 0 {
			ft.advance(clearEvery)
		}
		if ids, _ := r.s.clr.pending(k); len(ids) > maxClearIDs {
			t.Fatalf("change %d: %d ids wait", i, len(ids))
		}
	}
	r.s.clr.mu.Lock()
	regs, timers := len(r.s.clr.regs), len(r.s.clr.timers)
	r.s.clr.mu.Unlock()
	// a window's end sends at most one push: 21 for 20 windows, which the
	// stuck relay's queue of 8 holds only in part — the rest are dropped
	if st := r.s.snd.stats(); regs != 1 || timers != 1 || st.Queued > 8 || st.Dropped == 0 || st.Dropped+int64(st.Queued) > 21 {
		t.Fatalf("held: %d registrations, %d timers, sender %+v", regs, timers, st)
	}
	ft.mu.Lock()
	live := len(ft.ts)
	ft.mu.Unlock()
	if live != 1 {
		t.Fatalf("%d timers pending, want one per registration in its window", live)
	}
	// nobody's registration takes the kind: nothing is held
	for i := range 10_000 {
		r.s.inboxClear(inbox.Cleared{User: "bob", Rows: []inbox.ClearedRow{{ID: fmt.Sprintf("n_%020d", i), Via: inbox.ViaWeb}}})
	}
	if _, in := r.s.clr.pending(clearKey{"bob", ""}); in {
		t.Fatal("held for bob")
	}
	r.s.clr.mu.Lock()
	regs = len(r.s.clr.regs)
	r.s.clr.mu.Unlock()
	if regs != 1 {
		t.Fatalf("%d registrations held", regs)
	}
	// the hook: 10,000 calls never wait; what the worker can't take is
	// dropped (the sweep catches up)
	start := time.Now()
	for i := range 10_000 {
		r.s.inboxCleared(inbox.Cleared{User: "bob", Rows: []inbox.ClearedRow{{ID: fmt.Sprintf("n_%020d", i)}}})
	}
	if d := time.Since(start); d > 2*time.Second || len(r.s.clr.in) > clearBacklog {
		t.Fatalf("the hook: %v, backlog %d", d, len(r.s.clr.in))
	}
}

// The coalescer under concurrency (run with -race -count=20): changes for
// several registrations from many goroutines, windows ending meanwhile,
// Close in the middle — every push names at most 24 ids, nothing is held
// after Close, and no timer runs after it.
func TestInboxClearConcurrent(t *testing.T) {
	r, ft := clearRig(t, nil, "background")
	for _, d := range []string{"d0", "d1", "d2"} {
		r.register(alice, d, "handle-"+d, appKinds...)
	}
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() { // windows end
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				ft.advance(clearEvery)
			}
		}
	}()
	var adders sync.WaitGroup
	for g := range 8 {
		adders.Add(1)
		go func() {
			defer adders.Done()
			for i := range 300 {
				rows := []inbox.ClearedRow{{ID: fmt.Sprintf("n_%02d%018d", g, i), Via: inbox.ViaWeb}, {ID: fmt.Sprintf("n_%02d%018d", g, i+1000), Via: "device:d1"}}
				if i%2 == 0 {
					r.s.inboxCleared(inbox.Cleared{User: "alice", Rows: rows, Badge: i, Seq: uint64(i)})
				} else {
					r.s.inboxClear(inbox.Cleared{User: "alice", Rows: rows, Badge: i, Seq: uint64(i)})
				}
			}
		}()
	}
	adders.Wait()
	r.s.Close()
	close(stop)
	wg.Wait()
	r.s.clr.mu.Lock()
	regs := len(r.s.clr.regs)
	r.s.clr.mu.Unlock()
	if regs != 0 {
		t.Fatalf("%d registrations held after Close", regs)
	}
	ft.advance(clearEvery) // a timer left would tick a closed coalescer: nothing happens
	for _, p := range r.relay.pushes() {
		if p.Type != "background" {
			continue
		}
		if pl := r.open(p); len(pl.Inbox.IDs) > maxClearIDs || len(pl.Inbox.IDs) == 0 {
			t.Fatalf("a push named %d ids", len(pl.Inbox.IDs))
		}
	}
}
