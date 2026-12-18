// Package obs is the workspace's observability plane — what a workspace
// tells its people about its tiles and what they keep for themselves:
// tile status reports (in-memory, cleared when a backend restarts), per-user
// preferences (the shell's layout, any tile's own per-user state) and the
// backends' logs. The first plane lifted out of the broker (D63): it needs
// nothing of the broker but a few answers, so it takes them as fields.
package obs

import (
	"sync"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/util"
)

// Plane serves /tile-report, /tile-changed, /prefs and /logs.
type Plane struct {
	Root         string                    // the workspace root: data/prefs, .xbin/log
	Hub          *events.Hub               // status events out, build-start events in
	IsAdmin      func(auth.Principal) bool // who may report for any tile and read every status
	HasComponent func(path string) bool    // whether a path is a registered component (logs)
	// AgentHides reports a tile a status listing leaves out for p: p is a
	// person's workspace agent and the tile's org keeps it out (the server's
	// DelegateHides); nil: nothing is left out.
	AgentHides func(p auth.Principal, tile string) bool

	// The deployment input (D127h): Primary names a tile's primary deployment;
	// Addressed answers which deployment of a tile a request by p reaches
	// (11-contract §0.4 DR1: the tile's own principals their bound
	// deployment, anyone else the primary), util.ErrNoDeployment for one
	// that no longer exists and any other error a refusal. The deployments
	// plane's answers, through the broker; nil: main, the only deployment of
	// a tile without a record.
	Primary   func(tile string) string
	Addressed func(p auth.Principal, tile string) (string, error)
	// PartitionID is a user partition's id (its pkey, the broker's), which
	// keys its stored status (partitionstatus.go); nil: the wire key.
	PartitionID func(part util.Partition) (string, error)
	// PrefsKey names main's prefs bucket of a frame's component (the
	// registry's): util.CompKey for a tile, util.DirKey(tile, path) for a
	// sub-path of one — a frame token is minted for a sub-path too, and a
	// sub-path ground to another tile's CompKey must not reach its viewers'
	// prefs of that tile. false: none may be kept. nil: CompKey.
	PrefsKey func(comp string) (string, bool)
	// PartitionLog answers which log GET /logs on a partitioned tile reads
	// (partitionlogs.go); nil: every tile's logs as before partitions.
	PartitionLog PartitionLogFunc

	statusMu sync.Mutex
	statuses map[string]statusRec // component → last reported status
	// a person's partition's status (partitionstatus.go): tile\0pkey → last
	partStatuses map[string]partStatus

	prefsMu    sync.Mutex
	prefsLocks map[string]*sync.Mutex // bucket file → its read-modify-write lock
	mend       *layoutMends           // the lines xbind applied to a person's layout (layoutwrite.go, D363)

	changed changedLimiter // POST /tile-changed's rate windows (changed.go)
}

// Register mounts the plane's routes and starts the status watcher.
func (o *Plane) Register(srv *server.Server) {
	o.statuses = map[string]statusRec{}
	o.registerStatus(srv)
	o.registerPrefs(srv)
	o.registerLogs(srv)
	o.registerChanged(srv)
}

// primary names tile's primary deployment.
func (o *Plane) primary(tile string) string {
	if o.Primary != nil {
		return o.Primary(tile)
	}
	return util.MainDeployment
}

// addressed is the deployment of tile a request by p reaches.
func (o *Plane) addressed(p auth.Principal, tile string) (string, error) {
	if o.Addressed != nil {
		return o.Addressed(p, tile)
	}
	if p.Component == tile && p.Deployment != "" && p.Deployment != util.MainDeployment {
		return "", util.NoDeployment(tile, p.Deployment)
	}
	return util.MainDeployment, nil
}
