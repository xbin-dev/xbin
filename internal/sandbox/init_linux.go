//go:build linux

package sandbox

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/sys/unix"
)

// mappedEnv marks the second stage of range-uid init (after the parent wrote
// our uid/gid maps and we re-exec'd to regain capabilities).
const mappedEnv = "BX_SANDBOX_MAPPED"

// RunInit is the re-exec entrypoint (xbind … __sandbox-init <specfile>). It
// runs inside the fresh namespaces as container-root, assembles the mount
// namespace, and execs the backend. It never returns on success.
func RunInit(specPath string) {
	if err := runInit(specPath); err != nil {
		fmt.Fprintln(os.Stderr, "sandbox-init:", err)
		os.Exit(127)
	}
}

// dbg is the init's step trace (Spec.Debug / XBIN_SANDBOX_DEBUG=1): one terse
// `[sbx] …` line per setup step to stderr — a terminal's PTY (captured into
// the session log tail on early death) or a backend's log pipe — so a sandbox
// that dies before its entrypoint pinpoints the failing step. Instrumentation
// only.
func dbg(on bool, format string, a ...any) {
	if on {
		fmt.Fprintf(os.Stderr, "[sbx] "+format+"\r\n", a...)
	}
}

func runInit(specPath string) error {
	runtime.LockOSThread()

	data, err := os.ReadFile(specPath)
	if err != nil {
		return must(err, "read spec")
	}
	var s Spec
	if err := json.Unmarshal(data, &s); err != nil {
		os.Remove(specPath)
		return must(err, "parse spec")
	}

	// Range-uid mode is two-stage. This first stage was exec'd as the unmapped
	// (overflow) uid, so execve stripped its capabilities. Wait for the parent to
	// write our uid/gid maps (via newuidmap), then re-exec: that execve runs as
	// now-mapped root, which regains full capabilities — required for the mount
	// setup below. Single-uid mode maps before exec, so it skips straight through.
	if s.SyncFD > 0 && os.Getenv(mappedEnv) != "1" {
		dbg(s.Debug, "stage1 uid=%d: awaiting uid maps on fd %d", os.Getuid(), s.SyncFD)
		if err := awaitMaps(s.SyncFD); err != nil {
			os.Remove(specPath)
			return must(err, "await uid maps")
		}
		env := append(os.Environ(), mappedEnv+"=1")
		return must(execAlone("/proc/self/exe", []string{"xbind", InitArg, specPath}, env), "re-exec mapped")
	}
	os.Remove(specPath) // consume the spec (final stage, or single-uid mode)
	dbg(s.Debug, "init pid=%d uid=%d net=%q hostnet=%v restricted=%v unpriv=%v",
		os.Getpid(), os.Getuid(), s.Net, s.HostNet, s.Restricted, s.Unprivileged)
	// fd hygiene before anything is started (agentfd_linux.go), the hostname
	if err := initFDs(&s); err != nil {
		return err
	}
	dbg(s.Debug, "fds: agent=%d lock=%d ctrl=%d hostname=%q nofollow=%v followBase=%v",
		s.AgentFD, s.LockFD, s.CtrlFD, s.Hostname, s.NoFollow, s.FollowBase)

	if s.Hold != nil { // no sandbox: the hold of one overlay mount (hold_linux.go)
		return runHold(&s)
	}
	raiseOOMScore(&s) // before it starts anything (oomscore_linux.go); never a hold's, which people's homes are on
	if s.NoCore {
		if err := noCoreDumps(); err != nil {
			return must(err, "switch core dumps off")
		}
	}

	// Detach mount propagation so nothing we do leaks to the host.
	if err := unix.Mount("", "/", "", unix.MS_REC|unix.MS_PRIVATE, ""); err != nil {
		return must(err, "make-rprivate /")
	}
	dbg(s.Debug, "mount propagation rprivate")

	// A private tmpfs to hold the new root and (if needed) the overlay dirs.
	base, dropBase, err := privateBase(s.BaseDir, "bxroot.", 0, "mode=0755"+s.tmpfsSize())
	if err != nil {
		return err
	}
	defer dropBase() // (a start that fails: its base goes with it; one that succeeds drops it after the pivot)
	newroot := filepath.Join(base, "root")
	if err := os.Mkdir(newroot, 0o755); err != nil {
		return must(err, "mkdir newroot")
	}
	dbg(s.Debug, "private tmpfs at %s", base)
	splitLeaf(&s, base) // before it starts anything: fuse-overlayfs goes where it goes (sessionleaf_linux.go)

	// Overlay: base rootfs + granted deps (lower, ro) with a per-component
	// writable upper. If the caller gave no Upper, use dirs on our private tmpfs.
	// A VM sandbox has no rootfs of its own: a bare tmpfs (init_vm_linux.go).
	// fusePID is a watched fuse-overlayfs's (FuseWatch), for the agent.
	var fusePID int
	switch {
	case s.VM != nil:
		if err := vmRoot(newroot); err != nil {
			return err
		}
	case s.Bare:
		if err := bareRoot(newroot); err != nil {
			return err
		}
	default:
		if fusePID, err = mountRoot(&s, base, newroot); err != nil {
			return err
		}
	}
	dbg(s.Debug, "root mounted at %s (vm=%v bare=%v)", newroot, s.VM != nil, s.Bare)

	// Fresh /proc (needs the new pid ns) and a private /tmp, /dev/shm — mounted
	// BEFORE the binds so that binds whose paths fall under /tmp (the run dir /
	// gateway socket use a /tmp fallback for the 108-byte unix-socket limit, and
	// the workspace itself may live under /tmp) land on top rather than being
	// shadowed. A NoFollow root (a sandbox-written upper) never has a mount
	// point followed through a symlink (mountpoint_linux.go).
	mountAt := mountAt
	var nf *walk
	if s.NoFollow {
		if nf, err = openWalk(&s, newroot); err != nil {
			return err
		}
		defer nf.close()
		mountAt = nf.mountAt
	}
	if err := mountAt(newroot, "proc", "proc", "proc", unix.MS_NOSUID|unix.MS_NODEV|unix.MS_NOEXEC, ""); err != nil {
		return err
	}
	if err := mountAt(newroot, "tmp", "tmpfs", "tmpfs", unix.MS_NOSUID|unix.MS_NODEV, "mode=1777"+s.tmpfsSize()); err != nil {
		return err
	}
	// Private tmpfs /dev: device-node binds (incl. conditional GPU nodes) land on
	// an ephemeral layer, never the overlay upper — so a persistent terminal layer
	// doesn't accumulate stale device placeholders. (No MS_NODEV — this is /dev.)
	devOpts := "mode=0755"
	if s.TmpfsBytes > 0 { // /dev holds nodes and links: a sized sandbox gets no room to write there
		devOpts += ",size=1m"
	}
	if err := mountAt(newroot, "dev", "tmpfs", "tmpfs", unix.MS_NOSUID, devOpts); err != nil {
		return err
	}
	// Standard /dev symlinks a fresh tmpfs lacks (programs expect /dev/stdin, …).
	for _, ln := range [][2]string{
		{"/proc/self/fd", "dev/fd"}, {"/proc/self/fd/0", "dev/stdin"},
		{"/proc/self/fd/1", "dev/stdout"}, {"/proc/self/fd/2", "dev/stderr"},
	} {
		_ = os.Symlink(ln[0], filepath.Join(newroot, ln[1]))
	}
	_ = mountAt(newroot, "dev/shm", "tmpfs", "tmpfs", unix.MS_NOSUID|unix.MS_NODEV, "mode=1777"+s.tmpfsSize())

	// Default minimal /dev nodes (bound from the host before we pivot away).
	for _, d := range []string{"null", "zero", "full", "random", "urandom", "tty"} {
		_ = bindNode(newroot, "/dev/"+d) // bind-ok: a device node of the host's /dev, named here from the init's own list
	}
	// A private devpts so programs can allocate PTYs (dpkg/debconf, tmux, script,
	// sudo). No gid=5 — the tty group may be unmapped in single-uid mode; nodes
	// are owned by the mounter, which is fine here. /dev/ptmx → the new instance.
	if err := mountAt(newroot, "dev/pts", "devpts", "devpts",
		unix.MS_NOSUID|unix.MS_NOEXEC, "newinstance,ptmxmode=0666,mode=0620"); err == nil {
		ptmx := filepath.Join(newroot, "dev", "ptmx")
		_ = os.Remove(ptmx)
		_ = os.Symlink("pts/ptmx", ptmx)
	}
	// /dev/fuse, for the fuse-overlayfs backend (and anything else using FUSE).
	if s.FuseOverlay != "" {
		_ = bindNode(newroot, "/dev/fuse") // bind-ok: a device node of the host's /dev, named here
	}
	// Container hosts: rootless podman's networking (pasta/slirp4netns) opens
	// /dev/net/tun to build the container-side tap, and its storage may use
	// fuse-overlayfs (/dev/fuse). Bound from the host — tun is world-rw by
	// convention and namespaced-safe (the tap lands in the opener's netns);
	// the installer persists both modules (modules-load.d/xbin.conf).
	if s.Containers {
		if err := bindNode(newroot, "/dev/net/tun"); err != nil { // bind-ok: a device node of the host's /dev, named here
			dbg(s.Debug, "no /dev/net/tun on the host (modprobe tun): container networking will fail: "+err.Error())
		}
		_ = bindNode(newroot, "/dev/fuse") // bind-ok: a device node of the host's /dev, named here
	}
	if s.VM != nil {
		if err := vmDevices(newroot, &s); err != nil {
			return err
		}
	}
	dbg(s.Debug, "proc/tmp/dev mounted")
	// Extra binds: component dir (ro), resource files (rw), gateway socket, …
	// Mounted ancestors-first (sortBinds) so overlapping binds nest instead of
	// a later broad mount shadowing an earlier deeper one.
	if s.NoFollow {
		if err := mountBindsNoFollow(nf, s.Binds, s.Debug); err != nil {
			return err
		}
	} else if err := mountBinds(newroot, s.Binds, s.Debug); err != nil {
		return err
	}
	dbg(s.Debug, "binds done (%d)", len(s.Binds))

	// Egress relay: create the TUN in this netns and hand its fd to xbind,
	// which runs the userspace stack + policy. Without this the netns stays
	// empty = default-deny (plans/isolation.md §3).
	if s.VM != nil && s.Net == "relay" {
		if err := setupVMEgress(newroot, &s); err != nil {
			return must(err, "vm egress")
		}
		dbg(s.Debug, "egress TUN handed to parent, routed to the guest TAP")
	} else if s.Net == "relay" || s.Net == "splice" {
		if err := setupEgress(newroot, &s); err != nil {
			return must(err, "egress")
		}
		dbg(s.Debug, "egress TUN handed to parent")
	}
	// Sharing the host network (terminals): the host's DNS + hosts (pre-pivot).
	if err := hostNetFiles(newroot, &s); err != nil {
		return err
	}

	if s.VM != nil {
		// the exports, opened once: the shim never resolves their paths
		// (init_vm_linux.go). A root whose mount points are not walked has
		// nothing to pass, and is refused unless its spec says so itself.
		switch {
		case nf != nil:
			if err := openVMExports(nf, &s); err != nil {
				return err
			}
		case !s.VM.ExportsByPath:
			return fmt.Errorf("vm sandbox: its exports are passed open to its file server, which takes a root whose mount points are walked (Spec.NoFollow): refused")
		}
		if err := writeVMSpec(newroot, &s); err != nil {
			return must(err, "write vm spec")
		}
	}

	if err := sealBareRoot(newroot, &s); err != nil {
		return err
	}
	if s.NoHugePages {
		noHugePages(s.Debug) // the last process of the init's own is started: this is the program's (hugepages_linux.go)
	}
	// fuse-overlayfs serving the root gets a root of its own first, so it
	// never resolves a path through the mount it serves (fuseroot_linux.go).
	if s.FuseOverlay != "" {
		if err := fuseServerRoot(base); err != nil {
			return err
		}
	}
	if err := pivotInto(newroot); err != nil {
		return err
	}
	dropBase() // the base's directory on the host: nothing of this sandbox stays there
	dbg(s.Debug, "pivot_root done, old root detached")
	hideFuseDevice(&s)

	// Bring loopback up in our own netns (skip when sharing the host's).
	if !s.HostNet {
		upLoopback()
		// Let the (capability-less, post-drop) backend bind ANY port inside its
		// own netns — :80/:443 for an ingress terminator tile (plans/ingress.md).
		// Scoped to this netns only; the host's port privilege is untouched.
		_ = os.WriteFile("/proc/sys/net/ipv4/ip_unprivileged_port_start", []byte("0"), 0)
	}

	// Lock down and become the backend.
	_ = unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0)
	// Terminal defense in depth (after no_new_privs, after init's own mounts,
	// inherited across the exec below):
	//   - read guard (Landlock): deny reading the secret files' contents even if
	//     a mask is peeled. Best-effort — a no-op where Landlock is unavailable.
	//   - mount guard (seccomp): deny umount/move of a mask in the first place.
	// Landlock first (it opens paths; the seccomp filter below mustn't be active
	// yet, though it wouldn't block those syscalls anyway).
	if s.ReadGuard != nil {
		// A kernel with Landlock enforces the guard or the session does not
		// start: a guard that silently is not there is the one layer under the
		// mount table gone unnoticed. A kernel without Landlock starts the
		// session without it — unless the operator requires the guard — and
		// xbind says so at boot and in the admin console.
		if err := installReadGuard(s.ReadGuard); err != nil {
			return must(err, "install the read guard")
		}
		if s.ReadGuardRequired && landlockABI() < 1 {
			return fmt.Errorf("the read guard is required here (XBIN_REQUIRE_READ_GUARD) and this kernel has no Landlock: the session is not started")
		}
	}
	if s.VM != nil {
		// A VM sandbox's own profile, whatever the terminal/backend flags say:
		// the workload's root lives in the guest, not here.
		if err := vmLockdown(); err != nil {
			return err
		}
		s.Restricted, s.Unprivileged, s.MountGuard = false, false, false
		dbg(s.Debug, "vm lockdown applied")
	}
	// Restricted terminals (untrusted, non-admin users): remove the shell's
	// ability to regain privilege or escape its mounts, while keeping apt usable.
	// Primary defense — pin this userns to zero nested user/mount namespaces;
	// once we drop CAP_SYS_RESOURCE just below, the shell can't raise it back, and
	// with no nested userns it can never re-acquire CAP_SYS_ADMIN. Belt-and-
	// suspenders — a seccomp filter denying the ns-creating syscalls. ORDER IS
	// LOAD-BEARING: write the ucount knobs (needs CAP_SYS_RESOURCE) before dropping
	// caps; keep the file caps dpkg needs. (plans/DECISIONS.md D18.)
	if s.Restricted {
		setUserNSLimits() // best-effort; the seccomp below is the fallback
		if err := dropCapsExcept(aptSafeCaps()); err != nil {
			return must(err, "restrict caps")
		}
		if err := installRestrictNamespaces(); err != nil {
			return must(err, "install ns-restrict seccomp")
		}
		dbg(s.Debug, "restricted lockdown applied (ucounts+caps+seccomp)")
	}
	// Tile backends: drop caps + seccomp block-list (they need neither). Order:
	// bounding-set drop needs CAP_SETPCAP, so caps go before the filter. A
	// net-PROVIDER tile (NetAdmin, admin-granted cap:net-admin) keeps only the
	// network-admin caps it needs to build its dataplane — everything else is
	// still dropped and the same seccomp block-list still applies, but for what
	// the others lose beyond it (backendProgram): the kernel's ciphers, io_uring
	// and user namespaces.
	if s.Unprivileged {
		if s.FileCaps {
			// xbind's confined file tools on sandbox-written trees
			// (filecaps_linux.go): the file caps, nothing else.
			if err := fileCapsLockdown(); err != nil {
				return must(err, "file-caps lockdown")
			}
			dbg(s.Debug, "file-caps profile (file caps kept, backend seccomp minus mknodat)")
		} else if s.Containers {
			// Container-host tile (cap:containers): keep the userns caps rootless
			// podman needs for nested namespaces + mounts, and install only the
			// minimal seccomp floor (host-damaging syscalls). The mount family,
			// pivot_root, setns, mknod stay available; podman restricts each
			// container itself. Still rootless in its own namespaces.
			//
			// libpod stats /sys/fs/cgroup at container create even with
			// cgroups disabled and dies on its absence — backend sandboxes
			// don't mount one. Give the container host a private cgroup2
			// view: unshare a cgroupns (so the mount roots at this sandbox's
			// own subtree) and mount cgroup2 over /sys/fs/cgroup.
			// Best-effort — production tiles used to self-mount exactly this.
			if err := unix.Unshare(unix.CLONE_NEWCGROUP); err != nil {
				dbg(s.Debug, "cgroupns unshare failed (containers may need a manual cgroup2 mount): "+err.Error())
			} else {
				_ = os.MkdirAll("/sys/fs/cgroup", 0o755)
				if err := unix.Mount("cgroup2", "/sys/fs/cgroup", "cgroup2",
					unix.MS_NOSUID|unix.MS_NODEV|unix.MS_NOEXEC, ""); err != nil {
					dbg(s.Debug, "cgroup2 mount failed (containers may need a manual mount): "+err.Error())
				} else {
					dbg(s.Debug, "cgroup2 view mounted at /sys/fs/cgroup")
				}
			}
			if err := installContainerSeccomp(); err != nil {
				return must(err, "install container seccomp")
			}
			dbg(s.Debug, "container-host profile (caps kept, minimal seccomp floor)")
		} else {
			drop := dropAllCaps
			if s.NetAdmin {
				drop = func() error { return dropCapsExcept(netProviderCaps()) }
			} else {
				setUserNSLimits() // the kernel's own limit under the filter; before the caps go, which it takes
			}
			if err := drop(); err != nil {
				return must(err, "drop caps")
			}
			if err := installBackendSeccomp(s.NetAdmin); err != nil {
				return must(err, "install backend seccomp")
			}
		}
	}
	if s.MountGuard {
		// An admin's terminal keeps the full set but for the capability that
		// reaches the processes the init started before these guards
		// (terminalDropCaps); a restricted one gave it up above with the rest.
		if !s.Restricted {
			if err := terminalDropCaps(); err != nil {
				return must(err, "drop the terminal's trace capability")
			}
		}
		if err := installTerminalGuard(!s.WideSurface); err != nil {
			return must(err, "install the terminal guard")
		}
	}
	cwd := s.Cwd
	if cwd == "" {
		cwd = "/"
	}
	if err := unix.Chdir(cwd); err != nil {
		// Non-fatal: fall back to / so a bad Cwd doesn't wedge the backend.
		_ = unix.Chdir("/")
	}
	argv := entryArgv(&s, fusePID)
	entry := execPath(&s)
	dbg(s.Debug, "guards on, exec %s (cwd=%s)", entry, cwd)
	if err := handAgentFD(&s); err != nil {
		return err
	}
	if err := execAlone(entry, argv, s.Env); err != nil {
		return must(err, "exec "+entry)
	}
	return nil // unreachable
}

// noCoreDumps leaves this process, and all it starts, without core dumps
// (Spec.NoCore): a limit of one byte, soft and hard. Not zero: where
// core_pattern names a program (systemd-coredump, apport) the kernel runs it
// whatever the limit is, except for exactly 1, which it takes as "no dump"
// (fs/coredump.c); and where it names a file, 1 is under the least a core
// may be, so there is none either.
func noCoreDumps() error {
	return unix.Setrlimit(unix.RLIMIT_CORE, &unix.Rlimit{Cur: 1, Max: 1})
}

// hideFuseDevice takes /dev/fuse out of a terminal's /dev once the root is
// mounted. The device was bound for the root's own fuse-overlayfs, which has
// it open by now; a terminal cannot mount anything (the terminal guard), so
// nothing it starts has a use for the device, and a FUSE server is how a
// sandbox presents files the kernel never made — device nodes with the
// host's numbers among them. A container host keeps it: podman's storage
// mounts with it. Best effort: without the device node the session is the
// same, with it one interface wider.
func hideFuseDevice(s *Spec) {
	if !s.MountGuard || s.Containers || s.FuseOverlay == "" {
		return
	}
	if err := unix.Unmount("/dev/fuse", unix.MNT_DETACH); err != nil {
		dbg(s.Debug, "/dev/fuse stays: "+err.Error())
		return
	}
	_ = os.Remove("/dev/fuse") // the empty file the node was bound on
}

// mountRoot mounts the overlay root: base rootfs + granted deps (lower, ro)
// with a per-component writable upper, or dirs on the private tmpfs. The pid
// is a watched fuse-overlayfs's (FuseWatch, fusewatch_linux.go), else 0.
func mountRoot(s *Spec, base, newroot string) (int, error) {
	upper, work := s.Upper, s.Work
	if upper == "" {
		upper = filepath.Join(base, "up")
		work = filepath.Join(base, "work")
		if err := os.Mkdir(upper, 0o755); err != nil {
			return 0, must(err, "mkdir upper")
		}
		if err := os.Mkdir(work, 0o755); err != nil {
			return 0, must(err, "mkdir work")
		}
	}
	if len(s.Lower) == 0 {
		return 0, fmt.Errorf("spec has no rootfs lowerdir")
	}
	opt := fmt.Sprintf("lowerdir=%s,upperdir=%s,workdir=%s", strings.Join(s.Lower, ":"), upper, work)
	dbg(s.Debug, "overlay: %s (fuse=%q watch=%v)", opt, s.FuseOverlay, s.FuseWatch)
	if s.FuseOverlay != "" && s.FuseWatch {
		return mountFuseWatched(s, opt, newroot)
	}
	if s.KernelRoot && s.Upper == "" && s.FuseOverlay != "" {
		// a throwaway root (Spec.KernelRoot): the kernel's overlay where it
		// mounts one here, fuse-overlayfs below where it refuses
		err := kernelRootMount(newroot, opt)
		if err == nil {
			return 0, nil
		}
		dbg(s.Debug, "overlay: the kernel's refused (%v): fuse-overlayfs", err)
	}
	if s.FuseOverlay != "" {
		// fuse-overlayfs honors redirect_dir/metacopy (which unprivileged kernel
		// overlayfs forbids), so directory renames work → `apt install` etc. It
		// backgrounds itself once mounted; Run returns when the mount is ready.
		// CombinedOutput so its harmless mount-flag warnings (e.g. "lazytime")
		// don't print into every terminal; surface output only on failure.
		// SIGTERM ignored: the stop signal is not the root's end (startStopProof)
		fo := exec.Command(s.FuseOverlay, "-o", opt, newroot)
		var out []byte
		if err := startStopProof(func() (err error) { out, err = fo.CombinedOutput(); return err }); err != nil {
			return 0, must(fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out))), "fuse-overlayfs mount")
		}
	} else if err := mountOverlay(newroot, opt); err != nil {
		return 0, must(err, "mount overlay ("+opt+")")
	}
	return 0, nil
}

// pivotInto makes newroot — the assembled tree, a mount point of the
// init's own making — the root, and detaches the old one. The old root is
// stacked on the new root's own mount point (pivot_root(".", "."), as
// pivot_root(2) describes) and detached from there through a descriptor:
// nothing is made in the new root for it.
//
// Up to v0.3.85 the old root was pivoted to /.oldroot, a directory made
// and removed in the root at every start. A terminal's root is its tile's
// root layer, which the tile's sessions share — each through a
// fuse-overlayfs of its own, with its own picture of the layer, and one
// that turns the removal into a whiteout there. Two sessions starting at
// once could find the name gone under them: "sandbox-init: make mount
// point /.oldroot: no such file or directory", one start in a hundred with
// four at once on a small machine (CI, 2026-11-29). A layer from before
// keeps its whiteout of that name; nothing reads it.
func pivotInto(newroot string) error {
	old, err := unix.Open("/", unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return must(err, "open the old root")
	}
	defer unix.Close(old)
	if err := unix.Chdir(newroot); err != nil {
		return must(err, "chdir the new root")
	}
	if err := unix.PivotRoot(".", "."); err != nil {
		return must(err, "pivot_root")
	}
	// (where "." is after a pivot is the kernel's to say: the descriptor is not)
	if err := unix.Fchdir(old); err != nil {
		return must(err, "chdir the old root")
	}
	if err := unix.Unmount(".", unix.MNT_DETACH); err != nil {
		return must(err, "detach the old root")
	}
	return must(unix.Chdir("/"), "chdir /")
}

// kernelRootMount mounts a throwaway root (Spec.KernelRoot) with the
// kernel's overlay, `userxattr`: the overlay keeps its marks in
// user.overlay.*, which a mount in a user namespace may write. Without the
// option the kernel tries trusted.overlay.*, is refused, mounts anyway —
// and says so in the kernel log, seven lines for every mount: a line of
// git in the Code panel filled dmesg (seen 2026-11-29, the day this root
// came). A kernel that knows no such option (before 5.11) refuses it; the
// plain mount is tried then — what a sandbox has always had where no
// fuse-overlayfs is installed. A var for the tests, whose binary is the
// init too: one makes it refuse as a kernel before 5.11 does
// (kernelroot_linux_test.go).
var kernelRootMount = func(newroot, opt string) error {
	err := unix.Mount("overlay", newroot, "overlay", 0, opt+",userxattr")
	if err != nil {
		err = unix.Mount("overlay", newroot, "overlay", 0, opt)
	}
	return err
}

// awaitMaps blocks until the parent writes our uid/gid maps and signals via the
// sync fd (one byte). EOF means the parent failed to map us — abort rather than
// run privileged as the overflow uid.
func awaitMaps(fd int) error {
	f := os.NewFile(uintptr(fd), "bx-sync")
	defer f.Close()
	var b [1]byte
	if n, err := f.Read(b[:]); err != nil || n == 0 {
		return fmt.Errorf("parent did not complete uid mapping")
	}
	return nil
}

// mountBind binds Src to <newroot>/Dst (recursively), creating the target, and
// remounts read-only if requested.
func mountBind(newroot string, b Bind) error {
	dst := filepath.Join(newroot, b.Dst)
	if b.Mask {
		return mountMask(dst, b.RO)
	}
	src, isDir, release, err := bindSource(b) // opened once; Sub: resolved without symlinks
	if err != nil {
		return err
	}
	defer release()
	if isDir {
		if err := os.MkdirAll(dst, 0o755); err != nil {
			return must(err, "mkdir "+dst)
		}
	} else {
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return must(err, "mkdir "+filepath.Dir(dst))
		}
		if f, err := os.OpenFile(dst, os.O_CREATE, 0o644); err == nil {
			f.Close()
		}
	}
	// Always recursive: a non-recursive bind of a subtree with locked children
	// (resenc, in a rootless userns) is rejected with EINVAL — see Bind's doc.
	if err := unix.Mount(src, dst, "", unix.MS_BIND|unix.MS_REC, ""); err != nil {
		return must(err, "bind "+b.Src+" -> "+b.Dst)
	}
	if b.RO {
		if err := remountRO(dst); err != nil {
			return must(err, "remount ro "+b.Dst)
		}
	}
	return nil
}

// mountBinds mounts a spec's binds, ancestors first (sortBinds). A bind
// outside every other bind's destination takes mountBind's path, as ever.
// One whose destination lies under another's has its mount point walked from
// the enclosing bind's mounted root without following a symlink
// (mountNested): a checkpoint's content can hold a symlink where a nested
// component's mount point goes, and a mount that followed it would show that
// code elsewhere in the sandbox, or make directories outside the tree (D119g).
// An enclosing bind's read-only remount waits until everything nested in it
// is mounted: the mount point may be missing from the tree it shows (nested
// components aren't in a checkpoint), and a read-only bind can't take the
// mkdirat. Masks keep mountMask's path.
func mountBinds(newroot string, binds []Bind, debug bool) error {
	binds = sortBinds(binds)
	for _, b := range binds {
		if b.MountFD > 0 || b.Mount != nil { // Launch refuses it: never a bind of Src in its place
			return fmt.Errorf("the mount for %s needs a NoFollow root", b.Dst)
		}
	}
	var roots []bindRoot // mounted binds a later bind nests under
	defer func() {
		for _, r := range roots {
			unix.Close(r.fd)
		}
	}()
	for i, b := range binds {
		dbg(debug, "bind %q -> %q (ro=%v mask=%v)", b.Src, b.Dst, b.RO, b.Mask)
		dst := path.Clean("/" + b.Dst)
		holds := false // a later bind mounts beneath this one
		for _, n := range binds[i+1:] {
			holds = holds || beneath(path.Clean("/"+n.Dst), dst)
		}
		seal := holds && b.RO && !b.Mask // its read-only remount waits for them
		root, err := -1, error(nil)
		if enc, ok := enclosing(roots, dst); ok && !b.Mask {
			dbg(debug, "  nested in %q: mount point made without following symlinks", enc.dst)
			if root, err = mountNested(enc, dst, b); err == nil && b.RO && !seal {
				err = must(remountRO(fdPath(root)), "remount ro "+b.Dst)
			}
		} else {
			bb := b
			bb.RO = b.RO && !seal
			if err = mountBind(newroot, bb); err == nil && holds {
				fd, oerr := unix.Open(filepath.Join(newroot, b.Dst), unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
				switch {
				case oerr == nil:
					root = fd
				case !b.Mask: // a mask over nothing mounted nothing and holds no root
					err = must(oerr, "open bind root "+b.Dst)
				}
			}
		}
		if root >= 0 && holds && err == nil {
			roots = append(roots, bindRoot{dst: dst, fd: root, seal: seal})
		} else if root >= 0 {
			unix.Close(root)
		}
		if err != nil {
			return err
		}
	}
	for _, r := range roots {
		if r.seal {
			if err := remountRO(fdPath(r.fd)); err != nil {
				return must(err, "remount ro "+r.dst)
			}
		}
	}
	return nil
}

// bindRoot is a mounted bind that a later bind nests under: an O_PATH fd on
// the root it shows, where nested mount points are walked from, and whether
// its read-only remount waits until they are mounted.
type bindRoot struct {
	dst  string
	fd   int
	seal bool
}

// enclosing is the deepest mounted bind whose destination dst lies under;
// among equal destinations the last mounted, the one on top.
func enclosing(roots []bindRoot, dst string) (bindRoot, bool) {
	var best bindRoot
	ok := false
	for _, r := range roots {
		if beneath(dst, r.dst) && (!ok || len(r.dst) >= len(best.dst)) {
			best, ok = r, true
		}
	}
	return best, ok
}

// beneath reports whether the clean absolute path p lies strictly under dir.
func beneath(p, dir string) bool {
	if dir == "/" {
		return p != "/"
	}
	return strings.HasPrefix(p, dir+"/")
}

// mountNested binds b's source (bindSource: Src, or Sub beneath it) at dst,
// which lies under enc's destination: each component below enc's root is
// opened (or made: mkdirat, or an empty file for a file bind) without
// following a symlink, and the bind lands on the opened mount point through
// its /proc/self/fd path, never on a path string resolved again. A symlink
// or a file in the way fails the start, naming the path. It returns an
// O_PATH fd on the new mount's root.
func mountNested(enc bindRoot, dst string, b Bind) (int, error) {
	src, isDir, release, err := bindSource(b)
	if err != nil {
		return -1, err
	}
	defer release()
	comps := strings.Split(strings.TrimPrefix(strings.TrimPrefix(dst, enc.dst), "/"), "/")
	dir, at := enc.fd, enc.dst
	defer func() {
		if dir != enc.fd {
			unix.Close(dir)
		}
	}()
	for _, c := range comps[:len(comps)-1] {
		at = path.Join(at, c)
		next, err := nestedPoint(dir, c, at, true)
		if err != nil {
			return -1, err
		}
		if dir != enc.fd {
			unix.Close(dir)
		}
		dir = next
	}
	last := comps[len(comps)-1]
	mp, err := nestedPoint(dir, last, dst, isDir)
	if err != nil {
		return -1, err
	}
	// Always recursive, as mountBind (see Bind's doc).
	err = unix.Mount(src, fdPath(mp), "", unix.MS_BIND|unix.MS_REC, "")
	unix.Close(mp)
	if err != nil {
		return -1, must(err, "bind "+b.Src+" -> "+b.Dst)
	}
	// The name looked up again from its parent lands on top of the new mount.
	root, err := openNoFollow(dir, last, unix.O_PATH)
	if err != nil {
		return -1, must(err, "open bind root "+b.Dst)
	}
	return root, nil
}

// nestedPoint opens the mount point name beneath dirfd (at is its path in
// the sandbox, for errors), making it when missing: a directory, or an empty
// file when isDir is false.
func nestedPoint(dirfd int, name, at string, isDir bool) (int, error) {
	flags := unix.O_PATH
	if isDir {
		flags |= unix.O_DIRECTORY
	}
	fd, err := openNoFollow(dirfd, name, flags)
	if errors.Is(err, unix.ENOENT) {
		// neither follows a symlink in name's place: both fail with EEXIST
		if isDir {
			err = unix.Mkdirat(dirfd, name, 0o755)
		} else {
			var f int
			if f, err = unix.Openat(dirfd, name, unix.O_CREAT|unix.O_EXCL|unix.O_WRONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o644); err == nil {
				unix.Close(f)
			}
		}
		if err != nil && !errors.Is(err, unix.EEXIST) {
			return -1, must(err, "make mount point "+at)
		}
		fd, err = openNoFollow(dirfd, name, flags)
	}
	switch {
	case err == nil:
		return fd, nil
	case errors.Is(err, unix.ELOOP), errors.Is(err, unix.EXDEV):
		return -1, fmt.Errorf("nested mount point %s: a symlink is in the way", at)
	case errors.Is(err, unix.ENOTDIR):
		return -1, fmt.Errorf("nested mount point %s: not a directory", at)
	default:
		return -1, must(err, "open "+at)
	}
}

// openNoFollow opens one name beneath dirfd without following a symlink:
// openat2 with RESOLVE_BENEATH|RESOLVE_NO_SYMLINKS, or, on a kernel before
// 5.6, openat with O_NOFOLLOW and a type check, which for a single plain name
// is the same guarantee.
func openNoFollow(dirfd int, name string, flags int) (int, error) {
	fd, err := unix.Openat2(dirfd, name, &unix.OpenHow{
		Flags:   uint64(flags | unix.O_CLOEXEC),
		Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS,
	})
	if !errors.Is(err, unix.ENOSYS) {
		return fd, err
	}
	if fd, err = unix.Openat(dirfd, name, flags|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0); err != nil {
		return -1, err
	}
	var st unix.Stat_t
	if err = unix.Fstat(fd, &st); err == nil && st.Mode&unix.S_IFMT == unix.S_IFLNK {
		err = unix.ELOOP
	}
	if err != nil {
		unix.Close(fd)
		return -1, err
	}
	return fd, nil
}

// fdPath names an open fd for mount(2): the kernel resolves the magic link
// to the very file the fd holds, whatever its path now resolves to.
func fdPath(fd int) string { return "/proc/self/fd/" + strconv.Itoa(fd) }

// mountMask shadows dst with an empty tmpfs, hiding whatever is beneath it
// (workspace secrets, other users' homes) from the sandbox — the caller relies
// on the emptiness, not on permissions (the process is uid 0 in its userns).
// If dst doesn't exist there's nothing to hide. ro seals the cover; otherwise
// it stays writable so a deeper bind (the own $HOME under a masked homes/) can
// nest on top. Mounting over dst never needs the underlying (read-only) tree to
// be writable — only the mountpoint to exist.
func mountMask(dst string, ro bool) error {
	if _, err := os.Lstat(dst); err != nil {
		return nil // nothing beneath to hide
	}
	// A sealed cover (ro) is mode 0000 — nothing to traverse. A writable cover
	// stays traversable (0755) so a deeper bind under it is reachable even when
	// the shell isn't uid 0 in its userns (scope-uids): the own $HOME nests
	// under the homes cover, and other homes are hidden by being shadowed, not
	// by permissions.
	flags := uintptr(unix.MS_NOSUID | unix.MS_NODEV | unix.MS_NOEXEC)
	mode := "mode=0755"
	if ro {
		flags |= unix.MS_RDONLY
		mode = "mode=0000"
	}
	if err := unix.Mount("tmpfs", dst, "tmpfs", flags, mode); err != nil {
		return must(err, "mask "+dst)
	}
	return nil
}

// setUserNSLimits pins the current user namespace so that no NESTED user or
// mount namespace can be created under it: max = 0 blocks unconditionally, and
// the check lives inside create_user_ns/copy_mnt_ns — below the syscall layer —
// so it holds for clone, clone3, and unshare alike (immune to clone3's flags
// living in unreadable memory). Written from inside the userns while init still
// holds CAP_SYS_RESOURCE; once that cap is dropped (dropCapsExcept, right after)
// the shell can't raise the limit back, and with no nested userns it can never
// re-acquire the caps to try. Best-effort: on an old kernel or a read-only
// /proc/sys the restrictNS seccomp filter is the fallback. (plans/DECISIONS.md D18.)
func setUserNSLimits() {
	for _, name := range []string{"max_user_namespaces", "max_mnt_namespaces"} {
		_ = os.WriteFile("/proc/sys/user/"+name, []byte("0"), 0)
	}
}

// remountRO makes an existing bind mount read-only. In a user namespace the
// kernel refuses a remount that would clear the source mount's *locked* flags
// (nodev/nosuid/noexec/atime), so we read them back via statfs and re-apply.
func remountRO(dst string) error {
	var st unix.Statfs_t
	if err := unix.Statfs(dst, &st); err != nil {
		return err
	}
	flags := uintptr(unix.MS_BIND | unix.MS_REMOUNT | unix.MS_RDONLY)
	for _, m := range []struct{ st, ms uintptr }{
		{unix.ST_NOSUID, unix.MS_NOSUID},
		{unix.ST_NODEV, unix.MS_NODEV},
		{unix.ST_NOEXEC, unix.MS_NOEXEC},
		{unix.ST_NOATIME, unix.MS_NOATIME},
		{unix.ST_NODIRATIME, unix.MS_NODIRATIME},
		{unix.ST_RELATIME, unix.MS_RELATIME},
	} {
		if uintptr(st.Flags)&m.st != 0 {
			flags |= m.ms
		}
	}
	return unix.Mount("", dst, "", flags, "")
}

// bindNode binds a single /dev node (as-is, so the device works) into newroot.
func bindNode(newroot, p string) error {
	if _, err := os.Stat(p); err != nil {
		return err
	}
	return mountBind(newroot, Bind{Src: p, Dst: p}) // bind-ok: a /dev node the init itself names, the host's
}

// mountAt mounts a fresh fs at <newroot>/rel (creating the dir).
func mountAt(newroot, rel, source, fstype string, flags uintptr, data string) error {
	dir := filepath.Join(newroot, rel)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return must(err, "mkdir "+dir)
	}
	if err := unix.Mount(source, dir, fstype, flags, data); err != nil {
		return must(err, "mount "+fstype+" at "+rel)
	}
	return nil
}

// privateBase makes the private tmpfs an init builds its new root in, and
// answers its path and what removes its mount point again.
//
// The mount point is a directory this init makes itself, in dir — xbind's
// base directory, which nobody else can write (SetBaseDir); "" = the temp
// directory — with a name nobody can know before it exists (os.MkdirTemp,
// mode 0700). Never a fixed one: the init is pid 1 of its pid namespace,
// so a name made from its pid was the SAME path for every sandbox and
// every hold of every xbind on the host, in a directory every local user
// writes (/tmp), and a file put there by anyone stopped them all from
// starting. The tmpfs is mounted in this init's own mount namespace; the
// host sees an empty directory, and only until drop. An init killed
// before that leaves the empty directory; the next xbind's sweep takes it
// (sweepBaseDir).
//
// drop removes that directory. Once the init has left the host's tree
// (pivot_root, the old root detached) the directory is no mount point of
// this namespace any more and rmdir takes it, through a descriptor of the
// parent directory opened here — the host's tree being unreachable by
// path by then. Before that (a start that fails) the tmpfs is unmounted
// first. Calling it again does nothing.
func privateBase(dir, prefix string, flags uintptr, data string) (base string, drop func(), err error) {
	if dir == "" {
		dir = os.TempDir()
	}
	parent, err := unix.Open(dir, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return "", nil, must(err, "open "+dir)
	}
	base, err = os.MkdirTemp(dir, prefix)
	if err != nil {
		unix.Close(parent)
		return "", nil, must(err, "mkdir base")
	}
	name := filepath.Base(base)
	var once sync.Once
	drop = func() {
		once.Do(func() {
			defer unix.Close(parent)
			if err := unix.Unlinkat(parent, name, unix.AT_REMOVEDIR); errors.Is(err, unix.EBUSY) {
				// still our mount point: the init never left the host's tree
				if unix.Unmount(base, unix.MNT_DETACH) == nil {
					_ = unix.Unlinkat(parent, name, unix.AT_REMOVEDIR)
				}
			}
		})
	}
	if err := unix.Mount("tmpfs", base, "tmpfs", flags, data); err != nil {
		drop() // not a mount point: it goes now
		return "", nil, must(err, "mount base tmpfs")
	}
	return base, drop, nil
}
