//go:build linux

package sandbox

import (
	"bytes"
	"encoding/json"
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

// A hold (D245, plans/wsagent/home-on-untrusted-tiles.md §4): mounts kept
// in a namespace of their own, handed to sandboxes as detached clones.
// It holds ONE overlay over host directories (D245, described first) or a
// STACK — a gocryptfs volume and named overlays inside it (D254, "The
// stack" below).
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
//
// The stack (D254, plans/homes/encrypted-homes.md §3.4): a person's
// encrypted home. The init binds the volume's cipher directory, mounts a
// FUSE filesystem on a /dev/fuse it opened — no allow_other, by the rule
// above — pivots, and only then starts gocryptfs on that fd from the
// hold's own root (gocryptfs opens its cipher directory by path, again
// and again: the path must be one the hold's root has). A FUSE mount
// serves one kuid, so a session is never given the volume: it gets a
// clone of a KERNEL overlay whose upper and work directories are inside
// the volume — overlayfs reaches its layers with the mounter's
// credentials, so every uid of the session can use it. "raw", a clone of
// the volume itself, is for xbind's own confined runs (root of a sandbox
// is the mounting kuid), never for a session.
//
//	/                  a tmpfs, read-only: the hold's root after the pivot
//	  proc/            its pid namespace's /proc
//	  dev/null         the host's node (gocryptfs will not start without one)
//	  c/               the volume's cipher directory (a bind of the host's)
//	  v/               the volume: FUSE, served by gocryptfs
//	  e/               an empty directory: the lower of an overlay without one
//	  m/               a small tmpfs: the overlays, m/<name>, and the
//	                   read-only binds of their lowers, m/<name>.lower
//
// Nothing is mounted where the host sees it, and no mount point of the
// volume ever exists on the host's disk: a mount that fails cannot leave
// plaintext written under a bare directory.
//
// Requests on the socket are whole messages (SOCK_SEQPACKET): "m" (the
// one overlay, D245), "m <name>" (a stack's overlay), "raw" (the volume),
// "o <json>" (mount another overlay: HoldOverlay), "x <name>" (unmount
// one). Each is answered "ok" — with the clone, for m and raw — or
// "err <why>".

// holdWait bounds a hold's start and each request to it.
const holdWait = 30 * time.Second

// holdMsgMax bounds one message on a hold's socket.
const holdMsgMax = 4 << 10

// Hold is a running hold: xbind's side.
type Hold struct {
	spec HoldSpec
	cmd  *exec.Cmd
	h    *Handle
	sock *os.File
	out  *holdOutput

	mu   sync.Mutex // one request at a time
	done chan struct{}
	end  sync.Once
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
	return StartHoldWith(hs, HoldOptions{HostUID: hostUID, HostGID: hostGID})
}

// StartHoldWith is StartHold with a lock to hold and a cgroup to start in
// (HoldOptions). It returns once every mount of the spec is up: for a
// stack, gocryptfs serves the volume and the spec's overlays are mounted.
// The caller's files (the volume's key, the lock) are closed here once the
// hold's process has started, whether it then comes up or not; before that
// they are the caller's — who closes them on every path: a second Close of
// an *os.File is harmless.
func StartHoldWith(hs HoldSpec, o HoldOptions) (*Hold, error) {
	if !Available() {
		return nil, errors.New("user namespaces are unavailable")
	}
	if err := hs.Check(); err != nil {
		return nil, err
	}
	if hs.Volume != nil {
		v := *hs.Volume // Launch writes the key's number into it
		hs.Volume = &v
	}
	spec := &Spec{Hold: &hs, HostUID: o.HostUID, HostGID: o.HostGID, Lock: o.Lock}
	cmd, h, err := Launch(spec)
	if err != nil {
		return nil, err
	}
	if hs.Volume != nil {
		// A stack's init gets a small environment of its own, not xbind's:
		// xbind's may hold the vault's passphrase (auto-unseal), and a
		// process that handles a home's key has no use for it.
		cmd.Env = holdEnv()
	}
	if o.Cgroup != nil { // straight into its leaf: nothing it starts is ever outside it
		cmd.SysProcAttr.UseCgroupFD, cmd.SysProcAttr.CgroupFD = true, int(o.Cgroup.Fd())
	}
	hd := &Hold{spec: hs, cmd: cmd, h: h, sock: h.hold, out: &holdOutput{}, done: make(chan struct{})}
	h.hold = nil // the Hold's from here on
	cmd.Stderr = hd.out
	if err := cmd.Start(); err != nil {
		h.Cleanup()
		hd.sock.Close()
		return nil, err
	}
	// The waiter only waits: the launch's Handle is this goroutine's alone
	// (a hold that dies at once — fuse-overlayfs missing — would otherwise
	// have its Cleanup race Started below).
	go func() {
		_ = cmd.Wait()
		close(hd.done)
	}()
	fail := func(err error) (*Hold, error) {
		hd.Close() // ended and reaped: nothing reads the spec any more
		h.Cleanup()
		if out := hd.out.String(); out != "" {
			err = fmt.Errorf("%w (%s)", err, out)
		}
		return nil, err
	}
	if err := h.SetupUserns(); err != nil {
		return fail(fmt.Errorf("userns: %w", err))
	}
	// the socket's other end is the hold's alone (its death is our EOF),
	// and so are the lock and the volume's key from here on
	h.Started()
	msg, fd, err := hd.recv()
	if fd >= 0 {
		unix.Close(fd)
	}
	if err == nil && msg == "ok" {
		// it answered, so its init is long past reading the spec (in range
		// mode the second stage reads it again after the maps are written)
		h.Cleanup()
	}
	switch {
	case err != nil:
		return fail(fmt.Errorf("the overlay's hold did not start: %w", err))
	case msg != "ok":
		return fail(errors.New(strings.TrimPrefix(msg, "err ")))
	}
	return hd, nil
}

// holdEnv is the environment of a stack's init: what the init itself
// reads (where its temp directory is, the step trace) and nothing else.
func holdEnv() []string {
	env := []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin"}
	for _, k := range []string{"TMPDIR", "XBIN_SANDBOX_DEBUG"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// InitVolume creates the gocryptfs volume v names — `gocryptfs -init` on
// v.Cipher, which must be an empty directory, with the password on v.Key —
// in a hold's namespaces, and returns once that run has ended. Nothing is
// mounted, here or there. v.Key stays the caller's to close.
func InitVolume(v HoldVolume, o HoldOptions) error {
	v.Init = true
	hd, err := StartHoldWith(HoldSpec{Volume: &v}, o)
	if err != nil {
		return err
	}
	hd.Close()
	return nil
}

// Flavour is the overlay flavour the hold mounted (HoldFuse | HoldKernel);
// a stack's overlays are the kernel's.
func (hd *Hold) Flavour() string { return hd.spec.Flavour() }

// Done is closed once the hold's process is gone — ended by Close, or dead
// on its own (fuse-overlayfs exited): its clones then answer ENOTCONN, or
// are a kernel overlay nobody holds any more.
func (hd *Hold) Done() <-chan struct{} { return hd.done }

// Mount is one detached clone of the overlay, for one sandbox
// (Bind.Mount). The caller closes it once that sandbox has started.
func (hd *Hold) Mount() (*os.File, error) {
	if hd.spec.Volume != nil {
		return nil, errors.New("this hold is a stack: its overlays are cloned by name")
	}
	return hd.clone("m", "overlay-clone")
}

// errNoStack: a request only a stack answers was made of a hold of one
// overlay — which answers every message with a clone of that overlay, so
// it is never sent one.
var errNoStack = errors.New("this hold has no volume: it holds one overlay")

// MountOf is one detached clone of a stack's overlay name.
func (hd *Hold) MountOf(name string) (*os.File, error) {
	if hd.spec.Volume == nil {
		return nil, errNoStack
	}
	if !HoldName(name) {
		return nil, fmt.Errorf("the overlay's name %q is not a plain name", name)
	}
	return hd.clone("m "+name, "overlay-clone")
}

// Raw is one detached clone of a stack's volume itself — the gocryptfs
// mount, with everything the stack keeps in it. A FUSE mount serves one
// kuid: root of a sandbox of this xbind can use it, no other uid there
// can. It is for xbind's own confined runs (confine.Cmd.Binds), never for
// a session.
func (hd *Hold) Raw() (*os.File, error) {
	if hd.spec.Volume == nil {
		return nil, errNoStack
	}
	return hd.clone("raw", "volume-clone")
}

// AddOverlay mounts another named overlay in a running stack.
func (hd *Hold) AddOverlay(o HoldOverlay) error {
	if hd.spec.Volume == nil {
		return errNoStack
	}
	if err := o.Check(); err != nil {
		return err
	}
	b, err := json.Marshal(o)
	if err != nil {
		return err
	}
	return hd.ask("o " + string(b))
}

// DropOverlay unmounts a stack's overlay name in the hold. Clones of it
// that sandboxes still hold stay mounted there: the caller ends those
// sandboxes first.
func (hd *Hold) DropOverlay(name string) error {
	if hd.spec.Volume == nil {
		return errNoStack
	}
	if !HoldName(name) {
		return fmt.Errorf("the overlay's name %q is not a plain name", name)
	}
	return hd.ask("x " + name)
}

// Pid is the hold's process, as the host numbers it.
func (hd *Hold) Pid() int { return hd.cmd.Process.Pid }

// clone asks for a detached mount.
func (hd *Hold) clone(req, name string) (*os.File, error) {
	msg, fd, err := hd.request(req)
	switch {
	case err != nil:
		return nil, err
	case msg != "ok" || fd < 0:
		if fd >= 0 {
			unix.Close(fd)
		}
		return nil, errors.New("the overlay could not be cloned: " + strings.TrimPrefix(msg, "err "))
	}
	return os.NewFile(uintptr(fd), name), nil
}

// ask sends a request that is answered without a mount.
func (hd *Hold) ask(req string) error {
	msg, fd, err := hd.request(req)
	if fd >= 0 {
		unix.Close(fd)
	}
	switch {
	case err != nil:
		return err
	case msg != "ok":
		return errors.New(strings.TrimPrefix(msg, "err "))
	}
	return nil
}

// request sends one request and reads its answer.
func (hd *Hold) request(req string) (string, int, error) {
	if len(req) > holdMsgMax {
		return "", -1, errors.New("the request to the overlay's hold is too long")
	}
	hd.mu.Lock()
	defer hd.mu.Unlock()
	select {
	case <-hd.done:
		return "", -1, errors.New("the overlay's hold is gone")
	default:
	}
	_ = hd.sock.SetDeadline(time.Now().Add(holdWait))
	defer func() { _ = hd.sock.SetDeadline(time.Time{}) }()
	if _, err := hd.sock.Write([]byte(req)); err != nil {
		return "", -1, fmt.Errorf("the overlay's hold: %w", err)
	}
	msg, fd, err := hd.recv()
	if err != nil {
		return "", fd, fmt.Errorf("the overlay's hold: %w", err)
	}
	return msg, fd, nil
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

// holdState is what a hold's init holds once its mounts are up.
type holdState struct {
	// D245's one overlay: an O_PATH fd on its mount (-1 in a stack), and
	// whether fuse-overlayfs serves it.
	main int
	fuse bool
	// server is the FUSE server whose exit is the hold's: fuse-overlayfs,
	// or a stack's gocryptfs (nil: a kernel overlay over host directories).
	server *exec.Cmd
	// A stack: the volume's mount (-1: none) and its overlays by name.
	vol      int
	overlays map[string]*heldOverlay
}

// heldOverlay is one mounted overlay of a stack.
type heldOverlay struct {
	spec HoldOverlay
	fd   int // O_PATH on its mount
}

// runHold is the init of a hold (Spec.Hold): mount the overlay — or the
// stack — leave the host's tree, serve clones until xbind's end of the
// socket closes.
func runHold(s *Spec) error {
	say := func(msg string) { _ = unix.Sendmsg(s.HoldFD, []byte(msg), nil, nil, 0) }
	var (
		st  *holdState
		err error
	)
	if s.Hold.Volume != nil {
		st, err = holdStack(s)
	} else {
		st = &holdState{vol: -1}
		st.main, st.server, err = holdMount(s)
		st.fuse = st.server != nil
	}
	if err != nil {
		say("err " + err.Error())
		return err
	}
	_ = unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0)
	if st == nil { // the run that creates a volume: done, nothing to hold
		say("ok")
		os.Exit(0)
	}
	if st.server != nil {
		// the FUSE server gone is the mount gone: the hold ends with it, and
		// xbind ends the sandboxes that hold a clone
		go func() {
			_ = st.server.Wait()
			os.Exit(3)
		}()
	}
	say("ok")
	dbg(s.Debug, "hold: serving clones (%s overlay, volume=%v)", s.Hold.Flavour(), st.vol >= 0)
	buf := make([]byte, holdMsgMax)
	for {
		n, _, _, _, err := unix.Recvmsg(s.HoldFD, buf, nil, 0)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil || n == 0 {
			os.Exit(0) // xbind closed its end, or is gone: nothing to hold for
		}
		mfd, err := st.serve(string(buf[:n]), s.Debug)
		switch {
		case err != nil:
			say("err " + err.Error())
		case mfd < 0:
			say("ok")
		default:
			tfd, err := unix.OpenTree(mfd, "", unix.AT_EMPTY_PATH|unix.OPEN_TREE_CLONE|unix.OPEN_TREE_CLOEXEC)
			if err != nil {
				say("err open_tree: " + err.Error())
				continue
			}
			if err := unix.Sendmsg(s.HoldFD, []byte("ok"), unix.UnixRights(tfd), nil, 0); err != nil {
				unix.Close(tfd)
				os.Exit(0)
			}
			unix.Close(tfd)
		}
	}
}

// serve does one request and answers the mount to clone for it (-1: the
// request is answered without one).
//
// A hold of one overlay (D245) clones it whatever the message says, as it
// always did: xbind's side sends "m".
func (st *holdState) serve(req string, debug bool) (int, error) {
	if st.vol < 0 {
		if !st.fuse {
			holdRefresh(st.main, debug) // a new session sees the lower layer as it is now
		}
		return st.main, nil
	}
	verb, arg, _ := strings.Cut(req, " ")
	switch verb {
	case "m":
		o := st.overlays[arg]
		if o == nil {
			return -1, fmt.Errorf("this hold has no overlay %q", arg)
		}
		if o.spec.Lower != "" {
			// its lower is a directory other overlays write (holdRefresh)
			holdRefresh(o.fd, debug)
		}
		return o.fd, nil
	case "raw":
		return st.vol, nil
	case "o":
		var o HoldOverlay
		if err := json.Unmarshal([]byte(arg), &o); err != nil {
			return -1, fmt.Errorf("the overlay to add is unreadable: %w", err)
		}
		return -1, st.mountOverlay(o)
	case "x":
		return -1, st.dropOverlay(arg)
	}
	return -1, fmt.Errorf("unknown request %q", verb)
}

// holdMount builds the hold's world and returns an O_PATH fd on the
// overlay's mount, and fuse-overlayfs when it serves it:
//
//	<tmp>/bxhold.<pid>/        a private tmpfs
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
	base := filepath.Join(os.TempDir(), fmt.Sprintf("bxhold.%d", os.Getpid()))
	if err := os.MkdirAll(base, 0o755); err != nil {
		return -1, nil, must(err, "mkdir base")
	}
	if err := unix.Mount("tmpfs", base, "tmpfs", unix.MS_NOSUID|unix.MS_NODEV, "mode=0755,size=1m"); err != nil {
		return -1, nil, must(err, "mount base tmpfs")
	}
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

// ---- the stack: a gocryptfs volume and the overlays inside it (D254) -------

// The stack's paths in the hold's root, after the pivot.
const (
	holdCipherDir = "/c"   // the cipher directory
	holdVolumeDir = "/v"   // the volume
	holdEmptyDir  = "/e"   // the lower of an overlay without one
	holdMountsDir = "/m/o" // the overlays, by name
	holdLowersDir = "/m/l" // the read-only binds of their lowers, by name
)

// volumeScryptN is the scrypt cost (log2 N) a new volume is created with:
// its password is a 256-bit subkey of the vault's key already, so
// stretching it buys nothing (resenc's partitionScryptN, for the same
// reason).
const volumeScryptN = "10"

// holdStack builds a stack's world, pivots into it and brings the stack up:
// gocryptfs on the volume, then the spec's overlays. For the run that
// creates a volume (HoldVolume.Init) it runs `gocryptfs -init` instead and
// answers nil.
func holdStack(s *Spec) (*holdState, error) {
	v := s.Hold.Volume
	if v.KeyFD <= 0 {
		return nil, errors.New("the volume's key was not handed over")
	}
	key := os.NewFile(uintptr(v.KeyFD), "volume-key")
	defer key.Close()
	// The hold hands a home's key to gocryptfs, which keeps it: no core
	// file of this process, nor (RLIMIT_CORE is inherited; gocryptfs makes
	// itself non-dumpable too) of that one.
	if err := unix.Setrlimit(unix.RLIMIT_CORE, &unix.Rlimit{}); err != nil {
		return nil, must(err, "switch core dumps off")
	}
	if err := unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0); err != nil {
		return nil, must(err, "switch core dumps off")
	}
	// Detach mount propagation so nothing we do leaks to the host.
	if err := unix.Mount("", "/", "", unix.MS_REC|unix.MS_PRIVATE, ""); err != nil {
		return nil, must(err, "make-rprivate /")
	}
	base := filepath.Join(os.TempDir(), fmt.Sprintf("bxhold.%d", os.Getpid()))
	if err := os.MkdirAll(base, 0o755); err != nil {
		return nil, must(err, "mkdir base")
	}
	if err := unix.Mount("tmpfs", base, "tmpfs", unix.MS_NOSUID|unix.MS_NODEV, "mode=0755,size=1m"); err != nil {
		return nil, must(err, "mount base tmpfs")
	}
	root := filepath.Join(base, "root")
	if err := os.Mkdir(root, 0o755); err != nil {
		return nil, must(err, "mkdir "+root)
	}
	const tflags = unix.MS_NOSUID | unix.MS_NODEV | unix.MS_NOEXEC
	if err := unix.Mount("tmpfs", root, "tmpfs", tflags, "mode=0555,size=64k"); err != nil {
		return nil, must(err, "mount the hold's root")
	}
	in := func(p string) string { return filepath.Join(root, p) }
	for _, d := range []string{"proc", "old", "dev", holdCipherDir, holdVolumeDir, holdEmptyDir, "m"} {
		if err := os.Mkdir(in(d), 0o555); err != nil {
			return nil, must(err, "mkdir "+d)
		}
	}
	// /dev/null, the host's node: gocryptfs opens it before anything else
	// (and exits where it cannot), and os/exec gives it to a child as stdin
	if err := os.WriteFile(in("dev/null"), nil, 0o444); err != nil {
		return nil, must(err, "make /dev/null's mount point")
	}
	if err := unix.Mount("/dev/null", in("dev/null"), "", unix.MS_BIND, ""); err != nil {
		return nil, must(err, "bind /dev/null")
	}
	if err := unix.Mount("proc", in("proc"), "proc", tflags, ""); err != nil {
		return nil, must(err, "mount the hold's /proc")
	}
	if err := unix.Mount("tmpfs", in("m"), "tmpfs", tflags, "mode=0700,size=64k"); err != nil {
		return nil, must(err, "mount the overlays' directory")
	}
	for _, d := range []string{holdMountsDir, holdLowersDir} {
		if err := os.Mkdir(in(d), 0o700); err != nil {
			return nil, must(err, "mkdir "+d)
		}
	}
	// The ciphertext: the one thing of the host's this hold keeps. A
	// directory that is not there fails here — never a new, empty volume
	// in its place.
	if fi, err := os.Lstat(v.Cipher); err != nil || !fi.IsDir() {
		if err == nil {
			err = errors.New("not a directory")
		}
		return nil, must(err, "the volume's cipher directory")
	}
	if err := unix.Mount(v.Cipher, in(holdCipherDir), "", unix.MS_BIND|unix.MS_REC, ""); err != nil {
		return nil, must(err, "bind the volume's cipher directory")
	}
	bin, err := os.Open(v.Bin)
	if err != nil {
		return nil, must(err, "open gocryptfs")
	}
	defer bin.Close()
	var dev *os.File
	if !v.Init {
		// The FUSE mount is OURS: made here, on a /dev/fuse we opened,
		// without allow_other (the header says why). gocryptfs only
		// serves it.
		if dev, err = os.OpenFile("/dev/fuse", os.O_RDWR, 0); err != nil {
			return nil, must(err, "open /dev/fuse")
		}
		defer dev.Close() // gocryptfs holds its own: its death then aborts the connection
		data := fmt.Sprintf("fd=%d,rootmode=40000,user_id=0,group_id=0,default_permissions", dev.Fd())
		if err := unix.Mount("gocryptfs", in(holdVolumeDir), "fuse.gocryptfs", unix.MS_NOSUID|unix.MS_NODEV|unix.MS_NOATIME, data); err != nil {
			return nil, must(err, "mount fuse")
		}
	}
	// leave the host's tree: the hold — and gocryptfs, started from here —
	// keep a root that holds /proc, the ciphertext, the volume and its
	// overlays, and nothing else
	if err := unix.Mount("", root, "", unix.MS_REMOUNT|unix.MS_RDONLY|tflags, ""); err != nil {
		return nil, must(err, "remount the hold's root read-only")
	}
	if err := unix.PivotRoot(root, in("old")); err != nil {
		return nil, must(err, "pivot_root")
	}
	if err := unix.Chdir("/"); err != nil {
		return nil, must(err, "chdir /")
	}
	if err := unix.Unmount("/old", unix.MNT_DETACH); err != nil {
		return nil, must(err, "detach the host's tree")
	}
	if v.Init {
		return nil, holdInitVolume(bin, key)
	}
	gc, err := holdGocryptfs(s, bin, dev, key)
	if err != nil {
		return nil, err
	}
	vfd, err := unix.Open(holdVolumeDir, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, must(err, "open the volume")
	}
	st := &holdState{main: -1, server: gc, vol: vfd, overlays: map[string]*heldOverlay{}}
	for _, o := range s.Hold.Overlays {
		if err := st.mountOverlay(o); err != nil {
			return nil, err
		}
	}
	return st, nil
}

// gocryptfsCmd is gocryptfs started from the hold's root: the binary is an
// open file (the host's tree is gone), run through /proc/self/fd; files
// become fds 3, 4, … in it. Its environment is empty — xbind's own may
// hold the vault's passphrase (auto-unseal).
func gocryptfsCmd(bin *os.File, files []*os.File, args ...string) *exec.Cmd {
	gc := exec.Command("/proc/self/fd/3", args...)
	gc.Args[0] = "gocryptfs"
	gc.ExtraFiles = append([]*os.File{bin}, files...)
	gc.Env = []string{"PATH=/"}
	gc.Dir = "/"
	gc.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return gc
}

// holdInitVolume creates the volume: gocryptfs -init on the cipher
// directory, the password read from key.
func holdInitVolume(bin, key *os.File) error {
	gc := gocryptfsCmd(bin, []*os.File{key},
		"-init", "-q", "-xbin-fuse-fd", "-scryptn", volumeScryptN, "-passfile", "/proc/self/fd/4", holdCipherDir)
	out, err := gc.CombinedOutput()
	if err != nil {
		return fmt.Errorf("gocryptfs -init: %v: %s", err, tailOf(out))
	}
	return nil
}

// tailOf is the end of a helper's output, for an error.
func tailOf(b []byte) string {
	if len(b) > fuseOutputMax {
		b = b[len(b)-fuseOutputMax:]
	}
	if s := strings.TrimSpace(string(b)); s != "" {
		return s
	}
	return "(no output)"
}

// outputTail keeps the last bytes a helper wrote, whatever it goes on to
// write: gocryptfs logs for as long as it runs (a damaged block, an opcode
// it does not implement), and that must not pile up in the hold.
type outputTail struct {
	mu sync.Mutex
	b  []byte
}

func (o *outputTail) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.b = append(o.b, p...)
	if len(o.b) > fuseOutputMax {
		o.b = append(o.b[:0], o.b[len(o.b)-fuseOutputMax:]...)
	}
	return len(p), nil
}

func (o *outputTail) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return tailOf(o.b)
}

// holdGocryptfs starts gocryptfs on the FUSE mount the init made, in the
// foreground: our child, so its exit is ours to see. It returns once the
// volume answers. The password is on key, which gocryptfs opens by fd
// (-passfile): it is never in an argument, the environment, or a file.
//
// -xbin-fuse-fd is passed always: a gocryptfs without the mode exits on
// the unknown flag instead of mounting a filesystem of its own
// (hack/gocryptfs-patches/0002). -allow_other mounts nothing here; with an
// inherited fd it only makes gocryptfs create files as the calling uid, so
// a session's other uids own what they write. It is left out where the
// hold maps a single uid: there is no other uid to preserve, and
// gocryptfs's setgroups before every create is denied there.
func holdGocryptfs(s *Spec, bin, dev, key *os.File) (*exec.Cmd, error) {
	args := []string{"-fg", "-q", "-nosyslog", "-xbin-fuse-fd"}
	if holdManyUIDs() {
		args = append(args, "-allow_other")
	}
	args = append(args, "-passfile", "/proc/self/fd/5", holdCipherDir, "/dev/fd/4")
	gc := gocryptfsCmd(bin, []*os.File{dev, key}, args...)
	out := &outputTail{}
	gc.Stdout, gc.Stderr = out, out // (a pipe each, drained by os/exec for as long as it runs)
	if err := gc.Start(); err != nil {
		return nil, must(err, "start gocryptfs")
	}
	dev.Close()
	key.Close()
	pid := gc.Process.Pid
	// statfs is answered by gocryptfs: it waits until it serves, and fails
	// once it is dead (the connection is aborted) or killed below
	late := make(chan struct{})
	watchdog := time.AfterFunc(fuseMountWait, func() { close(late); _ = gc.Process.Kill() })
	defer watchdog.Stop()
	var st unix.Statfs_t
	err := unix.Statfs(holdVolumeDir, &st)
	for errors.Is(err, unix.EINTR) {
		err = unix.Statfs(holdVolumeDir, &st)
	}
	if err == nil && st.Type == fuseMagic && !childExited(pid) {
		dbg(s.Debug, "hold: gocryptfs pid %d serves the volume (args %v)", pid, args)
		return gc, nil
	}
	_ = gc.Process.Kill()
	_ = gc.Wait()
	select {
	case <-late:
		return nil, fmt.Errorf("gocryptfs: no answer after %s: %s", fuseMountWait, out)
	default:
	}
	return nil, fmt.Errorf("gocryptfs: it exited before serving the volume: %s", out)
}

// holdManyUIDs reports whether this user namespace maps more than one uid
// (the sub-uid range mode): only then is there another owner to preserve.
func holdManyUIDs() bool {
	b, err := os.ReadFile("/proc/self/uid_map")
	if err != nil {
		return false
	}
	var total int64
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if f := strings.Fields(line); len(f) == 3 {
			n, _ := strconv.ParseInt(f[2], 10, 64)
			total += n
		}
	}
	return total > 1
}

// holdDir opens the directory rel inside the volume (vfd) without
// following a symlink anywhere on the way, making it — and its parents,
// mode 0700 — with mode where it is missing and create says so. What a
// session writes is inside an overlay's upper; the path to an upper is
// the hold's own, and a link found on it is refused, never followed.
func holdDir(vfd int, rel string, mode uint32, create bool) (int, error) {
	if !holdPath(rel) {
		return -1, fmt.Errorf("%q is not a plain path inside the volume", rel)
	}
	dir, err := unix.Dup(vfd)
	if err != nil {
		return -1, err
	}
	unix.CloseOnExec(dir)
	segs := strings.Split(rel, "/")
	for i, c := range segs {
		if create {
			m := uint32(0o700)
			if i == len(segs)-1 {
				m = mode
			}
			if err := unix.Mkdirat(dir, c, m); err != nil && !errors.Is(err, unix.EEXIST) {
				unix.Close(dir)
				return -1, must(err, "mkdir "+strings.Join(segs[:i+1], "/")+" in the volume")
			}
		}
		next, err := openNoFollow(dir, c, unix.O_PATH|unix.O_DIRECTORY)
		unix.Close(dir)
		switch {
		case errors.Is(err, unix.ELOOP), errors.Is(err, unix.EXDEV), errors.Is(err, unix.ENOTDIR):
			return -1, fmt.Errorf("%s in the volume is not a directory of its own (a link, or a file)", strings.Join(segs[:i+1], "/"))
		case err != nil:
			return -1, must(err, strings.Join(segs[:i+1], "/")+" in the volume")
		}
		dir = next
	}
	return dir, nil
}

// mountOverlay mounts one named overlay of the stack: the kernel's, user
// xattrs, upper and work inside the volume, the lower an empty directory
// or a read-only bind of a directory inside the volume. Its directories
// are named to the kernel through the fds this opened, never by a path
// resolved again.
func (st *holdState) mountOverlay(o HoldOverlay) (err error) {
	if err := o.Check(); err != nil {
		return err
	}
	if st.overlays[o.Name] != nil {
		return fmt.Errorf("overlay %s is already mounted", o.Name)
	}
	// two overlays over one upper are unsafe (the header): never mounted
	for _, h := range st.overlays {
		for _, a := range []string{o.Upper, o.Work} {
			for _, b := range []string{h.spec.Upper, h.spec.Work} {
				if within(a, b) || within(b, a) {
					return fmt.Errorf("overlay %s would share a directory with overlay %s", o.Name, h.spec.Name)
				}
			}
		}
	}
	mode := o.Mode
	if mode == 0 {
		mode = 0o700
	}
	// the lower first: it must be there, and an overlay that cannot be
	// mounted for the lack of it makes nothing in the volume
	lfd := -1
	if o.Lower != "" {
		if lfd, err = holdDir(st.vol, o.Lower, 0, false); err != nil {
			return err
		}
		defer unix.Close(lfd)
	}
	upper, err := holdDir(st.vol, o.Upper, mode, true)
	if err != nil {
		return err
	}
	defer unix.Close(upper)
	work, err := holdDir(st.vol, o.Work, 0o700, true)
	if err != nil {
		return err
	}
	defer unix.Close(work)
	mp, lmp := filepath.Join(holdMountsDir, o.Name), filepath.Join(holdLowersDir, o.Name)
	lower := holdEmptyDir
	if o.Lower != "" {
		if err := os.Mkdir(lmp, 0o700); err != nil {
			return must(err, "mkdir "+lmp)
		}
		// the lower read-only here, whatever the overlay does with it
		if err := unix.Mount(fdPath(lfd), lmp, "", unix.MS_BIND, ""); err != nil {
			_ = os.Remove(lmp)
			return must(err, "bind overlay "+o.Name+"'s lower")
		}
		defer func() {
			if err != nil {
				_ = unix.Unmount(lmp, unix.MNT_DETACH)
				_ = os.Remove(lmp)
			}
		}()
		if err := remountRO(lmp); err != nil {
			return must(err, "remount overlay "+o.Name+"'s lower read-only")
		}
		lower = lmp
	}
	if err := os.Mkdir(mp, 0o700); err != nil {
		return must(err, "mkdir "+mp)
	}
	opt := fmt.Sprintf("lowerdir=%s,upperdir=%s,workdir=%s", lower, fdPath(upper), fdPath(work))
	if err := holdKernel(mp, opt); err != nil {
		_ = os.Remove(mp)
		return fmt.Errorf("overlay %s: %w", o.Name, err)
	}
	fd, err := unix.Open(mp, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		_ = unix.Unmount(mp, unix.MNT_DETACH)
		_ = os.Remove(mp)
		return must(err, "open overlay "+o.Name)
	}
	st.overlays[o.Name] = &heldOverlay{spec: o, fd: fd}
	return nil
}

// dropOverlay unmounts a named overlay in the hold. What it wrote stays in
// the volume.
func (st *holdState) dropOverlay(name string) error {
	o := st.overlays[name]
	if o == nil {
		return fmt.Errorf("this hold has no overlay %q", name)
	}
	delete(st.overlays, name)
	unix.Close(o.fd)
	mp, lmp := filepath.Join(holdMountsDir, name), filepath.Join(holdLowersDir, name)
	// detached: a sandbox's clone is a mount of its own and stays; ours goes
	// now, or once nothing of ours is in it
	if err := unix.Unmount(mp, unix.MNT_DETACH); err != nil {
		return must(err, "unmount overlay "+name)
	}
	_ = os.Remove(mp)
	if o.spec.Lower != "" {
		_ = unix.Unmount(lmp, unix.MNT_DETACH)
		_ = os.Remove(lmp)
	}
	return nil
}
