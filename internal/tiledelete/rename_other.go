//go:build !linux

package tiledelete

import (
	"io/fs"
	"os"
	"path/filepath"
)

// renameBeneath renames root/from to root/to inside root: an os.Root
// refuses a path that a link would take out of it. (xbind runs on Linux,
// where the rename is made between held directories and never over
// something there: rename_linux.go. This keeps the package building, and
// honest, elsewhere.)
func renameBeneath(root, from, to string) error {
	r, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer r.Close()
	if testBeforeRename != nil {
		testBeforeRename()
	}
	if _, err := r.Lstat(filepath.FromSlash(to)); err == nil {
		return fs.ErrExist
	}
	return r.Rename(filepath.FromSlash(from), filepath.FromSlash(to))
}
