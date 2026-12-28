package push

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/inbox"
	"github.com/xbin-dev/xbin/internal/util"
)

// waitRig is an inbox rig that says lists of what waits: apps/cal is read by
// alice and carol, until the test says otherwise.
type waitRig struct {
	*inboxRig
	mu    sync.Mutex
	reads map[string]bool
	at    time.Time
	is    string // which tile is at apps/cal
}

func newWaitRig(t *testing.T, mod func(*Options)) *waitRig {
	w := &waitRig{reads: map[string]bool{"alice": true, "carol": true}, at: time.Now(), is: "first"}
	w.inboxRig = newInboxRig(t, func(o *Options) {
		o.CanRead = func(user, tile string) bool {
			w.mu.Lock()
			defer w.mu.Unlock()
			return w.reads[user]
		}
		o.Now = func() time.Time { w.mu.Lock(); defer w.mu.Unlock(); return w.at }
		o.Acts.TileIs = func(string) string { w.mu.Lock(); defer w.mu.Unlock(); return w.is }
		if mod != nil {
			mod(o)
		}
	})
	w.mux.HandleFunc("POST /notify/waiting", w.s.WaitingHandler(nil))
	return w
}

func (w *waitRig) set(fn func()) { w.mu.Lock(); fn(); w.mu.Unlock() }

// wait is one thing that waits for user.
func wait(user, key, title string) map[string]any {
	return map[string]any{"user": user, "key": key, "title": title, "link": "#" + key}
}

// say says the whole list "decide", and answers what xbind made of it.
func (w *waitRig) say(things ...map[string]any) waitingAnswer {
	w.t.Helper()
	return w.sayAs(cal, things...)
}

func (w *waitRig) sayAs(p auth.Principal, things ...map[string]any) waitingAnswer {
	w.t.Helper()
	if things == nil {
		things = []map[string]any{}
	}
	b, _ := json.Marshal(map[string]any{"list": "decide", "waiting": things})
	req := httptest.NewRequest("POST", "/notify/waiting", bytes.NewReader(b))
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, req.WithContext(auth.WithPrincipal(req.Context(), p)))
	var a waitingAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil || rec.Code != 200 {
		w.t.Fatalf("say: %d %s", rec.Code, rec.Body)
	}
	return a
}

// told is an answer's numbers: told, standing, changed, done, refused.
func (a waitingAnswer) told() [5]int {
	return [5]int{a.Told, a.Standing, a.Changed, a.Done, len(a.Refused)}
}

// standing are the keys of user's rows that stand, of the list decide.
func (w *waitRig) standing(user string) (keys []string) {
	for _, r := range w.rows(user, inbox.ViewInbox) {
		if key, ok := strings.CutPrefix(r.Ref, "~w:g:decide:"); ok && r.State == inbox.Unread {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}

func (w *waitRig) rowOf(user, key string) inbox.Row {
	w.t.Helper()
	for _, r := range w.rows(user, inbox.ViewAll) {
		if r.Ref == "~w:g:decide:"+key {
			return r
		}
	}
	w.t.Fatalf("%s has no row of %s", user, key)
	return inbox.Row{}
}

// What is new is told, once, however often the list is said; what isn't on
// it any more is done for everyone, on their phones too; and with the same
// key again it is new.
func TestWaitingToldOnceUntilDone(t *testing.T) {
	w := newWaitRig(t, nil)
	w.relay.set(func() { w.relay.features = []string{"background"} })
	w.register(alice, "phone", "handle-alice-1", "tile", "inbox")
	list := []map[string]any{wait("alice", "c-1", "Decide on Acme"), wait("carol", "c-1", "Decide on Acme"), wait("alice", "c-2", "Decide on Foo")}
	if a := w.say(list...); a.told() != [5]int{3, 0, 0, 0, 0} || a.Hint != "" {
		t.Fatalf("first: %+v", a)
	}
	w.relay.waitPushes(2)
	row := w.rowOf("alice", "c-1")
	if row.Level != inbox.Important || !row.Needs || row.Title != "Decide on Acme" || row.Link != "c/apps/cal/#c-1" || row.Sender != inbox.SenderTile || row.Kind != "tile" {
		t.Fatalf("its row: %+v", row)
	}
	for range 3 {
		if a := w.say(list...); a.told() != [5]int{0, 3, 0, 0, 0} {
			t.Fatalf("said again: %+v", a)
		}
	}
	if got := w.rowOf("alice", "c-1"); got.Seq != row.Seq {
		t.Fatalf("said again, its row moved: %+v", got)
	}
	if a := w.say(list[2]); a.told() != [5]int{0, 1, 0, 2, 0} {
		t.Fatalf("c-1 is settled: %+v", a)
	}
	if got := w.rowOf("alice", "c-1"); got.State != inbox.Resolved || got.Via != inbox.ViaSource {
		t.Fatalf("done: %+v", got)
	}
	if got := w.rowOf("carol", "c-1"); got.State != inbox.Resolved {
		t.Fatalf("done, for the other too: %+v", got)
	}
	if c := w.clearsOf(w.relay.waitPushes(3)); len(c) != 1 || !slices.Equal(c[0].Inbox.IDs, []string{row.ID}) {
		t.Fatalf("off her phone: %+v", c)
	}
	if a := w.say(list[0], list[2]); a.told() != [5]int{1, 1, 0, 0, 0} {
		t.Fatalf("it waits again: %+v", a)
	}
	if got := w.rowOf("alice", "c-1"); got.State != inbox.Unread || got.Count != 2 {
		t.Fatalf("told again: %+v", got)
	}
	w.relay.waitPushes(4)
	if a := w.say(); a.told() != [5]int{0, 0, 0, 2, 0} || len(w.standing("alice")) != 0 {
		t.Fatalf("nothing waits: %+v, %v", a, w.standing("alice"))
	}
	n := 0 // (the last clearing push waits for its window's end: inboxclear.go)
	for _, p := range w.relay.pushes() {
		if w.open(p).Kind == "tile" {
			n++
		}
	}
	if n != 3 {
		t.Fatalf("%d told on her phone, want 3", n)
	}
}

// A changed title, body or link is written where the thing stands: no push,
// not to the top, not another send; its buttons stay those she was shown.
// What she put away stays so, and the answer doesn't say that it is.
func TestWaitingChangedInPlace(t *testing.T) {
	w := newWaitRig(t, nil)
	w.register(alice, "phone", "handle-alice-1")
	thing := wait("alice", "c-1", "Decide on Acme")
	thing["actions"] = []map[string]any{{"id": "end", "label": "Let it end", "call": map[string]any{"path": "c/1/end"}}}
	w.say(thing, wait("alice", "c-2", "Decide on Foo"))
	w.relay.waitPushes(2)
	was := w.rowOf("alice", "c-1")
	thing["title"], thing["body"], thing["link"] = "Decide on Acme Ltd", "It ends on 3 January.", "#c-1&renamed"
	thing["actions"] = []map[string]any{{"id": "end", "label": "Drop it", "call": map[string]any{"path": "c/1/drop"}}}
	thing["level"] = "normal"
	if a := w.say(thing, wait("alice", "c-2", "Decide on Foo")); a.told() != [5]int{0, 2, 1, 0, 0} {
		t.Fatalf("changed: %+v", a)
	}
	got := w.rowOf("alice", "c-1")
	if got.Title != "Decide on Acme Ltd" || got.Body != "It ends on 3 January." || got.Link != "c/apps/cal/#c-1&renamed" || got.Seq <= was.Seq {
		t.Fatalf("its words: %+v", got)
	}
	if got.Count != was.Count || got.Updated != was.Updated || got.State != inbox.Unread || got.Level != inbox.Important || got.Actions[0].Label != "Let it end" {
		t.Fatalf("all else as it was: %+v", got)
	}
	// put away on the web: it stands on the phone alone, changed or not
	if _, _, _, err := w.ib.SetState("alice", inbox.Selector{IDs: []string{was.ID}}, inbox.OpDismiss, inbox.ViaWeb); err != nil {
		t.Fatal(err)
	}
	thing["body"] = "It ends tomorrow."
	if a := w.say(thing, wait("alice", "c-2", "Decide on Foo")); a.told() != [5]int{0, 2, 1, 0, 0} {
		t.Fatalf("put away, changed: %+v", a)
	}
	if got := w.rowOf("alice", "c-1"); got.Body != "It ends tomorrow." || got.State != inbox.Dismissed || got.Away == nil || got.Away.App != 0 {
		t.Fatalf("put away on the web alone: %+v", got)
	}
	// …and on the phone: over for her, while it waits
	if _, _, _, err := w.ib.SetState("alice", inbox.Selector{IDs: []string{was.ID}}, inbox.OpDismiss, "device:phone"); err != nil {
		t.Fatal(err)
	}
	thing["body"] = "It ends today."
	for i, want := range [][5]int{{0, 2, 1, 0, 0}, {0, 2, 0, 0, 0}} {
		if a := w.say(thing, wait("alice", "c-2", "Decide on Foo")); a.told() != want {
			t.Fatalf("put away everywhere, %d: %+v", i, a)
		}
	}
	if got := w.rowOf("alice", "c-1"); got.State != inbox.Dismissed || got.Body != "It ends today." {
		t.Fatalf("put away stays so: %+v", got)
	}
	// done all the same, and history says that
	w.say(wait("alice", "c-2", "Decide on Foo"))
	if got := w.rowOf("alice", "c-1"); got.State != inbox.Resolved {
		t.Fatalf("done after it was put away: %+v", got)
	}
	if n := len(w.relay.pushes()); n != 2 {
		t.Fatalf("%d pushes, want the first two", n)
	}
}

// One that can't be told is said back with why, costs the others nothing,
// and ends nothing that stands: it is on the list, whatever is wrong with it.
func TestWaitingRefusesEachAlone(t *testing.T) {
	w := newWaitRig(t, nil)
	w.say(wait("alice", "ok", "Fine"), wait("alice", "bad", "Fine for now"), wait("alice", "far", "Fine"))
	with := func(e map[string]any, k string, v any) map[string]any { e[k] = v; return e }
	list := []map[string]any{
		with(wait("alice", "bad", "x"), "link", "/etc"), // (stands since)
		wait("alice", "ok", "Fine"), wait("alice", "ok", "Twice"),
		wait("", "a", "x"), wait("bob", "b", "x"), wait("alice", "no key!", "x"), wait("alice", "c", " "),
		with(wait("alice", "d", "x"), "level", "quiet"), with(wait("alice", "e", "x"), "level", "loud"), with(wait("alice", "f", "x"), "kind", "Not a kind"),
		with(wait("alice", "g", "x"), "actions", []map[string]any{{"id": "x", "label": "x", "call": map[string]any{"path": "/api/apps/other/x"}}}),
		with(wait("alice", "h", "x"), "title", 5), with(wait("alice", "far", "x"), "group", "not an object"), // (stands since)
		wait("carol", "i", "New"),
	}
	a := w.say(list...)
	if a.told() != [5]int{1, 1, 0, 0, 12} {
		t.Fatalf("%+v", a)
	}
	for i, want := range []string{"link: relative", "twice", "user: the id", "key: the thing", "title: required", "isn't quiet", "level:", "kind:", "actions[0]", "can't be read", "can't be read"} {
		if got := a.Refused[i]; !strings.Contains(got.Why, want) || got.Later {
			t.Errorf("%d: %+v, want %q", i, got, want)
		}
	}
	if got := a.Refused[len(a.Refused)-1]; got.User != "bob" || got.Why != "that user cannot read this tile" {
		t.Errorf("who can't read it: %+v", got)
	}
	if got := w.standing("alice"); !slices.Equal(got, []string{"bad", "far", "ok"}) {
		t.Fatalf("hers stand: %v", got)
	}
	if h := w.s.NotifyHint("apps/cal"); !strings.HasPrefix(h, "Something on the list decide isn't told: ") || strings.Contains(h, "alice") {
		t.Fatalf("who builds the tile reads: %q", h)
	}
}

// Past what is read of one list the rest is on it all the same.
func TestWaitingCutOffEndsNothing(t *testing.T) {
	w := newWaitRig(t, nil)
	w.say(wait("alice", "last", "It waits"))
	var list []map[string]any
	for i := range maxWaiting {
		list = append(list, wait("nobody", fmt.Sprint("n", i), "x"))
	}
	a := w.say(append(list, wait("alice", "last", "It waits"), wait("alice", "new", "x"))...)
	if a.Done != 0 || a.Told != 0 || !slices.Equal(w.standing("alice"), []string{"last"}) {
		t.Fatalf("told %d, done %d, standing %v", a.Told, a.Done, w.standing("alice"))
	}
}

// New ones past the rate are told by the next call, each once; the list goes
// quiet for none, and what stands isn't touched by it.
func TestWaitingPastTheRate(t *testing.T) {
	w := newWaitRig(t, func(o *Options) { o.Limits = Limits{Waiting: Rate{PerHour: 60, Burst: 2}} })
	var list []map[string]any
	for i := range 5 {
		list = append(list, wait("alice", fmt.Sprint("c-", i), "Decide"))
	}
	a := w.say(list...)
	if a.told() != [5]int{2, 0, 0, 0, 3} || !a.Refused[0].Later || a.RetryAfter != 60 || a.Hint != "" {
		t.Fatalf("%+v", a)
	}
	if a := w.say(list...); a.told() != [5]int{0, 2, 0, 0, 3} {
		t.Fatalf("at once again: %+v", a)
	}
	w.set(func() { w.at = w.at.Add(2 * time.Minute) })
	if a := w.say(list...); a.told() != [5]int{2, 2, 0, 0, 1} {
		t.Fatalf("two minutes later: %+v", a)
	}
	w.set(func() { w.at = w.at.Add(2 * time.Minute) })
	if a := w.say(list...); a.told() != [5]int{1, 4, 0, 0, 0} {
		t.Fatalf("and two more: %+v", a)
	}
	for _, r := range w.rows("alice", inbox.ViewInbox) {
		if r.Level == inbox.Quiet || r.Count != 1 {
			t.Errorf("%+v", r)
		}
	}
}

// Who can no longer read the tile is told nothing, and what they were told
// is off their screens; back, it is new to them. A tile learns of as many
// such people as it may tell new things, each counted once.
func TestWaitingForWhoLeft(t *testing.T) {
	w := newWaitRig(t, func(o *Options) { o.Limits = Limits{Waiting: Rate{PerHour: 60, Burst: 4}} })
	list := []map[string]any{wait("alice", "c-1", "Decide"), wait("carol", "c-1", "Decide")}
	w.say(list...)
	w.set(func() { w.reads["carol"] = false })
	for i, want := range [][5]int{{0, 1, 0, 1, 1}, {0, 1, 0, 0, 1}, {0, 1, 0, 0, 1}, {0, 1, 0, 0, 1}} {
		if a := w.say(list...); a.told() != want || a.Refused[0].Later || a.Refused[0].User != "carol" {
			t.Fatalf("%d after she left: %+v", i, a)
		}
	}
	if got := w.rowOf("carol", "c-1"); got.State != inbox.Resolved {
		t.Fatalf("hers: %+v", got)
	}
	// (one left: three were spent on two people and on her)
	a := w.say(append(list, wait("x1", "k", "x"), wait("x2", "k", "x"))...)
	if len(a.Refused) != 3 || a.Refused[1].Later || !a.Refused[2].Later || a.Refused[2].Why != waitingLater {
		t.Fatalf("whom else it asks about: %+v", a)
	}
	w.set(func() { w.reads["carol"], w.at = true, w.at.Add(time.Hour) })
	if a := w.say(list...); a.told() != [5]int{1, 1, 0, 0, 0} {
		t.Fatalf("back: %+v", a)
	}
}

// A person who turned the tile off is told nothing and it isn't said; once
// they turn it on, what waits then is new. One who muted it has it quiet.
func TestWaitingForWhoTurnedItOff(t *testing.T) {
	w := newWaitRig(t, nil)
	list := []map[string]any{wait("alice", "c-1", "Decide")}
	capAt := func(c string) {
		t.Helper()
		if err := w.ib.SetPrefs("alice", inbox.Prefs{Sources: map[string]string{"apps/cal": c}}); err != nil {
			t.Fatal(err)
		}
	}
	capAt(inbox.CapOff)
	for range 2 {
		if a := w.say(list...); a.told() != [5]int{} || len(w.rows("alice", inbox.ViewAll)) != 0 {
			t.Fatalf("off: %+v", a)
		}
	}
	capAt(inbox.CapQuiet)
	for i, want := range [][5]int{{1, 0, 0, 0, 0}, {0, 1, 0, 0, 0}} {
		if a := w.say(list...); a.told() != want {
			t.Fatalf("muted, %d: %+v", i, a)
		}
	}
	if r := w.rowOf("alice", "c-1"); r.Level != inbox.Quiet || !r.Needs {
		t.Fatalf("muted: %+v", r)
	}
	w.say()
	if r := w.rowOf("alice", "c-1"); r.State != inbox.Resolved {
		t.Fatalf("done: %+v", r)
	}
}

// Two calls at once: the one that came later is what holds, and what both
// name is told once — however long the first takes (its picture is being
// fetched as the second comes).
func TestWaitingOneCallAtATime(t *testing.T) {
	fetching, answer := make(chan struct{}, 1), make(chan struct{})
	w := newWaitRig(t, func(o *Options) {
		o.Pictures.Get = func(context.Context, auth.Principal, string, int) (int, []byte) {
			fetching <- struct{}{}
			<-answer
			return 404, nil
		}
	})
	slow := wait("alice", "both", "Decide")
	slow["picture"] = "faces/ann"
	first := make(chan waitingAnswer, 1)
	go func() { first <- w.say(slow, wait("alice", "settled", "Decide")) }()
	<-fetching
	second := make(chan waitingAnswer, 1)
	go func() { second <- w.say(slow) }()
	for { // the second waits for its turn
		w.s.lists.mu.Lock()
		n := 0
		for _, x := range w.s.lists.m {
			n += x.n
		}
		w.s.lists.mu.Unlock()
		if n == 2 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if len(w.rows("alice", inbox.ViewAll)) != 0 {
		t.Fatal("the second went first")
	}
	close(answer)
	if a := <-first; a.told() != [5]int{2, 0, 0, 0, 0} || !strings.Contains(a.Hint, "picture was left out") {
		t.Fatalf("the first: %+v", a)
	}
	if a := <-second; a.told() != [5]int{0, 1, 0, 1, 0} {
		t.Fatalf("the second: %+v", a)
	}
	if got := w.standing("alice"); !slices.Equal(got, []string{"both"}) || w.rowOf("alice", "both").Count != 1 {
		t.Fatalf("what holds: %v", got)
	}
	w.s.lists.mu.Lock()
	defer w.s.lists.mu.Unlock()
	if len(w.s.lists.m) != 0 {
		t.Fatalf("turns nobody takes are kept: %v", w.s.lists.m)
	}
}

// A list's turn has room for a few; one more is told to come back, and one
// whose caller went leaves it.
func TestListTurns(t *testing.T) {
	var l listLocks
	free, err := l.lock(context.Background(), "k")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	gone := make(chan error, maxListQueue)
	for range maxListQueue - 1 {
		go func() { _, err := l.lock(ctx, "k"); gone <- err }()
	}
	for {
		l.mu.Lock()
		n := l.m["k"].n
		l.mu.Unlock()
		if n == maxListQueue {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if _, err := l.lock(context.Background(), "k"); err != errListBusy {
		t.Fatalf("one too many: %v", err)
	}
	cancel()
	for range maxListQueue - 1 {
		if err := <-gone; err != context.Canceled {
			t.Fatal(err)
		}
	}
	free()
	if free, err := l.lock(context.Background(), "k"); err != nil {
		t.Fatal(err)
	} else if free(); len(l.m) != 0 {
		t.Fatal("kept")
	}
}

// A list and a notification of the same key are two things: neither's end
// is the other's. Lists of two names too.
func TestWaitingKeysAreItsOwn(t *testing.T) {
	w := newWaitRig(t, nil)
	w.say(wait("alice", "c-1", "On the list"))
	if code, out, _ := w.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": "By itself", "collapseId": "c-1", "needs": true}); code != 202 {
		t.Fatal(code, out)
	}
	if code, out, _ := w.call(cal, "POST", "/notify/waiting", map[string]any{"list": "sign", "waiting": []any{wait("alice", "c-1", "Another list")}}); code != 200 || out["told"] != 1.0 {
		t.Fatal(code, out)
	}
	states := func() (out []string) {
		for _, r := range w.rows("alice", inbox.ViewAll) {
			out = append(out, r.Title+" "+string(r.State))
		}
		slices.Sort(out)
		return out
	}
	w.call(cal, "POST", "/notify/resolve", map[string]any{"ref": "c-1"})
	if got := states(); !slices.Equal(got, []string{"Another list unread", "By itself resolved", "On the list unread"}) {
		t.Fatal(got)
	}
	if code, _, _ := w.call(cal, "POST", "/notify/resolve", map[string]any{"ref": "~w:g:decide:c-1"}); code != 400 {
		t.Fatalf("a tile names a list's ref: %d", code)
	}
	w.say()
	if got := states(); !slices.Equal(got, []string{"Another list unread", "By itself resolved", "On the list resolved"}) {
		t.Fatal(got)
	}
}

// Who may say what waits: a tile's backend; a person's partition for its
// person, beside the global instance's list of the same name; no page, no
// terminal, no workspace agent, nobody signed in as themselves.
func TestWaitingWho(t *testing.T) {
	w := newWaitRig(t, nil)
	hers := cal
	hers.Partition = util.UserPartition("alice")
	w.say(wait("alice", "c-1", "Everyone's"))
	if a := w.sayAs(hers, wait("", "p-1", "Her own"), wait("carol", "p-1", "x")); a.told() != [5]int{1, 0, 0, 0, 1} || !strings.Contains(a.Refused[0].Why, "only its person") {
		t.Fatalf("her partition: %+v", a)
	}
	w.say() // the global instance sees none of hers, and ends none
	if got := w.rows("alice", inbox.ViewInbox); len(got) != 1 || got[0].Title != "Her own" {
		t.Fatalf("after the global instance's: %+v", got)
	}
	defer auth.TestSealDelegate(testHolder)()
	for name, p := range map[string]auth.Principal{
		"a page": {Component: "apps/cal", UserID: "alice", Via: "frame"}, "a terminal": aliceShell, "a person": alice, "the root token": owner,
		"a workspace agent": {Component: testHolder, Via: "instance", Partition: util.UserPartition("alice")},
	} {
		if code, out, _ := w.call(p, "POST", "/notify/waiting", map[string]any{"list": "decide", "waiting": []any{}}); code != 403 {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
}

// What isn't a list changes nothing: without one, too long to read, of a
// name that can't be one, or one name too many.
func TestWaitingNotAList(t *testing.T) {
	w := newWaitRig(t, nil)
	w.say(wait("alice", "c-1", "Decide"))
	for i := range maxWaitingLists - 1 {
		if code, out, _ := w.call(cal, "POST", "/notify/waiting", map[string]any{"list": fmt.Sprint("day-", i), "waiting": []any{wait("alice", "k", "x")}}); code != 200 {
			t.Fatal(code, out)
		}
	}
	for name, c := range map[string]struct {
		code int
		body map[string]any
	}{
		"no waiting":   {400, map[string]any{"list": "decide"}},
		"null":         {400, map[string]any{"list": "decide", "waiting": nil}},
		"no name":      {400, map[string]any{"waiting": []any{}}},
		"a colon":      {400, map[string]any{"list": "de:cide", "waiting": []any{}}},
		"too long":     {413, map[string]any{"list": "decide", "waiting": []any{}, "pad": strings.Repeat("x", maxNotifyBody)}},
		"one too many": {400, map[string]any{"list": "day-99", "waiting": []any{wait("alice", "k", "x")}}},
	} {
		if code, out, _ := w.call(cal, "POST", "/notify/waiting", c.body); code != c.code {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
	if got := w.standing("alice"); !slices.Equal(got, []string{"c-1"}) {
		t.Fatalf("it stands: %v", got)
	}
	// one that is empty again has room for another
	w.call(cal, "POST", "/notify/waiting", map[string]any{"list": "day-0", "waiting": []any{}})
	if code, out, _ := w.call(cal, "POST", "/notify/waiting", map[string]any{"list": "day-99", "waiting": []any{wait("alice", "k", "x")}}); code != 200 {
		t.Errorf("after one ended: %d %v", code, out)
	}
}

// Another tile made at the path told nobody: its list is new, though a row
// of the first stands under the same name.
func TestWaitingOfAnotherTile(t *testing.T) {
	w := newWaitRig(t, nil)
	w.say(wait("alice", "c-1", "Decide"), wait("alice", "c-2", "Decide"))
	w.set(func() { w.is = "second" })
	if a := w.say(wait("alice", "c-1", "Another tile's")); a.told() != [5]int{1, 0, 0, 1, 0} {
		t.Fatalf("%+v", a)
	}
	if r := w.rowOf("alice", "c-1"); r.Title != "Another tile's" || r.Count != 2 {
		t.Fatalf("%+v", r)
	}
}

// Without an inbox nothing remembers who was told: refused, and nobody is
// told each time anew.
func TestWaitingWithoutAnInbox(t *testing.T) {
	r := newRig(t, nil)
	r.register(alice, "phone", "handle-alice-1")
	r.mux.HandleFunc("POST /notify/waiting", r.s.WaitingHandler(nil))
	if code, out, _ := r.call(cal, "POST", "/notify/waiting", map[string]any{"list": "decide", "waiting": []any{wait("alice", "c-1", "x")}}); code != http.StatusServiceUnavailable || len(r.relay.pushes()) != 0 {
		t.Fatal(code, out)
	}
}

// A deployment that isn't the primary tells nobody and ends nothing; each
// thing is listed as would-notify once while it is on the list.
func TestWaitingHeld(t *testing.T) {
	r, h, _ := heldRig(t, nil)
	r.mux.HandleFunc("POST /held/waiting", r.s.WaitingHandler(h))
	dev := auth.Principal{Component: "apps/cal", Via: "instance", Deployment: "dev"}
	say := func(things ...any) {
		t.Helper()
		if things == nil {
			things = []any{}
		}
		if code, out, _ := r.call(dev, "POST", "/held/waiting", map[string]any{"list": "decide", "waiting": things}); code != 200 || out["suppressed"] != true {
			t.Fatal(code, out)
		}
	}
	titles := func() (out []string) {
		for _, n := range h.WouldNotify("apps/cal", "dev") {
			out = append(out, n.To+" "+n.Title)
		}
		return out
	}
	say(wait("alice", "a", "A"))
	say(wait("alice", "a", "A"), wait("alice", "b", "B"))
	say(wait("alice", "a", "A"), wait("alice", "b", "B"))
	if got := titles(); !slices.Equal(got, []string{"user:alice B", "user:alice A"}) {
		t.Fatal(got)
	}
	say()
	say(wait("alice", "a", "A"))
	if got := titles(); len(got) != 3 {
		t.Fatalf("it waits again: %v", got)
	}
	gone := dev
	gone.Deployment = "gone"
	if code, _, _ := r.call(gone, "POST", "/held/waiting", map[string]any{"list": "decide", "waiting": []any{}}); code != http.StatusGone {
		t.Fatalf("a deployment that is gone: %d", code)
	}
}
