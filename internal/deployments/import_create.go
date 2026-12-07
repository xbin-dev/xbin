package deployments

// import_create.go — creating an imported tile (D288): the plane's half of
// POST /imports, which the broker calls once its creation checks passed, the
// tile's directory is made and claimed, the path's old deployment state is
// reset and the new tile's owner is assigned.
//
// An empty directory is no tile. It becomes one when a record says its
// primary is pinned and that checkpoint's code is prepared, which is what
// the registry's scan asks (PinnedPrimary). So the order is Boot's: the
// store and the version's checkpoint first (RecordImport, which makes the
// store), then the code read from its materialized tree — where a backend on
// a host without isolation is refused, from the checkpoint's own manifest,
// since no registry component exists yet to ask — then the record, written
// with `import` and main pinned in one commit over the zero state, the view
// repository, and the rescan that registers the tile. The record takes the
// tile's owner ref as the owner store has it at that commit: the owner is
// assigned before, or the record would read as another tile's.
//
// Nothing has started when CreateImport returns: the broker checks what only
// a registered tile shows (its uses resolve), provisions, and then calls
// Start, which runs the first deploy — a backend is built and started from
// the checkpoint, a static tile's is already what it serves. Undo, until
// Start, removes everything this made.

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/checkpoint"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/util"
)

// importer is the checkpoint store's import feed: *checkpoint.Store's
// RecordImport, through storeAdapter; a fake in tests.
type importer interface {
	RecordImport(ctx context.Context, req checkpoint.ImportRequest) (checkpoint.Result, error)
}

func (a storeAdapter) RecordImport(ctx context.Context, req checkpoint.ImportRequest) (checkpoint.Result, error) {
	return a.s.RecordImport(ctx, req)
}

// storeRemover removes a tile's whole store, the undo of a creation that
// made it: *checkpoint.Store's Remove.
type storeRemover interface {
	RemoveStore(ctx context.Context, tile string) error
}

func (a storeAdapter) RemoveStore(ctx context.Context, tile string) error {
	return a.s.Remove(ctx, tile)
}

// NewImport is an imported tile to create.
type NewImport struct {
	Tile    string
	Source  gitsrc.Source  // the source, made exact: spec, address, folder, what it follows
	Policy  ImportPolicy   // the tile's own update policy; empty fields take the workspace's
	Fetched gitsrc.Fetched // the version to start on, fetched into Stage
	Stage   gitsrc.Stage
	By      string // who imports it: the person's ref, or "owner"
	Via     string // the principal's Via, for the deploy log
}

// CreatedImport is an imported tile CreateImport made, not yet started.
type CreatedImport struct {
	ImportedTile
	Checkpoint string // the checkpoint main is pinned to, as answers name it: c:…
	Deploy     int64  // the first deploy's id

	once        sync.Once
	start, undo func()
}

// Start runs the tile's first deploy: its backend is built and started from
// the checkpoint in the background (a failed build leaves main marked
// failed, which a restart retries); a static tile serves from now on.
func (c *CreatedImport) Start() { c.once.Do(c.start) }

// Undo removes everything CreateImport made — the record, the checkpoint
// store when this creation made it (else the checkpoint alone), the
// materialized tree, the view repository, the journal — and rescans, so the
// directory is no tile again. Nothing once Start ran.
func (c *CreatedImport) Undo() { c.once.Do(c.undo) }

// ImportIsolationMsg refuses importing a tile with a backend on a host that
// runs nothing isolated (D119h): a pinned backend never starts there.
const ImportIsolationMsg = "This tile has a backend, and this host doesn't run tiles isolated, so it can't be imported here. Its pages alone could be; ask the host's admin to start xbind with --isolate."

// CreateImport makes the empty directory at n.Tile an imported tile pinned
// to n.Fetched (the header says in what order, and why). It refuses, having
// removed what it made: a tree the store's admission refuses (the caps, a
// submodule), a tree that isn't a tile or whose xbin.json doesn't parse
// (400), a backend on a host without isolation (409), a path that already
// has a deployment record (409), and everything while tile deployments are
// switched off (409). The caller holds the creation of the path.
func (p *Plane) CreateImport(ctx context.Context, n NewImport) (*CreatedImport, error) {
	tile, by := n.Tile, cmp.Or(n.By, "owner")
	switch {
	case p.idx == nil:
		return nil, &Error{Status: http.StatusInternalServerError, Msg: "deployments: the plane isn't booted"}
	case util.SealedPath(tile):
		return nil, errSealed(tile)
	}
	if err := p.closedImports("importing a tile"); err != nil {
		return nil, err
	}
	if err := stageErr(tile, n.Stage); err != nil {
		return nil, err
	}
	unlock := p.locks.lock(tile)
	defer unlock()
	if f := p.Lookup(tile); f.State != RecordNone {
		return nil, &Error{Status: http.StatusConflict, Kind: KindState, Msg: tile + " already has a deployment record: an import starts from none"}
	}
	im := &ImportRecord{Source: n.Source, Policy: n.Policy, Current: p.versionOf(n.Fetched, by)}
	if err := im.checkImport(); err != nil {
		return nil, badRequest(err.Error())
	}

	hadStore := p.store().Exists(tile)
	res, err := p.recordVersion(ctx, tile, n.Source, n.Fetched, n.Stage, by, true)
	if err != nil {
		return nil, opError(tile, err)
	}
	tree := res.Hash
	// dropCode takes back the checkpoint: the whole store when this creation
	// made it, else that checkpoint alone, when it is new to a store a
	// removed tile left at the path.
	dropCode := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		rm, canRemove := p.store().(storeRemover)
		pg, canPurge := p.store().(purger)
		switch {
		case !hadStore && canRemove:
			if err := rm.RemoveStore(ctx, tile); err != nil {
				warn("removing a refused import's checkpoint store", tile, err)
			}
		case res.New && canPurge:
			if _, err := pg.Purge(ctx, tile, tree, nil); err != nil {
				warn("removing a refused import's checkpoint", tile, err)
			}
		}
		if hadStore {
			root := filepath.Join(p.Root, ".xbin", "deploy", util.TileKey(tile), tree)
			_ = os.RemoveAll(root) // the tree this creation materialized: xbind's own
		}
	}
	fail := func(err error) (*CreatedImport, error) {
		p.prep.drop(tile)
		dropCode()
		return nil, err
	}

	pc, err := p.readCode(tile, tree)
	if err != nil {
		return fail(opError(tile, err))
	}
	if why := notATile(pc, p.treeHas(tile, tree, "xbin.json")); why != "" {
		return fail(badRequest(n.Source.Spec + " " + why))
	}
	if (&registry.Component{Manifest: pc.Manifest}).HasBackend() && !p.isIsolated() {
		return fail(&Error{Status: http.StatusConflict, Kind: KindPolicy, Msg: ImportIsolationMsg})
	}
	p.prep.put(tile, preparation{tree: tree, pc: pc})

	g := Grant{P: auth.Principal{Owner: true, Via: "xbind"}, Op: OpImportManage, system: true}
	a := &attempt{Deployment: util.MainDeployment, How: checkpoint.HowImport, Tree: tree, Feed: checkpoint.FeedImport,
		By: by, Via: n.Via, Pointer: pointerRequest, Ran: ranOf(n.Source, n.Fetched)}
	if err := p.accept(ctx, tile, ZeroRecord(tile), a); err != nil {
		return fail(opError(tile, err))
	}
	at := p.stamp()
	rec, err := p.idx.commit(tile, 0, func(r *Record) error {
		m := r.Deployments[util.MainDeployment]
		m.Checkpoint, m.Created, m.By = &tree, at, by
		r.LiveReload, r.LastLiveReload, r.LiveReloadSince = "", "", &Stamp{At: at, By: by}
		r.Import = im
		r.NextDeploy = max(r.NextDeploy, a.ID+1)
		return nil
	})
	if err != nil {
		p.forget(tile) // the attempt never happened
		return fail(opError(tile, err))
	}
	g.Subject = subjectFrom(tile, util.MainDeployment, rec)
	a.g = g
	p.syncJournal(tile) // the journal appears with the record
	p.syncView(ctx, tile, rec)
	if p.Reg != nil {
		if err := p.Reg.Rescan(); err != nil { // the directory is a tile from here on
			warn("rescanning for a new import", tile, err)
		}
	}
	out := &CreatedImport{ImportedTile: importedTile(rec), Checkpoint: p.shortOf(ctx, tile, tree), Deploy: a.ID}
	out.undo = func() {
		unlock := p.locks.lock(tile)
		defer unlock()
		if err := p.idx.remove(tile, -1); err != nil {
			warn("removing a refused import's record", tile, err)
		}
		if err := p.dropDerived(tile); err != nil {
			warn("removing a refused import's state", tile, err)
		}
		dropCode()
		if p.Reg != nil {
			_ = p.Reg.Rescan()
		}
	}
	out.start = func() {
		c, ok := p.component(tile)
		if !ok { // gone since the rescan: nothing to start, and the attempt ends
			p.finish(a, resultCancelled, fmt.Errorf("%s is no longer a tile", tile))
			return
		}
		p.startAttempt(&op{g: g, tile: tile, c: c, rec: rec, by: by}, a)
		p.PublishImport(tile, ImportOpImported, map[string]any{"by": by, "deploy": a.ID, "version": rec.Import.Current.Version})
	}
	return out, nil
}

// notATile says why the code pc — whose tree has an xbin.json or not — can't
// be a tile, completing "<source> …"; "" when it can.
func notATile(pc *registry.PinnedCode, hasManifest bool) string {
	switch {
	case pc.ManifestErr != "":
		return "can't be imported: its xbin.json doesn't parse."
	case !hasManifest && !pc.HasIndex:
		return "isn't a tile: it has no xbin.json or index.html."
	}
	return ""
}

// treeHas reports whether tile's materialized checkpoint tree holds a
// regular file name at its top: an Lstat in xbind's own .xbin/deploy, never
// a following call.
func (p *Plane) treeHas(tile, tree, name string) bool {
	root, err := p.store().Materialize(tile, tree)
	if err != nil {
		return false
	}
	fi, err := os.Lstat(filepath.Join(root, name))
	return err == nil && fi.Mode().IsRegular()
}

// recordVersion records the version f, fetched into st, as a checkpoint of
// tile (feed import), with the facts of src it came from. create lets it
// make the tile's store: only a new import does.
func (p *Plane) recordVersion(ctx context.Context, tile string, src gitsrc.Source, f gitsrc.Fetched, st gitsrc.Stage, by string, create bool) (checkpoint.Result, error) {
	im, ok := p.store().(importer)
	if !ok {
		return checkpoint.Result{}, &Error{Status: http.StatusNotImplemented, Msg: "recording an import isn't available in this build of xbind"}
	}
	if !fullTreeID(f.Tree) || !fullTreeID(f.Commit) {
		return checkpoint.Result{}, badRequest(fmt.Sprintf("%s: the fetched version names no full commit and tree (%q, %q)", tile, f.Commit, f.Tree))
	}
	req := checkpoint.ImportRequest{Tile: tile, Stage: st.Dir, Ref: cmp.Or(f.Ref, gitsrc.RefNext), Tree: f.Tree, By: by, Create: create,
		ImportFacts: *ranOf(src, f)}
	return im.RecordImport(ctx, req)
}

// ranOf is the version f, fetched from src, as its checkpoint keeps it and
// as the deploy-log entry of the attempt that installs it names it
// (attempt.Ran).
func ranOf(src gitsrc.Source, f gitsrc.Fetched) *checkpoint.ImportFacts {
	out := &checkpoint.ImportFacts{Source: src.Spec, Commit: f.Commit, Folder: src.Folder, Tag: f.Tag, Subject: f.Subject}
	if t, err := time.Parse(time.RFC3339, f.Committed); err == nil {
		out.Committed = t
	}
	return out
}
