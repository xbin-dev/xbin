package registry

// wsview.go — the workspace manifest as everything but its own file reads it
// (Workspace), made once. sealedView goes through every grant and every
// binding of the file, and it is asked for at each call from tile to tile,
// each page and each start, at some of them more than once. So the view, and
// with it the grant table by caller and target, is made at the first question
// after something it comes from changed, and every reader gets that one until
// the next change:
//
//   - the manifest and the sealed components: whoever replaces either drops
//     the view under the same lock (Rescan, MutateWorkspaceWhen). A grant that
//     was taken away is gone for every question asked once the write
//     returned: nobody is given a view made before it;
//   - which builtin providers a sealed component's defaults may bind to
//     (SealedProvider): the registry isn't told when that changes, so it asks
//     at every question, as it did when each question made its own view, and
//     makes the view again when an answer differs.
//
// A view is never written once it is made: what Workspace answers is shared
// by all its readers, and they change nothing in it.

import (
	"maps"
	"slices"
	"sync"
	"sync/atomic"
)

// wsView is one view of the workspace manifest.
type wsView struct {
	ws WorkspaceManifest
	// asked are the providers the sealed components' defaults name, and
	// available what SealedProvider said of each when this view was made.
	asked     []string
	available []bool
	// roles are the roles of the grant table's rows, by caller and target,
	// each pair's in the table's order.
	roles map[grantEnds][]string
}

type grantEnds struct{ from, target string }

// wsViews keeps the current view: none from a change until the next question.
type wsViews struct {
	cur    atomic.Pointer[wsView]
	making sync.Mutex // one reader makes it, the others wait for it
	made   atomic.Uint64
}

// view is the current view. The caller holds r.mu, shared or alone: what it is
// made from can't be replaced meanwhile, so the view that is kept is never
// older than the manifest and the sealed components beside it.
func (r *Registry) view() *wsView {
	if v := r.wsv.cur.Load(); v != nil && r.asAvailable(v) {
		return v
	}
	v := &wsView{}
	for _, sc := range r.sealed {
		v.asked = slices.AppendSeq(v.asked, maps.Values(sc.Defaults))
	}
	slices.Sort(v.asked)
	v.asked = slices.Compact(v.asked)
	for _, ref := range v.asked {
		v.available = append(v.available, r.providerAvailable(ref))
	}
	r.wsv.making.Lock() // (nothing of anybody else's runs while it is held)
	defer r.wsv.making.Unlock()
	if o := r.wsv.cur.Load(); o != nil && slices.Equal(o.asked, v.asked) && slices.Equal(o.available, v.available) {
		return o
	}
	// the table's word on sealed components, never the file's (sealed.go). A
	// default is judged by the answer kept above, not by a second one.
	v.ws = sealedView(r.workspace, r.sealed, func(ref string) bool {
		i := slices.Index(v.asked, ref)
		return i >= 0 && v.available[i]
	})
	v.ws.Resources = validResources(v.ws.Resources)
	v.ws.Grants = slices.Clip(v.ws.Grants) // a reader that appends gets a slice of its own
	v.roles = grantRoles(v.ws.Grants)
	r.wsv.made.Add(1)
	r.wsv.cur.Store(v)
	return v
}

// grantRoles is the grant table's roles by caller and target. Nearly every
// pair has one row: those share one array.
func grantRoles(grants []Grant) map[grantEnds][]string {
	roles, one := make(map[grantEnds][]string, len(grants)), make([]string, len(grants))
	for i, g := range grants {
		ends := grantEnds{g.From, g.Target}
		if had, ok := roles[ends]; ok {
			roles[ends] = append(had, g.Role)
			continue
		}
		one[i] = g.Role
		roles[ends] = one[i : i+1 : i+1]
	}
	return roles
}

func (r *Registry) providerAvailable(ref string) bool {
	return r.SealedProvider != nil && r.SealedProvider(ref)
}

// asAvailable reports whether the providers v's defaults name answer as they
// did when it was made.
func (r *Registry) asAvailable(v *wsView) bool {
	for i, ref := range v.asked {
		if r.providerAvailable(ref) != v.available[i] {
			return false
		}
	}
	return true
}

// Workspace returns the workspace manifest. Its Resources leave out names
// outside the resource name rule (resnames.go, D118) — never provisioned —
// while MutateWorkspace still writes back what the file declares. Its slices
// and maps are every reader's: they are only read.
func (r *Registry) Workspace() WorkspaceManifest {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.view().ws
}

// GrantRoles returns the roles of the grant table's rows (Workspace's Grants)
// from from on target, in the table's order; nil when it has none. It looks at
// no other row. The slice is only read.
func (r *Registry) GrantRoles(from, target string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.view().roles[grantEnds{from, target}]
}

// WorkForTests says how often the registry made a view of the manifest and
// copied the map of all scopes: both take longer the larger the workspace is,
// so a request causes neither.
func (r *Registry) WorkForTests() (views, copies uint64) { return r.wsv.made.Load(), r.copied.Load() }
