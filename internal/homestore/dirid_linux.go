//go:build linux

package homestore

import (
	"errors"

	"golang.org/x/sys/unix"
)

// dirIDOf is the identity of the directory at path, not following a link
// (statx: the birth time where the filesystem has one).
func dirIDOf(path string) (DirID, error) {
	var sx unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, path, unix.AT_SYMLINK_NOFOLLOW|unix.AT_STATX_DONT_SYNC, unix.STATX_INO|unix.STATX_TYPE|unix.STATX_BTIME, &sx); err != nil {
		return DirID{}, err
	}
	if sx.Mode&unix.S_IFMT != unix.S_IFDIR {
		return DirID{}, errors.New("not a directory")
	}
	id := DirID{Dev: unix.Mkdev(sx.Dev_major, sx.Dev_minor), Ino: sx.Ino}
	if sx.Mask&unix.STATX_BTIME != 0 {
		id.BirthSec, id.BirthNsec = sx.Btime.Sec, sx.Btime.Nsec
	}
	return id, nil
}
