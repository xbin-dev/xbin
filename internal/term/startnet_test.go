package term

// covers D441 — startnet.go: the network, its name and the tile API that an
// approval says are those the session opens with, whoever owns the tile (or
// each of several), whether the start names a network or not, and for a
// member, one without term-net or term-api, an admin, and an admin whose
// home on the tile is a fresh one.

import (
	"fmt"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/users"
)

func TestStartNetIsWhatOpens(t *testing.T) {
	m, tiles, store := homeRig(t)
	set := NetSetScope{Name: "infra", Rules: []string{"net:10.1.0.0/16"}, Label: "net set: infra"}
	owned := map[string]func(auth.Principal) TermNet{
		"":         func(p auth.Principal) TermNet { return legacyTermNet(p) },
		"user:bob": func(p auth.Principal) TermNet { return legacyTermNet(p) },
		"user:eve": func(p auth.Principal) TermNet { // (with network sets of her own)
			g := legacyTermNet(p)
			g.OrgOK, g.OwnerScope, g.OrgLabel, g.Rules = true, NetPersonal, "personal network (home)", []string{"net:192.168.1.0/24"}
			return g
		},
		"org:fin": func(p auth.Principal) TermNet {
			return TermNet{OrgOK: true, OrgLabel: "org network (infra)", Rules: set.Rules, Sets: []NetSetScope{set}, HostOK: p.IsAdmin(), InternetOK: p.IsAdmin()}
		},
		"org:ops": func(p auth.Principal) TermNet { // (whose network is the host's)
			return TermNet{OrgOK: true, OrgHost: true, OrgLabel: "org network (host) — host networking", HostOK: true, InternetOK: p.IsAdmin()}
		},
	}
	owner := map[string]string{"apps/ws": "", "apps/bob": "user:bob", "apps/eve": "user:eve", "apps/fin": "org:fin", "apps/ops": "org:ops"}
	for tile, by := range owner {
		tiles.set(tile, func(x *homeTile) { x.owner = by })
	}
	m.TermNet = func(p auth.Principal, tile string) TermNet { return owned[owner[tile]](p) }
	m.TermNetOwned = func(p auth.Principal, _, by string) TermNet { return owned[by](p) }
	member := func(id string, net, api bool) auth.Principal {
		p := person(id)
		p.User.TermNet, p.User.TermAPI, p.User.Tiles = net, api, map[string]string{"apps/*": users.LevelTerminal}
		return p
	}
	people := map[string]auth.Principal{"bob": member("bob", true, true), "bob without term-net": member("bob", false, true), "bob without term-api": member("bob", true, false), "an admin": adminPerson("root")}
	starts := [][]string{{"apps/ws"}, {"apps/bob"}, {"apps/eve"}, {"apps/fin"}, {"apps/ops"}, {"apps/ws", "apps/bob"}, {"apps/bob", "apps/fin"}, {"apps/fin", "apps/bob"}, {"apps/ops", "apps/fin", "apps/ws"}}
	confined := 0
	for who, p := range people {
		for _, on := range starts {
			for _, asked := range []string{"", NetNone, NetInternet, NetHost, NetOrg, NetPersonal, ScopeSetPrefix + "infra", ScopeSetPrefix + "gone"} {
				for _, api := range []bool{true, false} {
					what := fmt.Sprintf("%s on %v, asking for %q (API %v)", who, on, asked, api)
					o := m.openOptsFor(p, on[0], on[0], normalizeNet(asked), "", api, on[1:]...)
					got, ok := m.StartNet(p, on[0], on[1:], asked, api, nil)
					if !ok || got != (StartNet{o.net, o.label, o.api}) {
						t.Errorf("%s: said %+v %v, opens %s %q API %v", what, got, ok, o.net, o.label, o.api)
					}
					// an approved start opens with what was shown named: the same session
					if o2 := m.openOptsFor(p, on[0], on[0], normalizeNet(got.Net), "", got.API, on[1:]...); o2.net != o.net || o2.label != o.label || o2.api != o.api {
						t.Errorf("%s: named as it was shown (%q) it opens %s %q API %v, not %s %q API %v", what, got.Net, o2.net, o2.label, o2.api, o.net, o.label, o.api)
					}
					if asked == NetHost && p.IsAdmin() && o.home.confines() {
						confined++
					}
					// the last tile is one that a plan makes first
					last := on[len(on)-1]
					planned, ok := m.StartNet(p, on[0], on[1:], asked, api, map[string]string{last: owner[last]})
					if ok && planned != got {
						t.Errorf("%s, %s still to be made: said %+v, opens %+v", what, last, planned, got)
					}
					if !ok && !(p.IsAdmin() && (asked == NetHost || got.Net == NetHost)) {
						t.Errorf("%s, %s still to be made: nothing is said", what, last)
					}
				}
			}
		}
	}
	if confined == 0 {
		t.Error("no admin was confined: the case isn't here")
	}
	_ = store
}
