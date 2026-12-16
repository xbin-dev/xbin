package term

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/signins"
	"github.com/xbin-dev/xbin/internal/users"
)

// The rule's amendment for sub-agents (subsignin.go), every combination of
// its facts: the person's switch, their choice for the harness, a saved
// sign-in that would serve, who opened the parent, signinJudge's answer,
// and whether the connector can serve — each with the outcome and the
// reason it states. The oracle below is the rule in its plainest words;
// the table is written out as the test runs (-v).
func TestSubSigninDecisionTable(t *testing.T) {
	const (
		parentWhy = "your workspace agent started the session that starts it"
		judgeWhy  = "apps/x isn't only yours — bob can change it — and you haven't said you trust its source"
		connWhy   = "this workspace has no LLM connector configured"
	)
	var table strings.Builder
	n := 0
	for _, on := range []bool{false, true} {
		for _, choice := range []string{SubUseConnector, SubUseSignin} {
			for _, saved := range []bool{false, true} {
				for _, pw := range []string{"", parentWhy} {
					for _, jw := range []string{"", judgeWhy} {
						for _, cw := range []string{"", connWhy} {
							in := subSigninIn{Harness: "Claude Code", On: on, Choice: choice, Saved: saved, ParentWhy: pw, JudgeWhy: jw, ConnectorWhy: cw}
							got := decideSubSignin(in)
							n++
							// the oracle
							wantUse, wantWhy := "", ""
							carries := choice == SubUseSignin && saved && pw == "" && jw == ""
							reason := ""
							if choice == SubUseSignin {
								switch {
								case !saved:
									reason = "you have no saved Claude Code sign-in"
								case pw != "":
									reason = pw
								case jw != "":
									reason = jw
								}
							}
							switch {
							case !on:
								wantUse, wantWhy = SubRefused, "switched off"
							case carries:
								wantUse = SubUseSignin
							case cw == "":
								wantUse, wantWhy = SubUseConnector, reason
							default:
								wantUse, wantWhy = SubRefused, cw
							}
							if got.Use != wantUse {
								t.Errorf("%+v: %s, want %s (%q)", in, got.Use, wantUse, got.Why)
							}
							switch {
							case wantUse == SubUseSignin && got.Why != "":
								t.Errorf("%+v: carries, and says why not: %q", in, got.Why)
							case wantUse == SubUseConnector && reason == "" && got.Why != "":
								t.Errorf("%+v: the workspace's models as chosen, with a why: %q", in, got.Why)
							case !strings.Contains(got.Why, wantWhy):
								t.Errorf("%+v: why %q, want it to say %q", in, got.Why, wantWhy)
							}
							if wantUse == SubRefused && on {
								if reason != "" && !strings.Contains(got.Why, reason) {
									t.Errorf("%+v: the refusal %q doesn't say why the sign-in isn't used (%q)", in, got.Why, reason)
								}
								if !strings.Contains(got.Why, "Settings, Coding agents") && !strings.Contains(got.Why, "start another coding agent") {
									t.Errorf("%+v: the refusal %q doesn't say what the person can change", in, got.Why)
								}
								if strings.Count(got.Why, ". ") > 1 {
									t.Errorf("%+v: more than a sentence and its remedy: %q", in, got.Why)
								}
							}
							fmt.Fprintf(&table, "on=%-5v choice=%-9s saved=%-5v parent=%-6s judge=%-6s connector=%-6s → %-9s %s\n", on, choice, saved,
								okWord(pw), okWord(jw), okWord(cw), got.Use, got.Why)
						}
					}
				}
			}
		}
	}
	if n != 64 {
		t.Fatalf("%d combinations", n)
	}
	t.Log("\n" + table.String())
	if dir := os.Getenv("XBIN_SUB_TABLE_OUT"); dir != "" {
		_ = os.WriteFile(filepath.Join(dir, "subsignin-table.txt"), []byte(table.String()), 0o644)
	}
}

func okWord(why string) string {
	if why == "" {
		return "ok"
	}
	return "no"
}

// (2): who opened the parent. Only the person's own signed-in session, app
// or device passes — never their workspace agent, a schedule, view-as, a
// preview, a terminal's token, the root token, a tile's credentials.
func TestSubParentWhy(t *testing.T) {
	alice := &users.User{ID: "alice"}
	person := func(via string) auth.Principal { return auth.Principal{UserID: "alice", Via: via, User: alice} }
	for _, c := range []struct {
		name   string
		s      *Session
		passes bool
		says   string
	}{
		{"her browser session", &Session{target: sessionTarget{opener: person("session")}}, true, ""},
		{"her app's device session", &Session{target: sessionTarget{opener: person("device")}}, true, ""},
		{"her app's session", &Session{target: sessionTarget{opener: person("app")}}, true, ""},
		{"her workspace agent", &Session{origin: "xbin/wsagent", target: sessionTarget{opener: auth.Principal{UserID: "alice", Via: "delegate", Agent: "xbin/wsagent", User: alice}}}, false, "workspace agent"},
		{"her workspace agent's start, restarted by her", &Session{origin: "xbin/wsagent", target: sessionTarget{opener: person("session")}}, false, "workspace agent"},
		{"an admin viewing as her", &Session{target: sessionTarget{opener: auth.Principal{UserID: "alice", Via: "session", User: alice, Impersonator: "root"}}}, false, "wasn't opened by you"},
		{"a preview of her", &Session{target: sessionTarget{opener: auth.Principal{UserID: "alice", Via: "session", User: alice, Impersonator: auth.PreviewViewer}}}, false, "wasn't opened by you"},
		{"bx agent run in her terminal", &Session{byToken: "ref1", target: sessionTarget{opener: auth.Principal{UserID: "alice", Via: "terminal", Component: "apps/x", TermRef: "ref1"}}}, false, "terminal"},
		{"the root token", &Session{target: sessionTarget{opener: auth.Principal{Owner: true}}}, false, "wasn't opened by you"},
		{"a scheduled run (cron)", &Session{target: sessionTarget{opener: auth.Principal{UserID: "alice", Via: "cron"}}}, false, "wasn't opened by you"},
		{"a run with nobody connected, under another word", &Session{target: sessionTarget{opener: person("schedule")}}, false, "your own signed-in session"},
		{"a tile's frame", &Session{target: sessionTarget{opener: auth.Principal{UserID: "alice", Via: "frame", Component: "apps/x"}}}, false, "wasn't opened by you"},
		{"a tile's backend", &Session{target: sessionTarget{opener: auth.Principal{Via: "instance", Component: "apps/x"}}}, false, "wasn't opened by you"},
	} {
		why := subParentWhy(c.s)
		if (why == "") != c.passes || !strings.Contains(why, c.says) {
			t.Errorf("%s: %q", c.name, why)
		}
	}
}

// subSigninFacts on a workspace that keeps sign-ins (a development one, as
// signinRig is): the facts it gathers for a child of a parent session, and
// the decision they come to — a parent the person opened on their own tile
// carries; one their workspace agent started, or an admin viewing as them,
// never does, whatever else holds; signinJudge's every refusal moves the
// child to the connector, or refuses it where the connector can't serve.
func TestSubSigninFacts(t *testing.T) {
	r, f, others := signinRig(t, "--require-login")
	m := r.m
	f.put("alice", "fake", "Personal", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, fakeSavedToken)
	prov, _ := agent.Lookup("fake")
	alice := termAdmin("alice")
	parent := func(op auth.Principal, origin string) *Session {
		return &Session{ID: "p1", Cwd: "apps/x", tile: "apps/x", homeKey: "alice", origin: origin, Net: NetInternet, target: sessionTarget{opener: op}}
	}
	own := parent(alice, "")
	byAgent := parent(auth.Principal{UserID: "alice", Via: "delegate", Agent: "xbin/wsagent", User: alice.User}, "xbin/wsagent")
	viewAs := parent(auth.Principal{UserID: "alice", Via: "session", User: alice.User, Impersonator: "root"}, "")
	decide := func(p *Session, choice string) (subSigninIn, subSigninOut) {
		in := m.subSigninFacts(p, prov, true, choice)
		return in, decideSubSignin(in)
	}

	// no connector configured: a child that can't carry the sign-in is refused
	if in, out := decide(own, SubUseSignin); out.Use != SubUseSignin || !in.Saved || in.ParentWhy != "" || in.JudgeWhy != "" {
		t.Fatalf("her own session on her own tile: %+v → %+v", in, out)
	}
	for name, p := range map[string]*Session{"her workspace agent's": byAgent, "viewed as her": viewAs} {
		in, out := decide(p, SubUseSignin)
		if out.Use != SubRefused || in.ParentWhy == "" || !strings.Contains(out.Why, in.ParentWhy) || !strings.Contains(out.Why, "Open xbin Agent yourself") {
			t.Fatalf("a parent %s: %+v → %+v", name, in, out)
		}
	}
	if in, out := decide(own, SubUseConnector); out.Use != SubRefused || in.Saved || !strings.Contains(out.Why, "you chose the workspace's models") {
		t.Fatalf("the workspace's models chosen, none connected: %+v → %+v (nothing of the sign-in looked up: saved %v)", in, out, in.Saved)
	}
	// someone else can change the tile: signinJudge asks for her trust first
	*others = []string{"bob"}
	if in, out := decide(own, SubUseSignin); out.Use != SubRefused || !strings.Contains(in.JudgeWhy, "trust") || !strings.Contains(out.Why, "Say you trust this tile's source") {
		t.Fatalf("a tile bob can change: %+v → %+v", in, out)
	}
	src, _ := m.SigninSource("alice", "apps/x")
	f.trust(t, "alice", src)
	if _, out := decide(own, SubUseSignin); out.Use != SubUseSignin {
		t.Fatalf("trusted: %+v", out)
	}

	// with a connector that serves the harness: what can't carry runs on it, saying why
	m.LLM = newFakeLLM()
	for name, p := range map[string]*Session{"her workspace agent's": byAgent, "viewed as her": viewAs} {
		if in, out := decide(p, SubUseSignin); out.Use != SubUseConnector || out.Why != in.ParentWhy {
			t.Fatalf("a parent %s, the connector serving: %+v → %+v", name, in, out)
		}
	}
	if _, out := decide(own, SubUseConnector); out.Use != SubUseConnector || out.Why != "" {
		t.Fatalf("the workspace's models chosen: %+v", out)
	}
	// the connector alone may serve (a models rule, the workspace's connector-only): signinJudge says so
	m.Credentials = policy("connector-only", "Finance allows private models only", nil)
	if in, out := decide(own, SubUseSignin); out.Use != SubUseConnector || !strings.Contains(in.JudgeWhy, "LLM connector only") {
		t.Fatalf("connector-only: %+v → %+v", in, out)
	}
	m.Credentials = nil
	// sandboxes off, outside a development workspace
	m.SigninDev = false
	if in, out := decide(own, SubUseSignin); out.Use != SubUseConnector || !strings.Contains(in.JudgeWhy, "without sandboxes") {
		t.Fatalf("no sandboxes: %+v → %+v", in, out)
	}
	m.SigninDev = true
	// saved sign-ins switched off for the workspace
	var off atomic.Bool // (the first look that finds it off starts a sweep, which reads the switch too)
	m.SigninsOff = off.Load
	off.Store(true)
	if in, out := decide(own, SubUseSignin); out.Use != SubUseConnector || !strings.Contains(in.JudgeWhy, "switched off") {
		t.Fatalf("sign-ins off: %+v → %+v", in, out)
	}
	off.Store(false)
	// a refused or expired sign-in serves no session: not "saved"
	f.set(func() { f.by["alice\x00fake"].RefusedAt = 1 })
	if in, out := decide(own, SubUseSignin); in.Saved || out.Use != SubUseConnector || !strings.Contains(out.Why, "no saved") {
		t.Fatalf("a refused sign-in: %+v → %+v", in, out)
	}
	f.set(func() { f.by["alice\x00fake"].RefusedAt = 0 })
	if _, out := decide(own, SubUseSignin); out.Use != SubUseSignin {
		t.Fatalf("back: %+v", out)
	}
}

// The scrub: what a child's result hands its parent never holds the exact
// value of the child's credential — the answer, the error — whatever the
// transcript's own masking missed.
func TestSubScrub(t *testing.T) {
	secret := "sk-ant-oat01-SCRUB-THIS-VALUE-0042"
	if got := scrubbed("a "+secret+" b "+secret, []byte(secret)); got != "a "+signinMask+" b "+signinMask {
		t.Fatalf("scrubbed: %q", got)
	}
	if got := scrubbed("nothing here", nil); got != "nothing here" {
		t.Fatalf("no secret: %q", got)
	}
	child := &Session{ID: "c1", agent: &agentState{log: agent.NewLog(0, 0)}}
	child.agent.sub = &subNode{scrub: []byte(secret), state: SubWorking}
	w := &subWatch{child: child, turnText: []byte("thinking " + secret), last: []byte("the key is " + secret + ", done")}
	r := w.result(1, "error", "it printed "+secret, 0)
	for _, s := range []string{r.Answer, r.Error} {
		if strings.Contains(s, secret) || !strings.Contains(s, signinMask) {
			t.Fatalf("a result held the secret: %+v", r)
		}
	}
	if r.Answer != "the key is "+signinMask+", done" || r.FilesKnown || !strings.Contains(r.FilesWhy, "isn't a git repository") {
		t.Fatalf("the result: %+v", r)
	}
	// the answer is the text after the last call, else the turn's; capped
	w = &subWatch{child: child, turnText: []byte(strings.Repeat("x", subAnswerMax+10))}
	if r := w.result(2, "end_turn", "", 0); !r.Cut || len(r.Answer) != subAnswerMax {
		t.Fatalf("a long answer: cut %v, %d bytes", r.Cut, len(r.Answer))
	}
}
