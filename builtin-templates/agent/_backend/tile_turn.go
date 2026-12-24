// tile_turn.go — a prompt's turn (D342, D409): it is over when the
// conversation rests and nothing works below it.
//
// A sub-agent started in the background works on while the conversation
// answers; when it ends the engine starts the conversation again with its
// answer (a follow-up turn, actor.go). All of that happens inside the one
// prompt: it is held while a sub-agent is live or an answer is undelivered,
// so Stop always reaches them, the tile's builds stay held (D344), and
// nothing works with no prompt open. What an answer is owed to but won't be
// taken — the conversation stopped on an error or at its step cap — doesn't
// hold it: it comes with the person's next message.
//
// Meanwhile whatever waits for the person asks: the conversation's question,
// and the approvals of every run in "Ask before changes", each park on a
// goroutine of its own (tile_perm.go), so one that waits holds up none.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
)

// treeState is how the conversation and what works below it stand, read in
// one statement: read one after the other, a sub-agent could end and its
// answer be taken in between, and everything look at rest while the
// follow-up turn runs.
type treeState struct {
	status string
	queued int // the person's messages the engine hasn't delivered
	live   int // runs below the conversation at work, or about to be
	owed   int // answers of theirs the conversation hasn't got
}

const activeRunsSQL = `('running','awaiting','sleeping','waiting_input','queued','blocked')`

func (d *DB) treeState(root int64) (s treeState, err error) {
	err = d.q.QueryRow(`SELECT r.status,
		(SELECT count(*) FROM inbox WHERE run_id=r.id AND delivered_at=0 AND kind='user'),
		(SELECT count(*) FROM runs c WHERE c.root_id=r.id AND c.id<>r.id AND (c.status IN `+activeRunsSQL+`
			OR EXISTS (SELECT 1 FROM links l WHERE l.child_id=c.id AND l.state='running'))),
		(SELECT count(*) FROM links WHERE parent_id=r.id AND mode='bg' AND delivered=0 AND state<>'running')
		FROM runs r WHERE r.id=?`, root).Scan(&s.status, &s.queued, &s.live, &s.owed)
	return s, err
}

// tileCapped: a tile's conversation rests at its step cap: only the person
// sends it on, never a sub-agent's answer (the pass asks).
func (e *Engine) tileCapped(run *Run) bool {
	if !tileMode() || run.Status != statusIdle {
		return false
	}
	cfg, err := e.db.runConfig(run.ID)
	return err == nil && run.TurnSteps >= cfg.maxTurnSteps()
}

// over: nothing of the prompt is left to happen. declined: the person
// didn't answer the question the conversation waits on; their next message
// does.
func (ss *tileSession) over(run *Run, s treeState, declined bool) bool {
	switch {
	case s.queued > 0 || s.live > 0:
		return false
	case s.status == statusWaiting:
		return declined
	case !resting(s.status):
		return false
	}
	return s.owed == 0 || s.status == statusError || ss.eng.tileCapped(run)
}

// runTurn follows the conversation and what works below it until the
// prompt's turn is over, asking the person for whatever waits on them; the
// ACP stop reason.
func (ss *tileSession) runTurn(ctx context.Context, cancelCh chan struct{}) string {
	tctx, tcancel := context.WithCancel(ctx)
	go func() {
		select {
		case <-cancelCh:
			tcancel()
		case <-tctx.Done():
		}
	}()
	asks := &tileAskers{ss: ss, cancelCh: cancelCh, open: map[string]context.CancelFunc{}, asked: map[string]bool{}}
	defer func() { // no request outlives its prompt
		tcancel()
		asks.wg.Wait()
	}()
	for {
		select {
		case <-ss.kick:
		case <-ctx.Done():
			ss.endTurn()
			return "cancelled"
		}
		s, err := ss.db.treeState(ss.root)
		var run *Run
		if err == nil {
			run, err = ss.db.getRun(ss.root)
		}
		if err != nil {
			ss.endTurn()
			return "end_turn"
		}
		if tileTurnRead != nil {
			tileTurnRead(ss, run, s.queued > 0)
		}
		declined := asks.follow(tctx)
		if s.live > 0 && resting(s.status) && ss.stopping() {
			ss.stopBelow() // made in the step that was being stopped, after the stop had looked
			continue
		}
		if !ss.over(run, s, declined) {
			continue
		}
		// read maybe between the commit that put a run to rest and that
		// commit's hooks: its last words (the turn's error, the cap's note, a
		// sub-agent's end) go out in those — before the prompt's answer, not
		// after
		ss.settled()
		if run.Status == statusError || ss.stopping() || ss.eng.tileCapped(run) {
			ss.sayAnswered(run) // (answered.go)
		}
		ss.mu.Lock()
		if s, err := ss.db.treeState(ss.root); err == nil && !ss.over(run, s, declined) {
			ss.mu.Unlock()
			ss.kickTurn()
			continue // a steer that came as the turn ended: the engine answers it now
		}
		ss.turnOpen = false
		cancelled := ss.cancelled
		ss.mu.Unlock()
		if cancelled {
			return "cancelled"
		}
		if run.Status == statusWaiting {
			return "end_turn"
		}
		return ss.stopReason(run)
	}
}

// settled waits for what the session's runs published as they came to rest,
// and for the commands a sub-agent left to have stopped.
func (ss *tileSession) settled() {
	ss.tr.mu.Lock()
	ids := []int64{ss.root}
	for id := range ss.tr.runs {
		if id != ss.root {
			ids = append(ids, id)
		}
	}
	ss.tr.mu.Unlock()
	for _, id := range ids {
		ss.db.statusSettled(id)
	}
	ss.tidy.Wait()
}

func (ss *tileSession) endTurn() {
	ss.mu.Lock()
	ss.turnOpen = false
	ss.mu.Unlock()
}

// settle waits (at most d) until the conversation and everything below it
// rest — the cancels of a turn left behind applied — before a replay reads
// it.
func (ss *tileSession) settle(ctx context.Context, d time.Duration) {
	deadline := time.NewTimer(d)
	defer deadline.Stop()
	for {
		if s, err := ss.db.treeState(ss.root); err != nil || (resting(s.status) && s.queued == 0 && s.live == 0) {
			return
		}
		select {
		case <-ss.kick:
		case <-deadline.C:
			return
		case <-ctx.Done():
			return
		}
	}
}

// --- what waits for the person ------------------------------------------------------

// tileAskers are a turn's requests to the person, by the park each is for.
type tileAskers struct {
	ss       *tileSession
	cancelCh chan struct{}
	wg       sync.WaitGroup

	mu       sync.Mutex
	open     map[string]context.CancelFunc
	asked    map[string]bool
	declined string // the question the person didn't answer
}

// follow asks for every park that waits and wasn't asked for, and withdraws
// what was asked for a park that is over (a message answered it instead, its
// run was stopped). Whether the conversation waits on a question the person
// declined.
func (a *tileAskers) follow(ctx context.Context) (declined bool) {
	ss := a.ss
	runs, err := ss.db.queryRuns(`WHERE status=? AND (id=? OR root_id=?) ORDER BY id`, statusWaiting, ss.root, ss.root)
	if err != nil {
		return false
	}
	now := map[string]bool{}
	for _, run := range runs {
		p := parsePending(run.Pending)
		key := fmt.Sprintf("%d:%s", run.ID, p.Park)
		var ask func(ctx context.Context)
		switch {
		case p.Kind == "approval" && p.Grant == "":
			ask = func(ctx context.Context) { ss.askPermissions(ctx, run, p) }
		case p.Kind == "approval": // a grant only a conversation's owner allows: none here — refused, never waited on
			ask = func(context.Context) {
				_, _, _ = ss.ag.queue(run.ID, inboxApprove, inboxBody{Approve: false, Park: p.Park}, "")
			}
		case p.Kind == "" && run.ID == ss.root:
			call := ss.askCall()
			key = "q:" + call.ID
			ask = func(ctx context.Context) {
				if !ss.askQuestion(ctx, run, call, a.cancelCh) {
					a.mu.Lock()
					a.declined = key
					a.mu.Unlock()
				}
			}
		default:
			continue
		}
		now[key] = true
		a.ask(ctx, key, ask)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for key, stop := range a.open {
		if !now[key] {
			stop()
		}
	}
	return a.declined != "" && now[a.declined]
}

func (a *tileAskers) ask(ctx context.Context, key string, f func(ctx context.Context)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.asked[key] || ctx.Err() != nil {
		return
	}
	a.asked[key] = true
	actx, cancel := context.WithCancel(ctx)
	a.open[key] = cancel
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		f(actx)
		cancel()
		a.mu.Lock()
		delete(a.open, key)
		a.mu.Unlock()
		a.ss.kickTurn() // a declined question may end the turn
	}()
}

// --- stopping ------------------------------------------------------------------------

// cancel is session/cancel: the turn's queued steers are dropped, the
// requests waiting on the person withdrawn, the engine interrupted — the
// conversation rests, every tool still running answered "interrupted" — and
// everything below it stopped.
func (ss *tileSession) cancel() {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if !ss.turnOpen || ss.cancelled {
		return
	}
	ss.cancelled = true
	close(ss.cancelCh)
	for c := range ss.waiting {
		c.withdraw()
	}
	ss.stopNote = tileStoppedNote
	_, _ = ss.db.q.Exec(`DELETE FROM inbox WHERE run_id=? AND kind='user' AND delivered_at=0`, ss.root)
	if _, _, err := ss.ag.queue(ss.root, inboxInterrupt, inboxBody{}, ""); err != nil {
		log.Printf("xbin agent: cancel: %v", err)
	}
	if words := ss.stopBelow(); words != "" {
		ss.stopNote = strings.TrimSuffix(tileStoppedNote, "]") + words + "]"
	}
	_ = ss.db.putSetting(setTileStopped, ss.stopNote)
	ss.eng.Signal(ss.root, errInterrupt)
	ss.kickTurn()
}

// stopping: the person stopped the turn that runs — not the process's end,
// which leaves everything as it stands (a reopened session settles it).
func (ss *tileSession) stopping() bool {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	return ss.cancelled && !ss.closed
}

// stoppedBelow is what the sub-agents' cards say, and their transcripts.
const stoppedBelow = "stopped: the person stopped the turn"

// stopBelow stops every run below the conversation, for good: a message
// that waits for one is dropped, one about to start doesn't, and no answer
// starts the conversation again — what had been answered and not read is
// said instead. The words for the model of what was stopped ("" nothing).
func (ss *tileSession) stopBelow() string { return ss.stopBelowFor(stoppedBelow) }

func (ss *tileSession) stopBelowFor(why string) string {
	var stopped, unread []string
	var answers []*Link
	name := func(l *Link) string {
		what := orStr(l.Label, "no label")
		if r, err := ss.db.getRun(l.ChildID); err == nil && r.Engine == engineWorkflow {
			what += fmt.Sprintf(", a workflow: started again with resume %d it reuses what its agents had answered", l.ChildID)
		}
		return fmt.Sprintf("#%d (%s)", l.ChildID, what)
	}
	var signal []int64
	for _, l := range ss.db.queryLinks(`WHERE parent_id=? AND delivered=0 ORDER BY id`, ss.root) {
		if l.State == linkRunning {
			stopped = append(stopped, name(l))
		} else if l.Mode == "bg" {
			unread = append(unread, name(l))
			answers = append(answers, l)
		}
	}
	err := ss.db.Tx(func(t *DB) error {
		ids, err := t.descendants(ss.root)
		if err != nil {
			return err
		}
		if _, err := t.q.Exec(`UPDATE links SET delivered=1 WHERE parent_id=? AND delivered=0 AND mode='bg'`, ss.root); err != nil {
			return err
		}
		for _, id := range ids {
			r, err := t.getRun(id)
			if err != nil {
				return err
			}
			l := t.latestLink(id)
			working := l != nil && l.State == linkRunning
			if !active(r.Status) && !working {
				continue
			}
			if _, err := t.q.Exec(`DELETE FROM inbox WHERE run_id=? AND kind='user' AND delivered_at=0`, id); err != nil {
				return err
			}
			var asked int
			_ = t.q.QueryRow(`SELECT count(*) FROM inbox WHERE run_id=? AND kind=? AND delivered_at=0`, id, inboxCancel).Scan(&asked)
			if asked == 0 {
				if _, _, err := t.enqueue(id, inboxCancel, inboxBody{Reason: why}, ""); err != nil {
					return err
				}
			}
			if !active(r.Status) { // a message had set it to work again, and it hadn't begun
				ss.eng.settleOwnLink(t, r, linkCanceled, outcomeInterrupted, why)
			}
			signal = append(signal, id)
		}
		return nil
	})
	if err != nil {
		log.Printf("xbin agent: stopping the sub-agents: %v", err)
		return ""
	}
	for _, id := range signal {
		ss.eng.Signal(id, errCancel)
	}
	words := ""
	if len(stopped) > 0 {
		words += " Your sub-agents were stopped too: " + strings.Join(stopped, ", ") + ". What each had read and found is kept: if this message asks to go on, subagent_message sets one on from there."
	}
	if len(unread) > 0 {
		words += " Finished before that, their answers not read yet: " + strings.Join(unread, ", ") + "."
		for _, l := range answers {
			words += "\n\n" + formatLinkResult(ss.db, l, inlineBudget(len(answers)))
		}
		words += "\n"
	}
	return words
}

// tileStoppedNote is what the model reads before the person's next message
// once they stopped a turn: the stopped work isn't theirs to carry on with
// (a real model, told nothing, finished the cancelled task in the next turn —
// it waited two minutes on a job the cancelled turn had started), and jobs
// started in the background outlive the turn.
const tileStoppedNote = "[xbin: the person stopped your previous turn before it finished. Don't carry on with what it was doing unless this message asks for it again. Commands you started in the background are still running: jobs lists them, bash_kill stops one.]"

// tileEndedNote is the same for a turn whose process ended while sub-agents
// worked, which the conversation's own transcript can't say.
const tileEndedNote = "[xbin: this agent's process ended before your previous turn was over.%s]"

// setTileStopped keeps the note until the next prompt carries it.
const setTileStopped = "tile_stopped"

// stopped is the note the next prompt carries ("" none), taken (ss.mu held).
func (ss *tileSession) takeStopNote() string {
	n := ss.stopNote
	if n != "" {
		ss.stopNote = ""
		_ = ss.db.putSetting(setTileStopped, "")
	}
	return n
}

// tileStoppedLine is a user message's stopped note ("" none).
func tileStoppedLine(m *Message) string {
	if m == nil || m.Role != "user" || len(m.Meta) == 0 || !strings.Contains(string(m.Meta), `"stopped"`) {
		return ""
	}
	var meta msgMeta
	if json.Unmarshal(m.Meta, &meta) != nil {
		return ""
	}
	return meta.Stopped
}

// stopReason is the ACP stop reason of a turn that ended on its own: the
// last one's, when a sub-agent's answer started more.
func (ss *tileSession) stopReason(run *Run) string {
	if run.Status == statusIdle {
		if cfg, err := ss.db.runConfig(run.ID); err == nil && run.TurnSteps >= cfg.maxTurnSteps() {
			return "max_turn_requests"
		}
	}
	if run.Status == statusError {
		return "end_turn" // said in words (tile_updates.go): the session goes on
	}
	var meta string
	_ = ss.db.q.QueryRow(`SELECT meta FROM messages WHERE run_id=? AND role='assistant' ORDER BY seq DESC, id DESC LIMIT 1`, run.ID).Scan(&meta)
	var m msgMeta
	if json.Unmarshal([]byte(meta), &m) == nil {
		switch m.Finish {
		case "content_filter":
			return "refusal"
		case "length":
			return "max_tokens"
		}
	}
	return "end_turn"
}
