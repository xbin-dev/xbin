package agentprefs

import "testing"

// covers D362 — "Let my agent see and arrange my screens": on unless the
// person said no; false is kept, null takes it back, anything but a
// boolean is refused; a nil store, an unknown person and no person are on.
func TestScreensPreference(t *testing.T) {
	s := New(t.TempDir())
	if !s.ScreensAllowed("alice") || !(*Store)(nil).ScreensAllowed("alice") || !s.ScreensAllowed("") {
		t.Fatal("never set is on")
	}
	p, err := s.Update("alice", []byte(`{"screens": false}`))
	if err != nil || p.Screens == nil || *p.Screens || s.ScreensAllowed("alice") || !s.ScreensAllowed("bob") {
		t.Fatalf("off: %+v %v", p.Screens, err)
	}
	if _, err := s.Update("alice", []byte(`{"nudge": false}`)); err != nil || s.ScreensAllowed("alice") {
		t.Fatalf("after another change: %v", err)
	}
	if p, err := s.Update("alice", []byte(`{"screens": null}`)); err != nil || p.Screens != nil || !s.ScreensAllowed("alice") {
		t.Fatalf("taken back: %+v %v", p.Screens, err)
	}
	for _, bad := range []string{`{"screens": "no"}`, `{"screens": 0}`, `{"screens": []}`} {
		if _, err := s.Update("alice", []byte(bad)); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
}
