// sheet_store.go — what formulas come to, written into the workbook they are
// in (sheet_write). excelize writes a formula without its result, and Excel
// calculates it when it opens the file; but a phone's preview, a mail
// program's, and whatever reads a file without calculating show what is
// stored: a workbook of ours had no totals there, and one that was changed
// kept the old ones.
//
// Only those cells' type and value are replaced, in the text of the sheet as
// it is: everything else, of whatever program, stays byte for byte. What the
// calculator isn't certain of (sheet_calc.go) keeps what it had. The
// workbook is still marked to be calculated when it is opened.
package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// storeResults writes the results of a workbook's formulas into it, those
// that were calculated by until; b is the workbook, opened.
func (b *viewBook) storeResults(ctx context.Context, data []byte, until time.Time) ([]byte, error) {
	parts := map[string][]byte{}
	p, err := openOOX(ctx, data)
	if err != nil {
		return nil, err
	}
	for i, sh := range b.sheets {
		if sh.Chart {
			continue
		}
		if err := b.readSheet(ctx, data, sh); err != nil {
			return nil, err
		}
		if len(sh.data.formulas) == 0 {
			continue
		}
		if !sh.data.calcDone {
			b.calculate(ctx, data, i, until)
		}
		was, err := p.read(sh.part)
		if err != nil {
			return nil, err
		}
		is, err := putResults(was, sh.data)
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(is, was) {
			parts[strings.TrimPrefix(sh.part, "/")] = is
		}
	}
	if len(parts) == 0 {
		return data, nil
	}
	return withParts(data, parts)
}

// withParts is a zip package with some of its parts replaced.
func withParts(data []byte, parts map[string][]byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, f := range zr.File {
		b, ok := parts[strings.TrimPrefix(strings.ReplaceAll(f.Name, `\`, "/"), "/")]
		if !ok {
			if err := zw.Copy(f); err != nil {
				return nil, err
			}
			continue
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: f.Name, Method: zip.Deflate, Modified: f.Modified})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(b); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

var cellType = regexp.MustCompile(`\st\s*=\s*("[^"]*"|'[^']*')`)

// putResults is a sheet's text with what d says was calculated here as the
// value of each formula's cell.
func putResults(part []byte, d *sheetData) ([]byte, error) {
	dec := xml.NewDecoder(bytes.NewReader(part))
	dec.CharsetReader = func(string, io.Reader) (io.Reader, error) { return nil, errors.New("not UTF-8") }
	var out bytes.Buffer
	var (
		kept            int64 // part is in out up to here
		row, col        int
		tag, tagEnd     int64 // the cell's own tag
		formula         int64 // where its formula ends
		value, valueEnd int64
	)
	for {
		at := dec.InputOffset()
		tok, err := dec.Token()
		if err != nil {
			return nil, err // (the end of the text too: that of the cells comes first)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "row":
				row, col = row+1, 0
				if n, err := strconv.Atoi(attr(t, "r")); err == nil {
					row = n
				}
			case "c":
				if col++; attr(t, "r") != "" {
					col, _ = cellRef(attr(t, "r"))
				}
				tag, tagEnd, formula, value = at, dec.InputOffset(), 0, 0
			case "f":
				if err := dec.Skip(); err != nil {
					return nil, err
				}
				formula = dec.InputOffset()
			case "v":
				if err := dec.Skip(); err != nil {
					return nil, err
				}
				value, valueEnd = at, dec.InputOffset()
			case "is", "extLst":
				if err := dec.Skip(); err != nil {
					return nil, err
				}
			}
		case xml.EndElement:
			if t.Name.Local == "sheetData" {
				if kept == 0 {
					return part, nil
				}
				out.Write(part[kept:])
				return out.Bytes(), nil
			}
			if t.Name.Local != "c" || formula == 0 {
				continue
			}
			c := d.at(col, row)
			if c == nil || c.f == 0 || c.how != fromCalc || c.kind == cellNone {
				continue
			}
			kind, v := storedAs(*c)
			own := part[tag:tagEnd]
			prefix, _, ok := strings.Cut(string(own[1:min(len(own), 40)]), ":") // (<x:c r="A1">)
			if !ok || strings.ContainsAny(prefix, " \t\r\n>/") {
				prefix = ""
			} else {
				prefix += ":"
			}
			out.Write(part[kept:tag])
			own = cellType.ReplaceAll(own, nil)
			out.Write(own[:len(own)-1])
			if kind != "" {
				out.WriteString(` t="` + kind + `"`)
			}
			out.WriteByte('>')
			if value == 0 {
				value, valueEnd = formula, formula
			}
			out.Write(part[tagEnd:value])
			out.WriteString("<" + prefix + "v>" + xmlEsc(v) + "</" + prefix + "v>")
			kept, formula = valueEnd, 0
		}
	}
}

// storedAs is a result as a file holds it: the cell's type and its value.
func storedAs(c viewCell) (kind, v string) {
	switch c.kind {
	case cellNumber, cellFigure:
		return "", c.v
	case cellBool:
		if c.v == "TRUE" {
			return "b", "1"
		}
		return "b", "0"
	case cellError:
		return "e", c.v
	}
	return "str", c.v
}
