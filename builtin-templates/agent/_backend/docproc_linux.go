package main

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/net/bpf"
	"golang.org/x/sys/unix"
)

// sealDocProc takes from this process whatever a reader of one document has
// no use for (docproc.go), for good: its open files but those it talks
// over, more memory and processor time than its limits, and every system
// call but those a program needs to compute and to answer. A tile's own
// sandbox is around it all the same. It answers what it couldn't give up (""
// nothing): a kernel without filters is no reason not to read, since what
// reads is memory-safe code in the tile's sandbox. filter: whether it gives
// up the calls (docproc_fit.go).
func sealDocProc(mem uint64, filter bool) string {
	var left []string
	failed := func(what string, err error) {
		if err != nil {
			left = append(left, what+": "+err.Error())
		}
	}
	// Memory short in the whole tile: this process goes first.
	if f, err := os.OpenFile("/proc/self/oom_score_adj", os.O_WRONLY, 0); err == nil {
		_, _ = f.WriteString("1000")
		f.Close()
	}
	closeInherited()
	for _, l := range []struct {
		name string
		what int
		most uint64
	}{
		{"memory", unix.RLIMIT_DATA, mem + docProcStacks}, {"processor time", unix.RLIMIT_CPU, docProcCPU}, {"files' size", unix.RLIMIT_FSIZE, 0},
		{"core", unix.RLIMIT_CORE, 0}, {"open files", unix.RLIMIT_NOFILE, 64}, {"locked memory", unix.RLIMIT_MEMLOCK, 0},
	} {
		var is unix.Rlimit
		failed(l.name, unix.Getrlimit(l.what, &is))
		most := min(l.most, is.Max) // (a lower one may be there already)
		failed(l.name, unix.Setrlimit(l.what, &unix.Rlimit{Cur: most, Max: most}))
	}
	if filter {
		failed("filter", filterDocProc())
	}
	return strings.Join(left, "; ")
}

func filterDocProc() error {
	arch := map[string]uint32{"amd64": unix.AUDIT_ARCH_X86_64, "arm64": unix.AUDIT_ARCH_AARCH64}[runtime.GOARCH]
	if arch == 0 {
		return unix.ENOTSUP
	}
	raw, err := bpf.Assemble(docProcFilter(arch, uint32(os.Getpid())))
	if err != nil {
		return err
	}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return err
	}
	prog := make([]unix.SockFilter, len(raw))
	for i, in := range raw {
		prog[i] = unix.SockFilter{Code: in.Op, Jt: in.Jt, Jf: in.Jf, K: in.K}
	}
	f := &unix.SockFprog{Len: uint16(len(prog)), Filter: &prog[0]}
	// every thread of the process, those the runtime has started too
	left, _, e := unix.Syscall(unix.SYS_SECCOMP, unix.SECCOMP_SET_MODE_FILTER, unix.SECCOMP_FILTER_FLAG_TSYNC, uintptr(unsafe.Pointer(f)))
	switch {
	case e != 0:
		return e
	case left != 0: // a thread it couldn't be put on
		return unix.EAGAIN
	}
	return nil
}

// closeInherited closes what came with the process beside its pipes:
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
		fd, err := strconv.Atoi(n)
		if err != nil || fd <= docProcOut {
			continue
		}
		if to, err := os.Readlink("/proc/self/fd/" + n); err == nil && !strings.HasPrefix(to, "anon_inode:") {
			_ = unix.Close(fd)
		}
	}
}

// docProcCalls are the calls that are allowed whatever they are given: to
// read and write what is open, to have memory, threads, locks, clocks and
// signals of its own, and to end. A new kernel's calls are none of them, and
// "there is no such call" is what an older kernel says: Go and C libraries
// know what to do then.
func docProcCalls() []uintptr {
	return []uintptr{
		unix.SYS_READ, unix.SYS_WRITE, unix.SYS_READV, unix.SYS_WRITEV, unix.SYS_PREAD64, unix.SYS_CLOSE, unix.SYS_FSTAT, unix.SYS_LSEEK,
		unix.SYS_MUNMAP, unix.SYS_MADVISE, unix.SYS_MINCORE, unix.SYS_BRK, unix.SYS_MREMAP,
		unix.SYS_RT_SIGACTION, unix.SYS_RT_SIGPROCMASK, unix.SYS_RT_SIGRETURN, unix.SYS_SIGALTSTACK,
		unix.SYS_FUTEX, unix.SYS_GETTID, unix.SYS_GETPID, unix.SYS_SCHED_YIELD, unix.SYS_SCHED_GETAFFINITY, unix.SYS_RSEQ, unix.SYS_SET_ROBUST_LIST,
		unix.SYS_NANOSLEEP, unix.SYS_CLOCK_NANOSLEEP, unix.SYS_CLOCK_GETTIME, unix.SYS_GETTIMEOFDAY, unix.SYS_RESTART_SYSCALL,
		unix.SYS_TIMER_CREATE, unix.SYS_TIMER_SETTIME, unix.SYS_TIMER_DELETE, unix.SYS_SETITIMER,
		unix.SYS_EPOLL_CREATE1, unix.SYS_EPOLL_CTL, unix.SYS_EPOLL_PWAIT, unix.SYS_EPOLL_PWAIT2, unix.SYS_EVENTFD2, unix.SYS_PIPE2,
		unix.SYS_GETRANDOM, unix.SYS_EXIT, unix.SYS_EXIT_GROUP,
	}
}

// docProcFilter allows docProcCalls, and by what they are given: a thread
// but no process, a signal to itself alone, private memory that can't be run
// as code, a look at a descriptor's flags. A call through another ABI ends
// the process.
func docProcFilter(arch, pid uint32) []bpf.Instruction {
	const nr, abi = 0, 4 // offsets into seccomp_data
	arg := func(i uint32) uint32 { return 16 + 8*i }
	yes := bpf.RetConstant{Val: unix.SECCOMP_RET_ALLOW}
	no := bpf.RetConstant{Val: uint32(unix.SECCOMP_RET_ERRNO) | uint32(unix.EPERM)}
	none := bpf.RetConstant{Val: uint32(unix.SECCOMP_RET_ERRNO) | uint32(unix.ENOSYS)}
	is := func(v uint32, skip uint8) bpf.Instruction {
		return bpf.JumpIf{Cond: bpf.JumpEqual, Val: v, SkipTrue: skip}
	}
	has := func(bits uint32, skip uint8) bpf.Instruction {
		return bpf.JumpIf{Cond: bpf.JumpBitsSet, Val: bits, SkipTrue: skip}
	}
	p := []bpf.Instruction{
		bpf.LoadAbsolute{Off: abi, Size: 4},
		is(arch, 1),
		bpf.RetConstant{Val: unix.SECCOMP_RET_KILL_PROCESS},
		bpf.LoadAbsolute{Off: nr, Size: 4},
		bpf.JumpIf{Cond: bpf.JumpGreaterOrEqual, Val: 0x40000000, SkipFalse: 1}, // amd64's x32 calls
		none,
	}
	// when: one call, answered by its argument i
	when := func(call uintptr, i uint32, test ...bpf.Instruction) {
		p = append(p, bpf.JumpIf{Cond: bpf.JumpEqual, Val: uint32(call), SkipFalse: uint8(len(test) + 1)}, bpf.LoadAbsolute{Off: arg(i), Size: 4})
		p = append(p, test...)
	}
	when(unix.SYS_CLONE, 0, has(unix.CLONE_THREAD, 1), no, yes)
	when(unix.SYS_TGKILL, 0, is(pid, 1), no, yes)
	when(unix.SYS_MPROTECT, 2, has(unix.PROT_EXEC, 1), yes, no)
	when(unix.SYS_MMAP, 2, has(unix.PROT_EXEC, 3), bpf.LoadAbsolute{Off: arg(3), Size: 4}, has(unix.MAP_SHARED, 1), yes, no) // (a shared one counts for no limit)
	when(unix.SYS_FCNTL, 1, is(unix.F_GETFL, 4), is(unix.F_SETFL, 3), is(unix.F_GETFD, 2), is(unix.F_DUPFD_CLOEXEC, 1), no, yes)
	when(unix.SYS_PRCTL, 0, is(unix.PR_SET_VMA, 1), no, yes)
	calls := docProcCalls()
	for i, c := range calls {
		p = append(p, is(uint32(c), uint8(len(calls)-i)))
	}
	return append(p, none, yes)
}
