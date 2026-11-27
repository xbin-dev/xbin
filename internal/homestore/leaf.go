package homestore

import (
	"os"

	"github.com/xbin-dev/xbin/internal/cgroup"
)

// HoldMemMax is the memory ceiling of a home's hold in its cgroup leaf:
// the hold's init and gocryptfs. gocryptfs was measured at 20–30 MiB with
// a home open and 81 MiB after a 4.8k-file checkout (the design's E6);
// the ceiling is far above that, so that only a runaway is stopped.
// Reaching it kills the hold — that person's sessions end, with the
// reason (Options.Ended) — and never another person's. The number is not
// measured at scale (the design's open decisions).
const HoldMemMax = 1 << 30

// CgroupLeaf is an Options.Leaf over xbind's cgroup manager: each home's
// hold gets a leaf of its own, home-<id>.<instance>, with HoldMemMax and
// no swap — what holds a home's key is never written to the host's swap.
// Once the hold is ended the leaf is emptied by the kernel's own kill
// (cgroup.kill: whatever of the hold a signal to its init did not reach)
// and removed. Where xbind has no delegated cgroup subtree (m is not
// enabled) the hold runs in xbind's own cgroup, as D245's holds do — and
// its memory can then be swapped like xbind's own.
func CgroupLeaf(m *cgroup.Manager) func(a Account) (*os.File, func(), error) {
	return func(a Account) (*os.File, func(), error) {
		if !m.Enabled() {
			return nil, nil, nil
		}
		name := "home-" + a.volume()
		dir, _, err := m.Prepare(name, cgroup.Limits{MemMax: HoldMemMax, NoSwap: true})
		if err != nil {
			return nil, nil, err
		}
		return dir, func() {
			_ = m.Kill(name)
			// removes-ok: a cgroup leaf of xbind's own (an empty cgroup directory), once its hold is gone — nothing on a workspace's disk
			m.Remove(name)
		}, nil
	}
}

// ToolMemMax is the memory ceiling of a migration's confined runs (the
// preflight, the copy, the digests): far above what the walks hold within
// hometree's limits (a directory's names, the hard-link groups — about a
// hundred MiB each at their limits), so that only a runaway is stopped.
// Reaching it ends that run, and the migration ends unfinished, with the
// reason — never a flip.
const ToolMemMax = 1 << 30

// ToolCgroupLeaf is an Options.ToolLeaf over xbind's cgroup manager: a
// leaf of its own per run, ToolMemMax, a pid ceiling; emptied and removed
// once the run is over. Where xbind has no delegated cgroup subtree the
// runs are in xbind's own cgroup.
func ToolCgroupLeaf(m *cgroup.Manager) func(name string) (*os.File, func() bool, error) {
	return func(name string) (*os.File, func() bool, error) {
		if !m.Enabled() {
			return nil, nil, nil
		}
		dir, _, err := m.Prepare(name, cgroup.Limits{MemMax: ToolMemMax, PidsMax: 256})
		if err != nil {
			return nil, nil, err
		}
		return dir, func() bool {
			oom := m.OOMKills(name) > 0
			_ = m.Kill(name)
			// removes-ok: a cgroup leaf of xbind's own (an empty cgroup directory), once its run is over — nothing on a workspace's disk
			m.Remove(name)
			return oom
		}, nil
	}
}
