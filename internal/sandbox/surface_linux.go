//go:build linux

package sandbox

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/net/bpf"
	"golang.org/x/sys/unix"
)

// How xbind learns which backends use what the next release refuses
// (surface.go). The backends' filter answers those calls with
// SECCOMP_RET_USER_NOTIF: the kernel holds the caller and asks whoever has the
// filter's listener, which is xbind. It lets every call go on
// (SECCOMP_USER_NOTIF_FLAG_CONTINUE), then looks at who it was. The init makes
// the listener when it installs the filter and hands it over as it does the
// TUN; close-on-exec on both sides, so no program of the sandbox has it.
//
// A call that waits for xbind is a call that can wait too long, so:
//
//   - xbind answers before it does anything else, and nothing it does after
//     that is waited for (run, tell). A goroutine for each backend, parked in
//     Go's poller: no thread, and nothing runs until somebody asks.
//   - Node's event loop, which would ask at every start, isn't asked about
//     (Surface.EventLoop).
//   - Where the kernel can't do this, or another listener is above xbind (a
//     container manager's), the filter is the plain one: surfaceWatchable
//     tries it once in xbind, and the init falls back by itself.
//   - A process tree has one listener. A program that brings its own would be
//     told EBUSY because of xbind's, so xbind lets go of its own first
//     (letOn).
//   - A signal ends the wait. A call that xbind has taken up goes on all the
//     same (SECCOMP_FILTER_FLAG_WAIT_KILLABLE_RECV, Linux 5.19). One that a
//     signal meets in the microseconds before is started again by the kernel,
//     or answered EINTR where the program's handler is one that asks for that
//     (no SA_RESTART). From Linux 7.4 that one is started again too
//     (filterFlagRestart). A plain fork isn't asked about, so a shell never
//     sees this.
//   - When xbind is gone the kernel answers for it: ENOSYS, at once, also to
//     who was waiting. That is what the next release says for io_uring anyway.
//     Only a killed xbind leaves backends behind at all, and not where it runs
//     as a service or in a container.
//
// clone3(2) has its flags in memory, where a filter can't look: a user
// namespace made with it is not seen. The next release has to refuse it as
// the restricted terminals do (ENOSYS: the C library then uses clone).

// filterFlagRestart is SECCOMP_FILTER_FLAG_RESTART_BEFORE_RECV (Linux 7.4),
// which golang.org/x/sys doesn't have yet.
const filterFlagRestart = 1 << 6

// listenFlags are what a listener is asked for with, the best first: a kernel
// answers EINVAL to a flag it doesn't know.
var listenFlags = []uintptr{
	unix.SECCOMP_FILTER_FLAG_NEW_LISTENER | unix.SECCOMP_FILTER_FLAG_WAIT_KILLABLE_RECV | filterFlagRestart,
	unix.SECCOMP_FILTER_FLAG_NEW_LISTENER | unix.SECCOMP_FILTER_FLAG_WAIT_KILLABLE_RECV,
	unix.SECCOMP_FILTER_FLAG_NEW_LISTENER,
}

// plainBackend reports whether the program runs under the backends' own
// profile: the one the next release narrows.
func (s *Spec) plainBackend() bool {
	return s.Unprivileged && !s.FileCaps && !s.NetAdmin && !s.Containers && s.VM == nil
}

// surfaceProgram is the backends' block-list (denyProgram) with questions:
// xbind is asked about the calls surface.go names, every other call is
// answered as without them.
func surfaceProgram(arch uint32, deny []uint32, eventLoop bool) []bpf.Instruction {
	ask, allow := bpf.RetConstant{Val: uint32(unix.SECCOMP_RET_USER_NOTIF)}, bpf.RetConstant{Val: uint32(unix.SECCOMP_RET_ALLOW)}
	low := func(arg uint32) bpf.Instruction { return bpf.LoadAbsolute{Off: scOffArg0 + 8*arg, Size: 4} } // an argument's low word
	high := func(arg uint32) bpf.Instruction { return bpf.LoadAbsolute{Off: scOffArg0 + 8*arg + 4, Size: 4} }

	// first of all: what depends on an argument runs through the filter at
	// every call of its kind, where the kernel remembers the others' answer
	p := scNoX32(scHead(arch))
	p = scCall(p, unix.SYS_SOCKET, low(0), bpf.JumpIf{Cond: bpf.JumpEqual, Val: uint32(unix.AF_ALG), SkipTrue: 1}, allow, ask)
	newUser := []bpf.Instruction{low(0), bpf.JumpIf{Cond: bpf.JumpBitsSet, Val: uint32(unix.CLONE_NEWUSER), SkipTrue: 1}, allow, ask}
	p = scCall(p, unix.SYS_CLONE, newUser...)
	p = scCall(p, unix.SYS_UNSHARE, newUser...)
	ring := []bpf.Instruction{ask}
	if eventLoop {
		ring = []bpf.Instruction{low(0),
			bpf.JumpIf{Cond: bpf.JumpEqual, Val: libuvPollRing, SkipTrue: 2},
			bpf.JumpIf{Cond: bpf.JumpEqual, Val: libuvFileRing, SkipTrue: 1},
			ask, allow}
	}
	p = scCall(p, unix.SYS_IO_URING_SETUP, ring...)
	// a filter with a listener of its own (letOn). One without a filter, a
	// null pointer, is a look at whether the kernel knows the flag: libseccomp
	// takes it at every start of a program that has it (file, man)
	p = scCall(p, unix.SYS_SECCOMP,
		/* 0 */ low(0), // the operation
		/* 1 */ bpf.JumpIf{Cond: bpf.JumpEqual, Val: uint32(unix.SECCOMP_SET_MODE_FILTER), SkipFalse: 7},
		/* 2 */ low(1), // its flags
		/* 3 */ bpf.JumpIf{Cond: bpf.JumpBitsSet, Val: uint32(unix.SECCOMP_FILTER_FLAG_NEW_LISTENER), SkipFalse: 5},
		/* 4 */ low(2), // the filter
		/* 5 */ bpf.JumpIf{Cond: bpf.JumpNotEqual, Val: 0, SkipTrue: 2},
		/* 6 */ high(2),
		/* 7 */ bpf.JumpIf{Cond: bpf.JumpEqual, Val: 0, SkipTrue: 1},
		/* 8 */ ask,
		/* 9 */ allow)
	return append(scAnswer(p, retErrnoEPERM, deny...), allow)
}

// scCall appends: a call of number nr is answered by body, all of whose ways
// end in an answer. The accumulator holds the number, and holds it behind this.
func scCall(p []bpf.Instruction, nr uint32, body ...bpf.Instruction) []bpf.Instruction {
	return append(append(p, bpf.JumpIf{Cond: bpf.JumpEqual, Val: nr, SkipFalse: uint8(len(body))}), body...)
}

// listenFilter installs a filter on the calling thread and answers its
// listener, close-on-exec (the kernel makes it so).
func listenFilter(build func(arch uint32) []bpf.Instruction) (int, error) {
	arch, ok := nativeAuditArch()
	if !ok {
		return -1, fmt.Errorf("xbind has no table of %s's system calls", runtime.GOARCH)
	}
	prog, err := assembleFilter(build(arch))
	if err != nil {
		return -1, err
	}
	var errno unix.Errno
	for _, flags := range listenFlags {
		var fd uintptr
		fd, _, errno = unix.Syscall(unix.SYS_SECCOMP, unix.SECCOMP_SET_MODE_FILTER, flags, uintptr(unsafe.Pointer(prog)))
		if errno == 0 {
			return int(fd), nil
		}
		if errno != unix.EINVAL {
			break
		}
	}
	return -1, fmt.Errorf("a filter with a listener: %w", errno)
}

// installBackendSeccomp installs the backends' filter on the calling thread:
// with questions where Launch made a way to ask (Spec.SurfaceFD), else the
// plain block-list, and that also when the kernel gives no listener here.
func installBackendSeccomp(s *Spec) error {
	if s.SurfaceFD > 0 {
		l, err := listenFilter(func(arch uint32) []bpf.Instruction {
			return surfaceProgram(arch, backendDeny(), s.Surface != nil && s.Surface.EventLoop)
		})
		if err == nil {
			// Not handed over, nobody has it: the kernel answers for xbind then
			// (ENOSYS). No reason not to start: how many descriptors may be on
			// their way is counted for all processes of a user, so any other
			// sandbox can keep this one's from getting through.
			if err := sendFD(s.SurfaceFD, l); err != nil {
				fmt.Fprintln(os.Stderr, "sandbox-init: io_uring, AF_ALG sockets and user namespaces fail here until the next start, xbind can't be asked about them:", err)
			}
			unix.Close(l)
			return nil
		}
		dbg(s.Debug, "no questions to xbind: %v", err)
		_ = unix.Sendmsg(s.SurfaceFD, []byte{'n'}, nil, nil, 0) // none comes
	}
	return installFilter(func(arch uint32) []bpf.Instruction { return denyProgram(arch, backendDeny()) })
}

// surfaceWatchable says why xbind can't be asked here, nil where it can:
// tried once, whole, on a thread that ends with the try. A kernel between
// 5.0 and 5.4 has listeners but can't let a call go on (unless its
// distribution added that: its number doesn't say), one before has none, and
// below somebody else's listener there is no second.
var surfaceWatchable = sync.OnceValue(trySurface)

// SurfaceWatchable is that answer, for people.
func SurfaceWatchable() error {
	switch err := surfaceWatchable(); {
	case err == nil:
		return nil
	case errors.Is(err, unix.EBUSY):
		return fmt.Errorf("another seccomp listener is above xbind, a container manager's perhaps (%w)", err)
	default:
		return fmt.Errorf("this kernel can't ask xbind about a call and let it go on, as Linux 5.5 does (%w)", err)
	}
}

func trySurface() error {
	listener, answered := make(chan int, 1), make(chan error, 1)
	var try func()
	try = func() {
		runtime.LockOSThread()
		if unix.Gettid() == unix.Getpid() { // Go keeps the main thread when a goroutine leaves it locked: not this one
			defer runtime.UnlockOSThread()
			done := make(chan struct{})
			go func() { defer close(done); try() }()
			<-done
			return
		}
		// locked until the goroutine's end, which is the thread's: the filter
		// and no_new_privs are on it alone
		l, err := -1, unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0)
		if err == nil {
			l, err = listenFilter(func(arch uint32) []bpf.Instruction {
				return append(scCall(scHead(arch), unix.SYS_GETSID, bpf.RetConstant{Val: uint32(unix.SECCOMP_RET_USER_NOTIF)}),
					bpf.RetConstant{Val: uint32(unix.SECCOMP_RET_ALLOW)})
			})
		}
		listener <- l
		if err == nil {
			if _, _, errno := unix.Syscall(unix.SYS_GETSID, 0, 0, 0); errno != 0 {
				err = fmt.Errorf("a call that should have gone on: %w", errno)
			}
		}
		answered <- err
	}
	go try()
	l := <-listener
	if l < 0 {
		return <-answered
	}
	p := []unix.PollFd{{Fd: int32(l), Events: unix.POLLIN}}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline) && p[0].Revents&unix.POLLIN == 0; {
		_, _ = unix.Poll(p, 1000)
	}
	err := errors.New("the kernel never asked")
	if p[0].Revents&unix.POLLIN != 0 {
		var q seccompNotif
		if q, _, err = takeUp(l); err == nil {
			_, _, err = letOn(l, &q)
		}
	}
	unix.Close(l) // the kernel answers whoever still waits
	return errors.Join(err, <-answered)
}

// surfaceGoOn is xbind's only answer. A var for the tests: one makes it
// something this kernel doesn't know, as a kernel before 5.5 doesn't know it.
var surfaceGoOn uint32 = unix.SECCOMP_USER_NOTIF_FLAG_CONTINUE

// seccompNotif and seccompResp are struct seccomp_notif and struct
// seccomp_notif_resp (linux/seccomp.h). Their sizes are part of the ioctls'
// numbers.
type seccompNotif struct {
	id    uint64
	pid   uint32
	flags uint32
	nr    int32
	arch  uint32
	ip    uint64
	args  [6]uint64
}

type seccompResp struct {
	id    uint64
	val   int64
	err   int32
	flags uint32
}

// newSurfaceWatch makes the socket a listener comes over and waits for it.
func newSurfaceWatch(of Surface) (*surfaceWatch, error) {
	parent, child, err := socketpair()
	if err != nil {
		return nil, err
	}
	return &surfaceWatch{sock: parent, child: child, of: of}, nil
}

// run is one sandbox's goroutine: it takes the listener, and answers until
// nobody is left who could ask.
func (w *surfaceWatch) run() {
	fd, err := recvFD(w.sock)
	w.sock.Close()
	if err == nil {
		err = w.listen(fd)
	} else if !errors.Is(err, errFDLost) {
		return // the program runs under the plain filter, or nothing was started
	}
	if err != nil && err != errGaveWay && !w.ended.Load() {
		slog.Warn("a backend's calls for io_uring, AF_ALG sockets and user namespaces fail until it starts again: xbind can't be asked about them", "component", w.of.Tile, "err", err)
	}
}

// listen answers what is asked at listener fd until that is over. Nobody
// waits for an answer that doesn't come: with the listener closed the kernel
// gives it.
func (w *surfaceWatch) listen(fd int) error {
	defer func() {
		if w.uses != nil {
			close(w.uses)
		}
	}()
	_ = unix.SetNonblock(fd, true) // Go's poller takes it then
	for {
		f := os.NewFile(uintptr(fd), "seccomp-listener")
		again, err := w.wait(f)
		f.Close()
		if again < 0 {
			return err
		}
		fd = again
		// (were it never to take one, this is how often xbind looks by itself)
		time.Sleep(5 * time.Millisecond)
	}
}

// wait is listen with f for as long as Go's poller has it. The poller gives a
// file up for good when the kernel has no answer about it once, and for a
// listener it has none when a signal meets it at a lock. The listener is as
// good as before: again is another number for it, one the poller hasn't given
// up; -1 when this is over.
func (w *surfaceWatch) wait(f *os.File) (again int, err error) {
	if !w.take(f) {
		return -1, nil
	}
	rc, err := f.SyscallConn()
	if err != nil {
		return -1, err
	}
	over := false
	werr := rc.Read(func(l uintptr) bool {
		over, err = w.answer(int(l))
		return over
	})
	if over || w.ended.Load() {
		return -1, err
	}
	again = -1
	if cerr := rc.Control(func(l uintptr) { again, err = unix.FcntlInt(l, unix.F_DUPFD_CLOEXEC, 0) }); cerr != nil {
		return -1, cerr
	}
	if err != nil {
		return -1, fmt.Errorf("%w (%w)", werr, err)
	}
	return again, nil
}

// A program that does nothing but ask gets a round of questions and then waits
// until this long has passed since the last. It costs xbind a third of a
// processor then, not two, and no other program is ever near it. The call that
// waits is one that xbind has taken up, so no signal ends it.
const (
	surfaceRound     = 1024
	surfaceRoundTime = 40 * time.Millisecond
)

// surfaceWait waits for a round's end. A var for the tests: one sends the
// caller a signal then.
var surfaceWait = time.Sleep

// pollListener is poll(2). A var for the tests: one has it say what the kernel
// says when a signal met it, one counts.
var pollListener = unix.Poll

// answer lets every call that waits at listener l go on. over: the sandbox
// has ended, xbind gave its listener up, or the kernel doesn't let it answer.
//
// Whether one more waits is looked at while the one before is taken up and not
// answered yet. The kernel looks through the calls that wait until it has seen
// one of each, so this look ends at the second; with none taken up it goes
// through all, and a few thousand processes that ask at once take xbind the
// square of that.
func (w *surfaceWatch) answer(l int) (over bool, err error) {
	waits, over, err := w.look(l)
	for waits {
		q, taken, terr := takeUp(l)
		if terr != nil {
			return true, terr
		}
		if w.asked++; w.asked%surfaceRound == 0 {
			surfaceWait(surfaceRoundTime - time.Since(w.round))
			w.round = time.Now()
		}
		if waits, over, err = w.look(l); !taken {
			continue
		}
		u, tell, lerr := letOn(l, &q)
		if tell {
			w.pass(u)
		}
		if lerr != nil {
			return true, lerr
		}
	}
	return over, err
}

// look reports whether a call waits to be taken up at listener l. Taking one
// up where there is none would wait for it in the kernel, with a thread of
// xbind's. over: nobody has this filter any more, or this is ended.
func (w *surfaceWatch) look(l int) (waits, over bool, err error) {
	for !w.ended.Load() {
		p := []unix.PollFd{{Fd: int32(l), Events: unix.POLLIN}}
		if _, err := pollListener(p, 0); err == unix.EINTR {
			continue
		} else if err != nil {
			return false, true, err
		}
		switch now := p[0].Revents; {
		case now&unix.POLLIN != 0:
			return true, false, nil
		case now&unix.POLLERR == 0: // (else a signal met the kernel while it looked: it doesn't know)
			return false, now != 0, nil // POLLHUP: nobody has it
		}
	}
	return false, true, nil
}

// takeUp takes up one call that waits at listener l: it is xbind's to answer
// then. Not taken, and no error, when it didn't wait any more (a signal took
// it away, or its process was killed).
func takeUp(l int) (q seccompNotif, taken bool, err error) {
	switch _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(l), unix.SECCOMP_IOCTL_NOTIF_RECV, uintptr(unsafe.Pointer(&q))); errno {
	case 0:
		return q, true, nil
	case unix.ENOENT, unix.EINTR:
		return q, false, nil
	default:
		return q, false, fmt.Errorf("take a call up: %w", errno)
	}
}

// errGaveWay is letOn's once xbind has let go of its listener.
var errGaveWay = errors.New("the program has a listener of its own")

// letOn lets q go on, which was taken up at listener l, and answers what it
// was; tell: somebody may want to know.
func letOn(l int, q *seccompNotif) (u SurfaceUse, tell bool, err error) {
	u, tell, null := SurfaceUse{Kind: SurfaceUserNS, PID: int(q.pid)}, true, -1
	switch q.nr {
	case unix.SYS_SOCKET:
		u.Kind = SurfaceAFALG
	case unix.SYS_IO_URING_SETUP:
		u.Kind, u.Ring = SurfaceIOURing, int(uint32(q.args[0]))
	case unix.SYS_SECCOMP:
		u.Kind = SurfaceListener
		// one the kernel refuses for a flag it doesn't know changes nothing:
		// the program tries again with fewer (as listenFilter does)
		if tell = listenerFlagsKnown(uintptr(uint32(q.args[1]))); tell {
			null, _ = unix.Open("/dev/null", unix.O_RDWR|unix.O_CLOEXEC, 0)
		}
	}
	r := seccompResp{id: q.id, flags: surfaceGoOn}
	for {
		// (interrupted by a signal of xbind's own, Go's runtime sends them,
		// it has said nothing yet)
		if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(l), unix.SECCOMP_IOCTL_NOTIF_SEND, uintptr(unsafe.Pointer(&r))); errno == unix.EINTR {
			continue
		} else if errno != 0 && errno != unix.ENOENT {
			err = fmt.Errorf("let a call go on: %w", errno)
		}
		break
	}
	if null >= 0 {
		// The program's own listener: the call is on its way to where the
		// kernel looks for another, and xbind's is gone before it gets there
		// (5,000 of 5,000 times; 4,998 with one processor for both, and then
		// it is told EBUSY this once, for its next start isn't asked about).
		// The number stays taken, by /dev/null: it is os.File's to close.
		_ = unix.Dup3(null, l, unix.O_CLOEXEC)
		unix.Close(null)
		err = errGaveWay
	}
	return u, tell, err
}

// listenerFlagsKnown reports whether this kernel knows all of the flags a
// filter is installed with: without a filter it says EFAULT then, else EINVAL.
func listenerFlagsKnown(flags uintptr) bool {
	_, _, errno := unix.Syscall(unix.SYS_SECCOMP, unix.SECCOMP_SET_MODE_FILTER, flags, 0)
	return errno == unix.EFAULT
}

// pass hands u to the goroutine that tells of it, unless its kind is known,
// and never waits: what doesn't fit is told of the next time.
func (w *surfaceWatch) pass(u SurfaceUse) {
	if w.known.Load()&kindBit(u.Kind) != 0 {
		return
	}
	if w.uses == nil {
		w.uses = make(chan SurfaceUse, 16)
		go w.tell(w.uses)
	}
	select {
	case w.uses <- u:
	default:
	}
}

func (w *surfaceWatch) tell(uses <-chan SurfaceUse) {
	for u := range uses {
		if w.known.Load()&kindBit(u.Kind) == 0 && w.of.Told(u) {
			w.known.Or(kindBit(u.Kind))
		}
	}
}

func kindBit(k SurfaceKind) uint32 {
	switch k {
	case SurfaceIOURing:
		return 1
	case SurfaceAFALG:
		return 2
	case SurfaceUserNS:
		return 4
	}
	return 8
}
