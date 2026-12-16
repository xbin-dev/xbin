package proxy

import (
	"context"
	"net/http"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
)

// covers D344 — the proxy asks BuildFirst before a call reaches the
// deployment Route chose, with the caller and that deployment, and the
// headers it answers go on the response — here the answer of a start the
// runner refuses, whose error the build's headers ride. A refused call
// never asks; a hook that built nothing adds nothing.
func TestBuildFirstHook(t *testing.T) {
	w := newDLWorld(t)
	type asked struct{ tile, dep, ref string }
	var got []asked
	built := true
	w.px.BuildFirst = func(ctx context.Context, p auth.Principal, tile, dep string) http.Header {
		got = append(got, asked{tile, dep, p.TermRef})
		if !built {
			return nil
		}
		return http.Header{"X-Xbin-Build": {"failed; phase=build; gen=3; ms=12"}, "X-Xbin-Build-Error": {"main.go:1: oops"}}
	}
	term := auth.Principal{Component: "apps/t", Via: "terminal", TermRef: "ref-1"}
	rec, _ := w.call(term, "/api/apps/t/ping")
	if len(got) != 1 || got[0] != (asked{"apps/t", "main", "ref-1"}) {
		t.Fatalf("BuildFirst asked %+v", got)
	}
	if h := rec.Header().Get("X-XBin-Build"); h != "failed; phase=build; gen=3; ms=12" || rec.Header().Get("X-XBin-Build-Error") != "main.go:1: oops" {
		t.Errorf("the answer's headers: %v", rec.Header())
	}
	if rec.Code != http.StatusBadGateway {
		t.Errorf("the refused start's answer: %d %s", rec.Code, rec.Body)
	}
	// nothing built: nothing added
	built = false
	rec, _ = w.call(term, "/api/apps/t/ping")
	if h := rec.Header().Get("X-XBin-Build"); h != "" {
		t.Errorf("a call nothing was built for carries %q", h)
	}
	// a call the route refuses is answered before anything is built
	got = nil
	other := auth.Principal{Component: "apps/z", Via: "terminal", TermRef: "ref-2"}
	if rec, _ := w.call(other, "/api/apps/t/ping"); rec.Code != http.StatusForbidden || len(got) != 0 {
		t.Errorf("a refused call: %d, asked %+v", rec.Code, got)
	}
}
