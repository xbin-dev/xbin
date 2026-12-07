package deployments

// import_moved.go — an import whose repository moved, followed there by a
// tile manager (the review of 2026-12-07; internal/imports moved.go): the
// record's address becomes the one the repository answers at now. Nothing
// else of it changes — what it follows, its policy, a hold, the version it
// runs, its seeding — and the spec it was at is kept in movedFrom, so the
// versions the tile ran there stay versions of it (ImportRan): the same
// repository, by its old name. A sign-in made for the old host is the
// caller's to drop (it is never sent to another host).

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/xbin-dev/xbin/internal/gitsrc"
)

// maxMovedFrom bounds the addresses an import remembers it moved from: the
// oldest goes first.
const maxMovedFrom = 8

// MoveImport points tile's import at to (its spec and URL) while it is
// still at from (its URL; otherwise 409: it changed meanwhile), keeping
// its old spec in movedFrom. The caller judged who asks (MayManageImport)
// and that the repository at from answers at to now.
func (p *Plane) MoveImport(ctx context.Context, tile, by, from string, to gitsrc.Source) (ImportedTile, error) {
	if p.idx == nil {
		return ImportedTile{}, &Error{Status: http.StatusInternalServerError, Msg: "deployments: the plane isn't booted"}
	}
	rec, err := p.idx.commit(tile, -1, func(r *Record) error {
		im := r.Import
		switch {
		case im == nil:
			return notImported(tile)
		case im.URL != from:
			return &Error{Status: http.StatusConflict, Refusal: "moved", Msg: tile + "'s source changed meanwhile: look at it again."}
		case to.URL == "" || to.Spec == "" || to.Folder != im.Folder:
			return badRequest("a moved repository keeps the import's folder, and names its new address")
		case to.URL == im.URL && to.Spec == im.Spec:
			return errNoChange
		}
		old := im.Spec
		im.Spec, im.URL = to.Spec, to.URL
		im.MovedFrom = slices.DeleteFunc(slices.Clone(im.MovedFrom), func(s string) bool { return s == old || s == to.Spec })
		im.MovedFrom = append(im.MovedFrom, old)
		if n := len(im.MovedFrom); n > maxMovedFrom {
			im.MovedFrom = im.MovedFrom[n-maxMovedFrom:]
		}
		if err := im.checkImport(); err != nil {
			return badRequest(err.Error())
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
