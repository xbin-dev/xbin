package boot

import (
	"context"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/agenttools/tiletools"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/term"
)

// startsAt is a python backend that waits for the file at path when it starts,
// and then does what serve says.
func startsAt(path, serve string) string {
	return "import os, time\nwhile not os.path.exists('" + path + "'):\n    time.sleep(0.005)\n" + serve
}

// covers D441 — a session on several tiles whose turn stops to ask its person
// something, goes on, and ends while what it had let go of is still being
// built.
func TestSeveralTilesAsk(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace and runs coding-agent sessions")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3: the fixtures' backends are python ones")
	}
	x := bootHold(t)
	two := func(t *testing.T, name string) (a, b string) {
		a, b = "apps/"+name+"-a", "apps/"+name+"-b"
		x.pyTile(t, a, "v0")
		x.pyTile(t, b, "v0")
		return a, b
	}
	building := func(tile string) bool {
		st := x.st.Run.PrimaryState(tile)
		return st == "building" || st == "starting"
	}

	// The answer comes while a waits for b, which still starts: tile_build
	// waits for that build and has its answer, a request of the session's too.
	for name, serve := range map[string]string{"ok": pyServer, "bad": "raise SystemExit('no table')"} {
		t.Run("tile_build waits for what a question let go of: "+name, func(t *testing.T) {
			t.Parallel()
			a, b := two(t, "sa-"+name)
			g := x.gate(t)
			mark := x.mark()
			id := "s-" + name
			x.hold(id, false, true, a, b)
			x.write(t, a, "marker.txt", "v1")
			x.write(t, b, "marker.txt", "v1")
			x.write(t, b, "backend/server.py", startsAt(g.path, serve))
			x.waitHold(t, a, 1)
			x.waitHold(t, b, 2)
			x.hold(id, false, false, a, b) // it asks
			x.waitFor(t, "a to wait for b", func() bool { return x.st.Run.WaitsTogether(a) && building(b) })
			x.hold(id, false, true, a, b) // its person has answered
			built := make(chan []tiletools.TileBuilt, 1)
			ctx := beginsToWait{context.Background(), make(chan struct{}, 8)}
			go func() {
				res, err := x.st.buildSessionTiles(ctx, agenttools.Session{ID: id, Person: "owner", Tile: a, Tiles: []string{a, b}})
				if err != nil {
					t.Error(err)
				}
				built <- res
			}()
			select {
			case <-ctx.waits:
			case res := <-built:
				t.Fatalf("answered at once: %+v", res)
			}
			asks := make(chan http.Header, 1)
			ask := beginsToWait{context.Background(), make(chan struct{}, 8)}
			go func() {
				asks <- buildSeveralFirst(ask, x.st.turnHold, auth.Principal{Component: b, TermRef: "ref-" + b}, a)
			}()
			select {
			case <-ask.waits:
			case h := <-asks:
				t.Fatalf("a request of the session's went on at once: %v", h)
			}
			g.open(t)
			res, h := <-built, <-asks
			if len(res) != 2 || !res[0].OK || res[0].Unchanged || res[1].Unchanged || res[1].OK != (name == "ok") || name == "bad" && !strings.Contains(strings.Join(res[1].Log, ""), "no table") {
				t.Errorf("tile_build answers %+v", res)
			}
			if want := map[string]string{"ok": "ok; ", "bad": "failed; phase=start; "}[name]; !strings.HasPrefix(h.Get(headerBuild), want) || !strings.Contains(h.Get(headerBuild), "tiles="+a+","+b) {
				t.Errorf("the request is told %v", h)
			}
			// b is started once more where it failed beside the old a
			if n, m := x.count(mark, "build-start", a), x.count(mark, "build-start", b); n != 1 || m != map[string]int{"ok": 1, "bad": 2}[name] {
				t.Errorf("%d and %d builds", n, m)
			}
			x.hold(id, false, false, a, b)
			x.settle(t)
		})
	}

	// a waits for b, which still starts. Reload now in a's window, or bx build,
	// is a's alone: it is built, answers and takes over; b goes on by itself.
	t.Run("a build now of one that waits for the others", func(t *testing.T) {
		t.Parallel()
		a, b := two(t, "sa-now")
		g := x.gate(t)
		x.hold("s-now", false, true, a, b)
		x.write(t, a, "marker.txt", "v1")
		x.write(t, b, "marker.txt", "v1")
		x.write(t, b, "backend/server.py", startsAt(g.path, pyServer))
		x.waitHold(t, a, 1)
		x.waitHold(t, b, 2)
		x.hold("s-now", false, false, a, b)
		x.waitFor(t, "a to wait for b", func() bool { return x.st.Run.WaitsTogether(a) && building(b) })
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		res, err := x.st.tileBuildAs(ctx, auth.Principal{Owner: true}, a)
		if err != nil || !res.OK {
			t.Fatalf("built now: %+v, %v", res, err)
		}
		if _, got, _ := x.get(t, "/api/"+a+"/"); string(got) != "v1" || !building(b) {
			t.Errorf("a answers %s while b is %s", got, x.st.Run.PrimaryState(b))
		}
		g.open(t)
		x.served(t, b, "v1")
		x.settle(t)
	})

	// b fails after the turn has ended, whose end built nothing.
	t.Run("what fails after the turn is told, though a question let go of it", func(t *testing.T) {
		t.Parallel()
		a, b := two(t, "sa-late")
		id := x.openAsking(t, a, b)
		mark := x.mark()
		up, g := x.gate(t), x.gate(t)
		src := strings.ReplaceAll(startsAt(up.path, `raise SystemExit("no table")`), "\"", `\"`)
		x.prompt(t, id, `fakeacp-steps: printf "`+strings.ReplaceAll(src, "\n", `\n`)+`" > "$XBIN_WORKSPACE/`+b+`/backend/server.py"; `+g.wait+` ||| true`)
		x.allow(t, mark, id, 1)
		x.waitHold(t, b, 1)
		g.open(t)
		pid := x.permission(t, mark, id, 2)
		x.waitFor(t, "b to start", func() bool { return building(b) })
		if err := x.st.Term.AgentPermit(id, pid, "", agent.AllowOnce, "test"); err != nil {
			t.Fatal(err)
		}
		x.turnEnds(t, id, 1)
		if told := x.toldBy(mark, id, term.FromXbin); len(told) != 0 {
			t.Errorf("told before it failed: %q", told)
		}
		up.open(t)
		x.waitFor(t, "xbind's message", func() bool { return len(x.toldBy(mark, id, term.FromXbin)) > 0 })
		x.turnEnds(t, id, 2)
		x.settle(t)
		if told := x.toldBy(mark, id, term.FromXbin); len(told) != 1 || !strings.HasPrefix(told[0], "Your turn ended. What you changed in "+b+" isn't live.\n") || !strings.Contains(told[0], "no table") {
			t.Errorf("told %q", told)
		}
	})

	// The agent asks for a build, is answered that it goes on, and ends its
	// turn. b, which fails after that, is said by nobody else.
	for _, args := range []string{`{"wait_seconds":0}`, `{"tile":"$b","wait_seconds":0}`} {
		name := map[bool]string{true: "one", false: "all"}[strings.Contains(args, "tile")]
		t.Run("what tile_build was still building when the turn ended is told: "+name, func(t *testing.T) {
			t.Parallel()
			a, b := two(t, "sa-tool-"+name)
			args := strings.ReplaceAll(args, "$b", b)
			id := x.openSeveral(t, a, b)
			g := x.gate(t)
			letGo := x.st.watcher.Hold() // the build that the agent asks for is the only one
			t.Cleanup(letGo)
			x.write(t, b, "backend/server.py", startsAt(g.path, `raise SystemExit("no table")`))
			x.taken(t)
			if name == "all" { // which of them were saved is what it goes by
				letGo()
			}
			mark := x.mark()
			if text := x.door(t, id, "tile_build", args); !strings.Contains(text, "is still building") {
				t.Fatalf("tile_build: %q", text)
			}
			if told := x.toldBy(mark, id, term.FromXbin); len(told) != 0 {
				t.Errorf("told before it failed: %q", told)
			}
			g.open(t)
			x.waitFor(t, "xbind's message", func() bool { return len(x.toldBy(mark, id, term.FromXbin)) > 0 })
			x.turnEnds(t, id, 2)
			letGo()
			x.settle(t)
			if told := x.toldBy(mark, id, term.FromXbin); len(told) != 1 || !strings.HasPrefix(told[0], "Your turn ended. What you changed in "+b+" isn't live.\n") || !strings.Contains(told[0], "no table") {
				t.Errorf("told %q", told)
			}
			// it mends b, and the same call builds that
			x.write(t, b, "backend/server.py", pyServer)
			x.served(t, b, "v0")
			if text := x.door(t, id, "tile_build", strings.ReplaceAll(args, "0}", "30}")); strings.Contains(text, "Joined") || strings.Contains(text, "no table") {
				t.Errorf("tile_build, once b is mended: %q", text)
			}
		})
	}

	// b is being built for a save that isn't the session's: that is no
	// "nothing saved", and is built again after it, as on one tile.
	t.Run("tile_build waits for what somebody else's save builds", func(t *testing.T) {
		t.Parallel()
		a, b := two(t, "sa-theirs")
		g := x.gate(t)
		x.write(t, b, "backend/server.py", startsAt(g.path, pyServer))
		x.waitFor(t, "b to start", func() bool { return building(b) })
		built := make(chan []tiletools.TileBuilt, 1)
		ctx := beginsToWait{context.Background(), make(chan struct{}, 8)}
		go func() {
			res, err := x.st.buildSessionTiles(ctx, agenttools.Session{ID: "s-theirs", Person: "owner", Tile: a, Tiles: []string{a, b}})
			if err != nil {
				t.Error(err)
			}
			built <- res
		}()
		select {
		case <-ctx.waits:
		case res := <-built:
			t.Fatalf("answered at once: %+v", res)
		}
		g.open(t)
		if res := <-built; len(res) != 2 || !res[0].Unchanged || res[1].Unchanged || !res[1].OK {
			t.Errorf("tile_build answers %+v", res)
		}
		x.settle(t)
	})

	// p's live reload is paused, so what the turn saved in it reaches nothing:
	// the message about b says so.
	t.Run("a paused tile that was changed isn't said to be live", func(t *testing.T) {
		t.Parallel()
		a, b := two(t, "sa-paused")
		const p = "apps/sa-paused-p"
		x.staticTile(t, p, "v0")
		if code, body := x.post(t, "/api/xbin/deployments/live-reload/pause", map[string]any{"tile": p}); code != 200 {
			t.Fatalf("pause: %d %s", code, body)
		}
		x.settle(t)
		id := x.openSeveral(t, a, b, p)
		mark := x.mark()
		x.prompt(t, id, `fakeacp-steps: printf v1 > "$XBIN_WORKSPACE/`+a+`/marker.txt"; printf v1 > "$XBIN_WORKSPACE/`+p+`/index.html"; printf 'raise SystemExit("no table")' > "$XBIN_WORKSPACE/`+b+`/backend/server.py"`)
		x.waitFor(t, "xbind's message", func() bool { return len(x.toldBy(mark, id, term.FromXbin)) > 0 })
		x.turnEnds(t, id, 2)
		if told := x.toldBy(mark, id, term.FromXbin); len(told) != 1 || !strings.HasPrefix(told[0], "Your turn ended. What you changed is live in "+a+", but not in "+b+" and "+p+".\n") || !strings.Contains(told[0], p+" isn't live either: its live reload is paused") {
			t.Errorf("told %q", told)
		}
	})
}

// beginsToWait says when its caller begins to wait.
type beginsToWait struct {
	context.Context
	waits chan struct{}
}

func (c beginsToWait) Done() <-chan struct{} {
	c.waits <- struct{}{}
	return c.Context.Done()
}

// openAsking opens a fake-agent session on tiles that asks before each step.
func (x *holdE2E) openAsking(t *testing.T, tiles ...string) string {
	t.Helper()
	info, code, err := x.st.Term.OpenAgentWith(auth.Principal{Owner: true}, term.AgentOpen{Cwd: tiles[0], Tiles: tiles, Provider: "fake", Mode: "ask"})
	if err != nil {
		t.Fatalf("open on %v: %d %v", tiles, code, err)
	}
	x.waitFor(t, "the session to be idle", func() bool {
		i, ok := x.st.Term.Info(info.ID)
		return ok && i.Status == agent.StatusIdle
	})
	t.Cleanup(func() { x.st.Term.Kill(info.ID) })
	return info.ID
}

// allow answers session id's n-th permission request since mark with yes.
func (x *holdE2E) allow(t *testing.T, mark int, id string, n int) {
	t.Helper()
	if err := x.st.Term.AgentPermit(id, x.permission(t, mark, id, n), "", agent.AllowOnce, "test"); err != nil {
		t.Fatal(err)
	}
}
