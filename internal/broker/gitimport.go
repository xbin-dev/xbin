package broker

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/util"
)

// Install a component from a git remote (GitHub/GitLab/any git URL): each
// component is its own repo (plans/lifecycle.md), so importing one is a clone.
// The Tile Manager's "from git" tab inspects a URL (default branch + tags) then
// clones it in — the clone's origin remote makes it updatable via `git pull`.

// validGitURL allows only remote git URLs (https/http/git/ssh + scp-like
// user@host:path). It rejects local paths, file://, and git's dangerous ext::/
// fd:: transports, and anything starting with '-' (option injection — we also
// pass `--` before the URL as a second guard).
func validGitURL(u string) bool {
	if u == "" || strings.HasPrefix(u, "-") || strings.Contains(u, "\n") {
		return false
	}
	for _, s := range []string{"https://", "http://", "git://", "ssh://"} {
		if strings.HasPrefix(u, s) {
			return true
		}
	}
	// scp-like: user@host:path (no scheme, not an absolute/relative local path).
	if at := strings.IndexByte(u, '@'); at > 0 {
		rest := u[at+1:]
		if colon := strings.IndexByte(rest, ':'); colon > 0 && !strings.HasPrefix(rest, "/") && !strings.HasPrefix(rest, ".") {
			return true
		}
	}
	return false
}

// readsHost refuses (400, with its sentence) an address whose host the
// host rule can't read: the rule judges the host gitsrc.ReadHost reads —
// the imports' own reader — and an address it can't read whole (a stray
// "%", more than one "@", a host that ends in a number but isn't an
// address written in full) would be dialed wherever git, curl or ssh make
// of it (the review of 2026-12-07). What validGitURL takes is otherwise
// taken as before: a credential in an https address, the schemes, ports.
func readsHost(w http.ResponseWriter, url string) bool {
	if _, err := gitsrc.ReadHost(url); err != nil {
		server.WriteError(w, http.StatusBadRequest, err.Error(), "/docs/protocol/imports.md")
		return false
	}
	return true
}

// repoNameFromURL derives a default component slug from a git URL's last segment.
func repoNameFromURL(u string) string {
	u = strings.TrimSuffix(strings.TrimRight(u, "/"), ".git")
	name := u
	if i := strings.LastIndexAny(u, "/:"); i >= 0 {
		name = u[i+1:]
	}
	return util.Slugify(name)
}

// remoteGit runs a network git command (ls-remote, clone) confined (D78):
// on the network gitNet chose for the address (D295: the host's network
// for an allowed host or an ssh one, the relay to public addresses under
// isolation otherwise) in a sandbox that sees only dir (the clone target)
// and, on the host's network, read-only, the daemon's ~/.ssh (where an ssh
// import's key lives; ssh reads it from uid 0's home inside). A hostile
// remote gets no further than the sandbox. dir is the new tile's directory,
// in root (the workspace root): it may lie in a tile, whose writers replace
// what is on its path, and is bound without following a link (D257). ""
// for a command that needs no directory.
func remoteGit(ctx context.Context, root, dir string, network confine.Net, timeout time.Duration, args ...string) (string, error) {
	return remoteGitCmd(ctx, confine.Cmd{Root: root, Dir: dir, Net: network, Timeout: timeout}, args...)
}

// remoteGitCmd is remoteGit for a run c says more of (its bound, its
// network: none named is the host's).
func remoteGitCmd(ctx context.Context, c confine.Cmd, args ...string) (string, error) {
	if c.Net == confine.NetNone {
		c.Net = confine.NetHost
	}
	if home, err := os.UserHomeDir(); err == nil && c.Net == confine.NetHost && pathIsDir(filepath.Join(home, ".ssh")) {
		c.Binds = append(c.Binds, sandbox.Bind{Src: filepath.Join(home, ".ssh"), Dst: "/root/.ssh", RO: true}) // bind-ok: the daemon's own ~/.ssh
	}
	return confine.GitCmd(ctx, c, args...)
}

// remoteInfoMax bounds what ls-remote may say of a remote (confine's
// default bound; a var for the tests).
var remoteInfoMax = confine.DefaultMaxOutput

// remoteInfo is a remote's default branch and its tags, newest first: an
// ls-remote of HEAD and the tags alone, confined as remoteGit runs. What
// else a remote holds — a code review host's refs/changes, millions of
// them — is never asked for (protocol v2 filters it at the remote), so the
// answer stays the size of what is shown; past remoteInfoMax all the same,
// the error (confine.ErrOutputCap).
func remoteInfo(ctx context.Context, url string, network confine.Net) (string, []string, error) {
	out, err := remoteGitCmd(ctx, confine.Cmd{Net: network, Timeout: 25 * time.Second, MaxOutput: remoteInfoMax},
		"ls-remote", "--symref", "--", url, "HEAD", "refs/tags/*")
	if err != nil {
		return "", nil, err
	}
	var defaultBranch string
	var tags []string
	for _, line := range strings.Split(string(out), "\n") {
		if s, ok := strings.CutPrefix(line, "ref: "); ok { // "ref: refs/heads/main\tHEAD"
			if b, _, _ := strings.Cut(s, "\t"); strings.HasPrefix(b, "refs/heads/") {
				defaultBranch = strings.TrimPrefix(b, "refs/heads/")
			}
			continue
		}
		_, ref, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		if t, ok := strings.CutPrefix(ref, "refs/tags/"); ok {
			tags = append(tags, strings.TrimSuffix(t, "^{}")) // deref annotated tags
		}
	}
	return defaultBranch, dedupSortTags(tags), nil
}

func pathIsDir(p string) bool { fi, err := os.Stat(p); return err == nil && fi.IsDir() }

// apiGitRemoteInfo (GET /git/remote-info?url=) inspects a remote without cloning:
// its default branch and tags (newest first), so the UI can offer versions.
func (b *Broker) apiGitRemoteInfo(w http.ResponseWriter, r *http.Request) {
	if !b.requireWriter(w, r) {
		return
	}
	if auth.PrincipalOf(r).ReadOnly() { // a GET that dials out: not from a view-as session or a preview (D234)
		server.WriteError(w, http.StatusForbidden, "read-only: looking up a remote dials out, which a read-only session doesn't do", "/docs/auth.md")
		return
	}
	url := strings.TrimSpace(r.URL.Query().Get("url"))
	if !validGitURL(url) {
		server.WriteError(w, http.StatusBadRequest, "provide a git URL (https://…, git@…:…, ssh://…)")
		return
	}
	if !readsHost(w, url) {
		return
	}
	// A GET that dials: never one a browser was made to send, and counted
	// and bounded as every dial a person makes (dialgate.go, D293).
	if !ownRequest(w, r) {
		return
	}
	done, ok := b.dialFor(w, r)
	if !ok {
		return
	}
	defer done()
	network, err := b.gitNet(r.Context(), url) // before anything is dialed (D295)
	if err != nil {
		gitHostRefused(w, err)
		return
	}
	defaultBranch, tags, err := remoteInfo(r.Context(), url, network)
	if errors.Is(err, confine.ErrOutputCap) {
		server.WriteError(w, http.StatusBadGateway, "the repo lists more tags than can be shown: "+firstLine(err.Error()))
		return
	}
	if err != nil {
		server.WriteError(w, http.StatusBadGateway, "cannot reach the repo: "+firstLine(err.Error()))
		return
	}
	server.WriteJSON(w, http.StatusOK, map[string]any{"defaultBranch": defaultBranch, "tags": tags, "remote": url})
}

// dedupSortTags removes duplicates (annotated-tag ^{} lines) and sorts newest
// first with a version-aware comparison so v1.10.0 > v1.9.0.
func dedupSortTags(tags []string) []string {
	seen := map[string]bool{}
	out := tags[:0]
	for _, t := range tags {
		if t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return util.VersionLess(out[j], out[i]) })
	return out
}

// apiGitImport (POST /git/import {url, path?, ref?}) clones a remote component in.
func (b *Broker) apiGitImport(w http.ResponseWriter, r *http.Request) {
	var body struct{ URL, Path, Ref, Owner string } // owner as /create (D24/D52)
	err := server.DecodeJSON(r, &body)
	if err == nil && sealedRefused(w, sealedNone(body.Path, sealedNoCreate)) {
		return
	}
	if err != nil || !validGitURL(strings.TrimSpace(body.URL)) {
		server.WriteError(w, http.StatusBadRequest, "need {url, path?, ref?, owner?} with a valid git URL")
		return
	}
	url := strings.TrimSpace(body.URL)
	if !readsHost(w, url) {
		return
	}
	path, normal := util.NewTilePath(body.Path) // the one form every check and the clone use
	if !normal {
		server.WriteError(w, http.StatusBadRequest, util.NewTilePathRefusal(body.Path))
		return
	}
	if path == "" {
		path = "apps/" + repoNameFromURL(url)
	}
	owner, release, ok := b.checkTileAt(w, r, path, body.Owner)
	if !ok {
		return
	}
	defer release()
	network, err := b.gitNet(r.Context(), url) // before anything is made or dialed (D295)
	if err != nil {
		gitHostRefused(w, err)
		return
	}
	dst, tc, ok := b.makeTileAt(w, r, path)
	if !ok {
		return
	}
	defer dst.Close()
	defer tc.finish()
	target := filepath.Join(b.Reg.Root, filepath.FromSlash(path)) // git's directory, bound from the workspace root (remoteGit, tileGit: D257)
	if _, err := remoteGit(r.Context(), b.Reg.Root, target, network, 5*time.Minute, "clone", "--", url, target); err != nil {
		tc.refuse(w, http.StatusBadGateway, "clone failed: "+firstLine(err.Error()))
		return
	}
	if ref := strings.TrimSpace(body.Ref); ref != "" {
		if out, err := tileGit(b.Reg.Root, target, nil, "checkout", "--quiet", ref); err != nil {
			tc.refuse(w, http.StatusBadRequest, "no such tag/branch "+ref+": "+firstLine(err.Error())+firstLine(out))
			return
		}
	}
	// It must actually be a xbin component: a manifest or a page at its top,
	// looked at in the directory made above (a link there counts as nothing).
	if !rootHasFile(dst, "xbin.json") && !rootHasFile(dst, "index.html") {
		tc.refuse(w, http.StatusBadRequest, "not a xbin component (no xbin.json or index.html at the repo root)")
		return
	}
	if err := tc.wrote(nil); err != nil {
		tc.refuse(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Make it visible so we can validate it (it already has .git + origin from
	// the clone, so EnsureComponentRepos leaves it alone).
	_ = b.Reg.Rescan()

	// Reject BEFORE provisioning/mounting: a `uses` that references a resource or
	// component that doesn't exist is a hard error, not a warning — most often a
	// tile hard-coding the scope it was authored under, which no longer matches
	// after an import-rename. Never let such a component into the workspace.
	warnings := b.unresolvedUses(path)
	for _, c := range b.Reg.Components() {
		if c.Path != path && hasPrefix(c.Path, path) {
			warnings = append(warnings, b.unresolvedUses(c.Path)...)
		}
	}
	if len(warnings) > 0 {
		out := map[string]any{
			"error":    "import rejected: the component references things that don't exist — fix its xbin.json and re-import",
			"warnings": warnings,
		}
		tc.undoInto(out) // the claim dropped, what was moved aside put back (tilenames.go)
		server.WriteJSON(w, http.StatusBadRequest, out)
		return
	}

	if b.OnStructureChange != nil {
		b.OnStructureChange()
	}
	b.Provision()

	var pending []registryGrantLite
	for _, g := range b.Pending() {
		if hasPrefix(g.From, path) {
			pending = append(pending, registryGrantLite{From: g.From, Target: g.Target, Role: g.Role})
		}
	}
	b.assignOwner(path, owner) // D24: creator-owned (workspace-owned for admins) unless requested
	out := map[string]any{"path": path, "remote": url, "ref": body.Ref, "pendingGrants": pending}
	tc.answer(out) // what a removed tile left there, moved aside (tilenames.go)
	server.WriteJSON(w, http.StatusOK, out)
}

// checkTileAt is what a route that brings a tile in from outside — a clone
// of a repository (/git/import), an imported tile (/imports) — checks
// before it makes anything at path: the owner the new tile gets, the create
// authority at the path (the same as /create: create patterns work; the
// confused-deputy clamp applies to attributed humans), the path itself, one
// creation there at a time, and no nesting either way. false: answered.
// release ends the claim on the path.
func (b *Broker) checkTileAt(w http.ResponseWriter, r *http.Request, path, ownerAsk string) (owner string, release func(), ok bool) {
	owner, msg := b.resolveCreateOwner(auth.PrincipalOf(r), ownerAsk)
	if msg != "" {
		server.WriteError(w, http.StatusForbidden, msg, "/docs/auth.md")
		return "", nil, false
	}
	if ok, msg := b.canCreateAt(auth.PrincipalOf(r), path, owner); !ok {
		server.WriteError(w, http.StatusForbidden, msg, "/docs/auth.md")
		return "", nil, false
	}
	if !util.ComponentPathOK(path) || util.ReservedTop[strings.Split(path, "/")[0]] {
		server.WriteError(w, http.StatusBadRequest, "bad or reserved import path: "+path)
		return "", nil, false
	}
	release, ok = b.claimCreation(path) // one creation at a path at a time
	if !ok {
		server.WriteError(w, http.StatusConflict, creationBusy(path))
		return "", nil, false
	}
	if err := b.guardNewComponentTree(path); err != nil {
		release()
		server.WriteError(w, http.StatusConflict, err.Error())
		return "", nil, false
	}
	return owner, release, true
}

// makeTileAt makes the new tile's directory and takes its names, once
// checkTileAt passed. The target is made by this call beneath the
// workspace, following no link (newtiledir.go, the sweep of 2026-11-27, H2):
// the path may sit in a tree a session still writes. It exists (empty)
// before anything is written, so a sandbox can bind it. The directory is
// this call's proof that nothing was there: only then the names
// (tilenames.go); a refused claim removes it. Last, a removed tile's
// deployment state at the path goes before the tree is written, so the
// first Rescan composes the new tile in the zero state (D119i) — put back if
// the route is refused. false: answered. The caller closes dst and defers
// tc.finish.
func (b *Broker) makeTileAt(w http.ResponseWriter, r *http.Request, path string) (dst *os.Root, tc *tileClaim, ok bool) {
	dst, err := makeTileDir(b.Reg.Root, path)
	switch {
	case errors.Is(err, errTileDirExists):
		server.WriteError(w, http.StatusConflict, path+" already exists")
		return nil, nil, false
	case errors.Is(err, errTileDirLink):
		server.WriteError(w, http.StatusConflict, "can't import to "+path+": "+err.Error())
		return nil, nil, false
	case err != nil:
		server.WriteError(w, http.StatusInternalServerError, err.Error())
		return nil, nil, false
	}
	tc, ok = b.claimTileNames(w, r, path)
	if !ok {
		if err := removeTileDir(dst, b.Reg.Root, path); err != nil {
			slog.Warn("the refused creation's directory couldn't be removed", "tile", path, "err", err)
		}
		dst.Close()
		return nil, nil, false
	}
	tc.tree = madeTree(b.Reg.Root, path, dst) // a refusal removes what was made (createundo.go)
	tc.resetDeployments()
	return dst, tc, true
}

// unresolvedUses returns human-readable descriptions of a component's `uses`
// targets that reference something that doesn't exist — a resource in no scope,
// or a component that isn't installed. These are otherwise silent (the grant/env
// is just skipped at spawn), which hides typos like a tile referencing the scope
// it was authored under before an import-rename (plans/vault-data.md).
func (b *Broker) unresolvedUses(comp string) []string {
	c, ok := b.Reg.Component(comp)
	if !ok {
		return nil
	}
	var out []string
	for _, u := range c.Manifest.Uses {
		if why := b.missingUse(u.Target, "", nil); why != "" {
			out = append(out, comp+": uses "+u.Target+" — "+why)
		}
	}
	return out
}

// missingUse says why target t of a `uses` names something that exists
// nowhere in the workspace, "" when it names something that does (or a
// capability, which always resolves). A resource of tile's own scope that
// own declares counts as there: the scope.json of code that isn't
// registered yet (a version of an import about to be installed).
func (b *Broker) missingUse(t, tile string, own *registry.ScopeManifest) string {
	switch {
	case strings.HasPrefix(t, "res:"):
		if _, res, ok := b.parseRes(t); !ok || res == nil {
			// (t is "res:<scope>/<name>": the scope is the tile's own here)
			rest := strings.TrimPrefix(t, "res:")
			if name, mine := strings.CutPrefix(rest, tile+"/"); mine && tile != "" && own != nil {
				if _, declared := own.Resources[name]; declared {
					return ""
				}
			}
			return "no such resource (typo, or a stale pre-rename scope?)"
		}
	case strings.HasPrefix(t, "net:"), strings.HasPrefix(t, "gpu:"), strings.HasPrefix(t, "cap:"),
		t == "code", t == "xbin", strings.HasPrefix(t, "xbin:"):
		// capability targets — always resolvable ("code" = read-all-source;
		// cap:* / xbin* are reserved names, never component paths)
	case strings.HasPrefix(t, "code:"):
		if _, ok := b.Reg.Component(strings.TrimPrefix(t, "code:")); !ok {
			return "no such component to read source of"
		}
	default:
		name := t
		if i := strings.IndexByte(name, ':'); i >= 0 {
			name = name[:i]
		}
		if _, ok := b.Reg.Component(name); !ok {
			return "no such component"
		}
	}
	return ""
}

// rootHasFile reports whether name in r's directory is a regular file —
// never what a link there names.
func rootHasFile(r *os.Root, name string) bool {
	fi, err := r.Lstat(name)
	return err == nil && fi.Mode().IsRegular()
}
