package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// replaceXbind answers what a replacement sends (D265): as an xbind that
// knows `replaces` (knows), or as one from before it — the body read
// strictly, the field a 400 that lists the ones it takes — and DELETE of
// the old one as either (gone: 409, the old one was decided meanwhile).
type replaceXbind struct {
	mu    sync.Mutex
	knows bool
	gone  bool
	seen  []string // "<METHOD> <path>[?query] [replaces=<id>]", in order
}

func (x *replaceXbind) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	x.mu.Lock()
	defer x.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	line := r.Method + " " + r.URL.RequestURI()
	if r.Method == http.MethodDelete {
		x.seen = append(x.seen, line)
		if x.gone {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"the request is no longer pending"}`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
		return
	}
	var in map[string]json.RawMessage
	_ = json.NewDecoder(r.Body).Decode(&in)
	if rep, ok := in["replaces"]; ok {
		if !x.knows {
			x.seen = append(x.seen, line+" refused")
			w.WriteHeader(http.StatusBadRequest)
			need := `need {method, path, body? | bodyBase64?, contentType?, summary?, knows?}`
			if strings.Contains(r.URL.Path, "plans") {
				need = `need {title, items: [{kind, args, why?}], dryRun?} with at least one line`
			}
			_, _ = w.Write([]byte(`{"error":"` + need + `"}`))
			return
		}
		var id string
		_ = json.Unmarshal(rep, &id)
		line += " replaces=" + id
	}
	x.seen = append(x.seen, line)
	if strings.Contains(r.URL.Path, "plans") {
		_, _ = w.Write([]byte(`{"id":"cs2","state":"proposed","title":"t","items":[{"n":1,"line":"Start a tile agent"}]}`))
		return
	}
	_, _ = w.Write([]byte(`{"id":"r2","kind":"call","state":"pending"}`))
}

func (x *replaceXbind) calls() string {
	x.mu.Lock()
	defer x.mu.Unlock()
	return strings.Join(x.seen, "\n")
}

func viaServer(srv *httptest.Server) wsHTTP {
	return wsHTTP{via: &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}}}}
}

// A replacement on an xbind that knows it is one filing that names the old
// request; on one from before it, the old one is withdrawn first and the
// new one filed after — never both waiting — and a plan's old one only
// while still proposed (?open=1). Where the old one no longer waits there,
// nothing is filed.
func TestWsReplaceOnAnOldXbind(t *testing.T) {
	call := wsCall{Method: "POST", Path: "/api/apps/x/a", Body: []byte(`{"n":2}`), ContentType: "application/json"}
	items := []xbin.Change{{Kind: "agent.start", Args: map[string]any{"tile": "apps/x", "brief": "Goal: x"}, Why: "w"}}
	ctx := context.Background()
	for _, c := range []struct {
		name  string
		knows bool
		want  string
		plan  string
	}{
		{"an xbind that knows replaces", true, "POST /api/xbin/delegate/requests replaces=r1", "POST /api/xbin/delegate/plans replaces=cs1"},
		{"an xbind from before it", false, "POST /api/xbin/delegate/requests refused\nDELETE /api/xbin/delegate/requests/r1\nPOST /api/xbin/delegate/requests",
			"POST /api/xbin/delegate/plans refused\nDELETE /api/xbin/delegate/changesets/cs1?open=1\nPOST /api/xbin/delegate/plans"},
	} {
		x := &replaceXbind{knows: c.knows}
		srv := httptest.NewServer(x)
		h := viaServer(srv)
		if r, err := h.Ask(wsReplacingRef(ctx, "r1"), "sid", call, "the agent's words"); err != nil || r.ID != "r2" {
			t.Fatalf("%s: the replacement: %+v %v", c.name, r, err)
		}
		if got := x.calls(); got != c.want {
			t.Fatalf("%s: what it was sent:\n%s\nwant:\n%s", c.name, got, c.want)
		}
		x.seen = nil
		if cs, err := h.ProposePlan(wsReplacingRef(ctx, "cs1"), "sid", "t", items); err != nil || cs.ID != "cs2" {
			t.Fatalf("%s: the plan's replacement: %+v %v", c.name, cs, err)
		}
		if got := x.calls(); got != c.plan {
			t.Fatalf("%s: what the plan sent:\n%s\nwant:\n%s", c.name, got, c.plan)
		}
		// a filing that replaces nothing sends no replaces
		x.seen = nil
		if _, err := h.Ask(ctx, "sid", call, "s"); err != nil || x.calls() != "POST /api/xbin/delegate/requests" {
			t.Fatalf("%s: a plain filing: %v %s", c.name, err, x.calls())
		}
		srv.Close()
	}
	// an old xbind, and the old request decided meanwhile: refused, nothing filed
	x := &replaceXbind{gone: true}
	srv := httptest.NewServer(x)
	defer srv.Close()
	_, err := viaServer(srv).Ask(wsReplacingRef(ctx, "r1"), "sid", call, "s")
	var de *xbin.DelegateError
	if !errors.As(err, &de) || de.Status != http.StatusConflict || strings.Count(x.calls(), "POST") != 1 {
		t.Fatalf("an old xbind's refused withdrawal: %v\n%s", err, x.calls())
	}
}
