package broker

// importnotify.go — how an imported tile's managers are told (D289, spec
// §4.6): the update service sets a tile's alert while an update waits for
// them, failed, or the repository can't be reached, and tells it once per
// state and version. The alert is GET /alerts' row for the tile's managers
// alone — it names the repository and versions, which only people who may
// read the tile may learn, and asks for a manager's act — and the same
// people get a notice, pushed at most once per tile per partitionPushQuiet,
// as the partition-switch notices are (a repository that changes its mind
// every minute can't burn the managers' push budget). The notice is one a
// tile, and goes when the alert does: the update was installed, a check
// went through again (personnotice.go).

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

// Alert sets tile's alert; nil clears it, and ends what its managers were
// told of it. The service calls it while it holds the tile's state: beside
// that it only records.
func (n importNotifier) Alert(tile string, a *imports.Alert) {
	defer n.b.noticeTurn()()
	ia := &n.b.importAlerts
	ia.mu.Lock()
	if a == nil {
		delete(ia.alerts, tile)
		ia.mu.Unlock()
		n.b.noticeDone("", tile, importRef(tile))
		return
	}
	if ia.alerts == nil {
		ia.alerts = map[string]imports.Alert{}
	}
	ia.alerts[tile] = *a
	ia.mu.Unlock()
}

// importAsks is what each kind asks of a manager: to install an update when
// they like; to decide; or, any other, to know that updates are stuck.
var importAsks = map[string]PersonNotice{
	"tile." + imports.AlertUpdate: {Quiet: true},
	"tile." + imports.AlertReview: {Needs: true},
	"tile." + imports.AlertMoved:  {Needs: true},
}

// Push sends a notice to tile's managers, pushed unless the tile's last one
// was within partitionPushQuiet — while what it says still stands: the
// service tells after it lets go of the tile's state, and may have cleared
// or changed the alert since.
func (n importNotifier) Push(tile, kind, title, body string) {
	defer n.b.noticeTurn()()
	ia := &n.b.importAlerts
	now := partitionNow()
	ia.mu.Lock()
	if a, ok := ia.alerts[tile]; !ok || "tile."+a.Kind != kind {
		ia.mu.Unlock()
		return
	}
	at, ok := ia.pushed[tile]
	due := !ok || now.Sub(at) >= partitionPushQuiet
	if due {
		if ia.pushed == nil {
			ia.pushed = map[string]time.Time{}
		}
		for t, at := range ia.pushed { // keep the map small: forget quiet ones
			if now.Sub(at) >= partitionPushQuiet {
				delete(ia.pushed, t)
			}
		}
		ia.pushed[tile] = now
	}
	ia.mu.Unlock()
	m := importAsks[kind]
	m.Tile, m.Kind, m.Title, m.Body, m.Link, m.Ref, m.Unpushed = tile, kind, title, body, "c/"+tile+"/", importRef(tile), !due
	for _, m.User = range n.b.tileManagers(tile) {
		n.b.tellPerson(m)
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
