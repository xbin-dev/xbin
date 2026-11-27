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

	"github.com/xbin-dev/xbin/internal/fsutil"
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
//     prefs buckets, and a session's terminal layer .xbin/term/<key> (by the
//     session's directory). A path sharing another's first 24 bytes is
//     ground to the same key in seconds.
//   - util.ScopeKey — "/" → "~" — names a scope's resource data
//     (scopekeys.go): apps/a~b and apps/a/b have one.
//
// Renaming would move every workspace's state, and an older xbind would no
// longer find it. So the names stay, and each has one owner, recorded in
// data/tile-names.json (tilenamesstore.go: paths, the keys recomputed):
//
//   - The table holds tiles and scopes only. A component is registered only
//     if its CompKey is unclaimed or claimed by its own path. One whose name
//     another path holds, that met another sharing it with none holding it
//     (contested: refused together, until an admin assigns the name — no
//     scan order, no later route, picks a winner), that is spelled with a
//     '~' the table doesn't know, or that lies inside such a directory, is
//     an INERT entry: no component, and Resolve answers nothing for it or
//     beneath it — no frame, no files, no session, no backend, no vault, no
//     resources — never the tile it sits in (review F5). NameRefusals says
//     why, as alerts for admins and for the people who can read the path.
//   - Claims are sticky. A removed or moved tile keeps its names (its vault,
//     data and build may still be on disk); the same path always takes them
//     back; only an admin releases or reassigns one (ReleaseNames,
//     AssignNames — which refuses to move a live tile's names unless forced).
//   - The first boot with no table claims the name of every component it
//     registers and of every path xbind holds records for (an offloaded
//     tile, an owner entry, a deployment record, a grant, a PR target:
//     recordedPaths). Paths that already share one (an attack in place, or
//     an accident) are contested.
//   - Creation routes claim before they write (ClaimNew): of two racing
//     creates one wins, and a claim whose tile never got written stays its
//     own path's, harmlessly.
//   - '~' is refused in a new tile's path (util.TildeNameRefusal).
//   - A store named after a path that is no tile — a session's directory
//     (its terminal layer), a frame's sub-path (its prefs bucket) — claims
//     nothing here. It records its owner path inside itself, where xbind
//     alone writes, and each use checks (UsePathName) that no tile, scope or
//     contest holds the name, and that the store's owner is the asking
//     path (internal/term, internal/obs). No table write on those paths.
//
// Sealed components claim nothing: a sealed CompKey (xbin~<name>-<hash>,
// a name short enough never to be cut) is a workspace path's only for a
// directory literally named xbin~<name> with the same 32-bit hash, which
// sealed.go refuses to ship.
//
// Lock order: the table's lock is never waited for while the registry's is
// held, and nothing writes to disk under either (tilenamesstore.go save).

// maxPathName bounds a path a name is derived for at use (a frame token, a
// store): longer ones are refused. Tiles of any length that exist keep
// working.
const maxPathName = 1024

// hasTilde reports whether p has a '~' in any segment.
func hasTilde(p string) bool { return strings.Contains(p, "~") }

// admit decides, for one scan, which walked components keep their CompKey,
// staging claims of the free ones (Rescan saves them before it publishes),
// and returns the others' refusals — none of which is ever registered —,
// whether this was the first scan of a workspace with no table, and the
// walked paths that took a name new to them (not at the first scan). At
// that scan the paths xbind holds records for (recorded) claim their names
// too: they never become components here. Sealed components are not
// passed.
func (n *tileNames) admit(root string, walked []string, recorded func() []string) (refused map[string]NameRefusal, fresh bool, newNames []string, err error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if err := n.load(root); err != nil {
		return nil, false, nil, err
	}
	fresh, n.fresh = n.fresh, false
	isWalked := make(map[string]bool, len(walked))
	byKey := map[string][]string{}
	for _, p := range walked {
		isWalked[p] = true
		k := util.CompKey(p)
		byKey[k] = append(byKey[k], p)
	}
	if fresh && recorded != nil {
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
			case hasTilde(p) && !fresh && isWalked[p]:
				refused[p] = NameRefusal{Path: p, Key: key, Tilde: true}
			default:
				cands = append(cands, p)
			}
		}
		switch {
		case holder != "" || len(contest) > 0 || len(cands) == 0:
		case len(cands) == 1:
			n.comp[key] = cands[0]
			n.gen++
			if !fresh && isWalked[cands[0]] {
				newNames = append(newNames, cands[0]) // a name new to its path: what is under it isn't this tile's (tilenamesaside.go)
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
	return refused, fresh, newNames, nil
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
// spelled with a '~' xbind didn't know, or it lies inside such a directory.
type NameRefusal struct {
	Path   string   `json:"path"`
	Key    string   `json:"key"`              // util.CompKey(Path)
	Holder string   `json:"holder,omitempty"` // the path that owns the name
	Others []string `json:"others,omitempty"` // the other paths contesting it, when none owns it
	Tilde  bool     `json:"tilde,omitempty"`  // refused for a '~' in its path
	Inside string   `json:"inside,omitempty"` // refused as it lies inside this refused directory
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
	case nr.Inside != "":
		return what + "it lies inside " + name(nr.Inside) + ", which isn't registered for its storage name — nothing beneath it is served or run until that is settled"
	case nr.Tilde:
		return what + `'~' isn't allowed in new tile names ("/" and "~" map to one data key) — rename the directory without '~'`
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

// EnclosingTile is the registered component path lies in, past any inert
// entry on the way ("" none): whose readers may see why an inert directory
// is refused — never a way to reach what is in it (Resolve answers nothing
// there).
func (r *Registry) EnclosingTile(path string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for p := strings.Trim(path, "/"); p != ""; {
		if c, ok := r.components[p]; ok {
			return c.Path
		}
		i := strings.LastIndexByte(p, '/')
		if i < 0 {
			break
		}
		p = p[:i]
	}
	return ""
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
// path owns it (holder), or it is contested (holder ""). false: path owns
// it, or nobody does.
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

// UsePathName is the check a store named after a path makes before it is
// used for that path (a session's terminal layer, a frame's prefs bucket;
// a frame token minted for it): the path is at most maxPathName bytes, is
// a registered tile or a directory inside one — reached without a link, in
// no inert entry — and no tile, scope or contest holds its storage name.
// It writes nothing: the store records its own owner (review F3).
func (r *Registry) UsePathName(path string) error {
	if path == "" {
		return nil
	}
	if len(path) > maxPathName {
		return fmt.Errorf("a path of %d bytes: at most %d", len(path), maxPathName)
	}
	c, _, ok := r.Resolve(path)
	switch {
	case !ok || c == nil:
		return fmt.Errorf("%s is inside no tile", path)
	case c.Path != path && !c.Sealed:
		d, err := fsutil.OpenIn(r.Root, path, "")
		if err != nil {
			return fmt.Errorf("%s is no directory of %s", path, c.Path)
		}
		fi, err := d.Stat()
		d.Close()
		if err != nil || !fi.IsDir() {
			return fmt.Errorf("%s is no directory of %s", path, c.Path)
		}
	}
	if h, elsewhere := r.NameHolder(path); elsewhere {
		return &NameTaken{Path: path, Key: util.CompKey(path), Holder: h}
	}
	return nil
}

// ClaimNew takes the names a new tile at path derives, right before a
// creation route writes it: its storage name, unless another path owns it
// or it is contested, and it checks that no other scope owns its scope
// data key. The '~' rule holds here too. The claim is on disk when this
// returns nil.
func (r *Registry) ClaimNew(path string) error {
	if why := util.TildeNameRefusal(path); why != "" {
		return errors.New(why)
	}
	n := &r.names
	n.mu.Lock()
	if err := n.load(r.Root); err != nil {
		n.mu.Unlock()
		return err
	}
	key := util.CompKey(path)
	var err error
	switch sk := util.ScopeKey(path); {
	case n.scope[sk] != "" && n.scope[sk] != path:
		err = &NameTaken{Path: path, Key: sk, Holder: n.scope[sk], Scope: true}
	case n.comp[key] == path:
		n.mu.Unlock()
		return nil
	case n.comp[key] != "":
		err = &NameTaken{Path: path, Key: key, Holder: n.comp[key]}
	case len(n.contested[key]) > 0:
		err = &NameTaken{Path: path, Key: key}
	}
	if err != nil {
		n.mu.Unlock()
		return err
	}
	n.comp[key] = path
	n.gen++
	n.mu.Unlock()
	if err := n.save(r.Root); err != nil {
		n.mu.Lock()
		if n.comp[key] == path {
			delete(n.comp, key) // never on disk: never used
			n.gen++
		}
		n.mu.Unlock()
		return fmt.Errorf("can't record %s's storage name: %w", path, err)
	}
	return nil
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
		n.comp[ck] = path
		delete(n.contested, ck)
		n.gen++
	}
	if moves.ScopeKey != "" {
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
		return []string{"data/vault/" + ck + ".json", ".xbin/build/" + ck, ".xbin/term/" + ck, ".xbin/env/" + ck,
			".xbin/cache/tile/" + ck, ".xbin/log/" + ck + ".log", "data/prs/" + ck, "data/backup-refs/" + ck + ".json", "its backup archives (" + ck + ")"}
	}
	return []string{"data/resources/" + sk, "data/resources-enc/" + sk}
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
