package broker

// importnotify.go — how an imported tile's managers are told (D289, spec
// §4.6): the update service sets a tile's alert while an update waits for
// them, failed, or the repository can't be reached, and pushes it once per
// state and version. The alert is GET /alerts' row for the tile's managers
// alone — it names the repository and versions, which only people who may
// read the tile may learn, and asks for a manager's act — and the push goes
// to the same people, at most once per tile per partitionPushQuiet, as the
// partition-switch notices do (a repository that changes its mind every
// minute can't burn the managers' push budget).

import (
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/imports"
)

// importAlerts is the imports alert of each imported tile that has one: in
// memory, set by the update service (which sets every tile's again at its
// first pass after a start).
type importAlerts struct {
	mu     sync.Mutex
	alerts map[string]imports.Alert // tile → its alert
	pushed map[string]time.Time     // tile → its last push
}

// ImportNotifier is the update service's Notifier (imports.Notifier).
func (b *Broker) ImportNotifier() imports.Notifier { return importNotifier{b} }

type importNotifier struct{ b *Broker }

// Alert sets tile's alert; nil clears it. The service calls it while it
// holds the tile's state: it only records.
func (n importNotifier) Alert(tile string, a *imports.Alert) {
	ia := &n.b.importAlerts
	ia.mu.Lock()
	defer ia.mu.Unlock()
	if a == nil {
		delete(ia.alerts, tile)
		return
	}
	if ia.alerts == nil {
		ia.alerts = map[string]imports.Alert{}
	}
	ia.alerts[tile] = *a
}

// Push sends a notice to tile's managers, unless the tile's last one went
// out within partitionPushQuiet.
func (n importNotifier) Push(tile, kind, title, body string) {
	ia := &n.b.importAlerts
	now := partitionNow()
	ia.mu.Lock()
	if at, ok := ia.pushed[tile]; ok && now.Sub(at) < partitionPushQuiet {
		ia.mu.Unlock()
		return
	}
	if ia.pushed == nil {
		ia.pushed = map[string]time.Time{}
	}
	for t, at := range ia.pushed { // keep the map small: forget quiet ones
		if now.Sub(at) >= partitionPushQuiet {
			delete(ia.pushed, t)
		}
	}
	ia.pushed[tile] = now
	ia.mu.Unlock()
	for _, user := range n.b.tileManagers(tile) {
		n.b.pushPerson(user, tile, kind, title, body, "c/"+tile+"/", "import:"+tile)
	}
}

// importAlertRows are GET /alerts' imports rows for p: a tile's, to a
// manager of it in their own session.
func (b *Broker) importAlertRows(p auth.Principal) []Alert {
	if !personOwnSession(p) {
		return nil
	}
	ia := &b.importAlerts
	ia.mu.Lock()
	var tiles []string
	for t := range ia.alerts {
		tiles = append(tiles, t)
	}
	slices.Sort(tiles)
	var out []Alert
	for _, t := range tiles {
		a := ia.alerts[t]
		out = append(out, Alert{Level: a.Level, Kind: a.Kind, Tile: t, Message: a.Message})
	}
	ia.mu.Unlock()
	// judged outside the alerts' lock: the service never waits on a reader
	return slices.DeleteFunc(out, func(a Alert) bool {
		_, reg := b.Reg.Component(a.Tile)
		return !reg || strings.TrimSpace(a.Message) == "" || !b.MayManageDeployments(p, a.Tile)
	})
}
