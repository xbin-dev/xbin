package tileprocs

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/sbx"
)

// A session on several tiles, on each of them: its person's own row and an
// admin's say its tiles, and carry neither its use nor its processes, which
// are none of the tiles' alone; anyone else counts it.
func TestListSeveralTiles(t *testing.T) {
	fx := newFixture(t)
	six := []string{"apps/orders", "apps/x", "apps/y"}
	fx.fake.add(fp{pid: 1700, ppid: 900, nspid: []int{1700, 1}, name: "agent-host", start: 9900, cmd: "agent-host", fds: 6})
	fx.leaves["term-m"] = []int{1700}
	fx.src.Entries = append(fx.src.Entries, sbx.Entry{ID: "m", Kind: sbx.Agent, Tile: "apps/orders", Tiles: six, User: "bob",
		Mode: sbx.Namespace, PID: 1700, Leaf: "term-m", Restricted: true, Started: t0.Add(-30 * time.Second)})
	session := fx.src.Session
	fx.src.Session = func(id string) (Session, bool) {
		if id == "m" {
			return Session{Name: "One order number", Status: "running", Personal: true}, true
		}
		return session(id)
	}
	eight := 8.0
	usage := fx.src.Usage
	fx.src.Usage = func(e sbx.Entry) Usage {
		if e.ID == "m" {
			return Usage{CPU: &eight}
		}
		return usage(e)
	}
	bob := Caller{Reader: "bob", Home: "bob"}
	for who, c := range map[string]Caller{"its person": bob, "an admin": ada} {
		s := sandboxOf(t, fx.l.List("apps/x", c, fx.src), "m")
		if strings.Join(s.Tiles, " ") != strings.Join(six, " ") || s.Mine != (who == "its person") || s.Owner != "bob" || s.Status != "running" {
			t.Errorf("%s: %+v", who, s)
		}
		if wants := map[bool]string{true: "One order number"}[s.Mine]; s.Name != wants {
			t.Errorf("%s: its name is %q, want %q", who, s.Name, wants)
		}
		b, _ := json.Marshal(s)
		if !strings.Contains(string(b), `"usage":{"cpu":null,"mem":null,"pids":null},"limit":{},"procs":[]`) {
			t.Errorf("%s: its use and its processes are on a tile: %s", who, b)
		}
	}
	carol := fx.l.List("apps/x", Caller{Reader: "carol", Home: "carol"}, fx.src)
	if strings.Contains(ids(carol), " m") || carol.Others.Sandboxes == 0 {
		t.Errorf("another person: %s, %d counted", ids(carol), carol.Others.Sandboxes)
	}
	without := fx.src
	without.Entries = fx.src.Entries[:len(fx.src.Entries)-1]
	if n := fx.l.List("apps/x", Caller{Reader: "carol", Home: "carol"}, without).Others.Sandboxes; carol.Others.Sandboxes != n+1 {
		t.Errorf("another person counts it once: %d with it, %d without", carol.Others.Sandboxes, n)
	}
	// a session on one tile says nothing of tiles
	if b, _ := json.Marshal(sandboxOf(t, fx.l.List("apps/x", ada, fx.src), "a-dave")); strings.Contains(string(b), `"tiles"`) {
		t.Errorf("a session on one tile: %s", b)
	}
}

// A session of theirs the caller may not open — an admin viewing as its
// person, or the person after they lost one of its tiles — is anybody
// else's: counted, with neither its name nor a command line; the others of
// theirs stay as they are.
func TestListBarredSession(t *testing.T) {
	fx := newFixture(t)
	carol := Caller{Reader: "carol", Home: "carol"}
	before := fx.l.List("apps/x", carol, fx.src)
	var mine []string
	for _, s := range before.Sandboxes {
		if s.Mine {
			mine = append(mine, s.ID)
		}
	}
	if len(mine) == 0 || sandboxOf(t, before, mine[0]).Procs[0].Cmd == nil {
		t.Fatalf("the fixture has no session of carol's with a command line: %s", mustJSON(t, before))
	}
	carol.Barred = func(id string) bool { return id == mine[0] }
	after := fx.l.List("apps/x", carol, fx.src)
	if strings.Contains(ids(after), mine[0]) || after.Others.Sandboxes != before.Others.Sandboxes+1 {
		t.Errorf("barred: %s, %d counted (before %s, %d)", ids(after), after.Others.Sandboxes, ids(before), before.Others.Sandboxes)
	}
	if len(after.Sandboxes) != len(before.Sandboxes)-1 {
		t.Errorf("another row went too: %s, before %s", ids(after), ids(before))
	}
	admin := ada
	admin.Home, admin.Barred = "carol", carol.Barred
	if s := sandboxOf(t, fx.l.List("apps/x", admin, fx.src), mine[0]); s.Mine || s.Procs[0].Cmd != nil {
		t.Errorf("an admin's row of it: %s", mustJSON(t, s))
	}
}
