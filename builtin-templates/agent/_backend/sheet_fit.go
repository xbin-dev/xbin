// sheet_fit.go — how wide a sheet's columns are and how tall its rows (D442):
// as the file says, and as what they hold needs where it doesn't say.
//
// A text that has no room is cut, and shows that it is. A number never is:
// what is left of 1250000.5 may be 12500. So every number of a column is
// measured as it is shown. The file may hold it in 17 digits and show two, or
// in seven and show ten.
package main

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	fitMin   = 40 // a fitted column, in Excel's pixels (a digit is 7 wide)
	fitMax   = 320
	numMax   = 2 * fitMax // for a number: a total in large type
	fitPad   = 14         // what a cell has beside its text: the space at its sides, its line
	fitWrap  = 36 * 7
	fitLines = 12 // of a wrapped text, the most a row makes room for
	rowFont  = 11 // points, of a row of the usual height
	// what is spent on writing numbers out to measure them, in parts of their
	// formats: enough for a sheet full of dates with a time. A format of 250
	// parts on a million numbers would take a quarter of a minute.
	fitWork     = 20_000_000
	generalWork = 10 // of a number without a format
)

// glyphs is how wide the letters are in the page's font (Atkinson Hyperlegible
// Next, whose bold is wider), where a digit is 7.
var glyphs = func() (g [utf8.RuneSelf]uint8) {
	for c := range g {
		switch {
		case strings.IndexByte("mwMW%@#&", byte(c)) >= 0:
			g[c] = 11
		case strings.IndexByte(" .,:;'\"!|()[]{}/-ijlrtfI", byte(c)) >= 0:
			g[c] = 5
		case c >= 'A' && c <= 'Z':
			g[c] = 8
		default:
			g[c] = 7
		}
	}
	return g
}()

// textRoom is how wide a text is, its longest line, with its indent. In a
// number nothing counts for less than a digit: what looks whether it fits may
// go by its length.
func textRoom(s string, look *cellLook, number bool) int {
	size := 1.0
	if look.Size > 0 { // (sheet-view.js look)
		size = min(2.6, max(0.7, look.Size/rowFont))
	}
	most, line, limit := 0, 0, fitMax
	if number {
		limit = numMax
	}
	for _, r := range s {
		w := 7
		switch {
		case r == '\n':
			line = 0
			continue
		case r < utf8.RuneSelf:
			w = int(glyphs[r])
		case r >= 0x1100 && (r < 0x2000 || r >= 0x2100), strings.ContainsRune("—‰½¼¾", r): // Chinese, №, arrows, emoji
			w = 11
		case r >= 0x370 && r < 0x1100: // Greek, Cyrillic and others the font doesn't have
			w = 8
		}
		if number {
			w = max(w, 7)
		}
		if line += w; line > most {
			if most = line; float64(most)*size > float64(limit) { // (a longer one gets no more)
				break
			}
		}
	}
	return int(math.Ceil(float64(most)*size)) + 9*look.Indent
}

// colFit is what a column needs.
type colFit struct {
	text, number int
	seen         []numSeen
}

// numSeen is which numbers of a style a column has room for: with a steady
// format all between these.
type numSeen struct {
	s        int32
	low, top float64
	zero     bool
}

// addNumber makes room for a number. Most are no wider than one before them,
// and there may be a million: those aren't written out to be measured. work is
// what is left to spend on the others; after it a column gets all the room
// there is.
func (f *colFit) addNumber(l *sheetLooks, c viewCell, work *int) {
	k := l.of(int(c.s))
	if k.num == nil && k.out.Size == 0 && k.out.Indent == 0 && (len(c.v)+1)*7 <= f.number && strings.IndexAny(c.v, "eE") < 0 {
		return // (without a format it shows no more digits than the file has)
	}
	if k.num != nil && k.num.steady {
		v, _ := strconv.ParseFloat(c.v, 64)
		i := slices.IndexFunc(f.seen, func(n numSeen) bool { return n.s == c.s })
		switch {
		case i < 0 && len(f.seen) < 16:
			f.seen = append(f.seen, numSeen{s: c.s, low: min(v, 0), top: max(v, 0), zero: v == 0})
		case i < 0:
		case v > 0 && v <= f.seen[i].top, v < 0 && v >= f.seen[i].low, v == 0 && f.seen[i].zero:
			return
		default:
			n := &f.seen[i]
			n.low, n.top, n.zero = min(n.low, v), max(n.top, v), n.zero || v == 0
		}
	}
	if k.num == nil {
		*work -= generalWork
	} else {
		*work -= k.num.work
	}
	if *work < 0 {
		f.number = numMax
		return
	}
	text, _ := l.text(c)
	f.number = max(f.number, textRoom(text, &k.out, true))
}

// fit gives the columns nobody gave a width one that shows what they hold (a
// text up to fitMax), and widens the others where a number would be cut off,
// which Excel shows as ####. A row of one text is a title: it runs over the
// columns beside it and counts for none. A row whose height the file doesn't
// say has room for its largest letters and the lines its wrapped texts take.
func (b *viewBook) fit(d *sheetData) {
	if d.fitted {
		return
	}
	d.fitted, d.given = true, d.Widths
	fits, work := make([]colFit, d.Cols+1), fitWork
	merged := map[[2]int]rect{}
	for _, m := range d.Merges {
		merged[[2]int{m[0], m[1]}] = m
	}
	for i := range d.rows {
		row := &d.rows[i]
		cells := d.cellsOf(row)
		filled := 0
		for _, c := range cells {
			if c.v != "" || c.f > 0 {
				filled++
			}
		}
		for _, c := range cells {
			if c.v == "" || int(c.c) > d.Cols {
				continue
			}
			if m := merged[[2]int{int(c.c), int(row.r)}]; m[0] != m[2] { // (it has the room of several columns)
				continue
			}
			f := &fits[c.c]
			if c.kind == cellNumber {
				f.addNumber(b.looks, c, &work)
				continue
			}
			switch look := &b.looks.of(int(c.s)).out; {
			case look.Wrap:
				f.text = max(f.text, min(textRoom(c.v, look, false), fitWrap))
			case filled > 1 || c.kind != cellText:
				f.text = max(f.text, textRoom(c.v, look, c.kind != cellText))
			}
		}
	}
	width := make([]int, d.Cols+1)
	for _, w := range d.Widths {
		for c := w[0]; c <= min(w[1], d.Cols); c++ {
			width[c] = w[2]
			if w[2] == 0 {
				width[c] = -1
			}
		}
	}
	d.Widths = nil
	for c := 1; c <= d.Cols; c++ {
		f := &fits[c]
		switch w := width[c]; {
		case w < 0:
			width[c] = 0
		case w == 0 && f.number == 0 && f.text == 0:
			width[c] = d.Width
		case w == 0:
			width[c] = max(fitMin, min(fitMax, f.text+fitPad), min(numMax, f.number+fitPad))
		case f.number > 0:
			width[c] = max(w, min(numMax, f.number+fitPad))
		}
		if width[c] != d.Width {
			d.Widths = addSpan(d.Widths, c, width[c])
		}
	}
	next := 1
	d.Heights = nil
	for i := range d.rows {
		row := &d.rows[i]
		r, h := int(row.r), int(row.h)
		if r > d.Rows {
			break
		}
		if h < 0 {
			h = d.Height
			for _, c := range d.cellsOf(row) {
				if c.v == "" || int(c.c) > d.Cols {
					continue
				}
				look := &b.looks.of(int(c.s)).out
				if look.Size > rowFont+1 {
					h = max(h, int(look.Size*4/3*1.3))
				}
				if _, m := merged[[2]int{int(c.c), r}]; look.Wrap && !m {
					h = max(h, 20*wrapped(c.v, max(1, (width[c.c]-8)/7)))
				}
			}
		}
		if d.noRows && r > next {
			d.Heights = append(d.Heights, span{next, r - 1, 0})
		}
		if next = r + 1; h != d.Height {
			d.Heights = addSpan(d.Heights, r, h)
		}
	}
	if d.noRows && next <= d.Rows {
		d.Heights = append(d.Heights, span{next, d.Rows, 0})
	}
	if len(d.Heights) > 4000 { // (each row its own: only which are hidden)
		d.Heights = slices.DeleteFunc(d.Heights, func(h span) bool { return h[2] != 0 })
		d.Heights = d.Heights[:min(len(d.Heights), 4000)]
	}
}

// addSpan adds one more row or column to spans in order.
func addSpan(l []span, at, v int) []span {
	if k := len(l) - 1; k >= 0 && l[k][1] == at-1 && l[k][2] == v {
		l[k][1] = at
		return l
	}
	return append(l, span{at, at, v})
}

// wrapped is about how many lines a text takes in a cell this many characters
// wide, up to fitLines.
func wrapped(s string, wide int) (n int) {
	s = s[:min(len(s), (fitLines+1)*(wide+1)*utf8.UTFMax)] // (there is no room for more)
	for more := true; more && n < fitLines; {
		var l string
		l, s, more = strings.Cut(s, "\n")
		n += 1 + max(0, utf8.RuneCountInString(l)-1)/wide
	}
	return min(n, fitLines)
}
