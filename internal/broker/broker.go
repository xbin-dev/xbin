// Package broker implements the runtime-plane authorization and shared
// resources of plans/auth.md: the grant table and policy (RBAC §3), private
// vaults (§4), and brokered resources — kv, blob, bus, cron, sqlite
// provisioning (§5). It installs itself into the server (API endpoints),
// proxy (policy), runner (per-component env, tier-2 spawn users), and events
// hub (bus filter).
package broker

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/agentpolicy"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/builtins"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/obs"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/signins"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/util"
	"github.com/xbin-dev/xbin/internal/vault"
	"github.com/xbin-dev/xbin/internal/wssettings"
)

// CronPrincipal is the From identity of scheduler-invoked calls.
const CronPrincipal = "xbin/cron"

type Broker struct {
	links linkSessions // the sign-in link's own sessions (usersapi.go; nil in tests without a server)
	Reg   *registry.Registry
	Hub   *events.Hub

	mu        sync.Mutex
	inertNet  sync.Map // component → why its net binding resolves to no egress (D54)
	busEv     sync.Map // bus resource id → *atomic.Int64 published-event count
	resUsageC sync.Map // resource id → *resUsageEntry (walk-heavy sizes, TTL-cached)
	kv        *kvStore
	cron      *cronRunner
	bus       *busSubs       // bus push subscriptions (bussubs.go)
	uids      *uidAllocator  // nil = tier 1
	barrier   *vault.Barrier // vault encryption-at-rest barrier
	// SigninPast is the record of who could change each tile's code before
	// (signins/past.go, D245; boot installs it). nil: nothing is remembered.
	SigninPast *signins.Past
	resenc     *resenc.Manager       // per-resource gocryptfs mounts (filesystem/sqlite)
	holders    volumeHolders         // the backends and tile sandboxes that have volumes now (volumes.go)
	volTypeMu  sync.Mutex            // the volume type records' writes (volumetype.go)
	creatingMu sync.Mutex            // creating's
	creating   map[string]bool       // new tiles' paths a creation is under way at (claimCreation)
	tiles      *builtins.Set         // embedded optional tile catalog (nil = none)
	templates  *builtins.TemplateSet // embedded builtin template catalog (nil = none)
	updater    *builtins.Updater     // builtin update tracking (nil = none)
	// importFacts: what an import line reads of imported tiles (importline.go, D291); nil: no import lines
	importFacts ImportFacts
	Users       *users.Store // human users (nil = single-user/root-only)
	// OnPeopleChanged, if set, is called after people, their access or
	// their orgs changed (usersEvent): boot wires the server's
	// SweepDelegation.
	OnPeopleChanged func()
	// AgentPolicy answers the orgs' rules for people's workspace agents
	// (delegation.go); nil refuses every delegate call (delegation.NoPolicy).
	AgentPolicy delegation.Policy
	// delegateHides is the server's filter for a delegate's listings
	// (Register; delegatelist.go).
	delegateHides func(p auth.Principal, tile string) bool
	// agentPage is the server's side of the notice that names the workspace
	// agent's page (agentpagealert.go; D232).
	agentPage interface {
		AgentPageNotice(user string) (string, bool)
		AgentPageSeen(user string) error
	}
	// inboxPage is the server's side of the notice that names the inbox's
	// page (agentpagealert.go; D347).
	inboxPage interface {
		InboxPageNotice(user string) (string, bool)
		InboxPageSeen(user string) error
	}
	// agentLv is the level of each tile's API people's agents may use, as
	// last approved (agentlevel.go).
	agentLv agentLevels
	// holderN queues xbind's notices to delegation holders (holdernotify.go).
	holderOnce sync.Once
	holderN    *holderNotifier
	// AgentHandle answers a person's agent session for the connection view
	// their agent's page reads (boot: the delegation store); nil: none.
	AgentHandle func(user, holder, id string) (orgs, tiles []string, scoped bool, model string, ok bool)
	disk        *diskMon       // per-scope disk quota + low-disk write-blocking + alerts
	tl          tileLimitState // per-tile resource limits: decisions, hits, the runtime's sources (D203; tilelimits.go)
	tileSbx     tileSbxSlot    // the tile-sandbox runtime's hooks (tilesbx_hooks.go)
	// Settings is the workspace settings store (D175/D180) the server's
	// routes share — the partitioned tiles' switches (policies.go); nil:
	// the workspace's own, opened on first use.
	Settings     *wssettings.Store
	settingsOnce sync.Once
	plim         partitionLimits // data/partition-limits.json (partitionlimits.go, PD-18)
	sl           sessLimitsSlot  // data/session-limits.json: open sessions per person (sessionlimits.go, D320)
	// OpenSessions lists the live terminal and agent sessions, for the
	// session limits' counts (term.Manager.OpenSessions, wired by boot);
	// nil: none are known.
	OpenSessions func() []term.OpenSession

	obs *obs.Plane // tile status, prefs, logs (internal/obs)

	sweeps        nsSweeps         // when the data namespaces were swept (nssweep.go)
	partitionSlot                  // each tile's recorded partition mode (partitionmode.go)
	apartSlot                      // tiles nested in others, set apart from them (codeapart.go)
	partRun       partitionRunSlot // the runner's side of people's partitions (partitionwire.go)
	pbind         personalBindSlot // people's personal binds (personalbind.go, PD-54)

	lostFiles unreadableFiles // files of encrypted volumes that can't be read (volumeevents.go)

	// edgeTallies: (tile, deployment, edge) → *edgeTally, refused and clamped calls (edgepolicy.go).
	edgeTallies sync.Map

	// prsMu serializes cross-tile PR store mutations (numbering + meta
	// rewrites, prs.go).
	prsMu  sync.Mutex
	prOpen prCounts // how many are open per tile (prs.go)

	// pendingSeen is the last-published pending-grant key set (RefreshPending).
	pendingSeen map[string]bool

	// SealHomes, if set, closes every open encrypted home once the barrier
	// is sealed (D254, boot's homes.go: homestore.Store.Seal): the sessions
	// of the people whose homes are open are ended first, saying why. It
	// answers how many sessions it ended, the accounts whose hold could not
	// be ended (a key may still be in memory), and that as an error.
	SealHomes func() (ended int, stuck []string, err error)

	// KeptHome, if set, names the encrypted volume that replaced
	// homes/<id> as its previous home ("": none — D262, homestore's
	// KeptOriginal). A deleted partition holder's home is moved to the
	// orphans (S17) unless it is one: a previous home stays where it is,
	// byte for byte (the owner's rule), and is nobody's home now.
	KeptHome func(id string) string

	// AdminAlerts, if set, is a source of alerts GET /alerts shows admins
	// only, whatever tile they name: the Go build versions alert (D166),
	// which names tiles and their dependency versions.
	AdminAlerts func() []Alert
	// AdminShellAlerts, if set, is a source of alerts GET /alerts also
	// shows an admin's shell: a trusted chrome frame minted under a
	// workspace admin's own login (AdminShell), whose token is otherwise
	// no admin's. The LLM connector's notices (D226) — a quota reached,
	// nothing set up — so an admin meets them where they work, in a shell
	// of any age; the admin's own session and the admin console get them
	// through AdminAlerts.
	AdminShellAlerts func() []Alert

	// OnStructureChange, if set, is called after the broker changes the
	// component tree (e.g. a tile import) so the host can reconcile deps/
	// symlinks and regenerate go.work without waiting for the watcher.
	OnStructureChange func()

	// ExternalURL is the console's configured public base URL (--external-url;
	// "" = none). Preferred when building absolute links (invite links).
	ExternalURL string

	// OnGrantChange, if set, is called with a component whose spawn-materialized
	// access changed (a res:* resource / gpu:* grant, or a `net` interface
	// binding added/revoked) so the host can restart its backend to pick up the
	// new policy/env — those are captured at spawn, not per request.
	OnGrantChange func(component string)

	// OnCapChange, if set, is told a tile's hold on a reserved cap: target
	// after it may have changed: an approve or a revoke of that grant
	// (held = the effective state afterwards), and held=false again whenever
	// a ceiling change strips one (capSweep, caps.go). Boot wires it to the
	// tile-sandbox runtime, which stops a tile's sandboxes when it loses
	// cap:sandboxes (D120). Called on the request goroutine and possibly
	// repeated — return promptly and be idempotent.
	OnCapChange func(tile, capTarget string, held bool)
	// OnSandboxNetChange, if set, is called with a tile whose sandbox-net
	// classes may resolve differently now — a bind or unbind of one, a
	// network-set edit or attachment, a transfer (sandboxnet.go). The tile
	// sandbox runtime re-resolves each running sandbox's class; the tile's
	// own backend is never restarted for it.
	OnSandboxNetChange func(tile string)
	// OnNoTerminal, if set, is told a user whose noTerminal (D88) was just
	// switched on: the tile-sandbox runtime kills the tty execs claimed for
	// them. Called on the request goroutine; return promptly.
	OnNoTerminal func(userID string)

	// OnCredentialMade, if set, is told when someone other than the person
	// made a way into their account — a password set on them, a sign-in
	// link minted for them, an SSO email bound to them, the SSO provider
	// changed under their bound email (partitioncreds.go) — whether or not
	// it is held for their confirmation: what the account alone unlocks
	// (their saved coding-agent sign-ins, D230) must not pass to whoever
	// made it. Called on the request goroutine; return promptly.
	OnCredentialMade func(userID, by string)

	// OnUserSignedOut, if set, is called after a user was signed out
	// everywhere — by an admin, by disabling the account, or by deleting it
	// (deleted) — so per-user state bound to their devices (push
	// registrations) goes with the sessions.
	OnUserSignedOut func(userID string, deleted bool)

	// OnDeviceRemoved, if set, is called after an enrolled app device was
	// removed — revoked on its own (DELETE /devices/{id}), with
	// sign-out-everywhere's ?devices=1, or by a password change that asks for
	// it — so per-device state (its push registration) goes with its key.
	OnDeviceRemoved func(userID, deviceID string)

	// Features, if set, lists what this xbind does beyond the first version
	// for GET /whoami's features: "inbox/1" and "inbox/2" while the
	// notification inbox is up (D347, D438).
	Features func() []string

	// StopBackend, if set, terminates a component's running backend now (used
	// when the owner disables/offloads it; plans/lifecycle.md). Wired to
	// runner.Stop by main.
	StopBackend func(component string)
	// PauseBackends, if set, stops every backend of tiles, of each deployment
	// and each person, and waits until their processes have ended. resume,
	// never nil, starts again in the background what ran of them. It is for a
	// change that an old and a new version can't live through side by side
	// (volumemode.go).
	PauseBackends func(tiles []string) (resume func())
	// ProbeMounts has each unseal say in the log whether this server lets
	// xbind mount volumes at all, by a mount of its own (tryMount).
	ProbeMounts bool
	// WakeBackends, if set, starts the always-on backends that can run now
	// (after an unseal or an enable; runner.WakeAlwaysOn).
	WakeBackends func()
	// BuildsWith lists the other tiles whose code a tile's backend build
	// takes (the runner's, D166) — the power rule of an access line asks it
	// of the tiles that hold power (accessreach.go). nil: only the
	// manifests' deps are read.
	BuildsWith func(c *registry.Component) []string
	// HoldTermEnv, if set, takes a component's persistent terminal layer out
	// of use — its sessions killed, the layer held so none mounts it — until
	// release; a restore swaps a rebuilt layer in meanwhile. Wired to
	// term.Manager.HoldEnv by boot.
	HoldTermEnv func(component string) (release func(), err error)
	// HoldTermLayer is HoldTermEnv for a terminal layer by its key
	// (.xbin/term/<key>): what a creation route moves aside (tilenames.go);
	// term.Manager.HoldLayer by boot.
	HoldTermLayer func(key string) (release func(), err error)

	// AgentModels answers what the LLM connector knows about a model id
	// ("upstream/model"): its upstream, and whether that upstream is marked
	// private — what an org's "private models only" rule asks (D229,
	// agentpolicy.go). nil ⇒ no connector: no model is private.
	AgentModels func(id string) (agentpolicy.ModelRef, bool)
	// AgentConnector answers why a harness (a provider id) can't run on the
	// LLM connector now — its CLI speaks no wire the connector serves, or
	// the connector isn't set up — and nil when it can. nil func ⇒ no
	// connector on this xbind: wherever a tile's sessions must run on it
	// (AgentSessionLLM), no harness starts.
	AgentConnector func(harness string) error
	// AgentSaved answers a person's saved credential choice for a harness
	// ("own", "connector" or ""), from their agent preferences; wired by
	// boot. nil ⇒ nobody saved one.
	AgentSaved func(userID, harness string) string
	// rmTree stands in for the confined removal of a terminal layer
	// (removeTree) in tests; nil = confine.RemoveAll.
	rmTree func(dir string) error

	// ProxyHandler is the element proxy, used to call an archiver tile's API
	// internally (as the owner) for backup/restore (plans/lifecycle.md). Set by
	// main to avoid a broker→proxy import cycle.
	ProxyHandler http.Handler

	// Ingress wiring (plans/ingress.md), set by main:
	// IngressSocket maps a terminator tile to its forward-socket path;
	// DialStream is the netns-reach primitive (runner.DialInto) hairpin flows
	// use; IngressHTTPAddr is the builtin second listener's local dial address
	// ("" = off); OnIngressChange reconciles listeners after binding/manifest/
	// registration changes.
	IngressSocket   func(source string) string
	DialStream      func(ctx context.Context, comp, proto string, port int) (net.Conn, error)
	IngressHTTPAddr string
	OnIngressChange func()

	// Version is the xbind version, stamped into backup manifests.
	Version string
	// Sealed asks the sealed set about a sealed component's data (sealed.go).
	Sealed SealedHooks

	// LLMOffered reports whether the LLM connector is configured, so pickers
	// offer it for openai slots (builtin_http.go, D226); nil = never.
	LLMOffered func() bool

	// AllowInsecureVault permits storing secrets as plaintext at rest when no
	// encryption barrier is configured (dev / --insecure-vault only). When
	// false, vault writes without a barrier are refused rather than written
	// in the clear.
	AllowInsecureVault bool
	DeploymentHooks                     // installed by the deployments plane; nil-safe (deployhooks.go)
	ImportHooks                         // imported tiles: the plane, the source, the update checker (imports.go)
	dials              dialGate         // the dials people make xbind do: counted, and bounded (dialgate.go)
	importAlerts       importAlerts     // imported tiles' alerts for their managers (importnotify.go)
	kernelUse          kernelUse        // which tiles use what the next release refuses them (kerneluse.go)
	DeploymentAnswers                   // the same, for deployments beyond main (deploydata.go)
	starting           startingVersions // the versions deploys are starting (startregs.go)
	backupAlerts       backupAlerts     // what went wrong with the last backups (backup_lost.go)
}

// Close releases what a boot holds open for the daemon's lifetime — the KV
// database (its file lock would block the next open of the same
// workspace), the cron scheduler, the disk monitor and the resources'
// decrypted views (their gocryptfs mounts; called once the backends and
// sandboxes using them are stopped) — so a process can boot the same
// workspace again (the in-process boot tests do), and nothing decrypted
// outlives the daemon.
func (b *Broker) Close() {
	// first what still delivers — notices to delegation holders in flight
	// (holdernotify.go), partition mail's doorbells and sweep
	// (partitionmail_bell.go) — waited for: a delivery reaches a backend
	// through the proxy, which starts it, and that mounts its volumes. Closed
	// after the resources, one in flight mounted them again, and that
	// gocryptfs outlived xbind (a session that ended at shutdown — its
	// encrypted home's hold had ended — sent one). Before the flushes, too,
	// so a ring's last delivery is in what they save.
	b.closeHolderNotes()
	b.closeMail()
	if b.resenc != nil {
		b.resenc.Close() // the idle pass ends, and nothing mounts one again (resenc.ErrClosed)
	}
	if b.cron != nil && b.cron.sched != nil {
		b.cron.sched.Stop()
	}
	if b.disk != nil {
		b.disk.close()
	}
	if b.kv != nil {
		b.kv.close() // kv.db and every namespace's file (deploydata.go)
	}
	b.flushLedgers()   // counts not yet saved (partitionledger.go)
	b.flushLimitHits() // hits not yet saved (tilelimits.go)
}

// Option adjusts a Broker as New builds it, before its disk monitor's
// first scan.
type Option func(*Broker)

// WithDiskStatfs stands statfs in for the disk monitor's reading of the
// workspace partition — its free and total bytes; a test's fixed machine
// (internal/boot's tests boot a whole xbind on one), never a setting.
func WithDiskStatfs(statfs func(dir string) (free, total int64)) Option {
	return func(b *Broker) {
		if statfs != nil {
			b.disk.free = statfs
		}
	}
}

func New(reg *registry.Registry, hub *events.Hub, scopeUIDs bool, opts ...Option) (*Broker, error) {
	b := &Broker{Reg: reg, Hub: hub}
	var err error
	if b.kv, err = openKV(reg.Root); err != nil {
		return nil, err
	}
	if b.barrier, err = vault.Open(filepath.Join(reg.Root, "data", "vault")); err != nil {
		return nil, err
	}
	b.initResEnc()
	if scopeUIDs {
		if b.uids, err = newUIDAllocator(reg.Root); err != nil {
			return nil, err
		}
	}
	b.cron = newCronRunner(b)
	b.bus = newBusSubs(b)
	b.disk = newDiskMon(reg.Root, envQuota(), b.scopeDiskUsage)
	b.disk.sbxUsage, b.disk.onLow = b.sandboxUsage, b.sandboxesLowDisk // disk pressure only (tilesbx_hooks.go)
	b.disk.tiles = b                                                   // raised quotas, their actions and hits (diskraise.go, D203)
	for _, o := range opts {
		o(b)
	}
	go b.disk.run()
	b.holdOpenDeletes()    // a delete or restore a crash left open: its scope's data is mounted, its mode decided, by nothing (tiledelete_restore.go)
	b.initPartitionModes() // before the first Provision: a pending tile's mode is known
	b.Provision()
	return b, nil
}

// scopeDiskUsage measures each scope's resource footprint (blob/sqlite/
// filesystem storage), keyed by scope key, for the disk-monitor quota. It sums
// BOTH the plaintext tree (data/resources/<scope>, used when the vault is off)
// AND the encrypted tree (data/resources-enc/<scope>, the ciphertext once a
// resource is encrypted). A file resource lives in exactly one of them, so the
// sum is its real disk footprint across mixed/migrating states — the
// plaintext-only scan reported ~0 for every encrypted resource, so quotas went
// unenforced for the file plane on production (encrypted) workspaces.
func (b *Broker) scopeDiskUsage() map[string]int64 {
	out := map[string]int64{}
	measure := func(scope string) {
		k, _ := scopeKeys(scope, util.MainDeployment) // main's keys: never an error
		plain, _ := dirUsage(filepath.Join(b.Reg.Root, filepath.FromSlash(k.Plain)))
		enc, _ := dirUsage(filepath.Join(b.Reg.Root, filepath.FromSlash(k.Enc)))
		out[k.Quota] = plain + enc
	}
	measure("")
	for scope := range b.Reg.Scopes() {
		measure(scope)
	}
	return out
}

// UnsealOrInit brings the vault barrier online with a passphrase: initializes
// it on first use (migrating any legacy plaintext), or unseals an existing
// one. Called at boot from XBIN_VAULT_PASSPHRASE, and by the unseal API.
//
// It mounts no volume: each is mounted by who first uses it.
func (b *Broker) UnsealOrInit(passphrase string) error {
	if b.barrier.Initialized() {
		b.noteOldVolumes() // first: from the unseal on anybody may use one (volumetype.go)
		if err := b.barrier.Unseal(passphrase); err != nil {
			return err
		}
	} else {
		if err := b.barrier.Init(passphrase); err != nil {
			return err
		}
		b.migrateVaults()
	}
	if b.ProbeMounts {
		go b.tryMount() // whether this server lets xbind mount at all is in the log soon
	}
	b.resettleAfterUnseal() // a tile a sealed vault paused (partitionmode.go)
	b.wakeBackends()
	return nil
}

func (b *Broker) wakeBackends() {
	if b.WakeBackends != nil {
		go b.WakeBackends()
	}
}

// Barrier exposes the vault barrier (status/seal for the API layer).
func (b *Broker) Barrier() *vault.Barrier { return b.barrier }

// VaultInsecure reports whether secrets are being stored as plaintext at rest
// (no barrier configured) — used to warn operators.
func (b *Broker) VaultInsecure() bool { return !b.barrier.Initialized() }

// Register mounts the broker's /api/xbin/* endpoints.
func (b *Broker) Register(srv *server.Server) {
	srv.RegisterAPI("POST /create", b.apiCreate)
	srv.RegisterAPI("GET /grants", b.apiGrantsList)
	srv.RegisterAPI("POST /grants", b.apiGrantsAdd)
	srv.RegisterAPI("DELETE /grants", b.apiGrantsRevoke)
	srv.RegisterAPI("GET /bindings", b.apiBindingsList)
	srv.RegisterAPI("POST /bindings", b.apiBindingSet)
	srv.RegisterAPI("DELETE /bindings", b.apiBindingSet)
	b.registerPersonalBinds(srv) // GET/POST/DELETE /partitions/binds (personalbind_api.go)
	b.registerPartitionMail(srv) // POST/GET /partitions/mail, POST /partitions/mail/ack (partitionmail_api.go)
	srv.RegisterAPI("PUT /iface-instances", b.apiIfaceInstancesSet)
	srv.RegisterAPI("PUT /ingress-hosts", b.apiIngressHosts)
	srv.RegisterAPI("GET /ingress-routes", b.apiIngressRoutes)
	srv.RegisterAPI("POST /lifecycle", b.apiLifecycleSet)
	srv.RegisterAPI("POST /backup", b.apiBackupNow)
	srv.RegisterAPI("GET /backups", b.apiBackupList)
	srv.RegisterAPI("POST /restore", b.apiRestore)
	srv.RegisterAPI("GET /backup-schedule", b.apiBackupScheduleList)
	srv.RegisterAPI("POST /backup-schedule", b.apiBackupScheduleSet)
	srv.RegisterAPI("DELETE /backup-schedule", b.apiBackupScheduleDelete)
	b.registerBackupKeys(srv) // backup key bundles, export status, erase (backupkeys_api.go)
	srv.RegisterAPI("GET /vault-status", b.apiVaultStatus)
	srv.RegisterAPI("POST /vault-unseal", b.apiVaultUnseal)
	srv.RegisterAPI("POST /vault-seal", b.apiVaultSeal)
	srv.RegisterAPI("POST /vault-rekey", b.apiVaultRekey)
	srv.RegisterAPI("GET /vault/{rest...}", b.apiVaultGet)
	srv.RegisterAPI("PUT /vault/{rest...}", b.apiVaultPut)
	srv.RegisterAPI("DELETE /vault/{rest...}", b.apiVaultDelete)
	srv.RegisterAPI("GET /alerts", b.apiAlerts)
	srv.RegisterAPI("POST /bus/publish", b.apiBusPublish)
	srv.RegisterAPI("GET /bus/subscriptions", b.apiBusSubsList)
	srv.RegisterAPI("PUT /bus/subscriptions", b.apiBusSubsPut)
	srv.RegisterAPI("DELETE /bus/subscriptions/{name}", b.apiBusSubsDelete)
	srv.RegisterAPI("POST /clone", b.apiClone)
	srv.RegisterAPI("GET /kv/{rest...}", b.apiKVGet)
	srv.RegisterAPI("PUT /kv/{rest...}", b.apiKVPut)
	srv.RegisterAPI("DELETE /kv/{rest...}", b.apiKVDelete)
	srv.RegisterAPI("GET /blob/{rest...}", b.apiBlobGet)
	srv.RegisterAPI("PUT /blob/{rest...}", b.apiBlobPut)
	srv.RegisterAPI("DELETE /blob/{rest...}", b.apiBlobDelete)
	srv.RegisterAPI("GET /cron/jobs", b.apiCronList)
	srv.RegisterAPI("PUT /cron/jobs", b.apiCronPut)
	srv.RegisterAPI("DELETE /cron/jobs/{name}", b.apiCronDelete)
	b.registerAdmin(srv)
	b.registerTiles(srv)
	b.registerTemplates(srv)
	b.registerUsers(srv)
	b.registerScreens(srv)
	b.registerPolicies(srv)
	b.registerPartitionLimits(srv)
	b.registerTileLimits(srv)    // GET/POST/DELETE /limits, POST /limits/dismiss (D203; tilelimits_api.go)
	b.registerSessionLimits(srv) // GET/PUT /limits/sessions… (D320; sessionlimits_api.go)
	b.registerTileNames(srv)     // GET /tile-names, POST /tile-names/assign|release (tilenames.go)
	b.registerKernelUse(srv)     // GET /kernel-use, POST /kernel-use/dismiss (kerneluse.go)
	b.registerTileDelete(srv)    // deleting a tile, its records, a restore (tiledelete.go, D351)
	b.registerImports(srv)       // GET /imports/resolve, POST /imports, GET /imports (imports.go)
	// POST /imports/attach (imports_attach.go, D292)
	b.registerImportAttach(srv)
	b.delegateHides = srv.DelegateHides
	// the notice that names the workspace agent's page (agentpagealert.go; server.AgentPageDismissRoute)
	b.agentPage = srv
	srv.RegisterAPI("POST /delegate/page/dismiss", b.apiAgentPageDismiss)
	// …and the one that names the inbox's page, for a shell without its chip (D347; server.InboxPageDismissRoute)
	b.inboxPage = srv
	srv.RegisterAPI("POST /notifications/page/dismiss", b.apiInboxPageDismiss)
	srv.RegisterAPI("POST /unreadable-files/dismiss", b.apiUnreadableDismiss)
	b.registerAgentLevels(srv) // what a person's agent may do in each tile, as approved (agentlevel.go)
	srv.AgentWorld, srv.HolderNotify, srv.PeopleChanged = b, b.NotifyHolder, b.usersEvent
	b.obs = &obs.Plane{Root: b.Reg.Root, Hub: b.Hub, IsAdmin: b.IsAdmin, PrefsKey: b.Reg.PrefsKey,
		HasComponent: func(p string) bool { _, ok := b.Reg.Component(p); return ok },
		Primary:      b.primaryOf, Addressed: b.addressed, PartitionID: b.partitionID, PartitionLog: b.PartitionLog,
		AgentHides: srv.DelegateHides} // a person's agent sees no status of a tile whose org keeps it out
	b.obs.Register(srv)
	srv.ChangeSets = b // admin change sets' previews (changeset.go)
	srv.InstallPolicy(brokerPolicy{b})
}

// brokerPolicy is the broker's answers to the server's Policy: who is admin,
// who owns a tile (D24), which bus events a subscriber sees, the interface
// meta a document gets, the sandbox tokens its grants unlock (cap:open-links,
// ND11 — decided here, composed by the server into the CSP header and the
// iframe attribute) and whether a code[:<comp>] grant opens the /c/ static
// plane (a code-granted backend reads sibling source either way; the
// 2026-08-02 read-gate clamp had made instance tokens self-only even WITH
// the grant).
type brokerPolicy struct{ b *Broker }

func (p brokerPolicy) IsAdmin(pr auth.Principal) bool { return p.b.IsAdmin(pr) }
func (p brokerPolicy) OwnerOf(path string) string {
	if p.b.Users == nil {
		return ""
	}
	return p.b.Users.Owner(path)
}
func (p brokerPolicy) BusAllows(pr auth.Principal, e events.Event) bool { return p.b.busFilter(pr, e) }
func (p brokerPolicy) Interfaces(comp string) map[string]any            { return p.b.HTTPInterfaces(comp) }
func (p brokerPolicy) SandboxExtras(comp string) []string               { return p.b.SandboxTokensFor(comp) }
func (p brokerPolicy) CodeReadGrant(from, target string) bool {
	return p.b.codeGrantAllows(from, target)
}

// --- resource identity -------------------------------------------------

// resTarget is a parsed "res:<scope>/<name>" grant target; its String and
// every physical key are in deploydata.go.
type resTarget struct {
	Scope string // scope path; "" = workspace
	Name  string
}

// parseRes resolves "res:apps/calendar/db" against declared scopes: the
// longest declared scope prefix wins, the remainder is the resource name.
// "res:workspace/<name>" addresses workspace-level resources.
func (b *Broker) parseRes(target string) (resTarget, *registry.Resource, bool) {
	rest, ok := strings.CutPrefix(target, "res:")
	if !ok {
		return resTarget{}, nil, false
	}
	if name, ok := strings.CutPrefix(rest, "workspace/"); ok {
		// Workspace-level resources are declared in the workspace xbin.json.
		if r, ok := b.Reg.Workspace().Resources[name]; ok {
			return resTarget{Scope: "", Name: name}, &r, true
		}
		return resTarget{Scope: "", Name: name}, nil, false
	}
	scope, sm := b.Reg.ScopeAbove(path.Dir(rest))
	if scope == "" {
		return resTarget{}, nil, false
	}
	name := strings.TrimPrefix(rest, scope+"/")
	if r, ok := sm.Resources[name]; ok {
		return resTarget{Scope: scope, Name: name}, &r, true
	}
	return resTarget{Scope: scope, Name: name}, nil, false
}

// --- policy (plans/auth.md §3) ------------------------------------------

// roleSatisfies: conventional ordering plus manifest-declared implications.
func roleSatisfies(have, want string, exp *registry.Expose) bool {
	norm := func(r string) string {
		switch r { // bus aliases
		case "subscriber":
			return "reader"
		case "publisher":
			return "writer"
		}
		return r
	}
	have, want = norm(have), norm(want)
	if have == want {
		return true
	}
	rank := map[string]int{"reader": 1, "writer": 2, "admin": 3}
	if rank[have] > 0 && rank[want] > 0 {
		return rank[have] >= rank[want]
	}
	if exp != nil {
		seen := map[string]bool{}
		var walk func(r string) bool
		walk = func(r string) bool {
			if r == want {
				return true
			}
			if seen[r] {
				return false
			}
			seen[r] = true
			for _, imp := range exp.Implies[r] {
				if walk(norm(imp)) {
					return true
				}
			}
			return false
		}
		return walk(have)
	}
	return false
}

// grantedRole returns the role `from` holds on `target` (component path or
// res:…), combining the explicit grant table with same-scope auto-grants
// from `uses` declarations (decision ND5). The policy ceiling (D20) is
// applied first, so it caps every grant source at once — explicit rows,
// interface bindings, and same-scope auto-grants — even when the rows were
// hand-edited into xbin.json.
func (b *Broker) grantedRole(from, target string) (string, bool) {
	if !b.ceilingAllows(from, target) {
		return "", false
	}
	best := ""
	for _, role := range b.Reg.GrantRoles(from, target) { // the pair's rows, by an index (registry/wsview.go)
		if best == "" || roleSatisfies(role, best, nil) {
			best = role
		}
	}
	if best != "" {
		return best, true
	}
	// An http-interface binding to target is also the call grant (plans/interfaces.md).
	if role, ok := b.httpBindingRole(from, target); ok {
		return role, true
	}
	// Same-scope auto-grant: the use declaration itself is the grant.
	caller, ok := b.Reg.Component(from)
	if !ok {
		return "", false
	}
	for _, u := range caller.Manifest.Uses {
		if u.Target != target {
			continue
		}
		if b.sameScope(caller, target) {
			if len(caller.CodeUses) > 0 { // pinned: a save may have dropped or lowered what the running code uses
				return usedRole(target, []registry.Use{u}, caller.CodeUses)
			}
			return u.Role, true
		}
	}
	if role, ok := usedRole(target, caller.CodeUses); ok && b.sameScope(caller, target) {
		return role, true
	}
	return "", false
}

func (b *Broker) sameScope(caller *registry.Component, target string) bool {
	if rt, _, ok := b.parseRes(target); ok || strings.HasPrefix(target, "res:") {
		return ok && rt.Scope != "" && rt.Scope == caller.Scope
	}
	tc, ok := b.Reg.Component(target)
	return ok && tc.Scope != "" && tc.Scope == caller.Scope
}

// IsAdmin reports whether a principal may use workspace-administration
// endpoints: the owner, or an element granted the reserved target "xbin"
// at role admin (plans/admin-tile.md). Installed into the server as its
// IsAdmin hook so owner-only management endpoints become admin-capable.
func (b *Broker) IsAdmin(p auth.Principal) bool {
	if p.IsAdmin() { // root token or an admin-role user (plans/multi-user.md)
		return true
	}
	if p.Component == "" {
		return false
	}
	role, ok := b.governanceRole(p, "xbin") // never a non-primary principal (D127k)
	return ok && roleSatisfies(role, "admin", nil)
}

// Policy is installed into the proxy: decides element→element API calls.
func (b *Broker) Policy(p auth.Principal, target *registry.Component) (string, bool) {
	if p.IsAdmin() {
		return "admin", true
	}
	if sealedViewer(p) && p.Component != target.Path {
		return "", false // a viewer of a sealed component's page calls its own backend, and nothing as the component (sealedguard.go)
	}
	if p.Component == target.Path {
		return "admin", b.actsInPrimary(p) // element is admin of itself, in its own deployment (D127g)
	}
	if p.Component == CronPrincipal || p.Component == BusPrincipal {
		// role bound at registration, always self-targeted (cron.go, bussubs.go);
		// Policy reaches the primary, so another deployment's delivery is Route's
		return p.Role, b.isPrimary(target.Path, p.Deployment)
	}
	return b.policyRole(p, target.Path) // a non-primary caller through the edge policy (D127a)
}

// allowRes authorizes principal p on a resource target at want role.
func (b *Broker) allowRes(p auth.Principal, target string, want string) error {
	rt, res, ok := b.parseRes(target)
	if !ok || res == nil {
		return fmt.Errorf("unknown resource %s", target)
	}
	if err := sealedOwn(p, rt.Scope, sealedOwnRes); err != nil {
		return err // a sealed component's resources are its backend's alone: no admin shortcut (sealedguard.go)
	}
	if sealedViewer(p) {
		return &sealedError{Status: http.StatusForbidden, Msg: util.SealedRefusal(p.Component, "its page uses nothing as the component: what it is granted is its backend's to use")}
	}
	if p.IsAdmin() {
		return nil
	}
	if p.Component == "" {
		return fmt.Errorf("unauthenticated")
	}
	role, ok := b.grantedRole(p.Component, rt.String())
	if !ok || !roleSatisfies(role, want, nil) {
		return fmt.Errorf("%s needs role %q on %s — declare it in \"uses\" and approve with bx grant", p.Component, want, rt)
	}
	return b.resEdge(p, rt.String(), want) // a non-primary principal: the read clamp (D127a)
}

// PendingGrant is one unsatisfied `uses` declaration. Blocked, when set,
// names the policy row that makes it unapprovable (D20) — approval would
// 400, so UIs grey these out instead of offering a dead approve button.
type PendingGrant struct {
	registry.Grant
	Blocked string `json:"blocked,omitempty"`
	// Approvable marks pending items the CALLER may approve — set on the
	// org-admin filtered view (D26); ws-admins may approve anything unblocked.
	Approvable bool `json:"approvable,omitempty"`
	// Direction is the viewer's relation on the org-scoped view (D33):
	// consumer | provider | both | mine (the requester's own tile).
	Direction string `json:"direction,omitempty"`
	// Approvers hints who COULD approve when the viewer can't — org:<id>
	// entries and/or "workspace-admin" — so a pending request never renders
	// as a dead end.
	Approvers []string `json:"approvers,omitempty"`
	Warning   string   `json:"warning,omitempty"` // a partitioned tile on another's people's data (partitionconsent.go)
}

// RefreshPending recomputes the pending set and publishes a `grants` event
// when NEW requests appeared — wired to registry rescans (main's watch loop)
// so approvers' UIs and the shell's pending badge learn about fresh requests,
// not only about approvals. Removals don't publish (the approval/revoke
// paths already do).
func (b *Broker) RefreshPending() {
	keys := map[string]bool{}
	for _, pg := range b.Pending() {
		keys[pg.From+"\x00"+pg.Target+"\x00"+pg.Role] = true
	}
	b.mu.Lock()
	added := false
	for k := range keys {
		if !b.pendingSeen[k] {
			added = true
			break
		}
	}
	b.pendingSeen = keys
	b.mu.Unlock()
	if added && b.Hub != nil {
		b.Hub.Publish(events.Event{Type: "grants"})
	}
}

// Pending computes unsatisfied cross-scope `uses` declarations.
func (b *Broker) Pending() []PendingGrant {
	out := []PendingGrant{} // non-nil: JSON-encodes as [] not null (frontends do .length)
	for _, c := range b.Reg.Components() {
		// An offloaded component isn't running — its `uses` aren't live requests,
		// so don't surface them as pending (plans/lifecycle.md).
		if registry.IsOffloaded(b.Reg.LifecycleState(c.Path)) {
			continue
		}
		if c.Sealed {
			continue // what it holds is the table's: nothing of it waits for an approval (D227)
		}
		for _, u := range c.Manifest.Uses {
			if u.Target == "" || u.Role == "" {
				continue
			}
			if _, ok := b.grantedRole(c.Path, u.Target); ok {
				continue
			}
			out = append(out, PendingGrant{
				Grant:   registry.Grant{From: c.Path, Target: u.Target, Role: u.Role},
				Blocked: b.ceilingBlockMsg(c.Path, u.Target),
				Warning: b.partitionGrantWarning(c.Path, u.Target),
			})
		}
	}
	return out
}

// --- grants API ---------------------------------------------------------

func (b *Broker) apiGrantsList(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalOf(r)
	if !b.IsAdmin(p) {
		// Every session human gets the filtered view (D26/D33): rows their
		// orgs own (consumer), rows targeting their orgs' property
		// (provider), and their own writable tiles' rows (mine) — with the
		// pending items they may approve marked, and who-can-approve hints
		// on the rest. Elements stay admin-only.
		if grants, pending, ok := b.orgFilterGrants(p); ok {
			scope := "mine"
			if len(p.Access.AdminOrgs()) > 0 {
				scope = "org"
			}
			server.WriteJSON(w, http.StatusOK, map[string]any{"grants": grants, "pending": pending, "scope": scope})
			return
		}
		server.WriteError(w, http.StatusForbidden, "admin only")
		return
	}
	grants := listedGrants(r, b.Reg.Workspace().Grants)
	server.WriteJSON(w, http.StatusOK, map[string]any{
		"grants":  grants,
		"pending": b.Pending(),
	})
}

// sameGrant compares the identifying triple — audit fields (approvedBy/At)
// never affect row identity.
func sameGrant(a, b registry.Grant) bool {
	return a.From == b.From && a.Target == b.Target && a.Role == b.Role
}

func (b *Broker) apiGrantsAdd(w http.ResponseWriter, r *http.Request) {
	if g, ok := b.grantMutation(w, r, func(ws *registry.WorkspaceManifest, g registry.Grant) {
		for _, e := range ws.Grants {
			if sameGrant(e, g) {
				return
			}
		}
		ws.Grants = append(ws.Grants, g)
	}); ok {
		// Carry the affected caller so its already-loaded frame reloads and
		// retries against the new grant — no manual page refresh needed.
		b.Hub.Publish(events.Event{Type: "grants", Component: g.From})
		b.grantRestart(g)
	}
}

func (b *Broker) apiGrantsRevoke(w http.ResponseWriter, r *http.Request) {
	if g, ok := b.grantMutation(w, r, func(ws *registry.WorkspaceManifest, g registry.Grant) {
		out := ws.Grants[:0]
		for _, e := range ws.Grants {
			if !sameGrant(e, g) {
				out = append(out, e)
			}
		}
		ws.Grants = out
	}); ok {
		b.Hub.Publish(events.Event{Type: "grants", Component: g.From})
		b.grantRestart(g)
	}
}

// grantRestart restarts the caller's backend when the changed grant is one whose
// effect is materialized at spawn (a resource env var, GPU devices, or the
// net-admin capability), so approving e.g. res:…, gpu:0, or cap:net-admin takes
// effect without a manual restart. (Egress is no longer a grant — it's a `net`
// interface binding, restarted via the bindings API; see apiBindingSet.)
// Every cap: change is also reported to OnCapChange (caps.go).
func (b *Broker) grantRestart(g registry.Grant) {
	b.capChanged(g.From, g.Target)
	b.sandboxGrantChanged(g) // a res: grant: the tile's running sandbox mounts are re-checked
	// cap:containers changes how the scope's filesystem resources are mounted,
	// which no two versions can have side by side: whoever has them stops
	// first, this tile among them, and starts again with it (volumemode.go).
	if g.Target == ContainersCap && slices.Contains(b.modesChanged(), g.From) {
		return
	}
	if b.OnGrantChange == nil {
		return
	}
	// cap:open-links (ND11) is deliberately absent: it is frontend-only, its
	// effect is the tile's next document load, and the `grants` event the
	// caller publishes already makes bx-frame re-create the iframe — a backend
	// restart would be an outage for nothing. So is cap:sandboxes (D120): it
	// gates xbind's runtime routes per call, never the backend's spawn — an
	// approve restarts nothing and a revoke stops the tile's sandboxes
	// (OnCapChange), not its backend.
	if strings.HasPrefix(g.Target, "res:") || strings.HasPrefix(g.Target, "gpu:") ||
		g.Target == NetAdminCap || g.Target == ContainersCap {
		b.OnGrantChange(g.From)
	}
}

// refused is a handler's refusal: the status, the text and the docs page
// ("" none) — what server.WriteError takes.
type refused struct {
	status    int
	msg, docs string
}

func (e *refused) write(w http.ResponseWriter) { server.WriteError(w, e.status, e.msg, e.docs) }

// grantCheck is everything POST and DELETE /grants decide about grant g by
// p before they write (revoke: a DELETE): who may approve it, and whether
// it can stand. nil: it would be written. The handler and a change set's
// preview (changeset.go) share it, so a previewed grant is judged exactly
// as the applied one.
func (b *Broker) grantCheck(p auth.Principal, g registry.Grant, revoke bool) *refused {
	if g.From == "" || g.Target == "" || g.Role == "" {
		return &refused{http.StatusBadRequest, "need {from, target, role}", ""}
	}
	// a sealed component's grants are the release's: no row from one, on
	// one, on its resources or on its source (sealedguard.go)
	if no := sealedRefusal(cmp.Or(sealedNone(g.From, sealedNoGrant), sealedNone(g.Target, sealedNoGrant))); no != nil {
		return no
	}
	if !b.IsAdmin(p) {
		// D26: an org admin may approve for tiles their org OWNS when the
		// target is intra-org or allowance-covered (revokes always) — the
		// ceiling check below still applies to every approver.
		if !b.orgAdminMayGrant(p, g, revoke) {
			return &refused{http.StatusForbidden, "not approvable by you — grants are approved by a workspace admin, an org admin within their org's allowance (D26), or a personal tile's owner within their own allowance (D88)", "/docs/auth.md"}
		}
	}
	if why := holderRefusal(g.From, g.Target); why != "" && !revoke {
		return &refused{http.StatusConflict, why, "/docs/auth.md"}
	}
	// Egress is no longer a grant — it's a `net` interface binding. Reject new
	// net:* grants loudly (rather than storing a silent no-op); DELETE still
	// works so a stale net:* grant from an older workspace can be cleaned up.
	if !revoke && strings.HasPrefix(g.Target, "net:") {
		return &refused{http.StatusBadRequest, "network egress is not a grant — bind a `net` interface instead: `bx bind " + g.From + " net=internet` or POST /api/xbin/bindings (see plans/interfaces.md)", ""}
	}
	// Policy ceiling (D20): approving a grant the ceiling would nullify is a
	// config error — refuse it with the blocking row named. Revoking (DELETE)
	// is always allowed so over-ceiling rows can be cleaned up.
	if !revoke {
		if msg := b.ceilingBlockMsg(g.From, g.Target); msg != "" {
			return &refused{http.StatusBadRequest, msg, ""}
		}
		if err := b.grantRefusal(g); err != nil { // D127k, PD-28 (partitionmode.go)
			return &refused{http.StatusConflict, err.Error(), ""}
		}
	}
	return nil
}

func (b *Broker) grantMutation(w http.ResponseWriter, r *http.Request, apply func(*registry.WorkspaceManifest, registry.Grant)) (registry.Grant, bool) {
	p := auth.PrincipalOf(r)
	var g registry.Grant
	if err := server.DecodeJSON(r, &g); err != nil {
		server.WriteError(w, http.StatusBadRequest, "need {from, target, role}")
		return registry.Grant{}, false
	}
	if why := b.grantCheck(p, g, r.Method == http.MethodDelete); why != nil {
		why.write(w)
		return registry.Grant{}, false
	}
	// Audit provenance (D33): stamp who approved, and log the full triple so
	// the audit trail answers "who approved what", not just "who POSTed".
	by := "owner"
	switch {
	case p.User != nil:
		by = "user:" + p.User.ID
	case p.Component != "":
		by = p.Component
	}
	if r.Method == http.MethodPost {
		g.ApprovedBy, g.ApprovedAt = by, time.Now().Unix()
		slog.Info("grant approved", "from", g.From, "target", g.Target, "role", g.Role, "by", by)
	} else {
		slog.Info("grant revoked", "from", g.From, "target", g.Target, "role", g.Role, "by", by)
	}
	if err := b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) { apply(ws, g) }); err != nil {
		server.WriteError(w, http.StatusInternalServerError, err.Error())
		return registry.Grant{}, false
	}
	b.writeGrantOK(w, r, g) // + the approval warning (partitionconsent.go)
	return g, true
}
