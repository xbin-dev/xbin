// sheet_csv.go — a table in a text file (CSV, TSV) as a workbook of one sheet,
// for the viewer that shows workbooks (sheet_http.go, D442), and its cells for
// the model (docs_csv.go). What a cell says
// is shown as it is written, blanks and all; a figure stands to the right as
// numbers do. A row is a line of the file, an empty one too, so that a row's
// number is the one a spreadsheet gives it.
//
// These files are written by anything, by hand as well. encoding/csv wants
// them right, or else takes a stray quote for the beginning of a cell that
// ends rows later: rows are then missing and nothing says so. cellReader
// reads them as LibreOffice does (its lcl_ScanString), which was made for
// files like these: a cell is a quoted one if it ends as one.
package main

import (
	"context"
	"path"
	"regexp"
	"slices"
	"strings"
)

const (
	tableSample = 64 << 10 // how much of a file is looked at for what stands between its cells
	tableTitles = 40       // rows among which the one with the headings is looked for: a bank's file begins with a letter
)

var (
	figureRE = regexp.MustCompile(`^[\s(]*[-+−]?\s*[$€£¥]?\s*[-+−]?[\d.,'’\x{A0}\x{202F} ]*\d[\d.,'’\x{A0}\x{202F} ]*(?:[eE][-+]?\d+)?\s*(?:%|[$€£¥]|zł|[A-Z]{3})?[)\s]*$`)
	whenRE   = regexp.MustCompile(`^\s*\d{1,4}[-./]\d{1,2}[-./]\d{1,4}(?:[T ]\d{1,2}:\d{2}.*)?\s*$|^\s*\d{1,2}:\d{2}(?::\d{2})?\s*$`)
	commaRE  = regexp.MustCompile(`^[-+−(]?\s*[$€£]?\s*(?:\d+|\d{1,3}(?:([.'’\x{A0}\x{202F} ])\d{3})+),(\d+)\s*(%|[$€£]|zł|[A-Z]{3})?\)?$`) // a figure with its decimals after a comma
	tableSay = regexp.MustCompile(`^(?i:"?sep=)([^"\r\n])"?(?:\r\n|\r|\n|$)`)
)

func isFigure(s string) bool {
	return len(s) < 40 && strings.ContainsAny(s, "0123456789") && figureRE.MatchString(s)
}

// openTable reads the table in data; name's ending says what stands between
// the cells where the file leaves it open.
func openTable(ctx context.Context, data []byte, name string) (*viewBook, error) {
	t := newCellReader(tableText(data), name)
	text := t.text
	d := &sheetData{Width: 64, Height: 20}
	b := &viewBook{looks: newSheetLooks(nil, nil, false), textSize: len(text)}
	b.sheets = []*viewSheet{{Name: path.Base(name), data: d}}
	for r := 1; t.at < len(text); r++ {
		if r&0x3FF == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if r > viewMaxRows || len(d.cells) >= viewMaxCells {
			if strings.TrimSpace(text[t.at:]) != "" {
				d.lacks(&d.cutRows)
			}
			break
		}
		row := viewRow{r: int32(r), at: int32(len(d.cells)), h: -1}
		for c, last := 1, false; !last; c++ {
			var v string
			if v, last = t.next(); v == "" {
				continue
			}
			if c > viewMaxCols {
				d.lacks(&d.cutCols)
				continue
			}
			x := viewCell{c: int32(c), v: clip(v, 4*viewMaxText)}
			if isFigure(v) {
				x.kind = cellFigure
			}
			d.cells = append(d.cells, x)
			d.Cols = max(d.Cols, c)
		}
		if row.n = int32(len(d.cells)) - row.at; row.n > 0 {
			d.rows = append(d.rows, row)
			d.Rows = r
		}
	}
	d.Page = pageRows(d.Cols)
	if h := d.headings(); h > 0 {
		d.heads = []rect{{1, h, d.Cols, h}}
		if h == 1 {
			d.Freeze = []int{0, 1}
		} else { // (what stands over it, an address say, would take half of the grid)
			d.Head = h
		}
	}
	return b, nil
}

// headings is the row that says what the columns are; 0: none does. It is the
// first that fills more than one cell, or a later one that fills half as many
// again (over the table there may be who it is for, and since when), if it has
// no figure and no date, and one stands under some word of it: a row of names
// over rows of names may as well be the first of them.
func (d *sheetData) headings() (at int) {
	says := func(c viewCell) bool { return c.kind == cellFigure || len(c.v) < 64 && whenRE.MatchString(c.v) }
	over := func(i int) bool {
		words := map[int32]bool{}
		for _, c := range d.cellsOf(&d.rows[i]) {
			if says(c) {
				return false
			}
			words[c.c] = strings.TrimSpace(c.v) != ""
		}
		for k := i + 1; k < min(len(d.rows), i+100); k++ {
			if slices.ContainsFunc(d.cellsOf(&d.rows[k]), func(c viewCell) bool { return words[c.c] && says(c) }) {
				return true
			}
		}
		return false
	}
	most := int32(1)
	for i := range d.rows[:min(len(d.rows), tableTitles)] {
		if n := d.rows[i].n; n > most && (most == 1 || 2*n > 3*most) {
			if most = n; over(i) {
				at = int(d.rows[i].r)
			}
		}
	}
	return at
}

// tableSep is what stands between the cells: of the four there are, the one
// that gives the most rows the same number of cells, and cells that look like
// some. A comma may be a decimal one, and stand in every row as often.
func tableSep(text, name string) byte {
	head := text[:min(len(text), tableSample)]
	if strings.EqualFold(path.Ext(name), ".tsv") && strings.IndexByte(head, '\t') >= 0 {
		return '\t'
	}
	best, most := byte(','), 0.25 // (a comma is what the files are named after)
	for _, sep := range []byte("\t;|,") {
		if n, _ := sepScore(cellReader{sep: sep}, text); n > most {
			best, most = sep, n
		}
	}
	if best == ',' && oneColumn(text) {
		return ';' // (which isn't in it)
	}
	return best
}

// oneColumn: text is one column of figures, with a comma in some of them: each
// line with one is a figure as a whole, and something says that it isn't two.
func oneColumn(text string) bool {
	t := cellReader{text: text[:min(len(text), tableSample)]}
	some, sure, cents, zero := false, false, true, false
	for first := true; t.at < len(t.text); {
		row, _ := t.next()
		if row = strings.TrimSpace(row); row == "" || t.at == len(t.text) && t.at < len(text) { // (the last is cut off)
			continue
		}
		if m := commaRE.FindStringSubmatch(row); m != nil { // 1.234,50 and 12,50 zł are one, as is a column of 12,05 and 3,50
			some = true
			sure = sure || m[1] != "" || m[3] != ""
			cents, zero = cents && len(m[2]) == 2, zero || m[2][0] == '0'
		} else if strings.Contains(row, ",") {
			return false
		} else if first && !isFigure(row) { // what they are, in one cell
			sure = true
		}
		first = false
	}
	return some && (sure || cents && zero)
}

// slashQuotes: a quote within a cell of this table is written \", as R and
// MySQL do. Elsewhere such a quote ends a cell whose last letter is a
// backslash ("C:\dir\",5): the rows tell. A table that is right without it is
// one of those.
func slashQuotes(text string, sep byte) bool {
	if !strings.Contains(text[:min(len(text), tableSample)], `\"`) {
		return false
	}
	is, right := sepScore(cellReader{sep: sep}, text)
	if right {
		return false
	}
	slashed, _ := sepScore(cellReader{sep: sep, slash: true}, text)
	return slashed > is
}

// sepScore is which part of the rows of text's beginning has as many cells as
// most have (two or more), times which part of the cells looks right. right:
// all rows have the same number of cells, and no quote stands where none may.
func sepScore(t cellReader, text string) (score float64, right bool) {
	t.text = text[:min(len(text), tableSample)]
	whole := len(t.text) == len(text) // (or its last row is cut off)
	rows, widths := 0, map[int]int{}
	cells, odd := 0, 0
	right = true
	for t.at < len(t.text) {
		n, some, last, astray := 0, false, false, false
		for !last {
			var v string
			v, last = t.next()
			n++
			some = some || v != ""
			cells++
			stray := t.stray || !t.quoted && strings.HasPrefix(v, `"`)
			if astray = astray || stray; stray || !t.quoted && twoCells(v, t.sep) {
				odd++
			}
		}
		if whole || t.at < len(t.text) || rows == 0 {
			right = right && !astray
			if some {
				rows++
				widths[n]++
			}
		}
	}
	most := 0
	for n, k := range widths {
		if n > 1 {
			most = max(most, k)
		}
	}
	if right = right && len(widths) == 1; most == 0 {
		return 0, right
	}
	return float64(most) / float64(rows) * (1 - float64(odd)/float64(cells)), right
}

// twoCells: a cell that another separator than sep stands in as only a
// separator does: right before something else, and not within a figure.
func twoCells(v string, sep byte) bool {
	for i := 0; i+1 < len(v); i++ {
		if c := v[i]; (c == ',' || c == ';' || c == '|' || c == '\t') && c != sep && v[i+1] != ' ' {
			return !isFigure(v)
		}
	}
	return false
}

// cellReader goes through a table's text, cell by cell.
type cellReader struct {
	text   string
	sep    byte
	slash  bool // a quote in a cell is written \", not ""
	at     int
	quoted bool // the cell just read stood in quotes
	stray  bool // and had one in it that nobody doubled
}

// newCellReader finds out what stands between the cells of the table in text.
func newCellReader(text, name string) *cellReader {
	t := &cellReader{text: text}
	if m := tableSay.FindStringSubmatch(text); m != nil && len(m[1]) == 1 { // Excel's own way to say it: no row of the table
		t.sep, t.at = m[1][0], len(m[0])
	} else {
		t.sep = tableSep(text, name)
	}
	t.slash = slashQuotes(text[t.at:], t.sep)
	return t
}

// next is the text of the next cell, and whether its row ends with it.
func (t *cellReader) next() (cell string, last bool) {
	s, from := t.text, t.at
	i := from
	for i < len(s) && s[i] == ' ' && t.sep != ' ' {
		i++
	}
	t.quoted, t.stray = false, false
	if i < len(s) && s[i] == '"' {
		if end, stray := t.closing(i + 1); end >= 0 {
			cell, i, t.quoted, t.stray = strings.ReplaceAll(s[i+1:end], `""`, `"`), end+1, true, stray
			if t.slash {
				cell = strings.ReplaceAll(cell, `\"`, `"`)
			}
			for i < len(s) && s[i] == ' ' && t.sep != ' ' {
				i++
			}
		}
	}
	for i < len(s) && s[i] != t.sep && s[i] != '\n' && s[i] != '\r' {
		i++
	}
	if !t.quoted {
		cell = s[from:i]
	}
	last = i == len(s) || s[i] != t.sep
	if i < len(s) && s[i] == '\r' && i+1 < len(s) && s[i+1] == '\n' {
		i++
	}
	t.at = min(i+1, len(s))
	return shownText(cell), last
}

// closing is where the quote stands that ends the cell whose text begins at
// i; -1: the quote before it only is a sign (5" long, "Good" product). It ends
// at a quote with nothing but blanks between it and the next cell. A quote
// with more after it belongs to the text (few programs double them as they
// should), but such a cell ends in its own line, and before another cell
// begins with a quote. (So no part of a text is gone through for every cell
// in it: a cell that isn't ended soon has nothing in it that begins one.)
// stray: it has a quote with more after it.
func (t *cellReader) closing(i int) (end int, stray bool) {
	s := t.text
	fresh := false // only blanks since the last separator
	for ; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\' && t.slash: // (what is after it is a letter)
			i, fresh = i+1, false
		case c == '"':
			if stray && fresh {
				return -1, false
			}
			if i+1 < len(s) && s[i+1] == '"' {
				i, fresh = i+1, false
				continue
			}
			j := i + 1
			for j < len(s) && s[j] == ' ' && t.sep != ' ' {
				j++
			}
			if j == len(s) || s[j] == t.sep || s[j] == '\n' || s[j] == '\r' {
				return i, stray
			}
			if fresh {
				return -1, false
			}
			stray = true
		case c == '\n' || c == '\r':
			if stray {
				return -1, false
			}
			fresh = true
		case c == t.sep:
			fresh = true
		case c != ' ':
			fresh = false
		}
	}
	return -1, false
}

var lineEnds = strings.NewReplacer("\r\n", "\n", "\r", "\n")

// shownText is a cell's text with its lines ended one way, and without the
// characters that show nothing.
func shownText(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] < ' ' && s[i] != '\n' && s[i] != '\t' {
			return strings.Map(func(r rune) rune {
				if r < ' ' && r != '\n' && r != '\t' {
					return -1
				}
				return r
			}, lineEnds.Replace(s))
		}
	}
	return s
}
