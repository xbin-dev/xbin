//go:build linux

package homestore

import (
	"errors"
	"io/fs"
	"os"

	"golang.org/x/sys/unix"
)

// renameNoReplace gives from the name to, replacing nothing: fs.ErrExist
// when to is there, whatever it is (renameat2 RENAME_NOREPLACE). A
// filesystem that cannot do that is refused — a plain rename would replace
// an empty directory, and a directory under homes/.enc is never replaced.
func renameNoReplace(from, to string) error {
	// removes-ok: a rename that replaces nothing (RENAME_NOREPLACE) — a new volume gets its name; what is at the name stays
	err := unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, unix.EEXIST), errors.Is(err, unix.ENOTEMPTY):
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: fs.ErrExist}
	}
	return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
}
