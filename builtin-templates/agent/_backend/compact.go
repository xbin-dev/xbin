// compact.go — keeping a long run inside the model's window (D133).
//
// When the last call's prompt passed the budget, compaction runs in two
// stages:
//
//  1. Observation masking: tool results older than the newest keepObsSteps
//     steps are shown to the model as short stubs (messages.masked). The rows
//     and the search index keep every byte; message_get restores one. User
//     turns and the model's own calls stay verbatim.
//  2. Only if that was not enough: an LLM summary of the oldest turns, which
//     then leave the window (compacted=1). The summarizer is shown the pinned
//     task (to judge what matters, never to restate it) and the tool calls.
//     Summaries are kept as a history (summaries, searchable by recall);
//     runs.summary is the latest, for readers that know only it.
//
// The requests themselves are never summarised: they are in the task ledger
// (asks.go), pinned in every prompt. Masking alone matching or beating LLM
// summaries is the finding this follows (decision D133). A conversation
// left idle long enough is compacted before it goes on, whatever its size
// against the budget (idle_compact.go, D317). A compaction rewrites no
// message, so its person can take it back (undo_compact.go).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
)

const (
	// legacyTokenBudget is the default every config stored before D133: it
	// reads as unset, so those runs get the window-derived budget too.
	legacyTokenBudget = 12000
	budgetFloor       = 32000 // the budget when the window isn't listed (raised to fit the agent's own prompt), and its floor
	budgetShare       = 60    // % of the model's context window
	// assumedRoom is what an assumed budget — the model's window isn't
	// listed — leaves the conversation beyond the agent's own prompt (its
	// instructions and tools): the budget is at least that much over it
	// (D332). A workspace agent's own prompt is ~31 000 tokens: under the
	// bare 32 000 every turn folded the one before.
	assumedRoom = 24000

	keepObsSteps     = 5    // the tool results of the newest steps are never masked
	maskMinBytes     = 1200 // a smaller result costs about what its stub does
	maskEnough       = 75   // % of the budget stage 1 must reach to skip stage 2
	keepAfterSummary = 50   // % of the budget the live window is cut back to
	keepTailMsgs     = 6    // a summary keeps at least these newest messages
	summaryAllowance = 1500 // tokens set aside for the new summary
	foldMaxChars     = 120000
)

// budgetFacts is what a conversation's compaction is judged by (D332): the
// budget in prompt tokens, where it comes from in a sentence, and the
// model's window as the agent has it.
type budgetFacts struct {
	Budget int        // 0: none — the window isn't known yet, so nothing is compacted for size
	From   string     // where the budget comes from, a sentence (the step's budgetFrom)
	Window windowFact // the model's window (From "" where nothing was read: no provider here)
	// Assumed: the window isn't listed, so the budget is an assumption —
	// budgetFloor, raised to the agent's own prompt and assumedRoom.
	Assumed bool
	// Child: a sub-agent's, by its own rules (child_context.go). Low is the
	// budget it is cut back to where that is less than the one that triggers
	// (a fork's, which starts large); 0: the same.
	Child bool
	Low   int
}

// tokenBudget is the compaction trigger in prompt tokens, and where it came
// from, for a prompt whose fixed part — the system prompt and the tools,
// what cutting messages can't shrink — is unknown (budget).
func (e *Engine) tokenBudget(ctx context.Context, cfg Config) (int, string) {
	b := e.budget(ctx, cfg, 0)
	return b.Budget, b.From
}

// budget is the compaction trigger in prompt tokens, where it came from and
// the model's window, for a prompt whose fixed part is overhead tokens. An
// explicit config value wins; otherwise 60% of the model's context window as
// its provider lists it or an admin set it in the LLM connector, at least
// 32000 (never more than 80% of the window) — a workspace agent's own rule
// over that (ws_budget.go). A window that is known is a fact: the budget is
// never raised past it. A window its provider doesn't list gives an assumed
// budget: 32000, or the fixed prompt and assumedRoom of conversation where
// that is more (D332) — the bare 32000 was less than a workspace agent's own
// prompt and folded a turn at every turn. No budget (0) while the window
// isn't known yet — the list it would be on couldn't be read, now and when
// asked again at once (modelWindow): taking "not learned yet" for "not said"
// compacted a 1 M-token model's conversation at 32 000 tokens (D329, round
// three).
func (e *Engine) budget(ctx context.Context, cfg Config, overhead int) budgetFacts {
	gateway := e.ag.listsModels() // a tile's coding agent reads its connector's list (tile_llm.go)
	var model string
	var win windowFact
	if gateway {
		model = modelFor(ctx, cfg, "general")
		if win = modelWindow(ctx, model); !win.known() && !seenOnly(ctx) {
			fetchCatalog(ctx) // asked again now, past the cache
			win = modelWindow(ctx, model)
		}
	}
	if cfg.TokenBudget > 0 && cfg.TokenBudget != legacyTokenBudget {
		return budgetFacts{Budget: cfg.TokenBudget, From: fmt.Sprintf("the agent's configured token budget (%d)", cfg.TokenBudget), Window: win}
	}
	set := wsBudgetSetting() // a workspace agent: its workspace's setting, under the window (ws_budget.go, D246)
	switch {
	case !gateway:
		win = windowFact{From: windowAssumed}
	case !win.known() && tileMode(): // never "no compaction" for a tile's coding agent (tile_llm.go)
		return tileUnknownBudget(model, overhead, win)
	case !win.known():
		if set > 0 {
			return budgetFacts{From: wsBudgetFrom(set, win, model), Window: win}
		}
		return budgetFacts{From: windowNotKnown(model), Window: win}
	case win.Tokens > 0 && set > 0:
		return budgetFacts{Budget: wsEffectiveBudget(set, win.Tokens), From: wsBudgetFrom(set, win, model), Window: win}
	case win.Tokens > 0:
		return budgetFacts{Budget: budgetForWindow(win.Tokens), From: fmt.Sprintf("%d%% of %s's %d-token window%s", budgetShare, bareModel(model), win.Tokens, windowWho(win)), Window: win}
	}
	b := budgetFacts{Budget: assumedBudget(overhead), Window: win, Assumed: true}
	b.From = assumedFrom(model, b.Budget, overhead)
	if set > 0 && set < b.Budget { // the workspace's setting is an admin's: never raised past either
		b.Budget, b.From = set, fmt.Sprintf("the workspace's setting (%d), under %s", set, b.From)
	}
	return b
}

// assumedBudget is the budget for a model whose window isn't listed, for a
// prompt whose fixed part is overhead tokens: budgetFloor, or that part and
// assumedRoom where that is more.
func assumedBudget(overhead int) int { return max(budgetFloor, overhead+assumedRoom) }

// assumedFrom says where an assumed budget comes from.
func assumedFrom(model string, budget, overhead int) string {
	what, hint := "no model provider is read here", ""
	if model != "" {
		what, hint = fmt.Sprintf("%s's provider doesn't list its window", bareModel(model)), " (an admin can set the window in the LLM connector)"
	}
	if budget > budgetFloor {
		return fmt.Sprintf("an assumed %d — %s, so it keeps the agent's own instructions and tools (%d tokens) and %d of conversation%s",
			budget, what, overhead, assumedRoom, hint)
	}
	return fmt.Sprintf("an assumed %d — %s%s", budget, what, hint)
}

// windowWho is what a budget's words add for a window an admin set.
func windowWho(w windowFact) string {
	if w.From == windowAdmin {
		return ", as an admin set it"
	}
	return ""
}

// windowNotKnown is a budget's words while model's window isn't known yet.
func windowNotKnown(model string) string {
	return fmt.Sprintf("none yet: %s's window isn't known — its provider's model list couldn't be read just now — so nothing is compacted for size until it is", bareModel(model))
}

func budgetForWindow(w int) int {
	b := w * budgetShare / 100
	if b < budgetFloor {
		b = min(budgetFloor, w*80/100)
	}
	return b
}

// maybeCompact compacts the run when its context passed the budget (or when
// asked: force runs both stages). A forced compaction consumes the
// compaction requests queued for the run.
func (e *Engine) maybeCompact(ctx context.Context, ts *turnState, force bool) {
	defer func() {
		if force {
			e.consumeCompact(ts.run.ID)
		}
	}()
	e.compactRun(ctx, ts, compactHow{force: force})
}

// compactHow is what a compaction is for: the budget (the zero value), a
// person's request (force: both stages, keeping only the newest messages),
// or a spell of idleness (idleMs, idle_compact.go: both stages, keeping the
// newest idleKeepTokens, and only when at least idleFoldFloor tokens would
// be folded; the step says why).
type compactHow struct {
	force  bool
	idleMs int64
}

// compactDone is what an idle compaction came to: skip says why it didn't
// summarise ("" it did), folded what it would fold (or folded), err the
// summarizer's failure.
type compactDone struct {
	skip   string
	folded int
	err    error
}

func (e *Engine) compactRun(ctx context.Context, ts *turnState, how compactHow) compactDone {
	force, idle := how.force, how.idleMs > 0
	run, err := e.db.getRun(ts.run.ID)
	if err != nil {
		return compactDone{skip: idleSkipFailed, err: err}
	}
	cfg := ts.cfg
	live, err := e.db.messages(run.ID, true)
	if err != nil {
		return compactDone{skip: idleSkipFailed, err: err}
	}
	jobs := e.db.jobsByCall(run.ID, live)
	carry := e.carryFor(ctx, run, cfg)
	total, overhead, facts := e.contextNow(ctx, run, cfg, live, jobs, carry)
	budget := facts.Budget
	if !force && !idle && (budget <= 0 || total <= budget) { // 0: the window isn't known yet (budget)
		return compactDone{}
	}

	low := budget // what it is cut back to is a share of this
	if facts.Low > 0 {
		low = facts.Low
	}

	// Stage 1: mask old tool outputs.
	var mask []*Message
	saved := 0
	if facts.Child {
		mask, saved = childStubs(live, jobs, total, overhead+(low-overhead)/2, low)
	} else {
		mask = maskCandidates(live, keepObsSteps)
		for _, m := range mask {
			saved += m.Tokens - estimateTokens(maskStub(m, jobs[m.ToolCallID]))
		}
	}
	for _, m := range mask {
		m.Masked = true
	}
	// why and with what (D332): what the page says on the line — the budget, the window and where it is from, the
	// agent's own part of the prompt; an older step has none of reason, window, windowFrom, overheadTokens, tight
	detail := map[string]any{"budget": budget, "budgetFrom": facts.From, "promptTokens": total, "reason": compactBudget,
		"window": facts.Window.Tokens, "windowFrom": facts.Window.From, "overheadTokens": overhead}
	if facts.Window.From == "" {
		delete(detail, "windowFrom")
	}
	if len(mask) > 0 {
		detail["masked"], detail["savedTokens"] = len(mask), saved
		ids := make([]int64, len(mask))
		for i, m := range mask {
			ids[i] = m.ID
		}
		detail["maskedIds"] = ids // which (D354): the trace's compaction names them
	}
	if n := len(live); n > 0 {
		detail["seq"] = live[n-1].Seq // the newest message it saw: nothing was added since while it is still the newest (idle_compact.go)
	}
	switch {
	case idle:
		detail["reason"], detail["idleMs"] = idleReason, how.idleMs
	case force:
		detail["reason"] = compactAsked
	}
	// what the next prompt comes to without this, as the provider counts it
	// (compact_measure.go), and what its messages cost
	hidden := map[int64]bool{}
	for _, m := range mask {
		hidden[m.ID] = true
	}
	meter, _ := e.db.measured(run.ID, carry)
	whole := func(m *Message) *Message { // as it was sent until now
		if hidden[m.ID] {
			c := *m
			c.Masked = false
			return &c
		}
		return m
	}
	size := float64(total)
	if meter.known {
		was := make([]*Message, len(live))
		for i, m := range live {
			was[i] = whole(m)
		}
		size = float64(meter.size(was, jobs, carry))
	}
	// left is that size once live[:cut] is folded into summary and the rest masked
	left := func(cut int, summary string) int {
		n := size
		for i, m := range live {
			switch w := whole(m); {
			case m.Role == "system": // the instructions' row: they are built anew for every call (assembleContext)
			case i < cut && w.Masked && w.Role == "tool":
				n -= float64(sentTokens(w, jobs))
			case i < cut:
				n -= meter.cost(w, carry)
			case hidden[m.ID]:
				n -= meter.cost(w, carry) - float64(sentTokens(m, jobs))
			}
		}
		if cut > 0 {
			n += float64(estimateTokens(summary) - estimateTokens(run.Summary))
		}
		return max(int(math.Round(n)), 1)
	}
	// write commits what this compaction did (after: what the prompt comes
	// to now); the turn goes on with the run as it now is (its summary, the
	// pending note).
	write := func(after int, extra func(t *DB) error) {
		detail["afterTokens"] = after
		defer func() {
			if r, err := e.db.getRun(run.ID); err == nil {
				ts.run = r
			}
		}()
		_ = e.fenced(func(t *DB) error {
			if err := t.markMasked(mask); err != nil {
				return err
			}
			if extra != nil {
				if err := extra(t); err != nil {
					return err
				}
			}
			_, _ = t.q.Exec(`UPDATE runs SET compact_note=1 WHERE id=?`, run.ID)
			t.setPromptTokens(run.ID, promptStale) // stale: the next call reports the new size; until then the estimate holds
			e.emitStep(t, rootOf(run), t.journal(run.ID, "compaction", detail))
			e.emitRun(t, run.ID)
			e.emitUndo(t, run.ID)
			return nil
		})
	}
	if !force && !idle && total-saved <= low*maskEnough/100 {
		if len(mask) > 0 {
			write(left(0, ""), nil)
		}
		return compactDone{}
	}

	// Stage 2: summarise the oldest turns. An idle compaction keeps the
	// newest idleKeepTokens and goes on only when what it folds is worth a
	// call; until it has a summary it writes nothing, masks included.
	keep := low*keepAfterSummary/100 - overhead - summaryAllowance
	if facts.Child || facts.Assumed && budget > budgetFloor { // raised to fit the agent's own prompt: half the conversation's room
		keep = (low-overhead)*keepAfterSummary/100 - summaryAllowance
	}
	if !force && !idle && keep <= 0 {
		// the budget leaves no room beyond the agent's own prompt: every compaction folds all but the newest few
		// messages, and the next comes within a turn or two — said, so the page can say why (D332)
		detail["tight"] = true
	}
	if idle {
		keep = idleKeepTokens
	}
	cut := foldCut(live, jobs, force, keep, carry)
	folded := 0
	for _, m := range live[:max(cut, 0)] {
		if m.Role != "system" { // (sent all the same)
			folded += sentTokens(m, jobs) + replayTokens(m, carry)
		}
	}
	if idle && folded < idleFoldFloor {
		return compactDone{skip: idleSkipSmall, folded: folded}
	}
	if cut <= 0 {
		if len(mask) > 0 {
			write(left(0, ""), nil)
		}
		return compactDone{}
	}
	prefix := live[:cut]
	asks, _ := e.db.asks(run.ID)
	status := e.foldStatus(run, live, cut, asks)
	var sumKey string // the summarizer call's trace (D354)
	text := foldText(prefix, asks, jobs, nil)
	if facts.Child {
		if thoughts := foldThoughts(prefix, modelFor(ctx, cfg, "memory"), len(text)); thoughts != nil {
			text = foldText(prefix, asks, jobs, thoughts)
		}
	}
	summary, serr := e.summarizeErr(withTraceKeyOut(ctx, &sumKey), run, cfg, taskBlock(asks), run.Summary, text, status)
	if summary != "" && len(status) > 0 {
		summary += "\n\n" + foldStatusHead + "\n" + strings.Join(status, "\n")
	}
	if summary == "" {
		if idle {
			return compactDone{skip: idleSkipFailed, folded: folded, err: serr}
		}
		if len(mask) > 0 {
			write(left(0, ""), nil)
		}
		return compactDone{}
	}
	ids := make([]int64, len(prefix))
	for i, m := range prefix {
		ids[i] = m.ID
	}
	detail["messages"], detail["summaryTokens"] = len(prefix), estimateTokens(summary)
	detail["foldedIds"] = ids // which (D354)
	if sumKey != "" {
		detail["summaryTrace"] = sumKey
	}
	write(left(len(prefix), summary), func(t *DB) error {
		prior, note := t.summaryNow(run.ID)
		if err := t.markCompacted(ids); err != nil {
			return err
		}
		if err := t.setSummary(run.ID, summary); err != nil {
			return err
		}
		id, err := t.addSummaryOver(run.ID, summary, prefix[len(prefix)-1].Seq, len(prefix), prior, note)
		detail["summaryId"] = id
		return err
	})
	return compactDone{folded: folded}
}

// maskCandidates are the tool results stage 1 hides: older than the newest
// keep steps (an assistant message that called tools), big enough to be worth
// a stub, settled, and not hidden already.
func maskCandidates(live []*Message, keep int) []*Message {
	steps, bound := 0, -1
	for i := len(live) - 1; i >= 0; i-- {
		if live[i].Role == "assistant" && live[i].ToolCalls != "" {
			if steps++; steps == keep {
				bound = i
				break
			}
		}
	}
	if bound < 0 {
		return nil
	}
	var out []*Message
	for _, m := range live[:bound] {
		if m.Role == "tool" && !m.Masked && len(m.Content) >= maskMinBytes && !isPlaceholder(m.Content) {
			out = append(out, m)
		}
	}
	return out
}

// foldCut is where stage 2 cuts: the newest messages that fit in keep tokens
// stay (at least keepTailMsgs; a forced compaction keeps just those), and a
// tool result never leaves without its call.
func foldCut(live []*Message, jobs map[string]int, force bool, keep int, carry replayCarry) int {
	n := len(live)
	cut := n - keepTailMsgs
	if !force {
		i, acc := n, 0
		for i > 0 && acc+sentTokens(live[i-1], jobs)+replayTokens(live[i-1], carry) <= keep {
			acc += sentTokens(live[i-1], jobs) + replayTokens(live[i-1], carry)
			i--
		}
		cut = min(i, cut)
	}
	if cut < 1 {
		cut = n / 2
	}
	if cut < 1 {
		return 0
	}
	for cut < n && live[cut].Role == "tool" {
		cut++
	}
	if cut >= n {
		return 0
	}
	return cut
}

// Why a compaction ran (its step's detail.reason; D332): the budget, a
// person's request (/compact, the Compact button), or a rest (idleReason).
const (
	compactBudget = "budget"
	compactAsked  = "asked"
)

// contextNow is a run's context as compaction weighs it: the prompt's size
// (promptSize), its fixed part — the system prompt and the tools, what
// cutting messages can't shrink — and the budget for it.
func (e *Engine) contextNow(ctx context.Context, run *Run, cfg Config, live []*Message, jobs map[string]int, carry replayCarry) (total, overhead int, b budgetFacts) {
	total, sent := promptSize(cfg, run, live, jobs, carry)
	since := 0
	if ownLimit(run) && run.LastPromptTokens > promptStale {
		since = sinceLast(live, carry)
	}
	overhead = max(total+since-sent, 0)
	if b = e.childBudget(run, cfg, live, overhead, e.budget(ctx, cfg, overhead)); b.Child {
		total += since // (child_context.go)
	}
	return total, overhead, b
}

// promptSize is the run's prompt as compaction weighs it: the provider's
// count of the latest call's, else (none yet, or out of date after a
// compaction) the estimate — the system prompt, the summary and every live
// message with the reasoning it goes back with; sent is the messages' part.
func promptSize(cfg Config, run *Run, live []*Message, jobs map[string]int, carry replayCarry) (total, sent int) {
	for _, m := range live {
		sent += sentTokens(m, jobs) + replayTokens(m, carry)
	}
	total = estimateTokens(cfg.System) + estimateTokens(run.Summary) + sent
	if run.LastPromptTokens > promptStale {
		total = run.LastPromptTokens // provider-reported truth beats the estimate
	}
	return total, sent
}

// promptStale, as a run's last prompt size, marks it out of date (a
// compaction just shrank the context): the estimate is used until the next
// call reports the size.
const promptStale = 1

// sentTokens is what a message costs in the prompt: its stub when masked.
func sentTokens(m *Message, jobs map[string]int) int {
	if m.Masked && m.Role == "tool" {
		return estimateTokens(maskStub(m, jobs[m.ToolCallID]))
	}
	return m.Tokens
}

// replayCarry reports whether a stored answer's reasoning goes back on the
// next call (D249): nil, none does.
type replayCarry func(meta *msgMeta) bool

// carryFor is what the run's next call sends back: the reasoning of its
// model's own answers — unless the model's record says never — less the
// plain field the run remembers that model's provider refusing.
func (e *Engine) carryFor(ctx context.Context, run *Run, cfg Config) replayCarry {
	model := modelFor(ctx, cfg, "general")
	if rec := e.effortOf(ctx, model); rec != nil && rec.Replay == "never" {
		return nil
	}
	_, id := splitModelRef(model)
	req := LLMRequest{Run: run.ID}
	e.replayOf(&req)
	memo := req.ReplayMemo
	return func(meta *msgMeta) bool {
		if meta.Model != id {
			return false
		}
		if len(meta.ReasoningRaw) > 0 {
			return true
		}
		off := memo[meta.Via].Off
		return off != "*" && off != meta.ReplayField
	}
}

// replayTokens is what an assistant message's stored reasoning adds to the
// prompt of the next call (carry): opaque blocks (reasoning_details,
// encrypted items) as stored, else the plain text a chat answer gave — by
// the same estimator as its text.
func replayTokens(m *Message, carry replayCarry) int {
	if carry == nil || m.Role != "assistant" || len(m.Meta) == 0 {
		return 0
	}
	var meta msgMeta
	if json.Unmarshal(m.Meta, &meta) != nil || !carry(&meta) {
		return 0
	}
	switch {
	case len(meta.ReasoningRaw) > 0:
		return estimateTokens(string(meta.ReasoningRaw))
	case meta.ReplayField != "":
		return estimateTokens(meta.Reasoning)
	}
	return 0
}

// maskStub is how a masked tool result reads to the model: what it was, how
// to get it back, and its first and last words.
func maskStub(m *Message, job int) string {
	var b strings.Builder
	// (a real model took the stub's "begins/ends" for a summary of the output and advised on it: the
	// feedback run, 2026-11-17 — so it says what it is, and what to do before relying on it)
	fmt.Fprintf(&b, "[%s output, %s — hidden to save context: what follows is only its first and last words, not a summary. message_get {\"seq\": %d} shows it whole — read it again before you rely on it",
		orStr(m.Name, "tool"), humanBytes(len(m.Content)), m.Seq)
	if job > 0 {
		fmt.Fprintf(&b, ", or bash_output {\"job\": %d, \"offset\": 0} rereads the job while the sandbox keeps it", job)
	}
	b.WriteString("]")
	c := strings.TrimSpace(m.Content)
	if c == "" {
		return b.String()
	}
	head, tail := 200, 160
	if len(c) > childErrBytes && resultFailed(m.Content) {
		tail = 1200 // what went wrong stands at the end
	}
	if len(c) <= head+tail {
		fmt.Fprintf(&b, "\n%s", flatClip(c, head+tail))
		return b.String()
	}
	fmt.Fprintf(&b, "\nbegins: %s\nends: …%s", flatClip(c[:head], head),
		flatClip(strings.ToValidUTF8(c[len(c)-tail:], ""), tail))
	return b.String()
}

// jobsByCall maps a tool call to the sandbox job its result is about: the job
// a bash call started, or the one a bash_output/bash_kill call named.
func (d *DB) jobsByCall(runID int64, live []*Message) map[string]int {
	out := d.jobsOfCalls(runID)
	d.forkJobs(runID, live, out) // a fork's: its source's jobs, for the calls it holds (fork_read.go)
	for _, m := range live {
		if m.Role != "assistant" || m.ToolCalls == "" {
			continue
		}
		var calls []toolCall
		if json.Unmarshal([]byte(m.ToolCalls), &calls) != nil {
			continue
		}
		for _, c := range calls {
			if c.Function.Name == "bash_output" || c.Function.Name == "bash_kill" {
				if n := toInt(decodeArgs(c.Function.Arguments)["job"]); n > 0 {
					out[c.ID] = n
				}
			}
		}
	}
	return out
}

// jobsOfCalls are the sandbox jobs run started, by the call that did.
func (d *DB) jobsOfCalls(runID int64) map[string]int {
	out := map[string]int{}
	rows, err := d.q.Query(`SELECT tool_call_id, job FROM sandbox_jobs WHERE run_id=? AND tool_call_id<>''`, runID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var tc string
		var job int
		if rows.Scan(&tc, &job) == nil {
			out[tc] = job
		}
	}
	return out
}

func (d *DB) markMasked(ms []*Message) error {
	for _, m := range ms {
		if _, err := d.q.Exec(`UPDATE messages SET masked=1 WHERE id=?`, m.ID); err != nil {
			return err
		}
	}
	return nil
}

// addSummary appends a summary to the run's history and its search index.
func (d *DB) addSummary(runID int64, text string, uptoSeq, n int) error {
	_, err := d.addSummaryRow(runID, text, uptoSeq, n, nil, false)
	return err
}

// addSummaryOver is addSummary with what an undo puts back: the run's
// summary before it, and whether the one-time note waited then.
func (d *DB) addSummaryOver(runID int64, text string, uptoSeq, n int, prior string, note bool) (int64, error) {
	return d.addSummaryRow(runID, text, uptoSeq, n, prior, note)
}

func (d *DB) addSummaryRow(runID int64, text string, uptoSeq, n int, prior any, note bool) (id int64, err error) {
	if err = d.q.QueryRow(`INSERT INTO summaries (run_id, text, upto_seq, messages, at, prior, prior_note) VALUES (?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		runID, text, uptoSeq, n, now(), prior, b2i(note)).Scan(&id); err != nil {
		return 0, err
	}
	_, err = d.q.Exec(`INSERT INTO summaries_fts(text, run_id, sum_id) VALUES (?, ?, ?)`, text, runID, id)
	return id, err
}

// foldText is the transcript stage 2 folds, for the summarizer: requests by
// reference only (they are pinned verbatim), the model's calls with their
// arguments, tool results cut (or their stubs) — and, for a sub-agent's,
// its reasoning (foldThoughts, child_context.go).
func foldText(prefix []*Message, asks []*Ask, jobs map[string]int, thoughts map[int64]string) string {
	isAsk := map[int64]*Ask{}
	for _, a := range asks {
		isAsk[a.MsgID] = a
	}
	var parts []string
	for _, m := range prefix {
		switch m.Role {
		case "user":
			if a := isAsk[m.ID]; a != nil {
				parts = append(parts, fmt.Sprintf("#%d user (%s): [a request — pinned verbatim in the task; do not restate it]", m.Seq, askWho(a)))
			} else {
				parts = append(parts, fmt.Sprintf("#%d user: %s", m.Seq, clip(m.Content, 2000)))
			}
		case "assistant":
			if t := thoughts[m.ID]; t != "" {
				parts = append(parts, fmt.Sprintf("#%d assistant's own reasoning, seen by nobody else: %s", m.Seq, t))
			}
			s := fmt.Sprintf("#%d assistant: %s", m.Seq, clip(m.Content, 3000))
			var calls []toolCall
			if m.ToolCalls != "" && json.Unmarshal([]byte(m.ToolCalls), &calls) == nil {
				for _, c := range calls {
					s += fmt.Sprintf("\n  → %s %s", c.Function.Name, clip(c.Function.Arguments, 400))
				}
			}
			parts = append(parts, s)
		case "tool":
			body := clip(m.Content, 1500)
			if m.Masked {
				body = maskStub(m, jobs[m.ToolCallID])
			}
			parts = append(parts, fmt.Sprintf("#%d tool %s: %s", m.Seq, m.Name, body))
		}
	}
	s := strings.Join(parts, "\n")
	if len(s) > foldMaxChars {
		head, tail := foldMaxChars/3, foldMaxChars*2/3
		s = strings.ToValidUTF8(s[:head], "") +
			fmt.Sprintf("\n…[%d characters of this transcript left out — the agent can recall them]…\n", len(s)-head-tail) +
			strings.ToValidUTF8(s[len(s)-tail:], "")
	}
	return s
}

const summarizerSystem = "You compact an AI agent's working context. Merge the prior summary and the new transcript into one concise summary " +
	"that lets the agent continue: facts learned, decisions and their reasons, what was tried and what failed, the files, paths, ids " +
	"and commands that matter, the current state of the work, and open threads. The agent's task is pinned verbatim in its context and " +
	"outranks this summary: never restate, paraphrase or reinterpret it, and refer to requests by their #number. Cite #numbers for " +
	"details the agent may want to read again (message_get restores any message). The newest messages stay word for word after your summary: " +
	"don't call something unanswered or open only because its answer comes after the part you fold. Keep, item by item, what the person " +
	"decided on each request: which ones they approved, which they unticked or denied. Output only the summary."

// foldStatusHead heads xbin's own lines under a summary (foldStatus).
const foldStatusHead = "Where things stood at this summary, from xbin's records (they outrank the summary above where they differ):"

// foldStatusMax bounds each kind of line foldStatus writes (the newest).
const foldStatusMax = 12

// foldStatusHooks add lines of their own to foldStatus: a workspace
// agent's requests to its person (ws_fold.go).
var foldStatusHooks []func(d *DB, run *Run, uptoCreated int64) []string

// foldStatus is where the requests the folded part holds stand now, from
// the backend's own records, never the model's: for each request whose
// turns are folded (or still live), the agent's reply that ended its turn
// — saying so when that reply stays word for word after the summary — or
// that there is none yet; then what the hooks add. The summarizer is shown
// these lines and they are written under its summary as they are. It folds
// only the oldest part, so it can't know what the kept tail resolved: told
// in words that the newest messages stay after it, a real model still
// called a question "in progress" whose answer was the first message kept
// (D329, round three).
func (e *Engine) foldStatus(run *Run, live []*Message, cut int, asks []*Ask) []string {
	if cut <= 0 || cut > len(live) {
		return nil
	}
	upto := live[cut-1].Seq
	var lines []string
	for i, a := range asks {
		if a.Seq > upto {
			break
		}
		next := math.MaxInt
		if i+1 < len(asks) {
			next = asks[i+1].Seq
		}
		reply, how, seen := 0, "", a.Live
		for _, m := range live {
			if m.Seq <= a.Seq || m.Seq >= next {
				continue
			}
			seen = true
			if h := turnEnd(m); h != "" {
				reply, how = m.Seq, h
			}
		}
		if !seen {
			continue // its turns were folded by an earlier summary, which said where it stood
		}
		who := fmt.Sprintf("- #%d (%s)", a.Seq, askWho(a))
		switch {
		case how == "asked" && next != math.MaxInt:
			lines = append(lines, fmt.Sprintf("%s: the agent's question to its person at #%d ended its turn on it; the next request is #%d.", who, reply, next))
		case how == "asked" && reply > upto:
			lines = append(lines, fmt.Sprintf("%s: the agent asked its person a question at #%d, which stays word for word after this summary, and waits for their answer.", who, reply))
		case how == "asked":
			lines = append(lines, fmt.Sprintf("%s: the agent asked its person a question at #%d and waits for their answer.", who, reply))
		case reply > upto:
			lines = append(lines, fmt.Sprintf("%s: the agent's reply at #%d ended its turn on it; that reply stays word for word after this summary.", who, reply))
		case reply > 0:
			lines = append(lines, fmt.Sprintf("%s: the agent's reply at #%d ended its turn on it.", who, reply))
		case next != math.MaxInt:
			lines = append(lines, fmt.Sprintf("%s: the next request, #%d, came before a reply ended a turn on it.", who, next))
		case run != nil && run.Status == statusRunning:
			lines = append(lines, who+": no reply yet; the agent's turn on it was still going.")
		default:
			lines = append(lines, who+": no reply yet.")
		}
	}
	if len(lines) > foldStatusMax {
		lines = lines[len(lines)-foldStatusMax:]
	}
	if run != nil {
		for _, h := range foldStatusHooks {
			lines = append(lines, h(e.db, run, live[cut-1].Created)...)
		}
	}
	return lines
}

// turnEnd is how m ended the agent's turn: "reply" — its text (or a
// finish) with no tool calls but turn-ending ones —, "asked" — a question
// to its person (ask_user) —, or "" when it didn't end one.
func turnEnd(m *Message) string {
	if m.Role != "assistant" {
		return ""
	}
	text := strings.TrimSpace(m.Content) != ""
	if m.ToolCalls == "" {
		return map[bool]string{true: "reply"}[text]
	}
	var calls []toolCall
	if json.Unmarshal([]byte(m.ToolCalls), &calls) != nil {
		return ""
	}
	how := map[bool]string{true: "reply"}[text]
	for _, c := range calls {
		switch c.Function.Name {
		case "ask_user":
			how = "asked"
		case "finish":
			if how == "" {
				how = "reply"
			}
		case "yield":
		default:
			return ""
		}
	}
	return how
}

// summarizeErr is one model call under the gate (it competes for the same
// slots as every other call): the summary, or why there is none. status is
// foldStatus's lines, shown after the transcript.
func (e *Engine) summarizeErr(ctx context.Context, run *Run, cfg Config, task, prior, transcript string, status []string) (string, error) {
	ctx = e.ag.personalCtx(ctx, run) // iface_personal.go
	release, err := e.acquireLLM(ctx, e.modelGateTop(run))
	if err != nil {
		return "", err
	}
	defer release()
	var user strings.Builder
	if task = strings.TrimSpace(task); task != "" {
		user.WriteString("The agent's task, pinned verbatim in its context — for your reference only; do not restate it:\n")
		user.WriteString(task + "\n\n")
	}
	user.WriteString("Prior summary:\n" + orStr(prior, "(none)") + "\n\nNew transcript to fold in:\n" + transcript)
	if len(status) > 0 {
		user.WriteString("\n\nWhere things stand now, from xbin's records — newer than the transcript above, whose later turns stay word for word after your summary and are not shown to you. Write the summary so it agrees with them; xbin writes these lines under it itself:\n")
		user.WriteString(strings.Join(status, "\n"))
	}
	reply, err := e.chat(ctx, LLMRequest{
		Run: run.ID, Purpose: "compact",
		Model: modelFor(ctx, cfg, "memory"),
		Msgs:  []wireMsg{constMsg("system", "sys.base", "summarizerSystem", summarizerSystem), {Role: "user", Content: user.String()}},
		Wire:  cfg.Wire,
	}, nil)
	if err != nil {
		return "", err
	}
	s := strings.TrimSpace(asString(reply.Msg.Content))
	if s == "" {
		return "", errors.New("the model answered with no summary")
	}
	return s, nil
}
