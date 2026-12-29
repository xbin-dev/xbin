//go:build linux

package savefile

import (
	"errors"
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

// openStill opens a file to read it whatever it is: never through a link, and
// a FIFO without waiting for its other end.
const openStill = os.O_RDONLY | syscall.O_NONBLOCK | syscall.O_NOFOLLOW

// openNames opens a directory for the renames in it alone (O_PATH).
const openNames = 0x200000 | syscall.O_DIRECTORY

// What the standard library's syscall doesn't name (linux/fs.h, fcntl.h).
const (
	renameNoReplace = 1
	renameExchange  = 2
	fSetLease       = 1024
	fGetLease       = 1025
)

// sysRenameat2 is renameat2's number (0: not known here).
var sysRenameat2 = map[string]uintptr{
	"386": 353, "amd64": 316, "arm": 382, "arm64": 276, "loong64": 276, "ppc64le": 357, "riscv64": 276, "s390x": 347,
}[runtime.GOARCH]

// renameat2 renames a to b in the directory d, as flags say.
func renameat2(d *os.File, a, b string, flags uintptr) error {
	if sysRenameat2 == 0 {
		return syscall.ENOSYS
	}
	from, to, err := twoNames(a, b)
	if err != nil {
		return err
	}
	fd := d.Fd()
	defer runtime.KeepAlive(d)
	if _, _, e := syscall.Syscall6(sysRenameat2, fd, uintptr(unsafe.Pointer(from)), fd, uintptr(unsafe.Pointer(to)), flags, 0); e != 0 {
		return e
	}
	return nil
}

// linkat gives the file a of the directory d the name b too, unless there is
// one (EEXIST).
func linkat(d *os.File, a, b string) error {
	from, to, err := twoNames(a, b)
	if err != nil {
		return err
	}
	fd := d.Fd()
	defer runtime.KeepAlive(d)
	if _, _, e := syscall.Syscall6(syscall.SYS_LINKAT, fd, uintptr(unsafe.Pointer(from)), fd, uintptr(unsafe.Pointer(to)), 0, 0); e != 0 {
		return e
	}
	return nil
}

func twoNames(a, b string) (from, to *byte, err error) {
	if from, err = syscall.BytePtrFromString(a); err == nil {
		to, err = syscall.BytePtrFromString(b)
	}
	return from, to, err
}

// cantRename reports whether err is how a file system, or a kernel, says
// that it doesn't know a variant of rename: EINVAL from most (NFS, CephFS,
// 9p, a FUSE server that doesn't take the flags), ENOSYS from a kernel or a
// sandbox without renameat2, EOPNOTSUPP from some FUSE servers.
func cantRename(err error) bool {
	return errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENOSYS) || errors.Is(err, syscall.EOPNOTSUPP)
}

// swapNames exchanges the entries a and b of the directory d in one step.
// Neither is followed when it is a link. errNoSwap where that can't be done.
func swapNames(d *os.File, a, b string) error {
	if swapTest.noSwap {
		return errNoSwap
	}
	err := renameat2(d, a, b, renameExchange)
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
	err := error(syscall.ENOSYS)
	if !swapTest.noSwap {
		err = renameat2(d, from, to, renameNoReplace)
	}
	if err != nil && cantRename(err) {
		if err = syscall.EPERM; !swapTest.noLink {
			err = linkat(d, from, to)
		}
		switch {
		case err == nil:
			_ = syscall.Unlinkat(int(d.Fd()), from)
		case !errors.Is(err, syscall.EEXIST) && !errors.Is(err, syscall.ENOENT):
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
	_, _, e := syscall.Syscall(syscall.SYS_FCNTL, f.Fd(), fSetLease, syscall.F_RDLCK)
	return e == 0, e == syscall.EAGAIN
}

// leaseHeld reports whether nobody waits for f's lease to go.
func leaseHeld(f *os.File) bool {
	t, _, e := syscall.Syscall(syscall.SYS_FCNTL, f.Fd(), fGetLease, 0)
	return e == 0 && t == syscall.F_RDLCK
}

func ownerOf(fi os.FileInfo) (uid, gid uint32) {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return st.Uid, st.Gid
	}
	return 0, 0
}

// namedAt is when fi's file got the name it has: its last change of status,
// which a rename is. (Its modification time is as old as its text.)
func namedAt(fi os.FileInfo) time.Time {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return time.Unix(st.Ctim.Unix())
	}
	return fi.ModTime()
}
