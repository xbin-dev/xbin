package fsutil

import (
	"errors"
	"io/fs"
	"syscall"
)

// Gone reports whether err, from opening a directory or a file beneath one
// (Dir), says that nothing is there (any more): it does not exist, a step
// of its path is not a directory, or a symbolic link is in the way
// (ErrEscapes). Every other failure — out of descriptors, an I/O error, no
// permission — says nothing about what is there.
func Gone(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP) ||
		errors.Is(err, ErrEscapes)
}
