//go:build linux

package fsutil

import (
	"errors"
	"os"
	"runtime"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// cantRename reports whether err is how a file system, or a kernel, says
// that it doesn't know a variant of rename: EINVAL from most (NFS, CephFS,
// 9p, a FUSE server that doesn't take the flags), ENOSYS from a kernel or a
// sandbox without renameat2, EOPNOTSUPP from some FUSE servers.
func cantRename(err error) bool {
	return errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EOPNOTSUPP)
}

// swapNames exchanges the entries a and b of the directory d in one step.
// Neither is followed when it is a link. errNoSwap where that can't be done.
func swapNames(d *os.File, a, b string) error {
	defer runtime.KeepAlive(d)
	if swapTest.noSwap {
		return errNoSwap
	}
	err := unix.Renameat2(int(d.Fd()), a, int(d.Fd()), b, unix.RENAME_EXCHANGE)
	if err != nil && cantRename(err) {
		return errNoSwap
	}
	if err != nil {
		return &os.LinkError{Op: "exchange", Old: a, New: b, Err: err}
	}
	return nil
}

// renameNew renames from to to in the directory d unless to is there
// (EEXIST), in one step: by the rename that says so or, on a file system
// without it, by a hard link. errNoSwap where neither can be done.
func renameNew(d *os.File, from, to string) error {
	defer runtime.KeepAlive(d)
	fd := int(d.Fd())
	err := error(unix.ENOSYS)
	if !swapTest.noSwap {
		err = unix.Renameat2(fd, from, fd, to, unix.RENAME_NOREPLACE)
	}
	if err != nil && cantRename(err) {
		if err = unix.EPERM; !swapTest.noLink {
			err = unix.Linkat(fd, from, fd, to, 0)
		}
		switch {
		case err == nil:
			_ = unix.Unlinkat(fd, from, 0)
		case !errors.Is(err, unix.EEXIST) && !errors.Is(err, unix.ENOENT):
			return errNoSwap // no hard links there either
		}
	}
	if err != nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
	return nil
}

// lease takes a read lease on f, open for reading: until it is closed,
// whoever opens the file for writing or cuts it waits (the kernel breaks a
// lease that isn't let go in 45 seconds). busy: somebody has it open for
// writing, so there is none to have. Neither: it can't be leased. (The
// signal a waiting writer raises, SIGIO, is one Go's runtime ignores.)
func lease(f *os.File) (leased, busy bool) {
	_, err := unix.FcntlInt(f.Fd(), unix.F_SETLEASE, unix.F_RDLCK)
	return err == nil, errors.Is(err, unix.EAGAIN)
}

// leaseHeld reports whether nobody waits for f's lease to go.
func leaseHeld(f *os.File) bool {
	t, err := unix.FcntlInt(f.Fd(), unix.F_GETLEASE, 0)
	return err == nil && t == unix.F_RDLCK
}

// namedAt is when fi's file got the name it has: its last change of status,
// which a rename is. (Its modification time is as old as its text.)
func namedAt(fi os.FileInfo) time.Time {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return time.Unix(st.Ctim.Unix())
	}
	return fi.ModTime()
}
