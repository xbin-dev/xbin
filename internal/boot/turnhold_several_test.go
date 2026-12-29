package boot

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/internal/turnhold"
)

// sevGate is an lrGate with assigned branches.
type sevGate struct {
	lrGate
	guarded map[string]bool
	seen    []string
}

func (g *sevGate) Branches(tile, _ string) (bool, bool) { return g.guarded[tile], g.guarded[tile] }
func (g *sevGate) GuardBatch(c *registry.Component, dep string, _ bool, _ func(bool)) {
	g.seen = append(g.seen, c.Path+"@"+dep)
}

// sevRun is the runner of a session's several tiles: what it was asked, and
// its answers.
type sevRun struct {
	t      *testing.T
	ch     <-chan events.Event
	asked  []string
	res    map[string]runner.BuildResult
	before []string // the events published before the tiles took over
	during func()
}

func (r *sevRun) ChangedSaved(*registry.Component, string, time.Time) {
	r.t.Error("a tile of several was driven by itself")
}

func (r *sevRun) Together(_ context.Context, cs []runner.Change, now bool, each func(int, runner.BuildResult)) {
	line := "saved"
	if now {
		line = "now"
	}
	for _, c := range cs {
		line += " " + c.C.Path + "@" + c.Dep
		if !c.Rebuild {
			line += "(pages)"
		}
	}
	r.asked = append(r.asked, line)
	if r.during != nil {
		r.during()
	}
	r.before = append(r.before, lrDrain(r.t, r.ch)...)
	for i, c := range cs {
		res, ok := r.res[c.C.Path]
		if !ok {
			res = runner.BuildResult{OK: true, Gen: 2, Backend: true, DurationMs: 7}
		}
		res.Tile = c.C.Path
		each(i, res)
	}
}

func newSeveral(t *testing.T) (*several, *sevRun, *sevGate, func() []string) {
	t.Helper()
	ws := testWS(t)
	files := map[string]string{}
	for _, n := range []string{"a", "b", "c", "paused", "guarded", "dev"} {
		files["apps/"+n+"/xbin.json"] = `{"runtime":"go"}`
	}
	lrWriteFiles(t, ws, files)
	reg, err := registry.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	gate := &sevGate{lrGate: lrGate{lr: map[string]string{"apps/paused": "", "apps/dev": "dev"}}, guarded: map[string]bool{"apps/guarded": true}}
	hub := events.NewHub()
	ch, cancel := hub.Subscribe(nil)
	t.Cleanup(cancel)
	run := &sevRun{t: t, ch: ch, res: map[string]runner.BuildResult{}}
	return &several{reg: reg, gate: gate, hub: hub, run: run}, run, gate, func() []string { return lrDrain(t, ch) }
}

func changedTiles(tiles ...string) []turnhold.Changed {
	out := make([]turnhold.Changed, len(tiles))
	for i, x := range tiles {
		out[i] = turnhold.Changed{Tile: x, Withheld: turnhold.Withheld{Changed: 1, Restart: true, Saved: time.Now()}}
	}
	return out
}

// What a session on several tiles lets go of is one change of all that
// nothing keeps; their pages reload after they took over. A paused tile gets
// its notice, one with an assigned branch its check, as after any save.
func TestReleaseSeveral(t *testing.T) {
	sv, run, gate, events := newSeveral(t)
	ch := changedTiles("apps/b", "apps/paused", "apps/a", "apps/guarded", "apps/dev", "apps/gone")
	ch[2].Restart = false // apps/a: its native entry alone
	sv.release("s1", nil, ch)
	if want := []string{"saved apps/a@main(pages) apps/b@main apps/dev@dev"}; !slices.Equal(run.asked, want) {
		t.Fatalf("asked %q, want %q", run.asked, want)
	}
	if len(run.before) != 0 {
		t.Errorf("published before the tiles took over: %q", run.before)
	}
	want := []string{lrReloadEv("apps/a"), lrReloadEv("apps/b"), lrDepReloadEv("apps/dev", "dev")}
	slices.Sort(want)
	if got := events(); !slices.Equal(got, want) {
		t.Errorf("published %q, want %q", got, want)
	}
	if !slices.Equal(gate.moved, []string{"apps/paused"}) || !slices.Equal(gate.seen, []string{"apps/guarded@main"}) {
		t.Errorf("the paused tile %q, the guarded one %q", gate.moved, gate.seen)
	}
	sv.release("s1", nil, nil) // a turn that saved nothing
	if len(run.asked) != 1 {
		t.Errorf("a turn without a save built: %q", run.asked)
	}
}

// Who is told of what failed: an agent at rest, of what still fails, once.
func TestReleaseSeveralTellsTheAgent(t *testing.T) {
	sv, run, _, _ := newSeveral(t)
	bad := runner.BuildResult{Phase: runner.PhaseBuild, Error: "main.go:3:1: syntax error", Gen: 4}
	run.res["apps/b"] = bad
	rests, inTurn := true, false
	broken := map[string]bool{"apps/b": true, "apps/c": true}
	var told []string
	sv.rest = func(string) (uint64, bool, bool) { return 11, rests, inTurn }
	sv.failing = func(tile, dep string) bool { return broken[tile] && dep == "main" }
	sv.tell = func(_ context.Context, id string, mark uint64, text string) bool {
		told = append(told, fmt.Sprintf("%s %d %s", id, mark, text))
		return true
	}
	tiles := []string{"apps/a", "apps/b", "apps/c"}
	take := func() []string { out := told; told = nil; return out }

	sv.release("s1", tiles, changedTiles("apps/a", "apps/b"))
	got := take()
	if len(got) != 1 || !strings.HasPrefix(got[0], "s1 11 Your turn ended and what you changed in this session's tiles went live, except in apps/b.\n") ||
		!strings.Contains(got[0], "\napps/b doesn't build; its version from before serves on, beside the new versions of the others.\nmain.go:3:1: syntax error\n") {
		t.Fatalf("told %q", got)
	}
	// the next turn mends nothing and saves nothing: told once
	sv.release("s1", tiles, nil)
	if got := take(); got != nil {
		t.Fatalf("told again %q", got)
	}
	// it asks its person something while a tile fails: told at the turn's end…
	rests, inTurn = false, true
	sv.release("s1", tiles, changedTiles("apps/b"))
	if got := take(); got != nil {
		t.Fatalf("an agent that waits for its person was told %q", got)
	}
	rests, inTurn = true, false
	sv.release("s1", tiles, changedTiles("apps/a"))
	if got := take(); len(got) != 1 || !strings.Contains(got[0], "apps/b doesn't build") {
		t.Fatalf("after its turn it was told %q", got)
	}
	// …unless it was mended meanwhile, by it or by somebody else
	rests, inTurn = false, true
	sv.release("s1", tiles, changedTiles("apps/b"))
	broken["apps/b"] = false
	rests, inTurn = true, false
	sv.release("s1", tiles, nil)
	if got := take(); got != nil {
		t.Fatalf("told of a tile that runs: %q", got)
	}
	// a turn its person stopped, or that broke off: nobody is told, then or later
	broken["apps/b"], rests = true, false
	sv.release("s1", tiles, changedTiles("apps/b"))
	rests = true
	sv.release("s1", tiles, nil)
	if got := take(); got != nil {
		t.Fatalf("told after a turn that was stopped: %q", got)
	}
	if len(sv.owed) != 0 {
		t.Errorf("kept %v", sv.owed)
	}
	// a tile that was disabled meanwhile is no fault of its code
	bad.Stopped = true
	run.res["apps/b"] = bad
	sv.release("s1", tiles, changedTiles("apps/b"))
	if got := take(); got != nil {
		t.Fatalf("told of a tile that was stopped: %q", got)
	}
	// somebody writes while the tiles are built: told once that turn ended…
	bad.Stopped = false
	run.res["apps/b"] = bad
	mark, wrote := uint64(20), false
	sv.rest = func(string) (uint64, bool, bool) { return mark, rests, inTurn }
	tell := sv.tell
	sv.tell = func(ctx context.Context, id string, m uint64, text string) bool {
		if wrote { // since the session was asked
			wrote, mark, rests, inTurn = false, mark+1, false, true
		}
		return m == mark && tell(ctx, id, m, text)
	}
	wrote = true
	sv.release("s1", tiles, changedTiles("apps/b"))
	if got := take(); got != nil {
		t.Fatalf("told %q in somebody's turn", got)
	}
	rests, inTurn = true, false
	sv.release("s1", tiles, nil)
	if got := take(); len(got) != 1 || !strings.HasPrefix(got[0], "s1 21 ") {
		t.Fatalf("after the turn somebody began it was told %q", got)
	}
	// …at once where that has ended by then…
	sv.tell = func(ctx context.Context, id string, m uint64, text string) bool {
		if wrote {
			wrote, mark = false, mark+1
		}
		return m == mark && tell(ctx, id, m, text)
	}
	wrote = true
	sv.release("s1", tiles, changedTiles("apps/b"))
	if got := take(); len(got) != 1 || !strings.HasPrefix(got[0], "s1 22 ") {
		t.Fatalf("told %q", got)
	}
	// …and one that isn't told any more, nobody having written, is not
	sv.tell = func(context.Context, string, uint64, string) bool { return false }
	sv.release("s1", tiles, changedTiles("apps/b"))
	if len(sv.owed) != 0 {
		t.Errorf("kept %v", sv.owed)
	}
	sv.tell = tell
	// when it rests is asked before anything is built: who writes meanwhile is heard
	bad.Stopped = false
	run.res["apps/b"] = bad
	asked := false
	sv.rest = func(string) (uint64, bool, bool) { asked = true; return 12, true, false }
	run.during = func() {
		if !asked {
			t.Error("built before the session was looked at")
		}
	}
	sv.release("s1", tiles, changedTiles("apps/b"))
	if got := take(); len(got) != 1 || !strings.HasPrefix(got[0], "s1 12 ") {
		t.Errorf("told %q", got)
	}
}

func TestFailedWords(t *testing.T) {
	s := failedWords([]string{"apps/a", "apps/b", "apps/c"}, []runner.BuildResult{
		{Tile: "apps/a", Phase: runner.PhaseStart, Error: "backend did not become healthy", Log: []string{"boom"}},
		{Tile: "apps/b", Phase: runner.PhaseBuild, Error: strings.Repeat("x.go:1: é\n", 4000), Gen: 3},
	})
	for _, want := range []string{"except in apps/a and apps/b.\n", "\napps/a doesn't start; nothing serves it now, and a request to it gets this error.\nbackend did not become healthy\nIts log:\nboom\n", "\napps/b doesn't build; its version from before serves on", "\n[cut]\n", "tile_build"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in\n%s", want, s)
		}
	}
	if len(s) > 14000 {
		t.Errorf("%d bytes", len(s))
	}
}

// A build now of several tiles: what can't be built is said for that tile,
// the others are one change, and their pages reload after it.
func TestBuildEach(t *testing.T) {
	sv, run, _, events := newSeveral(t)
	run.res["apps/b"] = runner.BuildResult{Phase: runner.PhaseBuild, Error: "oops", Gen: 1}
	out := sv.buildEach(context.Background(), changedTiles("apps/b", "apps/paused", "apps/a", "apps/guarded", "apps/gone"))
	if want := []string{"now apps/a@main apps/b@main"}; !slices.Equal(run.asked, want) || len(run.before) != 0 {
		t.Fatalf("asked %q, want %q; published before %q", run.asked, want, run.before)
	}
	if got := events(); !slices.Equal(got, []string{lrReloadEv("apps/a"), lrReloadEv("apps/b")}) {
		t.Errorf("published %q", got)
	}
	if a, b := out["apps/a"], out["apps/b"]; a.Err != nil || !a.OK || b.Err != nil || b.OK || b.Error != "oops" {
		t.Errorf("answers %+v, %+v", a, b)
	}
	for tile, words := range map[string]string{"apps/paused": "is paused", "apps/guarded": "assigned a branch", "apps/gone": "no such tile"} {
		if e := out[tile].Err; e == nil || !strings.Contains(e.Error(), words) {
			t.Errorf("%s: %v, want %q", tile, e, words)
		}
	}
}

// A request with a token of the session to any of its tiles builds all that
// changed first; anybody else's request builds nothing.
func TestBuildSeveralFirst(t *testing.T) {
	sv, run, gate, _ := newSeveral(t)
	tr := &turnhold.Tracker{BuildEach: sv.buildEach}
	hook := buildFirstHook(tr, gate)
	tr.HoldAll("s1", []turnhold.Held{{Tile: "apps/a", Ref: "ra"}, {Tile: "apps/b", Ref: "rb"}, {Tile: "apps/c", Ref: "rc"}}, true)
	save := func(tiles ...string) {
		for _, x := range tiles {
			tr.Withhold(x, true, time.Now().Add(time.Hour), func() []string { return []string{"main.go"} })
		}
	}
	as := func(tile, ref string) auth.Principal {
		return auth.Principal{Via: "terminal", Component: tile, TermRef: ref}
	}
	save("apps/a", "apps/c")
	if h := hook(context.Background(), as("apps/a", "other"), "apps/b", "main"); h != nil || len(run.asked) != 0 {
		t.Fatalf("another session's token built %q: %v", run.asked, h)
	}
	if h := hook(context.Background(), as("apps/a", "ra"), "apps/dev", "dev"); h != nil || len(run.asked) != 0 {
		t.Fatalf("a request to a tile that isn't the session's built %q: %v", run.asked, h)
	}
	h := hook(context.Background(), as("apps/a", "ra"), "apps/b", "main") // b itself didn't change
	if got := h.Get("X-XBin-Build"); got != "ok; ms=7; tiles=apps/a,apps/c" || !slices.Equal(run.asked, []string{"now apps/a@main apps/c@main"}) {
		t.Fatalf("built %q: %q", run.asked, got)
	}
	if h := hook(context.Background(), as("apps/a", "ra"), "apps/b", "main"); h != nil {
		t.Fatalf("nothing waits any more: %v", h)
	}
	run.res["apps/c"] = runner.BuildResult{Phase: runner.PhaseBuild, Error: "c.go:1:\n oops", DurationMs: 9}
	save("apps/b", "apps/c")
	h = hook(context.Background(), as("apps/c", "rc"), "apps/c", "main")
	if a, b := h.Get("X-XBin-Build"), h.Get("X-XBin-Build-Error"); a != "failed; phase=build; ms=9; tiles=apps/b,apps/c; failed=apps/c" || b != "apps/c: c.go:1: oops" {
		t.Fatalf("%q, %q", a, b)
	}
}

func TestBuildAllHeadersBounded(t *testing.T) {
	var tiles []string
	res := map[string]turnhold.Built{}
	for i := range 50 {
		x := fmt.Sprintf("apps/%s%d", strings.Repeat("n", 40), i)
		tiles = append(tiles, x)
		res[x] = turnhold.Built{BuildResult: runner.BuildResult{Phase: runner.PhaseStart, Error: strings.Repeat("e", 2000)}}
	}
	h := buildAllHeaders(tiles, res)
	if a, b := h.Get(headerBuild), h.Get(headerBuildError); len(a) > 4096 || !strings.Contains(a, ",+30;") || len(b) > 1500 {
		t.Errorf("%d and %d bytes: %s", len(a), len(b), a)
	}
	for x := range res {
		res[x] = turnhold.Built{Err: errors.New("paused")}
	}
	if h := buildAllHeaders(tiles, res); h != nil {
		t.Errorf("nothing was built: %v", h)
	}
}
