package deployments

// import_install.go — installing a version of an imported tile's source
// (D288): the one way main's code changes on an imported tile.
//
// InstallImport is the deploy of ops.go's moveCode with three differences.
// The code comes from the import's stage, not the work tree or a named
// checkpoint: the version's checkpoint is recorded first (feed import).
// Nobody's request is judged — the lock refuses every request that would
// move main (authz_import.go): the act is xbind's own, as the pause of a
// branch-assigned target is (a system grant), or, when the caller names the
// person who decided, that person's, judged again where the swap commits.
// And the record's `import` moves with the pointer: `current`, and a hold
// set or cleared, are written in the same commit as the swap, so a failed
// deploy leaves the import where it was, with main.
//
// A version is judged before it is queued. What can't run at all is an
// error for anyone: an xbin.json that doesn't parse can't start, and a
// backend can't be pinned on a host without isolation. What a person must
// decide is an *ImportReview unless one already did (Reviewed): the version
// would switch the tile's partition mode, it isn't a tile any more, or it
// uses something that exists nowhere in the workspace. New uses that are
// merely not granted yet stop nothing: they are filed as pending grants,
// as for any code.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/checkpoint"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/util"
)

// importSwap is what an install writes into the record's `import` in the
// commit that swaps main onto its checkpoint.
type importSwap struct {
	spec      string // the source the version was fetched from: the swap refuses another
	version   gitsrc.Version
	by        string
	hold      *ImportHold
	clearHold bool
	// attach is the import a tile that wasn't imported gets with this swap
	// (import_attach.go), nil for an install of an import that exists; was is
	// what main's pointer held when that attach was asked for (nil: it
	// followed the work tree), which the swap finds unchanged or refuses.
	attach *ImportRecord
	was    *string
}

// apply moves r's import to the installed version. It refuses a tile that
// stopped following meanwhile, or follows another source now: the version
// isn't that import's.
func (s *importSwap) apply(p *Plane, r *Record) error {
	if s.attach != nil {
		return s.applyAttach(p, r)
	}
	im := r.Import
	switch {
	case im == nil:
		return &Error{Status: http.StatusConflict, Kind: KindState, Msg: r.Tile + " stopped following its source while the update ran: nothing was installed"}
	case im.Spec != s.spec:
		return &Error{Status: http.StatusConflict, Kind: KindState, Msg: r.Tile + " follows another source than when the update started: nothing was installed"}
	}
	im.Current = ImportVersion{Version: s.version, At: p.stamp(), By: s.by}
	switch {
	case s.hold != nil:
		h := *s.hold
		h.Commit, h.At, h.By = cmp.Or(h.Commit, s.version.Commit), cmp.Or(h.At, im.Current.At), cmp.Or(h.By, s.by)
		im.Hold = &h
	case s.clearHold:
		im.Hold = nil
	}
	return nil
}

// applyAttach gives r the import of an attach, in the commit that puts its
// version on main: live reload leaves main when it followed it (the work
// tree keeps its files, and stays where another deployment follows it), and
// main's entry is stamped as a first opt-in stamps it. It refuses a record
// that isn't as the attach found it: a tile that follows a repository by
// now, a primary that moved, a main whose code moved.
func (s *importSwap) applyAttach(p *Plane, r *Record) error {
	main := util.MainDeployment
	d := r.Deployments[main]
	switch {
	case r.Import != nil:
		return &Error{Status: http.StatusConflict, Kind: KindState, Refusal: RefusalImported,
			Msg: r.Tile + " started following " + r.Import.Spec + " meanwhile: nothing was installed"}
	case d == nil || r.Primary != main:
		return moved(r.Tile)
	case (d.Checkpoint == nil) != (s.was == nil), d.Checkpoint != nil && *d.Checkpoint != *s.was:
		return moved(r.Tile)
	}
	at := p.stamp()
	if d.Checkpoint == nil {
		if r.LiveReload != main { // a record that validates never says so
			return moved(r.Tile)
		}
		r.LiveReload, r.LastLiveReload, r.LiveReloadSince = "", main, &Stamp{At: at, By: s.by}
	}
	if d.Created == "" {
		d.Created, d.By = at, s.by
	}
	im := s.attach.clone()
	im.Current.At, im.Seeded.At = at, at
	r.Import = im
	return nil
}

// InstallImport installs version f of tile's source, fetched into st, on
// main: it records the version's checkpoint (feed import), judges it, and
// queues the deploy (how import) through the usual build, health check and
// swap. It answers the deploy's id, which WaitImport follows. When the
// version's tree is the one main runs (a commit that changed another folder
// of the repository) nothing is built or restarted: that deploy has
// committed, `current` with it, or failed by the time this returns.
//
// The record's `current` moves, and o.Hold or o.ClearHold applies, in the
// commit of the swap; a failed deploy leaves main and the import as they
// were. The errors: *ImportReview for a version a person must decide on
// (never with o.Reviewed); *Error otherwise — 404 for a tile that isn't
// imported, 409 for a version that can't run here, a full queue, or while
// tile deployments are switched off.
func (p *Plane) InstallImport(ctx context.Context, tile string, f gitsrc.Fetched, st gitsrc.Stage, o ImportInstall) (int64, error) {
	if p.idx == nil {
		return 0, &Error{Status: http.StatusInternalServerError, Msg: "deployments: the plane isn't booted"}
	}
	if err := p.closedImports("installing an import's version"); err != nil {
		return 0, err
	}
	if err := stageErr(tile, st); err != nil {
		return 0, err
	}
	by := cmp.Or(o.By, "xbind")
	// xbind's own act, unless a person decided: theirs is judged again at
	// the swap, as every operation's grant is (T9).
	g := Grant{P: auth.Principal{Owner: true, Via: "xbind"}, Op: OpImportManage, Subject: p.subjectOf(tile, util.MainDeployment), system: true}
	if o.Principal != nil {
		pg, err := p.Authorize(*o.Principal, OpImportManage, g.Subject)
		if err != nil {
			return 0, err
		}
		g = pg
	}
	in, err := p.begin(g, false)
	if err != nil {
		return 0, err
	}
	defer in.done()
	in.by = by
	im := in.rec.Import
	main := util.MainDeployment
	d := in.rec.Deployments[main]
	switch {
	case im == nil:
		return 0, notImported(tile)
	case d == nil || d.Checkpoint == nil: // a record that validates never says so
		return 0, &Error{Status: http.StatusConflict, Kind: KindState, Msg: tile + "'s main isn't pinned: its import can't be installed"}
	case p.full(tile, main):
		return 0, queueFull(main)
	}

	res, err := p.recordVersion(ctx, tile, im.Source, f, st, by, false)
	if err != nil {
		return 0, opError(tile, err)
	}
	tree := res.Hash
	pc, err := p.readCode(tile, tree)
	if err != nil {
		return 0, opError(tile, err)
	}
	name := VersionName(f.Version)
	hasManifest := p.treeHas(tile, tree, "xbin.json")
	if !o.Reviewed {
		if why := p.importReview(in.c, tile, pc, hasManifest); why != "" {
			return 0, &ImportReview{Why: why}
		}
	}
	switch {
	case pc.ManifestErr != "":
		return 0, &Error{Status: http.StatusConflict, Kind: KindState,
			Msg: fmt.Sprintf("%s: %s can't start: %s", tile, name, pc.ManifestErr)}
	case (&registry.Component{Manifest: pc.Manifest}).HasBackend() && !p.isIsolated():
		return 0, &Error{Status: http.StatusConflict, Kind: KindPolicy,
			Msg: fmt.Sprintf("%s: %s has a backend, and this host doesn't run tiles isolated, so it can't be installed here; main keeps running %s",
				tile, name, VersionName(im.Current.Version))}
	}
	swap := &importSwap{spec: im.Spec, version: p.versionOf(f, by).Version, by: by, hold: o.Hold, clearHold: o.ClearHold}

	if *d.Checkpoint == tree && d.State != "failed" && p.tail(tile, main) == nil && !p.down(in.c, main) {
		// The files main runs are this version's already: nothing is built,
		// restarted or rescanned, and the import alone moves — by a deploy
		// all the same, whose log entry names the version as every
		// install's does: what a roll back may name.
		a := in.newAttempt(checkpoint.HowImport, main, tree)
		a.Feed, a.imp, a.Ran, a.same = checkpoint.FeedImport, swap, ranOf(im.Source, f), true
		if err := p.accept(ctx, tile, in.rec, a); err != nil {
			return 0, opError(tile, err)
		}
		rec, err := p.commit(in, nil, func(r *Record) error {
			r.NextDeploy = max(r.NextDeploy, a.ID+1)
			return swap.apply(p, r)
		})
		if err != nil {
			p.discard(a) // nothing moved: as an operation that didn't commit
			return 0, opError(tile, err)
		}
		p.q.mu.Lock()
		a.Swapped, a.Phase = true, "swap"
		if t := p.q.tiles[tile]; t != nil {
			if werr := p.writeJournalLocked(tile, t); werr != nil {
				warn("journaling a swap", tile, werr)
			}
		}
		p.q.mu.Unlock()
		p.publishRecord(tile, rec, by, []string{"import"})
		p.syncView(ctx, tile, rec) // import/main moves to the version, though no file did (import_chain.go)
		p.finish(a, resultOK, nil)
		return a.ID, nil
	}
	if tail := p.tail(tile, main); tail != nil {
		p.q.mu.Lock()
		same := tail.Tree == tree && !tail.finished() && tail.imp != nil && tail.imp.version.Commit == swap.version.Commit
		id := tail.ID
		p.q.mu.Unlock()
		if same {
			return id, nil // the same install, asked twice
		}
	}
	p.prep.put(tile, preparation{tree: tree, pc: pc})
	a := in.newAttempt(checkpoint.HowImport, main, tree)
	a.Feed, a.imp, a.Ran = checkpoint.FeedImport, swap, ranOf(im.Source, f)
	if err := p.accept(ctx, tile, in.rec, a); err != nil {
		return 0, opError(tile, err)
	}
	// The attempt keeps the checkpoint from here on (retention.go's
	// referenced); one recorded long ago for a diff may have gone between
	// its record above and now.
	if _, err := p.store().Get(ctx, tile, tree); err != nil {
		if _, err = p.recordVersion(ctx, tile, im.Source, f, st, by, false); err != nil {
			p.discard(a)
			return 0, opError(tile, err)
		}
	}
	p.startAttempt(in, a)
	return a.ID, nil
}

// importReview says why a person must decide on the version whose code is
// pc before it is installed on tile, completing "<version> …"; "" when
// xbind may install it by itself.
func (p *Plane) importReview(c *registry.Component, tile string, pc *registry.PinnedCode, hasManifest bool) string {
	switch {
	case pc.ManifestErr != "":
		return "has an xbin.json that doesn't parse"
	case !hasManifest && !pc.HasIndex:
		return "isn't a tile any more: it has no xbin.json or index.html"
	}
	q, verr := registry.ValidatePartition(pc.Manifest)
	_, runs, req := c.PartitionState()
	declined := req != nil && req.Declined && registry.SpecOf(req.Spec) == registry.SpecOf(q)
	switch {
	case verr != nil:
		return "asks for a partition mode that isn't valid"
	case registry.SpecOf(q) != runs && !declined:
		return "asks for another partition mode"
	}
	if p.MissingUses != nil {
		if missing := p.MissingUses(tile, pc.Manifest.Uses, pc.Scope); len(missing) > 0 {
			return "uses what doesn't exist in this workspace: " + strings.Join(missing, "; ")
		}
	}
	return ""
}

// WaitImport waits for deploy of tile, an id InstallImport answered, to
// finish: ok when it installed the version, errText the reason when it
// failed or was cancelled (main keeps running what it ran). Deploy 0 (none:
// InstallImport no longer answers it) is ok at once. err is ctx's, or an id
// the tile never had.
func (p *Plane) WaitImport(ctx context.Context, tile string, deploy int64) (ok bool, errText string, err error) {
	if deploy == 0 {
		return true, "", nil
	}
	a, err := p.findAttempt(ctx, tile, deploy)
	if err != nil {
		return false, "", err
	}
	if a.done != nil {
		select {
		case <-a.done:
		case <-ctx.Done():
			return false, "", ctx.Err()
		}
	}
	p.q.mu.Lock()
	result, text := a.Result, a.Error
	p.q.mu.Unlock()
	switch result {
	case resultOK:
		return true, "", nil
	case resultFailed, resultCancelled:
		return false, cmp.Or(text, result), nil
	}
	return false, "", errors.New("deployments: a finished deploy has no result")
}

// RecordImportVersion records the version f of tile's source, fetched into
// st, as a checkpoint without deploying it — for a diff against what main
// runs — and answers its id (c:…). It is kept as any checkpoint no
// deployment ran: for 24 hours, then GC takes it, and a later diff or
// install records it again.
func (p *Plane) RecordImportVersion(ctx context.Context, tile string, f gitsrc.Fetched, st gitsrc.Stage) (string, error) {
	if err := stageErr(tile, st); err != nil {
		return "", err
	}
	rec, err := p.importOf(tile)
	if err != nil {
		return "", err
	}
	res, err := p.recordVersion(ctx, tile, rec.Import.Source, f, st, "xbind", false)
	if err != nil {
		return "", opError(tile, err)
	}
	return res.ID, nil
}
