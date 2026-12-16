package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// covers D346 — bx agent jobs: each subcommand's request, add's fields
// (--tile defaulting to the terminal's tile), and a refusal said as xbind
// said it.
func TestAgentJobsCommands(t *testing.T) {
	var asked []string
	var bodies []map[string]any
	job := `{"id":"ab12cd34ab12cd34","tile":"apps/x","name":"N","cadence":"@daily","every":"every day at 00:00","state":"proposed","limitMinutes":30,"runs":[]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.RequestURI())
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		bodies = append(bodies, m)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/on"):
			w.WriteHeader(403)
			_, _ = w.Write([]byte(`{"error":"this is a person's own act: sign in and do it yourself"}`))
		case r.Method == "GET" && r.URL.Path == "/api/xbin/agent/jobs":
			_, _ = w.Write([]byte(`{"on":true,"jobs":[` + job + `]}`))
		case r.Method == "DELETE":
			_, _ = w.Write([]byte(`{"removed":"ab12cd34ab12cd34"}`))
		default:
			_, _ = w.Write([]byte(job))
		}
	}))
	defer srv.Close()
	t.Setenv("XBIN_URL", srv.URL)
	t.Setenv("XBIN_TOKEN", "t")
	t.Setenv("XBIN_COMPONENT", "apps/x")
	t.Setenv("TZ", "Europe/Warsaw")
	for _, args := range [][]string{
		{"list"}, {"list", "--tile", "apps/x"},
		{"add", "--name", "N", "--cadence", "@daily", "--limit", "45", "--deployment", "dev", "check", "the", "deps"},
		{"show", "ab12cd34ab12cd34"}, {"run", "ab12cd34ab12cd34"}, {"off", "ab12cd34ab12cd34"}, {"remove", "ab12cd34ab12cd34"},
	} {
		if err := cmdAgentJobs(args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	if err := cmdAgentJobs([]string{"on", "ab12cd34ab12cd34"}); err == nil || !strings.Contains(err.Error(), "person's own act") {
		t.Fatalf("on with a terminal's token: %v", err)
	}
	want := []string{"GET /api/xbin/agent/jobs", "GET /api/xbin/agent/jobs?tile=apps/x", "POST /api/xbin/agent/jobs", "GET /api/xbin/agent/jobs/ab12cd34ab12cd34",
		"POST /api/xbin/agent/jobs/ab12cd34ab12cd34/run", "POST /api/xbin/agent/jobs/ab12cd34ab12cd34/off", "DELETE /api/xbin/agent/jobs/ab12cd34ab12cd34", "POST /api/xbin/agent/jobs/ab12cd34ab12cd34/on"}
	if strings.Join(asked, "\n") != strings.Join(want, "\n") {
		t.Fatalf("asked:\n%s", strings.Join(asked, "\n"))
	}
	add := bodies[2]
	if add["tile"] != "apps/x" || add["name"] != "N" || add["prompt"] != "check the deps" || add["limitMinutes"] != float64(45) || add["deployment"] != "dev" || add["state"] != nil {
		t.Fatalf("add sent %v", add)
	}
	if on := bodies[7]; on["timezone"] != "Europe/Warsaw" {
		t.Fatalf("on sent %v", on)
	}
	for _, bad := range [][]string{{}, {"nope"}, {"show"}, {"add", "--name", "N"}, {"list", "--bogus"}} {
		if err := cmdAgentJobs(bad); err == nil {
			t.Errorf("%v: accepted", bad)
		}
	}
}

// covers D347 — a job's notify: add --notify sends it, notify <id> <mode>
// PATCHes it, show says it in words.
func TestAgentJobsNotify(t *testing.T) {
	var asked []string
	var bodies []map[string]any
	job := `{"id":"ab12cd34ab12cd34","tile":"apps/x","name":"N","cadence":"@daily","every":"every day at 00:00","state":"on","notify":"always","limitMinutes":30,"runs":[]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.RequestURI())
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		bodies = append(bodies, m)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(job))
	}))
	defer srv.Close()
	t.Setenv("XBIN_URL", srv.URL)
	t.Setenv("XBIN_TOKEN", "t")
	t.Setenv("XBIN_COMPONENT", "apps/x")
	for _, args := range [][]string{{"add", "--name", "N", "--cadence", "@daily", "--notify", "always", "go"}, {"notify", "ab12cd34ab12cd34", "failures"}} {
		if err := cmdAgentJobs(args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	if strings.Join(asked, "\n") != "POST /api/xbin/agent/jobs\nPATCH /api/xbin/agent/jobs/ab12cd34ab12cd34" || bodies[0]["notify"] != "always" || bodies[1]["notify"] != "failures" {
		t.Fatalf("asked %v, sent %v", asked, bodies)
	}
	if notifyWords("failures") != "failures, and when its agent tells you" || notifyWords("always") != "always: every run's end" {
		t.Fatal("notifyWords")
	}
	for _, bad := range [][]string{{"notify", "ab12cd34ab12cd34"}, {"notify", "--x", "always"}} {
		if err := cmdAgentJobs(bad); err == nil {
			t.Errorf("%v: accepted", bad)
		}
	}
}
