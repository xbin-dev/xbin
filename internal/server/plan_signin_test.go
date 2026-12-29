package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/signins"
	"github.com/xbin-dev/xbin/internal/term"
)

// covers D268 as amended — "accepting 6 times is not great": a plan of
// several starts on the person's saved sign-in is accepted by one Apply.
// The apply lists every start line whose sign-in goes in (signin: [n]) and
// says, for each, which sign-in its review showed (seen: {n: {signInId}}):
// xbind opens each of those sessions with exactly the sign-in its line
// named, a line left out of signin (opted out) with none — and refuses the
// whole apply as changed, nothing applied, where a line names another
// sign-in than the review showed, or the one it names can no longer go in
// (gone, expired, refused since). An older client's apply (signin alone) is
// read as before.
func TestPlanApplyAcceptsEachLinesSignIn(t *testing.T) {
	w := delegateWorld(t)
	w.s.AgentWorld = fakeWorld{}
	w.s.ChangeSets = planStub{}
	alice := delegateCred("d-alice")
	sid := w.s.Auth.NewSession("alice", "")
	own := func(r *http.Request) { r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: sid}) }
	w.s.Signins = signins.New(signins.Options{Dir: filepath.Join(t.TempDir(), "signins"), AllowPlaintext: true})
	w.s.Term.Signins, w.s.Term.SigninDev = w.s.Signins, true
	w.s.Term.SigninSource = testSource(nil, nil)
	sg, _, err := w.s.Signins.Save("alice", "claude", "Personal", fakeSigninToken, true)
	if err != nil {
		t.Fatal(err)
	}
	now := sg.ID // the saved sign-in a start of alice's is offered at this moment
	was := startSignIn
	startSignIn = func(*Server, auth.Principal, string, agent.Provider, *term.ProviderLLM, bool, ...string) (string, string, *term.SigninTrust) {
		return "needed", now, nil
	}
	t.Cleanup(func() { startSignIn = was })
	var opened []term.DelegateStart
	w.s.PlanStarter = func(ctx context.Context, _ auth.Principal, _ []byte) (string, int, string) {
		d, _ := ctx.Value(delegateStartKey{}).(*term.DelegateStart)
		if d == nil {
			t.Error("a plan's start reached the open with no authorisation")
			return "", 500, "no authorisation"
		}
		opened = append(opened, *d)
		return fmt.Sprintf("sess-%d", len(opened)), 200, ""
	}
	const three = `[{"kind":"agent.start","args":{"tile":"apps/x","brief":"Goal: one.","harness":"claude"}},` +
		`{"kind":"agent.start","args":{"tile":"apps/x","brief":"Goal: two.","harness":"claude"}},` +
		`{"kind":"agent.start","args":{"tile":"apps/x","brief":"Goal: three.","harness":"claude"}}]`
	propose := func() delegation.ChangeSet {
		t.Helper()
		rec := w.do(w.full, "POST", "/api/xbin/delegate/plans", `{"title":"three starts","items":`+three+`}`, alice)
		var cs delegation.ChangeSet
		_ = json.Unmarshal(rec.Body.Bytes(), &cs)
		full, ok := w.store.ChangeSet("alice", cs.ID)
		if rec.Code != 200 || !ok || len(full.Items) != 3 {
			t.Fatalf("plan: %d %s", rec.Code, rec.Body.String())
		}
		for _, it := range full.Items {
			var start struct {
				SignInID        string
				SignInWithStart bool
			}
			_ = json.Unmarshal(it.Start, &start)
			if start.SignInID != sg.ID || !start.SignInWithStart || len(it.Warnings) != 0 || it.Blocked != "" {
				t.Fatalf("line %d as shown: %s (warnings %v, blocked %q)", it.N, it.Start, it.Warnings, it.Blocked)
			}
		}
		return full
	}
	apply := func(id, body string) (int, map[string]any) {
		opened = nil
		rec := w.do(w.full, "POST", "/api/xbin/delegate/changesets/"+id+"/approve", body, own)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	seenAll := fmt.Sprintf(`"seen":{"1":{"signInId":%q},"2":{"signInId":%q},"3":{"signInId":%q}}`, sg.ID, sg.ID, sg.ID)
	signinOf := func() []string {
		var out []string
		for _, d := range opened {
			out = append(out, d.Signin)
		}
		return out
	}

	if !slices.Contains(approveTakes, "plan-seen") {
		t.Fatalf("takes doesn't say a plan's apply takes seen: %v", approveTakes)
	}
	// one Apply, three sessions on the sign-in each line named
	cs := propose()
	if code, out := apply(cs.ID, `{"items":[1,2,3],"signin":[1,2,3],`+seenAll+`}`); code != 200 || out["state"] != delegation.SetApplied {
		t.Fatalf("apply: %d %v", code, out)
	}
	if got := signinOf(); !slices.Equal(got, []string{sg.ID, sg.ID, sg.ID}) || !opened[0].Approved || !opened[2].Picked {
		t.Fatalf("the three opens: %v (%+v)", got, opened)
	}
	// one opted out ("without my sign-in"): two
	cs = propose()
	if code, out := apply(cs.ID, fmt.Sprintf(`{"items":[1,2,3],"signin":[1,3],"seen":{"1":{"signInId":%q},"3":{"signInId":%q}}}`, sg.ID, sg.ID)); code != 200 {
		t.Fatalf("apply, line 2 opted out: %d %v", code, out)
	}
	if got := signinOf(); !slices.Equal(got, []string{sg.ID, "", sg.ID}) {
		t.Fatalf("line 2 opted out: %v", got)
	}
	// an older client (v0.3.87's page: no seen) keeps its meaning — the lines it lists, and no others
	cs = propose()
	if code, out := apply(cs.ID, `{"items":[1,2,3],"signin":[2]}`); code != 200 {
		t.Fatalf("an older client's apply: %d %v", code, out)
	}
	if got := signinOf(); !slices.Equal(got, []string{"", sg.ID, ""}) {
		t.Fatalf("an older client's apply: %v", got)
	}
	// the review showed another sign-in than the line names: changed, nothing applied
	cs = propose()
	code, out := apply(cs.ID, fmt.Sprintf(`{"items":[1,2,3],"signin":[1,2,3],"seen":{"1":{"signInId":%q},"2":{"signInId":"si_other"},"3":{"signInId":%q}}}`, sg.ID, sg.ID))
	if code != 409 || out["changed"] != "signin" || out["reload"] != true || !strings.Contains(fmt.Sprint(out["error"]), "line 2") || len(opened) != 0 {
		t.Fatalf("a line whose review showed another sign-in: %d %v (%d opens)", code, out, len(opened))
	}
	if got, _ := w.store.ChangeSet("alice", cs.ID); got.State != delegation.SetProposed {
		t.Fatalf("refused, yet the set is %s", got.State)
	}
	// seen for a line whose sign-in the apply doesn't use, or without its id: the body is wrong
	for _, body := range []string{fmt.Sprintf(`{"items":[1],"seen":{"1":{"signInId":%q}}}`, sg.ID), `{"items":[1],"signin":[1],"seen":{"1":{}}}`} {
		if code, out := apply(cs.ID, body); code != 400 || len(opened) != 0 {
			t.Fatalf("%s: %d %v", body, code, out)
		}
	}
	// the sign-in the lines name can no longer go in — refused by its coding agent, expired, removed: changed, nothing applied
	for _, c := range []struct {
		name   string
		change func()
		undo   func()
	}{
		{"refused since", func() { w.s.Signins.MarkRefused("alice", sg.ID, "the API refused it (401)") }, nil},
		{"removed since", func() { _, _ = w.s.Signins.Remove("alice", sg.ID) }, nil},
	} {
		cs = propose()
		c.change()
		code, out := apply(cs.ID, `{"items":[1,2,3],"signin":[1,2,3],`+seenAll+`}`)
		if code != 409 || out["changed"] != "signin" || len(opened) != 0 {
			t.Fatalf("%s: %d %v (%d opens)", c.name, code, out, len(opened))
		}
		if got, _ := w.store.ChangeSet("alice", cs.ID); got.State != delegation.SetProposed {
			t.Fatalf("%s: refused, yet the set is %s", c.name, got.State)
		}
		// …and an older client's tick of it, too: before anything is applied, not at the open
		if code, _ := apply(cs.ID, `{"items":[1,2,3],"signin":[1]}`); code != 409 || len(opened) != 0 {
			t.Fatalf("%s: an older client's apply: %d (%d opens)", c.name, code, len(opened))
		}
		// opted out of it, the lines start without it
		if code, out := apply(cs.ID, `{"items":[1,2,3]}`); code != 200 || !slices.Equal(signinOf(), []string{"", "", ""}) {
			t.Fatalf("%s: applied without the sign-in: %d %v %v", c.name, code, out, signinOf())
		}
		sg, _, err = w.s.Signins.Save("alice", "claude", "Personal", fakeSigninToken, true)
		if err != nil {
			t.Fatal(err)
		}
		now = sg.ID
		seenAll = fmt.Sprintf(`"seen":{"1":{"signInId":%q},"2":{"signInId":%q},"3":{"signInId":%q}}`, sg.ID, sg.ID, sg.ID)
	}
}
