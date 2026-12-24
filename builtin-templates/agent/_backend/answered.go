package main

// answered.go — a turn that ends before the agent has answered: by a
// failure, a used-up quota, its step cap, or the person's Stop. What its
// sub-agents had answered by then is work the person paid for and hasn't
// seen: it stands in cards further up, one for each, where nobody looks. So
// the end says who had answered, with their answers a click away (a journal
// note: its text in the open, `more` behind it).
//
// The model has them already, or gets them with its next message: an answer
// not read yet stays undelivered (links.go), or goes with the note of a
// stopped turn (tile_turn.go stopBelow).

import (
	"fmt"
	"strings"
)

// answeredMax bounds the answers a note carries.
const answeredMax = 32 << 10

// untold are the answers of run's sub-agents and workflows that no reply of
// its own came after: nobody has told the person of them. An answer the
// conversation hasn't read is untold whatever it said since. Of one that
// worked more than once, the last.
func (d *DB) untold(run *Run) []*Link {
	var said int // its newest reply that ended a turn, by its place
	_ = d.q.QueryRow(`SELECT COALESCE(MAX(seq), 0) FROM messages WHERE run_id=? AND role='assistant'
		AND (tool_calls='' AND content<>'' OR tool_calls LIKE '%"name":"finish"%')`, run.ID).Scan(&said)
	var out []*Link
	at := map[int64]int{}
	for _, l := range d.queryLinks(`WHERE parent_id=? AND state=? AND outcome<>? ORDER BY settled, id`, run.ID, linkDone, outcomeIncomplete) {
		if strings.TrimSpace(l.Result) == "" {
			continue
		}
		if at := d.readAt(run.ID, l); l.Delivered && at > 0 && at < said {
			continue
		}
		if i, ok := at[l.ChildID]; ok {
			out[i] = l
			continue
		}
		at[l.ChildID] = len(out)
		out = append(out, l)
	}
	return out
}

// readAt is the place of the message that brought l's answer to its
// conversation: the call that waited for it, else the first since that has
// it (a notice, a wait, a stopped turn's note); 0: none yet.
func (d *DB) readAt(run int64, l *Link) int {
	var at int
	if l.Mode == "fg" && l.ToolCallID != "" {
		_ = d.q.QueryRow(`SELECT COALESCE(MAX(seq), 0) FROM messages WHERE run_id=? AND role='tool' AND tool_call_id=?`, run, l.ToolCallID).Scan(&at)
	} else {
		_ = d.q.QueryRow(`SELECT COALESCE(MIN(seq), 0) FROM messages WHERE run_id=?1 AND role<>'assistant' AND created>=?2
			AND (content LIKE ?3 OR meta LIKE ?3)`, run, l.Settled, fmt.Sprintf("%%--- #%d %%", l.ChildID)).Scan(&at)
	}
	return at
}

// answeredLate: a sub-agent of a conversation that stopped on an error
// answered since: the note for it alone. Nothing starts the conversation
// for it (its next message does), so nothing else would say it.
func (e *Engine) answeredLate(t *DB, parent, link int64) {
	p, err := t.getRun(parent)
	if err != nil || p.Status != statusError {
		return
	}
	if l, err := t.getLink(link); err == nil && l.State == linkDone && l.Outcome != outcomeIncomplete && strings.TrimSpace(l.Result) != "" {
		e.sayAnswered(t, p, []*Link{l})
	}
}

// sayAnswered writes the note for a conversation whose turn just ended
// without its answer (ls nil: all that is untold). In a tile's session the
// prompt's end says it: sub-agents work on until then.
func (e *Engine) sayAnswered(t *DB, run *Run, ls []*Link) {
	if run.ParentID != 0 || run.Engine != "" || tileMode() {
		return
	}
	e.writeAnswered(t, run, ls)
}

func (e *Engine) writeAnswered(t *DB, run *Run, ls []*Link) {
	if ls == nil {
		ls = t.untold(run)
	}
	if len(ls) == 0 {
		return
	}
	var names []string
	var more strings.Builder
	each := max(answeredMax/len(ls), 1<<10)
	for _, l := range ls {
		name := t.linkName(l)
		names = append(names, name)
		body, cut := t.cutResult(l, each)
		if cut != "" {
			body += "\n…"
		}
		fmt.Fprintf(&more, "### %s\n\n%s\n\n", name, strings.TrimSpace(body))
	}
	const shown = 8
	if n := len(names); n > shown {
		names = append(names[:shown], fmt.Sprintf("%d more", n-shown))
	}
	e.emitStep(t, rootOf(run), t.journal(run.ID, "note", map[string]string{
		"text": "Answered before it stopped: " + strings.Join(names, ", "), "more": strings.TrimSpace(more.String())}))
}

// linkName is what people know a delegation by.
func (d *DB) linkName(l *Link) string {
	if s := strings.TrimSpace(l.Label); s != "" {
		return s
	}
	if r, err := d.getRun(l.ChildID); err == nil && r.Title != "" {
		return r.Title
	}
	return fmt.Sprintf("#%d", l.ChildID)
}

// sayAnswered is the prompt's end, when the turn stopped before the agent
// had answered (runTurn): said while the turn is still open, so it stands
// in it.
func (ss *tileSession) sayAnswered(run *Run) {
	_ = ss.eng.fenced(func(t *DB) error {
		ss.eng.writeAnswered(t, run, nil)
		return nil
	})
}
