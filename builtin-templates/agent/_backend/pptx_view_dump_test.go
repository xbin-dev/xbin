package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestDrawnPptxDump draws the decks of a folder, one page each, to be looked
// at beside what another program shows:
// DRAWN_DUMP_IN=<folder> DRAWN_DUMP_OUT=<folder> go test -run TestDrawnPptxDump
func TestDrawnPptxDump(t *testing.T) {
	in, out := os.Getenv("DRAWN_DUMP_IN"), os.Getenv("DRAWN_DUMP_OUT")
	if in == "" || out == "" {
		t.Skip("DRAWN_DUMP_IN and DRAWN_DUMP_OUT name no folders")
	}
	files, _ := filepath.Glob(filepath.Join(in, "*.p*x"))
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		t0 := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		page, n, err := pptxDrawn(ctx, data, filepath.Base(f))
		cancel()
		t.Logf("%-32s %3d slides %8d bytes %6d ms %v", filepath.Base(f), n, len(page), time.Since(t0).Milliseconds(), err)
		if err := os.WriteFile(filepath.Join(out, filepath.Base(f)+".html"), []byte(page), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
