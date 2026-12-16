package term

// subwatch.go — a sub-agent's watcher (D345, subagent.go): from its start
// to its end, one goroutine per child sends its task once its agent is up,
// follows its log (what a client's ?follow=1 reads), keeps the child's
// state on its node and in the parent's log (EvSubagent), and makes each
// finished turn's result: the last answer — the agent's text after its
// last tool call, else the turn's — scrubbed and capped, and the files the
// turn changed, from xbind's per-turn diff (agentdiff.go) where the tile
// has git. It ends the child when the parent ends (closed, crashed, ended
// by xbind) and when it rested subIdleEnd after its last result was
// delivered.
//
// EXACTLY ONCE: a result goes to the parent as the answer of a tool call
// that waits on the child (subAwait) or, when none does, as a message in
// the parent's conversation (subSend) — whichever sets the node's
// `delivered` to its turn first, under subMu. A wait that ends without
// taking what came (its time ran out, its client went away) hands it to
// the message path on its way out. A wait for the person is told the same
// way, once a turn (`told`).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xbin-dev/xbin/internal/agent"
)

// subWatch is one child's watcher state (its goroutine only).
type subWatch struct {
	m             *Manager
	parent, child *Session
	status        string     // the child's last status
	login         bool       // its last status says it is signed out
	turnText      []byte     // the agent's text this turn (its main thread)
	last          []byte     // …since its last tool call: its answer
	end           *turnEnded // a turn.end not yet made a result (the status that follows it does)
	detail        string     // the last status's detail (an error's, an exit's)
}

// turnEnded is a child's turn.end as the watcher keeps it.
type turnEnded struct {
	turn      uint64
	stop, err string
	seq       uint64
}

// subTextKeep bounds what the watcher keeps of a turn's text.
const subTextKeep = 64 << 10

// followChild is the watcher of child, a sub-agent of parent given task.
func (m *Manager) followChild(parent, child *Session, task string) {
	st, pst := child.agent, parent.agent
	w := &subWatch{m: m, parent: parent, child: child}
	pdone := pst.done
	select {
	case <-st.ready:
	case <-st.done:
	case <-pdone:
		pdone = nil
		m.endChild(child, "This session was ended: the session that started it as a sub-agent ended.")
	}
	st.mu.Lock()
	startErr := st.startErr
	st.mu.Unlock()
	if pdone != nil && startErr == nil {
		ctx, cancel := context.WithTimeout(context.Background(), flushTimeout)
		_, err := m.AgentPromptWith(ctx, child.ID, agent.Prompt{Text: task, From: FromParent})
		cancel()
		if err != nil && !errors.Is(err, agent.ErrEnded) {
			w.publish(SubError, "", &subResult{Turn: 1, Stop: "error", Error: "its task could not be sent: " + err.Error()})
		}
	}
	var since uint64
	var idle *time.Timer
	idleC := func() <-chan time.Time {
		if idle == nil {
			return nil
		}
		return idle.C
	}
	for {
		next := st.log.Wait() // (taken before the read: nothing appended between is missed)
		evs, _ := st.log.Since(since)
		for _, e := range evs {
			since = max(since, e.Seq)
			w.observe(e)
		}
		w.settle()
		if idle != nil {
			idle.Stop()
			idle = nil
		}
		if at := w.idleAt(); !at.IsZero() {
			idle = time.NewTimer(time.Until(at.Add(subIdleEnd)))
		}
		select {
		case <-next:
		case <-st.done:
			evs, _ := st.log.Since(since)
			for _, e := range evs {
				w.observe(e)
			}
			w.ended()
			return
		case <-pdone:
			pdone = nil
			w.quiet()
			m.endChild(child, "This session was ended: the session that started it as a sub-agent ended.")
		case <-idleC():
			idle = nil
			if at := w.idleAt(); !at.IsZero() && time.Since(at) >= subIdleEnd {
				w.quiet()
				m.endChild(child, fmt.Sprintf("This sub-agent was ended: it rested %s after its last result reached the session that started it. Its transcript stays in your history.", durWords(subIdleEnd)))
			}
		}
	}
}

// observe takes one event of the child's log.
func (w *subWatch) observe(e agent.Event) {
	switch e.Type {
	case agent.EvMessageDelta:
		var d struct{ Role, Text, Parent string }
		if json.Unmarshal(e.Data, &d) != nil || d.Parent != "" {
			return
		}
		if d.Role == "user" { // a turn starts: what came before is an earlier turn's
			w.turnText, w.last = w.turnText[:0], w.last[:0]
			return
		}
		w.turnText = keepHead(append(w.turnText, d.Text...))
		w.last = keepHead(append(w.last, d.Text...))
	case agent.EvToolCall:
		var d struct{ Parent string }
		if json.Unmarshal(e.Data, &d) == nil && d.Parent == "" {
			w.last = w.last[:0] // the answer is what it says after its last call
		}
	case agent.EvStatus:
		var d struct {
			Status, Detail, Why string
			Login               *struct{ Needed bool }
		}
		if json.Unmarshal(e.Data, &d) != nil {
			return
		}
		if d.Status != "" {
			if d.Status != w.status && d.Detail == "" {
				w.detail = ""
			}
			w.status = d.Status
		}
		w.login = d.Login != nil && d.Login.Needed
		if d.Detail != "" {
			w.detail = d.Detail
		}
		if d.Why != "" {
			w.detail = d.Why
		}
	case agent.EvTurnEnd:
		var d struct {
			Turn       uint64
			StopReason string
			Error      string
		}
		if json.Unmarshal(e.Data, &d) == nil && d.Turn > 0 {
			w.end = &turnEnded{d.Turn, d.StopReason, d.Error, e.Seq}
		}
	}
}

// keepHead keeps a turn's text under subTextKeep: its start, which is
// what an answer that runs long cuts to anyway.
func keepHead(b []byte) []byte {
	if len(b) <= subTextKeep {
		return b
	}
	return b[:subTextKeep]
}

// settle works out the child's state after what was observed, and tells.
func (w *subWatch) settle() {
	st := w.child.agent
	pending, questions := st.perms.Count(), len(st.drv.PendingElicitations())
	needs := ""
	switch {
	case w.login:
		needs = "signin"
	case questions > 0:
		needs = "question"
	case pending > 0, w.status == "waiting_permission":
		needs = "approval"
	}
	var res *subResult
	state := SubWorking
	switch {
	case w.status == "exited":
		return // its end is ended()'s
	case needs != "":
		state = SubNeeds
	case !w.hasTurn() && w.end == nil && (w.status == "" || w.status == "starting" || w.status == "idle"):
		state = SubStarting // up or not, its task isn't in yet
	case w.status == "idle", w.status == "error":
		state = SubIdle
		if w.status == "error" {
			state = SubError
		}
		switch {
		case w.end != nil: // its turn ended: the result
			res = w.result(w.end.turn, w.end.stop, w.end.err, w.end.seq)
			w.end = nil
		case w.hasResult():
		case w.status == "error" && w.detail != "":
			res = w.result(w.curTurn(), "error", w.detail, 0)
		case w.status == "idle":
			state = SubWorking // a prompt went in, and its turn hasn't said so yet
		}
	}
	w.publish(state, needs, res)
}

// hasTurn: a prompt went in. hasResult: the turn it is on has one.
func (w *subWatch) hasTurn() bool { return w.curTurn() > 0 }
func (w *subWatch) curTurn() uint64 {
	st := w.child.agent
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.turn
}
func (w *subWatch) hasResult() bool {
	t := w.curTurn()
	subMu.Lock()
	defer subMu.Unlock()
	c := nodeOf(w.child)
	return c != nil && c.res != nil && c.res.Turn >= t
}

// result is turn's result: the answer, the error, the files.
func (w *subWatch) result(turn uint64, stop, errText string, endSeq uint64) *subResult {
	subMu.Lock()
	secret := append([]byte(nil), nodeOf(w.child).scrub...)
	subMu.Unlock()
	defer clear(secret)
	r := &subResult{Turn: turn, Stop: stop}
	answer := strings.TrimSpace(string(w.last))
	if answer == "" {
		answer = strings.TrimSpace(string(w.turnText))
	}
	answer = scrubbed(answer, secret)
	if len(answer) > subAnswerMax {
		cut := subAnswerMax
		for cut > 0 && !utf8.RuneStart(answer[cut]) {
			cut--
		}
		answer, r.Cut = answer[:cut], true
	}
	r.Answer = answer
	r.Error = scrubbed(plainLine(errText), secret)
	if stop != "ended" {
		w.files(r, turn, endSeq)
	} else {
		r.FilesWhy = "its session ended before its turn did"
	}
	return r
}

// files is what turn changed in the tile: xbind's per-turn diff, once the
// turn's snapshot ran.
func (w *subWatch) files(r *subResult, turn, endSeq uint64) {
	snap := w.child.agent.snap
	if snap == nil {
		r.FilesWhy = "the tile isn't a git repository, so xbind keeps no diff of a turn"
		return
	}
	snap.syncFor(diffTimeout + 2*time.Second)
	snap.mu.Lock()
	off, open := snap.off, snap.pending["turn:"+fmt.Sprint(turn)] > 0
	snap.mu.Unlock()
	evs, _ := w.child.agent.log.Since(endSeq)
	for _, e := range evs {
		if e.Type != EvFilesChanged {
			continue
		}
		var d struct {
			ToolCallID string `json:"toolCallId"`
			Turn       uint64
			Changes    []FileChange
			Error      string
		}
		if json.Unmarshal(e.Data, &d) != nil || d.ToolCallID != "" || d.Turn != turn {
			continue
		}
		if d.Error != "" {
			r.FilesWhy = "xbind couldn't list them: " + plainLine(d.Error)
			return
		}
		r.FilesKnown, r.Files = true, d.Changes
		if len(r.Files) > subFilesMax {
			r.FilesMore, r.Files = len(r.Files)-subFilesMax, r.Files[:subFilesMax]
		}
		return
	}
	switch {
	case off:
		r.FilesWhy = "xbind's diff of this session's turns is off (a snapshot of the tile failed)"
	case open:
		r.FilesWhy = "xbind's diff of the turn isn't done yet"
	default:
		r.FilesKnown = true // nothing changed
	}
}

// publish keeps the child's state on its node, tells the waits, logs the
// card's event in the parent's log when the state moved, and hands a
// result — or a wait for the person — that no waiting call takes to the
// message path.
func (w *subWatch) publish(state, needs string, res *subResult) {
	turn := w.curTurn()
	subMu.Lock()
	c, pn := nodeOf(w.child), nodeOf(w.parent)
	if c == nil || pn == nil || c.state == SubEnded {
		subMu.Unlock()
		return
	}
	moved := c.state != state || c.needs != needs || c.turn != turn || res != nil
	c.state, c.needs, c.turn = state, needs, turn
	if res != nil {
		c.res = res
	}
	msg := c.news(w.child.ID)
	if c.busy() || state == SubEnded {
		c.idleSince, c.needs = time.Time{}, needs
	}
	v := c.view(w.child.ID)
	pn.bump()
	subMu.Unlock()
	if moved && !closed(w.parent.agent.done) { // (an ended parent's log is history already)
		w.parent.logEvent(w.m, v.cardEvent())
	}
	if msg != "" {
		w.m.subSend(w.parent, w.child.ID, msg)
	}
}

// news is what child id has for its parent that no waiting call will
// take: its undelivered result, or its untold wait for the person — marked
// given (delivered, told), and its words; "" for nothing. subMu held.
func (c *subNode) news(id string) string {
	if c.waiting > 0 {
		return "" // a call waits on it: the call takes it (subAwait)
	}
	if r := c.res; r != nil && c.delivered < r.Turn {
		c.delivered = r.Turn
		if c.quiet >= r.Turn { // the parent stopped it itself: no news to it
			c.idleSince = time.Now()
			return ""
		}
		c.idleSince = time.Now()
		return resultWords(c.view(id))
	}
	if c.state == SubNeeds && c.told < c.turn {
		c.told = c.turn
		return needsWords(c.view(id))
	}
	return ""
}

// idleAt is when the child's last result was delivered while it rests
// (zero while it works, or before).
func (w *subWatch) idleAt() time.Time {
	subMu.Lock()
	defer subMu.Unlock()
	c := nodeOf(w.child)
	if c == nil || c.busy() || c.state == SubEnded {
		return time.Time{}
	}
	return c.idleSince
}

// quiet: the child's coming end is the parent's own doing — no news.
func (w *subWatch) quiet() {
	t := w.curTurn()
	subMu.Lock()
	if c := nodeOf(w.child); c != nil {
		c.quiet = t
	}
	subMu.Unlock()
}

// ended is the child's end: a turn it was on when it went is a result
// ("ended", why), told like any — in one step with the child's end, so a
// waiting call never reads that result on a child that still looks alive;
// then the node drops its secret.
func (w *subWatch) ended() {
	t := max(w.curTurn(), 1) // (a child that never took its task: its task's turn, 1)
	subMu.Lock()
	c := nodeOf(w.child)
	had := c != nil && c.res != nil && c.res.Turn >= t
	subMu.Unlock()
	var res *subResult
	switch {
	case had:
	case w.end != nil && w.end.turn >= t: // its turn ended, then the session, before the status that would have said it
		res = w.result(w.end.turn, w.end.stop, w.end.err, w.end.seq)
	default:
		why := w.detail
		if why == "" {
			why = "its session ended"
		}
		res = w.result(t, "ended", why, 0)
	}
	w.publish(SubEnded, "", res)
	subMu.Lock()
	if c != nil {
		clear(c.scrub)
		c.scrub = nil
	}
	subMu.Unlock()
}

// endChild ends a sub-agent, saying why in it first.
func (m *Manager) endChild(s *Session, why string) {
	s.logEvent(m, agent.New(EvNotice, noticeData{Text: why}))
	s.agent.note(why)
	slog.Info("sub-agent ended", "id", s.ID, "parent", s.parentID(), "why", why)
	s.kill()
}

// subSend puts text — a child's result, its wait for the person — into
// the parent's conversation as a message from xbind (from "subagent"):
// a turn when it rests, the running turn's next step where its agent
// steers, else held for its turn's end. A message the parent can't take
// now (its queue full, a prompt on its way) is tried again every few
// seconds while the parent lives, for up to ten minutes.
func (m *Manager) subSend(parent *Session, childID, text string) {
	p := agent.Prompt{Text: text, From: FromSubagent, Child: childID}
	try := func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), flushTimeout)
		defer cancel()
		_, err := m.AgentQueue(ctx, parent.ID, p, false)
		switch {
		case err == nil:
			return true
		case errors.Is(err, ErrQueueFull), errors.Is(err, agent.ErrBusy), errors.Is(err, ErrQueueTaken):
			return false
		}
		slog.Info("sub-agent: the parent took no message", "parent", parent.ID, "child", childID, "err", err)
		return true // gone, or refused for good: nothing to try again
	}
	if try() {
		return
	}
	go func() {
		deadline := time.Now().Add(10 * time.Minute)
		for time.Now().Before(deadline) {
			select {
			case <-parent.agent.done:
				return
			case <-time.After(subRetry):
			}
			if try() {
				return
			}
		}
		slog.Warn("sub-agent: a result never reached its parent", "parent", parent.ID, "child", childID)
	}()
}

// closed reports a closed channel.
func closed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

// subRetry is how often a message the parent couldn't take is tried again.
var subRetry = 3 * time.Second

// durWords is d in words ("30 minutes").
func durWords(d time.Duration) string {
	if d >= time.Minute && d%time.Minute == 0 {
		if d == time.Minute {
			return "a minute"
		}
		return fmt.Sprintf("%d minutes", int(d/time.Minute))
	}
	return d.String()
}
