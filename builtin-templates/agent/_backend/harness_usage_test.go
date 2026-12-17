package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// covers D360 in the agent template: its sandboxes' adapters' account and
// plan usage, kept per source in a person's own partition only, never for
// the LLM connector, and served on GET /prefs/harness-usage to that person
// alone — not another person, view-as, a tile's code or the shared space.
func TestHarnessUsagePersonOnly(t *testing.T) {
	setMode(t, modeGlobal, "")
	if usageHook("claude", func() string { return "" }, false) != nil {
		t.Fatal("the shared space keeps a sandbox's account")
	}
	setMode(t, modeUser, "ada")
	harnessUsage = usageBook{}
	t.Cleanup(func() { harnessUsage = usageBook{} })
	if usageHook("claude", func() string { return "" }, true) != nil {
		t.Fatal("the LLM connector's sessions keep an account")
	}
	cred := "hs_1"
	saved := usageHook("claude", func() string { return cred }, false)
	own := usageHook("codex", func() string { return "" }, false)
	pct := 100.0
	reset := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	saved(acp.Config{}, acp.AccountReport{Status: &acp.AccountStatus{State: "authenticated", Accounts: []acp.Account{{Label: "Claude subscription", Description: "OAuth token", Active: true}}}})
	own(acp.Config{}, acp.AccountReport{Status: &acp.AccountStatus{State: "authenticated", Accounts: []acp.Account{{Label: "ChatGPT Plus", Email: "ada@example.test", Active: true}}}})
	own(acp.Config{}, acp.AccountReport{Quota: &acp.QuotaStatus{Pools: []acp.QuotaPool{{PoolID: "codex", Meters: []acp.QuotaMeter{{MeterID: "primary", UsedPercent: &pct, Status: "exceeded"}}}}}})
	own(acp.Config{}, acp.AccountReport{Exceeded: &acp.QuotaExceeded{PoolID: "codex", MeterID: "primary", ResetsAt: reset}})

	get := func(user, viewedBy, from string) (int, string) {
		r := httptest.NewRequest("GET", "/prefs/harness-usage", nil)
		if user != "" {
			r.Header.Set("X-XBin-User", user)
			r.Header.Set("X-XBin-User-Level", "write")
		}
		if viewedBy != "" {
			r.Header.Set("X-XBin-Viewed-By", viewedBy)
		}
		if from != "" {
			r.Header.Set("X-XBin-From", from)
			r.Header.Set("X-XBin-Role", "admin")
		}
		w := httptest.NewRecorder()
		handleHarnessUsage(w, r)
		return w.Code, w.Body.String()
	}
	c, b := get("ada", "", "")
	var v struct{ Usage []usageSnap }
	if c != 200 || json.Unmarshal([]byte(b), &v) != nil || len(v.Usage) != 2 {
		t.Fatalf("ada's own: %d %s", c, b)
	}
	if v.Usage[0].Key != "sandbox:codex" || v.Usage[0].Account.Email != "ada@example.test" || v.Usage[0].Exceeded == nil || v.Usage[0].Exceeded.ResetsAt != reset ||
		v.Usage[1].Key != "saved:hs_1" || v.Usage[1].Account.Label != "Claude subscription" {
		t.Fatalf("the snapshots: %s", b)
	}
	for name, try := range map[string][3]string{
		"another person": {"bob", "", ""},
		"view-as":        {"ada", "root", ""},
		"a tile's code":  {"", "", "apps/other"},
		"nobody":         {"", "", ""},
	} {
		if c, b := get(try[0], try[1], try[2]); c == 200 || strings.Contains(b, "ada@example.test") {
			t.Errorf("%s reached ada's usage: %d %s", name, c, b)
		}
	}
	// a later snapshot with nothing used up ends the used-up state
	pct = 20
	own(acp.Config{}, acp.AccountReport{Quota: &acp.QuotaStatus{Pools: []acp.QuotaPool{{PoolID: "codex", Meters: []acp.QuotaMeter{{MeterID: "primary", UsedPercent: &pct}}}}}})
	if all := harnessUsage.all(time.Now()); all[0].Exceeded != nil {
		t.Fatalf("the limit reset: %+v", all[0])
	}
}
