//go:build linux && integration

package llm

// tileagent_real_test.go — a tile's coding agent against a REAL model on a
// release-style xbind (D342–D346): the sealed build of xbin Agent bound into
// each session's sandbox, auth on, sandboxes on, the LLM connector's
// upstream the model you name. Sessions open as a person opens them — no
// provider named, so xbin Agent in "Work without asking" — and get the
// prompts a person would type; each scenario is graded from what reached
// xbind (the session's events, the tile's build and reload frames, its API's
// answers, the connector's usage) and its transcript is kept. The real-model
// pass a release that changes xbin Agent, the door or the hold owes
// (agent-features-ship-complete). Manual: skipped unless
// XBIN_TILEAGENT_REAL_OUT is set, so `go test` and CI never call a provider.
//
//	XBIN_HARNESS_REAL_BASE     the upstream's OpenAI-compatible base URL (https://…/v1)
//	XBIN_HARNESS_REAL_MODEL    the model's id at the upstream
//	XBIN_HARNESS_REAL_KEYFILE  a file holding the key, one line: xbind reads it (the
//	                           host file's keyFile); the test opens it only to check
//	                           that nothing it keeps holds it
//	XBIN_TILEAGENT_REAL_OUT    where the transcripts (<scenario>.events.json, .log),
//	                           rows.jsonl and table.md go
//	XBIN_TILEAGENT_REAL_ADDR   xbind's address (default: a free port)
//	XBIN_TILEAGENT_REAL_ONLY   a comma list of scenario ids (default: all; see
//	                           taScenarios in tileagent_real_cases_test.go)
//	XBIN_TILEAGENT_REAL_WITH   a comma list of coding agents for the three coding
//	                           scenarios (go, python, frontend): xbin (the default),
//	                           opencode, codex — the comparison of D342
//	XBIN_TILEAGENT_REAL_TIMES  how often each scenario runs, on a tile of its own
//	                           each time (default 1): a rate, not an anecdote
//	XBIN_TILEAGENT_REAL_FROM   … counted from this one (default 0): a repetition may
//	                           be asked in other words
//	XBIN_TILEAGENT_REAL_QUOTA  the person's tokens a day on the connector (default
//	                           12 M), which counts what the provider had cached:
//	                           one new tile, built and tried in a browser, was
//	                           6 M and 12 M here
//	XBIN_TILEAGENT_REAL_SHORT  any value: the workspace's AGENTS.md cut to its start,
//	                           for scenarios that are about how sub-agents run and
//	                           not about what they are told (a third of the tokens)
//
// Run it with the tool sandbox off, XBIN_TEST_ROOTFS naming the base image
// whose coding agents you want, and — for the memory figures to be the
// sessions' cgroup leaves — the compiled test binary alone in a delegated
// scope (xbind then gets a delegated cgroup, and a person's session a leaf;
// without one the figures are the session's process tree's RSS):
//
//	go test -c -tags integration -o /tmp/llm.test ./test/llm/ && cd test/llm && \
//	  systemd-run --user --scope -p Delegate=yes /tmp/llm.test \
//	  -test.run '^TestTileAgentReal$' -test.v -test.count=1 -test.timeout 300m
// Set TMPDIR to a short folder that is neither /tmp nor in it: the
// workspace is made there, and a session can't read what it writes beside
// its workspace (docs/isolation.md, the read guard) — with one under /tmp,
// nothing a command leaves in /tmp, `bx icon`'s pictures first.
//
// The grades are mechanical (which tools the model called, what xbind
// built, what the tile's API answers): read the transcript before quoting
// one. Each scenario runs once unless told otherwise; a person's daily quota on the connector
// (12 M tokens, the tests' own cap) stops a loop.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/xbin-dev/xbin/test/xbindtest"
)

// taDayQuota is the person's tokens a day on the connector.
func taDayQuota() int64 {
	if n, err := strconv.ParseInt(os.Getenv("XBIN_TILEAGENT_REAL_QUOTA"), 10, 64); err == nil && n > 0 {
		return n
	}
	return taQuota
}

// taRig is one xbind for a run of scenarios.
type taRig struct {
	t     *testing.T
	d     *xbindtest.Daemon
	who   xbindtest.Header // the person: alice
	out   string
	key   string
	model string // the real model as the connector names it (real/<id>)
	tiny  string // the same model with a small window (tiny/<id>): compaction
	// cgroup is xbind's delegated cgroup ("": none): a restricted person's
	// session gets a leaf there, comp-term-<id> (internal/term/sbx.go)
	cgroup string

	mu     sync.Mutex
	frames []taFrame
}

// taFrame is one /ws/events frame of a tile.
type taFrame struct {
	at   time.Time
	typ  string
	comp string
	raw  string
}

const (
	taUser      = "alice"
	taPass      = "pw-tileagent-real-7"
	taWindow    = 64000      // the tiny model's window
	taQuota     = 12_000_000 // the person's tokens a day on the connector: what stops a loop
	taShortDocs = 6 << 10    // bytes of the workspace's AGENTS.md with XBIN_TILEAGENT_REAL_SHORT
	taJobsMin   = "45s"      // XBIN_AGENT_JOBS_MIN_EVERY: a scheduled run within the test
)

func TestTileAgentReal(t *testing.T) {
	out := os.Getenv("XBIN_TILEAGENT_REAL_OUT")
	if out == "" {
		t.Skip("no XBIN_TILEAGENT_REAL_OUT: the real-model run of the tile agents is manual")
	}
	base, model, keyFile := os.Getenv("XBIN_HARNESS_REAL_BASE"), os.Getenv("XBIN_HARNESS_REAL_MODEL"), os.Getenv("XBIN_HARNESS_REAL_KEYFILE")
	if base == "" || model == "" || keyFile == "" {
		t.Fatal("XBIN_HARNESS_REAL_BASE, XBIN_HARNESS_REAL_MODEL and XBIN_HARNESS_REAL_KEYFILE are needed")
	}
	keyFile, _ = filepath.Abs(keyFile)
	kb, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatalf("the key file: %v", err)
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	only := splitList(os.Getenv("XBIN_TILEAGENT_REAL_ONLY"))
	with := splitList(os.Getenv("XBIN_TILEAGENT_REAL_WITH"))
	if len(with) == 0 {
		with = []string{"xbin"}
	}
	var run []taScenario
	for _, sc := range taScenarios() {
		if len(only) > 0 && !slices.Contains(only, sc.id) {
			continue
		}
		if sc.coding {
			for _, p := range with {
				c := sc
				c.provider = p
				if p != "xbin" {
					c.id = sc.id + "-" + p
				}
				run = append(run, c)
			}
			continue
		}
		run = append(run, sc)
	}
	if len(run) == 0 {
		t.Fatalf("no scenario matches %q", only)
	}
	first, _ := strconv.Atoi(os.Getenv("XBIN_TILEAGENT_REAL_FROM"))
	if n, _ := strconv.Atoi(os.Getenv("XBIN_TILEAGENT_REAL_TIMES")); n > 1 || first > 0 {
		var all []taScenario
		for i := first; i < first+max(n, 1); i++ {
			for _, sc := range run {
				sc.rep = i
				sc.tileName = fmt.Sprintf("%s-r%d", sc.tile(), i+1)
				sc.id = fmt.Sprintf("%s.%d", sc.id, i+1)
				all = append(all, sc)
			}
		}
		run = all
	}
	r := startTARig(t, base, model, keyFile, strings.TrimSpace(string(kb)), out, run)
	for _, sc := range run {
		sc := sc
		t.Run(sc.id, func(t *testing.T) {
			s := &taRun{rig: r, t: t, sc: sc, tile: sc.tile(), row: taRow{Scenario: sc.id, Provider: orDefault(sc.provider, "xbin"), What: sc.what}}
			start := time.Now()
			func() {
				defer func() {
					if p := recover(); p != nil {
						s.fail("the rig: %v", p)
					}
				}()
				sc.run(s)
			}()
			s.row.WallSec = int(time.Since(start).Seconds())
			s.finish()
		})
	}
	r.writeTable()
}

func splitList(s string) []string {
	var out []string
	for _, f := range strings.Split(s, ",") {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// startTARig boots the xbind every scenario of the run shares: a release's
// (sealed builds, no --dev), auth on, the connector's upstreams the real
// model ("real") and the same with a small window ("tiny").
func startTARig(t *testing.T, base, model, keyFile, key, out string, run []taScenario) *taRig {
	a := xbindtest.Require(t).WithSealedBuilds(t)
	dir, err := os.MkdirTemp("", "xbindtest-tileagent-real-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { xbindtest.RemoveTree(dir) })
	up := func(windows map[string]any) map[string]any {
		u := map[string]any{"baseURL": base, "keyFile": keyFile, "models": []string{model}, "private": true}
		if windows != nil {
			u["windows"] = windows
		}
		return u
	}
	host, _ := json.Marshal(map[string]any{
		"upstreams": map[string]any{"real": up(nil), "tiny": up(map[string]any{model: taWindow})},
		"defaults":  map[string]any{"model": "real/" + model},
		"quotas":    map[string]any{"default": map[string]any{"tokensPerDay": taDayQuota()}},
	})
	hostFile := filepath.Join(dir, "llm.json")
	if err := os.WriteFile(hostFile, host, 0o600); err != nil {
		t.Fatal(err)
	}
	cg, why := taCgroup()
	if cg == "" {
		t.Logf("tileagent-real: no delegated cgroup (%s): a session's memory is its process tree's RSS", why)
	} else {
		t.Cleanup(func() { taPrune(cg) })
	}
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true, Production: true, WS: filepath.Join(dir, "ws"),
		Addr: os.Getenv("XBIN_TILEAGENT_REAL_ADDR"), Cgroup: cg,
		Env: []string{"XBIN_LLM_CONFIG=" + hostFile, "XBIN_VAULT_PASSPHRASE=xbindtest-vault", "XBIN_AGENT_JOBS_MIN_EVERY=" + taJobsMin}})
	tiles := map[string]string{}
	for _, sc := range run {
		for name, files := range sc.fixture() {
			d.WriteTile(t, name, files)
			tiles[name] = "terminal"
		}
	}
	d.AddUser(t, taUser, taPass, "user", tiles, map[string]any{"termNet": true, "termApi": true})
	r := &taRig{t: t, d: d, who: bearer(d.Login(t, taUser, taPass)), out: out, key: key, model: "real/" + model, tiny: "tiny/" + model, cgroup: cg}
	if os.Getenv("XBIN_TILEAGENT_REAL_SHORT") != "" {
		p := filepath.Join(d.WS, "AGENTS.md")
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, append(b[:min(len(b), taShortDocs)], "\n"...), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r.follow()
	// the connector's models as a session's start sees them: their windows
	// size xbin Agent's compaction budget (D332)
	res := d.Call(t, "GET", "/api/xbin/llm/v1/models", nil) // as the owner: a person may not call the connector directly
	if res.Status == 200 {
		r.keep("models.json", res.Body)
	}
	t.Logf("tileagent-real: the connector's models at the start: %d %s", res.Status, clip(string(res.Body), 600))
	return r
}

// follow keeps every /ws/events frame (the tiles' reloads, builds, holds).
func (r *taRig) follow() {
	ws, resp, err := r.d.Dial(r.t, "/ws/events", r.who)
	if err != nil {
		r.t.Fatalf("/ws/events: %v (%d %s)", err, resp.Status, resp)
	}
	r.t.Cleanup(func() { ws.Close() })
	go func() {
		for {
			kind, msg, err := ws.ReadMessage()
			if err != nil {
				return
			}
			if kind != websocket.TextMessage {
				continue
			}
			var f struct{ Type, Component string }
			_ = json.Unmarshal(msg, &f)
			r.mu.Lock()
			r.frames = append(r.frames, taFrame{at: time.Now(), typ: f.Type, comp: f.Component, raw: string(msg)})
			r.mu.Unlock()
		}
	}()
}

// framesOf are a tile's frames of the given types in [from, to) (to zero:
// until now). A deployment's frames ("deployments" with op build/reload)
// count as their kind: "build-start" for a build's start, "reload".
func (r *taRig) framesOf(tile string, from, to time.Time, types ...string) []taFrame {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []taFrame
	for _, f := range r.frames {
		if f.comp != tile || f.at.Before(from) || (!to.IsZero() && !f.at.Before(to)) {
			continue
		}
		typ := f.typ
		if typ == "deployments" {
			var d struct {
				Data struct{ Op, Phase string }
			}
			_ = json.Unmarshal([]byte(f.raw), &d)
			switch {
			case d.Data.Op == "build" && d.Data.Phase == "start":
				typ = "build-start"
			case d.Data.Op == "reload":
				typ = "reload"
			}
		}
		if slices.Contains(types, typ) {
			out = append(out, f)
		}
	}
	return out
}

// usage is the person's connector usage today: requests, tokens in, out,
// cached.
type taUsage struct{ Requests, In, Out, Cached int64 }

func (r *taRig) usage() taUsage {
	var o struct {
		Rows []struct {
			Requests, InputTokens, OutputTokens, CachedTokens int64
		}
	}
	res := r.d.Call(r.t, "GET", "/api/xbin/llm/usage?period=day&user="+taUser, nil)
	if res.Status != 200 {
		r.t.Logf("usage: %d %s", res.Status, res)
		return taUsage{}
	}
	_ = json.Unmarshal(res.Body, &o)
	var u taUsage
	for _, row := range o.Rows {
		u.Requests += row.Requests
		u.In += row.InputTokens
		u.Out += row.OutputTokens
		u.Cached += row.CachedTokens
	}
	return u
}

func (u taUsage) minus(v taUsage) taUsage {
	return taUsage{u.Requests - v.Requests, u.In - v.In, u.Out - v.Out, u.Cached - v.Cached}
}

// taCgroup is a delegated cgroup for xbind when the test binary runs alone
// in a delegated scope (systemd-run --user --scope -p Delegate=yes on the
// compiled test binary): the binary moves into a leaf of its own and the
// controllers are enabled for the scope's children, as test/limits does.
func taCgroup() (dir, why string) {
	b, err := os.ReadFile("/proc/self/cgroup")
	rel, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "0::")
	if err != nil || !ok {
		return "", "no cgroup v2 path"
	}
	scope := filepath.Join("/sys/fs/cgroup", rel)
	procs, _ := os.ReadFile(filepath.Join(scope, "cgroup.procs"))
	if f := strings.Fields(string(procs)); len(f) != 1 || f[0] != strconv.Itoa(os.Getpid()) {
		return "", "the test binary isn't alone in its cgroup " + rel
	}
	runner := filepath.Join(scope, "runner")
	if err := os.Mkdir(runner, 0o755); err != nil && !os.IsExist(err) {
		return "", "its cgroup isn't writable: " + err.Error()
	}
	if err := os.WriteFile(filepath.Join(runner, "cgroup.procs"), []byte(strconv.Itoa(os.Getpid())), 0o644); err != nil {
		return "", "can't move the test binary into a leaf: " + err.Error()
	}
	sc := filepath.Join(scope, "cgroup.subtree_control")
	_ = os.WriteFile(sc, []byte("+cpu +memory +pids"), 0o644)
	if c, _ := os.ReadFile(sc); !strings.Contains(string(c), "memory") {
		return "", "the memory controller isn't delegated"
	}
	dir = filepath.Join(scope, "xbind")
	if err := os.Mkdir(dir, 0o755); err != nil && !os.IsExist(err) {
		return "", err.Error()
	}
	return dir, ""
}

// taPrune removes dir's empty cgroups bottom-up, and dir.
func taPrune(dir string) {
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if e.IsDir() {
			taPrune(filepath.Join(dir, e.Name()))
		}
	}
	_ = os.Remove(dir)
}

// leafPeak is a session leaf's memory.peak (0: none). xbind moved itself
// into <cgroup>/init and made its leaves beside it.
func (r *taRig) leafPeak(session string) int64 {
	if r.cgroup == "" {
		return 0
	}
	b, err := os.ReadFile(filepath.Join(r.cgroup, "comp-term-"+session, "memory.peak"))
	if err != nil {
		return 0
	}
	n, _ := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	return n
}

// taMem is a session's memory now: its sandbox as xbind's sampler reads it
// (the cgroup leaf's memory.current where xbind has one, else the RSS of
// its process tree) and the coding agent's own processes (RSS now and its
// peak, VmHWM, summed over them) from /proc.
type taMem struct {
	Sandbox, AgentRSS, AgentHWM int64
	LeafPeak                    int64 // the leaf's memory.peak (cgroup)
	Scope                       string
	Cgroup                      bool
}

func (r *taRig) mem(session string) taMem {
	var o struct {
		Cgroup    bool
		Sandboxes []struct {
			ID, Kind string
			PID      int
			Leaf     string
			Stats    *struct {
				Mem   int64
				Scope string
			}
		}
	}
	res := r.d.Call(r.t, "GET", "/api/xbin/sandboxes", nil)
	if res.Status != 200 {
		return taMem{}
	}
	_ = json.Unmarshal(res.Body, &o)
	m := taMem{Cgroup: o.Cgroup}
	for _, s := range o.Sandboxes {
		if s.ID != session {
			continue
		}
		if s.Stats != nil {
			m.Sandbox, m.Scope = s.Stats.Mem, s.Stats.Scope
			if s.Leaf != "" {
				m.Scope += " (leaf)"
			}
		}
		m.AgentRSS, m.AgentHWM = agentProcMem(s.PID)
	}
	m.LeafPeak = r.leafPeak(session)
	return m
}

// procTree is root and its descendants, from /proc's parent links.
func procTree(root int) []int {
	if root <= 0 {
		return nil
	}
	kids := map[int][]int{}
	ents, _ := os.ReadDir("/proc")
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		s := string(b)
		i := strings.LastIndexByte(s, ')')
		if i < 0 {
			continue
		}
		if f := strings.Fields(s[i+1:]); len(f) > 1 {
			pp, _ := strconv.Atoi(f[1])
			kids[pp] = append(kids[pp], pid)
		}
	}
	out := []int{root}
	for i := 0; i < len(out); i++ {
		out = append(out, kids[out[i]]...)
	}
	return out
}

// agentProcMem sums VmRSS and VmHWM of the coding agents' processes under
// root: the program a session runs (xbin-agent, opencode, codex, node…)
// and its own children that are the agent too — not the commands it runs.
func agentProcMem(root int) (rss, hwm int64) {
	field := func(pid int, name string) int64 {
		b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(l, name+":") {
				if f := strings.Fields(l); len(f) >= 2 {
					n, _ := strconv.ParseInt(f[1], 10, 64)
					return n << 10
				}
			}
		}
		return 0
	}
	for _, pid := range procTree(root) {
		b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
		c := strings.ReplaceAll(string(b), "\x00", " ")
		for _, w := range []string{"xbin-agent", "opencode", "codex", "claude", "gemini"} {
			if strings.Contains(c, w) {
				rss += field(pid, "VmRSS")
				hwm += field(pid, "VmHWM")
				break
			}
		}
	}
	return rss, hwm
}

// agentEnvModels is XBIN_LLM_MODELS as xbind gave it to the xbin Agent
// process under root ("" none found): only that variable is read out of
// the environment (the session's key beside it is never kept).
func agentEnvModels(root int) string {
	for _, pid := range procTree(root) {
		b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid))
		for _, kv := range strings.Split(string(b), "\x00") {
			if v, ok := strings.CutPrefix(kv, "XBIN_LLM_MODELS="); ok {
				return v
			}
		}
	}
	return ""
}

// keep writes a file of the run's, refusing one that holds the key.
func (r *taRig) keep(name string, b []byte) {
	if r.key != "" && bytes.Contains(b, []byte(r.key)) {
		r.t.Errorf("%s holds the upstream's key — not kept", name)
		return
	}
	if err := os.WriteFile(filepath.Join(r.out, name), b, 0o644); err != nil {
		r.t.Error(err)
	}
}

// taRow is a scenario's line in the table.
type taRow struct {
	Scenario, Provider, What string
	Grade                    string // pass | partial | fail
	Evidence                 []string
	Notes                    []string
	WallSec, TurnSec         int
	Requests, In, Out        int64
	Cached                   int64
	MemPeak, MemIdle         int64 // the sandbox (cgroup leaf or process tree)
	AgentPeak, AgentIdle     int64 // the agent's own processes (VmHWM, VmRSS)
	MemScope                 string
	Builds, BuildsAfter      int
	Files                    []string
}

func (r *taRig) addRow(row taRow) {
	b, _ := json.Marshal(row)
	f, err := os.OpenFile(filepath.Join(r.out, "rows.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err == nil {
		_, _ = f.Write(append(b, '\n'))
		f.Close()
	}
}

// writeTable is table.md from every row in rows.jsonl (earlier runs' too:
// a scenario rerun replaces its row).
func (r *taRig) writeTable() {
	raw, _ := os.ReadFile(filepath.Join(r.out, "rows.jsonl"))
	byID := map[string]taRow{}
	var order []string
	for _, l := range strings.Split(string(raw), "\n") {
		var row taRow
		if json.Unmarshal([]byte(l), &row) != nil || row.Scenario == "" {
			continue
		}
		if _, ok := byID[row.Scenario]; !ok {
			order = append(order, row.Scenario)
		}
		byID[row.Scenario] = row
	}
	mib := func(b int64) string {
		if b <= 0 {
			return "–"
		}
		return fmt.Sprintf("%.0f", float64(b)/(1<<20))
	}
	var b strings.Builder
	b.WriteString("| scenario | agent | grade | wall s | turn s | calls | in tok | cached | out tok | sandbox peak/idle MiB | agent peak/idle MiB | builds (turn+after) | evidence |\n|---|---|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, id := range order {
		row := byID[id]
		fmt.Fprintf(&b, "| %s | %s | %s | %d | %d | %d | %d | %d | %d | %s/%s | %s/%s | %d+%d | %s |\n", row.Scenario, row.Provider, row.Grade,
			row.WallSec, row.TurnSec, row.Requests, row.In, row.Cached, row.Out, mib(row.MemPeak), mib(row.MemIdle), mib(row.AgentPeak), mib(row.AgentIdle),
			row.Builds, row.BuildsAfter, strings.ReplaceAll(strings.Join(append(row.Evidence, row.Notes...), "; "), "|", "/"))
	}
	r.keep("table.md", []byte(b.String()))
}
