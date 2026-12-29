package broker

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/util"
)

// Component code & git endpoints for the Admin console and every person's
// tile window (D202): browse a component's files and its git history/diffs.
// Readable by an admin (any component), a person with read on the tile —
// what their terminal already shows them, and what the /c/ plane serves
// them — the component itself, or an element granted "code:<target>"
// (requireCodeRead). History comes from each component's OWN git repo
// (EnsureComponentRepos; the workspace is also a repo, decision D2) — the
// per-component repos are what make clone/import/templates/backups diffable.

var revRE = regexp.MustCompile(`^[0-9a-fA-F]{4,40}$`)

const maxFileBytes = 512 << 10

func (b *Broker) registerCode(srv *server.Server) {
	srv.RegisterAPI("GET /code/tree", b.apiCodeTree)
	srv.RegisterAPI("GET /code/file", b.apiCodeFile)
	srv.RegisterAPI("PUT /code/file", b.apiCodeFileWrite) // the tile window's editor (codewrite.go, D285)
	srv.RegisterAPI("GET /git/log", b.apiGitLog)
	srv.RegisterAPI("GET /git/diff", b.apiGitDiff)
	srv.RegisterAPI("GET /git/activity", b.apiGitActivity)
	srv.RegisterAPI("GET /git/remote-info", b.apiGitRemoteInfo)
	srv.RegisterAPI("POST /git/import", b.apiGitImport)
}

// component validates the ?component= query param and returns its OS dir:
// a directory reached from the workspace root without any symlink
// (fsutil.OpenIn). The path need not be a registered component, and a
// directory inside a tile is that tile's writers' to replace: one swapped
// for a link (apps/x/sub -> ../../data, or -> another tile's repo) is no
// component, whatever the link points at.
func (b *Broker) component(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	comp := strings.Trim(r.URL.Query().Get("component"), "/")
	if sealedRefused(w, sealedNone(comp, sealedNoSource)) {
		return "", "", false
	}
	if !util.ComponentPathOK(comp) {
		server.WriteError(w, http.StatusBadRequest, "bad component path")
		return "", "", false
	}
	d, err := fsutil.OpenIn(b.Reg.Root, comp, "")
	if err == nil {
		fi, serr := d.Stat()
		d.Close()
		if serr != nil || !fi.IsDir() {
			err = os.ErrNotExist
		}
	}
	if err != nil {
		server.WriteError(w, http.StatusNotFound, "no such component")
		return "", "", false
	}
	return comp, filepath.Join(b.Reg.Root, filepath.FromSlash(comp)), true
}

// tileGit runs a git subcommand in dir — a tile's directory, or one inside
// a tile (each component is its own repo, plans/lifecycle.md) — returning
// stdout (and, on failure, stderr as the error text). Confined (D78): a
// tile's .git is written from inside its sandboxes, so git reading that
// repo's config must never run as xbind — it runs in a throwaway sandbox
// that sees only dir, and binds (a repo to fetch from, read-only; nil for
// none).
//
// dir is named from root, the workspace root, and bound without following
// a link (confine.GitIn, D257): a tile's directory is its writers' to
// replace, a nested tile's path its parent's writers', and whatever checked
// the path before this call is over by the time the sandbox mounts. Bound
// by its path, a directory swapped for a link ran this git — a log, a
// diff, a config write — in another tile's repository. A repository of
// xbind's own (a template's, under .xbin) is runOwnGit's.
func tileGit(root, dir string, binds []sandbox.Bind, args ...string) (string, error) {
	return gitResult(confine.GitIn(context.Background(), root, dir, binds, args...))
}

// templateGit is tileGit for xbind's own repository of builtin template
// name, .xbin/template-repos/<name>: named from the directory that holds
// them — xbind's own, in no sandbox — with the name's own entry never
// followed, so whatever name a caller has (one read from a tile's git
// config, templateRemoteOf) the run is in a directory of that one.
func templateGit(root, name string, args ...string) (string, error) {
	repos := templateReposDir(root)
	return gitResult(confine.GitIn(context.Background(), repos, filepath.Join(repos, name), nil, args...))
}

// tileGitShown is tileGit for output a person is only shown — a diff, a
// history: git says what the tile's writers make it say, so at most max
// bytes are kept, cut there with no error (confine's Truncate) and cut
// reported; the panel says so. Output that is parsed into a decision goes
// through tileGit, where too much fails the run (confine.ErrOutputCap).
func tileGitShown(root, dir string, max int, args ...string) (out string, cut bool, err error) {
	out, err = gitResult(confine.GitCmd(context.Background(), confine.Cmd{Root: root, Dir: dir, MaxOutput: max + 1, Truncate: true}, args...))
	if len(out) > max {
		return out[:max], true, err
	}
	return out, false, err
}

// codeShownMax bounds what the Code panel's git answers carry (/git/diff,
// /git/log): confine's default bound. A var for the tests.
var codeShownMax = 64 << 20

// gitResult wraps a confined git's failure as a gitError.
func gitResult(out string, err error) (string, error) {
	if err != nil {
		msg := strings.TrimSpace(err.Error())
		if msg == "" {
			msg = "git failed"
		}
		return out, &gitError{msg, err}
	}
	return out, nil
}

// gitError is a confined git's failure in its own words; it unwraps to
// confine's error (an *ExitError, ErrOutputCap, ErrUnavailable).
type gitError struct {
	msg string
	err error
}

func (e *gitError) Error() string { return e.msg }
func (e *gitError) Unwrap() error { return e.err }

func isRepo(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git")) // the name, never where a link there points: git reads it, confined
	return err == nil
}

// initLocks has a lock for each directory gitInitComponent was asked about.
var initLocks sync.Map

// gitInitComponent makes a component directory its own git repo with a baseline
// commit, unless it already is one. Idempotent and non-destructive: a component
// terminal edits + commits inside this repo even though the workspace root is
// read-only to it (plans/runtime.md). The identity is only for the baseline
// commit; the owner/agents author later commits. Asked for one directory
// twice at once (a session opening while a tile is made), the second waits:
// what it finds then has its baseline.
func gitInitComponent(root, dir string) error {
	mu, _ := initLocks.LoadOrStore(dir, new(sync.Mutex))
	mu.(*sync.Mutex).Lock()
	defer mu.(*sync.Mutex).Unlock()
	if isRepo(dir) {
		return nil
	}
	if _, err := tileGit(root, dir, nil, "init", "-q", "-b", "main"); err != nil {
		return err
	}
	_, _ = tileGit(root, dir, nil, "add", "-A")
	_, _ = tileGit(root, dir, nil,
		"-c", "user.email=xbin@localhost", "-c", "user.name=xbin",
		"commit", "-q", "--allow-empty", "-m", "initial commit")
	return nil
}

// EnsureComponentRepos gives every component its own git repo (idempotent). Run
// at start and after structural changes so new/imported/instantiated components
// are versioned; existing ones are migrated on first sight.
func (b *Broker) EnsureComponentRepos() {
	for _, c := range b.Reg.Components() {
		if c.Sealed {
			continue // xbind's own read-only tree, no repo (D227)
		}
		if c.Unfilled {
			// An imported tile whose work tree was never filled (D288): the
			// directory holds no code, and is made a repository only when an
			// editable deployment fills it, from the import's own commit.
			continue
		}
		if err := gitInitComponent(b.Reg.Root, c.Dir); err != nil {
			slog.Debug("git init component", "path", c.Path, "err", err)
		}
	}
}

// EnsureTileRepo makes tile a repository of its own, where it isn't one yet:
// it was written into the workspace by hand since xbind started, and is no
// structure change of xbind's. A session on it asks before it opens
// (term.Manager.TileRepo): its agent is told that a tile is one, and only
// in one are its changes read. That tile alone is looked at. One that is
// being made just now is its maker's, who gives it the history it should
// have (SeedInstanceRepo, a clone).
func (b *Broker) EnsureTileRepo(tile string) {
	c, ok := b.Reg.Component(tile)
	if !ok || c.Sealed || c.Unfilled || b.creatingAt(tile) { // (EnsureComponentRepos)
		return
	}
	if err := gitInitComponent(b.Reg.Root, c.Dir); err != nil {
		slog.Warn("a tile couldn't be made a git repository", "tile", tile, "err", err)
	}
}

// componentRemote returns a component repo's origin URL, or "" if none/no repo.
func componentRemote(root, dir string) string {
	if !isRepo(dir) {
		return ""
	}
	out, err := tileGit(root, dir, nil, "remote", "get-url", "origin")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// codeGrantAllows reports whether element `from` holds a source-read grant
// covering component `target`: "code" (bare) = read ANY component's source
// (tooling: linters, stats, search); "code:<comp>" = just that one. This is
// the grant side of requireCodeRead and the /c/ static plane alike — a
// code-granted backend reads sibling source through either.
func (b *Broker) codeGrantAllows(from, target string) bool {
	if util.SealedPath(target) {
		return false // no code grant covers a sealed component, the bare "code" included (sealedguard.go)
	}
	for _, t := range []string{"code", "code:" + target} {
		if role, ok := b.grantedRole(from, t); ok && roleSatisfies(role, "reader", nil) {
			return true
		}
	}
	return false
}

// requireCodeRead gates the read-only source endpoints: admin sees any
// component; a person sees a tile they may read (docs/auth.md: read is
// "read its source"; the tile window's Files and Changes, issue #50 — this
// once asked only admins and elements, so a non-admin got nothing though
// their terminal and agent work in that code); an element sees its own
// source, or another component's when granted the "code:<component>"
// capability (plans/auth.md).
//
// comp may be a directory inside a tile (component() takes any directory):
// it is decided on the registered tile it is, or lies in — that tile's exact
// entries, owner and org — never on its own path, which matches only
// patterns (component=apps/crm/src once read apps/crm's source for anyone
// whose pattern covered apps/*, an exact apps/crm: none and D31 aside).
func (b *Broker) requireCodeRead(w http.ResponseWriter, r *http.Request, comp string) bool {
	p := auth.PrincipalOf(r)
	if sealedRefused(w, sealedNone(comp, sealedNoSource)) {
		return false
	}
	// the tile whose tree comp is in (registry TreeOf, past an inert entry,
	// which Resolve stops at): what is read there is that tile's source —
	// and nothing at or inside an inert entry is read through this API
	t := b.Reg.TreeOf(comp)
	if t.Inert != nil {
		server.WriteError(w, http.StatusNotFound, "no such component: "+comp, "/docs/elements.md")
		return false
	}
	tile := comp
	if t.Tile != "" {
		tile = t.Tile
	}
	if sealedRefused(w, sealedNone(tile, sealedNoSource)) {
		return false
	}
	if b.mayReadCode(p, tile) {
		return true
	}
	server.WriteJSON(w, http.StatusForbidden, map[string]string{
		"error": "reading a component's source needs read on the tile (a person), admin, or — for another element — a `code:" + comp + "` grant (one component) / `code` grant (all): declare uses {target: \"code:" + comp + "\", role: \"reader\"}",
		"docs":  "/docs/auth.md",
	})
	return false
}

// mayReadCode is requireCodeRead's rule for a registered tile.
func (b *Broker) mayReadCode(p auth.Principal, tile string) bool {
	return b.IsAdmin(p) || (p.Component != "" && p.Component == tile) ||
		p.Component == "" && p.CanReadTile(tile) || // a person: the same rule as the tile's frame and /c/ plane
		b.codeReadAllowed(p, tile) // a non-primary principal's code edges through its edge policy
}

// GET /code/tree?component=<path> — the component's files (flat, sorted).
// Walked inside an os.Root at the component's directory: links are not
// listed and never followed, and a directory swapped for one while the walk
// runs lists nothing from outside the tile. A tile nested in it that was set
// apart is left out (codeapart.go), here and below. writable: whether this caller
// could write files there now, and when not, readonly: the word for why
// (codeTreeReadonly).
func (b *Broker) apiCodeTree(w http.ResponseWriter, r *http.Request) {
	comp, _, ok := b.component(w, r)
	if !ok {
		return
	}
	if !b.requireCodeRead(w, r, comp) {
		return
	}
	var files []codeFile
	// An imported tile whose work tree was never filled has no files of its
	// own: what is listed is the version its main runs (imports_code.go).
	root, err := fsutil.OpenRootIn(b.Reg.Root, comp)
	if at, _, unfilled, ierr := b.unfilledImport(comp); unfilled {
		if root != nil {
			root.Close()
		}
		if root, err = nil, ierr; ierr == nil {
			root, err = os.OpenRoot(at) // xbind's own materialized tree, under .xbin/deploy
		}
		if err != nil {
			server.WriteError(w, http.StatusServiceUnavailable, "the version "+comp+" runs can't be read: "+err.Error())
			return
		}
	}
	if err == nil {
		defer root.Close()
		apart := b.codeApart(auth.PrincipalOf(r), comp)
		_ = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				if p != "." && (name == ".git" || name == "node_modules" || name == "data" || apart.has(p)) {
					return fs.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() || fsutil.IsTemp(name) { // links (deps/…) are never followed; FIFOs and devices are no source, nor is xbind's own write under way
				return nil
			}
			info, _ := d.Info()
			var sz int64
			if info != nil {
				sz = info.Size()
			}
			files = append(files, codeFile{Path: p, Size: sz})
			return nil
		})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	out := map[string]any{"component": comp, "files": files}
	readonlyInto(out, b.codeTreeReadonly(auth.PrincipalOf(r), comp))
	server.WriteJSON(w, http.StatusOK, out)
}

// codeFile is one row of GET /code/tree.
type codeFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// readonlyInto sets an answer's writable, and — when it is false — readonly,
// the word for why (a write's own refusal word: codewrite.go).
func readonlyInto(out map[string]any, why string) {
	out["writable"] = why == ""
	if why != "" {
		out["readonly"] = why
	}
}

// GET /code/file?component=<path>&file=<rel> — one file's current content.
//
// The file is read with xbind's own privileges on the caller's behalf, out
// of a tree its sandboxes write: it is opened beneath the component's
// directory (fsutil.OpenIn, as the /c/ plane opens a tile's files), so a
// link there that leaves the tile — API.md -> ../../.xbin/token, a directory
// -> ../../data, an absolute path — is "no such file", as is a FIFO or a
// device. This once joined the path and read it (os.Stat, os.ReadFile):
// whoever could write the tile's directory chose any file xbind can read,
// and whoever may read the tile's code was handed it. A link that stays
// inside the tile (CLAUDE.md -> AGENTS.md) still reads.
//
// Beside content: rev (the bytes' SHA-256, also the answer's strong ETag:
// If-None-Match answers 304), writable (whether this caller could PUT the
// file now, codewrite.go) and, when it is false, readonly: the word for
// why. at=head: the file as committed at HEAD
// (codeFileAtHead).
func (b *Broker) apiCodeFile(w http.ResponseWriter, r *http.Request) {
	comp, dir, ok := b.component(w, r)
	if !ok {
		return
	}
	if !b.requireCodeRead(w, r, comp) {
		return
	}
	rel := r.URL.Query().Get("file")
	apart := b.codeApart(auth.PrincipalOf(r), comp)
	switch at := r.URL.Query().Get("at"); at {
	case "":
	case "head":
		if clean, bad := codeFileRel(rel); bad == nil && apart.has(clean) {
			server.WriteError(w, http.StatusNotFound, "no such file")
			return
		}
		b.codeFileAtHead(w, r, rel, dir)
		return
	default:
		server.WriteError(w, http.StatusBadRequest, "at: only head (the file as committed at HEAD), or none for the file now")
		return
	}
	_, clean, err := util.SafeJoin(dir, rel)
	if err != nil {
		server.WriteError(w, http.StatusBadRequest, "bad file path")
		return
	}
	// An imported tile whose work tree was never filled: the file is the
	// version its main runs, opened beneath that materialized tree as the
	// /c/ plane opens a checkpoint's files (imports_code.go).
	at, _, unfilled, ierr := b.unfilledImport(comp)
	var f *os.File
	switch {
	case unfilled && ierr != nil:
		server.WriteError(w, http.StatusServiceUnavailable, "the version "+comp+" runs can't be read: "+ierr.Error())
		return
	case unfilled:
		f, err = fsutil.OpenBeneath(at, clean)
	default:
		f, err = fsutil.OpenIn(b.Reg.Root, comp, clean)
	}
	if err != nil {
		server.WriteError(w, http.StatusNotFound, "no such file")
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || apart.hasFile(b.Reg.Root, comp, clean, f) {
		server.WriteError(w, http.StatusNotFound, "no such file")
		return
	}
	if fi.Size() > maxFileBytes {
		server.WriteJSON(w, http.StatusOK, map[string]any{"path": rel, "truncated": true, "size": fi.Size()})
		return
	}
	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1)) // the file opened above, whatever its path names now
	if err != nil {
		server.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if len(data) > maxFileBytes { // it grew since the stat
		server.WriteJSON(w, http.StatusOK, map[string]any{"path": rel, "truncated": true, "size": len(data)})
		return
	}
	if bytes.IndexByte(firstN(data, 8<<10), 0) >= 0 {
		server.WriteJSON(w, http.StatusOK, map[string]any{"path": rel, "binary": true, "size": fi.Size()})
		return
	}
	rev := codeRev(data)
	h := w.Header()
	h.Set("ETag", `"`+rev+`"`)
	h.Set("Cache-Control", "private, no-cache") // asked again every time; unchanged, it is a 304
	if etagMatches(r.Header.Get("If-None-Match"), rev) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	out := map[string]any{"path": rel, "content": string(data), "rev": rev}
	readonlyInto(out, b.codeFileReadonly(auth.PrincipalOf(r), comp, clean, fi, data))
	server.WriteJSON(w, http.StatusOK, out)
}

// GET /git/log?component=<path>&limit=N — commits touching the component.
func (b *Broker) apiGitLog(w http.ResponseWriter, r *http.Request) {
	comp, dir, ok := b.component(w, r)
	if !ok {
		return
	}
	if !b.requireCodeRead(w, r, comp) {
		return
	}
	if !isRepo(dir) {
		server.WriteJSON(w, http.StatusOK, map[string]any{"repo": false, "commits": []any{}})
		return
	}
	limit := 50
	if n, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && n > 0 && n <= 500 {
		limit = n
	}
	// The component's own repo — its whole history is the component's history.
	// %x1e (record separator) starts each commit; --numstat appends per-file
	// "<add>\t<del>\t<path>" lines after the pretty line so we can total the
	// churn (add/del/files) for a change-count summary in the UI.
	root := b.Reg.Root
	apart := b.codeApart(auth.PrincipalOf(r), comp)
	// Shown, never decided on: past codeShownMax (a commit's file list is
	// as long as its writer made it) the answer is cut, the commit it cut
	// into left out — no churn counted short — and the note says so.
	out, cut, err := tileGitShown(root, dir, codeShownMax, apart.spec("log", "--no-color", "-n", strconv.Itoa(limit),
		"--numstat", "--pretty=format:%x1e%H%x1f%h%x1f%an%x1f%aI%x1f%s")...)
	if err != nil {
		server.WriteJSON(w, http.StatusOK, map[string]any{"repo": true, "commits": []any{}, "note": err.Error(), "remote": componentRemote(root, dir)})
		return
	}
	if cut {
		out = out[:max(strings.LastIndexByte(out, '\x1e'), 0)]
	}
	commits := []map[string]any{}
	for _, rec := range strings.Split(out, "\x1e") {
		if strings.TrimSpace(rec) == "" {
			continue
		}
		lines := strings.Split(rec, "\n")
		f := strings.Split(lines[0], "\x1f")
		if len(f) != 5 {
			continue
		}
		add, del, files := 0, 0, 0
		for _, ln := range lines[1:] {
			if ln == "" {
				continue
			}
			p := strings.SplitN(ln, "\t", 3)
			if len(p) != 3 {
				continue
			}
			files++ // "-" add/del = binary file: counts, but no line churn
			if n, e := strconv.Atoi(p[0]); e == nil {
				add += n
			}
			if n, e := strconv.Atoi(p[1]); e == nil {
				del += n
			}
		}
		commits = append(commits, map[string]any{
			"hash": f[0], "short": f[1], "author": f[2], "date": f[3], "subject": f[4],
			"add": add, "del": del, "files": files,
		})
	}
	resp := map[string]any{"repo": true, "commits": commits, "remote": componentRemote(root, dir)}
	if cut {
		resp["truncated"] = true
		resp["note"] = fmt.Sprintf("the history's file lists are over %s: only the %d newest commits that fit are listed", confine.SizeWords(codeShownMax), len(commits))
	}
	server.WriteJSON(w, http.StatusOK, resp)
}

// GET /git/activity?component=<path> — a commit-activity timeline for the
// component's own history, plus its upstream tracking branch if one exists
// (a git-imported component keeps origin/<default>). Author dates + names only,
// so the UI can bucket them into an activity chart. Read-gated like the rest.
func (b *Broker) apiGitActivity(w http.ResponseWriter, r *http.Request) {
	comp, dir, ok := b.component(w, r)
	if !ok {
		return
	}
	if !b.requireCodeRead(w, r, comp) {
		return
	}
	if !isRepo(dir) {
		server.WriteJSON(w, http.StatusOK, map[string]any{"repo": false, "local": []any{}})
		return
	}
	const activityCap = 5000
	root := b.Reg.Root
	upstreamRef := upstreamTrackingRef(root, dir)
	var upstream any // nil → JSON null (no upstream tracked)
	if upstreamRef != "" {
		upstream = gitActivitySeries(root, dir, upstreamRef, activityCap)
	}
	server.WriteJSON(w, http.StatusOK, map[string]any{
		"repo":        true,
		"remote":      componentRemote(root, dir),
		"upstreamRef": upstreamRef,
		"local":       gitActivitySeries(root, dir, "HEAD", activityCap),
		"upstream":    upstream,
	})
}

// gitActivitySeries returns up to limit commits reachable from ref as
// [{t:<unix author date>, a:<author name>}] (empty on any error, e.g. a bad
// ref or an empty repo). ref is caller-derived (HEAD / a tracking ref), never
// raw user input.
func gitActivitySeries(root, dir, ref string, limit int) []map[string]any {
	out, err := tileGit(root, dir, nil, "log", ref, "--no-color", "-n", strconv.Itoa(limit),
		"--pretty=format:%at%x1f%an")
	if err != nil {
		return []map[string]any{}
	}
	series := []map[string]any{}
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		f := strings.SplitN(line, "\x1f", 2)
		ts, err := strconv.ParseInt(f[0], 10, 64)
		if err != nil {
			continue
		}
		a := ""
		if len(f) == 2 {
			a = f[1]
		}
		series = append(series, map[string]any{"t": ts, "a": a})
	}
	return series
}

// upstreamTrackingRef finds the component repo's upstream branch ref
// (origin's default, else origin/main|master) if one is tracked locally, else
// "". No network — only refs already present (a clone/import fetched them).
func upstreamTrackingRef(root, dir string) string {
	if out, err := tileGit(root, dir, nil, "symbolic-ref", "-q", "refs/remotes/origin/HEAD"); err == nil {
		if ref := strings.TrimPrefix(strings.TrimSpace(out), "refs/remotes/"); ref != "" {
			return ref
		}
	}
	for _, ref := range []string{"origin/main", "origin/master"} {
		if _, err := tileGit(root, dir, nil, "rev-parse", "--verify", "-q", ref+"^{commit}"); err == nil {
			return ref
		}
	}
	return ""
}

// GET /git/diff?component=<path>&rev=<hash> — a commit's diff scoped to the
// component, or (rev empty) the component's uncommitted changes vs HEAD.
func (b *Broker) apiGitDiff(w http.ResponseWriter, r *http.Request) {
	comp, dir, ok := b.component(w, r)
	if !ok {
		return
	}
	if !b.requireCodeRead(w, r, comp) {
		return
	}
	if !isRepo(dir) {
		server.WriteJSON(w, http.StatusOK, map[string]any{"repo": false, "diff": ""})
		return
	}
	rev := r.URL.Query().Get("rev")
	apart := b.codeApart(auth.PrincipalOf(r), comp)
	var out string
	var cut bool
	var err error
	// Shown, never decided on: past codeShownMax (a diff is as big as the
	// tile's writers made the change) the panel gets the first part, cut
	// at a line, and a note.
	if rev == "" {
		// Uncommitted changes in this component (vs last commit).
		// --no-ext-diff/--no-textconv: the panel shows git's own diff, not
		// whatever the tile's config names as its diff tool
		out, cut, err = tileGitShown(b.Reg.Root, dir, codeShownMax, apart.spec("diff", "--no-color", "--no-ext-diff", "--no-textconv", "HEAD")...)
		if err != nil { // no commits yet
			out, cut, err = tileGitShown(b.Reg.Root, dir, codeShownMax, apart.spec("diff", "--no-color", "--no-ext-diff", "--no-textconv")...)
		}
	} else {
		if !revRE.MatchString(rev) {
			server.WriteError(w, http.StatusBadRequest, "bad revision")
			return
		}
		out, cut, err = tileGitShown(b.Reg.Root, dir, codeShownMax, apart.spec("show", "--no-color", "--no-ext-diff", "--no-textconv", rev)...)
	}
	if err != nil {
		server.WriteJSON(w, http.StatusOK, map[string]any{"repo": true, "diff": "", "note": err.Error()})
		return
	}
	if !cut {
		server.WriteJSON(w, http.StatusOK, map[string]any{"repo": true, "diff": out})
		return
	}
	if i := strings.LastIndexByte(out, '\n'); i > 0 {
		out = out[:i+1]
	}
	server.WriteJSON(w, http.StatusOK, map[string]any{"repo": true, "diff": out, "truncated": true,
		"note": fmt.Sprintf("the diff is over %s: only its first %s are shown", confine.SizeWords(codeShownMax), confine.SizeWords(codeShownMax))})
}

func firstN(b []byte, n int) []byte {
	if len(b) < n {
		return b
	}
	return b[:n]
}
