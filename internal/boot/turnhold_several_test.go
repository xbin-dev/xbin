package boot

import (
	"context"
	"encoding/json"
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
	"github.com/xbin-dev/xbin/internal/util"
	"github.com/xbin-dev/xbin/internal/watch"
)

// sevGate is an lrGate with assigned branches.
type sevGate struct {
	lrGate
	guarded map[string]bool
	seen    []string
	check   func(deploy func(bool)) // non-nil: the branch check
}

func (g *sevGate) Branches(tile, _ string) (bool, bool) { return g.guarded[tile], g.guarded[tile] }
func (g *sevGate) GuardBatch(c *registry.Component, dep string, _ bool, deploy func(bool)) {
	g.seen = append(g.seen, c.Path+"@"+dep)
	if g.check != nil {
		g.check(deploy)
	}
}

// sevRun is the runner of a session's several tiles: what it was asked, and
// its answers. It says a failure as the runner does, unless one is quiet: a
// build that somebody asked for before had failed and said so.
type sevRun struct {
	t      *testing.T
	hub    *events.Hub
	ch     <-chan events.Event
	asked  []string
	res    map[string]runner.BuildResult
	quiet  map[string]bool
	leads  map[string]func()
	before []string    // the events published before the tiles took over
	during func(n int) // called while the n-th group is built
}

func (r *sevRun) BeforeError(tile, dep string, do func()) func() {
	if r.leads == nil {
		r.leads = map[string]func(){}
	}
	r.leads[tile+"@"+dep] = do
	return func() { delete(r.leads, tile+"@"+dep) }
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
	res := make([]runner.BuildResult, len(cs))
	for i, c := range cs {
		var ok bool
		if c.Back != nil && c.Back() {
			res[i] = runner.BuildResult{Tile: c.C.Path, Backend: true, Held: true, Gen: 1}
			continue
		}
		if res[i], ok = r.res[c.C.Path]; !ok {
			res[i] = runner.BuildResult{OK: true, Gen: 2, Backend: true, DurationMs: 7}
		}
		if res[i].Tile = c.C.Path; c.Dep != util.MainDeployment {
			res[i].Deployment = c.Dep
		}
	}
	if r.during != nil {
		r.during(len(r.asked))
	}
	for i, c := range cs {
		r.say(c.C.Path, c.Dep, res[i])
	}
	r.before = append(r.before, published(r.t, r.ch)...)
	for i := range cs {
		each(i, res[i])
	}
}

// say publishes a failure, as the runner does.
func (r *sevRun) say(tile, dep string, res runner.BuildResult) {
	if res.OK || res.Stopped || res.Held || r.quiet[tile] {
		return
	}
	if do := r.leads[tile+"@"+dep]; do != nil {
		do()
	}
	r.hub.Publish(events.Event{Type: "build-error", Component: tile, Text: res.Error})
}

func (r *sevRun) BuildNow(_ context.Context, c *registry.Component, dep string) runner.BuildResult {
	res, ok := r.res[c.Path]
	if !ok {
		res = runner.BuildResult{OK: true, Gen: 2, Backend: true}
	}
	r.say(c.Path, dep, res)
	r.before = append(r.before, published(r.t, r.ch)...)
	return res
}

// published is lrDrain, in the order they were published.
func published(t *testing.T, ch <-chan events.Event) (out []string) {
	t.Helper()
	for {
		select {
		case e := <-ch:
			b, err := json.Marshal(e)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, string(b))
		default:
			return out
		}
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
	run := &sevRun{t: t, hub: hub, ch: ch, res: map[string]runner.BuildResult{}, quiet: map[string]bool{}}
	return &several{reg: reg, gate: gate, hub: hub, run: run}, run, gate, func() []string { return published(t, ch) }
}

// letGo is what session s1 let go of; built keeps how it went.
func letGo(built *map[string]turnhold.Built, changed ...turnhold.Changed) turnhold.LetGo {
	return turnhold.LetGo{ID: "s1", Tiles: []string{"apps/a", "apps/b", "apps/c"}, Changed: changed, Built: func(res map[string]turnhold.Built) {
		if built != nil {
			*built = res
		}
	}}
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
	var built map[string]turnhold.Built
	sv.release(letGo(&built, ch...))
	if want := []string{"saved apps/a@main(pages) apps/b@main apps/dev@dev"}; !slices.Equal(run.asked, want) {
		t.Fatalf("asked %q, want %q", run.asked, want)
	}
	if len(run.before) != 0 {
		t.Errorf("published before the tiles took over: %q", run.before)
	}
	want := []string{lrReloadEv("apps/a"), lrReloadEv("apps/b"), lrDepReloadEv("apps/dev", "dev")}
	if got := events(); !slices.Equal(got, want) {
		t.Errorf("published %q, want %q", got, want)
	}
	if !slices.Equal(gate.moved, []string{"apps/paused"}) || !slices.Equal(gate.seen, []string{"apps/guarded@main"}) {
		t.Errorf("the paused tile %q, the guarded one %q", gate.moved, gate.seen)
	}
	for tile, words := range map[string]string{"apps/a": "", "apps/b": "", "apps/dev": "", "apps/paused": "is paused", "apps/guarded": "assigned a branch", "apps/gone": "no such tile"} {
		b, ok := built[tile]
		if !ok || (b.Err == nil) != (words == "") || b.OK != (words == "") || b.Err != nil && !strings.Contains(b.Err.Error(), words) {
			t.Errorf("who waits for %s hears %+v (%v)", tile, b, ok)
		}
	}
	sv.release(letGo(nil)) // a turn that saved nothing
	if len(run.asked) != 1 || len(sv.news) != 0 {
		t.Errorf("a turn without a save built %q, kept %v", run.asked, sv.news)
	}
}

// A tile that is being changed again when its turn to be built comes keeps
// what it was let go of (Tracker.TakeBack is asked with that). Its pages don't
// reload, and nobody is told that it failed: it goes live with the saves
// since.
func TestReleaseGivesBack(t *testing.T) {
	sv, _, _, events := newSeveral(t)
	ch := changedTiles("apps/a", "apps/b")
	ch[1].Paths = []string{"main.go"}
	var asked []string
	sv.back = func(tile string, w turnhold.Withheld) bool {
		asked = append(asked, fmt.Sprintf("%s %v %v", tile, w.Paths, w.Restart))
		return tile == "apps/b"
	}
	sv.waits = func(string) bool { return true }
	var built map[string]turnhold.Built
	sv.rest = func(string) (uint64, bool, bool) { return 1, false, true } // its turn goes on
	sv.tell = func(context.Context, string, uint64, string) bool {
		t.Error("told in the middle of a turn")
		return true
	}
	sv.release(letGo(&built, ch...))
	if want := []string{"apps/a [] true", "apps/b [main.go] true"}; !slices.Equal(asked, want) {
		t.Errorf("asked %q, want %q", asked, want)
	}
	if got := events(); !slices.Equal(got, []string{lrReloadEv("apps/a")}) {
		t.Errorf("published %q", got)
	}
	if b := built["apps/b"]; !b.Held || b.Err == nil || built["apps/a"].Err != nil {
		t.Errorf("who waits hears %+v", built)
	}
	if o := sv.news["s1"].at["apps/b"]; o.kind != waiting {
		t.Errorf("noted as %+v", o)
	}
	sv.back = nil // a build now is never asked, and gives nothing back
	if res := sv.buildEach(context.Background(), ch); res["apps/b"].Held || !res["apps/b"].OK {
		t.Errorf("built now: %+v", res)
	}
}

// The pages of a tile that fails reload right before that is said, once, as
// after any save: a reload that comes later says that the tile is well. The
// others' reload after they took over.
func TestReloadComesBeforeTheFailure(t *testing.T) {
	sv, run, _, events := newSeveral(t)
	run.res["apps/b"] = runner.BuildResult{Phase: runner.PhaseBuild, Error: "oops", Gen: 1}
	fails := `{"type":"build-error","component":"apps/b","text":"oops"}`
	for name, build := range map[string]func(){
		"a turn's end": func() { sv.release(letGo(nil, changedTiles("apps/a", "apps/b")...)) },
		"a build now":  func() { sv.buildEach(context.Background(), changedTiles("apps/a", "apps/b")) },
	} {
		run.before = nil
		build()
		if want := []string{lrReloadEv("apps/b"), fails}; !slices.Equal(run.before, want) {
			t.Errorf("%s: as it failed %q, want %q", name, run.before, want)
		}
		if got := events(); !slices.Equal(got, []string{lrReloadEv("apps/a")}) {
			t.Errorf("%s: after the others took over %q", name, got)
		}
		if len(run.leads) != 0 {
			t.Errorf("%s: a later failure would still be led by this one's reload", name)
		}
	}
	// a build now of one tile, whoever's session asked for it
	one := func(tile string) {
		run.before = nil
		if _, err := buildNowFor(context.Background(), sv.reg, sv.gate, sv.hub, run, sv.failing, tile); err != nil {
			t.Fatal(err)
		}
	}
	one("apps/b")
	if want := []string{lrReloadEv("apps/b"), fails}; !slices.Equal(run.before, want) || len(run.leads) != 0 {
		t.Errorf("one tile, as it failed %q, want %q (%d leads left)", run.before, want, len(run.leads))
	}
	if got := events(); got != nil {
		t.Errorf("one tile, after it failed %q", got)
	}
	one("apps/a")
	if got := events(); run.before != nil || !slices.Equal(got, []string{lrReloadEv("apps/a")}) {
		t.Errorf("one tile that goes well: %q, then %q", run.before, got)
	}
	// it failed before, for somebody who asked for it: said again after the reload
	run.quiet["apps/b"], run.before = true, nil
	why := "it doesn't build"
	sv.failing = func(tile, dep string) string { return why }
	sv.release(letGo(nil, changedTiles("apps/b")...))
	if got, want := events(), []string{lrReloadEv("apps/b"), `{"type":"build-error","component":"apps/b","text":"it doesn't build"}`}; !slices.Equal(got, want) || run.before != nil {
		t.Errorf("a failure from before: %q, then %q, want %q", run.before, got, want)
	}
	one("apps/b")
	if got, want := events(), []string{lrReloadEv("apps/b"), `{"type":"build-error","component":"apps/b","text":"it doesn't build"}`}; !slices.Equal(got, want) || run.before != nil {
		t.Errorf("one tile's failure from before: %q, then %q, want %q", run.before, got, want)
	}
	// …or it only may not run now
	why = ""
	sv.release(letGo(nil, changedTiles("apps/b")...))
	if got := events(); !slices.Equal(got, []string{lrReloadEv("apps/b")}) {
		t.Errorf("nothing failed: %q", got)
	}
	run.res["apps/dev"] = runner.BuildResult{Error: "oops"}
	run.quiet["apps/dev"], why = true, "oops"
	sv.release(letGo(nil, changedTiles("apps/dev")...))
	if got, want := events(), []string{lrDepReloadEv("apps/dev", "dev"), `{"type":"deployments","component":"apps/dev","data":{"op":"build","deployment":"dev","phase":"error","text":"oops"}}`}; !slices.Equal(got, want) {
		t.Errorf("a deployment that isn't the primary: %q, want %q", got, want)
	}
}

// A build now of several tiles: what can't be built is said for that tile,
// the others are one change, and their pages reload after it.
func TestBuildEach(t *testing.T) {
	sv, run, _, events := newSeveral(t)
	run.res["apps/b"] = runner.BuildResult{Phase: runner.PhaseBuild, Error: "oops", Gen: 1}
	out := sv.buildEach(context.Background(), changedTiles("apps/b", "apps/paused", "apps/a", "apps/guarded", "apps/gone"))
	if want := []string{"now apps/a@main apps/b@main"}; !slices.Equal(run.asked, want) || len(run.before) != 2 {
		t.Fatalf("asked %q, want %q; published before %q", run.asked, want, run.before)
	}
	if got := events(); !slices.Equal(got, []string{lrReloadEv("apps/a")}) {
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

// Before a session's tiles are driven its own last saves are handed over, and
// nobody else's: another tile's, half saved, or that of a tile nested in one
// of them, keeps its debounce (an hour here).
func TestSettleSavesOfTheTilesAlone(t *testing.T) {
	ws := testWS(t)
	lrWriteFiles(t, ws, map[string]string{"apps/a/xbin.json": `{}`, "apps/a/in/xbin.json": `{}`, "apps/b/xbin.json": `{}`, "apps/z/xbin.json": `{}`})
	reg, err := registry.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	w, err := watch.New(ws, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	got := make(chan []string, 4)
	go func() {
		for ev := range w.C {
			got <- slices.Sorted(slices.Values(ev.Paths))
			w.Handled()
		}
	}()
	lrWriteFiles(t, ws, map[string]string{"apps/z/one.js": "1", "apps/a/x.js": "1", "apps/a/in/x.js": "1", "apps/b/x.js": "1", "notes.txt": "1"})
	st := &State{Reg: reg, watcher: w}
	st.settleSaves([]string{"apps/a", "apps/b"})
	if ps := <-got; !slices.Equal(ps, []string{"apps/a/x.js", "apps/b/x.js"}) || len(got) != 0 {
		t.Errorf("handed over %q", ps)
	}
	if busy, _ := w.Activity(); !busy {
		t.Error("the other saves are forgotten")
	}
}

// A save of a tile whose live reload is paused is told to the hold, any other
// isn't.
func TestNotePaused(t *testing.T) {
	sv, _, gate, _ := newSeveral(t)
	var got []turnhold.LetGo
	tr := &turnhold.Tracker{ReleaseAll: func(l turnhold.LetGo) { got = append(got, l) }}
	hs := []turnhold.Held{{Tile: "apps/a"}, {Tile: "apps/paused"}}
	tr.HoldAll("s1", hs, true)
	reload := map[string]*registry.Component{}
	for _, tile := range []string{"apps/a", "apps/paused"} {
		reload[tile], _ = sv.reg.Component(tile)
	}
	notePaused(tr, gate, reload)
	tr.HoldAll("s1", hs, false)
	for busy, _ := tr.Activity(); busy; busy, _ = tr.Activity() {
		time.Sleep(time.Millisecond)
	}
	if len(got) != 1 || !slices.Equal(got[0].Paused, []string{"apps/paused"}) {
		t.Errorf("let go of %+v", got)
	}
}
