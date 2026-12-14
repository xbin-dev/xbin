package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/sesslimits"
	"github.com/xbin-dev/xbin/internal/users"
)

// personLimit is a person's limit on open sessions as a governor set it (the
// broker's answer, here fixed): n for everyone, 64 together.
type personLimit int

func (n personLimit) SessionCaps(string, string) sesslimits.Caps {
	return sesslimits.Caps{Total: sesslimits.Limit{Value: 64, Source: "default"}, Person: sesslimits.Limit{Value: int(n), Source: "own"}}
}
func (personLimit) TileOrg(string) string { return "" }

// A plan's start lines meet a limit on open sessions before the plan is
// proposed, as a single start's dry run does (D329): a real run's plan was
// proposed, reviewed and applied, and its start line failed at Apply — the
// person reviewed twice. Each line is judged with the sessions the start
// lines before it would open: two starts and one free slot refuse the
// second. A line that still meets the limit at Apply (it was reached in
// between) carries cause "limit", the open's own code.
func TestPlanStartsMeetTheLimitBeforeTheyAreProposed(t *testing.T) {
	w := realDelegateWorld(t)
	w.s.AgentWorld = fakeWorld{}
	w.s.ChangeSets = planStub{}
	w.s.Term.SessionLimits = personLimit(2)
	alice := auth.Principal{UserID: "alice", Via: "session", User: &users.User{ID: "alice", Role: users.RoleAdmin}}
	agentCred := delegateCred("d-alice")
	w.openShell(alice, "apps/x") // 1 of 2 open
	sid := w.s.Auth.NewSession("alice", "")
	w.s.Auth.TestAgeSession(sid, 11*time.Minute, 0)
	own := func(r *http.Request) { r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: sid}) }
	sets := func() int { all, _ := w.store.ChangeSets("alice"); return len(all) }
	const start = `{"kind":"agent.start","args":{"tile":"apps/x","brief":"Goal: x.","harness":"fake"},"why":"x"}`
	two := `{"title":"t","items":[` + start + `,` + start + `]}`

	// the dry run: the second start meets the limit, said with the single start's code and words
	rec := w.do(w.full, "POST", "/api/xbin/delegate/plans", strings.Replace(two, `{"title":"t",`, `{"title":"t","dryRun":true,`, 1), agentCred)
	var dry struct {
		DryRun      bool
		Refusal     string
		RefusalCode string
		LimitLines  []int
		Items       []delegation.ChangeItem
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &dry)
	if rec.Code != 200 || !dry.DryRun || dry.RefusalCode != "limit" || len(dry.LimitLines) != 1 || dry.LimitLines[0] != 2 ||
		!strings.Contains(dry.Refusal, "alice has 2 of 2 sessions open") || !strings.Contains(dry.Refusal, "/api/xbin/delegate/term-sessions") || len(dry.Items) != 2 {
		t.Fatalf("a plan's dry run with two starts and one free slot: %d %s", rec.Code, rec.Body.String())
	}
	// the proposal: refused with them, nothing proposed
	before := sets()
	rec = w.do(w.full, "POST", "/api/xbin/delegate/plans", two, agentCred)
	var e struct {
		Error, Refusal string
		Lines          []int
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &e)
	if rec.Code != http.StatusConflict || e.Refusal != "limit" || len(e.Lines) != 1 || e.Lines[0] != 2 || !strings.Contains(e.Error, "line 2 of the plan can't start now") || sets() != before {
		t.Fatalf("a plan proposed at the limit: %d %s (sets %d → %d)", rec.Code, rec.Body.String(), before, sets())
	}
	// one start: the free slot takes it — proposed
	rec = w.do(w.full, "POST", "/api/xbin/delegate/plans", `{"title":"t","items":[`+start+`]}`, agentCred)
	var cs delegation.ChangeSet
	_ = json.Unmarshal(rec.Body.Bytes(), &cs)
	if rec.Code != 200 || cs.ID == "" {
		t.Fatalf("a plan with one start and one free slot: %d %s", rec.Code, rec.Body.String())
	}
	// …and the slot is taken before Apply: the line fails with the limit's code
	w.openShell(alice, "apps/x") // 2 of 2
	rec = w.do(w.full, "POST", "/api/xbin/delegate/changesets/"+cs.ID+"/approve", `{"items":[1]}`, own)
	done := decode[delegation.ChangeSet](t, rec)
	if rec.Code != 200 || done.Items[0].Result != delegation.ItemFailed || done.Items[0].Cause != "limit" || !strings.Contains(done.Items[0].Error, "2") {
		t.Fatalf("a start line that meets the limit at Apply: %d %+v", rec.Code, done.Items)
	}
}
