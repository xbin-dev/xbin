// Package term implements persistent PTY terminal sessions behind /ws/term.
//
// Sessions are the editing plane, scoped to the tile they're opened on
// (plans/terminal-tokens.md): shells run as the xbind unix user, cwd'd to the
// component's source directory, with a per-session XBIN_TOKEN that resolves to
// that TILE's element principal — self-admin plus the tile's approved grants,
// never the driving user's privilege. The root terminal (no cwd) is disabled.
// A session outlives its WebSocket — reattach by id replays bounded
// scrollback. Wire protocol in docs/protocol.md: binary frames are raw PTY
// bytes; text frames are JSON control messages (the session frame, the echo
// acks and pings the predictive echo needs, the exit) — internal/termwire,
// shared with the tile sandboxes' TTY execs; attach.go adapts a session to it.
package term

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/gpu"
	"github.com/xbin-dev/xbin/internal/harness"
	"github.com/xbin-dev/xbin/internal/homestore"
	"github.com/xbin-dev/xbin/internal/layers"
	"github.com/xbin-dev/xbin/internal/pty"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/sandbox/relay"
	"github.com/xbin-dev/xbin/internal/sbx"
	"github.com/xbin-dev/xbin/internal/termwire"
	"github.com/xbin-dev/xbin/internal/tracewire"
	"github.com/xbin-dev/xbin/internal/util"
	"github.com/xbin-dev/xbin/internal/vm"
)

// (The limits on open sessions are the governors': sesslimit.go, D320.)
const (
	maxScrollback = 256 << 10 // per session
	idleTimeout   = 24 * time.Hour
)

type Session struct {
	ID         string
	Cwd        string // the directory it opened in: its tile, or a directory inside it
	tile       string // the registered tile Cwd is or lies in, fixed at start: every decision about the session is this tile's (sessiondir.go)
	Net        string // network scope (NetInternet|NetHost|NetNone|NetOrg|set:<name>)
	NetNote    string // why the requested scope was clamped ("" = as asked)
	Label      string // human label of the effective scope (org network name)
	Scopes     []Scope
	cmd        *exec.Cmd
	pty        *os.File
	cleanup    func()       // sandbox spec temp cleanup (nil for a plain shell)
	leaf       string       // its cgroup leaf (sbx.go startLeaf; "" = none): where the kernel counts what it killed at the memory cap
	relay      *relay.Relay // egress relay (internet scope only; nil otherwise)
	envKey     string       // persistent per-component layer this session holds ("" = none/ephemeral)
	homeKey    string       // whose $HOME this session mounts (user id, or "owner" for the token)
	token      string       // per-session terminal token (revoked when the session dies)
	baseOld    bool         // the held layer's base is older than the current rootfs (offer upgrade)
	born       time.Time
	gpu        string // the pickers this session was opened with (the directory restores a tab from them, D73)
	api        bool
	name       string // the tab's name, per session (sessions.go); guarded by mu
	kind       string // KindShell (a PTY) or KindAgent (agent.go: no PTY, an ACP driver over pipes)
	agent      *agentState
	pgid       bool          // the process leads its own group (the non-isolated agent host): kill the group
	vm         bool          // a VM sandbox (vm.go)
	target     sessionTarget // the target deployment, fixed at start (target.go)
	part       sessionPart   // its partition on a partitioned tile, fixed at start (partition.go)
	home       sessionHome   // which home it mounts — the person's, or this tile's copy — fixed at start (home.go)
	others     []otherTile   // the tiles beside its first, for a session on several (several.go); nil: one tile. Fixed at start
	severalNet               // …and what its network reaches
	// homeEnding: a sweep or a forget is ending it for its home (claimEnd); guarded by mu
	homeEnding bool
	purpose    string // "" or PurposeSignin, fixed at start (purpose.go)
	origin     string // "" or the sealed component that opened it for its person (delegate.go), fixed at start
	byToken    string // the TermRef of the session token that opened it ("" = a person's own credential; sessiontoken.go), fixed at start

	// hub is the session's side of the /ws/term wire: its scrollback, the
	// attached sockets, the last activity (the reaper's clock) and the exit.
	hub *termwire.Hub

	mu sync.Mutex
}

type Manager struct {
	// OnChange is told when a session is opened ("open"), ends for any reason
	// ("close") or is renamed ("rename") — the server relays it to the owner's
	// browsers as a `term` event (D73). Optional.
	OnChange func(op, homeKey, id, cwd string)
	Root     string          // workspace root
	Listen   string          // xbind's listen addr (host:port) — for the relay host-forward
	Env      func() []string // extra env for shells (token, HOME, …)

	// OnAccount is told each change of the account and plan usage a
	// person's coding agent reported (agentaccount.go) — the server sends
	// it to that person's own sockets alone, never anyone else's. Optional.
	OnAccount func(person string, snap AccountSnapshot)
	accounts  accountBook

	// Isolate + Rootfs run terminals in a rootfs sandbox (plans/runtime.md RT-4):
	// the base rootfs userland (toolchains + agent CLIs), the workspace mounted
	// read-write (editing plane), a persistent per-user $HOME (homes/<user> —
	// agent config and dotfiles scoped to the signed-in human), and a
	// per-session network scope (default: own netns + internet-only egress relay,
	// so host interfaces stay hidden). ExtraBinds add read-only mounts (e.g. the
	// SDK source so `go build` resolves). Off ⇒ a plain host shell.
	Isolate    bool
	Rootfs     string
	ExtraBinds []sandbox.Bind
	Harness    func(base string) harness.Mount // the coding agents' store: a session's bind and PATH on that base, held until its Release (D339, harness.go); nil ⇒ none
	// BaseAutoUpdate is the workspace's base auto-update setting (D175,
	// base.go): a tile's layer built on an older base moves to the current
	// one at its next session start. nil ⇒ off: a layer stays pinned to its
	// base until it is reset.
	BaseAutoUpdate func() bool

	// SeedHome populates a freshly created per-user home with the template
	// skeleton dotfiles (.zshrc/.bashrc/…); wired by main (which holds the
	// embedded template FS). Idempotent — only missing files are written.
	SeedHome func(dir string) error

	// Tokens mints/revokes the per-session terminal tokens that scope a
	// shell's XBIN_TOKEN to its tile (wired to *auth.Auth by main). nil ⇒
	// sessions get no XBIN_TOKEN at all — never the owner token. A named
	// target needs auth's MintTerminalTarget too (targetMinter, target.go).
	Tokens interface {
		MintTerminal(component, userID string) string
		RevokeTerminal(token string)
	}

	// TermNet answers "what network may this principal's terminal on this
	// tile have" — the tile's owning org's network sets (D54), wired to the
	// broker by main. nil ⇒ the pre-D54 rules (termNet → internet, host
	// admin-only).
	TermNet    func(p auth.Principal, component string) TermNet
	laterHooks // those that came later, a line each (hooks.go)
	// AgentPolicy answers the orgs' rules when a person's workspace agent
	// opens a tile agent session (delegate.go); nil refuses every such open
	// (delegation.NoPolicy).
	AgentPolicy delegation.Policy
	// SessionLimits answers the limits on open sessions per person, per
	// org and in all (sesslimit.go, D320); nil: xbin's built-in ones.
	SessionLimits SessionLimits

	// HiddenTiles lists the component dirs to mask out of this principal's
	// terminals (D17a — source visibility scoped to the allow-list): every
	// tile below read level. Wired by main from the registry; nil ⇒ terminals
	// see all source (fine for the single-admin workspace). Superseded by
	// TermView when set — kept as the fallback plan.
	HiddenTiles func(p auth.Principal) []string
	// TileApart reports whether a tile that p may not read, and that lies in
	// another tile's directory, was set apart from that one (nestedtiles.go):
	// a view then shows it empty there. nil: none was.
	TileApart func(p auth.Principal, tile string) bool

	// TermView builds a RESTRICTED session's ALLOW-LIST workspace view (D40):
	// the component paths the principal may read, plus the redacted root-file
	// contents the staged view serves in place of the real ones (xbin.json
	// filtered to readable rows, go.work covering only readable modules,
	// AGENTS.md/.gitignore copies). When set, restricted terminals mount a
	// staged view dir at the workspace root and bind ONLY those components —
	// unreadable tiles vanish entirely, names included, and the workspace's
	// real root files (the full grants/bindings topology) never enter the
	// sandbox. nil ⇒ the old deny-list masking via HiddenTiles.
	TermView func(p auth.Principal) (readable []string, rootFiles map[string][]byte)
	// ViewGoWork renders a restricted view's go.work over the components
	// it binds (readable, as TermView listed them at open), "" when there
	// is nothing Go: RefreshViews re-renders each live view's with it, as
	// the workspace changes (its go line follows the modules', D166). nil ⇒
	// a view's go.work stays as staged.
	ViewGoWork func(readable []string) string

	// BxPath is the daemon's own bx binary (located at boot): an agent
	// session binds it read-only into its sandbox as the entry (`bx
	// __agent-host`, D74) — host and daemon are one build. OnEvent receives
	// every agent session event as it is logged (the server publishes it as a
	// `session` event). agent.go.
	BxPath   string
	OnEvent  func(cwd string, ev SessionEvent)
	OnStatus func(cwd string, st StatusChange)          // an agent session's status/pending counts changed (agentstatus.go)
	TurnHold func(id string, tiles []HeldTile, on bool) // an agent session started (on) or stopped working on its tiles (agenthold.go, D344)
	Written  WatchTiles                                 // which tiles of a session on several were written (agentdiff_several.go); nil ⇒ each is looked at after every tool call
	// AgentGate answers why an agent session of harness (a provider id) may
	// not open, resume or restart on tile for p — the harness rules of the
	// tile's orgs and the workspace (D229; the broker's, wired by boot). A
	// running session is never asked again. nil ⇒ every harness may run.
	AgentGate func(p auth.Principal, tile, harness string) error

	// ConnectorTrace is the trace of a session (live, or by its history id)
	// whose model calls the workspace's LLM connector captured (D354): its
	// tracewire.Source, ok false when it keeps none. nil ⇒ none is kept for
	// any session (trace.go).
	ConnectorTrace func(sessionID string) (tracewire.Source, bool)

	// AgentTools answers every agent session's MCP calls (D343,
	// agentdoor.go); nil: the door's server answers that there are none.
	AgentTools *agenttools.Registry

	// Cgroup, when set (main wires it under cgroup delegation), puts each
	// RESTRICTED session's sandbox into a resource-limited leaf (D17d) so a
	// runaway non-admin terminal OOMs/throttles alone instead of taking the
	// workspace down. Admin terminals stay unlimited (dev builds are hungry).
	Cgroup interface {
		Add(name string, pid int)
		AddMem(name string, pid int, memMax int64)
		Remove(name string)
	}

	// VM runs ?vm=1 sessions as Firecracker microVMs (vm.go); nil = none.
	VM *vm.Manager
	// Sandboxes lists every live session (sbx.go, D112; nil-safe).
	Sandboxes *sbx.Registry
	// HasDeploymentRecord reports whether a tile has a deployment record
	// (wired to the deployments plane by main); nil ⇒ no tile has one, and
	// sessions get today's env.
	HasDeploymentRecord func(tile string) bool
	TileAt              func(rel string) (tile string, ok bool) // the registered tile a path is or lies in (sessiondir.go)
	TileRepo            func(tile string)                       // makes a tile a git repository where it isn't one: each of a session's, before it opens (prepare)
	NotTileWhy          func(rel string) string                 // why a path in no registered tile takes no terminal, when the registry knows (an inert directory)
	// TileDeployments answers what a session's target choice needs to know
	// of a tile (D127p, target.go); nil: the zero state for every tile.
	TileDeployments TileDeploymentsFunc
	// SessionPartition answers a new session's partition on its tile
	// (partition.go; the broker's TermPartition, installed by boot).
	// TilePartitioned reports whether the tile holding a path keeps each
	// person's data apart now, and which tile that is: the admin gates ask
	// it (PD-09). PersonPartitionKey is a person's partition id from their
	// stored uid ("" while they have none; never minted): whose partition
	// history the history routes merge in. nil: no tile is partitioned, and
	// every session is today's.
	SessionPartition   SessionPartitionFunc
	TilePartitioned    func(path string) (tile string, partitioned bool)
	PersonPartitionKey func(userID string) string

	// Homes is where people's homes are kept (D254, enchome.go; boot wires
	// homestore.Policy): every session asks it before its home is made or
	// bound — a plaintext home as it always was, an encrypted one through a
	// lease, or a refusal. nil: every home is the directory it always was.
	Homes HomeVolumes
	// SeedFiles is the skeleton a new home gets (.zshrc/.bashrc/…, the
	// files SeedHome writes): an encrypted home born for a session gets
	// them inside its volume, by a confined run (seedEncrypted). nil: none.
	SeedFiles func() map[string][]byte
	// TileIdentity answers a tile's identity now — its directory's own, ""
	// when there is none (the broker's TileIdentity): what tells a tile from
	// one made later at its path, for people's fresh homes on it
	// (homefresh.go). nil ⇒ none is ever followed.
	TileIdentity func(tile string) string
	// TilePathOf answers the registered tile with the identity ident now ("" none): a fresh home follows its tile (copyTile)
	TilePathOf func(ident string) string
	LayerKey   func(rel string) (string, bool) // the registry's, set at boot: a session directory's layer (sessiondir.go dirLayer); nil: its CompKey

	LLMHook  // the workspace's LLM connector for sessions: LLM, Credentials, LLMDoor (llmhook.go, D226)
	HomeHook // the skeleton a fresh home is seeded with (homefresh.go, D255)
	// SigninLife is how long a guided sign-in's shell (?purpose=signin,
	// purpose.go) lives before xbind ends it. 0 ⇒ 15 minutes.
	SigninLife time.Duration

	mu       sync.Mutex
	sessions map[string]*Session
	leaving  map[string][]*Session  // sessions on several tiles whose change is being told (several.go leave)
	lastSets map[[2]string][]string // person, first tile → the tiles of the last such session (LastTiles)
	envHeld  map[string]bool        // component key → a live session holds its persistent layer
	rmTree   func(dir string) error // tests: stands in for removeLayer's confined removal
	parts    partState              // partition holds and opens in flight (partitionhold.go)
	opens    tokenOpens             // the limits on what session tokens open (sessiontoken.go)
	moves    moves                  // which session went on as which in a restart (restartmove.go)
	copies   homeCopies             // the fresh homes of people on tiles they haven't trusted (homefresh.go)
	ended    endedSessions          // agent sessions that ended this boot leaving no transcript (agentended.go)
	traces   traceReaders           // past sessions' trace readers (tracehist.go, D354)
	analyses analysisSet            // analyses running or just ended, each with its hidden session (analysis.go, D356)
	// analystTools: the door holds the analyst's tools (RegisterAnalystTools)
	analystTools bool
	// judged counts the sweeps of running sessions (HomeSweep, the sign-in
	// sweep and ends): a session whose plan was made under an earlier count
	// is judged again when it registers (home.go registered)
	judged atomic.Uint64
	// subWatchers counts the sub-agents' watchers running (followChild):
	// each ends with its child, which ends with its parent at the latest —
	// what waits for every session's end can wait for them too
	subWatchers atomic.Int64
	// beforeRegister (tests): called by a start just before its session is
	// listed — a start held in flight. noReadGuard (tests): sessions get no
	// Landlock read guard, as on a kernel without Landlock — which, where
	// it is there, also happens to refuse every mount a session makes
	beforeRegister func()
	noReadGuard    bool
	// seedRun (tests): stands in for the confined run that seeds a new
	// encrypted home (seedEncrypted)
	seedRun      func(confine.Cmd) error
	beforeLaunch func() // tests: a start's last step before its sandbox is launched (launching, binds.go)

	base      baseState                               // base auto-update: the current base, the remover, notes (basemove.go)
	stampHook func(dir string, s layers.Stamps) error // tests: stands in for layers.Stamp (Manager.stamp)

	viewMu sync.Mutex          // views, and writes into a live view dir (RefreshViews, dropView)
	views  map[string][]string // live restricted views (D40): view dir → the components it binds
}

func NewManager(root string, env func() []string) *Manager {
	m := &Manager{
		Root: root, Env: env,
		sessions: map[string]*Session{},
		envHeld:  map[string]bool{},
	}
	go m.reaper()
	return m
}

// ServeWS handles an authenticated /ws/term request.
// Query: cwd=<component-path> + net=<scope> (new session) or session=<id> (reattach).
func (m *Manager) ServeWS(w http.ResponseWriter, r *http.Request) {
	purpose := r.URL.Query().Get("purpose") // a guided sign-in's shell (purpose.go)
	if err := checkPurpose(purpose); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	sessID := r.URL.Query().Get("session")
	cwd := r.URL.Query().Get("cwd")
	netMode := normalizeNet(r.URL.Query().Get("net"))
	gpuMode := r.URL.Query().Get("gpu") // ""/none | all | <index> (owner plane)
	// api=0 opens a code-only terminal: no terminal token is minted, so it can
	// read/edit source but can't call the live tile (or xbin) API. Default on.
	apiAccess := r.URL.Query().Get("api") != "0"
	wantVM := r.URL.Query().Get("vm") == "1" // a VM sandbox (vm.go)
	p := auth.PrincipalOf(r)

	var (
		s   *Session
		err error
	)
	if sessID != "" {
		m.mu.Lock()
		s = m.sessions[sessID]
		m.mu.Unlock()
		if s == nil {
			http.Error(w, "no such session", http.StatusNotFound)
			return
		}
		// A session mounts its creator's $HOME — another user may not attach
		// to it (admins may, for debugging; they own the workspace anyway),
		// and a creator whose terminal level on the tile was revoked since may
		// not either (sessions.go); nor, on a partitioned tile, an admin
		// (PD-09, partition.go).
		if why := m.mayReattach(s, p); why != "" {
			http.Error(w, why, http.StatusForbidden)
			return
		}
		if s.kind == KindAgent {
			http.Error(w, "an agent session has no terminal socket — use the agent API (docs/protocol.md)", http.StatusConflict)
			return
		}
	} else {
		// Session-open gates — the "user" half of min(user, tile)
		// (plans/terminal-tokens.md). The root terminal (no cwd) is disabled
		// outright: it was the whole-workspace owner plane, is not reachable
		// from any UI, and admin work belongs to the browser UI or host-side
		// bx. A tile terminal needs TERMINAL level on that tile (D16).
		if cwd == "" {
			http.Error(w, "the root terminal is disabled — open a terminal on a tile (admin ops: the admin tile, or bx from the host)", http.StatusForbidden)
			return
		}
		tile, why := m.noTerminal(p, cwd) // a tile, never xbind's own trees or a sealed component; the level is the tile's (sessiondir.go)
		if why != "" {
			http.Error(w, why, http.StatusForbidden)
			return
		}
		set, err := m.openSet(p, tile, r.URL.Query()["tiles"], nil) // a terminal on several tiles (several.go)
		if err != nil {
			refuseOpen(w, err, http.StatusForbidden)
			return
		}
		o := m.openOptsFor(p, tile, cwd, netMode, gpuMode, apiAccess, set.others...)
		o.vm, o.purpose = wantVM, purpose
		if forID := r.URL.Query().Get("for"); forID != "" { // a shell for an agent session's sign-in takes that session's home (signinbind.go)
			if code, err := m.signinShellFor(p, &o, tile, forID); err != nil {
				http.Error(w, err.Error(), code)
				return
			}
		}
		if code, err := m.pickTarget(p, &o, tile, r.URL.Query().Get("deployment")); err != nil {
			refuseOpen(w, err, code)
			return
		}
		if refusedUnasked(w, r, &o) { // the client asks which home first, and there is no answer (home.go, D255)
			return
		}
		if code, err := m.pickPartition(p, &o, tile); err != nil { // partition.go
			refuseOpen(w, err, code)
			return
		}
		s, err = m.create(o)
		m.partOpened(&o) // registered or failed: a stop sees it now (partitionhold.go)
		if err != nil {
			refuseOpen(w, err, http.StatusBadRequest)
			return
		}
	}

	// Same-origin app; auth middleware has already run. No read limit: a
	// paste is one frame, and this socket was never bounded.
	conn, err := termwire.Upgrade(w, r, http.Header{
		"X-XBin-Session": []string{s.ID},
	}, 0)
	if err != nil {
		return
	}
	s.attach(r.Context(), conn, m.echoOf(s))
}

// openOpts carries a new session's parameters from the WS gate to the spawn.
type openOpts struct {
	cwd        string            // the session's directory: its tile, or a directory inside it
	tile       string            // the registered tile cwd is or lies in (sessionTile): what the session is decided on
	net        string            // network scope (already clamped)
	netGrant   TermNet           // what the org scope means here + what's allowed (D54)
	netHost    bool              // the scope is host networking (resolveNet)
	netRules   []string          // the relay's grant targets otherwise (nil = offline)
	scopes     []Scope           // the scopes the client may pick (session frame)
	label      string            // human label of the effective scope
	netNote    string            // why the asked scope was clamped
	gpu        string            // GPU request (owner plane)
	homeKey    string            // whose $HOME the session mounts
	userID     string            // creating user, for token attribution ("" = token principal)
	pin        homestore.Pin     // the account it was authenticated as: its home is that account's or none (enchome.go)
	api        bool              // mint a live tile-API token (already clamped)
	restricted bool              // non-admin: D18 kernel lockdown + D17 masks/limits
	hide       []string          // component dirs masked out of the mount (D17a fallback)
	readable   []string          // allow-list view: components bound into the mount (D40)
	rootFiles  map[string][]byte // allow-list view: staged root-file contents (D40)
	apart      []string          // allow-list view: tiles nested in one it binds, shown empty (nestedtiles.go)
	kind       string            // KindShell (default) or KindAgent: the sandbox entry (agent.go)
	vm         bool              // a VM sandbox (vm.go)
	launch     *sbxLaunch        // what the setup learnt (sbx.go; set by create/createAgent)
	others     []otherTile       // the tiles beside its first, for a session on several (several.go)
	tileAPI    bool              // the session has the tile API: each tile's own target and partition say whether there (api is the first's)
	target     sessionTarget     // the target deployment (pickTarget, target.go)
	part       sessionPart       // the partition on a partitioned tile (pickPartition, partition.go)
	purpose    string            // "" or PurposeSignin: a guided sign-in's shell (purpose.go)
	home       homePlan          // which home it mounts: the person's, or the tile's fresh home (home.go; openOptsFor)
	homeAsk    bool              // the client asks which home first: no answer ⇒ NeedsHomeError, nothing started (D255)
	traceRead  bool              // a past session's trace reader (tracehist.go): no session, no persistent layer, outside the session limits
	origin     string            // "" or the sealed component opening it for its person (delegate.go)
	byToken    string            // the TermRef of the session token opening it ("" = a person's own credential; sessiontoken.go)
	from       *goesOnFrom       // a restart: what it takes over (restartmove.go)
	llmOpts                      // its hold on the LLM connector, when it gets one (llmhook.go)
}

func (m *Manager) create(o openOpts) (*Session, error) {
	dir, rel, homeDir, token, revokeTok, err := m.prepare(&o)
	if err != nil {
		return nil, err
	}
	o.launch = &sbxLaunch{}
	revokeTok, _ = m.llmArm(&o, o.onTile(rel), nil, revokeTok) // the terminal's LLM key, ended with its token (llmhook.go)
	cmd, cleanup, postStart, envKey, _, err := m.shellCmd(o.startDir(dir, homeDir), rel, homeDir, token, o)
	if err != nil {
		revokeTok()
		m.sbxFail(o, o.onTile(rel), err)
		return nil, err
	}

	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: 120, Rows: 32})
	if err != nil {
		m.sbxFail(o, o.onTile(rel), err)
		cleanup()
		revokeTok()
		if envKey != "" {
			m.releaseEnv(envKey)
		}
		// Also log it — the error otherwise only reaches the browser (HTTP 400),
		// which makes "my terminal won't open" undiagnosable from the server side.
		slog.Error("terminal spawn failed", "cwd", filepath.ToSlash(rel), "err", err)
		return nil, fmt.Errorf("spawn shell: %w", err)
	}
	id := util.RandomToken(8)
	leaf := m.startLeaf(o, id, cmd.Process) // sbx.go: a VM's before it touches guest memory
	// The egress relay can only start once init has created the TUN in its netns
	// (post-fork), so wire it up after StartWithSize.
	var rl *relay.Relay
	if postStart != nil {
		rl = postStart()
	}

	s := &Session{
		ID: id, Cwd: rel, tile: o.onTile(rel), Net: o.net, cmd: cmd, pty: f, kind: KindShell, vm: o.vm,
		NetNote: o.netNote, Label: o.label, Scopes: o.scopes,
		cleanup: cleanup, relay: rl, envKey: envKey, homeKey: o.homeKey, token: token,
		baseOld: m.layerOutdated(envKey), gpu: o.gpu, api: o.api, target: o.target, part: o.part,
		purpose: o.purpose, name: nameFor(o.purpose), origin: o.origin, others: o.others, severalNet: o.severalNet(),
		home: sessionHome{plan: o.home, dir: o.launch.homeDir, enc: o.launch.enc},
		born: time.Now(), hub: termwire.NewHub(maxScrollback),
	}
	s.sayHome(m, o)    // a session on a tile's fresh home says what that means (home.go)
	s.sayEncHome(m, o) // a home born for this session says where it is kept (enchome.go)
	// before the PTY's first byte (pump hasn't started): this start moved the
	// tile's layer to the current base, or an agent session's start did and
	// no shell has said so yet (D175) — an ephemeral session too
	if note := m.takeMoveNote(m.sessionLayer(o, rel), o.movedLayer(), o.launch.baseMoved != ""); m.Isolate && note != "" { // the layer this shell claims: a person's own on a partitioned tile
		s.hub.Output([]byte(note))
	}
	if m.beforeRegister != nil {
		m.beforeRegister()
	}
	m.mu.Lock()
	m.sessions[s.ID] = s
	m.mu.Unlock()
	m.changed("open", s)
	unlist := m.register(s, o, leaf)
	m.armPurpose(s)
	if s.home.enc != nil {
		go m.watchEncHome(s, s.home.enc) // its home's hold going ends it, with the reason (enchome.go)
	}

	go s.pump(func() {
		unlist()
		m.sbxExited(s, o.vm)
		m.remove(s.ID)
		m.changed("close", s)
		revokeTok() // the session's API credential dies with it
		if envKey != "" {
			m.releaseEnv(envKey)
		}
		m.dropLeaf(leaf)
	})
	slog.Info("terminal session created", "id", s.ID, "cwd", filepath.ToSlash(rel), "net", o.net, "restricted", o.restricted, "vm", o.vm)
	m.registered(s) // a sweep that ran while it was being opened never saw it (home.go)
	return s, nil
}

// shellCmd builds the (unstarted) shell command: a rootfs sandbox when
// isolation is on, else a plain host shell. With isolation on, a sandbox that
// cannot be set up is an error — never a host shell, which would hand the
// session (a non-admin's, a coding agent's) xbind's own privileges (D78).
// Returns a cleanup for sandbox state, an optional postStart hook (run after
// the PTY starts) that wires the egress relay, and the persistent env-layer
// key this session holds ("" = none). dir is where the session starts: the
// tile directory, or $HOME on a partitioned tile (openOpts.startDir).
// homeDir is the session user's $HOME (homes/<user>); token the per-session
// terminal token (the shell's tile-scoped XBIN_TOKEN — "" = none). The last
// result is the entry's env (an agent session builds the agent's from it).
func (m *Manager) shellCmd(dir, rel, homeDir, token string, o openOpts) (*exec.Cmd, func(), func() *relay.Relay, string, []string, error) {
	if m.Isolate {
		if m.Rootfs == "" || !sandbox.Available() {
			return nil, nil, nil, "", nil, errors.New("terminal sandbox unavailable (isolation is on but there is no rootfs or user namespaces)")
		}
		cmd, cleanup, post, envKey, env, err := m.sandboxShell(dir, rel, homeDir, token, o)
		if err != nil {
			slog.Error("terminal sandbox setup failed", "err", err)
			return nil, nil, nil, "", nil, fmt.Errorf("the terminal sandbox could not be set up: %w", err)
		}
		return cmd, cleanup, post, envKey, env, nil
	}
	// isolation off: the workspace has no sandbox at all (tiles run as xbind)
	if err := m.noVMOnHost(o); err != nil {
		return nil, nil, nil, "", nil, err
	}
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/bash"
	}
	cmd := exec.Command(shell) // exec-ok: isolation off — no sandbox exists; the terminal is the owner's shell as xbind
	if o.kind == KindAgent {   // the agent host as a plain child, leading its own group (agent.go)
		cmd = exec.Command(m.BxPath, "__agent-host") // exec-ok: isolation off, as the shell above
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}
	cmd.Dir = dir
	// Host HOME is dropped: even the fallback shell keeps dotfiles/agent config
	// in the per-user workspace home. XBIN_TOKEN likewise: only the session's
	// tile-scoped terminal token goes in, never an ambient owner token (getenv
	// is first-match, so filter, don't just append).
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "HOME=") || strings.HasPrefix(e, "XBIN_TOKEN=") {
			continue
		}
		cmd.Env = append(cmd.Env, e)
	}
	cmd.Env = append(cmd.Env, "TERM=xterm-256color", "COLORTERM=truecolor", "XBIN_COMPONENT="+o.onTile(rel))
	cmd.Env = append(cmd.Env, o.deploymentEnv()...) // XBIN_DEPLOYMENT, next to it (target.go)
	cmd.Env = append(cmd.Env, o.partitionEnv()...)  // XBIN_PARTITION on a partitioned tile (partition.go)
	if os.Getenv("LANG") == "" {
		cmd.Env = append(cmd.Env, "LANG=C.UTF-8")
	}
	if m.Env != nil {
		for _, e := range m.Env() {
			if strings.HasPrefix(e, "HOME=") || strings.HasPrefix(e, "XBIN_TOKEN=") {
				continue
			}
			cmd.Env = append(cmd.Env, e)
		}
	}
	cmd.Env = append(cmd.Env, "HOME="+homeDir)
	if token != "" {
		cmd.Env = append(cmd.Env, "XBIN_TOKEN="+token)
	}
	if len(o.others) > 0 {
		cmd.Env = append(cmd.Env, tilesEnv(o, rel, token)) // XBIN_TILES (severalenv.go)
	}
	cmd.Env = append(cmd.Env, o.llmShellEnv(cmd.Env)...) // a terminal's XBIN_LLM_* (llmhook.go)
	return cmd, func() {}, nil, "", cmd.Env, nil
}

// sandboxShell runs the shell in a rootfs sandbox (RT-4): the base rootfs, the
// workspace read-only except the session user's $HOME (homes/<user>) and this
// component's own dir (see scopedBinds) — the editing plane scoped to this
// component — and any read-only ExtraBinds (the SDK for `go build`). The
// overlay upper is a **persistent per-component layer** (`.xbin/term/<key>/`)
// so system-level changes (apt installs, /etc configs) survive across sessions
// — a resettable dev sandbox per component (plans/component-env.md). Only one
// live session may hold a component's layer; concurrent sessions on the same
// component fall back to an ephemeral upper. netMode picks the network scope.
func (m *Manager) sandboxShell(dir, rel, homeDir, token string, o openOpts) (*exec.Cmd, func(), func() *relay.Relay, string, []string, error) {
	// the session's home, as the rule decided it (home.go): the person's real one, or the
	// tile's fresh home — had, or the session fails. Released when the sandbox is gone
	home, homeLayer, releaseHome, err := m.homeBind(homeDir, o)
	if err != nil {
		return nil, nil, nil, "", nil, err
	}
	if o.launch != nil {
		o.launch.homeDir = homeLayer
	}
	others := otherNames(o.others)
	binds := scopedBindsHome(m.Root, o.onTile(rel), rel, home, m.ExtraBinds, o.hide, others...) // decided on the tile; rel is the directory bound read-write
	viewDir := ""
	if o.restricted && rel != "" && o.rootFiles != nil { // D40 allow-list view
		vd, err := m.stageView(rel, o.homeKey, slices.Concat(o.readable, others, o.apart), o.rootFiles)
		if err != nil {
			releaseHome()
			return nil, nil, nil, "", nil, fmt.Errorf("stage terminal view: %w", err)
		}
		viewDir = vd
		m.trackView(viewDir, o.readable) // its go.work follows the workspace (RefreshViews)
		binds = append(scopedBindsViewHome(m.Root, o.onTile(rel), rel, home, viewDir, o.readable, m.ExtraBinds, others...), apartBinds(m.Root, viewDir, o.apart)...)
	}
	if o.kind == KindAgent { // the daemon's own bx, read-only, is the entry (agent.go)
		binds = append(append(binds, sandbox.Bind{Src: m.BxPath, Dst: agentHostPath, RO: true}), o.program.binds()...) // bind-ok: the daemon's own bx, located at boot beside xbind; xbin Agent's program beside it (agentprog.go)
	}
	var hm harness.Mount // the coding agents' store, once the base is known (harness.go): held while it runs
	var kit severalKit   // what each tile of a session on several has of its own (severalenv.go)
	dropView := func() {
		releaseHome() // (every failure below runs this; the session's end does too)
		kit.drop()
		if viewDir != "" {
			m.dropView(viewDir)
		}
		hm.Release()
	}
	env := m.sessionEnv(o.onTile(rel), !o.netHost && o.net != NetNone, homeDir, token, o) // XBIN_COMPONENT: the tile
	if env, binds, err = kit.outfit(m, o, rel, token, env, binds); err != nil {
		dropView()
		return nil, nil, nil, "", nil, err
	}
	// Owner-plane GPU access for the dev sandbox (?gpu=all|<index>).
	if o.gpu != "" && o.gpu != "none" {
		if gb, genv := gpu.Binds(gpu.Resolve([]string{"gpu:" + o.gpu})); len(gb) > 0 {
			binds = append(binds, gb...)
			env = append(env, genv...)
		}
	}
	spec := &sandbox.Spec{
		Lower:   []string{m.Rootfs},
		Binds:   binds,
		Entry:   "/bin/bash",
		Argv:    []string{"bash"},
		Env:     env,
		Cwd:     dir,
		HostUID: os.Getuid(),
		HostGID: os.Getgid(),
		// A component terminal carries the secret masks (scopedBinds); guard
		// them against umount by the root-in-userns shell, and (Landlock) deny
		// reading the secret files even if a mask is peeled. The (disabled) root
		// plane has no masks, so no guards.
		MountGuard: rel != "",
		// Non-admin user terminals additionally get the ns/cap lockdown (D18).
		Restricted: o.restricted && rel != "",
		// the persistent layer is the user's: its symlinks never place a
		// mount point, the image's own may (WP-2b)
		NoFollow: true, FollowBase: true, RootHint: termRootHint,
	}
	if o.kind == KindAgent {
		spec.Entry, spec.Argv = agentHostPath, []string{"bx", "__agent-host"}
	}
	if rel != "" {
		// AllowUnder: the own $HOME (under the otherwise-masked homes/), plus
		// every explicit read-only extra mount (the SDK for `go build`) — a
		// bind the sandbox itself makes must never be read-blocked, wherever
		// it lands (the /opt/xbin/sdk regression, 2026-07-12).
		allow := append(append([]string{homeDir, agentHostPath}, o.program.allow()...), kit.allow()...)
		for _, b := range m.ExtraBinds {
			allow = append(allow, b.Dst)
		}
		spec.ReadGuard = &sandbox.ReadGuardSpec{
			Root:       m.Root,
			SecretDirs: []string{".xbin", "data", "homes"},
			AllowUnder: allow,
		}
		if m.noReadGuard { // tests: a kernel without Landlock
			spec.ReadGuard = nil
		}
	}

	// Persistent per-component upper (if we can claim it), else ephemeral tmpfs.
	// A VM terminal keeps its changes on a disk image in the same layer (vm.go).
	// The layer is pinned to the base it was built on, or moved to the
	// current one first (base auto-update, D175; claimLayer). On a
	// partitioned tile a person's layer is their own (partition.go), and
	// moves the same way.
	envKey, vmDisk := m.sessionLayer(o, rel), ""
	lc, held, err := m.claimSessionLayer(envKey) // "" (a directory in no tile): held, an ephemeral upper
	if err != nil {
		dropView()
		return nil, nil, nil, "", nil, err
	}
	if !held {
		layer, base := lc.dir, lc.base
		up, work := filepath.Join(layer, "upper"), filepath.Join(layer, "work")
		if o.launch != nil {
			o.launch.baseMoved = lc.moved
		}
		if o.vm {
			if vmDisk = m.vmDisk(layer); vmDisk != "" {
				spec.Lower = []string{base}
			} else {
				m.releaseEnv(envKey)
				envKey = ""
			}
		} else if os.MkdirAll(up, 0o755) == nil && os.MkdirAll(work, 0o755) == nil {
			spec.Lower = []string{base}
			spec.Upper, spec.Work = up, work
		} else {
			m.releaseEnv(envKey)
			envKey = ""
		}
	} else {
		envKey = "" // someone else holds it → ephemeral, no persistence this session
	}

	env = m.withHarness(spec, env, &hm) // the store read-only, the releases this base doesn't carry first on PATH (harness.go)

	// resolveNet already turned the scope into host / offline / a relay rule
	// list (net:internet, the org's union, or one named set — D54/D65).
	relayNet := false
	var pol sandbox.EgressPolicy
	switch {
	case o.netHost:
		spec.HostNet = true // owner escape hatch — LAN + host services, interfaces visible
	case o.net == NetNone:
		relayNet = m.llmDoorNet(o, spec) // isolated netns, default-deny egress — but for the LLM connector's door, when the session holds a key (llmhook.go)
	default:
		spec.Net = "relay" // own netns; the egress relay enforces the rules
		relayNet = true
		pol, _ = sandbox.Parse(o.netRules)
	}
	releaseVM := func() {}
	if o.vm {
		release, err := m.applyVM(spec, rel, o, vmDisk)
		if err != nil {
			dropView()
			return nil, nil, nil, "", nil, err
		}
		releaseVM = release
	}
	m.launching()
	cmd, h, err := sandbox.Launch(spec)
	if err != nil {
		dropView()
		releaseVM()
		if envKey != "" {
			m.releaseEnv(envKey)
		}
		return nil, nil, nil, "", nil, err
	}

	hostFwd := m.hostForward()
	// post runs after the PTY starts: complete uid mapping (range mode) and, for
	// the relay scopes, stand up the egress relay on the init's TUN.
	post := func() *relay.Relay {
		if err := h.SetupUserns(); err != nil {
			slog.Warn("terminal sandbox: userns setup", "err", err)
		}
		if !relayNet || !h.NeedsRelay() {
			return nil
		}
		fd, err := h.RecvTUN()
		if err != nil {
			slog.Warn("terminal egress relay: recv tun (egress disabled)", "err", err)
			return nil
		}
		cfg := relay.Config{
			TunFD: fd, CloseTUN: true, Allow: pol.Allow, Resolver: sandbox.HostResolver(),
			Gateway: netip.MustParseAddr(sandbox.GatewayIP), HostFwd: hostFwd,
		}
		if pol.HasHostRules() { // hostname rules need DNS pinning (D35)
			cfg.AllowHost = pol.AllowsHost
		}
		if pol.Empty() { // nothing reachable: no DNS either (no exfiltration channel)
			cfg.Resolver = ""
		}
		m.llmDoorRelay(o, &cfg)
		rl, err := relay.Start(cfg)
		if err != nil {
			slog.Warn("terminal egress relay: start (egress disabled)", "err", err)
			return nil
		}
		return rl
	}
	cleanup := func() {
		h.Cleanup()
		dropView()
		releaseVM()
	}
	return cmd, cleanup, post, envKey, env, nil
}

// Kill terminates a session by id: the shell is signalled, its PTY closes, and
// pump tears down the relay/sandbox. Used when the UI switches network scope
// (which must restart the session). Returns false if there is no such session.
func (m *Manager) Kill(id string) bool {
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	if s == nil {
		return false
	}
	s.endedByHand()
	s.kill()
	return true
}

func (m *Manager) remove(id string) {
	m.mu.Lock()
	delete(m.sessions, id)
	m.mu.Unlock()
}

func (m *Manager) reaper() {
	for range time.Tick(time.Minute) {
		m.mu.Lock()
		for id, s := range m.sessions {
			if s.hub.Clients() == 0 && time.Since(s.hub.LastActive()) > idleTimeout {
				slog.Info("reaping idle terminal session", "id", id)
				s.kill() // pump's exit path removes it and tells the directory
			}
		}
		m.mu.Unlock()
	}
}

// pump reads PTY output into the hub (scrollback, fan-out). It owns the
// session lifecycle: when the PTY closes (shell exit), the session dies and
// its sockets get the exit frame — a bare one, sent before the reap so a
// hung-up VM's grace period doesn't hold the pane open — after everything
// the PTY said: a start the sandbox refused says why in its last bytes.
func (s *Session) pump(onExit func()) {
	buf := make([]byte, 8192)
	for {
		n, err := s.pty.Read(buf)
		if n > 0 {
			s.hub.Output(buf[:n])
		}
		if err != nil {
			break
		}
	}
	atPumpEnd(s) // (tests) the PTY is read to its end; the exit frame is next
	s.hub.End(termwire.Exit{})
	waitErr := s.cmd.Wait()
	if s.relay != nil {
		s.relay.Close()
	}
	if s.cleanup != nil {
		s.cleanup()
	}
	onExit()
	// Exit status + uptime make an instantly-dying shell (sandbox init failure —
	// its stderr goes to the PTY, not the log) visible server-side: exit 127 +
	// sub-second uptime = the sandbox never reached the shell.
	slog.Info("terminal session ended", "id", s.ID, "uptime", time.Since(s.born).Round(time.Second), "exit", exitString(waitErr))
	diedAtStart(s, "terminal", waitErr)
}
