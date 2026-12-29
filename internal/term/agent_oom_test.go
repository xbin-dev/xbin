package term

import (
	"strings"
	"sync"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/users"
)

// oomCgroup is a Cgroup that says the kernel killed kills processes in
// every leaf it was given.
type oomCgroup struct {
	mu     sync.Mutex
	leaves []string
	gone   []string
	kills  int64
	above  bool // …for memory that ran out above the leaf
}

func (c *oomCgroup) OOMs(string) int64 {
	if c.above {
		return 0
	}
	return c.kills
}

func (c *oomCgroup) Add(name string, pid int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.leaves = append(c.leaves, name)
}
func (c *oomCgroup) AddMem(name string, pid int, memMax int64) { c.Add(name, pid) }
func (c *oomCgroup) Remove(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gone = append(c.gone, name)
}
func (c *oomCgroup) OOMKills(name string) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, g := range c.gone {
		if g == name {
			return 0 // asked after the leaf was dropped: the count went with it
		}
	}
	return c.kills
}

// covers D306 — an agent session whose leaf saw an OOM kill says so in its
// own log as it ends, read before the leaf is dropped; one whose leaf saw
// none says nothing, and so does a session without a leaf.
func TestAgentSessionSaysAnOOMKill(t *testing.T) {
	carol := auth.Principal{UserID: "carol", Via: "session",
		User: &users.User{ID: "carol", Role: "user", Tiles: map[string]string{"apps/x": users.LevelTerminal}}}
	above := false
	run := func(t *testing.T, p auth.Principal, kills int64) (notices []string, cg *oomCgroup) {
		r := newAgentRig(t)
		cg = &oomCgroup{kills: kills, above: above}
		r.m.Cgroup = cg
		info, code, err := r.m.OpenAgent(p, "apps/x", "", "fake", "", "", "", nil)
		if err != nil || code != 200 {
			t.Fatalf("open: %d %v", code, err)
		}
		r.until(t, func(e SessionEvent) bool {
			return e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
		})
		var gone chan struct{}
		for _, s := range r.m.sorted() {
			if s.ID == info.ID {
				gone = s.agent.gone
			}
		}
		if gone == nil {
			t.Fatal("no session")
		}
		r.m.Kill(info.ID)
		<-gone
		for {
			select {
			case e := <-r.events:
				if e.Type == EvNotice {
					if text, _ := edata(e.Event)["text"].(string); strings.Contains(text, "memory") {
						notices = append(notices, text)
					}
				}
			default:
				return notices, cg
			}
		}
	}
	t.Run("a kill is said", func(t *testing.T) {
		notices, cg := run(t, carol, 1)
		if len(cg.leaves) != 1 || !strings.HasPrefix(cg.leaves[0], "term-") {
			t.Fatalf("a restricted session's leaf: %v", cg.leaves)
		}
		if len(notices) != 1 || notices[0] != oomNotice {
			t.Fatalf("the session's log: %q, want the out-of-memory notice once", notices)
		}
		if len(cg.gone) != 1 || cg.gone[0] != cg.leaves[0] {
			t.Fatalf("the leaf was dropped: %v", cg.gone)
		}
	})
	t.Run("the machine's", func(t *testing.T) {
		above = true
		defer func() { above = false }()
		if notices, _ := run(t, carol, 1); len(notices) != 1 || notices[0] != machineOOMNotice {
			t.Fatalf("the session's log: %q, want %q", notices, machineOOMNotice)
		}
	})
	t.Run("no kill, no word", func(t *testing.T) {
		if notices, _ := run(t, carol, 0); len(notices) != 0 {
			t.Fatalf("said %q of a session nothing was killed in", notices)
		}
	})
	t.Run("no leaf, no word", func(t *testing.T) {
		notices, cg := run(t, auth.Principal{Owner: true}, 1)
		if len(cg.leaves) != 0 {
			t.Fatalf("an admin's session got a leaf: %v", cg.leaves)
		}
		if len(notices) != 0 {
			t.Fatalf("said %q of a session without a leaf", notices)
		}
	})
}
