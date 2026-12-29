// sheet_http.go — GET /runs/{id}/sheet: a workbook among the session files, or
// a table in a text file (CSV, TSV), to look at (D442). The first answer has
// the workbook's sheets, the layout of one of them and its first rows; `from`
// asks for the rows after those, `sheet` for another sheet, `cell` for one
// cell with all of its text. Same access as /raw: a viewer of the run.
//
// A workbook is read by a process of its own (docproc.go), which stays for
// the pages that follow: found by the file's blob, which never changes (a
// text file: by what it holds), at most bookMost of them, bookMaxHeld of
// memory between them, bookIdle after they were last asked. What is answered
// goes to the client as that process wrote it.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

const (
	bookMost    = 4
	bookMaxHeld = 384 << 20
	bookIdle    = 5 * time.Minute
	bookTime    = 25 * time.Second // to open one and read a sheet of it
	sheetRev    = 1                // counts what the same file is answered with: an answer kept from before is then asked for again
)

var errSheetNone = &docError{"there is no such sheet", http.StatusNotFound}

// heldBook is a workbook being looked at: the process that has it.
type heldBook struct {
	mu   sync.Mutex // held while it is asked
	p    *docProc   // nil: not started, or gone
	size int        // what it takes, by its last answer
	used time.Time
}

type bookShelf struct {
	mu    sync.Mutex
	books map[string]*heldBook
	timer *time.Timer
}

var (
	books    = &bookShelf{books: map[string]*heldBook{}}
	booksSem = make(chan struct{}, 4) // questions answered at a time
)

func (s *bookShelf) take(key string) *heldBook {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.books[key]
	if h == nil {
		h = &heldBook{}
		s.books[key] = h
	}
	h.used = time.Now()
	if s.timer == nil {
		s.timer = time.AfterFunc(bookIdle, s.sweep)
	}
	return h
}

// keep notes what a workbook takes, and lets go of those looked at longest
// ago while there are too many, or all of them take too much.
func (s *bookShelf) keep(key string, h *heldBook, size int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h.size = size
	busy := map[string]bool{key: true}
	for {
		all, oldest := 0, ""
		for k, x := range s.books {
			all += x.size
			if !busy[k] && (oldest == "" || x.used.Before(s.books[oldest].used)) {
				oldest = k
			}
		}
		if oldest == "" || len(s.books) <= bookMost && all <= bookMaxHeld {
			return
		}
		if !s.letGo(oldest) {
			busy[oldest] = true
		}
	}
}

// letGo ends a workbook's process, unless it is being asked something. The
// shelf is locked.
func (s *bookShelf) letGo(key string) bool {
	h := s.books[key]
	if !h.mu.TryLock() {
		return false
	}
	defer h.mu.Unlock()
	h.gone()
	delete(s.books, key)
	return true
}

func (h *heldBook) gone() {
	if h.p != nil {
		h.p.close()
		h.p = nil
	}
	h.size = 0
}

func (s *bookShelf) sweep() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, h := range s.books {
		if time.Since(h.used) >= bookIdle {
			s.letGo(k)
		}
	}
	s.timer = nil
	if len(s.books) > 0 {
		s.timer = time.AfterFunc(bookIdle, s.sweep)
	}
}

// sheetKind is what GET /sheet can show a session file as: "xlsx" (.xlsm,
// .xltx and .xltm too), "csv" (.tsv), or "" where it can't.
func sheetKind(f *ReplFile) string {
	switch k := docKind(f.Path, f.Mime, nil); {
	case k == "csv", k == "xlsx" && f.Binary:
		return k
	case f.Binary && strings.HasSuffix(strings.ToLower(f.Path), ".xltm"):
		return "xlsx"
	}
	return ""
}

func parseSheetAsk(r *http.Request) (q sheetAsk, err error) {
	v := r.URL.Query()
	num := func(name string, def, least int) int {
		s := v.Get(name)
		if s == "" {
			return def
		}
		n, e := strconv.Atoi(s)
		if e != nil || n < least {
			err = fmt.Errorf("%s must be a number, %d or more", name, least)
		}
		return n
	}
	q.Sheet, q.From = num("sheet", -1, 0), num("from", 1, 1)
	if s := v.Get("cell"); s != "" {
		if q.C, q.R = cellRef(s); q.C == 0 {
			err = fmt.Errorf("cell must be one cell, like B4")
		}
	}
	return q, err
}

func handleSheet(w http.ResponseWriter, r *http.Request) {
	q, err := parseSheetAsk(r)
	if err != nil {
		xbin.WriteError(w, 400, err.Error())
		return
	}
	f := askedFile(w, r) // ?path=, and ?v= an earlier version (files_shown.go)
	if f == nil {
		return
	}
	q.Version = f.Version
	if q.Kind = sheetKind(f); q.Kind == "" {
		xbin.WriteError(w, http.StatusUnsupportedMediaType, errSheetNot.Error())
		return
	}
	key := f.Blob
	if key == "" {
		key = "text " + shaHex([]byte(f.Content))
	}
	if q.Kind == "csv" {
		key += " " + strings.ToLower(path.Ext(f.Path)) // (which decides what stands between the cells)
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%d|%s|%+v", sheetRev, key, q))
	etag := `"sh-` + hex.EncodeToString(sum[:12]) + `"`
	h := w.Header()
	h.Set("ETag", etag)
	h.Set("Cache-Control", "private, no-cache")
	if match := r.Header.Get("If-None-Match"); match != "" && strings.Contains(match, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), bookTime)
	defer cancel()
	out, late, err := books.answer(ctx, key, f, q)
	if err != nil {
		h.Del("ETag")
		h.Set("Cache-Control", "no-store")
		docRefuse(w, err)
		return
	}
	if late { // what comes of the same question a moment later is another answer
		h.Del("ETag")
		h.Set("Cache-Control", "no-store")
	}
	h.Set("Content-Type", "application/json")
	_, _ = w.Write(out)
}

// docRefuse answers with why a document isn't shown.
func docRefuse(w http.ResponseWriter, err error) {
	var e *docError
	switch {
	case errors.As(err, &e):
		xbin.WriteError(w, e.Code, e.Msg)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		xbin.WriteError(w, http.StatusServiceUnavailable, "it took too long to read")
	default:
		xbin.WriteError(w, http.StatusBadGateway, err.Error())
	}
}

// answer is what q asks of file f, held under key, as its process says it.
func (s *bookShelf) answer(ctx context.Context, key string, f *ReplFile, q sheetAsk) (out json.RawMessage, late bool, err error) {
	h := s.take(key)
	if !lockWithin(ctx, &h.mu) {
		return nil, false, ctx.Err()
	}
	defer h.mu.Unlock()
	select {
	case booksSem <- struct{}{}:
		defer func() { <-booksSem }()
	case <-ctx.Done():
		return nil, false, ctx.Err()
	}
	doc := docFile{Name: f.Path, Mime: f.Mime}
	load := func() (err error) {
		if doc.data == nil {
			doc.data, err = agent.fileBytes(ctx, f)
		}
		return err
	}
	ask := func() (said sheetSaid, err error) {
		had := h.p != nil
		for {
			if h.p == nil {
				if err = load(); err != nil {
					return said, err
				}
				if h.p, err = startDoc(ctx, doc); err != nil {
					h.p = nil
					return said, err
				}
			}
			if _, err = h.p.ask(ctx, "sheet", q, nil, &said); err == nil {
				return said, nil
			}
			var e *docError
			if !errors.As(err, &e) || errors.Is(err, errDocStopped) {
				h.gone()
			}
			if !had || !errors.Is(err, errDocStopped) {
				return said, err
			}
			had = false // (it was ended between two questions: the tile was short of memory. Once more)
		}
	}
	said, err := ask()
	if err != nil {
		if h.p != nil && said.Size == 0 && h.size == 0 {
			h.gone() // (it was never opened: there is nothing to stay for)
		}
		return nil, false, err
	}
	s.keep(key, h, said.Size)
	return said.Answer, said.Late, nil
}

// held is about what the workbook takes in memory; its other sheets are let
// go of where that is too much for one.
func (b *viewBook) held(at int) int {
	size := b.textSize + 1<<20
	for _, sh := range b.sheets {
		if sh.data != nil {
			size += sh.data.size()
		}
	}
	for i, sh := range b.sheets { // (a table has one sheet: it is never without)
		if size > bookMaxHeld/2 && i != at && sh.data != nil {
			size -= sh.data.size()
			sh.data = nil
		}
	}
	return size
}

// lockWithin locks mu, or gives up when ctx is done.
func lockWithin(ctx context.Context, mu *sync.Mutex) bool {
	for wait := time.Millisecond; !mu.TryLock(); wait = min(2*wait, 50*time.Millisecond) {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(wait):
		}
	}
	return true
}
