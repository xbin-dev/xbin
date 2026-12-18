package main

// The fake xbind's screens (D362): the map's screens as xbind lists them,
// the person's switch, and a plan's screen lines described, refused and
// applied as xbind's broker does it (internal/broker/screenline*.go) — in
// its words, as far as the agent reads them.

import (
	"encoding/json"
	"fmt"
	"strings"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// fakeScreens: list nil is the one org screen the fake always had; off the
// person's "Let my agent see and arrange my screens" switched off (their
// own screens leave the map, a line on one is refused); stale makes every
// screen line's Apply find its screen moved.
type fakeScreens struct {
	list  []wsScreen
	off   bool
	stale bool
}

const fakeScreensOffWords = `your person switched off "Let my agent see and arrange my screens" in the workspace agent's preferences: their own screens are not yours to change (an org's screen or the workspace default still can be)`

// screensOf is the map's screens.
func (f *fakeXbin) screensOf() []wsScreen {
	if f.scr.list == nil {
		return []wsScreen{{ID: "s1", Name: "Sales desk", Tiles: []string{"apps/invoices", "apps/orders"}}}
	}
	var out []wsScreen
	for _, sc := range f.scr.list {
		if f.scr.off && sc.For == "me" {
			continue
		}
		sc.Tiles = append([]string(nil), sc.Tiles...)
		out = append(out, sc)
	}
	return out
}

func (f *fakeXbin) screenByRef(ref string) *wsScreen {
	for i := range f.scr.list {
		if f.scr.list[i].Ref == ref {
			return &f.scr.list[i]
		}
	}
	return nil
}

// fakeLayoutTiles are a layout's tiles in reading order, and its phone
// cards' sizes ("" for a card without one).
func fakeLayoutTiles(l any) (tiles []string, sizes []string) {
	switch v := l.(type) {
	case string:
		return []string{v}, []string{""}
	case []any:
		for _, x := range v {
			t, s := fakeLayoutTiles(x)
			tiles, sizes = append(tiles, t...), append(sizes, s...)
		}
	case map[string]any:
		if t, ok := v["tile"].(string); ok {
			size := ""
			if sp, ok := v["span"].(float64); ok {
				size = fmt.Sprintf("%v×%v", sp, v["rows"])
			}
			return []string{t}, []string{size}
		}
		for _, k := range []string{"row", "col"} {
			if kids, ok := v[k]; ok {
				return fakeLayoutTiles(kids)
			}
		}
	}
	return
}

// screenLine describes a plan's screen line n as xbind's broker does, or
// refuses the plan (400) with its words. made: the lines that make tiles.
func (f *fakeXbin) screenLine(item *xbin.ChangeSetItem, args map[string]any, made map[string]int) error {
	refuse := func(why string) error {
		return &xbin.DelegateError{Status: 400, Message: fmt.Sprintf("line %d (%s): %s", item.N, item.Kind, why)}
	}
	ref, whose := str(args["screen"]), "your"
	org := ""
	if item.Kind == "screen.new" {
		ref = "me/new"
		if fr := str(args["for"]); strings.HasPrefix(fr, "org:") {
			ref = "org/" + strings.TrimPrefix(fr, "org:") + "/new"
		}
	}
	own := strings.HasPrefix(ref, "me/")
	if own && f.scr.off {
		return refuse(fakeScreensOffWords)
	}
	var sc *wsScreen
	if item.Kind != "screen.new" {
		if sc = f.screenByRef(ref); sc == nil || own && f.scr.off {
			return refuse("no screen " + ref + " that you can see")
		}
	}
	if !own {
		org = strings.Split(ref, "/")[1]
		whose = org + "'s"
		item.Warnings = []string{"SHARED: everyone in " + org + " sees this screen: the change is theirs too"}
	}
	tiles, sizes := fakeLayoutTiles(args["layout"])
	seen := map[string]bool{}
	for _, t := range tiles {
		switch {
		case seen[t]:
			return refuse(t + " is on the screen twice")
		case made[t] > 0:
			item.Needs = append(item.Needs, made[t])
		case f.tiles[t] == nil:
			return refuse("no tile " + t + " that you can see: a screen holds tiles of the workspace (or one an earlier line of the plan makes)")
		}
		seen[t] = true
	}
	phone := args["phone"] == true || sc != nil && sc.Phone
	for i, s := range sizes {
		if phone && s != "" && !strings.HasPrefix(s, "1×") && !strings.HasPrefix(s, "2×") && !strings.HasPrefix(s, "3×") && !strings.HasPrefix(s, "4×") {
			item.Notes = append(item.Notes, fmt.Sprintf("%s: %s is outside what its card allows, so 4×%s", tiles[i], s, strings.SplitN(s, "×", 2)[1]))
		}
	}
	mode := orStr(str(args["mode"]), "tiled")
	if sc != nil {
		mode = orStr(sc.Mode, "tiled")
	}
	if !phone && mode != "tiled" && args["layout"] != nil {
		item.Notes = append(item.Notes, "the screen is "+mode+": its mode places the tiles by its own rule (drag to arrange, or make the screen Tiled)")
	}
	name := str(args["name"])
	called := func() string { // the screen as xbind's sentence names it
		if own {
			return "your screen “" + sc.Name + "”"
		}
		return "the screen “" + sc.Name + "” of " + org
	}
	switch item.Kind {
	case "screen.new":
		what := fmt.Sprintf("Tiled, %d tiles", len(tiles))
		if phone {
			what = fmt.Sprintf("%d cards", len(tiles))
		}
		item.Line = fmt.Sprintf("Add the %sscreen “%s” to %s screens: %s", map[bool]string{true: "phone "}[phone], name, whose, what)
	case "screen.layout":
		var adds, removes []string
		for _, t := range tiles {
			if !hasStr(sc.Tiles, t) {
				adds = append(adds, t)
			}
		}
		for _, t := range sc.Tiles {
			if !seen[t] {
				removes = append(removes, t)
			}
		}
		what := "rearranges it"
		if len(adds)+len(removes) > 0 {
			what = strings.TrimSuffix("adds "+strings.Join(adds, ", ")+", removes "+strings.Join(removes, ", "), ", removes ")
		}
		item.Line = fmt.Sprintf("Arrange %s: %s", called(), strings.TrimPrefix(what, "adds , "))
	case "screen.set":
		item.Line = fmt.Sprintf("Rename %s to “%s”", called(), name)
	}
	return nil
}

// screenApplied is what applying a screen line made: the screen's ref, and
// the screen as the map lists it from then on.
func (f *fakeXbin) screenApplied(kind string, args map[string]any) json.RawMessage {
	tiles, _ := fakeLayoutTiles(args["layout"])
	ref := str(args["screen"])
	switch kind {
	case "screen.new":
		id := strings.ToLower(strings.ReplaceAll(str(args["name"]), " ", "-"))
		ref = "me/" + id
		f.scr.list = append(f.scr.list, wsScreen{Ref: ref, ID: id, Name: str(args["name"]), For: "me", Mode: orStr(str(args["mode"]), "tiled"), Phone: args["phone"] == true, Tiles: tiles, CanEdit: true})
	case "screen.layout":
		if sc := f.screenByRef(ref); sc != nil {
			sc.Tiles = tiles
			sc.Layout, _ = json.Marshal(args["layout"])
		}
	case "screen.set":
		if sc := f.screenByRef(ref); sc != nil && str(args["name"]) != "" {
			sc.Name = str(args["name"])
		}
	}
	out, _ := json.Marshal(map[string]string{"screen": ref})
	return out
}
