// fork_make.go — what a fork starts with: its config and its transcript,
// taken from the run it is forked from in the transaction that makes it
// (makeChild, D410).
//
// The transcript is the source's live rows as they are — seq, meta (the
// reasoning, what served it and on which wire), masks, times — up to and
// including the assistant message that made the fork, every call of which
// is answered: what is settled as it is, the rest in final text
// (forkHere, forkElsewhere). Then the directive. Rows the source had
// compacted are not copied: message_get and recall read them there
// (fork_read.go). The copies aren't indexed for search either: the
// source's index has them.
//
// With it, what the next request is made of: the task ledger (with its
// times, which the prompt prints), the notes, the summary, which files a
// message carried, the size the provider last counted (so a fork compacts
// when its source would, never at its start because nothing was counted
// yet), and what the source learned about sending reasoning back.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
)

// forkStart is a fork about to be made.
type forkStart struct {
	src    *Run // what it is forked from, as the transaction sees it
	cfg    Config
	rows   []forkRow
	asks   []*Ask
	prompt int // the size of the prompt that made it, as its provider counted it
}

// forkRow is one message it starts with; from is the source's row (0: the
// source has none).
type forkRow struct {
	m     *Message
	from  int64
	index bool // written into the search index: not in the source's as it is here
}

// forkFrom reads what a fork under parent starts with. cfg is parent's
// config as its turn has it; call the call that asked for the fork.
//
// A workflow's agents are the workflow's children and forks of the
// conversation that called it, at that call: they share one prefix however
// late each starts.
func (e *Engine) forkFrom(t *DB, parent *Run, cfg Config, call string) (*forkStart, error) {
	src, err := t.getRun(parent.ID)
	if err != nil {
		return nil, err
	}
	if src.Engine == engineWorkflow {
		_ = t.q.QueryRow(`SELECT COALESCE(json_extract(detail, '$.toolCallId'), '') FROM steps
			WHERE run_id=? AND kind='spawn' AND json_valid(detail) AND json_extract(detail, '$.runId')=? ORDER BY id DESC LIMIT 1`,
			src.ParentID, src.ID).Scan(&call)
		if src, err = t.getRun(src.ParentID); err != nil {
			return nil, err
		}
		if cfg, err = t.runConfig(src.ID); err != nil {
			return nil, err
		}
	}
	switch {
	case cfg.Fork != nil:
		return nil, errForkFork
	case src.Engine != "":
		return nil, errors.New("only this agent's own conversation can be forked, not a coding agent's")
	}
	f := &forkStart{src: src, cfg: cfg, prompt: src.LastPromptTokens}
	f.cfg.Fork = &forkOrigin{Run: src.ID, Parent: src.ParentID, Depth: src.Depth, Origin: src.Origin, Key: src.SessionKey, Call: call, Answer: cfg.Answer}
	f.cfg.Answer = nil
	return f, f.read(t, call)
}

// read fills f's rows and asks.
func (f *forkStart) read(t *DB, call string) error {
	live, err := t.messages(f.src.ID, true)
	if err != nil {
		return err
	}
	at, calls := forkPoint(live, call)
	if at < 0 {
		return errors.New("there is nothing to fork: the conversation has no turn yet")
	}
	if len(live) > 0 && live[0].Role != "system" { // compacted away with the turns after it; a run has one
		if sys, err := t.queryMessages(`WHERE run_id=? AND role='system' ORDER BY seq, id LIMIT 1`, f.src.ID); err == nil && len(sys) > 0 {
			f.rows = append(f.rows, forkRow{m: sys[0], from: sys[0].ID})
		}
	}
	for _, m := range live[:at+1] {
		if m.Role == "tool" && isPlaceholder(m.Content) { // (never, before the step that asks)
			m = forkResult(m, forkElsewhere)
		}
		f.rows = append(f.rows, forkRow{m: m, from: m.ID})
	}
	// the step's calls, each answered once, in the order the model wrote them
	results := map[string]*Message{}
	for i := at + 1; i < len(live) && live[i].Role == "tool"; i++ {
		results[live[i].ToolCallID] = live[i]
	}
	last := live[at].Seq
	for _, c := range calls {
		last++
		m := results[c.ID]
		switch {
		case c.ID == f.cfg.Fork.Call:
			m = forkResult(&Message{Name: c.Function.Name, ToolCallID: c.ID, Created: live[at].Created}, forkHere)
		case m == nil || isPlaceholder(m.Content):
			m = forkResult(&Message{Name: c.Function.Name, ToolCallID: c.ID, Created: live[at].Created}, forkElsewhere)
		}
		r := *m
		r.Seq = last
		f.rows = append(f.rows, forkRow{m: &r, from: m.ID, index: true})
	}
	f.cfg.Fork.Seq = last
	asks, err := t.asks(f.src.ID)
	if err != nil {
		return err
	}
	for _, a := range asks {
		if a.Seq <= live[at].Seq {
			f.asks = append(f.asks, a)
		}
	}
	// a workflow's later fork: the conversation may have grown since the
	// call, and the prompt that made the call is the one this fork repeats
	var meta msgMeta
	if json.Unmarshal(live[at].Meta, &meta) == nil && meta.Usage != nil && meta.Usage.PromptTokens > 0 && f.prompt > promptStale {
		f.prompt = min(f.prompt, meta.Usage.PromptTokens)
	}
	if f.prompt > promptStale {
		f.cfg.Fork.Prompt = f.prompt
	}
	return nil
}

// forkPoint is the assistant message a fork is made at — the one that made
// call, else (its row was compacted since) the newest — and its calls; -1
// when there is none.
func forkPoint(live []*Message, call string) (int, []toolCall) {
	newest, newestCalls := -1, []toolCall(nil)
	for i := len(live) - 1; i >= 0; i-- {
		if live[i].Role != "assistant" {
			continue
		}
		var calls []toolCall
		decodeCalls(live[i].ToolCalls, &calls)
		if newest < 0 {
			newest, newestCalls = i, calls
		}
		for _, c := range calls {
			if call != "" && c.ID == call {
				return i, calls
			}
		}
	}
	return newest, newestCalls
}

// forkResult is a tool result that is xbin's own text.
func forkResult(m *Message, text string) *Message {
	return &Message{Seq: m.Seq, Role: "tool", Name: m.Name, ToolCallID: m.ToolCallID, Created: m.Created, Content: text}
}

// write makes child what f read, then its directive for task: the message
// its first request ends with.
func (f *forkStart) write(e *Engine, t *DB, child, parent int64, task string) error {
	files := t.messageFiles(f.src.ID)
	rowOf := map[int64]int64{} // the source's row → the fork's
	for _, r := range f.rows {
		id, err := t.copyMessage(child, r.m)
		if err != nil {
			return err
		}
		if r.index && r.m.Content != "" {
			if _, err := t.q.Exec(`INSERT INTO messages_fts(content, run_id, msg_id) VALUES (?, ?, ?)`, r.m.Content, child, id); err != nil {
				return err
			}
		}
		if r.from == 0 {
			continue
		}
		rowOf[r.from] = id
		for _, p := range files[r.from] {
			if _, err := t.q.Exec(`INSERT OR IGNORE INTO message_files (msg_id, run_id, path) VALUES (?, ?, ?)`, id, child, p); err != nil {
				return err
			}
		}
	}
	for _, a := range f.asks { // msg_id 0: its message was compacted, and isn't here
		if _, err := t.q.Exec(`INSERT INTO asks (run_id, msg_id, seq, source, who, text, at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			child, rowOf[a.MsgID], a.Seq, a.Source, a.Who, a.Text, a.At); err != nil {
			return err
		}
	}
	if _, err := t.q.Exec(`INSERT INTO memory (run_id, key, value) SELECT ?, key, value FROM memory WHERE run_id=?`, child, f.src.ID); err != nil {
		return err
	}
	if _, err := t.q.Exec(`UPDATE runs SET summary=?, last_prompt_tokens=?, compact_note=? WHERE id=?`,
		f.src.Summary, f.prompt, b2i(f.src.CompactNote), child); err != nil {
		return err
	}
	dir := &Message{RunID: child, Role: "user", Content: forkDirective(task)}
	if _, err := t.addMessage(dir); err != nil {
		return err
	}
	if want := f.cfg.Fork.Seq + 1; dir.Seq != want {
		return fmt.Errorf("a fork's directive is message #%d, not #%d", dir.Seq, want)
	}
	ask := *dir
	ask.Content = forkAsk(task)
	if err := t.recordAsk(&ask, "parent", fmt.Sprintf("#%d", parent)); err != nil {
		return err
	}
	src := f.src.ID
	t.AfterCommit(func() { e.replayFork(src, child) })
	return nil
}

// copyMessage writes m into run's transcript as it is — its seq, time,
// meta and flags (addMessage numbers and dates a message itself).
func (d *DB) copyMessage(run int64, m *Message) (int64, error) {
	var id int64
	err := d.q.QueryRow(`INSERT INTO messages (run_id, seq, role, content, name, tool_call_id, tool_calls, tokens, compacted, created, meta, masked)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		run, m.Seq, m.Role, m.Content, m.Name, m.ToolCallID, m.ToolCalls, estimateTokens(m.Content)+estimateTokens(m.ToolCalls),
		b2i(m.Compacted), m.Created, string(m.Meta), b2i(m.Masked)).Scan(&id)
	return id, err
}

// replayFork gives a fork what its source learned about sending reasoning
// back (llm_effort.go): a request that sent what the source no longer does
// would differ from it, and be refused as the source's was.
func (e *Engine) replayFork(src, child int64) {
	e.replayMu.Lock()
	defer e.replayMu.Unlock()
	vias := e.replayRuns[src]
	if len(vias) == 0 || len(e.replayRuns) >= maxRunReplay {
		return
	}
	own := make(map[string]*runReplay, len(vias))
	for via, r := range vias {
		c := *r
		own[via] = &c
	}
	e.replayRuns[child] = own
}
