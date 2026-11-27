package broker

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// maxChownDepth bounds chownTree's descent: each level holds two
// descriptors, and the scope's uid makes the tree.
const maxChownDepth = 256

// chownTree hands dir and everything in it to uid:gid without following
// anything: dir's own last component is opened O_NOFOLLOW (its entry is
// xbind's, in data/resources), and each entry below by O_PATH|O_NOFOLLOW on
// its directory's descriptor — the entry itself, never what a link names,
// never opened for I/O (a FIFO doesn't block, a device isn't opened) — and
// chowned through that descriptor. A symbolic link is left as it is (its
// own owner opens nothing), so is a regular file with more than one link (a
// hard link may be a file from outside the tree) and anything on another
// filesystem; a device is left too. A directory swapped for a link between
// the listing and the open is the link the open finds: left alone.
func chownTree(dir string, uid, gid int) error {
	fd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return &os.PathError{Op: "open", Path: dir, Err: err}
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		unix.Close(fd)
		return &os.PathError{Op: "fstat", Path: dir, Err: err}
	}
	return chownDir(fd, dir, st.Dev, uid, gid, 0)
}

// chownDir chowns the directory fd (opened for reading; closed here) and
// what is in it.
func chownDir(fd int, name string, dev uint64, uid, gid, depth int) error {
	d := os.NewFile(uintptr(fd), name)
	defer d.Close()
	if err := unix.Fchown(fd, uid, gid); err != nil {
		return &os.PathError{Op: "chown", Path: name, Err: err}
	}
	if depth >= maxChownDepth {
		return fmt.Errorf("%s: deeper than %d directories, not handed further", name, maxChownDepth)
	}
	names, err := d.Readdirnames(-1)
	if err != nil {
		return &os.PathError{Op: "readdir", Path: name, Err: err}
	}
	var errs []error
	for _, n := range names {
		full := filepath.Join(name, n)
		pfd, err := unix.Openat(fd, n, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			if !errors.Is(err, unix.ENOENT) {
				errs = append(errs, &os.PathError{Op: "open", Path: full, Err: err})
			}
			continue
		}
		var st unix.Stat_t
		if err := unix.Fstat(pfd, &st); err != nil {
			unix.Close(pfd)
			errs = append(errs, &os.PathError{Op: "fstat", Path: full, Err: err})
			continue
		}
		switch t := st.Mode & unix.S_IFMT; {
		case st.Dev != dev, t == unix.S_IFLNK, t == unix.S_IFCHR, t == unix.S_IFBLK,
			t == unix.S_IFREG && st.Nlink > 1:
			unix.Close(pfd) // not the tree's own to hand over
		case t == unix.S_IFDIR:
			sub, err := unix.Openat(pfd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
			unix.Close(pfd)
			if err != nil {
				errs = append(errs, &os.PathError{Op: "open", Path: full, Err: err})
				continue
			}
			if err := chownDir(sub, full, dev, uid, gid, depth+1); err != nil {
				errs = append(errs, err)
			}
		default: // a regular file, a FIFO, a socket: through its own descriptor
			if err := unix.Fchownat(pfd, "", uid, gid, unix.AT_EMPTY_PATH); err != nil {
				errs = append(errs, &os.PathError{Op: "chown", Path: full, Err: err})
			}
			unix.Close(pfd)
		}
	}
	return errors.Join(errs...)
}
