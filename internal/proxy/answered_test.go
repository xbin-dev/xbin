package proxy

import (
	"bytes"
	"context"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
)

// covers logAnswered — a call xbind answers for its backend with a 5xx of
// its own is in xbind's log with why (journeyAgent once met "GET /tools →
// 502" and nothing anywhere said what failed); a request rerouted to a
// newer generation and answered isn't, nor is one whose caller left.
func TestProxyLogsTheFivexxItAnswers(t *testing.T) {
	var buf bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(was) })
	next := answering(t, "g2")
	for _, tc := range []struct {
		name   string
		gen    fakeGen
		cancel bool
		logged string // a substring of the log line ("" none)
	}{
		{name: "a crash: logged, with why", gen: fakeGen{cutting(t), false}, logged: "status=502 method=GET path=/api/apps/x/v err=\"backend error (retired: false): "}, // (EOF or a reset: the cut's timing)
		{name: "a swap's cut-off resent and answered: nothing", gen: fakeGen{cutting(t), true}},
		{name: "the caller left: nothing", gen: fakeGen{cutting(t), false}, cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			buf.Reset()
			px := &Proxy{}
			tr := &rerouting{px: px, gen: tc.gen, again: func() (generation, error) { return fakeGen{next, false}, nil }}
			req := httptest.NewRequest("GET", "/api/apps/x/v", nil)
			if tc.cancel {
				ctx, cancel := context.WithCancel(req.Context())
				cancel()
				req = req.WithContext(ctx)
			}
			px.forward(httptest.NewRecorder(), req, tr, "v", "", nil)
			got := buf.String()
			if tc.logged == "" && strings.Contains(got, "a call answered by xbind") || tc.logged != "" && !strings.Contains(got, tc.logged) {
				t.Fatalf("log: %q, want %q", got, tc.logged)
			}
		})
	}
}
