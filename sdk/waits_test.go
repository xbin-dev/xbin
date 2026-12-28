package xbin

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// waitsRig is a tile that declared a list, being served, and the xbind that
// is told of it.
type waitsRig struct {
	h      http.Handler
	told   chan string
	answer func(n int) (code int, retry, body string) // of the n-th call, from 1
	log    logged

	mu     sync.Mutex
	open   []Waiting
	err    error
	looked int
}

// logged is a log that can be read while it is written.
type logged struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logged) Write(p []byte) (int, error) { l.mu.Lock(); defer l.mu.Unlock(); return l.b.Write(p) }
func (l *logged) String() string              { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

func (r *waitsRig) waiting(context.Context) ([]Waiting, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.looked++
	return append([]Waiting(nil), r.open...), r.err
}

func (r *waitsRig) set(f func()) { r.mu.Lock(); f(); r.mu.Unlock() }

// looks waits until the function was called want times, or (below zero) that
// many times more.
func (r *waitsRig) looks(t *testing.T, want int) {
	t.Helper()
	if want < 0 {
		r.set(func() { want = r.looked - want })
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		r.mu.Lock()
		at := r.looked
		r.mu.Unlock()
		if at >= want {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("looked at %d times, not %d", at, want)
		}
	}
}

func (r *waitsRig) next(t *testing.T, want string) {
	t.Helper()
	select {
	case got := <-r.told:
		if want != "" && !strings.Contains(got, want) {
			t.Fatalf("told %s, not %s", got, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("not told: %s", want)
	}
}

func (r *waitsRig) request(method string) {
	r.h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(method, "/x", nil))
}

func newWaitsRig(t *testing.T, list string, every time.Duration, h http.Handler, answer func(n int) (int, string, string)) *waitsRig {
	r := &waitsRig{told: make(chan string, 256), answer: answer}
	n := 0
	fakeGateway(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		b, _ := io.ReadAll(q.Body)
		n++ // (one call of a list at a time)
		code, retry, body := 200, "", `{"ok":true}`
		if r.answer != nil {
			code, retry, body = r.answer(n)
		}
		if retry != "" {
			w.Header().Set("Retry-After", retry)
		}
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
		r.told <- string(b)
	}))
	was, gap := waitsEvery, waitsGap
	waitsEvery, waitsGap = every, 0
	log.SetOutput(&r.log)
	r.open = []Waiting{{User: "a", Key: "x", Title: "Decide on x"}}
	Waits(list, r.waiting)
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(func() {
		stop()
		keptLists.running.Wait()
		idleTurn(listOf(list)) // (a call it made by itself)
		neverAgain(list)
		keptLists.all, keptLists.serving = nil, nil
		waitingLists.Delete(list)
		waitsEvery, waitsGap = was, gap
		log.SetOutput(io.Discard)
	})
	r.h = serveWaits(ctx, h)
	return r
}

// A declared list is said as the tile starts to serve and after a request
// that may have changed it, once its handler is over and has let go of its
// lock; not after a GET, and not when it is as it was.
func TestWaits(t *testing.T) {
	var r *waitsRig
	settle, n := "", 0
	r = newWaitsRig(t, "decide", time.Hour, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		r.mu.Lock()
		defer r.mu.Unlock()
		switch settle {
		case "x":
			r.open = nil
		case "panic":
			r.open = []Waiting{{User: "a", Key: "y", Title: "Decide on y"}}
			panic(http.ErrAbortHandler)
		}
	}), nil)
	r.next(t, `"key":"x"`)
	r.request("GET")
	r.set(func() { n = r.looked })
	r.request("POST") // changes nothing: looked at, and not said
	r.looks(t, n+1)
	settle = "x"
	r.request("DELETE")
	r.next(t, `{"list":"decide","waiting":[]}`)
	settle = "panic"
	func() {
		defer func() { _ = recover() }()
		r.request("POST")
	}()
	r.next(t, `"key":"y"`)
	if len(r.told) != 0 {
		t.Fatalf("said again: %s", <-r.told)
	}
	// the tile's own call says it whatever it is
	if err := NotifyWaiting(context.Background(), "decide", r.waiting); err != nil {
		t.Fatal(err)
	}
	r.next(t, `"key":"y"`)
}

// What time alone changes is said with no request; the same things in
// another order are the same list.
func TestWaitsByTime(t *testing.T) {
	r := newWaitsRig(t, "due", time.Millisecond, nil, nil)
	r.next(t, `"key":"x"`)
	r.set(func() { r.open = append(r.open, Waiting{User: "b", Key: "y", Title: "t"}) })
	r.next(t, `"key":"y"`)
	r.set(func() { r.open[0], r.open[1] = r.open[1], r.open[0] })
	r.looks(t, -5)
	if len(r.told) != 0 {
		t.Fatalf("the same list was said again: %s", <-r.told)
	}
	r.set(func() { r.open = r.open[:0] })
	r.next(t, `"waiting":[]`)
}

// What the function can't say ends nobody's: it is asked again, and the log
// has why, once.
func TestWaitsNotKnown(t *testing.T) {
	r := newWaitsRig(t, "broken", time.Millisecond, nil, nil)
	r.next(t, `"key":"x"`)
	r.set(func() { r.err, r.open = errors.New("the store can't be read"), nil })
	r.looks(t, -5)
	r.set(func() { r.err = nil })
	r.next(t, `"waiting":[]`)
	if n := strings.Count(r.log.String(), "the store can't be read"); n != 1 {
		t.Fatalf("logged %d times:\n%s", n, r.log.String())
	}
}

// Where xbind says when to come again, no request of a person's makes it
// come sooner: what changed meanwhile is in the call that comes then.
func TestWaitsNotBefore(t *testing.T) {
	r := newWaitsRig(t, "busy", time.Hour, http.NotFoundHandler(), func(n int) (int, string, string) {
		if n == 1 {
			return 429, "3600", `{"error":"too often"}`
		}
		return 200, "", `{"ok":true}`
	})
	r.next(t, `"key":"x"`)
	l := listOf("busy")
	idleTurn(l)
	r.set(func() { r.open = nil })
	k := keptLists.all[0]
	for range 5 {
		r.request("POST")
		for len(k.changed) > 0 { // (taken up by keep, which leaves it at that)
			time.Sleep(time.Millisecond)
		}
	}
	r.request("POST")
	for len(k.changed) > 0 {
		time.Sleep(time.Millisecond)
	}
	if len(r.told) != 0 {
		t.Fatalf("before its time: %s", <-r.told)
	}
	l.mu.Lock()
	again := l.again
	l.mu.Unlock()
	if again == nil {
		t.Fatal("it isn't said again by itself")
	}
	again.Reset(0) // the hour is over
	r.next(t, `"waiting":[]`)
}

// An xbind that has no such call is said once in the log, and left alone.
func TestWaitsOnAnOlderXbind(t *testing.T) {
	r := newWaitsRig(t, "old", time.Millisecond, nil, func(int) (int, string, string) { return 404, "", "404 page not found" })
	r.next(t, "")
	keptLists.running.Wait() // it stopped by itself
	if len(r.told) != 0 || strings.Count(r.log.String(), "older than NotifyWaiting") != 1 {
		t.Fatalf("%d more calls, log:\n%s", len(r.told), r.log.String())
	}
}

// idleTurn waits for l's last call to be over.
func idleTurn(l *waitingList) { l.turn <- struct{}{}; <-l.turn }
