package runner

// covers PD-18 PD-35 — how many people's instances there is room for
// (partroom.go): weighed at what they take, on a fixed machine and with fixed
// figures. The fake engine drives the real runner.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sbx"
)

const mb = 1 << 20

// roomWorld is a partWorld on a server with total memory, free of it free,
// whose people's instances take what the test says.
type roomWorld struct {
	*partWorld
	rm    sync.Mutex
	free  int64
	each  int64            // what an instance's processes hold
	of    map[string]int64 // … and one person's, by "<tile> <partition>"
	reads int              // how often one was looked at
	away  []string         // PartitionTurnedAway
}

func newRoomWorld(t *testing.T, total, free, each int64) *roomWorld {
	t.Helper()
	w := &roomWorld{partWorld: newPartWorld(t, userOnly, registry.Manifest{}), free: free, each: each, of: map[string]int64{}}
	w.r.parts.adm.memTotal.Store(total)
	w.r.MemFree = func() (int64, bool) {
		w.rm.Lock()
		defer w.rm.Unlock()
		return w.free, true
	}
	w.r.parts.adm.read = func(inst *instance) (int64, bool) {
		w.rm.Lock()
		defer w.rm.Unlock()
		w.reads++
		who := strings.TrimPrefix(path.Dir(inst.sock), "fake-run/")
		if n, ok := w.of[who]; ok {
			return n, true
		}
		return w.each, true
	}
	w.r.PartitionTurnedAway = func(tile, dep, part string) {
		w.rm.Lock()
		w.away = append(w.away, tile+" "+part)
		w.rm.Unlock()
	}
	return w
}

func (w *roomWorld) setFree(n int64) {
	w.rm.Lock()
	w.free = n
	w.rm.Unlock()
}

func who(i int) string { return fmt.Sprintf("user:p%03d", i) }

// fill lets people come one after the other, until one is turned away, and
// says how many got in. Each that is in stays in use.
func (w *roomWorld) fill(from, most int) int {
	w.t.Helper()
	for i := from; i < from+most; i++ {
		got := w.ensure(who(i))
		if strings.Contains(got, "too many people's instances") {
			return i - from
		}
		if got != "g1" {
			w.t.Fatalf("%s: %s", who(i), got)
		}
		w.f.advance(100 * time.Millisecond)
	}
	return most
}

// Small instances are let in as long as they fit into a quarter of the
// memory, and not until eleven of them are there, as when each counted as
// 96 MB. Before any was seen it is still that many.
func TestPartitionRoomSmall(t *testing.T) {
	w := newRoomWorld(t, 4<<30, 3<<30, 4*mb)
	if n := w.fill(0, 500); n != 10 {
		t.Fatalf("%d people got in while nothing was known of the tile, want 10 (a quarter of 4 GB at 96 MB each)", n)
	}
	w.f.advance(partitionSettles)
	// 5 MB each with what one costs outside: 1024 MB hold 204, the first ten included
	if n := w.fill(10, 500); n != 194 {
		t.Errorf("%d more got in, want 194", n)
	}
	if hit := w.r.PartitionCapHits()["apps/x"]; hit.Kind != "refused" || hit.Count != 2 {
		t.Errorf("the hits: %+v, want two refusals", hit)
	}
	_, err := w.r.EnsurePartition(context.Background(), w.c, "main", "user:late", StartInteractive)
	if !errors.Is(err, ErrPartitionBusy) || !errors.Is(err, sbx.ErrRefused) || err.Error() != "too many people's instances of apps/x are running; try again shortly" {
		t.Errorf("the refusal: %v", err)
	}
	// once somebody is quiet, one goes for one who comes
	w.f.advance(partitionInUse)
	if got := w.ensure("user:late"); got != "g1" {
		t.Fatalf("late, with all others quiet: %s", got)
	}
	if n := len(w.r.partStates("")); n != 204 || w.running(who(0)) || !w.running(who(1)) {
		t.Errorf("%d run, the longest quiet (%v) should have gone, and it alone (the next: %v)", n, w.running(who(0)), w.running(who(1)))
	}
}

// Nobody who got in before instances were weighed is turned away now: ten
// people of a tile whose instances take 200 MB each still start with 4 GB. The
// eleventh doesn't, as before.
func TestPartitionRoomLarge(t *testing.T) {
	w := newRoomWorld(t, 4<<30, 3<<30, 200*mb)
	w.ensure(who(0))
	w.f.advance(partitionSettles)
	if n := w.fill(1, 50); n != 9 {
		t.Errorf("%d people in all, want 10", n+1)
	}
	// and on a small server four of a tile, eight in all
	w = newRoomWorld(t, 1<<30, 0, 600*mb)
	w.ensure(who(0))
	w.f.advance(partitionSettles)
	if n := w.fill(1, 50); n != 3 {
		t.Errorf("%d people on 1 GB, want 4", n+1)
	}
}

// Past those, the memory has to be there, whatever the budgets say: other
// tiles, terminals and VMs may have it. Who is quiet still makes room.
func TestPartitionRoomNeedsFreeMemory(t *testing.T) {
	w := newRoomWorld(t, 4<<30, 512*mb+12*mb, 4*mb) // 512 MB is to stay free
	w.fill(0, 10)
	w.f.advance(partitionSettles)
	if n := w.fill(10, 50); n != 2 { // (the two that start take what was over)
		t.Errorf("%d more with 12 MB to spare, want 2", n)
	}
	w.setFree(100 * mb)
	w.f.advance(partitionInUse)
	if got := w.ensure("user:late"); got != "g1" || w.running(who(0)) || !w.running(who(1)) {
		t.Errorf("late: %s; one quiet instance goes for it (first runs %v, second %v)", got, w.running(who(0)), w.running(who(1)))
	}
	w.r.MemFree = func() (int64, bool) { return 0, false } // it can't be read: the budgets alone
	if n := w.fill(100, 20); n != 20 {
		t.Errorf("%d people where free memory can't be read, want all 20", n)
	}
}

// A start that will take more than one quiet instance holds takes the place of
// as many as hold it, the longest quiet first; and of none if that isn't
// enough.
func TestPartitionRoomTakesAsManyPlacesAsItNeeds(t *testing.T) {
	w := newRoomWorld(t, 1<<30, 1<<30, 9*mb) // a quarter: 256 MB, 10 each
	w.rm.Lock()
	for i := range 4 {
		w.of["apps/x "+who(i)] = 34 * mb // 35: more than one in ten, so that is what one more is reckoned at
	}
	w.rm.Unlock()
	n := 0
	for more := -1; more != 0; n += more { // each is reckoned at 35 until it has settled
		more = w.fill(n, 50)
		w.f.advance(partitionSettles)
		if n+more >= 4 && w.r.PartitionRoom("apps/x").Each != 35*mb {
			t.Fatalf("one more is reckoned at %d MB (%d run), want 35", w.r.PartitionRoom("apps/x").Each/mb, n+more)
		}
	}
	if n != 13 { // 4 of 35 and 8 of 10 leave room for one more of 35
		t.Fatalf("%d people, want 13", n)
	}
	w.f.advance(partitionInUse)
	for i := range 4 {
		w.ensure(who(i)) // the large ones are in use again
	}
	w.r.parts.adm.memTotal.Store(800 * mb) // they take more than their share now: 230 MB of 200
	if got := w.ensure("user:late"); got != "g1" {
		t.Fatalf("late: %s", got)
	}
	var left []int
	for i := range n {
		if w.running(who(i)) {
			left = append(left, i)
		}
	}
	if want := []int{0, 1, 2, 3, 8, 9, 10, 11, 12}; !slices.Equal(left, want) {
		t.Errorf("left: %v, want %v: 35 MB are the four longest quiet of 10", left, want)
	}
	// one quiet instance is left over: not enough for the next, so it stays
	for _, i := range []int{8, 9, 10, 11} {
		w.ensure(who(i))
	}
	w.f.advance(partitionSettles)
	w.ensure("user:late")
	if got := w.ensure("user:later"); !strings.Contains(got, "too many people's instances") || !w.running(who(12)) {
		t.Errorf("later: %s (the quiet one runs: %v); nobody goes for a start that isn't made", got, w.running(who(12)))
	}
}

// While nothing is known of a tile, one quiet instance goes for its first, as
// when they were counted: what it is reckoned at is a guess, and not worth
// thirty others.
func TestPartitionRoomOneForOneUnknown(t *testing.T) {
	w := newRoomWorld(t, 4<<30, 3<<30, 4*mb)
	on := func(tile, part string) string {
		t.Helper()
		setMode(w.r, tile, userOnly)
		c := &registry.Component{Path: tile, Manifest: w.c.Manifest}
		return answer(w.r.EnsurePartition(context.Background(), c, "main", part, StartInteractive))
	}
	for _, tile := range []string{"apps/a", "apps/b"} { // two that fill half of the memory between them
		for i := range 204 {
			if i == 10 {
				w.f.advance(partitionSettles)
			}
			if got := on(tile, who(i)); got != "g1" {
				t.Fatalf("%s %s: %s", tile, who(i), got)
			}
		}
	}
	w.f.advance(partitionInUse)
	if got := on("apps/new", who(0)); got != "g1" {
		t.Fatalf("the first of a new tile: %s", got)
	}
	if n := len(w.r.partStates("")); n != 408 {
		t.Errorf("%d run, want 408: one went for it", n)
	}
}

// A number that somebody set is a number of people: fewer than would fit, or
// more, and it asks nothing of the memory.
func TestPartitionRoomNumbersWin(t *testing.T) {
	w := newRoomWorld(t, 4<<30, 3<<30, 1*mb)
	w.r.PartitionCapsFor = func(string) (int, int) { return 3, 0 }
	if n := w.fill(0, 50); n != 3 {
		t.Errorf("%d people with a cap of 3", n)
	}
	w = newRoomWorld(t, 1<<30, 0, 300*mb)
	w.r.PartitionCapsFor = func(string) (int, int) { return 40, 60 }
	w.ensure(who(0))
	w.f.advance(partitionSettles)
	if n := 1 + w.fill(1, 100); n != 40 {
		t.Errorf("%d people with a cap of 40 and no memory", n)
	}
	// a tile's number alone leaves the workspace to the memory: eight in all in any case
	alone := newRoomWorld(t, 1<<30, 0, 300*mb)
	alone.r.PartitionCapsFor = func(string) (int, int) { return 40, 0 }
	if n := alone.fill(0, 50); n != 8 {
		t.Errorf("%d people with a cap of 40 for the tile, none for the workspace, and no memory; want 8", n)
	}
	// a cap that was lowered under who runs: they stay until somebody comes
	w.r.PartitionCapsFor = func(string) (int, int) { return 38, 60 }
	w.f.advance(partitionInUse)
	if got := w.ensure("user:late"); got != "g1" || len(w.r.partStates("")) != 38 {
		t.Errorf("late: %s, %d run, want 38", got, len(w.r.partStates("")))
	}
}

// A tile manager's number lowers what an admin's or the memory allows, and
// raises neither: set while the tile was small, it isn't a way to have all of
// the server's memory once it is large.
func TestPartitionRoomManagersNumberOnlyLowers(t *testing.T) {
	for _, tc := range []struct {
		name             string
		managers, admins int
		each             int64
		want             int
	}{
		{"fewer than there is memory for", 7, 0, 4 * mb, 7},
		{"more than there is memory for", 300, 0, 39 * mb, 25}, // a quarter of 4 GB at 40 each
		{"more than there is memory for, and large ones", 300, 0, 200 * mb, 10},
		{"below an admin's", 12, 40, 200 * mb, 12},
		{"above an admin's", 50, 40, 200 * mb, 40}, // the admin's was lowered since
	} {
		w := newRoomWorld(t, 4<<30, 3<<30, tc.each)
		w.r.PartitionCapsFor = func(string) (int, int) { return tc.admins, 2 * tc.admins } // none: the workspace's neither
		w.r.PartitionLoweredFor = func(string) int { return tc.managers }
		w.ensure(who(0))
		w.f.advance(partitionSettles)
		if n := 1 + w.fill(1, 100); n != tc.want {
			t.Errorf("%s: %d people, want %d", tc.name, n, tc.want)
		}
	}
}

// What was let in and isn't there yet is spoken for: starts under way, and
// those too young to have taken what they will.
func TestPartitionRoomReckonsWhatIsComing(t *testing.T) {
	w := newRoomWorld(t, 4<<30, 3<<30, 4*mb)
	var rel []func()
	admit := func() bool {
		if len(rel) == 1000 {
			return false // it would go on for ever
		}
		f, err := w.r.admitPartition("apps/x", fmt.Sprintf("k%d", len(rel)), StartInteractive)
		if err == nil {
			rel = append(rel, f)
		}
		return err == nil
	}
	for admit() {
	}
	if len(rel) != 10 {
		t.Errorf("%d starts at once while nothing is known, want 10 at 96 MB each", len(rel))
	}
	for _, f := range rel {
		f()
	}
	rel = nil
	w.ensure(who(0))
	w.f.advance(partitionSettles)
	for admit() {
	}
	if len(rel) != 203 { // 1024 MB at 5, with the one that runs
		t.Errorf("%d starts at once, want 203", len(rel))
	}
	// memory: 512 of the 562 MB are to stay, and each of these starts takes 5
	for _, f := range rel {
		f()
	}
	rel = nil
	w.setFree(562 * mb)
	for admit() {
	}
	if len(rel) != 10 {
		t.Errorf("%d starts at once with 50 MB to spare, want 10", len(rel))
	}
}

// Of a crowd that comes at the same moment a few start at a time, fewer still
// of one tile, and everybody gets in. For one that hangs nobody waits longer
// than a backend has to come up.
func TestPartitionCrowdStartsAFewAtATime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newRoomWorld(t, 4<<30, 3<<30, 4*mb)
		setMode(w.r, "apps/y", userOnly)
		w.r.parts.adm.takes = map[string]*tileTakes{"apps/x": {each: 5 * mb}, "apps/y": {each: 5 * mb}} // both are known
		most, start := startsAtOnce(4<<30, runtime.GOMAXPROCS(0))*3/4, w.r.engine.start
		var x, y atomic.Int32 // starts that were made
		hang := make(chan struct{})
		w.r.engine.start = func(c *registry.Component, bin string, gen int) (*instance, error) {
			if c.Path == "apps/y" {
				y.Add(1)
			} else {
				x.Add(1)
				<-hang
			}
			return start(c, bin, gen)
		}
		var wg sync.WaitGroup
		come := func(tile string, n int) {
			c := &registry.Component{Path: tile, Manifest: w.c.Manifest}
			for i := range n {
				wg.Go(func() {
					if got := answer(w.r.EnsurePartition(context.Background(), c, "main", who(i), StartInteractive)); got != "g1" {
						t.Errorf("%s %s: %s", tile, who(i), got)
					}
				})
			}
			synctest.Wait()
		}
		come("apps/x", 100)
		if n := int(x.Load()); n != most {
			t.Errorf("%d of a hundred start at once, want %d", n, most)
		}
		come("apps/y", 20)
		if n := y.Load(); n != 20 {
			t.Errorf("beside a tile whose starts hang %d of 20 started, want all", n)
		}
		time.Sleep(healthTimeout)
		synctest.Wait()
		if n := int(x.Load()); n != 2*most {
			t.Errorf("%d started once the first ones' time was over, want %d", n, 2*most)
		}
		close(hang)
		wg.Wait()
		w.r.StopAll()
	})
	for _, tc := range []struct {
		total int64
		procs int
		want  int
	}{{1 << 30, 1, 8}, {2 << 30, 4, 16}, {4 << 30, 4, 32}, {16 << 30, 2, 16}, {8 << 30, 64, 64}, {512 << 30, 192, 128}} {
		if n := startsAtOnce(tc.total, tc.procs); n != tc.want {
			t.Errorf("%d GB, %d processors: %d at once, want %d", tc.total>>30, tc.procs, n, tc.want)
		}
	}
}

// While the tile's setup script runs, which may take minutes, nobody who waits
// for it has a place: a place is given on after some seconds, and all of them
// would start together once the script is done.
func TestPartitionCrowdWaitsForTheSetupFirst(t *testing.T) {
	w := newRoomWorld(t, 4<<30, 3<<30, 4*mb)
	w.c.Manifest.Setup, w.r.Rootfs = "true", t.TempDir()
	saved(t, w.r, w.c)
	w.r.parts.adm.takes = map[string]*tileTakes{"apps/x": {each: 5 * mb}}
	dir := w.r.envLayerDirIn(w.c, w.r.envLayers("apps/x"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	mu := layerLock(dir)
	mu.Lock() // it runs
	var wg sync.WaitGroup
	for i := range 100 {
		wg.Go(func() {
			if got := answer(w.r.EnsurePartition(context.Background(), w.c, "main", who(i), StartInteractive)); got != "g1" {
				t.Errorf("%s: %s", who(i), got)
			}
		})
	}
	buf, n := make([]byte, 8<<20), 0
	for end := time.Now().Add(time.Minute); n < 100 && time.Now().Before(end); time.Sleep(time.Millisecond) {
		n = strings.Count(string(buf[:runtime.Stack(buf, true)]), "runner.(*Runner).buildEnvLayer(")
	}
	if n != 100 {
		t.Errorf("%d of a hundred wait for the script, the others for a place", n)
	}
	if err := os.WriteFile(filepath.Join(dir, ".ok"), nil, 0o644); err != nil {
		t.Error(err)
	}
	mu.Unlock()
	wg.Wait()
}

// What one more is reckoned at: the average, or what nine of ten stay under
// if that is more, and a large one is forgotten slowly.
func TestPartitionEstimate(t *testing.T) {
	var a partAdmission
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	if got := a.estimate("x", nil, at); got != 96*mb {
		t.Errorf("nothing known: %d", got)
	}
	takes := func(n int, of int64, more ...int64) (out []int64) {
		for range n {
			out = append(out, of*mb)
		}
		for _, m := range more {
			out = append(out, m*mb)
		}
		return out
	}
	for _, tc := range []struct {
		name  string
		takes []int64
		want  int64 // in tenths of a MB
	}{
		{"one", takes(1, 20), 200},
		{"two", takes(1, 20, 40), 400},
		{"nine small and a large one", takes(9, 20, 320), 500}, // the average
		{"eight and two", takes(8, 20, 100, 320), 1000},
		{"twenty and a very large one", takes(20, 20, 440), 400},
		{"forty and a large one", takes(40, 20, 102), 220},
	} {
		var a partAdmission
		if got := (a.estimate("x", tc.takes, at)*10 + mb/2) / mb; got != tc.want {
			t.Errorf("%s: %.1f MB, want %.1f", tc.name, float64(got)/10, float64(tc.want)/10)
		}
		if last := a.takes["x"].each; a.estimate("x", nil, at.Add(time.Hour)) != last {
			t.Errorf("%s: with none left it isn't what it was", tc.name)
		}
	}
	a = partAdmission{}
	a.estimate("x", takes(1, 100), at)
	for _, tc := range []struct {
		after time.Duration
		want  int64
	}{{0, 100}, {5 * time.Minute, 50}, {8 * time.Minute, 20}, {9 * time.Minute, 10}, {time.Hour, 10}} {
		b := partAdmission{takes: map[string]*tileTakes{"x": {large: 100 * mb, at: at}}}
		if got := (b.estimate("x", takes(3, 10), at.Add(tc.after)) + mb/2) / mb; got != tc.want {
			t.Errorf("%s after a large one: %d MB, want %d", tc.after, got, tc.want)
		}
	}
	if got := a.estimate("x", []int64{0}, at.Add(time.Hour)); got < 1 {
		t.Errorf("one that takes nothing: %d", got)
	}
}

// What each takes is looked at when somebody starts, once in a while, and not
// at each request: a request to one that runs looks at none.
func TestPartitionTakesAreRemembered(t *testing.T) {
	w := newRoomWorld(t, 4<<30, 3<<30, 4*mb)
	for i := range 8 {
		w.ensure(who(i))
	}
	looked := func(f func()) int {
		w.rm.Lock()
		before := w.reads
		w.rm.Unlock()
		f()
		w.rm.Lock()
		defer w.rm.Unlock()
		return w.reads - before
	}
	w.f.advance(partitionSettles)
	for _, tc := range []struct {
		what string
		do   func()
		want int
	}{
		{"a request to one that runs", func() { w.ensure(who(1)) }, 0},
		{"a start, all settled", func() { w.ensure(who(20)) }, 8},
		{"the next, a moment later", func() { w.ensure(who(21)) }, 0},
		{"one five seconds later", func() { w.f.advance(partitionTakeStands); w.ensure(who(22)) }, 8}, // 20 and 21 are too young
		{"one when those have settled", func() { w.f.advance(partitionSettles); w.ensure(who(23)) }, 11},
	} {
		if n := looked(tc.do); n != tc.want {
			t.Errorf("%s looked at %d instances, want %d", tc.what, n, tc.want)
		}
	}
}

// What the partitions API, bx and the console say: how many run, and how many
// could as things are.
func TestPartitionRoomNow(t *testing.T) {
	w := newRoomWorld(t, 4<<30, 3<<30, 9*mb)
	if r := w.r.PartitionRoom("apps/x"); r.Tile.Running != 0 || r.Tile.Fits != 10 || r.All.Fits != 21 || r.Each != 96*mb || r.Tile.Budget != 1<<30 || r.All.Budget != 2<<30 {
		t.Errorf("nothing runs: %+v", r)
	}
	var asked atomic.Int32
	w.r.PartitionVolumes = func(*registry.Component, string) int { asked.Add(1); return 2 }
	w.fill(0, 5)
	w.fill(0, 5) // each again: they run
	if n := asked.Load(); n != 5 {
		t.Errorf("asked %d times how many volumes a person has, for ten requests to five instances; want once each", n)
	}
	w.f.advance(partitionSettles)
	// 9 + 1 + two volumes of 8: 26 MB each
	r := w.r.PartitionRoom("apps/x")
	if r.Each != 26*mb || r.Tile.Running != 5 || r.Tile.Takes != 5*26*mb || r.Tile.Fits != 1024/26 || r.All.Fits != 2048/26 {
		t.Errorf("five run: %+v", r)
	}
	if o := w.r.PartitionRoom("apps/new"); o.Tile.Running != 0 || o.All.Running != 5 || o.Each != 96*mb || o.Tile.Fits != 10 {
		t.Errorf("a tile nothing is known of: %+v", o)
	}
	if o := w.r.PartitionRoom(""); o.Tile.Fits != 10 || o.All.Fits != 2048/26 || o.Each != 96*mb {
		t.Errorf("no tile in particular: %+v; in all there is room for as many as those that run", o)
	}
	w.r.PartitionCapsFor = func(string) (int, int) { return 2, 7 }
	if r := w.r.PartitionRoom("apps/x"); r.Tile.Fits != 7 || r.All.Fits != 2048/26 {
		t.Errorf("with a number for the tile, which isn't in it, and one for the workspace, which is: %+v", r)
	}
	w.r.PartitionCapsFor = nil
	w.setFree(512*mb + 60*mb)
	if r := w.r.PartitionRoom("apps/x"); r.Tile.Fits != 10 { // two more fit; ten start in any case
		t.Errorf("with 60 MB to spare: %+v", r.Tile)
	}
	w.r.parts.adm.memTotal.Store(0)
	w.r.MemTotal = func() int64 { return 0 }
	if r := w.r.PartitionRoom("apps/x"); r.Tile.Fits < 5 {
		t.Errorf("memory unknown: %+v", r.Tile)
	}
}

// While memory is short the longest quiet stop until enough is free, and not
// more. Who is in use, whose page is open and whom a job of theirs just asked
// for stay; and it isn't done twice for the same shortage.
func TestShortMemoryStopsTheLongestQuiet(t *testing.T) {
	w := newRoomWorld(t, 4<<30, 3<<30, 100*mb) // short below 256 MB, enough at 512
	w.r.PartitionVolumes = func(*registry.Component, string) int { return 2 }
	for i := range 9 {
		w.ensure(who(i))
		w.f.advance(time.Second)
	}
	defer w.r.TrackPartition("apps/x", "main", who(0), true)()  // a page of theirs is open
	defer w.r.TrackPartition("apps/x", "main", who(1), false)() // a request runs
	w.f.advance(partitionInUse)
	w.ensureDep("main", who(2), StartBackground) // a job of theirs
	w.ensure(who(3))                             // themselves
	w.f.advance(partitionHandoff)

	running := func() (out []int) {
		for i := range 9 {
			if w.running(who(i)) {
				out = append(out, i)
			}
		}
		return out
	}
	w.setFree(256 * mb)
	w.r.relieveMemory()
	if got := running(); len(got) != 9 {
		t.Fatalf("at the mark nobody stops: %v run", got)
	}
	w.setFree(210 * mb)
	w.r.relieveMemory()
	// (what their volumes take is free later: three would do with it)
	if got, want := running(), []int{0, 1, 2, 3, 8}; !slices.Equal(got, want) {
		t.Errorf("run: %v, want %v (four of 100 MB bring 210 to 512)", got, want)
	}
	if hit := w.r.PartitionCapHits()["apps/x"]; hit.Kind != "memory" || hit.Count != 4 {
		t.Errorf("the hits: %+v, want four of kind memory", hit)
	}
	w.r.relieveMemory() // what they held isn't free yet
	if got := running(); len(got) != 5 {
		t.Errorf("asked again at once: %v run", got)
	}
	w.settleParts()
	waitFor(t, "their volumes are let go", func() bool {
		w.rm.Lock()
		defer w.rm.Unlock()
		slices.Sort(w.away)
		return slices.Equal(w.away, []string{"apps/x " + who(4), "apps/x " + who(5), "apps/x " + who(6), "apps/x " + who(7)})
	})
	// it isn't short any more, though not at the mark that ends it either
	w.setFree(300 * mb)
	w.f.advance(partitionLookEvery)
	w.r.relieveMemory()
	if got := running(); len(got) != 5 {
		t.Errorf("above the mark: %v run", got)
	}
	// short again, and only who isn't quiet is left after the next
	w.setFree(10 * mb)
	w.r.relieveMemory()
	w.f.advance(partitionLookEvery)
	w.r.relieveMemory()
	if got, want := running(), []int{0, 1, 2, 3}; !slices.Equal(got, want) {
		t.Errorf("run: %v, want %v", got, want)
	}
	w.r.MemFree = nil
	w.r.relieveMemory()
}

// Who comes back between the look at who is quiet and the stop stays, and
// somebody else goes: a request that is under way isn't cut off.
func TestPartitionComesBackAsItIsPutOut(t *testing.T) {
	w := newRoomWorld(t, 4<<30, 3<<30, 200*mb)
	w.ensure(who(0))
	w.f.advance(partitionSettles)
	w.fill(1, 9) // ten of 200 MB: there is no room for more
	free, asked, at := w.r.MemFree, 0, 1
	w.r.MemFree = func() (int64, bool) { // the last thing that is looked at
		if asked++; asked == at {
			w.ensure(who(0))
		}
		return free()
	}
	w.f.advance(partitionInUse)
	if got := w.ensure("user:late"); got != "g1" || !w.running(who(0)) || w.running(who(1)) || !w.running(who(2)) {
		t.Fatalf("late: %s; the first runs %v (just back), the second %v (should have gone), the third %v", got, w.running(who(0)), w.running(who(1)), w.running(who(2)))
	}
	w.f.advance(partitionInUse)
	w.setFree(10 * mb)
	asked, at = 0, 2
	w.r.relieveMemory()
	if !w.running(who(0)) || w.running(who(2)) {
		t.Errorf("memory is short: the first runs %v (just back), the third %v (should have gone)", w.running(who(0)), w.running(who(2)))
	}
}

// The marks of a small server, an ordinary one and a large one.
func TestPartitionMarks(t *testing.T) {
	for _, tc := range []struct{ total, short, enough int64 }{
		{1 << 30, 128 * mb, 256 * mb}, {2 << 30, 128 * mb, 256 * mb}, {4 << 30, 256 * mb, 512 * mb}, {16 << 30, 1 << 30, 2 << 30}, {256 << 30, 1 << 30, 2 << 30},
	} {
		if short, enough := partitionMarks(tc.total); short != tc.short || enough != tc.enough {
			t.Errorf("%d GB: short below %d MB, enough at %d; want %d and %d", tc.total>>30, short/mb, enough/mb, tc.short/mb, tc.enough/mb)
		}
	}
}
