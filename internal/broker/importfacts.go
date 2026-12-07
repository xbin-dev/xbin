package broker

// importfacts.go — what import lines read of imported tiles (ImportFacts,
// importline.go; D291), from xbind's own records: the deployment record's
// import (what the tile is, what it runs, who manages it), the update
// service's state (the versions it saw, a failed install, one that waits
// for a person), the deploy log (the versions it ran) and the workspace's
// defaults. Nothing here asks a repository: a line is written without
// dialing.
//
// Who may is the plane's judgement of the PERSON — the principal a line is
// described for (the person behind their agent at a proposal, the approver
// at Apply) — never of the transport: an agent's credential may call none
// of these routes, and that is the route tables' rule, not the line's.

import (
	"context"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
)

// ImportFactsPlane is the deployments plane's part of the facts
// (*deployments.Plane).
type ImportFactsPlane interface {
	ImportOf(tile string) (deployments.ImportedTile, bool)
	MayManageImport(pr auth.Principal, tile string) error
	MayAttachImport(pr auth.Principal, tile string) error
	ImportRan(ctx context.Context, tile string) []gitsrc.Version
}

// ImportFactsOf are the facts over the plane and the update service, as
// boot wires them (boot/imports.go).
func ImportFactsOf(plane ImportFactsPlane, svc ImportActs) ImportFacts {
	return importFacts{plane: plane, svc: svc}
}

type importFacts struct {
	plane ImportFactsPlane
	svc   ImportActs
}

func (f importFacts) ImportOf(tile string) (deployments.ImportedTile, bool) {
	return f.plane.ImportOf(tile)
}

func (f importFacts) MayManageImport(p auth.Principal, tile string) error {
	return f.plane.MayManageImport(p, tile)
}

func (f importFacts) MayAttachImport(p auth.Principal, tile string) error {
	return f.plane.MayAttachImport(p, tile)
}

func (f importFacts) ImportVersions(tile string) ImportVersions {
	var v ImportVersions
	if it, ok := f.svc.Item(tile); ok {
		for _, s := range it.State.Seen {
			v.Seen = append(v.Seen, gitsrc.Version{Commit: s.Commit, Tag: s.Tag, Subject: s.Subject})
		}
		if r := it.State.Review; r != nil {
			v.Review.Commit, v.Review.Why = r.Commit, r.Why
		}
		if fl := it.State.Failed; fl != nil {
			v.Failed = fl.Commit
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	v.Ran = f.plane.ImportRan(ctx, tile)
	return v
}

func (f importFacts) ImportDefaults() ImportDefaults {
	d := f.svc.Defaults()
	return ImportDefaults{Mode: d.Mode, Wait: d.Wait, Every: d.Every}
}
