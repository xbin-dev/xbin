// trace_parts.go — the reads of parts and bytes (D354): `parts`, parts by
// hash with their text ranged in UTF-16 units and the calls that hold them;
// `body`, a call's body a byte range at a time; `search`, text across every
// part of a trajectory. Which calls hold a part is read from the recipes
// once per trajectory and change (partUse), not per part.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// partUse: for each chunk of a trajectory, the calls holding it (sorted n).
type partUse struct {
	rev  int64
	uses map[int64][]int64 // chunk id → calls
}

var partUses struct {
	mu sync.Mutex
	m  map[string]*partUse // db path|root → its index
}

// usesOf is root's index at t's revision: built from every recipe once.
func (s *traceSource) usesOf(t *traceTraj) *partUse {
	key := strings.Join([]string{s.db.fileKey(), itoa(s.root)}, "|")
	rev := s.rev(t)
	partUses.mu.Lock()
	if u := partUses.m[key]; u != nil && u.rev == rev {
		partUses.mu.Unlock()
		return u
	}
	partUses.mu.Unlock()
	u := &partUse{rev: rev, uses: map[int64][]int64{}}
	memo := map[int64][]entKey{}
	for _, c := range t.calls {
		if c.row == nil {
			continue
		}
		keys, err := s.db.traceRecipe(c.row, memo)
		if err != nil {
			continue
		}
		seen := map[int64]bool{}
		for _, k := range keys {
			if k.lit == "" && !seen[k.chunk] {
				seen[k.chunk] = true
				u.uses[k.chunk] = append(u.uses[k.chunk], c.n)
			}
		}
	}
	partUses.mu.Lock()
	if partUses.m == nil || len(partUses.m) > 64 {
		partUses.m = map[string]*partUse{}
	}
	partUses.m[key] = u
	partUses.mu.Unlock()
	return u
}

// fileKey names the database (an in-memory one by its handle).
func (d *DB) fileKey() string {
	var f string
	_ = d.q.QueryRow(`SELECT file FROM pragma_database_list WHERE name='main'`).Scan(&f)
	if f == "" {
		return fmt.Sprintf("%p", d.sql)
	}
	return f
}

// spansOf folds sorted calls into ranges [from, to], at most traceSpans
// (the last one ending at the last call).
func spansOf(ns []int64) [][2]int64 {
	out := [][2]int64{}
	for _, n := range ns {
		if k := len(out) - 1; k >= 0 && out[k][1]+1 == n {
			out[k][1] = n
			continue
		}
		out = append(out, [2]int64{n, n})
	}
	if len(out) > traceSpans {
		last := out[len(out)-1][1]
		out = out[:traceSpans]
		out[traceSpans-1][1] = last
	}
	return out
}

// --- parts -------------------------------------------------------------------

type partsReq struct {
	Hashes []string `json:"hashes"`
	Offset int      `json:"offset"`
	Limit  int      `json:"limit"`
}

// partText is a part's text (what the model read): a str part unescaped,
// a json part as it is; ok false for an image.
func partText(raw []byte, enc string) (string, bool) {
	switch enc {
	case "b64":
		return "", false
	case "str":
		var s string
		if json.Unmarshal(append(append([]byte{'"'}, raw...), '"'), &s) == nil {
			return s, true
		}
	}
	return string(raw), true
}

// utf16Range is text's [offset, offset+limit) in UTF-16 units, never
// splitting a character (a range that would is moved back by one unit).
func utf16Range(text string, offset, limit int) (string, int, int) {
	u := utf16.Encode([]rune(text))
	if offset > len(u) {
		offset = len(u)
	}
	if offset > 0 && offset < len(u) && utf16.IsSurrogate(rune(u[offset])) && u[offset] >= 0xdc00 {
		offset--
	}
	end := min(len(u), offset+limit)
	if end > offset && end < len(u) && u[end-1] >= 0xd800 && u[end-1] < 0xdc00 {
		end--
	}
	return string(utf16.Decode(u[offset:end])), offset, end
}

// blobOf is an image part's file: its data URL's type, bytes and hash.
func blobOf(raw []byte) map[string]any {
	s := string(raw)
	mime := ""
	if rest, ok := strings.CutPrefix(s, "data:"); ok {
		if m, data, ok := strings.Cut(rest, ";base64,"); ok {
			mime = m
			if b, err := base64.StdEncoding.DecodeString(data); err == nil {
				sum := sha256.Sum256(b)
				return map[string]any{"sha256": hex.EncodeToString(sum[:]), "mime": mime, "size": len(b), "gone": false}
			}
		}
	}
	return map[string]any{"sha256": strings.Repeat("0", 64), "mime": mime, "size": 0, "gone": true}
}

func (s *traceSource) parts(raw json.RawMessage) (any, *traceErr) {
	var q partsReq
	if terr := decodeReq(raw, &q); terr != nil {
		return nil, terr
	}
	if len(q.Hashes) == 0 || len(q.Hashes) > traceLimits.Hashes {
		return nil, traceRefuse("bad_request", "1 to %d hashes", traceLimits.Hashes)
	}
	if q.Offset < 0 || q.Limit < 0 {
		return nil, traceRefuse("bad_request", "offset and limit are 0 or more")
	}
	if q.Limit == 0 {
		q.Limit = tracePartText
	}
	q.Limit = min(q.Limit, traceLimits.PartRange)
	t, terr := s.load(true)
	if terr != nil {
		return nil, terr
	}
	var use *partUse
	out := []map[string]any{}
	missing := []string{}
	size := 0
	for _, hs := range q.Hashes {
		h, err := hex.DecodeString(hs)
		if err != nil || len(h) != 32 {
			return nil, traceRefuse("bad_request", "%q is no SHA-256", hs)
		}
		var p map[string]any
		var rawb []byte
		var enc string
		if t.hasTb {
			ch, err := s.db.traceChunkByHash(s.root, h, true)
			if err != nil {
				return nil, traceRefuse("bad_request", "reading a part: %v", err)
			}
			if ch != nil {
				if use == nil {
					use = s.usesOf(t)
				}
				var src any = map[string]any{"kind": "unknown"}
				if ch.src != "" && ch.src != "null" {
					src = json.RawMessage(ch.src)
				}
				ns := use.uses[ch.id]
				truth := "exact"
				if ch.gone {
					truth = "reconstructed"
				}
				p = map[string]any{"h": hs, "kind": ch.kind, "enc": ch.enc, "bytes": ch.len, "units": ch.units,
					"tokens": (ch.len + 3) / 4, "source": src, "first": ch.firstN, "last": ch.lastN, "uses": len(ns),
					"spans": spansOf(ns), "versionOf": nil, "truth": truth, "blob": nil}
				if len(ns) > 0 {
					p["first"], p["last"] = ns[0], ns[len(ns)-1]
				}
				rawb, enc = ch.raw, ch.enc
			}
		}
		if p == nil {
			rp, ok := heldReconPart(h)
			if !ok {
				missing = append(missing, hs)
				continue
			}
			text, _ := partText(rp.raw, rp.enc)
			units := 0
			if rp.enc != "b64" {
				units = len(utf16.Encode([]rune(text)))
			}
			p = map[string]any{"h": hs, "kind": rp.kind, "enc": rp.enc, "bytes": len(rp.raw), "units": units, "tokens": (len(rp.raw) + 3) / 4,
				"source": rp.src, "first": 0, "last": 0, "uses": 0, "spans": [][2]int64{}, "versionOf": nil, "truth": "reconstructed", "blob": nil}
			rawb, enc = rp.raw, rp.enc
		}
		if enc == "b64" {
			if rawb != nil {
				p["blob"] = blobOf(rawb)
			} else {
				p["blob"] = map[string]any{"sha256": strings.Repeat("0", 64), "mime": "", "size": 0, "gone": true}
			}
		} else if rawb != nil {
			text, _ := partText(rawb, enc)
			seg, off, end := utf16Range(text, q.Offset, q.Limit)
			cost := len(appendJSONInner(nil, seg)) + 600
			if size+cost > traceLimits.Answer-4096 {
				p["cut"] = true
			} else {
				p["text"], p["offset"], p["end"] = seg, off, end
				size += cost
			}
		}
		size += 600
		out = append(out, p)
	}
	return map[string]any{"parts": out, "missing": missing}, nil
}

// --- body --------------------------------------------------------------------

type bodyReq struct {
	N      int64  `json:"n"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
	Wire   string `json:"wire"`
}

func (s *traceSource) body(raw json.RawMessage) (any, *traceErr) {
	var q bodyReq
	if terr := decodeReq(raw, &q); terr != nil {
		return nil, terr
	}
	if q.N <= 0 || q.Offset < 0 || q.Limit < 0 {
		return nil, traceRefuse("bad_request", "n is 1 or more; offset and limit 0 or more")
	}
	switch q.Wire {
	case "", "client":
	case "upstream":
		return nil, traceRefuse("unsupported", "our engine's calls go to their model as sent: there is no upstream body")
	default:
		return nil, traceRefuse("bad_request", "wire is client or upstream")
	}
	if q.Limit == 0 {
		q.Limit = traceBodyText
	}
	q.Limit = min(q.Limit, traceLimits.BodyRange)
	t, terr := s.load(true)
	if terr != nil {
		return nil, terr
	}
	c := t.callByN(q.N)
	if c == nil {
		return nil, traceRefuse("not_found", "no call %d", q.N)
	}
	var body []byte
	truth := "exact"
	if c.row != nil && !c.row.evicted {
		b, err := s.db.traceBodyOf(c.row)
		if err == errTraceGone {
			return nil, traceRefuse("gone", "%v", err)
		}
		if err != nil {
			return nil, traceRefuse("bad_request", "reading call %d: %v", q.N, err)
		}
		body = b
	} else if c.row != nil {
		return nil, traceRefuse("gone", "%v", errTraceGone)
	} else {
		tb, terr := s.reconBody(t, c, s.callView(t, c))
		if terr != nil {
			return nil, terr
		}
		body, truth = tb.b, "reconstructed"
	}
	sum := sha256.Sum256(body)
	off := min(q.Offset, len(body))
	for off > 0 && off < len(body) && !utf8.RuneStart(body[off]) {
		off--
	}
	end := min(len(body), off+q.Limit)
	// a range ends before a character's first byte, and its text, escaped,
	// stays in the answer's bounds
	for {
		for end < len(body) && end > off && !utf8.RuneStart(body[end]) {
			end--
		}
		if len(appendJSONInner(nil, string(body[off:end]))) < traceLimits.Answer-1024 || end-off < 16 {
			break
		}
		end = off + (end-off)/2
	}
	return map[string]any{"n": q.N, "wire": "client", "offset": off, "end": end, "total": len(body), "sha256": hex.EncodeToString(sum[:]),
		"text": string(body[off:end]), "truth": truth}, nil
}

// --- search ------------------------------------------------------------------

type searchReq struct {
	Q     string   `json:"q"`
	From  int      `json:"from"`
	Limit int      `json:"limit"`
	Kinds []string `json:"kinds"`
}

// searchCap: hits counted before a search stops counting (total null).
const searchCap = 10000

func (s *traceSource) search(ctx context.Context, raw json.RawMessage) (any, *traceErr) {
	var q searchReq
	if terr := decodeReq(raw, &q); terr != nil {
		return nil, terr
	}
	if q.Q == "" || len(utf16.Encode([]rune(q.Q))) > traceQuery {
		return nil, traceRefuse("bad_request", "q is 1 to %d units", traceQuery)
	}
	if q.From < 0 || q.Limit < 0 {
		return nil, traceRefuse("bad_request", "from and limit are 0 or more")
	}
	if q.Limit == 0 {
		q.Limit = 50
	}
	q.Limit = min(q.Limit, traceLimits.Hits)
	t, terr := s.load(true)
	if terr != nil {
		return nil, terr
	}
	hits := []map[string]any{}
	out := map[string]any{"q": q.Q, "from": q.From, "next": nil, "total": nil, "hits": hits, "cut": false}
	if !t.hasTb {
		out["total"] = 0
		return out, nil
	}
	kinds := map[string]bool{}
	for _, k := range q.Kinds {
		kinds[k] = true
	}
	use := s.usesOf(t)
	rows, err := s.db.q.Query(`SELECT `+traceChunkCols+` FROM trace_chunk WHERE root_id=? AND enc<>'b64' AND bytes IS NOT NULL ORDER BY first_n, id`, s.root)
	if err != nil {
		return nil, traceRefuse("bad_request", "searching: %v", err)
	}
	var chunks []*traceChunk
	for rows.Next() {
		ch, err := scanTraceChunk(rows, true)
		if err != nil {
			rows.Close()
			return nil, traceRefuse("bad_request", "searching: %v", err)
		}
		if len(kinds) == 0 || kinds[ch.kind] {
			chunks = append(chunks, ch)
		}
	}
	rows.Close()
	needle := []rune(q.Q)
	count := 0
	cut := false
	for _, ch := range chunks {
		if ctx.Err() != nil || count >= searchCap {
			cut = true
			break
		}
		text, _ := partText(ch.raw, ch.enc)
		u := utf16.Encode([]rune(text))
		for _, at := range foldIndexes(text, needle) {
			if count >= q.From && len(hits) < q.Limit {
				ns := use.uses[ch.id]
				start := utf16Len(text[:at])
				end := start + utf16Len(string(needle))
				from := max(0, start-traceSnippet/3)
				snip, sAt, _ := utf16Range(string(utf16.Decode(u)), from, traceSnippet)
				hit := map[string]any{"h": hexB(ch.sha), "kind": ch.kind, "offset": start, "end": end, "snippet": snip, "snippetAt": sAt,
					"first": 0, "last": 0, "uses": len(ns)}
				if len(ns) > 0 {
					hit["first"], hit["last"] = ns[0], ns[len(ns)-1]
				}
				hits = append(hits, hit)
			}
			count++
			if count >= searchCap {
				break
			}
		}
	}
	out["hits"] = hits
	if q.From+len(hits) < count {
		out["next"] = q.From + len(hits)
	}
	if !cut && count < searchCap {
		out["total"] = count
	} else {
		out["cut"] = true
	}
	return out, nil
}

// foldIndexes are the byte offsets in text where needle occurs, case
// ignored (simple folding, rune by rune).
func foldIndexes(text string, needle []rune) []int {
	if len(needle) == 0 {
		return nil
	}
	var out []int
	first := unicode.SimpleFold(needle[0])
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		if equalFold(r, needle[0], first) {
			j, k := i, 0
			for k < len(needle) && j < len(text) {
				rr, sz := utf8.DecodeRuneInString(text[j:])
				if !equalFold(rr, needle[k], unicode.SimpleFold(needle[k])) {
					break
				}
				j += sz
				k++
			}
			if k == len(needle) {
				out = append(out, i)
				i = j
				continue
			}
		}
		i += size
	}
	return out
}

func equalFold(r, n, _ rune) bool {
	if r == n {
		return true
	}
	for f := unicode.SimpleFold(n); f != n; f = unicode.SimpleFold(f) {
		if f == r {
			return true
		}
	}
	return false
}
