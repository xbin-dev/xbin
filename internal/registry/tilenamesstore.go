package registry

// tilenamesstore.go — how the tile-names table (tilenames.go) is kept on
// disk: data/tile-names.json, xbind's own (no sandbox sees data/), written
// atomically. It holds PATHS, never the names derived from them: every key
// is recomputed at load as util.CompKey(path) / util.ScopeKey(path). A key
// cut at byte 24 can split a UTF-8 character, and JSON would have stored
// such a key with U+FFFD in it, no longer the key the path derives after a
// restart (review F1). A path that isn't UTF-8 (a directory name is any
// bytes) is kept in base64 beside the others, so every path round-trips.
//
// The table holds tiles and scopes, the paths contesting a name, and when
// a claim's path went absent (tilenamesprune.go). Its writes are rare (a create, a scan that
// registers or forgets something, an admin's decision). A write is
// marshalled under the table's lock and put on disk outside it, so a reader
// never waits for a disk; and the table's lock is never taken under the
// registry's (tilenames.go). Two xbinds on one workspace are unsupported,
// as they always were: each keeps its own table in memory, and the last
// save wins.
//
// A table that doesn't parse, or contradicts itself (two paths owning one
// name), fails the boot closed: without it a newcomer can't be told from a
// tile that holds a name. Its size never does (review S2): a large table
// loads, with a warning.

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"unicode/utf8"

	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/util"
)

const (
	tileNamesFile    = "tile-names.json" // under data/
	tileNamesVersion = 2                 // the "v" a table must carry: a first scan writes it (an empty or foreign file is no table)
)

// warnTableSize: a table larger than this is still read, with a warning
// (every claim of a path that is gone and left nothing is dropped:
// tilenamesprune.go).
const warnTableSize = 16 << 20

// namesFile is the table on disk.
type namesFile struct {
	V            int      `json:"v"`
	Tiles        []string `json:"tiles"`                  // paths owning their util.CompKey
	TilesRaw     []string `json:"tilesRaw,omitempty"`     // the same, base64, for paths that aren't UTF-8
	Scopes       []string `json:"scopes"`                 // scope paths owning their util.ScopeKey
	ScopesRaw    []string `json:"scopesRaw,omitempty"`    //
	Contested    []string `json:"contested,omitempty"`    // paths that met sharing a storage name none held: refused until an admin assigns it
	ContestedRaw []string `json:"contestedRaw,omitempty"` //
	Layers       []string `json:"layers,omitempty"`       // read and ignored: a round of this change, never released, attributed old layers here
	LayersRaw    []string `json:"layersRaw,omitempty"`    //
	Absent       []absent `json:"absent,omitempty"`       // claims whose path is gone from disk, since when (tilenamesprune.go)
	Pending      []marked `json:"pending,omitempty"`      // directories no scan could read, why, since when (tilenamespending.go)
}

// marked is a pending directory; Raw is its path in base64 when it isn't
// UTF-8.
type marked struct {
	Path   string `json:"path,omitempty"`
	Raw    string `json:"raw,omitempty"`
	Why    string `json:"why"`
	Since  int64  `json:"since"`
	Unread bool   `json:"unread,omitempty"`
}

// absent is a claim's path gone from disk since Since (unix seconds); Raw
// is the path in base64 when it isn't UTF-8.
type absent struct {
	Path  string `json:"path,omitempty"`
	Raw   string `json:"raw,omitempty"`
	Since int64  `json:"since"`
}

// tileNames is the registry's claims table, in memory.
type tileNames struct {
	mu        sync.Mutex
	loaded    bool
	fresh     bool                // no table on disk at load, and no scan has opened the workspace root yet: the next that does knows every directory it finds
	comp      map[string]string   // util.CompKey → the path that owns it
	scope     map[string]string   // util.ScopeKey → the scope that owns it
	contested map[string][]string // util.CompKey → the paths that met sharing it, none holding it
	gen       uint64              // bumped by every change
	loadErr   error               // the table exists but can't be read: every scan fails until it is fixed

	// absent: claim holders gone from disk, since when (unix seconds), as
	// recorded; absentNow: those this process recorded (tilenamesprune.go)
	absent    map[string]int64
	absentNow map[string]bool
	pending   map[string]pendingMark // directories no scan could read (tilenamespending.go)
	// what the last scan of this process walked: the claims of the paths
	// that left it since are looked at for pruning (tilenamesprune.go); nil
	// before the first, when every absent one is
	lastWalked, lastScopes map[string]bool
	claimedNow             map[string]bool // claimed by a route since the last prune: never pruned by it (its tile may not be written yet)

	wmu     sync.Mutex // serializes the writes, outside mu
	written uint64     // the generation on disk
}

func tileNamesPath(root string) string { return filepath.Join(root, "data", tileNamesFile) }

// load reads the table once; call with n.mu held.
func (n *tileNames) load(root string) error {
	if n.loaded {
		return n.loadErr
	}
	n.loaded = true
	n.comp, n.scope, n.contested = map[string]string{}, map[string]string{}, map[string][]string{}
	n.absent, n.absentNow, n.pending = map[string]int64{}, map[string]bool{}, map[string]pendingMark{}
	b, err := os.ReadFile(tileNamesPath(root)) // xbind-owned: data/ is masked out of every sandbox
	if errors.Is(err, fs.ErrNotExist) {
		n.fresh = true
		n.gen = 1 // the first scan writes the table, empty or not: the next boot is no first boot
		n.importScopeClaims(root)
		return nil
	}
	if err != nil {
		return n.failLoad(root, err)
	}
	if len(b) > warnTableSize {
		slog.Warn("tile names: the table is large (it still loads; the claims of paths that are gone and left nothing are dropped as scans meet them)", "file", tileNamesPath(root), "bytes", len(b))
	}
	var head struct {
		V int `json:"v"`
	}
	if err := json.Unmarshal(b, &head); err != nil {
		return n.failLoad(root, err)
	}
	switch {
	case head.V > tileNamesVersion:
		return n.failLoad(root, fmt.Errorf(`it is version %d, written by a newer xbind than this one (which reads version %d): run that version, or move the file aside`, head.V, tileNamesVersion))
	case head.V != tileNamesVersion:
		return n.failLoad(root, fmt.Errorf(`its "v" is %d: no xbind writes that (this one writes version %d)`, head.V, tileNamesVersion))
	}
	var f namesFile
	if err := json.Unmarshal(b, &f); err != nil {
		return n.failLoad(root, err)
	}
	tiles, err := joinPaths(f.Tiles, f.TilesRaw)
	if err == nil {
		for _, p := range tiles {
			k := util.CompKey(p)
			if o, dup := n.comp[k]; dup {
				err = fmt.Errorf("%s and %s both own the storage name %s", o, p, k)
				break
			}
			n.comp[k] = p
		}
	}
	var scopes, contested []string
	if err == nil {
		scopes, err = joinPaths(f.Scopes, f.ScopesRaw)
	}
	if err == nil {
		for _, p := range scopes {
			k := util.ScopeKey(p)
			if o, dup := n.scope[k]; dup {
				err = fmt.Errorf("scopes %s and %s both own the data key %s", o, p, k)
				break
			}
			n.scope[k] = p
		}
	}
	if len(f.Layers)+len(f.LayersRaw) > 0 {
		slog.Info("tile names: the table names directories' terminal layers from before (an unreleased round of this change): ignored — every directory's terminal starts on its own layer", "layers", len(f.Layers)+len(f.LayersRaw))
	}
	if err == nil {
		contested, err = joinPaths(f.Contested, f.ContestedRaw)
	}
	for _, p := range contested {
		if err != nil {
			break
		}
		k := util.CompKey(p)
		if h := n.comp[k]; h != "" {
			err = fmt.Errorf("the storage name %s is %s's and contested by %s", k, h, p)
		}
		n.contested[k] = append(n.contested[k], p)
	}
	for _, a := range f.Absent {
		if err != nil {
			break
		}
		p := a.Path
		if a.Raw != "" {
			var raw []byte
			if raw, err = base64.StdEncoding.DecodeString(a.Raw); err != nil {
				err = fmt.Errorf("an absent path isn't base64: %v", err)
				break
			}
			p = string(raw)
		}
		n.absent[p] = a.Since
	}
	for _, m := range f.Pending {
		if err != nil {
			break
		}
		p := m.Path
		if m.Raw != "" {
			var raw []byte
			if raw, err = base64.StdEncoding.DecodeString(m.Raw); err != nil {
				err = fmt.Errorf("a pending path isn't base64: %v", err)
				break
			}
			p = string(raw)
		}
		n.pending[p] = pendingMark{why: m.Why, since: m.Since, unread: m.Unread}
	}
	if err != nil {
		return n.failLoad(root, err)
	}
	n.written = n.gen
	return nil
}

// failLoad: fail closed. Without the table a newcomer can't be told from a
// tile that holds a name; moving the file aside is the operator's act, and
// the next boot then claims anew from what is on disk.
func (n *tileNames) failLoad(root string, err error) error {
	n.loadErr = fmt.Errorf("%s can't be read (%v): xbind can't tell which tile owns which storage name — move it aside to have xbind claim the names of the tiles present anew (a removed tile's names are then forgotten, and sub-directories' terminal layers from before this version may start fresh; docs/elements.md)", tileNamesPath(root), err)
	return n.loadErr
}

// splitPaths sorts paths into those JSON keeps as they are and the base64
// of the others.
func splitPaths(ps []string) (utf8s, raw []string) {
	utf8s, raw = []string{}, nil
	for _, p := range ps {
		if utf8.ValidString(p) {
			utf8s = append(utf8s, p)
		} else {
			raw = append(raw, base64.StdEncoding.EncodeToString([]byte(p)))
		}
	}
	slices.Sort(utf8s)
	slices.Sort(raw)
	return utf8s, raw
}

func joinPaths(utf8s, raw []string) ([]string, error) {
	out := slices.Clone(utf8s)
	for _, r := range raw {
		b, err := base64.StdEncoding.DecodeString(r)
		if err != nil {
			return nil, fmt.Errorf("a stored path isn't base64: %v", err)
		}
		out = append(out, string(b))
	}
	return out, nil
}

// importScopeClaims takes, at the first boot, the holders D118 recorded for
// contested scope keys (data/scope-keys.json, which an older xbind keeps
// reading; this one no longer writes it) — by their paths, the key
// recomputed.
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
	for _, p := range old {
		n.scope[util.ScopeKey(p)] = p
	}
}

// marshal is the table's file now; call with n.mu held.
func (n *tileNames) marshal() []byte {
	f := namesFile{V: tileNamesVersion}
	f.Tiles, f.TilesRaw = splitPaths(slices.Collect(maps.Values(n.comp)))
	f.Scopes, f.ScopesRaw = splitPaths(slices.Collect(maps.Values(n.scope)))
	var contested []string
	for _, ps := range n.contested {
		contested = append(contested, ps...)
	}
	f.Contested, f.ContestedRaw = splitPaths(contested)
	if len(f.Contested) == 0 {
		f.Contested = nil
	}
	for _, p := range slices.Sorted(maps.Keys(n.absent)) {
		if n.comp[util.CompKey(p)] != p && n.scope[util.ScopeKey(p)] != p {
			continue // no claim of it left
		}
		a := absent{Path: p, Since: n.absent[p]}
		if !utf8.ValidString(p) {
			a.Path, a.Raw = "", base64.StdEncoding.EncodeToString([]byte(p))
		}
		f.Absent = append(f.Absent, a)
	}
	for _, p := range slices.Sorted(maps.Keys(n.pending)) {
		m := n.pending[p]
		e := marked{Path: p, Why: m.why, Since: m.since, Unread: m.unread}
		if !utf8.ValidString(p) {
			e.Path, e.Raw = "", base64.StdEncoding.EncodeToString([]byte(p))
		}
		f.Pending = append(f.Pending, e)
	}
	b, _ := json.MarshalIndent(f, "", " ")
	return append(b, '\n')
}

// generation is the table's generation now (0 before it is loaded).
func (n *tileNames) generation() uint64 {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.gen
}

// save puts the table as it is now on disk, unless a later save already did
// (or nothing changed). Call WITHOUT n.mu: the marshal takes it briefly, the
// write happens outside it. An error is the caller's to act on; what is in
// memory still decides, and the next save writes it. Before the first boot's
// scan — no table on disk, and no scan has opened the workspace root — it
// writes nothing: a table then would hold only what a route claimed, and
// every directory present would be a newcomer at the next start. What is in
// memory goes to disk with that scan's save; until then a restart is again
// the first boot, which knows every directory it finds.
func (n *tileNames) save(root string) error {
	n.mu.Lock()
	if !n.loaded || n.loadErr != nil || n.fresh {
		n.mu.Unlock()
		return n.loadErr
	}
	gen := n.gen
	var data []byte
	if gen > n.written {
		data = n.marshal()
	}
	n.mu.Unlock()
	if data == nil {
		return nil
	}
	n.wmu.Lock()
	defer n.wmu.Unlock()
	n.mu.Lock()
	done := gen <= n.written
	n.mu.Unlock()
	if done {
		return nil // a later generation is on disk already
	}
	if err := fsutil.WriteFileAtomicIn(tileNamesPath(root), data, 0o600); err != nil {
		slog.Error("tile names: can't record the table", "file", tileNamesPath(root), "err", err)
		return err
	}
	n.mu.Lock()
	if gen > n.written {
		n.written = gen
	}
	n.mu.Unlock()
	return nil
}
