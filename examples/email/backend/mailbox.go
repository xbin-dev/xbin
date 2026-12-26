// The mailbox the app's view shows (native.js): made-up letters, kept in
// memory, so a restart brings them back. A mail tile of yours reads IMAP (or
// a store of its own) here and keeps the routes and their shapes.
//
//	GET    /letters       every letter, newest first, without its body
//	GET    /letters/{id}  one, with its text and its HTML
//	PATCH  /letters       {"<id>": {"box": "archive", "unread": false}, …}
//	POST   /letters       {to, subject, text}: a letter of the person's own, in sent
//	DELETE /letters/{id}  takes one of those back
package main

import (
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

type person struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

type letter struct {
	ID      string   `json:"id"`
	Box     string   `json:"box"` // inbox | archive | bin | sent
	From    person   `json:"from"`
	To      []person `json:"to"`
	Subject string   `json:"subject"`
	Preview string   `json:"preview"`
	At      int64    `json:"at"` // ms since the epoch
	Unread  bool     `json:"unread"`
	Text    string   `json:"text,omitempty"` // GET /letters/{id} alone
	HTML    string   `json:"html,omitempty"` // …where the letter has one
}

type mailbox struct {
	mu      sync.Mutex
	letters []*letter
	next    int
}

var me = person{"Nora Lind", "nora@fieldnotes.example"}

var boxes = map[string]bool{"inbox": true, "archive": true, "bin": true, "sent": true}

// preview is how a letter starts, on one line.
func preview(text string) string {
	r := []rune(strings.Join(strings.Fields(text), " "))
	return string(r[:min(len(r), 200)])
}

// list is every letter without its body, newest first.
func (m *mailbox) list() []letter {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]letter, 0, len(m.letters))
	for _, l := range m.letters {
		c := *l
		c.Preview, c.Text, c.HTML = preview(c.Text), "", ""
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At })
	return out
}

// unread is how many letters of the inbox wait, and the newest three of it:
// what the card shows.
func (m *mailbox) unread() map[string]any {
	n, latest := 0, []letter{}
	for _, l := range m.list() {
		if l.Box != "inbox" {
			continue
		}
		if l.Unread {
			n++
		}
		if len(latest) < 3 {
			latest = append(latest, l)
		}
	}
	return map[string]any{"unread": n, "latest": latest}
}

func (m *mailbox) find(id string) *letter {
	for _, l := range m.letters {
		if l.ID == id {
			return l
		}
	}
	return nil
}

func (m *mailbox) routes(mux *http.ServeMux) {
	changed := func(r *http.Request) { _ = xbin.TileChanged(r.Context(), "letters") }

	mux.HandleFunc("GET /letters", func(w http.ResponseWriter, r *http.Request) {
		_, _ = xbin.JSONETag(w, r, map[string]any{"me": me, "letters": m.list()})
	})

	mux.HandleFunc("GET /letters/{id}", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		l := m.find(r.PathValue("id"))
		var out letter
		if l != nil {
			out = *l
		}
		m.mu.Unlock()
		if l == nil {
			xbin.WriteError(w, http.StatusNotFound, "no such letter")
			return
		}
		_, _ = xbin.JSONETag(w, r, out)
	})

	// One route moves letters and marks them, one or many, there and back:
	// what the view sends to undo a change is what they were before it.
	mux.Handle("PATCH /letters", xbin.RoleFunc("writer", func(w http.ResponseWriter, r *http.Request) {
		var set map[string]struct {
			Box    *string `json:"box"`
			Unread *bool   `json:"unread"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&set); err != nil {
			xbin.WriteError(w, http.StatusBadRequest, `want {"<id>": {"box", "unread"}}`)
			return
		}
		for _, o := range set {
			if o.Box != nil && !boxes[*o.Box] {
				xbin.WriteError(w, http.StatusBadRequest, "box is inbox, archive, bin or sent")
				return
			}
		}
		m.mu.Lock()
		for id, o := range set {
			if l := m.find(id); l != nil {
				if o.Box != nil {
					l.Box = *o.Box
				}
				if o.Unread != nil {
					l.Unread = *o.Unread
				}
			}
		}
		m.mu.Unlock()
		changed(r)
		w.WriteHeader(http.StatusNoContent)
	}))

	// Real code would hand the letter to an SMTP server here.
	mux.Handle("POST /letters", xbin.RoleFunc("writer", func(w http.ResponseWriter, r *http.Request) {
		var l letter
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&l); err != nil || len(l.To) == 0 {
			xbin.WriteError(w, http.StatusBadRequest, "want {to: [{name, email}], subject, text}")
			return
		}
		m.mu.Lock()
		m.next++
		l = letter{ID: "s" + strconv.Itoa(m.next), Box: "sent", From: me, To: l.To, Subject: l.Subject, Text: l.Text, At: time.Now().UnixMilli()}
		m.letters = append(m.letters, &l)
		m.mu.Unlock()
		changed(r)
		xbin.WriteJSON(w, http.StatusCreated, map[string]string{"id": l.ID})
	}))

	mux.Handle("DELETE /letters/{id}", xbin.RoleFunc("writer", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		m.mu.Lock()
		kept := m.letters[:0]
		for _, l := range m.letters {
			if l.ID != id || l.Box != "sent" {
				kept = append(kept, l)
			}
		}
		m.letters = kept
		m.mu.Unlock()
		changed(r)
		w.WriteHeader(http.StatusNoContent)
	}))
}
