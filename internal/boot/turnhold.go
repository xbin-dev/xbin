package boot

// turnhold.go — tiles held while a coding agent works (D344): the wiring of
// internal/turnhold into the daemon.
//
//   - the save router (liveroute.go routeBatch, from the watch loop) asks
//     the tracker before it drives a target: a held tile's batch is
//     remembered instead (heldBatch); the manifest handling, deps and
//     go.work the loop runs before routing run for it as for any batch;
//   - the terminal manager tells the tracker when an agent session starts
//     and stops working (term.Manager.TurnHold);
//   - when the last working session lets go, routeBatch drives the saves
//     once, for the target live reload names then (releaseHeld) — a paused
//     tile's notice, a guarded target's branch check, as any batch;
//   - build now (buildNowFor) builds and reloads a tile at once and answers
//     runner.BuildResult: POST /api/xbin/tile-build, `bx build`, the tile
//     window's Reload now, and BuildFirst — the proxy's hook, which builds
//     first when a holding session's own token calls its own tile while its
//     saves wait (buildFirstHook);
//   - GET /api/xbin/tile-build reads a tile's hold, /tile-status carries it
//     (holdBrief), and the hold event says each change;
//   - the workspace setting agentTurnHold (on by default) turns it off:
//     the tracker reads it, and a workspace-settings event rechecks.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/turnhold"
	"github.com/xbin-dev/xbin/internal/util"
)

// The response headers of a request a build went first for (BuildFirst).
const (
	headerBuild      = "X-XBin-Build"       // "ok; gen=<n>; ms=<n>" | "failed; phase=build|start; gen=<n>; ms=<n>"
	headerBuildError = "X-XBin-Build-Error" // a failed build's first words, one line
)

// buildDocs is the page that tells a builder what a hold is.
const buildDocs = "/docs/protocol/runtime.md#build-now-and-the-turn-hold"

// setupTurnHold makes the tracker and wires it in (stepServer).
func (st *State) setupTurnHold(srv *server.Server) {
	reg, run, hub := st.Reg, st.Run, st.Hub
	var gate liveGate // the deployments plane; none: every tile drives main
	if st.Deployments != nil {
		gate = st.Deployments
	}
	t := &turnhold.Tracker{Publish: hub.Publish}
	if st.settings != nil {
		t.Enabled = st.settings.AgentTurnHold
	}
	t.Release = func(tile string, w turnhold.Withheld) { releaseHeld(reg, gate, hub, run.ChangedSaved, tile, w) }
	t.Build = func(ctx context.Context, tile string, w turnhold.Withheld) (runner.BuildResult, error) {
		return buildNowFor(ctx, reg, gate, hub, run, tile, w)
	}
	t.Follow(func() (<-chan events.Event, func()) {
		return hub.Subscribe(func(e events.Event) bool { return e.Type == "workspace-settings" })
	})
	st.turnHold = t
	if st.Term != nil {
		st.Term.TurnHold = t.Hold
	}
	if st.Proxy != nil {
		st.Proxy.BuildFirst = buildFirstHook(t, gate)
	}
	srv.RegisterAPI("GET /tile-build", st.apiTileHold)
	srv.RegisterAPI("POST /tile-build", st.apiTileBuild)
}

// heldBatch is the router's held question for one batch (routeBatch): a
// target whose tile a working agent holds is remembered — its files are
// the batch's paths in that tile, resolved only then — and not driven.
func heldBatch(t *turnhold.Tracker, reg *registry.Registry, paths []string, saved time.Time) func(liveTarget) bool {
	if t == nil {
		return nil
	}
	return func(lt liveTarget) bool {
		return t.Withhold(lt.c.Path, lt.restart, saved, func() []string { return tilePaths(reg, lt.c.Path, paths) })
	}
}

// tilePaths is the paths of a batch inside tile (its nested components'
// excluded), tile-relative.
func tilePaths(reg *registry.Registry, tile string, paths []string) []string {
	var out []string
	for _, p := range paths {
		if c, rest, ok := reg.Resolve(p); ok && c.Path == tile {
			if rest == "" {
				rest = "."
			}
			out = append(out, rest)
		}
	}
	return out
}

// releaseHeld drives what a tile's withheld saves would have driven, once,
// through the router — for the target live reload names now; changed is
// run.ChangedSaved.
func releaseHeld(reg *registry.Registry, gate liveGate, hub *events.Hub, changed func(*registry.Component, string, time.Time), tile string, w turnhold.Withheld) {
	c, ok := reg.Component(tile)
	if !ok || c.Sealed || gate == nil {
		return
	}
	slog.Debug("held saves released", "component", tile, "changed", w.Changed)
	routeBatch(map[string]*registry.Component{tile: c}, map[string]bool{tile: w.Restart}, gate, hub,
		func(c *registry.Component, dep string) { changed(c, dep, w.Saved) }, nil)
}

// buildNowFor builds and reloads tile now: the deployment live reload
// follows (refused while it is paused, and for a target with an assigned
// branch, whose builds wait for the branch check: D131), its build waited
// for, then the reload its frames get after a save. An error: nothing was
// built.
func buildNowFor(ctx context.Context, reg *registry.Registry, gate liveGate, hub *events.Hub, run *runner.Runner, tile string, _ turnhold.Withheld) (runner.BuildResult, error) {
	c, ok := reg.Component(tile)
	if !ok || c.Sealed || gate == nil {
		return runner.BuildResult{}, &dpe{Status: http.StatusNotFound, Msg: "no such tile: " + tile}
	}
	lt, err := buildTarget(gate, c)
	if err != nil {
		return runner.BuildResult{}, err
	}
	res := run.BuildNow(ctx, c, lt.dep)
	hub.Publish(lt.event()) // its frames reload onto what it serves now
	return res, nil
}

// buildTarget is what a build now of c drives: live reload's target, as a
// save's would be.
func buildTarget(gate liveGate, c *registry.Component) (liveTarget, error) {
	dep, attached := gate.LiveReload(c.Path)
	if !attached {
		return liveTarget{}, &dpe{Status: http.StatusConflict, Kind: deployments.KindState,
			Msg: "live reload of " + c.Path + " is paused: saves reach nothing until it resumes — bx live-reload now ships the work tree to it once"}
	}
	if _, guarded := gate.Branches(c.Path, dep); guarded {
		return liveTarget{}, &dpe{Status: http.StatusConflict, Kind: deployments.KindState,
			Msg: "live reload of " + c.Path + " goes to " + dep + ", which is assigned a branch: its builds wait for the work tree to be on it — save, or bx live-reload now"}
	}
	return liveTarget{c: c, dep: dep, primary: dep == gate.Primary(c.Path), restart: true}, nil
}

// buildFirstHook is the proxy's BuildFirst: a coding agent's session that
// holds its own tile while its saves wait gets them built before its
// request reaches the deployment they drive; the headers say how it went
// (a failed build serves the generation before it, as today).
func buildFirstHook(t *turnhold.Tracker, gate liveGate) func(ctx context.Context, p auth.Principal, tile, dep string) http.Header {
	return func(ctx context.Context, p auth.Principal, tile, dep string) http.Header {
		if p.Via != "terminal" || p.Component != tile || !t.Waiting(tile, p.TermRef) || gate == nil {
			return nil
		}
		if lr, ok := gate.LiveReload(tile); !ok || lr != dep {
			return nil // its saves drive another deployment than this call reaches
		}
		if _, guarded := gate.Branches(tile, dep); guarded {
			return nil
		}
		res, ran, err := t.BuildFirst(ctx, tile, p.TermRef)
		if !ran || err != nil {
			return nil
		}
		return buildHeaders(res)
	}
}

// buildHeaders is a build's result as response headers.
func buildHeaders(res runner.BuildResult) http.Header {
	h := http.Header{}
	if res.OK {
		h.Set(headerBuild, fmt.Sprintf("ok; gen=%d; ms=%d", res.Gen, res.DurationMs))
		return h
	}
	h.Set(headerBuild, fmt.Sprintf("failed; phase=%s; gen=%d; ms=%d", res.Phase, res.Gen, res.DurationMs))
	h.Set(headerBuildError, oneLine(res.Error, 300))
	return h
}

// oneLine is s as one header-safe line of at most limit bytes: whitespace
// runs become one space, anything else unprintable or beyond ASCII a '?'.
func oneLine(s string, limit int) string {
	var b strings.Builder
	space := false
	for _, r := range strings.TrimSpace(s) {
		switch {
		case unicode.IsSpace(r):
			space = true
			continue
		case r < 0x20 || r > 0x7e:
			r = '?'
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		if b.Len() >= limit {
			break
		}
		b.WriteRune(r)
	}
	out := b.String()
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// holdBrief is /tile-status's hold: present while the tile is held, saves
// wait or a build now runs — {held, changed, sessions, building?}.
func (st *State) holdBrief(tile string) any {
	s := st.turnHold.StatusOf(tile)
	if !s.Held && s.Changed == 0 && !s.Building {
		return nil
	}
	out := map[string]any{"held": s.Held, "changed": s.Changed, "sessions": s.Sessions}
	if s.Building {
		out["building"] = true
	}
	return out
}

// tileHold is GET /tile-build's answer.
type tileHold struct {
	Tile string `json:"tile"`
	turnhold.Status
	// LiveReload is the deployment saves drive, "" while live reload is
	// paused (a build now is refused then).
	LiveReload string `json:"liveReload"`
}

// buildRequest resolves a /tile-build request's tile (?tile=, default the
// caller's own) and judges it (MayBuildNow): the tile, its component, the
// deployment live reload follows ("" while paused), or the refusal written.
func (st *State) buildRequest(w http.ResponseWriter, r *http.Request, change bool) (*registry.Component, string, bool) {
	p := auth.PrincipalOf(r)
	tile := strings.Trim(r.URL.Query().Get("tile"), "/")
	if tile == "" {
		tile = p.Component
	}
	if tile == "" {
		server.WriteError(w, http.StatusBadRequest, "name the tile: ?tile=<path> (a tile's own terminal and agent sessions may leave it out)", buildDocs)
		return nil, "", false
	}
	if util.QueryTileQualified(tile, func(c string) bool { _, ok := st.Reg.Component(c); return ok }) {
		writeDeployError(w, &dpe{Status: http.StatusBadRequest, Msg: util.QueryRefMsg})
		return nil, "", false
	}
	if util.SealedPath(tile) {
		server.WriteError(w, http.StatusBadRequest, util.SealedRefusal(tile, "it always runs the xbin release's code: nothing of it builds"), server.SealedDocs)
		return nil, "", false
	}
	c, ok := st.Reg.Component(tile)
	if !ok || c.IsTemplate() {
		server.WriteError(w, http.StatusNotFound, "no such tile: "+tile, buildDocs)
		return nil, "", false
	}
	dep, attached := util.MainDeployment, true
	if st.Deployments != nil {
		dep, attached = st.Deployments.LiveReload(tile)
	}
	judged := dep
	if !attached || judged == "" {
		judged = util.MainDeployment
		if st.Deployments != nil {
			judged = st.Deployments.Primary(tile)
		}
	}
	if err := st.mayBuildNow(p, tile, judged, change); err != nil {
		writeDeployErr(w, err)
		return nil, "", false
	}
	if !attached {
		dep = ""
	}
	return c, dep, true
}

// mayBuildNow is the plane's MayBuildNow; without a plane, terminal level
// on the tile, or the tile's own terminal or agent session.
func (st *State) mayBuildNow(p auth.Principal, tile, dep string, change bool) error {
	if st.Deployments != nil {
		return st.Deployments.MayBuildNow(p, tile, dep, change)
	}
	if change && p.ReadOnly() || !p.CanTerminalTileVia(tile) {
		return &dpe{Status: http.StatusForbidden, Kind: deployments.KindAuthority, Msg: "building " + tile + " now needs terminal-level access on it"}
	}
	return nil
}

// GET /tile-build?tile=: the tile's hold — for the tile window's chip and
// tools; who may build it now may read it.
func (st *State) apiTileHold(w http.ResponseWriter, r *http.Request) {
	c, dep, ok := st.buildRequest(w, r, false)
	if !ok {
		return
	}
	server.WriteJSON(w, http.StatusOK, tileHold{Tile: c.Path, Status: st.turnHold.StatusOf(c.Path), LiveReload: dep})
}

// POST /tile-build?tile=: build and reload the tile now, wait, answer the
// result (200 whether the build succeeded or not: ok says it).
func (st *State) apiTileBuild(w http.ResponseWriter, r *http.Request) {
	c, _, ok := st.buildRequest(w, r, true)
	if !ok {
		return
	}
	res, err := st.turnHold.BuildNow(r.Context(), c.Path)
	if err != nil {
		var e *dpe
		switch {
		case errors.As(err, &e):
			writeDeployError(w, e)
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			server.WriteError(w, http.StatusGatewayTimeout, "stopped waiting for the build of "+c.Path+": it goes on", buildDocs)
		default:
			server.WriteError(w, http.StatusInternalServerError, err.Error(), buildDocs)
		}
		return
	}
	server.WriteJSON(w, http.StatusOK, res)
}
