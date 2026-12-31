package broker

// volumemode.go: volumes that are to be mounted in another way than those who
// have them have them. The filesystem resources of a scope that hosts
// containers are mounted single-tenant (resSingleTenant), and what decides
// that changes under running tiles: cap:containers is granted, revoked or
// taken by an org's ceiling, a tile that holds it comes into the scope or
// leaves it, a resource gets another type.
//
// A view has one mode at a time, so nobody gets it in the new one while
// somebody has it in the old one, and to take it from under him would lose
// what he writes. So he is stopped: every backend and tile sandbox that has a
// volume in the old mode, all of them before any starts again. The backends
// that ran start again at once, and mount it anew.
//
// It is asked for where cap:containers changes hands (modesChanged: a grant,
// its loss, a ceiling), and by whoever starts and finds a volume in the other
// mode (haveOne). That catches every other reason. A save that changes a type
// is one, and it stops nobody by itself: what it saved may not even compile, so
// the version that runs goes on until one starts that needs the new mode.

import (
	"log/slog"
	"maps"
	"slices"
	"sync"
)

// modesChanged is changeModes for what cap:containers alone changes: whoever has
// a volume otherwise than it would be mounted now for what he has it as.
func (b *Broker) modesChanged() (tiles []string) {
	return b.changeModes(func(u volumeUse) bool { return b.resSingleTenant(u.rt.Scope, u.typ) != u.single })
}

// changeModes stops whoever has a volume that old picks, and starts the
// backends among them again; it answers their tiles. It returns at once: the
// stops take seconds, and a start may be asking. Whoever was told to go isn't
// told again.
func (b *Broker) changeModes(old func(volumeUse) bool) (tiles []string) {
	if b.PauseBackends == nil {
		return nil // nobody stops here, so nobody is told
	}
	var leave []*volumeHolder
	for _, h := range b.holders.now() {
		if slices.ContainsFunc(h.uses, func(u volumeUse) bool { return !u.bind.Omit && old(u) }) && b.holders.toGo(h) {
			leave = append(leave, h)
		}
	}
	if len(leave) == 0 {
		return nil
	}
	again, boxes := map[string]bool{}, map[string]bool{} // tiles, and the scopes of sandboxes
	for _, h := range leave {
		if !h.sandbox {
			again[h.tile] = true
		} else if c, ok := b.Reg.Component(h.tile); ok {
			boxes[c.Scope] = true
		}
	}
	tiles = slices.Sorted(maps.Keys(again))
	slog.Info("resource encryption: files are to be mounted in another way (cap:containers), so what has them stops, and the backends start again", "backends", tiles, "sandboxes of", slices.Sorted(maps.Keys(boxes)))
	go func() {
		start := func() {}
		var stopped sync.WaitGroup
		if len(tiles) > 0 {
			stopped.Go(func() { start = b.PauseBackends(tiles) })
		}
		if len(boxes) > 0 {
			stopped.Go(func() { b.stopScopeMounts(boxes) })
		}
		stopped.Wait()
		start()
	}()
	return tiles
}
