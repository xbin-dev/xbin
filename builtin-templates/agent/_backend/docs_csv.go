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

// readCSV draws rows [offset, offset+limit) of a CSV (or TSV) as a table, the
// first row as its header: as many of them as one answer has room for.
func readCSV(data []byte, name string, offset, limit int) (string, error) {
	if limit <= 0 {
		limit = 200
	}
	offset = max(offset, 1)
	t := newCellReader(tableText(data), name)
	var rows [][]string // the header, and those that are shown
	var cells []string
	n, cols, size := -1, 0, 0 // (n: of the row just read, 0 the header)
	for t.at < len(t.text) {
		cells = cells[:0]
		for last := false; !last; {
			var v string
			v, last = t.next()
			cells = append(cells, v)
		}
		if len(cells) == 1 && cells[0] == "" && !t.quoted {
			continue
		}
		n, cols = n+1, max(cols, len(cells))
		if n > 0 && (n < offset || n-offset >= limit || size > docReadMaxChars) {
			continue
		}
		most := 200 // bytes that are said of a cell
		if n == 0 {
			most = 80
		}
		for i, v := range cells {
			cells[i] = clip(v, most)
			size += len(cells[i]) + len(" |")
		}
		rows = append(rows, slices.Clone(cells))
	}
	out := fmt.Sprintf("%d data row(s), %d column(s)", n, cols)
	switch {
	case n < 0:
		return "(empty)\n", nil
	case n == 0:
		return out + "\n\n" + mdTable(rows), nil
	case offset > n:
		return fmt.Sprintf("%s; there is no row %d\n", out, offset), nil
	}
	const room = docReadMaxChars - 200 // (of the table: there is more around it)
	table, last := mdTable(rows), offset+len(rows)-2
	if len(table) > room { // (what is cut off isn't said to be shown, and the next call goes on from there)
		if whole := table[:strings.LastIndexByte(table[:room], '\n')+1]; strings.Count(whole, "\n") > 2 {
			table, last = whole, offset+strings.Count(whole, "\n")-3
		}
	}
	out += fmt.Sprintf("; showing rows %d–%d\n\n%s", offset, last, table)
	if last < n {
		out += fmt.Sprintf("\n(more: offset %d)\n", last+1)
	}
	return out, nil
}
