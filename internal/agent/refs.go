package agent

// PICTURES BY REFERENCE (D416). A picture a call answered with is base64 in
// its event's content, a megabyte or two where the words around it are a few
// hundred bytes. A client that asks for `images=ref` gets such an event with
// the picture named instead — its type, its size in pixels and bytes, and a
// ref — and fetches it apart, small, when it is to be drawn
// (docs/protocol/agents.md §Images a call answered with).
//
// The log and the kept log hold every event whole: this is a second form of
// an event's data, made once per event (evMeta.ref beside the ring) by
// cutting pieces out of its text. Everything else of it stays byte for byte;
// nothing is parsed into Go values and written again, so a 3 MB event costs
// about a millisecond. The text is valid JSON (the log takes nothing else)
// but an agent's otherwise: a value is read as JSON.parse reads it, the last
// of two keys that are the same.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/xbin-dev/xbin/internal/picture"
)

// runMax is the longest run of base64 left in a call's rawInput and
// rawOutput: a file's bytes there are nothing a reader draws.
const runMax = 16 << 10

// MayHaveRefs reports, at a glance, whether e may hold what a reference
// stands for: a call's event with an image item, or a long one.
func MayHaveRefs(e Event) bool {
	return (e.Type == EvToolCall || e.Type == EvToolUpdate) && (len(e.Data) > runMax || bytes.Contains(e.Data, []byte(`"image"`)))
}

// refData is e's data with its pictures by reference and the long runs of
// base64 in rawInput and rawOutput left out; nil when there are none: e is
// sent as it is.
func refData(e Event) json.RawMessage {
	if !MayHaveRefs(e) {
		return nil
	}
	var out []byte
	at := 0
	cut := func(s, end int, with string) {
		out = append(append(out, e.Data[at:s]...), with...)
		at = end
	}
	content := lastField(e.Data, "content")
	members(e.Data, 0, func(key string, s, end int) {
		switch {
		case key == "content" && s == content:
			for i, it := range imageItems(e.Data, s) {
				cut(it.s, it.end, it.byRef(e.Data, e.Seq, i))
			}
		case key == "rawInput" || key == "rawOutput":
			base64Runs(e.Data, s, end, func(s, end, n int) { cut(s, end, "("+strconv.Itoa(n)+" bytes not sent)") })
		}
	})
	if at == 0 {
		return nil
	}
	return append(out, e.Data[at:]...)
}

// RefData is e's data as `images=ref` sends it: e's own when it has nothing
// to leave out.
func RefData(e Event) json.RawMessage {
	if d := refData(e); d != nil {
		return d
	}
	return e.Data
}

// ByRef is evs as `images=ref` sends them (evs itself is not changed).
func ByRef(evs []Event) []Event {
	out := make([]Event, len(evs))
	for i, e := range evs {
		e.Data = RefData(e)
		out[i] = e
	}
	return out
}

// Picture is an image item of a call's content.
type Picture struct {
	picture.Info
	Text []byte // its base64, as the event holds it
}

// imageItem is where an image item lies in an event's data: the item
// itself, and its `data` with its quotes (0, 0: it has none).
type imageItem struct{ s, end, ds, dend int }

// text is the item's base64.
func (it imageItem) text(b []byte) []byte {
	if it.dend == 0 || b[it.ds] != '"' {
		return nil
	}
	t := b[it.ds+1 : it.dend-1]
	if bytes.IndexByte(t, '\\') >= 0 {
		var s string
		if json.Unmarshal(b[it.ds:it.dend], &s) != nil {
			return nil
		}
		return []byte(s)
	}
	return t
}

// byRef is the item as it is sent by reference. Its type and size are what
// its bytes say, never what the agent declared; one that is no picture is
// `other`: a client counts it, and there is nothing to fetch.
func (it imageItem) byRef(b []byte, seq uint64, i int) string {
	t, ok := picture.OfBase64(it.text(b))
	if !ok {
		return `{"type":"image","mimeType":"","other":true}`
	}
	return fmt.Sprintf(`{"type":"image","mimeType":"%s","ref":"%d.%d","bytes":%d,"w":%d,"h":%d}`, t.Mime, seq, i, t.Bytes, t.W, t.H)
}

// imageItems are the image items of the content list that starts at s, in
// order: {type: "content", content: {type: "image", …}}, or bare ones.
func imageItems(b []byte, s int) (out []imageItem) {
	items(b, s, func(s, _ int) {
		if text(b, lastField(b[s:], "type"), s) == "content" {
			c := lastField(b[s:], "content")
			if c < 0 {
				return
			}
			s += c
		}
		if text(b, lastField(b[s:], "type"), s) != "image" {
			return
		}
		it := imageItem{s: s, end: valueEnd(b, s)}
		if d := lastField(b[s:], "data"); d >= 0 {
			it.ds, it.dend = s+d, valueEnd(b, s+d)
		}
		out = append(out, it)
	})
	return out
}

// ErrNoPicture: the event has no such picture.
var ErrNoPicture = errors.New("no such picture")

// PictureOf is picture i of e: the i-th image item of its call's content,
// from 0, as refData numbers them.
func PictureOf(e Event, i int) (Picture, error) {
	if e.Type != EvToolCall && e.Type != EvToolUpdate {
		return Picture{}, ErrNoPicture
	}
	c := lastField(e.Data, "content")
	if c < 0 {
		return Picture{}, ErrNoPicture
	}
	list := imageItems(e.Data, c)
	if i < 0 || i >= len(list) {
		return Picture{}, ErrNoPicture
	}
	p := Picture{Text: list[i].text(e.Data)}
	var ok bool
	if p.Info, ok = picture.OfBase64(p.Text); !ok {
		return Picture{}, ErrNoPicture
	}
	return p, nil
}

// ParseRef reads a picture's ref, "<seq>.<i>".
func ParseRef(ref string) (seq uint64, i int, ok bool) {
	a, b, _ := strings.Cut(ref, ".")
	seq, err := strconv.ParseUint(a, 10, 64)
	n, err2 := strconv.ParseUint(b, 10, 31)
	return seq, int(n), err == nil && err2 == nil && seq > 0
}

// sentLen is what an event weighs in an answer: its line of JSON, the comma
// after it included.
func sentLen(e Event, data json.RawMessage) int {
	n := len(`{"seq":,"ts":,"type":""},`) + digits(e.Seq) + digits(uint64(max(e.TS, 0))) + len(e.Type)
	if len(data) > 0 {
		n += len(`,"data":`) + len(data)
	}
	return n
}

func digits(n uint64) int {
	d := 1
	for ; n >= 10; n /= 10 {
		d++
	}
	return d
}

// ---- JSON as text -------------------------------------------------------
//
// All of these read valid JSON and take indexes into it; what is no value of
// the kind asked for has no members, no items and no text.

// space is the index of the first byte of b at or after i that is no white
// space.
func space(b []byte, i int) int {
	for i < len(b) && (b[i] == ' ' || b[i] == '\n' || b[i] == '\t' || b[i] == '\r') {
		i++
	}
	return i
}

// valueEnd is the index after the value that starts at i.
func valueEnd(b []byte, i int) int {
	depth := 0
	for i < len(b) {
		switch b[i] {
		case '"':
			i = stringEnd(b, i)
			if depth == 0 {
				return i
			}
			continue
		case '{', '[':
			depth++
		case '}', ']':
			if depth--; depth <= 0 {
				return i + depth + 1 // (a scalar's end, right before its parent's)
			}
		case ',', ' ', '\n', '\t', '\r':
			if depth == 0 {
				return i
			}
		}
		i++
	}
	return len(b)
}

// stringEnd is the index after the string that starts at i.
func stringEnd(b []byte, i int) int {
	for j := i + 1; ; {
		k := bytes.IndexByte(b[j:], '"')
		if k < 0 {
			return len(b)
		}
		j += k
		n := j
		for n > i+1 && b[n-1] == '\\' {
			n--
		}
		j++
		if (j-1-n)%2 == 0 {
			return j
		}
	}
}

// members calls f for each member of the object at i: its key, and where its
// value starts and ends.
func members(b []byte, i int, f func(key string, s, end int)) {
	i = space(b, i)
	if i >= len(b) || b[i] != '{' {
		return
	}
	for i++; ; i++ {
		i = space(b, i)
		if i >= len(b) || b[i] != '"' {
			return
		}
		k := i
		i = stringEnd(b, i)
		key := text(b, k, 0)
		i = space(b, space(b, i)+1) // the colon
		end := valueEnd(b, min(i, len(b)))
		f(key, i, end)
		i = space(b, end)
		if i >= len(b) || b[i] != ',' {
			return
		}
	}
}

// items calls f for each item of the list at i.
func items(b []byte, i int, f func(s, end int)) {
	i = space(b, i)
	if i >= len(b) || b[i] != '[' {
		return
	}
	for i++; ; i++ {
		i = space(b, i)
		if i >= len(b) || b[i] == ']' {
			return
		}
		end := valueEnd(b, i)
		f(i, end)
		i = space(b, end)
		if i >= len(b) || b[i] != ',' {
			return
		}
	}
}

// lastField is where the value of b's member key starts, the last one of
// that name; -1: none.
func lastField(b []byte, key string) int {
	at := -1
	members(b, 0, func(k string, s, _ int) {
		if k == key {
			at = s
		}
	})
	return at
}

// text is the string at from+i, unescaped; "" when i is negative or there is
// no string.
func text(b []byte, i, from int) string {
	if i < 0 || from+i >= len(b) || b[from+i] != '"' {
		return ""
	}
	raw := b[from+i : stringEnd(b, from+i)]
	if bytes.IndexByte(raw, '\\') < 0 {
		return string(raw[1 : len(raw)-1])
	}
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

// base64Runs calls f for each run of base64 longer than runMax in the
// strings of the value from s to end: where it lies, and its length in
// characters (a "/" may be written `\/`).
func base64Runs(b []byte, s, end int, f func(s, end, n int)) {
	for i := s; i < end; {
		k := bytes.IndexByte(b[i:end], '"')
		if k < 0 {
			return
		}
		i += k
		to := stringEnd(b, i)
		if to-i > runMax {
			stringRuns(b, i+1, to-1, f)
		}
		i = to
	}
}

func stringRuns(b []byte, i, end int, f func(s, end, n int)) {
	s, n := i, 0
	flush := func(at int) {
		if n > runMax {
			for pad := 0; pad < 2 && at < end && b[at] == '='; pad++ {
				at, n = at+1, n+1
			}
			f(s, at, n)
		}
	}
	for i < end {
		switch c := b[i]; {
		case base64Char[c]:
			i, n = i+1, n+1
			continue
		case c == '\\' && b[i+1] == '/':
			i, n = i+2, n+1
			continue
		case c == '\\':
			flush(i)
			if i += 2; b[i-1] == 'u' { // its digits are the escape's
				i += 4
			}
		default:
			flush(i)
			i++
		}
		s, n = i, 0
	}
	flush(end)
}

var base64Char = func() (t [256]bool) {
	for _, c := range "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/" {
		t[c] = true
	}
	return t
}()
