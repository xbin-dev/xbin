package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/xbin-dev/xbin/sdk/sandboxcontract"
)

// The card's read (GET /card, card.go): the sandboxes the person may use
// here, most recently active first, with their states and how many run; the
// fleet and the images for an operator only; nothing for a consumer tile.
// Under an ETag — a 304 while nothing changed — and every write of a
// sandbox's record (a create, a stop) is the changed signal.
func TestCard(t *testing.T) {
	t.Parallel()
	tm := newTestManager(t, "")
	srv := tileServer(t, tm)
	var mu sync.Mutex
	var wrote []string
	tm.st.onWrite = func(kind string) { mu.Lock(); wrote = append(wrote, kind); mu.Unlock() }
	said := func() []string { mu.Lock(); defer mu.Unlock(); return append([]string{}, wrote...) }
	olga := as{from: "apps/cs", role: "admin", user: "olga", level: "write"}
	rita := as{from: "apps/cs", role: "admin", user: "rita", level: "read"}

	var web, off, mine sandboxcontract.Sandbox
	call(t, srv, olga, "POST", "/sbx/sandboxes", map[string]any{"name": "web", "visibility": "team"}, 201, &web)
	call(t, srv, olga, "POST", "/sbx/sandboxes", map[string]any{"name": "off", "visibility": "team", "start": false}, 201, &off)
	call(t, srv, olga, "POST", "/sbx/sandboxes", map[string]any{"name": "olga-only"}, 201, &mine)
	if !slices.Contains(said(), "sandboxes") {
		t.Fatalf("a create is no changed signal: %v", said())
	}

	var v cardView
	call(t, srv, olga, "GET", "/card", nil, 200, &v)
	if !v.Write || !v.Operator || v.User != "olga" || v.Total != 3 || v.Running != 2 || len(v.Sandboxes) != 3 || v.Problem != "" {
		t.Fatalf("an operator's card: %+v", v)
	}
	if f := v.Fleet; f == nil || f.Total != 3 || f.Running != 2 || f.Stopped != 1 || f.Consumers != 1 {
		t.Fatalf("the fleet: %+v", v.Fleet)
	}
	for _, b := range v.Sandboxes {
		if !b.Mine || b.Image == "" || (b.ID == off.ID) != (b.State == "stopped") {
			t.Fatalf("a sandbox on the card: %+v", b)
		}
	}
	v = cardView{}
	call(t, srv, rita, "GET", "/card", nil, 200, &v)
	if v.Write || v.Operator || v.Fleet != nil || v.Total != 2 || v.Running != 1 {
		t.Fatalf("a reader's card: %+v", v)
	}
	for _, b := range v.Sandboxes {
		if b.Mine || b.ID == mine.ID {
			t.Fatalf("a reader sees %+v", b)
		}
	}

	// unchanged: a 304; a stop is a changed signal and a new answer
	etag := cardETag(t, srv, olga, "")
	if code := cardStatus(t, srv, olga, etag); code != http.StatusNotModified {
		t.Fatalf("an unchanged card: %d", code)
	}
	n := len(said())
	call(t, srv, olga, "POST", "/sbx/sandboxes/"+web.ID+"/stop", nil, 200, nil)
	if len(said()) == n {
		t.Fatal("a stop is no changed signal")
	}
	if code := cardStatus(t, srv, olga, etag); code != http.StatusOK {
		t.Fatalf("after a stop the card answered %d", code)
	}
	call(t, srv, olga, "GET", "/card", nil, 200, &v)
	if v.Running != 1 || v.Fleet.Stopped != 2 {
		t.Fatalf("after a stop: %+v %+v", v, v.Fleet)
	}
	// a consumer tile (the agent) reads no card
	call(t, srv, as{from: "apps/agent", role: "consumer"}, "GET", "/card", nil, 403, nil)
}

func cardETag(t *testing.T, srv *httptest.Server, who as, inm string) string {
	t.Helper()
	return cardGet(t, srv, who, inm).Header.Get("ETag")
}

func cardStatus(t *testing.T, srv *httptest.Server, who as, inm string) int {
	t.Helper()
	return cardGet(t, srv, who, inm).StatusCode
}

// cardGet is GET /card as who, with If-None-Match when inm is set.
func cardGet(t *testing.T, srv *httptest.Server, who as, inm string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("GET", srv.URL+"/card", nil)
	req.Header.Set("X-XBin-From", who.from)
	req.Header.Set("X-XBin-Role", who.role)
	req.Header.Set("X-XBin-User", who.user)
	req.Header.Set("X-XBin-User-Level", who.level)
	if inm != "" {
		req.Header.Set("If-None-Match", inm)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}
