package term

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/homestore"
)

// putHistory writes a past session's entry for homeKey, as saveHistory does.
func putHistory(t *testing.T, m *Manager, homeKey string, meta HistoryMeta) {
	t.Helper()
	dir := m.historyDir(homeKey, meta.Cwd)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(historyFile{Meta: meta, Events: []agent.Event{{Seq: 1, Type: agent.EvMessageDelta, Data: json.RawMessage(`{"role":"user","text":"restyle it"}`)}}})
	if err := os.WriteFile(filepath.Join(dir, meta.ID+".json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// The restyle run (2026-11-30): "the session I tried to resume was gone",
// after v0.3.86 had replaced every person's home with a new, empty,
// encrypted one (D262). A coding agent's session/load reads its own copy
// of the conversation from its home — ~/.claude/projects, ~/.codex/sessions
// — which the new home doesn't have; xbind's history is its own record,
// which the CLI never reads. So a resume is judged against the home it
// would get now, and refused with why — to the person, and to their
// workspace agent before anything is put in front of the person — where
// the coding agent's copy can't be: the home it ran on was replaced, is
// still to be replaced by this very start, is switched off, or the tile is
// one the person doesn't trust now (a new session there gets the tile's
// fresh home). An entry from before the record is judged by its time.
func TestResumeJudgesTheHomeItRanOn(t *testing.T) {
	m, tiles, _ := homeRig(t)
	tiles.set("apps/alice", func(x *homeTile) { x.owner = "user:alice" })
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	alice := adminPerson("alice")
	replacedAt := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	inst := strings.Repeat("a", 32)
	enc := homestore.Home{Encrypted: true, Previous: true, PreviousSince: replacedAt.UnixMilli(), Account: homestore.Account{ID: "alice", Instance: inst}}
	f := &fakeHomes{look: map[string]homestore.Home{"alice": enc}}
	m.Homes = f
	entry := func(id, kept, home string, created time.Time) HistoryMeta {
		return HistoryMeta{ID: id, Cwd: "apps/alice", Provider: "claude", Created: created.Format(time.RFC3339), Ended: created.Add(time.Hour).Format(time.RFC3339),
			Turns: 3, ACPSessionID: "acp-" + id, Loadable: true, HomeKept: kept, Home: home}
	}
	before, after := replacedAt.Add(-48*time.Hour), replacedAt.Add(2*time.Hour)
	for _, c := range []struct {
		name string
		now  homestore.Home
		meta HistoryMeta
		want string // "" none
	}{
		{"ran on the plaintext home a volume replaced since", enc, entry("p1", homeKeptPlain, "", before), "replaced on 2026-11-29"},
		{"an entry from before the record, older than the volume", enc, entry("p2", "", "", before), "replaced on 2026-11-29"},
		{"an entry from before the record, made on the volume", enc, entry("p3", "", "", after), ""},
		{"ran on this very volume", enc, entry("p4", homeKeptEnc+inst, "", after), ""},
		{"this start would make the new home", homestore.Home{Encrypted: true, New: true, Replaces: true}, entry("p5", "", "", before), "your next session replaces"},
		{"ran on the volume, now switched off", homestore.Home{Why: homestore.WhyOff, Reverted: true, PreviousSince: replacedAt.UnixMilli()}, entry("p6", homeKeptEnc+inst, "", after), "switched off"},
		{"ran on the previous home, back in use while switched off", homestore.Home{Why: homestore.WhyOff, Reverted: true, PreviousSince: replacedAt.UnixMilli()}, entry("p7", homeKeptPlain, "", before), ""},
		{"a plaintext home all along", homestore.Home{Why: homestore.WhyNoVault}, entry("p8", homeKeptPlain, "", after), ""},
	} {
		f.mu.Lock()
		f.look["alice"] = c.now
		f.mu.Unlock()
		got := m.ResumeGone(alice, c.meta)
		if c.want == "" && got != "" || c.want != "" && (!strings.Contains(got, c.want) || !strings.Contains(got, "Claude Code keeps its own copy of the conversation") || !strings.Contains(got, "start a new session")) {
			t.Errorf("%s: %q", c.name, got)
		}
	}
	// a tile she doesn't trust: a session there gets its fresh home now, which never held what ran on her own
	f.mu.Lock()
	f.look["alice"] = enc
	f.mu.Unlock()
	own := entry("b1", homeKeptEnc+inst, "", after)
	own.Cwd = "apps/bob"
	if got := m.ResumeGone(alice, own); !strings.Contains(got, "a session on apps/bob gets the tile's own fresh home now") {
		t.Errorf("an own-home session on a tile not trusted now: %q", got)
	}
	freshOne := own
	freshOne.ID, freshOne.Home = "b2", HomeFresh
	if got := m.ResumeGone(alice, freshOne); got != "" {
		t.Errorf("a session that ran on the tile's fresh home resumes there: %q", got)
	}
	if nl := entry("n1", homeKeptPlain, "", before); func() bool { nl.Loadable = false; return m.ResumeGone(alice, nl) != "" }() {
		t.Error("an entry that can't be reopened at all is loadable's to say")
	}

	// refused before anything starts: her own resume, and her workspace agent's start (what its person is shown)
	gone := entry("g1", homeKeptPlain, "", before)
	putHistory(t, m, "alice", gone)
	if _, code, err := m.OpenAgentWith(alice, AgentOpen{Cwd: "apps/alice", Resume: "g1"}); code != 409 || !errors.Is(err, ErrResumeGone) || !strings.Contains(err.Error(), "replaced on 2026-11-29") {
		t.Fatalf("her resume: %d %v", code, err)
	}
	delegate := auth.Principal{UserID: "alice", User: alice.User, Via: "delegate", Agent: "xbin/wsagent"}
	gone.Agent, gone.Origin, gone.ID = "xbin/wsagent", OriginAgent, "g2"
	putHistory(t, m, "alice", gone)
	if _, code, err := m.DelegateEffective(delegate, AgentOpen{Cwd: "apps/alice", Resume: "g2"}); code != 409 || !errors.Is(err, ErrResumeGone) {
		t.Fatalf("her agent's start of a resume: %d %v", code, err)
	}
	ok := entry("k1", homeKeptEnc+inst, "", after)
	ok.Agent, ok.Origin = "xbin/wsagent", OriginAgent
	putHistory(t, m, "alice", ok)
	if eff, code, err := m.DelegateEffective(delegate, AgentOpen{Cwd: "apps/alice", Resume: "k1"}); err != nil || !eff.Resumes {
		t.Fatalf("a resume that can find it: %d %v", code, err)
	}
}

// What a session records of its home, for the judge: the encrypted
// volume's account instance, the plaintext home, or nothing where no
// store decided it.
func TestHistoryRecordsTheHomeKept(t *testing.T) {
	inst := strings.Repeat("b", 32)
	for _, c := range []struct {
		home sessionHome
		want string
	}{
		{sessionHome{}, ""},
		{sessionHome{plan: homePlan{enc: homeEnc{decided: true}}}, homeKeptPlain},
		{sessionHome{plan: homePlan{enc: homeEnc{decided: true, encrypted: true}}, enc: &encLease{account: homestore.Account{ID: "alice", Instance: inst}}}, homeKeptEnc + inst},
		{sessionHome{plan: homePlan{enc: homeEnc{decided: true, encrypted: true}}}, ""},
	} {
		if got := (&Session{home: c.home}).homeKept(); got != c.want {
			t.Errorf("%+v: %q, want %q", c.home.plan.enc, got, c.want)
		}
	}
}

// A resume xbind can't judge from its record — the coding agent's own copy
// removed from the very home it ran on — fails in its session/load: the
// session says why in words (the agent couldn't reopen it, it keeps its
// own copy where it runs, start a new one), ends, and leaves no transcript
// of its own; the directory's read of its id says it ended (not that a
// restart cut it off), with that line.
func TestResumeWhoseCopyIsGoneSaysSo(t *testing.T) {
	t.Setenv(agent.FakeEnv, fakeBin+" --persist")
	r := newAgentRig(t)
	m := r.m
	owner := auth.Principal{Owner: true}
	info, code, err := m.OpenAgent(owner, "apps/x", "", "fake", "", "", "", nil)
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	if _, err := m.AgentPrompt(context.Background(), info.ID, "remember this"); err != nil {
		t.Fatal(err)
	}
	r.until(t, func(e SessionEvent) bool { return e.ID == info.ID && e.Type == agent.EvTurnEnd })
	m.Kill(info.ID)
	for op := ""; op != "close:"+info.ID; op = <-r.change {
	}
	if meta, err := m.HistoryMeta(OwnHistory("owner"), info.ID); err != nil || !meta.Loadable {
		t.Fatalf("the entry: %+v %v", meta, err)
	}
	store := filepath.Join(HomeDir(m.Root, "owner"), ".fakeacp", "sessions")
	if ents, _ := os.ReadDir(store); len(ents) == 0 {
		t.Fatalf("the fake kept no copy of its own in %s", store)
	}
	if err := os.RemoveAll(store); err != nil {
		t.Fatal(err)
	}
	again, code, err := m.OpenAgent(owner, "apps/x", "", "", "", "", info.ID, nil)
	if err != nil || code != 200 {
		t.Fatalf("resume: %d %v", code, err)
	}
	e := r.until(t, func(e SessionEvent) bool {
		return e.ID == again.ID && e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusError
	})
	detail, _ := edata(e.Event)["detail"].(string)
	if !strings.Contains(detail, "session/load: ") || !strings.Contains(detail, "no such session") || !strings.Contains(detail, "couldn't reopen this conversation") || !strings.Contains(detail, "start a new session") {
		t.Fatalf("what the failed resume says: %q", detail)
	}
	for op := ""; op != "close:"+again.ID; op = <-r.change {
	}
	at, last, recorded := m.AgentEnded(owner, again.ID)
	if !recorded || at == "" || !strings.Contains(last, "couldn't reopen this conversation") {
		t.Fatalf("its end, as the directory reads it: %q %q %v", at, last, recorded)
	}
	if _, _, recorded := m.AgentEnded(owner, "never-was"); recorded {
		t.Fatal("an id xbind never had is recorded")
	}
	if _, err := m.HistoryMeta(OwnHistory("owner"), info.ID); err != nil {
		t.Fatalf("the original's entry went with the failed resume: %v", err)
	}
}
