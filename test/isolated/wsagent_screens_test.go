//go:build linux && integration

package isolated

// wsagent_screens_test.go — the workspace agent makes and arranges its
// person's screens (D362, D363; docs/workspace-agent.md §Screens, xbind's
// docs/protocol/delegation.md §Screens) end to end on an xbind as an
// install runs one, through the agent's own tools and xbin's own routes:
// a person who is no admin gets a Tiled screen of a tile beside two
// stacked ones, a phone screen whose first card xbind keeps within its
// bounds (the note read by the model), and a new tile put on that screen
// in the plan that creates it; a line left out is told; with the switch
// off the look says so and a line is refused in words. Each outcome is
// read back through xbind: the person's layout pref, and the map's
// arrangement. The model is hack/fakeopenai's script.

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	sl "github.com/xbin-dev/xbin/internal/screenlayout"
)

// layoutPref is person's layout pref as their shell reads it: each
// screen's name, mode and tiles.
func (e *wsEnv) layoutPref(person string) map[string]struct {
	Mode  string
	Tiles []string
} {
	e.t.Helper()
	var l struct {
		Screens []struct {
			Name, Mode string
			Tiles      []struct{ Path string }
		}
	}
	e.d.Must(e.t, "GET", "/api/xbin/prefs/layout", nil, 200, e.as(person)...).Decode(e.t, &l)
	out := map[string]struct {
		Mode  string
		Tiles []string
	}{}
	for _, s := range l.Screens {
		var tiles []string
		for _, t := range s.Tiles {
			tiles = append(tiles, t.Path)
		}
		out[s.Name] = struct {
			Mode  string
			Tiles []string
		}{s.Mode, tiles}
	}
	return out
}

// sorted is a list of tiles as one string, in path order.
func sorted(tiles []string) string {
	s := append([]string(nil), tiles...)
	slices.Sort(s)
	return strings.Join(s, " ")
}

// screenKnows is what the person's review knows how to draw.
var screenKnows = []string{"screen.new", "screen.layout", "screen.set", "notes"}

// screenLayout is person's layout pref as xbind keeps it.
func (e *wsEnv) screenLayout(person string) sl.Layout {
	e.t.Helper()
	r := e.d.Call(e.t, "GET", "/api/xbin/prefs/layout", nil, e.as(person)...)
	l, _ := sl.ParseLayout(nil)
	if r.Status == 200 {
		l, _ = sl.ParseLayout(r.Body)
	}
	return l
}

// screenNamed is the screen of l called name (any case).
func screenNamed(l sl.Layout, name string) (sl.Screen, bool) {
	for _, s := range l.Screens() {
		if strings.EqualFold(strings.TrimSpace(s.Name()), name) {
			return s, true
		}
	}
	return sl.Screen{}, false
}

// webShape is a Tiled screen's arrangement in the layout language with the
// sizes left out: {"row":["apps/a",{"col":["apps/b","apps/c"]}]}.
func webShape(s sl.Screen) string {
	n, _ := sl.SeenTiled(s, func(string) bool { return true })
	b, _ := json.Marshal(n)
	var v any
	_ = json.Unmarshal(b, &v)
	var strip func(any) any
	strip = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			if t, ok := x["tile"]; ok {
				return t
			}
			out := map[string]any{}
			for k, y := range x {
				if k != "size" {
					out[k] = strip(y)
				}
			}
			return out
		case []any:
			out := make([]any, len(x))
			for i, y := range x {
				out[i] = strip(y)
			}
			return out
		}
		return v
	}
	out, _ := json.Marshal(strip(v))
	return string(out)
}

// besideIn: a and b are children of one row ("row") or column ("col") of
// the shape.
func besideIn(shape, key, a, b string) bool {
	var v any
	_ = json.Unmarshal([]byte(shape), &v)
	var walk func(any) bool
	walk = func(v any) bool {
		switch x := v.(type) {
		case map[string]any:
			for k, kids := range x {
				list, _ := kids.([]any)
				if k == key && slices.Contains(list, any(a)) && slices.Contains(list, any(b)) {
					return true
				}
				if walk(kids) {
					return true
				}
			}
		case []any:
			for _, y := range x {
				if walk(y) {
					return true
				}
			}
		}
		return false
	}
	return walk(v)
}

// othersAs: every screen of after but except is as it was in before (and
// none of before is gone).
func othersAs(before, after sl.Layout, except string) bool {
	was := map[string]string{}
	for _, s := range before.Screens() {
		b, _ := json.Marshal(s)
		was[s.ID()] = string(b)
	}
	for _, s := range after.Screens() {
		if s.ID() == except {
			continue
		}
		if b, _ := json.Marshal(s); was[s.ID()] != "" && was[s.ID()] != string(b) {
			return false
		}
		delete(was, s.ID())
	}
	delete(was, except)
	return len(was) == 0
}

// seedScreens writes person's layout pref: each screen a Tiled one of its
// arrangement (in the layout language), the first active.
func (e *wsEnv) seedScreens(person string, screens ...[3]string) {
	e.t.Helper()
	l, _ := sl.ParseLayout(nil)
	for _, s := range screens {
		n, err := sl.ParseWeb(json.RawMessage(s[2]))
		if err != nil {
			e.t.Fatalf("seed %s: %v", s[1], err)
		}
		ed, err := sl.NewWeb(s[0], s[1], "", sl.ModeTiled, n)
		if err != nil {
			e.t.Fatalf("seed %s: %v", s[1], err)
		}
		l, _ = l.Add(ed.Screen, nil)
	}
	var m map[string]any
	b, _ := json.Marshal(l)
	_ = json.Unmarshal(b, &m)
	m["active"] = screens[0][0]
	if r := e.d.Call(e.t, "PUT", "/api/xbin/prefs/layout", m, e.as(person)...); r.Status >= 300 {
		e.t.Fatalf("seed the layout: %d %s", r.Status, r)
	}
}

func TestWorkspaceAgentScreens(t *testing.T) {
	const (
		crm, inbox, notes = "apps/crm", "apps/inbox", "apps/notes"
		report            = "apps/report" // the tile bea's plan creates and puts on her screen
	)
	knows := screenKnows
	e := startWsAgent(t)
	d := e.d
	for tile, title := range map[string]string{inbox: "Inbox", notes: "Notes"} {
		e.staticTile(tile, title)
	}
	d.WriteTile(t, crm, map[string]string{ // its phone card is at most 4 wide and 6 high
		"xbin.json":  `{"title":"CRM","mobile":{"card":{"span":2,"rows":3,"max":{"span":4,"rows":6}}}}` + "\n",
		"index.html": "<!doctype html><html><head></head><body>CRM</body></html>\n",
	})
	e.person(wsAdmin, "admin", nil)
	e.person("bea", "user", map[string]string{crm: "read", inbox: "read", notes: "read"})
	d.Must(t, "PUT", "/api/xbin/delegate/workspace", map[string]any{"enabled": true, "who": "everyone"}, 200, e.as(wsAdmin)...)
	approve := func(id string, items ...int) wsPlanSet {
		t.Helper()
		var done wsPlanSet
		d.Must(t, "POST", "/api/xbin/delegate/changesets/"+id+"/approve", map[string]any{"items": items, "knows": knows}, 200, e.as("bea")...).Decode(t, &done)
		return done
	}
	waiting := func() wsPlanSet {
		t.Helper()
		for _, s := range e.sets(e.as("bea")...) {
			if s.Plan && s.State == "proposed" {
				return s
			}
		}
		t.Fatal("no plan of bea's waits")
		return wsPlanSet{}
	}
	// bea's own Home, which no line of hers is about: it must come out exactly as it went in, and stay her current screen
	e.seedScreens("bea", [3]string{"home", "Home", `{"row":["` + inbox + `","` + notes + `"]}`})
	home := e.screenLayout("bea")
	bea := e.open("bea", map[string]any{"main": true})
	t.Cleanup(func() {
		if t.Failed() {
			bea.transcript(t)
		}
	})

	// ---- "make me a Sales screen with the CRM beside the inbox and notes": one line, hers, ticked, no admin ----
	turn := bea.say(`ws: plan_propose {"title":"A Sales screen","changes":[{"kind":"screen.new","args":{"name":"Sales","layout":{"row":["CRM",{"col":["Inbox","Notes"]}]}},"why":"you asked for the CRM beside the inbox and notes"}]}`)
	got := turn.tool("plan_propose", 0)
	for _, want := range []string{"Add the screen “Sales” to your screens: Tiled, 3 tiles", "Line 1 changes your person's own screens: it starts ticked", "Proposed as one plan"} {
		if !strings.Contains(got, want) {
			t.Fatalf("plan_propose lacks %q:\n%s", want, got)
		}
	}
	cs := waiting()
	if it := cs.Items[0]; it.Kind != "screen.new" || it.Admin || it.NeedsAdmin || len(it.Warnings) != 0 {
		t.Fatalf("bea's own screen line: %+v", it)
	}
	after := bea.last()
	done := approve(cs.ID, 1)
	if done.Items[0].Result != "applied" {
		t.Fatalf("applied: %+v", done.Items[0])
	}
	if s, ok := e.layoutPref("bea")["Sales"]; !ok || s.Mode != "tiled" || sorted(s.Tiles) != crm+" "+inbox+" "+notes {
		t.Fatalf("bea's layout after the line: %+v", e.layoutPref("bea"))
	}
	// the arrangement as written, as the real-model scenarios grade it (wsagent_real_screens_test.go)
	sales, _ := screenNamed(e.screenLayout("bea"), "sales")
	if shape := webShape(sales); shape != `{"row":["`+crm+`",{"col":["`+inbox+`","`+notes+`"]}]}` || !besideIn(shape, "col", inbox, notes) || besideIn(shape, "row", crm, inbox) {
		t.Fatalf("Sales's shape: %s", shape)
	}
	told := bea.woken(after, wsWakeWithin, "the screen was made", "xbin wrote it", "The screen is me/")
	ref := told[strings.Index(told, "The screen is me/")+len("The screen is "):]
	ref = ref[:strings.IndexAny(ref, " \n")]
	// read back through xbind's map, as the model reads it: the arrangement exactly as written
	turn = bea.say(`ws: screens {"screen":"` + ref + `"}`)
	if got := turn.tool("screens", 0); !strings.Contains(got, `{"row":["`+crm+`",{"col":["`+inbox+`","`+notes+`"]}]}`) || !strings.Contains(got, "your person's own; Tiled") {
		t.Fatalf("the screen read back: %s", got)
	}

	// ---- a phone screen of cards, the first one large: xbind keeps it within the card's bounds, and the model reads that ----
	turn = bea.say(`ws: plan_propose {"title":"On call","changes":[{"kind":"screen.new","args":{"name":"On call","phone":true,"layout":[{"tile":"` + crm + `","span":12,"rows":4},"` + inbox + `","` + notes + `"]},"why":"your cards, the CRM first and large"}]}`)
	got = turn.tool("plan_propose", 0)
	if !strings.Contains(got, "Add the phone screen “On call” to your screens: 3 cards") || !strings.Contains(got, "NOTE: "+crm+": 12×4 is outside what its card allows, so 4×4") || !strings.Contains(got, "xbin's NOTE on line 1 says where the screen will differ from your layout") {
		t.Fatalf("the phone screen's proposal: %s", got)
	}
	approve(waiting().ID, 1)
	if s, ok := e.layoutPref("bea")["On call"]; !ok || s.Mode != "mobile" || len(s.Tiles) != 3 || s.Tiles[0] != crm {
		t.Fatalf("bea's phone screen: %+v", e.layoutPref("bea"))
	}

	// ---- a new tile put on her screen in the plan that creates it; and a rename she leaves out ----
	turn = bea.say(`ws: plan_propose {"title":"A report on Sales","changes":[` +
		`{"kind":"tile.create","args":{"template":"starter","name":"Report"},"why":"the report tile"},` +
		`{"kind":"screen.layout","args":{"screen":"Sales","layout":{"row":["` + crm + `",{"col":["` + inbox + `","` + notes + `"]},"Report"]}},"why":"the report beside the rest"},` +
		`{"kind":"screen.set","args":{"screen":"` + ref + `","name":"Sales desk"},"why":"a clearer name"}]}`)
	got = turn.tool("plan_propose", 0)
	if !strings.Contains(got, "Arrange your screen “Sales”") || !strings.Contains(got, report) || !strings.Contains(got, "Rename your screen “Sales” to “Sales desk”") {
		t.Fatalf("the tile-and-screen plan: %s", got)
	}
	cs = waiting()
	if it := cs.Items[1]; len(it.Needs) != 1 || it.Needs[0] != 1 {
		t.Errorf("the screen line needs the tile's line: %+v", it)
	}
	after = bea.last()
	done = approve(cs.ID, 1, 2)
	if done.Items[0].Result != "applied" || done.Items[1].Result != "applied" || done.Items[2].Result != "rejected" {
		t.Fatalf("the tile and the screen: %+v", done.Items)
	}
	if s := e.layoutPref("bea")["Sales"]; sorted(s.Tiles) != crm+" "+inbox+" "+notes+" "+report {
		t.Fatalf("Sales after the plan: %+v", e.layoutPref("bea"))
	}
	bea.woken(after, wsWakeWithin, "the plan was decided", "Rename your screen", "left out by your person — that screen stays as it was")

	if now := e.screenLayout("bea"); !othersAs(home, now, "") || now.Active() != "home" {
		t.Errorf("bea's Home moved, or she was moved off it: %s", e.d.Must(t, "GET", "/api/xbin/prefs/layout", nil, 200, e.as("bea")...))
	}

	// ---- switched off: the look says why, and a line on her screens is refused before anything is proposed ----
	d.Must(t, "PUT", "/api/xbin/agent/prefs", map[string]any{"screens": false}, 200, e.as("bea")...)
	turn = bea.say(`ws: screens {}`)
	if got := turn.tool("screens", 0); strings.Contains(got, ref) || !strings.Contains(got, `Your person switched off "Let my agent see and arrange my screens"`) {
		t.Fatalf("the look, switched off: %s", got)
	}
	before := len(e.sets(e.as("bea")...))
	turn = bea.say(`ws: plan_propose {"title":"Tidy","changes":[{"kind":"screen.layout","args":{"screen":"` + ref + `","layout":["` + inbox + `"]},"why":"tidy"}]}`)
	if got := turn.tool("plan_propose", 0); !strings.Contains(got, "Nothing was proposed — xbin refused it") || !strings.Contains(got, "switched off") {
		t.Fatalf("a line on her screens, switched off: %s", got)
	}
	if n := len(e.sets(e.as("bea")...)); n != before {
		t.Errorf("a plan was proposed while the switch is off: %d sets, %d before", n, before)
	}
	var raw json.RawMessage
	d.Must(t, "GET", "/api/xbin/agent/prefs", nil, 200, e.as("bea")...).Decode(t, &raw)
	if !strings.Contains(string(raw), `"screens":false`) {
		t.Errorf("bea's prefs: %s", raw)
	}
}
