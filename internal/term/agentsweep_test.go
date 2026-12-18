package term

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
)

// A person's "always" on one of ten requests that wait at once answers
// the others its rule covers — logged as answered by the rule, in the
// order they were asked, the agent told each — and leaves the rest
// waiting (sdk/acp Permissions.Answer through AgentPermit).
func TestAgentPermitAlwaysAnswersWhatItCovers(t *testing.T) {
	r := newAgentRig(t)
	m := r.m
	info, _, err := m.OpenAgent(auth.Principal{Owner: true}, "apps/x", "", "fake", "", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := info.ID
	ctx := context.Background()
	if _, err := m.AgentPrompt(ctx, id, "permset"); err != nil {
		t.Fatal(err)
	}
	byTitle := map[string][]string{} // title → pids, in the order asked
	var order []string
	for len(order) < 10 {
		e := r.until(t, ofType(agent.EvPermissionRequest))
		d := edata(e.Event)
		tc, _ := d["toolCall"].(map[string]any)
		title, _ := tc["title"].(string)
		pid, _ := d["pid"].(string)
		byTitle[title] = append(byTitle[title], pid)
		order = append(order, pid)
	}
	tests := byTitle["npm test"]
	if len(tests) != 3 {
		t.Fatalf("three requests to run npm test: %v", byTitle)
	}
	// all ten listed: each is shown to the clients (List lists only those) — the sweep takes them, not show
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if p, _ := m.AgentPending(id); len(p) == 10 {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("listed: %d", len(p))
		}
	}
	if err := m.AgentPermit(id, tests[1], "always", "", "user:dev1"); err != nil {
		t.Fatal(err)
	}
	var got []string
	for len(got) < 3 {
		e := r.until(t, ofType(agent.EvPermissionResolved))
		d := edata(e.Event)
		rule, _ := d["rule"].(map[string]any)
		got = append(got, d["pid"].(string)+"@"+d["by"].(string)+"/"+strings.TrimSpace(func() string {
			if rule == nil {
				return ""
			}
			return rule["kind"].(string) + ":" + rule["title"].(string)
		}()))
	}
	want := []string{tests[1] + "@user:dev1/", tests[0] + "@auto/execute:npm test", tests[2] + "@auto/execute:npm test"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("resolved: %v\nwant      %v", got, want)
	}
	pend, _ := m.AgentPending(id)
	if len(pend) != 7 {
		t.Fatalf("seven still wait: %+v", pend)
	}
	for _, p := range pend {
		if p.ToolCall.Title == "npm test" {
			t.Fatalf("%s waits though the rule covers it", p.PID)
		}
		ans := "once"
		if p.ToolCall.Title == "rm -rf build" {
			ans = "no"
			// the adapter's hint is listed with it: a client that lists the requests sees it warned
			if p.Meta["defaultToNo"] != true || p.Meta["description"] == "" {
				t.Fatalf("the warned request's meta: %+v", p.Meta)
			}
		}
		if err := m.AgentPermit(id, p.PID, ans, "", "user:dev1"); err != nil {
			t.Fatal(err)
		}
	}
	e := r.until(t, func(e SessionEvent) bool {
		return e.Type == agent.EvMessageDelta && strings.HasPrefix(edata(e.Event)["text"].(string), "permset:")
	})
	if text := edata(e.Event)["text"]; text != "permset: always once always once once always once no once once" {
		t.Fatalf("what the agent heard: %q", text)
	}
	r.until(t, ofType(agent.EvTurnEnd))
}
