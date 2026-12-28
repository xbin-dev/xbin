package term

// analysissess.go — an analysis's hidden session (D356, stage B;
// docs/protocol/agents.md §The analysis session): xbin Agent's program in
// its analyst mode (XBIN_AGENT_MODE=analyst), started by xbind for one
// analysis and ended with it. Nothing else opens one: no route, flag or
// option of a session's start reaches this code, which is called only by
// an analysis's start (analysisStart, after the trace's gate admitted its
// person).
//
// What it may do, by construction:
//
//   - its sandbox holds nothing of the workspace: the base image (an
//     ephemeral upper), xbind's bx (the agent host and the door's relay)
//     and the program, read-only; no tile, no home, no instruction file;
//     its conversation is in the program's memory alone (the analyst mode
//     opens no database file), so nothing it read is written anywhere;
//   - network none, but the LLM connector's door (llmhook.go): its model
//     calls are made with a key minted for it, metered to the asker on the
//     target's tile; no tile API token, no xbind URL;
//   - one MCP server: the door, served here with its session described by
//     xbind (doorSession: the analysis id and its own id) — so its tools are
//     the analyst's, and only while the analysis runs;
//   - it is never a Session: never in m.sessions, so no list, directory,
//     status bar or history sees it, it holds no build (D344), says
//     nothing to anyone, and counts against no person's session limit —
//     bounded by the analyses' own limits instead (analysis.go);
//   - it asks nobody anything: a permission or a question it would ask is
//     refused here, and it ends when its analysis ends, or at
//     analysisHardLimit.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/agent/acp"
	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/sandbox/relay"
	"github.com/xbin-dev/xbin/internal/tracewire"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// analysisCwd is the hidden session's working directory: its sandbox's own
// /tmp (a tmpfs that dies with it).
const analysisCwd = "/tmp"

// runAnalysis is a's hidden session, from its start to its end.
func (m *Manager) runAnalysis(a *analysisRun) {
	ctx, cancel := context.WithTimeout(context.Background(), analysisHardLimit)
	defer cancel()
	go func() {
		select {
		case <-a.done: // ended from outside (stopped, its person gone, the vault): the session goes
			cancel()
		case <-ctx.Done():
		}
	}()
	sess, terr := m.startAnalysisSession(ctx, a)
	if terr != nil {
		m.endAnalysis(a, "error", terr.Message)
		return
	}
	a.mu.Lock()
	if a.status == "running" {
		a.stopSess = sess.end
	}
	a.mu.Unlock()
	defer sess.end()
	err := sess.turn(ctx, a)
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded) && a.running():
		m.analysisLeft(a, fmt.Sprintf("the analysis passed its time limit of %s and was ended", analysisHardLimit))
	case err != nil:
		m.analysisLeft(a, "the analyst failed: "+clipUnits(err.Error(), 300))
	default:
		m.analysisLeft(a, "")
	}
}

// analysisSession is a running hidden session.
type analysisSession struct {
	conn  *sdkacp.Conn
	door  agentDoor
	acpID string
	end   func()
}

// turn opens the session's conversation and runs its one turn: the task.
func (s *analysisSession) turn(ctx context.Context, a *analysisRun) error {
	start := sdkacp.TraceAnalystStart{Kind: a.kind, Nonce: a.nonce, Model: a.model, Calls: a.budget.Calls}
	var opened struct {
		SessionID string `json:"sessionId"`
	}
	params := map[string]any{"cwd": analysisCwd, "mcpServers": s.door.servers,
		"_meta": map[string]any{sdkacp.TraceAnalystMetaKey: start, "tokens": a.budget.Tokens}}
	if err := s.conn.CallCtx(ctx, sdkacp.MSessionNew, params, &opened); err != nil {
		return fmt.Errorf("its session did not open: %w", err)
	}
	s.acpID = opened.SessionID
	a.setProgress("reading the session")
	task := sdkacp.TraceAnalystTask(sdkacp.TraceTask{Kind: a.kind, Question: a.question, Call: a.target.Call, Tool: a.target.Tool, Msg: a.target.Msg,
		Part: a.target.Part, Start: a.target.Start, End: a.target.End, Calls: a.target.Calls, ReqCall: a.reqCall, Total: a.of.calls,
		MaxCalls: a.budget.Calls, MaxIn: a.budget.Tokens})
	var out json.RawMessage
	err := s.conn.CallCtx(ctx, sdkacp.MSessionPrompt, map[string]any{"sessionId": s.acpID,
		"prompt": []map[string]any{{"type": "text", "text": task}}}, &out)
	if err != nil && ctx.Err() == nil {
		return err
	}
	return nil
}

// startAnalysisSession starts a's hidden session: the connector's key for
// it, its sandbox, its door, xbin Agent's program in analyst mode, and the
// handshake.
func (m *Manager) startAnalysisSession(ctx context.Context, a *analysisRun) (*analysisSession, *tracewire.Error) {
	prov, ok := agent.Lookup(sdkacp.XbinAgentID)
	if !ok || !prov.HostProgram {
		return nil, tracewire.Errorf(tracewire.Unsupported, "this xbind has no xbin Agent to run an analysis")
	}
	o := openOpts{cwd: a.of.tile, tile: a.of.tile, net: NetNone, homeKey: a.of.home, userID: a.p.UserID, pin: pinOf(a.p), restricted: true,
		kind: KindAgent, others: a.of.others} // (for its models alone: the hidden session has none of their source, analysisCmd)
	o.sessionID = a.sid
	if _, err := m.llmGate(&o, a.of.tile, prov, sdkacp.UseConnector, nil); err != nil {
		return nil, tracewire.Errorf(tracewire.Unsupported, "an analysis runs on the workspace's LLM connector, and "+err.Error())
	}
	revokeKey, err := m.llmArm(&o, a.of.tile, &prov, func() {}) // the key names the hidden session: metered to the asker on the tile
	if err != nil || o.llm == nil || o.llm.token == "" {
		if revokeKey != nil {
			revokeKey()
		}
		why := "no key could be made for it"
		if err != nil {
			why = err.Error()
		}
		return nil, tracewire.Errorf(tracewire.Unsupported, "the workspace's LLM connector can't serve this analysis: "+why)
	}
	if o.program.why != "" {
		revokeKey()
		return nil, tracewire.Errorf(tracewire.Unsupported, prov.Name+", which runs an analysis, isn't available: "+o.program.why)
	}
	if o.program.pending {
		a.setProgress("waiting for xbin Agent's build")
		if _, err := m.XbinProgram.Wait(ctx); err != nil {
			revokeKey()
			return nil, tracewire.Errorf(tracewire.Unsupported, prov.Name+" can't start: "+err.Error())
		}
	}
	door, rmDoor, err := m.analysisDoor(a)
	if err != nil {
		revokeKey()
		return nil, &tracewire.Error{Message: "the analysis's door could not be made: " + err.Error()}
	}
	cmd, cleanup, post, env, err := m.analysisCmd(o)
	if err != nil {
		rmDoor()
		revokeKey()
		return nil, &tracewire.Error{Message: "the analysis's sandbox could not be started: " + err.Error()}
	}
	release := func() { cleanup(); rmDoor(); revokeKey() }
	stdin, err1 := cmd.StdinPipe()
	stdout, err2 := cmd.StdoutPipe()
	if err := errors.Join(err1, err2); err != nil {
		release()
		return nil, &tracewire.Error{Message: err.Error()}
	}
	cmd.Stderr = io.Discard // the program's own lines: never xbind's log (they may quote the session)
	cmd.WaitDelay = 3 * time.Second
	if err := cmd.Start(); err != nil {
		release()
		return nil, &tracewire.Error{Message: "the analysis's sandbox could not be started: " + err.Error()}
	}
	leaf := m.startLeaf(o, "analysis-"+a.sid, cmd.Process)
	var rl *relay.Relay
	if post != nil {
		rl = post() // the uid map; the relay that is the LLM door's and nothing else's
	}
	conn := sdkacp.NewConn(stdout, stdin)
	dc := &analysisDoorCalls{live: map[string]context.CancelFunc{}}
	conn.OnRequest = func(msg *sdkacp.Message) (any, *sdkacp.Error) { return m.analysisRequest(a, conn, dc, msg) }
	conn.OnNotify = func(msg *sdkacp.Message) { m.analysisNotify(a, dc, msg) }
	served := make(chan struct{})
	var once sync.Once
	end := func() {
		once.Do(func() {
			dc.cancelAll()
			_ = stdin.Close() // the host ends with its daemon's stdin; the program with the host
			select {
			case <-served:
			case <-time.After(3 * time.Second):
			}
			if !m.Isolate && cmd.Process != nil {
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // isolation off: the host leads its group
			}
			_ = cmd.Process.Kill()
			select {
			case <-served:
			case <-time.After(5 * time.Second):
			}
			_ = cmd.Wait()
			if rl != nil {
				rl.Close()
			}
			release()
			m.dropLeaf(leaf)
		})
	}
	go func() {
		_ = conn.Serve()
		close(served)
		go end()
	}()
	llm, err := m.llmSpawn(o, prov, env)
	if err != nil || llm == nil {
		end()
		why := "nothing could be rendered to point it at the connector"
		if err != nil {
			why = err.Error()
		}
		return nil, tracewire.Errorf(tracewire.Unsupported, "the analysis could not reach the workspace's LLM connector: "+why)
	}
	spawnEnv := append(append([]string(nil), env...), "XBIN_AGENT_MODE="+sdkacp.TraceAnalystMode)
	spawnEnv = append(spawnEnv, door.env...)
	params, _ := json.Marshal(acp.SpawnParams{Argv: o.program.argvFor(prov, nil), Env: spawnEnv, Cwd: analysisCwdFor(m, env), LLM: llm, MCPSock: door.sock})
	if err := acp.Encode(stdin, &acp.Message{Method: acp.MXbinSpawn, Params: params}); err != nil {
		end()
		return nil, &tracewire.Error{Message: "the analysis's session did not start: " + err.Error()}
	}
	var init sdkacp.InitializeResult
	if err := conn.CallCtx(ctx, sdkacp.MInitialize, sdkacp.InitializeParams{ProtocolVersion: sdkacp.ProtocolVersion,
		ClientInfo: &sdkacp.Info{Name: "xbin", Version: Version}}, &init); err != nil {
		end()
		return nil, &tracewire.Error{Message: "the analysis's session did not start: " + err.Error()}
	}
	if an, _ := init.Meta["analyst"].(map[string]any); an == nil {
		end()
		return nil, tracewire.Errorf(tracewire.Unsupported, prov.Name+" of this xbind runs no analysis")
	}
	return &analysisSession{conn: conn, door: door, end: end}, nil
}

// analysisCwdFor is the working directory the program is told: its
// sandbox's /tmp, or (isolation off) the home xbind made for it.
func analysisCwdFor(m *Manager, env []string) string {
	if m.Isolate {
		return analysisCwd
	}
	for i := len(env) - 1; i >= 0; i-- {
		if v, ok := strings.CutPrefix(env[i], "HOME="); ok {
			return v
		}
	}
	return os.TempDir()
}

// analysisDoor is the hidden session's door: the socket the agent host
// listens on (under the sandbox's private /tmp, or a 0700 directory of
// xbind's own with isolation off) and the one MCP server session/new names.
func (m *Manager) analysisDoor(a *analysisRun) (agentDoor, func(), error) {
	bx, rm := agentHostPath, func() {}
	var d agentDoor
	if m.Isolate {
		d.sock = filepath.Join("/tmp", "xbin-door-"+a.sid, doorSockName)
	} else {
		bx = m.BxPath
		dir, err := doorDir()
		if err != nil {
			return d, rm, err
		}
		d.sock, rm = filepath.Join(dir, doorSockName), func() { _ = os.RemoveAll(dir) }
	}
	d.servers = []acp.MCPServer{{Name: agenttools.ServerName, Command: bx, Args: []string{"__agent-mcp", "--sock", d.sock}, Env: []acp.EnvVar{}}}
	return d, rm, nil
}

// analysisCmd builds the hidden session's (unstarted) host: a sandbox of
// the base image alone — bx and the program bound read-only, an ephemeral
// upper, network none but the LLM door — or, with isolation off (the
// workspace has no sandbox at all), a child of xbind's in a directory of
// its own. env is the host's and the program's environment.
func (m *Manager) analysisCmd(o openOpts) (*exec.Cmd, func(), func() *relay.Relay, []string, error) {
	env := []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C.UTF-8", "TERM=dumb"}
	if !m.Isolate {
		home, err := os.MkdirTemp("", "xbin-analysis-") // 0700; nothing is written there (the program keeps its conversation in memory)
		if err != nil {
			return nil, nil, nil, nil, err
		}
		cmd := exec.Command(m.BxPath, "__agent-host") // exec-ok: isolation off — the workspace has no sandbox; every session's host is such a child
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Dir = home
		env = append(env, "HOME="+home)
		if m.Env != nil {
			for _, e := range m.Env() {
				if strings.HasPrefix(e, "XBIN_URL=") { // the connector's address for a child that shares xbind's network
					env = append(env, e)
				}
			}
		}
		cmd.Env = env
		return cmd, func() { _ = os.RemoveAll(home) }, nil, env, nil
	}
	if m.Rootfs == "" || !sandbox.Available() {
		return nil, nil, nil, nil, errors.New("isolation is on but there is no rootfs or user namespaces")
	}
	env = append(env, "HOME="+analysisCwd)
	binds := append([]sandbox.Bind{{Src: m.BxPath, Dst: agentHostPath, RO: true}}, o.program.binds()...) // bind-ok: the daemon's own bx and xbin Agent's program, nothing of the workspace
	spec := &sandbox.Spec{
		Lower: []string{m.Rootfs}, Binds: binds,
		Entry: agentHostPath, Argv: []string{"bx", "__agent-host"}, Env: env, Cwd: analysisCwd,
		HostUID: os.Getuid(), HostGID: os.Getgid(),
		Restricted: true, NoFollow: true, FollowBase: true, RootHint: termRootHint,
	}
	relayNet := m.llmDoorNet(o, spec) // network none, but the connector's door
	m.launching()
	cmd, h, err := sandbox.Launch(spec)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	post := func() *relay.Relay {
		if err := h.SetupUserns(); err != nil {
			slog.Warn("analysis sandbox: userns setup", "err", err)
		}
		if !relayNet || !h.NeedsRelay() {
			return nil
		}
		fd, err := h.RecvTUN()
		if err != nil {
			slog.Warn("analysis sandbox: no relay (the LLM door is closed)", "err", err)
			return nil
		}
		cfg := relay.Config{TunFD: fd, CloseTUN: true, Gateway: netip.MustParseAddr(sandbox.GatewayIP)}
		m.llmDoorRelay(o, &cfg) // one gateway port to the LLM-only listener, nothing else
		rl, err := relay.Start(cfg)
		if err != nil {
			slog.Warn("analysis sandbox: relay (the LLM door is closed)", "err", err)
			return nil
		}
		return rl
	}
	return cmd, h.Cleanup, post, env, nil
}

// analysisRequest answers what the hidden session's host or program asks:
// the door's calls (as the session xbind described), nothing else — a
// permission or a question is refused.
func (m *Manager) analysisRequest(a *analysisRun, conn *sdkacp.Conn, dc *analysisDoorCalls, msg *sdkacp.Message) (any, *sdkacp.Error) {
	switch msg.Method {
	case acp.MXbinMCP:
		var p acp.MCPParams
		if err := json.Unmarshal(msg.Params, &p); err != nil || p.Method == "" {
			return nil, &sdkacp.Error{Code: sdkacp.CodeInvalidParams, Message: "bad _xbin/mcp params"}
		}
		if m.AgentTools == nil {
			return nil, &sdkacp.Error{Code: sdkacp.CodeMethodNotFound, Message: "this xbind offers no tools"}
		}
		ctx, ok := dc.begin(msg.ID)
		if !ok {
			return nil, &sdkacp.Error{Code: -32603, Message: "too many xbin tool calls at once"}
		}
		id := msg.ID
		go func() {
			defer dc.finish(id)
			res, rerr := m.AgentTools.Serve(ctx, a.doorSession(), p.Method, p.Params)
			if rerr != nil {
				_ = conn.Reply(id, nil, &sdkacp.Error{Code: rerr.Code, Message: rerr.Message})
				return
			}
			_ = conn.Reply(id, res, nil)
		}()
		return nil, nil
	case sdkacp.MRequestPermission:
		return map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}, nil
	}
	return nil, &sdkacp.Error{Code: sdkacp.CodeMethodNotFound, Message: "method not found: " + msg.Method + " (an analysis asks nothing of anyone)"}
}

// analysisNotify takes what the hidden session says: each model call's
// usage (counted against the ceiling), a door call whose caller went away.
func (m *Manager) analysisNotify(a *analysisRun, dc *analysisDoorCalls, msg *sdkacp.Message) {
	switch msg.Method {
	case acp.MXbinMCPCancel:
		var p acp.MCPCancelParams
		if json.Unmarshal(msg.Params, &p) == nil {
			dc.cancel(p.ID)
		}
	case sdkacp.MSessionUpdate:
		var u struct {
			Update struct {
				SessionUpdate string                     `json:"sessionUpdate"`
				Used          int64                      `json:"used"`
				Meta          map[string]json.RawMessage `json:"_meta"`
			} `json:"update"`
		}
		if json.Unmarshal(msg.Params, &u) == nil && u.Update.SessionUpdate == sdkacp.UpUsage {
			in := u.Update.Used // (prompt and completion: an analyst that does not say its prompt's alone is counted by more)
			var an struct{ In *int64 }
			if json.Unmarshal(u.Update.Meta[sdkacp.TraceAnalystMetaKey], &an) == nil && an.In != nil {
				in = *an.In
			}
			m.countCall(a, max(in, 0))
		}
	}
}

// analysisDoorCalls are the hidden session's door calls in flight.
type analysisDoorCalls struct {
	mu   sync.Mutex
	live map[string]context.CancelFunc
	shut bool
}

const analysisDoorMax = 4

func (d *analysisDoorCalls) begin(id json.RawMessage) (context.Context, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.shut || len(d.live) >= analysisDoorMax {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	d.live[string(id)] = cancel
	return ctx, true
}

func (d *analysisDoorCalls) finish(id json.RawMessage) {
	d.mu.Lock()
	if c := d.live[string(id)]; c != nil {
		c()
		delete(d.live, string(id))
	}
	d.mu.Unlock()
}

func (d *analysisDoorCalls) cancel(id json.RawMessage) {
	d.mu.Lock()
	c := d.live[string(id)]
	d.mu.Unlock()
	if c != nil {
		c()
	}
}

func (d *analysisDoorCalls) cancelAll() {
	d.mu.Lock()
	d.shut = true
	for _, c := range d.live {
		c()
	}
	d.mu.Unlock()
}
