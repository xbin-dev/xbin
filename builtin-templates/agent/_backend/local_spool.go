// local_spool.go — a local command's output on disk (tile mode, D342): its
// stdout and stderr as one stream, as a manager's exec has it, written to
// files under the session's state directory as it comes, so a job is read
// later — after its bash call, and after the agent restarted — and a cut
// result names the file the whole of it is in.
//
// Offsets count bytes from the stream's start. The bytes are kept in
// segments of spoolSeg bytes (<eid>.out, then <eid>.out.1, …), the latest
// two only: a server that logs for hours keeps its last 8–16 MiB, never the
// person's disk.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// spoolSeg is one segment's size (a variable: tests make it small).
var spoolSeg int64 = 8 << 20

// localSpool is one command's output stream on disk.
type localSpool struct {
	base   string // segment 0's path; segment k's is base.k
	mu     sync.Mutex
	total  int64
	first  int64    // the oldest segment kept
	cur    *os.File // the segment being written (nil: none open yet, or closed)
	closed bool     // the stream is over: total is final
	werr   error    // a write that failed: what came after it was dropped
	ch     chan struct{}
}

func newLocalSpool(base string) (*localSpool, error) {
	f, err := os.OpenFile(base, os.O_CREATE|os.O_TRUNC|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	return &localSpool{base: base, cur: f, ch: make(chan struct{})}, nil
}

func spoolPath(base string, k int64) string {
	if k == 0 {
		return base
	}
	return base + "." + strconv.FormatInt(k, 10)
}

// write appends p (the copier's, one writer).
func (s *localSpool) write(p []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(p) > 0 && s.werr == nil {
		k := s.total / spoolSeg
		if s.cur == nil { // the last segment filled up: the next one, and the one before the previous goes
			f, err := os.OpenFile(spoolPath(s.base, k), os.O_CREATE|os.O_TRUNC|os.O_WRONLY|os.O_APPEND, 0o600)
			if err != nil {
				s.werr = err
				break
			}
			s.cur = f
			for s.first < k-1 {
				_ = os.Remove(spoolPath(s.base, s.first))
				s.first++
			}
		}
		room := (k+1)*spoolSeg - s.total
		n := int(min(room, int64(len(p))))
		if _, err := s.cur.Write(p[:n]); err != nil {
			s.werr = err
			break
		}
		s.total += int64(n)
		p = p[n:]
		if int64(n) == room {
			_ = s.cur.Close()
			s.cur = nil
		}
	}
	s.notify()
}

func (s *localSpool) notify() {
	close(s.ch)
	s.ch = make(chan struct{})
}

// close ends the stream: what was written is all of it.
func (s *localSpool) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	if s.cur != nil {
		_ = s.cur.Close()
		s.cur = nil
	}
	s.notify()
}

// wait waits until there is something past since, the command has ended
// (done), or until; a ctx that ends first is its error. The stream closing
// alone doesn't end the wait: a command that closed its output keeps
// running until its leader is reaped.
func (s *localSpool) wait(ctx context.Context, since int64, until time.Time, done <-chan struct{}) error {
	for {
		s.mu.Lock()
		if since < s.total {
			s.mu.Unlock()
			return nil
		}
		ch := s.ch
		if s.closed {
			ch = nil // nothing more will come: only the end, or the time
		}
		s.mu.Unlock()
		d := time.Until(until)
		if d <= 0 {
			return nil
		}
		t := time.NewTimer(d)
		select {
		case <-ch:
		case <-done:
			t.Stop()
			return nil
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return context.Cause(ctx)
		}
		t.Stop()
	}
}

// totals is the stream's length so far, whether it is over, and where its
// kept bytes start.
func (s *localSpool) totals() (total int64, closed bool, ringStart int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.total, s.closed, s.first * spoolSeg
}

// read is the bytes from since (or the oldest kept: start > since then), at
// most limit — a manager's chunk's start, end, total and ringStart.
func (s *localSpool) read(since int64, limit int) (start, end, total, ringStart int64, data []byte, err error) {
	s.mu.Lock()
	total, ringStart = s.total, s.first*spoolSeg
	start = min(max(since, ringStart), total)
	end = min(total, start+int64(limit))
	// the segments it needs, opened while they surely exist (an open file
	// stays readable after the writer drops it)
	var files []*os.File
	for k := start / spoolSeg; k*spoolSeg < end; k++ {
		f, oerr := os.Open(spoolPath(s.base, k))
		if oerr != nil {
			err = oerr
			break
		}
		files = append(files, f)
	}
	s.mu.Unlock()
	defer func() {
		for _, f := range files {
			_ = f.Close()
		}
	}()
	if err != nil {
		return start, start, total, ringStart, nil, err
	}
	data, err = readSegments(files, start, end)
	return start, start + int64(len(data)), total, ringStart, data, err
}

// readSegments reads [start, end) of a stream from its segment files, the
// first of which holds start.
func readSegments(files []*os.File, start, end int64) ([]byte, error) {
	data := make([]byte, 0, end-start)
	at := start
	for i, f := range files {
		k := start/spoolSeg + int64(i)
		segEnd := min(end, (k+1)*spoolSeg)
		if at >= segEnd {
			break
		}
		buf := make([]byte, segEnd-at)
		n, err := f.ReadAt(buf, at-k*spoolSeg)
		data = append(data, buf[:n]...)
		at += int64(n)
		if err != nil && err != io.EOF {
			return data, err
		}
		if int64(n) < int64(len(buf)) {
			break
		}
	}
	return data, nil
}

// files names the segment files that hold the stream now, oldest first.
func (s *localSpool) files() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for k := s.first; k*spoolSeg < s.total || k == s.first; k++ {
		out = append(out, spoolPath(s.base, k))
	}
	return out
}

// --- an earlier process's spool ------------------------------------------------------

// oldSpool is the output an earlier process of this session left: its
// segments as they are on disk (the stream is over).
type oldSpool struct {
	base  string
	first int64 // the oldest segment there
	total int64
}

// openOldSpool finds the segments base left (nil: none).
func openOldSpool(base string) *oldSpool {
	ents, err := os.ReadDir(filepath.Dir(base)) // the session's own jobs folder
	if err != nil {
		return nil
	}
	name := filepath.Base(base)
	var ks []int64
	for _, d := range ents {
		switch n := d.Name(); {
		case n == name:
			ks = append(ks, 0)
		case strings.HasPrefix(n, name+"."):
			if k, err := strconv.ParseInt(n[len(name)+1:], 10, 64); err == nil && k > 0 {
				ks = append(ks, k)
			}
		}
	}
	if len(ks) == 0 {
		return nil
	}
	sort.Slice(ks, func(i, j int) bool { return ks[i] < ks[j] })
	last := ks[len(ks)-1]
	fi, err := os.Stat(spoolPath(base, last))
	if err != nil {
		return nil
	}
	return &oldSpool{base: base, first: ks[0], total: last*spoolSeg + fi.Size()}
}

func (o *oldSpool) read(since int64, limit int) (start, end int64, data []byte, err error) {
	ringStart := o.first * spoolSeg
	start = min(max(since, ringStart), o.total)
	end = min(o.total, start+int64(limit))
	var files []*os.File
	defer func() {
		for _, f := range files {
			_ = f.Close()
		}
	}()
	for k := start / spoolSeg; k*spoolSeg < end; k++ {
		f, err := os.Open(spoolPath(o.base, k))
		if err != nil {
			return start, start, nil, fmt.Errorf("reading an earlier session's output: %w", err)
		}
		files = append(files, f)
	}
	data, err = readSegments(files, start, end)
	return start, start + int64(len(data)), data, err
}
