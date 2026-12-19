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
// ECHOES the request's id, so an answer that is late is never taken for
// the answer to a later request. A refusal ("err") is an answer like any
// other and ends nothing.
//
// What a request that goes wrong does to the hold depends on what the
// request does:
//
//   - one that only READS the hold's state — a clone: m, raw — and is not
//     answered in time is ABANDONED: its id is remembered, the caller gets
//     the error (ErrHoldSlow), the hold and the sessions on it go on. Its
//     answer, when it comes after all, is drained before the next
//     request's and the clone it carries is closed: it is handed to
//     nobody. (A clone can be slow for an honest reason: refreshing an
//     overlay waits for a session's sync on a slow disk.) A hold with
//     more than holdAbandonMax such requests outstanding is not slow but
//     stuck, and is ended;
//   - one that CHANGES the hold's state — o, x — and is not answered in
//     time ENDS the hold (kill): what it has mounted is then unknown;
//   - a write or read error, an answer with an id that is neither the
//     request's nor an abandoned one's, an answer in another shape, with a
//     mount nobody asked for or without the one that was, ENDS the hold
//     whatever was asked: the socket can no longer be trusted.
//
// When a hold is ended xbind ends the sandboxes that hold a clone, as
// when it dies by itself. And a clone is not believed for arriving:
// before it is returned it is checked to be the very root the init named
// for THAT mount (checkClone) — a session is never handed the volume
// because an answer said so.
//
// xbind's OWN process never asks a clone, the volume, or anything else a
// FUSE server must answer — gocryptfs, fuse-overlayfs — a question
// without a bound: a server that has stopped answering would hold the
// caller, and every lock it holds, for good. checkClone asks the kernel
// for what it already knows (statx, AT_STATX_DONT_SYNC); nothing else in
// this package touches a clone. (internal/homestore's probe, the one
// place xbind works THROUGH a clone, does it where it can be given up:
// probe.go.)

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

// rootOf is fd's root as fstat names it. The hold's INIT asks this, of
// its own mounts: of a FUSE mount it is a question to its server
// (gocryptfs, fuse-overlayfs), whose answer the kernel then keeps.
func rootOf(fd int) (rootID, error) {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return rootID{}, err
	}
	return rootID{uint64(st.Dev), st.Ino}, nil
}

// rootKnown is fd's root as the KERNEL already knows it: statx with
// AT_STATX_DONT_SYNC, which answers from what is cached and asks no
// filesystem — no FUSE server — anything. It is what xbind's own process
// uses on a clone (checkClone): a server that has stopped answering must
// not be able to hold xbind. The device is the mount's superblock's and
// the inode its root's, as the init's fstat left them.
func rootKnown(fd int) (rootID, error) {
	var st unix.Statx_t
	if err := unix.Statx(fd, "", unix.AT_EMPTY_PATH|unix.AT_STATX_DONT_SYNC, unix.STATX_INO, &st); err != nil {
		return rootID{}, err
	}
	return rootID{unix.Mkdev(st.Dev_major, st.Dev_minor), st.Ino}, nil
}

// holdAnswer splits an answer "<id> ok[ <rest>]" or "<id> err <why>" and
// reports whether it is one, and the answer to request id.
func holdAnswer(msg string, id uint64) (status, rest string, ok bool) {
	got, status, rest, ok := holdAnswerOf(msg)
	return status, rest, ok && got == id
}

// holdAnswerOf splits an answer and reports whether it is one, and whose.
func holdAnswerOf(msg string) (id uint64, status, rest string, ok bool) {
	got, tail, _ := strings.Cut(msg, " ")
	id, err := strconv.ParseUint(got, 10, 64)
	if err != nil {
		return 0, "", "", false
	}
	status, rest, _ = strings.Cut(tail, " ")
	return id, status, rest, status == "ok" || status == "err"
}

// clone asks for a detached mount of what (a name of Hold.roots) and
// checks that this is what came. It returns within holdWait whatever the
// hold, or a FUSE server behind it, does.
func (hd *Hold) clone(req, what, fileName string) (*os.File, error) {
	hd.mu.Lock()
	defer hd.mu.Unlock()
	_, fd, err := hd.request(req, true, holdReads)
	if err != nil {
		var refused holdRefusal
		if errors.As(err, &refused) {
			return nil, errors.New("the overlay could not be cloned: " + refused.why)
		}
		return nil, err
	}
	if err := hd.checkClone(fd, what); err != nil {
		unix.Close(fd)
		return nil, hd.fail(err)
	}
	return os.NewFile(uintptr(fd), fileName), nil
}

// What a request does to the hold, which decides what its timeout means
// (the socket's comment).
const (
	holdReads   = true  // a clone: nothing in the hold changes
	holdChanges = false // anything that leaves the hold in another state
)

// holdAbandonMax is how many abandoned requests a hold may have
// outstanding (asked, given up, not yet answered) before it is ended.
const holdAbandonMax = 4

// ErrHoldSlow: a clone was not answered in time and was given up. The
// hold is still up; the next request may be answered.
var ErrHoldSlow = errors.New("the overlay's hold did not answer in time")

// holdRefusal is the hold's own "no" to a request ("err <why>"): an
// answer, not a failure of the socket.
type holdRefusal struct{ why string }

func (r holdRefusal) Error() string { return r.why }

// request sends one request and reads its answer (hd.mu held): what
// follows "ok", and the fd the answer carries (-1 where none is wanted).
// The hold's refusal comes back as a holdRefusal. A request that only
// reads and is not answered within holdWait is abandoned (ErrHoldSlow);
// anything else that goes wrong ends the hold (fail).
func (hd *Hold) request(req string, wantFD, reads bool) (rest string, fd int, err error) {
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
	deadline := time.Now().Add(holdWait)
	_ = hd.sock.SetWriteDeadline(deadline)
	defer func() { _ = hd.sock.SetDeadline(time.Time{}) }()
	if _, err := hd.sock.Write([]byte(strconv.FormatUint(id, 10) + " " + req)); err != nil {
		// (a few short messages never fill the socket: this is no "slow")
		return "", -1, hd.fail(fmt.Errorf("the overlay's hold: %w", err))
	}
	taken := false // the init said it took this request (holdsteps_linux.go)
	for {
		msg, fd, err := hd.recv(deadline)
		drop := func() {
			if fd >= 0 {
				unix.Close(fd)
			}
		}
		if step, isStep := holdStepOf(msg); err == nil && isStep {
			drop()
			taken = taken || step == holdStepTook+" "+strconv.FormatUint(id, 10)
			continue
		}
		if err != nil {
			drop()
			if reads && errors.Is(err, os.ErrDeadlineExceeded) {
				return "", -1, hd.abandon(id)
			}
			if errors.Is(err, os.ErrDeadlineExceeded) {
				how := "its init never took the request"
				if taken {
					how = "its init took the request and did not answer it"
				}
				return "", -1, hd.fail(fmt.Errorf("the overlay's hold: %s within %s: %w", how, secs(holdWait), err))
			}
			return "", -1, hd.fail(fmt.Errorf("the overlay's hold: %w", err))
		}
		got, status, rest, ok := holdAnswerOf(msg)
		if _, late := hd.abandoned[got]; ok && late && got != id {
			// the answer to a request that was given up: nobody waits for
			// it, and the clone it carries is nobody's
			drop()
			delete(hd.abandoned, got)
			continue
		}
		switch {
		case !ok || got != id:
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
}

// abandon gives up a reading request that was not answered in time
// (hd.mu held): its answer, if it ever comes, is drained by the next
// request. A hold that leaves more than holdAbandonMax of them
// unanswered is ended.
func (hd *Hold) abandon(id uint64) error {
	if len(hd.abandoned) >= holdAbandonMax {
		return hd.fail(fmt.Errorf("%w: %d requests in a row went unanswered for %s each", ErrHoldSlow, len(hd.abandoned)+1, holdWait))
	}
	if hd.abandoned == nil {
		hd.abandoned = map[uint64]struct{}{}
	}
	hd.abandoned[id] = struct{}{}
	return fmt.Errorf("%w (%s): this request was given up — the hold is kept, and sessions on it go on", ErrHoldSlow, holdWait)
}

// fail ends the hold after a request that went wrong (hd.mu held): its
// socket can no longer be trusted to pair answers with requests. The
// hold's init — pid 1 of its namespaces — is killed, and its FUSE server
// with it (kill); Done closes once it is reaped, and whoever watches Done ends the sandboxes on it. It answers
// the error every request gets from now on.
func (hd *Hold) fail(err error) error {
	if hd.broken == nil {
		hd.broken = fmt.Errorf("%w — the hold was ended", err)
		hd.kill()
	}
	return hd.broken
}

// checkClone reports why fd is not a clone of the mount what names: a
// mount this hold said it has, with the very root the init named for it —
// its device, which is that mount's superblock's alone (so it is that
// filesystem and no other: the volume's is not an overlay's), and its
// inode. A mount is never handed on for the socket's word alone — and an
// overlay's name never answers with the volume.
//
// It asks the kernel only what the kernel already knows (rootKnown). It
// did ask fstatfs and fstat: of a FUSE mount both are requests to its
// server with no bound, made by xbind itself — a fuse-overlayfs or a
// gocryptfs that had stopped answering held the caller, and whatever
// lock it held, for good.
func (hd *Hold) checkClone(fd int, what string) error {
	want, known := hd.roots[what]
	if !known {
		return fmt.Errorf("the overlay's hold handed out a mount (%s) it never said it has", what)
	}
	got, err := rootKnown(fd)
	if err != nil {
		return fmt.Errorf("the overlay's clone could not be checked: %w", err)
	}
	if got != want {
		return fmt.Errorf("the overlay's hold handed out another mount than was asked for (%s: %s, not %s)", what, got, want)
	}
	return nil
}

// recv reads one message, and the fd it carries (-1: none), by deadline.
func (hd *Hold) recv(deadline time.Time) (string, int, error) {
	_ = hd.sock.SetReadDeadline(deadline)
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
