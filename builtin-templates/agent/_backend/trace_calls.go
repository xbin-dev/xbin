// trace_calls.go — the reads of calls (D354): `calls`, the columnar index
// of every call of a trajectory, and `call`, one call whole — its timing,
// usage, attempts, its request's recipe (paged) and what came back.
package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// callVals is a call as the reads show it, captured or reconstructed.
type callVals struct {
	run                                 int64
	purpose, model, served, via, wire   string
	effort, status, err, finish, respID string
	at, ms, held                        int64
	ttft                                *int64
	usage                               traceUsage
	attempts, tools, bytes, parts       int
	retryOf                             int64
	recon                               bool
	groups                              []int
}

func detInt(det map[string]any, k string) int {
	f, _ := det[k].(float64)
	return int(f)
}

func detStr(det map[string]any, k string) string {
	s, _ := det[k].(string)
	return s
}

// callView is c's values.
func (s *traceSource) callView(t *traceTraj, c *traceCallRec) callVals {
	if c.row == nil {
		d := c.det
		v := callVals{run: c.step.RunID, purpose: "turn", model: detStr(d, "model"), wire: detStr(d, "wire"), effort: detStr(d, "effort"),
			status: "ok", finish: detStr(d, "finishReason"), at: c.step.Created * 1000, ms: int64(detInt(d, "latencyMs")),
			held: int64(detInt(d, "heldMs")), usage: traceUsage{In: detInt(d, "promptTokens"), Out: detInt(d, "completionTokens"),
				Reasoning: detInt(d, "reasoningTokens")}, attempts: 1, tools: detInt(d, "toolCalls"), recon: true}
		if v.wire == "" {
			v.wire = "chat"
		}
		if _, ok := d["cachedTokens"]; ok {
			n := detInt(d, "cachedTokens")
			v.usage.Cached = &n
		}
		v.purpose = s.purposeOf(t, v.run, v.purpose)
		return v
	}
	r := c.row
	v := callVals{run: r.run, purpose: s.purposeOf(t, r.run, r.purpose), model: r.model, served: r.served, via: r.via, wire: r.wire,
		effort: r.effort, status: r.status, err: r.err, finish: r.finish, respID: r.respID, at: r.started, held: r.heldMs,
		retryOf: r.retryOf, bytes: r.bodyLen, parts: r.parts, recon: r.evicted}
	if r.ended > 0 {
		v.ms = r.ended - r.started
	}
	if r.firstByte > 0 {
		ms := r.firstByte - r.started
		v.ttft = &ms
	}
	if r.usage != "" {
		_ = json.Unmarshal([]byte(r.usage), &v.usage)
	} else if c.det != nil {
		v.usage = traceUsage{In: detInt(c.det, "promptTokens"), Out: detInt(c.det, "completionTokens"), Reasoning: detInt(c.det, "reasoningTokens")}
	}
	v.attempts = len(traceAttemptsOf(r))
	if r.resp != "" {
		var ids []string
		_ = json.Unmarshal([]byte(r.resp), &ids)
		v.tools = len(ids)
	}
	if b := r.groups; len(b) > 0 {
		for len(b) > 0 {
			x, n := binary.Uvarint(b)
			if n <= 0 {
				break
			}
			v.groups = append(v.groups, int(x))
			b = b[n:]
		}
	}
	return v
}

// purposeOf: a research sub-run's turns are research (ws_research.go).
func (s *traceSource) purposeOf(t *traceTraj, run int64, p string) string {
	if p != "turn" {
		return p
	}
	if r := t.byID[run]; r != nil && r.ParentID != 0 {
		if cfg, err := s.db.runConfig(run); err == nil && cfg.Class == "research" {
			return "research"
		}
	}
	return p
}

// --- calls -------------------------------------------------------------------

type callsReq struct {
	From   int64    `json:"from"`
	Limit  int      `json:"limit"`
	Fields []string `json:"fields"`
}

var callColsDefault = []string{"run", "purpose", "at", "ms", "model", "in", "out", "cached", "reasoning", "cost", "status", "tools", "flags"}

var callColsAll = map[string]string{ // name → kind
	"run": "dict", "purpose": "dict", "at": "int", "ms": "int", "model": "dict", "in": "int", "out": "int", "cached": "int",
	"reasoning": "int", "cost": "int", "status": "dict", "tools": "int", "flags": "int", "ttft": "int", "held": "int",
	"attempts": "int", "bytes": "int", "parts": "int", "retryOf": "int", "served": "dict", "wire": "dict", "finish": "dict",
	"g.sys": "int", "g.instr": "int", "g.tools": "int", "g.user": "int", "g.asst": "int", "g.result": "int", "g.stub": "int",
	"g.summary": "int", "g.media": "int", "g.other": "int",
}

// The flags column's bits (the protocol's CALL_FLAGS).
const (
	flagRetry = 1 << iota
	flagHeld
	flagAttempts
	flagCompacted
	flagReconstructed
	flagSwitched
	flagCut
)

func (s *traceSource) calls(raw json.RawMessage) (any, *traceErr) {
	var q callsReq
	if terr := decodeReq(raw, &q); terr != nil {
		return nil, terr
	}
	if q.From <= 0 {
		q.From = 1
	}
	if q.Limit <= 0 || q.Limit > traceLimits.Calls {
		q.Limit = traceLimits.Calls
	}
	fields := q.Fields
	if len(fields) == 0 {
		fields = callColsDefault
	}
	for _, f := range fields {
		if _, ok := callColsAll[f]; !ok {
			return nil, traceRefuse("bad_request", "no column %q", f)
		}
	}
	t, terr := s.load(true)
	if terr != nil {
		return nil, terr
	}
	t0 := s.t0(t)
	cmps := s.compactionTimes(t)
	cols := map[string][]float64{}
	dict := map[string][]string{}
	dictIdx := map[string]map[string]int{}
	for _, f := range fields {
		cols[f] = []float64{}
		if callColsAll[f] == "dict" {
			dict[f] = []string{}
			dictIdx[f] = map[string]int{}
		}
	}
	put := func(f string, x float64) { cols[f] = append(cols[f], x) }
	putDict := func(f, val string) {
		i, ok := dictIdx[f][val]
		if !ok {
			i = len(dict[f])
			dict[f] = append(dict[f], val)
			dictIdx[f][val] = i
		}
		put(f, float64(i))
	}
	count := 0
	var next any
	prevOf := map[int64]callVals{} // each run's call before
	for _, c := range t.calls {
		v := s.callView(t, c)
		prev, hadPrev := prevOf[v.run]
		prevOf[v.run] = v
		if c.n < q.From {
			continue
		}
		if count >= q.Limit {
			next = c.n
			break
		}
		count++
		flags := 0
		if v.retryOf != 0 {
			flags |= flagRetry
		}
		if v.held > 0 {
			flags |= flagHeld
		}
		if v.attempts > 1 {
			flags |= flagAttempts
		}
		if hadPrev && cmps.between(v.run, prev.at, v.at) {
			flags |= flagCompacted
		}
		if v.recon {
			flags |= flagReconstructed
		}
		if hadPrev && (prev.model != v.model || prev.wire != v.wire) {
			flags |= flagSwitched
		}
		for _, f := range fields {
			switch f {
			case "run":
				putDict(f, strconv.FormatInt(v.run, 10))
			case "purpose":
				putDict(f, v.purpose)
			case "model":
				putDict(f, v.model)
			case "status":
				putDict(f, v.status)
			case "served":
				putDict(f, v.served)
			case "wire":
				putDict(f, v.wire)
			case "finish":
				putDict(f, v.finish)
			case "at":
				put(f, float64(v.at-t0))
			case "ms":
				put(f, float64(v.ms))
			case "in":
				put(f, float64(v.usage.In))
			case "out":
				put(f, float64(v.usage.Out))
			case "cached":
				if v.usage.Cached == nil {
					put(f, -1)
				} else {
					put(f, float64(*v.usage.Cached))
				}
			case "reasoning":
				put(f, float64(v.usage.Reasoning))
			case "cost":
				put(f, -1)
			case "tools":
				put(f, float64(v.tools))
			case "flags":
				put(f, float64(flags))
			case "ttft":
				if v.ttft == nil {
					put(f, -1)
				} else {
					put(f, float64(*v.ttft))
				}
			case "held":
				put(f, float64(v.held))
			case "attempts":
				put(f, float64(v.attempts))
			case "bytes":
				put(f, intOr(v.bytes, !v.recon || c.row != nil))
			case "parts":
				put(f, intOr(v.parts, c.row != nil))
			case "retryOf":
				put(f, float64(v.retryOf))
			default: // g.<group>
				g := strings.TrimPrefix(f, "g.")
				i := groupIndex(g)
				if c.row == nil || i >= len(v.groups) || v.bytes == 0 {
					put(f, -1)
					continue
				}
				put(f, float64(groupTokens(v.groups[i], v.usage.In, v.bytes)))
			}
		}
	}
	return map[string]any{"from": q.From, "count": count, "total": len(t.calls), "next": next, "fields": fields, "cols": cols, "dict": dict}, nil
}

func intOr(n int, known bool) float64 {
	if !known {
		return -1
	}
	return float64(n)
}

// groupTokens is a group's share of the prompt's tokens: its bytes' share
// of the body's, of the provider's count (a quarter of its bytes when the
// provider counted none).
func groupTokens(bytes, in, body int) int {
	if in <= 0 || body <= 0 {
		return (bytes + 3) / 4
	}
	return int(math.Round(float64(bytes) * float64(in) / float64(body)))
}

// t0 is when the trajectory began (Head.t0).
func (s *traceSource) t0(t *traceTraj) int64 {
	t0 := t.byID[s.root].Created * 1000
	if len(t.calls) > 0 && t.calls[0].row != nil && t.calls[0].row.started < t0 {
		t0 = t.calls[0].row.started
	}
	return t0
}

// compactions is when each run's compactions were journaled (ms).
type compactions map[int64][]int64

func (c compactions) between(run, after, upto int64) bool {
	for _, at := range c[run] {
		if at > after && at <= upto+999 {
			return true
		}
	}
	return false
}

func (s *traceSource) compactionTimes(t *traceTraj) compactions {
	out := compactions{}
	for _, r := range t.runs {
		rows, err := s.db.q.Query(`SELECT created FROM steps WHERE run_id=? AND kind='compaction' ORDER BY id`, r.ID)
		if err != nil {
			continue
		}
		for rows.Next() {
			var at int64
			if rows.Scan(&at) == nil {
				out[r.ID] = append(out[r.ID], at*1000)
			}
		}
		rows.Close()
	}
	return out
}

// --- call --------------------------------------------------------------------

type callReq struct {
	N    int64 `json:"n"`
	From int   `json:"from"`
}

func (s *traceSource) call(raw json.RawMessage) (any, *traceErr) {
	var q callReq
	if terr := decodeReq(raw, &q); terr != nil {
		return nil, terr
	}
	if q.N <= 0 {
		return nil, traceRefuse("bad_request", "which call: n is 1 or more")
	}
	if q.From < 0 {
		return nil, traceRefuse("bad_request", "from is 0 or more")
	}
	t, terr := s.load(true)
	if terr != nil {
		return nil, terr
	}
	c := t.callByN(q.N)
	if c == nil {
		return nil, traceRefuse("not_found", "no call %d", q.N)
	}
	v := s.callView(t, c)
	out := map[string]any{"n": c.n, "run": strconv.FormatInt(v.run, 10), "purpose": v.purpose, "at": v.at, "ms": v.ms, "ttftMs": v.ttft,
		"model": v.model, "served": v.served, "via": v.via, "wire": v.wire, "effort": v.effort, "params": map[string]any{},
		"usage": v.usage, "cost": nil, "status": v.status, "error": v.err, "attempts": []traceAttempt{}, "held": v.held,
		"retryOf": v.retryOf, "step": "", "upstream": nil}
	if c.step != nil {
		out["step"] = strconv.FormatInt(c.step.ID, 10)
	}
	resp := map[string]any{"msg": "", "finish": v.finish, "responseId": v.respID, "part": nil, "reasoning": nil, "toolCalls": []string{}}
	if id := detInt(c.det, "msg"); id > 0 {
		resp["msg"] = strconv.Itoa(id)
		if m, err := s.db.messageByID(int64(id)); err == nil {
			resp["msg"] = traceMsgID(m) // tile mode: the answer's ACP messageId
		}
	}
	var req map[string]any
	if c.row != nil {
		r := c.row
		var params map[string]any
		if json.Unmarshal([]byte(r.params), &params) == nil && params != nil {
			out["params"] = params
		}
		out["attempts"] = traceAttemptsOf(r)
		if len(r.respPart) > 0 {
			resp["part"] = hexB(r.respPart)
		}
		if len(r.respReason) > 0 {
			resp["reasoning"] = hexB(r.respReason)
		}
		if r.resp != "" {
			var ids []string
			if json.Unmarshal([]byte(r.resp), &ids) == nil && ids != nil {
				resp["toolCalls"] = ids
			}
		}
		var terr *traceErr
		if req, terr = s.capturedRequest(r, v, q.From); terr != nil {
			return nil, terr
		}
	} else {
		var terr *traceErr
		if req, terr = s.reconRequest(t, c, v, q.From); terr != nil {
			return nil, terr
		}
	}
	if v.recon && c.row == nil {
		out["attempts"] = []traceAttempt{}
	}
	out["request"] = req
	out["response"] = resp
	return out, nil
}

// recipeEntries pages a recipe as the protocol's entries: [from, …) as many
// as fit the bounds; next is where to read on (nil at the end).
type recipeEnt struct {
	lit  string // a literal's bytes
	h    []byte // a part's hash
	kind string
	n    int
}

func pageRecipe(ents []recipeEnt, from, in, bodyLen int) (out []map[string]any, next any, partCount, litTokens int) {
	scaleTok := func(n int) int {
		if in <= 0 || bodyLen <= 0 {
			return (n + 3) / 4
		}
		return int(math.Round(float64(n) * float64(in) / float64(bodyLen)))
	}
	at, partTok, litBytes := 0, 0, 0
	size := 0
	out = []map[string]any{}
	for i, e := range ents {
		if e.h != nil {
			partCount++
			partTok += scaleTok(e.n)
		} else {
			litBytes += e.n
		}
		if i >= from && next == nil {
			if len(out) >= traceLimits.Recipe || size > traceLimits.Answer*3/4 {
				next = i
			} else if e.h != nil {
				out = append(out, map[string]any{"h": hexB(e.h), "kind": e.kind, "at": at, "len": e.n, "tokens": scaleTok(e.n)})
				size += 160
			} else {
				out = append(out, map[string]any{"lit": e.lit, "at": at})
				size += 24 + len(e.lit)*2
			}
		}
		at += e.n
	}
	if in > 0 {
		litTokens = max(0, in-partTok)
	} else {
		litTokens = (litBytes + 3) / 4
	}
	return out, next, partCount, litTokens
}

// capturedRequest is a captured call's Request, its recipe from entry from.
func (s *traceSource) capturedRequest(r *traceRow, v callVals, from int) (map[string]any, *traceErr) {
	keys, err := s.db.traceRecipe(r, map[int64][]entKey{})
	if err != nil {
		return nil, traceRefuse("bad_request", "reading call %d's recipe: %v", r.n, err)
	}
	var ids []int64
	for _, k := range keys {
		if k.lit == "" {
			ids = append(ids, k.chunk)
		}
	}
	chunks, err := s.db.traceChunks(ids, false)
	if err != nil {
		return nil, traceRefuse("bad_request", "reading call %d's parts: %v", r.n, err)
	}
	ents := make([]recipeEnt, len(keys))
	gone := false
	for i, k := range keys {
		if k.lit != "" {
			ents[i] = recipeEnt{lit: k.lit, n: len(k.lit)}
			continue
		}
		ch := chunks[k.chunk]
		if ch == nil {
			return nil, traceRefuse("bad_request", "call %d names a part the store does not hold", r.n)
		}
		gone = gone || ch.gone
		ents[i] = recipeEnt{h: ch.sha, kind: ch.kind, n: ch.len}
	}
	if from > len(ents) {
		return nil, traceRefuse("bad_request", "the recipe has %d entries", len(ents))
	}
	page, next, parts, litTok := pageRecipe(ents, from, v.usage.In, r.bodyLen)
	truth, drift := "exact", []traceDrift{}
	if r.evicted || gone {
		truth = "reconstructed"
		drift = append(drift, traceDrift{Code: "cap.evicted", Text: "some of its parts passed the trajectory's retention cap and were dropped: their bytes are no longer held"})
	}
	return map[string]any{"truth": truth, "wire": r.wire, "path": r.path, "bodySha256": hexB(r.bodySha), "bodyLen": r.bodyLen,
		"parts": parts, "litTokens": litTok, "recipe": page, "from": from, "next": next, "total": len(ents), "drift": drift}, nil
}

// bodyEnts is a traceBody's recipe as the reads' entries (hashes computed).
func bodyEnts(tb *traceBody) []recipeEnt {
	ents := make([]recipeEnt, len(tb.ents))
	for i, e := range tb.ents {
		p := tb.b[e.off : e.off+e.n]
		if !e.isPart {
			ents[i] = recipeEnt{lit: string(p), n: e.n}
			continue
		}
		h := sha256.Sum256(p)
		ents[i] = recipeEnt{h: h[:], kind: e.info.kind, n: e.n}
	}
	return ents
}
