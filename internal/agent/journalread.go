package agent

// journalread.go — pages of a kept log (journal.go): a live session's,
// reaching back past its ring, and an ended session's, from its directory.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// listSegments reads a kept log's directory: its segments, oldest first
// (nil: none, or no such directory).
func listSegments(dir string) []jseg {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []jseg
	for _, e := range ents {
		n, ok := strings.CutSuffix(e.Name(), segmentExt)
		if !ok || e.IsDir() {
			continue
		}
		if first, err := strconv.ParseUint(n, 10, 64); err == nil && first > 0 {
			out = append(out, jseg{first: first})
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].first < out[b].first })
	return out
}

// readSegment reads a segment's header and its events with seq < upTo
// (0: all), skipping what does not parse — a line a crash cut short, or
// one without its newline yet (a writer in the middle of it).
func readSegment(path string, upTo uint64) (segHeader, []Event, error) {
	var h segHeader
	f, err := os.Open(path)
	if err != nil {
		return h, nil, err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 64<<10)
	var evs []Event
	for first := true; ; first = false {
		line, err := r.ReadBytes('\n')
		if err != nil {
			break // EOF: a last line without its newline is not there yet
		}
		if first && json.Unmarshal(line, &h) == nil && h.Segment.V > 0 {
			continue
		}
		var e Event
		if json.Unmarshal(line, &e) != nil || e.Seq == 0 {
			continue
		}
		if upTo > 0 && e.Seq >= upTo {
			break
		}
		if n := len(evs); n > 0 && e.Seq <= evs[n-1].Seq {
			continue
		}
		evs = append(evs, e)
	}
	return h, evs, nil
}

// lastSeq is the newest seq of a segment: read from its end.
func lastSeq(path string) uint64 {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return 0
	}
	for size := int64(256 << 10); ; size *= 4 {
		off := max(0, fi.Size()-size)
		buf := make([]byte, fi.Size()-off)
		if _, err := f.ReadAt(buf, off); err != nil {
			return 0
		}
		lines := bytes.Split(buf, []byte{'\n'})
		for i := len(lines) - 2; i >= 0 && (off == 0 || i > 0); i-- { // the last one has no newline (or is empty); the first may be cut
			var e struct{ Seq uint64 }
			if json.Unmarshal(lines[i], &e) == nil && e.Seq > 0 {
				return e.Seq
			}
		}
		if off == 0 {
			return 0
		}
	}
}

// HasJournal reports whether dir holds a kept log.
func HasJournal(dir string) bool { return len(listSegments(dir)) > 0 }

// storeWindowMax bounds what one page reads of a kept log while it looks
// for a safe cut: past it, the page starts where the read did.
const storeWindowMax = 16 << 20

// storeSrc is a kept log as a page reads it: its segments and, for a live
// session, the ring (its events from the oldest the ring holds; their metas).
type storeSrc struct {
	dir  string
	segs []jseg
	ring []Event
	rms  []evMeta
	gone stateDigest // the state before the ring's oldest event
	last uint64      // the log's newest seq
}

// storePage cuts the page before `before` (0: the tail) out of a kept log
// and the ring after it.
func storePage(src storeSrc, before uint64, limit int, open Open) Page {
	stop := before
	if stop == 0 {
		stop = ^uint64(0)
	}
	if limit <= 0 {
		limit = DefaultPageLimit
	}
	limit = min(limit, MaxPageLimit)
	ringFirst := ^uint64(0)
	var tail []Event
	var tms []evMeta
	if len(src.ring) > 0 {
		ringFirst = src.ring[0].Seq
		hi := sort.Search(len(src.ring), func(i int) bool { return src.ring[i].Seq >= stop })
		tail, tms = src.ring[:hi], src.rms[:hi]
	}
	upTo := min(stop, ringFirst)
	reach := upTo // what the window covers to: a hole before it is said with a gap event
	if len(tail) > 0 || stop == ^uint64(0) {
		reach = 0
	}
	k := sort.Search(len(src.segs), func(i int) bool { return src.segs[i].first >= upTo }) - 1
	var stored []Event
	var h segHeader
	read := 0
	start := k + 1 // the oldest segment read
	for i := k; i >= 0; i-- {
		hd, evs, err := readSegment(filepath.Join(src.dir, segName(src.segs[i].first)), upTo)
		if err != nil { // the cap removed it meanwhile: what is kept starts after it
			break
		}
		upTo = 0
		h, start = hd, i
		stored = append(evs, stored...)
		for _, e := range evs {
			read += len(e.Data) + eventCost
		}
		if i > 0 && len(stored)+len(tail) < 2*limit && read < storeWindowMax {
			continue // more before a cut is looked for
		}
		w := joinWindow(stored, tail, tms, reach, digestOf(h.State), i > 0)
		p, ok := pageIn(w, before, limit, open)
		if !ok && read >= storeWindowMax { // a card longer than what one page reads: start where the read did
			w.mid = false
			if p, ok = pageIn(w, before, limit, open); !p.HasOlder && len(p.Events) > 0 {
				p.HasOlder, p.NextBefore, p.Truncated, p.TruncatedBy = true, p.Events[0].Seq, false, ""
			}
		}
		if ok {
			p.Last = max(src.last, p.Next)
			if p.Truncated {
				p.TruncatedBy = CutCap
				if h.Segment.Start {
					p.TruncatedBy = CutRing
				}
			}
			return p
		}
	}
	// nothing (more) of the kept log before the ring's part: the window is what is there — the ring
	// alone (it began before the kept log did), or the segments read before one the cap took meanwhile
	seed := src.gone
	if start <= k {
		seed = digestOf(h.State)
	}
	p, _ := pageIn(joinWindow(stored, tail, tms, reach, seed, false), before, limit, open)
	p.Last = max(src.last, p.Next)
	if p.Truncated && start <= k && !h.Segment.Start {
		p.TruncatedBy = CutCap
	}
	if start > k && !p.HasOlder && len(src.segs) > 0 && (len(p.Events) == 0 || p.Events[0].Seq > 1) {
		// no kept event lies before the page — asked before the first one
		// the log still holds: the page ends where the log was cut, the cap's
		// cut, or the ring's when the journal began late (its oldest
		// segment's header says which; the read stops at its first event)
		oldest := src.segs[0].first
		if hd, _, err := readSegment(filepath.Join(src.dir, segName(oldest)), oldest); err == nil && (oldest > 1 || hd.Segment.Start) {
			p.Truncated, p.TruncatedBy = true, CutCap
			if hd.Segment.Start {
				p.TruncatedBy = CutRing
			}
		}
	}
	return p
}

// joinWindow is the kept events then the ring's, a gap event where seqs
// skip (the ring trimmed what a lagging writer never wrote).
// upTo: the seq the window reaches to (the page's before, or the ring's
// oldest event when the ring has nothing before it).
func joinWindow(stored, tail []Event, tms []evMeta, upTo uint64, seed stateDigest, mid bool) window {
	evs := make([]Event, 0, len(stored)+len(tail)+1)
	var ms []evMeta
	prev := uint64(0)
	add := func(e Event, m *evMeta) {
		if prev > 0 && e.Seq > prev+1 {
			g := Event{Seq: prev + 1, Type: EvGap, Data: json.RawMessage(`{"from":` + strconv.FormatUint(prev+1, 10) + `,"to":` + strconv.FormatUint(e.Seq-1, 10) + `}`)}
			evs = append(evs, g)
			if ms != nil {
				ms = append(ms, metaOf(g))
			}
		}
		evs = append(evs, e)
		if ms != nil {
			ms = append(ms, *m)
		}
		prev = e.Seq
	}
	if len(stored) == 0 && tms != nil {
		ms = make([]evMeta, 0, len(tail))
	}
	for _, e := range stored {
		add(e, nil)
	}
	for i, e := range tail {
		var m *evMeta
		if ms != nil {
			m = &tms[i]
		}
		add(e, m)
	}
	if prev > 0 && upTo > prev+1 { // the window ends in a hole: say it there
		add(Event{Seq: upTo}, &evMeta{})
		evs, prev = evs[:len(evs)-1], upTo-1
		if ms != nil {
			ms = ms[:len(ms)-1]
		}
	}
	return window{evs: evs, ms: ms, seed: seed, mid: mid}
}

// pageKeptHook is the tests' hook into PageKept, between its two views.
var pageKeptHook func()

// PageKept is Page for a reader of the session's kept log j: a page that
// reaches the ring's oldest event comes from j and the ring together.
// The ring is viewed first: what it no longer holds was written before
// (or is a hole the page says), so the journal viewed after it — its
// segments only ever added to, but by the cap — holds every event a page
// needs from it, whatever the writer did in between.
func (l *Log) PageKept(j *Journal, before uint64, limit int, open Open) Page {
	evs, ms, gone, _, _ := l.view()
	if pageKeptHook != nil {
		pageKeptHook() // tests: the writer moves on between the ring's view and the journal's
	}
	segs, _ := j.view()
	if len(evs) == 0 || evs[0].Seq == 1 || len(segs) == 0 {
		p, _ := pageIn(window{evs: evs, ms: ms, seed: gone}, before, limit, open)
		if p.Truncated && j.Err() != nil {
			p.TruncatedBy = CutDisk
		}
		return p
	}
	if p, ok := pageIn(window{evs: evs, ms: ms, seed: gone, mid: true}, before, limit, open); ok {
		return p
	}
	return storePage(storeSrc{dir: j.dir, segs: segs, ring: evs, rms: ms, gone: gone, last: evs[len(evs)-1].Seq}, before, limit, open)
}

// KeptPage is a page of an ended session's kept log in dir; ok false
// when dir holds none (an entry an older xbind saved).
func KeptPage(dir string, before uint64, limit int) (Page, bool) {
	segs := listSegments(dir)
	if len(segs) == 0 {
		return Page{}, false
	}
	last := lastSeq(filepath.Join(dir, segName(segs[len(segs)-1].first)))
	return storePage(storeSrc{dir: dir, segs: segs, last: last}, before, limit, Open{}), true
}
