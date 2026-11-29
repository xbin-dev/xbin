package broker

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/builtins"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/util"
)

// Builtin tile catalog endpoints (plans/tile-sharing.md). Listing is open to
// any authenticated principal; importing creates components, so it needs the
// same workspace-management capability as POST /create (owner or xbin:writer,
// which admin implies).

func (b *Broker) registerTiles(srv *server.Server) {
	srv.RegisterAPI("GET /builtins", b.apiBuiltinsList)
	srv.RegisterAPI("POST /builtins/import", b.apiBuiltinsImport)
	srv.RegisterAPI("GET /builtins/updates", b.apiBuiltinsUpdates)
	srv.RegisterAPI("POST /builtins/update", b.apiBuiltinsUpdate)
}

func (b *Broker) apiBuiltinsList(w http.ResponseWriter, r *http.Request) {
	if b.tiles == nil {
		server.WriteJSON(w, http.StatusOK, []builtins.Meta{})
		return
	}
	type item struct {
		builtins.Meta
		Installed bool `json:"installed"` // a component already exists at DefaultPath
	}
	out := []item{}
	for _, m := range b.tiles.List() {
		_, installed := b.Reg.Component(m.DefaultPath)
		out = append(out, item{Meta: m, Installed: installed})
	}
	server.WriteJSON(w, http.StatusOK, out)
}

func (b *Broker) apiBuiltinsImport(w http.ResponseWriter, r *http.Request) {
	if b.tiles == nil {
		server.WriteError(w, http.StatusInternalServerError, "no builtin tiles embedded")
		return
	}
	var body struct {
		Name  string `json:"name"`
		Path  string `json:"path"`
		Owner string `json:"owner"` // as /create: "org:<id>" | "user:<id>" | "" (D24/D52)
	}
	err := server.DecodeJSON(r, &body)
	if err == nil && sealedRefused(w, sealedNone(body.Path, sealedNoCreate)) {
		return
	}
	if err != nil || body.Name == "" {
		server.WriteError(w, http.StatusBadRequest, "need {name, path?, owner?}", "/docs/protocol.md")
		return
	}
	// A tile xbind no longer ships (devbox): say what replaces it.
	if _, ok := b.tiles.Get(body.Name); !ok {
		if msg, retired := builtins.Retired(body.Name); retired {
			server.WriteError(w, http.StatusGone, msg)
			return
		}
	}
	// Importing a tile creates a component at the (possibly default) target:
	// same authority as /create — resolve the target first so the gate and
	// the reserved-segment check see the real path.
	target, normal := util.NewTilePath(body.Path) // the one form every check and the import use
	if !normal {
		server.WriteError(w, http.StatusBadRequest, util.NewTilePathRefusal(body.Path))
		return
	}
	if target == "" {
		m, ok := b.tiles.Get(body.Name)
		if !ok {
			server.WriteError(w, http.StatusNotFound, "no such builtin tile: "+body.Name)
			return
		}
		target = m.DefaultPath
	}
	owner, msg := b.resolveCreateOwner(auth.PrincipalOf(r), body.Owner)
	if msg != "" {
		server.WriteError(w, http.StatusForbidden, msg, "/docs/auth.md")
		return
	}
	if ok, msg := b.canCreateAt(auth.PrincipalOf(r), target, owner); !ok {
		server.WriteError(w, http.StatusForbidden, msg, "/docs/auth.md")
		return
	}
	release, ok := b.claimCreation(target) // one creation at a path at a time
	if !ok {
		server.WriteError(w, http.StatusConflict, creationBusy(target))
		return
	}
	defer release()
	if err := b.guardNewComponentTree(target); err != nil {
		server.WriteError(w, http.StatusConflict, err.Error())
		return
	}
	if msg := b.adoptRefusal(auth.PrincipalOf(r), target, false); msg != "" { // as /create (newtiledir.go)
		server.WriteError(w, http.StatusConflict, msg, "/docs/auth.md")
		return
	}
	if _, known := b.tiles.Get(body.Name); !known { // refused before the claim: a refused create changes nothing
		server.WriteError(w, http.StatusBadRequest, fmt.Sprintf("no builtin tile %q", body.Name)) // v0.3.79's answer, then from the import
		return
	}
	tw, err := prepareTree(b.Reg.Root, target) // a late refusal takes back what the import wrote (createundo.go)
	if err != nil {
		server.WriteError(w, http.StatusBadRequest, "can't import to "+target+": "+err.Error())
		return
	}
	tc, ok := b.claimTileNames(w, r, target) // before anything names it (tilenames.go)
	if !ok {
		_ = tw.undo()
		return
	}
	tc.tree = tw
	defer tc.finish()
	// A removed tile's deployment state at the path goes before the tree is
	// written, so the first Rescan composes the new tile in the zero state
	// (D119i) — put back if the import is refused.
	tc.resetDeployments()
	installed, files, err := b.tiles.Import(b.Reg.Root, body.Name, target)
	if err = tc.wrote(err); err != nil {
		tc.refuse(w, http.StatusBadRequest, err.Error())
		return
	}
	// Record provenance so this tile can be offered updates later
	// (plans/builtin-updates.md).
	if b.updater != nil {
		if err := b.updater.RecordTile(body.Name, installed); err != nil {
			slog.Warn("record tile provenance", "tile", body.Name, "err", err)
		}
	}
	// Make the new component (and its Go module, if any) usable immediately —
	// don't wait for the debounced watcher tick, so opening the tile right
	// after import doesn't race the go.work regeneration.
	_ = b.Reg.Rescan()
	if b.OnStructureChange != nil {
		b.OnStructureChange()
	}
	b.Provision()

	// Surface any cross-scope grants the imported tile now needs, so the UI
	// can point the owner at the grants panel.
	var pending []registryGrantLite
	for _, g := range b.Pending() {
		if hasPrefix(g.From, installed) {
			pending = append(pending, registryGrantLite{From: g.From, Target: g.Target, Role: g.Role})
		}
	}
	b.assignOwner(installed, owner) // D24: creator-owned (workspace-owned for admins) unless requested
	out := map[string]any{"path": installed, "files": files, "pendingGrants": pending}
	tc.answer(out) // what a removed tile left there, moved aside (tilenames.go)
	server.WriteJSON(w, http.StatusOK, out)
}

// requireWriter gates workspace-mutating builtin endpoints on the same
// capability as POST /create (owner or xbin:writer, which admin implies).
func (b *Broker) requireWriter(w http.ResponseWriter, r *http.Request) bool {
	if b.writerOK(auth.PrincipalOf(r)) {
		return true
	}
	server.WriteError(w, http.StatusForbidden, writerRefusal, "/docs/auth.md")
	return false
}

// writerRefusal is requireWriter's 403 — and a builtin.update line's
// refusal for a person it refuses (builtinline.go).
const writerRefusal = "this needs the workspace-management grant (xbin:writer) — the same as creating components"

// writerOK is requireWriter's rule: an admin, or a component granted
// xbin:writer (the Tile Manager).
func (b *Broker) writerOK(p auth.Principal) bool {
	if b.IsAdmin(p) {
		return true
	}
	role, ok := b.governanceRole(p, "xbin") // never a non-primary deployment's (D127k)
	return p.Component != "" && ok && roleSatisfies(role, "writer", nil)
}

func (b *Broker) apiBuiltinsUpdates(w http.ResponseWriter, r *http.Request) {
	if b.updater == nil {
		server.WriteJSON(w, http.StatusOK, []builtins.UnitUpdate{})
		return
	}
	ups, err := b.updater.Updates()
	switch {
	case errors.Is(err, builtins.ErrListingBusy): // one listing at a time; this one waited for it past its bound
		server.WriteError(w, http.StatusServiceUnavailable, err.Error())
		return
	case err != nil:
		server.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if ups == nil {
		ups = []*builtins.UnitUpdate{}
	}
	server.WriteJSON(w, http.StatusOK, ups)
}

func (b *Broker) apiBuiltinsUpdate(w http.ResponseWriter, r *http.Request) {
	if !b.requireWriter(w, r) {
		return
	}
	if b.updater == nil {
		server.WriteError(w, http.StatusInternalServerError, "update tracking unavailable")
		return
	}
	var body struct {
		ID   string `json:"id"`
		Mode string `json:"mode"` // "replace" | "merge" | "safe" | "pr" | "pin" | "unpin"
		// Pin (mode "safe" only): the update as it was approved — a
		// builtin.update line's pin; one that no longer holds writes nothing (409)
		Pin string `json:"pin,omitempty"`
	}
	derr := server.DecodeJSON(r, &body)
	if derr == nil && sealedRefused(w, sealedNone(body.ID, "it is updated with xbin itself")) {
		return
	}
	if derr != nil || body.ID == "" {
		server.WriteError(w, http.StatusBadRequest, "need {id, mode}", "/docs/protocol.md")
		return
	}
	body.ID = b.updater.ResolveID(body.ID) // accept bare names (tiles/organisations)
	// Mode "pr" writes nothing to the workspace: the update is filed as a
	// change proposal against the tile (D49); its own plane applies it.
	if body.Mode == "safe" { // never loses a local edit: merged when clean, else filed as "pr" files it (safe.go, D248)
		b.applySafe(w, body.ID, body.Pin, auth.PrincipalOf(r))
		return
	}
	if body.Mode == "pr" {
		m, notes, perr := b.ProposeBuiltinPR(body.ID, auth.PrincipalOf(r))
		switch {
		case perr != nil:
			server.WriteError(w, updateErrStatus(perr), perr.Error())
		case m == nil: // nothing to propose (PD-52: upstream changed only a partition; or every file left is a link, a FIFO, a nested tile's): recorded as far as the tile holds it, the notes say what stays offered
			out := map[string]any{"files": []string{}}
			if len(notes) > 0 {
				out["notes"] = notes
			}
			server.WriteJSON(w, http.StatusOK, out)
		default:
			server.WriteJSON(w, http.StatusOK, map[string]any{"pr": m})
		}
		return
	}
	var (
		applied builtins.Applied // Notes: a manifest's "partition" kept as installed (PD-52)
		err     error
	)
	switch body.Mode {
	case "replace":
		applied, err = b.updater.ApplyReplace(body.ID)
	case "merge":
		applied, err = b.updater.ApplyMerge(body.ID)
	case "pin":
		err = b.updater.Pin(body.ID, true)
	case "unpin":
		err = b.updater.Pin(body.ID, false)
	default:
		server.WriteError(w, http.StatusBadRequest, "mode must be replace|merge|safe|pr|pin|unpin")
		return
	}
	if err != nil {
		server.WriteError(w, updateErrStatus(err), err.Error())
		return
	}
	// A scaffold/tile update can add or change a Go backend — reconcile deps and
	// reprovision so the change is live at once (same as import).
	if body.Mode == "replace" || body.Mode == "merge" {
		_ = b.Reg.Rescan()
		if b.OnStructureChange != nil {
			b.OnStructureChange()
		}
		b.Provision()
	}
	out := map[string]any{"files": applied.Files}
	if len(applied.Notes) > 0 {
		out["notes"] = applied.Notes
	}
	server.WriteJSON(w, http.StatusOK, out)
}

// applySafe is POST /builtins/update {id, mode: "safe"} (D248;
// plans/wsagent/updates.md §2): the update merged — every file of it clean
// — or, a missing essential page, installed where nothing is → {applied:
// "updated" | "installed", files, notes?}; where it would conflict with
// this workspace's changes nothing is written and the update is filed as a
// change proposal on its tile, as mode "pr" files it → {applied:
// "proposed", pr} (or, upstream having changed nothing but a partition,
// {applied: "updated", files: [], notes}). A pinned unit, one with no
// update, one not installed: 400 with why. pin: the update as approved —
// one that changed since writes nothing (409); a file changed while it is
// written stops it (409, naming the files written before); another safe
// update holding it past the wait: 503.
func (b *Broker) applySafe(w http.ResponseWriter, id, pin string, p auth.Principal) {
	applied, how, err := b.updater.ApplySafe(id, pin)
	var ce *builtins.ConflictError
	if errors.As(err, &ce) {
		m, notes, perr := b.ProposeBuiltinPR(id, p)
		switch {
		case perr != nil:
			server.WriteError(w, updateErrStatus(perr), perr.Error())
		case m == nil:
			out := map[string]any{"applied": "updated", "files": []string{}}
			if len(notes) > 0 {
				out["notes"] = notes
			}
			server.WriteJSON(w, http.StatusOK, out)
		default:
			server.WriteJSON(w, http.StatusOK, map[string]any{"applied": "proposed", "pr": m, "conflicts": ce.Files})
		}
		return
	}
	var changed *builtins.ChangedError
	switch {
	case errors.Is(err, builtins.ErrStale), errors.As(err, &changed):
		if len(applied.Files) > 0 || changed != nil {
			b.afterUpdate() // what was written before the stop is live, as any update's
		}
		server.WriteError(w, http.StatusConflict, err.Error())
		return
	case errors.Is(err, builtins.ErrBusy):
		server.WriteError(w, http.StatusServiceUnavailable, err.Error())
		return
	case err != nil:
		server.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	b.afterUpdate()
	files, word := applied.Files, "updated"
	if files == nil {
		files = []string{}
	}
	if how == builtins.SafeInstall {
		word = "installed"
	}
	out := map[string]any{"applied": word, "files": files}
	if len(applied.Notes) > 0 {
		out["notes"] = applied.Notes
	}
	server.WriteJSON(w, http.StatusOK, out)
}

// updateErrStatus is a builtin update's refusal as a status: 503 while
// another update of the unit holds it (any mode; unitlock.go), else 400.
func updateErrStatus(err error) int {
	if errors.Is(err, builtins.ErrBusy) {
		return http.StatusServiceUnavailable
	}
	return http.StatusBadRequest
}

// afterUpdate makes a builtin update's written files live, as replace and
// merge do: a changed backend rebuilds at once.
func (b *Broker) afterUpdate() {
	_ = b.Reg.Rescan()
	if b.OnStructureChange != nil {
		b.OnStructureChange()
	}
	b.Provision()
}

type registryGrantLite struct {
	From   string `json:"from"`
	Target string `json:"target"`
	Role   string `json:"role"`
}

func hasPrefix(comp, root string) bool {
	return comp == root || len(comp) > len(root) && comp[:len(root)+1] == root+"/"
}
