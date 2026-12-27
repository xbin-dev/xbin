// compact_measure.go — what a run's messages cost in its prompt, as its own
// provider counts them.
//
// A token estimate (four characters each) can't say what a compaction frees.
// A provider may leave the reasoning of earlier turns out of its count, and
// opaque reasoning is stored as JSON around the thought: a line said 26k →
// 19.8k where the provider then counted 24.6k. The run knows better. Every
// answer holds the provider's count of the prompt it was given (messages.meta
// usage), so between two calls the count grew by what the messages between
// them cost. The first call of a turn is the measure: earlier turns are
// counted in it as they will be from then on, and no reasoning of its own
// turn is in it yet.
//
// Two calls with a compaction or an undo between them, or of two models, are
// not compared. In a turn that goes on the reasoning is counted, so what is of
// that turn is measured by its own calls, one to the next. Where nothing was
// measured (one turn so far, a provider that counts nothing) the estimate
// holds. And once the first call after a compaction is answered its step says
// the provider's own figure (countedAfter).
package main

import (
	"encoding/json"
	"math"
)

// meterReads is how many of a run's newest messages are measured.
const meterReads = 400

// contextMeter is what a run's prompt comes to and what its messages cost.
type contextMeter struct {
	text   float64 // counted for an estimated token of text
	reason float64 // …and of reasoning sent back, in turns that ended (1: not known)
	segs   []meterSeg

	base  int  // a count of the run's prompt as it stands
	from  int  // …which has every message before this seq
	known bool // there is one

	turnFrom int     // messages from this seq on are of a turn that goes on
	turn     float64 // …their reasoning's measure
}

// meterSeg: messages lo ≤ seq < hi, between two calls, by their own measure.
type meterSeg struct {
	lo, hi int
	text   float64
}

// cost is what a message costs in the next prompt, whole (a masked one is
// its stub: sentTokens).
func (c *contextMeter) cost(m *Message, carry replayCarry) float64 {
	text := c.text
	for _, s := range c.segs {
		if m.Seq >= s.lo && m.Seq < s.hi {
			text = s.text
			break
		}
	}
	reason := c.reason
	if m.Seq >= c.turnFrom {
		reason = c.turn
	}
	return float64(m.Tokens)*text + float64(replayTokens(m, carry))*reason
}

// size is what the run's next prompt comes to with nothing new in it: the
// base and the live messages since. msgs holds at least those.
func (c *contextMeter) size(msgs []*Message, jobs map[string]int, carry replayCarry) int {
	n := float64(c.base)
	for _, m := range msgs {
		switch {
		case m.Compacted || m.Seq < c.from:
		case m.Masked && m.Role == "tool":
			n += float64(sentTokens(m, jobs))
		default:
			n += c.cost(m, carry)
		}
	}
	return int(math.Round(n))
}

// contextCut is a compaction or an undo: counts before and after it are not
// of the same context. seq: the newest message then; after: what the prompt
// came to (0: a step from before that was said).
type contextCut struct {
	Seq   int `json:"seq"`
	After int `json:"afterTokens"`
}

func (d *DB) contextCuts(run int64) []contextCut {
	rows, err := d.q.Query(`SELECT detail FROM steps WHERE run_id=? AND kind IN ('compaction', ?) AND json_valid(detail) ORDER BY seq DESC LIMIT 50`, run, undoStepKind)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []contextCut // newest first
	for rows.Next() {
		var raw string
		c := contextCut{Seq: -1}
		if rows.Scan(&raw) == nil && json.Unmarshal([]byte(raw), &c) == nil {
			out = append(out, c)
		}
	}
	return out
}

// measured is run's meter, and the newest messages of its own (a fork's
// copies are counted in its source), oldest first: without their content,
// but a masked one's.
func (d *DB) measured(run int64, carry replayCarry) (*contextMeter, []*Message) {
	c := &contextMeter{text: 1, reason: 1, turnFrom: math.MaxInt, turn: 1}
	msgs := d.lightMessages(`WHERE run_id=? AND role<>'system' AND seq>`+ownAfter+` ORDER BY seq DESC, id DESC LIMIT ?`, run, run, meterReads)
	for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
		msgs[i], msgs[j] = msgs[j], msgs[i]
	}
	type call struct {
		at, seq, count int
		start          bool // the first of its turn
	}
	var calls []call
	model := ""
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role != "assistant" || len(msgs[i].Meta) == 0 {
			continue
		}
		var meta msgMeta
		if json.Unmarshal(msgs[i].Meta, &meta) != nil || meta.Usage == nil || meta.Usage.PromptTokens <= promptStale {
			continue
		}
		if model == "" {
			model = meta.Model
		}
		if meta.Model == model {
			calls = append(calls, call{i, msgs[i].Seq, meta.Usage.PromptTokens, i > 0 && msgs[i-1].Role == "user"})
		}
	}
	cuts := d.contextCuts(run)
	apart := func(lo, hi int) bool { // a cut between two calls
		for _, x := range cuts {
			if x.Seq >= lo && x.Seq < hi {
				return true
			}
		}
		return false
	}

	// what the messages between calls next to each other in list (newest
	// first) cost: the measure of their reasoning (left as it is when there
	// was none), then of each stretch's text
	stretches := func(list []call, reason, text *float64) {
		type span struct {
			lo, hi             int
			grew, text, reason float64
		}
		var spans []span
		var all span
		for i := 1; i < len(list); i++ {
			lo, hi := list[i], list[i-1]
			if apart(lo.seq, hi.seq) {
				continue
			}
			s := span{lo: lo.seq, hi: hi.seq, grew: float64(hi.count - lo.count)}
			for _, m := range msgs[lo.at:hi.at] {
				s.text += float64(m.Tokens)
				s.reason += float64(replayTokens(m, carry))
			}
			if s.grew > 0 && s.text > 0 {
				spans = append(spans, s)
				all.grew, all.text, all.reason = all.grew+s.grew, all.text+s.text, all.reason+s.reason
			}
		}
		if all.reason > 0 {
			*reason = min(max((all.grew-all.text)/all.reason, 0), 1.5)
		}
		perText := func(s span) float64 { return min(max((s.grew-*reason*s.reason)/s.text, 0.25), 3) }
		if all.text > 0 && text != nil {
			*text = perText(all)
		}
		for _, s := range spans {
			if s.text >= 100 { // (of a few words the rest of the prompt's own changes would be most)
				c.segs = append(c.segs, meterSeg{s.lo, s.hi, perText(s)})
			}
		}
	}
	var starts, going []call
	goesOn, asked := len(msgs) > 0 && msgs[len(msgs)-1].Role == "tool", -1
	for _, m := range msgs {
		if m.Role == "user" {
			asked = m.Seq
		}
	}
	for _, k := range calls {
		if k.start {
			starts = append(starts, k)
		}
		if goesOn && k.seq > asked {
			going = append(going, k)
		}
	}
	stretches(starts, &c.reason, &c.text)
	if goesOn {
		c.turnFrom = asked + 1
		stretches(going, &c.turn, nil)
	}

	// the count the next prompt builds on: a call since the last cut — in a
	// turn that goes on its latest, else a turn's first — or what the cut
	// itself said
	last := -1
	if len(cuts) > 0 {
		last = cuts[0].Seq
	}
	for _, k := range calls {
		if k.seq <= last {
			break
		}
		if !c.known || !goesOn && k.start {
			c.base, c.from, c.known = k.count, k.seq, true
		}
		if goesOn || k.start {
			break
		}
	}
	if !c.known && len(cuts) > 0 && cuts[0].After > 0 {
		c.base, c.from, c.known = cuts[0].After, last+1, true
	}
	return c, msgs
}

// lightMessages are messages without their content, but a masked one's (its
// stub is made from it), and without the calls' arguments.
func (d *DB) lightMessages(where string, args ...any) []*Message {
	rows, err := d.q.Query(`SELECT id, run_id, seq, role, CASE WHEN masked<>0 THEN content ELSE '' END, name, tool_call_id, '', tokens, compacted, created,
		CASE WHEN role='assistant' THEN meta ELSE '' END, masked FROM messages `+where, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []*Message
	for rows.Next() {
		if m, err := scanMessage(rows.Scan); err == nil {
			out = append(out, m)
		}
	}
	return out
}

// countedAfter: the first call after a compaction was answered as message
// answer, its prompt counted by the provider. The compaction's step says
// that count, less what was added since, in place of the estimate, and the
// open pages hear the step again.
func (e *Engine) countedAfter(t *DB, run *Run, answer *Message, count int) {
	if count <= promptStale {
		return
	}
	st := &Step{}
	if t.q.QueryRow(`SELECT id, run_id, seq, kind, detail, created FROM steps WHERE run_id=? AND kind='compaction' AND `+standsSQL+` ORDER BY seq DESC LIMIT 1`,
		run.ID).Scan(&st.ID, &st.RunID, &st.Seq, &st.Kind, &st.Detail, &st.Created) != nil {
		return
	}
	var said contextCut
	if json.Unmarshal([]byte(st.Detail), &said) != nil || said.After <= 0 || said.Seq < 0 {
		return
	}
	var added int
	_ = t.q.QueryRow(`SELECT COALESCE(SUM(tokens), 0) FROM messages WHERE run_id=? AND compacted=0 AND seq>? AND seq<?`, run.ID, said.Seq, answer.Seq).Scan(&added)
	if count -= added; count <= 0 || count == said.After {
		return
	}
	if t.q.QueryRow(`UPDATE steps SET detail=json_set(detail, '$.afterTokens', ?) WHERE id=? RETURNING detail`, count, st.ID).Scan(&st.Detail) != nil {
		return
	}
	if !tileMode() { // (a tile agent's session has the step as a card, sent once)
		e.emitStep(t, rootOf(run), st)
	}
}
