package tiletools

// build.go — tile_build and the hold (D344): build and reload the tile now,
// as `bx build` and POST /api/xbin/tile-build do (the deployment live
// reload follows; refused while live reload is paused or for a target
// assigned a branch), and the hold's words for tile_status, from GET
// /api/xbin/tile-build. A build runs in the tracker, shared by everyone
// who asks while it runs; the call waits within its wait, and the same call
// again joins it (flight.go) — never a second build for the same saves.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/internal/turnhold"
)

const buildSchema = `{"type":"object","properties":{` + waitSchema + `},"additionalProperties":false}`

func (t *tools) buildTool() agenttools.Tool {
	return agenttools.Tool{
		Name:  "tile_build",
		Title: "Build and reload now",
		Description: "Build and reload this tile now — the deployment saves reach — and answer how it went: ok with the new generation, or the " +
			"phase that failed (build or start) with the compiler's output or the start error and the first log lines. Use it when you need " +
			"to run or test what you wrote before your turn ends. A build still running when it answers says so: call it again to join it.",
		Schema: json.RawMessage(buildSchema),
		Rules: "While you work, saves don't rebuild or reload the tile: they build once when your turn ends. Call tile_build when you need " +
			"to run or test what you wrote (your own requests to this tile's API build first by themselves).",
		Several: &agenttools.Words{Description: severalBuildDescription, Schema: withTile(buildSchema, tileOrAll), Rules: severalBuildRules},
		Offered: func(s agenttools.Session) bool { return s.Tile != "" && (s.API || t.d.BareBuild != nil) },
		Handle:  t.several("tile_build", t.build, t.buildSeveral),
	}
}

// buildFacts is tile_build's structured content: the build's result.
type buildFacts struct {
	runner.BuildResult
	Refused bool `json:"refused,omitempty"`
	// ChangedSince is how many files were saved since this build began
	// and wait for the next one.
	ChangedSince int `json:"changedSince,omitempty"`
}

func (t *tools) build(ctx context.Context, s agenttools.Session, args json.RawMessage) (agenttools.Result, error) {
	var a struct {
		WaitSeconds *int `json:"wait_seconds"`
	}
	if err := agenttools.DecodeArgs(args, &a); err != nil {
		return agenttools.Result{}, err
	}
	budget, err := waitArg(a.WaitSeconds)
	if err != nil {
		return agenttools.Errorf("bad arguments for tile_build: %v", err), nil
	}
	var p auth.Principal
	if s.API {
		pp, refused := who(s)
		if refused != nil {
			return *refused, nil
		}
		p = pp
	}
	return t.fly(ctx, p, "build|"+flightOf(s), "a build of "+s.Tile, "{}", "tile_build"+tileArg(s, " "), "is still building", budget, func(ctx context.Context) prep {
		return t.told(s, func() (agenttools.Result, []runner.BuildResult) { return t.buildRun(ctx, p, s) })
	}), nil
}

// told runs a build of a session on several tiles, and has xbind hear that it
// runs, how it went, and when the session has that as an answer
// (Deps.Builds): a build outlasts its call, and the turn too.
func (t *tools) told(s agenttools.Session, build func() (agenttools.Result, []runner.BuildResult)) prep {
	if !s.Several() || t.d.Builds == nil {
		r, _ := build()
		return done(r)
	}
	ended, told := t.d.Builds(s.ID)
	r, built := build()
	pr := done(r)
	pr.ended = func(forget func()) { ended(forget, built...) }
	pr.given = func() { told(built...) }
	return pr
}

// buildRun asks for the build and words its result; built: what was built.
func (t *tools) buildRun(ctx context.Context, p auth.Principal, s agenttools.Session) (r agenttools.Result, built []runner.BuildResult) {
	var res runner.BuildResult
	if !s.API {
		// a code-only session: boot builds its own tile for it (BareBuild)
		r, err := t.d.BareBuild(ctx, s.Person, s.Tile)
		if err != nil {
			return failed(buildRefusal(&apiError{Status: http.StatusConflict, Msg: err.Error()}), buildFacts{Refused: true}), nil
		}
		res = r
	} else {
		r := t.call(ctx, p, http.MethodPost, "/api/xbin/tile-build?"+url.Values{"tile": {s.Tile}}.Encode(), nil, maxBody)
		switch {
		case r.status == http.StatusGatewayTimeout:
			return agenttools.Errorf("stopped waiting for the build of %s; it goes on: tile_status shows how it stands", s.Tile), nil
		case !r.ok():
			return failed(buildRefusal(r.err()), buildFacts{Refused: true}), nil
		}
		if err := json.Unmarshal(r.body, &res); err != nil {
			return agenttools.Errorf("xbind's build answer did not parse: %v", err), nil
		}
	}
	f := buildFacts{BuildResult: res}
	if h, ok := t.hold(ctx, p, s); ok && h.Changed > 0 {
		f.ChangedSince = h.Changed
	}
	return buildAnswer(f), []runner.BuildResult{res}
}

// buildAnswer words a build's result: on a failure the phase and the
// error first, then the log lines.
func buildAnswer(f buildFacts) agenttools.Result {
	res := f.BuildResult
	where := res.Tile
	if res.Deployment != "" {
		where += "+" + res.Deployment
	}
	took := words(time.Duration(res.DurationMs) * time.Millisecond)
	var b strings.Builder
	switch {
	case res.OK && !res.Backend:
		fmt.Fprintf(&b, "%s has no backend: nothing to build, and its pages reloaded.", where)
	case res.OK:
		fmt.Fprintf(&b, "Built and reloaded %s: generation %d serves now (%s).", where, res.Gen, took)
		if len(res.Log) > 0 {
			fmt.Fprintf(&b, "\nIts first log lines:\n%s", strings.Join(res.Log, "\n"))
		}
	default:
		phase := firstNonEmpty(res.Phase, runner.PhaseStart)
		if phase == runner.PhaseBuild {
			fmt.Fprintf(&b, "The build of %s failed (phase build)", where)
		} else {
			fmt.Fprintf(&b, "The new backend of %s did not start (phase start)", where)
		}
		if res.Gen > 0 {
			fmt.Fprintf(&b, ": generation %d keeps serving.", res.Gen)
		} else {
			b.WriteString(": no generation serves.")
		}
		if e := strings.TrimSpace(res.Error); e != "" {
			fmt.Fprintf(&b, "\n%s", clip(e, 6000))
		}
		if len(res.Log) > 0 {
			fmt.Fprintf(&b, "\nIts log:\n%s", strings.Join(res.Log, "\n"))
		}
		b.WriteString("\nFix it and call tile_build again; more of the log: tile_logs.")
	}
	if f.ChangedSince > 0 {
		fmt.Fprintf(&b, "\n%d file(s) were saved since this build began: tile_build again builds them.", f.ChangedSince)
	}
	if !res.OK {
		return failed(b.String(), f)
	}
	return result(b.String(), f)
}

// buildRefusal words a refused build: the route's sentence, and what to do
// instead.
func buildRefusal(e *apiError) string {
	msg := e.Msg
	switch {
	case strings.Contains(msg, " is paused"):
		return msg + "\nInstead: tile_deploy deploys the work tree onto a deployment (person_asked onto the primary), or ask the person to resume live reload. tile_status says what each deployment runs."
	case strings.Contains(msg, "assigned a branch"):
		return msg + "\nInstead: check out that branch (saves then build it), or tile_deploy the work tree onto it with other_branch=true when the person asked."
	}
	return refusalText(e)
}

// hold is the tile's hold as the session may read it (GET /tile-build);
// a code-only session's comes with its bare facts.
func (t *tools) hold(ctx context.Context, p auth.Principal, s agenttools.Session) (turnhold.Status, bool) {
	if !s.API {
		if t.d.Bare == nil {
			return turnhold.Status{}, false
		}
		b, err := t.d.Bare(s.Person, s.Tile)
		if err != nil || b.Hold == nil {
			return turnhold.Status{}, false
		}
		return *b.Hold, true
	}
	r := t.get(ctx, p, "/api/xbin/tile-build", url.Values{"tile": {s.Tile}}, maxBody)
	if !r.ok() {
		return turnhold.Status{}, false
	}
	var h turnhold.Status
	if json.Unmarshal(r.body, &h) != nil {
		return turnhold.Status{}, false
	}
	return h, true
}

// holdLine says what the hold means for the agent ("" when the tile isn't
// held and no build now runs).
func holdLine(h turnhold.Status) string {
	var s string
	switch {
	case h.Held && h.Changed > 0:
		s = fmt.Sprintf("Saves are held while you work: nothing rebuilt yet, %d file(s) changed", h.Changed)
		if len(h.Paths) > 0 {
			shown := h.Paths
			if len(shown) > 8 {
				shown = shown[:8]
			}
			s += " (" + strings.Join(shown, ", ")
			if len(h.Paths) > len(shown) {
				s += ", …"
			}
			s += ")"
		}
		s += ". tile_build builds them now; otherwise they build when your turn ends."
	case h.Held:
		s = "Saves are held while you work (none since the hold began): they build when your turn ends, or now with tile_build."
	}
	if h.Held && h.Sessions > 1 {
		s += fmt.Sprintf(" %d agent sessions work on this tile: it builds when the last of them stops.", h.Sessions)
	}
	if h.Building {
		s = strings.TrimSpace(s + " A build is running now.")
	}
	return s
}
