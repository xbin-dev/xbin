package deployments

// nextscope.go — a deploy whose version brings the tile's first scope.json
// (D440). A resource is made for a scope the registry knows, and it may not
// know this one yet when the version starts:
//   - the file was saved a moment ago and the watcher hasn't told: a deploy
//     sent right after the save. A scan finds it;
//   - the tile's scope follows the code that runs, which has none: an
//     imported tile, whose folder stands empty, or one whose work tree has no
//     valid manifest. The swap would tell the registry, too late for a
//     version that opens its database at its start, so it is told ahead.
//
// For any other tile the work tree says whether the directory is a scope.

import (
	"slices"
	"sync"

	"github.com/xbin-dev/xbin/internal/registry"
)

// nextScopes are the tiles whose directory is a scope for the version that
// is starting. A tile has one deploy of its primary at a time.
type nextScopes struct {
	mu    sync.Mutex
	tiles []string
}

func (n *nextScopes) add(tile string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.tiles = append(n.tiles, tile)
}

func (n *nextScopes) drop(tile string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.tiles = slices.DeleteFunc(n.tiles, func(t string) bool { return t == tile })
}

// NextScopes is the registry's hook (Registry.NextScopes).
func (p *Plane) NextScopes() []string {
	p.next.mu.Lock()
	defer p.next.mu.Unlock()
	return slices.Clone(p.next.tiles)
}

// rootNext sees to it, before attempt a starts, that c's directory is a scope
// where a's version has a scope.json, and answers c as the registry has it
// then. ended is told how the start ended: swapped, the record's code has the
// scope.json; otherwise a directory that was told ahead is no scope again. It
// scans the workspace only for a version that needs it.
func (p *Plane) rootNext(a *attempt, c *registry.Component) (now *registry.Component, ended func(swapped bool)) {
	nothing := func(bool) {}
	if a.Tree == "" || c.Scope == a.tile {
		return c, nothing
	}
	if pc, err := p.readCode(a.tile, a.Tree); err != nil || pc.Scope == nil { // what can't be read, the deploy says
		return c, nothing
	}
	scan := func() *registry.Component {
		_ = p.Reg.Rescan()
		if n, ok := p.component(a.tile); ok {
			return n
		}
		return c
	}
	if c = scan(); c.Scope == a.tile || a.Deployment != p.Primary(a.tile) || !(c.Kept || c.Imported || a.imp != nil) {
		return c, nothing
	}
	p.next.add(a.tile)
	return scan(), func(swapped bool) {
		p.next.drop(a.tile)
		if !swapped {
			_ = p.Reg.Rescan()
		}
	}
}
