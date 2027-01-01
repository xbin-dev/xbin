package sandbox

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/net/bpf"
	"golang.org/x/sys/unix"
)

// seccompData builds a synthetic seccomp_data record (linux/seccomp.h layout)
// so the filter can be exercised in a userspace BPF VM without a real sandbox.
//
// Fields are written big-endian on purpose: the kernel reads seccomp_data in
// *native* byte order, while a classic-BPF VM does *big-endian* (ntohl) loads —
// so on a little-endian host, big-endian test data makes the VM compute the
// exact comparisons the kernel does on native data (confirmed against the live
// kernel by TestMountGuardKernelInstall).
func seccompData(nr int, arch uint32, mountFlags uint64) []byte {
	b := make([]byte, 64) // nr(4) arch(4) ip(8) args[6]*8
	binary.BigEndian.PutUint32(b[0:], uint32(nr))
	binary.BigEndian.PutUint32(b[4:], arch)
	binary.BigEndian.PutUint32(b[scOffMountFlags:], uint32(mountFlags)) // args[3] low word = mount flags
	return b
}

// seccompDataArg0 is like seccompData but puts flags in args[0] — the clone(2)/
// unshare(2) flags argument that restrictNSProgram inspects.
func seccompDataArg0(nr int, arch uint32, arg0 uint64) []byte {
	b := make([]byte, 64)
	binary.BigEndian.PutUint32(b[0:], uint32(nr))
	binary.BigEndian.PutUint32(b[4:], arch)
	binary.BigEndian.PutUint32(b[scOffArg0:], uint32(arg0)) // args[0] low word = clone/unshare flags
	return b
}

// TestRestrictNSProgram pins the namespace-restrict filter: clone/unshare that
// create a user or mount namespace are EPERM'd, clone3 is ENOSYS'd (so glibc
// falls back to the filterable clone), setns is denied, and ordinary spawns /
// syscalls are allowed. Foreign ABI is killed. The whole security argument for
// dropping CAP_SYS_ADMIN on a restricted terminal rests on this being right.
func TestRestrictNSProgram(t *testing.T) {
	arch, ok := nativeAuditArch()
	if !ok {
		t.Skipf("no audit arch for GOARCH=%s", runtime.GOARCH)
	}
	vm, err := bpf.NewVM(restrictNSProgram(arch))
	if err != nil {
		t.Fatal(err)
	}
	run := func(nr int, a uint32, arg0 uint64) uint32 {
		v, err := vm.Run(seccompDataArg0(nr, a, arg0))
		if err != nil {
			t.Fatal(err)
		}
		return uint32(v)
	}
	allow, eperm, enosys := uint32(unix.SECCOMP_RET_ALLOW), retErrnoEPERM, retErrnoENOSYS
	newuser, newns := uint64(unix.CLONE_NEWUSER), uint64(unix.CLONE_NEWNS)

	cases := []struct {
		name string
		nr   int
		arg0 uint64
		want uint32
	}{
		// clone3: always ENOSYS — flags are unreachable in memory, so the only safe
		// move is to make glibc retry via clone (even a NEWUSER "ptr" is ignored).
		{"clone3", unix.SYS_CLONE3, 0, enosys},
		{"clone3 w/ newuser-looking arg", unix.SYS_CLONE3, newuser, enosys},
		// clone/unshare creating a user or mount ns → denied.
		{"clone NEWUSER", unix.SYS_CLONE, newuser, eperm},
		{"clone NEWNS", unix.SYS_CLONE, newns, eperm},
		{"clone NEWUSER|SIGCHLD", unix.SYS_CLONE, newuser | 17, eperm},
		{"unshare NEWUSER", unix.SYS_UNSHARE, newuser, eperm},
		{"unshare NEWNS", unix.SYS_UNSHARE, newns, eperm},
		{"setns", unix.SYS_SETNS, 0, eperm},
		// Ordinary spawns / syscalls → allowed (apt, shells, threads keep working).
		{"clone thread", unix.SYS_CLONE, uint64(unix.CLONE_VM | unix.CLONE_FS | unix.CLONE_FILES), allow},
		{"clone fork (SIGCHLD)", unix.SYS_CLONE, 17, allow},
		{"unshare files only", unix.SYS_UNSHARE, uint64(unix.CLONE_FILES), allow},
		{"read", unix.SYS_READ, 0, allow},
		{"mount (not this filter's job)", unix.SYS_MOUNT, 0, allow},
	}
	for _, c := range cases {
		if got := run(c.nr, arch, c.arg0); got != c.want {
			t.Errorf("%s: got %#x, want %#x", c.name, got, c.want)
		}
	}
	if got := run(unix.SYS_READ, arch^0xFF, 0); got != uint32(unix.SECCOMP_RET_KILL_PROCESS) {
		t.Errorf("foreign arch: got %#x, want kill", got)
	}
}

// TestBackendSeccompProgram pins the backend block-list: every listed syscall
// is EPERM'd, ordinary server syscalls are allowed, foreign arch is killed.
func TestBackendSeccompProgram(t *testing.T) {
	arch, ok := nativeAuditArch()
	if !ok {
		t.Skipf("no audit arch for GOARCH=%s", runtime.GOARCH)
	}
	vm, err := bpf.NewVM(backendProgram(arch, backendDeny()))
	if err != nil {
		t.Fatal(err)
	}
	run := func(nr int, a uint32) uint32 {
		v, err := vm.Run(seccompData(nr, a, 0))
		if err != nil {
			t.Fatal(err)
		}
		return uint32(v)
	}
	deny, allow := retErrnoEPERM, uint32(unix.SECCOMP_RET_ALLOW)
	for _, nr := range backendDeny() {
		if got := run(int(nr), arch); got != deny {
			t.Errorf("backend syscall %d: got %#x, want EPERM", nr, got)
		}
	}
	for _, nr := range []int{unix.SYS_READ, unix.SYS_WRITE, unix.SYS_OPENAT, unix.SYS_CONNECT, unix.SYS_CLONE} {
		if got := run(nr, arch); got != allow {
			t.Errorf("ordinary syscall %d must be allowed, got %#x", nr, got)
		}
	}
	if got := run(unix.SYS_READ, arch^0xFF); got != uint32(unix.SECCOMP_RET_KILL_PROCESS) {
		t.Errorf("foreign arch not killed: %#x", got)
	}
}

// A backend's filter differs from a network provider's, which every backend had
// through v0.3.111, in these answers: no socket of the kernel's ciphers and no
// key for one, no io_uring, no user namespace, and no clone3, which could make
// one unseen. Every other call, whatever its arguments, is answered as before.
func TestBackendProgramClosesKernelInterfaces(t *testing.T) {
	arch, ok := nativeAuditArch()
	if !ok {
		t.Skipf("no audit arch for GOARCH=%s", runtime.GOARCH)
	}
	var vms [2]*bpf.VM
	for i, p := range [][]bpf.Instruction{denyProgram(arch, backendDeny()), backendProgram(arch, backendDeny())} {
		var err error
		if vms[i], err = bpf.NewVM(p); err != nil {
			t.Fatal(err)
		}
	}
	const high = 1 << 40 // (what stands in an int's upper half: the kernel doesn't look)
	words := []uint64{0, 1, unix.AF_ALG - 1, unix.AF_ALG, unix.AF_ALG | high, unix.SOL_ALG, unix.SOL_ALG | high, unix.SOL_ALG + 1, ^uint64(0),
		unix.CLONE_NEWUSER, unix.CLONE_NEWUSER | high, unix.CLONE_NEWUSER | unix.CLONE_NEWPID | uint64(unix.SIGCHLD), uint64(unix.SIGCHLD),
		unix.CLONE_VM | unix.CLONE_THREAD | unix.CLONE_SIGHAND, unix.CLONE_NEWNS, unix.CLONE_NEWUSER << 1, unix.CLONE_NEWUSER >> 1}
	for nr := range 1024 {
		for _, a := range words {
			for _, b := range words {
				d := seccompCall(uint32(nr), arch, a, b)
				before, _ := vms[0].Run(d)
				now, err := vms[1].Run(d)
				if err != nil {
					t.Fatal(err)
				}
				want := uint32(before)
				switch nr {
				case unix.SYS_SOCKET:
					if uint32(a) == unix.AF_ALG {
						want = retErrno(unix.EAFNOSUPPORT)
					}
				case unix.SYS_SETSOCKOPT:
					if uint32(b) == unix.SOL_ALG {
						want = retErrno(unix.ENOPROTOOPT)
					}
				case unix.SYS_CLONE, unix.SYS_UNSHARE:
					if a&unix.CLONE_NEWUSER != 0 {
						want = retErrno(unix.EPERM)
					}
				case unix.SYS_CLONE3, unix.SYS_IO_URING_SETUP, unix.SYS_IO_URING_ENTER, unix.SYS_IO_URING_REGISTER:
					want = retErrno(unix.ENOSYS)
				}
				if uint32(now) != want {
					t.Fatalf("call %d(%#x, %#x): answered %#x, want %#x", nr, a, b, now, want)
				}
			}
		}
	}
}

// TestContainerSeccompProgram verifies the container-host floor: it denies the
// host-damaging syscalls but ALLOWS the mount/namespace family rootless podman
// needs (mount, umount2, pivot_root, setns, mknodat) — the block-list is
// inherited by every container, so over-blocking here would break the dev boxes.
func TestContainerSeccompProgram(t *testing.T) {
	arch, ok := nativeAuditArch()
	if !ok {
		t.Skipf("no audit arch for GOARCH=%s", runtime.GOARCH)
	}
	vm, err := bpf.NewVM(denyProgram(arch, containerDeny()))
	if err != nil {
		t.Fatal(err)
	}
	run := func(nr int) uint32 {
		v, err := vm.Run(seccompData(nr, arch, 0))
		if err != nil {
			t.Fatal(err)
		}
		return uint32(v)
	}
	deny, allow := retErrnoEPERM, uint32(unix.SECCOMP_RET_ALLOW)
	// host-damaging syscalls: denied.
	for _, nr := range []int{
		unix.SYS_INIT_MODULE, unix.SYS_FINIT_MODULE, unix.SYS_KEXEC_LOAD,
		unix.SYS_REBOOT, unix.SYS_SWAPON, unix.SYS_SETTIMEOFDAY,
	} {
		if got := run(nr); got != deny {
			t.Errorf("container floor: syscall %d should be EPERM, got %#x", nr, got)
		}
	}
	// container-runtime essentials: allowed (podman/runc need these).
	for _, nr := range []int{
		unix.SYS_MOUNT, unix.SYS_UMOUNT2, unix.SYS_PIVOT_ROOT, unix.SYS_SETNS,
		unix.SYS_MKNODAT, unix.SYS_UNSHARE, unix.SYS_CLONE, unix.SYS_OPEN_TREE,
	} {
		if got := run(nr); got != allow {
			t.Errorf("container floor: syscall %d must be allowed for podman, got %#x", nr, got)
		}
	}
}

// TestMountGuardKernelInstall installs the real terminal guard in a child
// process and checks the kernel answers each call it names as the guard says — no namespaces or privileges
// needed (no_new_privs lets any process install a seccomp filter), so this
// runs in normal CI unlike the full sandbox e2e.
func TestMountGuardKernelInstall(t *testing.T) {
	if _, ok := nativeAuditArch(); !ok {
		t.Skip("unsupported arch")
	}
	cmd := exec.Command(os.Args[0], "-test.run=TestMountGuardChild", "-test.v")
	cmd.Env = append(os.Environ(), "XBIN_GUARD_CHILD=1")
	out, _ := cmd.CombinedOutput()
	switch {
	case bytes.Contains(out, []byte("GUARD-OK")):
		// filter installed and every call answered — the real assertion.
	case bytes.Contains(out, []byte("install:")), bytes.Contains(out, []byte("no_new_privs:")):
		t.Skipf("environment won't let a process install a seccomp filter:\n%s", out)
	default:
		t.Fatalf("the terminal guard did not answer as it says in a real process:\n%s", out)
	}
}

// TestMountGuardChild is the child half of TestMountGuardKernelInstall: it
// installs the guard and makes each call.
func TestMountGuardChild(t *testing.T) {
	if os.Getenv("XBIN_GUARD_CHILD") != "1" {
		t.Skip("child-only helper (spawned by TestMountGuardKernelInstall)")
	}
	runtime.LockOSThread() // seccomp (mode filter) binds the calling thread
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		fmt.Println("GUARD-FAIL no_new_privs:", err)
		return
	}
	if err := installTerminalGuard(true); err != nil {
		fmt.Println("GUARD-FAIL install:", err)
		return
	}
	// each call with arguments the kernel itself would refuse another way, so
	// the errno says which of the two answered
	var none [1]byte
	null := uintptr(unsafe.Pointer(&none[0])) // an empty C string
	sys := func(nr uintptr, a ...uintptr) unix.Errno {
		var v [6]uintptr
		copy(v[:], a)
		_, _, e := unix.Syscall6(nr, v[0], v[1], v[2], v[3], v[4], v[5])
		return e
	}
	bad := ^uintptr(0) // fd -1
	checks := []struct {
		name string
		got  unix.Errno
		want unix.Errno
	}{
		{"umount2", sys(unix.SYS_UMOUNT2, null, 0), unix.EPERM},                             // unfiltered: ENOENT
		{"mount(MS_BIND)", sys(unix.SYS_MOUNT, null, null, 0, unix.MS_BIND, 0), unix.EPERM}, // unfiltered: ENOENT
		{"mount(new filesystem)", sys(unix.SYS_MOUNT, null, null, null, 0, 0), unix.EPERM},  // unfiltered: ENOENT
		{"mount_setattr", sys(unix.SYS_MOUNT_SETATTR, bad, null, 0, 0, 0), unix.EPERM},      // unfiltered: EINVAL/EBADF
		{"open_tree", sys(unix.SYS_OPEN_TREE, bad, null, 0), unix.EPERM},                    // unfiltered: ENOENT
		{"open_tree_attr", sys(unix.SYS_OPEN_TREE_ATTR, bad, null, 0, 0, 0), unix.EPERM},    // unfiltered: ENOENT, or ENOSYS before 6.15
		{"move_mount", sys(unix.SYS_MOVE_MOUNT, bad, null, bad, null, 0), unix.EPERM},       // unfiltered: ENOENT
		{"pivot_root", sys(unix.SYS_PIVOT_ROOT, null, null), unix.EPERM},                    // unfiltered: ENOENT
		{"open_by_handle_at", sys(unix.SYS_OPEN_BY_HANDLE_AT, bad, 0, 0), unix.EPERM},       // unfiltered: EFAULT
		{"fsopen", sys(unix.SYS_FSOPEN, null, 0), unix.ENOSYS},                              // unfiltered: ENODEV
		{"fspick", sys(unix.SYS_FSPICK, bad, null, 0), unix.ENOSYS},                         // unfiltered: ENOENT
		{"io_uring_setup", sys(unix.SYS_IO_URING_SETUP, 0, 0), unix.ENOSYS},                 // unfiltered: EFAULT/EINVAL
		{"a call numbered past the ceiling", sys(terminalSyscallCeiling + 50), unix.ENOSYS}, // (an unknown number is ENOSYS anyway)
		{"socket(AF_ALG)", sys(unix.SYS_SOCKET, unix.AF_ALG, unix.SOCK_SEQPACKET, 0), unix.EAFNOSUPPORT},
		{"socket(AF_PACKET)", sys(unix.SYS_SOCKET, unix.AF_PACKET, unix.SOCK_RAW, 0), unix.EAFNOSUPPORT}, // unfiltered: EPERM
		{"socket(AF_NETLINK, NETFILTER)", sys(unix.SYS_SOCKET, unix.AF_NETLINK, unix.SOCK_RAW, 12), unix.EPROTONOSUPPORT},
	}
	for _, c := range checks {
		if c.got != c.want {
			fmt.Printf("GUARD-FAIL %s: %v, want %v\n", c.name, c.got, c.want)
			return
		}
	}
	// and what a shell does all day is untouched
	if e := sys(unix.SYS_MOUNT, null, null, 0, unix.MS_REC|unix.MS_PRIVATE, 0); e == unix.EPERM {
		fmt.Println("GUARD-FAIL a propagation change is refused")
		return
	}
	for _, fam := range []int{unix.AF_UNIX, unix.AF_INET, unix.AF_INET6} {
		fd, err := unix.Socket(fam, unix.SOCK_STREAM, 0)
		if err != nil && err != unix.EAFNOSUPPORT { // (a host without IPv6 says EAFNOSUPPORT itself)
			fmt.Println("GUARD-FAIL socket family", fam, err)
			return
		}
		if err == nil {
			unix.Close(fd)
		}
	}
	if fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW, unix.NETLINK_ROUTE); err != nil {
		fmt.Println("GUARD-FAIL netlink route:", err)
		return
	} else {
		unix.Close(fd)
	}
	fmt.Println("GUARD-OK")
}

// TestRestrictNSKernelInstall installs the ns-restrict filter in a child and
// checks the real kernel denies namespace creation — same no-privilege trick as
// the mount-guard test, so it runs in normal CI without the full sandbox.
func TestRestrictNSKernelInstall(t *testing.T) {
	if _, ok := nativeAuditArch(); !ok {
		t.Skip("unsupported arch")
	}
	cmd := exec.Command(os.Args[0], "-test.run=TestRestrictNSChild", "-test.v")
	cmd.Env = append(os.Environ(), "XBIN_NSGUARD_CHILD=1")
	out, _ := cmd.CombinedOutput()
	switch {
	case bytes.Contains(out, []byte("NSGUARD-OK")):
		// filter installed and the kernel denied setns + unshare(NEWUSER).
	case bytes.Contains(out, []byte("install:")), bytes.Contains(out, []byte("no_new_privs:")):
		t.Skipf("environment won't let a process install a seccomp filter:\n%s", out)
	default:
		t.Fatalf("ns-restrict filter did not deny in a real process:\n%s", out)
	}
}

// TestRestrictNSChild is the child half: install the filter, then confirm the
// kernel turns setns and unshare(CLONE_NEWUSER) into EPERM. setns(-1) is the
// tell — unfiltered it's EBADF, so EPERM proves the filter is live regardless of
// whether the host even allows unprivileged userns.
func TestRestrictNSChild(t *testing.T) {
	if os.Getenv("XBIN_NSGUARD_CHILD") != "1" {
		t.Skip("child-only helper (spawned by TestRestrictNSKernelInstall)")
	}
	runtime.LockOSThread() // seccomp (mode filter) binds the calling thread
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		fmt.Println("NSGUARD-FAIL no_new_privs:", err)
		return
	}
	if err := installRestrictNamespaces(); err != nil {
		fmt.Println("NSGUARD-FAIL install:", err)
		return
	}
	if err := unix.Setns(-1, 0); err != unix.EPERM { // unfiltered → EBADF
		fmt.Println("NSGUARD-FAIL setns not denied:", err)
		return
	}
	if err := unix.Unshare(unix.CLONE_NEWUSER); err != unix.EPERM {
		fmt.Println("NSGUARD-FAIL unshare(NEWUSER) not denied:", err)
		return
	}
	fmt.Println("NSGUARD-OK")
}

// netProviderCaps must grant exactly the network-admin caps a provider tile
// needs — and none of the dangerous ones (SYS_ADMIN/MODULE/PTRACE/BPF) — and
// the backend seccomp must NOT block socket(), so a net provider's AF_PACKET
// socket fails only on the missing cap, not the filter (the regression was
// purely the dropped caps: cap:net-admin restores them, seccomp is unchanged).
func TestNetProviderCaps(t *testing.T) {
	got := map[int]bool{}
	for _, c := range netProviderCaps() {
		got[c] = true
	}
	for _, want := range []int{unix.CAP_NET_ADMIN, unix.CAP_NET_RAW, unix.CAP_NET_BIND_SERVICE} {
		if !got[want] {
			t.Errorf("netProviderCaps missing cap %d", want)
		}
	}
	for _, banned := range []int{unix.CAP_SYS_ADMIN, unix.CAP_SYS_MODULE, unix.CAP_SYS_PTRACE, unix.CAP_SYS_RESOURCE} {
		if got[banned] {
			t.Errorf("netProviderCaps must not grant dangerous cap %d", banned)
		}
	}

	arch, ok := nativeAuditArch()
	if !ok {
		t.Skipf("no audit arch for GOARCH=%s", runtime.GOARCH)
	}
	vm, err := bpf.NewVM(denyProgram(arch, backendDeny()))
	if err != nil {
		t.Fatal(err)
	}
	v, err := vm.Run(seccompData(int(unix.SYS_SOCKET), arch, 0))
	if err != nil {
		t.Fatal(err)
	}
	if uint32(v) != uint32(unix.SECCOMP_RET_ALLOW) {
		t.Fatal("backend seccomp must allow socket() — a net provider needs AF_PACKET")
	}
}
