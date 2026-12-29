package boot

// machineoom.go — the alert for what the kernel ended because memory ran out
// for everybody: in the machine, or in the cgroup that xbind and its
// sandboxes are in. It takes a tile's backend then, never xbind
// (internal/sandbox/oomscore_linux.go). The tile's memory limit has nothing
// to do with that, so nobody is asked to raise it (runner.OOMEvent.Machine);
// what the alert says is which tile it was, for an hour after the last time.

import (
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/broker"
)

// machineOOMFor is how long the alert stays.
const machineOOMFor = time.Hour

// machineOOM is what was ended so, by the name an alert has for it. The zero
// value is ready.
type machineOOM struct {
	mu  sync.Mutex
	hit map[string]*machineHit
}

type machineHit struct {
	tile        string // "": for admins alone, as a tile's other alerts of its kind
	since, last time.Time
	n           int
}

// note says that something of who, a tile or a part of one, was ended.
func (m *machineOOM) note(who, tile string, now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.hit == nil {
		m.hit = map[string]*machineHit{}
	}
	h := m.hit[who]
	if h == nil || now.Sub(h.last) > machineOOMFor {
		h = &machineHit{tile: tile, since: now}
		m.hit[who] = h
	}
	h.last = now
	h.n++
}

func (m *machineOOM) alerts(now time.Time) (out []broker.Alert) {
	m.mu.Lock()
	defer m.mu.Unlock()
	maps.DeleteFunc(m.hit, func(_ string, h *machineHit) bool { return now.Sub(h.last) > machineOOMFor })
	for _, who := range slices.Sorted(maps.Keys(m.hit)) {
		h := m.hit[who]
		when := " at " + h.last.UTC().Format("15:04 UTC")
		if h.n > 1 {
			when = fmt.Sprintf(", %d× since %s", h.n, h.since.UTC().Format("15:04 UTC"))
		}
		out = append(out, broker.Alert{Level: "warn", Kind: "memory", Tile: h.tile,
			Message: "xbin's machine ran out of memory, and the kernel ended the backend of " + who + when + ". It starts again when it is used."})
	}
	return out
}
