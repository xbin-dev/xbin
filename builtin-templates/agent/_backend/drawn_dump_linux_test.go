package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"testing"
	"time"
)

// To look at what GET /drawn makes of real documents and decks: every one in
// XBIN_DRAWN_DIR is written beside itself as .html, by the process that does
// it for the route. (Not a test: it is skipped where that isn't set.)
func TestDrawnDump(t *testing.T) {
	dir := os.Getenv("XBIN_DRAWN_DIR")
	if dir == "" {
		t.Skip("XBIN_DRAWN_DIR names a folder of documents")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.*"))
	turn := make(chan struct{}, max(1, runtime.NumCPU()/4))
	var wg sync.WaitGroup
	for _, f := range files {
		if k := docKind(f, "", nil); k != "docx" && k != "pptx" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			turn <- struct{}{}
			defer func() { <-turn }()
			ctx, cancel := context.WithTimeout(context.Background(), 2*personsTurn.read) // (its turn to have memory in it)
			defer cancel()
			at := time.Now()
			p, err := startDoc(ctx, docFile{Name: f, data: b})
			if err != nil {
				t.Error(err)
				return
			}
			var said drawnSaid
			page, err := p.ask(ctx, "drawn", nil, &said)
			took := time.Since(at)
			p.close()
			use, _ := p.cmd.ProcessState.SysUsage().(*syscall.Rusage)
			t.Logf("%s: %d KB → %d KB, %d slides, in %d ms, %d of %d MB: %v", filepath.Base(f), len(b)>>10, len(page)>>10, said.Count, took.Milliseconds(), use.Maxrss>>10, p.mem>>20, err)
			if err == nil {
				err = os.WriteFile(f+".html", page, 0o600)
				if err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
}
