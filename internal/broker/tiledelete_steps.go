package broker

// tiledelete_steps.go — a delete's journaled steps (D351): what each does,
// how it is undone (a rollback, a restore) and done again (a restore that
// must move back into the area). Each do and undo is idempotent and
// tolerates a step cut short by a crash: a rollback undoes every begun
// step, finished or not.

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/tiledelete"
	"github.com/xbin-dev/xbin/internal/util"
)

const (
	opLifecycle   = "lifecycle"     // the tile disabled first, so a crash never starts it
	opStop        = "stop"          // backends, partitions, sessions, sandboxes stopped
	opJobs        = "jobs"          // its agent jobs out of memory
	opUnmount     = "unmount"       // its volumes unmounted and held
	opRegs        = "registrations" // its deployments' and partitions' registrations out of memory
	opDeployments = "deployments"   // the deployments plane forgets it
	opRows        = "rows"          // rows in a shared file: Store names which
	opKVCopy      = "kv-copy"       // its kv buckets copied into the area
	opKVDrop      = "kv-drop"       // …then dropped from data/kv.db
	opPark        = "sandboxes"     // its tile sandboxes parked (tilesbx)
	opMove        = "move"          // one store renamed into the area
	opUnregister  = "unregister"    // a rescan: the tile is no component
	opNames       = "names"         // its names released
)

// errTestCrash is a test's kill at a step: the delete stops there, as a
// killed xbind would, nothing rolled back.
var errTestCrash = errors.New("killed (test)")

// testDeleteCrash, in tests: true kills the act after step n's journal
// write ("begun") or after the step ("done").
var testDeleteCrash func(n int, phase string) bool

// testStepDone, in tests: called once each step of a delete is done, and
// once each step a restore undoes is undone — where a test runs what may
// happen beside the act at that point (a watcher's rescan, a provisioning
// pass begun before the act).
var testStepDone func(s tiledelete.Step)

// delCtx is one delete, rollback, restore or redo under way.
type delCtx struct {
	b    *Broker
	area *tiledelete.Area
	rec  *tiledelete.Record
	t    *delTarget
	by   auth.Principal
	// restoring: undo as a restore (authority is offered back, not put)
	restoring bool
	admin     bool // the restorer is a workspace admin
	releases  []func()
	// scopeRel drops the act's hold of the tile's scope (Provision and the
	// mounts skip it meanwhile): before the runtime follows the files
	scopeRel func()
	// volumes are the folders whose volumes the act has for itself (haveVolumes)
	volumes []string
	// who must hear their wiring changed once it is done
	touchedProviders, touchedConsumers []string
	// leftOut: what a restore didn't put back and offers instead
	leftOut []string
}

func (c *delCtx) save() error { return c.area.Save(c.rec) }

func (c *delCtx) mover() tiledelete.Mover {
	return tiledelete.Mover{Root: c.b.Reg.Root, Holds: c.rec.Holds}
}

// release drops the in-memory holds the steps took, newest first.
func (c *delCtx) release() {
	for i := len(c.releases) - 1; i >= 0; i-- {
		c.releases[i]()
	}
	c.releases = nil
}

// step journals one act, does it, and journals it done.
func (c *delCtx) step(op, store, from, to string, do func(s *tiledelete.Step) error) error {
	n := len(c.rec.Journal)
	c.rec.Journal = append(c.rec.Journal, tiledelete.Step{N: n, Op: op, Store: store, From: from, To: to})
	if err := c.save(); err != nil {
		c.rec.Journal = c.rec.Journal[:n]
		return err
	}
	if testDeleteCrash != nil && testDeleteCrash(n, "begun") {
		return errTestCrash
	}
	s := &c.rec.Journal[n]
	if err := do(s); err != nil {
		return fmt.Errorf("%s %s: %w", op, cmp.Or(store, from), err)
	}
	s.Done = true
	if err := c.save(); err != nil {
		return err
	}
	if testDeleteCrash != nil && testDeleteCrash(n, "done") {
		return errTestCrash
	}
	if testStepDone != nil {
		testStepDone(*s)
	}
	return nil
}

// deleteSteps is the delete, in order (plans/tile-delete.md §Steps).
func (c *delCtx) deleteSteps() error {
	b, t := c.b, c.t
	for _, st := range []struct {
		op, store string
	}{{opLifecycle, ""}, {opStop, ""}, {opJobs, ""}, {opUnmount, ""}, {opRegs, ""}, {opDeployments, ""}} {
		if err := c.step(st.op, st.store, "", "", func(s *tiledelete.Step) error { return c.do(s) }); err != nil {
			return err
		}
	}
	for _, rs := range rowStores {
		if err := c.step(opRows, rs.name, "", "", func(s *tiledelete.Step) error { return c.do(s) }); err != nil {
			return err
		}
	}
	if t.OwnsMain {
		for _, op := range []string{opKVCopy, opKVDrop} {
			if err := c.step(op, "kv", "", "", func(s *tiledelete.Step) error { return c.do(s) }); err != nil {
				return err
			}
		}
	}
	if err := c.step(opPark, "sandboxes", "", "", func(s *tiledelete.Step) error { return c.do(s) }); err != nil {
		return err
	}
	c.noteHeld()
	for _, fs := range deleteStores {
		for _, rel := range fs.paths(b, t) {
			if err := c.step(opMove, fs.name, rel, t.heldAt(rel), func(s *tiledelete.Step) error { return c.do(s) }); err != nil {
				return err
			}
		}
	}
	// the tile's own directory, last: its move is what unregisters it
	if err := c.step(opMove, "source", t.Tile, t.heldAt(t.Tile), func(s *tiledelete.Step) error { return c.do(s) }); err != nil {
		return err
	}
	for _, op := range []string{opUnregister, opNames} {
		if err := c.step(op, "", "", "", func(s *tiledelete.Step) error { return c.do(s) }); err != nil {
			return err
		}
	}
	return nil
}

// do performs step s (a delete's, or a restore's redo).
func (c *delCtx) do(s *tiledelete.Step) error {
	b, t := c.b, c.t
	switch s.Op {
	case opLifecycle:
		ws := b.Reg.Workspace()
		if s.Data == nil {
			s.Data, _ = json.Marshal([2]string{ws.Lifecycle[t.Tile], ws.LifecycleAt[t.Tile]})
			if err := c.save(); err != nil {
				return err
			}
		}
		return b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
			if ws.Lifecycle == nil {
				ws.Lifecycle = map[string]string{}
			}
			if ws.LifecycleAt == nil {
				ws.LifecycleAt = map[string]string{}
			}
			ws.Lifecycle[t.Tile] = registry.StateDisabled
			ws.LifecycleAt[t.Tile] = time.Now().UTC().Format(time.RFC3339)
		})
	case opStop:
		return b.stopForDelete(t)
	case opJobs:
		h := b.tdelHooks()
		if h.JobsOf == nil || h.ForgetJobs == nil {
			return nil
		}
		var ids []string
		if s.Data != nil {
			_ = json.Unmarshal(s.Data, &ids)
		} else {
			ids = t.jobs
			s.Data, _ = json.Marshal(ids)
			if err := c.save(); err != nil {
				return err
			}
		}
		h.ForgetJobs(ids)
		return nil
	case opUnmount:
		return c.holdData()
	case opRegs:
		return b.dropRegistrations(t)
	case opDeployments:
		if f := b.tdelHooks().ForgetDeployments; f != nil {
			f(t.Tile)
		}
		return nil
	case opRows:
		rs, ok := rowStoreNamed(s.Store)
		if !ok {
			return fmt.Errorf("no row store %q", s.Store)
		}
		return rs.take(c, s)
	case opKVCopy:
		return c.kvCopy(s)
	case opKVDrop:
		return c.kvDrop(s)
	case opPark:
		return c.park(s)
	case opMove:
		if err := c.volumesFor(s); err != nil {
			return err
		}
		release := c.holdLayer(s.From)
		defer release()
		_, err := c.mover().In(s.From, s.To)
		if errors.Is(err, tiledelete.ErrCrossDevice) {
			return refuse(409, "%s is %s; this version can't hold it — nothing was deleted", s.From, tiledelete.ErrCrossDevice)
		}
		return err
	case opUnregister:
		_ = b.Reg.Rescan()
		if _, still := b.Reg.Component(t.Tile); still {
			return fmt.Errorf("%s is still registered after its directory moved", t.Tile)
		}
		return nil
	case opNames:
		keys, err := b.Reg.ReleaseNames(t.Tile)
		if err != nil {
			return err
		}
		s.Data, _ = json.Marshal(keys)
		return nil
	}
	return fmt.Errorf("no step kind %q", s.Op)
}

// undo undoes step s: a rollback's, or a restore's (c.restoring).
func (c *delCtx) undo(s *tiledelete.Step) error {
	b, t := c.b, c.t
	switch s.Op {
	case opLifecycle:
		var was [2]string
		if s.Data != nil {
			_ = json.Unmarshal(s.Data, &was)
		}
		return b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
			if was[0] == "" {
				delete(ws.Lifecycle, t.Tile)
				delete(ws.LifecycleAt, t.Tile)
				return
			}
			if ws.Lifecycle == nil {
				ws.Lifecycle = map[string]string{}
			}
			if ws.LifecycleAt == nil {
				ws.LifecycleAt = map[string]string{}
			}
			ws.Lifecycle[t.Tile], ws.LifecycleAt[t.Tile] = was[0], was[1]
		})
	case opStop, opUnmount, opUnregister:
		return nil // what stopped starts on demand; holds go with the act; the scan follows the files
	case opJobs:
		h := b.tdelHooks()
		var ids []string
		_ = json.Unmarshal(s.Data, &ids)
		if h.AdoptJobs == nil || len(ids) == 0 {
			return nil
		}
		return h.AdoptJobs(ids)
	case opRegs:
		b.reloadRegistrations(t)
		return nil
	case opDeployments:
		if f := b.tdelHooks().ReadmitDeployments; f != nil {
			f(t.Tile)
		}
		return nil
	case opRows:
		rs, ok := rowStoreNamed(s.Store)
		if !ok {
			return fmt.Errorf("no row store %q", s.Store)
		}
		return rs.put(c, s)
	case opKVCopy:
		return nil // main still has the buckets (kv-drop's undo puts them back first); the copy stays in the area
	case opKVDrop:
		return c.kvPutBack(s)
	case opPark:
		return c.unpark(s)
	case opMove:
		if err := c.volumesFor(s); err != nil { // a view left over its place would hide what comes back
			return err
		}
		_, err := c.mover().Out(s.To, s.From)
		return err
	case opNames:
		_, err := b.Reg.ClaimRestored(t.Tile, t.RootsScope)
		return err
	}
	return fmt.Errorf("no step kind %q", s.Op)
}

// rollback undoes every begun step of an uncommitted delete, newest first,
// each marked once undone (a crash mid-rollback resumes it), then settles
// the workspace and removes the emptied record. A step that can't be
// undone leaves the record failed, with what it holds, for an admin.
func (c *delCtx) rollback() error {
	var errs []string
	for i := len(c.rec.Journal) - 1; i >= 0; i-- {
		s := &c.rec.Journal[i]
		if s.Undone {
			continue
		}
		if err := c.undo(s); err != nil {
			errs = append(errs, fmt.Sprintf("%s %s: %v", s.Op, cmp.Or(s.Store, s.From), err))
			continue
		}
		s.Undone = true
		_ = c.save()
	}
	c.settle()
	if len(errs) > 0 {
		c.rec.State, c.rec.Error = tiledelete.Failed, "the rollback couldn't undo: "+strings.Join(errs, "; ")
		_ = c.save()
		return errors.New(strings.Join(errs, "; "))
	}
	if err := c.area.RemoveRolledBack(c.rec, c.copies()); err != nil {
		slog.Error("tile delete: rolled back, but its record stays", "tile", c.rec.Tile, "id", c.rec.ID, "err", err)
	}
	_ = c.area.Log(tiledelete.LogLine{Op: "rolled-back", ID: c.rec.ID, Tile: c.rec.Tile, By: c.rec.By, At: time.Now().UTC()})
	return nil
}

// copies are the files the journal copied into the area (their source's
// rows are back): removed with a rolled-back or restored record.
func (c *delCtx) copies() []string {
	var out []string
	for _, s := range c.rec.Journal {
		if s.Op == opKVCopy {
			out = append(out, kvCopyRel(c.rec))
		}
	}
	return out
}

// settle drops the act's holds — the namespaces', the scope's, a boot's —
// then makes the runtime follow the files: the tile's volumes mount again
// only once nothing holds its scope.
func (c *delCtx) settle() {
	c.release()
	if c.scopeRel != nil {
		c.scopeRel()
		c.scopeRel = nil
	}
	c.b.releaseOpen(c.rec.ID)
	c.b.settleAfterDelete(c.rec.Tile)
}

// settleAfterDelete makes the runtime follow the files: a rescan,
// provisioning (mounts, its data dirs), the structure hooks, the backends
// that start by themselves, and a reload of the tile's frames.
func (b *Broker) settleAfterDelete(tile string) {
	_ = b.Reg.Rescan()
	b.Reg.RefreshUnexplained()
	b.Provision()
	if b.OnStructureChange != nil {
		b.OnStructureChange()
	}
	b.wakeBackends()
}

// holdLayer holds a terminal layer while it moves (its sessions ended, none
// mounts it): .xbin/term/<key>. Anything else: nothing to hold.
func (c *delCtx) holdLayer(rel string) func() {
	key, ok := strings.CutPrefix(rel, ".xbin/term/")
	if !ok || strings.Contains(key, "/") || c.b.HoldTermLayer == nil {
		return func() {}
	}
	rel2, err := c.b.HoldTermLayer(key)
	if err != nil {
		slog.Warn("tile delete: a terminal layer couldn't be held while it moved", "layer", key, "err", err)
		return func() {}
	}
	return rel2
}

// stopForDelete stops everything of the tile that runs: every deployment's
// backend and every person's partition, its tile sandboxes (state kept),
// and its terminal and agent sessions, sub-paths' included (their
// transcripts saved). New ones are refused by the delete's hold.
func (b *Broker) stopForDelete(t *delTarget) error {
	b.StopBackendSafe(t.Tile)
	stopPartitionInstances(b, wipeTarget{Tile: t.Tile, Scope: t.Scope, RootsScope: t.RootsScope, Kind: wipeEverything})
	b.stopTileSandboxes(t.Tile, "its tile is being deleted")
	if pt := b.partitionTerminals(); pt != nil {
		if err := pt.StopTileSessions(t.Tile, term.TileDeleted); err != nil {
			return fmt.Errorf("its terminal and agent sessions: %w", err)
		}
	}
	if f := b.tdelHooks().ForgetHistory; f != nil {
		f(t.Tile) // stopped: its history file and edges go (D384)
	}
	return nil
}

// holdData has the tile's data for the act until it ends (the releases go
// with it): every deployment's and every person's partition's namespace, their
// and main's write gates, every volume, every kv file closed. Only a tile that
// roots its scope has data of its own.
func (c *delCtx) holdData() error {
	b, t := c.b, c.t
	if !t.RootsScope {
		return nil
	}
	ids := []nsID{}
	for _, dep := range b.namespaceDeps(t.Scope) {
		ids = append(ids, nsOf(t.Scope, dep))
	}
	_ = b.eachPartitionNamespace(t.Scope, func(id nsID) { ids = append(ids, id) })
	b.endSeeds("its tile's deletion", t.Scope) // (each holds its target until it is through)
	for _, id := range ids {
		release, err := b.holdNS(id, "deleting its tile")
		if err != nil {
			return refuse(409, "%s", err)
		}
		c.releases = append(c.releases, release)
	}
	folders, written := []string{deploymentsLevel + "/" + t.EscS, scopePartitionsKey(t.Scope)}, ids
	if t.OwnsMain {
		folders, written = append(folders, t.SK), append(slices.Clone(ids), nsOf(t.Scope, util.MainDeployment))
	}
	release, err := b.gates("its tile's deletion", written...)
	if err != nil {
		return refuse(409, "%s", err)
	}
	c.releases = append(c.releases, release)
	if err := c.haveVolumes(folders...); err != nil {
		return err
	}
	for _, id := range ids {
		k, err := id.keys()
		if err != nil {
			return err
		}
		if id.pkey != "" {
			b.forgetPartitionKV(id)
		}
		if b.kv != nil {
			if err := b.kv.closeNamespace(k.NS); err != nil {
				return err
			}
		}
	}
	return nil
}

// haveVolumes has the volumes in folders for the act until it ends: nobody
// has one, and none is mounted, while their ciphertext moves. While somebody
// has one the act is refused, and names him.
func (c *delCtx) haveVolumes(folders ...string) error {
	folders = slices.DeleteFunc(folders, func(f string) bool { return slices.Contains(c.volumes, f) })
	act := "its tile's deletion"
	if c.restoring {
		act = "its tile's restore"
	}
	done, err := c.b.excludeVolumes(act, folders...)
	if err != nil {
		return refuse(409, "%s", err)
	}
	c.volumes = append(c.volumes, folders...)
	c.releases = append(c.releases, func() { done(); c.volumes = nil })
	return nil
}

// dropRegistrations forgets, in memory, what the tile's deployments beyond
// main and its people's partitions registered (their files move with the
// tile), and its partition mode record: nothing of them fires, delivers or
// decides meanwhile, and a new tile at the path finds none.
func (b *Broker) dropRegistrations(t *delTarget) error {
	if b.cron != nil && b.bus != nil {
		for _, dep := range b.deploymentDirs(t.Tile) {
			b.cron.setDep(t.Tile, dep, nil)
			b.bus.setDep(t.Tile, dep, nil)
		}
	}
	_ = b.eachPartitionDir(t.Tile, func(d partitionDirOf) { b.dropPartRows(t.Tile, d.dep, d.pkey) })
	b.forgetLedgers(t.Tile)
	b.kernelUse.Forget(t.Tile) // what its backends were seen to use (a restored tile's are seen again)
	if pm := b.parts; pm != nil {
		pm.forgetTile(t.Tile)
	}
	return nil
}

// reloadRegistrations reads them again once the files are back.
func (b *Broker) reloadRegistrations(t *delTarget) {
	if pm := b.parts; pm != nil {
		pm.readTile(t.Tile)
	}
	if b.cron != nil && b.bus != nil {
		for _, dep := range b.deploymentDirs(t.Tile) {
			var cd depCronDoc
			if err := b.readDepFile(t.Tile, dep, depCronFile, &cd); err == nil {
				b.cron.setDep(t.Tile, dep, cd.Jobs)
			}
			var bd depBusDoc
			if err := b.readDepFile(t.Tile, dep, depBusFile, &bd); err == nil {
				b.bus.setDep(t.Tile, dep, bd.Subscriptions)
			}
		}
	}
	_ = b.eachPartitionRecord(t.Tile, func(d partitionDirOf, rec partitionRecord) {
		pt := partTarget{tile: rec.Tile, dep: d.dep, pkey: d.pkey, part: util.UserPartition(rec.User), user: rec.User, uid: rec.UID}
		var cd partCronDoc
		if err := b.readPartFile(pt, depCronFile, &cd); err == nil && len(cd.Jobs) > 0 && b.cron != nil {
			b.cron.setPart(pt, cd.Jobs)
		}
		var bd partBusDoc
		if err := b.readPartFile(pt, depBusFile, &bd); err == nil && len(bd.Subscriptions) > 0 && b.bus != nil {
			b.bus.setPartSubs(pt, bd.Subscriptions)
		}
	})
}

// park puts the tile's sandboxes — definitions and state — into the area
// (tilesbx ParkTile; under .xbin's holding root, beside .xbin/sbx).
func (c *delCtx) park(s *tiledelete.Step) error {
	h := c.b.tileSandboxes()
	pk, ok := h.(interface {
		ParkTile(path, dir string, keep func(string) bool) ([]string, error)
	})
	if !ok {
		return nil
	}
	if n, _ := h.Leftovers(c.t.Tile); n == 0 {
		return nil
	}
	dir := c.t.xhold + "/sandboxes"
	if err := mkdirAllIn(c.b.Reg.Root, dir); err != nil {
		return err
	}
	moved, err := pk.ParkTile(c.t.Tile, filepath.Join(c.b.Reg.Root, filepath.FromSlash(dir)), nil)
	s.Data, _ = json.Marshal(map[string]any{"dir": dir, "moved": moved})
	return err
}

func (c *delCtx) unpark(s *tiledelete.Step) error {
	var d struct {
		Dir   string   `json:"dir"`
		Moved []string `json:"moved"`
	}
	if s.Data == nil || json.Unmarshal(s.Data, &d) != nil || len(d.Moved) == 0 {
		return nil
	}
	if !slices.ContainsFunc(c.rec.Holds, func(h string) bool { return strings.HasPrefix(d.Dir, h+"/") }) {
		return fmt.Errorf("the sandboxes' holding directory %q isn't the record's", d.Dir)
	}
	u, ok := c.b.tileSandboxes().(interface{ UnparkTile(dir string) error })
	if !ok {
		return errors.New("no tile sandbox manager to take the sandboxes back")
	}
	return u.UnparkTile(filepath.Join(c.b.Reg.Root, filepath.FromSlash(d.Dir)))
}

// mkdirAllIn makes the workspace-relative directory rel (0700).
func mkdirAllIn(root, rel string) error {
	return os.MkdirAll(filepath.Join(root, filepath.FromSlash(rel)), 0o700)
}

// forgetLedgers writes what people's partitions of the tile counted, then
// forgets their ledgers in memory: nothing writes one again while the files
// are held (a write handed out before is dropped), and one read again after
// a restore is read from its file.
func (b *Broker) forgetLedgers(tile string) {
	b.flushLedgers()
	dir := b.ledgerTileDir(tile)
	ls := b.ledgers()
	var gone []*ledgerEntry
	ls.mu.Lock()
	ls.epoch++
	for path, e := range ls.entries {
		if strings.HasPrefix(path, dir+string(filepath.Separator)) {
			delete(ls.entries, path)
			gone = append(gone, e)
		}
	}
	ls.mu.Unlock()
	for _, e := range gone {
		e.wmu.Lock()
		e.dropped = true
		e.wmu.Unlock()
	}
}

// wipeHookCovered names, for each store a partition switch wipes
// (wipeHooks), where a delete keeps it — checked by
// TestDeleteStoresCoverEveryStore, so a store added to the wipe is decided
// here too. Two are left in place, said in plans/tile-delete.md: a person's
// consents naming the tile (the scan that finds a partitioned tile gone
// drops them, as it always did; a restore doesn't bring them back) and
// people's personal binds naming it (kept as they are; a creation at the
// path drops them, as it always did).
var wipeHookCovered = []string{
	"namespaces",              // resources, namespaces
	"vault",                   // vault, vault-deployments
	"registrations",           // rows: cron, bus, workspace (instances, hosts); registrations
	"partition-namespaces",    // namespaces (.partitions/<escS>)
	"partition-vault",         // vault-partitions
	"partition-records",       // partitions (data/partitions/<TK>)
	"partition-registrations", // registrations; partitions
	"partition-logs",          // partitions (.xbin/partition/<TK>)
	"partition-mail",          // partitions (data/partitions/<TK>/<dep>/mail.db)
	"ledgers",                 // partitions; forgetLedgers
	"person-terminals",        // partitions (.xbin/term-part/<TK>), agent-history (.partitions)
	"consents",                // left in place: see above
	"personal-binds",          // left in place: see above
}

// noteHeld writes into the record what the later phases need of what is
// about to be held (D352): the backup keys by id (erased by the wipe, and
// hidden from the backups listing meanwhile), the encrypted volumes' held
// roots (their gocryptfs.conf destroyed first), the people whose
// partitions are held (each told, each may download theirs).
func (c *delCtx) noteHeld() {
	b, t := c.b, c.t
	c.rec.BackupKeys, c.rec.Volumes, c.rec.Partitions = nil, nil, nil
	for _, fs := range deleteStores {
		for _, rel := range fs.paths(b, t) {
			switch {
			case fs.name == "backup-keys":
				c.rec.BackupKeys = append(c.rec.BackupKeys, strings.TrimSuffix(filepath.Base(rel), ".json"))
			case strings.HasPrefix(rel, "data/resources-enc/"):
				c.rec.Volumes = append(c.rec.Volumes, t.heldAt(rel))
			}
		}
	}
	_ = b.eachPartitionRecord(t.Tile, func(_ partitionDirOf, rec partitionRecord) {
		if rec.User != "" && !slices.Contains(c.rec.Partitions, rec.User) {
			c.rec.Partitions = append(c.rec.Partitions, rec.User)
		}
	})
	slices.Sort(c.rec.Partitions)
}

// volumesFor has the volumes for the act whose ciphertext step s moves: never
// is one moved from under a live view, or to a place where one is.
func (c *delCtx) volumesFor(s *tiledelete.Step) error {
	key, ok := strings.CutPrefix(s.From, "data/resources-enc/")
	if !ok || s.Store != "resources" && s.Store != "namespaces" {
		return nil
	}
	return c.haveVolumes(key)
}
