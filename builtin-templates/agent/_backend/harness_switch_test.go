package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// Switching an open conversation's sign-in (D361; D179's switch,
// harness_switch.go): the person's own act, in THIS conversation only,
// refused where the gate (credWhy) would keep a saved sign-in out, the old
// key gone at the switch, said in the log with who and from what to what.

// signinOf is the `signin` of run's harness summary as alice reads it.
func signinOf(t *testing.T, h http.Handler, run *Run) map[string]any {
	t.Helper()
	code, body := aliceCall(t, h, "GET", fmt.Sprintf("/runs/%d/harness", run.ID), nil)
	var v struct {
		Harness struct {
			Signin map[string]any `json:"signin"`
		} `json:"harness"`
	}
	if code != 200 || json.Unmarshal([]byte(body), &v) != nil || v.Harness.Signin == nil {
		t.Fatalf("GET harness: %d %s", code, body)
	}
	return v.Harness.Signin
}

// The gate is said before the switch and holds at it: in a sandbox a
// hosted conversation used, or one shared, no saved sign-in goes in — the
// summary says why (savedWhy, so the menu shows them not selectable) and a
// switch to one is refused with the gate's own words, never "switched" and
// then left out at the next start. The sandbox's own and the default stay
// switchable; in her own sandbox the same switch goes.
func TestSwitchGateAtTheSwitch(t *testing.T) {
	_ = memVault(t)
	ag, h, box, _, _, _ := harnessPartitionG(t, "--require-login", "--persist")
	pasteSignin(t, h, "fake", "Personal", "sk-ant-oat01-gate-AAAA")
	work := pasteSignin(t, h, "fake", "Work", "sk-ant-oat01-gate-BBBB")

	used := mkSandbox(t, "apps/cs", "alice", sbxCreate{Name: "used", Egress: "internet"})
	usedCfg := defaultConfig()
	bd := SandboxBinding{Ref: sandboxRef("apps/cs", used.ID), Name: used.Name, Egress: "internet"}
	usedCfg.Class, usedCfg.Sandbox, usedCfg.Attached = "coding", &bd, []SandboxBinding{bd}
	_, _ = ag.sandboxUse(t.Context(), teamIDBase+7, usedCfg, "") // a hosted conversation worked there
	shared := mkSandbox(t, "apps/cs", "alice", sbxCreate{Name: "shared", Egress: "internet", Members: []string{"bob"}})

	for _, c := range []struct {
		box  *sbxSandbox
		want string
	}{{used, "a non-secure (hosted) conversation has worked in used"}, {shared, credNotOwnBox}} {
		run := askIn(t, h, c.box, "whoami")
		parkOf(t, ag, run.ID, "login") // the saved one stays out: its own $HOME isn't signed in
		if why, _ := signinOf(t, h, run)["savedWhy"].(string); !strings.Contains(why, c.want) {
			t.Fatalf("%s: the summary's savedWhy %q, want %q", c.box.Name, why, c.want)
		}
		path := fmt.Sprintf("/runs/%d/harness/signin", run.ID)
		code, body := aliceCall(t, h, "PUT", path, map[string]any{"signin": work})
		if code != 409 || !strings.Contains(body, c.want) || !strings.Contains(body, "Work") {
			t.Fatalf("%s: a switch to Work: %d %s", c.box.Name, code, body)
		}
		if pk, _ := signinOf(t, h, run)["pick"].(string); pk != "default" {
			t.Fatalf("%s: the refused switch changed the pick: %q", c.box.Name, pk)
		}
		if n := notesOf(t, ag.db, run.ID); strings.Contains(n, "switched to Work") {
			t.Fatalf("%s: a refused switch said it switched: %s", c.box.Name, n)
		}
		for _, p := range []string{"sandbox", "default"} {
			if code, body := aliceCall(t, h, "PUT", path, map[string]any{"signin": p}); code != 200 {
				t.Fatalf("%s: %s stays switchable: %d %s", c.box.Name, p, code, body)
			}
		}
	}
	// control: her own sandbox, no hosted conversation in it
	run := askIn(t, h, box, "whoami")
	hAnswered(t, ag, run.ID, "account: token …AAAA")
	if why, ok := signinOf(t, h, run)["savedWhy"]; ok {
		t.Fatalf("her own sandbox: savedWhy %v", why)
	}
	pick(t, ag, h, run, work, true)
	tell(t, h, run, "whoami now")
	hAnswered(t, ag, run.ID, "account: token …BBBB")
}

// A sandbox with no egress reaches nothing but the workspace's LLM
// connector: no saved sign-in could be used there, said before the switch
// and at it.
func TestSwitchGateNoEgress(t *testing.T) {
	_ = memVault(t)
	ag, h, _, m, _, _ := harnessPartitionG(t)
	c := newConnectorRig(t)
	m.LLM = c.srv.URL + "/v1"
	forgetHellos()
	pasteSignin(t, h, "fake", "Personal", "sk-ant-oat01-egress-AAAA")
	work := pasteSignin(t, h, "fake", "Work", "sk-ant-oat01-egress-BBBB")
	closed := mkSandbox(t, "apps/cs", "alice", sbxCreate{Name: "closed", Egress: "none"})
	run := askIn(t, h, closed, "llm-call hi")
	hAnswered(t, ag, run.ID, "llm: the connector answered") // on the connector, the saved default left out
	if hs, _ := ag.db.harnessSession(run.ID); hs.Cred != "" {
		t.Fatalf("a saved sign-in went into a sandbox with no egress: %q", hs.Cred)
	}
	code, body := aliceCall(t, h, "PUT", fmt.Sprintf("/runs/%d/harness/signin", run.ID), map[string]any{"signin": work})
	if code != 409 || !strings.Contains(body, "its egress is none") {
		t.Fatalf("a switch to Work in a closed sandbox: %d %s", code, body)
	}
	if why, _ := signinOf(t, h, run)["savedWhy"].(string); !strings.Contains(why, "its egress is none") {
		t.Fatalf("the summary's savedWhy: %q", why)
	}
}

// A refused or an expired saved sign-in isn't switched to (409), and the
// adapter on the one in use goes on untouched.
func TestSwitchRefusedExpired(t *testing.T) {
	_ = memVault(t)
	ag, h, box, _, _, _ := harnessPartitionG(t, "--require-login", "--persist")
	pasteSignin(t, h, "fake", "Personal", "sk-ant-oat01-state-AAAA")
	old := pasteSignin(t, h, "fake", "Old", "sk-ant-oat01-state-CCCC")
	gone := pasteSignin(t, h, "fake", "Gone", "sk-ant-oat01-state-DDDD")
	if _, err := ag.db.q.Exec(`UPDATE harness_signins SET refused_ms=?, refused_why='revoked' WHERE id=?`, nowMs(), old); err != nil {
		t.Fatal(err)
	}
	if _, err := ag.db.q.Exec(`UPDATE harness_signins SET expires_ms=? WHERE id=?`, nowMs()-1, gone); err != nil {
		t.Fatal(err)
	}
	run := askIn(t, h, box, "whoami")
	hAnswered(t, ag, run.ID, "account: token …AAAA")
	before, _ := ag.db.harnessSession(run.ID)
	for _, id := range []string{old, gone} {
		code, body := aliceCall(t, h, "PUT", fmt.Sprintf("/runs/%d/harness/signin", run.ID), map[string]any{"signin": id})
		if code != 409 || !strings.Contains(body, "was refused or has expired") {
			t.Fatalf("a switch to %s: %d %s", id, code, body)
		}
	}
	if hs, _ := ag.db.harnessSession(run.ID); hs.Gen != before.Gen || hs.ExecID != before.ExecID || !hsRunning(hs.State) {
		t.Fatalf("a refused switch touched the adapter: %+v", hs)
	}
	if pk, _ := signinOf(t, h, run)["pick"].(string); pk != "default" {
		t.Fatalf("the pick: %q", pk)
	}
}

// A key codex kept in its auth.json (one whose removal at the handover
// failed) is gone at the switch itself — not left in the sandbox until the
// next message — and the switch started nothing (D179 M2, D361).
func TestSwitchRemovesOldKeyAtOnce(t *testing.T) {
	_ = memVault(t)
	ag, h, box, m, _, _ := harnessPartitionG(t)
	codexIn(t, m)
	auth := filepath.Join(box.Home, ".codex", "auth.json")
	pasteSignin(t, h, "codex", "Personal", "sk-proj-personal-AAAA")
	work := pasteSignin(t, h, "codex", "Work", "sk-proj-company-BBBB")
	run := askWith(t, h, box, "codex", "whoami")
	hAnswered(t, ag, run.ID, "account: key …AAAA")
	writeCodexAuth(t, auth, "sk-proj-personal-AAAA") // as codex wrote it: a removal that failed
	before, _ := ag.db.harnessSession(run.ID)
	pick(t, ag, h, run, work, true)
	hwait(t, "Personal's key gone from auth.json at the switch", func() bool { return fileGone(auth) })
	if hs, _ := ag.db.harnessSession(run.ID); hs.Gen != before.Gen || hsRunning(hs.State) || hs.Scrub != "" {
		t.Fatalf("the switch: gen %d → %d, state %s, scrub %q", before.Gen, hs.Gen, hs.State, hs.Scrub)
	}
	// back to Personal: Work's key, left the same way, goes at that switch too
	tell(t, h, run, "whoami now")
	hAnswered(t, ag, run.ID, "account: key …BBBB")
	writeCodexAuth(t, auth, "sk-proj-company-BBBB")
	pick(t, ag, h, run, "sandbox", true)
	hwait(t, "Work's key gone at the switch to the sandbox's own", func() bool { return fileGone(auth) })
	// a file that holds a key not hers (codex signed in on its own) stays
	writeCodexAuth(t, auth, "sk-proj-own-CCCC")
	tell(t, h, run, "whoami again")
	hAnswered(t, ag, run.ID, "account: key …CCCC")
	pick(t, ag, h, run, work, true)
	if fileGone(auth) {
		t.Fatal("the switch removed codex's own sign-in")
	}
}

// Only the conversation's own person switches it, as themself: the owner
// token, cron, another person, a manager of the tile, an admin viewing as
// her, another tile, her workspace agent and her preview are each refused —
// with the same answer whatever sign-in they name, so none learns whether
// it exists — and the pick stays as it was.
func TestSwitchPersonOnly(t *testing.T) {
	_ = memVault(t)
	ag, h, box, _, _, _ := harnessPartitionG(t, "--require-login")
	pasteSignin(t, h, "fake", "Personal", "sk-ant-oat01-who-AAAA")
	work := pasteSignin(t, h, "fake", "Work", "sk-ant-oat01-who-BBBB")
	run := askIn(t, h, box, "whoami")
	hAnswered(t, ag, run.ID, "account: token …AAAA")
	path := fmt.Sprintf("/runs/%d/harness/signin", run.ID)
	part := map[string]string{"X-XBin-Partition": "user:alice", "X-XBin-Partition-Id": "u-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	with := func(m map[string]string) map[string]string {
		out := map[string]string{}
		for k, v := range part {
			out[k] = v
		}
		for k, v := range m {
			out[k] = v
		}
		return out
	}
	frame := func(user, level string) map[string]string {
		return with(map[string]string{"X-XBin-From": "apps/agent", "X-XBin-Role": "admin", "X-XBin-User": user, "X-XBin-User-Level": level})
	}
	callers := map[string]map[string]string{
		"the owner token": {"X-XBin-From": "owner"},
		"cron":            {"X-XBin-From": "xbin/cron"},
		"bob":             frame("bob", "read"),
		"a manager":       frame("mgr", "write"),
		"view-as":         with(map[string]string{"X-XBin-From": "apps/agent", "X-XBin-Role": "admin", "X-XBin-User": "alice", "X-XBin-User-Level": "read", "X-XBin-Viewed-By": "mgr"}),
		"another tile":    with(map[string]string{"X-XBin-From": "apps/other", "X-XBin-Role": "admin"}),
		"her workspace agent": with(map[string]string{"X-XBin-From": "user:alice", "X-XBin-Role": "writer", "X-XBin-User": "alice",
			"X-XBin-User-Level": "write", "X-XBin-Agent": "xbin/wsagent"}),
		"her preview": with(map[string]string{"X-XBin-From": "apps/agent", "X-XBin-Role": "reader", "X-XBin-User": "alice", "X-XBin-User-Level": "read", "X-XBin-Preview": "1"}),
	}
	for name, hdr := range callers {
		var first string
		for i, s := range []string{work, "nope", "sandbox"} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, as("PUT", path, mustJSON(map[string]any{"signin": s}), hdr))
			got := fmt.Sprintf("%d %s", w.Code, w.Body.String())
			if w.Code < 400 || strings.Contains(got, "Work") || strings.Contains(got, work) || strings.Contains(got, "Personal") {
				t.Errorf("%s naming %q: %s", name, s, got)
			}
			if i == 0 {
				first = got
			} else if got != first {
				t.Errorf("%s: the answer depends on the sign-in named: %q vs %q", name, first, got)
			}
		}
	}
	if pk, _ := signinOf(t, h, run)["pick"].(string); pk != "default" {
		t.Fatalf("a refused caller changed the pick: %q", pk)
	}
	if n := notesOf(t, ag.db, run.ID); strings.Contains(n, "switched to") {
		t.Fatalf("a refused caller switched: %s", n)
	}
}

// A switch is this conversation's alone: the person's default stays, and
// another conversation on the same sign-in goes on in the same adapter. The
// log says who switched which conversation from what to what — ids and
// names, never a secret.
func TestSwitchOnlyThisConversation(t *testing.T) {
	_ = memVault(t)
	logs := captureLog(t)
	ag, h, box, _, _, _ := harnessPartitionG(t, "--require-login", "--persist")
	personal := pasteSignin(t, h, "fake", "Personal", "sk-ant-oat01-mine-SECRETAAAA")
	work := pasteSignin(t, h, "fake", "Work", "sk-ant-oat01-company-SECRETBBBB")
	other := mkSandbox(t, "apps/cs", "alice", sbxCreate{Name: "other", Egress: "internet"})
	a := askIn(t, h, box, "whoami")
	b := askIn(t, h, other, "whoami")
	hAnswered(t, ag, a.ID, "account: token …AAAA")
	hAnswered(t, ag, b.ID, "account: token …AAAA")
	bBefore, _ := ag.db.harnessSession(b.ID)
	pick(t, ag, h, a, work, true)
	tell(t, h, a, "whoami now")
	hAnswered(t, ag, a.ID, "account: token …BBBB")
	if hs, _ := ag.db.harnessSession(b.ID); hs.Gen != bBefore.Gen || !hsRunning(hs.State) || hs.ExecID != bBefore.ExecID || hs.Cred != personal {
		t.Fatalf("the other conversation was touched: %+v (before gen %d exec %s)", hs, bBefore.Gen, bBefore.ExecID)
	}
	if def := currentDefault("alice", "fake"); def != personal {
		t.Fatalf("the default moved: %q", def)
	}
	tell(t, h, b, "whoami again")
	hAnswered(t, ag, b.ID, "account: token …AAAA")
	line := fmt.Sprintf("run #%d: alice switched its sign-in from Personal (%s) to Work (%s)", a.ID, personal, work)
	if l := logs.String(); !strings.Contains(l, line) || strings.Contains(l, "SECRET") {
		t.Fatalf("the audit line %q in:\n%s", line, l)
	}
}

// A turn at work: the switch is refused, as every sign-in change is while
// a turn runs (409, the pick as it was); once the turn is over it goes.
func TestSwitchAtWork(t *testing.T) {
	_ = memVault(t)
	ag, h, box, _, _, _ := harnessPartitionG(t, "--require-login", "--persist")
	pasteSignin(t, h, "fake", "Personal", "sk-ant-oat01-busy-AAAA")
	work := pasteSignin(t, h, "fake", "Work", "sk-ant-oat01-busy-BBBB")
	run := askIn(t, h, box, "whoami")
	hAnswered(t, ag, run.ID, "account: token …AAAA")
	tell(t, h, run, "stall")
	hwait(t, "the turn at work", func() bool {
		r, err := ag.db.getRun(run.ID)
		hs, _ := ag.db.harnessSession(run.ID)
		return err == nil && r.Status == statusRunning && hs != nil && hs.PromptState == "sent"
	})
	path := fmt.Sprintf("/runs/%d/harness/signin", run.ID)
	if code, body := aliceCall(t, h, "PUT", path, map[string]any{"signin": work}); code != 409 || !strings.Contains(body, "at work") {
		t.Fatalf("a switch during the turn: %d %s", code, body)
	}
	if pk, _ := signinOf(t, h, run)["pick"].(string); pk != "default" {
		t.Fatalf("the refused switch changed the pick: %q", pk)
	}
	serveJSON(t, h, as("POST", fmt.Sprintf("/runs/%d/interrupt", run.ID), `{}`, alicesFrame("read")), 200, nil)
	hwait(t, "the turn over", turnOver(ag, run.ID))
	pick(t, ag, h, run, work, true)
	tell(t, h, run, "whoami now")
	hAnswered(t, ag, run.ID, "account: token …BBBB")
}
