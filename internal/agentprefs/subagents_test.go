package agentprefs

import (
	"strings"
	"testing"
)

// A person's sub-agent switches (D345): off by default, checked as written,
// and — a standing acceptance — never another person's: an account made
// again under the same id reads the defaults.
func TestSubagentsPrefs(t *testing.T) {
	s := New(t.TempDir())
	stamp := int64(100)
	s.Person = func(string) (int64, bool) { return stamp, true }
	if a, hidden := s.SubagentsOf("alice"); a.On || a.Harness != "" || len(a.Use) != 0 || len(hidden) != 0 {
		t.Fatalf("the default: %+v %v", a, hidden)
	}
	if _, err := s.Update("alice", []byte(`{"subagents":{"on":true,"harness":"codex","use":{"claude":"signin","codex":"connector"}},"harnesses":{"gemini":{"hidden":true}}}`)); err != nil {
		t.Fatal(err)
	}
	a, hidden := s.SubagentsOf("alice")
	if !a.On || a.Harness != "codex" || a.Use["claude"] != SubUseSignin || len(a.Use) != 1 || !hidden["gemini"] {
		t.Fatalf("set: %+v %v", a, hidden)
	}
	for body, want := range map[string]string{
		`{"subagents":{"use":{"xbin":"signin"}}}`:   "runs on the workspace's models only",
		`{"subagents":{"use":{"claude":"mine"}}}`:   `"signin" or "connector"`,
		`{"subagents":{"harness":"nope"}}`:          "no harness",
		`{"subagents":{"use":{"Bad Id":"signin"}}}`: "isn't a harness id",
	} {
		if _, err := s.Update("alice", []byte(body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", body, err, want)
		}
	}
	stamp = 200 // her id given to a new person
	if a, _ := s.SubagentsOf("alice"); a.On || len(a.Use) != 0 {
		t.Fatalf("a new person under her id: %+v", a)
	}
}
