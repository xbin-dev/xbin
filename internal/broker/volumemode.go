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
// It is asked for where cap:containers changes hands (grantRestart, capSweep),
// and by whoever finds a volume in the old mode when he starts (haveOne). That
// catches every other reason: a save that changes a type stops nobody until
// somebody starts who needs the volume in the new mode.

import (
	"log/slog"
	"maps"
	"slices"
	"sync"
)

// changeModes stops whoever has a volume in a mode it wouldn't be mounted in
// now, and starts the backends among them again; it answers their tiles. It
// returns at once: the stops take seconds, and a start may be asking. Whoever
// was told to go isn't told again.
func (b *Broker) changeModes() (tiles []string) {
	if b.PauseBackends == nil {
		return nil // nobody stops here, so nobody is told
	}
	var old []*volumeHolder
	for _, h := range b.holders.now() {
		if b.inOldMode(h) && b.holders.toGo(h) {
			old = append(old, h)
		}
	}
	if len(old) == 0 {
		return nil
	}
	again, boxes := map[string]bool{}, map[string]bool{} // tiles, and the scopes of sandboxes
	for _, h := range old {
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

// inOldMode reports whether h has a volume in a mode that it wouldn't be
// mounted in now. One that isn't declared any more keeps its mode: nobody
// else asks for it.
func (b *Broker) inOldMode(h *volumeHolder) bool {
	return slices.ContainsFunc(h.uses, func(u volumeUse) bool {
		if u.bind.Omit {
			return false
		}
		set, _ := b.declaredIn(u.ns.scope, u.ns.dep)
		res, ok := set[u.rt.Name]
		return ok && b.resSingleTenant(u.ns.scope, res.Type) != u.single
	})
}
