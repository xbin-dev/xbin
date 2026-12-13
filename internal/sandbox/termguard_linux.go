//go:build linux

package sandbox

import (
	"fmt"

	"golang.org/x/net/bpf"
	"golang.org/x/sys/unix"
)

// The terminal guard (docs/isolation.md §Terminal isolation).
//
// A tile terminal's shell is root of the user namespace that owns the
// sandbox's mount namespace, and an admin's keeps CAP_SYS_ADMIN there. The
// mounts the init made are therefore the shell's to change — the kernel
// locks a mount only against a LESS privileged namespace — and everything
// the terminal's scope rests on is a mount: the read-only bind of the
// workspace, and the empty masks over .xbin, data and the other homes.
//
// The first guard (2026-07) denied the four calls that remove or move a
// mount. That left the calls that show what a mask covers without removing
// it, and the ones that change a mount's flags (found 2026-12-13, after a
// red-team run prompted a second look):
//
//   - mount(MS_BIND) without MS_REC: a bind of the workspace that leaves its
//     child mounts — the masks — behind;
//   - mount("overlay") with the workspace as a lower layer: overlayfs takes a
//     private, non-recursive clone of it;
//   - fsopen/fsconfig/fsmount: the same overlay, never attached anywhere,
//     read through the descriptor;
//   - mount_setattr, mount(MS_REMOUNT|MS_BIND), open_tree_attr: the read-only
//     bind made writable. Together with a peeled bind: the secrets
//     themselves written.
//
// A deny-list of ways to misuse a mount is the wrong shape while the shell
// holds the capability: a terminal needs none of them. So the guard now
// freezes the mount table instead. Of the whole mount family one thing
// stays: mount(2) that only changes propagation (what `unshare -m` does
// before anything else), which neither shows nor changes anything while
// nothing can be mounted.
//
//	EPERM   umount2, move_mount, open_tree, open_tree_attr, mount_setattr,
//	        pivot_root, open_by_handle_at, and mount(2) but a pure
//	        propagation change
//	ENOSYS  fsopen, fsconfig, fsmount, fspick — "not implemented" is what
//	        libmount falls back from
//	ENOSYS  every call numbered above terminalSyscallCeiling: one this build
//	        has never looked at is answered as a kernel without it answers,
//	        so the next mount_setattr is not an open door until someone
//	        reads the release notes. (The x32 numbers, which carry bit 30,
//	        are above it too: a second numbering of the same calls would
//	        walk past every comparison here.)
//
// open_by_handle_at is here because a file handle names an inode, not a
// path: it opens what a mask covers from any descriptor on the same
// filesystem, and the handle of a file one cannot reach is a number to
// guess.
//
// The SURFACE part (Spec.WideSurface leaves it out) is not about the masks:
// it takes away kernel interfaces a terminal has no use for and that account
// for most of the kernel bugs reachable from a user namespace.
//
//	ENOSYS         io_uring_setup, io_uring_enter, io_uring_register
//	EAFNOSUPPORT   socket() of a family other than unix, inet, inet6, netlink
//	EPROTONOSUPPORT socket(AF_NETLINK) for netfilter and xfrm
//
// A VM sandbox is not under it: its workload has a kernel of its own.

// terminalSyscallCeiling is the highest system-call number that has been
// read for what it does to a terminal's mounts: fchroot, 472 (the generic
// table, shared by amd64 and arm64 from 424 up; Linux 7.2). Raise it only
// after reading what the calls between do.
const terminalSyscallCeiling = 472

// the netlink protocols a terminal is refused (linux/netlink.h): the packet
// filter, where most user-namespace kernel exploits of 2022–2025 began, and
// IPsec policy.
const (
	netlinkXFRM      = 6
	netlinkNetfilter = 12
)

func retErrno(e unix.Errno) uint32 {
	return uint32(unix.SECCOMP_RET_ERRNO | (uint32(e) & unix.SECCOMP_RET_DATA))
}

// scAnswer appends, for each number: if the call (in the accumulator, and
// still there afterwards) is this one, answer ret.
func scAnswer(p []bpf.Instruction, ret uint32, nrs ...uint32) []bpf.Instruction {
	for _, nr := range nrs {
		p = append(p, bpf.JumpIf{Cond: bpf.JumpEqual, Val: nr, SkipFalse: 1}, bpf.RetConstant{Val: ret})
	}
	return p
}

// scHead is how every filter here starts: another ABI's call is killed (its
// numbers are another table), and the accumulator is left holding the number.
func scHead(arch uint32) []bpf.Instruction {
	return []bpf.Instruction{
		bpf.LoadAbsolute{Off: scOffArch, Size: 4},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: arch, SkipTrue: 1},
		bpf.RetConstant{Val: uint32(unix.SECCOMP_RET_KILL_PROCESS)},
		bpf.LoadAbsolute{Off: scOffNR, Size: 4},
	}
}

// terminalGuardProgram is the terminal guard as a classic-BPF program: the
// mount table frozen, and with surface the kernel interfaces of the package
// comment refused. Kept apart from its installation so a userspace BPF VM
// can run it (termguard_linux_test.go).
func terminalGuardProgram(arch uint32, surface bool) []bpf.Instruction {
	allow := uint32(unix.SECCOMP_RET_ALLOW)
	p := scHead(arch)
	p = append(p,
		bpf.JumpIf{Cond: bpf.JumpGreaterThan, Val: terminalSyscallCeiling, SkipFalse: 1},
		bpf.RetConstant{Val: retErrnoENOSYS})
	p = scAnswer(p, retErrnoEPERM,
		uint32(unix.SYS_UMOUNT2), uint32(unix.SYS_MOVE_MOUNT), uint32(unix.SYS_OPEN_TREE),
		uint32(unix.SYS_OPEN_TREE_ATTR), uint32(unix.SYS_MOUNT_SETATTR), uint32(unix.SYS_PIVOT_ROOT),
		uint32(unix.SYS_OPEN_BY_HANDLE_AT))
	p = scAnswer(p, retErrnoENOSYS,
		uint32(unix.SYS_FSOPEN), uint32(unix.SYS_FSCONFIG), uint32(unix.SYS_FSMOUNT), uint32(unix.SYS_FSPICK))
	if surface {
		p = scAnswer(p, retErrnoENOSYS,
			uint32(unix.SYS_IO_URING_SETUP), uint32(unix.SYS_IO_URING_ENTER), uint32(unix.SYS_IO_URING_REGISTER))
	}
	// mount(2): the kernel reads its flags in this order — remount, bind, a
	// propagation change, move, else a new mount — so "only propagation" has
	// to mean exactly one propagation bit and nothing but MS_REC and
	// MS_SILENT beside it. (The old MS_MGC_VAL in the top half is refused
	// with the rest: nothing has passed it for twenty years.)
	p = append(p,
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: uint32(unix.SYS_MOUNT), SkipFalse: 8},
		bpf.LoadAbsolute{Off: scOffMountFlags, Size: 4},
		bpf.ALUOpConstant{Op: bpf.ALUOpAnd, Val: ^uint32(unix.MS_REC | unix.MS_SILENT)},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: uint32(unix.MS_SHARED), SkipTrue: 4},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: uint32(unix.MS_PRIVATE), SkipTrue: 3},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: uint32(unix.MS_SLAVE), SkipTrue: 2},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: uint32(unix.MS_UNBINDABLE), SkipTrue: 1},
		bpf.RetConstant{Val: retErrnoEPERM},
		bpf.RetConstant{Val: allow},
	)
	if surface {
		// socket(family, type, protocol): the family is an int, so its low
		// word is all the kernel reads too.
		p = append(p,
			bpf.JumpIf{Cond: bpf.JumpEqual, Val: uint32(unix.SYS_SOCKET), SkipFalse: 11},
			bpf.LoadAbsolute{Off: scOffArg0, Size: 4},
			bpf.JumpIf{Cond: bpf.JumpEqual, Val: uint32(unix.AF_UNIX), SkipTrue: 8},
			bpf.JumpIf{Cond: bpf.JumpEqual, Val: uint32(unix.AF_INET), SkipTrue: 7},
			bpf.JumpIf{Cond: bpf.JumpEqual, Val: uint32(unix.AF_INET6), SkipTrue: 6},
			bpf.JumpIf{Cond: bpf.JumpEqual, Val: uint32(unix.AF_NETLINK), SkipTrue: 1},
			bpf.RetConstant{Val: retErrno(unix.EAFNOSUPPORT)},
			bpf.LoadAbsolute{Off: scOffArg0 + 2*8, Size: 4}, // the protocol
			bpf.JumpIf{Cond: bpf.JumpEqual, Val: netlinkNetfilter, SkipTrue: 1},
			bpf.JumpIf{Cond: bpf.JumpEqual, Val: netlinkXFRM, SkipFalse: 1},
			bpf.RetConstant{Val: retErrno(unix.EPROTONOSUPPORT)},
			bpf.RetConstant{Val: allow},
		)
	}
	return append(p, bpf.RetConstant{Val: allow})
}

// installTerminalGuard installs the terminal guard on the calling thread
// (inherited across execve and into every namespace made later). Requires
// no_new_privs. No-op on an architecture without a syscall table here.
func installTerminalGuard(surface bool) error {
	return installFilter(func(arch uint32) []bpf.Instruction { return terminalGuardProgram(arch, surface) })
}

// dropCaps removes caps from the bounding set — so no execve gives them
// back — and from the effective, permitted and inheritable sets, leaving
// every other capability as it is. One-way, and it needs CAP_SETPCAP, which
// the init still holds where this is called.
func dropCaps(caps ...int) error {
	hdr := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3, Pid: 0}
	var data [2]unix.CapUserData
	if err := unix.Capget(&hdr, &data[0]); err != nil {
		return fmt.Errorf("capget: %w", err)
	}
	for _, c := range caps {
		if err := unix.Prctl(unix.PR_CAPBSET_DROP, uintptr(c), 0, 0, 0); err != nil {
			return fmt.Errorf("drop capability %d from the bounding set: %w", c, err)
		}
		bit := uint32(1) << (uint(c) & 31)
		data[c>>5].Effective &^= bit
		data[c>>5].Permitted &^= bit
		data[c>>5].Inheritable &^= bit
	}
	if err := unix.Capset(&hdr, &data[0]); err != nil {
		return fmt.Errorf("capset: %w", err)
	}
	return nil
}

// terminalDropCaps is what an admin's terminal gives up of the full set it
// otherwise keeps: CAP_SYS_PTRACE. The root's fuse-overlayfs is started by
// the init before any guard, in the shell's own pid and user namespace, with
// descriptors on the layer directories — host directories, the upper one
// inside the workspace's .xbin — and no filter. A shell that may trace it,
// or just read /proc/<its pid>/fd, walks from those descriptors to whatever
// the masks cover, and can make it call what the shell itself is refused.
// Same uid, so the kernel's rule is the capability sets: a process may trace
// another in its user namespace when the other's permitted set is within its
// own, or with CAP_SYS_PTRACE there. Without the capability, fuse-overlayfs —
// which holds the full set — is out of the shell's reach, on every kernel
// (where Landlock is enforced it is out of reach a second time: a
// restricted process may not trace one outside its domain). What the shell
// starts has no more than the shell, so gdb and strace on its own children
// work as before; attaching to a process that is not its descendant takes
// the capability where Yama says so, and is refused there now.
func terminalDropCaps() error { return dropCaps(unix.CAP_SYS_PTRACE) }
