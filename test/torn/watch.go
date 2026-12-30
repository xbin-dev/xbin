package main

// syncfs(2) and sync(2) make everything durable, and the kernel doesn't tell a
// FUSE file system about them. A program that relies on one would be judged as
// if it had done nothing. So the recorded program is started with a filter
// (seccomp) that asks us about these two: we note that everything done so far
// is on the disk, and answer in the kernel's place.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// watchArg makes this program one that puts the filter on itself, sends the
// other end of it through a socket, and becomes another program:
//
//	torn watched <socket> <program> <its arguments>...
const watchArg = "watched"

func watched(args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("%s <socket> <program> <arguments>", watchArg)
	}
	sock, err := strconv.Atoi(args[0])
	if err != nil {
		return err
	}
	unix.CloseOnExec(sock)
	runtime.LockOSThread() // the filter is this thread's, and stays with it over the exec
	fd, err := newFilter()
	if err != nil {
		return err
	}
	if err := unix.Sendmsg(sock, []byte{1}, unix.UnixRights(fd), nil, 0); err != nil {
		return err
	}
	return syscall.Exec(args[1], args[1:], os.Environ())
}

// newFilter has every syncfs and sync of this thread, and of what it becomes,
// wait for an answer through the descriptor.
func newFilter() (int, error) {
	const load, equal, ret = unix.BPF_LD | unix.BPF_W | unix.BPF_ABS, unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, unix.BPF_RET | unix.BPF_K
	filter := []unix.SockFilter{
		{Code: load, K: 0}, // the call's number
		{Code: equal, K: unix.SYS_SYNCFS, Jt: 1},
		{Code: equal, K: unix.SYS_SYNC, Jf: 1},
		{Code: ret, K: unix.SECCOMP_RET_USER_NOTIF},
		{Code: ret, K: unix.SECCOMP_RET_ALLOW},
	}
	prog := unix.SockFprog{Len: uint16(len(filter)), Filter: &filter[0]}
	fd, _, errno := unix.Syscall(unix.SYS_SECCOMP, unix.SECCOMP_SET_MODE_FILTER, unix.SECCOMP_FILTER_FLAG_NEW_LISTENER, uintptr(unsafe.Pointer(&prog)))
	if errno != 0 {
		return -1, fmt.Errorf("seccomp: %w", errno)
	}
	unix.CloseOnExec(int(fd))
	return int(fd), nil
}

// watch has cmd run under the filter, and r note its syncs of the file system
// at dir. After cmd was started, or not, started must be called.
func (r *recorder) watch(cmd *exec.Cmd, dir string) (started func(), err error) {
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	ours, theirs := pair[0], os.NewFile(uintptr(pair[1]), "socket")
	cmd.ExtraFiles = append(cmd.ExtraFiles, theirs)
	cmd.Args = append([]string{"/proc/self/exe", watchArg, fmt.Sprint(2 + len(cmd.ExtraFiles)), cmd.Path}, cmd.Args[1:]...)
	cmd.Path = "/proc/self/exe"
	var st unix.Stat_t
	if err := unix.Stat(dir, &st); err != nil {
		return nil, err
	}
	return func() {
		theirs.Close()
		if cmd.Process == nil {
			unix.Close(ours)
			return
		}
		go r.answer(ours, cmd.Process.Pid, st.Dev)
	}, nil
}

// The kernel's struct seccomp_notif and seccomp_notif_resp.
type (
	notif struct {
		id    uint64
		pid   uint32
		flags uint32
		nr    int32
		arch  uint32
		ip    uint64
		args  [6]uint64
	}
	notifAnswer struct {
		id    uint64
		val   int64
		err   int32
		flags uint32
	}
)

// answer serves the watched program pid until it ends. dev is the file system
// that is recorded.
func (r *recorder) answer(sock, pid int, dev uint64) {
	b, oob := make([]byte, 1), make([]byte, unix.CmsgSpace(4))
	_, n, _, _, err := unix.Recvmsg(sock, b, oob, unix.MSG_CMSG_CLOEXEC)
	unix.Close(sock)
	if err != nil || n == 0 {
		return // it ended before; whoever started it says so
	}
	ms, err := unix.ParseSocketControlMessage(oob[:n])
	if err != nil || len(ms) != 1 {
		return
	}
	fds, err := unix.ParseUnixRights(&ms[0])
	if err != nil || len(fds) != 1 {
		return
	}
	fd := fds[0]
	defer unix.Close(fd)
	for {
		p := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		if _, err := unix.Poll(p, -1); err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return
		}
		if p[0].Revents&unix.POLLIN == 0 {
			return // it has ended
		}
		var q notif
		if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.SECCOMP_IOCTL_NOTIF_RECV, uintptr(unsafe.Pointer(&q))); errno != 0 {
			continue // it was killed while it asked
		}
		a := notifAnswer{id: q.id}
		if q.nr == unix.SYS_SYNCFS && !isOn(dev, pid, int(q.args[0])) {
			a.flags = unix.SECCOMP_USER_NOTIF_FLAG_CONTINUE // another file system
		} else {
			r.mu.Lock()
			r.add(op{kind: opSyncAll})
			r.mu.Unlock()
		}
		unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.SECCOMP_IOCTL_NOTIF_SEND, uintptr(unsafe.Pointer(&a)))
	}
}

// isOn: what the process pid has open as fd lies on the file system dev.
func isOn(dev uint64, pid, fd int) bool {
	p, err := unix.PidfdOpen(pid, 0)
	if err != nil {
		return false
	}
	defer unix.Close(p)
	f, err := unix.PidfdGetfd(p, fd, 0)
	if err != nil {
		return false
	}
	defer unix.Close(f)
	var st unix.Stat_t
	return unix.Fstat(f, &st) == nil && st.Dev == dev
}
