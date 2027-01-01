//go:build linux

package sandbox

import (
	"encoding/binary"
	"runtime"
	"testing"

	"golang.org/x/net/bpf"
	"golang.org/x/sys/unix"
)

// seccompCall is a synthetic seccomp_data record with its six arguments
// (written as seccompData writes them, and for its reason).
func seccompCall(nr uint32, arch uint32, args ...uint64) []byte {
	b := make([]byte, 64)
	binary.BigEndian.PutUint32(b[0:], nr)
	binary.BigEndian.PutUint32(b[4:], arch)
	for i, a := range args {
		binary.BigEndian.PutUint32(b[scOffArg0+8*i:], uint32(a))
		binary.BigEndian.PutUint32(b[scOffArg0+8*i+4:], uint32(a>>32))
	}
	return b
}

// TestTerminalGuardProgram pins what the terminal guard answers, call by
// call, in a userspace BPF VM: the mount table is frozen whatever the
// surface part says, and the surface part is the io_uring calls and the
// socket families alone.
func TestTerminalGuardProgram(t *testing.T) {
	arch, ok := nativeAuditArch()
	if !ok {
		t.Skipf("no audit arch for GOARCH=%s", runtime.GOARCH)
	}
	allow, eperm, enosys := uint32(unix.SECCOMP_RET_ALLOW), retErrnoEPERM, retErrnoENOSYS
	eafno, eproto := retErrno(unix.EAFNOSUPPORT), retErrno(unix.EPROTONOSUPPORT)
	mnt := func(flags uint64) []uint64 { return []uint64{0, 0, 0, flags} }

	type call struct {
		name string
		nr   uint32
		args []uint64
		want uint32 // with the surface part
		wide uint32 // without it (0: the same)
	}
	cases := []call{
		// every call that removes, moves, clones or re-flags a mount
		{"umount2", unix.SYS_UMOUNT2, nil, eperm, 0},
		{"move_mount", unix.SYS_MOVE_MOUNT, nil, eperm, 0},
		{"open_tree", unix.SYS_OPEN_TREE, nil, eperm, 0},
		{"open_tree_attr", unix.SYS_OPEN_TREE_ATTR, nil, eperm, 0},
		{"mount_setattr", unix.SYS_MOUNT_SETATTR, nil, eperm, 0},
		{"pivot_root", unix.SYS_PIVOT_ROOT, nil, eperm, 0},
		{"open_by_handle_at", unix.SYS_OPEN_BY_HANDLE_AT, nil, eperm, 0},
		// the new mount API: "not implemented", which libmount falls back from
		{"fsopen", unix.SYS_FSOPEN, nil, enosys, 0},
		{"fsconfig", unix.SYS_FSCONFIG, nil, enosys, 0},
		{"fsmount", unix.SYS_FSMOUNT, nil, enosys, 0},
		{"fspick", unix.SYS_FSPICK, nil, enosys, 0},
		// mount(2): each shape found to show or change what the init mounted
		{"mount: a new filesystem (overlay, tmpfs, fuse)", unix.SYS_MOUNT, mnt(0), eperm, 0},
		{"mount: a bind that is not recursive", unix.SYS_MOUNT, mnt(unix.MS_BIND), eperm, 0},
		{"mount: a recursive bind", unix.SYS_MOUNT, mnt(unix.MS_BIND | unix.MS_REC), eperm, 0},
		{"mount: remount", unix.SYS_MOUNT, mnt(unix.MS_REMOUNT), eperm, 0},
		{"mount: remount of a bind, read-write", unix.SYS_MOUNT, mnt(unix.MS_REMOUNT | unix.MS_BIND | unix.MS_NOSUID | unix.MS_NODEV), eperm, 0},
		{"mount: move", unix.SYS_MOUNT, mnt(unix.MS_MOVE), eperm, 0},
		{"mount: read-only alone", unix.SYS_MOUNT, mnt(unix.MS_RDONLY), eperm, 0},
		// …and a bind or remount dressed as a propagation change is still what
		// the kernel would take it for (it looks at remount and bind first)
		{"mount: bind + private", unix.SYS_MOUNT, mnt(unix.MS_BIND | unix.MS_PRIVATE), eperm, 0},
		{"mount: remount + shared", unix.SYS_MOUNT, mnt(unix.MS_REMOUNT | unix.MS_SHARED), eperm, 0},
		{"mount: move + slave", unix.SYS_MOUNT, mnt(unix.MS_MOVE | unix.MS_SLAVE), eperm, 0},
		{"mount: two propagation types", unix.SYS_MOUNT, mnt(unix.MS_SHARED | unix.MS_PRIVATE), eperm, 0},
		{"mount: the old magic in the top half", unix.SYS_MOUNT, mnt(0xC0ED0000 | unix.MS_PRIVATE), eperm, 0},
		// a pure propagation change is all that is left of the family
		{"mount: make-private", unix.SYS_MOUNT, mnt(unix.MS_PRIVATE), allow, 0},
		{"mount: make-rprivate (unshare -m)", unix.SYS_MOUNT, mnt(unix.MS_REC | unix.MS_PRIVATE), allow, 0},
		{"mount: make-rslave, silent", unix.SYS_MOUNT, mnt(unix.MS_REC | unix.MS_SILENT | unix.MS_SLAVE), allow, 0},
		{"mount: make-shared", unix.SYS_MOUNT, mnt(unix.MS_SHARED), allow, 0},
		{"mount: make-unbindable", unix.SYS_MOUNT, mnt(unix.MS_UNBINDABLE), allow, 0},
		// a call this build has not read, and the x32 numbering of one it has
		{"one past the ceiling", terminalSyscallCeiling + 1, nil, enosys, 0},
		{"x32 mount", x32SyscallBit | unix.SYS_MOUNT, mnt(0), enosys, 0},
		{"x32 read", x32SyscallBit | unix.SYS_READ, nil, enosys, 0},
		{"the ceiling itself", terminalSyscallCeiling, nil, allow, 0},
		// the surface part
		{"io_uring_setup", unix.SYS_IO_URING_SETUP, nil, enosys, allow},
		{"io_uring_enter", unix.SYS_IO_URING_ENTER, nil, enosys, allow},
		{"io_uring_register", unix.SYS_IO_URING_REGISTER, nil, enosys, allow},
		{"socket unix", unix.SYS_SOCKET, []uint64{unix.AF_UNIX, unix.SOCK_STREAM, 0}, allow, 0},
		{"socket inet", unix.SYS_SOCKET, []uint64{unix.AF_INET, unix.SOCK_STREAM, 0}, allow, 0},
		{"socket inet raw (ping)", unix.SYS_SOCKET, []uint64{unix.AF_INET, unix.SOCK_RAW, unix.IPPROTO_ICMP}, allow, 0},
		{"socket inet6", unix.SYS_SOCKET, []uint64{unix.AF_INET6, unix.SOCK_DGRAM, 0}, allow, 0},
		{"socket netlink route (ip, getifaddrs)", unix.SYS_SOCKET, []uint64{unix.AF_NETLINK, unix.SOCK_RAW, unix.NETLINK_ROUTE}, allow, 0},
		{"socket netlink sock_diag (ss)", unix.SYS_SOCKET, []uint64{unix.AF_NETLINK, unix.SOCK_RAW, unix.NETLINK_SOCK_DIAG}, allow, 0},
		{"socket netlink generic", unix.SYS_SOCKET, []uint64{unix.AF_NETLINK, unix.SOCK_RAW, unix.NETLINK_GENERIC}, allow, 0},
		{"socket netlink netfilter", unix.SYS_SOCKET, []uint64{unix.AF_NETLINK, unix.SOCK_RAW, unix.NETLINK_NETFILTER}, eproto, allow},
		{"socket netlink xfrm", unix.SYS_SOCKET, []uint64{unix.AF_NETLINK, unix.SOCK_RAW, unix.NETLINK_XFRM}, eproto, allow},
		{"socket alg", unix.SYS_SOCKET, []uint64{unix.AF_ALG, unix.SOCK_SEQPACKET, 0}, eafno, allow},
		{"socket packet", unix.SYS_SOCKET, []uint64{unix.AF_PACKET, unix.SOCK_RAW, 0}, eafno, allow},
		{"socket rds", unix.SYS_SOCKET, []uint64{unix.AF_RDS, unix.SOCK_SEQPACKET, 0}, eafno, allow},
		{"socket vsock", unix.SYS_SOCKET, []uint64{unix.AF_VSOCK, unix.SOCK_STREAM, 0}, eafno, allow},
		{"socket tipc", unix.SYS_SOCKET, []uint64{unix.AF_TIPC, unix.SOCK_RDM, 0}, eafno, allow},
		{"socket: a family number nobody has yet", unix.SYS_SOCKET, []uint64{200, unix.SOCK_STREAM, 0}, eafno, allow},
		// what a shell, a build and a debugger do
		{"read", unix.SYS_READ, nil, allow, 0},
		{"openat", unix.SYS_OPENAT, nil, allow, 0},
		{"execve", unix.SYS_EXECVE, nil, allow, 0},
		{"clone", unix.SYS_CLONE, nil, allow, 0},
		{"clone3", unix.SYS_CLONE3, nil, allow, 0},
		{"unshare", unix.SYS_UNSHARE, nil, allow, 0},
		{"setns", unix.SYS_SETNS, nil, allow, 0},
		{"chroot", unix.SYS_CHROOT, nil, allow, 0},
		{"ptrace", unix.SYS_PTRACE, nil, allow, 0},
		{"name_to_handle_at", unix.SYS_NAME_TO_HANDLE_AT, nil, allow, 0},
		{"statmount", unix.SYS_STATMOUNT, nil, allow, 0},
		{"landlock_create_ruleset", unix.SYS_LANDLOCK_CREATE_RULESET, nil, allow, 0},
		{"connect", unix.SYS_CONNECT, nil, allow, 0},
		{"socketpair", unix.SYS_SOCKETPAIR, []uint64{unix.AF_UNIX, unix.SOCK_STREAM, 0}, allow, 0},
	}
	for _, surface := range []bool{true, false} {
		vm, err := bpf.NewVM(terminalGuardProgram(arch, surface))
		if err != nil {
			t.Fatal(err)
		}
		run := func(b []byte) uint32 {
			v, err := vm.Run(b)
			if err != nil {
				t.Fatal(err)
			}
			return uint32(v)
		}
		for _, c := range cases {
			want := c.want
			if !surface && c.wide != 0 {
				want = c.wide
			}
			if got := run(seccompCall(c.nr, arch, c.args...)); got != want {
				t.Errorf("surface=%v %s: %#x, want %#x", surface, c.name, got, want)
			}
		}
		if got := run(seccompCall(unix.SYS_READ, arch^0xFF)); got != uint32(unix.SECCOMP_RET_KILL_PROCESS) {
			t.Errorf("surface=%v: another architecture's call is %#x, want it killed", surface, got)
		}
	}
	// A mount flag's argument is 64 bits wide and the kernel reads the low
	// word's bits: garbage above them changes nothing either way.
	vm, _ := bpf.NewVM(terminalGuardProgram(arch, true))
	hi := seccompCall(unix.SYS_MOUNT, arch, 0, 0, 0, unix.MS_BIND)
	binary.BigEndian.PutUint32(hi[scOffMountFlags+4:], 0xffffffff) // the high word (little-endian layout: after the low one)
	if v, _ := vm.Run(hi); uint32(v) != eperm {
		t.Errorf("mount(MS_BIND) with a high word set: %#x, want EPERM", v)
	}
}

// TestSeccompProgramsAnswerX32 pins the other filters' answer to a call
// through amd64's second numbering: "not implemented", never a comparison
// against the native numbers.
func TestSeccompProgramsAnswerX32(t *testing.T) {
	arch, ok := nativeAuditArch()
	if !ok {
		t.Skipf("no audit arch for GOARCH=%s", runtime.GOARCH)
	}
	progs := map[string][]bpf.Instruction{
		"backend":            backendProgram(arch, backendDeny()),
		"network provider":   denyProgram(arch, backendDeny()),
		"container host":     denyProgram(arch, containerDeny()),
		"restricted":         restrictNSProgram(arch),
		"terminal":           terminalGuardProgram(arch, true),
		"terminal, wide":     terminalGuardProgram(arch, false),
		"file tools and vms": backendProgram(arch, vmDeny()),
	}
	for name, prog := range progs {
		vm, err := bpf.NewVM(prog)
		if err != nil {
			t.Fatal(err)
		}
		for _, nr := range []uint32{unix.SYS_MOUNT, unix.SYS_UNSHARE, unix.SYS_READ, unix.SYS_INIT_MODULE, unix.SYS_CLONE, unix.SYS_IO_URING_SETUP} {
			v, err := vm.Run(seccompCall(x32SyscallBit|nr, arch, uint64(unix.CLONE_NEWUSER)))
			if err != nil {
				t.Fatal(err)
			}
			if uint32(v) != retErrnoENOSYS {
				t.Errorf("%s: x32 call %d is %#x, want ENOSYS", name, nr, v)
			}
		}
	}
}

// TestBackendDenyNamesTheMountFamily: the calls found missing from a list
// that meant "the mount family" (2026-12-13) are in it.
func TestBackendDenyNamesTheMountFamily(t *testing.T) {
	in := map[uint32]bool{}
	for _, nr := range backendDeny() {
		in[nr] = true
	}
	for name, nr := range map[string]uint32{
		"mount": unix.SYS_MOUNT, "umount2": unix.SYS_UMOUNT2, "move_mount": unix.SYS_MOVE_MOUNT,
		"open_tree": unix.SYS_OPEN_TREE, "open_tree_attr": unix.SYS_OPEN_TREE_ATTR,
		"mount_setattr": unix.SYS_MOUNT_SETATTR, "fsopen": unix.SYS_FSOPEN, "fsmount": unix.SYS_FSMOUNT,
		"fsconfig": unix.SYS_FSCONFIG, "fspick": unix.SYS_FSPICK, "pivot_root": unix.SYS_PIVOT_ROOT,
		"open_by_handle_at": unix.SYS_OPEN_BY_HANDLE_AT,
	} {
		if !in[nr] {
			t.Errorf("the backend block-list lacks %s", name)
		}
	}
}
