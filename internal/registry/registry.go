// Package registry models the workspace: components (directories with a view
// and/or backend), scopes (app-level groupings), and the workspace manifest
// including the grant table. See docs/elements.md for the builder-facing
// description of everything parsed here.
package registry

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xbin-dev/xbin/internal/jsonc"

	"github.com/xbin-dev/xbin/internal/util"
)

// Use is one entry of a manifest "uses" list: a runtime call grant request.
// Target is a component path ("apps/calendar") or resource ("res:scope/name").
type Use struct {
	Target string `json:"target"`
	Role   string `json:"role"`
}

// Expose declares the callable surface of a component.
type Expose struct {
	// Roles maps role name → human description (mandatory; shown in the
	// grants UI and `bx api`).
	Roles map[string]string `json:"roles,omitempty"`
	// Implies maps role → roles it includes, for custom role names. The
	// conventional admin ⊃ writer ⊃ reader ordering is built in.
	Implies map[string][]string `json:"implies,omitempty"`
}

// TemplateMeta, when present in a manifest, marks the component as a
// **template** (plans/templates.md): a blueprint that is not plugged in
// (no backend, not a live tile) until instantiated into a named copy.
type TemplateMeta struct {
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	DefaultName string `json:"defaultName,omitempty"` // suggested instance basename
	// Partition is the partition mode new instances start in, written as
	// their top-level "partition" at instantiation (partition.go, PD-52).
	Partition PartitionList `json:"partition,omitempty"`
}

// Manifest is a component's xbin.json. All fields optional; a bare directory
// with index.html is a valid static component.
type Manifest struct {
	// Title and Icon: what people see the tile called, beside its path (D194, display.go).
	Title   string   `json:"title,omitempty"`
	Icon    string   `json:"icon,omitempty"`
	Runtime string   `json:"runtime,omitempty"` // static|go|node|python ("cgi" removed: ValidateRuntime)
	Entry   string   `json:"entry,omitempty"`   // runtime-specific; defaults in runner
	Deps    []string `json:"deps,omitempty"`    // source visibility (deps/ symlinks)
	Uses    []Use    `json:"uses,omitempty"`    // runtime call grant requests
	Expose  *Expose  `json:"expose,omitempty"`
	// Agent says how much of the tile's API a person's workspace agent may
	// use for them (AgentAccess): "off", "read" (GET and HEAD only) or
	// "full". Absent is "full" — at the person's level, and every side
	// effect still needs their approval. A word this xbind doesn't know
	// reads as "off".
	Agent  string `json:"agent,omitempty"`
	Inject *bool  `json:"inject,omitempty"` // false disables D4 HTML injection
	// Chrome ASKS for the component to be trusted workspace chrome
	// (plans/auth.md §6): frames NOT sandboxed, so its frontend keeps the
	// ambient session cookie and acts as whoever opens it (like the shell
	// itself). The tile's own terminals and agents can write this file
	// (D40), so the flag is only a request: xbind honours it for the shipped
	// tiles/organisations and for paths a workspace admin approved (D118,
	// server.trustedChrome); otherwise the tile stays sandboxed and
	// /components reports chromeRequested. root and shell are chrome
	// implicitly.
	Chrome   bool          `json:"chrome,omitempty"`
	Template *TemplateMeta `json:"template,omitempty"`
	// Setup is a freeform shell script run once at build time to populate the
	// component's environment layer — extra system/runtime deps beyond the base
	// rootfs (e.g. install Ruby). Built in a sandbox with net:internet, cached,
	// rebuilt only when this changes. See plans/component-env.md.
	Setup string `json:"setup,omitempty"`
	// SetupFallback: while Setup hasn't run, or fails, the backend goes on with the
	// environment layer that it had before, and Setup is tried again by itself.
	// For a tile that is better up with an old program than down.
	SetupFallback bool `json:"setupFallback,omitempty"`
	// AlwaysOn keeps the backend running: started at boot (and on enable,
	// vault unseal, or when the flag appears), never idle-reaped, and
	// restarted after an exit with a backoff (the crash-loop breaker still
	// stops it). For tiles that hold a connection open — a chat adapter —
	// where no inbound request would ever start them. Disable the tile to stop it.
	AlwaysOn bool `json:"alwaysOn,omitempty"`
	// VM runs the backend in a VM sandbox — a Firecracker microVM, root in its
	// own kernel (plans/vm-sandbox.md): true, or {"memory": "1G", "vcpus": 2}
	// (above the workspace's VM policy, an ask an approver approves: D203).
	// Needs isolation, KVM and an admin who enabled VM backends; otherwise the
	// backend fails to start with the reason (never a silent namespace
	// fallback). vm.go.
	VM *VMOpt `json:"vm,omitempty"`
	// Limits asks for more than the workspace's defaults: memory, the scope's
	// disk, the tile sandboxes' total — only an ask (D203, limits.go).
	Limits *LimitsAsk `json:"limits,omitempty"`
	// Native names the tile's native-app UI entry (docs/elements.md §Native
	// app UI): a tile-relative module path, or false to opt out of the
	// native.js convention. Never a manifest error (native.go).
	Native *NativeOpt `json:"native,omitempty"`
	// Mobile is how the tile shows on the xbin app's mobile screens (D348,
	// D349; mobile.go): its card entry and size, inner screens, pack files.
	// Never a manifest error; what can't be used is the native problem.
	Mobile *MobileSpec `json:"mobile,omitempty"`

	// Interfaces are typed capability slots this component REQUESTS; the owner
	// binds each to a provider (plans/interfaces.md). Provides are slots it offers
	// to others (e.g. a firewall tile provides a "net" interface). Keyed by slot.
	Interfaces map[string]Iface `json:"interfaces,omitempty"`
	Provides   map[string]Iface `json:"provides,omitempty"`
	// Exposes are endpoints offered to the OUTSIDE world (plans/ingress.md):
	// http endpoints routed by hostname through an ingress terminator, and
	// stream (tcp/udp) ports relayed from a host port. Keyed by slot; bound by
	// the owner like interfaces (unbound = unreachable, today's default-deny).
	Exposes map[string]ExposeDef `json:"exposes,omitempty"`

	// Partition asks for one backend per person ("user"), plus a background
	// "global" instance: the request only — the recorded mode follows it by
	// itself while the tile holds no data (partition.go, docs/elements.md).
	// PartitionMail is where xbind rings the mail doorbell; PartitionNote is
	// shown when a mode switch is requested (at most 280 characters).
	Partition     PartitionList `json:"partition,omitempty"`
	PartitionMail string        `json:"partitionMail,omitempty"`
	PartitionNote string        `json:"partitionNote,omitempty"`
}

// Resource is a broker-provisioned resource declared in scope.json.
type Resource struct {
	Type   string     `json:"type"`             // filesystem|sqlite|kv|blob|bus|cron
	Shared SharedMode `json:"shared,omitempty"` // a partitioned scope's one namespace (partition.go)
}

// ScopeManifest is a scope.json: marks a directory as a scope root.
type ScopeManifest struct {
	Resources map[string]Resource `json:"resources,omitempty"`
	ImportMap map[string]string   `json:"importMap,omitempty"`
	// Err says what xbind refused in this scope.json (D118): resource names
	// outside the rule (resnames.go — those dropped), a data key another
	// scope holds (scopekeys.go — every resource dropped). Surfaced on its
	// tiles' ManifestErr.
	Err string `json:"-"`
}

// addErr records one refusal for the scope at path.
func (sm *ScopeManifest) addErr(path, why string) {
	if sm.Err != "" {
		sm.Err += "; "
	}
	sm.Err += "scope.json (" + path + "): " + why
}

// Grant is one row of the workspace grant table: caller may call target at
// role. ApprovedBy/ApprovedAt record who approved it and when (D33 audit —
// "user:<id>", "owner", or the approving element's path); they are
// provenance only and never part of row identity.
type Grant struct {
	From       string `json:"from"`
	Target     string `json:"target"`
	Role       string `json:"role"`
	ApprovedBy string `json:"approvedBy,omitempty"`
	ApprovedAt int64  `json:"approvedAt,omitempty"`
}

// WorkspaceManifest is the workspace-root xbin.json. It is machine-managed
// (rewritten as formatted JSON when grants change); comments do not survive.
type WorkspaceManifest struct {
	Schema    int               `json:"schema"`
	ImportMap map[string]string `json:"importMap,omitempty"`
	Grants    []Grant           `json:"grants,omitempty"`
	// Resources declared at workspace level ("res:workspace/<name>" targets).
	Resources map[string]Resource `json:"resources,omitempty"`
	// Bindings wire each component's requested interface slots to providers
	// (plans/interfaces.md): bindings[component][slot] = provider ref(s).
	// A ref is "<provider>[#<instance>]". Single bindings marshal as a plain
	// string (the pre-multi format); multi-bind slots as an array. Owner-managed.
	Bindings map[string]map[string]Binding `json:"bindings,omitempty"`
	// BindingCaps holds the role a binding was approved for where that was
	// said before its provider declared one: bindingCaps[component][slot]
	// [provider] = the most that binding grants, whatever the provider's
	// manifest names later (a plan's line that waited, D243). Set with the
	// binding by xbind, dropped when the slot is bound again by hand.
	BindingCaps map[string]map[string]map[string]string `json:"bindingCaps,omitempty"`
	// IfaceInstances holds the runtime-registered instances of provides
	// declared {instances:true}: ifaceInstances[provider][instance] = the
	// provider's API path prefix for that instance ("" = the provider root).
	// Registered by the provider itself (PUT /api/xbin/iface-instances);
	// addressed in bindings as "<provider>#<instance>".
	IfaceInstances map[string]map[string]string `json:"ifaceInstances,omitempty"`
	// IngressHosts holds the concrete hostnames a component self-registered
	// inside a delegated zone binding (plans/ingress.md ING-2), keyed by
	// component. Registered via PUT /api/xbin/ingress-hosts, bounded to the
	// zones the owner bound — the runtime half of the hostname authority.
	IngressHosts map[string][]string `json:"ingressHosts,omitempty"`
	// Lifecycle holds each component's non-default state (plans/lifecycle.md):
	// "disabled" | "offloaded" | "offloaded-full". Absent = enabled. Owner-managed.
	Lifecycle map[string]string `json:"lifecycle,omitempty"`
	// LifecycleAt records when each component's state last changed (RFC3339), so
	// the UI can tell a "post-disable" backup (a consistent, stopped-state
	// snapshot) from a stale one when gating offload.
	LifecycleAt map[string]string `json:"lifecycleAt,omitempty"`
}

// BindRef is one bound provider/source: the ref plus optional route config
// (plans/ingress.md — bindings CARRY CONFIG for exposed endpoints; interface
// bindings never set the extra fields). A config-free ref marshals as the
// plain string it always was.
type BindRef struct {
	Ref string `json:"ref"` // "<provider>[#<instance>]", or an ingress source ("runtime" / a tile path)
	// Host/Zone (http exposes): the hostname authority this binding grants —
	// an exact public host, or a delegated wildcard zone ("*.sites.example.com")
	// the tile registers concrete hosts within (PUT /api/xbin/ingress-hosts).
	Host string `json:"host,omitempty"`
	Zone string `json:"zone,omitempty"`
	// Listen (stream exposes bound to runtime): the HOST listen address
	// (":2456", "0.0.0.0:443"); defaults to ":<expose port>".
	Listen string `json:"listen,omitempty"`
}

// bare reports whether the ref carries no config (marshals as a string).
func (r BindRef) bare() bool { return r.Host == "" && r.Zone == "" && r.Listen == "" }

func (r BindRef) MarshalJSON() ([]byte, error) {
	if r.bare() {
		return json.Marshal(r.Ref)
	}
	type raw BindRef // shed the method set
	return json.Marshal(raw(r))
}

func (r *BindRef) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*r = BindRef{Ref: s}
		return nil
	}
	type raw BindRef
	var v raw
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*r = BindRef(v)
	return nil
}

// Binding is the ordered provider set bound to one slot. The common
// single-provider case marshals as a plain string — every pre-multi workspace
// manifest parses unchanged and stays in its original format; refs carrying
// ingress route config marshal as objects.
type Binding []BindRef

// First returns the sole/first provider ref ("" when unbound) — the accessor
// for slots that are single-valued by construction (net, @archive, …).
func (b Binding) First() string {
	if len(b) == 0 {
		return ""
	}
	return b[0].Ref
}

// FirstRef returns the sole/first entry with its route config (zero value
// when unbound) — the accessor for exposed-endpoint slots.
func (b Binding) FirstRef() BindRef {
	if len(b) == 0 {
		return BindRef{}
	}
	return b[0]
}

// Refs returns just the ref strings (display, set comparisons).
func (b Binding) Refs() []string {
	out := make([]string, len(b))
	for i, r := range b {
		out[i] = r.Ref
	}
	return out
}

// BindTo builds a config-free Binding from ref strings.
func BindTo(refs ...string) Binding {
	out := make(Binding, len(refs))
	for i, r := range refs {
		out[i] = BindRef{Ref: r}
	}
	return out
}

func (b Binding) MarshalJSON() ([]byte, error) {
	if len(b) == 1 {
		return json.Marshal(b[0])
	}
	return json.Marshal([]BindRef(b))
}

func (b *Binding) UnmarshalJSON(data []byte) error {
	var one BindRef
	if err := json.Unmarshal(data, &one); err == nil {
		if one == (BindRef{}) {
			*b = nil
		} else {
			*b = Binding{one}
		}
		return nil
	}
	var list []BindRef
	if err := json.Unmarshal(data, &list); err != nil {
		return err
	}
	*b = Binding(list)
	return nil
}

// Lifecycle states (plans/lifecycle.md). Enabled is the implicit default (a
// component with no entry in WorkspaceManifest.Lifecycle).
const (
	StateEnabled       = "enabled"
	StateDisabled      = "disabled"
	StateHidden        = "hidden"         // disabled + filtered out of sidebars/listings (D42)
	StateOffloaded     = "offloaded"      // resource data archived + removed
	StateOffloadedFull = "offloaded-full" // + source/term-env archived + removed
)

// LifecycleState returns a component's lifecycle state, defaulting to enabled.
func (r *Registry) LifecycleState(comp string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if s := r.workspace.Lifecycle[comp]; s != "" {
		if util.SealedPath(comp) && IsOffloaded(s) {
			return StateDisabled // a sealed component is never offloaded (sealedView)
		}
		return s
	}
	return StateEnabled
}

// IsOffloaded reports whether a state means the component's data is not local.
func IsOffloaded(state string) bool {
	return state == StateOffloaded || state == StateOffloadedFull
}

// Component is a scanned workspace component.
type Component struct {
	Path        string // workspace-relative, slash-separated; also its identity
	Dir         string // absolute
	Manifest    Manifest
	HasIndex    bool   // has index.html (renderable in bx-frame)
	ManifestErr string // parse error text, surfaced by bx doctor / status API
	Scope       string // nearest ancestor scope path; "" = workspace scope
	// Native is the tile-relative native-app UI entry ("native.js", or the
	// manifest's "native"), "" when the tile has none; NativeErr says why a
	// declared entry was not usable (native.go). Resolved at scan time.
	Native    string
	NativeErr string
	// Mobile is the usable part of the manifest's "mobile" key (mobile.go),
	// resolved with Native; nil when it has none.
	Mobile *MobileInfo

	// Tile deployments (in memory only). The registry's own component
	// describes the tile's primary and leaves Deployment and CodeRoot empty;
	// a deployment view sets them for the spawn-time hooks, which learn the
	// spawning deployment from it. WorkTree and Kept are set only while the
	// registry's PinnedPrimary hook answers for the tile: every zero-state
	// component has them nil and false.
	Deployment string        // the non-primary deployment a view describes; "" = the primary
	CodeRoot   string        // the host directory holding the view's code when it isn't Dir (a materialized checkpoint); "" = Dir
	WorkTree   *WorkTreeScan // the work tree's own scan while the primary is pinned
	Kept       bool          // registered for its pinned primary though the work tree has neither xbin.json nor index.html, or a broken xbin.json
	// Imported: the tile's code is a git repository's (D288), and its
	// tile-level manifest fields are the import's (importview.go). Unfilled:
	// its work tree was never filled, so the directory holds no code of the
	// tile's and nothing reads it as such — no manifest, no repository, no
	// deps/ links. Both false for every other tile.
	Imported, Unfilled bool
	// CodeUses are the resources a pinned primary's own code says it uses.
	// Manifest.Uses is the work tree's, which may have dropped one since: the
	// code that runs keeps what it uses of its own scope (the broker's
	// grantedRole). nil for every other tile.
	CodeUses []Use

	// Sealed marks a sealed component (sealed.go): its code is the running
	// xbind's own, Dir a read-only tree xbind materialized from its embedded
	// source — never a directory of the workspace, never a work tree.
	Sealed bool
	// SealedID names a sealed component's code (the short digest of its
	// tree): its documents carry it, and a request from a page of other
	// code is turned away (server/sealed.go).
	SealedID string
	// SealedEnv is a sealed component's fixed environment (KEY=VALUE) and
	// SealedReads the GET paths its page may read beside a viewer's own
	// (the table's Env and FrameReads; never a manifest's).
	SealedEnv, SealedReads []string

	// PartitionErr says why the primary's partition request is invalid
	// (also in ManifestErr); partition is the settled mode (partition.go).
	// Partition/PartitionID: the user partition ("user:<id>", its pkey) a
	// runner's copy of a view spawns for (UserPartition); the registry never sets them.
	PartitionErr, Partition, PartitionID string
	partition                            partitionInfo

	// Born and Modified are what the last scan's lookups found anyway
	// (scan.go, D323): the directory's birth time (zero where the
	// filesystem keeps none) and the latest modification time of its
	// xbin.json and index.html. The admin console's "created" and part of
	// its "last change"; nothing decides by them.
	Born, Modified time.Time
}

// WorkTreeScan is the work tree's own scan of a tile whose primary is pinned
// to a checkpoint, kept beside the component composed from that checkpoint.
type WorkTreeScan struct {
	Manifest  Manifest
	HasIndex  bool
	Native    string
	NativeErr string
	Mobile    *MobileInfo
}

// WorkTreeManifest is the manifest the tile's work tree declares: c.Manifest,
// unless the primary is pinned and the work tree's scan sits in WorkTree. What
// the tile's authors are writing (the roles the grants UI offers) reads it;
// enforcement follows c.Manifest, the primary's code (D119e).
func (c *Component) WorkTreeManifest() Manifest {
	if c.WorkTree != nil {
		return c.WorkTree.Manifest
	}
	return c.Manifest
}

// PinnedCode is what a pinned primary's checkpoint declares, read from its
// materialized tree without following a symlink and parsed as Rescan parses a
// work tree (ReadCheckpoint, deployview.go). A manifest that doesn't parse is
// the zero manifest (no backend, no exposes, no chrome) with ManifestErr set;
// file contents never appear in it.
type PinnedCode struct {
	Manifest    Manifest
	ManifestErr string
	HasIndex    bool
	Native      string
	NativeErr   string
	Mobile      *MobileInfo
	// Scope is the checkpoint's scope.json, its resource names checked; nil
	// when the checkpoint has none. Rescan composes it into the tile's scope
	// while the tile roots one (D127n).
	Scope *ScopeManifest
	// Imported: the tile is an imported one (D288) and this is the version
	// its primary runs; Seeded: its work tree was filled from the import.
	// The hook sets them from the tile's record, on a copy: a checkpoint
	// read says neither (importview.go).
	Imported, Seeded bool
}

// IsTemplate reports whether the component is a template blueprint (not
// plugged in until instantiated).
func (c *Component) IsTemplate() bool { return c.Manifest.Template != nil }

// HasBackend reports whether the component declares a runnable backend. A
// template never runs (it's instantiated first).
func (c *Component) HasBackend() bool {
	if c.IsTemplate() {
		return false
	}
	switch c.Manifest.Runtime {
	case "go", "node", "python":
		return true
	}
	return false
}

type Registry struct {
	Root string

	// PinnedPrimary, set by the deployments plane at boot, answers for a tile
	// whose primary is pinned to a checkpoint: what that code declares, which
	// Rescan composes into the tile's component, so the inbound surface and
	// the deployment-level fields follow the primary's code (D119e). An O(1)
	// lookup that answers false for every other path; nil means today's scan.
	PinnedPrimary func(rel string) (*PinnedCode, bool)
	// NextScopes, set by the deployments plane at boot, names the tiles
	// about to start their first version that has a scope.json: their
	// directories are scopes from now on, with nothing in them, so that what
	// the version declares can be made before it starts (deployview.go). nil:
	// none.
	NextScopes func() []string
	// PartitionModes, set by the broker at boot, settles a tile's partition
	// mode on every rescan (partition.go); nil: nothing is recorded.
	PartitionModes func(PartitionAsk) PartitionMode

	// Sealed, set at boot before the first scan, lists the sealed
	// components of the running xbind (sealed.go): every Rescan registers
	// them at their reserved paths, which no walk of the workspace reaches.
	// nil: none.
	Sealed func() []SealedCode
	// SealedProvider, set at boot, reports whether a builtin provider a
	// sealed component's slot defaults to is available now ("xbin:llm":
	// the LLM connector is configured). Workspace() asks it under the
	// registry's lock: it must not read the registry. nil: no default
	// applies.
	SealedProvider func(ref string) bool

	mu         sync.RWMutex
	components map[string]*Component
	byPath     []*Component              // components, sorted by path: made with the map, never written
	scopes     map[string]*ScopeManifest // scope path → manifest
	workspace  WorkspaceManifest
	wsEdits    uint64              // writes of workspace by MutateWorkspace: a scan that read the file before one keeps it
	sealed     []SealedCode        // the sealed components of the last scan (sealed.go)
	keys       scopeKeys           // who holds each scope data key (scopekeys.go)
	names      tileNames           // who owns each storage name and scope data key (tilenames.go)
	reads      map[string]tileRead // what the last scan read of each tile's directory (scan.go; a scan's own, under partScan)
	scanned    [2]int              // the last scan's directories walked, and opened (tests: scan_bench_test.go)
	copied     atomic.Uint64       // times the map of all scopes was copied (tests: WorkForTests)
	// nameRefused: the directories the last scan did not register for their
	// names (tilenames.go), by path.
	nameRefused map[string]NameRefusal
	unexplained []string // name-keyed state no owner explains, terminal layers aside (tilenamesorphans.go)
	// the terminal layers no owner explains (the first maxUnexplained) and
	// how many
	unexplainedLayers     []string
	unexplainedLayerCount int
	lookedGen             atomic.Uint64 // 1 + the table's generation unexplained was computed at (0: never)
	wsBadRes              string        // invalid workspace resource names last warned about (resnames.go)
	views                 viewCache     // deployment views and the checkpoints they read (deployview.go)
	wsv                   wsViews       // workspace as its readers see it, made once for each change (wsview.go)
	partScan              partitionScan // serializes Rescan; what it logged (partition.go)
	saved                 savedTimes    // the last save the watcher saw in each tile (tiletimes.go)
}

func Open(root string) (*Registry, error) { return OpenSealed(root, nil) }

// OpenSealed is Open with the sealed components of the running xbind, there
// from the first scan on.
func OpenSealed(root string, sealed func() []SealedCode) (*Registry, error) {
	r := &Registry{Root: root, Sealed: sealed}
	if err := r.Rescan(); err != nil {
		return nil, err
	}
	return r, nil
}

// listFails, in tests, fails the walk's listing of a directory.
var listFails func(rel string) error

// manifestRead, in tests, runs once a scan has read the workspace's xbin.json.
var manifestRead func()

// Rescan walks the workspace and rebuilds the component/scope tables. It is
// cheap (directory metadata only) and called on debounced file changes.
func (r *Registry) Rescan() error {
	defer r.partScan.serialize()() // one scan at a time: each settles partition modes (partition.go)
	comps := map[string]*Component{}
	scopes := map[string]*ScopeManifest{}
	pinned := map[string]*PinnedCode{} // tiles whose primary is pinned (deployview.go)

	// The walk only lists: which directories there are, and which of them
	// hold one of the three names a tile is known by. What those hold is
	// read afterwards, through one descriptor per directory (scanDir).
	sc := r.newScan(comps, scopes, pinned)
	err := filepath.WalkDir(r.Root, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(r.Root, p)
		rel = filepath.ToSlash(rel)
		if err != nil {
			if d != nil && d.IsDir() {
				sc.unlisted(rel, err) // its entries could not be listed: scanDir says what that means
			}
			return nil // unreadable entries are skipped, not fatal
		}
		if rel == "." {
			return nil
		}
		sc.saw(path.Dir(rel), d.Name())
		if !d.IsDir() {
			return nil
		}
		base := d.Name()
		if util.IgnoredDirs[base] || strings.HasPrefix(base, ".") {
			return filepath.SkipDir
		}
		if util.ReservedTop[strings.Split(rel, "/")[0]] {
			return filepath.SkipDir
		}
		sc.dirs = append(sc.dirs, rel)
		if listFails != nil {
			if lerr := listFails(rel); lerr != nil {
				sc.unlisted(rel, lerr) // as the walk's ReadDir would have
				return filepath.SkipDir
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	sc.read()
	r.reads, r.scanned = sc.reads, [2]int{len(sc.dirs), sc.opened}

	r.mu.RLock()
	edits := r.wsEdits
	r.mu.RUnlock()
	ws := WorkspaceManifest{Schema: 1}
	if b, err := readWorkspaceManifest(r.Root); err == nil { // never during xbind's own write of it (wsfile.go)
		if err := jsonc.Unmarshal(b, &ws); err != nil {
			return fmt.Errorf("workspace xbin.json: %w", err)
		}
	}
	if manifestRead != nil {
		manifestRead()
	}
	// One owner per storage name (tilenames.go): a directory whose name is
	// another path's, or contested, or spelled with a '~' xbind never knew,
	// or inside such a directory, is an inert entry, no component — before
	// anything below derives a name for it. The first boot also claims what
	// xbind holds records for (recordedPaths).
	paths := make([]string, 0, len(comps))
	for p := range comps {
		paths = append(paths, p)
	}
	recorded := func() []string { return recordedPaths(r.Root, ws) }
	nameRefused, known, err := r.names.admit(r.Root, paths, recorded, scanPending{dirs: sc.pending, rootFailed: sc.rootFailed})
	if err != nil {
		return err
	}
	for p := range nameRefused {
		delete(comps, p)
		delete(pinned, p)
	}
	for p, sm := range scopes { // a scope at or inside an inert entry provisions nothing
		if nr, ok := nameRefused[p]; ok {
			refuseScope(sm, p, "the directory is not registered for its storage name ("+nr.Message(nil)+")")
		} else if a := refusedAncestor(nameRefused, p); a != "" {
			refuseScope(sm, p, "it lies inside "+a+", which is not registered for its storage name")
		}
	}
	composePinnedScopes(scopes, comps, pinned)
	sealed := r.addSealed(comps, scopes) // after the walk: nothing in the workspace takes their paths (sealed.go)

	// Assign nearest-ancestor scope to each component.
	for _, c := range comps {
		c.Scope = nearestScope(scopes, c.Path)
	}

	r.settlePartitions(comps, scopes, sealedView(ws, sealed, nil)) // before the lock: the mode store may read the registry

	r.addNextScopes(scopes, comps)
	held := r.keys.resolve(r.Root, scopes, sealedScopes(comps), &r.names, known) // one holder per data key (D118)
	walked := make(map[string]bool, len(paths))
	for _, p := range paths {
		walked[p] = true
	}
	// a claim long gone with nothing left to protect goes; at the first boot
	// too, so that the second changes nothing (tilenamesprune.go)
	r.names.prune(r.Root, walked, scopes, nameRefused, recorded)
	_ = r.names.save(r.Root) // the scan's claims on disk before it is published; a failure is retried at the next change
	if len(sc.pending) > 0 {
		first := slices.Sorted(maps.Keys(sc.pending))
		if len(first) > 5 {
			first = first[:5]
		}
		slog.Warn("tile names: directories could not be read for a reason that says nothing: what is beneath them is kept as last read, or not yet read, until a scan reads them (bx tile-names)",
			"dirs", len(sc.pending), "first", strings.Join(first, " | "))
	}
	byPath := sortedByPath(comps)
	r.mu.Lock()
	r.warnWorkspaceResources(ws)
	r.keys.held = held
	for _, c := range comps {
		if sm := scopes[c.Scope]; sm != nil && sm.Err != "" {
			if c.ManifestErr != "" {
				c.ManifestErr += "; "
			}
			c.ManifestErr += sm.Err
		}
	}
	if r.wsEdits != edits {
		ws = r.workspace // written since it was read above: that one is the newer, and the next write would put the older back in the file
	}
	r.components, r.byPath, r.scopes, r.workspace, r.sealed, r.nameRefused = comps, byPath, scopes, ws, sealed, nameRefused
	r.wsv.cur.Store(nil)
	r.mu.Unlock()
	if r.names.generation()+1 != r.lookedGen.Load() {
		// at the first scan, and whenever the table changed since the last
		// look (a claim, a pending directory read, a prune); a route that
		// moves state aside or restores it looks again itself (RefreshUnexplained)
		r.lookForUnexplained()
	}
	return nil
}

// RefreshUnexplained looks again for state no owner explains (after an
// admin assigned or released names).
func (r *Registry) RefreshUnexplained() { r.lookForUnexplained() }

// readManifest parses b, an xbin.json, into c.Manifest and records what
// xbind refuses in it as c.ManifestErr; false when it doesn't parse.
func (c *Component) readManifest(b []byte) (parsed bool) {
	if perr := jsonc.Unmarshal(b, &c.Manifest); perr != nil {
		c.ManifestErr, c.partition.unread = perr.Error(), "its xbin.json doesn't parse"
		return false
	}
	if err := ValidateRuntime(c.Manifest); err != nil {
		// A removed runtime: files still serve, the backend never runs.
		c.ManifestErr = err.Error()
	} else if err := ValidateExposes(c.Manifest); err != nil {
		// Surfaced like a parse error (bx ls/doctor, status API); the
		// component keeps serving — publishing just refuses at bind.
		c.ManifestErr = err.Error()
	} else if err := ValidateInterfaces(c.Manifest); err != nil {
		c.ManifestErr = err.Error() // the same; binding refuses the slot
	} else if err := ValidateLimits(c.Manifest); err != nil {
		c.ManifestErr = err.Error() // informational: the values that parsed still ask
	}
	return true
}

func nearestScope(scopes map[string]*ScopeManifest, compPath string) string {
	p := compPath
	for p != "." && p != "" {
		if _, ok := scopes[p]; ok {
			return p
		}
		p = path.Dir(p)
	}
	return ""
}

func (r *Registry) Component(p string) (*Component, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.components[p]
	return c, ok
}

// NoteProblem adds problem to the ManifestErr of the component at p, once:
// what xbind refused to do for the tile after the scan, surfaced where the
// tile's owner sees its manifest's problems (bx doctor, the status API).
// The next Rescan starts from the files again: a problem the files show
// every time belongs in the scan itself (depsProblem), not here.
//
// A published map and its components are never written: a scan's readers
// hold them without the lock (partitionScan.notify reads the previous
// scan's map while the next one settles). So the component is replaced by a
// copy, in a copy of the map — a reader holding either never sees it change.
func (r *Registry) NoteProblem(p, problem string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.components[p]
	if !ok || strings.Contains(c.ManifestErr, problem) {
		return
	}
	cp := *c
	if cp.ManifestErr != "" {
		cp.ManifestErr += "; "
	}
	cp.ManifestErr += problem
	m := maps.Clone(r.components)
	m[p] = &cp
	r.components, r.byPath = m, sortedByPath(m)
}

// Resolve finds the longest component prefix of urlPath ("a/b/c/x.js" →
// component "a/b/c" if registered, else "a/b", …) and returns the remainder.
// An inert entry (a directory not registered for its storage name,
// tilenames.go) on the way answers nothing: what lies in it is never the
// tile above's.
func (r *Registry) Resolve(urlPath string) (*Component, string, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p := strings.Trim(urlPath, "/")
	rest := ""
	for p != "" {
		if c, ok := r.components[p]; ok {
			return c, rest, true
		}
		if _, inert := r.nameRefused[p]; inert {
			return nil, "", false
		}
		i := strings.LastIndex(p, "/")
		if i < 0 {
			break
		}
		rest = path.Join(p[i+1:], rest)
		p = p[:i]
	}
	return nil, "", false
}

// Components returns every component, sorted by path, in a slice of the
// caller's own.
func (r *Registry) Components() []*Component {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append(make([]*Component, 0, len(r.byPath)), r.byPath...)
}

func sortedByPath(comps map[string]*Component) []*Component {
	return slices.SortedFunc(maps.Values(comps), func(a, b *Component) int { return strings.Compare(a.Path, b.Path) })
}

// HasScope reports whether the last scan found scope ("" is the
// workspace's, always there).
func (r *Registry) HasScope(scope string) bool {
	if scope == "" {
		return true
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.scopes[scope]
	return ok
}

// Scope returns scope's manifest as the last scan found it; false when it
// found no such scope (the workspace's own, "", is none of them). It is shared
// by its readers, as the values of Scopes are: they only read it.
func (r *Registry) Scope(scope string) (*ScopeManifest, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	sm, ok := r.scopes[scope]
	return sm, ok
}

// ScopeAbove returns the nearest scope at p, a slash path, or above it, and
// its manifest; "" and nil when none is. One scan answers the whole walk.
func (r *Registry) ScopeAbove(p string) (string, *ScopeManifest) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for p != "." && p != "" && p != "/" { // path.Dir("/") is "/"
		if sm, ok := r.scopes[p]; ok {
			return p, sm
		}
		p = path.Dir(p)
	}
	return "", nil
}

// Scopes returns every scope the last scan found, in a map of the caller's
// own: for what goes through all of them. Who asks about one asks Scope or
// ScopeAbove; a copy at each request is felt from a hundred scopes on.
func (r *Registry) Scopes() map[string]*ScopeManifest {
	r.mu.RLock()
	defer r.mu.RUnlock()
	r.copied.Add(1)
	out := make(map[string]*ScopeManifest, len(r.scopes))
	maps.Copy(out, r.scopes)
	return out
}

// ImportMapFor returns the merged import map for a component: workspace map
// overlaid with its scope's map (scope wins).
func (r *Registry) ImportMapFor(c *Component) map[string]string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := map[string]string{}
	// A sealed component's documents get xbind's own map and its embedded
	// scope's, never the workspace file's: a key there ("lit", "/c/xbin/…/")
	// would point the release's frontend at a workspace's code (D227).
	if c == nil || !c.Sealed {
		for k, v := range r.workspace.ImportMap {
			out[k] = v
		}
	}
	if c != nil && c.Scope != "" {
		if sm, ok := r.scopes[c.Scope]; ok {
			for k, v := range sm.ImportMap {
				out[k] = v
			}
		}
	}
	return out
}

// MutateWorkspace applies fn to the workspace manifest and persists it as
// formatted JSON. Used for grant changes; the file is machine-managed. It
// is written in place through a journal (wsfile.go): a write that fails
// before the journal holds the change changes nothing in memory either and
// its error is returned; once the journal holds it, the change is in effect
// (a failure after that is logged, and the file finished at the next read).
//
// fn is given the manifest as the file holds it now, with what a person or
// git saved there since the last scan. It is called again, on the file as it
// is by then, when somebody saves it while it is being written: fn changes
// what it is given, and what it collects for its caller it collects anew.
// A file that doesn't parse is an error, and is left as it is.
//
// A change that would add a row about a sealed component that the file may
// not hold (sealedRows) is undone and refused with a *SealedRowError: this
// is where such a row would be written, so it is where it is refused,
// whatever the caller checked.
func (r *Registry) MutateWorkspace(fn func(*WorkspaceManifest)) error {
	return r.MutateWorkspaceWhen(nil, fn)
}

// pruneBindingCaps drops the approved roles on record for bindings that are
// no longer there: a cap lives exactly as long as the binding it was
// approved with (whoever removed it: an unbind, a tile deleted or handed
// over).
func pruneBindingCaps(ws *WorkspaceManifest) {
	for comp, slots := range ws.BindingCaps {
		for slot, provs := range slots {
			for prov := range provs {
				if !slices.Contains(ws.Bindings[comp][slot].Refs(), prov) {
					delete(provs, prov)
				}
			}
			if len(provs) == 0 {
				delete(slots, slot)
			}
		}
		if len(slots) == 0 {
			delete(ws.BindingCaps, comp)
		}
	}
	if len(ws.BindingCaps) == 0 {
		ws.BindingCaps = nil
	}
}

// MutateWorkspaceWhen is MutateWorkspace for a write that holds only while
// the components are as its caller judged them: when reads the components
// under the lock the write is made under — no scan lands between the two —
// and an error from it is returned with nothing written.
func (r *Registry) MutateWorkspaceWhen(when func(component func(path string) (*Component, bool)) error, fn func(*WorkspaceManifest)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if when != nil {
		if err := when(func(p string) (*Component, bool) { c, ok := r.components[p]; return c, ok }); err != nil {
			return err
		}
	}
	for range manifestTries {
		ws, text, err := manifestNow(r.Root, r.workspace)
		if err != nil {
			return err
		}
		had := sealedRows(ws, r.sealed)
		fn(&ws)
		pruneBindingCaps(&ws)
		for row := range sealedRows(ws, r.sealed) {
			if !had[row] {
				return &SealedRowError{Row: row}
			}
		}
		b, err := jsonMarshalIndent(ws)
		if err != nil {
			return err
		}
		// in place, through a journal (wsfile.go, D308): open terminals keep
		// reading it, and a crash leaves the old manifest or this one
		committed, err := writeWorkspaceManifest(r.Root, b, text)
		switch {
		case errors.Is(err, errManifestSaved):
			continue // by somebody else: the change is made to that one
		case !committed:
			return err // nothing was written: the manifest in effect stays as it was
		case err != nil:
			slog.Warn("workspace xbin.json: the change is in its journal and in effect; the file is finished at the next read", "err", err)
		}
		r.workspace = ws
		r.wsv.cur.Store(nil) // no question after this one is answered by what was there before it
		r.wsEdits++
		return nil
	}
	return errors.New("workspace xbin.json: something else keeps saving it, so nothing was changed in it")
}
