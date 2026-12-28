package broker

import (
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
)

// A tile that turns people's agents away takes none of theirs in: neither a
// plan's line nor a start of its coding agent, filed on its own, offered as a
// default or opened (D238). The consoles are such tiles whatever they say; a
// read-only one is no such tile.
func TestAgentLevelOffRefusesAStart(t *testing.T) {
	w := partRouteWS(t)
	b := w.b
	const holder = "apps/q"
	t.Cleanup(auth.TestSealDelegate(holder))
	pol := b.DelegationPolicy(nil)
	b.AgentPolicy = pol
	w.write(map[string]string{
		"apps/x/xbin.json":        `{"runtime":"go","agent":"off"}`,
		"apps/r/xbin.json":        `{"runtime":"go","agent":"read"}`,
		"apps/n/xbin.json":        `{"runtime":"go"}`,
		"tiles/manager/xbin.json": `{}`,
	})
	w.rescan()
	for tile, off := range map[string]bool{"apps/x": true, "tiles/manager": true, "apps/r": false, "apps/n": false} {
		start := pol.SessionAllows(delegation.Subject{Holder: holder, User: "alice", Tile: tile}, "claude")
		line := b.AgentLineAllows(holder, "alice", "", tile)
		if (start != nil) != off || (line != nil) != off {
			t.Errorf("%s (off: %v): a start %v, a plan's line %v", tile, off, start, line)
		}
		if off && start != nil && !strings.Contains(start.Error(), `its agent level is "off"`) {
			t.Errorf("%s: the start is refused for another reason: %v", tile, start)
		}
	}
}
