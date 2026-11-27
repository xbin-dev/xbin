package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// runDirFor picks the directory holding xbind's IPC sockets (the gateway socket
// + each backend's per-generation listen socket). It is bind-mounted **RW** into
// every component sandbox, so it must live on a **tmpfs**, never the workspace
// disk: a component sandbox must not get a RW mount backed by host disk
// (plans/isolation.md — only tmpfs / gocryptfs / ro). We prefer systemd's
// RuntimeDirectory (/run/xbin) or $XDG_RUNTIME_DIR (both tmpfs), then $TMPDIR;
// a symlink under `.xbin/run` points at it for discoverability. Unix socket
// paths are limited to ~108 bytes, which is the other reason it is not under
// a deeply nested workspace.
//
// The directory is <base>/xbin-<hash of the workspace's path>/run: a name
// anybody can work out. Under $TMPDIR — taken when xbind has neither a
// RuntimeDirectory nor an $XDG_RUNTIME_DIR: started by hand from a bare
// shell, from cron, in a container — another local user can make
// xbin-<hash> first, and whoever owns it can swap the run directory inside
// it for one of their own, sockets and all. So the directory is used only
// when it is this user's own (privateRunDir); otherwise xbind's sockets go
// into a directory beside it that nobody could name beforehand.
func runDirFor(root string) string {
	link := filepath.Join(root, ".xbin", "run")
	_ = os.RemoveAll(link) // stale sockets/symlink from a previous xbind
	h := sha256.Sum256([]byte(root))
	name := "xbin-" + hex.EncodeToString(h[:4])
	for _, base := range runtimeBases() {
		dir, made, err := privateRunDir(base, name)
		if err != nil {
			continue
		}
		if !isTmpfs(dir) {
			_ = os.Remove(dir) // (the empty directory just made)
			if made != "" {
				_ = os.Remove(made) // … and the one made around it
			}
			continue
		}
		_ = os.MkdirAll(filepath.Dir(link), 0o755)
		_ = os.Symlink(dir, link)
		return dir
	}
	// No tmpfs available: fall back to the workspace and warn — a component
	// sandbox will then bind a RW host-disk run dir (set RuntimeDirectory=xbin).
	slog.Warn("run dir: no tmpfs runtime dir found (RuntimeDirectory/XDG_RUNTIME_DIR/TMPDIR); component sandboxes will get a RW host-disk run dir — set RuntimeDirectory=xbin in the unit")
	_ = os.MkdirAll(link, 0o755)
	return link
}

// privateRunDir makes the run directory <base>/<name>/run, empty, in a
// directory that is this user's own: <base>/<name> when that is a real
// directory (no link) of this user's that nobody else can write — as
// every xbind since the first has made it (0700), so an upgrade finds its
// own and uses it — and otherwise a new one beside it, <base>/<name>-<random>
// (made: its path, "" when the named one was used), with the reason
// logged. Nothing is made, removed or followed inside a directory that is
// somebody else's. A base that anybody can write without the sticky bit
// is no place for either: its entries can be swapped by anyone.
func privateRunDir(base, name string) (dir, made string, err error) {
	if err := os.MkdirAll(base, 0o700); err != nil { // (a $TMPDIR that is not there yet)
		return "", "", err
	}
	if fi, err := os.Stat(base); err != nil {
		return "", "", err
	} else if fi.Mode().Perm()&0o022 != 0 && fi.Mode()&os.ModeSticky == 0 {
		return "", "", fmt.Errorf("%s can be written by other users and is not sticky", base)
	}
	parent := filepath.Join(base, name)
	if why := ownDir(parent); why != nil {
		made, err = os.MkdirTemp(base, name+"-")
		if err != nil {
			slog.Error("run dir: not using a directory that is not this user's own", "dir", parent, "why", why.Error())
			return "", "", err
		}
		slog.Warn("run dir: "+parent+" is not this user's own, so xbind's sockets are not put there — using a private directory for this run. Remove it, or give xbind a runtime directory (RuntimeDirectory=xbin in the unit, or XDG_RUNTIME_DIR)",
			"why", why.Error(), "using", made)
		parent = made
	}
	dir = filepath.Join(parent, "run")
	_ = os.RemoveAll(dir) // a previous xbind's sockets — in a directory only this user writes
	if err := os.Mkdir(dir, 0o700); err != nil {
		return "", "", err
	}
	return dir, made, nil
}

// ownDir makes dir (0700) when nothing is there, and says why one that is
// there is not this user's own: a link or a file, another user's, or
// writable by others.
func ownDir(dir string) error {
	err := os.Mkdir(dir, 0o700)
	if err == nil || !errors.Is(err, fs.ErrExist) {
		return err
	}
	fi, err := os.Lstat(dir)
	switch {
	case err != nil:
		return err
	case !fi.IsDir():
		return errors.New("it is not a directory")
	case !ownedByUs(fi):
		return errors.New("it belongs to another user")
	case fi.Mode().Perm()&0o022 != 0:
		return fmt.Errorf("other users can write it (mode %o)", fi.Mode().Perm())
	}
	return nil
}

// ownedByUs reports whether fi belongs to this process's user (a var: a
// test plays a directory that is somebody else's).
var ownedByUs = func(fi fs.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}

// LaunchDirs lists where the sandbox package may keep what a launch makes
// on the host (sandbox.SetBaseDir), most-preferred first: a directory
// beside this workspace's run directory in each runtime location — the
// unit's RuntimeDirectory (/run/xbin: only xbind's user writes it),
// $XDG_RUNTIME_DIR (the user's own, 0700), then the temp directory. Never
// inside the run directory, which every component sandbox mounts, and
// never under the workspace, which a terminal binds recursively. In the
// temp directory the name is one anybody can work out, so somebody else
// may have taken it: SetBaseDir refuses a directory that is not this
// user's, and the caller goes on to the next.
func LaunchDirs(root string) []string {
	h := sha256.Sum256([]byte(root))
	name := "xbin-" + hex.EncodeToString(h[:4])
	var out []string
	for _, base := range runtimeBases() {
		out = append(out, filepath.Join(base, name, "sbx"))
	}
	return out
}

// runtimeBases lists tmpfs candidates for the run dir, most-preferred first.
func runtimeBases() []string {
	var out []string
	if d := os.Getenv("RUNTIME_DIRECTORY"); d != "" { // systemd RuntimeDirectory=
		out = append(out, strings.SplitN(d, ":", 2)[0])
	}
	if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" {
		out = append(out, d)
	}
	return append(out, os.TempDir())
}

// isTmpfs reports whether dir is on a tmpfs/ramfs, so a RW bind of it into a
// sandbox exposes no host disk.
func isTmpfs(dir string) bool {
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil {
		return false
	}
	switch uint32(st.Type) {
	case 0x01021994, 0x858458f6: // TMPFS_MAGIC, RAMFS_MAGIC
		return true
	}
	return false
}

// rootfsBin is where the base rootfs keeps an interpreter: the rootfs
// toolchain dirs first (the image installs Node under /usr/local/node, with
// no /usr/bin/node), then /usr/bin. The path is as seen inside the sandbox.
func rootfsBin(rootfs, name string) string {
	for _, dir := range []string{"/usr/local/node/bin", "/usr/local/bin", "/usr/bin", "/bin"} {
		if fi, err := os.Stat(filepath.Join(rootfs, dir, name)); err == nil && !fi.IsDir() {
			return dir + "/" + name
		}
	}
	return "/usr/bin/" + name
}
