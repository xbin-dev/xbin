package term

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/signins"
	"github.com/xbin-dev/xbin/internal/users"
)

// covers D441 — a session on several tiles that a person's workspace agent
// starts: the one its person approved, on exactly those tiles, each asked;
// never on their preference; and continued on more of them the same way.
func TestSeveralAsDelegate(t *testing.T) {
	r := newSeveralRig(t, "apps/x", "apps/a", "apps/b", "apps/r")
	m := r.m
	const holder = "xbin/wsagent"
	level := users.LevelTerminal
	ana := &users.User{ID: "ana", Role: users.RoleUser, Tiles: map[string]string{"apps/x": level, "apps/a": level, "apps/b": level, "apps/r": users.LevelRead}}
	p := auth.Principal{UserID: "ana", User: ana, Via: "delegate", Agent: holder}
	keepsOut := map[string]bool{}
	m.AgentPolicy = sessionPolicy(func(s delegation.Subject, _ string) error {
		if keepsOut[s.Tile] {
			return errors.New("its org keeps workspace agents out")
		}
		return nil
	})
	ok := func(tiles ...string) *DelegateStart {
		return &DelegateStart{Approved: true, Provider: "fake", Mode: "ask", Tiles: tiles}
	}
	open := func(d *DelegateStart, tiles ...string) (SessionInfo, int, error) {
		return m.OpenAgentWith(p, AgentOpen{Cwd: "apps/x", Provider: "fake", Tiles: tiles, Delegate: d})
	}
	refused := func(name, want string, d *DelegateStart, tiles ...string) {
		t.Helper()
		if info, code, err := open(d, tiles...); code != 403 || err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %d %v %+v", name, code, err, info.Tiles)
		}
	}
	refused("on their preference", "needs its person's approval", &DelegateStart{Provider: "fake", Prefs: &delegation.StartPrefs{Mode: "ask"}}, "apps/a")
	refused("unapproved", "approval", nil, "apps/a")
	refused("more than approved", "exactly the session its person approved", ok("apps/x", "apps/a"), "apps/a", "apps/b")
	refused("fewer than approved", "exactly the session its person approved", ok("apps/x", "apps/a", "apps/b"), "apps/a")
	refused("one, approved on two", "exactly the session its person approved", ok("apps/x", "apps/a"))
	refused("two, approved on one", "exactly the session its person approved", ok(), "apps/a")
	refused("one she only reads", "apps/r", ok("apps/x", "apps/r"), "apps/r")
	keepsOut["apps/a"] = true
	refused("one that turns agents away", "apps/a: its org", ok("apps/x", "apps/a"), "apps/a")
	if _, _, err := m.DelegateEffective(p, AgentOpen{Cwd: "apps/x", Provider: "fake", Tiles: []string{"apps/r"}}); err == nil || !strings.Contains(err.Error(), "apps/r") {
		t.Errorf("shown on a tile she only reads: %v", err)
	}
	keepsOut["apps/a"] = false

	info, code, err := open(ok("apps/x", "apps/a"), "apps/a")
	if err != nil || code != 200 || !reflect.DeepEqual(info.Tiles, []string{"apps/x", "apps/a"}) || info.Origin != OriginAgent {
		t.Fatalf("approved: %d %v %+v", code, err, info)
	}
	idle := func(id string) {
		t.Helper()
		r.until(t, func(e SessionEvent) bool {
			return e.ID == id && e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
		})
	}
	idle(info.ID)
	if err := m.MayDrive(info.ID, p); err != nil {
		t.Errorf("her agent may not drive it: %v", err)
	}
	// its restart is no act of the agent's: refused, and the session runs on
	if _, _, code, err := m.RestartAgentWith(p, info.ID, AgentRestart{Tiles: []string{"apps/b"}}); code != 403 || err == nil {
		t.Errorf("the agent restarted it: %d %v", code, err)
	}
	keepsOut["apps/b"] = true
	if _, _, _, code, err := m.ContinueAgent(context.Background(), p, info.ID, "more", ok("apps/x", "apps/a", "apps/b")); code != 403 || err == nil || !strings.Contains(err.Error(), "apps/b") {
		t.Errorf("continued on a tile that turns agents away: %d %v", code, err)
	}
	keepsOut["apps/b"] = false
	if _, live := m.Info(info.ID); !live {
		t.Fatal("a refused continue ended it")
	}
	more, resumed, _, code, err := m.ContinueAgent(context.Background(), p, info.ID, "and this", ok("apps/x", "apps/a", "apps/b"))
	if err != nil || code != 200 || !reflect.DeepEqual(more.Tiles, []string{"apps/x", "apps/a", "apps/b"}) || more.Origin != OriginAgent {
		t.Fatalf("continued: %d %v %+v (resumed %v)", code, err, more, resumed)
	}
	idle(more.ID)

	// one on one tile, and one of another's, are given none
	one, _, err := open(ok())
	if err != nil {
		t.Fatal(err)
	}
	idle(one.ID)
	person := auth.Principal{UserID: "ana", User: ana, Via: "session"}
	own, _, err := m.OpenAgentWith(person, AgentOpen{Cwd: "apps/x", Provider: "fake", Tiles: []string{"apps/a"}})
	if err != nil {
		t.Fatal(err)
	}
	idle(own.ID)
	for name, id := range map[string]string{"on one tile": one.ID, "her own": own.ID} {
		if _, _, _, code, err := m.ContinueAgent(context.Background(), p, id, "x", ok("apps/x", "apps/a", "apps/b")); code != 403 || err == nil {
			t.Errorf("a session %s was given tiles: %d %v", name, code, err)
		}
	}

	// past ones: read as hers, resumed on the tiles they had or more, never fewer
	r.turn(t, more.ID, "hello")
	r.end(t, more.ID)
	meta, err := m.HistoryMeta(HistoryOf(p), more.ID)
	if err != nil || len(meta.Tiles) != 3 {
		t.Fatalf("her agent reads its past session: %+v %v", meta, err)
	}
	set := func(tiles ...string) tileSet { return tileSet{first: tiles[0], others: tiles[1:]} }
	single := HistoryMeta{Cwd: "apps/x"}
	for name, c := range map[string]struct {
		meta HistoryMeta
		set  tileSet
		want bool
	}{
		"the same":            {meta, set("apps/x", "apps/a", "apps/b"), true},
		"more":                {meta, set("apps/x", "apps/a", "apps/b", "apps/r"), true},
		"fewer":               {meta, set("apps/x", "apps/a"), false},
		"one, on one":         {single, set("apps/x"), true},
		"one, on several now": {single, set("apps/x", "apps/a"), false},
	} {
		if got := m.resumesOn(c.meta, c.set); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	r.unregister("apps/b")
	if !m.resumesOn(meta, set("apps/x", "apps/a")) {
		t.Error("a tile that is gone keeps it from being resumed on the others")
	}
}

// A system component beside other tiles is none of a workspace agent's: not
// shown on an approval, and not opened on one.
func TestNoSystemComponentBesideOthers(t *testing.T) {
	r := newSeveralRig(t, "apps/x", "apps/sealed")
	level := users.LevelTerminal
	ana := &users.User{ID: "ana", Role: users.RoleUser, Tiles: map[string]string{"apps/x": level, "apps/sealed": level}}
	p := auth.Principal{UserID: "ana", User: ana, Via: "delegate", Agent: "xbin/wsagent"}
	defer auth.TestSealDelegate("apps/sealed")()
	r.m.AgentPolicy = sessionPolicy(func(delegation.Subject, string) error { return nil })
	if _, _, err := r.m.DelegateEffective(p, AgentOpen{Cwd: "apps/x", Provider: "fake", Tiles: []string{"apps/sealed"}}); err == nil || !strings.Contains(err.Error(), "system component") {
		t.Errorf("shown: %v", err)
	}
	d := &DelegateStart{Approved: true, Provider: "fake", Mode: "ask", Tiles: []string{"apps/x", "apps/sealed"}}
	if err := r.m.delegateSet(p, d, tileSet{first: "apps/x", others: []string{"apps/sealed"}}, "fake"); err == nil || !strings.Contains(err.Error(), "system component") {
		t.Errorf("opened: %v", err)
	}
}

// A saved sign-in asks one question about the tiles somebody else can change
// — and goes nowhere near a tile nobody can say whose it is.
func TestTrustOnSeveral(t *testing.T) {
	r, _, _ := signinRig(t, "")
	r.m.SigninSource = func(user, tile string) (signins.Source, bool) {
		src := signins.Source{Tile: tile, ID: "i-" + tile, Owner: "user:" + user, OwnerKind: "you"}
		if tile != "apps/x" {
			src.Editors = []string{"bob"}
		}
		return src, tile != "apps/lost"
	}
	r.m.TileAt = func(rel string) (string, bool) { return rel, true }
	p := auth.Principal{UserID: "alice", User: &users.User{ID: "alice", Role: users.RoleUser}, Via: "session"}
	asks := func(tiles ...string) (out []string) {
		q := r.m.trustOn(p, tiles, false)
		if q == nil {
			return nil
		}
		for _, n := range q.Tiles {
			out = append(out, n.Tile)
		}
		if q.Tile != out[0] || q.Basis != q.Tiles[0].Basis {
			t.Errorf("its own question is the first tile's: %+v", q)
		}
		return out
	}
	if got := asks("apps/x"); got != nil {
		t.Errorf("hers alone: %v", got)
	}
	if got := asks("apps/x", "apps/a", "apps/b"); !reflect.DeepEqual(got, []string{"apps/a", "apps/b"}) {
		t.Errorf("two others can change: %v", got)
	}
	if got := asks("apps/x", "apps/a", "apps/lost"); got != nil {
		t.Errorf("one nobody can say whose it is: %v", got)
	}
}
