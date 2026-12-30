package broker

// deploystart.go — a version has what its own code declares before it starts
// (D440). A save gives the registry the new scope.json and makes its
// resources, then starts the new version. Where the code is pinned the order
// is the other way round: a deploy starts the checkpoint, and only the swap
// moves the record, so while it starts every declaration read by deployment
// is the running version's. Three things ask the starting version's code
// instead:
//   - PrepareStart makes what it declares, in its deployment's data
//     namespace, and says why it can't start where that isn't possible (a
//     sealed vault);
//   - its env and its binds (envTarget) are its own view's;
//   - its backend's own calls (kv, blob, bus, cron) are answered by
//     Principal.CodeRoot, the tree its token was registered with.
//
// Everybody else, the running version among them, is answered as before, and
// a start that fails leaves nothing but empty resources nobody declares: what
// it registered on them is forgotten (startregs.go), and a version that would
// take a volume from the running one isn't started (takesVolume). The
// rules are a save's: the names registry.ReadCheckpoint allows, the scope's
// data key, only the tile's own scope, and only with the resource in `uses`.
// Another scope's resource, or the workspace's, still waits for its grant.

import (
	"cmp"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/util"
)

// PrepareStart is the runner's Prepare hook: it makes ready the resources
// that checkpoint view v of deployment dep declares and uses, or answers why v
// can't start. For a view of the work tree the save did that. ended is told
// how the start ended (startregs.go).
func (b *Broker) PrepareStart(v *registry.Component, dep string) (ended func(runs bool), err error) {
	nothing := func(bool) {}
	if v.CodeRoot == "" {
		return nothing, nil
	}
	dep = cmp.Or(dep, util.MainDeployment)
	if v.Scope != "" && v.Scope == v.Path {
		set, err := b.declaredTo(v.Path, v.CodeRoot, v.Scope, dep)
		if err != nil {
			slog.Warn("resources: not provisioned", "tile", v.Path, "deployment", dep, "err", err)
		}
		if why := b.takesVolume(v.Scope, dep, set); why != "" { // before anything mounts
			return nothing, fmt.Errorf("component %s %s", v.Path, why)
		}
		if dep == util.MainDeployment { // beyond main a volume is made by its first use, below
			b.provisionMain(v.Scope, set)
			for name, res := range set {
				if fileBackedType(res.Type) && b.encryptionReady() {
					b.mountMain(resTarget{Scope: v.Scope, Name: name}, res.Type)
				}
			}
		}
	}
	if why := b.holdReasonOf(v, dep, "", nil); why != "" {
		return nothing, fmt.Errorf("component %s %s", v.Path, why)
	}
	return b.starting.begin(v.Path, dep, v.CodeRoot), nil
}

// takesVolume is why a version that declares next in scope can't be made
// ready beside the code deployment dep runs ("" when it can): a volume
// changes its type in a way that takes it from that code for good, whether
// the start succeeds or not.
//   - A blob that becomes a directory: the blob API serves no volume a
//     backend has had (volumetype.go). One it no longer serves is lost
//     already, and may.
//   - A filesystem that becomes anything else, or the reverse, in a scope
//     that hosts containers: it is mounted in the other mode, and the view
//     the running code has bound is taken down for that.
func (b *Broker) takesVolume(scope, dep string, next map[string]registry.Resource) string {
	runs, _ := b.declaredIn(scope, dep)
	for _, name := range slices.Sorted(maps.Keys(next)) {
		was, now := runs[name].Type, next[name].Type
		if was == now || !fileBackedType(was) || !fileBackedType(now) {
			continue
		}
		rt := resTarget{Scope: scope, Name: name}
		k, err := b.resKeys(rt, dep)
		if err != nil {
			continue // a refused name: never mounted
		}
		why := ""
		switch {
		case was == "blob" && !backendBound(b.volumeType(k)):
			why = "the blob API serves no volume a backend has had"
		case b.resSingleTenant(scope, was) != b.resSingleTenant(scope, now):
			why = "a tile that runs containers has its filesystems mounted in a way of their own"
		default:
			continue
		}
		return fmt.Sprintf("can't start this checkpoint: it declares %s as %s, the code that runs has it as %s and would lose it, because %s. Declare it under a new name", rt, now, was, why)
	}
	return ""
}

// provisionMain makes what isn't a volume of scope's resources in main's
// namespace, and names the ones xbind can't make.
func (b *Broker) provisionMain(scope string, resources map[string]registry.Resource) {
	sk, _ := scopeKeys(scope, util.MainDeployment) // main's keys: never an error
	dir := filepath.Join(b.Reg.Root, filepath.FromSlash(sk.Plain))
	for name, res := range resources {
		if _, err := b.resKeys(resTarget{Scope: scope, Name: name}, util.MainDeployment); err != nil {
			slog.Warn("provision: not provisioned", "err", err) // a refused name (NP-08-11)
			continue
		}
		switch res.Type {
		case "cron":
			if err := os.MkdirAll(dir, 0o755); err != nil {
				slog.Warn("provision", "err", err)
			}
		case "filesystem", "sqlite", "blob":
			// Always encrypted: a per-resource gocryptfs mount, stood up by
			// mountMain when the vault is unsealed. No plaintext dir is ever
			// created.
		case "kv", "bus":
			// kv lives in the shared bbolt db (values encrypted per bucket);
			// bus is in-memory.
		default:
			slog.Warn("unknown resource type", "scope", scope, "name", name, "type", res.Type)
		}
		if b.uids != nil && scope != "" {
			b.uids.chownScopeData(dir, scope)
		}
	}
}

// mountMain mounts the decrypted view of rt's volume in main's namespace, a
// resource declared as rtype. The vault is unsealed.
func (b *Broker) mountMain(rt resTarget, rtype string) {
	k, err := b.resKeys(rt, util.MainDeployment)
	if err != nil {
		slog.Error("resource encryption: not mounted", "err", err) // a refused name (NP-08-11)
		return
	}
	if _, err := b.mountVolume(k, rt.Scope, rtype); err != nil {
		slog.Error("resource encryption: mount failed", "res", k.FSLabel, "err", err)
	}
}

// declaredTo is what scope declares in deployment dep to the version of tile
// at codeRoot: that version's own scope.json where the tile roots the scope,
// declaredIn's answer for everything else, and for a version whose code
// can't be read any more.
func (b *Broker) declaredTo(tile, codeRoot, scope, dep string) (map[string]registry.Resource, error) {
	if codeRoot == "" || scope == "" || tile != scope {
		return b.declaredIn(scope, dep)
	}
	sm, _ := b.Reg.Scope(scope)
	set, err := b.declaredAs(scope, sm, dep, codeRoot)
	if set == nil && err != nil {
		return b.declaredIn(scope, dep)
	}
	return set, err
}

// ownScope reports whether scope is the one the version of tile at codeRoot
// keeps its data in: the tile's, or its own directory, which is a scope
// already while the first version with a scope.json starts
// (registry.NextScopes).
func (b *Broker) ownScope(tile, codeRoot, scope string) bool {
	c, ok := b.Reg.Component(tile)
	return ok && scope != "" && (scope == c.Scope || codeRoot != "" && scope == tile)
}

// ownUse is the role a use declaration alone gives tile on rt, a resource of
// its own scope: the same-scope auto-grant (ND5) where grantedRole gives
// none, because the primary's code doesn't declare rt or the work tree
// doesn't name it. The uses are the tile's and those of the version at
// codeRoot. No policy ceiling is asked: none severs a tile from its own scope
// (ceilingBlockWith). Ask grantedRole first: a grant somebody made by hand
// decides.
func (b *Broker) ownUse(tile, codeRoot string, rt resTarget) (string, bool) {
	c, ok := b.Reg.Component(tile)
	if !ok || !b.ownScope(tile, codeRoot, rt.Scope) {
		return "", false
	}
	uses := [][]registry.Use{c.Manifest.Uses, c.CodeUses}
	if codeRoot != "" {
		if f, err := checkpointDeclared(codeRoot); err == nil {
			uses = append(uses, f.uses)
		}
	}
	return usedRole(rt.String(), uses...)
}

// usedBy is what deployment dep of c uses: the tile's uses, and those of the
// checkpoint dep runs, which a save doesn't take from it. A view's are its
// own already.
func (b *Broker) usedBy(c *registry.Component, dep string) []registry.Use {
	uses := c.Manifest.Uses
	if c.CodeRoot != "" {
		return uses
	}
	code := c.CodeUses
	if !b.isPrimary(c.Path, dep) {
		code = nil
		if root := b.regCode(auth.Principal{}, c.Path, dep); root != "" {
			if f, err := checkpointDeclared(root); err == nil {
				code = f.uses
			}
		}
	}
	for _, u := range code {
		if !slices.ContainsFunc(uses, func(w registry.Use) bool { return w.Target == u.Target }) {
			uses = append(slices.Clip(uses), u)
		}
	}
	return uses
}

// usedRole is the highest role lists declare on target.
func usedRole(target string, lists ...[]registry.Use) (role string, ok bool) {
	for _, uses := range lists {
		for _, u := range uses {
			if u.Target == target && (!ok || roleSatisfies(u.Role, role, nil)) {
				role, ok = u.Role, true
			}
		}
	}
	return role, ok
}

// versionRole is the role the version of tile at codeRoot holds on rt.
func (b *Broker) versionRole(tile, codeRoot string, rt resTarget) (string, bool) {
	if role, ok := b.grantedRole(tile, rt.String()); ok {
		return role, true
	}
	return b.ownUse(tile, codeRoot, rt)
}

// ---- registering on a resource (cron jobs, bus subscriptions) ----

// regCode is the code that decides what deployment dep of tile may register
// on: the calling backend's own while it starts, else the checkpoint a
// deployment beside the primary runs; "" is the registry's.
func (b *Broker) regCode(p auth.Principal, tile, dep string) string {
	if b.starting.is(p, tile, dep) {
		return p.CodeRoot
	}
	c, ok := b.Reg.Component(tile)
	if !ok || b.DeploymentCodeRoot == nil || b.isPrimary(tile, dep) || !b.hasDeployment(tile, dep) {
		return ""
	}
	if root, pinned, err := b.DeploymentCodeRoot(c, dep); err == nil && pinned {
		return root
	}
	return ""
}

// regRes is parseRes for a registration by p for deployment dep of tile: a
// resource of the tile's own scope as dep's code declares it, any other, and
// one that code doesn't declare, as the registry does.
func (b *Broker) regRes(p auth.Principal, tile, dep, target string) (resTarget, *registry.Resource, bool) {
	rt, ok := b.resScope(target)
	if code := b.regCode(p, tile, dep); ok && b.ownScope(tile, code, rt.Scope) {
		set, _ := b.declaredTo(tile, code, rt.Scope, dep)
		if res, ok := set[rt.Name]; ok {
			return rt, &res, true
		}
	}
	return b.parseRes(target)
}

// regAllowed is err, the registry's answer to a registration on rt that dep
// of tile makes, unless dep's own code gives it the role: rt is a resource of
// its scope the registry can't answer for.
func (b *Broker) regAllowed(p auth.Principal, tile, dep string, rt resTarget, want string, err error) error {
	code := b.regCode(p, tile, dep)
	if err == nil || !b.ownScope(tile, code, rt.Scope) {
		return err
	}
	if _, res, ok := b.parseRes(rt.String()); ok && res != nil && code == "" {
		return err // it can: its word stands
	}
	if role, ok := b.versionRole(tile, code, rt); ok && roleSatisfies(role, want, nil) {
		return nil
	}
	return err
}
