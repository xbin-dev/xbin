// files_pages.go — a PDF or a scan (TIFF) among the session files, to look
// at: GET /runs/{id}/pages answers how many pages it has and how large each
// is, so a reader can lay them all out before it has one; GET /runs/{id}/page
// answers one of them as a picture (pages_draw.go). Same access as /raw: a
// viewer of the run.
//
// A scan is read by a process of its own, a new one for each question
// (tiff_read.go, docproc.go). What follows is about PDFs.
//
// The PDF reader takes one document at a time and is the agent's too
// (doc_read, doc_view), and to open a document of a thousand pages takes a
// fifth of a second. So requests don't open it one by one. What is asked of
// a document goes in its queue; whoever finds nobody at work on it sets that
// going (work), and one opening serves the queue as it is and as it grows.
// The document is closed, and the reader free, as soon as
//
//   - nothing more is asked. A document read from page to page has the next
//     pageAhead pages drawn first: they are there when they are asked for,
//     and the last of them asked for has the next ones drawn (readOnLocked);
//   - somebody else waits for the reader, after the page in hand. The queue
//     then stands in line again, behind them. Of all the documents looked at
//     only one is in that line at a time, so an agent waits for a page or
//     two, never for a reader's scrolling.
//
// A request whose client is gone leaves the queue. Nothing here waits for a
// client with the reader in hand, and a drawn page is written as a file
// after its place at the reader went to the next one.
//
// Pages are kept by their file's blob, which never changes, their number and
// width: scrolling back is answered from memory.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/references"
	xbin "github.com/xbin-dev/xbin/sdk"
)

const (
	pageStint   = 10 * time.Second // of one opening, before the document is opened anew (with pageTime to open it and for the last job: under pdfCallTimeout)
	pageWait    = 45 * time.Second // for an answer, a turn at the reader included
	pageAhead   = 2
	pageKept    = 32 << 20
	pageRev     = 1 // counts what the same page is answered with (as sheetRev does)
	pageDefault = 1024
)

// pageWidths are the widths a page is drawn at.
var pageWidths = []int{256, 512, 1024, 1536, 2048}

// pageTime: to draw one page, or to measure them all.
var pageTime = 25 * time.Second

var (
	errPagesNot    = errors.New("not a PDF or a TIFF")
	errPagesLocked = errors.New("protected by a password")
	errPagesSealed = errors.New("protected: it can't be opened here")
	errPagesBroken = errors.New("damaged, or not a PDF")
	errPageSlow    = errors.New("it takes too long to read")
	errPagesBusy   = errors.New("still reading it: try again")
)

// errPageNone: it has no such page, only so many.
type errPageNone int

func (n errPageNone) Error() string {
	if n == 1 {
		return "it has 1 page"
	}
	return fmt.Sprintf("it has %d pages", int(n))
}

// errPagesNoReader: no file is at fault, there is nothing to read one with.
var errPagesNoReader = &docError{"PDFs can't be read here: what reads them doesn't start", http.StatusBadGateway}

// --- what is asked, and who sees to it --------------------------------------

// pageJob is one thing asked of a document: page n at width w, or with n 0
// the sizes of all. Several requests may wait for the same one.
type pageJob struct {
	key     string
	n, w    int
	waiting int // requests; with none left, and not begun, it is taken off
	over    bool
	done    chan struct{}
	out     []byte // (of n 0: a pageList)
	err     error
}

// pageDoc is a document something is asked of.
type pageDoc struct {
	ag      *Agent
	blob    string
	working bool
	queue   []*pageJob          // not begun yet
	jobs    map[string]*pageJob // those, and those begun and not over
	at      *pageJob            // the one the PDF reader is at
	opened  bool                // it did open, this time
	last    *pageJob            // the last page that was asked for…
	ahead   int                 // …how many after it were drawn unasked…
	on      bool                // …and whether that is to be done
	stop    context.CancelFunc  // ends the wait for the reader
}

type pageDesk struct {
	mu     sync.Mutex
	docs   map[string]*pageDoc
	kept   *blobCache
	turn   chan struct{} // of the documents here, the one that may stand in line for the reader…
	file   []byte        // …with its file: of them all, only that one's is in memory…
	fileOf string        // …and this is whose it is
	inLine atomic.Int32  // the others
	hands  chan struct{} // pages drawn and not yet written as a file: 48 MiB each, at worst
}

var pageDesks = &pageDesk{docs: map[string]*pageDoc{}, kept: newBlobCache(pageKept), turn: make(chan struct{}, 1), hands: make(chan struct{}, 2)}

func pageKey(blob string, n, w int) string { return fmt.Sprintf("%s|%d|%d", blob, n, w) }

// ask is page n of a document at width w as a picture, or with n 0 its
// pageList, from memory or once it is made.
func (d *pageDesk) ask(ctx context.Context, ag *Agent, blob string, n, w int) ([]byte, error) {
	key := pageKey(blob, n, w)
	d.mu.Lock()
	if out, ok := d.kept.get(key); ok {
		d.readOnLocked(ag, blob, n, w)
		d.mu.Unlock()
		return out, nil
	}
	doc := d.docLocked(ag, blob)
	j := doc.jobs[key]
	if j == nil {
		j = &pageJob{key: key, n: n, w: w, done: make(chan struct{})}
		doc.jobs[key] = j
		doc.queue = append(doc.queue, j)
	}
	j.waiting++
	d.startLocked(doc)
	d.mu.Unlock()
	select {
	case <-j.done:
		return j.out, j.err
	case <-ctx.Done():
		d.leave(doc, j)
		return nil, ctx.Err()
	}
}

func (d *pageDesk) docLocked(ag *Agent, blob string) *pageDoc {
	doc := d.docs[blob]
	if doc == nil {
		doc = &pageDoc{ag: ag, blob: blob, jobs: map[string]*pageJob{}}
		d.docs[blob] = doc
	}
	return doc
}

func (d *pageDesk) startLocked(doc *pageDoc) {
	if !doc.working {
		doc.working = true
		go d.work(doc)
	}
}

// readOnLocked: page n was there when it was asked for. Where it was the last
// one drawn ahead, those after it are drawn now, so that somebody who reads
// on never waits for one.
func (d *pageDesk) readOnLocked(ag *Agent, blob string, n, w int) {
	kept := func(key string) bool { _, ok := d.kept.get(key); return ok }
	pages, _ := d.kept.get(blob + "|pages")
	if all, _ := strconv.Atoi(string(pages)); n < 1 || n >= all || kept(pageKey(blob, n+1, w)) {
		return
	}
	doc := d.docLocked(ag, blob)
	if doc.working {
		return // it draws ahead by itself, or somebody waits for the reader
	}
	doc.last, doc.ahead, doc.on = &pageJob{n: n, w: w}, 0, true
	d.startLocked(doc)
}

// leave: one request less waits for j.
func (d *pageDesk) leave(doc *pageDoc, j *pageJob) {
	d.mu.Lock()
	defer d.mu.Unlock()
	j.waiting--
	if j.waiting > 0 || j.over {
		return
	}
	for i, q := range doc.queue {
		if q == j {
			doc.queue = append(doc.queue[:i:i], doc.queue[i+1:]...)
			delete(doc.jobs, j.key)
			break
		}
	}
	if len(doc.queue) == 0 && doc.stop != nil {
		doc.stop()
	}
}

// end answers j, once.
func (d *pageDesk) end(doc *pageDoc, j *pageJob, out []byte, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.endLocked(doc, j, out, err)
}

func (d *pageDesk) endLocked(doc *pageDoc, j *pageJob, out []byte, err error) {
	if doc.at == j {
		doc.at = nil
	}
	if j.over {
		return
	}
	j.over, j.out, j.err = true, out, err
	if err == nil {
		d.kept.put(j.key, out)
	}
	delete(doc.jobs, j.key)
	close(j.done)
	d.tidy(doc)
}

// tidy forgets a document nothing is asked of any more.
func (d *pageDesk) tidy(doc *pageDoc) {
	if !doc.working && len(doc.jobs) == 0 && d.docs[doc.blob] == doc {
		delete(d.docs, doc.blob)
	}
}

// --- at work -------------------------------------------------------------------

// work opens a document, again where it had to be closed in between, until
// its queue is empty.
func (d *pageDesk) work(doc *pageDoc) {
	for more := true; more; {
		d.inLine.Add(1)
		d.turn <- struct{}{}
		d.inLine.Add(-1)
		d.open(doc)
		d.mu.Lock()
		doc.on = false
		if more = len(doc.queue) > 0; !more {
			doc.working = false
			d.tidy(doc)
			d.file, d.fileOf = nil, ""
		}
		d.mu.Unlock()
		<-d.turn
	}
}

// open is one opening of a document: at least one job of its queue is over
// after it, or the queue is empty.
func (d *pageDesk) open(doc *pageDoc) {
	wait, stop := context.WithCancel(context.Background())
	defer stop()
	d.mu.Lock()
	if len(doc.queue) == 0 && !doc.on {
		d.mu.Unlock()
		return
	}
	doc.stop = stop
	d.mu.Unlock()
	err := d.load(wait, doc)
	if err == nil {
		err = takePDF(wait)
	}
	d.mu.Lock()
	doc.stop, doc.opened = nil, false
	if err != nil {
		if wait.Err() == nil { // (else: nobody waits any more)
			d.failLocked(doc, err)
		}
		d.mu.Unlock()
		return
	}
	d.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	watch := time.AfterFunc(pageTime, cancel) // set anew for every job: serve
	err = onPDF(ctx, d.file, func(inst pdfium.Pdfium, ref references.FPDF_DOCUMENT, pages int) error {
		d.serve(ctx, doc, watch, inst, ref, pages)
		return nil
	})
	watch.Stop()
	late := ctx.Err() != nil
	cancel() // from here on serve, if it is still in a call, begins nothing more
	leavePDF()
	d.mu.Lock()
	defer d.mu.Unlock()
	j := doc.at // begun and not over: a call that didn't come back, or the library failed in it
	switch {
	case late:
		err = errPageSlow
	case j != nil && j.n == 0:
		err = errPagesBroken
	case j != nil:
		err = errPageDraw
	}
	switch {
	case j != nil:
		d.endLocked(doc, j, nil, err)
	case !doc.opened: // (then err is why)
		d.failLocked(doc, err)
	}
}

// load has the document's file at hand, and what reads it.
func (d *pageDesk) load(ctx context.Context, doc *pageDoc) error {
	if d.fileOf != doc.blob {
		d.file, d.fileOf = nil, "" // (the last one's, before there are two)
		data, err := doc.ag.readBlob(ctx, doc.blob)
		if err != nil {
			return err
		}
		d.file, d.fileOf = data, doc.blob
	}
	if _, err := pdfiumPool(); err != nil {
		logf("%v", err)
		return errPagesNoReader
	}
	return nil
}

// failLocked answers all of a document's queue with err.
func (d *pageDesk) failLocked(doc *pageDoc, err error) {
	queue := doc.queue
	doc.queue = nil
	for _, j := range queue {
		d.endLocked(doc, j, nil, err)
	}
}

// next is the job to do now: the first of the queue; with none there, a page
// after the last one, for somebody who reads on. nil: close the document.
func (d *pageDesk) next(ctx context.Context, doc *pageDoc, pages int) *pageJob {
	d.mu.Lock()
	defer d.mu.Unlock()
	if ctx.Err() != nil { // this opening is over: open has answered for it
		return nil
	}
	if !doc.opened {
		doc.opened = true
		d.kept.put(doc.blob+"|pages", []byte(strconv.Itoa(pages)))
	}
	if len(doc.queue) > 0 {
		j := doc.queue[0]
		doc.queue = doc.queue[1:]
		doc.at = j
		if j.n > 0 {
			doc.last, doc.ahead, doc.on = j, 0, true
		}
		return j
	}
	l := doc.last
	if !doc.on || l.n > 1 && !d.has(doc, l.n-1, l.w) { // it was opened in the middle, or jumps about
		return nil
	}
	for doc.ahead < pageAhead && l.n+doc.ahead < pages {
		doc.ahead++
		if n := l.n + doc.ahead; !d.has(doc, n, l.w) {
			j := &pageJob{key: pageKey(doc.blob, n, l.w), n: n, w: l.w, done: make(chan struct{})}
			doc.jobs[j.key], doc.at = j, j
			return j
		}
	}
	return nil
}

// has: that page is kept, or being made.
func (d *pageDesk) has(doc *pageDoc, n, w int) bool {
	key := pageKey(doc.blob, n, w)
	if doc.jobs[key] != nil {
		return true
	}
	_, ok := d.kept.get(key)
	return ok
}

// serve does a document's jobs while it is open. A page that can't be drawn is
// the last: it may have used up the instance's memory, and in that no other
// page can be drawn either.
func (d *pageDesk) serve(ctx context.Context, doc *pageDoc, watch *time.Timer, inst pdfium.Pdfium, ref references.FPDF_DOCUMENT, pages int) {
	begun := time.Now()
	for {
		j := d.next(ctx, doc, pages)
		if j == nil {
			return
		}
		watch.Reset(pageTime)
		switch {
		case j.n == 0:
			out, err := measurePages(ctx, inst, ref, pages)
			d.end(doc, j, out, err)
		case j.n > pages:
			d.end(doc, j, nil, errPageNone(pages))
		case !d.draw(ctx, doc, j, inst, ref):
			return
		}
		if time.Since(begun) > pageStint || pdfInLine.Load() > 0 || d.inLine.Load() > 0 {
			return
		}
	}
}

// draw draws a page and has it written as a file while the next is drawn;
// false: it can't be drawn.
func (d *pageDesk) draw(ctx context.Context, doc *pageDoc, j *pageJob, inst pdfium.Pdfium, ref references.FPDF_DOCUMENT) bool {
	d.hands <- struct{}{}
	handed := false
	defer func() { // (deferred: drawPage may panic, and open answers for that)
		if !handed {
			<-d.hands
		}
	}()
	m, err := drawPage(inst, ref, j.n-1, j.w)
	if err != nil {
		err = errPageDraw
		if ctx.Err() != nil { // (a killed call may be back here before open has answered for it)
			err = errPageSlow
		}
		d.end(doc, j, nil, err)
		return false
	}
	d.mu.Lock()
	if doc.at == j { // (not so once open has given it up)
		doc.at = nil
	}
	d.mu.Unlock()
	handed = true
	go func() {
		var out []byte
		err := errPageDraw
		defer func() {
			_ = recover() // the picture's encoder: then err stands
			<-d.hands
			d.end(doc, j, out, err)
		}()
		out, err = encodePage(m)
	}()
	return true
}

// --- the routes -----------------------------------------------------------------

func isPDF(f *ReplFile) bool { return f.Binary && docKind(f.Path, f.Mime, nil) == "pdf" }

func isScan(f *ReplFile) bool {
	return f.Binary && (f.Mime == "image/tiff" || scanName.MatchString(f.Path))
}

var scanName = regexp.MustCompile(`(?i)\.tiff?$`)

// asScan is a TIFF as a document. Who looks at one asks for two of its pages
// at once, so its reader has half of the room at the most, and enough: it
// holds the file, and of a page a row or a strip.
func (ag *Agent) asScan(f *ReplFile) docFile {
	d := ag.asDoc(f)
	d.mem = min(d.mem, roomSize/2)
	return d
}

// pageAnswer is page n of a file at width w as a picture, or with n 0 its
// pageList.
func pageAnswer(ctx context.Context, f *ReplFile, n, w int) ([]byte, error) {
	switch {
	case f.Bytes == 0:
		return nil, errDocEmpty
	case !isScan(f):
		return pageDesks.ask(ctx, agent, f.Blob, n, w)
	}
	key := pageKey(f.Blob, n, w)
	if out, ok := pageDesks.kept.get(key); ok {
		return out, nil
	}
	var said json.RawMessage
	out, err := docOnce(ctx, agent.asScan(f), personsTurn, "scan", scanAsk{N: n, W: w}, &said)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		out = said
	}
	pageDesks.kept.put(key, out)
	return out, nil
}

// askedPages is the file a request names, its answer's tag set; nil: it was
// answered (304 included).
func askedPages(w http.ResponseWriter, r *http.Request, what string) *ReplFile {
	f := askedFile(w, r) // ?path=, and ?v= an earlier version (files_shown.go)
	if f == nil {
		return nil
	}
	if !isPDF(f) && !isScan(f) {
		xbin.WriteError(w, http.StatusUnsupportedMediaType, errPagesNot.Error())
		return nil
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%d|%s|%d|%s", pageRev, f.Blob, f.Version, what))
	etag := `"pg-` + hex.EncodeToString(sum[:12]) + `"`
	h := w.Header()
	h.Set("ETag", etag)
	h.Set("Cache-Control", "private, no-cache")
	if match := r.Header.Get("If-None-Match"); match != "" && strings.Contains(match, etag) {
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	return f
}

// refusePages answers with why there is nothing to show.
func refusePages(w http.ResponseWriter, r *http.Request, f *ReplFile, err error) {
	if r.Context().Err() != nil {
		return // the client is gone
	}
	h := w.Header()
	h.Del("ETag")
	h.Set("Cache-Control", "no-store")
	code := http.StatusUnprocessableEntity
	var none errPageNone
	var said *docError
	switch {
	case errors.As(err, &none):
		code = http.StatusNotFound
	case errors.As(err, &said), errors.Is(err, errNotLoaded), isScan(f):
		docRefuse(w, err)
		return
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, errPDFBusy):
		code, err = http.StatusServiceUnavailable, errPagesBusy
	case errors.Is(err, errPDFLocked):
		err = errPagesLocked
	case errors.Is(err, errPDFSealed):
		err = errPagesSealed
	case errors.Is(err, errPageDraw), errors.Is(err, errPageSlow):
	default:
		err = errPagesBroken
	}
	xbin.WriteError(w, code, err.Error())
}

func handlePages(w http.ResponseWriter, r *http.Request) {
	f := askedPages(w, r, "sizes")
	if f == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), pageWait)
	defer cancel()
	out, err := pageAnswer(ctx, f, 0, 0)
	if err != nil {
		refusePages(w, r, f, err)
		return
	}
	var l pageList
	if err := json.Unmarshal(out, &l); err != nil {
		refusePages(w, r, f, err)
		return
	}
	l.Version = f.Version
	xbin.WriteJSON(w, 200, l)
}

func handlePage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	num := func(name string, def int) (int, bool) {
		s := q.Get(name)
		if s == "" {
			return def, true
		}
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			xbin.WriteError(w, 400, name+" must be a number, 1 or more")
			return 0, false
		}
		return n, true
	}
	n, ok := num("n", 1)
	if !ok {
		return
	}
	wide, ok := num("w", pageDefault)
	if !ok {
		return
	}
	wide = pageWidths[min(sort.SearchInts(pageWidths, wide), len(pageWidths)-1)]
	f := askedPages(w, r, fmt.Sprintf("%d|%d", n, wide))
	if f == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), pageWait)
	defer cancel()
	out, err := pageAnswer(ctx, f, n, wide)
	if err != nil {
		refusePages(w, r, f, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", http.DetectContentType(out)) // (a PNG or a JPEG: its first bytes say it)
	h.Set("Content-Length", strconv.Itoa(len(out)))
	h.Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(out)
}
