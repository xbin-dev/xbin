// Package tiletools is the door's tools for a tile's runtime and its
// deployments (D343): tile_status, tile_build, tile_logs, tile_deploy and
// tile_deployment, which every agent session is given through xbind's one
// MCP server (internal/agenttools).
//
// A tool is judged exactly as the same `bx` command run in that session:
// each request it makes is one of xbind's own API routes — the ones behind
// `bx status`, `bx build`, `bx logs`, `bx deploy`, `bx promote`, `bx
// rollback` and `bx deployment` — served in-process as the session's principal (what its
// terminal token authenticates as at that moment, agenttools.Session.Who)
// through every gate the API has (server.ServeAPIAs). No rule is copied
// here: what the plane refuses, the tool refuses, in the plane's words.
// What a tool adds is the client's part `bx` plays — the dry run, the
// person's word before shipping onto the primary or deleting data, waiting
// for a deploy — and words for a model.
//
// No call blocks long (some MCP clients give up on a call after about 60
// seconds): a tool answers within its wait (45 s unless wait_seconds says
// otherwise) with what is known so far, and the same call again joins the
// operation in progress (flight.go).
//
// A session without the tile API (a code-only session) has no principal:
// it is offered tile_status, in a reduced form whose facts boot answers for
// its own tile (Deps.Bare), and tile_build, which boot runs for its own
// tile (Deps.BareBuild): a build is what its saves do at its turn's end
// anyway (D344). Nothing else of these tools.
package tiletools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/internal/turnhold"
)

// Deps is what the tools need of xbind.
type Deps struct {
	// Serve serves one request of xbind's own API as p, exactly as the API
	// serves a credential that authenticated as p (server.ServeAPIAs).
	Serve func(w http.ResponseWriter, r *http.Request, p auth.Principal)
	// Bare answers a code-only session's tile_status: where saves go and
	// how the backend saves reach fares, for the session's own tile, while
	// its person may still open a terminal there (an error otherwise). nil:
	// a code-only session's tile_status says it has no tile API, nothing
	// more.
	Bare func(person, tile string) (Bare, error)
	// BareBuild is a code-only session's tile_build: build now of its own
	// tile, while its person may still open a terminal there, with the
	// refusals a build now has for anyone (live reload paused, a target
	// assigned a branch). nil: a code-only session isn't offered tile_build.
	BareBuild func(ctx context.Context, person, tile string) (runner.BuildResult, error)
	// BuildSeveral is tile_build of a session on several tiles that names
	// none: every one with changes, or that failed last time, as one build,
	// each judged as its own
	// build would be (POST /tile-build with that tile's token; BareBuild for
	// a code-only session). One answer for each of the session's tiles, in
	// their order.
	BuildSeveral func(ctx context.Context, s agenttools.Session) ([]TileBuilt, error)
	// Builds hears that a session on several tiles builds, and ended, once,
	// how that went. The session may not have been answered by then, its turn
	// may even have ended: who tells it then calls forget first, and the same
	// call builds again instead of answering this one. told hears what the
	// session has been answered, so that nobody tells it a second time. nil:
	// nobody would.
	Builds func(session string) (ended func(forget func(), built ...runner.BuildResult), told func(built ...runner.BuildResult))
	// Now is the clock (nil: time.Now).
	Now func() time.Time
}

// Bare is what a code-only session learns of its tile: the facts its own
// saves change.
type Bare struct {
	Backend    bool   // the tile has a backend
	Record     bool   // the tile has deployments (or a paused live reload)
	Primary    string // the primary ("main" without a record)
	LiveReload string // the deployment saves reach; "" while paused
	Deployment string // the deployment State describes: LiveReload, else the primary
	State      string // its backend: static | idle | building | healthy | failed | crash-looping
	Gen        int
	Error      string // its last error, at most 2 KiB
	// Hold is the tile's hold while an agent works (D344); nil: none.
	Hold *turnhold.Status
}

// Register adds the tools to r.
func Register(r *agenttools.Registry, d Deps) {
	t := newTools(d)
	r.MustRegister(t.statusTool())
	r.MustRegister(t.buildTool())
	r.MustRegister(t.logsTool())
	r.MustRegister(t.deployTool())
	r.MustRegister(t.deploymentTool())
}

// tools holds what every tool shares: xbind, the clock, and the operations
// in flight (flight.go).
type tools struct {
	d   Deps
	now func() time.Time

	mu      sync.Mutex
	flights map[string]*flight
}

func newTools(d Deps) *tools {
	t := &tools{d: d, now: d.Now, flights: map[string]*flight{}}
	if t.now == nil {
		t.now = time.Now
	}
	return t
}

// withAPI is the Offered predicate of a tool that needs the tile API.
func withAPI(s agenttools.Session) bool { return s.API && s.Tile != "" }

// ---- the session, and calling xbind as it ----

// errNoAPI and errGone are a session's two ways of having no principal.
const (
	noAPIText = "This session has no tile API (it was opened without one), so it can't read or change the tile's deployments: " +
		"ask the person to open a session with the tile API on if this is needed."
	goneText = "This session can no longer act on xbind: its person's account was disabled or removed, or the session is ending. Nothing was done."
)

// who is the session's principal now, or the answer that says why there
// is none.
func who(s agenttools.Session) (auth.Principal, *agenttools.Result) {
	if !s.API {
		r := agenttools.Errorf("%s", noAPIText)
		return auth.Principal{}, &r
	}
	p, ok := s.Who()
	if !ok {
		r := agenttools.Errorf("%s", goneText)
		return auth.Principal{}, &r
	}
	return p, nil
}

// reply is one answer of xbind's API.
type reply struct {
	status int
	header http.Header
	body   []byte
	cut    bool // the body was longer than the caller kept
}

func (r reply) ok() bool { return r.status >= 200 && r.status < 300 }

// apiError is an error answer as the API words it: {error, docs, refusal}.
type apiError struct {
	Status  int
	Msg     string
	Refusal string
}

func (e *apiError) Error() string { return e.Msg }

func (r reply) err() *apiError {
	var b struct {
		Error   string `json:"error"`
		Refusal string `json:"refusal"`
	}
	e := &apiError{Status: r.status}
	if json.Unmarshal(r.body, &b) == nil && b.Error != "" {
		e.Msg, e.Refusal = b.Error, b.Refusal
	} else {
		e.Msg = strings.TrimSpace(string(r.body))
	}
	if e.Msg == "" {
		e.Msg = http.StatusText(r.status)
	}
	return e
}

// maxBody is what a tool keeps of one answer by default.
const maxBody = 4 << 20

// call serves one request of xbind's API as p: method and path (with its
// query), a JSON body (nil: none), keeping at most max bytes of the answer.
func (t *tools) call(ctx context.Context, p auth.Principal, method, path string, body any, max int) reply {
	if t.d.Serve == nil {
		return reply{status: http.StatusNotImplemented, body: []byte(`{"error":"this xbind does not serve its API to the door's tools"}`)}
	}
	var rd io.Reader = http.NoBody
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return reply{status: http.StatusInternalServerError, body: []byte(`{"error":"the tool could not encode its request"}`)}
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://xbin"+path, rd)
	if err != nil {
		return reply{status: http.StatusInternalServerError, body: []byte(`{"error":"the tool built a bad request"}`)}
	}
	// no client address: one that is nobody's (TEST-NET-1), so nothing keyed
	// on a client's address — a loopback's trust, a warm IP — applies
	req.RemoteAddr = "192.0.2.0:0"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := &capWriter{header: http.Header{}, max: max}
	t.d.Serve(w, req, p)
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return reply{status: w.status, header: w.header, body: w.buf.Bytes(), cut: w.cut}
}

// get is call for a GET of path with q.
func (t *tools) get(ctx context.Context, p auth.Principal, path string, q url.Values, max int) reply {
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return t.call(ctx, p, http.MethodGet, path, nil, max)
}

// capWriter is a ResponseWriter that keeps at most max bytes.
type capWriter struct {
	header http.Header
	status int
	buf    bytes.Buffer
	max    int
	cut    bool
}

func (w *capWriter) Header() http.Header { return w.header }

func (w *capWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
}

func (w *capWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if room := w.max - w.buf.Len(); room < len(b) {
		if room > 0 {
			w.buf.Write(b[:room])
		}
		w.cut = true
		return len(b), nil
	}
	return w.buf.Write(b)
}

func (w *capWriter) Flush() {}

// ---- how long a call may take ----

const (
	defaultWait = 45 * time.Second // under the ~60 s some MCP clients give a call
	maxWait     = 10 * time.Minute // under the door's own 15 minutes a call
)

// waitArg is a call's wait_seconds: absent the default, bounded.
func waitArg(v *int) (time.Duration, error) {
	if v == nil {
		return defaultWait, nil
	}
	if *v < 0 || *v > int(maxWait/time.Second) {
		return 0, fmt.Errorf("wait_seconds is 0 to %d", int(maxWait/time.Second))
	}
	return time.Duration(*v) * time.Second, nil
}

const waitSchema = `"wait_seconds":{"type":"integer","minimum":0,"maximum":600,"description":"How long this call may wait for the result before it answers with what is known so far (default 45). ` +
	`Raise it only if your client lets a tool call run that long."}`

// ---- words ----

// short is a principal's or actor's name for a sentence: "user:ana" → "ana".
func short(by string) string {
	if strings.HasPrefix(by, "user:") {
		return by[len("user:"):]
	}
	if by == "" {
		return "someone"
	}
	return by
}

// ago is how long ago an RFC 3339 time was ("" for none or a bad one).
func (t *tools) ago(at string) string {
	ts, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return ""
	}
	return words(t.now().Sub(ts)) + " ago"
}

// words is a duration a person says: 40s, 3m, 2h10m, 3d.
func words(d time.Duration) string {
	switch {
	case d < 0:
		d = 0
		fallthrough
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d/time.Second))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 48*time.Hour:
		h, m := int(d/time.Hour), int(d%time.Hour/time.Minute)
		if m == 0 {
			return fmt.Sprintf("%dh", h)
		}
		return fmt.Sprintf("%dh%dm", h, m)
	}
	return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
}

// clip is s at most n bytes, on a rune boundary, with "…" when cut.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && n < len(s) && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n] + "…"
}

// table renders rows as aligned columns (two spaces apart), each line
// indented by two spaces and trimmed on the right.
func table(rows [][]string) string {
	width := map[int]int{}
	for _, r := range rows {
		for i, c := range r {
			width[i] = max(width[i], len([]rune(c)))
		}
	}
	var b strings.Builder
	for _, r := range rows {
		var line strings.Builder
		line.WriteString("  ")
		for i, c := range r {
			line.WriteString(c)
			if i < len(r)-1 {
				line.WriteString(strings.Repeat(" ", width[i]-len([]rune(c))+2))
			}
		}
		b.WriteString(strings.TrimRight(line.String(), " ") + "\n")
	}
	return b.String()
}

// result is a tool's answer: text for the model and the same facts for a
// client that reads structured content. The structured content starts with
// the text itself ("text"): some clients hand their model the structured
// content alone when there is one (Claude Code's JSON of it; OpenCode's
// Code Mode gives its script nothing else), and the words are what a model
// needs most.
func result(text string, facts any) agenttools.Result {
	text = strings.TrimRight(text, "\n")
	return agenttools.Result{Text: text, Structured: withText(text, facts)}
}

// withText is facts, a JSON object, with "text" as its first member.
func withText(text string, facts any) json.RawMessage {
	tb, _ := json.Marshal(text)
	fb, err := json.Marshal(facts)
	if err != nil || len(fb) < 2 || fb[0] != '{' || string(fb) == "{}" || string(fb) == "null" {
		return json.RawMessage(`{"text":` + string(tb) + `}`)
	}
	return json.RawMessage(`{"text":` + string(tb) + `,` + string(fb[1:]))
}

// failed is a tool's error answer, with its facts.
func failed(text string, facts any) agenttools.Result {
	r := result(text, facts)
	r.IsError = true
	return r
}
