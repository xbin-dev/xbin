package broker

// newtiledir.go — a new tile's directory, and walking a tree a sandbox
// writes by file descriptor (the sweep of 2026-11-27, C3 and H2).
//
// A new tile's path is decided on the registry (guardNewComponentTree,
// canCreateAt: lexical paths), and its directory sits beneath the workspace
// in a tree sandboxes may write: a nested path inside a former tile's
// directory, whose sessions still have it bound read-write. Made by path, a
// link swapped in on the way made xbind — on the host, with its own rights —
// create directories and write files anywhere. So the directory is made
// beneath the workspace following no link, by one exclusive mkdir in its
// parent opened the same way, and the tree is written through an os.Root of
// it: what the decision named is what is written.

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/fsutil"
)

// errTileDirExists: something is at the new tile's path already.
var errTileDirExists = errors.New("already exists")

// errTileDirLink: a symbolic link, or a file where a directory belongs, is
// on the way to the new tile's path.
var errTileDirLink = errors.New("a symbolic link or a file is on the way to it: nothing is made through it")

// makeTileDir makes root/p (slash-separated, a checked component path), the
// new tile's directory, and opens it: its parents made or found beneath root
// with no link on the way (fsutil.MkdirAllIn), p itself by one mkdir in its
// parent opened the same way — exclusive, so a directory that is there
// already, or anything else, is errTileDirExists and nothing is adopted —
// and then opened with no link on the way again, empty. A link swapped in
// meanwhile fails the call (errTileDirLink).
func makeTileDir(root, p string) (*os.Root, error) {
	parent, base := path.Split(p)
	parent = strings.TrimSuffix(parent, "/")
	if base == "" {
		return nil, fmt.Errorf("%s: not a tile path", p)
	}
	if err := fsutil.MkdirAllIn(root, filepath.FromSlash(parent), 0o755); err != nil {
		return nil, tileDirErr(err)
	}
	pr, err := fsutil.OpenRootIn(root, parent)
	if err != nil {
		return nil, tileDirErr(err)
	}
	defer pr.Close()
	if err := pr.Mkdir(base, 0o755); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return nil, errTileDirExists
		}
		return nil, err
	}
	hook("made", filepath.Join(root, filepath.FromSlash(parent)), base)
	r, err := fsutil.OpenRootIn(root, p)
	if err != nil {
		// swapped since the mkdir: a link, or the empty directory made, goes;
		// anything else at the name now is someone's, and stays
		_ = pr.Remove(base)
		return nil, tileDirErr(err)
	}
	if empty, err := rootEmpty(r); err != nil || !empty {
		r.Close()
		_ = pr.Remove(base) // never recursive: what is there is not what this call made
		return nil, cmpErr(err, fmt.Errorf("%s changed while it was made: %w", p, errTileDirExists))
	}
	return r, nil
}

// removeTileDir removes a failed creation's directory, which dst holds open
// (makeTileDir's): what is in it is removed through dst — the directory this
// call made, wherever a session may have moved it — and then the name p, in
// its parent opened beneath root with no link on the way, only if it is a
// link or an empty directory now. Nothing is ever removed recursively by
// name: a session can rename something else into the name (a directory
// holding a nested tile's source), and that stays.
func removeTileDir(dst *os.Root, root, p string) error {
	hook("remove", root, p)
	var errs []error
	if d, err := dst.Open("."); err != nil {
		errs = append(errs, err)
	} else {
		names, err := d.Readdirnames(-1)
		d.Close()
		errs = append(errs, err)
		for _, n := range names {
			errs = append(errs, dst.RemoveAll(n)) // beneath the made directory's own descriptor
		}
	}
	parent, base := path.Split(p)
	pr, err := fsutil.OpenRootIn(root, strings.TrimSuffix(parent, "/"))
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	defer pr.Close()
	return errors.Join(append(errs, pr.Remove(base))...)
}

// claimCreation claims tile, a new tile's path, for one creation request
// until release: a second creation at a path nesting with it either way —
// any of /create, /clone, /git/import, /templates/new, /builtins/import —
// is refused meanwhile (ok false), so two creators racing at one path
// never both write it: one wins, the other is refused, and the loser's
// failure removes nothing of the winner's.
func (b *Broker) claimCreation(tile string) (release func(), ok bool) {
	b.creatingMu.Lock()
	defer b.creatingMu.Unlock()
	for q := range b.creating {
		if q == tile || strings.HasPrefix(q, tile+"/") || strings.HasPrefix(tile, q+"/") {
			return nil, false
		}
	}
	if b.creating == nil {
		b.creating = map[string]bool{}
	}
	b.creating[tile] = true
	return func() {
		b.creatingMu.Lock()
		delete(b.creating, tile)
		b.creatingMu.Unlock()
	}, true
}

// creatingAt reports a creation under way at tile, or at a path it lies in.
func (b *Broker) creatingAt(tile string) bool {
	b.creatingMu.Lock()
	defer b.creatingMu.Unlock()
	for q := range b.creating {
		if q == tile || strings.HasPrefix(tile, q+"/") {
			return true
		}
	}
	return false
}

// creationBusy is claimCreation's refusal.
func creationBusy(tile string) string {
	return "can't create " + tile + ": another creation at that path is under way — try again when it is done"
}

// tileDirErr words a no-follow refusal on the way to a new tile's path.
func tileDirErr(err error) error {
	if errors.Is(err, fsutil.ErrEscapes) || errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENOTDIR) {
		return fmt.Errorf("%w (%v)", errTileDirLink, err)
	}
	return err
}

// rootEmpty reports whether r's directory has no entry.
func rootEmpty(r *os.Root) (bool, error) {
	d, err := r.Open(".")
	if err != nil {
		return false, err
	}
	defer d.Close()
	names, err := d.Readdirnames(1)
	if errors.Is(err, io.EOF) {
		return true, nil
	}
	return len(names) == 0, err
}

// adoptRefusal says why caller p may not make a tile at tile in the
// directory already there ("" when it may): that directory's files — a
// removed tile's, an admin's — become the new tile's, and its owner reads
// them, though nothing decided they may. A workspace admin, unattributed
// automation holding the workspace-management grant, the path's recorded
// owner when that is the person themselves, and an admin of the org that
// owns it may (pathOwnerIs); anyone else — an org member with Create who
// isn't its admin too — gets a new directory or an empty one. The look is
// on the directory reached with no link on the way; a link there is the
// write's to refuse. quiet words it for a person's agent, which says
// nothing of what is there.
func (b *Broker) adoptRefusal(p auth.Principal, tile string, quiet bool) string {
	if b.IsAdmin(p) || p.UserID == "" {
		return ""
	}
	if b.Users != nil {
		if u, ok := b.Users.Get(p.UserID); ok && u.IsAdmin() {
			return ""
		}
	}
	if b.pathOwnerIs(p.UserID, tile) {
		return ""
	}
	d, err := fsutil.OpenIn(b.Reg.Root, tile, "")
	if err != nil {
		return "" // nothing there (made by the call), or a link the write refuses
	}
	defer d.Close()
	if fi, err := d.Stat(); err != nil || !fi.IsDir() {
		return ""
	}
	if names, _ := d.Readdirnames(1); len(names) == 0 {
		return ""
	}
	if quiet {
		return "can't create " + tile + ": the place is taken — pick another path"
	}
	return "can't create " + tile + ": a directory with files in it is there, and it isn't a tile — " +
		"only a workspace admin can make a tile of a directory's files; pick another path"
}

// ---- walking a tree a sandbox writes ----

// entryFlags open an entry of a directory a sandbox writes: never through
// a link (the open itself refuses one), never blocking (a FIFO).
const entryFlags = unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_NONBLOCK | unix.O_NOCTTY | unix.O_CLOEXEC

// maxTreeRel bounds a walked path: a copy by path stopped at PATH_MAX, and
// one by descriptor goes no deeper.
const maxTreeRel = 4096

// openEntry opens name in the directory dfd (a descriptor of a directory
// opened the same way) without following a link and without blocking, in
// blocking mode once open, with the opened file's own stat. want is the
// type the walk saw (unix.S_IFDIR or unix.S_IFREG): anything else now is
// errChanged.
func openEntry(dfd int, dirName, name string, want uint32) (*os.File, unix.Stat_t, error) {
	var st unix.Stat_t
	full := filepath.Join(dirName, name)
	hook("open", dirName, name)
	fd, err := unix.Openat(dfd, name, entryFlags, 0)
	if err != nil {
		if errors.Is(err, unix.ELOOP) {
			err = errChanged
		}
		return nil, st, &os.PathError{Op: "open", Path: full, Err: err}
	}
	if err := unix.Fstat(fd, &st); err != nil {
		unix.Close(fd)
		return nil, st, &os.PathError{Op: "fstat", Path: full, Err: err}
	}
	if st.Mode&unix.S_IFMT != want {
		unix.Close(fd)
		return nil, st, &os.PathError{Op: "open", Path: full, Err: errChanged}
	}
	_ = unix.SetNonblock(fd, false)
	return os.NewFile(uintptr(fd), full), st, nil
}

// walkHook, when set (tests only), runs as a walk is about to open an
// entry (stage "open"), to write a rewritten file back ("write"), once a
// new tile's directory is made ("made"), or as a failed one is removed
// ("remove"): what a sandbox writing the tree may do in between.
var walkHook func(stage, dir, name string)

func hook(stage, dir, name string) {
	if walkHook != nil {
		walkHook(stage, dir, name)
	}
}

// errChanged: an entry is not what the walk saw a moment before (a link
// swapped in): the walk stops, never follows it.
var errChanged = errors.New("changed while it was read")

// treeEntry is one entry of a directory as a walk sees it.
type treeEntry struct {
	name string
	st   unix.Stat_t
}

// listDir lists the directory d by its descriptor, each entry's type and
// mode from fstatat without following a link, sorted by name; an entry gone
// since the listing is left out.
func listDir(d *os.File) ([]treeEntry, error) {
	names, err := d.Readdirnames(-1)
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	dfd := int(d.Fd())
	out := make([]treeEntry, 0, len(names))
	for _, n := range names {
		var st unix.Stat_t
		if err := unix.Fstatat(dfd, n, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			if errors.Is(err, unix.ENOENT) {
				continue
			}
			return nil, &os.PathError{Op: "lstat", Path: filepath.Join(d.Name(), n), Err: err}
		}
		out = append(out, treeEntry{name: n, st: st})
	}
	return out, nil
}

// readlinkAt reads the link name in the directory dfd.
func readlinkAt(dfd int, dirName, name string) (string, error) {
	for size := 256; ; size *= 2 {
		buf := make([]byte, size)
		n, err := unix.Readlinkat(dfd, name, buf)
		if err != nil {
			if errors.Is(err, unix.EINVAL) {
				err = errChanged // no longer a link
			}
			return "", &os.PathError{Op: "readlink", Path: filepath.Join(dirName, name), Err: err}
		}
		if n < size {
			return string(buf[:n]), nil
		}
	}
}
