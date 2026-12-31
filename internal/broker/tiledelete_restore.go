package broker

// tiledelete_restore.go — a deleted tile's record listed, restored in place
// (D351), and a delete or restore a crash left open, settled at boot.

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/tiledelete"
	"github.com/xbin-dev/xbin/internal/util"
)

// deletedRecordsFor lists the records of tile's path (a listing of
// data/deleted, never a walk).
func (b *Broker) deletedRecordsFor(tile string) []*tiledelete.Record {
	recs, _ := b.tdel().area.List()
	return slices.DeleteFunc(recs, func(r *tiledelete.Record) bool { return r.Tile != tile })
}

// heldBackupKeys are the backup key ids every record holds: their archives
// are a deleted tile's, listed for nobody (GET /backups).
func (b *Broker) heldBackupKeys() map[string]bool {
	recs, _ := b.tdel().area.List()
	out := map[string]bool{}
	for _, r := range recs {
		for _, id := range r.BackupKeys {
			out[id] = true
		}
	}
	return out
}

// mayRestore: a workspace admin, or a person recorded as one of the tile's
// managers when it was deleted.
func (b *Broker) mayRestore(p auth.Principal, r *tiledelete.Record) bool {
	return b.IsAdmin(p) || p.UserID != "" && slices.Contains(r.Managers, p.UserID)
}

// deletedView is a record as listed.
func deletedView(r *tiledelete.Record) map[string]any {
	moved := 0
	for _, s := range r.Journal {
		if s.Op == opMove && s.Done && !s.Undone {
			moved++
		}
	}
	v := map[string]any{"id": r.ID, "tile": r.Tile, "state": r.State, "at": r.At, "by": r.By, "committed": r.Committed,
		"wipesAt": r.WipeAt, "wipeNow": r.WipeNow != nil, "owner": r.Owner, "unbound": r.Unbound, "kept": emptyIfNil(r.Kept),
		"partitions": len(r.Partitions), "backupKeys": len(r.BackupKeys), "stores": moved}
	if r.Error != "" {
		v["error"] = r.Error
	}
	if r.Restore != nil && r.Restore.Error != "" {
		v["restoreError"] = r.Restore.Error
	}
	return v
}

// GET /tiles/deleted — a workspace admin: every record; anyone else: the
// records whose tile they managed.
func (b *Broker) apiTilesDeleted(w http.ResponseWriter, r *http.Request) {
	p, ok := b.deletePerson(w, r, true)
	if !ok {
		return
	}
	recs, bad := b.tdel().area.List()
	out := []map[string]any{}
	for _, rec := range recs {
		switch {
		case b.mayRestore(p, rec):
			out = append(out, b.deletedViewFor(p, rec))
		case b.hasPartitionIn(p, rec):
			out = append(out, b.partitionViewFor(p, rec)) // D352: a person's own data in it, to download
		}
	}
	ans := map[string]any{"deleted": out}
	if b.IsAdmin(p) && len(bad) > 0 {
		unread := map[string]string{}
		for id, err := range bad {
			unread[id] = err.Error()
		}
		ans["unreadable"] = unread
	}
	server.WriteJSON(w, http.StatusOK, ans)
}

// GET /tiles/deleted/{id}.
func (b *Broker) apiTileDeleted(w http.ResponseWriter, r *http.Request) {
	p, ok := b.deletePerson(w, r, true)
	if !ok {
		return
	}
	rec, err := b.tdel().area.Load(r.PathValue("id"))
	if err == nil && !b.mayRestore(p, rec) && b.hasPartitionIn(p, rec) {
		server.WriteJSON(w, http.StatusOK, b.partitionViewFor(p, rec))
		return
	}
	if err != nil || !b.mayRestore(p, rec) {
		server.WriteError(w, http.StatusNotFound, "no such deleted tile", tileDeleteDocs)
		return
	}
	v := b.deletedViewFor(p, rec)
	v["journal"] = rec.Journal
	if rec.Wipe != nil {
		v["wipeSteps"] = rec.Wipe.Steps
	}
	server.WriteJSON(w, http.StatusOK, v)
}

// POST /tiles/deleted/{id}/restore — the tile back in place, in the state
// it had; what was unbound is offered back.
func (b *Broker) apiTileRestore(w http.ResponseWriter, r *http.Request) {
	p, ok := b.deletePerson(w, r, true)
	if !ok {
		return
	}
	id := r.PathValue("id")
	rec, err := b.tdel().area.Load(id)
	if err != nil || !b.mayRestore(p, rec) {
		server.WriteError(w, http.StatusNotFound, "no such deleted tile", tileDeleteDocs)
		return
	}
	out, err := b.restoreDeleted(id, p)
	var ref *deleteRefusal
	var es *tiledelete.ErrState
	switch {
	case errors.As(err, &es):
		server.WriteJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "state": es.State, "docs": tileDeleteDocs})
	case errors.As(err, &ref):
		server.WriteJSON(w, ref.code, map[string]any{"error": ref.msg, "docs": tileDeleteDocs})
	case err != nil:
		server.WriteError(w, http.StatusInternalServerError, err.Error(), tileDeleteDocs)
	default:
		server.WriteJSON(w, http.StatusOK, out)
	}
}

// targetOfRecord rebuilds a delete's target from its record.
func (b *Broker) targetOfRecord(r *tiledelete.Record) *delTarget {
	t := &delTarget{Tile: r.Tile, CK: util.CompKey(r.Tile), TK: util.TileKey(r.Tile), RootsScope: r.RootsScope,
		SK: scopeDataKey(r.Tile), EscS: escS(r.Tile), hold: tiledelete.HoldRel(tiledelete.Dir, r.ID)}
	t.xhold = t.hold
	for _, h := range r.Holds {
		if h == tiledelete.HoldRel(tiledelete.XbinDir, r.ID) {
			t.xhold, t.xbinApart = h, true
		}
	}
	if r.RootsScope {
		t.Scope = r.Tile
	}
	for _, s := range r.Journal {
		if s.Op == opJobs && s.Data != nil {
			_ = json.Unmarshal(s.Data, &t.jobs)
		}
	}
	return t
}

// restoreRefusal is why record r's tile can't come back now (nil: it can).
func (b *Broker) restoreRefusal(r *tiledelete.Record) error {
	tile := r.Tile
	if _, there := b.Reg.Component(tile); there {
		return refuse(http.StatusConflict, "%s is taken: a tile stands there now — delete or move it first, or download the deleted one's archive", tile)
	}
	if _, err := os.Lstat(filepath.Join(b.Reg.Root, filepath.FromSlash(tile))); err == nil {
		return refuse(http.StatusConflict, "%s is taken: something is at that path now — move it away first", tile)
	}
	if t := b.Reg.EnclosingTile(tile); t != "" {
		return refuse(http.StatusConflict, "%s lies inside %s now: it can't come back there", tile, t)
	}
	if h, elsewhere := b.Reg.NameHolder(tile); elsewhere {
		return refuse(http.StatusConflict, "%s's storage name is %s's now: it can't come back until that is settled (bx tile-names)", tile, cmpOrStr(h, "contested"))
	}
	if r.RootsScope {
		if other := b.Reg.ScopeKeyClash(tile); other != "" {
			return refuse(http.StatusConflict, "%s's data key is %s's now: it can't come back", tile, other)
		}
	}
	return nil
}

func cmpOrStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// restoreDeleted brings record id's tile back: the record taken from
// deleted to restoring under its lock (one restore wins a race), every step
// undone newest first — its stores moved back, its rows put back, its
// jobs, registrations and deployment record read again, its names claimed —
// then the record goes. A step that can't be undone (a place taken) moves
// everything back into the area: the record is deleted again, said.
func (b *Broker) restoreDeleted(id string, p auth.Principal) (map[string]any, error) {
	area := b.tdel().area
	rec, err := area.Load(id)
	if err != nil {
		return nil, err
	}
	if err := rec.Check(); err != nil {
		return nil, err
	}
	if !util.ComponentPathOK(rec.Tile) || util.SealedPath(rec.Tile) || isReservedTile(rec.Tile) {
		return nil, refuse(http.StatusConflict, "record %s names %q, which is no tile path a restore makes", rec.ID, rec.Tile)
	}
	release, ok := b.claimCreation(rec.Tile)
	if !ok {
		return nil, refuse(http.StatusConflict, "%s: a creation, restore or delete at that path is under way — try again when it is done", rec.Tile)
	}
	defer release()
	if why := b.restoreRefusal(rec); why != nil {
		return nil, why
	}
	endHold, ok := b.beginSwitch(rec.Tile, "is being restored")
	if !ok {
		return nil, refuse(http.StatusConflict, "%s: another act holds that path", rec.Tile)
	}
	defer endHold()
	unlock := area.Lock(id)
	defer unlock()
	rec, err = area.Load(id)
	if err != nil {
		return nil, err
	}
	if rec.State != tiledelete.Deleted {
		return nil, &tiledelete.ErrState{ID: id, State: rec.State}
	}
	who := whoOf(p, time.Now())
	rec.State, rec.Restore = tiledelete.Restoring, &tiledelete.RestoreRun{By: who}
	if err := area.Save(rec); err != nil {
		return nil, err
	}
	b.cutArchives(id) // their views stand on the ciphertext that moves now, inside the record that goes
	t := b.targetOfRecord(rec)
	releaseScope := b.holdScopeForDelete(t.dataScope(), rec.Tile)
	defer releaseScope()
	c := &delCtx{b: b, area: area, rec: rec, t: t, by: p, restoring: true, admin: b.IsAdmin(p), scopeRel: releaseScope}
	defer c.release()
	if err := c.undoForRestore(); err != nil {
		return nil, err
	}
	c.settle()
	if err := area.RemoveRolledBack(rec, c.copies()); err != nil {
		slog.Error("tile restore: the tile is back, but its emptied record stays", "tile", rec.Tile, "id", id, "err", err)
	}
	_ = area.Log(tiledelete.LogLine{Op: "restored", ID: id, Tile: rec.Tile, By: who, At: time.Now().UTC()})
	slog.Warn("tile restored", "tile", rec.Tile, "id", id, "by", who.Name())
	if b.OnGrantChange != nil {
		b.OnGrantChange(rec.Tile)
	}
	b.Hub.Publish(events.Event{Type: "grants", Component: rec.Tile})
	b.usersEvent()
	b.Hub.Publish(events.Event{Type: "reload", Component: rec.Tile})
	b.publishDeleted("restored", rec)
	b.toldDone(rec, toldAll...)
	// the offer, each entry judged for p by POST /bindings' and POST
	// /grants' own checks (tiledelete_offer.go): advice — those routes
	// stay the gate when a client re-applies one
	offer := b.restoreOffer(p, rec.Unbound, c.leftOut)
	return map[string]any{"id": id, "tile": rec.Tile, "restored": true, "lifecycle": cmpOrStr(rec.Lifecycle, "enabled"),
		"offer": offer, "note": offerNote(offer)}, nil
}

// undoForRestore undoes the committed steps newest first, each marked; on a
// failure it does the undone ones again, oldest first, and leaves the
// record deleted with why.
func (c *delCtx) undoForRestore() error {
	var failed error
	for i := len(c.rec.Journal) - 1; i >= 0; i-- {
		s := &c.rec.Journal[i]
		if s.Undone {
			continue
		}
		if err := c.undo(s); err != nil {
			failed = fmt.Errorf("%s %s: %w", s.Op, cmpOrStr(s.Store, s.From), err)
			break
		}
		s.Undone = true
		if err := c.save(); err != nil {
			failed = err
			break
		}
		if testStepDone != nil {
			testStepDone(*s)
		}
	}
	if failed == nil {
		return nil
	}
	if err := c.redo(); err != nil {
		c.rec.State, c.rec.Error = tiledelete.Failed, "a restore failed ("+failed.Error()+") and couldn't put everything back in the holding area: "+err.Error()
		_ = c.save()
		return fmt.Errorf("%v — and moving back into the holding area failed too: %v (the record is failed, for an admin)", failed, err)
	}
	c.rec.State = tiledelete.Deleted
	c.rec.Restore.Error = failed.Error()
	_ = c.save()
	_ = c.area.Log(tiledelete.LogLine{Op: "restore-rolled-back", ID: c.rec.ID, Tile: c.rec.Tile, By: c.rec.Restore.By, At: time.Now().UTC(), Note: failed.Error()})
	c.settle()
	var taken error = failed
	if errors.Is(failed, tiledelete.ErrTaken) {
		return refuse(http.StatusConflict, "nothing was restored: %v — move what is there away first", taken)
	}
	return fmt.Errorf("nothing was restored: %w", failed)
}

// redo does every undone step again, oldest first: what a failed or
// interrupted restore took out of the area goes back in.
func (c *delCtx) redo() error {
	var errs []string
	for i := range c.rec.Journal {
		s := &c.rec.Journal[i]
		if !s.Undone {
			continue
		}
		if err := c.do(s); err != nil {
			errs = append(errs, fmt.Sprintf("%s %s: %v", s.Op, cmpOrStr(s.Store, s.From), err))
			continue
		}
		s.Undone = false
		_ = c.save()
	}
	c.release()
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// ---- boot ----

// deleteRecovery is what the boot's settling found: deletes rolled back,
// restores put back into the area, records failed — said to admins until
// the next restart (GET /alerts kind tile-delete) and in the area's log.
type deleteRecovery struct {
	mu   sync.Mutex
	said []string
}

var deleteRecoveries sync.Map // *Broker → *deleteRecovery

func (b *Broker) recovery() *deleteRecovery {
	v, _ := deleteRecoveries.LoadOrStore(b, &deleteRecovery{})
	return v.(*deleteRecovery)
}

// holdOpenDeletes holds the scope and the tile of every record a crash
// left open, from the broker's making (before its first rescan settles
// partition modes, and its first Provision) until RecoverTileDeletes
// settles it: a scope whose data was moved into the area mounts nothing,
// Provision makes no fresh volume where its data was, and no mode record
// is decided or made where the tile's was.
func (b *Broker) holdOpenDeletes() {
	recs, _ := b.tdel().area.List()
	w := b.tdel()
	for _, r := range recs {
		if r.Check() != nil || r.State != tiledelete.Deleting && r.State != tiledelete.Restoring {
			continue
		}
		scope := "" // a tile that roots no scope moved no data: its records only
		if r.RootsScope {
			scope = r.Tile
		}
		rel := b.holdScopeForDelete(scope, r.Tile)
		w.mu.Lock()
		if w.open == nil {
			w.open = map[string]func(){}
		}
		w.open[r.ID] = rel
		w.mu.Unlock()
	}
}

// releaseOpen drops holdOpenDeletes' hold of record id.
func (b *Broker) releaseOpen(id string) {
	w := b.tdel()
	w.mu.Lock()
	rel := w.open[id]
	delete(w.open, id)
	w.mu.Unlock()
	if rel != nil {
		rel()
	}
}

// RecoverTileDeletes settles every record a crash left open (boot, after
// the planes a delete reaches are installed and before serving): a delete
// that didn't commit is rolled back, a restore that didn't finish is put
// back into the area (the record deleted again). Each is said.
func (b *Broker) RecoverTileDeletes() {
	area := b.tdel().area
	recs, bad := area.List()
	for id, err := range bad {
		slog.Error("tile delete: a record this xbind can't read; left as it is", "id", id, "err", err)
	}
	for _, rec := range recs {
		if rec.Check() != nil || rec.State != tiledelete.Deleting && rec.State != tiledelete.Restoring {
			continue
		}
		t := b.targetOfRecord(rec)
		releaseScope := b.holdScopeForDelete(t.dataScope(), rec.Tile)
		c := &delCtx{b: b, area: area, rec: rec, t: t, scopeRel: releaseScope}
		var said string
		switch rec.State {
		case tiledelete.Deleting:
			if err := c.rollback(); err != nil {
				said = fmt.Sprintf("the deletion of %s was interrupted, and undoing it left something held (%v): the record %s keeps it, for an admin", rec.Tile, err, rec.ID)
			} else {
				said = fmt.Sprintf("the deletion of %s was interrupted and undone: it stands as it was", rec.Tile)
				_ = area.Log(tiledelete.LogLine{Op: "rolled-back", ID: rec.ID, Tile: rec.Tile, By: rec.By, At: time.Now().UTC(), Note: "interrupted; undone at boot"})
			}
		case tiledelete.Restoring:
			if rec.Restore == nil {
				rec.Restore = &tiledelete.RestoreRun{}
			}
			if err := c.redo(); err != nil {
				rec.State, rec.Error = tiledelete.Failed, "an interrupted restore couldn't be put back into the holding area: "+err.Error()
				said = fmt.Sprintf("the restore of %s was interrupted, and putting it back failed (%v): the record %s is failed, for an admin", rec.Tile, err, rec.ID)
			} else {
				rec.State, rec.Restore.Error = tiledelete.Deleted, "interrupted; put back into the holding area at boot"
				said = fmt.Sprintf("the restore of %s was interrupted: the tile is held as before — restore it again", rec.Tile)
			}
			_ = c.save()
			c.settle()
		}
		releaseScope()
		b.releaseOpen(rec.ID)
		slog.Warn("tile delete: "+said, "id", rec.ID)
		rc := b.recovery()
		rc.mu.Lock()
		rc.said = append(rc.said, said)
		rc.mu.Unlock()
	}
}

// deleteAlerts are the admins' alerts of the holding area: what the boot
// settled, and every record left failed.
func (b *Broker) deleteAlerts(admin bool) []Alert {
	if !admin {
		return nil
	}
	var out []Alert
	rc := b.recovery()
	rc.mu.Lock()
	for _, s := range rc.said {
		out = append(out, Alert{Level: "warn", Kind: "tile-delete", Message: s})
	}
	rc.mu.Unlock()
	recs, _ := b.tdel().area.List()
	for _, r := range recs {
		if r.State == tiledelete.Failed {
			out = append(out, Alert{Level: "crit", Kind: "tile-delete", Tile: r.Tile,
				Message: fmt.Sprintf("the deleted tile %s (record %s) is failed: %s — its held stores stay in %s for an admin", r.Tile, r.ID, r.Error, strings.Join(r.Holds, ", "))})
		}
	}
	return append(out, wipeAlerts(recs, b.wipeNow())...) // D352: a failed wipe, a grace, a wipe within a day
}
