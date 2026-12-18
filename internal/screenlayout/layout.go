package screenlayout

import (
	"encoding/json"
	"errors"
	"slices"
)

// Layout is a person's `layout` pref ({screens, active, side, tabOrder,
// hiddenOrg, recent, drafts}), field by field: xbind changes one screen
// (or adds one) and writes every other field back as it was.
type Layout struct{ f map[string]json.RawMessage }

// ParseLayout reads the pref's value; absent (nil) is an empty layout.
func ParseLayout(raw json.RawMessage) (Layout, error) {
	l := Layout{f: map[string]json.RawMessage{}}
	if len(raw) == 0 {
		return l, nil
	}
	if err := json.Unmarshal(raw, &l.f); err != nil {
		return Layout{}, errors.New("the layout pref is not an object")
	}
	if l.f == nil {
		l.f = map[string]json.RawMessage{}
	}
	return l, nil
}

// MarshalJSON writes the layout's fields.
func (l Layout) MarshalJSON() ([]byte, error) { return json.Marshal(l.f) }

// Screens are the layout's screens in order (an entry that isn't an
// object is left out here, and written back as it was).
func (l Layout) Screens() []Screen {
	var raws []json.RawMessage
	_ = json.Unmarshal(l.f["screens"], &raws)
	var out []Screen
	for _, r := range raws {
		if s, err := ParseScreen(r); err == nil {
			out = append(out, s)
		}
	}
	return out
}

// Screen is the screen with that id (false: none).
func (l Layout) Screen(id string) (Screen, bool) {
	for _, s := range l.Screens() {
		if s.ID() == id {
			return s, true
		}
	}
	return Screen{}, false
}

// Active is the layout's active screen id.
func (l Layout) Active() string {
	var a string
	_ = json.Unmarshal(l.f["active"], &a)
	return a
}

// rawScreens are the stored entries as they are.
func (l Layout) rawScreens() []json.RawMessage {
	var raws []json.RawMessage
	_ = json.Unmarshal(l.f["screens"], &raws)
	return raws
}

// idOf is an entry's id and whether it is a phone screen; ok false: the
// entry is no screen (not an object).
func idOf(raw json.RawMessage) (id string, phone, ok bool) {
	var s map[string]any
	if json.Unmarshal(raw, &s) != nil || s == nil {
		return "", false, false
	}
	id, _ = s["id"].(string)
	return id, s["mode"] == ModeMobile, true
}

// With is the layout with s in place of the screen of its id; every other
// entry and field as it was. false: there is no such screen.
func (l Layout) With(s Screen) (Layout, bool) {
	raws := l.rawScreens()
	for i, r := range raws {
		if id, _, ok := idOf(r); ok && id == s.ID() {
			out := l.clone()
			raws = slices.Clone(raws)
			raws[i] = mustRaw(s)
			out.f["screens"] = mustRaw(raws)
			return out, true
		}
	}
	return l, false
}

func (l Layout) clone() Layout {
	out := Layout{f: map[string]json.RawMessage{}}
	for k, v := range l.f {
		out.f[k] = v
	}
	return out
}

// Add is the layout with a new screen filed where the shell's own "new
// screen" and the mobile writer file one: a web screen after the last web
// screen (the shell writes its web screens before the phone ones; the tab
// order puts a screen it doesn't list last), a phone screen last. A
// layout without a web screen gets home() first — the Home the shell and
// the mobile writer seed — and `active` names that Home; otherwise
// `active` is as it was (D281: nothing moves under a person), unless it
// names a phone screen or none (putMobile's rule). seeded: home was added
// (nil home: none is).
func (l Layout) Add(s Screen, home func() Screen) (out Layout, seeded bool) {
	raws := slices.Clone(l.rawScreens())
	lastWeb, webs := -1, 0
	for i, r := range raws {
		if _, phone, ok := idOf(r); ok && !phone {
			lastWeb, webs = i, webs+1
		}
	}
	entry := mustRaw(s)
	if s.Phone() {
		raws = append(raws, entry)
	} else {
		raws = slices.Insert(raws, lastWeb+1, entry)
	}
	out = l.clone()
	if webs == 0 && home != nil {
		h := home()
		raws = slices.Insert(raws, 0, mustRaw(h))
		out.f["active"] = mustRaw(h.ID())
		seeded = true
	}
	out.f["screens"] = mustRaw(raws)
	if _, has := out.f["active"]; has {
		a := out.Active()
		named, ok := out.Screen(a)
		if !ok || named.Phone() {
			var pick string
			for _, x := range out.Screens() {
				if !x.Phone() && !x.Parked() {
					pick = x.ID()
					break
				}
			}
			if pick == "" {
				for _, x := range out.Screens() {
					if !x.Phone() {
						pick = x.ID()
						break
					}
				}
			}
			out.f["active"] = mustRaw(pick)
		}
	}
	return out, seeded
}

// HomeScreen is mobile-screens.js homeScreen: the web Home a layout
// without one gets — the workspace default screen's tiles the person may
// read, its blocks, mode and arrange. def is the default ({tiles, blocks?,
// mode?, arrange?}; nil: none).
func HomeScreen(id string, def json.RawMessage, readable func(string) bool) Screen {
	h := NewScreen()
	h.Set("id", id)
	h.Set("name", "Home")
	d, err := ParseScreen(def)
	if err != nil {
		h.SetTiles(nil)
		return h
	}
	var tiles []Tile
	for _, t := range d.Tiles() {
		if t.Path != "" && (readable == nil || readable(t.Path)) {
			tiles = append(tiles, t)
		}
	}
	h.SetTiles(tiles)
	if len(tiles) == 0 {
		return h
	}
	var blocks []json.RawMessage
	if json.Unmarshal(d.Get("blocks"), &blocks) == nil && len(blocks) > 0 {
		h.f["blocks"] = d.Get("blocks")
	}
	if m := d.str("mode"); m == ModeFixed || m == ModeDoc || m == ModeTiled {
		h.Set("mode", m)
	}
	if a := d.Arrange(); len(a) > 0 {
		h.Set("arrange", a)
	}
	return h
}

// Put is the layout with s in place of the screen of its id, else filed as
// Add files a new one — never with a Home seeded (a stale client's body
// that lacks a screen a line made: the stale-save rule, obs/layoutwrite.go).
func (l Layout) Put(s Screen) Layout {
	if out, ok := l.With(s); ok {
		return out
	}
	out, _ := l.Add(s, nil)
	return out
}
