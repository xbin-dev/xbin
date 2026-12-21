//go:build linux

package agentcore

// hold_linux.go — a session started held (Options.SessionProcs): its
// process is moved into the sessions' cgroup before its command runs a
// single instruction. The agent starts, with everything a session's start
// has — its credentials, its directory, its environment, its stdio, its
// session and terminal, its oom_score_adj, the sandbox's filter — not the
// command but its own binary as a holding step (RunHold) with one more
// descriptor: its end of a socketpair — and no environment. The step blocks
// on one byte from it. The agent writes the step's pid into
// sessions/cgroup.procs, sends the byte and then the session's environment,
// and the step execs exactly the command the agent would have started, with
// that environment: nothing the session chose (GODEBUG, GOMAXPROCS, …) is
// ever read by our runtime. Its end of the pair is close-on-exec, so the
// command has the descriptors a session has always had and no more. A
// failed exec writes its errno back on the pair, which the agent answers as
// a start's error, as a plain start would.
//
// No clone3 (CLONE_INTO_CGROUP): the restricted filter refuses it, its flags
// being out of any filter's reach. The step's own memory — a static Go
// program blocked on a read, a few MiB — is charged to agent/ until its exec
// gives it back; everything the command does is the sessions'.

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/sandbox/vm/proto"
)

// Exit codes of a holding step that execs nothing.
const (
	holdNotReleased = 126 // the agent closed the pair: the start failed
	holdExecFailed  = 127 // its errno went back on the pair
)

// spawnHeld is spawn's start, held and moved into the sessions' cgroup
// before its command runs. A move refused, or anything else that keeps the
// command from starting there, is the start's error, its holding step
// killed and reaped: nothing of a session ever runs beside the agent.
func (c *Core) spawnHeld(id int, argv0 string, argv []string, attr *os.ProcAttr) (*os.Process, <-chan unix.WaitStatus, error) {
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, nil, &os.PathError{Op: "fork/exec", Path: argv0, Err: err}
	}
	mine, theirs := os.NewFile(uintptr(fds[0]), "hold"), os.NewFile(uintptr(fds[1]), "hold-step")
	defer mine.Close()
	held := *attr
	held.Env = []string{}                                // (nil would be the agent's own)
	held.Files = append(slices.Clip(attr.Files), theirs) // the step's last descriptor
	hargv := append([]string{"bx", HoldArg, strconv.Itoa(len(held.Files) - 1), argv0}, argv...)
	proc, done, err := c.spawn(id, c.o.HoldExe, hargv, &held)
	theirs.Close()
	if err != nil {
		return nil, nil, fmt.Errorf("session %d's holding step: %w", id, err)
	}
	abort := func(err error) (*os.Process, <-chan unix.WaitStatus, error) {
		_ = proc.Kill()
		<-done
		return nil, nil, err
	}
	if _, err := unix.Write(c.o.SessionProcs, []byte(strconv.Itoa(proc.Pid))); err != nil {
		return abort(fmt.Errorf("fork/exec %s: its move into the sessions' cgroup: %w", argv0, err))
	}
	env := strings.Join(attr.Env, "\x00")
	release := binary.LittleEndian.AppendUint32([]byte{1}, uint32(len(env)))
	if _, err := mine.Write(append(release, env...)); err != nil {
		return abort(fmt.Errorf("fork/exec %s: its release: %w", argv0, err))
	}
	var b [4]byte
	if _, err := io.ReadFull(mine, b[:]); err == nil { // the exec failed: its errno
		<-done
		return nil, nil, &os.PathError{Op: "fork/exec", Path: argv0, Err: syscall.Errno(binary.LittleEndian.Uint32(b[:]))}
	}
	return proc, done, nil // EOF: the command runs (or the step died first, which its status says)
}

// RunHold is the holding step: it waits for the agent's byte on fd and the
// session's environment after it, then execs path with argv and that
// environment, its end of the pair closed by the exec. It returns only when
// it execs nothing: the agent gave up on it (holdNotReleased), or the exec
// failed — its errno sent back first (holdExecFailed). With no arguments it
// is the agent's check that the step runs at all (holdRuns): 0 at once.
func RunHold(args []string) int {
	runtime.LockOSThread() // the exec from the thread that holds this process's signal mask
	if len(args) == 0 {
		return 0
	}
	if len(args) < 2 {
		return 2
	}
	fd, err := strconv.Atoi(args[0])
	if err != nil || fd < 3 {
		return 2
	}
	var b [1]byte
	for {
		n, err := unix.Read(fd, b[:])
		if err == unix.EINTR {
			continue
		}
		if n != 1 {
			return holdNotReleased
		}
		break
	}
	f := os.NewFile(uintptr(fd), "hold")
	var n [4]byte
	if _, err := io.ReadFull(f, n[:]); err != nil {
		return holdNotReleased
	}
	env := make([]byte, binary.LittleEndian.Uint32(n[:]))
	if _, err := io.ReadFull(f, env); err != nil {
		return holdNotReleased
	}
	var envv []string
	if len(env) > 0 {
		envv = strings.Split(string(env), "\x00")
	}
	unix.CloseOnExec(fd)
	err = syscall.Exec(args[1], args[2:], envv)
	errno, ok := err.(syscall.Errno)
	if !ok {
		errno = syscall.EINVAL
	}
	var e [4]byte
	binary.LittleEndian.PutUint32(e[:], uint32(errno))
	// through f, so f lives until the write: a collection before it would
	// finalize f and close fd, and the agent would read EOF — a start that
	// "succeeded" and exited 127
	_, _ = f.Write(e[:])
	return holdExecFailed
}

// holdRuns runs the holding step once, as the least a session can be — the
// highest uid and gid the sandbox maps, no groups (the agent's own where it
// maps nothing else) — to see that it runs at all: the agent's binary is
// bound in from the host, and a session's start is the step's exec of it.
// nil when it ran; otherwise every held start would fail, and the agent
// starts sessions beside it instead (RunNamespace).
func holdRuns(spawn Spawner, exe, idMaps string) error {
	attr := &os.ProcAttr{Env: []string{}, Sys: &syscall.SysProcAttr{Setsid: true}}
	uid, gid := highestMapped(filepath.Join(idMaps, "uid_map")), highestMapped(filepath.Join(idMaps, "gid_map"))
	if cred, err := credential(proto.Exec{UID: &uid, GID: &gid}, idMaps); err == nil {
		attr.Sys.Credential = cred
	}
	_, done, err := spawn.Start(exe, []string{"bx", HoldArg}, attr)
	if err != nil {
		return err
	}
	if ws := <-done; !ws.Exited() || ws.ExitStatus() != 0 {
		return fmt.Errorf("it %s", describeExit(ws))
	}
	return nil
}

// highestMapped is the highest id a uid_map/gid_map maps (0 when none).
func highestMapped(file string) uint32 {
	b, _ := os.ReadFile(file)
	var top uint64
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) != 3 {
			continue
		}
		first, err1 := strconv.ParseUint(f[0], 10, 32)
		n, err2 := strconv.ParseUint(f[2], 10, 32)
		if err1 == nil && err2 == nil && n > 0 && first+n-1 > top {
			top = first + n - 1
		}
	}
	return uint32(min(top, 1<<32-2))
}
