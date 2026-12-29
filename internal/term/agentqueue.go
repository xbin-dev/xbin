package term

// MESSAGES WHILE A TURN RUNS (D197): what the Agent tab's Send does while
// the agent is busy. A message for a busy session goes to the running turn
// where the agent takes messages mid-turn (sdk/acp Steer over the
// adapters' _session/steering: claude-agent-acp, codex-acp — taken at the
// agent's next step), else it is HELD here and sent as the next prompt when
// the turn ends; held messages go in together, in order, as one prompt (as
// many as one prompt's attachment limits allow). Once something is held,
// later messages are held behind it rather than steered past it. Which of
// the three a message gets, and when the held ones go, is decided by
// sdk/acp's queue.go — the rules the agent template's engine follows too;
// this file keeps the store and the `queue` events.
//
// The queue is the session's, not a client's: every client sees it (a
// `queue` event in the log carries the held items after each change, and
// the tail page's state carries them now), any driving client takes a
// message back (AgentUnqueue — the tab's Stop takes them all back into the
// composer before it cancels), and it survives a cancel: a message held
// with interrupt (⌘/Ctrl+Enter in the tab) cancels the running turn and
// goes in when that turn has ended. The session's end drops what is still
// held, said in the log (a notice).
//
// Where a restart waits for the turn's end (restartwish.go) every message is
// held, and none goes in here: they go into the session that takes this
// one's place, before anything else.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/util"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// EvQueue is the session's held messages after a change ({items, sent?,
// dropped?, reason?}; docs/protocol.md): logged by xbin, not the agent.
const EvQueue = "queue"

// Queue outcomes (QueueResult.Outcome).
const (
	QueuePrompted = "prompted" // the session was idle: it started a turn, as a prompt does
	QueueSteered  = "steered"  // the running turn took it (a user message.delta with steered:true)
	QueueHeld     = "queued"   // held: it goes in when the turn ends
)

const (
	maxQueued      = 16              // held messages per session
	flushTimeout   = 2 * time.Minute // one flush's prompt (its files' hand-off)
	queueEventText = 200             // a held message's text as the event shows it (runes)
)

// Errors the API maps to statuses.
var (
	ErrQueueFull  = fmt.Errorf("%d messages are already waiting for this turn to end — take one back or wait", maxQueued)
	ErrNoQueued   = errors.New("no such queued message")
	ErrQueueTaken = errors.New("another message for this session is being taken — try again")
)

// Queued is one held message as the queue event, the tail page and the API
// show it: its text (cut to a preview in events; whole when taken back)
// and its attachments' names.
type Queued struct {
	ID    string   `json:"id"`
	Text  string   `json:"text"`
	Files []string `json:"files,omitempty"`
	At    int64    `json:"at"` // unix ms, when it was held
}

// QueueResult is how a message was taken (POST …/queue's answer).
type QueueResult struct {
	Outcome string `json:"outcome"`
	Turn    uint64 `json:"turn,omitempty"` // prompted: the turn it started
	ID      string `json:"id,omitempty"`   // queued: the held message (DELETE …/queue/{id} takes it back)
}

// queueItem is a held message and its prompt — and, for one a person's
// workspace agent sent, whose it is (judged again when it is delivered).
type queueItem struct {
	q  Queued
	p  agent.Prompt
	by queuedBy
}

// AgentSetOption changes one of the agent's session settings (a config
// option it advertised: model, effort, …). Allowed any time; the agent
// applies it to the next turn.
func (m *Manager) AgentSetOption(ctx context.Context, id, optionID, value string) error {
	_, st, err := m.agentOf(id)
	if err != nil {
		return err
	}
	select {
	case <-st.ready:
	case <-st.done:
		return agent.ErrEnded
	case <-ctx.Done():
		return ctx.Err()
	}
	if err := st.llm.option(st.provider, optionID, value); err != nil { // only the connector may serve it (llmhook.go)
		return err
	}
	if optionID == "mode" {
		// asked for, not yet reported: what a held message of the person's agent is judged on too, from now
		// until the agent says (D250 re-review 4b) — a switch in flight when the turn ends lets nothing through
		st.mu.Lock()
		st.pendingMode = value
		st.mu.Unlock()
	}
	err = st.drv.SetOption(ctx, optionID, value)
	if err != nil && optionID == "mode" {
		st.mu.Lock()
		if st.pendingMode == value {
			st.pendingMode = ""
		}
		st.mu.Unlock()
	}
	return err
}

// AgentPendingMode is the mode a client asked session id to switch to that
// its agent hasn't reported yet ("" none).
func (m *Manager) AgentPendingMode(id string) string {
	_, st, err := m.agentOf(id)
	if err != nil {
		return ""
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.pendingMode
}

// Returned is a held message of a person's workspace agent that was not
// delivered: its id, its text (a preview), why, and when (unix ms).
type Returned struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	Reason string `json:"reason"`
	At     int64  `json:"at"`
	agent  string
}

// maxReturned bounds what a session keeps of them.
const maxReturned = 8

// AgentReturned is what session id returned of holder's held messages,
// oldest first (its compact row for that agent: GET /term/sessions?compact).
func (m *Manager) AgentReturned(id, holder string) []Returned {
	_, st, err := m.agentOf(id)
	if err != nil || holder == "" {
		return nil
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []Returned
	for _, r := range st.returned {
		if r.agent == holder {
			out = append(out, r)
		}
	}
	return out
}

// queuedBy is who sent a held message: a person's workspace agent (holder
// agent, "" the person), and whether the person approved that message (a
// message ticket; a follow-up they approved).
type queuedBy struct {
	agent    string
	approved bool
}

type queuedByKey struct{}

// QueuedBy marks a message given to AgentQueue as a person's workspace
// agent's (holder agent) — approved: its person approved this message.
// One held behind a running turn is judged again when it is delivered
// (MessageModeOK; D250 review L4).
func QueuedBy(ctx context.Context, agent string, approved bool) context.Context {
	return context.WithValue(ctx, queuedByKey{}, queuedBy{agent: agent, approved: approved})
}

// MessageModeOK reports whether a session of provider in mode takes a
// message from its person's workspace agent unapproved: only where the
// mode asks its person before every edit and command (acp.Provider.Asks).
// In any other — the default of the sessions such an agent starts (D251) —
// each text is its person's to approve, once, whatever mode they approved
// the session in (D250 let that mode take messages unapproved; with the
// default not asking it would let every one through unseen). The one
// predicate: xbind's send gate (delegatesend.go) and the held queue's
// delivery.
func MessageModeOK(provider, mode string) bool {
	prov, ok := agent.Lookup(provider)
	return ok && prov.Asks(mode)
}

// queueData is EvQueue's payload.
type queueData struct {
	Items   []Queued `json:"items"`
	Sent    []string `json:"sent,omitempty"`    // ids that just went in as a prompt
	Dropped int      `json:"dropped,omitempty"` // held messages the session's end dropped
	// Returned: held messages of the person's workspace agent not delivered —
	// the session no longer takes the agent's messages unapproved (Reason
	// says why; D250 review L4)
	Returned []string `json:"returned,omitempty"`
	Reason   string   `json:"reason,omitempty"`
}

// busyLocked: a turn runs (or waits for an answer, or is being cancelled).
func (st *agentState) busyLocked() bool { return sdkacp.Busy(st.status) }

// busy is busyLocked for a caller that may have read the log: a status is
// in the log, and who follows it woken, a moment before st.status says it
// (logOne), and a prompt sent on an "idle" just read must not be refused
// for the turn that ended with it.
func (st *agentState) busy() bool {
	st.statusMu.Lock()
	defer st.statusMu.Unlock()
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.busyLocked()
}

// ReserveQueue takes the session's one queueing slot before the request's
// body is read (like ReservePrompt: a message's files are tens of MiB
// decoded), so concurrent messages wait their turn instead of buffering.
func (m *Manager) ReserveQueue(id string) (release func(), err error) {
	_, st, err := m.agentOf(id)
	if err != nil {
		return nil, err
	}
	if !st.queueing.CompareAndSwap(false, true) {
		return nil, ErrQueueTaken
	}
	return func() { st.queueing.Store(false) }, nil
}

// queueStateLocked is the session as sdk/acp's queue rules read it (st.mu
// held): its status, the agent's own turn, what is held, a prompt on its
// way. Steering is the caller's to say (the driver's).
func (st *agentState) queueStateLocked() sdkacp.QueueState {
	q := sdkacp.QueueState{Status: st.status, Detached: st.det.Running(), Held: len(st.queue),
		Sending: st.flushing || st.prompting.Load()}
	if st.move.wish != nil || st.move.to != "" { // what comes is held, and stays (restartwish.go)
		q.Held, q.Sending = q.Held+1, true
	}
	return q
}

// AgentQueue takes a message for session id whatever it is doing — the
// decisions are sdk/acp's (QueueState.Message, SteerOutcome; the agent
// template's engine makes the same ones): idle, it starts a turn
// (QueuePrompted); busy, the running turn takes it where the agent steers
// and nothing is held yet (QueueSteered), else it is held for the turn's
// end (QueueHeld) — as it is while the agent runs a turn of its own
// (agentdetached.go). interrupt holds it and cancels the running turn, so
// it goes in once that turn has ended. ErrMoved: the session is being opened
// again as another, and what it held is on its way there (SessionNow).
func (m *Manager) AgentQueue(ctx context.Context, id string, p agent.Prompt, interrupt bool) (res QueueResult, err error) {
	s, st, err := m.agentOf(id)
	if err != nil {
		if m.moveOf(id) != nil {
			err = ErrMoved
		}
		return QueueResult{}, err
	}
	defer func() {
		if errors.Is(err, agent.ErrEnded) && st.closing() {
			err = ErrMoved
		}
	}()
	select {
	case <-st.ready:
	case <-st.done: // (after ready, when its start failed: agentstart.go)
		st.mu.Lock()
		failed := st.startErr != nil
		st.mu.Unlock()
		if !failed {
			return QueueResult{}, agent.ErrEnded
		}
	case <-ctx.Done():
		return QueueResult{}, ctx.Err()
	}
	st.mu.Lock()
	startErr, q := st.startErr, st.queueStateLocked()
	st.move.taking++ // decided and taken in one step, for a restart that waits
	st.mu.Unlock()
	defer func() {
		st.mu.Lock()
		st.move.taking--
		st.mu.Unlock()
		m.kickQueue(s) // the turn may have ended while it was being held, or a restart waited for this
	}()
	if startErr != nil {
		return QueueResult{}, fmt.Errorf("the agent did not start: %w", startErr)
	}
	sr, steers := st.drv.(agent.Steerer)
	q.Steering = steers // (an agent that doesn't steer says so when asked: ErrSteeringUnsupported)
	do := q.Message(interrupt)
	if do == sdkacp.MessagePrompt { // nothing to wait for: a prompt
		turn, err := m.AgentPromptWith(ctx, id, p)
		if err == nil {
			return QueueResult{Outcome: QueuePrompted, Turn: turn}, nil
		}
		if !errors.Is(err, agent.ErrBusy) {
			return QueueResult{}, err
		}
		q.Status = agent.StatusRunning // a turn started meanwhile: take it as for a busy session
		do = q.Message(interrupt)
	}
	if do == sdkacp.MessageSteer {
		out, err := sr.Steer(ctx, p)
		next, detached := sdkacp.SteerOutcome(out, err)
		switch next {
		case sdkacp.MessageDelivered:
			if detached { // the agent started a turn of its own with it: followed as a running one
				s.beginDetached(m)
			}
			s.hub.Touch()
			return QueueResult{Outcome: QueueSteered}, nil
		case sdkacp.MessagePrompt: // the turn ended as we asked
			if st.othersFirst() {
				break // (held behind them)
			}
			turn, perr := m.AgentPromptWith(ctx, id, p)
			if perr == nil {
				return QueueResult{Outcome: QueuePrompted, Turn: turn}, nil
			}
			if !errors.Is(perr, agent.ErrBusy) {
				return QueueResult{}, perr
			}
		case sdkacp.MessageRefused:
			return QueueResult{}, err // refused (its files, the session's end): not held either
		}
	}
	by, _ := ctx.Value(queuedByKey{}).(queuedBy)
	item, err := s.hold(m, p, by)
	if err != nil {
		return QueueResult{}, err
	}
	if interrupt {
		st.mu.Lock()
		running := st.queueStateLocked().Busy()
		st.mu.Unlock()
		if running {
			if err := m.cancelTurn(s); err != nil {
				return QueueResult{Outcome: QueueHeld, ID: item.ID}, nil // held all the same: it goes in when the turn ends
			}
		}
	}
	return QueueResult{Outcome: QueueHeld, ID: item.ID}, nil
}

// othersFirst: messages that came before one that arrives now still wait, or
// are on their way.
func (st *agentState) othersFirst() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	q := st.queueStateLocked()
	return q.Held > 0 || q.Sending
}

// hold appends p to the session's queue and logs the queue.
func (s *Session) hold(m *Manager, p agent.Prompt, by queuedBy) (Queued, error) {
	st := s.agent
	q := Queued{ID: util.RandomToken(6), Text: p.Text, At: time.Now().UnixMilli()}
	for _, a := range p.Attachments {
		q.Files = append(q.Files, a.Name)
	}
	st.mu.Lock()
	if st.move.took { // the next session has the others already
		st.mu.Unlock()
		return Queued{}, ErrMoved
	}
	if len(st.queue) >= maxQueued {
		st.mu.Unlock()
		return Queued{}, ErrQueueFull
	}
	bytes := attachBytes(p)
	for _, it := range st.queue {
		bytes += attachBytes(it.p)
	}
	if bytes > maxQueuedBytes {
		st.mu.Unlock()
		return Queued{}, fmt.Errorf("%w: the waiting messages' files would come to more than %d MiB — take one back or wait", agent.ErrAttachmentTooLarge, maxQueuedBytes>>20)
	}
	st.queue = append(st.queue, queueItem{q: q, p: p, by: by})
	items := st.queuedLocked()
	st.mu.Unlock()
	s.logEvent(m, agent.New(EvQueue, queueData{Items: items}))
	return q, nil
}

// maxQueuedBytes bounds what the held messages' files keep in memory
// together: two prompts' worth.
const maxQueuedBytes = 2 * agent.MaxAttachmentsBytes

func attachBytes(p agent.Prompt) int {
	n := 0
	for _, a := range p.Attachments {
		n += len(a.Data)
	}
	return n
}

// queuedLocked is the held messages as the event shows them (st.mu held).
func (st *agentState) queuedLocked() []Queued {
	out := make([]Queued, 0, len(st.queue))
	for _, it := range st.queue {
		q := it.q
		q.Text = preview(q.Text)
		out = append(out, q)
	}
	return out
}

func preview(s string) string {
	r := []rune(s)
	if len(r) <= queueEventText {
		return s
	}
	return string(r[:queueEventText]) + "…"
}

// AgentQueued is the session's held messages now (the tail page's state).
func (m *Manager) AgentQueued(id string) ([]Queued, error) {
	_, st, err := m.agentOf(id)
	if err != nil {
		return nil, err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.queuedLocked(), nil
}

// AgentUnqueue takes held messages back (qid; "" = all of them) and
// returns them whole, so a client can put their text back where it was
// typed. Their files are not returned. ErrNoQueued when qid is not held
// (already sent, or taken back by another client).
func (m *Manager) AgentUnqueue(id, qid string) ([]Queued, error) {
	s, st, err := m.agentOf(id)
	if err != nil {
		return nil, err
	}
	st.mu.Lock()
	var taken []Queued
	keep := st.queue[:0:0]
	for _, it := range st.queue {
		if qid == "" || it.q.ID == qid {
			taken = append(taken, it.q)
		} else {
			keep = append(keep, it)
		}
	}
	if qid != "" && len(taken) == 0 {
		st.mu.Unlock()
		return nil, ErrNoQueued
	}
	st.queue = keep
	items := st.queuedLocked()
	st.mu.Unlock()
	if len(taken) > 0 {
		s.logEvent(m, agent.New(EvQueue, queueData{Items: items}))
	}
	if taken == nil {
		taken = []Queued{}
	}
	return taken, nil
}

// KickQueue sends what is held when the session is idle — after a prompt
// that was refused (it never started the turn whose end would have sent
// them).
func (m *Manager) KickQueue(id string) {
	if s, _, err := m.agentOf(id); err == nil {
		m.kickQueue(s)
	}
}

// kickQueue starts a flush when something is held and no turn runs — or the
// restart that waited for that, which takes what is held along.
func (m *Manager) kickQueue(s *Session) {
	st := s.agent
	st.mu.Lock()
	due := st.wishDueLocked()
	if due {
		m.beginMoveLocked(s)
	}
	go1 := st.queueStateLocked().Flush()
	st.mu.Unlock()
	switch {
	case due:
		go m.grantWish(s)
	case go1:
		go m.flushQueue(s)
	}
}

// flushQueue sends what is held as one prompt: the messages in order, their
// texts one paragraph each, their files together — as many messages as one
// prompt's limits allow (the rest wait for that turn's end). A prompt the
// session refuses because a turn started meanwhile puts them back; refused
// for good (the session ended, its files refused), they are dropped and
// the log says why.
func (m *Manager) flushQueue(s *Session) {
	st := s.agent
	st.mu.Lock()
	// a session being ended sends nothing: its turn ended because the agent
	// is going, and a prompt now would leave on a dead pipe after the queue
	// said "sent" — the teardown drops them and says so (dropQueue)
	if st.killed.Load() || !st.queueStateLocked().Flush() { // sdk/acp: the turn is over, no turn of the agent's own runs, no prompt is on its way
		st.mu.Unlock()
		return
	}
	// a message of the person's workspace agent is judged again here, when it goes in (D250 review L4): the person
	// may have switched the session from its asking mode to one that acts without asking while it waited (D251:
	// any mode but an asking one) — then it isn't delivered;
	// it goes back to the agent with the reason (the queue event's returned), and the rest go on
	var returned []string
	var gone []queueItem
	// the mode it reports, and one a switch asked for that it hasn't reported yet (D250 re-review 4b)
	if !MessageModeOK(st.provider.ID, st.mode) || st.pendingMode != "" && !MessageModeOK(st.provider.ID, st.pendingMode) {
		kept := st.queue[:0:0]
		for _, it := range st.queue {
			if it.by.agent != "" && !it.by.approved {
				returned = append(returned, it.q.ID)
				gone = append(gone, it)
				continue
			}
			kept = append(kept, it)
		}
		st.queue = kept
	}
	if len(returned) > 0 {
		mode := st.mode
		if !MessageModeOK(st.provider.ID, st.pendingMode) && st.pendingMode != "" {
			mode = st.pendingMode
		}
		why := fmt.Sprintf("this session is now in the mode %q, which acts without asking: a message from its person's workspace agent goes in only with their approval of that message — file it as a message request; it goes once they allow it", mode)
		for _, it := range gone { // what the agent is told by its next read of the session (D250 re-review 4a)
			st.returned = append(st.returned, Returned{ID: it.q.ID, Text: preview(it.q.Text), Reason: why, At: time.Now().UnixMilli(), agent: it.by.agent})
		}
		if len(st.returned) > maxReturned {
			st.returned = append(st.returned[:0:0], st.returned[len(st.returned)-maxReturned:]...)
		}
		items := st.queuedLocked()
		st.mu.Unlock()
		s.logEvent(m, agent.New(EvQueue, queueData{Items: items, Returned: returned, Reason: why}))
		s.logEvent(m, agent.New(EvNotice, noticeData{Text: fmt.Sprintf("%d message%s from the workspace agent not sent: %s", len(returned), map[bool]string{true: "", false: "s"}[len(returned) == 1], why)}))
		st.mu.Lock()
		if st.killed.Load() || len(st.queue) == 0 || !st.queueStateLocked().Flush() {
			st.mu.Unlock()
			return
		}
	}
	st.flushing = true
	n := batchLen(st.queue)
	batch := append([]queueItem(nil), st.queue[:n]...)
	st.queue = append(st.queue[:0:0], st.queue[n:]...)
	st.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), flushTimeout)
	_, err := m.AgentPromptWith(ctx, s.ID, joinPrompts(batch))
	cancel()

	ids := make([]string, len(batch))
	for i, it := range batch {
		ids[i] = it.q.ID
	}
	st.mu.Lock()
	st.flushing = false
	var data queueData
	switch {
	case err == nil:
		data = queueData{Sent: ids}
	case errors.Is(err, agent.ErrBusy): // a prompt went in first: they wait for its turn's end
		st.queue = append(batch, st.queue...)
	default:
		data = queueData{Dropped: len(batch), Reason: err.Error()}
	}
	data.Items = st.queuedLocked()
	st.mu.Unlock()
	if err != nil && errors.Is(err, agent.ErrBusy) {
		return // nothing changed that a client sees
	}
	s.logEvent(m, agent.New(EvQueue, data))
	if err != nil {
		s.logEvent(m, agent.New(EvNotice, noticeData{Text: fmt.Sprintf("%s: %v", notSent(len(batch)), err)}))
		m.kickQueue(s) // (no turn began whose end would send what came after them)
	}
}

// batchLen is how many held messages, from the first, one prompt can carry
// (its attachment limits); always at least one.
func batchLen(q []queueItem) int {
	files, bytes := 0, 0
	for i, it := range q {
		files += len(it.p.Attachments)
		bytes += attachBytes(it.p)
		if i > 0 && (files > agent.MaxAttachments || bytes > agent.MaxAttachmentsBytes) {
			return i
		}
	}
	return len(q)
}

// joinPrompts is held messages as one prompt: their texts in order, a blank
// line between, and their files.
func joinPrompts(batch []queueItem) agent.Prompt {
	if len(batch) == 1 {
		return batch[0].p
	}
	// who sent them, where one sender sent them all (the transcript's echo says so): mixed, it says nothing
	p := agent.Prompt{From: batch[0].p.From}
	for _, it := range batch {
		if it.p.From != p.From {
			p.From = ""
		}
	}
	for _, it := range batch {
		if it.p.Text != "" {
			if p.Text != "" {
				p.Text += "\n\n"
			}
			p.Text += it.p.Text
		}
		p.Attachments = append(p.Attachments, it.p.Attachments...)
	}
	return p
}

// dropQueue: the session ended with messages held — they go, and the log
// says so (the pump, before the session's teardown) — but for one that is
// opened again as another, which gets them (restartmove.go).
func (s *Session) dropQueue(m *Manager, why string) {
	if s.handOver(m) {
		return
	}
	st := s.agent
	st.mu.Lock()
	n := len(st.queue)
	st.queue = nil
	st.mu.Unlock()
	if n == 0 {
		return
	}
	s.logEvent(m, agent.New(EvQueue, queueData{Items: []Queued{}, Dropped: n, Reason: why}))
	s.logEvent(m, agent.New(EvNotice, noticeData{Text: fmt.Sprintf("%s: %s", notSent(n), why)}))
}

func notSent(n int) string {
	if n == 1 {
		return "1 queued message was not sent"
	}
	return fmt.Sprintf("%d queued messages were not sent", n)
}
