package broker

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/util"
)

// POST /api/xbin/clone — fork an existing component. Copies its directory
// (including .git, so the fork stays related to its source repo), rewrites
// references to the old path (the xbin.json self-scope `res:` uses plus any
// hardcoded occurrences in code — the same replace a human `sed` would do),
// and registers the copy as an independent component.
//
// Deliberately NOT copied: vault secrets (secrets don't fork) and resource
// DATA (kv/filesystem/sqlite/blob start empty — a fork is a new app).
// Cross-scope `uses` re-enter the owner-approval flow like any import
// (pendingGrants in the response). Same capability gate as /create.
func (b *Broker) apiClone(w http.ResponseWriter, r *http.Request) {
	var body struct {
		From  string `json:"from"`
		To    string `json:"to"`
		Owner string `json:"owner"` // as /create: "org:<id>" | "user:<id>" | "" (D24/D52)
	}
	if err := server.DecodeJSON(r, &body); err != nil {
		server.WriteError(w, http.StatusBadRequest, "need {from, to, owner?}")
		return
	}
	from := strings.Trim(strings.TrimSpace(body.From), "/")
	to, normal := util.NewTilePath(body.To) // the one form every check and the copy use
	if !normal {
		server.WriteError(w, http.StatusBadRequest, util.NewTilePathRefusal(body.To))
		return
	}
	if sealedRefused(w, cmp.Or(sealedNone(from, sealedNoClone), sealedNone(to, sealedNoClone))) {
		return
	}
	if from == "" || to == "" || from == to {
		server.WriteError(w, http.StatusBadRequest, "need {from, to} with distinct paths")
		return
	}
	// Cloning creates a tile at `to` — same authority as /create (the
	// ownership path rule; the confused-deputy clamp applies) — and copies
	// the source, so a human must be able to READ `from` (otherwise a
	// manager-style tile is a source-exfiltration route).
	p := auth.PrincipalOf(r)
	owner, msg := b.resolveCreateOwner(p, body.Owner)
	if msg != "" {
		server.WriteError(w, http.StatusForbidden, msg, "/docs/auth.md")
		return
	}
	if ok, msg := b.canCreateAt(p, to, owner); !ok {
		server.WriteError(w, http.StatusForbidden, msg, "/docs/auth.md")
		return
	}
	if !b.attributedCanRead(p, from) {
		server.WriteError(w, http.StatusForbidden, "cloning copies the source — your account has no read access to "+from, "/docs/auth.md")
		return
	}
	src, ok := b.Reg.Component(from)
	if !ok {
		server.WriteError(w, http.StatusNotFound, "no such component: "+from)
		return
	}
	if src.Sealed {
		// its code is xbind's own and never becomes a tree of the workspace
		server.WriteError(w, http.StatusBadRequest, server.SealedRefusal(from, "it can't be cloned, and nothing is created under xbin/"), server.SealedDocs)
		return
	}
	if src.Unfilled { // an imported tile has no files in the workspace to copy (D288)
		server.WriteError(w, http.StatusConflict, noFilesToCopy(from), "/docs/imported-tiles.md")
		return
	}
	if !util.ComponentPathOK(to) || util.ReservedTop[strings.Split(to, "/")[0]] {
		server.WriteError(w, http.StatusBadRequest, "bad or reserved clone path: "+to)
		return
	}
	// One creation at a path at a time (claimCreation): the guards below
	// and the write after them see no other creator there.
	release, ok := b.claimCreation(to)
	if !ok {
		server.WriteError(w, http.StatusConflict, creationBusy(to))
		return
	}
	defer release()
	// Nesting either way is a mess: not inside an existing component, not a
	// subtree containing one, and no nesting with the clone source.
	if err := b.guardNewComponentTree(to); err != nil {
		server.WriteError(w, http.StatusConflict, err.Error())
		return
	}
	if strings.HasPrefix(to+"/", from+"/") || strings.HasPrefix(from+"/", to+"/") {
		server.WriteError(w, http.StatusBadRequest, "clone destination must not nest with the source")
		return
	}
	// The new tile's directory is made by this call beneath the workspace,
	// following no link, and written through an os.Root of it; the source is
	// read by descriptor, following none (newtiledir.go, the sweep of
	// 2026-11-27, C3/H2): its writers can swap a directory for a link while it
	// is copied, and the new tile's tree may be one a session still writes.
	dst, err := makeTileDir(b.Reg.Root, to)
	switch {
	case errors.Is(err, errTileDirExists):
		server.WriteError(w, http.StatusConflict, to+" already exists")
		return
	case errors.Is(err, errTileDirLink):
		server.WriteError(w, http.StatusConflict, "can't clone to "+to+": "+err.Error())
		return
	case err != nil:
		server.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer dst.Close()
	// the directory made just above is this call's proof that nothing was
	// there: only now the names (tilenames.go); a refused claim removes it
	tc, ok := b.claimTileNames(w, r, to)
	if !ok {
		if err := removeTileDir(dst, b.Reg.Root, to); err != nil {
			slog.Warn("the refused creation's directory couldn't be removed", "tile", to, "err", err)
		}
		return
	}
	tc.tree = madeTree(b.Reg.Root, to, dst) // a refusal removes the copy (createundo.go)
	defer tc.finish()
	// A removed tile's deployment state at the path goes before the tree is
	// written, so the first Rescan composes the new tile in the zero state
	// (D119i) — put back if the clone is refused.
	tc.resetDeployments()

	fail := func(code int, payload map[string]any) {
		tc.undoInto(payload) // the copy removed, the claim dropped, what was moved aside put back (tilenames.go)
		server.WriteJSON(w, code, payload)
	}

	if err := tc.wrote(cloneTree(b.Reg.Root, src.Path, dst, b.copyApart(p, src.Path))); err != nil {
		fail(http.StatusInternalServerError, map[string]any{"error": "copy failed: " + err.Error()})
		return
	}
	rewritten, err := rewriteRefs(dst, from, to)
	if err != nil {
		fail(http.StatusInternalServerError, map[string]any{"error": "rewrite failed: " + err.Error()})
		return
	}

	_ = b.Reg.Rescan()

	// Same hard gate as git import: a clone whose `uses` don't resolve (a
	// hardcoded path the rewrite couldn't reach, or a genuinely broken source)
	// never enters the workspace.
	warnings := b.unresolvedUses(to)
	for _, c := range b.Reg.Components() {
		if c.Path != to && hasPrefix(c.Path, to) {
			warnings = append(warnings, b.unresolvedUses(c.Path)...)
		}
	}
	if len(warnings) > 0 {
		fail(http.StatusBadRequest, map[string]any{
			"error":    "clone rejected: the copy references things that don't exist — fix the source's xbin.json and re-clone",
			"warnings": warnings,
		})
		return
	}

	// The fork keeps the source's repo/history (or gets a fresh repo if the
	// source never had one); commit the path rewrite so it starts clean.
	b.EnsureComponentRepos()
	// (git runs in the new tile named from the workspace root, following no
	// link: tileGit, D257)
	target := filepath.Join(b.Reg.Root, filepath.FromSlash(to))
	if _, err := dst.Lstat(".git"); len(rewritten) > 0 && err == nil {
		_, _ = tileGit(b.Reg.Root, target, nil, "add", "-A")
		_, _ = tileGit(b.Reg.Root, target, nil,
			"-c", "user.email=xbin@localhost", "-c", "user.name=xbin",
			"commit", "-q", "-m", "fork from "+from)
	}
	// a copy of a template instance: its manifest's merge driver renames to the copy's path (templaterepo_driver.go)
	if err := b.ensureTemplateMergeDriver(target, to); err != nil {
		slog.Warn("clone: the manifest's merge driver couldn't be set", "tile", to, "err", err)
	}

	if b.OnStructureChange != nil {
		b.OnStructureChange()
	}
	b.Provision()

	var pending []registryGrantLite
	for _, g := range b.Pending() {
		if hasPrefix(g.From, to) {
			pending = append(pending, registryGrantLite{From: g.From, Target: g.Target, Role: g.Role})
		}
	}
	b.assignOwner(to, owner) // D24: creator-owned (workspace-owned for admins) unless requested
	out := map[string]any{"path": to, "from": from, "rewritten": rewritten, "pendingGrants": pending}
	tc.answer(out) // what a removed tile left there, moved aside (tilenames.go)
	server.WriteJSON(w, http.StatusOK, out)
}

// cloneTree copies the tile at from (workspace-relative) into dst, the new
// tile's directory: directories, regular files (mode preserved) and symbolic
// links, as links, whatever they name; other node types are left out, and so
// are the directories in skip (codeapart.go). The
// source is opened beneath root with no link on the way and walked by
// descriptor: each entry opened in its directory's descriptor without
// following a link (openEntry), so a directory its writers swap for a link
// mid-walk is never entered — the copy stops (errChanged) — and nothing
// outside the source is read. Written through dst, nothing lands outside
// the new tile.
func cloneTree(root, from string, dst *os.Root, skip apart) error {
	d, err := fsutil.OpenNoSymlinks(root, from)
	if err != nil {
		return err
	}
	defer d.Close()
	if fi, err := d.Stat(); err != nil || !fi.IsDir() {
		return cmpErr(err, fmt.Errorf("%s is not a directory", from))
	}
	return copyDirTree(d, dst, "", skip)
}

// copyDirTree copies the opened directory d into dst at rel ("" = dst's top).
func copyDirTree(d *os.File, dst *os.Root, rel string, skip apart) error {
	ents, err := listDir(d)
	if err != nil {
		return err
	}
	dfd := int(d.Fd())
	for _, e := range ents {
		r := path.Join(rel, e.name)
		if len(r) > maxTreeRel {
			return fmt.Errorf("%s: deeper than %d bytes of path", r[:64]+"…", maxTreeRel)
		}
		perm := fs.FileMode(e.st.Mode & 0o777)
		switch e.st.Mode & unix.S_IFMT {
		case unix.S_IFLNK:
			t, err := readlinkAt(dfd, d.Name(), e.name)
			if err != nil {
				return err
			}
			if err := dst.Symlink(t, r); err != nil {
				return err
			}
		case unix.S_IFDIR:
			if skip.has(r) {
				continue
			}
			sub, _, err := openEntry(dfd, d.Name(), e.name, unix.S_IFDIR)
			if err != nil {
				return err
			}
			err = dst.Mkdir(r, perm)
			if err == nil {
				err = copyDirTree(sub, dst, r, skip)
			}
			sub.Close()
			if err != nil {
				return err
			}
		case unix.S_IFREG:
			in, _, err := openEntry(dfd, d.Name(), e.name, unix.S_IFREG)
			if err != nil {
				return err
			}
			err = copyFileTo(in, dst, r, perm)
			in.Close()
			if err != nil {
				return err
			}
		default:
			// sockets, FIFOs, devices — not part of a component
		}
	}
	return nil
}

// copyFileTo writes the open file in as dst's rel, a new file (never
// through a link at the name).
func copyFileTo(in *os.File, dst *os.Root, rel string, perm fs.FileMode) error {
	o, err := dst.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(o, in); err != nil {
		o.Close()
		return err
	}
	return o.Close()
}

// rewriteRefs replaces whole-word occurrences of the old component path with
// the new one across the copied tree's text files, skipping .git and
// binaries. Returns the rewritten files (slash-relative, sorted). The tree
// is dst's — the new tile's, which a session may still write (its parent
// directory a former tile's) — walked by descriptor as cloneTree walks the
// source: a file is read and written back through one opened file, checked
// to be the very file read (openEntry, sameFile), so a link swapped in is
// never read or written through.
func rewriteRefs(dst *os.Root, from, to string) ([]string, error) {
	d, err := dst.Open(".")
	if err != nil {
		return nil, err
	}
	defer d.Close()
	var out []string
	err = rewriteDir(d, "", from, to, &out)
	sort.Strings(out)
	return out, err
}

func rewriteDir(d *os.File, rel, from, to string, out *[]string) error {
	ents, err := listDir(d)
	if err != nil {
		return err
	}
	dfd := int(d.Fd())
	for _, e := range ents {
		r := path.Join(rel, e.name)
		switch e.st.Mode & unix.S_IFMT {
		case unix.S_IFDIR:
			if e.name == ".git" || len(r) > maxTreeRel {
				continue
			}
			sub, _, err := openEntry(dfd, d.Name(), e.name, unix.S_IFDIR)
			if err != nil {
				return err
			}
			err = rewriteDir(sub, r, from, to, out)
			sub.Close()
			if err != nil {
				return err
			}
		case unix.S_IFREG:
			if e.st.Size > 4<<20 {
				continue // not a source file
			}
			changed, err := rewriteFile(dfd, d.Name(), e.name, from, to)
			if err != nil {
				return err
			}
			if changed {
				*out = append(*out, r)
			}
		}
	}
	return nil
}

// rewriteFile rewrites name in the directory dfd if it is a text file that
// names from: read through one open, written back through a second open of
// the same name that must be the same file (no link: O_NOFOLLOW; no other
// file swapped in: its device and inode).
func rewriteFile(dfd int, dirName, name, from, to string) (bool, error) {
	f, st, err := openEntry(dfd, dirName, name, unix.S_IFREG)
	if err != nil {
		return false, err
	}
	raw, err := io.ReadAll(io.LimitReader(f, 4<<20+1))
	f.Close()
	if err != nil || len(raw) > 4<<20 {
		return false, err // grew past a source file's size meanwhile: left as it is
	}
	if bytes.IndexByte(raw[:min(len(raw), 8000)], 0) >= 0 {
		return false, nil // binary
	}
	next, changed := replaceWord(string(raw), from, to)
	if !changed {
		return false, nil
	}
	hook("write", dirName, name)
	fd, err := unix.Openat(dfd, name, unix.O_WRONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, unix.ELOOP) {
			err = errChanged
		}
		return false, &os.PathError{Op: "open", Path: filepath.Join(dirName, name), Err: err}
	}
	w := os.NewFile(uintptr(fd), filepath.Join(dirName, name))
	defer w.Close()
	var now unix.Stat_t
	if err := unix.Fstat(fd, &now); err != nil {
		return false, err
	}
	if now.Dev != st.Dev || now.Ino != st.Ino || now.Mode&unix.S_IFMT != unix.S_IFREG {
		return false, &os.PathError{Op: "open", Path: w.Name(), Err: errChanged}
	}
	if err := w.Truncate(0); err != nil {
		return false, err
	}
	if _, err := w.WriteAt([]byte(next), 0); err != nil {
		return false, err
	}
	return true, nil
}

// replaceWord substitutes whole-word occurrences of from with to. "Word"
// boundaries are [A-Za-z0-9_-]: `apps/x` matches inside `res:apps/x/home`
// and `/api/apps/x/ws` (slashes delimit) but never inside `apps/x2` or
// `apps/x-y` — so a fork of apps/x can't corrupt references to siblings
// whose names merely extend it.
func replaceWord(s, from, to string) (string, bool) {
	isWord := func(c byte) bool {
		return c == '-' || c == '_' ||
			('0' <= c && c <= '9') || ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z')
	}
	var bld strings.Builder
	changed := false
	for i := 0; i < len(s); {
		j := strings.Index(s[i:], from)
		if j < 0 {
			bld.WriteString(s[i:])
			break
		}
		j += i
		end := j + len(from)
		bld.WriteString(s[i:j])
		if (j == 0 || !isWord(s[j-1])) && (end >= len(s) || !isWord(s[end])) {
			bld.WriteString(to)
			changed = true
		} else {
			bld.WriteString(from)
		}
		i = end
	}
	if !changed {
		return s, false
	}
	return bld.String(), true
}
