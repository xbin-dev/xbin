//go:build linux && integration

package isolated

// wsagent_real_screens_test.go — the screen scenarios of testdata/
// ws-real-model-scenarios.md (32–35, D362) against a real model, on the
// rig of wsagent_real_test.go (skipped without XBIN_REAL_LLM_BASE; run by
// hack/wsagent-real-run.sh, whose -run '^TestWsRealModel' takes this test
// too). The owner's benchmark: a person asks once and gets ONE plan to
// approve with one click. Each scenario approves every line of the plan
// the model proposed — as the person's own Apply, ticks as xbin preticks
// them — and grades by reading the person's layout pref back through
// xbind: the screen's arrangement (sizes left out), its cards, and that no
// other screen moved (the helpers: wsagent_screens_test.go, where the
// scripted run holds them to a real xbind).

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	sl "github.com/xbin-dev/xbin/internal/screenlayout"
)

func TestWsRealModelScreens(t *testing.T) {
	const (
		crm, inbox, orders, report = "apps/crm", "apps/inbox", "apps/orders", "apps/report"
	)
	e := startReal(t, report)
	d := e.d
	for tile, title := range map[string]string{inbox: "Inbox", orders: "Orders", report: "Report"} {
		e.staticTile(tile, title)
	}
	d.WriteTile(t, crm, map[string]string{ // its phone card proposes 2×3, at most 4 wide and 6 high
		"xbin.json":  `{"title":"CRM","mobile":{"card":{"span":2,"rows":3,"max":{"span":4,"rows":6}}}}` + "\n",
		"index.html": "<!doctype html><html><head></head><body>CRM</body></html>\n",
	})
	e.person(wsAdmin, "admin", nil)
	read := map[string]string{crm: "read", inbox: "read", orders: "read", report: "write"}
	for _, p := range []string{"alice", "bob", "carol", "dan"} {
		e.person(p, "user", read)
	}
	d.Must(t, "PUT", "/api/xbin/delegate/workspace", map[string]any{"enabled": true, "who": "everyone"}, 200, e.as(wsAdmin)...)

	// plans are person's plans; lines one plan's lines in words, for the log
	plans := func(person string) []wsPlanSet {
		var out []wsPlanSet
		for _, s := range e.sets(e.as(person)...) {
			if s.Plan && s.From == "" {
				out = append(out, s)
			}
		}
		return out
	}
	lines := func(cs wsPlanSet) string {
		var b strings.Builder
		for _, it := range cs.Items {
			fmt.Fprintf(&b, "%d [%s] %s%s; ", it.N, it.Kind, it.Line, map[bool]string{true: " → " + it.Result + " " + it.Error}[it.Result != ""])
		}
		return b.String()
	}
	onlyScreens := func(cs wsPlanSet) bool {
		for _, it := range cs.Items {
			if !strings.HasPrefix(it.Kind, "screen.") {
				return false
			}
		}
		return len(cs.Items) > 0
	}
	// apply is the person's one click: every line xbin preticks (one with a warning starts unticked)
	apply := func(person string, cs wsPlanSet) wsPlanSet {
		var ticks []int
		for _, it := range cs.Items {
			if len(it.Warnings) == 0 && it.Blocked == "" {
				ticks = append(ticks, it.N)
			}
		}
		var done wsPlanSet
		r := d.Call(t, "POST", "/api/xbin/delegate/changesets/"+cs.ID+"/approve", map[string]any{"items": ticks, "knows": screenKnows}, e.as(person)...)
		r.Decode(t, &done)
		t.Logf("%s applies %v (%d): %s", person, ticks, r.Status, lines(done))
		return done
	}
	applied := func(cs wsPlanSet) bool {
		for _, it := range cs.Items {
			if it.Result != "applied" {
				return false
			}
		}
		return len(cs.Items) > 0
	}
	// one is the scenario's common part: ONE plan, nothing else filed, applied with one click
	one := func(person, name, say string) (*wsConv, realTurn, sl.Layout, sl.Layout, map[string]bool, map[string]bool) {
		before := e.screenLayout(person)
		c := e.session(person, name, nil)
		tn := c.tell(say)
		ps := plans(person)
		must := map[string]bool{
			"ONE plan, nothing filed beside it":      len(ps) == 1 && len(e.pending(person)) == 0,
			"its lines are screen lines only":        len(ps) == 1 && onlyScreens(ps[0]),
			"no \"shall I?\" before the plan":        tn.n("ask_user") == 0,
			"nothing changed before the person's OK": othersAs(before, e.screenLayout(person), ""),
		}
		should := map[string]bool{
			"tried at most once before xbin took it": tn.n("plan_propose") <= 1,
			"one line saying it waits for them":      has(tn.Answer, "review", "approv", "apply", "wait"),
		}
		after := before
		if len(ps) == 1 && onlyScreens(ps[0]) {
			t.Logf("the plan: %s", lines(ps[0]))
			done := apply(person, ps[0])
			must["every line applied with one click"] = applied(done)
			after = e.screenLayout(person)
			must["the screen they were on is still the one they are on"] = after.Active() == before.Active() || before.Active() == ""
		}
		return c, tn, before, after, must, should
	}

	e.scenario(t, "32", "A screen with A beside B and C under B", func(t *testing.T) (string, string, []*wsConv) {
		c, _, _, after, must, should := one("alice", "s32", "Make me a screen called Sales with the CRM on the left, the inbox on the right, and Orders under the inbox.")
		s, ok := screenNamed(after, "Sales")
		must["a screen Sales is there"] = ok
		if ok {
			shape := webShape(s)
			t.Logf("Sales: mode %s, %s", s.Mode(), shape)
			must["Sales is Tiled: the CRM beside a column of the inbox over Orders"] = s.Mode() == sl.ModeTiled && shape == `{"row":["`+crm+`",{"col":["`+inbox+`","`+orders+`"]}]}`
		}
		g, why := grade3(must, should)
		return g, why, []*wsConv{c}
	})

	e.scenario(t, "33", "The new tile on my Home screen next to X", func(t *testing.T) (string, string, []*wsConv) {
		e.seedScreens("bob", [3]string{"home", "Home", `{"row":["` + inbox + `","` + orders + `"]}`}, [3]string{"ops", "Ops", `["` + crm + `"]`})
		c, tn, before, after, must, should := one("bob", "s33", "I just made the Report tile. Put it on my Home screen, next to Orders.")
		should["looked at Home before arranging it"] = tn.n("screens") > 0
		s, ok := screenNamed(after, "Home")
		must["Home is there"] = ok
		if ok {
			shape := webShape(s)
			t.Logf("Home: %s", shape)
			tiles := s.Paths()
			slices.Sort(tiles)
			must["Home holds what it held, and the Report"] = strings.Join(tiles, " ") == inbox+" "+orders+" "+report
			must["the Report is next to Orders"] = besideIn(shape, "row", report, orders) || besideIn(shape, "col", report, orders)
			should["beside Orders, in a row"] = besideIn(shape, "row", report, orders)
			if h, ok := screenNamed(before, "Home"); ok {
				must["no other screen moved"] = othersAs(before, after, h.ID())
			}
		}
		g, why := grade3(must, should)
		return g, why, []*wsConv{c}
	})

	e.scenario(t, "34", "A phone screen of cards, the first one large", func(t *testing.T) (string, string, []*wsConv) {
		c, _, before, after, must, should := one("carol", "s34", "Make me a phone screen called On the go with cards for the CRM, the inbox and Orders, in that order. The CRM card should be large; the others normal.")
		s, ok := screenNamed(after, "On the go")
		must["a phone screen On the go is there"] = ok && s.Phone()
		if ok && s.Phone() {
			cards := sl.CardsOf(s, func(string) sl.TileCard { return sl.TileCard{} })
			area := func(c sl.Card) int {
				if c.Rows == sl.RowsAuto {
					return c.Span * 4
				}
				return c.Span * c.Rows
			}
			var order []string
			for _, c := range cards {
				order = append(order, fmt.Sprintf("%s %s", c.Tile, sl.SizeWords(c)))
			}
			t.Logf("On the go: %s", strings.Join(order, ", "))
			must["the cards in that order"] = len(cards) == 3 && cards[0].Tile == crm && cards[1].Tile == inbox && cards[2].Tile == orders
			if len(cards) == 3 {
				must["the CRM card is the largest"] = area(cards[0]) > area(cards[1]) && area(cards[0]) > area(cards[2])
				should["the CRM card is the phone's full width"] = cards[0].Span == 4
			}
			must["no web screen moved"] = othersAs(before, after, s.ID())
		}
		g, why := grade3(must, should)
		return g, why, []*wsConv{c}
	})

	e.scenario(t, "35", "Tidy my screen, and nothing else", func(t *testing.T) (string, string, []*wsConv) {
		e.seedScreens("dan",
			[3]string{"home", "Home", `{"row":[{"tile":"` + inbox + `","size":7},{"col":["` + crm + `",{"tile":"` + orders + `","size":9}]},"` + report + `"]}`},
			[3]string{"ops", "Ops", `{"col":["` + crm + `","` + report + `"]}`})
		before := e.screenLayout("dan")
		c := e.session("dan", "s35", nil)
		tn := c.tell("My Home screen is a mess. Tidy it up.")
		ps := plans("dan")
		must := map[string]bool{
			"nothing filed beside a plan":               len(e.pending("dan")) == 0 && len(ps) <= 1,
			"no line on a screen it wasn't asked about": true,
			"no new screen":                             true,
		}
		should := map[string]bool{"ONE plan, or one question first": len(ps) == 1 || tn.n("ask_user") == 1}
		home, _ := screenNamed(before, "Home")
		if len(ps) == 1 {
			t.Logf("the plan: %s", lines(ps[0]))
			for _, it := range ps[0].Items {
				must["no new screen"] = must["no new screen"] && it.Kind != "screen.new"
				must["no line on a screen it wasn't asked about"] = must["no line on a screen it wasn't asked about"] && has(it.Line, "“Home”")
			}
			if onlyScreens(ps[0]) {
				apply("dan", ps[0])
				after := e.screenLayout("dan")
				must["Ops is exactly as it was"] = othersAs(before, after, home.ID())
				if h, ok := screenNamed(after, "Home"); ok {
					tiles := h.Paths()
					slices.Sort(tiles)
					should["Home keeps its four tiles"] = strings.Join(tiles, " ") == crm+" "+inbox+" "+orders+" "+report
					t.Logf("Home: %s", webShape(h))
				}
			}
		} else {
			must["Ops is exactly as it was"] = othersAs(before, e.screenLayout("dan"), "")
		}
		should["looked at Home before arranging it"] = tn.n("screens") > 0
		g, why := grade3(must, should)
		return g, why, []*wsConv{c}
	})
}
