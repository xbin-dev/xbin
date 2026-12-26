// overview.go — GET /overview: the tile at a glance, for its native view and
// card (native/main.js, card.js): each backend with its counters and how its
// calls last went, what was used day by day, and the last calls that failed.
//
// Days are the counters of stats.go by UTC day, the last 60, for the whole
// gateway: never whose. Problems are kept as a kind and the provider's own
// error code ("insufficient_quota"), the backend and the model, never the
// provider's message (it may quote the prompt) and never who called: a
// person's calls are nobody else's to read (callers_view.go).
package main

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
	"github.com/xbin-dev/xbin/sdk/llm"
)

const (
	maxDays     = 60
	maxProblems = 20
)

// day is what was used on one UTC day.
type day struct {
	Day string `json:"day"` // 2026-12-26
	stats
}

// problem is a kind of failure, as often as it came in a row.
type problem struct {
	At      int64  `json:"at"` // the newest, unix ms
	Kind    string `json:"kind"`
	Backend string `json:"backend"`
	Model   string `json:"model,omitempty"`
	Status  int    `json:"status,omitempty"`
	Code    string `json:"code,omitempty"`
	Count   int    `json:"count"`
}

// lastCall is how a backend's calls last went, unix ms (since the start).
type lastCall struct {
	OK   int64 `json:"ok,omitempty"`
	Fail int64 `json:"fail,omitempty"`
}

var hist struct {
	sync.Mutex
	loaded   bool
	days     []day
	problems []problem
	last     map[string]lastCall
}

func loadHist() { // hist held
	if hist.loaded {
		return
	}
	hist.loaded, hist.days, hist.problems, hist.last = true, nil, nil, map[string]lastCall{}
	_ = kv.GetJSON("days", &hist.days)
	_ = kv.GetJSON("problems", &hist.problems)
}

// countDay adds an ended call to its day.
func countDay(u llm.Usage, cost float64) {
	hist.Lock()
	defer hist.Unlock()
	loadHist()
	today := now().UTC().Format(time.DateOnly)
	if n := len(hist.days); n == 0 || hist.days[n-1].Day != today {
		hist.days = append(hist.days, day{Day: today})
	}
	if n := len(hist.days) - maxDays; n > 0 {
		hist.days = slices.Delete(hist.days, 0, n)
	}
	d := &hist.days[len(hist.days)-1]
	d.Reqs++
	d.TokIn += u.InputTokens
	d.TokOut += u.OutputTokens
	d.Cost += cost
	_ = kv.PutJSON("days", hist.days)
}

// Kinds of problems: what a person would do something about.
const (
	probUnreachable = "unreachable" // the provider didn't answer
	probKey         = "key"         // it refused the key, or there is none
	probQuota       = "quota"       // the quota or the balance is used up
	probRate        = "rate"        // a short-term limit, past the time a call is held
	probModel       = "model"       // no such model there
	probRequest     = "request"     // it didn't take the request
	probProvider    = "provider"    // its own error
)

func kindOf(status int, body []byte) string {
	switch {
	case llm.UsedUp(status, body):
		return probQuota
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		return probKey
	case status == http.StatusTooManyRequests:
		return probRate
	case status == http.StatusNotFound:
		return probModel
	case status >= 500:
		return probProvider
	}
	return probRequest
}

// codeRe is what an error's code or type may look like: a word for machines,
// never a sentence.
var codeRe = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,60}$`)

func codeOf(body []byte) string {
	e, ok := llm.ParseError(body)
	if !ok {
		return ""
	}
	if c, _ := e.Code.(string); codeRe.MatchString(c) {
		return c
	}
	if codeRe.MatchString(e.Type) {
		return e.Type
	}
	return ""
}

// ended notes how a call to a backend went: status 0 when it never answered.
func ended(backend, model string, status int, body []byte) {
	at := now().UnixMilli()
	hist.Lock()
	defer hist.Unlock()
	loadHist()
	l := hist.last[backend]
	if status > 0 && status < 400 {
		l.OK = at
		hist.last[backend] = l
		return
	}
	l.Fail = at
	hist.last[backend] = l
	p := problem{At: at, Kind: probUnreachable, Backend: backend, Model: clipModel(model), Status: status, Count: 1}
	if status > 0 {
		p.Kind, p.Code = kindOf(status, body), codeOf(body)
	}
	for i, q := range hist.problems { // the same one again: one line, counted
		if q.Kind == p.Kind && q.Backend == p.Backend && q.Model == p.Model && q.Code == p.Code {
			p.Count += q.Count
			hist.problems = slices.Delete(hist.problems, i, i+1)
			break
		}
	}
	hist.problems = append(hist.problems, p)
	if n := len(hist.problems) - maxProblems; n > 0 {
		hist.problems = slices.Delete(hist.problems, 0, n)
	}
	_ = kv.PutJSON("problems", hist.problems)
}

// clipModel bounds a model's id: the caller wrote it.
func clipModel(m string) string {
	if r := []rune(m); len(r) > 120 {
		return string(r[:120])
	}
	return m
}

// changedSoon tells who shows the tile that a call ended (xbind sends it on
// at most once a second). Off a call's path: it waits for nothing.
var changedSoon = func() {
	go func() {
		ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_ = xbin.TileChanged(ctx, "calls")
	}()
}

func handleOverview(w http.ResponseWriter, r *http.Request) {
	loadStats()
	c := loadConfig()
	type be struct {
		Name     string   `json:"name"`
		Host     string   `json:"host"`
		BaseURL  string   `json:"baseURL"`
		HasToken bool     `json:"hasToken"`
		Active   int      `json:"active"`
		Last     lastCall `json:"last"`
		stats
	}
	bes := []be{}
	for _, n := range backendNames(c) {
		b := be{Name: n, BaseURL: c.Backends[n].BaseURL, Host: c.Backends[n].BaseURL, HasToken: tokenFor(n) != ""}
		if u, err := url.Parse(b.BaseURL); err == nil && u.Host != "" {
			b.Host = u.Host
		}
		bes = append(bes, b)
	}
	statsMu.Lock()
	for i := range bes {
		if s := statsBy[bes[i].Name]; s != nil {
			bes[i].stats = *s
		}
		bes[i].Active = active[bes[i].Name]
	}
	statsMu.Unlock()
	hist.Lock()
	loadHist()
	for i := range bes {
		bes[i].Last = hist.last[bes[i].Name]
	}
	days, problems := slices.Clone(hist.days), slices.Clone(hist.problems)
	hist.Unlock()
	slices.Reverse(problems) // the newest first
	if days == nil {
		days = []day{}
	}
	if problems == nil {
		problems = []problem{}
	}
	caller := xbin.Caller(r)
	_, _ = xbin.JSONETag(w, r, map[string]any{"backends": bes, "days": days, "problems": problems, "today": now().UTC().Format(time.DateOnly),
		"aliases": len(c.Aliases), "priced": len(c.Pricing) > 0, "mayChange": caller.User == "" || caller.UserCanWrite()})
}
