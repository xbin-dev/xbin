// docs_csv.go — a table in a text file (CSV, TSV) as the model reads it
// (doc_read, D201): a Markdown table of some of its rows, and how many there
// are. Its cells are those of the grid people see (sheet_csv.go, D442): the
// same letters, the same thing between the cells, the same rows. The first one
// is taken for the headings, the others are counted from 1, and a line with
// nothing in it isn't counted.
package main

import (
	"fmt"
	"slices"
	"strings"
)

// csvMaxCols is how many columns fit into an answer, however little is in them.
const csvMaxCols = docReadMaxChars / len(" --- |  |  |")

// readCSV draws rows [offset, offset+limit) of a CSV (or TSV) as a table, the
// first row as its header: as many of them as one answer has room for. rng
// names the columns that are wanted, as C:F ("": all).
func readCSV(data []byte, name, rng string, offset, limit int) (string, error) {
	if limit <= 0 {
		limit = 200
	}
	offset = max(offset, 1)
	from, to, note := 1, len(data)+1, ""
	if at, ok := askedRange(rng); ok && at != wholeSheet {
		from, to = at.c1, at.c2
		if at.r1 > 1 || at.r2 < wholeSheet.r2 {
			note = "(offset and limit say which rows are shown, and the range only which columns)\n\n"
		}
	} else if !ok {
		note = fmt.Sprintf("(%q names no columns, as C:F does: these are the first)\n\n", clip(rng, 80))
	}
	text, page := tableTextOf(data)
	t := newCellReader(text, name)
	var rows [][]string       // the header, and those that are shown
	var cells []string        // of the row just read, those of the range
	n, cols, size := -1, 0, 0 // (n: which row it is, 0 the header)
	for t.at < len(t.text) {
		cells = cells[:0]
		c := 0
		for last := false; !last; {
			var v string
			v, last = t.next()
			if c++; c >= from && c <= to && len(cells) <= csvMaxCols {
				cells = append(cells, v)
			}
			if last && c == 1 && v == "" && !t.quoted {
				c = 0
			}
		}
		if c == 0 {
			continue
		}
		n, cols = n+1, max(cols, c)
		if n > 0 && (n < offset || n-offset >= limit || size > docReadMaxChars && len(rows) > 1) {
			continue
		}
		long := 200 // bytes that are said of a cell
		if n == 0 {
			long = 80
		}
		for i, v := range cells {
			cells[i] = clip(v, long)
			size += len(cells[i]) + len(" |")
		}
		rows = append(rows, slices.Clone(cells))
	}
	out := fmt.Sprintf("%d data row(s), %d column(s)", n, cols)
	switch {
	case n < 0:
		return "(empty)\n", nil
	case from > cols:
		return fmt.Sprintf("%s; there is no column %s\n", out, colName(from)), nil
	case offset > n && n > 0:
		return fmt.Sprintf("%s; there is no row %d\n", out, offset), nil
	}
	to = min(to, cols)
	note += pageSaid(page, data)
	room, shown := docReadMaxChars-200-len(note), to // (of the table: there is more around it); the last column that is shown
	if fit, all := colsThatFit(rows, room-100); !all {
		room, shown = room-100, from+fit-1
		for i, r := range rows {
			rows[i] = r[:min(len(r), fit)]
		}
	}
	table, last := mdTable(rows), offset+len(rows)-2
	if len(table) > room { // (what is cut off isn't said to be shown, and the next call goes on from there)
		table = table[:strings.LastIndexByte(table[:room], '\n')+1]
		last = offset + strings.Count(table, "\n") - 3
	}
	if n > 0 {
		out += fmt.Sprintf("; showing rows %d–%d", offset, last)
	}
	if from > 1 || shown < cols {
		out += fmt.Sprintf("; columns %s:%s", colName(from), colName(shown))
	}
	out += "\n\n" + note + orStr(table, "(there is nothing in these columns in these rows)\n")
	if last < n {
		out += fmt.Sprintf("\n(more: offset %d)\n", last+1)
	}
	if to = min(to, wholeSheet.c2); shown < to { // (those after XFD have no letters)
		out += fmt.Sprintf("\n(no room for more columns in one answer: range %s:%s has the next)\n", colName(shown+1), colName(to))
	}
	return out, nil
}

// colsThatFit is how many columns of a table fit into room bytes with its
// header and at least one row (a table of thousands would be nothing but the
// beginning of its header), and whether that is all of them.
func colsThatFit(rows [][]string, room int) (n int, all bool) {
	most := 1
	for _, r := range rows {
		most = max(most, len(r))
	}
	room -= 3 * len("|\n")
	for n := range most {
		room -= len(" --- |")
		for _, r := range rows[:min(len(rows), 2)] {
			if room -= len("  |"); n < len(r) {
				room -= len(r[n]) + strings.Count(r[n], "|")
			}
		}
		if n > 0 && room < 0 || n == csvMaxCols { // (more of them aren't kept)
			return n, false
		}
	}
	return most, true
}

// pageSaid is what is to be known of a text whose file doesn't say which code
// page it is in (tableTextOf guesses): a name that looks odd may be another.
func pageSaid(page string, data []byte) string {
	switch {
	case page == "":
		return ""
	case otherLetters(data):
		return "(its letters are in a code page that isn't known here: read as " + page + " they are the wrong ones)\n\n"
	}
	return "(the file doesn't say what its letters are in: they are read as " + page + ")\n\n"
}

// otherLetters: the text isn't in Latin letters. Of the words that have a
// letter beyond ASCII most have no other then; in a Polish or a French text
// such a word is rare (żółć).
func otherLetters(data []byte) bool {
	some, whole := 0, 0
	for i := 0; i < len(data); i++ {
		n, high := 0, 0
		for ; i < len(data) && (data[i] >= 0x80 || data[i]|0x20 >= 'a' && data[i]|0x20 <= 'z'); i++ {
			if n++; data[i] >= 0x80 {
				high++
			}
		}
		if n > 2 && high > 0 {
			if some++; high == n {
				whole++
			}
		}
	}
	return 2*whole > some
}
