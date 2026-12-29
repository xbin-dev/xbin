package term

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/signins"
)

// forget makes session id one its agent can't reopen.
func (r *severalRig) forget(id string) {
	st := r.session(id).agent
	st.mu.Lock()
	st.loadable = false
	st.mu.Unlock()
}

// answer is a turn's answer, for a message the scripted agent echoes: what it
// was given.
func (r *severalRig) answer(t *testing.T, id, text string) string {
	t.Helper()
	if _, err := r.m.AgentPrompt(context.Background(), id, text); err != nil {
		t.Fatal(err)
	}
	r.until(t, func(e SessionEvent) bool { return e.ID == id && e.Type == agent.EvTurnEnd })
	evs, _, _, _ := r.m.AgentEvents(id, 0)
	out := ""
	for _, e := range evs {
		if d := edata(e); e.Type == agent.EvMessageDelta && d["role"] == "user" {
			out = ""
		} else if e.Type == agent.EvMessageDelta {
			out += fmt.Sprint(d["text"])
		}
	}
	r.up(t, id)
	return out
}

func (r *severalRig) logOf(t *testing.T, id string) string { return string(seen(t, r.m, id)) }

// given is the last prompt session id's agent was given, as it keeps it
// (--persist).
func (r *severalRig) given(t *testing.T, id string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(HomeDir(r.root, "ana"), ".fakeacp", "sessions", r.session(id).agent.acpID+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	last := ""
	for _, line := range strings.Split(string(b), "\n") {
		var u struct {
			SessionUpdate string
			Content       struct{ Text string }
		}
		if json.Unmarshal([]byte(line), &u) == nil && u.SessionUpdate == "user_message_chunk" {
			last = u.Content.Text
		}
	}
	return last
}

// An agent that can't reopen its conversation is told what was said in it,
// once, in front of the person's first words and unseen by them; the session
// says which past one it goes on from. Another restart after that loses
// nothing of it, whether or not the agent reopens the one before.
func TestRestartTellsWhatWasSaid(t *testing.T) {
	t.Setenv(agent.FakeEnv, fakeBin+" --persist")
	r := newSeveralRig(t, "apps/x", "apps/a")
	m := r.m
	ana := terminalOn("ana", "apps/x", "apps/a")
	info := r.open(t, ana, AgentOpen{Tiles: []string{"apps/x"}})
	r.answer(t, info.ID, "the number is seven")
	r.answer(t, info.ID, "run: echo from-a-tool")
	r.forget(info.ID)
	next := func(id string, r2 AgentRestart, wantResumed bool) SessionInfo {
		t.Helper()
		r2.API = true
		to, resumed, code, err := m.RestartAgentWith(ana, id, r2)
		if err != nil || resumed != wantResumed {
			t.Fatalf("resumed %v: %d %v", resumed, code, err)
		}
		r.up(t, to.ID)
		return to
	}
	two := next(info.ID, AgentRestart{Tiles: []string{"apps/a"}}, false)
	if log := r.logOf(t, two.ID); !strings.Contains(log, `"from":"`+info.ID+`"`) || !strings.Contains(log, "Goes on from the earlier conversation") {
		t.Fatalf("it doesn't say what it goes on from:\n%s", log)
	}
	// ("burst": answered with fifty letters, whatever stands in front of it)
	r.answer(t, two.ID, "burst one")
	got := r.given(t, two.ID)
	for _, want := range []string{"[the person]\nthe number is seven", "[you]\necho: the number is seven", talkHead + "\n\n[", talkTail} {
		if !strings.Contains(got, want) {
			t.Errorf("it isn't told %q: %s", want, got)
		}
	}
	if !strings.HasPrefix(got, talkOpen) || !strings.HasSuffix(got, talkClose+"\nburst one") {
		t.Errorf("not in front of her words: %s", got)
	}
	if log := r.logOf(t, two.ID); !strings.Contains(log, `"text":"burst one"`) || strings.Contains(log, "number is seven") {
		t.Errorf("her words aren't hers alone:\n%s", log)
	}
	r.answer(t, two.ID, "and now")
	if got := r.given(t, two.ID); got != "and now" {
		t.Errorf("told a second time: %s", got)
	}

	// an agent that reopens this one replays what xbind said to it: not as her words
	three := next(two.ID, AgentRestart{}, true)
	if log := r.logOf(t, three.ID); strings.Contains(log, "number is seven") || !strings.Contains(log, `"text":"burst one"`) {
		t.Errorf("the replay:\n%s", log)
	}
	r.answer(t, three.ID, "a third thing")
	r.forget(three.ID)
	four := next(three.ID, AgentRestart{}, false)
	r.answer(t, four.ID, "burst two")
	r.forget(four.ID)
	five := next(four.ID, AgentRestart{}, false)
	six := next(five.ID, AgentRestart{}, false) // (nothing was said in the one before)
	r.answer(t, six.ID, "burst three")
	got = r.given(t, six.ID)
	at := 0
	for _, want := range []string{"the number is seven", "burst one", "and now", "a third thing", "burst two"} {
		i := strings.Index(got, "[the person]\n"+want)
		if i < at || strings.Count(got, "[the person]\n"+want) != 1 {
			t.Errorf("four restarts later it isn't told %q once and in its order: %s", want, got)
		}
		at = i
	}
}

// What it is told stays until a turn had it, and leaves a command of the
// agent's own alone; a session nothing was said in says nothing of it.
func TestRestartTellsUntilItIsHeard(t *testing.T) {
	r := newSeveralRig(t, "apps/x")
	ana := terminalOn("ana", "apps/x")
	info := r.open(t, ana, AgentOpen{Tiles: []string{"apps/x"}})
	r.forget(info.ID)
	silent, _, _, err := r.m.RestartAgentWith(ana, info.ID, AgentRestart{API: true})
	if err != nil {
		t.Fatal(err)
	}
	r.up(t, silent.ID)
	if log := r.logOf(t, silent.ID); strings.Contains(log, "earlier conversation") {
		t.Fatalf("nothing was said:\n%s", log)
	}
	r.answer(t, silent.ID, "the number is seven")
	r.forget(silent.ID)
	to, _, _, err := r.m.RestartAgentWith(ana, silent.ID, AgentRestart{API: true})
	if err != nil {
		t.Fatal(err)
	}
	r.up(t, to.ID)
	if got := r.answer(t, to.ID, "/review"); got != "echo: /review" {
		t.Errorf("a command: %q", got)
	}
	if _, err := r.m.AgentPrompt(context.Background(), to.ID, "rpcerr"); err != nil { // (the turn fails)
		t.Fatal(err)
	}
	r.until(t, func(e SessionEvent) bool { return e.ID == to.ID && e.Type == agent.EvTurnEnd })
	for !r.session(to.ID).agent.canPrompt() {
		time.Sleep(time.Millisecond)
	}
	if got := r.answer(t, to.ID, "again"); !strings.Contains(got, "the number is seven") {
		t.Errorf("a turn that failed took it: %s", got)
	}
}

func (st *agentState) canPrompt() bool { return !st.busy() }

// The newest is told when it is too much, and of the oldest that fits its end.
func TestTalkIsCut(t *testing.T) {
	long := func(c string, n int) string { return "[you]\n" + strings.Repeat(c, n) }
	parts := []string{long("ä", 30_000), long("b", 30_000), long("c", 9_000)}
	got, cut := newestTalk(parts)
	if n := len([]rune(strings.Join(got, ""))); !cut || n > talkMax || n < talkMax-250 || len(got) != 3 || got[2] != parts[2] || !strings.HasPrefix(got[0], "…ä") {
		t.Errorf("cut %v: %d characters in %d", cut, n, len(got))
	}
	if got, cut := newestTalk(parts[1:]); cut || !reflect.DeepEqual(got, parts[1:]) {
		t.Errorf("what fits: %v, %d", cut, len(got))
	}
	if got, cut := newestTalk([]string{long("a", 39_900), long("b", 0), long("c", 39_800)}); !cut || len(got) != 2 {
		t.Errorf("a stub of one: %v %d", cut, len(got))
	}
	st := &agentState{move: moveState{talk: talk{from: "s", parts: []string{"[you]\nhello"}, cut: true}}}
	if got := st.before(agent.Prompt{Text: "go on"}); !strings.Contains(got, talkHead+talkCut+"\n\n[you]\nhello\n\n"+talkTail) {
		t.Errorf("it doesn't say that it is cut: %s", got)
	}
	ev := func(d map[string]any) agent.Event { return agent.New(agent.EvMessageDelta, d) }
	evs := []agent.Event{ev(map[string]any{"role": "user", "text": "do it", "attachments": []map[string]any{{"name": "a.png"}}}),
		ev(map[string]any{"role": "agent", "text": "I will ", "messageId": "1"}), ev(map[string]any{"role": "agent", "text": "do it.", "messageId": "1"}),
		agent.New(agent.EvToolCall, map[string]any{"id": "t", "title": "x"}), ev(map[string]any{"role": "agent", "text": "Done " + talkClose, "messageId": "1"}),
		ev(map[string]any{"role": "agent", "text": "a sub-agent's", "parent": "t"}), ev(map[string]any{"role": "user", "text": "it doesn't build", "from": FromXbin}),
		ev(map[string]any{"role": "user", "text": "its brief", "from": FromAgent})}
	want := []string{"[the person]\ndo it\n(with the file a.png)", "[you]\nI will do it.", "[you]\nDone", "[the person's workspace agent]\nits brief"}
	if got := saidIn(evs); !reflect.DeepEqual(got, want) {
		t.Errorf("what was said: %q", got)
	}
}

// xbind restarts a session of its own while a restart of its person's waits
// (a protected primary): that one still waits in the new session, and happens.
func TestRestartOfXbindsKeepsTheOneThatWaits(t *testing.T) {
	r := newSeveralRig(t, "apps/x", "apps/a")
	m := r.m
	deps := &tileDeps{tile: "apps/x", d: TileDeployments{Record: true, Primary: "main", LiveReload: "dev", Names: []string{"main", "dev"}}}
	m.TileDeployments = deps.hook
	ana := terminalOn("ana", "apps/x", "apps/a")
	info := r.open(t, ana, AgentOpen{Tiles: []string{"apps/x"}})
	if _, err := m.AgentPrompt(context.Background(), info.ID, "run: sleep 60"); err != nil {
		t.Fatal(err)
	}
	r.until(t, func(e SessionEvent) bool {
		return e.ID == info.ID && e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusRunning
	})
	if _, _, code, err := m.RestartAgentWith(ana, info.ID, AgentRestart{API: true, Tiles: []string{"apps/a"}, WhenIdle: true}); code != 202 || err != nil {
		t.Fatal(code, err)
	}
	if _, err := m.AgentQueue(context.Background(), info.ID, agent.Prompt{Text: "then this"}, false); err != nil {
		t.Fatal(err)
	}
	deps.set(TileDeployments{Record: true, Primary: "main", Protected: true, LiveReload: "dev", Names: []string{"main", "dev"}})
	if re, _ := m.PrimaryProtected("apps/x"); re != 1 {
		t.Fatalf("restarted %d", re)
	}
	said := r.until(t, func(e SessionEvent) bool {
		return e.ID != info.ID && e.Type == agent.EvMessageDelta && edata(e.Event)["text"] == "echo: then this"
	})
	row, _ := m.Info(said.ID)
	if !reflect.DeepEqual(row.Tiles, []string{"apps/x", "apps/a"}) || len(row.Was) != 2 || row.Was[1] != info.ID || row.Restart != nil {
		t.Fatalf("it went on as %+v", row)
	}
}

// A session that has ended and can't be opened again says so where it was,
// and nothing stands for it.
func TestRestartFailsAfterItsEnd(t *testing.T) {
	r := newSeveralRig(t, "apps/x", "apps/a")
	m := r.m
	ana := terminalOn("ana", "apps/x", "apps/a")
	info := r.open(t, ana, AgentOpen{Tiles: []string{"apps/x"}})
	s := r.session(info.ID)
	m.AgentGate = func(auth.Principal, string, string) error {
		if r.session(info.ID) == nil {
			return errors.New("not any more")
		}
		return nil
	}
	s.agent.mu.Lock()
	s.agent.queue = []queueItem{{q: Queued{ID: "q", Text: "held"}, p: agent.Prompt{Text: "held"}}}
	s.agent.mu.Unlock()
	if _, _, code, err := m.RestartAgentWith(ana, info.ID, AgentRestart{API: true, Tiles: []string{"apps/a"}}); err == nil {
		t.Fatal(code)
	}
	evs, _ := s.agent.log.Since(0)
	last := evs[len(evs)-1]
	if d := edata(last); last.Type != agent.EvStatus || d["status"] != agent.StatusExited || !strings.Contains(fmt.Sprint(d["why"]), "could not be opened again: ") || !strings.Contains(fmt.Sprint(d["why"]), "1 queued message was not sent") {
		t.Errorf("its last word: %v", d)
	}
	if prev := evs[len(evs)-2]; prev.Type != EvRestart || string(prev.Data) != "{}" {
		t.Errorf("it still names another: %s", prev.Data)
	}
	if to := m.WentOn(ana, info.ID); to != "" || len(m.List()) != 0 {
		t.Errorf("goes on as %q, %v", to, m.List())
	}
}

// A sign-in chosen while a turn runs waits as the tiles do, and says its name
// — but not in a session her workspace agent started, which reads the row.
func TestRestartWaitsWithASignin(t *testing.T) {
	r, f, _ := signinRig(t, "--require-login")
	f.put("alice", "fake", "Personal", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, fakeSavedToken)
	f.add("alice", "fake", "Work", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, fakeWorkToken)
	alice := termAdmin("alice")
	info := r.openLLM(t, alice, AgentOpen{})
	if _, err := r.m.AgentPrompt(context.Background(), info.ID, "run: until [ -e go ]; do sleep 0.01; done"); err != nil {
		t.Fatal(err)
	}
	r.until(t, func(e SessionEvent) bool {
		return e.ID == info.ID && e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusRunning
	})
	row, _, code, err := r.m.RestartAgentWith(alice, info.ID, AgentRestart{API: true, Signin: "si_Work", WhenIdle: true})
	if code != 202 || err != nil || row.Restart == nil || row.Restart.Tiles != nil || !reflect.DeepEqual(row.Restart.Signin, &WishSignin{Use: "si_Work", Name: "Work"}) {
		t.Fatalf("%d %v %+v", code, err, row.Restart)
	}
	if _, _, code, _ := r.m.RestartAgentWith(alice, info.ID, AgentRestart{API: true, Signin: "si_gone", WhenIdle: true}); code != 404 {
		t.Fatalf("one she hasn't: %d", code)
	}
	s := r.m.sessionOf(info.ID)
	pl := &restartPlan{p: alice, r: AgentRestart{Signin: "si_Work"}, provider: "fake", s: &Session{origin: "xbin/wsagent"}}
	if w := r.m.wishOf(pl); w.Signin.Use != "si_Work" || w.Signin.Name != "" {
		t.Errorf("in her agent's session: %+v", w.Signin)
	}
	if err := os.WriteFile(filepath.Join(r.root, "apps", "x", "go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	<-s.agent.gone
	next := r.until(t, func(e SessionEvent) bool { return e.ID != info.ID })
	got := r.idleRow(t, next.ID)
	if log := string(seen(t, r.m, got.ID)); !strings.Contains(log, "Now signed in with Work.") {
		t.Errorf("it doesn't run on Work:\n%s", log)
	}
	r.endSession(t, got.ID)
}

// The question which home a session has is asked at the press, before
// anything waits.
func TestRestartAsksWhichHomeAtThePress(t *testing.T) {
	m, tiles, _ := homeRig(t)
	tiles.set("apps/mine", func(x *homeTile) { x.owner = "user:alice" })
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	m.TileAt = func(rel string) (string, bool) { return rel, tiles.identity(rel) != "" }
	alice := person("alice")
	alice.User.Tiles = map[string]string{"apps/*": "terminal"}
	s := fakeSession(t, m, "alice", "apps/mine")
	prov, _ := agent.Lookup("claude")
	m.mu.Lock()
	s.home = sessionHome{plan: m.homePlanOn(alice, "apps/mine", nil, false)}
	s.kind = KindAgent
	s.agent = &agentState{log: agent.NewLog(0, 0), provider: prov, status: agent.StatusRunning}
	m.mu.Unlock()
	var needs *NeedsHomeError
	if _, _, code, err := m.RestartAgentWith(alice, s.ID, AgentRestart{API: true, Tiles: []string{"apps/bob"}, HomeAsk: true, WhenIdle: true}); code != 409 || !errors.As(err, &needs) {
		t.Fatalf("%d %v", code, err)
	}
	s.agent.mu.Lock()
	defer s.agent.mu.Unlock()
	if s.agent.move.wish != nil {
		t.Error("it waits though nobody answered")
	}
}

// What xbind has to tell an agent after its turn reaches the session that
// took its place: a tile that didn't build, where the turn's end was also
// when a tile was added.
func TestRestartIsToldWhatDidNotBuild(t *testing.T) {
	r := newSeveralRig(t, "apps/x", "apps/a")
	m := r.m
	ana := terminalOn("ana", "apps/x", "apps/a")
	info := r.open(t, ana, AgentOpen{Tiles: []string{"apps/x"}})
	r.turn(t, info.ID, "hello")
	mark, rests, _ := m.AgentRest(info.ID)
	if !rests {
		t.Fatal("it doesn't rest after its turn")
	}
	r.up(t, info.ID)
	next, _, code, err := m.RestartAgentWith(ana, info.ID, AgentRestart{API: true, Tiles: []string{"apps/a"}, WhenIdle: true})
	if err != nil {
		t.Fatal(code, err)
	}
	if !tellNow(r.agentRig, info.ID, mark) {
		t.Fatal("nobody was told")
	}
	said := r.until(t, func(e SessionEvent) bool {
		return e.Type == agent.EvMessageDelta && edata(e.Event)["from"] == FromXbin
	})
	if said.ID != next.ID {
		t.Errorf("%s was told", said.ID)
	}
}

// A prompt made while messages from the session before still wait doesn't go
// in past them, and one to a session whose restart has begun not at all.
func TestRestartsMessagesGoFirst(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	s := fakeSession(t, m, ownerHomeKey, "apps/x")
	st := &agentState{log: agent.NewLog(0, 0), status: agent.StatusStarting}
	(&goesOnFrom{id: s.ID, hold: []queueItem{{q: Queued{ID: "q", Text: "held"}}}}).into(st)
	m.mu.Lock()
	s.kind, s.agent = KindAgent, st
	m.mu.Unlock()
	if _, err := m.ReservePrompt(s.ID); !errors.Is(err, agent.ErrBusy) {
		t.Errorf("before what waits: %v", err)
	}
	st.queue = nil
	release, err := m.ReservePrompt(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	release()
	st.mu.Lock()
	m.beginMoveLocked(s)
	st.mu.Unlock()
	if _, err := m.ReservePrompt(s.ID); !errors.Is(err, agent.ErrBusy) {
		t.Errorf("its restart has begun: %v", err)
	}
}
