package agent

// A session's KEPT LOG: the Log written to disk as it goes, so a page older
// than the ring is answered from it (StorePage) — a live session's while it
// runs, an ended one's from its history entry. Where it lives and who reads
// it is the caller's (internal/term keeps it beside the session's history
// entry, under the history's rules); this file is the format.
//
// A journal is a directory of SEGMENTS, "<first seq, 20 digits>.jsonl":
// one header line — {"segment":{"v":1,"first":N},"state":{…}}, the page
// state of everything before the segment's first event — then one event
// per line, exactly as the events route serves it (a workflow's views aside:
// flowview.go). Segments are about
// segmentMax long; the oldest go when the journal passes its cap (a page
// reaching the first one kept is Truncated, by "cap"). The file names are
// the index: a page before seq S reads the segment holding S-1 and, until
// a safe cut is found, the ones before it — never the whole journal.
//
// The writer is a goroutine of its own: Append only wakes it, and the
// ring keeps what it has not written (Log.hold) — up to holdFactor × the
// ring's bounds, past which the ring trims anyway and the journal has a
// hole there, which a page shows as a gap event. A crash mid-append leaves
// a line without its newline at a segment's end: readers skip it, and a
// line that does not parse. A write that fails is cut back off the file
// and the journal stops (the ring trims as before; Err says why).

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

const (
	segmentMax  = 1 << 20  // a segment is rotated once it passes this
	journalCap  = 64 << 20 // the oldest segments go past this (at least the newest stays)
	segmentExt  = ".jsonl"
	writerBatch = 512 // events per write
)

// segHeader is a segment's first line.
type segHeader struct {
	Segment struct {
		V     int    `json:"v"`
		First uint64 `json:"first"`
		Start bool   `json:"start,omitempty"` // the journal's first: what came before it the ring had trimmed already
	} `json:"segment"`
	State PageState `json:"state"`
}

// jseg is a segment: its first seq and size.
type jseg struct {
	first uint64
	size  int64
}

func segName(first uint64) string { return fmt.Sprintf("%020d%s", first, segmentExt) }

// Journal keeps a Log in dir as it goes.
type Journal struct {
	dir    string
	log    *Log
	cap    int64
	segMax int64
	hook   func(journalStep) // tests: at each step of a write (journalHook)

	mu    sync.Mutex // segs, cur, size, total, err, last
	segs  []jseg     // oldest first
	cur   *os.File
	total int64
	err   error
	last  uint64      // the newest seq written (set by the writer under mu)
	st    stateDigest // the state after the newest seq buffered (the writer's alone)

	kick chan struct{}
	sync chan chan struct{}
	stop chan struct{}
	done chan struct{}
}

// JournalOptions bound a journal: its cap and a segment's size (0: the
// defaults, journalCap and segmentMax).
type JournalOptions struct{ Cap, Segment int64 }

// journalHook is the tests' hook into a writer started after it is set:
// called at each step of a write, the writer holding no lock.
var journalHook func(journalStep)

// journalStep is where a write is when it calls the hook — each a state a
// page may read the journal in.
type journalStep int

const (
	stepFlush   journalStep = iota // a flush begins: nothing of it written yet
	stepCreated                    // a new segment's file holds its header; the journal does not list it yet
	stepListed                     // the new segment is listed; none of its events written yet
	stepWritten                    // a batch is in its segment; the ring holds it still (durable not moved)
)

func (j *Journal) step(s journalStep) {
	if j.hook != nil {
		j.hook(s)
	}
}

// ErrJournalExists: StartJournal found the directory there already.
var ErrJournalExists = errors.New("the session's kept log exists already")

// StartJournal begins keeping l in dir (which must not exist; its parent
// is made): from the oldest event the ring holds — a ring that trimmed
// before has the journal start Truncated, by "ring".
func StartJournal(dir string, l *Log, o JournalOptions) (*Journal, error) {
	if o.Cap <= 0 {
		o.Cap = journalCap
	}
	if o.Segment <= 0 {
		o.Segment = segmentMax
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return nil, err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, ErrJournalExists
		}
		return nil, err
	}
	j := &Journal{dir: dir, log: l, cap: o.Cap, segMax: o.Segment, hook: journalHook,
		kick: make(chan struct{}, 1), sync: make(chan chan struct{}), stop: make(chan struct{}), done: make(chan struct{})}
	l.mu.Lock()
	if len(l.events) > 0 {
		j.last = l.events[0].Seq - 1
	} else {
		j.last = l.next - 1
	}
	j.st = l.gone.clone()
	l.durable, l.hold = j.last, true
	l.kick = j.signal
	l.mu.Unlock()
	go j.run()
	j.signal()
	return j, nil
}

// HoldForJournal holds l's ring for a journal about to start: what it
// holds now, and what is appended until StartJournal (run off the caller's
// path: its directory is made on a disk that may be slow) takes over, stays
// until the journal writes it — within holdFactor of the ring's bounds, as
// with a journal writing. Without it the ring trims on while the start
// waits for the disk, and the kept log begins after the session's first
// events. release undoes it, for a journal that never started.
func HoldForJournal(l *Log) (release func()) {
	l.mu.Lock()
	if !l.hold {
		if len(l.events) > 0 {
			l.durable = l.events[0].Seq - 1
		} else {
			l.durable = l.next - 1
		}
		l.hold = true
	}
	l.mu.Unlock()
	return func() {
		l.mu.Lock()
		if l.kick == nil { // no journal took the hold over
			l.hold = false
			l.trimLocked()
		}
		l.mu.Unlock()
	}
}

func (j *Journal) signal() {
	select {
	case j.kick <- struct{}{}:
	default:
	}
}

// Dir is where it is kept.
func (j *Journal) Dir() string { return j.dir }

// Err is why it stopped writing (nil: it writes).
func (j *Journal) Err() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.err
}

// Sync waits until what was appended before it is written (or the
// journal stopped).
func (j *Journal) Sync() {
	done := make(chan struct{})
	select {
	case j.sync <- done:
		<-done
	case <-j.done:
	}
}

// Close writes what the ring holds still and ends the writer; it waits.
func (j *Journal) Close() {
	select {
	case <-j.stop:
	default:
		close(j.stop)
	}
	<-j.done
}

func (j *Journal) run() {
	defer close(j.done)
	for {
		select {
		case <-j.kick:
			j.flush(false)
		case done := <-j.sync:
			j.flush(true)
			close(done)
		case <-j.stop:
			j.flush(true)
			j.mu.Lock()
			if j.cur != nil {
				_ = j.cur.Sync()
				_ = j.cur.Close()
				j.cur = nil
			}
			j.mu.Unlock()
			j.release()
			return
		}
	}
}

// release lets the ring trim as if no journal kept it.
func (j *Journal) release() {
	j.log.mu.Lock()
	j.log.hold, j.log.kick = false, nil
	j.log.trimLocked()
	j.log.mu.Unlock()
}

// flush writes what the ring holds past the last seq written (all of it
// when final), in batches.
func (j *Journal) flush(final bool) {
	j.step(stepFlush)
	for {
		if j.Err() != nil {
			return
		}
		evs := j.log.after(j.last, writerBatch)
		if len(evs) == 0 {
			return
		}
		if err := j.write(evs); err != nil {
			j.mu.Lock()
			j.err = err
			j.mu.Unlock()
			j.release()
			return
		}
		j.step(stepWritten)
		j.log.mu.Lock()
		j.log.durable = j.last
		j.log.trimLocked() // what it held for the writer goes now
		j.log.mu.Unlock()
		if len(evs) < writerBatch && !final {
			return
		}
	}
}

// write appends evs to the current segment, rotating as it fills; a failed
// write is cut back off the file.
func (j *Journal) write(evs []Event) error {
	var buf bytes.Buffer
	var upTo uint64 // the newest seq in buf
	for _, e := range evs {
		j.mu.Lock()
		full := j.cur == nil || j.segs[len(j.segs)-1].size+int64(buf.Len()) >= j.segMax
		j.mu.Unlock()
		if full {
			if err := j.commit(&buf, upTo); err != nil {
				return err
			}
			if err := j.rotate(e.Seq); err != nil {
				return err
			}
			j.step(stepListed)
		}
		upTo = e.Seq
		if _, done, view := flowViewOf(e); view && !done {
			e.Data = withoutView(e.Data) // a workflow's views are written once, when it is over (flowview.go)
		}
		line, err := json.Marshal(e)
		if err != nil {
			continue // (an event that never marshals is never served either)
		}
		buf.Write(line)
		buf.WriteByte('\n')
		j.st.add(e)
	}
	return j.commit(&buf, upTo)
}

// commit writes buf (its newest seq: upTo) to the current segment.
func (j *Journal) commit(buf *bytes.Buffer, upTo uint64) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if buf.Len() > 0 {
		s := &j.segs[len(j.segs)-1]
		n, err := j.cur.Write(buf.Bytes())
		if err != nil {
			if n > 0 {
				_ = j.cur.Truncate(s.size) // a torn line never stays
			}
			return err
		}
		s.size += int64(n)
		j.total += int64(n)
		buf.Reset()
		j.trimLocked()
	}
	if upTo > j.last {
		j.last = upTo
	}
	return nil
}

// rotate starts the segment that begins at first: its header says the
// state before it. Never makes the directory again — one removed with its
// history entry stays removed.
func (j *Journal) rotate(first uint64) error {
	var h segHeader
	h.Segment.V, h.Segment.First = 1, first
	j.mu.Lock()
	h.Segment.Start = len(j.segs) == 0 && j.total == 0
	j.mu.Unlock()
	h.State = j.st.state()
	line, _ := json.Marshal(h)
	f, err := os.OpenFile(filepath.Join(j.dir, segName(first)), os.O_WRONLY|os.O_CREATE|os.O_EXCL|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return err
	}
	j.step(stepCreated)
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.cur != nil {
		_ = j.cur.Close()
	}
	j.cur = f
	j.segs = append(j.segs, jseg{first: first, size: int64(len(line) + 1)})
	j.total += int64(len(line) + 1)
	return nil
}

// trimLocked removes the oldest segments past the cap (j.mu held).
func (j *Journal) trimLocked() {
	for j.total > j.cap && len(j.segs) > 1 {
		_ = os.Remove(filepath.Join(j.dir, segName(j.segs[0].first)))
		j.total -= j.segs[0].size
		j.segs = j.segs[1:]
	}
}

// view is the segments and the newest seq written, for a page.
func (j *Journal) view() ([]jseg, uint64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]jseg(nil), j.segs...), j.last
}

// after copies at most max events of the ring with Seq > seq, oldest first.
func (l *Log) after(seq uint64, max int) []Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	i := sort.Search(len(l.events), func(i int) bool { return l.events[i].Seq > seq })
	return append([]Event(nil), l.events[i:min(len(l.events), i+max)]...)
}
