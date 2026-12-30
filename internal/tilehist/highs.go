package tilehist

// highs.go: how near the whole server came to its ends, a day at a time
// (GET /capacity, docs/protocol/runtime.md). For each of a few figures —
// people's instances, backends, volumes, FUSE mounts, requests a minute,
// the backends' memory — the highest value of each day and when it was, and
// for what is counted instead (starts that met a cap) the day's sum:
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
	Since int64 // unix: when the first was noted; 0: nothing was yet
	High  map[string]HighRange
	Count map[string]HighRange
}

type highDay struct {
	Day   string          `json:"day"`
	High  map[string]Peak `json:"high,omitempty"`
	Count map[string]Peak `json:"count,omitempty"`
}

type highsFile struct {
	V     int       `json:"v"`
	Since int64     `json:"since"`
	Days  []highDay `json:"days"`
}

type highs struct {
	mu     sync.Mutex
	loaded bool
	dirty  bool
	since  int64
	days   []highDay // in no order: at most HighDays and a few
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
	i := 0
	for i < len(h.days) && h.days[i].Day != day {
		i++
	}
	if i == len(h.days) {
		h.days = append(h.days, highDay{Day: day})
		h.days = keptDays(h.days, s.clock.Now())
		if i = len(h.days) - 1; i < 0 || h.days[i].Day != day {
			return // a day too long ago
		}
	}
	if !note(&h.days[i]) {
		return
	}
	if at := t.Unix(); h.since == 0 || at < h.since {
		h.since = at
	}
	h.dirty = true
	s.armFlush()
}

// keptDays is days without those before the last HighDays, nor any further
// ahead than tomorrow, which a clock that was wrong leaves behind.
func keptDays(days []highDay, now time.Time) []highDay {
	first, last := now.Local().AddDate(0, 0, 1-HighDays).Format(dayFmt), now.Local().AddDate(0, 0, 1).Format(dayFmt)
	out := days[:0]
	for _, d := range days {
		if d.Day >= first && d.Day <= last {
			out = append(out, d)
		}
	}
	return out
}

// Highs reads every figure's highs and counts.
func (s *Store) Highs() HighsView {
	h := &s.highs
	h.mu.Lock()
	defer h.mu.Unlock()
	s.loadHighsLocked()
	now := s.clock.Now()
	h.days = keptDays(h.days, now)
	today := now.Local().Format(dayFmt)
	v := HighsView{Since: h.since, High: map[string]HighRange{}, Count: map[string]HighRange{}}
	for _, d := range h.days {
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
	h.since, h.days = f.Since, keptDays(f.Days, s.clock.Now())
}

// flushHighs writes them when they changed (Flush, one at a time).
func (s *Store) flushHighs() {
	h := &s.highs
	h.mu.Lock()
	if !h.dirty {
		h.mu.Unlock()
		return
	}
	h.days = keptDays(h.days, s.clock.Now())
	data, err := json.Marshal(highsFile{V: highsVersion, Since: h.since, Days: h.days})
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

// minuteCount counts the calls the proxy sent on, all tiles together, in the
// minute of the wall clock they ended in.
type minuteCount struct {
	mu   sync.Mutex
	idx  int64 // the minute counted now: unix / 60
	n    int64
	last int64 // the count of the minute before idx
	most Peak  // the busiest minute since Minutes was asked, and its start
}

// add counts one call at sec (unix).
func (m *minuteCount) add(sec int64) {
	m.mu.Lock()
	m.turn(sec / 60)
	if m.n++; m.n > m.most.V {
		m.most = Peak{m.n, m.idx * 60}
	}
	m.mu.Unlock()
}

// turn moves on to minute idx (m.mu held).
func (m *minuteCount) turn(idx int64) {
	switch idx {
	case m.idx:
		return
	case m.idx + 1:
		m.last = m.n
	default:
		m.last = 0
	}
	m.idx, m.n = idx, 0
}

// Minutes is how many calls the proxy sent on in the last whole minute, and
// the busiest minute since the last question with its start: a minute that
// still goes on is told again until it ends, so none is ever missed.
func (s *Store) Minutes() (last int64, most Peak) {
	m := &s.minute
	m.mu.Lock()
	defer m.mu.Unlock()
	m.turn(s.clock.Now().Unix() / 60)
	last, most = m.last, m.most
	m.most = Peak{}
	return last, most
}
