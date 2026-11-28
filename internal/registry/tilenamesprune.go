package registry

// tilenamesprune.go — a claim is sticky while there is something to inherit
// (tilenames.go). One whose path is gone from disk and under whose names
// xbind holds nothing — no store named after its CompKey (localStores), no
// resource data under its scope key, no checkpoint store, no person's
// terminal layer, no record naming it (recordedPaths: an owner entry, a
// grant, a deployment record, a PR target, a lifecycle state…) — protects
// nothing, so the scan that finds it so drops it, and the table shrinks
// back as directories come and go (review S2). Looked at: the claims of
// the paths the previous scan of this process walked and this one doesn't,
// and at a process's first scan every absent one. A claim a creation route
// just made for a tile not written yet is left alone. Contested names stay
// (an admin settles them).

import (
	"os"
	"path/filepath"

	"github.com/xbin-dev/xbin/internal/layers"
	"github.com/xbin-dev/xbin/internal/util"
)

// prune drops the claims of the paths that left the walk and left nothing
// (see above). walked: the component paths this scan walked; scopes: its
// scopes. Call without n.mu, after admit.
func (n *tileNames) prune(root string, walked map[string]bool, scopes map[string]*ScopeManifest, recorded func() []string) {
	type cand struct {
		key, path string
		scope     bool
	}
	n.mu.Lock()
	if !n.loaded || n.loadErr != nil {
		n.mu.Unlock()
		return
	}
	var cands []cand
	for k, p := range n.comp {
		if !walked[p] && (n.lastWalked == nil || n.lastWalked[p]) {
			cands = append(cands, cand{k, p, false})
		}
	}
	live := make(map[string]bool, len(scopes))
	for p := range scopes {
		live[p] = true
	}
	for k, p := range n.scope {
		if !live[p] && (n.lastScopes == nil || n.lastScopes[p]) {
			cands = append(cands, cand{k, p, true})
		}
	}
	n.lastWalked, n.lastScopes = walked, live
	skip := n.claimedNow
	n.claimedNow = nil
	n.mu.Unlock()
	if len(cands) == 0 {
		return
	}
	rec := map[string]bool{}
	for _, p := range recorded() {
		rec[p] = true
	}
	var drop []cand
	for _, c := range cands {
		if skip[c.path] || rec[c.path] || exists(root, c.path) {
			continue
		}
		if c.scope {
			if len(present(root, append(scopeStores(c.key), ".xbin/resenc/"+c.key))) > 0 {
				continue
			}
		} else if len(present(root, append(localStores(c.key), append(scopeStores(util.ScopeKey(c.path)),
			"data/checkpoints/"+util.TileKey(c.path)+".git", ".xbin/"+layers.TreeTermPart+"/"+util.TileKey(c.path))...))) > 0 {
			continue
		}
		drop = append(drop, c)
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, c := range drop {
		switch {
		case n.claimedNow[c.path]: // claimed again meanwhile
		case c.scope && n.scope[c.key] == c.path:
			delete(n.scope, c.key)
			n.gen++
		case !c.scope && n.comp[c.key] == c.path:
			delete(n.comp, c.key)
			delete(n.alias, c.path)
			n.gen++
		}
	}
}

// exists reports whether the workspace-relative path is on disk (no link
// followed).
func exists(root, rel string) bool {
	_, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel)))
	return err == nil
}
