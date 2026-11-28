package sandbox

import (
	"os"
	"os/exec"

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
		_ = cmd.Wait()
		close(done)
	}()
	return done, nil
}

// AwaitExit blocks until the started process p has ended and leaves it
// unreaped: its pid still names it, for a caller that must finish with the
// pid (SetupUserns) before it waits. An error means the wait could not be
// made (not our child, or already reaped).
func AwaitExit(p *os.Process) error {
	for {
		var info unix.Siginfo
		err := unix.Waitid(unix.P_PID, p.Pid, &info, unix.WEXITED|unix.WNOWAIT, nil)
		if err != unix.EINTR {
			return err
		}
	}
}
