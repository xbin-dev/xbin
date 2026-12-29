// ws_several.go — a tile agent on several tiles (coord_workspace.go;
// docs/workspace-agent.md §Tile agents; xbind's docs/protocol/delegation.md
// §A start on several tiles): one change that has to fit in several tiles
// at once is one coding agent that writes them all, not one each that have
// to agree. The brief names the tiles, the first where it starts, and why
// each is needed; its person sees them as rows of one approval, and may take
// some out. What it is told beside that — that it may write them, who calls
// whom, that they go live together — xbind's own text says to it.
//
// "Also invoices": a brief for the same tiles and more, while the tile agent
// that has the others is idle, continues it: xbind restarts its session with
// them, and its row here takes the new session's id.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// wsTiles is every tile of something on several, the first first, a line
// each; "" for one on a single tile, which says nothing of tiles.
type wsTiles string

func wsTilesOf(tiles []string) wsTiles {
	if len(tiles) < 2 {
		return ""
	}
	return wsTiles(strings.Join(tiles, "\n"))
}

func (t wsTiles) list() []string {
	if t == "" {
		return nil
	}
	return strings.Split(string(t), "\n")
}

func (t wsTiles) MarshalJSON() ([]byte, error) { return json.Marshal(t.list()) }

// said is m, an answer about what is on them, saying so where they are
// several.
func (t wsTiles) said(m map[string]any) map[string]any {
	if l := t.list(); l != nil {
		m["tiles"] = l
	}
	return m
}

// wsAllTiles is every tile of something on tile, or on tiles.
func wsAllTiles(tile string, tiles []string) []string {
	if len(tiles) < 2 {
		return []string{tile}
	}
	return tiles
}

func (a *wsAgentRow) all() []string       { return wsAllTiles(a.Tile, a.Tiles.list()) }
func (a *wsAgentRow) where() string       { return wsOnWhere(a.all()) }
func (a *wsAgentRow) on(tile string) bool { return slices.Contains(a.all(), tile) }
func (b *wsBrief) all() []string          { return wsAllTiles(b.Tile, wsNeeded(b.Tiles)) }
func (b *wsBrief) several() bool          { return len(b.Tiles) > 1 }
func (a wsAgentStart) all() []string      { return wsAllTiles(a.Tile, a.Tiles) }
func (o wsOpenSession) on(tile string) bool {
	return slices.Contains(wsAllTiles(o.Tile, o.Tiles), tile)
}

// wsOnWhere is where a tile agent works, in a sentence: "in apps/x", or "on 3
// tiles (apps/x, apps/y, apps/z)".
func wsOnWhere(tiles []string) string {
	if len(tiles) == 1 {
		return "in " + tiles[0]
	}
	return fmt.Sprintf("on %d tiles (%s)", len(tiles), wsNames(tiles))
}

// wsNames is tiles by name, past a dozen counted.
func wsNames(tiles []string) string {
	if len(tiles) > 12 {
		return strings.Join(tiles[:11], ", ") + fmt.Sprintf(" and %d more", len(tiles)-11)
	}
	return strings.Join(tiles, ", ")
}

// wsNeed is one tile of a brief on several, and why it is needed.
type wsNeed struct {
	Tile string `json:"tile"`
	Why  string `json:"why"`
}

func wsNeeded(tiles []wsNeed) []string {
	var out []string
	for _, t := range tiles {
		out = append(out, t.Tile)
	}
	return out
}

// wsNeedsJSON is a brief's tiles as its row keeps them ("" for one tile).
func wsNeedsJSON(tiles []wsNeed) string {
	if len(tiles) < 2 {
		return ""
	}
	return mustJSON(tiles)
}

const wsWhyMax = 300 // why a tile is needed, in characters: a line (xbind's bound)

// wsTilesProp is the tiles of tile_agent_brief and of a plan's agent.start.
func wsTilesProp() map[string]any {
	return map[string]any{"type": "array", "minItems": 2, "maxItems": 50, "description": "in place of tile, for ONE change that has to fit in several tiles at once: every tile it changes, the first where it starts. One tile agent then writes them all and they go live together. Not for tiles that merely each need something: those are a brief each",
		"items": obj([]string{"tile", "why"}, map[string]any{
			"tile": strProp("the tile's path"),
			"why":  strProp("why this change needs it, in a line your person reads (\"it calls the orders API\")"),
		})}
}

// wsBriefTiles is the tiles a brief names — asked, else the one tile —
// each found by find; tiles nil for a brief on one.
func wsBriefTiles(tile string, asked []wsNeed, find func(string) (string, error)) (first string, tiles []wsNeed, err error) {
	if len(asked) == 0 {
		first, err = find(tile)
		return first, nil, err
	}
	for i, t := range asked {
		p, err := find(t.Tile)
		if err != nil {
			return "", nil, fmt.Errorf("tiles[%d]: %w", i, err)
		}
		why := oneLineTitle(strings.Map(shownRune, t.Why)) // (xbind takes none that hides something)
		switch {
		case slices.ContainsFunc(tiles, func(n wsNeed) bool { return n.Tile == p }):
			continue
		case why == "":
			return "", nil, fmt.Errorf("tiles[%d]: why %s is needed — your person reads it beside its tick", i, p)
		}
		tiles = append(tiles, wsNeed{Tile: p, Why: clip(why, wsWhyMax)})
	}
	if len(tiles) == 1 {
		return tiles[0].Tile, nil, nil
	}
	return tiles[0].Tile, tiles, nil
}

// shownRune is r where a line shows it, a space where it ends one, and
// nothing (-1) for any other control or format character.
func shownRune(r rune) rune {
	switch {
	case unicode.IsSpace(r):
		return ' '
	case notPlainRune(r) || r == utf8.RuneError:
		return -1
	}
	return r
}

// wsStartTiles is what a start of b sends xbind of its tiles: all of them,
// and why each is needed; nil for one tile.
func wsStartTiles(b *wsBrief) (tiles []string, reasons map[string]string) {
	if !b.several() {
		return nil, nil
	}
	reasons = map[string]string{}
	for _, t := range b.Tiles {
		tiles, reasons[t.Tile] = append(tiles, t.Tile), t.Why
	}
	return tiles, reasons
}

// wsSeveralBriefText is wsBriefText for a brief on several tiles. What the
// tile agent is told of its tiles anyway (xbind's text) isn't in it: only
// why each is among them.
func wsSeveralBriefText(b *wsBrief, person string) string {
	var s strings.Builder
	fmt.Fprintf(&s, "This is a piece of work on %d tiles at once, handed to you by %s's workspace agent on their behalf.\n\n", len(b.Tiles), orStr(person, "your person"))
	s.WriteString(wsBriefBody(b))
	s.WriteString("\nWhy each tile:\n")
	for _, t := range b.Tiles {
		fmt.Fprintf(&s, "- %s: %s\n", t.Tile, t.Why)
	}
	s.WriteString("\nWhen you are done, answer with a line for each tile: what you changed there, whether it is live, and if not, why. Then what you ran to check that they fit together and how it ended, and anything you could not do or could not verify. " +
		"If you need a decision or a permission, ask: your questions go to " + orStr(person, "the person") + ", not to the workspace agent.")
	s.WriteString("\n\n" + xbin.BriefStandingSeveral)
	return s.String()
}

// wsIdleSeveral is this conversation's own idle tile agent that a brief on
// several tiles goes to: the one that has exactly these tiles, else one that
// has only some of them ("Also invoices") — nil when there is none.
func (ag *Agent) wsIdleSeveral(run int64, tiles []string) *wsAgentRow {
	var some *wsAgentRow
	for _, row := range ag.db.wsAgents(`WHERE run_id=? AND tiles<>'' AND status='idle' ORDER BY id DESC`, run) {
		has := row.Tiles.list()
		if row.Waits || slices.ContainsFunc(has, func(t string) bool { return !slices.Contains(tiles, t) }) {
			continue
		}
		if len(has) == len(tiles) {
			return row
		}
		if some == nil {
			some = row
		}
	}
	return some
}

// wsGivenMore moves the tile agent whose session xbind restarted with more
// tiles to the session it is now (a.Was: the one it was).
func (ag *Agent) wsGivenMore(run int64, a wsAgent) {
	if a.Was == "" || a.Was == a.ID {
		return
	}
	_, _ = ag.db.q.Exec(`UPDATE ws_agents SET session=?, tiles=?, turn=0, told_turn=0, status='starting', updated_ms=? WHERE run_id=? AND session=?`,
		a.ID, wsTilesOf(a.Tiles), nowMs(), run, a.Was)
}

// wsWorkThere says who else works on the tiles of a start on several, as
// xbind's dry run of it and one read of the person's open sessions give it:
// "" where nobody does. except: the tile agent it continues.
func (ag *Agent) wsWorkThere(ctx context.Context, s *wsSession, dry *wsDry, tiles []string, except *wsAgentRow) string {
	var open wsOpenSessions
	_ = ag.wsWith(ctx, s, func(sid string) (err error) { open, err = wsX.TermSessions(ctx, sid); return })
	var said []string
	known := map[string]bool{}
	for _, o := range open.Sessions {
		if o.Kind != "agent" || except != nil && o.ID == except.Session {
			continue
		}
		var on []string
		for _, t := range tiles {
			if o.on(t) {
				on = append(on, t)
			}
		}
		if len(on) == 0 {
			continue
		}
		if o.Working {
			for _, t := range on {
				known[t] = true
			}
		}
		whose := map[string]string{"this agent": "one you started", "another agent": "one another agent started"}[o.By]
		if rows := ag.db.wsAgents(`WHERE run_id=? AND session=?`, s.Run, o.ID); len(rows) > 0 {
			whose = fmt.Sprintf("tile agent #%d", rows[0].ID)
		}
		said = append(said, orStr(whose, "your person's own session")+" ("+orStr(o.ProviderName, orStr(o.Provider, "a coding agent"))+", "+orStr(o.Status, "open")+") on "+wsNames(on))
		if len(said) == 8 {
			break
		}
	}
	var busy []string
	if dry != nil {
		for _, t := range dry.Tiles {
			if t.Working > 0 && !known[t.Tile] {
				busy = append(busy, t.Tile)
			}
		}
	}
	out := ""
	if len(said) > 0 {
		out = "Open there already: " + strings.Join(said, "; ") + "."
	}
	if len(busy) > 0 {
		out = strings.TrimSpace(out + " Somebody else's coding agent works now in " + wsNames(busy) + ".")
	}
	return out
}

// --- its report ------------------------------------------------------------------------

// wsLiveLooks bounds how many of a report's tiles are looked at for whether
// what changed there runs.
const wsLiveLooks = 12

// wsEachTile is a report's part for a tile agent on several tiles, from
// xbind's record: a line a tile, what changed there and whether it runs.
func (ag *Agent) wsEachTile(ctx context.Context, s *wsSession, row *wsAgentRow, rep wsAgentReport) string {
	type sum struct{ files, add, del int }
	by := map[string]sum{}
	for _, f := range rep.Files {
		t := by[f.Tile]
		t.files, t.add, t.del = t.files+1, t.add+f.Add, t.del+f.Del
		by[f.Tile] = t
	}
	var b strings.Builder
	b.WriteString("Each tile, by xbin's record:\n")
	var quiet []string
	looked := 0
	for _, t := range row.all() {
		c := by[t]
		if c.files == 0 {
			quiet = append(quiet, t)
			continue
		}
		fmt.Fprintf(&b, "- %s: %d %s (+%d −%d)", t, c.files, map[bool]string{true: "file", false: "files"}[c.files == 1], c.add, c.del)
		if looked++; looked <= wsLiveLooks {
			b.WriteString(ag.wsRunsNow(ctx, s, t))
		}
		b.WriteString("\n")
	}
	if len(quiet) > 0 {
		b.WriteString("- nothing changed in " + wsNames(quiet) + "\n")
	}
	if looked > wsLiveLooks {
		fmt.Fprintf(&b, "(whether the last %d run: tile_status)\n", looked-wsLiveLooks)
	}
	return b.String()
}

// wsRunsNow is whether what a tile has saved runs, in a clause, from xbind's
// standing of it: its backend's error, first line, else that it is live.
func (ag *Agent) wsRunsNow(ctx context.Context, s *wsSession, tile string) string {
	var st wsTileView
	if err := ag.wsWith(ctx, s, func(sid string) (err error) { st, err = wsX.TileStanding(ctx, sid, tile); return }); err != nil {
		return ""
	}
	if st.Backend == nil {
		return ""
	}
	if why := strings.TrimSpace(st.Backend.Error); why != "" {
		line, _, _ := strings.Cut(why, "\n")
		return ", not live: " + wsPlain(clip(line, 200))
	}
	if st.Backend.Lifecycle != "" {
		return ", the tile is " + st.Backend.Lifecycle
	}
	return ", live"
}

// wsFromXbin is whose words a session's prompt is where xbind itself told a
// tile agent on several tiles what of them doesn't build or start.
const wsFromXbin = "xbin"

// at is a changed file's path, under its tile's in a session on several.
func (f wsFileStat) at() string {
	if f.Tile == "" {
		return f.Path
	}
	return f.Tile + "/" + f.Path
}

// wsAnswerSaid is a tile agent's own report as the conversation reads it:
// its last turn's answer — and where xbind told it that something of what it
// did doesn't run and it went on by itself, the report before that too, with
// what it was told.
func wsAnswerSaid(row *wsAgentRow, rep wsAgentReport) string {
	from := "tile agent #" + fmt.Sprint(row.ID) + " " + row.where()
	const last = "its own report of its last turn — check it, don't take it as proof"
	if rep.Told == "" || rep.Before == "" {
		if rep.Answer == "" {
			return "It left no final answer.\n"
		}
		return wsData(from, last, clip(rep.Answer, 6000)) + "\n"
	}
	out := wsData(from, "its own report of the work — check it, don't take it as proof", clip(rep.Before, 4000)) + "\n" +
		"Then xbin told it by itself (nobody has to be asked): " + wsPlain(clip(oneLineTitle(rep.Told), 300)) + "\n"
	if rep.Answer == "" {
		return out + "It left no answer to that.\n"
	}
	return out + wsData(from, last, clip(rep.Answer, 3000)) + "\n"
}

// starts is every line of a plan that starts a tile agent, with its tiles.
func (m wsPlanMeta) starts() map[int][]string {
	out := map[int][]string{}
	for n, t := range m.Starts {
		if out[n] = m.StartTiles[n]; len(out[n]) == 0 {
			out[n] = []string{t}
		}
	}
	return out
}

// wsWithoutKey is the JSON object raw without key.
func wsWithoutKey(raw json.RawMessage, key string) json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return raw
	}
	delete(m, key)
	out, _ := json.Marshal(m)
	return out
}

// wsLeftOut is what the conversation is told of the tiles its person took
// out of the start on its approval ("" none), and notes on r the ones it is
// on: what was asked is what the card would say otherwise.
func (ag *Agent) wsLeftOut(r *wsReq, xr wsRequest, start wsAgentStart) string {
	if len(start.Tiles) < 2 || xr.ID == "" {
		return ""
	}
	on := wsAllTiles(xr.Tile, xr.Tiles)
	out := slices.DeleteFunc(slices.Clone(start.Tiles), func(t string) bool { return slices.Contains(on, t) })
	if len(out) == 0 || len(xr.Tiles) == 0 && xr.Tile == "" {
		return ""
	}
	r.Tiles = wsTilesOf(on)
	_, _ = ag.db.q.Exec(`UPDATE ws_requests SET tiles=? WHERE id=?`, r.Tiles, r.ID)
	return " Your person took " + wsNames(out) + " out of it: it can't change " + map[bool]string{true: "it", false: "them"}[len(out) == 1] + ", and was told so. Don't start another for " + map[bool]string{true: "it", false: "them"}[len(out) == 1] + " unless they ask."
}
