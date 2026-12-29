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
	"unicode"
)

const (
	fitMin   = 40 // a fitted column, in Excel's pixels (a digit is 7 wide)
	fitMax   = 320
	numMax   = 2 * fitMax // for a number: a total in large type
	fitPad   = 14         // what a cell has beside its text: the space at its sides, its line
	fitWrap  = 36 * 7
	fitLines = 15 // of a wrapped text, the most a row makes room for
	rowFont  = 11 // points, of a row of the usual height
	// the page's own (sheet-css.js), in its pixels, of which a row has rowScale
	// for one of Excel's
	rowScale  = 1.1
	letterPx  = 14
	linePx    = 16
	cellSides = 11 // left and right of a cell's text
	cellEnds  = 3  // over and under it
	// what is spent on writing numbers out to measure them, in parts of their
	// formats: enough for a sheet full of dates with a time. A format of 250
	// parts on a million numbers would take a quarter of a minute.
	fitWork     = 20_000_000
	generalWork = 10 // of a number without a format

	fitSpans    = 4000
	hiddenSpans = 50_000 // (a filter leaves a row here and there out of a long list: one that is shown after all would be taken for a match)
)

// glyphs is how wide the letters from the blank to ~ are in the grid's font
// (Atkinson Hyperlegible Next), in tenths of a pixel where a digit has 7: the
// larger of what a browser sets that rounds them and one that doesn't. (By
// test/sheet-letters.mjs; a text is a hundredth narrower than their sum.)
var glyphs = [...]uint8{
	32, 32, 36, 75, 66, 103, 81, 19, 34, 34, 55, 67, 25, 41, 25, 45, // to /
	70, 70, 70, 70, 70, 70, 70, 70, 70, 70, 25, 25, 63, 70, 63, 55, // 0
	87, 71, 70, 72, 75, 64, 63, 78, 78, 47, 58, 71, 63, 94, 78, 80, // @ A
	67, 81, 70, 66, 63, 78, 67, 96, 71, 70, 70, 39, 47, 39, 63, 42, // P
	32, 59, 64, 55, 64, 63, 39, 63, 63, 32, 28, 56, 32, 95, 63, 63, // ` a
	64, 65, 40, 55, 39, 63, 55, 78, 55, 55, 55, 39, 27, 39, 63, // p
}

const boldWider = 1.1

// letterRoom is glyphs for every letter there is.
func letterRoom(r rune) int {
	switch {
	case r < ' ':
		return 0
	case int(r) < ' '+len(glyphs):
		return int(glyphs[r-' '])
	case r >= 0x1F000: // pictures
		return 140
	case r >= 0x1100 && (r < 0x2000 || r >= 0x2100): // Chinese, №, arrows
		return 115
	case strings.ContainsRune("—‰½¼¾", r):
		return 100
	case r >= 0x370 && r < 0x1100, unicode.IsUpper(r): // Greek, Cyrillic and others the font doesn't have
		return 82
	}
	return 70
}

// scale is how much larger than the usual its letters are (sheet-draw.js look).
func (l *cellLook) scale() float64 {
	if l.Size == 0 {
		return 1
	}
	return min(2.6, max(0.7, l.Size/rowFont))
}

// textRoom is how wide a text is, its longest line, with its indent. In a
// number nothing counts for less than a digit: what looks whether it fits may
// go by its length.
func textRoom(s string, look *cellLook, number bool) int {
	size, limit := look.scale()/10, fitMax
	if number {
		limit = numMax
	} else if size *= 1.02; look.Bold { // (another browser's letters are a little wider)
		size *= boldWider
	}
	most, line := 0, 0
	for _, r := range s {
		if r == '\n' {
			line = 0
			continue
		}
		w := letterRoom(r)
		if number {
			w = max(w, 70)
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
	lone         int // for the texts that have their row for themselves,
	alone, among int // …how many those are, and how many cells aren't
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
// which Excel shows as ####. A row of one text is a title or a note: it runs
// over the columns beside it and counts for none, unless most of a column is
// like that, which is a list. A row whose height the file doesn't say has room
// for its largest letters and the lines its wrapped texts take.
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
			f.among++
			if c.kind == cellNumber {
				f.addNumber(b.looks, c, &work)
				continue
			}
			look := &b.looks.of(int(c.s)).out
			if d.heading(int(c.c), int(row.r)) { // (set in a heavier type)
				bold := *look
				bold.Bold, look = true, &bold
			}
			switch {
			case look.Wrap:
				f.text = max(f.text, min(textRoom(c.v, look, false), fitWrap))
			case filled > 1 || c.kind != cellText:
				f.text = max(f.text, textRoom(c.v, look, c.kind != cellText))
			default:
				f.among--
				f.alone++
				f.lone = max(f.lone, textRoom(c.v, look, false))
			}
		}
	}
	for c := range fits {
		if f := &fits[c]; f.alone > f.among && f.alone > 2 {
			f.text = max(f.text, f.lone)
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
					line := float64(linePx)
					if look.Size > 0 {
						line = letterPx * look.scale() * 1.2
					}
					n := wrapped(c.v, look, width[c.c]-cellSides)
					h = max(h, int(math.Ceil((float64(n)*line+cellEnds)/rowScale)))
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
	if len(d.Heights) > fitSpans { // (each row its own: only which are hidden)
		d.Heights = slices.DeleteFunc(d.Heights, func(h span) bool { return h[2] != 0 })
		d.Heights = d.Heights[:min(len(d.Heights), hiddenSpans)]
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

// wrapped is about how many lines a text takes where each has this much room,
// up to fitLines: broken between words, and in a word that is longer than a
// line. It may be one too many, and is seldom one too few.
func wrapped(s string, look *cellLook, room int) (n int) {
	size := look.scale() / 10
	if look.Bold {
		size *= boldWider
	}
	most := max(1, float64(room-9*look.Indent)/size)
	line, word := 0.0, 0.0 // what the line has, and of that its last word
	n = 1
	for _, r := range s {
		w := float64(letterRoom(r))
		switch {
		case n >= fitLines:
			return n
		case r == '\n':
			n, line, word = n+1, 0, 0
			continue
		case r == ' ' || r == '\t': // (where a line ends it takes no room)
			line, word = line+w, 0
			continue
		case r >= 0x2E80: // (Chinese is broken anywhere)
			word = 0
		}
		if line > 0 && line+w > most {
			if n++; word >= line { // (it is all there is on the line)
				word = 0
			}
			line = word
		}
		if line, word = line+w, word+w; r == '-' {
			word = 0
		}
	}
	return n
}
