package main

import (
	"fmt"
	"net/http/httptest"
	"sync"
	"testing"
)

// PATCH /config takes what it names into what is stored now: a change made
// in another window since this one read the config stays, `models` and
// `features` merge by key, and a refused one leaves everything as it was.
func TestPatchConfigMerges(t *testing.T) {
	_, mux := accessFixture(t)
	stored := func() Config { return parseConfig(agent.db.getSetting("config")) }
	patch := func(want int, body any) string {
		t.Helper()
		w := callAs(t, mux, asMgr, "PATCH", "/config", body)
		if w.Code != want {
			t.Fatalf("PATCH /config %v: %d %s, want %d", body, w.Code, w.Body, want)
		}
		return w.Body.String()
	}
	type m = map[string]any
	if w := callAs(t, mux, asMgr, "PUT", "/config", m{"system": "be brief", "models": m{"general": "big", "code": "coder"},
		"features": m{"recall": false}, "mcp": []any{m{"name": "x", "url": "https://x.test"}}, "maxHarness": 2}); w.Code != 200 {
		t.Fatalf("PUT /config: %d %s", w.Code, w.Body)
	}
	patch(200, m{"models": m{"code": "small"}})
	patch(200, m{"features": m{"vision": false}})
	patch(200, m{"maxDepth": 5})
	c := stored()
	if c.System != "be brief" || c.Models != (ModelTiers{General: "big", Code: "small"}) || c.feature("recall") || c.feature("vision") ||
		!c.feature("docs") || c.MaxDepth != 5 || len(c.MCP) != 1 || c.maxHarness() != 2 {
		t.Fatalf("after three changes: %s", jsonOf(c))
	}
	// emptied: its default again, and the answer says it as GET does
	if got := patch(200, m{"maxDepth": 0, "maxIters": 0, "models": m{"code": ""}}); stored().maxDepth() != defaultMaxDepth || stored().Models.Code != "" ||
		got != callAs(t, mux, asMgr, "GET", "/config", nil).Body.String() {
		t.Fatalf("emptied: %s", got)
	}
	before := agent.db.getSetting("config")
	patch(400, m{"idleCompactAfter": "soon", "system": "changed"})
	patch(400, m{"maxDepth": "many"})
	patch(400, []string{"no object"})
	if agent.db.getSetting("config") != before {
		t.Fatalf("a refused change was stored: %s", agent.db.getSetting("config"))
	}
	// a conversation's own is never a default
	patch(200, m{"engine": "harness", "harness": m{"provider": "claude", "ref": "apps/cs|x"}, "sandbox": m{"ref": "apps/cs|a"}})
	if c := stored(); c.Engine != "" || c.Harness != nil || c.Sandbox != nil {
		t.Fatalf("a conversation's own became a default: %s", jsonOf(c))
	}
	if w := callAs(t, mux, asBob, "PATCH", "/config", m{"system": "mine"}); w.Code != 403 {
		t.Fatalf("someone who isn't a manager changed the config: %d", w.Code)
	}
}

// A list is replaced as a whole: a server put in another's place has nothing
// of it, its credential least of all (the decoder writes a list's items over
// the ones that are there).
func TestPatchConfigReplacesLists(t *testing.T) {
	_, mux := accessFixture(t)
	type m = map[string]any
	for _, key := range []string{"mcp", "MCP"} {
		if w := callAs(t, mux, asMgr, "PUT", "/config", m{"system": "be brief", "deny": []string{"bash", "edit"},
			"mcp": []any{m{"name": "a", "url": "https://a.test", "headers": m{"Authorization": "secret"}}}}); w.Code != 200 {
			t.Fatalf("PUT /config: %d %s", w.Code, w.Body)
		}
		if w := callAs(t, mux, asMgr, "PATCH", "/config", m{key: []any{m{"name": "b", "url": "https://b.test"}}}); w.Code != 200 {
			t.Fatalf("PATCH /config: %d %s", w.Code, w.Body)
		}
		c := parseConfig(agent.db.getSetting("config"))
		if len(c.MCP) != 1 || c.MCP[0].Name != "b" || len(c.MCP[0].Headers) != 0 {
			t.Fatalf("%s: the new server has something of the old one: %s", key, jsonOf(c.MCP))
		}
		if len(c.Deny) != 2 || c.System != "be brief" {
			t.Fatalf("%s: a list that wasn't named changed: %s", key, jsonOf(c))
		}
	}
}

// Changes made at once, each of its own field: none undoes another.
func TestPatchConfigAtOnce(t *testing.T) {
	_, mux := accessFixture(t)
	var wg sync.WaitGroup
	for _, k := range featureKeys {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if w := callAs(t, mux, asMgr, "PATCH", "/config", map[string]any{"features": map[string]bool{k: false}}); w.Code != 200 {
				t.Errorf("%s: %d %s", k, w.Code, w.Body)
			}
		}()
	}
	wg.Wait()
	for c, i := parseConfig(agent.db.getSetting("config")), 0; i < len(featureKeys); i++ {
		if c.feature(featureKeys[i]) {
			t.Errorf("%s was turned off, and another change turned it on again", featureKeys[i])
		}
	}
}

// In a person's partition the settings are the global instance's: a
// manager's change goes there as it is, and is merged there.
func TestPatchConfigForwarded(t *testing.T) {
	setMode(t, modeUser, "alice")
	kv := newMemKV()
	confInP.Store(newConfReader(kv, nil))
	_, h := partAgent(t)
	putConf(kv, "", `{}`)
	g := stubGlobalCalls(t, func(_, _ string, body []byte) (int, string) { return 200, string(body) })
	for i, c := range []struct {
		level string
		want  int
	}{{"write", 200}, {"read", 403}} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, as("PATCH", "/config", fmt.Sprintf(`{"maxDepth":%d}`, i+1), alicesFrame(c.level)))
		if rec.Code != c.want {
			t.Fatalf("PATCH /config with %s: %d %s", c.level, rec.Code, rec.Body)
		}
	}
	if got := g.got(); len(got) != 1 || got[0] != `PATCH /config {"maxDepth":1}` {
		t.Fatalf("forwarded: %v", got)
	}
}
