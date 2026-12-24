package server

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
)

// framesOf subscribes to srv's /ws/events with q; the function it answers
// reads frames up to the first one that holds all of the words given.
func framesOf(t *testing.T, srv *httptest.Server, hdr http.Header, q string) func(words ...string) []string {
	t.Helper()
	conn, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws/events"+q, hdr)
	if err != nil {
		t.Fatalf("events socket: %v %v", err, resp)
	}
	t.Cleanup(func() { conn.Close() })
	frames := make(chan string, 4096) // read as they come: the hub drops who falls 64 behind
	go func() {
		defer close(frames)
		for {
			_, b, err := conn.ReadMessage()
			if err != nil {
				return
			}
			frames <- string(b)
		}
	}()
	return func(words ...string) (out []string) {
		t.Helper()
		late := time.After(20 * time.Second)
		for {
			select {
			case f, ok := <-frames:
				if !ok {
					t.Fatalf("socket %s closed waiting for %v, after %d frames", q, words, len(out))
				}
				out = append(out, f)
				if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(f, w) }) {
					return out
				}
			case <-late:
				t.Fatalf("socket %s: no frame with %v in %d", q, words, len(out))
			}
		}
	}
}

// keptLines are the events of a session's kept log as its files hold them,
// seq → line.
func (g *imageRig) keptLines(id string) map[uint64]string {
	g.t.Helper()
	files, _ := filepath.Glob(filepath.Join(g.root, "data", "agent-history", "bob", "*", id+".events", "*.jsonl"))
	out := map[uint64]string{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			g.t.Fatal(err)
		}
		for line := range strings.Lines(string(b)) {
			var e agent.Event
			if json.Unmarshal([]byte(line), &e) == nil && e.Seq > 0 {
				out[e.Seq] = strings.TrimSuffix(line, "\n")
			}
		}
	}
	return out
}

// A client that asks for nothing new gets, on every form of the events read
// and on the socket, the bytes of the log and nothing else: each event is
// its line of the kept log, pictures and all, inside the answers' old
// shapes. One that asks for images=ref gets the same events in the same
// places, the pictures in them named.
func TestAgentEventsBytes(t *testing.T) {
	g := newImageRig(t)
	t.Setenv(agent.RingEnv, "4000") // the ring holds it all: every form has every event
	srv := httptest.NewServer(g.h)
	defer srv.Close()
	bob := g.s.Auth.NewSession("bob", "")
	hdr := http.Header{"Cookie": {auth.CookieName + "=" + bob}}
	plain, refs := framesOf(t, srv, hdr, ""), framesOf(t, srv, hdr, "?images=ref")
	spared := framesOf(t, srv, hdr, "?images=ref&skip=session,%20status")
	id := g.open(bob, "apps/u", "media", "media json")
	info, _ := g.m.Info(id)
	last := uint64(0)
	if evs, next, _, err := g.m.AgentEvents(id, 0); err != nil || len(evs) == 0 {
		t.Fatal(err)
	} else {
		last = next
	}
	// the log's own lines: what every answer is held to
	line := map[uint64]string{}
	lightOf := map[uint64]string{}
	evs, _, _, _ := g.m.AgentEvents(id, 0)
	pictures := 0
	for _, e := range evs {
		b, _ := json.Marshal(e)
		line[e.Seq] = string(b)
		e.Data = agent.RefData(e)
		b, _ = json.Marshal(e)
		if lightOf[e.Seq] = string(b); lightOf[e.Seq] != line[e.Seq] {
			pictures++
		}
	}
	if pictures < 4 {
		t.Fatalf("%d events with a picture by reference", pictures)
	}
	joined := func(of map[uint64]string, from, to uint64) string {
		var l []string
		for s := from; s <= to; s++ {
			l = append(l, of[s])
		}
		return strings.Join(l, ",")
	}

	get := func(q string) string {
		t.Helper()
		w := g.do(bob, "GET", "/term/sessions/"+id+"/events"+q, "")
		if w.Code != 200 || w.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("%s: %d %s", q, w.Code, w.Body)
		}
		return w.Body.String()
	}
	for q, of := range map[string]map[uint64]string{"?since=2": line, "?since=2&images=ref": lightOf, "?since=2&images=inline&bytes=16384": line} {
		if got, want := get(q), fmt.Sprintf(`{"events":[%s],"next":%d,"truncated":false}`+"\n", joined(of, 3, last), last); got != want {
			t.Errorf("%s is not the log's bytes:\n got %.400s\nwant %.400s", q, got, want)
		}
	}
	for q, of := range map[string]map[uint64]string{"?limit=5000": line, "?limit=5000&images=ref": lightOf} {
		got := get(q)
		want := fmt.Sprintf(`{"events":[%s],"hasOlder":false,"nextBefore":0,"truncated":false,"next":%d,"last":%d,"state":{"turn":0`, joined(of, 1, last), last, last)
		if !strings.HasPrefix(got, want) {
			t.Errorf("%s is not the log's bytes:\n got %.400s\nwant %.400s", q, got, want)
		}
	}
	for q, of := range map[string]map[uint64]string{"?follow=1&since=1": line, "?follow=1&since=1&images=ref": lightOf} {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		r, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/xbin/term/sessions/"+id+"/events"+q, nil)
		r.Header = hdr.Clone()
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		in := bufio.NewReader(resp.Body)
		for s := uint64(2); s <= last; s++ {
			if got, err := in.ReadString('\n'); err != nil || got != of[s]+"\n" {
				t.Fatalf("%s: event %d: %v\n got %.300s\nwant %.300s", q, s, err, got, of[s])
			}
		}
		resp.Body.Close()
		cancel()
	}

	// the socket: the events' frames, byte for byte
	frame := func(of map[uint64]string, seq uint64) string {
		return `{"type":"session","component":"` + info.Cwd + `","topic":"session.` + id + `","data":` + strings.TrimSuffix(of[seq], "}") + `,"user":"bob","id":"` + id + `"}}` + "\n"
	}
	for name, x := range map[string]struct {
		read func(...string) []string
		of   map[uint64]string
	}{"as ever": {plain, line}, "images=ref": {refs, lightOf}} {
		next := uint64(1)
		for _, f := range x.read(`{"type":"session",`, fmt.Sprintf(`"data":{"seq":%d,`, last)) {
			if !strings.HasPrefix(f, `{"type":"session",`) {
				continue
			}
			if want := frame(x.of, next); f != want {
				t.Fatalf("the socket, %s: event %d\n got %.300s\nwant %.300s", name, next, f, want)
			}
			next++
		}
		if next != last+1 {
			t.Errorf("the socket, %s: %d session events, the log has %d", name, next-1, last)
		}
	}
	for _, typ := range []string{"status", "native"} {
		g.s.Hub.Publish(events.Event{Type: typ})
	}
	for _, f := range spared(`{"type":"native"`) { // a type it doesn't skip, after them all
		if strings.HasPrefix(f, `{"type":"session"`) || strings.HasPrefix(f, `{"type":"status"`) {
			t.Errorf("skip=session, status: got %.200s", f)
		}
	}

	// past: the kept log's lines, whole and paged
	if err := g.m.StopTileSessions("apps/u"); err != nil {
		t.Fatal(err)
	}
	kept := g.keptLines(id)
	if len(kept) < int(last) {
		t.Fatalf("the kept log has %d events, the log had %d", len(kept), last)
	}
	keptLight := map[uint64]string{}
	for s, l := range kept {
		var e agent.Event
		_ = json.Unmarshal([]byte(l), &e)
		e.Data = agent.RefData(e)
		b, _ := json.Marshal(e)
		keptLight[s] = string(b)
	}
	end := uint64(len(kept))
	for q, of := range map[string]map[uint64]string{"": kept, "?images=ref": keptLight, "?limit=5000": kept, "?limit=5000&images=ref": keptLight} {
		w := g.do(bob, "GET", "/agent/history/"+id+"/events"+q, "")
		if want := `"events":[` + joined(of, 1, end) + `]`; w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("a past session's events%s are not its log's bytes: %d\n got %.300s\nwant %.300s", q, w.Code, w.Body, want)
		}
	}
}
