// ws_tools_waiting.go — what the workspace agent has waiting for its person,
// and taking it back or changing it (D265; docs/workspace-agent.md §How
// approvals work; xbind's docs/protocol/delegation.md §Withdrawing and
// replacing). An approval binds exact content, so nothing that waits is
// edited: the model withdraws it (request_withdraw), or files the new one
// with `replaces` — and xbind withdraws the old one in the same step, so its
// person never sees both waiting, and nothing they allowed for the old one
// carries over. pending_requests is the read that lists what waits, with
// the numbers those take, after a compaction or in a later turn.
//
// Only this conversation's own requests are reached: a number or an id is
// looked up among its rows, never anyone else's, and xbind holds every
// withdrawal and replacement to its agent's own requests for its person.
package main

import (
	"context"
	"fmt"
	"strings"
	"time"
)

func wsWaitingTools() []coordTool {
	return []coordTool{
		{Spec: toolSpec{Type: "function", Function: funcDef{Name: "pending_requests",
			Description: "What this conversation has waiting for your person: every request, plan and batch of admin changes you filed that they haven't decided yet — its number, what it is, how long it has waited and when it lapses. A read: nobody is asked. " +
				"Look here for the number to change one (file the new one with replaces) or to take one back (request_withdraw).",
			Parameters: obj(nil, map[string]any{})}},
			Run: wsTool(wsPendingTool)},
		{Write: true, Spec: toolSpec{Type: "function", Function: funcDef{Name: "request_withdraw",
			Description: "Take back a request, plan or batch of admin changes of yours that still waits for your person — they said never mind, or it is wrong or no longer needed. It leaves their list at once and nothing of it runs. Only what this conversation filed and they haven't decided: for one that is decided you are told what became of it. " +
				"To change one instead, file the new one with replaces — never withdraw and file it again.",
			Parameters: obj([]string{"request"}, map[string]any{
				"request": strProp("its number, as the tool that filed it answered (request 3) or pending_requests lists it"),
				"dry_run": wsDryProp(),
			})}},
			Run: wsTool(wsWithdrawTool)},
	}
}

// wsReplacesProp is the replaces argument of every tool that files
// something for its person.
func wsReplacesProp() map[string]any {
	return strProp("only to CHANGE something of yours that still waits for your person (they asked for it otherwise, or it is wrong): its request number. xbin withdraws that one in this same step and files this one in its place — they see only the new one, and nothing they allowed for the old one carries over")
}

// --- finding a request ------------------------------------------------------------

// wsFindReq is run's request named as the model names it — its number
// ("3", "#3", "request 3") or xbind's id for it — nil when run has none.
func (d *DB) wsFindReq(runID int64, name string) *wsReq {
	name = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(name)), "request")), "#"))
	var rows []*wsReq
	if n := toInt(name); n > 0 && fmt.Sprint(n) == name {
		rows = d.wsReqs(`WHERE run_id=? AND id=?`, runID, n)
	} else if name != "" {
		rows = d.wsReqs(`WHERE run_id=? AND ref=?`, runID, name)
	}
	if len(rows) == 0 {
		return nil
	}
	return rows[0]
}

// wsWaits: r still waits for its person — a request they haven't decided,
// one approved and not made yet, a start they may try again, a proposal
// they haven't reviewed.
func wsWaits(r *wsReq) bool {
	switch r.State {
	case "pending", "approved", "proposed", wsReqRetry:
		return true
	}
	return false
}

// wsReqKind is what a request is, in a few words.
func wsReqKind(r *wsReq) string {
	switch r.Kind {
	case wsReqCall:
		return "a call to a tile's API"
	case wsReqSession:
		return "a tile agent's start"
	case wsReqTemplate:
		return "a new tile"
	case wsReqMessage:
		return "a message to a tile agent"
	case wsReqWeb:
		return "a web page"
	case wsReqMCP:
		return "an MCP tool's call"
	case wsReqEnd:
		return "ending your person's sessions"
	case wsReqChangeSet:
		if wsIsPlan(r) {
			return "a plan"
		}
		return "a batch of admin changes"
	}
	return "a request"
}

// wsIsPlan: r is a plan's row (ws_tools_plan.go keeps its meta in the body).
func wsIsPlan(r *wsReq) bool {
	return r.Kind == wsReqChangeSet && strings.Contains(string(r.Body), `"plan":true`)
}

// wsNoLongerWaits is what the model is told of r when it named r to take
// back or to replace and r doesn't wait any more: what became of it.
func wsNoLongerWaits(r *wsReq, tail string) string {
	head := fmt.Sprintf("Request %d (%s) ", r.ID, wsPlain(clip(r.Title, 160)))
	switch r.State {
	case "running", "applying":
		return head + "is being carried out now — your person approved it — so it can't be taken back or changed. You are told what came of it as a workspace update. " + tail
	case wsReqWaiting:
		return head + "was decided by your person, and a line of it still waits for xbin: only they cancel what waits, from the plan's results. " + tail
	}
	outcome := strings.TrimSpace(r.Outcome)
	if outcome == "" {
		outcome = "it is " + r.State + "."
	}
	return head + "no longer waits for your person — " + clip(outcome, 3000) + " " + tail // (room for its person's words: D269)
}

// --- what waits -------------------------------------------------------------------

func wsPendingTool(ctx context.Context, ag *Agent, s *wsSession, c coordCall) (string, error) {
	ag.wsReconcileSession(ctx, s, false) // as xbind has them now
	rows := ag.db.wsReqs(`WHERE run_id=? AND state IN ('pending','approved','proposed','retry','running','applying') ORDER BY id`, s.Run)
	if len(rows) == 0 {
		return "Nothing this conversation filed waits for your person.", nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Waiting for your person (%d):\n", len(rows))
	for _, r := range rows {
		state := "waits for their decision"
		switch r.State {
		case "proposed":
			state = "waits for their review"
		case "approved", "running", "applying":
			state = "approved: being carried out now"
		case wsReqRetry:
			state = "approved, and the tile agent didn't start: they can try it again from the card"
		}
		fmt.Fprintf(&b, "- request %d — %s: %s — filed %s, %s", r.ID, wsReqKind(r), wsPlain(clip(r.Title, 200)), ago(r.Created), state)
		if r.Expires > 0 && (r.State == "pending" || r.State == "proposed") {
			fmt.Fprintf(&b, ", lapses %s", time.UnixMilli(r.Expires).UTC().Format("2 Jan 15:04 UTC"))
		}
		if r.Replaces != 0 {
			fmt.Fprintf(&b, " (it replaced request %d)", r.Replaces)
		}
		b.WriteString("\n")
	}
	b.WriteString("To change one, file the new one with replaces: its number — your person then sees only the new one. To take one back, request_withdraw. Never withdraw one and file it again.")
	return b.String(), nil
}

// --- withdrawing ------------------------------------------------------------------

func wsWithdrawTool(ctx context.Context, ag *Agent, s *wsSession, c coordCall) (string, error) {
	name := strings.TrimSpace(fmt.Sprint(orAny(c.Args["request"], "")))
	r := ag.db.wsFindReq(s.Run, name)
	if r == nil {
		return "", fmt.Errorf("there is no request %s in this conversation: you take back only what this conversation filed (pending_requests lists what waits)", clip(name, 40))
	}
	if !wsWaits(r) {
		return wsNoLongerWaits(r, "Nothing was withdrawn."), nil
	}
	if c.Args["dry_run"] == true {
		return fmt.Sprintf("Request %d (%s) waits for your person: withdrawing it takes it off their list, and nothing of it runs. Nothing was done.", r.ID, wsPlain(clip(r.Title, 160))), nil
	}
	return ag.wsWithdrawOne(ctx, s, r, nil)
}

// wsWithdrawOne takes back r, which waits for its person — at xbind, then
// here — for nw (the request that replaces it; nil: none). The answer says
// what came of it; err only where xbind couldn't be asked.
func (ag *Agent) wsWithdrawOne(ctx context.Context, s *wsSession, r *wsReq, nw *wsReq) (string, error) {
	if !wsLocalRef(r.Ref) {
		err := ag.wsWith(ctx, s, func(sid string) error {
			if r.Kind == wsReqChangeSet {
				return wsX.WithdrawSet(ctx, sid, r.Ref)
			}
			return wsX.Withdraw(ctx, sid, r.Ref)
		})
		if err != nil {
			if said, gone := ag.wsGoneAtXbind(ctx, s, r, "Nothing was withdrawn."); gone {
				return said, nil
			}
			return "", err
		}
	}
	ag.wsReplacedRow(r, nw)
	if nw != nil {
		return "", nil
	}
	return fmt.Sprintf("Withdrawn: request %d (%s) has left your person's list, and nothing of it ran. Tell them in a line if they didn't ask for it.", r.ID, wsPlain(clip(r.Title, 160))), nil
}

// wsGoneAtXbind reads r again at xbind after it refused a withdrawal or a
// replacement of r: when r no longer waits there, what became of it is
// recorded (and told here, not again as an update) and said (true);
// otherwise r still waits, and the refusal was about something else.
func (ag *Agent) wsGoneAtXbind(ctx context.Context, s *wsSession, r *wsReq, tail string) (string, bool) {
	if wsLocalRef(r.Ref) {
		return "", false
	}
	waits := true
	if r.Kind == wsReqChangeSet {
		var cs wsChangeSet
		err := ag.wsWith(ctx, s, func(sid string) (err error) { cs, err = wsX.ChangeSet(ctx, sid, r.Ref); return })
		waits = err == nil && !cs.decided() || err != nil && !wsMissing(err)
	} else {
		var xr wsRequest
		err := ag.wsWith(ctx, s, func(sid string) (err error) { xr, err = wsX.Request(ctx, sid, r.Ref); return })
		waits = err == nil && (xr.State == "pending" || xr.State == "approved" || xr.State == "failed" && xr.Failure != nil && xr.Failure.Retry) || err != nil && !wsMissing(err)
	}
	if waits {
		return "", false
	}
	ag.wsCheckReq(ctx, s, r) // what became of it, as a pass would record it
	cur, err := ag.db.wsReq(r.ID)
	if err != nil || wsWaits(cur) {
		return "", false
	}
	_, _ = ag.db.q.Exec(`UPDATE ws_requests SET owed=0 WHERE id=?`, cur.ID) // said in the tool's answer
	return wsNoLongerWaits(cur, tail), true
}

// wsReplacedRow records that r was withdrawn — replaced by nw (nil: taken
// back) — by this agent: its card says so, the model was told in the tool's
// answer (no update is owed), and a brief whose start it was is a draft
// again, or replaced when another brief's start replaced it.
func (ag *Agent) wsReplacedRow(r *wsReq, nw *wsReq) {
	outcome := "withdrawn by you before your person decided. Nothing of it ran."
	var by int64
	if nw != nil {
		by, outcome = nw.ID, fmt.Sprintf("replaced by you with request %d before your person decided. Nothing of it ran.", nw.ID)
	}
	ag.wsSettled(r, wsDone{State: "withdrawn", By: "agent", Outcome: outcome, Told: true})
	_, _ = ag.db.q.Exec(`UPDATE ws_requests SET replaced_by=? WHERE id=? AND state='withdrawn'`, by, r.ID)
	if nw != nil && r.Brief != 0 && nw.Brief != r.Brief {
		_, _ = ag.db.q.Exec(`UPDATE ws_briefs SET state='replaced', updated_ms=? WHERE id=? AND state IN ('draft','asked')`, nowMs(), r.Brief)
	}
}

// --- replacing --------------------------------------------------------------------

// wsReplace is a filing tool's replacement in progress: the request it
// replaces, and what the tool made of it — a request filed in its place
// (by), or its act done without one (ran: a call a standing approval let
// through, a message delivered); left: filed, and the old one could not be
// withdrawn (the filing said so).
type wsReplace struct {
	old       *wsReq
	by        *wsReq
	ran, left bool
}

type wsReplaceKey struct{}

// wsReplaceFrom is the replacement the tool running in ctx makes (nil none).
func wsReplaceFrom(ctx context.Context) *wsReplace {
	rp, _ := ctx.Value(wsReplaceKey{}).(*wsReplace)
	return rp
}

// wsMarkReplace makes req — the tool's own filing, never another one the
// tool happens to cause — the replacement of what the tool replaces.
func wsMarkReplace(ctx context.Context, req *wsReq) {
	if rp := wsReplaceFrom(ctx); rp != nil && rp.by == nil {
		req.Replaces = rp.old.ID
	}
}

// wsReplaceRan says the tool's act went through without a filing: what it
// replaces is then obsolete, and is withdrawn.
func wsReplaceRan(ctx context.Context) {
	if rp := wsReplaceFrom(ctx); rp != nil {
		rp.ran = true
	}
}

// wsReplacing is a filing tool that takes replaces (set: it files a plan or
// admin changes, and replaces one of those). Without it, or on a dry run,
// the tool runs as it is.
func wsReplacing(set bool, f func(ctx context.Context, ag *Agent, s *wsSession, c coordCall) (string, error)) func(context.Context, *Agent, *wsSession, coordCall) (string, error) {
	return func(ctx context.Context, ag *Agent, s *wsSession, c coordCall) (string, error) {
		name := strings.TrimSpace(fmt.Sprint(orAny(c.Args["replaces"], "")))
		if name == "" || name == "0" || c.Args["dry_run"] == true {
			return f(ctx, ag, s, c)
		}
		old := ag.db.wsFindReq(s.Run, name)
		switch {
		case old == nil:
			return "", fmt.Errorf("replaces: there is no request %s in this conversation — you change only what this conversation filed (pending_requests lists what waits)", clip(name, 40))
		case set && old.Kind != wsReqChangeSet:
			return "", fmt.Errorf("replaces: request %d is %s, not a plan or admin changes: change it with the tool that filed it, or take it back (request_withdraw) and propose the plan", old.ID, wsReqKind(old))
		case !set && old.Kind == wsReqChangeSet:
			return "", fmt.Errorf("replaces: request %d is %s: change it with plan_propose or admin_propose and replaces %d", old.ID, wsReqKind(old), old.ID)
		case !wsWaits(old):
			return wsNoLongerWaits(old, "Nothing was filed: if what you meant to file is still wanted, file it without replaces."), nil
		}
		rp := &wsReplace{old: old}
		out, err := f(context.WithValue(ctx, wsReplaceKey{}, rp), ag, s, c)
		if err != nil {
			if said, gone := ag.wsGoneAtXbind(ctx, s, old, "Nothing was filed: if what you meant to file is still wanted, file it without replaces."); gone {
				return said, nil
			}
			return "", err
		}
		switch {
		case rp.left:
			return out, nil
		case rp.by != nil:
			return out + fmt.Sprintf(" It replaces request %d, which is withdrawn: your person sees only this one.", old.ID), nil
		case rp.ran:
			said, err := ag.wsWithdrawOne(ctx, s, old, nil)
			if err != nil {
				return out + fmt.Sprintf(" Request %d, which this replaces, still waits: xbin couldn't be asked to withdraw it (%s) — take it back with request_withdraw.", old.ID, wsRefusal(err)), nil
			}
			return out + " " + strings.Replace(said, "Withdrawn: request", "It replaces request", 1), nil
		}
		return out + fmt.Sprintf(" Request %d still waits: nothing replaced it.", old.ID), nil
	}
}

// wsReplaced records a filing that replaced rp's request: at xbind in the
// same step when atXbind (the filing named it), else withdrawn there now —
// a start confirmed on its brief's card replacing one xbind keeps. The
// error is xbind's refusal of that withdrawal; the new request stands.
func (ag *Agent) wsReplaced(ctx context.Context, s *wsSession, rp *wsReplace, nw *wsReq, atXbind bool) error {
	rp.by = nw
	if atXbind || wsLocalRef(rp.old.Ref) {
		ag.wsReplacedRow(rp.old, nw)
		return nil
	}
	_, err := ag.wsWithdrawOne(ctx, s, rp.old, nw)
	rp.left = err != nil
	return err
}
