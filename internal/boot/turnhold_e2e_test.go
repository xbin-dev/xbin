package boot

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/turnhold"
)

// covers D344 — held while an agent works, end to end: an xbind in this
// process (its watcher, save router, runner and terminal manager), the real
// agent host (`bx __agent-host`, built from this tree) and the scripted ACP
// agent (hack/fakeacp, the provider "fake"); saves are real files the agent
// writes from its terminal, or a person writes in the tile. Each case has a
// tile of its own: a python backend that answers the marker it read at its
// start, or a static tile. The cases run at once on the one daemon, but for
// two that touch what every case shares — the agent's command (t.Setenv)
// and the workspace setting — which run first, alone.
// Nothing waits for a time: a negative is counted after settle
// (settle_e2e_test.go), a step lasts until its gate opens.
func TestTurnHoldEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace and runs coding-agent sessions")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3: the fixtures' backends are python ones")
	}
	x := bootHold(t)

	// The saves are a turn's steps, each its own batch: a step waits on its
	// gate until the test saw its save held (and, for the last, the hold
	// event that says so), where a fixed sleep stood before.
	t.Run("three saves build once at the turn's end", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/h-three"
		x.pyTile(t, tile, "v0")
		mark := x.mark()
		id := x.open(t, tile, "yolo")
		g1, g2, g3 := x.gate(t), x.gate(t), x.gate(t)
		x.prompt(t, id, "fakeacp-steps: printf v1 > marker.txt; "+g1.wait+" ||| printf a > a.txt; "+g2.wait+" ||| printf b > b.txt; "+g3.wait)
		x.waitHold(t, tile, 1)
		g1.open(t)
		x.waitHold(t, tile, 2)
		g2.open(t)
		x.waitFor(t, "a hold event that says three files wait", func() bool { return x.heldWith(mark, tile, 3) })
		g3.open(t)
		x.turnEnds(t, id, 1)
		x.served(t, tile, "v1")
		x.settle(t)
		if n, r := x.count(mark, "build-start", tile), x.count(mark, "reload", tile); n != 1 || r != 1 {
			t.Fatalf("%d builds and %d reloads for a turn that saved three times, want one each", n, r)
		}
	})

	// The watcher hands a save over only after its debounce: one made as the
	// turn ends arrives after the release, which already read it. The case
	// is made exact: the last save is taken in by the watcher before the
	// turn ends (a watcher that read it only after the release would make it
	// a later save, which builds again: turnhold.covered), and its batch is
	// handed over only after the release (watch.Watcher.Hold) — on a busy
	// machine the debounce could otherwise run out first, and the save be
	// held, never reaching what this case is about. Other cases' saves may
	// share its batch: a batch is judged per tile (the next case).
	t.Run("a save in the turn's last moment is not built a second time", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/h-late"
		x.pyTile(t, tile, "v0")
		mark := x.mark()
		id := x.open(t, tile, "yolo")
		g1, g2 := x.gate(t), x.gate(t)
		x.prompt(t, id, "fakeacp-steps: printf v1 > marker.txt; "+g1.wait+" ||| printf late > late.txt; "+g2.wait)
		x.waitHold(t, tile, 1) // the first save is held before the last one comes
		letGo := x.st.watcher.Hold()
		t.Cleanup(letGo)
		g1.open(t)
		x.waitFor(t, "the last save", func() bool {
			_, err := os.Stat(filepath.Join(x.ws, tile, "late.txt"))
			return err == nil
		})
		x.taken(t) // the watcher has it, its batch kept back
		g2.open(t)
		x.turnEnds(t, id, 1)
		letGo()
		x.served(t, tile, "v1")
		x.settle(t) // the late save's batch, after the release, routed
		if n, r := x.count(mark, "build-start", tile), x.count(mark, "reload", tile); n != 1 || r != 1 {
			t.Fatalf("%d builds and %d reloads for a turn whose last save came as it ended, want one each", n, r)
		}
		if st := x.st.turnHold.StatusOf(tile); st.Held || st.Changed != 0 {
			t.Errorf("the tile after the turn: %+v", st)
		}
	})

	// The same last-moment save, and in the same batch another tile's save
	// made after the release — after the release's build began: a batch is
	// judged per tile, by when that tile's own files last changed, so the
	// other tile's later save neither reloads nor rebuilds this one again.
	// The order is forced: both saves taken in by the watcher while it hands
	// nothing over (Hold), the other one only once this tile's build began.
	t.Run("another tile's later save in the batch builds this one no second time", func(t *testing.T) {
		t.Parallel()
		const tile, other = "apps/h-mixed", "apps/h-mixed-other"
		x.pyTile(t, tile, "v0")
		x.staticTile(t, other, "o0")
		mark := x.mark()
		id := x.open(t, tile, "yolo")
		g1, g2 := x.gate(t), x.gate(t)
		x.prompt(t, id, "fakeacp-steps: printf v1 > marker.txt; "+g1.wait+" ||| printf late > late.txt; "+g2.wait)
		x.waitHold(t, tile, 1)
		letGo := x.st.watcher.Hold()
		t.Cleanup(letGo)
		g1.open(t)
		x.waitFor(t, "the last save", func() bool {
			_, err := os.Stat(filepath.Join(x.ws, tile, "late.txt"))
			return err == nil
		})
		x.taken(t) // this tile's last save: in the batch, before the turn's end
		g2.open(t)
		x.turnEnds(t, id, 1)
		x.waitFor(t, "the release's build", func() bool { return x.count(mark, "build-start", tile) == 1 })
		x.write(t, other, "index.html", "o1") // after the release, after its build read the work tree
		x.taken(t)                            // the other tile's save: in the same batch
		letGo()
		x.waitFor(t, "the other tile's reload", func() bool { return x.count(mark, "reload", other) == 1 })
		x.served(t, tile, "v1")
		x.settle(t)
		if n, r := x.count(mark, "build-start", tile), x.count(mark, "reload", tile); n != 1 || r != 1 {
			t.Fatalf("%d builds and %d reloads for a turn whose last save shared its batch with a later save of another tile, want one each", n, r)
		}
	})

	t.Run("a turn whose only save comes as it ends still builds", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/h-only-late"
		x.pyTile(t, tile, "v0")
		mark := x.mark()
		id := x.open(t, tile, "yolo")
		x.prompt(t, id, "fakeacp-steps: printf v1 > marker.txt")
		x.turnEnds(t, id, 1)
		x.served(t, tile, "v1")
		x.settle(t)
		if n, r := x.count(mark, "build-start", tile), x.count(mark, "reload", tile); n != 1 || r != 1 {
			t.Fatalf("%d builds and %d reloads for a turn that saved once as it ended, want one each", n, r)
		}
	})

	t.Run("a queued follow-up keeps the tile held", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/h-queue"
		x.pyTile(t, tile, "v0")
		mark := x.mark()
		id := x.open(t, tile, "yolo")
		g1, g2 := x.gate(t), x.gate(t)
		x.prompt(t, id, "fakeacp-steps: printf v1 > marker.txt; "+g1.wait)
		x.waitHold(t, tile, 1)
		res, err := x.st.Term.AgentQueue(context.Background(), id, agent.Prompt{Text: "fakeacp-steps: printf v2 > marker.txt; " + g2.wait}, false)
		if err != nil || res.Outcome != term.QueueHeld {
			t.Fatalf("the follow-up: %+v %v", res, err)
		}
		g1.open(t)
		x.onDisk(t, tile, "marker.txt", "v2") // the second turn's save, routed while it runs
		g2.open(t)
		x.turnEnds(t, id, 2)
		x.served(t, tile, "v2")
		x.settle(t)
		if n := x.count(mark, "build-start", tile); n != 1 {
			t.Fatalf("%d builds for two turns back to back, want one at the second's end", n)
		}
		first := x.nthTurnEnd(mark, id, 1)
		if r := x.index(mark, "reload", tile); r < first {
			t.Fatalf("the reload (event %d) came at the first turn's end (event %d)", r, first)
		}
	})

	t.Run("a person's save mid-turn, and a cancelled turn releases", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/h-cancel"
		x.pyTile(t, tile, "v0")
		mark := x.mark()
		id := x.open(t, tile, "yolo")
		x.prompt(t, id, "stall")
		x.says(t, id, "stalling")
		x.write(t, tile, "marker.txt", "v1") // the person's own save
		x.waitHold(t, tile, 1)
		if n, r := x.count(mark, "build-start", tile), x.count(mark, "reload", tile); n+r != 0 {
			t.Fatalf("a person's save while the agent works built %d and reloaded %d", n, r)
		}
		if err := x.st.Term.AgentCancel(id); err != nil {
			t.Fatal(err)
		}
		x.turnEnds(t, id, 1)
		x.served(t, tile, "v1")
		x.settle(t)
		if n := x.count(mark, "build-start", tile); n != 1 {
			t.Fatalf("%d builds after the cancel, want 1", n)
		}
	})

	t.Run("a crashed agent releases", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/h-crash"
		x.pyTile(t, tile, "v0")
		mark := x.mark()
		id := x.open(t, tile, "yolo")
		// the second step kills the agent host: no turn.end ever comes
		g := x.gate(t)
		x.prompt(t, id, "fakeacp-steps: printf v1 > marker.txt; "+g.wait+" ||| kill -9 $PPID")
		x.waitHold(t, tile, 1) // the save is held before the crash
		g.open(t)
		x.waitFor(t, "the session's end", func() bool { _, ok := x.st.Term.Info(id); return !ok })
		x.served(t, tile, "v1")
		x.settle(t)
		if n := x.count(mark, "build-start", tile); n != 1 {
			t.Fatalf("%d builds after the crash, want 1", n)
		}
		if st := x.st.turnHold.StatusOf(tile); st.Held || st.Changed != 0 {
			t.Fatalf("held after the crash: %+v", st)
		}
	})

	t.Run("a codex-style detached turn holds", func(t *testing.T) {
		const tile = "apps/h-detach"
		x.pyTile(t, tile, "v0")
		t.Setenv(agent.FakeEnv, x.fake+" --steer")
		id := x.open(t, tile, "yolo")
		t.Setenv(agent.FakeEnv, x.fake)
		x.prompt(t, id, "detach")
		x.says(t, id, "waiting for a steer")
		mark := x.mark()
		g := x.gate(t)
		res, err := x.st.Term.AgentQueue(context.Background(), id, agent.Prompt{Text: "fakeacp-steps: printf v1 > marker.txt; " + g.wait}, false)
		if err != nil || res.Outcome != term.QueueSteered {
			t.Fatalf("the steer: %+v %v", res, err)
		}
		x.waitHold(t, tile, 1) // the agent's own turn saved: held
		g.open(t)
		x.waitFor(t, "the detached turn's end", func() bool { return x.detachedEnd(mark, id) })
		x.served(t, tile, "v1")
		x.settle(t)
		if n := x.count(mark, "build-start", tile); n != 1 {
			t.Fatalf("%d builds for the agent's own turn, want 1", n)
		}
	})

	t.Run("a permission request releases, the answer holds again", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/h-perm"
		x.pyTile(t, tile, "v0")
		mark := x.mark()
		id := x.open(t, tile, "ask")
		g1, g2 := x.gate(t), x.gate(t)
		x.prompt(t, id, "fakeacp-steps: printf v1 > marker.txt; "+g1.wait+" ||| printf v2 > marker.txt; "+g2.wait)
		pid := x.permission(t, mark, id, 1)
		if err := x.st.Term.AgentPermit(id, pid, "", agent.AllowOnce, "test"); err != nil {
			t.Fatal(err)
		}
		x.waitHold(t, tile, 1) // running: step 1's save is held
		g1.open(t)
		// the second request lets go: one build
		pid = x.permission(t, mark, id, 2)
		x.served(t, tile, "v1")
		x.settle(t)
		if n := x.count(mark, "build-start", tile); n != 1 {
			t.Fatalf("%d builds once the agent waited for its person, want 1", n)
		}
		if err := x.st.Term.AgentPermit(id, pid, "", agent.AllowOnce, "test"); err != nil {
			t.Fatal(err)
		}
		x.waitHold(t, tile, 1) // running again: step 2's save is held
		g2.open(t)
		x.turnEnds(t, id, 1)
		x.served(t, tile, "v2")
		x.settle(t)
		if n := x.count(mark, "build-start", tile); n != 2 {
			t.Fatalf("%d builds, want 2 (at the request, at the turn's end)", n)
		}
	})

	t.Run("two sessions on one tile", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/h-two"
		x.pyTile(t, tile, "v0")
		mark := x.mark()
		a, b := x.open(t, tile, "yolo"), x.open(t, tile, "yolo")
		x.prompt(t, a, "stall")
		x.prompt(t, b, "stall")
		x.says(t, a, "stalling")
		x.says(t, b, "stalling")
		x.write(t, tile, "marker.txt", "v1")
		x.waitHold(t, tile, 1)
		if err := x.st.Term.AgentCancel(a); err != nil {
			t.Fatal(err)
		}
		x.turnEnds(t, a, 1)
		x.settle(t)
		if n, r := x.count(mark, "build-start", tile), x.count(mark, "reload", tile); n+r != 0 {
			t.Fatalf("built %d and reloaded %d times while the other session works", n, r)
		}
		if st := x.st.turnHold.StatusOf(tile); !st.Held || st.Sessions != 1 || st.Changed != 1 {
			t.Fatalf("one session left: %+v", st)
		}
		if err := x.st.Term.AgentCancel(b); err != nil {
			t.Fatal(err)
		}
		x.turnEnds(t, b, 1)
		x.served(t, tile, "v1")
		x.settle(t)
		if n := x.count(mark, "build-start", tile); n != 1 {
			t.Fatalf("%d builds after the last session stopped, want 1", n)
		}
	})

	t.Run("a tile a person paused is untouched", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/h-paused"
		x.staticTile(t, tile, "p0")
		if code, body := x.post(t, "/api/xbin/deployments/live-reload/pause", map[string]any{"tile": tile}); code != 200 {
			t.Fatalf("pause: %d %s", code, body)
		}
		mark := x.mark()
		id := x.open(t, tile, "yolo")
		g := x.gate(t)
		x.prompt(t, id, "fakeacp-steps: printf p1 > index.html; "+g.wait)
		x.onDisk(t, tile, "index.html", "p1") // the save routed while the turn runs
		g.open(t)
		x.turnEnds(t, id, 1)
		x.settle(t)
		if r := x.count(mark, "reload", tile); r != 0 {
			t.Fatalf("a paused tile reloaded %d times", r)
		}
		for _, h := range x.holds(mark, tile) {
			if h.Changed != 0 {
				t.Fatalf("a paused tile's save was held: %v", x.holds(mark, tile))
			}
		}
		if st := x.st.turnHold.StatusOf(tile); st.Changed != 0 {
			t.Fatalf("a paused tile's hold: %+v", st)
		}
	})

	t.Run("a frontend-only tile reloads once", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/h-static"
		x.staticTile(t, tile, "s0")
		mark := x.mark()
		id := x.open(t, tile, "yolo")
		g1, g2 := x.gate(t), x.gate(t)
		x.prompt(t, id, "fakeacp-steps: printf s1 > index.html; "+g1.wait+" ||| printf s2 > other.html; "+g2.wait)
		x.waitHold(t, tile, 1)
		g1.open(t)
		x.waitFor(t, "a hold event that says two files wait", func() bool { return x.heldWith(mark, tile, 2) })
		g2.open(t)
		x.turnEnds(t, id, 1)
		x.waitFor(t, "the reload", func() bool { return x.count(mark, "reload", tile) == 1 })
		x.settle(t)
		if r, n := x.count(mark, "reload", tile), x.count(mark, "build-start", tile); r != 1 || n != 0 {
			t.Fatalf("%d reloads and %d builds for a frontend-only tile, want one reload", r, n)
		}
	})

	t.Run("the agent's own call gets its new code first", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/h-first"
		x.pyTile(t, tile, "v0")
		mark := x.mark()
		id := x.open(t, tile, "yolo")
		call := `curl -s -D - -H "Authorization: Bearer $XBIN_TOKEN" "$XBIN_URL/api/` + tile + `/"`
		g1, g2 := x.gate(t), x.gate(t)
		x.prompt(t, id, "fakeacp-steps: printf v1 > marker.txt; "+g1.wait+" ||| "+call)
		x.waitHold(t, tile, 1) // the save waits when the call comes
		g1.open(t)
		x.turnEnds(t, id, 1)
		out := x.said(id)
		if !strings.Contains(out, "X-Xbin-Build: ok; gen=") || !strings.HasSuffix(strings.TrimSpace(out), "v1") {
			t.Fatalf("the agent's call answered:\n%s", out)
		}
		x.settle(t)
		if n := x.count(mark, "build-start", tile); n != 1 {
			t.Fatalf("%d builds: build first, and nothing left at the turn's end (want 1)", n)
		}
		// a build that fails: the agent hears why, and the generation before it answers
		mark = x.mark()
		x.prompt(t, id, "fakeacp-steps: printf 'this is not python' > backend/server.py; "+g2.wait+" ||| "+call)
		x.waitHold(t, tile, 1)
		g2.open(t)
		x.turnEnds(t, id, 2)
		out = x.said(id)
		if !strings.Contains(out, "X-Xbin-Build: failed; phase=start") || !strings.Contains(out, "X-Xbin-Build-Error: ") || !strings.HasSuffix(strings.TrimSpace(out), "v1") {
			t.Fatalf("the agent's call after a failed build answered:\n%s", out)
		}
		// others' calls, and the agent's own once nothing waits, carry nothing
		if _, _, h := x.get(t, "/api/"+tile+"/"); h.Get("X-XBin-Build") != "" {
			t.Errorf("a person's call carries X-XBin-Build: %q", h.Get("X-XBin-Build"))
		}
		x.write(t, tile, "backend/server.py", pyServer)
		x.served(t, tile, "v1")
	})

	t.Run("the setting off: what waits builds at once, and every save after it", func(t *testing.T) {
		const tile = "apps/h-off"
		x.pyTile(t, tile, "v0")
		mark := x.mark()
		id := x.open(t, tile, "yolo")
		x.prompt(t, id, "stall")
		x.says(t, id, "stalling")
		x.write(t, tile, "marker.txt", "v1")
		x.waitHold(t, tile, 1)
		if code, body := x.put(t, "/api/xbin/workspace-settings", map[string]any{"agentTurnHold": false}); code != 200 {
			t.Fatalf("turning it off: %d %s", code, body)
		}
		t.Cleanup(func() { x.put(t, "/api/xbin/workspace-settings", map[string]any{"agentTurnHold": true}) })
		x.served(t, tile, "v1") // what waited, built at once
		x.write(t, tile, "marker.txt", "v2")
		x.served(t, tile, "v2") // a save while the agent works builds as before
		if st := x.st.turnHold.StatusOf(tile); st.Held || st.Enabled {
			t.Fatalf("with the setting off: %+v", st)
		}
		if err := x.st.Term.AgentCancel(id); err != nil {
			t.Fatal(err)
		}
		x.turnEnds(t, id, 1)
		x.settle(t)
		if n := x.count(mark, "build-start", tile); n != 2 {
			t.Fatalf("%d builds, want 2 (the waiting save at the switch, the next save at once)", n)
		}
	})

	t.Run("build now: the route, held or not", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/h-now"
		x.pyTile(t, tile, "v0")
		id := x.open(t, tile, "yolo")
		x.prompt(t, id, "stall")
		x.says(t, id, "stalling")
		x.write(t, tile, "marker.txt", "v1")
		x.waitHold(t, tile, 1)
		code, body, _ := x.get(t, "/api/xbin/tile-build?tile="+tile)
		var hold struct {
			Tile, LiveReload string
			turnhold.Status
		}
		if err := json.Unmarshal(body, &hold); code != 200 || err != nil || !hold.Held || hold.Changed != 1 || hold.Paths[0] != "marker.txt" || hold.LiveReload != "main" || !hold.Enabled {
			t.Fatalf("GET /tile-build: %d %s", code, body)
		}
		code, body = x.post(t, "/api/xbin/tile-build?tile="+tile, nil)
		var res struct {
			Tile         string
			OK, Backend  bool
			Gen          int
			Log          []string
			Phase, Error string
			DurationMs   int64
		}
		if err := json.Unmarshal(body, &res); code != 200 || err != nil || !res.OK || !res.Backend || res.Gen == 0 || res.Tile != tile || len(res.Log) == 0 || res.Log[0] != "started v1" {
			t.Fatalf("POST /tile-build: %d %s", code, body)
		}
		x.served(t, tile, "v1")
		if st := x.st.turnHold.StatusOf(tile); !st.Held || st.Changed != 0 {
			t.Fatalf("after a build now the tile stays held, its saves cleared: %+v", st)
		}
		if code, body, _ := x.get(t, "/api/xbin/tile-status?component="+tile); code != 200 || !strings.Contains(string(body), `"hold":{"changed":0,"held":true,"sessions":1}`) {
			t.Fatalf("/tile-status while held: %d %s", code, body)
		}
		if err := x.st.Term.AgentCancel(id); err != nil {
			t.Fatal(err)
		}
		x.turnEnds(t, id, 1)
		// a failed build answers ok false, its phase and the compiler's or start's words
		mark := x.mark()
		letGo := x.st.watcher.Hold() // the build alone drives this save
		defer letGo()
		x.write(t, tile, "backend/server.py", "this is not python\n")
		x.taken(t)
		code, body = x.post(t, "/api/xbin/tile-build?tile="+tile, nil)
		if err := json.Unmarshal(body, &res); code != 200 || err != nil || res.OK || res.Phase != "start" || res.Error == "" || res.Gen == 0 {
			t.Fatalf("a failed build now: %d %s", code, body)
		}
		letGo()
		x.settle(t)
		// a reload after the failure would say that it is over
		if r, e := x.count(mark, "reload", tile), x.count(mark, "build-error", tile); r != 1 || e != 1 || x.index(mark, "reload", tile) > x.index(mark, "build-error", tile) {
			t.Fatalf("a failed build now said %d reloads and %d failures, the reload at %d, the failure at %d; want one each, the reload first",
				r, e, x.index(mark, "reload", tile), x.index(mark, "build-error", tile))
		}
		x.write(t, tile, "backend/server.py", pyServer)
		x.served(t, tile, "v1")
		// a paused tile refuses it
		const paused = "apps/h-now-paused"
		x.staticTile(t, paused, "p0")
		x.post(t, "/api/xbin/deployments/live-reload/pause", map[string]any{"tile": paused})
		if code, body := x.post(t, "/api/xbin/tile-build?tile="+paused, nil); code != 409 || !strings.Contains(string(body), "paused") {
			t.Fatalf("build now of a paused tile: %d %s", code, body)
		}
	})
}

// ---- the rig ----

// holdE2E is a booted xbind and what the test saw of it.
type holdE2E struct {
	t     *testing.T
	st    *State
	ws    string
	base  string
	fake  string
	gates string // the scripted steps' gates (settle_e2e_test.go), outside the workspace

	mu   sync.Mutex
	evs  []events.Event
	lost bool // the hub dropped the subscriber before the test ended: evs is not every event
}

const pyServer = `import os, signal, threading
from http.server import BaseHTTPRequestHandler
from socketserver import UnixStreamServer

MARKER = open("marker.txt").read().strip()
print("started", MARKER, flush=True)

class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        body = MARKER.encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass

class Server(UnixStreamServer):
    def get_request(self):
        req, _ = self.socket.accept()
        return req, ("xbin", 0)

srv = Server(os.environ["XBIN_SOCKET"], Handler)
signal.signal(signal.SIGTERM, lambda *_: threading.Thread(target=srv.shutdown).start())
srv.serve_forever()
`

// bootHold builds bx and the scripted agent, boots a fresh workspace
// without auth and serves it until the test ends.
func bootHold(t *testing.T) *holdE2E {
	t.Helper()
	quiet(t)
	bin := t.TempDir()
	repo, _ := filepath.Abs("../..")
	for _, b := range [][2]string{{"bx", "./cmd/bx"}, {"fakeacp", "./hack/fakeacp"}} {
		cmd := exec.Command("go", "build", "-o", filepath.Join(bin, b[0]), b[1]) // exec-ok: a test builds the tree's own tools
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v\n%s", b[1], err, out)
		}
	}
	x := &holdE2E{t: t, fake: filepath.Join(bin, "fakeacp"), gates: t.TempDir()}
	t.Setenv(agent.FakeEnv, x.fake)
	x.ws = testWS(t)
	if err := InitWorkspace(x.ws); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg := testConfig(x.ws, ln)
	cfg.Bin = bin
	st, err := prepare(cfg)
	if err != nil {
		t.Fatal(err)
	}
	x.st, x.base = st, "http://"+ln.Addr().String()
	// what the cases read: the runner's and the hold's events, the agents' turn ends, statuses, words and requests,
	// and settle's own (settle_e2e_test.go)
	ch, unsub := st.Hub.Subscribe(func(e events.Event) bool {
		switch e.Type {
		case "reload", "build-start", "build-ok", "build-error", turnhold.EventType, settleEvent:
			return true
		case "session":
			se, ok := e.Data.(term.SessionEvent)
			return ok && (se.Type == agent.EvTurnEnd || se.Type == agent.EvPermissionRequest || se.Type == agent.EvMessageDelta)
		}
		return false
	})
	var stopping atomic.Bool
	go func() {
		for e := range ch {
			x.mu.Lock()
			x.evs = append(x.evs, e)
			x.mu.Unlock()
		}
		x.mu.Lock()
		x.lost = !stopping.Load()
		x.mu.Unlock()
	}()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- st.serve(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
			noneLeftBehind(t, x.ws)
		case <-time.After(60 * time.Second):
			t.Error("the daemon did not stop")
		}
		stopping.Store(true)
		unsub()
	})
	x.waitFor(t, "the daemon to answer", func() bool {
		r, err := http.Get(x.base + "/healthz")
		if err != nil {
			return false
		}
		r.Body.Close()
		return r.StatusCode == 200
	})
	return x
}

func (x *holdE2E) write(t *testing.T, tile, rel, body string) {
	t.Helper()
	p := filepath.Join(x.ws, filepath.FromSlash(tile), filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// pyTile makes a tile whose python backend answers marker, and starts it.
func (x *holdE2E) pyTile(t *testing.T, tile, marker string) {
	t.Helper()
	x.write(t, tile, "backend/server.py", pyServer)
	x.write(t, tile, "marker.txt", marker)
	x.write(t, tile, "xbin.json", `{"runtime":"python"}`)
	x.waitFor(t, tile+" to be registered", func() bool { _, ok := x.st.Reg.Component(tile); return ok })
	x.served(t, tile, marker)
	x.settle(t) // what making it started (a batch after the first build, its rebuild) is over before a case marks
}

// staticTile makes a frontend-only tile.
func (x *holdE2E) staticTile(t *testing.T, tile, body string) {
	t.Helper()
	x.write(t, tile, "index.html", body)
	x.write(t, tile, "xbin.json", `{"runtime":"static"}`)
	x.waitFor(t, tile+" to be registered", func() bool { _, ok := x.st.Reg.Component(tile); return ok })
	x.settle(t)
}

// served waits until tile's backend answers want.
func (x *holdE2E) served(t *testing.T, tile, want string) {
	t.Helper()
	var last string
	ok := x.poll(30*time.Second, func() bool {
		_, b, _ := x.get(t, "/api/"+tile+"/")
		last = string(b)
		return last == want
	})
	if !ok {
		t.Fatalf("%s never answered %q (last: %q)", tile, want, last)
	}
}

func (x *holdE2E) get(t *testing.T, path string) (int, []byte, http.Header) {
	t.Helper()
	r, err := http.Get(x.base + path)
	if err != nil {
		return 0, nil, nil
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, b, r.Header
}

func (x *holdE2E) post(t *testing.T, path string, body any) (int, []byte) {
	t.Helper()
	return x.send(t, "POST", path, body)
}

func (x *holdE2E) put(t *testing.T, path string, body any) (int, []byte) {
	t.Helper()
	return x.send(t, "PUT", path, body)
}

func (x *holdE2E) send(t *testing.T, method, path string, body any) (int, []byte) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = strings.NewReader(string(b))
	}
	req, _ := http.NewRequest(method, x.base+path, rd)
	req.Header.Set("Content-Type", "application/json")
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, b
}

// open opens a fake-agent session on tile in mode, idle when it returns.
func (x *holdE2E) open(t *testing.T, tile, mode string) string {
	t.Helper()
	info, code, err := x.st.Term.OpenAgent(auth.Principal{Owner: true}, tile, "", "fake", mode, "", "", nil)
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

func (x *holdE2E) prompt(t *testing.T, id, text string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := x.st.Term.AgentPrompt(ctx, id, text); err != nil {
		t.Fatalf("prompt %q: %v", text, err)
	}
}

// mark is where the events seen so far end.
func (x *holdE2E) mark() int {
	x.mu.Lock()
	defer x.mu.Unlock()
	return len(x.evs)
}

func (x *holdE2E) since(mark int) []events.Event {
	x.mu.Lock()
	defer x.mu.Unlock()
	return append([]events.Event(nil), x.evs[mark:]...)
}

// session is e's agent event when it is session id's.
func session(e events.Event, id string) (agent.Event, bool) {
	se, ok := e.Data.(term.SessionEvent)
	if e.Type != "session" || !ok || se.ID != id {
		return agent.Event{}, false
	}
	return se.Event, true
}

func evData(e agent.Event) map[string]any {
	var m map[string]any
	_ = json.Unmarshal(e.Data, &m)
	return m
}

// count is how many events of typ for tile came since mark.
func (x *holdE2E) count(mark int, typ, tile string) int {
	n := 0
	for _, e := range x.since(mark) {
		if e.Type == typ && e.Component == tile {
			n++
		}
	}
	return n
}

// index is the first event of typ for tile since mark (its index from mark; -1: none).
func (x *holdE2E) index(mark int, typ, tile string) int {
	for i, e := range x.since(mark) {
		if e.Type == typ && e.Component == tile {
			return i
		}
	}
	return -1
}

// nthTurnEnd is the index (from mark) of session id's n-th turn.end; -1: none.
func (x *holdE2E) nthTurnEnd(mark int, id string, n int) int {
	for i, e := range x.since(mark) {
		if ae, ok := session(e, id); ok && ae.Type == agent.EvTurnEnd {
			if n--; n == 0 {
				return i
			}
		}
	}
	return -1
}

// turnEnds waits for session id's n-th turn.end since it was opened.
func (x *holdE2E) turnEnds(t *testing.T, id string, n int) {
	t.Helper()
	x.waitFor(t, fmt.Sprintf("turn end %d of %s", n, id), func() bool { return x.nthTurnEnd(0, id, n) >= 0 })
}

func (x *holdE2E) detachedEnd(mark int, id string) bool {
	for _, e := range x.since(mark) {
		if ae, ok := session(e, id); ok && ae.Type == agent.EvTurnEnd && evData(ae)["detached"] == true {
			return true
		}
	}
	return false
}

// says waits for an agent message of session id that holds s.
func (x *holdE2E) says(t *testing.T, id, s string) {
	t.Helper()
	x.waitFor(t, "the agent to say "+s, func() bool { return strings.Contains(x.said(id), s) })
}

// said is everything session id's agent said, joined.
func (x *holdE2E) said(id string) string {
	var b strings.Builder
	for _, e := range x.since(0) {
		if ae, ok := session(e, id); ok && ae.Type == agent.EvMessageDelta {
			if d := evData(ae); d["role"] == "agent" {
				txt, _ := d["text"].(string)
				b.WriteString(txt)
			}
		}
	}
	return b.String()
}

// permission waits for session id's n-th permission request since mark, and
// answers its id.
func (x *holdE2E) permission(t *testing.T, mark int, id string, n int) string {
	t.Helper()
	var pid string
	x.waitFor(t, fmt.Sprintf("permission request %d", n), func() bool {
		k := n
		for _, e := range x.since(mark) {
			if ae, ok := session(e, id); ok && ae.Type == agent.EvPermissionRequest {
				if k--; k == 0 {
					pid, _ = evData(ae)["pid"].(string)
					return true
				}
			}
		}
		return false
	})
	return pid
}

// holds is tile's hold events since mark.
func (x *holdE2E) holds(mark int, tile string) []turnhold.Event {
	var out []turnhold.Event
	for _, e := range x.since(mark) {
		if e.Type == turnhold.EventType && e.Component == tile {
			out = append(out, e.Data.(turnhold.Event))
		}
	}
	return out
}

// heldWith: a hold event since mark said tile was held with n changed files.
func (x *holdE2E) heldWith(mark int, tile string, n int) bool {
	for _, h := range x.holds(mark, tile) {
		if h.Held && h.Changed == n {
			return true
		}
	}
	return false
}

// waitHold waits until tile is held with at least n changed files.
func (x *holdE2E) waitHold(t *testing.T, tile string, n int) {
	t.Helper()
	x.waitFor(t, fmt.Sprintf("%s held with %d files", tile, n), func() bool {
		st := x.st.turnHold.StatusOf(tile)
		return st.Held && st.Changed >= n
	})
}

func (x *holdE2E) poll(d time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(d)
	for !cond() {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(25 * time.Millisecond)
	}
	return true
}

func (x *holdE2E) waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	if !x.poll(45*time.Second, cond) {
		t.Fatalf("timed out waiting for %s", what)
	}
}
