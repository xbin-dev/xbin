//go:build linux && integration

package isolated

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/xbin-dev/xbin/test/xbindtest"
)

// covers D342, D343, D344 — what only a real xbind session proves of xbin
// Agent, on the release-style xbind of TestXbinAgentRealBinary with
// hack/fakeopenai as the model: the local tools on the tile's real files
// (a write and an edit, each with its diff in the transcript; a command
// with its output live), the door's `xbin` MCP server — handed over in
// session/new — called (xbin_docs), the turn hold (a turn that writes three
// files reloads the tile once, at its end), "Ask before changes" asking, a
// cancel during a command, and a follow-up sent while a turn runs, taken by
// that turn (steering).
func TestXbinAgentRealSession(t *testing.T) {
	if !xbinTileModeBuilt {
		t.Skip("xbin Agent's tile mode is still the stub")
	}
	a := xbindtest.Require(t).WithSealedBuilds(t)
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true, Production: true, Env: []string{"XBIN_VAULT_PASSPHRASE=xbindtest-vault"}})
	fake := xbindtest.FakeOpenAI(t, a)
	d.Must(t, "PUT", "/api/xbin/llm/upstreams/fake", map[string]any{"baseURL": fake + "/v1", "key": "sk-fake-XBINAGENT-0001"}, 200)
	d.Must(t, "PUT", "/api/xbin/llm/config", map[string]any{"defaults": map[string]any{"model": "fake/fake-chat"}}, 200)
	const tile, pw = "apps/xs", "pw-alice-x2b7"
	d.WriteTile(t, tile, map[string]string{"xbin.json": `{"title": "xbin Agent session"}`, "index.html": `<!doctype html><title>xs</title>`})
	d.AddUser(t, "alice", pw, "user", map[string]string{tile: "terminal"}, map[string]any{"termNet": true, "termApi": true})
	alice := xbindtest.Header{K: "Authorization", V: "Bearer " + d.Login(t, "alice", pw)}
	dir := filepath.Join(d.Workspace(), tile)

	// the tile's live events: reloads and the hold
	ws, r, err := d.Dial(t, "/ws/events", alice)
	if err != nil {
		t.Fatalf("/ws/events: %v (%d %s)", err, r.Status, r)
	}
	t.Cleanup(func() { ws.Close() })
	var wsMu sync.Mutex
	var frames []string
	go func() {
		for {
			kind, msg, err := ws.ReadMessage()
			if err != nil {
				return
			}
			if kind == websocket.TextMessage {
				wsMu.Lock()
				frames = append(frames, string(msg))
				wsMu.Unlock()
			}
		}
	}()
	framesSince := func(from int, typ string) []string {
		wsMu.Lock()
		defer wsMu.Unlock()
		var out []string
		for _, f := range frames[min(from, len(frames)):] {
			if strings.Contains(f, `"type":"`+typ+`"`) && strings.Contains(f, tile) {
				out = append(out, f)
			}
		}
		return out
	}
	mark := func() int { wsMu.Lock(); defer wsMu.Unlock(); return len(frames) }

	type ev = xaEvent
	open := func(mode string) string {
		body := map[string]any{"cwd": tile, "kind": "agent"}
		if mode != "" {
			body["mode"] = mode
		}
		var info struct{ ID, Provider, Mode string }
		d.Must(t, "POST", "/api/xbin/term/sessions", body, 200, alice).Decode(t, &info)
		if info.Provider != "xbin" || (mode != "" && info.Mode != mode) {
			t.Fatalf("the session: %+v", info)
		}
		return info.ID
	}
	status := func(id string) string {
		var o struct{ Session struct{ Status string } }
		d.Must(t, "GET", "/api/xbin/term/sessions/"+id, nil, 200, alice).Decode(t, &o)
		return o.Session.Status
	}
	all := func(id string) []ev {
		var o struct{ Events []ev }
		d.Must(t, "GET", fmt.Sprintf("/api/xbin/term/sessions/%s/events?since=0&limit=5000", id), nil, 200, alice).Decode(t, &o)
		return o.Events
	}
	// turn sends text and waits for its turn's end: the events of the turn,
	// and its stop reason (pending runs while it is under way)
	turn := func(id, text string, pending func(evs []ev) bool) ([]ev, string) {
		t.Helper()
		from := len(all(id))
		d.Must(t, "POST", "/api/xbin/term/sessions/"+id+"/prompt", map[string]any{"text": text}, 200, alice)
		var got []ev
		stop := ""
		xbindtest.Eventually(t, 2*time.Minute, "the end of the turn of "+text, func() (bool, string) {
			evs := all(id)
			got = evs[min(from, len(evs)):]
			if pending != nil && pending(got) {
				pending = nil
			}
			for _, e := range got {
				if e.Type == "turn.end" {
					stop, _ = e.Data["stopReason"].(string)
					return true, ""
				}
			}
			return false, status(id)
		})
		return got, stop
	}
	said := func(evs []ev) string {
		var b strings.Builder
		for _, e := range evs {
			if e.Type == "message.delta" && e.Data["role"] == "agent" {
				s, _ := e.Data["text"].(string)
				b.WriteString(s)
			}
		}
		return b.String()
	}
	idle := func(id string) {
		xbindtest.Eventually(t, 2*time.Minute, "the session idle", func() (bool, string) { s := status(id); return s == "idle", s })
	}

	id := open("") // in a confined sandbox: auto
	idle(id)

	// a write and an edit, each with its diff; a command, its output live
	evs, _ := turn(id, "sandbox write", nil)
	if !strings.Contains(said(evs), "Wrote it.") || !hasDiff(evs, "hello.txt", "") {
		t.Fatalf("the write: %q %s", said(evs), dump(evs))
	}
	evs, _ = turn(id, "sandbox edit", nil)
	if !hasDiff(evs, "hello.txt", "hello from the agent") {
		t.Fatalf("the edit's diff: %s", dump(evs))
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "hello.txt")); string(b) != "hello from the agent\n" {
		t.Fatalf("the tile's file: %q", b)
	}
	evs, _ = turn(id, "sandbox cat", nil)
	live := ""
	for _, e := range evs {
		if s, ok := e.Data["outputDelta"].(string); ok && e.Type == "tool.update" {
			live += s
		}
	}
	if !strings.Contains(live, "hello from the agent") || !strings.Contains(said(evs), "Ran: hello from the agent") {
		t.Fatalf("the command's live output %q: %s", live, dump(evs))
	}

	// the door: xbind's own MCP server, handed over in session/new
	evs, _ = turn(id, "xbin docs", nil)
	if s := said(evs); !strings.HasPrefix(s, "Docs said:") || strings.Contains(s, "No xbin_docs tool") {
		t.Fatalf("the door's xbin_docs: %q %s", s, dump(evs))
	}

	// the hold: three saves in a turn, one reload at its end (the fake's
	// answer comes past the save watcher's debounce after the last save:
	// a save in a turn's last 300 ms reaches the hold after it let go)
	m := mark()
	evs, _ = turn(id, "sandbox write three", nil)
	if !strings.Contains(said(evs), "Wrote three files.") {
		t.Fatalf("three writes: %s", dump(evs))
	}
	time.Sleep(2 * time.Second) // what the end of the turn drives
	reloads, holds := framesSince(m, "reload"), framesSince(m, "hold")
	if len(reloads) != 1 {
		wsMu.Lock()
		var seen []string
		for _, f := range frames[m:] {
			if strings.Contains(f, tile) && (strings.Contains(f, `"type":"reload"`) || strings.Contains(f, `"type":"hold"`) || strings.Contains(f, `"type":"session"`)) {
				seen = append(seen, clipFrame(f))
			}
		}
		wsMu.Unlock()
		t.Fatalf("%d reloads for a turn that saved three files, want one at its end:\n%s", len(reloads), strings.Join(seen, "\n"))
	}
	most := 0
	for _, h := range holds {
		var f struct {
			Data struct {
				Held    bool
				Changed int
			}
		}
		if json.Unmarshal([]byte(h), &f) == nil && f.Data.Held {
			most = max(most, f.Data.Changed)
		}
	}
	if most < 3 {
		t.Fatalf("no hold event said the three files waited: %v", holds)
	}

	// a cancel during a command
	evs, stop := turn(id, "sandbox long", func(evs []ev) bool {
		for _, e := range evs {
			if e.Type == "tool.call" && e.Data["kind"] == "execute" {
				d.Must(t, "POST", "/api/xbin/term/sessions/"+id+"/cancel", nil, 200, alice)
				return true
			}
		}
		return false
	})
	if stop != "cancelled" {
		t.Fatalf("a cancel during a command: %q %s", stop, dump(evs))
	}

	// a follow-up while a turn runs: the running turn takes it
	evs, _ = turn(id, "sandbox long", func(evs []ev) bool {
		for _, e := range evs {
			if e.Type == "tool.call" && e.Data["kind"] == "execute" {
				var q struct{ Outcome string }
				d.Must(t, "POST", "/api/xbin/term/sessions/"+id+"/queue", map[string]any{"text": "steer: and tell me"}, 200, alice).Decode(t, &q)
				if q.Outcome != "steered" {
					t.Errorf("the follow-up: %q", q.Outcome)
				}
				return true
			}
		}
		return false
	})
	if !strings.Contains(said(evs), "Got your steer: steer: and tell me") {
		t.Fatalf("the steered follow-up: %q %s", said(evs), dump(evs))
	}

	// "Ask before changes" asks, and the answer lets the write go
	ask := open("ask")
	idle(ask)
	_ = os.Remove(filepath.Join(dir, "hello.txt"))
	evs, _ = turn(ask, "sandbox write", func(evs []ev) bool {
		for _, e := range evs {
			if e.Type == "permission.request" {
				pid, _ := e.Data["pid"].(string)
				d.Must(t, "POST", "/api/xbin/term/sessions/"+ask+"/permissions/"+pid, map[string]any{"decision": "allow_once"}, 200, alice)
				return true
			}
		}
		return false
	})
	if !strings.Contains(said(evs), "Wrote it.") {
		t.Fatalf("ask mode: %q %s", said(evs), dump(evs))
	}
	if _, err := os.Stat(filepath.Join(dir, "hello.txt")); err != nil {
		t.Fatal("the allowed write didn't happen")
	}
}

// xaEvent is one entry of an agent session's log.
type xaEvent struct {
	Seq  uint64
	Type string
	Data map[string]any
}

// hasDiff: a tool.update of evs carries a diff of a file named name (and
// newText holding want, when given).
func hasDiff(evs []xaEvent, name, want string) bool {
	for _, e := range evs {
		if e.Type != "tool.update" {
			continue
		}
		list, _ := e.Data["content"].([]any)
		for _, it := range list {
			m, _ := it.(map[string]any)
			p, _ := m["path"].(string)
			n, _ := m["newText"].(string)
			if m["type"] == "diff" && strings.HasSuffix(p, "/"+name) && (want == "" || strings.Contains(n, want)) {
				return true
			}
		}
	}
	return false
}

func dump[T any](evs []T) string {
	b, _ := json.Marshal(evs)
	if len(b) > 6000 {
		b = append(b[:3000], append([]byte(" … "), b[len(b)-3000:]...)...)
	}
	return string(b)
}

func clipFrame(f string) string {
	if len(f) > 300 {
		return f[:300] + "…"
	}
	return f
}
