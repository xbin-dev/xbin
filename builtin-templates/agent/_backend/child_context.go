// child_context.go — how much of its conversation a sub-agent, a fork or a
// workflow's agent keeps (API.md "The task and compaction").
//
// The budget of compact.go is a share of the model's window: on a model of
// a million tokens an agent that reads much is never compacted, and sends
// all it ever read again with every call. An audit by five sub-agents spent
// 17.5 M prompt tokens in 17 minutes that way, each at 121 000–234 000. A
// child does one job and answers once, so it has a limit of its own:
// childContext, or its model's budget where that is less. A config's own
// tokenBudget is a manager's, and stands as it is.
//
// Compaction rewrites the prompt from the first message it changes on, and
// the provider reads all of that anew. So it is one large step — down to
// about half the limit, never a little at each call:
//
//   - old tool results become stubs, the oldest first, until enough is
//     saved. Kept whole: the newest steps' (keepObsSteps, and only if that is
//     not enough childObsSteps), an error, and a file the newest steps still
//     speak of;
//   - when that isn't enough, the oldest turns are summarised (compact.go's
//     stage 2). A sub-agent writes nothing until it answers — what it has
//     found stands in its reasoning — so the summarizer reads that too, when
//     it is the model that wrote it.
//
// Reasoning is never cut out of a message that stays: some providers refuse
// a call whose tool calls lack the reasoning they came with, others check
// its signature. It goes with the message (replayTokens counts it).
//
// A fork starts with the whole conversation, for the cache: its limit is
// forkRoom above what it began with, until it was compacted once — then its
// prefix is its own, and it is a child like any other. Before it has
// answered once it is never compacted for its limit: its first request
// repeats its parent's.
package main

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"
)

const (
	childContext  = 100_000 // prompt tokens
	childRoom     = 60_000  // … at least this over its fixed part (instructions, tools)
	forkRoom      = 50_000  // what a fork may add to what it began with
	childObsSteps = 2       // the newest steps kept whole when keepObsSteps of them are too much
	childErrBytes = 8 << 10 // an error up to this size is never a stub
	childRefShare = 25      // % of the limit: files kept because the agent still speaks of them
)

// ownLimit: run is a child whose context has a limit of its own — a
// sub-agent, a fork, a workflow's agent, a research sub-agent; not a coding
// agent (it compacts its own) nor an analysis (it has a token bound).
func ownLimit(run *Run) bool {
	return run.ParentID != 0 && run.Engine == "" && run.Origin != analysisOrigin
}

// childBudget is b — what run's config or its model's window allows — under
// a child's own limit, for a prompt whose fixed part is overhead tokens.
func (e *Engine) childBudget(run *Run, cfg Config, live []*Message, overhead int, b budgetFacts) budgetFacts {
	if !ownLimit(run) {
		return b
	}
	start, own := 0, true
	if cfg.Fork != nil {
		if start, own = forkBegan(cfg.Fork, live); !own {
			return b // its first request repeats its parent's: no limit but the model's
		}
	}
	b.Child = true
	if cfg.TokenBudget > 0 && cfg.TokenBudget != legacyTokenBudget {
		return b
	}
	low := max(childContext, overhead+childRoom)
	limit, from := low, fmt.Sprintf("a sub-agent's own %d", low)
	if start+forkRoom > low && cfg.Fork != nil && !e.db.wasCompacted(run.ID) {
		limit = start + forkRoom
		from = fmt.Sprintf("a fork's own %d: the %d it began with and %d", limit, start, forkRoom)
	}
	if b.Budget > 0 && b.Budget <= limit {
		if low < b.Budget {
			b.Low = low
		}
		return b
	}
	if b.Budget > 0 {
		from += fmt.Sprintf(", under its model's %d", b.Budget)
	}
	b.Budget, b.From, b.Assumed = limit, from, false
	if low < limit {
		b.Low = low
	}
	return b
}

// forkBegan is the size of a fork's first request — the prompt of the call
// that made it, that call's answer and results, and its directive — and
// whether the fork has answered since.
func forkBegan(f *forkOrigin, live []*Message) (start int, own bool) {
	start = f.Prompt
	at := 0
	for i, m := range live {
		if m.Role == "assistant" {
			if m.Seq > f.Seq {
				own = true
				break
			}
			at = i
		}
	}
	if start == 0 { // not counted by its provider, or a fork from before Prompt
		at = 0
	}
	for _, m := range live[min(at, len(live)):] {
		if m.Seq > f.Seq+1 {
			break
		}
		start += m.Tokens
	}
	return start, own
}

// wasCompacted: a compaction of run's own ran, and stands.
func (d *DB) wasCompacted(runID int64) bool {
	var n int
	_ = d.q.QueryRow(`SELECT count(*) FROM (SELECT 1 FROM steps WHERE run_id=? AND kind='compaction' AND `+standsSQL+` LIMIT 1)`, runID).Scan(&n)
	return n > 0
}

// sinceLast is what the conversation has gained since the call its
// provider's count is of: that call's answer and the results. A child's
// limit is judged with it — one step can read half of it.
func sinceLast(live []*Message, carry replayCarry) int {
	n := 0
	for i := len(live) - 1; i >= 0; i-- {
		n += live[i].Tokens + replayTokens(live[i], carry)
		if live[i].Role == "assistant" {
			return n
		}
	}
	return 0
}

// childStubs are the tool results a child's compaction hides: enough of the
// oldest that total tokens become at most want, when there are.
func childStubs(live []*Message, jobs map[string]int, total, want, budget int) (out []*Message, saved int) {
	files := readFiles(live)
	for _, keep := range []int{keepObsSteps, childObsSteps} {
		out, saved = nil, 0
		kept := stillRead(live, files, keep, budget*childRefShare/100)
		for _, m := range maskCandidates(live, keep) {
			if total-saved <= want {
				return out, saved
			}
			if kept[m.ID] || len(m.Content) <= childErrBytes && resultFailed(m.Content) {
				continue
			}
			saved += m.Tokens - estimateTokens(maskStub(m, jobs[m.ToolCallID]))
			out = append(out, m)
		}
		if total-saved <= budget*maskEnough/100 {
			break
		}
	}
	return out, saved
}

// resultFailed: a tool's result says that the call failed, or its command
// did.
func resultFailed(content string) bool {
	if tileFailed(content) {
		return true
	}
	code, ok := tileExitCode(content)
	return ok && code != 0
}

// readFiles is the file each `read` in live showed, by its call.
func readFiles(live []*Message) map[string]string {
	out := map[string]string{}
	for _, m := range live {
		if m.Role != "assistant" || m.ToolCalls == "" {
			continue
		}
		var calls []toolCall
		decodeCalls(m.ToolCalls, &calls)
		for _, c := range calls {
			if c.Function.Name != "read" && c.Function.Name != "file_read" {
				continue
			}
			if p := argStr(decodeArgs(c.Function.Arguments), "path"); p != "" {
				out[c.ID] = p
			}
		}
	}
	return out
}

// stillRead are the results that hold a file the newest steps still speak
// of, in their reasoning, their words or their calls: the newest reads, at
// most room tokens of them. Without them the agent would read it again.
func stillRead(live []*Message, files map[string]string, steps, room int) map[int64]bool {
	var said strings.Builder
	n := 0
	for i := len(live) - 1; i >= 0 && n < steps; i-- {
		m := live[i]
		if m.Role != "assistant" {
			continue
		}
		if m.ToolCalls != "" {
			n++
		}
		said.WriteString(m.Content + "\n" + m.ToolCalls + "\n")
		var meta msgMeta
		if len(m.Meta) > 0 && json.Unmarshal(m.Meta, &meta) == nil {
			said.WriteString(meta.Reasoning + "\n")
		}
	}
	text := said.String()
	out, seen := map[int64]bool{}, map[string]bool{}
	for i := len(live) - 1; i >= 0; i-- {
		m := live[i]
		p := files[m.ToolCallID]
		if m.Role != "tool" || p == "" || seen[p] {
			continue // (an older read of the same file: the newer one shows what it is now)
		}
		seen[p] = true
		if base := path.Base(p); len(base) < 3 || !strings.Contains(text, base) || m.Tokens > room {
			continue
		}
		room -= m.Tokens
		out[m.ID] = true
	}
	return out
}

// foldThoughts is the reasoning of the messages a child's summary folds, by
// message, for the summarizer: what is left of its reading (foldMaxChars)
// shared among them, a longer one by its start and its end — where an agent
// lists what it knows, and what it concluded. None when another model
// writes the summary than the one that thought it (D249: reasoning goes
// back only to its source).
func foldThoughts(prefix []*Message, model string, used int) map[int64]string {
	_, id := splitModelRef(model)
	out := map[int64]string{}
	for _, m := range prefix {
		var meta msgMeta
		if m.Role != "assistant" || len(m.Meta) == 0 || json.Unmarshal(m.Meta, &meta) != nil || meta.Model != id {
			continue
		}
		if s := strings.TrimSpace(meta.Reasoning); s != "" {
			out[m.ID] = s
		}
	}
	if len(out) == 0 {
		return nil
	}
	each := max((foldMaxChars-used)/len(out), 400)
	for id, s := range out {
		if len(s) > each {
			head := each * 2 / 3
			out[id] = strings.ToValidUTF8(s[:head], "") + " […] " + strings.ToValidUTF8(s[len(s)-(each-head):], "")
		}
	}
	return out
}
