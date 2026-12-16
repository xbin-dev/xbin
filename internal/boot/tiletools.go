package boot

// tiletools.go — the door's tools for a tile's runtime and deployments
// (D343, internal/agenttools/tiletools): tile_status, tile_build,
// tile_logs, tile_deploy and tile_deployment. Each request they make is one
// of xbind's own API routes served in-process as the session's principal
// (server.ServeAPIAs), so a tool is judged as the same `bx` command from
// that session; boot only hands them the server and, for a session without
// the tile API (no token, so no principal), the two things it is given on
// its own tile: the facts its saves change, and a build now.

import (
	"context"
	"fmt"
	"net/http"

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
		Bare:      st.bareTileFacts,
		BareBuild: st.bareTileBuild,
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
