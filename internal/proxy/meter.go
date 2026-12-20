package proxy

// meter.go — the proxy's count of every call it sends on to a tile's
// backend (D385): one request, its status class, how long it took and the
// body bytes whose length was declared, into the callee's history, and one
// edge from the caller's peer key. The caller is the verified principal —
// what identify writes into X-XBin-From — never a header a client sent,
// and a person is "people", never who. A WebSocket or a stream is counted
// once, when it ends, with its whole duration. No lock is held across the
// request: the count is taken after it.

import (
	"context"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/tilehist"
)

// PeerKey is the peer key of a call by p to callee: a tile's path for a
// tile's credential (its backend, or its page or terminal calling another
// tile through a binding), "agents" for a person's workspace agent, "cron"
// and "bus" for xbind's deliveries, "xbind" for its own calls, and
// "people" for a person — their browser or app, and a tile's own page or
// terminal calling its own tile, which is a person at work in it.
func PeerKey(p auth.Principal, callee string) string {
	switch {
	case p.Via == "cron":
		return tilehist.PeerCron
	case p.Via == "bus":
		return tilehist.PeerBus
	case p.Via == "mail", p.Via == "xbind":
		return tilehist.PeerXbind
	case p.Agent != "" || p.Via == "delegate":
		return tilehist.PeerAgents
	case p.Component != "" && (p.Via == "instance" || p.Component != callee):
		return p.Component
	case p.Component != "" || p.Owner || p.UserID != "":
		return tilehist.PeerPeople
	}
	return tilehist.PeerXbind
}

// StartCause is the start cause of a backend start a call with ctx's
// principal causes on tile (runner.SetStartCauseOf): cron's and the bus's
// deliveries are theirs, every other call a request by its peer key.
func StartCause(ctx context.Context, tile string) (cause, by string, ok bool) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return "", "", false
	}
	switch peer := PeerKey(p, tile); peer {
	case tilehist.PeerCron:
		return tilehist.CauseCron, "", true
	case tilehist.PeerBus:
		return tilehist.CauseBus, "", true
	default:
		return tilehist.CauseRequest, peer, true
	}
}

// forwarded is what forward learnt of the backend's answer.
type forwarded struct {
	status  int   // the status the caller got (0: none, the caller left)
	respLen int64 // the response's declared length; -1 unknown
}

// meterIngress counts one public request to callee (ForwardIngress): a
// visitor's browser, so people.
func (px *Proxy) meterIngress(callee string, start time.Time, reqLen int64, f forwarded) {
	if px.Hist != nil {
		px.Hist.Request(callee, tilehist.PeerPeople, f.status, time.Since(start), max(reqLen, 0)+max(f.respLen, 0))
	}
}

// meter counts one call by p to callee that began at start.
func (px *Proxy) meter(callee string, p auth.Principal, start time.Time, reqLen int64, f forwarded) {
	if px.Hist == nil {
		return
	}
	px.Hist.Request(callee, PeerKey(p, callee), f.status, time.Since(start), max(reqLen, 0)+max(f.respLen, 0))
}
