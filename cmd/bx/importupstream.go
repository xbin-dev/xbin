package main

// importupstream.go — bx import upstream (D292): send the commits made in
// an imported tile's work tree to the tile's repository as a branch, and
// say where to open the pull request.
//
// An imported tile's code is a repository's; its work tree is filled from
// the version the tile runs, as a git repository whose first commit is that
// version's import commit (trailers Xbin-Import-Source, -Commit, -Folder).
// The commits since are the person's change. This command replays them
// onto the repository's own commit that import commit names (under the
// folder, for a folder import) and pushes the result with the person's own
// git and credentials. With --new-folder it does the same for a tile that
// isn't imported: its whole history becomes a new folder of a repository
// (importupstream_newfolder.go). The daemon does none of it; it is asked one
// thing when it is in reach — what the tile follows — because where the
// commits go is otherwise a commit's word (importupstream_trust.go has what
// is trusted, importupstream_git.go the git side, importupstream_pr.go the
// addresses).

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/term"
)

const importUpstreamUsage = `  bx import upstream [--to <address>] [--branch <name>] [--squash] [--patch [<file>]] [--dry-run] [--yes]
                                        in an imported tile's work tree: send the commits
                                        made since the imported version to the tile's
                                        repository as a branch (default xbin/<tile>), with
                                        your own git credentials, and print where to open
                                        the pull request; --to another address (a fork, an
                                        ssh address); --squash: as one commit; --patch: write
                                        them as a patch series (mbox, stdout or <file>)
                                        instead of pushing
  bx import upstream --new-folder <folder> --to <address> [--onto <branch>] [--branch <name>]
             [--squash] [--patch [<file>]] [--dry-run] [--yes]
                                        in a tile that isn't imported: send its history as
                                        a new folder of that repository, on top of --onto
                                        (default its default branch); then merge it, tag a
                                        release, and make the tile follow it
`

// importCmdUsage is bx import upstream's usage lines (import.go dispatches
// bx import, and hands upstream its arguments).
const importCmdUsage = "bx import upstream [--to <address>] [--branch <name>] [--squash] [--patch [<file>]] [--dry-run] [--yes]\n" +
	"       bx import upstream --new-folder <folder> --to <address> [--onto <branch>] [--branch <name>] [--squash] [--patch [<file>]] [--dry-run] [--yes]"

func init() {
	dcUsage["import upstream"] = importCmdUsage
}

// runImportUpstream runs `bx import upstream <args>` in the current
// directory and answers its exit code (deployclient.go's: 1 failed, 2
// usage, 3 refused, 4 not confirmed), having printed any error.
func runImportUpstream(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "bx:", err)
		return exitFailed
	}
	e := upstreamEnv{dir: dir, tile: os.Getenv("XBIN_COMPONENT"), out: os.Stdout, err: os.Stderr, in: os.Stdin,
		terminal: term.IsTerminal(int(os.Stdin.Fd())), record: upAskRecord}
	if !e.terminal {
		// no one to answer a prompt: git fails at once where it would ask
		e.env = append(e.env, "GIT_TERMINAL_PROMPT=0")
	}
	return e.exit(importUpstream(ctx, e, args))
}

// upstreamEnv is what the command runs in; the tests make their own.
type upstreamEnv struct {
	dir      string   // where it runs: the work tree, or a directory in it
	tmp      string   // where the temporary repository goes ("" = $TMPDIR)
	env      []string // added to the environment of every git run
	tile     string   // $XBIN_COMPONENT: the terminal's tile
	out, err io.Writer
	in       io.Reader
	terminal bool // stdin is a terminal: a person can answer [y/N]
	// record asks xbind what tile follows; ok is false when xbind can't be
	// asked or doesn't say. nil: nobody to ask.
	record func(tile string) (rec upRecord, ok bool)
}

func (e upstreamEnv) exit(err error) int {
	if err == nil {
		return 0
	}
	fmt.Fprintln(e.err, "bx:", err)
	var d *dcError
	if errors.As(err, &d) {
		return d.code
	}
	return exitFailed
}

type upstreamArgs struct {
	to, branch, onto      string
	newFolder             string
	patch, squash         bool
	patchFile             string // "" or "-": stdout
	dryRun, yes           bool
	help                  bool
	toSet, brSet, onSet   bool
	newSet, patchToStdout bool
}

func upFail(code int, format string, a ...any) error {
	return &dcError{code: code, msg: fmt.Sprintf(format, a...)}
}

func parseUpstreamArgs(args []string) (upstreamArgs, error) {
	var o upstreamArgs
	usage := func(format string, a ...any) error {
		return usageError("import upstream", format, a...)
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, val, hasVal := a, "", false
		if strings.HasPrefix(a, "--") {
			name, val, hasVal = strings.Cut(a, "=")
			if !hasVal {
				name = a
			}
		}
		value := func() (string, error) {
			if hasVal {
				return val, nil
			}
			if i+1 >= len(args) {
				return "", usage("%s needs a value", name)
			}
			i++
			return args[i], nil
		}
		var err error
		switch name {
		case "--to":
			o.to, err = value()
			o.toSet = true
		case "--branch":
			o.branch, err = value()
			o.brSet = true
		case "--onto":
			o.onto, err = value()
			o.onSet = true
		case "--new-folder":
			o.newFolder, err = value()
			o.newSet = true
		case "--patch":
			o.patch = true
			switch {
			case hasVal:
				o.patchFile = val
			case i+1 < len(args) && (args[i+1] == "-" || !strings.HasPrefix(args[i+1], "-")):
				i++
				o.patchFile = args[i]
			}
		case "--squash":
			o.squash = true
		case "--dry-run":
			o.dryRun = true
		case "--yes":
			o.yes = true
		case "-h", "--help":
			o.help = true
		default:
			if strings.HasPrefix(a, "-") {
				return o, usage("unknown flag %s", a)
			}
			return o, usage("unexpected argument %q", a)
		}
		if err != nil {
			return o, err
		}
	}
	switch {
	case o.patch && (o.toSet || o.brSet || o.onSet):
		return o, usage("--patch writes the commits instead of pushing them: it takes no --to, --onto or --branch")
	case o.onSet && !o.newSet:
		return o, usage("--onto names the branch a new folder goes on top of: it goes with --new-folder (an imported tile's commits go on the version it was imported at)")
	case o.newSet && !o.toSet && !o.patch:
		return o, usage("--new-folder needs --to <address>: the repository the tile's folder goes into (or --patch, to write the commits as patches instead)")
	}
	if o.onSet {
		if err := upCheckBranchName(o.onto); err != nil {
			return o, err
		}
	}
	o.patchToStdout = o.patch && (o.patchFile == "" || o.patchFile == "-")
	return o, nil
}

func importUpstream(ctx context.Context, e upstreamEnv, args []string) error {
	o, err := parseUpstreamArgs(args)
	if err != nil {
		return err
	}
	if o.help {
		fmt.Fprint(e.out, importUpstreamUsage)
		return nil
	}
	info := e.out
	if o.patchToStdout {
		info = e.err // the series is stdout
	}
	g := &upGit{ctx: ctx, env: append(os.Environ(), e.env...)}

	// The work tree, and the version it was made from if it was.
	if _, err := g.wt(e.dir, "rev-parse", "--show-toplevel"); err != nil {
		if err == upInterrupted {
			return err
		}
		return upFail(exitFailed, "%s is not in a git work tree: run bx import upstream in the tile's directory (its terminal starts there)", e.dir)
	}
	if _, err := g.wt(e.dir, "rev-parse", "--verify", "-q", "HEAD^{commit}"); err != nil {
		if o.newSet {
			return upFail(exitFailed, "this work tree has no commits: commit the tile's files first (git add -A && git commit), then send them")
		}
		return upFail(exitFailed, "this work tree has no commits, so it wasn't made from an import: bx import upstream sends the commits made in an imported tile's work tree since its version")
	}
	base, passed, imported, err := g.findImport(e.dir)
	if err != nil {
		return err
	}
	if o.newSet {
		return upNewFolder(ctx, e, o, g, info, base, imported)
	}
	if !imported {
		also := ""
		if len(passed) > 0 {
			also = fmt.Sprintf(" (%s carries an import's trailers, but its history doesn't lead back through import commits alone: it isn't one xbind made)", upShort(passed[0].id))
		}
		return upFail(exitFailed, "this work tree wasn't made from an import: none of its commits is an import commit (xbind writes one, with an %s trailer, when it fills an imported tile's work tree)%s. To put this tile's code into a repository as a new folder, run bx import upstream --new-folder <folder> --to <address>", upTrailerCommit, also)
	}
	src, srcShow, err := sourceAddress(base.source, base.folder)
	if err != nil {
		return upFail(exitFailed, "the import commit %s names a source bx can't read: %v", upShort(base.id), err)
	}
	commits, err := g.since(e.dir, base.id)
	if err != nil {
		return err
	}
	ws, err := g.state(e.dir)
	if err != nil {
		return err
	}
	if len(commits) == 0 {
		return upFail(exitFailed, "nothing to send: the work tree has no commits beyond the imported version%s", upUncommittedHint(ws))
	}
	plan := upPlanOf(commits, o.squash, false)
	if plan.squash && commits[len(commits)-1].tree == base.tree {
		return upFail(exitFailed, "nothing to send: the work tree's files are the imported version's (its commits since cancel out)%s", upUncommittedHint(ws))
	}
	if len(ws.changed) > 0 && !o.dryRun {
		return upFail(exitFailed, "the work tree has uncommitted changes (%s): commit them first, or stash them — they would be left out (--dry-run shows what would be sent without them)", upNames(ws.changed))
	}

	// Where it goes: the repository the import commit names, or --to. A
	// source xbind's record of the tile doesn't confirm is a commit's word
	// only: it is refused as a destination, and never dialed — the person's
	// --to is then where the version is read from too.
	to := src
	if o.toSet {
		if to, err = checkPushAddress(o.to, e.dir); err != nil {
			return usageError("import upstream", "%v", err)
		}
	}
	if !o.patch {
		confirmed, err := upCheckDestination(e, o, src, srcShow)
		if err != nil {
			return err
		}
		if !confirmed {
			fmt.Fprintf(info, "xbind doesn't say this tile follows %s: nothing is read from there, only from %s.\n", upClean(srcShow), upShowAddress(to))
			src = to
		}
	}
	branch := o.branch
	if !o.brSet {
		branch = "xbin/" + upTileName(e, g)
	}
	if err := upCheckBranch(g, e.dir, branch); err != nil {
		return err
	}

	// The report: what goes.
	where := "the repository's root"
	if base.folder != "." {
		where = "the folder " + base.folder
	}
	fmt.Fprintf(info, "Imported version: %s of %s, %s (import commit %s)\n", upShort(base.commit), srcShow, where, upShort(base.id))
	upPassedOver(info, passed)
	plan.print(info, false)
	upLeftOut(info, ws, false)
	if !o.patch {
		fmt.Fprintf(info, "Destination: %s, branch %s\n", upShowAddress(to), branch)
	}

	// The replay, in a temporary repository that every exit removes.
	tmp, err := upTempRepo(g, e)
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	var onto string
	var gr *upGrafter
	if o.patch {
		// A patch needs no fetch: the folder's files at the import are the
		// import commit's, so the series is made on a commit holding only
		// them, at the folder — its paths are the repository's.
		if gr, _, err = g.newGrafter("", base.folder); err != nil {
			return err
		}
		ic, err := g.readCommit(e.dir, base.id)
		if err != nil {
			return err
		}
		tree, err := gr.graft(base.tree)
		if err != nil {
			return err
		}
		if onto, err = g.commitTree(tree, "", ic.author, ic.committer, "", []byte(upClean(base.subject)+"\n")); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(info, "Reading %s from %s…\n", upShort(base.commit), upShowAddress(src))
		err := g.fetchCommit(src, base.commit)
		if err != nil && err != upInterrupted && to != src {
			fmt.Fprintf(info, "%s didn't give it (%s); trying %s…\n", upShowAddress(src), upFirstLine(err), upShowAddress(to))
			err = g.fetchCommit(to, base.commit)
		}
		if err == upInterrupted {
			return err
		}
		if err != nil {
			return upFail(exitFailed, "couldn't read version %s of %s: %v\nIf the repository needs a credential your git doesn't have for that address, give one it does have with --to (an ssh address, say); or write the commits as patches with --patch, which needs no access", upShort(base.commit), upShowAddress(src), err)
		}
		var folderTree string
		if gr, folderTree, err = g.newGrafter(base.commit, base.folder); err != nil {
			return upFail(exitFailed, "%s at %s: %v", upShowAddress(src), upShort(base.commit), err)
		}
		if folderTree != base.tree {
			return upFail(exitFailed, "the import commit %s doesn't hold the files of %s at %s in %s: this work tree's commits can't be replayed there (was the import commit itself changed, by an amend or a rebase?)",
				upShort(base.id), where, upShort(base.commit), upShowAddress(src))
		}
		onto = base.commit
	}
	squashMsg := upSquashMessage(upChangesSubject(base, plan), upChangesWhy(plan), plan)
	newHead, err := upReplay(g, e, gr, onto, plan, squashMsg)
	if err != nil {
		return err
	}

	if o.patch {
		return upWritePatch(g, e, o, info, onto, newHead, plan.sent(), "a clone of "+srcShow)
	}
	refs, err := g.lsRemote(to, "refs/heads/"+branch)
	if err != nil {
		if err == upInterrupted {
			return err
		}
		return upFail(exitFailed, "couldn't reach %s: %v", upShowAddress(to), err)
	}
	defaultBranch := refs.defaultBranch
	if to != src {
		if r, err := g.lsRemote(src); err == nil {
			defaultBranch = r.defaultBranch
		} else if err == upInterrupted {
			return err
		} else {
			defaultBranch = ""
		}
	}
	pr, prOK := pullRequestURL(src, to, defaultBranch, branch)
	_, err = upDeliver(ctx, e, g, o, info, upTarget{
		to: to, branch: branch, tip: refs.tips["refs/heads/"+branch], head: newHead, n: plan.sent(), pr: pr, prOK: prOK,
		behind: fmt.Sprintf("%s doesn't have version %s yet, which these commits build on: bring it up to date with %s (a fork: sync it at the host), then run this again",
			upShowAddress(to), upShort(base.commit), srcShow),
	})
	return err
}

// upPlan is what a run sends: the commits, and whether they go as one.
type upPlan struct {
	commits []upCommit
	squash  bool
	why     string // why they go as one: "has a merge (…)", "" for --squash
}

// upPlanOf reads the history to send. A merge — or a second history
// joined in: a commit without parents that isn't where a whole history
// starts (fromRoot) — makes it go as one commit, as --squash does.
func upPlanOf(commits []upCommit, squash, fromRoot bool) upPlan {
	p := upPlan{commits: commits}
	for i, c := range commits {
		if len(c.parents) >= 2 {
			p.squash, p.why = true, fmt.Sprintf("has a merge (%s %s)", upShort(c.id), upClean(c.subject))
			break
		}
		if len(c.parents) == 0 && !(fromRoot && i == 0) {
			p.squash, p.why = true, fmt.Sprintf("joins another history (%s %s)", upShort(c.id), upClean(c.subject))
			break
		}
	}
	if squash {
		p.squash = true
	}
	return p
}

// sent is how many commits go.
func (p upPlan) sent() int {
	if p.squash {
		return 1
	}
	return len(p.commits)
}

// own are the commits that are not merges.
func (p upPlan) own() []upCommit {
	var own []upCommit
	for _, c := range p.commits {
		if len(c.parents) < 2 {
			own = append(own, c)
		}
	}
	return own
}

// print is the plan in the report; whole: the tile's whole history (a
// new folder) rather than the commits since an import.
func (p upPlan) print(w io.Writer, whole bool) {
	what := upPlural(len(p.own()), "commit")
	switch {
	case !p.squash:
		fmt.Fprintf(w, "%s to send:\n", upPlural(len(p.commits), "commit"))
	case whole && p.why != "":
		fmt.Fprintf(w, "The tile's history %s, so its %s go as one commit holding its files:\n", p.why, what)
	case whole:
		fmt.Fprintf(w, "--squash: the tile's %s go as one commit holding its files:\n", what)
	case p.why != "":
		fmt.Fprintf(w, "The history since %s, so %s go as one commit of their combined change:\n", p.why, what)
	default:
		fmt.Fprintf(w, "--squash: %s go as one commit of their combined change:\n", what)
	}
	list := p.commits
	if p.squash {
		list = p.own()
	}
	for _, c := range list {
		fmt.Fprintf(w, "  %s %s\n", upShort(c.id), upClean(c.subject))
	}
}

// upLeftOut names what the commits don't carry: uncommitted changes (a dry
// run goes on without them), files git doesn't track, and for a new folder
// the files git ignores.
func upLeftOut(w io.Writer, ws upState, ignored bool) {
	if len(ws.changed) > 0 {
		fmt.Fprintf(w, "Left out: uncommitted changes (%s).\n", upNames(ws.changed))
	}
	if len(ws.untracked) > 0 {
		fmt.Fprintf(w, "Left out: %s git doesn't track (%s); git add and commit them to send them.\n",
			upPlural(len(ws.untracked), "file"), upNames(ws.untracked))
	}
	if ignored && len(ws.ignored) > 0 {
		fmt.Fprintf(w, "Left out: what git ignores (%s).\n", upNames(ws.ignored))
	}
}

// upTempRepo makes the temporary repository under $TMPDIR (e.tmp in
// tests), the work tree's objects its alternate; the caller removes the
// directory it answers.
func upTempRepo(g *upGit, e upstreamEnv) (string, error) {
	tmp, err := os.MkdirTemp(e.tmp, "bx-import-upstream-")
	if err != nil {
		return "", err
	}
	objects, err := g.wt(e.dir, "rev-parse", "--path-format=absolute", "--git-path", "objects")
	if err == nil {
		err = g.newRepo(tmp, upTrim(objects))
	}
	if err != nil {
		os.RemoveAll(tmp)
		return "", err
	}
	return tmp, nil
}

// upReplay makes the commits on onto ("" for none): one per commit, each
// the repository's tree with the folder swapped for the commit's own tree;
// or, squashed, one commit holding HEAD's tree there, with msg.
func upReplay(g *upGit, e upstreamEnv, gr *upGrafter, onto string, p upPlan, msg []byte) (string, error) {
	prev := onto
	if !p.squash {
		for _, c := range p.commits {
			rc, err := g.readCommit(e.dir, c.id)
			if err != nil {
				return "", err
			}
			tree, err := gr.graft(rc.tree)
			if err != nil {
				return "", err
			}
			if prev, err = g.commitTree(tree, prev, rc.author, rc.committer, rc.encoding, rc.msg); err != nil {
				return "", err
			}
		}
		return prev, nil
	}
	head := p.commits[len(p.commits)-1]
	hc, err := g.readCommit(e.dir, head.id)
	if err != nil {
		return "", err
	}
	// The person's identity, at HEAD's date: the same work squashes to the
	// same commit, so a second run finds it already pushed.
	author, committer := hc.author, hc.committer
	if a, ok := upVarIdent(g, e.dir, "GIT_AUTHOR_IDENT"); ok {
		author = upIdent{name: a.name, email: a.email, date: hc.committer.date}
	}
	if c, ok := upVarIdent(g, e.dir, "GIT_COMMITTER_IDENT"); ok {
		committer = upIdent{name: c.name, email: c.email, date: hc.committer.date}
	}
	tree, err := gr.graft(head.tree)
	if err != nil {
		return "", err
	}
	return g.commitTree(tree, onto, author, committer, "", msg)
}

func upVarIdent(g *upGit, dir, which string) (upIdent, bool) {
	out, err := g.wt(dir, "var", which)
	if err != nil {
		return upIdent{}, false
	}
	return upParseIdent(upTrim(out))
}

// upChangesSubject is a squashed change's subject: the one commit's, or how
// many there are, named after the folder (or the repository).
func upChangesSubject(base upImport, p upPlan) string {
	name := base.folder // its last segment: calendar
	if name == "." {
		name = strings.TrimSuffix(base.source, ".git")
	}
	name = name[strings.LastIndexByte(name, '/')+1:]
	switch own := p.own(); len(own) {
	case 0:
		return name + ": changes made in xbin"
	case 1:
		return upClean(own[0].subject)
	default:
		return name + ": " + strconv.Itoa(len(own)) + " changes made in xbin"
	}
}

func upChangesWhy(p upPlan) string {
	if p.why == "" {
		return "Sent as one commit of their combined change:"
	}
	return "The history these come from has merges, so they are one commit of their\ncombined change:"
}

// upSquashMessage is a squashed commit's message: subject, why, then every
// commit's subject, oldest first.
func upSquashMessage(subject, why string, p upPlan) []byte {
	var b strings.Builder
	b.WriteString(subject + "\n\n" + why + "\n\n")
	for _, c := range p.own() {
		b.WriteString("- " + upClean(c.subject) + "\n")
	}
	return []byte(b.String())
}

// upWritePatch writes onto..head as a patch series (format-patch), to the
// file --patch names or stdout; applyIn says where it applies.
func upWritePatch(g *upGit, e upstreamEnv, o upstreamArgs, info io.Writer, onto, head string, n int, applyIn string) error {
	if o.dryRun {
		fmt.Fprintf(info, "dry run: would write %s as a patch series to %s; nothing written\n", upPlural(n, "commit"), upPatchName(o))
		return nil
	}
	mbox, err := g.tmp(nil, nil, "format-patch", "--stdout", "--no-cover-letter", "--no-signoff", onto+".."+head, "--")
	if err != nil {
		return err
	}
	if o.patchToStdout {
		if _, err := e.out.Write(mbox); err != nil {
			return err
		}
	} else {
		p := o.patchFile
		if !filepath.IsAbs(p) {
			p = filepath.Join(e.dir, p)
		}
		if err := os.WriteFile(p, mbox, 0o644); err != nil {
			return err
		}
	}
	fmt.Fprintf(info, "Wrote %s to %s: its paths are the repository's, so it applies with git am in %s.\n",
		upPlural(n, "commit"), upPatchName(o), applyIn)
	return nil
}

// upTarget is a push to make: where, as what, and what to say.
type upTarget struct {
	to, branch string
	tip        string // the branch's tip there now; "" when it has none
	head       string // the commit to push
	n          int    // commits it adds
	pr         string // the pull-request page, when prOK
	prOK       bool
	noPR       bool   // nothing to open one against: say nothing of it
	behind     string // the sentence for a host that lacks the commit these build on
}

// upDeliver pushes t after the dry run, the question or --yes, never
// forced. pushed is true when the branch holds t.head afterwards.
func upDeliver(ctx context.Context, e upstreamEnv, g *upGit, o upstreamArgs, info io.Writer, t upTarget) (bool, error) {
	toShow := upShowAddress(t.to)
	switch {
	case t.tip == t.head:
		fmt.Fprintf(info, "%s already has these commits as %s: nothing to push.\n", toShow, t.branch)
		if !t.noPR {
			upPrintPR(info, t.pr, t.prOK, t.branch, toShow)
		}
		return true, nil
	case o.dryRun:
		state := "a new branch there"
		if t.tip != "" {
			state = fmt.Sprintf("it has that branch already, at %s: git refuses the push unless these commits extend it", upShort(t.tip))
		}
		fmt.Fprintf(info, "dry run: would push %s to %s as %s (%s); nothing pushed\n", upPlural(t.n, "commit"), toShow, t.branch, state)
		if t.prOK {
			fmt.Fprintf(info, "Then open a pull request: %s\n", t.pr)
		}
		return false, nil
	}
	if !o.yes {
		q := fmt.Sprintf("Push %s to %s as %s?", upPlural(t.n, "commit"), toShow, t.branch)
		if !e.terminal {
			return false, upFail(exitNotConfirmed, "not confirmed: %s — without a terminal, add --yes when the person asked for it", strings.TrimSuffix(q, "?"))
		}
		fmt.Fprintf(e.err, "%s [y/N] ", q)
		ok, err := upReadYes(ctx, e.in)
		if err != nil {
			return false, err
		}
		if !ok {
			return false, upFail(exitNotConfirmed, "not confirmed: nothing pushed")
		}
	}
	if err := g.push(t.to, t.head, t.branch); err != nil {
		switch {
		case err == upInterrupted:
			return false, upFail(exitFailed, "interrupted while pushing: ask %s whether %s arrived (git ls-remote %s %s)", toShow, t.branch, t.to, t.branch)
		case t.tip != "" && strings.Contains(err.Error(), "[rejected]"):
			return false, upFail(exitRefused, "%s already has a branch %s, and these commits don't extend it: name another with --branch <name> (bx never replaces a branch)", toShow, t.branch)
		case t.behind != "" && strings.Contains(err.Error(), "shallow update not allowed"):
			return false, upFail(exitFailed, "%s", t.behind)
		}
		return false, upFail(exitFailed, "the push to %s failed: %v", toShow, err)
	}
	fmt.Fprintf(info, "Pushed %s to %s as %s.\n", upPlural(t.n, "commit"), toShow, t.branch)
	if !t.noPR {
		upPrintPR(info, t.pr, t.prOK, t.branch, toShow)
	}
	return true, nil
}

// upTileName is the default branch's last part: the terminal's tile's last
// path segment, else the work tree's directory name, as a ref allows.
func upTileName(e upstreamEnv, g *upGit) string {
	name := e.tile
	if name == "" {
		if top, err := g.wt(e.dir, "rev-parse", "--show-toplevel"); err == nil {
			name = upTrim(top)
		}
	}
	name, _, _ = strings.Cut(filepath.Base(name), "+") // a deployment's: the tile's
	name = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
			return r
		}
		return '-'
	}, name)
	name = strings.Trim(name, "-.")
	if name == "" {
		return "tile"
	}
	return name
}

// upCheckBranch refuses a branch name git wouldn't take, and one starting
// with "-" (it would read as an option wherever it is typed again).
func upCheckBranch(g *upGit, dir, branch string) error {
	if err := upCheckBranchName(branch); err != nil {
		return err
	}
	if _, err := g.wt(dir, "check-ref-format", "refs/heads/"+branch); err != nil {
		if err == upInterrupted {
			return err
		}
		return usageError("import upstream", "%q is not a branch name git accepts (git check-ref-format): give one like xbin/calendar", upClean(branch))
	}
	return nil
}

// upCheckBranchName is the part of upCheckBranch that needs no git: the
// name is there and doesn't start with "-".
func upCheckBranchName(branch string) error {
	if branch == "" || strings.HasPrefix(branch, "-") {
		return usageError("import upstream", "%q is not a branch name: give one like xbin/calendar (it can't start with \"-\")", upClean(branch))
	}
	return nil
}

func upReadYes(ctx context.Context, in io.Reader) (bool, error) {
	ans := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(in).ReadString('\n')
		ans <- line
	}()
	select {
	case <-ctx.Done():
		return false, upInterrupted
	case line := <-ans:
		l := strings.ToLower(strings.TrimSpace(line))
		return l == "y" || l == "yes", nil
	}
}

func upPrintPR(w io.Writer, pr string, ok bool, branch, to string) {
	if ok {
		fmt.Fprintf(w, "Open a pull request: %s\n", pr)
		return
	}
	fmt.Fprintf(w, "Open a pull request (a merge request) from the branch %s at %s, on its web page.\n", branch, to)
}

func upPatchName(o upstreamArgs) string {
	if o.patchToStdout {
		return "stdout"
	}
	return o.patchFile
}

func upUncommittedHint(ws upState) string {
	if len(ws.changed) == 0 {
		return ""
	}
	return " (it has uncommitted changes: commit them to send them)"
}

func upPlural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}

// upNames is up to five paths, then how many more, fit for a terminal.
func upNames(paths []string) string {
	keep := paths
	if len(keep) > 5 {
		keep = keep[:5]
	}
	out := make([]string, len(keep))
	for i, p := range keep {
		out[i] = upClean(p)
	}
	s := strings.Join(out, ", ")
	if len(paths) > 5 {
		s += " and " + strconv.Itoa(len(paths)-5) + " more"
	}
	return s
}

func upFirstLine(err error) string {
	l, _, _ := strings.Cut(err.Error(), "\n")
	return l
}
