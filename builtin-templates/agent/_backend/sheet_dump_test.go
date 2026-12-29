package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// openWhole reads every sheet of a workbook as GET /sheet would answer it,
// page after page.
func openWhole(ctx context.Context, data []byte) (b *viewBook, pages [][]*sheetPage, err error) {
	if b, err = openSheets(ctx, data); err != nil {
		return nil, nil, err
	}
	return wholeOf(ctx, b, data)
}

func wholeOf(ctx context.Context, b *viewBook, data []byte) (_ *viewBook, pages [][]*sheetPage, err error) {
	for i := range b.sheets {
		if err := b.readSheet(ctx, data, b.sheets[i]); err != nil {
			return b, nil, err
		}
		b.calculate(ctx, data, i, time.Now().Add(time.Minute))
		var all []*sheetPage
		for from := 1; ; {
			p, err := b.page(ctx, i, from)
			if err != nil {
				return b, nil, err
			}
			all = append(all, p)
			if from += b.sheets[i].data.Page; from > b.sheets[i].data.Rows {
				break
			}
		}
		pages = append(pages, all)
	}
	return b, pages, nil
}

// TestSheetDump writes what the viewer shows of the workbooks and the tables
// in a folder, one JSON file each, to be compared with what another program
// shows:
// SHEET_DUMP_IN=<folder> SHEET_DUMP_OUT=<folder> go test -run TestSheetDump
func TestSheetDump(t *testing.T) {
	in, out := os.Getenv("SHEET_DUMP_IN"), os.Getenv("SHEET_DUMP_OUT")
	if in == "" || out == "" {
		t.Skip("SHEET_DUMP_IN and SHEET_DUMP_OUT name no folders")
	}
	files, _ := filepath.Glob(filepath.Join(in, "*.xls*"))
	tables, _ := filepath.Glob(filepath.Join(in, "*.[ct]sv"))
	files = append(files, tables...)
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		type sheet struct {
			Name   string     `json:"name"`
			Hidden bool       `json:"hidden"`
			Chart  bool       `json:"chart"`
			Cells  [][]string `json:"cells"`
			Layout *sheetData `json:"layout"`
		}
		var got struct {
			Error  string  `json:"error,omitempty"`
			Sheets []sheet `json:"sheets"`
		}
		t0 := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		var b *viewBook
		var pages [][]*sheetPage
		if strings.HasSuffix(f, "sv") {
			if b, err = openTable(ctx, data, f); err == nil {
				b, pages, err = wholeOf(ctx, b, data)
			}
		} else {
			b, pages, err = openWhole(ctx, data)
		}
		cancel()
		if err != nil {
			got.Error = err.Error()
		}
		cells := 0
		for i, ps := range pages {
			s := sheet{Name: b.sheets[i].Name, Hidden: b.sheets[i].Hidden, Chart: b.sheets[i].Chart, Cells: [][]string{}, Layout: b.sheets[i].data}
			for _, p := range ps {
				for _, row := range p.Cells {
					line := []string{}
					for _, c := range row {
						if c == nil {
							line = append(line, "")
							continue
						}
						cells++
						line = append(line, c.Text)
					}
					s.Cells = append(s.Cells, line)
				}
			}
			got.Sheets = append(got.Sheets, s)
		}
		j, _ := json.MarshalIndent(got, "", " ")
		if err := os.WriteFile(filepath.Join(out, filepath.Base(f)+".json"), j, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("%-40s %7d cells %6d ms %s", filepath.Base(f), cells, time.Since(t0).Milliseconds(), strings.TrimSpace(got.Error))
	}
}
