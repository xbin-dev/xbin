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

// holdWait bounds a hold's start and each request to it (a var: tests
// shorten it).
var holdWait = 30 * time.Second

// holdMsgMax bounds one message on a hold's socket.
const holdMsgMax = 4 << 10

// Hold is a running hold: xbind's side.
type Hold struct {
	spec HoldSpec
	cmd  *exec.Cmd
	h    *Handle
	sock *os.File
	out  *holdOutput

	mu     sync.Mutex        // one request at a time; guards seq, roots and broken
	seq    uint64            // the last request's id
	roots  map[string]rootID // what the hold has mounted, each root as its init named it
	broken error             // why the hold was ended by a failed request
	done   chan struct{}
	end    sync.Once
}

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
	if hd.roots, ok = parseRoots(rest); !ok {
		return fail(fmt.Errorf("the overlay's hold did not start: it named its mounts %q", rest))
	}
	// every mount the spec asks for is named: none is ever cloned unchecked
	var want []string
	switch {
	case hs.Volume == nil:
		want = []string{rootMain}
	case !hs.Volume.Init:
		want = []string{rootVolume}
		for _, o := range hs.Overlays {
			want = append(want, rootOverlay(o.Name))
		}
	}
	for _, what := range want {
		if _, ok := hd.roots[what]; !ok {
			return fail(fmt.Errorf("the overlay's hold did not start: it did not name its mount %q (%q)", what, rest))
		}
	}
	return hd, nil
}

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
//
// A request that fails in any way ends the hold (the socket's comment):
// the error says so, Done closes, and no later request is answered.
func (hd *Hold) Mount() (*os.File, error) {
	if hd.spec.Volume != nil {
		return nil, errors.New("this hold is a stack: its overlays are cloned by name")
	}
	magic := int64(overlayMagic)
	if hd.spec.Fuse != "" {
		magic = fuseMagic // fuse-overlayfs serves it
	}
	return hd.clone("m", rootMain, magic, "overlay-clone")
}

// errNoStack: a request only a stack answers was made of a hold of one
// overlay; it is never sent one.
var errNoStack = errors.New("this hold has no volume: it holds one overlay")

// MountOf is one detached clone of a stack's overlay name.
func (hd *Hold) MountOf(name string) (*os.File, error) {
	if hd.spec.Volume == nil {
		return nil, errNoStack
	}
	if !HoldName(name) {
		return nil, fmt.Errorf("the overlay's name %q is not a plain name", name)
	}
	return hd.clone("m "+name, rootOverlay(name), overlayMagic, "overlay-clone")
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
	return hd.clone("raw", rootVolume, fuseMagic, "volume-clone")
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
	hd.mu.Lock()
	defer hd.mu.Unlock()
	rest, _, err := hd.request("o "+string(b), false)
	if err != nil {
		return err
	}
	root, ok := parseRootID(rest)
	if !ok {
		return hd.fail(fmt.Errorf("the overlay's hold named its new overlay %s %q", o.Name, rest))
	}
	hd.roots[rootOverlay(o.Name)] = root
	return nil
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
	hd.mu.Lock()
	defer hd.mu.Unlock()
	if _, _, err := hd.request("x "+name, false); err != nil {
		return err
	}
	delete(hd.roots, rootOverlay(name))
	return nil
}

// Pid is the hold's process, as the host numbers it.
func (hd *Hold) Pid() int { return hd.cmd.Process.Pid }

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

// roots is the first message's list of what the hold has mounted.
func (st *holdState) roots() (string, error) {
	var out []string
	add := func(what string, fd int) error {
		r, err := rootOf(fd)
		if err != nil {
			return must(err, "stat "+what)
		}
		out = append(out, what+"="+r.String())
		return nil
	}
	if st.vol < 0 {
		if err := add(rootMain, st.main); err != nil {
			return "", err
		}
		return out[0], nil
	}
	if err := add(rootVolume, st.vol); err != nil {
		return "", err
	}
	for name, o := range st.overlays {
		if err := add(rootOverlay(name), o.fd); err != nil {
			return "", err
		}
	}
	return strings.Join(out, " "), nil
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
		say("0 err " + err.Error())
		return err
	}
	_ = unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0)
	if st == nil { // the run that creates a volume: done, nothing to hold
		say("0 ok")
		os.Exit(0)
	}
	roots, err := st.roots()
	if err != nil {
		say("0 err " + err.Error())
		return err
	}
	if st.server != nil {
		// the FUSE server gone is the mount gone: the hold ends with it, and
		// xbind ends the sandboxes that hold a clone
		go func() {
			_ = st.server.Wait()
			os.Exit(3)
		}()
	}
	say("0 ok " + roots)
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
		// "<id> <verb> [<argument>]": the id goes back with the answer,
		// whatever it is
		id, req, _ := strings.Cut(string(buf[:n]), " ")
		if _, err := strconv.ParseUint(id, 10, 64); err != nil {
			os.Exit(4) // not xbind's protocol: nothing to pair an answer with
		}
		mfd, rest, err := st.serve(req, s.Debug)
		switch {
		case err != nil:
			say(id + " err " + err.Error())
		case mfd < 0:
			say(strings.TrimSpace(id + " ok " + rest))
		default:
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
}

// serve does one request ("<verb> [<argument>]") and answers the mount to
// clone for it (-1: the request is answered without one, with rest).
func (st *holdState) serve(req string, debug bool) (mfd int, rest string, err error) {
	verb, arg, _ := strings.Cut(req, " ")
	if st.vol < 0 {
		// a hold of one overlay (D245): "m", and nothing else
		if verb != "m" || arg != "" {
			return -1, "", errors.New("unknown request")
		}
		if !st.fuse {
			holdRefresh(st.main, debug) // a new session sees the lower layer as it is now
		}
		return st.main, "", nil
	}
	switch verb {
	case "m":
		o := st.overlays[arg]
		if o == nil {
			return -1, "", fmt.Errorf("this hold has no overlay %q", arg)
		}
		if o.spec.Lower != "" {
			// its lower is a directory other overlays write (holdRefresh)
			holdRefresh(o.fd, debug)
		}
		return o.fd, "", nil
	case "raw":
		if arg != "" {
			return -1, "", errors.New("unknown request")
		}
		return st.vol, "", nil
	case "o":
		var o HoldOverlay
		if err := json.Unmarshal([]byte(arg), &o); err != nil {
			return -1, "", fmt.Errorf("the overlay to add is unreadable: %w", err)
		}
		if err := st.mountOverlay(o); err != nil {
			return -1, "", err
		}
		root, err := rootOf(st.overlays[o.Name].fd)
		if err != nil {
			_ = st.dropOverlay(o.Name)
			return -1, "", must(err, "stat overlay "+o.Name)
		}
		return -1, root.String(), nil
	case "x":
		return -1, "", st.dropOverlay(arg)
	}
	return -1, "", errors.New("unknown request")
}

// holdMount builds the hold's world and returns an O_PATH fd on the
// overlay's mount, and fuse-overlayfs when it serves it:
//
//	<base>/bxhold.<random>/    a private tmpfs (privateBase)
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
