package boot

// turnsettle.go — what a coding agent's turn let go of, until it runs or
// doesn't. A turn's end is when its saves begin to go live, so whoever asks
// then what became of them is answered from the version before. A person's
// workspace agent asks exactly then: it is told that its tile agent's turn
// is over. So the session says `settling` from that moment until every tile
// it has is built and started or has failed, two minutes at most, and its
// agent is told again that the session changed (server/tilesaved.go).
//
// How what is saved in one tile stands (tileSaved) is asked apart from
// this, whoever saved it.

import (
	"cmp"
	"context"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/turnhold"
	"github.com/xbin-dev/xbin/internal/util"
)

const (
	// settlingMax is how long a turn that is over says that it settles.
	settlingMax = 2 * time.Minute
	// settlingLook is how often it is looked whether it does still.
	settlingLook = 100 * time.Millisecond
)

// settling is the sessions whose turn is over and whose saves are on their
// way.
type settling struct {
	saves func(tiles []string)   // returns once every save made so far is known (State.settleSaves)
	going func(tile string) bool // what is saved in tile is on its way (State.goesLive)
	// starter is whose person's agent started session id ("" nobody's): only
	// that asks, and hears of it (told: Broker.NotifyHolder)
	starter func(id string) (holder, user string)
	told    func(holder, user, kind, id string)

	mu sync.Mutex
	by map[string]*letsGo
}

// letsGo is one turn's end.
type letsGo struct {
	tiles  []string
	ctx    context.Context
	cancel context.CancelFunc
	drove  chan struct{} // closed once what several tiles let go of was driven, and their agent told of it
}

// turn says that the turn of session id on tiles began (on) or is over. It
// is called before the tracker lets go of them.
func (g *settling) turn(id string, tiles []turnhold.Held, on bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if e := g.by[id]; e != nil {
		e.cancel()
		delete(g.by, id)
	}
	if on || g.starter == nil {
		return
	}
	e := &letsGo{drove: make(chan struct{})}
	for _, h := range tiles {
		e.tiles = append(e.tiles, h.Tile)
	}
	if len(tiles) < 2 { // one tile's is driven by the time it was let go of
		close(e.drove)
	}
	e.ctx, e.cancel = context.WithTimeout(context.Background(), settlingMax)
	if g.by == nil {
		g.by = map[string]*letsGo{}
	}
	g.by[id] = e
	go g.follow(id, e)
}

// of reports whether session id says that it settles.
func (g *settling) of(id string) bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.by[id] != nil
}

// driven is called as what session id, on several tiles, let go of begins to
// be driven, and answers what to call once it was.
func (g *settling) driven(id string) (over func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	e := g.by[id]
	if e == nil {
		return func() {}
	}
	return sync.OnceFunc(func() { close(e.drove) })
}

// follow waits until everything of e runs or doesn't, and says so.
func (g *settling) follow(id string, e *letsGo) {
	holder, user := g.starter(id)
	defer func() {
		e.cancel()
		g.mu.Lock()
		over := g.by[id] == e
		if over {
			delete(g.by, id)
		}
		g.mu.Unlock()
		if over && holder != "" {
			g.told(holder, user, "session", id)
		}
	}()
	if holder == "" {
		return
	}
	g.saves(e.tiles) // one made as the turn ended is still on its way to the router
	select {
	case <-e.drove:
	case <-e.ctx.Done():
		return
	}
	for {
		busy := false
		for _, tile := range e.tiles {
			busy = busy || g.going(tile)
		}
		if !busy {
			return
		}
		select {
		case <-time.After(settlingLook):
		case <-e.ctx.Done():
			return
		}
	}
}

// goesLive reports whether what is saved in tile is being built or started,
// or is about to be.
func (st *State) goesLive(tile string) bool {
	if st.turnHold.Going(tile) {
		return true
	}
	dep, _ := st.savesGoTo(tile)
	return st.Run != nil && st.Run.Settling(tile, dep)
}

// savesGoTo is the deployment that saves in tile go to — while its live
// reload is paused (attached false) the one people use, which they don't.
func (st *State) savesGoTo(tile string) (dep string, attached bool) {
	if st.Deployments == nil {
		return util.MainDeployment, true
	}
	if dep, attached = st.Deployments.LiveReload(tile); attached {
		return cmp.Or(dep, util.MainDeployment), true
	}
	return cmp.Or(st.Deployments.Primary(tile), util.MainDeployment), false
}

// tileSaved is how what is saved in tile stands (GET /delegate/tile's saved).
func (st *State) tileSaved(tile string) server.TileSaved {
	dep, attached := st.savesGoTo(tile)
	out := server.TileSaved{State: server.SavedLive}
	guarded := false
	if st.Deployments != nil {
		if dep != cmp.Or(st.Deployments.Primary(tile), util.MainDeployment) {
			out.Deployment = dep
		}
		_, guarded = st.Deployments.Branches(tile, dep)
	}
	hold := st.turnHold.StatusOf(tile)
	c, ok := st.Reg.Component(tile)
	runs := ok && c.HasBackend() && st.Run != nil
	switch {
	case !attached:
		out.State = server.SavedPaused
	case st.goesLive(tile):
		out.State = server.SavedBuilding
	case hold.Held && hold.Changed > 0:
		out.State = server.SavedHeld
	case runs && st.Run.DeploymentStatus(tile, dep).Error != "":
		d := st.Run.DeploymentStatus(tile, dep)
		out.State, out.Why, out.Serves = server.SavedFailed, strings.TrimSpace(d.Error), d.Serving != ""
	case guarded:
		out.State = server.SavedBranch
	}
	return out
}
