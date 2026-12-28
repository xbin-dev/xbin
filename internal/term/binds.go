package term

import (
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/util"
)

// termRootHint ends the refusal of a mount point that a symlink or a file
// the terminal's persistent layer holds is in the way of (sandbox.Spec's
// NoFollow): only a reset clears it. ASCII only: the failure record and the
// log keep printable ASCII.
const termRootHint = "the tile's persistent terminal layer holds it: reset the tile's sandbox (its window's reset button) to clear it"

// scopedBinds builds a terminal's workspace binds (plans/runtime.md).
//
//   - A ROOT terminal (rel == "") is the owner plane: the whole workspace
//     read-write (edit anything, create components, workspace-level git).
//   - A COMPONENT terminal (rel != "") is isolated: the workspace is read-only
//     EXCEPT $HOME and this component's own directory (its code + its own .git
//     repo). So a rogue agent can only touch its component and $HOME — never
//     workspace state (xbin.json, AGENTS.md, go.work), runtime data (data/,
//     .xbin/), or other components. Commits work because each component is its
//     own git repo, writable inside the component dir even while the root is ro.
//
// Read-only ExtraBinds (e.g. the SDK) are appended last. rw binds go AFTER the
// ro root so they shadow it at their paths.
//
// hide lists component dirs (workspace-relative) to mask out entirely — the
// D17a source-visibility cut for non-admin users: tiles below read level
// aren't just unlisted in the UI, their source disappears from the terminal's
// filesystem too. nil for admins.
//
// tile is the registered tile the session is on (sessionTile) and rel its
// directory: the tile itself, or a directory inside it, which is what is
// bound read-write. What is masked is decided on the tile.
func scopedBinds(root, tile, rel, homeDir string, extra []sandbox.Bind, hide []string) []sandbox.Bind {
	return scopedBindsHome(root, tile, rel, realHomeBind(root, homeDir), extra, hide)
}

// realHomeBind is the read-write bind of a person's real home (nil when
// there is none yet): homes/<key>, named from the workspace's homes/. Both
// may be the operator's links to another disk — homes/ itself, or one
// person's home — and both are followed: homes/ holds only what xbind and
// the operator make there (it is masked in every sandbox, which gets its
// own homes/<key> as a mount it cannot rename), so a link at a key is
// theirs. It is opened once, as it is named, and what was opened is
// mounted. A home that is not in homes/ is no home: its bind's source is
// refused.
func realHomeBind(root, homeDir string) *sandbox.Bind {
	if !pathIsDir(homeDir) {
		return nil
	}
	b := sandbox.Beneath(filepath.Join(root, "homes"), homeDir, homeDir, false)
	b.Follow = true // bind-ok: homes/<key> is xbind's or the operator's own entry, in a directory no sandbox is given: a link there is the operator's (a home on another disk)
	return &b
}

// scopedBindsHome is scopedBinds with the session's home as the home rule
// decided it (home.go homeBind): the person's real home read-write, or a
// clone of the tile's copy-on-write view of it, mounted at the same path —
// nil for none. The plan is built from that bind alone: nothing here binds
// a home by its path.
func scopedBindsHome(root, tile, rel string, home *sandbox.Bind, extra []sandbox.Bind, hide []string, others ...string) []sandbox.Bind {
	if rel == "" {
		return append([]sandbox.Bind{sandbox.Beneath(root, root, root, false)}, extra...) // owner plane: the workspace root itself, all rw (root terminals are disabled)
	}
	// Workspace read-only — so a tile terminal sees ALL tiles' source (needed to
	// integrate against another tile's API), but writes only its own dir + $HOME.
	// The bind is recursive (the only option in a rootless userns — see
	// sandbox.Bind), so the workspace's per-resource gocryptfs (resenc) submounts
	// are carried in; their contents are masked below, but their names stay in the
	// terminal's mountinfo. That's an accepted limitation (docs/isolation.md): a
	// terminal user can already `ls` every tile, so the mount-table names disclose
	// nothing new; truly hiding them needs resenc storage outside the workspace.
	// Layout: the root's own entries are xbind's and the operator's (no sandbox
	// writes there), so an operator's homes/ → another disk still places $HOME
	// (sandbox.Bind; a symlink a tile made never places a mount).
	ws := sandbox.Beneath(root, root, root, true) // the workspace root itself, the operator's
	ws.Layout = true
	binds := []sandbox.Bind{ws}
	// ...and the platform's secrets and other users' data are masked out entirely:
	// .xbin (owner token + frame-token secret), data (vault, the encrypted
	// resource state, and users.json password hashes), and every OTHER user's
	// $HOME. Without these the read-only bind would re-grant owner (`cat
	// .xbin/token`), defeating the tile-scoped terminal token. Applies to every
	// terminal, including the owner's own tiles.
	binds = append(binds,
		sandbox.Bind{Dst: filepath.Join(root, ".xbin"), Mask: true, RO: true},
		sandbox.Bind{Dst: filepath.Join(root, "data"), Mask: true, RO: true},
		sandbox.Bind{Dst: filepath.Join(root, "homes"), Mask: true}, // rw: own $HOME nests below
	)
	if home != nil {
		binds = append(binds, *home) // this user's $HOME — theirs, or this tile's copy of it (nests over the homes mask)
	}
	if util.ComponentPathOK(rel) {
		binds = append(binds, ownBind(root, rel)) // this component: read-write
	}
	binds = append(binds, otherBinds(root, others)...)
	// (anything else — .xbin, data, homes, a path with ".." — gets no
	// read-write bind over the masks above; sessionDir refuses such a
	// session before it comes to this)
	// D17a: mask unreadable tiles' source. Sealed (RO) covers — nothing may
	// nest back on top. Skipped, decided on the session's TILE: the tile
	// itself and a tile it lies in (can't happen while levels stay monotone
	// — the gate asks the tile, and terminal implies read — but a mask over
	// the shell's cwd must never win a race against that invariant), and a
	// tile inside the read-write directory. That a session's tile is one its
	// person may read is the gate's to ensure (sessionTile): it once asked
	// the directory's own path, and this skip let apps/crm/src open
	// read-write in an apps/crm its person had no level on.
	for _, h := range hide {
		h = strings.Trim(filepath.ToSlash(h), "/")
		if h == "" || h == tile || strings.HasPrefix(tile+"/", h+"/") || strings.HasPrefix(h+"/", rel+"/") || slices.ContainsFunc(others, func(t string) bool {
			return strings.HasPrefix(t+"/", h+"/") || strings.HasPrefix(h+"/", t+"/") // the same for each of its other tiles
		}) {
			continue
		}
		binds = append(binds, sandbox.Bind{Dst: filepath.Join(root, filepath.FromSlash(h)), Mask: true, RO: true})
	}
	return append(binds, extra...)
}

// otherBinds are the read-write binds of the tiles beside a session's first
// (several.go): each tile's own directory, never one that holds several —
// a session that could write apps/ could swap whole tiles by a rename, and
// make directories that become tiles.
func otherBinds(root string, others []string) []sandbox.Bind {
	var binds []sandbox.Bind
	for _, t := range others {
		if util.ComponentPathOK(t) {
			binds = append(binds, ownBind(root, t))
		}
	}
	return binds
}

func pathIsDir(p string) bool { fi, err := os.Stat(p); return err == nil && fi.IsDir() }

// ownBind is the read-write bind of a session's directory rel — its tile,
// or a directory inside it — at its own path: from the workspace root, the
// rest walked without following a link (sandbox.Bind's Sub; D257).
//
// The directory is the tile's writers' to replace — the person's other
// session there, a coding agent — at any moment, and prepare's look at it
// (dirWithoutLink) is long over when the sandbox's init mounts. Bound by
// its path, a directory swapped for a link to the workspace root in between
// gave the session xbind's data/ (the users file, the vault), everyone's
// homes/ or the resources' plaintext, read-write, under the masks that hide
// them: mount(2) follows a link in every component. So nothing here trusts
// the look: the session is decided on the tile its lexical path names
// (sessionTile), and what is mounted is what that same path reaches from
// the root through directories only — or the start fails, naming the link.
// The two cannot come apart.
func ownBind(root, rel string) sandbox.Bind {
	return treeBind(root, rel, false)
}

// treeBind is the bind, at its own path, of the workspace-relative path rel
// (a tile's directory, or one inside a tile), never through a link.
func treeBind(root, rel string, ro bool) sandbox.Bind {
	rel = strings.Trim(filepath.ToSlash(rel), "/")
	return sandbox.Bind{Src: root, Sub: rel, Dst: filepath.Join(root, filepath.FromSlash(rel)), RO: ro}
}

// pumpEnd (tests) is called by a session's pump once its PTY is read to the
// end and before its sockets are told it ended (sessiondir_linux_test.go).
var pumpEnd func(*Session)

func atPumpEnd(s *Session) {
	if pumpEnd != nil {
		pumpEnd(s)
	}
}

// launching is a start's last step before its sandbox is launched: every
// look at the session's directory is done and the sandbox is described.
// beforeLaunch (tests) runs here — where a session of the tile's own swaps
// a directory on the path for a link (sessiondir_linux_test.go).
func (m *Manager) launching() {
	if m.beforeLaunch != nil {
		m.beforeLaunch()
	}
}

// stageView materializes a restricted session's workspace-root VIEW dir
// (D40) under .xbin/term/ (xbind-owned, never bound into any sandbox): the
// redacted root files, a CLAUDE.md → AGENTS.md symlink when AGENTS.md is
// present, an empty .xbin/ (bx locates the workspace by xbin.json + .xbin),
// and a pre-created mountpoint dir for every nested bind — the view is bound
// READ-ONLY at the workspace root, so mountpoints can't be created later.
// Caller removes the dir when the session ends — as xbind (os.RemoveAll), as
// the boot's view-* sweep does: nothing in it is sandbox-written (WP-9b
// checked). It is bound read-only, into restricted sessions only, which have
// no CAP_SYS_ADMIN to remount it; a VM's export of it refuses writes.
func (m *Manager) stageView(rel, homeKey string, readable []string, rootFiles map[string][]byte) (string, error) {
	dir := filepath.Join(m.Root, ".xbin", "term", "view-"+util.RandomToken(8))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	fail := func(err error) (string, error) { os.RemoveAll(dir); return "", err }
	for name, content := range rootFiles {
		if filepath.Base(name) != name { // root files only — no path tricks
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o644); err != nil {
			return fail(err)
		}
	}
	if _, ok := rootFiles["AGENTS.md"]; ok {
		if err := os.Symlink("AGENTS.md", filepath.Join(dir, "CLAUDE.md")); err != nil && !os.IsExist(err) {
			return fail(err)
		}
	}
	mountpoints := append([]string{".xbin", filepath.Join("homes", homeKey), rel}, readable...)
	for _, p := range mountpoints {
		p = strings.Trim(filepath.ToSlash(p), "/")
		if p == "" || strings.HasPrefix(p, "..") {
			continue
		}
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(p)), 0o755); err != nil {
			return fail(err)
		}
	}
	return dir, nil
}

// trackView records a live view dir and the components it binds, for
// RefreshViews; dropView forgets it and removes it.
func (m *Manager) trackView(dir string, readable []string) {
	m.viewMu.Lock()
	defer m.viewMu.Unlock()
	if m.views == nil {
		m.views = map[string][]string{}
	}
	m.views[dir] = append([]string(nil), readable...)
}

// dropView forgets a view dir and removes it — after any RefreshViews write
// into it is done (viewMu), so none lands in a dir being removed.
func (m *Manager) dropView(dir string) {
	m.viewMu.Lock()
	delete(m.views, dir)
	m.viewMu.Unlock()
	_ = os.RemoveAll(dir)
}

// RefreshViews re-renders the go.work of every live restricted view (D40)
// from the workspace as it is now, over the components each binds. A view
// is staged once, at open, but its go.work's go line follows the modules'
// (D166: the go command refuses a go.work below a module it uses, for
// every command) — so a builtin updated to go 1.26.0, or a go.mod a
// terminal raised, would leave every go command in an open restricted
// terminal refusing until it was reopened. Called wherever the root
// go.work is regenerated. The view dir is xbind's, bound read-only, and
// nothing in it is a sandbox's to write. The file is rewritten in place,
// as the root one (deps.GoWork): the session's read guard granted reading
// it by its inode when the session started, so a go.work renamed over it
// would read as EACCES there (docs/isolation.md). A view staged without
// one (nothing Go readable and no SDK at open) gets a new file, which
// that session can't read.
func (m *Manager) RefreshViews() {
	if m.ViewGoWork == nil {
		return
	}
	m.viewMu.Lock()
	defer m.viewMu.Unlock()
	for dir, readable := range m.views {
		gw := m.ViewGoWork(readable)
		p := filepath.Join(dir, "go.work")
		if cur, err := os.ReadFile(p); gw == "" || (err == nil && string(cur) == gw) {
			continue
		}
		if err := fsutil.WriteFileInPlace(p, []byte(gw), 0o644); err != nil {
			slog.Warn("terminal view: go.work", "view", dir, "err", err)
		}
	}
}

// scopedBindsView is the D40 ALLOW-LIST plan for restricted terminals: the
// staged view dir READ-ONLY at the workspace root (redacted root files, and
// only the mountpoint dirs that need covering), then exactly the binds the
// principal is entitled to — each readable component RO, the session's own
// component RW, the user's $HOME RW — plus the read-only extras (SDK). No
// masks: unreadable tiles don't exist here, names included, and neither do
// .xbin/data contents or the resenc mount-table names the recursive
// real-root bind used to carry.
//
// tile is the session's tile and rel its directory (scopedBinds): rel is
// bound read-write only when the tile is one the principal may read — it
// always is, past the terminal gate, which asks the tile; otherwise the
// session's directory stays the view's empty, read-only mountpoint.
func scopedBindsView(root, tile, rel, homeDir, viewDir string, readable []string, extra []sandbox.Bind) []sandbox.Bind {
	return scopedBindsViewHome(root, tile, rel, realHomeBind(root, homeDir), viewDir, readable, extra)
}

// scopedBindsViewHome is scopedBindsView with the session's home as the
// home rule decided it (scopedBindsHome).
func scopedBindsViewHome(root, tile, rel string, home *sandbox.Bind, viewDir string, readable []string, extra []sandbox.Bind, others ...string) []sandbox.Bind {
	// the view is .xbin/term/view-<random>, staged by xbind (stageView) and
	// bound into no sandbox but read-only: named from .xbin/term, its own
	// entry never followed
	binds := []sandbox.Bind{sandbox.Beneath(filepath.Join(root, ".xbin", "term"), viewDir, root, true)}
	own := false
	for _, r := range readable {
		r = strings.Trim(filepath.ToSlash(r), "/")
		own = own || r != "" && r == tile
		if r == "" || r == rel || slices.Contains(others, r) {
			continue // own component binds RW below, and so does each other tile of the session's
		}
		// A tile nested in another is its parent's writers' to replace: one
		// that is a link now (or missing) is left out of the view, and one
		// made a link after this look is left out by the init, which says
		// so in the session's first lines (Optional) — it is never shown
		// through the link, as it was when this asked its path, and never
		// fails the start either: those writers could otherwise keep every
		// reader of the tile out of their own terminals.
		if dirWithoutLink(root, r) {
			b := treeBind(root, r, true)
			b.Optional = true
			binds = append(binds, b)
		}
	}
	if own {
		binds = append(binds, ownBind(root, rel)) // own component (or a directory in it): rw
	}
	binds = append(binds, otherBinds(root, others)...)
	if home != nil {
		binds = append(binds, *home) // own $HOME: rw — or this tile's copy of it
	}
	return append(binds, extra...)
}
