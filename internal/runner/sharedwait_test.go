package runner

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/unix"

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
	t.Cleanup(r.StopBuilds)
	return r
}

// noProgram: the tile that is built has none to go on with.
func noProgram() bool { return false }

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
			if err := r.awaitShared(needs, noProgram); err != nil || r.lacks(needs) {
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
		go func() { defer all.Done(); _ = r.awaitShared(nil, noProgram) }()
	}
	all.Wait()
	if n := tries.Load(); n != 1 {
		t.Errorf("tried %d times", n)
	}

	was, short := sharedWait, sharedShort
	defer func() { sharedWait, sharedShort = was, short }()
	tries.Store(0)
	r.builds.shared.making.Lock() // (another is at it, and takes its time)
	for _, hurry := range []bool{false, true} {
		r.builds.shared.hurry.Store(hurry) // the background, or for a build
		sharedWait, sharedShort = was, short
		if long := r.builds.shared.patience() > short; long != hurry {
			t.Errorf("for a build: %v, waited for longer: %v", hurry, long)
		}
		sharedWait, sharedShort = time.Hour, time.Millisecond
		if hurry {
			sharedWait = time.Millisecond
		}
		_ = r.awaitShared(nil, noProgram)
	}
	r.builds.shared.hurry.Store(false)
	r.builds.shared.making.Unlock()
	sharedWait, sharedShort = time.Hour, time.Hour
	r = &Runner{Root: t.TempDir(), Isolate: true}
	r.SetSharedGo(SharedGo{Bx: "/i/bx"})
	if !r.lacks(nil) {
		t.Fatal("the premise: there is no library")
	}
	_ = r.awaitShared(nil, noProgram)
	if tries.Load() != 0 {
		t.Error("it was tried again")
	}
}

// Where memory is short nothing is made for a tile that has a program to go on
// with, and it is told so: it isn't to compile the same for itself a moment later,
// when there is a little more. (Memory is short for all of these.)
func TestNothingIsMadeForWantOfMemory(t *testing.T) {
	made := 0
	r := afterAnUpdate(t, func(string) error { made++; return nil })
	if err := r.awaitShared(nil, func() bool { return true }); !errors.As(err, new(tooLittleMemory)) || made != 0 {
		t.Errorf("a tile with a program: %v, %d parts were made", err, made)
	}
	if err := r.awaitShared(nil, noProgram); err != nil || made != 1 {
		t.Errorf("a tile without one: %v, %d parts were made", err, made)
	}
}

// A sandbox that is just being started has xbind's open files for a moment, the
// one that the lock is on too. Who comes next doesn't take that for another xbind
// and compile for itself.
func TestTheSharedCachesAreFreeOnceMade(t *testing.T) {
	var dir string
	held := 0
	r := afterAnUpdate(t, func(string) error {
		fds, err := os.ReadDir("/proc/self/fd")
		for _, fd := range fds {
			if at, _ := os.Readlink("/proc/self/fd/" + fd.Name()); at != dir {
				continue
			}
			n, _ := strconv.Atoi(fd.Name())
			if n, err = unix.Dup(n); err == nil { // as a fork has it
				held++
				t.Cleanup(func() { unix.Close(n) })
			}
		}
		return err
	})
	dir, _ = filepath.EvalSymlinks(r.sharedDir())
	for _, needs := range [][]string{nil, deps.RequireLines([]byte(sqliteMod))} {
		if err := r.awaitShared(needs, noProgram); err != nil || r.lacks(needs) {
			t.Errorf("a build that needs %d modules goes on without what it lacks: %v", len(needs), err)
		}
	}
	if held == 0 {
		t.Error("the premise: nobody has the lock's file open")
	}
}

// Once xbind stops no build goes on, whatever it waits for, and none begins. Who
// stops them waits until those that run are gone, as what makes a shared cache
// is.
func TestNoBuildOutlivesXbind(t *testing.T) {
	was, long := buildTurns, buildStopWait
	defer func() { buildTurns, buildStopWait = was, long }()
	turns := struct{ all, heavy chan struct{} }{make(chan struct{}, 2), make(chan struct{}, 1)}
	buildTurns = func() struct{ all, heavy chan struct{} } { return turns }
	buildStopWait = time.Hour
	began := make(chan struct{})
	r := afterAnUpdate(t, func(string) error { close(began); return errors.New("cut off") })
	stopping := r.builds.ctx()
	r.builds.shared.fill = func(name, _ string) error { close(began); <-stopping.Done(); return stopping.Err() }

	tiles := tilesThatRequire(t, map[string]string{"x": ""})
	const each = 8
	ends := make(chan error, 3*each)
	for range each {
		go func() { ends <- r.awaitShared(nil, noProgram) }() // one makes the library, the others wait for it
	}
	<-began
	for i := range each {
		go func() {
			_, err := buildRoom(stopping.Done(), i%2 == 0) // the maker has all the room there is
			ends <- err
		}()
	}
	r.builds.under.RLock() // one that is under way
	stopped := make(chan struct{})
	go func() { r.StopBuilds(); close(stopped) }()
	for late := time.Now().Add(time.Minute); r.builds.under.TryRLock(); time.Sleep(time.Millisecond) {
		r.builds.under.RUnlock() // (it can be had by another until StopBuilds waits for it)
		if time.Now().After(late) {
			t.Fatal("nothing waits for the build that is under way")
		}
	}
	select {
	case <-stopped:
		t.Error("xbind has stopped, and a build is still under way")
	default:
	}
	r.builds.under.RUnlock()
	<-stopped
	for range 2 * each {
		if err := <-ends; !errors.Is(err, errStopping) {
			t.Errorf("a build that waited goes on: %v", err)
		}
	}
	if len(turns.all)+len(turns.heavy) != 0 {
		t.Error("builds that are gone still have their room")
	}

	r.Reg = tiles.Reg
	if err := r.runGoBuild(tiles.tile(t, "x"), "./backend", goBuild{}); !errors.Is(err, errStopping) {
		t.Errorf("a build begins: %v", err)
	}
}

// A build that was cut off leaves the tile's cache next to empty: the one after
// it waits for what is shared as the first one did. Once one went well there is
// all in it that the tile needs.
func TestABuildThatWasCutOffBeginsAnew(t *testing.T) {
	plainGo(t)
	r := tilesThatRequire(t, map[string]string{"x": ""})
	r.SetSharedGo(SharedGo{Bx: "/i/bx"})
	tried := 0
	r.builds.shared.fill = func(string, string) error { tried++; return errors.New("not here") }
	r.StartSharedGo(time.Hour)
	defer r.StopBuilds()
	gocache, mod := goCaches(r.Root, "apps/x")
	putIn(t, mod, "../mod", "") // no build gets as far as its sandbox: here is none
	putIn(t, gocache, "README", "")
	id, err := goID()
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range []struct {
		place modulesPlace
		waits int
	}{
		{modulesPlace{Go: "another", At: modulesPath, Full: true}, 1},
		{modulesPlace{Go: id, At: modulesPath}, 1},
		{modulesPlace{Go: id, At: modulesPath, Full: true}, 0},
		{modulesPlace{Go: id}, 0}, // an xbind before had filled it
	} {
		if err := c.place.write(gocache); err != nil {
			t.Fatal(err)
		}
		tried, r.builds.shared.failed = 0, nil
		if _, err := r.build(r.tile(t, "x")); err == nil || tried != c.waits {
			t.Errorf("%d: %v; the library was made %d times before the build, want %d", i, err, tried, c.waits)
		}
	}

	// one that asks for a newer Go than the server's own is built by another, to
	// which nothing of that is of use
	was := tcVal
	defer func() { tcVal = was }()
	tcVal.newer = &toolchain{gobin: "/newer/bin/go", goroot: "/newer", version: "go1.999.1"}
	putIn(t, r.Root, "apps/x/go.mod", "module x\n\ngo 1.999\n")
	if err := (modulesPlace{Go: id, At: modulesPath}).write(gocache); err != nil {
		t.Fatal(err)
	}
	tried, r.builds.shared.failed = 0, nil
	if _, err := r.build(r.tile(t, "x")); err == nil || tried != 0 {
		t.Errorf("built by another Go: %v; the library was made %d times before", err, tried)
	}
}

// The names of what is compiled for all are packages of this Go.
func TestLibraryParts(t *testing.T) {
	tc, err := hostToolchain()
	if err != nil {
		t.Skip("no go command:", err)
	}
	cmd := exec.Command(tc.gobin, append([]string{"list", "-deps"}, libraryParts...)...)
	cmd.Env, cmd.Dir = append(os.Environ(), "GOWORK=off", "GOFLAGS="), t.TempDir()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	has := strings.Fields(string(out))
	for _, p := range []string{"net/http", "encoding/json", "crypto/tls", "html/template", "database/sql", "os/exec", "log/slog", "image/png", "regexp"} {
		if !slices.Contains(has, p) {
			t.Errorf("%s isn't among them", p)
		}
	}
}

// What a build has to compile itself, which says what room it takes: SQLite as
// well where only its sources are there for all.
func TestWhatABuildCompiles(t *testing.T) {
	there := sharedSQLite{name: "sqlite-1", packages: "/s/go-build-1"}
	for _, c := range []struct {
		use              cacheUse
		needs            []string
		modules, library bool
	}{
		{cacheUse{}, nil, false, true},
		{cacheUse{library: "/l"}, nil, false, false},
		{cacheUse{library: "/l"}, []string{"example.com/y v1"}, true, false},
		{cacheUse{library: "/l", sqlite: there}, []string{"a", "b"}, true, false}, // more than SQLite's
		{cacheUse{library: "/l", sqlite: there, sources: true}, []string{"a"}, false, false},
		{cacheUse{library: "/l", sqlite: sharedSQLite{name: "sqlite-1"}, sources: true}, []string{"a"}, true, false},
	} {
		if modules, library := c.use.compiles(c.needs); modules != c.modules || library != c.library {
			t.Errorf("%+v: modules %v, Go's library %v", c, modules, library)
		}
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
// As many heavy ones as there can be fit in at once, and none waits for one that
// holds its room for too long.
func TestBuildRoom(t *testing.T) {
	was, long := buildTurns, roomTime
	defer func() { buildTurns, roomTime = was, long }()
	for _, c := range []struct{ all, heavy int }{{2, 1}, {4, 1}, {8, 2}, {32, 8}} {
		turns := struct{ all, heavy chan struct{} }{make(chan struct{}, c.all), make(chan struct{}, c.heavy)}
		buildTurns = func() struct{ all, heavy chan struct{} } { return turns }
		roomTime = time.Hour
		room := func(heavy bool) func() {
			done, err := buildRoom(nil, heavy)
			if err != nil {
				t.Error(err)
			}
			return done
		}
		take := func(n int, heavy bool, want int) {
			t.Helper()
			var done []func()
			for range n {
				done = append(done, room(heavy))
			}
			if len(turns.all) != want {
				t.Errorf("room for %d: %d builds took %d", c.all, n, len(turns.all))
			}
			for _, f := range done {
				f()
			}
			if len(turns.all)+len(turns.heavy) != 0 {
				t.Errorf("room for %d: %d are left at the end", c.all, len(turns.all))
			}
		}
		take(c.all, false, c.all)
		take(c.heavy, true, c.heavy*min(3, c.all))

		var all sync.WaitGroup // a mixed crowd gets through
		for i := range 60 {
			all.Add(1)
			go func() { defer all.Done(); room(i%3 == 0)() }()
		}
		all.Wait()

		roomTime = time.Millisecond
		all.Go(func() {
			var late []func()
			for i := range 2 * c.all { // more than fit, and none ends
				late = append(late, room(i%3 == 0))
			}
			for _, f := range late {
				f()
			}
		})
		through := make(chan struct{})
		go func() { all.Wait(); close(through) }()
		select {
		case <-through:
		case <-time.After(time.Minute):
			t.Fatalf("room for %d: builds that take long keep it from all others", c.all)
		}
		if len(turns.all)+len(turns.heavy) != 0 {
			t.Errorf("room for %d: %d are left after builds that took long", c.all, len(turns.all))
		}
	}
	for _, c := range []struct {
		cpus       int
		mem        int64
		all, heavy int
	}{{2, 1966 << 20, 4, 1}, {4, 3914 << 20, 8, 2}, {1, 960 << 20, 2, 1}, {1, 480 << 20, 2, 1}, {2, 64 << 30, 4, 1}, {32, 4 << 30, 8, 2}, {16, 64 << 30, 32, 8}, {192, 755 << 30, 384, 96}, {8, 0, 16, 4}} {
		if all, heavy := roomFor(c.cpus, c.mem); all != c.all || heavy != c.heavy {
			t.Errorf("%d processors, %d MB: %d and %d heavy, want %d and %d", c.cpus, c.mem>>20, all, heavy, c.all, c.heavy)
		} else if heavy*min(3, all) > all {
			t.Errorf("%d processors, %d MB: %d heavy builds don't fit into the room of %d", c.cpus, c.mem>>20, heavy, all)
		}
	}
}
