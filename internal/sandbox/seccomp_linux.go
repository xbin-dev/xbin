//go:build linux

package sandbox

import (
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/net/bpf"
	"golang.org/x/sys/unix"
)

// The seccomp filters of the sandbox profiles (docs/isolation.md): the
// backends' block-list, the container host's floor, the restricted terminals'
// namespace filter. The terminals' own guard, which freezes their mount
// table, is termguard_linux.go.

// seccomp_data field offsets (linux/seccomp.h): nr@0, arch@4, args[0..5]@16+8n.
// The mount(2) flags argument is args[3], whose low 32 bits sit at offset 40
// (little-endian) — enough for MS_MOVE.
const (
	scOffNR         = 0
	scOffArch       = 4
	scOffArg0       = 16       // args[0] low word — clone/unshare flags
	scOffMountFlags = 16 + 3*8 // args[3] low word — mount(2) flags
)

// nsCreateFlags are the clone/unshare flag bits that create a new user or mount
// namespace — the routes a shell with dropped caps could use to `unshare -Ur`
// into a fresh userns and regain CAP_SYS_ADMIN, or open a private mount tree.
// Both fit the low 32 bits, so a register-arg filter can test them race-free.
const nsCreateFlags = uint32(unix.CLONE_NEWUSER | unix.CLONE_NEWNS)

// retErrnoEPERM is SECCOMP_RET_ERRNO with EPERM in the data bits — deny the
// call but let the shell live (a KILL would nuke the terminal on a stray
// `fusermount`/`umount`).
const retErrnoEPERM = uint32(unix.SECCOMP_RET_ERRNO | (uint32(unix.EPERM) & unix.SECCOMP_RET_DATA))

// retErrnoENOSYS denies a call as "not implemented" — used for clone3, whose
// flags live in a memory struct the filter can't dereference. ENOSYS makes
// glibc fall back to clone(2), whose flags ARE a register we can filter; EPERM
// would be wrong (glibc treats it as fatal and aborts pthread_create/
// posix_spawn → breaks apt — the Docker moby#42680 lesson). See restrictNSProgram.
const retErrnoENOSYS = uint32(unix.SECCOMP_RET_ERRNO | (uint32(unix.ENOSYS) & unix.SECCOMP_RET_DATA))

// nativeAuditArch is the AUDIT_ARCH_* token for the running architecture, or
// (0,false) if we don't have a syscall table for it — in which case the guard
// is skipped rather than risk a wrong filter (the masks still give hygiene).
func nativeAuditArch() (uint32, bool) {
	switch runtime.GOARCH {
	case "amd64":
		return uint32(unix.AUDIT_ARCH_X86_64), true
	case "arm64":
		return uint32(unix.AUDIT_ARCH_AARCH64), true
	default:
		return 0, false
	}
}

// x32SyscallBit marks a call made through amd64's x32 ABI: the same
// audit architecture as a native call, another table of numbers
// (__X32_SYSCALL_BIT). A filter that compares numbers has to answer it
// before anything else, or every comparison below is walked past on a kernel
// built with that ABI. No arm64 number carries the bit.
const x32SyscallBit = 0x40000000

// scNoX32 appends: a call through the x32 ABI is "not implemented".
func scNoX32(p []bpf.Instruction) []bpf.Instruction {
	return append(p,
		bpf.JumpIf{Cond: bpf.JumpGreaterOrEqual, Val: x32SyscallBit, SkipFalse: 1},
		bpf.RetConstant{Val: retErrnoENOSYS})
}

// denyProgram builds a classic-BPF seccomp program: EPERM every syscall in
// deny, everything else allowed. A syscall on any *other* arch (e.g. the
// i386 compat ABI on amd64, whose numbers differ) is killed and one through
// the x32 ABI is ENOSYS, so the block can't be bypassed through a different
// ABI. Kept separate from installation so it can be exercised in a userspace
// BPF VM (seccomp_test.go) without a real sandbox.
func denyProgram(arch uint32, deny []uint32) []bpf.Instruction {
	p := scAnswer(scNoX32(scHead(arch)), retErrnoEPERM, deny...)
	return append(p, bpf.RetConstant{Val: uint32(unix.SECCOMP_RET_ALLOW)})
}

// backendProgram is denyProgram for whatever runs under the backends' list
// and isn't a network provider's: a tile's backend, xbind's own confined
// tools, the host's side of a VM. It refuses three more of the kernel's
// interfaces (docs/isolation.md, "Kernel interfaces closed to a backend"):
//
//	EAFNOSUPPORT   a socket of the kernel's ciphers (scNoCiphers)
//	EPERM          clone and unshare into a user namespace (scNoUserNS)
//	ENOSYS         clone3; io_uring_setup, io_uring_enter, io_uring_register
//
// setns, the other way into a user namespace, is in the list for all of them.
func backendProgram(arch uint32, deny []uint32) []bpf.Instruction {
	p := scNoUserNS(scNoCiphers(scNoX32(scHead(arch))))
	p = scAnswer(p, retErrnoENOSYS, ioUringCalls()...)
	p = scAnswer(p, retErrnoEPERM, deny...)
	return append(p, bpf.RetConstant{Val: uint32(unix.SECCOMP_RET_ALLOW)})
}

// ioUringCalls are refused as a kernel without io_uring refuses them: what has
// another way takes it then.
func ioUringCalls() []uint32 {
	return []uint32{uint32(unix.SYS_IO_URING_SETUP), uint32(unix.SYS_IO_URING_ENTER), uint32(unix.SYS_IO_URING_REGISTER)}
}

// scNoUserNS appends: no user namespace of its own, in which a program would
// be root again. clone3's flags are in memory, where no filter looks, so it is
// "not implemented" and the C library takes clone, whose flags are an argument
// (why not EPERM: retErrnoENOSYS). Other namespaces need a capability that
// nobody under this filter has.
func scNoUserNS(p []bpf.Instruction) []bpf.Instruction {
	flags := []bpf.Instruction{
		scArg(0),
		bpf.JumpIf{Cond: bpf.JumpBitsSet, Val: uint32(unix.CLONE_NEWUSER), SkipFalse: 1},
		bpf.RetConstant{Val: retErrnoEPERM},
		bpf.RetConstant{Val: uint32(unix.SECCOMP_RET_ALLOW)},
	}
	p = scCall(scCall(p, unix.SYS_CLONE, flags...), unix.SYS_UNSHARE, flags...)
	return scAnswer(p, retErrnoENOSYS, uint32(unix.SYS_CLONE3))
}

// scNoCiphers appends: no socket of the kernel's ciphers (AF_ALG), answered as
// by a kernel without them, and no key for one. On a kernel from before May
// 2026 whoever has such a socket with a key becomes root of the host
// (CVE-2026-31431), and no server needs one: the same ciphers are in its
// language's library.
//
// The key, because socket(2) wasn't the only way to such a socket: from Linux
// 5.19 on io_uring makes one too, where no filter looks. backendProgram refuses
// io_uring as well now; the key stays refused, for a socket that comes another
// way still (one that was opened elsewhere and handed over).
func scNoCiphers(p []bpf.Instruction) []bpf.Instruction {
	allow := bpf.RetConstant{Val: uint32(unix.SECCOMP_RET_ALLOW)}
	p = scCall(p, unix.SYS_SOCKET, scArg(0), // the family
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: uint32(unix.AF_ALG), SkipFalse: 1}, bpf.RetConstant{Val: retErrno(unix.EAFNOSUPPORT)}, allow)
	return scCall(p, unix.SYS_SETSOCKOPT, scArg(1), // the level
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: uint32(unix.SOL_ALG), SkipFalse: 1}, bpf.RetConstant{Val: retErrno(unix.ENOPROTOOPT)}, allow)
}

// scCall appends: a call of number nr is answered by body, all of whose ways
// end in an answer. The accumulator holds the number, and holds it behind
// this. What is answered by an argument stands before the list: the kernel
// remembers a filter's answer for the other calls (Linux 5.11), and runs
// through it for these.
func scCall(p []bpf.Instruction, nr uint32, body ...bpf.Instruction) []bpf.Instruction {
	return append(append(p, bpf.JumpIf{Cond: bpf.JumpEqual, Val: nr, SkipFalse: uint8(len(body))}), body...)
}

// scArg loads an argument's low word, all the kernel reads of an int.
func scArg(n uint32) bpf.Instruction { return bpf.LoadAbsolute{Off: scOffArg0 + 8*n, Size: 4} }

// restrictNSProgram (restricted terminals) blocks creation of new USER and
// MOUNT namespaces, so a shell whose CAP_SYS_ADMIN/CAP_SYS_RESOURCE were dropped
// can't `unshare -Ur` into a fresh userns and regain them (nor open a private
// mount tree to peel its masks). This is the belt-and-suspenders layer under the
// *primary* defense — the userns ucount knobs set to 0 (plans/DECISIONS.md D18),
// which block creation in-kernel regardless of ABI — and also covers kernels
// where the ucount write didn't take.
//
//   - clone / unshare: EPERM iff args[0] carries CLONE_NEWUSER|CLONE_NEWNS
//     (a register arg, so this test is race-free, unlike clone3's memory flags).
//   - clone3: ENOSYS unconditionally → glibc retries with the filterable clone().
//   - setns: EPERM (entering a foreign ns; needs an fd + caps anyway).
//   - everything else — incl. plain fork and thread-clone without those flags —
//     is allowed, so normal programs and apt/dpkg are unaffected.
//
// A foreign-ABI call is killed (as the other guards do); the primary ucount knob
// is ABI-independent, so any exotic-ABI gap here is still covered there.
func restrictNSProgram(arch uint32) []bpf.Instruction {
	const (
		iFlag   = 11 // flags-check block
		iEPERM  = 14 // deny (has ns flags, or setns)
		iAllow2 = 15 // allow (flags-check fall-through)
		iENOSYS = 16 // clone3
	)
	jmp := func(from, to int) uint8 { return uint8(to - from - 1) }
	return append(scNoX32(scHead(arch)), // 0–3 the head, 4–5 the x32 answer
		/* 6  */ bpf.JumpIf{Cond: bpf.JumpEqual, Val: uint32(unix.SYS_CLONE3), SkipTrue: jmp(6, iENOSYS)},
		/* 7  */ bpf.JumpIf{Cond: bpf.JumpEqual, Val: uint32(unix.SYS_CLONE), SkipTrue: jmp(7, iFlag)},
		/* 8  */ bpf.JumpIf{Cond: bpf.JumpEqual, Val: uint32(unix.SYS_UNSHARE), SkipTrue: jmp(8, iFlag)},
		/* 9  */ bpf.JumpIf{Cond: bpf.JumpEqual, Val: uint32(unix.SYS_SETNS), SkipTrue: jmp(9, iEPERM)},
		/* 10 */ bpf.RetConstant{Val: uint32(unix.SECCOMP_RET_ALLOW)}, // default: allow
		/* 11 */ bpf.LoadAbsolute{Off: scOffArg0, Size: 4}, // iFlag: load clone/unshare flags
		/* 12 */ bpf.ALUOpConstant{Op: bpf.ALUOpAnd, Val: nsCreateFlags},
		/* 13 */ bpf.JumpIf{Cond: bpf.JumpEqual, Val: 0, SkipTrue: jmp(13, iAllow2)}, // no ns flags → allow
		/* 14 */ bpf.RetConstant{Val: retErrnoEPERM}, // iEPERM
		/* 15 */ bpf.RetConstant{Val: uint32(unix.SECCOMP_RET_ALLOW)}, // iAllow2
		/* 16 */ bpf.RetConstant{Val: retErrnoENOSYS}, // iENOSYS
	)
}

// backendDeny is the block-list for tile backends: privileged / system-damaging
// syscalls no element server needs (mount family, module/kexec/reboot, device
// nodes, ptrace, bpf, keyrings, time/quota/accounting). Defense in depth on top
// of the dropped capabilities — a buggy or wedged tile can't reach past its own
// process. All present on the arches nativeAuditArch supports.
func backendDeny() []uint32 {
	return []uint32{
		uint32(unix.SYS_MOUNT), uint32(unix.SYS_UMOUNT2), uint32(unix.SYS_MOVE_MOUNT),
		uint32(unix.SYS_OPEN_TREE), uint32(unix.SYS_FSOPEN), uint32(unix.SYS_FSMOUNT),
		uint32(unix.SYS_FSCONFIG), uint32(unix.SYS_FSPICK), uint32(unix.SYS_PIVOT_ROOT),
		uint32(unix.SYS_MOUNT_SETATTR), uint32(unix.SYS_OPEN_TREE_ATTR), uint32(unix.SYS_OPEN_BY_HANDLE_AT),
		uint32(unix.SYS_CHROOT), uint32(unix.SYS_SETNS),
		uint32(unix.SYS_INIT_MODULE), uint32(unix.SYS_FINIT_MODULE), uint32(unix.SYS_DELETE_MODULE),
		uint32(unix.SYS_KEXEC_LOAD), uint32(unix.SYS_KEXEC_FILE_LOAD), uint32(unix.SYS_REBOOT),
		uint32(unix.SYS_SWAPON), uint32(unix.SYS_SWAPOFF), uint32(unix.SYS_MKNODAT),
		uint32(unix.SYS_PTRACE), uint32(unix.SYS_BPF), uint32(unix.SYS_PERF_EVENT_OPEN),
		uint32(unix.SYS_KEYCTL), uint32(unix.SYS_ADD_KEY), uint32(unix.SYS_REQUEST_KEY),
		uint32(unix.SYS_ACCT), uint32(unix.SYS_QUOTACTL),
		uint32(unix.SYS_SETTIMEOFDAY), uint32(unix.SYS_ADJTIMEX), uint32(unix.SYS_CLOCK_SETTIME),
	}
}

// containerDeny is the MINIMAL seccomp floor for a container-host tile
// (cap:containers): only syscalls that damage the host/kernel and that a
// rootless userns can't otherwise reach — module (un)loading, kexec, reboot,
// swap, time/accounting. Everything a container runtime needs — the mount
// family, pivot_root, setns, mknod, ptrace/bpf (both userns/pidns-contained) —
// stays allowed, because this filter is INHERITED by every container the tile
// spawns and podman applies its own per-container profile on top. Keeping it
// tight-but-minimal is deliberate: a wider block-list here would silently
// break tools inside the dev containers (strace, gdb, mount, unshare).
func containerDeny() []uint32 {
	return []uint32{
		uint32(unix.SYS_INIT_MODULE), uint32(unix.SYS_FINIT_MODULE), uint32(unix.SYS_DELETE_MODULE),
		uint32(unix.SYS_KEXEC_LOAD), uint32(unix.SYS_KEXEC_FILE_LOAD), uint32(unix.SYS_REBOOT),
		uint32(unix.SYS_SWAPON), uint32(unix.SYS_SWAPOFF),
		uint32(unix.SYS_ACCT), uint32(unix.SYS_SETTIMEOFDAY),
		uint32(unix.SYS_ADJTIMEX), uint32(unix.SYS_CLOCK_SETTIME),
	}
}

// installRestrictNamespaces / installBackendSeccomp / installContainerSeccomp
// install the respective filter on the calling thread (inherited across
// execve). Require no_new_privs (init sets it). No-op on architectures
// without a known syscall table.
func installRestrictNamespaces() error { return installFilter(restrictNSProgram) }

// installBackendSeccomp: a network provider keeps what backendProgram refuses
// beyond the list (the kernel's ciphers, io_uring, user namespaces), since an
// admin gave it more than others have.
func installBackendSeccomp(provider bool) error {
	program := backendProgram
	if provider {
		program = denyProgram
	}
	return installFilter(func(arch uint32) []bpf.Instruction { return program(arch, backendDeny()) })
}
func installContainerSeccomp() error {
	return installFilter(func(arch uint32) []bpf.Instruction { return denyProgram(arch, containerDeny()) })
}

func installFilter(build func(arch uint32) []bpf.Instruction) error {
	arch, ok := nativeAuditArch()
	if !ok {
		return nil
	}
	raw, err := bpf.Assemble(build(arch))
	if err != nil {
		return fmt.Errorf("assemble seccomp: %w", err)
	}
	filter := make([]unix.SockFilter, len(raw))
	for i, ins := range raw {
		filter[i] = unix.SockFilter{Code: ins.Op, Jt: ins.Jt, Jf: ins.Jf, K: ins.K}
	}
	prog := &unix.SockFprog{Len: uint16(len(filter)), Filter: &filter[0]}
	// The system call itself, not unix.Prctl: a pointer made a uintptr stays
	// where the kernel will look for it only in the call that takes it (a
	// Go function in between is somewhere the runtime may move the stack
	// prog is on — internal/pty says what that did to terminals).
	if _, _, errno := unix.Syscall6(unix.SYS_PRCTL, unix.PR_SET_SECCOMP, unix.SECCOMP_MODE_FILTER, uintptr(unsafe.Pointer(prog)), 0, 0, 0); errno != 0 {
		return fmt.Errorf("PR_SET_SECCOMP: %w", errno)
	}
	return nil
}

// dropAllCaps makes a backend truly unprivileged: it drops every capability
// from the bounding set (so none can be regained across execve) and clears the
// effective/permitted/inheritable sets. A tile backend needs no capabilities
// (it serves on a socket as its own uid), so this is pure hardening. The
// bounding drops run first, while CAP_SETPCAP is still held.
func dropAllCaps() error {
	for c := 0; c <= unix.CAP_LAST_CAP; c++ {
		_ = unix.Prctl(unix.PR_CAPBSET_DROP, uintptr(c), 0, 0, 0)
	}
	hdr := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3, Pid: 0}
	var data [2]unix.CapUserData // all zero: no eff/perm/inh
	if err := unix.Capset(&hdr, &data[0]); err != nil {
		return fmt.Errorf("capset(clear): %w", err)
	}
	return nil
}

// aptSafeCaps is the capability keep-set for a restricted terminal: the file /
// ownership caps dpkg needs to unpack packages as root, and nothing that grants
// mount, namespace, module, trace, or resource-limit power. So `apt install`
// keeps working while the shell can't reach past its own files. Notably absent:
// CAP_SYS_ADMIN (mount/namespaces) and CAP_SYS_RESOURCE (which would let the
// shell raise the userns ucount limit back — see setUserNSLimits / D18).
func aptSafeCaps() []int {
	return []int{
		unix.CAP_CHOWN, unix.CAP_DAC_OVERRIDE, unix.CAP_DAC_READ_SEARCH,
		unix.CAP_FOWNER, unix.CAP_FSETID, unix.CAP_MKNOD, unix.CAP_SETFCAP,
		unix.CAP_SETGID, unix.CAP_SETUID, unix.CAP_SYS_CHROOT,
		unix.CAP_KILL, unix.CAP_NET_BIND_SERVICE,
	}
}

// netProviderCaps is the keep-set for a net-provider tile backend
// (Spec.NetAdmin — an admin-granted cap:net-admin): the network-administration
// capabilities a router/firewall tile needs to set up its dataplane inside its
// own netns — CAP_NET_ADMIN (routing tables, `ip rule`/`ip route`, the
// per-netns net sysctls like ip_forward), CAP_NET_RAW (AF_PACKET sockets for
// packet inspection/injection), and CAP_NET_BIND_SERVICE (low ports). Nothing
// else — no mount, namespace, module, or resource-limit power (the backend
// seccomp block-list still applies on top). See plans/interfaces.md,
// DECISIONS D18a.
func netProviderCaps() []int {
	return []int{unix.CAP_NET_ADMIN, unix.CAP_NET_RAW, unix.CAP_NET_BIND_SERVICE}
}

// dropCapsExcept drops every capability except keep from the bounding set (so
// none can be regained across execve) and sets the effective/permitted/
// inheritable sets to exactly keep. Because a restricted terminal runs as uid 0
// in its userns, the kept caps that remain in the bounding set are what the
// exec'd shell receives (the euid-0 execve rule). One-way: the caller must have
// already used any cap it's dropping — in particular it must write the userns
// ucount limits (needs CAP_SYS_RESOURCE) *before* calling this.
func dropCapsExcept(keep []int) error {
	keepSet := make(map[int]bool, len(keep))
	for _, c := range keep {
		keepSet[c] = true
	}
	// Bounding-set drops need CAP_SETPCAP, still held in effective here.
	for c := 0; c <= unix.CAP_LAST_CAP; c++ {
		if !keepSet[c] {
			_ = unix.Prctl(unix.PR_CAPBSET_DROP, uintptr(c), 0, 0, 0)
		}
	}
	hdr := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3, Pid: 0}
	var data [2]unix.CapUserData
	for _, c := range keep {
		data[c>>5].Effective |= 1 << (uint(c) & 31)
		data[c>>5].Permitted |= 1 << (uint(c) & 31)
		data[c>>5].Inheritable |= 1 << (uint(c) & 31)
	}
	if err := unix.Capset(&hdr, &data[0]); err != nil {
		return fmt.Errorf("capset(keep): %w", err)
	}
	return nil
}
