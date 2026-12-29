package turnhold

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/runner"
)

// sevRig is a rig for sessions on several tiles: what was let go of and
// built, as one line each, and a gate each of the two may wait at.
type sevRig struct {
	*rig
	mu      sync.Mutex
	drove   []string    // "s1 [a b c]: a(2) b(1)", then "; waits d; paused e"
	driving func(LetGo) // non-nil: called while what was let go of is driven
	each    []string    // "a(2) b(1)"
	told    chan struct{}
	settle  chan struct{} // non-nil: Settle waits on it
	settled []string      // the tiles of each Settle
	settles chan struct{} // one for each Settle that began
	build   chan struct{} // non-nil: a build waits on it
	refuse  map[string]error
}

func newSevRig() *sevRig {
	r := &sevRig{rig: newRig(), told: make(chan struct{}, 64), settles: make(chan struct{}, 64), refuse: map[string]error{}}
	r.t.ReleaseAll = func(l LetGo) {
		s := fmt.Sprintf("%s %v:%s", l.ID, l.Tiles, lineOf(l.Changed))
		if len(l.Waits) > 0 {
			s += "; waits " + strings.Join(l.Waits, " ")
		}
		if len(l.Paused) > 0 {
			s += "; paused " + strings.Join(l.Paused, " ")
		}
		r.mu.Lock()
		r.drove = append(r.drove, s)
		driving := r.driving
		r.mu.Unlock()
		r.told <- struct{}{}
		if driving != nil {
			driving(l)
		}
	}
	r.t.Settle = func(tiles []string) {
		r.mu.Lock()
		c := r.settle
		r.settled = append(r.settled, strings.Join(tiles, " "))
		r.mu.Unlock()
		r.settles <- struct{}{}
		if c != nil {
			<-c
		}
	}
	r.t.BuildEach = func(_ context.Context, changed []Changed) map[string]Built {
		r.mu.Lock()
		r.each = append(r.each, lineOf(changed))
		c := r.build
		r.mu.Unlock()
		if c != nil {
			<-c
		}
		out := map[string]Built{}
		for _, ch := range changed {
			out[ch.Tile] = Built{BuildResult: runner.BuildResult{Tile: ch.Tile, OK: true, Gen: 2}, Err: r.refuse[ch.Tile]}
		}
		return out
	}
	return r
}

func lineOf(changed []Changed) string {
	s := ""
	for _, ch := range changed {
		s += fmt.Sprintf(" %s(%d)", ch.Tile, ch.Changed)
	}
	return s
}

// letGo waits for the next let-go and answers all so far.
func (r *sevRig) letGo(t *testing.T) []string {
	t.Helper()
	select {
	case <-r.told:
	case <-time.After(10 * time.Second):
		t.Fatal("nothing was let go of for 10 s")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.drove)
}

func held(tiles ...string) []Held {
	out := make([]Held, len(tiles))
	for i, x := range tiles {
		out[i] = Held{Tile: x, Ref: "ref-" + x}
	}
	return out
}

func (r *sevRig) save(t *testing.T, tile string, files ...string) {
	t.Helper()
	if held, _ := r.t.withhold(tile, true, later(), paths(files...)); !held {
		t.Fatalf("a save in %s was driven at once", tile)
	}
}

// All tiles are held before the prompt and let go in one step: one change of
// the tiles that were saved, in the session's order, driven once nothing is
// held any more.
func TestHoldAllLetsGoInOneStep(t *testing.T) {
	r := newSevRig()
	hs := held("apps/c", "apps/a", "apps/b")
	r.t.HoldAll("s1", hs, true)
	r.t.HoldAll("s1", hs, true) // idempotent
	if got := r.t.HeldTiles(); !slices.Equal(got, []string{"apps/a", "apps/b", "apps/c"}) {
		t.Fatalf("held %q", got)
	}
	r.save(t, "apps/a", "x.go", "y.go")
	r.save(t, "apps/c", "z.go")
	r.driving = func(LetGo) {
		if got := r.t.HeldTiles(); len(got) != 0 {
			t.Errorf("driven while %q were held", got)
		}
	}
	r.t.HoldAll("s1", hs, false)
	if got, want := r.letGo(t), []string{"s1 [apps/c apps/a apps/b]: apps/c(1) apps/a(2)"}; !slices.Equal(got, want) {
		t.Fatalf("let go of %q, want %q", got, want)
	}
	if len(r.releases("apps/a")) != 0 {
		t.Error("a tile was released by itself as well")
	}
	// what the release took in is covered, and nothing waits
	if r.t.StatusOf("apps/a").Changed != 0 {
		t.Error("saves still wait after the release")
	}
	r.t.HoldAll("s1", hs, false) // again: nothing
	// a turn that saved nothing lets go too, and says so
	r.t.HoldAll("s1", hs, true)
	r.t.HoldAll("s1", hs, false)
	if got := r.letGo(t); got[len(got)-1] != "s1 [apps/c apps/a apps/b]:" {
		t.Fatalf("a turn without a save: %q", got)
	}
}

// One tile is held as ever.
func TestHoldAllOfOne(t *testing.T) {
	r := newSevRig()
	r.t.HoldAll("s1", held("apps/a"), true)
	r.save(t, "apps/a", "x.go")
	r.t.HoldAll("s1", held("apps/a"), false)
	if len(r.releases("apps/a")) != 1 || len(r.drove) != 0 || len(r.settled) != 0 {
		t.Fatalf("released %v, as several %v, settled %q", r.releases("apps/a"), r.drove, r.settled)
	}
	if n := r.t.StatusOf("apps/a").Tiles; n != 0 {
		t.Errorf("one tile says it is one of %d", n)
	}
}

// What another session holds stays held, and is driven when that one stops.
func TestHoldAllWithAnotherSession(t *testing.T) {
	r := newSevRig()
	hs := held("apps/a", "apps/b", "apps/c")
	r.t.HoldAll("s1", hs, true)
	r.t.Hold("apps/b", "s2", "other", true)
	for _, x := range []string{"apps/a", "apps/b", "apps/c"} {
		r.save(t, x, "x.go")
	}
	r.t.HoldAll("s1", hs, false)
	if got := r.letGo(t); got[0] != "s1 [apps/a apps/b apps/c]: apps/a(1) apps/c(1); waits apps/b" {
		t.Fatalf("let go of %q", got)
	}
	if st := r.t.StatusOf("apps/b"); !st.Held || st.Changed != 1 || st.Tiles != 0 {
		t.Fatalf("the tile the other session holds: %+v", st)
	}
	r.t.Hold("apps/b", "s2", "other", false)
	if got := r.releases("apps/b"); len(got) != 1 || got[0].Changed != 1 {
		t.Fatalf("released with the other session: %+v", got)
	}
}

// Two sessions on several tiles that share one: it goes with the last.
func TestHoldAllTwoSessions(t *testing.T) {
	r := newSevRig()
	one, two := held("apps/a", "apps/b"), held("apps/b", "apps/c", "apps/d")
	r.t.HoldAll("s1", one, true)
	r.t.HoldAll("s2", two, true)
	for _, x := range []string{"apps/a", "apps/b", "apps/c"} {
		r.save(t, x, "x.go")
	}
	if n := r.t.StatusOf("apps/b").Tiles; n != 3 {
		t.Errorf("the shared tile says %d tiles, want the most, 3", n)
	}
	r.t.HoldAll("s1", one, false)
	r.letGo(t)
	r.t.HoldAll("s2", two, false)
	if got, want := r.letGo(t), []string{"s1 [apps/a apps/b]: apps/a(1); waits apps/b", "s2 [apps/b apps/c apps/d]: apps/b(1) apps/c(1)"}; !slices.Equal(got, want) {
		t.Fatalf("let go of %q, want %q", got, want)
	}
}

// A save the watcher still has when the turn ends reaches the hold before
// anything is let go of: it is part of the change.
func TestHoldAllWaitsForLateSaves(t *testing.T) {
	r := newSevRig()
	r.settle = make(chan struct{})
	hs := held("apps/a", "apps/b")
	r.t.HoldAll("s1", hs, true)
	r.save(t, "apps/a", "x.go")
	r.t.HoldAll("s1", hs, false) // doesn't keep its caller
	select {
	case <-r.settles:
	case <-time.After(10 * time.Second):
		t.Fatal("nobody waits for the late saves")
	}
	r.save(t, "apps/b", "late.go")
	close(r.settle)
	if got := r.letGo(t); got[0] != "s1 [apps/a apps/b]: apps/a(1) apps/b(1)" {
		t.Fatalf("let go of %q", got)
	}
}

// A new turn that begins before the last one's tiles are let go of holds
// them on: they go once, with that turn's end.
func TestHoldAllANewTurnOvertakesTheLetGo(t *testing.T) {
	r := newSevRig()
	hs := held("apps/a", "apps/b")
	first := make(chan struct{})
	r.settle = first
	r.t.HoldAll("s1", hs, true)
	r.save(t, "apps/a", "x.go")
	r.t.HoldAll("s1", hs, false)
	r.t.HoldAll("s1", hs, true) // the next prompt
	r.mu.Lock()
	r.settle = nil
	r.mu.Unlock()
	r.save(t, "apps/b", "y.go")
	close(first) // the first let-go goes on, too late
	for busy, _ := r.t.Activity(); busy; busy, _ = r.t.Activity() {
		time.Sleep(time.Millisecond)
	}
	if st := r.t.StatusOf("apps/a"); !st.Held || st.Changed != 1 {
		t.Fatalf("the turn that runs holds nothing: %+v", st)
	}
	r.t.HoldAll("s1", hs, false)
	if got := r.letGo(t); len(got) != 1 || got[0] != "s1 [apps/a apps/b]: apps/a(1) apps/b(1)" {
		t.Fatalf("let go of %q", got)
	}
	for busy, _ := r.t.Activity(); busy; busy, _ = r.t.Activity() {
		time.Sleep(time.Millisecond)
	}
	if len(r.told) != 0 {
		t.Fatal("let go twice")
	}
}

// The event and the status say how many tiles the session has.
func TestHoldEventSaysTiles(t *testing.T) {
	r := newSevRig()
	got := make(chan string, 16)
	r.t.Delay = time.Millisecond
	r.t.Publish = func(e events.Event) {
		if e.Component == "apps/b" {
			b, _ := json.Marshal(e.Data)
			got <- string(b)
		}
	}
	next := func() string {
		select {
		case s := <-got:
			return s
		case <-time.After(10 * time.Second):
			t.Fatal("no event for 10 s")
		}
		return ""
	}
	r.t.HoldAll("s1", held("apps/a", "apps/b", "apps/c"), true)
	if s := next(); s != `{"held":true,"changed":0,"sessions":1,"tiles":3}` {
		t.Errorf("held: %s", s)
	}
	r.t.HoldAll("s1", held("apps/a", "apps/b", "apps/c"), false)
	if s := next(); s != `{"held":false,"changed":0,"sessions":0}` {
		t.Errorf("let go: %s", s)
	}
	r.t.Hold("apps/b", "s2", "r", true)
	if s := next(); s != `{"held":true,"changed":0,"sessions":1}` {
		t.Errorf("one tile: %s", s)
	}
}

// Build all: one build of what is named, the saves cleared; one refused
// gives its saves back; the tiles stay held.
func TestBuildAll(t *testing.T) {
	r := newSevRig()
	hs := held("apps/a", "apps/b", "apps/c")
	r.t.HoldAll("s1", hs, true)
	r.save(t, "apps/a", "x.go")
	r.save(t, "apps/c", "y.go", "z.go")
	if got := r.t.Waits([]string{"apps/a", "apps/b", "apps/c"}); !slices.Equal(got, []string{"apps/a", "apps/c"}) || !slices.Equal(r.settled, []string{"apps/a apps/b apps/c"}) {
		t.Fatalf("waiting: %q, settled %q", got, r.settled)
	}
	r.refuse["apps/c"] = errors.New("paused")
	res, err := r.t.BuildAll(context.Background(), []string{"apps/a", "apps/c"})
	if err != nil || !res["apps/a"].OK || res["apps/c"].Err == nil || !slices.Equal(r.each, []string{" apps/a(1) apps/c(2)"}) {
		t.Fatalf("built %+v (%v): %q", res, err, r.each)
	}
	if a, c := r.t.StatusOf("apps/a"), r.t.StatusOf("apps/c"); a.Changed != 0 || !a.Held || c.Changed != 2 {
		t.Errorf("after it: %+v, %+v", a, c)
	}
}

// waitCtx says when its caller begins to wait.
type waitCtx struct {
	context.Context
	waits chan struct{}
}

func (c waitCtx) Done() <-chan struct{} {
	c.waits <- struct{}{}
	return c.Context.Done()
}

// Whoever wants a build of tiles that are being built waits for it: the same
// tiles with nothing saved since join it, anything else is another build.
func TestBuildAllJoins(t *testing.T) {
	r := newSevRig()
	tiles := []string{"apps/a", "apps/b"}
	r.t.HoldAll("s1", held(tiles...), true)
	r.save(t, "apps/a", "x.go")
	r.save(t, "apps/b", "x.go")
	r.build = make(chan struct{})
	gate := r.build
	type out struct {
		res map[string]Built
		err error
	}
	ask := func(tiles ...string) chan out {
		c, in := make(chan out, 1), waitCtx{context.Background(), make(chan struct{}, 8)}
		go func() {
			res, err := r.t.BuildAll(in, tiles)
			c <- out{res, err}
		}()
		<-in.waits
		return c
	}
	first := ask(tiles...)
	builds := func(n int) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
			r.mu.Lock()
			got := len(r.each)
			r.mu.Unlock()
			if got == n {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%d builds, want %d", got, n)
			}
		}
	}
	builds(1)
	if !r.t.StatusOf("apps/b").Building {
		t.Error("a tile of the build doesn't say it builds")
	}
	joined := ask(tiles...)
	single, in := make(chan runner.BuildResult, 1), waitCtx{context.Background(), make(chan struct{}, 8)}
	go func() { res, _ := r.t.BuildNow(in, "apps/b"); single <- res }()
	<-in.waits
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.t.BuildAll(ctx, tiles); !errors.Is(err, context.Canceled) {
		t.Errorf("a caller that gave up: %v", err)
	}
	r.mu.Lock()
	r.build = nil
	r.mu.Unlock()
	close(gate)
	if a, b, c := <-first, <-joined, <-single; !a.res["apps/a"].OK || !reflect.DeepEqual(a.res, b.res) || !c.OK || c.Tile != "apps/b" {
		t.Fatalf("answers %+v, %+v, %+v", a, b, c)
	}
	builds(1)
	if r.builds.Load() != 0 {
		t.Error("a build now of one of them built again")
	}
	// of other tiles, or with a save since: a build of its own
	r.save(t, "apps/a", "y.go")
	if o := <-ask("apps/a"); !o.res["apps/a"].OK {
		t.Fatalf("%+v", o)
	}
	builds(2)
}

// Tiles let go of while one of them is being built: its later saves go with
// the others, not by themselves.
func TestLetGoWhileOneIsBuilt(t *testing.T) {
	r := newSevRig()
	hs := held("apps/a", "apps/b")
	r.t.HoldAll("s1", hs, true)
	gate := make(chan struct{})
	r.rig.mu.Lock()
	r.gate = gate
	r.rig.mu.Unlock()
	r.save(t, "apps/a", "x.go")
	one := make(chan struct{})
	go func() { _, _ = r.t.BuildNow(context.Background(), "apps/a"); close(one) }()
	for !r.t.StatusOf("apps/a").Building {
		time.Sleep(time.Millisecond)
	}
	r.save(t, "apps/a", "y.go")
	r.save(t, "apps/b", "y.go")
	r.t.HoldAll("s1", hs, false)
	if got := r.letGo(t); got[0] != "s1 [apps/a apps/b]: apps/a(1) apps/b(1)" {
		t.Fatalf("let go of %q", got)
	}
	drove := func() time.Time {
		r.t.mu.Lock()
		defer r.t.mu.Unlock()
		return r.t.drove["apps/a"].at
	}
	at := drove()
	close(gate)
	<-one
	if len(r.releases("apps/a")) != 0 {
		t.Error("its saves were driven a second time")
	}
	if drove().Before(at) {
		t.Error("the build that ended moved back what the release took in")
	}
}

// Whose request is built for first: a token of the session, for its tile, to
// any of its tiles.
func TestChangedOf(t *testing.T) {
	r := newSevRig()
	r.t.HoldAll("s1", held("apps/a", "apps/b", "apps/c"), true)
	r.t.Hold("apps/a", "s2", "other", true)
	if got := r.t.ChangedOf("apps/a", "ref-apps/a", "apps/b"); got != nil {
		t.Fatalf("nothing waits: %q", got)
	}
	r.save(t, "apps/a", "x.go")
	r.save(t, "apps/c", "x.go")
	for _, c := range []struct {
		own, ref, tile string
		want           []string
	}{
		{"apps/a", "ref-apps/a", "apps/b", []string{"apps/a", "apps/c"}},
		{"apps/b", "ref-apps/b", "apps/b", []string{"apps/a", "apps/c"}},
		{"apps/a", "ref-apps/b", "apps/b", nil}, // another tile's token
		{"apps/a", "ref-apps/a", "apps/x", nil}, // not a tile of the session
		{"apps/a", "other", "apps/c", nil},      // a session on that tile alone
		{"apps/a", "", "apps/a", nil},           // no token
	} {
		if got := r.t.ChangedOf(c.own, c.ref, c.tile); !slices.Equal(got, c.want) {
			t.Errorf("own %s ref %q → %s: %q, want %q", c.own, c.ref, c.tile, got, c.want)
		}
	}
	r.on.Store(false)
	if got := r.t.ChangedOf("apps/a", "ref-apps/a", "apps/b"); got != nil {
		t.Errorf("with the setting off: %q", got)
	}
}

// ask asks for a build of tiles and returns once it waits for one.
func (r *sevRig) ask(t *testing.T, tiles ...string) <-chan map[string]Built {
	t.Helper()
	c, in := make(chan map[string]Built, 1), waitCtx{context.Background(), make(chan struct{}, 8)}
	go func() {
		res, err := r.t.BuildAll(in, tiles)
		if err != nil {
			t.Error(err)
		}
		c <- res
	}()
	select {
	case <-in.waits:
	case <-time.After(10 * time.Second):
		t.Fatal("it waits for no build")
	}
	return c
}

// A turn stops at a question, and goes on while what it let go of is still
// built. Whoever wants that built waits for it and has its answer, a failure
// too; what was saved since is a build of its own, after it, and what that
// build did well is left alone.
func TestBuildOfWhatWasLetGo(t *testing.T) {
	r := newSevRig()
	tiles := []string{"apps/a", "apps/b", "apps/c", "apps/d"}
	gate, built := make(chan struct{}), map[string]Built{
		"apps/a": {BuildResult: runner.BuildResult{Tile: "apps/a", OK: true, Gen: 5}},
		"apps/b": {BuildResult: runner.BuildResult{Tile: "apps/b", Error: "no table"}},
		"apps/d": {BuildResult: runner.BuildResult{Tile: "apps/d", OK: true, Gen: 5}},
	}
	r.driving = func(l LetGo) { <-gate; l.Built(built) }
	r.t.HoldAll("s1", held(tiles...), true)
	for _, x := range []string{"apps/a", "apps/b", "apps/d"} {
		r.save(t, x, "x.go")
	}
	r.t.HoldAll("s1", held(tiles...), false)
	r.letGo(t)
	r.t.HoldAll("s1", held(tiles...), true) // the answer came
	gone := []string{"apps/a", "apps/b", "apps/d"}
	if got := r.t.Waits(tiles); !slices.Equal(got, gone) {
		t.Fatalf("while they are built %q wait", got)
	}
	if got := r.t.ChangedOf("apps/c", "ref-apps/c", "apps/a"); !slices.Equal(got, gone) {
		t.Fatalf("a request of the session's waits for %q", got)
	}
	if st := r.t.StatusOf("apps/a"); st.Building || st.Changed != 0 {
		t.Errorf("no build now runs and nothing waits, but it says %+v", st)
	}
	same := r.ask(t, gone...)
	r.save(t, "apps/a", "y.go")
	r.save(t, "apps/c", "y.go")
	more := r.ask(t, tiles...)
	close(gate)
	if got := <-same; !reflect.DeepEqual(got, built) {
		t.Errorf("answered %+v", got)
	}
	got := <-more
	if a, b, c, d := got["apps/a"], got["apps/b"], got["apps/c"], got["apps/d"]; a.Gen != 2 || !b.OK || b.Gen != 2 || !c.OK || d.Gen != 5 {
		t.Errorf("answered %+v", got)
	}
	if !slices.Equal(r.each, []string{" apps/a(1) apps/b(0) apps/c(1)"}) {
		t.Errorf("built %q: what failed and what was saved since, once", r.each)
	}
	if got := r.t.Waits(tiles); got != nil {
		t.Errorf("after it %q wait", got)
	}
}

// The same tiles, one of them saved again since: that one is built again.
func TestBuildOfWhatWasLetGoAndSavedSince(t *testing.T) {
	r := newSevRig()
	tiles, gate := []string{"apps/a", "apps/b"}, make(chan struct{})
	ok := Built{BuildResult: runner.BuildResult{OK: true, Gen: 5}}
	r.driving = func(l LetGo) { <-gate; l.Built(map[string]Built{"apps/a": ok, "apps/b": ok}) }
	r.t.HoldAll("s1", held(tiles...), true)
	r.save(t, "apps/a", "x.go")
	r.save(t, "apps/b", "x.go")
	r.t.HoldAll("s1", held(tiles...), false)
	r.letGo(t)
	r.t.HoldAll("s1", held(tiles...), true)
	r.save(t, "apps/b", "y.go")
	c := r.ask(t, tiles...)
	close(gate)
	if got := <-c; got["apps/a"].Gen != 5 || got["apps/b"].Gen != 2 || !slices.Equal(r.each, []string{" apps/b(1)"}) {
		t.Errorf("answered %+v, built %q", got, r.each)
	}
}

// What was let go of goes back to the hold while it waits to be built, if its
// tile is held again and was saved since, also a moment ago; then it goes
// live with those saves, as one change.
func TestTakeBack(t *testing.T) {
	r := newSevRig()
	w := Withheld{Paths: []string{"x.go", "y.go"}, Changed: 5, Restart: true, Saved: later()}
	if r.t.TakeBack("apps/a", w) || len(r.settled) != 0 {
		t.Error("given back though nobody holds it")
	}
	hs := held("apps/a", "apps/b")
	r.t.HoldAll("s1", hs, true)
	if r.t.TakeBack("apps/a", w) || r.t.StatusOf("apps/a").Changed != 0 {
		t.Error("given back though nothing was saved since")
	}
	r.t.Settle = func(tiles []string) { // the watcher still has it
		if !slices.Equal(tiles, []string{"apps/a"}) {
			t.Errorf("settled %q", tiles)
		}
		if held, _ := r.t.withhold("apps/a", false, later(), paths("y.go", "z.go")); !held {
			t.Error("a save wasn't held")
		}
	}
	if !r.t.TakeBack("apps/a", w) {
		t.Fatal("not given back though it is held and was saved since")
	}
	if got := r.t.StatusOf("apps/a"); got.Changed != 6 || !slices.Equal(got.Paths, []string{"x.go", "y.go", "z.go"}) {
		t.Errorf("what waits now: %+v", got)
	}
	r.t.Settle = nil
	var drove Changed
	r.driving = func(l LetGo) { drove = l.Changed[0] }
	r.t.HoldAll("s1", hs, false)
	r.letGo(t)
	r.t.HoldAll("s1", hs, false)
	if drove.Tile != "apps/a" || drove.Changed != 6 || !drove.Restart {
		t.Errorf("it went live as %+v", drove)
	}
	// the setting turned off: nothing is held
	r.t.HoldAll("s1", hs, true)
	r.save(t, "apps/a", "x.go")
	r.t.Enabled = func() bool { return false }
	if r.t.TakeBack("apps/a", w) {
		t.Error("given back though nothing is held any more")
	}
}

// Who asked for a build of it meanwhile gets one.
func TestBuildOfWhatWasGivenBack(t *testing.T) {
	r := newSevRig()
	tiles, gate := []string{"apps/a", "apps/b"}, make(chan struct{})
	r.driving = func(l LetGo) {
		<-gate
		l.Built(map[string]Built{"apps/a": {BuildResult: runner.BuildResult{OK: true, Gen: 5}},
			"apps/b": {BuildResult: runner.BuildResult{Held: true}, Err: errors.New("it is held")}})
	}
	r.t.HoldAll("s1", held(tiles...), true)
	r.save(t, "apps/a", "x.go")
	r.save(t, "apps/b", "x.go")
	r.t.HoldAll("s1", held(tiles...), false)
	r.letGo(t)
	r.t.HoldAll("s1", held(tiles...), true)
	c := r.ask(t, tiles...)
	close(gate)
	if got := <-c; got["apps/a"].Gen != 5 || got["apps/b"].Gen != 2 || got["apps/b"].Err != nil || !slices.Equal(r.each, []string{" apps/b(0)"}) {
		t.Errorf("answered %+v, built %q", got, r.each)
	}
}

// A later let-go of the same tiles is the build one waits for then; and one
// whose driver says nothing of a tile has built nothing of it.
func TestLetGoOvertakesALetGo(t *testing.T) {
	r := newSevRig()
	tiles := []string{"apps/a", "apps/b"}
	gates := []chan struct{}{make(chan struct{}), make(chan struct{})}
	n := 0
	r.driving = func(LetGo) { // the second one says nothing
		r.mu.Lock()
		n++
		g := gates[n-1]
		r.mu.Unlock()
		<-g
	}
	for range gates {
		r.t.HoldAll("s1", held(tiles...), true)
		r.save(t, "apps/a", "x.go")
		r.t.HoldAll("s1", held(tiles...), false)
		r.letGo(t)
	}
	c := r.ask(t, "apps/a")
	close(gates[0]) // the first ends: a is still being built
	for {
		r.t.mu.Lock()
		inflight := r.t.inflight
		r.t.mu.Unlock()
		if inflight == 1 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if got := r.t.Waits(tiles); !slices.Equal(got, []string{"apps/a"}) {
		t.Errorf("the second let-go's build is forgotten: %q wait", got)
	}
	close(gates[1])
	if got := <-c; !errors.Is(got["apps/a"].Err, errNoBuild) {
		t.Errorf("answered %+v", got)
	}
}

// Saves of a tile whose live reload is paused reach nothing and hold nothing;
// the session hears of them when it lets go, once.
func TestLetGoSaysWhatWasPaused(t *testing.T) {
	r := newSevRig()
	hs := held("apps/a", "apps/b")
	r.t.Passed([]string{"apps/a"}) // nobody holds it
	r.t.HoldAll("s1", hs, true)
	r.t.Passed([]string{"apps/b", "apps/x"})
	r.t.HoldAll("s1", hs, false)
	if got := r.letGo(t); got[0] != "s1 [apps/a apps/b]:; paused apps/b" {
		t.Fatalf("let go of %q", got)
	}
	r.t.HoldAll("s1", hs, true)
	r.t.HoldAll("s1", hs, false)
	if got := r.letGo(t); got[1] != "s1 [apps/a apps/b]:" {
		t.Fatalf("the next turn let go of %q", got)
	}
}
