package runner

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/deps"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/util"
)

// BuildError carries compiler output to the error overlay.
type BuildError struct{ Output string }

func (e *BuildError) Error() string { return "build failed:\n" + e.Output }

// build produces a runnable entry from c's work tree. For go it compiles,
// or answers the release's own build of the same files (a sealed component,
// a builtin tile nobody changed); for node/python it just validates the entry file exists (the interpreter
// is the "binary"). A checkpoint builds through buildCode.
func (r *Runner) build(c *registry.Component) (string, error) {
	switch c.Manifest.Runtime {
	case "go":
		if c.Sealed {
			// the release's own build of the release's own code: no compile
			// and no module download on this host (D227). Only a development
			// xbind builds one from its materialized source, below.
			if r.SealedPrebuilt != nil {
				if bin, ok := r.SealedPrebuilt(c); ok {
					return bin, nil
				}
			}
			if !r.SealedCompile {
				return "", &BuildError{Output: c.Path + ": this xbin install has no build of this system component, and it is never compiled on the host"}
			}
		}
		if bin, ok := r.stockBuild(c); ok { // a builtin tile as the release installed it (stock.go)
			return bin, nil
		}
		out := filepath.Join(r.Root, ".xbin", "build", util.CompKey(c.Path), "bin")
		if err := r.compileGo(c, out, true); err != nil {
			return "", err
		}
		return out, nil
	case "node", "python":
		entry := interpEntry(c.Manifest)
		p := filepath.Join(c.Dir, filepath.FromSlash(entry))
		if _, err := os.Stat(p); err != nil {
			return "", &BuildError{Output: fmt.Sprintf("entry %s not found (set \"entry\" in xbin.json)", entry)}
		}
		return p, nil
	default:
		return "", fmt.Errorf("unknown runtime %q", c.Manifest.Runtime)
	}
}

// emitBuildError tells of a build for s that failed. One that ended with xbind
// is no fault of the tile's.
func (r *Runner) emitBuildError(s *state, err error) {
	if !errors.Is(err, errStopping) {
		r.emitState(s, "build-error", err.Error())
	}
}

// compileGo compiles c's Go backend to out: in a sandbox under isolation,
// as xbind with isolation off. tell: a backend the runner starts — the D166
// upgrade check hears of it (as before: a sealed one too, with isolation
// off).
func (r *Runner) compileGo(c *registry.Component, out string, tell bool) error {
	entry := goEntry(c.Manifest)
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	if r.Isolate {
		// in a sandbox, never as xbind (D78, build.go); fully static
		// (CGO_ENABLED=0) so the backend runs on any sandbox rootfs,
		// independent of the base image's glibc (plans/isolation-impl.md)
		if err := r.buildConfined(c, entry, out); err != nil {
			return err
		}
		if tell {
			r.builtGo(c)
		}
		return nil
	}
	// the build's own workspace here too (D166): the same module graph
	// as under isolation, whatever the root go.work says
	gowork, work := "off", (*deps.Work)(nil)
	if w, ok := r.buildWork(c, entry, "", nil); ok {
		gocache, _ := goCaches(r.Root, c.Path)
		gw, err := writeBuildWork(filepath.Join(filepath.Dir(gocache), "work"), w.GoWork, r.Root)
		if err != nil {
			return err
		}
		gowork, work = gw, &w
	}
	cmd := exec.Command("go", "build", "-o", out, entry) // exec-ok: isolation off — no sandbox exists; backends run as xbind too
	cmd.Dir = c.Dir
	cmd.Env = append(os.Environ(),
		"GOCACHE="+filepath.Join(r.Root, ".xbin", "cache", "go-build"),
		"GOWORK="+gowork,
	)
	outp := &buildOut{max: buildOutputMax} // one writer: one pipe for both streams, as CombinedOutput
	cmd.Stdout, cmd.Stderr = outp, outp
	if err := cmd.Run(); err != nil {
		return &BuildError{Output: withHint(string(outp.b), work)}
	}
	if tell {
		r.GoVersions.Built(c.Path)
	}
	return nil
}

// CompileSealed compiles sealed component c's Go backend to out for a
// program xbind runs from it outside the runner — xbin Agent (D342): the
// workspace agent's backend, started in tile mode by a tile's agent
// session — exactly as a development xbind compiles the backend itself
// (SealedCompile): in a throwaway sandbox under isolation (D78), as xbind
// with isolation off. An xbind that compiles no sealed component refuses:
// a release runs the build it ships.
func (r *Runner) CompileSealed(c *registry.Component, out string) error {
	switch {
	case c == nil || !c.Sealed || c.Manifest.Runtime != "go":
		return errors.New("not a sealed component with a Go backend")
	case !r.SealedCompile:
		return &BuildError{Output: c.Path + ": this xbin install has no build of this system component, and it is never compiled on the host"}
	}
	return r.compileGo(c, out, false)
}

// builtGo tells the D166 upgrade check of a tile's Go build; never of a
// sealed component's, whose versions are the release's.
func (r *Runner) builtGo(c *registry.Component) {
	if !c.Sealed {
		r.GoVersions.Built(c.Path)
	}
}

func goEntry(m registry.Manifest) string {
	if m.Entry != "" {
		return m.Entry
	}
	return "./backend"
}

func interpEntry(m registry.Manifest) string {
	switch {
	case m.Entry != "":
		return m.Entry
	case m.Runtime == "node":
		return "backend/server.js"
	}
	return "backend/server.py"
}

// goBuild is what one confined Go build shows and writes beyond the
// standard binds of runGoBuild.
type goBuild struct {
	dirFrom string         // the code root shown at the tile's path; "" = the work tree
	out     string         // the binary (-o)
	outDir  string         // the one directory of .xbin/build the build may write
	extra   []sandbox.Bind // after the standard binds: other components' code, a go.work, masks
	// gocache and modcache are the build's Go caches; "" = the tile's own
	// (goCaches), shared by its deployments. A protected primary's build
	// has its own (07-runtime §3.4).
	gocache, modcache string
	// work is the build's own workspace (D166, gowork.go); nil for a
	// work-tree build = the work tree's, which runGoBuild renders. A
	// checkpoint build's is its plan's (nil: the tree holds no module).
	work *deps.Work
	// gowork is where runGoBuild wrote work's go.work, beside the build's
	// caches (writeBuildWork), bound read-write with its go.work.sum; "" =
	// the tile holds no Go module: GOWORK=off.
	gowork string
	// place is where it sees its modules, and caches how it uses its caches
	// (gocaches.go); zero: they are all it has, each at its own path.
	place  modulesPlace
	caches cacheUse
	// record is where the build is written down when it went well, for the
	// next start (uptodate.go); "" = it isn't. seen is what the files that the
	// last build read were just before this one.
	record string
	seen   map[string]stamp
}

// buildConfined compiles c's work tree in a throwaway sandbox (runGoBuild).
// A tile with checkpoint artifacts beside out (c/) has them masked, so no
// work-tree build ever writes one (07-runtime §3.1); a zero-state tile has
// no c/ and gets today's binds.
func (r *Runner) buildConfined(c *registry.Component, entry, out string) error {
	g := goBuild{out: out, outDir: filepath.Dir(out)}
	if c.Sealed {
		// its tree is xbind's own, under the masked .xbin: shown read-only
		g.extra = append(g.extra, confine.ROIn(r.treeRoot(c.Dir), c.Dir))
	}
	if arts := filepath.Join(g.outDir, "c"); realDir(arts) {
		g.extra = append(g.extra, confine.Mask(arts))
	}
	if !c.Sealed && os.Getenv("XBIN_GO_BUILD") != "always" {
		gocache, _ := goCaches(r.Root, c.Path)
		g.record = lastBuildFile(gocache)
	}
	return r.runGoBuild(c, entry, g)
}

// runGoBuild compiles a Go backend inside a throwaway sandbox (D78).
// `go build` reads the tile's content as configuration — VCS stamping runs
// git with the tile's .git/config (whose core.fsmonitor runs anything),
// go.mod steers downloads and replacements — so it never runs as xbind.
//
// What the build sees, chosen so a build behaves exactly as it did on the
// host: the host's own Go toolchain (read-only, same version as before), the
// workspace read-only with its secret dirs masked (.xbin, data, homes — so
// every module the build uses resolves unchanged), the SDK, and the build's
// own go.work (D166, gowork.go): the tile's modules, the SDK and the
// workspace modules the tile reaches — never the root go.work, whose one
// module graph let any tile's go.mod steer every build. What it may write is
// only the tile's own: its output dir, its own build and module caches (a
// shared cache would let one tile's build plant code in another's) and its
// workspace's go.work.sum.
// Modules the shared cache already holds are served from it read-only as a
// file:// GOPROXY — no network, no re-download; new ones come from the
// network: public addresses only (XBIN_BUILD_NET=host shares the host's, for
// a GOPROXY or private modules on the LAN). VCS stamping is off: nothing a
// tile's repo says runs even inside the sandbox. A checkpoint build shows its
// tree at the tile's path (g.dirFrom, confine's DirFrom), which only a
// sandbox can: a direct run refuses it (confine.ErrNeedsIsolation).
//
// Which caches it uses, and where it sees them: gocaches.go. A work-tree build
// that nothing has changed for since the last one doesn't run: uptodate.go.
func (r *Runner) runGoBuild(c *registry.Component, entry string, g goBuild) error {
	r.builds.under.RLock()
	defer r.builds.under.RUnlock()
	began := time.Now() // before anything of the tile is read
	if g.gocache == "" {
		g.gocache, g.modcache = goCaches(r.Root, c.Path)
	}
	if g.work == nil && g.dirFrom == "" { // a checkpoint's is its plan's, nil when it holds no module
		if w, ok := r.buildWork(c, entry, "", nil); ok {
			g.work = &w
		}
	}
	placed, anew := true, false // anew: next to nothing is in its cache yet
	if confine.Isolated() {     // without a sandbox nothing can be shown at another path
		id, err := goID()
		if err != nil {
			return &BuildError{Output: "go toolchain: " + err.Error()}
		}
		g.place, placed = placeOf(g.gocache, id)
		if own, _ := goCaches(r.Root, c.Path); !placed && g.place.At == "" && g.gocache == own {
			if _, _, _, another := r.anotherGo(c.Path, g); another { // what an xbind before had compiled is of no use
				g.place.At = modulesPath
			}
		}
		g.caches.constant = g.place.At != ""
		anew = g.caches.constant && !g.place.Full
	}
	work := filepath.Join(filepath.Dir(g.gocache), "work") // beside the build's caches
	if g.work != nil {
		g.gowork = filepath.Join(work, buildWorkName(g.work.GoWork), "go.work")
	}
	if g.work == nil || goSettings() {
		g.record = ""
	}
	if g.record != "" {
		cmd, _, err := r.goBuildCmd(c, entry, g)
		if err != nil {
			return err
		}
		changed, seen := r.changedSince(c, cmd, g)
		g.seen = seen
		if changed == "" {
			slog.Debug("go build: nothing that the last one read has changed", "component", c.Path)
			return nil
		}
		slog.Info("go build", "component", c.Path, "changed", changed)
	}
	var needs []string
	if g.work != nil {
		_, needs = g.work.Reads()
	}
	spare := r.spares(c, entry, g)
	host, _ := hostToolchain()
	tc, _ := g.toolchain()
	shared := tc.goroot == host.goroot // what is compiled for all is of use: the same Go did it
	if anew && shared {
		err := r.awaitShared(needs, spare)
		if errors.As(err, new(tooLittleMemory)) {
			r.forWantOfMemory(c, err)
			return nil
		}
		if err != nil {
			return err
		}
	}
	g.caches = r.sharedFor(g.place, needs)
	if !shared {
		g.caches.library, g.caches.sqlite.packages = "", ""
	}
	defer r.askShared(needs) // for the builds after this one, which has what is there now
	if !placed {
		if err := os.MkdirAll(filepath.Dir(g.gocache), 0o755); err != nil {
			return err
		}
		if err := g.place.write(g.gocache); err != nil {
			return err
		}
	}
	if g.work != nil {
		if _, err := writeBuildWork(work, g.work.GoWork, r.Root); err != nil {
			return err
		}
	}
	defer r.tileBuild()()   // what is compiled for all tiles gives way (sharedaside.go)
	release := buildTurn(c) // a non-primary deployment's build waits its turn
	defer release()
	modules, library := g.caches.compiles(needs)
	heavy := anew && (modules || library)
	leave, err := buildRoom(r.builds.ctx().Done(), heavy)
	if err != nil {
		return err
	}
	defer leave()
	mem := int64(libraryMem)
	if modules {
		mem = modulesMem
	}
	if short := r.builds.shared.shortOf(mem); heavy && short != nil && spare() {
		r.forWantOfMemory(c, short)
		return nil
	}
	for {
		out, err := r.goBuildOnce(c, entry, g, began)
		switch {
		case err == errStopping:
			return err
		case err == nil:
			if anew {
				g.place.Full = true
				_ = g.place.write(g.gocache) // (without it the next one only looks again for what it could share)
			}
			return nil
		case !r.withLess(c, &g, out):
			return r.orAsItWas(c, entry, g, err)
		}
	}
}

// goBuildOnce runs the build as g says. out is what the go command said of
// one that failed.
func (r *Runner) goBuildOnce(c *registry.Component, entry string, g goBuild, began time.Time) (out string, err error) {
	cmd, dirs, err := r.goBuildCmd(c, entry, g)
	if err != nil {
		return "", err
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return "", err
		}
	}
	run := cmd
	var list []byte
	if g.record != "" {
		run = listed(cmd, entry)
		dropBroken(g.out)
		end := r.builds.onto.begin(g.out, g.record)
		defer func() {
			var text []byte
			var why error
			if err == nil {
				text, why = r.writtenDown(c, cmd, g, list, began)
			}
			if why = errors.Join(why, end(text)); why != nil {
				slog.Info("go build: the next start builds again", "component", c.Path, "why", why)
			}
		}()
	}
	stopping := r.builds.ctx()
	res, err := confine.Run(stopping, run)
	if err != nil {
		if stopping.Err() != nil {
			return "", errStopping
		}
		if _, ok := confine.ExitCode(err); ok || strings.Contains(err.Error(), "timed out") {
			// (all that go build says is on its stderr)
			out = strings.TrimSpace(string(res.Stderr[:min(len(res.Stderr), buildOutputMax)]) + "\n" + timeoutNote(err))
			return out, &BuildError{Output: withHint(out, g.work)}
		}
		return "", fmt.Errorf("build sandbox: %w", err)
	}
	list = res.Stdout
	return "", nil
}

// buildOutputMax bounds what a build's output keeps (a var for the tests):
// the tile's code decides how much a compiler says about it, and the output
// is only shown (BuildError) — the build's exit status is its verdict — so
// past the bound it is cut, never the build ended for it.
var buildOutputMax = 1 << 20

// buildOut keeps the first max bytes a direct build prints (isolation off)
// and drops the rest.
type buildOut struct {
	b   []byte
	max int
}

func (w *buildOut) Write(p []byte) (int, error) {
	if room := w.max - len(w.b); room > 0 {
		w.b = append(w.b, p[:min(len(p), room)]...)
	}
	return len(p), nil
}

// goBuildCmd is runGoBuild's confined run, and the directories it writes
// that must exist before it starts. It is pure: it reads the toolchain and
// the host paths it binds, and makes and runs nothing.
func (r *Runner) goBuildCmd(c *registry.Component, entry string, g goBuild) (confine.Cmd, []string, error) {
	tc, err := g.toolchain()
	if err != nil {
		return confine.Cmd{}, nil, &BuildError{Output: "go toolchain: " + err.Error()}
	}
	gocache, modcache := goCaches(r.Root, c.Path)
	if g.gocache != "" {
		gocache, modcache = g.gocache, g.modcache
	}
	dirs := []string{gocache, modcache}
	if g.dirFrom == "" {
		dirs = append(dirs, g.outDir) // a checkpoint build's is made beneath its artifacts dir
	}
	binds := []sandbox.Bind{
		confine.RO(tc.goroot),                            // bind-ok: the host's Go toolchain
		confine.RO(r.Root),                               // bind-ok: the workspace root itself, the operator's
		confine.MaskOpen(filepath.Join(r.Root, ".xbin")), // secrets; the tile's own dirs below nest back in
		confine.Mask(filepath.Join(r.Root, "data")),
		confine.Mask(filepath.Join(r.Root, "homes")),
		confine.RW(g.outDir), // bind-ok: the build's output directory, made by xbind under .xbin/build or .xbin/deploy (no build has its parent)
		confine.RW(gocache),  // bind-ok: .xbin/cache/tile/<key>/go-build, made by xbind; a build has it, never its parent
	}
	switch u := g.caches; { // where it sees its modules (gocaches.go)
	case u.sources:
		binds = append(binds, confine.At(u.sqlite.modules, modulesPath, true)) // bind-ok: shared modules, under .xbin/cache/go-shared: xbind's own, read-only
	case u.constant:
		binds = append(binds, confine.At(modcache, modulesPath, false)) // bind-ok: .xbin/cache/tile/<key>/mod, as go-build
	default:
		binds = append(binds, confine.RW(modcache)) // bind-ok: .xbin/cache/tile/<key>/mod, as go-build
	}
	binds = append(binds, g.caches.binds()...)
	if g.gowork != "" {
		binds = append(binds, confine.RW(filepath.Dir(g.gowork))) // bind-ok: the build's own work directory beside its caches, made by xbind (writeBuildWork)
	}
	proxy := tc.goproxy
	if tc.download != "" {
		binds = append(binds, confine.RO(tc.download)) // bind-ok: the host's module download cache
		proxy = fileURL(tc.download) + "," + proxy
	}
	if sdk := deps.SDKPath(); sdk != "" && !within(sdk, r.Root) && pathExists(sdk) {
		binds = append(binds, confine.RO(sdk)) // bind-ok: the SDK beside xbind, outside the workspace
	}
	binds = append(binds, g.extra...)
	env := append(goEnv(tc), g.caches.env(gocache, modcache, proxy)...)
	if g.gowork != "" {
		env = append(env, "GOWORK="+g.gowork)
	} else {
		env = append(env, "GOWORK=off") // no Go module of the tile's own: never the root go.work
	}
	if n := buildMemLimit(HostMemory()); n > 0 {
		env = append(env, "GOMEMLIMIT="+strconv.FormatInt(n, 10))
	}
	// the code — the tile's work tree, or the checkpoint shown at its path —
	// is named from treeRoot, never through a link (D257)
	src := c.Dir
	if g.dirFrom != "" {
		src = g.dirFrom
	}
	return confine.Cmd{
		Argv: []string{tc.gobin, "build", "-buildvcs=false", "-o", g.out, entry},
		Root: r.treeRoot(src), Dir: c.Dir, DirFrom: g.dirFrom, ReadOnlyDir: true, Binds: binds, Env: env, Net: buildNet(),
		Timeout: 20 * time.Minute, MaxOutput: buildOutputMax, Truncate: true,
	}, dirs, nil
}

// goEnv is the environment of every confined go command: the toolchain, and
// the operator's settings.
func goEnv(tc toolchain) []string {
	env := []string{
		"PATH=" + filepath.Join(tc.goroot, "bin") + ":/usr/local/bin:/usr/bin:/bin",
		"GOPATH=/tmp/go", "CGO_ENABLED=0", "GOTELEMETRY=off",
	}
	for _, k := range passGoEnv { // the operator's module settings keep applying
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	// the tile's module cache stays deletable by xbind (Go makes it read-only)
	return append(env, "GOFLAGS="+goFlags())
}

// goCaches are a tile's own Go build and module caches, shared by its
// deployments (07-runtime §3.1).
func goCaches(root, tile string) (gocache, modcache string) {
	cache := filepath.Join(root, ".xbin", "cache", "tile", util.CompKey(tile))
	return filepath.Join(cache, "go-build"), filepath.Join(cache, "mod")
}

func goFlags() string { return strings.TrimSpace(os.Getenv("GOFLAGS") + " -modcacherw") }

// readRegular reads a regular file of at most max bytes, never through a
// symlink (the workspace's root is people's to write).
func readRegular(p string, max int64) ([]byte, bool) {
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > max {
		return nil, false
	}
	b, err := io.ReadAll(io.LimitReader(f, max))
	return b, err == nil
}

func timeoutNote(err error) string {
	if strings.Contains(err.Error(), "timed out") {
		return err.Error()
	}
	return ""
}

// buildMemLimit is what each program of a build holds its memory to on a
// machine with host bytes of it (0: as it likes). The compiler lets garbage
// lie until there is as much again as it needs: a tile whose code is one large
// package (the agent template's) takes 1.6 GB so, and 1.1 when it collects in
// time, for a quarter more of processor time. That is worth it only where
// memory is short; a small package never comes near.
func buildMemLimit(host int64) int64 {
	if host <= 0 || host >= 8<<30 {
		return 0
	}
	return max(1100<<20, host*3/8)
}

// passGoEnv are the operator's Go module settings, passed into the build
// sandbox when set in xbind's environment (GOFLAGS too, extended above).
var passGoEnv = []string{"GOPRIVATE", "GONOPROXY", "GONOSUMDB", "GONOSUMCHECK", "GOSUMDB",
	"GOINSECURE", "GOVCS", "GOTOOLCHAIN", "GOAUTH", "GOAMD64", "GOARM64", "GOEXPERIMENT"}

// nonPrimaryBuilds is the build limiter of deployments (07-runtime §10.3;
// D127q; 06-security T10 item 4): at most max(1, NumCPU/4) builds for
// non-primary deployments at once, workspace-wide, shared by every tile: Go
// builds and env-layer setups. A primary's build never waits for it: it builds
// as every build does today, so the zero state keeps its timing and the
// primary always goes first. (For the machine's memory all of them wait:
// buildRoom.)
var nonPrimaryBuilds = make(chan struct{}, max(1, runtime.NumCPU()/4))

// buildTurn waits for a turn of the build limiter for a build of view c,
// and returns its release. A build for the primary (c.Deployment empty)
// takes no turn.
func buildTurn(c *registry.Component) func() {
	if c.Deployment == "" {
		return func() {}
	}
	return NonPrimaryBuildTurn()
}

// NonPrimaryBuildTurn waits for a turn of the build limiter and returns its
// idempotent release, for work on a non-primary deployment's code that
// counts as a build outside the runner: the deployments plane's
// materialization of its checkpoint (07-runtime §10.3).
func NonPrimaryBuildTurn() func() {
	nonPrimaryBuilds <- struct{}{}
	var once sync.Once
	return func() { once.Do(func() { <-nonPrimaryBuilds }) }
}

// buildTurns are the turns that all builds take, by the machine's memory. A
// build of a tile's own code takes some 200 MB (two go commands, a compiler,
// the linker); one that has whole modules or Go's library to compile takes a
// gigabyte and more, and counts as heavy. After an upgrade of xbind every tile
// that is open is built at once, and more builds than fit take the memory from
// each other until none gets on or the kernel ends them: a tile whose build was
// ended stays down.
var buildTurns = sync.OnceValue(func() (turns struct{ all, heavy chan struct{} }) {
	all, heavy := roomFor(runtime.NumCPU(), HostMemory())
	turns.all, turns.heavy = make(chan struct{}, all), make(chan struct{}, heavy)
	return turns
})

// roomFor is how many builds run at once on a machine, and how many of them
// can be heavy. (One that is said to have 2 GB shows a little less. 0: nobody
// knows.)
func roomFor(cpus int, mem int64) (all, heavy int) {
	if mem <= 0 {
		mem = 1 << 50
	}
	return max(2, min(2*cpus, int((mem+1<<28)>>29))), max(1, min(cpus/2, int((mem+1<<28)/(3<<29))))
}

// roomTime is how long a build has its room at most. One that takes longer most
// likely waits for a download, which needs no memory: no tile's build is to
// hold up all others' for that. (A variable for the tests.)
var roomTime = 3 * time.Minute

// buildRoom waits until there is room for a build, and returns its release, or
// errStopping once stopping is closed. A heavy one takes the room of three.
// (There is always enough of it for as many as have a heavy turn, so none waits
// for another's.)
func buildRoom(stopping <-chan struct{}, heavy bool) (release func(), err error) {
	turns := buildTurns()
	want := []chan struct{}{turns.all}
	if heavy {
		want = append([]chan struct{}{turns.heavy}, slices.Repeat(want, min(3, cap(turns.all)))...)
	}
	has := 0
	give := sync.OnceFunc(func() {
		for _, turn := range want[:has] {
			<-turn
		}
	})
	for _, turn := range want {
		select {
		case turn <- struct{}{}:
			has++
		case <-stopping:
		}
		if closed(stopping) {
			give()
			return nil, errStopping
		}
	}
	late := time.AfterFunc(roomTime, give)
	return func() { late.Stop(); give() }, nil
}

// realDir reports whether p is a directory, not a symlink to one.
func realDir(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.IsDir()
}

type toolchain struct {
	gobin, goroot string
	goproxy       string     // the host's GOPROXY list
	download      string     // the host module cache's download dir ("" = none)
	version       string     // its GOVERSION, recorded in build.json
	newer         *toolchain // for what it is too old for (newerOnPath); nil: none is there
}

var (
	tcOnce sync.Once
	tcVal  toolchain
	tcErr  error
)

// hostToolchain finds the Go that xbind would have built with on the host:
// `go` on xbind's PATH, and its GOROOT, GOPROXY, module cache and version.
func hostToolchain() (toolchain, error) {
	tcOnce.Do(func() {
		if tcVal, tcErr = findToolchain(); tcErr == nil {
			sayWhichGo(tcVal)
		}
	})
	return tcVal, tcErr
}

func findToolchain() (tc toolchain, err error) {
	gobin, err := exec.LookPath("go")
	if err != nil {
		return tc, err
	}
	gobin, _ = filepath.Abs(gobin)
	if p, err := filepath.EvalSymlinks(gobin); err == nil {
		gobin = p
	}
	f, err := goEnvOf(gobin)
	// The operator can have set these for the Go before this one: a release that
	// can't be had here, an experiment that is over. A server whose tiles are all
	// down for it is worse than one that builds them without.
	for _, k := range []string{"GOTOOLCHAIN", "GOEXPERIMENT"} {
		if err != nil && os.Getenv(k) != "" {
			slog.Warn("go build: a setting is left out that this Go can do nothing with; take it out of xbind's environment", "setting", k, "go", gobin, "said", err)
			_ = os.Unsetenv(k)
			f, err = goEnvOf(gobin)
		}
	}
	if err != nil {
		return tc, err
	}
	tc = toolchain{gobin: gobin, goroot: f[0], goproxy: cmp.Or(f[1], "https://proxy.golang.org,direct"), version: f[3]}
	if dl := filepath.Join(f[2], "cache", "download"); f[2] != "" && pathExists(dl) {
		tc.download = dl
	}
	if !within(gobin, tc.goroot) { // the one on PATH has another do the work, which GOTOOLCHAIN names
		if tc.gobin = filepath.Join(tc.goroot, "bin", "go"); !pathExists(tc.gobin) {
			return tc, fmt.Errorf("go binary %s is outside its GOROOT %s", gobin, tc.goroot)
		}
	}
	if !goNamed() {
		tc.newer = tc.newerOnPath()
	}
	return tc, nil
}

// newerOnPath is the newest Go that comes after tc on PATH and is newer: on a
// server with one of its own that is the base image's (deploy/xbin.service). It
// builds the tiles that tc is too old for (goBuild.toolchain).
func (tc toolchain) newerOnPath() (best *toolchain) {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		gobin, err := filepath.EvalSymlinks(filepath.Join(dir, "go"))
		if err != nil {
			continue
		}
		root := filepath.Dir(filepath.Dir(gobin))
		b, _ := os.ReadFile(filepath.Join(root, "VERSION"))
		version, _, _ := strings.Cut(string(b), "\n")
		if deps.GoReleaseLess(goRelease(cmp.Or(best, &tc).version), goRelease(version)) && realDir(filepath.Join(root, "src")) { // (a distribution's can be somewhere else, where no build sees it)
			best = &toolchain{gobin: gobin, goroot: root, goproxy: tc.goproxy, download: tc.download, version: version}
		}
	}
	return best
}

// toolchain is the Go that builds g: the host's, but for a tile whose go.mod
// asks for a newer one than that, where there is one that can (`go mod init` in a
// terminal writes the base image's version). The host's would download it, 420 MB
// for each such tile, or fail where there is no network.
func (g goBuild) toolchain() (toolchain, error) {
	tc, err := hostToolchain()
	if err == nil && tc.newer != nil && g.work != nil {
		if line := "go" + deps.WorkGoLine(g.work.GoWork); deps.GoReleaseLess(goRelease(tc.version), line) && !deps.GoReleaseLess(goRelease(tc.newer.version), line) {
			return *tc.newer, nil
		}
	}
	return tc, err
}

// goEnvOf is what the go command says of its GOROOT, GOPROXY, GOMODCACHE and
// GOVERSION.
func goEnvOf(gobin string) ([]string, error) {
	cmd := exec.Command(gobin, "env", "GOROOT", "GOPROXY", "GOMODCACHE", "GOVERSION") // exec-ok: xbind's own toolchain, run in / — no workspace input
	cmd.Dir = "/"
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(ee.Stderr)))
		}
		return nil, fmt.Errorf("go env: %w", err)
	}
	f := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	if len(f) < 4 || f[0] == "" {
		return nil, errors.New("go env: unexpected output")
	}
	return f, nil
}
