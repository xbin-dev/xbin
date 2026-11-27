//go:build !unix

package sandbox

import (
	"errors"
	"io/fs"
	"os"
)

// ownedByUs is unknown off Unix (no sandbox is launched there).
func ownedByUs(fs.FileInfo) bool { return false }

// No sandbox is launched off Unix: the base directory is never locked.
func lockBaseDir(dir string) (*os.File, bool, error) {
	return nil, false, errors.New("no launch directory on this system")
}

func shareBaseDir(*os.File) error { return nil }
