//go:build linux

package fsutil

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"

	"golang.org/x/sys/unix"
)

// dialUnixIn opens root/rel with O_PATH and no link anywhere (openSocket),
// and connects through /proc/self/fd/<that fd>: the kernel's lookup of a
// magic link lands on the very dentry the fd holds, so what is connected
// to is the socket the walk found — a name swapped afterwards changes
// nothing. A socket unlinked meanwhile is still reached while its listener
// listens (the fd holds its inode): that is fine, it is the socket the walk
// found at the name, and a caller's own check of the listener (the
// runner's, of its pid namespace) applies to it as to any other.
func dialUnixIn(ctx context.Context, root, rel string) (*net.UnixConn, error) {
	fd, err := openSocket(root, rel)
	if err != nil {
		return nil, err
	}
	defer unix.Close(fd)
	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", "/proc/self/fd/"+strconv.Itoa(fd))
	if err != nil {
		return nil, err
	}
	return c.(*net.UnixConn), nil
}

// openSocket is an O_PATH fd of the socket at root/rel, reached beneath
// root without any link: one openat2(RESOLVE_BENEATH|RESOLVE_NO_SYMLINKS)
// (no O_NOFOLLOW: a link as the last step fails the open instead of being
// handed back), or, on a kernel without openat2, the step-by-step walk.
func openSocket(root, rel string) (int, error) {
	if forceFallback {
		return openSocketFallback(root, rel)
	}
	rfd, err := unix.Open(root, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, &os.PathError{Op: "open", Path: root, Err: err}
	}
	defer unix.Close(rfd)
	full := filepath.Join(root, rel)
	fd, err := openat2(rfd, rel, &unix.OpenHow{
		Flags:   unix.O_PATH | unix.O_CLOEXEC,
		Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS,
	})
	switch {
	case errors.Is(err, unix.ENOSYS):
		return openSocketFallback(root, rel) // pre-5.6 kernel
	case errors.Is(err, unix.ELOOP), errors.Is(err, unix.EXDEV):
		return -1, &os.PathError{Op: "open", Path: full, Err: ErrEscapes}
	case err != nil:
		return -1, &os.PathError{Op: "open", Path: full, Err: err}
	}
	return socketOf(fd, full)
}

// openSocketFallback is openSocket by the walk (beneath_unix.go): every
// directory of rel opened from the one before with O_NOFOLLOW, the last
// step with O_PATH|O_NOFOLLOW — which hands back a link itself rather than
// following it, and socketOf refuses it.
func openSocketFallback(root, rel string) (int, error) {
	dir, base := filepath.Split(rel)
	dfd, err := walkDir(root, filepath.Clean(dir))
	if err != nil {
		return -1, err
	}
	defer closeFd(dfd)
	full := filepath.Join(root, rel)
	if base == "" || base == "." || base == ".." {
		return -1, &os.PathError{Op: "open", Path: full, Err: ErrEscapes}
	}
	fd, err := unix.Openat(dfd, base, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, &os.PathError{Op: "open", Path: full, Err: err}
	}
	return socketOf(fd, full)
}

// socketOf admits fd when it is a socket; anything else is closed and
// refused (a link: ErrEscapes; the rest: ErrNotSocket).
func socketOf(fd int, name string) (int, error) {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		closeFd(fd)
		return -1, &os.PathError{Op: "fstat", Path: name, Err: err}
	}
	switch st.Mode & unix.S_IFMT {
	case unix.S_IFSOCK:
		return fd, nil
	case unix.S_IFLNK:
		closeFd(fd)
		return -1, &os.PathError{Op: "open", Path: name, Err: ErrEscapes}
	}
	closeFd(fd)
	return -1, &os.PathError{Op: "open", Path: name, Err: ErrNotSocket}
}
