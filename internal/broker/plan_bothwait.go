package broker

// plan_bothwait.go — a plan's binding whose two ends are both still to be
// built (D336; docs/protocol/delegation.md §Plans → Lines that wait). "Make
// two tiles where one calls the other" is two creations, two tile agents
// and a binding between tiles neither of which declares its end yet. D279
// refused it: a slot not declared bound to a tile that provides nothing
// yet would pin nothing on either side. The line now says what its
// provider is to provide — binding.set {component, slot, provider,
// provides: {service, role?}} — and the approval is pinned to that: xbind
// applies the binding by itself once the consumer declares the slot AND
// the provider declares exactly that provide (planwait.go in the server
// does the looking), and never otherwise.
//
// A binding that says what its provider is to provide is a both-ends wait
// (wait.on "both") when all of these hold, and otherwise a slot wait held
// to exactly that provide (previewSlotWait), or blocked:
//
//   - one provider, no route, not a remove (previewPlannedBinding);
//   - its tile is one an earlier line creates or one that exists, and an
//     earlier line starts a tile agent in it; its manifest (the template's,
//     for a planned tile) declares no interface slot and no exposes entry
//     of that name — or declares it exactly as the wait accepts it (an
//     http slot of no service or of the pinned one, slotSideOpen);
//   - its provider is a tile (one that exists, or one an earlier line
//     creates), not the tile itself, not by instance, not one of xbind's
//     own services, and an earlier line starts a tile agent in it; it
//     provides no http interface yet — or exactly the one the line says,
//     as its one http provide (provideSide);
//   - its person can apply it themselves, as for a slot wait (personal, or
//     mayApplyAdmin).
//
// Either end may already be as the line pins it: a tile agent acting
// without asking (D251) may declare its end before Apply reaches the line,
// and Apply describes the line again as things stand — it must read as the
// line that was approved, or the approval would go stale for being early.
// What is pinned is the same whichever end stands: nothing but exactly the
// slot and exactly that provide is ever bound.
//
// The approved role stays the binding's limit (cappedRole, BindingCaps), as
// for the other waits.

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/registry"
)

// aheadProvide is a binding.set line's "provides" (D336): the http provide
// its provider tile is to declare — Service, granting Role ("reader" when
// the line names none, as for a provide that names none: provideRole).
type aheadProvide struct {
	Service string `json:"service"`
	Role    string `json:"role,omitempty"`
}

// providesNoWait is why a binding of what stands takes no "provides".
const providesNoWait = "\"provides\" says what a tile this plan's tile agent builds is to provide: it goes on a binding that waits for that tile — after the agent.start lines in both of its tiles. Leave it out to bind what stands"

// bindingLineArgs reads a binding line's arguments: POST /bindings' body,
// and beside it a plan's "provides" (body.provides; nil when absent), its
// names checked as a line's names are (lineNames) and its role defaulted.
func bindingLineArgs(raw json.RawMessage) (bindingBody, error) {
	var line struct {
		bindingBody
		Provides *aheadProvide `json:"provides"`
	}
	if err := strictArgs(raw, &line); err != nil {
		return bindingBody{}, err
	}
	body := line.bindingBody
	if a := line.Provides; a != nil {
		if a.Service == "" {
			return bindingBody{}, errors.New("provides names the service the provider is to provide: {\"service\": <name>, \"role\"?: <role>}")
		}
		if err := lineNames("provides.service", a.Service, "provides.role", a.Role); err != nil {
			return bindingBody{}, err
		}
		a.Role = provideRole(registry.Iface{Role: a.Role})
		body.provides = a
	}
	return body, nil
}

// withoutProvides is binding op without its "provides" (op itself when it
// has none): the binding as POST /bindings takes it.
func withoutProvides(op delegation.ChangeOp) delegation.ChangeOp {
	var args map[string]json.RawMessage
	if json.Unmarshal(op.Args, &args) != nil {
		return op
	}
	if _, ok := args["provides"]; !ok {
		return op
	}
	delete(args, "provides")
	op.Args = mustJSON(args)
	return op
}

// bothStarts are the earlier agent.start lines in both tiles of a binding
// of component to ref (both: there is one in each).
func bothStarts(starts []delegation.PlannedStart, component, ref string) (st, pst delegation.PlannedStart, both bool) {
	prov, _ := splitRef(ref)
	st, built := startIn(starts, component)
	pst, provBuilt := startIn(starts, prov)
	return st, pst, built && provBuilt && prov != ""
}

// slotSideOpen: c's slot is one a both-ends wait of service may stand on —
// still to be declared, or declared as it accepts it (slotSideState).
func slotSideOpen(c *registry.Component, slot, service string) bool {
	state, _ := slotSideState(c, delegation.PlanWait{Slot: slot, Service: service})
	return state != delegation.WaitHeld
}

// provideSide judges a both-ends wait's provider (pc, w.Tile) as it stands:
// pending while it provides no http interface; ready when its one http
// provide is the pinned service granting the pinned role, not by instance;
// held otherwise, with what it declares instead (differs).
func provideSide(pc *registry.Component, w delegation.PlanWait) (state delegation.WaitState, differs string) {
	https := httpProvides(pc)
	switch {
	case len(https) == 0:
		return delegation.WaitPending, ""
	case len(https) > 1:
		return delegation.WaitHeld, fmt.Sprintf("it provides %d http interfaces", len(https))
	}
	pd := pc.Manifest.Provides[https[0]]
	switch {
	case pd.Service != w.Service:
		return delegation.WaitHeld, fmt.Sprintf("it provides the service %q", pd.Service)
	case provideRole(pd) != w.Role:
		return delegation.WaitHeld, fmt.Sprintf("it grants the role %q", provideRole(pd))
	case pd.Instances:
		return delegation.WaitHeld, "it is bound by instance"
	}
	return delegation.WaitReady, ""
}

// previewBothWait describes binding.set {component, slot, provider: ref,
// provides} whose tile (comp when an earlier line creates it) and provider
// are each a tile an earlier line starts a tile agent in (st, pst), and
// whose slot is still to be declared or declared as the wait accepts it: a
// both-ends wait, or blocked with xbind's words for why not. pv is the line
// as previewPlannedBinding set it up (its call, uses, tiles, before, after).
func (b *Broker) previewBothWait(p auth.Principal, pv delegation.ChangePreview, body bindingBody, ref string,
	comp delegation.PlannedTile, compPlanned bool, planned []delegation.PlannedTile, st, pst delegation.PlannedStart) (delegation.ChangePreview, error) {
	// blocked: nothing vouches for it (never a personal line); later — the
	// agent reads xbind's words, which say how to mend the line or to
	// propose it again, and the line is never offered to Ask an admin
	block := func(later bool, format string, args ...any) (delegation.ChangePreview, error) {
		pv.Blocked, pv.After, pv.AfterText = fmt.Sprintf(format, args...), pv.Before, pv.BeforeText
		pv.Admin = true
		if later {
			pv.Later = pv.Blocked
		}
		return pv, nil
	}
	const byInstance = " — a plan binds a new tile's http slots, to tiles and to the LLM connector; propose this once the tile exists"
	prov, inst := splitRef(ref)
	if _, builtin := httpBuiltins[ref]; builtin {
		// (no tile agent starts in one of xbind's own services: never here — said all the same)
		return block(true, "%s is xbind's own, and a binding of it never waits for a tile to be built", ref)
	}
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
	w := delegation.PlanWait{On: delegation.WaitOnBoth, Component: body.Component, Slot: body.Slot, Tile: prov, Kind: "http", Service: body.provides.Service, Role: body.provides.Role}
	// the provider as it stands: nothing of http yet (its tile agent is to
	// write it), or exactly what the line says — anything else is not what
	// the line would pin, and the agent reads what it provides instead
	if https := httpProvides(pc); len(https) > 1 { // (as a slot wait words it)
		services := make([]string, 0, len(https))
		for _, name := range https {
			services = append(services, cmp.Or(pc.Manifest.Provides[name].Service, name))
		}
		slices.Sort(services)
		return block(true, "%s provides several http services (%s): a slot that is still to be declared can be bound ahead only to a tile that provides one. Propose it again, in a plan of its own, once %s declares %s",
			prov, strings.Join(services, ", "), body.Component, body.Slot)
	}
	if state, differs := provideSide(pc, w); state == delegation.WaitHeld {
		return block(true, "%s provides something else already (%s), not what this line says it is to provide (%s for the role %s): leave \"provides\" out, or say what %s provides",
			prov, differs, w.Service, w.Role, prov)
	}
	owns := b.planOwns(p, planned)
	personal := owns(body.Component) && owns(prov)
	if !personal && !b.mayApplyAdmin(p) {
		// only a binding its person can apply themselves waits (as a slot
		// wait): one that would need someone else's rights is a line of a
		// later review
		return block(true, "this binding waits for %s and %s to be built, and it takes an admin's rights — only a binding you can apply yourself may wait for a tile to be built. Propose it again, in a plan of its own, once both are built",
			body.Component, prov)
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
	for _, n := range []int{st.N, pst.N} { // the line needs both starts
		if n > 0 && !slices.Contains(pv.Uses, n) {
			pv.Uses = append(pv.Uses, n)
		}
	}
	slices.Sort(pv.Uses)
	pv.Waits, pv.Deferred, pv.Admin = &w, true, !personal
	pv.Pin = delegation.BodyHash(mustJSON(w))
	pv.AfterText = prov + ", once " + body.Component + " declares " + body.Slot + " and " + prov + " provides " + w.Service
	pv.Effects = bothWaitWords(w, !personal)
	if cur := b.Reg.Workspace().Bindings[body.Component][body.Slot]; len(cur) == 0 {
		pv.Inverse = &delegation.ChangeOp{Kind: ChangeBindingRemove, Args: mustJSON(map[string]string{"component": body.Component, "slot": body.Slot})}
	}
	return pv, nil
}

// bothWaitWords are xbind's sentences for a both-ends wait (w): what it
// waits for — both ends —, that only exactly that is bound, how long — for
// a line that takes an admin's rights (admin), that those are read again
// then — and what the binding does once made.
func bothWaitWords(w delegation.PlanWait, admin bool) []string {
	return append(withAdminWait([]string{
		fmt.Sprintf("applies once %s declares the slot %s and %s provides %s for the role %s; nothing is bound until then", w.Component, w.Slot, w.Tile, w.Service, w.Role),
		fmt.Sprintf("xbin applies it by itself, as you, when %s's manifest declares %s as an http slot and %s's declares %s, for the role %s, as its one http interface — and only that: if either declares anything else it is not bound, and you are told", w.Component, w.Slot, w.Tile, w.Service, w.Role),
		fmt.Sprintf("it waits at most %d hours after you apply this plan, then lapses", int(delegation.MaxWait/time.Hour)),
	}, admin), fmt.Sprintf("once bound: %s's backend restarts, and its code, and everyone who can change it, can call %s as %s", w.Component, w.Tile, w.Role))
}

// bothWaitStateIn is waitStateIn for a both-ends wait: gone when either
// tile is no more; held, with why, when the tile declares its slot as
// anything but what was approved (slotSideState, as for a slot wait) or
// the provider provides anything but the pinned provide (provideSide);
// ready when both declare exactly what was approved; pending otherwise.
func bothWaitStateIn(component func(string) (*registry.Component, bool), w delegation.PlanWait) (delegation.WaitState, string) {
	c, ok := component(w.Component)
	if !ok {
		return delegation.WaitGone, w.Component + " no longer exists"
	}
	pc, ok := component(w.Tile)
	if !ok {
		return delegation.WaitGone, w.Tile + " no longer exists"
	}
	slot, why := slotSideState(c, w)
	if slot == delegation.WaitHeld {
		return slot, why
	}
	provide, differs := provideSide(pc, w)
	switch {
	case provide == delegation.WaitHeld:
		return provide, fmt.Sprintf("%s declares another provide than you approved (%s): what you approved is one http interface of the service %s, for the role %s — nothing is bound", w.Tile, differs, w.Service, w.Role)
	case slot == delegation.WaitReady && provide == delegation.WaitReady:
		return delegation.WaitReady, ""
	}
	return delegation.WaitPending, ""
}
