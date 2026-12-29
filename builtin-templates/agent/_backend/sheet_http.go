// sheet_http.go — GET /runs/{id}/sheet: a workbook among the session files, or
// a table in a text file (CSV, TSV), to look at (D442). The first answer has the workbook's sheets, the layout of
// one of them and its first rows; `from` asks for the rows after those,
// `sheet` for another sheet, `cell` for one cell with all of its text. Same
// access as /raw: a viewer of the run.
//
// A workbook that was read stays read for the pages that follow: held by its
// blob, which never changes (a text file: by what it holds), at most bookMaxHeld together and bookIdle after
// it was last looked at. Two are read at a time.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
	bookMaxHeld = 192 << 20
	bookIdle    = 5 * time.Minute
	bookTime    = 25 * time.Second // to open one and read a sheet of it
	sheetRev    = 1                // counts what the same file is answered with: an answer kept from before is then asked for again
)

// heldBook is a workbook being looked at.
type heldBook struct {
	mu   sync.Mutex
	b    *viewBook
	size int // what it takes, by the last page made from it
	used time.Time
}

type bookShelf struct {
	mu    sync.Mutex
	books map[string]*heldBook
	timer *time.Timer
}

var (
	books    = &bookShelf{books: map[string]*heldBook{}}
	booksSem = make(chan struct{}, 2)
)

// take is the workbook of a blob, there already or not (its b is then nil).
func (s *bookShelf) take(blob string) *heldBook {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.books[blob]
	if h == nil {
		h = &heldBook{}
		s.books[blob] = h
	}
	h.used = time.Now()
	if s.timer == nil {
		s.timer = time.AfterFunc(bookIdle, s.sweep)
	}
	return h
}

// keep notes what a workbook takes, and lets go of those looked at longest
// ago while all of them take too much.
func (s *bookShelf) keep(blob string, h *heldBook, size int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h.size = size
	for {
		all, oldest := 0, ""
		for k, x := range s.books {
			all += x.size
			if k != blob && x.size > 0 && (oldest == "" || x.used.Before(s.books[oldest].used)) {
				oldest = k
			}
		}
		if all <= bookMaxHeld || oldest == "" {
			return
		}
		delete(s.books, oldest)
	}
}

func (s *bookShelf) drop(blob string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.books, blob)
}

func (s *bookShelf) sweep() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, h := range s.books {
		if time.Since(h.used) >= bookIdle {
			delete(s.books, k)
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

// sheetReq is one request, read.
type sheetReq struct {
	sheet, from int // -1: the sheet the workbook opens at
	c, r        int // one cell (0: rows)
}

func parseSheetReq(r *http.Request) (q sheetReq, err error) {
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
	q.sheet, q.from = num("sheet", -1, 0), num("from", 1, 1)
	if s := v.Get("cell"); s != "" {
		if q.c, q.r = cellRef(s); q.c == 0 {
			err = fmt.Errorf("cell must be one cell, like B4")
		}
	}
	return q, err
}

func handleSheet(w http.ResponseWriter, r *http.Request) {
	q, err := parseSheetReq(r)
	if err != nil {
		xbin.WriteError(w, 400, err.Error())
		return
	}
	f := askedFile(w, r) // ?path=, and ?v= an earlier version (files_shown.go)
	if f == nil {
		return
	}
	kind := sheetKind(f)
	if kind == "" {
		xbin.WriteError(w, http.StatusUnsupportedMediaType, errSheetNot.Error())
		return
	}
	key := f.Blob
	if key == "" {
		key = "text " + shaHex([]byte(f.Content))
	}
	if kind == "csv" {
		key += " " + strings.ToLower(path.Ext(f.Path)) // (which decides what stands between the cells)
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%d|%s|%d|%v", sheetRev, key, f.Version, q))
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
	out, code, err := books.answer(ctx, key, f, kind, q)
	if err != nil {
		h.Del("ETag")
		h.Set("Cache-Control", "no-store")
		xbin.WriteError(w, code, err.Error())
		return
	}
	if p, ok := out.(*sheetPage); ok {
		p.Version = f.Version
	}
	xbin.WriteJSON(w, 200, out)
}

// answer is what q asks of file f, held under key, which is opened and read
// as far as that needs.
func (s *bookShelf) answer(ctx context.Context, key string, f *ReplFile, kind string, q sheetReq) (any, int, error) {
	h := s.take(key)
	if !lockWithin(ctx, &h.mu) {
		return nil, http.StatusServiceUnavailable, errors.New("still reading it: try again")
	}
	defer h.mu.Unlock()
	var data []byte // the file, loaded where there is something to read in it
	fail := func(err error) (any, int, error) {
		if h.b == nil {
			s.drop(key)
		}
		if ctx.Err() != nil {
			return nil, http.StatusServiceUnavailable, errors.New("it took too long to read")
		}
		return nil, http.StatusUnprocessableEntity, err
	}
	at := q.sheet
	if h.b != nil && at < 0 {
		at = h.b.active
	}
	if h.b == nil || at < len(h.b.sheets) && h.b.sheets[at].data == nil {
		select {
		case booksSem <- struct{}{}:
			defer func() { <-booksSem }()
		case <-ctx.Done():
			return fail(ctx.Err())
		}
		var err error
		if data, err = agent.fileBytes(ctx, f); err != nil {
			s.drop(key)
			return nil, http.StatusBadGateway, err
		}
	}
	if h.b == nil {
		open := openSheets
		if kind == "csv" {
			open = func(ctx context.Context, data []byte) (*viewBook, error) { return openTable(ctx, data, f.Path) }
		}
		b, err := open(ctx, data)
		if err != nil {
			return fail(err)
		}
		h.b = b
	}
	b := h.b
	if at < 0 {
		at = b.active
	}
	if at >= len(b.sheets) {
		return nil, http.StatusNotFound, fmt.Errorf("it has %d sheets", len(b.sheets))
	}
	if b.sheets[at].data == nil {
		if err := b.readSheet(ctx, data, b.sheets[at]); err != nil {
			return fail(err)
		}
		b.calculate(ctx, data, at)
	}
	defer func() { s.keep(key, h, b.held(at)) }()
	if q.c > 0 {
		return b.whole(at, q.c, q.r), 0, nil
	}
	p, err := b.page(ctx, at, q.from)
	if err != nil {
		return fail(err)
	}
	return p, 0, nil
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
