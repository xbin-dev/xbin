package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/users"
)

// turnUntil starts a turn of session id that runs until file go is there in
// the tile (its first), and waits until it does.
func (w *severalWorld) turnUntil(id, tile, file string) {
	w.t.Helper()
	w.idle(id)
	if code, _, body := w.call(asCaller{cookie: w.carol}, "POST", "/term/sessions/"+id+"/prompt", `{"text":"run: while [ ! -e `+file+` ]; do sleep 0.01; done; echo over"}`); code != 200 {
		w.t.Fatalf("prompt: %d %s", code, body)
	}
	w.status(id, agent.StatusRunning)
}

func (w *severalWorld) let(tile, file string) {
	w.t.Helper()
	if err := os.WriteFile(filepath.Join(w.m.Root, filepath.FromSlash(tile), file), nil, 0o644); err != nil {
		w.t.Fatal(err)
	}
}

func (w *severalWorld) idle(id string) { w.t.Helper(); w.status(id, agent.StatusIdle) }

func (w *severalWorld) status(id, want string) {
	w.t.Helper()
	w.until("session "+id+" "+want, func() bool { si, _ := w.m.Info(id); return si.Status == want })
}

func (w *severalWorld) until(what string, ok func() bool) {
	w.t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !ok(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(deadline) {
			w.t.Fatalf("never: %s", what)
		}
	}
}

// next waits for the session that takes id's place.
func (w *severalWorld) next(id string) string {
	w.t.Helper()
	to := ""
	w.until("another session in the place of "+id, func() bool {
		for _, r := range w.rows(asCaller{cookie: w.carol}, "/term/sessions") {
			if was, _ := r["was"].([]any); len(was) > 0 && was[0] == id {
				to = r["id"].(string)
			}
		}
		return to != ""
	})
	return to
}

func (w *severalWorld) restart(id, body string) (int, map[string]any, string) {
	w.t.Helper()
	return w.call(asCaller{cookie: w.carol}, "POST", "/term/sessions/"+id+"/restart", body)
}

func (w *severalWorld) say(id, text string) map[string]any {
	w.t.Helper()
	code, out, body := w.call(asCaller{cookie: w.carol}, "POST", "/term/sessions/"+id+"/queue", `{"text":"`+text+`"}`)
	if code != 200 {
		w.t.Fatalf("message %q: %d %s", text, code, body)
	}
	return out
}

// told is what went into session id as prompts, live or past.
func (w *severalWorld) told(id string) (out []string) {
	w.t.Helper()
	path := "/term/sessions/" + id + "/events"
	if _, live := w.m.Info(id); !live {
		path = "/agent/history/" + id + "/events"
	}
	_, _, body := w.call(asCaller{cookie: w.carol}, "GET", path, "")
	var log struct{ Events []agent.Event }
	_ = json.Unmarshal([]byte(body), &log)
	for _, e := range log.Events {
		var d struct {
			Role, Text  string
			Attachments []struct{ Name string }
		}
		if e.Type == agent.EvMessageDelta && json.Unmarshal(e.Data, &d) == nil && d.Role == "user" {
			for _, a := range d.Attachments {
				d.Text += " +" + a.Name
			}
			out = append(out, d.Text)
		}
	}
	return out
}

// A restart that waits is xbind's: in the session's row, its events and its
// tail page, taken back by whoever may restart it, and when the turn ends the
// session is opened again with what was asked for.
func TestRestartWaitsForTheTurn(t *testing.T) {
	w := newSeveralWorld(t)
	c := asCaller{cookie: w.carol}
	id, _ := w.open("apps/x")
	w.turnUntil(id, "apps/x", "go")
	code, out, body := w.restart(id, `{"when":"idle","home":"ask","tiles":["apps/y"]}`)
	row, _ := out["session"].(map[string]any)
	if code != 202 || out["waits"] != true || row["id"] != id {
		t.Fatalf("while a turn runs: %d %s", code, body)
	}
	tiles := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	wish := func() any { return w.rows(c, "/term/sessions?cwd=apps/x")[0]["restart"] }
	if got, _ := wish().(map[string]any); got == nil || tiles(got["tiles"]) != `["apps/x","apps/y"]` || got["at"] == nil {
		t.Fatalf("its row: %v", wish())
	}
	_, page, _ := w.call(c, "GET", "/term/sessions/"+id+"/events?limit=50", "")
	if st, _ := page["state"].(map[string]any); st == nil || st["restart"] == nil {
		t.Fatalf("its tail page: %v", page["state"])
	}
	if code, _, _ := w.call(asCaller{cookie: w.alice}, "DELETE", "/term/sessions/"+id+"/restart", ""); code != 403 {
		t.Fatalf("an admin took back another's: %d", code)
	}
	if code, _, body := w.call(c, "DELETE", "/term/sessions/"+id+"/restart", ""); code != 200 || wish() != nil {
		t.Fatalf("taken back: %d %s, %v", code, body, wish())
	}
	if code, _, _ := w.call(c, "DELETE", "/term/sessions/"+id+"/restart", ""); code != 404 {
		t.Fatalf("a second time: %d", code)
	}
	if code, _, _ := w.restart(id, `{"when":"later"}`); code != 400 {
		t.Fatalf("another when: %d", code)
	}
	// a later one takes its place, without losing what it doesn't name
	w.restart(id, `{"when":"idle","tiles":["apps/y"]}`)
	w.restart(id, `{"when":"idle","tiles":["apps/z"]}`)
	w.restart(id, `{"when":"idle","net":"none"}`)
	if got, _ := wish().(map[string]any); tiles(got["tiles"]) != `["apps/x","apps/z"]` {
		t.Fatalf("a later one: %v", got)
	}
	w.let("apps/x", "go")
	to := w.next(id)
	si, _ := w.m.Info(to)
	if !slices.Equal(si.Tiles, []string{"apps/x", "apps/z"}) || si.Restart != nil || !slices.Equal(si.Was, []string{id}) || si.Net != term.NetNone {
		t.Fatalf("opened again: %+v", si)
	}
	// the old one's last event, and what an id of it is answered with
	_, past, _ := w.call(c, "GET", "/agent/history/"+id+"/events", "")
	if evs, _ := past["events"].([]any); past["events"] != nil { // (superseded where the new one was saved: not yet)
		last := evs[len(evs)-1].(map[string]any)
		if d, _ := last["data"].(map[string]any); last["type"] != "restart" || d["to"] != to {
			t.Fatalf("its last event: %v", last)
		}
	} else {
		t.Fatal("no past session")
	}
	if code, out, _ := w.call(c, "GET", "/term/sessions/"+id+"/events", ""); code != 404 || out["to"] != to {
		t.Fatalf("a read of the old one's log: %d %v", code, out)
	}
	if rows := w.rows(c, "/term/sessions?compact=1&ids="+id); len(rows) != 2 || rows[1]["to"] != to {
		t.Fatalf("asked by its id: %v", rows)
	}
	// where no turn runs it happens at once, and answers as ever
	w.idle(to)
	code, out, body = w.restart(to, `{"when":"idle","tiles":["apps/x"]}`)
	if again, _ := out["session"].(map[string]any); code != 200 || out["resumed"] != true || again["id"] == to || tiles(again["was"]) != `["`+to+`","`+id+`"]` {
		t.Fatalf("no turn: %d %s", code, body)
	}
}

// Every message that comes while a restart waits, at each moment around the
// turn's end, goes into the new session: the held ones first, in their order
// with their files, and none into the old one.
func TestRestartKeepsEveryMessage(t *testing.T) {
	// each hook is there from the start and does its part once, for the session it is armed with
	type hooked struct {
		once    sync.Once
		id      atomic.Pointer[string]
		in, out chan struct{}
	}
	is := func(k *hooked, id string) bool { at := k.id.Load(); return at != nil && (id == "" || id == *at) }
	stop := func(k *hooked) { k.once.Do(func() { close(k.in); <-k.out }) }
	for name, c := range map[string]struct {
		hook func(w *severalWorld, k *hooked)
		send func(w *severalWorld, k *hooked, id string)
	}{
		"as its status says idle": {func(w *severalWorld, k *hooked) {
			was := w.m.OnEvent
			w.m.OnEvent = func(cwd string, ev term.SessionEvent) {
				was(cwd, ev)
				if is(k, ev.ID) && ev.Type == agent.EvStatus && strings.Contains(string(ev.Data), `"status":"idle"`) {
					k.once.Do(func() { w.say(ev.ID, "third"); close(k.in) })
				}
			}
		}, func(w *severalWorld, k *hooked, id string) { <-k.in }},
		"while it is judged again": {func(w *severalWorld, k *hooked) {
			w.m.AgentGate = func(auth.Principal, string, string) error {
				if is(k, "") {
					stop(k)
				}
				return nil
			}
		}, func(w *severalWorld, k *hooked, id string) { w.meanwhile(id, k.in, k.out) }},
		"when the old one is gone and the new one isn't there": {func(w *severalWorld, k *hooked) {
			was := w.m.OnChange
			w.m.OnChange = func(op, homeKey, sid, cwd string) {
				was(op, homeKey, sid, cwd)
				if op == "close" && is(k, sid) {
					stop(k)
				}
			}
		}, func(w *severalWorld, k *hooked, id string) { w.meanwhile(id, k.in, k.out) }},
		"after it, by its old name": {func(*severalWorld, *hooked) {}, func(w *severalWorld, k *hooked, id string) { w.next(id); w.say(id, "third") }},
	} {
		t.Run(name, func(t *testing.T) {
			w := newSeveralWorld(t)
			t.Setenv(agent.FakeEnv, os.Getenv(agent.FakeEnv)+" --steer") // (one that takes messages mid-turn)
			k := &hooked{in: make(chan struct{}), out: make(chan struct{})}
			c.hook(w, k)
			id, _ := w.open("apps/x")
			w.turnUntil(id, "apps/x", "go")
			if out := w.say(id, "mid-turn"); out["outcome"] != term.QueueSteered {
				t.Fatalf("before anything waits: %v", out)
			}
			if code, _, body := w.restart(id, `{"when":"idle","tiles":["apps/y"]}`); code != 202 {
				t.Fatal(code, body)
			}
			first := w.say(id, "first")
			code, second, body := w.call(asCaller{cookie: w.carol}, "POST", "/term/sessions/"+id+"/queue", `{"text":"second","attachments":[{"name":"note.txt","data":"aGk="}]}`)
			if first["outcome"] != term.QueueHeld || code != 200 || second["outcome"] != term.QueueHeld {
				t.Fatalf("held: %v %d %s", first, code, body)
			}
			k.id.Store(&id)
			w.let("apps/x", "go")
			c.send(w, k, id)
			to := w.next(id)
			w.until("all three in the new session", func() bool { return strings.Contains(strings.Join(w.told(to), "\n"), "third") })
			w.idle(to)
			got := strings.Join(w.told(to), "\n\n")
			if a, b, c := strings.Index(got, "first"), strings.Index(got, "second"), strings.Index(got, "third"); a < 0 || b < a || c < b || strings.Count(got, "+note.txt") != 1 {
				t.Errorf("the new session was told %q", w.told(to))
			}
			for _, x := range w.told(id) {
				if strings.Contains(x, "first") || strings.Contains(x, "second") || strings.Contains(x, "third") {
					t.Errorf("the old session was told %q", x)
				}
			}
		})
	}
}

// meanwhile sends a message once in is closed, lets go of out when it waits,
// and checks that it was taken.
func (w *severalWorld) meanwhile(id string, in, out chan struct{}) {
	w.t.Helper()
	<-in
	sent := make(chan string, 1)
	go func() {
		code, _, body := w.call(asCaller{cookie: w.carol}, "POST", "/term/sessions/"+id+"/queue", `{"text":"third"}`)
		sent <- fmt.Sprint(code, body)
	}()
	select {
	case got := <-sent:
		w.t.Errorf("answered before it is known where it goes: %s", got)
	case <-time.After(50 * time.Millisecond): // (it waits: nothing it does can say so)
	}
	close(out)
	if got := <-sent; !strings.HasPrefix(got, "200") {
		w.t.Errorf("a message meanwhile: %s", got)
	}
}

// A refusal comes when it is asked for, with the session running. One that
// comes only when the turn ends leaves the session as it is: it says why, and
// what waited goes in.
func TestRestartRefusedWhenItWouldHappen(t *testing.T) {
	w := newSeveralWorld(t)
	id, _ := w.open("apps/x")
	w.turnUntil(id, "apps/x", "go")
	if code, out, _ := w.restart(id, `{"when":"idle","tiles":["apps/r"]}`); code != 403 || out["tile"] != "apps/r" {
		t.Fatalf("a tile she only reads: %d %v", code, out)
	}
	if si, _ := w.m.Info(id); si.Restart != nil {
		t.Fatal("a refused one waits")
	}
	if code, _, body := w.restart(id, `{"when":"idle","tiles":["apps/y"]}`); code != 202 {
		t.Fatal(code, body)
	}
	w.say(id, "and then this")
	lv := carolsLevels()
	lv["apps/y"] = users.LevelRead
	w.levels(lv)
	w.let("apps/x", "go")
	w.until("the message in the session that goes on", func() bool { return slices.Contains(w.told(id), "and then this") })
	si, live := w.m.Info(id)
	_, _, log := w.call(asCaller{cookie: w.carol}, "GET", "/term/sessions/"+id+"/events", "")
	if !live || si.Restart != nil || !strings.Contains(log, "Not restarted on 2 tiles when the turn ended: apps/y: your account doesn't have terminal access") {
		t.Fatalf("live %v, waits %v: %s", live, si.Restart, log)
	}
}

// It waits as long as the agent waits for its person, and happens however the
// turn ends: a Stop is an end too.
func TestRestartWaitsForItsPerson(t *testing.T) {
	w := newSeveralWorld(t)
	c := asCaller{cookie: w.carol}
	id, _ := w.open("apps/x")
	w.idle(id)
	w.say(id, "perm")
	w.status(id, agent.StatusWaiting)
	if code, _, body := w.restart(id, `{"when":"idle","tiles":["apps/y"]}`); code != 202 {
		t.Fatal(code, body)
	}
	held := w.say(id, "stop, do this")
	_, items, _ := w.call(c, "DELETE", "/term/sessions/"+id+"/queue", "")
	if got, _ := items["items"].([]any); len(got) != 1 || got[0].(map[string]any)["id"] != held["id"] {
		t.Fatalf("a Stop takes what is held back: %v", items)
	}
	if si, _ := w.m.Info(id); si.Status != agent.StatusWaiting || si.Restart == nil {
		t.Fatalf("while it waits for her: %+v", si)
	}
	if code, _, body := w.call(c, "POST", "/term/sessions/"+id+"/cancel", ""); code != 200 {
		t.Fatal(code, body)
	}
	to := w.next(id)
	w.idle(to)
	if si, _ := w.m.Info(to); len(si.Tiles) != 2 {
		t.Fatalf("%+v", si)
	}
	// what is said to the old one, or stopped or ended in it, is the new one's
	w.say(id, "slow")
	w.status(to, agent.StatusRunning)
	if code, _, _ := w.call(c, "POST", "/term/sessions/"+id+"/cancel", ""); code != 200 {
		t.Fatalf("cancel by the old name: %d", code)
	}
	w.idle(to)
	if code, _, _ := w.call(asCaller{cookie: w.alice}, "DELETE", "/term/sessions/"+id, ""); code != http.StatusNotFound {
		t.Fatalf("an admin by the old name: %d", code)
	}
	if code, _, _ := w.call(c, "DELETE", "/term/sessions/"+id, ""); code != 204 {
		t.Fatalf("ended by the old name: %d", code)
	}
	w.until("its end", func() bool { _, live := w.m.Info(to); return !live })
}

// The end of a session ends what waited, also when it comes while the session
// is being opened again.
func TestRestartEndsWithItsSession(t *testing.T) {
	for name, during := range map[string]bool{"before the turn ends": false, "as it is opened again": true} {
		t.Run(name, func(t *testing.T) {
			w := newSeveralWorld(t)
			c := asCaller{cookie: w.carol}
			id, _ := w.open("apps/x")
			w.turnUntil(id, "apps/x", "go")
			if code, _, body := w.restart(id, `{"when":"idle","tiles":["apps/y"]}`); code != 202 {
				t.Fatal(code, body)
			}
			w.say(id, "later")
			end := func() {
				if code, _, body := w.call(c, "DELETE", "/term/sessions/"+id, ""); code != 204 {
					t.Errorf("end: %d %s", code, body)
				}
			}
			if !during {
				end()
			} else {
				var once sync.Once
				w.m.AgentGate = func(auth.Principal, string, string) error { once.Do(end); return nil }
				w.let("apps/x", "go")
			}
			if got := <-w.ended; got != id {
				t.Fatalf("%s ended", got)
			}
			w.until("the restart's own end", func() bool { return w.m.SessionNow(t.Context(), w.person("carol"), id) == id })
			if rows := w.m.List(); len(rows) != 0 {
				t.Fatalf("something took its place: %v", rows)
			}
			_, _, log := w.call(c, "GET", "/agent/history/"+id+"/events", "")
			if !strings.Contains(log, "1 queued message was not sent") || strings.Contains(log, `"to":`) || !strings.HasSuffix(log[:strings.LastIndex(log, `],"meta"`)], `"type":"restart","data":{}}`) {
				t.Fatalf("its end: %s", log)
			}
		})
	}
}

func (w *severalWorld) person(id string) auth.Principal {
	u, _ := w.s.Auth.Users.Get(id)
	return auth.Principal{UserID: id, User: u}
}

// A restart asked for with a terminal's token is that terminal's: by its
// limits when it is asked for, and not at all once the terminal is gone.
func TestRestartWaitsForATerminal(t *testing.T) {
	w := newSeveralWorld(t)
	shell, toks := w.shell("apps/x", "apps/y")
	tok := asCaller{bearer: toks[0]}
	code, out, body := w.call(tok, "POST", "/term/sessions", `{"cwd":"apps/x","kind":"agent","provider":"fake","mode":"ask"}`)
	if code != 200 {
		t.Fatal(code, body)
	}
	id := out["id"].(string)
	w.turnUntil(id, "apps/x", "go")
	if code, _, body := w.call(tok, "POST", "/term/sessions/"+id+"/restart", `{"when":"idle","tiles":["apps/z"]}`); code != 403 {
		t.Fatalf("a tile its terminal hasn't: %d %s", code, body)
	}
	if code, _, body := w.call(tok, "POST", "/term/sessions/"+id+"/restart", `{"when":"idle","tiles":["apps/y"]}`); code != 202 {
		t.Fatal(code, body)
	}
	w.m.Kill(shell)
	w.until("the shell's end", func() bool { _, live := w.m.Info(shell); return !live })
	w.let("apps/x", "go")
	w.until("its answer", func() bool {
		_, _, log := w.call(asCaller{cookie: w.carol}, "GET", "/term/sessions/"+id+"/events", "")
		return strings.Contains(log, "Not restarted on 2 tiles when the turn ended")
	})
	if _, live := w.m.Info(id); !live {
		t.Fatal("it ended")
	}
}
