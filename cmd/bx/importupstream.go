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
// git and credentials. The daemon is not involved: no API call, nothing
// read from xbind (importupstream_git.go has the git side,
// importupstream_pr.go the addresses).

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

const importUpstreamUsage = `  bx import upstream [--to <address>] [--branch <name>] [--patch [<file>]] [--dry-run] [--yes]
                                        in an imported tile's work tree: send the commits
                                        made since the imported version to the tile's
                                        repository as a branch (default xbin/<tile>), with
                                        your own git credentials, and print where to open
                                        the pull request; --to another address (a fork, an
                                        ssh address); --patch: write them as a patch series
                                        (mbox, stdout or <file>) instead of pushing
`

// importCmdUsage is `bx import`'s usage while upstream is its only
// subcommand.
const importCmdUsage = "bx import upstream [--to <address>] [--branch <name>] [--patch [<file>]] [--dry-run] [--yes]"

func init() {
	// The `import` command of its own, until the one that holds the other
	// import subcommands registers (it then calls runImportUpstream for
	// "upstream"; a file sorted before this one registers first).
	if _, ok := moreCmds["import"]; !ok {
		moreCmds["import"] = cmdImportUpstreamOnly
	}
	dcUsage["import upstream"] = importCmdUsage
}

func cmdImportUpstreamOnly(args []string) error {
	if len(args) == 0 || args[0] != "upstream" {
		fmt.Fprintln(os.Stderr, "usage: "+importCmdUsage)
		os.Exit(exitUsage)
	}
	if code := runImportUpstream(args[1:]); code != 0 {
		os.Exit(code)
	}
	return nil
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
		terminal: term.IsTerminal(int(os.Stdin.Fd()))}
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
	to, branch    string
	patch         bool
	patchFile     string // "" or "-": stdout
	dryRun, yes   bool
	help          bool
	toSet, brSet  bool
	patchToStdout bool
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
		case "--patch":
			o.patch = true
			switch {
			case hasVal:
				o.patchFile = val
			case i+1 < len(args) && (args[i+1] == "-" || !strings.HasPrefix(args[i+1], "-")):
				i++
				o.patchFile = args[i]
			}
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
	if o.patch && (o.toSet || o.brSet) {
		return o, usage("--patch writes the commits instead of pushing them: it takes no --to or --branch")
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

	// The work tree and the version it was made from.
	if _, err := g.wt(e.dir, "rev-parse", "--show-toplevel"); err != nil {
		if err == upInterrupted {
			return err
		}
		return upFail(exitFailed, "%s is not in a git work tree: run bx import upstream in the imported tile's directory (its terminal starts there)", e.dir)
	}
	if _, err := g.wt(e.dir, "rev-parse", "--verify", "-q", "HEAD^{commit}"); err != nil {
		return upFail(exitFailed, "this work tree has no commits, so it wasn't made from an import: bx import upstream sends the commits made in an imported tile's work tree since its version")
	}
	base, ok, err := g.findImport(e.dir)
	if err != nil {
		return err
	}
	if !ok {
		return upFail(exitFailed, "this work tree wasn't made from an import: none of its commits is an import commit (xbind writes one, with an %s trailer, when it fills an imported tile's work tree)", upTrailerCommit)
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
	var merge *upCommit
	for i := range commits {
		if len(commits[i].parents) != 1 && merge == nil {
			merge = &commits[i]
		}
	}
	squash := merge != nil
	head := commits[len(commits)-1]
	if squash && head.tree == base.tree {
		return upFail(exitFailed, "nothing to send: the work tree's files are the imported version's (its commits since cancel out)%s", upUncommittedHint(ws))
	}
	if len(ws.changed) > 0 && !o.dryRun {
		return upFail(exitFailed, "the work tree has uncommitted changes (%s): commit them first, or stash them — they would be left out (--dry-run shows what would be sent without them)", upNames(ws.changed))
	}

	// Where it goes.
	to := src
	if o.toSet {
		if to, err = checkPushAddress(o.to, e.dir); err != nil {
			return usageError("import upstream", "%v", err)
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
	if squash {
		own := upOwnCommits(commits)
		fmt.Fprintf(info, "The history since has a merge (%s %s), so %s go as one commit of their combined change:\n",
			upShort(merge.id), upClean(merge.subject), upPlural(len(own), "commit"))
		for _, c := range own {
			fmt.Fprintf(info, "  %s %s\n", upShort(c.id), upClean(c.subject))
		}
	} else {
		fmt.Fprintf(info, "%s to send:\n", upPlural(len(commits), "commit"))
		for _, c := range commits {
			fmt.Fprintf(info, "  %s %s\n", upShort(c.id), upClean(c.subject))
		}
	}
	if len(ws.changed) > 0 {
		fmt.Fprintf(info, "Left out: uncommitted changes (%s).\n", upNames(ws.changed))
	}
	if len(ws.untracked) > 0 {
		fmt.Fprintf(info, "Left out: %s git doesn't track (%s); git add and commit them to send them.\n",
			upPlural(len(ws.untracked), "file"), upNames(ws.untracked))
	}

	// The replay, in a temporary repository that every exit removes.
	tmp, err := os.MkdirTemp(e.tmp, "bx-import-upstream-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	objects, err := g.wt(e.dir, "rev-parse", "--path-format=absolute", "--git-path", "objects")
	if err != nil {
		return err
	}
	if err := g.newRepo(tmp, upTrim(objects)); err != nil {
		return err
	}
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
	newHead, err := upReplay(g, e, gr, onto, base, commits, squash)
	if err != nil {
		return err
	}
	n := len(commits)
	if squash {
		n = 1
	}

	if o.patch {
		if o.dryRun {
			fmt.Fprintf(info, "dry run: would write %s as a patch series to %s; nothing written\n", upPlural(n, "commit"), upPatchName(o))
			return nil
		}
		mbox, err := g.tmp(nil, nil, "format-patch", "--stdout", "--no-cover-letter", "--no-signoff", onto+".."+newHead, "--")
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
		fmt.Fprintf(info, "Wrote %s to %s: its paths are the repository's, so it applies with git am in a clone of %s.\n",
			upPlural(n, "commit"), upPatchName(o), srcShow)
		return nil
	}

	refs, err := g.lsRemote(to, branch)
	if err != nil {
		if err == upInterrupted {
			return err
		}
		return upFail(exitFailed, "couldn't reach %s: %v", upShowAddress(to), err)
	}
	defaultBranch := refs.defaultBranch
	if to != src {
		if r, err := g.lsRemote(src, ""); err == nil {
			defaultBranch = r.defaultBranch
		} else if err == upInterrupted {
			return err
		} else {
			defaultBranch = ""
		}
	}
	pr, prOK := pullRequestURL(src, to, defaultBranch, branch)
	toShow := upShowAddress(to)

	switch {
	case refs.tip == newHead:
		fmt.Fprintf(info, "%s already has these commits as %s: nothing to push.\n", toShow, branch)
		upPrintPR(info, pr, prOK, branch, toShow)
		return nil
	case o.dryRun:
		state := "a new branch there"
		if refs.tip != "" {
			state = fmt.Sprintf("it has that branch already, at %s: git refuses the push unless these commits extend it", upShort(refs.tip))
		}
		fmt.Fprintf(info, "dry run: would push %s to %s as %s (%s); nothing pushed\n", upPlural(n, "commit"), toShow, branch, state)
		if prOK {
			fmt.Fprintf(info, "Then open a pull request: %s\n", pr)
		}
		return nil
	}
	if !o.yes {
		q := fmt.Sprintf("Push %s to %s as %s?", upPlural(n, "commit"), toShow, branch)
		if !e.terminal {
			return upFail(exitNotConfirmed, "not confirmed: %s — without a terminal, add --yes when the person asked for it", strings.TrimSuffix(q, "?"))
		}
		fmt.Fprintf(e.err, "%s [y/N] ", q)
		ok, err := upReadYes(ctx, e.in)
		if err != nil {
			return err
		}
		if !ok {
			return upFail(exitNotConfirmed, "not confirmed: nothing pushed")
		}
	}
	if err := g.push(to, newHead, branch); err != nil {
		switch {
		case err == upInterrupted:
			return upFail(exitFailed, "interrupted while pushing: ask %s whether %s arrived (git ls-remote %s %s)", toShow, branch, to, branch)
		case refs.tip != "" && strings.Contains(err.Error(), "[rejected]"):
			return upFail(exitRefused, "%s already has a branch %s, and these commits don't extend it: name another with --branch <name> (bx never replaces a branch)", toShow, branch)
		case strings.Contains(err.Error(), "shallow update not allowed"):
			return upFail(exitFailed, "%s doesn't have version %s yet, which these commits build on: bring it up to date with %s (a fork: sync it at the host), then run this again", toShow, upShort(base.commit), srcShow)
		}
		return upFail(exitFailed, "the push to %s failed: %v", toShow, err)
	}
	fmt.Fprintf(info, "Pushed %s to %s as %s.\n", upPlural(n, "commit"), toShow, branch)
	upPrintPR(info, pr, prOK, branch, toShow)
	return nil
}

// upReplay makes the commits on onto: one per commit, each the
// repository's tree with the folder swapped for the commit's own tree; or,
// when the history has merges, one commit of the difference between the
// import commit's files and HEAD's.
func upReplay(g *upGit, e upstreamEnv, gr *upGrafter, onto string, base upImport, commits []upCommit, squash bool) (string, error) {
	prev := onto
	if !squash {
		for _, c := range commits {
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
	head := commits[len(commits)-1]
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
	return g.commitTree(tree, onto, author, committer, "", upSquashMessage(base, commits))
}

func upVarIdent(g *upGit, dir, which string) (upIdent, bool) {
	out, err := g.wt(dir, "var", which)
	if err != nil {
		return upIdent{}, false
	}
	return upParseIdent(upTrim(out))
}

// upOwnCommits are the commits since that are not merges: the person's.
func upOwnCommits(commits []upCommit) []upCommit {
	var own []upCommit
	for _, c := range commits {
		if len(c.parents) == 1 {
			own = append(own, c)
		}
	}
	return own
}

// upSquashMessage is the squashed commit's message: the one commit's subject
// or how many there are, then every subject, oldest first.
func upSquashMessage(base upImport, commits []upCommit) []byte {
	own := upOwnCommits(commits)
	name := base.folder // its last segment: calendar
	if name == "." {
		name = strings.TrimSuffix(base.source, ".git")
	}
	name = name[strings.LastIndexByte(name, '/')+1:]
	var b strings.Builder
	switch len(own) {
	case 0:
		b.WriteString(name + ": changes made in xbin\n")
	case 1:
		b.WriteString(upClean(own[0].subject) + "\n")
	default:
		b.WriteString(name + ": " + strconv.Itoa(len(own)) + " changes made in xbin\n")
	}
	b.WriteString("\nThe history these come from has merges, so they are one commit of their\ncombined change:\n\n")
	for _, c := range own {
		b.WriteString("- " + upClean(c.subject) + "\n")
	}
	return []byte(b.String())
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
	if branch == "" || strings.HasPrefix(branch, "-") {
		return usageError("import upstream", "%q is not a branch name to push to: give one like xbin/calendar (it can't start with \"-\")", branch)
	}
	if _, err := g.exec(dir, g.env, nil, "check-ref-format", "refs/heads/"+branch); err != nil {
		if err == upInterrupted {
			return err
		}
		return usageError("import upstream", "%q is not a branch name git accepts (git check-ref-format): give one like xbin/calendar", upClean(branch))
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
