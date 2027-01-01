package broker

// screenline.go — a plan's screen lines (D362; delegation/screenline.go,
// docs/protocol/delegation.md §Screens): screen.new, screen.layout and
// screen.set, described as the person would apply them now. The geometry
// is internal/screenlayout's; what is written where:
//
//   - the person's OWN screen ("me"): their layout pref, by xbind itself
//     when they approve (ApplyOwnScreen; obs/layoutwrite.go, D363) — a
//     personal line, never an admin's;
//   - an org's: PUT /screens/org as the approver — personal where the
//     route's own rule lets the person do it (orgScreenMay), an admin's
//     line otherwise;
//   - the workspace default: PUT /screens/default, a workspace admin's line.
//
// Tiles the conversation may not see (sees false: the server's per-tile
// agent rules, screenline.go there) stay on the screen where they are and
// are never named: not in the line, the before and after, the outline, a
// refusal or an inverse — a count at most.

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/obs"
	sl "github.com/xbin-dev/xbin/internal/screenlayout"
)

// screenLine is a described screen line: its preview and, for a line on
// the person's own screens, the layout after it and what it changed (what
// ApplyOwnScreen writes).
type screenLine struct {
	pv   delegation.ChangePreview
	next json.RawMessage
	ch   obs.LayoutChange
	ref  string // the screen's ref (a new own one's: the id it gets)
}

// screenTarget is the screen a line is on, as stored.
type screenTarget struct {
	ref     delegation.ScreenRef
	s       sl.Screen
	org     *orgScreen
	orgName string
	layout  sl.Layout // own: the person's layout
}

// the words a review names a screen by
func (t screenTarget) words() string {
	kind := "screen"
	if t.s.Phone() {
		kind = "phone screen"
	}
	name := "“" + sl.ShownName(t.s.Name()) + "”"
	switch t.ref.Whose {
	case "me":
		return "your " + kind + " " + name
	case "org":
		return "the " + kind + " " + name + " of " + t.orgName
	}
	return "the workspace default screen"
}

// screenDesc carries one description's context.
type screenDesc struct {
	b       *Broker
	p       auth.Principal
	planned []delegation.PlannedTile
	sees    func(string) bool
	own     json.RawMessage // the person's layout as read (ApplyOwnScreen: under the lock)
	newID   func() string
}

var errScreenNotPlan = errors.New("a screen line is a plan's line: propose it as a plan")

// PreviewScreen describes a screen line of a plan as person p would apply
// it now; planned are the tiles earlier lines make, sees whether the
// conversation may see (and use) a tile — the server's per-tile agent
// rules. Nothing is changed.
func (b *Broker) PreviewScreen(p auth.Principal, op delegation.ChangeOp, planned []delegation.PlannedTile, sees func(string) bool) (delegation.ChangePreview, error) {
	if p.Component != "" || p.Agent != "" || p.Impersonator != "" || p.UserID == "" && !p.Owner {
		return delegation.ChangePreview{}, errors.New("an admin change is described for the person who would apply it")
	}
	d := screenDesc{b: b, p: p, planned: planned, sees: sees, newID: newScreenID}
	if delegation.ScreenOwn(op) {
		raw, err := b.obs.ReadOwnLayout(ownUser(p))
		if err != nil {
			return delegation.ChangePreview{}, errors.New("your screens can't be read now")
		}
		d.own = raw
	}
	l, err := d.describe(op)
	if err == nil {
		slices.Sort(l.pv.Warnings)
		slices.Sort(l.pv.Notes)
	}
	return l.pv, err
}

// ownUser is the bucket a person's own screens are in: their id, "root"
// for the owner under --no-auth (obs's prefsKeys).
func ownUser(p auth.Principal) string {
	if p.UserID == "" {
		return "root"
	}
	return p.UserID
}

// newScreenID is an id as the shell makes one: seven base-36 characters.
func newScreenID() string {
	const digits = "0123456789abcdefghijklmnopqrstuvwxyz"
	var b strings.Builder
	for i := 0; i < 7; i++ {
		n, _ := rand.Int(rand.Reader, big.NewInt(36))
		b.WriteByte(digits[n.Int64()])
	}
	return b.String()
}

func (d *screenDesc) describe(op delegation.ChangeOp) (screenLine, error) {
	switch op.Kind {
	case delegation.KindScreenNew:
		return d.screenNew(op)
	case delegation.KindScreenLayout:
		return d.screenLayout(op)
	case delegation.KindScreenSet:
		return d.screenSet(op)
	}
	return screenLine{}, fmt.Errorf("no such kind of screen line: %s", op.Kind)
}

// ---- the tiles a line names ----

// named checks the tiles a layout names: each one a tile the person may
// read, or one an earlier line of the plan makes (one answer for a tile
// that isn't there and one they can't see). The existing ones are the
// line's Tiles, which the server holds to the conversation's rules.
func (d *screenDesc) named(pv *delegation.ChangePreview, tiles []string) error {
	for _, t := range tiles {
		if pt, ok := plannedTile(d.planned, t); ok {
			if !slices.Contains(pv.Uses, pt.N) {
				pv.Uses = append(pv.Uses, pt.N)
			}
			pv.Deferred = true
			continue
		}
		c, ok := d.b.Reg.Component(t)
		if !ok || c.IsTemplate() || !d.p.CanReadTile(t) {
			return fmt.Errorf("no tile %s that you can see: a screen holds tiles of the workspace (or one an earlier line of the plan makes)", t)
		}
		pv.Tiles = append(pv.Tiles, t)
	}
	return nil
}

// card is what a tile's manifest says of its card (the clamp's inputs).
func (d *screenDesc) card(path string) sl.TileCard {
	c, ok := d.b.Reg.Component(path)
	if !ok {
		return sl.TileCard{}
	}
	out := sl.TileCard{Native: c.Native != ""}
	if c.Mobile != nil && c.Mobile.Card != nil {
		k := c.Mobile.Card
		out.Card = &sl.CardBox{Span: k.Span, Rows: int(k.Rows)}
		if k.Min != nil {
			out.Min = &sl.CardBox{Span: k.Min.Span, Rows: int(k.Min.Rows)}
		}
		if k.Max != nil {
			out.Max = &sl.CardBox{Span: k.Max.Span, Rows: int(k.Max.Rows)}
		}
	}
	return out
}

// seen is d.sees for a tile on a screen: one that exists, the person may
// read, and the conversation may see and use.
func (d *screenDesc) seen(t string) bool {
	if _, ok := plannedTile(d.planned, t); ok {
		return true
	}
	c, ok := d.b.Reg.Component(t)
	return ok && !c.IsTemplate() && d.p.CanReadTile(t) && (d.sees == nil || d.sees(t))
}

// ---- the screen a line is on ----

// target finds the screen ref names, as the person sees it (one answer for
// a screen that isn't there and one they can't see).
func (d *screenDesc) target(ref string) (screenTarget, error) {
	r, ok := delegation.ParseScreenRef(ref)
	if !ok {
		return screenTarget{}, errors.New(`screen is a ref: "me/<id>" (one of your screens), "org/<org>/<id>" or "default"`)
	}
	t := screenTarget{ref: r}
	switch r.Whose {
	case "me":
		l, err := sl.ParseLayout(d.own)
		if err != nil {
			return t, err
		}
		s, ok := l.Screen(r.ID)
		if !ok {
			return t, fmt.Errorf("no screen %s among your screens", r)
		}
		t.s, t.layout = s, l
		return t, nil
	}
	doc, err := d.b.screensRead()
	if err != nil {
		return t, errors.New("the workspace's screens can't be read now")
	}
	if r.Whose == "default" {
		if len(doc.Default) == 0 || strings.TrimSpace(string(doc.Default)) == "null" {
			return t, errors.New(`there is no workspace default screen: screen.new {for: "everyone"} makes it`)
		}
		if t.s, err = sl.ParseScreen(doc.Default); err != nil {
			return t, errors.New("the workspace default screen is not one xbind can read")
		}
		return t, nil
	}
	m, member := d.b.membershipsOf(d.p)[r.Org]
	for i := range doc.Org {
		os := doc.Org[i]
		if os.ID != r.ID || os.Org != r.Org || !(member && !m.Suspended || d.b.IsAdmin(d.p)) {
			continue
		}
		t.org = &os
		raw := map[string]any{"id": os.ID, "name": os.Name, "tiles": json.RawMessage(nonNull(os.Tiles, "[]"))}
		if os.Mode != "" {
			raw["mode"] = os.Mode
		}
		if os.Icon != "" {
			raw["icon"] = os.Icon
		}
		if len(os.Arrange) > 0 {
			raw["arrange"] = os.Arrange
		}
		if len(os.Blocks) > 0 {
			raw["blocks"] = os.Blocks
		}
		t.s, _ = sl.ParseScreen(mustJSON(raw))
		t.orgName = d.b.orgName(os.Org)
		return t, nil
	}
	return t, fmt.Errorf("no screen %s that you can see", r)
}

func nonNull(raw json.RawMessage, def string) json.RawMessage {
	if len(raw) == 0 || strings.TrimSpace(string(raw)) == "null" {
		return json.RawMessage(def)
	}
	return raw
}

// orgName is how a review names an org: its name, else its id.
func (b *Broker) orgName(id string) string {
	if b.Users != nil {
		if o, ok := b.Users.Org(id); ok && strings.TrimSpace(o.Name) != "" {
			return sl.ShownName(o.Name)
		}
	}
	return id
}

// rights marks pv as the person may apply it: an own screen is theirs; an
// org's by the route's rule (orgScreenMay) — as a member, else a workspace
// admin's line, else an admin's they ask for; the default a workspace
// admin's. meta: the line changes what only the org's admins change.
func (d *screenDesc) rights(t screenTarget, pv *delegation.ChangePreview, meta bool, org string) {
	switch t.ref.Whose {
	case "me":
		return
	case "default":
		pv.Admin = true
		return
	}
	cur := orgScreen{}
	if t.org != nil {
		cur = *t.org
	}
	m, member := d.b.membershipsOf(d.p)[org]
	mayMeta, mayContent := orgScreenMay(false, m, cur)
	if !member || m.Suspended || meta && !mayMeta || !meta && !mayContent {
		pv.Admin = true // a workspace admin's line (the route lets them), or one to ask an admin for
	}
}

// pin is what a line on t was described from: the screen as stored, hashed
// (an org's row with its revision) — the line is stale once it moves. Of a
// person's own screen all but what the shell writes when they only look at
// it, which no line says or changes: whether it is among their tabs
// (parked: bx-shell.js _openScreen sets it, also right after the Apply that
// made the screen; a phone screen is always parked), and which window is in
// front (a floating one's z: a click in it).
func (t screenTarget) pin() string {
	if t.org != nil {
		return delegation.BodyHash(mustJSON(*t.org))
	}
	if t.ref.Whose != "me" {
		return delegation.BodyHash(mustJSON(t.s))
	}
	s := t.s.Clone()
	if !s.Phone() {
		s.Del("parked")
	}
	tiles, lifted := s.Tiles(), false
	for _, x := range tiles {
		var f map[string]json.RawMessage
		if json.Unmarshal(x.Raw["float"], &f) != nil || f["z"] == nil {
			continue
		}
		delete(f, "z")
		x.Raw["float"], lifted = mustJSON(f), true
	}
	if lifted {
		s.SetTiles(tiles)
	}
	return delegation.BodyHash(mustJSON(s))
}

// shared warns of a line on a screen other people see: it starts unticked.
func (d *screenDesc) shared(pv *delegation.ChangePreview, whose, org string) {
	switch whose {
	case "org":
		pv.Warnings = append(pv.Warnings, "SHARED: everyone in "+d.b.orgName(org)+" sees this screen: the change is theirs too")
	case "default":
		pv.Warnings = append(pv.Warnings, "EVERYONE: every new person starts with this screen as their Home")
	}
}

// tileList is a before or after: the tiles the conversation sees, in
// order, and how many others there are.
func tileList(tiles []string, others int) json.RawMessage {
	if tiles == nil {
		tiles = []string{}
	}
	m := map[string]any{"tiles": tiles}
	if others > 0 {
		m["others"] = others
	}
	return mustJSON(m)
}

// arrangement is what the conversation sees of a screen: the tiles in
// order, the count of the others, and the outline.
func (d *screenDesc) arrangement(s sl.Screen) (tiles []string, others int, text string) {
	switch {
	case s.Phone():
		cards, kept := sl.SeenCards(s, d.seen, d.card)
		for _, c := range cards {
			tiles = append(tiles, c.Tile)
		}
		return tiles, kept, sl.WithKept(sl.OutlineCards(cards), kept)
	case s.Mode() == sl.ModeTiled:
		n, kept := sl.SeenTiled(s, d.seen)
		order, _ := sl.SeenOrder(s, d.seen)
		return order, kept, sl.WithKept(sl.OutlineWeb(n), kept)
	}
	order, kept := sl.SeenOrder(s, d.seen)
	return order, kept, sl.WithKept(sl.OutlineOrder(order), kept)
}

// placesNote is what a line on a Document, Fixed width or Canvas screen
// says: the mode places the tiles.
func placesNote(mode string) string {
	return "the screen is " + sl.ModeWords(mode) + ": its mode places the tiles by its own rule (drag to arrange, or make the screen Tiled)"
}

// orgCall is the PUT /screens/org of a line on an org screen.
func orgCall(body map[string]any) delegation.AdminCall {
	return delegation.AdminCall{Method: http.MethodPut, Path: "/screens/org", Body: mustJSON(body)}
}

// ownCall is the audit's name for a write of the person's own layout.
func ownCall(ref string) delegation.AdminCall {
	return delegation.AdminCall{Method: http.MethodPut, Path: "/prefs/layout", Body: mustJSON(map[string]string{"screen": ref})}
}
