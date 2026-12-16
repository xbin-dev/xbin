package tiletools

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/auth"
)

const fakeLog = `old line of gen 4
--- gen 5 start 2026-12-16T10:00:00Z ---
gen5 one
gen5 ERROR two
--- gen 5 stopped: exit status 1 ---
--- deploy of c:2222222 failed 2026-12-16T10:05:00Z ---
main.go:3: syntax error
--- gen 6 start 2026-12-16T10:10:00Z ---
gen6 one
gen6 error three
gen6 four
`

func logsRig(t *testing.T, body string, status int) (*agenttools.Registry, agenttools.Session, *string) {
	t.Helper()
	var asked string
	serve := func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		asked = r.URL.RawQuery
		if r.URL.Path != "/api/xbin/logs" {
			http.NotFound(w, r)
			return
		}
		if dep := r.URL.Query().Get("deployment"); dep != "" {
			w.Header().Set("X-XBin-Deployment", dep)
		}
		if status != 0 {
			w.WriteHeader(status)
		}
		io.WriteString(w, body)
	}
	r := agenttools.New("test")
	r.MustRegister(agenttools.Docs(func() fs.FS { return fstest.MapFS{} }))
	Register(r, Deps{Serve: serve, Now: func() time.Time { return time.Date(2026, 12, 16, 10, 12, 0, 0, time.UTC) }})
	s := agenttools.Session{ID: "s", Tile: "apps/x", API: true,
		Principal: func() (auth.Principal, bool) { return auth.Principal{Component: "apps/x", Via: "terminal"}, true }}
	return r, s, &asked
}

// tile_logs reads the route's last MiB and cuts it as asked: the last N
// lines, from a generation or a time on, filtered, newest last, saying
// what it read and when it cut.
func TestLogs(t *testing.T) {
	r, s, asked := logsRig(t, fakeLog, 0)
	for _, c := range []struct {
		args      string
		want, not []string
		cut       bool
	}{
		{`{}`, []string{"apps/x log: the last 11 lines (of 11 read); the newest generation is 6, started 2m ago.", "old line of gen 4\n", "gen6 four"}, nil, false},
		{`{"lines":2}`, []string{"the last 2 lines", "[9 older line(s) not shown", "gen6 error three\ngen6 four"}, []string{"gen6 one"}, true},
		{`{"since_generation":5}`, []string{"--- gen 5 start", "main.go:3: syntax error", "gen6 four"}, []string{"old line"}, false},
		{`{"since_generation":3}`, []string{"holds no start of generation 3; the newest is generation 6"}, nil, false},
		{`{"since":"2026-12-16T10:04:00Z"}`, []string{"--- deploy of c:2222222 failed", "gen6 four"}, []string{"gen5 one"}, false},
		{`{"since":"1m"}`, []string{"No generation started since", "these are the lines of the current one (generation 6", "gen6 one"}, []string{"syntax error"}, false},
		{`{"filter":"error"}`, []string{"3 of 3 matching lines", "gen5 ERROR two", "gen6 error three", "syntax error"}, []string{"gen6 four"}, false},
		{`{"regexp":"^gen6 (one|four)$"}`, []string{"2 of 2 matching lines", "gen6 one\ngen6 four"}, []string{"three"}, false},
		{`{"filter":"nope"}`, []string{"(no line matches)"}, nil, false},
	} {
		text, isErr, facts := callTool(t, context.Background(), r, s, "tile_logs", c.args)
		if isErr {
			t.Errorf("%s: error %q", c.args, text)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(text, w) {
				t.Errorf("%s: %q lacks %q", c.args, text, w)
			}
		}
		for _, w := range c.not {
			if strings.Contains(text, w) {
				t.Errorf("%s: %q holds %q", c.args, text, w)
			}
		}
		if facts["cut"] != c.cut {
			t.Errorf("%s: cut %v", c.args, facts["cut"])
		}
	}
	if !strings.Contains(*asked, "tail=1048576") || !strings.Contains(*asked, "component=apps%2Fx") {
		t.Fatalf("the route was asked %q", *asked)
	}
	text, _, _ := callTool(t, context.Background(), r, s, "tile_logs", `{"deployment":"dev"}`)
	if !strings.HasPrefix(text, "apps/x+dev log:") || !strings.Contains(*asked, "deployment=dev") {
		t.Fatalf("a deployment's log: %q (%s)", text, *asked)
	}
	for args, want := range map[string]string{`{"filter":"a","regexp":"b"}`: "not both", `{"regexp":"("}`: "regexp:", `{"since":"yesterday"}`: "neither an RFC 3339", `{"lines":5000}`: "lines is 1 to 1000"} {
		if text, isErr, _ := callTool(t, context.Background(), r, s, "tile_logs", args); !isErr || !strings.Contains(text, want) {
			t.Errorf("%s: %q", args, text)
		}
	}
}

// A log cut at the route's MiB drops its partial first line and says so; a
// backend that never started has no log, said plainly; a refusal is the
// route's.
func TestLogsEdges(t *testing.T) {
	big := strings.Repeat(fmt.Sprintf("%0199d\n", 7), logsTail/200+2)
	big = big[len(big)-logsTail:] // starts mid-line, as a cut tail does
	r, s, _ := logsRig(t, big, 0)
	text, _, facts := callTool(t, context.Background(), r, s, "tile_logs", `{"lines":1}`)
	if !strings.Contains(text, "the log's last MiB") || facts["readAll"] != false {
		t.Fatalf("a cut log: %q", text[:min(len(text), 300)])
	}
	r, s, _ = logsRig(t, `{"error":"no logs yet — the backend hasn't started"}`, 404)
	if text, isErr, _ := callTool(t, context.Background(), r, s, "tile_logs", `{}`); isErr || !strings.Contains(text, "apps/x has no log yet") {
		t.Fatalf("no log yet: %v %q", isErr, text)
	}
	r, s, _ = logsRig(t, `{"error":"backend logs need admin, the tile itself, or terminal-level access on it"}`, 403)
	if text, isErr, _ := callTool(t, context.Background(), r, s, "tile_logs", `{}`); !isErr || !strings.Contains(text, "backend logs need admin") {
		t.Fatalf("a refusal: %v %q", isErr, text)
	}
}
