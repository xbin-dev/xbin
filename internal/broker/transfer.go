package broker

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/users"
)

// Ownership transfer (plans/transfer.md, D39): create-bound authorization,
// an impact preview before every confirm, and active re-evaluation after —
// a transfer changes which ceilings/allowances govern the tile, so
// enforcement must bite NOW, not at the next restart.

// transferAllowed is the §1 authorization: a GIVE right on the current
// owner side AND a RECEIVE right on the target side. "" = allowed;
// otherwise the refusal names the missing right.
func (b *Broker) transferAllowed(p auth.Principal, st *users.Store, tile, to string) string {
	if b.canManageUsers(p) {
		return ""
	}
	uid := humanID(p)
	if uid == "" {
		return "transfers are made by signed-in humans (or a workspace admin)"
	}
	// GIVE: the tile's user-owner, or an org admin of its owning org.
	owner := st.Owner(tile)
	give := owner == users.OwnerKindUser+":"+uid
	if !give {
		if org, isOrg := strings.CutPrefix(owner, users.OwnerKindOrg+":"); isOrg && p.Access.IsAdminOrg(org) {
			give = true
		}
	}
	if !give {
		return "giving a tile away needs its user-owner, an admin of its owning org, or a workspace admin"
	}
	// RECEIVE (D39): the bound for "may I transfer INTO X" is "may I create
	// in X".
	toKind, toID, err := users.ParseOwner(to)
	if err != nil {
		return err.Error()
	}
	switch toKind {
	case users.OwnerKindOrg:
		if !p.Access.CanCreateAs(toID) {
			return "receiving a tile in org \"" + toID + "\" needs its Create permission — the transfer-in bound is the create bound (D39)"
		}
	case users.OwnerKindUser:
		if toID != uid {
			return "transferring a tile to another user is a workspace-admin act"
		}
		if why := b.personalRefusal(uid); why != "" { // D88: receiving is creating (D39)
			return why + " — you can't receive a tile personally"
		}
	default: // "" — workspace-owned
		return "transferring a tile to workspace-owned is a workspace-admin act"
	}
	return ""
}

// deadItem / deadGrant are the preview's impact rows (spec §2 shape).
type deadItem struct {
	Slot   string `json:"slot"`
	Reason string `json:"reason"`
}
type deadGrant struct {
	Target string `json:"target"`
	Role   string `json:"role"`
	Reason string `json:"reason"`
}

type transferReport struct {
	Tile        string            `json:"tile"`
	From        string            `json:"from"`
	To          string            `json:"to"`
	Allowed     bool              `json:"allowed"`
	Error       string            `json:"error,omitempty"`
	CallerLevel map[string]string `json:"callerLevel,omitempty"` // {before, after}
	DeadBind    []deadItem        `json:"deadBindings"`
	DeadGrants  []deadGrant       `json:"deadGrants"`
	Plane       []string          `json:"planeChanges"`
	Unbound     []string          `json:"unbound,omitempty"` // POST only
}

// transferPreview computes the §2 report for moving tile → to. Pure.
func (b *Broker) transferPreview(p auth.Principal, st *users.Store, tile, to string) transferReport {
	rep := transferReport{
		Tile: tile, From: st.Owner(tile), To: to,
		DeadBind: []deadItem{}, DeadGrants: []deadGrant{}, Plane: []string{},
	}
	if msg := b.transferAllowed(p, st, tile, to); msg != "" {
		rep.Error = msg
	} else {
		rep.Allowed = true
	}
	// The caller's own level, before and after (D31 resolution). Admins are
	// terminal everywhere; elements carry no level.
	switch {
	case p.Access != nil:
		rep.CallerLevel = map[string]string{
			"before": p.Access.TileLevel(tile),
			"after":  p.Access.WithOwner(tile, to).TileLevel(tile),
		}
	case b.IsAdmin(p):
		rep.CallerLevel = map[string]string{"before": users.LevelTerminal, "after": users.LevelTerminal}
	}
	newCeiling := st.CeilingFor(tile, to)
	// Bindings: a slot is DEAD when the new ceiling denies its whole class
	// (net/ingress) or every provider ref is mayCall-blocked. Partial slots
	// survive.
	c, haveComp := b.Reg.Component(tile)
	if haveComp {
		for slot, binding := range b.Reg.Workspace().Bindings[tile] {
			if len(binding) == 0 {
				continue
			}
			reason := b.personalDeadReason(c, slot, binding, to)
			if reason == "" {
				reason = b.deadSlotReason(c, slot, binding, newCeiling)
			}
			if reason != "" {
				rep.DeadBind = append(rep.DeadBind, deadItem{Slot: slot, Reason: reason})
			}
		}
	}
	// Grants FROM the tile that stop resolving under the new ceiling.
	for _, g := range b.Reg.Workspace().Grants {
		if g.From != tile {
			continue
		}
		if msg := b.ceilingBlockWith(newCeiling, tile, g.Target); msg != "" {
			rep.DeadGrants = append(rep.DeadGrants, deadGrant{Target: g.Target, Role: g.Role, Reason: msg})
		}
	}
	// Plane notes (informational).
	if org, isOrg := strings.CutPrefix(to, users.OwnerKindOrg+":"); isOrg {
		rep.Plane = append(rep.Plane,
			"org:"+org+" admins gain full control of this tile (terminal, lifecycle, sharing)")
		intra := false
		for _, g := range b.Reg.Workspace().Grants {
			if g.From == tile && b.targetOwnerOrg(g.Target) == org {
				intra = true
			}
		}
		if intra {
			rep.Plane = append(rep.Plane, "grants from this tile become intra-org for org:"+org)
		}
	}
	return rep
}

// deadSlotReason: why this bound slot cannot exist at all under c's new
// ceiling ("" = it survives, possibly partially).
func (b *Broker) deadSlotReason(c *registry.Component, slot string, binding registry.Binding, ceil users.Ceiling) string {
	if _, isExpose := c.Manifest.Exposes[slot]; isExpose {
		if row, ok := ceil.DenyRow(users.PolicyDenyIngress); ok {
			return "a policy row for tiles matching \"" + row.Tiles + "\" denies ingress under the new owner"
		}
		return ""
	}
	iface, isIface := c.Manifest.Interfaces[slot]
	if !isIface {
		return ""
	}
	if netKind(iface.Kind) || iface.Kind == "lan-ingress" {
		if row, ok := ceil.DenyRow(users.PolicyDenyNet); ok {
			return "a policy row for tiles matching \"" + row.Tiles + "\" denies net under the new owner"
		}
		if netKind(iface.Kind) {
			// Organisation network sets (D54): org egress means nothing away
			// from an org with sets; an explicit ref must be inside the new
			// org's sets.
			ref := binding.First()
			switch {
			case ref == NetRefOrg && (ceil.OwnerOrg() == "" || !ceil.HasNetSets()):
				return "org egress has no meaning under the new owner (no network sets) — rebind after the transfer"
			case ref == NetRefOrg, ref == NetRefNone:
				return ""
			case ceil.OwnerOrg() != "" && ceil.HasNetSets():
				if reason := b.netUncovered(c.Path, slot, binding, ceil); reason != "" {
					return reason + " under the new owner"
				}
			}
		}
		return ""
	}
	// http/stream: every provider ref must be mayCall-blocked for the slot to die.
	reason := ""
	for _, ref := range binding {
		prov := providerPath(ref.Ref)
		if b.sameScope(c, prov) {
			return "" // same-scope refs are ceiling-exempt (ND5)
		}
		if row, ok := ceil.MayCallBlocker(prov); ok {
			reason = "a policy row for tiles matching \"" + row.Tiles + "\" allow-lists call targets and \"" + prov + "\" is not covered under the new owner"
			continue
		}
		return "" // at least one ref survives → partial slot stays
	}
	return reason
}

// GET /owner/preview?tile=&to= — the report both confirm dialogs render.
// Never mutates. Readable by whoever can read the tile.
func (b *Broker) apiOwnerPreview(w http.ResponseWriter, r *http.Request) {
	st := b.usersStore(w)
	if st == nil {
		return
	}
	tile := strings.Trim(r.URL.Query().Get("tile"), "/")
	to := r.URL.Query().Get("to")
	p := auth.PrincipalOf(r)
	if sealedRefused(w, sealedNone(tile, sealedNoOwner)) {
		return
	}
	if tile == "" || !p.CanReadTile(tile) {
		server.WriteError(w, http.StatusForbidden, "no access to this tile")
		return
	}
	if _, ok := b.Reg.Component(tile); !ok {
		server.WriteError(w, http.StatusNotFound, "no such component")
		return
	}
	if _, _, err := users.ParseOwner(to); err != nil {
		server.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := st.ValidateNewTile(to); err != nil {
		server.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	server.WriteJSON(w, http.StatusOK, b.transferPreview(p, st, tile, to))
}

// ownerMoves makes each transfer's move one step: its deployment record
// rewrite and its owner store write never interleave with another's.
var ownerMoves sync.Mutex

// moveOwner is the transfer's move: tile's owner becomes to, and its
// deployment record's owner ref follows in the same step (D119i), so a pinned
// primary stays pinned across the restart executeTransferEffects makes.
// The record is rewritten before st.SetOwner: the deployments index compares
// a record's owner ref with the owner store on every lookup and accepts the
// former owner only until the store moves, so a record rewritten after it
// would already read as inert, and the tile would restart onto its work
// tree. A record that can't be rewritten stops the transfer before anything
// moves; when SetOwner fails, the record follows whatever the store then
// says. A tile without a record: SetOwner alone, as before tile deployments.
// On an error, the status is the one to answer with.
//
// adopt is a workspace admin's transfer (adopts): it also takes back an
// imported tile's record that was made for another owner and so holds the
// tile (D288) — the record is bound to the owner the tile has, then moves
// with it. The target is checked first, so a transfer the store would refuse
// adopts nothing.
func (b *Broker) moveOwner(st *users.Store, tile, to string, adopt bool) (int, error) {
	kind, id, err := users.ParseOwner(to)
	if err != nil {
		return http.StatusBadRequest, err
	}
	ref := "" // the owner ref as SetOwner stores it, its id normalized
	if kind != "" {
		ref = kind + ":" + id
	}
	ownerMoves.Lock()
	defer ownerMoves.Unlock()
	if adopt {
		if err := st.ValidateNewTile(to); err != nil {
			return http.StatusBadRequest, err
		}
		if _, err := b.adoptDeploymentRecord(tile); err != nil {
			return http.StatusInternalServerError, fmt.Errorf("the tile's deployment record can't be taken back, so nothing moved: %w", err)
		}
	}
	if err := b.rewriteDeploymentOwner(tile, ref); err != nil {
		return http.StatusInternalServerError, fmt.Errorf("the tile's deployment record can't follow the transfer, so nothing moved: %w", err)
	}
	if err := st.SetOwner(tile, to); err != nil {
		if now := st.Owner(tile); now != ref {
			if rerr := b.rewriteDeploymentOwner(tile, now); rerr != nil {
				slog.Error("owner transfer failed, and the deployment record couldn't follow the owner back",
					"tile", tile, "owner", now, "err", rerr)
			}
		}
		return http.StatusBadRequest, err
	}
	return 0, nil
}

// adopts reports whether p's transfer may take back a deployment record made
// for another owner (moveOwner): a workspace admin in their own session, or
// driving the admin tile's frame under their own login (AdminFrameDriver) —
// never a tile's credential, whatever grants the tile holds, and never the
// tile's own owner, for whom a record another owner left at the path is
// someone else's (D119i).
func (b *Broker) adopts(p auth.Principal) bool {
	if p.Component == "" {
		return b.IsAdmin(p)
	}
	driver, ok := b.AdminFrameDriver(p)
	return ok && b.IsAdmin(driver)
}

// deleteAccount is DELETE /users/{id}'s store step: the account goes, and
// each tile it owned becomes the workspace's with its deployment record
// following in the same step, as a transfer's does (moveOwner) — rewritten
// before the owner store moves. Without it the records would read as made
// for another owner: a pinned primary would fall back to its work tree, and
// an imported tile would be held. A record that can't be rewritten stops the
// deletion before anything moves; when the store fails, each record follows
// whatever the store then says.
func (b *Broker) deleteAccount(st *users.Store, id string) (orphaned []string, err error) {
	ownerMoves.Lock()
	defer ownerMoves.Unlock()
	var owned []string
	if _, uid, perr := users.ParseOwner(users.OwnerKindUser + ":" + id); perr == nil && uid != "" {
		owned = st.OwnedBy(users.OwnerKindUser + ":" + uid)
	}
	follow := func(tiles []string) {
		for _, tile := range tiles {
			if rerr := b.rewriteDeploymentOwner(tile, st.Owner(tile)); rerr != nil {
				slog.Error("deleting an account failed, and a deployment record couldn't follow its tile's owner back",
					"tile", tile, "owner", st.Owner(tile), "err", rerr)
			}
		}
	}
	for i, tile := range owned {
		if err := b.rewriteDeploymentOwner(tile, ""); err != nil {
			follow(owned[:i])
			return nil, fmt.Errorf("the deployment record of %s can't follow its tile to the workspace, so nothing was deleted: %w", tile, err)
		}
	}
	orphaned, err = st.Delete(id)
	if err != nil {
		follow(owned)
		return orphaned, err
	}
	b.forgetSessionRules(users.NormalizeID(id), "") // its own session limits go with it (D320)
	return orphaned, nil
}

// executeTransferEffects runs the §3 side effects after a successful
// SetOwner: unbind hard-dead slots, restart what re-materializes at spawn,
// publish events. Returns the unbound slot names.
//
// The tile's deployments moved with it (05-model §11) (D119i): moveOwner
// rewrote its record's owner ref before the owner store moved, so each keeps
// its code, its settings and its edge policy, and the restart below — the
// runner's ChangedTile behind OnGrantChange — reaches every deployment with
// a running, building or failed generation, each onto the code its record
// names, under the new owner's ceilings. A deployment without one starts on
// its next request, under them too.
func (b *Broker) executeTransferEffects(tile string, rep transferReport) []string {
	unbound := []string{}
	if len(rep.DeadBind) > 0 {
		// Old net providers come from the STORED refs — netBinding already
		// applies the NEW owner's ceiling here (that's why the slot is dead),
		// so resolving through it would return "".
		providers := map[string]bool{}
		for _, d := range rep.DeadBind {
			for _, ref := range b.Reg.Workspace().Bindings[tile][d.Slot] {
				prov := providerPath(ref.Ref)
				if p, ok := b.Reg.Component(prov); ok && providesNet(p) {
					providers[prov] = true
				}
			}
		}
		_ = b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
			unbound = unbound[:0]
			for _, d := range rep.DeadBind {
				if slots := ws.Bindings[tile]; slots != nil {
					if _, ok := slots[d.Slot]; ok {
						delete(slots, d.Slot)
						unbound = append(unbound, d.Slot)
					}
					if len(slots) == 0 {
						delete(ws.Bindings, tile)
					}
				}
			}
		})
		if b.OnGrantChange != nil {
			for prov := range providers {
				b.OnGrantChange(prov) // its client roster changed
			}
		}
	}
	// The tile's spawn-materialized access (egress, res env, GPU) follows the
	// new owner's ceiling — restart it regardless of unbinds: every running
	// deployment, the primary and the rest alike, since authority is the
	// tile's — and so do its sandboxes' network classes (re-resolved by the
	// runtime).
	if b.OnGrantChange != nil {
		b.OnGrantChange(tile)
	}
	if b.hasSandboxNet(tile) {
		b.sandboxNetChanged(tile)
	}
	b.personalBindsProviderMoved(tile) // its former owner's personal binds to it go (personalbind.go)
	b.Hub.Publish(events.Event{Type: "grants", Component: tile})
	b.usersEvent()
	return unbound
}
