package broker

// startregs.go — what a version registers while it starts, on a cron or bus
// resource only its own code declares (D440). The running version must not
// feel it: such a job would tick at it, or take the place of its own job of
// the same name, and would stay when the start fails. So it waits: it is
// stored once the version runs, and forgotten with a start that fails. On a
// resource the running version declares too, a registration counts at once,
// as it always has.

import (
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/util"
)

type startKey struct{ tile, dep string }

// waitingReg is one registration that waits: a cron job or bus subscription
// (typ, the resource's type) by its name, and what stores it.
type waitingReg struct {
	typ, name string
	store     func() error
}

// startingVersion is a checkpoint a deploy is starting: its tree, and what
// it registered so far.
type startingVersion struct {
	root    string
	waiting []waitingReg
}

// startingVersions are the versions being started, one per deployment. The
// zero value is ready. mu is held while a registration is stored, so the
// latest word of a version stands, also across the end of its start.
type startingVersions struct {
	mu sync.Mutex
	of map[startKey]*startingVersion
}

// begin notes that tile's deployment dep starts the checkpoint at root, until
// ended, which stores what waits when the version runs.
func (s *startingVersions) begin(tile, dep, root string) (ended func(runs bool)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.of == nil {
		s.of = map[startKey]*startingVersion{}
	}
	k, v := startKey{tile, dep}, &startingVersion{root: root}
	s.of[k] = v
	return func(runs bool) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.of[k] != v {
			return
		}
		delete(s.of, k)
		if !runs {
			return
		}
		for _, r := range v.waiting {
			if err := r.store(); err != nil {
				slog.Warn("a registration made at the start isn't stored", "tile", tile, "deployment", dep, "type", r.typ, "name", r.name, "err", err)
			}
		}
	}
}

// ofLocked is the version p's backend runs, while it starts as deployment dep
// of tile; nil otherwise.
func (s *startingVersions) ofLocked(p auth.Principal, tile, dep string) *startingVersion {
	if v := s.of[startKey{tile, dep}]; v != nil && p.Component == tile && p.CodeRoot == v.root {
		return v
	}
	return nil
}

// is reports whether p is a backend that starts as deployment dep of tile.
func (s *startingVersions) is(p auth.Principal, tile, dep string) bool {
	if p.CodeRoot == "" { // most callers, among them a bus delivery's check
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ofLocked(p, tile, dep) != nil
}

// forget drops p's waiting registration; false when none waits.
func (s *startingVersions) forget(p auth.Principal, tile, dep, typ, name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.ofLocked(p, tile, dep)
	return v != nil && v.forget(typ, name)
}

func (v *startingVersion) forget(typ, name string) bool {
	n := len(v.waiting)
	v.waiting = slices.DeleteFunc(v.waiting, func(r waitingReg) bool { return r.typ == typ && r.name == name })
	return len(v.waiting) < n
}

// register stores a registration p makes for deployment dep of tile on rt, a
// resource of type typ (regRes): with store, now or, where only the version
// that starts declares rt, once it runs; waits says which. The end of the
// start is told apart from its middle under one lock, so nothing a version
// that failed still sends is stored.
func (b *Broker) register(p auth.Principal, tile, dep string, rt resTarget, typ, name string, store func() error) (waits bool, err error) {
	s := &b.starting
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.ofLocked(p, tile, dep)
	if v != nil {
		v.forget(typ, name)
	}
	if !b.newToRunning(p, tile, dep, rt, typ) {
		return false, store()
	}
	if v == nil {
		if _, res, ok := b.parseRes(rt.String()); ok && res != nil && res.Type == typ {
			return false, store() // the primary declares it
		}
		return false, statusErr{http.StatusNotFound, "no such " + typ + " resource (declare one in scope.json)"}
	}
	if typ == "bus" {
		if err := b.busRoom(tile, dep, name, v.waiting); err != nil {
			return false, err
		}
	}
	v.waiting = append(v.waiting, waitingReg{typ, name, store})
	return true, nil
}

// newToRunning reports whether the code p's backend runs declares rt as a
// resource of type typ and the code deployment dep of tile is recorded to
// run doesn't.
func (b *Broker) newToRunning(p auth.Principal, tile, dep string, rt resTarget, typ string) bool {
	if p.Component != tile || p.CodeRoot == "" || !b.ownScope(tile, p.CodeRoot, rt.Scope) {
		return false
	}
	own, _ := b.declaredTo(tile, p.CodeRoot, rt.Scope, dep)
	runs, _ := b.declaredIn(rt.Scope, dep)
	return own[rt.Name].Type == typ && runs[rt.Name].Type != typ
}

// busRoom refuses a waiting subscription that wouldn't fit once it is stored.
func (b *Broker) busRoom(tile, dep, name string, waiting []waitingReg) error {
	names := map[string]bool{}
	if dep == util.MainDeployment {
		for _, s := range b.bus.forComponent(tile) {
			names[s.Name] = true
		}
	} else {
		for _, v := range b.bus.depViews(dep, func(t string) bool { return t == tile }) {
			names[v.Name] = true
		}
	}
	for _, r := range waiting {
		if r.typ == "bus" {
			names[r.name] = true
		}
	}
	if !names[name] && len(names) >= busSubsPerComp {
		return statusErr{http.StatusConflict, fmt.Sprintf("%s already has %d bus subscriptions (the limit) — delete one first", tile, len(names))}
	}
	return nil
}
