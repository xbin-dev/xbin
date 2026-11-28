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
// Denied reports whether err says xbind may not: no permission. Unlike a
// failure that says nothing (out of descriptors, an I/O error), it is an
// answer and stays one however often it is asked — a directory xbind may
// not enter holds no tile for it, as when a tile's files were read by their
// names (v0.3.79).
func Denied(err error) bool {
	return errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM)
}

func Gone(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP) ||
		errors.Is(err, ErrEscapes)
}
