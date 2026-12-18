package broker

// screenline_kinds.go — the three screen lines, one function each
// (screenline.go has their context; D362).

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/obs"
	sl "github.com/xbin-dev/xbin/internal/screenlayout"
)

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func all(string) bool { return true }

// screenNew: screen.new {name, for?, phone?, mode?, icon?, layout}.
func (d *screenDesc) screenNew(op delegation.ChangeOp) (screenLine, error) {
	var a delegation.ScreenNewArgs
	if err := strictArgs(op.Args, &a); err != nil {
		return screenLine{}, err
	}
	name, err := sl.CleanName(a.Name)
	if err != nil {
		return screenLine{}, err
	}
	whose, org := "me", ""
	switch {
	case a.For == "" || a.For == "me":
	case a.For == "everyone":
		whose = "default"
	case strings.HasPrefix(a.For, "org:"):
		whose, org = "org", strings.TrimPrefix(a.For, "org:")
		m, member := d.b.membershipsOf(d.p)[org]
		exists := false
		if d.b.Users != nil {
			_, exists = d.b.Users.Org(org)
		}
		if lineNames("org", org) != nil || !exists || !(member && !m.Suspended || d.b.IsAdmin(d.p)) {
			return screenLine{}, fmt.Errorf("no org %q that you are in", org)
		}
	default:
		return screenLine{}, errors.New(`for is "me" (the default), "org:<id>" or "everyone" (the workspace default screen)`)
	}
	mode := a.Mode
	switch {
	case a.Phone && mode != "" && mode != sl.ModeMobile:
		return screenLine{}, errors.New("a phone screen has no web mode: leave mode out")
	case a.Phone:
		mode = sl.ModeMobile
	case mode == "":
		mode = sl.ModeTiled
	case !slices.Contains(sl.WebModes, mode):
		return screenLine{}, errors.New(`mode is "tiled" (the default), "doc", "fixed" or "canvas" — or phone: true for a phone screen`)
	}
	if a.Icon != "" && !ValidScreenIcon(a.Icon) {
		return screenLine{}, errors.New(`icon is one emoji (or leave it out)`)
	}
	if whose == "default" && (a.Phone || a.Icon != "") {
		return screenLine{}, errors.New("the workspace default screen is a web screen without an emoji of its own: leave phone and icon out")
	}
	var pv delegation.ChangePreview
	id := d.newID()
	var scr sl.Screen
	var count string
	if a.Phone {
		cards, err := sl.ParsePhone(a.Layout)
		if err != nil {
			return screenLine{}, err
		}
		var names []string
		for _, c := range cards {
			names = append(names, c.Tile)
		}
		if err := d.named(&pv, names); err != nil {
			return screenLine{}, err
		}
		pe := sl.ArrangePhone(sl.NewPhone(id, name, a.Icon, nil), cards, all, d.card)
		scr, pv.Notes = pe.Screen, pe.Clamped
		count = sl.Count(len(cards), "card")
	} else {
		n, err := sl.ParseWeb(a.Layout)
		if err != nil {
			return screenLine{}, err
		}
		if err := d.named(&pv, n.Tiles()); err != nil {
			return screenLine{}, err
		}
		e, err := sl.NewWeb(id, name, a.Icon, mode, n)
		if err != nil {
			return screenLine{}, err
		}
		scr, pv.Notes = e.Screen, e.Clamped
		if e.Placed && len(n.Tiles()) > 1 {
			pv.Notes = append(pv.Notes, placesNote(mode))
		}
		count = sl.ModeWords(mode) + ", " + sl.Count(len(n.Tiles()), "tile")
	}
	tiles, _, text := d.arrangement(scr)
	pv.After, pv.AfterText = tileList(tiles, 0), text
	kind := "screen"
	if a.Phone {
		kind = "phone screen"
	}
	out := screenLine{}
	switch whose {
	case "me":
		pv.Line = fmt.Sprintf("Add the %s “%s” to your screens: %s", kind, name, count)
		l, err := sl.ParseLayout(d.own)
		if err != nil {
			return screenLine{}, err
		}
		def, _ := d.b.screensRead()
		next, seeded := l.Add(scr, func() sl.Screen { return sl.HomeScreen(d.newID(), def.Default, d.p.CanReadTile) })
		if seeded {
			pv.Notes = append(pv.Notes, "your screens are empty: xbin adds your Home screen first (the workspace default screen, as your shell would)")
		}
		out.next, out.ch, out.ref = mustJSON(next), obs.LayoutChange{Screen: id, After: mustJSON(scr)}, "me/"+id
		pv.Call = ownCall(out.ref)
		if a.Phone {
			pv.UndoByHand = fmt.Sprintf("delete the phone screen “%s” among your mobile screens", name)
		} else {
			pv.UndoByHand = fmt.Sprintf("close the screen “%s” (its tab's menu, Close)", name)
		}
	case "org":
		pv.Line = fmt.Sprintf("Add the %s “%s” to %s's screens: %s", kind, name, d.b.orgName(org), count)
		body := map[string]any{"org": org, "name": name, "mode": mode, "tiles": scr.Get("tiles")}
		if a.Icon != "" {
			body["icon"] = a.Icon
		}
		if scr.Has("arrange") {
			body["arrange"] = scr.Get("arrange")
		}
		pv.Call = orgCall(body)
		d.rights(screenTarget{ref: delegation.ScreenRef{Whose: "org", Org: org}}, &pv, true, org)
		pv.UndoByHand = fmt.Sprintf("an admin of %s deletes the screen “%s”", d.b.orgName(org), name)
	case "default":
		doc, err := d.b.screensRead()
		if err != nil {
			return screenLine{}, errors.New("the workspace's screens can't be read now")
		}
		if len(doc.Default) > 0 && strings.TrimSpace(string(doc.Default)) != "null" {
			return screenLine{}, errors.New(`the workspace default screen exists: screen.layout {screen: "default"} changes it`)
		}
		pv.Line = "Set up the workspace default screen: " + count
		pv.Notes = append(pv.Notes, "the workspace default screen has no name of its own: new people get it as their “Home”")
		body := map[string]any{"tiles": scr.Get("tiles"), "blocks": []any{}}
		if scr.Has("mode") {
			body["mode"] = mode
		}
		if scr.Has("arrange") {
			body["arrange"] = scr.Get("arrange")
		}
		pv.Call = delegation.AdminCall{Method: http.MethodPut, Path: "/screens/default", Body: mustJSON(body)}
		pv.Admin = true
		pv.UndoByHand = "a workspace admin changes the default screen back by hand"
	}
	d.shared(&pv, whose, org)
	out.pv = pv
	return out, nil
}

// screenLayout: screen.layout {screen, layout}.
func (d *screenDesc) screenLayout(op delegation.ChangeOp) (screenLine, error) {
	var a delegation.ScreenLayoutArgs
	if err := strictArgs(op.Args, &a); err != nil {
		return screenLine{}, err
	}
	t, err := d.target(a.Screen)
	if err != nil {
		return screenLine{}, err
	}
	var pv delegation.ChangePreview
	var next sl.Screen
	var added, removed []string
	if t.s.Phone() {
		cards, err := sl.ParsePhone(a.Layout)
		if err != nil {
			return screenLine{}, err
		}
		var names []string
		for _, c := range cards {
			names = append(names, c.Tile)
		}
		if err := d.named(&pv, names); err != nil {
			return screenLine{}, err
		}
		pe := sl.ArrangePhone(t.s, cards, d.seen, d.card)
		if n := len(sl.CardsOf(pe.Screen, d.card)); n > sl.MaxTiles {
			return screenLine{}, fmt.Errorf("the screen would hold %d cards: a screen a line writes holds at most %d", n, sl.MaxTiles)
		}
		next, pv.Notes = pe.Screen, pe.Clamped
		was := t.s.Paths()
		for _, p := range names {
			if !slices.Contains(was, p) {
				added = append(added, p)
			}
		}
		for _, p := range was {
			if d.seen(p) && !slices.Contains(names, p) {
				removed = append(removed, p)
			}
		}
	} else {
		n, err := sl.ParseWeb(a.Layout)
		if err != nil {
			return screenLine{}, err
		}
		if err := d.named(&pv, n.Tiles()); err != nil {
			return screenLine{}, err
		}
		e, err := sl.ArrangeWeb(t.s, n, d.seen)
		if err != nil {
			return screenLine{}, err
		}
		next, added, removed, pv.Notes = e.Screen, e.Added, e.Removed, e.Clamped
		if e.Placed {
			pv.Notes = append(pv.Notes, placesNote(t.s.Mode()))
		}
	}
	if sl.Equal(mustJSON(t.s), mustJSON(next)) {
		return screenLine{}, errors.New("nothing changes: the screen is arranged so already")
	}
	bt, bo, btext := d.arrangement(t.s)
	at, ao, atext := d.arrangement(next)
	pv.Before, pv.After, pv.BeforeText, pv.AfterText = tileList(bt, bo), tileList(at, ao), btext, atext
	var what []string
	if len(added) > 0 {
		what = append(what, "adds "+strings.Join(added, ", "))
	}
	if len(removed) > 0 {
		what = append(what, "removes "+strings.Join(removed, ", "))
	}
	if len(what) == 0 {
		what = append(what, "rearranges it")
	}
	pv.Line = "Arrange " + t.words() + ": " + strings.Join(what, ", ")
	pv.Pin = t.pin()
	d.undoLayout(t, bo, &pv)
	d.rights(t, &pv, false, t.ref.Org)
	d.shared(&pv, t.ref.Whose, t.ref.Org)
	return d.write(t, next, pv)
}

// undoLayout is what undoes a screen.layout: the same kind with the
// arrangement before, where it fits a line's arguments — a Tiled or phone
// screen whose every tile the conversation sees, no window floating on
// it; otherwise words.
func (d *screenDesc) undoLayout(t screenTarget, others int, pv *delegation.ChangePreview) {
	floats := slices.ContainsFunc(t.s.Tiles(), sl.Tile.Float)
	switch {
	case others == 0 && t.s.Phone():
		cards, _ := sl.SeenCards(t.s, d.seen, d.card)
		if cards == nil {
			cards = []sl.Card{}
		}
		pv.Inverse = &delegation.ChangeOp{Kind: delegation.KindScreenLayout, Args: mustJSON(map[string]any{"screen": t.ref.String(), "layout": cards})}
	case others == 0 && t.s.Mode() == sl.ModeTiled && !floats:
		n, _ := sl.SeenTiled(t.s, d.seen)
		pv.Inverse = &delegation.ChangeOp{Kind: delegation.KindScreenLayout, Args: mustJSON(map[string]any{"screen": t.ref.String(), "layout": n})}
	default:
		pv.UndoByHand = "arrange " + t.words() + " back by hand"
	}
}

// screenSet: screen.set {screen, name?, icon?, mode?}.
func (d *screenDesc) screenSet(op delegation.ChangeOp) (screenLine, error) {
	var a delegation.ScreenSetArgs
	if err := strictArgs(op.Args, &a); err != nil {
		return screenLine{}, err
	}
	if a.Name == nil && a.Icon == nil && a.Mode == "" {
		return screenLine{}, errors.New("nothing to change: give name, icon or mode")
	}
	t, err := d.target(a.Screen)
	if err != nil {
		return screenLine{}, err
	}
	if t.ref.Whose == "default" && (a.Name != nil || a.Icon != nil) {
		return screenLine{}, errors.New("the workspace default screen has no name or emoji of its own: only its mode is set")
	}
	next := t.s.Clone()
	inv := map[string]any{"screen": t.ref.String()}
	invOK := true
	var first, rest []string // the change in a sentence of its own, and as more of the same sentence
	meta := map[string]any{}
	if a.Name != nil {
		name, err := sl.CleanName(*a.Name)
		if err != nil {
			return screenLine{}, err
		}
		if name != t.s.Name() {
			next.Set("name", name)
			meta["name"] = name
			first = append(first, fmt.Sprintf("Rename %s to “%s”", t.words(), name))
			rest = append(rest, fmt.Sprintf("rename it to “%s”", name))
			if old, err := sl.CleanName(t.s.Name()); err == nil && old == t.s.Name() {
				inv["name"] = old
			} else {
				invOK = false
			}
		}
	}
	if a.Icon != nil && *a.Icon != t.s.Icon() {
		if *a.Icon != "" && !ValidScreenIcon(*a.Icon) {
			return screenLine{}, errors.New(`icon is one emoji, or "" to take it off`)
		}
		if *a.Icon == "" {
			next.Del("icon")
			first = append(first, "Take the emoji off "+t.words())
			rest = append(rest, "take its emoji off")
		} else {
			next.Set("icon", *a.Icon)
			first = append(first, "Give "+t.words()+" the emoji "+*a.Icon)
			rest = append(rest, "give it the emoji "+*a.Icon)
		}
		meta["icon"] = *a.Icon
		if old := t.s.Icon(); old == "" || ValidScreenIcon(old) {
			inv["icon"] = old
		} else {
			invOK = false
		}
	}
	if a.Mode != "" {
		switch {
		case t.s.Phone() || a.Mode == sl.ModeMobile:
			return screenLine{}, errors.New("a phone screen never becomes a web screen, nor back: make a new screen instead")
		case !slices.Contains(sl.WebModes, a.Mode):
			return screenLine{}, errors.New(`mode is "tiled", "doc", "fixed" or "canvas"`)
		}
		if a.Mode != t.s.Mode() {
			if a.Mode == sl.ModeCanvas {
				next.Del("mode")
			} else {
				next.Set("mode", a.Mode)
			}
			meta["mode"] = a.Mode
			was := fmt.Sprintf("%s (it is %s now)", sl.ModeWords(a.Mode), modeNow(t.s.Mode()))
			first = append(first, "Make "+t.words()+" "+was)
			rest = append(rest, "make it "+was)
			inv["mode"] = t.s.Mode()
		}
	}
	if len(first) == 0 {
		return screenLine{}, errors.New("nothing changes: the screen is so already")
	}
	pv := delegation.ChangePreview{Line: strings.Join(append(first[:1], rest[1:]...), "; ")}
	shown := func(s sl.Screen) json.RawMessage {
		m := map[string]any{"name": sl.ShownName(s.Name()), "mode": s.Mode()}
		if s.Icon() != "" {
			m["icon"] = s.Icon()
		}
		return mustJSON(m)
	}
	pv.Before, pv.After = shown(t.s), shown(next)
	pv.BeforeText = sl.ModeWords(t.s.Mode()) + ", “" + sl.ShownName(t.s.Name()) + "”"
	pv.AfterText = sl.ModeWords(next.Mode()) + ", “" + sl.ShownName(next.Name()) + "”"
	pv.Pin = t.pin()
	if invOK {
		pv.Inverse = &delegation.ChangeOp{Kind: delegation.KindScreenSet, Args: mustJSON(inv)}
	} else {
		pv.UndoByHand = "change " + t.words() + " back by hand"
	}
	d.rights(t, &pv, true, t.ref.Org)
	d.shared(&pv, t.ref.Whose, t.ref.Org)
	if t.ref.Whose == "org" { // meta-only: never a revision (D55)
		body := map[string]any{"id": t.ref.ID, "org": t.ref.Org}
		for k, v := range meta {
			body[k] = v
		}
		pv.Call = orgCall(body)
		return screenLine{pv: pv, ref: t.ref.String()}, nil
	}
	return d.write(t, next, pv)
}

// modeNow is a screen's mode as "it is … now" says it.
func modeNow(mode string) string {
	switch mode {
	case sl.ModeTiled, sl.ModeFixed:
		return sl.ModeWords(mode)
	}
	return "a " + sl.ModeWords(mode)
}

// write is how a line that changes t to next is applied: the person's own
// layout with next in place (ApplyOwnScreen), the org screen's tiles and
// arrangement at the revision it was described at, or the default whole.
func (d *screenDesc) write(t screenTarget, next sl.Screen, pv delegation.ChangePreview) (screenLine, error) {
	out := screenLine{ref: t.ref.String()}
	switch t.ref.Whose {
	case "me":
		l, ok := t.layout.With(next)
		if !ok {
			return screenLine{}, fmt.Errorf("no screen %s among your screens", t.ref)
		}
		out.next, out.ch = mustJSON(l), obs.LayoutChange{Screen: t.ref.ID, Before: mustJSON(t.s), After: mustJSON(next)}
		pv.Call = ownCall(out.ref)
	case "org":
		body := map[string]any{"id": t.ref.ID, "org": t.ref.Org, "tiles": next.Get("tiles"), "rev": t.org.Rev}
		if next.Has("arrange") {
			body["arrange"] = next.Get("arrange")
		}
		if next.Mode() != t.s.Mode() {
			body["mode"] = next.Mode()
		}
		pv.Call = orgCall(body)
	default:
		pv.Call = delegation.AdminCall{Method: http.MethodPut, Path: "/screens/default", Body: mustJSON(next)}
	}
	out.pv = pv
	return out, nil
}
