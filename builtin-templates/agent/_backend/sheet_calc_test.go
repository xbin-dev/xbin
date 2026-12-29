package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestCalcDump writes what the calculator makes of the formulas in a folder's
// workbooks, to be compared with what another program makes of them:
// CALC_DUMP_IN=<folder> CALC_DUMP_OUT=<folder> go test -run TestCalcDump
func TestCalcDump(t *testing.T) {
	in, out := os.Getenv("CALC_DUMP_IN"), os.Getenv("CALC_DUMP_OUT")
	if in == "" || out == "" {
		t.Skip("CALC_DUMP_IN and CALC_DUMP_OUT name no folders")
	}
	calcBroke = func(x any) { t.Errorf("a formula broke the calculator: %v", x) }
	files, _ := filepath.Glob(filepath.Join(in, "*.xlsx"))
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		b, err := openSheets(ctx, data)
		if err != nil {
			t.Fatal(err)
		}
		type cell struct {
			F string `json:"f"`
			K byte   `json:"k"`
			H byte   `json:"h"`
			V string `json:"v"`
		}
		all := map[string]map[string]cell{}
		t0 := time.Now()
		n := 0
		for i, sh := range b.sheets {
			if err := b.readSheet(ctx, data, sh); err != nil {
				t.Fatal(err)
			}
			b.calculate(ctx, data, i, time.Now().Add(time.Minute))
			cells := map[string]cell{}
			for k := range sh.data.rows {
				for _, c := range sh.data.cellsOf(&sh.data.rows[k]) {
					if c.f > 0 {
						n++
						cells[cellName(int(c.c), int(sh.data.rows[k].r))] = cell{sh.data.formula(c), c.kind, c.how, c.v}
					}
				}
			}
			all[sh.Name] = cells
		}
		t.Logf("%s: %d formulas in %v", filepath.Base(f), n, time.Since(t0))
		j, _ := json.Marshal(all)
		if err := os.WriteFile(filepath.Join(out, filepath.Base(f)+".json"), j, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
