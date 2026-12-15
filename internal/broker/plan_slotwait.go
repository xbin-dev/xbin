package broker

// plan_slotwait.go — a plan's binding of a slot that is still to be declared
// (D279; docs/protocol/delegation.md §Plans → Lines that wait). The mirror
// of D243's provide wait: "make a bot tile that reads tile A" is a creation,
// the bot's tile agent, and a binding of a slot the bot has not declared yet
// — its coding agent is still to write the manifest. Approved on the plan's
// one review, xbind applies the binding by itself once the tile declares
// exactly that slot (planwait.go in the server does the looking).
//
// A binding is a slot wait when all of these hold, and is blocked
// otherwise:
//
//   - one provider, no route, not a remove;
//   - its tile is one an earlier line creates or one that exists, and an
//     earlier line starts a tile agent in it;
//   - the tile's manifest (the template's, for a planned tile) declares no
//     interface slot and no exposes entry of that name;
//   - the provider is a tile (one that exists, or one an earlier line
//     creates) with exactly one http provide, not by instance — the binding
//     is pinned to that provide as it stands: its service and its role (a
//     line that says what its provider is to provide, D336, must say
//     exactly that: plan_bothwait.go has the line whose provider is still
//     to provide it);
//   - its person can apply it themselves: it is personal (they own both
//     tiles), or it takes an admin's rights and they are an admin who can
//     use them (mayApplyAdmin; the line is then admin, applied with a
//     recent sign-in and checked again, with their rights then, when it
//     applies). The LLM connector is never bound ahead.
//
// The approved role stays the binding's limit (cappedRole, BindingCaps), as
// a provide wait's does: a provider that later declares a wider role grants
// no more through this binding.

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/registry"
)

// slotWaitProvider: ref is a provider a slot wait may be judged against —
// a tile (one that exists, or one an earlier line creates) or one of
// xbind's own services (which takes an admin's rights, and is refused as
// that). Anything else is no slot wait: the line is blocked as ever.
func (b *Broker) slotWaitProvider(planned []delegation.PlannedTile, ref string) bool {
	if _, builtin := httpBuiltins[ref]; builtin {
		return true
	}
	prov, _ := splitRef(ref)
	if _, ok := plannedTile(planned, prov); ok {
		return true
	}
	_, ok := b.Reg.Component(prov)
	return ok && prov != ""
}

// httpProvides are c's provides of kind http, by name (sorted).
func httpProvides(c *registry.Component) []string {
	var out []string
	for name, def := range c.Manifest.Provides {
		if def.Kind == "http" {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// previewSlotWait describes binding.set {component, slot, provider: ref}
// whose tile (comp when an earlier line creates it) declares no such slot
// yet and whose start line st starts a tile agent in it: a slot wait, or
// blocked with xbind's words for why not. pv is the line as
// previewPlannedBinding set it up (its call, uses, tiles, before, after).
func (b *Broker) previewSlotWait(p auth.Principal, pv delegation.ChangePreview, body bindingBody, ref string,
	comp delegation.PlannedTile, compPlanned bool, planned []delegation.PlannedTile, starts []delegation.PlannedStart, st delegation.PlannedStart) (delegation.ChangePreview, error) {
	// blocked: nothing vouches for it (never a personal line); later — xbind's
	// words say to propose it again: the agent reads them, and the line is
	// never offered to Ask an admin (describePlan)
	block := func(later bool, format string, args ...any) (delegation.ChangePreview, error) {
		pv.Blocked, pv.After, pv.AfterText = fmt.Sprintf(format, args...), pv.Before, pv.BeforeText
		pv.Admin = true
		if later {
			pv.Later = pv.Blocked
		}
		return pv, nil
	}
	const byInstance = " — a plan binds a new tile's http slots, to tiles and to the LLM connector; propose this once the tile exists"
	if _, builtin := httpBuiltins[ref]; builtin {
		// the LLM connector spends the workspace's quota: a workspace admin's
		// to bind (D226), on a slot that is there — never ahead
		return block(true, "%s has not declared %s yet, and a binding of the workspace's LLM connector never waits for a tile to be built. Propose it again, in a plan of its own, once %s declares %s",
			body.Component, body.Slot, body.Component, body.Slot)
	}
	prov, inst := splitRef(ref)
	switch {
	case prov == body.Component:
		return block(false, "a component can't be its own provider")
	case inst != "":
		return block(false, "%s is bound by instance (%s#<instance>)%s", prov, prov, byInstance)
	}
	var pc *registry.Component
	pt, provPlanned := plannedTile(planned, prov)
	if provPlanned {
		pc = plannedComponent(pt)
	} else {
		var ok bool
		if pc, ok = b.Reg.Component(prov); !ok {
			return block(false, "no such provider: %s", prov)
		}
		if power := b.powerOf(prov); len(power) > 0 {
			pv.Warnings = append(pv.Warnings, fmt.Sprintf("%s holds %s: whatever its API does with that, %s can now ask it to do", prov, strings.Join(power, ", "), body.Component))
		}
	}
	// exactly one http provide: what the slot is bound to, and pinned to
	https := httpProvides(pc)
	switch {
	case len(https) == 0:
		if _, built := startIn(starts, prov); built { // both ends unbuilt, and the line doesn't say what the provider is to provide
			// (a line that says it waits for both: D336, plan_bothwait.go — the agent reads how)
			return block(true, "%s has not declared %s and %s provides nothing yet. To wait for both, say on this line what %s is to provide: \"provides\": {\"service\": <a name, such as %s>, \"role\": <reader if left out>}. Or propose it again, in a plan of its own, once one of them is built",
				body.Component, body.Slot, prov, prov, body.Slot)
		}
		return block(true, "%s provides no http interface: a slot that is still to be declared can be bound ahead only to a tile that provides one. Propose it again once %s does", prov, prov)
	case len(https) > 1:
		services := make([]string, 0, len(https))
		for _, name := range https {
			services = append(services, cmp.Or(pc.Manifest.Provides[name].Service, name))
		}
		slices.Sort(services)
		return block(true, "%s provides several http services (%s): a slot that is still to be declared can be bound ahead only to a tile that provides one. Propose it again, in a plan of its own, once %s declares %s",
			prov, strings.Join(services, ", "), body.Component, body.Slot)
	}
	pd := pc.Manifest.Provides[https[0]]
	if pd.Instances {
		return block(false, "%s is bound by instance (%s#<instance>)%s", prov, prov, byInstance)
	}
	if a := body.provides; a != nil && (pd.Service != a.Service || provideRole(pd) != a.Role) {
		// the line says what its provider is to provide (D336), and it
		// provides something else: a slot wait is pinned to what stands, so
		// what the line says is never a way past that — the agent reads why
		return block(true, "%s provides %s for the role %s, not what this line says it is to provide (%s for the role %s): leave \"provides\" out, or say what %s provides",
			prov, cmp.Or(pd.Service, "an http interface of no service"), provideRole(pd), a.Service, a.Role, prov)
	}
	owns := b.planOwns(p, planned)
	personal := owns(body.Component) && owns(prov)
	if !personal && !b.mayApplyAdmin(p) {
		// only a binding its person can apply themselves waits (as a
		// provide wait, plan.go): one that would need someone else's rights
		// is a line of a later review
		return block(true, "%s has not declared %s yet, and this binding takes an admin's rights — only a binding you can apply yourself may wait for a tile to be built. Propose it again, in a plan of its own, once %s declares %s",
			body.Component, body.Slot, body.Component, body.Slot)
	}
	// both ends keep each person's data apart: the approval warning of a call grant (partitionGrantWarning)
	fromPart := compPlanned && comp.Partitioned
	if !compPlanned {
		_, fromPart, _ = b.tilePartitioning(body.Component)
	}
	if toPart := provPlanned && pt.Partitioned || !provPlanned && b.edgeTile(prov) != ""; fromPart && toPart {
		if warn := b.partitionEdgeWarning(body.Component, prov); !slices.Contains(pv.Warnings, warn) {
			pv.Warnings = append(pv.Warnings, warn)
		}
	}
	w := delegation.PlanWait{On: delegation.WaitOnSlot, Component: body.Component, Slot: body.Slot, Tile: prov, Kind: "http", Service: pd.Service, Role: provideRole(pd)}
	if st.N > 0 && !slices.Contains(pv.Uses, st.N) {
		pv.Uses = append(pv.Uses, st.N)
		slices.Sort(pv.Uses)
	}
	pv.Waits, pv.Deferred, pv.Admin = &w, true, !personal
	pv.Pin = delegation.BodyHash(mustJSON(w))
	pv.AfterText = prov + ", once " + body.Component + " declares " + body.Slot
	pv.Effects = slotWaitWords(w, !personal)
	if cur := b.Reg.Workspace().Bindings[body.Component][body.Slot]; len(cur) == 0 {
		pv.Inverse = &delegation.ChangeOp{Kind: ChangeBindingRemove, Args: mustJSON(map[string]string{"component": body.Component, "slot": body.Slot})}
	}
	return pv, nil
}

// slotWaitWords are xbind's sentences for a slot wait (w): what it waits
// for, that only exactly that is bound, how long — for a line that takes an
// admin's rights (admin), that those are read again then — and what the
// binding does once made.
func slotWaitWords(w delegation.PlanWait, admin bool) []string {
	return append(withAdminWait([]string{
		fmt.Sprintf("applies once %s declares the slot %s; nothing is bound until then", w.Component, w.Slot),
		fmt.Sprintf("xbin applies it by itself, as you, when %s's manifest declares %s as an http slot — and only that: if it declares anything else it is not bound, and you are told", w.Component, w.Slot),
		fmt.Sprintf("it waits at most %d hours after you apply this plan, then lapses", int(delegation.MaxWait/time.Hour)),
	}, admin), fmt.Sprintf("once bound: %s's backend restarts, and its code, and everyone who can change it, can call %s as %s", w.Component, w.Tile, w.Role))
}

// slotWaitStateIn is waitStateIn for a slot wait: the tile's slot as
// slotSideState judges it; held, with why, when the provider no longer
// provides what it was pinned to; gone when either tile is no more; ready
// otherwise.
func slotWaitStateIn(component func(string) (*registry.Component, bool), w delegation.PlanWait) (delegation.WaitState, string) {
	c, ok := component(w.Component)
	if !ok {
		return delegation.WaitGone, w.Component + " no longer exists"
	}
	pc, ok := component(w.Tile)
	if !ok {
		return delegation.WaitGone, w.Tile + " no longer exists"
	}
	if state, why := slotSideState(c, w); state != delegation.WaitReady {
		return state, why
	}
	// the provider, as the line was pinned to it
	differs := ""
	switch https := httpProvides(pc); {
	case len(https) == 0:
		differs = "it provides no http interface now"
	case len(https) > 1:
		differs = fmt.Sprintf("it provides %d http interfaces now, not one", len(https))
	default:
		pd := pc.Manifest.Provides[https[0]]
		switch {
		case pd.Service != w.Service:
			differs = fmt.Sprintf("its http interface is the service %q now, not %q", pd.Service, w.Service)
		case provideRole(pd) != w.Role:
			differs = fmt.Sprintf("it grants the role %q now, not %s", provideRole(pd), w.Role)
		case pd.Instances:
			differs = "it is bound by instance now"
		}
	}
	if differs != "" {
		return delegation.WaitHeld, fmt.Sprintf("%s no longer provides what it did when you approved this (%s): nothing is bound", w.Tile, differs)
	}
	return delegation.WaitReady, ""
}

// slotSideState judges the tile whose slot a slot wait — or a both-ends
// wait (D336) — binds (c, w.Component): pending while it declares nothing
// by the slot's name; held, with why, when it declares it as anything but
// an http slot of no service or of the pinned one (multi is fine); ready
// otherwise.
func slotSideState(c *registry.Component, w delegation.PlanWait) (delegation.WaitState, string) {
	def, declared := c.Manifest.Interfaces[w.Slot]
	_, exposed := c.Manifest.Exposes[w.Slot]
	switch {
	case !declared && !exposed:
		return delegation.WaitPending, ""
	case exposed:
		return delegation.WaitHeld, fmt.Sprintf("%s declares %s as an endpoint for the outside: what you approved is an http slot bound to %s", w.Component, w.Slot, w.Tile)
	case def.Kind == "":
		return delegation.WaitHeld, fmt.Sprintf("%s declares %s as a slot of no kind: what you approved is an http slot bound to %s", w.Component, w.Slot, w.Tile)
	case def.Kind != "http":
		return delegation.WaitHeld, fmt.Sprintf("%s declares %s as %s slot: what you approved is an http slot bound to %s", w.Component, w.Slot, article(def.Kind), w.Tile)
	case def.Service != "" && def.Service != w.Service:
		return delegation.WaitHeld, fmt.Sprintf("%s declares %s for the service %q: what you approved is a slot bound to %s, which provides %s", w.Component, w.Slot, def.Service, w.Tile, cmp.Or(w.Service, "an http interface"))
	}
	return delegation.WaitReady, ""
}
