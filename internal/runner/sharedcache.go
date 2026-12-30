package runner

// sharedcache.go — the server's shared Go caches: Go's own library compiled
// once for every tile, and SQLite's packages in the version that
// docs/resources.md names, with their sources. A tile's first build is then
// its own code and nothing else (gocaches.go says how builds use them).
//
//	.xbin/cache/go-shared/library-<id>/          a Go build cache
//	.xbin/cache/go-shared/sqlite-<id>/go-build/  another, on top of it
//	                                  mod/       the modules it is made from
//
// xbind makes what is missing in the background, after its start, for the Go
// that builds and the operator's settings for it, which <id> stands for. Each
// is made in a directory of its own, by a confined run that is given nothing
// of the workspace, and takes its name when it is whole and on the drive. It
// is never written again, and no build is given more than a read-only view of
// it. Those of another Go go once the new ones are there. Until then, and
// where one can't be made (no network for SQLite's sources, no room), builds
// go on with the tile's own caches alone, as they did before there were any.
//
// What is in them comes from the host's Go and from the modules that
// sqlite/go.sum.txt has the sums of, both the same whoever builds: a tile
// takes nothing of another tile's from here.

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/cgroup"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/deps"
	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/util"
)

//go:embed sqlite/go.mod.txt
var sqliteMod string

//go:embed sqlite/go.sum.txt
var sqliteSum string

// sqliteGo is the Go that SQLite's version needs, 1.<this>.
const sqliteGo = 26

// sqliteModules are the modules the shared module cache holds, as
// deps.Work.Reads names what a build requires.
var sqliteModules = sync.OnceValue(func() []string { return deps.RequireLines([]byte(sqliteMod)) })

// SharedGo is what boot tells the runner about the shared Go caches.
type SharedGo struct {
	// Bx is the bx that a build runs as its cache helper (internal/gocache),
	// the one beside xbind. "": no shared caches.
	Bx string
	// MemFree is the memory that can still be had, bytes. nil: nobody knows.
	MemFree func() int64
}

// sharedPaths is where the shared caches are, each "" until it is there.
type sharedPaths struct {
	helper    string // bx
	library   string // Go's library
	sqlite    string // SQLite's packages
	modules   string // …their sources: a module cache
	downloads string // …and the part of that which is a GOPROXY
}

// shared is the shared caches' state.
type shared struct {
	SharedGo
	mu     sync.Mutex
	opened bool
	now    sharedPaths
	stop   context.CancelFunc
	over   chan struct{} // closed once the making has ended
	what   []string      // the packages of the library; nil: all of it (tests take less)
}

// SetSharedGo installs what boot knows, before any build.
func (r *Runner) SetSharedGo(s SharedGo) { r.gobuild.shared.SharedGo = s }

// sharedPaths is what there is of the shared caches now. Somebody may have
// deleted them, or the bx, under a running xbind: a build that is given what
// isn't there doesn't start.
func (r *Runner) sharedPaths() sharedPaths {
	s := &r.gobuild.shared
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		s.opened = true
		s.now = r.openShared()
	}
	p := s.now
	if p.library != "" && (!realDir(p.library) || !pathExists(p.helper)) {
		return sharedPaths{}
	}
	if p.sqlite != "" && (!realDir(p.sqlite) || !realDir(p.downloads)) {
		p.sqlite, p.modules, p.downloads = "", "", ""
	}
	return p
}

// sharedDir holds them.
func (r *Runner) sharedDir() string { return filepath.Join(r.Root, ".xbin", "cache", "go-shared") }

// sharedNames are the directories of the shared caches for the Go that builds
// now; ok false: this server has none.
func (r *Runner) sharedNames() (library, sqlite string, tc toolchain, ok bool) {
	tc, err := hostToolchain()
	switch os.Getenv("GOTOOLCHAIN") {
	case "", "local", "auto":
	default:
		return "", "", tc, false // the operator has every build take another Go than the host's
	}
	if err != nil || r.gobuild.shared.Bx == "" || !confine.Isolated() || !goAtLeast(tc.version, 24) || os.Getenv("XBIN_GO_CACHE") == "own" {
		return "", "", tc, false
	}
	h := sha256.New()
	fmt.Fprintf(h, "1 %s %s %s %q %q\n", runtime.GOOS, runtime.GOARCH, tc.version, goFlags(), r.gobuild.shared.what)
	for _, k := range []string{"GOAMD64", "GOARM64", "GOEXPERIMENT"} {
		fmt.Fprintf(h, "%s=%s\n", k, os.Getenv(k))
	}
	id := func() string { return hex.EncodeToString(h.Sum(nil))[:12] }
	library = "library-" + id()
	fmt.Fprintf(h, "%s\n%s\n", sqliteMod, sqliteSum)
	return library, "sqlite-" + id(), tc, true
}

// openShared is what an earlier run of xbind made and this one can use.
func (r *Runner) openShared() sharedPaths {
	library, sqlite, _, ok := r.sharedNames()
	if !ok || !realDir(filepath.Join(r.sharedDir(), library)) {
		return sharedPaths{}
	}
	if err := r.tryHelper(); err != nil {
		slog.Warn("go build: the shared caches aren't used, each tile has its own alone", "err", err)
		return sharedPaths{}
	}
	p := sharedPaths{helper: r.gobuild.shared.Bx, library: filepath.Join(r.sharedDir(), library)}
	with := p
	if with.withSQLite(filepath.Join(r.sharedDir(), sqlite)); realDir(with.sqlite) && realDir(with.downloads) {
		return with
	}
	return p
}

func (p *sharedPaths) withSQLite(dir string) {
	p.sqlite, p.modules = filepath.Join(dir, "go-build"), filepath.Join(dir, "mod")
	p.downloads = filepath.Join(p.modules, "cache", "download")
}

// tryHelper runs the cache helper once: a go command whose helper doesn't
// start builds nothing, so a bx from before it (XBIN_BIN names another) must
// not be given to one.
func (r *Runner) tryHelper() error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, r.gobuild.shared.Bx, "__go-cache") // exec-ok: the bx beside xbind, given an empty input and a directory of xbind's to use
	cmd.Dir, cmd.Env = "/", []string{"GOCACHE=" + r.sharedDir()}
	out, err := cmd.Output()
	if err != nil || !strings.Contains(string(out), "KnownCommands") {
		return fmt.Errorf("%s doesn't answer as a cache helper (%v)", r.gobuild.shared.Bx, err)
	}
	return nil
}

// When what is missing can't be made, it is tried again after this long, then
// after twice as long, and so on up to a day.
const sharedAgain = 10 * time.Minute

// StartSharedGo makes the shared caches in the background, delay after the
// start: the workspace's own first builds go before it.
func (r *Runner) StartSharedGo(delay time.Duration) {
	ctx, stop := context.WithCancel(context.Background())
	over := make(chan struct{})
	r.gobuild.shared.mu.Lock()
	r.gobuild.shared.stop, r.gobuild.shared.over = stop, over
	r.gobuild.shared.mu.Unlock()
	go func() {
		defer close(over)
		for again := sharedAgain; ; again = min(2*again, 24*time.Hour) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
			err := r.makeShared(ctx)
			if err == nil || ctx.Err() != nil {
				return
			}
			delay = again
			slog.Info("go build: a shared cache is still missing, builds go on without it", "why", err, "again in", delay)
		}
	}()
}

// StopSharedGo ends what StartSharedGo began. It waits for the go command to
// be gone, and no longer: a drive that is slow to take what was written must
// not hold up an xbind that stops.
func (r *Runner) StopSharedGo() {
	r.gobuild.shared.mu.Lock()
	stop, over := r.gobuild.shared.stop, r.gobuild.shared.over
	r.gobuild.shared.mu.Unlock()
	if stop == nil {
		return
	}
	stop()
	select {
	case <-over:
	case <-time.After(5 * time.Second):
	}
}

// makeShared makes what is missing of the shared caches, and removes what the
// Go of before left. nil: they are there, or this server has none.
func (r *Runner) makeShared(ctx context.Context) error {
	library, sqlite, tc, ok := r.sharedNames()
	if !ok {
		return nil
	}
	dir := r.sharedDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	r.sweepShared(func(n string) bool { return !strings.HasPrefix(n, sharedNew) }) // what a stop left half made
	now := r.openShared()
	if now.library == "" {
		if err := r.tryHelper(); err != nil {
			return err
		}
		if err := r.makeOne(ctx, library, 600<<20, func(temp string) error { return r.makeLibrary(ctx, tc, temp) }); err != nil {
			return fmt.Errorf("compiling Go's library once for all tiles: %w", err)
		}
		now.helper, now.library = r.gobuild.shared.Bx, filepath.Join(dir, library)
	}
	r.setShared(now)
	r.sweepShared(func(n string) bool { return !strings.HasPrefix(n, "library-") || n == library })
	if now.sqlite == "" && goAtLeast(tc.version, sqliteGo) {
		if err := r.makeOne(ctx, sqlite, 1<<30, func(temp string) error { return r.makeSQLite(ctx, tc, temp, now.library) }); err != nil {
			return fmt.Errorf("compiling SQLite once for all tiles: %w", err)
		}
		now.withSQLite(filepath.Join(dir, sqlite))
		r.setShared(now)
	}
	r.sweepShared(func(n string) bool { return !strings.HasPrefix(n, "sqlite-") || n == sqlite })
	return nil
}

func (r *Runner) setShared(p sharedPaths) {
	r.gobuild.shared.mu.Lock()
	r.gobuild.shared.opened, r.gobuild.shared.now = true, p
	r.gobuild.shared.mu.Unlock()
}

// sharedNew begins the name of one that is being made.
const sharedNew = ".new-"

// sharedDisk is the room on the drive below which none is made: they take
// about 0.6 GB.
const sharedDisk = 3 << 30

// makeOne makes the shared cache name: fill does so in a new directory beside
// it, temp, which then takes the name. mem is the memory that must be there to
// be had.
func (r *Runner) makeOne(ctx context.Context, name string, mem int64, fill func(temp string) error) error {
	if f := r.gobuild.shared.MemFree; f != nil {
		if free := f(); free > 0 && free < mem {
			return fmt.Errorf("%d MB of memory are free, it waits for %d", free>>20, mem>>20)
		}
	}
	dir := r.sharedDir()
	var fs unix.Statfs_t
	if err := unix.Statfs(dir, &fs); err == nil && int64(fs.Bavail)*int64(fs.Bsize) < sharedDisk {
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
	if err := fill(temp); err != nil {
		return err
	}
	for _, d := range []string{"tmp", "src"} { // what it was made with
		if err := os.RemoveAll(filepath.Join(tmp, d)); err != nil {
			return err
		}
	}
	// whole and on the drive before it has the name that says so: it is never
	// looked over again
	if err := fsutil.SyncFS(tmp); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	to := filepath.Join(dir, name)
	_ = os.RemoveAll(to) // (one that somebody deleted a part of: openShared took it for none)
	if err := os.Rename(tmp, to); err != nil {
		return err
	}
	slog.Info("go build: compiled once for all tiles", "cache", name, "took", time.Since(began).Round(time.Second))
	return nil
}

// makeLibrary compiles Go's library into the build cache temp.
func (r *Runner) makeLibrary(ctx context.Context, tc toolchain, temp string) error {
	tmp := filepath.Join(r.sharedDir(), temp)
	what := r.gobuild.shared.what
	if what == nil {
		what = []string{"std"}
	}
	return r.compileShared(ctx, tc, tmp, confine.Cmd{Argv: what, Dir: tmp}, // bind-ok: a directory xbind made under .xbin/cache/go-shared
		"GOCACHE="+tmp, "GOWORK=off", "GOPROXY=off", "GOMODCACHE="+modulesPath)
}

// makeSQLite downloads SQLite's modules and compiles its packages into
// temp/mod and temp/go-build, as a tile that uses it does: in a go.work of its
// own and with the modules at modulesPath, or the keys would be others.
func (r *Runner) makeSQLite(ctx context.Context, tc toolchain, temp, library string) error {
	tmp := filepath.Join(r.sharedDir(), temp)
	src := filepath.Join(tmp, "src")
	for name, text := range map[string]string{
		"go.work":  fmt.Sprintf("go 1.%d.0\n\nuse ./m\n", sqliteGo),
		"m/go.mod": sqliteMod,
		"m/go.sum": sqliteSum,
		"m/m.go":   "package sqlite\n\nimport _ \"modernc.org/sqlite\"\n",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(src, name)), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(src, name), []byte(text), 0o644); err != nil {
			return err
		}
	}
	u := cacheUse{constant: true, shared: sharedPaths{helper: r.gobuild.shared.Bx, library: library}}
	gocache, modcache := filepath.Join(tmp, "go-build"), filepath.Join(tmp, "mod")
	for _, d := range []string{gocache, modcache} {
		if err := os.Mkdir(d, 0o755); err != nil {
			return err
		}
	}
	cmd := confine.Cmd{Argv: []string{"."}, Dir: filepath.Join(src, "m"), Net: buildNet(), // bind-ok: a directory xbind made under .xbin/cache/go-shared
		Binds: append(u.binds(), confine.RW(src), confine.RW(gocache), confine.At(modcache, modulesPath, false))} // bind-ok: all three in the same one
	proxy := tc.goproxy
	if tc.download != "" {
		cmd.Binds = append(cmd.Binds, confine.RO(tc.download)) // bind-ok: the host's module download cache
		proxy = fileURL(tc.download) + "," + proxy
	}
	// the sources that the Go before this one had made it from
	if old, _ := filepath.Glob(filepath.Join(r.sharedDir(), "sqlite-*", "mod", "cache", "download")); len(old) > 0 {
		cmd.Binds = append(cmd.Binds, confine.RO(old[0])) // bind-ok: another shared cache's
		proxy = fileURL(old[0]) + "," + proxy
	}
	env := append(u.env(gocache, modcache, proxy), "GOWORK="+filepath.Join(src, "go.work"))
	return r.compileShared(ctx, tc, tmp, cmd, env...)
}

// sharedMem is what each compiler of a shared cache holds its memory to:
// SQLite's largest package takes 770 MB otherwise.
const sharedMem = 600 << 20

// behind runs a program that gives way to all others: what it takes of the
// processors nobody else wants, and where memory runs out it goes first. (A
// variable for the tests, which have a busy machine to share.)
var behind = `{ echo 1000 >/proc/self/oom_score_adj; } 2>/dev/null; exec nice -n 19 "$0" "$@"`

// compileShared runs `go build` of cmd's packages, as builds of tiles are run
// but for what it is given: nothing of the workspace. tmp is on the drive,
// where the go command keeps what it works on: a sandbox's own is memory.
func (r *Runner) compileShared(ctx context.Context, tc toolchain, tmp string, cmd confine.Cmd, env ...string) error {
	work := filepath.Join(tmp, "tmp")
	if err := os.Mkdir(work, 0o755); err != nil {
		return err
	}
	n := max(1, min(runtime.NumCPU()/2, 8))
	at := strconv.Itoa(n)
	cmd.Argv = append([]string{"sh", "-c", behind, tc.gobin, "build", "-buildvcs=false", "-p", at}, cmd.Argv...)
	cmd.Binds = append(cmd.Binds, confine.RO(tc.goroot), confine.RW(work)) // bind-ok: the host's Go toolchain, and a directory of xbind's
	cmd.Env = append(goEnv(tc), append(env, "GOTMPDIR="+work, "GOMAXPROCS="+at, "GOMEMLIMIT="+strconv.Itoa(sharedMem))...)
	cmd.Timeout, cmd.MaxOutput, cmd.Truncate = time.Hour, buildOutputMax, true
	if cg := r.Cgroup; cg.Enabled() {
		dir, leaf, err := cg.Prepare("go-shared", cgroup.Limits{CPUWeight: 1, MemMax: int64(n)*sharedMem + 1<<30, MemHigh: -1, PidsMax: 2048})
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

// sweepShared removes the shared caches that keep doesn't hold on to. Builds
// are only ever given those of the Go that builds now (sharedNames), which
// doesn't change while xbind runs, so none has one of these.
func (r *Runner) sweepShared(keep func(name string) bool) {
	ents, err := os.ReadDir(r.sharedDir())
	if err != nil {
		return
	}
	for _, e := range ents {
		if !keep(e.Name()) {
			_ = os.RemoveAll(filepath.Join(r.sharedDir(), e.Name()))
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
