package agenttrace

// source.go — one session's capture as the trace protocol's read interface
// (docs/protocol/trace.md, the "connector" column): its calls with both
// wires' requests as recipes of whole-message parts, exact; the parts'
// kinds inferred; a timeline of what the capture itself knows (the
// person's messages as they first reached the model, the answers, the tool
// calls the model asked for and the results it was given). What the event
// log adds — approvals, turns, plans — and a harness's compactions,
// inferred from a request that shrank, are the kit's to merge (they are
// not in a request). findings and analyses: unsupported here.

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"

	"github.com/xbin-dev/xbin/internal/tracewire"
)

// The protocol's bounds (shapes.json "limits").
const (
	limAnswer    = tracewire.MaxAnswer
	limCalls     = 5000
	limRecipe    = 4096
	limHashes    = 64
	limPartText  = 65536
	limPartRange = 262144
	limBodyText  = 262144
	limBodyRange = 524288
	limSteps     = 2000
	limHits      = 200
	limQuery     = 256
	limRuns      = 1000
)

const docsTrace = "/docs/protocol/trace.md"

// source is the reads of one capture.
type source struct {
	s *Store
	c *capture // a running (or just ended) session's; nil: load it from path
	// an ended session's
	path, id string
}

func refuse(code, msg string) *tracewire.Error {
	return &tracewire.Error{Message: msg, Code: code, Docs: docsTrace}
}

// Read implements tracewire.Source.
func (r *source) Read(ctx context.Context, read string, req json.RawMessage) (json.RawMessage, *tracewire.Error) {
	switch read {
	case tracewire.ReadFindings, tracewire.ReadAnalyses, tracewire.ReadAnalyse, tracewire.ReadAnalysis:
		return nil, refuse(tracewire.Unsupported, "a coding agent's trajectory kept by the LLM connector has no "+read+" on the server: the debugger finds them in the browser")
	}
	if !tracewire.Known(read) {
		return nil, refuse(tracewire.BadRequest, "no read "+strconv.Quote(read))
	}
	v := r.s.o.Vault
	if v == nil || !v.Initialized() {
		return nil, refuse(tracewire.Gone, "this workspace has no vault: nothing of its sessions' model requests can be read")
	}
	if v.Sealed() {
		return nil, refuse(tracewire.Unavailable, "the workspace's vault is sealed: a workspace admin unseals it before kept model requests can be read")
	}
	c := r.c
	if c == nil {
		var err error
		if c, err = r.s.loadedCapture(r.id, r.path); err != nil {
			if errors.Is(err, errSealed) {
				return nil, refuse(tracewire.Unavailable, "the workspace's vault is sealed: a workspace admin unseals it before kept model requests can be read")
			}
			return nil, refuse(tracewire.Gone, "this session's kept model requests can't be read: "+err.Error())
		}
	}
	if len(req) == 0 || string(req) == "null" {
		req = json.RawMessage("{}")
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.dropped.Load() {
		return nil, refuse(tracewire.Gone, "this session's kept model requests were deleted")
	}
	var out any
	var terr *tracewire.Error
	switch read {
	case tracewire.ReadHead:
		out = r.head(c)
	case tracewire.ReadCalls:
		out, terr = r.calls(c, req)
	case tracewire.ReadCall:
		out, terr = r.call(c, req)
	case tracewire.ReadParts:
		out, terr = r.parts(c, req)
	case tracewire.ReadBody:
		out, terr = r.body(c, req)
	case tracewire.ReadSteps:
		out, terr = r.steps(c, req)
	case tracewire.ReadSearch:
		out, terr = r.search(ctx, c, req)
	}
	if terr != nil {
		return nil, terr
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, refuse(tracewire.BadRequest, "the answer could not be written: "+err.Error())
	}
	if len(b) > limAnswer {
		return nil, refuse(tracewire.TooLarge, "the answer is over 1 MiB: ask for less")
	}
	return b, nil
}

// decode reads a request object; a member of the wrong type is a refusal.
func decode(req json.RawMessage, v any) *tracewire.Error {
	if err := json.Unmarshal(req, v); err != nil {
		return refuse(tracewire.BadRequest, "the request object does not read: "+err.Error())
	}
	return nil
}

// ---- head ----

type obj = map[string]any

func (r *source) head(c *capture) obj {
	ns := c.callNs()
	t := obj{}
	var in, out, reason, ms, attempts, tools int64
	var cached int64
	cachedKnown := len(ns) > 0
	var cost float64
	costKnown := false
	models := []string{}
	seenModel := map[string]bool{}
	for _, n := range ns {
		row := c.calls[n]
		in, out, reason, ms = in+row.Usage.In, out+row.Usage.Out, reason+row.Usage.Reasoning, ms+row.Ms
		if row.Usage.Cached != nil {
			cached += *row.Usage.Cached
		} else {
			cachedKnown = false
		}
		if row.Cost != nil {
			cost, costKnown = cost+*row.Cost, true
		}
		attempts += int64(len(row.Attempts))
		tools += int64(len(row.Tools))
		if row.Model != "" && !seenModel[row.Model] {
			seenModel[row.Model] = true
			models = append(models, row.Model)
		}
	}
	var partBytes int64
	for _, ch := range c.chunks {
		partBytes += int64(ch.N)
	}
	t["calls"], t["attempts"], t["in"], t["out"], t["reasoning"], t["ms"] = c.total(), attempts, in, out, reason, ms
	t["cached"], t["cost"] = nil, nil
	if cachedKnown {
		t["cached"] = cached
	}
	if costKnown {
		t["cost"] = cost
	}
	t["tools"], t["compactions"], t["parts"], t["partBytes"] = tools, 0, len(c.chunks), partBytes
	t["steps"] = len(r.timeline(c))
	title := c.meta.Name
	var t1 any
	for _, e := range c.events {
		if e.T == "closed" {
			t1 = e.At
			if e.Title != "" {
				title = e.Title
			}
		}
	}
	status, kind := "done", "history"
	if c.live {
		status, kind, t1 = "running", "session", nil
	} else if t1 == nil {
		t1 = c.lastAt()
	}
	exact := c.exactAny()
	truth := "unknown"
	if exact {
		truth = "exact"
	}
	model := ""
	if len(models) > 0 {
		model = models[0]
	}
	return obj{
		"v": 1, "id": c.hdr.ID, "kind": kind, "title": title,
		"agent":  obj{"name": c.meta.Name, "provider": c.meta.Provider, "engine": "", "class": "", "model": model},
		"source": "connector", "truth": truth, "status": status, "t0": c.hdr.Created, "t1": t1, "rev": c.rev,
		"caps":   obj{"exact": exact, "body": len(ns) > 0, "search": true, "findings": false, "analyse": false, "watch": c.live},
		"totals": t, "runs": []any{}, "sessions": r.children(c), "cut": false, "models": models, "window": nil,
		"notes": c.notes(),
		"limits": obj{"answer": limAnswer, "calls": limCalls, "recipe": limRecipe, "hashes": limHashes, "partRange": limPartRange,
			"bodyRange": limBodyRange, "steps": limSteps, "hits": limHits, "runs": limRuns},
	}
}

// lastAt is when the capture's last call ended (ms), for an ended session
// whose end was not noted.
func (c *capture) lastAt() int64 {
	at := c.hdr.Created
	for _, row := range c.calls {
		at = max(at, row.At+row.Ms)
	}
	return at
}

// children are the sub-agent sessions it started.
func (r *source) children(c *capture) []any {
	out := []any{}
	for _, e := range c.events {
		if e.T != "child" || len(out) >= limRuns {
			continue
		}
		status, history := "done", e.ID
		r.s.mu.Lock()
		if r.s.live[e.ID] != nil {
			status, history = "running", ""
		}
		r.s.mu.Unlock()
		out = append(out, obj{"id": e.ID, "provider": e.Prov, "parent": c.hdr.ID, "toolCallId": e.Tool, "tile": e.Tile,
			"llm": "connector", "title": "", "status": status, "history": history})
	}
	return out
}

// notes are what the trajectory cannot show, and why.
func (c *capture) notes() []any {
	out := []any{}
	sealed, behind := 0, 0
	for _, why := range c.gaps {
		if why == gapSealed {
			sealed++
		} else {
			behind++
		}
	}
	if sealed > 0 {
		out = append(out, obj{"code": "calls.missing", "text": strconv.Itoa(sealed) + " model calls were not kept: the workspace's vault was sealed when they were made"})
	}
	if behind > 0 {
		out = append(out, obj{"code": "calls.missing", "text": strconv.Itoa(behind) + " model calls were not kept: capture fell behind or could not write"})
	}
	if len(c.gone) > 0 {
		out = append(out, obj{"code": "cap.evicted", "text": "The capture passed its cap: the oldest calls' own parts were dropped, and their requests can't be shown whole"})
	}
	return out
}

// ---- calls ----

// callCols are CALL_COLS: name, kind (dict or int), default.
var callCols = []struct {
	name, kind string
	def        bool
}{
	{"run", "dict", true}, {"purpose", "dict", true}, {"at", "int", true}, {"ms", "int", true}, {"model", "dict", true},
	{"in", "int", true}, {"out", "int", true}, {"cached", "int", true}, {"reasoning", "int", true}, {"cost", "int", true},
	{"status", "dict", true}, {"tools", "int", true}, {"flags", "int", true}, {"ttft", "int", false}, {"held", "int", false},
	{"attempts", "int", false}, {"bytes", "int", false}, {"parts", "int", false}, {"retryOf", "int", false},
	{"served", "dict", false}, {"wire", "dict", false}, {"finish", "dict", false},
	{"g.sys", "int", false}, {"g.instr", "int", false}, {"g.tools", "int", false}, {"g.user", "int", false},
	{"g.asst", "int", false}, {"g.result", "int", false}, {"g.stub", "int", false}, {"g.summary", "int", false},
	{"g.media", "int", false}, {"g.other", "int", false},
}

// The CALL_FLAGS bits the connector can say.
const (
	flagRetry    = 1
	flagHeld     = 2
	flagAttempts = 4
	flagSwitched = 32
)

func (r *source) calls(c *capture, raw json.RawMessage) (any, *tracewire.Error) {
	var q struct {
		From   *int     `json:"from"`
		Limit  *int     `json:"limit"`
		Fields []string `json:"fields"`
	}
	if e := decode(raw, &q); e != nil {
		return nil, e
	}
	fields := q.Fields
	kinds := map[string]string{}
	for _, col := range callCols {
		kinds[col.name] = col.kind
		if q.Fields == nil && col.def {
			fields = append(fields, col.name)
		}
	}
	for _, f := range fields {
		if kinds[f] == "" {
			return nil, refuse(tracewire.BadRequest, "no column "+f)
		}
	}
	from := 1
	if q.From != nil {
		from = *q.From
	}
	if from < 1 {
		return nil, refuse(tracewire.BadRequest, "from is a call number, 1 or more")
	}
	limit := limCalls
	if q.Limit != nil && *q.Limit >= 0 {
		limit = min(*q.Limit, limCalls)
	}
	total := c.total()
	for {
		end := min(total, from-1+limit)
		count := max(end-from+1, 0)
		cols, dict := obj{}, obj{}
		for _, f := range fields {
			if kinds[f] == "dict" {
				d, idx := []string{}, map[string]int{}
				vals := make([]int, count)
				for i := range count {
					v := c.colStr(f, from+i)
					k, ok := idx[v]
					if !ok {
						k = len(d)
						idx[v] = k
						d = append(d, v)
					}
					vals[i] = k
				}
				cols[f], dict[f] = vals, d
				continue
			}
			vals := make([]int64, count)
			for i := range count {
				vals[i] = c.colInt(f, from+i)
			}
			cols[f] = vals
		}
		var next any
		if end < total {
			next = end + 1
		}
		page := obj{"from": from, "count": count, "total": total, "next": next, "fields": fields, "cols": cols, "dict": dict}
		if b, _ := json.Marshal(page); len(b) <= limAnswer || limit <= 1 {
			return page, nil
		}
		limit /= 2
	}
}

func (c *capture) colStr(f string, n int) string {
	row := c.calls[n]
	switch f {
	case "run":
		return c.hdr.ID
	case "purpose":
		return "harness"
	}
	if row == nil {
		if f == "status" {
			return "error"
		}
		return ""
	}
	switch f {
	case "model":
		return row.Model
	case "status":
		return row.Status
	case "served":
		return row.Served
	case "wire":
		return row.Client.Wire
	case "finish":
		return row.Finish
	}
	return ""
}

func (c *capture) colInt(f string, n int) int64 {
	row := c.calls[n]
	if row == nil {
		switch f {
		case "tools", "flags", "held", "retryOf", "attempts", "parts":
			return 0
		}
		return -1
	}
	switch f {
	case "at":
		return row.At - c.hdr.Created
	case "ms":
		return row.Ms
	case "in":
		return row.Usage.In
	case "out":
		return row.Usage.Out
	case "cached":
		if row.Usage.Cached == nil {
			return -1
		}
		return *row.Usage.Cached
	case "reasoning":
		return row.Usage.Reasoning
	case "cost":
		if row.Cost == nil {
			return -1
		}
		return int64(*row.Cost*1e6 + 0.5)
	case "tools":
		return int64(len(row.Tools))
	case "flags":
		var fl int64
		if row.RetryOf > 0 {
			fl |= flagRetry
		}
		if row.Held > 0 {
			fl |= flagHeld
		}
		if len(row.Attempts) > 1 {
			fl |= flagAttempts
		}
		if prev := c.calls[n-1]; prev != nil && (prev.Model != row.Model || prev.Client.Wire != row.Client.Wire) {
			fl |= flagSwitched
		}
		return fl
	case "ttft":
		return row.TTFT
	case "held":
		return row.Held
	case "attempts":
		return int64(len(row.Attempts))
	case "bytes":
		return int64(row.Client.Len)
	case "parts":
		return int64(row.Client.Parts)
	case "retryOf":
		return int64(row.RetryOf)
	}
	if g, ok := cutPrefix(f, "g."); ok {
		return c.groupTokens(row, g)
	}
	return -1
}

func cutPrefix(s, p string) (string, bool) {
	if len(s) >= len(p) && s[:len(p)] == p {
		return s[len(p):], true
	}
	return "", false
}

// groupTokens estimates the tokens of row's request parts of group g: a
// token per four bytes, scaled to the provider's prompt tokens when known.
func (c *capture) groupTokens(row *callRow, g string) int64 {
	return scaleTokens(row.Groups[g], row)
}

func scaleTokens(bytes int64, row *callRow) int64 {
	est := (bytes + 3) / 4
	if row != nil && row.Usage.Has && row.Usage.In > 0 && row.Client.Len > 0 {
		return int64(float64(bytes) / float64(row.Client.Len) * float64(row.Usage.In))
	}
	return est
}

// exactAny reports whether some request is exact: every part of the
// newest call's is kept (the cap drops the oldest first).
func (c *capture) exactAny() bool {
	if len(c.calls) == 0 {
		return false
	}
	if len(c.gone) == 0 {
		return true
	}
	ns := c.callNs()
	ents, err := c.recipe(ns[len(ns)-1], sideClient)
	if err != nil {
		return false
	}
	for _, e := range ents {
		if e.ord >= 0 && c.gone[e.ord] {
			return false
		}
	}
	return true
}

// ---- call ----

func (r *source) call(c *capture, raw json.RawMessage) (any, *tracewire.Error) {
	var q struct {
		N    *int `json:"n"`
		From *int `json:"from"`
	}
	if e := decode(raw, &q); e != nil {
		return nil, e
	}
	if q.N == nil || *q.N < 1 || *q.N > c.total() {
		n := 0
		if q.N != nil {
			n = *q.N
		}
		return nil, refuse(tracewire.NotFound, "no call "+strconv.Itoa(n))
	}
	n, from := *q.N, 0
	if q.From != nil {
		from = max(*q.From, 0)
	}
	row := c.calls[n]
	if row == nil {
		why := "it was not kept: capture fell behind or could not write"
		if c.gaps[n] == gapSealed {
			why = "it was not kept: the workspace's vault was sealed"
		}
		return obj{"n": n, "run": c.hdr.ID, "purpose": "harness", "at": 0, "ms": 0, "ttftMs": nil, "model": "", "served": "", "via": "connector",
			"wire": "chat", "effort": "", "params": obj{}, "usage": obj{"in": 0, "out": 0, "cached": nil, "reasoning": 0}, "cost": nil,
			"status": "error", "error": "Model call " + strconv.Itoa(n) + " of this session: " + why, "attempts": []any{}, "held": 0, "retryOf": 0, "step": "",
			"request":  obj{"truth": "unknown", "wire": "chat", "path": "", "bodySha256": zeroHash, "bodyLen": 0, "parts": 0, "litTokens": 0, "recipe": []any{}, "from": 0, "next": nil, "total": 0, "drift": []any{}},
			"upstream": nil, "response": obj{"msg": "", "finish": "", "responseId": "", "part": nil, "reasoning": nil, "toolCalls": []string{}}}, nil
	}
	req, terr := c.requestOf(row, sideClient, from)
	if terr != nil {
		return nil, terr
	}
	var up any
	if row.Up != nil {
		u, terr := c.requestOf(row, sideUp, from)
		if terr != nil {
			return nil, terr
		}
		up = u
	}
	var ttft any
	if row.TTFT >= 0 {
		ttft = row.TTFT
	}
	attempts := make([]any, 0, len(row.Attempts))
	for _, a := range row.Attempts {
		var ttftA, ra any
		if a.TTFT != nil {
			ttftA = *a.TTFT
		}
		if a.RetryAfter != nil {
			ra = *a.RetryAfter
		}
		attempts = append(attempts, obj{"at": a.At, "status": a.Status, "ms": a.Ms, "ttftMs": ttftA, "retryAfter": ra, "heldMs": a.HeldMs, "error": a.Error})
	}
	var cached, cost any
	if row.Usage.Cached != nil {
		cached = *row.Usage.Cached
	}
	if row.Cost != nil {
		cost = *row.Cost
	}
	params := obj{}
	for k, v := range row.Params {
		params[k] = v
	}
	toolIDs := make([]string, 0, len(row.Tools))
	for _, t := range row.Tools {
		toolIDs = append(toolIDs, t.ID)
	}
	resp := obj{"msg": "", "finish": row.Finish, "responseId": row.RespID, "part": c.hashOf(row.Text), "reasoning": c.hashOf(row.Reason), "toolCalls": toolIDs}
	return obj{"n": n, "run": c.hdr.ID, "purpose": "harness", "at": row.At, "ms": row.Ms, "ttftMs": ttft, "model": row.Model, "served": row.Served,
		"via": "connector", "wire": row.Client.Wire, "effort": row.Effort, "params": params,
		"usage": obj{"in": row.Usage.In, "out": row.Usage.Out, "cached": cached, "reasoning": row.Usage.Reasoning}, "cost": cost,
		"status": row.Status, "error": row.Error, "attempts": attempts, "held": row.Held, "retryOf": row.RetryOf, "step": "",
		"request": req, "upstream": up, "response": resp}, nil
}

// zeroHash stands for a body that is not known.
const zeroHash = "0000000000000000000000000000000000000000000000000000000000000000"

// hashOf is chunk o's hash, nil for none.
func (c *capture) hashOf(o int) any {
	if o < 0 {
		return nil
	}
	if ch := c.chunks[o]; ch != nil {
		return ch.H
	}
	if h, ok := c.goneHash[o]; ok {
		return h.H
	}
	return nil
}

// headOf is chunk o's head, kept or dropped by the cap.
func (c *capture) headOf(o int) (chunkHead, bool) {
	if ch := c.chunks[o]; ch != nil {
		return ch.chunkHead, true
	}
	h, ok := c.goneHash[o]
	return h, ok
}

// requestOf is row's request of side as a Request, its recipe from entry
// from.
func (c *capture) requestOf(row *callRow, side, from int) (obj, *tracewire.Error) {
	rc := &row.Client
	if side == sideUp {
		rc = row.Up
	}
	ents, err := c.recipe(row.N, side)
	if err != nil {
		return nil, refuse(tracewire.Gone, "this call's request can't be rebuilt: "+err.Error())
	}
	truth, drift := "exact", []any{}
	var litBytes int64
	at := 0
	entries := []any{}
	for i, e := range ents {
		size := len(e.lit)
		if e.ord >= 0 {
			h, ok := c.headOf(e.ord)
			if !ok {
				return nil, refuse(tracewire.Gone, "this call's request names a part the capture does not hold")
			}
			size = h.N
			if c.gone[e.ord] {
				truth = "unknown"
			}
			if i >= from && len(entries) < limRecipe {
				entries = append(entries, obj{"h": h.H, "kind": h.Kind, "at": at, "len": h.N, "tokens": scaleTokens(int64(h.N), row)})
			}
		} else {
			litBytes += int64(size)
			if i >= from && len(entries) < limRecipe {
				entries = append(entries, obj{"lit": string(e.lit), "at": at})
			}
		}
		at += size
	}
	if truth != "exact" {
		drift = append(drift, obj{"code": "cap.evicted", "text": "Parts of this request passed the capture's cap and were dropped: its body can't be shown whole"})
	}
	out := obj{"truth": truth, "wire": rc.Wire, "path": "/llm" + rc.Path, "bodySha256": rc.Sha, "bodyLen": rc.Len, "parts": rc.Parts,
		"litTokens": scaleTokens(litBytes, row), "recipe": entries, "from": from, "next": nil, "total": len(ents), "drift": drift}
	for {
		if f := from + len(entries); f < len(ents) {
			out["next"] = f
		} else {
			out["next"] = nil
		}
		out["recipe"] = entries
		if b, _ := json.Marshal(out); len(b) <= limAnswer/2 || len(entries) <= 1 {
			return out, nil
		}
		entries = entries[:len(entries)/2]
	}
}

// sortedKeys is m's keys, sorted.
func sortedKeys[V any](m map[int]V) []int {
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}
