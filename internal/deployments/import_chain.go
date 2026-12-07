package deployments

// import_chain.go — the import's history in the plane (D292). The checkpoint
// store keeps an imported tile's versions as a chain of git commits and
// serves the one main runs as import/main on the xbin-deploy remote
// (checkpoint/importchain.go). The plane's part is to say which version main
// runs whenever that may have moved: every refresh of the view repository of
// an imported tile first moves the chain's head to the record's current
// version (ImportHead converges, so a refresh that changed nothing changes
// nothing), and the view then shows that commit. So the chain follows the
// record without a hook of its own in each place the record moves — an
// install's swap, a version whose tree main already ran, a creation, an
// existing tile that starts following a repository — and an import made
// before the chain existed gets one at its next refresh.
//
// Stop following drops the head: nothing is served as import/main for a tile
// that isn't imported, and one that follows a repository again starts a
// chain of its own.

import (
	"context"

	"github.com/xbin-dev/xbin/internal/checkpoint"
)

// importChain is the checkpoint store's side of an import's history and of
// filling its work tree: *checkpoint.Store's, through storeAdapter. A test
// fake without it keeps the view as it was before imports had a history.
type importChain interface {
	ImportHead(ctx context.Context, tile, upstream string) (string, error)
	DropImportHead(ctx context.Context, tile string) error
	ImportChain(ctx context.Context, tile string, max int) ([]checkpoint.ImportCommit, error)
	// SyncImportView is SyncView for an imported tile: the view also shows
	// head, the import commit of the version main runs, as import/main.
	SyncImportView(ctx context.Context, tile string, pinned map[string]string, primary, head string) error
	Seed(ctx context.Context, req checkpoint.SeedRequest) error
	Strangers(tile string, max int) ([]string, bool, error)
}

func (a storeAdapter) ImportHead(ctx context.Context, tile, upstream string) (string, error) {
	return a.s.ImportHead(ctx, tile, upstream)
}

func (a storeAdapter) DropImportHead(ctx context.Context, tile string) error {
	return a.s.DropImportHead(ctx, tile)
}

func (a storeAdapter) ImportChain(ctx context.Context, tile string, max int) ([]checkpoint.ImportCommit, error) {
	return a.s.ImportChain(ctx, tile, max)
}

func (a storeAdapter) SyncImportView(ctx context.Context, tile string, pinned map[string]string, primary, head string) error {
	return a.s.RefreshView(ctx, tile, checkpoint.Pins{Primary: primary, Trees: pinned, Import: head})
}

func (a storeAdapter) Seed(ctx context.Context, req checkpoint.SeedRequest) error {
	return a.s.Seed(ctx, req)
}

func (a storeAdapter) Strangers(tile string, max int) ([]string, bool, error) {
	return a.s.Strangers(tile, max)
}

// importHead moves the chain's head of imported tile to the version rec's
// import runs and answers that import commit; "" for a tile that isn't
// imported, or a store that keeps no chain.
func (p *Plane) importHead(ctx context.Context, tile string, rec *Record) (string, error) {
	ch, ok := p.store().(importChain)
	if !ok || rec == nil || rec.Import == nil {
		return "", nil
	}
	return ch.ImportHead(ctx, tile, rec.Import.Current.Commit)
}

// syncImportView is syncView for an imported tile; false when the tile isn't
// one or the store keeps no chain, and the plain refresh is the caller's. A
// head that can't be moved (the store lost that version's commit) leaves the
// view without import/main rather than with a stale one, and is logged: the
// deployments' own refs are what a deploy needs.
func (p *Plane) syncImportView(ctx context.Context, tile string, rec *Record) bool {
	ch, ok := p.store().(importChain)
	if !ok || rec.Import == nil {
		return false
	}
	head, err := ch.ImportHead(ctx, tile, rec.Import.Current.Commit)
	if err != nil {
		warn("moving the import's head; import/main isn't served until it moves", tile, err)
		return false
	}
	if err := ch.SyncImportView(ctx, tile, pinnedSet(rec), rec.Primary, head); err != nil {
		warn("refreshing the view repository", tile, err)
	}
	return true
}

// dropImportHead forgets tile's chain, for a tile that stopped following.
func (p *Plane) dropImportHead(ctx context.Context, tile string) {
	if ch, ok := p.store().(importChain); ok {
		if err := ch.DropImportHead(ctx, tile); err != nil {
			warn("dropping the import's head", tile, err)
		}
	}
}
