package deployments

// import_ran.go — the versions an imported tile ran (D289): what a person
// may roll back to. A roll back is the one act that names a version by its
// commit, and a repository host may hand out a commit by id that it never
// published as part of that repository (on some hosts a fork's commits are
// fetchable through the parent), so "a commit the repository will give us"
// is no version. What main ran by an install of the import is: the deploy
// log says so, each install's entry naming the commit xbind fetched and
// installed (attempt.Ran). The checkpoint's own facts can't tell: two
// versions with the same files — in a repository of several tiles, most
// commits and most release tags leave a tile's folder as it was — are one
// checkpoint, which names the first of them.

import (
	"context"
	"slices"

	"github.com/xbin-dev/xbin/internal/checkpoint"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/util"
)

// ImportRan is the versions tile's main ran by an install of its import
// from the source it follows now, newest first, each once: the deploy log's
// ok entries of how import whose checkpoint is still kept (the log keeps 50
// entries a deployment, the store the checkpoints of the last 20 ok ones),
// each the version the entry names, and installed from that source — its
// spec and folder, as the entry names them. An entry an earlier xbind
// wrote names none: its checkpoint's facts stand in. A tile that stopped
// following one repository and follows another has the first one's
// installs in its log still; they are no versions of the second (D293),
// whatever its host would hand out. The version main runs now is among
// them. Nothing of an inert store is read; nil for a tile that isn't
// imported.
func (p *Plane) ImportRan(ctx context.Context, tile string) []gitsrc.Version {
	rec, _ := p.record(tile)
	if rec == nil || rec.Import == nil {
		return nil
	}
	var out []gitsrc.Version
	seen := map[string]bool{}
	for i, a := range p.attempts(ctx, tile, util.MainDeployment) {
		if i == 200 {
			break
		}
		p.q.mu.Lock()
		how, result, tree, f := a.How, a.Result, a.Tree, a.Ran
		p.q.mu.Unlock()
		if how != checkpoint.HowImport || result != checkpoint.LogOK || tree == "" {
			continue
		}
		cp, err := p.store().Get(ctx, tile, tree)
		if err != nil {
			continue
		}
		if f == nil {
			f = cp.Import
		}
		// (the source it follows now, or one it was at before its repository
		// moved and a tile manager followed it there: the same repository —
		// nothing else)
		if f == nil || f.Source != rec.Import.Spec && !slices.Contains(rec.Import.MovedFrom, f.Source) || f.Folder != rec.Import.Folder || seen[f.Commit] {
			continue
		}
		seen[f.Commit] = true
		out = append(out, gitsrc.Version{Commit: f.Commit, Tag: f.Tag, Subject: f.Subject})
	}
	return out
}
