package fsutil

import (
	"errors"
	"io/fs"
	"os"
	"runtime"
	"strconv"
	"syscall"
)

// Lookup is what a failure to open, list or look beneath a directory says
// about what is there (Classify). The registry's scan, its claims' presence
// check and its pending directories all ask this one function.
type Lookup int

const (
	// SaysNothing: out of descriptors or memory, an I/O error, a FUSE
	// server gone (ENOTCONN), a stale handle — and every errno not named
	// below. What is there is unknown; the next look decides.
	SaysNothing Lookup = iota
	// NothingThere: it does not exist, a step of its path is not a
	// directory, or a symbolic link or a mount is in the way (ENOENT,
	// ENOTDIR, ELOOP, EXDEV, ErrEscapes).
	NothingThere
	// MayNot: xbind may not (EACCES, EPERM). An answer that stays one however
	// often it is asked: a directory xbind may not enter holds no tile for
	// it, as when a tile's files were read by their names (v0.3.79).
	MayNot
	// Unnameable: the path is longer than the kernel resolves
	// (ENAMETOOLONG). Nothing at or beneath a path xbind can't name is a
	// tile for it — v0.3.79's walk skipped it alike.
	Unnameable
)

// Classify sorts err (from opening a directory or a file beneath one, Dir,
// or from listing one) into the Lookup it is. nil is not a failure: it
// classifies as SaysNothing, and callers test err first.
func Classify(err error) Lookup {
	switch {
	case err == nil:
		return SaysNothing
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR), errors.Is(err, syscall.ELOOP),
		errors.Is(err, syscall.EXDEV), errors.Is(err, ErrEscapes):
		return NothingThere
	case errors.Is(err, syscall.EACCES), errors.Is(err, syscall.EPERM):
		return MayNot
	case errors.Is(err, syscall.ENAMETOOLONG):
		return Unnameable
	}
	return SaysNothing
}

// Answers reports whether err says something about what is there: every
// Lookup but SaysNothing.
func Answers(err error) bool { return err != nil && Classify(err) != SaysNothing }

// Gone reports whether err says that nothing is there (any more):
// Classify's NothingThere.
func Gone(err error) bool { return err != nil && Classify(err) == NothingThere }

// Denied reports whether err says xbind may not: Classify's MayNot.
func Denied(err error) bool { return err != nil && Classify(err) == MayNot }

// PathOf is a path to d, a directory that is open, until it is closed: it
// leads to that very directory, whatever has been mounted, renamed or linked
// at its name since. It is for what takes the folder it works in by its path
// (OpenNoSymlinks, MkdirAllIn, OpenRootIn). Off Linux it is the name.
func PathOf(d *os.File) string {
	if runtime.GOOS != "linux" {
		return d.Name()
	}
	return "/proc/self/fd/" + strconv.Itoa(int(d.Fd()))
}
