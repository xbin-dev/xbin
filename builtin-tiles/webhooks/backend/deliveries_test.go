package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

type listOut struct {
	Deliveries []delivery
	MayChange  bool
	Host       string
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
	again := newTile(tile.kv, tile.secret, tile.setSec, tile.agents, http.DefaultClient)
	again.now = tile.now
	mux2 := http.NewServeMux()
	again.routes(mux2)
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
	for k, v := range tile.kv.(*memStore).m {
		if strings.HasPrefix(k, "delivery-") && string(v) != "{}" {
			t.Fatalf("%s still holds %s", k, v)
		}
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
