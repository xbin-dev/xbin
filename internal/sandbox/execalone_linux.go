//go:build linux

package sandbox

import (
	"runtime"

	"golang.org/x/sys/unix"
)

// execAlone execs from the init, which is its namespace's PID 1, while none
// of this process's other threads is half started.
//
// The kernel drops a SIGKILL or a SIGSTOP that PID 1 is sent from inside its
// namespace, so nothing in a sandbox ends it by mistake (`kill -9 1`). It
// takes that away for good from a process of which it forces a signal on a
// thread that has the signal blocked. An exec can do just that: it kills the
// other threads, and one that waits for the address space's lock to have a
// page of its new stack gets a SIGSEGV instead of the page. The thread is
// gone with the exec, the protection too, and whatever the init became can
// be killed by anything in the sandbox.
//
// Only a thread that has just been created has SIGSEGV blocked: Go unblocks
// it before the thread runs anything. And Go hands a new thread the right to
// run Go code (a P) at its creation. With one P, which the caller holds, no
// thread can be on its way.
//
// What a release builds isn't known to lose it: its threads' stacks are Go's
// own, in memory used before. In a build with cgo (`go run`, `go test`) they
// are the C library's, mapped anew for each, and a sandbox in some 300 lost
// it.
func execAlone(path string, argv, env []string) error {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	return unix.Exec(path, argv, env)
}
