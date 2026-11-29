//go:build linux

package fsutil

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const readFlags = unix.O_RDONLY | unix.O_NONBLOCK | unix.O_NOCTTY | unix.O_CLOEXEC

// forceFallback (tests only: SetFallbackForTests) makes every opener here
// take its fallback, as on a kernel without openat2.
var forceFallback bool

// openat2Tries bounds openat2's tries on EAGAIN: openat2Quick back to back,
// the rest after a pause from 10 µs doubling to 1 ms — 42 ms at most in
// all. Measured under TestOpenBeneathRetriesEAGAIN's storm at a load of 70
// to 95 on 192 threads: a third of 36,000 opens met an EAGAIN, the longest
// run of them 19 (past the old sixteen; one in ~10,000 opens), 9.5 ms. A
// bound by count keeps what a host-wide rename storm (a sandbox renaming in
// a loop) can cost one open through "..": a second's budget let it stall
// each such open of xbind's for that second.
const openat2Tries = 64

// openat2Quick is how many tries come back to back before the pauses.
const openat2Quick = 16

// sysOpenat2 is the system call (tests: a stand-in).
var sysOpenat2 = unix.Openat2

// openat2 is unix.Openat2, tried again while it answers EAGAIN: under
// RESOLVE_BENEATH the kernel gives up on a ".." step that races a rename
// anywhere on the host (its rename seqlock moved) and asks the caller to
// retry (openat2(2)). Without the retry a legitimate in-tree "../x" fails
// as a plain error on a busy host, and a link that climbs out (a
// checkpoint's deps/) is never seen as ErrEscapes. Past openat2Tries the
// EAGAIN is the answer. Only a path with a ".." step meets it: a plain
// path (a session's start opens only those) never does.
func openat2(dirfd int, path string, how *unix.OpenHow) (fd int, err error) {
	pause := 10 * time.Microsecond
	for try := 1; ; try++ {
		fd, err = sysOpenat2(dirfd, path, how)
		if !errors.Is(err, unix.EAGAIN) || try >= openat2Tries {
			return fd, err
		}
		if try >= openat2Quick {
			time.Sleep(pause)
			pause = min(2*pause, time.Millisecond)
		}
	}
}

func openIn(root, sub, rel string) (*os.File, error) {
	if forceFallback {
		return openInFallback(root, sub, rel)
	}
	rfd, err := unix.Open(root, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: root, Err: err}
	}
	defer unix.Close(rfd)
	dfd, name := rfd, root
	if sub != "" && sub != "." {
		name = filepath.Join(root, filepath.FromSlash(sub))
		sfd, err := openat2(rfd, filepath.FromSlash(sub), &unix.OpenHow{
			Flags:   unix.O_PATH | unix.O_DIRECTORY | unix.O_CLOEXEC,
			Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS,
		})
		switch {
		case errors.Is(err, unix.ENOSYS):
			return openInFallback(root, sub, rel) // pre-5.6 kernel
		case errors.Is(err, unix.ELOOP), errors.Is(err, unix.EXDEV):
			return nil, &os.PathError{Op: "open", Path: name, Err: ErrEscapes}
		case err != nil:
			return nil, &os.PathError{Op: "open", Path: name, Err: err}
		}
		defer unix.Close(sfd)
		dfd = sfd
	}
	if rel == "" {
		rel = "."
	}
	full := filepath.Join(name, filepath.FromSlash(rel))
	fd, err := openat2(dfd, filepath.FromSlash(rel), &unix.OpenHow{
		Flags:   readFlags,
		Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_MAGICLINKS,
	})
	switch {
	case errors.Is(err, unix.ENOSYS):
		return openInFallback(root, sub, rel)
	case errors.Is(err, unix.EXDEV):
		return nil, &os.PathError{Op: "open", Path: full, Err: ErrEscapes}
	case err != nil:
		return nil, &os.PathError{Op: "open", Path: full, Err: err}
	}
	return fileOf(fd, full)
}

func openNoSymlinks(root, rel string) (*os.File, error) {
	if forceFallback {
		return openNoSymlinksFallback(root, rel)
	}
	rfd, err := unix.Open(root, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: root, Err: err}
	}
	defer unix.Close(rfd)
	full := filepath.Join(root, rel)
	fd, err := openat2(rfd, rel, &unix.OpenHow{
		Flags:   readFlags,
		Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS,
	})
	switch {
	case errors.Is(err, unix.ENOSYS):
		return openNoSymlinksFallback(root, rel) // pre-5.6 kernel
	case errors.Is(err, unix.ELOOP), errors.Is(err, unix.EXDEV):
		return nil, &os.PathError{Op: "open", Path: full, Err: ErrEscapes}
	case err != nil:
		return nil, &os.PathError{Op: "open", Path: full, Err: err}
	}
	return fileOf(fd, full)
}

// mkdirAllIn makes each step of sub with mkdirat on the directory fd the
// previous step opened with RESOLVE_NO_SYMLINKS: mkdir never follows its
// last component, and the open refuses a link, so nothing is made or
// entered anywhere but beneath root, along sub, whatever races.
func mkdirAllIn(root, sub string, perm os.FileMode) error {
	if forceFallback {
		return mkdirAllInFallback(root, sub, perm)
	}
	fd, err := unix.Open(root, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return &os.PathError{Op: "open", Path: root, Err: err}
	}
	name := root
	for _, seg := range strings.Split(filepath.ToSlash(sub), "/") {
		name = filepath.Join(name, seg)
		if err := unix.Mkdirat(fd, seg, uint32(perm.Perm())); err != nil && !errors.Is(err, unix.EEXIST) {
			unix.Close(fd)
			return &os.PathError{Op: "mkdir", Path: name, Err: err}
		}
		next, err := unix.Openat2(fd, seg, &unix.OpenHow{
			Flags:   unix.O_PATH | unix.O_DIRECTORY | unix.O_CLOEXEC,
			Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS,
		})
		unix.Close(fd)
		switch {
		case errors.Is(err, unix.ENOSYS):
			return mkdirAllInFallback(root, sub, perm) // pre-5.6 kernel
		case errors.Is(err, unix.ELOOP), errors.Is(err, unix.EXDEV):
			return &os.PathError{Op: "mkdir", Path: name, Err: ErrEscapes}
		case err != nil:
			return &os.PathError{Op: "mkdir", Path: name, Err: err}
		}
		fd = next
	}
	unix.Close(fd)
	return nil
}

func openResolved(root, rel string, allow func(string) bool) (*os.File, string, error) {
	base, real, r, err := resolveIn(root, rel, allow)
	if err != nil {
		return nil, "", err
	}
	bfd, err := unix.Open(base, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, "", &os.PathError{Op: "open", Path: base, Err: err}
	}
	defer unix.Close(bfd)
	fd, err := openat2(bfd, filepath.FromSlash(r), &unix.OpenHow{
		Flags:   readFlags,
		Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS,
	})
	switch {
	case errors.Is(err, unix.ENOSYS):
		return openResolvedFallback(real, r)
	case errors.Is(err, unix.ELOOP), errors.Is(err, unix.EXDEV):
		// The resolved path grew a symlink (or left root) after it was
		// resolved: a racing writer. Refuse; never re-resolve.
		return nil, "", &os.PathError{Op: "open", Path: real, Err: ErrEscapes}
	case err != nil:
		return nil, "", &os.PathError{Op: "open", Path: real, Err: err}
	}
	f, err := fileOf(fd, real)
	return f, r, err
}

// SetFallbackForTests makes the openers take their fallback (the walk of
// beneath_unix.go), as on a kernel without openat2, until restore: for
// tests of every package that writes or reads through them.
func SetFallbackForTests(on bool) (restore func()) {
	was := forceFallback
	forceFallback = on
	return func() { forceFallback = was }
}
