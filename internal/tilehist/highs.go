package tilehist

// highs.go: how near the whole server came to its ends, a day at a time
// (GET /capacity, docs/protocol/runtime.md). For each of a few figures
// (people's instances, backends, volumes, FUSE mounts, requests a minute,
// the backends' memory) the highest value of each day and when it was, and
// for what is counted instead (how often there was no room) the day's sum:
// thirty days, today included, a day being one on this machine's clock.
//
// Nothing here samples: whoever has a number notes it (NoteHigh, AddCount;
// internal/boot capacity.go), and one that isn't higher than the day's costs
// a map lookup. What is kept is one small file beside the tiles' histories,
// .xbin/hist/capacity.json, read the first time it is needed and written
// with them, at most every FlushEvery and only when a high or a count grew.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// HighDays is how many days are kept, today included.
const HighDays = 30

const (
	highsVersion = 1
	dayFmt       = "2006-01-02"
)

// Peak is a value and when it was reached (unix seconds): of a count, its
// sum and when it last grew.
type Peak struct {
	V  int64 `json:"v"`
	At int64 `json:"at"`
}

// HighRange is one figure today and over the days kept.
type HighRange struct{ Today, Days30 Peak }

// HighsView is what Highs answers. A figure that was never above zero isn't
// in it.
type HighsView struct {
	Since int64 // unix: when the first day there is one of began; 0: there is none
	High  map[string]HighRange
	Count map[string]HighRange
}

type highDay struct {
	Day   string          `json:"day"`
	High  map[string]Peak `json:"high,omitempty"`
	Count map[string]Peak `json:"count,omitempty"`
}

type highsFile struct {
	V    int       `json:"v"`
	Days []highDay `json:"days"`
}

type highs struct {
	mu     sync.Mutex
	loaded bool
	dirty  bool
	days   []highDay // in no order; those that don't count any more go as they are written
}

// highsPath is where they are kept.
func (s *Store) highsPath() string { return filepath.Join(s.root, ".xbin", "hist", "capacity.json") }

// NoteHigh notes that figure stood at v at t: the high of t's day, when
// nothing that day was as high.
func (s *Store) NoteHigh(figure string, v int64, t time.Time) {
	if s == nil || v <= 0 {
		return
	}
	s.noteDay(t, func(d *highDay) bool {
		if d.High[figure].V >= v {
			return false
		}
		if d.High == nil {
			d.High = map[string]Peak{}
		}
		d.High[figure] = Peak{v, t.Unix()}
		return true
	})
}

// AddCount adds n to figure's count of t's day.
func (s *Store) AddCount(figure string, n int64, t time.Time) {
	if s == nil || n <= 0 {
		return
	}
	s.noteDay(t, func(d *highDay) bool {
		if d.Count == nil {
			d.Count = map[string]Peak{}
		}
		d.Count[figure] = Peak{d.Count[figure].V + n, max(d.Count[figure].At, t.Unix())}
		return true
	})
}

// noteDay calls note with t's day, which says whether it changed anything.
func (s *Store) noteDay(t time.Time, note func(d *highDay) bool) {
	h := &s.highs
	h.mu.Lock()
	defer h.mu.Unlock()
	s.loadHighsLocked()
	day := t.Local().Format(dayFmt)
	i := slices.IndexFunc(h.days, func(d highDay) bool { return d.Day == day })
	if i < 0 {
		i = len(h.days)
		h.days = append(h.days, highDay{Day: day})
	}
	if note(&h.days[i]) {
		h.dirty = true
		s.armFlush()
	}
}

// passed says of a day whether it doesn't count at now: it is before the last
// HighDays, or further ahead than tomorrow, which a clock that was wrong leaves
// behind.
func passed(now time.Time) func(highDay) bool {
	first, last := now.Local().AddDate(0, 0, 1-HighDays).Format(dayFmt), now.Local().AddDate(0, 0, 1).Format(dayFmt)
	return func(d highDay) bool { return d.Day < first || d.Day > last }
}

// Highs reads every figure's highs and counts.
func (s *Store) Highs() HighsView {
	h := &s.highs
	h.mu.Lock()
	defer h.mu.Unlock()
	s.loadHighsLocked()
	now := s.clock.Now()
	today, gone := now.Local().Format(dayFmt), passed(now)
	v := HighsView{High: map[string]HighRange{}, Count: map[string]HighRange{}}
	for _, d := range h.days {
		if gone(d) {
			continue
		}
		if t, err := time.ParseInLocation(dayFmt, d.Day, time.Local); err == nil && (v.Since == 0 || t.Unix() < v.Since) {
			v.Since = t.Unix()
		}
		for f, p := range d.High {
			r := v.High[f]
			if d.Day == today {
				r.Today = p
			}
			if p.V > r.Days30.V || p.V == r.Days30.V && p.At < r.Days30.At {
				r.Days30 = p
			}
			v.High[f] = r
		}
		for f, p := range d.Count {
			r := v.Count[f]
			if d.Day == today {
				r.Today = p
			}
			r.Days30 = Peak{r.Days30.V + p.V, max(r.Days30.At, p.At)}
			v.Count[f] = r
		}
	}
	return v
}

// loadHighsLocked reads the file the first time (highs.mu held). One this
// xbind can't read is an empty history, as the tiles' are.
func (s *Store) loadHighsLocked() {
	h := &s.highs
	if h.loaded || s.root == "" {
		return
	}
	h.loaded = true
	data, err := s.read(s.highsPath())
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	var f highsFile
	if err == nil {
		err = json.Unmarshal(data, &f)
	}
	if err == nil && f.V != highsVersion {
		err = fmt.Errorf("version %d", f.V)
	}
	if err != nil {
		s.logOnce(s.highsPath(), "the server's daily highs: unreadable or of another version, starting empty", "err", err)
		return
	}
	h.days = f.Days
}

// flushHighs writes them when they changed (Flush, one at a time), without the
// days that don't count any more. Only here are those dropped, ten minutes
// after the first change at the earliest: a server that starts with a wrong
// clock has the right one by then.
func (s *Store) flushHighs() {
	h := &s.highs
	h.mu.Lock()
	if !h.dirty {
		h.mu.Unlock()
		return
	}
	h.days = slices.DeleteFunc(h.days, passed(s.clock.Now()))
	data, err := json.Marshal(highsFile{V: highsVersion, Days: h.days})
	h.dirty = false
	h.mu.Unlock()
	if err == nil {
		err = s.write(s.highsPath(), append(data, '\n'))
	}
	if err != nil {
		s.logOnce(s.highsPath()+"#write", "the server's daily highs: writing", "err", err)
		h.mu.Lock()
		h.dirty = true
		h.mu.Unlock()
	}
}

// Minute is how many calls the proxy sent on in the last whole minute, all
// tiles together, and when that minute began, from their ten-second buckets.
func (s *Store) Minute() (calls int64, start time.Time) {
	end, step := s.clock.Now().Unix()/60*60, Ranges[0].Step
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, t := range s.tiles {
		t.mu.Lock()
		for sec := end - 60; sec < end; sec += step {
			if b, ok := t.r[0].get(sec / step); ok {
				calls += int64(b.req)
			}
		}
		t.mu.Unlock()
	}
	return calls, time.Unix(end-60, 0)
}
