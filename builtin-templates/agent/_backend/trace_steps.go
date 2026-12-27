// trace_steps.go — the `steps` read (D354): the trajectory's timeline in
// seq order — its messages, its tool calls with their results, its
// compactions (what they masked and folded, the summary and the call that
// wrote it) and its journal's other steps — each as the protocol's Step
// (a Compaction, a ToolCall or an Event of a kind, with only the fields
// that kind carries).
package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

type stepsReq struct {
	From  int      `json:"from"`
	Limit int      `json:"limit"`
	Kinds []string `json:"kinds"`
}

// traceStep is one step before its seq: when, its order among its peers,
// and its fields.
type traceStep struct {
	at    int64
	order int
	v     map[string]any
}

// stepTotals is what head says of the steps.
type stepTotals struct {
	tools, compactions, steps int
	window                    map[string]any
}

// stepCounts is what head says of the steps, counted (the timeline is
// not built: head stays cheap): a step per user and assistant message, per
// tool call (its result row), per journal step but an llm_call; the
// window of the latest compaction that knew one.
func (s *traceSource) stepCounts(t *traceTraj) stepTotals {
	ids := make([]any, 0, len(t.runs))
	for _, r := range t.runs {
		ids = append(ids, r.ID)
	}
	in := `(?` + strings.Repeat(",?", len(ids)-1) + `)`
	var out stepTotals
	var msgs, journal int
	_ = s.db.q.QueryRow(`SELECT count(*) FROM messages WHERE role IN ('user','assistant') AND run_id IN `+in, ids...).Scan(&msgs)
	_ = s.db.q.QueryRow(`SELECT count(*) FROM messages WHERE role='tool' AND run_id IN `+in, ids...).Scan(&out.tools)
	for run, f := range t.forks { // what a fork started with is its source's, counted there
		var m, tools int
		_ = s.db.q.QueryRow(`SELECT count(*), COALESCE(SUM(role='tool'), 0) FROM messages WHERE run_id=? AND seq<=? AND role IN ('user','assistant','tool')`,
			run, f.Seq).Scan(&m, &tools)
		msgs, out.tools = msgs-(m-tools), out.tools-tools
	}
	_ = s.db.q.QueryRow(`SELECT count(*) FROM steps WHERE kind<>'llm_call' AND run_id IN `+in, ids...).Scan(&journal)
	_ = s.db.q.QueryRow(`SELECT count(*) FROM steps WHERE kind='compaction' AND run_id IN `+in, ids...).Scan(&out.compactions)
	out.steps = msgs + out.tools + journal
	var detail string
	if s.db.q.QueryRow(`SELECT detail FROM steps WHERE kind='compaction' AND run_id IN `+in+` AND json_extract(detail, '$.window')>0 ORDER BY id DESC LIMIT 1`, ids...).Scan(&detail) == nil {
		var d map[string]any
		if json.Unmarshal([]byte(detail), &d) == nil {
			from := detStr(d, "windowFrom")
			if from == "" {
				from = "unknown"
			}
			out.window = map[string]any{"tokens": detInt(d, "window"), "from": from}
		}
	}
	return out
}

// stepSummary is stepCounts from the built timeline (tests hold the two equal).
func (s *traceSource) stepSummary(t *traceTraj) stepTotals {
	items := s.buildSteps(t)
	var out stepTotals
	out.steps = len(items)
	for _, it := range items {
		switch it.v["kind"] {
		case "tool":
			out.tools++
		case "compaction":
			out.compactions++
			if w, ok := it.v["window"].(int); ok && w > 0 {
				from, _ := it.v["windowFrom"].(string)
				if from == "" {
					from = "unknown"
				}
				out.window = map[string]any{"tokens": w, "from": from}
			}
		}
	}
	return out
}

func (s *traceSource) steps(raw json.RawMessage) (any, *traceErr) {
	var q stepsReq
	if terr := decodeReq(raw, &q); terr != nil {
		return nil, terr
	}
	if q.From <= 0 {
		q.From = 1
	}
	if q.Limit <= 0 {
		q.Limit = 1000
	}
	q.Limit = min(q.Limit, traceLimits.Steps)
	t, terr := s.load(true)
	if terr != nil {
		return nil, terr
	}
	kinds := map[string]bool{}
	for _, k := range q.Kinds {
		kinds[k] = true
	}
	items := s.buildSteps(t)
	out := []map[string]any{}
	var next any
	size := 0
	for i, it := range items {
		seq := i + 1
		if seq < q.From || len(kinds) > 0 && !kinds[it.v["kind"].(string)] {
			continue
		}
		if len(out) >= q.Limit || size > traceLimits.Answer*3/4 {
			next = seq
			break
		}
		b, _ := json.Marshal(it.v)
		size += len(b)
		out = append(out, it.v)
	}
	return map[string]any{"from": q.From, "next": next, "total": len(items), "items": out}, nil
}

// spawnCall is the call that started a sub-run: its link's, or — started in
// the background, where the link answers no call — its parent's step's.
func (s *traceSource) spawnCall(r *Run) (call string) {
	_ = s.db.q.QueryRow(`SELECT tool_call_id FROM links WHERE child_id=? ORDER BY id LIMIT 1`, r.ID).Scan(&call)
	if call == "" {
		_ = s.db.q.QueryRow(`SELECT COALESCE(json_extract(detail,'$.toolCallId'),'') FROM steps
			WHERE run_id=? AND kind='spawn' AND json_valid(detail) AND json_extract(detail,'$.runId')=? LIMIT 1`, r.ParentID, r.ID).Scan(&call)
	}
	return call
}

// buildSteps is the timeline, seq = index+1.
func (s *traceSource) buildSteps(t *traceTraj) []traceStep {
	var items []traceStep
	callOfMsg := map[int64]int64{} // an answer's message → its call
	keyN := map[string]int64{}
	var callTimes []struct{ run, at, n int64 }
	for _, c := range t.calls {
		if id := detInt(c.det, "msg"); id > 0 {
			callOfMsg[int64(id)] = c.n
		}
		if c.row != nil {
			keyN[c.row.key] = c.n
			callTimes = append(callTimes, struct{ run, at, n int64 }{c.row.run, c.row.started, c.n})
		} else {
			callTimes = append(callTimes, struct{ run, at, n int64 }{c.step.RunID, c.step.Created * 1000, c.n})
		}
	}
	spawnedBy := map[string]string{} // tool call id → run:<child>
	for _, r := range t.runs {
		if r.ParentID == 0 {
			continue
		}
		if call := s.spawnCall(r); call != "" {
			spawnedBy[call] = "run:" + itoa(r.ID)
		}
	}
	stubs := s.stubParts(t)
	for _, r := range t.runs {
		runS := itoa(r.ID)
		msgs, _ := s.db.ownMessages(r.ID) // not what a fork started with: its source's timeline has it
		results := map[string]*Message{}
		for _, m := range msgs {
			if m.Role == "tool" {
				results[m.ToolCallID] = m
			}
		}
		for _, m := range msgs {
			at := m.Created * 1000
			base := func(kind string) map[string]any {
				return map[string]any{"seq": 0, "at": at, "run": runS, "kind": kind, "truth": "exact"}
			}
			switch m.Role {
			case "user", "assistant":
				ev := base("msg")
				ev["role"], ev["msg"] = m.Role, traceMsgID(m)
				if who := senderOf(m); who != "" {
					ev["by"] = who
				}
				items = append(items, traceStep{at: at, order: int(m.ID) * 4, v: ev})
			}
			if m.Role != "assistant" || m.ToolCalls == "" {
				continue
			}
			var calls []toolCall
			_ = json.Unmarshal([]byte(m.ToolCalls), &calls)
			for i, tc := range calls {
				st := base("tool")
				sum := sha256.Sum256(jsonInner(tc.Function.Arguments))
				st["id"], st["call"], st["name"] = tc.ID, callOfMsg[m.ID], tc.Function.Name
				st["argsHash"], st["argsPreview"] = hexB(sum[:]), clipUnits(tc.Function.Arguments, traceSnippet)
				st["result"], st["status"], st["ms"], st["job"], st["approval"], st["cut"], st["spawned"] = nil, "pending", nil, "", 0, false, nil
				if res := results[tc.ID]; res != nil {
					if res.Content == toolRunning {
						st["status"] = "in_progress"
					} else {
						rs := sha256.Sum256(jsonInner(res.Content))
						st["result"], st["status"] = hexB(rs[:]), "completed"
						if ms := (res.Created - m.Created) * 1000; ms >= 0 {
							st["ms"] = ms
						}
					}
				}
				if sp := spawnedBy[tc.ID]; sp != "" {
					st["spawned"] = sp
				}
				items = append(items, traceStep{at: at, order: int(m.ID)*4 + 1 + min(i, 2), v: st})
			}
		}
		js, _ := s.db.steps(r.ID)
		for _, st := range js {
			if st.Kind == "llm_call" {
				continue
			}
			v := s.journalStep(st, runS, keyN, callTimes, stubs)
			if v != nil {
				items = append(items, traceStep{at: st.Created * 1000, order: 1 << 40, v: v})
			}
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].at/1000 != items[j].at/1000 {
			return items[i].at < items[j].at
		}
		return items[i].order < items[j].order
	})
	for i := range items {
		items[i].v["seq"] = i + 1
	}
	return items
}

// journalStep is a journal step as a Step (nil: not one of the timeline's).
func (s *traceSource) journalStep(st *Step, run string, keyN map[string]int64, calls []struct{ run, at, n int64 }, stubs map[string]string) map[string]any {
	var d map[string]any
	_ = json.Unmarshal([]byte(st.Detail), &d)
	at := st.Created * 1000
	ev := map[string]any{"seq": 0, "at": at, "run": run, "kind": "note", "truth": "exact"}
	text := func(keys ...string) string {
		for _, k := range keys {
			if s, ok := d[k].(string); ok && s != "" {
				return s
			}
		}
		return ""
	}
	switch st.Kind {
	case "compaction":
		return s.compactionStep(st, d, run, keyN, calls, stubs)
	case "note":
		ev["text"] = firstNonEmpty(text("text"), st.Detail)
	case "error":
		ev["kind"], ev["text"] = "error", firstNonEmpty(text("error", "text"), st.Detail)
	case "ask":
		ev["kind"], ev["ms"] = "ask", 0
		ev["text"] = firstNonEmpty(text("question"), "approval: "+strings.Join(strSlice(d["tools"]), ", "))
		if text("kind") == "approval" {
			ev["outcome"] = "asked"
		}
	case "spawn":
		ev["kind"] = "spawn"
		ev["ref"] = "run:" + itoa(int64(detInt(d, "runId")))
		ev["tool"] = text("toolCallId")
	case "plan":
		ev["kind"] = "plan"
		ev["text"] = clipUnits(st.Detail, 4000)
	case "finish":
		ev["kind"], ev["stopReason"] = "turnEnd", "end_turn"
	case undoStepKind: // a compaction its person took back (undo_compact.go)
		ev["kind"], ev["ref"], ev["text"] = "undo", "cmp:"+itoa(int64(detInt(d, "step"))), undoWords(d)
	default:
		ev["text"] = clipUnits(st.Kind+": "+st.Detail, 400)
	}
	return ev
}

// compactionStep is a compaction journal step as the protocol's Compaction.
func (s *traceSource) compactionStep(st *Step, d map[string]any, run string, keyN map[string]int64, calls []struct{ run, at, n int64 }, stubs map[string]string) map[string]any {
	at := st.Created * 1000
	reason := "budget"
	switch detStr(d, "reason") {
	case compactAsked:
		reason = "asked"
	case idleReason:
		reason = "idle"
	}
	nullInt := func(k string) any {
		if _, ok := d[k]; !ok {
			return nil
		}
		return detInt(d, k)
	}
	ids := func(k string) ([]string, bool) {
		raw, ok := d[k].([]any)
		out := []string{}
		for _, x := range raw {
			if f, ok := x.(float64); ok {
				out = append(out, strconv.FormatInt(int64(f), 10))
			}
		}
		return out, ok
	}
	masked, mOK := ids("maskedIds")
	folded, fOK := ids("foldedIds")
	if tileMode() { // an answer is named by its key there (traceMsgID)
		for i, id := range folded {
			if n, err := strconv.ParseInt(id, 10, 64); err == nil {
				if m, err := s.db.messageByID(n); err == nil {
					folded[i] = traceMsgID(m)
				}
			}
		}
	}
	stubHashes := []string{}
	for _, id := range masked {
		if h := stubs[id]; h != "" {
			stubHashes = append(stubHashes, h)
		}
	}
	truth := "exact"
	if !mOK && detInt(d, "masked") > 0 || !fOK && detInt(d, "messages") > 0 {
		truth = "reconstructed" // from before the ids were journaled: which ones is not known
	}
	v := map[string]any{"seq": 0, "at": at, "run": run, "kind": "compaction", "truth": truth, "id": itoa(st.ID), "step": itoa(st.ID),
		"reason": reason, "budget": nullInt("budget"), "budgetFrom": detStr(d, "budgetFrom"), "window": nullInt("window"),
		"windowFrom": nil, "promptTokens": nullInt("promptTokens"), "overheadTokens": nullInt("overheadTokens"),
		"tight": d["tight"] == true, "savedTokens": nullInt("savedTokens"), "summaryTokens": nullInt("summaryTokens"),
		"masked": masked, "folded": folded, "stubs": stubHashes, "summary": nil, "summaryCall": keyN[detStr(d, "summaryTrace")],
		"before": int64(0), "after": int64(0)}
	if wf := detStr(d, "windowFrom"); wf != "" {
		v["windowFrom"] = wf
	}
	if w, ok := v["window"].(int); ok && w == 0 {
		v["window"] = nil
	}
	if b, ok := v["budget"].(int); ok && b == 0 {
		v["budget"] = nil
	}
	if detInt(d, "messages") > 0 {
		runID, _ := strconv.ParseInt(run, 10, 64)
		var text string
		if s.db.q.QueryRow(`SELECT text FROM summaries WHERE run_id=? AND at>=? ORDER BY id LIMIT 1`, runID, st.Created).Scan(&text) == nil && text != "" {
			h := sha256.Sum256(jsonInner(traceSummaryHead + ownTagSafe(text)))
			v["summary"] = hexB(h[:])
		}
	}
	runID, _ := strconv.ParseInt(run, 10, 64)
	var before, after int64
	for _, c := range calls {
		if c.run != runID {
			continue
		}
		if c.at <= at+999 && (v["summaryCall"] == int64(0) || c.n != v["summaryCall"]) {
			if c.at < at {
				before = c.n
			}
		} else if after == 0 && c.at > at {
			after = c.n
		}
	}
	v["before"], v["after"] = before, after
	return v
}

// stubParts: each masked message's stub part, by message id (the msg.stub
// chunks the store holds).
func (s *traceSource) stubParts(t *traceTraj) map[string]string {
	out := map[string]string{}
	if !t.hasTb {
		return out
	}
	rows, err := s.db.q.Query(`SELECT sha256, src FROM trace_chunk WHERE root_id=? AND kind='msg.stub' ORDER BY id`, s.root)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var h []byte
		var src string
		if rows.Scan(&h, &src) != nil {
			continue
		}
		var p traceProv
		if json.Unmarshal([]byte(src), &p) == nil && p.ID != "" {
			out[p.ID] = hexB(h)
		}
	}
	return out
}

// clipUnits cuts s to at most n UTF-16 units.
func clipUnits(s string, n int) string {
	u := utf16.Encode([]rune(s))
	if len(u) <= n {
		return s
	}
	out, _, _ := utf16Range(s, 0, n)
	return out
}

func strSlice(v any) []string {
	raw, _ := v.([]any)
	out := make([]string, 0, len(raw))
	for _, x := range raw {
		out = append(out, fmt.Sprint(x))
	}
	return out
}
