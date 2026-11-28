package registry

// tilenamesorphans.go — state on disk named after a storage name or a scope
// data key that no claim explains (review F6): any store of nameStores (a
// vault file, a terminal or env layer, a build, Go caches, a log, PRs,
// backup records — what S3 refuses a newcomer on, third review U1) and a
// scope's resource data, left by a tile removed
// before xbind kept names, by a directory whose terminal layer from before
// the first boot could not attribute to one directory (tilenamesalias.go),
// or made by an older xbind. A directory that would take such a name stays
// unregistered until an admin assigns it (admit, S3), so none of it goes to
// another path on its own; admins are told (an alert of kind tile-name).
// Nothing is moved or deleted for it. A directory's layer named by DirKey
// is never listed: no other path can derive its name.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/util"
)

// maxUnexplained bounds the list an alert carries.
const maxUnexplained = 50

// UnexplainedState is the workspace-relative state no owner explains, as of
// the last look (the first scan of this process, and every change of the
// table by an admin): at most maxUnexplained, sorted.
func (r *Registry) UnexplainedState() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Clone(r.unexplained)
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
	n.mu.Unlock()
	var out []string
	look := func(dir string, want func(name string, isDir bool) bool) {
		ents, err := os.ReadDir(filepath.Join(r.Root, filepath.FromSlash(dir)))
		if err != nil {
			return
		}
		for _, e := range ents {
			if len(out) >= maxUnexplained {
				return
			}
			if strings.HasPrefix(e.Name(), ".") {
				continue // the deployments' and partitions' levels: keyed by TileKey, which records its path
			}
			if want(e.Name(), e.IsDir()) {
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
	r.mu.Lock()
	r.unexplained = out
	r.mu.Unlock()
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
