package runner

// stock.go — a builtin tile nobody has changed runs the release's own build
// of its backend, and is compiled from the day somebody does (D415;
// sealed.TileBuilds has the comparison, and why the tile can't choose what
// runs).

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"

	"github.com/xbin-dev/xbin/internal/deps"
	"github.com/xbin-dev/xbin/internal/registry"
)

// StockHook is the release's builds of its builtin tiles, as boot installs
// them.
type StockHook struct {
	// StockBuild answers the release's build of the backend of the tile
	// installed at tile, its directory rel beneath root, when a build of it
	// with entry and the xbin SDK at sdk would read the release's files and
	// no other; else why not. nil: every tile is compiled.
	StockBuild func(tile, entry, root, rel, sdk string) (bin, why string)
}

// stockBuild is the release's build of c's work tree, when compiling it
// would compile what the release did: c's own files are the release's
// (StockBuild), nothing else of the workspace is part of the build — no
// module of another tile, no line of a hand-managed go.work — and the
// operator gave go no setting that changes what it makes.
func (r *Runner) stockBuild(c *registry.Component) (string, bool) {
	sdk := deps.SDKPath()
	if r.StockBuild == nil || c.Sealed || c.CodeRoot != "" || sdk == "" || goSettings() {
		return "", false
	}
	sdk, err := filepath.Abs(sdk)
	if err != nil || within(sdk, r.Root) { // the workspace's own, which people write
		return "", false
	}
	entry := goEntry(c.Manifest)
	root, rel := r.readRoot(c.Dir)
	bin, why := r.StockBuild(c.Path, entry, root, rel, sdk)
	if why != "" || !r.buildsAlone(c, entry, sdk) {
		return "", false
	}
	return bin, true
}

// buildsAlone: the go.work a build of c's work tree would get (buildWork)
// is the one its own module gets in a workspace that holds nothing else.
func (r *Runner) buildsAlone(c *registry.Component, entry, sdk string) bool {
	w, ok := r.buildWork(c, entry, "", nil)
	if !ok || len(w.Uses) != 1 || w.Uses[0].Dir != filepath.Clean(c.Dir) {
		return false
	}
	return bytes.Equal(w.GoWork, deps.BuildWork(deps.Build{Tile: c.Path, Own: w.Uses, SDK: sdk}).GoWork)
}

// goSettings reports an operator's setting that changes what go builds, or
// names the toolchain that must (passGoEnv has the ones a build gets).
func goSettings() bool {
	for _, k := range []string{"GOFLAGS", "GOAMD64", "GOARM64", "GOEXPERIMENT"} {
		if os.Getenv(k) != "" {
			return true
		}
	}
	return goNamed()
}

// goNamed reports whether the operator has named the release of Go that builds.
func goNamed() bool {
	return !slices.Contains([]string{"", "local", "auto"}, os.Getenv("GOTOOLCHAIN"))
}
