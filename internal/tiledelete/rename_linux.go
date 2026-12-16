//go:build linux

package tiledelete

import (
	"errors"
	"io/fs"
	"path"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// renameBeneath renames root/from to root/to between their parent
// directories held open: each parent is opened from root with no symbolic
// link anywhere on the way (openat2 RESOLVE_BENEATH|RESOLVE_NO_SYMLINKS),
// and the rename is renameat2 on the two descriptors with
// RENAME_NOREPLACE — so no link planted on either path after it was looked
// at can take the move out of the workspace, to another directory of it,
// or over something that is there. rename never follows a link at the
// name it moves or at the name it makes.
func renameBeneath(root, from, to string) error {
	fromDir, err := fsutil.OpenNoSymlinks(root, path.Dir(from))
	if err != nil {
		return err
	}
	defer fromDir.Close()
	toDir, err := fsutil.OpenNoSymlinks(root, path.Dir(to))
	if err != nil {
		return err
	}
	defer toDir.Close()
	if testBeforeRename != nil {
		testBeforeRename()
	}
	a, b := int(fromDir.Fd()), int(toDir.Fd())
	err = unix.Renameat2(a, path.Base(from), b, path.Base(to), unix.RENAME_NOREPLACE)
	if errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOSYS) {
		// a filesystem that cannot say "unless it exists" atomically: look,
		// then rename — still between the two held directories
		var st unix.Stat_t
		if unix.Fstatat(b, path.Base(to), &st, unix.AT_SYMLINK_NOFOLLOW) == nil {
			return fs.ErrExist
		}
		err = unix.Renameat(a, path.Base(from), b, path.Base(to))
	}
	return err
}
