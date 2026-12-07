package deployments

// imports.go — imported tiles in the plane (D288): which tiles are imported,
// the changes to an import that aren't installs (its policy, what it
// follows, a hold; stop following), what is kept beside the record and goes
// with it, and the `imports` event. Creating one is import_create.go;
// installing a version import_install.go; the lock authz_import.go.
//
// The record's `import` field is the whole truth about what a tile is. What
// the update checker last saw (internal/imports) and the stage its fetches
// land in (internal/gitsrc) are kept beside it and are derived: losing them
// delays an update, nothing more. They go where the record goes — a
// creation at the path, stop following — through ImportGone, then by their
// paths, which this file names for every track.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/util"
)

// ImportHooks are what imported tiles ask of the rest of xbind; Plane embeds
// them, and nil answers as a workspace without imports.
type ImportHooks struct {
	// MissingUses names, in sentences, the targets among uses that exist
	// nowhere in the workspace — a resource in no scope, a tile that isn't
	// installed — for code of tile whose own scope.json is scope (nil: none):
	// the broker's. A version that uses one waits for a person (ImportReview).
	// nil: none is checked.
	MissingUses func(tile string, uses []registry.Use, scope *registry.ScopeManifest) []string
	// ImportGone tells the update checker that the import at tile is gone —
	// it stopped following, or a tile is being created at its path — so it
	// forgets what it holds for the tile (its alert, its timers). The state
	// file and the stage are the plane's to remove, or to set aside while
	// the creation can still be refused: a refused one puts them back with
	// the record, without a call, and the checker finds the record again at
	// its next pass. nil: nothing to tell.
	ImportGone func(tile string)
}

// ImportStage is tile's stage, the bare repository its fetches land in:
// <root>/.xbin/imports/<TileKey>.git. It is kept between updates and may be
// gone at any time (a creation at the path, a purge): a fetch makes it again.
func ImportStage(root, tile string) gitsrc.Stage {
	return gitsrc.Stage{Dir: filepath.Join(root, ".xbin", "imports", util.TileKey(tile)+".git")}
}

// ImportStatePath is where the update checker keeps what it last saw of
// tile's source: <root>/data/imports/<TileKey>.json.
func ImportStatePath(root, tile string) string {
	return filepath.Join(root, "data", "imports", util.TileKey(tile)+".json")
}

// Imports lists every tile an active record says is imported, by path: the
// registered ones. A record whose tile is gone (its directory was removed)
// is a leftover of the path, and nothing is checked or installed for it. An
// in-memory read: nothing of the workspace is walked.
func (p *Plane) Imports() []ImportedTile {
	var out []ImportedTile
	for _, tile := range p.boundTiles() {
		if it, ok := p.ImportOf(tile); ok {
			out = append(out, it)
		}
	}
	return out
}

// ImportOf is tile's import, when an active record says it has one. The
// answer is a copy.
func (p *Plane) ImportOf(tile string) (ImportedTile, bool) {
	rec, _ := p.record(tile)
	if rec == nil || rec.Import == nil {
		return ImportedTile{}, false
	}
	if _, registered := p.component(tile); !registered && p.Reg != nil {
		return ImportedTile{}, false
	}
	return importedTile(rec), true
}

func importedTile(rec *Record) ImportedTile {
	return ImportedTile{Tile: rec.Tile, Seq: rec.Seq, Import: *rec.Import.clone()}
}

// ImportBrief is /components' word on an imported tile.
type ImportBrief struct {
	Spec    string `json:"spec"`
	Version string `json:"version"`        // the tag, or the commit's first seven digits
	Held    bool   `json:"held,omitempty"` // updates are held
}

// ImportSummary answers /components' import entry for tile; ok only for an
// imported tile. The same for every caller who sees the row.
func (p *Plane) ImportSummary(tile string) (ImportBrief, bool) {
	rec, _ := p.record(tile)
	if rec == nil || rec.Import == nil {
		return ImportBrief{}, false
	}
	im := rec.Import
	return ImportBrief{Spec: im.Spec, Version: VersionName(im.Current.Version), Held: im.Hold != nil}, true
}

// UnfilledRoot is the materialized tree of the version main runs, for an
// imported tile whose work tree was never filled: where its files are read
// from, read-only. spec is the source's, for the reader's words. ok false
// for every other tile.
func (p *Plane) UnfilledRoot(tile string) (root, spec, version string, ok bool, err error) {
	rec, _ := p.record(tile)
	if rec == nil || rec.Import == nil || rec.Import.filled() {
		return "", "", "", false, nil
	}
	d := rec.Deployments[rec.Primary]
	if d == nil || d.Checkpoint == nil {
		return "", "", "", false, nil
	}
	root, err = p.store().Materialize(tile, *d.Checkpoint)
	return root, rec.Import.Spec, VersionName(rec.Import.Current.Version), true, err
}

// SetImport changes tile's import under the record's compare-and-set: its
// policy, what it follows, a hold or its end. change edits a copy; the
// source's place (spec, address, folder), the version it runs and the
// seeding aren't its to move — an install moves the version — and the result
// must be one this xbind understands (400 otherwise). Every committed change
// moves the record's seq, so a reviewed operation that read the record
// before it answers 409 and is retried on what the record says now. The
// caller judged who asks (MayManageImport).
func (p *Plane) SetImport(ctx context.Context, tile, by string, change func(*ImportRecord) error) (ImportedTile, error) {
	if p.idx == nil {
		return ImportedTile{}, &Error{Status: http.StatusInternalServerError, Msg: "deployments: the plane isn't booted"}
	}
	rec, err := p.idx.commit(tile, -1, func(r *Record) error {
		if r.Import == nil {
			return notImported(tile)
		}
		before := r.Import.clone()
		if err := change(r.Import); err != nil {
			return err
		}
		im := r.Import
		if im == nil {
			return badRequest("a change of settings can't end the import: stop following does")
		}
		if im.Spec != before.Spec || im.URL != before.URL || im.Folder != before.Folder || im.Current != before.Current ||
			!sameSeeding(im.Seeded, before.Seeded) || !slices.Equal(im.MovedFrom, before.MovedFrom) { // (movedFrom: MoveImport's alone)
			return badRequest("a change of settings can't move the import's source, the version it runs or its work tree's seeding")
		}
		if err := im.checkImport(); err != nil {
			return badRequest(err.Error())
		}
		if sameJSON(im, before) {
			return errNoChange
		}
		return nil
	})
	switch {
	case errors.Is(err, errNoChange):
		it, _ := p.ImportOf(tile)
		return it, nil
	case err != nil:
		return ImportedTile{}, opError(tile, err)
	}
	p.publishRecord(tile, rec, by, []string{"import"})
	return importedTile(rec), nil
}

func sameSeeding(a, b *ImportSeeding) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}

func sameJSON(a, b any) bool {
	x, err1 := json.Marshal(a)
	y, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && string(x) == string(y)
}

// DetachImport ends tile's import (stop following): the record loses its
// `import` field and nothing else, so main stays pinned to the checkpoint it
// runs and the tile is, from then on, a tile like any other whose main is
// pinned — the lock is gone with the field. An install in flight no longer
// lands. What was kept beside the record goes (dropImportLeft), with the
// import's head in the store (import/main is an imported tile's), and the
// registry composes the tile as it now stands. The caller judged who asks
// (MayManageImport).
//
// A tile needs files to be one anybody edits: an import whose directory was
// never filled is filled first, from the version main runs (import_seed.go),
// and a directory that holds somebody's files refuses the detach, naming
// them (409, refusal not-empty), with the import as it was.
func (p *Plane) DetachImport(ctx context.Context, tile, by string) error {
	if p.idx == nil {
		return &Error{Status: http.StatusInternalServerError, Msg: "deployments: the plane isn't booted"}
	}
	unlock := p.locks.lock(tile)
	if cur, _ := p.record(tile); cur != nil && cur.Import != nil && !cur.Import.filled() {
		if _, err := p.fillForDetach(ctx, tile, cur, by); err != nil {
			unlock()
			return err
		}
	}
	rec, err := p.idx.commit(tile, -1, func(r *Record) error {
		if r.Import == nil {
			return notImported(tile)
		}
		r.Import = nil
		return nil
	})
	if err != nil {
		unlock()
		return opError(tile, err)
	}
	p.cancelWaiting(tile, rec.Primary, "cancelled: "+tile+" stopped following its source")
	p.dropImportHead(ctx, tile)
	p.syncView(ctx, tile, rec) // without import/main from here on
	unlock()
	p.publishRecord(tile, rec, by, []string{"import"})
	p.PublishImport(tile, "detached", map[string]any{"by": by})
	p.dropImportLeft(tile)
	p.primaryCodeMoved() // the tile-level fields are the work tree's again
	return nil
}

// dropImportLeft removes what is kept beside tile's record for its import:
// the update checker's state (told first, so it forgets its own) and the
// stage. Both are xbind's own files, under data/ and .xbin/. For a path
// whose record is already gone this still tells the checker and removes
// what is there: a state file or a stage nothing governs.
func (p *Plane) dropImportLeft(tile string) {
	if p.Root == "" {
		return
	}
	p.importGone(tile)
	if err := os.Remove(ImportStatePath(p.Root, tile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		warn("removing an import's state", tile, err)
	}
	_ = os.Remove(filepath.Dir(ImportStatePath(p.Root, tile))) // data/imports, only when empty
	p.dropImportStage(tile)
}

func (p *Plane) importGone(tile string) {
	if p.ImportGone != nil {
		p.ImportGone(tile)
	}
}

// importStageWait is how long removing a stage waits for the operation
// that holds it (a fetch under way). A var for the tests.
var importStageWait = time.Minute

// dropImportStage removes tile's stage: with the import, and after a purge,
// whose checkpoint's content must not stay fetchable from it. As the source
// removes one (gitsrc.Remote.RemoveStage): under the stage's lock, moved
// aside and then removed, never from under an operation that is fetching
// into it (D293). One that stays held past importStageWait is left, with a
// warning: it is a cache, removed by the next operation on it that fails or
// the next removal.
func (p *Plane) dropImportStage(tile string) {
	if p.Root == "" {
		return
	}
	st := ImportStage(p.Root, tile)
	ctx, cancel := context.WithTimeout(context.Background(), importStageWait)
	defer cancel()
	if err := gitsrc.New(p.Root).RemoveStage(ctx, st); err != nil {
		warn("removing an import's stage", tile, err)
	}
	_ = os.Remove(filepath.Dir(st.Dir)) // .xbin/imports, only when empty
}

// importLeftovers lists what is kept for an import at path that a new tile
// there would find.
func (p *Plane) importLeftovers(path string) []string {
	var out []string
	if p.Root == "" {
		return nil
	}
	if _, err := os.Lstat(ImportStatePath(p.Root, path)); err == nil {
		out = append(out, "import state")
	}
	if _, err := os.Lstat(ImportStage(p.Root, path).Dir); err == nil {
		out = append(out, "import stage")
	}
	return out
}

// ---- the imports event ----

// The ops of the imports event the plane publishes itself; the update
// checker publishes the rest (checked, available, installing, updated,
// failed, review, held, resumed, settings) through PublishImport.
const (
	ImportOpImported = "imported"
	ImportOpDetached = "detached"
)

// readerOps are the ops whose event the tile's readers get too: those that
// change what a reader sees of an import, its source and the version it
// runs. The rest say how updates stand, which is the write audience's.
var readerOps = map[string]bool{ImportOpImported: true, "updated": true, "settings": true, ImportOpDetached: true}

// importEvent is the data of one imports event in one of its two forms. Its
// audience is its own (the server asks VisibleTo): the full form reaches the
// tile's write audience, the reader form the rest of its readers.
type importEvent struct {
	tile   string
	reader bool
	fields map[string]any
}

func (e importEvent) MarshalJSON() ([]byte, error) { return json.Marshal(e.fields) }

// VisibleTo decides one subscriber: admins and people with write on the tile,
// and the tile's own terminal and agent sessions while their user holds
// write, get the full form; everyone else who may read the tile the reader
// form. It reads the principal alone (it runs under the hub's lock).
func (e importEvent) VisibleTo(pr auth.Principal) bool {
	write := pr.IsAdmin() || (pr.Component == "" && pr.CanWriteTile(e.tile)) ||
		(pr.Via == "terminal" && pr.Component == e.tile && driverCanWrite(pr, e.tile))
	if e.reader {
		return !write && pr.CanReadTile(e.tile)
	}
	return write
}

// PublishImport announces op on tile's import: an event of type "imports"
// on the tile, its data {op, …data} for the tile's write audience; for an op
// that changes what a reader sees (imported, updated, settings, detached),
// the rest of its readers get {op, source, version} alone — the source and
// the version main runs, as the record says now.
func (p *Plane) PublishImport(tile, op string, data map[string]any) {
	if p.Hub == nil || op == "" {
		return
	}
	full := map[string]any{}
	for k, v := range data {
		full[k] = v
	}
	full["op"] = op
	p.Hub.Publish(events.Event{Type: "imports", Component: tile, Data: importEvent{tile: tile, fields: full}})
	if !readerOps[op] {
		return
	}
	reader := map[string]any{"op": op}
	if it, ok := p.ImportOf(tile); ok {
		reader["source"], reader["version"] = it.Import.Source, it.Import.Current.Version
	}
	p.Hub.Publish(events.Event{Type: "imports", Component: tile, Data: importEvent{tile: tile, reader: true, fields: reader}})
}

// importOf is tile's active record and its import, for an act on it: 404
// for a tile that isn't imported, 409 while its record holds it.
func (p *Plane) importOf(tile string) (*Record, error) {
	rec, err := p.record(tile)
	switch {
	case err != nil:
		return nil, &Error{Status: http.StatusConflict, Kind: KindState, Msg: err.Error()}
	case rec == nil || rec.Import == nil:
		return nil, notImported(tile)
	}
	return rec, nil
}

// closedImports refuses what would create or extend an import's deployment
// state while tile deployments are switched off (NP-14-5).
func (p *Plane) closedImports(what string) error {
	if p.OptInClosed {
		return closed(what)
	}
	return nil
}

// versionOf is f's version as a record keeps it, installed now by by.
func (p *Plane) versionOf(f gitsrc.Fetched, by string) ImportVersion {
	v := f.Version
	if len(v.Subject) > 200 {
		v.Subject = clip(v.Subject, 200)
	}
	return ImportVersion{Version: v, At: p.stamp(), By: by}
}

func stageErr(tile string, st gitsrc.Stage) error {
	if st.Dir == "" {
		return &Error{Status: http.StatusInternalServerError, Msg: fmt.Sprintf("%s: no stage to record the version from", tile)}
	}
	return nil
}
