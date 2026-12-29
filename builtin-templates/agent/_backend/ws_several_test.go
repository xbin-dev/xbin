package main

// covers ws_several.go — D441: a tile agent on several tiles, from the brief
// to the report, against the fake xbind.

import (
	"slices"
	"strings"
	"testing"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// orderFix is a session over a family: apps/orders, whose API apps/invoices
// and apps/stock call, and apps/shop.
func orderFix(t *testing.T) (*wsFix, *wsSession) {
	t.Helper()
	fx := newWsFix(t)
	fx.x.mu.Lock()
	for _, n := range []string{"orders", "stock", "shop", "labels"} {
		fx.x.addTile(wsTile{Path: "apps/" + n, Title: strings.ToUpper(n[:1]) + n[1:], Kind: "app", Status: "running", Agent: "full", Level: "terminal"})
	}
	fx.x.mu.Unlock()
	return fx, fx.main(t)
}

func needs(tiles ...string) []any {
	var out []any
	for _, t := range tiles {
		out = append(out, map[string]any{"tile": t, "why": "it uses the orders API: " + t})
	}
	return out
}

func briefOn(tiles []any, goal string) map[string]any {
	return map[string]any{"tiles": tiles, "goal": goal, "done_when": "each tile works with the new API"}
}

// allowOn is the person's Allow of start id with these tiles left ticked.
func (f *fakeXbin) allowOn(id string, c wsChosen, tiles ...string) {
	f.decideWith(id, c)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests[id].Tiles = tiles
	if len(tiles) < 2 {
		f.requests[id].Tiles = nil
	}
}

func TestWsSeveralBriefToReport(t *testing.T) {
	fx, s := orderFix(t)
	// asked by name or path, each once, with why; the first is where it starts
	for args, says := range map[string]map[string]any{
		"why Shop is needed":                      briefOn([]any{map[string]any{"tile": "Orders", "why": "it serves it"}, map[string]any{"tile": "Shop", "why": " "}}, "g"),
		"tiles[1]: no tile \"apps/nope\"":         briefOn(needs("apps/orders", "apps/nope"), "g"),
		"a brief on several says its work itself": {"tiles": needs("apps/orders", "apps/shop"), "template": "mcp-tool", "tool": map[string]any{"name": "x", "result": "y"}},
	} {
		if got := fx.tool(t, s, "tile_agent_brief", says); !strings.Contains(strings.ReplaceAll(got, "apps/shop is", "Shop is"), args) {
			t.Errorf("want %q: %s", args, got)
		}
	}
	got := fx.tool(t, s, "tile_agent_brief", briefOn(needs("Orders", "apps/invoices", "apps/stock", "apps/orders"), "Orders get a currency"))
	if !strings.Contains(got, "Brief 1 for 3 tiles (apps/orders, apps/invoices, apps/stock)") {
		t.Fatalf("the brief: %s", got)
	}
	b, err := fx.ag.db.wsBrief(s.Run, 1)
	if err != nil || b.Tile != "apps/orders" || !slices.Equal(b.all(), []string{"apps/orders", "apps/invoices", "apps/stock"}) {
		t.Fatalf("kept as %+v %v", b, err)
	}
	// what it is told: why each tile, a line a tile back — and nothing xbind tells it anyway
	text := wsBriefText(b, "alice")
	for _, want := range []string{"on 3 tiles at once", "- apps/stock: it uses the orders API: apps/stock\n", "answer with a line for each tile", "whether it is live"} {
		if !strings.Contains(text, want) {
			t.Errorf("the brief's text lacks %q:\n%s", want, text)
		}
	}
	for _, twice := range []string{"this tile", "tile_build", "writable", "AGENTS.md", "go live together"} {
		if strings.Contains(strings.TrimSuffix(text, xbin.BriefStandingSeveral), twice) {
			t.Errorf("the brief's text says %q, which xbind tells it or which is one tile's:\n%s", twice, text)
		}
	}
	if !strings.HasSuffix(text, "\n\n"+xbin.BriefStandingSeveral) || strings.Contains(xbin.BriefStandingSeveral, "this tile's") {
		t.Error("it doesn't end with xbin's standing lines for several tiles")
	}

	// somebody works on one of them: said, by xbind's rows and the person's open sessions
	fx.x.mu.Lock()
	fx.x.sess.busy = map[string]int{"apps/stock": 1}
	fx.x.sess.terms = append(fx.x.sess.terms, wsOpenSession{ID: "own1", Tile: "apps/invoices", Kind: "agent", Provider: "codex", By: "person", Status: "idle"})
	fx.x.mu.Unlock()
	got = fx.tool(t, s, "tile_agent_start", map[string]any{"brief": 1})
	if !strings.Contains(got, "your person's own session (codex, idle) on apps/invoices") || !strings.Contains(got, "Somebody else's coding agent works now in apps/stock.") {
		t.Fatalf("who works there: %s", got)
	}
	req := fx.x.pending(t)
	if a := req.startBody(); a.Tile != "apps/orders" || !slices.Equal(a.Tiles, []string{"apps/orders", "apps/invoices", "apps/stock"}) || a.Reasons["apps/stock"] == "" {
		t.Fatalf("filed: %+v", a)
	}
	row := fx.ag.db.wsReqs(`WHERE run_id=? AND kind='session'`, s.Run)[0]
	if !strings.Contains(row.Title, "on 3 tiles (apps/orders, apps/invoices, apps/stock)") || !slices.Equal(row.Tiles.list(), []string{"apps/orders", "apps/invoices", "apps/stock"}) {
		t.Fatalf("its row: %q %v", row.Title, row.Tiles.list())
	}

	// allowed without apps/stock: the agent is told so, and its row says where it is
	fx.x.allowOn(req.ID, wsChosen{Provider: "claude", Mode: "auto"}, "apps/orders", "apps/invoices")
	fx.notify(t)
	waitFor(t, "the start", func() bool { return len(fx.ag.db.wsAgents(`WHERE run_id=?`, s.Run)) == 1 })
	fx.settled(t)
	done, _ := fx.ag.db.wsReq(row.ID)
	if !strings.Contains(done.Outcome, "started on 2 tiles (apps/orders, apps/invoices)") || !strings.Contains(done.Outcome, "Your person took apps/stock out of it") || len(done.Tiles.list()) != 2 {
		t.Fatalf("told: %s", done.Outcome)
	}
	ag := fx.ag.db.wsAgents(`WHERE run_id=?`, s.Run)[0]
	if !slices.Equal(ag.Tiles.list(), []string{"apps/orders", "apps/invoices"}) {
		t.Fatalf("the tile agent's tiles: %v", ag.Tiles.list())
	}
	if got := fx.tool(t, s, "tile_agents", map[string]any{"tile": "apps/invoices"}); !strings.Contains(got, "Tile agent #1 on 2 tiles (apps/orders, apps/invoices)") {
		t.Errorf("on its second tile: %s", got)
	}
	if got := fx.tool(t, s, "sessions", map[string]any{"tile": "apps/invoices"}); !strings.Contains(got, "#1: ") || !strings.Contains(got, "on 2 tiles (apps/orders, apps/invoices)") {
		t.Errorf("the open sessions on its second tile: %s", got)
	}

	// its report: a line a tile with whether what changed runs, what xbind told it and what it did then
	fx.x.setAgent(ag.Session, func(a *wsAgent) { a.Status = "idle" })
	fx.x.mu.Lock()
	fx.x.reports[ag.Session] = wsAgentReport{Status: "end_turn", Before: "Currency is in both.", Told: "Your turn ended and what you changed went live, except in apps/invoices.\nmain.go:3: undefined: Money", Answer: "Mended the import.",
		Files: []wsFileStat{{Tile: "apps/invoices", Path: "backend/main.go", Add: 9, Del: 2}, {Tile: "apps/orders", Path: "backend/main.go", Add: 30, Del: 1}, {Tile: "apps/orders", Path: "API.md", Add: 4}}}
	fx.x.access.views = map[string]*wsTileView{"apps/invoices": {Saved: &wsTileSaved{State: "failed", Serves: true, Why: "build failed:\n# invoices/backend\nbackend/main.go:7: undefined: Rate\nmore"}}}
	fx.x.mu.Unlock()
	got = fx.tool(t, s, "tile_agent_result", map[string]any{"agent": "#1"})
	for _, want := range []string{"- apps/orders: 2 files (+34 −1), live\n", "- apps/invoices: 1 file (+9 −2), not live: it doesn't build: «backend/main.go:7: undefined: Rate»; the version before serves on\n", "- apps/invoices/backend/main.go (+9 −2)",
		"Currency is in both.", "Then xbin told it by itself", "Mended the import."} {
		if !strings.Contains(got, want) {
			t.Errorf("the result lacks %q:\n%s", want, got)
		}
	}
	fx.x.mu.Lock()
	fx.x.reports[ag.Session] = wsAgentReport{Status: "end_turn", Answer: "Done.", Files: []wsFileStat{{Tile: "apps/orders", Path: "API.md", Add: 1}}}
	fx.x.access.views = nil
	fx.x.mu.Unlock()
	if got = fx.tool(t, s, "tile_agent_result", map[string]any{"agent": "#1"}); !strings.Contains(got, "- nothing changed in apps/invoices\n") {
		t.Errorf("a tile nothing changed in is not said: %s", got)
	}
	// one tile by two names is one tile
	fx.tool(t, s, "tile_agent_brief", briefOn(needs("Shop", "apps/shop"), "One"))
	if b, err := fx.ag.db.wsBrief(s.Run, 2); err != nil || b.Tile != "apps/shop" || b.several() || strings.Contains(wsBriefText(b, "alice"), "at once") {
		t.Errorf("kept as %+v %v", b, err)
	}
}

// "Also invoices": the same tiles and more go to the tile agent that has
// them, which is then the same one, on more. A brief for one tile, or for
// others, never does; nor does one on several go to a tile agent on one.
func TestWsSeveralAlso(t *testing.T) {
	fx, s := orderFix(t)
	start := func(args map[string]any) wsAgentStart {
		t.Helper()
		out := fx.tool(t, s, "tile_agent_brief", args)
		n := toInt(strings.Fields(out[strings.Index(out, "Brief ")+6:])[0])
		if got := fx.tool(t, s, "tile_agent_start", map[string]any{"brief": n}); !strings.Contains(got, "ending") {
			t.Fatalf("the start: %s", got)
		}
		return fx.x.pending(t).startBody()
	}
	allow := func(c wsChosen, tiles ...string) *wsAgentRow {
		t.Helper()
		id := fx.x.pending(t).ID
		fx.x.allowOn(id, c, tiles...)
		fx.notify(t)
		waitFor(t, "the start", func() bool {
			r := fx.ag.db.wsReqs(`WHERE run_id=? AND ref=?`, s.Run, id)
			return len(r) == 1 && r[0].State == "used"
		})
		rows := fx.ag.db.wsAgents(`WHERE run_id=? ORDER BY id DESC`, s.Run)
		fx.x.setAgent(rows[0].Session, func(a *wsAgent) { a.Status = "idle" })
		fx.ag.wsReconcileSession(t.Context(), s, false)
		return rows[0]
	}
	claude := wsChosen{Provider: "claude", Mode: "auto"}
	first := start(briefOn(needs("apps/orders", "apps/stock"), "Currency"))
	if first.Continue != "" {
		t.Fatalf("nothing to continue: %+v", first)
	}
	row := allow(claude, "apps/orders", "apps/stock")

	// one tile of its two: not its follow-up
	if a := start(map[string]any{"tile": "apps/orders", "goal": "A typo", "done_when": "gone"}); a.Continue != "" {
		t.Fatalf("a brief for one tile goes to a tile agent on two: %+v", a)
	}
	one := allow(claude)
	// two tiles, one of which a tile agent on one tile has: not that one's
	if a := start(briefOn(needs("apps/orders", "apps/shop"), "Else")); a.Continue != "" {
		t.Fatalf("a brief on two goes to a tile agent on one, or on others: %+v", a)
	}
	allow(claude, "apps/orders", "apps/shop")
	fx.x.setAgent(one.Session, func(a *wsAgent) { a.Status = "ended" })

	// its tiles and another, whichever is named first
	a := start(briefOn(needs("apps/invoices", "apps/stock", "apps/orders"), "Invoices too"))
	if a.Continue != row.Session || a.Tile != "apps/orders" || len(a.Tiles) != 3 {
		t.Fatalf("also invoices: %+v (the tile agent is %s)", a, row.Session)
	}
	fx.x.mu.Lock()
	fx.x.sess.startsOver = true
	fx.x.mu.Unlock()
	allow(wsChosen{Provider: "claude", Continue: row.Session}, "apps/orders", "apps/invoices", "apps/stock")
	now, err := fx.ag.db.wsAgentOf(s.Run, "#1")
	if err != nil || now.Session == row.Session || len(now.Tiles.list()) != 3 {
		t.Fatalf("the tile agent is now %+v %v", now, err)
	}
	if got := fx.ag.db.wsReqs(`WHERE run_id=? ORDER BY id DESC LIMIT 1`, s.Run)[0].Outcome; !strings.Contains(got, "continue tile agent #1 on 3 tiles") || !strings.Contains(got, "started over with the brief alone") {
		t.Errorf("told: %s", got)
	}
	// exactly its tiles: before one that has only some of them, started since
	if a := start(briefOn(needs("apps/orders", "apps/stock"), "Else again")); a.Continue != "" {
		t.Fatalf("fewer than it has: %+v", a)
	}
	allow(claude, "apps/orders", "apps/stock")
	fx.x.setAgent(now.Session, func(a *wsAgent) { a.Status = "idle" })
	fx.ag.wsReconcileSession(t.Context(), s, false)
	if a := start(briefOn(needs("apps/orders", "apps/invoices", "apps/stock"), "And a test")); a.Continue != now.Session {
		t.Errorf("the same tiles: %+v", a)
	}
}

// A plan's start line on several tiles: its brief, its row on the card, and a
// binding that waits for one of its tiles writes that tile's part of the brief
// by name.
func TestWsSeveralPlanLine(t *testing.T) {
	fx, s := orderFix(t)
	line, on, err := wsPlanStart(t.Context(), fx.ag, s, briefOn(append(needs("apps/orders", "apps/stock"), map[string]any{"tile": "Dice", "why": "it is new"}), "Currency"), map[string]string{"dice": "apps/dice"})
	if err != nil || !slices.Equal(on, []string{"apps/orders", "apps/stock", "apps/dice"}) || line["tile"] != "apps/orders" {
		t.Fatalf("the line: %v %v %v", line, on, err)
	}
	text, _ := line["brief"].(string)
	if !strings.Contains(text, "New here: apps/dice. Every tile has an icon.") || !strings.HasSuffix(text, xbin.BriefStandingSeveral) {
		t.Errorf("its brief: %s", text)
	}
	meta := wsPlanMeta{Starts: map[int]string{1: "apps/orders", 2: "apps/shop"}, StartTiles: map[int][]string{1: on}}
	cs := wsChangeSet{}
	cs.Items = append(cs.Items, xbin.ChangeSetItem{N: 3, Kind: "binding.set", Wait: &xbin.ChangeSetWait{On: "both", Component: "apps/stock", Slot: "orders", Tile: "apps/orders", Service: "orders", Role: "reader"}})
	slots, provides := wsSlotWaits(cs, meta.starts()), wsProvideWaits(cs, meta.starts())
	if len(slots[wsLineTile{1, "apps/stock"}]) != 1 || len(provides[wsLineTile{1, "apps/orders"}]) != 1 {
		t.Fatalf("what its tiles are to declare: %v %v", slots, provides)
	}
	if para := wsForTile(wsSlotParagraph([]string{"orders"}), "apps/stock", true); !strings.Contains(para, "in apps/stock's xbin.json") || strings.Contains(para, "this tile") {
		t.Errorf("the paragraph: %s", para)
	}
	start := wsLineStart([]byte(`{"provider":"claude","providerName":"Claude Code","mode":"auto","asks":false,"tile":"apps/orders","tiles":[{"tile":"apps/orders","name":"Orders"},{"tile":"apps/stock","name":"Stock"}]}`))
	if start == nil || !slices.Equal(start.Tiles, []string{"apps/orders", "apps/stock"}) {
		t.Errorf("its row: %+v", start)
	}
	// a single start inside a line that waits is that line's
	got := fx.tool(t, s, "plan_propose", map[string]any{"title": "Currency", "changes": []any{map[string]any{"kind": "agent.start", "args": briefOn(needs("apps/orders", "apps/stock"), "Currency"), "why": "one change"}}})
	if !strings.Contains(got, "Proposed as one plan") {
		t.Fatalf("the plan: %s", got)
	}
	if fx.ag.wsPlanCovers(s.Run, "", "apps/stock") == nil || fx.ag.wsPlanCovers(s.Run, "", "apps/stock", "apps/orders") == nil || fx.ag.wsPlanCovers(s.Run, "", "apps/stock", "apps/shop") != nil {
		t.Error("which starts the plan's line covers")
	}
}
