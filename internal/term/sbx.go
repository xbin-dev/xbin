package term

// sbx.go — the terminal manager's side of the sandbox registry
// (internal/sbx, D112): a session is listed while its process lives (an
// agent restart unlists the old one before the new one is listed, so
// nothing counts twice), and what the sandbox layer refused or failed at is
// recorded. The session's cgroup leaf — a VM's, sized from its reservation;
// a restricted user's (D17d) — is made and dropped here too.

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/sbx"
)

// sbxLaunch is what a session's setup learnt (applyVM fills a VM's; the
// session's openOpts carries it back).
type sbxLaunch struct {
	memMiB, vcpus int
	emulated      bool
	disk          string
	baseMoved     string    // the base the tile's layer moved off at this start ("" = none; claimLayer, D175)
	homeDir       string    // the layer of the tile's fresh home the session mounts ("" = the real home; home.go)
	enc           *encLease // the lease on the encrypted home the session mounts (nil = none; enchome.go)
}

// setVM records a VM session's sizes and disk (applyVM), field by field:
// what the setup learnt before it — a base move — stays (it once replaced
// the whole struct, and a VM terminal's move went unsaid). nil-safe.
func (l *sbxLaunch) setVM(memMiB, vcpus int, emulated bool, disk string) {
	if l == nil {
		return
	}
	l.memMiB, l.vcpus, l.emulated, l.disk = memMiB, vcpus, emulated, disk
}

func sbxKind(kind string) sbx.Kind {
	if kind == KindAgent {
		return sbx.Agent
	}
	return sbx.Terminal
}

// sbxMode is how a session is isolated here.
func (m *Manager) sbxMode(isVM bool) sbx.Mode {
	switch {
	case isVM:
		return sbx.VM
	case m.Isolate:
		return sbx.Namespace
	}
	return sbx.Host
}

// startLeaf puts a new session's process into its cgroup leaf — before a VM
// can touch guest memory — and returns the leaf ("" = none): a VM's is
// capped at its guest memory plus the VMM's overhead, a restricted user's
// gets the D17d limits. Admin terminals stay unlimited (dev builds are
// hungry).
func (m *Manager) startLeaf(o openOpts, id string, p *os.Process) string {
	if m.Cgroup == nil || p == nil {
		return ""
	}
	leaf := "term-" + id
	switch {
	case o.vm && o.launch != nil:
		m.Cgroup.AddMem(leaf, p.Pid, int64(o.launch.memMiB+m.VM.OverheadMiB())<<20)
	case o.restricted:
		m.severalLeaf(leaf, p.Pid, 1+len(o.others)) // the memory of as many tiles as it has, up to four (severalenv.go)
	default:
		return ""
	}
	return leaf
}

func (m *Manager) dropLeaf(leaf string) {
	if leaf != "" {
		m.Cgroup.Remove(leaf)
	}
}

// oomNotice is what an agent session's log says when the kernel ended one
// of its processes at the session's memory cap (D306).
const oomNotice = "This session ran out of memory: the kernel ended one of its processes at the session's memory limit, the workspace's default for a sandbox (XBIN_LIMIT_MEM on the host)."

// machineOOMNotice is what it says when that was for memory that ran out for
// everybody, far below the session's limit as it may have been.
const machineOOMNotice = "The machine xbin runs on ran out of memory: the kernel ended one of this session's processes for it."

// leafOOMKills is how many processes the kernel's OOM killer ended in a
// session's leaf: 0 for none, for a session without a leaf, and where the
// Cgroup can't say. machine: the leaf itself never was full. Read before
// dropLeaf — the count goes with the leaf.
func (m *Manager) leafOOMKills(leaf string) (n int64, machine bool) {
	if leaf == "" || m.Cgroup == nil {
		return 0, false
	}
	c, ok := m.Cgroup.(interface{ OOMKills(name string) int64 })
	if !ok {
		return 0, false
	}
	full, ok := m.Cgroup.(interface{ OOMs(name string) int64 })
	return c.OOMKills(leaf), ok && full.OOMs(leaf) == 0
}

// noteOOM says, in an agent session's own log and in xbind's, that the
// kernel killed a process of it at its memory cap (D306): the agent itself,
// usually, and then that is why the session ended. Without it the person
// sees a session that stopped, and nothing else. Called as the session ends,
// before its leaf is dropped.
func (s *Session) noteOOM(m *Manager) {
	n, machine := m.leafOOMKills(s.leaf)
	if n == 0 {
		return
	}
	if s.agent.exit != nil {
		s.agent.exit.machine.Store(machine)
		s.agent.exit.oom.Store(n) // a start it ended says so (agentstart.go)
	}
	slog.Warn("agent session: the kernel's OOM killer ended a process of it", "id", s.ID, "tile", s.tile, "kills", n, "itsOwnLimit", !machine)
	text := oomNotice
	if machine {
		text = machineOOMNotice
	} else if n := min(1+len(s.others), maxCapTiles); n > 1 { // (severalLeaf)
		text = strings.Replace(text, "the workspace's default for a sandbox (", fmt.Sprintf("%d times the workspace's default for a sandbox, as it is on %d tiles (", n, 1+len(s.others)), 1)
	}
	s.logEvent(m, agent.New(EvNotice, noticeData{Text: text}))
}

// register lists a started session until the returned remove.
func (m *Manager) register(s *Session, o openOpts, leaf string) func() {
	if m.Sandboxes == nil {
		return func() {}
	}
	e := sbx.Entry{ID: s.ID, Kind: sbxKind(s.kind), Tile: m.tileOf(s), Tiles: m.setOf(s).named(), User: s.homeKey, Mode: m.sbxMode(o.vm),
		Started: s.born, Leaf: leaf, Net: s.Net, Restricted: o.restricted}
	if s.cmd != nil && s.cmd.Process != nil {
		e.PID = s.cmd.Process.Pid
	}
	if s.agent != nil {
		e.Label = s.agent.provider.ID
	}
	if l := o.launch; o.vm && l != nil {
		e.MemMiB, e.VCPUs, e.Disk, e.Accel = l.memMiB, l.vcpus, l.disk, sbx.KVM
		if l.emulated {
			e.Accel = sbx.Emulate
		}
	}
	return m.Sandboxes.Add(e)
}

// sbxFail records a session whose sandbox was refused or couldn't start.
func (m *Manager) sbxFail(o openOpts, rel string, err error) {
	m.Sandboxes.Fail(sbx.Failure{Kind: sbxKind(o.kind), Tile: rel, User: o.homeKey, Mode: m.sbxMode(o.vm),
		Stage: sbx.StageOf(err, sbx.Start), Error: err.Error()})
}

// sbxExited records a session whose sandbox layer died: the VM shim's
// failure exit (125), or the sandbox init's (127) before the session was
// ten seconds old. What the session printed is never part of the record
// (diedAtStart, term.go): the init's error went to the session's own
// output, which is its person's, and a program in it can print the same.
func (m *Manager) sbxExited(s *Session, isVM bool) {
	mode := m.sbxMode(isVM)
	ps := s.cmd.ProcessState
	if ps == nil || mode == sbx.Host {
		return
	}
	if ws, ok := ps.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return // closed or killed
	}
	var why string
	switch code := ps.ExitCode(); {
	case code == 125 && isVM:
		why = "the VM exited (125)"
	case code == 127 && time.Since(s.born) < 10*time.Second:
		why = "the sandbox couldn't start the session (127)"
	default:
		return
	}
	why += " — its own error was shown in the session, whose output xbind does not keep"
	m.Sandboxes.Fail(sbx.Failure{Kind: sbxKind(s.kind), Tile: m.tileOf(s), User: s.homeKey, Mode: mode, Stage: sbx.Exit,
		Error: errors.New(why).Error()})
}
