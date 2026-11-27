package fsutil

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
)

// ErrNotSocket is a name that is something other than a unix socket where
// one was dialed: a FIFO, a file, a directory — never connected to.
var ErrNotSocket = errors.New("not a unix socket")

// DialUnixIn connects to the unix socket at root/rel without following a
// symbolic link anywhere on rel: root is the trust boundary (it may be
// reached through links), every step of rel is taken from the one before
// it with no link allowed — the last one too, wherever it points — and
// what is connected to is the very socket inode that walk found, never a
// name looked up again. Anything there but a socket fails at once
// (ErrNotSocket), so a FIFO, a file or a directory under the socket's name
// never blocks the dial; a link fails with ErrEscapes (or the platform's
// ELOOP).
//
// For sockets in a directory a sandbox can write: a backend generation's
// listen socket lives in its own run directory, which its sandbox writes,
// and a link put under its name would otherwise send xbind's request —
// with the identity headers xbind set for the caller — to whatever socket
// the link names (another tile's backend, any unix-socket service xbind's
// user can reach). Every error is a *net.OpError with Op "dial" naming
// root/rel, so callers tell "nothing was sent" as they do for a refused
// dial.
func DialUnixIn(ctx context.Context, root, rel string) (*net.UnixConn, error) {
	addr := &net.UnixAddr{Name: filepath.Join(root, filepath.FromSlash(rel)), Net: "unix"}
	fail := func(err error) error {
		var pe *os.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		return &net.OpError{Op: "dial", Net: "unix", Addr: addr, Err: err}
	}
	if rel == "" || !filepath.IsLocal(filepath.FromSlash(rel)) {
		return nil, fail(ErrEscapes)
	}
	c, err := dialUnixIn(ctx, root, filepath.Clean(filepath.FromSlash(rel)))
	if err != nil {
		var oe *net.OpError
		if errors.As(err, &oe) && oe.Op == "dial" { // the connect itself: name the socket, not the fd it went through
			oe.Addr, oe.Source = addr, nil
			return nil, oe
		}
		return nil, fail(err)
	}
	return c, nil
}
