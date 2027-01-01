// ws_tools_sessions.go — the person's open sessions, and ending them
// (D321; docs/workspace-agent.md, API.md §Workspace mode). xbind caps how
// many sessions one person holds open — terminals and coding-agent
// sessions together — and a tile agent this agent started stays open after
// its turn, holding a slot. So:
//
//   - sessions lists what the person has open on the tiles this
//     conversation is connected to, as xbind's metadata: the tile, the
//     kind, who opened it, its name, when it started, whether it works or
//     waits, when it was last active — and for the tile agents THIS
//     conversation started what tile_agents tells of them. Never a
//     terminal's contents, and never the last line of a session this
//     conversation didn't start: that is another conversation's, or the
//     person's. Sessions elsewhere are counted, with the count against the
//     limit.
//   - session_end ends sessions. The ones xbind's record says this agent
//     opened end at once; any other is the person's to end, so they are
//     asked once, in one request that names them all. xbind checks both
//     (POST /delegate/term-sessions/end): nothing here decides who opened a
//     session.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// wsTerminalWords is how a terminal is told of (D329: a real model called
// one "the empty scratch terminal").
const wsTerminalWords = "Describe a terminal only by its name, its tile and when bytes last went through it; xbin does not know what runs in it or whether it is empty."

// wsReqEnd is the end of sessions of the person's that this agent didn't
// open, filed for their approval (kind "end" at xbind): Body is the end.
const wsReqEnd = "end"

func wsSessionTools() []coordTool {
	return []coordTool{
		{Spec: toolSpec{Type: "function", Function: funcDef{Name: "sessions",
			Description: "Your person's open sessions on the tiles this conversation is connected to — terminals and coding-agent sessions — grouped by tile, the last active first: who started each (this conversation, another of yours, your person, another agent), its kind, name, when it started, whether it is working or waits for your person, when it was last active; for your own tile agents what tile_agents tells. " +
				"With how many your person has open against their limit (terminals and coding-agent sessions count together; a new tile agent can't start at the limit). Never a terminal's contents. A read: look before you end any, and when a start is refused for the limit. " +
				wsTerminalWords,
			Parameters: obj(nil, map[string]any{"tile": strProp("a tile: only the sessions on it (optional)")})}},
			Run: wsTool(wsSessionsTool)},
		{Write: true, Spec: toolSpec{Type: "function", Function: funcDef{Name: "session_end",
			Description: "End sessions for good: the process stops, it no longer counts toward your person's limit; a tile agent's transcript stays in their History. Not tile_agent_cancel, which stops a turn and keeps the session. " +
				"The ones you started (any conversation of yours) end at once, nobody asked: end a tile agent once its work is reported and nothing more is planned for it. Any other — your person's own terminal or coding agent, another agent's — is theirs: this files ONE request naming them all, which they approve (and may untick some); you are told which ended. " +
				"Your person's own sessions are theirs to keep: ask to end one only when they asked for it, or when a start of yours needs the slot. " +
				"A session that is working or waits for your person isn't ended unless even_if_working: say why to your person.",
			Parameters: obj([]string{"sessions"}, map[string]any{
				"sessions": map[string]any{"type": "array", "minItems": 1, "maxItems": 32, "items": map[string]any{"type": "string"},
					"description": "the sessions, as sessions lists them: a tile agent of this conversation by its number (#3), any other by its id"},
				"even_if_working": map[string]any{"type": "boolean", "description": "true: end a session that is working or waits for your person too — it interrupts that"},
				"why":             strProp("for a request to your person: one sentence they read beside it (shown as yours)"),
				"dry_run":         wsDryProp(),
			})}},
			Run: wsTool(wsSessionEndTool)},
	}
}

// wsWhen is a time as the agent is told it: "14:02 UTC", a day apart "2
// Jan 14:02 UTC"; "" for none.
func wsWhen(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	if d := time.Since(t); d > 20*time.Hour || d < -20*time.Hour {
		return t.UTC().Format("2 Jan 15:04 UTC")
	}
	return t.UTC().Format("15:04 UTC")
}

func wsRFC(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

// wsOwnAgentOf is the tile agent row of session id ("" none), in any
// conversation of this agent.
func (ag *Agent) wsOwnAgentOf(id string) *wsAgentRow {
	if rows := ag.db.wsAgents(`WHERE session=?`, id); len(rows) > 0 {
		return rows[0]
	}
	return nil
}

// wsSessionWho is who started o, in the conversation's words: this
// conversation (its tile agent row), another of this agent's, the person,
// another agent.
func (ag *Agent) wsSessionWho(s *wsSession, o wsOpenSession) (string, *wsAgentRow) {
	switch o.By {
	case "this agent":
		if row := ag.wsOwnAgentOf(o.ID); row != nil && row.Run == s.Run {
			return fmt.Sprintf("started by this conversation (tile agent #%d)", row.ID), row
		}
		return "started by another conversation of yours", nil
	case "another agent":
		return "started by another agent", nil
	}
	return "your person's own", nil
}

// wsSessionState is where o stands, as xbind knows it: an agent session's
// work, an ask waiting for the person, idle since when; a terminal's last
// input or output only (xbind doesn't look inside it).
func wsSessionState(o wsOpenSession) string {
	last := wsWhen(wsRFC(o.LastIO))
	if o.Kind != "agent" {
		if last == "" {
			return "last input or output not known"
		}
		return "last input or output " + last + " (whether something runs in it isn't known)"
	}
	switch {
	case o.NeedsSignin:
		return "waits for your person to sign in"
	case o.Questions > 0:
		return "waits for your person's answer to a question"
	case o.Waits:
		return "waits for your person's answer to a permission request"
	case o.Status == "starting":
		return "starting"
	case o.Working:
		return "working (a turn is running; last active " + last + ")"
	}
	return "idle since " + last
}

// wsAgentFacts is what tile_agents tells of a tile agent of this
// conversation beyond where it stands: its model, its mode, its brief in a
// line and its last line ("" none of them).
func wsAgentFacts(a *wsAgentRow) string {
	var parts []string
	if a.Model != "" {
		parts = append(parts, "model "+a.Model)
	}
	if a.Mode != "" {
		parts = append(parts, map[bool]string{true: "asks before acting", false: "acts without asking"}[a.Asks])
	}
	if a.BriefLine != "" {
		parts = append(parts, "brief: "+a.BriefLine)
	}
	if a.Last != "" {
		parts = append(parts, "its last line "+wsQuote(a.Last))
	}
	if len(parts) == 0 {
		return ""
	}
	return "; " + strings.Join(parts, "; ")
}

// wsSessionKind is o's kind in words.
func wsSessionKind(o wsOpenSession) string {
	if o.Kind != "agent" {
		return "terminal"
	}
	return orStr(o.ProviderName, orStr(o.Provider, "a coding agent")) + " session"
}

// wsSessionsTool lists the person's open sessions (the file comment).
func wsSessionsTool(ctx context.Context, ag *Agent, s *wsSession, c coordCall) (string, error) {
	only := ""
	if t := strings.TrimSpace(str(c.Args["tile"])); t != "" {
		tl, err := wsFindTile(ctx, ag, s, t)
		if err != nil {
			return "", err
		}
		only = tl.Path
	}
	var l wsOpenSessions
	if err := ag.wsWith(ctx, s, func(sid string) (err error) { l, err = wsX.TermSessions(ctx, sid); return }); err != nil {
		return "", err
	}
	ag.wsReconcileSession(ctx, s, false) // this conversation's own rows as they stand now
	byTile := map[string][]wsOpenSession{}
	latest := map[string]time.Time{}
	idleOwn, oldest := 0, time.Time{}
	for _, o := range l.Sessions {
		if o.By == "this agent" && o.Kind == "agent" && !o.Working && !o.Waits && o.Status != "starting" {
			idleOwn++
			if t := wsRFC(o.LastIO); oldest.IsZero() || t.Before(oldest) {
				oldest = t
			}
		}
		if only != "" && !o.on(only) {
			continue
		}
		byTile[o.Tile] = append(byTile[o.Tile], o)
		if t := wsRFC(o.LastIO); t.After(latest[o.Tile]) {
			latest[o.Tile] = t
		}
	}
	tiles := make([]string, 0, len(byTile))
	for t := range byTile {
		tiles = append(tiles, t)
	}
	sort.Slice(tiles, func(i, j int) bool {
		if !latest[tiles[i]].Equal(latest[tiles[j]]) {
			return latest[tiles[i]].After(latest[tiles[j]])
		}
		return tiles[i] < tiles[j]
	})
	var b strings.Builder
	fmt.Fprintf(&b, "%d of %d sessions open for your person (terminals and coding-agent sessions together).", l.Open, l.Limit)
	if l.NotListed > 0 {
		fmt.Fprintf(&b, " %d more on tiles this conversation is not connected to (counted, not shown).", l.NotListed)
	}
	if l.Limit > 0 && l.Open >= l.Limit {
		b.WriteString(" That is the limit: no new tile agent can start until a session ends.")
	}
	b.WriteString("\n")
	if len(tiles) == 0 {
		if only != "" {
			b.WriteString("None on " + only + ".")
		} else {
			b.WriteString("None on the tiles this conversation is connected to.")
		}
	}
	for _, t := range tiles {
		rows := byTile[t]
		sort.SliceStable(rows, func(i, j int) bool { return wsRFC(rows[i].LastIO).After(wsRFC(rows[j].LastIO)) })
		b.WriteString("\n" + t + ":\n")
		for _, o := range rows {
			who, row := ag.wsSessionWho(s, o)
			label := o.ID
			if row != nil {
				label = fmt.Sprintf("#%d", row.ID)
			}
			fmt.Fprintf(&b, "- %s: %s, %s", label, wsSessionKind(o), who)
			if len(o.Tiles) > 1 {
				b.WriteString(", " + wsOnWhere(o.Tiles))
			}
			if o.Name != "" {
				b.WriteString(", named " + wsQuote(o.Name))
			}
			if st := wsWhen(wsRFC(o.Started)); st != "" {
				b.WriteString(", started " + st)
			}
			b.WriteString("; " + wsSessionState(o))
			if row != nil { // this conversation's own: what tile_agents tells of it
				b.WriteString(wsAgentFacts(ag.db.withBriefLine(row)))
			}
			b.WriteString(".\n")
		}
	}
	for _, o := range l.Sessions {
		if o.Kind != "agent" && (only == "" || o.on(only)) {
			b.WriteString("\n" + wsTerminalWords)
			break
		}
	}
	if idleOwn > 0 {
		fmt.Fprintf(&b, "\n%d tile agent%s you started %s idle (the oldest since %s), each holding a slot: end the ones whose work you have reported and that nothing more is planned for (session_end).",
			idleOwn, map[bool]string{true: "", false: "s"}[idleOwn == 1], map[bool]string{true: "is", false: "are"}[idleOwn == 1], wsWhen(oldest))
	}
	return strings.TrimSpace(b.String()), nil
}

// wsEndTarget is one session session_end names, resolved.
type wsEndTarget struct {
	label string // as the model named it (#3, or its id)
	o     wsOpenSession
	row   *wsAgentRow // this agent's tile agent row, when it is one
}

// wsEndWords is t in a clause: "#3 (OpenCode session on apps/x)" — its
// label alone where nothing more of it is known.
func wsEndWords(t wsEndTarget) string {
	if t.o.Tile == "" {
		return t.label
	}
	w := wsSessionKind(t.o) + " on " + wsNames(wsAllTiles(t.o.Tile, t.o.Tiles))
	if t.o.Name != "" {
		w += ", named " + wsQuote(t.o.Name)
	}
	return t.label + " (" + w + ")"
}

func wsEndList(ts []wsEndTarget) string {
	out := make([]string, 0, len(ts))
	for _, t := range ts {
		out = append(out, wsEndWords(t))
	}
	return strings.Join(out, "; ")
}

// wsSessionEndTool ends sessions (the file comment).
func wsSessionEndTool(ctx context.Context, ag *Agent, s *wsSession, c coordCall) (string, error) {
	raw, _ := c.Args["sessions"].([]any)
	if len(raw) == 0 {
		return "", errors.New("sessions: the sessions to end, as sessions lists them (#3 for a tile agent of this conversation, else its id)")
	}
	even := c.Args["even_if_working"] == true
	var l wsOpenSessions
	if err := ag.wsWith(ctx, s, func(sid string) (err error) { l, err = wsX.TermSessions(ctx, sid); return }); err != nil {
		return "", err
	}
	open := map[string]wsOpenSession{}
	for _, o := range l.Sessions {
		open[o.ID] = o
	}
	var own, others, busy []wsEndTarget
	var unknown []string
	seen := map[string]bool{}
	for _, v := range raw {
		name := strings.TrimSpace(fmt.Sprint(v))
		id := name
		var row *wsAgentRow
		// (an open session's id is that, also one with no letter among its digits)
		if n := strings.TrimPrefix(name, "#"); open[name].ID == "" && n != "" && strings.Trim(n, "0123456789") == "" {
			r, err := ag.db.wsAgentOf(s.Run, n)
			if err != nil {
				unknown = append(unknown, name)
				continue
			}
			id, row, name = r.Session, r, "#"+n
		}
		o, ok := open[id]
		if !ok {
			unknown = append(unknown, name)
			continue
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		if row == nil {
			if r := ag.wsOwnAgentOf(id); r != nil && r.Run == s.Run {
				row, name = r, fmt.Sprintf("#%d", r.ID)
			}
		}
		t := wsEndTarget{label: name, o: o, row: row}
		if (o.Working || o.Waits || o.Status == "starting") && !even {
			busy = append(busy, t)
		}
		if o.By == "this agent" {
			own = append(own, t)
		} else {
			others = append(others, t)
		}
	}
	if len(unknown) > 0 {
		return "", fmt.Errorf("%s: not an open session this conversation can see — sessions lists them (a tile agent of this conversation by its number, any other by its id); one that already ended is gone. Nothing was ended", strings.Join(unknown, ", "))
	}
	if len(busy) > 0 {
		return "", fmt.Errorf("nothing was ended: %s is working or waits for your person, and ending it interrupts that. Leave it out, or — if that is meant — say why to your person and pass even_if_working: true", wsEndList(busy))
	}
	ids := func(ts []wsEndTarget) []string {
		out := make([]string, 0, len(ts))
		for _, t := range ts {
			out = append(out, t.o.ID)
		}
		return out
	}
	if c.Args["dry_run"] == true {
		var parts []string
		if len(own) > 0 {
			parts = append(parts, "these you started would end at once, nobody asked: "+wsEndList(own))
		}
		if len(others) > 0 {
			parts = append(parts, "these are your person's (or another agent's), so one request would ask them, and they may untick some: "+wsEndList(others))
		}
		return "Would end — " + strings.Join(parts, "; ") + ". An ended session stops for good and no longer counts toward the limit; a tile agent's transcript stays in your person's History. Nothing was done.", nil
	}
	var out []string
	if len(own) > 0 {
		var res wsEnded
		e := wsEnd{IDs: ids(own), EvenIfWorking: even}
		if err := ag.wsWith(ctx, s, func(sid string) (err error) { res, _, err = wsX.EndSessions(ctx, sid, e, "", false); return }); err != nil {
			return "", ag.wsToolErr(ctx, s, err, "")
		}
		out = append(out, ag.wsEndedWords(s, own, res, "Ended"))
	}
	if len(others) > 0 {
		e := wsEnd{IDs: ids(others), EvenIfWorking: even}
		call := endCall(e)
		// the card's words, read by the person and the model alike: what ends, never an id (D321)
		var what []string
		for _, t := range others {
			w := wsSessionKind(t.o) + " on " + wsNames(wsAllTiles(t.o.Tile, t.o.Tiles))
			if t.o.Name != "" {
				w += " named " + wsQuote(t.o.Name)
			}
			what = append(what, w)
		}
		title := "end the " + what[0]
		if len(others) > 1 {
			title = "end " + strconv.Itoa(len(others)) + " sessions: " + strings.Join(what, "; ")
		}
		title = clip(title, 300)
		tile := ""
		if t0 := others[0].o.Tile; !hasOtherTile(others, t0) {
			tile = t0
		}
		req := &wsReq{Kind: wsReqEnd, Tile: tile, Title: title, Method: call.Method, Path: call.Path, Body: call.Body, CType: call.ContentType}
		summary := clip(orStr(strings.TrimSpace(str(c.Args["why"])), "End "+wsEndList(others)+"."), 500)
		filed, err := wsFile(ctx, ag, s, req, func(ctx context.Context, sid string) (wsRequest, error) { return wsX.AskEnd(ctx, sid, e, summary) })
		if err != nil {
			if len(out) > 0 { // what ended stays ended: said, with why the rest wasn't asked
				return strings.Join(out, " ") + " The rest wasn't asked for: " + wsRefusal(err) + ".", nil
			}
			return "", ag.wsToolErr(ctx, s, err, tile)
		}
		out = append(out, "Your person's (not yours to end): "+wsEndList(others)+" — one request asks them, every one ticked; they may untick some, and you are told which ended. "+filed)
	}
	return strings.Join(out, " "), nil
}

func hasOtherTile(ts []wsEndTarget, tile string) bool {
	for _, t := range ts {
		if t.o.Tile != tile {
			return true
		}
	}
	return false
}

// wsEndedWords is what an end did, for the model, and the local rows of
// the tile agents it ended marked so (ended by the agent: their cards say
// it, and nothing more is told of them).
func (ag *Agent) wsEndedWords(s *wsSession, asked []wsEndTarget, res wsEnded, head string) string {
	byID := map[string]wsEndTarget{}
	for _, t := range asked {
		byID[t.o.ID] = t
	}
	var ended, skipped []string
	for _, e := range res.Ended {
		t, ok := byID[e.ID]
		if !ok {
			t = wsEndTarget{label: e.ID}
		}
		if t.o.Tile == "" { // (an approved end knows its sessions by id: xbind's answer says where each was)
			t.o.ID, t.o.Tile, t.o.Tiles, t.o.Kind = e.ID, e.Tile, e.Tiles, e.Kind
		}
		w := wsEndWords(t)
		if e.Interrupted != "" {
			w += " — interrupted: " + e.Interrupted
		}
		ended = append(ended, w)
		ag.wsMarkEnded(e.ID)
	}
	for _, k := range res.Skipped {
		t, ok := byID[k.ID]
		if !ok {
			t = wsEndTarget{label: k.ID}
		}
		why := map[string]string{"kept": "your person unticked it: it stays open", "gone": "it had ended already", "working": "not ended: it is working now or waits for your person"}[k.Why]
		skipped = append(skipped, wsEndWords(t)+": "+orStr(why, wsPlain(k.Said)))
	}
	var b strings.Builder
	if len(ended) > 0 {
		fmt.Fprintf(&b, "%s: %s. They stopped for good and no longer count toward your person's limit; a tile agent's transcript stays in their History.", head, strings.Join(ended, "; "))
	} else {
		b.WriteString("Nothing was ended.")
	}
	if len(skipped) > 0 {
		b.WriteString(" Not ended: " + strings.Join(skipped, "; ") + ".")
	}
	return b.String()
}

// wsMarkEnded records that this agent ended the tile agent of session id
// (in whichever of its conversations started it): its card says so, it
// leaves the strip, held messages for it go, and nothing more is told of it.
func (ag *Agent) wsMarkEnded(id string) {
	row := ag.wsOwnAgentOf(id)
	if row == nil {
		return
	}
	now := nowMs()
	_, _ = ag.db.q.Exec(`UPDATE ws_agents SET status='ended', ended_by='agent', ended_ms=?, waits=0, waiting='', told='ended', owed=0, wake=0, updated_ms=? WHERE id=?`, now, now, row.ID)
	_, _ = ag.db.q.Exec(`DELETE FROM ws_held WHERE agent_id=?`, row.ID)
	ag.wsChanged(row.Run, "agent")
}

// wsDecideEnd makes an approved end — the person's approval of exactly
// that list; xbind ends what they left ticked — and says what came of it.
func (ag *Agent) wsDecideEnd(ctx context.Context, s *wsSession, r *wsReq, ticket, how string) (string, string, error) {
	var e wsEnd
	if err := json.Unmarshal(r.Body, &e); err != nil || len(e.IDs) == 0 {
		return "", "", errors.New("this request's sessions couldn't be read")
	}
	var res wsEnded
	if err := ag.wsWith(ctx, s, func(sid string) (err error) { res, _, err = wsX.EndSessions(ctx, sid, e, ticket, false); return }); err != nil {
		return "", "", err
	}
	asked := make([]wsEndTarget, 0, len(e.IDs))
	for _, id := range e.IDs {
		asked = append(asked, wsEndTarget{label: id, o: wsOpenSession{ID: id}})
	}
	words := ag.wsEndedWords(s, asked, res, how+" — ended")
	return words, fmt.Sprintf("%d ended, %d not", len(res.Ended), len(res.Skipped)), nil
}

// wsLimitWords is what a start refused for the person's session limit
// tells the model: look, end its own finished ones, start again — and only
// then ask the person about theirs.
const wsLimitWords = "your person has as many sessions open as one person may (terminals and coding-agent sessions together), so a new tile agent can't start. " +
	"Look with sessions, end the tile agents you started whose work is reported and that nothing more is planned for (session_end), then start it again. " +
	"If yours aren't enough, a session your person opened is theirs: file one session_end naming the ones you would end — they untick the ones they keep; don't ask which first"

// wsLimitRefused: err, or a dry run's refusal d, is xbind's refusal of a
// start for the session limit.
func wsLimitRefused(err error, d *wsDry) bool {
	if d != nil && !d.Allowed && (d.Refusal == "limit" || d.RefusalCode == "limit") {
		return true
	}
	// xbind's own code for it (the open's 409 says `refusal: "limit"`, D320) — never its words, which name the
	// limit that was met and change with it
	var de *xbin.DelegateError
	return err != nil && errors.As(err, &de) && de.Status == http.StatusConflict && de.Refusal == "limit"
}
