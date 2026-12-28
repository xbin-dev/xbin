package xbin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// NotifyWaiting says the whole list — an empty one as [], never as nothing
// at all — and names what wasn't told; pictures too large for xbind cost
// nobody their notification; an xbind without the call is said, never sent
// each thing again and again.
func TestNotifyWaiting(t *testing.T) {
	t.Cleanup(func() { neverAgain("decide") }) // (refused ones here: nothing of this test's is said in another's)
	var mu sync.Mutex
	var raws []string
	most, code, answer := 0, 200, `{"ok":true,"told":1}`
	fakeGateway(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		if most > 0 && len(b) > most {
			w.WriteHeader(413)
			return
		}
		raws = append(raws, strings.TrimPrefix(r.URL.Path, "/api/xbin")+" "+string(b))
		w.WriteHeader(code)
		_, _ = w.Write([]byte(answer))
	}))
	said := func(want string) {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		if len(raws) != 1 || raws[0] != want {
			t.Errorf("said %.400s\nwant %s", strings.Join(raws, "\n"), want)
		}
		raws = nil
	}
	ctx := context.Background()
	if err := NotifyWaiting(ctx, "decide", these(Waiting{User: "alice", Key: "c-1", Title: "Decide", Body: "b", Link: "#c/1"},
		Waiting{User: "bob", Key: "c-1", Title: "Decide", Level: NotificationNormal, Kind: "due", Group: "c=1", GroupTitle: "Acme", Person: "Ann", PicturePath: "faces/ann",
			Actions: []NotificationAction{{ID: "end", Label: "Let it end", Path: "c/1/end"}}})); err != nil {
		t.Fatal(err)
	}
	said(`/notify/waiting {"list":"decide","waiting":[{"body":"b","key":"c-1","link":"#c/1","title":"Decide","user":"alice"},` +
		`{"actions":[{"call":{"path":"c/1/end"},"id":"end","label":"Let it end"}],"group":{"key":"c=1","title":"Acme"},"key":"c-1","kind":"due","level":"normal","person":{"name":"Ann"},"picture":"faces/ann","title":"Decide","user":"bob"}]}`)
	for _, none := range [][]Waiting{nil, {}} {
		if err := NotifyWaiting(ctx, "decide", these(none...)); err != nil {
			t.Fatal(err)
		}
		said(`/notify/waiting {"list":"decide","waiting":[]}`)
	}
	most = 1000
	if err := NotifyWaiting(ctx, "decide", these(Waiting{User: "alice", Key: "c-1", Title: "Decide", Picture: bytes.Repeat([]byte{1}, 2000)})); err != nil {
		t.Fatal(err)
	}
	said(`/notify/waiting {"list":"decide","waiting":[{"key":"c-1","title":"Decide","user":"alice"}]}`)

	answer = `{"ok":true,"told":0,"refused":[{"user":"bob","key":"c-2","why":"that user cannot read this tile"}]}`
	err := NotifyWaiting(ctx, "decide", these())
	var we *WaitingError
	if !errors.As(err, &we) || len(we.Refused) != 1 || we.Refused[0].User != "bob" || errors.Is(err, ErrNotifyRateLimited) ||
		err.Error() != `notify waiting: 1 of the list "decide" not told: c-2 for bob: that user cannot read this tile` {
		t.Errorf("one refused: %v", err)
	}
	answer = `{"ok":true,"refused":[{"user":"bob","key":"c-2","why":"title: required"},{"user":"a","key":"k","why":"w","later":true},{"user":"a","key":"k","why":"w"},{"user":"a","key":"k","why":"w"}]}`
	if err := NotifyWaiting(ctx, "decide", these()); !errors.Is(err, ErrNotifyRateLimited) || !strings.HasSuffix(err.Error(), "; and 1 more") {
		t.Errorf("one for the next call: %v", err)
	}
	for c, want := range map[int]error{404: ErrNotificationsUnsupported, 429: ErrNotifyRateLimited} {
		code, answer = c, `{"error":"x"}`
		raws = nil
		if err := NotifyWaiting(ctx, "decide", these(Waiting{User: "alice", Key: "c-1", Title: "Decide"})); !errors.Is(err, want) || len(raws) != 1 {
			t.Errorf("%d: %v, asked %d times", c, err, len(raws))
		}
	}
}

// these is a function that says things.
func these(things ...Waiting) func(context.Context) ([]Waiting, error) {
	return func(context.Context) ([]Waiting, error) { return things, nil }
}

// waitingGateway answers each list as the test lets it: arrived is what
// came, one at a time for a list.
func waitingGateway(t *testing.T) (arrived chan string, answer chan struct{}) {
	arrived, answer = make(chan string, 16), make(chan struct{})
	var at sync.Map // list → how many are being answered
	fakeGateway(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var body struct{ List string }
		_ = json.Unmarshal(b, &body)
		n, _ := at.LoadOrStore(body.List, new(atomic.Int32))
		if n.(*atomic.Int32).Add(1) > 1 {
			t.Error("two lists of one name at once")
		}
		arrived <- string(b)
		<-answer
		n.(*atomic.Int32).Add(-1)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	return arrived, answer
}

// A list is built when it is its call's turn: what was settled while a call
// waited isn't on the list it sends. Calls that wait together are one, by
// the function given last; a list of another name waits for none of them.
func TestNotifyWaitingBuiltInItsTurn(t *testing.T) {
	arrived, answer := waitingGateway(t)
	var mu sync.Mutex
	open := map[string]bool{"x": true}
	built := 0
	waiting := func(context.Context) (out []Waiting, _ error) {
		mu.Lock()
		defer mu.Unlock()
		built++
		for k := range open {
			out = append(out, Waiting{User: "a", Key: k, Title: "t"})
		}
		return out, nil
	}
	done := make(chan error, 16)
	say := func(list string, f func(context.Context) ([]Waiting, error)) {
		done <- NotifyWaiting(context.Background(), list, f)
	}
	go say("turns", waiting)
	if got := <-arrived; !strings.Contains(got, `"x"`) {
		t.Fatal(got)
	}
	// the first is being sent; six more come, the last once x is settled
	l, _ := waitingLists.Load("turns")
	for i := range 6 {
		if i == 5 {
			mu.Lock()
			delete(open, "x")
			mu.Unlock()
		}
		c := l.(*waitingList).call(context.Background(), waiting)
		go func() { done <- l.(*waitingList).wait(c) }()
	}
	go say("another", these(Waiting{User: "a", Key: "other", Title: "t"}))
	if got := <-arrived; !strings.Contains(got, "other") {
		t.Fatal(got)
	}
	answer <- struct{}{} // (either of the two)
	answer <- struct{}{}
	if got := <-arrived; got != `{"list":"turns","waiting":[]}` {
		t.Fatalf("after x was settled: %s", got)
	}
	answer <- struct{}{}
	for range 8 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if built != 2 || len(arrived) != 0 {
		t.Fatalf("seven calls built %d lists, %d more sent", built, len(arrived))
	}
}

// What the function can't say isn't said: its error comes back, or its
// panic as one, and nothing is sent.
func TestNotifyWaitingNotKnown(t *testing.T) {
	arrived, _ := waitingGateway(t)
	broken := errors.New("the store can't be read")
	if err := NotifyWaiting(context.Background(), "broken", func(context.Context) ([]Waiting, error) { return nil, broken }); !errors.Is(err, broken) {
		t.Errorf("an error: %v", err)
	}
	log.SetOutput(io.Discard)
	defer log.SetOutput(os.Stderr)
	if err := NotifyWaiting(context.Background(), "broken", func(context.Context) ([]Waiting, error) { panic("oh") }); err == nil || !strings.Contains(err.Error(), "panicked: oh") {
		t.Errorf("a panic: %v", err)
	}
	if err := NotifyWaiting(context.Background(), "broken", nil); err == nil {
		t.Error("no function")
	}
	if len(arrived) != 0 {
		t.Errorf("sent all the same: %s", <-arrived)
	}
}

// A lock of the function's that its caller holds doesn't hang the tile: the
// call answers what may be wrong, and the list goes once the lock is free.
func TestNotifyWaitingUnderItsLock(t *testing.T) {
	defer func(d time.Duration) { waitingPatience = d }(waitingPatience)
	waitingPatience = 20 * time.Millisecond
	arrived, answer := waitingGateway(t)
	var mu sync.Mutex
	mu.Lock()
	err := NotifyWaiting(context.Background(), "locked", func(context.Context) ([]Waiting, error) {
		mu.Lock()
		defer mu.Unlock()
		return []Waiting{{User: "a", Key: "k", Title: "t"}}, nil
	})
	if err == nil || !strings.Contains(err.Error(), "a lock that you hold") || len(arrived) != 0 {
		t.Fatalf("under the lock: %v, %d sent", err, len(arrived))
	}
	mu.Unlock()
	if got := <-arrived; !strings.Contains(got, `"k"`) {
		t.Fatal(got)
	}
	answer <- struct{}{}
	idle(t, "locked", "sent once the lock was free") // (nothing of this test's goes on into another's)
}

// A handler whose page is closed still says what waits, and what is done; and
// so does what it left to a goroutine, which outlives its request.
func TestNotifyWaitingOutlivesItsCaller(t *testing.T) {
	arrived, answer := waitingGateway(t)
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan error, 1)
	for _, say := range []func() error{
		func() error { return NotifyWaiting(gone, "gone", these()) },
		func() error { return NotifyDone(gone, "k") },
		func() error { return NotifyFinished(gone, "ann", "The export is ready", "", "") },
	} {
		go func() { done <- say() }()
		<-arrived
		answer <- struct{}{}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

// neverAgain takes back the call a list would make by itself.
func neverAgain(list string) {
	if v, ok := waitingLists.Load(list); ok {
		l := v.(*waitingList)
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.again != nil {
			l.again.Stop()
			l.again = nil
		}
	}
}

// idle waits for list's last call to be over, and none may follow by itself.
func idle(t *testing.T, list, what string) {
	t.Helper()
	v, _ := waitingLists.Load(list)
	l := v.(*waitingList)
	l.turn <- struct{}{}
	defer func() { <-l.turn }()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.again != nil || l.next != nil {
		t.Errorf("%s: it will be said again", what)
	}
}

// A list that xbind couldn't take is said again with no call of the tile's,
// as it is by then, until it is taken; one that is wrong isn't, and a call of
// the tile's takes the place of the one to come.
func TestNotifyWaitingSaidAgain(t *testing.T) {
	defer func(d time.Duration) { waitingAgain = d }(waitingAgain)
	waitingAgain = time.Millisecond
	type answer struct {
		code int
		body string
	}
	arrived, answers := make(chan string, 16), make(chan answer, 16)
	fakeGateway(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		arrived <- string(b)
		a := <-answers
		if a.code == 0 { // xbind goes as it is asked
			panic(http.ErrAbortHandler)
		}
		w.WriteHeader(a.code)
		_, _ = w.Write([]byte(a.body))
	}))
	var mu sync.Mutex
	open := []Waiting{{User: "a", Key: "x", Title: "t"}}
	waiting := func(context.Context) ([]Waiting, error) {
		mu.Lock()
		defer mu.Unlock()
		return open, nil
	}
	const ok, none = `{"ok":true}`, `{"list":"again","waiting":[]}`

	answers <- answer{429, `{"error":"too often"}`}
	if err := NotifyWaiting(context.Background(), "again", waiting); !errors.Is(err, ErrNotifyRateLimited) {
		t.Fatalf("refused: %v", err)
	}
	<-arrived
	if got := <-arrived; !strings.Contains(got, `"x"`) { // by itself
		t.Fatal(got)
	}
	mu.Lock()
	open = nil // settled, and the tile's call is lost as xbind goes
	mu.Unlock()
	answers <- answer{503, `{"error":"starting"}`}
	if got := <-arrived; got != none {
		t.Fatalf("said again, not as it is now: %s", got)
	}
	answers <- answer{}
	if got := <-arrived; got != none {
		t.Fatal(got)
	}
	answers <- answer{200, `{"ok":true,"refused":[{"user":"a","key":"y","why":"too many","later":true}]}`}
	if got := <-arrived; got != none {
		t.Fatal(got)
	}
	answers <- answer{200, ok}

	// taken, or wrong: that was all
	idle(t, "again", "taken")
	answers <- answer{400, `{"error":"list: …"}`}
	if err := NotifyWaiting(context.Background(), "again", waiting); err == nil {
		t.Fatal("no error")
	}
	<-arrived
	idle(t, "again", "wrong")

	// the tile's own call comes instead
	waitingAgain = time.Hour
	answers <- answer{429, `{}`}
	_ = NotifyWaiting(context.Background(), "again", waiting)
	<-arrived
	answers <- answer{200, ok}
	if err := NotifyWaiting(context.Background(), "again", waiting); err != nil {
		t.Fatal(err)
	}
	<-arrived
	idle(t, "again", "said by the tile")
}

// Any key a tile has for a thing works: one that xbind wouldn't take is
// written so that it does, the same each time, two that differ apart; the
// error names it as the tile has it.
func TestWaitingAnyKey(t *testing.T) {
	ok := regexp.MustCompile(`^[A-Za-z0-9._:-]{1,64}$`)
	seen := map[string]string{}
	for _, k := range []string{"req-17", "a.b_c:d-E9", strings.Repeat("x", 64), "contract/c1", "contract-c1", "contract?c1", "ann@example.org", "ünïcode é", strings.Repeat("x", 65), strings.Repeat("x", 66), " ", "\x00"} {
		w := wireKey(k)
		if !ok.MatchString(w) || w != wireKey(k) {
			t.Errorf("%q is sent as %q", k, w)
		}
		if ok.MatchString(k) && w != k {
			t.Errorf("%q was changed: %q", k, w)
		}
		if was, twice := seen[w]; twice {
			t.Errorf("%q and %q are both %q", was, k, w)
		}
		seen[w] = k
	}
	if wireKey("") != "" {
		t.Error("no key is made one") // (xbind refuses it, and says so)
	}
	fakeGateway(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"refused":[{"user":"bob","key":"` + wireKey("contract/c1") + `","why":"that user cannot read this tile"}]}`))
	}))
	var we *WaitingError
	if err := NotifyWaiting(context.Background(), "keys", these(Waiting{User: "bob", Key: "contract/c1", Title: "t"})); !errors.As(err, &we) || we.Refused[0].Key != "contract/c1" {
		t.Errorf("the error: %v", err)
	}
}
