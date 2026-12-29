// ws_start_batch.go — what the start tools say before and during a batch
// (D270). The restyle-six-tiles retro filed six tile-agent starts as six
// approvals ("Six separate sheets for one intent is friction I created")
// where a plan (plan_propose) is ONE review of every start line; and it
// would have filed them signed out had the coding agent needed a sign-in.
// So:
//
//   - tile_agent_brief's answer leads with a start that would begin signed
//     out (xbind's start-defaults signIn "needed", D267): before anything
//     else, tell the person, and file nothing more until they signed in;
//   - tile_agent_start's answer, when another start this turn already waits
//     for the person, says to make them one plan — take these back and
//     propose one plan_propose with an agent.start line each (a plan
//     replaces only a plan, so it is a withdrawal and a proposal).
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// wsStartLook is what a start in tile would run on (wsRunsOn's clause) and,
// when xbind says it would begin signed out, the words for that — one read
// of xbind's start-defaults; both "" where xbind doesn't say.
func (ag *Agent) wsStartLook(ctx context.Context, s *wsSession, tile, picked, named string, others ...string) (on, signedOut string) {
	var d wsStartDefaults
	if err := ag.wsWith(ctx, s, func(sid string) (err error) { d, err = wsX.StartDefaults(ctx, sid, tile, others...); return }); err != nil {
		return "", ""
	}
	return wsRunsOnOf(d, picked, named), wsSignedOutOf(d, picked)
}

// wsBriefSignedOut is how tile_agent_brief's answer opens when its start
// would begin signed out ("" otherwise): first, and as what to do now.
func wsBriefSignedOut(signedOut string) string {
	if signedOut == "" {
		return ""
	}
	said := strings.TrimSuffix(signedOut, ".")
	said = strings.ToLower(said[:1]) + said[1:]
	return "Before anything else: " + said + ". " +
		"So tell your person now, and file nothing more — no start, no plan — until they say they signed in: every tile agent you start before then waits, signed out.\n\n"
}

// wsSameTurnStarts says, for a start just filed (req), the other starts of
// this conversation filed in the same turn that still wait for the person
// at xbind — each its own review — and how to make them one; "" when none.
func (ag *Agent) wsSameTurnStarts(run *Run, req *wsReq) string {
	if run == nil || req == nil || run.TurnStarted == 0 || wsLocalRef(req.Ref) {
		return ""
	}
	// this turn: filed since it began, by calls the model made after the last message it was given (the
	// person's, or an update) — a turn's start is kept in seconds, the transcript's order exactly
	var since int64
	_ = ag.db.q.QueryRow(`SELECT COALESCE(MAX(seq), 0) FROM messages WHERE run_id=? AND role='user'`, run.ID).Scan(&since)
	var others, ids []string
	for _, r := range ag.db.wsReqs(`WHERE run_id=? AND kind=? AND id<>? AND state='pending' AND created_ms>=? ORDER BY id`, run.ID, wsReqSession, req.ID, run.TurnStarted*1000) {
		var at int64
		if wsLocalRef(r.Ref) || r.CallID == "" || ag.db.q.QueryRow(`SELECT seq FROM messages WHERE run_id=? AND role='assistant' AND instr(tool_calls, ?) > 0 ORDER BY seq DESC LIMIT 1`,
			run.ID, `"`+r.CallID+`"`).Scan(&at) != nil || at < since {
			continue // confirmed on its brief's card (not reviewed at xbin), or filed before the turn's last message
		}
		others = append(others, fmt.Sprintf("request %d (%s)", r.ID, wsPlain(clip(r.Title, 100))))
		ids = append(ids, fmt.Sprint(r.ID))
	}
	if len(others) == 0 {
		return ""
	}
	ids = append(ids, fmt.Sprint(req.ID))
	return fmt.Sprintf("This turn you also filed %s: your person now reviews %d starts one by one. Starts for one request are ONE review as a plan — "+
		"file these as one plan so your person reviews once: take them back (request_withdraw %s) and propose one plan_propose with an agent.start line for each tile, its brief as specific as each start's — or, for one change that has to fit in all of them, one tile agent on those tiles (tile_agent_brief with tiles). "+
		"A start that isn't part of the same work can stay.", strings.Join(others, ", "), len(ids), strings.Join(ids, ", request_withdraw "))
}

// wsKeepSuggestion gives start, asked again, the coding agent, model and
// mode the start it replaces named (body: that request's) where it names
// none itself — what its person named, which an edit of the brief doesn't
// change (D380).
func wsKeepSuggestion(start *wsAgentStart, body []byte) {
	var was wsAgentStart
	if json.Unmarshal(body, &was) != nil {
		return
	}
	start.Harness, start.Model, start.Mode = orStr(start.Harness, was.Harness), orStr(start.Model, was.Model), orStr(start.Mode, was.Mode)
}

// wsAsked is what xbin's approval preselects for the start of brief that
// waits for its person — its coding agent, mode (and whether it asks), model
// and where each came from — when that start names a coding agent or a
// model, so the brief's card says what the approval does (D380: a named
// coding agent leads, a named model where it is offered); ok false
// otherwise, or when xbind doesn't say.
type wsAsked struct {
	Harness, Mode, Model string
	Asks                 bool
	From                 map[string]string
}

// wsAskedStart reads it from xbind: the waiting request's preview.
func (ag *Agent) wsAskedStart(ctx context.Context, s *wsSession, brief int64) (wsAsked, bool) {
	for _, req := range ag.db.wsReqs(`WHERE run_id=? AND brief_id=? AND state='pending'`, s.Run, brief) {
		var asked wsAgentStart
		if wsLocalRef(req.Ref) || json.Unmarshal(req.Body, &asked) != nil || asked.Model == "" && asked.Harness == "" {
			continue
		}
		var xr wsRequest
		if ag.wsWith(ctx, s, func(sid string) (err error) { xr, err = wsX.Request(ctx, sid, req.Ref); return }) != nil {
			return wsAsked{}, false
		}
		ss, _ := xr.Preview["session"].(map[string]any)
		var a wsAsked
		a.Harness, _ = ss["provider"].(string)
		if ss == nil || a.Harness == "" {
			return wsAsked{}, false
		}
		a.Mode, _ = ss["mode"].(string)
		a.Model, _ = ss["model"].(string)
		a.Asks, _ = ss["asks"].(bool)
		a.From = map[string]string{}
		f, _ := ss["from"].(map[string]any)
		for k, v := range f {
			if v, ok := v.(string); ok {
				a.From[k] = v
			}
		}
		return a, true
	}
	return wsAsked{}, false
}
