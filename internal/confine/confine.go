// Package confine runs the tools xbind needs on workspace data — git, the Go
// toolchain — inside a throwaway sandbox, never with xbind's own privileges
// (D78, docs/isolation.md §Confined tool runs).
//
// Why: a tile directory, and a user's home, are written from inside sandboxes
// (terminals, coding agents, backends' setup). A tool xbind runs there reads
// that content as configuration — git runs whatever a repo's .git/config
// names as core.fsmonitor or a filter, `go build` runs git for VCS stamping —
// so a host-side run turns "write access to my tile" into "code execution as
// xbind": every tile's vault, every user's data. Here the tool runs in a
// fresh sandbox over the base rootfs with only the directories it needs
// bound in, no capabilities, and no network unless asked; whatever the
// content makes it do stays inside.
//
// Configure (at boot, when isolation is on) turns it on. A workspace running
// without isolation has no sandbox at all — its terminals and backends
// already run as the xbind user — so there Run executes the tool directly,
// with the same hardened environment. With isolation on, a sandbox that will
// not start is an error: Run never falls back to the host.
//
// The rule this package exists for is enforced by TestNoDirectExec: daemon
// code may not exec a program except through here, or at a call site that
// says why it is safe (`// exec-ok: <reason>`).
package confine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/sandbox/relay"
)

var (
	mu     sync.RWMutex
	rootfs string // "" = isolation off: tools run directly
)

// Configure turns confinement on: tools run in sandboxes over this rootfs
// (an unpacked base image with git; the same one terminals use).
func Configure(rootfsDir string) {
	mu.Lock()
	rootfs = rootfsDir
	mu.Unlock()
}

// Isolated reports whether tools run sandboxed (isolation is on).
func Isolated() bool {
	mu.RLock()
	defer mu.RUnlock()
	return rootfs != ""
}

// Net is a confined run's network.
type Net int

const (
	NetNone     Net = iota // an empty network namespace (the default)
	NetInternet            // egress to public addresses through the relay (module downloads)
	NetHost                // the host's network (a fetch an operator asked for: import from a URL)
)

// Cmd is one confined run. Paths are host paths; every bind lands at the
// same path inside, so tools print paths the caller understands — except
// where the run asks for another path to be shown there (DirFrom, At) or
// for a detached mount to be attached (Mounted), which only a sandbox can
// do: a direct run refuses those (ErrNeedsIsolation).
//
// Whose path a bind names (D257, sandbox.Bind): Dir, DirFrom and the binds
// made by RO, RW and At are opened as they are named, so every component of
// such a path must be xbind's or the host's own — a store under data/, a
// directory xbind made under .xbin/, the toolchain. A tile's directory, or
// anything in one, is not: a session there replaces a component with a link
// whenever it likes, whatever a check found earlier. Those are named with
// the root they lie in — Root for Dir, ROIn, RWIn and AtIn for binds — and
// are walked from it without following a link; one in the way fails the run,
// naming the path. TestNoPlainBind keeps daemon code to this: a plain path
// carries `// bind-ok: <why every component is xbind's own>`.
type Cmd struct {
	Argv    []string       // Argv[0] is looked up in PATH (the sandbox's, or the host's when direct)
	Dir     string         // working directory; bound read-write unless ReadOnlyDir
	DirFrom string         // host path mounted at Dir (default Dir itself); needs isolation
	Binds   []sandbox.Bind // more mounts (read-only, masks, At, Mounted, …); Dir's bind is added for you
	// Root, when set, is a directory whose every component is xbind's or the
	// host's own — the workspace root — that the source of Dir's bind (Dir,
	// or DirFrom when set) is, or lies in: the sandbox opens Root as it is
	// named and walks the rest without following a symlink (sandbox.Beneath).
	// Set it whenever Dir is a tile's directory or lies in one. A source
	// outside Root fails the run. Isolation off: there is no sandbox, but
	// the tool is still started in Dir opened from Root without following
	// a link, or not at all (directDir).
	Root  string
	Env   []string // on top of a minimal PATH/HOME/LANG (direct: on top of xbind's env minus GIT_*)
	Net   Net
	Stdin io.Reader
	// Stdout, when set, gets the tool's stdout as it comes — nothing of it
	// is kept, so no bound applies (MaxOutput, Truncate, the runs' total):
	// for a stream xbind passes on (a deleted tile's recovery archive, a
	// tar the tool makes, D352). A writer that fails ends the copy, and the
	// tool meets a closed pipe. Result.Stdout is empty.
	Stdout io.Writer

	ReadOnlyDir bool          // bind Dir read-only
	Timeout     time.Duration // 0 = 2 minutes

	// MaxOutput bounds what the run keeps of each stream: 0 =
	// DefaultMaxOutput (1 GiB — far past what a tool says of a real tile,
	// so the bound is never what stops honest work). A tool run on a tile's
	// data says as much as the tile's writer makes it say, and xbind holds
	// it in memory. Stdout past the bound fails the run: the tool is ended
	// there and Run answers the first MaxOutput bytes with an
	// *OutputCapError (ErrOutputCap) — a listing scanned for what to
	// refuse, or output parsed into a decision, is never decided on cut
	// short. Stderr — diagnostics — past it (and past 64 MiB whatever the
	// bound) is dropped, the tool runs on.
	//
	// What all runs in flight keep TOGETHER is bounded too (4 GiB): a run
	// whose stdout no longer fits fails the same way (OutputCapError.Total),
	// Truncate or not — a bound a run may reach alone is no bound on xbind's
	// memory when a tile's writer can start many.
	MaxOutput int
	// Truncate keeps the first MaxOutput bytes of stdout and drops the
	// rest, with no error: for output that is only shown, a tool whose exit
	// status is the answer (its stdout unread), or a caller that asks for
	// limit+1 to tell "too much" itself. The tool is neither blocked nor
	// ended; its exit status means what it meant.
	Truncate bool

	// FSCaps runs the tool with the file capabilities instead of none
	// (sandbox.Spec.FileCaps): for du, rm and cp -a of a tree sandboxes
	// wrote (tree.go), which can hold files of other (sub-)uids and modes
	// their owner locked. Only for fixed tools whose argv no tree content
	// steers. Isolation off: no effect (a direct run is xbind).
	FSCaps bool

	// TmpfsBytes sizes the sandbox's writable tmpfs mounts (/tmp, /dev/shm,
	// the root's layer; sandbox.Spec.TmpfsBytes): for a run of untrusted
	// code. 0 = the default. Isolation off: no effect.
	TmpfsBytes int64

	// Cgroup, when set, is a cgroup directory (open O_DIRECTORY:
	// cgroup.Manager.Prepare) the sandbox is started straight into —
	// clone3's CLONE_INTO_CGROUP — so its limits bind everything the run
	// forks from its first instruction (the preview browser's memory cap,
	// D234). It stays the caller's to close. Isolation off: no effect.
	Cgroup *os.File
}

// Result is what a run printed.
type Result struct {
	Stdout, Stderr []byte
}

// ExitError is a run that exited non-zero (Code) — most tools' "no".
type ExitError struct {
	Code   int
	Stderr string
}

func (e *ExitError) Error() string {
	if e.Stderr != "" {
		return e.Stderr
	}
	return fmt.Sprintf("exit status %d", e.Code)
}

// ExitCode reports a run's non-zero exit code.
func ExitCode(err error) (int, bool) {
	var ee *ExitError
	if errors.As(err, &ee) {
		return ee.Code, true
	}
	return 0, false
}

// ErrOutputCap: a run's stdout said more than its bound (Cmd.MaxOutput),
// and the tool was ended there. Every *OutputCapError matches it.
var ErrOutputCap = errors.New("confined run: the tool said more than its output bound")

// OutputCapError is a run whose Stream said more than Max bytes: Run kept
// the first Max of them and ended Tool (Argv[0]'s base name) there. Total:
// it was ended short of Max, because the runs in flight together kept as
// much as xbind holds of them all.
type OutputCapError struct {
	Tool   string
	Stream string // "stdout": stderr past its bound is dropped, never an error
	Max    int
	Total  bool
}

func (e *OutputCapError) Error() string {
	if e.Total {
		return fmt.Sprintf("%s stopped: the tools xbind is running have together said more than %s", e.Tool, sizeWords(totalMax))
	}
	return fmt.Sprintf("%s said more than %s: stopped", e.Tool, SizeWords(e.Max))
}

func (e *OutputCapError) Is(target error) bool { return target == ErrOutputCap }

// DefaultMaxOutput is a run's bound where its Cmd names none
// (Cmd.MaxOutput): 1 GiB.
const DefaultMaxOutput = 1 << 30

// maxStderr bounds a run's stderr whatever its MaxOutput: diagnostics, of
// which an error's words show the end.
const maxStderr = 64 << 20

// totalMax bounds what every run in flight keeps, together (held): four
// runs at the default bound. A var for the tests.
var totalMax int64 = 4 << 30

// held is how many bytes the runs in flight keep now. A run takes room for
// what it keeps (holdOutput) and gives it all back when it returns — its
// Result is the caller's from there.
var held atomic.Int64

// holdOutput takes room for n more kept bytes; false, and nothing taken,
// where the runs together are at their bound.
func holdOutput(n int) bool {
	if held.Add(int64(n)) > totalMax {
		held.Add(-int64(n))
		return false
	}
	return true
}

// SizeWords is n bytes as a person reads a bound: "1 GiB", "64 MiB",
// "64 KiB", or the bytes when it is no whole number of any.
func SizeWords(n int) string { return sizeWords(int64(n)) }

func sizeWords(n int64) string {
	switch {
	case n >= 1<<30 && n%(1<<30) == 0:
		return fmt.Sprintf("%d GiB", n>>30)
	case n >= 1<<20 && n%(1<<20) == 0:
		return fmt.Sprintf("%d MiB", n>>20)
	case n >= 1<<10 && n%(1<<10) == 0:
		return fmt.Sprintf("%d KiB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}

// ErrUnavailable: isolation is on but the sandbox could not be set up.
var ErrUnavailable = errors.New("confined run: the sandbox could not start")

// ErrNeedsIsolation: a direct run (isolation off) was asked to show a host
// path at another destination — DirFrom other than Dir, or a bind made by At.
// Without a mount namespace the tool would run on what lies at the
// destination on the host (the work tree, not the checkpoint), so the run is
// refused before anything starts: D78 never degrades to the host (D119h).
var ErrNeedsIsolation = errors.New("confined run: this job shows another path at its destination and needs --isolate")

// directWaitDelay is how long a direct run's Wait waits for the tool's
// pipes once it was killed (exec.Cmd.WaitDelay).
const directWaitDelay = 5 * time.Second

const sandboxPATH = "/usr/local/go/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// Run executes c: in a sandbox when isolation is on, else directly.
func Run(ctx context.Context, c Cmd) (Result, error) {
	if len(c.Argv) == 0 {
		return Result{}, errors.New("confine: empty argv")
	}
	if c.DirFrom != "" && c.Dir == "" {
		return Result{}, errors.New("confine: DirFrom without a Dir to show it at")
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	tr := newTrail() // how far it got, for a run that runs out of time (trail.go)
	limit := c.MaxOutput
	if limit <= 0 {
		limit = DefaultMaxOutput
	}
	var cmd *exec.Cmd
	// stdout past the bound ends the tool — the sandbox's init, which takes
	// everything in it along, or the direct child with the process group it
	// leads (what it started holds its pipes, and would keep Wait waiting:
	// as for a cancelled run) — unless Truncate; its copy has stopped
	// reading, so whatever the tool still writes meets a closed pipe.
	// (cmd.Process is set before the copy starts.)
	kill := func() { _ = cmd.Process.Kill() }
	out := &capped{max: limit, drop: c.Truncate, over: func() { kill() }}
	errb := &capped{max: min(limit, maxStderr), drop: true}
	// what the two kept counts against every run's total until this one
	// returns (no return below leaves a copy into them running: each is
	// after cmd.Wait, or before cmd.Start)
	defer func() { held.Add(-int64(len(out.b) + len(errb.b))) }()

	mu.RLock()
	fs := rootfs
	mu.RUnlock()
	if path := os.Getenv("XBIN_CONFINE_TRACE"); path != "" {
		defer traceRun(path, time.Now(), fs != "", c.Argv[0])
	}
	if fs == "" {
		if err := c.directOK(); err != nil {
			return Result{}, err
		}
	}
	var h *sandbox.Handle
	if fs == "" {
		dir, release, err := c.directDir()
		if err != nil {
			return Result{}, err
		}
		defer release()
		cmd = exec.CommandContext(ctx, c.Argv[0], c.Argv[1:]...) // exec-ok: isolation off — no sandbox exists, tiles already run as xbind
		// The tool leads a process group of its own, and the deadline or the
		// caller's cancel ends the group: what it started goes with it. A
		// tool's child holds the tool's pipes — git's remote helper, still
		// talking to a host that doesn't answer — and Wait would wait for it
		// past any deadline; one that left the group is cut off after
		// directWaitDelay.
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
		kill = func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) } // the output bound's end is the group's too
		cmd.WaitDelay = directWaitDelay
		cmd.Dir = dir
		cmd.Env = append(hostEnv(), c.Env...)
		if dir != c.Dir {
			cmd.Env = append(cmd.Env, "PWD="+c.Dir) // (never the descriptor's path, which is gone after the exec)
		}
	} else {
		spec := &sandbox.Spec{
			Lower: []string{fs},
			Binds: c.binds(),
			// env resolves Argv[0] in the sandbox's PATH, so callers name
			// tools ("git") rather than guess where the rootfs keeps them
			Entry:        "/usr/bin/env",
			Argv:         append([]string{"env"}, c.Argv...),
			Env:          append([]string{"PATH=" + sandboxPATH, "HOME=/tmp", "LANG=C.UTF-8"}, c.Env...),
			Cwd:          c.Dir,
			HostUID:      os.Getuid(),
			HostGID:      os.Getgid(),
			Unprivileged: true, // no capabilities, the syscall block-list: nothing to un-mask with
			FileCaps:     c.FSCaps,
			TmpfsBytes:   c.TmpfsBytes,
			NoCore:       true, // a tool that crashes ends at once, its memory in no file of the host's
			// a root the run throws away: no FUSE server per run (the tool
			// works in its binds; nothing is installed into the root)
			KernelRoot: os.Getenv("XBIN_CONFINE_ROOT") != "fuse", // (the operator's way back: docs/config.md)
		}
		switch c.Net {
		case NetHost:
			spec.HostNet = true
		case NetInternet:
			spec.Net = "relay"
		}
		c.withMounts(spec)
		spec.WatchEntry = true // when its init execs the tool (the trail's "tool")
		var err error
		cmd, h, err = sandbox.Launch(spec)
		if err != nil {
			return Result{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
		defer h.Cleanup()
		tr.note(stepLaunched)
		if c.Cgroup != nil {
			startInCgroup(cmd, c.Cgroup)
		}
	}
	cmd.Stdin = c.Stdin
	cmd.Stdout, cmd.Stderr = &firstWrite{out, tr, stepOutput}, &firstWrite{errb, tr, stepOutput}
	if c.Stdout != nil {
		cmd.Stdout = c.Stdout // streamed, kept nowhere
	}
	if err := cmd.Start(); err != nil {
		if h != nil {
			return Result{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
		return Result{}, err
	}
	if h == nil {
		tr.note(stepDirect)
	} else {
		tr.note(stepStarted)
		if entered := h.Entered(); entered != nil {
			go func() { <-entered; tr.note(stepTool) }() // (closed by the exec, the init's end or Cleanup: it never outlives the run)
		}
	}
	if h != nil {
		// the sandbox's init is PID 1 of its namespace: killing it on the
		// deadline takes everything inside with it
		stop := context.AfterFunc(ctx, func() { _ = cmd.Process.Kill() })
		defer stop()
	}
	waited, err := reapAfter(cmd, h.SetupUserns)
	if h != nil && err == nil {
		tr.note(stepMapped)
	}
	if err != nil {
		// (an init that ended by itself first has said why on stderr)
		if said := strings.TrimSpace(string(errb.Bytes())); said != "" {
			return Result{}, fmt.Errorf("%w: userns: %v: %s", ErrUnavailable, err, said)
		}
		return Result{}, fmt.Errorf("%w: userns: %v", ErrUnavailable, err)
	}
	exited := false
	if h != nil {
		if h.NeedsRelay() {
			// The init hands its TUN over once its mounts are made. One that
			// ends first — a bind it refused, naming the path — has said why
			// on stderr and will never send one: that is the run's answer,
			// at once, not "egress: i/o timeout" fifteen seconds later.
			type tun struct {
				fd  int
				err error
			}
			got := make(chan tun, 1)
			go func() {
				fd, err := h.RecvTUN()
				got <- tun{fd, err}
			}()
			select {
			case err = <-waited:
				exited = true
				go func() { // (h.Cleanup, deferred, ends its read)
					if t := <-got; t.err == nil {
						_ = syscall.Close(t.fd)
					}
				}()
			case t := <-got:
				if t.err != nil {
					_ = cmd.Process.Kill()
					<-waited
					return Result{}, fmt.Errorf("%w: egress: %v", ErrUnavailable, t.err)
				}
				pol, _ := sandbox.Parse([]string{"net:internet"})
				rl, rerr := relay.Start(relay.Config{TunFD: t.fd, CloseTUN: true, Allow: pol.Allow, Resolver: sandbox.HostResolver()})
				if rerr != nil {
					_ = cmd.Process.Kill()
					<-waited
					return Result{}, fmt.Errorf("%w: relay: %v", ErrUnavailable, rerr)
				}
				defer rl.Close()
				tr.note(stepRelay)
			}
		}
	}
	if !exited {
		err = <-waited
	}
	tr.note(stepEnded)
	res := Result{Stdout: out.Bytes(), Stderr: errb.Bytes()}
	if out.total || out.hit && !out.drop { // (before the deadline's and the kill's own words)
		return res, &OutputCapError{Tool: filepath.Base(c.Argv[0]), Stream: "stdout", Max: limit, Total: out.total}
	}
	if ctx.Err() != nil {
		return res, fmt.Errorf("%s: timed out after %s (%s)", c.Argv[0], timeout, tr.words())
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return res, &ExitError{Code: ee.ExitCode(), Stderr: strings.TrimSpace(string(res.Stderr))}
	}
	return res, err
}

// mounts reports whether c carries a detached mount to attach (a
// sandbox.Bind with Mount set: a clone a hold handed out — the volume of
// an encrypted home for one of xbind's own file tools, D254).
func (c Cmd) mounts() bool {
	for _, b := range c.Binds {
		if b.Mount != nil {
			return true
		}
	}
	return false
}

// withMounts makes spec's root one whose mount points are walked without
// following a symlink (sandbox.Spec.NoFollow, with the base rootfs's own
// links followed), which is where the init attaches a detached mount: at
// the mount point it opened, never at a path resolved again. Only a run
// that carries one is changed.
func (c Cmd) withMounts(spec *sandbox.Spec) {
	if c.mounts() {
		spec.NoFollow, spec.FollowBase = true, true
	}
}

// reapAfter maps a started sandbox's user namespace (setup: its handle's
// SetupUserns, a no-op without one) and only then begins to wait for cmd,
// answering the channel its exit arrives on.
//
// The order is the point. In range mode the maps are written by newuidmap,
// which is given the init's pid as a number. While nobody has waited for
// it, an init that has ended — killed on the run's deadline, or by itself —
// stays this process's unreaped child and the number names it and nothing
// else. Waited for first (as this was for a while, to hear of an early
// exit at once), it is reaped the moment it ends and the number is free to
// be another process's when newuidmap looks it up. An early exit is still
// heard at once: the init cannot get past its wait for the maps before
// they are written, and after that the channel is there.
//
// A setup that fails ends the init and reaps it.
func reapAfter(cmd *exec.Cmd, setup func() error) (<-chan error, error) {
	if err := setup(); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, err
	}
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	return waited, nil
}

// binds is the sandbox's bind list: Dir first — showing DirFrom when set,
// the working directory stays Dir — then the caller's binds in order, those
// made by At unmarked.
func (c Cmd) binds() []sandbox.Bind {
	var bs []sandbox.Bind
	if c.Dir != "" {
		src := c.Dir
		if c.DirFrom != "" {
			src = c.DirFrom
		}
		if c.Root != "" {
			bs = append(bs, sandbox.Beneath(c.Root, src, c.Dir, c.ReadOnlyDir))
		} else {
			bs = append(bs, sandbox.Bind{Src: src, Dst: c.Dir, RO: c.ReadOnlyDir}) // bind-ok: the caller's word (Cmd: without Root, a path of xbind's own), checked at each call by TestNoPlainBind
		}
	}
	for _, b := range c.Binds {
		if src, ok := strings.CutPrefix(b.Src, atMark); ok {
			b.Src = src // bind-ok: the same path, its mark taken off
		}
		bs = append(bs, b)
	}
	return bs
}

// DirBind is the bind Run makes for Dir (its source DirFrom when set, named
// from Root when set), for callers' tests of what a run is shown; false
// without a Dir.
func (c Cmd) DirBind() (sandbox.Bind, bool) {
	if c.Dir == "" {
		return sandbox.Bind{}, false
	}
	return c.binds()[0], true
}

// directOK refuses a direct run that asks for another path at a destination
// (D119h): DirFrom naming anything but Dir, a bind made by At, or a
// detached mount to attach. A bind the
// caller builds by hand keeps today's direct behaviour whatever its Src and
// Dst (the git import's ~/.ssh at /root/.ssh): the direct run already sees
// the host's own files where the sandbox would show them.
func (c Cmd) directOK() error {
	if c.DirFrom != "" && filepath.Clean(c.DirFrom) != filepath.Clean(c.Dir) {
		return fmt.Errorf("%w (%s shown at %s)", ErrNeedsIsolation, c.DirFrom, c.Dir)
	}
	for _, b := range c.Binds {
		if b.Mount != nil {
			// a detached mount exists in a sandbox's namespace or nowhere:
			// never attached on the host, never replaced by b.Src
			return fmt.Errorf("%w (a mount is attached at %s)", ErrNeedsIsolation, b.Dst)
		}
		if src, ok := strings.CutPrefix(b.Src, atMark); ok {
			return fmt.Errorf("%w (%s shown at %s)", ErrNeedsIsolation, src, b.Dst)
		}
	}
	return nil
}

// hostEnv is xbind's environment for a direct run, minus the GIT_* variables
// (a GIT_DIR or GIT_CONFIG_* of the daemon's must not steer a tool pointed
// at a tile).
func hostEnv() []string {
	var env []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "GIT_") {
			env = append(env, e)
		}
	}
	return env
}

// RO is a read-only bind of a host path at the same path: one whose every
// component is xbind's or the host's own (Cmd). A path in a tile is ROIn's.
func RO(path string) sandbox.Bind {
	return sandbox.Bind{Src: path, Dst: path, RO: true} // bind-ok: the caller's word, checked at each call by TestNoPlainBind
}

// RW is a read-write bind of a host path at the same path, as RO.
func RW(path string) sandbox.Bind {
	return sandbox.Bind{Src: path, Dst: path} // bind-ok: the caller's word, checked at each call by TestNoPlainBind
}

// ROIn is a read-only bind, at the same path, of a host path that is root
// or lies in it: root is opened as it is named — the workspace root, whose
// components are xbind's or the host's own — and the rest is walked without
// following a symlink (sandbox.Beneath). For a tile's directory and anything
// in one.
func ROIn(root, path string) sandbox.Bind { return sandbox.Beneath(root, path, path, true) }

// RWIn is ROIn, read-write.
func RWIn(root, path string) sandbox.Bind { return sandbox.Beneath(root, path, path, false) }

// AtIn is At for a source that is root or lies in it, resolved as ROIn
// resolves it.
func AtIn(root, src, dst string, ro bool) sandbox.Bind {
	b := sandbox.Beneath(root, src, dst, ro)
	b.Src = atMark + b.Src // bind-ok: the root Beneath named, marked as At marks a source
	return b
}

// At binds a host path at another destination (a checkpoint's nested
// component, a per-build go.work over the workspace's); needs isolation.
// Pass it in a Cmd's Binds only: the bind carries a mark that tells Run it
// was made here — a direct run refuses it (ErrNeedsIsolation) even when src
// and dst are one path — and that no other consumer strips, so handed to
// anything but confine it fails to mount rather than binding silently.
func At(src, dst string, ro bool) sandbox.Bind {
	return sandbox.Bind{Src: atMark + src, Dst: dst, RO: ro} // bind-ok: the caller's word, checked at each call by TestNoPlainBind
}

// Mounted attaches a detached mount — a clone a hold handed out
// (sandbox.Hold.Raw: the volume of an encrypted home, for one of xbind's
// own file tools) — at dst; needs isolation. There is no source path: a
// mount that cannot be attached fails the run, it is never replaced by a
// bind of something on the host. The file stays the caller's, who closes
// it once the run has ended.
func Mounted(mount *os.File, dst string, ro bool) sandbox.Bind {
	return sandbox.Bind{Dst: dst, Mount: mount, RO: ro}
}

// RawToken is what a home's lease asks for before it hands out its RAW
// volume (homestore.Lease.RawVolume): proof that the asker is this
// package. Only confine can make a valid one — the zero value any package
// can write is not — so the one way to a raw volume is MountedVolume, and
// the one place it is ever attached is a confined run.
type RawToken struct{ ok bool }

// Valid reports a token this package made.
func (t RawToken) Valid() bool { return t.ok }

// RawVolume is something that keeps a volume and gives a detached mount
// of it to this package alone (a home's lease).
type RawVolume interface {
	RawVolume(RawToken) (*os.File, error)
}

// MountedVolume attaches v's raw volume at dst in a confined run, as
// Mounted does a mount the caller already holds: for xbind's own file
// tools on a home's volume (its size, a copy into it, a removal the
// person asked for). done closes the mount; call it once the run ended.
func MountedVolume(v RawVolume, dst string, ro bool) (b sandbox.Bind, done func(), err error) {
	f, err := v.RawVolume(RawToken{ok: true})
	if err != nil {
		return sandbox.Bind{}, nil, err
	}
	return Mounted(f, dst, ro), func() { f.Close() }, nil
}

// atMark prefixes the Src of a bind made by At. A path never holds a NUL, so
// no hand-built bind carries it.
const atMark = "\x00confine.At\x00"

// Mask hides a path under an empty, sealed tmpfs; MaskOpen lets deeper binds
// nest on top of the cover.
func Mask(path string) sandbox.Bind     { return sandbox.Bind{Dst: path, Mask: true, RO: true} }
func MaskOpen(path string) sandbox.Bind { return sandbox.Bind{Dst: path, Mask: true} }

// capped is the io.Writer a run's stream goes to: it keeps the first max
// bytes, in a buffer that never grows past them. Past them it drops the
// rest and reads on (drop: stderr, and Truncate's stdout), or it calls over
// once and fails the write, which ends os/exec's copy — and over ends the
// tool. Every byte it keeps is taken from the runs' total (holdOutput):
// where that has no room the stream keeps no more — total — and a stream
// that can end its tool (stdout: over) does, drop or not; stderr drops.
// The buffer is a plain field, never an embedded bytes.Buffer: that made
// capped an io.ReaderFrom, which os/exec's copy uses instead of Write, and
// no bound was ever applied (up to v0.3.85).
type capped struct {
	b     []byte
	max   int
	drop  bool
	over  func() // nil: the stream never fails its run (stderr)
	hit   bool   // the stream said more than max
	total bool   // the stream said more than the runs' total had room for
	ended bool   // over was called
}

func (c *capped) Write(p []byte) (int, error) {
	n := 0
	if !c.total {
		n = min(len(p), max(c.max-len(c.b), 0))
		if n > 0 && !holdOutput(n) {
			n, c.total = 0, true
		}
	}
	if n > 0 {
		c.keep(p[:n])
	}
	if n == len(p) {
		return n, nil
	}
	if !c.total {
		c.hit = true
	}
	if c.over == nil || c.drop && !c.total {
		return len(p), nil // dropped: the tool runs on
	}
	if !c.ended {
		c.ended = true
		c.over()
	}
	return n, errOverBound
}

// errOverBound ends the copy into a capped that fails the run; Run answers
// the run's *OutputCapError, never this.
var errOverBound = errors.New("over the output bound")

// keep appends p, which fits: the buffer doubles as it fills, up to max.
func (c *capped) keep(p []byte) {
	if need := len(c.b) + len(p); need > cap(c.b) {
		b := make([]byte, len(c.b), min(max(2*cap(c.b), need, 4<<10), c.max))
		copy(b, c.b)
		c.b = b
	}
	c.b = append(c.b, p...)
}

// Bytes is what was kept.
func (c *capped) Bytes() []byte { return c.b }

// traceRun appends one line for a run to XBIN_CONFINE_TRACE's file:
// "<start> <end> <sandboxed> <tool>", the times in Unix nanoseconds,
// sandboxed 1 for a run in a sandbox. The latency tests read it to tell how
// much of an operation was spent in confined runs (test/latency_test.go,
// confinedRuns). One write per line under O_APPEND, so concurrent runs
// never interleave a line; a failure to write is ignored — the trace is a
// measurement, never a reason for a run to fail.
func traceRun(path string, start time.Time, sandboxed bool, tool string) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return
	}
	sb := 0
	if sandboxed {
		sb = 1
	}
	_, _ = fmt.Fprintf(f, "%d %d %d %s\n", start.UnixNano(), time.Now().UnixNano(), sb, filepath.Base(tool))
	_ = f.Close()
}
