package agenttrace

// reads.go — parts, body, steps and search over one capture.

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/xbin-dev/xbin/internal/tracewire"
)

// opener is a read's key: asked of the vault once per read that opens
// content, wiped after it.
func (r *source) opener(c *capture) (*sealer, *tracewire.Error) {
	s, err := newSealer(r.s.o.Vault, c.hdr.User, c.hdr.Stamp, c.hdr.ID)
	if err != nil {
		return nil, refuse(tracewire.Unavailable, "the workspace's vault is sealed: a workspace admin unseals it before kept model requests can be read")
	}
	return s, nil
}

// provOf is where a part came from, as the connector can tell.
func (c *capture) provOf(kind string) obj {
	switch kind {
	case "harness.system", "harness.tools", "harness.item":
		return obj{"kind": "harness", "name": c.meta.Provider}
	}
	return obj{"kind": "unknown"}
}

// ---- parts ----

func (r *source) parts(c *capture, raw json.RawMessage) (any, *tracewire.Error) {
	var q struct {
		Hashes []string `json:"hashes"`
		Offset *int     `json:"offset"`
		Limit  *int     `json:"limit"`
	}
	if e := decode(raw, &q); e != nil {
		return nil, e
	}
	if len(q.Hashes) == 0 || len(q.Hashes) > limHashes {
		return nil, refuse(tracewire.BadRequest, "hashes: 1 to 64")
	}
	offset, limit := 0, limPartText
	if q.Offset != nil {
		offset = max(*q.Offset, 0)
	}
	if q.Limit != nil {
		limit = min(max(*q.Limit, 0), limPartRange)
	}
	s, terr := r.opener(c)
	if terr != nil {
		return nil, terr
	}
	defer s.close()
	idx := c.index()
	room := limAnswer - 4096
	out := obj{"parts": []any{}, "missing": []string{}}
	for _, h := range q.Hashes {
		o, ok := c.byHash[h]
		ch := c.chunks[o]
		if !ok || ch == nil {
			out["missing"] = append(out["missing"].([]string), h)
			continue
		}
		p := c.partShape(ch, idx)
		if ch.Units > 0 {
			b, err := c.chunkBytes(s, ch)
			if err != nil {
				out["missing"] = append(out["missing"].([]string), h)
				continue
			}
			text := textOf(ch.Enc, b)
			a, e, slice := sliceUnits(text, offset, limit)
			if n := len(slice) + 64; n+1024 > room {
				p["cut"] = true
			} else {
				p["text"], p["offset"], p["end"] = slice, a, e
				room -= n
			}
		}
		room -= 700
		out["parts"] = append(out["parts"].([]any), p)
	}
	return out, nil
}

// partShape is a Part but its text.
func (c *capture) partShape(ch *chunk, idx *derivedIndex) obj {
	p := obj{"h": ch.H, "kind": ch.Kind, "enc": ch.Enc, "bytes": ch.N, "units": ch.Units, "tokens": (ch.N + 3) / 4,
		"source": c.provOf(ch.Kind), "first": 0, "last": 0, "uses": 0, "spans": [][2]int{}, "versionOf": nil, "truth": "exact", "blob": nil}
	if pr := idx.by[ch.Ord]; pr != nil {
		p["first"], p["last"], p["uses"], p["spans"] = pr.first, pr.last, pr.uses, pr.spans
	}
	return p
}

// sliceUnits is text's [offset, offset+limit) in UTF-16 units, never
// splitting a character (a range that would is moved back by one unit).
func sliceUnits(text string, offset, limit int) (int, int, string) {
	u16 := utf16.Encode([]rune(text))
	a := min(offset, len(u16))
	if a > 0 && a < len(u16) && utf16.IsSurrogate(rune(u16[a])) && u16[a] >= 0xdc00 {
		a--
	}
	b := min(len(u16), a+limit)
	if b < len(u16) && b > a && utf16.IsSurrogate(rune(u16[b])) && u16[b] >= 0xdc00 {
		b--
	}
	return a, b, string(utf16.Decode(u16[a:b]))
}

// ---- body ----

func (r *source) body(c *capture, raw json.RawMessage) (any, *tracewire.Error) {
	var q struct {
		N      *int    `json:"n"`
		Offset *int    `json:"offset"`
		Limit  *int    `json:"limit"`
		Wire   *string `json:"wire"`
	}
	if e := decode(raw, &q); e != nil {
		return nil, e
	}
	if q.N == nil || c.calls[*q.N] == nil {
		n := 0
		if q.N != nil {
			n = *q.N
		}
		if n >= 1 && n <= c.total() {
			return nil, refuse(tracewire.Gone, "this call's request was not kept")
		}
		return nil, refuse(tracewire.NotFound, "no call "+itoa(n))
	}
	row := c.calls[*q.N]
	wire, side, rc := "client", sideClient, &row.Client
	if q.Wire != nil {
		switch *q.Wire {
		case "client":
		case "upstream":
			if row.Up == nil {
				return nil, refuse(tracewire.NotFound, "no upstream body: the connector sent this one on as it was")
			}
			wire, side, rc = "upstream", sideUp, row.Up
		default:
			return nil, refuse(tracewire.BadRequest, "wire: client or upstream")
		}
	}
	ents, err := c.recipe(row.N, side)
	if err != nil {
		return nil, refuse(tracewire.Gone, "this call's request can't be rebuilt: "+err.Error())
	}
	offset, limit := 0, limBodyText
	if q.Offset != nil {
		offset = max(*q.Offset, 0)
	}
	if q.Limit != nil {
		limit = min(max(*q.Limit, 0), limBodyRange)
	}
	offset = min(offset, rc.Len)
	s, terr := r.opener(c)
	if terr != nil {
		return nil, terr
	}
	defer s.close()
	// the bytes of [offset, offset+limit+4): the part entries that hold them opened, the rest literal
	want := min(rc.Len, offset+limit+4)
	lo := max(offset-4, 0)
	var buf []byte
	at := 0
	for _, e := range ents {
		size := len(e.lit)
		if e.ord >= 0 {
			h, _ := c.headOf(e.ord)
			size = h.N
		}
		if at+size > lo && at < want {
			var b []byte
			if e.ord < 0 {
				b = e.lit
			} else {
				ch := c.chunks[e.ord]
				if ch == nil {
					return nil, refuse(tracewire.Gone, "this call's request passed the capture's cap: a part of it was dropped")
				}
				if b, err = c.chunkBytes(s, ch); err != nil {
					return nil, refuse(tracewire.Gone, "a part of this call's request can't be read: "+err.Error())
				}
			}
			from, to := max(lo-at, 0), min(want-at, size)
			buf = append(buf, b[from:to]...)
		}
		at += size
		if at >= want {
			break
		}
	}
	// buf is bytes [lo, want) of the body
	a := offset
	for a > 0 && a < rc.Len && a-lo < len(buf) && buf[a-lo]&0xc0 == 0x80 {
		a--
	}
	for {
		b := min(rc.Len, a+limit)
		for b > a && b < rc.Len && b-lo < len(buf) && buf[b-lo]&0xc0 == 0x80 {
			b--
		}
		text := buf[a-lo : b-lo]
		ans := obj{"n": row.N, "wire": wire, "offset": a, "end": b, "total": rc.Len, "sha256": rc.Sha, "text": validText(text), "truth": "exact"}
		if j, _ := json.Marshal(ans); len(j) <= limAnswer || limit <= 4 {
			return ans, nil
		}
		limit /= 2
	}
}

func validText(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	return string(b) // (json.Marshal writes each invalid byte as U+FFFD)
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// ---- steps ----

func (r *source) steps(c *capture, raw json.RawMessage) (any, *tracewire.Error) {
	var q struct {
		From  *int     `json:"from"`
		Limit *int     `json:"limit"`
		Kinds []string `json:"kinds"`
	}
	if e := decode(raw, &q); e != nil {
		return nil, e
	}
	from, limit := 1, 1000
	if q.From != nil {
		from = max(*q.From, 1)
	}
	if q.Limit != nil {
		limit = min(max(*q.Limit, 0), limSteps)
	}
	kinds := map[string]bool{}
	for _, k := range q.Kinds {
		kinds[k] = true
	}
	all := r.timeline(c)
	items := []any{}
	i := from - 1
	for ; i < len(all) && len(items) < limit; i++ {
		if len(kinds) == 0 || kinds[all[i]["kind"].(string)] {
			items = append(items, all[i])
		}
	}
	for len(kinds) > 0 && i < len(all) && !kinds[all[i]["kind"].(string)] {
		i++
	}
	var next any
	if i < len(all) {
		next = i + 1
	}
	return obj{"from": from, "next": next, "total": len(all), "items": items}, nil
}

// timeline is the steps the capture itself knows, in time order: the
// person's messages as they first reached the model, the answers' text,
// the tool calls the model asked for with the result it was then given,
// the calls that failed, the sub-agent sessions begun. Worked out once per
// revision.
func (r *source) timeline(c *capture) []obj {
	c.dmu.Lock()
	if c.steps != nil && c.stepsRev == c.rev {
		out := c.steps
		c.dmu.Unlock()
		return out
	}
	c.dmu.Unlock()
	idx := c.index()
	type step struct {
		at  int64
		ord int
		s   obj
	}
	var list []step
	add := func(at int64, s obj) { list = append(list, step{at, len(list), s}) }
	// a tool call's result: the earliest part answering it
	results := map[string]string{}
	resultAt := map[string]int{}
	firstUser := map[int][]*chunk{}
	for _, ch := range c.chunks {
		pr := idx.by[ch.Ord]
		if pr == nil {
			continue
		}
		if ch.Meta.Out {
			for _, id := range ch.Meta.Calls {
				if n, ok := resultAt[id]; !ok || pr.first < n {
					results[id], resultAt[id] = ch.H, pr.first
				}
			}
		}
		if ch.Kind == "msg.user" {
			firstUser[pr.first] = append(firstUser[pr.first], ch)
		}
	}
	spawned := map[string]string{}
	for _, e := range c.events {
		if e.T == "child" && e.Tool != "" {
			spawned[e.Tool] = "session:" + e.ID
		}
	}
	for _, n := range c.callNs() {
		row := c.calls[n]
		users := firstUser[n]
		sort.Slice(users, func(i, j int) bool { return users[i].Ord < users[j].Ord })
		for _, ch := range users {
			add(row.At, obj{"kind": "msg", "role": "user", "msg": "u-" + ch.H[:12], "part": ch.H})
		}
		end := row.At + row.Ms
		if h, ok := c.hashOf(row.Text).(string); ok {
			add(end, obj{"kind": "msg", "role": "assistant", "msg": "a-" + itoa(n), "part": h})
		}
		for _, t := range row.Tools {
			var result, spawn any
			status := "pending"
			if h, ok := results[t.ID]; ok && t.ID != "" {
				result, status = h, "completed"
			}
			if ref, ok := spawned[t.ID]; ok {
				spawn = ref
			}
			add(end, obj{"kind": "tool", "id": t.ID, "call": n, "name": t.Name, "argsHash": t.ArgsHash, "argsPreview": t.ArgsPreview,
				"result": result, "status": status, "ms": nil, "job": "", "approval": 0, "cut": false, "spawned": spawn})
		}
		if row.Status == "error" || row.Status == "cancelled" {
			add(end, obj{"kind": "error", "text": row.Error, "call": n})
		}
	}
	for _, e := range c.events {
		if e.T == "child" {
			add(e.At, obj{"kind": "spawn", "ref": "session:" + e.ID, "tool": e.Tool})
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].at != list[j].at {
			return list[i].at < list[j].at
		}
		return list[i].ord < list[j].ord
	})
	out := make([]obj, len(list))
	for i, st := range list {
		s := st.s
		s["seq"], s["at"], s["run"], s["truth"] = i+1, st.at, c.hdr.ID, "exact"
		out[i] = s
	}
	c.dmu.Lock()
	c.steps, c.stepsRev = out, c.rev
	c.dmu.Unlock()
	return out
}

// ---- search ----

func (r *source) search(ctx context.Context, c *capture, raw json.RawMessage) (any, *tracewire.Error) {
	var q struct {
		Q     string   `json:"q"`
		From  *int     `json:"from"`
		Limit *int     `json:"limit"`
		Kinds []string `json:"kinds"`
	}
	if e := decode(raw, &q); e != nil {
		return nil, e
	}
	if q.Q == "" || len(utf16.Encode([]rune(q.Q))) > limQuery {
		return nil, refuse(tracewire.BadRequest, "q: 1 to 256 units")
	}
	from, limit := 0, 50
	if q.From != nil {
		from = max(*q.From, 0)
	}
	if q.Limit != nil {
		limit = min(max(*q.Limit, 0), limHits)
	}
	kinds := map[string]bool{}
	for _, k := range q.Kinds {
		kinds[k] = true
	}
	s, terr := r.opener(c)
	if terr != nil {
		return nil, terr
	}
	defer s.close()
	idx := c.index()
	ords := make([]int, 0, len(c.chunks))
	for o := range c.chunks {
		ords = append(ords, o)
	}
	sort.Ints(ords)
	needle := strings.ToLower(q.Q)
	hits := []any{}
	total, cut := 0, false
	for _, o := range ords {
		ch := c.chunks[o]
		if ch.Units == 0 || (len(kinds) > 0 && !kinds[ch.Kind]) {
			continue
		}
		if ctx.Err() != nil {
			cut = true
			break
		}
		b, err := c.chunkBytes(s, ch)
		if err != nil {
			continue
		}
		text := textOf(ch.Enc, b)
		for _, m := range findFold(text, needle) {
			if total >= from && len(hits) < limit {
				pr := idx.by[o]
				first, last, uses := 0, 0, 0
				if pr != nil {
					first, last, uses = pr.first, pr.last, pr.uses
				}
				sa, _, snip := sliceUnits(text, max(m[0]-100, 0), 240)
				hits = append(hits, obj{"h": ch.H, "kind": ch.Kind, "offset": m[0], "end": m[1], "snippet": snip, "snippetAt": sa,
					"first": first, "last": last, "uses": uses})
			}
			total++
		}
	}
	var next, tot any
	if from+len(hits) < total {
		next = from + len(hits)
	}
	if !cut {
		tot = total
	}
	return obj{"q": q.Q, "from": from, "next": next, "total": tot, "hits": hits, "cut": cut}, nil
}

// findFold finds needle (lower-cased) in text, case ignored: each match's
// [start, end) in UTF-16 units.
func findFold(text, needle string) [][2]int {
	lower := strings.ToLower(text)
	var out [][2]int
	if len(lower) == len(text) { // byte offsets agree: count units up to each match
		u, at := 0, 0
		for i := 0; ; {
			j := strings.Index(lower[i:], needle)
			if j < 0 {
				return out
			}
			start := i + j
			u += unitsOf(text[at:start])
			end := u + unitsOf(text[start:start+len(needle)])
			out = append(out, [2]int{u, end})
			u, at, i = end, start+len(needle), start+len(needle)
		}
	}
	// rarer: lower-casing changed lengths: compare rune by rune
	rt, rn := []rune(text), []rune(needle)
	u := 0
	for i := 0; i+len(rn) <= len(rt); i++ {
		if strings.EqualFold(string(rt[i:i+len(rn)]), needle) {
			w := unitsOf(string(rt[i : i+len(rn)]))
			out = append(out, [2]int{u, u + w})
			for _, r := range rt[i : i+len(rn)] {
				u += utf16.RuneLen(r)
			}
			i += len(rn) - 1
			continue
		}
		u += utf16.RuneLen(rt[i])
	}
	return out
}

func unitsOf(s string) int { return units(s) }
