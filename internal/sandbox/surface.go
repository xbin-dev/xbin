package sandbox

import (
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// Three kernel interfaces that a tile's backend may use today and that the
// next release refuses: many of the kernel's holes of the last years were in
// them or reached through them, a server has no use for them, and a tile's
// terminal has been without two of them since D307 (termguard_linux.go).
// docs/compat.md, rule 11: what is going to be refused is said for one release
// first. So for now the backends' filter asks xbind about these calls
// (surface_linux.go), xbind lets every one of them go on, and what it was asked
// is how it knows which tiles to tell. docs/isolation.md, "Kernel interfaces a
// backend is about to lose".

// SurfaceKind names one of them.
type SurfaceKind string

const (
	SurfaceIOURing SurfaceKind = "io_uring" // io_uring_setup(2)
	SurfaceAFALG   SurfaceKind = "af_alg"   // socket(AF_ALG): the kernel's ciphers
	SurfaceUserNS  SurfaceKind = "userns"   // clone(2), unshare(2) with CLONE_NEWUSER
	// SurfaceListener is none of the three: the program installs a seccomp
	// listener of its own. The kernel has one for each process tree, so xbind
	// gives its own up, and a tile that does this is not to be asked about
	// again (Surface.Told's caller remembers it).
	SurfaceListener SurfaceKind = "listener"
)

// SurfaceKinds are the kinds people are told of.
var SurfaceKinds = []SurfaceKind{SurfaceIOURing, SurfaceAFALG, SurfaceUserNS}

// Surface (Spec.Surface) has xbind told what a backend asks of those three.
type Surface struct {
	// EventLoop leaves out the two rings libuv sets up: Node's own event loop
	// at each start of a process or a worker, Python's uvloop likewise. They
	// are asked for by size (256 and 64), and libuv does without where it is
	// refused, so there is nothing to tell and no reason to have a start wait
	// for xbind. For tiles whose runtime is one of the two.
	EventLoop bool `json:"eventLoop,omitempty"`
	// Told is given each use, after the call went on, until it answers true
	// for the use's kind: that kind is known then and not passed on any more.
	// Called by one goroutine of the sandbox's; it may take its time.
	Told func(SurfaceUse) (known bool) `json:"-"`
}

// SurfaceUse is one such call.
type SurfaceUse struct {
	Kind SurfaceKind
	PID  int // who made it, as xbind sees it; it may have ended since
	Ring int // SurfaceIOURing: the entries it asked for
}

// The rings libuv asks for: one to change many of epoll's entries at once,
// which it always sets up, and one for files, which UV_USE_IO_URING=1 turns on.
const (
	libuvPollRing = 256
	libuvFileRing = 64
)

// EventLoopRing reports whether a ring of that many entries is what libuv
// asks for (Surface.EventLoop).
func EventLoopRing(entries int) bool { return entries == libuvPollRing || entries == libuvFileRing }

// surfaceWatch is xbind's side of one sandbox's questions: how the filter's
// listener comes, the listener, and what was asked on the way to Told.
type surfaceWatch struct {
	sock, child *os.File // the socket the init hands the listener over; xbind's copy of the init's end
	told        func(SurfaceUse) bool
	uses        chan SurfaceUse // made at the first use: most backends never have one
	known       atomic.Uint32   // the kinds Told answered true for (kindBit)
	asked       int             // how many questions were answered
	round       time.Time       // when their latest round began (surfaceRound)

	ended    atomic.Bool
	mu       sync.Mutex
	listener *os.File // nil until it came
}

// take keeps the listener for close, or answers false when that was there
// first.
func (w *surfaceWatch) take(f *os.File) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ended.Load() {
		return false
	}
	w.listener = f
	return true
}

// close ends it: the sandbox has ended, or was never started.
func (w *surfaceWatch) close() {
	w.mu.Lock()
	w.ended.Store(true)
	f := w.listener
	w.mu.Unlock()
	w.sock.Close()
	w.child.Close()
	if f != nil {
		f.Close()
	}
}
