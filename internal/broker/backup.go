package broker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	bolt "go.etcd.io/bbolt"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/backup"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/util"
)

// Per-component backup / archive (plans/lifecycle.md). xbind builds a
// self-describing tar of a component (source + its scope's resource data +
// terminal env layer) and streams it to the archiver tile bound to its
// `@archive` interface; the same path powers offload and scheduled backups.
// Restore reconstructs the component from the archive alone — no local metadata.

const archiveSlot = "@archive"

// archiveProvider resolves the archiver bound for a component: its own
// `@archive` override, else the workspace default (bindings["*"]["@archive"]).
func (b *Broker) archiveProvider(comp string) string {
	ws := b.Reg.Workspace()
	if p := ws.Bindings[comp][archiveSlot].First(); p != "" {
		return p
	}
	return ws.Bindings["*"][archiveSlot].First()
}

// backupKey is a component's stable archive key (also its restore identity is in
// the manifest, so DR can map keys→components by reading each archive).
func backupKey(comp string) string { return util.CompKey(comp) }

func (b *Broker) resourcesRoot(scope string) string {
	k, _ := scopeKeys(scope, util.MainDeployment) // main's keys: never an error
	return filepath.Join(b.Reg.Root, filepath.FromSlash(k.Plain))
}

// scopeDataKey is scope's data key in main, as the D118 refusals name it.
func scopeDataKey(scope string) string {
	k, _ := scopeKeys(scope, util.MainDeployment)
	return k.DirKey
}

func (b *Broker) termDir(comp string) string {
	return filepath.Join(b.Reg.Root, ".xbin", "term", util.CompKey(comp))
}

// --- build ------------------------------------------------------------------

// writeBackup streams a component's backup tar into bw. Scope (owner decision,
// LC-2): source + the scope's resource data (when the component roots its scope)
// + the terminal env layer. Excludes the env layer (rebuilt), logs, and vault.
// Its data is main's namespace, as main's code declares it, whichever
// deployment is the primary; archives lists the deployment archives written
// before it, which a tile with a record names in its manifest. A split
// archive (a sealed workspace's, schema 3; split non-nil) holds no data: it
// names the data archive written before it, if any (backup_seal.go). data is
// that of a plaintext workspace's archive, for a tile that roots its scope,
// else nil.
func (b *Broker) writeBackup(bw *backup.Writer, c *registry.Component, archives map[string]string, split *splitBackup, data *archiveData) error {
	scope, isRoot := b.Reg.Scope(c.Path)
	includes := []string{"source"}
	m := backup.Manifest{
		Component: c.Path, Scope: c.Path, ScopeRoot: isRoot,
		XBinVersion: b.Version, Created: time.Now().UTC().Format(time.RFC3339),
	}
	if split != nil {
		m.Schema, m.Data, m.BackupID = backup.SchemaSplit, split.data, split.id
	}
	if c.Sealed {
		// data alone: its code is the release's, it has no terminal layer,
		// and its data's format rides along for the restore (D227)
		includes, m.SealedData = nil, b.sealedDataFormat(c.Path)
	}
	switch {
	case data != nil:
		m.Resources = data.resources()
		includes = append(includes, "data")
	case isRoot:
		m.Resources = resourceTypes(b.mainDeclared(c.Path, scope).Resources)
		includes = append(includes, "data")
	default:
		m.Scope = c.Scope // data belongs to an ancestor scope; not this component's to hold
	}
	if _, err := os.Stat(b.termDir(c.Path)); err == nil && !c.Sealed {
		includes = append(includes, "term-env")
	}
	if jobs := b.cronJobsFor(c.Path); len(jobs) > 0 {
		m.CronJobs = jobs
	}
	for _, s := range b.bus.forComponent(c.Path) {
		if raw, err := json.Marshal(s); err == nil {
			m.BusSubs = append(m.BusSubs, raw)
		}
	}
	// A manager tile's sandbox definitions — never their state (§9).
	if h := b.tileSandboxes(); h != nil {
		if m.Sandboxes = h.Defs(c.Path); len(m.Sandboxes) > 0 {
			includes = append(includes, "sandboxes")
		}
	}
	m.Includes = includes
	dep := b.deploymentBackupFor(c.Path) // nil in the zero state (backup_deploy.go)
	dep.section(&m, archives)
	if err := bw.Manifest(m); err != nil {
		return err
	}
	if err := dep.write(bw); err != nil {
		return err
	}

	// Source subtree — skip reproducible/history dirs (git owns history). The
	// tile's dir is reached from the workspace without symlinks: a nested
	// tile lives in its parent's writable tree, which could swap it for a link.
	if !c.Sealed {
		if err := bw.TreeIn(backup.SourcePrefix, b.Reg.Root, c.Path, skipSource); err != nil {
			return err
		}
	}
	if data != nil {
		if err := b.writeData(bw, data); err != nil {
			return err
		}
	}
	// Terminal dev layer — without a VM terminal's disk image (vm/): a sparse
	// multi-GiB file, live while its VM runs (plans/vm-sandbox.md).
	if c.Sealed {
		return nil
	}
	if err := bw.Tree(backup.TermPrefix, b.termDir(c.Path), func(rel string) bool { return rel == "vm" }); err != nil {
		return err
	}
	return nil
}

func skipSource(rel string) bool {
	top := rel
	if i := strings.IndexByte(rel, '/'); i >= 0 {
		top = rel[:i]
	}
	// Keep .git — a component is its own repo now (history + remote travel with
	// the backup, so a restore is a full, re-pullable clone). Still drop
	// node_modules (reproducible) and .xbin (runtime layers).
	return top == "node_modules" || top == ".xbin"
}

func (b *Broker) cronJobsFor(comp string) []json.RawMessage {
	if b.cron == nil {
		return nil
	}
	b.cron.mu.Lock()
	defer b.cron.mu.Unlock()
	var out []json.RawMessage
	for _, j := range b.cron.jobs {
		if j.Component == comp {
			if raw, err := json.Marshal(j); err == nil {
				out = append(out, raw)
			}
		}
	}
	return out
}

// --- archiver dispatch ------------------------------------------------------

// archiveDo calls the archiver's API internally, as the owner (admin), routed
// through the proxy (so it spawns + streams like any element call). The request
// body streams (backups aren't buffered); the response is small for PUT/list and
// buffered for a version fetch (fine — restores are occasional).
func (b *Broker) archiveDo(method, provider, apiPath string, body io.Reader) (int, []byte, error) {
	return b.archiveCall(context.Background(), method, provider, apiPath, body, "")
}

// doBackup builds a component's tar and PUTs it to its archiver, returning the
// version the archiver assigned.
func (b *Broker) doBackup(comp string) (string, error) {
	v, _, err := b.backupTile(comp, false)
	return v, err
}

// backupTile archives comp (08-data §11.1): first the deployment archives —
// the primary's when it isn't main, and with every (an offload) each other
// deployment's whose namespace holds data — then, in a sealed workspace, the
// data archive of a scope root's main data (when its scope declares any
// resource), then the main archive, which lists them. It answers the main
// archive's version and the deployment archives'; a failed PUT fails it
// before anything later is written. It holds comp's backup lock
// (backup_prune.go).
func (b *Broker) backupTile(comp string, every bool) (string, map[string]string, error) {
	defer b.holdBackups(comp)()
	return b.backupTileHeld(comp, every)
}

// backupTileHeld is backupTile for a caller holding comp's backup lock. A
// data archive whose main archive fails stays: the archiver may have
// stored the main archive all the same, and a retention run deletes it
// when no kept main archive names it (pruneData).
func (b *Broker) backupTileHeld(comp string, every bool) (string, map[string]string, error) {
	v, archives, _, err := b.backupTileWith(comp, every)
	return v, archives, err
}

// backupTileWith is backupTileHeld, also answering what became of the
// tile's people's partitions: each is archived after the main archive,
// under a key of its own (backup_partition.go).
func (b *Broker) backupTileWith(comp string, every bool) (string, map[string]string, partitionBackups, error) {
	var parts partitionBackups
	c, ok := b.Reg.Component(comp)
	if !ok {
		return "", nil, parts, fmt.Errorf("no such component %q", comp)
	}
	if err := b.offloadedRefusal(comp); err != nil {
		return "", nil, parts, err
	}
	provider := b.archiveProvider(comp)
	if provider == "" {
		return "", nil, parts, fmt.Errorf("no archiver bound — set one: bx bind %q %s=<archiver> (or bind '*' for a default)", comp, archiveSlot)
	}
	split, err := b.sealing() // a sealed vault fails the backup before anything is written
	if err != nil {
		return "", nil, parts, err
	}
	if c.Sealed && !split {
		// as a person's partition: archived only sealed. A plain tar would
		// hand its data to the archiver tile, and could never be restored
		// (sealedRestoreGate).
		return "", nil, parts, errors.New(util.SealedRefusal(c.Path, "its data is archived only sealed, and this workspace has no vault barrier (plaintext-vault mode): nothing was archived"))
	}
	archives, err := b.putDeploymentArchives(c, provider, every)
	if err != nil {
		return "", nil, parts, err
	}
	var sp *splitBackup
	var data *archiveData
	if root, isRoot := b.Reg.Scope(comp); split {
		sp, err = b.putDataArchive(c, provider)
	} else if isRoot {
		if data, err = b.holdData(nsOf(comp, util.MainDeployment), b.mainDeclared(comp, root).Resources); err == nil {
			defer data.drop()
		}
	}
	if err != nil {
		return "", nil, parts, err
	}
	v, err := b.putArchive(provider, backupKey(comp), mainSeal(comp), func(bw *backup.Writer) error { return b.writeBackup(bw, c, archives, sp, data) })
	if err == nil && sp != nil && archiveVersion.MatchString(v) {
		b.noteDataRef(provider, comp, v, dataRefOf(sp.data))
	}
	if err == nil {
		parts = b.backupPartitions(c, provider, split)
	}
	return v, archives, parts, err
}

// offloadedRefusal is why an offloaded tile isn't backed up: its archives are
// the tile. One of what is left of it here would be the newest, which its
// restore takes, and retention would delete the others in time.
func (b *Broker) offloadedRefusal(comp string) error {
	if st := b.Reg.LifecycleState(comp); registry.IsOffloaded(st) {
		return nsErr(http.StatusConflict, deployments.KindPolicy, comp+" is "+st+": its last backup is all there is of it, and nothing newer to back up. Enable it first")
	}
	return nil
}

// restored is what a restore brought back: the archive's manifest, and the
// tile sandbox definitions it left out (by name and why).
type restored struct {
	backup.Manifest
	SandboxesSkipped []string
	DataErased       string // why a split archive's data isn't restored: its key was erased
	DataMissing      string // why it isn't: its data archive is gone, its key not erased
	Unreadable       string // what couldn't be read when it was backed up, and is lost in what was restored
}

// doRestore fetches a version's tar from the archiver and unpacks it. version ""
// means the latest. The tile's backend and its tile sandboxes are stopped
// first (their state is kept: a restore never touches it).
func (b *Broker) doRestore(comp, version string) (restored, error) {
	r, _, err := b.restoreTile(comp, version)
	return r, err
}

// restoreTile is doRestore, then the deployment archives the main archive
// lists, each into its deployment when that exists (listedRestore).
func (b *Broker) restoreTile(comp, version string) (restored, *listedRestore, error) {
	return b.restoreTileConfirmed(comp, version, "")
}

// restoreTileConfirmed is restoreTile of an archive that may predate the
// tile's last partition mode switch, which confirm must then name
// (preSwitchRestore, backup_partition_restore.go).
func (b *Broker) restoreTileConfirmed(comp, version, confirm string) (restored, *listedRestore, error) {
	provider := b.archiveProvider(comp)
	if provider == "" {
		return restored{}, nil, fmt.Errorf("no archiver bound for %q", comp)
	}
	if version == "" {
		version = "latest"
	}
	body, err := b.fetchArchive(context.Background(), provider, backupKey(comp), version)
	if err != nil {
		return restored{}, nil, err
	}
	// Both archives are opened — a sealed one authenticated whole — before
	// anything stops or is written.
	br, err := b.openArchive(body)
	if err != nil {
		return restored{}, nil, err
	}
	if err := b.sealedArchiveRefusal(comp, br.M); err != nil { // newer data than this release reads (D227)
		return restored{Manifest: br.M}, nil, err
	}
	if err := b.preSwitchRestore(comp, br.M, util.MainDeployment, confirm); err != nil {
		return restored{Manifest: br.M}, nil, err
	}
	var data *backup.Reader
	var gone error
	if br.M.Data != nil && !br.M.DataArchive() {
		if data, gone, err = b.openDataArchive(provider, comp, br.M); err != nil {
			return restored{Manifest: br.M}, nil, err
		}
	}
	m, err := b.restoreFrom(comp, br, data, b.deploymentStateRestorer(), func() {
		// past every refusal decided before the members are read (the
		// names claimed): a refused restore leaves the live tile running
		b.StopBackendSafe(comp)
		b.stopTileSandboxes(comp, "its tile was restored from a backup: stopped, state kept")
	})
	if err != nil {
		return restored{Manifest: m}, nil, err
	}
	r := restored{Manifest: m, SandboxesSkipped: b.restoreSandboxes(m), Unreadable: lostWords(br.Lost, false)}
	if data != nil {
		r.Unreadable = lostWords(data.Lost, false)
	}
	if r.Unreadable != "" {
		slog.Warn("restore: the backup lacks what couldn't be read when it was made", "component", comp, "what", r.Unreadable)
	}
	if b.ImportChecker != nil {
		b.ImportChecker.Kick() // a record the restore put back may hold an import: its checks are scheduled now
	}
	if gone != nil {
		why := gone.Error() + ": its source and terminal layer were restored, its data wasn't"
		if errors.As(gone, new(erasedError)) {
			r.DataErased = why
		} else {
			r.DataMissing = why
		}
		r.Includes = slices.DeleteFunc(slices.Clone(r.Includes), func(p string) bool { return p == "data" })
		slog.Warn("restore: the archive's data is erased or missing; source and terminal layer restored", "component", comp, "why", gone)
	}
	if m.Deployments == nil || len(m.Deployments.Archives) == 0 {
		return r, nil, nil
	}
	listed := b.restoreListed(comp, m.Deployments.Archives) // judged with main (preSwitchRestore)
	r.Unreadable = strings.Join(slices.DeleteFunc(append([]string{r.Unreadable}, listed.unreadable...), func(s string) bool { return s == "" }), "; ")
	return r, listed, nil
}

// restoreSandboxes merges a restored tile's sandbox definitions by uid
// (§9); what it skipped is logged and answered.
func (b *Broker) restoreSandboxes(m backup.Manifest) []string {
	h := b.tileSandboxes()
	if h == nil || len(m.Sandboxes) == 0 {
		return nil
	}
	skipped := h.RestoreDefs(m.Component, m.Sandboxes)
	for _, s := range skipped {
		slog.Warn("restore: a tile sandbox definition was left out", "component", m.Component, "sandbox", s)
	}
	return skipped
}

func (b *Broker) StopBackendSafe(comp string) {
	if b.StopBackend != nil {
		b.StopBackend(comp)
	}
}

// --- offload (backup, then free local bytes) --------------------------------

// offload archives a component, then removes its local data (and, when full,
// its source + terminal env layer). It NEVER removes anything before the archive
// PUT is confirmed. full=false keeps source + term-env (LC-1: two depths).
// Every deployment stops, and every data namespace of comp's deployments is
// archived before anything is removed (08-data §11.5); beyond main only the kv
// files go, which a deployment archive holds whole. Nothing is written in
// between: what was said to be stored would be in no archive, and gone. So the
// offload goes as an act does (volumeacts.go), behind the tile's backup lock:
// flag, stop, write gate, and all of them until it is over.
//
// full takes the terminal layer out of use first (HoldTermEnv: its sessions
// killed, the layer held so none mounts it until the offload is done) — a
// session that won't let go fails the offload there, after the archive, with
// nothing removed — then removes it in a confined run (removeTree, WP-9b). A
// layer that removal leaves behind is replaced whole by the restore.
//
// archived is called once everything is at the archiver, before the first byte
// goes: the tile is marked as offloaded then. One that xbind was stopped in the
// middle of is restored whole when it is enabled, and never backed up as what is
// left of it.
func (b *Broker) offload(comp string, full bool, archived func() error) error {
	if err := cmpErr(b.partitionOffloadCheck(comp), b.sandboxOffloadCheck(comp)); err != nil { // partitioned tiles (partitionops.go)
		return err // nothing archived, nothing stopped (tilesbx_hooks.go)
	}
	const act = "an offload"
	if _, err := b.takeBackups(act, comp); err != nil {
		return err
	}
	defer b.backupLock(comp).backs()()
	ids := b.offloadedNS(comp)
	for _, id := range ids {
		release, err := b.holdNS(id, nsCopied) // (as a copy that is made: its own backup reads it)
		if err != nil {
			return err
		}
		defer release()
	}
	b.StopBackendSafe(comp)
	written, err := b.gates(act, ids...)
	if err != nil {
		return err
	}
	defer written()
	_, versions, err := b.backupTileHeld(comp, true)
	if err != nil {
		return fmt.Errorf("archive before offload failed (nothing removed): %w", err)
	}
	if full && b.HoldTermEnv != nil {
		release, err := b.HoldTermEnv(comp)
		if err != nil {
			return fmt.Errorf("archived, but its terminal layer is still in use (nothing removed): %w", err)
		}
		defer release()
	}
	if err := archived(); err != nil {
		return err
	}
	if err := b.removeScopeData(comp); err != nil {
		return err
	}
	if err := b.dropNamespaceKV(comp, versions); err != nil {
		return err
	}
	if full {
		if err := b.removeTree(b.termDir(comp)); err != nil { // bind-ok: termDir is .xbin/term/<CompKey>, the tile's terminal layer: an entry xbind made in a directory no sandbox has (a session writes inside its upper)
			slog.Warn("offload: removing the terminal layer", "component", comp, "err", err)
		}
		if err := b.removeSourceBulk(comp); err != nil {
			return err
		}
	}
	return nil
}

// removeScopeData deletes a component's resource data (only if it roots its
// scope) — the sqlite/blob files and the kv buckets.
func (b *Broker) removeScopeData(comp string) error {
	scope, isRoot := b.Reg.Scope(comp)
	if !isRoot {
		return nil
	}
	scope = b.mainDeclared(comp, scope)
	if db, _ := b.scopeKV(comp, util.MainDeployment, false); db != nil { // main's: data/kv.db
		_ = db.Update(func(tx *bolt.Tx) error {
			for name, res := range scope.Resources {
				if k, err := b.resKeys(resTarget{Scope: comp, Name: name}, util.MainDeployment); err == nil && res.Type == "kv" {
					_ = tx.DeleteBucket([]byte(k.Bucket))
				}
			}
			return nil
		})
	}
	if !b.Reg.HoldsScopeKey(comp) {
		return nil // data/resources/<key> belongs to the scope that holds the key (D118)
	}
	return os.RemoveAll(b.resourcesRoot(comp))
}

// removeSourceBulk clears a component's source subtree but keeps a stub
// (xbin.json + scope.json) so it stays listed and restorable (offloaded-full).
// The tile's dir is reached without symlinks and cleared through an os.Root,
// so a link planted in place of it (a nested tile's parent can) never turns
// the clearing onto whatever the link points at.
func (b *Broker) removeSourceBulk(comp string) error {
	if _, ok := b.Reg.Component(comp); !ok {
		return nil
	}
	r, err := fsutil.OpenRootIn(b.Reg.Root, comp)
	if err != nil {
		return err
	}
	defer r.Close()
	d, err := r.Open(".")
	if err != nil {
		return err
	}
	names, err := d.Readdirnames(-1)
	d.Close()
	if err != nil {
		return err
	}
	keep := map[string]bool{"xbin.json": true, "scope.json": true}
	for _, name := range names {
		if keep[name] {
			continue
		}
		if err := r.RemoveAll(name); err != nil {
			return err
		}
	}
	return nil
}

// --- API --------------------------------------------------------------------

func (b *Broker) apiBackupNow(w http.ResponseWriter, r *http.Request) {
	if !b.requireAdmin(w, r) {
		return
	}
	var body struct{ Component string }
	if err := server.DecodeJSON(r, &body); err != nil || body.Component == "" {
		server.WriteError(w, http.StatusBadRequest, "need {component}")
		return
	}
	release := b.holdBackups(body.Component)
	version, _, parts, err := b.backupTileWith(body.Component, false)
	release()
	if err != nil {
		code := http.StatusBadGateway
		if no := (*deployments.Error)(nil); errors.As(err, &no) {
			code = no.Status // an act has the data: 409
		}
		server.WriteError(w, code, err.Error())
		return
	}
	out := map[string]any{"ok": "true", "version": version}
	if parts.any() {
		out["partitions"] = parts
	}
	if lacks := b.lacking(body.Component); len(lacks) > 0 {
		out["unreadable"] = lacks
	}
	server.WriteJSON(w, http.StatusOK, out)
}

func (b *Broker) apiBackupList(w http.ResponseWriter, r *http.Request) {
	if !b.requireAdmin(w, r) {
		return
	}
	comp := r.URL.Query().Get("component")
	if comp != "" && !b.nameHeldRefusal(w, auth.PrincipalOf(r), comp) { // its archive key is another tile's (tilenames.go)
		return
	}
	provider := b.archiveProvider(comp)
	if comp == "" || provider == "" {
		server.WriteJSON(w, http.StatusOK, map[string]any{"versions": []any{}, "archiver": provider})
		return
	}
	code, body, err := b.archiveDo("GET", provider, "/archive/"+backupKey(comp)+"/versions", nil)
	if err != nil || code >= 400 {
		server.WriteError(w, http.StatusBadGateway, "archiver: "+firstLine(string(body)))
		return
	}
	body = hideHeldVersions(body, b.heldBackupKeys()) // a deleted tile's archives are no one's to list (D351)
	var doc map[string]json.RawMessage
	var vs []json.RawMessage
	if json.Unmarshal(body, &doc) == nil && json.Unmarshal(doc["versions"], &vs) == nil && b.markIncomplete(comp, backupKey(comp), vs) {
		doc["versions"], _ = json.Marshal(vs)
		body, _ = json.Marshal(doc)
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body) // pass the archiver's version list through
}

// hideHeldVersions drops from an archiver's version list every version
// sealed under a backup key a deleted tile's record holds — the archives of
// a tile deleted from this path, which a new tile there must not list or
// restore — and says how many went (hidden). A list with none of them is
// passed through as it came.
func hideHeldVersions(body []byte, held map[string]bool) []byte {
	if len(held) == 0 {
		return body
	}
	var doc map[string]json.RawMessage
	var vs []map[string]any
	if json.Unmarshal(body, &doc) != nil || json.Unmarshal(doc["versions"], &vs) != nil {
		return body
	}
	kept := vs[:0]
	n := 0
	for _, v := range vs {
		if id, _ := v["subkey"].(string); id != "" && held[id] {
			n++
			continue
		}
		kept = append(kept, v)
	}
	if n == 0 {
		return body
	}
	doc["versions"], _ = json.Marshal(kept)
	doc["hidden"], _ = json.Marshal(n)
	out, err := json.Marshal(doc)
	if err != nil {
		return body
	}
	return out
}

func (b *Broker) apiRestore(w http.ResponseWriter, r *http.Request) {
	if !b.requireAdmin(w, r) {
		return
	}
	var body struct{ Component, Version, File, Confirm string }
	if err := server.DecodeJSON(r, &body); err != nil || body.Component == "" {
		server.WriteError(w, http.StatusBadRequest, "need {component, version?, file?, confirm?}")
		return
	}
	if !b.nameHeldRefusal(w, auth.PrincipalOf(r), body.Component) { // its archive key and stores are another tile's (tilenames.go)
		return
	}
	// A tile deleted from this path, with no tile there since, comes back
	// from its holding area, which is newer than any backup (D351).
	if comp := strings.Trim(body.Component, "/"); body.File == "" {
		if _, there := b.Reg.Component(comp); !there {
			if recs := b.deletedRecordsFor(comp); len(recs) > 0 {
				server.WriteError(w, http.StatusConflict, comp+" was deleted and is held until its wipe (record "+recs[0].ID+
					"): restore it from the deleted tiles (POST /tiles/deleted/"+recs[0].ID+"/restore) — what is held is newer than any backup", tileDeleteDocs)
				return
			}
		}
	}
	// Restore a single file: stream it back without touching live state.
	// xbind extracts it (an archiver can't read a sealed archive).
	if body.File != "" && util.SealedPath(strings.Trim(body.Component, "/")) {
		// its archive is its data, which only the component reads (D227):
		// an admin restores it whole, and never reads a file out of it
		server.WriteError(w, http.StatusBadRequest, server.SealedRefusal(strings.Trim(body.Component, "/"), "its backup is restored whole; a file is never read out of it"), server.SealedDocs)
		return
	}
	if body.File != "" {
		ver := body.Version
		if ver == "" {
			ver = "latest"
		}
		data, lacks, code, err := b.extractMember(body.Component, ver, body.File)
		if err != nil {
			if !sealedRefused(w, err) {
				server.WriteError(w, code, err.Error())
			}
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		if lacks != "" {
			w.Header().Set("X-XBin-Unreadable", lacks)
		}
		_, _ = w.Write(data)
		return
	}
	m, listed, err := b.restoreTileConfirmed(body.Component, body.Version, body.Confirm)
	var pre preSwitchError
	if errors.As(err, &pre) { // it predates the tile's partition mode switch: confirm names it
		server.WriteJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "docs": "/docs/partitions.md", "switch": pre.answer()})
		return
	}
	if sealedRefused(w, err) {
		return
	}
	var refused *restoreRefused
	if errors.As(err, &refused) {
		server.WriteError(w, http.StatusConflict, err.Error(), tileNamesDocs)
		return
	}
	if err != nil {
		server.WriteError(w, restoreStatus(err), err.Error())
		return
	}
	// A restored component is enabled + rescanned/provisioned.
	_ = b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) { delete(ws.Lifecycle, m.Component) })
	_ = b.Reg.Rescan()
	b.Provision()
	if b.OnStructureChange != nil {
		b.OnStructureChange()
	}
	out := map[string]any{"ok": true, "component": m.Component, "restored": m.Includes}
	if listed != nil { // the deployment archives the main archive lists: restored, or why not
		out["deployments"] = listed
	}
	m.answer(out)
	server.WriteJSON(w, http.StatusOK, out)
}

// restoreStatus is the status of a restore that failed: 409 while somebody else
// is at the tile's data, else 502.
func restoreStatus(err error) int {
	if no := (*deployments.Error)(nil); errors.As(err, &no) {
		return no.Status
	}
	return http.StatusBadGateway
}

// answer adds what a restore left out to its answer: sandboxesSkipped,
// dataErased, dataMissing, unreadable (POST /restore, POST /lifecycle's
// enable).
func (r restored) answer(out map[string]any) {
	if len(r.SandboxesSkipped) > 0 {
		out["sandboxesSkipped"] = r.SandboxesSkipped
	}
	if r.DataErased != "" {
		out["dataErased"] = r.DataErased
	}
	if r.DataMissing != "" {
		out["dataMissing"] = r.DataMissing
	}
	if r.Unreadable != "" {
		out["unreadable"] = r.Unreadable
	}
}
