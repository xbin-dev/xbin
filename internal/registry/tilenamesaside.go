package registry

// tilenamesaside.go — a tile a creation route makes at a path starts with
// none of the runtime state a removed tile left under its names, unless its
// creator is the person recorded as the path's owner (broker
// claimTileNames: a person re-creating their own tile keeps everything; an
// org's or the workspace's path has no such person). That is the state of
// the path and of every path under it that holds a claim — a nested tile's,
// a directory's from before (the template, clone or repository written
// there may bring the nested tile back): their terminal layers whatever
// they hold or record, their directories' layers, env layers, builds, Go
// caches, logs, people's prefs buckets, and the tile sandboxes their
// managers defined (their definitions and state, parked by the broker:
// tilesbx ParkTile). Whoever next made a tile there mounted that layer in
// every terminal, built with those caches and ran those sandboxes (review
// F7, S1; third review B2). They are moved, never deleted, into
// .xbin/aside/<UTC time>-<key>[-<n>]/, each under its workspace-relative
// path, beside a moved.json naming the path and what came from where — for
// an admin to look at, put back by hand, or remove; xbind never deletes
// anything there. Only the creation routes do this — never a scan, so a
// branch restored, a tile made while xbind was downgraded and a directory
// that becomes a tile keep theirs. Any error fails the create before
// anything is claimed. What stays is said too (kept): the vault and
// resource data (a member is refused a path that still has them, broker
// pathLeftovers; an admin's create keeps them, as before), PR and backup
// records.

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

// Aside is one move aside: where it went, for which path, when, what
// moved (workspace-relative, as it was; each is under the same path in
// Dir) and what stayed (kept). Dir is "" when nothing moved.
type Aside struct {
	Dir     string    `json:"dir,omitempty"`
	Path    string    `json:"path"`
	Time    time.Time `json:"time"`
	Moved   []string  `json:"moved"`
	Kept    []string  `json:"kept,omitempty"`    // the removed tile's records and data left in place
	Parked  []string  `json:"parked,omitempty"`  // of Moved, the tile sandboxes' (tilesbx ParkTile; UnparkTile brings them back)
	Bytes   int64     `json:"bytes,omitempty"`   // GET /tile-names: what it holds now
	Partial bool      `json:"partial,omitempty"` // Bytes counts only the first maxAsideWalk entries
	Error   string    `json:"error,omitempty"`   // the move that failed (the create too)
}

// asideTargets are path and the paths under it that hold a claim.
func (r *Registry) asideTargets(path string) []string {
	n := &r.names
	n.mu.Lock()
	defer n.mu.Unlock()
	out := []string{path}
	if n.load(r.Root) != nil {
		return out
	}
	for _, p := range n.comp {
		if strings.HasPrefix(p, path+"/") {
			out = append(out, p)
		}
	}
	slices.Sort(out[1:])
	return out
}

// runtimeStores lists what a create at path moves aside (move) and what it
// leaves (kept), on disk now, for path and every claimed path under it but
// those keep says are the creator's own (a person re-creating their tile:
// broker claimTileNames): its terminal layer, its directories' (DirKeys of
// its name), its env layers, build, Go caches, log, tile-sandbox state and
// people's prefs buckets (main's, its directories', its deployments');
// kept: its vault, resource data, PRs and backup records.
func (r *Registry) runtimeStores(path string, keep func(target string) bool) (move, kept []string) {
	var targets []string
	for _, t := range r.asideTargets(path) {
		if keep == nil || !keep(t) {
			targets = append(targets, t)
		}
	}
	if len(targets) == 0 {
		return nil, nil
	}
	cks := map[string]bool{}
	for _, t := range targets {
		cks[util.CompKey(t)] = true
	}
	var dirLayers []string
	if ents, err := os.ReadDir(filepath.Join(r.Root, ".xbin", "term")); err == nil { // xbind's own tree
		for _, e := range ents {
			if t, ok := util.DirKeyTile(e.Name()); ok && cks[t] {
				dirLayers = append(dirLayers, ".xbin/term/"+e.Name())
			}
		}
	}
	var prefs []string
	users, _ := os.ReadDir(filepath.Join(r.Root, "data", "prefs")) // xbind's own
	for _, u := range users {
		if !u.IsDir() {
			continue
		}
		dir := "data/prefs/" + u.Name()
		buckets, _ := os.ReadDir(filepath.Join(r.Root, filepath.FromSlash(dir)))
		for _, b := range buckets {
			name, ok := strings.CutSuffix(b.Name(), ".json")
			if !ok || b.IsDir() {
				continue
			}
			if t, isDir := util.DirKeyTile(name); cks[name] || isDir && cks[t] {
				prefs = append(prefs, dir+"/"+b.Name())
			}
		}
		for _, t := range targets {
			prefs = append(prefs, dir+"/.deployments/"+util.TileKey(t))
		}
	}
	for _, t := range targets {
		ck := util.CompKey(t)
		move = append(move, ".xbin/term/"+ck, ".xbin/env/"+ck, ".xbin/build/"+ck, ".xbin/cache/tile/"+ck, ".xbin/log/"+ck+".log", ".xbin/sbx/"+ck)
		kept = append(kept, "data/vault/"+ck+".json", "data/prs/"+ck, "data/backup-refs/"+ck+".json", "data/backup-refs/partitions/"+ck+".json")
		kept = append(kept, scopeStores(util.ScopeKey(t))...)
	}
	move = append(append(move, dirLayers...), prefs...)
	slices.Sort(move)
	return present(r.Root, slices.Compact(move)), present(r.Root, kept)
}

// LayersToMove are the terminal layers MoveAsideFor(path, keep) would move
// (their keys): what a creation route holds while it moves them.
func (r *Registry) LayersToMove(path string, keep func(target string) bool) []string {
	rels, _ := r.runtimeStores(path, keep)
	var out []string
	for _, rel := range rels {
		if k, ok := strings.CutPrefix(rel, ".xbin/term/"); ok {
			out = append(out, k)
		}
	}
	return out
}

// MoveAsideFor moves path's runtime state aside after a creation route
// claims its names and before it writes the tile (see above) and says what
// moved and what stayed (nil: nothing was there). keep: the claimed paths
// whose stores are the creator's own. park, when the path has tile
// sandboxes, puts them into the aside directory first (stopped, their
// definitions and state: tilesbx ParkTile) and says what moved. On an
// error what moved stays where it went, recorded, and the create must put
// it back (PutBack) and fail.
func (r *Registry) MoveAsideFor(path string, keep func(target string) bool, park func(dir string) ([]string, error)) (*Aside, error) {
	rels, kept := r.runtimeStores(path, keep)
	now := time.Now().UTC()
	a := &Aside{Path: path, Time: now, Moved: []string{}, Kept: kept}
	if len(rels) == 0 && park == nil {
		if len(kept) == 0 {
			return nil, nil
		}
		return a, nil
	}
	parent := filepath.Join(r.Root, filepath.FromSlash(asideDir))
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return nil, err
	}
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
	a.Dir = asideDir + "/" + name
	dir := filepath.Join(parent, name)
	var moveErr error
	if park != nil { // first: it stops the sandboxes before their state moves
		moved, err := park(dir)
		a.Moved, a.Parked = append(a.Moved, moved...), moved
		if err != nil {
			moveErr = fmt.Errorf("putting the tile sandboxes aside: %w", err)
		}
		rels, _ = r.runtimeStores(path, keep) // what the park moved is gone
	}
	for _, rel := range rels {
		if moveErr != nil {
			break
		}
		from := filepath.Join(r.Root, filepath.FromSlash(rel))
		to := filepath.Join(dir, filepath.FromSlash(rel))
		// from and to lie in xbind's own trees (.xbin/, data/: no sandbox
		// sees them, none can rename an entry on either path); what a sandbox
		// wrote inside the store moves with it, unread
		err := os.MkdirAll(filepath.Dir(to), 0o700)
		if err == nil {
			err = os.Rename(from, to)
		}
		switch {
		case err == nil:
			a.Moved = append(a.Moved, rel)
		case errors.Is(err, syscall.EXDEV):
			moveErr = fmt.Errorf("%s is on another filesystem than %s, so it can't be moved aside: move it out of the way by hand, then create the tile again", rel, asideDir)
		default:
			moveErr = fmt.Errorf("moving %s aside: %w", rel, err)
		}
	}
	if moveErr != nil {
		a.Error = moveErr.Error()
	}
	b, _ := json.MarshalIndent(a, "", " ")
	if err := fsutil.WriteFileAtomicIn(filepath.Join(dir, asideRecord), append(b, '\n'), 0o600); err != nil && moveErr == nil {
		moveErr = fmt.Errorf("recording what was moved aside for %s: %w", path, err)
	}
	slog.Warn("tile names: a new tile's runtime state under its names was a removed tile's — moved aside", "tile", path, "moved", a.Moved, "kept", a.Kept, "to", a.Dir, "err", moveErr)
	return a, moveErr
}

// PutBack undoes a's move aside — a creation route refused after it (the
// rule: a refused create changes nothing): every store that moved goes back
// to its place (none was made there meanwhile: the route holds the path),
// then moved.json and the directories made for them go; the aside directory
// itself goes once empty. A store whose place is taken stays aside, and is
// said. Parked tile sandboxes (data/sandboxes.json#…) are the caller's to
// bring back (tilesbx UnparkTile) first.
func (r *Registry) PutBack(a *Aside) error {
	if a == nil || a.Dir == "" {
		return nil
	}
	dir := filepath.Join(r.Root, filepath.FromSlash(a.Dir))
	var stuck []string
	for i := len(a.Moved) - 1; i >= 0; i-- {
		rel := a.Moved[i]
		if slices.Contains(a.Parked, rel) {
			continue // tile sandboxes: tilesbx UnparkTile
		}
		from := filepath.Join(dir, filepath.FromSlash(rel))
		to := filepath.Join(r.Root, filepath.FromSlash(rel))
		if _, err := os.Lstat(to); err == nil {
			stuck = append(stuck, rel)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			stuck = append(stuck, rel)
			continue
		}
		if err := os.Rename(from, to); err != nil { // both in xbind's own trees
			stuck = append(stuck, rel)
		}
	}
	if len(stuck) > 0 {
		return fmt.Errorf("these stay in %s: %s", a.Dir, strings.Join(stuck, ", "))
	}
	_ = os.Remove(filepath.Join(dir, asideRecord))
	// the mirror's directories, deepest first; each goes only when empty
	var dirs []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			dirs = append(dirs, p)
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = os.Remove(dirs[i])
	}
	if ents, err := os.ReadDir(filepath.Join(r.Root, filepath.FromSlash(asideDir))); err == nil && len(ents) == 0 {
		_ = os.Remove(filepath.Join(r.Root, filepath.FromSlash(asideDir)))
	}
	slog.Info("tile names: a refused create put back what it had moved aside", "tile", a.Path, "moved back", len(a.Moved))
	return nil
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

// NameStorePatterns are the stores named after a storage name, as patterns
// ("data/vault/<CK>.json"): what a tile's delete must move (broker
// tiledelete_stores.go checks it covers each).
func NameStorePatterns() []string {
	out := make([]string, 0, len(nameStores))
	for _, s := range nameStores {
		out = append(out, s.dir+"/<CK>"+s.suffix)
	}
	return append(out, "data/resources/<SK>", "data/resources-enc/<SK>")
}

// RuntimeStorePatterns are the stores a create moves aside (runtimeStores),
// as patterns: what a tile's delete must move too.
func RuntimeStorePatterns() []string {
	return []string{".xbin/term/<CK>", ".xbin/env/<CK>", ".xbin/build/<CK>", ".xbin/cache/tile/<CK>", ".xbin/log/<CK>.log",
		".xbin/sbx/<CK>", ".xbin/term/<DirKey>", "data/prefs/<user>/<CK>.json", "data/prefs/<user>/<DirKey>.json",
		"data/prefs/<user>/.deployments/<TK>"}
}

// RuntimeStoresOf is what a create at path would move aside and leave
// (runtimeStores, every claimed path under it): none after a delete.
func (r *Registry) RuntimeStoresOf(path string) (move, kept []string) {
	return r.runtimeStores(path, nil)
}

// StoresUnder is what xbind keeps under path's names that a new tile there
// would read (unexplainedUnder, its scope data key's data whoever holds it):
// none after a delete.
func (r *Registry) StoresUnder(path string) []string {
	return present(r.Root, append(localStores(util.CompKey(path)), scopeStores(util.ScopeKey(path))...))
}
