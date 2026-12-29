package boot

// turnhold.go — tiles held while a coding agent works (D344): the wiring of
// internal/turnhold into the daemon.
//
//   - the save router (liveroute.go routeBatch, from the watch loop) asks
//     the tracker before it drives a target: a held tile's batch is
//     remembered instead (heldBatch); the manifest handling, deps and
//     go.work the loop runs before routing run for it as for any batch;
//   - the terminal manager tells the tracker when an agent session starts
//     and stops working (term.Manager.TurnHold); a session on several tiles
//     holds and lets go of all of them at once (turnhold_several.go);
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
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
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
	t.Build = func(ctx context.Context, tile string, _ turnhold.Withheld) (runner.BuildResult, error) {
		return buildNowFor(ctx, reg, gate, hub, run, st.buildFailure, tile)
	}
	t.Follow(func() (<-chan events.Event, func()) {
		return hub.Subscribe(func(e events.Event) bool { return e.Type == "workspace-settings" })
	})
	st.turnHold = t
	srv.TileWorking = func(tile string) int { return t.StatusOf(tile).Sessions }
	st.wireSeveral(t, gate) // sessions on several tiles; and what the terminal manager tells (turnhold_several.go)
	srv.TileSaved, srv.TurnSettling = st.tileSaved, st.settling.of
	if st.Proxy != nil {
		st.Proxy.BuildFirst = buildFirstHook(t, gate)
	}
	srv.RegisterAPI("GET /tile-build", st.apiTileHold)
	srv.RegisterAPI("POST /tile-build", st.apiTileBuild)
}

// heldBatch is the router's held question for one batch (routeBatch): a
// target whose tile a working agent holds is remembered — its files are
// the batch's paths in that tile, resolved only then — and not driven.
// saved is each tile's own last change in the batch (tileSaved): what the
// tracker judges a save the release already read by (covered).
func heldBatch(t *turnhold.Tracker, reg *registry.Registry, paths []string, saved map[string]time.Time) func(liveTarget) bool {
	if t == nil {
		return nil
	}
	return func(lt liveTarget) bool {
		return t.Withhold(lt.c.Path, lt.restart, saved[lt.c.Path], func() []string { return tilePaths(reg, lt.c.Path, paths) })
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
// for, and its frames reloaded onto what it serves then (reloading). An
// error: nothing was built.
func buildNowFor(ctx context.Context, reg *registry.Registry, gate liveGate, hub *events.Hub, run buildsNow, failing func(tile, dep string) string, tile string) (runner.BuildResult, error) {
	c, ok := reg.Component(tile)
	if !ok || c.Sealed || gate == nil {
		return runner.BuildResult{}, &dpe{Status: http.StatusNotFound, Msg: "no such tile: " + tile}
	}
	lt, err := buildTarget(gate, c)
	if err != nil {
		return runner.BuildResult{}, err
	}
	built, cancel := lt.reloading(run, hub, failing)
	defer cancel()
	res := run.BuildNow(ctx, c, lt.dep)
	built(ctx, res)
	return res, nil
}

// buildsNow is what a build now asks of the runner.
type buildsNow interface {
	saysErrors
	BuildNow(ctx context.Context, c *registry.Component, dep string) runner.BuildResult
}

// saysErrors is a runner that says when it is about to say a failure.
type saysErrors interface {
	BeforeError(tile, dep string, do func()) (cancel func())
}

// reloading has the pages of t reload once, for a build that is asked for
// from here until cancel: built says how it went. They reload onto what it
// serves then, but where it fails right before that is said, which is the
// order after any save: a reload that came later would say that all is well.
// A failure that was said before this began, by a build that somebody asked
// for, is said again after the reload (failing: why the last one failed).
func (t liveTarget) reloading(run saysErrors, hub *events.Hub, failing func(tile, dep string) string) (built func(context.Context, runner.BuildResult), cancel func()) {
	var said atomic.Bool
	cancel = run.BeforeError(t.c.Path, t.dep, func() {
		said.Store(true)
		hub.Publish(t.event())
	})
	return func(ctx context.Context, res runner.BuildResult) {
		if !res.OK && said.Load() {
			return
		}
		hub.Publish(t.event())
		if res.OK || res.Stopped || ctx.Err() != nil || failing == nil {
			return
		}
		if why := failing(t.c.Path, t.dep); why != "" {
			hub.Publish(t.failure(why))
		}
	}, cancel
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
		if p.Via != "terminal" || gate == nil {
			return nil
		}
		if h := buildSeveralFirst(ctx, t, p, tile); h != nil {
			return h
		}
		if p.Component != tile || !t.Waiting(tile, p.TermRef) {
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
	if s.Tiles > 0 {
		out["tiles"] = s.Tiles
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
	// Failed is why that deployment's (the primary's, while paused) last build
	// or start failed, in one line, until one goes well: the version before it
	// may well be serving, so no listing says it.
	Failed string `json:"failed,omitempty"`
}

// writeBuildRefusal answers resolveBuild's refusal (a sealed component's
// names the sealed page).
func (st *State) writeBuildRefusal(w http.ResponseWriter, r *http.Request, err error) {
	var e *dpe
	if !errors.As(err, &e) {
		server.WriteError(w, http.StatusInternalServerError, err.Error(), buildDocs)
		return
	}
	tile := strings.Trim(r.URL.Query().Get("tile"), "/")
	if tile == "" {
		tile = auth.PrincipalOf(r).Component
	}
	if e.Status == http.StatusBadRequest && util.SealedPath(tile) {
		server.WriteError(w, e.Status, e.Msg, server.SealedDocs)
		return
	}
	writeDeployError(w, e)
}

// resolveBuild resolves the tile a build now or a hold read names (default:
// p's own tile) and judges p (MayBuildNow): the tile's component and the
// deployment live reload follows ("" while paused), or the refusal (400 a
// sealed component or tile+name, 404 unknown, 403 who may).
func (st *State) resolveBuild(p auth.Principal, tile string, change bool) (*registry.Component, string, *dpe) {
	tile = strings.Trim(tile, "/")
	if tile == "" {
		tile = p.Component
	}
	if tile == "" {
		return nil, "", &dpe{Status: http.StatusBadRequest, Msg: "name the tile: ?tile=<path> (a tile's own terminal and agent sessions may leave it out)"}
	}
	if util.QueryTileQualified(tile, func(c string) bool { _, ok := st.Reg.Component(c); return ok }) {
		return nil, "", &dpe{Status: http.StatusBadRequest, Msg: util.QueryRefMsg}
	}
	if util.SealedPath(tile) {
		return nil, "", &dpe{Status: http.StatusBadRequest, Kind: deployments.KindPolicy, Msg: util.SealedRefusal(tile, "it always runs the xbin release's code: nothing of it builds")}
	}
	c, ok := st.Reg.Component(tile)
	if !ok || c.IsTemplate() {
		return nil, "", &dpe{Status: http.StatusNotFound, Msg: "no such tile: " + tile}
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
		var e *dpe
		if errors.As(err, &e) {
			return nil, "", e
		}
		return nil, "", &dpe{Status: http.StatusForbidden, Kind: deployments.KindAuthority, Msg: err.Error()}
	}
	if !attached {
		dep = ""
	}
	return c, dep, nil
}

// tileBuildAs is build now as p asks it — what POST /tile-build does, for
// a caller that is no HTTP request (the door's tile_build, D343): judged
// as reload now is (MayBuildNow), then the tracker's BuildNow. A refusal,
// a paused live reload or a branch-assigned target is a *deployments.Error
// (its Status the route's); a build that ran answers its result, ok or not.
func (st *State) tileBuildAs(ctx context.Context, p auth.Principal, tile string) (runner.BuildResult, error) {
	c, _, e := st.resolveBuild(p, tile, true)
	if e != nil {
		return runner.BuildResult{}, e
	}
	return st.turnHold.BuildNow(ctx, c.Path)
}

// tileHoldAs is the tile's hold as p may read it — GET /tile-build's
// answer, for the door's tile_status (D343): held, the changed files, the
// sessions working, the deployment saves drive.
func (st *State) tileHoldAs(p auth.Principal, tile string) (tileHold, error) {
	c, dep, e := st.resolveBuild(p, tile, false)
	if e != nil {
		return tileHold{}, e
	}
	h := tileHold{Tile: c.Path, Status: st.turnHold.StatusOf(c.Path), LiveReload: dep}
	if st.Run != nil && c.HasBackend() {
		if dep == "" && st.Deployments != nil {
			dep = st.Deployments.Primary(c.Path)
		}
		h.Failed = headline(st.Run.DeploymentStatus(c.Path, cmp.Or(dep, util.MainDeployment)).Error)
	}
	return h, nil
}

// buildFailure is why the last build or start of tile's deployment dep failed;
// "" when it didn't.
func (st *State) buildFailure(tile, dep string) string {
	return st.Run.DeploymentStatus(tile, dep).Error
}

// headline is the first line of an error that says something, 200
// characters of it at most. A failed build begins with headings: its own
// "build failed:", the go tool's "# <package>", what that downloaded. (The
// web's build-why.js.)
func headline(s string) string {
	line := ""
	for l := range strings.SplitSeq(s, "\n") {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		heading := l == "build failed:" || strings.HasPrefix(l, "# ") || strings.HasPrefix(l, "go: downloading ")
		if line == "" || !heading { // (nothing but headings: the first)
			line = l
		}
		if !heading {
			break
		}
	}
	if r := []rune(line); len(r) > 200 {
		return string(r[:200])
	}
	return line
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
	h, err := st.tileHoldAs(auth.PrincipalOf(r), r.URL.Query().Get("tile"))
	if err != nil {
		st.writeBuildRefusal(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, h)
}

// POST /tile-build?tile=: build and reload the tile now, wait, answer the
// result (200 whether the build succeeded or not: ok says it).
func (st *State) apiTileBuild(w http.ResponseWriter, r *http.Request) {
	res, err := st.tileBuildAs(r.Context(), auth.PrincipalOf(r), r.URL.Query().Get("tile"))
	switch {
	case err == nil:
		server.WriteJSON(w, http.StatusOK, res)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		server.WriteError(w, http.StatusGatewayTimeout, "stopped waiting for the build: it goes on", buildDocs)
	default:
		st.writeBuildRefusal(w, r, err)
	}
}
