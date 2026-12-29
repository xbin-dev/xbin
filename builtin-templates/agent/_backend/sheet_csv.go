// sheet_csv.go — a table in a text file (CSV, TSV) as a workbook of one sheet,
// for the viewer that shows workbooks (sheet_http.go, D442). What a cell says
// is shown as it is written; a figure stands to the right as numbers do.
package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"io"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"
)

var figureRE = regexp.MustCompile(`^[\s(]*[-+−]?\s*[$€£¥]?\s*[-+−]?[\d.,'’\x{A0}\x{202F} ]*\d[\d.,'’\x{A0}\x{202F} ]*(?:[eE][-+]?\d+)?\s*(?:%|[$€£¥]|zł|[A-Z]{3})?[)\s]*$`)

// openTable reads the table in data; name's ending says what stands between
// the cells where the first line leaves it open.
func openTable(ctx context.Context, data []byte, name string) (*viewBook, error) {
	data = tableText(data)
	d := &sheetData{Width: 64, Height: 20}
	b := &viewBook{looks: newSheetLooks(nil, nil, false)}
	b.sheets = []*viewSheet{{Name: path.Base(name), data: d}}
	cr := csv.NewReader(bytes.NewReader(data))
	cr.Comma = tableComma(data, name)
	cr.LazyQuotes, cr.FieldsPerRecord, cr.ReuseRecord = true, -1, true
	firstFigures := false
	for r := 1; ; r++ {
		if r&0x3FF == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			if d.Rows == 0 {
				return nil, errors.New("not a table")
			}
			d.Cut = true
			break
		}
		if r > viewMaxRows || len(d.cells) >= viewMaxCells {
			d.Cut = true
			break
		}
		row := viewRow{r: int32(r), at: int32(len(d.cells)), h: -1}
		for i, v := range rec {
			if v = strings.TrimSpace(v); v == "" {
				continue
			}
			if i >= viewMaxCols {
				d.Cut = true
				break
			}
			c := viewCell{c: int32(i + 1), v: clip(strings.Clone(v), 4*viewMaxText)}
			if len(v) < 40 && figureRE.MatchString(v) {
				c.kind = cellFigure
				firstFigures = firstFigures || r == 1
			}
			d.cells = append(d.cells, c)
			d.Cols = max(d.Cols, i+1)
		}
		if row.n = int32(len(d.cells)) - row.at; row.n > 0 {
			d.rows = append(d.rows, row)
			d.Rows = r
		}
	}
	d.Page = pageRows(d.Cols)
	if d.Rows > 1 && d.Cols > 1 && !firstFigures && d.row(1) != nil {
		d.heads = []rect{{1, 1, d.Cols, 1}} // a first line without a figure says what the columns are
		d.Freeze = []int{0, 1}
	}
	return b, nil
}

// tableComma is what stands between the cells.
func tableComma(data []byte, name string) rune {
	first := data[:min(len(data), 8192)]
	if i := bytes.IndexByte(first, '\n'); i >= 0 {
		first = first[:i]
	}
	best, most := ',', bytes.Count(first, []byte(","))
	for _, c := range "\t;|" {
		if n := bytes.Count(first, []byte(string(c))); n > most {
			best, most = c, n
		}
	}
	if most == 0 && strings.EqualFold(path.Ext(name), ".tsv") {
		return '\t'
	}
	return best
}

// tableText is a text file's content as UTF-8: UTF-16 by its mark, and
// Latin-1 where it isn't UTF-8.
func tableText(data []byte) []byte {
	data = xmlText(data)
	if utf8.Valid(data) {
		return data
	}
	var out bytes.Buffer
	for _, c := range data {
		out.WriteRune(rune(c))
	}
	return out.Bytes()
}
