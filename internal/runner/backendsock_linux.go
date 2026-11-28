//go:build linux

package runner

import (
	"errors"
	"fmt"
	"net"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// maxPidNSDepth is the kernel's limit on nested pid namespaces
// (MAX_PID_NS_LEVEL): a walk to the root never takes more steps.
const maxPidNSDepth = 32

// listenerOf reports whether the process that made c's peer listen — the
// creds the kernel fixed at its listen(2), SO_PEERCRED, its pid translated
// into xbind's pid namespace — is in the pid namespace ns pins, or in one
// nested in it (a backend may run its server in a namespace of its own).
//
// The pid is looked up in /proc, and a pid is reused once its process is
// gone: where the kernel has SO_PEERPIDFD (Linux 6.5), a pidfd of that very
// process is taken first and must still be alive once the namespace was
// opened — then the pid named it throughout. Without it, a listener that
// has exited and whose pid was reused is the one case this check can get
// wrong; check 1 (the name) holds regardless.
func listenerOf(c *net.UnixConn, ns *os.File) error {
	fi, err := ns.Stat()
	if err != nil {
		return fmt.Errorf("%w: the generation has ended", errNotThisGeneration)
	}
	want, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return errNotThisGeneration
	}
	raw, err := c.SyscallConn()
	if err != nil {
		return err
	}
	var cred *unix.Ucred
	pidfd, cerr, perr := -1, error(nil), error(nil)
	if err := raw.Control(func(fd uintptr) {
		cred, cerr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
		pidfd, perr = unix.GetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_PEERPIDFD)
	}); err != nil {
		return err
	}
	if cerr != nil {
		return fmt.Errorf("the socket's listener: %w", cerr)
	}
	switch {
	case perr == nil:
		defer unix.Close(pidfd)
	case errors.Is(perr, unix.ENOPROTOOPT):
		pidfd = -1 // before Linux 6.5
	default:
		// the listener's process is gone (ESRCH, EINVAL): nobody answers for it
		return fmt.Errorf("%w: its listening process has ended", errNotThisGeneration)
	}
	if cred.Pid <= 0 {
		return fmt.Errorf("%w: it listens from outside xbind's pid namespace", errNotThisGeneration)
	}
	nsfd, err := unix.Open(fmt.Sprintf("/proc/%d/ns/pid", cred.Pid), unix.O_RDONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("%w: its listening process (pid %d) can't be looked at: %v", errNotThisGeneration, cred.Pid, err)
	}
	defer func() { unix.Close(nsfd) }()
	if pidfd >= 0 && pidfdExited(pidfd) {
		return fmt.Errorf("%w: its listening process (pid %d) has ended", errNotThisGeneration, cred.Pid)
	}
	for depth := 0; depth <= maxPidNSDepth; depth++ {
		var st unix.Stat_t
		if err := unix.Fstat(nsfd, &st); err != nil {
			return err
		}
		if uint64(st.Dev) == uint64(want.Dev) && uint64(st.Ino) == uint64(want.Ino) {
			return nil
		}
		parent, err := unix.IoctlRetInt(nsfd, unix.NS_GET_PARENT)
		if err != nil {
			break // EPERM: past xbind's own namespace without meeting the generation's
		}
		unix.Close(nsfd)
		nsfd = parent
	}
	return fmt.Errorf("%w (its listening process, pid %d, is outside the generation's sandbox)", errNotThisGeneration, cred.Pid)
}

// pidfdExited reports whether the process pidfd refers to has ended: a pidfd
// polls readable then.
func pidfdExited(pidfd int) bool {
	for {
		n, err := unix.Poll([]unix.PollFd{{Fd: int32(pidfd), Events: unix.POLLIN}}, 0)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		return err != nil || n > 0
	}
}
