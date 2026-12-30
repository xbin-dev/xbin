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
// <go> stands for the Go that builds and the operator's settings for it. xbind
// makes what is missing in the background, after its start. Each part is made
// in a directory of its own, by a confined run that is given nothing of the
// workspace, and takes its name when it is whole and on the drive. It is never
// written again, and no build is given more than a read-only view of it. What
// another Go compiled goes once the new Go's is there. Until then, and where a
// part can't be made (no network for SQLite's sources, no room), builds go on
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
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/cgroup"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/deps"
	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/util"
)

//go:embed sqlite/go.mod.txt
var sqliteMod string

//go:embed sqlite/go.sum.txt
var sqliteSum string

// sqliteGo is the Go that SQLite's version needs, 1.<this>.
const sqliteGo = 26

// sqliteName is the directory of the SQLite that this xbind names.
func sqliteName() string { return "sqlite-" + hashOf([]byte(sqliteMod + "\n" + sqliteSum))[:12] }

// SharedGo is what boot tells the runner about the shared Go caches.
type SharedGo struct {
	// Bx is the bx that a build runs as its cache helper (internal/gocache),
	// the one beside xbind. "": nothing is compiled for all tiles.
	Bx string
	// MemFree is the memory that can still be had, bytes. nil: nobody knows.
	MemFree func() int64
}

// sharedPaths is where the shared caches are, each "" until it is there.
type sharedPaths struct {
	helper  string         // bx
	library string         // Go's library
	sqlite  []sharedSQLite // each version of SQLite that is there, the one that this xbind names first
}

// sharedSQLite is one version of SQLite.
type sharedSQLite struct {
	name     string   // its directory
	requires []string // the modules it holds, as deps.Work.Reads names them
	modules  string   // their sources: a module cache
	packages string   // what they compile to, "" while that is missing for the Go that builds
}

// downloads is the part of its module cache that is a GOPROXY.
func (s sharedSQLite) downloads() string { return filepath.Join(s.modules, "cache", "download") }

// uncompiled is p without what a cache helper is asked for.
func (p sharedPaths) uncompiled() sharedPaths {
	p.helper, p.library, p.sqlite = "", "", slices.Clone(p.sqlite)
	for i := range p.sqlite {
		p.sqlite[i].packages = ""
	}
	return p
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
		s.opened, s.now = true, r.openShared()
	}
	p := s.now
	if p.library != "" && (!realDir(p.library) || !pathExists(p.helper)) {
		p = p.uncompiled()
	}
	p.sqlite = slices.DeleteFunc(slices.Clone(p.sqlite), func(q sharedSQLite) bool { return !realDir(q.downloads()) })
	for i, q := range p.sqlite {
		if !realDir(q.packages) {
			p.sqlite[i].packages = ""
		}
	}
	return p
}

// sharedDir holds them.
func (r *Runner) sharedDir() string { return filepath.Join(r.Root, ".xbin", "cache", "go-shared") }

// sharing reports whether builds take anything from shared caches here.
func sharing() bool { return confine.Isolated() && os.Getenv("XBIN_GO_CACHE") != "own" }

// sharedGo names the Go that builds now, with the operator's settings for it:
// what was compiled is of use to that one alone. ok false: nothing is compiled
// for all tiles here.
func (r *Runner) sharedGo() (id string, tc toolchain, ok bool) {
	tc, err := hostToolchain()
	switch os.Getenv("GOTOOLCHAIN") {
	case "", "local", "auto":
	default:
		return "", tc, false // the operator has every build take another Go than the host's
	}
	if err != nil || r.gobuild.shared.Bx == "" || !sharing() || !goAtLeast(tc.version, 24) {
		return "", tc, false
	}
	h := sha256.New()
	fmt.Fprintf(h, "1 %s %s %s %q %q\n", runtime.GOOS, runtime.GOARCH, tc.version, goFlags(), r.gobuild.shared.what)
	for _, k := range []string{"GOAMD64", "GOARM64", "GOEXPERIMENT"} {
		fmt.Fprintf(h, "%s=%s\n", k, os.Getenv(k))
	}
	return hex.EncodeToString(h.Sum(nil))[:12], tc, true
}

// openShared is what there is that builds can use now.
func (r *Runner) openShared() (p sharedPaths) {
	if !sharing() {
		return p
	}
	id, _, ok := r.sharedGo()
	p.sqlite = r.openSQLite(id)
	library := filepath.Join(r.sharedDir(), "library-"+id)
	if !ok || !realDir(library) {
		return p.uncompiled()
	}
	if err := r.tryHelper(); err != nil {
		slog.Warn("go build: the shared caches aren't used, each tile has its own alone", "err", err)
		return p.uncompiled()
	}
	p.helper, p.library = r.gobuild.shared.Bx, library
	return p
}

// openSQLite is each version of SQLite that is there, with what the Go that id
// stands for compiled of it.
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
		if s.name == sqliteName() {
			out = slices.Insert(out, 0, s)
		} else {
			out = append(out, s)
		}
	}
	return out
}

// sharedBuilt begins the name of what a Go compiled of SQLite.
const sharedBuilt = "go-build-"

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

// makeShared makes what is missing of the shared caches, and removes what
// another Go compiled. nil: they are there, or this server has none.
func (r *Runner) makeShared(ctx context.Context) error {
	id, tc, ok := r.sharedGo()
	if !ok {
		return nil
	}
	if err := os.MkdirAll(r.sharedDir(), 0o755); err != nil {
		return err
	}
	r.sweepShared("", func(n string) bool { return !strings.HasPrefix(n, sharedNew) }) // what a stop left half made
	library := "library-" + id
	if r.openShared().library == "" {
		if err := r.tryHelper(); err != nil {
			return err
		}
		if err := r.makeOne(ctx, library, 600<<20, func(temp string) error { return r.makeLibrary(ctx, tc, temp) }); err != nil {
			return fmt.Errorf("compiling Go's library once for all tiles: %w", err)
		}
	}
	r.setShared(r.openShared())
	r.sweepShared("", func(n string) bool { return !strings.HasPrefix(n, "library-") || n == library })

	if err := r.compileSQLite(ctx, tc, id); err != nil {
		return err
	}
	mine := func(s sharedSQLite) bool { return s.name == sqliteName() }
	if !goAtLeast(tc.version, sqliteGo) || slices.ContainsFunc(r.openSQLite(id), mine) {
		return nil
	}
	if err := r.makeOne(ctx, sqliteName(), 0, func(temp string) error { return r.makeSources(ctx, tc, temp) }); err != nil {
		return fmt.Errorf("having SQLite's sources once for all tiles: %w", err)
	}
	r.setShared(r.openShared())
	return r.compileSQLite(ctx, tc, id)
}

// compileSQLite compiles each version of SQLite that is there, for which no
// network is needed, and removes what another Go compiled of it.
func (r *Runner) compileSQLite(ctx context.Context, tc toolchain, id string) error {
	for _, s := range r.openSQLite(id) {
		built := sharedBuilt + id
		if s.packages == "" {
			err := r.makeOne(ctx, filepath.Join(s.name, built), 1<<30, func(temp string) error { return r.makePackages(ctx, tc, temp, s) })
			switch {
			case err == nil:
				r.setShared(r.openShared())
			case ctx.Err() != nil || s.name == sqliteName() && goAtLeast(tc.version, sqliteGo):
				return fmt.Errorf("compiling SQLite once for all tiles: %w", err)
			default: // this Go is too old for it
				slog.Info("go build: a version of SQLite isn't compiled for all tiles, those that use it do so themselves", "cache", s.name, "why", err)
				continue
			}
		}
		r.sweepShared(s.name, func(n string) bool { return !strings.HasPrefix(n, sharedBuilt) || n == built })
	}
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

// makeOne makes the shared cache name: fill does so in a new directory, temp,
// which then takes the name. mem is the memory that must be there to be had.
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
	slog.Info("go build: made once for all tiles", "cache", name, "took", time.Since(began).Round(time.Second))
	return nil
}

// makeLibrary compiles Go's library into the build cache temp.
func (r *Runner) makeLibrary(ctx context.Context, tc toolchain, temp string) error {
	tmp := filepath.Join(r.sharedDir(), temp)
	what := r.gobuild.shared.what
	if what == nil {
		what = []string{"std"}
	}
	return r.runShared(ctx, tc, tmp, confine.Cmd{Argv: append([]string{"build"}, what...), Dir: tmp}, // bind-ok: a directory xbind made under .xbin/cache/go-shared
		"GOCACHE="+tmp, "GOWORK=off", "GOPROXY=off", "GOMODCACHE="+modulesPath)
}

// makeSources has SQLite's modules downloaded and unpacked into temp/mod: those
// that its packages come from, which the go command finds as it lists them.
func (r *Runner) makeSources(ctx context.Context, tc toolchain, temp string) error {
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
	for _, s := range r.openSQLite("") { // another version has some of them
		cmd.Binds = append(cmd.Binds, confine.RO(s.downloads())) // bind-ok: another shared module cache
		proxy = fileURL(s.downloads()) + "," + proxy
	}
	return r.runSQLite(ctx, tc, tmp, []byte(sqliteMod), []byte(sqliteSum), cmd, "GOCACHE=/tmp/go-build", "GOPROXY="+proxy)
}

// makePackages compiles the packages of s into the build cache temp.
func (r *Runner) makePackages(ctx context.Context, tc toolchain, temp string, s sharedSQLite) error {
	tmp := filepath.Join(r.sharedDir(), temp)
	mod, ok1 := readRegular(filepath.Join(r.sharedDir(), s.name, "go.mod"), 1<<20)
	sum, ok2 := readRegular(filepath.Join(r.sharedDir(), s.name, "go.sum"), 1<<20)
	if !ok1 || !ok2 {
		return errors.New("what it is made from can't be read")
	}
	u := cacheUse{constant: true, shared: r.openShared()}
	u.shared.sqlite = nil
	cmd := confine.Cmd{Argv: []string{"build", "-buildvcs=false"},
		Binds: append(u.binds(), confine.RW(tmp), confine.At(s.modules, modulesPath, true))} // bind-ok: a directory xbind made under .xbin/cache/go-shared, and a shared module cache there
	return r.runSQLite(ctx, tc, tmp, mod, sum, cmd, u.env(tmp, "", "off")...)
}

// runSQLite runs the go command cmd on a module that uses SQLite and nothing
// else, as a tile that does is built: in a go.work of its own and with its
// modules at modulesPath, or the keys of what is compiled would be others.
func (r *Runner) runSQLite(ctx context.Context, tc toolchain, tmp string, mod, sum []byte, cmd confine.Cmd, env ...string) error {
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
	return r.runShared(ctx, tc, tmp, cmd, append(env, "GOMODCACHE="+modulesPath, "GOWORK="+filepath.Join(src, "go.work"))...)
}

// sharedMem is what each compiler of a shared cache holds its memory to:
// SQLite's largest package takes 770 MB otherwise.
const sharedMem = 600 << 20

// behind runs a program that gives way to all others: what it takes of the
// processors nobody else wants, and where memory runs out it goes first. (A
// variable for the tests, which have a busy machine to share.)
var behind = `{ echo 1000 >/proc/self/oom_score_adj; } 2>/dev/null; exec nice -n 19 "$0" "$@"`

// runShared runs the go command cmd as those of tiles' builds are run but for
// what it is given: nothing of the workspace. tmp is on the drive, where the go
// command keeps what it works on: a sandbox's own is memory.
func (r *Runner) runShared(ctx context.Context, tc toolchain, tmp string, cmd confine.Cmd, env ...string) error {
	work := filepath.Join(tmp, "tmp")
	if err := os.Mkdir(work, 0o755); err != nil {
		return err
	}
	n := max(1, min(runtime.NumCPU()/2, 8))
	at := strconv.Itoa(n)
	cmd.Argv = append([]string{"sh", "-c", behind, tc.gobin, cmd.Argv[0], "-p", at}, cmd.Argv[1:]...)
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

// sweepShared removes what is in the directory sub of the shared caches and
// keep doesn't hold on to. Builds are only ever given what the Go that builds
// now compiled (sharedGo), which doesn't change while xbind runs, so none has
// what another left.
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
