// docproc_fit.go — can a reader that is locked down (docproc_linux.go) read
// at all? It is allowed the calls a Go program makes today. A tile is built
// again with every Go to come, and nobody may touch its source for years: one
// that needs another call would end every document here. So the first
// document waits for a try with a workbook of our own, some 20 ms. Where that
// works without the filter and not with it, documents are read without, as on
// a kernel that has none, and the log says so. No stranger's file has a part
// in that.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"
)

var docFit docFitT

type docFitT struct {
	mu    sync.Mutex
	known bool
	open  bool // documents are read without the filter
}

// isOpen says whether a reader is to go without the filter.
func (d *docFitT) isOpen(ctx context.Context) (bool, error) {
	if !lockWithin(ctx, &d.mu) {
		return false, errDocBusy
	}
	defer d.mu.Unlock()
	if d.known {
		return d.open, nil
	}
	// with it, without it, and with it again: that the first try failed may
	// have been for want of memory, which has passed by the third
	why := docTry(ctx, false)
	if why != nil {
		if err := docTry(ctx, true); err != nil {
			if e := (*docError)(nil); errors.As(err, &e) && !errors.Is(err, errDocBusy) && !errors.Is(err, errDocShort) {
				logf("%v: %v, and without the filter %v", errDocNoReader, why, err)
				err = errDocNoReader // (no document is at fault: this one is ours)
			}
			return false, err
		}
		why = docTry(ctx, false)
	}
	if ctx.Err() != nil {
		return false, whyOver(ctx)
	}
	if d.known, d.open = true, why != nil; d.open {
		logf("documents are read by a process without a filter of system calls: with it, it can't read (%v)", why)
	}
	return d.open, nil
}

func docTry(ctx context.Context, open bool) error {
	p, err := startReader(ctx, docFile{Name: "try.xlsx", mem: docMem(0)}, open)
	if err != nil {
		return err
	}
	defer p.close()
	var out string
	if _, err := p.ask(ctx, "try", nil, &out); err != nil {
		return err
	}
	if !strings.Contains(out, "| 1 | 1 | 2.50 | text |") {
		return fmt.Errorf("it read %q", clip(out, 200))
	}
	return nil
}

// docOpTry does what reading does: threads, timers, a collection of garbage,
// a workbook written and read.
func docOpTry(ctx context.Context, _ *docHand, _ json.RawMessage) (any, []byte, error) {
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			runtime.LockOSThread()
			time.Sleep(time.Millisecond)
		}()
	}
	wg.Wait()
	runtime.GC()
	var ops []sheetOp
	if err := json.Unmarshal([]byte(`[{"op":"set","sheet":"Sheet1","cell":"A1","values":[[1,2.5,"text"]]},{"op":"style","sheet":"Sheet1","range":"B1","numFmt":"0.00"}]`), &ops); err != nil {
		return nil, nil, err
	}
	b, _, err := writeSheet(ctx, nil, ops)
	if err != nil {
		return nil, nil, err
	}
	out, err := readXlsx(ctx, b, "", "")
	return out, nil, err
}
