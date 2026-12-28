package xbin

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// NotifyWaiting says the whole list — an empty one as [], never as nothing
// at all — and names what wasn't told; pictures too large for xbind cost
// nobody their notification; an xbind without the call is said, never sent
// each thing again and again.
func TestNotifyWaiting(t *testing.T) {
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
	if err := NotifyWaiting(ctx, "decide", []Waiting{{User: "alice", Key: "c-1", Title: "Decide", Body: "b", Link: "#c/1"},
		{User: "bob", Key: "c-1", Title: "Decide", Level: NotificationNormal, Kind: "due", Group: "c=1", GroupTitle: "Acme", Person: "Ann", PicturePath: "faces/ann",
			Actions: []NotificationAction{{ID: "end", Label: "Let it end", Path: "c/1/end"}}}}); err != nil {
		t.Fatal(err)
	}
	said(`/notify/waiting {"list":"decide","waiting":[{"body":"b","key":"c-1","link":"#c/1","title":"Decide","user":"alice"},` +
		`{"actions":[{"call":{"path":"c/1/end"},"id":"end","label":"Let it end"}],"group":{"key":"c=1","title":"Acme"},"key":"c-1","kind":"due","level":"normal","person":{"name":"Ann"},"picture":"faces/ann","title":"Decide","user":"bob"}]}`)
	for _, none := range [][]Waiting{nil, {}} {
		if err := NotifyWaiting(ctx, "decide", none); err != nil {
			t.Fatal(err)
		}
		said(`/notify/waiting {"list":"decide","waiting":[]}`)
	}
	most = 1000
	if err := NotifyWaiting(ctx, "decide", []Waiting{{User: "alice", Key: "c-1", Title: "Decide", Picture: bytes.Repeat([]byte{1}, 2000)}}); err != nil {
		t.Fatal(err)
	}
	said(`/notify/waiting {"list":"decide","waiting":[{"key":"c-1","title":"Decide","user":"alice"}]}`)

	answer = `{"ok":true,"told":0,"refused":[{"user":"bob","key":"c-2","why":"that user cannot read this tile"}]}`
	err := NotifyWaiting(ctx, "decide", nil)
	var we *WaitingError
	if !errors.As(err, &we) || len(we.Refused) != 1 || we.Refused[0].User != "bob" || errors.Is(err, ErrNotifyRateLimited) ||
		err.Error() != `notify waiting: 1 of the list "decide" not told: c-2 for bob: that user cannot read this tile` {
		t.Errorf("one refused: %v", err)
	}
	answer = `{"ok":true,"refused":[{"user":"bob","key":"c-2","why":"title: required"},{"user":"a","key":"k","why":"w","later":true},{"user":"a","key":"k","why":"w"},{"user":"a","key":"k","why":"w"}]}`
	if err := NotifyWaiting(ctx, "decide", nil); !errors.Is(err, ErrNotifyRateLimited) || !strings.HasSuffix(err.Error(), "; and 1 more") {
		t.Errorf("one for the next call: %v", err)
	}
	for c, want := range map[int]error{404: ErrNotificationsUnsupported, 429: ErrNotifyRateLimited} {
		code, answer = c, `{"error":"x"}`
		raws = nil
		if err := NotifyWaiting(ctx, "decide", []Waiting{{User: "alice", Key: "c-1", Title: "Decide"}}); !errors.Is(err, want) || len(raws) != 1 {
			t.Errorf("%d: %v, asked %d times", c, err, len(raws))
		}
	}
}

// Calls of one list reach xbind one after the other: the later list is what
// holds. A list of another name waits for none of them, and a call whose
// caller is gone doesn't wait.
func TestNotifyWaitingInOrder(t *testing.T) {
	arrived, release := make(chan string, 16), make(chan struct{})
	var ones atomic.Int32 // calls of "one" being answered
	fakeGateway(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), `"one"`) {
			if ones.Add(1) > 1 {
				t.Error("two calls of one list at once")
			}
			defer ones.Add(-1)
		}
		arrived <- string(b)
		<-release
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	done := make(chan error, 16)
	say := func(list, key string) {
		done <- NotifyWaiting(context.Background(), list, []Waiting{{User: "a", Key: key, Title: "t"}})
	}
	go say("one", "first")
	if got := <-arrived; !strings.Contains(got, "first") {
		t.Fatal(got)
	}
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if err := NotifyWaiting(gone, "one", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("a caller that is gone: %v", err)
	}
	go say("two", "other")
	if got := <-arrived; !strings.Contains(got, "other") { // while the first is answered
		t.Fatal(got)
	}
	for range 8 {
		go say("one", "later")
	}
	close(release)
	for range 10 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}
