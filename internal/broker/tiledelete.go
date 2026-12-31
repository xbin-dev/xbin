package broker

// tiledelete.go — deleting a tile (D351; plans/tile-delete.md). A tile
// manager, in their own session, with the tile's path typed, deletes a
// tile: it stops, everything bound to it or granted by or to it is unbound
// and revoked (recorded, offered back on a restore), every store xbind
// keeps under its path or a key of it is moved by rename into the holding
// area data/deleted/<id>/ (tiledelete_stores.go: one registry of them), and
// its names are released: the path is free at once, and a new tile there
// inherits nothing. Until the wipe (D352, a later phase) a restore puts it
// back in place (tiledelete_restore.go).
//
// Every act is journaled first (internal/tiledelete): a failure before the
// commit undoes every begun step, newest first, and a boot that finds a
// delete open undoes it too, and says so. After the commit nothing rolls
// back. Nothing here destroys data or keys: the only removals are rows and
// files the journal recorded as moved or copied — a copy's source after the
// copy is journaled (kv), a rolled-back record.
//
// Routes (docs/protocol/tiles.md §Deleting a tile):
//
//	GET  /tiles/delete-preview?tile=P        what a delete of P does, or why it can't
//	POST /tiles/delete {tile, confirm, wipe?, confirmWipe?}
//	GET  /tiles/deleted, GET /tiles/deleted/{id}
//	POST /tiles/deleted/{id}/restore
//	POST /tiles/deleted/{id}/wipe, …/postpone       (D352, tiledelete_wipe.go)
//	POST /tiles/deleted/{id}/archive, GET …/archive/{ticket}  (D352, tiledelete_archive.go)

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/tiledelete"
	"github.com/xbin-dev/xbin/internal/util"
)

const tileDeleteDocs = "/docs/protocol/tiles.md"

// TileDeleteHooks are the planes outside the broker a delete reaches
// (boot installs them; nil: that plane has nothing of the tile).
type TileDeleteHooks struct {
	// The agent jobs service: a tile's jobs, forgotten in memory while
	// their files are held, adopted again from them.
	JobsOf     func(tile string) []string
	ForgetJobs func(ids []string)
	AdoptJobs  func(ids []string) error
	JobFile    func(id string) string
	// The deployments plane: forgets the tile in memory while its files are
	// held, reads its record again once they are back.
	ForgetDeployments  func(tile string) bool
	ReadmitDeployments func(tile string)
	DeploymentPaths    func(tile string) []string
	// The tile history (D384): a deleted tile's history file is removed and
	// its edges dropped, once it stopped; a restore brings none back.
	ForgetHistory func(tile string)
}

// tileDeleteWiring is a broker's delete state (the Broker struct stays as
// it is): its hooks, its holding area, and the scopes whose data is being
// moved (Provision mounts nothing of them meanwhile).
type tileDeleteWiring struct {
	mu       sync.Mutex
	hooks    TileDeleteHooks
	area     *tiledelete.Area
	deleting map[string]string // scope → the tile being deleted or restored there
	// moving: tile → the acts moving its files now (a delete, a restore, a
	// boot's settling of one a crash left open): its partition mode is
	// neither decided nor recorded meanwhile (settlePartition) — the act
	// takes its record away and reads it again itself
	moving map[string]int
	open   map[string]func() // record id → its scope's hold, from the broker's making to the boot's settling
	// mountMu: every mount of a volume holds it shared while it checks the
	// holds and mounts; a hold is set under it exclusively, so a mount
	// begun before the hold has finished when the hold is set, and none
	// begins after (mountVolume, holdScopeForDelete)
	mountMu sync.RWMutex
	// notice: how a deleted tile's notices leave (D352, tiledelete_notice.go)
	notice *tileNoticeWiring
	// archives: the downloads of records' archives under way (D352,
	// tiledelete_archive.go): record id → their cancels
	archives map[string]map[*archiveRun]struct{}
}

var tileDeleteWirings sync.Map // *Broker → *tileDeleteWiring

func (b *Broker) tdel() *tileDeleteWiring {
	v, _ := tileDeleteWirings.LoadOrStore(b, &tileDeleteWiring{area: &tiledelete.Area{Root: b.Reg.Root}, deleting: map[string]string{}, moving: map[string]int{}})
	return v.(*tileDeleteWiring)
}

// SetTileDeleteHooks installs the outside planes a delete reaches (boot).
func (b *Broker) SetTileDeleteHooks(h TileDeleteHooks) {
	w := b.tdel()
	w.mu.Lock()
	w.hooks = h
	w.mu.Unlock()
}

func (b *Broker) tdelHooks() TileDeleteHooks {
	w := b.tdel()
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.hooks
}

// scopeHeldForDelete reports whether scope's data is being moved by a
// delete or a restore: Provision and the mounts leave it alone meanwhile.
func (b *Broker) scopeHeldForDelete(scope string) bool {
	if scope == "" {
		return false
	}
	w := b.tdel()
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.deleting[scope] != ""
}

// tileMoving reports whether a delete, a restore or a boot's settling is
// moving tile's files now: nothing decides its partition mode meanwhile.
func (b *Broker) tileMoving(tile string) bool {
	w := b.tdel()
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.moving[tile] > 0
}

// holdScopeForDelete holds scope's data ("": the tile roots no scope, so
// none) and tile's records for one act that moves them: no volume of the
// scope mounts or is recorded, and the tile's partition mode isn't
// decided, until release.
func (b *Broker) holdScopeForDelete(scope, tile string) (release func()) {
	w := b.tdel()
	w.mountMu.Lock() // waits for a mount under way: none begins after
	w.mu.Lock()
	if scope != "" {
		w.deleting[scope] = tile
	}
	w.moving[tile]++
	w.mu.Unlock()
	w.mountMu.Unlock()
	if t := b.nsTab(); scope != "" { // main's data has no other flag here; the others' have (holdNS)
		t.mu.Lock()
		t.begun[nsOf(scope, util.MainDeployment)]++
		t.mu.Unlock()
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			w.mu.Lock()
			if scope != "" && w.deleting[scope] == tile {
				delete(w.deleting, scope)
			}
			if w.moving[tile]--; w.moving[tile] <= 0 {
				delete(w.moving, tile)
			}
			w.mu.Unlock()
		})
	}
}

// errScopeHeldForDelete is a mount refused while its scope's data moves.
var errScopeHeldForDelete = errors.New("its tile is being deleted or restored: its data mounts once that is done")

// errScopeGone is a mount or a hand-out of a volume whose scope no tile
// declares any more — asked from a view taken before its tile was deleted
// (a provisioning pass that listed the scopes, a start past its gate): it
// would make a volume, or its record, at the deleted tile's place.
var errScopeGone = errors.New("its tile was deleted (or no longer declares its scope): nothing of it is mounted or recorded")

// volumeGate holds a volume's mount or record, for a caller acting on a
// view of the registry (a provisioning pass, a start, a hand-out, a
// request): refused while a delete's or a restore's hold of scope is on (a
// mount begun before it finishes first: holdScopeForDelete waits for it),
// and once the scope is gone — the act's own rescan unregistered it before
// letting go, so a caller whose view predates the act learns it here.
// release ends it.
func (b *Broker) volumeGate(scope string) (release func(), err error) {
	return b.volumeGateFor(scope, false)
}

// actVolumeGate is volumeGate for an act for scope itself that may come
// before any scan has seen the scope — a backup's restore into a fresh
// workspace or a path whose tile went long ago, which takes the scope's
// names first (restoreClaim) and writes the source before the data: only
// a delete's or a restore's hold refuses it.
func (b *Broker) actVolumeGate(scope string) (release func(), err error) {
	return b.volumeGateFor(scope, true)
}

func (b *Broker) volumeGateFor(scope string, act bool) (release func(), err error) {
	w := b.tdel()
	w.mountMu.RLock()
	switch {
	case b.scopeHeldForDelete(scope):
		err = errScopeHeldForDelete
	case !act && !b.Reg.HasScope(scope):
		err = errScopeGone
	}
	return w.mountMu.RUnlock, err
}

func (b *Broker) registerTileDelete(srv *server.Server) {
	srv.RegisterAPI("GET /tiles/delete-preview", b.apiTileDeletePreview)
	srv.RegisterAPI("POST /tiles/delete", b.apiTileDelete)
	srv.RegisterAPI("GET /tiles/deleted", b.apiTilesDeleted)
	srv.RegisterAPI("GET /tiles/deleted/{id}", b.apiTileDeleted)
	srv.RegisterAPI("POST /tiles/deleted/{id}/restore", b.apiTileRestore)
	srv.RegisterAPI("POST /tiles/deleted/{id}/wipe", b.apiTileWipe)               // D352
	srv.RegisterAPI("POST /tiles/deleted/{id}/postpone", b.apiTilePostpone)       // D352
	srv.RegisterAPI("POST /tiles/deleted/{id}/archive", b.apiTileArchiveTicket)   // D352
	srv.RegisterAPI("GET /tiles/deleted/{id}/archive/{ticket}", b.apiTileArchive) // D352
}

// ---- who ----

// deletePerson is the person a delete act runs as: a person in their own
// session — a browser's, the app's, bx with a login or the root token —
// never a tile's backend, frame, terminal or agent session, cron or bus,
// view-as, or their workspace agent (D351). ok false: the 403 is written.
// frames: the admin console's frame under its person's login stands in for
// that person (AdminFrameDriver) — for listing and restoring, never for a
// delete.
func (b *Broker) deletePerson(w http.ResponseWriter, r *http.Request, frames bool) (auth.Principal, bool) {
	p := auth.PrincipalOf(r)
	const own = "a person's own act: sign in and do it yourself (the shell, the admin console, bx) — no tile's backend, frame, terminal or agent session, no cron or bus, and no workspace agent deletes or restores a tile"
	switch {
	case p.Agent != "" || p.Via == "delegate":
		server.WriteError(w, http.StatusForbidden, own, tileDeleteDocs)
		return p, false
	case p.Component == "" && slices.Contains([]string{"instance", "frame", "terminal", "cron", "bus"}, p.Via):
		// a tile's credential always names its tile; one that doesn't is
		// refused all the same
		server.WriteError(w, http.StatusForbidden, own, tileDeleteDocs)
		return p, false
	case p.ReadOnly():
		server.WriteError(w, http.StatusForbidden, "view-as is read-only", tileDeleteDocs)
		return p, false
	case p.Component != "" && frames:
		d, ok := b.AdminFrameDriver(p)
		if !ok {
			server.WriteError(w, http.StatusForbidden, own, tileDeleteDocs)
			return p, false
		}
		return d, true
	case p.Component != "":
		server.WriteError(w, http.StatusForbidden, own, tileDeleteDocs)
		return p, false
	case !p.Owner && p.UserID == "":
		server.WriteError(w, http.StatusForbidden, own, tileDeleteDocs)
		return p, false
	}
	return p, true
}

// whoOf is p as a record names it.
func whoOf(p auth.Principal, at time.Time) tiledelete.Who {
	return tiledelete.Who{User: p.UserID, Owner: p.Owner && p.UserID == "", Via: p.Via, At: at.UTC()}
}

// tileManagersNow are the people who manage tile now beside workspace
// admins: its user-owner, or the admins of the org that owns it (a
// restore's authority, recorded at the delete).
func (b *Broker) tileManagersNow(tile string) []string {
	if b.Users == nil {
		return nil
	}
	owner := b.Users.Owner(tile)
	if id, ok := strings.CutPrefix(owner, "user:"); ok {
		return []string{id}
	}
	org, ok := strings.CutPrefix(owner, "org:")
	if !ok {
		return nil
	}
	var out []string
	for _, u := range b.Users.List() {
		if acc, _ := b.Users.Access(u.ID); acc.IsAdminOrg(org) {
			out = append(out, u.ID)
		}
	}
	return out
}

// ---- the route ----

type deleteBody struct {
	Tile        string `json:"tile"`
	Confirm     string `json:"confirm"`
	Wipe        string `json:"wipe,omitempty"`
	ConfirmWipe string `json:"confirmWipe,omitempty"`
}

// POST /tiles/delete {tile, confirm, wipe?: "now", confirmWipe?}.
func (b *Broker) apiTileDelete(w http.ResponseWriter, r *http.Request) {
	p, ok := b.deletePerson(w, r, false)
	if !ok {
		return
	}
	var body deleteBody
	if err := server.DecodeJSON(r, &body); err != nil || strings.Trim(body.Tile, "/") == "" {
		server.WriteError(w, http.StatusBadRequest, "need {tile, confirm, wipe?, confirmWipe?}", tileDeleteDocs)
		return
	}
	tile := strings.Trim(body.Tile, "/")
	if !b.IsAdmin(p) && !b.mayManageTile(p, tile) {
		server.WriteError(w, http.StatusForbidden, "deleting a tile is its managers' — its owner, its org's admins, or a workspace admin", tileDeleteDocs)
		return
	}
	if body.Confirm != tile {
		server.WriteJSON(w, http.StatusConflict, map[string]any{"error": "type the tile's path to confirm: " + tile, "confirm": tile, "docs": tileDeleteDocs})
		return
	}
	now := false
	switch body.Wipe {
	case "":
	case "now":
		if !b.IsAdmin(p) {
			server.WriteError(w, http.StatusForbidden, "wiping a deleted tile's data at once is a workspace admin's act", tileDeleteDocs)
			return
		}
		if body.ConfirmWipe != tile {
			server.WriteJSON(w, http.StatusConflict, map[string]any{"error": "wiping at once can't be undone: type the tile's path again to confirm: " + tile,
				"confirmWipe": tile, "docs": tileDeleteDocs})
			return
		}
		now = true
	default:
		server.WriteError(w, http.StatusBadRequest, `wipe is "now" or absent`, tileDeleteDocs)
		return
	}
	var plan *tiledelete.PlanRef
	if l, ok := delegation.PlanLineOf(r.Context()); ok { // a plan's line the person approved, applied as them (D353; the server's changeset_danger.go)
		if now {
			server.WriteError(w, http.StatusForbidden, "a plan's line never wipes at once: a deleted tile is held its 7 days", tileDeleteDocs)
			return
		}
		plan = &tiledelete.PlanRef{Set: l.Set, Line: l.Line, Agent: l.Agent}
	}
	rec, err := b.deleteTile(tile, p, now, plan)
	var ref *deleteRefusal
	switch {
	case errors.As(err, &ref):
		server.WriteJSON(w, ref.code, map[string]any{"error": ref.msg, "docs": tileDeleteDocs})
		return
	case err != nil:
		server.WriteError(w, http.StatusInternalServerError, "nothing was deleted: "+err.Error(), tileDeleteDocs)
		return
	}
	server.WriteJSON(w, http.StatusOK, deleteAnswer(rec))
}

// deleteAnswer is POST /tiles/delete's answer.
func deleteAnswer(rec *tiledelete.Record) map[string]any {
	moved := []string{}
	for _, s := range rec.Journal {
		if s.Op == opMove && s.Done {
			moved = append(moved, s.From)
		}
	}
	return map[string]any{"id": rec.ID, "tile": rec.Tile, "state": rec.State, "wipesAt": rec.WipeAt,
		"wipeNow": rec.WipeNow != nil, "unbound": rec.Unbound, "moved": moved, "kept": emptyIfNil(rec.Kept)}
}

// deleteRefusal is a delete refused before anything was done.
type deleteRefusal struct {
	code int
	msg  string
}

func (e *deleteRefusal) Error() string { return e.msg }

func refuse(code int, format string, args ...any) error {
	return &deleteRefusal{code: code, msg: fmt.Sprintf(format, args...)}
}

// deleteTile deletes tile as p (the route has checked who and the typed
// confirmation): refused up front with nothing done, rolled back on a
// failure before the commit, the committed record otherwise. plan: the
// plan's line p approved, when it was one (the record's by names it).
func (b *Broker) deleteTile(tile string, p auth.Principal, wipeNow bool, plan *tiledelete.PlanRef) (*tiledelete.Record, error) {
	if why := b.deleteRefusalOf(tile); why != nil {
		return nil, why
	}
	// a delete holds the path as a creation does: no create, restore or
	// other delete there meanwhile
	releaseCreate, ok := b.claimCreation(tile)
	if !ok {
		return nil, refuse(http.StatusConflict, "%s: a creation, restore or delete at that path is under way — try again when it is done", tile)
	}
	defer releaseCreate()
	// the tile's hold: no terminal or agent session opens on it, no
	// backend of it starts, no partition switch runs (partitionswitch.go)
	endHold, ok := b.beginSwitch(tile, "is being deleted")
	if !ok {
		return nil, refuse(http.StatusConflict, "%s: a partition mode switch runs on it — delete it when that is done", tile)
	}
	defer endHold()
	releaseBackups, ok := b.tryHoldBackups(tile)
	if !ok {
		return nil, refuse(http.StatusConflict, "%s: a backup, restore or key erase of it runs — delete it when that is done", tile)
	}
	defer releaseBackups()
	t, err := b.deleteTarget(tile)
	if err != nil {
		return nil, err
	}
	if why := b.deviceRefusal(t); why != nil {
		return nil, why
	}
	area := b.tdel().area
	at := time.Now().UTC()
	id, err := tiledelete.NewID(at)
	if err != nil {
		return nil, err
	}
	t.setHolds(id)
	by := whoOf(p, at)
	by.Plan = plan
	rec := &tiledelete.Record{Schema: tiledelete.Schema, ID: id, Tile: tile, State: tiledelete.Deleting, At: at,
		By: by, Lifecycle: b.Reg.LifecycleState(tile), RootsScope: t.RootsScope, Holds: t.holds(),
		Managers: b.tileManagersNow(tile), Archiver: b.archiverOf(tile), Journal: []tiledelete.Step{}}
	if b.Users != nil {
		rec.Owner = b.Users.Owner(tile)
	}
	if rec.Lifecycle == "enabled" {
		rec.Lifecycle = ""
	}
	if !t.RootsScope && t.Scope != "" {
		rec.Kept = append(rec.Kept, "its data: "+tile+" doesn't root its scope, so its data is "+t.Scope+"'s and stays there")
	}
	rec.Kept = append(rec.Kept, deleteKeptAlways...)
	unlock := sync.OnceFunc(area.Lock(id)) // released early for a wipe asked at once (below)
	defer unlock()
	if err := area.Create(rec); err != nil {
		return nil, err
	}
	releaseScope := b.holdScopeForDelete(t.dataScope(), tile)
	defer releaseScope()
	c := &delCtx{b: b, area: area, rec: rec, t: t, by: p, scopeRel: releaseScope}
	defer c.release()
	if err := c.deleteSteps(); err != nil {
		if errors.Is(err, errTestCrash) {
			return nil, err // a test's kill: left as a crash leaves it
		}
		slog.Error("tile delete: failed, rolling back", "tile", tile, "id", id, "err", err)
		if rerr := c.rollback(); rerr != nil {
			return nil, fmt.Errorf("%v — and the rollback couldn't put everything back (%v): the record %s keeps what is held, for an admin", err, rerr, id)
		}
		return nil, err
	}
	// the commit: from here on nothing rolls back
	rec.State, rec.Committed = tiledelete.Deleted, time.Now().UTC()
	rec.WipeAt = rec.Committed.Add(tiledelete.Hold)
	if wipeNow {
		w := whoOf(p, rec.Committed)
		rec.WipeNow, rec.WipeAt = &w, rec.Committed // the wipe itself is D352's: the record waits, due now
	}
	if err := c.save(); err != nil {
		// not on disk: not committed — the record is the open delete it was
		slog.Error("tile delete: the commit couldn't be written, rolling back", "tile", tile, "id", id, "err", err)
		rec.State, rec.Committed, rec.WipeAt, rec.WipeNow = tiledelete.Deleting, time.Time{}, time.Time{}, nil
		if rerr := c.rollback(); rerr != nil {
			return nil, fmt.Errorf("the commit couldn't be written (%v), and the rollback couldn't put everything back (%v)", err, rerr)
		}
		return nil, err
	}
	_ = area.Log(tiledelete.LogLine{Op: "deleted", ID: id, Tile: tile, By: rec.By, At: rec.Committed})
	slog.Warn("tile deleted", "tile", tile, "id", id, "by", rec.By.Name(), "wipesAt", rec.WipeAt, "wipeNow", wipeNow)
	b.afterDelete(c)
	unlock() // the record's acts from here take its lock themselves
	if wipeNow {
		// asked while xbind runs: the wipe begins now (D352), not overdue
		if got, err := b.beginWipe(id, rec.WipeNow, false); err == nil {
			rec = got
		} else {
			slog.Error("tile delete: the wipe asked at once didn't begin; the service tries it", "tile", tile, "id", id, "err", err)
		}
	} else {
		b.tellDeleted(rec)
		b.wipes().kickNow()
	}
	return rec, nil
}

// deleteKeptAlways is what a delete never touches, said in every record.
var deleteKeptAlways = []string{
	"people's homes and the fresh homes made for this tile: theirs (removed only by forgetting them)",
	"data it stored in other tiles through their APIs: theirs",
	"archives at the archiver made before backups were sealed: no key erases them",
}

// afterDelete tells the rest: consumers re-read what they are bound to,
// the shell and the admin console reload, admins see the record.
func (b *Broker) afterDelete(c *delCtx) {
	// the providers it used: their client roster changed; the tiles bound
	// to it or granted it: what their backends and sandboxes were handed of
	// it is gone (the transfer's pattern, transfer.go)
	for _, tile := range append(slices.Clone(c.touchedProviders), c.touchedConsumers...) {
		if _, ok := b.Reg.Component(tile); !ok {
			continue
		}
		if b.OnGrantChange != nil {
			b.OnGrantChange(tile)
		}
		if b.hasSandboxNet(tile) {
			b.sandboxNetChanged(tile)
		}
		b.Hub.Publish(events.Event{Type: "grants", Component: tile})
	}
	if b.OnIngressChange != nil {
		b.OnIngressChange()
	}
	b.Hub.Publish(events.Event{Type: "grants", Component: c.rec.Tile})
	b.usersEvent()
	b.Hub.Publish(events.Event{Type: "reload", Component: c.rec.Tile})
	b.publishDeleted("deleted", c.rec)
}

// deletedEvent is the admin-only deleted-tiles event: {op, id, tile}.
type deletedEvent struct {
	Op   string `json:"op"`
	ID   string `json:"id"`
	Tile string `json:"tile"`
	// console: the admin console's frame under an admin's own login — its
	// Deleted tiles tab follows the event (b.adminConsoleOf; nil: none).
	console func(auth.Principal) bool
}

// VisibleTo: workspace admins' own sockets, and the admin console's frame
// an admin drives (the frame stands in for its person: AdminFrameDriver).
func (e deletedEvent) VisibleTo(p auth.Principal) bool {
	if p.IsAdmin() && p.Component == "" && p.Agent == "" {
		return true
	}
	return e.console != nil && e.console(p)
}

// adminConsoleOf reports whether p is the admin console's frame minted under
// a workspace admin's own login (never a terminal's or agent's frame, never
// view-as, never a tile without xbin admin).
func (b *Broker) adminConsoleOf(p auth.Principal) bool {
	if p.Component == "" || p.Agent != "" {
		return false
	}
	d, ok := b.AdminFrameDriver(p)
	return ok && b.IsAdmin(d)
}

func (b *Broker) publishDeleted(op string, rec *tiledelete.Record) {
	b.dropDeletedIndex() // every change of a record is published: the paths' index is read again (tiledelete_index.go)
	b.Hub.Publish(events.Event{Type: "deleted-tiles", Data: deletedEvent{Op: op, ID: rec.ID, Tile: rec.Tile, console: b.adminConsoleOf}})
}

// archiverOf is the archiver bound for tile's backups now (its own @archive
// binding, else the workspace's): the one the wipe asks to erase its
// archives (D352). "" none.
func (b *Broker) archiverOf(tile string) string {
	ws := b.Reg.Workspace()
	for _, c := range []string{tile, "*"} {
		if refs := ws.Bindings[c]["@archive"]; len(refs) > 0 {
			return providerPath(refs[0].Ref)
		}
	}
	return ""
}

// tryHoldBackups is holdBackups that doesn't wait: false when a backup,
// prune or erase of tile runs.
func (b *Broker) tryHoldBackups(tile string) (release func(), ok bool) {
	v, _ := backupLocks.LoadOrStore(backupLockKey{b, tile}, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	if !mu.TryLock() {
		return nil, false
	}
	return mu.Unlock, true
}

// isReservedTile: the workspace chrome and the essential tiles, which are
// never deleted (the shell and the admin console are how one undoes things).
func isReservedTile(tile string) bool {
	top, _, _ := strings.Cut(tile, "/")
	_, reserved := reservedCreateTop[top]
	return reserved || tile == "root" || tile == "shell"
}

// deleteRefusalOf is why tile can't be deleted by this version (nil: it
// can), checked before anything is done. A store on another filesystem
// than its holding root is deviceRefusal's, once the stores are known.
func (b *Broker) deleteRefusalOf(tile string) error {
	switch {
	case util.SealedPath(tile):
		return refuse(http.StatusBadRequest, "%s is a system component: it can be switched off, never deleted (docs/sealed.md)", tile)
	case !util.ComponentPathOK(tile):
		return refuse(http.StatusBadRequest, "%q is no tile path", tile)
	case isReservedTile(tile):
		return refuse(http.StatusBadRequest, "%s is the workspace's chrome or one of its essential tiles: it is never deleted", tile)
	}
	if _, ok := b.Reg.Component(tile); !ok {
		if nr, refused := b.Reg.NameRefusalOf(tile); refused {
			return refuse(http.StatusConflict, "%s isn't registered as a tile (%s): settle its name first (bx tile-names)", tile, nr.Message(func(string) bool { return true }))
		}
		return refuse(http.StatusNotFound, "no such tile: %s", tile)
	}
	if h, elsewhere := b.Reg.NameHolder(tile); elsewhere {
		return refuse(http.StatusConflict, "%s's storage name belongs to %s: settle its name first (bx tile-names)", tile, h)
	}
	if nested := b.Reg.NestedIn(tile); len(nested) > 0 {
		return refuse(http.StatusConflict, "%s holds other tiles (%s): this version deletes a tile that holds none — delete or move those first",
			tile, strings.Join(nested, ", "))
	}
	if st := b.Reg.LifecycleState(tile); st == "offloaded" || st == "offloaded-full" {
		return refuse(http.StatusConflict, "%s is %s: restore it first (its data is at the archiver)", tile, st)
	}
	for _, r := range b.deletedRecordsFor(tile) {
		if r.State == tiledelete.Deleting || r.State == tiledelete.Restoring {
			return refuse(http.StatusConflict, "%s: a delete or restore of it is under way (%s)", tile, r.ID)
		}
	}
	return nil
}
