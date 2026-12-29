package boot

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/test/family"
)

// family makes the six tiles in version 1, lets them call each other, and
// starts them.
func (x *holdE2E) family(t *testing.T) {
	t.Helper()
	letGo := x.st.watcher.Hold() // each tile whole, not file by file
	for _, tile := range family.Tiles() {
		for rel, body := range family.Files(tile) {
			x.write(t, tile, rel, body)
		}
	}
	letGo()
	x.waitFor(t, "the family to be registered", func() bool {
		for _, tile := range family.Tiles() {
			if _, ok := x.st.Reg.Component(tile); !ok {
				return false
			}
		}
		return true
	})
	for from, deps := range family.Deps {
		for _, d := range deps {
			if code, b := x.post(t, "/api/xbin/grants", map[string]string{"from": from, "target": d, "role": "writer"}); code != 200 {
				t.Fatalf("grant %s → %s: %d %s", from, d, code, b)
			}
		}
	}
	x.settle(t)
	var last string
	if !x.poll(3*time.Minute, func() bool { // the first Go build is of the whole standard library
		code, b := x.post(t, "/api/apps/fam-gate/w", map[string]int{"n": 1})
		last = fmt.Sprintf("%d %s", code, b)
		return code == 200 && strings.Contains(string(b), `"v":1`)
	}) {
		t.Fatalf("the family never answered: %s", last)
	}
	x.settle(t)
}

// hold holds or lets go of tiles for session id: all in one step, or, as
// before there were sessions on several, one by one.
func (x *holdE2E) hold(id string, oneByOne, on bool, tiles ...string) {
	var all []term.HeldTile
	for _, tile := range tiles {
		all = append(all, term.HeldTile{Tile: tile, Ref: "ref-" + tile})
	}
	if !oneByOne {
		x.st.Term.TurnHold(id, all, on)
		return
	}
	for _, h := range all {
		x.st.Term.TurnHold(id, []term.HeldTile{h}, on)
	}
}

// covers D441 — a session's tiles go live together: six backends (Go, Node,
// Python) change the API they share in one turn, while people write through
// the first without a pause. Until the last new version is up everybody is
// served by the old ones, and no request fails or passes both; then all take
// over. The slowest is held back by the test, so the order is exact.
//
// XBIN_SEVERAL_ROUNDS=20 runs that many rounds, half of them once more with
// the tiles let go one by one, and logs how long new versions met old ones
// in both.
func TestSeveralTilesGoLiveTogether(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace and builds six backends")
	}
	for _, b := range []string{"python3", "node", "go"} {
		if _, err := exec.LookPath(b); err != nil {
			t.Skipf("no %s", b)
		}
	}
	x := bootHold(t)
	if out, err := exec.Command("go", "env", "GOCACHE").Output(); err == nil { // else each run compiles the standard library
		_ = os.Remove(filepath.Join(x.ws, ".xbin", "cache", "go-build"))
		if err := os.Symlink(strings.TrimSpace(string(out)), filepath.Join(x.ws, ".xbin", "cache", "go-build")); err != nil {
			t.Fatal(err)
		}
	}
	x.family(t)
	rounds, measure := 2, false
	if n, err := strconv.Atoi(os.Getenv("XBIN_SEVERAL_ROUNDS")); err == nil {
		rounds, measure = n, true
	}
	v := 1
	change := func(oneByOne bool) *family.Press {
		v++
		mark := x.mark()
		p := family.Start(x.base, nil)
		id := fmt.Sprintf("s%d", v)
		x.hold(id, oneByOne, true, family.Tiles()...)
		up := x.gate(t)
		if !oneByOne {
			x.write(t, family.Stock, family.HoldFile, up.path)
		}
		for _, tile := range family.Tiles() {
			rel, body := family.Source(tile, v)
			x.write(t, tile, rel, body)
		}
		for _, tile := range family.Tiles() {
			x.waitHold(t, tile, map[bool]int{true: 2, false: 1}[tile == family.Stock && !oneByOne])
		}
		x.hold(id, oneByOne, false, family.Tiles()...)
		if !oneByOne {
			for _, tile := range family.Tiles() {
				if tile != family.Stock {
					x.waitFor(t, tile+"'s new version to wait", func() bool { return x.st.Run.PrimaryState(tile) == "starting" && x.st.Run.WaitsTogether(tile) })
				}
			}
			for _, tile := range family.Tiles() {
				if n, r := x.count(mark, "build-ok", tile), x.count(mark, "reload", tile); n+r != 0 {
					t.Errorf("%s took over (%d) or reloaded (%d) before fam-stock was up", tile, n, r)
				}
			}
			if n, mixed := p.Seen(v); n != 0 || mixed != 0 {
				t.Errorf("before the switch %d answers of the new version, %d mixed", n, mixed)
			}
			up.open(t)
		}
		x.waitFor(t, "every tile to take over", func() bool {
			for _, tile := range family.Tiles() {
				if x.count(mark, "build-ok", tile) == 0 {
					return false
				}
			}
			return true
		})
		x.settle(t)
		p.End()
		for _, tile := range family.Tiles() {
			if n, r := x.count(mark, "build-start", tile), x.count(mark, "reload", tile); n != 1 || r != 1 {
				t.Errorf("%s: %d builds and %d reloads, want one each", tile, n, r)
			}
		}
		if !oneByOne {
			last := 0
			for _, tile := range family.Tiles() {
				last = max(last, x.index(mark, "build-ok", tile))
			}
			for _, tile := range family.Tiles() {
				if i := x.index(mark, "reload", tile); i < last {
					t.Errorf("%s's pages reloaded before every tile had taken over", tile)
				}
			}
		}
		for i, f := range p.Failed() {
			if !oneByOne && i < 5 {
				t.Errorf("a request failed: %s", f)
			}
		}
		if code, b := x.post(t, "/api/apps/fam-gate/w", map[string]int{"n": 1}); code != 200 || !strings.Contains(string(b), fmt.Sprintf(`"v":%d`, v)) || !strings.Contains(string(b), `"mixed":false`) && !strings.Contains(string(b), `"mixed": false`) {
			t.Errorf("after the switch: %d %s", code, b)
		}
		return p
	}
	var together, apart []*family.Press
	for range rounds {
		together = append(together, change(false))
	}
	t.Log(family.Report("together", together))
	if measure {
		for range max(rounds/2, 1) {
			apart = append(apart, change(true))
		}
		t.Log(family.Report("one by one", apart))
	}
}

// openSeveral opens a fake-agent session on tiles, the first first.
func (x *holdE2E) openSeveral(t *testing.T, tiles ...string) string {
	t.Helper()
	info, code, err := x.st.Term.OpenAgentWith(auth.Principal{Owner: true}, term.AgentOpen{Cwd: tiles[0], Tiles: tiles, Provider: "fake", Mode: "yolo"})
	if err != nil {
		t.Fatalf("open on %v: %d %v", tiles, code, err)
	}
	if !slices.Equal(info.Tiles, tiles) {
		t.Fatalf("the session has %v, want %v", info.Tiles, tiles)
	}
	x.waitFor(t, "the session to be idle", func() bool {
		i, ok := x.st.Term.Info(info.ID)
		return ok && i.Status == agent.StatusIdle
	})
	t.Cleanup(func() { x.st.Term.Kill(info.ID) })
	return info.ID
}

// toldBy is what went into session id from sender since mark.
func (x *holdE2E) toldBy(mark int, id, sender string) (out []string) {
	for _, e := range x.since(mark) {
		if ae, ok := session(e, id); ok && ae.Type == agent.EvMessageDelta {
			if d := evData(ae); d["role"] == "user" && d["from"] == sender {
				s, _ := d["text"].(string)
				out = append(out, s)
			}
		}
	}
	return out
}

// covers D441 — a coding agent's session on three tiles, end to end: what it
// writes goes live together at its turn's end, what doesn't start is told to
// it by xbind, its own requests and tile_build see all it wrote.
func TestSeveralTilesSession(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace and runs coding-agent sessions")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3: the fixtures' backends are python ones")
	}
	x := bootHold(t)
	three := func(t *testing.T, name string) (a, b, c string) {
		a, b, c = "apps/"+name+"-a", "apps/"+name+"-b", "apps/"+name+"-c"
		for _, tile := range []string{a, b, c} {
			x.pyTile(t, tile, "v0")
		}
		return a, b, c
	}
	in := func(tile string) string { return `"$XBIN_WORKSPACE/` + tile + `"` }

	t.Run("a turn's tiles go live together, and the agent is told of the one that doesn't", func(t *testing.T) {
		t.Parallel()
		a, b, c := three(t, "sv-turn")
		id := x.openSeveral(t, a, b, c)
		mark := x.mark()
		g := x.gate(t)
		x.prompt(t, id, "fakeacp-steps: printf v1 > "+in(a)+"/marker.txt; printf v1 > "+in(b)+"/marker.txt; printf 'raise SystemExit(\"no table\")' > "+in(c)+"/backend/server.py; "+g.wait)
		for _, tile := range []string{a, b, c} {
			x.waitHold(t, tile, 1)
			if st := x.st.turnHold.StatusOf(tile); st.Tiles != 3 {
				t.Errorf("%s says the session has %d tiles", tile, st.Tiles)
			}
		}
		g.open(t)
		x.waitFor(t, "xbind's message", func() bool { return len(x.toldBy(mark, id, term.FromXbin)) == 1 })
		x.turnEnds(t, id, 2) // its turn's end, and the end of the one xbind started
		x.settle(t)
		told := x.toldBy(mark, id, term.FromXbin)
		if len(told) != 1 || !strings.Contains(told[0], "live in "+a+" and "+b+", but not in "+c+".") || !strings.Contains(told[0], c+" doesn't start; its version from before serves on, beside the new versions of "+a+" and "+b+".") || !strings.Contains(told[0], "no table") {
			t.Fatalf("told %q", told)
		}
		x.served(t, a, "v1")
		x.served(t, b, "v1")
		x.served(t, c, "v0")
		// who looks only now, with no event heard, is told too: c serves, by its old version
		for tile, want := range map[string]bool{a: false, b: false, c: true} {
			if h, err := x.st.tileHoldAs(auth.Principal{Owner: true}, tile); err != nil || (h.Failed != "") != want || strings.Contains(h.Failed, "\n") {
				t.Errorf("GET /tile-build of %s says failed %q (%v)", tile, h.Failed, err)
			}
		}
		failed := x.index(mark, "build-error", c)
		for _, tile := range []string{a, b, c} {
			if n := x.count(mark, "reload", tile); n != 1 {
				t.Errorf("%s reloaded %d times", tile, n)
			}
			// c has failed only once it was started again beside the new a and b
			if tile != c && (x.index(mark, "build-ok", tile) > failed || x.count(mark, "build-ok", tile) != 1) {
				t.Errorf("%s failed before %s took over", c, tile)
			}
		}
		if x.index(mark, "reload", c) > failed {
			t.Errorf("%s's pages reloaded after its failure was said", c)
		}
		if n, told := x.count(mark, "build-start", c), x.count(mark, "build-error", c); n != 2 || told != 1 {
			t.Errorf("%s was started %d times and failed %d times", c, n, told)
		}
	})

	t.Run("what wasn't running is started too, and told of when it doesn't", func(t *testing.T) {
		t.Parallel()
		a, b, c := three(t, "sv-idle")
		id := x.openSeveral(t, a, b, c)
		x.st.Run.Stop(b)
		x.st.Run.Stop(c)
		mark := x.mark()
		x.prompt(t, id, "fakeacp-steps: printf v1 > "+in(a)+"/marker.txt; printf v1 > "+in(b)+"/marker.txt; printf 'raise SystemExit(\"no table\")' > "+in(c)+"/backend/server.py")
		x.waitFor(t, "xbind's message", func() bool { return len(x.toldBy(mark, id, term.FromXbin)) == 1 })
		x.turnEnds(t, id, 2)
		x.settle(t)
		if st := x.st.Run.PrimaryState(b); st != "healthy" {
			t.Errorf("%s, which nobody asked for, is %s", b, st)
		}
		x.served(t, a, "v1")
		x.served(t, b, "v1")
		told := x.toldBy(mark, id, term.FromXbin)
		if len(told) != 1 || !strings.Contains(told[0], "but not in "+c+".") || !strings.Contains(told[0], c+" doesn't start; nothing serves it now, and a request to it gets this error.") || !strings.Contains(told[0], "no table") {
			t.Fatalf("told %q", told)
		}
		for _, tile := range []string{a, b, c} {
			n, r := x.count(mark, "build-start", tile), x.count(mark, "reload", tile)
			if tile == c && n > 1 {
				n = 1 // a start that failed is tried again after 10 s
			}
			if n != 1 || r != 1 {
				t.Errorf("%s: %d builds and %d reloads, want one each", tile, n, r)
			}
		}
	})

	// a session on one tile, and a person without one, start nothing
	t.Run("one tile's idle backend stays idle", func(t *testing.T) {
		t.Parallel()
		const tile = "apps/sv-alone"
		x.pyTile(t, tile, "v0")
		id := x.open(t, tile, "yolo")
		x.st.Run.Stop(tile)
		mark := x.mark()
		x.prompt(t, id, "fakeacp-steps: printf v1 > marker.txt")
		x.turnEnds(t, id, 1)
		x.settle(t)
		x.write(t, tile, "marker.txt", "v2")
		x.waitFor(t, "the reload of each", func() bool { return x.count(mark, "reload", tile) == 2 })
		x.settle(t)
		if n, st := x.count(mark, "build-start", tile), x.st.Run.PrimaryState(tile); n != 0 || st != "idle" {
			t.Errorf("%d builds; it is %s", n, st)
		}
		x.served(t, tile, "v2")
	})

	t.Run("a request to one tile builds all of them first", func(t *testing.T) {
		t.Parallel()
		a, b, _ := three(t, "sv-first")
		id := x.openSeveral(t, a, b)
		mark := x.mark()
		g1, g2 := x.gate(t), x.gate(t)
		tok := `$(python3 -c 'import json,os; print(json.loads(os.environ["XBIN_TILES"])["` + b + `"])')`
		x.prompt(t, id, "fakeacp-steps: printf v1 > "+in(a)+"/marker.txt; printf v1 > "+in(b)+"/marker.txt; "+g1.wait+
			` ||| curl -s -D - -H "Authorization: Bearer `+tok+`" "$XBIN_URL/api/`+b+`/"; `+g2.wait)
		x.waitHold(t, a, 1)
		x.waitHold(t, b, 1)
		g1.open(t)
		x.waitFor(t, "both builds", func() bool { return x.count(mark, "build-ok", a) == 1 && x.count(mark, "build-ok", b) == 1 })
		x.served(t, a, "v1") // while the turn runs
		g2.open(t)
		x.turnEnds(t, id, 1)
		x.settle(t)
		said := x.said(id)
		if !strings.Contains(said, "tiles="+a+","+b) || !strings.HasSuffix(strings.TrimSpace(said), "v1") {
			t.Errorf("its request was answered with %q", said)
		}
		if n := x.count(mark, "build-start", a) + x.count(mark, "build-start", b); n != 2 {
			t.Errorf("%d builds, want one of each", n)
		}
		if told := x.toldBy(mark, id, term.FromXbin); len(told) != 0 {
			t.Errorf("told %q", told)
		}
	})

	t.Run("tile_build and tile_status", func(t *testing.T) {
		t.Parallel()
		a, b, c := three(t, "sv-tool")
		id := x.openSeveral(t, a, b, c)
		mark := x.mark()
		x.hold("other", false, true, a, b, c) // the saves wait for the call
		x.write(t, a, "marker.txt", "v1")
		x.write(t, c, "marker.txt", "v1") // taken in by the watcher or not: the call waits for them
		text := x.door(t, id, "tile_build", `{}`)
		for _, want := range []string{"Built and reloaded together", "  " + a + ": generation ", "  " + c + ": generation ", "Nothing saved since their last build: " + b + ".", "2 agent sessions work on " + a} {
			if !strings.Contains(text, want) {
				t.Errorf("tile_build: no %q in %q", want, text)
			}
		}
		x.served(t, a, "v1")
		x.served(t, c, "v1")
		if n := x.count(mark, "build-start", b); n != 0 {
			t.Errorf("%s was built %d times with nothing saved in it", b, n)
		}
		x.write(t, b, "marker.txt", "v1")
		x.waitHold(t, b, 1)
		text = x.door(t, id, "tile_status", `{}`)
		for _, want := range []string{"This session's 3 tiles:", a, b, c, "1 file(s) wait"} {
			if !strings.Contains(text, want) {
				t.Errorf("tile_status: no %q in %q", want, text)
			}
		}
		text = x.door(t, id, "tile_build", `{"tile":"`+b+`"}`)
		if !strings.Contains(text, "Built and reloaded "+b+": generation") {
			t.Errorf("tile_build of one: %q", text)
		}
		// one that failed is built again with the others, also where nothing
		// was saved in it: here what it needs came meanwhile
		g := x.gate(t)
		x.write(t, c, "backend/server.py", "import os\nif not os.path.exists("+strconv.Quote(g.path)+"):\n    raise SystemExit('not yet')\n"+pyServer)
		if text = x.door(t, id, "tile_build", `{}`); !strings.Contains(text, "| tile_build: error "+c+": the new backend did not start (phase start); generation ") || !strings.Contains(text, "not yet") {
			t.Errorf("tile_build of one that doesn't start: %q", text)
		}
		g.open(t)
		if text = x.door(t, id, "tile_build", `{}`); !strings.Contains(text, "  "+c+": generation ") || !strings.Contains(text, "Nothing saved since their last build: "+a+", "+b+".") {
			t.Errorf("tile_build after one failed: %q", text)
		}
		text = x.door(t, id, "tile_logs", `{"tile":"`+b+`","filter":"started"}`)
		if !strings.Contains(text, "started v1") {
			t.Errorf("tile_logs of the second: %q", text)
		}
		if text := x.door(t, id, "tile_logs", `{"tile":"apps/sv-turn-a"}`); !strings.Contains(text, "isn't one of this session's tiles") {
			t.Errorf("tile_logs of another's: %q", text)
		}
		x.hold("other", false, false, a, b, c)
	})
}
