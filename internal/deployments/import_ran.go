package deployments

// import_ran.go — the versions an imported tile ran (D289): what a person
// may roll back to. A roll back is the one act that names a version by its
// commit, and a repository host may hand out a commit by id that it never
// published as part of that repository (on some hosts a fork's commits are
// fetchable through the parent), so "a commit the repository will give us"
// is no version. What main ran by an install of the import is: the deploy
// log says so, and the checkpoint each install deployed keeps the commit it
// was made from (checkpoint.ImportFacts).

import (
	"context"

	"github.com/xbin-dev/xbin/internal/checkpoint"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/util"
)

// ImportRan is the versions tile's main ran by an install of its import,
// newest first, each once: the deploy log's ok entries of how import whose
// checkpoint is still kept (the log keeps 50 entries a deployment, the
// store the checkpoints of the last 20 ok ones). The version main runs now
// is among them. Nothing of an inert store is read; nil for a tile that
// isn't imported.
func (p *Plane) ImportRan(ctx context.Context, tile string) []gitsrc.Version {
	rec, _ := p.record(tile)
	if rec == nil || rec.Import == nil {
		return nil
	}
	entries, _ := p.Log(ctx, tile, util.MainDeployment, 200, 0)
	var out []gitsrc.Version
	seen := map[string]bool{}
	for _, e := range entries {
		if e.How != checkpoint.HowImport || e.Result != checkpoint.LogOK || e.Import == nil || seen[e.Import.Commit] {
			continue
		}
		seen[e.Import.Commit] = true
		out = append(out, *e.Import)
	}
	return out
}
