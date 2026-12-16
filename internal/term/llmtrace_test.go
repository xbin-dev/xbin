package term

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/util"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// The connector's keeping of sessions' model requests, as term sees it
// (llmtrace.go, D354): a recording connector that names sessions in its
// keys, and a recording capture.

type traceLLM struct {
	*fakeLLM
	smu      sync.Mutex
	sessions map[string]string // token → the session its key names
}

func (f *traceLLM) MintFor(session, user, tile, deployment, label string, refused func(int, string, string)) (string, func(), error) {
	tok, revoke, err := f.fakeLLM.Mint(user, tile, deployment, label, refused)
	if err == nil {
		f.smu.Lock()
		f.sessions[tok] = session
		f.smu.Unlock()
	}
	return tok, revoke, err
}

type fakeCapture struct {
	mu       sync.Mutex
	opened   map[string]TraceSession
	closed   map[string]bool // id → kept
	dropped  map[string]string
	forgot   []string
	persons  map[string]bool
	admitted []string // id|path
	openErr  error
}

func newFakeCapture() *fakeCapture {
	return &fakeCapture{opened: map[string]TraceSession{}, closed: map[string]bool{}, dropped: map[string]string{}, persons: map[string]bool{}}
}

func (c *fakeCapture) Open(s TraceSession) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.openErr != nil {
		return c.openErr
	}
	c.opened[s.ID] = s
	return nil
}
func (c *fakeCapture) Close(id, title string, kept bool) {
	c.mu.Lock()
	c.closed[id] = kept
	c.mu.Unlock()
}
func (c *fakeCapture) Drop(id, path string) { c.mu.Lock(); c.dropped[id] = path; c.mu.Unlock() }
func (c *fakeCapture) Forget(dir string) {
	c.mu.Lock()
	c.forgot = append(c.forgot, dir)
	c.mu.Unlock()
}
func (c *fakeCapture) SetPerson(user string, on bool) {
	c.mu.Lock()
	c.persons[user] = on
	c.mu.Unlock()
}
func (c *fakeCapture) Admit(p auth.Principal, id, path string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.admitted = append(c.admitted, id+"|"+path)
	return nil
}

func traceRig(t *testing.T) (*agentRig, *traceLLM, *fakeCapture) {
	t.Helper()
	r, f := llmRig(t)
	tl := &traceLLM{fakeLLM: f, sessions: map[string]string{}}
	f.offer.Keep = true
	r.m.LLM = tl
	c := newFakeCapture()
	r.m.LLMCapture = c
	return r, tl, c
}

// covers D354 — attribution: a session's id exists before its key, and the
// key names it; two sessions of one harness on one tile of one person each
// have their own, and each one's capture opens before its agent starts,
// beside where its history entry will be; its notice says its requests are
// kept.
func TestTraceAttribution(t *testing.T) {
	r, f, c := traceRig(t)
	a := r.openLLM(t, owner, AgentOpen{LLM: sdkacp.UseConnector})
	b := r.openLLM(t, owner, AgentOpen{LLM: sdkacp.UseConnector})
	ka, kb := r.agentEnv(t, a.ID, "XBIN_LLM_KEY"), r.agentEnv(t, b.ID, "XBIN_LLM_KEY")
	f.smu.Lock()
	sa, sb := f.sessions[strings.TrimSpace(ka)], f.sessions[strings.TrimSpace(kb)]
	f.smu.Unlock()
	if sa != a.ID || sb != b.ID || sa == sb {
		t.Fatalf("keys name sessions %q and %q; the sessions are %q and %q", sa, sb, a.ID, b.ID)
	}
	c.mu.Lock()
	oa, ok := c.opened[a.ID]
	c.mu.Unlock()
	if !ok || oa.User != llmOwner || oa.Tile != "apps/x" || oa.Provider != "fake" {
		t.Fatalf("capture opened: %+v %v", oa, ok)
	}
	r.m.mu.Lock()
	s := r.m.sessions[a.ID]
	r.m.mu.Unlock()
	if want := r.m.tracePathOf(filepath.Join(r.m.sessionHistoryDir(s), a.ID+".json")); oa.Path != want || !strings.Contains(oa.Path, filepath.Join("data", "agent-trace")) {
		t.Errorf("capture path %q, want %q", oa.Path, want)
	}
	var said string
	r.m.mu.Lock()
	evs, _ := r.m.sessions[a.ID].agent.log.Since(0)
	r.m.mu.Unlock()
	for _, e := range evs {
		if e.Type == EvNotice && strings.Contains(string(e.Data), "LLM connector") {
			said = string(e.Data)
		}
	}
	if !strings.Contains(said, "kept, sealed, for your Diagnose context") {
		t.Errorf("the notice does not say its requests are kept: %s", said)
	}
	r.endSession(t, a.ID)
	r.endSession(t, b.ID)
}

// covers D354 — the switch, decided at the start: the workspace's policy
// off, the person's preference off, or no capture: nothing opens, and the
// notice says why when it is a choice; xbin Agent's own engine keeps its
// calls, never this.
func TestTraceSwitch(t *testing.T) {
	for name, set := range map[string]func(r *agentRig, f *traceLLM){
		"the workspace's policy off": func(r *agentRig, f *traceLLM) { f.offer.Keep = false },
		"the person's preference off": func(r *agentRig, f *traceLLM) {
			r.m.KeepRequests = func(string) bool { return false }
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, f, c := traceRig(t)
			set(r, f)
			info, code, err := r.m.OpenAgentWith(owner, AgentOpen{Cwd: "apps/x", Provider: "fake", LLM: sdkacp.UseConnector})
			if err != nil || code != 200 {
				t.Fatalf("open: %d %v", code, err)
			}
			e := r.until(t, func(e SessionEvent) bool {
				return e.ID == info.ID && e.Type == EvNotice && strings.Contains(edata(e.Event)["text"].(string), "LLM connector")
			})
			c.mu.Lock()
			_, opened := c.opened[info.ID]
			c.mu.Unlock()
			if opened {
				t.Fatal("a capture opened")
			}
			if !strings.Contains(edata(e.Event)["text"].(string), "not kept for Diagnose context") {
				t.Errorf("notice: %v", edata(e.Event)["text"])
			}
			r.endSession(t, info.ID)
		})
	}
	m := &Manager{}
	m.LLMCapture = newFakeCapture()
	o := openOpts{llmOpts: llmOpts{llm: &llmSession{token: "xbl_x", offer: LLMOffer{Keep: true}}}}
	if why := m.keepsRequests(o, &agentProv{id: sdkacp.XbinAgentID}); why == "" {
		t.Error("xbin Agent's calls kept by the connector")
	}
	if why := m.keepsRequests(o, &agentProv{id: "codex"}); why != "" {
		t.Errorf("codex: %q", why)
	}
	m.LLMCapture = nil
	if why := m.keepsRequests(o, &agentProv{id: "codex"}); why == "" {
		t.Error("kept with no capture")
	}
}

// covers D354 — a capture ends with its session, kept with its history
// entry, gone with a session that keeps none (never prompted).
func TestTraceClosedWithHistory(t *testing.T) {
	r, _, c := traceRig(t)
	unused := r.openLLM(t, owner, AgentOpen{LLM: sdkacp.UseConnector})
	used := r.openLLM(t, owner, AgentOpen{LLM: sdkacp.UseConnector})
	if _, err := r.m.AgentPrompt(context.Background(), used.ID, "hello"); err != nil {
		t.Fatal(err)
	}
	r.until(t, func(e SessionEvent) bool { return e.ID == used.ID && e.Type == agent.EvTurnEnd })
	r.endSession(t, unused.ID)
	r.endSession(t, used.ID)
	c.mu.Lock()
	defer c.mu.Unlock()
	if kept, ok := c.closed[used.ID]; !ok || !kept {
		t.Errorf("the prompted session's capture: closed %v kept %v", ok, kept)
	}
	if kept, ok := c.closed[unused.ID]; !ok || kept {
		t.Errorf("the unprompted session's capture: closed %v kept %v (no history entry: kept nothing)", ok, kept)
	}
}

// covers D354 — deleted with the history entry: a deletion, the retention's
// prune, a partition's wipe, and a person's "delete what is kept".
func TestTraceDeletedWithHistory(t *testing.T) {
	m := &Manager{Root: t.TempDir()}
	c := newFakeCapture()
	m.LLMCapture = c
	dir := m.historyDir(ownerHomeKey, "apps/x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for i := range historyKeep + 2 {
		id := "00000000000000" + string(rune('a'+i/16)) + string("0123456789abcdef"[i%16])
		ids = append(ids, id)
		meta := `{"meta":{"id":"` + id + `","cwd":"apps/x","ended":"2026-12-16T10:` + string("0123456789"[i/10]) + string("0123456789"[i%10]) + `:00Z"},"events":[]}`
		if err := os.WriteFile(filepath.Join(dir, id+".json"), []byte(meta), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m.pruneHistory(dir)
	for i, id := range ids {
		_, dropped := c.dropped[id]
		if dropped != (i < 2) {
			t.Errorf("entry %d: dropped %v", i, dropped)
		}
		if dropped && c.dropped[id] != m.tracePathOf(filepath.Join(dir, id+".json")) {
			t.Errorf("entry %d: dropped at %q", i, c.dropped[id])
		}
	}
	if err := m.DeleteHistory(OwnHistory(ownerHomeKey), ids[5]); err != nil {
		t.Fatal(err)
	}
	if c.dropped[ids[5]] == "" {
		t.Error("a deleted entry's capture stays")
	}
	// a partition's wipe removes the captures beside its history, whole
	pdir := filepath.Join(m.Root, "data", "agent-history", partHistoryDir, "pk1", util.TileKey("apps/p"))
	tdir := m.traceDirOf(pdir)
	for _, d := range []string{pdir, tdir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(tdir, "1111222233334444.trace"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.WipePartitionKey("apps/p", "pk1", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tdir); !os.IsNotExist(err) {
		t.Errorf("a wiped partition's captures stay: %v", err)
	}
	if len(c.forgot) != 1 || c.forgot[0] != tdir {
		t.Errorf("forgot %v", c.forgot)
	}
	// a person's own "delete what is kept"
	own := m.traceDirOf(m.historyRoot("kim"))
	if err := os.MkdirAll(filepath.Join(own, "apps_x"), 0o700); err != nil {
		t.Fatal(err)
	}
	m.DropPersonTraces("kim")
	if _, err := os.Stat(own); !os.IsNotExist(err) {
		t.Errorf("a person's captures stay after they deleted them: %v", err)
	}
}

// covers D354 — who may ask for a session's kept requests: its person, as
// themselves; not another person, not an admin (whatever pass they have
// elsewhere), not view-as — for a running session and for an ended one in
// the person's own history. The capture's own check is asked last.
func TestTraceAdmitTerm(t *testing.T) {
	r, _, c := traceRig(t)
	info := r.openLLM(t, owner, AgentOpen{LLM: sdkacp.UseConnector})
	admin := auth.Principal{UserID: "ada", User: &users.User{ID: "ada", Role: "admin"}, Via: "session"}
	other := auth.Principal{UserID: "bob", User: &users.User{ID: "bob", Role: "user"}, Via: "session"}
	viewAs := auth.Principal{UserID: "owner", Via: "session", Impersonator: "ada"}
	if err := r.m.ConnectorTraceAdmit(owner, info.ID); err != nil {
		t.Fatalf("its person: %v", err)
	}
	for name, p := range map[string]auth.Principal{"an admin": admin, "another person": other, "view-as": viewAs} {
		if err := r.m.ConnectorTraceAdmit(p, info.ID); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s on a running session: %v", name, err)
		}
	}
	if _, err := r.m.AgentPrompt(context.Background(), info.ID, "hello"); err != nil {
		t.Fatal(err)
	}
	r.until(t, func(e SessionEvent) bool { return e.ID == info.ID && e.Type == agent.EvTurnEnd })
	r.endSession(t, info.ID)
	if err := r.m.ConnectorTraceAdmit(owner, info.ID); err != nil {
		t.Fatalf("its person, ended: %v", err)
	}
	c.mu.Lock()
	last := c.admitted[len(c.admitted)-1]
	c.mu.Unlock()
	if !strings.HasPrefix(last, info.ID+"|") || !strings.HasSuffix(last, filepath.Join("agent-trace", ownerHomeKey, util.CompKey("apps/x"), info.ID+".trace")) {
		t.Errorf("admitted %q", last)
	}
	for name, p := range map[string]auth.Principal{"an admin": admin, "another person": other} {
		if err := r.m.ConnectorTraceAdmit(p, info.ID); err == nil {
			t.Errorf("%s on an ended session: admitted", name)
		}
	}
	if err := r.m.ConnectorTraceAdmit(viewAs, info.ID); !errors.Is(err, ErrForbidden) {
		t.Errorf("view-as on an ended session: %v", err)
	}
	r.m.LLMCapture = nil
	if err := r.m.ConnectorTraceAdmit(owner, info.ID); !errors.Is(err, ErrTraceNotKept) {
		t.Errorf("without a capture: %v", err)
	}
	_ = time.Second
}

// The capture path beside a history path is a place INSIDE the capture
// tree and nothing else: the history tree's own root, a path outside it
// and a path that climbs out name no capture directory — so the removal of
// "the captures beside this history directory" can never be the removal of
// everyone's.
func TestTracePathsStayInside(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	data := filepath.Join(m.Root, "data")
	hist, trace := filepath.Join(data, historyTree), filepath.Join(data, traceTree)
	for _, dir := range []string{hist, hist + string(filepath.Separator), filepath.Join(hist, "."), data, m.Root, "/", "",
		filepath.Join(hist, ".."), filepath.Join(hist, "..", traceTree), filepath.Join(hist, "kim", "..", ".."), filepath.Join(data, historyTree+"-other", "kim")} {
		if got := m.traceDirOf(dir); got != "" {
			t.Errorf("traceDirOf(%q) = %q: it must name nothing", dir, got)
		}
		if got := m.tracePathOf(dir); got != "" && (got == trace+traceExt || !strings.HasPrefix(got, trace+string(filepath.Separator))) {
			t.Errorf("tracePathOf(%q) = %q: outside the capture tree", dir, got)
		}
	}
	for dir, want := range map[string]string{
		filepath.Join(hist, "kim"):                   filepath.Join(trace, "kim"),
		filepath.Join(hist, "kim", "apps_x"):         filepath.Join(trace, "kim", "apps_x"),
		filepath.Join(hist, "..kim"):                 filepath.Join(trace, "..kim"), // a name that starts with dots is still a name
		filepath.Join(hist, ".partitions", "p", "t"): filepath.Join(trace, ".partitions", "p", "t"),
	} {
		if got := m.traceDirOf(dir); got != want {
			t.Errorf("traceDirOf(%q) = %q, want %q", dir, got, want)
		}
	}
	if got, want := m.tracePathOf(filepath.Join(hist, "kim", "apps_x", "abc.json")), filepath.Join(trace, "kim", "apps_x", "abc"+traceExt); got != want {
		t.Errorf("tracePathOf: %q, want %q", got, want)
	}
	// and the remover removes nothing for a directory that names none
	keep := filepath.Join(trace, "kim", "apps_x")
	if err := os.MkdirAll(keep, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{hist, data, filepath.Join(hist, "..")} {
		m.traceRemoveDir(dir)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("a removal that named no capture directory removed captures: %v", err)
	}
	m.traceRemoveDir(filepath.Join(hist, "kim"))
	if _, err := os.Stat(filepath.Join(trace, "kim")); !os.IsNotExist(err) {
		t.Fatalf("kim's captures were not removed: %v", err)
	}
	if _, err := os.Stat(trace); err != nil {
		t.Fatalf("the capture tree itself went: %v", err)
	}
}
