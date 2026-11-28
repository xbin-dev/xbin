//go:build linux

package sandbox

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// A hold (D245, plans/wsagent/home-on-untrusted-tiles.md §4): ONE overlay
// mount kept in a namespace of its own, handed to sandboxes as detached
// clones.
//
// Several sandboxes sometimes need the same writable overlay — a person's
// sessions on one tile share the copy-on-write layer of their home — and
// two overlay mounts over one upper directory are unsafe: two
// fuse-overlayfs each keep their own picture of it, and the kernel calls
// its own "undefined". Nor may xbind mount anything where the host sees
// it. So the overlay is mounted once, by a process that is started like
// any sandbox (Launch: its own namespaces, the uid mapping every sandbox
// of this xbind gets) and does nothing else: its init mounts the overlay
// on a private tmpfs, pivots into that tmpfs, and answers each request on
// its socket with open_tree(OPEN_TREE_CLONE) of the mount — a detached
// mount of the same superblock, which crosses to xbind over SCM_RIGHTS and
// from there into a sandbox's init (Bind.Mount), which attaches it with
// move_mount. The overlay exists in the hold's mount namespace and in the
// sandboxes' and nowhere else; it dies with them.
//
// Sibling user namespaces: a kernel overlay is used like any filesystem.
// A FUSE mount is served to the mounter's kuid and kgid alone unless it is
// mounted allow_other — and allow_other, which fuse-overlayfs asks for
// when it mounts by itself, is confined to the mounting user namespace and
// its children. So the init mounts the FUSE filesystem itself, without
// allow_other, and gives fuse-overlayfs the open /dev/fuse ("/dev/fd/N");
// root of every sandbox of this xbind is that kuid (0 ↦ xbind's uid).

// The socket (SOCK_SEQPACKET: whole messages). The init's first message is
// "0 ok <dev>:<ino>" — the overlay is up, and that is its root as fstat
// names it — or "0 err <why>". Then every request is "<id> m" and its
// answer "<id> ok", carrying the clone, or "<id> err <why>": the answer
// ECHOES the request's id, so an answer that is late is never taken for
// the answer to a later request.
//
// What a request that goes wrong does to the hold depends on what the
// request does:
//
//   - one that only READS the hold's state — a clone — and is not answered
//     in time is ABANDONED: its id is remembered, the caller gets the
//     error, the hold and the sessions on it go on. Its answer, when it
//     comes after all, is drained before the next request's and the clone
//     it carries is closed: it is handed to nobody. (A clone can be slow
//     for an honest reason: refreshing the overlay waits for a session's
//     sync on a slow disk.) A hold with more than holdAbandonMax such
//     requests outstanding is not slow but stuck, and is ended;
//   - one that CHANGES the hold's state and is not answered in time ENDS
//     the hold (kill): what state it is in is then unknown;
//   - a write or read error, an answer with an id that is neither the
//     request's nor an abandoned one's, or an answer in another shape ENDS
//     the hold whatever was asked: the socket can no longer be trusted.
//
// When a hold is ended xbind ends the sandboxes that hold a clone, as
// when it dies by itself. And a clone is not believed for arriving: before
// it is returned it is checked to be this hold's overlay (checkClone).
//
// xbind's OWN process never asks a clone, or anything else a FUSE server
// must answer, a question without a bound: a wedged fuse-overlayfs would
// hold the caller — and every lock it holds — for good. checkClone asks
// the kernel for what it already knows (statx, AT_STATX_DONT_SYNC) and
// nothing else touches a clone here.

// holdWait bounds a hold's start and each request to it (a var: tests
// shorten it).
var holdWait = 30 * time.Second

// holdMsgMax bounds one message on a hold's socket.
const holdMsgMax = 4 << 10

// holdAbandonMax is how many abandoned requests a hold may have
// outstanding (asked, given up, not yet answered) before it is ended.
const holdAbandonMax = 4

// Hold is a running hold: xbind's side.
type Hold struct {
	spec HoldSpec
	cmd  *exec.Cmd
	h    *Handle
	sock *os.File
	out  *holdOutput

	mu        sync.Mutex          // one request at a time
	seq       uint64              // the last request's id
	abandoned map[uint64]struct{} // requests given up, whose answers are still to come
	root      rootID              // the overlay's root, as the init named it at the start
	broken    error               // why the hold was ended by a failed request
	done      chan struct{}
	end       sync.Once
}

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

// rootOf is fd's root as fstat names it. The hold's INIT asks this, of
// its own mount: on the fuse flavour it is a question to fuse-overlayfs,
// whose answer the kernel then keeps.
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
// not be able to hold xbind. The device is the superblock's and the inode
// the root's, as the init's fstat left them.
func rootKnown(fd int) (rootID, error) {
	var st unix.Statx_t
	if err := unix.Statx(fd, "", unix.AT_EMPTY_PATH|unix.AT_STATX_DONT_SYNC, unix.STATX_INO, &st); err != nil {
		return rootID{}, err
	}
	return rootID{unix.Mkdev(st.Dev_major, st.Dev_minor), st.Ino}, nil
}

// holdOutput keeps the tail of what the hold's init wrote to stderr.
type holdOutput struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (o *holdOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.b.Len() < holdMsgMax {
		o.b.Write(p[:min(len(p), holdMsgMax-o.b.Len())])
	}
	return len(p), nil
}

func (o *holdOutput) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return strings.TrimSpace(o.b.String())
}

// StartHold mounts hs in a hold of its own and returns once the overlay is
// up — or the reason it is not: no user namespaces, the mount refused,
// fuse-overlayfs missing or dead. hostUID and hostGID are what root in the
// hold maps to (os.Getuid, os.Getgid), as for every sandbox.
func StartHold(hs HoldSpec, hostUID, hostGID int) (*Hold, error) {
	if !Available() {
		return nil, errors.New("user namespaces are unavailable")
	}
	spec := &Spec{Hold: &hs, HostUID: hostUID, HostGID: hostGID}
	cmd, h, err := Launch(spec)
	if err != nil {
		return nil, err
	}
	hd := &Hold{spec: hs, cmd: cmd, h: h, sock: h.hold, out: &holdOutput{}, done: make(chan struct{})}
	h.hold = nil // the Hold's from here on
	cmd.Stderr = hd.out
	if err := cmd.Start(); err != nil {
		h.Cleanup()
		hd.sock.Close()
		return nil, err
	}
	fail := func(err error) (*Hold, error) {
		hd.Close() // ended and reaped: nothing reads the spec any more
		h.Cleanup()
		if out := hd.out.String(); out != "" {
			err = fmt.Errorf("%w (%s)", err, out)
		}
		return nil, err
	}
	// The hold is waited for only once its user namespace is mapped: its
	// pid, which the maps are written by, names it until it is reaped
	// (mapThenWait). The waiter only waits: the launch's Handle is this
	// goroutine's alone (a hold that dies at once — fuse-overlayfs missing —
	// would otherwise have its Cleanup race Started below).
	hd.done, err = mapThenWait(cmd, h.SetupUserns)
	if err != nil {
		return fail(fmt.Errorf("userns: %w", err))
	}
	h.Started() // the socket's other end is the hold's alone: its death is our EOF
	msg, fd, err := hd.recv(time.Now().Add(holdWait))
	if fd >= 0 {
		unix.Close(fd)
	}
	if err != nil {
		return fail(fmt.Errorf("the overlay's hold did not start: %w", err))
	}
	// it answered, so its init is long past reading the spec (in range
	// mode the second stage reads it again after the maps are written)
	h.Cleanup()
	status, rest, ok := holdAnswer(msg, 0)
	switch {
	case !ok:
		return fail(fmt.Errorf("the overlay's hold did not start: it said %q", msg))
	case status != "ok":
		return fail(errors.New(rest))
	}
	if hd.root, ok = parseRootID(rest); !ok {
		return fail(fmt.Errorf("the overlay's hold did not start: it named its overlay %q", rest))
	}
	return hd, nil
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

// Flavour is the overlay flavour the hold mounted (HoldFuse | HoldKernel).
func (hd *Hold) Flavour() string { return hd.spec.Flavour() }

// Done is closed once the hold's process is gone — ended by Close, or dead
// on its own (fuse-overlayfs exited): its clones then answer ENOTCONN, or
// are a kernel overlay nobody holds any more.
func (hd *Hold) Done() <-chan struct{} { return hd.done }

// Mount is one detached clone of the overlay, for one sandbox
// (Bind.Mount). The caller closes it once that sandbox has started.
//
// A clone that is not answered in time is given up and the hold goes on;
// a request that fails in any other way ends the hold (the socket's
// comment): the error says which, and after the second Done closes and no
// later Mount is answered. It returns within holdWait whatever the hold,
// or fuse-overlayfs behind it, does.
func (hd *Hold) Mount() (*os.File, error) {
	hd.mu.Lock()
	defer hd.mu.Unlock()
	fd, err := hd.request("m", holdReads)
	if err != nil {
		return nil, err
	}
	if err := hd.checkClone(fd); err != nil {
		unix.Close(fd)
		return nil, hd.fail(err)
	}
	return os.NewFile(uintptr(fd), "overlay-clone"), nil
}

// What a request does to the hold, which decides what its timeout means
// (the socket's comment).
const (
	holdReads   = true  // a clone: nothing in the hold changes
	holdChanges = false // anything that leaves the hold in another state
)

// ErrHoldSlow: a clone was not answered in time and was given up. The
// hold is still up; the next request may be answered.
var ErrHoldSlow = errors.New("the overlay's hold did not answer in time")

// request sends one request and reads its answer (hd.mu held): the fd the
// answer carries, or -1 for an answer without one. An "err" answer is the
// hold's refusal and returned as it is. A request that only reads and is
// not answered within holdWait is abandoned (ErrHoldSlow); anything else
// that goes wrong ends the hold.
func (hd *Hold) request(verb string, reads bool) (int, error) {
	if hd.broken != nil {
		return -1, hd.broken
	}
	select {
	case <-hd.done:
		return -1, errors.New("the overlay's hold is gone")
	default:
	}
	hd.seq++
	id := hd.seq
	deadline := time.Now().Add(holdWait)
	_ = hd.sock.SetWriteDeadline(deadline)
	defer func() { _ = hd.sock.SetDeadline(time.Time{}) }()
	if _, err := hd.sock.Write([]byte(strconv.FormatUint(id, 10) + " " + verb)); err != nil {
		// (a few short messages never fill the socket: this is no "slow")
		return -1, hd.fail(fmt.Errorf("the overlay's hold: %w", err))
	}
	for {
		msg, fd, err := hd.recv(deadline)
		closeFD := func() {
			if fd >= 0 {
				unix.Close(fd)
			}
		}
		if err != nil {
			closeFD()
			if reads && errors.Is(err, os.ErrDeadlineExceeded) {
				return -1, hd.abandon(id)
			}
			return -1, hd.fail(fmt.Errorf("the overlay's hold: %w", err))
		}
		got, status, rest, ok := holdAnswerOf(msg)
		if _, late := hd.abandoned[got]; ok && late && got != id {
			// the answer to a request that was given up: nobody waits for
			// it, and the clone it carries is nobody's
			closeFD()
			delete(hd.abandoned, got)
			continue
		}
		switch {
		case !ok || got != id:
			closeFD()
			return -1, hd.fail(fmt.Errorf("the overlay's hold answered request %d with %q", id, msg))
		case status == "err":
			closeFD()
			return -1, errors.New("the overlay could not be cloned: " + rest)
		case fd < 0:
			return -1, hd.fail(fmt.Errorf("the overlay's hold answered request %d without the clone", id))
		}
		return fd, nil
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

// checkClone reports why fd is not a clone of THIS hold's overlay: the
// very root the init named at the start — its device, which is the
// overlay's superblock's alone (so it is this filesystem and no other),
// and its inode. A mount is never handed to a sandbox on the socket's
// word alone.
//
// It asks the kernel only what the kernel already knows (rootKnown). It
// did ask fstatfs and fstat: on the fuse flavour both are requests to
// fuse-overlayfs with no bound, made by xbind itself — a server that had
// stopped answering held Mount, and the layer's lock with it, for good.
func (hd *Hold) checkClone(fd int) error {
	got, err := rootKnown(fd)
	if err != nil {
		return fmt.Errorf("the overlay's clone could not be checked: %w", err)
	}
	if got != hd.root {
		return fmt.Errorf("the overlay's hold handed out another mount than its overlay (%s, not %s)", got, hd.root)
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

// Close ends the hold — pid 1 of its namespaces, so fuse-overlayfs goes
// with it — and waits until it is reaped. The clones sandboxes still hold
// stay mounted there and stop answering (FUSE), so the caller ends those
// sandboxes first. Safe to call again.
func (hd *Hold) Close() {
	hd.end.Do(func() {
		if hd.cmd.Process != nil {
			_ = hd.cmd.Process.Kill()
		}
		select {
		case <-hd.done:
		case <-time.After(holdWait):
		}
		hd.sock.Close()
	})
}

// holdSocketpair is a hold's socket: SOCK_SEQPACKET, so each message is
// whole and either end's death is the other's EOF.
func holdSocketpair() (parent, child *os.File, err error) {
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	_ = unix.SetNonblock(fds[0], true) // deadlines on xbind's end
	return os.NewFile(uintptr(fds[0]), "hold-parent"), os.NewFile(uintptr(fds[1]), "hold-child"), nil
}

// ---- the init's side ---------------------------------------------------------

// runHold is the init of a hold (Spec.Hold): mount the overlay, leave the
// host's tree, serve clones until xbind's end of the socket closes.
func runHold(s *Spec) error {
	say := func(msg string) { _ = unix.Sendmsg(s.HoldFD, []byte(msg), nil, nil, 0) }
	mfd, fuse, err := holdMount(s)
	if err != nil {
		say("0 err " + err.Error())
		return err
	}
	root, err := rootOf(mfd)
	if err != nil {
		say("0 err stat the overlay: " + err.Error())
		return err
	}
	_ = unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0)
	if fuse != nil {
		// fuse-overlayfs gone is the overlay gone: the hold ends with it, and
		// xbind ends the sandboxes that hold a clone
		go func() {
			_ = fuse.Wait()
			os.Exit(3)
		}()
	}
	say("0 ok " + root.String())
	dbg(s.Debug, "hold: serving clones of the %s overlay", s.Hold.Flavour())
	buf := make([]byte, 64)
	for {
		n, _, _, _, err := unix.Recvmsg(s.HoldFD, buf, nil, 0)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil || n == 0 {
			os.Exit(0) // xbind closed its end, or is gone: nothing to hold for
		}
		// "<id> m": the id goes back with the answer, whatever it is
		id, verb, _ := strings.Cut(string(buf[:n]), " ")
		if _, err := strconv.ParseUint(id, 10, 64); err != nil {
			os.Exit(4) // not xbind's protocol: nothing to pair an answer with
		}
		if verb != "m" {
			say(id + " err unknown request")
			continue
		}
		if fuse == nil {
			holdRefresh(mfd, s.Debug) // a new session sees the lower layer as it is now
		}
		tfd, err := unix.OpenTree(mfd, "", unix.AT_EMPTY_PATH|unix.OPEN_TREE_CLONE|unix.OPEN_TREE_CLOEXEC)
		if err != nil {
			say(id + " err open_tree: " + err.Error())
			continue
		}
		if err := unix.Sendmsg(s.HoldFD, []byte(id+" ok"), unix.UnixRights(tfd), nil, 0); err != nil {
			unix.Close(tfd)
			os.Exit(0)
		}
		unix.Close(tfd)
	}
}

// holdMount builds the hold's world and returns an O_PATH fd on the
// overlay's mount, and fuse-overlayfs when it serves it:
//
//	<tmp>/bxhold.<random>/     a private tmpfs (privateBase)
//	  lower/                   the lower layer, bound READ-ONLY
//	  layer/                   the layer's directory (upper/, work/)
//	  root/                    a tmpfs: the hold's root after the pivot
//	    proc/                  its pid namespace's /proc
//	    m/                     the overlay
//	    old/                   where the host's tree is detached from
//
// The overlay's options name lower/ and layer/ — paths of ours — never the
// host's, which may hold a comma or a colon.
func holdMount(s *Spec) (int, *exec.Cmd, error) {
	h := s.Hold
	// Detach mount propagation so nothing we do leaks to the host.
	if err := unix.Mount("", "/", "", unix.MS_REC|unix.MS_PRIVATE, ""); err != nil {
		return -1, nil, must(err, "make-rprivate /")
	}
	base, dropBase, err := privateBase(s.BaseDir, "bxhold.", unix.MS_NOSUID|unix.MS_NODEV, "mode=0755,size=1m")
	if err != nil {
		return -1, nil, err
	}
	defer dropBase() // (once the host's tree is detached below: until then it is busy, and stays)
	lower, layer, root := filepath.Join(base, "lower"), filepath.Join(base, "layer"), filepath.Join(base, "root")
	for _, d := range []string{lower, layer, root} {
		if err := os.Mkdir(d, 0o755); err != nil {
			return -1, nil, must(err, "mkdir "+d)
		}
	}
	// the lower layer read-only here, whatever the overlay does with it
	if err := unix.Mount(h.Lower, lower, "", unix.MS_BIND|unix.MS_REC, ""); err != nil {
		return -1, nil, must(err, "bind the lower layer")
	}
	if err := remountRO(lower); err != nil {
		return -1, nil, must(err, "remount the lower layer read-only")
	}
	if filepath.Dir(h.Upper) != filepath.Dir(h.Work) {
		return -1, nil, errors.New("the overlay's upper and work directories are not in one directory")
	}
	if err := unix.Mount(filepath.Dir(h.Upper), layer, "", unix.MS_BIND|unix.MS_REC, ""); err != nil {
		return -1, nil, must(err, "bind the layer")
	}
	const tflags = unix.MS_NOSUID | unix.MS_NODEV | unix.MS_NOEXEC
	if err := unix.Mount("tmpfs", root, "tmpfs", tflags, "mode=0555,size=64k"); err != nil {
		return -1, nil, must(err, "mount the hold's root")
	}
	mp := filepath.Join(root, "m")
	for _, d := range []string{mp, filepath.Join(root, "proc"), filepath.Join(root, "old")} {
		if err := os.Mkdir(d, 0o555); err != nil {
			return -1, nil, must(err, "mkdir "+d)
		}
	}
	if err := unix.Mount("proc", filepath.Join(root, "proc"), "proc", tflags, ""); err != nil {
		return -1, nil, must(err, "mount the hold's /proc")
	}
	opt := fmt.Sprintf("lowerdir=%s,upperdir=%s,workdir=%s", lower,
		filepath.Join(layer, filepath.Base(h.Upper)), filepath.Join(layer, filepath.Base(h.Work)))
	dbg(s.Debug, "hold: overlay %s (fuse=%q)", opt, h.Fuse)
	var fuse *exec.Cmd
	if h.Fuse != "" {
		var err error
		if fuse, err = holdFuse(s, opt, mp); err != nil {
			return -1, nil, err
		}
	} else if err := holdKernel(mp, opt); err != nil {
		return -1, nil, err
	}
	mfd, err := unix.Open(mp, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, nil, must(err, "open the overlay")
	}
	// leave the host's tree: the hold — and fuse-overlayfs, rooted where we
	// are — keep a root that holds /proc and the overlay and nothing else
	if err := unix.Mount("", root, "", unix.MS_REMOUNT|unix.MS_RDONLY|tflags, ""); err != nil {
		return -1, nil, must(err, "remount the hold's root read-only")
	}
	if err := unix.PivotRoot(root, filepath.Join(root, "old")); err != nil {
		return -1, nil, must(err, "pivot_root")
	}
	if err := unix.Chdir("/"); err != nil {
		return -1, nil, must(err, "chdir /")
	}
	if err := unix.Unmount("/old", unix.MNT_DETACH); err != nil {
		return -1, nil, must(err, "detach the host's tree")
	}
	return mfd, fuse, nil
}

// holdKernel mounts the kernel's overlayfs at mp: user xattrs (the only
// ones a user namespace may write: opaque directories need them), waiting
// out a predecessor that still holds the upper (mountOverlay's reason).
func holdKernel(mp, opt string) error {
	const flags = holdKernelFlags
	err := unix.Mount("overlay", mp, "overlay", flags, opt+",userxattr")
	for i := 0; errors.Is(err, unix.EBUSY) && i < 40; i++ {
		time.Sleep(50 * time.Millisecond)
		err = unix.Mount("overlay", mp, "overlay", flags, opt+",userxattr")
	}
	return must(err, "mount the overlay (kernel overlayfs with user xattrs needs Linux 5.11)")
}

// holdKernelFlags are the kernel overlay's mount flags (a remount names them again).
const holdKernelFlags = unix.MS_NOSUID | unix.MS_NODEV | unix.MS_NOATIME

// holdRefresh makes the kernel's overlay forget the names it has looked
// up and nothing holds. The lower layer changes under a hold by design —
// it is the person's real home, which their sessions elsewhere write —
// and the overlay keeps what it saw for as long as it is mounted: a file
// since removed from the real home stays there, one since made stays
// "not there", one replaced by a rename keeps its old content. A
// reconfigure of the superblock that changes nothing drops every unused
// name (reconfigure_super → shrink_dcache_sb), so the session that is
// about to get a clone — and the open ones, for whatever they don't hold
// open — look the lower layer up again. Best effort: where the kernel
// refuses, the clone is served as before. (fuse-overlayfs keeps its own
// table of names; nothing reaches it from here.)
func holdRefresh(mfd int, debug bool) {
	if err := unix.Mount("", "/proc/self/fd/"+strconv.Itoa(mfd), "", unix.MS_REMOUNT|holdKernelFlags, ""); err != nil {
		dbg(debug, "hold: the overlay's names were not refreshed: %v", err)
	}
}

// holdFuse mounts a FUSE filesystem at mp without allow_other and starts
// fuse-overlayfs on its /dev/fuse, in the foreground: our child, so its
// exit is ours to see. It returns once the mount answers.
func holdFuse(s *Spec, opt, mp string) (*exec.Cmd, error) {
	dev, err := os.OpenFile("/dev/fuse", os.O_RDWR, 0)
	if err != nil {
		return nil, must(err, "open /dev/fuse")
	}
	defer dev.Close() // fuse-overlayfs holds its own: its death then aborts the connection
	data := fmt.Sprintf("fd=%d,rootmode=40000,user_id=0,group_id=0,default_permissions", dev.Fd())
	if err := unix.Mount("fuse-overlayfs", mp, "fuse.fuse-overlayfs", unix.MS_NOSUID|unix.MS_NODEV|unix.MS_NOATIME, data); err != nil {
		return nil, must(err, "mount fuse")
	}
	mfd, err := unix.MemfdCreate("fuse-overlayfs", unix.MFD_CLOEXEC)
	if err != nil {
		return nil, must(err, "fuse-overlayfs output")
	}
	out := os.NewFile(uintptr(mfd), "fuse-overlayfs-output")
	defer out.Close()
	fo := exec.Command(s.Hold.Fuse, "-f", "-o", opt, "/dev/fd/3")
	fo.ExtraFiles = []*os.File{dev}
	fo.Stdout, fo.Stderr = out, out
	fo.Dir = "/" // the pivot moves it into the hold's root with us
	fo.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := fo.Start(); err != nil {
		return nil, must(err, "start fuse-overlayfs")
	}
	dev.Close()
	pid := fo.Process.Pid
	// statfs is answered by fuse-overlayfs: it waits until it serves, and
	// fails once it is dead (the connection is aborted) or killed below
	late := make(chan struct{})
	watchdog := time.AfterFunc(fuseMountWait, func() { close(late); _ = fo.Process.Kill() })
	defer watchdog.Stop()
	var st unix.Statfs_t
	err = unix.Statfs(mp, &st)
	for errors.Is(err, unix.EINTR) {
		err = unix.Statfs(mp, &st)
	}
	if err == nil && st.Type == fuseMagic && !childExited(pid) {
		dbg(s.Debug, "hold: fuse-overlayfs pid %d serves the overlay (said %q)", pid, fuseOutput(out))
		return fo, nil
	}
	_ = fo.Process.Kill()
	_ = fo.Wait()
	select {
	case <-late:
		return nil, fmt.Errorf("fuse-overlayfs mount: no answer after %s: %s", fuseMountWait, fuseOutput(out))
	default:
	}
	return nil, fmt.Errorf("fuse-overlayfs mount: it exited before serving the overlay: %s", fuseOutput(out))
}
