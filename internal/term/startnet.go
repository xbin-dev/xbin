package term

// startnet.go — the network and the tile API a session would open with, for
// an approval that has to say it beforehand (server/startnet.go). It is what
// openOptsFor settles for the same tiles and the same person, so what is
// said is what opens: a start that names no network gets the default of its
// tiles, which is often the internet.

import (
	"github.com/xbin-dev/xbin/internal/auth"
)

// StartNet is what a session of some person's on some tiles opens with.
type StartNet struct {
	Net   string // the scope
	Label string // …as the session names it
	API   bool   // it holds a token for its tiles' APIs
}

// StartNet is what a session that p opens on tile and others gets where it
// asks for the network asked ("" the default there) and for the tile API
// (api). planned are those of the tiles that a plan is to make first, each
// with the owner it will have. ok false: it can't be said before they are
// there.
func (m *Manager) StartNet(p auth.Principal, tile string, others []string, asked string, api bool, planned map[string]string) (sn StartNet, ok bool) {
	if len(planned) > 0 && m.TermNet != nil && m.TermNetOwned == nil {
		return StartNet{}, false
	}
	g := joinNets(p, tile, others, func(t string) TermNet {
		if owner, isPlanned := planned[t]; isPlanned && m.TermNet != nil {
			return m.TermNetOwned(p, t, owner)
		}
		return m.termNetFor(p, t)
	})
	sn.API, sn.Net = clampTermScopes(p, api, normalizeNet(asked), g)
	if sn.Net == NetHost && p.IsAdmin() {
		if len(planned) > 0 {
			return StartNet{}, false // (which home it gets there, and with it whether it keeps the host's)
		}
		if m.homePlanOn(p, tile, others, false).confines() { // setHome
			sn.Net = g.withoutHost()
		}
	}
	_, _, sn.Label = resolveNet(sn.Net, g)
	return sn, true
}

// withoutHost is where a session lands that asked for the host's network
// and is confined like a member's: the owner's network, or offline.
func (g TermNet) withoutHost() string {
	if g.OrgOK {
		return g.ownerScope()
	}
	return NetNone
}
