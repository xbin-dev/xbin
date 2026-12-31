package runner

// anothergo.go — a tile that was built with another Go than the one that builds
// now. xbind builds with the host's, on most servers the one that comes with a
// release, and an upgrade makes that a newer one for all tiles at once.
//
// Now and then code that hasn't changed doesn't build with the newer one: a
// module that it requires uses something of Go's that is gone, or it asks for a
// setting that is. Nobody has touched that tile, and nobody may be there to mend
// it. So it goes on with the program of its last build until its code changes.
// Whoever changes it hears what the compiler says, and that another Go says it.

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/deps"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/util"
)

// anotherGo is the release of Go that the last build of tile's work tree was
// made with ("go1.26.3"), and the one that builds g now. ok: they are not the
// same. main is the package that it built. The go command reads both in the
// program that the build left, in a sandbox: a build wrote that (D78).
func (r *Runner) anotherGo(tile string, g goBuild) (was, now, main string, ok bool) {
	tc, err := g.toolchain()
	if err != nil {
		return "", "", "", false
	}
	bin := filepath.Join(r.Root, ".xbin", "build", util.CompKey(tile), "bin")
	res, err := confine.Run(r.builds.ctx(), confine.Cmd{
		Argv: []string{tc.gobin, "version", "-m", bin}, Env: goEnv(tc), MaxOutput: 4 << 10, Truncate: true,
		Binds: []sandbox.Bind{confine.RO(tc.goroot), confine.RO(filepath.Dir(bin))}, // bind-ok: the host's Go toolchain, and a tile's build directory under .xbin/build, made by xbind
	})
	_, said, ok := strings.Cut(string(res.Stdout), bin+": ")
	was, said, _ = strings.Cut(said, "\n")
	_, main, _ = strings.Cut(said, "\tpath\t")
	main, _, _ = strings.Cut(main, "\n")
	was, now = goRelease(was), goRelease(tc.version)
	return was, now, main, err == nil && ok && was != now
}

// sayWhichGo says in the log, once, which Go builds tiles. A release of xbind is
// built with the newest there is, and its base image has that as well; a server
// with one of its own, in /usr/local/go, goes on with that until somebody
// updates it.
func sayWhichGo(tc toolchain) {
	is, own := goRelease(tc.version), goRelease(runtime.Version())
	if goAtLeast(is, 0) && deps.GoReleaseLess(is, own) { // (a development version says nothing)
		slog.Warn("go build: tiles are built with a Go older than xbind's own, whose library has fewer known holes: update it, or remove it where the base image has a newer one (GOTOOLCHAIN, where that names it)", "go", is, "at", tc.goroot, "xbind's", own)
		return
	}
	slog.Info("go build: the Go that tiles are built with", "go", is, "at", tc.goroot)
}

// goRelease is the release in a version as the go command says it, which names
// what else it was made with: go1.27.5-X:nodwarf5.
func goRelease(version string) string {
	version = strings.TrimSpace(version)
	if end := strings.IndexAny(version, " -"); end >= 0 {
		version = version[:end]
	}
	return version
}

// orAsItWas is what comes of g, a build of c that failed with err. nil: the
// program of the last build of its work tree is what runs.
func (r *Runner) orAsItWas(c *registry.Component, entry string, g goBuild, err error) error {
	var be *BuildError
	if !errors.As(err, &be) || c.Sealed {
		return err
	}
	was, now, main, ok := r.anotherGo(c.Path, g)
	if !ok {
		return err
	}
	if g.dirFrom != "" || !r.olderThanProgram(c, entry, main, g) { // (a checkpoint's build is somebody's deploy)
		be.Output = strings.TrimRight(be.Output, "\n") + fmt.Sprintf("\n\nxbind: %s builds tiles now, the last build of this one was made with %s\n(/docs/elements.md, Another Go)", now, was)
		return be
	}
	said, _, _ := strings.Cut(strings.TrimSpace(be.Output), "\n\n")
	slog.Warn("go build: a tile doesn't build with this Go; until its code changes it goes on with the program that it has", "component", c.Path, "go", now, "its program's", was, "said", said[:min(len(said), 500)])
	r.sayAsItWas(c, fmt.Sprintf("this tile doesn't build with %s; until its code changes it goes on as %s built it", now, was), said)
	return nil
}

// sayAsItWas says in the tile's own log what it goes on with, and why.
func (r *Runner) sayAsItWas(c *registry.Component, what, why string) {
	f, err := os.OpenFile(filepath.Join(r.Root, filepath.FromSlash(deploymentLog(c.Path, r.viewDeployment(c)))), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "--- %s: %s ---\n%s\n", r.now().UTC().Format(time.RFC3339), what, why)
}

// What a build takes of the memory that has these to compile: Go's library,
// whose largest package takes 290 MB; modules, of which SQLite's largest takes
// 620 (sharedMem) to 770.
const (
	libraryMem = 400 << 20
	modulesMem = 700 << 20
)

// forWantOfMemory reports whether c goes on with the program of its last build
// because building it, which takes mem, would take the memory from everything
// else on the server: a small one stands still for as long as that lasts, and its
// other tiles with it. spare says that the tile has such a program.
func (r *Runner) forWantOfMemory(c *registry.Component, mem int64, spare func() bool) bool {
	free := r.builds.shared.memFree()
	if free == 0 || free >= mem || !spare() {
		return false
	}
	why := fmt.Sprintf("%d MB of memory are free, and building it anew takes %d", free>>20, mem>>20)
	slog.Warn("go build: too little memory to build a tile with this Go; it goes on with the program that it has, and is built at a start that finds enough", "component", c.Path, "why", why)
	r.sayAsItWas(c, "this tile goes on with the program that an older Go made, until a start finds the memory to build it", why)
	return true
}

// spares reports, for forWantOfMemory, whether the last build of c's work tree
// left a program that another Go made and that is what its code says.
func (r *Runner) spares(c *registry.Component, entry string, g goBuild) func() bool {
	return sync.OnceValue(func() bool {
		if c.Sealed || g.dirFrom != "" {
			return false
		}
		_, _, main, ok := r.anotherGo(c.Path, g)
		return ok && r.olderThanProgram(c, entry, main, g)
	})
}

// olderThanProgram reports whether the program of c's last build, one of the
// package main, is what its code says: that is what entry names, and all that a
// build reads in the workspace is older. (The go command gives a program that it
// finds up to date a new time as well, so xbinds that built at each start left it
// as late as that.) xbin.json, which names the entry, changes for a title too,
// and nothing is built then. The SDK, xbind's own, doesn't count.
func (r *Runner) olderThanProgram(c *registry.Component, entry, main string, g goBuild) bool {
	bin, head, err := lookBin(g.out)
	tc, terr := g.toolchain()
	if err != nil || terr != nil || g.work == nil || !bytes.HasPrefix(head, []byte("\x7fELF")) {
		return false
	}
	if g.gowork, err = writeBuildWork(filepath.Dir(filepath.Dir(g.gowork)), deps.WithoutGodebug(g.work.GoWork), r.Root); err != nil {
		return false
	}
	cmd, dirs, err := r.goBuildCmd(c, entry, g)
	for _, d := range dirs {
		err = errors.Join(err, os.MkdirAll(d, 0o755))
	}
	if err != nil {
		return false
	}
	cmd.Argv = []string{cmd.Argv[0], "list", "-e", "-buildvcs=false", "-deps", "-json=" + readsFields, entry}
	cmd.MaxOutput, cmd.Truncate = lastBuildMax, false
	res, err := confine.Run(r.builds.ctx(), cmd)
	if err != nil || !bytes.Contains(res.Stdout, []byte(`"ImportPath": "`+main+`"`)) {
		return false
	}
	mods, _ := g.work.Reads()
	reads, err := r.readsOf(res.Stdout, mods, func(dir string) bool { return within(dir, tc.goroot) || within(dir, g.modulesAt()) })
	if err != nil {
		return false
	}
	var paths []string
	for p := range reads {
		if within(p, r.Root) {
			paths = append(paths, p)
		}
	}
	stamps, err := r.lookAll(paths)
	if err != nil {
		return false
	}
	for p, s := range stamps {
		if s == (stamp{}) && reads[p] || s != (stamp{}) && !s.before(bin[1]) {
			return false
		}
	}
	return true
}
