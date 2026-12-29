// sheet_sieve.go — the rows of a sheet that nobody asked for, taken out of its
// XML before it is decoded (sheet_past.go). encoding/xml makes something of
// every tag; of a row that is only counted nothing is needed but how far it
// goes. A sheet of 480 MB is gone through in 3 seconds so, and in 11 without.
//
// Only a row written as programs write one is taken out: numbered, each cell a
// value, a formula or a plain text. Whatever is odd, or has something that
// other rows need, is passed on as it stands, and is the reader's to decide
// (sheetReader). So what comes of a sheet is the same without the sieve, and
// the tests hold the one against the other.
package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
)

const sieveRoom = 1 << 20 // bytes of one row: 16,384 cells

// rowSieve passes a sheet's XML on without the rows outside only, as far as it
// can do without them.
type rowSieve struct {
	ctx   context.Context
	in    io.Reader
	only  rect
	texts []string // the shared ones: a cell with an empty one says nothing

	rows, cols int // the last row, and the last column, that says something in what was taken out

	room []byte
	r, w int // room[r:w] was read, and is still to be looked at or passed on
	err  error

	pre   []byte // what the tags' names begin with: "x:"
	start []byte // of a row: "<x:row"
	end   []byte // "</x:row>"
	among bool   // the rows have begun
	done  bool   // all that comes is passed on
	gone  int    // the last row that was taken out since one was passed on (0: none was)
	say   []byte // to be passed on first
	pass  int    // and then so much of the room
}

func (s *rowSieve) Read(p []byte) (int, error) {
	for len(s.say) == 0 && s.pass == 0 {
		switch {
		case !s.among && !s.done:
			s.begin()
		case !s.done:
			s.row()
		case s.r < s.w || s.more():
			s.pass = s.w - s.r
		default:
			return 0, s.err
		}
	}
	if len(s.say) > 0 {
		n := copy(p, s.say)
		s.say = s.say[n:]
		return n, nil
	}
	n := copy(p, s.room[s.r:s.r+s.pass])
	s.r, s.pass = s.r+n, s.pass-n
	return n, nil
}

// more reads on; false: there is no more, or no room for it.
func (s *rowSieve) more() bool {
	if s.err == nil {
		s.err = s.ctx.Err() // (a sheet of a million rows is gone through in one call of Read)
	}
	if s.err != nil || s.w-s.r == sieveRoom {
		return false
	}
	if s.room == nil {
		s.room = make([]byte, sieveRoom)
	}
	if s.r > 0 {
		s.r, s.w = 0, copy(s.room, s.room[s.r:s.w])
	}
	n, err := s.in.Read(s.room[s.w:])
	s.w, s.err = s.w+n, err
	return n > 0 || err == nil
}

// begin passes on what comes before the rows, and the tag they stand in.
func (s *rowSieve) begin() {
	b := s.room[s.r:s.w]
	at := bytes.Index(b, []byte("sheetData"))
	end := -1
	if at > 0 {
		end = bytes.IndexByte(b[at:], '>')
	}
	if end < 0 {
		s.done = !s.more()
		return
	}
	open := bytes.LastIndexByte(b[:at], '<')
	s.pre = bytes.Clone(b[open+1 : at])
	s.start, s.end = fmt.Appendf(nil, "<%srow", s.pre), fmt.Appendf(nil, "</%srow>", s.pre)
	tag := b[at+len("sheetData") : at+end]
	s.among = open >= 0 && (len(s.pre) == 0 || len(s.pre) < 32 && s.pre[len(s.pre)-1] == ':') && (len(tag) == 0 || isBlank(tag[0]) && tag[len(tag)-1] != '/')
	s.done, s.pass = !s.among, at+end+1
}

// row takes the next row out, or passes it on.
func (s *rowSieve) row() {
	at := s.r
	for at < s.w && isBlank(s.room[at]) {
		at++
	}
	b, end := s.room[at:s.w], 0
	if n := len(s.start); bytes.HasPrefix(b, s.start) && len(b) > n && (isBlank(b[n]) || b[n] == '>') {
		if i := bytes.IndexByte(b, '>'); i > 0 && b[i-1] == '/' { // <row r="7"/>
			end = i + 1
		} else if i = bytes.Index(b, s.end); i > 0 {
			end = i + len(s.end)
		}
	}
	switch {
	case end > 0:
		n, col, ok := s.known(b[:end])
		if ok && (n < s.only[1] || n > s.only[3]) {
			if col > 0 {
				s.rows, s.cols = max(s.rows, n), max(s.cols, col)
			}
			s.r, s.gone = at+end, n
			return
		}
		s.pass = at + end - s.r
		// (a comment may go on into the rows after this one, and the rows end in it)
		s.done = !ok && (bytes.Contains(b[:end], []byte("<!")) || bytes.Contains(b[:end], []byte("<?")) || bytes.Contains(b[:end], []byte("sheetData")))
	case s.more():
		return
	default:
		s.done = true // (the end of the rows, or something that isn't known here)
	}
	if s.gone > 0 { // (a row need not say its number: it is the one after the last)
		s.say, s.gone = fmt.Appendf(nil, `<row r="%d"/>`, s.gone), 0
	}
}

// known reads a row: its number, and its last column that says something. !ok:
// it has something that isn't counted here.
func (s *rowSieve) known(b []byte) (n, last int, ok bool) {
	t := sieveTags{b: b, pre: s.pre}
	is := t.next()
	num := t.attr("r")
	if n = sieveNumber(num); string(t.name) != "row" || is == tagOdd || n == 0 || n > 1<<20 {
		return 0, 0, false
	}
	for col := 0; is != tagEmpty; {
		if is = t.next(); is == tagCloses && string(t.name) == "row" {
			break
		}
		if string(t.name) != "c" || is != tagOpens && is != tagEmpty {
			return 0, 0, false
		}
		if col++; t.attr("r") != nil {
			col = sieveColumn(t.attr("r"), num)
		}
		if col == 0 || col > 1<<14 {
			return 0, 0, false
		}
		if is == tagEmpty {
			is = tagOpens
			continue
		}
		says, sure := s.cell(&t, string(t.attr("t")))
		if !sure {
			return 0, 0, false
		}
		if says {
			last = max(last, col)
		}
	}
	return n, last, len(t.b) == 0
}

// cell goes through what is in a cell of type kind, to its end.
func (s *rowSieve) cell(t *sieveTags, kind string) (says, sure bool) {
	switch kind {
	case "", "n", "s", "str", "inlineStr", "b", "e", "d":
	default: // (one that is another kind once it is read: &#115;)
		return false, false
	}
	for valued := false; ; {
		is := t.next()
		if is == tagCloses {
			return says, string(t.name) == "c"
		}
		if is == tagOdd {
			return false, false
		}
		switch string(t.name) {
		case "v":
			if valued || kind == "inlineStr" {
				return false, false
			}
			valued = true
			text, ok := t.text(is, "v")
			switch {
			case !ok, len(text) == 0 && kind == "b": // (which is FALSE)
				return false, false
			case len(text) == 0:
			case mayVanish(text), kind == "e" && text[0] != '#':
				return false, false
			case kind == "s":
				i := sieveNumber(text)
				if i == 0 && string(text) != "0" || i >= len(s.texts) {
					return false, false
				}
				says = says || s.texts[i] != ""
			default:
				says = true
			}
		case "f":
			if t.attr("ref") != nil { // (it is other cells' too)
				return false, false
			}
			if _, ok := t.text(is, "f"); !ok {
				return false, false
			}
			says = true
		case "is":
			if kind != "inlineStr" || is != tagOpens || t.next() != tagOpens || string(t.name) != "t" {
				return false, false
			}
			text, ok := t.text(tagOpens, "t")
			if !ok || len(text) == 0 || mayVanish(text) || t.next() != tagCloses || string(t.name) != "is" {
				return false, false
			}
			says = true
		default:
			return false, false
		}
	}
}

// What a tag is.
const (
	tagOdd    byte = iota // not written as it should be, or there is a text before it where none belongs
	tagOpens              // <c>
	tagEmpty              // <c/>
	tagCloses             // </c>
)

// sieveTags goes through the tags of a row.
type sieveTags struct {
	b, pre []byte
	name   []byte // of the last tag, without what all have before it
	attrs  [][2][]byte
	room   [8][2][]byte
}

// next is the next tag, after nothing but blanks.
func (t *sieveTags) next() (is byte) {
	for len(t.b) > 0 && isBlank(t.b[0]) {
		t.b = t.b[1:]
	}
	t.name, t.attrs = nil, t.room[:0]
	end := bytes.IndexByte(t.b, '>')
	if end < 2 || t.b[0] != '<' {
		return tagOdd
	}
	tag := t.b[1:end]
	t.b = t.b[end+1:]
	if bytes.IndexByte(tag, '<') >= 0 {
		return tagOdd
	}
	is = tagOpens
	if tag[0] == '/' {
		is, tag = tagCloses, tag[1:]
	} else if tag[len(tag)-1] == '/' {
		is, tag = tagEmpty, tag[:len(tag)-1]
	}
	if !bytes.HasPrefix(tag, t.pre) {
		return tagOdd
	}
	tag = tag[len(t.pre):]
	i := 0
	for i < len(tag) && !isBlank(tag[i]) {
		i++
	}
	name := tag[:i]
	for tag = tag[i:]; ; {
		n := len(tag)
		for len(tag) > 0 && isBlank(tag[0]) {
			tag = tag[1:]
		}
		if len(tag) == 0 {
			t.name = name
			return is
		}
		eq := bytes.IndexByte(tag, '=')
		if n == len(tag) || is == tagCloses || eq < 1 || eq+1 == len(tag) || tag[eq+1] != '"' {
			return tagOdd
		}
		key, colon := tag[:eq], -1
		for i, c := range key {
			if c == ':' && i > 0 {
				colon = i
			} else if c|0x20 < 'a' || c|0x20 > 'z' {
				if i == colon+1 || c < '0' || c > '9' {
					return tagOdd // (or a name that is rarely seen)
				}
			}
		}
		to := bytes.IndexByte(tag[eq+2:], '"')
		if to < 0 { // (a > in its value)
			return tagOdd
		}
		if colon < 0 {
			t.attrs = append(t.attrs, [2][]byte{key, tag[eq+2 : eq+2+to]})
		} else if key = key[colon+1:]; len(key) == 0 || string(key) == "r" || string(key) == "t" || string(key) == "ref" {
			return tagOdd // (somebody else's r, which the reader takes for the cell's)
		}
		tag = tag[eq+2+to+1:]
	}
}

// attr is an attribute of the last tag (nil: it has none).
func (t *sieveTags) attr(name string) []byte {
	for _, a := range t.attrs {
		if string(a[0]) == name {
			return a[1]
		}
	}
	return nil
}

// text is what stands in the element whose first tag was the last one.
func (t *sieveTags) text(is byte, name string) (text []byte, ok bool) {
	if is == tagEmpty {
		return nil, true
	}
	i := bytes.IndexByte(t.b, '<')
	if is != tagOpens || i < 0 {
		return nil, false
	}
	text, t.b = t.b[:i], t.b[i:]
	return text, bytes.IndexByte(text, '>') < 0 && t.next() == tagCloses && string(t.name) == name
}

// mayVanish: there may be nothing left of a text once what XML has no place
// for is left out (xmlStream), or the blanks around it.
func mayVanish(text []byte) bool { return text[0] <= ' ' || text[0] == '&' || text[0] == 0xEF }

func isBlank(c byte) bool { return c == ' ' || c == '\n' || c == '\r' || c == '\t' }

// sieveNumber reads a number written as programs write one (0: it is another,
// or that).
func sieveNumber(b []byte) (n int) {
	if len(b) == 0 || len(b) > 9 || b[0] == '0' {
		return 0
	}
	for _, c := range b {
		if c < '0' || c > '9' {
			return 0
		}
		n = 10*n + int(c-'0')
	}
	return n
}

// sieveColumn is the column of a cell that says it is in this row (0: it says
// another).
func sieveColumn(ref, row []byte) (c int) {
	i := 0
	for ; i < len(ref) && i < 3 && ref[i] >= 'A' && ref[i] <= 'Z'; i++ {
		c = 26*c + int(ref[i]-'A') + 1
	}
	if !bytes.Equal(ref[i:], row) {
		return 0
	}
	return c
}
