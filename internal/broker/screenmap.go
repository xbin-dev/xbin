package broker

// screenmap.go — the screens a person's workspace agent reads (D362):
// /delegate/map's screens, and GET /screens as a delegate reads it.

import (
	"encoding/json"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	sl "github.com/xbin-dev/xbin/internal/screenlayout"
)

// AgentScreens lists the screens p sees — their own (from their layout
// pref, when own: their "Let my agent see and arrange my screens" is on),
// the workspace default and their orgs' — as a layout needs them, less the
// tiles hide reports (the server's: what the conversation may not see):
//
//	{ref, id, name, for: "me" | "org:<id>" | "everyone", org?, phone?, mode,
//	 icon?, tiles: [paths, reading order], others?: n, canEdit, layout?}
//
// layout is the arrangement in the layout language a line writes (a Tiled
// screen's rows and columns, a phone screen's cards; absent for Document,
// Fixed width and Canvas), others the count of the tiles left out — never
// one of them named; a screen's text blocks are never in it.
func (b *Broker) AgentScreens(p auth.Principal, hide func(tile string) bool, own bool) []map[string]any {
	d := screenDesc{b: b, p: p, sees: func(t string) bool { return !hide(t) }}
	out := []map[string]any{}
	row := func(ref delegation.ScreenRef, s sl.Screen, whose string, canEdit bool) map[string]any {
		tiles, others, _ := d.arrangement(s)
		if tiles == nil {
			tiles = []string{}
		}
		r := map[string]any{"ref": ref.String(), "id": s.ID(), "name": s.Name(), "for": whose, "mode": s.Mode(), "tiles": tiles, "canEdit": canEdit}
		if ref.Whose == "default" {
			r["id"], r["name"] = "default", "Default"
		}
		if s.Phone() {
			r["phone"] = true
			cards, _ := sl.SeenCards(s, d.seen, d.card)
			if cards == nil {
				cards = []sl.Card{}
			}
			r["layout"] = cards
		} else if s.Mode() == sl.ModeTiled {
			n, _ := sl.SeenTiled(s, d.seen)
			r["layout"] = n
		}
		if s.Icon() != "" {
			r["icon"] = s.Icon()
		}
		if others > 0 {
			r["others"] = others
		}
		return r
	}
	if own {
		raw, _ := b.obs.ReadOwnLayout(ownUser(p))
		l, _ := sl.ParseLayout(raw)
		for _, s := range l.Screens() {
			if ref, ok := delegation.ParseScreenRef("me/" + s.ID()); ok {
				out = append(out, row(ref, s, "me", true))
			}
		}
	}
	doc, err := b.screensRead()
	if err != nil {
		return out
	}
	if s, err := sl.ParseScreen(doc.Default); err == nil {
		out = append(out, row(delegation.ScreenRef{Whose: "default"}, s, "everyone", b.IsAdmin(p)))
	}
	memb, admin := b.membershipsOf(p), b.IsAdmin(p)
	for _, os := range doc.Org {
		m, ok := memb[os.Org]
		if !(ok && !m.Suspended || admin) {
			continue
		}
		_, canEdit := orgScreenMay(admin, m, os)
		t, err := d.target("org/" + os.Org + "/" + os.ID)
		if err != nil {
			continue
		}
		r := row(t.ref, t.s, "org:"+os.Org, canEdit)
		r["org"] = os.Org
		out = append(out, r)
	}
	return out
}

// agentArrange is a screen's arrange as a delegate reads it beside tiles
// (its tiles already filtered): the Tiled tree without a leaf that isn't
// among them (each one's space to what shared it) — a leaf is a tile's
// path; every other field as stored.
func agentArrange(tiles, arrange json.RawMessage) json.RawMessage {
	var a map[string]json.RawMessage
	if json.Unmarshal(arrange, &a) != nil || a == nil {
		return arrange
	}
	t, has := a["tiling"]
	if !has {
		return arrange
	}
	var rows []struct {
		Path string `json:"path"`
	}
	_ = json.Unmarshal(tiles, &rows)
	keep := map[string]bool{}
	for _, r := range rows {
		keep[r.Path] = true
	}
	pruned, _ := sl.Prune(sl.CleanRaw(t), func(p string) bool { return keep[p] })
	a["tiling"] = mustJSON(pruned)
	return mustJSON(a)
}
