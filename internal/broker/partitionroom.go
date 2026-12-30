package broker

// partitionroom.go: how many of a tile's people run at once, as the
// partitions API says it (docs/protocol/orgs.md, partitions.md). An admin's
// number is that number. Where none is set memory decides (runner/partroom.go),
// and what is said is how many could run at once as things are now: it changes
// with what they take. A tile manager's number holds beside either.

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

// runningView is one cap on the wire: admins is the number an admin set,
// managers a tile manager's, 0 for none. How many people run now, and what they
// take, is for those only who see the tile's totals.
func runningView(admins, managers int, room runner.PartitionRoomOf, totals bool) map[string]any {
	number := lowerOf(admins, managers)
	v := map[string]any{"maxRunning": number, "byMemory": false}
	if number > 0 {
		v["atMost"] = number
	}
	if admins <= 0 && room.Budget > 0 && (number <= 0 || room.Fits < number) {
		v["maxRunning"], v["byMemory"] = max(1, room.Fits), true // 0 would read as "no cap" to who knows only this field
	}
	if totals {
		v["running"], v["fits"] = room.Running, room.Fits
		v["takesBytes"], v["budgetBytes"] = room.Takes, room.Budget
	}
	return v
}

// tileLimitsView is a tile's limits on the wire.
func (b *Broker) tileLimitsView(tile string, room runner.PartitionRoom, totals bool) map[string]any {
	admins, _ := b.PartitionCaps(tile)
	v := runningView(admins, b.PartitionLowered(tile), room.Tile, totals)
	v["partitionBytes"] = b.PartitionBytes(tile)
	if totals {
		v["eachBytes"] = room.Each
	}
	return v
}

// partitionLimitsView is POST /partitions/limits' answer: tile's limits, if one
// was named, the workspace's, and what the memory alone would allow.
func (b *Broker) partitionLimitsView(tile string, admin bool) map[string]any {
	room := b.partitionRoom(tile)
	_, workspace := b.PartitionCaps(tile)
	v := map[string]any{
		"workspace": runningView(workspace, 0, room.All, admin),
		"defaults":  map[string]any{"maxRunning": room.Tile.Fits, "workspaceMaxRunning": room.All.Fits},
	}
	if tile != "" {
		v["tile"], v["limits"] = tile, b.tileLimitsView(tile, room, true)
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
