// sheet_http.go — GET /runs/{id}/sheet: a workbook among the session files, or
// a table in a text file (CSV, TSV), to look at (D442). The first answer has
// the workbook's sheets, the layout of one of them and its first rows; `from`
// asks for the rows after those, `sheet` for another sheet, `cell` for one
// cell with all of its text. Same access as /raw: a viewer of the run.
//
// A workbook is read by a process of its own (docproc.go), which stays for
// the pages that follow: found by the file's blob, which never changes (a
// text file: by its name and what it holds), at most bookMost of them, for
// bookIdle after they were last asked, and less when others want for memory
// (docroom.go): while it reads it may take what its size asks for, and from
// then on it counts for what it takes. What is answered goes to the client as
// that process wrote it.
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
	bookMost  = 12
	bookIdle  = 5 * time.Minute
	bookLeast = 32 << 20 // what one counts for at least
	bookNear  = 64 << 20 // about as much as what one takes changes by itself
	sheetRev  = 2        // counts what the same file is answered with: an answer kept from before is then asked for again
)

var errSheetNone = &docError{"there is no such sheet", http.StatusNotFound}

// heldBook is a workbook being looked at: the process that has it.
type heldBook struct {
	mu   sync.Mutex // held while it is asked
	p    *docProc   // nil: not started, or gone
	read []int      // the sheets it has read
	main int        // the sheet it opens at (-1: not known yet)
	room docShare   // what it has of docRoom

	// the shelf's lock:
	used time.Time
	want int // how many wait to ask it something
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
		h.want++
		s.watchLocked()
		s.mu.Unlock()
		got := lockWithin(ctx, &h.mu)
		s.mu.Lock()
		h.want--
		is := s.books[key] == h
		s.mu.Unlock()
		switch {
		case !got:
			return nil, whyOver(ctx)
		case is:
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
		for _, k := range s.idleLocked() {
			if time.Since(s.books[k].used) >= bookIdle {
				s.endLocked(k)
			} else {
				s.books[k].mu.Unlock()
			}
		}
		s.timer = nil
		s.watchLocked()
	})
}

// idleLocked are the workbooks that nobody is asking anything, or is about
// to, those asked longest ago first. They are locked: endLocked ends one, or
// its lock is to be let go of.
func (s *bookShelf) idleLocked() []string {
	var idle []string
	for _, k := range docKeys(s.books) {
		if h := s.books[k]; h.want == 0 && !docRoom.isDue(&h.room) && h.mu.TryLock() {
			idle = append(idle, k)
		}
	}
	sort.SliceStable(idle, func(i, j int) bool { return s.books[idle[i]].used.Before(s.books[idle[j]].used) })
	return idle
}

// endLocked ends the process of a workbook idleLocked has named.
func (s *bookShelf) endLocked(key string) {
	h := s.books[key]
	h.gone()
	delete(s.books, key)
	h.mu.Unlock()
}

// tidy is called after every answer: at most bookMost workbooks stay, that
// one (key) among them, and none that couldn't be opened.
func (s *bookShelf) tidy(key string) {
	s.mu.Lock()
	idle := s.idleLocked()
	open := len(s.books)
	for _, k := range idle {
		if s.books[k].p == nil {
			open--
		}
	}
	for _, k := range idle {
		switch h := s.books[k]; {
		case h.p == nil:
			s.endLocked(k)
		case open > bookMost && k != key:
			s.endLocked(k)
			open--
		default:
			h.mu.Unlock()
		}
	}
	s.mu.Unlock()
	s.makeWay()
}

// makeWay ends idle workbooks, those asked longest ago first, where the next
// in docRoom's line can begin then. Where they don't have enough together,
// that one waits for a reading to be over, and whose pages would have to be
// read anew for nothing are spared it; and so is the workbook that the next
// one is to read more of.
func (s *bookShelf) makeWay() {
	if lacks, _ := docRoom.next(); lacks == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	idle := s.idleLocked()
	spared := map[*docShare]bool{} // (also once its turn has come)
	for i, k := range idle {
		lacks, has := docRoom.next()
		spared[has] = true
		have := 0
		for _, k := range idle[i:] {
			if h := s.books[k]; !spared[&h.room] {
				have += h.room.n
			}
		}
		if h := s.books[k]; lacks == 0 || lacks > have || spared[&h.room] {
			h.mu.Unlock()
		} else {
			s.endLocked(k)
		}
	}
}

// wanted: somebody waits to ask h something.
func (s *bookShelf) wanted(h *heldBook) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return h.want > 0
}

// gone ends the process, if there is one, and gives back what it had.
func (h *heldBook) gone() {
	if h.p != nil {
		h.p.close()
		h.p = nil
	}
	docRoom.set(&h.room, 0)
	h.read = nil
}

// has: q is about a sheet that was read, which takes no more room.
func (h *heldBook) has(q sheetAsk) bool {
	at := q.Sheet
	if at < 0 {
		at = h.main
	}
	return h.p != nil && slices.Contains(h.read, at)
}

// ask puts a question to the workbook's process, which is started for the
// first, and is gone after an answer that ended it.
func (h *heldBook) ask(ctx context.Context, f *ReplFile, q sheetAsk) (said sheetSaid, err error) {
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
			return said, err
		}
	} else {
		h.read = slices.Clone(said.Read[:min(len(said.Read), docMaxEntries)]) // (a workbook has no more sheets than parts)
		if q.Sheet < 0 {
			h.main = said.Sheet
		}
	}
	takes := h.p.takes()
	if takes == 0 {
		takes = said.Size
	}
	docRoom.set(&h.room, max(bookLeast, takes))
	return said, err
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
		key += " " + path.Base(f.Path) // (its one sheet has that name, and its ending decides what stands between the cells)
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
	out, passing, err := books.answer(r.Context(), key, f, q)
	if err != nil {
		h.Del("ETag")
		h.Set("Cache-Control", "no-store")
		docRefuse(w, err)
		return
	}
	if passing { // what comes of the same question a moment later, or tomorrow, is another answer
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
		xbin.WriteError(w, errDocBusy.Code, errDocBusy.Msg)
	case errors.Is(err, errNotLoaded):
		xbin.WriteError(w, http.StatusBadGateway, errNotLoaded.Error())
	default:
		logf("a document isn't shown: %v", err)
		xbin.WriteError(w, errDocNoReader.Code, errDocNoReader.Msg)
	}
}

// answer is what q asks of file f, held under key, as its process says it;
// passing: it isn't the last word on it, or the clock's.
//
// Who asks waits for their turn with it and for room, and leaves both when
// they are gone. A reading that has begun goes on without them, for whoever
// comes next, unless somebody else waits for the room.
func (s *bookShelf) answer(ctx context.Context, key string, f *ReplFile, q sheetAsk) (out json.RawMessage, passing bool, err error) {
	turn, cancel := context.WithTimeout(ctx, personsTurn.wait) // (for both together)
	defer cancel()
	n, more := docMem(f.Bytes), 0 // more: what was given for it, and isn't its yet
	defer func() {
		if more > 0 {
			docRoom.give(more, false)
			s.makeWay()
		}
	}()
	var h, given *heldBook
	for {
		h, err = s.have(turn, key)
		if given != nil {
			docRoom.inHand(&given.room)
		}
		if err != nil {
			return nil, false, err
		}
		if h.has(q) || h.room.n+more >= n-bookNear {
			break
		}
		// Others may be at the sheets that were read: they aren't held up
		// while this waits, and keep them if it waits for nothing.
		h.mu.Unlock()
		docRoom.give(more, false)
		if more, err = docRoom.takeMore(turn, &h.room, n, personsTurn); err != nil {
			s.tidy(key)
			return nil, false, err
		}
		given = h
	}
	if !h.has(q) {
		docRoom.set(&h.room, n)
		docRoom.give(more, false)
		more = 0
	}
	type answer struct {
		said sheetSaid
		err  error
	}
	got := make(chan answer, 1)
	go func() {
		said, err := s.readOf(ctx, h, f, q)
		h.mu.Unlock()
		s.tidy(key)
		got <- answer{said, err}
	}()
	select {
	case a := <-got:
		return a.said.Answer, a.said.Late || a.said.Clock, a.err
	case <-ctx.Done():
		return nil, false, whyOver(ctx)
	}
}

// readOf asks h, which is locked and has its room; once more where its
// process was ended between two questions, or for want of memory that others
// took. ctx is who asks.
func (s *bookShelf) readOf(ctx context.Context, h *heldBook, f *ReplFile, q sheetAsk) (said sheetSaid, err error) {
	was := h.p != nil
	for again := false; ; again = true {
		read, done := reading(context.WithoutCancel(ctx), personsTurn, func() bool { return ctx.Err() != nil && !s.wanted(h) })
		said, err = h.ask(read, f, q)
		over := read.Err() != nil
		done()
		if again || over || !(was && docEnded(err) || errors.Is(err, errDocShort)) {
			return said, err
		}
		n := docMem(f.Bytes)
		if docRoom.take(ctx, n, personsTurn) != nil {
			return said, err
		}
		docRoom.set(&h.room, n) // (it was gone, and had nothing)
		docRoom.give(n, false)
	}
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
		if size > roomSize/4 && i != at && sh.data != nil {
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
