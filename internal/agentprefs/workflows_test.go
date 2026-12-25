package agentprefs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// covers D411 — "Let xbin Agent run workflows": on unless the person said
// "off"; "on" is kept, null takes it back, any other word is refused; a nil
// store, an unknown person and no person are on. A word a newer xbind wrote
// reads as on and stays while something else is changed.
func TestWorkflowsPreference(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	if !s.WorkflowsAllowed("alice") || !(*Store)(nil).WorkflowsAllowed("alice") || !s.WorkflowsAllowed("") {
		t.Fatal("never set is on")
	}
	p, err := s.Update("alice", []byte(`{"workflows": "off"}`))
	if err != nil || p.Workflows != WorkflowsOff || s.WorkflowsAllowed("alice") || !s.WorkflowsAllowed("bob") {
		t.Fatalf("off: %+v %v", p.Workflows, err)
	}
	if _, err := s.Update("alice", []byte(`{"nudge": false}`)); err != nil || s.WorkflowsAllowed("alice") {
		t.Fatalf("after another change: %v", err)
	}
	if p, err := s.Update("alice", []byte(`{"workflows": "on"}`)); err != nil || p.Workflows != WorkflowsOn || !s.WorkflowsAllowed("alice") {
		t.Fatalf("on: %+v %v", p.Workflows, err)
	}
	if p, err := s.Update("alice", []byte(`{"workflows": null}`)); err != nil || p.Workflows != "" || !s.WorkflowsAllowed("alice") {
		t.Fatalf("taken back: %+v %v", p.Workflows, err)
	}
	for _, bad := range []string{`{"workflows": "maybe"}`, `{"workflows": false}`, `{"workflows": {}}`, `{"workflows": ""}`} {
		if _, err := s.Update("alice", []byte(bad)); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
	// a newer xbind's word
	var file string
	_ = filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() && strings.Contains(p, "alice") {
			file = p
		}
		return nil
	})
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(strings.Replace(string(b), "{", `{"workflows": "small",`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	s = New(dir)
	if !s.WorkflowsAllowed("alice") {
		t.Fatal("a word this xbind doesn't know is on")
	}
	if p, err := s.Update("alice", []byte(`{"idleCompact": "1d"}`)); err != nil || p.Workflows != "small" {
		t.Fatalf("the newer word after another change: %q %v", p.Workflows, err)
	}
}

// covers D418 — the two figures for a workflow's tokens: none set by
// default, each set and taken back alone, refused outside their bounds.
func TestWorkflowTokensPreference(t *testing.T) {
	s := New(t.TempDir())
	if (*Store)(nil).WorkflowTokensOf("alice") != (WorkflowTokens{}) || s.WorkflowTokensOf("alice") != (WorkflowTokens{}) {
		t.Fatal("something is set by default")
	}
	for _, c := range []struct {
		patch string
		want  WorkflowTokens
	}{
		{`{"workflowTokens": {"warn": 5000000}}`, WorkflowTokens{Warn: 5_000_000}},
		{`{"workflowTokens": {"max": 1000000000}}`, WorkflowTokens{5_000_000, 1_000_000_000}},
		{`{"nudge": false}`, WorkflowTokens{5_000_000, 1_000_000_000}},
		{`{"workflowTokens": {"warn": null}}`, WorkflowTokens{Max: 1_000_000_000}},
		{`{"workflowTokens": {"max": null}}`, WorkflowTokens{}},
	} {
		if _, err := s.Update("alice", []byte(c.patch)); err != nil || s.WorkflowTokensOf("alice") != c.want || s.WorkflowTokensOf("bob") != (WorkflowTokens{}) {
			t.Fatalf("%s: %+v %v", c.patch, s.WorkflowTokensOf("alice"), err)
		}
	}
	if p := s.Get("alice"); p.WorkflowTokens != nil {
		t.Errorf("both taken back: %+v", p.WorkflowTokens)
	}
	for _, bad := range []string{`{"warn": 999}`, `{"max": -1}`, `{"max": 1000000001}`, `{"warn": 2.5e6, "max": "2"}`, `{"soft": 5000}`, `7`} {
		if _, err := s.Update("alice", []byte(`{"workflowTokens": `+bad+`}`)); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
}
