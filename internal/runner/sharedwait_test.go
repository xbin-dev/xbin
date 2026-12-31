package runner

import (
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/deps"
)

// afterAnUpdate is a runner whose shared caches are all of another Go, with
// something that makes them as filled says.
func afterAnUpdate(t *testing.T, filled func(name string) error) *Runner {
	t.Helper()
	plainGo(t)
	r := &Runner{Root: t.TempDir(), Isolate: true}
	putIn(t, r.sharedDir(), "library-another/x", "")
	putIn(t, r.sharedDir(), "sqlite-before/go.mod", strings.Replace(sqliteMod, "modernc.org/sqlite v1.", "modernc.org/sqlite v1.0", 1))
	putIn(t, r.sharedDir(), "sqlite-before/mod/cache/download/x", "")
	r.SetSharedGo(SharedGo{Bx: "/i/bx", MemFree: func() int64 { return 1 }}) // too little for what nobody waits for
	r.builds.shared.fill = func(name, temp string) error {
		if err := filled(name); err != nil {
			return err
		}
		if strings.HasPrefix(name, "sqlite-") && !strings.Contains(name, "/") {
			putIn(t, temp, "go.mod", sqliteMod)
			putIn(t, temp, "mod/cache/download/x", "")
		}
		return nil
	}
	r.StartSharedGo(time.Hour)
	t.Cleanup(r.StopSharedGo)
	return r
}

// After an update of Go every tile that starts would compile Go's library.
// One of them has it made for all, once, whatever memory is free, and no other
// build goes on before it is there. SQLite's part is waited for by the tiles
// that name it, and by them alone. A version that none of them names isn't
// compiled while they wait.
func TestBuildsWaitForTheSharedCaches(t *testing.T) {
	const each = 8
	var mu sync.Mutex
	var made []string
	left := make(chan struct{}) // closed when the tiles without SQLite are through
	r := afterAnUpdate(t, func(name string) error {
		if strings.Contains(name, sharedBuilt) { // the last part: nobody but SQLite's tiles waits for it
			select {
			case <-left:
			case <-time.After(time.Minute):
				t.Error("tiles without SQLite wait until it is compiled")
			}
		}
		mu.Lock()
		defer mu.Unlock()
		made = append(made, strings.SplitN(name, "-", 2)[0]+map[bool]string{true: "'s packages"}[strings.Contains(name, "/")])
		return nil
	})
	sqlite := deps.RequireLines([]byte(sqliteMod))
	var plain, all sync.WaitGroup
	for i := range 2 * each {
		needs, done := []string(nil), []*sync.WaitGroup{&all, &plain}
		if i%2 == 0 {
			needs, done = sqlite, done[:1]
		}
		for _, w := range done {
			w.Add(1)
		}
		go func() {
			r.awaitShared(needs)
			if r.lacks(needs) {
				t.Errorf("a build that needs %d modules goes on without what it lacks", len(needs))
			}
			for _, w := range done {
				w.Done()
			}
		}()
	}
	plain.Wait()
	close(left)
	all.Wait()
	if want := []string{"library", "sqlite", "sqlite's packages"}; !slices.Equal(made, want) {
		t.Errorf("made: %q, want each once: %q", made, want)
	}
	if ents, _ := os.ReadDir(r.sharedDir()); len(ents) != 3 { // the library, and two versions of SQLite
		t.Errorf("what another Go compiled is still there: %v", ents)
	}
}

// What can't be made is tried once, and nobody waits for it after that. A
// build waits for a while, not for ever, and not at all where nothing makes
// shared caches.
func TestNobodyWaitsInVain(t *testing.T) {
	var tries atomic.Int32
	r := afterAnUpdate(t, func(string) error { tries.Add(1); return errors.New("no room") })
	var all sync.WaitGroup
	for range 8 {
		all.Add(1)
		go func() { defer all.Done(); r.awaitShared(nil) }()
	}
	all.Wait()
	if n := tries.Load(); n != 1 {
		t.Errorf("tried %d times", n)
	}

	was := sharedWait
	defer func() { sharedWait = was }()
	sharedWait = time.Millisecond
	tries.Store(0)
	r.builds.shared.making.Lock() // (another is at it, and takes its time)
	r.awaitShared(nil)
	r.builds.shared.making.Unlock()

	sharedWait = time.Hour
	r = &Runner{Root: t.TempDir(), Isolate: true}
	r.SetSharedGo(SharedGo{Bx: "/i/bx"})
	if !r.lacks(nil) {
		t.Fatal("the premise: there is no library")
	}
	r.awaitShared(nil)
	if tries.Load() != 0 {
		t.Error("it was tried again")
	}
}

// Every build that runs asks for room.
func TestABuildAsksForRoom(t *testing.T) {
	plainGo(t)
	was := buildTurns
	defer func() { buildTurns = was }()
	turns, asked := struct{ all, heavy chan struct{} }{make(chan struct{}, 4), make(chan struct{}, 1)}, 0
	buildTurns = func() struct{ all, heavy chan struct{} } { asked++; return turns }
	r := tilesThatRequire(t, map[string]string{"x": "", "y": "\nrequire example.com/y v1.0.0\n"})
	for i, name := range []string{"x", "y"} {
		_, mod := goCaches(r.Root, "apps/"+name)
		putIn(t, mod, "../mod", "") // where its modules belong: no build gets as far as its sandbox, here is none
		if _, err := r.build(r.tile(t, name)); err == nil || asked != i+1 {
			t.Errorf("apps/%s: %v, room was asked for %d times", name, err, asked-i)
		}
	}
	if len(turns.all)+len(turns.heavy) != 0 {
		t.Error("a build that is over still has its room")
	}
}

// Builds take turns by the machine's memory, and heavy ones the room of three.
func TestBuildRoom(t *testing.T) {
	was := buildTurns
	defer func() { buildTurns = was }()
	for _, c := range []struct{ all, heavy int }{{2, 1}, {4, 1}, {8, 2}} {
		turns := struct{ all, heavy chan struct{} }{make(chan struct{}, c.all), make(chan struct{}, c.heavy)}
		buildTurns = func() struct{ all, heavy chan struct{} } { return turns }
		var mu sync.Mutex
		var now, most int
		var all sync.WaitGroup
		for i := range 60 {
			heavy, room := i%3 == 0, 1
			if heavy {
				room = min(3, c.all)
			}
			all.Add(1)
			go func() {
				defer all.Done()
				done := buildRoom(heavy)
				mu.Lock()
				now += room
				most = max(most, now)
				mu.Unlock()
				time.Sleep(time.Millisecond) // (long enough for others to come, were they let in)
				mu.Lock()
				now -= room
				mu.Unlock()
				done()
			}()
		}
		all.Wait()
		if most > c.all || len(turns.all)+len(turns.heavy) != 0 {
			t.Errorf("room for %d: %d was taken at once, and %d left at the end", c.all, most, len(turns.all))
		}
	}
	for _, c := range []struct {
		cpus       int
		mem        int64
		all, heavy int
	}{{2, 1966 << 20, 4, 1}, {4, 3914 << 20, 8, 2}, {1, 960 << 20, 2, 1}, {1, 480 << 20, 2, 1}, {2, 64 << 30, 4, 1}, {32, 4 << 30, 8, 2}, {16, 64 << 30, 32, 8}, {192, 755 << 30, 384, 96}} {
		if all, heavy := roomFor(c.cpus, c.mem); all != c.all || heavy != c.heavy {
			t.Errorf("%d processors, %d MB: %d and %d heavy, want %d and %d", c.cpus, c.mem>>20, all, heavy, c.all, c.heavy)
		} else if heavy*min(3, all) > all {
			t.Errorf("%d processors, %d MB: %d heavy builds don't fit into the room of %d", c.cpus, c.mem>>20, heavy, all)
		}
	}
}
