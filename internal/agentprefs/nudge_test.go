package agentprefs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// covers D334 — whether the person's agent may send its tile agents on
// with xbind's presets: on unless they said no; false is kept, null takes
// it back, anything but a boolean is refused; a nil store, an unknown
// person and a file that can't be read are on (the default); an older
// file without the key reads as on, and a write keeps a newer xbind's keys.
func TestNudgePreference(t *testing.T) {
	s := New(t.TempDir())
	s.Person = func(string) (int64, bool) { return 1, true }
	if !s.NudgeAllowed("alice") || !(*Store)(nil).NudgeAllowed("alice") || !s.NudgeAllowed("") {
		t.Fatal("never set is on")
	}
	p, err := s.Update("alice", []byte(`{"nudge": false}`))
	if err != nil || p.Nudge == nil || *p.Nudge || s.NudgeAllowed("alice") {
		t.Fatalf("off: %+v %v", p.Nudge, err)
	}
	if s.NudgeAllowed("bob") != true {
		t.Fatal("another person's preference moved")
	}
	// another key changed: it stays off
	if _, err := s.Update("alice", []byte(`{"idleCompact": "1d"}`)); err != nil || s.NudgeAllowed("alice") {
		t.Fatalf("after another change: %v %v", s.NudgeAllowed("alice"), err)
	}
	if p, err := s.Update("alice", []byte(`{"nudge": true}`)); err != nil || p.Nudge == nil || !*p.Nudge || !s.NudgeAllowed("alice") {
		t.Fatalf("on: %+v %v", p.Nudge, err)
	}
	if p, err := s.Update("alice", []byte(`{"nudge": null}`)); err != nil || p.Nudge != nil || !s.NudgeAllowed("alice") {
		t.Fatalf("taken back: %+v %v", p.Nudge, err)
	}
	for _, bad := range []string{`{"nudge": "no"}`, `{"nudge": 0}`, `{"nudge": {}}`} {
		if _, err := s.Update("alice", []byte(bad)); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
	// a file from before the key, and one a newer xbind wrote with a key this one doesn't know
	path := s.path("carol")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"harness":"","lastKind":"agent","harnesses":{},"agentSessions":{"start":"ask"},"later":{"x":1}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !s.NudgeAllowed("carol") {
		t.Fatal("a file from before the key reads as off")
	}
	if _, err := s.Update("carol", []byte(`{"nudge": false}`)); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), `"later"`) || !strings.Contains(string(b), `"nudge": false`) {
		t.Fatalf("the write: %s", b)
	}
	// a file that can't be read is the default
	if err := os.WriteFile(path, []byte(`{not json`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !s.NudgeAllowed("carol") {
		t.Fatal("an unreadable file reads as off")
	}
}
