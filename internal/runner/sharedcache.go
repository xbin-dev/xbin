package runner

// sharedcache.go — the server's shared Go caches: Go's own library compiled
// once for every tile, and SQLite's packages in the version that
// docs/resources.md names, with their sources. A tile's first build is then
// its own code and nothing else (gocaches.go says how builds use them).
//
//	.xbin/cache/go-shared/
//	  library-<go>/        a Go build cache with Go's library
//	  sqlite-<version>/    one version of SQLite
//	    go.mod, go.sum     what it is made from; <version> is their hash
//	    mod/               its sources: a module cache
//	    go-build-<go>/     what they compile to: a build cache beside the library's
//
// <go> stands for the Go that builds (goID). xbind makes what is missing in the
// background: the library after its start, SQLite's part once a tile that it
// compiled names that version, and looks again after each build, for the host's
// Go can become another one while it runs. A build that begins with an empty
// cache doesn't wait for the background: it has made what it needs of them,
// before all else (awaitShared). Each part is made in a directory of its own, by
// a confined run that is given nothing of the workspace, and takes its name when
// it is whole and on the drive. It is never written again, and no build is given
// more than a read-only view of it. What another Go compiled goes once the new
// Go's is there. Where a part can't be made (no network for SQLite's sources, no
// room), and where the operator has set something for Go itself, builds go on
// with the tile's own caches, as they did before there were any.
//
// A tile whose go.mod files require SQLite's modules and nothing else has no
// copies of them: it counts on these. So sources stay whatever happens to Go,
// and a version stays when a later xbind names another one, or such a tile
// couldn't be built any more on a server without a network, and would compile
// SQLite again on any.
//
// What is in them comes from the host's Go and from the modules that
// sqlite/go.sum.txt has the sums of, both the same whoever builds: a tile
// takes nothing of another tile's from here.

import (
	"cmp"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/cgroup"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/deps"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/util"
)

//go:embed sqlite/go.mod.txt
var sqliteMod string

//go:embed sqlite/go.sum.txt
var sqliteSum string

// sqliteName is the directory of the SQLite that this xbind names.
func sqliteName() string { return "sqlite-" + hashOf([]byte(sqliteMod + "\n" + sqliteSum))[:12] }

// namesSQLite reports whether needs, what a build's go.mod files require, has
// the version of SQLite that is among requires.
func namesSQLite(needs, requires []string) bool {
	return slices.ContainsFunc(needs, func(m string) bool {
		return strings.HasPrefix(m, "modernc.org/sqlite ") && slices.Contains(requires, m)
	})
}

// SharedGo is what boot tells the runner about the shared Go caches.
type SharedGo struct {
	// Bx is the bx that a build runs as its cache helper (internal/gocache),
	// the one beside xbind. "": nothing is compiled for all tiles.
	Bx string
	// MemFree is the memory that can still be had, bytes. nil: nobody knows.
	MemFree func() int64
}

// shared is the shared caches' state.
type shared struct {
	SharedGo
	sqlite atomic.Bool     // a tile that was built names SQLite in the version of sqliteMod
	asked  chan time.Time  // a build has ended: is what it could have used there now?
	ctx    context.Context // ends as xbind stops; nil: nothing makes them here
	stop   context.CancelFunc
	over   chan struct{}                 // closed once what makes them has ended
	what   []string                      // the packages of the library; nil: libraryParts (tests take less)
	fill   func(name, temp string) error // stands in for what fills one, in tests

	making sync.Mutex           // one at a time makes them: the background, or a build that waits for them
	hurry  atomic.Bool          // a build waits (awaitShared); set under making, as what follows
	spare  func() bool          // …and has a program to go on with
	failed map[string]time.Time // what couldn't be made at the last try, and when that was
}

// tooLittleMemory is why something isn't compiled now.
type tooLittleMemory struct{ free, takes int64 }

func (m tooLittleMemory) Error() string {
	return fmt.Sprintf("%d MB of memory are free, it waits for %d", m.free>>20, m.takes>>20)
}

// shortOf is a tooLittleMemory where less than takes can still be had, else nil.
func (s *shared) shortOf(takes int64) error {
	if s.MemFree != nil {
		if free := s.MemFree(); free > 0 && free < takes { // (0: nobody knows)
			return tooLittleMemory{free, takes}
		}
	}
	return nil
}

// askShared has made what is missing of the shared caches for a build whose
// go.mod files require needs. SQLite's part is wanted from the first tile on
// that names its version: many servers have none.
func (r *Runner) askShared(needs []string) {
	s := &r.builds.shared
	if namesSQLite(needs, deps.RequireLines([]byte(sqliteMod))) {
		s.sqlite.Store(true)
	}
	select {
	case s.asked <- time.Now():
	default: // it is told already, or nothing makes them here
	}
}

// sharedSQLite is one version of SQLite that is there.
type sharedSQLite struct {
	name     string   // its directory
	requires []string // the modules it holds, as deps.Work.Reads names them
	modules  string   // their sources: a module cache
	packages string   // what they compile to, "" while that is missing for the Go that builds
}

// downloads is the part of its module cache that is a GOPROXY.
func (s sharedSQLite) downloads() string { return filepath.Join(s.modules, "cache", "download") }

// SetSharedGo installs what boot knows, before any build.
func (r *Runner) SetSharedGo(s SharedGo) { r.builds.shared.SharedGo = s }

// sharedDir holds them.
func (r *Runner) sharedDir() string { return filepath.Join(r.Root, ".xbin", "cache", "go-shared") }

// sharedLibrary is where Go's library is, compiled by the Go that id names.
func (r *Runner) sharedLibrary(id string) string { return filepath.Join(r.sharedDir(), "library-"+id) }

// sharing reports whether builds take anything from shared caches here.
func sharing() bool { return confine.Isolated() && os.Getenv("XBIN_GO_CACHE") != "own" }

// sharedGoMin is the oldest Go whose compiled packages are shared, 1.<this>:
// SQLite's version needs it. (The installer sees to a later one.)
const sharedGoMin = 26

// sharedGo names the Go that builds. ok false: nothing is compiled for all
// tiles here.
func (r *Runner) sharedGo() (id string, ok bool) {
	tc, err := hostToolchain()
	if err != nil || r.builds.shared.Bx == "" || !sharing() || goSettings() || !goAtLeast(tc.version, sharedGoMin) {
		return "", false
	}
	id, err = goID()
	return id, err == nil
}

// goAtLeast reports whether version, a toolchain's GOVERSION, is Go 1.minor
// or a later one. A development build says no version that counts.
func goAtLeast(version string, minor int) bool {
	rest, ok := strings.CutPrefix(version, "go1.")
	if !ok {
		return false
	}
	end := strings.IndexFunc(rest, func(c rune) bool { return c < '0' || c > '9' })
	if end < 0 {
		end = len(rest)
	}
	n, err := strconv.Atoi(rest[:end])
	return err == nil && n >= minor
}

// openSQLite is each version of SQLite that is there, with what the Go that id
// names compiled of it.
func (r *Runner) openSQLite(id string) (out []sharedSQLite) {
	ents, _ := os.ReadDir(r.sharedDir())
	for _, e := range ents {
		dir := filepath.Join(r.sharedDir(), e.Name())
		mod, ok := readRegular(filepath.Join(dir, "go.mod"), 1<<20)
		s := sharedSQLite{name: e.Name(), requires: deps.RequireLines(mod), modules: filepath.Join(dir, "mod")}
		if !ok || !strings.HasPrefix(s.name, "sqlite-") || !realDir(s.downloads()) {
			continue
		}
		if at := filepath.Join(dir, sharedBuilt+id); realDir(at) {
			s.packages = at
		}
		out = append(out, s)
	}
	return out
}

// sharedBuilt begins the name of what a Go compiled of SQLite.
const sharedBuilt = "go-build-"

// When what is missing can't be made, it is tried again after this long, then
// after twice as long, and so on up to a day.
const sharedAgain = 10 * time.Minute

// StartSharedGo makes the shared caches in the background, delay after the
// start: the workspace's own first builds go before it.
func (r *Runner) StartSharedGo(delay time.Duration) {
	ctx, stop := context.WithCancel(context.Background())
	s := &r.builds.shared
	s.asked, s.ctx, s.stop, s.over = make(chan time.Time, 1), ctx, stop, make(chan struct{})
	go func() {
		defer close(s.over)
		again := sharedAgain
		for next := time.After(delay); ; {
			select {
			case <-ctx.Done():
				return
			case <-next:
			}
			next = s.asked // where all is there, or was made
			if err := r.aside(ctx, r.makeShared); err != nil && ctx.Err() == nil {
				slog.Info("go build: a shared cache is still missing, builds go on without it", "why", err, "again in", again)
				next, again = time.After(again), min(2*again, 24*time.Hour)
			}
		}
	}()
}

// buildStopWait is how long StopBuilds waits at most. (A variable for the tests.)
var buildStopWait = 5 * time.Second

// StopBuilds ends the builds and what StartSharedGo began: none begins any
// more. It waits for their go commands to be gone, for where one is left in
// xbind's cgroup systemd can't start the next xbind there, and tries again 15 s
// later. But for no longer than buildStopWait: a drive that is slow to take what was
// written must not hold up an xbind that stops.
func (r *Runner) StopBuilds() {
	b := &r.builds
	if b.shared.stop == nil {
		return
	}
	b.shared.stop()
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		<-b.shared.over
		b.under.Lock()
		defer b.under.Unlock()
	}()
	select {
	case <-gone:
	case <-time.After(buildStopWait):
	}
}

// sharedWait is how long a build waits for the shared caches at most, and how
// long one that is waited for may take: as long as a build. The library is there
// after half a minute, on a slow processor that others share after more than five,
// and who gives up compiles the same for itself. sharedShort is for what may never
// come: a download, and what the background is making, which a busy server gives
// little of its processors to. (Variables for the tests.)
var sharedWait, sharedShort = 20 * time.Minute, 5 * time.Minute

// patience is how long a build waits for who is making something now: another
// build, or the background.
func (s *shared) patience() time.Duration {
	if s.hurry.Load() {
		return sharedWait
	}
	return sharedShort
}

// awaitShared has made, and waits for, what of the shared caches a build would
// otherwise compile for itself, one that begins with an empty cache of its own
// and whose go.mod files require needs. After an update of Go that is every
// tile of the server at once, and as many compilers of Go's library as there
// are tiles need more memory than a small server has: builds were killed for
// it, and those tiles stayed down. So the first makes it for all, with all
// processors, and the others wait. What can't be made, or takes too long, each
// compiles for itself, as they did before there were any. errStopping: xbind
// stops meanwhile. tooLittleMemory: that is what is missing, and spare says that
// the tile has a program to go on with.
func (r *Runner) awaitShared(needs []string, spare func() bool) error {
	s := &r.builds.shared
	if s.ctx == nil {
		return nil
	}
	for began := time.Now(); r.lacks(needs) && time.Since(began) < sharedWait && s.ctx.Err() == nil; {
		if !s.making.TryLock() {
			if time.Since(began) > s.patience() {
				break
			}
			time.Sleep(200 * time.Millisecond) // and look again: what this one needs is there before the rest
			continue
		}
		leave, err := buildRoom(s.ctx.Done(), true)
		if err == nil {
			s.spare = spare
			s.hurry.Store(true)
			err = r.makeParts(s.ctx, func(requires []string, _ bool) bool { return namesSQLite(needs, requires) })
			s.hurry.Store(false)
			s.spare = nil
			leave()
		}
		s.making.Unlock()
		if errors.As(err, new(tooLittleMemory)) {
			return err
		}
		if err != nil && s.ctx.Err() == nil {
			slog.Info("go build: a tile compiles for itself what all could have", "why", err)
			break
		}
	}
	if s.ctx.Err() != nil {
		return errStopping
	}
	return nil
}

// lacks reports whether a build of needs would compile something for itself
// that all tiles can have.
func (r *Runner) lacks(needs []string) bool {
	id, ok := r.sharedGo()
	if !ok {
		return false
	}
	if !realDir(r.sharedLibrary(id)) {
		return true
	}
	there, compiled := false, false
	for _, s := range r.openSQLite(id) {
		if namesSQLite(needs, s.requires) {
			there, compiled = true, compiled || s.packages != ""
		}
	}
	return !compiled && (there || namesSQLite(needs, deps.RequireLines([]byte(sqliteMod))))
}

// makeShared makes what is missing of the shared caches, SQLite's part when a
// tile has asked for it, and removes what another Go compiled. nil: all that
// is wanted is there, or this server has none.
func (r *Runner) makeShared(ctx context.Context) error {
	s := &r.builds.shared
	s.making.Lock()
	defer s.making.Unlock()
	return r.makeParts(ctx, func(_ []string, sources bool) bool { return sources || s.sqlite.Load() })
}

// makeParts is makeShared for whoever has the turn (shared.making). wanted says
// which version of SQLite it is to compile, by the modules that it holds;
// sources: they are there.
func (r *Runner) makeParts(ctx context.Context, wanted func(requires []string, sources bool) bool) error {
	id, ok := r.sharedGo()
	if !ok {
		return nil
	}
	if err := os.MkdirAll(r.sharedDir(), 0o755); err != nil {
		return err
	}
	// one xbind at a time: a second one on the workspace, or one that is still
	// stopping, would have what is half made swept from under it
	lock, err := os.Open(r.sharedDir())
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); errors.Is(err, unix.EWOULDBLOCK) {
		return errors.New("another xbind is making them")
	}
	// (a sandbox that is just being started has the file open as well: closing it doesn't give the lock back)
	defer func() { _ = unix.Flock(int(lock.Fd()), unix.LOCK_UN) }()
	r.sweepShared("", func(n string) bool { return !strings.HasPrefix(n, sharedNew) }) // what a stop left half made

	library := filepath.Base(r.sharedLibrary(id))
	if !realDir(r.sharedLibrary(id)) {
		if err := r.makeOne(ctx, library, libraryMem, func(temp string) error { return r.makeLibrary(ctx, temp) }); err != nil {
			return fmt.Errorf("compiling Go's library once for all tiles: %w", err)
		}
	}
	r.sweepShared("", func(n string) bool { return !strings.HasPrefix(n, "library-") || n == library })

	var missing error
	named := func(s sharedSQLite) bool { return s.name == sqliteName() }
	if wanted(deps.RequireLines([]byte(sqliteMod)), false) && !slices.ContainsFunc(r.openSQLite(id), named) {
		if err := r.makeOne(ctx, sqliteName(), 0, func(temp string) error { return r.makeSources(ctx, temp) }); err != nil {
			missing = fmt.Errorf("having SQLite's sources once for all tiles: %w", err)
		}
	}
	for _, s := range r.openSQLite(id) { // the one of an xbind before too, for which no network is needed
		built := sharedBuilt + id
		if s.packages == "" {
			if !wanted(s.requires, true) {
				continue
			}
			if err := r.makeOne(ctx, filepath.Join(s.name, built), modulesMem, func(temp string) error { return r.makePackages(ctx, temp, id, s) }); err != nil {
				missing = errors.Join(missing, fmt.Errorf("compiling %s once for all tiles: %w", s.name, err))
				continue
			}
		}
		r.sweepShared(s.name, func(n string) bool { return !strings.HasPrefix(n, sharedBuilt) || n == built })
	}
	return missing
}

// sharedNew begins the name of one that is being made.
const sharedNew = ".new-"

// sharedDisk is the room on the drive below which none is made: they take
// about 0.6 GB.
const sharedDisk = 3 << 30

// makeOne makes the shared cache name: fill does so in a new directory, temp,
// which then takes the name. mem is the memory that it takes. The background
// waits until there is half as much again; a build that waits for it doesn't,
// unless it can do without: it would take as much for itself, and as much of the
// drive.
func (r *Runner) makeOne(ctx context.Context, name string, mem int64, fill func(temp string) error) error {
	s := &r.builds.shared
	if at, ok := s.failed[name]; ok && s.hurry.Load() && time.Since(at) < sharedAgain {
		return errors.New("it couldn't be made a while ago")
	}
	if !s.hurry.Load() {
		mem += mem / 2
	}
	if short := s.shortOf(mem); short != nil && (!s.hurry.Load() || s.spare()) {
		return short
	}
	dir := r.sharedDir()
	var fs unix.Statfs_t
	if err := unix.Statfs(dir, &fs); err == nil && !s.hurry.Load() && int64(fs.Bavail)*int64(fs.Bsize) < sharedDisk {
		return fmt.Errorf("%d MB are free on the drive, it waits for %d", int64(fs.Bavail)*int64(fs.Bsize)>>20, sharedDisk>>20)
	}
	temp := sharedNew + util.RandomToken(6)
	tmp := filepath.Join(dir, temp)
	if err := os.Mkdir(tmp, 0o755); err != nil {
		return err
	}
	defer func() {
		if ctx.Err() == nil { // xbind that stops doesn't wait for it: the next start sweeps
			_ = os.RemoveAll(tmp)
		}
	}()
	began := time.Now()
	if s.fill != nil {
		fill = func(temp string) error { return s.fill(name, tmp) }
	}
	if err := fill(temp); err != nil {
		if s.failed == nil {
			s.failed = map[string]time.Time{}
		}
		if ctx.Err() == nil { // (one that was ended didn't fail)
			s.failed[name] = time.Now()
		}
		return err
	}
	for _, d := range []string{"tmp", "src"} { // what it was made with
		if err := os.RemoveAll(filepath.Join(tmp, d)); err != nil {
			return err
		}
	}
	// whole and on the drive before it has the name that says so: it is never
	// looked over again
	f, err := os.Open(tmp)
	if err != nil {
		return err
	}
	err = unix.Syncfs(int(f.Fd()))
	f.Close()
	if err != nil {
		return fmt.Errorf("syncfs: %w", err)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	to := filepath.Join(dir, name)
	_ = os.RemoveAll(to) // (one that somebody deleted a part of: openSQLite took it for none)
	if err := os.Rename(tmp, to); err != nil {
		return err
	}
	slog.Info("go build: made once for all tiles", "cache", name, "took", time.Since(began).Round(time.Second))
	return nil
}

// libraryParts are what of Go's own library is compiled for all, and what these
// need comes with them: what programs are made of that serve people and ask
// others. What is left out is for work on Go code itself (go/types, debug/…), for
// tests and for measuring, a third of the time that all of it takes, while every
// tile of the server may be waiting. One that uses some of it compiles that for
// itself. (Go 1.26 has all of them.)
var libraryParts = strings.Fields(`archive/tar archive/zip compress/bzip2 container/heap container/ring crypto/pbkdf2
	database/sql embed encoding/ascii85 encoding/csv encoding/xml flag hash/crc64 hash/fnv hash/maphash html/template
	image/gif image/jpeg image/png io/ioutil log/slog math/cmplx net/http/cookiejar net/http/httputil net/mail net/smtp
	os/exec os/signal runtime/debug runtime/metrics structs text/scanner text/tabwriter time/tzdata`)

// makeLibrary compiles Go's library into the build cache temp.
func (r *Runner) makeLibrary(ctx context.Context, temp string) error {
	tmp := filepath.Join(r.sharedDir(), temp)
	what := r.builds.shared.what
	if what == nil {
		what = libraryParts
	}
	procs := min(runtime.NumCPU(), 16) // in the background as well: builds wait for it

	return r.runShared(ctx, tmp, procs, confine.Cmd{Argv: append([]string{"build"}, what...), Dir: tmp}, // bind-ok: a directory xbind made under .xbin/cache/go-shared
		"GOCACHE="+tmp, "GOWORK=off", "GOPROXY=off", "GOMODCACHE="+modulesPath)
}

// makeSources has SQLite's modules downloaded and unpacked into temp/mod: those
// that its packages come from, which the go command finds as it lists them.
func (r *Runner) makeSources(ctx context.Context, temp string) error {
	tc, err := hostToolchain()
	if err != nil {
		return err
	}
	tmp := filepath.Join(r.sharedDir(), temp)
	modules := filepath.Join(tmp, "mod")
	if err := os.Mkdir(modules, 0o755); err != nil {
		return err
	}
	for name, text := range map[string]string{"go.mod": sqliteMod, "go.sum": sqliteSum} {
		if err := os.WriteFile(filepath.Join(tmp, name), []byte(text), 0o644); err != nil {
			return err
		}
	}
	proxy := tc.goproxy
	cmd := confine.Cmd{Argv: []string{"list", "-deps"}, Net: buildNet(), Binds: []sandbox.Bind{confine.At(modules, modulesPath, false)}} // bind-ok: a directory xbind made under .xbin/cache/go-shared
	if tc.download != "" {
		cmd.Binds = append(cmd.Binds, confine.RO(tc.download)) // bind-ok: the host's module download cache
		proxy = fileURL(tc.download) + "," + proxy
	}
	return r.runSQLite(ctx, tmp, []byte(sqliteMod), []byte(sqliteSum), cmd, "GOCACHE=/tmp/go-build", "GOMODCACHE="+modulesPath, "GOPROXY="+proxy)
}

// makePackages compiles the packages of s into the build cache temp, by the Go
// that id names.
func (r *Runner) makePackages(ctx context.Context, temp, id string, s sharedSQLite) error {
	tmp := filepath.Join(r.sharedDir(), temp)
	mod, ok1 := readRegular(filepath.Join(r.sharedDir(), s.name, "go.mod"), 1<<20)
	sum, ok2 := readRegular(filepath.Join(r.sharedDir(), s.name, "go.sum"), 1<<20)
	if !ok1 || !ok2 {
		return errors.New("what it is made from can't be read")
	}
	u := cacheUse{constant: true, library: r.sharedLibrary(id), helper: r.builds.shared.Bx, sqlite: s}
	cmd := confine.Cmd{Argv: []string{"build", "-buildvcs=false"},
		Binds: append(u.binds(), confine.RW(tmp), confine.At(s.modules, modulesPath, true))} // bind-ok: a directory xbind made under .xbin/cache/go-shared, and a shared module cache there
	return r.runSQLite(ctx, tmp, mod, sum, cmd, u.env(tmp, "", "off")...)
}

// runSQLite runs the go command cmd on a module that uses SQLite and nothing
// else, as a tile that does is built: in a go.work of its own and with its
// modules at modulesPath, or the keys of what is compiled would be others.
func (r *Runner) runSQLite(ctx context.Context, tmp string, mod, sum []byte, cmd confine.Cmd, env ...string) error {
	src := filepath.Join(tmp, "src")
	if err := os.MkdirAll(filepath.Join(src, "m"), 0o755); err != nil {
		return err
	}
	for name, text := range map[string][]byte{
		"go.work":  fmt.Appendf(nil, "go %s\n\nuse ./m\n", cmp.Or(deps.WorkGoLine(mod), "1.24")), // (a go.mod's go line reads the same)
		"m/go.mod": mod,
		"m/go.sum": sum,
		"m/m.go":   []byte("package sqlite\n\nimport _ \"modernc.org/sqlite\"\n"),
	} {
		if err := os.WriteFile(filepath.Join(src, name), text, 0o644); err != nil {
			return err
		}
	}
	cmd.Argv = append(cmd.Argv, ".")
	cmd.Dir = filepath.Join(src, "m")              // bind-ok: a directory xbind made under .xbin/cache/go-shared
	cmd.Binds = append(cmd.Binds, confine.RW(src)) // bind-ok: the same
	procs := max(1, min(runtime.NumCPU()/2, 8))
	if r.builds.shared.hurry.Load() {
		procs = min(runtime.NumCPU(), 16)
	}
	return r.runShared(ctx, tmp, procs, cmd, append(env, "GOWORK="+filepath.Join(src, "go.work"))...)
}

// sharedMem is what each compiler of a shared cache holds its memory to:
// SQLite's largest package takes 770 MB otherwise.
const sharedMem = 600 << 20

// behind runs a program that gives way to all others: what it takes of the
// processors nobody else wants, and where memory runs out it goes first. (A
// variable for the tests, which have a busy machine to share.)
var behind = `{ echo 1000 >/proc/self/oom_score_adj; } 2>/dev/null; exec nice -n 19 "$0" "$@"`

// runShared runs the go command cmd on procs processors, as those of tiles'
// builds are run but for what it is given: nothing of the workspace. tmp is on
// the drive, where the go command keeps what it works on: a sandbox's own is
// memory.
func (r *Runner) runShared(ctx context.Context, tmp string, procs int, cmd confine.Cmd, env ...string) error {
	tc, err := hostToolchain()
	if err != nil {
		return err
	}
	work := filepath.Join(tmp, "tmp")
	if err := os.Mkdir(work, 0o755); err != nil {
		return err
	}
	how, weight, limit := behind, int64(1), time.Hour
	if r.builds.shared.hurry.Load() { // …and not behind them where a build has it made
		how, weight, limit = `exec "$0" "$@"`, 0, sharedWait
		if cmd.Net != confine.NetNone {
			limit = sharedShort
		}
	}
	at := strconv.Itoa(procs)
	cmd.Argv = append([]string{"sh", "-c", how, tc.gobin, cmd.Argv[0], "-p", at}, cmd.Argv[1:]...)
	cmd.Binds = append(cmd.Binds, confine.RO(tc.goroot), confine.RW(work)) // bind-ok: the host's Go toolchain, and a directory of xbind's
	cmd.Env = append(goEnv(tc), append(env, "GOTMPDIR="+work, "GOMAXPROCS="+at, "GOMEMLIMIT="+strconv.Itoa(sharedMem))...)
	cmd.Timeout, cmd.MaxOutput, cmd.Truncate = limit, buildOutputMax, true
	if cg := r.Cgroup; cg.Enabled() {
		dir, leaf, err := cg.Prepare("go-shared", cgroup.Limits{CPUWeight: weight, MemMax: int64(procs)*sharedMem + 1<<30, MemHigh: -1, PidsMax: 2048})
		if err != nil {
			return err
		}
		if dir != nil {
			cmd.Cgroup = dir
			defer func() {
				_ = dir.Close()
				_ = cg.Kill(leaf)
				cg.Remove(leaf)
			}()
		}
	}
	res, err := confine.Run(ctx, cmd)
	if _, ok := confine.ExitCode(err); ok {
		lines := strings.Split(strings.TrimSpace(string(res.Stderr)), "\n")
		return errors.New(strings.Join(lines[max(0, len(lines)-3):], " / "))
	}
	return err
}

// sweepShared removes what is in the directory sub of the shared caches and
// keep doesn't hold on to. Builds are only ever given what the Go that builds
// now compiled (goID), so none has what another left.
func (r *Runner) sweepShared(sub string, keep func(name string) bool) {
	dir := filepath.Join(r.sharedDir(), sub)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		if !keep(e.Name()) {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
}

func fileURL(p string) string { return (&url.URL{Scheme: "file", Path: p}).String() }

// buildNet is the network a build has.
func buildNet() confine.Net {
	if os.Getenv("XBIN_BUILD_NET") == "host" {
		return confine.NetHost
	}
	return confine.NetInternet
}
