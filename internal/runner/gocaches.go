package runner

// gocaches.go — which caches a confined Go build uses, and where it sees them.
//
// Each tile has a build cache and a module cache of its own (goCaches, D78):
// one that builds of several tiles wrote would let one tile put code into
// another's binary. In front of them the server has shared ones
// (sharedcache.go) that no build can write: Go's own library, compiled once,
// and SQLite's packages with their sources. A build asks them through
// `bx __go-cache` (GOCACHEPROG; internal/gocache), which keeps what the build
// compiles in the tile's own cache alone.
//
// What a package compiles to is kept under a key that has the package's
// directory in it, unless it is Go's own. So SQLite's packages are the shared
// ones only for a build that sees its modules where the shared build saw
// them: at modulesPath, the same place in every sandbox. A tile that has a
// cache from an xbind before this one saw them at the workspace's path, and
// every package of its modules would be compiled again at another. Such a
// tile is built exactly as it was, with its own caches alone, which have it
// all: until they are of no more use, when they were deleted or were made with
// another Go than now (modulesPlace, anothergo.go).

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

const (
	// modulesPath is where a build sees the modules it downloaded. It is part
	// of what is compiled: a stack trace of a tile names it. (No workspace can
	// be there, which it would hide.)
	modulesPath = "/run/gomod"
	// helperDir is where a build sees the cache helper and the shared caches.
	helperDir = "/run/go-cache"
)

// goBuilds is what the runner keeps of Go builds.
type goBuilds struct {
	shared shared       // sharedcache.go: the server's caches
	onto   buildsUnder  // uptodate.go: the builds under way, by their output
	under  sync.RWMutex // each has it while it runs, and StopBuilds alone, to wait for them
}

// ctx ends as xbind stops, and the builds with it. (It doesn't where isolation
// is off.)
func (b *goBuilds) ctx() context.Context { return cmp.Or(b.shared.ctx, context.Background()) }

// cacheUse is how a build uses the caches. The zero value: the tile's own
// alone, each at its own path.
type cacheUse struct {
	constant bool         // its modules are at modulesPath; nothing of the rest without
	library  string       // Go's library, compiled ("": what is compiled is the tile's own alone)
	helper   string       // …and the bx that it is asked through
	sqlite   sharedSQLite // the version of SQLite that its go.mod files name; zero: none
	// sources: SQLite's modules stand in for the tile's module cache, which has
	// nothing to add: they are all that its go.mod files require.
	sources bool
}

// compiles says what a build that begins with an empty cache of its own has to
// compile and nobody has yet: some of the modules that it needs, Go's library.
func (u cacheUse) compiles(needs []string) (modules, library bool) {
	return len(needs) > 0 && !(u.sources && u.sqlite.packages != ""), u.library == ""
}

// modulesAt is where the build sees its modules.
func (g goBuild) modulesAt() string {
	if g.caches.constant {
		return modulesPath
	}
	return g.modcache
}

// binds are those of what is shared, but for the modules' (goBuildCmd).
func (u cacheUse) binds() (out []sandbox.Bind) {
	if u.library != "" {
		out = append(out,
			confine.At(u.helper, helperDir+"/bx", true),       // bind-ok: the bx beside xbind, the host's
			confine.At(u.library, helperDir+"/library", true)) // bind-ok: a shared cache under .xbin/cache/go-shared: xbind's own, read-only in every build
		if u.sqlite.packages != "" {
			out = append(out, confine.At(u.sqlite.packages, helperDir+"/sqlite", true)) // bind-ok: the same
		}
	}
	if u.sqlite.modules != "" {
		out = append(out, confine.RO(u.sqlite.downloads())) // bind-ok: the shared modules' downloads, the same
	}
	return out
}

// env are the go command's settings for the caches; proxy is where its
// modules come from besides.
func (u cacheUse) env(gocache, modcache, proxy string) []string {
	if u.constant {
		modcache = modulesPath
	}
	if u.sqlite.modules != "" {
		proxy = fileURL(u.sqlite.downloads()) + "," + proxy
	}
	out := []string{"GOCACHE=" + gocache, "GOMODCACHE=" + modcache, "GOPROXY=" + proxy}
	if u.library != "" {
		prog := "GOCACHEPROG=" + helperDir + "/bx __go-cache " + helperDir + "/library"
		if u.sqlite.packages != "" {
			prog += " " + helperDir + "/sqlite"
		}
		out = append(out, prog)
	}
	return out
}

// modulesPlaceFile, beside a tile's caches, says where its builds see their
// modules (modulesPlace). No build is given the directory it is in.
const modulesPlaceFile = "modules.json"

// modulesPlace is what modulesPlaceFile holds.
type modulesPlace struct {
	Go string `json:"go"` // the Go that filled the cache (goID)
	At string `json:"at"` // modulesPath, or "" for the module cache's own path
	// Own: the shared modules were tried and weren't all that the build
	// needs: it has its own module cache from then on.
	Own bool `json:"own,omitempty"`
	// Full: a build went well since. Until one has, the next finds next to
	// nothing in the cache, however often one began.
	Full bool `json:"full,omitempty"`
}

// placeOf is where a build with the caches at gocache sees its modules, by the
// Go that id names. known: that is written down as it is.
func placeOf(gocache, id string) (p modulesPlace, known bool) {
	if pathExists(gocache) {
		b, ok := readRegular(filepath.Join(filepath.Dir(gocache), modulesPlaceFile), 1<<10)
		if !ok || json.Unmarshal(b, &p) != nil || p.Go == "" || p.At != "" && p.At != modulesPath {
			return modulesPlace{Go: id}, false // a cache of an xbind that wrote nothing down
		}
		if p.Go == id {
			return p, true
		}
	}
	return modulesPlace{Go: id, At: modulesPath}, false // it starts anew
}

// write puts p down for the caches at gocache.
func (p modulesPlace) write(gocache string) error {
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(filepath.Join(filepath.Dir(gocache), modulesPlaceFile), b, 0o600)
}

// goID names the Go that builds now, by where its programs are and what they
// are like: a distribution mends its Go without another version, and nothing
// that was compiled before is then of use. (Not by their inodes, which a copy
// of the same Go has others of.)
func goID() (string, error) {
	look, err := lookGo(goBuild{})
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, p := range slices.Sorted(maps.Keys(look)) {
		fmt.Fprintf(h, "%s %d %d\n", p, look[p][0], look[p][1])
	}
	return hex.EncodeToString(h.Sum(nil))[:12], nil
}

// sharedFor is what of the shared caches a build uses that sees its modules at
// p and whose go.mod files require needs (deps.Work.Reads): what there is of
// them now.
func (r *Runner) sharedFor(p modulesPlace, needs []string) cacheUse {
	u := cacheUse{constant: p.At != ""}
	if !u.constant || !sharing() {
		return u
	}
	id, ok := r.sharedGo()
	if at := r.sharedLibrary(id); ok && realDir(at) && pathExists(r.builds.shared.Bx) {
		u.library, u.helper = at, r.builds.shared.Bx
	}
	for _, s := range r.openSQLite(id) {
		all := !slices.ContainsFunc(needs, func(m string) bool { return !slices.Contains(s.requires, m) })
		if namesSQLite(needs, s.requires) && (all || u.sqlite.name == "") {
			u.sqlite, u.sources = s, all && !p.Own
		}
	}
	return u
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
	case g.caches.sources && strings.Contains(said, "read-only file system"):
		g.caches.sources, g.place.Own = false, true
		if err := g.place.write(g.gocache); err != nil {
			slog.Warn("go build: where a tile's modules are can't be written down", "component", c.Path, "err", err)
		}
	case g.caches.library != "" && strings.Contains(said, "GOCACHEPROG"):
		_, line, _ := strings.Cut(said, "GOCACHEPROG")
		line, _, _ = strings.Cut(line, "\n")
		slog.Warn("go build: the cache helper failed, this build runs without the shared caches", "component", c.Path, "said", "GOCACHEPROG"+line[:min(len(line), 200)])
		g.caches.library = ""
	default:
		return false
	}
	return true
}
