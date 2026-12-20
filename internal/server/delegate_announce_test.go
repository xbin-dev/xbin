package server

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/inbox"
)

// What the workspace agent files in the middle of its turn is announced
// when the turn ends (D383; delegateannounce.go): listed at once, pushed
// only once announced — by the agent session that filed it, or by xbind
// itself when the agent stops or the bound passes. Every test drives the
// push plane's clock: no sleep.

// drivenClock is a clock a test moves: now, and timers that fire, in
// order, when advance passes them.
type drivenClock struct {
	mu sync.Mutex
	at time.Time
	ts []*drivenTimer
}

type drivenTimer struct {
	c    *drivenClock
	when time.Time
	f    func()
	done bool
}

func (t *drivenTimer) Stop() bool {
	t.c.mu.Lock()
	defer t.c.mu.Unlock()
	was := !t.done
	t.done = true
	return was
}

func (c *drivenClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *drivenClock) after(d time.Duration, f func()) dpushTimer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &drivenTimer{c: c, when: c.at.Add(d), f: f}
	c.ts = append(c.ts, t)
	return t
}

// forget drops every timer armed so far: a restart's (what was in memory is gone).
func (c *drivenClock) forget() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, t := range c.ts {
		t.done = true
	}
}

// advance moves the clock by d, firing each timer it passes — one armed by
// a timer that fired included — at its own time.
func (c *drivenClock) advance(d time.Duration) {
	c.mu.Lock()
	target := c.at.Add(d)
	for {
		var next *drivenTimer
		for _, t := range c.ts {
			if !t.done && !t.when.After(target) && (next == nil || t.when.Before(next.when)) {
				next = t
			}
		}
		if next == nil {
			break
		}
		next.done = true
		if next.when.After(c.at) {
			c.at = next.when
		}
		c.mu.Unlock()
		next.f()
		c.mu.Lock()
	}
	c.at = target
	c.mu.Unlock()
}

// announceWorld is pushWorld with the push plane on a driven clock, the
// real grace, and an inbox.
func announceWorld(t *testing.T) (*dWorld, *pushLog, *drivenClock, *inbox.Store) {
	w, l := pushWorld(t)
	c := &drivenClock{at: time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)}
	w.s.dpush.grace, w.s.dpush.clock, w.s.dpush.afterFn = 0, c.now, c.after // 0: delegatePushGrace
	ib := openInbox(t, w.s.Hub)
	w.s.Inbox = ib
	return w, l, c, ib
}

// askTurn files a request as the agent in the middle of a turn (?announce=turn).
func (w *dWorld) askTurn(agent cred, body string, extra ...string) delegation.Request {
	w.t.Helper()
	in := map[string]string{"method": "POST", "path": "/api/apps/mail/send", "body": body, "summary": "the agent's words"}
	for i := 0; i+1 < len(extra); i += 2 {
		in[extra[i]] = extra[i+1]
	}
	raw, _ := json.Marshal(in)
	rec := w.do(w.full, "POST", "/api/xbin/delegate/requests?announce=turn", string(raw), agent)
	if rec.Code != 200 {
		w.t.Fatalf("ask: %d %s", rec.Code, rec.Body.String())
	}
	return decode[delegation.Request](w.t, rec)
}

type announced struct {
	Requests, Changesets, Unknown []string
}

func (w *dWorld) announce(agent cred, reqs, sets []string) announced {
	w.t.Helper()
	raw, _ := json.Marshal(map[string][]string{"requests": reqs, "changesets": sets})
	rec := w.do(w.full, "POST", "/api/xbin/delegate/announce", string(raw), agent)
	if rec.Code != 200 {
		w.t.Fatalf("announce: %d %s", rec.Code, rec.Body.String())
	}
	return decode[announced](w.t, rec)
}

func collapses(pushes []AgentPush) []string {
	var out []string
	for _, p := range pushes {
		out = append(out, p.Collapse)
	}
	return out
}

// Held: listed at once — the person's list, its inbox row, the counts —
// and no push however long the turn runs short of the bound. Announced by
// the session that filed it: pushed after the grace, as at filing.
func TestAnnounceHoldsThePushUntilTheTurnEnds(t *testing.T) {
	w, l, c, ib := announceWorld(t)
	bob, person := delegateCred("d-bob"), w.cookie("bob")
	req := w.askTurn(bob, `{"n":1}`)
	if req.AnnounceBy.IsZero() || !req.AnnounceBy.Equal(c.now().Add(delegation.AnnounceBound)) {
		t.Fatalf("announceBy %v, want the clock + the bound", req.AnnounceBy)
	}
	listed := decode[struct{ Requests []delegation.Request }](t, w.do(w.full, "GET", "/api/xbin/delegate/requests", "", person))
	if len(listed.Requests) != 1 || listed.Requests[0].ID != req.ID {
		t.Fatalf("not listed at once: %+v", listed)
	}
	c.advance(delegatePushGrace + time.Second)
	if rows := wsRows(t, ib, inbox.ViewInbox); len(rows) != 1 || rows[0].Ref != "agent-approval:"+req.ID || !rows[0].Needs {
		t.Fatalf("the inbox row waits for nothing: %+v", rows)
	}
	if n, _ := ib.Counts("bob"); n.Needs != 1 {
		t.Fatalf("counts: %+v", n)
	}
	c.advance(delegation.AnnounceBound - 2*delegatePushGrace)
	if pushes, _ := l.snapshot(); len(pushes) != 0 {
		t.Fatalf("pushed mid-turn: %v", collapses(pushes))
	}
	got := w.announce(bob, []string{req.ID}, nil)
	if !slices.Equal(got.Requests, []string{req.ID}) || len(got.Unknown) != 0 {
		t.Fatalf("announce: %+v", got)
	}
	c.advance(delegatePushGrace - time.Second)
	if pushes, _ := l.snapshot(); len(pushes) != 0 {
		t.Fatalf("pushed before the grace: %v", collapses(pushes))
	}
	c.advance(time.Second)
	pushes, _ := l.snapshot()
	if len(pushes) != 1 || pushes[0].Collapse != "agent-approval:"+req.ID || pushes[0].Title != "Approval needed" || pushes[0].Row == nil || pushes[0].Row.Counts.Needs != 1 {
		t.Fatalf("after the grace: %+v", pushes)
	}
	if cur, _ := w.store.Request("bob", req.ID); !cur.AnnounceBy.IsZero() {
		t.Fatalf("still marked: %v", cur.AnnounceBy)
	}
	// nothing more: the bound has nothing to do, a second announcement neither
	w.announce(bob, []string{req.ID}, nil)
	c.advance(delegation.AnnounceBound)
	if pushes, _ := l.snapshot(); len(pushes) != 1 {
		t.Fatalf("pushed again: %v", collapses(pushes))
	}
}

// Decided or withdrawn while held: never pushed, its row resolved —
// announced or not, bound or not.
func TestAnnounceDecidedOrWithdrawnMeanwhilePushesNothing(t *testing.T) {
	w, l, c, ib := announceWorld(t)
	bob, person := delegateCred("d-bob"), w.cookie("bob")
	a, b, d := w.askTurn(bob, `{"n":1}`), w.askTurn(bob, `{"n":2}`), w.askTurn(bob, `{"n":3}`)
	c.advance(delegatePushGrace)
	w.approve(person, a.ID, "once")
	if rec := w.do(w.full, "DELETE", "/api/xbin/delegate/requests/"+b.ID, "", bob); rec.Code != 200 {
		t.Fatalf("withdraw: %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+d.ID+"/deny", "", person); rec.Code != 200 {
		t.Fatalf("deny: %d %s", rec.Code, rec.Body.String())
	}
	w.announce(bob, []string{a.ID, b.ID}, nil)
	c.advance(2 * delegation.AnnounceBound)
	if pushes, clears := l.snapshot(); len(pushes) != 0 || len(clears) != 0 {
		t.Fatalf("pushes %v, clears %v", collapses(pushes), clears)
	}
	if live := wsRows(t, ib, inbox.ViewInbox); len(live) != 0 {
		t.Fatalf("rows stand: %+v", live)
	}
}

// A replacement in the same turn: only the survivor is announced — a
// request, and a plan.
func TestAnnounceReplacedOnlyTheSurvivor(t *testing.T) {
	w, l, c, _ := announceWorld(t)
	bob := delegateCred("d-bob")
	old := w.askTurn(bob, `{"n":1}`)
	nw := w.askTurn(bob, `{"n":2}`, "replaces", old.ID)
	handle, _ := testHandles.Load("d-bob")
	mark := c.now().Add(delegation.AnnounceBound)
	plan := func(replaces *delegation.Replacement) delegation.ChangeSet {
		cs, err := w.store.NewChangeSet(delegation.ChangeSet{User: "bob", Agent: dHolder, Title: "a plan", Plan: true, Session: handle.(string), Replaces: replaces, AnnounceBy: mark,
			Items: []delegation.ChangeItem{{ChangeOp: delegation.ChangeOp{Kind: "grant.add"}}}})
		if err != nil {
			t.Fatal(err)
		}
		if cs.Replaces != nil {
			w.s.delegateEvent("bob", "changeset", cs.Replaces.ID)
		}
		w.s.delegateEvent("bob", "changeset", cs.ID)
		return cs
	}
	p1 := plan(nil)
	p2 := plan(&delegation.Replacement{ID: p1.ID})
	c.advance(time.Minute)
	if pushes, _ := l.snapshot(); len(pushes) != 0 {
		t.Fatalf("pushed mid-turn: %v", collapses(pushes))
	}
	got := w.announce(bob, []string{old.ID, nw.ID}, []string{p1.ID, p2.ID})
	if len(got.Requests) != 2 || len(got.Changesets) != 2 || len(got.Unknown) != 0 {
		t.Fatalf("announce: %+v", got)
	}
	c.advance(delegatePushGrace)
	want := []string{"agent-approval:" + nw.ID, "agent-changeset:" + p2.ID}
	pushes, _ := l.snapshot()
	if got := collapses(pushes); !slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(want))) {
		t.Fatalf("pushed %v, want only the survivors %v", got, want)
	}
}

// Nobody announced it: xbind does, at the bound — after it, the grace.
func TestAnnounceTheBoundPushesIt(t *testing.T) {
	w, l, c, _ := announceWorld(t)
	req := w.askTurn(delegateCred("d-bob"), `{"n":1}`)
	c.advance(delegation.AnnounceBound - time.Second)
	if pushes, _ := l.snapshot(); len(pushes) != 0 {
		t.Fatalf("pushed before the bound: %v", collapses(pushes))
	}
	c.advance(time.Second)
	if cur, _ := w.store.Request("bob", req.ID); !cur.AnnounceBy.IsZero() {
		t.Fatalf("the bound passed, still marked: %v", cur.AnnounceBy)
	}
	c.advance(delegatePushGrace)
	if pushes, _ := l.snapshot(); len(pushes) != 1 || pushes[0].Collapse != "agent-approval:"+req.ID {
		t.Fatalf("at the bound: %v", collapses(pushes))
	}
}

// Only the agent session that filed it announces it: another conversation
// of the same agent, another person's agent, an id that never was — one
// answer, nothing pushed sooner; the person's own session and a call
// without a session are refused outright. None of it suppresses what is
// due: the bound still pushes it.
func TestAnnounceOnlyTheFilingSession(t *testing.T) {
	w, l, c, _ := announceWorld(t)
	bob := delegateCred("d-bob")
	req := w.askTurn(bob, `{"n":1}`)
	other, err := w.store.NewAgentSession("bob", dHolder, nil, "local/test")
	if err != nil {
		t.Fatal(err)
	}
	bare := delegateCredBare("d-bob")
	bobOther := func(r *http.Request) { bare(r); r.Header.Set(HeaderAgentSession, other.ID) } // the same agent, another conversation
	got := w.announce(bobOther, []string{req.ID}, nil)
	if len(got.Requests) != 0 || !slices.Equal(got.Unknown, []string{req.ID}) {
		t.Fatalf("another conversation's announcement: %+v", got)
	}
	got = w.announce(delegateCred("d-alice"), []string{req.ID, "0123456789abcdef01234567", "not-an-id"}, nil)
	if len(got.Requests) != 0 || len(got.Unknown) != 3 {
		t.Fatalf("another person's agent: %+v", got)
	}
	for name, c := range map[string]cred{"the person": w.cookie("bob"), "no session": delegateCredBare("d-bob")} {
		if rec := w.do(w.full, "POST", "/api/xbin/delegate/announce", `{"requests":["`+req.ID+`"]}`, c); rec.Code != 403 {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	if rec := w.do(w.full, "POST", "/api/xbin/delegate/announce", `{"requests":[]}`, bob); rec.Code != 400 {
		t.Fatalf("nothing named: %d", rec.Code)
	}
	c.advance(delegation.AnnounceBound - time.Second)
	if pushes, _ := l.snapshot(); len(pushes) != 0 {
		t.Fatalf("pushed sooner by someone else's word: %v", collapses(pushes))
	}
	if cur, _ := w.store.Request("bob", req.ID); cur.AnnounceBy.IsZero() {
		t.Fatal("someone else's word cleared the mark")
	}
	c.advance(time.Second + delegatePushGrace)
	if pushes, _ := l.snapshot(); len(pushes) != 1 {
		t.Fatalf("the bound: %v", collapses(pushes))
	}
}

// Filed the old way — no mark — it is pushed after the grace, as before;
// another value of the mark is a 400. (A filing without an agent session,
// which nothing could announce, is refused by the gate before it is read.)
func TestAnnounceUnmarkedAsBefore(t *testing.T) {
	w, l, c, _ := announceWorld(t)
	plain := w.ask(delegateCred("d-bob"), "POST", "/api/apps/mail/send", `{"n":1}`)
	other := w.ask(delegateCred("d-bob"), "POST", "/api/apps/mail/send", `{"n":2}`)
	if !plain.AnnounceBy.IsZero() || !other.AnnounceBy.IsZero() {
		t.Fatalf("marked: %v %v", plain.AnnounceBy, other.AnnounceBy)
	}
	raw := w.do(w.full, "GET", "/api/xbin/delegate/requests/"+plain.ID, "", w.cookie("bob")).Body.String()
	if strings.Contains(raw, "announceBy") {
		t.Fatalf("an unmarked request says announceBy: %s", raw)
	}
	c.advance(delegatePushGrace)
	if pushes, _ := l.snapshot(); len(pushes) != 2 {
		t.Fatalf("unmarked: %v", collapses(pushes))
	}
	if rec := w.do(w.full, "POST", "/api/xbin/delegate/requests?announce=later", `{"method":"POST","path":"/api/apps/mail/send","body":"{}"}`, delegateCred("d-bob")); rec.Code != 400 {
		t.Fatalf("announce=later: %d %s", rec.Code, rec.Body.String())
	}
}

// The person pauses their agent: its turn is over and it can't announce
// (the gate refuses it everything) — xbind announces at once.
func TestAnnouncePausedXbindAnnounces(t *testing.T) {
	w, l, c, _ := announceWorld(t)
	bob := delegateCred("d-bob")
	req := w.askTurn(bob, `{"n":1}`)
	c.advance(time.Minute)
	if rec := w.do(w.full, "PUT", "/api/xbin/delegate/state", `{"paused":true}`, w.cookie("bob")); rec.Code != 200 {
		t.Fatalf("pause: %d %s", rec.Code, rec.Body.String())
	}
	c.advance(delegatePushGrace)
	if pushes, _ := l.snapshot(); len(pushes) != 1 || pushes[0].Collapse != "agent-approval:"+req.ID {
		t.Fatalf("paused: %v", collapses(pushes))
	}
}

// xbind restarted while something waited to be announced: the first read
// of it — the person's list, the agent's poll — holds it again; past its
// time, it goes.
func TestAnnounceRecalledAfterARestart(t *testing.T) {
	w, l, c, _ := announceWorld(t)
	bob := delegateCred("d-bob")
	held, late := w.askTurn(bob, `{"n":1}`), w.askTurn(bob, `{"n":2}`)
	restart := func() {
		c.forget()
		w.s.dpush = delegatePushes{clock: c.now, afterFn: c.after} // what was in memory is gone, its timers with it
	}
	restart()
	c.advance(time.Minute)
	if rec := w.do(w.full, "GET", "/api/xbin/delegate/requests/"+held.ID, "", bob); rec.Code != 200 {
		t.Fatalf("poll: %d", rec.Code)
	}
	c.advance(delegatePushGrace)
	if pushes, _ := l.snapshot(); len(pushes) != 0 {
		t.Fatalf("pushed mid-turn after the restart: %v", collapses(pushes))
	}
	w.announce(bob, []string{held.ID}, nil)
	c.advance(delegatePushGrace)
	if pushes, _ := l.snapshot(); len(pushes) != 1 || pushes[0].Collapse != "agent-approval:"+held.ID {
		t.Fatalf("announced after the restart: %v", collapses(pushes))
	}
	restart()
	c.advance(delegation.AnnounceBound) // down past its bound
	w.do(w.full, "GET", "/api/xbin/delegate/requests", "", w.cookie("bob"))
	c.advance(delegatePushGrace)
	if pushes, _ := l.snapshot(); len(pushes) != 2 || pushes[1].Collapse != "agent-approval:"+late.ID {
		t.Fatalf("past the bound after the restart: %v", collapses(pushes))
	}
}

// A turn that ends within the filing's grace: announced before the grace
// is out, it is pushed once, when the grace ends — as at filing.
func TestAnnounceWithinTheGrace(t *testing.T) {
	w, l, c, _ := announceWorld(t)
	bob := delegateCred("d-bob")
	req := w.askTurn(bob, `{"n":1}`)
	c.advance(time.Second)
	w.announce(bob, []string{req.ID}, nil)
	c.advance(delegatePushGrace - 2*time.Second)
	if pushes, _ := l.snapshot(); len(pushes) != 0 {
		t.Fatalf("before the grace: %v", collapses(pushes))
	}
	c.advance(time.Second)
	c.advance(delegation.AnnounceBound)
	if pushes, _ := l.snapshot(); len(pushes) != 1 || pushes[0].Collapse != "agent-approval:"+req.ID {
		t.Fatalf("within the grace: %v", collapses(pushes))
	}
}
