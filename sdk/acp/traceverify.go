package acp

// traceverify.go — what the trace's analyst writes (D356,
// docs/protocol/trace.md §analyses: Overview, Answer and their citations)
// and the host's check of it: every citation of an emit verified against
// the trajectory through its reads (CheckTraceCite over `parts`, the
// request's parts from `call`), the rejected ones named for the analyst's
// one repair round, and after the last round taken out of their items and
// kept apart — a claim left with no verified citation is unsupported,
// never dropped and never shown as supported.
//
// What a model emits is normalised before it is checked: the contract's
// enumerations (an unknown phase kind is `explore`, an edge `then`, a
// severity `warn`), call ranges ordered and inside the trajectory, ids
// given where missing, edges between known phases only, and every list and
// text bounded (TraceOutLimits). Normalising never invents a citation.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf16"
)

// TraceReader is one read of the trace protocol (docs/protocol/trace.md
// §The read interface) on the trajectory under analysis: the read's answer
// as JSON, or an error (a *TraceReadError for a refusal).
type TraceReader func(ctx context.Context, read string, req any) (json.RawMessage, error)

// TraceReadError is a refused read (the protocol's TraceError).
type TraceReadError struct {
	Message string `json:"error"`
	Code    string `json:"code"`
}

func (e *TraceReadError) Error() string { return e.Message }

// TraceOverview is "Summarise this trajectory" (the protocol's Overview).
type TraceOverview struct {
	Phases    []TracePhase     `json:"phases"`
	Edges     []TracePhaseEdge `json:"edges"`
	Decisions []TraceDecision  `json:"decisions"`
	Problems  []TraceProblem   `json:"problems"`
}

// TracePhase is a phase of a trajectory.
type TracePhase struct {
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	Summary    string  `json:"summary"`
	Calls      [2]int  `json:"calls"`
	Kind       string  `json:"kind"`
	Outcome    string  `json:"outcome"`
	Confidence float64 `json:"confidence"`
}

// TracePhaseEdge is how one phase led to another.
type TracePhaseEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Kind string `json:"kind"`
}

// TraceDecision is a turn the agent took, at a call.
type TraceDecision struct {
	Call  int         `json:"call"`
	Text  string      `json:"text"`
	Cites []TraceCite `json:"cites"`
}

// TraceProblem is something that went wrong, over calls.
type TraceProblem struct {
	Calls    [2]int      `json:"calls"`
	Text     string      `json:"text"`
	Severity string      `json:"severity"`
	Cites    []TraceCite `json:"cites"`
}

// TraceAnswer is "Ask why" (the protocol's Answer).
type TraceAnswer struct {
	Claims []TraceClaim `json:"claims"`
}

// TraceClaim is one claim of an answer.
type TraceClaim struct {
	Text      string      `json:"text"`
	Cites     []TraceCite `json:"cites"`
	Supported bool        `json:"supported"`
}

// TraceOutLimits bound what an emit keeps.
var TraceOutLimits = struct {
	Phases, Edges, Decisions, Problems, Claims, Cites int
	Title, Summary, Text, Quote                       int // UTF-16 units
}{Phases: 40, Edges: 80, Decisions: 40, Problems: 40, Claims: 20, Cites: 6, Title: 80, Summary: 600, Text: 1000, Quote: 1000}

// The contract's enumerations an emit is held to (shapes.js ENUMS).
var (
	tracePhaseKinds = []string{"explore", "implement", "verify", "detour", "stuck", "recover", "wait"}
	traceEdgeKinds  = []string{"then", "detour", "retry", "returns"}
	traceSeverities = []string{"info", "warn", "bad"}
)

func oneOf(v string, set []string, def string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	for _, s := range set {
		if v == s {
			return v
		}
	}
	return def
}

// clipUnits16 is s cut to n UTF-16 units (never inside a character).
func clipUnits16(s string, n int) string {
	u := utf16.Encode([]rune(s))
	if len(u) <= n {
		return s
	}
	if n > 0 && u[n-1] >= 0xd800 && u[n-1] < 0xdc00 {
		n--
	}
	return string(utf16.Decode(u[:n]))
}

func clipRange(r [2]int, total int) [2]int {
	a, b := r[0], r[1]
	if a > b {
		a, b = b, a
	}
	if total > 0 {
		a, b = max(1, min(a, total)), max(1, min(b, total))
	} else {
		a, b = max(a, 0), max(b, 0)
	}
	return [2]int{a, b}
}

func normCites(in []TraceCite) []TraceCite {
	out := []TraceCite{}
	for _, c := range in {
		if len(out) == TraceOutLimits.Cites {
			break
		}
		out = append(out, TraceCite{Part: strings.ToLower(strings.TrimSpace(c.Part)), Start: c.Start, End: c.End,
			Quote: clipUnits16(c.Quote, TraceOutLimits.Quote), Bytes: c.Bytes})
	}
	return out
}

// NormTraceOverview is ov as kept: the enumerations, ranges inside total
// calls (0: not known), ids, edges between its phases, the bounds.
func NormTraceOverview(ov TraceOverview, total int) TraceOverview {
	out := TraceOverview{Phases: []TracePhase{}, Edges: []TracePhaseEdge{}, Decisions: []TraceDecision{}, Problems: []TraceProblem{}}
	ids := map[string]bool{}
	for i, p := range ov.Phases {
		if len(out.Phases) == TraceOutLimits.Phases {
			break
		}
		id := clipUnits16(strings.TrimSpace(p.ID), 40)
		if id == "" || ids[id] {
			id = fmt.Sprintf("p%d", i+1)
		}
		ids[id] = true
		out.Phases = append(out.Phases, TracePhase{ID: id, Title: clipUnits16(p.Title, TraceOutLimits.Title), Summary: clipUnits16(p.Summary, TraceOutLimits.Summary),
			Calls: clipRange(p.Calls, total), Kind: oneOf(p.Kind, tracePhaseKinds, "explore"), Outcome: clipUnits16(p.Outcome, TraceOutLimits.Title*2),
			Confidence: min(1, max(0, p.Confidence))})
	}
	for _, e := range ov.Edges {
		if len(out.Edges) == TraceOutLimits.Edges {
			break
		}
		if ids[e.From] && ids[e.To] && e.From != e.To {
			out.Edges = append(out.Edges, TracePhaseEdge{From: e.From, To: e.To, Kind: oneOf(e.Kind, traceEdgeKinds, "then")})
		}
	}
	for _, d := range ov.Decisions {
		if len(out.Decisions) == TraceOutLimits.Decisions {
			break
		}
		call := d.Call
		if total > 0 {
			call = max(1, min(call, total))
		}
		out.Decisions = append(out.Decisions, TraceDecision{Call: call, Text: clipUnits16(d.Text, TraceOutLimits.Text), Cites: normCites(d.Cites)})
	}
	for _, p := range ov.Problems {
		if len(out.Problems) == TraceOutLimits.Problems {
			break
		}
		out.Problems = append(out.Problems, TraceProblem{Calls: clipRange(p.Calls, total), Text: clipUnits16(p.Text, TraceOutLimits.Text),
			Severity: oneOf(p.Severity, traceSeverities, "warn"), Cites: normCites(p.Cites)})
	}
	return out
}

// NormTraceAnswer is a as kept: the bounds.
func NormTraceAnswer(a TraceAnswer) TraceAnswer {
	out := TraceAnswer{Claims: []TraceClaim{}}
	for _, c := range a.Claims {
		if len(out.Claims) == TraceOutLimits.Claims {
			break
		}
		if strings.TrimSpace(c.Text) == "" {
			continue
		}
		out.Claims = append(out.Claims, TraceClaim{Text: clipUnits16(c.Text, TraceOutLimits.Text), Cites: normCites(c.Cites)})
	}
	return out
}

// TracePartsReader is a ranged reader of parts' text over the `parts` read
// (a range that did not fit an answer is asked for again, smaller).
func TracePartsReader(read TraceReader) TracePartReader {
	return func(ctx context.Context, h string, offset, limit int) (*TracePartRange, error) {
		lim := max(1, min(limit, 262144))
		for {
			raw, err := read(ctx, "parts", map[string]any{"hashes": []string{h}, "offset": offset, "limit": lim})
			if err != nil {
				var re *TraceReadError
				if asReadErr(err, &re) && (re.Code == "bad_request" || re.Code == "not_found") {
					return nil, nil // no such part (a hash the analyst made up): the citation's, not the read's
				}
				return nil, err
			}
			var ans struct {
				Parts []struct {
					Enc    string  `json:"enc"`
					Units  int     `json:"units"`
					Text   *string `json:"text"`
					Offset *int    `json:"offset"`
					End    *int    `json:"end"`
					Cut    bool    `json:"cut"`
				} `json:"parts"`
			}
			if err := json.Unmarshal(raw, &ans); err != nil {
				return nil, err
			}
			if len(ans.Parts) == 0 || ans.Parts[0].Enc == "b64" {
				return nil, nil
			}
			p := ans.Parts[0]
			if p.Cut || p.Text == nil {
				if lim <= 64 {
					return nil, nil
				}
				lim /= 2
				continue
			}
			r := &TracePartRange{Text: *p.Text, Offset: offset, Units: p.Units}
			if p.Offset != nil {
				r.Offset = *p.Offset
			}
			r.End = r.Offset + len(utf16.Encode([]rune(r.Text)))
			if p.End != nil {
				r.End = *p.End
			}
			return r, nil
		}
	}
}

func asReadErr(err error, out **TraceReadError) bool {
	e, ok := err.(*TraceReadError)
	if ok {
		*out = e
	}
	return ok
}

// TraceRequestParts is call n's request as part hashes in order (every page
// of its recipe), read through the `call` read; nil for n ≤ 0 or a call the
// source refuses.
func TraceRequestParts(ctx context.Context, read TraceReader, n int) ([]string, error) {
	if n <= 0 {
		return nil, nil
	}
	var out []string
	for from, pages := 0, 0; pages < 64; pages++ {
		raw, err := read(ctx, "call", map[string]any{"n": n, "from": from})
		if err != nil {
			var re *TraceReadError
			if asReadErr(err, &re) {
				return nil, nil
			}
			return nil, err
		}
		var c struct {
			Request struct {
				Recipe []struct {
					H string `json:"h"`
				} `json:"recipe"`
				Next *int `json:"next"`
			} `json:"request"`
		}
		if err := json.Unmarshal(raw, &c); err != nil {
			return nil, err
		}
		for _, e := range c.Request.Recipe {
			if e.H != "" {
				out = append(out, e.H)
			}
		}
		if c.Request.Next == nil || *c.Request.Next <= from {
			break
		}
		from = *c.Request.Next
	}
	return out, nil
}

// traceHolder is one item holding citations: its path (claims[2]) and the
// call whose request its citations are of.
type traceHolder struct {
	path  string
	call  int
	cites *[]TraceCite
}

func overviewHolders(ov *TraceOverview) []traceHolder {
	var out []traceHolder
	for i := range ov.Decisions {
		out = append(out, traceHolder{fmt.Sprintf("decisions[%d]", i), ov.Decisions[i].Call, &ov.Decisions[i].Cites})
	}
	for i := range ov.Problems {
		out = append(out, traceHolder{fmt.Sprintf("problems[%d]", i), ov.Problems[i].Calls[0], &ov.Problems[i].Cites})
	}
	return out
}

func answerHolders(a *TraceAnswer, call int) []traceHolder {
	var out []traceHolder
	for i := range a.Claims {
		out = append(out, traceHolder{fmt.Sprintf("claims[%d]", i), call, &a.Claims[i].Cites})
	}
	return out
}

// verifyHolders checks every citation of hs in place (each marked OK,
// Fixed or Why) and names the rejected ones.
func verifyHolders(ctx context.Context, read TraceReader, hs []traceHolder) ([]TraceRepairItem, error) {
	parts := TracePartsReader(read)
	reqs := map[int][]string{}
	var bad []TraceRepairItem
	for _, h := range hs {
		req, ok := reqs[h.call]
		if !ok {
			var err error
			if req, err = TraceRequestParts(ctx, read, h.call); err != nil {
				return nil, err
			}
			reqs[h.call] = req
		}
		for i, c := range *h.cites {
			got, err := CheckTraceCite(ctx, c, parts, req, 0)
			if err != nil {
				return nil, err
			}
			(*h.cites)[i] = got
			if !got.OK {
				bad = append(bad, TraceRepairItem{Where: fmt.Sprintf("%s.cites[%d]", h.path, i), Cite: got})
			}
		}
	}
	return bad, nil
}

// VerifyTraceOverview checks every citation of ov (a decision's against its
// call's request, a problem's against its first call's): each cite marked,
// the rejected ones named for the repair round.
func VerifyTraceOverview(ctx context.Context, read TraceReader, ov *TraceOverview) ([]TraceRepairItem, error) {
	return verifyHolders(ctx, read, overviewHolders(ov))
}

// VerifyTraceAnswer checks every citation of a against call's request (0:
// the part alone), and says again which claims are supported.
func VerifyTraceAnswer(ctx context.Context, read TraceReader, a *TraceAnswer, call int) ([]TraceRepairItem, error) {
	bad, err := verifyHolders(ctx, read, answerHolders(a, call))
	for i := range a.Claims {
		a.Claims[i].Supported = anyOK(a.Claims[i].Cites)
	}
	return bad, err
}

func anyOK(cs []TraceCite) bool {
	for _, c := range cs {
		if c.OK {
			return true
		}
	}
	return false
}

// keepOK takes the rejected citations out of cs, adding them to rejected.
func keepOK(cs []TraceCite, rejected *[]TraceCite) []TraceCite {
	kept := []TraceCite{}
	for _, c := range cs {
		if c.OK {
			kept = append(kept, c)
		} else {
			*rejected = append(*rejected, c)
		}
	}
	return kept
}

// FinalTraceOverview is ov after its last round: rejected citations out of
// their items, returned apart (the Analysis's `rejected`).
func FinalTraceOverview(ov *TraceOverview) []TraceCite {
	rejected := []TraceCite{}
	for i := range ov.Decisions {
		ov.Decisions[i].Cites = keepOK(ov.Decisions[i].Cites, &rejected)
	}
	for i := range ov.Problems {
		ov.Problems[i].Cites = keepOK(ov.Problems[i].Cites, &rejected)
	}
	return rejected
}

// FinalTraceAnswer is a after its last round: rejected citations out of
// their claims, returned apart; a claim with none verified is unsupported.
func FinalTraceAnswer(a *TraceAnswer) []TraceCite {
	rejected := []TraceCite{}
	for i := range a.Claims {
		a.Claims[i].Cites = keepOK(a.Claims[i].Cites, &rejected)
		a.Claims[i].Supported = len(a.Claims[i].Cites) > 0
	}
	return rejected
}
