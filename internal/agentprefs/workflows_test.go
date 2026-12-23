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
