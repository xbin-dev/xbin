package delegation

// sweep.go — a standing approval allows what it covers that waits.
//
// The owner (2026-12-18): "when I Always-allow for some action or
// always-allow a tile the other pending approvals that this always-approve
// would cover should get automatically approved". A person's decision that
// records a standing approval (DecideAll: "this call" / "this tool", for an
// hour or until taken back; "every change to this tile") allows, in the same
// step and under the same person lock, every request of the SAME agent
// still waiting that the new approval covers — oldest first, each an
// ordinary once-ticket marked Under "approval:<id>", so the agent redeems
// it as it would one the person allowed, and the log and the agent's read
// say which approval allowed it. A request filed later that an approval
// covers is allowed when it is filed (NewRequest), under the same lock: a
// request is either waiting when the approval is recorded or filed after
// it — none falls between. Another client answering one of them in the
// same moment holds the same lock: whichever comes first decides it, the
// other finds it no longer pending.
//
// "Covers" is the gate's own judgement of the same call made now (Store
// Covers / Approval.covers: the tile, and the method and path of "this
// call", or a tool by its name), never a wider one, and narrower where a
// person's sheet asks more than a plain Allow:
//   - only a tile call (kind call) and an MCP tool's call (kind mcp) — a
//     tile agent's start, a message, a new tile, a web page and an end of
//     sessions take no standing approval at all;
//   - never a body nobody can read (BodyBinary: approving it needs its own
//     "unseen" confirmation);
//   - an MCP call only under "this tool" with the definition the request
//     was asked with (its pin) — never under a tile's approval, never from a
//     conversation whose every outside call is asked (preview "each");
//   - never another person's (the store is per person) nor another agent's;
//   - one asked in a conversation that read the web (preview.readWeb) only
//     by a decision on such a request — made where the sheet's banner
//     showed — and never filed allowed: it waits for its sheet.
// A ticket an approval allowed never outlives it (its Until), and goes when
// it is taken back unused (dropApprovals); one of the same thing given
// again keeps the old one's id (addApproval).
// What the ticket binds is checked when it is redeemed, as for any ticket
// (the exact call; a tool whose definition changed is asked again).

import (
	"slices"
	"time"
)

// coversRequest reports whether a allows waiting request r as it would the
// same call made now.
func (a Approval) coversRequest(r Request) bool {
	if r.State != Pending || r.Tile == "" || r.BodyBinary {
		return false
	}
	switch r.Kind {
	case KindCall:
		return a.covers(r.Tile, r.Method, r.Path())
	case KindMCP:
		tool, _ := r.Preview["tool"].(string)
		each, _ := r.Preview["each"].(bool)
		pin := PinFromPreview(r.Preview["pin"])
		return tool != "" && !each && a.Scope == ScopeTool && a.Pin != nil && pin != nil && pin.Hash == a.Pin.Hash &&
			a.covers(r.Tile, MCPMethod, tool)
	}
	return false
}

// allowUnder makes r a once-ticket under standing approval a, decided at
// now through via ("" for one filed under it) — never outliving a.
func allowUnder(r *Request, a Approval, now time.Time, via string) {
	r.State, r.Grant, r.Under = Approved, GrantOnce, "approval:"+a.ID
	r.Decided, r.ApprovedAt, r.Expires, r.DecidedVia = now, now, now.Add(TicketTTL), via
	if !a.Until.IsZero() && a.Until.Before(r.Expires) {
		r.Expires = a.Until
	}
}

// readsWeb: r was asked in a conversation that read the web or an outside
// server (preview.readWeb) — decided only where the sheet's banner says so.
func readsWeb(r Request) bool { v, _ := r.Preview["readWeb"].(bool); return v }

// sweepWaiting allows, in doc, every request of decided's agent still
// waiting that a covers, oldest first (the caller holds the person's lock
// and saves doc); it returns them as allowed.
func sweepWaiting(doc *requestsDoc, decided Request, a Approval, now time.Time, via string) []Request {
	var out []Request
	for i := range doc.Requests {
		r := &doc.Requests[i]
		// (one that read the web only by a decision made where that banner showed: on one that read it too)
		if r.ID == decided.ID || r.Agent != decided.Agent || readsWeb(*r) && !readsWeb(decided) || !a.coversRequest(*r) {
			continue
		}
		allowUnder(r, a, now, via)
		out = append(out, *r)
	}
	slices.SortStableFunc(out, func(x, y Request) int { return x.Created.Compare(y.Created) })
	return out
}
