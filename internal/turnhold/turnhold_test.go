package turnhold

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/runner"
)

// rig is a tracker whose hooks record what they were asked.
type rig struct {
	t        *Tracker
	mu       sync.Mutex
	released map[string][]Withheld
	built    map[string][]Withheld
	builds   atomic.Int32
	buildErr error
	gate     chan struct{} // non-nil: a build waits on it
	events   []events.Event
	on       atomic.Bool
}

func newRig() *rig {
	r := &rig{released: map[string][]Withheld{}, built: map[string][]Withheld{}}
	r.on.Store(true)
	r.t = &Tracker{
		Enabled: r.on.Load,
		Release: func(tile string, w Withheld) {
			r.mu.Lock()
			r.released[tile] = append(r.released[tile], w)
			r.mu.Unlock()
		},
		Build: func(ctx context.Context, tile string, w Withheld) (runner.BuildResult, error) {
			r.builds.Add(1)
			r.mu.Lock()
			gate, err := r.gate, r.buildErr
			r.mu.Unlock()
			if gate != nil {
				<-gate
			}
			if err != nil {
				return runner.BuildResult{}, err
			}
			r.mu.Lock()
			r.built[tile] = append(r.built[tile], w)
			r.mu.Unlock()
			return runner.BuildResult{Tile: tile, OK: true, Backend: true, Gen: int(r.builds.Load())}, nil
		},
	}
	return r
}

func (r *rig) releases(tile string) []Withheld {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Withheld(nil), r.released[tile]...)
}

func paths(ps ...string) func() []string { return func() []string { return ps } }

// t0 is a save's time in tests that drive nothing before it: far in the
// past, so after a release or a build now it reads as saved before them.
var t0 = time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

// later is a time after every earlier time.Now(): a save made now.
func later() time.Time {
	was := time.Now()
	for {
		if now := time.Now(); now.After(was) {
			return now
		}
	}
}

// A save made as a turn ends reaches the router only after the watcher's
// debounce — after the release that already read it. It is neither driven
// a second time nor remembered; a save made after the release is driven
// as any save.
func TestLateBatchAfterAReleaseIsCovered(t *testing.T) {
	r := newRig()
	tr := r.t
	tr.Hold("apps/x", "s1", "r1", true)
	tr.Withhold("apps/x", true, later(), paths("a.go"))
	late := later() // written before the turn ended; its batch is still in the watcher
	tr.Hold("apps/x", "s1", "r1", false)
	if got := r.releases("apps/x"); len(got) != 1 {
		t.Fatalf("releases: %+v", got)
	}
	if held, covered := tr.withhold("apps/x", true, late, paths("b.go")); held || !covered {
		t.Fatalf("the late batch: held %v, covered %v; want covered", held, covered)
	}
	if !tr.Withhold("apps/x", false, late, paths("b.css")) {
		t.Fatal("the router was told to drive a batch the release already took in")
	}
	if st := tr.StatusOf("apps/x"); st.Changed != 0 || st.Held {
		t.Fatalf("status after a covered batch: %+v", st)
	}
	if got := r.releases("apps/x"); len(got) != 1 {
		t.Fatalf("a covered batch released again: %+v", got)
	}
	if tr.Withhold("apps/x", true, later(), paths("c.go")) {
		t.Fatal("a save made after the release was not driven")
	}
	if n := len(tr.drove); n != 0 {
		t.Errorf("%d drives kept after a later save", n)
	}
}

// A release that only reloaded frames (no backend change waited) does not
// cover a late batch that changes the backend: that one still rebuilds.
func TestLateBatchNeedingARebuildIsDriven(t *testing.T) {
	r := newRig()
	tr := r.t
	tr.Hold("apps/x", "s1", "r1", true)
	tr.Withhold("apps/x", false, later(), paths("index.html"))
	late := later()
	tr.Hold("apps/x", "s1", "r1", false)
	if got := r.releases("apps/x"); len(got) != 1 || got[0].Restart {
		t.Fatalf("releases: %+v", got)
	}
	if held, covered := tr.withhold("apps/x", true, late, paths("main.go")); held || covered {
		t.Fatalf("a late backend change after a reload-only release: held %v, covered %v; want driven", held, covered)
	}
	if held, covered := tr.withhold("apps/x", false, late, paths("style.css")); held || !covered {
		t.Fatalf("a late static change after that release: held %v, covered %v; want covered", held, covered)
	}
}

// A build now covers what was saved before it began — not what was saved
// during or after it, and nothing when it never ran.
func TestBuildNowCoversWhatWasSavedBeforeIt(t *testing.T) {
	r := newRig()
	tr := r.t
	tr.Hold("apps/x", "s1", "r1", true)
	tr.Withhold("apps/x", true, later(), paths("a.go"))
	late := later()
	if _, err := tr.BuildNow(context.Background(), "apps/x"); err != nil {
		t.Fatal(err)
	}
	if held, covered := tr.withhold("apps/x", true, late, paths("b.go")); held || !covered {
		t.Fatalf("a batch saved before the build: held %v, covered %v; want covered", held, covered)
	}
	if st := tr.StatusOf("apps/x"); st.Changed != 0 || !st.Held {
		t.Fatalf("status: %+v", st)
	}
	if held, covered := tr.withhold("apps/x", true, later(), paths("c.go")); !held || covered {
		t.Fatalf("a save after the build: held %v, covered %v; want held", held, covered)
	}
	// a build that never ran covers nothing
	r.mu.Lock()
	r.buildErr = errors.New("live reload is paused")
	r.mu.Unlock()
	late = later()
	if _, err := tr.BuildNow(context.Background(), "apps/x"); err == nil {
		t.Fatal("the build ran")
	}
	if held, covered := tr.withhold("apps/x", true, late, paths("d.go")); !held || covered {
		t.Fatalf("a batch saved before a build that never ran: held %v, covered %v; want held", held, covered)
	}
	tr.Hold("apps/x", "s1", "r1", false)
	got := r.releases("apps/x")
	if len(got) != 1 || !reflect.DeepEqual(got[0].Paths, []string{"c.go", "d.go"}) {
		t.Fatalf("the release: %+v", got)
	}
}

func TestHoldWithholdsAndReleasesOnce(t *testing.T) {
	r := newRig()
	tr := r.t
	// nobody holds it: the router drives the batch
	if tr.Withhold("apps/x", true, t0, paths("a.go")) {
		t.Fatal("an unheld tile's save was withheld")
	}
	tr.Hold("apps/x", "s1", "ref1", true)
	if !tr.Withhold("apps/x", true, t0, paths("a.go")) {
		t.Fatal("a held tile's save wasn't withheld")
	}
	if !tr.Withhold("apps/x", false, t0.Add(time.Second), paths("a.go", "b.go")) {
		t.Fatal("a second save wasn't withheld")
	}
	st := tr.StatusOf("apps/x")
	if !st.Held || st.Changed != 2 || st.Sessions != 1 || !reflect.DeepEqual(st.Paths, []string{"a.go", "b.go"}) || st.Since == "" {
		t.Fatalf("held status: %+v", st)
	}
	// another tile is untouched
	if tr.Withhold("apps/y", true, t0, paths("c.go")) {
		t.Fatal("another tile's save was withheld")
	}
	// the hold again, and an end of an unknown session: nothing moves
	tr.Hold("apps/x", "s1", "ref1", true)
	tr.Hold("apps/x", "nobody", "", false)
	tr.Hold("apps/y", "s1", "ref1", false)
	if got := r.releases("apps/x"); len(got) != 0 {
		t.Fatalf("released while held: %+v", got)
	}
	// the last holder lets go: one release, everything in it
	tr.Hold("apps/x", "s1", "ref1", false)
	got := r.releases("apps/x")
	want := Withheld{Paths: []string{"a.go", "b.go"}, Changed: 2, Restart: true, Saved: t0.Add(time.Second)}
	if len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Fatalf("release: %+v, want one %+v", got, want)
	}
	// and never again
	tr.Hold("apps/x", "s1", "ref1", false)
	if got := r.releases("apps/x"); len(got) != 1 {
		t.Fatalf("released twice: %+v", got)
	}
	if st := tr.StatusOf("apps/x"); st.Held || st.Changed != 0 || st.Sessions != 0 || st.Since != "" {
		t.Fatalf("status after the release: %+v", st)
	}
	if tr.Withhold("apps/x", true, later(), paths("a.go")) {
		t.Fatal("a released tile's save was withheld")
	}
	if n := len(tr.tiles); n != 0 {
		t.Errorf("%d entries left after everything let go", n)
	}
}

// A hold that saw no save releases nothing.
func TestHoldWithoutSavesReleasesNothing(t *testing.T) {
	r := newRig()
	r.t.Hold("apps/x", "s1", "ref1", true)
	r.t.Hold("apps/x", "s1", "ref1", false)
	if got := r.releases("apps/x"); len(got) != 0 {
		t.Fatalf("a hold without saves released %+v", got)
	}
}

// Several sessions on one tile: held while any works, released once, when
// the last stops.
func TestSeveralSessions(t *testing.T) {
	r := newRig()
	tr := r.t
	tr.Hold("apps/x", "alice-1", "ra", true)
	tr.Hold("apps/x", "bob-1", "rb", true)
	tr.Withhold("apps/x", true, t0, paths("a.go"))
	tr.Hold("apps/x", "alice-1", "ra", false)
	if got := r.releases("apps/x"); len(got) != 0 {
		t.Fatalf("released while bob's session works: %+v", got)
	}
	if st := tr.StatusOf("apps/x"); !st.Held || st.Sessions != 1 || st.Changed != 1 {
		t.Fatalf("status with one session left: %+v", st)
	}
	tr.Withhold("apps/x", false, t0, paths("b.go"))
	tr.Hold("apps/x", "bob-1", "rb", false)
	if got := r.releases("apps/x"); len(got) != 1 || got[0].Changed != 2 {
		t.Fatalf("release after the last session: %+v", got)
	}
}

// The withheld set is deduplicated and bounded: MaxPaths paths kept, the
// count going on.
func TestWithheldBounds(t *testing.T) {
	r := newRig()
	tr := r.t
	tr.Hold("apps/x", "s1", "r1", true)
	var ps []string
	for i := 0; i < MaxPaths+50; i++ {
		ps = append(ps, fmt.Sprintf("f%05d.txt", i))
	}
	tr.Withhold("apps/x", false, t0, paths(ps...))
	tr.Withhold("apps/x", false, t0, paths(ps[:10]...)) // the same files again: not counted twice
	st := tr.StatusOf("apps/x")
	if st.Changed != MaxPaths+50 || len(st.Paths) != MaxPaths {
		t.Fatalf("bounded status: changed %d, %d paths", st.Changed, len(st.Paths))
	}
	tr.Hold("apps/x", "s1", "r1", false)
	got := r.releases("apps/x")
	if len(got) != 1 || got[0].Changed != MaxPaths+50 || len(got[0].Paths) != MaxPaths || !sort.StringsAreSorted(got[0].Paths) {
		t.Fatalf("bounded release: %d releases", len(got))
	}
}

// The setting off: nothing is withheld; turned off while saves wait, they
// are driven at once.
func TestSettingOff(t *testing.T) {
	r := newRig()
	tr := r.t
	tr.Hold("apps/x", "s1", "r1", true)
	tr.Withhold("apps/x", true, t0, paths("a.go"))
	r.on.Store(false)
	if st := tr.StatusOf("apps/x"); st.Held || st.Enabled {
		t.Fatalf("status with the setting off: %+v", st)
	}
	if tr.Withhold("apps/x", true, t0, paths("b.go")) {
		t.Fatal("withheld with the setting off")
	}
	tr.Recheck()
	if got := r.releases("apps/x"); len(got) != 1 || !reflect.DeepEqual(got[0].Paths, []string{"a.go"}) {
		t.Fatalf("turning it off released %+v", got)
	}
	if got := tr.HeldTiles(); got != nil {
		t.Errorf("held tiles with the setting off: %v", got)
	}
	// on again: the session still works, so saves wait again
	r.on.Store(true)
	tr.Recheck()
	if held, _ := tr.withhold("apps/x", true, later(), paths("c.go")); !held {
		t.Fatal("not withheld after the setting came back on")
	}
	tr.Hold("apps/x", "s1", "r1", false)
	if got := r.releases("apps/x"); len(got) != 2 {
		t.Fatalf("releases: %+v", got)
	}
}

// Build now: what was withheld is built (and cleared), the tile stays held.
func TestBuildNowClearsAndStaysHeld(t *testing.T) {
	r := newRig()
	tr := r.t
	tr.Hold("apps/x", "s1", "r1", true)
	tr.Withhold("apps/x", true, t0, paths("a.go"))
	res, err := tr.BuildNow(context.Background(), "apps/x")
	if err != nil || !res.OK {
		t.Fatalf("build now: %+v %v", res, err)
	}
	if got := r.built["apps/x"]; len(got) != 1 || !reflect.DeepEqual(got[0].Paths, []string{"a.go"}) {
		t.Fatalf("built %+v", got)
	}
	if st := tr.StatusOf("apps/x"); !st.Held || st.Changed != 0 {
		t.Fatalf("after a build now: %+v", st)
	}
	// nothing left to release at the turn's end
	tr.Hold("apps/x", "s1", "r1", false)
	if got := r.releases("apps/x"); len(got) != 0 {
		t.Fatalf("released after a build now built it all: %+v", got)
	}
	// an unheld tile builds too
	if res, err := tr.BuildNow(context.Background(), "apps/y"); err != nil || !res.OK {
		t.Fatalf("build now of an unheld tile: %+v %v", res, err)
	}
}

// A build that never ran gives back the saves it took: they still wait,
// and the turn's end drives them.
func TestBuildNowFailureKeepsTheSaves(t *testing.T) {
	r := newRig()
	tr := r.t
	r.buildErr = errors.New("its live reload is paused")
	tr.Hold("apps/x", "s1", "r1", true)
	tr.Withhold("apps/x", true, t0, paths("a.go"))
	if _, err := tr.BuildNow(context.Background(), "apps/x"); err == nil {
		t.Fatal("a refused build now answered no error")
	}
	if st := tr.StatusOf("apps/x"); st.Changed != 1 || st.Building {
		t.Fatalf("after a refused build now: %+v", st)
	}
	tr.Hold("apps/x", "s1", "r1", false)
	if got := r.releases("apps/x"); len(got) != 1 || got[0].Changed != 1 {
		t.Fatalf("release after a refused build now: %+v", got)
	}
}

// Build first: only the holding session's own requests, only while saves
// wait; concurrent requests share one build.
func TestBuildFirst(t *testing.T) {
	r := newRig()
	tr := r.t
	ctx := context.Background()
	tr.Hold("apps/x", "s1", "r1", true)
	if _, ran, _ := tr.BuildFirst(ctx, "apps/x", "r1"); ran {
		t.Fatal("built first with no save waiting")
	}
	tr.Withhold("apps/x", true, t0, paths("a.go"))
	if _, ran, _ := tr.BuildFirst(ctx, "apps/x", "r2"); ran {
		t.Fatal("built first for a session that doesn't hold the tile")
	}
	if _, ran, _ := tr.BuildFirst(ctx, "apps/x", ""); ran {
		t.Fatal("built first for no session")
	}
	if _, ran, _ := tr.BuildFirst(ctx, "apps/y", "r1"); ran {
		t.Fatal("built first for another tile")
	}
	// ten requests at once: one build, every one gets its result
	gate := make(chan struct{})
	r.mu.Lock()
	r.gate = gate
	r.mu.Unlock()
	var wg sync.WaitGroup
	results := make([]runner.BuildResult, 10)
	ran := make([]bool, 10)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, ok, err := tr.BuildFirst(ctx, "apps/x", "r1")
			if err != nil {
				t.Error(err)
			}
			results[i], ran[i] = res, ok
		}()
	}
	waitFor(t, func() bool { return r.builds.Load() == 1 })
	time.Sleep(20 * time.Millisecond) // the others reach the flight
	close(gate)
	wg.Wait()
	if n := r.builds.Load(); n != 1 {
		t.Fatalf("%d builds for ten concurrent requests", n)
	}
	for i := range results {
		if !ran[i] && results[i].OK {
			t.Fatalf("request %d: a result without ran", i)
		}
	}
	nran := 0
	for _, ok := range ran {
		if ok {
			nran++
		}
	}
	if nran == 0 {
		t.Fatal("no request built first")
	}
	// built: the next request goes on as it would
	r.mu.Lock()
	r.gate = nil
	r.mu.Unlock()
	if _, ran, _ := tr.BuildFirst(ctx, "apps/x", "r1"); ran {
		t.Fatal("built first again with nothing saved since")
	}
	// the setting off: never
	tr.Withhold("apps/x", true, t0, paths("b.go"))
	r.on.Store(false)
	if _, ran, _ := tr.BuildFirst(ctx, "apps/x", "r1"); ran {
		t.Fatal("built first with the setting off")
	}
}

// A save while a build runs: a request that comes then waits for that
// build and builds again — it never gets a build that predates its save.
func TestBuildAfterSaveDuringFlight(t *testing.T) {
	r := newRig()
	tr := r.t
	ctx := context.Background()
	tr.Hold("apps/x", "s1", "r1", true)
	tr.Withhold("apps/x", true, t0, paths("a.go"))
	gate := make(chan struct{})
	r.mu.Lock()
	r.gate = gate
	r.mu.Unlock()
	first := make(chan error, 1)
	go func() { _, err := tr.BuildNow(ctx, "apps/x"); first <- err }()
	waitFor(t, func() bool { return r.builds.Load() == 1 })
	tr.Withhold("apps/x", true, t0.Add(time.Second), paths("b.go"))
	second := make(chan error, 1)
	go func() { _, _, err := tr.BuildFirst(ctx, "apps/x", "r1"); second <- err }()
	time.Sleep(20 * time.Millisecond)
	close(gate)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if err := <-second; err != nil {
		t.Fatal(err)
	}
	if n := r.builds.Load(); n != 2 {
		t.Fatalf("%d builds, want 2 (the second for the save during the first)", n)
	}
	r.mu.Lock()
	got := r.built["apps/x"]
	r.mu.Unlock()
	if len(got) != 2 || !reflect.DeepEqual(got[0].Paths, []string{"a.go"}) || !reflect.DeepEqual(got[1].Paths, []string{"b.go"}) {
		t.Fatalf("built %+v", got)
	}
}

// The tile let go while a build ran, and saves came during it: the build's
// end drives them.
func TestLetGoDuringBuild(t *testing.T) {
	r := newRig()
	tr := r.t
	// the release is held back here, so the moment after the build's end is one the test stands in: BuildNow has
	// answered, and what was saved during the build is decided to be released, counted, and not driven yet
	rel := make(chan struct{})
	record := tr.Release
	tr.Release = func(tile string, w Withheld) { <-rel; record(tile, w) }
	tr.Hold("apps/x", "s1", "r1", true)
	tr.Withhold("apps/x", true, t0, paths("a.go"))
	gate := make(chan struct{})
	r.mu.Lock()
	r.gate = gate
	r.mu.Unlock()
	done := make(chan struct{})
	go func() { _, _ = tr.BuildNow(context.Background(), "apps/x"); close(done) }()
	waitFor(t, func() bool { return r.builds.Load() == 1 })
	tr.Withhold("apps/x", true, t0, paths("b.go"))
	tr.Hold("apps/x", "s1", "r1", false) // a build runs: it takes care of the rest
	if got := r.releases("apps/x"); len(got) != 0 {
		t.Fatalf("released while a build runs: %+v", got)
	}
	close(gate)
	select {
	case <-done: // BuildNow answers at the build's end: it doesn't wait for the release of what was saved meanwhile
	case <-time.After(5 * time.Second):
		t.Fatal("BuildNow waits for the release of what was saved during its build")
	}
	// (this is where the test once read the releases: fly lets the build's waiters go, then drives the release —
	// on a busy machine the read came first and found none)
	if busy, _ := tr.Activity(); !busy || len(r.releases("apps/x")) != 0 {
		t.Fatalf("at the build's end, its release held back: busy %v, released %+v — want it counted as activity until it is driven", busy, r.releases("apps/x"))
	}
	close(rel)
	waitFor(t, func() bool { busy, _ := tr.Activity(); return !busy })
	got := r.releases("apps/x")
	if len(got) != 1 || !reflect.DeepEqual(got[0].Paths, []string{"b.go"}) {
		t.Fatalf("release at the build's end: %+v", got)
	}
}

// Events: coalesced, only when what they say changed, to the tile's readers.
func TestHoldEvents(t *testing.T) {
	r := newRig()
	tr := r.t
	var mu sync.Mutex
	var evs []events.Event
	tr.Publish = func(e events.Event) { mu.Lock(); evs = append(evs, e); mu.Unlock() }
	tr.Delay = 30 * time.Millisecond
	taken := func() []Event {
		mu.Lock()
		defer mu.Unlock()
		var out []Event
		for _, e := range evs {
			if e.Type != EventType || e.Component != "apps/x" {
				t.Errorf("event %+v", e)
			}
			out = append(out, e.Data.(Event))
		}
		evs = nil
		return out
	}
	tr.Hold("apps/x", "s1", "r1", true)
	tr.Withhold("apps/x", true, t0, paths("a.go"))
	tr.Withhold("apps/x", true, t0, paths("b.go"))
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(evs) > 0 })
	time.Sleep(60 * time.Millisecond)
	got := taken()
	if len(got) != 1 || !got[0].Held || got[0].Changed != 2 || got[0].Sessions != 1 {
		t.Fatalf("coalesced events: %+v", got)
	}
	// a hold again changes nothing: no event
	tr.Hold("apps/x", "s1", "r1", true)
	time.Sleep(60 * time.Millisecond)
	if got := taken(); len(got) != 0 {
		t.Fatalf("an event for nothing: %+v", got)
	}
	tr.Hold("apps/x", "s1", "r1", false)
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(evs) > 0 })
	got = taken()
	if len(got) != 1 || got[0].Held || got[0].Changed != 0 {
		t.Fatalf("release's event: %+v", got)
	}
	waitFor(t, func() bool { tr.mu.Lock(); defer tr.mu.Unlock(); return len(tr.tiles) == 0 })
	// readers only
	e := Event{tile: "apps/x"}
	if !e.VisibleTo(auth.Principal{Owner: true}) || !e.VisibleTo(auth.Principal{Component: "apps/x", Via: "terminal"}) {
		t.Error("an admin or the tile's own credential doesn't see its hold")
	}
	if e.VisibleTo(auth.Principal{Component: "apps/other", Via: "instance"}) || e.VisibleTo(auth.Principal{Component: "apps/other", Via: "frame", UserID: "bob"}) {
		t.Error("another tile's frame sees the hold")
	}
}

// Concurrency: sessions start and stop, saves land, builds run, all at once.
// Every withheld save is built or released exactly once; nothing is left.
func TestConcurrentHoldsSavesBuilds(t *testing.T) {
	r := newRig()
	tr := r.t
	const tiles, workers, rounds = 3, 8, 200
	var mu sync.Mutex
	withheld := map[string]bool{}
	var seq atomic.Int64
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rnd := rand.New(rand.NewSource(int64(w)))
			id := "s" + strconv.Itoa(w) // one session per worker, on whichever tile
			for i := 0; i < rounds; i++ {
				tile := "apps/t" + strconv.Itoa(rnd.Intn(tiles))
				switch rnd.Intn(5) {
				case 0, 1:
					tr.Hold(tile, id, "r"+id, rnd.Intn(2) == 0)
				case 2, 3:
					p := "f" + strconv.FormatInt(seq.Add(1), 10)
					// remembered saves only: one the tracker's own drive already
					// took in (covered) is, rightly, in no later release or build
					if held, _ := tr.withhold(tile, true, time.Now(), paths(p)); held {
						mu.Lock()
						withheld[tile+"/"+p] = true
						mu.Unlock()
					}
				case 4:
					if rnd.Intn(2) == 0 {
						_, _ = tr.BuildNow(context.Background(), tile)
					} else {
						_, _, _ = tr.BuildFirst(context.Background(), tile, "r"+id)
					}
				}
			}
			for k := 0; k < tiles; k++ { // the session ends: it lets go wherever it held
				tr.Hold("apps/t"+strconv.Itoa(k), id, "r"+id, false)
			}
		}()
	}
	wg.Wait()
	waitFor(t, func() bool {
		tr.mu.Lock()
		defer tr.mu.Unlock()
		for _, th := range tr.tiles {
			if th.flight != nil {
				return false
			}
		}
		return true
	})
	seen := map[string]int{}
	r.mu.Lock()
	for tile, ws := range r.released {
		for _, w := range ws {
			for _, p := range w.Paths {
				seen[tile+"/"+p]++
			}
		}
	}
	for tile, ws := range r.built {
		for _, w := range ws {
			for _, p := range w.Paths {
				seen[tile+"/"+p]++
			}
		}
	}
	r.mu.Unlock()
	for p := range withheld {
		if seen[p] != 1 {
			t.Errorf("withheld save %s was driven %d times", p, seen[p])
		}
	}
	for p, n := range seen {
		if !withheld[p] {
			t.Errorf("%s was driven (%d) but never withheld", p, n)
		}
	}
	for tile := 0; tile < tiles; tile++ {
		if st := tr.StatusOf("apps/t" + strconv.Itoa(tile)); st.Held || st.Changed != 0 || st.Building {
			t.Errorf("apps/t%d left: %+v", tile, st)
		}
	}
	tr.mu.Lock()
	left := len(tr.tiles)
	tr.mu.Unlock()
	if left != 0 {
		t.Errorf("%d entries left", left)
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting")
		}
		time.Sleep(time.Millisecond)
	}
}

// Activity is busy while a hold event waits out its delay, while a release
// is being driven and while a build now runs; each of those moves its
// count, and none is left once they are done (internal/boot's settle).
func TestActivity(t *testing.T) {
	r := newRig()
	tr := r.t
	var mu sync.Mutex
	var published []events.Event
	tr.Delay = 5 * time.Millisecond
	tr.Publish = func(e events.Event) { mu.Lock(); published = append(published, e); mu.Unlock() }
	idle := func(what string) uint64 {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
			busy, seq := tr.Activity()
			if !busy {
				return seq
			}
			if time.Now().After(deadline) {
				t.Fatalf("still busy: %s", what)
			}
		}
	}
	seq0 := idle("a new tracker")
	tr.Hold("apps/x", "s1", "r1", true)
	if busy, _ := tr.Activity(); !busy {
		t.Fatal("a hold whose event waits is not busy")
	}
	seq1 := idle("the hold's event")
	mu.Lock()
	n := len(published)
	mu.Unlock()
	if n != 1 || seq1 == seq0 {
		t.Fatalf("%d events, seq %d → %d", n, seq0, seq1)
	}
	// a release being driven
	tr.Withhold("apps/x", true, later(), paths("a.go"))
	idle("the withheld save's event")
	in, out := make(chan struct{}), make(chan struct{})
	tr.Release = func(string, Withheld) { close(in); <-out }
	go tr.Hold("apps/x", "s1", "r1", false)
	<-in
	if busy, _ := tr.Activity(); !busy {
		t.Fatal("a release being driven is not busy")
	}
	close(out)
	seq2 := idle("the release")
	// a build now
	r.mu.Lock()
	r.gate = make(chan struct{})
	gate := r.gate
	r.mu.Unlock()
	done := make(chan struct{})
	go func() { defer close(done); _, _ = tr.BuildNow(context.Background(), "apps/y") }()
	for r.builds.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	if busy, _ := tr.Activity(); !busy {
		t.Fatal("a build now is not busy")
	}
	close(gate)
	<-done
	if seq3 := idle("the build now"); seq3 == seq2 {
		t.Error("a build now moved no count")
	}
}
