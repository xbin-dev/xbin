package boot

import (
	"context"
	"encoding/json"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/term"
)

// covers D343, D344 — the door's tile tools end to end: an xbind in this
// process (the hold's rig, turnhold_e2e_test.go: its watcher, router,
// runner and terminal manager), the real agent host, and the scripted agent
// calling xbind's MCP server (`mcp <tool> <json>`, the real bx __agent-mcp
// it starts) from sessions whose network scope is none: status, a
// backend's log, build now with each outcome and a second call that joins,
// the held state during another session's turn, a deployment's whole life
// on a static tile (isolation is off here; test/isolated runs backends'),
// and a call its client cancels stopping at the daemon. The cases run at
// once, each on a tile of its own.
func TestTileToolsEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace and runs coding-agent sessions")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3: the fixtures' backends are python ones")
	}
	x := bootHold(t)
	cancelled := make(chan error, 1)
	x.st.Term.AgentTools.MustRegister(agenttools.Tool{Name: "slow", Description: "waits for its call to end", Schema: json.RawMessage(`{"type":"object"}`),
		Handle: func(ctx context.Context, s agenttools.Session, args json.RawMessage) (agenttools.Result, error) {
			select {
			case <-ctx.Done():
				cancelled <- ctx.Err()
				return agenttools.Errorf("cancelled"), nil
			case <-time.After(60 * time.Second):
				cancelled <- nil
				return agenttools.Result{Text: "finished"}, nil
			}
		}})

	t.Run("status, the log, build now", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/tt-py"
		x.pyTile(t, tile, "v0")
		id := x.openNet(t, tile, "none")
		text := x.door(t, id, "tile_status", `{}`)
		for _, w := range []string{"apps/tt-py, main (the primary): backend healthy", "Saves reach everyone: apps/tt-py has no deployments",
			"tools=xbin_docs,tile_status,tile_build,tile_logs,tile_deploy,tile_deployment"} {
			if !strings.Contains(text, w) {
				t.Fatalf("tile_status: %q lacks %q", text, w)
			}
		}
		if text := x.door(t, id, "tile_logs", `{"filter":"started"}`); !strings.Contains(text, "| tile_logs: apps/tt-py log: 1 of 1 matching lines") || !strings.Contains(text, "started v0") {
			t.Fatalf("tile_logs: %q", text)
		}
		x.write(t, tile, "marker.txt", "v1")
		x.settle(t)
		if text := x.door(t, id, "tile_build", `{}`); !strings.Contains(text, "| tile_build: Built and reloaded apps/tt-py: generation") || !strings.Contains(text, "started v1") {
			t.Fatalf("tile_build: %q", text)
		}
		x.served(t, tile, "v1")
	})

	t.Run("build failures, a frontend-only tile", func(t *testing.T) {
		t.Parallel()
		const broken, crash, page = "apps/tt-broken", "apps/tt-crash", "apps/tt-page"
		x.write(t, broken, "backend/README.txt", "no server.js: the build fails\n")
		x.write(t, broken, "xbin.json", `{"runtime":"node"}`)
		x.write(t, crash, "backend/server.py", "import os\nprint('about to fail', flush=True)\nraise SystemExit('no config: ' + os.environ.get('NOPE', 'NOPE is unset'))\n")
		x.write(t, crash, "xbin.json", `{"runtime":"python"}`)
		x.staticTile(t, page, "<!doctype html><title>page</title>")
		for _, tl := range []string{broken, crash} {
			x.waitFor(t, tl+" to be registered", func() bool { _, ok := x.st.Reg.Component(tl); return ok })
		}
		x.settle(t)
		if text := x.door(t, x.openNet(t, broken, "none"), "tile_build", `{}`); !strings.Contains(text, "| tile_build: error The build of apps/tt-broken failed (phase build)") {
			t.Fatalf("a build failure: %q", text)
		}
		text := x.door(t, x.openNet(t, crash, "none"), "tile_build", `{}`)
		if !strings.Contains(text, "| tile_build: error The new backend of apps/tt-crash did not start (phase start)") || !strings.Contains(text, "about to fail") {
			t.Fatalf("a start failure: %q", text)
		}
		if text := x.door(t, x.openNet(t, page, "none"), "tile_build", `{}`); !strings.Contains(text, "| tile_build: apps/tt-page has no backend: nothing to build, and its pages reloaded.") {
			t.Fatalf("a frontend-only tile: %q", text)
		}
	})

	// The backend's start waits on a gate the test opens once the first call
	// ran out of its wait: the build is still running then, whatever the
	// machine's speed; the call's one-second wait itself is the product's,
	// real time.
	t.Run("a slow build, and a second call joins it", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/tt-slow"
		g := x.gate(t)
		x.write(t, tile, "backend/server.py", "import os, time\nwhile not os.path.exists("+strconv.Quote(g.path)+"):\n    time.sleep(0.01)\n"+pyServer)
		x.write(t, tile, "marker.txt", "s0")
		x.write(t, tile, "xbin.json", `{"runtime":"python"}`)
		x.waitFor(t, tile+" to be registered", func() bool { _, ok := x.st.Reg.Component(tile); return ok })
		x.settle(t)
		id := x.openNet(t, tile, "none")
		mark := x.mark()
		start := time.Now()
		text := x.door(t, id, "tile_build", `{"wait_seconds":1}`)
		if !strings.Contains(text, "| tile_build: A build of apps/tt-slow is still building") || time.Since(start) > 30*time.Second {
			t.Fatalf("the first call: %q after %v", text, time.Since(start))
		}
		g.open(t)
		text = x.door(t, id, "tile_build", `{"wait_seconds":30}`)
		if !strings.Contains(text, "Joined a build of apps/tt-slow") || !strings.Contains(text, "generation 1 serves now") {
			t.Fatalf("the second call: %q", text)
		}
		x.settle(t)
		if n := x.count(mark, "build-start", tile); n != 1 {
			t.Fatalf("%d builds for two calls, want 1", n)
		}
	})

	t.Run("the held state during another session's turn", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/tt-held"
		x.pyTile(t, tile, "h0")
		a, b := x.openNet(t, tile, "none"), x.openNet(t, tile, "none")
		g := x.gate(t) // a's turn lasts until b is done
		x.prompt(t, a, "fakeacp-steps: printf h1 > marker.txt; "+g.wait)
		x.waitHold(t, tile, 1)
		text := x.door(t, b, "tile_status", `{}`)
		if !strings.Contains(text, "Saves are held while you work: nothing rebuilt yet, 1 file(s) changed (marker.txt). tile_build builds them now") ||
			!strings.Contains(text, "2 agent sessions work on this tile") {
			t.Fatalf("the held state: %q", text)
		}
		text = x.door(t, b, "tile_build", `{}`)
		if !strings.Contains(text, "Built and reloaded apps/tt-held") || !strings.Contains(text, "started h1") {
			t.Fatalf("a build while held: %q", text)
		}
		x.served(t, tile, "h1")
		g.open(t)
		x.turnEnds(t, a, 1)
	})

	t.Run("a deployment's life", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/tt-dep"
		x.staticTile(t, tile, "<!doctype html><title>v0</title>")
		id := x.openNet(t, tile, "none")
		want := func(tool, args string, wants ...string) {
			t.Helper()
			text := x.door(t, id, tool, args)
			for _, w := range wants {
				if !strings.Contains(text, w) {
					t.Fatalf("%s %s: %q lacks %q", tool, args, text, w)
				}
			}
		}
		want("tile_deployment", `{"action":"add","name":"dev","attach":true}`, "| tile_deployment: Added dev at /c/apps/tt-dep+dev/", "later saves reach dev only")
		want("tile_deployment", `{"action":"branch","name":"dev","branch":"main"}`, "dev requires branch main now")
		want("tile_build", `{}`, "| tile_build: error ", "assigned a branch", "Instead: check out that branch")
		want("tile_deployment", `{"action":"branch","name":"dev","clear":true}`, "dev requires no branch now")
		x.write(t, tile, "index.html", "<!doctype html><title>v1</title>")
		x.settle(t)
		want("tile_build", `{}`, "| tile_build: apps/tt-dep+dev has no backend: nothing to build, and its pages reloaded.")
		want("tile_status", `{}`, "Saves reach dev only (live reload follows it)", "<- saves go here")
		// a deploy onto the deployment saves reach pauses live reload, and says so
		want("tile_deploy", `{"to":"dev"}`, "| tile_deploy: dev ", "Live reload is paused now (it was on dev)")
		want("tile_deployment", `{"action":"log","name":"dev"}`, "apps/tt-dep+dev deploy log, newest first:")
		want("tile_deploy", `{"to":"main","action":"promote","from":"dev"}`, "| tile_deploy: error Not done: this moves code onto main, the primary of apps/tt-dep")
		want("tile_deploy", `{"to":"main","action":"promote","from":"dev","person_asked":true}`, "main now runs c:", "promoted from dev")
		want("tile_deploy", `{"to":"main","action":"rollback","person_asked":true}`, "main now runs c:", "again (rolled back")
		want("tile_deployment", `{"action":"remove","name":"dev"}`, "error Not done: removing dev deletes its data")
		want("tile_deployment", `{"action":"remove","name":"dev","person_asked":true}`, "Removed dev")
	})

	t.Run("a call its client cancels stops at the daemon", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/tt-cancel" // its own: the failures' case makes apps/tt-page meanwhile
		x.staticTile(t, tile, "<!doctype html><title>cancel</title>")
		id := x.openNet(t, tile, "none")
		text := x.doorPrompt(t, id, "mcp-cancel 500 slow {}")
		if !strings.Contains(text, "| slow: cancelled (no answer)") {
			t.Fatalf("the client's view: %q", text)
		}
		select {
		case err := <-cancelled:
			if err == nil {
				t.Fatal("the call ran to its end at the daemon")
			}
		case <-time.After(20 * time.Second):
			t.Fatal("the call's context at the daemon was not cancelled")
		}
	})
}

// openNet opens a fake-agent session on tile with network scope net, in
// the mode that asks nothing, idle when it returns.
func (x *holdE2E) openNet(t *testing.T, tile, net string) string {
	t.Helper()
	info, code, err := x.st.Term.OpenAgentWith(auth.Principal{Owner: true}, term.AgentOpen{Cwd: tile, Net: net, Provider: "fake", Mode: "yolo"})
	if err != nil {
		t.Fatalf("open on %s: %d %v", tile, code, err)
	}
	x.waitFor(t, "the session to be idle", func() bool {
		i, ok := x.st.Term.Info(info.ID)
		return ok && i.Status == agent.StatusIdle
	})
	t.Cleanup(func() { x.st.Term.Kill(info.ID) })
	return info.ID
}

// door has session id's agent call tool through xbind's MCP server, and
// answers what it said of it.
func (x *holdE2E) door(t *testing.T, id, tool, args string) string {
	t.Helper()
	return x.doorPrompt(t, id, "mcp "+tool+" "+args)
}

// doorPrompt prompts session id and answers what its agent said in that turn.
func (x *holdE2E) doorPrompt(t *testing.T, id, prompt string) string {
	t.Helper()
	mark := x.mark()
	x.prompt(t, id, prompt)
	ended := func() bool {
		for _, e := range x.since(mark) {
			if ae, ok := session(e, id); ok && ae.Type == agent.EvTurnEnd {
				return true
			}
		}
		return false
	}
	if !x.poll(150*time.Second, ended) {
		t.Fatalf("the turn %q did not end", prompt)
	}
	var b strings.Builder
	for _, e := range x.since(mark) {
		if ae, ok := session(e, id); ok && ae.Type == agent.EvMessageDelta {
			if d := evData(ae); d["role"] == "agent" {
				s, _ := d["text"].(string)
				b.WriteString(s)
			}
		}
	}
	return b.String()
}
