package broker

// partitionroom.go: how many of a tile's people run at once, as the
// partitions API says it (docs/protocol/orgs.md, partitions.md). A number that
// an admin or a tile manager set is that number. Where none is set memory
// decides (runner/partroom.go), and what is said is how many could run at once
// as things are now: it changes with what they take.

import (
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/runner"
)

// SetPartitionRoom installs the runner's look at what there is room for
// (boot).
func (b *Broker) SetPartitionRoom(f func(tile string) runner.PartitionRoom) {
	b.plim.mu.Lock()
	b.plim.room = f
	b.plim.mu.Unlock()
}

// partitionRoom is what there is room for now on tile, "" for a tile nothing
// is known of; the zero value where there is no runner. The runner asks for
// the numbers that were set (PartitionCaps): b.plim.mu must not be held.
func (b *Broker) partitionRoom(tile string) runner.PartitionRoom {
	b.plim.mu.Lock()
	f := b.plim.room
	b.plim.mu.Unlock()
	if f == nil {
		return runner.PartitionRoom{}
	}
	return f(tile)
}

// runningView is one cap on the wire: number is what was set, 0 for nothing.
// How many people run now, and what they take, is for those only who see the
// tile's totals.
func runningView(number int, room runner.PartitionRoomOf, totals bool) map[string]any {
	v := map[string]any{"maxRunning": setOr(number, room.Fits), "byMemory": number <= 0 && room.Budget > 0}
	if totals {
		v["running"], v["fits"] = room.Running, room.Fits
		v["takesBytes"], v["budgetBytes"] = room.Takes, room.Budget
	}
	return v
}

// limitsView is a tile's limits on the wire.
func limitsView(number int, bytes int64, room runner.PartitionRoom, totals bool) map[string]any {
	v := runningView(number, room.Tile, totals)
	v["partitionBytes"] = bytes
	if totals {
		v["eachBytes"] = room.Each
	}
	return v
}

// PartitionVolumes is how many encrypted volumes of their own a person's
// partition of deployment dep of c has, the runner's hook: one for each
// file-backed resource of its scope that it uses and that isn't shared.
func (b *Broker) PartitionVolumes(c *registry.Component, dep string) int {
	if b.resenc == nil || c.Scope == "" {
		return 0
	}
	own := map[string]bool{}
	for _, u := range b.usedBy(c, dep) {
		rt, res, ok := b.envTarget(c, dep, u.Target)
		if ok && fileBackedType(res.Type) && rt.Scope == c.Scope && res.Shared != registry.SharedAll && res.Shared != registry.SharedRead {
			own[rt.Name] = true
		}
	}
	return len(own)
}
