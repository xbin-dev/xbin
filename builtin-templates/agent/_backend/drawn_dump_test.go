package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// To look at what GET /drawn makes of real documents: every one in
// XBIN_DRAWN_DIR is written beside itself as .html. (Not a test: it is
// skipped where that isn't set.)
func TestDrawnDump(t *testing.T) {
	dir := os.Getenv("XBIN_DRAWN_DIR")
	if dir == "" {
		t.Skip("XBIN_DRAWN_DIR names a folder of documents")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.*"))
	for _, f := range files {
		kind := docKind(f, "", nil)
		if drawnKinds[kind] == nil {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), drawnTime)
		at := time.Now()
		page, err := drawSafely(ctx, kind, b, filepath.Base(f))
		cancel()
		t.Logf("%s: %d KB → %d KB in %v %v", filepath.Base(f), len(b)>>10, len(page)>>10, time.Since(at).Round(time.Millisecond), err)
		if err == nil {
			if err := os.WriteFile(f+".html", []byte(page), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
