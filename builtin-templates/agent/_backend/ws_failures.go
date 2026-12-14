// ws_failures.go — a tile agent's failed turn and what became of it (D334;
// docs/workspace-agent.md §Tile agents): the workspace agent may send a
// tile agent it started on with xbin's own preset words, unasked
// (tile_agent_nudge → POST /delegate/term-sessions/{id}/nudge), and each
// failure of a tile agent this backend follows is a record of its own — the
// turn, when, the error as read then, the update that told the conversation
// of it — which a later turn that ended without one resolves, saying when
// and how: sent on by the agent's preset, by a message of the agent's, by
// its person, or by a resume of it. The page and the app draw the record on
// the tile agent's card and on the update's line (cards → agents[].failures).
//
// A turn that fails leaves its session open in xbind (status "error"): the
// row is "failed" and still followed — read again on every pass, as a live
// one is — until xbind says the session ended. A failure whose session
// ended without another good turn stays unresolved. The newest eight per
// tile agent are kept; a row from before this has none, and every reader
// does without.
package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"

	xbin "github.com/xbin-dev/xbin/sdk"
)

const (
	wsFailuresKept = 8   // per tile agent: the newest
	wsFailureText  = 600 // the error as a record keeps it
)

func init() { schemaAdds = append(schemaAdds, (*DB).addWsFailures) }

// addWsFailures makes the records' table (schemaAdds: additive,
// idempotent; the tile agents' column that names the row a resume
// continues, ws_agents.resumes, is ws_store.go's).
func (d *DB) addWsFailures() error {
	if _, err := d.q.Exec(`CREATE TABLE IF NOT EXISTS ws_failures (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  run_id      INTEGER NOT NULL,
  agent_id    INTEGER NOT NULL,             -- ws_agents.id
  turn        INTEGER NOT NULL DEFAULT 0,   -- the turn that stopped with the error (xbind's count of prompts)
  at_ms       INTEGER NOT NULL DEFAULT 0,
  error       TEXT    NOT NULL DEFAULT '',  -- the error as xbind's read gave it then
  msg_id      INTEGER NOT NULL DEFAULT 0,   -- the update that told the conversation of it
  via         TEXT    NOT NULL DEFAULT '',  -- what this backend last sent it since: preset:<name> | message
  via_turn    INTEGER NOT NULL DEFAULT 0,   -- … and the turn that began
  resolved_ms INTEGER NOT NULL DEFAULT 0,
  resolved_by TEXT    NOT NULL DEFAULT ''   -- preset | message | person | resume | '' (resolved, who not known)
);
CREATE INDEX IF NOT EXISTS idx_ws_failures_agent ON ws_failures(agent_id, id);
CREATE INDEX IF NOT EXISTS idx_ws_failures_run ON ws_failures(run_id, msg_id);`); err != nil {
		return err
	}
	return nil
}

func init() {
	runDeletedHooks = append(runDeletedHooks, func(t *DB, runID int64) error {
		_, err := t.q.Exec(`DELETE FROM ws_failures WHERE run_id=?`, runID)
		return err
	})
}

// wsTurnFailure is one failure of a tile agent, as the cards give it.
type wsTurnFailure struct {
	ID    int64  `json:"id"`
	Agent int64  `json:"agent"`
	Turn  int    `json:"turn"`
	At    int64  `json:"atMs"`
	Error string `json:"error"`
	// Msg is the update that told the conversation of it (0: not told yet)
	Msg int64 `json:"msgId,omitempty"`
	// Resolved is when a later turn ended without an error (0: it stands);
	// By says how: preset (sent on by the agent's preset of xbin's words),
	// message (by a message of the agent's), person (by its person), resume
	// (a resume of it ended a turn well), "" (resolved; who not known)
	Resolved int64  `json:"resolvedMs,omitempty"`
	By       string `json:"resolvedBy,omitempty"`
	Preset   string `json:"preset,omitempty"` // the preset, when By is preset
	via      string
	viaTurn  int
}

const wsFailureCols = `id, agent_id, turn, at_ms, error, msg_id, resolved_ms, resolved_by, via, via_turn`

func scanWsTurnFailure(scan func(...any) error) (wsTurnFailure, error) {
	var f wsTurnFailure
	err := scan(&f.ID, &f.Agent, &f.Turn, &f.At, &f.Error, &f.Msg, &f.Resolved, &f.By, &f.via, &f.viaTurn)
	if p, ok := strings.CutPrefix(f.via, "preset:"); ok && f.By == "preset" {
		f.Preset = p
	}
	return f, err
}

// wsFailuresOf are a tile agent's failure records, newest first.
func (d *DB) wsFailuresOf(agentID int64) []wsTurnFailure {
	rows, err := d.q.Query(`SELECT `+wsFailureCols+` FROM ws_failures WHERE agent_id=? ORDER BY id DESC LIMIT ?`, agentID, wsFailuresKept)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []wsTurnFailure
	for rows.Next() {
		if f, err := scanWsTurnFailure(rows.Scan); err == nil {
			out = append(out, f)
		}
	}
	return out
}

// wsFailureAdd records a tile agent's turn that stopped with an error, and
// keeps the newest wsFailuresKept of its records.
func (d *DB) wsFailureAdd(run, agentID int64, turn int, errText string) {
	if _, err := d.q.Exec(`INSERT INTO ws_failures (run_id, agent_id, turn, at_ms, error) VALUES (?, ?, ?, ?, ?)`,
		run, agentID, turn, nowMs(), clip(strings.TrimSpace(errText), wsFailureText)); err != nil {
		return
	}
	_, _ = d.q.Exec(`DELETE FROM ws_failures WHERE agent_id=?1 AND id NOT IN (SELECT id FROM ws_failures WHERE agent_id=?1 ORDER BY id DESC LIMIT ?2)`, agentID, wsFailuresKept)
}

// wsFailureVia notes what this backend just sent a tile agent with a failure
// that stands — a preset, a message — and the turn it began (0: not known;
// the next one is taken): how a later good turn is said to have resolved it.
func (d *DB) wsFailureVia(agentID int64, via string, turn int) {
	if turn <= 0 {
		var cur int
		_ = d.q.QueryRow(`SELECT turn FROM ws_agents WHERE id=?`, agentID).Scan(&cur)
		turn = cur + 1
	}
	_, _ = d.q.Exec(`UPDATE ws_failures SET via=?, via_turn=? WHERE agent_id=? AND resolved_ms=0`, via, turn, agentID)
}

// wsFailureResolve resolves a tile agent's failures that stand, of turns
// before turn — a turn that ended without an error: by what this backend
// sent it when that is the turn it began, by its person when this backend
// sent nothing since, else without saying who. How many it resolved.
func (d *DB) wsFailureResolve(agentID int64, turn int) int {
	n := 0
	for _, f := range d.wsFailuresOf(agentID) {
		if f.Resolved != 0 || f.Turn >= turn {
			continue
		}
		by := ""
		switch {
		case f.via == "":
			by = "person"
		case f.viaTurn == turn && strings.HasPrefix(f.via, "preset:"):
			by = "preset"
		case f.viaTurn == turn:
			by = f.via
		}
		if res, err := d.q.Exec(`UPDATE ws_failures SET resolved_ms=?, resolved_by=? WHERE id=? AND resolved_ms=0`, nowMs(), by, f.ID); err == nil {
			if k, _ := res.RowsAffected(); k == 1 {
				n++
			}
		}
	}
	return n
}

// wsFailureResolveAll resolves every failure of a tile agent that stands,
// as by — a resume of it that ended a turn well.
func (d *DB) wsFailureResolveAll(agentID int64, by string) int {
	res, err := d.q.Exec(`UPDATE ws_failures SET resolved_ms=?, resolved_by=? WHERE agent_id=? AND resolved_ms=0`, nowMs(), by, agentID)
	if err != nil {
		return 0
	}
	k, _ := res.RowsAffected()
	return int(k)
}

// wsFailureTold links a tile agent's failure of turn to the update that
// told the conversation of it (wsDeliver's mark).
func (d *DB) wsFailureTold(agentID int64, turn int, msgID int64) {
	_, _ = d.q.Exec(`UPDATE ws_failures SET msg_id=? WHERE id=(SELECT id FROM ws_failures WHERE agent_id=? AND turn=? AND msg_id=0 ORDER BY id DESC LIMIT 1)`, msgID, agentID, turn)
}

// wsFailureSeen keeps the records as a tile agent moves from row to next
// (wsSeen): a turn that stopped with an error is a new record; a later
// turn that ended without one resolves what stands — and, for a tile
// agent that resumes another, that one's too. True: a record changed.
func (ag *Agent) wsFailureSeen(row, next *wsAgentRow) bool {
	changed := false
	if next.Status == "failed" && (row.Status != "failed" || next.Turn > row.Turn) {
		ag.db.wsFailureAdd(row.Run, row.ID, next.Turn, next.Last)
		changed = true
	}
	if next.Status == "idle" && !next.Waits && next.Turn > 0 && (row.Status != "idle" || next.Turn > row.Turn) {
		if ag.db.wsFailureResolve(row.ID, next.Turn) > 0 {
			changed = true
		}
		if r := ag.db.wsAgentResumes(row.ID); r != 0 && ag.db.wsFailureResolveAll(r, "resume") > 0 {
			changed = true
		}
	}
	return changed
}

// wsAgentResumes is the row tile agent id continues (a resume start; 0: none).
func (d *DB) wsAgentResumes(id int64) int64 {
	var r int64
	_ = d.q.QueryRow(`SELECT resumes FROM ws_agents WHERE id=?`, id).Scan(&r)
	return r
}

// wsNoteResume records that tile agent row continues the session a resume
// start named (start.Resume): a good turn of it resolves that one's failures.
func (d *DB) wsNoteResume(row *wsAgentRow, resumed string) {
	if row == nil || resumed == "" {
		return
	}
	if old, err := d.wsAgentOf(row.Run, resumed); err == nil && old.ID != row.ID {
		_, _ = d.q.Exec(`UPDATE ws_agents SET resumes=? WHERE id=?`, old.ID, row.ID)
	}
}

// --- the person's switch, as xbind last said it ----------------------------------------

// wsNudgeOffSaid: xbind's last state said the person turned presets off
// (GET /delegate/state nudge: false). What the failure's update says first;
// xbind refuses a preset anyway.
var wsNudgeOffSaid atomic.Bool

func wsLearnNudge(st wsState) { wsNudgeOffSaid.Store(st.Nudge != nil && !*st.Nudge) }

// --- what the conversation is told -----------------------------------------------------

// wsFailedNext is what to do about a tile agent's failed turn, in the
// update that tells of it and in tile_agent_result (D334): send it on with
// xbin's words when the error reads as passing, tell the person when it
// needs them, message it when it should work otherwise.
func wsFailedNext(a *wsAgentRow) string {
	if wsNudgeOffSaid.Load() {
		return fmt.Sprintf("Its session is still open. Your person turned off sending tile agents on with xbin's words: tell them the error in a sentence — they can send it on from %s's Agent tab. tile_agent_result reads what it left.", a.Tile)
	}
	return fmt.Sprintf("Its session is still open. If the error reads as passing — a rate limit, a network or provider error, \"try again\" — send it on once with tile_agent_nudge {\"agent\": \"#%d\", \"preset\": \"resume\"} (xbin's own words: no approval, nothing of yours goes). "+
		"If it needs your person — a used-up quota or budget, a sign-in, a setting — tell them, and send it on that way once they say it is fixed. "+
		"If it needs the tile agent to work differently, that is tile_agent_message (your person sees it). If it fails the same way after being sent on, tell your person, with the error; don't send it on again. tile_agent_result reads what it left.", a.ID)
}

// wsResolvedWords says, in the first update of a good turn after a
// failure the conversation was told of, that the failure is resolved (""
// otherwise: no failure, one still standing, or one said resolved before).
func (d *DB) wsResolvedWords(a *wsAgentRow) string {
	fs := d.wsFailuresOf(a.ID)
	if len(fs) == 0 || fs[0].Resolved == 0 || a.ToldTurn > fs[0].Turn {
		return ""
	}
	return " Its earlier failure is resolved: this turn ended without an error."
}

// --- the tool ---------------------------------------------------------------------------

func wsNudgeTool(ctx context.Context, ag *Agent, s *wsSession, c coordCall) (string, error) {
	preset := strings.TrimSpace(str(c.Args["preset"]))
	if preset != "resume" && preset != "report" {
		return "", errors.New(`preset: "resume" (after a turn that stopped with an error) or "report" (where it stands, changing nothing) — xbin's words, never yours`)
	}
	row, err := ag.wsLiveAgent(ctx, s, fmt.Sprint(orAny(c.Args["agent"], "")))
	if err != nil {
		return "", err
	}
	if !row.followed() {
		return fmt.Sprintf("Not sent: tile agent #%d is %s, and a preset goes only to an open session. tile_agent_result says whether it can be continued where it stopped (tile_agent_start with resume asks your person).", row.ID, orStr(row.Status, "ended")), nil
	}
	dry := c.Args["dry_run"] == true
	var out wsNudged
	err = ag.wsWith(ctx, s, func(sid string) (err error) { out, err = wsX.AgentNudge(ctx, sid, row.Session, preset, dry); return })
	if err != nil {
		if said := wsNudgeRefused(row, err); said != "" {
			return said, nil
		}
		return "", err
	}
	if dry {
		return fmt.Sprintf("This would send tile agent #%d in %s xbin's %s words, exactly: «%s» No approval: none of your words go. Nothing was sent.", row.ID, row.Tile, preset, wsPlain(out.Text)), nil
	}
	ag.db.wsFailureVia(row.ID, "preset:"+preset, out.Turn)
	_, _ = ag.db.q.Exec(`UPDATE ws_agents SET status='running', updated_ms=? WHERE id=? AND status IN ('failed','idle')`, nowMs(), row.ID)
	wsArmPoll()
	ag.wsChanged(s.Run, "agent")
	return fmt.Sprintf("Sent tile agent #%d in %s on with xbin's %s words — no approval: none of yours went: «%s» It is working; you are told when it ends its turn or fails. If it fails the same way again, tell your person, with the error — don't send it on again.",
		row.ID, row.Tile, preset, wsPlain(out.Text)), nil
}

// wsNudgeRefused is xbind's refusal of a preset as the tool answers it —
// xbind's words, and what to do — "" for what isn't a refusal (the caller's
// error).
func wsNudgeRefused(row *wsAgentRow, err error) string {
	if errors.Is(err, errWsUnavailable) {
		return fmt.Sprintf("Not sent: this xbin can't send tile agents on with its own words yet. Tell your person the error; they can send it on from %s's Agent tab.", row.Tile)
	}
	var de *xbin.DelegateError
	if !errors.As(err, &de) {
		return ""
	}
	said := strings.TrimSuffix(strings.TrimPrefix(orStr(de.Message, err.Error()), "nothing was sent: "), ".")
	switch de.Refusal {
	case "nudge-off", "resumed-twice", "nudge-limit":
		return "Not sent — xbin: " + said + ". Tell your person now, in a sentence, with the error; don't send it on another way."
	case "waits":
		return "Not sent — xbin: " + said + ". Only your person answers it."
	case "working":
		return "Not sent — xbin: " + said + "."
	case "not-failed", "not-own", "session", "nudge-body":
		return "Not sent — xbin: " + said + "."
	case "taint":
		return "Not sent — " + wsRefusal(err) + "."
	}
	return ""
}

// followed: xbind may still change it — a live tile agent, or one whose
// last turn failed and whose session xbind keeps open (D334).
func (a *wsAgentRow) followed() bool { return a.live() || a.Status == "failed" }
