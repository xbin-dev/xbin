//go:build linux

package sandbox

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// The socket (SOCK_SEQPACKET: whole messages). The init's first message is
// "0 ok <what>=<dev>:<ino> …" — its mounts are up, and those are their
// roots as fstat names them: "main" (the one overlay, D245), or "vol" (a
// stack's volume) and "o.<name>" (each of its overlays) — or "0 err
// <why>". Then every request is "<id> <verb> [<argument>]":
//
//	m            a clone of the one overlay (D245)
//	m <name>     a clone of a stack's overlay
//	raw          a clone of a stack's volume
//	o <json>     mount another overlay in a stack (HoldOverlay)
//	x <name>     unmount one
//
// and its answer "<id> ok" — carrying the clone, for m and raw; followed
// by the new overlay's root, for o — or "<id> err <why>". The answer
// ECHOES the request's id. An answer that is late is not an answer to the
// next request, so nothing here is ever retried on the same socket: a
// request that fails in any way — a write or read error, a timeout, an
// answer with another id, in another shape, with a mount nobody asked for
// or without the one that was — ENDS the hold (kill), and xbind ends the
// sandboxes that hold a clone, as when the hold dies by itself. A refusal
// ("err") is an answer like any other and ends nothing. And a clone is not
// believed for arriving: before it is returned it is checked to be what
// was asked for — the kernel's overlay for an overlay, FUSE for the
// volume, and the very root the init named for THAT mount (checkClone).
// A session is never handed the volume because an answer said so.

// What a hold's init names its mounts' roots by (Hold.roots).
const (
	rootMain   = "main" // the one overlay of a hold over host directories (D245)
	rootVolume = "vol"  // a stack's volume
)

// rootOverlay names a stack's overlay.
func rootOverlay(name string) string { return "o." + name }

// rootID names a mount's root: fstat's device and inode.
type rootID struct{ dev, ino uint64 }

func (r rootID) String() string { return fmt.Sprintf("%d:%d", r.dev, r.ino) }

// parseRootID reads what String wrote.
func parseRootID(s string) (rootID, bool) {
	d, i, ok := strings.Cut(s, ":")
	dev, e1 := strconv.ParseUint(d, 10, 64)
	ino, e2 := strconv.ParseUint(i, 10, 64)
	return rootID{dev, ino}, ok && e1 == nil && e2 == nil
}

// parseRoots reads the roots of a hold's first message: "<what>=<dev>:<ino> …".
func parseRoots(s string) (map[string]rootID, bool) {
	roots := map[string]rootID{}
	for _, tok := range strings.Fields(s) {
		what, id, ok := strings.Cut(tok, "=")
		root, ok2 := parseRootID(id)
		if !ok || !ok2 || what == "" {
			return nil, false
		}
		roots[what] = root
	}
	return roots, true
}

// rootOf is fd's root as fstat names it.
func rootOf(fd int) (rootID, error) {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return rootID{}, err
	}
	return rootID{uint64(st.Dev), st.Ino}, nil
}

// overlayMagic is OVERLAYFS_SUPER_MAGIC, statfs's f_type on the kernel's overlay.
const overlayMagic = 0x794c7630

// holdAnswer splits an answer "<id> ok[ <rest>]" or "<id> err <why>" and
// reports whether it is one, and the answer to request id.
func holdAnswer(msg string, id uint64) (status, rest string, ok bool) {
	got, tail, _ := strings.Cut(msg, " ")
	if n, err := strconv.ParseUint(got, 10, 64); err != nil || n != id {
		return "", "", false
	}
	status, rest, _ = strings.Cut(tail, " ")
	return status, rest, status == "ok" || status == "err"
}

// clone asks for a detached mount of what (a name of Hold.roots) and
// checks that this is what came.
func (hd *Hold) clone(req, what string, magic int64, fileName string) (*os.File, error) {
	hd.mu.Lock()
	defer hd.mu.Unlock()
	_, fd, err := hd.request(req, true)
	if err != nil {
		var refused holdRefusal
		if errors.As(err, &refused) {
			return nil, errors.New("the overlay could not be cloned: " + refused.why)
		}
		return nil, err
	}
	if err := hd.checkClone(fd, what, magic); err != nil {
		unix.Close(fd)
		return nil, hd.fail(err)
	}
	return os.NewFile(uintptr(fd), fileName), nil
}

// holdRefusal is the hold's own "no" to a request ("err <why>"): an
// answer, not a failure of the socket.
type holdRefusal struct{ why string }

func (r holdRefusal) Error() string { return r.why }

// request sends one request and reads its answer (hd.mu held): what
// follows "ok", and the fd the answer carries (-1 where none is wanted).
// The hold's refusal comes back as a holdRefusal; anything else that goes
// wrong ends the hold (fail).
func (hd *Hold) request(req string, wantFD bool) (rest string, fd int, err error) {
	if hd.broken != nil {
		return "", -1, hd.broken
	}
	select {
	case <-hd.done:
		return "", -1, errors.New("the overlay's hold is gone")
	default:
	}
	if len(req) > holdMsgMax-32 {
		return "", -1, errors.New("the request to the overlay's hold is too long") // (nothing was sent)
	}
	hd.seq++
	id := hd.seq
	_ = hd.sock.SetDeadline(time.Now().Add(holdWait))
	defer func() { _ = hd.sock.SetDeadline(time.Time{}) }()
	if _, err := hd.sock.Write([]byte(strconv.FormatUint(id, 10) + " " + req)); err != nil {
		return "", -1, hd.fail(fmt.Errorf("the overlay's hold: %w", err))
	}
	msg, fd, err := hd.recv()
	drop := func() {
		if fd >= 0 {
			unix.Close(fd)
		}
	}
	if err != nil {
		drop()
		return "", -1, hd.fail(fmt.Errorf("the overlay's hold: %w", err))
	}
	status, rest, ok := holdAnswer(msg, id)
	switch {
	case !ok:
		drop()
		return "", -1, hd.fail(fmt.Errorf("the overlay's hold answered request %d with %q", id, msg))
	case status == "err" && fd >= 0, !wantFD && fd >= 0:
		drop()
		return "", -1, hd.fail(fmt.Errorf("the overlay's hold answered request %d with a mount nobody asked for", id))
	case status == "err":
		return "", -1, holdRefusal{rest}
	case wantFD && fd < 0:
		return "", -1, hd.fail(fmt.Errorf("the overlay's hold answered request %d without the clone", id))
	}
	return rest, fd, nil
}

// fail ends the hold after a request that went wrong (hd.mu held): its
// socket can no longer be trusted to pair answers with requests. The
// hold's init — pid 1 of its namespaces — is killed; Done closes once it
// is reaped, and whoever watches Done ends the sandboxes on it. It answers
// the error every request gets from now on.
func (hd *Hold) fail(err error) error {
	if hd.broken == nil {
		hd.broken = fmt.Errorf("%w — the hold was ended", err)
		if hd.cmd.Process != nil {
			_ = hd.cmd.Process.Kill()
		}
	}
	return hd.broken
}

// checkClone reports why fd is not a clone of the mount what names: a
// mount this hold said it has, of the filesystem that mount is (the
// kernel's overlay; FUSE for a stack's volume and for an overlay
// fuse-overlayfs serves), with the very root the init named for it. A
// mount is never handed on for the socket's word alone — and an overlay's
// name never answers with the volume.
func (hd *Hold) checkClone(fd int, what string, magic int64) error {
	want, known := hd.roots[what]
	if !known {
		return fmt.Errorf("the overlay's hold handed out a mount (%s) it never said it has", what)
	}
	var sfs unix.Statfs_t
	if err := unix.Fstatfs(fd, &sfs); err != nil {
		return fmt.Errorf("the overlay's clone could not be checked: %w", err)
	}
	if int64(sfs.Type) != magic {
		return fmt.Errorf("the overlay's hold handed out a mount that is not what was asked for (%s: filesystem type %#x)", what, sfs.Type)
	}
	got, err := rootOf(fd)
	if err != nil {
		return fmt.Errorf("the overlay's clone could not be checked: %w", err)
	}
	if got != want {
		return fmt.Errorf("the overlay's hold handed out another mount than was asked for (%s: %s, not %s)", what, got, want)
	}
	return nil
}

// recv reads one message, and the fd it carries (-1: none).
func (hd *Hold) recv() (string, int, error) {
	_ = hd.sock.SetReadDeadline(time.Now().Add(holdWait))
	rc, err := hd.sock.SyscallConn()
	if err != nil {
		return "", -1, err
	}
	var (
		msg   string
		fd    = -1
		opErr error
	)
	err = rc.Read(func(sfd uintptr) bool {
		buf := make([]byte, holdMsgMax)
		oob := make([]byte, unix.CmsgSpace(4))
		n, oobn, _, _, e := unix.Recvmsg(int(sfd), buf, oob, unix.MSG_CMSG_CLOEXEC)
		switch {
		case e == unix.EAGAIN:
			return false
		case e != nil:
			opErr = e
			return true
		case n == 0:
			opErr = errors.New("it ended")
			return true
		}
		msg = string(buf[:n])
		if scms, e := unix.ParseSocketControlMessage(oob[:oobn]); e == nil && len(scms) > 0 {
			if fds, e := unix.ParseUnixRights(&scms[0]); e == nil && len(fds) > 0 {
				fd = fds[0]
				for _, extra := range fds[1:] {
					unix.Close(extra)
				}
			}
		}
		return true
	})
	if err == nil {
		err = opErr
	}
	return msg, fd, err
}
