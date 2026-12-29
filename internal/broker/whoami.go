package broker

import (
	"errors"
	"net/http"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/nativepack"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/util"
)

// GET /whoami — who the caller is and what they may do (docs/protocol.md).

// Feature words GET /whoami always lists (docs/protocol/users.md): this
// xbind serves the context debugger's page and a session's trace routes
// (D355, docs/protocol/trace.md), and deletes tiles with their wipe and
// recovery archive (D351, D352, docs/protocol/tiles.md). The app shows its
// Diagnose context and Delete… entries only where they are listed.
const (
	TraceFeature      = "trace/1"
	TileDeleteFeature = "tile-delete/1"
	// RestartWaitsFeature: POST /term/sessions/<id>/restart takes when: "idle"
	// (docs/protocol/agents.md); an xbind before it would restart at once.
	RestartWaitsFeature = "restart-waits/1"
)

// apiWhoami reports the caller's identity + permissions (any authenticated
// principal — a tile uses it to adapt its UI to the current user).
func (b *Broker) apiWhoami(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalOf(r)
	out := map[string]any{
		"admin":    b.IsAdmin(p),
		"terminal": p.CanTerminal(),
		// This xbind serves native runtime documents (docs/elements.md
		// §Native app UI) — the xbin app's discovery switch; 0 (and
		// disabled) while an admin has turned native tile UIs off.
		"native": nativeView(b.Users),
	}
	// what this xbind does beyond the first version, for a shell or the app
	// to feature-detect: "inbox/1" and "inbox/2" while the notification inbox is up,
	// then the words it always lists (above)
	var feats []string
	if b.Features != nil {
		feats = append(feats, b.Features()...)
	}
	out["features"] = append(feats, TraceFeature, TileDeleteFeature, RestartWaitsFeature)
	if b.Users != nil { // workspace tile-creation policy (D52) — owner pickers adapt to it
		out["tileCreation"] = b.Users.TileCreation()
		// personalTiles (D88): may THIS caller (the human behind a tile call)
		// own tiles personally — org-only and the account switch folded in,
		// so pickers need not know why.
		out["personalTiles"] = b.IsAdmin(p) || b.personalRefusal(p.UserID) == ""
	}
	switch {
	case p.Preview():
		// xbind's own render of this person's view (D234): read-only, and
		// nothing more is said — no banner, and no "preview" mark a page's
		// script could draw differently for. The shell needs readOnly (it
		// saves nothing then); backends learn of the render by header.
		out["readOnly"] = true
	case p.Impersonator != "": // an admin's read-only view of this user (D64) — the shell shows a banner
		out["impersonatedBy"] = p.Impersonator
		out["readOnly"] = true
	}
	switch {
	case p.User != nil:
		out["kind"] = "user"
		out["id"] = p.User.ID
		out["name"] = p.User.Name
		out["role"] = p.User.Role
		out["tiles"] = p.User.ShownTiles() // path→level map (D16); direct entries only, as they take effect (a sealed path: read at most)
		out["canCreate"] = p.User.CanCreate
		out["termApi"] = p.CanTermAPI()
		out["termNet"] = p.CanTermNet()
		if b.Users != nil { // tiles this user OWNS (D24) — the self-service view
			if owned := b.Users.OwnedBy(users.OwnerKindUser + ":" + p.User.ID); len(owned) > 0 {
				out["owned"] = owned
			}
		}
		if orgs := b.userOrgsView(p.User); len(orgs) > 0 { // plans/orgs.md
			out["orgs"] = orgs
		}
		if b.Users != nil && !p.User.IsAdmin() { // the personal plane (D88)
			out["personal"] = b.Users.Personal(p.User.ID)
		}
	case p.Owner:
		out["kind"] = "root"
		out["id"] = "root"
		out["name"] = "root (token)"
		out["role"] = users.RoleAdmin
	case p.Component != "":
		out["kind"] = "element"
		out["id"] = p.Component
		if du := b.driverView(p); du != nil {
			out["user"] = du
		}
		if dep := b.whoamiDeployment(p); dep != "" {
			out["deployment"] = dep
		}
	}
	server.WriteJSON(w, http.StatusOK, out)
}

// whoamiDeployment is whoami's deployment for one of a tile's own
// credentials (11-contract §7.7): the deployment it is bound to, under the
// role rule — present only when that isn't the tile's primary (D127j), so a
// tile without a deployment record, and every credential of the primary
// (a terminal or agent session that follows it included), answers as
// before tile deployments. A credential still names a deployment that was
// removed; a session that follows a protected primary is bound to none.
// Cron and bus principals are xbind's, never a tile's, and get none.
func (b *Broker) whoamiDeployment(p auth.Principal) string {
	if p.Via != "frame" && p.Via != "instance" && p.Via != "terminal" {
		return ""
	}
	tile := p.Component
	if b.Reg != nil {
		if c, _, ok := b.Reg.Resolve(tile); ok { // an xbin.window sub-path binds as its tile's own
			tile = c.Path
		}
	}
	p.Component = tile
	dep, err := b.addressed(p, tile)
	switch {
	case errors.Is(err, util.ErrNoDeployment) && p.Deployment != "":
		dep = p.Deployment
	case err != nil:
		return ""
	}
	if dep == b.primaryOf(tile) {
		return ""
	}
	return dep
}

// driverView is whoami's `user` object on element principals — the human
// driving the tile (frame/terminal attribution), FILTERED by the tile's
// trust so a low-trust or compromised tile can't harvest memberships:
//
//   - every tile: {id, name} only (attribution the tile can already infer
//     from per-user prefs; the element's own privilege is unchanged);
//   - the tile's own org: plus that ONE org's membership slice (its teams,
//     org-admin flag) — org-internal tiles may adapt to "your team here";
//   - workspace-management tiles (an xbin or xbin:users capability grant,
//     where a compromise already means workspace control): plus the admin
//     flag and the full org list — this is what the manager's
//     create-in-team picker runs on. A policy row denying xbin-caps
//     downgrades the tile's view along with its capability.
func (b *Broker) driverView(p auth.Principal) map[string]any {
	if p.UserID == "" || b.Users == nil {
		return nil
	}
	u, ok := b.Users.Get(p.UserID)
	if !ok {
		return nil
	}
	du := map[string]any{"id": u.ID, "name": u.Name, "personalTiles": b.personalRefusal(u.ID) == ""}
	switch {
	case b.elementXbinCapable(p):
		du["admin"] = u.IsAdmin()
		if orgs := b.userOrgsView(u); len(orgs) > 0 {
			du["orgs"] = orgs
		}
	default:
		// An ordinary element learns the driving user's membership only for
		// the org that OWNS it (D24) — never the full membership map.
		if org, inOrg := b.Users.OwnerOrg(p.Component); inOrg {
			for _, m := range b.userOrgsView(u) {
				if m.ID == org {
					du["orgs"] = []users.OrgMembership{m}
					break
				}
			}
		}
	}
	return du
}

// elementXbinCapable reports whether an element holds any workspace-
// management capability (target "xbin" at any role, or "xbin:users") —
// grantedRole applies the policy ceiling, so an xbin-caps deny strips this
// trust tier too, and a non-primary deployment's principal never holds one
// (governanceRole, D127k).
func (b *Broker) elementXbinCapable(p auth.Principal) bool {
	if p.Component == "" {
		return false
	}
	if _, ok := b.governanceRole(p, "xbin"); ok {
		return true
	}
	_, ok := b.governanceRole(p, "xbin:users")
	return ok
}

// userOrgsView is whoami's orgs field: memberships for a regular user; for a
// workspace admin every org, presented as an admin membership (their
// effective reality — they may act in all of them, e.g. create-as-org).
func (b *Broker) userOrgsView(u *users.User) []users.OrgMembership {
	if b.Users == nil {
		return nil
	}
	if !u.IsAdmin() {
		return b.Users.UserOrgs(u.ID)
	}
	var out []users.OrgMembership
	for _, o := range b.Users.Orgs() {
		out = append(out, users.OrgMembership{
			ID: o.ID, Name: o.Name, Level: users.LevelTerminal, Create: true, Admin: true,
		})
	}
	return out
}

// nativeView is whoami's native object: {runtime: 1, packs: 1, card: 1},
// or {runtime: 0, disabled: true} while the workspace switch is off
// (users.Store). packs: this xbind serves native packs — ?native=pack,
// files by ?h=, GET /native/packs, the X-XBin-Native-Pack header (D349);
// card: runtime documents boot a tile's mobile card entry with boot()'s
// second argument (D348).
func nativeView(st *users.Store) map[string]any {
	if st != nil && st.NativeRuntimeDisabled() {
		return map[string]any{"runtime": 0, "disabled": true}
	}
	return map[string]any{"runtime": server.NativeRuntimeVersion, "packs": nativepack.Version, "card": 1}
}

// VaultLocked reports a vault that has a barrier and is sealed: resources
// that are encrypted under it — every person's partition — can't be opened
// until an admin unlocks it.
func (b *Broker) VaultLocked() bool {
	return b.barrier != nil && b.barrier.Initialized() && b.barrier.Sealed()
}
