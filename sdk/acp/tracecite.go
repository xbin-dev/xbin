package acp

// tracecite.go — the citation check of the agent trace (D356,
// docs/protocol/trace.md §Citation checks, normative): an analysis's words
// are shown only where they point at words that were really in front of
// the model. Every implementation keeps the same rules and passes the same
// cases (testdata/trace/cites.json; the kit's is
// /vendor/trace/model/cite.js):
//
//  1. Whitespace is U+0009–U+000D, U+0020, U+0085, U+00A0, U+1680,
//     U+2000–U+200A, U+2028, U+2029, U+202F, U+205F, U+3000 and U+FEFF; to
//     normalise is to make each run of it one space and drop a space at
//     either end. Nothing else is normalised.
//  2. The range: when 0 ≤ start < end, it holds whole characters within
//     the part's text, and the normalised text there equals the normalised
//     quote, the citation is verified as it stands.
//  3. The part: otherwise the quote's words are looked for in the part, in
//     order, one or more whitespace characters between each two; every
//     beginning counts, overlapping ones too. Exactly one: moved there
//     (fixed). More than one: rejected.
//  4. The request: none in the part (or no such part), the same search over
//     every other part of the request; exactly one occurrence in all of
//     them: moved there. More than one, or none: rejected. A quote is never
//     found across two parts.
//  5. A quote of nothing but whitespace is rejected.
//  6. A moved range drops bytes; one verified as it stands keeps them.
//
// Offsets are UTF-16 code units. A part is read in ranges only, through a
// TracePartReader: a part of megabytes costs a few reads, never a copy.

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf16"
)

// TraceCite is a citation: a range of a part's text, the words quoted from
// it, and what the check made of it (the protocol's Cite).
type TraceCite struct {
	Part  string  `json:"part"`
	Start int     `json:"start"`
	End   int     `json:"end"`
	Quote string  `json:"quote"`
	Bytes *[2]int `json:"bytes,omitempty"`
	OK    bool    `json:"ok"`
	Fixed bool    `json:"fixed,omitempty"`
	Why   string  `json:"why,omitempty"`
}

// Why a citation is rejected: the words every host uses.
const (
	TraceWhyEmpty        = "the quote is empty"
	TraceWhyTwicePart    = "the quote occurs more than once in the part: give the range of the one you mean"
	TraceWhyTwiceRequest = "the quote occurs more than once in the request: name the part and the range of the one you mean"
	TraceWhyNowhere      = "the quote occurs nowhere in the part or in the request"
	TraceWhyNowherePart  = "the quote occurs nowhere in the part"
)

// TraceCiteWindow is the UTF-16 units a check reads at a time (the
// protocol's LIMITS.partText).
const TraceCiteWindow = 65536

// TracePartRange is a range of a part's text as a ranged read served it:
// Text from Offset to End, of a text Units long. A read never splits a
// character: a range that would is moved back by one unit (Offset or End).
type TracePartRange struct {
	Text   string
	Offset int
	End    int
	Units  int
}

// TracePartReader reads part h's text from offset for at most limit UTF-16
// units: nil (and no error) when the source holds no such part or it has
// no text (an image). An error is the read's failure, not the citation's.
type TracePartReader func(ctx context.Context, h string, offset, limit int) (*TracePartRange, error)

// traceWS reports whether u is a whitespace unit of rule 1 (all of them
// are in the Basic Multilingual Plane: one unit each).
func traceWS(u uint16) bool {
	switch {
	case u >= 0x09 && u <= 0x0d, u == 0x20, u == 0x85, u == 0xa0, u == 0x1680,
		u >= 0x2000 && u <= 0x200a, u == 0x2028, u == 0x2029, u == 0x202f, u == 0x205f, u == 0x3000, u == 0xfeff:
		return true
	}
	return false
}

// NormTraceWS is s with each run of whitespace one space and no space at
// either end (rule 1).
func NormTraceWS(s string) string {
	u := utf16.Encode([]rune(s))
	out := make([]uint16, 0, len(u))
	space := false
	for _, c := range u {
		if traceWS(c) {
			space = true
			continue
		}
		if space && len(out) > 0 {
			out = append(out, ' ')
		}
		space = false
		out = append(out, c)
	}
	return string(utf16.Decode(out))
}

// u16 is s as UTF-16 units.
func u16(s string) []uint16 { return utf16.Encode([]rune(s)) }

// textAt is part h's text at [start, end), read range by range; nil when
// the part is unknown or the range does not hold whole characters within
// it.
func textAt(ctx context.Context, read TracePartReader, h string, start, end, window int) ([]uint16, error) {
	var out []uint16
	at := start
	for at < end {
		r, err := read(ctx, h, at, min(window, end-at))
		if err != nil || r == nil {
			return nil, err
		}
		if r.Offset != at || r.End <= at { // began inside a character, or past the end
			return nil, nil
		}
		out = append(out, u16(r.Text)...)
		at = r.End
		if at < end && at >= r.Units {
			return nil, nil
		}
	}
	return out, nil
}

// quoteHits is where a quote's words occur in a part: how many beginnings
// (stopping at the second) and the first's range; nil when the part is
// unknown.
type quoteHits struct {
	count      int
	start, end int
}

// findQuote looks for words in part h, in order with whitespace between
// them, reading it a window at a time (rule 3).
func findQuote(ctx context.Context, read TracePartReader, h string, words [][]uint16, window int) (*quoteHits, error) {
	w0 := words[0]
	var buf []uint16
	base, offset, from := 0, 0, 0
	done := false
	hits := &quoteHits{}
	more := func() int { // past the text read so far: undecided until it is all read
		if done {
			return -1
		}
		return -2
	}
	// the end of a match at i: -1 none, -2 needs more text
	matchAt := func(i int) int {
		p := i
		for k, w := range words {
			if k > 0 {
				if p >= len(buf) {
					return more()
				}
				if !traceWS(buf[p]) {
					return -1
				}
				for p < len(buf) && traceWS(buf[p]) {
					p++
				}
				if p >= len(buf) {
					return more()
				}
			}
			left := len(buf) - p
			if left < len(w) {
				if !done && equal16(buf[p:], w[:left]) {
					return -2
				}
				return -1
			}
			if !equal16(buf[p:p+len(w)], w) {
				return -1
			}
			p += len(w)
		}
		return p
	}
	for {
		if !done {
			r, err := read(ctx, h, offset, window)
			if err != nil {
				return nil, err
			}
			if r == nil {
				if offset == 0 {
					return nil, nil
				}
				return hits, nil
			}
			buf = append(buf, u16(r.Text)...)
			done = r.End >= r.Units || r.End <= offset
			offset = r.End
		}
		keep := -1
		for i := index16(buf, w0, from); i >= 0; i = index16(buf, w0, i+1) {
			e := matchAt(i)
			if e == -2 {
				keep = i
				break
			}
			if e >= 0 {
				hits.count++
				if hits.count == 1 {
					hits.start, hits.end = base+i, base+e
				}
				if hits.count >= 2 {
					return hits, nil
				}
			}
		}
		if done {
			return hits, nil
		}
		// keep what a match may still start in: from the first undecided start, else the tail a first word could begin in
		cut := keep
		if cut < 0 {
			cut = max(0, len(buf)-len(w0)+1)
		}
		buf = append([]uint16(nil), buf[cut:]...)
		base += cut
		from = 0
	}
}

func equal16(a, b []uint16) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// index16 is the first index ≥ from where w begins in s, -1 none.
func index16(s, w []uint16, from int) int {
	for i := from; i+len(w) <= len(s); i++ {
		if s[i] == w[0] && equal16(s[i:i+len(w)], w) {
			return i
		}
	}
	return -1
}

// CheckTraceCite checks one citation against part c.Part and, when the
// quote is not there, the other parts of request (the request the citation
// is about, its part hashes in order; none: the part alone). It answers a
// new cite: OK, and Fixed with the range (and part) moved, or Why it was
// rejected. window is the units read at a time (0: TraceCiteWindow). An
// error is a read's failure: the citation is neither verified nor rejected.
func CheckTraceCite(ctx context.Context, c TraceCite, read TracePartReader, request []string, window int) (TraceCite, error) {
	if window <= 0 {
		window = TraceCiteWindow
	}
	out := TraceCite{Part: c.Part, Start: c.Start, End: c.End, Quote: c.Quote, Bytes: c.Bytes}
	norm := NormTraceWS(c.Quote)
	if norm == "" {
		out.Why = TraceWhyEmpty
		return out, nil
	}
	var words [][]uint16
	for _, w := range strings.Split(norm, " ") {
		words = append(words, u16(w))
	}
	// 1. the range as given
	if c.Start >= 0 && c.End > c.Start {
		at, err := textAt(ctx, read, c.Part, c.Start, c.End, window)
		if err != nil {
			return out, err
		}
		if at != nil && NormTraceWS(string(utf16.Decode(at))) == norm {
			out.OK = true
			return out, nil
		}
	}
	moved := func(part string, start, end int) TraceCite {
		return TraceCite{Part: part, Start: start, End: end, Quote: c.Quote, OK: true, Fixed: true}
	}
	// 2. the part
	in, err := findQuote(ctx, read, c.Part, words, window)
	if err != nil {
		return out, err
	}
	if in != nil && in.count == 1 {
		return moved(c.Part, in.start, in.end), nil
	}
	if in != nil && in.count > 1 {
		out.Why = TraceWhyTwicePart
		return out, nil
	}
	// 3. the whole request
	if len(request) == 0 {
		out.Why = TraceWhyNowherePart
		return out, nil
	}
	seen := map[string]bool{c.Part: true}
	n := 0
	var hit TraceCite
	for _, h := range request {
		if h == "" || seen[h] {
			continue
		}
		seen[h] = true
		f, err := findQuote(ctx, read, h, words, window)
		if err != nil {
			return out, err
		}
		if f == nil || f.count == 0 {
			continue
		}
		n += f.count
		if n > 1 {
			out.Why = TraceWhyTwiceRequest
			return out, nil
		}
		hit = moved(h, f.start, f.end)
	}
	if n == 1 {
		return hit, nil
	}
	out.Why = TraceWhyNowhere
	return out, nil
}

// TraceRepairItem is one rejected citation as the analyst's repair round
// names it: where it is (claims[2].cites[0]) and why.
type TraceRepairItem struct {
	Where string
	Cite  TraceCite
}

// TraceRepairText is what the analyst reads in its one repair round (the
// kit's repairText, word for word); "" when nothing was rejected.
func TraceRepairText(items []TraceRepairItem) string {
	if len(items) == 0 {
		return ""
	}
	var b strings.Builder
	if len(items) == 1 {
		b.WriteString("One citation")
	} else {
		fmt.Fprintf(&b, "%d citations", len(items))
	}
	b.WriteString(" could not be verified against the request. For each, quote the request's words exactly, with the part's hash and the range of its text in UTF-16 units — or drop it. " +
		"A claim left with no verified citation is shown as \"not supported by the request\"; this is your one round to repair them.")
	for _, it := range items {
		c := it.Cite
		fmt.Fprintf(&b, "\n- %s: part %s, range [%d, %d), quote %s: %s.", it.Where, c.Part, c.Start, c.End, jsQuote(c.Quote), c.Why)
	}
	return b.String()
}

// jsQuote is s as JavaScript's JSON.stringify writes it (no HTML escaping),
// so the repair text is the same in every implementation.
func jsQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		default:
			if r < 0x20 {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}
