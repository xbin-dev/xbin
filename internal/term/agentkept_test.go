package term

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/users"
)

var keptCarol = auth.Principal{UserID: "carol", Via: "session",
	User: &users.User{ID: "carol", Role: "user", Tiles: map[string]string{"apps/x": users.LevelTerminal}}}

// logged drains the rig's events of session id until pred, keeping every
// logged one (seq > 0) in order.
func (r *agentRig) logged(t *testing.T, id string, into *[]agent.Event, pred func(e SessionEvent) bool) {
	t.Helper()
	r.until(t, func(e SessionEvent) bool {
		if e.ID == id && e.Seq > 0 {
			*into = append(*into, e.Event)
		}
		return e.ID == id && pred(e)
	})
}

// pagesOf reads every page of a session from the tail up, oldest first,
// and the oldest page.
func pagesOf(t *testing.T, page func(before uint64) (agent.Page, error)) ([]agent.Event, agent.Page) {
	t.Helper()
	var all []agent.Event
	var p agent.Page
	for before, n := uint64(0), 0; ; n++ {
		var err error
		if p, err = page(before); err != nil {
			t.Fatal(err)
		}
		all = append(append([]agent.Event{}, p.Events...), all...)
		if !p.HasOlder || n > 10000 {
			return all, p
		}
		before = p.NextBefore
	}
}

func sameEvents(t *testing.T, what string, got, want []agent.Event) {
	t.Helper()
	if len(got) != len(want) {
		seen := map[uint64]bool{}
		for _, e := range want {
			seen[e.Seq] = true
		}
		var extra []string
		for _, e := range got {
			if !seen[e.Seq] {
				extra = append(extra, fmt.Sprintf("%d %s %s", e.Seq, e.Type, e.Data))
			}
		}
		t.Fatalf("%s: %d events, %d logged (last logged %d); paged but not logged: %v", what, len(got), len(want), want[len(want)-1].Seq, extra)
	}
	for i := range got {
		g, _ := json.Marshal(got[i])
		w, _ := json.Marshal(want[i])
		if string(g) != string(w) {
			t.Fatalf("%s: event %d\n got %s\nwant %s", what, i, g, w)
		}
	}
}

// A session long enough to overflow its ring several times scrolls back to
// its first event from its kept log, byte for byte what was logged — while
// it runs, and from its history entry once it ended; the log lives beside
// the entry and goes with it. Its person reads it; an admin, or someone
// viewing as the person where history is barred to them, gets the ring.
func TestAgentKeptLog(t *testing.T) {
	t.Setenv(agent.RingEnv, "30")
	r := newAgentRig(t)
	m := r.m
	ctx := context.Background()
	info, code, err := m.OpenAgent(keptCarol, "apps/x", "", "fake", "", "", "", nil)
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	id := info.ID
	var logged []agent.Event
	idle := func(e SessionEvent) bool {
		return e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	}
	r.logged(t, id, &logged, idle)
	s, _, _ := m.agentOf(id)
	if _, err := os.Stat(m.keptDir(s)); !os.IsNotExist(err) {
		t.Fatalf("a session that took no prompt keeps a log (%v)", err)
	}
	for _, prompt := range []string{"long 20", "long 20"} {
		if _, err := m.AgentPrompt(ctx, id, prompt); err != nil {
			t.Fatal(err)
		}
		r.logged(t, id, &logged, ofType(agent.EvTurnEnd))
		r.logged(t, id, &logged, idle)
	}
	if len(logged) < 4*30 {
		t.Fatalf("%d events: the test means a ring overflowed several times", len(logged))
	}
	j, _ := s.agent.keptOf()
	if j == nil {
		t.Fatal("no kept log")
	}
	j.Sync()
	if filepath.Dir(m.keptDir(s)) != m.historyDir("carol", "apps/x") {
		t.Fatalf("the kept log is at %s, not beside the history entry", m.keptDir(s))
	}
	got, oldest := pagesOf(t, func(b uint64) (agent.Page, error) {
		return m.AgentPageFor(keptCarol, id, agent.PageAsk{Before: b, Limit: 25})
	})
	// the session goes on logging after the idle the test stopped at (the
	// fake agent's command list follows its turn): what was logged is the
	// pages' start, byte for byte, and only later events follow it
	if len(got) < len(logged) {
		t.Fatalf("live, its person: %d events paged, %d logged", len(got), len(logged))
	}
	for _, e := range got[len(logged):] {
		if e.Seq <= logged[len(logged)-1].Seq {
			t.Fatalf("live, its person: event %d paged after the logged ones, not after them in the log", e.Seq)
		}
	}
	sameEvents(t, "live, its person", got[:len(logged)], logged)
	if oldest.Truncated || got[0].Seq != 1 {
		t.Fatalf("the oldest page: truncated %v (%s), from %d", oldest.Truncated, oldest.TruncatedBy, got[0].Seq)
	}

	// the readers history refuses: the ring, its oldest page "reader"
	admin := auth.Principal{UserID: "admin", Via: "session", User: &users.User{ID: "admin", Role: "admin"}}
	_, p := pagesOf(t, func(b uint64) (agent.Page, error) {
		return m.AgentPageFor(admin, id, agent.PageAsk{Before: b, Limit: 25})
	})
	if !p.Truncated || p.TruncatedBy != agent.CutReader || p.Events[0].Seq == 1 {
		t.Fatalf("an admin: %+v", p)
	}
	viewAs := keptCarol
	viewAs.Impersonator = "admin"
	if !m.keptReader(viewAs, s) {
		t.Fatal("someone viewing as carol reads her history of a session on no saved sign-in (D234), so its kept log")
	}
	// the same session as one on her saved sign-in, and as a partition's (a probe: the live one's pump reads its fields)
	probe := func(signin bool, part string) *Session {
		x := &Session{ID: "probe", Cwd: s.Cwd, tile: s.tile, homeKey: s.homeKey, part: s.part, agent: &agentState{}}
		if signin {
			x.agent.signin = &sessionSignin{held: true}
		}
		x.part.key = part
		return x
	}
	if p := probe(true, ""); m.keptReader(viewAs, p) || !m.keptReader(keptCarol, p) {
		t.Fatal("a session on her saved sign-in: hers alone (ErrSigninHistory)")
	}
	if m.keptReader(keptCarol, probe(false, "pk")) {
		t.Fatal("a partition's session: only by the person whose partition it is now")
	}
	// one whose home is kept encrypted for her: hers alone, as the live session is (viewAsBarred)
	encProbe := probe(false, "")
	encProbe.home.enc = &encLease{}
	if m.keptReader(viewAs, encProbe) || !m.keptReader(keptCarol, encProbe) {
		t.Fatal("a session whose home is kept encrypted for her: view-as read its kept log, or she could not")
	}

	// ended: its history entry pages from the kept log; deleted, it goes
	m.Kill(id)
	<-s.agent.gone
	h := OwnHistory("carol")
	got, oldest = pagesOf(t, func(b uint64) (agent.Page, error) {
		_, p, err := m.HistoryPage(h, id, agent.PageAsk{Before: b, Limit: 40})
		return p, err
	})
	if n := len(got); n < len(logged) || oldest.Truncated {
		t.Fatalf("ended: %d events (%d logged before the end), truncated %v", n, len(logged), oldest.Truncated)
	}
	sameEvents(t, "ended", got[:len(logged)], logged)
	_, full, _ := m.ReadHistory(h, id)
	if len(full) > 30+10 || full[0].Seq == 1 {
		t.Fatalf("the entry itself keeps the ring as before (%d events from %d): an older xbind reads it", len(full), full[0].Seq)
	}
	if err := m.DeleteHistory(h, id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.keptDir(s)); !os.IsNotExist(err) {
		t.Fatalf("deleted with its entry: %v", err)
	}
}

// An entry an older xbind saved (no kept log) pages from its events as
// before, truncated by "ring"; a kept log left without its entry (a crash,
// a downgraded xbind's delete) goes at the next prune of its directory —
// never a live session's.
func TestAgentKeptCompatAndSweep(t *testing.T) {
	r := newAgentRig(t)
	m := r.m
	dir := m.historyDir("carol", "apps/x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var evs []agent.Event
	for i := 100; i < 160; i++ {
		evs = append(evs, agent.Event{Seq: uint64(i), Type: agent.EvMessageDelta, Data: json.RawMessage(`{"role":"user","text":"p"}`)})
	}
	old, _ := json.Marshal(historyFile{Meta: HistoryMeta{ID: "old1", Cwd: "apps/x", Provider: "fake", Turns: 1, Ended: "2026-01-01T00:00:00Z"}, Events: evs})
	if err := os.WriteFile(filepath.Join(dir, "old1.json"), old, 0o644); err != nil {
		t.Fatal(err)
	}
	h := OwnHistory("carol")
	got, p := pagesOf(t, func(b uint64) (agent.Page, error) {
		_, p, err := m.HistoryPage(h, "old1", agent.PageAsk{Before: b, Limit: 7})
		return p, err
	})
	sameEvents(t, "an old entry", got, evs)
	if !p.Truncated || p.TruncatedBy != agent.CutRing {
		t.Fatalf("an old entry's oldest page: %+v", p)
	}
	// orphans: one without its entry goes; a live session's stays
	for _, n := range []string{"gone1.events", "live1.events"} {
		if err := os.MkdirAll(filepath.Join(dir, n), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "old1.events"), 0o700); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.sessions["live1"] = &Session{ID: "live1"}
	m.mu.Unlock()
	m.pruneHistory(dir)
	m.remove("live1")
	for n, want := range map[string]bool{"gone1.events": false, "live1.events": true, "old1.events": true, "old1.json": true} {
		if _, err := os.Stat(filepath.Join(dir, n)); (err == nil) != want {
			t.Errorf("%s after a prune: there %v, want %v", n, err == nil, want)
		}
	}
	// past the newest 20 the entry goes, its kept log with it
	for i := 0; i < historyKeep; i++ {
		b, _ := json.Marshal(historyFile{Meta: HistoryMeta{ID: "n" + strings.Repeat("x", i+1), Cwd: "apps/x", Turns: 1, Ended: time.Date(2026, 2, 1, 0, 0, i, 0, time.UTC).Format(time.RFC3339)}})
		_ = os.WriteFile(filepath.Join(dir, "n"+strings.Repeat("x", i+1)+".json"), b, 0o644)
	}
	m.pruneHistory(dir)
	if _, err := os.Stat(filepath.Join(dir, "old1.events")); !os.IsNotExist(err) {
		t.Fatalf("pruned with its entry: %v", err)
	}
}

// A session that ends without taking a prompt keeps nothing; a resumed one
// keeps its replay from the start (its first page reaches seq 1), and the
// entry it superseded goes with its kept log.
func TestAgentKeptResume(t *testing.T) {
	t.Setenv(agent.RingEnv, "20")
	r := newAgentRig(t)
	m := r.m
	ctx := context.Background()
	idle := func(e SessionEvent) bool {
		return e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	}
	open := func(resume string) string {
		info, code, err := m.OpenAgent(keptCarol, "apps/x", "", "fake", "", "", resume, nil)
		if err != nil || code != 200 {
			t.Fatalf("open: %d %v", code, err)
		}
		r.until(t, func(e SessionEvent) bool { return e.ID == info.ID && idle(e) })
		return info.ID
	}
	end := func(id string) {
		s, _, _ := m.agentOf(id)
		m.Kill(id)
		<-s.agent.gone
	}
	unused := open("")
	us, _, _ := m.agentOf(unused)
	udir := m.keptDir(us)
	end(unused)
	if _, err := os.Stat(udir); !os.IsNotExist(err) {
		t.Fatalf("an unused session keeps a log: %v", err)
	}
	first := open("")
	if _, err := m.AgentPrompt(ctx, first, "long 10"); err != nil {
		t.Fatal(err)
	}
	r.until(t, func(e SessionEvent) bool { return e.ID == first && e.Type == agent.EvTurnEnd })
	r.until(t, func(e SessionEvent) bool { return e.ID == first && idle(e) })
	fs, _, _ := m.agentOf(first)
	fdir := m.keptDir(fs)
	// xbind stops (an update, a restart): the entry is saved with its kept log complete
	m.FlushAgents()
	_, p := pagesOf(t, func(b uint64) (agent.Page, error) {
		_, p, err := m.HistoryPage(OwnHistory("carol"), first, agent.PageAsk{Before: b, Limit: 15})
		return p, err
	})
	if p.Truncated || p.Events[0].Seq != 1 {
		t.Fatalf("an entry saved at a stop: its oldest page %+v", p)
	}
	end(first)
	meta, err := m.HistoryMeta(OwnHistory("carol"), first)
	if err != nil || !meta.Loadable {
		t.Skipf("the scripted agent's session is not loadable here (%v %+v)", err, meta)
	}
	second := open(first)
	ss, _, _ := m.agentOf(second)
	ss.agent.mu.Lock()
	ready := ss.agent.kept.ready
	ss.agent.mu.Unlock()
	if ready == nil {
		t.Fatal("a resumed session keeps its log from its start")
	}
	<-ready
	j, _ := ss.agent.keptOf()
	j.Sync()
	_, p = pagesOf(t, func(b uint64) (agent.Page, error) {
		return m.AgentPageFor(keptCarol, second, agent.PageAsk{Before: b, Limit: 15})
	})
	if p.Truncated || p.Events[0].Seq != 1 {
		t.Fatalf("the resumed session's oldest page: %+v", p)
	}
	if _, err := m.AgentPrompt(ctx, second, "quick"); err != nil {
		t.Fatal(err)
	}
	r.until(t, func(e SessionEvent) bool { return e.ID == second && e.Type == agent.EvTurnEnd })
	end(second)
	if _, err := os.Stat(fdir); !os.IsNotExist(err) {
		t.Fatalf("the superseded entry's kept log stays: %v", err)
	}
	if _, err := os.Stat(m.keptDir(ss)); err != nil {
		t.Fatalf("the resumed session's kept log: %v", err)
	}
}
