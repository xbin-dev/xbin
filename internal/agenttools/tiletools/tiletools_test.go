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
)

// fakeXbind stands in for xbind's API: the deployments state of one tile
// (main the primary, dev pinned), the dry run and request of a code move,
// and the deploy log, whose attempt stays running until release is closed.
type fakeXbind struct {
	mu       sync.Mutex
	posts    map[string]int // real (not dry-run) POSTs by route
	bodies   []map[string]any
	release  chan struct{}
	result   string        // the attempt's result once released
	prepHold chan struct{} // when set, a dry run waits for it (or its request's end)
	prepGone chan struct{} // closed when a held dry run's request ended early
	who      []auth.Principal
}

func newFake() *fakeXbind {
	return &fakeXbind{posts: map[string]int{}, release: make(chan struct{}), result: "ok"}
}

const fakeState = `{"tile":"apps/x","record":true,"seq":4,"view":"full","primary":"main","liveReload":"dev","lastLiveReload":"dev",
 "allowed":{"deployments":{"ok":true}},
 "deployments":[
  {"name":"main","primary":true,"liveReload":false,"checkpoint":{"id":"c:1111111"},"status":{"state":"healthy","gen":3},"url":"/c/apps/x/","api":"/api/apps/x/","can":{"deploy":{"ok":true},"promoteTo":{"ok":true},"rollback":{"ok":true},"restart":{"ok":true}}},
  {"name":"dev","primary":false,"liveReload":true,"checkpoint":null,"status":{"state":"healthy","gen":2},"url":"/c/apps/x+dev/","api":"/api/apps/x+dev/","can":{"deploy":{"ok":true},"promoteTo":{"ok":true},"rollback":{"ok":true},"restart":{"ok":true}}}]}`

func (f *fakeXbind) serve(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	f.mu.Lock()
	f.who = append(f.who, p)
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == "GET" && r.URL.Path == "/api/xbin/deployments":
		io.WriteString(w, fakeState)
	case r.Method == "POST" && strings.HasPrefix(r.URL.Path, "/api/xbin/deployments/"):
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		route := strings.TrimPrefix(r.URL.Path, "/api/xbin/deployments/")
		if body["dryRun"] == true {
			if f.prepHold != nil {
				select {
				case <-f.prepHold:
				case <-r.Context().Done():
					close(f.prepGone)
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
			}
			dep := fmt.Sprint(body["deployment"])
			if to, ok := body["to"].(string); ok {
				dep = to
			}
			fmt.Fprintf(w, `{"impact":{"code":{"deployment":%q,"from":"c:1111111","to":"c:2222222","files":2,"added":5,"removed":1},"affects":"everyone","stops":[]},"state":%s}`,
				dep, fakeState)
			return
		}
		f.mu.Lock()
		f.posts[route]++
		f.bodies = append(f.bodies, body)
		f.mu.Unlock()
		dep, _ := body["deployment"].(string)
		if dep == "" {
			dep, _ = body["to"].(string)
		}
		fmt.Fprintf(w, `{"deploy":{"id":7,"deployment":%q,"how":%q,"checkpoint":"c:2222222","previous":"c:1111111","result":"queued","requestedAt":"2026-12-16T10:00:00Z"}}`, dep, route)
	case r.Method == "GET" && r.URL.Path == "/api/xbin/deployments/log":
		wait := 0
		fmt.Sscan(r.URL.Query().Get("wait"), &wait)
		result, phase := "running", "build"
		select {
		case <-f.release:
			result, phase = f.result, ""
		case <-time.After(time.Duration(wait) * time.Second):
		case <-r.Context().Done():
			return
		}
		e := map[string]any{"id": 7, "deployment": "dev", "how": "deploy", "checkpoint": "c:2222222", "previous": "c:1111111",
			"result": result, "phase": phase, "requestedAt": "2026-12-16T10:00:00Z", "finishedAt": "2026-12-16T10:00:09Z"}
		if result == "failed" {
			e["error"] = "build failed: exit status 1"
		}
		json.NewEncoder(w).Encode(map[string]any{"entry": e})
	case r.Method == "GET" && r.URL.Path == "/api/xbin/logs":
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, "--- gen 2 start 2026-12-16T09:00:00Z ---\nlistening\n--- deploy of c:2222222 failed 2026-12-16T10:00:09Z ---\n./main.go:3:1: syntax error: unexpected }\n")
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeXbind) postCount(route string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.posts[route]
}

// rig is the tools over a fake xbind, and a session of apps/x.
func rig(t *testing.T, f *fakeXbind) (*agenttools.Registry, agenttools.Session) {
	t.Helper()
	r := agenttools.New("test")
	r.MustRegister(agenttools.Docs(func() fs.FS { return fstest.MapFS{"index.md": {Data: []byte("# Docs\n")}} }))
	Register(r, Deps{Serve: f.serve})
	s := agenttools.Session{ID: "s1", Tile: "apps/x", Person: "ana", Provider: "fake", API: true,
		Principal: func() (auth.Principal, bool) {
			return auth.Principal{Component: "apps/x", UserID: "ana", Via: "terminal"}, true
		}}
	return r, s
}

// callTool calls a tool and returns its text and whether it is an error.
func callTool(t *testing.T, ctx context.Context, r *agenttools.Registry, s agenttools.Session, tool, args string) (string, bool, map[string]any) {
	t.Helper()
	params, _ := json.Marshal(map[string]any{"name": tool, "arguments": json.RawMessage(args)})
	raw, rerr := r.Serve(ctx, s, "tools/call", params)
	if rerr != nil {
		t.Fatalf("%s: rpc error %v", tool, rerr)
	}
	var res struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError    bool           `json:"isError"`
		Structured map[string]any `json:"structuredContent"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	text := ""
	if len(res.Content) > 0 {
		text = res.Content[0].Text
	}
	return text, res.IsError, res.Structured
}

// A deploy slower than the call's wait answers in time, saying it is still
// running and which call gets the rest; the same call again joins it — no
// second request reaches xbind — and the call after it has finished
// answers its result; the flight then ends, so the next call starts anew.
func TestDeploySlowAnswersInTimeAndJoins(t *testing.T) {
	f := newFake()
	r, s := rig(t, f)
	ctx := context.Background()
	start := time.Now()
	text, isErr, facts := callTool(t, ctx, r, s, "tile_deploy", `{"to":"dev","wait_seconds":1}`)
	if took := time.Since(start); took > 4*time.Second {
		t.Fatalf("the first call took %v with wait_seconds=1", took)
	}
	if isErr || !strings.Contains(text, "A deploy of the work tree onto dev is still running: deploy 7, running, phase build") ||
		!strings.Contains(text, "Call tile_deploy to=dev again") || facts["running"] != true || !strings.HasPrefix(fmt.Sprint(facts["text"]), "A deploy") {
		t.Fatalf("the first call: %v %q %v", isErr, text, facts)
	}
	text, isErr, _ = callTool(t, ctx, r, s, "tile_deploy", `{"to":"dev","wait_seconds":1}`)
	if isErr || !strings.Contains(text, "Joined a deploy of the work tree onto dev") || !strings.Contains(text, "still running") {
		t.Fatalf("the second call: %v %q", isErr, text)
	}
	// another target is another operation, and a different request onto dev joins too, saying it was not sent
	text, _, _ = callTool(t, ctx, r, s, "tile_deploy", `{"to":"dev","checkpoint":"c:3333333","wait_seconds":0}`)
	if !strings.Contains(text, "Your new request was not sent") {
		t.Fatalf("a different request onto dev: %q", text)
	}
	if n := f.postCount("deploy"); n != 1 {
		t.Fatalf("%d deploy requests reached xbind, want 1", n)
	}
	close(f.release)
	text, isErr, facts = callTool(t, ctx, r, s, "tile_deploy", `{"to":"dev"}`)
	if isErr || !strings.Contains(text, "dev now runs c:2222222 (deploy 7, ok in 9s)") || facts["result"] != "ok" {
		t.Fatalf("the call after it finished: %v %q %v", isErr, text, facts)
	}
	if n := f.postCount("deploy"); n != 1 {
		t.Fatalf("%d deploy requests, want 1", n)
	}
	// the request named the code the dry run reported
	f.mu.Lock()
	b := f.bodies[0]
	f.mu.Unlock()
	if b["expect"] != "c:2222222" || b["tile"] != "apps/x" || b["deployment"] != "dev" || b["seq"] != nil {
		t.Fatalf("the request: %v", b)
	}
	callTool(t, ctx, r, s, "tile_deploy", `{"to":"dev","wait_seconds":0}`)
	for deadline := time.Now().Add(5 * time.Second); f.postCount("deploy") != 2; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("after the flight ended a new call sent %d requests in all, want 2", f.postCount("deploy"))
		}
	}
}

// Onto the primary, a code move needs person_asked: without it, the dry
// run's report and nothing sent; with it, the request names the code and
// the record's seq. A restart moves no code and needs no word.
func TestDeployOntoPrimaryNeedsThePersonsWord(t *testing.T) {
	f := newFake()
	close(f.release)
	r, s := rig(t, f)
	ctx := context.Background()
	for _, args := range []string{`{"to":"main"}`, `{"to":"main","action":"promote","from":"dev"}`, `{"to":"main","action":"rollback"}`} {
		text, isErr, facts := callTool(t, ctx, r, s, "tile_deploy", args)
		if !isErr || !strings.Contains(text, "Not done: this moves code onto main, the primary of apps/x") ||
			!strings.Contains(text, "person_asked=true") || facts["result"] != "not-confirmed" {
			t.Fatalf("%s without the word: %v %q", args, isErr, text)
		}
	}
	if n := f.postCount("deploy") + f.postCount("promote") + f.postCount("rollback"); n != 0 {
		t.Fatalf("%d requests sent without the person's word", n)
	}
	text, isErr, _ := callTool(t, ctx, r, s, "tile_deploy", `{"to":"main","action":"promote","from":"dev","person_asked":true}`)
	if isErr || !strings.Contains(text, "now runs c:2222222 (promoted from dev") {
		t.Fatalf("with the word: %v %q", isErr, text)
	}
	f.mu.Lock()
	b := f.bodies[len(f.bodies)-1]
	f.mu.Unlock()
	if b["expect"] != "c:2222222" || b["seq"] != float64(4) || b["from"] != "dev" || b["to"] != "main" {
		t.Fatalf("the promote: %v", b)
	}
	text, isErr, _ = callTool(t, ctx, r, s, "tile_deploy", `{"to":"main","action":"restart"}`)
	if isErr || !strings.Contains(text, "restarted") {
		t.Fatalf("a restart: %v %q", isErr, text)
	}
	text, isErr, _ = callTool(t, ctx, r, s, "tile_deploy", `{"to":"main","dry_run":true}`)
	if isErr || !strings.Contains(text, "Dry run, nothing changed. Deploy the work tree to main (the primary of apps/x)") ||
		!strings.Contains(text, "Code:    main runs c:2222222, 2 file(s) +5 -1 against c:1111111") || !strings.Contains(text, "needs person_asked=true") {
		t.Fatalf("a dry run: %v %q", isErr, text)
	}
}

// A failed deploy answers with its error and the build's output from the
// deployment's log.
func TestDeployFailureCarriesTheBuildOutput(t *testing.T) {
	f := newFake()
	f.result = "failed"
	close(f.release)
	r, s := rig(t, f)
	text, isErr, facts := callTool(t, context.Background(), r, s, "tile_deploy", `{"to":"dev"}`)
	if !isErr || !strings.Contains(text, "Deploy 7 onto dev failed: dev keeps running c:1111111") ||
		!strings.Contains(text, "Error: build failed: exit status 1") || !strings.Contains(text, "./main.go:3:1: syntax error") ||
		strings.Contains(text, "listening") || facts["result"] != "failed" {
		t.Fatalf("a failed deploy: %v %q", isErr, text)
	}
}

// A call its client cancels while nothing was accepted yet stops the
// operation with it: the dry run's request ends, nothing is sent, and the
// next call starts anew.
func TestDeployCancelledBeforeAcceptedStops(t *testing.T) {
	f := newFake()
	f.prepHold, f.prepGone = make(chan struct{}), make(chan struct{})
	r, s := rig(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan string, 1)
	go func() {
		text, _, _ := callTool(t, ctx, r, s, "tile_deploy", `{"to":"dev"}`)
		done <- text
	}()
	time.Sleep(200 * time.Millisecond)
	cancel()
	select {
	case text := <-done:
		if text != "cancelled" {
			t.Fatalf("the cancelled call answered %q", text)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the cancelled call did not return")
	}
	select {
	case <-f.prepGone:
	case <-time.After(5 * time.Second):
		t.Fatal("the dry run's request went on after the cancel")
	}
	if n := f.postCount("deploy"); n != 0 {
		t.Fatalf("%d requests sent after the cancel", n)
	}
	close(f.prepHold)
	close(f.release)
	text, _, _ := callTool(t, context.Background(), r, s, "tile_deploy", `{"to":"dev"}`)
	if strings.Contains(text, "Joined") || !strings.Contains(text, "dev now runs") {
		t.Fatalf("the next call: %q", text)
	}
}

// The tools offered, and the instructions they add, follow the session: a
// code-only session gets tile_status alone of them, every session's
// instructions stay under about 2,000 characters, and the arguments are
// checked before anything is asked.
func TestOfferedAndInstructions(t *testing.T) {
	f := newFake()
	r, s := rig(t, f)
	list := func(s agenttools.Session) string {
		raw, _ := r.Serve(context.Background(), s, "tools/list", nil)
		var l struct{ Tools []struct{ Name string } }
		_ = json.Unmarshal(raw, &l)
		var n []string
		for _, t := range l.Tools {
			n = append(n, t.Name)
		}
		return strings.Join(n, ",")
	}
	if got := list(s); got != "xbin_docs,tile_status,tile_build,tile_logs,tile_deploy,tile_deployment" {
		t.Fatalf("a session with the tile API: %s", got)
	}
	codeOnly := s
	codeOnly.API, codeOnly.Principal = false, nil
	if got := list(codeOnly); got != "xbin_docs,tile_status" {
		t.Fatalf("a code-only session, no build for it: %s", got)
	}
	ins := r.Instructions(s)
	if len(ins) > 2000 || !strings.Contains(ins, "person_asked") || !strings.Contains(ins, "tile_logs") {
		t.Fatalf("the instructions (%d chars): %s", len(ins), ins)
	}
	text, isErr, _ := callTool(t, context.Background(), r, codeOnly, "tile_deploy", `{"to":"dev"}`)
	if !isErr || !strings.Contains(text, "not offered") {
		t.Fatalf("a code-only session calling tile_deploy: %q", text)
	}
	text, _, _ = callTool(t, context.Background(), r, codeOnly, "tile_status", `{}`)
	if !strings.Contains(text, "no tile API") {
		t.Fatalf("a code-only session's status without facts: %q", text)
	}
	for args, want := range map[string]string{
		`{}`:                               "to names the deployment",
		`{"to":"Dev"}`:                     "deployment names are lowercase",
		`{"to":"dev","action":"promote"}`:  "promote names from",
		`{"to":"dev","action":"x"}`:        "action is deploy, promote, rollback or restart",
		`{"to":"dev","checkpoint":"abc"}`:  "checkpoint \"abc\"",
		`{"to":"dev","wait_seconds":9999}`: "wait_seconds is 0 to 600",
		`{"to":"dev","action":"restart","checkpoint":"c:1234567"}`: "restart takes to only",
	} {
		text, isErr, _ := callTool(t, context.Background(), r, s, "tile_deploy", args)
		if !isErr || !strings.Contains(text, want) {
			t.Errorf("tile_deploy %s: %q, want %q", args, text, want)
		}
	}
	for args, want := range map[string]string{
		`{"action":"remove"}`:                        "remove names the deployment",
		`{"action":"add","name":"main"}`:             "main is every tile's first deployment",
		`{"action":"log","job":"x"}`:                 "log doesn't take job",
		`{"action":"branch","name":"dev"}`:           "branch takes branch",
		`{"action":"diff","from":"no good"}`:         "a diff side is",
		`{"action":"add","name":"dev","from":"zzz"}`: "from is work-tree, primary or a checkpoint",
	} {
		text, isErr, _ := callTool(t, context.Background(), r, s, "tile_deployment", args)
		if !isErr || !strings.Contains(text, want) {
			t.Errorf("tile_deployment %s: %q, want %q", args, text, want)
		}
	}
	if n := f.postCount("deploy") + f.postCount("add"); n != 0 {
		t.Fatalf("bad arguments sent %d requests", n)
	}
}

// Every request a tool makes is the session's: the principal its Who
// answers at that call.
func TestToolsActAsTheSession(t *testing.T) {
	f := newFake()
	close(f.release)
	r, s := rig(t, f)
	calls := 0
	s.Principal = func() (auth.Principal, bool) {
		calls++
		return auth.Principal{Component: "apps/x", UserID: fmt.Sprint("ana-", calls), Via: "terminal"}, true
	}
	callTool(t, context.Background(), r, s, "tile_status", `{}`)
	f.mu.Lock()
	for _, p := range f.who {
		if p.Component != "apps/x" || p.Via != "terminal" || !strings.HasPrefix(p.UserID, "ana-") {
			t.Errorf("a request as %+v", p)
		}
	}
	f.mu.Unlock()
	if calls != 1 {
		t.Fatalf("the principal was resolved %d times for one call, want 1 (at the call)", calls)
	}
	gone := s
	gone.Principal = func() (auth.Principal, bool) { return auth.Principal{}, false }
	text, isErr, _ := callTool(t, context.Background(), r, gone, "tile_deploy", `{"to":"dev"}`)
	if !isErr || !strings.Contains(text, "can no longer act on xbind") {
		t.Fatalf("a session whose principal is gone: %q", text)
	}
}
