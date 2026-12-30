package sandbox

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/net/bpf"
	"golang.org/x/sys/unix"
)

// surfaceData is a seccomp_data record of a call with its arguments
// (seccompData says why it is written big-endian).
func surfaceData(nr int, arch uint32, args ...uint64) []byte {
	b := seccompData(nr, arch, 0)
	for i, a := range args {
		binary.BigEndian.PutUint32(b[scOffArg0+8*i:], uint32(a))
		binary.BigEndian.PutUint32(b[scOffArg0+8*i+4:], uint32(a>>32))
	}
	return b
}

// What xbind is asked about, and nothing else: every other call has the
// answer it has under the plain filter.
func TestSurfaceProgram(t *testing.T) {
	arch, ok := nativeAuditArch()
	if !ok {
		t.Skipf("no audit arch for GOARCH=%s", runtime.GOARCH)
	}
	vm := func(p []bpf.Instruction) func(data []byte) uint32 {
		t.Helper()
		m, err := bpf.NewVM(p)
		if err != nil {
			t.Fatal(err)
		}
		return func(data []byte) uint32 {
			v, err := m.Run(data)
			if err != nil {
				t.Fatal(err)
			}
			return uint32(v)
		}
	}
	plain := vm(backendProgram(arch, backendDeny()))
	asking, node := vm(backendProgram(arch, backendDeny(), surfaceAsks(false)...)), vm(backendProgram(arch, backendDeny(), surfaceAsks(true)...))
	const ask, allow = uint32(unix.SECCOMP_RET_USER_NOTIF), uint32(unix.SECCOMP_RET_ALLOW)
	const newListener = unix.SECCOMP_FILTER_FLAG_NEW_LISTENER
	for _, c := range []struct {
		what       string
		nr         int
		args       []uint64
		want, node uint32
	}{
		{"a ring", unix.SYS_IO_URING_SETUP, []uint64{8, 1 << 40}, ask, ask},
		{"libuv's ring for epoll", unix.SYS_IO_URING_SETUP, []uint64{256, 1 << 40}, ask, allow},
		{"libuv's ring for files", unix.SYS_IO_URING_SETUP, []uint64{64, 1 << 40}, ask, allow},
		{"a ring in use", unix.SYS_IO_URING_ENTER, []uint64{5, 1, 1}, allow, allow},
		{"the kernel's ciphers", unix.SYS_SOCKET, []uint64{unix.AF_ALG, unix.SOCK_SEQPACKET}, retErrno(unix.EAFNOSUPPORT), retErrno(unix.EAFNOSUPPORT)},
		{"a TCP socket", unix.SYS_SOCKET, []uint64{unix.AF_INET, unix.SOCK_STREAM}, allow, allow},
		{"a unix socket", unix.SYS_SOCKET, []uint64{unix.AF_UNIX, unix.SOCK_STREAM}, allow, allow},
		{"a child in a user namespace", unix.SYS_CLONE, []uint64{unix.CLONE_NEWUSER | unix.CLONE_NEWPID | 17}, ask, ask},
		{"a fork", unix.SYS_CLONE, []uint64{17}, allow, allow},
		{"a thread", unix.SYS_CLONE, []uint64{unix.CLONE_VM | unix.CLONE_FS | unix.CLONE_FILES | unix.CLONE_SIGHAND | unix.CLONE_THREAD}, allow, allow},
		{"clone3, whose flags a filter can't see", unix.SYS_CLONE3, []uint64{1 << 40, 88}, allow, allow},
		{"unshare -U", unix.SYS_UNSHARE, []uint64{unix.CLONE_NEWUSER | unix.CLONE_NEWNET}, ask, ask},
		{"unshare -n", unix.SYS_UNSHARE, []uint64{unix.CLONE_NEWNET}, allow, allow},
		{"a listener of its own", unix.SYS_SECCOMP, []uint64{unix.SECCOMP_SET_MODE_FILTER, newListener, 0x7000}, ask, ask},
		{"... its filter at a round address", unix.SYS_SECCOMP, []uint64{unix.SECCOMP_SET_MODE_FILTER, newListener, 1 << 40}, ask, ask},
		{"... the look libseccomp takes first", unix.SYS_SECCOMP, []uint64{unix.SECCOMP_SET_MODE_FILTER, newListener, 0}, allow, allow},
		{"a filter for all threads", unix.SYS_SECCOMP, []uint64{unix.SECCOMP_SET_MODE_FILTER, unix.SECCOMP_FILTER_FLAG_TSYNC, 0x7000}, allow, allow},
		{"what the kernel knows", unix.SYS_SECCOMP, []uint64{unix.SECCOMP_GET_ACTION_AVAIL, newListener, 0x7000}, allow, allow},
	} {
		if got := asking(surfaceData(c.nr, arch, c.args...)); got != c.want {
			t.Errorf("%s: answered %#x, want %#x", c.what, got, c.want)
		}
		if got := node(surfaceData(c.nr, arch, c.args...)); got != c.node {
			t.Errorf("%s, for a tile with libuv's event loop: answered %#x, want %#x", c.what, got, c.node)
		}
	}
	words := []uint64{0, 1, 8, 256, unix.AF_ALG, unix.CLONE_NEWUSER, 1 << 40, ^uint64(0)}
	for nr := 0; nr < 1024; nr++ {
		for _, a := range words {
			for _, b := range words {
				d := surfaceData(nr, arch, a, b, a)
				if got, want := asking(d), plain(d); got != want && got != ask {
					t.Fatalf("call %d(%#x, %#x): answered %#x, the plain filter says %#x", nr, a, b, got, want)
				} else if got == ask && want != allow {
					t.Fatalf("call %d(%#x, %#x): xbind would let go on what the plain filter refuses (%#x)", nr, a, b, want)
				}
			}
		}
	}
	for what, d := range map[string][]byte{
		"another architecture's call": surfaceData(unix.SYS_IO_URING_SETUP, arch^0xff, 8),
		"a call through the x32 ABI":  surfaceData(unix.SYS_IO_URING_SETUP|x32SyscallBit, arch, 8),
	} {
		if got, want := asking(d), plain(d); got != want {
			t.Errorf("%s: answered %#x, the plain filter says %#x", what, got, want)
		}
	}
}

// Only a plain backend asks: whoever has more (a network provider, a container
// host), xbind's own tools and every terminal run as they did.
func TestSurfaceIsAPlainBackends(t *testing.T) {
	if err := SurfaceWatchable(); err != nil {
		t.Skipf("xbind can't be asked here: %v", err)
	}
	for what, c := range map[string]struct {
		spec Spec
		want bool
	}{
		"a backend":              {Spec{Unprivileged: true}, true},
		"a network provider":     {Spec{Unprivileged: true, NetAdmin: true}, false},
		"a container host":       {Spec{Unprivileged: true, Containers: true}, false},
		"xbind's own file tools": {Spec{Unprivileged: true, FileCaps: true}, false},
		"a terminal":             {Spec{MountGuard: true}, false},
		"a restricted terminal":  {Spec{MountGuard: true, Restricted: true}, false},
	} {
		s := c.spec
		s.Lower, s.Entry = []string{t.TempDir()}, "/x"
		s.Surface = &Surface{Told: func(SurfaceUse) bool { return true }}
		_, h, err := Launch(&s)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if got := h.surface != nil && s.SurfaceFD > 0; got != c.want {
			t.Errorf("%s: asks xbind: %v, want %v", what, got, c.want)
		}
		h.Cleanup()
	}
	// nor does one whose kernel can't: the question would have no answer
	defer func(f func() error) { surfaceWatchable = f }(surfaceWatchable)
	surfaceWatchable = func() error { return errors.New("not here") }
	s := Spec{Unprivileged: true, Lower: []string{t.TempDir()}, Entry: "/x", Surface: &Surface{Told: func(SurfaceUse) bool { return true }}}
	_, h, err := Launch(&s)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Cleanup()
	if h.surface != nil || s.SurfaceFD != 0 {
		t.Error("a backend asks xbind where the kernel can't let a call go on")
	}
}

// surfaceChild is a process under the backends' filter, put on it as the
// sandbox's init does it, that makes the calls it is given one after another.
// The one most tests use is "unshare": of a process with threads the kernel
// refuses it (EINVAL), whatever else is allowed here.
type surfaceChild struct {
	t    *testing.T
	cmd  *exec.Cmd
	sock *os.File // where its listener comes
	end  *os.File // its end of that
	out  *bufio.Scanner
	in   *os.File // a byte lets it make its next call ("step")
}

// startSurfaceChild runs ops in a child. env may ask for: PLAIN=1, no filter
// at all; OUTER=1, somebody else's listener above; LOOP=1, Surface.EventLoop;
// FULL=1, few descriptors may be on their way; STEP=1, a call only when told
// (step).
func startSurfaceChild(t *testing.T, ops string, env ...string) *surfaceChild {
	t.Helper()
	parent, child, err := socketpair()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestSurfaceChild$")
	cmd.Env = append(append(os.Environ(), "XBIN_SURFACE_OPS="+ops), env...)
	cmd.ExtraFiles = []*os.File{child}
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdin = r
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	r.Close()
	c := &surfaceChild{t: t, cmd: cmd, sock: parent, end: child, out: bufio.NewScanner(out), in: w}
	// a call that is never answered holds the child: it ends then, and line
	// says so
	held := time.AfterFunc(2*time.Minute, func() { _ = cmd.Process.Kill() })
	t.Cleanup(func() {
		held.Stop()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		w.Close()
		parent.Close()
		child.Close()
	})
	if slices.Contains(env, "PLAIN=1") {
		return c
	}
	if s := c.line(); s != "on" { // "on" is said by the program, behind the init's exec
		if strings.HasPrefix(s, "can't") {
			t.Skipf("this environment lets no process filter its calls: %s", s)
		}
		t.Fatalf("the child: %q", s)
	}
	return c
}

// line is the child's next one; the test binary's own ("PASS") are left out.
func (c *surfaceChild) line() string {
	c.t.Helper()
	for c.out.Scan() {
		if s, ok := strings.CutPrefix(c.out.Text(), "S "); ok {
			return s
		}
	}
	c.t.Fatalf("the child ended, or a call of it was never answered: %v", c.out.Err())
	return ""
}

// step has the child make its next call, on the thread it answers.
func (c *surfaceChild) step() (tid int) {
	c.t.Helper()
	if _, err := c.in.Write([]byte{1}); err != nil {
		c.t.Fatal(err)
	}
	tid, err := strconv.Atoi(strings.TrimPrefix(c.line(), "tid "))
	if err != nil {
		c.t.Fatal(err)
	}
	return tid
}

// answers are the child's, one for each of its n ops.
func (c *surfaceChild) answers(n int) []string {
	c.t.Helper()
	var out []string
	for range n {
		out = append(out, c.line())
	}
	return out
}

// watch answers the child's questions as xbind does a backend's; what it is
// told comes on the channel.
func (c *surfaceChild) watch(known bool) (*surfaceWatch, <-chan SurfaceUse) {
	told := make(chan SurfaceUse, 4096)
	w := &surfaceWatch{sock: c.sock, child: c.end, of: Surface{Told: func(u SurfaceUse) bool { told <- u; return known }}}
	done := make(chan struct{})
	go func() { defer close(done); w.run() }()
	c.t.Cleanup(func() { w.close(); <-done })
	return w, told
}

// asRefusedOrNot is what the kernel answers ops here without a filter: a
// machine may refuse some of them itself (a container's own filter, a sysctl).
func asWithout(t *testing.T, ops string) []string {
	t.Helper()
	c := startSurfaceChild(t, ops, "PLAIN=1")
	return c.answers(len(strings.Fields(ops)))
}

func toldOf(t *testing.T, told <-chan SurfaceUse) SurfaceUse {
	t.Helper()
	select {
	case u := <-told:
		return u
	case <-time.After(60 * time.Second):
		t.Fatal("xbind was never told")
		return SurfaceUse{}
	}
}

func skipUnwatchable(t *testing.T) {
	t.Helper()
	if err := SurfaceWatchable(); err != nil {
		t.Skipf("xbind can't be asked here: %v", err)
	}
	refused.Do(func() { refused.with = asWithout(t, "unshare")[0] })
	if refused.with != "EINVAL" { // (Docker's default profile)
		t.Skipf("something above refuses what xbind would be asked about: unshare is answered %s", refused.with)
	}
}

var refused struct {
	sync.Once
	with string
}

// Every call goes on, with the answer it has without xbind, and xbind is told
// who made it.
func TestSurfaceEveryCallGoesOn(t *testing.T) {
	skipUnwatchable(t)
	const ops = "ring unshare child inet ring256"
	want := asWithout(t, ops)
	// (one more, which it is never told to make: it runs while it is looked at)
	c := startSurfaceChild(t, ops+" inet", "STEP=1")
	_, told := c.watch(false)
	var got []string
	for range want {
		c.step()
		got = append(got, c.answers(1)...)
	}
	if !slices.Equal(got, want) {
		t.Errorf("watched: %q\nwithout:  %q", got, want)
	}
	for _, w := range []SurfaceUse{
		{Kind: SurfaceIOURing, Ring: 8}, {Kind: SurfaceUserNS}, {Kind: SurfaceUserNS}, {Kind: SurfaceIOURing, Ring: 256},
	} {
		w.PID = c.cmd.Process.Pid
		if u := toldOf(t, told); u.Kind != w.Kind || u.Ring != w.Ring {
			t.Errorf("told %+v, want %+v", u, w)
		} else if tgid(u.PID) != w.PID {
			t.Errorf("told of process %d (%+v), it was %d", tgid(u.PID), u, w.PID)
		}
	}
}

// tgid is the process of thread tid; 0 once it ended.
func tgid(tid int) int {
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/status", tid))
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, "Tgid:"); ok {
			n, _ := strconv.Atoi(strings.TrimSpace(v))
			return n
		}
	}
	return 0
}

// libuv's rings go on without xbind: nobody holds the listener here, and a
// call that asked would wait.
func TestSurfaceLeavesNodesLoopAlone(t *testing.T) {
	skipUnwatchable(t)
	want := asWithout(t, "ring256 ring64 inet")
	c := startSurfaceChild(t, "ring256 ring64 inet", "LOOP=1")
	if got := c.answers(3); !slices.Equal(got, want) {
		t.Errorf("answers %q, without a filter %q", got, want)
	}
}

// A kind that is known isn't passed on again; the others still are.
func TestSurfaceKnownOnce(t *testing.T) {
	skipUnwatchable(t)
	c := startSurfaceChild(t, "unshare unshare unshare unshare", "STEP=1")
	w, told := c.watch(true)
	c.step()
	c.answers(1)
	toldOf(t, told)
	for deadline := time.Now().Add(60 * time.Second); w.known.Load() == 0; time.Sleep(time.Millisecond) { // (tell notes it when Told has returned)
		if time.Now().After(deadline) {
			t.Fatal("what Told answered isn't kept")
		}
	}
	for range 3 {
		c.step()
		c.answers(1)
	}
	w.close()
	select {
	case u := <-told:
		t.Errorf("told again: %+v", u)
	default:
	}
}

// Many at once, from many threads: every one goes on, none is mixed up.
func TestSurfaceManyAtOnce(t *testing.T) {
	skipUnwatchable(t)
	want := asWithout(t, "crowd")
	c := startSurfaceChild(t, "crowd")
	c.watch(true)
	if got := c.answers(1); !slices.Equal(got, want) {
		t.Errorf("64 threads with 20 calls each: %q, without a filter %q", got, want)
	}
}

// A look at the listener that a signal interrupts says POLLERR: nothing about
// the listener. xbind looks again.
func TestSurfaceLookInterrupted(t *testing.T) {
	skipUnwatchable(t)
	want := asWithout(t, "unshare inet unshare")
	interrupted := 0
	t.Cleanup(func() { pollListener = unix.Poll }) // (once the watch has ended)
	pollListener = func(p []unix.PollFd, timeout int) (int, error) {
		if interrupted++; interrupted%3 != 0 {
			p[0].Revents = unix.POLLERR
			return 1, nil
		}
		return unix.Poll(p, timeout)
	}
	c := startSurfaceChild(t, "unshare inet unshare")
	c.watch(true)
	if got := c.answers(3); !slices.Equal(got, want) {
		t.Errorf("answers %q, without a filter %q", got, want)
	}
}

// Go's poller gives a file up after an event that says no more than that
// (and after a deadline, which is how it is made to here). The listener isn't
// lost with it, nor if the poller never took it at all: a file that blocks is
// one it doesn't take.
func TestSurfaceGivenUpByGosPoller(t *testing.T) {
	skipUnwatchable(t)
	want := asWithout(t, "unshare unshare unshare")
	c := startSurfaceChild(t, "unshare unshare unshare", "STEP=1")
	w, _ := c.watch(true)
	listener := func() *os.File { w.mu.Lock(); defer w.mu.Unlock(); return w.listener }
	var got []string
	for i := range want {
		c.step()
		got = append(got, c.answers(1)...)
		if i == len(want)-1 {
			break // (the child ends now, and the watch with it)
		}
		was := listener()
		if i == 1 {
			rc, err := was.SyscallConn()
			if err == nil {
				err = rc.Control(func(l uintptr) { _ = unix.SetNonblock(int(l), false) })
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := was.SetReadDeadline(time.Unix(1, 0)); err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(60 * time.Second); listener() == was; time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("the listener wasn't taken up again")
			}
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("answers %q, without a filter %q", got, want)
	}
}

// The two above as they happen: xbind's threads get signals of their own
// (Go's runtime sends them) while a crowd asks. Not each run meets either of
// them; no run may lose an answer.
func TestSurfaceXbindInterrupted(t *testing.T) {
	skipUnwatchable(t)
	want := asWithout(t, "crowd crowd")
	c := startSurfaceChild(t, "crowd crowd")
	c.watch(true)
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			case <-time.After(200 * time.Microsecond): // (or a small machine does nothing but this)
			}
			threads, _ := os.ReadDir("/proc/self/task")
			for _, e := range threads {
				if tid, err := strconv.Atoi(e.Name()); err == nil {
					_ = unix.Tgkill(os.Getpid(), tid, unix.SIGURG) // the one Go's runtime uses
				}
			}
		}
	}()
	got := c.answers(2)
	close(stop)
	<-stopped
	if !slices.Equal(got, want) {
		t.Errorf("answers %q, without a filter %q", got, want)
	}
}

// A program that does nothing but ask doesn't have xbind for itself: 3,100
// questions have two rounds waited for, however fast the machine.
func TestSurfaceFloodIsHeldBack(t *testing.T) {
	skipUnwatchable(t)
	c := startSurfaceChild(t, "flood", "STEP=1")
	c.watch(true)
	from := time.Now()
	c.step()
	c.answers(1)
	if took := time.Since(from); took < 2*surfaceRoundTime {
		t.Errorf("3,100 questions were answered in %v", took)
	}
}

// The call that a round's end holds back is one that xbind has taken up, so a
// signal that comes meanwhile doesn't end it: with one that still waited to be
// taken up it did, four times of five in a program that does nothing but ask.
func TestSurfaceHeldBackThroughASignal(t *testing.T) {
	skipUnwatchable(t)
	if !knownFlag(unix.SECCOMP_FILTER_FLAG_WAIT_KILLABLE_RECV) {
		t.Skip("this kernel (before 5.19) lets a signal end a call that was taken up too")
	}
	want := asWithout(t, "unshare unshare")
	c := startSurfaceChild(t, "unshare unshare", "STEP=1", "HANDLER=interrupt")
	l, tids := c.waits(), make(chan int, 1)
	var held atomic.Int32
	t.Cleanup(func() { surfaceWait = time.Sleep }) // (once nobody answers any more)
	surfaceWait = func(time.Duration) {
		held.Add(1)
		tid := <-tids
		// POLLOUT is the kernel's word for a call that is taken up and not
		// answered yet, POLLIN for one that waits to be taken up
		p := []unix.PollFd{{Fd: int32(l), Events: unix.POLLIN | unix.POLLOUT}}
		for deadline := time.Now().Add(60 * time.Second); p[0].Revents&unix.POLLOUT == 0; {
			_, _ = unix.Poll(p, 1)
			if p[0].Revents&unix.POLLIN != 0 || time.Now().After(deadline) {
				t.Errorf("the call that is held back isn't taken up (%#x): a signal ends it there", p[0].Revents)
				return
			}
		}
		c.interrupt(tid)
	}
	c.answerAt(l, &surfaceWatch{asked: surfaceRound - 1, round: time.Now()}, func() {}) // the first call ends a round
	tids <- c.step()
	got := c.answers(1)
	c.step()
	if got = append(got, c.answers(1)...); !slices.Equal(got, want) || held.Load() != 1 {
		t.Errorf("answers %q after %d rounds, without a filter %q", got, held.Load(), want)
	}
}

// waits is the listener of a child whose call waits for an answer: the test
// is an xbind that takes its time.
func (c *surfaceChild) waits() (listener int) {
	c.t.Helper()
	l, err := recvFD(c.sock)
	if err != nil {
		c.t.Fatal(err)
	}
	return l
}

func pending(t *testing.T, l int) {
	t.Helper()
	p := []unix.PollFd{{Fd: int32(l), Events: unix.POLLIN}}
	for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); {
		if n, _ := unix.Poll(p, 1000); n > 0 && p[0].Revents&unix.POLLIN != 0 {
			return
		}
	}
	t.Fatal("no call ever waited")
}

// An xbind that is gone (killed) leaves nobody waiting: the call that waited
// and every later one are answered ENOSYS at once, as by a kernel without
// them, and the program goes on.
func TestSurfaceXbindGone(t *testing.T) {
	skipUnwatchable(t)
	c := startSurfaceChild(t, "ring unshare inet")
	l := c.waits()
	pending(t, l)
	unix.Close(l) // what the kernel does with a killed xbind's
	if got, want := c.answers(3), []string{"ENOSYS", "ENOSYS", "ok"}; !slices.Equal(got, want) {
		t.Errorf("without xbind: %q, want %q", got, want)
	}
}

// An xbind that has no number left for a listener loses it: the kernel answers
// the program then, and nobody waits.
func TestSurfaceNoRoomForAListener(t *testing.T) {
	skipUnwatchable(t)
	c := startSurfaceChild(t, "ring inet", "STEP=1") // (it is under the filter: the listener lies in the socket)
	var was unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_NOFILE, &was); err != nil {
		t.Fatal(err)
	}
	free, err := unix.FcntlInt(0, unix.F_DUPFD_CLOEXEC, 0) // the lowest number that is free
	if err != nil {
		t.Fatal(err)
	}
	unix.Close(free)
	if err := unix.Setrlimit(unix.RLIMIT_NOFILE, &unix.Rlimit{Cur: uint64(free), Max: was.Max}); err != nil {
		t.Fatal(err)
	}
	_, err = recvFD(c.sock)
	_ = unix.Setrlimit(unix.RLIMIT_NOFILE, &was)
	if !errors.Is(err, errFDLost) {
		t.Fatalf("the listener with no number left: %v", err)
	}
	for _, want := range []string{"ENOSYS", "ok"} {
		c.step()
		if got := c.answers(1)[0]; got != want {
			t.Errorf("the call answered %s, want %s", got, want)
		}
	}
}

// A backend whose listener can't be handed over starts all the same: the kernel
// answers its calls. It refuses a descriptor when more of the user's are on
// their way than the sender may have open, so another tile could keep every
// start from working.
func TestSurfaceNotHandedOver(t *testing.T) {
	skipUnwatchable(t)
	if os.Geteuid() == 0 {
		t.Skip("the kernel doesn't count what root has on its way")
	}
	way, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(way[0])
	defer unix.Close(way[1])
	if err := unix.Sendmsg(way[0], []byte{0}, unix.UnixRights(slices.Repeat([]int{way[0]}, 2*fewFiles)...), nil, 0); err != nil {
		t.Fatal(err)
	}
	c := startSurfaceChild(t, "ring unshare inet", "FULL=1")
	if got, want := c.answers(3), []string{"ENOSYS", "ENOSYS", "ok"}; !slices.Equal(got, want) {
		t.Errorf("with a listener nobody got: %q, want %q", got, want)
	}
}

// fewFiles is how many a child may have open with FULL=1.
const fewFiles = 32

// While calls wait xbind looks for the next one only with one taken up: the
// kernel looks at two of them then, and at all that wait otherwise. (Four
// thousand processes that asked at once took five seconds of processor.)
func TestSurfaceLooksBeforeItAnswers(t *testing.T) {
	skipUnwatchable(t)
	want := asWithout(t, "crowd")
	c := startSurfaceChild(t, "crowd")
	l := c.waits()
	for deadline := time.Now().Add(60 * time.Second); c.inCall(unix.SYS_UNSHARE) < 2; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no two calls ever waited at once")
		}
	}
	var rounds, none, both atomic.Int32            // rounds of answering, whose first look has none taken up; looks by what they met
	t.Cleanup(func() { pollListener = unix.Poll }) // (once nobody answers any more)
	pollListener = func(p []unix.PollFd, timeout int) (int, error) {
		p[0].Events |= unix.POLLOUT // the kernel's word for a call that is taken up
		n, err := unix.Poll(p, timeout)
		switch p[0].Revents & (unix.POLLIN | unix.POLLOUT) {
		case unix.POLLIN:
			none.Add(1)
		case unix.POLLIN | unix.POLLOUT:
			both.Add(1)
		}
		p[0].Revents &^= unix.POLLOUT
		return n, err
	}
	c.answerAt(l, &surfaceWatch{}, func() { rounds.Add(1) })
	if got := c.answers(1); !slices.Equal(got, want) {
		t.Errorf("answers %q, without a filter %q", got, want)
	}
	if both.Load() == 0 || none.Load() > rounds.Load() {
		t.Errorf("in %d rounds of answers, %d looks went through all the calls that waited, %d met one taken up", rounds.Load(), none.Load(), both.Load())
	}
}

// inCall is how many of the child's threads are in system call nr.
func (c *surfaceChild) inCall(nr int) (n int) {
	task := fmt.Sprintf("/proc/%d/task", c.cmd.Process.Pid)
	threads, _ := os.ReadDir(task)
	for _, e := range threads {
		b, _ := os.ReadFile(task + "/" + e.Name() + "/syscall")
		if call, _, _ := strings.Cut(string(b), " "); call == strconv.Itoa(nr) {
			n++
		}
	}
	return n
}

// answerAt answers what is asked at listener l, as w does it, until the test
// ends; round is called before each time.
func (c *surfaceChild) answerAt(l int, w *surfaceWatch, round func()) {
	w.of.Told = func(SurfaceUse) bool { return true }
	done := make(chan struct{})
	c.t.Cleanup(func() { w.ended.Store(true); <-done; unix.Close(l) })
	go func() {
		defer close(done)
		for !w.ended.Load() {
			round()
			if over, err := w.answer(l); err != nil {
				c.t.Errorf("answering: %v", err)
				return
			} else if over {
				return
			}
			time.Sleep(100 * time.Microsecond)
		}
	}()
}

// knownFlag reports whether this kernel knows a listener's flag f.
func knownFlag(f uintptr) bool {
	return listenerFlagsKnown(unix.SECCOMP_FILTER_FLAG_NEW_LISTENER | f)
}

// A signal that meets a waiting call. One that xbind has taken up goes on.
// One it hasn't is asked again, or answered EINTR when the program's handler
// is one that asks for that; newer kernels ask again there too.
func TestSurfaceSignals(t *testing.T) {
	skipUnwatchable(t)
	want := asWithout(t, "unshare")[0]
	for _, taken := range []bool{false, true} {
		for _, restart := range []bool{true, false} {
			t.Run(fmt.Sprintf("taken up %v, SA_RESTART %v", taken, restart), func(t *testing.T) {
				if taken && !knownFlag(unix.SECCOMP_FILTER_FLAG_WAIT_KILLABLE_RECV) {
					t.Skip("this kernel (before 5.19) lets a signal end a call that was taken up too")
				}
				env := []string{"STEP=1", "HANDLER=restart"}
				if !restart {
					env[1] = "HANDLER=interrupt"
				}
				c := startSurfaceChild(t, "unshare", env...)
				l := c.waits()
				tid := c.step()
				pending(t, l)
				var q seccompNotif
				if taken {
					if _, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(l), unix.SECCOMP_IOCTL_NOTIF_RECV, uintptr(unsafe.Pointer(&q))); e != 0 {
						t.Fatal(e)
					}
				}
				if taken {
					c.interrupt(tid)
				} else if err := unix.Tgkill(c.cmd.Process.Pid, tid, unix.SIGUSR1); err != nil {
					t.Fatal(err)
				}
				expect := want
				switch {
				case taken: // it is still ours to answer
					defer unix.Close(l)
					r := seccompResp{id: q.id, flags: unix.SECCOMP_USER_NOTIF_FLAG_CONTINUE}
					if _, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(l), unix.SECCOMP_IOCTL_NOTIF_SEND, uintptr(unsafe.Pointer(&r))); e != 0 {
						t.Fatalf("a signal took away a call that was taken up: %v", e)
					}
				case restart || knownFlag(filterFlagRestart):
					// xbind answers what is asked until the child has its
					// answer: a signal can take a call away from it after it
					// was answered too (before Linux 5.19), and then it is
					// asked again
					c.answerAt(l, &surfaceWatch{}, func() {})
				default:
					defer unix.Close(l)
					expect = "EINTR"
				}
				if got := c.answers(1)[0]; got != expect {
					t.Errorf("the call answered %s, want %s", got, expect)
				}
			})
		}
	}
}

// interrupt sends the child's thread tid, whose call was taken up, a signal, and
// waits until the thread waits on where only a deadly one ends it. (Up to Linux
// 6.17 an answer that overtakes the signal is lost, and the call asked again.)
func (c *surfaceChild) interrupt(tid int) {
	if err := unix.Tgkill(c.cmd.Process.Pid, tid, unix.SIGUSR1); err != nil {
		c.t.Error(err)
		return
	}
	for deadline := time.Now().Add(60 * time.Second); threadState(tid) != "D"; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			c.t.Errorf("after a signal a call that was taken up is in state %s", threadState(tid))
			return
		}
	}
}

// threadState is what thread tid does: S waits, D waits and isn't to be
// interrupted.
func threadState(tid int) string {
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/stat", tid))
	_, after, _ := strings.Cut(string(b), ") ")
	state, _, _ := strings.Cut(after, " ")
	return state
}

// Below somebody else's listener there is no second: the filter is the plain
// one then, nothing asks, and nothing is refused. xbind itself finds out
// before it starts a backend.
func TestSurfaceBelowAnotherListener(t *testing.T) {
	skipUnwatchable(t)
	want := asWithout(t, "ring unshare inet")
	c := startSurfaceChild(t, "ring unshare inet watchable", "OUTER=1")
	w, told := c.watch(true)
	got := c.answers(4)
	if !slices.Equal(got[:3], want) {
		t.Errorf("answers %q, without a filter %q", got[:3], want)
	}
	if !strings.Contains(got[3], "device or resource busy") {
		t.Errorf("xbind under another listener says: %s", got[3])
	}
	w.close()
	select {
	case u := <-told:
		t.Errorf("told %+v", u)
	default:
	}
}

// A program that brings a listener of its own has it: xbind lets go of its
// own first, and is told, so that the next start isn't asked about. The
// program tries a flag no kernel knows first, as one written for a newer
// kernel does: that alone is no reason to let go.
func TestSurfaceGivesWay(t *testing.T) {
	skipUnwatchable(t)
	want := asWithout(t, "unshare")[0]
	// EBUSY is what the one of thousands gets that looks before xbind's is
	// gone (letOn); its next start has it. Five in a row don't.
	for try := 1; ; try++ {
		c := startSurfaceChild(t, "look unshare own unshare")
		_, told := c.watch(false)
		got := c.answers(4)
		if got[0] != "EFAULT" || got[1] != want {
			t.Fatalf("a look with no filter, then a call: %q, want EFAULT and %s", got[:2], want)
		}
		if u := toldOf(t, told); u.Kind != SurfaceUserNS {
			t.Errorf("told %+v first", u)
		}
		if u := toldOf(t, told); u.Kind != SurfaceListener {
			t.Errorf("told %+v, want the listener", u)
		}
		if got[2] == "ok" && got[3] == "ENOSYS" {
			return
		}
		if got[2] != "EBUSY" || try == 5 {
			t.Fatalf("its own listener: %s, and a call afterwards: %s; want ok and ENOSYS (start %d)", got[2], got[3], try)
		}
	}
}

// A kernel that has listeners and can't let a call go on (5.0 to 5.4) isn't
// used for this: a call would have no answer.
func TestSurfaceNeedsCallsToGoOn(t *testing.T) {
	skipUnwatchable(t)
	defer func(f uint32) { surfaceGoOn = f }(surfaceGoOn)
	surfaceGoOn = 1 << 31 // what no kernel knows, as those don't know the real one
	if err := trySurface(); !errors.Is(err, unix.EINVAL) {
		t.Errorf("tried on such a kernel: %v", err)
	}
}

// TestSurfaceChild is the child of the tests above.
func TestSurfaceChild(t *testing.T) {
	ops := os.Getenv("XBIN_SURFACE_OPS")
	if ops == "" {
		t.Skip("child-only helper")
	}
	defer os.Exit(0)
	say := func(f string, a ...any) { fmt.Printf("S "+f+"\n", a...) }
	if os.Getenv("PLAIN") == "" && os.Getenv("FILTERED") == "" {
		runtime.LockOSThread() // the filter is the thread's, and the exec below makes it the program's
		if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
			say("can't: %v", err)
			return
		}
		if os.Getenv("OUTER") != "" { // a listener that is there first, and stays
			l, err := listenFilter(func(uint32) []bpf.Instruction {
				return []bpf.Instruction{bpf.RetConstant{Val: uint32(unix.SECCOMP_RET_ALLOW)}}
			})
			if err != nil {
				say("can't: %v", err)
				return
			}
			_, _ = unix.FcntlInt(uintptr(l), unix.F_SETFD, 0)
		}
		if os.Getenv("FULL") != "" {
			if err := unix.Setrlimit(unix.RLIMIT_NOFILE, &unix.Rlimit{Cur: fewFiles, Max: fewFiles}); err != nil {
				say("rlimit: %v", err)
				return
			}
		}
		if err := installBackendSeccomp(&Spec{SurfaceFD: 3, Surface: &Surface{EventLoop: os.Getenv("LOOP") != ""}}); err != nil {
			say("no start: %v", err)
			return
		}
		say("exec: %v", unix.Exec("/proc/self/exe", os.Args, append(os.Environ(), "FILTERED=1")))
		return
	}
	if os.Getenv("FILTERED") != "" {
		say("on")
	}
	runtime.LockOSThread()
	if h := os.Getenv("HANDLER"); h != "" {
		signal.Notify(make(chan os.Signal, 8), unix.SIGUSR1)
		if h == "interrupt" { // Go's own handler, without SA_RESTART: struct sigaction as the kernel has it
			const restarts = 0x10000000 // SA_RESTART
			var sa [4]uint64
			_, _, _ = unix.RawSyscall6(unix.SYS_RT_SIGACTION, uintptr(unix.SIGUSR1), 0, uintptr(unsafe.Pointer(&sa)), 8, 0, 0)
			sa[1] &^= restarts
			_, _, _ = unix.RawSyscall6(unix.SYS_RT_SIGACTION, uintptr(unix.SIGUSR1), uintptr(unsafe.Pointer(&sa)), 0, 8, 0, 0)
		}
	}
	for _, op := range strings.Fields(ops) {
		if os.Getenv("STEP") != "" {
			var b [1]byte
			if _, err := os.Stdin.Read(b[:]); err != nil {
				return
			}
			say("tid %d", unix.Gettid())
		}
		say("%s", surfaceOp(op))
	}
}

func surfaceOp(op string) string {
	errnoName := func(e unix.Errno) string {
		if e == 0 {
			return "ok"
		}
		return unix.ErrnoName(e)
	}
	ring := func(n uintptr) string {
		var params [120]byte // struct io_uring_params
		fd, _, e := unix.Syscall(unix.SYS_IO_URING_SETUP, n, uintptr(unsafe.Pointer(&params)), 0)
		if e == 0 {
			unix.Close(int(fd))
		}
		return errnoName(e)
	}
	unshare := func() string {
		_, _, e := unix.Syscall(unix.SYS_UNSHARE, unix.CLONE_NEWUSER, 0, 0)
		return errnoName(e)
	}
	switch op {
	case "ring":
		return ring(8)
	case "ring64":
		return ring(64)
	case "ring256":
		return ring(256)
	case "inet": // what nobody is asked about
		fd, err := unix.Socket(unix.AF_INET, unix.SOCK_STREAM, 0)
		if err != nil {
			return errnoName(err.(unix.Errno))
		}
		unix.Close(fd)
		return "ok"
	case "unshare": // of a process with threads: EINVAL, once the call went on
		return unshare()
	case "child": // Go's clone(CLONE_NEWUSER)
		cmd := exec.Command("true")
		cmd.SysProcAttr = &unix.SysProcAttr{Cloneflags: unix.CLONE_NEWUSER}
		if err := cmd.Run(); err != nil {
			var e unix.Errno
			if errors.As(err, &e) {
				return errnoName(e)
			}
			return err.Error()
		}
		return "ok"
	case "crowd":
		var wg sync.WaitGroup
		var mu sync.Mutex
		all := map[string]int{}
		for range 64 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				runtime.LockOSThread()
				for range 20 {
					got := unshare()
					mu.Lock()
					all[got]++
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		return fmt.Sprint(all)
	case "flood":
		for range 3100 {
			_, _, _ = unix.Syscall(unix.SYS_IO_URING_SETUP, 0, 0, 0)
		}
		return "ok"
	case "look": // libseccomp's
		_, _, e := unix.Syscall(unix.SYS_SECCOMP, unix.SECCOMP_SET_MODE_FILTER, unix.SECCOMP_FILTER_FLAG_NEW_LISTENER, 0)
		return errnoName(e)
	case "own":
		listenFlags = append([]uintptr{unix.SECCOMP_FILTER_FLAG_NEW_LISTENER | 1<<30}, listenFlags...)
		l, err := listenFilter(func(uint32) []bpf.Instruction {
			return []bpf.Instruction{bpf.RetConstant{Val: uint32(unix.SECCOMP_RET_ALLOW)}}
		})
		var e unix.Errno
		if errors.As(err, &e) {
			return errnoName(e)
		}
		unix.Close(l)
		return "ok"
	case "watchable":
		return fmt.Sprint(trySurface())
	}
	return "no such op"
}
