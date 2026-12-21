//go:build linux

package sandbox

// sessionleaf_linux.go — a namespace-mode tile sandbox's cgroup leaf split in
// two (Spec.SessionLeaf). The leaf's memory.max is the sandbox's memory plus
// the agent's and fuse-overlayfs's share; with everything in it, a session
// that has just died still has its memory charged there for a while (the
// kernel gives a process's huge pages back some time after its exit was
// reported), and an allocation in that while meets an OOM killer with no
// session left to choose — the agent is the one it kills, and the sandbox
// with it. So sessions get a cgroup of their own inside the leaf, capped
// below the leaf's cap by the agent's reserve: an OOM there chooses among
// sessions alone, and whatever they hold, the reserve stays the agent's.
//
// The init does it, first thing in its final stage, while it is still the
// leaf's only process: a cgroup namespace rooted at the leaf, cgroup2
// mounted on its private base, agent/ and sessions/ made there, itself moved
// to agent/ (fuse-overlayfs, started next, and the agent it execs stay
// there), the memory controller enabled for both, sessions/ capped, and
// sessions/cgroup.procs opened for writing — the one cgroup file the agent
// keeps: it moves each session there, held, before the session's command
// runs (agentcore's held start). The mount is detached before anything else
// runs: the sandbox never sees a cgroup tree, and the agent's descriptor is
// a file, not a directory — it reaches no other. The leaf's own control
// files, the caps of D203, stay xbind's: the init writes only inside the
// leaf, and where the tree is mounted nsdelegate the root of a cgroup
// namespace is a delegation boundary. Without nsdelegate, or outside its
// leaf (a kernel before 5.7, where xbind moves the init after its start),
// the init makes no split: the sandbox runs as before there was one, and its
// log says why.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// The leaf's two children.
const (
	AgentCgroup    = "agent"
	SessionsCgroup = "sessions"
)

// splitLeaf makes s's split (SessionLeaf) under base, the init's private
// tmpfs, and keeps sessions/cgroup.procs open for the agent (s.sessionsFD).
// A split it can't make is logged, and the sandbox starts without one.
func splitLeaf(s *Spec, base string) {
	if s.SessionLeaf == nil || s.AgentFD <= 0 || s.VM != nil {
		return
	}
	fd, err := splitLeafAt(s.SessionLeaf, filepath.Join(base, "cgroup"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "sandbox-init: its sessions share the agent's cgroup: %v\n", err)
		return
	}
	s.sessionsFD = fd
	dbg(s.Debug, "cgroup: the agent in %s/, its sessions in %s/ (memory.max %d)", AgentCgroup, SessionsCgroup, s.SessionLeaf.MemMax)
}

func splitLeafAt(sl *SessionLeaf, mnt string) (int, error) {
	if cur := ownCgroup(); filepath.Base(cur) != sl.Leaf {
		return -1, fmt.Errorf("it runs in %s, not in its leaf %s", cur, sl.Leaf)
	}
	if err := unix.Unshare(unix.CLONE_NEWCGROUP); err != nil {
		return -1, fmt.Errorf("a cgroup namespace: %w", err)
	}
	if err := os.Mkdir(mnt, 0o700); err != nil {
		return -1, err
	}
	defer os.Remove(mnt)
	if err := unix.Mount("cgroup2", mnt, "cgroup2", unix.MS_NOSUID|unix.MS_NODEV|unix.MS_NOEXEC, ""); err != nil {
		return -1, fmt.Errorf("mount cgroup2: %w", err)
	}
	defer unix.Unmount(mnt, unix.MNT_DETACH)
	if !nsDelegate(mnt) {
		return -1, errors.New("the cgroup tree isn't mounted nsdelegate: the leaf's own limits would be the sandbox's to write")
	}
	write := func(file, val string) error {
		if err := os.WriteFile(filepath.Join(mnt, file), []byte(val), 0); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		return nil
	}
	for _, d := range []string{AgentCgroup, SessionsCgroup} {
		if err := os.Mkdir(filepath.Join(mnt, d), 0o755); err != nil && !errors.Is(err, os.ErrExist) {
			return -1, err
		}
	}
	undo := func(err error) (int, error) {
		_ = write("cgroup.subtree_control", "-memory")
		_ = write("cgroup.procs", "0") // back to the leaf
		_ = os.Remove(filepath.Join(mnt, SessionsCgroup))
		_ = os.Remove(filepath.Join(mnt, AgentCgroup))
		return -1, err
	}
	if err := write(filepath.Join(AgentCgroup, "cgroup.procs"), "0"); err != nil {
		return undo(err)
	}
	if err := write("cgroup.subtree_control", "+memory"); err != nil {
		return undo(err)
	}
	if err := write(filepath.Join(SessionsCgroup, "memory.max"), strconv.FormatInt(sl.MemMax, 10)); err != nil {
		return undo(err)
	}
	procs := filepath.Join(SessionsCgroup, "cgroup.procs")
	fd, err := unix.Open(filepath.Join(mnt, procs), unix.O_WRONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		return undo(fmt.Errorf("open %s: %w", procs, err))
	}
	return fd, nil
}

// ownCgroup is the process's cgroup v2 path ("" when unknown).
func ownCgroup() string {
	b, _ := os.ReadFile("/proc/self/cgroup")
	for _, l := range strings.Split(string(b), "\n") {
		if p, ok := strings.CutPrefix(l, "0::"); ok {
			return p
		}
	}
	return ""
}

// nsDelegate reports whether the cgroup2 mount at mnt has nsdelegate among
// its superblock's options (/proc/self/mountinfo: "... mnt ... - cgroup2
// cgroup2 rw,nsdelegate,…").
func nsDelegate(mnt string) bool {
	b, _ := os.ReadFile("/proc/self/mountinfo")
	for _, l := range strings.Split(string(b), "\n") {
		pre, post, ok := strings.Cut(l, " - ")
		if f := strings.Fields(pre); !ok || len(f) < 5 || f[4] != mnt {
			continue
		}
		if f := strings.Fields(post); len(f) >= 3 && f[0] == "cgroup2" {
			for _, o := range strings.Split(f[2], ",") {
				if o == "nsdelegate" {
					return true
				}
			}
		}
	}
	return false
}
