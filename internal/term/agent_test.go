package term

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/users"
)

// The agent session end to end, non-isolated: the real `bx __agent-host`
// as a plain child, the scripted ACP agent (hack/fakeacp) as its child —
// both built once here.
var (
	fakeBin, bxBin string
	buildErr       error
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "xbin-agent-test-*")
	if err != nil {
		panic(err)
	}
	repo, _ := filepath.Abs("../..")
	fakeBin, bxBin = filepath.Join(dir, "fakeacp"), filepath.Join(dir, "bx")
	for _, b := range [][2]string{{fakeBin, "./hack/fakeacp"}, {bxBin, "./cmd/bx"}} {
		build := exec.Command("go", "build", "-o", b[0], b[1])
		build.Dir = repo
		if out, err := build.CombinedOutput(); err != nil {
			buildErr = errors.New("build " + b[1] + ": " + string(out))
			break
		}
	}
	os.Setenv(agent.FakeEnv, fakeBin)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type agentRig struct {
	m      *Manager
	root   string
	tmp    string // TMPDIR for the daemon and its children: what a session leaves behind shows here
	events chan SessionEvent
	change chan string
	status chan StatusChange // OnStatus (agentstatus.go)
}

func newAgentRig(t *testing.T) *agentRig {
	t.Helper()
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "apps", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	r := &agentRig{m: NewManager(root, nil), root: root, tmp: tmp, events: make(chan SessionEvent, 4096), change: make(chan string, 64), status: make(chan StatusChange, 256)}
	r.m.BxPath = bxBin
	r.m.OnEvent = func(cwd string, ev SessionEvent) { r.events <- ev }
	r.m.OnChange = func(op, homeKey, id, cwd string) { r.change <- op + ":" + id }
	r.m.OnStatus = func(cwd string, st StatusChange) {
		select {
		case r.status <- st:
		default: // a test that doesn't read them
		}
	}
	// what a test leaves running ends with it (before its directories go):
	// an agent that outlived its test is one more fake process for a later
	// test's count of them (TestAgentSessionEndToEnd) under -count
	t.Cleanup(func() { r.endAll(t) })
	return r
}

// endAll ends every session the rig's manager still has and waits for
// each agent's teardown, for its stderr's reader to end with it
// (agentstart.go readStderr), and for every sub-agent's watcher to end
// with its child (followChild) and every snapshotter's worker with its
// session: one still on its last pass read the package's subIdleEnd (or
// diffTimeout) while the next test set it.
func (r *agentRig) endAll(t *testing.T) {
	defer func() {
		deadline := time.Now().Add(10 * time.Second)
		for r.m.subWatchers.Load() != 0 {
			if time.Now().After(deadline) {
				t.Errorf("%d sub-agent watcher(s) outlived their sessions", r.m.subWatchers.Load())
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
	}()
	for _, s := range r.m.sorted() {
		var gone chan struct{}
		if s.agent != nil {
			gone = s.agent.gone
		}
		r.m.Kill(s.ID)
		if gone == nil {
			continue
		}
		select {
		case <-gone:
		case <-time.After(10 * time.Second):
			t.Errorf("session %s did not end with its test", s.ID)
		}
		select {
		case <-s.agent.exit.drained:
		case <-time.After(10 * time.Second):
			t.Errorf("session %s: its stderr's reader outlived it", s.ID)
		}
		if sn := s.agent.snap; sn != nil { // its snapshotter's worker, on the jobs left when it closed, reads diffTimeout
			select {
			case <-sn.stopped:
			case <-time.After(10 * time.Second):
				t.Errorf("session %s: its snapshotter outlived it", s.ID)
			}
		}
	}
}

// until drains live events until one satisfies pred (5 s).
func (r *agentRig) until(t *testing.T, pred func(e SessionEvent) bool) SessionEvent {
	t.Helper()
	deadline := time.After(8 * time.Second)
	for {
		select {
		case e := <-r.events:
			if pred(e) {
				return e
			}
		case <-deadline:
			t.Fatal("timed out waiting for an event")
		}
	}
}

func ofType(typ string) func(e SessionEvent) bool {
	return func(e SessionEvent) bool { return e.Type == typ }
}

func edata(e agent.Event) map[string]any {
	var m map[string]any
	_ = json.Unmarshal(e.Data, &m)
	return m
}

func TestAgentSessionEndToEnd(t *testing.T) {
	r := newAgentRig(t)
	m := r.m
	// the user's home carries the CLI's settings; the agent must see them
	home := HomeDir(r.root, "owner")
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte(`{"permissions":{"defaultMode":"plan"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	owner := auth.Principal{Owner: true}
	info, code, err := m.OpenAgent(owner, "apps/x", "", "fake", "", "my agent", "", map[string]string{"model": "fake-fast"})
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	if info.Kind != KindAgent || info.Provider != "fake" || info.Mode != "ask" || info.Status != agent.StatusStarting || info.Name != "my agent" {
		t.Fatalf("info: %+v", info)
	}
	id := info.ID
	if op := <-r.change; op != "open:"+id {
		t.Fatalf("directory told %q", op)
	}
	// the handshake lands as status events with increasing seq, owned by the creator
	e := r.until(t, func(e SessionEvent) bool {
		return e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	})
	if e.User != "owner" || e.ID != id || e.Seq < 2 {
		t.Fatalf("idle event: %+v", e)
	}
	rows := m.ListFor("owner", "apps/x", nil)
	if len(rows) != 1 || rows[0].Kind != KindAgent || rows[0].Status != agent.StatusIdle || rows[0].Model != "fake-fast" {
		t.Fatalf("directory row (the requested model shows): %+v", rows)
	}

	// env: the key from the vault is in the agent's environ, HOME is the
	// per-user home, the settings file is readable through fs/read_text_file
	ctx := context.Background()
	turn, err := m.AgentPrompt(ctx, id, "env")
	if err != nil || turn != 1 {
		t.Fatalf("prompt: %d %v", turn, err)
	}
	if _, err := m.AgentPrompt(ctx, id, "again"); !errors.Is(err, agent.ErrBusy) {
		t.Fatalf("a second prompt mid-turn: %v", err)
	}
	e = r.until(t, func(e SessionEvent) bool { return e.Type == agent.EvMessageDelta && edata(e.Event)["role"] == "agent" })
	text, _ := edata(e.Event)["text"].(string)
	// the agent runs with the per-user home, so its login/settings carry over;
	// there is no injected API key (key=no) — auth is the home's, like a shell's
	if !strings.Contains(text, "HOME="+home) || !strings.Contains(text, "key=no") || !strings.Contains(text, `"defaultMode":"plan"`) || !strings.Contains(text, "model=fake-fast") {
		t.Fatalf("the agent's view of its home and the requested model: %q", text)
	}
	e = r.until(t, ofType(agent.EvTurnEnd))
	if d := edata(e.Event); d["stopReason"] != "end_turn" || d["turn"] != float64(1) || d["usage"] == nil {
		t.Fatalf("turn.end: %v", d)
	}

	// the agent titled the session after the first turn: the unnamed tab took it — but ours is named
	if info, _ := m.Info(id); info.Name != "my agent" {
		t.Fatalf("a user-named tab keeps its name over the agent's title: %q", info.Name)
	}

	// a setting changed mid-session applies to the next turn and shows in the row
	if err := m.AgentSetOption(ctx, id, "model", "fake-default"); err != nil {
		t.Fatal(err)
	}
	if err := m.AgentSetOption(ctx, id, "model", "bogus"); err == nil {
		t.Fatal("a value the agent refuses was accepted")
	}
	if _, err := m.AgentPrompt(ctx, id, "env again"); err != nil {
		t.Fatal(err)
	}
	e = r.until(t, func(e SessionEvent) bool { return e.Type == agent.EvMessageDelta && edata(e.Event)["role"] == "agent" })
	if text, _ := edata(e.Event)["text"].(string); !strings.Contains(text, "model=fake-default") {
		t.Fatalf("the next turn ran on the new model: %q", text)
	}
	r.until(t, ofType(agent.EvTurnEnd))
	if info, _ := m.Info(id); info.Model != "fake-default" {
		t.Fatalf("row model: %+v", info)
	}

	// a permission: the first answer wins, the turn completes
	if _, err := m.AgentPrompt(ctx, id, "perm"); err != nil {
		t.Fatal(err)
	}
	e = r.until(t, ofType(agent.EvPermissionRequest))
	pid, _ := edata(e.Event)["pid"].(string)
	// the row's status follows the status event that comes right AFTER the
	// request (the client emits the request, then setStatus(waiting)) — wait
	// for it rather than read the row the instant the request lands (a CI flake)
	var row SessionInfo
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if row, _ = m.Info(id); (row.Status == agent.StatusWaiting && row.Pending == 1) || time.Now().After(deadline) {
			break
		}
	}
	if row.Status != agent.StatusWaiting || row.Pending != 1 {
		t.Fatalf("waiting: %+v", row)
	}
	if pend, _ := m.AgentPending(id); len(pend) != 1 || pend[0].PID != pid || pend[0].ToolCall.Title != "run ls" {
		t.Fatalf("pending: %+v", pend)
	}
	if err := m.AgentPermit(id, pid, "", agent.AllowOnce, "user:dev1"); err != nil {
		t.Fatal(err)
	}
	if err := m.AgentPermit(id, pid, "", agent.AllowOnce, "user:dev2"); !errors.Is(err, ErrNoPermission) {
		t.Fatalf("second answer: %v", err)
	}
	e = r.until(t, ofType(agent.EvPermissionResolved))
	if d := edata(e.Event); d["by"] != "user:dev1" || d["optionId"] != "once" {
		t.Fatalf("resolved: %v", d)
	}
	e = r.until(t, ofType(agent.EvToolUpdate))
	if edata(e.Event)["status"] != "completed" {
		t.Fatalf("tool: %v", edata(e.Event))
	}
	e = r.until(t, ofType(agent.EvTurnEnd))
	if edata(e.Event)["stopReason"] != "end_turn" {
		t.Fatalf("turn: %v", edata(e.Event))
	}

	// "allow for session": the next request of the same kind is auto-answered
	if _, err := m.AgentPrompt(ctx, id, "perm"); err != nil {
		t.Fatal(err)
	}
	e = r.until(t, ofType(agent.EvPermissionRequest))
	pid2, _ := edata(e.Event)["pid"].(string)
	if err := m.AgentPermit(id, pid2, "", agent.AllowAlways, "user:dev1"); err != nil {
		t.Fatal(err)
	}
	r.until(t, ofType(agent.EvTurnEnd))
	if _, err := m.AgentPrompt(ctx, id, "perm"); err != nil {
		t.Fatal(err)
	}
	e = r.until(t, ofType(agent.EvPermissionResolved))
	if edata(e.Event)["by"] != "auto" {
		t.Fatalf("the session rule did not apply: %v", edata(e.Event))
	}
	r.until(t, ofType(agent.EvTurnEnd))

	// terminal/*: served in the host; the key is not in the terminal's env
	if _, err := m.AgentPrompt(ctx, id, "term"); err != nil {
		t.Fatal(err)
	}
	e = r.until(t, func(e SessionEvent) bool { return e.Type == agent.EvMessageDelta && edata(e.Event)["role"] == "agent" })
	if text, _ := edata(e.Event)["text"].(string); text != "term: hi 0" {
		t.Fatalf("terminal output: %q (the key must not leak into a terminal)", text)
	}
	r.until(t, ofType(agent.EvTurnEnd))

	// fs/write_text_file: under the tile
	if _, err := m.AgentPrompt(ctx, id, "write"); err != nil {
		t.Fatal(err)
	}
	r.until(t, ofType(agent.EvTurnEnd))
	if b, err := os.ReadFile(filepath.Join(r.root, "apps", "x", "fake-wrote.txt")); err != nil || string(b) != "written by fakeacp\n" {
		t.Fatalf("write: %q %v", b, err)
	}

	// a burst of deltas is coalesced; the text is intact
	if _, err := m.AgentPrompt(ctx, id, "burst"); err != nil {
		t.Fatal(err)
	}
	r.until(t, ofType(agent.EvTurnEnd))
	evs, next, truncated, err := m.AgentEvents(id, 0)
	if err != nil || truncated || next != evs[len(evs)-1].Seq {
		t.Fatalf("replay: %v %d %v", err, next, truncated)
	}
	xs, n := 0, 0
	seenTurn := false
	for _, e := range evs {
		if e.Type == agent.EvTurnEnd && edata(e)["turn"] == float64(7) {
			seenTurn = true
		}
		if e.Type == agent.EvMessageDelta && edata(e)["role"] == "agent" {
			if txt, _ := edata(e)["text"].(string); strings.Trim(txt, "x") == "" && txt != "" {
				xs += len(txt)
				n++
			}
		}
	}
	if !seenTurn || xs != 50 || n >= 50 {
		t.Fatalf("burst: %d x's in %d events (want 50 in fewer)", xs, n)
	}
	for i := 1; i < len(evs); i++ {
		if evs[i].Seq != evs[i-1].Seq+1 {
			t.Fatalf("seq gap at %d", i)
		}
	}
	// replay from a cursor: exactly what followed it (a late event — the
	// fake's slash-command status — may have landed after evs was read)
	tail, _, _, _ := m.AgentEvents(id, evs[len(evs)-3].Seq)
	if len(tail) < 2 || tail[0].Seq != evs[len(evs)-2].Seq || tail[1].Seq != evs[len(evs)-1].Seq {
		t.Fatalf("since: %d events from seq %d", len(tail), evs[len(evs)-3].Seq)
	}

	// cancel mid-turn: the turn ends cancelled
	if _, err := m.AgentPrompt(ctx, id, "slow"); err != nil {
		t.Fatal(err)
	}
	r.until(t, func(e SessionEvent) bool { return e.Type == agent.EvMessageDelta && edata(e.Event)["role"] == "agent" })
	if err := m.AgentCancel(id); err != nil {
		t.Fatal(err)
	}
	e = r.until(t, ofType(agent.EvTurnEnd))
	if edata(e.Event)["stopReason"] != "cancelled" {
		t.Fatalf("cancelled turn: %v", edata(e.Event))
	}
	if log, _ := m.AgentLog(id); !strings.Contains(log, "fakeacp: up") {
		t.Fatalf("the agent's stderr is the text log: %q", log)
	}

	// lastActive moved with the events (the reaper counts from it)
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	if !s.hub.LastActive().After(s.born) {
		t.Fatal("lastActive did not move")
	}

	// kill: the session, the host and the agent are gone
	hostPid := s.cmd.Process.Pid
	if !m.Kill(id) {
		t.Fatal("kill")
	}
	waitClose(t, r.change, "close:"+id)
	if _, ok := m.Info(id); ok {
		t.Fatal("still listed")
	}
	if err := syscall.Kill(hostPid, 0); err == nil {
		t.Fatal("the host outlived the session")
	}
	if pids := procsRunning(fakeBin); len(pids) != 0 {
		t.Fatalf("the agent outlived the session: %v", pids)
	}
	if _, err := m.AgentPrompt(ctx, id, "x"); !errors.Is(err, ErrNoSession) {
		t.Fatalf("after the end: %v", err)
	}
}

func waitClose(t *testing.T, ch chan string, want string) {
	t.Helper()
	deadline := time.After(8 * time.Second)
	for {
		select {
		case op := <-ch:
			if op == want {
				return
			}
		case <-deadline:
			t.Fatalf("no %s", want)
		}
	}
}

// procsRunning lists pids whose command line names bin.
func procsRunning(bin string) []int {
	var out []int
	entries, _ := os.ReadDir("/proc")
	for _, e := range entries {
		pid := 0
		for _, c := range e.Name() {
			if c < '0' || c > '9' {
				pid = -1
				break
			}
			pid = pid*10 + int(c-'0')
		}
		if pid <= 0 {
			continue
		}
		b, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err == nil && strings.Contains(string(b), bin) {
			out = append(out, pid)
		}
	}
	return out
}

func TestAgentSessionGatesAndFailures(t *testing.T) {
	r := newAgentRig(t)
	m := r.m
	bob := auth.Principal{UserID: "bob", Via: "session",
		User: &users.User{ID: "bob", Role: "user", Tiles: map[string]string{"apps/x": users.LevelWrite}}}
	if _, code, err := m.OpenAgent(bob, "apps/x", "", "fake", "", "", "", nil); code != 403 || err == nil {
		t.Fatalf("write-level user: %d %v", code, err)
	}
	if _, code, _ := m.OpenAgent(auth.Principal{Owner: true}, "", "", "fake", "", "", "", nil); code != 403 {
		t.Fatalf("no cwd: %d", code)
	}
	if _, code, _ := m.OpenAgent(auth.Principal{Owner: true}, "apps/x", "", "nope", "", "", "", nil); code != 400 {
		t.Fatalf("unknown provider: %d", code)
	}
	if _, code, err := m.OpenAgent(auth.Principal{Owner: true}, "apps/x", "", "fake", "ludicrous", "", "", nil); code != 400 || !strings.Contains(err.Error(), "unknown mode") {
		t.Fatalf("unknown mode: %d %v", code, err)
	}
	m.BxPath = ""
	if _, code, _ := m.OpenAgent(auth.Principal{Owner: true}, "apps/x", "", "fake", "", "", "", nil); code != 503 {
		t.Fatalf("no bx: %d", code)
	}
	m.BxPath = bxBin

	// a terminal token drives its OWN tile's sessions; another tile's, no
	// (the token is a live terminal's: sessiontoken.go)
	shell := fakeSession(t, m, "alice", "apps/x")
	shell.token, shell.Net = "tok-alice-shell", NetNone
	termTok := auth.Principal{Component: "apps/x", UserID: "alice", Via: "terminal", TermRef: auth.TerminalRef(shell.token),
		User: &users.User{ID: "alice", Role: "user", Tiles: map[string]string{"apps/x": users.LevelTerminal}}}
	info, code, err := m.OpenAgent(termTok, "apps/x", "", "fake", "yolo", "", "", nil)
	if err != nil || code != 200 || info.Mode != "yolo" {
		t.Fatalf("from a terminal: %d %v %+v", code, err, info)
	}
	if err := m.MayDrive(info.ID, termTok); err != nil {
		t.Fatalf("drive own: %v", err)
	}
	other := termTok
	other.Component = "apps/y"
	if err := m.MayDrive(info.ID, other); !errors.Is(err, ErrForbidden) {
		t.Fatalf("drive from another tile's terminal: %v", err)
	}
	if err := m.MayDrive("nope", termTok); !errors.Is(err, ErrNoSession) {
		t.Fatalf("unknown: %v", err)
	}
	// the browser session of the same user sees and drives it (same home)
	alice := auth.Principal{UserID: "alice", Via: "session", User: termTok.User}
	if rows := m.ListFor("alice", "", alice.CanTerminalTileVia); len(rows) != 2 || rows[0].ID != shell.ID || rows[1].ID != info.ID {
		t.Fatalf("alice's directory (her terminal, and the session it opened): %+v", rows)
	}
	if err := m.MayDrive(info.ID, alice); err != nil {
		t.Fatalf("alice drives: %v", err)
	}
	// yolo: no permission request
	r.until(t, func(e SessionEvent) bool {
		return e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	})
	if _, err := m.AgentPrompt(context.Background(), info.ID, "perm"); err != nil {
		t.Fatal(err)
	}
	e := r.until(t, func(e SessionEvent) bool { return e.Type == agent.EvTurnEnd || e.Type == agent.EvPermissionRequest })
	if e.Type != agent.EvTurnEnd {
		t.Fatal("yolo asked for permission")
	}
	// the agent's title named this unnamed tab, and the directory was told
	waitClose(t, r.change, "rename:"+info.ID)
	if row, _ := m.Info(info.ID); row.Name != "fake: perm" {
		t.Fatalf("the agent's title names an unnamed tab: %q", row.Name)
	}
	// /ws/term refuses to attach to an agent session
	m.Kill(info.ID)
	waitClose(t, r.change, "close:"+info.ID)

	// the agent fails a turn: status error names the vault command; a crash ends the session
	info, _, err = m.OpenAgent(auth.Principal{Owner: true}, "apps/x", "", "fake", "", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.until(t, func(e SessionEvent) bool {
		return e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	})
	if _, err := m.AgentPrompt(context.Background(), info.ID, "fail"); err != nil {
		t.Fatal(err)
	}
	e = r.until(t, func(e SessionEvent) bool {
		return e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusError
	})
	if d, _ := edata(e.Event)["detail"].(string); !strings.Contains(d, "apps/x") || !strings.Contains(d, "terminal") || strings.Contains(d, "vault") {
		t.Fatalf("the auth error points at the home login, not a vault key: %q", d)
	}
	if _, err := m.AgentPrompt(context.Background(), info.ID, "crash"); err != nil {
		t.Fatal(err)
	}
	e = r.until(t, func(e SessionEvent) bool {
		return e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusExited
	})
	waitClose(t, r.change, "close:"+info.ID)
}

func TestServeWSRefusesAgentSessions(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	s := stub(m, "a1", "alice", "apps/mine", time.Now())
	s.kind = KindAgent
	r := httptest.NewRequest("GET", "/ws/term?session=a1", nil)
	r = r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{Owner: true}))
	w := httptest.NewRecorder()
	m.ServeWS(w, r)
	if w.Code != 409 {
		t.Fatalf("attach to an agent session: %d %s", w.Code, w.Body.String())
	}
}

// History + resume (history.go): an ended session's transcript is kept on
// disk and listed; reopening it (resume) carries the provider/name over and
// replays the earlier turns; once that continuation took a prompt and ended,
// it supersedes the entry. FlushAgents (shutdown) keeps a live one too.
func TestAgentHistoryAndResume(t *testing.T) {
	r := newAgentRig(t)
	m := r.m
	owner := auth.Principal{Owner: true}
	ctx := context.Background()
	info, code, err := m.OpenAgent(owner, "apps/x", "", "fake", "", "first", "", nil)
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	id := info.ID
	<-r.change // open
	r.until(t, func(e SessionEvent) bool {
		return e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	})
	// a session that never took a prompt is not history
	if m.FlushAgents(); len(m.ListHistory(OwnHistory("owner"), "apps/x", nil)) != 0 {
		t.Fatal("an unprompted session must not be kept")
	}
	if _, err := m.AgentPrompt(ctx, id, "remember this"); err != nil {
		t.Fatal(err)
	}
	r.until(t, ofType(agent.EvTurnEnd))
	// a live session flushes (shutdown): the entry exists while it still runs
	m.FlushAgents()
	hist := m.ListHistory(OwnHistory("owner"), "apps/x", nil)
	if len(hist) != 1 || hist[0].ID != id || hist[0].Turns != 1 || hist[0].Preview != "remember this" || hist[0].Provider != "fake" ||
		hist[0].Name != "first" || !hist[0].Loadable || hist[0].ACPSessionID != "fake-1" {
		t.Fatalf("history after flush: %+v", hist)
	}
	// ending it writes it again; the transcript reads back; it left the live directory
	m.Kill(id)
	for op := ""; op != "close:"+id; op = <-r.change {
	}
	meta, evs, err := m.ReadHistory(OwnHistory("owner"), id)
	if err != nil || meta.ID != id || len(evs) == 0 {
		t.Fatalf("read: %v %+v %d events", err, meta, len(evs))
	}
	if rows := m.ListFor("owner", "apps/x", nil); len(rows) != 0 {
		t.Fatalf("ended, yet still live: %+v", rows)
	}
	if len(m.ListHistory(OwnHistory("bob"), "", nil)) != 0 {
		t.Fatal("history is per user")
	}
	if _, _, err := m.ReadHistory(OwnHistory("owner"), "nope"); !errors.Is(err, ErrNoSession) {
		t.Fatalf("unknown id: %v", err)
	}

	// resume: provider/name carry over; the fake replays the earlier turns
	info2, code, err := m.OpenAgent(owner, "apps/x", "", "", "", "", id, nil)
	if err != nil || code != 200 {
		t.Fatalf("resume: %d %v", code, err)
	}
	if info2.Provider != "fake" || info2.Name != "first" {
		t.Fatalf("resumed row: %+v", info2)
	}
	<-r.change // open
	// the replay is logged, but the hub hears it as one `replayed` event
	// (D130) — then the idle status; no replayed entry goes out on its own
	var live []SessionEvent
	e := r.until(t, func(e SessionEvent) bool {
		live = append(live, e)
		return e.ID == info2.ID && e.Type == agent.EvReplayed
	})
	for _, x := range live {
		if x.ID == info2.ID && x.Type != agent.EvStatus && x.Type != agent.EvReplayed {
			t.Fatalf("a replayed %s went out on the hub", x.Type)
		}
	}
	rp := edata(e.Event)
	first, _ := rp["first"].(float64)
	last, _ := rp["last"].(float64)
	if e.Seq != 0 || first < 1 || last < first {
		t.Fatalf("replayed: seq %d, %v", e.Seq, rp)
	}
	r.until(t, func(e SessionEvent) bool {
		return e.ID == info2.ID && e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	})
	evs2, _, _, _ := m.AgentEvents(info2.ID, 0)
	replayedPrompt := ""
	for _, x := range evs2 {
		if x.Type == agent.EvMessageDelta && edata(x)["role"] == "user" && x.Seq >= uint64(first) && x.Seq <= uint64(last) {
			replayedPrompt, _ = edata(x)["text"].(string)
		}
	}
	if !strings.Contains(replayedPrompt, "resumed fake-1") {
		t.Fatalf("the earlier turns replay into the new session's log: %q", replayedPrompt)
	}
	// resuming on another tile, or an unknown entry, is refused
	if _, code, _ := m.OpenAgent(owner, "apps/y", "", "", "", "", id, nil); code != 400 && code != 403 {
		t.Fatalf("resume on another tile: %d", code)
	}
	if _, code, _ := m.OpenAgent(owner, "apps/x", "", "", "", "", "nope", nil); code != 404 {
		t.Fatalf("resume unknown: %d", code)
	}
	// the continuation, once prompted and ended, supersedes the original entry
	if _, err := m.AgentPrompt(ctx, info2.ID, "and this"); err != nil {
		t.Fatal(err)
	}
	r.until(t, func(e SessionEvent) bool { return e.ID == info2.ID && e.Type == agent.EvTurnEnd })
	m.Kill(info2.ID)
	for op := ""; op != "close:"+info2.ID; op = <-r.change {
	}
	hist = m.ListHistory(OwnHistory("owner"), "apps/x", nil)
	if len(hist) != 1 || hist[0].ID != info2.ID {
		t.Fatalf("the continuation supersedes the original: %+v", hist)
	}
	if err := m.DeleteHistory(OwnHistory("owner"), info2.ID); err != nil || len(m.ListHistory(OwnHistory("owner"), "", nil)) != 0 {
		t.Fatalf("delete: %v", err)
	}
}

func TestHistoryPrune(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	dir := m.historyDir("owner", "apps/x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < historyKeep+5; i++ {
		f := historyFile{Meta: HistoryMeta{ID: fmt.Sprintf("s%02d", i), Cwd: "apps/x", Ended: fmt.Sprintf("2026-01-01T00:00:%02dZ", i)}}
		b, _ := json.Marshal(f)
		if err := os.WriteFile(filepath.Join(dir, f.Meta.ID+".json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m.pruneHistory(dir)
	hist := m.ListHistory(OwnHistory("owner"), "apps/x", nil)
	if len(hist) != historyKeep || hist[0].ID != fmt.Sprintf("s%02d", historyKeep+4) || hist[len(hist)-1].ID != "s05" {
		t.Fatalf("prune keeps the newest %d: got %d, first %s, last %s", historyKeep, len(hist), hist[0].ID, hist[len(hist)-1].ID)
	}
}

// A question round trip through the real host and the fake: the fake's
// "ask" (Claude's AskUserQuestion shape) waits on an elicitation; the answer
// through AgentElicit reaches the agent; a second answer is ErrNoQuestion.
func TestAgentSessionQuestion(t *testing.T) {
	r := newAgentRig(t)
	info, code, err := r.m.OpenAgent(auth.Principal{Owner: true}, "apps/x", "", "fake", "", "", "", nil)
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	defer func() { // ended and saved before the temp dir goes (its history lands under it)
		r.m.Kill(info.ID)
		waitClose(t, r.change, "close:"+info.ID)
	}()
	r.until(t, func(e SessionEvent) bool {
		return e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	})
	if _, err := r.m.AgentPrompt(context.Background(), info.ID, "ask me"); err != nil {
		t.Fatal(err)
	}
	q := edata(r.until(t, ofType(agent.EvElicitRequest)).Event)
	eid, _ := q["eid"].(string)
	props, _ := q["schema"].(map[string]any)["properties"].(map[string]any)
	if eid == "" || q["toolCallId"] != "ask1" || props["question_0"] == nil || props["question_1_custom"] == nil {
		t.Fatalf("question: %v", q)
	}
	r.until(t, func(e SessionEvent) bool {
		return e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusWaiting
	})
	// the session snapshot lists the question (GET /term/sessions/<id>)
	if qs, err := r.m.AgentQuestions(info.ID); err != nil || len(qs) != 1 || qs[0].EID != eid || qs[0].ToolCallID != "ask1" {
		t.Fatalf("pending questions: %+v %v", qs, err)
	}
	if row, _ := r.m.Info(info.ID); row.Questions != 1 || row.Pending != 0 {
		t.Fatalf("directory row: questions %d pending %d", row.Questions, row.Pending)
	}
	if err := r.m.AgentElicit(info.ID, eid, "accept", json.RawMessage(`{"question_0":"SQLite","question_1":["Metrics"]}`), "owner"); err != nil {
		t.Fatal(err)
	}
	if qs, _ := r.m.AgentQuestions(info.ID); len(qs) != 0 {
		t.Fatalf("an answered question is still pending: %+v", qs)
	}
	if err := r.m.AgentElicit(info.ID, eid, "decline", nil, "owner"); !errors.Is(err, ErrNoQuestion) {
		t.Fatalf("second answer: %v", err)
	}
	said := r.until(t, func(e SessionEvent) bool {
		return e.Type == agent.EvMessageDelta && strings.HasPrefix(fmt.Sprint(edata(e.Event)["text"]), "answers:")
	})
	if txt := fmt.Sprint(edata(said.Event)["text"]); !strings.Contains(txt, `"question_0":"SQLite"`) || !strings.Contains(txt, `"question_1":["Metrics"]`) {
		t.Fatalf("the agent got: %s", txt)
	}
}

// Restarting an agent with other sandbox pickers: the session ends, a new one
// opens on the same tile with the new network/API — and resumes the
// conversation (the fake can reopen its sessions) once a turn was taken; a
// never-prompted session restarts fresh; only the creator may restart.
func TestAgentRestart(t *testing.T) {
	r := newAgentRig(t)
	m := r.m
	owner := auth.Principal{Owner: true}
	info, code, err := m.OpenAgent(owner, "apps/x", "", "fake", "", "my agent", "", nil)
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	r.until(t, func(e SessionEvent) bool {
		return e.ID == info.ID && e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	})
	bob := auth.Principal{UserID: "bob", User: &users.User{ID: "bob", Role: "admin"}}
	if _, _, _, err := m.RestartAgent(bob, info.ID, "none", "", true, nil); !errors.Is(err, ErrForbidden) {
		t.Fatalf("another user restarted it: %v", err)
	}
	// never prompted: nothing to resume — a fresh session with the new pickers
	fresh, resumed, code, err := m.RestartAgent(owner, info.ID, "none", "", false, nil)
	if err != nil || code != 200 || resumed || fresh.ID == info.ID || fresh.Net != NetNone || fresh.API || fresh.Name != "my agent" {
		t.Fatalf("fresh restart: %+v resumed=%v %d %v", fresh, resumed, code, err)
	}
	if _, ok := m.Info(info.ID); ok {
		t.Fatal("the old session is still listed")
	}
	// one turn, then a restart resumes it: the agent replays the turn
	r.until(t, func(e SessionEvent) bool {
		return e.ID == fresh.ID && e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	})
	if _, err := m.AgentPrompt(context.Background(), fresh.ID, "hello"); err != nil {
		t.Fatal(err)
	}
	r.until(t, func(e SessionEvent) bool { return e.ID == fresh.ID && e.Type == agent.EvTurnEnd })
	again, resumed, _, err := m.RestartAgent(owner, fresh.ID, "", "", true, nil)
	if err != nil || !resumed || again.ID == fresh.ID || !again.API {
		t.Fatalf("resumed restart: %+v resumed=%v %v", again, resumed, err)
	}
	r.until(t, func(e SessionEvent) bool { return e.ID == again.ID && e.Type == agent.EvReplayed }) // the replay: one hub event (D130)
	replayedText := ""
	evs, _, _, _ := m.AgentEvents(again.ID, 0)
	for _, e := range evs {
		replayedText += fmt.Sprint(edata(e)["text"])
	}
	if !strings.Contains(replayedText, "resumed") {
		t.Fatalf("the replayed turn is not in the resumed session's log: %q", replayedText)
	}
	// restarted again before any new prompt: that session was never saved, but
	// the one it reopened was — the conversation still carries on
	third, resumed, _, err := m.RestartAgent(owner, again.ID, "internet", "", true, nil)
	if err != nil || !resumed || third.Net != NetInternet {
		t.Fatalf("a restart of an unprompted resumed session: %+v resumed=%v %v", third, resumed, err)
	}
	m.Kill(third.ID)
	waitClose(t, r.change, "close:"+third.ID)
}
