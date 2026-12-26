package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

type listOut struct {
	Deliveries []delivery
	MayChange  bool
	Keep       bool
	Host       string
}

// keep switches the keeping of what is sent.
func keep(t *testing.T, mux *http.ServeMux, on bool) {
	t.Helper()
	if w := call(mux, "PUT", "/config", "apps/webhooks", "admin", fmt.Sprintf(`{"keep":%t}`, on), nil); w.Code != 200 {
		t.Fatalf("keep %t: %d %s", on, w.Code, w.Body)
	}
}

// restarted is the tile as the next backend finds it.
func restarted(tile *Tile) (*Tile, *http.ServeMux) {
	next := newTile(tile.kv, tile.secret, tile.setSec, tile.agents, http.DefaultClient)
	next.now = tile.now
	mux := http.NewServeMux()
	next.routes(mux)
	return next, mux
}

// inKV is the first key whose value (or name) has one of words in it, "" when none has.
func inKV(tile *Tile, words ...string) string {
	kv := tile.kv.(*memStore)
	kv.mu.Lock()
	defer kv.mu.Unlock()
	for k, v := range kv.m {
		for _, w := range words {
			if strings.Contains(k, w) || strings.Contains(string(v), w) {
				return k + ": " + w + " in " + string(v)
			}
		}
	}
	return ""
}

// Until someone switches it on, nothing of what a sender sends is written
// down: not the body, a header, the query, a line out of them, nor the topic,
// the event id or the hash an endpoint makes of them. The list says what it
// always said, and who sent it and how much.
func TestNothingIsWrittenUntilAsked(t *testing.T) {
	agent := newFakeAgent(t, 200)
	tile, mux, _ := fixture(t, agent)
	read, tok := create(t, mux, `{"name":"gh","auth":"token","topicFrom":"header:X-Event","eventIdFrom":"json:id"}`)
	hashed, tok2 := create(t, mux, `{"name":"ci","auth":"token","topicFrom":"json:kind"}`)
	body := `{"id":"ID-BODY","kind":"KIND-BODY","action":"ACTION-BODY","title":"TITLE-BODY","deep":{"x":"DEEP-BODY"}}`
	hdr := map[string]string{"X-Event": "EVENT-HEADER", "X-Other": "OTHER-HEADER", "User-Agent": "curl/8", "X-XBin-Ingress-Host": "hooks.example.com"}
	send := func(mux *http.ServeMux) {
		t.Helper()
		for _, p := range []string{read.ID + "?token=" + tok + "&q=IN-QUERY", hashed.ID + "?token=" + tok2} {
			if w := call(mux, "POST", "/hook/"+p, "ingress", "", body, hdr); w.Code != 202 {
				t.Fatalf("send: %d %s", w.Code, w.Body)
			}
		}
		if w := call(mux, "POST", "/hook/"+read.ID+"?token=WRONG-TOKEN", "ingress", "", body, hdr); w.Code != 401 {
			t.Fatalf("refused: %d", w.Code)
		}
	}
	send(mux)
	if w := call(mux, "POST", "/hooks/"+read.ID+"/test", "apps/webhooks", "admin", `{"event":"TEST-EVENT"}`, nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"kept":false`) || !strings.Contains(w.Body.String(), `"status":202`) {
		t.Fatalf("a test, nothing kept: %d %s", w.Code, w.Body)
	}
	sum := sha256.Sum256([]byte(body))
	sent := []string{"-BODY", "-HEADER", "IN-QUERY", "WRONG-TOKEN", tok, tok2, "A test of", "TEST-EVENT", "test-", hex.EncodeToString(sum[:12]), slotPrefix}
	if at := inKV(tile, sent...); at != "" {
		t.Fatalf("written down though nobody asked for it: %s", at)
	}
	l := list(t, mux, nil)
	if l.Keep || len(l.Deliveries) != 4 {
		t.Fatalf("the list: %+v", l)
	}
	d := l.Deliveries[0]
	if d.Topic != "gh/EVENT-HEADER" || d.EventID != read.ID+":ID-BODY" || d.Status != 202 || d.Result != "delivered to apps/agent0" { // as before there was a switch
		t.Fatalf("what the list always said: %+v", d)
	}
	if d.From != "curl/8" || d.Size != len(body) || d.At == 0 || d.Kept || d.Summary != "" {
		t.Fatalf("who sent it, how much: %+v", d)
	}
	w := call(mux, "GET", "/deliveries/"+d.ID, "apps/webhooks", "admin", "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"kept":false`) || strings.Contains(w.Body.String(), "TITLE-BODY") {
		t.Fatalf("one of them: %d %s", w.Code, w.Body)
	}
	if w := call(mux, "POST", "/deliveries/"+d.ID+"/again", "apps/webhooks", "admin", "", nil); w.Code != 409 {
		t.Fatalf("again, with nothing to send: %d", w.Code)
	}
	// a restart knows when, where and what came of it
	next, mux2 := restarted(tile)
	d = list(t, mux2, nil).Deliveries[0]
	if d.ID != l.Deliveries[0].ID || d.Hook != read.ID || d.Topic != "gh" || d.EventID != "" || d.Status != 202 || d.From != "curl/8" || d.Size != len(body) {
		t.Fatalf("after a restart: %+v", d)
	}
	send(mux2)
	if at := inKV(next, sent...); at != "" {
		t.Fatalf("written down after a restart: %s", at)
	}
	// switched on, it is for what comes from then on
	keep(t, mux2, true)
	send(mux2)
	if at := inKV(next, tok, tok2, "WRONG-TOKEN"); at != "" {
		t.Fatalf("a credential: %s", at)
	}
	got := list(t, mux2, nil)
	kept := 0
	for _, d := range got.Deliveries {
		if d.Kept {
			kept++
		}
	}
	if !got.Keep || kept != 2 || len(got.Deliveries) != 10 {
		t.Fatalf("switched on: %d of %d kept", kept, len(got.Deliveries))
	}
	var lines []delivery
	b, _ := next.kv.Get("deliveries")
	_ = json.Unmarshal(b, &lines)
	for i, d := range lines {
		if whole := d.Topic == "gh/EVENT-HEADER" || d.Topic == "ci/KIND-BODY"; whole != (i == 7 || i == 8) {
			t.Fatalf("line %d: %+v", i, d)
		}
	}
	// and off again it is all gone at once
	keep(t, mux2, false)
	if at := inKV(next, sent...); at != "" {
		t.Fatalf("switched off, still there: %s", at)
	}
	for _, d := range list(t, mux2, nil).Deliveries {
		if d.Kept || d.Summary != "" {
			t.Fatalf("switched off: %+v", d)
		}
	}
	last, mux3 := restarted(next)
	send(mux3)
	if at := inKV(last, sent...); at != "" || list(t, mux3, nil).Keep {
		t.Fatalf("off, after a restart: %s", at)
	}
}

// The switch is for who may change the tile, and says what it needs.
func TestKeepIsForWriters(t *testing.T) {
	tile, mux, _ := fixture(t, newFakeAgent(t, 200))
	if w := call(mux, "PUT", "/config", "apps/webhooks", "admin", `{"keep":true}`, reader); w.Code != 403 || inKV(tile, "keep") != "" {
		t.Fatalf("by a reader: %d", w.Code)
	}
	for _, body := range []string{`{}`, `nope`, ``} {
		if w := call(mux, "PUT", "/config", "apps/webhooks", "admin", body, nil); w.Code != 400 {
			t.Fatalf("%q: %d", body, w.Code)
		}
	}
	keep(t, mux, true)
	if _, mux2 := restarted(tile); !list(t, mux2, reader).Keep {
		t.Fatal("on, after a restart")
	}
}

// Deliveries that arrive while it is switched off leave nothing behind, and
// an erasing that was cut short is finished by the next backend.
func TestSwitchedOffMidway(t *testing.T) {
	tile, mux, _ := fixture(t, newFakeAgent(t, 200))
	h, tok := create(t, mux, `{"name":"x","auth":"token","topicFrom":"json:kind"}`)
	keep(t, mux, true)
	var wg sync.WaitGroup
	for range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			call(mux, "POST", "/hook/"+h.ID+"?token="+tok, "ingress", "", `{"kind":"KIND-BODY","title":"TITLE-BODY"}`, nil)
		}()
	}
	keep(t, mux, false)
	wg.Wait()
	if at := inKV(tile, "-BODY", slotPrefix); at != "" {
		t.Fatalf("left behind: %s", at)
	}
	keep(t, mux, true)
	call(mux, "POST", "/hook/"+h.ID+"?token="+tok, "ingress", "", `{"kind":"KIND-BODY","title":"TITLE-BODY"}`, nil)
	if inKV(tile, slotPrefix) == "" {
		t.Fatal("nothing was kept")
	}
	_ = tile.kv.Put("config", []byte(`{"keep":false}`)) // the backend ended here
	next, mux2 := restarted(tile)
	if at := inKV(next, "TITLE-BODY", slotPrefix); at != "" {
		t.Fatalf("not finished: %s", at)
	}
	for _, d := range list(t, mux2, nil).Deliveries {
		if d.Kept || d.Summary != "" {
			t.Fatalf("listed as kept: %+v", d)
		}
	}
}

func list(t *testing.T, mux *http.ServeMux, hdr map[string]string) listOut {
	t.Helper()
	var out listOut
	w := call(mux, "GET", "/hooks", "apps/webhooks", "admin", "", hdr)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	return out
}

var reader = map[string]string{"X-XBin-User": "bob", "X-XBin-User-Level": "read"}

// What a sender sent is kept without its credentials, is read by who may
// write the tile, and only the list's old fields by anyone else.
func TestDeliveryIsKept(t *testing.T) {
	agent := newFakeAgent(t, 200)
	_, mux, _ := fixture(t, agent)
	keep(t, mux, true)
	h, tok := create(t, mux, `{"name":"gh","auth":"token","topicFrom":"header:X-GitHub-Event"}`)
	body := `{"action":"opened","pull_request":{"title":"Fix the login\nand more"}}`
	w := call(mux, "POST", "/hook/"+h.ID+"?token="+tok+"&run=7", "ingress", "", body, map[string]string{
		"X-GitHub-Event": "pull_request", "User-Agent": "GitHub-Hookshot/abc", "Authorization": "Bearer " + tok,
		"X-Hub-Signature-256": "sha256=00", "X-Gitlab-Token": tok, "Cookie": "a=b", "X-Forwarded-For": "192.0.2.1", "X-XBin-Ingress-Host": "hooks.example.com"})
	if w.Code != 202 {
		t.Fatalf("delivery: %d %s", w.Code, w.Body)
	}
	l := list(t, mux, nil)
	d := l.Deliveries[0]
	if len(l.Deliveries) != 1 || !l.MayChange || d.Summary != "opened: Fix the login" || d.From != "GitHub-Hookshot/abc" || d.Size != len(body) || !d.Kept || d.Slot != 0 {
		t.Fatalf("listed: %+v", l)
	}
	w = call(mux, "GET", "/deliveries/"+d.ID, "apps/webhooks", "admin", "", nil)
	var one struct {
		Headers []header
		Query   string
		Data    map[string]any
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &one) != nil || one.Data["action"] != "opened" || one.Query != "run=7" {
		t.Fatalf("one: %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), tok) || strings.Contains(w.Body.String(), "sha256=00") || strings.Contains(w.Body.String(), "192.0.2.1") {
		t.Fatalf("a credential was kept: %s", w.Body)
	}
	if len(one.Headers) != 2 || one.Headers[0] != (header{"User-Agent", "GitHub-Hookshot/abc"}) || one.Headers[1].Value != "pull_request" {
		t.Fatalf("headers: %+v", one.Headers)
	}
	// someone who may only read the tile: the list, without a word of the body
	if l := list(t, mux, reader); l.MayChange || len(l.Deliveries) != 1 || l.Deliveries[0].Summary != "" || l.Deliveries[0].Kept {
		t.Fatalf("a reader's list: %+v", l)
	}
	for _, c := range [][2]string{{"GET", "/deliveries/" + d.ID}, {"POST", "/deliveries/" + d.ID + "/again"}, {"POST", "/hooks/" + h.ID + "/test"}} {
		if w := call(mux, c[0], c[1], "apps/webhooks", "admin", "", reader); w.Code != 403 {
			t.Fatalf("%v by a reader: %d", c, w.Code)
		}
	}
	if w := call(mux, "GET", "/deliveries/nope", "apps/webhooks", "admin", "", nil); w.Code != 404 {
		t.Fatalf("an unknown delivery: %d", w.Code)
	}
}

// Sent again: one that failed under its own id (an agent that took it won't
// run it twice), one that was taken under a new one, so it runs.
func TestSendAgain(t *testing.T) {
	agent := newFakeAgent(t, 503)
	_, mux, _ := fixture(t, agent)
	keep(t, mux, true)
	h, tok := create(t, mux, `{"name":"ci","auth":"token","eventIdFrom":"json:id"}`)
	call(mux, "POST", "/hook/"+h.ID+"?token="+tok, "ingress", "", `{"id":"e1","status":"failed"}`, nil)
	first := list(t, mux, nil).Deliveries[0]
	agent.status = 200
	again := func(id string) delivery {
		t.Helper()
		var out struct{ Delivery delivery }
		w := call(mux, "POST", "/deliveries/"+id+"/again", "apps/webhooks", "admin", "", nil)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("again: %d %s", w.Code, w.Body)
		}
		return out.Delivery
	}
	if d := again(first.ID); d.Status != 202 || d.EventID != h.ID+":e1" || d.Again != first.ID || !d.Kept {
		t.Fatalf("a failed one again: %+v", d)
	}
	if d := again(list(t, mux, nil).Deliveries[1].ID); d.Status != 202 || !strings.HasPrefix(d.EventID, h.ID+":e1:again-") {
		t.Fatalf("a taken one again: %+v", d)
	}
	if ev := agent.events[2]; ev["data"].(map[string]any)["status"] != "failed" || ev["dataClass"] != "public" || ev["topic"] != "ci" {
		t.Fatalf("what the agent got: %+v", ev)
	}
	call(mux, "DELETE", "/hooks/"+h.ID, "apps/webhooks", "admin", "", nil)
	if w := call(mux, "POST", "/deliveries/"+first.ID+"/again", "apps/webhooks", "admin", "", nil); w.Code != 409 {
		t.Fatalf("its endpoint is gone: %d", w.Code)
	}
}

func TestSendATest(t *testing.T) {
	agent := newFakeAgent(t, 404)
	_, mux, _ := fixture(t, agent)
	h, _ := create(t, mux, `{"name":"deploy","auth":"hmac"}`)
	w := call(mux, "POST", "/hooks/"+h.ID+"/test", "apps/webhooks", "admin", `{"event":"push"}`, nil)
	var out struct{ Delivery delivery }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || !out.Delivery.Test || out.Delivery.Status != 404 || out.Delivery.Topic != "deploy/push" {
		t.Fatalf("test: %d %s", w.Code, w.Body)
	}
	if ev := agent.events[0]; ev["data"].(map[string]any)["test"] != true || ev["dataClass"] != "public" {
		t.Fatalf("the agent got: %+v", ev)
	}
}

// The list and what was sent are there after a restart, for 7 days, the
// last 50; a flood of refused calls is one line and pushes nothing out.
func TestDeliveriesOutliveTheBackend(t *testing.T) {
	agent := newFakeAgent(t, 200)
	tile, mux, _ := fixture(t, agent)
	keep(t, mux, true)
	h, tok := create(t, mux, `{"name":"x","auth":"token"}`)
	now := time.Now()
	tile.now = func() time.Time { return now }
	send := func() {
		if w := call(mux, "POST", "/hook/"+h.ID+"?token="+tok, "ingress", "", `{"a":1}`, map[string]string{"X-XBin-Ingress-Host": "h.example.com"}); w.Code != 202 {
			t.Fatalf("send: %d", w.Code)
		}
	}
	send()
	for range 200 {
		call(mux, "POST", "/hook/"+h.ID+"?token=no", "ingress", "", `{}`, nil)
	}
	l := list(t, mux, nil).Deliveries
	if len(l) != 2 || l[1].Status != 401 || l[1].Count != 200 || l[1].Kept {
		t.Fatalf("refused calls: %+v", l)
	}
	for range 60 {
		now = now.Add(time.Minute)
		send()
	}
	_, mux2 := restarted(tile)
	got := list(t, mux2, nil)
	if len(got.Deliveries) != maxLog || got.Host != "h.example.com" {
		t.Fatalf("after a restart: %d, %q", len(got.Deliveries), got.Host)
	}
	for _, d := range got.Deliveries {
		if w := call(mux2, "GET", "/deliveries/"+d.ID, "apps/webhooks", "admin", "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"a":1`) {
			t.Fatalf("content of %+v: %d %s", d, w.Code, w.Body)
		}
	}
	now = now.Add(8 * 24 * time.Hour)
	if l := list(t, mux2, nil).Deliveries; len(l) != 0 {
		t.Fatalf("after 8 days: %d", len(l))
	}
	if at := inKV(tile, slotPrefix); at != "" {
		t.Fatalf("still there: %s", at)
	}
}

func TestSummary(t *testing.T) {
	for body, want := range map[string]string{
		`{"action":"opened","issue":{"title":"It breaks"}}`:                                   "opened: It breaks",
		`{"ref":"refs/heads/main","head_commit":{"message":"Ship it\n\nlong"}}`:               "Ship it",
		`{"status":"firing","title":"Disk full"}`:                                             "firing: Disk full",
		`{"object_attributes":{"title":"MR","action":"merge"},"object_kind":"merge_request"}`: "merge: MR",
		`{"state":"ok"}`: "ok", `[1]`: "", `not json`: "", `{"title":7}`: "",
	} {
		if got := summary([]byte(body)); got != want {
			t.Errorf("%s: %q, want %q", body, got, want)
		}
	}
}
