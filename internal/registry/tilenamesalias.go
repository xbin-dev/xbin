package registry

// tilenamesalias.go — terminal layers from before this version. Until now a
// session's layer was .xbin/term/<util.CompKey(its directory)>, for a tile
// and for a directory inside one alike; a directory's is now
// util.DirKey(tile, directory) (tilenameskeys.go), which can't be ground
// into anyone else's. The layers already on disk are not renamed, moved or
// deleted. At the first boot only (no table, and no state this version
// makes — a DirKey layer, .xbin/aside — so not a table moved aside later),
// a layer goes to a directory when all of these hold:
//
//   - its name is no tile's, scope's or recorded path's (those keep theirs);
//   - nothing but the layer is kept under its name (a vault, a build, a log
//     there: a removed tile's, not a directory's);
//   - exactly one directory of the walked workspace has that CompKey, and it
//     lies inside a registered tile, in no inert entry;
//   - no path xbind knows of — a tile, a scope, a contested or recorded
//     path, its own tile and that tile's ancestors aside — shares the
//     directory's first 24 bytes (in CompKey's "/" → "~" spelling). Another
//     tile's tree is what a ground directory needs: the victim's directory
//     may simply not be on disk at that boot (its tile offloaded, another
//     branch checked out), leaving the ground one the only candidate
//     (third review A1). A collision inside one tile is its writers' own.
//
// The table then records it (layers) as the directory's claim of the name,
// and the directory's sessions keep mounting it (LayerKey). Any other old
// layer stays on disk unused, listed as state no claim explains
// (tilenamesorphans.go); its directory's terminals start from a fresh
// layer, and a directory that would take its name later stays unregistered
// until an admin assigns it (admit, S3). The walk skips hidden directories,
// node_modules and deps, where no session opens: a layer of one is never
// attributed. After the first boot the list is never extended: no request
// and no later directory adds to it.

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/util"
)

// oldLayerKeys are the names under .xbin/term that may be a directory's
// layer from before, each with no directory yet: not the root layer, not a
// staged view (layers.List), not a DirKey. None when this version has run
// here already (a DirKey layer, .xbin/aside): the table was moved aside,
// and the tree is no longer the upgrade's — every directory starts fresh.
func oldLayerKeys(root string) map[string][]string {
	ents, err := os.ReadDir(filepath.Join(root, ".xbin", "term")) // xbind's own tree; no entry is followed
	if err != nil {
		return nil
	}
	out := map[string][]string{}
	for _, e := range ents {
		name := e.Name()
		if !e.IsDir() || name == "_root" || strings.HasPrefix(name, "view-") || strings.HasPrefix(name, ".") {
			continue
		}
		if _, ok := util.DirKeyTile(name); ok {
			slog.Warn("tile names: no table, but this version has run here (a directory's terminal layer " + name + "): no layer from before is attributed to a directory; their terminals start fresh")
			return nil
		}
		out[name] = nil
	}
	if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(asideDir))); err == nil && len(out) > 0 {
		slog.Warn("tile names: no table, but this version has run here (" + asideDir + "): no layer from before is attributed to a directory; their terminals start fresh")
		return nil
	}
	return out
}

// keyBase is the part of util.CompKey(p) a path's first 24 bytes make
// ("/" → "~"): two paths can share a CompKey only when it is equal.
func keyBase(p string) string {
	k := util.CompKey(p)
	return k[:len(k)-9] // "-" and 8 hex digits
}

// aliasLayers records, at the first boot, the one directory each old
// layer is for (see above). cands: each old layer's name → the walked
// directories whose CompKey it is; inTile: whether a directory lies inside
// a registered component (not one itself) and in no inert entry. A name
// with anything else under it — a vault, a build, a log — is a tile's,
// removed with no record, not a directory's (a directory's CompKey names
// only its layer): never aliased, it stays nobody's. Call after admit,
// without n.mu.
func (n *tileNames) aliasLayers(root string, cands map[string][]string, scopes map[string]*ScopeManifest, inTile func(string) bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	known := map[string][]string{} // keyBase → the paths xbind knows of, before any alias
	addKnown := func(p string) { known[keyBase(p)] = append(known[keyBase(p)], p) }
	for _, p := range n.comp {
		addKnown(p)
	}
	for _, p := range n.scope {
		addKnown(p)
	}
	for _, ps := range n.contested {
		for _, p := range ps {
			addKnown(p)
		}
	}
	for p := range scopes {
		if p != "" {
			addKnown(p)
		}
	}
	for key, dirs := range cands {
		if n.comp[key] != "" || len(n.contested[key]) > 0 || len(dirs) != 1 || !inTile(dirs[0]) {
			continue // a tile's own, a recorded path's, or no one directory's: unused (tilenamesorphans.go)
		}
		if others := present(root, localStores(key)); len(others) != 1 || others[0] != ".xbin/term/"+key {
			continue // a removed tile's name: its layer is no directory's
		}
		if sharesPrefix(known[keyBase(dirs[0])], dirs[0]) {
			continue // another tile's tree could have made the name: nobody's
		}
		n.comp[key], n.alias[dirs[0]] = dirs[0], true
		n.gen++
	}
}

// sharesPrefix: one of known (paths with d's keyBase) is no ancestor of d.
func sharesPrefix(known []string, d string) bool {
	for _, p := range known {
		if p != d && !strings.HasPrefix(d, p+"/") {
			return true
		}
	}
	return false
}

// aliasSet is the directories whose layer is their claim; call without n.mu.
func (n *tileNames) aliasSet() map[string]bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := make(map[string]bool, len(n.alias))
	for d := range n.alias {
		if n.comp[util.CompKey(d)] == d {
			out[d] = true
		}
	}
	return out
}

// inTileNotInert: d lies strictly inside a registered component, and no
// refused directory is d or lies between them.
func inTileNotInert(comps map[string]*Component, refused map[string]NameRefusal, d string) bool {
	if _, ok := comps[d]; ok {
		return false
	}
	for p := d; ; {
		if _, ok := refused[p]; ok {
			return false
		}
		i := strings.LastIndexByte(p, '/')
		if i < 0 {
			return false
		}
		if p = p[:i]; comps[p] != nil {
			return true
		}
	}
}

// layerCandidates fills, from one scan's walk, the directories each old
// layer may be for (their CompKey is its name). The walk lists; nothing is
// opened again. A directory gone, or one xbind may not enter, holds none
// (as it holds no tile: scan.go). When a directory could not be listed for
// a reason that says nothing (out of descriptors, an I/O error), what lies
// beneath it is unknown — a victim's directory may be there — so no layer
// is attributed at all: the first boot leaves every one unused (logged),
// and their terminals start fresh.
func layerCandidates(old map[string][]string, sc *scan) map[string][]string {
	for dir, err := range sc.nolist {
		if !fsutil.Gone(err) && !fsutil.Denied(err) {
			slog.Warn("tile names: the first boot could not list every directory ("+dir+": "+errText(err)+"): no terminal layer from before is attributed to a directory; their terminals start fresh", "layers", len(old))
			return nil
		}
	}
	for _, rel := range sc.dirs {
		k := util.CompKey(rel)
		if ds, ok := old[k]; ok {
			old[k] = append(ds, rel)
		}
	}
	return old
}
