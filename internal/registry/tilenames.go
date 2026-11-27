package registry

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/util"
)

// Tile names (docs/elements.md → "Tile paths and the names xbind keeps").
// xbind names a tile's state after its path with two key functions that
// are not injective:
//
//   - util.CompKey — the path's first 24 characters ("/" → "~") and 32 bits
//     of its SHA-256 — names data/vault/<key>.json, .xbin/build/<key>/,
//     .xbin/env, .xbin/cache/tile, .xbin/log, the run directory, cgroup
//     leaves, sandbox ids, ingress sockets, backup archives and refs, PRs,
//     prefs buckets, and a session's terminal layer .xbin/term/<key> (by the
//     session's directory). A path sharing another's first 24 characters is
//     ground to the same key in seconds.
//   - util.ScopeKey — "/" → "~" — names a scope's resource data
//     (scopekeys.go): apps/a~b and apps/a/b have one.
//
// Renaming would move every workspace's state, and an older xbind would no
// longer find it. So the names stay, and each has one owner, recorded in
// data/tile-names.json (xbind's own: no sandbox sees data/), written
// atomically:
//
//   - A component is registered only if its CompKey is unclaimed or claimed
//     by its own path. A newcomer whose name another path holds is no
//     component at all: no backend, build, vault, resources, terminal layer
//     or frame of its own; what addresses its directory reaches the tile it
//     sits in, whose writers made it. NameRefusals says why, as alerts for
//     admins and for the people who can read the path.
//   - Claims are sticky. A removed or moved tile keeps its names (its vault,
//     data and build may still be on disk); the same path always takes them
//     back; only an admin releases or reassigns one (ReleaseNames,
//     AssignNames).
//   - The first boot with no table claims the name of every component it
//     registers. Paths that already share one (an attack in place, or a
//     freak accident) are refused together, as are new paths that appear in
//     one scan sharing a name: no scan order picks a winner. They stay
//     refused until one is renamed or an admin assigns the name.
//   - Creation routes claim before they write (ClaimNew): of two racing
//     creates one wins, and a claim whose tile never got written stays its
//     own path's, harmlessly.
//   - '~' is refused in a new tile's path (util.TildeNameRefusal). A
//     directory spelled with '~' that the table doesn't know is not
//     registered; one known before (from the first boot on) keeps working.
//   - A name derived for a path that is not a component — a session's
//     directory (its terminal layer), a frame's sub-path (its prefs
//     bucket) — is claimed for that path too (ClaimPath), or refused while
//     another path holds it.
//
// Sealed components claim nothing: a sealed CompKey (xbin~<name>-<hash>,
// a name short enough never to be cut) is a workspace path's only for a
// directory literally named xbin~<name> with the same 32-bit hash, which
// sealed.go refuses to ship.

const tileNamesFile = "tile-names.json" // under data/

// tileNamesDoc is the table on disk.
type tileNamesDoc struct {
	Comp  map[string]string `json:"comp"`  // util.CompKey → the path that owns it
	Scope map[string]string `json:"scope"` // util.ScopeKey → the scope that owns it
}

// tileNames is the registry's claims table.
type tileNames struct {
	mu      sync.Mutex
	loaded  bool
	fresh   bool // no table on disk at load: this process's first scan knows every directory it finds
	doc     tileNamesDoc
	dirty   bool  // claims not on disk yet (a failed write); retried at the next change
	loadErr error // the table exists but can't be read: every scan fails until it is fixed
}

func tileNamesPath(root string) string { return filepath.Join(root, "data", tileNamesFile) }

// load reads the table once; call with n.mu held.
func (n *tileNames) load(root string) error {
	if n.loaded {
		return n.loadErr
	}
	n.loaded = true
	n.doc = tileNamesDoc{Comp: map[string]string{}, Scope: map[string]string{}}
	b, err := os.ReadFile(tileNamesPath(root)) // xbind-owned: data/ is masked out of every sandbox
	if errors.Is(err, fs.ErrNotExist) {
		n.fresh = true
		n.importScopeClaims(root)
		return nil
	}
	if err == nil {
		var doc tileNamesDoc
		if err = json.Unmarshal(b, &doc); err == nil {
			maps.Copy(n.doc.Comp, doc.Comp)
			maps.Copy(n.doc.Scope, doc.Scope)
			return nil
		}
	}
	// Fail closed: without the table a newcomer can't be told from a tile
	// that holds a name. Moving it aside is the operator's act: the next
	// boot then claims anew from what is on disk.
	n.loadErr = fmt.Errorf("%s can't be read (%v): xbind can't tell which tile owns which storage name — move the file aside to have xbind claim the names of the tiles present anew (a removed tile's names are then forgotten; docs/elements.md)", tileNamesPath(root), err)
	return n.loadErr
}

// importScopeClaims takes, at the first boot, the holders D118 recorded for
// contested scope keys (data/scope-keys.json, which an older xbind keeps
// reading; this one no longer writes it).
func (n *tileNames) importScopeClaims(root string) {
	b, err := os.ReadFile(filepath.Join(root, "data", scopeKeysFile)) // xbind-owned
	if err != nil {
		return
	}
	var old map[string]string
	if err := json.Unmarshal(b, &old); err != nil {
		slog.Warn("tile names: unreadable D118 scope key claims, not imported", "file", scopeKeysFile, "err", err)
		return
	}
	maps.Copy(n.doc.Scope, old)
}

// persist writes the table; call with n.mu held. A failure is logged and
// retried at the next change: what is in memory still decides.
func (n *tileNames) persist(root string) error {
	b, err := json.MarshalIndent(n.doc, "", "  ")
	if err == nil {
		err = fsutil.WriteFileAtomicIn(tileNamesPath(root), append(b, '\n'), 0o600)
	}
	n.dirty = err != nil
	if err != nil {
		slog.Error("tile names: can't record the table", "file", tileNamesPath(root), "err", err)
	}
	return err
}

// hasTilde reports whether p has a '~' in any segment.
func hasTilde(p string) bool { return strings.Contains(p, "~") }

// admit decides, for one scan, which workspace components keep their
// CompKey, claiming the free ones, and returns the others' refusals and
// whether this was the first scan of a workspace with no table (which
// knows every directory it finds). Sealed components are not passed.
func (n *tileNames) admit(root string, paths []string) (refused map[string]NameRefusal, fresh bool, err error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if err := n.load(root); err != nil {
		return nil, false, err
	}
	fresh, n.fresh = n.fresh, false
	byKey := map[string][]string{}
	for _, p := range paths {
		k := util.CompKey(p)
		byKey[k] = append(byKey[k], p)
	}
	refused = map[string]NameRefusal{}
	changed := n.dirty || fresh
	for key, ps := range byKey {
		slices.Sort(ps)
		holder := n.doc.Comp[key]
		var cands []string
		for _, p := range ps {
			switch {
			case p == holder:
			case holder != "":
				refused[p] = NameRefusal{Path: p, Key: key, Holder: holder}
			case hasTilde(p) && !fresh:
				refused[p] = NameRefusal{Path: p, Key: key, Tilde: true}
			default:
				cands = append(cands, p)
			}
		}
		switch {
		case holder != "" || len(cands) == 0:
		case len(cands) == 1:
			n.doc.Comp[key], changed = cands[0], true
		default:
			for _, p := range cands {
				refused[p] = NameRefusal{Path: p, Key: key, Others: slices.DeleteFunc(slices.Clone(cands), func(o string) bool { return o == p })}
			}
		}
	}
	if changed {
		_ = n.persist(root)
	}
	return refused, fresh, nil
}

// scopeHolder is the scope that owns scope key key ("" none); call with
// n.mu held, after load.
func (n *tileNames) scopeHolder(key string) string { return n.doc.Scope[key] }

// NameRefusal is why a directory with a manifest (or an index.html) is not
// registered as a component: its storage name is another path's, it shares
// one with other new directories, or it is spelled with a '~' xbind didn't
// know (tilenames.go).
type NameRefusal struct {
	Path   string   `json:"path"`
	Key    string   `json:"key"`              // util.CompKey(Path)
	Holder string   `json:"holder,omitempty"` // the path that owns the name
	Others []string `json:"others,omitempty"` // the other new paths sharing it, when no path owns it
	Tilde  bool     `json:"tilde,omitempty"`  // refused for a '~' in its path
}

// Message is the refusal as a viewer reads it; reveal says whether they
// may know of another path (an admin, a reader of it): otherwise it is
// "another tile".
func (nr NameRefusal) Message(reveal func(path string) bool) string {
	what := nr.Path + " is not registered as a tile: "
	assign := " — rename the directory; a workspace admin can give the name to it instead (bx tile-names assign " + nr.Path + ")"
	switch {
	case nr.Tilde:
		return what + `'~' isn't allowed in new tile names ("/" and "~" map to one data key) — rename the directory without '~'; a workspace admin can admit it as it is (bx tile-names assign ` + nr.Path + ")"
	case nr.Holder != "":
		other := "another tile"
		if reveal != nil && reveal(nr.Holder) {
			other = nr.Holder
		}
		return what + "its storage name " + nr.Key + " (its vault, build, logs and terminal layer are named after the first 24 characters of a path and a short hash) belongs to " + other + assign
	}
	others := "another new directory"
	var named []string
	for _, o := range nr.Others {
		if reveal != nil && reveal(o) {
			named = append(named, o)
		}
	}
	if len(named) == len(nr.Others) && len(named) > 0 {
		others = strings.Join(named, ", ")
	}
	return what + "it shares its storage name " + nr.Key + " with " + others + ", and none held it before, so none is registered" + assign
}

// NameRefusals lists the directories the last scan did not register for
// their names, by path.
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

// NameTaken is a claim refused because another path owns the name.
type NameTaken struct {
	Path   string // the path that asked
	Key    string // the name
	Holder string // its owner
	Scope  bool   // the scope data key (util.ScopeKey), not the storage name
}

func (e *NameTaken) Error() string { return e.Message(true) }

// Message names the owner only when reveal (the caller may know of it).
func (e *NameTaken) Message(reveal bool) string {
	other := "another tile"
	if reveal {
		other = e.Holder
	}
	if e.Scope {
		return e.Path + ": it would share its resource data key " + e.Key + ` with ` + other + ` ("/" and "~" in a path map to the same key) — pick another path`
	}
	return e.Path + ": its storage name " + e.Key + " (its vault, build, logs and terminal layer are named after the first 24 characters of a path and a short hash) belongs to " + other + " — pick another path"
}

// NameHolder is the path that owns path's storage name when it is another
// path ("", false when path owns it or nobody does): the check a reader of
// a CompKey-named store makes for a path it was handed.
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
	h := n.doc.Comp[util.CompKey(path)]
	return h, h != "" && h != path
}

// ClaimPath makes path the owner of its storage name before a caller writes
// a CompKey-named store for a path that need not be a component (a
// session's directory: its terminal layer; a frame's sub-path: its prefs
// bucket), or says who owns it. A free name is claimed, sticky like any
// other.
func (r *Registry) ClaimPath(path string) error {
	if path == "" {
		return nil
	}
	n := &r.names
	n.mu.Lock()
	defer n.mu.Unlock()
	if err := n.load(r.Root); err != nil {
		return err
	}
	key := util.CompKey(path)
	switch h := n.doc.Comp[key]; {
	case h == path:
		return nil
	case h != "":
		return &NameTaken{Path: path, Key: key, Holder: h}
	}
	n.doc.Comp[key] = path
	if err := n.persist(r.Root); err != nil {
		delete(n.doc.Comp, key)
		return fmt.Errorf("can't record %s's storage name: %w", path, err)
	}
	return nil
}

// ClaimNew takes the names a new tile at path derives, right before a
// creation route writes it: its storage name, unless another path owns it,
// and it checks that no other scope owns its scope data key. The '~' rule
// holds here too.
func (r *Registry) ClaimNew(path string) error {
	if why := util.TildeNameRefusal(path); why != "" {
		return errors.New(why)
	}
	n := &r.names
	n.mu.Lock()
	defer n.mu.Unlock()
	if err := n.load(r.Root); err != nil {
		return err
	}
	if sk := util.ScopeKey(path); n.doc.Scope[sk] != "" && n.doc.Scope[sk] != path {
		return &NameTaken{Path: path, Key: sk, Holder: n.doc.Scope[sk], Scope: true}
	}
	key := util.CompKey(path)
	switch h := n.doc.Comp[key]; {
	case h == path:
		return nil
	case h != "":
		return &NameTaken{Path: path, Key: key, Holder: h}
	}
	n.doc.Comp[key] = path
	if err := n.persist(r.Root); err != nil {
		delete(n.doc.Comp, key)
		return fmt.Errorf("can't record %s's storage name: %w", path, err)
	}
	return nil
}

// AssignNames is an admin's decision: path owns its storage name — taken
// from whichever path held it — and, when a scope roots at path, its scope
// data key. A refused directory is then registered at the next scan (a
// '~' one too), and the previous holder, if it is still there, is refused.
// What the name's stores hold (vault, build, data) becomes path's.
func (r *Registry) AssignNames(path string) (prev map[string]string, err error) {
	if !util.ComponentPathOK(path) || util.SealedPath(path) {
		return nil, fmt.Errorf("%q is not a tile path", path)
	}
	r.mu.RLock()
	_, isScope := r.scopes[path]
	r.mu.RUnlock()
	n := &r.names
	n.mu.Lock()
	defer n.mu.Unlock()
	if err := n.load(r.Root); err != nil {
		return nil, err
	}
	prev = map[string]string{}
	ck := util.CompKey(path)
	if h := n.doc.Comp[ck]; h != path {
		prev[ck] = h
		n.doc.Comp[ck] = path
	}
	if sk := util.ScopeKey(path); isScope && n.doc.Scope[sk] != path && sk != wsKey {
		prev[sk] = n.doc.Scope[sk]
		n.doc.Scope[sk] = path
	}
	if len(prev) == 0 {
		return prev, nil
	}
	return prev, n.persist(r.Root)
}

// ReleaseNames drops every name path owns: an admin's act once a removed
// tile's state is gone or meant for whoever takes the name next (the next
// path to claim it inherits its vault, build and data). A registered
// component or a live scope keeps its names.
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
	defer n.mu.Unlock()
	if err := n.load(r.Root); err != nil {
		return nil, err
	}
	var out []string
	for k, p := range n.doc.Comp {
		if p == path {
			delete(n.doc.Comp, k)
			out = append(out, k)
		}
	}
	for k, p := range n.doc.Scope {
		if p == path {
			delete(n.doc.Scope, k)
			out = append(out, "scope:"+k)
		}
	}
	slices.Sort(out)
	if len(out) == 0 {
		return out, nil
	}
	return out, n.persist(r.Root)
}

// NamesOf is what the table says of path's names: its storage name and
// scope data key, each with its owner ("" none).
func (r *Registry) NamesOf(path string) (compKey, compHolder, scopeKey, scopeHolder string, err error) {
	n := &r.names
	n.mu.Lock()
	defer n.mu.Unlock()
	if err := n.load(r.Root); err != nil {
		return "", "", "", "", err
	}
	compKey, scopeKey = util.CompKey(path), util.ScopeKey(path)
	return compKey, n.doc.Comp[compKey], scopeKey, n.doc.Scope[scopeKey], nil
}

// NameClaimCount is how many names the table holds (storage, scope).
func (r *Registry) NameClaimCount() (comp, scope int) {
	n := &r.names
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.load(r.Root) != nil {
		return 0, 0
	}
	return len(n.doc.Comp), len(n.doc.Scope)
}
