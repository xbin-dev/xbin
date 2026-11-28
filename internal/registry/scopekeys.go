package registry

import (
	"fmt"
	"slices"
	"sort"

	"github.com/xbin-dev/xbin/internal/util"
)

// Scope data keys (D118). A scope's resource data lives under its
// util.ScopeKey: data/resources/<key>, data/resources-enc/<key>/<name> and
// .xbin/resenc/<key>/<name>, and the gocryptfs password derives from
// "fs:<key>/<name>". The key is the path with "/" turned into "~", which is
// not injective: apps~x and apps/x share a key, and a scope at "workspace"
// shares the workspace-level resources' key. Two scopes with one key would
// share encrypted volumes, quota, removal and backups. Rekeying would move
// every workspace's data, so instead each key has one holder and a
// colliding scope is refused. It stays a scope, so its tiles keep their
// scope and trust boundary, but it declares no resources (nothing is
// provisioned, mounted, backed up or removed for it), and its tiles carry
// the reason as a manifest error.
//
// Which scope holds a key (tilenames.go keeps the claims, sticky):
//   - the workspace scope always holds "workspace";
//   - a sealed component's scope always holds its own;
//   - otherwise the scope the claims table names — even once its directory
//     is gone: its data stays on disk under the key, and a later scope
//     spelling the key must not inherit it (an admin releases the claim:
//     bx tile-names release);
//   - otherwise, a scope alone with the key takes it (and its claim);
//   - when nothing tells (a collision that predates the table, at the first
//     boot, or two scopes that appeared in the same scan), every claimant is
//     refused until one is renamed or an admin assigns the key. A scope
//     spelled with a '~' the table doesn't know never takes a key.
//
// data/scope-keys.json, where D118 recorded only contested keys, is
// imported at the first boot with a table and no longer written.

const scopeKeysFile = "scope-keys.json" // under data/; read once (tilenames.go)

// wsKey is the workspace scope's data key (util.ScopeKey("")).
var wsKey = util.ScopeKey("")

// scopeKeys is the registry's memory of who holds each data key at the
// last scan.
type scopeKeys struct {
	held map[string]string // key → the scope that held it at the last scan
}

// resolve decides the holder of every key in scopes and refuses the other
// claimants (refuseScope), staging claims of free keys in names (Rescan
// saves them before it publishes), and returns the holders, which Rescan
// publishes as held. known: whether a path is decided as the first boot
// decides (tilenames.go admit) — a '~' in it is then no refusal. Called without the registry's
// lock (the table's is never waited for under it).
func (k *scopeKeys) resolve(root string, scopes map[string]*ScopeManifest, sealed map[string]bool, names *tileNames, known func(string) bool) map[string]string {
	names.mu.Lock()
	defer names.mu.Unlock()
	if names.load(root) != nil {
		return map[string]string{} // Rescan failed before this on the same error
	}
	byKey := map[string][]string{}
	for p := range scopes {
		key := util.ScopeKey(p)
		byKey[key] = append(byKey[key], p)
	}
	held := map[string]string{}
	for key, ps := range byKey {
		sort.Strings(ps)
		holder, claimed := "", names.scopeHolder(key)
		switch {
		case key == wsKey: // the workspace scope's: every claimant refused
		case sealedHolder(ps, sealed) != "":
			// a sealed component's scope always holds its key: no directory
			// of the workspace (xbin~agent beside xbin/agent) takes it, before
			// or after (sealed.go)
			holder = sealedHolder(ps, sealed)
		case claimed != "":
			holder = claimed // sticky, whether or not its directory is still there
		default:
			var cands []string
			for _, p := range ps {
				if known(p) || !hasTilde(p) || names.comp[util.CompKey(p)] == p {
					// (a '~' path holding its own storage name — known at the
					// first boot, restored — is no new name)
					cands = append(cands, p)
				}
			}
			if len(cands) == 1 {
				holder = cands[0]
				names.scope[key] = holder
				names.gen++
			}
		}
		for _, p := range ps {
			if p == holder {
				held[key] = p
				continue
			}
			var why string
			switch {
			case key == wsKey:
				why = fmt.Sprintf("its resource data key %q is the workspace-level resources' key", key)
			case holder != "" && slices.Contains(ps, holder):
				why = fmt.Sprintf(`its resource data key %q is held by scope %s ("/" and "~" in a path map to the same key)`, key, holder)
			case holder != "":
				why = fmt.Sprintf(`its resource data key %q is held by scope %s, which is no scope now — its data stays under the key ("/" and "~" in a path map to the same key; a workspace admin can release it: bx tile-names release %s)`, key, holder, holder)
			case !known(p) && hasTilde(p) && names.comp[util.CompKey(p)] != p:
				why = fmt.Sprintf(`'~' isn't allowed in new scope paths: its resource data key %q would be another path's ("/" and "~" map to one key)`, key)
			default:
				why = fmt.Sprintf(`its resource data key %q is also claimed by %s, and neither held it before ("/" and "~" in a path map to the same key)`, key, others(ps, p))
			}
			refuseScope(scopes[p], p, why+" — its resources are not provisioned; rename the directory")
		}
	}
	return held
}

func others(ps []string, self string) string {
	var out []string
	for _, p := range ps {
		if p != self {
			out = append(out, "scope "+p)
		}
	}
	if len(out) == 1 {
		return out[0]
	}
	return fmt.Sprint(out)
}

// refuseScope drops every resource of a scope whose data key it doesn't
// hold and records why.
func refuseScope(sm *ScopeManifest, path, why string) {
	sm.Resources = nil
	sm.addErr(path, why)
}

// HoldsScopeKey reports whether scope may use its data key: the workspace
// scope always; a registered scope when it holds the key; otherwise the
// scope the claims table gives it to (a removed scope re-created at its own
// path, or restored), or — with no claim — an unregistered path no scope
// has the key of. Resource removal and restore check it before touching
// data/resources*/<key>.
func (r *Registry) HoldsScopeKey(scope string) bool {
	if scope == "" {
		return true
	}
	key := util.ScopeKey(scope)
	if key == wsKey {
		return false
	}
	claim := r.scopeClaim(key) // before the registry's lock: never the table's under it
	r.mu.RLock()
	defer r.mu.RUnlock()
	if h, ok := r.keys.held[key]; ok {
		return h == scope
	}
	if claim != "" {
		return claim == scope
	}
	for p := range r.scopes {
		if util.ScopeKey(p) == key {
			return false // a refused claimant — this one or another
		}
	}
	return true
}

// ScopeKeyClash names what a new component at path would share its data key
// with — the scope the claims table gives the key to (a removed one
// included), an existing scope, or "the workspace" — or "": path holds the
// key's claim itself, or nobody has the key. The creation paths refuse such
// a path (the tile could become a scope).
func (r *Registry) ScopeKeyClash(path string) string {
	key := util.ScopeKey(path)
	if key == wsKey {
		return "the workspace-level resources"
	}
	c := r.scopeClaim(key) // before the registry's lock: never the table's under it
	r.mu.RLock()
	defer r.mu.RUnlock()
	switch {
	case c == path:
		return ""
	case c != "":
		return "scope " + c
	}
	for p := range r.scopes {
		if p != path && util.ScopeKey(p) == key {
			return "scope " + p
		}
	}
	return ""
}

// ScopeKeyHolder is the registered scope that holds data key key at the
// last scan ("" none): the inverse of util.ScopeKey that its "~" → "/"
// reading is not ("workspace" names the workspace scope, path "", which
// this answers as "").
func (r *Registry) ScopeKeyHolder(key string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.keys.held[key]
}

// scopeClaim is the scope the claims table gives key to ("" none, or a
// table that can't be read — Rescan fails on that).
func (r *Registry) scopeClaim(key string) string {
	r.names.mu.Lock()
	defer r.names.mu.Unlock()
	if r.names.load(r.Root) != nil {
		return ""
	}
	return r.names.scopeHolder(key)
}
