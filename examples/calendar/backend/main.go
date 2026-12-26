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
	// What the app's view adds to it; absent where nobody said.
	Minutes int    `json:"minutes,omitempty"` // how long it lasts
	Place   string `json:"place,omitempty"`
	Notes   string `json:"notes,omitempty"`
	// At is when it starts, ms since the epoch: Day and Time in this
	// backend's zone (time.Local: its TZ, UTC without one). Absent for an
	// all-day event. Computed on read, never stored.
	At int64 `json:"at,omitempty"`
}

const (
	dayFmt      = "2006-01-02"
	upcomingMax = 20 // events GET /upcoming lists at most
	rangeMax    = 62 // days GET /events?from=&to= answers at most
)

// readEvent reads an event a person wrote: its day and time as they stand,
// or, with "at", the moment they meant (their phone's clock may be in
// another zone than this backend's: at is what both agree on).
func readEvent(r *http.Request) (Event, error) {
	var ev Event
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&ev); err != nil {
		return ev, err
	}
	if ev.At > 0 {
		t := time.UnixMilli(ev.At).In(time.Local)
		ev.Day, ev.Time = t.Format(dayFmt), t.Format("15:04")
	}
	if ev.Day == "" || ev.Title == "" || ev.Minutes < 0 {
		return ev, errors.New("need {day, time?, title}, or {at, title}")
	}
	ev.At = 0
	return ev, nil
}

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

	// tell: the bus (anyone granted reader on res:apps/calendar/bus sees it
	// live) and the app, which refreshes this tile's card and open views.
	tell := func(r *http.Request, topic string, ev Event) {
		_ = xbin.Publish(xbin.Resource("bus"), topic, ev)
		_ = xbin.TileChanged(r.Context(), "events", "day/"+ev.Day)
	}

	// put stores ev, under a fresh id of its day unless it has one there,
	// tells of it and answers it.
	put := func(w http.ResponseWriter, r *http.Request, ev Event, topic string) {
		if !strings.HasPrefix(ev.ID, ev.Day+"/") {
			ev.ID = fmt.Sprintf("%s/%d", ev.Day, time.Now().UnixNano())
		}
		ev.At = 0
		if err := kv.PutJSON(ev.ID, ev); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		tell(r, topic, ev)
		ev.At = startOf(ev)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ev)
	}
	add := func(w http.ResponseWriter, r *http.Request, ev Event) {
		ev.ID = ""
		put(w, r, ev, "events/created")
	}

	// stored is the event a path names, if there is one.
	stored := func(r *http.Request) (Event, bool) {
		id := r.PathValue("id")
		var ev Event
		ok := id != "" && kv.GetJSON(id, &ev) == nil && ev.ID == id
		return ev, ok
	}

	// between lists the events from one day to another, both included.
	between := func(from, to string) ([]Event, error) {
		events := []Event{}
		first, _ := time.Parse(dayFmt, from)
		for m := first.AddDate(0, 0, 1-first.Day()); m.Format(dayFmt) <= to; m = m.AddDate(0, 1, 0) {
			keys, err := kv.List(m.Format("2006-01") + "-") // a month's keys at once
			if err != nil {
				return nil, err
			}
			for _, k := range keys {
				day, _, _ := strings.Cut(k, "/")
				var ev Event
				if day >= from && day <= to && kv.GetJSON(k, &ev) == nil {
					ev.At = startOf(ev)
					events = append(events, ev)
				}
			}
		}
		byStart(events)
		return events, nil
	}

	mux := http.NewServeMux()

	// GET /events?day=YYYY-MM-DD (default today), or ?from=&to= — role: reader
	mux.HandleFunc("GET /events", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Has("from") || q.Has("to") {
			from, err1 := time.Parse(dayFmt, q.Get("from"))
			to, err2 := time.Parse(dayFmt, q.Get("to"))
			if err1 != nil || err2 != nil || to.Before(from) || to.Sub(from) > rangeMax*24*time.Hour {
				xbin.WriteError(w, http.StatusBadRequest, fmt.Sprintf("from and to are days, at most %d apart", rangeMax))
				return
			}
			events, err := between(q.Get("from"), q.Get("to"))
			if err != nil {
				xbin.WriteError(w, http.StatusBadGateway, err.Error())
				return
			}
			_, _ = xbin.JSONETag(w, r, map[string]any{"from": q.Get("from"), "to": q.Get("to"), "events": events})
			return
		}
		day := q.Get("day")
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

	// POST /events {day, time, title} or {at, title}, and minutes, place,
	// notes — role: writer
	mux.Handle("POST /events", xbin.RoleFunc("writer", func(w http.ResponseWriter, r *http.Request) {
		ev, err := readEvent(r)
		if err != nil {
			http.Error(w, `{"error":"need {day, time?, title}"}`, http.StatusBadRequest)
			return
		}
		add(w, r, ev)
	}))

	// PUT /events/{id} — role: writer. The event as it is now; on another
	// day it gets another id (an id starts with its day).
	mux.Handle("PUT /events/{id...}", xbin.RoleFunc("writer", func(w http.ResponseWriter, r *http.Request) {
		old, ok := stored(r)
		if !ok {
			xbin.WriteError(w, http.StatusNotFound, "no such event")
			return
		}
		ev, err := readEvent(r)
		if err != nil {
			xbin.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		ev.ID = old.ID
		if ev.Day != old.Day {
			_ = kv.Delete(old.ID)
			tell(r, "events/deleted", old)
		}
		put(w, r, ev, "events/updated")
	}))

	// DELETE /events/{id} — role: writer. POST /events with what it was
	// brings it back (the view's Undo).
	mux.Handle("DELETE /events/{id...}", xbin.RoleFunc("writer", func(w http.ResponseWriter, r *http.Request) {
		old, ok := stored(r)
		if !ok {
			xbin.WriteError(w, http.StatusNotFound, "no such event")
			return
		}
		if err := kv.Delete(old.ID); err != nil {
			xbin.WriteError(w, http.StatusBadGateway, err.Error())
			return
		}
		tell(r, "events/deleted", old)
		w.WriteHeader(http.StatusNoContent)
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
