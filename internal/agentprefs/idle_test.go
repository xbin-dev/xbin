package agentprefs

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// IdleVectors are what the engine's parseIdleAfter answers
// (builtin-templates/agent/_backend/idle_compact.go): the same table is in
// its ws_idle_test.go (TestWsIdleParseVectors) — change one, change both.
var idleVectors = []struct {
	in string
	d  time.Duration
	ok bool
}{
	{"1h", time.Hour, true}, {"6h", 6 * time.Hour, true}, {"1d", 24 * time.Hour, true}, {"7d", 7 * 24 * time.Hour, true},
	{"off", 0, true}, {"0", 0, true}, {"never", 0, true}, {" 90M ", 90 * time.Minute, true}, {"1h30m", 90 * time.Minute, true},
	{"1.5d", 36 * time.Hour, true}, {"1m", time.Minute, true}, {"366d", 366 * 24 * time.Hour, true},
	{"30s", 0, false}, {"367d", 0, false}, {"1w", 0, false}, {"soon", 0, false}, {"-1h", 0, false}, {"d", 0, false}, {"", 0, false},
}

// covers D327 — the engine's rule, as xbind checks it: what it accepts and
// what it reads it as.
func TestIdleAfterIsTheEngines(t *testing.T) {
	for _, v := range idleVectors {
		d, ok := IdleAfter(v.in)
		if ok != v.ok || (ok && d != v.d) {
			t.Errorf("IdleAfter(%q) = %v %v, want %v %v", v.in, d, ok, v.d, v.ok)
		}
	}
	for _, c := range IdleChoices {
		if _, ok := IdleAfter(c); !ok {
			t.Errorf("a choice the engine wouldn't take: %q", c)
		}
	}
}

// covers D327 — the preference in the store: absent by default (six hours,
// said by whoever reads it), set to a choice or another duration, "never"
// kept as "off", refused with the choices named, null back to unset.
func TestIdleCompactPreference(t *testing.T) {
	s, _ := testStore(t)
	if p := s.Get("ana"); p.IdleCompact != "" || s.IdleCompact("ana") != "" {
		t.Fatalf("the default: %q", p.IdleCompact)
	}
	b, _ := json.Marshal(s.Get("ana"))
	if strings.Contains(string(b), "idleCompact") {
		t.Fatalf("an unset preference is absent: %s", b)
	}
	for in, want := range map[string]string{"1d": "1d", " 7D ": "7d", "never": "off", "0": "off", "90m": "90m", "off": "off", "6h": "6h"} {
		p, err := s.Update("ana", []byte(`{"idleCompact":"`+in+`"}`))
		if err != nil || p.IdleCompact != want || s.IdleCompact("ana") != want {
			t.Errorf("%q: %q %v, want %q", in, p.IdleCompact, err, want)
		}
	}
	if _, err := s.Update("ana", []byte(`{"idleCompact":"6h"}`)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`"1w"`, `"30s"`, `"soon"`, `"400d"`} {
		_, err := s.Update("ana", []byte(`{"idleCompact":`+bad+`}`))
		if err == nil || !strings.Contains(err.Error(), `"1h", "6h" (the default), "1d", "7d" or "off"`) {
			t.Errorf("%s: %v — refused, the choices named", bad, err)
		}
	}
	if _, err := s.Update("ana", []byte(`{"idleCompact":7}`)); err == nil {
		t.Error("a number")
	}
	if s.IdleCompact("ana") != "6h" {
		t.Fatalf("a refused write changed it: %q", s.IdleCompact("ana"))
	}
	// the rest of the preferences are untouched by it, and it by them
	if _, err := s.Update("ana", []byte(`{"agentSessions":{"start":"allow"}}`)); err != nil || s.IdleCompact("ana") != "6h" {
		t.Fatalf("another key's write: %q %v", s.IdleCompact("ana"), err)
	}
	if err := s.RememberTile("ana", "apps/x", TileStart{Harness: "claude"}, 1); err != nil || s.IdleCompact("ana") != "6h" {
		t.Fatalf("Remember for a tile: %q %v", s.IdleCompact("ana"), err)
	}
	if p, err := s.Update("ana", []byte(`{"idleCompact":null}`)); err != nil || p.IdleCompact != "" {
		t.Fatalf("null: back to unset: %q %v", p.IdleCompact, err)
	}
	if s.IdleCompact("ben") != "" || (*Store)(nil).IdleCompact("ana") != "" {
		t.Error("another person's, or no store")
	}
}

// covers D327 — a file from before the field reads as unset and takes it;
// a value a hand edit left that the rules don't take reads as unset; keys
// a newer xbind wrote survive this one's writes.
func TestIdleCompactOlderAndNewerFiles(t *testing.T) {
	s, _ := testStore(t)
	if err := os.MkdirAll(filepath.Dir(s.path("ana")), 0o700); err != nil {
		t.Fatal(err)
	}
	older := `{"harness":"claude","lastKind":"agent","harnesses":{},"agentSessions":{"start":"allow"},"person":100}`
	if err := os.WriteFile(s.path("ana"), []byte(older), 0o600); err != nil {
		t.Fatal(err)
	}
	if p := s.Get("ana"); p.IdleCompact != "" || p.Harness != "claude" || p.AgentSessions.Start != StartAllow {
		t.Fatalf("a file from before: %+v", p)
	}
	if p, err := s.Update("ana", []byte(`{"idleCompact":"1d"}`)); err != nil || p.IdleCompact != "1d" || p.AgentSessions.Start != StartAllow {
		t.Fatalf("set over it: %+v %v", p, err)
	}
	if err := os.WriteFile(s.path("ana"), []byte(`{"harness":"claude","idleCompact":"soon","person":100}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := s.IdleCompact("ana"); got != "" {
		t.Fatalf("a value the rules don't take: %q", got)
	}
	// a newer xbind's keys, top-level: kept by an Update and by RememberTile
	newer := `{"harness":"claude","idleCompact":"7d","person":100,"futureThing":{"a":[1,2]},"later":"x"}`
	if err := os.WriteFile(s.path("ana"), []byte(newer), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update("ana", []byte(`{"lastKind":"shell"}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.RememberTile("ana", "apps/x", TileStart{Harness: "codex"}, 1); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(s.path("ana"))
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		t.Fatal(err)
	}
	var future bytes.Buffer
	_ = json.Compact(&future, all["futureThing"])
	if string(all["later"]) != `"x"` || future.String() != `{"a":[1,2]}` ||
		string(all["idleCompact"]) != `"7d"` || string(all["lastKind"]) != `"shell"` {
		t.Fatalf("a newer xbind's keys after this one's writes: %s", b)
	}
	if p := s.Get("ana"); p.IdleCompact != "7d" || p.AgentSessions.Tiles["apps/x"].Harness != "codex" {
		t.Fatalf("read back: %+v", p)
	}
	// a file with nothing extra is written as before (the struct's order)
	s2, _ := testStore(t)
	if _, err := s2.Update("ana", []byte(`{"idleCompact":"1h"}`)); err != nil {
		t.Fatal(err)
	}
	b2, _ := os.ReadFile(s2.path("ana"))
	if !strings.HasPrefix(string(b2), "{\n  \"harness\"") || !strings.Contains(string(b2), `"idleCompact": "1h"`) {
		t.Fatalf("a plain file: %s", b2)
	}
}
