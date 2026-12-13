package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/sesslimits"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/users"
)

// A terminal's own token (bx agent run in a shell) opens an agent session
// over the API within what its terminal has — the terminal's network
// scope by default, not its person's wider one, and no GPU the terminal
// hasn't — and one open past the token's per-minute limit is 429 with the
// limit and Retry-After. The person's own session has no such limit.
func TestTerminalTokenOpensWithinItsTerminal(t *testing.T) {
	bx, fake := realAgentBins(t)
	t.Setenv(agent.FakeEnv, fake)
	h, s := impServer(t)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "apps", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := term.NewManager(root, nil)
	m.BxPath = bx
	rec := &recTokens{a: s.Auth}
	m.Tokens = rec
	// apps/x is an org's tile: its network sets (one of them, pypi) are what
	// a member's terminal may pick there, the org network the default
	pypi := term.NetSetScope{Name: "pypi", Rules: []string{"net:internet:pypi.org"}, Label: "net set: pypi"}
	m.TermNet = func(p auth.Principal, tile string) term.TermNet {
		return term.TermNet{OrgOK: true, OrgLabel: "org network (pypi + lan)", Rules: []string{"net:internet:pypi.org", "net:lan:10.0.0.0/8"},
			HostOK: p.IsAdmin(), InternetOK: p.IsAdmin(), Sets: []term.NetSetScope{pypi}}
	}
	closed := make(chan string, 64)
	m.OnChange = func(op, _, id, _ string) {
		if op == "close" {
			closed <- id
		}
	}
	s.Term, s.Hub = m, events.NewHub()
	if _, err := s.Auth.Users.Upsert(users.User{ID: "carol", Role: users.RoleUser, TermAPI: true, TermNet: true,
		Tiles: map[string]string{"apps/x": users.LevelTerminal}}, "pw-carol-1"); err != nil {
		t.Fatal(err)
	}
	carol := s.Auth.NewSession("carol", "")
	defer func() { // the sessions' teardown writes under root: the test ends when it has
		rows := m.List()
		for _, row := range rows {
			m.Kill(row["id"].(string))
		}
		for n, deadline := 0, time.After(8*time.Second); n < len(rows); {
			select {
			case <-closed:
				n++
			case <-deadline:
				t.Fatal("sessions did not close")
			}
		}
	}()

	// her terminal on apps/x, on the narrower pypi set (the upgrade fails
	// here: the session stays, with no client)
	ws := withCookie("GET", "/ws/term?cwd=apps/x&net=set:pypi", "", carol)
	p, ok := s.Auth.FromRequest(ws)
	if !ok {
		t.Fatal("carol's session didn't authenticate")
	}
	m.ServeWS(httptest.NewRecorder(), ws.WithContext(auth.WithPrincipal(ws.Context(), p)))
	if rows := m.List(); len(rows) != 1 || rows[0]["net"] != "set:pypi" {
		t.Fatalf("her terminal: %v", rows)
	}
	shell := rec.last()

	open := func(query, body string) (int, http.Header, string) {
		r := httptest.NewRequest("POST", "/api/xbin/term/sessions"+query, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+shell)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Header(), strings.TrimSpace(w.Body.String())
	}
	code, _, body := open("", `{"cwd":"apps/x","kind":"agent","provider":"fake","gpu":"all"}`)
	var info struct{ Net, GPU string }
	if code != 200 || json.Unmarshal([]byte(body), &info) != nil || info.Net != "set:pypi" || info.GPU != "" {
		t.Fatalf("bx agent run in her terminal: %d %s — want its pypi set, not the org network, and no GPU", code, body)
	}
	if code, _, body := open("", `{"cwd":"apps/x","kind":"agent","provider":"fake","net":"org","api":false}`); code != 200 || !strings.Contains(body, `"net":"set:pypi"`) {
		t.Fatalf("asking for the org network from her pypi terminal: %d %s", code, body)
	}
	perMinute := term.TokenOpensPerMinute(sesslimits.DefaultPerPerson) // (no session limits wired: xbin's default for her)
	for i := 2; i < perMinute; i++ {                                   // opens that count, then fail before any sandbox
		if code, _, body := open("?deployment=nope", `{"cwd":"apps/x","kind":"agent","provider":"fake"}`); code != http.StatusNotFound {
			t.Fatalf("open %d: %d %s", i+1, code, body)
		}
	}
	code, hdr, body := open("?deployment=nope", `{"cwd":"apps/x","kind":"agent","provider":"fake"}`)
	var refusal struct{ Error, Docs string }
	retry, _ := strconv.Atoi(hdr.Get("Retry-After"))
	if code != http.StatusTooManyRequests || json.Unmarshal([]byte(body), &refusal) != nil || retry < 1 || retry > 60 ||
		!strings.Contains(refusal.Error, fmt.Sprintf("%d agent sessions in the last minute", perMinute)) || refusal.Docs != "/docs/protocol/agents.md" {
		t.Fatalf("one past the minute's limit: %d Retry-After %q %s", code, hdr.Get("Retry-After"), body)
	}
	// her own session: not the terminal's limit
	w := httptest.NewRecorder()
	h.ServeHTTP(w, withCookie("POST", "/api/xbin/term/sessions?deployment=nope", `{"cwd":"apps/x","kind":"agent","provider":"fake"}`, carol))
	if w.Code != http.StatusNotFound {
		t.Fatalf("carol's own open: %d %s", w.Code, w.Body.String())
	}
}

// A refusal at a terminal token's limits is 429 with the API's error shape:
// Retry-After for the per-minute limit, none for the live cap (that waits
// on a session ending).
func TestAgentOpenErrTokenLimits(t *testing.T) {
	for _, c := range []struct {
		err   *term.TokenLimitError
		retry string
	}{
		{&term.TokenLimitError{Retry: 12500 * time.Millisecond}, "13"},
		{&term.TokenLimitError{Live: true}, ""},
	} {
		w := httptest.NewRecorder()
		agentOpenErr(w, 429, fmt.Errorf("this session keeps running: %w", c.err))
		var b map[string]string
		if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != c.retry || json.Unmarshal(w.Body.Bytes(), &b) != nil ||
			b["error"] != "this session keeps running: "+c.err.Error() || b["docs"] != "/docs/protocol/agents.md" || len(b) != 2 {
			t.Errorf("%+v: %d Retry-After %q %s", c.err, w.Code, w.Header().Get("Retry-After"), w.Body.String())
		}
	}
}
