package sandbox

import (
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
)

// A sandbox's init is named by its pid where its user namespace is mapped:
// newuidmap and newgidmap are given the number. The number names the init
// only while the init is this process's child and has not been waited for
// — an init that has ended stays there, unreaped, and nothing else can take
// its pid. Once it is reaped the number is free: maps written then are
// written for whatever process has it next, and in range mode they hand
// that process this user's whole sub-uid range. So wherever something waits
// for an init, the wait comes after the maps (D257; confine.reapAfter is
// the same rule for a confined run).

// mapThenWait maps a started init's user namespace (setup: its handle's
// SetupUserns) and only then begins to wait for cmd: done is closed once it
// has been reaped. A setup that fails ends the init and reaps it before
// this returns.
func mapThenWait(cmd *exec.Cmd, setup func() error) (done chan struct{}, err error) {
	done = make(chan struct{})
	if err := setup(); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		close(done)
		return done, err
	}
	go func() {
		_ = Wait(cmd)
		close(done)
	}()
	return done, nil
}

// AwaitExit blocks until the started process p has ended and leaves it
// unreaped: its pid still names it, for a caller that must finish with the
// pid (SetupUserns) before it waits. An error means the wait could not be
// made (not our child, or already reaped).
//
// It is Go's poller that waits, as for a socket: what a process that runs for
// days costs meanwhile is a goroutine and a descriptor. A wait in the kernel
// (cmd.Wait) takes a thread of xbind's for each, and Go ends a program at
// 10,000 of them.
func AwaitExit(p *os.Process) error {
	fd, err := unix.PidfdOpen(p.Pid, 0)
	if err != nil { // before Linux 5.3, or refused to xbind
		return awaitExitInKernel(p)
	}
	// The number was p's when the descriptor was opened, and not another
	// process's, if p can still be waited for now: a signal goes through the
	// handle Go has from p's birth.
	if err := p.Signal(syscall.Signal(0)); err != nil {
		unix.Close(fd)
		return err
	}
	if err := unix.SetNonblock(fd, true); err != nil { // what NewFile gives to the poller
		unix.Close(fd)
		return awaitExitInKernel(p)
	}
	f := os.NewFile(uintptr(fd), "pidfd")
	defer f.Close()
	rc, err := f.SyscallConn()
	if err == nil {
		err = rc.Read(func(fd uintptr) bool { return PidfdEnded(int(fd)) })
	}
	if err != nil { // a descriptor the poller doesn't take
		return awaitExitInKernel(p)
	}
	return nil
}

// awaitExitInKernel is AwaitExit with a thread for it.
func awaitExitInKernel(p *os.Process) error {
	for {
		var info unix.Siginfo
		err := unix.Waitid(unix.P_PID, p.Pid, &info, unix.WEXITED|unix.WNOWAIT, nil)
		if err != unix.EINTR {
			return err
		}
	}
}

// PidfdEnded reports whether the process a pidfd refers to has ended: the
// descriptor is readable then.
func PidfdEnded(pidfd int) bool {
	for {
		n, err := unix.Poll([]unix.PollFd{{Fd: int32(pidfd), Events: unix.POLLIN}}, 0)
		if err == unix.EINTR {
			continue
		}
		return err != nil || n > 0
	}
}

// Wait is cmd.Wait for a process that may run for long: a backend, a hold, a
// terminal. Until the process has ended it holds no thread (AwaitExit).
func Wait(cmd *exec.Cmd) error {
	if cmd.Process != nil {
		_ = AwaitExit(cmd.Process) // (cmd.Wait says it if something is wrong)
	}
	return cmd.Wait()
}
