package agent

// eventat.go — one event of a log by its seq (a picture's ref names one,
// refs.go), from where its pages come from: the ring, a kept log.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
)

var (
	// ErrNoEvent: the log never had that event (yet).
	ErrNoEvent = errors.New("no such event")
	// ErrEventGone: it had, and doesn't keep it any more.
	ErrEventGone = errors.New("the event is no longer kept")
)

// At is event seq, from the ring.
func (l *Log) At(seq uint64) (Event, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if seq == 0 || seq >= l.next {
		return Event{}, ErrNoEvent
	}
	if i := sort.Search(len(l.events), func(i int) bool { return l.events[i].Seq >= seq }); i < len(l.events) && l.events[i].Seq == seq {
		return l.events[i], nil
	}
	return Event{}, ErrEventGone
}

// AtKept is At for a reader of the session's kept log j. The ring is asked
// first, as a page does (PageKept): what it let go was written before.
func (l *Log) AtKept(j *Journal, seq uint64) (Event, error) {
	e, err := l.At(seq)
	if !errors.Is(err, ErrEventGone) {
		return e, err
	}
	segs, _ := j.view()
	if e, _, ok := segEvent(j.dir, segs, seq); ok {
		return e, nil
	}
	return Event{}, ErrEventGone
}

// KeptAt is event seq of an ended session's kept log in dir (HasJournal).
func KeptAt(dir string, seq uint64) (Event, error) {
	e, past, ok := segEvent(dir, listSegments(dir), seq)
	switch {
	case ok:
		return e, nil
	case past || seq == 0:
		return Event{}, ErrNoEvent
	}
	return Event{}, ErrEventGone
}

// EventIn is event seq of evs, what is left of a log (oldest first).
func EventIn(evs []Event, seq uint64) (Event, error) {
	i := sort.Search(len(evs), func(i int) bool { return evs[i].Seq >= seq })
	switch {
	case i == len(evs) || seq == 0:
		return Event{}, ErrNoEvent
	case evs[i].Seq != seq:
		return Event{}, ErrEventGone
	}
	return evs[i], nil
}

// segEvent reads event seq from the segment that would hold it; of the
// others nothing is read, and of that one only the event is parsed. past:
// the log ends before it.
func segEvent(dir string, segs []jseg, seq uint64) (e Event, past, ok bool) {
	k := sort.Search(len(segs), func(i int) bool { return segs[i].first > seq }) - 1
	if k < 0 {
		return Event{}, false, false
	}
	f, err := os.Open(filepath.Join(dir, segName(segs[k].first)))
	if err != nil { // the cap removed it meanwhile
		return Event{}, false, false
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 64<<10)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil { // the end; a line without its newline isn't there yet
			return Event{}, k == len(segs)-1, false
		}
		n, read := seqOf(line)
		if read && n < seq {
			continue
		}
		var got Event
		if json.Unmarshal(line, &got) != nil || got.Seq < seq {
			continue
		}
		return got, false, got.Seq == seq
	}
}

// seqOf is a line's seq, from its first bytes: a line is an Event as
// encoding/json writes it. ok false: it has to be parsed.
func seqOf(line []byte) (uint64, bool) {
	rest, ok := bytes.CutPrefix(line, []byte(`{"seq":`))
	if !ok {
		return 0, false
	}
	n, _, ok := bytes.Cut(rest[:min(len(rest), 24)], []byte(","))
	seq, err := strconv.ParseUint(string(n), 10, 64)
	return seq, ok && err == nil
}
