//go:build linux

package sandbox

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

const execAloneEnv = "BX_TEST_EXECALONE"

// TestExecAloneKeepsPID1Protected: a namespace's PID 1 that execs is still
// one the kernel keeps from its own namespace's SIGSTOP and SIGKILL, however
// many threads are being created at that moment.
//
// Each round is this test's binary as the PID 1 of a namespace of its own.
// It has threads created without end, holds the lock their stacks need, and
// execs; what it became sends itself a SIGSTOP, and stops only if it is no
// longer protected. With a plain exec a quarter of them do, where there are
// processors for all of that and cgo (which `go test` builds with).
func TestExecAloneKeepsPID1Protected(t *testing.T) {
	switch os.Getenv(execAloneEnv) {
	case "exec":
		execAmidBirths()
	case "after":
		// to this very thread: it stops before it runs another instruction
		runtime.LockOSThread()
		_ = unix.Tgkill(1, unix.Gettid(), unix.SIGSTOP)
		os.Exit(0)
	}
	if !Available() {
		t.Skip("unprivileged user namespaces unavailable")
	}
	procs := runtime.GOMAXPROCS(0)
	rounds := 64
	if procs < 4 {
		rounds = 8 // too few for the three to happen at once
	}
	var lost, denied atomic.Int32
	var wg sync.WaitGroup
	turns := make(chan struct{}, min(max(1, procs/8), 12))
	for range rounds {
		wg.Go(func() {
			turns <- struct{}{}
			defer func() { <-turns }()
			cmd := exec.Command("/proc/self/exe", "-test.run=^"+t.Name()+"$")
			cmd.Env = append(os.Environ(), execAloneEnv+"=exec")
			cmd.Stderr = os.Stderr
			cmd.SysProcAttr = &syscall.SysProcAttr{Cloneflags: unix.CLONE_NEWUSER | unix.CLONE_NEWPID,
				UidMappings: []syscall.SysProcIDMap{{HostID: os.Getuid(), Size: 1}}, GidMappings: []syscall.SysProcIDMap{{HostID: os.Getgid(), Size: 1}}}
			if err := cmd.Start(); err != nil {
				if errors.Is(err, unix.EPERM) {
					denied.Add(1)
				} else {
					t.Error(err)
				}
				return
			}
			var ws unix.WaitStatus
			for {
				_, err := unix.Wait4(cmd.Process.Pid, &ws, unix.WUNTRACED, nil)
				if err == unix.EINTR {
					continue
				}
				if err != nil {
					t.Error(err)
					return
				}
				if !ws.Stopped() {
					break
				}
				lost.Add(1)
				_ = unix.Kill(cmd.Process.Pid, unix.SIGKILL)
			}
			if ws.Exited() && ws.ExitStatus() != 0 {
				t.Errorf("a round ended with code %d", ws.ExitStatus())
			}
		})
	}
	wg.Wait()
	if denied.Load() != 0 {
		t.Skip("user namespaces are denied to this process")
	}
	if n := lost.Load(); n != 0 {
		t.Errorf("after its exec %d of %d namespaces' PID 1 could be stopped from inside", n, rounds)
	}
}

// execAmidBirths execs this test's "after" while threads are created and the
// address space's lock is busy.
func execAmidBirths() {
	busy := make(chan struct{})
	go func() {
		b, err := unix.Mmap(-1, 0, 4<<20, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_PRIVATE|unix.MAP_ANON)
		if err != nil {
			panic(err)
		}
		_ = unix.Madvise(b, unix.MADV_NOHUGEPAGE) // so that a change goes through a thousand pages, the lock held
		for i := 0; i < len(b); i += 4096 {
			b[i] = 1
		}
		close(busy)
		for {
			_ = unix.Mprotect(b, unix.PROT_READ)
			_ = unix.Mprotect(b, unix.PROT_READ|unix.PROT_WRITE)
		}
	}()
	<-busy
	started := make(chan struct{})
	go func() {
		for n := range 500 { // (Go ends a program with 10,000)
			if n == 50 {
				close(started)
			}
			up := make(chan struct{})
			go func() { // it keeps its thread for good, so the next one needs a new one
				runtime.LockOSThread()
				close(up)
				select {}
			}()
			<-up
		}
	}()
	<-started
	runtime.LockOSThread()
	err := execAlone("/proc/self/exe", os.Args, []string{execAloneEnv + "=after"})
	panic(err)
}
