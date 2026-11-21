package homestore

import (
	"os"

	"github.com/xbin-dev/xbin/internal/cgroup"
)

// HoldMemMax is the memory ceiling of a home's hold in its cgroup leaf:
// the hold's init and gocryptfs. gocryptfs was measured at 30 MiB idle
// and 81 MiB after a 4.8k-file checkout (the design's E6); the ceiling is
// far above that, so that only a runaway is stopped. Reaching it kills
// the hold — that person's sessions end, with the reason (Options.Ended) —
// and never another person's.
const HoldMemMax = 1 << 30

// CgroupLeaf is an Options.Leaf over xbind's cgroup manager: each home's
// hold gets a leaf of its own, home-<account id>, with HoldMemMax and no
// swap — what holds a home's key is never written to the host's swap.
// Where xbind has no delegated cgroup subtree (m is not enabled) the hold
// runs in xbind's own cgroup, as D245's holds do.
func CgroupLeaf(m *cgroup.Manager) func(account string) (*os.File, func(), error) {
	return func(account string) (*os.File, func(), error) {
		if !m.Enabled() {
			return nil, nil, nil
		}
		name := "home-" + account
		dir, _, err := m.Prepare(name, cgroup.Limits{MemMax: HoldMemMax, NoSwap: true})
		if err != nil {
			return nil, nil, err
		}
		// removes-ok: a cgroup leaf of xbind's own (an empty cgroup directory), once its hold is gone — nothing on a workspace's disk
		return dir, func() { m.Remove(name) }, nil
	}
}
