//go:build linux

package fsutil

import (
	"os"

	"golang.org/x/sys/unix"
)

// leaseAlone reports whether nobody else has f, which is open for reading and
// writing, open; whoever comes to open it then waits until f is closed (45
// seconds at most, then the kernel lets them in). Not so either where the file
// is another user's or on a file system without leases. (The signal that
// somebody waits, SIGIO, is one Go's runtime ignores.)
func leaseAlone(f *os.File) bool {
	_, err := unix.FcntlInt(f.Fd(), unix.F_SETLEASE, unix.F_WRLCK)
	return err == nil
}

// openForWriting reports whether some program has path open for writing, as
// far as can be told.
func openForWriting(path string) bool {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return false
	}
	defer unix.Close(fd)
	_, err = unix.FcntlInt(uintptr(fd), unix.F_SETLEASE, unix.F_RDLCK)
	return err == unix.EAGAIN
}
