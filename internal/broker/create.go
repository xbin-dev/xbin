package broker

import (
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/scaffold"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/util"
)

// POST /api/xbin/create — the higher-level "create tile" API (same engine
// as `bx new`). Creating components is an editing-plane action, so callers
// are the owner/admins, a user creating a tile they will own at a path the
// ownership rule accepts (canCreateAt / newTilePathOK, D82), or elements
// holding the workspace-management
// capability: an explicit grant on the reserved target "xbin" at role writer
// (the template ships tiles/manager with that grant; revoke it and the tile
// request shows up in the grants panel like any other).
//
// An optional `owner: "org:<id>"` creates the tile OWNED BY that org
// (plans/ownership.md D24/D25): the attributed human must be a member with
// the Create knob (or an org/workspace admin). Without it, a human creator
// becomes the user-owner; admin/automation creations are workspace-owned.
//
// A path holding a '+' is refused for everyone, admins included
// (canCreateAt): "<tile>+<name>" is a tile deployment's URL (D127j).
func (b *Broker) apiCreate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		scaffold.Options
		Owner string `json:"owner"`
	}
	if err := server.DecodeJSON(r, &body); err != nil || body.Path == "" {
		server.WriteError(w, http.StatusBadRequest, "need {path, runtime?, title?, expose?, owner?}", "/docs/protocol.md")
		return
	}
	o := body.Options
	// The path in the one form every check below, the scaffold and the
	// owner entry use (util.NewTilePath).
	var normal bool
	if o.Path, normal = util.NewTilePath(o.Path); !normal || o.Path == "" {
		server.WriteError(w, http.StatusBadRequest, util.NewTilePathRefusal(body.Path), "/docs/protocol.md")
		return
	}
	// One creation at a path at a time (claimCreation): the guards below and
	// the scaffold after them see no other creator there.
	release, ok := b.claimCreation(o.Path)
	if !ok {
		server.WriteError(w, http.StatusConflict, creationBusy(o.Path))
		return
	}
	defer release()
	// No nesting either way: not inside an existing component, and not a
	// subtree that already contains one.
	if err := b.guardNewComponentTree(o.Path); err != nil {
		server.WriteError(w, http.StatusConflict, err.Error())
		return
	}
	p := auth.PrincipalOf(r)
	// Owner resolves FIRST: creating AS an org is gated by the org's Create
	// knob (checked inside resolveCreateOwner), not by personal path patterns
	// — the path no longer encodes the org (D24/D25), so canCreateAt must
	// know which authority applies.
	owner, msg := b.resolveCreateOwner(p, body.Owner)
	if msg != "" {
		server.WriteError(w, http.StatusForbidden, msg, "/docs/auth.md")
		return
	}
	if ok, msg := b.canCreateAt(p, o.Path, owner); !ok {
		server.WriteError(w, http.StatusForbidden, msg, "/docs/auth.md")
		return
	}
	// A directory already at the path becomes the tile, its files the
	// owner's to read: only an admin (or the path's own owner) makes a tile
	// of one that holds files (newtiledir.go).
	if msg := b.adoptRefusal(p, o.Path, false); msg != "" {
		server.WriteError(w, http.StatusConflict, msg, "/docs/auth.md")
		return
	}

	// what the scaffold refuses on its own, refused before the claim: a
	// refused create changes nothing (tilenames.go)
	if why := scaffoldRefusal(o); why != "" {
		server.WriteError(w, http.StatusBadRequest, why)
		return
	}
	// the directory, made by this call or recorded as it is, so a late
	// refusal takes back what the scaffold wrote (createundo.go)
	tw, err := prepareTree(b.Reg.Root, o.Path)
	if err != nil {
		server.WriteError(w, http.StatusBadRequest, "can't create "+o.Path+": "+err.Error())
		return
	}
	tc, ok := b.claimTileNames(w, r, o.Path) // before anything names it (tilenames.go)
	if !ok {
		_ = tw.undo()
		return
	}
	tc.tree = tw
	defer tc.finish()
	// scaffold makes each file beneath the workspace following no link,
	// never overwriting a name that is there
	files, err := scaffold.Create(b.Reg.Root, o)
	if err = tc.wrote(err); err != nil {
		tc.refuse(w, http.StatusBadRequest, err.Error())
		return
	}
	b.assignOwner(o.Path, owner)
	// its own git repo from the start, like an imported or instantiated tile
	// (the Code panel's history, an agent's changed-files snapshots) — until
	// now a created tile got one only at the next daemon start
	if err := gitInitComponent(b.Reg.Root, filepath.Join(b.Reg.Root, filepath.FromSlash(o.Path))); err != nil {
		slog.Warn("git init new component", "path", o.Path, "err", err)
	}
	_ = b.Reg.Rescan() // visible immediately; the watcher event follows anyway
	out := map[string]any{"path": o.Path, "files": files}
	if owner != "" {
		out["owner"] = owner
	}
	tc.answer(out) // what a removed tile left there, moved aside (tilenames.go)
	server.WriteJSON(w, http.StatusOK, out)
}

// resolveCreateOwner decides the owner ref for a new tile (D24). requested ""
// defaults to the attributed human (user-owned) — workspace-owned for
// admin/automation callers, except through a person's workspace agent,
// where it is the person's for an admin too. "org:<id>" needs the human to hold the org's
// Create knob (or be an org/workspace admin); "user:<other>" is admin-only.
//
// Under the org-only tile-creation policy (D52), or when their account's
// personal tiles are off (noPersonalTiles, D88), a non-admin human may not
// own tiles personally: "user:<self>" is refused and "" resolves to the ONE
// org where they hold Create (several → they must name it; none → refused).
// Shared by all five creation entry points, so the policy holds for clone,
// template, builtin and git imports too.
func (b *Broker) resolveCreateOwner(p auth.Principal, requested string) (ref, msg string) {
	if b.Users == nil {
		return "", ""
	}
	kind, id, err := users.ParseOwner(requested)
	if err != nil {
		return "", err.Error()
	}
	human := p.UserID // session user, or the user id attributed on a frame principal
	why := ""         // why this human may not own tiles personally ("" = they may)
	if human != "" && !b.IsAdmin(p) {
		why = b.personalRefusal(human)
	}
	if requested == "" {
		if human == "" {
			return "", "" // automation/root: workspace-owned
		}
		u, ok := b.Users.Get(human)
		if !ok || u.IsAdmin() && p.Agent == "" {
			return "", "" // admins default to workspace-owned
		}
		// (an admin's workspace agent — a delegate, p.Agent — creates for its
		// person like anyone's: the tile is theirs. A delegate call is never
		// an admin's (auth.Principal.IsAdmin), so a workspace-owned default
		// would be refused after the person approved it.)
		if why != "" {
			return b.defaultOrgOwner(u.ID, why)
		}
		return users.OwnerKindUser + ":" + u.ID, ""
	}
	if err := b.Users.ValidateNewTile(requested); err != nil {
		return "", err.Error()
	}
	if b.IsAdmin(p) && human == "" {
		return requested, ""
	}
	switch kind {
	case users.OwnerKindOrg:
		acc, _ := b.Users.Access(human)
		if !b.IsAdmin(p) && !acc.CanCreateAs(id) {
			return "", "creating tiles owned by org \"" + id + "\" needs the org's Create permission (or org admin)"
		}
		return requested, ""
	case users.OwnerKindUser:
		if why != "" {
			return "", why + " — create it with owner org:<id> where you hold Create"
		}
		if id == human || b.IsAdmin(p) {
			return requested, ""
		}
		return "", "creating tiles owned by another user is a workspace-admin action"
	}
	return requested, ""
}

// personalRefusal says why a non-admin human may not own a tile personally
// ("" = they may): the workspace org-only policy (D52) or their account's
// noPersonalTiles switch (D88). Admins are never refused. Creation and
// transfer-in ask it alike — receiving a tile is creating one (D39).
func (b *Broker) personalRefusal(uid string) string {
	if b.Users == nil || uid == "" {
		return ""
	}
	u, ok := b.Users.Get(uid)
	switch {
	case ok && u.IsAdmin():
		return ""
	case b.Users.TileCreation() == users.TileCreationOrgOnly:
		return "workspace policy: tiles must be owned by an organisation"
	case ok && u.NoPersonalTiles:
		return "personal tiles are turned off for your account (ask a workspace admin)"
	}
	return ""
}

// defaultOrgOwner picks the owner for a creation with no explicit owner by a
// human who may not own personally (why): the single org where they hold
// Create (or org admin).
func (b *Broker) defaultOrgOwner(userID, why string) (ref, msg string) {
	var can []string
	for _, m := range b.Users.UserOrgs(userID) {
		if !m.Suspended && (m.Create || m.Admin) {
			can = append(can, m.ID)
		}
	}
	switch len(can) {
	case 0:
		return "", why + ", and you hold Create in no organisation — ask an org admin to add you"
	case 1:
		return users.OwnerKindOrg + ":" + can[0], ""
	}
	return "", why + " — choose one with owner: org:<id> (you hold Create in " + strings.Join(can, ", ") + ")"
}

// assignOwner records ownership after a successful creation (all five entry
// points; plans/ownership.md). Best-effort: a failed write logs, the tile
// stays workspace-owned, and bx doctor lists it.
//
// It first drops the path's leftover cron jobs and bus subscriptions: a
// removed tile's delivery registrations, not access decisions (grants and
// bindings still refuse the path, D82), so the new tile starts with none and
// registers its own (D85). Those of its deployments beyond main go too,
// files and all (dormant.go).
//
// Then it resets the path's deployment state (D119i), whoever creates the
// tile: a deployment record and view repository a removed tile left there
// never apply to the new one, which starts in the zero state. The
// checkpoint store stays, a leftover (pathLeftovers).
//
// People's personal binds naming the path go as well (a person's consent to
// wire the removed tile, never the new one's; personalbind.go).
func (b *Broker) assignOwner(path, ref string) {
	b.forgetRemovedTile(path)
	if err := b.resetDeploymentState(path); err != nil {
		slog.Error("a removed tile's deployment record couldn't be reset for the new tile", "tile", path, "err", err)
	}
	b.setNewOwner(path, ref)
}

// forgetRemovedTile is assignOwner's first step, alone: what a removed tile
// left at path that is no access decision — its cron jobs and bus
// subscriptions, people's personal binds, its partition mail. A creation
// that makes the tile's deployment record itself (an imported tile,
// imports.go) calls it once the tile stands, and never the reset.
func (b *Broker) forgetRemovedTile(path string) {
	if n := b.cron.forget(path) + b.bus.forget(path) + b.dropDormantAt(path); n > 0 {
		slog.Info("dropped a removed tile's cron jobs and bus subscriptions", "tile", path, "count", n)
	}
	b.personalBindsTileCreated(path)
	b.mailTileCreated(path) // a removed tile's partition mail there (partitionmail_bell.go)
}

// setNewOwner is assignOwner's last step, alone: the owner entry of a new
// tile; nothing for a workspace-owned one.
func (b *Broker) setNewOwner(path, ref string) {
	if b.Users == nil || ref == "" {
		return
	}
	if err := b.Users.SetOwner(path, ref); err != nil {
		slog.Warn("assign owner", "tile", path, "owner", ref, "err", err)
	}
}

// scaffoldRefusal is what scaffold.Create would refuse in o before writing
// anything — the runtime (a removed one said so) — asked before the route
// claims the tile's names ("" none).
func scaffoldRefusal(o scaffold.Options) string {
	rt := o.Runtime
	if rt == "" {
		rt = "static"
	}
	if err := registry.ValidateRuntime(registry.Manifest{Runtime: rt}); err != nil {
		return err.Error()
	}
	switch rt {
	case "static", "go", "node", "python": // scaffold.Create's runtimes
		return ""
	}
	return fmt.Sprintf("unknown runtime %q (static|go|node|python)", rt)
}
