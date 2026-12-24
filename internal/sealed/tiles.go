package sealed

// tiles.go — the release's builds of its own builtin tiles (D415).
//
// A builtin tile (llm-gw), or an instance of a builtin template (the agent),
// is a copy in the workspace: the workspace's to change, and compiled there.
// Until somebody changes it, what would be compiled is what the release
// itself holds. So a release carries that binary too, beside its sealed
// components' (bin/sealed/tile-<name>-<digest>, listed in the same
// manifest), and the runner takes it in place of a compile while the copy IS
// the release's: every file the build reads, byte for byte, and no other
// beside them.
//
// The copy is written by sandboxes, so all it decides is one bit: the
// release's binary, or a compile as ever. Nothing of the copy is run, kept
// or handed on by this. It is read as xbind reads any tile: no link is
// followed, nothing but a regular file is opened, and no more of it is read
// than the release's own files are long. A write that lands after a file was
// compared is a change like any other: the watcher sees it and the tile is
// built again.
//
// What else a compile depends on must be the release's as well: the path the
// tile is installed at (its go.mod names it), its entry, the SDK, and —
// which the runner checks (stockBuild) — no other module of the workspace
// and no Go setting of the operator's taking part. In every other case the
// tile is compiled.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	xbin "github.com/xbin-dev/xbin"
	"github.com/xbin-dev/xbin/internal/builtins"
	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/jsonc"
)

// tileSource is one builtin with a Go backend: where the release installs it
// by default, and how to render that copy.
type tileSource struct {
	name, installed string
	render          func() (map[string][]byte, error)
}

// tileSources lists the embedded builtin tiles and templates by the path
// each is installed at.
func tileSources() (map[string]tileSource, error) {
	out := map[string]tileSource{}
	add := func(fsys fs.FS, name, installed string, tpl *builtins.InstanceOpts) {
		out[installed] = tileSource{name, installed, func() (map[string][]byte, error) {
			return builtins.RenderTree(fsys, name, installed, installed, tpl)
		}}
	}
	tiles, err := builtins.Load(xbin.BuiltinTilesFS())
	if err != nil {
		return nil, err
	}
	for _, m := range tiles.List() {
		add(xbin.BuiltinTilesFS(), m.Name, m.DefaultPath, nil)
	}
	templates, err := builtins.LoadTemplates(xbin.BuiltinTemplatesFS())
	if err != nil {
		return nil, err
	}
	for _, t := range templates.List() {
		add(xbin.BuiltinTemplatesFS(), t.Name, t.DefaultPath, &builtins.InstanceOpts{})
	}
	return out, nil
}

// buildOf is s as a build: its files are the ones a build of it reads and no
// other — go.mod, go.sum, everything beneath its entry's directory, and an
// xbin.json that says the entry — so the release's build (buildOne, which
// has nothing but them) fails if a build ever reads another. nil for a
// builtin without a Go backend.
func (s tileSource) buildOf() (*Component, error) {
	all, err := s.render()
	if err != nil {
		return nil, fmt.Errorf("builtin %s: %w", s.name, err)
	}
	var man struct{ Runtime, Entry string }
	if err := jsonc.Unmarshal(all["xbin.json"], &man); err != nil {
		return nil, fmt.Errorf("builtin %s: xbin.json: %w", s.name, err)
	}
	if man.Runtime != "go" {
		return nil, nil
	}
	if man.Entry == "" {
		man.Entry = "./backend"
	}
	dir, ok := strings.CutPrefix(man.Entry, "./")
	if !ok || dir == "" || path.Clean(dir) != dir || strings.HasPrefix(dir, "..") {
		return nil, fmt.Errorf("builtin %s: entry %q is not a directory of its own", s.name, man.Entry)
	}
	files := map[string][]byte{}
	for rel, b := range all {
		if rel == "go.mod" || rel == "go.sum" || strings.HasPrefix(rel, dir+"/") {
			files[rel] = b
		}
	}
	files["xbin.json"] = []byte(fmt.Sprintf("{%q: %q}\n", "entry", man.Entry))
	return &Component{Spec: Spec{Name: "tile-" + s.name}, Path: "builtin:" + s.name, Files: files,
		Digest: digest(files), Runtime: "go", entry: man.Entry}, nil
}

// AddTiles gives the set the release's builds of its builtin tiles as well:
// Build, BuildNames and CheckBuilds then cover them. (The release's tool
// asks for it; a booted xbind's set has its components alone.)
func (s *Set) AddTiles() error {
	src, err := tileSources()
	if err != nil {
		return err
	}
	for _, installed := range slices.Sorted(maps.Keys(src)) {
		c, err := src[installed].buildOf()
		if err != nil {
			return err
		}
		if c != nil {
			s.tiles = append(s.tiles, c)
		}
	}
	return nil
}

// TileBuilds answers the release's builds of builtin tiles in one install
// (Of). It reads nothing until it is asked.
type TileBuilds struct {
	dir string // bin/sealed beside xbind

	once sync.Once
	err  error
	man  BuildManifest
	src  map[string]tileSource

	mu   sync.Mutex
	made map[string]*Component // installed path → its build, rendered when first asked for
	sdk  struct {              // the SDK last hashed: where, its files' stamps then (treeStamp), its digest
		dir, stamp, sum string
	}
}

// NewTileBuilds is the builds in dir.
func NewTileBuilds(dir string) *TileBuilds {
	return &TileBuilds{dir: dir, made: map[string]*Component{}}
}

// Of answers the release's build of the backend of the tile installed at
// tile, whose directory is rel beneath root, its manifest's entry entry —
// or why there is none for it as it is now: it is compiled then. sdk is the
// directory a compile of it would take the xbin SDK from.
func (t *TileBuilds) Of(tile, entry, root, rel, sdk string) (bin, why string) {
	c, why := t.build(tile)
	switch {
	case why != "":
		return "", why
	case entry != c.entry:
		return "", "its entry is not the release's"
	}
	e := t.man.Builds[BuildName(c)]
	if e.OS != runtime.GOOS || e.Arch != runtime.GOARCH {
		return "", "the install's build is for " + e.OS + "/" + e.Arch
	}
	if err := sameFiles(root, rel, strings.TrimPrefix(entry, "./"), c.Files); err != nil {
		return "", err.Error()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if sum := t.sdkDigest(sdk); sum == "" || sum != e.SDK {
		return "", "the xbin SDK is not the release's"
	}
	p := filepath.Join(t.dir, BuildName(c))
	if now, ok := stampOf(os.Stat(p)); ok && now == c.prebuiltAt {
		return p, ""
	}
	why, _, read := t.man.mismatch(c, p)
	switch {
	case why != "":
		return "", "the install's build " + why
	case !executable(p):
		return "", "the install's build can't be executed"
	}
	c.prebuiltAt = read
	return p, ""
}

// build is the build of the builtin installed at tile, when the install
// lists one of this release's source.
func (t *TileBuilds) build(tile string) (*Component, string) {
	t.once.Do(func() {
		if t.man, t.err = ReadManifest(t.dir); t.err == nil {
			t.src, t.err = tileSources()
		}
	})
	if t.err != nil {
		return nil, t.err.Error()
	}
	s, ok := t.src[tile]
	if !ok {
		return nil, "it is not a builtin at the path the release installs it at"
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	c, ok := t.made[tile]
	if !ok {
		var err error
		if c, err = s.buildOf(); err != nil {
			return nil, err.Error()
		}
		t.made[tile] = c
	}
	switch {
	case c == nil:
		return nil, "it has no Go backend"
	case t.man.Builds[BuildName(c)].Source != c.Digest:
		return nil, "the install has no build of it"
	}
	return c, ""
}

// sdkDigest is TreeDigest of the SDK at dir ("" when it can't be read), its
// files read again only when one of them was replaced or written since
// (t.mu held).
func (t *TileBuilds) sdkDigest(dir string) string {
	if dir == "" {
		return ""
	}
	stamp := treeStamp(dir)
	if stamp != "" && dir == t.sdk.dir && stamp == t.sdk.stamp {
		return t.sdk.sum
	}
	sum, err := TreeDigest(dir)
	if err != nil {
		return ""
	}
	if stamp != "" && treeStamp(dir) == stamp {
		t.sdk.dir, t.sdk.stamp, t.sdk.sum = dir, stamp, sum
	}
	return sum
}

// errNotStock is a tile whose build would read something else than the
// release's files.
var errNotStock = errors.New("it is not the release's copy")

// sameFiles reports whether a build of the tile at root/rel reads exactly
// files: each is there with those bytes, and beneath dir, its entry's
// directory, there is nothing else. files' xbin.json is the entry's record,
// not the tile's manifest, which says much that no build reads.
//
// The tile is written by sandboxes. Every open is by its path from root with
// no link anywhere on it, never blocks, and gives regular files and
// directories only (fsutil.OpenNoSymlinks); a file is read no further than
// one byte past the release's, a directory listed no further than one entry
// past the release's.
func sameFiles(root, rel, dir string, files map[string][]byte) error {
	differs := func(name, how string) error { return fmt.Errorf("%w: %s %s", errNotStock, name, how) }
	want := map[string]map[string]bool{dir: {}} // directory → its entries → whether each is a directory
	for name := range files {
		for p, isDir := name, false; strings.HasPrefix(p, dir+"/"); p, isDir = path.Dir(p), true {
			up := path.Dir(p)
			if want[up] == nil {
				want[up] = map[string]bool{}
			}
			want[up][path.Base(p)] = isDir
		}
	}
	for _, d := range slices.Sorted(maps.Keys(want)) {
		f, err := fsutil.OpenNoSymlinks(root, path.Join(rel, d))
		if err != nil {
			return differs(d, "can't be listed")
		}
		ents, err := f.ReadDir(len(want[d]) + 1)
		f.Close()
		if err != nil && !errors.Is(err, io.EOF) || len(ents) != len(want[d]) {
			return differs(d, "holds other files")
		}
		for _, e := range ents {
			if isDir, ok := want[d][e.Name()]; !ok || isDir != e.IsDir() {
				return differs(path.Join(d, e.Name()), "is not of it")
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if name == "xbin.json" {
			continue
		}
		f, err := fsutil.OpenNoSymlinks(root, path.Join(rel, name))
		if err != nil {
			return differs(name, "can't be read")
		}
		got, err := io.ReadAll(io.LimitReader(f, int64(len(files[name]))+1))
		f.Close()
		if err != nil || !bytes.Equal(got, files[name]) {
			return differs(name, "was changed")
		}
	}
	if _, ok := files["go.sum"]; !ok {
		f, err := fsutil.OpenNoSymlinks(root, path.Join(rel, "go.sum"))
		if err == nil {
			f.Close()
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return differs("go.sum", "is not of it")
		}
	}
	return nil
}
