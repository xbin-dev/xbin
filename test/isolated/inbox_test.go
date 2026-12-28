//go:build linux && integration

package isolated

// inbox_test.go — the notification inbox end to end (D347): an `xbind
// --isolate` built from this tree with auth on, a tile whose Go backend
// notifies and resolves through the SDK, the scripted ACP agent
// (hack/fakeacp) behind xbin Agent for an agent session and a scheduled
// job, a push relay of the test's own (alice's phone registered), and
// alice signed in twice — her browser and her phone — with the phone's
// /ws/events socket open.

import (
	"crypto/ecdh"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/prebuilt"
	"github.com/xbin-dev/xbin/test/xbindtest"
)

const inboxTileSource = `package main

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"

	xbin "github.com/xbin-dev/xbin/sdk"
)

func main() {
	mux := http.NewServeMux()
	// what waits for alice: the handlers only change it
	var mu sync.Mutex
	open := map[string]string{} // key -> title
	xbin.Waits("asks", func(context.Context) (out []xbin.Waiting, _ error) {
		mu.Lock()
		defer mu.Unlock()
		for k, title := range open {
			out = append(out, xbin.Waiting{User: "alice", Key: k, Title: title, Link: "#ask=" + k})
		}
		return out, nil
	})
	mux.HandleFunc("POST /ask", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if q := r.URL.Query(); q.Get("title") == "" {
			delete(open, q.Get("key"))
		} else {
			open[q.Get("key")] = q.Get("title")
		}
	})
	mux.HandleFunc("POST /notify", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		res, err := xbin.NotifyUserResult(r.Context(), xbin.UserNotification{User: q.Get("user"), Title: q.Get("title"),
			Link: q.Get("link"), CollapseID: q.Get("ref"), Level: q.Get("level"), Group: q.Get("group"),
			GroupTitle: q.Get("groupTitle"), Needs: q.Get("needs") == "1"})
		out := map[string]any{"id": res.ID, "level": res.Level, "limited": res.Limited}
		if err != nil {
			out["error"] = err.Error()
		}
		_ = json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("POST /resolve", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		err := xbin.ResolveNotification(r.Context(), q.Get("user"), q.Get("ref"), q.Get("state"))
		out := map[string]any{"ok": err == nil}
		if err != nil {
			out["error"] = err.Error()
		}
		_ = json.NewEncoder(w).Encode(out)
	})
	xbin.Serve(mux)
}
`

type inboxRow struct {
	ID, Sender, Source, Tile, Ref, Kind, Title, Link, Level, State, Via string
	Group                                                               *struct{ Key, Title string }
	Needs                                                               bool
	Count                                                               int
	Opened                                                              int64
}

type inboxPage struct {
	Items  []inboxRow
	Counts struct{ Unread, Needs, Important, Badge int }
	Seq    uint64
}

func TestNotificationInboxEndToEnd(t *testing.T) {
	a := xbindtest.Require(t)
	dir := t.TempDir()
	agentBin := filepath.Join(dir, "fakeacp")
	if err := prebuilt.Build(a.Repo, agentBin, "./hack/fakeacp", true); err != nil {
		t.Fatalf("building hack/fakeacp: %v", err)
	}
	relay := newRelaySink(t)
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true, Env: []string{
		"XBIN_AGENT_PROGRAM=" + agentBin,
		"XBIN_PUSH_RELAY=" + relay.srv.URL, "XBIN_PUSH_RELAY_KEY=k1",
	}})
	fake := xbindtest.FakeOpenAI(t, a)
	d.Must(t, "PUT", "/api/xbin/llm/upstreams/fake", map[string]any{"baseURL": fake + "/v1", "key": "sk-fake-INBOX-0000"}, 200)
	d.Must(t, "PUT", "/api/xbin/llm/config", map[string]any{"defaults": map[string]any{"model": "fake/fake-chat"}}, 200)

	const tile, pw = "apps/nt", "pw-alice-inb0x"
	if err := d.WriteFiles(tile, map[string]string{
		"go.mod":          "module nt\n\ngo 1.24\n\nrequire github.com/xbin-dev/xbin/sdk v0.0.0\n",
		"backend/main.go": inboxTileSource,
	}); err != nil {
		t.Fatal(err)
	}
	d.WriteTile(t, tile, map[string]string{"xbin.json": `{"title": "Notes", "runtime": "go"}`})
	d.AddUser(t, "alice", pw, "user", map[string]string{tile: "terminal"}, map[string]any{"termNet": true, "termApi": true})
	web := xbindtest.Header{K: "Authorization", V: "Bearer " + d.Login(t, "alice", pw)}
	phone := xbindtest.Header{K: "Authorization", V: "Bearer " + d.Login(t, "alice", pw)}
	devKey, _ := ecdh.X25519().GenerateKey(nil)
	d.Must(t, "POST", "/api/xbin/devices/push", map[string]any{"deviceId": "phone", "handle": "handle-alice-phone",
		"publicKey": base64.RawURLEncoding.EncodeToString(devKey.PublicKey().Bytes())}, 200, phone)

	// the feature word
	var devs struct{ Features []string }
	d.Must(t, "GET", "/api/xbin/devices/push", nil, 200, phone).Decode(t, &devs)
	if !strings.Contains(strings.Join(devs.Features, " "), "inbox/1") {
		t.Fatalf("features: %v", devs.Features)
	}

	list := func(cred xbindtest.Header, view string) inboxPage {
		t.Helper()
		var p inboxPage
		d.Must(t, "GET", "/api/xbin/notifications?view="+view, nil, 200, cred).Decode(t, &p)
		return p
	}
	find := func(p inboxPage, pick func(inboxRow) bool) (inboxRow, bool) {
		for _, r := range p.Items {
			if pick(r) {
				return r, true
			}
		}
		return inboxRow{}, false
	}
	// the tile's backend notifies, through the SDK
	notify := func(q url.Values) map[string]any {
		t.Helper()
		var out map[string]any
		xbindtest.Eventually(t, 3*time.Minute, "the tile's backend notifies", func() (bool, string) {
			r := d.Call(t, "POST", "/api/"+tile+"/notify?"+q.Encode(), nil)
			if r.Status != 200 || json.Unmarshal(r.Body, &out) != nil {
				return false, r.String()
			}
			return out["error"] == nil, r.String()
		})
		return out
	}

	// the phone's event socket
	ws, resp, err := d.Dial(t, "/ws/events", phone)
	if err != nil {
		t.Fatalf("events socket: %v %s", err, resp)
	}
	defer ws.Close()
	events := make(chan map[string]any, 256)
	go func() {
		for {
			var e map[string]any
			if ws.ReadJSON(&e) != nil {
				close(events)
				return
			}
			if e["type"] == "notifications" {
				events <- e["data"].(map[string]any)
			}
		}
	}()
	waitEvent := func(what string, pick func(map[string]any) bool) {
		t.Helper()
		deadline := time.After(30 * time.Second)
		for {
			select {
			case e, ok := <-events:
				if !ok {
					t.Fatalf("the events socket closed waiting for %s", what)
				}
				if pick(e) {
					return
				}
			case <-deadline:
				t.Fatalf("no notifications event for %s", what)
			}
		}
	}
	names := func(e map[string]any, id string) bool {
		ids, _ := e["ids"].([]any)
		for _, x := range ids {
			if x == id {
				return true
			}
		}
		return false
	}

	// ---- a tile notifies: the row is listed, the push carries it ----
	out := notify(url.Values{"user": {"alice"}, "title": {"Standup in 5"}, "link": {"#event=42"}, "ref": {"ev42"},
		"group": {"cal"}, "groupTitle": {"Calendar"}})
	id, _ := out["id"].(string)
	if !strings.HasPrefix(id, "n_") || out["level"] != "normal" {
		t.Fatalf("notify answered %v", out)
	}
	waitEvent("the new row", func(e map[string]any) bool { return e["op"] == "add" && names(e, id) })
	row, ok := find(list(web, "inbox"), func(r inboxRow) bool { return r.ID == id })
	if !ok || row.Sender != "tile" || row.Tile != tile || row.Link != "c/"+tile+"/#event=42" || row.State != "unread" ||
		row.Group == nil || row.Group.Key != "cal" || row.Ref != "ev42" {
		t.Fatalf("the row: %+v", row)
	}
	xbindtest.Eventually(t, 30*time.Second, "the push with the row's id", func() (bool, string) {
		for _, p := range relay.payloads(t, devKey) {
			if p.Link == "c/"+tile+"/#event=42" {
				return p.ID == id && p.Level == "normal" && p.Kind == "tile" && p.Group != nil && p.Group.Key == "cal" && p.Badge != nil, fmt.Sprintf("%+v", p)
			}
		}
		return false, "no push yet"
	})

	// ---- opened in one browser: said to the other, and it stands in both (D438; a phone's own surface: internal/boot TestAttentionOnEachSurface) ----
	d.Must(t, "POST", "/api/xbin/notifications/"+id+"/read", nil, 200, web)
	waitEvent("the read", func(e map[string]any) bool { return e["op"] == "state" && names(e, id) })
	if row, _ := find(list(phone, "inbox"), func(r inboxRow) bool { return r.ID == id }); row.State != "unread" || row.Opened == 0 {
		t.Fatalf("opened in one browser, in the other: %+v", row)
	}

	// ---- dismissed in one browser it is gone from the other; history, restore ----
	d.Must(t, "POST", "/api/xbin/notifications/dismiss", map[string]any{"ids": []string{id}}, 200, phone)
	if _, ok := find(list(web, "inbox"), func(r inboxRow) bool { return r.ID == id }); ok {
		t.Fatal("a dismissed row is in the inbox")
	}
	if row, ok := find(list(web, "history"), func(r inboxRow) bool { return r.ID == id }); !ok || row.State != "dismissed" || row.Via != "web" {
		t.Fatalf("history: %+v", row)
	}
	d.Must(t, "POST", "/api/xbin/notifications/restore", map[string]any{"ids": []string{id}}, 200, web)
	if row, ok := find(list(phone, "inbox"), func(r inboxRow) bool { return r.ID == id }); !ok || row.State != "unread" {
		t.Fatalf("restored: %+v", row)
	}

	// ---- one that waits, resolved by its source (the backend, for everyone) ----
	out = notify(url.Values{"user": {"alice"}, "title": {"Approve the deploy?"}, "ref": {"needs-7"}, "needs": {"1"}, "level": {"important"}})
	nid, _ := out["id"].(string)
	if out["level"] != "important" {
		t.Fatalf("important: %v", out)
	}
	p := list(web, "inbox")
	if p.Counts.Needs != 1 || p.Counts.Important != 1 {
		t.Fatalf("counts: %+v", p.Counts)
	}
	var res map[string]any
	d.Must(t, "POST", "/api/"+tile+"/resolve?"+url.Values{"ref": {"needs-7"}}.Encode(), nil, 200).Decode(t, &res)
	if res["ok"] != true {
		t.Fatalf("resolve: %v", res)
	}
	waitEvent("the resolve", func(e map[string]any) bool { return e["op"] == "state" && names(e, nid) })
	if row, ok := find(list(web, "history"), func(r inboxRow) bool { return r.ID == nid }); !ok || row.State != "resolved" || row.Via != "source" {
		t.Fatalf("resolved: %+v", row)
	}

	// ---- what waits, named once (xbin.Waits): told once, put away for good, its words changed in place, done when it is off the list ----
	ask := func(key, title string) {
		t.Helper()
		d.Must(t, "POST", "/api/"+tile+"/ask?"+url.Values{"key": {key}, "title": {title}}.Encode(), nil, 200)
	}
	asked := func(view, title, state string) inboxRow {
		t.Helper()
		var row inboxRow
		xbindtest.Eventually(t, 30*time.Second, title+": "+state, func() (bool, string) {
			p := list(web, view)
			r, ok := find(p, func(r inboxRow) bool { return r.Title == title })
			row = r
			return ok && r.State == state, fmt.Sprintf("%+v", p.Items)
		})
		return row
	}
	ask("contract/1", "Extend contract 1 or let it end")
	one := asked("inbox", "Extend contract 1 or let it end", "unread")
	if one.Sender != "tile" || one.Tile != tile || one.Level != "important" || !one.Needs || one.Link != "c/"+tile+"/#ask=contract/1" {
		t.Fatalf("what waits: %+v", one)
	}
	xbindtest.Eventually(t, 30*time.Second, "its push", func() (bool, string) {
		for _, p := range relay.payloads(t, devKey) {
			if p.ID == one.ID {
				return p.Level == "important", fmt.Sprintf("%+v", p)
			}
		}
		return false, "none"
	})
	d.Must(t, "POST", "/api/xbin/notifications/dismiss", map[string]any{"ids": []string{one.ID}}, 200, web)
	ask("2", "Extend contract 2 or let it end")
	two := asked("inbox", "Extend contract 2 or let it end", "unread")
	ask("2", "Extend contract 2 or let it end: 3 days left") // the list is said twice more, with the first on it
	if r := asked("inbox", "Extend contract 2 or let it end: 3 days left", "unread"); r.ID != two.ID || r.Count != two.Count {
		t.Fatalf("new words are a new notification: %+v, was %+v", r, two)
	}
	if r, ok := find(list(web, "inbox"), func(r inboxRow) bool { return r.ID == one.ID }); ok {
		t.Fatalf("put away, still on the list, and told again: %+v", r)
	}
	ask("2", "")
	ask("contract/1", "")
	asked("history", "Extend contract 2 or let it end: 3 days left", "resolved")
	asked("history", "Extend contract 1 or let it end", "resolved")
	n := 0
	for _, p := range relay.payloads(t, devKey) {
		if strings.HasPrefix(p.Title, "Extend contract") {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("two things that waited were pushed %d times", n)
	}

	// ---- an agent session's question: its row, resolved when answered ----
	var ses struct{ ID string }
	d.Must(t, "POST", "/api/xbin/term/sessions", map[string]any{"cwd": tile, "kind": "agent", "provider": "xbin"}, 200, web).Decode(t, &ses)
	d.Must(t, "POST", "/api/xbin/term/sessions/"+ses.ID+"/prompt", map[string]any{"text": "ask me something"}, 200, web)
	var q inboxRow
	xbindtest.Eventually(t, 2*time.Minute, "the question's row (after its 3 s grace)", func() (bool, string) {
		q, ok = find(list(web, "inbox"), func(r inboxRow) bool { return r.Kind == "agent.question" })
		return ok, fmt.Sprintf("%+v", list(web, "inbox").Items)
	})
	if q.Sender != "xbin" || q.Tile != tile || q.Link != "agent/"+ses.ID || !q.Needs || q.Group == nil || q.Group.Key != "agent/"+ses.ID {
		t.Fatalf("the question's row: %+v", q)
	}
	var evs struct{ Events []xbindtest.SessionEvent }
	d.Must(t, "GET", "/api/xbin/term/sessions/"+ses.ID+"/events?since=0", nil, 200, web).Decode(t, &evs)
	eid := ""
	for _, e := range evs.Events {
		if e.Type == "elicitation.request" {
			var x struct{ Eid string }
			_ = json.Unmarshal(e.Data, &x)
			eid = x.Eid
		}
	}
	if eid == "" {
		t.Fatal("no elicitation in the session's log")
	}
	d.Must(t, "POST", "/api/xbin/term/sessions/"+ses.ID+"/elicitations/"+eid, map[string]any{"action": "decline"}, 200, web)
	xbindtest.Eventually(t, 30*time.Second, "the answered question's row resolved", func() (bool, string) {
		r, _ := find(list(web, "history"), func(r inboxRow) bool { return r.ID == q.ID })
		return r.State == "resolved", fmt.Sprintf("%+v", r)
	})
	// its turn's end: a row of the session's group
	xbindtest.Eventually(t, time.Minute, "the turn's end row", func() (bool, string) {
		r, ok := find(list(web, "inbox"), func(r inboxRow) bool { return r.Kind == "agent.turn" && r.Link == "agent/"+ses.ID })
		return ok && r.Group != nil && r.Group.Key == "agent/"+ses.ID, fmt.Sprintf("%+v", r)
	})
	// a turn alice watches end (her phone follows the session): born read
	follow := d.FollowSession(t, ses.ID, phone)
	_ = follow
	time.Sleep(500 * time.Millisecond) // the follow is open before the prompt
	d.Must(t, "POST", "/api/xbin/term/sessions/"+ses.ID+"/prompt", map[string]any{"text": "hello again"}, 200, web)
	xbindtest.Eventually(t, time.Minute, "the watched turn's end, read", func() (bool, string) {
		r, _ := find(list(web, "inbox"), func(r inboxRow) bool { return r.Kind == "agent.turn" && r.Link == "agent/"+ses.ID })
		return r.Count == 2 && r.State == "read" && r.Via == "watch", fmt.Sprintf("%+v", r)
	})

	// ---- a scheduled job's run: its row in the job's group, linking its session ----
	var j struct{ ID string }
	d.Must(t, "POST", "/api/xbin/agent/jobs", map[string]any{"tile": tile, "name": "Nightly notes", "cadence": "@daily", "prompt": "hello from the job", "notify": "always"}, 200, web).Decode(t, &j) // (a new job tells its person of failures alone, D347: this one of every run's end, whose row is what follows)
	d.Must(t, "POST", "/api/xbin/agent/jobs/"+j.ID+"/run", nil, 200, web)
	var jr inboxRow
	xbindtest.Eventually(t, 2*time.Minute, "the job run's row", func() (bool, string) {
		jr, ok = find(list(web, "inbox"), func(r inboxRow) bool { return r.Group != nil && r.Group.Key == "agent-jobs/"+j.ID })
		return ok && strings.HasPrefix(jr.Title, "Scheduled job finished"), fmt.Sprintf("%+v", jr)
	})
	if jr.Sender != "xbin" || jr.Kind != "agent.turn" || jr.Tile != tile || jr.Group.Title != "Nightly notes" || !strings.HasPrefix(jr.Link, "agent/") {
		t.Fatalf("the job's row: %+v", jr)
	}
	d.Must(t, "POST", "/api/xbin/agent/jobs/"+j.ID+"/off", nil, 200, web)

	// ---- the sweep sees every change; the mute is a quiet row ----
	var sw struct {
		Items []inboxRow
		Seq   uint64
	}
	d.Must(t, "GET", "/api/xbin/notifications?since=0", nil, 200, phone).Decode(t, &sw)
	if len(sw.Items) < 5 || sw.Seq == 0 {
		t.Fatalf("the sweep: %d items, seq %d", len(sw.Items), sw.Seq)
	}
	d.Must(t, "PUT", "/api/xbin/push/prefs", map[string]any{"mutedTiles": []string{tile}}, 200, phone)
	out = notify(url.Values{"user": {"alice"}, "title": {"muted one"}})
	if out["level"] != "quiet" || out["id"] == "" {
		t.Fatalf("a muted tile's notification: %v", out)
	}
	var prefs struct{ Sources map[string]string }
	d.Must(t, "GET", "/api/xbin/notifications/prefs", nil, 200, web).Decode(t, &prefs)
	if prefs.Sources[tile] != "quiet" {
		t.Fatalf("the mute as a cap: %v", prefs.Sources)
	}
	// nobody else reads alice's inbox: the owner token has its own
	var own inboxPage
	d.Must(t, "GET", "/api/xbin/notifications?view=all", nil, 200).Decode(t, &own)
	for _, r := range own.Items {
		if r.Title == "Standup in 5" || r.Title == "muted one" {
			t.Fatalf("the root token sees alice's row: %+v", r)
		}
	}
}
