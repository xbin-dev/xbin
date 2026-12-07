package server

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/wssettings"
)

// covers D295 — imports.allowHosts on the wire: an admin's PUT replaces the
// list ([] clears it) and the answer reads it back in its one form; an
// entry that isn't a host is 400 with the sentence; only admins read the
// list (it names hosts of this server's own network); the audit line says
// what it was and what it is.
func TestWorkspaceSettingsAllowHosts(t *testing.T) {
	logs := captureSlog(t)
	h, s := termServer(t) // alice an admin, bob a user without tiles
	s.Settings = wssettings.New(filepath.Join(t.TempDir(), "workspace-settings.json"))
	alice := s.Auth.NewSession("alice", "")
	bob := s.Auth.NewSession("bob", "")
	do := func(sid, method, body string) (int, string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, withCookie(method, "/api/xbin/workspace-settings", body, sid))
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	hostsOf := func(body string) any {
		var v struct {
			Imports map[string]any `json:"imports"`
		}
		_ = json.Unmarshal([]byte(body), &v)
		return v.Imports["allowHosts"]
	}

	if c, b := do(alice, "PUT", `{"imports":{"allowHosts":["Git.Corp.Example","10.1.2.3/8"]}}`); c != 200 ||
		!strings.Contains(b, `"allowHosts":["git.corp.example","10.0.0.0/8"]`) {
		t.Fatalf("an admin's PUT: %d %s", c, b)
	}
	if l := logs.String(); !strings.Contains(l, "allowHosts:[]}→{") || !strings.Contains(l, "allowHosts:[git.corp.example 10.0.0.0/8]}") {
		t.Errorf("the audit line: %s", l)
	}
	if c, b := do(alice, "GET", ""); c != 200 || fmt.Sprint(hostsOf(b)) != "[git.corp.example 10.0.0.0/8]" {
		t.Errorf("an admin's GET: %d %s", c, b)
	}
	if c, b := do(bob, "GET", ""); c != 200 || hostsOf(b) != nil || strings.Contains(b, "corp") {
		t.Errorf("a person's GET shows the list: %d %s", c, b)
	}
	if c, _ := do(bob, "PUT", `{"imports":{"allowHosts":["x.example"]}}`); c != 403 {
		t.Errorf("a person's PUT: %d", c)
	}
	for body, says := range map[string]string{
		`{"imports":{"allowHosts":["git.corp.example:8443"]}}`:    "names a port",
		`{"imports":{"allowHosts":["https://git.corp.example"]}}`: "name the host alone (git.corp.example)",
		`{"imports":{"allowHosts":"git.corp.example"}}`:           "need {",
		`{"imports":{"allowHosts":null}}`:                         "needs at least one of",
	} {
		if c, b := do(alice, "PUT", body); c != 400 || !strings.Contains(b, says) {
			t.Errorf("PUT %s: %d %s", body, c, b)
		}
	}
	// the most a list holds fits in a request
	many := make([]string, wssettings.MaxAllowHosts)
	for i := range many {
		many[i] = fmt.Sprintf("%q", fmt.Sprintf("%s.h%d.example", strings.Repeat("a", 60), i))
	}
	if c, b := do(alice, "PUT", `{"imports":{"allowHosts":[`+strings.Join(many, ",")+`]}}`); c != 200 || strings.Count(b, ".example") != wssettings.MaxAllowHosts {
		t.Errorf("64 long names: %d %.200s", c, b)
	}
	if c, b := do(alice, "PUT", `{"imports":{"allowHosts":[]}}`); c != 200 || hostsOf(b) != nil {
		t.Errorf("[] clears it: %d %s", c, b)
	}
}
