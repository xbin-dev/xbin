package xbindtest

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// SessionEvent is one entry of an agent session's log (GET
// /term/sessions/<id>/events): {seq, ts, type, data}.
type SessionEvent struct {
	Seq  uint64          `json:"seq"`
	TS   int64           `json:"ts"`
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

// SessionFollow keeps every event of an agent session as it happens (the
// route's ?follow=1 stream) — so what a session said before it ended, or
// before it was gone from the list, is still there when a poll would have
// missed it: a session ends, and its events go with it.
type SessionFollow struct {
	mu     sync.Mutex
	events []SessionEvent
	log    string // the session's text log (the agent host's stderr), as last read
	ended  string // why the stream ended ("" while it runs)
	exited bool   // its last status said it ended (exited, error) — on its own
	done   chan struct{}
}

// FollowSession follows agent session id as cred and, when the test
// fails or the session ended on its own while the test ran, prints the
// session's last events and its text log (every test that started one
// through it: a session that ended early or went away says why). The
// stream ends with the session, the test, or the daemon.
func (d *Daemon) FollowSession(t testing.TB, id string, cred ...Header) *SessionFollow {
	t.Helper()
	f := &SessionFollow{done: make(chan struct{})}
	req, err := http.NewRequest(http.MethodGet, d.URL+"/api/xbin/term/sessions/"+id+"/events?since=0&follow=1", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range cred {
		req.Header.Set(h.K, h.V)
	}
	d.owner(req.Header)
	client := &http.Client{Timeout: 0, CheckRedirect: noRedirects.CheckRedirect}
	ctx, cancel := context.WithCancel(context.Background())
	// the text log goes with the session too: read at once when it says it
	// ended (and once more as the stream ends), kept when there was any
	readLog := func() {
		st, b, _, err := d.doH(http.MethodGet, "/api/xbin/term/sessions/"+id+"/log", nil, cred)
		if err == nil && st == 200 && len(b) > 0 {
			f.mu.Lock()
			f.log = string(b)
			f.mu.Unlock()
		}
	}
	go func() {
		defer close(f.done)
		why := "the session's stream ended"
		defer func() {
			f.mu.Lock()
			f.ended = why
			f.mu.Unlock()
		}()
		resp, err := client.Do(req.WithContext(ctx))
		if err != nil {
			why = "the stream: " + err.Error()
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			why = fmt.Sprintf("the stream: %d", resp.StatusCode)
			return
		}
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64<<10), 16<<20)
		for sc.Scan() {
			var e SessionEvent
			if json.Unmarshal(sc.Bytes(), &e) != nil || e.Type == "" {
				continue // (the head, or a line that is no event)
			}
			f.mu.Lock()
			f.events = append(f.events, e)
			f.mu.Unlock()
			if e.Type == "status" && (strings.Contains(string(e.Data), `"status":"exited"`) || strings.Contains(string(e.Data), `"status":"error"`)) {
				f.mu.Lock()
				f.exited = true
				f.mu.Unlock()
				readLog()
			}
		}
		readLog()
	}()
	t.Cleanup(func() {
		f.mu.Lock()
		early := f.exited // it ended on its own while the test ran
		f.mu.Unlock()
		cancel()
		select {
		case <-f.done:
		case <-time.After(5 * time.Second):
		}
		if t.Failed() || early {
			t.Logf("xbindtest: agent session %s, its last events as it said them (%s):\n%s", id, f.why(), f.Tail(40))
			if l := f.Log(); l != "" {
				if len(l) > 8000 {
					l = "…" + l[len(l)-8000:]
				}
				t.Logf("xbindtest: agent session %s, its text log (the agent host's stderr):\n%s", id, l)
			}
		}
	})
	return f
}

// Log is the session's text log as last read ("" none).
func (f *SessionFollow) Log() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.log
}

// Events is what the session has said so far.
func (f *SessionFollow) Events() []SessionEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]SessionEvent(nil), f.events...)
}

func (f *SessionFollow) why() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ended == "" {
		return "still following"
	}
	return f.ended
}

// Tail is the last n events, one a line.
func (f *SessionFollow) Tail(n int) string {
	evs := f.Events()
	if len(evs) > n {
		evs = evs[len(evs)-n:]
	}
	var b strings.Builder
	for _, e := range evs {
		data := string(e.Data)
		if len(data) > 2000 {
			data = data[:2000] + "…"
		}
		fmt.Fprintf(&b, "  #%d %s %s\n", e.Seq, e.Type, data)
	}
	if b.Len() == 0 {
		return "  (none)\n"
	}
	return b.String()
}
