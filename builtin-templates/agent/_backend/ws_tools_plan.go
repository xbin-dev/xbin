// ws_tools_plan.go — plan_propose: multi-step work as ONE proposal
// (coord_workspace.go; docs/workspace-agent.md §Plans; xbind's
// docs/protocol/delegation.md §Plans). "Make a tool and give it to a new
// assistant" is two tiles, two bindings and a tile agent: filed as single
// requests that is a sheet a step, each waiting for the one before. A plan
// is one change set — xbind writes every line, with the tiles earlier
// lines create taken as made — which the person reviews once and applies
// in one go.
//
// This backend files it and tells the model it waits; when xbind says the
// person decided (ws_notify.go) it reads each line's result, takes the
// tile agents the plan started as its own to follow, and tells the
// conversation what was applied, what wasn't and what still waits for an
// admin. Nothing here applies anything.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// wsPlanKinds are a plan's line kinds: a tile made from a template or
// imported from a repository (D291: a plan's alone, like tile.create), a
// tile agent's start, a tile switched off or deleted (D353: a plan's alone
// too, approved on xbin's red review with the tile's path typed), and
// a screen made, arranged or changed (D362: a plan's alone, ws_screens.go),
// and every admin change kind.
var wsPlanKinds = append([]string{"tile.create", "tile.import", "agent.start", "tile.disable", "tile.delete", "screen.new", "screen.layout", "screen.set"}, wsChangeKinds...)

func wsPlanTools() []coordTool {
	return []coordTool{
		{Write: true, Spec: toolSpec{Type: "function", Function: funcDef{Name: "plan_propose",
			Description: "Propose multi-step work as ONE plan your person reviews once: create tiles, bind their slots, start a tile agent, lay out screens, and any admin change. " +
				"Use it whenever an outcome takes more than one change that creates or binds something — never a chain of single requests, which is a sheet a step. " +
				"Nothing is applied: xbin writes what each line does and its warnings; your person ticks lines and applies them in order. Order: a tile, the tile agent that builds it, then what binds to it; a later line names an earlier line's tile by its path. " +
				"A binding to a tile that provides nothing yet, or of a slot a tile agent is still to add, goes after that agent.start line: it waits, and xbin applies it once the tile declares exactly that — both ends unbuilt: give it provides, after both starts. " +
				"A line that takes an admin's rights (the workspace's LLM connector, a grant) starts unticked for an admin, and for anyone else xbin offers to ask one. " +
				"This returns xbin's description at once; the decision reaches you as a workspace update, with each line's result and the tile agents it started.",
			// (no required list: either from, or title and changes — wsPlanFrom says which, D379)
			Parameters: obj(nil, map[string]any{
				"from":  strProp("a session file holding the plan, {title, changes} as JSON, in place of title and changes: each plan you send inline is kept as one (plan-1.json…) — change it with file_edit"),
				"title": strProp("what the plan is for, in a few words (shown as yours)"),
				"changes": map[string]any{"type": "array", "minItems": 1, "maxItems": 20, "items": obj([]string{"kind", "args", "why"}, map[string]any{
					"kind": map[string]any{"type": "string", "enum": wsPlanKinds,
						"description": "tile.create {template, name} — a new tile, your person's (name: \"Dice\" or a path, apps/dice); " +
							"agent.start {tile, goal, done_when, leave_alone?, check_by?, known?} or {tile, template: \"mcp-tool\", tool: {name, arguments, result}} — a tile agent with that brief (tile: an existing tile, or one this plan creates; tiles: [{tile, why}] in its place for ONE change that has to fit in several tiles at once — one tile agent on all of them, never one each that have to agree; harness, model and mode normally left out — xbin uses your person's own choice; one they named is what the review runs (a model if offered, a mode after theirs)); " +
							"binding.set {component, slot, provider, provides?} — provider a tile's path, or xbin:llm for the workspace's LLM connector; a slot the tile's agent is still to add (a tile this plan creates, or one it starts a tile agent in) is bound in this same plan after that start — xbin adds its declaration to the brief, and a second plan is only for what the tile turned out to need beyond what was approved; provides {service, role?} only when the provider is a tile this plan's own tile agent is still to build too: what it is to provide (role reader if left out) — the line goes after both starts, waits for both ends, and xbin adds to each brief what to declare; access.set {tile, user, level} — one person's own level on a tile (user: their account id — account_lookup — or the name your person gave; level none, read, write or terminal: terminal starts unticked); builtin.update {id} — a builtin's update as updates lists it, only the id (an admin's line; xbin applies it only where it merges cleanly, else files it as a proposal on the tile); agent.start {tile, template: \"update\"} — a tile's agent on xbin's brief for its update; " +
							"tile.import {source, name?, follow?} — a new tile whose code is a git repository's, kept up to date by xbin (source as your person gave it: github.com/acme/tiles/calendar, @v1.2.0 pins a tag; repo_look first when you can read the web): xbin's line says it runs that repository's code (CODE:), and a line of its own — what uses the new tile is planned once it is there; " +
							"tile.disable {tile} — switch a tile off: its backend stops and it leaves the tile listing, its terminals stay (its managers or an admin turn it back on); tile.delete {tile} — delete it: held 7 days, restorable until then, then wiped. Both only when your person asked for exactly that, never as a fix; xbin writes what goes with it (what uses it, who loses access) and your person approves it by typing the tile's path. At most one tile.delete a plan, never a tile the plan makes; " +
							"screen.new {name, layout, for?: \"me\" (default) | \"org:<id>\" | \"everyone\" (the workspace default), phone?: true, mode?: \"tiled\" (default) | \"doc\" | \"fixed\" | \"canvas\", icon?: an emoji} — a new screen; screen.layout {screen, layout} — which tiles are on a screen and how, sent whole: start from screens {screen} and change only what was asked; screen.set {screen, name?, icon?, mode?}; screen: its ref as screens lists it. " +
							"A web layout: a tile's path, {\"tile\": path, \"size\": n} (relative to its siblings), {\"row\": […]} side by side, {\"col\": […]} one above the other — a tile beside two stacked: {\"row\": [\"apps/crm\", {\"col\": [\"apps/mail\", \"apps/notes\"]}]}; only Tiled reads rows and sizes, other modes take the tiles in reading order. " +
							"A phone layout: its cards in order, span of the phone's 4 columns, rows 1–8 or \"auto\" — three cards, the first large: [{\"tile\": \"apps/a\", \"span\": 4, \"rows\": 4}, \"apps/b\", \"apps/c\"]; " +
							"import.update {tile, to?} — an imported tile's update (updates and import_check say what waits); import.settings {tile, mode?: \"auto\"|\"notify\", wait?: \"24h\", follow?, hold?: true|false} — how it is updated; import.attach {tile, source, follow?} — a tile that exists follows a repository from then on (its code moved into one; xbin's line says CODE: too); import.detach {tile} — it stops following, keeping what it runs; and admin_propose's other kinds. " +
							"A tile you have built that must call another tile's http interface gets it through a slot: ask its tile agent for an http interface slot and bind it to that tile (binding.set) in the same plan — the binding is the call grant. grant.add {from, target, role} only for a target that provides no interface: an admin's line of a later plan (tile_status says when a use is pending)"},
					"args": map[string]any{"type": "object", "description": "the kind's arguments"},
					"why":  strProp("the reason for this one line, in plain words (shown as yours)"),
				})},
				"replaces": strProp("only to CHANGE a plan of yours that still waits for your person's review (they asked for it otherwise: a line dropped, another brief): its request number. Propose the whole plan as it should now be (its file, changed with file_edit) — xbin withdraws the old one in this same step, and they review only the new one"),
				"dry_run":  wsDryProp(),
			})}},
			Run: wsTool(wsPlanFrom(wsReplacing(true, wsScreensOff(wsPlanProposeTool))))},
	}
}

// wsPlanMeta is what a plan's request row keeps beside xbind's id: the
// tile each agent.start line names, for the tile agents it starts.
type wsPlanMeta struct {
	Plan   bool           `json:"plan"`
	Starts map[int]string `json:"starts,omitempty"` // line → tile
	// StartTiles: of a start on several, every tile (Starts has the first)
	StartTiles map[int][]string `json:"startTiles,omitempty"`
	Creates    []string         `json:"creates,omitempty"` // the tiles it creates
	Lines      []wsPlanLine     `json:"lines,omitempty"`   // each line's outcome, once the plan is decided
	// Templates: the templates its tile.create lines name, by id, with
	// their titles as xbind listed them when it was proposed (the card's
	// row names a template by its title, D337).
	Templates map[string]string `json:"templates,omitempty"`
}

// wsPlanLine is one line of a decided plan as the conversation's card
// keeps it: xbind's sentence and what came of it. xbin's review closes
// itself after an Apply in which nothing failed, so this is where the
// outcome stays. Every string is xbind's (the agent's own words about a
// line are not kept here) and cut to a line.
type wsPlanLine struct {
	N          int    `json:"n"`
	Kind       string `json:"kind"`
	Line       string `json:"line"`
	Result     string `json:"result,omitempty"`
	Error      string `json:"error,omitempty"`
	NeedsAdmin bool   `json:"needsAdmin,omitempty"`
	Blocked    bool   `json:"blocked,omitempty"`
	// Waits: what a waiting line waits for, in xbind's terms ("apps/dice to
	// provide mcp", "apps/bot to declare its crm slot" — D279), and until
	// when (ms).
	Waits   string `json:"waits,omitempty"`
	UntilMs int64  `json:"untilMs,omitempty"`
	// Picked: the person changed the line's provider on xbin's review
	// (D280) — Line is the binding as applied; the card says so.
	Picked bool `json:"picked,omitempty"`
	// The parts the card draws the line's row from (D337), each of xbind's
	// record and never read out of its sentence. Args: the line's arguments
	// as xbind keeps them, only the names a row draws (wsLineArgKeys) — never
	// a brief. Start: what an agent.start line started on, as xbind resolved
	// it. TemplateName: a tile.create line's template as xbind listed it
	// when the plan was proposed. Role and Held: a line that waits — the role
	// it binds, and xbind's sentence while what the tile declares isn't what
	// was approved. A line without them (an older record, a kind the card
	// draws no row for) is drawn as its sentence.
	Args         map[string]any   `json:"args,omitempty"`
	Start        *wsPlanLineStart `json:"start,omitempty"`
	TemplateName string           `json:"templateName,omitempty"`
	Role         string           `json:"role,omitempty"`
	Held         string           `json:"held,omitempty"`
}

// wsPlanLineStart is what an agent.start line starts on, from xbind's
// `start`: the coding agent (its id and name), the mode ("" — its own
// default), whether that mode asks before acting, the model.
type wsPlanLineStart struct {
	Provider     string `json:"provider,omitempty"`
	ProviderName string `json:"providerName,omitempty"`
	Mode         string `json:"mode,omitempty"`
	Asks         *bool  `json:"asks,omitempty"`
	Model        string `json:"model,omitempty"`
	// Tiles: every tile of a start on several, the first first
	Tiles []string `json:"tiles,omitempty"`
}

// wsLineArgKeys are the arguments of a line a card's row draws: a
// creation's template, path and owner; a start's tile and what it named; a
// binding's component, slot, providers and route; a screen line's screen,
// name, whose and kind (D362 — its layout is xbind's sentence).
var wsLineArgKeys = []string{"template", "path", "owner", "tile", "harness", "mode", "component", "slot", "provider", "providers", "host", "zone", "listen", "add",
	"screen", "name", "for", "phone", "icon"}

// wsLineArgs is the part of xbind's args for a line that its row draws: a
// string up to 200 bytes, a flag, a list of up to 32 such strings — a
// longer one is left out, never cut (the row then shows the sentence).
func wsLineArgs(raw json.RawMessage) map[string]any {
	var in map[string]any
	if json.Unmarshal(raw, &in) != nil {
		return nil
	}
	out := map[string]any{}
	short := func(v any) (string, bool) { s, ok := v.(string); return s, ok && len(s) <= 200 }
	for _, k := range wsLineArgKeys {
		switch v := in[k].(type) {
		case string:
			if s, ok := short(v); ok {
				out[k] = s
			}
		case bool:
			out[k] = v
		case []any:
			if len(v) > 32 {
				continue
			}
			list := make([]string, 0, len(v))
			for _, x := range v {
				if s, ok := short(x); ok {
					list = append(list, s)
				}
			}
			if len(list) == len(v) {
				out[k] = list
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// wsLineStart is an agent.start line's xbind `start`, as its row draws it
// (nil: xbind sent none — the line is an admin's, blocked, or older).
func wsLineStart(raw json.RawMessage) *wsPlanLineStart {
	var s wsPlanLineStart
	var all struct {
		Tiles []struct{ Tile string }
	}
	_ = json.Unmarshal(raw, &all)
	// (xbind's start has a row a tile; the card's, their names)
	if len(raw) == 0 || json.Unmarshal(wsWithoutKey(raw, "tiles"), &s) != nil || s.Provider == "" && s.ProviderName == "" {
		return nil
	}
	for _, t := range all.Tiles {
		s.Tiles = append(s.Tiles, t.Tile)
	}
	s.Provider, s.ProviderName, s.Mode, s.Model = clip(s.Provider, 100), clip(s.ProviderName, 100), clip(s.Mode, 100), clip(s.Model, 200)
	return &s
}

// wsPlanHasWaiting: a line of the decided plan still waits for xbind.
func wsPlanHasWaiting(cs wsChangeSet) bool {
	for _, it := range cs.Items {
		if it.Result == "waiting" {
			return true
		}
	}
	return false
}

// wsPlanWaited is what the conversation is told when a plan's waiting
// lines have all been applied by xbind, or ended (r: the plan's request).
func wsPlanWaited(r *wsReq, cs wsChangeSet) string {
	var meta wsPlanMeta
	_ = json.Unmarshal(r.Body, &meta)
	var b strings.Builder
	applied := false
	for _, l := range meta.Lines {
		if l.Waits == "" {
			continue
		}
		switch l.Result {
		case "applied":
			applied = true
			fmt.Fprintf(&b, "Line %d of the plan, which waited for %s, was applied by xbin now: %s.\n", l.N, l.Waits, wsPlain(l.Line))
		default:
			fmt.Fprintf(&b, "Line %d of the plan, which waited for %s, was NOT applied — %s", l.N, l.Waits, wsResultWords(l.Result))
			if l.Error != "" {
				fmt.Fprintf(&b, " (xbin said: %s)", wsPlain(l.Error))
			}
			b.WriteString(". Say so, and what it means for the outcome; propose it again if it is still wanted.\n")
		}
	}
	if applied {
		b.WriteString("Check the hook-up yourself before you say the outcome is reached (for an assistant's tool: a read of the assistant's GET /tools names it), and say what you checked and what you could not.")
	}
	return strings.TrimRight(b.String(), "\n")
}

// wsPlanLines keeps a decided plan's lines with its request row.
func (ag *Agent) wsPlanLines(r *wsReq, cs wsChangeSet) {
	var meta wsPlanMeta
	if json.Unmarshal(r.Body, &meta) != nil || !meta.Plan {
		return
	}
	meta.Lines = meta.Lines[:0]
	for _, it := range cs.Items {
		l := wsPlanLine{N: it.N, Kind: it.Kind, Line: clip(it.Line, 300), Result: it.Result, Error: clip(it.Error, 300),
			NeedsAdmin: it.NeedsAdmin, Blocked: it.Blocked != "", Picked: it.Picked, Args: wsLineArgs(it.Args)}
		if it.Kind == "agent.start" {
			l.Start = wsLineStart(it.Start)
		}
		if id, _ := l.Args["template"].(string); it.Kind == "tile.create" && id != "" {
			l.TemplateName = clip(meta.Templates[id], 100)
		}
		if it.Wait != nil {
			l.Waits = clip(wsWaitsFor(*it.Wait), 200)
			if !it.Wait.Until.IsZero() {
				l.UntilMs = it.Wait.Until.UnixMilli()
			}
			l.Role, l.Held = clip(it.Wait.Role, 40), clip(it.Wait.Held, 300)
		}
		meta.Lines = append(meta.Lines, l)
	}
	body, err := json.Marshal(meta)
	if err != nil {
		return
	}
	if _, err := ag.db.q.Exec(`UPDATE ws_requests SET body=? WHERE id=?`, body, r.ID); err == nil {
		r.Body = body
	}
}

// wsWaitsFor is what a waiting line waits for, as the conversation and its
// card say it: "apps/dice to provide mcp", for a slot wait (D279) "apps/bot
// to declare its crm slot", for a both-ends wait (D336) "apps/bot to
// declare its crm slot and apps/crm to provide crm".
func wsWaitsFor(w xbin.ChangeSetWait) string {
	switch w.On {
	case "slot":
		return w.Component + " to declare its " + w.Slot + " slot"
	case "both":
		return w.Component + " to declare its " + w.Slot + " slot and " + w.Tile + " to provide " + w.Service
	}
	return w.Tile + " to provide " + w.Service
}

// wsPlanCovers is the open plan of run that already holds this step — a
// creation at path, or a start in tile, or on tiles all of which one line of
// it starts a tile agent on — or nil. A step of a plan that
// waits for its person is not filed again as a single request: that is the
// chain of sheets the plan is there to replace.
func (ag *Agent) wsPlanCovers(run int64, create string, start ...string) *wsReq {
	for _, r := range ag.db.wsReqs(`WHERE run_id=? AND kind=? AND state IN ('proposed','applying') ORDER BY id`, run, wsReqChangeSet) {
		var meta wsPlanMeta
		if json.Unmarshal(r.Body, &meta) != nil || !meta.Plan {
			continue
		}
		if create != "" && hasStr(meta.Creates, create) {
			return r
		}
		for _, on := range meta.starts() {
			if len(start) > 0 && start[0] != "" && !slices.ContainsFunc(start, func(t string) bool { return !slices.Contains(on, t) }) {
				return r
			}
		}
	}
	return nil
}

// wsPlanWaits is what a single request for a step of an open plan answers.
func wsPlanWaits(r *wsReq) string {
	return fmt.Sprintf("That step is a line of the plan you proposed (request %d, %s), which waits for your person's review. Nothing was filed: one plan, one review — don't file its steps one by one. "+
		"You are told their decision as a workspace update; until then end your turn with one line saying the plan waits for them.", r.ID, r.Title)
}

// wsPlanStart turns an agent.start line's arguments — a brief's fields —
// into what xbind is sent: the tile and the brief as the tile agent is
// told it. made: the tiles earlier lines of this plan create.
func wsPlanStart(ctx context.Context, ag *Agent, s *wsSession, args map[string]any, made map[string]string) (map[string]any, []string, error) {
	var a struct {
		Tile       string          `json:"tile"`
		Tiles      []wsNeed        `json:"tiles"` // several, in place of tile (ws_several.go)
		Goal       string          `json:"goal"`
		DoneWhen   string          `json:"done_when"`
		LeaveAlone string          `json:"leave_alone"`
		CheckBy    string          `json:"check_by"`
		Known      string          `json:"known"`
		Template   string          `json:"template"`
		Tool       *wsBriefToolAsk `json:"tool"`
		Harness    string          `json:"harness"` // only what the person named: xbind resolves it otherwise
		Mode       string          `json:"mode"`    // the same: a suggestion the line shows (D251), never a bypass one
		Model      string          `json:"model"`   // the same: the line runs it where its coding agent offers it (D380)
	}
	if err := coordArgs(args, &a); err != nil {
		return nil, nil, err
	}
	if len(a.Tiles) > 0 && a.Template != "" {
		return nil, nil, errors.New("template: for one tile — a brief on several says its work itself")
	}
	f := wsBriefFields{Goal: a.Goal, DoneWhen: a.DoneWhen, LeaveAlone: a.LeaveAlone, CheckBy: a.CheckBy, Known: a.Known}
	named := false                           // xbind's own brief: the line names it, and xbind writes the text (D248 review, finding 7)
	if a.Template == wsBriefTemplateUpdate { // xbind's brief for the tile's update, word for word (ws_tools_updates.go)
		t, err := wsFindTile(ctx, ag, s, a.Tile)
		if err != nil {
			return nil, nil, err
		}
		if f, err = wsUpdateBriefFor(ctx, ag, s, t.Path); err != nil {
			return nil, nil, err
		}
		a.Template, a.Tool, named = "", nil, true
	}
	if err := wsApplyBriefTemplate(a.Template, a.Tool, &f); err != nil {
		return nil, nil, err
	}
	var newTiles []string // those an earlier line of this plan makes
	find := wsTileFinder(ctx, ag, s)
	tile, tiles, err := wsBriefTiles(a.Tile, a.Tiles, func(name string) (string, error) {
		name = strings.Trim(strings.TrimSpace(name), "/")
		if p, ok := made[strings.ToLower(name)]; ok {
			newTiles = append(newTiles, p)
			return p, nil
		}
		t, err := find(name)
		if err != nil {
			return "", fmt.Errorf("%w — or name the path of a tile an earlier tile.create line of this plan makes", err)
		}
		return t.Path, nil
	})
	if err != nil {
		return nil, nil, err
	}
	f.Goal, f.DoneWhen = strings.TrimSpace(f.Goal), strings.TrimSpace(f.DoneWhen)
	switch {
	case f.Goal == "":
		return nil, nil, errors.New("goal: the outcome wanted")
	case f.DoneWhen == "":
		return nil, nil, errors.New("done_when: what is true when it is done — something that can be checked")
	}
	for _, v := range []string{f.Goal, f.DoneWhen, f.LeaveAlone, f.CheckBy, f.Known} {
		if len(v) > wsBriefField {
			return nil, nil, fmt.Errorf("a field of a brief holds at most %d characters", wsBriefField)
		}
	}
	b := &wsBrief{Tile: tile, Tiles: tiles, Goal: f.Goal, DoneWhen: f.DoneWhen, LeaveAlone: strings.TrimSpace(f.LeaveAlone), CheckBy: strings.TrimSpace(f.CheckBy), Known: strings.TrimSpace(f.Known)}
	line := map[string]any{"tile": tile, "brief": wsBriefText(b, s.Owner)}
	if on, reasons := wsStartTiles(b); on != nil {
		line["tiles"], line["reasons"] = on, reasons
	}
	if len(newTiles) > 0 { // a tile this plan makes: its agent has its icon drawn (D369), before xbin's standing lines
		icon := wsIconParagraph
		if b.several() {
			icon = "New here: " + strings.Join(newTiles, ", ") + ". " + icon
		}
		line["brief"] = wsWithSlots(wsBriefText(b, s.Owner), icon)
	}
	if named {
		line["brief"] = map[string]string{"template": wsBriefTemplateUpdate}
	}
	if h := strings.TrimSpace(a.Harness); h != "" {
		line["harness"] = h
	}
	if m := strings.TrimSpace(a.Mode); m != "" {
		line["mode"] = m
	}
	if m := strings.TrimSpace(a.Model); m != "" {
		line["model"] = m
	}
	return line, b.all(), nil
}

func wsPlanProposeTool(ctx context.Context, ag *Agent, s *wsSession, c coordCall) (string, error) {
	var a struct {
		Title   string `json:"title"`
		Changes []struct {
			Kind string         `json:"kind"`
			Args map[string]any `json:"args"`
			Why  string         `json:"why"`
		} `json:"changes"`
		DryRun bool `json:"dry_run"`
	}
	if err := coordArgs(c.Args, &a); err != nil {
		return "", err
	}
	a.Title = strings.TrimSpace(a.Title)
	switch {
	case a.Title == "":
		return "", errors.New("title: what the plan is for")
	case len(a.Changes) == 0 || len(a.Changes) > 20:
		return "", errors.New("changes: one to twenty")
	}
	var tpls []wsTemplate
	var scm *wsMap               // the map, read once for a plan's screen lines (ws_screens.go)
	made := map[string]string{}  // a created tile's name and path (lower case) → its path
	imported := map[string]int{} // an imported tile's path → its line: no later line may name it (wsImportFirst)
	meta := wsPlanMeta{Plan: true, Starts: map[int]string{}}
	items := make([]xbin.Change, 0, len(a.Changes))
	briefs := map[int]string{} // the briefs a template (or this backend, D279) wrote, as the tile agents will be told them
	for i, ch := range a.Changes {
		n := i + 1
		switch {
		case !hasStr(wsPlanKinds, ch.Kind):
			return "", fmt.Errorf("line %d: no kind %q — a plan's line is one of %s", n, clip(ch.Kind, 40), strings.Join(wsPlanKinds, ", "))
		case strings.TrimSpace(ch.Why) == "":
			return "", fmt.Errorf("line %d has no \"why\": add the reason for this change, in plain words (your person reads it on the review)", n)
		}
		if err := wsImportFirst(n, ch.Kind, ch.Args, made, imported); err != nil {
			return "", err
		}
		args := any(ch.Args)
		switch ch.Kind {
		case "tile.import":
			line, path, err := wsTileImportArgs(ch.Args)
			if err != nil {
				return "", fmt.Errorf("line %d: %w", n, err)
			}
			if name := strings.TrimSpace(orStr(str(ch.Args["name"]), str(ch.Args["path"]))); name != "" {
				made[strings.ToLower(strings.Trim(name, "/"))] = path
			}
			made[strings.ToLower(path)], imported[path] = path, n
			meta.Creates = append(meta.Creates, path)
			args = line
		case "import.update", "import.settings", "import.attach", "import.detach":
			line, err := wsImportChangeArgs(ctx, ag, s, ch.Kind, ch.Args)
			if err != nil {
				return "", fmt.Errorf("line %d: %w", n, err)
			}
			args = line
		case "tile.create":
			if tpls == nil {
				if err := ag.wsWith(ctx, s, func(sid string) (err error) { tpls, err = wsX.Templates(ctx, sid); return }); err != nil {
					return "", err
				}
			}
			id, name := strings.TrimSpace(str(ch.Args["template"])), strings.TrimSpace(orStr(str(ch.Args["name"]), str(ch.Args["path"])))
			known := false
			var list []string
			for _, t := range tpls {
				if t.ID == id {
					known = true
					if t.Name != "" { // its title as xbind lists it: the card's row names it so (D337)
						if meta.Templates == nil {
							meta.Templates = map[string]string{}
						}
						meta.Templates[id] = clip(t.Name, 100)
					}
				}
				list = append(list, t.ID)
			}
			switch {
			case !known:
				return "", fmt.Errorf("line %d: there is no template %q (templates: %s)", n, clip(id, 80), strings.Join(list, ", "))
			case name == "":
				return "", fmt.Errorf("line %d: name — what the new tile is called (Dice), or its path (apps/dice)", n)
			}
			path := strings.Trim(name, "/")
			if !strings.Contains(name, "/") {
				path = "apps/" + strings.Trim(wsSlugBad.ReplaceAllString(strings.ToLower(name), "-"), "-")
			}
			made[strings.ToLower(name)], made[strings.ToLower(path)] = path, path
			meta.Creates = append(meta.Creates, path)
			line := map[string]any{"template": id, "path": path}
			if o := strings.TrimSpace(str(ch.Args["owner"])); o != "" {
				line["owner"] = o
			}
			args = line
		case "access.set":
			line, err := wsAccessArgs(ctx, ag, s, ch.Args)
			if err != nil {
				return "", fmt.Errorf("line %d: %w", n, err)
			}
			args = line
		case "builtin.update":
			line, err := wsBuiltinArgs(ch.Args)
			if err != nil {
				return "", fmt.Errorf("line %d: %w", n, err)
			}
			args = line
		case "screen.new", "screen.layout", "screen.set":
			if scm == nil {
				var m wsMap
				if err := ag.wsWith(ctx, s, func(sid string) (err error) { m, err = wsX.Map(ctx, sid); return }); err != nil {
					return "", err
				}
				scm = &m
			}
			args = wsScreenArgs(ch.Args, scm, made)
		case "agent.start":
			line, on, err := wsPlanStart(ctx, ag, s, ch.Args, made)
			if err != nil {
				return "", fmt.Errorf("line %d: %w", n, err)
			}
			args, meta.Starts[n] = line, on[0]
			if len(on) > 1 {
				if meta.StartTiles == nil {
					meta.StartTiles = map[int][]string{}
				}
				meta.StartTiles[n] = on
			}
			switch {
			case strings.TrimSpace(str(ch.Args["template"])) != "": // a brief it did not write itself: shown to it, below
				briefs[n] = fmt.Sprintf("Line %d's brief, as the template wrote it — what its tile agent is told first, and what your person reads (and may edit) on the review:\n%s\n", n, wsBriefShown(str(line["brief"]), wsIconFor(line)))
			case wsIconFor(line) != "":
				briefs[n] = fmt.Sprintf("Line %d's brief, with xbin's paragraph on the new tile's icon added before its standing lines — what its tile agent is told first, and what your person reads (and may edit) on the review:\n%s\n", n, wsBriefShown(str(line["brief"]), wsIconParagraph))
			}
		default:
			// a tile this plan creates may be named by the name it was given
			for _, k := range []string{"component", "provider", "from", "target", "tile"} {
				if v, ok := ch.Args[k].(string); ok {
					if p, ok := made[strings.ToLower(strings.TrimSpace(v))]; ok {
						ch.Args[k] = p
					}
				}
			}
		}
		items = append(items, xbin.Change{Kind: ch.Kind, Args: args, Why: clip(strings.TrimSpace(ch.Why), 400)})
	}
	if a.DryRun {
		plain := fmt.Sprintf("This would propose %d change(s) to your person as one plan. Nothing would be applied: xbin describes each line, they tick what to apply, and xbin applies those in order as them — the lines that take an admin's rights only for an admin, who ticks them there themselves. Nothing was proposed.", len(items))
		// xbind describes it without proposing it: the lines as its person would see them, and which of them
		// xbind could not apply — so a plan with a dead line is mended before it is in front of anyone
		var cs wsChangeSet
		if err := ag.wsWith(ctx, s, func(sid string) (err error) { cs, err = wsX.DescribePlan(ctx, sid, a.Title, items); return }); err != nil {
			if errors.Is(err, errWsUnavailable) {
				return plain, nil
			}
			if wsLimitRefused(err, nil) {
				return wsPlanLimitWords, nil
			}
			return "", err
		}
		cs.ID, cs.State = "(not proposed)", "a dry run"
		wsSessFileBlocked(ctx, wsPlanBlocked(cs)) // (its file's sentence then says to mend it, ws_tools_files.go)
		return "As xbin would describe it — " + wsChangeSetText(cs) + "\n" + wsBriefsText(briefs) + wsPlanNotes(cs) + plain, nil
	}
	if e := projEng(); e != nil && e.halted() {
		return "", errWsPlanHalted
	}
	// xbind's dry run first (D279): which lines bind a slot a tile agent is still to declare — that tile's brief then
	// says exactly what to declare —, and whether a line is dead: such a plan is not put in front of anyone
	dry, slots, err := ag.wsPlanSlots(ctx, s, a.Title, items, meta.starts())
	if wsLimitRefused(err, nil) { // a start line would meet the person's session limit: said before anyone reviews it (D329)
		return wsPlanLimitWords, nil
	}
	if err != nil {
		return "", err
	}
	if dry != nil && wsPlanBlocked(*dry) {
		plain := fmt.Sprintf("This would propose %d change(s) to your person as one plan, but xbin can't apply a line of it as it stands: nothing was proposed. Mend or drop that line and propose the plan again.", len(items))
		if u := wsFileUseIn(ctx); u != nil && u.f != nil { // its file's sentence says how
			plain = strings.TrimSuffix(plain, " Mend or drop that line and propose the plan again.")
			wsSessFileBlocked(ctx, true)
		}
		dry.ID, dry.State = "(not proposed)", "a dry run"
		return "As xbin would describe it — " + wsChangeSetText(*dry) + "\n" + wsBriefsText(briefs) + wsPlanNotes(*dry) + plain, nil
	}
	for n, para := range slots {
		args, _ := items[n-1].Args.(map[string]any)
		briefs[n] = fmt.Sprintf("Line %d's brief, with the slots this plan binds ahead added by xbin before its standing lines (and what its tile is to provide, for a line that waits for both ends) — what its tile agent is told first, and what your person reads (and may edit) on the review:\n%s\n", n, wsBriefShown(str(args["brief"]), para))
	}
	var cs wsChangeSet
	pctx, rp := ctx, wsReplaceFrom(ctx) // a plan's change replaces the whole plan, in one step (D265)
	if rp != nil {
		pctx = wsReplacingRef(ctx, rp.old.Ref)
	}
	if err := ag.wsWith(pctx, s, func(sid string) (err error) { cs, err = wsX.ProposePlan(pctx, sid, a.Title, items); return }); err != nil {
		if wsLimitRefused(err, nil) {
			return wsPlanLimitWords, nil
		}
		return "", err
	}
	body, _ := json.Marshal(meta)
	row := &wsReq{Run: s.Run, Kind: wsReqChangeSet, Ref: cs.ID, CallID: toolCallOf(ctx), Body: body,
		Title: fmt.Sprintf("a plan of %d change(s): %s", len(cs.Items), a.Title), State: "proposed", Announce: cs.AnnounceBy != ""} // held until this turn ends (D383)
	if rp != nil {
		row.Replaces = rp.old.ID
	}
	_ = ag.db.wsAddReq(row)
	tail := fmt.Sprintf("It is request %d: to change it, propose the plan as it should be with replaces: %d.", row.ID, row.ID)
	if said := ag.wsSessFileRequested(ctx, s, row.ID); said != "" { // its file held for it before what it replaces goes (D379)
		tail = said
	}
	if rp != nil {
		_ = ag.wsReplaced(ctx, s, rp, row, true)
	}
	wsArmPoll()
	ag.wsChanged(s.Run, "request")
	return wsChangeSetText(cs) + "\n" + wsBriefsText(briefs) + wsPlanNotes(cs) + "Proposed as one plan; nothing is applied. Your person reviews it in xbin, " + wsWaitsWhere + " (the lines above are xbin's, and what they see), and applies what they tick, in order. " +
		"Their decision reaches you as a workspace update — don't wait for it here, and don't file any of these steps again as single requests. " + tail, nil
}

// wsPlanLimitWords is what a plan whose start line would meet the person's
// session limit tells the model: nothing was proposed, and what frees a
// slot first (D321, D329) — so its person reviews the plan once.
const wsPlanLimitWords = "Not proposed: a tile agent this plan starts can't start now, because " + wsLimitWords + ". Then propose the plan again."

// wsBriefsText is the briefs the model is shown, in line order.
func wsBriefsText(briefs map[int]string) string {
	lines := make([]int, 0, len(briefs))
	for n := range briefs {
		lines = append(lines, n)
	}
	sort.Ints(lines)
	var b strings.Builder
	for _, n := range lines {
		b.WriteString(briefs[n])
	}
	return b.String()
}

// wsPlanNotes says what is special about a proposed plan's lines: which
// can't be applied, which are an admin's, which wait for one.
func wsPlanNotes(cs wsChangeSet) string {
	var blocked, admin, needs []string
	waiting := ""
	for _, it := range cs.Items {
		n := fmt.Sprint(it.N)
		if it.Later != "" {
			// (xbind's words say what to do: mend the line — "say on this line what … is to provide", D336 — or propose it later)
			waiting += fmt.Sprintf("Line %s can't be part of this plan as it stands — xbin says: %s. Do what xbin says: mend that line, or leave it out now and, when the tile agent has reported and you have checked the tile, propose that one line as a plan of its own. ", n, wsPlain(it.Later))
		}
		switch {
		case it.Wait != nil && it.Blocked == "" && it.Wait.On == "both":
			waiting += fmt.Sprintf("Line %s waits by design: your person approves it on the review, and xbin applies it by itself once %s declares its %s slot and %s provides %s for the role %s — xbin adds to the briefs of the starts in both tiles exactly what to declare (when the plan is filed). ", n, it.Wait.Component, it.Wait.Slot, it.Wait.Tile, it.Wait.Service, orStr(it.Wait.Role, "reader"))
		case it.Wait != nil && it.Blocked == "" && it.Wait.On == "slot":
			waiting += fmt.Sprintf("Line %s waits by design: your person approves it on the review, and xbin applies it by itself once %s declares its %s slot — xbin adds to the brief of the start in %s exactly what to declare (when the plan is filed). ", n, it.Wait.Component, it.Wait.Slot, it.Wait.Component)
		case it.Wait != nil && it.Blocked == "":
			waiting += fmt.Sprintf("Line %s waits by design: your person approves it on the review, and xbin applies it by itself once %s provides %s — which the tile agent of an earlier line writes (the brief template \"mcp-tool\" tells it to). ", n, it.Wait.Tile, it.Wait.Service)
		}
		switch {
		case it.Blocked != "":
			blocked = append(blocked, n)
		case it.NeedsAdmin:
			needs = append(needs, n)
		case it.Admin:
			admin = append(admin, n)
		}
	}
	out := waiting
	var imports []string
	for _, it := range cs.Items {
		if (it.Kind == "tile.import" || it.Kind == "import.attach") && it.Blocked == "" {
			imports = append(imports, fmt.Sprint(it.N))
		}
	}
	if len(imports) > 0 { // D291: outside code the agent chose — said on the line; it starts ticked like any line (D294)
		out += "Line " + strings.Join(imports, ", ") + " imports a repository's code: xbin says so on the line, which starts ticked — applying the plan imports it, and your person can untick it. Tell them in one line which repository it is, and that the tile runs its code — and its later versions, unless it is pinned. "
	}
	for _, it := range cs.Items {
		if wsDangerKind(it.Kind) && it.Blocked == "" && it.Result == "" { // D353: never preticked, its path typed — and the facts are xbind's, on the review
			out += fmt.Sprintf("Line %d %s a tile: it starts unticked, and your person approves it only on xbin's red review, by typing the tile's path — nothing else approves it. xbin lists there what goes with it; say in one line why, and don't press. ",
				it.N, map[bool]string{true: "deletes", false: "switches off"}[it.Kind == "tile.delete"]) + wsDangerManages(it.Admin) // (ws_role.go)
		}
	}
	for _, it := range cs.Items {
		if it.Kind == "agent.start" && it.Blocked == "" {
			// (two real-model conversations read Codex's mode "read-only" as "it can't write", and warned their
			// person the work could not be done: the feedback run, 2026-11-17)
			out += "The mode named in a start line is the coding agent's own word for how it runs, not a limit on what it may change (Codex's \"read-only\" edits files and runs commands in its tile too); the line says whether it asks your person before it acts. "
			break
		}
	}
	out += wsScreenNotes(cs) // whose screen a line changes, and what xbin's notes on it mean (ws_screens.go)
	if len(blocked) > 0 {
		out += "xbin can't apply line " + strings.Join(blocked, ", ") + " as proposed (its reason is above): say so, or propose a plan without it. "
	}
	if len(admin) > 0 {
		out += "Line " + strings.Join(admin, ", ") + " takes an admin's rights: it starts unticked, your person ticks it on the review themselves and xbin asks them for a recent sign-in. Of such a line you are told only whether it was applied. "
	}
	if len(needs) > 0 {
		out += "Line " + strings.Join(needs, ", ") + " needs an admin, and your person is none: they can apply the rest and send that line to an admin from the review (\"Ask an admin\") — you can't ask for them. Tell them so in one line. "
	}
	return out
}

// wsPlanDecided is what a decided plan adds to its outcome: the tile
// agents it started become this conversation's to follow (r: the plan's
// request), and what still waits is said.
func (ag *Agent) wsPlanDecided(ctx context.Context, s *wsSession, r *wsReq, cs wsChangeSet) string {
	var meta wsPlanMeta
	_ = json.Unmarshal(r.Body, &meta)
	var b strings.Builder
	started, waits, failed := 0, 0, 0
	for _, it := range cs.Items {
		switch {
		case it.Result == "asked" || it.NeedsAdmin && it.Result == "":
			waits++
		case it.Result == "failed" || it.Result == "stale":
			failed++
		}
		if it.Kind != "agent.start" || it.Result != "applied" {
			continue
		}
		var out struct {
			Session string `json:"session"`
		}
		if json.Unmarshal(it.Out, &out) != nil || out.Session == "" {
			continue
		}
		var a wsAgent
		if err := ag.wsWith(ctx, s, func(sid string) (err error) { a, err = wsX.Agent(ctx, sid, out.Session); return }); err != nil {
			a = wsAgent{ID: out.Session, Tile: meta.Starts[it.N], Tiles: meta.StartTiles[it.N], Status: "starting", Asks: true, Mine: true}
		}
		row := ag.wsAddAgent(s, &wsReq{ID: r.ID, Run: r.Run, Tile: orStr(a.Tile, meta.Starts[it.N]), CallID: r.CallID}, a)
		started++
		fmt.Fprintf(&b, "\nLine %d started tile agent #%d %s (%s, %s) and it was told the brief. It is your person's session: only they answer its questions. You are told when it ends its turn, fails or asks them a question (a permission it asks them for doesn't wake you).",
			it.N, row.ID, row.where(), orStr(row.Harness, "coding agent"), map[bool]string{true: "asks before acting", false: "acts without asking"}[row.Asks])
	}
	for _, it := range cs.Items {
		b.WriteString(wsPickedWords(it))
	}
	for _, it := range cs.Items {
		switch {
		case it.Result == "waiting" && it.Wait != nil && it.Wait.On == "both":
			fmt.Fprintf(&b, "\nLine %d is approved and waits: xbin applies it by itself, as your person, once %s declares its %s slot and %s provides %s for the role %s — each end the tile agent's in that tile to write in its manifest (their briefs say exactly what). Once bound, %s can call %s as %s. Nothing is bound until then, either end declared any other way is not bound, and the line lapses in 24 hours. You are told when it is applied or ends; until then the outcome isn't reached — don't say it is.",
				it.N, it.Wait.Component, it.Wait.Slot, it.Wait.Tile, it.Wait.Service, orStr(it.Wait.Role, "reader"), it.Wait.Component, it.Wait.Tile, orStr(it.Wait.Role, "reader"))
		case it.Result == "waiting" && it.Wait != nil && it.Wait.On == "slot":
			fmt.Fprintf(&b, "\nLine %d is approved and waits: xbin applies it by itself, as your person, once %s declares its %s slot — an http slot in its manifest, which is the tile agent's to write (its brief says exactly what). Once bound, %s can call %s as %s. Nothing is bound until then, a slot declared any other way is not bound, and the line lapses in 24 hours. You are told when it is applied or ends; until then the outcome isn't reached — don't say it is.",
				it.N, it.Wait.Component, it.Wait.Slot, it.Wait.Component, it.Wait.Tile, orStr(it.Wait.Role, "reader"))
		case it.Result == "waiting" && it.Wait != nil:
			fmt.Fprintf(&b, "\nLine %d is approved and waits: xbin applies it by itself, as your person, once %s provides %s — an http interface for the role %s in its manifest, which is the tile agent's to write (its brief says so). Nothing is bound until then, a tile that declares anything else is not bound, and the line lapses in 24 hours. You are told when it is applied or ends; until then the outcome isn't reached — don't say it is.",
				it.N, it.Wait.Tile, it.Wait.Service, orStr(it.Wait.Role, "reader"))
		}
	}
	if failed > 0 {
		b.WriteString("\nA line failed, so the lines after it were skipped and the earlier ones stay. Say which, in xbin's words, and what you would propose instead — don't file the skipped steps as single requests.")
	}
	b.WriteString(wsDangerDeclined(cs)) // a plan that would have deleted or switched off a tile, turned down whole (ws_tools_danger.go)
	for _, it := range cs.Items {
		if it.Kind == "agent.start" && it.Result == "failed" && it.Cause == "limit" { // the limit was reached after it was proposed (D329)
			fmt.Fprintf(&b, "\nLine %d met your person's session limit: %s — then propose that line again.", it.N, wsLimitWords)
		}
	}
	if waits > 0 {
		b.WriteString("\nA line that needs an admin was not applied: your person can send it to an admin from the plan's review (\"Ask an admin\"); admin_changes shows where it stands. Until an admin applies it, what depends on it doesn't work — say so.")
	}
	if started > 0 {
		b.WriteString("\nThe work isn't done until the tile agent reports and you have checked: read its result against done-when, then verify what you can yourself (workspace_map, a tile's status, a read of its API) before you tell your person it is done — and say what you checked and what you didn't.")
	} else if failed == 0 && waits == 0 {
		b.WriteString("\nVerify what you can yourself (workspace_map, a tile's status, a read of its API) before you tell your person it is done.")
	}
	return b.String()
}

// wsPickedWords is what the decided plan's update says of a line whose
// provider the person changed on xbin's review (D280; "" for any other):
// what was applied, in xbind's words, and what the agent proposed — with
// what to do about a tile agent it told otherwise. A fact of the decision,
// never a request to act on beyond that.
func wsPickedWords(it xbin.ChangeSetItem) string {
	if !it.Picked || it.Result != "applied" && it.Result != "waiting" {
		return ""
	}
	var a struct {
		Provider  string   `json:"provider"`
		Providers []string `json:"providers"`
	}
	_ = json.Unmarshal(it.Proposed, &a)
	prov := a.Provider
	if prov == "" && len(a.Providers) == 1 {
		prov = a.Providers[0]
	}
	prov = clip(wsPlain(orStr(prov, "another tile")), 200)
	verb := "was applied with"
	if it.Result == "waiting" {
		verb = "waits, with"
	}
	return fmt.Sprintf("\nLine %d %s your person's change: %s — you proposed %s. If the tile agent was told about %s, tell it what its slot is bound to now.",
		it.N, verb, wsPlain(it.Line), prov, prov)
}
