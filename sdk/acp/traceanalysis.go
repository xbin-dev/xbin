package acp

// traceanalysis.go — an analysis of a tile agent session (D356, stage B;
// docs/protocol/trace.md §analyses, docs/protocol/agents.md §The analysis
// session): what xbind and xbin Agent's program say to each other about it.
//
//   - The hidden analysis session: xbind starts xbin Agent's program with
//     XBIN_AGENT_MODE=analyst (TraceAnalystMode) and names the analysis in
//     session/new's _meta (TraceAnalystMetaKey: TraceAnalystStart). Its
//     only tools are the door's analyst tools, which xbind serves over the
//     one trajectory the analysis is of; its task is the first prompt
//     (TraceAnalystTask).
//   - Keeping an analysis of an xbin Agent session: the result, checked by
//     xbind, is handed to that session's own program — over its live ACP
//     connection, or its trace mode for an ended one — which keeps it in the
//     session's database (_xbin/trace/keep, TraceKeep) and serves it back
//     (_xbin/trace/analyses, _xbin/trace/analysis). A program that does
//     says so in initialize's _meta.trace.analyses (TraceAnalysesV).

import (
	"fmt"
	"strings"
)

// TraceAnalystMode is XBIN_AGENT_MODE's value of a hidden analysis session.
const TraceAnalystMode = "analyst"

// TraceAnalystMetaKey names the analysis in session/new's _meta.
const TraceAnalystMetaKey = "xbinAnalyst"

// TraceAnalystStart is what an analysis session's program is told of its
// analysis in session/new's _meta: which kind (its system prompt), the
// nonce that marks the trajectory's quoted data, the model, and the most
// model calls its one turn may make.
type TraceAnalystStart struct {
	Kind  string `json:"kind"`  // overview | why
	Nonce string `json:"nonce"` // 16 hex digits
	Model string `json:"model"`
	Calls int    `json:"calls"`
}

// TraceKeep is the trace extension's write of an analysis (the method
// MTracePrefix + TraceKeep): params {sessionId, analysis}, where analysis
// is the Analysis as xbind ended it (docs/protocol/trace.md's shape, plus
// its budget); result {} once kept.
const TraceKeep = "keep"

// TraceAnalysesV reads initialize's _meta.trace.analyses: 1 when the agent
// keeps analyses xbind hands it (_xbin/trace/keep) and serves them back
// (_xbin/trace/analyses, _xbin/trace/analysis); 0 otherwise.
func TraceAnalysesV(meta map[string]any) int {
	tr, _ := meta["trace"].(map[string]any)
	v, _ := tr["analyses"].(float64)
	if v < 1 || v != float64(int(v)) {
		return 0
	}
	return int(v)
}

// TraceTask is what an analysis is asked: its kind and target (the
// protocol's Target), the person's question, the call whose request a
// why's claims cite, the trajectory's calls and the analysis's ceiling.
type TraceTask struct {
	Kind     string
	Question string
	Call     int
	Tool     string
	Msg      string
	Part     string
	Start    *int
	End      *int
	Calls    *[2]int
	ReqCall  int
	Total    int
	MaxCalls int
	MaxIn    int64
}

// TraceAnalystTask is an analysis's task, the first message of its run, in
// the host's words (the person's question quoted as theirs) — the agent
// template's analystTask for one run (no windows).
func TraceAnalystTask(t TraceTask) string {
	var b strings.Builder
	if t.Kind == "why" {
		b.WriteString("Ask why. The person asks about ")
		var w []string
		if t.Call > 0 {
			w = append(w, fmt.Sprintf("call %d", t.Call))
		}
		if t.Tool != "" {
			w = append(w, "tool call "+t.Tool)
		}
		if t.Msg != "" {
			w = append(w, "message "+t.Msg)
		}
		if t.Part != "" {
			if t.Start != nil && t.End != nil && *t.End > *t.Start {
				w = append(w, fmt.Sprintf("units %d to %d of part %s", *t.Start, *t.End, t.Part))
			} else {
				w = append(w, "part "+t.Part)
			}
		}
		if len(w) == 0 {
			w = append(w, "the trajectory as a whole")
		}
		b.WriteString(strings.Join(w, ", ") + ".")
		if t.ReqCall > 0 {
			fmt.Fprintf(&b, " Your claims cite call %d's request: the words in front of the agent's model at that point.", t.ReqCall)
		}
		b.WriteString("\nTheir question:\n" + t.Question)
	} else {
		from, to := 1, t.Total
		if t.Calls != nil {
			from, to = t.Calls[0], t.Calls[1]
		}
		fmt.Fprintf(&b, "Summarise this trajectory: calls %d to %d of its %d.", from, to, t.Total)
		if to-from+1 > 60 {
			b.WriteString(" It is long and you read it in one run: take the call index in pages (traj_calls, up to 200 calls a time), find the turns and the trouble, read only the calls that matter.")
		}
	}
	fmt.Fprintf(&b, "\n\nThis analysis may make at most %d model calls and send at most %d prompt tokens, on the person's quota.", t.MaxCalls, t.MaxIn)
	return b.String()
}
