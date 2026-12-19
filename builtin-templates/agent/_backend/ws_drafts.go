// ws_drafts.go — plan drafts (D379; docs/workspace-agent.md §Plans): every
// plan the model sends plan_propose is kept, per conversation, as it wrote
// it — {title, changes: [{kind, args, why}]}, before any name is resolved —
// so it can propose that plan, or change a part of it and describe it again
// (plan_draft, ws_tools_draft.go), without sending the whole plan again. A
// real model, before proposing for real a plan it had dry-run: "I need paste
// the whole JSON again. Sigh huge."
//
// A draft is the model's working copy and nothing more. What a person
// reviews is xbind's description of the items actually proposed: a draft's
// names are resolved again every time it is used, exactly as an inline
// plan's, and nothing is proposed or applied by keeping or changing one. It
// holds only what this conversation's own tool calls hold in its transcript
// (plan_propose's arguments, plan_draft's ops); only this conversation's
// plan tools read it (every query here is scoped by the run and its owner);
// and what they answer goes back into that transcript, to that
// conversation's model. So — unlike a notebook page, which other sessions
// read and which therefore carries the orgs whose data it holds
// (ws_notebook.go) — it carries nothing to another session or model.
//
// Rows in the person's own database, never files. A draft a plan was
// proposed from is bound to that request, kept while it waits (so a change
// is plan_draft, then plan_propose {from, replaces}) and deleted the moment
// it is decided, withdrawn, expired or replaced by a plan made from another
// draft (wsSettled); an unbound one goes 24 h after it was last used; a
// conversation keeps at most 5 (a sixth removes the one unused longest of
// the unbound ones), each at most 256 KiB (as xbind takes a plan's body);
// a conversation's drafts go with it (wsRunDeleted). The sweep is SQL: on
// every draft read and write, on each reconcile pass (ws_notify.go) and at
// start.
package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	wsDraftsMax  = 5
	wsDraftBytes = 256 << 10
	wsDraftIdle  = 24 * time.Hour
)

// wsDraftClock is the drafts' clock in unix ms (0: the real one) — the
// tests drive it.
var wsDraftClock atomic.Int64

func wsDraftNow() int64 {
	if t := wsDraftClock.Load(); t != 0 {
		return t
	}
	return nowMs()
}

// wsDraftLine is one line of a draft, as the model wrote it.
type wsDraftLine struct {
	Kind string         `json:"kind"`
	Args map[string]any `json:"args"`
	Why  string         `json:"why"`
}

// wsDraftPlan is a draft's plan: what plan_propose takes as title and changes.
type wsDraftPlan struct {
	Title   string        `json:"title"`
	Changes []wsDraftLine `json:"changes"`
}

// wsDraft is one kept draft: its number in the conversation (p<N>), its
// plan, and the request proposed from it while that waits (0: none).
type wsDraft struct {
	N       int
	Plan    wsDraftPlan
	Request int64
	Used    int64
}

// Name is the draft's id as the model names it.
func (d *wsDraft) Name() string { return "p" + strconv.Itoa(d.N) }

// wsDraftNum is the number a draft's id names (p3, 3, #3), 0 for none.
func wsDraftNum(name string) int {
	s := strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(name)), "#"), "p")
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return 0
	}
	return n
}

// wsDraftPlanOf is a plan_propose call's plan, when its arguments parse as
// a title and one to twenty changes (ok false: they don't, and nothing is
// kept — the tool's own checks answer such a call, as before drafts).
func wsDraftPlanOf(args map[string]any) (wsDraftPlan, bool) {
	var p wsDraftPlan
	if coordArgs(map[string]any{"title": args["title"], "changes": args["changes"]}, &p) != nil || len(p.Changes) < 1 || len(p.Changes) > 20 {
		return wsDraftPlan{}, false
	}
	return p, true
}

// wsSweepDrafts deletes what has gone: an unbound draft unused for 24 h,
// and a bound one whose request no longer waits (wsWaitStates: wsSettled
// deletes it at once; this is for a decision this backend recorded without
// it).
func (d *DB) wsSweepDrafts() {
	_, _ = d.q.Exec(`DELETE FROM ws_drafts WHERE request_id=0 AND used_ms < ?`, wsDraftNow()-wsDraftIdle.Milliseconds())
	_, _ = d.q.Exec(`DELETE FROM ws_drafts WHERE request_id<>0 AND NOT EXISTS (SELECT 1 FROM ws_requests r
		WHERE r.id=ws_drafts.request_id AND r.run_id=ws_drafts.run_id AND r.state IN (` + wsWaitStatesSQL() + `))`)
}

// wsDraftsEnded: the request a draft was proposed from no longer waits —
// decided, withdrawn, expired, or replaced (wsSettled).
func (d *DB) wsDraftsEnded(runID, requestID int64) {
	_, _ = d.q.Exec(`DELETE FROM ws_drafts WHERE run_id=? AND request_id=?`, runID, requestID)
}

// wsKeepDraft keeps p as a new draft of s's conversation. nil when it isn't
// kept, with why ("" — over the size cap, which xbind refuses anyway).
func (d *DB) wsKeepDraft(s *wsSession, p wsDraftPlan) (*wsDraft, string, error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, "", err
	}
	if len(raw) > wsDraftBytes {
		return nil, "", nil
	}
	var out *wsDraft
	why := ""
	err = d.Tx(func(t *DB) error {
		t.wsSweepDrafts()
		for t.wsOne(`SELECT COUNT(*) FROM ws_drafts WHERE run_id=? AND owner=?`, s.Run, s.Owner) >= wsDraftsMax {
			old := t.wsOne(`SELECT n FROM ws_drafts WHERE run_id=? AND owner=? AND request_id=0 ORDER BY used_ms, n LIMIT 1`, s.Run, s.Owner)
			if old == 0 {
				why = fmt.Sprintf("Not kept as a draft: this conversation's %d drafts are all plans that wait for your person.", wsDraftsMax)
				return nil
			}
			if _, err := t.q.Exec(`DELETE FROM ws_drafts WHERE run_id=? AND owner=? AND n=?`, s.Run, s.Owner, old); err != nil {
				return err
			}
		}
		var n int
		if err := t.q.QueryRow(`UPDATE ws_sessions SET drafts=drafts+1 WHERE run_id=? AND owner=? RETURNING drafts`, s.Run, s.Owner).Scan(&n); err != nil {
			return err
		}
		now := wsDraftNow()
		if _, err := t.q.Exec(`INSERT INTO ws_drafts (run_id, owner, n, plan, created_ms, used_ms) VALUES (?, ?, ?, ?, ?, ?)`, s.Run, s.Owner, n, string(raw), now, now); err != nil {
			return err
		}
		out = &wsDraft{N: n, Plan: p, Used: now}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return out, why, nil
}

// wsDraftOf is s's draft named name, its use noted (it is kept 24 h from
// now); an error in words when this conversation has none of that name.
func (d *DB) wsDraftOf(s *wsSession, name string) (*wsDraft, error) {
	d.wsSweepDrafts()
	n := wsDraftNum(name)
	var raw string
	var dr wsDraft
	err := d.q.QueryRow(`SELECT n, plan, request_id FROM ws_drafts WHERE run_id=? AND owner=? AND n=?`, s.Run, s.Owner, n).Scan(&dr.N, &raw, &dr.Request)
	if errors.Is(err, sql.ErrNoRows) {
		have := ""
		if names := d.wsDraftNames(s); len(names) > 0 {
			have = " (it has " + strings.Join(names, ", ") + ")"
		}
		return nil, fmt.Errorf("there is no draft %s in this conversation%s: a draft goes once the plan proposed from it is decided, withdrawn or expired, and after 24 h unused. Send the plan with title and changes", clip(strings.TrimSpace(name), 20), have)
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(raw), &dr.Plan); err != nil {
		return nil, err
	}
	dr.Used = wsDraftNow()
	_, _ = d.q.Exec(`UPDATE ws_drafts SET used_ms=? WHERE run_id=? AND owner=? AND n=?`, dr.Used, s.Run, s.Owner, dr.N)
	return &dr, nil
}

// wsDraftNames are s's drafts' ids, in order.
func (d *DB) wsDraftNames(s *wsSession) []string {
	var out []string
	for _, n := range scanIDs(d.q.Query(`SELECT n FROM ws_drafts WHERE run_id=? AND owner=? ORDER BY n`, s.Run, s.Owner)) {
		out = append(out, "p"+strconv.FormatInt(n, 10))
	}
	return out
}

// wsPutDraft keeps dr's changed plan (refused over the size cap: nothing
// changes).
func (d *DB) wsPutDraft(s *wsSession, dr *wsDraft) error {
	raw, err := json.Marshal(dr.Plan)
	if err != nil {
		return err
	}
	if len(raw) > wsDraftBytes {
		return fmt.Errorf("the draft would be %d KiB, and a plan holds at most %d: nothing was changed", len(raw)>>10, wsDraftBytes>>10)
	}
	d.wsSweepDrafts()
	dr.Used = wsDraftNow()
	res, err := d.q.Exec(`UPDATE ws_drafts SET plan=?, used_ms=? WHERE run_id=? AND owner=? AND n=?`, string(raw), dr.Used, s.Run, s.Owner, dr.N)
	if err != nil {
		return err
	}
	if k, _ := res.RowsAffected(); k != 1 {
		return fmt.Errorf("draft %s is gone meanwhile: nothing was changed", dr.Name())
	}
	return nil
}

// wsBindDraft binds dr to the request proposed from it — the draft as the
// call proposed it (dr.Plan), whatever became of its row meanwhile: a
// draft that replaces its own request has that request withdrawn by xbind
// in the same step, and xbind's word of it may reach this backend (the
// settle, which deletes the draft bound to it) before this bind or after.
// Either order ends the same: the row is written whole, not updated. Only
// a request that no longer waits by now (decided that fast) takes the
// draft with it, as its settle would have. → bound.
func (d *DB) wsBindDraft(s *wsSession, dr *wsDraft, requestID int64) bool {
	raw, err := json.Marshal(dr.Plan)
	if err != nil {
		return false
	}
	now, bound := wsDraftNow(), false
	err = d.Tx(func(t *DB) error {
		if t.wsOne(`SELECT 1 FROM ws_requests WHERE id=? AND run_id=? AND state IN (`+wsWaitStatesSQL()+`)`, requestID, s.Run) != 1 {
			_, err := t.q.Exec(`DELETE FROM ws_drafts WHERE run_id=? AND owner=? AND n=?`, s.Run, s.Owner, dr.N)
			return err
		}
		if _, err := t.q.Exec(`INSERT INTO ws_drafts (run_id, owner, n, plan, request_id, created_ms, used_ms) VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(run_id, n) DO UPDATE SET plan=excluded.plan, request_id=excluded.request_id, used_ms=excluded.used_ms WHERE ws_drafts.owner=excluded.owner`,
			s.Run, s.Owner, dr.N, string(raw), requestID, now, now); err != nil {
			return err
		}
		bound = true
		return nil
	})
	if err != nil || !bound {
		return false
	}
	dr.Request, dr.Used = requestID, now
	return true
}

// wsRestoreDraft keeps dr again, unbound, as the call holds it: its row
// went during a call that used it and proposed nothing — the settle of the
// request it was bound to landed between the call's read of the draft and
// its end (that request was decided or withdrawn meanwhile). The model
// was using it, so it is kept, as any unbound draft is. → kept.
func (d *DB) wsRestoreDraft(s *wsSession, dr *wsDraft) bool {
	raw, err := json.Marshal(dr.Plan)
	if err != nil {
		return false
	}
	now := wsDraftNow()
	res, err := d.q.Exec(`INSERT INTO ws_drafts (run_id, owner, n, plan, request_id, created_ms, used_ms) VALUES (?, ?, ?, ?, 0, ?, ?) ON CONFLICT(run_id, n) DO NOTHING`,
		s.Run, s.Owner, dr.N, string(raw), now, now)
	if err != nil {
		return false
	}
	if k, _ := res.RowsAffected(); k != 1 {
		return false
	}
	dr.Request, dr.Used = 0, now
	return true
}
