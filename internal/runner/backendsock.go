package runner

// backendsock.go — how xbind reaches a generation's listener (the proxy's
// every request, the health check). The socket lives in the generation's
// run directory, <RunDir>/<CompKey | d-… | p-…>/g<N>.sock, which the
// generation's sandbox has read-write (sandboxcmd.go: the backend makes its
// listener there) — and so does every other generation of the same
// instance, at the same path. Dialing that name followed whatever the
// backend put there: a link to another tile's socket delivered the request
// — with the X-XBin-Role/User/User-Level xbind set for this tile's caller —
// to that tile, whose backend trusts them (sweep 2026-11-27, H1).
//
// Two checks, each with its own reach:
//
//  1. The name (fsutil.DialUnixIn): the socket is opened beneath RunDir
//     with no link anywhere — not the instance directory, not the socket's
//     own name — must be a socket, and is connected to through the fd that
//     open returned, so a name swapped afterwards changes nothing. What is
//     then reached is a socket inode with a directory entry in this
//     instance's run directory. Nobody else can put one there: the
//     directory is bound into this instance's sandboxes alone (each
//     instance's is a sibling under RunDir, which no sandbox sees); a hard
//     link or a rename of another backend's socket into it needs that
//     socket's name inside the sandbox's own mounts and fails with EXDEV
//     across mounts anyway (link(2), rename(2): even the same filesystem
//     bound twice); a mount made inside the sandbox stays in its own mount
//     namespace (the sandbox's root is private, init_linux.go), never on the
//     host path xbind opens; and xbind makes no socket of its own there (a
//     VM's host-side socket is made by the shim inside the same sandbox).
//     This alone defeats the attack across tiles, deployments and
//     partitions, in either uid mode.
//
//  2. The listener (listenerOf, Linux): what the name does not tell apart
//     is which generation of the instance made the socket, or anything that
//     shares the directory by accident — two tiles whose CompKeys collide
//     (24 characters of the path and 32 bits of hash) share a run
//     directory, and the other's backend could bind under this one's
//     socket name. So the peer is checked too: SO_PEERCRED names the
//     process that called listen(2) on the socket connected to (its creds
//     are fixed then; the kernel translates the pid into xbind's pid
//     namespace), and that process must be in the generation's own pid
//     namespace — every sandbox is started in a new one (CLONE_NEWPID,
//     sandbox/launch_linux.go), which xbind pins by an open fd of its init's
//     /proc/<pid>/ns/pid taken right after the start, before anything could
//     reap it — or in a pid namespace nested in it. uids prove nothing here
//     in either mode: a sandbox's root is xbind's own uid on the host, in
//     single-uid mode and in range mode alike, and range mode maps the same
//     sub-uid range into every sandbox. A generation without a sandbox
//     (isolation off: it runs as xbind, and could reach anything xbind
//     can) has no namespace to check, and gets check 1 only.
//
// What the check costs a legitimate backend: its listener must stay open
// in a process that is alive — a server whose listening process handed the
// socket to a child and exited (a daemonizing double fork, a zero-downtime
// self-upgrade that passes the fd on) is refused with that reason. Nothing
// xbind ships, and no SDK, does that: Serve listens in the backend's own
// process. Both checks run once per new connection; pooled connections
// (the proxy's transports) are reused as before.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// errNotThisGeneration is a socket whose listener is not a process of the
// generation that was dialed.
var errNotThisGeneration = errors.New("the socket's listener is not this generation's backend")

// backendSock is where xbind reaches one generation's listener.
type backendSock struct {
	root string // RunDir: the trust boundary, xbind's own
	rel  string // <instance dir>/g<N>.sock beneath it
	// pidns pins the generation's sandbox pid namespace (an open
	// /proc/<init>/ns/pid); nil for a generation without a sandbox. Closed
	// when the generation's process has ended.
	pidns *os.File
}

// dial connects to the generation's own listener, or fails without sending
// anything: every error is a *net.OpError with Op "dial" (the proxy resends
// a request whose dial failed, rerouting).
func (s backendSock) dial(ctx context.Context) (net.Conn, error) {
	c, err := fsutil.DialUnixIn(ctx, s.root, s.rel)
	if err != nil {
		return nil, err
	}
	if s.pidns != nil {
		if err := listenerOf(c, s.pidns); err != nil {
			c.Close()
			return nil, &net.OpError{Op: "dial", Net: "unix",
				Addr: &net.UnixAddr{Name: filepath.Join(s.root, s.rel), Net: "unix"}, Err: err}
		}
	}
	return c, nil
}

// sockOfInst is where inst's listener is: what spawnSetup named for it, or,
// for a generation the runner didn't spawn itself (the state-machine tests'
// engine), its socket's directory as the root.
func sockOfInst(inst *instance) backendSock {
	if inst.listen.root != "" {
		return inst.listen
	}
	return sockAt(inst.sock)
}

// sockAt is the socket at path, its own directory the trust boundary.
func sockAt(path string) backendSock {
	return backendSock{root: filepath.Dir(path), rel: filepath.Base(path)}
}

// Dial connects to the generation's own listener (backendsock.go): never
// through a link at its socket's name, never to a non-socket, and — for a
// sandboxed generation — never to a listener outside its sandbox.
func (g Gen) Dial(ctx context.Context) (net.Conn, error) {
	if g.inst == nil {
		return nil, &net.OpError{Op: "dial", Net: "unix", Err: errors.New("no generation")}
	}
	return sockOfInst(g.inst).dial(ctx)
}

// startedListener is where a generation that just started, its process pid,
// listens: rel beneath RunDir, and — when it runs in a sandbox — the
// sandbox's pid namespace, pinned now, before anything could reap the
// init (the runner's unreaped child holds the pid). Under isolation a
// generation whose namespace can't be pinned doesn't start: its listener
// could never be told from another's.
func (r *Runner) startedListener(sandboxed bool, pid int, rel string) (backendSock, error) {
	s := backendSock{root: r.RunDir, rel: rel}
	if sandboxed {
		ns, err := pinPidNS(pid)
		if err != nil {
			return backendSock{}, err
		}
		s.pidns = ns
	}
	return s, nil
}

// pinPidNS opens the pid namespace of a sandbox's init, pid: the namespace
// its every process starts in. Called right after the start, while the
// runner's unreaped child holds the pid.
func pinPidNS(pid int) (*os.File, error) {
	f, err := os.Open(fmt.Sprintf("/proc/%d/ns/pid", pid))
	if err != nil {
		return nil, fmt.Errorf("the sandbox's pid namespace: %w", err)
	}
	return f, nil
}
