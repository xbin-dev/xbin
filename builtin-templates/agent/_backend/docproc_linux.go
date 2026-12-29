package main

import (
	"os"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/net/bpf"
	"golang.org/x/sys/unix"
)

// sealDocProc takes from this process whatever a reader of one document has
// no use for (docproc.go), for good: its open files but the three it talks
// over, more memory and processor time than its limits, and the system calls
// through which a program reaches anything outside itself. A tile's own
// sandbox is around it all the same. It answers why it couldn't ("" it did):
// a kernel without filters is no reason not to read, since what reads is
// memory-safe code in the tile's sandbox.
func sealDocProc() string {
	// Memory short in the whole tile: this process goes first.
	if f, err := os.OpenFile("/proc/self/oom_score_adj", os.O_WRONLY, 0); err == nil {
		_, _ = f.WriteString("1000")
		f.Close()
	}
	closeInherited()
	for what, most := range map[int]uint64{
		unix.RLIMIT_DATA: docProcMem, unix.RLIMIT_CPU: docProcCPU, unix.RLIMIT_FSIZE: 0,
		unix.RLIMIT_CORE: 0, unix.RLIMIT_NOFILE: 64, unix.RLIMIT_MEMLOCK: 0,
	} {
		if err := unix.Setrlimit(what, &unix.Rlimit{Cur: most, Max: most}); err != nil {
			return "a limit isn't taken: " + err.Error()
		}
	}
	arch := map[string]uint32{"amd64": unix.AUDIT_ARCH_X86_64, "arm64": unix.AUDIT_ARCH_AARCH64}[runtime.GOARCH]
	if arch == 0 {
		return "no filter for " + runtime.GOARCH
	}
	raw, err := bpf.Assemble(docProcFilter(arch, uint32(os.Getpid())))
	if err != nil {
		return err.Error()
	}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return "no_new_privs: " + err.Error()
	}
	prog := make([]unix.SockFilter, len(raw))
	for i, in := range raw {
		prog[i] = unix.SockFilter{Code: in.Op, Jt: in.Jt, Jf: in.Jf, K: in.K}
	}
	f := &unix.SockFprog{Len: uint16(len(prog)), Filter: &prog[0]}
	// every thread of the process, those the runtime has started too
	if left, _, e := unix.Syscall(unix.SYS_SECCOMP, unix.SECCOMP_SET_MODE_FILTER, unix.SECCOMP_FILTER_FLAG_TSYNC, uintptr(unsafe.Pointer(f))); e != 0 {
		return "seccomp: " + e.Error()
	} else if left != 0 {
		return "seccomp: a thread was left out"
	}
	return ""
}

// closeInherited closes what came with the process beside its three pipes:
// this backend opens everything close-on-exec, and so should whatever it
// loads. The runtime's own (its poller) stay.
func closeInherited() {
	d, err := os.Open("/proc/self/fd")
	if err != nil {
		return
	}
	names, _ := d.Readdirnames(-1)
	d.Close()
	for _, n := range names {
		fd := 0
		for _, c := range n {
			fd = fd*10 + int(c-'0')
		}
		if to, err := os.Readlink("/proc/self/fd/" + n); fd > 2 && err == nil && !strings.HasPrefix(to, "anon_inode:") {
			_ = unix.Close(fd)
		}
	}
}

// docProcFilter refuses the calls of docProcDeny, every new process (a
// thread is one of its own), a signal to anybody else and memory that could
// be run as code. What a call of another ABI would be is not looked up: it
// ends the process.
func docProcFilter(arch, pid uint32) []bpf.Instruction {
	const nr, abi, arg0, arg2 = 0, 4, 16, 16 + 2*8 // offsets into seccomp_data (each argument's low half)
	no := bpf.RetConstant{Val: uint32(unix.SECCOMP_RET_ERRNO) | uint32(unix.EPERM)}
	yes := bpf.RetConstant{Val: unix.SECCOMP_RET_ALLOW}
	p := []bpf.Instruction{
		bpf.LoadAbsolute{Off: abi, Size: 4},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: arch, SkipTrue: 1},
		bpf.RetConstant{Val: unix.SECCOMP_RET_KILL_PROCESS},
		bpf.LoadAbsolute{Off: nr, Size: 4},
		bpf.JumpIf{Cond: bpf.JumpGreaterOrEqual, Val: 0x40000000, SkipFalse: 1}, // amd64's x32 calls
		no,
	}
	// a call that is allowed by its argument alone: load it, look, answer
	when := func(call uintptr, off uint32, test ...bpf.Instruction) {
		p = append(p, bpf.JumpIf{Cond: bpf.JumpEqual, Val: uint32(call), SkipFalse: uint8(len(test) + 1)}, bpf.LoadAbsolute{Off: off, Size: 4})
		p = append(p, test...)
	}
	// clone3's argument is in memory, where no filter looks: "there is no such
	// call" makes a C library take clone, whose argument is seen
	p = append(p, bpf.JumpIf{Cond: bpf.JumpEqual, Val: unix.SYS_CLONE3, SkipFalse: 1}, bpf.RetConstant{Val: uint32(unix.SECCOMP_RET_ERRNO) | uint32(unix.ENOSYS)})
	when(unix.SYS_CLONE, arg0, bpf.JumpIf{Cond: bpf.JumpBitsSet, Val: unix.CLONE_THREAD, SkipFalse: 1}, yes, no)
	when(unix.SYS_TGKILL, arg0, bpf.JumpIf{Cond: bpf.JumpEqual, Val: pid, SkipFalse: 1}, yes, no)
	when(unix.SYS_MMAP, arg2, bpf.JumpIf{Cond: bpf.JumpBitsSet, Val: unix.PROT_EXEC, SkipTrue: 1}, yes, no)
	when(unix.SYS_MPROTECT, arg2, bpf.JumpIf{Cond: bpf.JumpBitsSet, Val: unix.PROT_EXEC, SkipTrue: 1}, yes, no)
	deny := append(docProcDeny(), docProcDenyArch()...)
	for i, c := range deny {
		p = append(p, bpf.JumpIf{Cond: bpf.JumpEqual, Val: uint32(c), SkipTrue: uint8(len(deny) - i)})
	}
	return append(p, yes, no)
}

// docProcDeny: the calls that open, change or name a file, talk to anybody,
// start or steer a program, or set up another way to do so. (Those only some
// machines have are docProcDenyArch's.)
func docProcDeny() []uintptr {
	return []uintptr{
		unix.SYS_OPENAT, unix.SYS_OPENAT2, unix.SYS_OPEN_BY_HANDLE_AT, unix.SYS_NAME_TO_HANDLE_AT, unix.SYS_OPEN_TREE,
		unix.SYS_UNLINKAT, unix.SYS_RENAMEAT, unix.SYS_RENAMEAT2, unix.SYS_LINKAT, unix.SYS_SYMLINKAT, unix.SYS_MKDIRAT, unix.SYS_MKNODAT,
		unix.SYS_FCHMOD, unix.SYS_FCHMODAT, unix.SYS_FCHMODAT2, unix.SYS_FCHOWN, unix.SYS_FCHOWNAT, unix.SYS_TRUNCATE, unix.SYS_FTRUNCATE, unix.SYS_FALLOCATE,
		unix.SYS_UTIMENSAT, unix.SYS_SETXATTR, unix.SYS_LSETXATTR, unix.SYS_FSETXATTR, unix.SYS_CHDIR, unix.SYS_FCHDIR, unix.SYS_CHROOT,
		unix.SYS_READLINKAT, unix.SYS_STATX, unix.SYS_FACCESSAT, unix.SYS_FACCESSAT2, unix.SYS_GETDENTS64,
		unix.SYS_INOTIFY_INIT1, unix.SYS_FANOTIFY_INIT, unix.SYS_MEMFD_CREATE, unix.SYS_MEMFD_SECRET,
		unix.SYS_SOCKET, unix.SYS_SOCKETPAIR, unix.SYS_CONNECT, unix.SYS_BIND, unix.SYS_LISTEN, unix.SYS_ACCEPT, unix.SYS_ACCEPT4,
		unix.SYS_SENDTO, unix.SYS_SENDMSG, unix.SYS_SENDMMSG, unix.SYS_RECVMSG, unix.SYS_RECVMMSG,
		unix.SYS_EXECVE, unix.SYS_EXECVEAT, unix.SYS_UNSHARE, unix.SYS_SETNS, unix.SYS_PTRACE,
		unix.SYS_PROCESS_VM_READV, unix.SYS_PROCESS_VM_WRITEV, unix.SYS_PIDFD_OPEN, unix.SYS_PIDFD_GETFD, unix.SYS_PIDFD_SEND_SIGNAL,
		unix.SYS_KILL, unix.SYS_TKILL, unix.SYS_RT_SIGQUEUEINFO, unix.SYS_RT_TGSIGQUEUEINFO, unix.SYS_KCMP,
		unix.SYS_IO_URING_SETUP, unix.SYS_IO_URING_ENTER, unix.SYS_IO_URING_REGISTER, unix.SYS_IO_SETUP,
		unix.SYS_BPF, unix.SYS_PERF_EVENT_OPEN, unix.SYS_USERFAULTFD, unix.SYS_KEYCTL, unix.SYS_ADD_KEY, unix.SYS_REQUEST_KEY,
		unix.SYS_SHMGET, unix.SYS_SHMAT, unix.SYS_MSGGET, unix.SYS_SEMGET, unix.SYS_MQ_OPEN,
		unix.SYS_MOUNT, unix.SYS_UMOUNT2, unix.SYS_PIVOT_ROOT, unix.SYS_MOVE_MOUNT, unix.SYS_FSOPEN, unix.SYS_FSMOUNT, unix.SYS_MOUNT_SETATTR,
		unix.SYS_PKEY_MPROTECT, unix.SYS_PERSONALITY, unix.SYS_PRLIMIT64, unix.SYS_SETRLIMIT, unix.SYS_IOCTL,
	}
}
