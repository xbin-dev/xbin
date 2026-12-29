package server

// covers D441 — startnet.go: the network a start's approval says is the one
// its session has, on one tile and on several, named or not; and one that an
// older xbind filed without saying it can still be decided.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/users"
)

// nettedWorld is newSetWorld with an owner's network for each tile: apps/x bob's
// own (the internet), apps/a an org's with network sets, apps/b another
// org's with none.
func nettedWorld(t *testing.T) *setWorld {
	t.Helper()
	w := newSetWorld(t)
	set := term.NetSetScope{Name: "infra", Rules: []string{"net:10.1.0.0/16"}, Label: "net set: infra"}
	w.s.Term.TermNet = func(p auth.Principal, tile string) term.TermNet {
		switch tile {
		case "apps/a":
			return term.TermNet{OrgOK: true, OrgLabel: "org network (infra)", Rules: set.Rules, Sets: []term.NetSetScope{set}}
		case "apps/b":
			return term.TermNet{}
		}
		return term.TermNet{InternetOK: p.CanTermNet()}
	}
	if _, err := w.s.Auth.Users.Upsert(users.User{ID: "bob", Role: users.RoleUser, TermAPI: true, TermNet: true, Tiles: bobsLevels()}, ""); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestTheNetworkAnApprovalSaysIsTheSessions(t *testing.T) {
	w := nettedWorld(t)
	minuteApart(w.dWorld)
	for _, c := range []struct {
		tiles     []string
		asked     string
		net, says string
	}{
		{[]string{"apps/x"}, "", "internet", "internet"},
		{[]string{"apps/x"}, "none", "none", "offline"},
		{[]string{"apps/x"}, "host", "none", "offline"}, // (not his)
		{[]string{"apps/a"}, "", "org", "org network (infra)"},
		{[]string{"apps/a"}, "internet", "org", "org network (infra)"},
		{[]string{"apps/a"}, "set:infra", "set:infra", "net set: infra"},
		{[]string{"apps/b"}, "", "none", "offline"},
		{[]string{"apps/x", "apps/b"}, "", "none", "offline"}, // one of them keeps it from both
		{[]string{"apps/x", "apps/mail"}, "", "internet", "internet"},
		{[]string{"apps/x", "apps/mail"}, "internet", "internet", "internet"},
	} {
		what := fmt.Sprintf("a start on %v that names %q", c.tiles, c.asked)
		kv := []any{}
		if c.asked != "" {
			kv = append(kv, "net", c.asked)
		}
		body := w.body("Goal: x.", c.tiles, kv...)
		req := w.ask(w.agent, "POST", severalStart, body)
		said := sessOf(req)
		if said["net"] != c.net || said["netLabel"] != c.says || said["api"] != true {
			t.Errorf("%s says %v %q, API %v; want %s %q", what, said["net"], said["netLabel"], said["api"], c.net, c.says)
		}
		for _, h := range said["choices"].(map[string]any)["harnesses"].([]any) { // …and what each coding agent he may pick instead would have
			if h := h.(map[string]any); c.asked == "" && (h["net"] != c.net || h["netLabel"] != c.says) {
				t.Errorf("%s: %v would have %v %q", what, h["id"], h["net"], h["netLabel"])
			}
		}
		if code, why := w.allow(req.ID, nil); code != 200 {
			t.Fatalf("%s: %d %s", what, code, why)
		}
		rec := w.do(w.full, "POST", severalStart, body, w.agent, header(HeaderTicket, req.ID))
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", what, rec.Code, rec.Body.String())
		}
		s := decode[opened](t, rec)
		if si, _ := w.s.Term.Info(s.ID); si.Net != said["net"] || si.Label != said["netLabel"] || si.API != said["api"] {
			t.Errorf("%s said %v %q, API %v; it opened with %s %q, API %v", what, said["net"], said["netLabel"], said["api"], si.Net, si.Label, si.API)
		}
		w.s.Term.Kill(s.ID)
	}

	// what the agent reads before it asks
	rec := w.do(w.full, "GET", "/api/xbin/delegate/start-defaults?tile=apps/x&tiles=apps/b", "", w.agent)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), `"net":"internet"`) || !strings.Contains(rec.Body.String(), `"net":"none","netLabel":"offline"`) {
		t.Errorf("start-defaults on both: %d %s", rec.Code, rec.Body.String())
	}
	// drawn again without the tile that keeps the internet out
	req := w.ask(w.agent, "POST", severalStart, w.body("Goal: x.", []string{"apps/x", "apps/b", "apps/mail"}))
	drawn := decode[delegation.Request](t, w.do(w.full, "GET", "/api/xbin/delegate/requests/"+req.ID+"?tiles=apps/x&tiles=apps/mail", "", w.person))
	if sessOf(req)["net"] != "none" || sessOf(drawn)["net"] != "internet" || sessOf(drawn)["netLabel"] != "internet" {
		t.Errorf("on all of them %v, without the one %v", sessOf(req)["net"], sessOf(drawn)["net"])
	}
}

// A plan's start line says it too, also of a tile that the plan makes first,
// and is held to it: another network by the time it is applied starts
// nothing.
func TestAPlansStartSaysItsNetwork(t *testing.T) {
	w := nettedWorld(t)
	w.s.ChangeSets = planStub{}
	propose := func(tiles ...string) (string, map[string]any) {
		t.Helper()
		args, _ := json.Marshal(map[string]any{"tile": tiles[0], "tiles": tiles, "brief": "Goal: x.", "harness": "fake"})
		rec := w.do(w.full, "POST", "/api/xbin/delegate/plans", fmt.Sprintf(`{"title":"t","items":[{"kind":"agent.start","args":%s}]}`, args), w.agent)
		cs := decode[delegation.ChangeSet](t, rec)
		if rec.Code != 200 || len(cs.Items) != 1 {
			t.Fatalf("the plan: %d %s", rec.Code, rec.Body.String())
		}
		var start map[string]any
		_ = json.Unmarshal(cs.Items[0].Start, &start)
		return cs.ID, start
	}
	id, start := propose("apps/x", "apps/mail")
	if start["net"] != "internet" || start["netLabel"] != "internet" {
		t.Fatalf("its line says %v %v", start["net"], start["netLabel"])
	}
	opens := 0
	w.s.PlanStarter = func(context.Context, auth.Principal, []byte) (string, int, string) { opens++; return "s", 200, "" }
	was := w.s.Term.TermNet
	w.s.Term.TermNet = func(p auth.Principal, tile string) term.TermNet { // meanwhile one of them gives none
		if tile == "apps/mail" {
			return term.TermNet{}
		}
		return was(p, tile)
	}
	done := decode[delegation.ChangeSet](t, w.do(w.full, "POST", "/api/xbin/delegate/changesets/"+id+"/approve", `{"items":[1],"knows":["tiles"]}`, w.person))
	if done.Items[0].Result != delegation.ItemStale || opens != 0 {
		t.Errorf("a line whose network changed since it was shown: %+v, %d opened", done.Items[0], opens)
	}
	w.s.Term.TermNet = was

	// a tile it makes: by the owner it will have
	w.s.Term.TermNetOwned = func(_ auth.Principal, _, owner string) term.TermNet {
		return term.TermNet{InternetOK: owner == "user:bob"}
	}
	p := auth.Principal{UserID: "bob", Agent: dHolder, Via: "delegate"}
	p.User, _ = w.s.Auth.Users.Get("bob")
	for owner, want := range map[string]term.StartNet{"user:bob": {Net: "internet", Label: "internet", API: true}, "org:fin": {Net: "none", Label: "offline", API: true}} {
		if got := w.s.startNet(p, "apps/x", []string{"apps/new"}, "", true, delegation.PlannedTile{N: 1, Path: "apps/new", Owner: owner}); got != want {
			t.Errorf("a tile that %s will own: %+v", owner, got)
		}
	}
}

// A start that an xbind before this one filed names no network where it gets
// the default, and its sheet called it that: it is decided as before.
func TestAStartFiledBeforeTheNetworkWasSaid(t *testing.T) {
	w := nettedWorld(t)
	req := w.ask(w.agent, "POST", severalStart, w.body("Goal: x.", []string{"apps/x"}))
	old := map[string]any{}
	for k, v := range sessOf(req) {
		if k != "netLabel" {
			old[k] = v
		}
	}
	old["net"] = ""
	seen, none := func(net string) *seenBasis { return &seenBasis{Net: &net} }, map[string]any{"net": "internet", "netLabel": "internet"}
	if why := seenRefusal(seenNet(seen(""), old), sessOf(req)); why != "" {
		t.Errorf("an older one: %s", why)
	}
	if why := seenRefusal(seenNet(seen(""), none), sessOf(req)); why == "" {
		t.Error("a sheet that showed none of one that says it is decided")
	}
	if why := seenRefusal(seenNet(seen("none"), old), sessOf(req)); why == "" {
		t.Error("a sheet that showed another is decided")
	}
}
