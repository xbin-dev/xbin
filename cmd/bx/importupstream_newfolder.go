package main

// importupstream_newfolder.go — bx import upstream --new-folder (D292,
// spec §1a): put a tile that isn't imported into a repository as a new
// folder, its history kept, so the tile can then follow that repository.
//
//	bx import upstream --new-folder <folder> --to <address> [--onto <branch>] …
//
// The tile's own history is replayed with importupstream.go's machinery on
// top of the head of --onto (default the repository's default branch):
// each commit's tree is that head's tree with <folder> set to the commit's
// own tree, so the first commit adds the folder and nothing else of the
// repository changes. A history with merges (a template's, say) goes as
// one commit holding HEAD's files; --squash asks for that anyway.

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/xbin-dev/xbin/internal/gitsrc"
)

func upNewFolder(ctx context.Context, e upstreamEnv, o upstreamArgs, g *upGit, info io.Writer, base upImport, imported bool) error {
	folder := strings.TrimRight(o.newFolder, "/")
	if strings.HasPrefix(o.newFolder, "/") || folder == "." || !upValidFolder(folder) {
		return usageError("import upstream", "%q is not a folder to put the tile in: give a path in the repository such as tiles/calendar — relative, with no \"..\", \".\" or \".git\" part and no empty one", upClean(o.newFolder))
	}
	if imported {
		src, _, _ := sourceAddress(base.source, base.folder)
		return upFail(exitFailed, "this work tree was made from an import (version %s of %s): to send its changes to that repository, run bx import upstream without --new-folder", upShort(base.commit), upShowAddress(src))
	}
	commits, err := g.since(e.dir, "")
	if err != nil {
		return err
	}
	if len(commits) == 0 {
		return upFail(exitFailed, "this work tree has no commits: commit the tile's files first (git add -A && git commit), then send them")
	}
	ws, err := g.state(e.dir)
	if err != nil {
		return err
	}
	if len(ws.changed) > 0 && !o.dryRun {
		return upFail(exitFailed, "the work tree has uncommitted changes (%s): commit them first, or stash them — they would be left out (--dry-run shows what would be sent without them)", upNames(ws.changed))
	}
	plan := upPlanOf(commits, o.squash, true)
	branch := o.branch
	if !o.brSet {
		branch = "xbin/" + upTileName(e, g)
	}
	if err := upCheckBranch(g, e.dir, branch); err != nil {
		return err
	}
	squashMsg := upSquashMessage("Add "+folder,
		"The history of the xbin tile these files come from, as one commit:", plan)

	if o.patch {
		// No repository to read: the series adds the folder, so it applies
		// to any repository that hasn't one there.
		fmt.Fprintf(info, "The tile's history as a new folder %s:\n", folder)
		plan.print(info, true)
		upLeftOut(info, ws, true)
		tmp, err := upTempRepo(g, e)
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		first, err := g.readCommit(e.dir, commits[0].id)
		if err != nil {
			return err
		}
		onto, err := g.emptyCommit(first.committer)
		if err != nil {
			return err
		}
		gr, _, err := g.newGrafter("", folder)
		if err != nil {
			return err
		}
		head, err := upReplay(g, e, gr, onto, plan, squashMsg)
		if err != nil {
			return err
		}
		return upWritePatch(g, e, o, info, onto, head, plan.sent(), "a clone of any repository that has no "+folder+" yet")
	}

	to, err := checkPushAddress(o.to, e.dir)
	if err != nil {
		return usageError("import upstream", "%v", err)
	}
	toShow := upShowAddress(to)
	tmp, err := upTempRepo(g, e)
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	asked := []string{"refs/heads/" + branch}
	if o.onSet {
		asked = append(asked, "refs/heads/"+o.onto)
	}
	refs, err := g.lsRemote(to, asked...)
	if err != nil {
		if err == upInterrupted {
			return err
		}
		return upFail(exitFailed, "couldn't reach %s: %v", toShow, err)
	}
	onto, empty := o.onto, false
	switch {
	case o.onSet && refs.tips["refs/heads/"+onto] == "":
		return upFail(exitFailed, "%s has no branch %s: name one it has with --onto, or leave --onto out for its default branch", toShow, onto)
	case o.onSet:
	case refs.tips["HEAD"] == "":
		// HEAD names no commit: an empty repository — or one whose HEAD
		// is unborn while other branches exist, which needs --onto
		heads, err := g.tmp(nil, nil, "ls-remote", "--heads", "--", to)
		if err != nil {
			return upFail(exitFailed, "couldn't reach %s: %v", toShow, err)
		}
		if upTrim(heads) != "" {
			return upFail(exitFailed, "%s's HEAD names no commit, so its default branch can't be read: name the branch to go on top of with --onto <branch>", toShow)
		}
		onto, empty = refs.defaultBranch, true
	case refs.defaultBranch == "":
		return upFail(exitFailed, "%s doesn't say which branch is its default: name the branch to go on top of with --onto <branch>", toShow)
	default:
		onto = refs.defaultBranch
	}
	ontoTip := ""
	if !empty {
		fmt.Fprintf(info, "Reading %s from %s…\n", onto, toShow)
		if ontoTip, err = g.fetchBranch(to, onto); err != nil {
			if err == upInterrupted {
				return err
			}
			return upFail(exitFailed, "couldn't read %s from %s: %v", onto, toShow, err)
		}
	}
	gr, there, err := g.newGrafter(ontoTip, folder)
	if err != nil {
		return upFail(exitFailed, "%s can't take the folder %s on %s: %v", toShow, folder, onto, err)
	}
	if there != "" {
		return upFail(exitFailed, "%s already has %s on %s: to send changes to it, the tile must follow that repository first (bx import attach %s), then bx import upstream sends them",
			toShow, folder, onto, upAttachSpec(to, folder))
	}

	if !empty {
		fmt.Fprintf(info, "New folder %s in %s, on %s at %s (nothing else there changes).\n", folder, toShow, onto, upShort(ontoTip))
	} else {
		fmt.Fprintf(info, "New folder %s in %s, which has no commits yet: these start its history.\n", folder, toShow)
	}
	plan.print(info, true)
	upLeftOut(info, ws, true)
	head, err := upReplay(g, e, gr, ontoTip, plan, squashMsg)
	if err != nil {
		return err
	}
	pr, prOK := pullRequestURL(to, to, onto, branch)
	pushed, err := upDeliver(ctx, e, g, o, info, upTarget{
		to: to, branch: branch, tip: refs.tips["refs/heads/"+branch], head: head, n: plan.sent(), pr: pr, prOK: prOK,
		noPR: empty, // no branch to merge into yet
	})
	if err != nil || !pushed {
		return err
	}
	if empty {
		fmt.Fprintf(info, "Next: make %s the default branch of %s (it has no other yet),\n", branch, toShow)
	} else {
		fmt.Fprintf(info, "Next: merge %s into %s at %s,\n", branch, onto, toShow)
	}
	fmt.Fprintf(info, "then tag a release, %s/v1.0.0 or v1.0.0 (an import follows the version tags),\n", folder)
	fmt.Fprintf(info, "then make this tile follow it: bx import attach %s\n", upAttachSpec(to, folder))
	return nil
}

// upAttachSpec is the source to give `bx import attach` for folder of the
// repository at addr: the Go-style path on the hosts whose repositories
// are always owner/repo (an import reads them over https), else the
// address with //folder, as xbind writes a spec (gitsrc.Parse).
func upAttachSpec(addr, folder string) string {
	if w, ok := upParseWebRepo(addr); ok && strings.Count(w.path, "/") == 1 {
		switch w.host {
		case "github.com", "codeberg.org", "bitbucket.org":
			return w.host + "/" + w.path + "/" + folder
		}
	}
	if c, err := gitsrc.Parse(addr + "//" + folder); err == nil && len(c.Splits) == 1 {
		return c.Splits[0].Spec
	}
	return addr + "//" + folder
}
