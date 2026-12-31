//go:build linux

package sandbox

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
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
// The socket's protocol — ids, what ends a hold, how a clone is checked —
// is holdwire_linux.go.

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

	// server is a pidfd of the hold's FUSE server (gocryptfs,
	// fuse-overlayfs), which its init sent with its first message; -1:
	// none (a kernel overlay over directories). kill uses it.
	killMu sync.Mutex
	server int

	mu        sync.Mutex          // one request at a time; guards seq, abandoned, roots and broken
	seq       uint64              // the last request's id
	abandoned map[uint64]struct{} // requests given up, whose answers are still to come
	roots     map[string]rootID   // what the hold has mounted, each root as its init named it
	broken    error               // why the hold was ended by a failed request
	done      chan struct{}
	end       sync.Once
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
	spec := &Spec{Hold: &hs, HostUID: o.HostUID, HostGID: o.HostGID, Lock: o.Lock, Stall: testHoldStall}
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
	hd := &Hold{spec: hs, cmd: cmd, h: h, sock: h.hold, out: &holdOutput{}, done: make(chan struct{}), server: -1}
	h.hold = nil // the Hold's from here on
	cmd.Stderr = hd.out
	if err := cmd.Start(); err != nil {
		h.Cleanup()
		hd.sock.Close()
		return nil, err
	}
	trail := &holdTrail{start: time.Now()}
	fail := func(err error) (*Hold, error) {
		t0 := time.Now()
		endErr := hd.End() // ended and reaped: nothing reads the spec any more
		if took := time.Since(t0); took >= time.Second {
			// End waits up to 2×endWait for a killed hold that is slow to go:
			// said, so a start's whole time can be read
			err = fmt.Errorf("%w; it was ended in %s", err, secs(took))
		}
		h.Cleanup()
		if out := hd.out.String(); out != "" {
			err = fmt.Errorf("%w (%s)", err, out)
		}
		if endErr != nil {
			// it did not start AND could not be ended: said as what it is
			slog.Error("a hold that did not start could not be ended", "err", endErr)
			return nil, &HoldStillRunning{Err: fmt.Errorf("%w; and %v", err, endErr), Done: hd.done}
		}
		return nil, err
	}
	// The hold is waited for only once its user namespace is mapped: its
	// pid, which the maps are written by, names it until it is reaped
	// (mapThenWait). The waiter only waits: the launch's Handle is this
	// goroutine's alone (a hold that dies at once — fuse-overlayfs missing —
	// would otherwise have its Cleanup race Started below).
	hd.done, err = mapThenWait(cmd, h.SetupUserns)
	trail.ns = time.Since(trail.start)
	if err != nil {
		return fail(fmt.Errorf("userns: %w", err))
	}
	// the socket's other end is the hold's alone (its death is our EOF),
	// and so are the lock and the volume's key from here on
	h.Started()
	// (the first message of a hold with a FUSE server carries a pidfd of
	// that server: kill)
	// (before it, the steps of its start: kept, said if it does not answer)
	deadline := time.Now().Add(holdWait)
	var (
		msg string
		fd  int
	)
	for {
		msg, fd, err = hd.recv(deadline)
		step, isStep := holdStepOf(msg)
		if err != nil || !isStep {
			break
		}
		if fd >= 0 {
			unix.Close(fd) // (a step carries none)
		}
		trail.note(step)
		if testHoldStall != "" && step == testHoldStall {
			deadline = time.Now().Add(testHoldStallWait) // (tests: held there, it will not answer)
		}
	}
	hd.killMu.Lock()
	hd.server = fd
	hd.killMu.Unlock()
	if err != nil {
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return fail(fmt.Errorf("the overlay's hold did not start: %s: %w", trail.words(len(hs.Overlays), hs.Volume != nil), err))
		}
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
	// the run is over once it has answered; this reaps it — and says so
	// when it cannot: the run was given the volume's key (HoldStillRunning)
	if err := hd.End(); err != nil {
		return &HoldStillRunning{Err: err, Done: hd.done}
	}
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
// A clone that is not answered in time is given up and the hold goes on
// (ErrHoldSlow); a request that fails in any other way ends the hold (the
// socket's comment): the error says which, and after the second Done
// closes and no later request is answered.
func (hd *Hold) Mount() (*os.File, error) {
	if hd.spec.Volume != nil {
		return nil, errors.New("this hold is a stack: its overlays are cloned by name")
	}
	return hd.clone("m", rootMain, "overlay-clone")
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
	return hd.clone("m "+name, rootOverlay(name), "overlay-clone")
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
	return hd.clone("raw", rootVolume, "volume-clone")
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
	rest, _, err := hd.request("o "+string(b), false, holdChanges)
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
	if _, _, err := hd.request("x "+name, false, holdChanges); err != nil {
		return err
	}
	delete(hd.roots, rootOverlay(name))
	return nil
}

// Pid is the hold's process, as the host numbers it.
func (hd *Hold) Pid() int { return hd.cmd.Process.Pid }

// endWait is how long End waits for a killed hold to be gone, twice (a
// var: tests shorten it).
var endWait = 15 * time.Second

// killHold kills a hold's init (a var: a test stands in for a hold that
// will not die).
var killHold = func(p *os.Process) { _ = p.Kill() }

// finishWait is how long End waits for a stack's gocryptfs to end by itself (a
// var: tests change it).
var finishWait = 2 * time.Second

// finish asks a stack's gocryptfs to do what follows an unmount, which a home
// never has: to sync what SQLite's files still need, take its undo log away
// and exit; the hold ends with it. The next mount makes the same of what a
// kill leaves, but the gocryptfs of an older release would not.
func (hd *Hold) finish() {
	if hd.spec.Volume == nil || !hd.spec.Volume.Finishes {
		return
	}
	hd.killMu.Lock()
	asked := hd.server >= 0 && unix.PidfdSendSignal(hd.server, unix.SIGUSR2, nil, 0) == nil
	hd.killMu.Unlock()
	if !asked {
		return
	}
	select {
	case <-hd.done:
	case <-time.After(finishWait):
		slog.Warn("the gocryptfs of a home doesn't end by itself, and is killed: the next mount puts right what it was writing", "after", finishWait)
	}
}

// kill kills the hold: its init — pid 1 of its namespaces, with which the
// kernel kills every other process there — AND its FUSE server itself.
// The second is for the one case the first cannot reach: an init that is
// waiting for an answer its server has already taken and not given (a
// stack's init works in the volume for "o" and "x") is not woken by any
// signal, SIGKILL included, and the kernel kills the namespace's other
// processes only once its init is gone — so a server that had stopped
// answering kept its init, itself and the volume's key alive against
// every kill. Killing the server aborts its connection, the init's wait
// ends, and it dies. The server is named by a pidfd its init opened
// (never by a pid number, which could be somebody else's by then).
func (hd *Hold) kill() {
	if hd.cmd.Process != nil {
		killHold(hd.cmd.Process)
	}
	hd.killMu.Lock()
	if hd.server >= 0 {
		_ = unix.PidfdSendSignal(hd.server, unix.SIGKILL, nil, 0)
	}
	hd.killMu.Unlock()
}

// closeServer lets go of the server's pidfd, once the hold is gone.
func (hd *Hold) closeServer() {
	hd.killMu.Lock()
	if hd.server >= 0 {
		unix.Close(hd.server)
		hd.server = -1
	}
	hd.killMu.Unlock()
}

// End ends the hold — a stack's gocryptfs is first asked to finish by itself,
// for finishWait — and returns once it is REAPED: its init is pid 1 of
// its pid namespace, so the kernel kills every process in that namespace
// with it — fuse-overlayfs, a stack's gocryptfs and the key it holds —
// and the init is not reaped before they are gone. The clones sandboxes
// still hold stay mounted there and stop answering (FUSE), so the caller
// ends those sandboxes first.
//
// It answers an ERROR when the hold is still there after endWait, the
// kill sent again, and endWait once more: a process stuck where no signal
// reaches it (in the kernel, on a disk that does not answer). The kill is
// of the init and of its FUSE server (kill); there is nothing stronger to
// send, and what End must not do is say "gone" — whoever asked for a key
// to be out of memory is told that it may not be. Safe to call again: a later call
// answers nil once the hold has gone after all.
func (hd *Hold) End() error {
	hd.end.Do(func() {
		hd.finish()
		for try := 0; try < 2; try++ {
			hd.kill()
			select {
			case <-hd.done:
				hd.sock.Close()
				return
			case <-time.After(endWait):
			}
		}
		hd.sock.Close() // (its init reads the end of the socket as "nothing to hold for", too)
	})
	select {
	case <-hd.done:
		hd.closeServer()
		return nil
	default:
		return fmt.Errorf("the hold's process %d did not end within %s of being killed: it, or a process it started, may still be running", hd.cmd.Process.Pid, 2*endWait)
	}
}

// Close is End for a caller with nobody to tell: the error is logged.
func (hd *Hold) Close() {
	if err := hd.End(); err != nil {
		slog.Error("a hold could not be ended", "err", err)
	}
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
	// A hold is ended by xbind — SIGKILL (End), or its end of the socket
	// closing — and by nothing else. A service manager's stop signal (systemd
	// sends SIGTERM to every process of the unit, KillMode=control-group)
	// must not take a home down under the sessions on it while xbind is
	// still ending them, in order (boot: the terminals first). As pid 1 of its
	// namespace the init is sent a signal from outside only where it has a
	// handler, and Go installs one for each of these that exits; ignored,
	// they are dropped — and stay ignored in what it starts
	// (fuse-overlayfs; gocryptfs ignores them itself under -xbin-fuse-fd).
	signal.Ignore(syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	say := func(msg string) { _ = unix.Sendmsg(s.HoldFD, []byte(msg), nil, nil, 0) }
	holdStep(s, holdStepStarted)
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
	// With its first message the init hands xbind a pidfd of its FUSE
	// server, so that xbind can kill the server itself (Hold.kill: an init
	// waiting on a server that does not answer cannot be killed).
	var rights []byte
	if st.server != nil {
		if pfd, err := unix.PidfdOpen(st.server.Process.Pid, 0); err == nil {
			rights = unix.UnixRights(pfd)
			defer unix.Close(pfd)
		}
	}
	_ = unix.Sendmsg(s.HoldFD, []byte("0 ok "+roots), rights, nil, 0)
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
		say(holdStepPrefix + holdStepTook + " " + id) // a request not answered then says whether it was taken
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
	if errors.Is(err, unix.EBUSY) {
		// not the kernel's age: an earlier mount of this upper is still
		// alive — a process holds a file of it open (an fd handed out of a
		// session) — and two overlays over one upper are never mounted
		return fmt.Errorf("mount the overlay: %s (%w)", HoldUpperInUse, err)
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
