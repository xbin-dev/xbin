package sandbox

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/xbin-dev/xbin/internal/sandbox/vm/proto"
)

// ErrUnsupported is returned by Launch on non-Linux platforms.
var ErrUnsupported = errors.New("sandbox: only supported on linux")

// GatewayIP is the virtual gateway address inside a relay netns. A relay may
// host-forward specific ports on this address to host services (e.g. xbind),
// so a netns-isolated sandbox can reach the workspace controller without any
// host interface being visible (see relay.Config.Gateway/HostFwd).
const GatewayIP = "10.0.2.2"

// RootfsPATH is the PATH a process in the base rootfs gets when nothing
// names another: the rootfs toolchains (Go, Node, Bun) first, then the
// system directories. Terminals, backends, their setup scripts, sandbox
// sessions and tile sandboxes all use it (D134).
const RootfsPATH = "/usr/local/go/bin:/usr/local/node/bin:/usr/local/bun/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// Handle carries the parent-side state of a launched sandbox: cleanup and, when
// egress is requested (Spec.Net == "relay"), the control socket over which the
// in-namespace init passes the TUN fd back to us. RecvTUN is Linux-only.
type Handle struct {
	cleanup func()
	ctrl    *os.File     // parent end of the fd-passing socketpair (nil = no relay)
	setup   func() error // range uid/gid mapping + release the init (nil = single-uid)
	own     []*os.File   // Launch's own child-side files (ctrl's child end, the sync pipe's read end)
	hold    *os.File     // a hold's socket, xbind's end (Spec.Hold; StartHold takes it)
	given   []*os.File   // the caller's child-side files (Spec.Agent, Spec.Lock, Spec.Exe)
	// entryR, entryW: WatchEntry's pipe, xbind's end and its copy of the
	// init's (Entered closes that copy: the read then ends with the init's)
	entryR, entryW *os.File
	surface        *surfaceWatch // what the program asks of the kernel (Spec.Surface); nil: not asked about
}

// Entered (Spec.WatchEntry), called once after cmd.Start: a channel closed
// when the init has exec'd the entry, or ended before it — the end of the
// sandbox's own start. nil without WatchEntry (a nil channel never fires).
func (h *Handle) Entered() <-chan struct{} {
	if h == nil || h.entryR == nil {
		return nil
	}
	if h.entryW != nil {
		h.entryW.Close()
		h.entryW = nil
	}
	ch := make(chan struct{})
	r := h.entryR
	go func() {
		defer close(ch)
		var b [1]byte
		for {
			if _, err := r.Read(b[:]); err != nil {
				return // EOF: the init's end closed at its exec (or its end); or Cleanup closed ours
			}
		}
	}()
	return ch
}

// NeedsRelay reports whether the init will hand back a TUN fd for an egress relay.
func (h *Handle) NeedsRelay() bool { return h != nil && h.ctrl != nil }

// SetupUserns must be called by the caller right after starting the sandbox
// process and before RecvTUN: in range-uid mode it writes the child's uid/gid
// maps (via newuidmap) and releases the init, which is blocked waiting for them.
// No-op (nil-safe) in single-uid mode or off Linux.
func (h *Handle) SetupUserns() error {
	if h != nil && h.surface != nil {
		h.surface.child.Close() // the init has its own by now
	}
	if h == nil || h.setup == nil {
		return nil
	}
	return h.setup()
}

// Started closes the parent's copies of the files the sandbox inherited, once
// cmd.Start has succeeded: Launch's own (the control socket's child end, the
// sync pipe's read end) and the caller's Spec.Agent and Spec.Lock. The
// sandbox holds its own copies from then on: a factory whose child end only
// the sandbox holds reports the sandbox's death to Dial, and a lock whose
// only other holder was xbind lives exactly as long as the sandbox does (a
// flock belongs to the open file description; xbind closes its fd, never
// LOCK_UN, which would release it for the sandbox too). Nil-safe; a second
// call does nothing.
func (h *Handle) Started() {
	if h == nil {
		return
	}
	for _, f := range append(h.own, h.given...) {
		f.Close()
	}
	h.own, h.given = nil, nil
}

// Cleanup releases the spec temp file and the control socket, and Launch's
// own child-side files if Started never ran. The caller's Spec.Agent and
// Spec.Lock stay the caller's until Started: when cmd.Start fails, the
// caller closes them.
func (h *Handle) Cleanup() {
	if h == nil {
		return
	}
	if h.cleanup != nil {
		h.cleanup()
	}
	if h.ctrl != nil {
		h.ctrl.Close()
	}
	if h.hold != nil {
		h.hold.Close()
	}
	for _, f := range h.own {
		f.Close()
	}
	h.own = nil
	for _, f := range []*os.File{h.entryR, h.entryW} {
		if f != nil {
			f.Close()
		}
	}
	h.entryR, h.entryW = nil, nil
	if h.surface != nil {
		h.surface.close()
	}
}

// HostResolver is the upstream DNS a relay forwards :53 queries to: the host's
// first nameserver (from /etc/resolv.conf), else a public default.
func HostResolver() string {
	if b, err := os.ReadFile("/etc/resolv.conf"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if ns, ok := strings.CutPrefix(strings.TrimSpace(line), "nameserver "); ok {
				ns = strings.TrimSpace(ns)
				if !strings.Contains(ns, ":") {
					return ns + ":53"
				}
				return "[" + ns + "]:53"
			}
		}
	}
	return "1.1.1.1:53"
}

// NetClient is one per-client link a net-provider tile terminates.
type NetClient struct {
	Name string `json:"name"` // the client component (for xbind's bookkeeping)
	Addr string `json:"addr"` // provider-side link address, e.g. "10.42.0.1/30"
}

// NetLink is one extra addressed link on the CLIENT side — a service tile's
// lan-ingress leg into a net provider's subnet (plans/ingress.md ING-6). The
// init creates a TUN per entry (address, no default route) and hands the fd
// to xbind, which splices it to the provider's matching client link.
type NetLink struct {
	Provider string `json:"provider"` // the net-provider tile terminating this link
	Slot     string `json:"slot"`     // the client's lan-ingress interface slot
	Addr     string `json:"addr"`     // client-side link address, e.g. "10.43.0.2/30"
}

// Bind is one mount into the sandbox root.
//
// When Mask is set, Src is ignored and Dst is instead covered with an empty
// tmpfs, hiding whatever is beneath it (systemd's InaccessiblePaths): the
// terminal masks the workspace's secrets (.xbin), resource/vault state (data),
// and other users' homes this way, so the read-only workspace bind can't be
// used to read them. RO seals the cover (nothing may nest); a read-write cover
// lets a deeper bind nest on top (the own $HOME under a masked homes/).
// The bind is always RECURSIVE (MS_BIND|MS_REC). Non-recursive was tried (to
// keep the workspace's per-resource gocryptfs "resenc" submounts out of a
// terminal's mount table) and is IMPOSSIBLE here: the sandbox is a rootless
// user namespace, so every inherited mount is LOCKED, and the kernel forbids a
// non-recursive bind of a subtree that has locked children (has_locked_children
// → EINVAL) exactly as it forbids unmounting them from inside (umount2 →
// EINVAL). Both directions are the same lock. So resenc submounts are carried
// in and their NAMES remain visible in mountinfo; their contents are still
// masked (see mountMask). Hiding the names needs resenc storage OUTSIDE the
// workspace tree — a separate change. (docs/isolation.md; plans/DECISIONS.md.)
//
// What Src and Sub promise (D257). The init opens a bind's source once and
// mounts the file it opened, never a path it resolves again, and the two
// forms differ in whose path it is:
//
//   - Src alone names a path whose EVERY component is xbind's or the
//     host's own: no sandbox can write, or replace, any directory entry on
//     it. The workspace root, a directory xbind made under .xbin/ or data/,
//     a person's home (homes/ holds only what xbind makes), a host device or
//     library. Links on the way are theirs and are followed; a last
//     component that is a link is bound when it leads to a file (a driver's
//     SONAME link) and refused when it leads to a directory. A sandbox may
//     write INSIDE what is bound; what it must not be able to touch is the
//     path to it.
//   - Src with Sub is for everything else — a tile's directory, a directory
//     inside one, a nested tile, a file in a resource: paths that a
//     session, an agent or a backend can rename or replace a component of.
//     Src is then a root of the first kind (the workspace root, a
//     resource's mount) and Sub a relative path beneath it that the init
//     resolves one component at a time without following a symlink (openat2
//     RESOLVE_BENEATH|RESOLVE_NO_SYMLINKS), binding the opened file through
//     /proc/self/fd. A symlink anywhere in the sub-path fails the start,
//     naming it, rather than show another host path at Dst — however late it
//     was put there. Beneath builds one from a path.
//
// A check of the path made earlier, by anyone, is a courtesy: by the time
// the init mounts, the directory may be a link. Code outside this package
// that writes a bind with a Src and no Sub says why the path is of the
// first kind on that line (`// bind-ok: <why>`; confine's TestNoPlainBind
// fails otherwise).
//
// Layout (with Spec.NoFollow) says Src is a directory whose own entries only
// xbind and the operator write, never a sandbox: a terminal's workspace root,
// whose homes/ may be the operator's symlink to another disk. A symlink
// directly in Src that a later mount point's path meets is followed, inside
// the new root, like one the image ships; one deeper in Src (in a tile's
// directory, which sandboxes write) still fails the start.
//
// Mount, when set, is a detached mount (Hold.Mount: a clone of an overlay
// held in a namespace of its own) that the init ATTACHES at Dst instead of
// binding Src — move_mount on the mount point it walked. Src then only
// says what kind of thing is mounted (a directory: SubMode, a VM's export)
// and is never bound: a Mount bind that cannot be attached fails the start,
// it never degrades to a bind of Src. Needs Spec.NoFollow. The file stays
// the caller's, who closes it once the sandbox has started (the init holds
// its own copy); Launch records its number in MountFD.
//
// Optional (with Spec.NoFollow: a root whose mount points are staged and
// walked) says the start does not depend on this bind: a read-only bind
// with a Sub whose source cannot be opened as Sub is walked — a symlink in
// the way, or nothing there — is left out, the init says so on stderr (the
// session's first lines) and goes on; what was at Dst stays. It is for what
// a sandbox is shown of somebody else's: a tile a member may read, whose
// path that tile's writers can swap when they like, must not be able to
// fail the reader's start. The path is still never followed. Anything a
// session depends on — its own directory, its home — stays strict.
//
// Follow says the LAST component of the source may be a symbolic link, and
// it is followed: the entry is one only xbind or the operator makes, in a
// directory no sandbox is given — a person's home, homes/<key>, which the
// operator may link to another disk. Every component before it is as
// always (with Sub: never a link), and the source is still opened once and
// mounted from what was opened. Never for an entry a sandbox could have
// made: that is the link the rest of this is about.
type Bind struct {
	Src    string `json:"src"`              // host path (as seen before pivot_root), every component xbind's or the host's own; unused when Mask
	Sub    string `json:"sub,omitempty"`    // relative path beneath Src, resolved without symlinks: all a sandbox may have touched
	Dst    string `json:"dst"`              // absolute path inside the new root
	RO     bool   `json:"ro"`               // remount read-only after binding (seal, if Mask)
	Mask   bool   `json:"mask,omitempty"`   // cover Dst with an empty tmpfs instead of binding Src
	Layout bool   `json:"layout,omitempty"` // Src's own entries are the host's (see above)

	Optional bool `json:"optional,omitempty"` // read-only with a Sub: left out, with a line on stderr, when its source can't be opened (see above)
	Follow   bool `json:"follow,omitempty"`   // the source's last component may be a link xbind or the operator made: followed (see above)

	Mount   *os.File `json:"-"`                 // a detached mount to attach at Dst (see above)
	MountFD int      `json:"mountFd,omitempty"` // Mount's number in the init (Launch fills it)
}

// SessionLeaf is Spec.SessionLeaf: Leaf is the base name of the cgroup the
// init must find itself in (the leaf xbind started it into: the split is
// made there and nowhere else) and MemMax the sessions' memory.max, bytes.
type SessionLeaf struct {
	Leaf   string `json:"leaf"`
	MemMax int64  `json:"memMax"`
}

// Beneath is the bind of the host path p, which is root or lies in it, at
// dst: root — a directory whose every component is xbind's or the host's
// own, the workspace root — is opened as it is named and the rest of p is
// walked from it without following a symlink (Bind.Sub). It is how a tile's
// directory, or anything in one, is bound: such a path is its writers' to
// replace, and a look at it before the launch says nothing about what is
// there when the init mounts. A p outside root gives a bind that fails the
// start, never a bind of p by its path.
func Beneath(root, p, dst string, ro bool) Bind {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		rel = ".." // not inside root: openSub refuses it
	}
	if rel == "." {
		return Bind{Src: root, Dst: dst, RO: ro} // bind-ok: the root itself, which the caller names as one whose components are xbind's or the host's own
	}
	return Bind{Src: root, Sub: filepath.ToSlash(rel), Dst: dst, RO: ro}
}

// Source is the host path b binds: Src, or Sub beneath it. For messages and
// comparisons; the init never resolves it as one path (bindSource).
func (b Bind) Source() string {
	if b.Sub == "" {
		return b.Src
	}
	return filepath.Join(b.Src, filepath.FromSlash(b.Sub))
}

// sortBinds orders binds ancestors-first (shallower Dst mounts earlier; stable
// within a depth, so equal-path binds keep caller order and the later one still
// shadows). This makes overlap nest correctly no matter how callers assemble
// the list: a broad read-only bind (e.g. an install prefix) added late can
// never mask an earlier read-write bind beneath it — the failure mode that made
// terminals' rw $HOME unreachable under a later ro /opt/xbin bind.
func sortBinds(binds []Bind) []Bind {
	out := append([]Bind(nil), binds...)
	sort.SliceStable(out, func(i, j int) bool {
		return bindDepth(out[i].Dst) < bindDepth(out[j].Dst)
	})
	return out
}

func bindDepth(dst string) int {
	return strings.Count(path.Clean("/"+strings.ReplaceAll(dst, "\\", "/")), "/")
}

// Spec describes one component sandbox. The parent (runner) fills it; the
// re-exec'd init consumes it to build the mount namespace and exec the backend.
type Spec struct {
	// Overlay rootfs: Lower is the base rootfs first, then any granted dep
	// dirs (all read-only). Upper/Work are the per-component writable layer; if
	// Upper is empty, init uses an internal tmpfs.
	Lower []string `json:"lower"`
	Upper string   `json:"upper,omitempty"`
	Work  string   `json:"work,omitempty"`

	Binds []Bind `json:"binds"` // component dir (ro), resources (rw), gateway socket, /dev nodes…

	Entry string   `json:"entry"` // absolute path inside the sandbox to exec
	Argv  []string `json:"argv"`  // full argv (Argv[0] is the program name)
	Env   []string `json:"env"`
	Cwd   string   `json:"cwd,omitempty"` // default "/"

	// Hostname, when set, is the sandbox's own hostname (its UTS namespace).
	Hostname string `json:"hostname,omitempty"`

	// Agent, when set, is the child end of a connection factory (NewFactory):
	// how xbind reaches an agent running as the entry. Launch passes it after
	// the control socket and the sync pipe and records its number in AgentFD.
	// The init keeps it from everything it starts (fuse-overlayfs) and hands
	// it to the entry alone: a namespace-mode entry gets `--fd N` (and
	// `--lock M`, below) appended to its argv, never an environment variable.
	// Lock, when set, is an O_RDONLY fd of the sandbox's state lock that xbind
	// has already flocked; Launch passes it after Agent (LockFD), and the init
	// leaves it inheritable, so the init — then the entry — and fuse-overlayfs
	// all hold the lock. Both stay the caller's until Handle.Started, which
	// closes xbind's copies; Launch never closes them, even when it fails.
	Agent *os.File `json:"-"`
	Lock  *os.File `json:"-"`

	// Exe, when set, is an open file of the program to run instead of a
	// path in the root: xbind's own embedded binary, extracted to a memfd
	// or a file of xbind's (internal/apptunnel/sidecar). Launch passes it
	// after Lock and records its number in ExeFD; the init keeps it from
	// everything it starts and execs /proc/self/fd/ExeFD once /proc is
	// mounted, with Argv as given (Entry is unused). It stays the caller's
	// until Handle.Started, like Agent.
	Exe *os.File `json:"-"`

	// WatchEntry asks Launch for Handle.Entered: a channel closed once the
	// init has exec'd the entry — the sandbox is set up and its program
	// starts — or has ended before it. (confine notes it in the trail of a
	// run that ran out of time: whether the time went into the sandbox's own
	// start or into the tool. The budget itself still covers both.)
	WatchEntry bool `json:"-"`

	// Bare makes the root an empty tmpfs instead of an overlay of a rootfs
	// (no Lower): a static program from Exe needs nothing but its binds,
	// /proc, /dev's few nodes and /tmp. The root is remounted read-only
	// once the binds are made, before pivot_root. With HostNet, the host's
	// /etc/resolv.conf and /etc/hosts are bound read-only (their symlinks
	// resolved on the host), never copied. A VM's root is bare the same way.
	Bare bool `json:"bare,omitempty"`

	// NoFollow marks a root that untrusted code writes and keeps (a tile
	// sandbox's or a terminal's persistent upper, a backend's environment
	// layer): every mount point the init makes in it — /proc, /tmp, /dev,
	// each bind's and mask's Dst, the pivot's .oldroot — is walked from the
	// root one component at a time without following a symlink, and made
	// where missing, so a symlink planted in the root can neither redirect a
	// mount nor make a directory or file on the host (before pivot_root an
	// absolute symlink resolves against the host's root). A symlink or a file
	// in the way fails the start, naming the path. A mask's path follows its
	// symlinks, inside the new root: a mask only covers, and what it covers
	// is what the path reaches in the sandbox. So does a path through a
	// Layout bind's own entries (the host wrote them, Bind.Layout). A file
	// mount point that is itself a symlink (an apt-installed nvidia-smi, a
	// Debian alternatives link) is covered, not followed: the bind lands on
	// the link, which the layer keeps. Off, the init makes mount
	// points by path (confine's throwaway sandboxes: nothing in their root
	// was written by a sandbox).
	NoFollow bool `json:"noFollow,omitempty"`

	// FollowBase (with NoFollow: terminals and backends) also follows a
	// symlink on a mount point's path that the base rootfs — the last Lower,
	// the image xbind was given — ships as it is: the same link to the same
	// target at the same path, resolved inside the new root, never against
	// the host's. A mount point then may pass the image's own /var/run →
	// /run or /lib → usr/lib; a symlink the sandbox made, or one it
	// changed, still fails the start. No effect on a VM (its root is a bare
	// tmpfs).
	FollowBase bool `json:"followBase,omitempty"`

	// RootHint (with NoFollow) ends the refusal of a mount point that a
	// symlink or a file is in the way of, in parentheses: where it lives and
	// how the sandbox's owner clears it (a terminal: reset its layer).
	RootHint string `json:"rootHint,omitempty"`

	// FuseWatch (tile sandboxes) makes a fuse-overlayfs root a process the
	// agent watches rather than a daemon: the init starts fuse-overlayfs in
	// the foreground (-f), waits until the new root is a FUSE mount (at most
	// 10 s; fuse-overlayfs exiting first fails the start with its output),
	// and appends `--fuse-pid P` to the agent's argv. The agent — PID 1, and
	// fuse-overlayfs's parent once the init has exec'd it — then ends the
	// sandbox (exit 3) when fuse-overlayfs does, instead of running on over a
	// root whose every access fails with ENOTCONN. Needs Agent. Off
	// (terminals, backends), fuse-overlayfs daemonizes as it always has; a
	// kernel overlay or a VM has nothing to watch.
	FuseWatch bool `json:"fuseWatch,omitempty"`

	// SessionLeaf (namespace-mode tile sandboxes, with an Agent) splits the
	// cgroup leaf the init was started into, before it starts anything: the
	// init — and so the agent and fuse-overlayfs — moves to its child agent/,
	// and the agent moves every session, held before its command runs, into
	// its child sessions/, capped at MemMax. At that cap the OOM killer
	// chooses among sessions alone, and the leaf's own cap keeps the agent's
	// reserve past it (sessionleaf_linux.go).
	SessionLeaf *SessionLeaf `json:"sessionLeaf,omitempty"`
	sessionsFD  int          // the init's own: sessions/cgroup.procs, open for the agent (--sessions-cgroup)

	// Rootless single-uid mapping: container uid/gid 0 → these host ids.
	HostUID int `json:"hostUid"`
	HostGID int `json:"hostGid"`

	// Net selects the network namespace mode. "" / "none" → an empty netns
	// (loopback only) = default-deny egress; the gateway socket is bind-mounted
	// in regardless. "relay" → TUN + userspace egress relay under a policy.
	// "splice" → a TUN whose fd xbind splices to a provider tile (plans/
	// interfaces.md) instead of running the relay on it.
	Net string `json:"net,omitempty"`

	// NetAddr/NetGw override the egress TUN's address/gateway (empty = the relay
	// defaults 10.0.2.15/24 via 10.0.2.2). A client spliced to a provider tile
	// puts its point-to-point link addresses here.
	NetAddr string `json:"netAddr,omitempty"`
	NetGw   string `json:"netGw,omitempty"`
	// NetClients are a net-provider tile's per-client links: init creates one
	// extra TUN per entry (its /30 provider-side address, no default route) and
	// hands each fd to xbind, which splices it to that client's egress TUN. The
	// egress TUN fd is sent first, then these in order.
	NetClients []NetClient `json:"netClients,omitempty"`
	// NetLinks are this component's own lan-ingress legs into provider tiles
	// (fd-passing order: egress TUN, NetClients, then these).
	NetLinks []NetLink `json:"netLinks,omitempty"`

	// HostNet skips the network namespace entirely — the process shares the host
	// network (unrestricted). For the owner plane (terminals), not components.
	HostNet bool `json:"hostNet,omitempty"`

	// MountGuard installs the terminal guard (termguard_linux.go) just before
	// exec: a seccomp filter that freezes the sandbox's mount table — nothing
	// mounted, unmounted, moved, cloned or re-flagged, by any of the calls
	// that can — so the masks over the workspace's secrets stay where the
	// init put them and its read-only binds stay read-only, although the
	// shell is root of the namespace that owns them. Set for tile terminals
	// and tile sandboxes. With it an unrestricted session also gives up
	// CAP_SYS_PTRACE, and /dev/fuse is taken out of its /dev.
	MountGuard bool `json:"mountGuard,omitempty"`
	// WideSurface leaves out the guard's SURFACE part — io_uring, and the
	// socket families and netlink protocols a terminal is refused — for an
	// operator who set XBIN_TERMINAL_SURFACE=wide. The mount part is not
	// optional. Meaningful with MountGuard.
	WideSurface bool `json:"wideSurface,omitempty"`

	// ReadGuard, if non-nil, applies a Landlock ruleset (before exec) denying
	// reads of file *contents* under the workspace secret dirs even if their
	// mount masks are peeled — the layer under the terminal guard's frozen
	// mount table — and, as every Landlock domain does, keeping the session
	// from tracing a process outside it. Where the kernel has Landlock the
	// guard installs or the session does not start; where it has none the
	// session starts without it unless ReadGuardRequired.
	ReadGuard *ReadGuardSpec `json:"readGuard,omitempty"`
	// ReadGuardRequired fails the start where the read guard cannot be
	// enforced because the kernel has no Landlock (the operator's
	// XBIN_REQUIRE_READ_GUARD=on). Where the kernel has Landlock, a guard
	// that does not install fails the start whatever this says.
	ReadGuardRequired bool `json:"readGuardRequired,omitempty"`

	// Unprivileged (set for tile backends, not terminals) drops all capabilities
	// and installs a seccomp block-list of privileged/system-damaging syscalls
	// (mount, module load, kexec, reboot, ptrace, bpf, …) before exec — so a
	// buggy or wedged tile can't reach past its own process. Terminals need the
	// caps (apt, nested namespaces) so they keep them and rely on the narrower
	// mount/read guards instead.
	Unprivileged bool `json:"unprivileged,omitempty"`

	// NetAdmin (only meaningful with Unprivileged) keeps the network-admin
	// capabilities — CAP_NET_ADMIN, CAP_NET_RAW, CAP_NET_BIND_SERVICE — instead
	// of dropping ALL of them, so a net-PROVIDER tile (a router/firewall that
	// splices other tiles' egress) can build its dataplane: routing tables,
	// ip_forward, AF_PACKET. Everything else is still dropped and the backend
	// seccomp block-list still applies. Gated by the admin-only cap:net-admin
	// grant (plans/interfaces.md, DECISIONS D18a) — never on by default, so an
	// ordinary tile stays fully unprivileged.
	NetAdmin bool `json:"netAdmin,omitempty"`

	// Containers (only meaningful with Unprivileged) makes a **container-host
	// tile** (admin-granted cap:containers, plans/containers.md): instead of
	// dropping all caps + the backend block-list, the backend KEEPS its
	// user-namespace capabilities (rootless podman needs CAP_SYS_ADMIN to build
	// nested user/mount/net namespaces and mount overlay/tmpfs/proc for each
	// container) and carries only a MINIMAL seccomp floor — just the
	// host-damaging syscalls (module load, kexec, reboot, swap, clock/acct).
	// The mount family, pivot_root, setns, mknod stay allowed (a container
	// runtime can't work without them); podman applies its own per-container
	// seccomp profile on top. Still rootless and in its own namespaces — no
	// host reach, no other-tile reach — and a backend carries no workspace-
	// secret masks (unlike a terminal), so no mount/read guard is needed.
	Containers bool `json:"containers,omitempty"`

	// Surface, when set, has xbind told when a plain backend (Unprivileged,
	// without FileCaps, NetAdmin or Containers, and not in a VM) uses a kernel
	// interface that the next release refuses (surface.go). Every call goes on
	// as without it. Ignored for any other sandbox, and where the kernel
	// doesn't let a filter ask (SurfaceWatchable).
	Surface *Surface `json:"surface,omitempty"`

	// TmpfsBytes, when > 0, sizes each tmpfs the init gives the sandbox to
	// write in — /tmp, /dev/shm and, without an Upper, the root's own
	// writable layer (and /dev itself to 1 MiB: nodes and links only) —
	// instead of the kernel's default (half of RAM each).
	// tmpfs pages are memory: an unsized one lets a sandbox without a cgroup
	// cap fill the host's. Set for runs of untrusted code that keep no state
	// (the preview browser, D234); 0 keeps today's mounts byte for byte.
	TmpfsBytes int64 `json:"tmpfsBytes,omitempty"`

	// NoCore: a process of the sandbox that crashes dumps no core
	// (noCoreDumps, before the init starts anything). Set for every confined
	// run (internal/confine): what xbind waits for. The kernel holds a
	// crashing process until the host's core handler has done with it, and
	// whoever waits for the process waits with it: on a busy machine
	// systemd was seen to take 20 s to start systemd-coredump. And a tool's
	// memory (a sign-in's token in git's) is no file for the host to keep.
	// Not for terminals and backends: a core is their owner's to want.
	NoCore bool `json:"noCore,omitempty"`

	// NoHugePages: the entry gets no transparent huge pages unless it asks
	// for them (noHugePages). Set for ordinary tile backends, which are small
	// and many. What isn't told so keeps what the system gives: a VM's guest,
	// terminals, tile sandboxes, builds, tiles with containers or GPUs.
	NoHugePages bool `json:"noHugePages,omitempty"`

	// FirstToGo: when memory runs out the kernel ends this one before any
	// other sandbox that isn't much larger (raiseOOMScore). Set for people's
	// instances of a tile: there may be hundreds, and together they may be what
	// filled it.
	FirstToGo bool `json:"firstToGo,omitempty"`

	// FileCaps (only meaningful with Unprivileged) is the profile of xbind's
	// own confined file tools on trees sandboxes wrote — du, rm -rf, cp -a of
	// an upper (internal/confine's Cmd.FSCaps). Instead of dropping every
	// capability it keeps the file ones (CHOWN, DAC_OVERRIDE, DAC_READ_SEARCH,
	// FOWNER, FSETID, SETFCAP), so files other (sub-)uids own, and modes their
	// owner locked, can be read, copied with their ownership and removed. The
	// block-list is the backend's minus mknodat (cp -a recreates whiteouts,
	// FIFOs and sockets; a device node still needs CAP_MKNOD, which is gone),
	// and nested user namespaces are pinned to zero. The caps reach only files
	// mapped into the sandbox's user namespace, under its binds
	// (filecaps_linux.go). Wins over NetAdmin and Containers.
	FileCaps bool `json:"fileCaps,omitempty"`

	// Restricted (set for untrusted, non-admin *user* terminals) hardens a
	// terminal beyond the mount/read guards without breaking `apt`: init pins
	// the user namespace to zero nested user/mount namespaces (the ucount knobs
	// under /proc/sys/user, which block creation inside the kernel regardless of
	// clone/clone3/unshare — immune to clone3's unfilterable flags), then drops
	// CAP_SYS_ADMIN and CAP_SYS_RESOURCE (plus other dangerous caps) while KEEPING
	// the file/ownership caps dpkg needs, and installs a seccomp filter denying
	// the ns-creating syscalls as belt-and-suspenders. Net: a rogue shell can't
	// `unshare -Ur` into a fresh userns to regain CAP_SYS_ADMIN and mount over its
	// masks — yet `apt install` still works. (plans/DECISIONS.md D18; isolation.md.)
	Restricted bool `json:"restricted,omitempty"`

	// Hold, when set, makes this no sandbox at all but a HOLD
	// (hold_linux.go): the init — in the namespaces and with the uid
	// mapping every sandbox of this xbind gets — mounts one overlay (D245)
	// or a stack, a gocryptfs volume and the overlays over it (D254), on a
	// private tmpfs, pivots into it, and serves detached clones of the
	// mounts over a socket Launch makes (HoldFD). Nothing else of the spec
	// is used but HostUID/HostGID, Lock and Debug. StartHold builds it.
	Hold *HoldSpec `json:"hold,omitempty"`
	// Stall, in tests only (testHoldStall): a hold's init stops right
	// after reporting this step of its start (holdsteps_linux.go).
	Stall string `json:"stall,omitempty"`

	// VM, when set, makes this a VM sandbox (plans/vm-sandbox.md): the
	// namespace sandbox becomes the rootless jail around a Firecracker microVM.
	// The root is a bare tmpfs (no Lower), /dev/kvm is bound in, the egress
	// TUN is routed to a TAP the guest NIC sits on, Entry is the shim
	// (`bx __vm-host`), which reads this spec from VMSpecPath, and the
	// lockdown is the VM profile (vmLockdown) whatever the other flags say.
	// internal/vm builds it from an ordinary Spec (vm.Apply).
	VM *proto.HostSpec `json:"vm,omitempty"`

	// The following are filled by Launch (not the caller) to carry runtime wiring
	// to the re-exec'd init:

	// SyncFD, if non-zero, is an fd the init blocks on until the parent has
	// written its uid/gid maps (range mapping via newuidmap). 0 = maps are
	// already set (single-uid mode) and the init proceeds immediately.
	SyncFD int `json:"syncFd,omitempty"`
	// CtrlFD is the fd of the relay TUN fd-passing socket (0 = no relay).
	CtrlFD int `json:"ctrlFd,omitempty"`
	// AgentFD and LockFD are Agent's and Lock's numbers in the init (0 =
	// none).
	AgentFD int `json:"agentFd,omitempty"`
	LockFD  int `json:"lockFd,omitempty"`
	// ExeFD is Exe's number in the init (0 = run Entry).
	ExeFD int `json:"exeFd,omitempty"`
	// HoldFD is the hold's socket in the init (Hold).
	HoldFD int `json:"holdFd,omitempty"`
	// EntryFD is the write end of WatchEntry's pipe in the init (0 = none):
	// close-on-exec from the init's start (initFDs), so it closes when the
	// init execs the entry or ends, and nothing the init starts holds it.
	EntryFD int `json:"entryFd,omitempty"`
	// SurfaceFD is the init's end of the socket it hands the filter's
	// listener over (Surface; 0 = the plain filter), its alone like EntryFD.
	SurfaceFD int `json:"surfaceFd,omitempty"`
	// BaseDir is where the init makes the mount point of its private tmpfs
	// (privateBase): a directory only xbind writes (SetBaseDir), "" = the
	// temp directory.
	BaseDir string `json:"baseDir,omitempty"`
	// FuseOverlay, when non-empty, is the path to a fuse-overlayfs binary the
	// init mounts the root with (supports redirect_dir/metacopy that unprivileged
	// kernel overlayfs forbids, so `apt install` etc. work). "" = kernel overlay.
	FuseOverlay string `json:"fuseOverlay,omitempty"`
	// KernelRoot asks for the kernel's own overlay as the root where the
	// kernel mounts one in this sandbox's user namespace (Linux 5.11), and
	// fuse-overlayfs only where it does not: for a throwaway root that
	// nothing is installed into — a confined tool run (git, go, du). Such
	// a root then costs one mount, not a FUSE server started and torn down
	// for every run (which no machine does much faster than forty times a
	// second, whatever its size). It applies only to a root without an
	// Upper of its own: a kept layer is mounted by the driver that wrote
	// it. Not for a terminal's or a backend's root — there fuse-overlayfs
	// is what lets a directory of the rootfs be renamed (apt install).
	KernelRoot bool `json:"kernelRoot,omitempty"`
	// Debug makes the init emit a `[sbx] <step>` trace to stderr (a terminal's
	// PTY / a backend's log pipe) so a sandbox that dies before its entrypoint
	// is diagnosable step by step. Set per-daemon via XBIN_SANDBOX_DEBUG=1
	// (picked up in Launch); pure instrumentation, no behavior change.
	Debug bool `json:"debug,omitempty"`
}

// ReadGuardSpec parameterizes the terminal read guard (Landlock). All paths are
// as seen inside the sandbox (== their host paths for the workspace).
type ReadGuardSpec struct {
	Root       string   `json:"root"`       // workspace root (e.g. /workspace)
	SecretDirs []string `json:"secretDirs"` // basenames under Root to deny reading (.xbin, data, homes)
	AllowUnder []string `json:"allowUnder"` // absolute paths kept readable (own $HOME under homes/)
}

// Protections reports which terminal-hardening mechanisms the running kernel
// supports, so the admin console can show whether tile terminals are actually
// guarded (docs/isolation.md). DetectProtections probes it.
type Protections struct {
	Seccomp     bool `json:"seccomp"`     // mount guard installable (seccomp filter mode)
	Landlock    bool `json:"landlock"`    // read guard installable
	LandlockABI int  `json:"landlockAbi"` // Landlock ABI version (0 = none)
	// The operator's settings (SetTerminalHardening): tile terminals do not
	// start without the read guard, and the surface part of the terminal
	// guard is left out. A session that runs on a kernel with Landlock has
	// the read guard — one that could not install it did not start — so
	// Landlock here is every running tile terminal's answer too.
	ReadGuardRequired bool `json:"readGuardRequired"`
	WideSurface       bool `json:"wideSurface"`
}

// terminalHardening is the operator's part of the terminal guards
// (XBIN_REQUIRE_READ_GUARD, XBIN_TERMINAL_SURFACE), set once at boot and
// read by every launch.
var terminalHardening struct {
	requireReadGuard, wideSurface atomic.Bool
}

// SetTerminalHardening sets the operator's part of the terminal guards for
// every sandbox launched from here on: requireReadGuard refuses to start a
// session that has a read guard to install on a kernel without Landlock;
// wideSurface leaves the surface part of the terminal guard out
// (Spec.WideSurface). Neither touches the mount part.
func SetTerminalHardening(requireReadGuard, wideSurface bool) {
	terminalHardening.requireReadGuard.Store(requireReadGuard)
	terminalHardening.wideSurface.Store(wideSurface)
}

// applyTerminalHardening puts the operator's settings into a spec about to
// be launched.
func (s *Spec) applyTerminalHardening() {
	if s.MountGuard && terminalHardening.wideSurface.Load() {
		s.WideSurface = true
	}
	if s.ReadGuard != nil && terminalHardening.requireReadGuard.Load() {
		s.ReadGuardRequired = true
	}
}

// tmpfsSize is the mount option that sizes a tmpfs of this sandbox, "" for
// the default.
func (s *Spec) tmpfsSize() string {
	if s.TmpfsBytes <= 0 {
		return ""
	}
	return ",size=" + strconv.FormatInt(s.TmpfsBytes, 10)
}

// HoldSpec is what a hold mounts and hands out (Spec.Hold). It is one of
// two things:
//
// ONE OVERLAY over host directories (D245: a home's copy-on-write layer) —
// Lower read-only beneath Upper, with Work as the overlay's work
// directory: host paths, Upper and Work directories xbind made on one
// filesystem. Fuse is the fuse-overlayfs binary to serve it with ("" = the
// kernel's overlayfs, with user xattrs). Hold.Mount clones it.
//
// A STACK (D254: an encrypted home) — Volume, a gocryptfs volume the hold
// mounts for itself, and the named Overlays over directories INSIDE it,
// always the kernel's. Lower, Upper, Work and Fuse are then empty.
// Hold.MountOf clones an overlay by its name, Hold.Raw the volume itself,
// Hold.AddOverlay and Hold.DropOverlay change the set while it runs.
type HoldSpec struct {
	Lower string `json:"lower,omitempty"`
	Upper string `json:"upper,omitempty"`
	Work  string `json:"work,omitempty"`
	Fuse  string `json:"fuse,omitempty"`

	Volume   *HoldVolume   `json:"volume,omitempty"`
	Overlays []HoldOverlay `json:"overlays,omitempty"`
}

// HoldVolume is the gocryptfs volume of a stack. Cipher is the host
// directory that holds its ciphertext (bound into the hold; never mounted
// anywhere the host sees); Bin is the gocryptfs binary — xbin's build,
// which takes -xbin-fuse-fd (hack/gocryptfs-patches/0002): the hold's
// init opens /dev/fuse and mounts the filesystem itself, without
// allow_other, and gocryptfs serves that fd. Key is the read end of a
// pipe that holds the volume's password and a newline, and nothing else:
// the init hands it to gocryptfs (-passfile) and never reads it. It stays
// the caller's until the hold has started (Handle.Started closes it).
//
// Init makes this hold no hold at all but the one run that CREATES the
// volume: `gocryptfs -init` on Cipher — which must be an empty directory —
// in the hold's namespaces, and nothing is mounted (sandbox.InitVolume).
//
// Finishes: this gocryptfs keeps an undo log for SQLite's files
// (hack/gocryptfs-patches/0010), and on SIGUSR2 takes it away and ends
// (Hold.End). NoUndo: it is to keep none.
type HoldVolume struct {
	Cipher   string   `json:"cipher"`
	Bin      string   `json:"bin"`
	Init     bool     `json:"init,omitempty"`
	NoUndo   bool     `json:"noUndo,omitempty"`
	Finishes bool     `json:"-"`
	Key      *os.File `json:"-"`
	KeyFD    int      `json:"keyFd,omitempty"` // Key's number in the init (Launch fills it)
}

// HoldOverlay is one named overlay of a stack. Upper and Work are
// directories inside the volume, relative to its root (plain segments:
// "home", "copies/<id>/upper"), made where missing; they must not lie in
// one another. Lower is a directory inside the volume too, bound
// read-only beneath the overlay — or "" for an EMPTY lower: the overlay
// then shows exactly what is in Upper and every write lands there (a
// person's own home). Mode is the mode a missing Upper is made with (0 =
// 0700).
type HoldOverlay struct {
	Name  string `json:"name"`
	Lower string `json:"lower,omitempty"`
	Upper string `json:"upper"`
	Work  string `json:"work"`
	Mode  uint32 `json:"mode,omitempty"`
}

// HoldOptions are what a hold is started with besides its spec. HostUID
// and HostGID are what root in the hold maps to (os.Getuid, os.Getgid),
// as for every sandbox. Lock, when set, is an O_RDONLY fd of a lock file
// the caller has already flocked: the hold's init — and what it starts —
// holds it for as long as the hold lives, and the caller's copy is closed
// once the hold has started (Spec.Lock). Cgroup, when set, is a cgroup
// directory open O_DIRECTORY that the hold is started straight into
// (cgroup.Manager.Prepare); it stays the caller's.
type HoldOptions struct {
	HostUID, HostGID int
	Lock             *os.File
	Cgroup           *os.File
}

// HoldStillRunning is the error of a hold's start, or of a volume's
// creation, whose process could NOT BE ENDED afterwards: it — and whatever
// it was given, a volume's key among it — may still be there. Done closes
// once it is gone. Whoever cares that a key is out of memory (a vault's
// seal) asks for this with errors.As and does not take the failure for an
// ordinary one.
type HoldStillRunning struct {
	Err  error
	Done <-chan struct{}
}

func (e *HoldStillRunning) Error() string { return e.Err.Error() }
func (e *HoldStillRunning) Unwrap() error { return e.Err }

// The overlay flavours a hold mounts (internal/layers' stamp values).
const (
	HoldFuse   = "fuse"
	HoldKernel = "kernel"
)

// Flavour is the overlay flavour h mounts.
func (h HoldSpec) Flavour() string {
	if h.Fuse != "" {
		return HoldFuse
	}
	return HoldKernel
}

// holdSegment is one segment of a path inside a volume, and an overlay's
// name: nothing a mount option or a path could read as more than a name.
var holdSegment = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// HoldUpperInUse is what a hold says when an overlay cannot be mounted
// because an earlier mount of its upper is still alive.
const HoldUpperInUse = "its upper directory is still in use by an earlier mount of it (a process holds a file of that one open)"

// HoldName reports whether name can name an overlay of a stack.
func HoldName(name string) bool { return holdSegment.MatchString(name) }

// holdPath reports whether p is a path inside a volume as a stack takes
// it: relative, a few plain segments.
func holdPath(p string) bool {
	segs := strings.Split(p, "/")
	if p == "" || len(segs) > 8 {
		return false
	}
	for _, seg := range segs {
		if !holdSegment.MatchString(seg) {
			return false
		}
	}
	return true
}

// within reports whether path a is b or lies in it.
func within(a, b string) bool { return a == b || strings.HasPrefix(a, b+"/") }

// Check reports what is wrong with an overlay of a stack.
func (o HoldOverlay) Check() error {
	switch {
	case !HoldName(o.Name):
		return fmt.Errorf("the overlay's name %q is not a plain name", o.Name)
	case !holdPath(o.Upper) || !holdPath(o.Work) || (o.Lower != "" && !holdPath(o.Lower)):
		return fmt.Errorf("overlay %s: its directories are not plain paths inside the volume", o.Name)
	case within(o.Upper, o.Work) || within(o.Work, o.Upper):
		return fmt.Errorf("overlay %s: its upper and work directories lie in one another", o.Name)
	case o.Lower != "" && (within(o.Upper, o.Lower) || within(o.Work, o.Lower) || within(o.Lower, o.Upper) || within(o.Lower, o.Work)):
		return fmt.Errorf("overlay %s: its lower lies in its upper or work directory, or they in it", o.Name)
	case o.Mode&^0o777 != 0:
		return fmt.Errorf("overlay %s: mode %o", o.Name, o.Mode)
	}
	return nil
}

// Check reports what is wrong with a hold's spec, before anything is
// started: it is one overlay over host paths, or a stack — never a mix.
func (h HoldSpec) Check() error {
	if h.Volume == nil {
		if len(h.Overlays) > 0 {
			return errors.New("named overlays need a volume")
		}
		return nil
	}
	if h.Lower != "" || h.Upper != "" || h.Work != "" || h.Fuse != "" {
		return errors.New("a hold with a volume has named overlays only")
	}
	if !filepath.IsAbs(h.Volume.Cipher) || !filepath.IsAbs(h.Volume.Bin) {
		return errors.New("the volume's cipher directory and gocryptfs are absolute paths")
	}
	if h.Volume.Key == nil {
		return errors.New("the volume has no key")
	}
	if h.Volume.Init {
		if len(h.Overlays) > 0 {
			return errors.New("a run that creates a volume mounts nothing")
		}
		return nil
	}
	seen := map[string]bool{}
	for _, o := range h.Overlays {
		if err := o.Check(); err != nil {
			return err
		}
		if seen[o.Name] {
			return fmt.Errorf("overlay %s is named twice", o.Name)
		}
		seen[o.Name] = true
	}
	return nil
}
