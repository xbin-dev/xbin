// notify_done.go — the end of what notify_user told (D438). One that isn't
// quiet stands in front of its person until it is done, and what it was about
// this agent alone knows: so its end is said here —
//
//   - by the model, with the key it gave: notify_user {key, done}. The key
//     holds in the conversation, or across an automation's runs: a later run
//     that finds it settled ends what an earlier one told. A call without a
//     key gets one from its answer (ownKey);
//   - by a person who may talk in the conversation, on its card: POST
//     /runs/{id}/notices/{nid}/done — or in their words, which the model reads.
//
// So that a run that never saw the call can end it — another run of the
// automation, a conversation compacted since — what still stands goes with
// every model call of its place, in xbin's closing note (standingLine), and
// of an automation what it told quietly, so that it isn't told again.
package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

func init() {
	routeTables = append(routeTables, func() []routeDef {
		return []routeDef{{"POST /runs/{id}/notices/{nid}/done", needParticipant, handleNoticeDone}}
	})
}

// noteByAgent is ended_by where the model ended it.
const noteByAgent = "agent"

// ownKey is the key of a call that gave none: its answer names it, and
// notify_user done takes it ("_" begins no key a model may give).
func ownKey(id int64) string { return fmt.Sprintf("_%d", id) }

// notifyDone is notify_user {key, done: true}: what stands under the key in
// run's place is over, for everyone it reached. told: the call had something to
// tell too, which done never sends. A real model meant "the export is done" by
// it, and took "nothing stands" for sent: so the answer says that it wasn't.
func (ag *Agent) notifyDone(run *Run, key string, told bool) (string, error) {
	own := strings.HasPrefix(key, "_") && strings.Trim(key[1:], "0123456789") == "" && len(key) > 1
	if key == "" || !own && !notifyKeyRE.MatchString(key) {
		return "", fmt.Errorf("done needs the key of the notification it ends (a–z 0–9 -, or the _number its answer gave), not %q", clip(key, 50))
	}
	root, err := ag.db.getRun(rootOf(run))
	if err != nil {
		return "", err
	}
	if ag.needs == nil {
		return "Nothing to end: this agent sends no notifications (its instance turned them off).", nil
	}
	tgt := ag.notifyTargetOf(root)
	ref := "notify:" + tgt.place + ":" + key
	n := 0
	_ = ag.db.Tx(func(t *DB) error {
		n = t.endNotes(noteByAgent, `kind='notify' AND ref=? AND `+keptSQL+`<>?`, ref, xbin.NotificationQuiet)
		return nil
	})
	if n > 0 {
		return "Ended " + key + ": it is off their screens.", nil
	}
	var b strings.Builder
	if told {
		b.WriteString("Not sent: done only ends what you told them before, and nothing stands under the key " + key + ". To tell them this, call again without done.")
	} else {
		b.WriteString("Nothing stands under the key " + key + ": it was ended already, went quiet, or was never sent.")
	}
	if on := ag.db.standing(tgt.place, ag.needs.inboxNow()); len(on) > 0 {
		b.WriteString(" What stands: " + standingList(on) + ".")
	}
	return b.String(), nil
}

// standingNote is one thing a person was told that isn't done.
type standingNote struct {
	key, title, user string
	at               int64
}

// standingMost is how many of them a model call names.
const standingMost = 6

// standing is what was told in place (notifyTarget) and still stands, newest
// first. On an xbind before D438 what was seen is over.
func (d *DB) standing(place string, inbox int) []standingNote {
	live := liveNote
	if inbox < inboxTwo {
		live = `state=''`
	}
	return d.notesTold(`place=? AND `+live+` AND title<>'' AND `+keptSQL+`<>? ORDER BY id DESC LIMIT 50`, place, place, xbin.NotificationQuiet)
}

// notesTold are notify_user's rows of place where (and args) lets through.
func (d *DB) notesTold(where, place string, args ...any) []standingNote {
	rows, err := d.q.Query(`SELECT ref, title, user, at_ms FROM notify_log WHERE kind='notify' AND `+where, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []standingNote
	for rows.Next() {
		var s standingNote
		if rows.Scan(&s.key, &s.title, &s.user, &s.at) == nil {
			s.key = strings.TrimPrefix(s.key, "notify:"+place+":")
			out = append(out, s)
		}
	}
	return out
}

func standingList(on []standingNote) string {
	var parts []string
	for i, s := range on {
		if i == standingMost {
			parts = append(parts, fmt.Sprintf("and %d more", len(on)-i))
			break
		}
		parts = append(parts, fmt.Sprintf("%s (%q, %s)", s.key, flatClip(s.title, notifyTitleMax), agoWords(nowMs()-s.at)))
	}
	return strings.Join(parts, "; ")
}

// agoWords is how long ago, roughly: a prompt that changes with every call
// for a minute's difference would be new to the provider's cache.
func agoWords(ms int64) string {
	switch h := ms / time.Hour.Milliseconds(); {
	case h < 1:
		return "in the last hour"
	case h < 48:
		return fmt.Sprintf("%d h ago", h)
	default:
		return fmt.Sprintf("%d days ago", h/24)
	}
}

// standingLine is what xbin's closing note (reminderText) says of what run's
// person was told: what isn't done, and an automation's quiet ones; "" when
// there is neither, or the run can't say so.
func (ag *Agent) standingLine(run *Run, cfg Config) string {
	if ag.needs == nil || !ag.db.features || !notifyOffered(cfg, run.Depth) || cfg.denied("notify_user") || hostedID(run.ID) {
		return ""
	}
	place := ag.notifyPlace(run)
	var lines []string
	if on := ag.db.standing(place, ag.needs.inboxNow()); len(on) > 0 {
		lines = append(lines, "You told "+on[0].user+", and it still stands in front of them: "+ownTagSafe(standingList(on))+
			`. notify_user {"key": …, "done": true} ends one that is settled, or that they say is; one that isn't stays as it is, with no need to send it again unless something changed.`)
	}
	if had := ag.db.toldQuietly(place); len(had) > 0 {
		lines = append(lines, "You told "+had[0].user+" before, quietly: "+ownTagSafe(standingList(had))+
			". The same thing isn't told twice; a new one, such as the next report, is.")
	}
	return strings.Join(lines, "\n")
}

// toldQuietly is what an automation's runs told quietly in the last week (as
// long as xbind keeps a quiet one), the newest three: each of its runs is
// new, and would say that the same thing is ready again. A conversation has
// what it told in front of it.
func (d *DB) toldQuietly(place string) []standingNote {
	if strings.HasPrefix(place, "c") {
		return nil
	}
	return d.notesTold(`place=? AND state NOT IN ('unsent','refused','over') AND title<>'' AND `+keptSQL+`=? AND at_ms>? ORDER BY id DESC LIMIT 3`,
		place, place, xbin.NotificationQuiet, nowMs()-7*24*time.Hour.Milliseconds())
}

// notifyPlace is a top-level run's place: its automation, else itself.
func (ag *Agent) notifyPlace(run *Run) string {
	switch run.Origin {
	case "schedule", "watcher", "trigger":
		if run.OriginID != 0 {
			return fmt.Sprintf("%s:%d", run.Origin, run.OriginID)
		}
	}
	return fmt.Sprintf("c%d", run.ID)
}

// --- its card ----------------------------------------------------------------------

// addNotices puts, on each notify_user call's result among views, how what
// it told stands (`notice`): {id, state: open | done | again, level, by?, at?} —
// only for one that isn't quiet: a quiet one is over when it is looked at.
func (e *Engine) addNotices(run int64, msgs []*Message, views []map[string]any) {
	var at map[string]int // call → its view
	for i, m := range msgs {
		if m.Role == "tool" && m.Name == "notify_user" && m.ToolCallID != "" {
			if at == nil {
				at = map[string]int{}
			}
			at[m.ToolCallID] = i
		}
	}
	if at == nil || !e.db.features {
		return
	}
	rows, err := e.db.q.Query(`SELECT id, call, state, `+keptSQL+`, needs, ended_by, ended_ms FROM notify_log
		WHERE root=? AND kind='notify' AND call<>'' AND state IN ('', 'read', 'resolved', 'over')`, run)
	if err != nil {
		return
	}
	defer rows.Close()
	seenIsOver := e.ag != nil && e.ag.needs.inboxNow() < inboxTwo
	for rows.Next() {
		var id, needs, ended int64
		var call, state, level, by string
		if rows.Scan(&id, &call, &state, &level, &needs, &by, &ended) != nil || level == xbin.NotificationQuiet {
			continue
		}
		i, ok := at[call]
		if !ok || state == "read" && seenIsOver {
			continue
		}
		n := map[string]any{"id": id, "level": level, "needs": needs != 0, "state": map[string]string{"": "open", "read": "open", "resolved": "done", "over": "again"}[state]}
		if state == "resolved" {
			n["by"], n["at"] = by, ended
		}
		views[i]["notice"] = n
	}
}

// cardsMoved shows again, once this commits, the cards of the rows where
// (and args) lets through.
func (d *DB) cardsMoved(where string, args ...any) {
	rows, err := d.q.Query(`SELECT root, call FROM notify_log WHERE call<>'' AND `+where, args...)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var root int64
		var call string
		if rows.Scan(&root, &call) == nil {
			d.AfterCommit(func() { cardMoved(root, call) })
		}
	}
}

// cardMoved sends a call's row again to who has its conversation open.
func cardMoved(root int64, call string) {
	ag := projAg()
	if ag == nil || ag.eng == nil {
		return
	}
	if id, _, err := ag.db.toolResultRow(root, call); err == nil {
		ag.eng.emitMessageID(ag.db, root, root, id)
	}
}

// handleNoticeDone: POST /runs/{id}/notices/{nid}/done (needParticipant) — a
// person says what a notification of this conversation asked is done: it goes
// for everyone it reached, as if the agent had ended it. Said twice, it is
// done all the same.
func handleNoticeDone(w http.ResponseWriter, r *http.Request) {
	run, err := agent.db.getRun(pathID(r))
	if err != nil {
		xbin.WriteError(w, 404, "no such run")
		return
	}
	nid, _ := strconv.ParseInt(r.PathValue("nid"), 10, 64)
	var state string
	err = agent.db.Tx(func(t *DB) error {
		if err := t.q.QueryRow(`SELECT state FROM notify_log WHERE id=? AND root=? AND kind='notify'`, nid, rootOf(run)).Scan(&state); err != nil {
			return err
		}
		if t.endNotes(callerOf(r).user, `id=?`, nid) > 0 {
			state = "resolved"
		}
		return nil
	})
	switch {
	case err != nil:
		xbin.WriteError(w, 404, "no such notification in this conversation")
	case state != "resolved":
		xbin.WriteError(w, http.StatusConflict, "it was sent again since: the newer one says how it is")
	default:
		xbin.WriteJSON(w, 200, map[string]any{"ok": true})
	}
}
