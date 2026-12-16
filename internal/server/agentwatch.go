package server

// agentwatch.go — who is watching an agent session (D347): a turn that ends
// while its person watches is born read in their inbox (internal/push
// agentNote). Watching is what xbind can know: one of the person's own
// clients holds the session's event stream open — GET
// /term/sessions/{id}/events?follow=1, which the app's session view and
// `bx agent follow` use. The web's Agent tab reads its session's events
// from /ws/events, which carries every session of the person, so which
// session a tab shows isn't known here: the page marks its session's rows
// read itself (POST /notifications/read {group: "agent/<id>"}).

import (
	"sync"

	"github.com/xbin-dev/xbin/internal/auth"
)

// agentWatchers counts the open follow streams by session and person.
type agentWatchers struct {
	mu sync.Mutex
	n  map[string]int // session \x00 person → streams
}

// watcherKey is the person a follower is: a user id, or "owner" for the
// root token; "" for no person (a tile's own credential).
func watcherKey(p auth.Principal) string {
	switch {
	case p.ViewAs(), p.Preview():
		return "" // an admin's view of someone, or xbind's own render of their view, watches nothing of theirs
	case p.UserID != "":
		return p.UserID
	case p.Owner:
		return "owner"
	}
	return ""
}

// watchAgent counts p's follow stream on session until done is called.
func (s *Server) watchAgent(session string, p auth.Principal) (done func()) {
	who := watcherKey(p)
	if who == "" {
		return func() {}
	}
	k := session + "\x00" + who
	w := &s.watchers
	w.mu.Lock()
	if w.n == nil {
		w.n = map[string]int{}
	}
	w.n[k]++
	w.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			w.mu.Lock()
			if w.n[k]--; w.n[k] <= 0 {
				delete(w.n, k)
			}
			w.mu.Unlock()
		})
	}
}

// Watching reports whether one of user's own clients follows session's
// events now (the push plane's Watching).
func (s *Server) Watching(user, session string) bool {
	w := &s.watchers
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.n[session+"\x00"+user] > 0
}
