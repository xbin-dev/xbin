package deployments

// import_seed.go — filling an imported tile's directory (D292). An imported
// tile's work tree starts empty: the repository is its code, and nothing is
// fed from the directory while it holds nothing (authz_import.go's
// unfilled). It is filled once, by xbind, from the version main runs — as a
// git repository whose tip is that version's import commit, the one the
// xbin-deploy remote serves as import/main — and from then on it is the
// person's: edited, committed, merged with later versions by git. Two acts
// fill it:
//
//   - adding a deployment that reads the work tree (the editable deployment:
//     add with attach, or with code from the work tree, or with a new
//     branch): the directory is filled first, then the add runs as on any
//     tile. A dry run fills nothing and says it would (Impact.Fills);
//   - stop following, for an import that never had one, so that the tile it
//     leaves behind has files.
//
// The directory must hold nothing. xbind itself puts nothing into a
// never-filled import's directory — no repository, no deps/ links (D288) —
// so whatever is there is somebody's, and the fill is refused naming up to
// five entries rather than writing around them. What an interrupted fill
// left is its own, and the next one removes it (checkpoint/seed.go).
//
// Nothing dials out: the files and the commits come from the tile's view
// repository, which the plane refreshes first. `import.seeded` is committed
// once the files are there; from that commit the registry reads the work
// tree beside the import (D288), captures of it are allowed, and the code
// API reads and edits it.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/xbin-dev/xbin/internal/checkpoint"
)

// RefusalNotEmpty is the refusal word of a fill of a directory that holds
// somebody's files.
const RefusalNotEmpty = "not-empty"

// seedBranch is the branch a filled work tree is on.
const seedBranch = "main"

// needsFilling reports whether add r, on o's tile, reads the work tree of
// an imported tile that was never filled.
func needsFilling(o *op, r *AddRequest) bool {
	return o.rec.Import != nil && !o.rec.Import.filled() &&
		(r.Attach || r.From == "" || r.From == FromWorkTree || r.NewBranch != "")
}

// fillsFrom names what a fill of rec's tile writes: the source and the
// version main runs, "<spec>@<version>".
func fillsFrom(rec *Record) string {
	return rec.Import.Spec + "@" + VersionName(rec.Import.Current.Version)
}

// fillable refuses a fill of tile's directory before anything is written:
// a store that can't fill one, or a directory that holds anything.
func (p *Plane) fillable(tile string) (importChain, error) {
	ch, ok := p.store().(importChain)
	if !ok {
		return nil, &Error{Status: http.StatusNotImplemented, Msg: "filling an imported tile's folder isn't available in this build of xbind"}
	}
	names, more, err := ch.Strangers(tile, 5)
	if err != nil {
		return nil, &Error{Status: http.StatusInternalServerError, Msg: fmt.Sprintf("%s: its folder can't be read: %v", tile, err)}
	}
	if len(names) > 0 {
		return nil, notEmpty(tile, names, more)
	}
	return ch, nil
}

// notEmpty is the refusal of a fill of a directory that holds names.
func notEmpty(tile string, names []string, more bool) *Error {
	list := strings.Join(names, ", ")
	if more {
		list += " and more"
	}
	return &Error{Status: http.StatusConflict, Kind: KindState, Refusal: RefusalNotEmpty,
		Msg: fmt.Sprintf("%s's folder must be empty to be filled with the files it runs, and it holds %s. Move that out of the folder, then try again.", tile, list)}
}

// fill writes the files of the version tile's main runs into its directory
// and commits `import.seeded`, by by. rec is the record as the caller holds
// it, under the tile's lock; commit writes the seeding into the record (the
// caller's own commit, with its grant rechecked, or the plane's). It answers
// the record with the seeding in it.
func (p *Plane) fill(ctx context.Context, tile, dir string, rec *Record, by string, commit func(func(*Record) error) (*Record, error)) (*Record, error) {
	ch, err := p.fillable(tile)
	if err != nil {
		return nil, err
	}
	head, err := ch.ImportHead(ctx, tile, rec.Import.Current.Commit)
	if err == nil {
		err = ch.SyncImportView(ctx, tile, pinnedSet(rec), rec.Primary, head)
	}
	if err == nil {
		err = ch.Seed(ctx, checkpoint.SeedRequest{Tile: tile, WorkTree: dir, Commit: head})
	}
	switch {
	case errors.Is(err, checkpoint.ErrNotEmpty): // something was put there since the look
		names, more, _ := ch.Strangers(tile, 5)
		return nil, notEmpty(tile, names, more)
	case err != nil:
		return nil, &Error{Status: http.StatusInternalServerError, Msg: fmt.Sprintf("%s: its folder couldn't be filled from %s: %v", tile, fillsFrom(rec), err)}
	}
	seeding := &ImportSeeding{Commit: rec.Import.Current.Commit, At: p.stamp(), By: by}
	out, err := commit(func(r *Record) error {
		switch {
		case r.Import == nil:
			return notImported(tile)
		case r.Import.Seeded == nil:
			r.Import.Seeded = seeding
		}
		return nil
	})
	if err != nil {
		e, _ := opError(tile, err).(*Error)
		return nil, &Error{Status: e.Status, Kind: e.Kind, Msg: fmt.Sprintf("%s's folder was filled from %s, and its record couldn't say so: %s", tile, fillsFrom(rec), e.Msg)}
	}
	p.publishRecord(tile, out, by, []string{"import"})
	p.primaryCodeMoved() // the registry reads the work tree beside the import from here on
	return out, nil
}

// fillForAdd is add's step for an imported tile that was never filled (the
// header says when). A dry run answers its impact here: what the add would
// do once the directory is filled, with nothing written. A real run fills
// the directory, and o then holds the tile as it stands: the record with
// the seeding, the component with a work tree. handled is true when ans is
// the dry run's answer.
func (p *Plane) fillForAdd(ctx context.Context, o *op, r *AddRequest, y string, joins *Joins) (ans any, handled bool, err error) {
	if !needsFilling(o, r) {
		return nil, false, nil
	}
	// The filled work tree is on main: a deployment assigned another branch
	// couldn't be fed from it, which is known before anything is written.
	if b := r.Branch; b != "" && b != seedBranch && !hasToken(r.Confirm, ConfirmOtherBranch) {
		return nil, false, &Error{Status: http.StatusConflict, Kind: KindState,
			Msg: fmt.Sprintf("%s's folder is filled on branch %s, so %s can't be assigned branch %s yet: send newBranch to create it, or assign %s", o.tile, seedBranch, y, b, seedBranch)}
	}
	if r.DryRun {
		if _, err := p.fillable(o.tile); err != nil {
			return nil, false, err
		}
		tree := *o.rec.Deployments[o.rec.Primary].Checkpoint
		im := Impact{Data: "none", Affects: "nobody", Joins: joins, Fills: fillsFrom(o.rec),
			Code: &CodeImpact{Deployment: y, From: "work-tree", To: p.shortOf(ctx, o.tile, tree), WorkTreeAt: p.stamp()}}
		if b := firstNonEmpty(r.Branch, r.NewBranch); b != "" {
			im.Branch = &BranchImpact{Deployment: y, Assigned: b, WorkTree: firstNonEmpty(r.NewBranch, seedBranch), Other: b != seedBranch && r.NewBranch == ""}
		}
		ans, err := p.addAnswer(ctx, true, nil, im, joins, nil)
		return ans, true, err
	}
	rec, err := p.fill(ctx, o.tile, o.c.Dir, o.rec, o.by, func(change func(*Record) error) (*Record, error) {
		return p.commit(o, nil, change)
	})
	if err != nil {
		return nil, false, err
	}
	o.filled = fillsFrom(rec)
	o.rec = rec
	if r.Seq != nil { // the request named the record before the fill moved it
		seq := rec.Seq
		r.Seq = &seq
	}
	if c, ok := p.component(o.tile); ok {
		o.c = c
	}
	return nil, false, nil
}

// filledErr is err for an add that failed after it filled the tile's
// directory: the answer says the files are there, and stay.
func filledErr(o *op, err error) error {
	if err == nil || o == nil || o.filled == "" {
		return err
	}
	note := fmt.Sprintf(" %s's folder was filled from %s first and stays filled: the files are yours to change.", o.tile, o.filled)
	var e *Error
	if !errors.As(err, &e) {
		e = &Error{Status: http.StatusInternalServerError, Msg: err.Error()}
	}
	c := *e
	if c.Msg = strings.TrimRight(c.Msg, " "); !strings.HasSuffix(c.Msg, ".") {
		c.Msg += "."
	}
	c.Msg += note
	return &c
}

// fillForDetach fills the directory of an import that stops following and
// never had files, so the tile it becomes has some. Under the tile's lock.
func (p *Plane) fillForDetach(ctx context.Context, tile string, rec *Record, by string) (*Record, error) {
	if rec.Import == nil || rec.Import.filled() {
		return rec, nil
	}
	c, ok := p.component(tile)
	if !ok {
		return nil, &Error{Status: http.StatusNotFound, Msg: "no such tile: " + tile}
	}
	return p.fill(ctx, tile, c.Dir, rec, by, func(change func(*Record) error) (*Record, error) {
		return p.idx.commit(tile, -1, change)
	})
}
