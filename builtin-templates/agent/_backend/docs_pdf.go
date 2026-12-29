// docs_pdf.go — PDFs (D201): their text per page (doc_read) and a page
// drawn as a picture the model looks at (doc_view: charts, scans, layout).
//
// The decoder is PDFium compiled to WebAssembly (go-pdfium's webassembly
// mode, MIT; PDFium BSD-3) run by wazero (Apache-2.0), a pure-Go runtime:
// no cgo, no subprocess. The module gets NO filesystem (go-pdfium mounts
// the host's / by default — we pass an empty FS config), no network (WASI
// has none), a memory ceiling, and every call runs under a deadline that
// closes its module instance when it passes (WithCloseOnContextDone). A
// document is handed in as bytes; each one gets a fresh instance, so
// nothing of one PDF is left in memory for the next.
//
// The runtime and the compiled module are made on first use, once, and
// kept: compiling the ~6 MB module is the slow part (seconds); an instance
// is cheap.
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"reflect"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

const (
	pdfMemPages    = 6144      // 384 MiB of wasm linear memory, at most
	pdfHeap        = 768 << 20 // what this process's memory is held to while a PDF is open: holdMemory
	pdfCallTimeout = 60 * time.Second
	pdfMaxPages    = 2000
	pdfViewDPI     = 110
	pdfViewMaxPx   = 1800 // the longer side of a page picture
)

var (
	pdfOnce sync.Once
	pdfPool pdfium.Pool
	pdfErr  error
	// one PDF at a time: the pool holds one instance, and a second caller
	// waits rather than growing the backend's memory. Whoever has put its
	// token in pdfTurn has the reader; the others get it in the order they
	// came (a channel's senders do), so nobody who asks again and again
	// keeps another from it. pdfInLine is how many wait.
	pdfTurn   = make(chan struct{}, 1)
	pdfInLine atomic.Int32
)

var (
	errPDFLocked = errors.New("the PDF is password-protected")
	errPDFSealed = errors.New("the PDF is protected by something other than a password (a certificate, a rights service), or its protection is damaged")
	errPDFBusy   = errors.New("the PDF reader is busy")
)

// takePDF waits until the reader is free, or ctx is done: a caller that is
// gone must not stand in line. Who gets it gives it back with leavePDF.
func takePDF(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	pdfInLine.Add(1)
	defer pdfInLine.Add(-1)
	select {
	case pdfTurn <- struct{}{}:
		return nil
	default:
		leaveToolSlot(ctx)
	}
	select {
	case pdfTurn <- struct{}{}:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("%w: %w", errPDFBusy, ctx.Err())
	}
}

func leavePDF() { <-pdfTurn }

func pdfiumPool() (pdfium.Pool, error) {
	pdfOnce.Do(func() {
		rc := wazero.NewRuntimeConfig().
			WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling).
			WithMemoryLimitPages(pdfMemPages).
			WithCloseOnContextDone(true)
		pdfPool, pdfErr = webassembly.Init(webassembly.Config{
			MinIdle: 0, MaxIdle: 1, MaxTotal: 1,
			RuntimeConfig: rc,
			FSConfig:      wazero.NewFSConfig(), // nothing mounted
			Stdout:        io.Discard,
			Stderr:        io.Discard,
		})
		if pdfErr != nil {
			pdfErr = fmt.Errorf("the PDF reader didn't start: %w", pdfErr)
		}
		debug.FreeOSMemory() // (compiling it took 300 MB, which is garbage now)
	})
	return pdfPool, pdfErr
}

// withPDF opens f in a fresh PDFium instance and runs fn on it, under
// ctx and pdfCallTimeout; a call still running at the deadline has its
// instance killed. It waits for its turn first, no longer than ctx, and
// loads the file then: of those that wait none is held.
//
// After an error fn may still be running (a killed call returns when it
// notices): what fn writes is only to be read after a nil error, or under a
// lock.
func withPDF(ctx context.Context, f *docFile, fn func(inst pdfium.Pdfium, doc references.FPDF_DOCUMENT, pages int) error) error {
	data, err := turnPDF(ctx, f)
	if err != nil {
		return err
	}
	defer leavePDF()
	return onPDF(ctx, data, fn)
}

// turnPDF is takePDF, and f loaded: whoever has it without an error gives the
// reader back.
func turnPDF(ctx context.Context, f *docFile) ([]byte, error) {
	if _, err := pdfiumPool(); err != nil {
		return nil, err
	}
	if err := takePDF(ctx); err != nil {
		return nil, err
	}
	data, err := f.bytes(ctx)
	if err != nil {
		leavePDF()
	}
	return data, err
}

// onPDF is withPDF for one who has the reader already (takePDF).
func onPDF(ctx context.Context, data []byte, fn func(inst pdfium.Pdfium, doc references.FPDF_DOCUMENT, pages int) error) error {
	pool, err := pdfiumPool()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, pdfCallTimeout)
	defer cancel()
	inst, err := pool.GetInstanceWithContext(ctx)
	if err != nil {
		return fmt.Errorf("%w: %w", errPDFBusy, err)
	}
	defer docRoom.counts(min(pdfHeap, 96<<20+8*len(data)))()
	defer holdMemory()()
	done := make(chan error, 1)
	go pdfOn(inst, data, fn, done)
	select {
	case err := <-done:
		_ = inst.Close()
		return err
	case <-ctx.Done():
		_ = inst.Kill()
		go func() { // (once the killed call has noticed)
			<-done
			forget(inst)
		}()
		return fmt.Errorf("reading the PDF took too long (%v) — try fewer pages", pdfCallTimeout)
	}
}

// holdMemory has the garbage collected in time until what it returns is
// called. An instance's memory grows by being copied to a larger piece, and
// the pieces a large page leaves so came to more than a gigabyte before they
// were collected: with that the backend is near the 2 GiB a tile is killed at.
func holdMemory() func() {
	was := debug.SetMemoryLimit(-1)
	if was <= pdfHeap { // (it is run with less: GOMEMLIMIT)
		return func() {}
	}
	debug.SetMemoryLimit(pdfHeap)
	return func() { debug.SetMemoryLimit(was) }
}

// forget lets go of the memory of an instance that was killed, once the last
// call in it is over. go-pdfium keeps what a form is drawn with (drawFields)
// in a table of its own until that is closed, and the instance with it; in a
// killed one nothing is closed any more, and its memory, up to pdfMemPages,
// stayed for good. There is no call for this: it is taken out by its name.
func forget(inst pdfium.Pdfium) {
	defer func() { _ = recover() }() // (a go-pdfium that is made otherwise: then it stays)
	mem := reflect.ValueOf(inst.GetImplementation()).Elem().FieldByName("Module").MethodByName("Memory").Call(nil)[0]
	mem.Elem().Elem().FieldByName("Buffer").SetZero()
}

// pdfOn is withPDF's goroutine: it reports on done what pdfDo returns. The
// report is the last thing it does with inst, sent once the document is
// closed, on every path, a panic's too: withPDF closes inst the moment it
// has the report and, its lock released, the next PDF goes on — a document
// closed after the report was closed while Close tore its instance down
// (go-pdfium's calls read the instance without its lock; the race detector
// caught FPDF_CloseDocument against Close). Only a call still running at
// withPDF's deadline has its instance killed under it (Kill takes no lock,
// it is the last resort for a stuck call); its report nobody reads.
func pdfOn(inst pdfium.Pdfium, data []byte, fn func(inst pdfium.Pdfium, doc references.FPDF_DOCUMENT, pages int) error, done chan<- error) {
	done <- pdfDo(inst, data, fn)
}

// pdfDo opens data in inst, runs fn on the document and closes it; it
// returns once it is done with inst, a panic as an error.
func pdfDo(inst pdfium.Pdfium, data []byte, fn func(inst pdfium.Pdfium, doc references.FPDF_DOCUMENT, pages int) error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("the PDF reader failed: %v", r)
		}
	}()
	buf := data
	doc, err := inst.OpenDocument(&requests.OpenDocument{File: &buf})
	if err != nil {
		return pdfOpenErr(err)
	}
	defer inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document}) // (runs before the recover above, on a panic too)
	pc, err := inst.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil {
		return err
	}
	return fn(inst, doc.Document, pc.PageCount)
}

func pdfOpenErr(err error) error {
	s := err.Error()
	switch {
	case strings.Contains(strings.ToLower(s), "password"):
		return errPDFLocked
	case strings.Contains(strings.ToLower(s), "encryption"):
		return errPDFSealed
	case strings.Contains(strings.ToLower(s), "format"), strings.Contains(strings.ToLower(s), "file"):
		return fmt.Errorf("not a readable PDF (%v)", err)
	}
	return fmt.Errorf("the PDF doesn't open: %v", err)
}

// readPDF returns the text of the wanted pages (1-based; nil: all, up to
// pdfMaxPages) as "## Page N" sections, with what is typed onto the page and
// what is filled in where it has a form (docs_pdf_form.go), and the page count.
func readPDF(ctx context.Context, f *docFile, want func(int) bool) (string, int, error) {
	data, err := turnPDF(ctx, f)
	if err != nil {
		return "", 0, err
	}
	defer leavePDF()
	total, form := 0, enums.FPDF_FORMTYPE_NONE
	var at, noted []int // the pages, from 0; those with more on them than what is printed
	var texts, typed []string
	look := pdfNotesMost
	err = onPDF(ctx, data, func(inst pdfium.Pdfium, doc references.FPDF_DOCUMENT, pages int) error {
		total = pages
		if t, err := inst.FPDF_GetFormType(&requests.FPDF_GetFormType{Document: doc}); err == nil {
			form = t.FormType
		}
		for i := 0; i < min(pages, pdfMaxPages); i++ {
			if want != nil && !want(i+1) {
				continue
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			at = append(at, i)
			page := requests.Page{ByIndex: &requests.PageByIndex{Document: doc, Index: i}}
			t, err := inst.GetPageText(&requests.GetPageText{Page: page})
			on := ""
			if n, err := inst.FPDFPage_GetAnnotCount(&requests.FPDFPage_GetAnnotCount{Page: page}); err != nil || n.Count > 0 {
				if noted = append(noted, i); err == nil {
					on = typedOn(inst, page, min(n.Count, look))
					look = max(0, look-n.Count)
				}
			}
			typed = append(typed, on)
			if err != nil {
				texts = append(texts, fmt.Sprintf("(unreadable: %v)", err))
				continue
			}
			text := strings.TrimSpace(strings.ReplaceAll(t.Text, "\r\n", "\n"))
			texts = append(texts, orStr(text, "(no text on this page — a scan or a picture; doc_view shows it)"))
		}
		return nil
	})
	if err != nil {
		return "", 0, err
	}
	var b strings.Builder
	fields := map[int]string{}
	if form != enums.FPDF_FORMTYPE_NONE {
		note := ""
		fields, note = readForm(ctx, data, noted, form)
		b.WriteString(note)
	}
	for k, i := range at {
		fmt.Fprintf(&b, "## Page %d\n\n%s\n\n%s%s", i+1, texts[k], typed[k], fields[i])
	}
	return b.String(), total, nil
}

// renderPDFPage draws page (1-based) as a PNG for the model, its longer side
// at most pdfViewMaxPx: as a person is shown it (drawPage), what a form's
// fields hold too.
func renderPDFPage(ctx context.Context, f *docFile, page int) ([]byte, int, error) {
	var img *image.RGBA
	total := 0
	err := withPDF(ctx, f, func(inst pdfium.Pdfium, doc references.FPDF_DOCUMENT, pages int) error {
		total = pages
		if page < 1 || page > pages {
			return fmt.Errorf("page %d is out of range (the PDF has %d)", page, pages)
		}
		sz, err := inst.GetPageSize(&requests.GetPageSize{Page: requests.Page{ByIndex: &requests.PageByIndex{Document: doc, Index: page - 1}}})
		if err != nil {
			return err
		}
		dpi := float64(pdfViewDPI)
		if long := max(sz.Width, sz.Height) * dpi / 72; long > pdfViewMaxPx {
			dpi *= pdfViewMaxPx / long
		}
		img, err = drawPage(inst, doc, page-1, max(1, int(sz.Width*dpi/72)))
		return err
	})
	if err != nil {
		return nil, 0, err
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, 0, err
	}
	return buf.Bytes(), total, nil
}
