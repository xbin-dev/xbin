// Email backend (demo): shows one app consuming another's API server-side,
// and holds the made-up mailbox its view in the xbin app shows (mailbox.go).
// GET /today proxies to apps/calendar with this element's verified identity;
// the calendar sees X-XBin-From: apps/email, X-XBin-Role: reader.
// The IMAP password lives in this element's private vault (never in source).
//
// Its card on the xbin app's mobile screens (card.js, docs/native.md §The
// control kit) reads GET /card: what waits in the inbox and both facts at once, under an ETag (an
// unchanged answer is a 304). The calendar's changes reach the card without
// a poll: this backend follows res:apps/calendar/bus with a push
// subscription (it holds reader on it — a grant that waits for an approval
// until someone approves it) and calls its own TileChanged when an event
// is created there.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

const calendarEvents = "http://xbin/api/apps/calendar/events"

// event is what the card shows of a calendar event (apps/calendar's API.md).
type event struct {
	ID    string `json:"id"`
	Day   string `json:"day"`
	Time  string `json:"time"`
	Title string `json:"title"`
	At    int64  `json:"at,omitempty"`
}

// today is the calendar as this tile reads it: its events, or why not.
// State: "ok"; "refused" (apps/calendar answered 401/403: this tile's
// reader grant waits for an approval, or was revoked); "unreachable" (no
// such tile, or its backend didn't answer).
type today struct {
	State  string  `json:"state"`
	Status int     `json:"status,omitempty"`
	Error  string  `json:"error,omitempty"`
	Day    string  `json:"day,omitempty"`
	Events []event `json:"events"`
}

func readToday() today {
	resp, err := xbin.Client().Get(calendarEvents)
	if err != nil {
		return today{State: "unreachable", Error: err.Error(), Events: []event{}}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return today{State: "refused", Status: resp.StatusCode, Error: errorOf(body), Events: []event{}}
	case resp.StatusCode/100 != 2:
		return today{State: "unreachable", Status: resp.StatusCode, Error: errorOf(body), Events: []event{}}
	}
	t := today{State: "ok", Events: []event{}}
	if err := json.Unmarshal(body, &t); err != nil {
		return today{State: "unreachable", Status: resp.StatusCode, Error: "apps/calendar answered something else than its events", Events: []event{}}
	}
	t.State = "ok"
	if t.Events == nil {
		t.Events = []event{}
	}
	return t
}

// errorOf is an error answer's words: its {"error"}, else its first line.
func errorOf(body []byte) string {
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &e) == nil && e.Error != "" {
		return e.Error
	}
	s, _, _ := strings.Cut(strings.TrimSpace(string(body)), "\n")
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

// follow subscribes this backend to apps/calendar's bus — at start, and
// again when the card is read while it isn't yet (the reader grant may be
// approved later), at most once a minute. Idempotent by name.
type follow struct {
	mu    sync.Mutex
	ok    bool
	tried time.Time
}

func (f *follow) ensure() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ok || time.Since(f.tried) < time.Minute {
		return
	}
	f.tried = time.Now()
	if err := xbin.Subscribe("calendar-events", "res:apps/calendar/bus", "events/", "/bus/calendar"); err != nil {
		log.Printf("following apps/calendar's bus: %v (the card refreshes when pulled until the grant is approved)", err)
		return
	}
	f.ok = true
}

func main() {
	fol := &follow{}
	go fol.ensure()

	mux := http.NewServeMux()
	mail := &mailbox{letters: demoLetters()}
	mail.routes(mux)

	mux.HandleFunc("GET /today", func(w http.ResponseWriter, r *http.Request) {
		resp, err := xbin.Client().Get(calendarEvents)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	})

	// Demo of vault-held secrets: reports whether the IMAP password is set
	// (bx vault set apps/email imap-pass). Real code would open IMAP with it.
	mux.HandleFunc("GET /imap-status", func(w http.ResponseWriter, r *http.Request) {
		_, err := xbin.Secret("imap-pass")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"configured": err == nil})
	})

	// GET /card — what the card shows: the inbox's newest letters and how
	// many are unread, whether the IMAP password is set, and today's events
	// read from apps/calendar (or why they can't be), under an ETag.
	mux.HandleFunc("GET /card", func(w http.ResponseWriter, r *http.Request) {
		go fol.ensure()
		_, err := xbin.Secret("imap-pass")
		_, _ = xbin.JSONETag(w, r, map[string]any{
			"imap":     map[string]bool{"configured": err == nil},
			"calendar": readToday(),
			"mail":     mail.unread(),
		})
	})

	// POST /bus/calendar — xbind delivers apps/calendar's events/… here
	// (the push subscription above): the card and open views refresh.
	mux.HandleFunc("POST /bus/calendar", func(w http.ResponseWriter, r *http.Request) {
		if xbin.Caller(r).From != "xbin/bus" {
			xbin.WriteError(w, http.StatusForbidden, "deliveries come from xbin/bus")
			return
		}
		var ev xbin.BusEvent
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&ev)
		if err := xbin.TileChanged(r.Context(), "today"); err != nil {
			log.Printf("tile-changed after %s: %v", ev.Topic, err)
		}
		fmt.Fprintln(w, `{"ok":true}`)
	})

	xbin.Serve(mux)
}
