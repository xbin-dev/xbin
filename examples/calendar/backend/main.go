// Calendar backend: events in the scope's kv resource, change notifications
// on the scope's bus. The reference example for the xbin resource + RBAC
// model — apps/email consumes it read-only (see examples/email).
//
// Beside the day's list, what its card on the xbin app's mobile screens
// shows (card.js, docs/native.md §The control kit): today's events and the
// next days' from GET /upcoming, under an ETag (an unchanged answer is a
// 304), and TileChanged after every write so the app refreshes the card
// only when something did change. POST /events/quick is the card's one
// write: an event at a time the backend picks — the slot the card showed
// ("Hold 14:30": /upcoming's slot) while it is still ahead and free, else
// the next free one — so a card drawn from a kept copy never holds a stale
// time.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

type Event struct {
	ID    string `json:"id"`
	Day   string `json:"day"`  // YYYY-MM-DD
	Time  string `json:"time"` // HH:MM, "" for all day
	Title string `json:"title"`
	// At is when it starts, ms since the epoch: Day and Time in this
	// backend's zone (time.Local: its TZ, UTC without one). Absent for an
	// all-day event. Computed on read, never stored.
	At int64 `json:"at,omitempty"`
}

const (
	dayFmt      = "2006-01-02"
	upcomingMax = 20 // events GET /upcoming lists at most
)

// startOf is when ev starts in this backend's zone; 0 for an all-day event
// or a time that doesn't parse.
func startOf(ev Event) int64 {
	if ev.Time == "" {
		return 0
	}
	t, err := time.ParseInLocation(dayFmt+" 15:04", ev.Day+" "+ev.Time, time.Local)
	if err != nil {
		return 0
	}
	return t.UnixMilli()
}

// byStart orders events by day, then time (all day first), then id.
func byStart(evs []Event) {
	sort.SliceStable(evs, func(i, j int) bool {
		a, b := evs[i], evs[j]
		if a.Day != b.Day {
			return a.Day < b.Day
		}
		if a.Time != b.Time {
			return a.Time < b.Time
		}
		return a.ID < b.ID
	})
}

// quickStart is when a quick event starts: in minutes after now, else the
// next full or half hour at least 10 minutes away (in now's zone).
func quickStart(now time.Time, in int) time.Time {
	if in > 0 {
		return now.Add(time.Duration(in) * time.Minute).Truncate(time.Minute)
	}
	t := now.Add(10 * time.Minute)
	next := time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, t.Location())
	for next.Before(t) {
		next = next.Add(30 * time.Minute)
	}
	return next
}

// freeFrom is the first free slot from start on: a full or half hour no
// event of its day starts at (a second tap holds the next), at most a day
// of slots further.
func freeFrom(start time.Time, dayEvents func(string) ([]Event, error)) time.Time {
	for i := 0; i < 48; i++ {
		taken := false
		evs, _ := dayEvents(start.Format(dayFmt))
		for _, ev := range evs {
			taken = taken || ev.Time == start.Format("15:04")
		}
		if !taken {
			break
		}
		start = start.Add(30 * time.Minute)
	}
	return start
}

func main() {
	kv := xbin.KV(xbin.Resource("events"))

	// dayEvents lists one day's events, in order, each with its start.
	dayEvents := func(day string) ([]Event, error) {
		keys, err := kv.List(day + "/")
		if err != nil {
			return nil, err
		}
		events := []Event{}
		for _, k := range keys {
			var ev Event
			if kv.GetJSON(k, &ev) == nil {
				ev.At = startOf(ev)
				events = append(events, ev)
			}
		}
		byStart(events)
		return events, nil
	}

	// add stores ev under a fresh id, tells the bus and the app, and
	// answers it.
	add := func(w http.ResponseWriter, r *http.Request, ev Event) {
		ev.ID = fmt.Sprintf("%s/%d", ev.Day, time.Now().UnixNano())
		ev.At = 0
		if err := kv.PutJSON(ev.ID, ev); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		// Anyone granted reader on res:apps/calendar/bus sees this live.
		_ = xbin.Publish(xbin.Resource("bus"), "events/created", ev)
		// The app refreshes this tile's card and open views (best effort).
		_ = xbin.TileChanged(r.Context(), "events", "day/"+ev.Day)
		ev.At = startOf(ev)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ev)
	}

	mux := http.NewServeMux()

	// GET /events?day=YYYY-MM-DD (default today) — role: reader
	mux.HandleFunc("GET /events", func(w http.ResponseWriter, r *http.Request) {
		day := r.URL.Query().Get("day")
		if day == "" {
			day = time.Now().Format(dayFmt)
		}
		events, err := dayEvents(day)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		_, _ = xbin.JSONETag(w, r, map[string]any{"day": day, "events": events})
	})

	// GET /upcoming?days=N (1–14, default 7) — role: reader. Today's events
	// (the past ones too: a reader decides what has passed) and the next
	// days', in order, at most upcomingMax. The card's one read.
	mux.HandleFunc("GET /upcoming", func(w http.ResponseWriter, r *http.Request) {
		days := 7
		if s := r.URL.Query().Get("days"); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil || n < 1 || n > 14 {
				http.Error(w, `{"error":"days is 1–14"}`, http.StatusBadRequest)
				return
			}
			days = n
		}
		now := time.Now()
		events := []Event{}
		for i := 0; i < days && len(events) < upcomingMax; i++ {
			evs, err := dayEvents(now.AddDate(0, 0, i).Format(dayFmt))
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			events = append(events, evs...)
		}
		if len(events) > upcomingMax {
			events = events[:upcomingMax]
		}
		zone, _ := now.Zone()
		// slot: what Hold would hold now (the card's "Hold {time}", D350)
		slot := freeFrom(quickStart(now, 0), dayEvents).UnixMilli()
		_, _ = xbin.JSONETag(w, r, map[string]any{"day": now.Format(dayFmt), "days": days, "zone": zone, "events": events, "slot": slot})
	})

	// POST /events {day, time, title} — role: writer
	mux.Handle("POST /events", xbin.RoleFunc("writer", func(w http.ResponseWriter, r *http.Request) {
		var ev Event
		if err := json.NewDecoder(r.Body).Decode(&ev); err != nil || ev.Day == "" || ev.Title == "" {
			http.Error(w, `{"error":"need {day, time?, title}"}`, http.StatusBadRequest)
			return
		}
		add(w, r, ev)
	}))

	// POST /events/quick {title?, in?, at?} — role: writer. An event at a
	// time this backend picks: `in` minutes from now (5–720), else `at` (ms:
	// the slot the card showed) while it is a free full or half hour at
	// least 10 minutes away, else the next free full or half hour at least
	// 10 minutes away (one an event starts at is passed over); titled
	// `title` (default "Hold").
	mux.Handle("POST /events/quick", xbin.RoleFunc("writer", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Title string `json:"title"`
			In    int    `json:"in"`
			At    int64  `json:"at"`
		}
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil && !errors.Is(err, io.EOF) {
			http.Error(w, `{"error":"want {title?, in?}"}`, http.StatusBadRequest)
			return
		}
		if b.In != 0 && (b.In < 5 || b.In > 720) {
			http.Error(w, `{"error":"in is 5–720 minutes"}`, http.StatusBadRequest)
			return
		}
		title := strings.TrimSpace(b.Title)
		if title == "" {
			title = "Hold"
		}
		now := time.Now()
		start := quickStart(now, b.In)
		if b.In == 0 {
			// the slot the card showed, while it is still one Hold would pick from (a kept copy's may have passed)
			if at := time.UnixMilli(b.At).In(time.Local); b.At > 0 && !at.Before(start) && at.Minute()%30 == 0 && at.Second() == 0 {
				start = at
			}
			// the next FREE slot: one an event already starts at is passed over (a second tap holds the next)
			start = freeFrom(start, dayEvents)
		}
		add(w, r, Event{Day: start.Format(dayFmt), Time: start.Format("15:04"), Title: title})
	}))

	xbin.Serve(mux)
}
