package boot

// tiletools.go — the door's tools for a tile's runtime and deployments
// (D343, internal/agenttools/tiletools): tile_status, tile_build,
// tile_logs, tile_deploy and tile_deployment. Each request they make is one
// of xbind's own API routes served in-process as the session's principal
// (server.ServeAPIAs), so a tool is judged as the same `bx` command from
// that session; boot only hands them the server and, for a session without
// the tile API (no token, so no principal), the two things it is given on
// its own tile: the facts its saves change, and a build now. A session on
// several tiles has them for each of its tiles, with that tile's own token,
// and builds all it changed as one (buildSessionTiles).

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/agenttools/tiletools"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/util"
)

// registerTileTools adds the tile tools to r. The server and the
// deployments plane are read at each call: boot makes them after the
// terminal manager that holds r.
func (st *State) registerTileTools(r *agenttools.Registry) {
	tiletools.Register(r, tiletools.Deps{
		Serve: func(w http.ResponseWriter, req *http.Request, p auth.Principal) {
			if st.Server == nil {
				server.WriteError(w, http.StatusServiceUnavailable, "xbind is still starting")
				return
			}
			st.Server.ServeAPIAs(w, req, p)
		},
		Bare:         st.bareTileFacts,
		BareBuild:    st.bareTileBuild,
		BuildSeveral: st.buildSessionTiles,
		Builds: func(session string) (ended func(func(), ...runner.BuildResult), told func(...runner.BuildResult)) {
			return st.several.builds(session)
		},
	})
}

// bareTileBuild is a code-only session's tile_build — the one thing these
// tools change for a session without the tile API, decided here (D344): a
// build now of its own tile, because a build is what its saves do at its
// turn's end anyway, and nothing more. Its person must still be allowed a
// terminal on the tile; the build is the tracker's, with the refusals a
// build now has for anyone (live reload paused, a target assigned a
// branch). A session with the tile API builds through POST /tile-build as
// its principal instead, judged by MayBuildNow.
func (st *State) bareTileBuild(ctx context.Context, person, tile string) (runner.BuildResult, error) {
	if !st.personTerminal(person, tile) {
		return runner.BuildResult{}, fmt.Errorf("this session's person may no longer open a terminal on %s: nothing was built", tile)
	}
	if c, ok := st.Reg.Component(tile); !ok || c.Sealed || c.IsTemplate() {
		return runner.BuildResult{}, fmt.Errorf("%s is not a tile that builds", tile)
	}
	if st.turnHold == nil {
		return runner.BuildResult{}, fmt.Errorf("this xbind builds nothing on demand")
	}
	return st.turnHold.BuildNow(ctx, tile)
}

// buildSessionTiles is tile_build of a session on several tiles that names
// none: every one with changes, and every one whose last build or start
// failed, as one build (turnhold.Tracker.BuildAll), each judged as its own
// build now is. Changes that are being built already, since the session let go
// of them at a question, are waited for and answered. What can't be built says
// why, also where nothing is known to have changed: a paused tile's saves reach
// nothing.
func (st *State) buildSessionTiles(ctx context.Context, s agenttools.Session) ([]tiletools.TileBuilt, error) {
	if st.turnHold == nil {
		return nil, errors.New("this xbind builds nothing on demand")
	}
	var gate liveGate
	if st.Deployments != nil {
		gate = st.Deployments
	}
	out := make([]tiletools.TileBuilt, len(s.Tiles))
	var may []string
	for i, tile := range s.Tiles {
		out[i].Tile = tile
		if err := st.mayBuildFor(s, tile, gate); err != nil {
			out[i].Refused = err.Error()
			continue
		}
		may = append(may, tile)
	}
	waits := st.turnHold.Waits(may)
	for _, tile := range may {
		if slices.Contains(waits, tile) {
			continue
		}
		// One that failed is tried again: what it needed may be there by now.
		// One that somebody else's save has built is built after that, as
		// tile_build on one tile does.
		if d := st.Run.DeploymentStatus(tile, liveReloadOf(gate, tile)); d.Error != "" || d.State == "building" || d.State == "starting" {
			waits = append(waits, tile)
		}
	}
	res, err := st.turnHold.BuildAll(ctx, waits)
	if err != nil {
		return nil, err
	}
	for i, tile := range s.Tiles {
		o := &out[i]
		b, built := res[tile]
		switch {
		case o.Refused != "":
			continue
		case !built:
			o.Unchanged = true
			continue
		case b.Err != nil:
			o.Refused = b.Err.Error()
			continue
		}
		o.BuildResult = b.BuildResult
		h := st.turnHold.StatusOf(tile)
		o.ChangedSince = h.Changed
		if h.Sessions > 1 {
			o.Sessions = h.Sessions
		}
	}
	return out, nil
}

// liveReloadOf is the deployment tile's saves reach.
func liveReloadOf(gate liveGate, tile string) string {
	dep, _ := gate.LiveReload(tile)
	return dep
}

// mayBuildFor judges a build now of tile for session s: with that tile's own
// token as POST /tile-build does, or for a code-only session by its person
// (bareTileBuild).
func (st *State) mayBuildFor(s agenttools.Session, tile string, gate liveGate) error {
	on, ok := s.On(tile)
	if !ok {
		return fmt.Errorf("%s is not one of this session's tiles", tile)
	}
	if !s.API {
		if !st.personTerminal(s.Person, tile) {
			return fmt.Errorf("this session's person may no longer open a terminal on %s", tile)
		}
		if c, ok := st.Reg.Component(tile); !ok || c.Sealed || c.IsTemplate() {
			return fmt.Errorf("%s is not a tile that builds", tile)
		}
	} else {
		p, ok := on.Who()
		if !ok {
			return fmt.Errorf("this session can no longer act on %s", tile)
		}
		if _, _, e := st.resolveBuild(p, tile, true); e != nil {
			return e
		}
	}
	c, ok := st.Reg.Component(tile)
	if !ok || gate == nil {
		return fmt.Errorf("no such tile: %s", tile)
	}
	_, err := buildTarget(gate, c)
	return err
}

// bareTileFacts is a code-only session's tile_status (it has no principal
// to ask the API as): where saves go and how the backend they reach fares,
// for its own tile, while its person may still open a terminal there.
func (st *State) bareTileFacts(person, tile string) (tiletools.Bare, error) {
	if !st.personTerminal(person, tile) {
		return tiletools.Bare{}, fmt.Errorf("this session's person may no longer open a terminal on %s: nothing to report", tile)
	}
	c, ok := st.Reg.Component(tile)
	if !ok {
		return tiletools.Bare{}, fmt.Errorf("%s is not a tile any more", tile)
	}
	b := tiletools.Bare{Backend: c.HasBackend(), Primary: util.MainDeployment, LiveReload: util.MainDeployment}
	dp := st.Deployments
	if dp != nil {
		b.Record, b.Primary = dp.HasRecord(tile), dp.Primary(tile)
		b.LiveReload, _ = dp.LiveReload(tile)
	}
	b.Deployment = b.LiveReload
	if b.Deployment == "" {
		b.Deployment = b.Primary
	}
	b.State = "static"
	if b.Backend && dp != nil {
		s := runnerStatus(dp)(c, b.Deployment)
		b.State, b.Gen, b.Error = s.State, s.Gen, s.Error
	} else if b.Backend {
		b.State = "idle"
	}
	if len(b.Error) > 2048 {
		b.Error = b.Error[:2048]
	}
	if st.turnHold != nil {
		h := st.turnHold.StatusOf(tile)
		b.Hold = &h
	}
	return b, nil
}

// personTerminal: person (a session's: an account id, or "owner") may open
// a terminal on tile now.
func (st *State) personTerminal(person, tile string) bool {
	if person == "owner" || st.Cfg.NoAuth {
		return true
	}
	if st.Users == nil {
		return false
	}
	acc, ok := st.Users.Access(person)
	return ok && acc != nil && acc.CanTerminalTile(tile)
}
