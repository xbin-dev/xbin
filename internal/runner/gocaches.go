package runner

// gocaches.go — which caches a confined Go build uses, and where it sees them.
//
// Each tile has a build cache and a module cache of its own (goCaches, D78):
// one that builds of several tiles wrote would let one tile put code into
// another's binary. In front of them the server has shared ones
// (sharedcache.go) that no build can write: Go's own library, compiled once,
// and SQLite's packages with their sources. A build whose go command knows
// GOCACHEPROG (Go 1.24) asks them through `bx __go-cache` (internal/gocache),
// which keeps what the build compiles in the tile's own cache alone.
//
// What a package compiles to is kept under a key that has the package's
// directory in it, unless it is Go's own. So SQLite's packages are the shared
// ones only for a build that sees its modules where the shared build saw
// them: at modulesPath, the same place in every sandbox. A tile that has a
// cache from an xbind before this one saw them at the workspace's path, and
// every package of its modules would be compiled again at another. Such a
// tile keeps its place until its cache is of no more use: when it was
// deleted, or was made with another Go than now (modulesPlace).

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/deps"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

const (
	// modulesPath is where a build sees the modules it downloaded. It is part
	// of what is compiled: a stack trace of a tile names it.
	modulesPath = "/gomod"
	// helperDir is where a build sees the cache helper and the shared caches.
	helperDir = "/run/go-cache"
)

// goBuilds is what the runner keeps of Go builds.
type goBuilds struct {
	shared shared      // sharedcache.go: the server's caches
	onto   buildsUnder // uptodate.go: the builds under way, by their output
}

// cacheUse is how a build uses the caches. The zero value: the tile's own
// alone, each at its own path.
type cacheUse struct {
	constant bool        // its modules are at modulesPath
	shared   sharedPaths // what of the server's caches it asks
	// sources is the shared module cache that stands in for the tile's own,
	// which has nothing to add: it holds all that the build's go.mod files
	// require. "": the tile's own.
	sources string
}

// sqliteAt is where a build sees the packages of the version of SQLite that is
// at i in sharedPaths.sqlite.
func sqliteAt(i int) string { return helperDir + "/sqlite" + strconv.Itoa(i) }

// modulesAt is where the build sees its modules.
func (g goBuild) modulesAt() string {
	if g.caches.constant {
		return modulesPath
	}
	return g.modcache
}

// binds are those of the shared caches that a build asks.
func (u cacheUse) binds() (out []sandbox.Bind) {
	if u.shared.library != "" {
		out = append(out,
			confine.At(u.shared.helper, helperDir+"/bx", true),       // bind-ok: the bx beside xbind, the host's
			confine.At(u.shared.library, helperDir+"/library", true)) // bind-ok: a shared cache under .xbin/cache/go-shared: xbind's own, read-only in every build
	}
	for i, s := range u.shared.sqlite {
		if u.constant && s.packages != "" {
			out = append(out, confine.At(s.packages, sqliteAt(i), true)) // bind-ok: a shared cache under .xbin/cache/go-shared, as the library
		}
		out = append(out, confine.RO(s.downloads())) // bind-ok: the shared modules' downloads under .xbin/cache/go-shared: xbind's own
	}
	return out
}

// env are the go command's settings for the caches; proxy is where its
// modules come from besides.
func (u cacheUse) env(gocache, modcache, proxy string) []string {
	if u.constant {
		modcache = modulesPath
	}
	for _, s := range slices.Backward(u.shared.sqlite) {
		proxy = fileURL(s.downloads()) + "," + proxy
	}
	out := []string{"GOCACHE=" + gocache, "GOMODCACHE=" + modcache, "GOPROXY=" + proxy}
	if u.shared.library == "" {
		return out
	}
	prog := "GOCACHEPROG=" + helperDir + "/bx __go-cache "
	if !u.constant {
		prog += "-keep " // a tile from before: an xbind without shared caches would find Go's library gone
	}
	prog += helperDir + "/library"
	for i, s := range u.shared.sqlite {
		if u.constant && s.packages != "" {
			prog += " " + sqliteAt(i)
		}
	}
	return append(out, prog)
}

// modulesPlaceFile, beside a tile's caches, says where its builds see their
// modules (modulesPlace). No build is given the directory it is in.
const modulesPlaceFile = "modules.json"

// modulesPlace is what modulesPlaceFile holds.
type modulesPlace struct {
	Go string `json:"go"` // the toolchain that filled the cache
	At string `json:"at"` // modulesPath, or "" for the module cache's own path
	// Own: the shared modules were tried and weren't all that the build
	// needs: it has its own module cache from then on.
	Own bool `json:"own,omitempty"`
}

// placeOf is where a build with the caches at gocache sees its modules, by a
// Go of version. known: that is written down as it is.
func placeOf(gocache, version string) (p modulesPlace, known bool) {
	if pathExists(gocache) {
		b, ok := readRegular(filepath.Join(filepath.Dir(gocache), modulesPlaceFile), 1<<10)
		if !ok || json.Unmarshal(b, &p) != nil || p.Go == "" || p.At != "" && p.At != modulesPath {
			return modulesPlace{Go: version}, false // a cache of an xbind that wrote nothing down
		}
		if p.Go == version {
			return p, true
		}
	}
	return modulesPlace{Go: version, At: modulesPath}, false // it starts anew
}

// write puts p down for the caches at gocache.
func (p modulesPlace) write(gocache string) error {
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return writeUnsynced(filepath.Join(filepath.Dir(gocache), modulesPlaceFile), b)
}

// writeUnsynced puts data at path in one step and doesn't wait for the drive:
// what a power cut leaves of it doesn't parse, and is made again.
func writeUnsynced(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// cachesFor is how a build of w with the caches at gocache uses them now, and
// what is then to be put down of it before the build begins (nil: nothing).
// Without a sandbox nothing can be shown at another path.
func (r *Runner) cachesFor(gocache string, w *deps.Work) (u cacheUse, put *modulesPlace) {
	tc, err := hostToolchain()
	if err != nil || !confine.Isolated() {
		return cacheUse{}, nil
	}
	p, known := placeOf(gocache, tc.version)
	if within(r.Root, modulesPath) {
		p.At = "" // the workspace is there itself, and the modules would hide it
	}
	if !known {
		put = &p
	}
	u = cacheUse{constant: p.At == modulesPath, shared: r.sharedPaths()}
	if u.constant && !p.Own && w != nil {
		_, needs := w.Reads()
		for _, s := range u.shared.sqlite {
			if !slices.ContainsFunc(needs, func(m string) bool { return !slices.Contains(s.requires, m) }) {
				u.sources = s.modules
				break
			}
		}
	}
	return u, put
}

// withLess takes away from g what the go command says made the build fail and
// that it can do without, and reports whether it is to be run again.
//
//   - Something isn't among the shared modules although the go.mod files name
//     nothing else: a package of a module that SQLite needs only the go.mod
//     of, a toolchain. The tile has its own module cache from now on.
//   - The cache helper ended or didn't start: this build does without it.
//
// A tile whose own errors read the same is built twice before it hears them.
func (r *Runner) withLess(c *registry.Component, g *goBuild, said string) bool {
	switch {
	case g.caches.sources != "" && strings.Contains(said, "read-only file system"):
		g.caches.sources = ""
		if p, known := placeOf(g.gocache, goVersion()); known {
			p.Own = true
			if err := p.write(g.gocache); err != nil {
				slog.Warn("go build: where a tile's modules are can't be written down", "component", c.Path, "err", err)
			}
		}
	case g.caches.shared.library != "" && strings.Contains(said, "GOCACHEPROG"):
		_, line, _ := strings.Cut(said, "GOCACHEPROG")
		line, _, _ = strings.Cut(line, "\n")
		slog.Warn("go build: the cache helper failed, this build runs without the shared caches", "component", c.Path, "said", "GOCACHEPROG"+line[:min(len(line), 200)])
		g.caches.shared = g.caches.shared.uncompiled()
	default:
		return false
	}
	return true
}

// goVersion is the version of the Go that builds.
func goVersion() string {
	tc, _ := hostToolchain()
	return tc.version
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
