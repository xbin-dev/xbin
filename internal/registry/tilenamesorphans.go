package registry

// tilenamesorphans.go — state on disk named after a storage name or a scope
// data key that no claim explains (review F6): any store of nameStores (a
// vault file, a terminal or env layer, a build, Go caches, a log, PRs,
// backup records — what S3 refuses a newcomer on, third review U1) and a
// scope's resource data, left by a tile removed before xbind kept names, by
// a sub-directory's terminal sessions before this version (its layer was
// named after the directory; it is never attributed to it again:
// tilenameskeys.go), or made by an older xbind. A directory that would take
// such a name stays unregistered until an admin assigns it (admit, S3), so
// none of it goes to another path on its own; admins are told (an alert of
// kind tile-name: the stores listed, the terminal layers counted).
// Nothing is moved or deleted for it. A directory's layer named by DirKey
// is never listed: no other path can derive its name.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/util"
)

// maxUnexplained bounds each list kept: the other stores, the terminal
// layers (a workspace may hold dozens of sub-directories' layers from
// before, each legitimately its directory's once: fourth review A2).
const maxUnexplained = 50

// UnexplainedState is the workspace-relative state no owner explains, as of
// the last look (a scan after any change of the table, and every act that
// moves such state: a create that moved it aside, a restore, an admin's
// assign or release): the other stores, then the terminal layers, each at
// most maxUnexplained, sorted.
func (r *Registry) UnexplainedState() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append(slices.Clone(r.unexplained), r.unexplainedLayers...)
}

// UnexplainedLayers is the terminal layers no owner explains (at most
// maxUnexplained of them) and how many there are: what the admins' alert
// counts once, pointing at GET /tile-names, rather than listing.
func (r *Registry) UnexplainedLayers() (first []string, total int) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Clone(r.unexplainedLayers), r.unexplainedLayerCount
}

// lookForUnexplained recomputes UnexplainedState. Call without the
// registry's lock.
func (r *Registry) lookForUnexplained() {
	n := &r.names
	n.mu.Lock()
	if n.load(r.Root) != nil {
		n.mu.Unlock()
		return
	}
	comp := make(map[string]bool, len(n.comp)+len(n.contested))
	for k := range n.comp {
		comp[k] = true
	}
	for k := range n.contested {
		comp[k] = true
	}
	scope := make(map[string]bool, len(n.scope))
	for k := range n.scope {
		scope[k] = true
	}
	gen := n.gen
	n.mu.Unlock()
	var out, layers []string
	nLayers := 0
	look := func(dir string, want func(name string, isDir bool) bool) {
		ents, err := os.ReadDir(filepath.Join(r.Root, filepath.FromSlash(dir))) // xbind's own trees (.xbin/, data/)
		if err != nil {
			return
		}
		for _, e := range ents {
			if strings.HasPrefix(e.Name(), ".") {
				continue // the deployments' and partitions' levels: keyed by TileKey, which records its path
			}
			if !want(e.Name(), e.IsDir()) {
				continue
			}
			switch {
			case dir == ".xbin/term":
				if nLayers++; len(layers) < maxUnexplained {
					layers = append(layers, dir+"/"+e.Name())
				}
			case len(out) < maxUnexplained:
				out = append(out, dir+"/"+e.Name())
			}
		}
	}
	for _, st := range nameStores { // the stores S3 refuses on (tilenames.go), each a CompKey's
		look(st.dir, func(name string, isDir bool) bool {
			k, ok := strings.CutSuffix(name, st.suffix)
			if !ok || isDir != st.isDir || !compKeyShaped(k) || comp[k] {
				return false
			}
			return st.dir != ".xbin/term" || !strings.HasPrefix(k, "view-") // a staged view
		})
	}
	for _, d := range []string{"data/resources", "data/resources-enc"} {
		look(d, func(name string, isDir bool) bool {
			return isDir && name != wsKey && !scope[name] && r.ScopeKeyHolder(name) == ""
		})
	}
	slices.Sort(out)
	slices.Sort(layers)
	r.mu.Lock()
	r.unexplained, r.unexplainedLayers, r.unexplainedLayerCount = out, layers, nLayers
	r.mu.Unlock()
	r.lookedGen.Store(gen + 1)
}

// compKeyShaped: k ends as a util.CompKey does ("-" and 8 hex digits) and is
// no DirKey — the names a store under a storage name has; anything else in
// those directories (a directory's own layer, "_root") is no tile's.
func compKeyShaped(k string) bool {
	if _, dir := util.DirKeyTile(k); dir || len(k) < 10 || len(k) > 33 || k[len(k)-9] != '-' {
		return false
	}
	for _, c := range []byte(k[len(k)-8:]) {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
