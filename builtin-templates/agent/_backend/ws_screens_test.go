package main

// The look at screens (D362): what the model reads of its person's screens
// — in the map and through screens — and what it reads while its person
// keeps it out of their own.

import (
	"encoding/json"
	"strings"
	"testing"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// screenFix is a workspace whose person has a Tiled screen of their own
// (with a tile the conversation can't see), the workspace default on a
// Canvas, and an org's phone screen.
func screenFix(t *testing.T) (*wsFix, *wsSession) {
	t.Helper()
	fx := newWsFix(t)
	fx.x.mu.Lock()
	fx.x.addTile(wsTile{Path: "apps/crm", Title: "CRM", Kind: "go", Status: "running", Agent: "full", Level: "write"})
	fx.x.addTile(wsTile{Path: "apps/inbox", Title: "Inbox", Kind: "go", Status: "running", Agent: "full", Level: "write"})
	fx.x.addTile(wsTile{Path: "apps/notes", Title: "Notes", Kind: "go", Status: "running", Agent: "full", Level: "write"})
	fx.x.scr.list = []wsScreen{
		{Ref: "me/home", ID: "home", Name: "Home", For: "me", Mode: "tiled", Tiles: []string{"apps/invoices", "apps/orders"}, Others: 1, CanEdit: true,
			Layout: json.RawMessage(`{"row":["apps/invoices","apps/orders"]}`)},
		{Ref: "default", ID: "default", Name: "Default", For: "everyone", Mode: "canvas", Tiles: []string{"apps/calendar"}},
		{Ref: "org/sales/desk", ID: "desk", Name: "Sales desk", For: "org:sales", Org: "sales", Phone: true, Mode: "mobile", Tiles: []string{"apps/invoices"}, CanEdit: true,
			Layout: json.RawMessage(`[{"tile":"apps/invoices","span":4,"rows":3}]`)},
	}
	fx.x.mu.Unlock()
	return fx, fx.main(t)
}

func TestWsScreensLook(t *testing.T) {
	fx, s := screenFix(t)
	list := fx.tool(t, s, "screens", nil)
	for _, want := range []string{
		"- me/home “Home”: your person's own; Tiled; apps/invoices, apps/orders; and 1 tile you can't see\n",
		"- default “Default”: the workspace default, every new person's first screen; Canvas; apps/calendar; not your person's to change: a line on it needs an admin\n",
		"- org/sales/desk “Sales desk”: Sales's, everyone in it sees it; phone; apps/invoices\n",
		"A line names a screen by its ref.",
	} {
		if !strings.Contains(list, want) {
			t.Errorf("the list lacks %q:\n%s", want, list)
		}
	}
	// one screen: its layout to edit and send back — by its name too
	home := fx.tool(t, s, "screens", map[string]any{"screen": "home"})
	for _, want := range []string{"me/home “Home”: your person's own; Tiled", "Its layout — edit and send back whole:\n{\"row\":[\"apps/invoices\",\"apps/orders\"]}",
		"Tiles on it you can't see: 1. They stay where they are, whatever a line says; never name them."} {
		if !strings.Contains(home, want) {
			t.Errorf("Home lacks %q:\n%s", want, home)
		}
	}
	if got := fx.tool(t, s, "screens", map[string]any{"screen": "default"}); !strings.Contains(got, "Its mode places its tiles, so a line says only which tiles, in reading order") || !strings.Contains(got, `["apps/calendar"]`) {
		t.Errorf("a Canvas screen: %s", got)
	}
	if got := fx.tool(t, s, "screens", map[string]any{"screen": "org/sales/desk"}); !strings.Contains(got, "Its cards in order (span: of the phone's 4 columns") || !strings.Contains(got, `[{"tile":"apps/invoices","span":4,"rows":3}]`) {
		t.Errorf("a phone screen: %s", got)
	}
	if got := fx.tool(t, s, "screens", map[string]any{"screen": "Ops"}); !strings.HasPrefix(got, "error: no screen \"Ops\" among the screens your person sees") {
		t.Errorf("no such screen: %s", got)
	}
	// the map's part: short, the person's own too, mode and phone
	m := fx.tool(t, s, "workspace_map", nil)
	if !strings.Contains(m, "Screens (screens gives one's layout):\n- me/home “Home”: your person's own; Tiled;") || !strings.Contains(m, "- org/sales/desk “Sales desk”: Sales's, everyone in it sees it; phone;") {
		t.Errorf("the map's screens:\n%s", m)
	}

	// switched off: the person's own screens are gone from both, and the model is told why
	fx.x.mu.Lock()
	fx.x.scr.off = true
	fx.x.mu.Unlock()
	for _, got := range []string{fx.tool(t, s, "screens", nil), fx.tool(t, s, "workspace_map", nil)} {
		if strings.Contains(got, "me/home") || !strings.Contains(got, `Your person switched off "Let my agent see and arrange my screens": their own screens aren't listed, and no line may change them`) {
			t.Errorf("switched off:\n%s", got)
		}
	}
	if got := fx.tool(t, s, "screens", map[string]any{"screen": "Home"}); !strings.Contains(got, "no screen \"Home\"") || !strings.Contains(got, "switched off") {
		t.Errorf("their own screen, switched off: %s", got)
	}
}

// A plan's screen line on its way to xbind: a screen named by its name is
// its ref, a tile by its name — or an earlier line's — its path, an org by
// its name its id, a layout sent as a string a layout; the rest as written.
func TestWsScreenArgs(t *testing.T) {
	m := &wsMap{
		Tiles:   []wsTile{{Path: "apps/crm", Title: "CRM"}, {Path: "apps/inbox", Title: "Inbox"}, {Path: "apps/a", Title: "Twin"}, {Path: "apps/b", Title: "Twin"}},
		Screens: []wsScreen{{Ref: "me/home", Name: "Home"}},
		Orgs:    []wsOrg{{ID: "acme", Name: "Acme Inc"}},
	}
	made := map[string]string{"dice": "apps/dice", "apps/dice": "apps/dice"}
	got := wsScreenArgs(map[string]any{"screen": "Home", "layout": `{"row":["CRM",{"col":[{"tile":"Dice","size":2},"Inbox","Twin"]}]}`, "mode": "tiled"}, m, made)
	if b, _ := json.Marshal(got); string(b) != `{"layout":{"row":["apps/crm",{"col":[{"size":2,"tile":"apps/dice"},"apps/inbox","Twin"]}]},"mode":"tiled","screen":"me/home"}` {
		t.Errorf("screen.layout: %s", b)
	}
	got = wsScreenArgs(map[string]any{"name": "Pager", "for": "org:Acme Inc", "phone": true, "layout": []any{map[string]any{"tile": "crm", "span": 4.0}, "apps/inbox"}}, m, made)
	if b, _ := json.Marshal(got); string(b) != `{"for":"org:acme","layout":[{"span":4,"tile":"apps/crm"},"apps/inbox"],"name":"Pager","phone":true}` {
		t.Errorf("screen.new: %s", b)
	}
	if got := wsScreenArgs(map[string]any{"screen": "org/x/y", "name": "Start"}, m, made); got["screen"] != "org/x/y" || got["name"] != "Start" {
		t.Errorf("screen.set: %v", got)
	}
}

// What the model reads of a proposed plan's screen lines, and of decided
// ones: whose screen, how it starts, xbind's notes; applied, left out,
// moved since.
func TestWsScreenWords(t *testing.T) {
	cs := wsChangeSet{Items: []xbin.ChangeSetItem{
		{N: 1, Kind: "tile.create", Line: "Create the tile apps/dice"},
		{N: 2, Kind: "screen.new", Line: "Add the screen “Dice” to your screens: Tiled, 1 tile"},
		{N: 3, Kind: "screen.layout", Line: "Arrange the screen “Desk” of Sales: adds apps/dice", Warnings: []string{"SHARED: everyone in Sales sees this screen: the change is theirs too"}},
		{N: 4, Kind: "screen.new", Line: "Add the phone screen “Pager” to your screens: 2 cards", Notes: []string{"apps/dice: 8×2 is outside what its card allows, so 4×2"}},
		{N: 5, Kind: "screen.set", Line: "Rename the screen", Blocked: "no"},
	}}
	got := wsScreenNotes(cs)
	for _, want := range []string{"Line 2, 4 changes your person's own screens: it starts ticked", "Line 3 changes a screen other people see (its WARNING says who): it starts unticked", "xbin's NOTE on line 4 says where the screen will differ from your layout"} {
		if !strings.Contains(got, want) {
			t.Errorf("the notes lack %q:\n%s", want, got)
		}
	}
	for it, want := range map[*xbin.ChangeSetItem]string{
		{Kind: "screen.new", Result: "applied", Out: json.RawMessage(`{"screen":"me/dice"}`)}: " — xbin wrote it; a page your person has open shows it, on whatever screen they are. The screen is me/dice (screens shows it as it is now)",
		{Kind: "screen.layout", Result: "rejected"}:                                           " — that screen stays as it was. Don't propose it again unless they ask",
		{Kind: "screen.layout", Result: "stale"}:                                              " — nothing was applied. If it is still wanted, look at the screen again (screens) and propose the line again from what is there now",
		{Kind: "screen.set", Result: "failed"}:                                                " — nothing changed on that screen. Say so, with xbin's reason",
		{Kind: "tile.create", Result: "applied"}:                                              "",
	} {
		if got := wsScreenOutcome(*it); got != want {
			t.Errorf("%s %s: %q", it.Kind, it.Result, got)
		}
	}
}
