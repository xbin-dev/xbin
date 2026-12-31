package boot

// partitionrunner.go — the runner's side of partitioned tiles
// (plans/partitions/03 §A): what boot wires between the registry, the
// broker and the runner for people's partitions.
//
// The runner's PartitionHooks give a person's partition its identity and
// liveness (the identity plane's PartitionIdent and ShouldRunPartition,
// with the data plane's encryption hold), its env (the data plane's
// PartitionEnv), its token's binding (registerPartitionInstance)
// and its events' routing (PublishPartitionState). While any start hook is
// nil no person's partition starts (runner.ErrPartitionRefused).

import (
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
)

// wirePartitionRunner installs the people's-partitions hooks, the running
// caps (an admin's or a tile manager's numbers, which take the place of the
// runner's rule of memory), the broker's view of the runner (which
// people's instances may bind their volumes; a switch's stops) and the mode
// transitions: every rescan that changes a tile's partition state tells the
// runner before it is published, so instances the new state doesn't cover
// stop, their tokens revoked, first (01 §6, 02 §2); then the tile's
// people's-partition tokens are revoked wholesale, whoever registered them.
func (st *State) wirePartitionRunner() {
	run, brk := st.Run, st.Broker
	run.PartitionIdent = brk.PartitionIdent
	run.ShouldRunPartition = func(tile, dep, part, uid string) bool {
		return brk.ShouldRunPartition(tile, dep, part, uid) && brk.PartitionEncryptionHoldReason(tile, dep, part) == ""
	}
	run.PartitionEnv = func(c *registry.Component, dep, part string) []string { // XBIN_PARTITION is the runner's own
		env, _ := brk.PartitionEnv(c, dep, part)
		return env
	}
	run.RegisterPartitionInstance = st.registerPartitionInstance
	run.PartitionEvent = brk.PublishPartitionState
	run.PartitionExit = brk.NotePartitionExit // partition.json's crash metadata (F5)
	// a sealed component's row may give its partitions a cap in memory's
	// place (sealed.Limits): the running cap where no admin set one, and the
	// idle stop
	run.PartitionCapsFor = func(tile string) (perTile, workspace int) {
		perTile, workspace = brk.PartitionCaps(tile)
		if perTile == 0 {
			perTile = st.Sealed.Limits(tile).MaxRunning
		}
		return perTile, workspace
	}
	run.PartitionLoweredFor = brk.PartitionLowered
	run.PartitionIdleFor = func(tile string) time.Duration { return st.Sealed.Limits(tile).IdleStop }
	run.PartitionTurnedAway = brk.IdlePartitionVolumes // the hold check above mounted them for a start admission refused (I2)
	run.PartitionVolumes = brk.PartitionVolumes        // what serves them counts as the person's instance's
	brk.SetPartitionRoom(run.PartitionRoom)
	brk.SetPartitionRunner(run.PartitionRunning, run.StopPartitions, st.Auth.RevokePartitionInstances)
	// one person's instance stopped: a revoked consent stops the caller's
	// instance of the person (F10), a personal bind's change restarts the
	// person's (F15) — TestPartitionConsentWiring, TestPersonalBindRestartWired
	brk.SetPartitionInstanceStop(run.StopPartition)
	st.Reg.OnPartitionChange(func(c *registry.Component, old, new registry.PartitionMode) {
		run.PartitionsChanged(c, runningSpec(old), runningSpec(new))
	})
	st.Reg.OnPartitionChange(func(c *registry.Component, _, new registry.PartitionMode) {
		if !runningSpec(new).User {
			st.Auth.RevokePartitionInstances(c.Path) // 02 §2: none authenticates past the change
		}
	})
	st.Reg.OnPartitionChange(brk.PartitionTileChanged) // a tile that went takes the consents naming it
	st.wirePartitionOps()                              // the partitions API's runner side, the people hooks (partitionops.go)
}

// runningSpec is the partition spec a tile in mode m runs: its recorded mode
// while it is partitioned; none while unpartitioned, pending or invalid
// (nothing of the primary runs then, PD-50).
func runningSpec(m registry.PartitionMode) registry.PartitionSpec {
	if m.State != registry.PartitionPartitioned {
		return registry.PartitionSpec{}
	}
	return m.Recorded
}
