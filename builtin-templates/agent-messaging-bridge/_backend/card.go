// card.go — what the bridge's card on the xbin app's mobile screens reads
// (card.js, docs/native.md §The control kit): one small answer under an
// ETag (an unchanged one is a 304), and the changed signal — xbind's
// tile-changed, which refreshes the card only when something it shows
// changed: the connection's phase, a message either way, an error, a
// channel's claim.
package main

import (
	"context"
	"log"
	"net/http"
	"sort"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// cardEvent is one moment the card names: when, where, who (never what
// was said: the card is a glance, the page has the words).
type cardEvent struct {
	At    int64  `json:"at"` // unix ms
	Where string `json:"where,omitempty"`
	Who   string `json:"who,omitempty"`
	Text  string `json:"text,omitempty"` // an error's words only
}

// cardView is GET /card.
type cardView struct {
	Platform  string     `json:"platform"` // its name ("console", "slack")
	Title     string     `json:"title"`    // how people call it ("Console", "Slack")
	Phase     string     `json:"phase"`    // needs-agent | needs-secrets | connecting | connected | error
	Detail    string     `json:"detail,omitempty"`
	Since     int64      `json:"since,omitempty"` // connected since (unix ms)
	Accounts  int        `json:"accounts"`        // accounts said hello for
	Claimed   int        `json:"claimed"`         // of them, channels active on the agent
	Unclaimed int        `json:"unclaimed"`       // waiting for a manager to claim them
	In        int        `json:"in"`              // messages in the recent log (the last 50 events)
	Out       int        `json:"out"`
	Failed    int        `json:"failed,omitempty"` // messages not sent or not delivered, of the ones kept (history.go)
	LastIn    *cardEvent `json:"lastIn,omitempty"`
	LastOut   *cardEvent `json:"lastOut,omitempty"`
	LastError *cardEvent `json:"lastError,omitempty"`
	Agent     bool       `json:"agent"` // bound to an agent
}

func (t *Tile) cardView() cardView {
	t.mu.Lock()
	st, p := t.st, t.plat
	v := cardView{Platform: st.Platform, Title: st.Platform, Phase: st.Phase, Detail: st.Detail, Agent: t.agent.base != ""}
	if st.Since > 0 {
		v.Since = st.Since * 1000
	}
	ids := make([]string, 0, len(t.channels))
	for id := range t.channels {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		v.Accounts++
		switch t.channels[id].Claimed {
		case "active":
			v.Claimed++
		case "unclaimed", "":
			v.Unclaimed++
		}
	}
	for _, e := range t.events {
		ce := &cardEvent{At: e.At * 1000, Where: e.Where, Who: e.Who}
		switch e.Kind {
		case "in":
			v.In++
			v.LastIn = ce
		case "out":
			v.Out++
			v.LastOut = ce
		case "error":
			ce.Text = clip(e.Text, 120)
			v.LastError = ce
		}
	}
	for _, m := range t.hist {
		if m.State == "failed" {
			v.Failed++
		}
	}
	t.mu.Unlock()
	if p != nil {
		if info := p.Info(); info.Title != "" {
			v.Title = info.Title
		}
	}
	if v.Phase == "" {
		v.Phase = "connecting"
	}
	return v
}

func (t *Tile) handleCard(w http.ResponseWriter, r *http.Request) {
	_, _ = xbin.JSONETag(w, r, t.cardView())
}

// changeNote coalesces the changed signal: the keys of a burst go out in
// one call, at most one a second (xbind merges to one a second anyway; this
// saves the calls). send nil: nothing is said (tests that don't listen).
type changeNote struct {
	mu      sync.Mutex
	keys    map[string]bool
	pending bool
	every   time.Duration
	send    func(keys []string)
}

func (n *changeNote) note(keys ...string) {
	if n == nil || n.send == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.keys == nil {
		n.keys = map[string]bool{}
	}
	for _, k := range keys {
		n.keys[k] = true
	}
	if n.pending {
		return
	}
	n.pending = true
	time.AfterFunc(n.every, n.flush)
}

func (n *changeNote) flush() {
	n.mu.Lock()
	keys := make([]string, 0, len(n.keys))
	for k := range n.keys {
		keys = append(keys, k)
	}
	n.keys, n.pending = nil, false
	n.mu.Unlock()
	sort.Strings(keys)
	n.send(keys)
}

// tileChanged is the changed signal through xbind (best effort: an xbind
// before D349 answers 404, said once in the log).
func tileChanged() func(keys []string) {
	var once sync.Once
	return func(keys []string) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := xbin.TileChanged(ctx, keys...); err != nil {
			once.Do(func() { log.Printf("tile-changed: %v (the app's card refreshes when pulled)", err) })
		}
	}
}
