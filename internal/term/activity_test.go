package term

import (
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/sesslimits"
	"testing"
	"time"
)

// What a person's agent is told of a session's activity (D321): its last
// I/O from the hub, whether its name is its coding agent's own title, and
// the person's count against the per-person limit.
func TestActivityFacts(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	t0 := time.Unix(1000, 0)
	a := stub(m, "a", "alice", "apps/mine", t0)
	stub(m, "b", "alice", "apps/docs", t0)
	stub(m, "c", "bob", "apps/mine", t0)
	if m.OpenCount("alice") != 2 || m.OpenCount("bob") != 1 || m.OpenCount("nobody") != 0 {
		t.Fatalf("OpenCount: alice %d, bob %d", m.OpenCount("alice"), m.OpenCount("bob"))
	}
	if n := m.PerUserLimit(auth.Principal{UserID: "alice"}); n != sesslimits.DefaultPerPerson {
		t.Fatalf("PerUserLimit = %d", n)
	}
	a.hub.Output([]byte("x"))
	if at, ok := m.LastIO("a"); !ok || time.Since(at) > time.Minute {
		t.Fatalf("LastIO(a) = %v %v", at, ok)
	}
	if _, ok := m.LastIO("zz"); ok {
		t.Fatal("LastIO of no session")
	}
	// a shell's name is a person's; an agent's own title is a program's until someone renames the session
	if m.NamedByProgram("a") {
		t.Fatal("a shell named by a program")
	}
	a.agent = &agentState{}
	a.name = "fix the flaky test"
	a.agent.titled.Store(true)
	if !m.NamedByProgram("a") {
		t.Fatal("the coding agent's title isn't said to be a program's")
	}
	m.Rename("a", "mine")
	if m.NamedByProgram("a") {
		t.Fatal("a renamed session is still said to be named by a program")
	}
}
