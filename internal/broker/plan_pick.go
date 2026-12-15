package broker

// plan_pick.go — the person's pick of a binding's provider (D280;
// docs/protocol/delegation.md §Plans → The person's pick of a provider).
// The server asks the broker two things, both read from manifests: the slot
// a plan's binding line binds, and the tiles that provide what that slot
// can take. Which of those tiles the person may pick — the ones the
// proposing conversation could have named — and how the line reads with
// each are the server's (planpick.go): a picked line is described, judged
// and applied as any line of its kind is.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/registry"
)

// PickSlot is the service the slot of binding.set op takes, for a line
// whose provider its person may pick: ONE provider tile, no route, bound to
// an http slot of its tile — one the tile declares (service: its service,
// "" for none), or one it is still to declare (slotWait: the line is a slot
// wait, D279 — service ""). planned: the tiles earlier lines create (a
// consumer the plan makes is read from its template's manifest). why: the
// line takes no pick — the LLM connector, a named network set, a route,
// several providers, a provider by instance, a slot of another kind, a
// line that says what its provider is to provide (D336).
func (b *Broker) PickSlot(op delegation.ChangeOp, planned []delegation.PlannedTile, slotWait bool) (service, why string) {
	if op.Kind != ChangeBindingSet {
		return "", "only a binding's provider is picked on the review"
	}
	body, err := bindingLineArgs(op.Args)
	if err != nil {
		return "", err.Error()
	}
	if body.provides != nil { // (D336) its provider is pinned to what the line says it is to provide
		return "", "a line that says what its provider is to provide takes no pick"
	}
	ref := body.Provider
	if ref == "" && len(body.Providers) == 1 {
		ref = body.Providers[0]
	}
	switch {
	case len(body.Providers) > 1 || ref != "" && len(body.Providers) > 0:
		return "", "a binding of several providers takes no pick"
	case body.Add || strings.TrimSpace(body.Host) != "" || strings.TrimSpace(body.Zone) != "" || strings.TrimSpace(body.Listen) != "":
		return "", "a route (host, zone, listen, add) takes no pick"
	case ref == "":
		return "", "binding.set names a provider"
	case ref == LLMRef || httpBuiltinRef(ref):
		return "", "the workspace's LLM connector is no tile to pick another for"
	case strings.HasPrefix(ref, NetRefSet) || ref == "host":
		return "", "a network takes no pick"
	}
	if _, inst := splitRef(ref); inst != "" {
		return "", "a provider by instance takes no pick"
	}
	var c *registry.Component
	if t, ok := plannedTile(planned, body.Component); ok {
		c = plannedComponent(t)
	} else if cc, ok := b.Reg.Component(strings.Trim(body.Component, "/")); ok {
		c = cc
	} else {
		return "", "no such component: " + body.Component
	}
	def, declared := c.Manifest.Interfaces[body.Slot]
	_, exposed := c.Manifest.Exposes[body.Slot]
	switch {
	case declared && def.Kind == "http":
		return def.Service, ""
	case declared:
		return "", fmt.Sprintf("%s's %s is %s slot: only an http slot's provider is picked", body.Component, body.Slot, article(def.Kind))
	case slotWait && !exposed:
		return "", ""
	}
	return "", fmt.Sprintf("%s does not request an interface slot %q", body.Component, body.Slot)
}

func httpBuiltinRef(ref string) bool {
	_, ok := httpBuiltins[ref]
	return ok
}

// PickProviders are the tiles that exist now and provide http a slot of
// service can take — for service "" (a slot of no service, or one still to
// be declared) at least one http provide, else a provide of that service —
// but consumer and the workspace agents (no line binds to one), by path.
// Whether each may be named on the line is the server's to judge.
func (b *Broker) PickProviders(consumer, service string) []string {
	consumer = strings.Trim(consumer, "/")
	var out []string
	for _, c := range b.Reg.Components() {
		if c.Path == "" || c.Path == consumer || auth.HoldsDelegation(c.Path) {
			continue
		}
		if service != "" {
			if _, ok := httpProvideFor(c, service); !ok {
				continue
			}
		} else if len(httpProvides(c)) == 0 {
			continue
		}
		out = append(out, c.Path)
	}
	slices.Sort(out)
	return out
}
