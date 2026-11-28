package registry

// tilenamesalias.go — terminal layers from before this version. Until now a
// session's layer was .xbin/term/<util.CompKey(its directory)>, for a tile
// and for a directory inside one alike; a directory's is now
// util.DirKey(tile, directory) (tilenameskeys.go), which can't be ground
// into anyone else's. The layers already on disk are not renamed, moved or
// deleted. At the first boot only (no table), each one that is no tile's or
// recorded path's own name, under whose name nothing but the layer is kept,
// and whose CompKey exactly one directory of the walked workspace has — one
// inside a registered tile, in no inert entry — is that directory's: the table records it (layers) as the directory's
// claim of the name, and the directory's sessions keep mounting it
// (LayerKey). With no such directory, or several (an accident, or a
// directory ground to another's), it stays on disk unused, listed as state
// no tile explains (tilenamesorphans.go), and a directory that would take
// its name later stays unregistered until an admin assigns it (admit, S3).
// After the first boot the list is never extended: no request and no later
// directory adds to it. xbind decides it from the tree as it is at that
// boot, alone.

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/xbin-dev/xbin/internal/util"
)

// oldLayerKeys are the names under .xbin/term that may be a directory's
// layer from before, each with no directory yet: not the root layer, not a
// staged view (layers.List), not a DirKey.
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
			continue
		}
		out[name] = nil
	}
	return out
}

// aliasLayers records, at the first boot, the one directory each old
// layer is for (see above). cands: each old layer's name → the walked
// directories whose CompKey it is; inTile: whether a directory lies inside
// a registered component (not one itself) and in no inert entry. A name
// with anything else under it — a vault, a build, a log — is a tile's,
// removed with no record, not a directory's (a directory's CompKey names
// only its layer): never aliased, it stays nobody's. Call after admit,
// without n.mu.
func (n *tileNames) aliasLayers(root string, cands map[string][]string, inTile func(string) bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for key, dirs := range cands {
		if n.comp[key] != "" || len(n.contested[key]) > 0 || len(dirs) != 1 || !inTile(dirs[0]) {
			continue // a tile's own, a recorded path's, or no one directory's: unused (tilenamesorphans.go)
		}
		if others := present(root, localStores(key)); len(others) != 1 || others[0] != ".xbin/term/"+key {
			continue // a removed tile's name: its layer is no directory's
		}
		n.comp[key], n.alias[dirs[0]] = dirs[0], true
		n.gen++
	}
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
