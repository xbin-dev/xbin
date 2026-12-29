// docs_csv.go — a table in a text file (CSV, TSV) as the model reads it
// (doc_read, D201).
package main

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"strings"
)

// readCSV draws rows [offset, offset+limit) of a CSV (or TSV) as a table, the
// first row as its header.
func readCSV(data []byte, name string, offset, limit int) (string, error) {
	if limit <= 0 {
		limit = 200
	}
	if offset <= 0 {
		offset = 1
	}
	delim := ','
	first := data[:min(len(data), 4096)]
	if i := bytes.IndexByte(first, '\n'); i >= 0 {
		first = first[:i]
	}
	firstLine := string(first)
	if strings.HasSuffix(strings.ToLower(name), ".tsv") || strings.Count(firstLine, "\t") > strings.Count(firstLine, ",") {
		delim = '\t'
	} else if strings.Count(firstLine, ";") > strings.Count(firstLine, ",") {
		delim = ';'
	}
	cr := csv.NewReader(bytes.NewReader(data))
	cr.Comma = delim
	cr.LazyQuotes = true
	cr.FieldsPerRecord = -1
	cr.ReuseRecord = false
	var header []string
	var rows [][]string
	n := 0
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("the CSV doesn't parse at row %d: %v", n+1, err)
		}
		if header == nil {
			header = rec
			continue
		}
		n++
		if n >= offset && n < offset+limit {
			rows = append(rows, rec)
		}
	}
	if header == nil {
		return "(empty)\n", nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d data row(s), %d column(s); showing rows %d–%d\n\n", n, len(header), offset, min(n, offset+limit-1))
	for i := range header {
		header[i] = clip(header[i], 80)
	}
	for _, r := range rows {
		for i := range r {
			r[i] = clip(r[i], 200)
		}
	}
	b.WriteString(mdTable(append([][]string{header}, rows...)))
	if offset+limit-1 < n {
		fmt.Fprintf(&b, "\n(more: offset %d)\n", offset+limit)
	}
	return b.String(), nil
}
