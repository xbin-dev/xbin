//go:build linux

package fsutil

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// Dir is a directory held open: what is looked up beneath it is looked up
// in that directory, whatever has been renamed or linked onto its path
// since. It is opened for search only (O_PATH), so a directory xbind may
// enter but not list serves as well as any — as a file read by its name in
// one always did.
//
// The registry's scan reads a tile's manifests through one (a tile's
// directory is its writers' to swap for a link while the scan runs), and
// opens every directory of a scan from the one Dir of the workspace root.
type Dir struct {
	fd   int
	path string // as it was named when opened: for errors, and where a kernel without openat2 resolves by path
}

const dirFlags = unix.O_PATH | unix.O_DIRECTORY | unix.O_CLOEXEC

// OpenDir opens root as it is named: the trust boundary, which may be
// reached through symbolic links.
func OpenDir(root string) (*Dir, error) {
	fd, err := unix.Open(root, dirFlags, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: root, Err: err}
	}
	return &Dir{fd: fd, path: root}, nil
}

// Dir opens the directory rel beneath d with no symbolic link anywhere on
// rel (ErrEscapes for one; see Gone). rel is a local path.
func (d *Dir) Dir(rel string) (*Dir, error) {
	rel = filepath.Clean(filepath.FromSlash(rel))
	full := filepath.Join(d.path, rel)
	if !filepath.IsLocal(rel) {
		return nil, &os.PathError{Op: "open", Path: full, Err: ErrEscapes}
	}
	if !forceFallback {
		fd, err := openat2(d.fd, rel, &unix.OpenHow{
			Flags:   dirFlags,
			Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS,
		})
		switch {
		case err == nil:
			return &Dir{fd: fd, path: full}, nil
		case errors.Is(err, unix.ELOOP), errors.Is(err, unix.EXDEV):
			return nil, &os.PathError{Op: "open", Path: full, Err: ErrEscapes}
		case !errors.Is(err, unix.ENOSYS): // (ENOSYS: a pre-5.6 kernel walks, below)
			return nil, &os.PathError{Op: "open", Path: full, Err: err}
		}
	}
	// each step from the fd before, never through a link
	fd, err := unix.Dup(d.fd)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: full, Err: err}
	}
	_, _ = unix.FcntlInt(uintptr(fd), unix.F_SETFD, unix.FD_CLOEXEC)
	name := d.path
	for _, seg := range strings.Split(rel, string(filepath.Separator)) {
		if seg == "" || seg == "." {
			continue
		}
		name = filepath.Join(name, seg)
		next, err := unix.Openat(fd, seg, dirFlags|unix.O_NOFOLLOW, 0)
		if err != nil {
			err = walkErr("open", fd, seg, name, err)
			closeFd(fd)
			return nil, err
		}
		closeFd(fd)
		fd = next
	}
	return &Dir{fd: fd, path: full}, nil
}

// Open opens rel beneath d for reading, as OpenBeneath does beneath a path:
// an in-tree symbolic link is followed, one that leaves d is ErrEscapes,
// only a regular file or a directory is returned (ErrNotRegular) and the
// open never blocks.
func (d *Dir) Open(rel string) (*os.File, error) {
	rel = filepath.Clean(filepath.FromSlash(rel))
	full := filepath.Join(d.path, rel)
	if !filepath.IsLocal(rel) {
		return nil, &os.PathError{Op: "open", Path: full, Err: ErrEscapes}
	}
	if !forceFallback {
		fd, err := openat2(d.fd, rel, &unix.OpenHow{Flags: readFlags, Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_MAGICLINKS})
		switch {
		case err == nil:
			return fileOf(fd, full)
		case errors.Is(err, unix.EXDEV):
			return nil, &os.PathError{Op: "open", Path: full, Err: ErrEscapes}
		case !errors.Is(err, unix.ENOSYS):
			return nil, &os.PathError{Op: "open", Path: full, Err: err}
		}
	}
	// Without openat2: a plain name that is no link is opened on the
	// directory's own descriptor; only a link is resolved by path
	// (openInFallback's resolve-and-compare, racy where openat2 is not).
	if !strings.ContainsRune(rel, filepath.Separator) {
		fd, err := unix.Openat(d.fd, rel, walkFileFlags, 0)
		switch {
		case err == nil:
			return fileOf(fd, full)
		case !errors.Is(err, unix.ELOOP):
			return nil, &os.PathError{Op: "open", Path: full, Err: err}
		}
	}
	return openInFallback("/proc/self/fd/"+strconv.Itoa(d.fd), "", rel)
}

// Exists reports whether name is there beneath d, as os.Stat would say (a
// link is followed, wherever it leads). An error is one that says nothing
// either way (see Gone).
func (d *Dir) Exists(name string) (bool, error) {
	ok, _, err := d.ExistsMod(name)
	return ok, err
}

// ExistsMod is Exists with the modification time of what is there, from
// the same stat (the registry's scan keeps it: D323).
func (d *Dir) ExistsMod(name string) (bool, time.Time, error) {
	var st unix.Stat_t
	err := unix.Fstatat(d.fd, name, &st, 0)
	switch {
	case err == nil:
		return true, time.Unix(st.Mtim.Unix()), nil
	case errors.Is(err, unix.ENOENT), errors.Is(err, unix.ENOTDIR), errors.Is(err, unix.ELOOP):
		return false, time.Time{}, nil
	}
	return false, time.Time{}, &os.PathError{Op: "stat", Path: filepath.Join(d.path, name), Err: err}
}

// Searchable reports whether xbind may look names up in d. A Dir is opened
// with O_PATH, which asks no permission of the directory itself: one xbind
// may not enter (mode 0000 or 0600, another user's 0700 — a lost+found, a
// database's own directory) opens all the same, and every lookup beneath
// it then answers "permission denied" whatever is or is not there.
func (d *Dir) Searchable() bool {
	ok, _ := d.SearchableBorn()
	return ok
}

// SearchableBorn is Searchable with d's birth time — when the directory was
// made on its filesystem — from the same lookup of "." (a statx where an
// fstatat was; the registry's scan keeps it: D323). The time is zero where
// the filesystem or the kernel doesn't keep one (statx before Linux 4.11:
// the fstatat, as before).
func (d *Dir) SearchableBorn() (bool, time.Time) {
	var sx unix.Statx_t
	err := unix.Statx(d.fd, ".", 0, unix.STATX_BTIME, &sx)
	if errors.Is(err, unix.ENOSYS) {
		var st unix.Stat_t
		return !Denied(unix.Fstatat(d.fd, ".", &st, 0)), time.Time{}
	}
	if Denied(err) {
		return false, time.Time{}
	}
	if err != nil || sx.Mask&unix.STATX_BTIME == 0 || sx.Btime.Sec == 0 {
		return true, time.Time{}
	}
	return true, time.Unix(sx.Btime.Sec, int64(sx.Btime.Nsec))
}

// Listable is nil when d's entries can be read, or why not (a failure
// Classify sorts). d is opened anew for reading from its own descriptor,
// never by its path: what a link put on the path meanwhile is not asked.
func (d *Dir) Listable() error {
	fd, err := unix.Openat(d.fd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return &os.PathError{Op: "open", Path: d.path, Err: err}
	}
	f := os.NewFile(uintptr(fd), d.path)
	defer f.Close()
	if _, err := f.Readdirnames(1); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

// Close releases the directory.
func (d *Dir) Close() error { return unix.Close(d.fd) }
