package broker

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/builtins"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/util"
)

// Template source repos (plans/agent-v2.md §template updates). The builtin-tile
// updater deliberately never touches template *instances* — they're meant to
// diverge after the copy, so a blind merge would clobber the builder's work.
// Instead we materialize each builtin template as a git repo, serve it
// read-only, and add it as a `template` remote to every instance: a builder
// pulls upstream fixes with `git fetch template && git merge`/`cherry-pick`,
// in control of what they adopt (the fork-upstream model).

func templateReposDir(root string) string { return filepath.Join(root, ".xbin", "template-repos") }

func templateNameOK(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// MaterializeTemplateRepos writes each builtin template's current files into a
// git repo (committing only when something changed) and refreshes the dumb-HTTP
// server info. Idempotent; safe to call at every startup. Best-effort per repo.
func (b *Broker) MaterializeTemplateRepos(tfs fs.FS) {
	entries, err := fs.ReadDir(tfs, ".")
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() && templateNameOK(e.Name()) {
			_ = materializeTemplateRepo(b.Reg.Root, tfs, e.Name())
		}
	}
}

func materializeTemplateRepo(root string, tfs fs.FS, name string) error {
	dir := filepath.Join(templateReposDir(root), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// The manifest the repo carries now (nil: a new repo): its "template"
	// block is the one every later snapshot keeps (templaterepo_block.go).
	carried := readCarriedManifest(root, name)
	var manifest, served []byte // the embedded manifest, and as the repo serves it
	// Mirror the embedded files into the working tree.
	err := fs.WalkDir(tfs, name, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(name, p)
		data, rerr := fs.ReadFile(tfs, p)
		if rerr != nil {
			return rerr
		}
		if rel == "xbin.json" {
			manifest = data
			data = repoManifest(data, carried)
			served = data
		}
		out := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		return os.WriteFile(out, data, 0o644)
	})
	if err != nil {
		return err
	}
	if !isRepo(dir) {
		if _, err := runOwnGit(dir, "init", "-q", "-b", "main"); err != nil {
			return err
		}
	}
	if _, err := runOwnGit(dir, "add", "-A"); err != nil {
		return err
	}
	// Commit only when something is staged ("nothing to commit" exits non-zero
	// and is ignored) — so the repo accrues a snapshot per version — or when
	// the template block changed, which no file shows: then the snapshot
	// says so, empty if need be (templaterepo_block.go).
	last := ""
	if isRepo(dir) {
		msg, _ := runOwnGit(dir, "log", "-1", "--format=%B")
		last = lastBlockHash(msg, carried)
	}
	cur := templateBlockHash(manifest)
	args := []string{"-c", "user.email=xbin@localhost", "-c", "user.name=xbin", "commit", "-q", "-m", "template snapshot"}
	changed := last != "" && cur != last
	if changed {
		args = append(args, "-m", templateBlockNote(manifest, servedPartition(served)))
	}
	if req := servedPartition(served); req != "" && servedPartition(carried) == "" {
		args = append(args, "-m", templateRequestNote(req)) // the first snapshot that asks (D177)
		changed = true
	}
	if cur != "" {
		args = append(args, "-m", templateBlockTrailer+cur)
	}
	if _, err := runOwnGit(dir, args...); err != nil && changed {
		_, _ = runOwnGit(dir, append(args, "--allow-empty")...)
	}
	_, _ = runOwnGit(dir, "update-server-info") // enable dumb-HTTP fetch
	return nil
}

// SeedInstanceRepo gives a fresh builtin-template instance a git history that
// SHARES ANCESTRY with the template's served repo: main = the template's
// current snapshot, plus one commit holding the instantiate rewrites. That is
// what makes the documented upgrade path real — `git fetch template && git
// merge template/main` fast-forwards/merges cleanly, with the snapshot as the
// common ancestor. (Without this the instance got a fresh `git init` root
// from EnsureComponentRepos and every upstream merge refused with "unrelated
// histories".) Must run before EnsureComponentRepos first sees the instance;
// no-op if the dir is already a repo.
func (b *Broker) SeedInstanceRepo(instanceDir, name string) error {
	if !templateNameOK(name) || isRepo(instanceDir) {
		return nil
	}
	tpl := filepath.Join(templateReposDir(b.Reg.Root), name)
	if !isRepo(tpl) {
		return fmt.Errorf("template repo %q not materialized", name)
	}
	if _, err := tileGit(b.Reg.Root, instanceDir, nil, "init", "-q", "-b", "main"); err != nil {
		return err
	}
	// Bring the snapshot commit in from the local template repo and point
	// main at it WITHOUT touching the working tree (which already holds the
	// rewritten files); the follow-up commit is then exactly the rewrites.
	// bind-ok: tpl is the template's repository under .xbin/template-repos, xbind's own
	if _, err := tileGit(b.Reg.Root, instanceDir, []sandbox.Bind{confine.RO(tpl)}, "fetch", "-q", tpl, "main"); err != nil {
		return err
	}
	if _, err := tileGit(b.Reg.Root, instanceDir, nil, "update-ref", "refs/heads/main", "FETCH_HEAD"); err != nil {
		return err
	}
	if _, err := tileGit(b.Reg.Root, instanceDir, nil, "reset", "-q", "--mixed", "HEAD"); err != nil {
		return err
	}
	if _, err := tileGit(b.Reg.Root, instanceDir, nil, "add", "-A"); err != nil {
		return err
	}
	rel, _ := filepath.Rel(b.Reg.Root, instanceDir)
	_, err := tileGit(b.Reg.Root, instanceDir, nil,
		"-c", "user.email=xbin@localhost", "-c", "user.name=xbin",
		"commit", "-q", "--allow-empty", "-m", "instantiate "+name+" as "+filepath.ToSlash(rel))
	return err
}

// AddTemplateRemote points an instance's repo at its builtin template's served
// repo as the `template` remote (idempotent), and names the manifest's merge
// driver there (templaterepo_driver.go). No-op if the instance isn't a repo.
func (b *Broker) AddTemplateRemote(instanceDir, name string) {
	if !templateNameOK(name) || !isRepo(instanceDir) {
		return
	}
	url := templateRemoteURL(name)
	if _, err := tileGit(b.Reg.Root, instanceDir, nil, "remote", "get-url", "template"); err == nil {
		_, _ = tileGit(b.Reg.Root, instanceDir, nil, "remote", "set-url", "template", url)
	} else {
		_, _ = tileGit(b.Reg.Root, instanceDir, nil, "remote", "add", "template", url)
	}
	if tile, err := filepath.Rel(b.Reg.Root, instanceDir); err == nil {
		if err := b.ensureTemplateMergeDriver(instanceDir, filepath.ToSlash(tile)); err != nil {
			slog.Warn("template instance: the manifest's merge driver couldn't be set", "instance", tile, "err", err)
		}
	}
}

// TemplateInstanceUpdate is one instance whose builtin template has snapshots
// the instance hasn't merged yet.
type TemplateInstanceUpdate struct {
	Path     string `json:"path"`     // instance component path
	Template string `json:"template"` // builtin template name
	Head     string `json:"head"`     // template repo HEAD (short) it should merge up to
	Legacy   bool   `json:"legacy"`   // pre-seeding instance: unrelated history, one-time --allow-unrelated-histories merge
}

// apiTemplateUpdates GET /templates/updates — instances behind their
// template. All local git plumbing (no fetches): an instance is "behind"
// when the template repo's HEAD commit is not an ancestor of its HEAD —
// which also covers never-fetched instances (the object isn't there at
// all). Filtered to tiles the caller can read.
func (b *Broker) apiTemplateUpdates(w http.ResponseWriter, r *http.Request) {
	out, _ := b.templateInstanceUpdates(auth.PrincipalOf(r))
	server.WriteJSON(w, http.StatusOK, map[string]any{"instances": out})
}

// tplInfo is a template repo's head and root commit (and, for counts, its
// main's commits).
type tplInfo struct {
	head, root string
	commits    map[string]bool
}

// templateInstanceUpdates is GET /templates/updates' rows for p — the
// by-hand listing's and the workspace agent's (D248) — and the templates'
// heads: a component is an instance only when its .git/config's
// `template` remote is xbind's own URL for a builtin template, read
// without running git.
func (b *Broker) templateInstanceUpdates(p auth.Principal) ([]TemplateInstanceUpdate, map[string]tplInfo) {
	infos := map[string]tplInfo{} // template name → HEAD + root commit (cached per request)
	out := []TemplateInstanceUpdate{}
	for _, c := range b.Reg.Components() {
		if c.Sealed || !isRepo(c.Dir) || !p.CanReadTile(c.Path) {
			continue // a sealed component is no instance: it updates with xbind
		}
		// an instance is a repository whose `template` remote is exactly
		// xbind's own URL for a builtin template (AddTemplateRemote's): the
		// tile's writers can point a remote of that name anywhere, and a row
		// — with a brief that fetches it — must never take their word for it
		// (review of 2026-11-20, finding 6)
		name, ok := templateRemoteOf(parseGitConfig(readRepoFile(b.Reg.Root, c.Path, ".git/config")))
		if !ok {
			continue
		}
		info, ok := infos[name]
		if !ok {
			tpl := filepath.Join(templateReposDir(b.Reg.Root), name)
			h, herr := runOwnGit(tpl, "rev-parse", "main")
			r, rerr := runOwnGit(tpl, "rev-list", "--max-parents=0", "main")
			if herr != nil || rerr != nil {
				continue // template repo gone (stripped build) — nothing to offer
			}
			info = tplInfo{head: strings.TrimSpace(h), root: strings.TrimSpace(r)}
			infos[name] = info
		}
		if _, err := tileGit(b.Reg.Root, c.Dir, nil, "merge-base", "--is-ancestor", info.head, "HEAD"); err == nil {
			continue // current snapshot already merged
		}
		// Legacy = instantiated before repo seeding existed: its history never
		// contained ANY template snapshot (root commit not an ancestor), so
		// the first merge needs --allow-unrelated-histories.
		_, aerr := tileGit(b.Reg.Root, c.Dir, nil, "merge-base", "--is-ancestor", info.root, "HEAD")
		out = append(out, TemplateInstanceUpdate{
			Path: c.Path, Template: name, Head: info.head[:12], Legacy: aerr != nil,
		})
	}
	return out, infos
}

// maxCountedCommits bounds the histories TemplateUpdateRows counts: past
// it a row's counts are -1 (not counted).
const maxCountedCommits = 20000

// BuiltinUpdateRows are GET /builtins/updates' rows (the server's
// UpdatesSource; D248): the updater's Updates(), each with the files
// edited here only counted and the open builtin-update proposal on its
// tile.
func (b *Broker) BuiltinUpdateRows() ([]server.BuiltinUpdateRow, error) {
	if b.updater == nil {
		return nil, nil
	}
	ups, err := b.updater.Updates()
	if err != nil {
		return nil, err
	}
	out := make([]server.BuiltinUpdateRow, 0, len(ups))
	for _, u := range ups {
		if _, err := b.updater.SafePlan(u.ID); errors.Is(err, builtins.ErrUpToDate) {
			continue // only files deleted here differ: nothing a builtin.update writes (the by-hand listing offers to restore them)
		}
		row := server.BuiltinUpdateRow{ID: u.ID, Kind: u.Kind, Name: u.Name, Tile: u.InstallPath, From: u.FromVersion, To: u.ToVersion,
			Missing: u.Missing, Adopted: u.Adopted, Clean: u.Clean, Conflicts: u.Conflicts}
		for _, f := range u.Files {
			if f.Status == "user" {
				row.Edited++
			}
		}
		if !u.Missing {
			for _, m := range b.prList(u.InstallPath) {
				if m.State == "open" && m.Kind == "builtin-update" && m.Builtin == u.ID {
					row.Proposal = m.Number
					break
				}
			}
		}
		out = append(out, row)
	}
	return out, nil
}

// TemplateUpdateRows are GET /templates/updates' rows for p (the server's
// UpdatesSource; D248) that keep lets through — asked only of rows the
// by-hand listing has — with each instance's commits behind its template
// and of its own, from the two histories (confined git, as every git read
// of a tile; D78).
func (b *Broker) TemplateUpdateRows(p auth.Principal, keep func(tile string) bool) []server.TemplateUpdateRow {
	rows, infos := b.templateInstanceUpdates(p)
	out := []server.TemplateUpdateRow{}
	for _, r := range rows {
		if !keep(r.Path) {
			continue
		}
		info := infos[r.Template]
		row := server.TemplateUpdateRow{Tile: r.Path, Template: r.Template, Head: info.head, Legacy: r.Legacy, Behind: -1, Local: -1}
		if info.commits == nil {
			info.commits = map[string]bool{}
			if list, err := runOwnGit(filepath.Join(templateReposDir(b.Reg.Root), r.Template), "rev-list", "--max-count="+strconv.Itoa(maxCountedCommits), "main"); err == nil {
				for _, h := range strings.Fields(list) {
					info.commits[h] = true
				}
			}
			infos[r.Template] = info
		}
		c, ok := b.Reg.Component(r.Path)
		if !ok || len(info.commits) == 0 || len(info.commits) >= maxCountedCommits {
			out = append(out, row)
			continue
		}
		log, err := tileGit(b.Reg.Root, c.Dir, nil, "log", "--max-count="+strconv.Itoa(maxCountedCommits), "--format=%H%x1f%P%x1f%ae%x1f%s", "HEAD")
		lines := strings.Split(strings.TrimSpace(log), "\n")
		if err != nil || len(lines) >= maxCountedCommits {
			out = append(out, row)
			continue
		}
		have, local := map[string]bool{}, 0
		for _, ln := range lines {
			f := strings.SplitN(ln, "\x1f", 4)
			if len(f) < 4 {
				continue
			}
			have[f[0]] = true
			switch {
			case info.commits[f[0]]: // the template's
			case len(strings.Fields(f[1])) > 1: // a merge
			case f[2] == "xbin@localhost" && strings.HasPrefix(f[3], "instantiate "): // xbind's instantiate commit
			default:
				local++
			}
		}
		behind := 0
		for h := range info.commits {
			if !have[h] {
				behind++
			}
		}
		row.Behind, row.Local = behind, local
		out = append(out, row)
	}
	return out
}

// serveTemplateRepo serves a template repo's git dir read-only over dumb HTTP
// (git falls back to it for fetch). Any authenticated principal: builtin
// template sources are embedded in the binary — identical in every install,
// no secrets — and tile terminals (tile-scoped tokens, not admin) fetch their
// `template` remote from here.
func (b *Broker) serveTemplateRepo(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSuffix(r.PathValue("repo"), ".git")
	if !templateNameOK(name) {
		http.Error(w, "bad template", http.StatusBadRequest)
		return
	}
	gitDir := filepath.Join(templateReposDir(b.Reg.Root), name, ".git")
	full, _, err := util.SafeJoin(gitDir, r.PathValue("rest"))
	if err != nil {
		http.Error(w, "bad path", http.StatusBadRequest)
		return
	}
	http.ServeFile(w, r, full)
}

// readCarriedManifest is the xbin.json the template repo name carries now
// (nil: none). The repo is xbind's own (.xbin/template-repos), written from
// the embedded tree; it is read as the file there all the same — no link,
// no FIFO, at most 1 MiB — like every manifest xbind reads.
func readCarriedManifest(root, name string) []byte {
	f, err := fsutil.OpenNoSymlinks(templateReposDir(root), filepath.Join(name, "xbin.json"))
	if err != nil {
		return nil
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(f, 1<<20+1))
	if err != nil || len(b) > 1<<20 {
		return nil
	}
	return b
}
