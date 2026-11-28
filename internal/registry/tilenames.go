package registry

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/util"
)

// Tile names (docs/elements.md → "Tile paths and the names xbind keeps").
// xbind names a tile's state after its path with two key functions that
// are not injective:
//
//   - util.CompKey — the path's first 24 bytes ("/" → "~") and 32 bits of
//     its SHA-256 — names data/vault/<key>.json, .xbin/build/<key>/,
//     .xbin/env, .xbin/cache/tile, .xbin/log, the run directory, cgroup
//     leaves, sandbox ids, ingress sockets, backup archives and refs, PRs,
//     a tile's prefs buckets and its terminal layer .xbin/term/<key>. A
//     path sharing another's first 24 bytes is ground to the same key in
//     seconds.
//   - util.ScopeKey — "/" → "~" — names a scope's resource data
//     (scopekeys.go): apps/a~b and apps/a/b have one.
//
// Renaming would move every workspace's state, and an older xbind would no
// longer find it. So the names stay, and each has one owner, recorded in
// data/tile-names.json (tilenamesstore.go: paths, the keys recomputed):
//
//   - The table holds tiles and scopes. A component is registered only if
//     its CompKey is unclaimed or claimed by its own path. One whose name
//     another path holds, that met another sharing it with none holding it
//     (contested: refused together until an admin assigns the name — no
//     scan order, no later route, picks a winner), that is spelled with a
//     '~', that is over maxNewPath bytes, whose name is new to it while
//     xbind keeps state under it that no claim explains (a removed tile's
//     vault, layer, data: review S3), or that lies inside such a directory,
//     is an INERT entry: no component, and Resolve answers nothing for it
//     or beneath it — no frame, no files, no session, no backend, no vault,
//     no resources, no place in its parent's checkpoints — never the tile
//     it sits in (review F5, S8). NameRefusals says why, as alerts for
//     admins and for the people who can read the path.
//   - Claims are sticky while there is something to inherit: a removed or
//     moved tile keeps its names as long as xbind holds state or a record
//     under them (its vault, data, layer, build, an owner or grant); the
//     same path always takes them back; only an admin releases or
//     reassigns one (ReleaseNames, AssignNames — which refuses to move a
//     live tile's names unless forced). A claim whose path has been gone
//     30 days across a restart and left nothing is dropped
//     (tilenamesprune.go).
//   - The first boot with no table claims the name of every component it
//     registers and of every path xbind holds records for (an offloaded
//     tile, an owner entry, a deployment record, a grant, a PR target:
//     recordedPaths). Paths that already share one (an attack in place, or
//     an accident) are contested. The first boot is one scan — the first
//     whose workspace root opened — and writes the table; a directory it,
//     or any scan, could not read for a reason that says nothing is
//     pending, and what is beneath it is decided when a scan reads it
//     (tilenamespending.go).
//   - Creation routes check, then claim, then move a removed tile's runtime
//     state aside, before they write (CheckNew, ClaimFresh, MoveAsideFor);
//     a refusal afterwards undoes it all (Unclaim, PutBack): of two racing
//     creates one wins, and a refused create changes nothing.
//   - '~' is refused in a new tile's path (util.TildeNameRefusal) — never
//     asked of a path holding its own name, nor of a restore, which
//     re-creates an old tile deliberately (ClaimRestored).
//   - A store named after a directory that is no tile — a session's
//     directory (its terminal layer), a frame's sub-path (its prefs bucket)
//     — is named util.DirKey(tile, directory): never a CompKey, never
//     another directory's (tilenameskeys.go). It claims nothing here.
//
// Sealed components claim nothing: a sealed CompKey (xbin~<name>-<hash>,
// a name short enough never to be cut) is a workspace path's only for a
// directory literally named xbin~<name> with the same 32-bit hash, which
// sealed.go refuses to ship.
//
// Lock order: the table's lock is never waited for while the registry's is
// held, and nothing writes to disk under either (tilenamesstore.go save).

// maxNewPath bounds the path of a directory the scan registers for the
// first time: a longer one is inert (review S2). A tile the table already
// holds keeps working whatever its length, and a creation route may claim
// a longer one (a person's explicit act, not a directory anyone with write
// access can multiply).
const maxNewPath = 1024

// hasTilde reports whether p has a '~' in any segment.
func hasTilde(p string) bool { return strings.Contains(p, "~") }

// admit decides, for one scan, which walked components keep their CompKey,
// staging claims of the free ones (Rescan saves them before it publishes),
// and returns the others' refusals — none of which is ever registered — and
// known: whether a path is decided as the first boot decides (everything
// present is known). That is every path at the first boot's scan — a
// workspace with no table, the first scan whose root opened — and, at a
// scan that reads a directory pending since then, every path at or beneath
// it (tilenamespending.go). At the first boot the paths xbind holds records
// for (recorded) claim their names too: they never become components here.
// Sealed components are not passed. sc: the scan's pending directories.
func (n *tileNames) admit(root string, walked []string, recorded func() []string, sc scanPending) (refused map[string]NameRefusal, known func(string) bool, err error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if err := n.load(root); err != nil {
		return nil, nil, err
	}
	fresh := n.fresh
	if !sc.rootFailed {
		n.fresh = false // the first boot is this one scan, and its table is written
	}
	readNow := map[string]bool{}
	for _, d := range n.settlePending(sc.dirs, fresh) {
		readNow[d] = true
	}
	known = func(p string) bool {
		_, _, read := markAt(readNow, p)
		return fresh || read
	}
	isWalked := make(map[string]bool, len(walked))
	byKey := map[string][]string{}
	for _, p := range walked {
		isWalked[p] = true
		k := util.CompKey(p)
		byKey[k] = append(byKey[k], p)
	}
	if fresh && !sc.rootFailed && recorded != nil {
		for _, p := range recorded() {
			if !isWalked[p] && util.ComponentPathOK(p) && !util.SealedPath(p) {
				k := util.CompKey(p)
				if !slices.Contains(byKey[k], p) {
					byKey[k] = append(byKey[k], p)
				}
			}
		}
	}
	refused = map[string]NameRefusal{}
	for _, key := range slices.Sorted(maps.Keys(byKey)) {
		ps := byKey[key]
		slices.Sort(ps)
		holder, contest := n.comp[key], n.contested[key]
		var cands []string
		for _, p := range ps {
			newHere := isWalked[p] && !known(p) // a directory that would take a name new to it
			heldBy, mark, held := markAt(n.pending, p)
			switch {
			case p == holder:
			case holder != "":
				refused[p] = NameRefusal{Path: p, Key: key, Holder: holder}
			case len(contest) > 0:
				if !slices.Contains(n.contested[key], p) {
					n.contested[key] = append(n.contested[key], p) // one more claimant: listed, refused alike
					n.gen++
				}
				refused[p] = NameRefusal{Path: p, Key: key, Others: without(n.contested[key], p)}
			case newHere && held && mark.unread:
				// beneath a directory not read since the table began: decided
				// when it is read, as the first boot would have
				refused[p] = NameRefusal{Path: p, Key: key, Pending: heldBy}
			case newHere && !fresh && n.mayHoldUnread(key, p):
				// its name may be a tile's beneath a directory not read since
				// the table began: decided when that is read
				m, _ := n.unreadMayHold(key)
				refused[p] = NameRefusal{Path: p, Key: key, Pending: m}
			case newHere && hasTilde(p):
				refused[p] = NameRefusal{Path: p, Key: key, Tilde: true}
			case newHere && len(p) > maxNewPath:
				refused[p] = NameRefusal{Path: p, Key: key, TooLong: true}
			default:
				if newHere {
					if left := n.unexplainedUnder(root, p); len(left) > 0 {
						refused[p] = NameRefusal{Path: p, Key: key, Unexplained: left}
						continue
					}
				}
				cands = append(cands, p)
			}
		}
		switch {
		case holder != "" || len(contest) > 0 || len(cands) == 0:
		case len(cands) == 1:
			n.comp[key] = cands[0]
			n.gen++
		case !fresh && len(slices.DeleteFunc(slices.Clone(cands), func(p string) bool { return !known(p) })) == 1:
			// a tile from before (beneath a directory pending since the first
			// boot, read now) and newcomers: the name is the one from before
			k := slices.IndexFunc(cands, known)
			n.comp[key] = cands[k]
			n.gen++
			for _, p := range cands {
				if p != cands[k] {
					refused[p] = NameRefusal{Path: p, Key: key, Holder: cands[k]}
				}
			}
		default:
			n.contested[key] = cands
			n.gen++
			for _, p := range cands {
				refused[p] = NameRefusal{Path: p, Key: key, Others: without(cands, p)}
			}
		}
	}
	// a component inside a refused directory is inert with it
	keyRefused := maps.Clone(refused)
	for _, p := range walked {
		if _, done := refused[p]; done {
			continue
		}
		if a := refusedAncestor(keyRefused, p); a != "" {
			refused[p] = NameRefusal{Path: p, Key: util.CompKey(p), Inside: a}
		}
	}
	for p := range refused {
		if !isWalked[p] {
			delete(refused, p) // a recorded path: claims only, never an entry
		}
	}
	return refused, known, nil
}

// scanPending is what admit needs of a scan's failures to read (scan.go).
type scanPending struct {
	dirs       map[string]string // pending directory → why
	rootFailed bool              // the workspace root could not be opened
}

// nameStore is one kind of store xbind names after a storage name: under
// dir, <key><suffix>, a directory or a file. The one list S3 refuses on,
// a claim's state, assign's hand-over and the admins' unexplained list are
// made of (third review U1).
type nameStore struct {
	dir, suffix string
	isDir       bool
}

var nameStores = []nameStore{
	{"data/vault", ".json", false},
	{".xbin/term", "", true},
	{".xbin/env", "", true},
	{".xbin/build", "", true},
	{".xbin/cache/tile", "", true},
	{".xbin/log", ".log", false},
	{"data/prs", "", true},
	{"data/backup-refs", ".json", false},
	{"data/backup-refs/partitions", ".json", false},
}

// localStores are the stores named after storage name ck in the workspace:
// what a path taking ck reads and runs (assign hands them over; an
// unexplained one keeps a newcomer out, S3; one left keeps a claim).
func localStores(ck string) []string {
	out := make([]string, 0, len(nameStores))
	for _, s := range nameStores {
		out = append(out, s.dir+"/"+ck+s.suffix)
	}
	return out
}

// scopeStores are a scope data key's resource data in main.
func scopeStores(sk string) []string {
	return []string{"data/resources/" + sk, "data/resources-enc/" + sk}
}

// present lists the workspace-relative rels that exist (no link followed).
func present(root string, rels []string) []string {
	var out []string
	for _, rel := range rels {
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel))); err == nil {
			out = append(out, rel)
		}
	}
	return out
}

// unexplainedUnder is what xbind keeps under path's names that no claim
// explains, should path take its CompKey now (an unclaimed one): every
// store named after it, and main's resource data under its scope key when
// no scope holds that. Call with n.mu held, after load.
func (n *tileNames) unexplainedUnder(root, path string) []string {
	out := present(root, localStores(util.CompKey(path)))
	if sk := util.ScopeKey(path); n.scope[sk] == "" && sk != wsKey {
		out = append(out, present(root, scopeStores(sk))...)
	}
	return out
}

// markClaimed keeps path's new claim from the next prune; call with n.mu.
func (n *tileNames) markClaimed(path string) {
	if n.claimedNow == nil {
		n.claimedNow = map[string]bool{}
	}
	n.claimedNow[path] = true
}

func without(ps []string, p string) []string {
	return slices.DeleteFunc(slices.Clone(ps), func(o string) bool { return o == p })
}

// refusedAncestor is the nearest path of refused strictly above p ("" none).
func refusedAncestor(refused map[string]NameRefusal, p string) string {
	for i := len(p) - 1; i > 0; i-- {
		if p[i] == '/' {
			if _, ok := refused[p[:i]]; ok {
				return p[:i]
			}
		}
	}
	return ""
}

// scopeHolder is the scope that owns scope key key ("" none); call with
// n.mu held, after load.
func (n *tileNames) scopeHolder(key string) string { return n.scope[key] }

// NameRefusal is why a directory with a manifest (or an index.html) is not
// registered as a component but kept as an inert entry: its storage name is
// another path's, it met others sharing one none held (contested), it is
// spelled with a '~' xbind didn't know, its path is too long to be new, the
// name is new to it and xbind keeps state under it no claim explains, or it
// lies inside such a directory.
type NameRefusal struct {
	Path        string   `json:"path"`
	Key         string   `json:"key"`                   // util.CompKey(Path)
	Holder      string   `json:"holder,omitempty"`      // the path that owns the name
	Others      []string `json:"others,omitempty"`      // the other paths contesting it, when none owns it
	Tilde       bool     `json:"tilde,omitempty"`       // refused for a '~' in its path
	TooLong     bool     `json:"tooLong,omitempty"`     // a new directory over maxNewPath bytes
	Unexplained []string `json:"unexplained,omitempty"` // the stores under the name nothing explains (S3), workspace-relative
	Inside      string   `json:"inside,omitempty"`      // refused as it lies inside this refused directory
	Pending     string   `json:"pending,omitempty"`     // held: it lies at or beneath this directory, which no scan has read since the table began (tilenamespending.go)
}

// Message is the refusal as a viewer reads it; reveal says whether they
// may know of another path (an admin, a reader of it): otherwise it is
// "another path". It says only what is safe to do: rename this directory.
// Giving it the name would hand it what is stored under it — another
// tile's vault, build, terminal layer — so a holder's case never suggests
// that (review F4); a contested name is an admin's to decide.
func (nr NameRefusal) Message(reveal func(path string) bool) string {
	what := nr.Path + " is not registered as a tile: "
	name := func(p string) string {
		if reveal != nil && reveal(p) {
			return p
		}
		return "another path"
	}
	switch {
	case nr.Pending != "" && (nr.Pending == nr.Path || nr.Pending == "." || strings.HasPrefix(nr.Path, nr.Pending+"/")):
		at := "a directory above it"
		if nr.Pending == nr.Path {
			at = "its directory"
		}
		return what + "not yet: " + at + " has not been read since this version of xbind began keeping tile names (bx tile-names shows why) — it is registered once xbind reads it, as a tile that was there before"
	case nr.Pending != "":
		return what + "not yet: its storage name " + nr.Key + " may be a tile's in a directory xbind has not been able to read since it began keeping tile names (bx tile-names shows which) — it is decided once that directory is read"
	case nr.Inside != "":
		return what + "it lies inside " + name(nr.Inside) + ", which isn't registered for its storage name — nothing beneath it is served or run until that is settled"
	case nr.Tilde:
		return what + `'~' isn't allowed in new tile names ("/" and "~" map to one data key) — rename the directory without '~'`
	case nr.TooLong:
		return what + fmt.Sprintf("a new tile's path is at most %d bytes (this one is %d) — move it to a shorter path", maxNewPath, len(nr.Path))
	case len(nr.Unexplained) > 0:
		return what + "xbind keeps state under its storage name " + nr.Key + " that no tile it knows of left (" + strings.Join(nr.Unexplained, ", ") +
			"): a tile removed before this version of xbind kept names, or one an older xbind made. It is given to no new directory on its own: rename this one, or a workspace admin who knows the state is this directory's assigns it the name (bx tile-names assign <path>)"
	case nr.Holder != "":
		return what + "its storage name " + nr.Key + " (its vault, build, logs and terminal layer are named after the first 24 bytes of a path and a short hash) is " + name(nr.Holder) + "'s — rename this directory"
	}
	others := "another path"
	var named []string
	for _, o := range nr.Others {
		if reveal != nil && reveal(o) {
			named = append(named, o)
		}
	}
	if len(named) == len(nr.Others) && len(named) > 0 {
		others = strings.Join(named, ", ")
	} else if len(nr.Others) > 1 {
		others = "other paths"
	}
	return what + "it shares its storage name " + nr.Key + " with " + others + ", and none held it before, so none is registered. It is either an accident or an attack: check who made the newer one. Rename this directory, or a workspace admin decides which path the name and what is stored under it belong to (bx tile-names assign <path>)"
}

// NameRefusals lists the inert entries of the last scan, by path.
func (r *Registry) NameRefusals() []NameRefusal {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]NameRefusal, 0, len(r.nameRefused))
	for _, p := range slices.Sorted(maps.Keys(r.nameRefused)) {
		out = append(out, r.nameRefused[p])
	}
	return out
}

// NameRefusalOf is path's refusal at the last scan, if it was refused.
func (r *Registry) NameRefusalOf(path string) (NameRefusal, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	nr, ok := r.nameRefused[path]
	return nr, ok
}

// InertAt is the refusal of the inert entry at path or above it, if any:
// what every plane answers 404 for (review F5).
func (r *Registry) InertAt(path string) (NameRefusal, bool) {
	path = strings.Trim(path, "/")
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.inertAtLocked(path)
}

func (r *Registry) inertAtLocked(path string) (NameRefusal, bool) {
	if len(r.nameRefused) == 0 {
		return NameRefusal{}, false
	}
	for p := path; p != ""; {
		if nr, ok := r.nameRefused[p]; ok {
			return nr, true
		}
		i := strings.LastIndexByte(p, '/')
		if i < 0 {
			break
		}
		p = p[:i]
	}
	return NameRefusal{}, false
}

// Tree is the one answer to "which tile's tree is this path in", for
// whatever authorises a write or a creation by a path (the nesting guard,
// the code API's read check, who may know why a directory is refused):
// Tile is the registered component at or above path — past any inert entry
// on the way, which never makes the answer "none" (fourth review B2: a
// member created a tile inside another's through one) — and Inert, when
// path lies at or beneath an inert entry, that entry's refusal. Serving
// and deriving names (Resolve, LayerKey, PrefsKey) stop at the inert entry
// instead: what is in it is never the tile above's.
type Tree struct {
	Tile  string       // "" none
	Inert *NameRefusal // nil: path is at or beneath no inert entry
}

// TreeOf is path's Tree.
func (r *Registry) TreeOf(path string) Tree {
	path = strings.Trim(path, "/")
	r.mu.RLock()
	defer r.mu.RUnlock()
	var t Tree
	if nr, ok := r.inertAtLocked(path); ok {
		t.Inert = &nr
	}
	for p := path; p != ""; {
		if c, ok := r.components[p]; ok {
			t.Tile = c.Path
			break
		}
		i := strings.LastIndexByte(p, '/')
		if i < 0 {
			break
		}
		p = p[:i]
	}
	return t
}

// InertWhy is why path, at or beneath an inert entry, opens no session and
// takes no write as a tile's ("" when it lies in none): the entry's refusal
// (naming no other path), and the registered tile whose tree it lies in,
// where a terminal opens instead.
func (r *Registry) InertWhy(path string) string {
	t := r.TreeOf(path)
	if t.Inert == nil {
		return ""
	}
	why := t.Inert.Message(nil)
	if t.Tile != "" {
		why += " — open the terminal at " + t.Tile + ": the directory is in its tree"
	}
	return why
}

// EnclosingTile is TreeOf(path).Tile: the registered component path lies
// in, past any inert entry ("" none).
func (r *Registry) EnclosingTile(path string) string { return r.TreeOf(path).Tile }

// InertBeneath lists the inert entries strictly beneath path.
func (r *Registry) InertBeneath(path string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []string
	for p := range r.nameRefused {
		if strings.HasPrefix(p, path+"/") {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}

// NotYet is a new claim refused while a directory not read since the table
// began (an unread pending mark, tilenamespending.go) may hold a tile with
// the same storage name: that tile was there before and its name is its.
type NotYet struct {
	Path string // the path that asked
	Mark string // the directory not read yet
}

func (e *NotYet) Error() string { return e.Message(false) }

// Message names the directory only when reveal (an admin).
func (e *NotYet) Message(reveal bool) string {
	where := "a directory xbind could not read yet"
	if reveal {
		where = e.Mark + ", which xbind could not read yet,"
	}
	return e.Path + ": not yet — " + where + " may hold a tile with its storage name (bx tile-names): try again once it is read, or pick another path"
}

// NameTaken is a name refused because another path owns it, or because it
// is contested (Holder "").
type NameTaken struct {
	Path   string // the path that asked
	Key    string // the name
	Holder string // its owner; "" for a contested name
	Scope  bool   // the scope data key (util.ScopeKey), not the storage name
}

func (e *NameTaken) Error() string { return e.Message(false) }

// Message names the owner only when reveal (the caller may know of it).
func (e *NameTaken) Message(reveal bool) string {
	other := "another path"
	if reveal && e.Holder != "" {
		other = e.Holder
	}
	switch {
	case e.Scope:
		return e.Path + ": it would share its resource data key " + e.Key + ` with ` + other + ` ("/" and "~" in a path map to the same key) — pick another path`
	case e.Holder == "":
		return e.Path + ": its storage name " + e.Key + " is contested by paths none of which held it (a workspace admin decides: bx tile-names) — pick another path"
	}
	return e.Path + ": its storage name " + e.Key + " (its vault, build, logs and terminal layer are named after the first 24 bytes of a path and a short hash) is " + other + "'s — pick another path"
}

// NameHolder says whether path's storage name is not path's to use: another
// path owns it (holder; a tile, or a removed one), or it is contested
// (holder "").
// false: path owns it, or nobody does.
func (r *Registry) NameHolder(path string) (string, bool) {
	if path == "" {
		return "", false
	}
	n := &r.names
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.load(r.Root) != nil {
		return "", true // can't tell: refuse
	}
	key := util.CompKey(path)
	if h := n.comp[key]; h != "" {
		return h, h != path
	}
	return "", len(n.contested[key]) > 0
}

// CheckNew is ClaimNew without the claim: whether a creation route may
// make a tile at path (it checks before it moves anything aside).
func (r *Registry) CheckNew(path string) error {
	if why := util.TildeNameRefusal(path); why != "" {
		return errors.New(why)
	}
	n := &r.names
	n.mu.Lock()
	defer n.mu.Unlock()
	if err := n.load(r.Root); err != nil {
		return err
	}
	return n.newRefusal(path)
}

// newRefusal is why a new tile at path can't take its names (nil: it can);
// call with n.mu held, after load.
func (n *tileNames) newRefusal(path string) error {
	key := util.CompKey(path)
	switch sk := util.ScopeKey(path); {
	case n.scope[sk] != "" && n.scope[sk] != path:
		return &NameTaken{Path: path, Key: sk, Holder: n.scope[sk], Scope: true}
	case n.comp[key] == path:
		return nil
	case n.comp[key] != "":
		return &NameTaken{Path: path, Key: key, Holder: n.comp[key]}
	case len(n.contested[key]) > 0:
		return &NameTaken{Path: path, Key: key}
	}
	if mark, ok := n.unreadMayHold(key); ok && !n.fresh { // (before the first boot's scan, that scan decides)
		return &NotYet{Path: path, Mark: mark}
	}
	return nil
}

// ClaimNew is ClaimFresh without saying whether the claim is new.
func (r *Registry) ClaimNew(path string) error {
	_, err := r.ClaimFresh(path)
	return err
}

// Unclaim undoes a claim ClaimFresh made new (fresh): a creation route's
// refusal after it leaves the table as it was.
func (r *Registry) Unclaim(path string) error {
	n := &r.names
	n.mu.Lock()
	key := util.CompKey(path)
	if n.comp[key] == path {
		delete(n.comp, key)
		delete(n.absent, path)
		delete(n.claimedNow, path)
		n.gen++
	}
	n.mu.Unlock()
	return n.save(r.Root)
}

// ClaimFresh takes the names a new tile at path derives, right before a
// creation route writes it: its storage name, unless another path owns it
// or it is contested, and it checks that no other scope owns its scope
// data key. The '~' rule holds here too, for a path not holding its own
// name already. The claim is on disk when this
// returns nil — but before the first boot's scan, which writes it with the
// table (save: until then a restart is again a first boot, which knows the
// tile); fresh says it is this call's (a removed tile's own path already
// held it otherwise).
func (r *Registry) ClaimFresh(path string) (fresh bool, err error) {
	n := &r.names
	n.mu.Lock()
	if err := n.load(r.Root); err != nil {
		n.mu.Unlock()
		return false, err
	}
	key := util.CompKey(path)
	if n.comp[key] == path && (n.scope[util.ScopeKey(path)] == "" || n.scope[util.ScopeKey(path)] == path) {
		// its own already (a removed tile re-created, a known '~' tile
		// restored): no rule for new names asks anything of it
		n.markClaimed(path)
		n.mu.Unlock()
		return false, nil
	}
	if why := util.TildeNameRefusal(path); why != "" {
		n.mu.Unlock()
		return false, errors.New(why)
	}
	if err := n.newRefusal(path); err != nil {
		n.mu.Unlock()
		return false, err
	}
	n.comp[key] = path
	n.gen++
	n.markClaimed(path)
	n.mu.Unlock()
	if err := n.save(r.Root); err != nil {
		n.mu.Lock()
		if n.comp[key] == path {
			delete(n.comp, key) // never on disk: never used
			n.gen++
		}
		n.mu.Unlock()
		return false, fmt.Errorf("can't record %s's storage name: %w", path, err)
	}
	return true, nil
}

// ClaimRestored is ClaimFresh for a restore (broker restore.go). An archive
// naming path re-creates a tile deliberately, so the '~' rule — which keeps
// NEW ambiguous names from appearing unnoticed — is not asked of it; every
// other refusal is: another path holds the storage name or the scope data
// key, the name is contested or may be a directory's not read yet (NotYet),
// and — when the archive roots a scope (scopeRoot) — another registered
// tile or scope spells the same scope data key (apps/a~b beside apps/a/b).
// scopeRoot also takes the scope data key, so the scope is the path's own
// at the next scan. undo drops what this call claimed (a failed restore).
func (r *Registry) ClaimRestored(path string, scopeRoot bool) (undo func() error, err error) {
	sk := util.ScopeKey(path)
	if scopeRoot {
		r.mu.RLock()
		other := ""
		for p := range r.components {
			if p != path && util.ScopeKey(p) == sk {
				other = p
			}
		}
		for p := range r.scopes {
			if p != path && util.ScopeKey(p) == sk {
				other = p
			}
		}
		r.mu.RUnlock()
		if other != "" {
			return nil, &NameTaken{Path: path, Key: sk, Holder: other, Scope: true}
		}
	}
	n := &r.names
	n.mu.Lock()
	if err := n.load(r.Root); err != nil {
		n.mu.Unlock()
		return nil, err
	}
	key := util.CompKey(path)
	if n.comp[key] != path {
		if err := n.newRefusal(path); err != nil {
			n.mu.Unlock()
			return nil, err
		}
	} else if h := n.scope[sk]; h != "" && h != path {
		n.mu.Unlock()
		return nil, &NameTaken{Path: path, Key: sk, Holder: h, Scope: true}
	}
	tookComp, tookScope := n.comp[key] != path, scopeRoot && sk != wsKey && n.scope[sk] != path
	if tookComp {
		n.comp[key] = path
	}
	if tookScope {
		n.scope[sk] = path
	}
	n.markClaimed(path)
	if !tookComp && !tookScope {
		n.mu.Unlock()
		return func() error { return nil }, nil
	}
	n.gen++
	n.mu.Unlock()
	undo = func() error {
		n.mu.Lock()
		if tookComp && n.comp[key] == path {
			delete(n.comp, key)
			delete(n.absent, path)
		}
		if tookScope && n.scope[sk] == path {
			delete(n.scope, sk)
		}
		delete(n.claimedNow, path)
		n.gen++
		n.mu.Unlock()
		return n.save(r.Root)
	}
	if err := n.save(r.Root); err != nil {
		_ = undo()
		return nil, fmt.Errorf("can't record %s's names: %w", path, err)
	}
	return undo, nil
}

// AssignMoves is what an admin's assignment hands over: the stores named
// after the names, which become path's, and the paths that stop being
// tiles or scopes for it.
type AssignMoves struct {
	Path      string   `json:"path"`
	CompKey   string   `json:"compKey,omitempty"`       // the storage name taken
	From      string   `json:"from,omitempty"`          // its previous holder ("" none)
	FromLive  bool     `json:"fromLive,omitempty"`      // that holder is a registered tile: it stops being one
	Contest   []string `json:"contest,omitempty"`       // the paths that contested it, refused from now on
	ScopeKey  string   `json:"scopeKey,omitempty"`      // the scope data key taken, when a scope roots at path
	ScopeFrom string   `json:"scopeFrom,omitempty"`     // its previous holder
	ScopeLive bool     `json:"scopeFromLive,omitempty"` // that holder is a live scope: it loses its resources
	Stores    []string `json:"stores"`                  // what is stored under the names, workspace-relative
}

// ErrAssignLive is AssignNames' refusal without force: the name is a live
// tile's or scope's, and assigning it would hand that tile's state over.
var ErrAssignLive = errors.New("the name is a registered tile's or a live scope's")

// AssignNames is an admin's decision: path owns its storage name — taken
// from whichever path held it, or from the paths that contested it — and,
// when a scope roots at path, its scope data key. While the holder is a
// registered tile or a live scope it is refused (ErrAssignLive, with what
// would move) unless force. Then a refused directory at path is registered
// at the next scan, and the previous holder is refused. What the names'
// stores hold becomes path's (moves.Stores).
func (r *Registry) AssignNames(path string, force bool) (moves AssignMoves, err error) {
	if !util.ComponentPathOK(path) || util.SealedPath(path) {
		return moves, fmt.Errorf("%q is not a tile path", path)
	}
	r.mu.RLock()
	scopes := make(map[string]bool, len(r.scopes))
	for p := range r.scopes {
		scopes[p] = true
	}
	comps := make(map[string]bool, len(r.components))
	for p := range r.components {
		comps[p] = true
	}
	r.mu.RUnlock()
	ck, sk := util.CompKey(path), util.ScopeKey(path)
	n := &r.names
	n.mu.Lock()
	if err := n.load(r.Root); err != nil {
		n.mu.Unlock()
		return moves, err
	}
	moves = AssignMoves{Path: path, Stores: storesOf(ck, "")}
	if h := n.comp[ck]; h != path {
		moves.CompKey, moves.From, moves.FromLive = ck, h, h != "" && comps[h]
		moves.Contest = slices.Clone(n.contested[ck])
	}
	if scopes[path] && sk != wsKey && n.scope[sk] != path {
		moves.ScopeKey, moves.ScopeFrom = sk, n.scope[sk]
		moves.ScopeLive = n.scope[sk] != "" && scopes[n.scope[sk]]
		moves.Stores = append(moves.Stores, storesOf("", sk)...)
	}
	if (moves.FromLive || moves.ScopeLive) && !force {
		n.mu.Unlock()
		return moves, ErrAssignLive
	}
	if moves.CompKey != "" {
		n.markClaimed(path)
		n.comp[ck] = path
		delete(n.contested, ck)
		n.gen++
	}
	if moves.ScopeKey != "" {
		n.markClaimed(path)
		n.scope[sk] = path
		n.gen++
	}
	n.mu.Unlock()
	return moves, n.save(r.Root)
}

// storesOf lists the workspace-relative stores named after a storage name
// or a scope data key (what an assignment hands over).
func storesOf(ck, sk string) []string {
	if ck != "" {
		return append(localStores(ck), "its backup archives ("+ck+")")
	}
	return scopeStores(sk)
}

// ReleaseNames drops every name path owns: an admin's act once a removed
// tile's state is gone or meant for whoever takes the name next (the next
// path to claim it inherits its vault, build and data). A registered
// component or a live scope keeps its names. A contested name is never
// released: an assignment settles it.
func (r *Registry) ReleaseNames(path string) ([]string, error) {
	r.mu.RLock()
	_, live := r.components[path]
	_, scope := r.scopes[path]
	r.mu.RUnlock()
	if live || scope {
		return nil, fmt.Errorf("%s is a registered tile or scope: it keeps its names — remove or rename it first", path)
	}
	n := &r.names
	n.mu.Lock()
	if err := n.load(r.Root); err != nil {
		n.mu.Unlock()
		return nil, err
	}
	out := []string{}
	for _, k := range slices.Sorted(maps.Keys(n.comp)) {
		if n.comp[k] == path {
			delete(n.comp, k)
			out = append(out, k)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(n.scope)) {
		if n.scope[k] == path {
			delete(n.scope, k)
			out = append(out, "scope:"+k)
		}
	}
	if len(out) > 0 {
		n.gen++
	}
	n.mu.Unlock()
	return out, n.save(r.Root)
}

// NamesOf is what the table says of path's names: its storage name and
// scope data key, each with its owner ("" none), and the paths contesting
// the storage name.
func (r *Registry) NamesOf(path string) (compKey, compHolder, scopeKey, scopeHolder string, contest []string, err error) {
	n := &r.names
	n.mu.Lock()
	defer n.mu.Unlock()
	if err := n.load(r.Root); err != nil {
		return "", "", "", "", nil, err
	}
	compKey, scopeKey = util.CompKey(path), util.ScopeKey(path)
	return compKey, n.comp[compKey], scopeKey, n.scope[scopeKey], slices.Clone(n.contested[compKey]), nil
}

// NameClaimCount is how many names the table holds (storage, scope,
// contested).
func (r *Registry) NameClaimCount() (comp, scope, contested int) {
	n := &r.names
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.load(r.Root) != nil {
		return 0, 0, 0
	}
	return len(n.comp), len(n.scope), len(n.contested)
}

// recordedPaths are the tile paths xbind holds records for besides the
// tiles walked: an offloaded tile (the lifecycle table), grants, bindings,
// interface instances and ingress hosts naming one, an owner entry, a
// deployment record, a PR target. The first boot claims their names too,
// so a colliding newcomer can't take a tile's that is away (review F6).
// Each store is xbind's own (data/, the root manifest). Backup archives
// are keyed by the storage name itself, at the archiver: no path to read.
func recordedPaths(root string, ws WorkspaceManifest) []string {
	set := map[string]bool{}
	add := func(p string) {
		if p = strings.Trim(p, "/"); p != "" && !strings.ContainsAny(p, "*:") {
			set[p] = true
		}
	}
	for p := range ws.Lifecycle {
		add(p)
	}
	for _, g := range ws.Grants {
		add(g.From)
		if t, ok := strings.CutPrefix(g.Target, "code:"); ok {
			add(t)
		} else if !strings.Contains(g.Target, ":") {
			add(g.Target)
		}
	}
	for comp, slots := range ws.Bindings {
		add(comp)
		for _, b := range slots {
			for _, ref := range b {
				prov, _, _ := strings.Cut(ref.Ref, "#")
				add(prov)
			}
		}
	}
	for p := range ws.IfaceInstances {
		add(p)
	}
	for p := range ws.IngressHosts {
		add(p)
	}
	var owners struct {
		Owners map[string]string `json:"owners"`
	}
	if b, err := os.ReadFile(filepath.Join(root, "data", "users.json")); err == nil && json.Unmarshal(b, &owners) == nil {
		for p := range owners.Owners {
			add(p)
		}
	}
	readTile := func(file string, field string) bool {
		b, err := os.ReadFile(file)
		if err != nil {
			return false
		}
		var m map[string]json.RawMessage
		var s string
		if json.Unmarshal(b, &m) != nil || json.Unmarshal(m[field], &s) != nil {
			return false
		}
		add(s)
		return true
	}
	if ents, err := os.ReadDir(filepath.Join(root, "data", "deployments")); err == nil {
		for _, e := range ents {
			if e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".json") {
				readTile(filepath.Join(root, "data", "deployments", e.Name()), "tile")
			}
		}
	}
	if ents, err := os.ReadDir(filepath.Join(root, "data", "prs")); err == nil {
		for _, e := range ents {
			sub, _ := os.ReadDir(filepath.Join(root, "data", "prs", e.Name()))
			for _, s := range sub {
				if s.IsDir() && readTile(filepath.Join(root, "data", "prs", e.Name(), s.Name(), "meta.json"), "target") {
					break
				}
			}
		}
	}
	return slices.Sorted(maps.Keys(set))
}
