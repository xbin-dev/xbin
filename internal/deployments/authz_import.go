package deployments

// authz_import.go — the lock of an imported tile (D288), and who manages an
// import.
//
// A record with `import` says the tile's code is a git repository's: main,
// its primary, runs a checkpoint xbind made from one commit of it. The one
// authorize function (judge, authz.go) therefore refuses, for anyone — tile
// managers and workspace admins included — every act that would put other
// code on main or make another deployment the primary: main's code changes
// only by an install of the import (import_install.go), which is xbind's own
// act or a manager's through the /imports routes. Everything else about the
// tile stays as on any tile: restarting, the non-primary deployments and
// their code, data, limits, the partition mode's switch.
//
// Each act of the authority table says what it is to the lock (importRule).
// An act nobody classified is refused on an imported tile, and
// TestImportLockEveryAct fails until it is.
//
// An imported tile's directory starts empty and stays so until an editable
// deployment fills it, so until then nothing is fed from the work
// tree either (unfilled): no capture of it, no deployment following it.

import (
	"net/http"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/util"
)

// importRule is what an act is to an imported tile's lock.
type importRule int

const (
	// impUnset: an act nobody classified. Refused on an imported tile.
	impUnset importRule = iota
	// impFree puts no code on main and leaves the primary where it is.
	impFree
	// impOnPrimary puts code, or live reload, on the deployment it names:
	// refused when that is the primary.
	impOnPrimary
	// impTile changes which deployment is the primary, or its protection:
	// refused on an imported tile whatever it names.
	impTile
)

// RefusalImported is the refusal word of the lock, and of the code API on an
// imported tile whose work tree was never filled: a client offers the
// import's own acts instead.
const RefusalImported = "imported"

// importLock refuses a on s when s is an imported tile and a would put
// other code on its primary or move the primary.
func importLock(a act, s Subject) *Error {
	if s.Imported == "" {
		return nil
	}
	switch a.imp {
	case impFree:
		return nil
	case impOnPrimary:
		if s.Deployment != "" && s.Deployment != s.primary() {
			return nil
		}
	}
	return &Error{Status: http.StatusConflict, Kind: KindPolicy, Refusal: RefusalImported, Msg: ImportedMsg(s.Tile, s.Imported)}
}

// ImportedMsg is the lock's sentence for tile, which runs the source spec.
func ImportedMsg(tile, spec string) string {
	return tile + " runs " + spec + ": its code changes by updating the import. To change it, get your change into the repository, or stop following it."
}

// unfilled refuses feeding a deployment from the work tree of an imported
// tile that was never filled: the directory is empty by design, and a
// capture of it would deploy nothing at all.
func unfilled(tile string, rec *Record) error {
	if rec == nil || rec.Import == nil || rec.Import.filled() {
		return nil
	}
	return &Error{Status: http.StatusConflict, Kind: KindState, Refusal: RefusalImported,
		Msg: tile + " runs " + rec.Import.Spec + " and has no files of its own yet, so nothing can be deployed from its directory. Add a deployment from the primary's code, or create an editable deployment first."}
}

// importSubject is what an act on tile's import is judged against: the tile
// as a whole, as its record stands.
func (p *Plane) importSubject(tile string) Subject { return p.subjectOf(tile, "") }

// notImported is the answer for a tile that has no import, given only to a
// caller the act's authority passed.
func notImported(tile string) *Error {
	return &Error{Status: http.StatusNotFound, Msg: tile + " isn't an imported tile"}
}

// MayManageImport judges pr managing tile's import — installing a version,
// rolling back, holding, its settings, stop following: a tile manager in
// their own session (the tile's owner, its org's admins, a workspace admin),
// or the admin tile's frame standing in for one; never a view-as session,
// a terminal's or agent session's token or any other tile credential. nil
// when pr may. The errors are *Error: 403 naming who can; 409 while tile
// deployments are switched off; 404 for a tile that isn't imported, told
// only to someone who could manage it.
func (p *Plane) MayManageImport(pr auth.Principal, tile string) error {
	return p.mayImport(pr, OpImportManage, tile)
}

// MayCheckImport judges pr asking tile's source what it publishes now:
// write access on the tile (the write audience of authz.go). nil when pr
// may; the errors are MayManageImport's.
func (p *Plane) MayCheckImport(pr auth.Principal, tile string) error {
	return p.mayImport(pr, OpImportCheck, tile)
}

func (p *Plane) mayImport(pr auth.Principal, op Op, tile string) error {
	if tile == "" || util.SealedPath(tile) {
		return notImported(tile)
	}
	s := p.importSubject(tile)
	e := p.judge(pr, op, s, true)
	switch {
	case e != nil && e.Kind == KindAuthority:
		if op == OpImportCheck && !pr.ReadOnly() {
			return forbidden("checking " + tile + " for updates needs write access on it")
		}
		return e
	case s.Imported == "":
		return notImported(tile) // before the state's refusals: a tile without a record has no import either
	case e != nil:
		return e
	}
	return nil
}

// ImportCans answers what pr could do with tile's import — ask its source
// (check), manage it — as the state's permissions are answered (Can): a
// view-as session gets the viewed person's answers, which the caller shows
// beside its read-only flag. Both false for a tile that isn't imported.
func (p *Plane) ImportCans(pr auth.Principal, tile string) (check, manage bool) {
	s := p.importSubject(tile)
	if s.Imported == "" {
		return false, false
	}
	return p.judge(pr, OpImportCheck, s, false) == nil, p.judge(pr, OpImportManage, s, false) == nil
}
