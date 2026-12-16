package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// bx build (D344) against a fake xbind: the route it calls (the tile, or
// none for this terminal's), the result in words or as JSON, and the exit
// status — 0 built, 1 failed, 3 refused, 6 an xbind without the route.
func TestBxBuild(t *testing.T) {
	var asked []string
	answer := map[string]struct {
		status int
		body   string
	}{
		"apps/ok":     {200, `{"tile":"apps/ok","ok":true,"backend":true,"gen":4,"log":["listening on xbin","ready"],"durationMs":2310}`},
		"apps/page":   {200, `{"tile":"apps/page","ok":true,"backend":false,"durationMs":3}`},
		"apps/broken": {200, `{"tile":"apps/broken","ok":false,"backend":true,"phase":"build","error":"./main.go:3:1: syntax error\n","gen":3,"durationMs":1200}`},
		"apps/hang":   {200, `{"tile":"apps/hang","ok":false,"backend":true,"phase":"start","error":"backend did not become healthy","gen":2,"log":["panic: nil map"],"durationMs":5100}`},
		"apps/theirs": {403, `{"error":"building apps/theirs now needs terminal-level access on apps/theirs","docs":"/docs/auth.md"}`},
		"":            {200, `{"tile":"apps/mine","ok":true,"backend":true,"gen":1,"durationMs":900}`},
	}
	old := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if old {
			http.NotFound(w, r)
			return
		}
		asked = append(asked, r.Method+" "+r.URL.RequestURI())
		a := answer[r.URL.Query().Get("tile")]
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(a.status)
		_, _ = w.Write([]byte(a.body))
	}))
	defer srv.Close()
	t.Setenv("XBIN_URL", srv.URL)
	t.Setenv("XBIN_TOKEN", "t")
	run := func(args ...string) (int, string, string) {
		t.Helper()
		var out, errb bytes.Buffer
		pOut, pErr := dcOut, dcErr
		dcOut, dcErr = &out, &errb
		defer func() { dcOut, dcErr = pOut, pErr }()
		code := dcRun(cmdBuild, args)
		return code, out.String(), errb.String()
	}

	code, out, _ := run("apps/ok")
	if code != 0 || !strings.Contains(out, "apps/ok: built and started generation 4 in 2.3s") || !strings.Contains(out, "  listening on xbin\n  ready\n") {
		t.Errorf("built: %d\n%s", code, out)
	}
	if asked[0] != "POST /api/xbin/tile-build?tile=apps%2Fok" {
		t.Errorf("asked %q", asked[0])
	}
	if code, out, _ := run("apps/page"); code != 0 || !strings.Contains(out, "apps/page has no backend: its frames reloaded") {
		t.Errorf("no backend: %d\n%s", code, out)
	}
	code, out, errs := run("apps/broken")
	if code != 1 || !strings.Contains(out, "apps/broken: the build failed (1.2s); generation 3 keeps serving\n./main.go:3:1: syntax error\n") || !strings.Contains(errs, "the build of apps/broken failed") {
		t.Errorf("failed build: %d\n%s%s", code, out, errs)
	}
	if code, out, _ := run("apps/hang"); code != 1 || !strings.Contains(out, "it built, and the backend didn't start") || !strings.Contains(out, "  panic: nil map") {
		t.Errorf("failed start: %d\n%s", code, out)
	}
	if code, out, _ := run("apps/broken", "--json"); code != 1 || !strings.Contains(out, `"phase":"build"`) {
		t.Errorf("--json: %d\n%s", code, out)
	}
	if code, _, errs := run("apps/theirs"); code != exitRefused || !strings.Contains(errs, "needs terminal-level access") {
		t.Errorf("refused: %d %s", code, errs)
	}
	if code, out, _ := run(); code != 0 || !strings.Contains(out, "apps/mine: built") || asked[len(asked)-1] != "POST /api/xbin/tile-build" {
		t.Errorf("this terminal's tile: %d %s %q", code, out, asked[len(asked)-1])
	}
	if code, _, errs := run("a", "b"); code != exitUsage || !strings.Contains(errs, "one tile at a time") {
		t.Errorf("two tiles: %d %s", code, errs)
	}
	if code, _, errs := run("--fast"); code != exitUsage || !strings.Contains(errs, "unknown flag --fast") {
		t.Errorf("an unknown flag: %d %s", code, errs)
	}
	old = true
	if code, _, errs := run("apps/ok"); code != exitNoDeployments || !strings.Contains(errs, "can't build a tile on demand") {
		t.Errorf("an older xbind: %d %s", code, errs)
	}
}
