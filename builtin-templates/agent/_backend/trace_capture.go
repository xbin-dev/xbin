// trace_capture.go — the capture's hooks on a model call (D354): the
// engine names the call (Engine.chat: its run and purpose), the gateway
// hands over the body it built with its recipe before the first byte goes
// out, each attempt as it ends, and the call's end with what came back.
// Every hook returns at once (the store writes off the call's path) and a
// hook that fails — a panic included — is logged once and the call goes on.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/sdk/llm"
)

// traceReq is one logical call of the engine (LLMRequest.Trace): the calls
// the gateway makes for it — the first, then each resend with another body
// (a Responses fallback, a refused replay, a moved model, a turn retried)
// — are one chain, every later call naming the first (retryOf).
type traceReq struct {
	store   *traceStore
	run     int64
	purpose string

	mu    sync.Mutex
	first *traceCall
}

// traceFor is the capture of a call the engine makes for run (nil: none).
func (e *Engine) traceFor(run int64, purpose string) *traceReq {
	if run == 0 || e.db == nil {
		return nil
	}
	s := traceStoreOf(e.db)
	if s == nil {
		return nil
	}
	return &traceReq{store: s, run: run, purpose: purpose}
}

// traceCall is one request body sent (a call of the protocol), from its
// begin to its end. The hot path writes its fields before queueing; the
// store's writer reads them after (the queue orders the two).
type traceCall struct {
	store   *traceStore
	run     int64
	key     string
	purpose string
	retryOf *traceCall

	wire, path, model, via, effort string
	body                           *traceBody
	started, ended                 time.Time
	firstByte                      int64 // ms since the epoch, of the attempt that answered
	attempts                       []traceAttempt
	status, err                    string
	reply                          traceReply
	dropped                        bool

	// the writer's (once its begin is written)
	root, reqID, n int64
}

// traceAttempt is one sending of the body (the protocol's Attempt).
type traceAttempt struct {
	At         int64     `json:"at"`
	Status     int       `json:"status"`
	Ms         int64     `json:"ms"`
	TtftMs     *int64    `json:"ttftMs"`
	RetryAfter *int64    `json:"retryAfter"`
	HeldMs     int64     `json:"heldMs"`
	Error      string    `json:"error"`
	start      time.Time `json:"-"`
	first      time.Time `json:"-"`
}

// traceReply is what a call's answer said.
type traceReply struct {
	text, reasoning                    string
	toolCalls                          []string
	usage                              *traceUsage
	responseID, finish, served, effort string
	heldMs                             int64
	heldTries                          int
}

// traceUsage is the protocol's Usage as stored.
type traceUsage struct {
	In        int  `json:"in"`
	Out       int  `json:"out"`
	Cached    *int `json:"cached"`
	Reasoning int  `json:"reasoning"`
}

// traceKey names a call before the store numbers it: the journal's
// llm_call step and a compaction carry it (the reads map it to n).
func traceKey() string {
	g := generationID()
	if len(g) > 8 {
		g = g[:8]
	}
	return g + "-" + strconv.FormatInt(traceKeySeq.Add(1), 36)
}

// traceKeyOut is a context slot a caller reads the key of the call that
// answered from (Engine.chat fills it): a compaction names its summary's
// call.
type traceKeyOut struct{}

func withTraceKeyOut(ctx context.Context, p *string) context.Context {
	return context.WithValue(ctx, traceKeyOut{}, p)
}

// toolSources is where each tool spec came from, by its internal name: an
// MCP server's ("mcp:<server>:<tool>"), else the build's own.
func toolSources(specs []toolSpec) []*traceProv {
	out := make([]*traceProv, len(specs))
	for i, s := range specs {
		name := s.Function.Name
		if rest, ok := strings.CutPrefix(name, "mcp:"); ok {
			server, tool, _ := strings.Cut(rest, ":")
			out[i] = &traceProv{Kind: "tool", Name: tool, Origin: "mcp", ID: server}
			continue
		}
		out[i] = &traceProv{Kind: "tool", Name: name, Origin: "builtin"}
	}
	return out
}

// recovered logs a hook's panic once: capture never costs a call.
func recovered(what string) {
	if p := recover(); p != nil {
		traceLogOnce(what, fmt.Errorf("panic: %v", p))
	}
}

// begin is the gateway's hook once the body is built, before it is sent.
func (r *traceReq) begin(tb *traceBody, wire, path string, req LLMRequest) (c *traceCall) {
	if r == nil || r.store == nil || tb == nil {
		return nil
	}
	defer func() {
		if p := recover(); p != nil {
			traceLogOnce("begin", fmt.Errorf("panic: %v", p))
			c = nil
		}
	}()
	c = &traceCall{store: r.store, run: r.run, key: traceKey(), purpose: r.purpose, wire: wire, path: path,
		model: req.Model, via: req.Via, effort: sentEffort(req, wire), body: tb, started: time.Now()}
	r.mu.Lock()
	if r.first == nil {
		r.first = c
	} else {
		c.retryOf = r.first
	}
	r.mu.Unlock()
	if !r.store.enqueue(traceOp{begin: c, size: int64(len(tb.b))}) {
		c.dropped = true
	}
	return c
}

// sentEffort is the reasoning effort the body carries ("" none).
func sentEffort(req LLMRequest, wire string) string {
	if req.Reasons == reasonsNo {
		return ""
	}
	if wire == "responses" && !isReasoningModel(req.Model) && req.ReasoningEffort == "" {
		return ""
	}
	return req.ReasoningEffort
}

// keyOf is the call's key ("" none).
func (c *traceCall) keyOf() string {
	if c == nil || c.dropped {
		return ""
	}
	return c.key
}

// attemptStart notes an attempt's start; its index.
func (c *traceCall) attemptStart() int {
	if c == nil {
		return -1
	}
	now := time.Now()
	c.attempts = append(c.attempts, traceAttempt{At: now.UnixMilli(), start: now})
	return len(c.attempts) - 1
}

// firstByteOf wraps an answer's body to note when its first byte came.
func (c *traceCall) firstByteOf(i int, r io.Reader) io.Reader {
	if c == nil || i < 0 || i >= len(c.attempts) {
		return r
	}
	return &firstByteReader{r: r, at: &c.attempts[i].first}
}

type firstByteReader struct {
	r  io.Reader
	at *time.Time
}

func (f *firstByteReader) Read(p []byte) (int, error) {
	n, err := f.r.Read(p)
	if n > 0 && f.at.IsZero() {
		*f.at = time.Now()
	}
	return n, err
}

// attemptEnd notes how attempt i ended: its HTTP status (0: the transport
// failed), the answer's headers (a stated wait, a hold), the error.
func (c *traceCall) attemptEnd(i, status int, h http.Header, failed string) {
	if c == nil || i < 0 || i >= len(c.attempts) {
		return
	}
	defer recovered("attempt")
	a := &c.attempts[i]
	now := time.Now()
	a.Status, a.Ms, a.Error = status, now.Sub(a.start).Milliseconds(), clipErr(failed)
	if !a.first.IsZero() {
		ms := a.first.Sub(a.start).Milliseconds()
		a.TtftMs = &ms
	}
	if h != nil {
		if d, ok := llm.RetryAfter(h, now); ok && status != http.StatusOK {
			ms := d.Milliseconds()
			a.RetryAfter = &ms
		}
		if held, _, ok := llm.ParseHeld(h.Get(llm.HeldHeader)); ok {
			a.HeldMs = held.Milliseconds()
		}
	}
}

// end is the gateway's hook when the call is over, answered or not.
func (c *traceCall) end(rep LLMReply, err error) {
	if c == nil || c.dropped {
		return
	}
	defer recovered("end")
	c.ended = time.Now()
	switch {
	case err == nil:
		c.status = "ok"
	case errors.Is(err, context.Canceled) || errors.Is(err, errHandoff) || errors.Is(err, errInterrupt) || errors.Is(err, errCancel):
		c.status = "cancelled"
	default:
		c.status = "error"
	}
	if err != nil {
		c.err = err.Error()
	}
	for i := len(c.attempts) - 1; i >= 0; i-- {
		if a := c.attempts[i]; a.Status == http.StatusOK && !a.first.IsZero() {
			c.firstByte = a.first.UnixMilli()
			break
		}
	}
	tr := traceReply{text: asString(rep.Msg.Content), reasoning: rep.Reasoning, responseID: rep.ResponseID,
		finish: rep.Finish, served: rep.Served, effort: rep.Effort, heldMs: rep.HeldMs, heldTries: rep.HeldTries}
	for _, tc := range rep.Msg.ToolCalls {
		tr.toolCalls = append(tr.toolCalls, tc.ID)
	}
	if err == nil || rep.Usage.PromptTokens > 0 {
		u := &traceUsage{In: rep.Usage.PromptTokens, Out: rep.Usage.CompletionTokens, Reasoning: rep.Usage.ReasoningTokens}
		if rep.CachedKnown {
			n := rep.CachedTokens
			u.Cached = &n
		}
		tr.usage = u
	}
	if err != nil && tr.text == "" {
		tr.finish = ""
	}
	c.reply = tr
	c.store.enqueue(traceOp{end: c})
}

// traceJournal adds to an llm_call step what the trace reads by: the
// prompt tokens the provider read from its cache, the call's key and the
// message its answer became.
func traceJournal(call map[string]any, reply LLMReply, msg int64) {
	if reply.CachedKnown {
		call["cachedTokens"] = reply.CachedTokens
	}
	if k := reply.trace.keyOf(); k != "" {
		call["trace"], call["msg"] = k, msg
	}
}

// partGroup is the column of a call's context stack a part kind is drawn
// in (the protocol's PART_GROUP).
func partGroup(kind string) string {
	switch kind {
	case "sys.summary":
		return "summary"
	case "sys.base", "sys.class", "sys.task", "sys.rule", "sys.date", "sys.sandbox", "sys.project", "sys.coord",
		"sys.session", "sys.notes", "sys.skills", "sys.shared", "msg.reminder", "harness.system":
		return "sys"
	case "instr.file", "mcp.instr":
		return "instr"
	case "tool.def", "harness.tools":
		return "tools"
	case "msg.user":
		return "user"
	case "msg.assistant", "msg.calls", "reasoning.text", "reasoning.opaque":
		return "asst"
	case "msg.tool":
		return "result"
	case "msg.stub":
		return "stub"
	case "attach.image":
		return "media"
	}
	return "other"
}
