package boot

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/xbin-dev/xbin"
	"github.com/xbin-dev/xbin/internal/agentjobs"
	"github.com/xbin-dev/xbin/internal/agenttrace"
	"github.com/xbin-dev/xbin/internal/apptunnel"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/branding"
	"github.com/xbin-dev/xbin/internal/broker"
	"github.com/xbin-dev/xbin/internal/builtins"
	"github.com/xbin-dev/xbin/internal/cgroup"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/deps"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/gitauth"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/harness"
	"github.com/xbin-dev/xbin/internal/homestore"
	"github.com/xbin-dev/xbin/internal/imports"
	"github.com/xbin-dev/xbin/internal/inbox"
	ingressPkg "github.com/xbin-dev/xbin/internal/ingress"
	"github.com/xbin-dev/xbin/internal/llm"
	"github.com/xbin-dev/xbin/internal/proxy"
	"github.com/xbin-dev/xbin/internal/push"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/internal/sbx"
	"github.com/xbin-dev/xbin/internal/sealed"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/signins"
	"github.com/xbin-dev/xbin/internal/tempdemo"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/tilesbx"
	"github.com/xbin-dev/xbin/internal/turnhold"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/vm"
	"github.com/xbin-dev/xbin/internal/watch"
	"github.com/xbin-dev/xbin/internal/wssettings"
)

// watchDebounce coalesces editor save bursts (plans/implementation.md phase 1).
const watchDebounce = 300 * time.Millisecond

// State is everything a boot builds up, step by step, and what serves once
// the steps are done. Exported fields are what the runtime API and tests
// read; the rest is plumbing between steps.
type State struct {
	Cfg    *Config
	WS     string
	Auth   *auth.Auth
	Users  *users.Store
	Reg    *registry.Registry
	Sealed *sealed.Set // the sealed components of this xbind (stepRegistry)
	// sealedDefaults follows what sealed components' default bindings bind (sealeddefaults.go)
	sealedDefaults sealedDefaults
	Hub            *events.Hub
	Run            *runner.Runner
	Term           *term.Manager
	Broker         *broker.Broker
	Proxy          *proxy.Proxy
	Server         *server.Server
	// AgentPolicy is the agent rules delegation asks (the orgs' agent rules,
	// people's agent preferences). Left nil, boot installs the broker's
	// DelegationPolicy (delegation.go); a test sets another before boot.
	AgentPolicy delegation.Policy
	VM          *vm.Manager      // VM sandboxes (vm.go); nil without isolation
	Sbx         *sbx.Registry    // every live sandbox and what the sandbox layer failed at (D112)
	TileSbx     *tilesbx.Manager // the tile-sandbox runtime (tilesandboxes.go, D120)
	// llmListening is the LLM-only listener's socket once it is up
	// (llmsessions.go): what a tile sandbox created with net.llm is given.
	llmListening atomic.Pointer[string]
	Push         *push.Service // the push plane (push.go)
	Inbox        *inbox.Store  // the people's notification inbox (inbox.go, D347; nil: unavailable)
	// AppTunnel is the xbin app's iroh tunnel (apptunnel.go, D204)
	AppTunnel *apptunnel.Service
	// LLM is the LLM connector (llm.go, D226)
	LLM *llm.Service
	// AgentTrace keeps agent sessions' model requests through it, sealed,
	// for their people (agenttrace.go, D354; nil without a connector)
	AgentTrace *agenttrace.Store
	// Signins is the coding-agent sign-in store (signins.go, D230).
	Signins     *signins.Store
	signinFlows *signins.Flows
	// signinTiles: the tiles changed on disk (a rescan) — the sign-in
	// trusts whose tile moved, went or was made again are voided
	// (signins.go). nil: no store.
	signinTiles func()
	held        *push.Holder    // non-primary notifications, kept as would-notify (push.go)
	demo        *tempdemo.State // a temporary demo's state (tempdemo.go; nil: not one)
	Started     time.Time
	// Deployments is the deployments plane: its methods are the registry's,
	// runner's, broker's and terminal manager's deployment hooks (D119c).
	Deployments *deployments.Plane
	// homes is the encrypted homes' store and homePolicy what every
	// session asks of it (enchomes.go, D254); nil without users
	homes      *homestore.Store
	homePolicy *homestore.Policy

	trusted          []netip.Prefix
	externalURL      string
	overlay          string
	webFS, docsFS    fs.FS
	bxDir, baseURL   string
	streams          *ingressPkg.Streams
	forwards         *ingressPkg.Forwards
	reconcileIngress func()
	onVMPolicy       func(old, cur vm.Policy) // a VM policy change, for the tile-sandbox runtime (stepTileSandboxes)
	watcher          *watch.Watcher
	watchDone        chan struct{}     // closed when the watch loop has returned (stepWatch, serve's stopWatch)
	turnHold         *turnhold.Tracker // tiles held while an agent works (D344, turnhold.go)
	several          *several          // …and sessions that have several (turnhold_several.go)
	settling         *settling         // the turns that are over and whose saves are on their way (turnsettle.go)
	priv             Privileges
	rootfs           string // --isolate's rootfs, absolute (stepConfine)
	uidRange         bool   // sandboxes map a delegated sub-id range (stepIsolation)
	uidRangeNote     string // why not
	// settings is the workspace settings file (D175, D180): one store for
	// the terminals, the broker (stepBroker) and the server (stepServer).
	settings *wssettings.Store
	// sandboxBasePins is the base of every tile-sandbox definition, archived
	// ones included (plans/tile-sandbox-runtime.md §9) — one of the pin
	// sources the boot's base-image GC passes keep (pinnedBases). An error
	// (the definitions file can't be read) makes the pins unknown, so
	// nothing is released. stepWorkspace sets it (tilesbx.DefBases), so it
	// answers by stepIsolation.
	sandboxBasePins func() ([]string, error)
	// memDefault is the per-tile memory cap's default as configured
	// (XBIN_LIMIT_MEM): the cgroup step's where xbind's cgroup is
	// delegated, else what the tile limits report, not enforced (D203).
	memDefault int64
	cgroups    *cgroup.Manager // xbind's own cgroup and what is made in it (stepOwnCgroup)
	machineOOM machineOOM      // what the kernel ended for memory that ran out for everybody (machineoom.go)
	// importSvc and importSrc are imported tiles' update service and source
	// (imports.go): built with the broker, started by stepImports, stopped
	// first at shutdown.
	importSvc *imports.Service
	importSrc *gitsrc.Remote
	// importSignIns are the sign-ins imports use (imports.go): a rescan
	// that finds a tile deleted drops its sign-in (SweepTiles).
	importSignIns *gitauth.Store
	// harness is the coding agents' managed versions (harness.go, D339):
	// built by stepHarnesses, wired into the server by stepServer, stopped
	// at shutdown (stopHarnessKick ends its settings follower).
	harness         *harness.Service
	stopHarnessKick func()
	jobs            atomic.Pointer[agentjobs.Service] // scheduled tile-agent jobs (agentjobs.go, D346)
	phones          atomic.Pointer[push.Service]      // who has a phone here, asked by the inbox, which opens before the push plane (inbox.go)
	given           agentGiven                        // who has a workspace agent by name (agentwarm.go)
}

// Step is one named stage of a boot. Steps run in list order; the order is
// load-bearing (see the edges noted on each) and asserted by a test.
type Step struct {
	Name string
	Run  func(*State) error
}

// Steps is the boot sequence. Edges that matter:
//   - workspace before privileges: root seeds AGENTS.md/CLAUDE.md into a
//     workspace it may not own afterwards.
//   - own-cgroup directly after privileges: as the user the cgroup is
//     delegated to, and before anything is started. What runs already is in
//     the cgroup the tiles' limits come from and keeps it from giving any:
//     the vault step's volume servers did, on every restart.
//   - auth+users before homes: the legacy home/ migration's target is the
//     sole user (or sole admin) the store knows.
//   - registry before broker: the essential-tile backfill rescans the
//     registry and then creates per-component repos.
//   - broker before vault/proxy/ingress/isolation/server: they wire into it.
//   - server last before watch/serve: every handler is registered by then.
//   - confine first after privileges: the registry and broker steps run git
//     on tiles (repo init, template repos), which must already be confined.
//   - isolation and vm before tile-sandboxes: the runtime reads the uid
//     mapping and the VM manager; tile-sandboxes before server, which
//     mounts its routes.
//   - workspace before isolation: the tile-sandbox definitions' base pins
//     (sandboxBasePins) must answer before isolation's base-image GC.
//   - encrypted-homes after vault, cgroup and isolation (the vault's mode,
//     a hold's leaf, sandboxes on or off) and before server (GET /homes,
//     the alerts, the seal's hook).
//   - go-cache before watch and always-on, which start the first builds:
//     those use what there is of the shared Go caches (gocache.go).
//   - go-build-versions after server: the D166 upgrade check (decided in
//     the registry step, before any build) starts its first pass in the
//     background once everything else runs; its routes are mounted.
//   - imported-tiles last: the update service's first pass may install a
//     version (the runner, the server and the push plane must be there).
//   - harnesses after terminals, broker and isolation (the bx, the settings,
//     the workspace's harness bound, the rootfs) and before tile-sandboxes
//     and server: every sandbox the runtime starts binds the store, and the
//     server serves its routes (D339).
var Steps = []Step{
	{"workspace", (*State).stepWorkspace},
	{"privileges", (*State).stepPrivileges},
	{"own-cgroup", (*State).stepOwnCgroup},
	{"confine", (*State).stepConfine},
	{"auth+users", (*State).stepAuthUsers},
	{"homes", (*State).stepHomes},
	{"registry", (*State).stepRegistry},
	{"terminals", (*State).stepTerminals},
	{"assets", (*State).stepAssets},
	{"broker", (*State).stepBroker},
	{"vault", (*State).stepVault},
	{"proxy", (*State).stepProxy},
	{"ingress", (*State).stepIngress},
	{"cgroup", (*State).stepCgroup},
	{"limit-alerts", (*State).stepLimitAlerts},
	{"isolation", (*State).stepIsolation},
	{"harnesses", (*State).stepHarnesses},
	{"vm", (*State).stepVM},
	{"tile-sandboxes", (*State).stepTileSandboxes},
	{"encrypted-homes", (*State).stepEncHomes},
	{"tile-limits", (*State).stepTileLimits},
	{"server", (*State).stepServer},
	{"tile-deletes", (*State).stepTileDeletes}, // open records settled before the watcher (tiledelete.go, D351)
	{"go-cache", (*State).stepGoCache},
	{"watch", (*State).stepWatch},
	{"always-on", (*State).stepAlwaysOn},
	{"go-build-versions", (*State).stepGoVersions},
	{"imported-tiles", (*State).stepImports},
	{"agent-jobs", (*State).stepAgentJobs},
}

// Run boots the workspace described by cfg and serves it until ctx is done
// (a signal, in main; the test's cancel). Every failure is an error — no
// os.Exit — and the console listener is cfg.Listener when given.
func Run(ctx context.Context, cfg *Config) error {
	st, err := prepare(cfg)
	if err != nil {
		return err
	}
	return st.serve(ctx)
}

// prepare runs the boot steps for cfg: everything Run does before it
// serves. A test that needs the built state (the route table, the sealed
// set) calls it and then serves itself.
func prepare(cfg *Config) (*State, error) {
	d, err := cfg.Validate()
	if err != nil {
		return nil, err
	}
	st := &State{Cfg: cfg, WS: d.ws, trusted: d.trusted, externalURL: d.externalURL, overlay: d.overlay,
		Started: time.Now(), priv: cfg.Privileges}
	if st.priv == nil {
		st.priv = OSPrivileges{}
	}
	allowThreads() // threads.go
	if os.Getpid() == 1 {
		go reapZombies()
	}
	for _, s := range Steps {
		if err := s.Run(st); err != nil {
			return nil, fmt.Errorf("%s: %w", s.Name, err)
		}
	}
	return st, nil
}

// ---- the steps, in order ----

// Auto-init an empty workspace mount (deployment.md §install), then backfill
// infrastructure files into workspaces created by older xbind. Only this:
// unlike app content, its absence is never deliberate — agents depend on
// AGENTS.md. (Home dotfiles are no longer backfilled here: homes are per-user
// and seeded lazily on first terminal, tm.SeedHome below.)
func (st *State) stepWorkspace() error {
	ws := st.WS
	if _, err := os.Stat(filepath.Join(ws, "xbin.json")); err != nil {
		slog.Info("initializing workspace", "dir", ws)
		if err := InitWorkspace(ws); err != nil { // bind-ok: st.WS, the workspace root the operator started xbind on, before anything of it runs (it has no xbin.json yet)
			return fmt.Errorf("auto-init: %w", err)
		}
	}
	for _, f := range []string{"AGENTS.md"} {
		if err := seedTemplateFile(ws, f); err != nil {
			slog.Warn("backfill", "file", f, "err", err)
		}
	}
	if _, err := os.Lstat(filepath.Join(ws, "CLAUDE.md")); err != nil {
		_ = os.Symlink("AGENTS.md", filepath.Join(ws, "CLAUDE.md"))
	}
	// Every tile-sandbox definition pins its base (§9): the GC passes of
	// stepIsolation and stepVM keep them. It reads data/sandboxes.json
	// itself, before the runtime exists; an unreadable file releases nothing.
	st.sandboxBasePins = func() ([]string, error) { return tilesbx.DefBases(ws) }
	return nil
}

// D13(b): started as root on a workspace owned by someone else → become
// that user (unless tier-2 scope uids need us to stay root).
func (st *State) stepPrivileges() error {
	if st.priv.Euid() == 0 && !st.Cfg.ScopeUIDs {
		return st.priv.DropToOwner(st.WS)
	}
	return nil
}

func (st *State) stepAuthUsers() error {
	a, err := auth.Load(st.WS, st.Cfg.NoAuth)
	if err != nil {
		return err
	}
	// Human users (plans/multi-user.md). No users configured ⇒ single-user
	// mode: the root token is the only principal.
	userStore, err := users.Open(filepath.Join(st.WS, "data"))
	if err != nil {
		return err
	}
	// Before anything can give an account a uid — a partition's re-adoption
	// at the proxy step's first schedule is the earliest — the guard that no
	// uid is given past an encrypted home of the account's (D254; the
	// review's F3: it was installed only at the encrypted-homes step).
	// Detached needs the workspace and the tombstones, nothing else.
	userStore.SetUIDGuard(homesUIDGuard(homestore.New(homestore.Options{Root: st.WS, Retired: userStore.WasRetired})))
	a.SetUsers(userStore)
	if n := userStore.Count(); n > 0 {
		slog.Info("multi-user mode", "users", n)
	}
	// Dev convenience: with auth on and no users yet, seed a known admin so
	// you can sign in immediately and iterate on the multi-user UI. DEV ONLY
	// (gated on --dev, which never runs in production).
	if st.Cfg.Dev && !st.Cfg.NoAuth && userStore.Count() == 0 {
		if _, err := userStore.Upsert(users.User{
			ID: "admin", Name: "Dev Admin", Role: users.RoleAdmin,
		}, "admin"); err == nil {
			slog.Warn("dev: seeded admin user — login 'admin' / 'admin' — DEV ONLY, never expose")
		}
	}
	st.Auth, st.Users = a, userStore
	return nil
}

// Per-user terminal homes (decision D6, amended): migrate a legacy shared
// home/ to homes/<user>. The target is the workspace's one human when that's
// unambiguous (the sole user, else the sole admin), otherwise the token
// principal's "owner" — reassign later with a plain `mv homes/owner
// homes/<user>`. Bails (refusing to start) only when BOTH forms hold real
// data, so nothing is ever merged by guesswork.
func (st *State) stepHomes() error {
	homeTarget := "owner"
	if all := st.Users.List(); len(all) == 1 {
		homeTarget = all[0].ID
	} else if len(all) > 1 {
		var admins []string
		for _, u := range all {
			if u.IsAdmin() {
				admins = append(admins, u.ID)
			}
		}
		if len(admins) == 1 {
			homeTarget = admins[0]
		} else {
			slog.Warn("home migration: several admin users — a legacy home/ (if any) becomes homes/owner; reassign with `mv homes/owner homes/<user>`")
		}
	}
	if moved, err := term.MigrateHomes(st.WS, homeTarget, pristineHomeFile); err != nil {
		return fmt.Errorf("per-user home migration: %w", err)
	} else if moved != "" {
		slog.Info("migrated legacy shared home/ to a per-user home", "to", moved)
	}
	return nil
}

func (st *State) stepRegistry() error {
	// Sealed components (internal/sealed, D227): the running binary's own
	// code, rendered from its embedded trees into .xbin/sealed/ before the
	// first scan, so the registry holds them from the start; their data
	// stamps are read, and claimed, before the broker provisions anything.
	set, err := st.openSealed()
	if err == nil {
		// Who holds delegation (D228) is this table's word, and nothing
		// else's: installed here, before the server step refuses a holder
		// that is trusted chrome (Server.DelegationChromeConflict). An
		// empty table — a release build — delegates for nobody.
		auth.SetDelegateHolders(func(component string) bool {
			c, ok := set.Component(component)
			return ok && c.Capabilities.Delegate
		})
		// …and where on a holder's backend xbind delivers its notices: the
		// row's Notify, nothing a workspace or a request says
		auth.SetDelegateNotify(func(component string) string {
			if c, ok := set.Component(component); ok && c.Capabilities.Delegate {
				return c.Notify
			}
			return ""
		})
	}
	if err != nil {
		return err
	}
	st.Sealed = set
	// A write of the workspace manifest a stop interrupted is finished from
	// its journal before the first read of it (registry wsfile.go, D308):
	// after the privilege drop, so a file it makes is the owner's. The
	// registry's every read and write would finish it too; this says so in
	// the log at boot. A journal that can't be copied (a read-only
	// workspace) is what the registry reads in the file's place.
	if err := registry.RecoverWorkspaceManifest(st.WS); err != nil {
		slog.Warn("boot: workspace xbin.json", "err", err)
	}
	reg, err := registry.OpenSealed(st.WS, set.Registry)
	if err != nil {
		return err
	}
	st.Reg = reg
	st.Hub = events.NewHub()
	st.Run = runner.New(st.WS, st.Auth, st.Hub, reg)
	st.Run.SealedPrebuilt = sealedPrebuilt(set)
	st.Run.SealedVerify = func(c *registry.Component) error { return set.Verify(c.Path) } // at every spawn, and only there
	st.Run.SealedCompile = st.sealedDev()                                                 // only a development xbind compiles one (D227)
	st.Run.StockBuild = sealed.NewTileBuilds(st.sealedBin()).Of                           // a builtin tile nobody changed (D415)
	st.Sbx = sbx.New()
	st.Run.Sandboxes = st.Sbx
	st.bootGoVersions() // before any build: an earlier xbind's builds say the check is due (goversions.go)
	st.bootKernelUse()  // before any backend: what they use that the next release refuses (kerneluse.go)
	// The deployments plane loads its records before the first Provision
	// (broker.New), so a pinned primary's code is what the registry composes.
	dp := &deployments.Plane{Root: st.WS, Reg: reg, Hub: st.Hub, Run: st.Run,
		OwnerRef: st.Users.Owner, OptInClosed: st.Cfg.tileDeploysClosed()}
	reg.PinnedPrimary, reg.NextScopes = dp.PinnedPrimary, dp.NextScopes
	if err := dp.Boot(); err != nil {
		return fmt.Errorf("deployments: %w", err)
	}
	st.Deployments = dp
	// Materialize deps/ symlinks and the generated go.work (phase 3).
	for _, p := range deps.Reconcile(reg) {
		slog.Warn("deps", "problem", p)
	}
	if err := deps.GoWork(reg, deps.SDKPath()); err != nil {
		slog.Warn("go.work", "err", err)
	}
	return nil
}

func (st *State) stepTerminals() error {
	ws, reg := st.WS, st.Reg
	st.baseURL = "http://" + st.Cfg.Listen
	// Make `bx` runnable in terminals. In the container it's already on PATH
	// (/opt/xbin/bin, Dockerfile); in dev/host mode it usually isn't, so we
	// prepend the directory holding the bx binary.
	st.bxDir = locateBx(st.Cfg.Bin, st.Cfg.Dev)
	if st.bxDir == "" {
		slog.Warn("bx CLI not found; terminals won't have it on PATH (build it: CGO_ENABLED=0 go build -o bin/bx ./cmd/bx, or set XBIN_BIN)")
	}
	bxDir, baseURL := st.bxDir, st.baseURL
	tm := term.NewManager(ws, func() []string {
		// HOME and XBIN_TOKEN are per-session (per-user home; tile-scoped
		// terminal token, plans/terminal-tokens.md) — the term manager sets
		// them; everything here is session-independent. The owner token never
		// enters a terminal.
		env := []string{
			"XBIN_URL=" + baseURL,
			"XBIN_WORKSPACE=" + ws,
			"XBIN_DOCS=" + filepath.Join(ws, ".xbin", "docs"), // builder docs, on disk
		}
		if bxDir != "" {
			env = append(env, "PATH="+bxDir+string(os.PathListSeparator)+os.Getenv("PATH"))
		}
		return env
	})
	tm.Listen = st.Cfg.Listen           // for the internet-scope relay host-forward to xbind
	tm.SeedHome = seedHomeSkeleton      // .zshrc/.bashrc/… into a fresh per-user home
	tm.HomeSkeleton = homeSkeletonFiles // …and, by a confined run, into a tile's fresh home (D255)
	tm.Tokens = st.Auth                 // per-session tile-scoped terminal tokens (plans/terminal-tokens.md)
	if bxDir != "" {                    // the agent host bound into agent sandboxes (D74)
		tm.BxPath = filepath.Join(bxDir, "bx")
	}
	tm.AgentTools = st.agentTools()        // every agent session's MCP server from xbind (D343, agenttools.go)
	tm.RegisterAnalystTools(tm.AgentTools) // …and the analyst's, an analysis's hidden session's alone (D356, term/analysistools.go)
	// A tile's layer built on an older base moves to the current one at its
	// next session start, while the workspace setting is on (D175).
	st.settings = wssettings.New(filepath.Join(ws, "data", "workspace-settings.json"))
	tm.BaseAutoUpdate = st.settings.BaseAutoUpdate
	term.Version = st.Cfg.Version
	// D17a: a non-admin's terminal masks out the source of every tile below
	// their read level — the mount-level half of the same visibility rule the
	// tile list applies (chrome isn't a registry component, so no exception
	// needed here).
	tm.HiddenTiles = func(p auth.Principal) []string {
		var hide []string
		for _, c := range reg.Components() {
			if !c.Sealed && !p.CanReadTile(c.Path) { // a sealed component has no directory to mask
				hide = append(hide, c.Path)
			}
		}
		return hide
	}
	tm.TileApart = st.tileApart // of one nested in another (nestedtiles.go)
	// D40: restricted terminals mount an ALLOW-LIST view — only readable
	// components are bound, and the workspace root files are replaced with
	// redacted copies (xbin.json filtered to readable rows — the full file
	// is the whole grants/bindings topology incl. public hostnames; go.work
	// covering only readable modules so builds don't chase absent dirs).
	// A view's go.work covers the components it binds — readable at open —
	// and is re-rendered as the workspace changes (term.RefreshViews, from
	// the watch loop): its go line follows the modules' (D166).
	tm.ViewGoWork = func(readable []string) string {
		in := make(map[string]bool, len(readable))
		for _, r := range readable {
			in[r] = true
		}
		return deps.GoWorkFor(reg, deps.SDKPath(), func(path string) bool { return in[path] })
	}
	tm.TermView = func(p auth.Principal) ([]string, map[string][]byte) {
		var readable []string
		for _, c := range reg.Components() {
			if !c.Sealed && p.CanReadTile(c.Path) { // nor one to bind
				readable = append(readable, c.Path)
			}
		}
		canRead := func(path string) bool { return p.CanReadTile(path) }
		files := map[string][]byte{
			"xbin.json": registry.RedactedManifestJSON(reg.Workspace(), canRead),
		}
		if gw := tm.ViewGoWork(readable); gw != "" {
			files["go.work"] = []byte(gw)
		}
		for _, name := range []string{"AGENTS.md", ".gitignore"} {
			if b, err := os.ReadFile(filepath.Join(reg.Root, name)); err == nil {
				files[name] = b
			}
		}
		return readable, files
	}
	st.Term = tm
	tm.Sandboxes = st.Sbx
	tm.HasDeploymentRecord = st.Deployments.HasRecord   // the checkpoint fetch remote in sessions
	tm.TileDeployments = st.Deployments.TileDeployments // a session's target deployment (D127p)
	tm.LayerKey = reg.LayerKey                          // a session's layer: its tile's, or its directory's own (registry tilenameskeys.go)
	tm.TileAt = func(rel string) (string, bool) {       // a session opens on a registered tile (term/sessiondir.go)
		c, _, ok := reg.Resolve(rel)
		if !ok || c == nil || c.Sealed { // (a sealed component has no terminal, D227)
			return "", false
		}
		return c.Path, true
	}
	tm.NotTileWhy = reg.InertWhy               // an inert directory says what it is, and where a terminal opens (registry tilenames.go)
	wireDeploymentSessions(st.Deployments, tm) // protect and reassignment move sessions (deploywire.go)
	return nil
}

func (st *State) stepAssets() error {
	st.webFS, st.docsFS = xbin.WebFS(), xbin.DocsFS()
	if st.Cfg.Dev {
		if src := devSourceDir(); src != "" {
			slog.Info("dev mode: serving web/ and docs/ from disk", "dir", src)
			st.webFS = os.DirFS(filepath.Join(src, "web"))
			st.docsFS = os.DirFS(filepath.Join(src, "docs"))
		}
	}
	// Materialize the builder docs on disk (XBIN_DOCS) so a terminal — sandboxed
	// or not — can read AGENTS.md's companions (elements.md, auth.md, …) as files.
	if err := extractFS(st.docsFS, filepath.Join(st.WS, ".xbin", "docs")); err != nil {
		slog.Warn("extract docs", "err", err)
	}
	return nil
}

// Broker: grants/RBAC policy, vault, resources (plans/auth.md).
func (st *State) stepBroker() error {
	if err := useTestMachine(); err != nil { // XBIN_TEST_MACHINE, before the disk monitor's first reading (machineenv.go)
		return err
	}
	ws, reg, userStore := st.WS, st.Reg, st.Users
	brk, err := broker.New(reg, st.Hub, st.Cfg.ScopeUIDs && st.priv.Euid() == 0, broker.WithDiskStatfs(hostMachine.statfs))
	if err != nil {
		return err
	}
	brk.Settings = st.settings // the partitioned tiles' switches (D180), the store the server serves
	brk.ProbeMounts = true     // a server that lets xbind mount nothing says so at the unseal, not at the first tile
	brk.SetKernelUse(st.Run.KernelUse, st.kernelUnwatched)
	// Tile deployments: the tile-life hooks (transfer, creation, leftovers)
	// and the server's deployment questions answer from the plane.
	dp := st.Deployments
	brk.DeploymentHooks = broker.DeploymentHooks{
		RewriteDeploymentOwner: dp.RewriteDeploymentOwner, ResetDeploymentState: dp.ResetDeploymentState,
		AdoptDeploymentRecord:   dp.AdoptDeploymentRecord,
		SetAsideDeploymentState: dp.SetAsideDeploymentState,
		DeploymentLeftovers:     dp.DeploymentLeftovers, DeploymentCodeRoot: dp.CodeRoot,
		DeploymentExists: dp.HasDeployment, AddressableDeployments: dp.Addressable,
		DeploymentSummary: dp.PrimarySummary, RestoreDeploymentState: dp.RestoreDeploymentState,
	}
	brk.DeploymentAnswers = broker.DeploymentAnswers{PrimaryOf: dp.Primary, DeploymentsOf: dp.DeploymentsOf,
		RecordHeld: dp.RecordHeld, AddressedDeployment: dp.Addressed, RegistrationsActive: dp.RegistrationsActive,
		DeploymentEdges: dp.EdgePolicies, ReadDeploymentFile: dp.ReadDeploymentFile,
		WriteDeploymentFile: dp.WriteDeploymentFile, RemoveDeploymentFile: dp.RemoveDeploymentFile,
	}
	dp.IsAdmin, dp.MayManage, dp.Provision = brk.IsAdmin, brk.MayManageDeployments, brk.Provision
	dp.AdminFrameDriver = brk.AdminFrameDriver // the admin tile's manager acts (D127m, extended)
	dp.RunNow, dp.DropRegistrations = brk.RunNow, brk.DropDeploymentRegistrations
	dp.DropDeploymentFiles = brk.DropDeploymentFiles
	dp.ResetData, dp.DropData = brk.ResetDeploymentData, brk.DropDeploymentData // (scope, name) namespaces
	dp.DataOf, dp.JoinData = brk.DeploymentData, brk.JoinDeploymentData
	dp.VaultCopy, dp.VaultPlaceholders = brk.VaultCopy, brk.VaultPlaceholders // a vault per deployment
	// The data acts beyond main: seed, backup, quota (deploywire.go).
	wireDeploymentData(dp, brk)
	wireImports(dp, brk)                                  // imported tiles (D288): the plane into the broker
	if err := st.wireImportService(dp, brk); err != nil { // …the source and the update service (imports.go, D289)
		return err
	}
	// Embedded optional tile catalog (plans/tile-sharing.md).
	if set, err := builtins.Load(xbin.BuiltinTilesFS()); err != nil {
		slog.Warn("builtin tiles", "err", err)
	} else {
		brk.SetBuiltins(set)
	}
	// Embedded builtin template catalog (plans/templates.md).
	if set, err := builtins.LoadTemplates(xbin.BuiltinTemplatesFS()); err != nil {
		slog.Warn("builtin templates", "err", err)
	} else {
		brk.SetBuiltinTemplates(set)
	}
	// Materialize builtin templates as read-only git repos so instances can
	// carry a `template` remote and pull upstream fixes (plans/agent-v2.md).
	brk.MaterializeTemplateRepos(xbin.BuiltinTemplatesFS())
	// Builtin update tracking (plans/builtin-updates.md): offer newer embedded
	// scaffold/tiles to existing workspaces without trampling customizations.
	{
		tileSet, _ := builtins.Load(xbin.BuiltinTilesFS())
		updater := builtins.NewUpdater(reg.Root, tileSet, xbin.TemplateFS())
		brk.SetUpdater(updater)
		// Backfill ESSENTIAL builtin tiles into workspaces created before they
		// existed (newer chrome targets them — the shell's ⚑ opens
		// tiles/organisations). Ledgered in data/backfills.json: a deliberate
		// delete sticks across restarts. On first-seen PRESENT units the
		// ledger records them untouched, so fresh workspaces never reinstall.
		if installed, err := updater.BackfillEssentials(filepath.Join(ws, "data", "backfills.json")); err != nil {
			slog.Warn("essential-builtin backfill", "err", err)
		} else if len(installed) > 0 {
			slog.Info("backfilled essential builtin tiles", "tiles", installed)
			_ = reg.Rescan()
			// Members should be able to SEE the new chrome tile: extend the
			// workspace defaults only where the admin already runs a defaults
			// regime (fresh-store seeding is untouched; empty defaults on an
			// old workspace stay empty — access changes are the admin's call).
			if dt := userStore.DefaultTiles(); len(dt) > 0 {
				changed := false
				for _, t := range installed {
					if _, ok := dt[t]; !ok {
						dt[t] = users.LevelRead
						changed = true
					}
				}
				if changed {
					if err := userStore.SetDefaultTiles(dt); err != nil {
						slog.Warn("backfill defaults", "err", err)
					}
				}
			}
		}
	}
	// After a broker-driven structure change (tile import), reconcile deps and
	// regenerate go.work immediately so the new tile is usable at once.
	brk.OnStructureChange = func() {
		deps.Reconcile(reg)
		if err := deps.GoWork(reg, deps.SDKPath()); err != nil {
			slog.Warn("go.work", "err", err)
		}
		if st.Term != nil {
			st.Term.RefreshViews() // open restricted terminals' go.work too
		}
		brk.EnsureComponentRepos() // new/imported components get their own git repo
	}
	brk.EnsureComponentRepos() // migrate existing components to per-component repos
	// builtin template instances merge xbin.json by keys (templaterepo_driver.go); off the boot path
	go brk.EnsureTemplateMergeDrivers()
	brk.Users = userStore
	brk.TileApart = st.tileApart // whose files the outer tile's path doesn't show (nestedtiles.go)
	// a person's partition token authenticates only while covered (plans/partitions/02 §2)
	st.Auth.SetPartitionCoverage(brk.PartitionCovered)
	// D54: a terminal's network on an org-owned tile is the org's network
	// sets; the broker knows ownership + sets, the term manager asks.
	st.Term.TermNet, st.Term.TermNetOwned = brk.TermNetFor, brk.TermNetOwned
	st.Term.TileRepo = brk.EnsureTileRepo // a tile written by hand since the start
	// D320: the limits on open sessions are the governors' (the broker's
	// store); the term manager counts what is open
	st.Term.SessionLimits, brk.OpenSessions = brk, st.Term.OpenSessions
	// D229: the harnesses an agent session may run on a tile are its orgs'
	// and the workspace's to say; the broker knows both.
	st.Term.AgentGate = func(_ auth.Principal, tile, harness string) error { return brk.AgentHarnessGate(tile, harness) }
	brk.HoldTermEnv = st.Term.HoldEnv     // a restore swaps the terminal layer in whole (WP-9)
	brk.HoldTermLayer = st.Term.HoldLayer // a create moves a removed tile's layers aside (broker tilenames.go)
	brk.ExternalURL = st.externalURL
	brk.SweepNamespaces()               // crashed data acts become partial, unclaimed namespaces orphaned (08-data §9.3)
	brk.LoadDeploymentBackupSchedules() // each deployment's own backup schedule (08-data §11.3)
	st.Broker = brk
	return nil
}

// Vault encryption barrier (docs/auth.md §vault, plans/vault-data.md); the
// mode is ResolveVaultMode's.
func (st *State) stepVault() error {
	brk, cfg := st.Broker, st.Cfg
	brk.AllowInsecureVault = cfg.InsecureVault || cfg.NoAuth
	if done, err := st.demoVault(); done || err != nil { // a temporary demo's own passphrase (tempdemo.go)
		return err
	}
	switch ResolveVaultMode(cfg, brk.Barrier().Initialized()) {
	case VaultFromEnv:
		if err := brk.UnsealOrInit(cfg.VaultPassphrase); err != nil {
			return fmt.Errorf("vault unseal: %w", err)
		}
		slog.Info("vault: encryption at rest active (auto-unsealed from env)")
	case VaultPlaintext:
		slog.Warn("vault: NO encryption at rest — data is plaintext on disk (--insecure-vault/--no-auth). Set XBIN_VAULT_PASSPHRASE or drop the flag to encrypt")
	case VaultDevKey:
		// Dev convenience: init on first run, unseal on later runs, with a fixed
		// in-source key (INSECURE — dev only), so encryption-at-rest is exercised
		// without extra setup.
		if err := brk.UnsealOrInit(devVaultPassphrase); err != nil {
			return fmt.Errorf("vault dev-init: %w", err)
		}
		slog.Warn("vault: encryption at rest active with a built-in DEV key (INSECURE — dev only; use XBIN_VAULT_PASSPHRASE or manual unseal in production)")
	case VaultSealed:
		slog.Warn("vault: encrypted and SEALED — an admin must unseal it after login (bx vault unseal, or the admin console); secret reads/writes fail until then")
	default:
		slog.Warn("vault: LOCKED — no encryption configured. An admin sets it up after login (bx vault unseal, or the admin console); secret storage is refused until then")
	}
	return nil
}

func (st *State) stepProxy() error {
	reg, run, hub, brk, userStore := st.Reg, st.Run, st.Hub, st.Broker, st.Users
	px := &proxy.Proxy{Reg: reg, Runner: run, Hub: hub, Policy: brk.Policy}
	// Which deployment a call reaches, and in what role (09-fabric §4): the
	// broker's Route, over qualified refs the plane's records resolve.
	px.Route = func(p auth.Principal, c *registry.Component, q string) proxy.Decision {
		return proxy.Decision(brk.Route(p, c, q))
	}
	// …and one that addresses a partitioned tile's global instance
	// (?xbin-partition=global, plans/partitions/05 §6).
	px.RouteGlobal = func(p auth.Principal, c *registry.Component, q string) proxy.Decision {
		return proxy.Decision(brk.RouteGlobal(p, c, q))
	}
	px.Deployments = st.Deployments
	px.ReaderClamp = brk.ReaderClamp // a preview's calls (D234)
	st.wirePartitionProxy(px)        // user partitions start through the runner's adapter (partitionroute.go)
	// D29: backends get the driving user attributed (X-XBin-User[-Level]).
	px.UserLevel = func(uid, tile string) string {
		acc, ok := userStore.Access(uid)
		if !ok {
			return ""
		}
		return acc.TileLevel(tile)
	}
	brk.SetDispatch(broker.DispatchViaProxy(px))
	brk.SetBusDispatch(broker.DispatchBodyViaProxy(px))
	run.EnvForComponent = brk.EnvFor
	// What each tile deployment runs and spawns with (runner/deploy.go); the
	// primary of a tile without a record keeps its work tree and today's env.
	// The env is the broker's per deployment, the same values everywhere, and
	// so are the volumes behind them, which each version holds while it runs
	// (runner/volumes.go; 08-data §3.6).
	dp := st.Deployments
	dp.TileEnv = brk.EnvFor
	run.DeploymentHooks = runner.DeploymentHooks{CodeFor: dp.CodeFor, SettledCodeFor: dp.SettledCodeFor, Primary: dp.Primary,
		View: dp.View, Materialize: dp.Materialize, Prepare: brk.PrepareStart,
		EnvFor:    func(c *registry.Component, dep string) []string { env, _ := brk.DeploymentEnv(c, dep); return env },
		LimitsFor: dp.LimitsFor, Retained: dp.RetainedTrees}
	run.HoldVolumes = brk.HoldVolumes          // its files and databases, mounted while it runs
	run.AlwaysOnSwitched = dp.AlwaysOnSwitched // a non-primary deployment's alwaysOn switch (07-runtime §11)
	// Approving a net:*/res:*/gpu:* grant restarts the caller so the new egress
	// policy / resource env / GPU devices (all captured at spawn) take effect now:
	// every deployment of the tile with a generation, since authority is per tile.
	brk.OnGrantChange = func(comp string) {
		if c, ok := reg.Component(comp); ok {
			run.ChangedTile(c)
		}
	}
	brk.Sealed = broker.SealedHooks{DataFormat: st.Sealed.DataFormat, RestoreRefusal: st.Sealed.RestoreRefusal} // backups of sealed components (D227)
	brk.StopBackend = run.Stop                                                                                  // lifecycle: disabling stops the backend now
	brk.PauseBackends = st.pauseBackends                                                                        // stopped, and what ran starts again (volumes.go)
	brk.WakeBackends = run.WakeAlwaysOn
	brk.BuildsWith = run.BuildsWith // whose code a tile's build takes: an access line's power rule (D246)
	// A component may spawn only if enabled AND its encrypted tile state is
	// currently accessible (the vault unsealed) — see plans/vault-data.md
	// — and its primary isn't paused by its partition mode (pending or
	// invalid, plans/partitions/01 §2.3).
	refused := func(comp string) string {
		if s := reg.LifecycleState(comp); s != registry.StateEnabled {
			return "is " + s
		}
		// a sealed component's own holds (D227), before anything of its
		// data is looked at: no build, foreign or newer data, no sandboxes
		if why := st.sealedAdmit(comp); why != "" {
			return why
		}
		return brk.PartitionHoldReason(comp)
	}
	run.HoldReason = func(comp string) string {
		if why := refused(comp); why != "" {
			return why
		}
		return brk.EncryptionHoldReason(comp)
	}
	// The question is asked at every request and apart from the words: those
	// may tell of a volume that couldn't be mounted the last time, which stops
	// nobody whose backend runs, nor a start, which tries (runner.ErrHeld).
	run.ShouldRun = func(comp string) bool { return refused(comp) == "" && !brk.EncryptionHold(comp) }
	// ...per deployment: the hold of the namespaces that deployment reaches;
	// the partition hold is the primary's alone (non-primary deployments keep
	// running while a mode switch is pending).
	run.ShouldRunDeployment = func(tile, dep string) bool {
		return reg.LifecycleState(tile) == registry.StateEnabled && st.sealedAdmit(tile) == "" && !brk.DeploymentEncryptionHold(tile, dep) &&
			(dep != st.Deployments.Primary(tile) || brk.PartitionHoldReason(tile) == "")
	}
	brk.SetPartitionStop(func(tile string) { run.StopDeployment(tile, st.Deployments.Primary(tile)) })
	st.wirePartitionRunner()  // people's partitions: caps and mode transitions (partitionrunner.go)
	st.wirePartitionTerm(brk) // people's terminals and agent sessions (partitionterm.go)
	brk.Version = st.Cfg.Version
	brk.ProxyHandler = px // internal archiver calls for backup/restore
	st.Proxy = px
	return nil
}

// Ingress (plans/ingress.md): the L4 stream relay + per-terminator forward
// doors, and their broker/runner wiring. The managers reconcile against
// broker-computed state on boot, binding changes, and rescans.
func (st *State) stepIngress() error {
	run, brk, px := st.Run, st.Broker, st.Proxy
	strm := &ingressPkg.Streams{Dial: run.DialInto}
	fwds := &ingressPkg.Forwards{
		Dir: run.RunDir,
		Handler: func(source string) http.Handler {
			return &ingressPkg.HTTPHandler{
				Source: source, Lookup: brk.IngressLookup,
				Forward: func(w http.ResponseWriter, r *http.Request, rt ingressPkg.Route) {
					px.ForwardIngress(w, r, rt, true)
				},
			}
		},
	}
	brk.IngressSocket = fwds.SocketPath
	brk.DialStream = run.DialInto
	st.reconcileIngress = inTurn(func() {
		strm.Reconcile(brk.IngressStreamSpecs())
		fwds.Reconcile(brk.IngressSources())
	})
	brk.OnIngressChange = st.reconcileIngress
	st.Deployments.ReconcileIngress = st.reconcileIngress
	run.IngressNet = brk.IngressNetFor
	run.IngressFwd = brk.IngressFwdFor
	run.NetLinks = brk.NetLinksFor
	run.Published = brk.PublishedHost
	run.HairpinDial = brk.HairpinDial
	if st.Cfg.ScopeUIDs && st.priv.Euid() == 0 {
		run.SpawnUser = brk.SpawnUser
	}
	st.streams, st.forwards = strm, fwds
	return nil
}

func (st *State) stepServer() error {
	srv := &server.Server{
		Reg: st.Reg, Auth: st.Auth, Hub: st.Hub, Term: st.Term,
		WebFS: st.webFS, DocsFS: st.docsFS,
		ComponentAPI: st.Proxy, Version: st.Cfg.Version,
		SealedGateOff:  st.Cfg.sealedGateOff,
		TempDemo:       st.demo, // a temporary demo's account and link (tempdemo.go; nil: none)
		TrustedProxies: st.trusted,
		ExternalURL:    st.externalURL,
		Overlay:        st.overlay,
		TileAssets:     st.Cfg.TileAssets, // --tile-assets (validated); docs/auth.md §Tile asset gating
		TilesDomain:    st.Cfg.tilesDomain(),
		Brand:          branding.New(filepath.Join(st.WS, "data", "branding.json")), // the workspace's title + icon (D76)
		Settings:       st.settings,                                                 // workspace settings (D175)
		AgentPrefs:     st.agentPrefs(),                                             // people's agent preferences (D229)
	}
	if st.Broker != nil {
		srv.AdminFrameDriver = st.Broker.AdminFrameDriver // who writes imports.allowHosts through the admin tile (wssettings.go)
	}
	if st.Broker != nil && srv.AgentPrefs != nil {
		// a person's saved credential choice for a harness: one of the
		// inputs of Broker.AgentSessionLLM (D229)
		prefs := srv.AgentPrefs
		st.Broker.AgentSaved = func(user, harness string) string { return prefs.Get(user).Harnesses[harness].Credentials }
	}
	if st.Term != nil {
		st.Term.OnChange = srv.TermChanged // the session directory's change stream (D73)
		st.Term.OnEvent = srv.SessionEvent // agent session events (D74)
		st.Term.OnStatus = srv.TermStatus  // agent status changes, for inboxes (native §20)
		st.Term.OnAccount = srv.AgentUsage // a person's coding agents' account and plan usage: theirs alone (D360)
	}
	if st.overlay != "" {
		slog.Info("dev overlay: /c/ files shadowed from disk (manifests excluded)", "dir", st.overlay)
	}
	if m := st.Cfg.TileAssets; m != "" && m != "legacy" {
		slog.Info("strict tile asset gating", "mode", m, "tilesDomain", srv.TilesDomain)
		// Tile origins are same-site: the session cookie becomes
		// __Host-xbin_session so none of them can toss one in (auth/tilebinding.go).
		st.Auth.SetHostCookies(m == "origins")
		if m == "origins" && !secureOrigin(st.externalURL) {
			slog.Warn("--tile-assets=origins over plain http: the tile cookies can't be Secure — serve the workspace and *.<tiles-domain> over TLS (dev: *.localhost is exempt)")
		}
	}
	// One client-IP resolver for everything: login throttle, session IP
	// attribution, and the /c/ warm-IP gate (all trusted-proxy aware).
	st.Auth.SetClientIP(srv.ClientIP)
	st.Broker.Register(srv)
	st.registerRuntimeAPI(srv)
	st.registerSealedAPI(srv) // the admins' read of sealed components (sealedapi.go, D227)
	st.registerVMAPI(srv)
	st.registerSandboxAPI(srv)
	st.registerTileRuntimeHist(srv)                        // a tile's history and peers (tileruntime_hist.go, D384–D386)
	registerDeploymentsAPI(srv, st.Deployments, st.Broker) // the broker answers the state's vault, registrations, edges, disk
	st.registerTileSandboxAPI(srv)
	st.registerTileProcsAPI(srv)      // a tile's processes, ending one, a backend's stop and restart (tileruntime_procs.go, D387)
	st.registerGoVersionsAPI(srv)     // the D166 upgrade check's routes and admin alert
	st.registerHomesAPI(srv)          // people's homes and their alerts (enchomes.go, D254): after the D166 alert, which sets the first source
	st.setupDelegation(srv)           // people's workspace agents (delegation.go, D228)
	srv.AgentHolder = st.Sealed.Agent // which component is the agent here: the table's row (D232), "" in a release without one
	srv.AgentHeld = st.agentHeld      // …and why it can't run, when it can't (wsagent.go)
	st.setupAgentWarm(srv)            // …and whose is started before they ask (agentwarm.go, D415)
	if err := srv.DelegationChromeConflict(); err != nil {
		return err // a holder that is also trusted chrome: its page would approve its own agent's requests
	}
	if err := st.setupPush(srv); err != nil {
		return err
	}
	if err := st.setupAppTunnel(srv); err != nil { // after push and the D166 alert: it chains their hooks
		return err
	}
	if err := st.setupLLM(srv); err != nil { // the LLM connector (llm.go, D226)
		return err
	}
	st.setupSignins(srv)    // people's saved coding-agent sign-ins (signins.go, D230)
	st.setupHarness(srv)    // the coding agents' managed versions: routes, event, alert (harness.go, D339)
	st.setupSeveral(srv)    // which tiles a session may have beside its own (severalsess.go, D441)
	st.setupTurnHold(srv)   // tiles held while an agent works: the router's hold, build now, build first (turnhold.go, D344)
	st.setupAgentJobs(srv)  // scheduled tile-agent jobs: routes, event, pushes (agentjobs.go, D346)
	st.wireSealedDefaults() // a sealed component's slot may default to the connector (sealeddefaults.go)
	st.Server = srv
	return nil
}

// Watch → rescan, live reload, rebuilds.
func (st *State) stepWatch() error {
	w, err := watch.New(st.WS, watchDebounce)
	if err != nil {
		return err
	}
	st.watcher = w
	refreshViews := func() {}
	if st.Term != nil {
		st.Term.Written = writtenTiles(w) // which tiles of a session on several a tool call wrote (severalsess.go)
		refreshViews = st.Term.RefreshViews
	}
	done := make(chan struct{})
	st.watchDone = done
	go func() {
		defer close(done) // the loop ends when the watcher closes (serve's stopWatch)
		if st.Server != nil {
			st.Server.CheckPlanWaits() // what waited when xbind last stopped, against the manifests as they are now
		}
		watchLoop(w, st.Reg, st.Hub, st.Run, st.Broker, st.Deployments, st.turnHold, func() {
			st.reconcileIngress()
			if st.TileSbx != nil {
				st.TileSbx.Reconcile() // a tile gone, its cap or a resource dropped by hand (§7)
			}
			if st.Server != nil {
				st.Broker.ObserveAgentLevels() // a manifest that states or lowers its agent level: on record now (broker/agentlevel.go)
				st.Server.SweepDelegation()    // a tile gone: its standing approvals and the agents' calls into it end (D228)
				st.Server.CheckPlanWaits()     // a manifest changed: a plan's line that waited for it applies now, or ends (D243)
			}
			if st.signinTiles != nil {
				st.signinTiles() // a tile moved, gone or made again: the sign-in trusts in it are void (signins.go)
			}
			if st.importSignIns != nil {
				st.importSignIns.SweepTiles() // a tile deleted: its sign-in for private repositories goes with it (D296)
			}
		}, refreshViews)
	}()
	return nil
}

// stepAlwaysOn starts the backends marked "alwaysOn" (runner/alwayson.go):
// nothing else would — they may never receive a request.
func (st *State) stepAlwaysOn() error {
	go st.Run.WakeAlwaysOn()
	return nil
}
