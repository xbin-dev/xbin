package delegation

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// A standing approval allows what it covers that waits (sweep.go).

func fileCall(t *testing.T, s *Store, agent, tile, method, path string, body []byte) Request {
	t.Helper()
	r, err := s.NewRequest(Request{User: "bob", Agent: agent, Kind: KindCall, Method: method, Target: path, Tile: tile, ContentType: "application/json"}, body)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func fileTool(t *testing.T, s *Store, tile, tool, pin string, each bool) Request {
	t.Helper()
	pv := map[string]any{"tool": tool, "pin": map[string]any{"hash": pin}}
	if each {
		pv["each"] = true
	}
	r, err := s.NewRequest(Request{User: "bob", Agent: "xbin/agent", Kind: KindMCP, Method: "POST", Target: "/api/xbin/delegate/mcp/call", Tile: tile, Preview: pv}, []byte(`{"tool":"`+tool+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func stateOf(s *Store, id string) string {
	r, _ := s.Request("bob", id)
	return r.State + "/" + r.Under
}

func ids(rs []Request) string {
	var out []string
	for _, r := range rs {
		out = append(out, r.ID)
	}
	return strings.Join(out, " ")
}

// "This call, always": the same method on the same path of the same tile
// — the requests of the same agent that wait — are allowed, oldest first,
// each a once-ticket under the approval; another path, another tile,
// another agent's, a body nobody can read and kinds no approval covers wait.
func TestSweepCallScope(t *testing.T) {
	s, now := testStore(t)
	a1 := fileCall(t, s, "xbin/agent", "apps/mail", "POST", "/api/apps/mail/send?to=1", []byte(`{"a":1}`))
	other := fileCall(t, s, "xbin/agent", "apps/mail", "POST", "/api/apps/mail/drafts", nil)
	*now = now.Add(time.Second)
	decided := fileCall(t, s, "xbin/agent", "apps/mail", "POST", "/api/apps/mail/send?to=2", []byte(`{"a":2}`))
	*now = now.Add(time.Second)
	a3 := fileCall(t, s, "xbin/agent", "apps/mail", "POST", "/api/apps/mail/send", nil)
	otherTile := fileCall(t, s, "xbin/agent", "apps/notes", "POST", "/api/apps/mail/send", nil)
	otherAgent := fileCall(t, s, "xbin/other", "apps/mail", "POST", "/api/apps/mail/send", nil)
	binary := fileCall(t, s, "xbin/agent", "apps/mail", "POST", "/api/apps/mail/send", []byte{0xff, 0x00})
	start, _ := s.NewRequest(Request{User: "bob", Agent: "xbin/agent", Kind: KindSession, Method: "POST", Target: "/api/xbin/term/sessions", Tile: "apps/mail"}, []byte(`{}`))
	web, _ := s.NewRequest(Request{User: "bob", Agent: "xbin/agent", Kind: KindWeb, Method: "POST", Target: "/api/xbin/delegate/web/fetch", Tile: "apps/mail"}, []byte(`{}`))

	r, ap, swept, err := s.DecideAll("bob", decided.ID, Decision{Grant: GrantAlways, Scope: ScopeCall, Via: "session"})
	if err != nil || ap == nil || r.State != Approved || r.Under != "" {
		t.Fatalf("the decision: %+v %+v %v", r, ap, err)
	}
	if ids(swept) != a1.ID+" "+a3.ID {
		t.Fatalf("swept %q, want %q (oldest first)", ids(swept), a1.ID+" "+a3.ID)
	}
	for _, sw := range swept {
		if sw.State != Approved || sw.Grant != GrantOnce || sw.Under != "approval:"+ap.ID || sw.DecidedVia != "session" || !sw.Expires.Equal(now.Add(TicketTTL)) {
			t.Fatalf("a swept request is a once-ticket under the approval: %+v", sw)
		}
	}
	for _, id := range []string{other.ID, otherTile.ID, otherAgent.ID, binary.ID, start.ID, web.ID} {
		if got := stateOf(s, id); got != Pending+"/" {
			t.Fatalf("%s: %s, want still pending", id, got)
		}
	}
	// a swept ticket redeems as any once-ticket, for exactly its call
	if _, err := s.Redeem("bob", a3.ID, "POST", "/api/apps/mail/send", "apps/mail", "application/json", nil); err != nil {
		t.Fatalf("redeem: %v", err)
	}
	// the person answering a swept one meanwhile finds it decided (first answer wins)
	if _, _, err := s.Decide("bob", a1.ID, GrantOnce, "", "session"); err != ErrNotPending {
		t.Fatalf("a second answer: %v", err)
	}
}

// "Every change to this tile": every call of the agent's on that tile, and
// only that tile; "this tool": the same tool with the definition it was
// asked with, never from a conversation that asks each outside call.
func TestSweepTileAndToolScopes(t *testing.T) {
	s, _ := testStore(t)
	d := fileCall(t, s, "xbin/agent", "apps/mail", "POST", "/api/apps/mail/send", nil)
	x := fileCall(t, s, "xbin/agent", "apps/mail", "DELETE", "/api/apps/mail/drafts/1", nil)
	y := fileCall(t, s, "xbin/agent", "apps/mail", "PUT", "/api/apps/mail/settings", nil)
	z := fileCall(t, s, "xbin/agent", "apps/notes", "PUT", "/api/apps/notes/x", nil)
	toolOnTile := fileTool(t, s, "apps/mail", "send", "h1", false)
	_, _, swept, err := s.DecideAll("bob", d.ID, Decision{Grant: GrantHour, Scope: ScopeTile, Via: "session"})
	if err != nil || ids(swept) != x.ID+" "+y.ID {
		t.Fatalf("tile scope swept %q %v", ids(swept), err)
	}
	if stateOf(s, z.ID) != Pending+"/" || stateOf(s, toolOnTile.ID) != Pending+"/" {
		t.Fatal("another tile's call, or a tool under a tile's approval, was swept")
	}

	t1 := fileTool(t, s, "apps/crm", "lookup", "h1", false)
	t2 := fileTool(t, s, "apps/crm", "lookup", "h1", false)
	changed := fileTool(t, s, "apps/crm", "lookup", "h2", false)
	each := fileTool(t, s, "apps/crm", "lookup", "h1", true)
	another := fileTool(t, s, "apps/crm", "delete", "h1", false)
	_, ap, swept, err := s.DecideAll("bob", t1.ID, Decision{Grant: GrantAlways, Scope: ScopeTool, Via: "session"})
	if err != nil || ap == nil || ids(swept) != t2.ID {
		t.Fatalf("tool scope swept %q %v", ids(swept), err)
	}
	for _, id := range []string{changed.ID, each.ID, another.ID} {
		if stateOf(s, id) != Pending+"/" {
			t.Fatalf("%s was swept", id)
		}
	}
	// "once" records nothing and sweeps nothing; a denial neither
	o1 := fileCall(t, s, "xbin/agent", "apps/a", "POST", "/api/apps/a/x", nil)
	o2 := fileCall(t, s, "xbin/agent", "apps/a", "POST", "/api/apps/a/x", nil)
	if _, ap, swept, _ := s.DecideAll("bob", o1.ID, Decision{Grant: GrantOnce, Via: "session"}); ap != nil || len(swept) != 0 || stateOf(s, o2.ID) != Pending+"/" {
		t.Fatalf("once swept %d", len(swept))
	}
	if _, _, swept, _ := s.DecideAll("bob", o2.ID, Decision{Grant: "", Via: "session"}); len(swept) != 0 {
		t.Fatal("a denial swept")
	}
}

// A request filed after the approval it would be covered by is allowed at
// filing (none falls between the grant and the sweep); a restarted store
// sweeps what waited across the restart.
func TestSweepFilingAndRestart(t *testing.T) {
	dir := t.TempDir()
	s := OpenStore(dir)
	r1 := fileCall(t, s, "xbin/agent", "apps/mail", "POST", "/api/apps/mail/send", nil)
	r2 := fileCall(t, s, "xbin/agent", "apps/mail", "POST", "/api/apps/mail/send", nil)
	s2 := OpenStore(dir) // xbind again: the requests wait on disk
	_, ap, swept, err := s2.DecideAll("bob", r1.ID, Decision{Grant: GrantAlways, Scope: ScopeCall, Via: "session"})
	if err != nil || ids(swept) != r2.ID {
		t.Fatalf("after a restart: %q %v", ids(swept), err)
	}
	later := fileCall(t, s2, "xbin/agent", "apps/mail", "POST", "/api/apps/mail/send", nil)
	if later.State != Approved || later.Under != "approval:"+ap.ID || later.DecidedVia != "" {
		t.Fatalf("filed under the approval: %+v", later)
	}
	if bin := fileCall(t, s2, "xbin/agent", "apps/mail", "POST", "/api/apps/mail/send", []byte{0xff}); bin.State != Pending {
		t.Fatal("a body nobody can read was allowed at filing")
	}
}

// The races: the person's "always", another client answering covered
// requests in the same moment, the agent filing more — every request is
// decided once, and none the approval covers is left waiting. Run with
// -race -count=20.
func TestSweepRaces(t *testing.T) {
	for round := 0; round < 30; round++ {
		s, _ := testStore(t)
		var reqs []Request
		for i := 0; i < 6; i++ {
			path := "/api/apps/mail/send"
			if i%2 == 1 {
				path = "/api/apps/mail/other"
			}
			reqs = append(reqs, fileCall(t, s, "xbin/agent", "apps/mail", "POST", path, nil))
		}
		var mu sync.Mutex
		decided := map[string]int{}
		mark := func(id string) { mu.Lock(); decided[id]++; mu.Unlock() }
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(3)
		go func() {
			defer wg.Done()
			<-start
			r, _, swept, err := s.DecideAll("bob", reqs[2].ID, Decision{Grant: GrantAlways, Scope: ScopeCall, Via: "session"})
			if err != nil {
				t.Errorf("the always: %v", err)
				return
			}
			mark(r.ID)
			for _, sw := range swept {
				mark(sw.ID)
			}
		}()
		go func() { // another client: covered ones and one that isn't
			defer wg.Done()
			<-start
			for _, i := range []int{4, 1, 0} {
				if r, _, err := s.Decide("bob", reqs[i].ID, GrantOnce, "", "app"); err == nil {
					mark(r.ID)
				}
			}
		}()
		var filed []Request
		go func() { // the agent files more
			defer wg.Done()
			<-start
			for i := 0; i < 4; i++ {
				runtime.Gosched()
				r := fileCall(t, s, "xbin/agent", "apps/mail", "POST", "/api/apps/mail/send", []byte(fmt.Sprint(i)))
				mu.Lock()
				filed = append(filed, r)
				mu.Unlock()
				if r.State == Approved {
					mark(r.ID)
				}
			}
		}()
		close(start)
		wg.Wait()
		for id, n := range decided {
			if n != 1 {
				t.Fatalf("round %d: %s decided %d times", round, id, n)
			}
		}
		all, _ := s.Requests("bob", false)
		for _, r := range all {
			if r.State == Pending && r.Path() == "/api/apps/mail/send" {
				t.Fatalf("round %d: %s waits though the approval covers it", round, r.ID)
			}
			if r.State == Approved && decided[r.ID] != 1 {
				t.Fatalf("round %d: %s approved without being counted", round, r.ID)
			}
		}
	}
}
