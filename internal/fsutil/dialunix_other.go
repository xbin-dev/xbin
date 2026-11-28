//go:build unix && !linux

package fsutil

import (
	"context"
	"net"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// dialUnixIn without O_PATH (no backend sandboxes run here): the
// directories walked without a link, the last step checked to be a socket
// without following it, then dialed by name — a swap between the check and
// the dial is not caught on these platforms.
func dialUnixIn(ctx context.Context, root, rel string) (*net.UnixConn, error) {
	dir, base := filepath.Split(rel)
	dfd, err := walkDir(root, filepath.Clean(dir))
	if err != nil {
		return nil, err
	}
	full := filepath.Join(root, rel)
	var st unix.Stat_t
	err = unix.Fstatat(dfd, base, &st, unix.AT_SYMLINK_NOFOLLOW)
	closeFd(dfd)
	switch {
	case err != nil:
		return nil, &os.PathError{Op: "open", Path: full, Err: err}
	case st.Mode&unix.S_IFMT == unix.S_IFLNK:
		return nil, &os.PathError{Op: "open", Path: full, Err: ErrEscapes}
	case st.Mode&unix.S_IFMT != unix.S_IFSOCK:
		return nil, &os.PathError{Op: "open", Path: full, Err: ErrNotSocket}
	}
	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", full)
	if err != nil {
		return nil, err
	}
	return c.(*net.UnixConn), nil
}
