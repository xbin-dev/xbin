// Counter backend — the "hello world" of xbin Go backends.
// Save this file and xbind rebuilds + swaps it in about a second.
//
// Beside the count, what its card on the app's mobile screens shows (card.js,
// docs/native.md §The control kit): a goal and a step the card sets, the
// last increments, all read from GET /stats under an ETag (an unchanged
// answer is a 304), and TileChanged after every write so the app refreshes
// the card only when something did change.
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

type increment struct {
	At    int64  `json:"at"` // ms since the epoch
	By    string `json:"by"` // who: the signed-in person, else the caller
	Count int64  `json:"count"`
}

type counter struct {
	mu      sync.Mutex
	count   int64
	step    int64
	goal    int64
	history []increment // newest first, at most 8

	// what the last reset cleared, so it can be taken back (POST /reset/undo)
	cleared *stats
}

type stats struct {
	Count   int64       `json:"count"`
	Step    int64       `json:"step"`
	Goal    int64       `json:"goal"`
	History []increment `json:"history"`
}

func (c *counter) stats() stats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return stats{Count: c.count, Step: c.step, Goal: c.goal, History: append([]increment{}, c.history...)}
}

// who: the person driving the call, else the verified caller.
func who(r *http.Request) string {
	ci := xbin.Caller(r)
	if ci.User != "" {
		return ci.User
	}
	return ci.From
}

// changed: tell the app (and every open view) that what the card shows changed.
func changed(r *http.Request, keys ...string) { _ = xbin.TileChanged(r.Context(), keys...) }

// value reads {"value": n} and keeps it within lo…hi.
func value(r *http.Request, lo, hi int64) (int64, error) {
	var b struct {
		Value *float64 `json:"value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil || b.Value == nil {
		return 0, fmt.Errorf(`want {"value": n}`)
	}
	return min(hi, max(lo, int64(*b.Value))), nil
}

func main() {
	c := &counter{step: 1, goal: 100}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /count", func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		n := c.count
		c.mu.Unlock()
		fmt.Fprintf(w, `{"count":%d,"servedTo":%q}`+"\n", n, xbin.Caller(r).From)
	})
	mux.Handle("POST /count", xbin.RoleFunc("writer", func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		c.count += c.step
		n := c.count
		c.history = append([]increment{{At: time.Now().UnixMilli(), By: who(r), Count: n}}, c.history...)
		if len(c.history) > 8 {
			c.history = c.history[:8]
		}
		c.mu.Unlock()
		changed(r, "count")
		fmt.Fprintf(w, `{"count":%d}`+"\n", n)
	}))
	mux.HandleFunc("GET /stats", func(w http.ResponseWriter, r *http.Request) {
		_, _ = xbin.JSONETag(w, r, c.stats())
	})
	mux.Handle("PUT /goal", xbin.RoleFunc("writer", func(w http.ResponseWriter, r *http.Request) {
		v, err := value(r, 1, 1000)
		if err != nil {
			http.Error(w, `{"error":"want {\"value\": n}"}`, http.StatusBadRequest)
			return
		}
		c.mu.Lock()
		c.goal = v
		c.mu.Unlock()
		changed(r, "goal")
		fmt.Fprintf(w, `{"goal":%d}`+"\n", v)
	}))
	mux.Handle("PUT /step", xbin.RoleFunc("writer", func(w http.ResponseWriter, r *http.Request) {
		v, err := value(r, 1, 10)
		if err != nil {
			http.Error(w, `{"error":"want {\"value\": n}"}`, http.StatusBadRequest)
			return
		}
		c.mu.Lock()
		c.step = v
		c.mu.Unlock()
		changed(r, "step")
		fmt.Fprintf(w, `{"step":%d}`+"\n", v)
	}))
	mux.Handle("POST /reset", xbin.RoleFunc("writer", func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		if c.count != 0 || len(c.history) > 0 {
			c.cleared = &stats{Count: c.count, History: c.history}
		}
		c.count, c.history = 0, nil
		c.mu.Unlock()
		changed(r, "count")
		fmt.Fprintln(w, `{"count":0}`)
	}))
	// the way back from a reset: what was counted since goes on top of it
	mux.Handle("POST /reset/undo", xbin.RoleFunc("writer", func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		if b := c.cleared; b != nil {
			for i := range c.history {
				c.history[i].Count += b.Count
			}
			c.count += b.Count
			c.history = append(c.history, b.History...)
			c.history = c.history[:min(len(c.history), 8)]
			c.cleared = nil
		}
		n := c.count
		c.mu.Unlock()
		changed(r, "count")
		fmt.Fprintf(w, `{"count":%d}`+"\n", n)
	}))

	xbin.Serve(mux)
}
