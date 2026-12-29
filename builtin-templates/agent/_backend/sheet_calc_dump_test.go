package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestCalcDump writes what the calculator makes of the formulas in a folder's
// workbooks, one JSON file each, to be compared with what another program
// makes of them, and says how long it took:
// CALC_DUMP_IN=<folder> CALC_DUMP_OUT=<folder> go test -run TestCalcDump -v
func TestCalcDump(t *testing.T) {
	in, out := os.Getenv("CALC_DUMP_IN"), os.Getenv("CALC_DUMP_OUT")
	if in == "" || out == "" {
		t.Skip("CALC_DUMP_IN and CALC_DUMP_OUT name no folders")
	}
	files, _ := filepath.Glob(filepath.Join(in, "*.xlsx"))
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		type cell struct {
			F string `json:"f"`
			K byte   `json:"k"`
			H byte   `json:"h"`
			V string `json:"v"`
		}
		all, n := map[string]map[string]cell{}, 0
		t0 := time.Now()
		b := calculated(t, data)
		took := time.Since(t0)
		for _, sh := range b.sheets {
			cells := map[string]cell{}
			for i := range sh.data.rows {
				for _, c := range sh.data.cellsOf(&sh.data.rows[i]) {
					if c.f > 0 {
						n++
						cells[cellName(int(c.c), int(sh.data.rows[i].r))] = cell{sh.data.formula(c), c.kind, c.how, c.v}
					}
				}
			}
			all[sh.Name] = cells
		}
		t.Logf("%s: %d formulas in %v", filepath.Base(f), n, took)
		j, _ := json.Marshal(all)
		if err := os.WriteFile(filepath.Join(out, filepath.Base(f)+".json"), j, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
