// The backend of the UI tests' agent in small (native/ios/UITests/
// XbinUxStepsTests.swift, D425): GET /run streams a turn as an agent's
// engine would — steps that begin and end, a sub-agent with steps of its
// own, then the answer in pieces.
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

type step struct {
	ID    string `json:"id"`
	In    string `json:"in,omitempty"` // the step it belongs to: a sub-agent's
	Icon  string `json:"icon,omitempty"`
	Title string `json:"title,omitempty"`
	Took  string `json:"took,omitempty"`
	State string `json:"state,omitempty"`
	Out   string `json:"out,omitempty"`
}

var paths = []string{
	"internal/server/static.go", "web/xb/render-steps.js", "builtin-templates/agent/model/history-window.js",
	"native/ios/Packages/XbinRenderer/Sources/XbinRenderer/Chat/Transcript.swift", "docs/native-patterns.md",
}

const answer = "The session keeps a clock of its own, so on a slow machine the cookie is older than the login that made it.\n\n" +
	"I gave it the test's clock and ran it a thousand times: no failure.\n\n- the change is in `session.go`\n- the test needs no wait now\n\n" +
	"Nothing else reads that clock."

func count(r *http.Request, name string, def, most int) int {
	n, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil || n < 0 {
		return def
	}
	return min(n, most)
}

// run: steps=<how many> ms=<how long each takes> fail=<which one fails> sub=<which one is a sub-agent> words=0 (no answer)
func run(w http.ResponseWriter, r *http.Request) {
	steps, ms := count(r, "steps", 12, 500), count(r, "ms", 200, 60000)
	fail, sub := count(r, "fail", 0, 500), count(r, "sub", 0, 500)
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "no stream", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	send := func(event string, v any) {
		b, _ := json.Marshal(v)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
		fl.Flush()
	}
	wait := func(d time.Duration) bool {
		select {
		case <-r.Context().Done():
			return false
		case <-time.After(d):
			return true
		}
	}
	each := time.Duration(ms) * time.Millisecond
	send("start", map[string]any{"at": time.Now().UnixMilli()})
	for i := 1; i <= steps; i++ {
		s := step{ID: fmt.Sprintf("s%d", i), Icon: "file", Title: "Read " + paths[i%len(paths)], State: "running"}
		if i%4 == 0 {
			s.Icon, s.Title = "terminal", fmt.Sprintf("go test -run TestLogin -count %d", i*10)
		}
		if i == sub {
			s.Icon, s.Title = "agent", "Look for other readers of the clock"
		}
		send("step", s)
		if i == sub {
			for j := 1; j <= 3; j++ {
				k := step{ID: fmt.Sprintf("%s-%d", s.ID, j), In: s.ID, Icon: "search", Title: "Searched " + paths[j%len(paths)], State: "running"}
				send("step", k)
				if !wait(each) {
					return
				}
				k.State, k.Took = "ok", fmt.Sprintf("%d hits", j)
				send("step", k)
			}
		} else if !wait(each) {
			return
		}
		s.State, s.Took, s.Out = "ok", fmt.Sprintf("%d lines", 40+i), fmt.Sprintf("step %d of %d\nnothing to say", i, steps)
		if i == fail {
			s.State, s.Took, s.Out = "error", "exit 1", "--- FAIL: TestLogin (0.02s)"
		}
		send("step", s)
	}
	if r.URL.Query().Get("words") != "0" {
		for _, piece := range strings.SplitAfter(answer, " ") {
			send("words", map[string]any{"text": piece})
			if !wait(25 * time.Millisecond) {
				return
			}
		}
	}
	send("done", map[string]any{"at": time.Now().UnixMilli()})
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /run", run)
	xbin.Serve(mux)
}
