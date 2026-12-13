package main

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// covers D320 — bx limits sessions: each command sends what the API takes
// (a scope's per-person and total, a person's own, default as null, --org),
// lists the scopes the caller governs with each person's count, limit and
// source — or, governing none, their own — and every mistake is a usage
// error before any request; an xbind without session limits exits 6.
func TestBxLimitsSessions(t *testing.T) {
	view := `{"workspace":{"scope":"workspace","perPerson":{"value":32,"source":"default","open":3},
		"total":{"value":64,"source":"default","open":5},
		"people":[{"user":"alice","open":3,"limit":{"value":50,"source":"own","by":"user:root2"}},{"user":"","open":2,"limit":{"value":32,"source":"default"}}],"canSet":true},
		"orgs":[{"scope":"org","org":"sales","name":"Sales","perPerson":{"value":8,"source":"org","set":true,"by":"user:carol","open":2},
		"people":[{"user":"bob","open":2,"limit":{"value":8,"source":"org"},"workspace":{"value":32,"source":"default"}}],"canSet":true}],
		"mine":{"user":"root2","open":0,"limit":{"value":32,"source":"default"},"total":{"value":64,"open":5},"orgs":[]}}`
	mine := `{"user":"bob","open":2,"limit":{"value":32,"source":"default"},"total":{"value":64,"open":5},
		"orgs":[{"org":"sales","name":"Sales","open":2,"limit":{"value":2,"source":"org"}}],
		"tile":{"tile":"apps/email","org":"sales","cap":"org","refusal":"you have 2 terminals and agent sessions open on Sales's tiles, Sales's limit for each person"}}`
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, strings.TrimSpace(r.Method+" "+r.URL.RequestURI()+" "+string(b)))
		if r.URL.Path == "/api/xbin/limits/sessions/mine" {
			_, _ = io.WriteString(w, mine)
			return
		}
		_, _ = io.WriteString(w, view)
	}))
	defer srv.Close()
	t.Setenv("XBIN_URL", srv.URL)
	t.Setenv("XBIN_TOKEN", "t")
	var out bytes.Buffer
	oOut := dcOut
	dcOut = &out
	defer func() { dcOut = oOut }()

	for _, args := range [][]string{
		{"sessions"},
		{"sessions", "--org", "sales"},
		{"sessions", "mine", "--tile", "apps/email"},
		{"sessions", "per-person", "40"},
		{"sessions", "total", "default"},
		{"sessions", "per-person", "none", "--org=sales"},
		{"sessions", "person", "alice", "50"},
		{"sessions", "person", "bob", "default", "--org", "sales"},
	} {
		if err := cmdLimits(args); err != nil {
			t.Fatalf("bx limits %v: %v", args, err)
		}
	}
	want := []string{
		"GET /api/xbin/limits/sessions",
		"GET /api/xbin/limits/sessions",
		"GET /api/xbin/limits/sessions/mine?tile=apps%2Femail",
		`PUT /api/xbin/limits/sessions {"perPerson":40}`,
		`PUT /api/xbin/limits/sessions {"total":null}`,
		`PUT /api/xbin/limits/sessions {"org":"sales","perPerson":null}`,
		`PUT /api/xbin/limits/sessions/people/alice {"limit":50}`,
		`PUT /api/xbin/limits/sessions/people/bob {"limit":null,"org":"sales"}`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("requests:\n got %q\nwant %q", got, want)
	}
	o := out.String()
	for _, w := range []string{
		"per person  32 (xbin's default)  most open now: 3",
		"together    64 (xbin's default)  open now: 5",
		"alice             3     50     own (by user:root2)",
		"(the root token)  2     32     the default (xbin's)",
		"org sales (Sales)",
		"bob     2     8      the org's for each person",
		"on Sales's tiles  2 open",
		"a new session on apps/email would be refused: you have 2 terminals and agent sessions open on Sales's tiles",
		"the workspace: per-person limit is 40 open sessions",
		"org sales: bob's own limit is back to the default",
	} {
		if !strings.Contains(o, w) {
			t.Errorf("output lacks %q:\n%s", w, o)
		}
	}
	if strings.Count(o, "org sales (Sales)") != 2 || strings.Count(o, "workspace\n") != 1 {
		t.Errorf("--org lists the org alone:\n%s", o)
	}

	got = nil
	for _, args := range [][]string{
		{"sessions", "per-person"}, {"sessions", "per-person", "0"}, {"sessions", "per-person", "1025"}, {"sessions", "total", "9", "--org", "sales"},
		{"sessions", "person", "alice"}, {"sessions", "person", "alice", "x"}, {"sessions", "frob"}, {"sessions", "ls", "extra"}, {"sessions", "mine", "--org", "x"},
	} {
		var e *dcError
		if err := cmdLimits(args); !errors.As(err, &e) || e.code != exitUsage {
			t.Errorf("bx limits %v: %v, want a usage error", args, err)
		}
	}
	if len(got) != 0 {
		t.Errorf("usage errors sent requests: %q", got)
	}

	old := httptest.NewServer(http.NotFoundHandler())
	defer old.Close()
	t.Setenv("XBIN_URL", old.URL)
	for _, args := range [][]string{{"sessions"}, {"sessions", "mine"}, {"sessions", "total", "80"}} {
		var e *dcError
		if err := cmdLimits(args); !errors.As(err, &e) || e.code != 6 || e.msg != noSessLimitsMsg {
			t.Errorf("bx limits %v on an old xbind: %v", args, err)
		}
	}
}
