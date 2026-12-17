package broker

// tiledelete_offer.go — what a restore offers back, judged for the person
// restoring (D351; the per-person verdict: nx-fix-b B1). A delete unbinds
// every binding and revokes every grant naming the tile, both directions,
// and records them; a restore brings the tile back and OFFERS them, never
// applies them: each is re-applied through POST /bindings and POST /grants
// as the restorer, under that route's checks.
//
// The gate stays where it was: apiBindingSet → bindingCheck (netfn.go) and
// grantMutation → grantCheck (broker.go) refuse what the person may not
// make, whatever any offer said. What this file adds is advice computed BY
// those same two functions, never a second copy of their rule: each entry
// of the offer says whether this person may re-apply it (may), and when
// not, the route's own words (why) and whether a workspace admin may
// (needsAdmin: the refusal is the authority's — a 403 to someone who is no
// workspace admin). Clients preselect the ones they may, list the rest
// apart, never ticked. The delete's preview says the same before the
// delete: which entries would need a workspace admin to put back.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/tiledelete"
)

// OfferBinding is one binding a restore offers back, with p's verdict.
type OfferBinding struct {
	tiledelete.Binding
	// May: POST /bindings would take it from this person now.
	May bool `json:"may"`
	// Why: the route's refusal, in its words (when not May).
	Why string `json:"why,omitempty"`
	// NeedsAdmin: the refusal is the authority's: a workspace admin may.
	NeedsAdmin bool `json:"needsAdmin,omitempty"`
}

// OfferGrant is one grant a restore offers back, with p's verdict.
type OfferGrant struct {
	tiledelete.Grant
	May        bool   `json:"may"`
	Why        string `json:"why,omitempty"`
	NeedsAdmin bool   `json:"needsAdmin,omitempty"`
}

// RestoreOffer is a restore's offer: the record's unbound rows, each
// judged for the restorer, and the entries only an admin puts back (told).
type RestoreOffer struct {
	Bindings []OfferBinding `json:"bindings,omitempty"`
	Grants   []OfferGrant   `json:"grants,omitempty"`
	Admin    []string       `json:"admin,omitempty"`
}

// PreviewBinding is one binding a delete unbinds, as the preview lists
// it: needsAdmin when putting it back after a restore would need a
// workspace admin, for the person previewing (why: the route's words).
type PreviewBinding struct {
	tiledelete.Binding
	NeedsAdmin bool   `json:"needsAdmin,omitempty"`
	Why        string `json:"why,omitempty"`
}

// PreviewGrant is one grant a delete revokes, as the preview lists it.
type PreviewGrant struct {
	tiledelete.Grant
	NeedsAdmin bool   `json:"needsAdmin,omitempty"`
	Why        string `json:"why,omitempty"`
}

// reapplyBinding is the body every client of the restore posts to
// POST /bindings for bd (web tile-delete-words.js offerRows, bx tdRebind):
// its ref with the route it carried, appended to the slot (add).
func reapplyBinding(bd tiledelete.Binding) bindingBody {
	var ref registry.BindRef
	_ = json.Unmarshal(bd.Ref, &ref)
	if ref.Ref == "" {
		ref.Ref = bd.Provider
	}
	return bindingBody{Component: bd.Consumer, Slot: bd.Slot, Provider: ref.Ref, Host: ref.Host, Zone: ref.Zone, Listen: ref.Listen, Add: true}
}

// reapplyRefusal is POST /bindings' (bindingCheck's) refusal of bd's
// re-apply by p, nil when it would be taken.
func (b *Broker) reapplyRefusal(p auth.Principal, bd tiledelete.Binding) *refused {
	_, why := b.bindingCheck(p, reapplyBinding(bd), false)
	return why
}

// regrantRefusal is POST /grants' (grantCheck's) refusal of g's re-apply
// by p, nil when it would be taken.
func (b *Broker) regrantRefusal(p auth.Principal, g tiledelete.Grant) *refused {
	return b.grantCheck(p, registry.Grant{From: g.From, Target: g.Target, Role: g.Role}, false)
}

// adminsAct: a refusal a workspace admin would not get — the authority's
// (both checks judge who approves before anything else, as a 403), to a
// person who is no workspace admin.
func (b *Broker) adminsAct(p auth.Principal, why *refused) bool {
	return why != nil && why.status == http.StatusForbidden && !b.IsAdmin(p)
}

// restoreOffer judges u for p after the restore, the tile back: exactly
// what POST /bindings and POST /grants would answer p now.
func (b *Broker) restoreOffer(p auth.Principal, u tiledelete.Unbound, leftOut []string) RestoreOffer {
	out := RestoreOffer{Admin: append(append([]string{}, u.Admin...), leftOut...)}
	for _, bd := range u.Bindings {
		o := OfferBinding{Binding: bd, May: true}
		if why := b.reapplyRefusal(p, bd); why != nil {
			o.May, o.Why, o.NeedsAdmin = false, why.msg, b.adminsAct(p, why)
		}
		out.Bindings = append(out.Bindings, o)
	}
	for _, g := range u.Grants {
		o := OfferGrant{Grant: g, May: true}
		if why := b.regrantRefusal(p, g); why != nil {
			o.May, o.Why, o.NeedsAdmin = false, why.msg, b.adminsAct(p, why)
		}
		out.Grants = append(out.Grants, o)
	}
	return out
}

// offerNote is the restore answer's note: how the offer is applied, and
// what of it this person may not apply.
func offerNote(o RestoreOffer) string {
	note := "what was unbound is offered: each binding and grant is re-applied through POST /bindings and POST /grants, as you"
	admin, blocked := 0, 0
	for _, bd := range o.Bindings {
		switch {
		case bd.NeedsAdmin:
			admin++
		case !bd.May:
			blocked++
		}
	}
	for _, g := range o.Grants {
		switch {
		case g.NeedsAdmin:
			admin++
		case !g.May:
			blocked++
		}
	}
	if admin > 0 {
		note += fmt.Sprintf("; %s only a workspace admin may put back (needsAdmin): left as they are, for an admin", countOf(admin, "is one", "are ones"))
	}
	if blocked > 0 {
		note += fmt.Sprintf("; %s can't be re-applied as things stand (may: false, why)", countOf(blocked, "entry", "entries"))
	}
	return note
}

// previewNeeds judges a delete's preview for p: which of what it unbinds
// would need a workspace admin to put back after a restore by p. A 403 is
// the authority's (judged before whether the binding could stand, which
// can't be read while it stands); a NEEDS AN ADMIN warning names them.
func (b *Broker) previewNeeds(p auth.Principal, bindings []tiledelete.Binding, revoked []registry.Grant) (consumers, own []PreviewBinding, grants []PreviewGrant, warning string) {
	consumers, own, grants = []PreviewBinding{}, []PreviewBinding{}, []PreviewGrant{}
	var need []string
	for _, bd := range bindings {
		o := PreviewBinding{Binding: bd}
		if why := b.reapplyRefusal(p, bd); b.adminsAct(p, why) {
			o.NeedsAdmin, o.Why = true, why.msg
			need = append(need, bindingFact(bd))
		}
		if bd.Mine {
			own = append(own, o)
		} else {
			consumers = append(consumers, o)
		}
	}
	for _, g := range revoked {
		o := PreviewGrant{Grant: tiledelete.Grant{From: g.From, Target: g.Target, Role: g.Role}}
		if why := b.regrantRefusal(p, o.Grant); b.adminsAct(p, why) {
			o.NeedsAdmin, o.Why = true, why.msg
			need = append(need, fmt.Sprintf("%s's %s access to %s", g.From, g.Role, g.Target))
		}
		grants = append(grants, o)
	}
	if len(need) > 0 {
		warning = fmt.Sprintf("NEEDS AN ADMIN: after a restore by you, %s only a workspace admin may put back: %s",
			countOf(len(need), "binding or grant", "bindings and grants"), namesWords(need, 6))
	}
	return consumers, own, grants, warning
}

// needsAdminFact is a plan line's effect for one entry its person may not
// put back after a restore.
func needsAdminFact(what string) string {
	return strings.TrimSpace(what) + ": after a restore, only a workspace admin may put it back"
}
