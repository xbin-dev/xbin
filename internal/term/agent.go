package term

// AGENT SESSIONS (D74): a terminal session whose sandbox runs a coding-agent
// CLI instead of a shell. The sandbox is the shell's (same mounts, home,
// net scope, tile token); the entry is the daemon's own bx bound in as
// `bx __agent-host` (internal/agent/host), which spawns the agent from the
// first frame we send and proxies ACP between us and it — its stdio are
// pipes, there is no PTY and no socket client. The driver
// (internal/agent/acp) turns the protocol into agent.Events; agentPump
// numbers them into the session's log (replay by cursor) and hands each to
// Manager.OnEvent (the live `session` event). Prompts, cancels and
// permission answers come through the Manager from the API; any client may
// answer a permission — the first wins. The agent authenticates from the
// session's per-user $HOME (D6) — the same home a shell terminal gets, so a
// `claude auth login` / `codex login` / … done once in a terminal serves the
// agent on every tile. There are no provider keys in the tile vault. With an
// LLM connector configured the CLI may be pointed at it instead, with a key
// of the session's own (llmhook.go).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/agent/acp"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/sandbox/relay"
	"github.com/xbin-dev/xbin/internal/termwire"
	"github.com/xbin-dev/xbin/internal/util"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// Session kinds (SessionInfo.kind).
const (
	KindShell = "shell"
	KindAgent = "agent"
)

const (
	agentHostPath = "/opt/xbin/bin/bx" // where the daemon's bx is bound inside an agent sandbox
	maxAgentText  = 64 << 10           // the session's text log (host stderr + notes)
	deltaCoalesce = 32 * time.Millisecond
)

// Version is what the driver reports to the agent as the client version
// (set by boot).
var Version = "dev"

// Errors the API maps to statuses.
var (
	ErrNoSession    = errors.New("no such session")
	ErrNotAgent     = errors.New("not an agent session")
	ErrNoPermission = errors.New("no such pending permission")
	ErrNoQuestion   = errors.New("no such pending question")
	ErrForbidden    = errors.New("forbidden")
	errLimit        = errors.New("")
)

// agentState is the agent half of a KindAgent session.
type agentState struct {
	drv      agent.Driver
	dev      *deviceSignin // a device-code sign-in on this session, under mu (signindevice.go)
	log      *agent.Log
	perms    *agent.Permissions
	provider agent.Provider
	ready    chan struct{} // closed once the driver's Start returned
	never    chan struct{} // closed when the session ended before its driver started: the pump ends it
	done     chan struct{} // closed once the pump ended (the session is over)
	gone     chan struct{} // closed after the teardown: history saved, layer released, row removed
	mu       sync.Mutex
	startErr error
	ends     endWords // what its last status says, where it was ended by somebody else (endedby.go)
	mode     string
	// pendingMode: a mode a client asked for (AgentSetOption) that the agent
	// hasn't reported yet — what the session may be in by its next turn: a
	// message of the person's agent is judged on both (D250 re-review 4b)
	pendingMode string
	// returned: the last held messages of a person's workspace agent that
	// were not delivered (agentqueue.go) — what its next status read tells
	// it, once (D250 re-review 4a)
	returned  []Returned
	model     string // the agent's current model option, when it exposes one
	status    string
	turn      uint64
	text      []byte
	own       map[string]bool     // the log's lines that are xbind's own notes (note, agentstart.go): never what the agent wrote
	acpID     string              // the agent's own session id (after the handshake)
	loadable  bool                // the agent can reopen acpID later (session/load) — resume
	resumed   string              // the history entry this session reopened (superseded when this one is saved)
	snap      *snapper            // files.changed snapshots of the tile (agentdiff.go); nil = off
	published sdkacp.Summary      // the last summary handed to OnStatus (agentstatus.go)
	prompting atomic.Bool         // a prompt is being taken (ReservePrompt)
	attachDir string              // the daemon's attachments dir (isolation off), removed with the session
	doorDir   string              // the door's socket directory (isolation off, agentdoor.go), removed with the session
	replay    replayState         // a resume's replay, logged but not published one by one (agentpage.go); under mu
	queue     []queueItem         // messages held for the running turn's end (agentqueue.go, D197); under mu
	flushing  bool                // the queue is being sent as a prompt; under mu
	queueing  atomic.Bool         // a message for the queue is being taken (ReserveQueue)
	det       sdkacp.DetachedTurn // a turn the agent runs on its own (agentdetached.go); under mu
	statusMu  sync.Mutex          // a status's logging, one step against det's begin (logEvent, beginDetached); before mu
	quiet     *time.Timer         // looks at det's deadline; under mu
	detEnding bool                // endDetached is logging det's end: it still runs until its idle (under mu)
	said      []byte              // the tail of what the agent wrote since its last prompt (agentstatus.go); under mu
	okTurns   uint64              // turns that ended neither in an error nor cancelled (agentstatus.go AgentTurnsOK); under mu
	llm       *llmSession         // the session's hold on the LLM connector (llmhook.go); nil = none
	llmChoice string              // the session's own choice of who serves it, kept for a restart
	redact    func(string) string // masks the session's saved sign-in in a log line (signin.go); nil = none
	signin    *sessionSignin      // the session's sign-in and the saved one it carries (signin.go); under the Session's mu
	wait      bool                // a workspace agent's session whose coding agent says it is signed out (signinwait.go); under mu
	brief     *briefHold          // the brief of a workspace agent's start, until a turn of it ran (signinwait.go); under mu
	pubWait   bool                // wait as last handed to OnStatus (agentstatus.go); under mu
	exit      *agentExit          // how its process ended, for a start that failed (agentstart.go)
	hold      turnHold            // its hold on its tile while it works (agenthold.go, D344)
	sub       *subNode            // its place among sub-agents: a parent's children, a child's parent (subagent.go, D345); under subMu
	job       string              // the scheduled job it is a run of (AgentOpen.Job, D346), fixed at start
	kept      keptLog             // its log kept on disk as it goes (agentkept.go); under mu
	move      moveState           // its part in a restart (restartmove.go); under mu

	// titled: the session's name is its coding agent's own title (set below
	// when nobody had named it), not a person's or a start's words — a name
	// a person's agent is never shown for a session it didn't start (D321,
	// activity.go); a rename clears it
	titled atomic.Bool

	// killed: the session is being ended (Session.kill) — the turn that
	// ends with its agent flushes no held message into it (flushQueue):
	// they are dropped at the teardown, and said so (dropQueue)
	killed atomic.Bool

	// stopStart ends its start's wait for xbin Agent's program (spawn:
	// waitProgram) once the session is ended (kill): it goes then, not when
	// a development build it no longer needs is done
	stopStart context.CancelCauseFunc
}

func (st *agentState) logf(line string) {
	line = maskLLMKeys(line) // a hook that printed the environment (llmhook.go)
	if st.redact != nil {
		line = st.redact(line) // …or the saved sign-in (signin.go)
	}
	st.mu.Lock()
	line = st.dev.mask(line) // a device code that waits (signindevice.go)
	st.text = append(st.text, line...)
	st.text = append(st.text, '\n')
	if len(st.text) > maxAgentText {
		st.text = st.text[len(st.text)-maxAgentText:]
	}
	st.mu.Unlock()
}

// OpenAgent opens an agent session for p on a tile (the API's POST
// /term/sessions): the gates, the provider and mode, then createAgent.
// The int is the HTTP status for a refusal.
func (m *Manager) OpenAgent(p auth.Principal, cwd, netMode, providerID, mode, name, resume string, options map[string]string) (SessionInfo, int, error) {
	return m.OpenAgentWith(p, AgentOpen{Cwd: cwd, Net: netMode, Provider: providerID, Mode: mode, Name: name, Resume: resume, Options: options})
}

// AgentOpen is everything an agent session opens with: where, the
// sandbox's pickers (the same as a shell's: network scope, tile-API access,
// GPU), the target deployment, the provider and its mode/settings, a name, a
// past session to resume.
type AgentOpen struct {
	Cwd, Net, GPU, Provider, Mode, Name, Resume string
	Tiles                                       []string // every tile of a session on several, Cwd's among them or not (several.go); a resume's nil: the ones it had
	NoAPI                                       bool     // a code-only sandbox: no terminal token (api=0 on a shell)
	VM                                          bool     // a VM sandbox (vm.go)
	Options                                     map[string]string
	// Deployment is the requested target (D127p), from ?deployment=: a deployment
	// of the tile, "" for the default (target.go). A resumed session doesn't
	// take its history entry's: the client names it again.
	Deployment string
	// LLM is the session's own choice of who serves its model calls where
	// the workspace has an LLM connector: "connector", "own", or "" — the
	// person's saved default, then the workspace's (llmhook.go).
	LLM string
	// Signin is the session's own choice of saved sign-in (signin.go): ""
	// (the person's default for the harness), "none", or a sign-in's id.
	Signin   string
	signinBy string    // a restart: "card" | "switch" — its person chose Signin for this session (signinbind.go, signinswitch.go)
	masks    *redactor // a switch: the masks of the session it replaces (signinswitch.go)
	// Delegate says how a delegate's open was authorised (delegate.go): the
	// server's delegate gate fills it; nil for everyone else, and a
	// delegate's open without it is refused.
	Delegate *DelegateStart
	origin   string // a restart: the session's origin carries over
	// HomeAsk: the client asks its person which home first (POST
	// /term/sessions {home: "ask"}, D255): with no answer the open is
	// NeedsHomeError (409) and nothing starts
	HomeAsk bool
	// home: a restart — the mode of the session it restarts: on the tile's
	// fresh home it stays on it (home.go)
	home string
	// replaces: a restart — the session it ends first; admitted by the
	// restart itself, or xbind's own (sessiontoken.go)
	replaces *Session
	sub      *subOpen    // a sub-agent's start: its parent, what it runs on (subagent.go, D345)
	Job      string      // the scheduled job it is a run of (internal/agentjobs, D346): xbind's scheduler sets it, never a request
	gone     []string    // a resume: the tiles it had that are no longer there
	from     *goesOnFrom // a restart: what it takes over from the session it replaces (restartmove.go)
}

// OpenAgentWith is OpenAgent with the sandbox pickers.
func (m *Manager) OpenAgentWith(p auth.Principal, a AgentOpen) (SessionInfo, int, error) {
	cwd, netMode, providerID, mode, name, resume, options := a.Cwd, a.Net, a.Provider, a.Mode, a.Name, a.Resume, a.Options
	if cwd == "" {
		return SessionInfo{}, 403, errors.New("an agent session runs on a tile — pass cwd")
	}
	_, rel, err := util.SafeJoin(m.Root, cwd)
	tile := ""
	if err == nil && rel != "" {
		var why string
		if tile, why = m.sessionTile(rel); why != "" { // the level, rules and target are the tile's (sessiondir.go)
			return SessionInfo{}, 403, errors.New(why)
		}
	}
	if by := m.minterOf(p); err != nil || rel == "" || !m.mayOpenOn(p, tile, by) {
		return SessionInfo{}, 403, a.refused(tile, m.noLevel(p, tile, by))
	}
	ceil, err := m.tokenCeiling(p, a.replaces) // a session's own token: no more than its session has (sessiontoken.go)
	if err != nil {
		return SessionInfo{}, 403, err
	}
	// resume: reopen one of the caller's past sessions on this tile
	// (history.go) — its provider, mode and name carry over; the agent must
	// have advertised loadSession, else 409 and the UI offers a fresh start
	var resumeID string
	var resumeFrom *HistoryMeta
	var fromPart bool // the entry is partition history (resumeHere)
	if resume != "" {
		var meta HistoryMeta
		meta, fromPart, err = m.historyMetaFrom(a.history(p), resume)
		if err != nil {
			return SessionInfo{}, 404, fmt.Errorf("no such past session %q", resume)
		}
		if f := m.HistoryHomeFilter(p); f != nil && !f(meta) { // a session's own token: only its own kind of home (home.go)
			return SessionInfo{}, 404, fmt.Errorf("no such past session %q", resume)
		}
		if err := m.mayResume(p, meta, ceil); err != nil { // of the tiles it had, whatever this start names (severalhist.go)
			return SessionInfo{}, 403, err
		}
		if meta.Cwd != rel {
			return SessionInfo{}, 400, errors.New("a past session resumes on the tile it ran on")
		}
		if !meta.Loadable || meta.ACPSessionID == "" {
			return SessionInfo{}, 409, agent.ErrResumeUnsupported
		}
		providerID, resumeID = meta.Provider, meta.ACPSessionID
		resumeFrom = &meta
		if mode == "" && p.Agent == "" { // a delegate's mode is its ticket's or the person's preference
			mode = meta.Mode
		}
		if name == "" {
			name = meta.Name
		}
		a.recorded(m, meta) // the tiles it had, when the start names none (severalopen.go)
	}
	set, err := m.openSet(p, tile, a.Tiles, ceil)
	if err != nil {
		return SessionInfo{}, 403, err
	}
	if resumeFrom != nil {
		if why := m.ResumeGone(p, resumeFrom.on(set)); why != "" { // nothing for its session/load to find (resumehome.go)
			return SessionInfo{}, 409, resumeGoneErr(why)
		}
	}
	prov, ok := agent.Lookup(providerID)
	if !ok {
		return SessionInfo{}, 400, fmt.Errorf("unknown provider %q (GET /api/xbin/agent/providers lists them)", providerID)
	}
	if p.Agent != "" { // a person's workspace agent: narrowed beyond the person's own gates (delegate.go)
		var why string
		if mode, netMode, why = m.delegateOpen(p, &a, set, prov, mode, netMode, resumeFrom); why != "" {
			return SessionInfo{}, 403, errors.New(why)
		}
	}
	if mode, err = prov.ResolveMode(mode); err != nil {
		return SessionInfo{}, 400, err
	}
	if d := a.Delegate; p.Agent != "" && d != nil && d.Approved && (d.Provider != prov.ID || d.Mode != mode) {
		// what would open now isn't what the person was shown (the history
		// entry it resumes changed, or the catalog did)
		return SessionInfo{}, 403, fmt.Errorf("a workspace agent opens exactly the session its person approved (%s in mode %s): this would be %s in mode %s — ask again",
			d.Provider, d.Mode, prov.ID, mode)
	}
	if err := m.harnessesAllowed(p, set, prov.ID); err != nil { // the tile's orgs' harness rules (D229)
		if resume != "" {
			return SessionInfo{}, 403, fmt.Errorf("this session can't be resumed here any more: %w", err)
		}
		return SessionInfo{}, 403, err
	}
	if m.BxPath == "" {
		return SessionInfo{}, 503, errors.New("agent sessions need the bx binary the daemon could not find at startup (build it: CGO_ENABLED=0 go build -o bin/bx ./cmd/bx, or set XBIN_BIN)")
	}
	if a.replaces == nil { // (a restart was admitted before its session ended, or is xbind's own)
		release, err := m.admitTokenOpen(p, nil) // a session token's limits (sessiontoken.go)
		if err != nil {
			return SessionInfo{}, tokenLimitCode(err), err
		}
		defer release()
	}
	a.Net = netMode // (a delegate's, as delegateOpen settled it)
	o := m.agentOpts(p, tile, a, resumeFrom != nil && keepsHome(resumeFrom.Home), ceil, set.others...)
	o.from = a.from
	if o.homeAsk = a.HomeAsk; o.homeAsk && o.home.ask { // nothing started: the client asks its person (D255)
		return SessionInfo{}, 409, &NeedsHomeError{Question: o.home.trust}
	}
	if code, err := m.pickTarget(p, &o, tile, a.Deployment); err != nil {
		return SessionInfo{}, code, err
	}
	if code, err := m.llmGate(&o, tile, prov, a.LLM, options); err != nil { // who serves its model calls (llmhook.go)
		return SessionInfo{}, code, err
	}
	if code, err := m.pickPartition(p, &o, tile); err != nil { // partition.go
		return SessionInfo{}, code, err
	}
	// the person's saved sign-in for the harness, and whether the rule lets
	// it into this session (signin.go) — after the partition is known
	o.signin = m.signinPlanFor(p, o, rel, prov, a.Signin, m.credentialRule(o, rel, prov.ID, o.llmChoice).Forced, a.LLM == sdkacp.UseConnector, a.Delegate)
	o.signin.past = resumeFrom != nil && resumeFrom.Signin // its transcript comes back with it
	o.signin.by, o.signin.masks = a.signinBy, a.masks
	if o.signin.bound && (o.signin.saved == nil || o.signin.why != "") {
		// its person approved a start that uses their saved sign-in: it
		// opens with that one, or not at all
		m.partOpened(&o)
		return SessionInfo{}, 403, fmt.Errorf("a workspace agent opens exactly the session its person approved, and that one used their saved %s sign-in, which can't go in now (%s) — ask again", prov.Name, o.signin.why)
	}
	if a.Signin != "" && a.Signin != SigninNone && o.signin.saved == nil {
		m.partOpened(&o)
		return SessionInfo{}, 404, errors.New("signin: you have no such saved sign-in for " + prov.Name + " (GET /api/xbin/agent/signins lists them)")
	}
	if code, err := m.resumeHere(resume, fromPart, o); err != nil { // partition.go
		m.partOpened(&o)
		return SessionInfo{}, code, err
	}
	s, err := m.createAgent(o, prov, mode, options, resumeID, resume, a.Job)
	m.partOpened(&o) // registered or failed: a stop sees it now (partitionhold.go)
	if err != nil {
		return SessionInfo{}, openCode(err), err
	}
	m.sayGone(s, a.gone)
	if name != "" {
		m.Rename(s.ID, name)
	}
	return m.row(s), 200, nil
}

// HarnessAllowed answers why an agent session of harness may not open on
// tile for p (AgentGate: the tile's orgs' harness rules, D229), nil when it
// may — and always nil with no gate installed.
func (m *Manager) HarnessAllowed(p auth.Principal, tile, harness string) error {
	if m.AgentGate == nil {
		return nil
	}
	return m.AgentGate(p, tile, harness)
}

// Info is one session's directory row.
func (m *Manager) Info(id string) (SessionInfo, bool) {
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	if s == nil {
		return SessionInfo{}, false
	}
	return m.row(s), true
}

// onAgentConfig sees each agent session's driver config (tests);
// onAgentStart is told a session's driver is about to start — the moment
// its first frame, with any saved sign-in, goes into the sandbox.
var (
	onAgentConfig func(agent.Config)
	onAgentStart  func(id string)
)

// createAgent is create() for the agent kind: pipes instead of a PTY, the
// driver started in the background (the session reports `starting` until
// the handshake is done — a prompt waits for it).
func (m *Manager) createAgent(o openOpts, prov agent.Provider, mode string, options map[string]string, resumeID, resumed, job string) (*Session, error) {
	dir, rel, homeDir, token, revokeTok, err := m.prepare(&o)
	if err != nil {
		return nil, err
	}
	o.launch = &sbxLaunch{}
	id := o.newID() // before its LLM key: the key names the session (llmtrace.go, D354)
	o.sessionID = id
	if revokeTok, err = m.llmArm(&o, o.onTile(rel), &prov, revokeTok); err != nil { // the session's LLM key, ended with its token (llmhook.go)
		revokeTok()
		return nil, err
	}
	start := o.startDir(dir, homeDir) // $HOME on a partitioned tile (partition.go)
	cmd, cleanup, postStart, envKey, env, err := m.shellCmd(start, rel, homeDir, token, o)
	if err != nil {
		revokeTok()
		m.sbxFail(o, o.onTile(rel), err)
		return nil, err
	}
	// A prompt's files (agent/host/attach.go): in a sandbox they go to its
	// own /tmp, a tmpfs that dies with it. With isolation off the host is a
	// plain child sharing xbind's /tmp and is SIGKILLed at the end, so the
	// daemon owns the directory and removes it with the session.
	attachDir := ""
	if !m.Isolate {
		if d, err := os.MkdirTemp("", "xbin-attachments-"); err == nil {
			attachDir = d
			sandboxCleanup := cleanup
			cleanup = func() { sandboxCleanup(); _ = os.RemoveAll(d) }
		} else {
			slog.Warn("agent session: no attachments dir; the host makes its own", "err", err)
		}
	}
	fail := func(err error) (*Session, error) {
		cleanup()
		revokeTok()
		if envKey != "" {
			m.releaseEnv(envKey)
		}
		slog.Error("agent session spawn failed", "cwd", filepath.ToSlash(rel), "provider", prov.ID, "err", err)
		return nil, err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fail(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fail(err)
	}
	// its stderr: a pipe of xbind's own, read from the start on and never
	// closed by the wait for the process (agentstart.go readStderr)
	stderr, stderrW, err := os.Pipe()
	if err != nil {
		return fail(err)
	}
	cmd.Stderr = stderrW
	err = cmd.Start()
	_ = stderrW.Close() // the process has its own: the pipe ends with the last process that holds it
	if err != nil {
		_ = stderr.Close()
		m.sbxFail(o, o.onTile(rel), err)
		return fail(fmt.Errorf("spawn agent host: %w", err))
	}
	leaf := m.startLeaf(o, id, cmd.Process) // sbx.go: a VM's before the guest touches memory
	var rl *relay.Relay
	if postStart != nil {
		rl = postStart()
	}
	st := &agentState{log: agent.NewLog(0, 0), perms: agent.NewPermissions(), provider: prov,
		ready: make(chan struct{}), done: make(chan struct{}), gone: make(chan struct{}), mode: mode, status: agent.StatusStarting, resumed: resumed,
		attachDir: attachDir, replay: replayState{on: resumeID != ""}, llm: o.llm, llmChoice: o.llmChoice, exit: newAgentExit(stderr), job: job}
	o.from.into(st)
	startCtx, stopStart := context.WithCancelCause(context.Background()) // (before the session is visible: kill reads it)
	st.stopStart = stopStart
	s := &Session{
		ID: id, Cwd: rel, tile: o.onTile(rel), Net: o.net, cmd: cmd, kind: KindAgent, agent: st, pgid: postStart == nil, vm: o.vm,
		NetNote: o.netNote, Label: o.label, Scopes: o.scopes,
		cleanup: cleanup, leaf: leaf, relay: rl, envKey: envKey, homeKey: o.homeKey, token: token,
		baseOld: m.layerOutdated(envKey), gpu: o.gpu, api: o.api, target: o.target, part: o.part, byToken: o.byToken,
		origin: o.origin, others: o.others, severalNet: o.severalNet(),
		home: sessionHome{plan: o.home, dir: o.launch.homeDir, enc: o.launch.enc},
		born: time.Now(), hub: termwire.NewHub(0), // no terminal socket: the hub keeps its activity clock
	}
	st.snap = m.newSnaps(s, dir, func(e agent.Event) { s.logEvent(m, e) }) // one a tile (agentdiff_several.go)
	// the person's saved sign-in, taken for this session (signin.go): what
	// the session carries, and the spawn frame's part
	var signinSpawn *acp.SpawnSignin
	st.signin, signinSpawn = m.signinTake(o.signin, id, rel, prov, o.llm != nil && o.llm.token != "" && o.llm.rule == sdkacp.UseConnector)
	st.sub = o.sub.child(st)                                   // a sub-agent: linked to its parent before it is listed (subagent.go, D345)
	m.traceOpen(o, s, agentProv{id: prov.ID, name: prov.Name}) // its model requests kept, or not, before its agent starts (llmtrace.go, D354)
	if signinSpawn != nil && signinSpawn.KeyHome != nil && !m.Isolate {
		d, rm := keyHomeDir() // isolation off: the daemon owns the key's directory, as it does the attachments'
		signinSpawn.KeyHome.At = d
		sandboxCleanup := s.cleanup
		s.cleanup = func() { sandboxCleanup(); rm() }
	}
	st.redact = s.redact
	go st.exit.readStderr(st.logf) // its lines in its log, masked as every line is (agentstart.go)
	door := m.openDoor(s, prov)    // xbind's MCP server for the agent (agentdoor.go, D343)
	drv := acp.NewSessionFor(prov, func(h acp.HelloParams) {
		s.llmHello(m, h)    // who serves its model calls (llmhook.go)
		s.signinHello(m, h) // what it signs in with (signin.go)
	}, door.call, s.accountHook(m)) // its account and plan usage: its person's alone (agentaccount.go)
	st.drv = drv // before the session is visible: info() and the API read it
	if m.beforeRegister != nil {
		m.beforeRegister()
	}
	m.mu.Lock()
	m.sessions[s.ID] = s
	m.mu.Unlock()
	if resumeID != "" { // its replay is the conversation: kept from the start (agentkept.go)
		m.keepLog(s)
	}
	m.changed("open", s)
	unlist := m.register(s, o, leaf)
	if o.launch.baseMoved != "" { // D175: this start moved the tile's layer to the current base
		s.sayBaseMoved(m, m.sessionLayer(o, rel), o.movedLayer()) // the layer it moved: on a partitioned tile its person's (partition.go)
	}
	s.llmSay(m)        // why it runs without the workspace's LLM connector, when that needs saying (llmhook.go)
	s.sayHome(m, o)    // a session on a tile's fresh home says what that means (home.go)
	s.sayEncHome(m, o) // a home born for this session says where it is kept (enchome.go)
	s.sayFrom(m)       // what it goes on from, the last of these: it is what its person looks for (restartmove.go)
	if s.home.enc != nil {
		go m.watchEncHome(s, s.home.enc) // its home's hold going ends it, with the reason (enchome.go)
	}

	// The agent's env: the sandbox env (with the per-user $HOME the CLI reads
	// its login from) plus the provider's own non-secret knobs. No API keys —
	// the CLI authenticates from its home, exactly as a shell terminal does.
	// In a sandbox, what tells the CLI the directories the sandbox bounds
	// goes with it, in its env, argv or session/new (agentreach.go).
	reach := m.agentReach(prov, homeDir, m.otherTileDirs(start, o.set(rel).all())...)
	agentEnv := append([]string(nil), env...)
	for _, k := range sortedKeys(prov.Env) {
		agentEnv = append(agentEnv, k+"="+prov.Env[k])
	}
	for _, k := range sortedKeys(reach.Env) {
		agentEnv = append(agentEnv, k+"="+reach.Env[k])
	}
	agentEnv = append(agentEnv, door.env...)              // what it needs to start xbind's MCP server (agentdoor.go)
	agentEnv = append(agentEnv, m.programEnv(o, prov)...) // xbin Agent: what its person switched off (agentprog.go)
	spawn := func(ctx context.Context, cfg agent.Config) (*agent.Process, error) {
		if err := s.waitProgram(ctx, m, prov, o.program); err != nil { // xbin Agent's: a development build, said (agentprog.go)
			return nil, err
		}
		llm, err := m.llmSpawn(o, prov, cfg.Env) // the connector's environment, settled by the host (llmhook.go)
		if err != nil {
			return nil, err
		}
		// the saved sign-in rides this one frame, to the agent's process alone (signin.go)
		params, _ := json.Marshal(acp.SpawnParams{Argv: cfg.Argv, Env: cfg.Env, Cwd: start, AttachDir: attachDir, LLM: llm,
			Signin: signinSpawn, LoginFiles: prov.LoginFiles, MCPSock: door.sock})
		if err := acp.Encode(stdin, &acp.Message{Method: acp.MXbinSpawn, Params: params}); err != nil {
			return nil, err
		}
		return &agent.Process{Stdin: stdin, Stdout: stdout, Kill: s.kill}, nil // (its stderr is read already: readStderr)
	}
	cfgProv := prov
	if reach.SessionMeta != nil { // the provider's own _meta with the sandbox's additions (Claude Code's read rule)
		cfgProv.SessionMeta = reach.SessionMeta
	}
	cfg := agent.Config{Provider: cfgProv, Mode: mode, Options: options, ResumeID: resumeID, Cwd: start, Dirs: reach.Dirs, Env: agentEnv,
		Argv: o.program.argvFor(prov, reach.Args), Spawn: spawn,
		Perms: st.perms, Version: Version, Log: st.logf, Meta: map[string]string{"tile": o.onTile(rel)},
		// a session a person's workspace agent opened: its mode is the one
		// its person approved, and no option may move it (an agent's config
		// option of category mode is set after the mode; delegate.go)
		SkipModeOptions: o.origin != "",
		// a workspace agent's start is the harness and mode its person
		// approved (or their preference) or it isn't at all (acp.Config.Strict)
		Strict: o.origin != "",
		// a saved sign-in in its environment: the adapter's probe isn't
		// believed, a key it wants through authenticate is handed over
		Credential: s.signinCredential(m, prov, signinSpawn), MCPServers: door.servers}
	if onAgentConfig != nil {
		onAgentConfig(cfg)
	}
	st.never = make(chan struct{}) // closed when the session ends before its driver ever starts (below)
	go s.agentPump(m, func() {
		unlist()
		m.sbxExited(s, o.vm)
		m.remove(s.ID)
		m.changed("close", s)
		revokeTok()
		s.dropSignin() // its copy of the saved sign-in (signin.go)
		if envKey != "" {
			m.releaseEnv(envKey)
		}
		m.dropLeaf(leaf)
	})
	slog.Info("agent session created", "id", s.ID, "cwd", filepath.ToSlash(rel), "provider", prov.ID, "mode", mode, "net", o.net, "restricted", o.restricted)
	// judged BEFORE the driver starts: a sweep that ran while the sandbox
	// came up never saw this session (home.go registered), and the driver's
	// first frame carries the saved sign-in into the sandbox — it is not
	// sent to a session whose trust stopped holding in between
	if m.registered(s) {
		st.mu.Lock()
		st.startErr = errors.New("the session was ended as it started: what it was allowed changed while its sandbox came up")
		st.mu.Unlock()
		close(st.ready)
		close(st.never) // the pump tears the session down: no driver will close its events
		return s, nil
	}
	go func() {
		if onAgentStart != nil {
			onAgentStart(s.ID)
		}
		err := s.startFailed(drv.Start(startCtx, cfg)) // a process gone before it answered says why (agentstart.go)
		if err == nil {
			err = s.llmHeld(m) // only the connector may serve it: it is on it, or it ends (llmhook.go)
		}
		id, loadable := drv.Session()
		st.mu.Lock()
		st.startErr = err
		st.acpID, st.loadable = id, loadable
		st.mu.Unlock()
		close(st.ready)
	}()
	return s, nil
}

// agentPump drains the driver's events into the log and the hub, merging
// runs of message/thought deltas and of a tool call's output chunks (flushed
// after deltaCoalesce or on any other event) so a token burst or a chatty
// command is a few events, not hundreds — a slow /ws/events subscriber
// would otherwise be evicted, and the ring would hold minutes instead of
// hours. It owns the session's end: when the driver closes its channel the
// process is gone (or killed here), and the session is torn down like a
// shell's.
func (s *Session) agentPump(m *Manager, onExit func()) {
	st := s.agent
	var pend *agent.Event
	var pd delta
	var po sdkacp.OutputChunk
	var timer, stTimer <-chan time.Time // delta coalescing; status-change coalescing (agentstatus.go)
	flush := func() {
		if pend != nil {
			if pend.Type == agent.EvToolUpdate {
				pend.Data, _ = json.Marshal(po)
			} else {
				pend.Data, _ = json.Marshal(pd)
			}
			s.logEvent(m, *pend)
			pend = nil
		}
		timer = nil
	}
	for {
		select {
		case <-st.never: // ended before its driver started (createAgent): nothing was sent into the sandbox
			flush()
			goto ended
		case e, ok := <-st.drv.Events():
			if !ok {
				flush()
				goto ended
			}
			e = s.detachedEvent(m, e) // the agent's own turn goes on (agentdetached.go)
			if e.Type == agent.EvMessageDelta || e.Type == agent.EvThoughtDelta {
				var d delta
				_ = json.Unmarshal(e.Data, &d)
				if pend != nil && pend.Type == e.Type && pd.joins(d) {
					pd.Text += d.Text
					continue
				}
				flush()
				e2 := e
				pend, pd = &e2, d
				timer = time.After(deltaCoalesce)
				continue
			}
			if o, ok := outputChunk(e); ok {
				if pend != nil && pend.Type == agent.EvToolUpdate && po.Add(o) {
					continue
				}
				flush()
				e2 := e
				pend, po = &e2, o
				timer = time.After(deltaCoalesce)
				continue
			}
			flush()
			st.snap.expect(e) // before the event is visible: a page keeps its snapshot's call open (agentdiff.go)
			s.logEvent(m, st.lastWords(e))
			st.snap.observe(e)
			if stTimer == nil && movesStatus(e.Type) {
				stTimer = time.After(statusCoalesce)
			}
		case <-timer:
			flush()
		case <-stTimer:
			stTimer = nil
			s.publishStatus(m)
		}
	}
ended:
	s.letGo(m)                           // it holds its tile no more, whatever ended it (agenthold.go, D344)
	s.noteOOM(m)                         // a process of it killed at the memory cap is said, never silent (sbx.go, D306)
	s.stopDetached()                     // the agent's own turn ends with the session, unsaid (agentdetached.go)
	s.dropQueue(m, "the session ended")  // held messages go with it, said in the log (D197)
	s.endReplay(m)                       // a replay the session never finished (agentpage.go)
	s.endFlows(m)                        // …and the last view of a workflow that ran (agentflow.go)
	waitErr, waited := s.endedAtStart(m) // a coding agent gone before it answered says why on its last status (agentstart.go, D329)
	s.publishStatus(m)                   // the last word before the directory's close
	s.hub.End(termwire.Exit{})
	waitErr = s.killWaitUnless(waited, waitErr)
	if s.relay != nil {
		s.relay.Close()
	}
	if s.cleanup != nil {
		s.cleanup()
	}
	st.snap.close()
	s.sayNext(m) // its last event: the session it goes on as (restartmove.go)
	close(st.done)
	saved := m.saveHistory(s) // the transcript outlives the session (history.go: read back, resume)
	m.traceClose(s, saved)    // …and so does what it sent its model, with it (llmtrace.go, D354)
	m.noteUnsaved(s, saved)   // one never saved is noted (agentended.go)
	onExit()
	close(st.gone)
	slog.Info("agent session ended", "id", s.ID, "uptime", time.Since(s.born).Round(time.Second), "exit", exitString(waitErr))
	diedAtStart(s, "agent", waitErr) // its log is its person's (GET …/log): never in xbind's (term.go)
}

// logEvent numbers an event into the log, updates the session's summary
// fields from it, and publishes it.
func (s *Session) logEvent(m *Manager, e agent.Event) {
	// a saved sign-in is masked before the log, the hub or history see the
	// event — on the joined stream, so a piece may wait for the next one
	// (signinredact.go)
	for _, e := range s.redactEvents(e) {
		if e, ok := s.heard(e); ok { // (a replay: without what xbind had told the agent, restarttalk.go)
			s.logOne(m, e)
		}
	}
}

func (s *Session) logOne(m *Manager, e agent.Event) { s.logOneEnding(m, e, false) }

// logOneEnding is logOne; ends: e is the idle status that ends the agent's
// own turn (endDetached) — the turn stops under statusMu, with its idle, so
// no status of the client's is logged between the two (agentdetached.go).
func (s *Session) logOneEnding(m *Manager, e agent.Event, ends bool) {
	st := s.agent
	if e.Type == agent.EvStatus {
		st.statusMu.Lock() // unlocked once st.status says it (below)
		if ends {
			s.stopDetached()
		} else {
			e = s.restated(e) // the agent's own turn runs: not idle (agentdetached.go)
		}
	}
	ev := st.log.Append(e)
	st.noteSaid(e)          // its last line, for a status poll (agentstatus.go)
	defer s.noteWait(m, ev) // signed out, and the brief it holds for that (signinwait.go)
	renamed := false
	if e.Type == agent.EvStatus {
		var d struct {
			Status, CurrentMode, Title string
			Options                    []struct{ ID, CurrentValue string }
		}
		_ = json.Unmarshal(e.Data, &d)
		st.llmOptions(e.Data) // their categories, where a model option is checked (llmhook.go)
		st.mu.Lock()
		if d.Status != "" {
			st.status = d.Status
		}
		flush := sdkacp.TurnOver(d.Status) && (st.wishDueLocked() || st.queueStateLocked().Flush()) // the turn ended: what is held goes in (D197), or a restart that waited
		if d.CurrentMode != "" {
			st.mode = d.CurrentMode
			if st.pendingMode == d.CurrentMode {
				st.pendingMode = "" // reported: it is the mode now
			}
		}
		for _, o := range d.Options {
			if o.ID == "model" {
				st.model = o.CurrentValue
			}
		}
		st.mu.Unlock()
		st.statusMu.Unlock()
		// the agent's own title (most adapters generate one after the first
		// turn) names a tab the user has not named — it follows the user like
		// any name (D73) — never the sign-in's reserved one (purpose.go)
		if d.Title != "" && !ReservedName(d.Title) {
			s.mu.Lock()
			if s.name == "" {
				s.name, renamed = d.Title, true
				st.titled.Store(true)
			}
			s.mu.Unlock()
		}
		if flush {
			defer m.kickQueue(s) // after this status is logged: the queue's prompt follows it
		}
	}
	s.noteHold(m, e) // a turn opened or ended, the agent waits for the person, the queue moved (agenthold.go, D344)
	s.hub.Touch()
	if !s.replayed(m, ev) {
		s.publish(m, ev)
	}
	if renamed {
		m.changed("rename", s)
	}
}

// agentOf finds an agent session by id.
func (m *Manager) agentOf(id string) (*Session, *agentState, error) {
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	if s == nil {
		return nil, nil, ErrNoSession
	}
	if s.agent == nil {
		return nil, nil, ErrNotAgent
	}
	return s, s.agent, nil
}

// AgentPrompt starts a turn with the user's text; it waits for the
// handshake first (ctx bounds the wait). Returns the turn number.
// agent.ErrBusy while a turn runs.
func (m *Manager) AgentPrompt(ctx context.Context, id, text string) (uint64, error) {
	return m.AgentPromptWith(ctx, id, agent.Prompt{Text: text})
}

// ReservePrompt takes the session's one prompt slot before a prompt's
// body is read — its attachments are tens of MiB decoded — so a second
// prompt while one is being taken, or while a turn runs, is refused at
// once (agent.ErrBusy) instead of buffering its files first. The caller
// calls AgentPromptWith, then release. (The driver serializes prompts on
// its own; this bounds what concurrent requests hold in memory.)
func (m *Manager) ReservePrompt(id string) (release func(), err error) {
	_, st, err := m.agentOf(id)
	if err != nil {
		return nil, err
	}
	if st.busy() || !st.prompting.CompareAndSwap(false, true) {
		return nil, agent.ErrBusy
	}
	if st.closedTo() { // it is being opened again, or what came with it goes in first (restartmove.go)
		st.prompting.Store(false)
		return nil, agent.ErrBusy
	}
	return func() { st.prompting.Store(false) }, nil
}

// AgentPromptWith is AgentPrompt with attachments (agent.PrepareAttachments
// has normalised them).
func (m *Manager) AgentPromptWith(ctx context.Context, id string, p agent.Prompt) (uint64, error) {
	s, st, err := m.agentOf(id)
	if err != nil {
		return 0, err
	}
	select {
	case <-st.ready:
	case <-st.done:
		return 0, agent.ErrEnded
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	st.mu.Lock()
	startErr := st.startErr
	st.mu.Unlock()
	if startErr != nil {
		return 0, fmt.Errorf("the agent did not start: %w", startErr)
	}
	if !st.busy() { // (a refused prompt must not move a running turn's base)
		st.snap.turnStart(2 * time.Second) // the turn's base: edits made between turns are not the agent's
	}
	p.Before = st.before(p)                                                                // what its agent doesn't remember of the conversation (restarttalk.go)
	if err := s.takePrompt(m, func() error { return st.drv.Prompt(ctx, p) }); err != nil { // it works on its tile from here (agenthold.go, D344)
		return 0, err
	}
	st.mu.Lock()
	st.turn++
	turn := st.turn
	st.mu.Unlock()
	m.keepLog(s) // history keeps a session that took a prompt: its log is kept from now (agentkept.go)
	s.hub.Touch()
	return turn, nil
}

// AgentCancel interrupts the running turn (a no-op when idle) — the
// client's, or the agent's own (agentdetached.go).
func (m *Manager) AgentCancel(id string) error {
	s, _, err := m.agentOf(id)
	if err != nil {
		return err
	}
	return m.cancelTurn(s)
}

// AgentElicit answers a question the agent asked (elicitation.request):
// action accept (content = the form's values) | decline | cancel. The first
// answer wins; ErrNoQuestion after.
func (m *Manager) AgentElicit(id, eid, action string, content json.RawMessage, by string) error {
	s, st, err := m.agentOf(id)
	if err != nil {
		return err
	}
	s.answering(m) // the agent's own turn: the quiet time starts again (agentdetached.go)
	if err := st.drv.RespondElicitation(eid, action, content, by); err != nil {
		if errors.Is(err, agent.ErrNoElicitation) {
			return fmt.Errorf("%w: %s", ErrNoQuestion, eid)
		}
		return err
	}
	return nil
}

// AgentPermit answers pending permission pid with an option id or a
// decision (an option kind); by names the answerer. First answer wins:
// ErrNoPermission afterwards. An "always" that records a session rule also
// answers every other request of the session waiting that the rule covers
// — as the rule answers a later one, oldest first, each logged as
// answered by the rule (sdk/acp Permissions.Answer) — so every client
// sees them settled.
func (m *Manager) AgentPermit(id, pid, optionID, decision, by string) error {
	s, st, err := m.agentOf(id)
	if err != nil {
		return err
	}
	s.answering(m) // the agent's own turn: the quiet time starts again (agentdetached.go)
	ress, err := st.perms.Answer(pid, optionID, decision, by)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNoPermission, err)
	}
	var first error
	for _, res := range ress {
		if err := st.drv.RespondPermission(res); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// AgentEvents replays the log after cursor `since` (0 = from the start):
// the events, the next cursor, and whether the cursor predates the ring.
func (m *Manager) AgentEvents(id string, since uint64) (evs []agent.Event, next uint64, truncated bool, err error) {
	return m.AgentEventsAs(id, since, false)
}

// AgentEventsAs is AgentEvents, with refs the pictures by reference
// (agent/refs.go).
func (m *Manager) AgentEventsAs(id string, since uint64, refs bool) (evs []agent.Event, next uint64, truncated bool, err error) {
	_, st, err := m.agentOf(id)
	if err != nil {
		return nil, 0, false, err
	}
	if refs {
		evs, truncated = st.log.SinceByRef(since)
	} else {
		evs, truncated = st.log.Since(since)
	}
	next = since
	if n := len(evs); n > 0 {
		next = evs[n-1].Seq
	}
	return evs, next, truncated, nil
}

// AgentWait is the follow hook: a channel closed on the next logged event
// and one closed when the session ends. Take it BEFORE AgentEvents so no
// append slips between the replay and the wait.
func (m *Manager) AgentWait(id string) (next, done <-chan struct{}, err error) {
	_, st, err := m.agentOf(id)
	if err != nil {
		return nil, nil, err
	}
	return st.log.Wait(), st.done, nil
}

// AgentPending lists the unanswered permission requests.
func (m *Manager) AgentPending(id string) ([]agent.Pending, error) {
	_, st, err := m.agentOf(id)
	if err != nil {
		return nil, err
	}
	return st.perms.List(), nil
}

// AgentQuestions lists the unanswered questions (elicitation.request
// payloads), oldest first.
func (m *Manager) AgentQuestions(id string) ([]agent.Elicitation, error) {
	_, st, err := m.agentOf(id)
	if err != nil {
		return nil, err
	}
	return st.drv.PendingElicitations(), nil
}

// AgentLog is the session's text log (the host's stderr, the driver's
// notes) — for debugging a session that will not start.
func (m *Manager) AgentLog(id string) (string, error) {
	_, st, err := m.agentOf(id)
	if err != nil {
		return "", err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	return string(st.text), nil
}
