// sheet_http.go — GET /runs/{id}/sheet: a workbook among the session files, or
// a table in a text file (CSV, TSV), to look at (D442). The first answer has
// the workbook's sheets, the layout of one of them and its first rows; `from`
// asks for the rows after those, `sheet` for another sheet, `cell` for one
// cell with all of its text. Same access as /raw: a viewer of the run.
//
// A workbook is read by a process of its own (docproc.go), which stays for
// the pages that follow: found by the file's blob, which never changes (a
// text file: by what it holds), at most bookMost of them, bookIdle after they
// were last asked, and less when others want for memory (docRoom): while it
// reads it may take what its size asks for, and from then on it counts for
// what it takes. What is answered goes to the client as that process wrote it.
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
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

const (
	bookMost  = 4
	bookIdle  = 5 * time.Minute
	bookTime  = 25 * time.Second // to open one and read a sheet of it
	bookLeast = 32 << 20         // what one counts for at least
	sheetRev  = 2                // counts what the same file is answered with: an answer kept from before is then asked for again
)

var errSheetNone = &docError{"there is no such sheet", http.StatusNotFound}

// heldBook is a workbook being looked at: the process that has it.
type heldBook struct {
	mu   sync.Mutex // held while it is asked
	p    *docProc   // nil: not started, or gone
	room int        // what it has of docRoom
	read []int      // the sheets it has read
	main int        // the sheet it opens at (-1: not known yet)
	used time.Time  // (the shelf's lock)
}

type bookShelf struct {
	mu    sync.Mutex
	books map[string]*heldBook
	timer *time.Timer
}

var books = &bookShelf{books: map[string]*heldBook{}}

// have is the workbook of key, there already or not, locked for a question.
func (s *bookShelf) have(ctx context.Context, key string) (*heldBook, error) {
	for {
		s.mu.Lock()
		h := s.books[key]
		if h == nil {
			h = &heldBook{main: -1}
			s.books[key] = h
		}
		h.used = time.Now()
		s.watchLocked()
		s.mu.Unlock()
		if !lockWithin(ctx, &h.mu) {
			return nil, ctx.Err()
		}
		s.mu.Lock()
		is := s.books[key] == h
		s.mu.Unlock()
		if is {
			return h, nil
		}
		h.mu.Unlock() // (let go of while this waited: what was started there, nobody would end)
	}
}

// watchLocked has the shelf looked through when the workbook that was asked
// longest ago has been there long enough.
func (s *bookShelf) watchLocked() {
	if s.timer != nil || len(s.books) == 0 {
		return
	}
	first := time.Now()
	for _, h := range s.books {
		if h.used.Before(first) {
			first = h.used
		}
	}
	s.timer = time.AfterFunc(max(time.Second, time.Until(first.Add(bookIdle))), func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		for k, h := range s.books {
			if time.Since(h.used) >= bookIdle {
				s.letGoLocked(k)
			}
		}
		s.timer = nil
		s.watchLocked()
	})
}

// letGoLocked ends a workbook's process, unless it is being asked something.
func (s *bookShelf) letGoLocked(key string) bool {
	h := s.books[key]
	if !h.mu.TryLock() {
		return false
	}
	defer h.mu.Unlock()
	h.gone()
	delete(s.books, key)
	return true
}

// tidy lets go of the workbooks asked longest ago while there are too many,
// or while somebody waits for memory. keep: this one only then, last of all.
// (Whoever has asked a workbook something calls it: the one who waits
// couldn't have it let go of meanwhile.)
func (s *bookShelf) tidy(keep string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	order := docKeys(s.books)
	sort.SliceStable(order, func(i, j int) bool { return s.books[order[i]].used.Before(s.books[order[j]].used) })
	for _, k := range order {
		if len(s.books) <= bookMost && !docRoom.short() {
			return
		}
		if k != keep || docRoom.short() {
			s.letGoLocked(k)
		}
	}
}

// take has the workbook count for n of what the readers have together. What
// it had until then is given back first: two that each kept a little and
// waited for the rest would wait for each other.
func (h *heldBook) take(ctx context.Context, n int) error {
	if n <= h.room {
		return nil
	}
	docRoom.give(h.room)
	h.room = 0
	if err := docRoom.take(ctx, n, func() { books.tidy("") }); err != nil {
		h.gone()
		return err
	}
	h.room = n
	return nil
}

func (h *heldBook) gone() {
	if h.p != nil {
		h.p.close()
		h.p = nil
	}
	docRoom.give(h.room)
	h.room, h.read = 0, nil
}

// ask puts a question to the workbook's process, which is started for the
// first, and is gone after an answer that ended it.
func (h *heldBook) ask(ctx context.Context, f *ReplFile, q sheetAsk) (said sheetSaid, err error) {
	at := q.Sheet
	if at < 0 {
		at = h.main
	}
	if h.p == nil || !slices.Contains(h.read, at) {
		if err := h.take(ctx, docMem(f.Bytes)); err != nil {
			return said, err
		}
	}
	if h.p == nil {
		if h.p, err = startDoc(ctx, agent.asDoc(f)); err != nil {
			h.p = nil
			h.gone()
			return said, err
		}
	}
	if _, err = h.p.ask(ctx, "sheet", q, &said); err != nil {
		if e := (*docError)(nil); !errors.As(err, &e) || docEnded(err) || len(h.read) == 0 {
			h.gone() // (or it can't be opened: there is nothing to stay for)
		}
		return said, err
	}
	h.read = slices.Clone(said.Read[:min(len(said.Read), docMaxEntries)]) // (a workbook has no more sheets than parts)
	if q.Sheet < 0 {
		h.main = said.Sheet
	}
	takes := h.p.takes()
	if takes == 0 {
		takes = said.Size
	}
	if takes = max(bookLeast, takes); takes < h.room {
		docRoom.give(h.room - takes)
		h.room = takes
	}
	return said, nil
}

// sheetKind is what GET /sheet can show a session file as: "xlsx", "csv"
// (.tsv too), or "" where it can't.
func sheetKind(f *ReplFile) string {
	if k := docKind(f.Path, f.Mime, nil); k == "csv" || k == "xlsx" && f.Binary {
		return k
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
		xbin.WriteError(w, http.StatusServiceUnavailable, "it takes too long to read")
	default:
		xbin.WriteError(w, http.StatusBadGateway, err.Error())
	}
}

// answer is what q asks of file f, held under key, as its process says it;
// late: it isn't the last word on it.
func (s *bookShelf) answer(ctx context.Context, key string, f *ReplFile, q sheetAsk) (out json.RawMessage, late bool, err error) {
	h, err := s.have(ctx, key)
	if err != nil {
		return nil, false, err
	}
	defer s.tidy(key)
	defer h.mu.Unlock()
	// who asked may leave: the workbook is others' too, and finishes its answer
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), bookTime)
	defer cancel()
	was := h.p != nil
	said, err := h.ask(ctx, f, q)
	if was && docEnded(err) && ctx.Err() == nil {
		said, err = h.ask(ctx, f, q) // (it was ended between two questions: the tile was short of memory. Once more)
	}
	return said.Answer, said.Late, err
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
		if size > docRoomSize/4 && i != at && sh.data != nil {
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
