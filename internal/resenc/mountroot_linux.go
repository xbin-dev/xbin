package resenc

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// mountRoot asks the kernel whether the root of a mount is at path (from the
// open folder dirfd, or at dirfd itself where path is empty), and for the
// number of the mount's device. It looks up this one folder, whatever else
// is mounted on the machine, and never asks who serves the mount: a
// gocryptfs that hangs holds nobody up here. known is false where the kernel
// can't say (before Linux 5.8).
func mountRoot(dirfd int, path string) (is bool, dev uint32, known bool) {
	flags := unix.AT_SYMLINK_NOFOLLOW | unix.AT_NO_AUTOMOUNT | unix.AT_STATX_DONT_SYNC
	if path == "" {
		flags |= unix.AT_EMPTY_PATH
	}
	var st unix.Statx_t
	err := unix.Statx(dirfd, path, flags, 0, &st)
	switch {
	case errors.Is(err, unix.ENOENT), errors.Is(err, unix.ENOTDIR):
		return false, 0, true
	case err != nil:
		return false, 0, false
	case st.Attributes_mask&unix.STATX_ATTR_MOUNT_ROOT == 0:
		return false, st.Dev_minor, false
	}
	return st.Attributes&unix.STATX_ATTR_MOUNT_ROOT != 0, st.Dev_minor, true
}

// mountRootAt is mountRoot of the folder at dir.
func mountRootAt(dir string) (is bool, dev uint32, known bool) { return mountRoot(unix.AT_FDCWD, dir) }

// mountRootOf is mountRoot of the open folder f: of that very folder, not of
// what lies at its path by now.
func mountRootOf(f *os.File) (is bool, dev uint32, known bool) { return mountRoot(int(f.Fd()), "") }
