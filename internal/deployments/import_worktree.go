package deployments

// import_worktree.go — how an imported tile's work tree stands to its import
// (D292), for the Deploy panel and `bx import status`: whether it holds
// files, whether its history is linked to the import's, the version it was
// last brought up to, how many commits it has that the import doesn't, how
// many versions the import has that it doesn't, and whether its tracked
// files hold changes nobody committed.
//
// Computed when asked, never on a timer and never kept: one read of the
// import's chain in the store (xbind's own), then three confined git runs in
// the tile's repository, read-only, each bounded in time and output. The
// store is never shown to a git that reads the tile's own configuration:
// the chain's commit ids travel as plain ids on stdin and argv, and git is
// asked only about the commits the work tree itself holds. The counts stop
// at MaxStandingCount.

import (
	"bytes"
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/checkpoint"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/gitsrc"
)

// MaxStandingCount is where a work tree's ahead and behind counts stop.
const MaxStandingCount = 100

// standingTime bounds each git run of a standing.
const standingTime = 15 * time.Second

// ImportWorkTree is GET /imports' workTree. Seeded alone is the record's
// word (the listing of every import carries only that); the rest is
// Standing's, present once it was computed.
type ImportWorkTree struct {
	// Seeded: the tile's directory holds files — filled from the import, or
	// its own from before it followed a repository (Adopted).
	Seeded  bool `json:"seeded"`
	Adopted bool `json:"adopted,omitempty"`
	// Linked: an import commit is an ancestor of the work tree's HEAD, so
	// `git merge import/main` there is an ordinary merge and `bx import
	// upstream` finds its base. False for an adopted tree until it is linked
	// once (`git merge --allow-unrelated-histories import/main`).
	Linked *bool `json:"linked,omitempty"`
	// Base is the version of the newest import commit that is an ancestor of
	// HEAD: what the work tree was last brought up to.
	Base *gitsrc.Version `json:"base,omitempty"`
	// Ahead counts the commits HEAD has that the import doesn't; Behind the
	// versions the import installed since Base. Each stops at
	// MaxStandingCount.
	Ahead  *int `json:"ahead,omitempty"`
	Behind *int `json:"behind,omitempty"`
	// Dirty: files git tracks hold changes that aren't committed — what `bx
	// import upstream` stops for. Files git doesn't track don't count: a
	// tile's folder holds xbind's own (its deps/ links) and build output.
	Dirty *bool `json:"dirty,omitempty"`
	// Error says why the rest couldn't be computed, in a sentence.
	Error string `json:"error,omitempty"`
}

// ImportWorkTree answers how tile's work tree stands to its import; ok is
// false for a tile that isn't imported. With standing false it answers from
// the record alone (seeded, adopted), reading nothing; with it, the full
// standing, computed now.
func (p *Plane) ImportWorkTree(ctx context.Context, tile string, standing bool) (ImportWorkTree, bool) {
	rec, _ := p.record(tile)
	if rec == nil || rec.Import == nil {
		return ImportWorkTree{}, false
	}
	im := rec.Import
	out := ImportWorkTree{Seeded: im.filled(), Adopted: im.filled() && im.Seeded.Commit == ""}
	c, registered := p.component(tile)
	if !standing || !out.Seeded || !registered {
		return out, true
	}
	no, zero := false, 0
	out.Linked, out.Ahead, out.Behind = &no, &zero, &zero
	git := func(max int, stdin []byte, args ...string) (string, error) {
		// The tile's directory from the workspace root, never through a link
		// (D257), read-only: git reads the tile's own configuration here.
		// The ceiling keeps a run without a sandbox from answering for a
		// repository above the tile's directory when the tile has none.
		cmd := confine.Cmd{Root: p.Root, Dir: c.Dir, ReadOnlyDir: true, Timeout: standingTime, MaxOutput: max, Truncate: true,
			Env: []string{"GIT_CEILING_DIRECTORIES=" + filepath.Dir(c.Dir)}}
		if stdin != nil {
			cmd.Stdin = bytes.NewReader(stdin)
		}
		return confine.GitCmd(ctx, cmd, args...)
	}
	fail := func(err error) (ImportWorkTree, bool) {
		out.Error = "xbind couldn't read the tile's repository: " + firstLine(strings.TrimSpace(err.Error()))
		return out, true
	}
	if status, err := git(4096, nil, "status", "--porcelain=v1", "--untracked-files=no"); err == nil {
		dirty := strings.TrimSpace(status) != ""
		out.Dirty = &dirty
	} else {
		return fail(err)
	}
	var chain []checkpoint.ImportCommit
	if ch, ok := p.store().(importChain); ok {
		var err error
		if chain, err = ch.ImportChain(ctx, tile, 0); err != nil {
			out.Error = "xbind couldn't read the import's history: " + firstLine(err.Error())
			return out, true
		}
	}
	if len(chain) == 0 {
		return out, true
	}
	// The newest import commit the work tree holds at all: fetched, merged,
	// or the one it was filled from.
	var ids bytes.Buffer
	for _, ic := range chain {
		ids.WriteString(ic.ID + "\n")
	}
	have, err := git(len(chain)*96+1024, ids.Bytes(), "cat-file", "--batch-check=%(objectname) %(objecttype)")
	if err != nil {
		return fail(err)
	}
	held := map[string]bool{}
	for _, line := range strings.Split(have, "\n") {
		if id, typ, _ := strings.Cut(strings.TrimSpace(line), " "); typ == "commit" {
			held[id] = true
		}
	}
	newest := -1
	for i, ic := range chain {
		if held[ic.ID] {
			newest = i
			break
		}
	}
	if newest < 0 {
		return out, true // none of the import's commits is here: not linked
	}
	// HEAD against that commit: what each has that the other doesn't. The
	// chain is one line of commits, so what it has that HEAD doesn't are its
	// newest ones, and the one after them is the newest that HEAD holds.
	counts, err := git(256, nil, "rev-list", "--left-right", "--count", "HEAD..."+chain[newest].ID)
	if err != nil {
		return fail(err)
	}
	f := strings.Fields(counts)
	if len(f) != 2 {
		return out, true
	}
	ahead, err1 := strconv.Atoi(f[0])
	missing, err2 := strconv.Atoi(f[1])
	base := newest + missing
	if err1 != nil || err2 != nil || base >= len(chain) {
		return out, true // no import commit is behind HEAD (or the chain is longer than one read)
	}
	yes := true
	ahead, behind := min(ahead, MaxStandingCount), min(base, MaxStandingCount)
	out.Linked, out.Ahead, out.Behind = &yes, &ahead, &behind
	switch up := chain[base].Upstream; {
	case up == im.Current.Commit, up == "" && base == 0: // the head is the version main runs
		v := im.Current.Version
		out.Base = &v
	case up != "":
		out.Base = &gitsrc.Version{Commit: up}
	}
	return out, true
}
