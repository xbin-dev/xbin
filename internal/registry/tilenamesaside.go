package registry

// tilenamesaside.go — a tile a creation route makes at a path starts with
// none of the runtime state a removed tile left under its names, unless its
// creator is the person recorded as the path's owner (broker
// claimTileNames: a person re-creating their own tile keeps everything; an
// org's or the workspace's path has no such person). A removed tile's
// terminal layer — whatever it holds or records — its directories' layers,
// its env layers, build, Go caches and log stay on disk under its names, and
// whoever next made a tile there mounted that layer in every terminal and
// built with those caches (review F7, S1). They are moved, never deleted,
// into .xbin/aside/<UTC time>-<key>[-<n>]/ (xbind's own: no sandbox sees
// .xbin/), beside a moved.json naming the path and what came from where, for
// an admin to look at, put back by hand, or remove; xbind never deletes
// anything there. Only the creation routes do this — never a scan, so a
// branch restored, a tile made while xbind was downgraded and a directory
// that becomes a tile keep theirs. Any error fails the create before
// anything is claimed. The vault and resource data are not moved: a member
// is refused a path that still has them (broker pathLeftovers); an admin's
// create keeps them, as before.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/util"
)

// asideDir is where moved-aside runtime state goes, under the workspace.
const asideDir = ".xbin/aside"

// asideRecord is the record beside what was moved, in each aside directory.
const asideRecord = "moved.json"

// Aside is one move aside: where it went, for which path, when, and what
// (workspace-relative, as it was). Each moved store keeps its name in Dir,
// prefixed by its tree: term-<key>, env-<key>, build-<key>, tile-<key> (the
// Go caches), log-<key>.log.
type Aside struct {
	Dir     string    `json:"dir"`
	Path    string    `json:"path"`
	Time    time.Time `json:"time"`
	Moved   []string  `json:"moved"`
	Bytes   int64     `json:"bytes,omitempty"`   // GET /tile-names: what it holds now
	Partial bool      `json:"partial,omitempty"` // Bytes counts only the first maxAsideWalk entries
	Error   string    `json:"error,omitempty"`   // the move that failed (the create too)
}

// runtimeStores lists the runtime state named after path on disk now: its
// terminal layer, its directories' (DirKeys of its name, and the layers
// the first boot found for directories beneath it), its env layers, build,
// Go caches and log.
func (r *Registry) runtimeStores(path string) []string {
	ck := util.CompKey(path)
	rels := []string{".xbin/term/" + ck}
	if ents, err := os.ReadDir(filepath.Join(r.Root, ".xbin", "term")); err == nil { // xbind's own tree
		for _, e := range ents {
			if t, ok := util.DirKeyTile(e.Name()); ok && t == ck {
				rels = append(rels, ".xbin/term/"+e.Name())
			}
		}
	}
	r.mu.RLock()
	for d := range r.layerAlias {
		if strings.HasPrefix(d, path+"/") {
			rels = append(rels, ".xbin/term/"+util.CompKey(d))
		}
	}
	r.mu.RUnlock()
	rels = append(rels, ".xbin/env/"+ck, ".xbin/build/"+ck, ".xbin/cache/tile/"+ck, ".xbin/log/"+ck+".log")
	slices.Sort(rels[1:])
	return present(r.Root, slices.Compact(rels))
}

// MoveAsideFor moves path's runtime state aside before a creation route
// claims its names (see above) and says what moved (nil: nothing was
// there). On an error what moved stays where it went, recorded, and the
// create must fail.
func (r *Registry) MoveAsideFor(path string) (*Aside, error) {
	rels := r.runtimeStores(path)
	if len(rels) == 0 {
		return nil, nil
	}
	parent := filepath.Join(r.Root, filepath.FromSlash(asideDir))
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	base := now.Format("20060102T150405Z") + "-" + util.CompKey(path)
	var name string
	for i := 1; name == ""; i++ { // a second create in the same second gets its own
		cand := base
		if i > 1 {
			cand += "-" + strconv.Itoa(i)
		}
		switch err := os.Mkdir(filepath.Join(parent, cand), 0o700); {
		case err == nil:
			name = cand
		case !errors.Is(err, fs.ErrExist) || i >= 1000:
			return nil, err
		}
	}
	a := &Aside{Dir: asideDir + "/" + name, Path: path, Time: now, Moved: []string{}}
	var moveErr error
	for _, rel := range rels {
		from := filepath.Join(r.Root, filepath.FromSlash(rel))
		to := filepath.Join(parent, name, filepath.Base(filepath.Dir(from))+"-"+filepath.Base(from))
		if err := os.Rename(from, to); err != nil {
			if errors.Is(err, syscall.EXDEV) {
				err = fmt.Errorf("%s is on another filesystem than %s, so it can't be moved aside: move it out of the way by hand, then create the tile again", rel, asideDir)
			} else {
				err = fmt.Errorf("moving %s aside: %w", rel, err)
			}
			moveErr, a.Error = err, err.Error()
			break
		}
		a.Moved = append(a.Moved, rel)
	}
	b, _ := json.MarshalIndent(a, "", " ")
	if err := fsutil.WriteFileAtomicIn(filepath.Join(parent, name, asideRecord), append(b, '\n'), 0o600); err != nil && moveErr == nil {
		moveErr = fmt.Errorf("recording what was moved aside for %s: %w", path, err)
	}
	slog.Warn("tile names: a new tile's runtime state under its names was a removed tile's — moved aside", "tile", path, "moved", a.Moved, "to", a.Dir, "err", moveErr)
	return a, moveErr
}

// maxAsideWalk bounds the entries counted for one aside directory's size.
const maxAsideWalk = 200_000

// AsideDirs lists what was moved aside, newest first, with what each holds
// now (GET /tile-names). Nothing in .xbin/aside is ever deleted by xbind.
func (r *Registry) AsideDirs() []Aside {
	parent := filepath.Join(r.Root, filepath.FromSlash(asideDir))
	ents, err := os.ReadDir(parent) // xbind's own tree
	if err != nil {
		return []Aside{}
	}
	out := []Aside{}
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		a := Aside{Dir: asideDir + "/" + e.Name()}
		if b, err := os.ReadFile(filepath.Join(parent, e.Name(), asideRecord)); err == nil { // written by xbind; no sandbox reaches it
			_ = json.Unmarshal(b, &a)
			a.Dir = asideDir + "/" + e.Name()
		}
		n := 0
		_ = filepath.WalkDir(filepath.Join(parent, e.Name()), func(_ string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if n++; n > maxAsideWalk {
				a.Partial = true
				return filepath.SkipAll
			}
			if fi, err := d.Info(); err == nil && fi.Mode().IsRegular() { // Lstat: no link followed
				a.Bytes += fi.Size()
			}
			return nil
		})
		out = append(out, a)
	}
	slices.SortFunc(out, func(x, y Aside) int { return strings.Compare(y.Dir, x.Dir) })
	return out
}
