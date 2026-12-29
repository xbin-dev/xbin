package tiletools

// several.go — the tools of a session that has several tiles. Each takes
// `tile`, which only such a session is offered, and is then the tool of a
// session on that tile alone (agenttools.Session.On): the same requests,
// made with that tile's own token. Without `tile` a tool is the first
// tile's, but for tile_status, which has a line for each, and tile_build,
// which builds every tile with changes as one change.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/internal/turnhold"
)

// What `tile` is for each tool.
const (
	tileOrFirst = "Which of this session's tiles this is about, by its path (apps/orders). Default: the one the session starts in."
	tileOrLines = "One of this session's tiles, by its path (apps/orders), in full. Default: a line for each of them."
	tileOrAll   = "One of this session's tiles, by its path (apps/orders), to build alone. Default: every one that has changes or failed last time, together."
)

const (
	severalStatusDescription = "The state of this session's tiles. Without tile a line for each: its backend (running, building, failed with the error), " +
		"how many files wait to be built, and where saves go when that isn't what people use. With tile that one in full: also each deployment's code, " +
		"state and URL, and which deployment this session's calls reach. Call it before testing or debugging, and when a change seems not to have taken " +
		"effect. For a backend's output use tile_logs."
	severalStatusRules = "Where saves go: on a tile without deployments, saves reach what people use. tile_status has a line for each of the session's " +
		"tiles, and with tile the whole of one; check it before deciding a fix didn't work. A backend's output is tile_logs with tile."
	severalBuildDescription = "Build and reload now every tile of this session that has changes or failed last time, together, and answer how each went: ok with the new " +
		"generation, or the phase that failed (build or start) with the compiler's output or the start error and the first log lines. They take over " +
		"at once when all are up, so none of the new versions meets an old one; one that fails keeps its version from before. What it builds is live for " +
		"everybody: write every tile's part first. Use it when you need to run or test what you wrote before your turn ends. A build still running when it answers says so: call it again to join it."
	severalBuildRules = "While you work, saves in this session's tiles don't rebuild or reload them: they go live together when your turn ends. Call " +
		"tile_build when you need to run or test what you wrote (your own requests to any of these tiles' APIs build what you changed first by themselves)."
)

// withTile is a tool's schema with `tile`, meaning what.
func withTile(schema, what string) json.RawMessage {
	b, _ := json.Marshal(what)
	return json.RawMessage(strings.Replace(schema, `"properties":{`, `"properties":{"tile":{"type":"string","description":`+string(b)+`},`, 1))
}

type handler = func(ctx context.Context, s agenttools.Session, args json.RawMessage) (agenttools.Result, error)

// several is one, the tool name's handler, for a session on several tiles
// too: `tile` picks the one it is about. all answers a call that names none;
// nil: the session's first tile does. A session on one tile has no `tile`,
// and one refuses it.
func (t *tools) several(name string, one, all handler) handler {
	return func(ctx context.Context, s agenttools.Session, args json.RawMessage) (agenttools.Result, error) {
		if !s.Several() {
			return one(ctx, s, args)
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(args, &m); err != nil {
			return one(ctx, s, args) // it says what is wrong with them
		}
		tile := ""
		if raw, ok := m["tile"]; ok {
			if err := json.Unmarshal(raw, &tile); err != nil {
				return agenttools.Errorf("bad arguments for %s: tile is the path of one of this session's tiles", name), nil
			}
			delete(m, "tile")
		}
		tile = strings.Trim(strings.TrimSpace(tile), "/")
		if tile == "" && all != nil {
			return all(ctx, s, mustJSON(m))
		}
		on, ok := s.On(cmp.Or(tile, s.Tile))
		if !ok {
			return agenttools.Errorf("%s isn't one of this session's tiles, which are: %s. Nothing was done.", clip(tile, 200), strings.Join(s.Tiles, ", ")), nil
		}
		r, err := one(ctx, on, mustJSON(m))
		if err == nil && on.Tile != s.Tile {
			r = addLine(r, fmt.Sprintf("(This is about %s: the calls named here take tile=%s too.)", on.Tile, on.Tile))
		}
		return r, err
	}
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// addLine is r with line at the end of its text, in its structured content's
// `text` as well (result).
func addLine(r agenttools.Result, line string) agenttools.Result {
	r.Text = strings.TrimRight(r.Text, "\n") + "\n" + line
	raw, ok := r.Structured.(json.RawMessage)
	if !ok {
		return r
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	open, _ := dec.Token()
	key, _ := dec.Token()
	var text string
	if open != json.Delim('{') || key != "text" || dec.Decode(&text) != nil {
		return r
	}
	b, _ := json.Marshal(text + "\n" + line)
	r.Structured = json.RawMessage(`{"text":` + string(b) + string(raw[dec.InputOffset():]))
	return r
}

// flightOf names s in a flight's key: its id, and which tile where it has
// several, so that one tile's build isn't joined by another's.
func flightOf(s agenttools.Session) string {
	if s.Several() {
		return s.ID + "|" + s.Tile
	}
	return s.ID
}

// tileArg is `tile` as a model writes it in the call that joins an
// operation: after lead, or, without one, before the other arguments.
func tileArg(s agenttools.Session, lead string) string {
	switch {
	case !s.Several():
		return ""
	case lead == "":
		return "tile=" + s.Tile + " "
	}
	return lead + "tile=" + s.Tile
}

// ofTile is " of apps/orders" where the session has several.
func ofTile(s agenttools.Session) string {
	if s.Several() {
		return " of " + s.Tile
	}
	return ""
}

// ---- tile_status: a line for each ----

// lineFacts is one tile's line as structured content.
type lineFacts struct {
	Tile     string `json:"tile"`
	State    string `json:"state"`
	Gen      int    `json:"gen,omitempty"`
	Error    string `json:"error,omitempty"`
	Changed  int    `json:"changed,omitempty"`  // files saved and not built yet
	Building bool   `json:"building,omitempty"` // a build now runs
	Sessions int    `json:"sessions,omitempty"` // agent sessions working on it, when more than one does
	Reach    string `json:"savesReach,omitempty"`
	Paused   bool   `json:"paused,omitempty"`
	Why      string `json:"why,omitempty"` // why nothing is known of it
}

func (t *tools) statusSeveral(ctx context.Context, s agenttools.Session, args json.RawMessage) (agenttools.Result, error) {
	var a struct {
		Deployment string `json:"deployment"`
	}
	if err := agenttools.DecodeArgs(args, &a); err != nil {
		return agenttools.Result{}, err
	}
	if a.Deployment != "" {
		return agenttools.Errorf("bad arguments for tile_status: deployment is one of a tile's: give tile too"), nil
	}
	lines := make([]lineFacts, len(s.Tiles))
	var wg sync.WaitGroup
	for i, tile := range s.Tiles {
		wg.Add(1)
		go func() {
			defer wg.Done()
			on, _ := s.On(tile)
			lines[i] = t.lineOf(ctx, on)
		}()
	}
	wg.Wait()
	rows := [][]string{}
	var notes []string
	waits := 0
	for _, l := range lines {
		state := l.State
		if l.Gen > 0 {
			state += fmt.Sprintf(" g%d", l.Gen)
		}
		var say []string
		if l.Why != "" {
			state, say = "unknown", append(say, l.Why)
		}
		if l.Changed > 0 {
			waits++
			say = append(say, fmt.Sprintf("%d file(s) wait", l.Changed))
		}
		if l.Building {
			say = append(say, "a build runs")
		}
		switch {
		case l.Paused:
			say = append(say, "live reload is paused: saves reach nothing")
		case l.Reach != "" && l.Reach != "main":
			say = append(say, "saves reach "+l.Reach)
		}
		if l.Sessions > 1 {
			say = append(say, fmt.Sprintf("%d agent sessions work on it", l.Sessions))
		}
		rows = append(rows, []string{l.Tile, state, strings.Join(say, "; ")})
		if l.Error != "" {
			notes = append(notes, fmt.Sprintf("  %s: %s", l.Tile, clip(oneLine(l.Error), 300)))
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "This session's %d tiles:\n%s", len(lines), table(rows))
	if len(notes) > 0 {
		b.WriteString("What failed:\n" + strings.Join(notes, "\n") + "\n")
	}
	if waits > 0 {
		b.WriteString("What waits goes live together when your turn ends, or now with tile_build.\n")
	}
	b.WriteString("tile_status with tile says all of one.")
	return result(b.String(), map[string]any{"tiles": lines}), nil
}

// lineOf is the line of s's tile.
func (t *tools) lineOf(ctx context.Context, s agenttools.Session) lineFacts {
	l := lineFacts{Tile: s.Tile}
	var hold turnhold.Status
	if !s.API {
		if t.d.Bare == nil {
			l.Why = "this session has no tile API"
			return l
		}
		b, err := t.d.Bare(s.Person, s.Tile)
		if err != nil {
			l.Why = oneLine(err.Error())
			return l
		}
		l.State, l.Gen, l.Error = b.State, b.Gen, b.Error
		l.Paused = b.LiveReload == ""
		if b.LiveReload != b.Primary {
			l.Reach = b.LiveReload
		}
		if b.Hold != nil {
			hold = *b.Hold
		}
	} else {
		p, refused := who(s)
		if refused != nil {
			l.Why = oneLine(refused.Text)
			return l
		}
		st, err := t.state(ctx, p, s.Tile)
		if err != nil {
			l.Why = oneLine(asAPI(err).Msg)
			return l
		}
		r := t.get(ctx, p, "/api/xbin/tile-status", url.Values{"component": {s.Tile}}, maxBody)
		var ts tileStatus
		if r.ok() {
			_ = json.Unmarshal(r.body, &ts)
		}
		switch be := ts.Backend; {
		case be != nil:
			l.State, l.Gen, l.Error = be.State, be.Gen, be.Error
		case st.row(st.primary()) != nil && st.row(st.primary()).API == "":
			l.State = "static"
		default:
			l.State = "idle"
		}
		l.Paused = st.Record && st.LiveReload == ""
		if st.Record && st.LiveReload != st.primary() {
			l.Reach = st.LiveReload
		}
		hold, _ = t.hold(ctx, p, s)
	}
	l.Changed, l.Building = hold.Changed, hold.Building
	if hold.Sessions > 1 {
		l.Sessions = hold.Sessions
	}
	return l
}

// ---- tile_build: every one with changes ----

// TileBuilt is how a build of a session's tiles went for one of them.
type TileBuilt struct {
	runner.BuildResult
	Tile      string `json:"tile"`
	Refused   string `json:"refused,omitempty"`   // why nothing was built of it
	Unchanged bool   `json:"unchanged,omitempty"` // nothing was saved in it since its last build
	Sessions  int    `json:"sessions,omitempty"`  // agent sessions working on it, when more than one does
	// ChangedSince is how many files were saved since this build began.
	ChangedSince int `json:"changedSince,omitempty"`
}

func (t *tools) buildSeveral(ctx context.Context, s agenttools.Session, args json.RawMessage) (agenttools.Result, error) {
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
	if s.API {
		if _, refused := who(s); refused != nil {
			return *refused, nil
		}
	}
	if t.d.BuildSeveral == nil {
		return agenttools.Errorf("this xbind builds one tile at a time: give tile"), nil
	}
	key := "build|" + s.ID + "|" + strings.Join(s.Tiles, "|")
	return t.fly(ctx, auth.Principal{}, key, fmt.Sprintf("a build of this session's %d tiles", len(s.Tiles)), "{}", "tile_build", "is still building", budget,
		func(ctx context.Context) prep {
			return t.told(s, func() (r agenttools.Result, ran []runner.BuildResult) {
				built, err := t.d.BuildSeveral(ctx, s)
				if err != nil {
					return agenttools.Errorf("stopped waiting for the build; it goes on: tile_status shows how it stands (%v)", err), nil
				}
				for _, b := range built {
					if b.Refused == "" && !b.Unchanged {
						b.BuildResult.Tile = b.Tile
						ran = append(ran, b.BuildResult)
					}
				}
				return severalAnswer(built), ran
			})
		}), nil
}

// severalAnswer words the build of several tiles: what is live now, then
// what isn't and why.
func severalAnswer(built []TileBuilt) agenttools.Result {
	var ok, bad, refused, same []TileBuilt
	var ms int64
	for _, b := range built {
		switch {
		case b.Refused != "":
			refused = append(refused, b)
		case b.Unchanged:
			same = append(same, b)
		case b.OK:
			ok = append(ok, b)
		default:
			bad = append(bad, b)
		}
		ms = max(ms, b.DurationMs)
	}
	took := words(time.Duration(ms) * time.Millisecond)
	name := func(b TileBuilt) string {
		if b.Deployment != "" {
			return b.Tile + "+" + b.Deployment
		}
		return b.Tile
	}
	var w strings.Builder
	if len(ok) > 0 {
		fmt.Fprintf(&w, "Built and reloaded together (%s):\n", took)
		for _, b := range ok {
			switch {
			case !b.Backend:
				fmt.Fprintf(&w, "  %s: no backend; its pages reloaded\n", name(b))
			case b.Gen == 0: // its backend had nothing to build, or runs for people alone
				fmt.Fprintf(&w, "  %s: its pages reloaded\n", name(b))
			default:
				fmt.Fprintf(&w, "  %s: generation %d serves now\n", name(b), b.Gen)
			}
		}
	}
	room := 12000 / max(len(bad), 1)
	for _, b := range bad {
		if b.Phase == runner.PhaseBuild {
			fmt.Fprintf(&w, "%s: the build failed (phase build)", name(b))
		} else {
			fmt.Fprintf(&w, "%s: the new backend did not start (phase start)", name(b))
		}
		if b.Gen > 0 {
			fmt.Fprintf(&w, "; generation %d keeps serving.\n", b.Gen)
		} else {
			w.WriteString("; no generation serves.\n")
		}
		if e := strings.TrimSpace(b.Error); e != "" {
			w.WriteString(clip(e, min(room, 6000)) + "\n")
		}
		if len(b.Log) > 0 {
			w.WriteString("Its log:\n" + clip(strings.Join(b.Log, "\n"), room/2) + "\n")
		}
	}
	for _, b := range refused {
		fmt.Fprintf(&w, "%s: not built. %s\n", b.Tile, buildRefusal(&apiError{Status: http.StatusConflict, Msg: b.Refused}))
	}
	if len(same) > 0 {
		names := make([]string, len(same))
		for i, b := range same {
			names[i] = b.Tile
		}
		fmt.Fprintf(&w, "Nothing saved since their last build: %s.\n", strings.Join(names, ", "))
	}
	for _, b := range built {
		if b.Sessions > 1 && b.Refused == "" && !b.Unchanged {
			fmt.Fprintf(&w, "%d agent sessions work on %s: what all of them had saved was built.\n", b.Sessions, b.Tile)
		}
		if b.ChangedSince > 0 {
			fmt.Fprintf(&w, "%d file(s) were saved in %s since this build began: tile_build again builds them.\n", b.ChangedSince, b.Tile)
		}
	}
	if len(bad) > 0 {
		w.WriteString("Fix what failed and call tile_build again; more of a log: tile_logs with tile.")
	}
	facts := map[string]any{"tiles": built}
	if len(bad) > 0 || len(refused) > 0 && len(ok) == 0 {
		return failed(w.String(), facts)
	}
	return result(w.String(), facts)
}
