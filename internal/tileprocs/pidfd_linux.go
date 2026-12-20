//go:build linux

package tileprocs

// pidfd_linux.go — the kernel's half of a kill (kill.go): a pidfd holds one
// process, whatever its number names later.

import (
	"os"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// HostPidfds is the host kernel's pidfd calls.
type HostPidfds struct{}

// Open is pidfd_open(2): close-on-exec, the process that has pid now.
func (HostPidfds) Open(pid int) (int, error) { return unix.PidfdOpen(pid, 0) }

// Names is the pid the pidfd's process has, from its fdinfo ("Pid:"); the
// kernel says -1 once that process was reaped, when the number is free.
func (HostPidfds) Names(fd int) (int, bool) {
	b, err := os.ReadFile("/proc/self/fdinfo/" + strconv.Itoa(fd))
	if err != nil {
		return 0, false
	}
	for _, ln := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(ln, "Pid:"); ok {
			pid, err := strconv.Atoi(strings.TrimSpace(v))
			return pid, err == nil && pid > 0
		}
	}
	return 0, false
}

// Send is pidfd_send_signal(2).
func (HostPidfds) Send(fd int, sig syscall.Signal) error {
	return unix.PidfdSendSignal(fd, sig, nil, 0)
}

// Close closes the pidfd.
func (HostPidfds) Close(fd int) { _ = unix.Close(fd) }
