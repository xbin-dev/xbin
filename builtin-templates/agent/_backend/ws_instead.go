// ws_instead.go — what waited for a person who wrote instead of deciding
// (D335, amending D302's S7; API.md §Workspace mode → the message body).
//
// xbin's chrome docks what waits in the conversation where the input is,
// with "Or tell your agent what to do instead…" under it. A person who
// chooses that and then sends a message has answered: not by deciding, by
// saying what they want instead. The page sends, with that message,
// xbind's ids of what waited when they chose it (`instead`); here, before
// the message is queued — so before the turn it begins — each one this
// conversation filed and still holds as waiting is withdrawn at xbind and
// recorded as its person's doing (its card: "Withdrawn: you told your
// agent what to do instead"; a brief whose start it was is set aside with
// it). The model reads, before the person's words, xbin's own line saying
// which were withdrawn — they no longer wait, `replaces` can't name them —
// and the truth about any that weren't (decided meanwhile, or xbind
// couldn't be asked). An id that isn't this conversation's, or no longer
// waits here, is no part of it: the page names ids, xbind's lists and this
// conversation's own rows decide.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// wsInsteadMax is the most ids a message takes (the page's own cap on what
// it tells the chrome waits: ws/dock.js WAITS_MAX).
const wsInsteadMax = 16

// wsInsteadOutcome is the outcome a request withdrawn so is recorded with —
// the words the model is told wherever it reads what became of one.
const wsInsteadOutcome = "withdrawn when your person wrote to you instead of deciding it. Nothing of it ran."

// wsInstead is one request a person's message took the place of: its
// number in this conversation, what it is, and what came of it — Done:
// withdrawn; else Said: what became of it instead, in xbin's words.
type wsInstead struct {
	ID    int64  `json:"id"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
	Done  bool   `json:"withdrawn,omitempty"`
	Said  string `json:"said,omitempty"`
}

// wsInsteadOf withdraws what the message's `instead` names (xbind's ids)
// among what run — a workspace agent's session — filed and holds as
// waiting for its person, and says what came of each; nil outside such a
// session, or when none of the ids is one.
func wsInsteadOf(ctx context.Context, run *Run, ids []string) []wsInstead {
	if len(ids) == 0 || !wsMode() || run == nil || run.Origin != originWorkspace || run.ParentID != 0 {
		return nil
	}
	ag := projAg()
	if ag == nil {
		return nil
	}
	s, err := ag.db.wsSession(run.ID)
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []wsInstead
	for _, id := range ids {
		if len(seen) == wsInsteadMax {
			break
		}
		id = strings.TrimSpace(id)
		if id == "" || len(id) > 80 || seen[id] || wsLocalRef(id) {
			continue
		}
		seen[id] = true
		rows := ag.db.wsReqs(`WHERE run_id=? AND ref=? AND state IN ('pending','proposed') ORDER BY id LIMIT 1`, s.Run, id)
		if len(rows) == 0 {
			continue // not this conversation's, or it no longer waits: nothing to take back
		}
		out = append(out, ag.wsWithdrawInstead(ctx, s, rows[0]))
	}
	return out
}

// wsWithdrawInstead takes r back at xbind for its person, who wrote
// instead of deciding it, and records it so.
func (ag *Agent) wsWithdrawInstead(ctx context.Context, s *wsSession, r *wsReq) wsInstead {
	it := wsInstead{ID: r.ID, Kind: wsReqKind(r), Title: clip(oneLineTitle(r.Title), 160)}
	err := ag.wsWith(ctx, s, func(sid string) error {
		if r.Kind == wsReqChangeSet {
			return wsX.WithdrawSet(ctx, sid, r.Ref)
		}
		return wsX.Withdraw(ctx, sid, r.Ref)
	})
	if err != nil {
		// decided meanwhile (what became of it is recorded, and said here — not again as an update), or xbind
		// couldn't be asked: then it still waits, and the model is told so
		if said, gone := ag.wsGoneAtXbind(ctx, s, r, ""); gone {
			it.Said = strings.TrimSpace(said)
			return it
		}
		it.Said = fmt.Sprintf("Request %d (%s) still waits for their decision: xbin couldn't be asked to withdraw it (%s).", r.ID, wsPlain(it.Title), wsRefusal(err))
		return it
	}
	ag.wsSettled(r, wsDone{State: "withdrawn", By: "person", Outcome: wsInsteadOutcome, Told: true})
	// whoever recorded the withdrawal first (a reconcile pass that read xbind in between), it is the person's: its
	// card says so, and the model reads it in the message's line — no update is owed for it
	_, _ = ag.db.q.Exec(`UPDATE ws_requests SET decided_by='person', outcome=?, owed=0, replaced_by=0 WHERE id=? AND state='withdrawn'`, wsInsteadOutcome, r.ID)
	if r.Brief != 0 { // the brief whose start it was: not started, and no longer waiting either (its card says why)
		_, _ = ag.db.q.Exec(`UPDATE ws_briefs SET state='aside', updated_ms=? WHERE id=? AND state IN ('draft','asked')`, nowMs(), r.Brief)
	}
	ag.wsChanged(s.Run, "request")
	it.Done = true
	return it
}

// wsInsteadLine is the line the model reads before a message its person
// wrote instead of deciding what waited (xbin's own: what was withdrawn,
// and the truth about what wasn't), "" for any other message.
func wsInsteadLine(m *Message) string {
	if m == nil || m.Role != "user" || len(m.Meta) == 0 || !strings.Contains(string(m.Meta), `"instead"`) {
		return ""
	}
	var meta msgMeta
	if json.Unmarshal(m.Meta, &meta) != nil || len(meta.Instead) == 0 {
		return ""
	}
	q := func(s string) string { return strings.NewReplacer(`"`, "'", "[", "(", "]", ")").Replace(wsPlain(s)) }
	var done, not []string
	for _, it := range meta.Instead {
		what := q(it.Kind) + ": " + q(it.Title)
		if strings.HasPrefix(strings.ToLower(it.Title), strings.ToLower(it.Kind)) { // ("a plan of 5 change(s): …" says it)
			what = q(it.Title)
		}
		if it.Done {
			done = append(done, fmt.Sprintf("request %d (%s)", it.ID, what))
		} else if it.Said != "" {
			not = append(not, q(it.Said))
		}
	}
	var b strings.Builder
	b.WriteString("[xbin: your person wrote this message instead of deciding what waited for them")
	switch len(done) {
	case 0:
		b.WriteString(".")
	case 1:
		b.WriteString(", so xbin withdrew " + done[0] + ". It no longer waits for them, and replaces: can't name it. File a new one only if it is still wanted after what they say.")
	default:
		b.WriteString(", so xbin withdrew " + strings.Join(done[:len(done)-1], ", ") + " and " + done[len(done)-1] + ". They no longer wait for them, and replaces: can't name them. File new ones only if they are still wanted after what they say.")
	}
	if len(not) > 0 {
		b.WriteString(" Not withdrawn: " + strings.Join(not, " "))
	}
	b.WriteString("]")
	return b.String()
}
