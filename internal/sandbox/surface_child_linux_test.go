package sandbox

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"sync"
	"testing"
	"unsafe"

	"golang.org/x/net/bpf"
	"golang.org/x/sys/unix"
)

// TestSurfaceChild is the child of the watch's tests (startSurfaceChild).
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
