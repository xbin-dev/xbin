package tiletools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/internal/turnhold"
)

// buildFake answers POST and GET /api/xbin/tile-build as the route does:
// answer is the build's JSON (or an error status and body); a build waits
// for release when it is set.
type buildFake struct {
	mu      sync.Mutex
	builds  int
	status  int
	answer  string
	release chan struct{}
	hold    turnhold.Status
}

func (b *buildFake) serve(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.URL.Path == "/api/xbin/tile-build" && r.Method == "POST":
		b.mu.Lock()
		b.builds++
		rel, status, answer := b.release, b.status, b.answer
		b.mu.Unlock()
		if rel != nil {
			select {
			case <-rel:
			case <-r.Context().Done():
				w.WriteHeader(http.StatusGatewayTimeout)
				io.WriteString(w, `{"error":"stopped waiting for the build: it goes on"}`)
				return
			}
		}
		if status != 0 {
			w.WriteHeader(status)
		}
		io.WriteString(w, answer)
	case r.URL.Path == "/api/xbin/tile-build" && r.Method == "GET":
		b.mu.Lock()
		h := b.hold
		b.mu.Unlock()
		json.NewEncoder(w).Encode(map[string]any{"tile": "apps/x", "enabled": h.Enabled, "held": h.Held, "changed": h.Changed,
			"paths": h.Paths, "sessions": h.Sessions, "building": h.Building, "liveReload": "main"})
	default:
		http.NotFound(w, r)
	}
}

func buildRig(t *testing.T, b *buildFake, bare func(ctx context.Context, person, tile string) (runner.BuildResult, error)) (*agenttools.Registry, agenttools.Session) {
	t.Helper()
	r := agenttools.New("test")
	r.MustRegister(agenttools.Docs(func() fs.FS { return fstest.MapFS{"index.md": {Data: []byte("# Docs\n")}} }))
	Register(r, Deps{Serve: b.serve, BareBuild: bare, Bare: func(person, tile string) (Bare, error) {
		h := b.hold
		return Bare{Backend: true, Primary: "main", LiveReload: "main", Deployment: "main", State: "healthy", Gen: 4, Hold: &h}, nil
	}})
	s := agenttools.Session{ID: "s1", Tile: "apps/x", Person: "ana", API: true,
		Principal: func() (auth.Principal, bool) {
			return auth.Principal{Component: "apps/x", UserID: "ana", Via: "terminal"}, true
		}}
	return r, s
}

// tile_build words each outcome of a build now: ok with the generation and
// its first log lines, a build failure and a start failure leading with
// the phase and the error, a tile without a backend, and the route's
// refusals with what to do instead; files saved meanwhile are said.
func TestBuildOutcomes(t *testing.T) {
	for _, c := range []struct {
		name, answer string
		status       int
		changed      int
		isErr        bool
		want         []string
	}{
		{"ok", `{"tile":"apps/x","ok":true,"backend":true,"gen":5,"log":["started v1"],"durationMs":2100}`, 0, 0, false,
			[]string{"Built and reloaded apps/x: generation 5 serves now (2s).", "Its first log lines:\nstarted v1"}},
		{"build failure", `{"tile":"apps/x","ok":false,"backend":true,"phase":"build","error":"./main.go:3:1: syntax error","gen":4,"durationMs":900}`, 0, 0, true,
			[]string{"The build of apps/x failed (phase build): generation 4 keeps serving.\n./main.go:3:1: syntax error", "call tile_build again"}},
		{"start failure", `{"tile":"apps/x","deployment":"dev","ok":false,"backend":true,"phase":"start","error":"exited: status 1","log":["Traceback","KeyError: 'X'"],"durationMs":900}`, 0, 0, true,
			[]string{"The new backend of apps/x+dev did not start (phase start): no generation serves.\nexited: status 1\nIts log:\nTraceback\nKeyError: 'X'"}},
		{"frontend only", `{"tile":"apps/x","ok":true,"backend":false,"durationMs":1}`, 0, 0, false,
			[]string{"apps/x has no backend: nothing to build, and its pages reloaded."}},
		{"saved meanwhile", `{"tile":"apps/x","ok":true,"backend":true,"gen":6,"durationMs":10}`, 0, 2, false,
			[]string{"2 file(s) were saved since this build began: tile_build again builds them."}},
		{"paused", `{"error":"live reload of apps/x is paused: saves reach nothing until it resumes — bx live-reload now ships the work tree to it once"}`, 409, 0, true,
			[]string{"is paused", "Instead: tile_deploy deploys the work tree onto a deployment"}},
		{"branch", `{"error":"live reload of apps/x goes to dev, which is assigned a branch: its builds wait for the work tree to be on it — save, or bx live-reload now"}`, 409, 0, true,
			[]string{"assigned a branch", "Instead: check out that branch"}},
		{"refused", `{"error":"building apps/x now needs terminal-level access on apps/x"}`, 403, 0, true,
			[]string{"needs terminal-level access", "Tell the person who can"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := &buildFake{answer: c.answer, status: c.status, hold: turnhold.Status{Enabled: true, Changed: c.changed}}
			r, s := buildRig(t, b, nil)
			text, isErr, facts := callTool(t, context.Background(), r, s, "tile_build", `{}`)
			if isErr != c.isErr {
				t.Fatalf("isError %v: %q", isErr, text)
			}
			for _, w := range c.want {
				if !strings.Contains(text, w) {
					t.Fatalf("%q lacks %q", text, w)
				}
			}
			if !strings.HasPrefix(fmt.Sprint(facts["text"]), text[:10]) {
				t.Fatalf("the structured content: %v", facts)
			}
		})
	}
}

// A build slower than the call's wait answers "still building" in time;
// the same call again joins it — one build at xbind — and gets its result,
// not a stale one, and the call after that builds anew.
func TestBuildSlowJoins(t *testing.T) {
	b := &buildFake{answer: `{"tile":"apps/x","ok":true,"backend":true,"gen":9,"durationMs":3000}`, release: make(chan struct{})}
	r, s := buildRig(t, b, nil)
	start := time.Now()
	text, isErr, _ := callTool(t, context.Background(), r, s, "tile_build", `{"wait_seconds":1}`)
	if time.Since(start) > 4*time.Second || isErr || !strings.Contains(text, "A build of apps/x is still building") || !strings.Contains(text, "Call tile_build again") {
		t.Fatalf("the first call: %v %q", isErr, text)
	}
	done := make(chan string, 1)
	go func() {
		text, _, _ := callTool(t, context.Background(), r, s, "tile_build", `{"wait_seconds":30}`)
		done <- text
	}()
	time.Sleep(200 * time.Millisecond)
	close(b.release)
	select {
	case text = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the joining call did not answer")
	}
	if !strings.Contains(text, "Joined a build of apps/x") || !strings.Contains(text, "generation 9 serves now") {
		t.Fatalf("the joining call: %q", text)
	}
	b.mu.Lock()
	n := b.builds
	b.answer = `{"tile":"apps/x","ok":true,"backend":true,"gen":10,"durationMs":5}`
	b.mu.Unlock()
	if n != 1 {
		t.Fatalf("%d builds asked of xbind, want 1", n)
	}
	text, _, _ = callTool(t, context.Background(), r, s, "tile_build", `{}`)
	if strings.Contains(text, "Joined") || !strings.Contains(text, "generation 10") {
		t.Fatalf("the next call: %q", text)
	}
}

// A code-only session is offered tile_build only when boot gives it a
// build of its own tile; its status says the hold.
func TestBuildCodeOnly(t *testing.T) {
	b := &buildFake{hold: turnhold.Status{Enabled: true, Held: true, Changed: 2, Paths: []string{"a.go", "b.go"}, Sessions: 1}}
	var asked string
	r, s := buildRig(t, b, func(ctx context.Context, person, tile string) (runner.BuildResult, error) {
		asked = person + "@" + tile
		return runner.BuildResult{Tile: tile, OK: true, Backend: true, Gen: 3}, nil
	})
	s.API, s.Principal = false, nil
	text, isErr, _ := callTool(t, context.Background(), r, s, "tile_build", `{}`)
	if isErr || asked != "ana@apps/x" || !strings.Contains(text, "generation 3 serves now") {
		t.Fatalf("a code-only build: %v %q (asked %q)", isErr, text, asked)
	}
	text, _, facts := callTool(t, context.Background(), r, s, "tile_status", `{}`)
	if !strings.Contains(text, "Saves are held while you work: nothing rebuilt yet, 2 file(s) changed (a.go, b.go). tile_build builds them now") ||
		facts["hold"] == nil {
		t.Fatalf("a code-only status: %q %v", text, facts)
	}
}
