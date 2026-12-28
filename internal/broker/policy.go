package broker

import (
	"encoding/json"
	"fmt"
	"os"
	pathpkg "path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/util"
)

// Policy ceiling (plans/orgs.md, D20). The rows and their evaluation live in
// internal/users (Store.Ceiling); this file only dispatches a grant target to
// the right capability class and phrases the refusal. It is asked at every
// evaluation chokepoint — grantedRole (covering explicit grants, interface
// bindings, and same-scope auto-grants alike) and netBinding — so a ceiling
// holds even against a hand-edited xbin.json; the approval APIs additionally
// reject up front with the blocking row named.

// ceilingBlockMsg reports why the policy ceiling blocks `from` reaching
// `target` ("" = allowed). from=="" (not a tile) is never blocked.
//
// Target classification matters: reserved CAPABILITY targets must never fall
// into the mayCall path-matcher (a path allow-list can't cover the string
// "code", so it would silently strip the capability — the 2026-07-12
// code:reader regression). xbin/xbin:* and bare `code` (whole-workspace
// source read — owner-level, see code.go) are the xbin-caps class;
// `code:<comp>` reads ONE component's source, so it is governed exactly like
// calling that component.
func (b *Broker) ceilingBlockMsg(from, target string) string {
	if b.Users == nil || from == "" {
		return ""
	}
	return b.ceilingBlockWith(b.Users.Ceiling(from), from, target)
}

// ceilingBlockWith is ceilingBlockMsg against an EXPLICIT ceiling — the
// transfer preview evaluates a tile's rows/targets under the ceiling it
// WOULD have after a move (users.CeilingFor, D39).
func (b *Broker) ceilingBlockWith(c users.Ceiling, from, target string) string {
	deny := func(kind string) string {
		if row, ok := c.DenyRow(kind); ok {
			return fmt.Sprintf("a policy row for tiles matching %q denies %s (workspace/org policy — see /docs/auth.md)", row.Tiles, kind)
		}
		return ""
	}
	// callBlock evaluates a component/res call target. Same-scope targets are
	// exempt from mayCall: a scope is one trust unit (ND5), so the allow-list
	// governs a tile's EXTERNAL reach — it must never sever an app from its
	// own resources (res:<scope>/db) or intra-app calls.
	callBlock := func(display, t string) string {
		if caller, ok := b.Reg.Component(from); ok && (b.sameScope(caller, t) || b.inOwnScope(caller, t)) {
			return ""
		}
		if row, ok := c.MayCallBlocker(t); ok {
			return fmt.Sprintf("a policy row for tiles matching %q allow-lists call targets and %q is not covered (workspace/org policy — see /docs/auth.md)", row.Tiles, display)
		}
		return ""
	}
	switch {
	case target == "xbin" || strings.HasPrefix(target, "xbin:"):
		return deny(users.PolicyDenyXbinCaps)
	case target == "code": // blanket workspace source read — owner-level capability
		return deny(users.PolicyDenyXbinCaps)
	case strings.HasPrefix(target, "code:"): // one component's source — like calling it
		return callBlock(target, strings.TrimPrefix(target, "code:"))
	case strings.HasPrefix(target, "gpu:"):
		return deny(users.PolicyDenyGPU)
	case target == NetAdminCap: // net-provider capability — a `net` deny covers it
		return deny(users.PolicyDenyNet)
	case target == ContainersCap: // container-host capability — a system cap; xbin-caps deny covers it
		return deny(users.PolicyDenyXbinCaps)
	case target == OpenLinksCap: // frontend popup capability (ND11) — xbin-caps deny covers it
		return deny(users.PolicyDenyXbinCaps)
	case target == SandboxesCap: // the tile-sandbox runtime (D120) — mandatory: unlisted, a mayCall row would strip it
		return deny(users.PolicyDenyXbinCaps)
	case strings.HasPrefix(target, "net:"): // legacy net grants (pre-bindings)
		return deny(users.PolicyDenyNet)
	default: // component paths and res:… targets
		return callBlock(target, target)
	}
}

// inOwnScope reports whether res: target t names something in caller's own
// scope, declared by the code that runs or not: a version that is about to
// start declares more (deploystart.go).
func (b *Broker) inOwnScope(caller *registry.Component, t string) bool {
	rt, ok := b.resScope(t)
	return ok && rt.Scope != "" && (rt.Scope == caller.Scope || rt.Scope == caller.Path)
}

// ceilingAllows is the boolean form used on the evaluation hot paths.
func (b *Broker) ceilingAllows(from, target string) bool {
	return b.ceilingBlockMsg(from, target) == ""
}

// canCreateAt is the shared tile-creation authority for the same five entry
// points: workspace admins; humans creating a tile they will own (personally,
// or as an org where they hold Create — resolveCreateOwner has already
// decided and authorised the owner) at a path newTilePathOK accepts; or an
// element holding the workspace-management capability (xbin:writer).
//
// Creation follows OWNERSHIP, not path patterns (D82): a non-admin may take
// any free path that isn't reserved, isn't inside someone else's scope, and
// carries no leftover state from a removed tile. The deprecated per-user
// canCreate patterns are not consulted.
//
// When a HUMAN is attributed on an element call (frame or terminal
// principal), the same path rule applies to them — the confused-deputy
// clamp: a manager-style tile can never be driven to create where its
// driver couldn't create themselves. Unattributed automation (instance
// tokens, the bootstrap owner) keeps plain capability semantics.
//
// Ahead of all of it, for every creator, admins included: no '+' in a new
// tile's name (util.PlusNameRefusal), since "<tile>+<name>" is a tile
// deployment's URL (D127j). Unlike ':' below, which binds non-admins only,
// it holds on every creation path for everyone. The same for '~'
// (util.TildeNameRefusal: "/" and "~" map to one scope data key), and for
// a path whose storage name another path owns (registry tilenames.go: a
// util.CompKey shared by grinding a path with the owner's first 24
// characters, or a removed tile's that still names its vault and build);
// the owner is named only to whoever may know of it. This only checks:
// the route claims the name right before it writes (claimTileNames).
func (b *Broker) canCreateAt(p auth.Principal, path, ownerRef string) (ok bool, msg string) {
	if why := util.PlusNameRefusal(path); why != "" {
		return false, why
	}
	// the path is checked in the form it is written in, for everyone: a
	// route that handed this check anything else is refused here
	if why := util.NewTilePathRefusal(path); why != "" {
		return false, why
	}
	if why := util.TildeNameRefusal(path); why != "" {
		return false, why
	}
	if h, other := b.Reg.NameHolder(path); other {
		taken := &registry.NameTaken{Path: path, Key: util.CompKey(path), Holder: h}
		return false, "can't create " + taken.Message(b.mayKnowOf(p, h))
	}
	if b.IsAdmin(p) {
		return true, ""
	}
	if p.Component != "" {
		// Element callers (frame/terminal/instance) need the
		// workspace-management capability regardless of owner.
		if role, ok := b.governanceRole(p, "xbin"); !ok || !roleSatisfies(role, "writer", nil) {
			return false, "creating components from a tile needs the workspace-management grant — declare {\"target\":\"xbin\",\"role\":\"writer\"} in \"uses\" and have the owner approve it"
		}
		if p.UserID == "" {
			return true, "" // unattributed automation holding the capability
		}
		if b.Users != nil {
			if u, ok := b.Users.Get(p.UserID); ok && u.IsAdmin() {
				return true, "" // an admin driving the manager tile
			}
		}
	}
	if ownerRef == "" {
		// resolveCreateOwner gives every non-admin human a user:/org: owner;
		// an empty one here means the account vanished mid-request.
		return false, "creating workspace-owned tiles is a workspace-admin action"
	}
	return b.newTilePathOK(strings.Trim(path, "/"), ownerRef, p.UserID)
}

// reservedCreateTop are first path segments a non-admin may not create
// under (D82): tiles/ is where the built-in tiles live — the shell, the
// default screen and boot backfill point at fixed paths there — and root /
// shell are the implicitly-trusted workspace chrome (isChrome).
var reservedCreateTop = map[string]string{
	"tiles": "tiles/ is reserved for built-in tiles",
	"root":  "root is the workspace chrome",
	"shell": "shell is the workspace chrome",
}

// newTilePathOK is the ownership-based path rule for a non-admin creating a
// tile owned by ownerRef at path (D82). In order:
//
//  1. reserved: a first segment in reservedCreateTop, or any segment with
//     ':' (the grant-target / identity separator — code, cap:x, user:bob);
//  2. scope: the nearest scope root at or above path must be absent ("top
//     level") or owned by ownerRef — its owner entry, or, with none, every
//     tile already in it. A new tile in a scope joins it, and same-scope
//     grants are auto-approved, so this is a trust boundary;
//  3. leftovers: state keyed by the path that would otherwise pass silently
//     to the new tile (pathLeftovers).
//
// Nesting and path syntax stay with guardNewComponentTree and
// util.ComponentPathOK.
func (b *Broker) newTilePathOK(path, ownerRef, human string) (bool, string) {
	const hint = " — pick another path, or ask a workspace admin"
	parts := strings.Split(path, "/")
	if why, ok := reservedCreateTop[parts[0]]; ok {
		return false, "can't create " + path + ": " + why + hint
	}
	for _, part := range parts {
		if strings.Contains(part, ":") {
			return false, "can't create " + path + ": ':' isn't allowed in tile names (it separates grant targets and identities)" + hint
		}
	}
	if s := b.scopeAt(path); s != "" && !b.scopeOwnedBy(s, ownerRef) {
		return false, "can't create " + path + ": it's inside scope " + s + ", which " + ownerRef + " doesn't own" + hint
	}
	if left := b.pathLeftovers(path, ownerRef, human); len(left) > 0 {
		return false, "can't create " + path + ": the path still carries state from a removed tile (" + strings.Join(left, "; ") + ") — pick another path, or ask a workspace admin to clear it first"
	}
	return true, ""
}

// pathOwnerIs reports whether the path's recorded owner is human
// themselves, or an org human administers: whose a removed tile's files and
// state at the path are, to make a tile of again (adoptRefusal,
// pathLeftovers). An org member holding Create but not the org's admin is
// not its owner here — the org's files and grants are not theirs to read
// (fix round of the 2026-11-27 sweep, F4).
func (b *Broker) pathOwnerIs(human, path string) bool {
	if b.Users == nil || human == "" {
		return false
	}
	kind, id, err := users.ParseOwner(b.Users.Owner(path))
	switch {
	case err != nil || id == "":
		return false
	case kind == users.OwnerKindUser:
		return id == human
	case kind == users.OwnerKindOrg:
		acc, _ := b.Users.Access(human)
		return acc.IsAdminOrg(id)
	}
	return false
}

// scopeAt returns the nearest scope root at or above path ("" = none).
func (b *Broker) scopeAt(p string) string {
	scopes := b.Reg.Scopes()
	for p != "." && p != "" {
		if _, ok := scopes[p]; ok {
			return p
		}
		p = pathpkg.Dir(p)
	}
	return ""
}

// scopeOwnedBy: the scope root's own owner entry decides; without one, the
// scope belongs to ownerRef only if it holds at least one tile and ownerRef
// owns every tile in it.
func (b *Broker) scopeOwnedBy(scope, ownerRef string) bool {
	if b.Users == nil {
		return false
	}
	if o := b.Users.Owner(scope); o != "" {
		return o == ownerRef
	}
	n := 0
	for _, c := range b.Reg.Components() {
		if c.Scope != scope {
			continue
		}
		if b.Users.Owner(c.Path) != ownerRef {
			return false
		}
		n++
	}
	return n > 0
}

// pathLeftovers names the state still keyed by path (or a path under it)
// that a new tile there would inherit: workspace grant rows naming it on
// either side, interface bindings / instances / ingress hosts, its vault,
// the identity store's entries (Store.PathLeftovers), its deployment state
// (a record, a checkpoint store; beyond main, vaults, registrations and data
// namespaces; D119i), a removed partitioned tile's mode record and its
// people's partition namespaces, and the tile sandboxes a manager tile there
// defined (their state included; D85's forgetting doesn't reach them).
// Nothing prunes these when a tile's directory disappears. A path whose
// owner entry is already ownerRef, and names human or an org human
// administers (pathOwnerIs), is the owner re-creating their own tile —
// nothing to take over. An org member who holds Create but isn't the org's
// admin takes nothing of the org's removed tile (fix round of the
// 2026-11-27 sweep, F4).
func (b *Broker) pathLeftovers(path, ownerRef, human string) []string {
	if b.Users != nil && b.Users.Owner(path) == ownerRef && b.pathOwnerIs(human, path) {
		return nil
	}
	under := func(p string) bool { return p == path || strings.HasPrefix(p, path+"/") }
	var out []string
	ws := b.Reg.Workspace()
	for _, g := range ws.Grants {
		if under(g.From) || under(strings.TrimPrefix(g.Target, "code:")) {
			out = append(out, "grant "+g.From+" → "+g.Target+":"+g.Role)
		}
	}
	for comp, slots := range ws.Bindings {
		for slot, bind := range slots {
			for _, r := range bind {
				prov, _, _ := strings.Cut(r.Ref, "#")
				if under(comp) || under(prov) {
					out = append(out, "binding "+comp+" "+slot+" → "+r.Ref)
				}
			}
		}
	}
	for comp := range ws.IfaceInstances {
		if under(comp) {
			out = append(out, "interface instances of "+comp)
		}
	}
	for comp := range ws.IngressHosts {
		if under(comp) {
			out = append(out, "ingress hosts of "+comp)
		}
	}
	if _, err := os.Stat(b.vaultPath(path)); err == nil {
		out = append(out, "vault secrets")
	}
	main, _ := scopeKeys(path, util.MainDeployment) // main's resource data, should the tile root a scope (review F7)
	for _, rel := range []string{main.Plain, main.Enc} {
		if ents, err := os.ReadDir(filepath.Join(b.Reg.Root, filepath.FromSlash(rel))); err == nil && len(ents) > 0 { // walk-ok: data/ is xbind's own
			out = append(out, "resource data ("+rel+")")
		}
	}
	if b.Users != nil {
		out = append(out, b.Users.PathLeftovers(path, ownerRef)...)
	}
	out = append(out, b.deploymentLeftovers(path)...)
	out = append(out, b.deploymentDataLeftovers(path, under)...)
	out = append(out, b.partitionLeftovers(path, under)...) // a partitioned tile's mode record and people's data (partitionwire.go)
	out = append(out, b.sandboxLeftovers(path)...)          // kept for an admin to delete (tilesbx_hooks.go)
	sort.Strings(out)
	return out
}

// deploymentDataLeftovers lists what deployments beyond main left at path
// and under it (08-data §9.3) (D119i): their vault files, their registration
// directories, and every data namespace beyond main whose scope is at or
// under path, orphaned or not. The record and the checkpoint store are the
// plane's (deploymentLeftovers). A workspace without deployments has none
// of these directories, so nothing is listed there.
//
// The vaults and registrations are keyed by TileKey, a hash: a tile under
// path is known by a file that names it (its record, or one of its vaults),
// and a key the file's tile doesn't hash to is skipped. Everything read
// here is under data/, which is xbind's own.
func (b *Broker) deploymentDataLeftovers(path string, under func(string) bool) []string {
	regs := filepath.Join(b.Reg.Root, "data", "deployments")
	vaults := filepath.Join(b.Reg.Root, "data", "vault", deploymentsLevel)
	tiles := map[string]string{util.TileKey(path): path} // TileKey → tile
	name := func(tk, file string) {
		var doc struct {
			Tile string `json:"tile"`
		}
		data, err := os.ReadFile(file) // walk-ok: data/ is xbind's own; no sandbox sees it
		if err == nil && json.Unmarshal(data, &doc) == nil && under(doc.Tile) && util.TileKey(doc.Tile) == tk {
			tiles[tk] = doc.Tile
		}
	}
	for _, e := range dataDir(regs) {
		if tk, ok := strings.CutSuffix(e.Name(), ".json"); ok && e.Type().IsRegular() && tiles[tk] == "" {
			name(tk, filepath.Join(regs, e.Name())) // a record
		}
	}
	vaultsOf := map[string][]string{} // TileKey → deployments with a vault file
	for _, d := range dataDir(vaults) {
		if !d.IsDir() {
			continue
		}
		for _, f := range dataDir(filepath.Join(vaults, d.Name())) {
			dep, ok := strings.CutSuffix(f.Name(), ".json")
			if !ok || !f.Type().IsRegular() || !util.DeploymentNameOK(dep) || dep == util.MainDeployment {
				continue
			}
			vaultsOf[d.Name()] = append(vaultsOf[d.Name()], dep)
			if tiles[d.Name()] == "" {
				name(d.Name(), filepath.Join(vaults, d.Name(), f.Name()))
			}
		}
	}
	var out []string
	for tk, tile := range tiles {
		for _, dep := range vaultsOf[tk] {
			out = append(out, "vault secrets of "+tile+"+"+dep)
		}
		for _, d := range dataDir(filepath.Join(regs, tk)) {
			if d.IsDir() && util.DeploymentNameOK(d.Name()) && d.Name() != util.MainDeployment &&
				len(dataDir(filepath.Join(regs, tk, d.Name()))) > 0 {
				out = append(out, "registrations of "+tile+"+"+d.Name())
			}
		}
	}
	b.eachNamespace(func(id nsID) {
		if !id.main() && under(id.scope) {
			out = append(out, fmt.Sprintf("%s's %q data", id.scope, id.dep))
		}
	})
	return out
}

// dataDir lists a directory under data/ (xbind's own; no sandbox sees it):
// none when it is missing or unreadable.
func dataDir(dir string) []os.DirEntry {
	entries, _ := os.ReadDir(dir) // walk-ok: data/ is xbind's own; no sandbox sees it
	return entries
}

// attributedCanRead is the matching source-side clamp for copy-shaped
// creation (clone, workspace-template instantiate): a human must be able to
// READ what they are copying, directly (session principal) or attributed on
// an element call — otherwise a manager-style tile would be a source-code
// exfiltration route into the caller's own namespace.
func (b *Broker) attributedCanRead(p auth.Principal, path string) bool {
	if b.IsAdmin(p) {
		return true
	}
	if p.Component == "" {
		return p.CanReadTile(path)
	}
	if p.UserID == "" { // unattributed automation with the capability grant
		return true
	}
	return b.attributedAccess(p.UserID).CanReadTile(path)
}

// attributedAccess resolves the org/team-aware access of the human riding an
// element principal (nil-safe: unknown user / no store ⇒ a nil Access, which
// answers no to everything).
func (b *Broker) attributedAccess(userID string) *users.Access {
	if b.Users == nil {
		return nil
	}
	acc, _ := b.Users.Access(userID)
	return acc
}

// guardNewComponentTree rejects creation paths that nest with existing
// components either way (the same rule clone always had): not inside one,
// and not a subtree that already contains one — e.g. a tile AT an org
// container (apps/o/sales) above existing org tiles — and paths whose scope
// data key another scope has (registry.ScopeKeyClash).
func (b *Broker) guardNewComponentTree(path string) error {
	if err := sealedNone(path, sealedNoCreate); err != nil {
		return err // every creation path passes here: create, clone, import, template, builtin (sealedguard.go)
	}
	if top, _, _ := strings.Cut(path, "/"); strings.HasPrefix(top, "xbin~") {
		// "/" and "~" map to one data key: a tile here would share the key
		// (and the readable part of the log, build and archive names) of a
		// sealed component xbin/<name>, shipped now or by a later release
		return fmt.Errorf("%s: top-level names starting with xbin~ are reserved (they would share a system component's data key) — pick another path", path)
	}
	// which tile's tree the path is in: the one answer every authorisation
	// that walks up from a path takes (registry TreeOf), past any inert
	// entry on the way — Resolve stops there, and a member created a tile
	// inside another person's through one (fourth review B2)
	t := b.Reg.TreeOf(path)
	switch {
	case t.Inert != nil && t.Inert.Path == path:
		return &treeConflict{fmt.Sprintf("%s is a directory not registered as a tile for its storage name: nothing is created there until a workspace admin settles its name (bx tile-names)", path), path}
	case t.Inert != nil:
		return &treeConflict{fmt.Sprintf("%s lies inside %s, a directory not registered as a tile for its storage name: nothing is created in it until a workspace admin settles its name (bx tile-names)", path, t.Inert.Path), t.Inert.Path}
	case t.Tile == path:
		return &treeConflict{fmt.Sprintf("%s already exists", path), path}
	case t.Tile != "":
		return &treeConflict{fmt.Sprintf("%s is inside existing component %s", path, t.Tile), t.Tile}
	}
	for _, c := range b.Reg.Components() {
		if strings.HasPrefix(c.Path, path+"/") {
			return &treeConflict{fmt.Sprintf("%s would contain existing component %s", path, c.Path), c.Path}
		}
	}
	if in := b.Reg.InertBeneath(path); len(in) > 0 {
		return &treeConflict{fmt.Sprintf("%s would contain %s, a directory not registered as a tile for its storage name", path, in[0]), in[0]}
	}
	// Resource data is keyed by util.ScopeKey ("/" → "~"): a tile here could
	// become a scope sharing another's encrypted volumes (D118).
	if other := b.Reg.ScopeKeyClash(path); other != "" {
		return &treeConflict{fmt.Sprintf("%s would share its resource data key with %s (\"/\" and \"~\" in a path map to the same key) — pick another path", path, other), other}
	}
	return nil
}

// treeConflict is guardNewComponentTree's refusal that names another
// component (other): what a caller who may not see that component is told
// instead is the caller's to decide (templateNewCheck, for a person's agent).
type treeConflict struct{ msg, other string }

func (e *treeConflict) Error() string { return e.msg }
