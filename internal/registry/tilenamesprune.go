package registry

// tilenamesprune.go — a claim is sticky while there is something to inherit
// (tilenames.go), and while its path might come back. A claim goes only
// when all of these hold (review S2, third review P1):
//
//   - its path has been gone from disk for at least pruneAfter, as the table
//     records (absent, since), across a restart — the first scan of a later
//     process decides; a tile away for a branch switch, an rm -r and a
//     re-add, or a few weeks offline keeps its name;
//   - xbind holds nothing under its names: no store named after its CompKey
//     (localStores), no prefs bucket of anyone's, no resource data under its
//     scope key, no checkpoint store, no person's terminal layer, no record
//     naming it (recordedPaths: an owner entry, a grant, a deployment record,
//     a PR target, a lifecycle state…);
//   - no directory the scan keeps inert for that name would take it — a
//     directory refused because the claim holds the name, or a scope
//     sharing the data key: the name is contested in effect, and stays.
//
// A path is marked absent when a scan finds its claim's directory gone
// (looked at for the paths that left the walk since the previous scan of
// this process, and at a process's first scan for every claim not walked)
// and unmarked when it is back. Contested names are never pruned (an admin
// settles them).

import (
	"os"
	"path/filepath"
	"time"

	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/layers"
	"github.com/xbin-dev/xbin/internal/util"
)

// pruneAfter is how long a claim's path must be gone before the claim may
// go.
const pruneAfter = 30 * 24 * time.Hour

// nowFunc is the prune's clock (tests move it).
var nowFunc = time.Now

// prune marks and unmarks absent claims, and drops those that may go (see
// above). walked: the component paths this scan walked; scopes: its
// scopes; refused: its inert entries. Call without n.mu, after admit.
func (n *tileNames) prune(root string, walked map[string]bool, scopes map[string]*ScopeManifest, refused map[string]NameRefusal, recorded func() []string) {
	n.mu.Lock()
	if !n.loaded || n.loadErr != nil {
		n.mu.Unlock()
		return
	}
	live := make(map[string]bool, len(scopes))
	for p := range scopes {
		live[p] = true
	}
	first := n.lastWalked == nil
	holders := map[string]bool{}
	for _, p := range n.comp {
		holders[p] = true
	}
	for _, p := range n.scope {
		holders[p] = true
	}
	for p := range n.absent {
		if walked[p] || live[p] || !holders[p] {
			delete(n.absent, p) // back (or no claim left)
			delete(n.absentNow, p)
			n.gen++
		}
	}
	now := nowFunc()
	var look, ripe []string // to mark absent if gone; old enough to drop
	for p := range holders {
		switch since, marked := n.absent[p]; {
		case walked[p] || live[p]:
		case marked:
			if first && !n.absentNow[p] && now.Sub(time.Unix(since, 0)) >= pruneAfter {
				ripe = append(ripe, p)
			}
		case first || n.lastWalked[p] || n.lastScopes[p]:
			look = append(look, p)
		}
	}
	n.lastWalked, n.lastScopes = walked, live
	skip := n.claimedNow
	n.claimedNow = nil
	n.mu.Unlock()

	var gone, back, drop []string
	there := presence(root)
	defer there.close()
	for _, p := range look {
		if !skip[p] && !there.is(p) {
			gone = append(gone, p)
		}
	}
	if len(ripe) > 0 {
		rec := map[string]bool{}
		for _, p := range recorded() {
			rec[p] = true
		}
		taking := map[string]bool{} // storage names an inert directory would take
		for _, nr := range refused {
			if nr.Holder != "" {
				taking[nr.Key] = true
			}
		}
		for _, p := range ripe {
			switch {
			case there.is(p):
				back = append(back, p)
			case rec[p] || taking[util.CompKey(p)] || otherScope(scopes, p) || len(nameState(root, p)) > 0:
			default:
				drop = append(drop, p)
			}
		}
	}
	if len(gone)+len(back)+len(drop) == 0 {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, p := range gone {
		if _, marked := n.absent[p]; !marked && !n.claimedNow[p] {
			n.absent[p], n.absentNow[p] = now.Unix(), true
			n.gen++
		}
	}
	for _, p := range back {
		delete(n.absent, p)
		n.gen++
	}
	for _, p := range drop {
		if n.claimedNow[p] {
			continue // claimed again meanwhile
		}
		if k := util.CompKey(p); n.comp[k] == p {
			delete(n.comp, k)
			delete(n.alias, p)
		}
		if k := util.ScopeKey(p); n.scope[k] == p {
			delete(n.scope, k)
		}
		delete(n.absent, p)
		n.gen++
	}
}

// otherScope: a scope other than p has p's data key now.
func otherScope(scopes map[string]*ScopeManifest, p string) bool {
	k := util.ScopeKey(p)
	for s := range scopes {
		if s != p && util.ScopeKey(s) == k {
			return true
		}
	}
	return false
}

// nameState is what xbind keeps under p's names (workspace-relative): the
// stores named after its CompKey, its people's prefs buckets, its scope
// key's resource data, its checkpoint store and its people's terminal
// layers.
func nameState(root, p string) []string {
	ck, sk, tk := util.CompKey(p), util.ScopeKey(p), util.TileKey(p)
	rels := append(localStores(ck), scopeStores(sk)...)
	rels = append(rels, ".xbin/resenc/"+sk, "data/checkpoints/"+tk+".git", ".xbin/"+layers.TreeTermPart+"/"+tk)
	if users, err := os.ReadDir(filepath.Join(root, "data", "prefs")); err == nil { // xbind's own
		for _, u := range users {
			rels = append(rels, "data/prefs/"+u.Name()+"/"+ck+".json", "data/prefs/"+u.Name()+"/.deployments/"+tk)
		}
	}
	return present(root, rels)
}

// presence answers whether a claim's directory is there, as the scan sees
// directories (scan.go): reached from the workspace root without a link,
// absent only when that is the answer — nothing is there (fsutil.Gone), or
// xbind may not enter it or a directory above it (fsutil.Denied, Dir not
// Searchable: no tile for xbind either). A directory that can't be looked
// at for another reason — out of descriptors, an I/O error, a root that
// can't be opened — is there: a failure that says nothing never makes a
// claim absent. A claim judged absent stays while its state does (prune):
// a tile made unenterable is its own again when its mode is put back.
func presence(root string) dirPresence {
	d, err := fsutil.OpenDir(root)
	return dirPresence{d, err}
}

type dirPresence struct {
	root *fsutil.Dir
	err  error
}

func (p dirPresence) is(rel string) bool {
	if p.err != nil {
		return true
	}
	d, err := p.root.Dir(rel)
	if err == nil {
		defer d.Close()
		return d.Searchable()
	}
	return !fsutil.Gone(err) && !fsutil.Denied(err)
}

func (p dirPresence) close() {
	if p.err == nil {
		p.root.Close()
	}
}
