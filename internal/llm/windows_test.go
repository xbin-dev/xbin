package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// windows_test.go — what GET /v1/models says of a model's context window:
// the upstream's list kept while its refreshes fail, "not described yet"
// for an upstream that never answered one, and the windows an admin sets.

// listing is GET /llm/v1/models as the owner: its models by id, and the
// answer whole.
func (r *rig) listing() (map[string]map[string]any, map[string]any) {
	r.t.Helper()
	out := map[string]map[string]any{}
	all := r.must(200, pOwner, "GET", "/llm/v1/models", nil).json(r.t)
	data, _ := all["data"].([]any)
	for _, m := range data {
		mm := m.(map[string]any)
		out[mm["id"].(string)] = mm
	}
	return out, all
}

// answering makes up's /models answer status (0: its list again).
func answering(up *fakeUpstream, status int) {
	up.mu.Lock()
	defer up.mu.Unlock()
	if status == 0 {
		up.modelsFail = nil
		return
	}
	up.modelsFail = func(w http.ResponseWriter, _ *http.Request) bool {
		writeJSON(w, status, map[string]any{"error": map[string]any{"message": http.StatusText(status)}})
		return true
	}
}

func (f *fakeUpstream) listsAsked() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.modelsN
}

func windowIs(m map[string]any, n float64, from string) bool {
	return m != nil && m["contextWindow"] == n && m["contextWindowFrom"] == from
}

func noWindow(m map[string]any) bool {
	_, w := m["contextWindow"]
	_, f := m["contextWindowFrom"]
	return m != nil && !w && !f
}

func undescribed(m map[string]any) bool {
	v, has := m["described"]
	return has && v == false
}

func describedAbsent(m map[string]any) bool {
	_, has := m["described"]
	return !has
}

// The owner's workspace agent summarised its conversation on every other
// message on a 1 M-token model: his relay answered the connector's /models
// with 429s, the connector replaced its cached list with nothing, and
// listed the configured models by name alone — "its provider doesn't say a
// window", so a 32 000-token budget. A refresh that fails keeps the last
// good list (and still says the failure), for as long as the upstream's
// target is the same.
func TestAKeptListSurvivesFailedRefreshes(t *testing.T) {
	r := newRig(t, "")
	up := newUpstream(t)
	r.addUpstream("main", up, map[string]any{"models": []string{"gpt-5"}})
	pass := newUpstream(t)
	r.addUpstream("pass", pass, nil)
	r.must(200, pOwner, "PUT", "/llm/config", map[string]any{"defaults": map[string]any{"roles": map[string]string{"agent": "main/gpt-5"}}})
	got, _ := r.listing()
	if m := got["main/gpt-5"]; !windowIs(m, 400000, "upstream") || m["context_length"] != 400000.0 || !describedAbsent(m) {
		t.Fatalf("a configured model its upstream describes: %v — want contextWindow 400000 from the upstream, its own member kept", m)
	}
	answering(up, 429)
	answering(pass, 429)
	asked := up.listsAsked()
	r.clock.add(2 * modelsTTL)
	for i := range 4 {
		got, all := r.listing()
		if m := got["main/gpt-5"]; !windowIs(m, 400000, "upstream") || m["context_length"] != 400000.0 || !describedAbsent(m) {
			t.Fatalf("refresh %d failed with 429: %v — want the kept list's window", i, m)
		}
		if m := got["pass/gpt-5"]; !windowIs(m, 400000, "upstream") || got["pass/gpt-5-mini"] == nil {
			t.Fatalf("refresh %d failed with 429: the pass-through upstream's kept list is gone (%v)", i, got)
		}
		if m := got["xbin/agent"]; !windowIs(m, 400000, "upstream") || !describedAbsent(m) {
			t.Fatalf("refresh %d: the role carries its model's kept window: %v", i, m)
		}
		errs, _ := all["upstream_errors"].(map[string]any)
		if e, _ := errs["main"].(string); !strings.HasPrefix(e, "429") || !strings.HasPrefix(fmt.Sprint(errs["pass"]), "429") {
			t.Fatalf("refresh %d: the failure is still said (the list is stale): %v", i, all["upstream_errors"])
		}
		if all["upstreams_not_read"] != nil {
			t.Fatalf("refresh %d: an upstream read before is not one not read yet: %v", i, all["upstreams_not_read"])
		}
		if _, n := r.s.RoleModelWindow(context.Background(), "agent"); n != 400000 {
			t.Fatalf("refresh %d: the agent role's window as xbind reads it: %d", i, n)
		}
		if up.listsAsked() != asked+i+1 {
			t.Fatalf("refresh %d: the upstream was asked %d times — want once a refresh", i, up.listsAsked()-asked)
		}
		r.must(200, pOwner, "GET", "/llm/v1/models", nil) // within modelsErrTTL: not asked again
		if up.listsAsked() != asked+i+1 {
			t.Fatalf("refresh %d: a failed read is asked again only after %s", i, modelsErrTTL)
		}
		// the kept list is what a call is metered by too (read while fresh: no refresh is started)
		if n := r.s.meterName(context.Background(), r.s.current().upstreams["pass"], "gpt-5-mini"); n != "pass/gpt-5-mini" {
			t.Fatalf("refresh %d: a pass-through upstream's call while its list fails is metered as %s", i, n)
		}
		r.clock.add(modelsErrTTL + time.Second)
	}
	// a change of the configuration (an admin's write rebuilds it) asks again, and keeps the list while that fails
	r.must(200, pOwner, "PUT", "/llm/upstreams/main", map[string]any{"private": true})
	asked = up.listsAsked()
	if got, _ := r.listing(); !windowIs(got["main/gpt-5"], 400000, "upstream") || up.listsAsked() != asked+1 {
		t.Fatalf("after an admin's write while the upstream answers 429: %v (asked %d more) — want it asked again, the kept window listed", got["main/gpt-5"], up.listsAsked()-asked)
	}
	// another target forgets it: the new address has never answered a list
	other := newUpstream(t)
	answering(other, 429)
	r.must(200, pOwner, "PUT", "/llm/upstreams/main", map[string]any{"baseURL": other.URL + "/v1", "key": upstreamKey})
	got, _ = r.listing()
	if m := got["main/gpt-5"]; !noWindow(m) || !undescribed(m) {
		t.Errorf("a configured model after its upstream moved to an address that answers 429: %v — want no window, described: false", m)
	}
}

// The cache keeps a good list per target: a failed read for another target
// is a new entry with nothing in it.
func TestModelCacheKeepsAGoodListPerTarget(t *testing.T) {
	var c modelCache
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	c.put("u", modelEntry{at: now, target: "A", models: nil, good: true})
	if e := c.failed("u", "A", now, "429 Too Many Requests", true); !e.good || e.list().notRead() {
		t.Errorf("a failed read after a good one, same target: %+v — want it kept", e)
	}
	if e := c.failed("u", "B", now, "429 Too Many Requests", true); e.good || !e.list().notRead() || e.target != "B" {
		t.Errorf("a failed read for another target: %+v — want nothing kept, not read", e)
	}
	c.drop()
	if _, ok := c.get("u", "B", now); ok {
		t.Errorf("drop forgets every entry")
	}
}

// How a failed /models read is classified: for want of an answer, or by
// the upstream's own answer. The strings are plane.go's (Proxy.Models).
func TestListFailureClassification(t *testing.T) {
	for msg, want := range map[string]bool{
		"429 Too Many Requests":                        true,
		"429 Too Many Requests: rate limited":          true,
		"503 Service Unavailable":                      true,
		"500 Internal Server Error: boom":              true,
		"408 Request Timeout":                          true,
		`Get "http://x/v1/models": dial tcp: refused`:  true,
		"context deadline exceeded":                    true,
		"404 Not Found":                                false,
		"401 Unauthorized: Incorrect API key provided": false,
		"403 Forbidden":                                false,
		"301 Moved Permanently":                        false,
		notAList:                                       false,
	} {
		if got := listFailedForWantOfAnswer(msg); got != want {
			t.Errorf("%q: for want of an answer %v, want %v", msg, got, want)
		}
	}
}

// An upstream that has never answered a list for want of an answer: its
// configured models and the aliases to them carry described: false, and
// upstreams_not_read names it (a pass-through upstream lists nothing
// then). One whose own answer refuses a list (404, a body that is no list)
// answered: its models are plain names, as always.
func TestNotDescribedYet(t *testing.T) {
	r := newRig(t, "")
	up := newUpstream(t)
	answering(up, 429)
	r.addUpstream("main", up, map[string]any{"models": []string{"gpt-5", "gpt-5-mini"}})
	pass := newUpstream(t)
	answering(pass, 503)
	r.addUpstream("pass", pass, nil)
	gone := newUpstream(t)
	answering(gone, 404)
	r.addUpstream("gone", gone, map[string]any{"models": []string{"old"}})
	junk := newUpstream(t)
	junk.mu.Lock()
	junk.modelsFail = func(w http.ResponseWriter, _ *http.Request) bool { _, _ = io.WriteString(w, "hello"); return true }
	junk.mu.Unlock()
	r.addUpstream("junk", junk, map[string]any{"models": []string{"j1"}})
	r.must(200, pOwner, "PUT", "/llm/config", map[string]any{"defaults": map[string]any{"roles": map[string]string{"agent": "main/gpt-5", "harness": "pass/anything"}},
		"aliases": map[string]string{"fast": "main/gpt-5-mini", "old-one": "gone/old"}})
	got, all := r.listing()
	for _, id := range []string{"main/gpt-5", "main/gpt-5-mini", "xbin/agent", "fast", "xbin/harness"} {
		if m := got[id]; !undescribed(m) || !noWindow(m) {
			t.Errorf("%s on an upstream never read for want of an answer: %v — want described: false, no window", id, m)
		}
	}
	for _, id := range []string{"gone/old", "old-one", "junk/j1"} {
		if m := got[id]; m == nil || !describedAbsent(m) || !noWindow(m) {
			t.Errorf("%s on an upstream whose own answer is no list: %v — want its name alone", id, m)
		}
	}
	nr, _ := all["upstreams_not_read"].([]any)
	if fmt.Sprint(nr) != "[main pass]" {
		t.Errorf("upstreams_not_read: %v — want [main pass]", all["upstreams_not_read"])
	}
	errs, _ := all["upstream_errors"].(map[string]any)
	if !strings.HasPrefix(fmt.Sprint(errs["main"]), "429") || !strings.HasPrefix(fmt.Sprint(errs["pass"]), "503") || errs["gone"] != nil || errs["junk"] != nil {
		t.Errorf("upstream_errors: %v — the failures for want of an answer, not a configured list's upstream that has none", errs)
	}
	raw := string(r.must(200, pOwner, "GET", "/llm/v1/models", nil).body)
	if strings.Contains(raw, `"described":true`) {
		t.Errorf("described is never true on the wire: %s", raw)
	}
	// an admin's window is a window known: no described: false beside it
	r.must(200, pOwner, "PUT", "/llm/upstreams/main", map[string]any{"windows": map[string]any{"gpt-5": 1048576}})
	answering(up, 429) // (the change dropped the cache: the next read fails again)
	got, _ = r.listing()
	if m := got["main/gpt-5"]; !windowIs(m, 1048576, "admin") || !describedAbsent(m) {
		t.Errorf("a not-read upstream's model with an admin's window: %v — want the window, no described", m)
	}
	if m := got["main/gpt-5-mini"]; !undescribed(m) {
		t.Errorf("…its other model is still not described: %v", m)
	}
	// it answers: described goes, the window comes
	answering(up, 0)
	answering(pass, 0)
	r.clock.add(modelsErrTTL + time.Second)
	got, all = r.listing()
	if m := got["main/gpt-5-mini"]; !describedAbsent(m) || !noWindow(m) {
		t.Errorf("main/gpt-5-mini once its upstream answered (its list says no window): %v", m)
	}
	if m := got["pass/gpt-5"]; !windowIs(m, 400000, "upstream") || !describedAbsent(m) || all["upstreams_not_read"] != nil {
		t.Errorf("the pass-through upstream once it answered: %v, not read %v", m, all["upstreams_not_read"])
	}
}

// The windows an admin sets: they win over the upstream's own list, a
// family pattern matches, an alias carries its target's — for a target its
// upstream doesn't list too — and xbind's view of the agent's budget reads
// them. PUT sets and removes them by model; nothing outside the bounds is
// stored.
func TestAdminWindows(t *testing.T) {
	r := newRig(t, "")
	up := newUpstream(t)
	r.addUpstream("main", up, map[string]any{"models": []string{"gpt-5", "gpt-5-mini", "not-in-its-list"},
		"windows": map[string]any{"gpt-5": 1048576, "gpt-5-m*": 200000}})
	pass := newUpstream(t)
	r.addUpstream("pass", pass, map[string]any{"windows": map[string]any{"unlisted*": 65536}})
	r.must(200, pOwner, "PUT", "/llm/config", map[string]any{"defaults": map[string]any{"roles": map[string]string{"agent": "pass/gpt-5", "harness": "main/gpt-5"}},
		"aliases": map[string]string{"fast": "main/gpt-5-mini", "odd": "pass/unlisted-x", "bare": "pass/nothing-says"}})
	got, _ := r.listing()
	checks := []struct {
		id   string
		ok   bool
		want string
	}{
		{"main/gpt-5", windowIs(got["main/gpt-5"], 1048576, "admin") && got["main/gpt-5"]["context_length"] == 400000.0, "the admin's window over the upstream's, its own member kept"},
		{"main/gpt-5-mini", windowIs(got["main/gpt-5-mini"], 200000, "admin"), "a family's window"},
		{"main/not-in-its-list", noWindow(got["main/not-in-its-list"]), "nothing says one"},
		{"pass/gpt-5", windowIs(got["pass/gpt-5"], 400000, "upstream"), "the upstream's window, normalised"},
		{"pass/gpt-5-mini", noWindow(got["pass/gpt-5-mini"]) && describedAbsent(got["pass/gpt-5-mini"]), "listed, no window said"},
		{"fast", windowIs(got["fast"], 200000, "admin"), "an alias carries its target's"},
		{"xbin/harness", windowIs(got["xbin/harness"], 1048576, "admin"), "a role carries its model's"},
		{"xbin/agent", windowIs(got["xbin/agent"], 400000, "upstream"), "a role on the upstream's window"},
		{"odd", windowIs(got["odd"], 65536, "admin"), "an alias to a model its upstream doesn't list: the admin's window"},
		{"bare", noWindow(got["bare"]) && describedAbsent(got["bare"]), "an alias to a model nothing describes"},
	}
	for _, c := range checks {
		if !c.ok {
			t.Errorf("%s: %v — want %s", c.id, got[c.id], c.want)
		}
	}
	if _, n := r.s.RoleModelWindow(context.Background(), "harness"); n != 1048576 {
		t.Errorf("RoleModelWindow(harness) = %d, want the admin's 1048576", n)
	}
	if _, n := r.s.RoleModelWindow(context.Background(), "agent"); n != 400000 {
		t.Errorf("RoleModelWindow(agent) = %d, want the upstream's 400000", n)
	}
	// GET /llm/config answers the table as set
	view := func() map[string]any {
		for _, u := range r.must(200, pOwner, "GET", "/llm/config", nil).json(t)["upstreams"].([]any) {
			if u.(map[string]any)["name"] == "main" {
				w, _ := u.(map[string]any)["windows"].(map[string]any)
				return w
			}
		}
		return nil
	}
	if w := view(); fmt.Sprint(w) != "map[gpt-5:1.048576e+06 gpt-5-m*:200000]" {
		t.Errorf("GET /llm/config's windows: %v", w)
	}
	// by model: null removes one, the rest stays
	r.must(200, pOwner, "PUT", "/llm/upstreams/main", map[string]any{"windows": map[string]any{"gpt-5-m*": nil, "o3": 131072}})
	if w := view(); fmt.Sprint(w) != "map[gpt-5:1.048576e+06 o3:131072]" {
		t.Errorf("after removing one and adding one: %v", w)
	}
	got, _ = r.listing()
	if m := got["main/gpt-5-mini"]; !noWindow(m) {
		t.Errorf("main/gpt-5-mini after its family's window went: %v", m)
	}
	// what is refused, and says why
	for _, bad := range []any{0, -1, 1023, 100_000_001, 1.5, "1M", true} {
		a := r.do(pOwner, "PUT", "/llm/upstreams/main", map[string]any{"windows": map[string]any{"gpt-5": bad}})
		if a.code != 400 || !strings.Contains(string(a.body), "a context window is a whole number of tokens from 1024 to 100000000") {
			t.Errorf("window %v: %d %s — want 400 naming the rule", bad, a.code, a.body)
		}
	}
	if a := r.do(pOwner, "PUT", "/llm/upstreams/main", map[string]any{"windows": map[string]any{"bad key": 4096}}); a.code != 400 || !strings.Contains(string(a.body), "a model name") {
		t.Errorf("a key with a space: %d %s", a.code, a.body)
	}
	many := map[string]any{}
	for i := range maxWindowEntries - 1 { // with the two set: one over
		many[fmt.Sprintf("m%d", i)] = 4096
	}
	if a := r.do(pOwner, "PUT", "/llm/upstreams/main", map[string]any{"windows": many}); a.code != 400 || !strings.Contains(string(a.body), "at most 256 entries") {
		t.Errorf("257 entries: %d %s", a.code, a.body)
	}
	if w := view(); len(w) != 2 {
		t.Errorf("a refused write changed the table: %v", w)
	}
	// the store's own check (both sources go through it)
	for _, w := range []map[string]int{{"m": 0}, {"m": -5}, {"m": MaxWindow + 1}, {"two words": 4096}, {"": 4096}} {
		if err := validUpstream("u", Upstream{BaseURL: "https://x.example/v1", Windows: w}); err == nil {
			t.Errorf("validUpstream took windows %v", w)
		}
	}
	big := map[string]int{}
	for i := range maxWindowEntries + 1 {
		big[fmt.Sprintf("m%d", i)] = 4096
	}
	if err := validUpstream("u", Upstream{BaseURL: "https://x.example/v1", Windows: big}); err == nil {
		t.Errorf("validUpstream took %d entries", len(big))
	}
	if err := validUpstream("u", Upstream{BaseURL: "https://x.example/v1", Windows: map[string]int{"m*": MinWindow, "n": MaxWindow}}); err != nil {
		t.Errorf("the bounds themselves: %v", err)
	}
}

// The host's file sets windows like the admin's store, and a session's
// offer of models (what a coding CLI is configured with) reads the
// connector's window first.
func TestHostWindowsAndTheOffer(t *testing.T) {
	up := newUpstream(t)
	host := writeHost(t, t.TempDir(), `{"upstreams": {"house": {"baseURL": "`+up.URL+`/v1", "keyFile": "upstream.key", "models": ["gpt-5"], "windows": {"gpt-5*": 262144}}},
		"defaults": {"roles": {"harness": "house/gpt-5"}}}`, upstreamKey)
	r := newRig(t, host)
	got, _ := r.listing()
	if m := got["house/gpt-5"]; !windowIs(m, 262144, "admin") {
		t.Errorf("the host's window: %v", m)
	}
	var view struct {
		Upstreams []UpstreamView `json:"upstreams"`
	}
	if err := json.Unmarshal(r.must(200, pOwner, "GET", "/llm/config", nil).body, &view); err != nil || len(view.Upstreams) != 1 || view.Upstreams[0].Windows["gpt-5*"] != 262144 {
		t.Errorf("GET /llm/config: the host's windows: %+v %v", view.Upstreams, err)
	}
	o, ok := r.s.Offer(context.Background(), "", "apps/agent", true)
	i := slices.IndexFunc(o.Models, func(m OfferModel) bool { return m.ID == "house/gpt-5" })
	if !ok || i < 0 || o.Models[i].Context != 262144 {
		t.Errorf("the session offer's context for house/gpt-5: %+v", o.Models)
	}
	if _, err := loadHost(writeHost(t, t.TempDir(), `{"upstreams": {"h": {"baseURL": "https://x.example/v1", "windows": {"m": 10}}}}`, "")); err == nil {
		t.Errorf("a host's file with a window under %d was taken", MinWindow)
	}
}

// A gateway that lists a model under a dated id, with the name the
// workspace configured as one of its aliases (the owner's relay, since
// 2026-12: "deepseek/deepseek-v4.1-flash-1214", aliases
// ["deepseek/deepseek-v4.1-flash"]): the configured name carries that
// model's window — in the listing and in a coding session's offer, where
// xbin Agent sizes its compaction budget by it. Matched by id alone, the
// name was listed with no window, and xbin Agent compacted a 1 M-token
// model's conversation at an assumed 53 000.
func TestConfiguredModelByUpstreamAlias(t *testing.T) {
	up := newUpstream(t)
	up.mu.Lock()
	up.models = []map[string]any{
		{"id": "vendor/flash-1214", "object": "model", "aliases": []string{"vendor/flash", "vendor/flash-old"}, "context_length": 1048576},
		{"id": "vendor/flash", "object": "model", "context_length": 65536, "note": "an id wins over an alias"},
		{"id": "vendor/pro-0813", "object": "model", "aliases": []string{"vendor/pro"}, "context_length": 524288},
	}
	up.mu.Unlock()
	host := writeHost(t, t.TempDir(), `{"upstreams": {"house": {"baseURL": "`+up.URL+`/v1", "keyFile": "upstream.key", "models": ["vendor/pro", "vendor/flash", "vendor/other"]}},
		"defaults": {"roles": {"harness": "house/vendor/pro"}}}`, upstreamKey)
	r := newRig(t, host)
	got, _ := r.listing()
	if m := got["house/vendor/pro"]; !windowIs(m, 524288, "upstream") {
		t.Errorf("a configured name the upstream lists as an alias: %v", m)
	}
	if m := got["house/vendor/flash"]; !windowIs(m, 65536, "upstream") {
		t.Errorf("a configured name that is also an id: the id's object, %v", m)
	}
	if m := got["house/vendor/other"]; !noWindow(m) {
		t.Errorf("a configured name the upstream doesn't list: %v", m)
	}
	o, ok := r.s.Offer(context.Background(), "", "apps/agent", true)
	i := slices.IndexFunc(o.Models, func(m OfferModel) bool { return m.ID == "house/vendor/pro" })
	if !ok || i < 0 || o.Models[i].Context != 524288 {
		t.Errorf("the session offer's context for house/vendor/pro: %+v", o.Models)
	}
}
