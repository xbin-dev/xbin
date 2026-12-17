package broker

// tileline.go — a plan's lines that disable or delete a tile (D353;
// docs/protocol/delegation.md §Lines that disable or delete a tile; the
// kinds and their rules: internal/delegation/tileline.go):
//
//	tile.disable {tile}   POST /lifecycle {component: tile, state: "disabled"}
//	tile.delete  {tile}   POST /tiles/delete {tile, confirm}  (never wipe: no field for it)
//
// A plan's line only (never a change set's of the old kind), described as
// the person would make the act now — the route's own rule of who may
// (a tile's managers: its owner, its org's admins; a workspace admin) and
// the delete's own refusals and preview (tiledelete_preview.go, which feeds
// the shell's dialog too). Every word a person reads of the line is
// xbind's; the agent's reason is its own field, shown as the agent's.
//
// What can't be the subject of such a line is refused as a proposal (an
// error: nothing is stored): a system component, the workspace's chrome and
// essential tiles, a workspace agent. What depends on the state — no such
// tile, not the person's to manage, already switched off, holds other
// tiles, an act under way — is the line's Blocked: it can never be applied,
// and its agent reads one fixed sentence of it.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/tiledelete"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/util"
)

const (
	ChangeTileDisable = delegation.KindTileDisable
	ChangeTileDelete  = delegation.KindTileDelete
)

// dangerManagers is the route's own refusal of a person who manages
// neither the tile nor the workspace (POST /lifecycle, POST /tiles/delete).
const dangerManagers = "not yours to do: %s a tile is its managers' — its owner, its org's admins, or a workspace admin"

// dangerTile reads a danger line's tile and refuses what can never be such
// a line's subject (the proposal's error: nothing is stored).
func dangerTile(op delegation.ChangeOp) (string, error) {
	var a delegation.TileArgs
	if err := strictArgs(op.Args, &a); err != nil { // (no "wipe", no other field: a line is the tile and nothing else)
		return "", err
	}
	tile := strings.Trim(strings.TrimSpace(a.Tile), "/")
	if err := lineNames("tile", tile); err != nil {
		return "", err
	}
	verb := map[bool]string{true: "deletes", false: "disables"}[op.Kind == ChangeTileDelete]
	switch {
	case tile == "":
		return "", fmt.Errorf("%s names a tile (tile: its path)", op.Kind)
	case !util.ComponentPathOK(tile):
		return "", fmt.Errorf("%q is no tile path", tile)
	}
	if err := notOnAgent("a plan that "+verb, tile); err != nil {
		return "", err
	}
	switch {
	case util.SealedPath(tile):
		return "", fmt.Errorf("%s is a system component: a plan never %s it — an admin switches it off in the admin console", tile, verb)
	case isReservedTile(tile):
		return "", fmt.Errorf("%s is the workspace's chrome or one of its essential tiles: a plan never %s it", tile, verb)
	}
	return tile, nil
}

// dangerWho judges who would make the act: personal (the tile is theirs to
// manage — its owner, its owning org's admin), an admin's (a workspace
// admin's right), or not theirs at all (refusal).
func (b *Broker) dangerWho(p auth.Principal, tile, doing string) (admin bool, refusal string) {
	if uid := humanID(p); uid != "" && b.Users != nil {
		owner := b.Users.Owner(tile)
		if owner == users.OwnerKindUser+":"+uid {
			return false, ""
		}
		if org, ok := strings.CutPrefix(owner, users.OwnerKindOrg+":"); ok && p.Access.IsAdminOrg(org) {
			return false, ""
		}
	}
	if b.IsAdmin(p) || b.mayManageTile(p, tile) {
		return true, ""
	}
	return false, fmt.Sprintf(dangerManagers, doing)
}

// dangerStart is what both kinds share: the tile, and the line as far as
// it is blocked before anything of the tile's state is read. done: pv is
// final (blocked, or forbidden — the line and the refusal, nothing of the
// tile).
func (b *Broker) dangerStart(p auth.Principal, op delegation.ChangeOp, planned []delegation.PlannedTile, call delegation.AdminCall, doing string) (pv delegation.ChangePreview, tile string, done bool, err error) {
	if tile, err = dangerTile(op); err != nil {
		return pv, "", true, err
	}
	pv = delegation.ChangePreview{Line: delegation.TileArgsLine(op), Call: call}
	for _, t := range planned { // (the server holds every line that makes a tile apart, blocked or not: changeset_danger.go)
		if t.Path == tile || strings.HasPrefix(t.Path, tile+"/") || strings.HasPrefix(tile, t.Path+"/") {
			return pv, tile, true, fmt.Errorf("line %d of this plan creates %s: %s a tile is never in the plan that makes one there", t.N, t.Path, doing)
		}
	}
	if _, ok := b.Reg.Component(tile); !ok || !p.CanReadTile(tile) {
		// one answer for a tile that isn't there and one the person can't
		// see (the server says it in its own words: changeset_danger.go)
		pv.Blocked = "no such tile: " + tile
		return pv, tile, true, nil
	}
	pv.Tiles = []string{tile}
	admin, no := b.dangerWho(p, tile, doing)
	if no != "" {
		pv.Blocked, pv.Forbidden = no, true
		return pv, tile, true, nil
	}
	pv.Admin = admin
	return pv, tile, false, nil
}

// previewTileDisable describes tile.disable {tile}: what switching the tile
// off does — the route's (lifecycle.go) and phase 0's (D351): its backend
// and every deployment's stop, it leaves every listing, its terminals and
// agent sessions keep working, and an admin turns it back on.
func (b *Broker) previewTileDisable(p auth.Principal, op delegation.ChangeOp, planned []delegation.PlannedTile) (delegation.ChangePreview, error) {
	pv, tile, done, err := b.dangerStart(p, op, planned, delegation.AdminCall{Method: http.MethodPost, Path: "/lifecycle"}, "disabling")
	if err != nil || done {
		return pv, err
	}
	pv.Call.Body = mustJSON(map[string]string{"component": tile, "state": registry.StateDisabled})
	state := b.Reg.LifecycleState(tile)
	switch {
	case state == registry.StateDisabled || state == registry.StateHidden:
		pv.Blocked = fmt.Sprintf("%s is switched off already (%s)", tile, state)
		return pv, nil
	case registry.IsOffloaded(state):
		pv.Blocked = fmt.Sprintf("%s is %s: its data is at the archiver — restore it first", tile, state)
		return pv, nil
	}
	for _, r := range b.deletedRecordsFor(tile) {
		if r.State == tiledelete.Deleting || r.State == tiledelete.Restoring {
			pv.Blocked = fmt.Sprintf("%s: a delete or restore of it is under way (%s)", tile, r.ID)
			return pv, nil
		}
	}
	ws := b.Reg.Workspace()
	consumers := dangerConsumers(&ws, tile)
	pv.Before = mustJSON(map[string]any{"tile": tile, "lifecycle": state, "consumers": consumers})
	pv.After = mustJSON(map[string]any{"tile": tile, "lifecycle": registry.StateDisabled})
	pv.BeforeText, pv.AfterText = "on, and listed", "switched off: not listed, its backend stopped"
	pv.Effects = append(pv.Effects, b.stopsWords(tile, "now")...)
	pv.Effects = append(pv.Effects,
		"it leaves the tile listing and every screen, for everyone (a screen keeps its place)",
		"its scheduled jobs, cron, bus and public hosts pause while it is off",
		"its terminals and agent sessions keep working: that is how it is repaired",
		"nothing is deleted or unbound: a workspace admin turns it back on in the admin console (components, Enable), or bx enable "+tile)
	for _, c := range consumers {
		pv.Effects = append(pv.Effects, fmt.Sprintf("%s's %s, bound to it, gets errors while it is off", c[0], c[1]))
	}
	if b.archiverOf("*") == tile {
		pv.Warnings = append(pv.Warnings, "ARCHIVER: it is the workspace's archiver — scheduled backups fail while it is off")
	}
	if len(ws.IngressHosts[tile]) > 0 {
		pv.Warnings = append(pv.Warnings, "PUBLIC: its public hosts stop answering while it is off")
	}
	pv.UndoByHand = "turning " + tile + " back on is a workspace admin's, in the admin console (components, Enable) — or its managers' with bx enable " + tile
	return pv, nil
}

// dangerConsumers are the other tiles' slots bound to tile: [consumer, slot],
// sorted (the workspace default "*" included, as the delete's preview).
func dangerConsumers(ws *registry.WorkspaceManifest, tile string) [][2]string {
	var out [][2]string
	for comp, slots := range ws.Bindings {
		if comp == tile {
			continue
		}
		for slot, bd := range slots {
			for _, e := range bd {
				if prov, _ := splitRef(e.Ref); prov == tile {
					out = append(out, [2]string{comp, slot})
					break
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b [2]string) int { return strings.Compare(a[0]+"\x00"+a[1], b[0]+"\x00"+b[1]) })
	return out
}

// stopsWords is what stops when tile is switched off or deleted (when:
// "now"): its backend, every deployment's, people's partitions.
func (b *Broker) stopsWords(tile, when string) []string {
	out := []string{"its backend stops " + when}
	if _, names := b.deploymentsOf(tile); len(names) > 1 {
		out[0] = fmt.Sprintf("its backend stops %s, in every deployment (%s)", when, strings.Join(names, ", "))
	}
	n := 0
	_ = b.eachPartitionDir(tile, func(partitionDirOf) { n++ })
	if n > 0 {
		out = append(out, fmt.Sprintf("%s stop with it", countOf(n, "person's partition", "people's partitions")))
	}
	return out
}

func countOf(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// previewTileDelete describes tile.delete {tile} from the delete's own
// preview (deletePreview): what stops, every binding and grant unbound and
// revoked, who loses access, what goes with it, how long it is held and
// how it comes back — and its refusal, when this version can't delete it.
// It names no wipe date: that is counted from the approval (After's
// holdDays), and the line would go stale every second otherwise.
func (b *Broker) previewTileDelete(p auth.Principal, op delegation.ChangeOp, planned []delegation.PlannedTile) (delegation.ChangePreview, error) {
	pv, tile, done, err := b.dangerStart(p, op, planned, delegation.AdminCall{Method: http.MethodPost, Path: "/tiles/delete"}, "deleting")
	if err != nil || done {
		return pv, err
	}
	pv.Call.Body = mustJSON(map[string]string{"tile": tile, "confirm": tile}) // (confirm: what the person typed, at apply)
	dp := b.deletePreview(p, tile)
	if dp.Refusal != "" {
		pv.Blocked = dp.Refusal
		return pv, nil
	}
	days := int(tiledelete.Hold / (24 * time.Hour))
	state := b.Reg.LifecycleState(tile)
	pv.Before = mustJSON(map[string]any{"tile": tile, "lifecycle": state, "consumers": dp.Consumers, "own": dp.Own, "grants": dp.Grants,
		"people": dp.Names, "partitions": dp.Partitions, "deployments": dp.Deployments, "jobs": dp.Jobs, "sandboxes": dp.Sandboxes,
		"imported": dp.Imported, "backupKeys": dp.BackupKeys})
	pv.After = mustJSON(map[string]any{"tile": tile, "deleted": true, "holdDays": days})
	pv.BeforeText = "a tile, " + map[bool]string{true: "on", false: "switched off (" + state + ")"}[state == registry.StateEnabled]
	pv.AfterText = fmt.Sprintf("deleted: held %d days, then wiped", days)
	pv.Effects = append(pv.Effects, b.stopsWords(tile, "now")...)
	pv.Effects = append(pv.Effects, "its terminals and agent sessions end")
	for _, bd := range append(slices.Clone(dp.Consumers), dp.Own...) {
		fact := "unbinds " + bindingFact(bd.Binding)
		if bd.NeedsAdmin { // (nx-fix-b B1: the person may not put it back)
			fact = needsAdminFact(fact)
		}
		pv.Effects = append(pv.Effects, fact)
	}
	for _, g := range dp.Grants {
		fact := fmt.Sprintf("revokes %s's %s access to %s", g.From, g.Role, g.Target)
		if g.NeedsAdmin {
			fact = needsAdminFact(fact)
		}
		pv.Effects = append(pv.Effects, fact)
	}
	if len(dp.Names) > 0 {
		pv.Effects = append(pv.Effects, fmt.Sprintf("%s lose their access to it: %s", countOf(len(dp.Names), "person or org", "people and orgs"), namesWords(dp.Names, 12)))
	}
	if dp.Jobs > 0 {
		pv.Effects = append(pv.Effects, fmt.Sprintf("%s switched off", countOf(dp.Jobs, "scheduled agent job is", "scheduled agent jobs are")))
	}
	if dp.Sandboxes > 0 {
		pv.Effects = append(pv.Effects, fmt.Sprintf("%s go with it", countOf(dp.Sandboxes, "sandbox", "sandboxes")))
	}
	if dp.BackupKeys > 0 {
		pv.Effects = append(pv.Effects, fmt.Sprintf("its %s held with it: its archived backups become unreadable when it is wiped", countOf(dp.BackupKeys, "backup key is", "backup keys are")))
	}
	pv.Effects = append(pv.Effects,
		fmt.Sprintf("held %d days, then its data is wiped: until then a workspace admin or its managers restore it in place (the admin console's Deleted tiles, or bx tile restore)", days),
		"the path "+tile+" is free at once: a new tile there starts with nothing of this one")
	for _, k := range dp.Kept {
		pv.Effects = append(pv.Effects, "not touched: "+k)
	}
	pv.Warnings = append(pv.Warnings, dp.Warnings...)
	pv.UndoByHand = fmt.Sprintf("restoring %s is a workspace admin's or its managers', within %d days of the delete: the admin console's Deleted tiles, or bx tile restore", tile, days)
	return pv, nil
}

// bindingFact is a binding a delete unbinds, in words: "apps/z's slot x
// (bound to apps/x)", with its route when it has one.
func bindingFact(bd tiledelete.Binding) string {
	var ref registry.BindRef
	_ = json.Unmarshal(bd.Ref, &ref)
	who := bd.Consumer + "'s slot " + bd.Slot
	if bd.Consumer == "*" {
		who = "the workspace's default " + bd.Slot
	}
	route := ""
	for _, kv := range [][2]string{{"the public hostname", ref.Host}, {"every hostname matching", ref.Zone}, {"the host's port", ref.Listen}} {
		if kv[1] != "" {
			route += ", at " + kv[0] + " " + kv[1]
		}
	}
	return who + " (bound to " + bd.Provider + route + ")"
}

// namesWords lists names, the first max of them, then how many more.
func namesWords(names []string, max int) string {
	if len(names) <= max {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:max], ", ") + fmt.Sprintf(" and %d more", len(names)-max)
}

// PlanTargetOf is the tile a tile.create or tile.import line would make (""
// for another kind, or arguments that don't parse) — whether or not the
// line can be applied: a plan's lines that disable or delete a tile are
// held apart from what the same plan makes (the server's
// changeset_danger.go).
func (b *Broker) PlanTargetOf(op delegation.ChangeOp) string {
	switch op.Kind {
	case ChangeTileCreate:
		var a struct {
			Path string `json:"path"`
		}
		if json.Unmarshal(op.Args, &a) != nil {
			return ""
		}
		return strings.Trim(strings.TrimSpace(a.Path), "/")
	case ChangeTileImport:
		var a delegation.ImportArgs
		if json.Unmarshal(op.Args, &a) != nil {
			return ""
		}
		src, err := parseImportSource(strings.TrimSpace(a.Source))
		if err != nil {
			return ""
		}
		return importPath(strings.Trim(strings.TrimSpace(a.Name), "/"), src.Spec)
	}
	return ""
}

// errDangerNotPlan is a danger line proposed outside a plan.
var errDangerNotPlan = errors.New("disabling or deleting a tile is a plan's line: propose it as a plan, which its person reviews on xbin's own review")
