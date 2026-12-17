package broker

// tiledelete_preview.go — what deleting a tile would do, or why it can't
// (D351): GET /tiles/delete-preview. Pure and cheap — the manifest, the
// people store, the records and what is listed of a few of xbind's own
// directories; no walk of anything, no size measured on the request. The
// same function feeds the shell's dialog, bx tile delete --dry-run and the
// workspace agent's line (later phases).

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/tiledelete"
)

// DeletePreview is what a delete of a tile does.
type DeletePreview struct {
	Tile string `json:"tile"`
	// Refusal: why this version can't delete it (nothing else is said).
	Refusal string `json:"refusal,omitempty"`
	// Consumers: every binding to it, its own bindings, and the grants on
	// either side — all unbound and revoked, recorded, offered back on a
	// restore.
	// Each entry says whether putting it back after a restore would need
	// a workspace admin, for the person previewing (needsAdmin, why;
	// tiledelete_offer.go) — and a NEEDS AN ADMIN warning names them.
	Consumers []PreviewBinding `json:"consumers"`
	Own       []PreviewBinding `json:"own"`
	Grants    []PreviewGrant   `json:"grants"`
	// People with an entry for it (user ids; orgs as org:<id>).
	People int      `json:"people"`
	Names  []string `json:"names,omitempty"` // for its managers and admins
	// Partitions: how many people's partitions it holds.
	Partitions  int      `json:"partitions"`
	Deployments []string `json:"deployments,omitempty"`
	Jobs        int      `json:"jobs"`
	Sandboxes   int      `json:"sandboxes"`
	Imported    bool     `json:"imported,omitempty"`
	BackupKeys  int      `json:"backupKeys"`
	// Stores: how many of its stores are on disk now (each moved).
	Stores   int       `json:"stores"`
	WipesAt  time.Time `json:"wipesAt"`
	Warnings []string  `json:"warnings"`
	Kept     []string  `json:"kept"`
}

// deletePreview is the one preview, for p (who would put back what it
// unbinds after a restore).
func (b *Broker) deletePreview(p auth.Principal, tile string) DeletePreview {
	pv := DeletePreview{Tile: tile, Consumers: []PreviewBinding{}, Own: []PreviewBinding{}, Grants: []PreviewGrant{},
		Warnings: []string{}, Kept: slices.Clone(deleteKeptAlways), WipesAt: time.Now().UTC().Add(tiledelete.Hold)}
	if err := b.deleteRefusalOf(tile); err != nil {
		pv.Refusal = err.Error()
		return pv
	}
	t, err := b.deleteTarget(tile)
	if err != nil {
		pv.Refusal = err.Error()
		return pv
	}
	if err := b.deviceRefusal(t); err != nil {
		pv.Refusal = err.Error()
	}
	ws := b.Reg.Workspace()
	rows := wsRowsOf(&ws, tile, t.RootsScope)
	for _, bd := range rows.Bindings {
		if !bd.Mine && bd.Consumer == "*" && bd.Slot == "@archive" {
			pv.Warnings = append(pv.Warnings, "ARCHIVER: it is the workspace's archiver — every scheduled backup stops")
		}
	}
	var needs string
	pv.Consumers, pv.Own, pv.Grants, needs = b.previewNeeds(p, rows.Bindings, rows.Grants)
	if needs != "" {
		pv.Warnings = append(pv.Warnings, needs)
	}
	if len(rows.Hosts) > 0 || slices.ContainsFunc(pv.Own, func(bd PreviewBinding) bool {
		return strings.Contains(string(bd.Ref), `"host"`) || strings.Contains(string(bd.Ref), `"zone"`)
	}) {
		pv.Warnings = append(pv.Warnings, "PUBLIC: its public hosts go offline")
	}
	if b.Users != nil {
		e := b.Users.TileEntriesOf(tile)
		for id := range e.Users {
			pv.Names = append(pv.Names, id)
		}
		for id := range e.Orgs {
			pv.Names = append(pv.Names, "org:"+id)
		}
		slices.Sort(pv.Names)
		pv.People = len(pv.Names)
	}
	_ = b.eachPartitionDir(tile, func(partitionDirOf) { pv.Partitions++ })
	if pv.Partitions > 0 {
		pv.Warnings = append(pv.Warnings, "PEOPLE'S DATA: it holds people's partitions, which go with it")
	}
	if _, names := b.deploymentsOf(tile); len(names) > 1 {
		pv.Deployments = names
	}
	if h := b.tdelHooks(); h.JobsOf != nil {
		pv.Jobs = len(h.JobsOf(tile))
	}
	if h := b.tileSandboxes(); h != nil {
		pv.Sandboxes, _ = h.Leftovers(tile)
	}
	if pv.Imported = len(b.existing("data/imports/"+t.TK+".json", ".xbin/imports/"+t.TK+".git")) > 0; pv.Imported {
		pv.Warnings = append(pv.Warnings, "IMPORTED: it follows a repository; its import goes with it")
	}
	if keys, err := b.backupKeys().list(); err == nil {
		for _, k := range keys {
			if k.Tile == tile && k.Imported == "" {
				pv.BackupKeys++
			}
		}
	}
	for _, fs := range deleteStores {
		pv.Stores += len(fs.paths(b, t))
	}
	if !t.RootsScope && t.Scope != "" {
		pv.Kept = append(pv.Kept, "its data: it doesn't root its scope, so its data is "+t.Scope+"'s and stays there")
		pv.Warnings = append(pv.Warnings, "NO DATA OF ITS OWN: it roots no scope; its data stays with "+t.Scope)
	}
	return pv
}

// deviceRefusal refuses a tile one of whose stores is on another
// filesystem than its holding root (probed by device, one stat a store):
// moving it would be a copy, never done on a delete's request path.
func (b *Broker) deviceRefusal(t *delTarget) error {
	root := b.Reg.Root
	device := tiledelete.Device
	if testDeviceOf != nil {
		device = testDeviceOf
	}
	dataDev, ok := device(root, "data")
	if !ok {
		return refuse(http.StatusInternalServerError, "data/ can't be read")
	}
	xbinDev := dataDev
	if t.xbinApart {
		xbinDev, _ = device(root, ".xbin")
	}
	check := func(rel string) error {
		dev, ok := device(root, rel)
		want := dataDev
		if strings.HasPrefix(rel, ".xbin/") {
			want = xbinDev
		}
		if ok && dev != want {
			return refuse(http.StatusConflict, "%s is on another filesystem than the holding area: this version deletes a tile whose stores a rename can move — move it, or ask an admin", rel)
		}
		return nil
	}
	if err := check(t.Tile); err != nil {
		return err
	}
	for _, fs := range deleteStores {
		for _, rel := range fs.paths(b, t) {
			if err := check(rel); err != nil {
				return err
			}
		}
	}
	return nil
}

// testDeviceOf, in tests, stands in for the device probe.
var testDeviceOf func(root, rel string) (uint64, bool)

// GET /tiles/delete-preview?tile=P — the tile's managers, as the delete.
func (b *Broker) apiTileDeletePreview(w http.ResponseWriter, r *http.Request) {
	p, ok := b.deletePerson(w, r, false)
	if !ok {
		return
	}
	tile := strings.Trim(r.URL.Query().Get("tile"), "/")
	if tile == "" {
		server.WriteError(w, http.StatusBadRequest, "need ?tile=", tileDeleteDocs)
		return
	}
	if !b.IsAdmin(p) && !b.mayManageTile(p, tile) {
		server.WriteError(w, http.StatusForbidden, "deleting a tile is its managers' — its owner, its org's admins, or a workspace admin", tileDeleteDocs)
		return
	}
	pv := b.deletePreview(p, tile)
	var ref *deleteRefusal
	if pv.Refusal != "" && errors.As(b.deleteRefusalOf(tile), &ref) && ref.code == http.StatusNotFound {
		server.WriteError(w, http.StatusNotFound, pv.Refusal, tileDeleteDocs)
		return
	}
	server.WriteJSON(w, http.StatusOK, pv)
}
