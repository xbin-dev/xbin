// Package runner supervises component backends: rebuild-on-change (Go),
// restart-on-change (node/python). Each component's backend serves HTTP on
// a private unix socket; the proxy package routes /api/<component>/… to it.
//
// Lifecycle per component (plans/implementation.md phase 2):
//
//	idle → building → starting → healthy → draining → stopped | failed
//
// Blue/green: a new generation is built and health-checked while the old one
// keeps serving; the swap is atomic; the old generation gets SIGTERM and a
// 30 s deadline (decision D8). Instance identity tokens are minted per
// generation and revoked at swap (plans/auth.md §2).
package runner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/cgroup"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/gpu"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/sandbox/relay"
	"github.com/xbin-dev/xbin/internal/sbx"
	"github.com/xbin-dev/xbin/internal/tilehist"
	"github.com/xbin-dev/xbin/internal/util"
	"github.com/xbin-dev/xbin/internal/vm"
)

const (
	healthTimeout = 5 * time.Second
	drainDeadline = 30 * time.Second // D8
	idleReap      = 30 * time.Minute
	crashWindow   = 10 * time.Second
	crashLimit    = 3
)

// BuildError carries compiler output to the error overlay.
type BuildError struct{ Output string }

func (e *BuildError) Error() string { return "build failed:\n" + e.Output }

type instance struct {
	gen          int
	sock         string
	listen       backendSock // how xbind reaches its listener (backendsock.go); zero: sock's own directory
	token        string
	cmd          *exec.Cmd
	relay        *relay.Relay     // userspace egress/ingress relay (nil unless plumbed)
	splicer      *relay.Splicer   // L3 splice to a net-provider tile (nil unless bound)
	linkSplicers []*relay.Splicer // lan-ingress legs into provider tiles (plans/ingress.md)
	provider     string           // net-provider this instance is a client of ("" if none)
	egress       []string         // granted net:* rules (for visibility)
	started      time.Time        // for uptime
	waitCh       chan struct{}    // closed when the process has ended and let its volumes go (over)
	hold         *VolumeHold      // its volumes, until then (volumes.go)
	out          logRef           // its log, for a failed health check's message (health.go)
	seat         *leafVersion     // its place in its leaf's books (leafroom.go); nil without cgroups
	// whose it is: a stop finds it by this also when no state names it any
	// more (live.leaving)
	tile, part string // the tile's path; the person's partition ("user:<id>"), or ""
	key        string // its state's (state.key)
	// Per deployment (deploy.go); zero values mean today's generation: the
	// work tree bound at c.Dir, the tile's one bin, its flat CompKey leaf.
	dep      string // its deployment's name
	code     Code   // what it runs
	root     string // the host directory bound at c.Dir
	artifact string // its built artifact
	leaf     string // its cgroup leaf
	envHash  string // its env layer's hash
	// retired is set once xbind stops the generation (stopGen): a swap
	// replaced it, or a stop, a reap or a shutdown ended it. Never set by
	// the process's own exit (a crash). The proxy resends a request whose
	// generation failed it only because xbind retired it (Gen.Retired).
	retired atomic.Bool
	// left is set once it serves nobody new (state.setCurLocked): another took
	// its place, and it goes on with what it answers, for ten seconds and
	// thirty more; or it is about to be stopped.
	left    atomic.Bool
	answers answering              // the requests it is answering that are lost with it (linger.go)
	lone    atomic.Pointer[func()] // ends the turn of a start that has the room to itself (together_room.go); nil: it has none. A stop asks for it while the start is still given it
}

type state struct {
	mu        sync.Mutex
	comp      string // the tile's path
	dep       string // the deployment's name (deployments.go)
	gone      bool   // the deployment was removed: nothing installs here again
	gen       int
	cur       *instance
	building  bool
	phase     string        // while building (D196): "compile", then "starting" once spawned and waiting for health
	failedIn  string        // the phase the last build failed in ("" after one that didn't): BuildNow's result (buildnow.go)
	buildDone chan struct{} // closed when in-flight build settles
	lastErr   error         // sticky build/crash error until next change
	notHad    error         // why its newest version can't have its volumes; never in lastErr (volumes.go)
	dirty     bool          // changed since last successful build
	// readAt is when the latest work-tree build began (ensureState): the
	// files saved before it are in what it built, so a save batch older
	// than it moves nothing (ChangedSaved). Zero after a deploy's build.
	readAt  time.Time
	lastReq time.Time
	active  int // in-flight proxied connections (incl. SSE/WS streams; a partition's passive ones apart)
	crashes []time.Time
	retry   startRetry // a failed start's retries (retry.go)
	pt      *partInfo  // a person's partition's (partitions.go); nil for every other state
	tog     waiting    // a new version that waits for the tiles that changed with it (together.go)
	stops   stops      // its stops, and what they end (stopped.go)
	asked   int        // rebuilds a save asked for that haven't ended (settling.go; under mu)
}

type Runner struct {
	Root   string // workspace root
	RunDir string // .xbin/run
	Auth   *auth.Auth
	Hub    *events.Hub
	Reg    *registry.Registry
	// EnvForComponent returns resource/identity env for a component instance
	// (installed by the broker; nil-safe).
	EnvForComponent func(c *registry.Component) []string
	// ShouldRun reports whether a component may spawn — false for a disabled/
	// offloaded component (plans/lifecycle.md). Gates Ensure authoritatively, so
	// the watcher/grant respawn paths (run.Changed) can't bring a disabled backend
	// back. nil = always allowed. Wired to the registry lifecycle by main.
	ShouldRun func(comp string) bool
	// AlwaysOnSwitched names tile's non-primary deployments whose alwaysOn
	// switch is on (alwayson.go, 07-runtime §11); nil = none.
	AlwaysOnSwitched func(tile string) []string
	// HoldReason says why ShouldRun refuses comp ("is disabled", "is held:
	// …"), for Ensure's error; nil or "" = "is not enabled".
	HoldReason func(comp string) string
	// SpawnUser, when non-nil, returns uid/gid to run a component's backend
	// as (auth tier 2, per-scope uids). nil = same-user (tier 1).
	SpawnUser func(c *registry.Component) *syscall.Credential

	SealedHooks // a sealed component's backend: the release's build, or a development compile (sealed.go, D227)
	StockHook   // an unchanged builtin tile's: the release's build (stock.go, D415)
	errorLeads  // what goes out right before a build-error (errorlead.go)

	// Isolate + Rootfs enable per-component sandboxing (auth tier 3): each
	// backend runs in its own user/mount/pid/net namespaces over an overlay of
	// Rootfs, with default-deny egress (plans/isolation.md). Off by default.
	Isolate bool
	Rootfs  string
	// Egress returns a component's granted egress policy (net:* grants). A
	// non-empty policy enables the TUN + userspace relay; empty = default-deny.
	Egress func(c *registry.Component) sandbox.EgressPolicy
	// GPU returns a component's granted GPUs (gpu:* grants); their device nodes +
	// driver libs are bound into the sandbox. nil = no GPU access.
	GPU func(c *registry.Component) []gpu.Device
	// NetRoster returns a net-provider tile's per-client links (empty = not a
	// provider); NetTarget returns the provider + link addrs for a component whose
	// net interface is bound to a provider tile (plans/interfaces.md).
	NetRoster func(c *registry.Component) []sandbox.NetClient
	NetTarget func(c *registry.Component) (provider, addr, gw string, ok bool)
	// NetHost reports whether a component's net interface is bound to the host
	// builtin (share the host network).
	NetHost func(c *registry.Component) bool
	// NetCaps reports whether a component holds the admin-granted cap:net-admin
	// capability — a net-PROVIDER tile keeps the network-admin caps (NET_ADMIN,
	// NET_RAW, NET_BIND_SERVICE) to build its dataplane, instead of being fully
	// unprivileged (plans/interfaces.md, DECISIONS D18a). nil = never.
	NetCaps func(c *registry.Component) bool
	// ContainerCaps reports whether a component holds the admin-granted
	// cap:containers capability — a **container-host tile** keeps its userns
	// capabilities + a minimal seccomp floor so rootless podman can build nested
	// namespaces/mounts (plans/containers.md). nil = never.
	ContainerCaps func(c *registry.Component) bool
	// IngressNet reports whether a component needs in-netns reachability even
	// without egress — it has a bound stream expose or stream interface
	// (plans/ingress.md) — which forces the TUN+relay plumbing with a deny-all
	// egress policy so DialInto can reach its ports. nil = never.
	IngressNet func(c *registry.Component) bool
	// IngressFwd returns a component's policy-exempt gateway forwards (virtual
	// gateway port → host dial target): a terminator tile's ingress-forward
	// socket, a stream interface's provider port. nil/empty = none.
	IngressFwd func(c *registry.Component) map[int]string
	NetLinks   func(c *registry.Component) []sandbox.NetLink // its lan-ingress legs into provider tiles (plans/ingress.md ING-6); nil = none
	// Published + HairpinDial wire split-horizon resolution for published
	// hostnames into each egress relay (plans/ingress.md ING-6): DNS answers
	// published names with the hairpin VIP, and VIP flows dial the ingress
	// path. nil = no split horizon.
	Published   func(host string) bool
	HairpinDial func(port int) (net.Conn, error)
	// Cgroup, when set, attaches each backend to a per-component cgroup v2 leaf
	// for memory/CPU/pids accounting (best-effort; nil-safe).
	Cgroup *cgroup.Manager
	cgOps  cgroupOps // limits.go: a test's cgroup manager in Cgroup's place; nil = Cgroup
	// TileCgroup is the tile sandboxes' cgroup parent, kind-tile rows' Leaf (nil: none).
	TileCgroup *cgroup.Manager
	VM         *vm.Manager // "vm" backends (vm.go); nil = none
	vms        vmState
	// Sandboxes lists every running generation (sbx.go, D112; nil-safe).
	Sandboxes *sbx.Registry
	// GoVersions is told of each Go build that succeeds, of a work tree or
	// a checkpoint: a tile its upgrade alert names is re-checked when what
	// decides its versions changed (goversionscheck.go, D166). nil = none.
	GoVersions      *GoVersions
	DeploymentHooks                 // installed by the deployments plane; nil-safe (deploy.go)
	VolumeHooks                     // installed by the data plane; nil: no file resources (volumes.go)
	PartitionHooks                  // installed by the identity and data planes; fail-closed (partitions.go)
	LimitHooks                      // installed by the tile-limits plane; nil-safe (oom.go, D203)
	SurfaceHooks                    // what backends use that the next release refuses; nil-safe (surface.go)
	oom             oomState        // oom.go: each leaf's oom_kill count, and its latest kill
	room            leafRoom        // leafroom.go: the versions living in each leaf, whose cap is the sum of theirs
	inUse           inUse           // inspect.go: the trees and artifacts generations use
	parts           partitionsState // people's partitions (partitions.go, partadmit.go)
	warm            warming         // …and those being started ahead (partwarm.go)

	mu      sync.Mutex
	states  map[string]*state
	live    liveSet  // live.go: every generation started and not ended; the end of starting at shutdown
	engine  *engine  // engine.go: nil = today's build, start, health, stop and clock
	ao      alwaysOn // alwayson.go
	netmux  *netMux
	stats   statsState // live per-tile resource stats (stats.go)
	long    longState  // the running sandboxes by class over the day (statslong.go)
	act     activity   // activity.go: builds and the rebuilds changes asked for, for tests
	tog     together   // together.go: tiles that changed together take over together
	hist    histState  // hist.go: what a tile's history is told (D384, D386)
	gobuild goBuilds   // gocaches.go, uptodate.go: the server's Go caches, the builds under way
}

func New(root string, a *auth.Auth, hub *events.Hub, reg *registry.Registry) *Runner {
	runDir := runDirFor(root)
	_ = os.MkdirAll(filepath.Join(root, ".xbin", "log"), 0o755)
	_ = os.MkdirAll(filepath.Join(root, ".xbin", "cache"), 0o755)
	r := &Runner{
		Root: root, RunDir: runDir, Auth: a, Hub: hub, Reg: reg,
		states: map[string]*state{}, netmux: newNetMux(),
	}
	go r.reaper()
	return r
}

// state is comp's primary's runner state, created dirty when missing.
func (r *Runner) state(comp string) *state { return r.stateOf(comp, r.primary(comp)) }

// ensureState is the single flight on one deployment's state s: its healthy
// generation, its sticky error until a change, or the build this caller
// takes (runCurrent), re-checked after every build.
func (r *Runner) ensureState(ctx context.Context, c *registry.Component, s *state) (*instance, error) {
	for {
		s.mu.Lock()
		s.lastReq = r.now()
		if !s.dirty && s.cur != nil {
			inst := s.cur
			s.mu.Unlock()
			return inst, nil
		}
		if err := s.errLocked(); err != nil { // together_again.go
			s.mu.Unlock()
			return nil, err
		}
		if s.building {
			s.askedLocked() // together.go
			done := s.buildDone
			s.mu.Unlock()
			select {
			case <-done:
				if s.pt == nil && !r.shouldRun(s.comp, s.dep) { // stopped.go: disabled while this request waited
					return nil, r.notRunning(s.comp, s.dep)
				}
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if s.followsNoneLocked(ctx) { // stopped.go
			s.mu.Unlock()
			return nil, errStoppedWait
		}
		run := r.takeLocked(ctx, c, s) // together.go
		s.askedLocked()                // this caller waits for it
		s.mu.Unlock()
		if err := run(); err != nil {
			return nil, err // a start to try again: this request's answer, never a loop here (sealed.go)
		}
		// Loop: re-check (another change may have arrived mid-build).
	}
}

// Track marks one in-flight proxied connection to comp's backend; the
// returned release must be called when it ends. Long-lived streams (SSE,
// WebSocket) hold this for their whole lifetime, which keeps the idle
// reaper away from backends that are quietly serving them.
func (r *Runner) Track(comp string) func() { return r.track(r.state(comp)) }

// track marks one in-flight connection to s's deployment until the release.
func (r *Runner) track(s *state) func() {
	s.mu.Lock()
	s.active++
	s.lastReq = r.now()
	s.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			s.active--
			s.lastReq = r.now()
			s.mu.Unlock()
		})
	}
}

// runCurrent runs one generation transition of s's deployment of c onto the
// code its record names now (D119e): every restart path — a lazy start, a
// crash, a reap, a grant, alwaysOn, an xbind restart — reaches a build
// through here, so a pinned deployment never runs its work tree. A record
// that can't answer fails the start (06-security C7). Without a plane there
// is no record, and the primary follows the work tree.
func (r *Runner) runCurrent(c *registry.Component, s *state) error {
	code, err := r.recordCode(c.Path, s.dep)
	if err != nil {
		r.emitState(s, "build-start", "")
		r.emitState(s, "build-error", err.Error())
		return err
	}
	return r.buildAndStart(c, s, code)
}

// buildAndStart runs one generation transition of s's deployment onto code.
// Called single-flight per state. The generation spawns from code's view (c
// itself for the primary's work tree) and its artifact, kept per checkpoint
// (resolveGenFor, inspect.go).
func (r *Runner) buildAndStart(c *registry.Component, s *state, code Code) error {
	dep, began := s.dep, time.Now()
	if s.idle() {
		if err := r.couldHave(c, s, code); err != nil { // volumes.go
			return err
		}
	}
	r.setPhase(s, "compile")
	turnOver, err := r.turn(s) // together.go
	if err != nil {
		return err
	}
	defer turnOver()
	r.sayStart(s)
	g, err := r.resolveGenFor(c, dep, code)
	if err != nil {
		r.emitState(s, "build-error", err.Error())
		return err
	}
	turnOver, err = r.awaitCompiled(s, g.view, turnOver) // together.go: compiled, it waits for the tiles that changed with it
	defer turnOver()
	if err != nil {
		return r.notTogether(s, nil, g.release, err)
	}
	if err := r.unwanted(s); err != nil { // stopped.go: it was stopped while it compiled
		return r.notTogether(s, nil, g.release, err)
	}
	v, bin := g.view, g.bin
	defer s.leavePlace()                        // partroom.go: a crowd's starts wait for each other
	if v, err = r.partBegin(s, v); err != nil { // a person's partition: its own view, its gates again (partstart.go)
		g.release()
		r.emitState(s, "build-error", err.Error())
		return err
	}

	s.mu.Lock()
	r.tog.startsLocked(s) // together_again.go
	s.mu.Unlock()

	// built (or the artifact was cached): the backend starts and is waited
	// for — a phase of its own for the shell's window (D196)
	r.setPhase(s, "starting")
	r.emitState(s, "backend-starting", "")
	var inst *instance
	way, err := r.makeWay(s, v, tilehist.CauseReload, turnOver) // volumes.go: an old one that has to end may take its time
	if err == nil {
		inst, err = r.startFor(v, dep, bin, way.gen, way.hold)
	}
	inst, err = r.partSpawned(s, v, inst, err) // a stop that landed meanwhile stops it (partstart.go)
	if err != nil {
		g.release()
		turnOver()
		return r.notStarted(s, err) // together_again.go
	}
	inst.code, inst.root, inst.artifact = code, g.root, g.artifact
	if err := r.spawned(s, inst); err != nil { // stopped.go
		turnOver()
		return r.notTogether(s, inst, g.release, err)
	}
	defer s.cameOver(inst)
	if err := r.awaitHealthy(v, inst, way.old); err != nil {
		if s.stoppedOf(inst) { // stopped.go
			turnOver()
			return r.notTogether(s, inst, g.release, errStoppedWait)
		}
		if !errors.Is(err, errExited) && !isNotHad(err) && r.wantsVM(v) {
			r.dumpVM(inst) // vm.go: what the guest was doing, into the log
			r.sbxFail(v, sbx.Health, fmt.Errorf("the VM backend never listened: %w — what the VM was doing is in %s", err, deploymentLog(v.Path, r.viewDeployment(v))))
		}
		err = r.unhealthy(v, inst, err) // health.go: what it was doing, before the stop ends its calls
		r.stopGen(inst, 2*time.Second)
		g.release()
		turnOver()
		return r.notStarted(s, err) // together_again.go
	}
	turnOver()
	if err := r.awaitTogether(s, inst); err != nil { // together.go: up, it waits for the tiles that changed with it
		return r.notTogether(s, inst, g.release, err)
	}
	if code.WorkTree && r.workTreeLeft(c.Path, dep) {
		// Live reload left the deployment while its work tree built (a pause
		// committed): what this generation read may postdate the pause's
		// checkpoint, so it never serves (D174). The current generation
		// serves until the deploy the pause queued swaps the checkpoint in;
		// without one, the next request builds what the record names. A
		// person's partition asks the same (its code is the primary's):
		// its generation is discarded like an uninstalled one (discardGen).
		r.discardGen(s, inst)
		g.release()
		return nil
	}

	if !r.install(s, inst, false) {
		g.release()
		return r.notInstalled(s, c.Path, dep) // removed or stopped while it built
	}
	if way.old != nil {
		go r.stopReplaced(way.old, inst) // linger.go
	} else {
		inst.letNext() // together_room.go
	}

	go r.watchOwn(c, s, code, inst, g.release) // states.go

	r.emitState(s, "build-ok", "")
	slog.Info("backend up", "component", c.Path, "gen", way.gen, "took", time.Since(began).Round(time.Millisecond))
	return nil
}

// startDeployment starts generation gen of deployment dep from bin, its view
// c: with its own run dir, log, env and instance token (spawnSetup), and hold,
// which the instance has from here on; without one it is still the caller's.
func (r *Runner) startDeployment(c *registry.Component, dep, bin string, gen int, hold *VolumeHold) (*instance, error) {
	sp, err := r.spawnSetup(c, dep, gen)
	if err != nil {
		return nil, err
	}
	dir, sock, token, env := sp.dir, sp.sock, sp.token, sp.env

	var cmd *exec.Cmd
	var sb *sandbox.Handle
	var pol sandbox.EgressPolicy
	var netWhy string // why the net verdict withheld egress (netmux.go)
	cleanup := func() {}
	if r.Isolate && sandboxable(c.Manifest.Runtime) {
		pol, netWhy = r.spawnEgress(c)
		// Build the component's env layer (setup deps) if declared, then stack it.
		envLower, err := r.ensureEnvLayer(c)
		if err != nil {
			return nil, err
		}
		cmd, sb, err = r.sandboxCmd(c, bin, dir, sock, env, pol, envLower, hold)
		if err != nil {
			r.vmRelease(sock)
			r.sbxFail(c, sbx.Start, err)
			return nil, fmt.Errorf("sandbox: %w", err)
		}
		cleanup = func() { sb.Cleanup(); r.vmRelease(sock) } // what the launch made, and the memory a VM was given
	} else {
		if c.CodeRoot != "" { // no mount namespace shows a checkpoint at c.Dir (D119h)
			return nil, fmt.Errorf("%s: a checkpoint runs only in a sandbox (--isolate)", c.Path)
		}
		if dep != util.MainDeployment || c.Deployment != "" || c.Partition != "" { // nor binds its own data at its paths (D119h)
			return nil, fmt.Errorf("%s: deployment %s runs only in a sandbox (--isolate)", c.Path, dep)
		}
		if _, err := r.dataBinds(c, env, hold); err != nil { // it sees its files where they are: the same questions, no bind
			return nil, err
		}
		switch c.Manifest.Runtime { // exec-ok (all three): isolation off — the workspace has no sandbox; SpawnUser may drop to a scope uid
		case "go":
			cmd = exec.Command(bin) // exec-ok: see above
		case "node":
			cmd = exec.Command("node", bin) // exec-ok: see above
		case "python":
			cmd = exec.Command("python3", bin) // exec-ok: see above
		}
		cmd.Dir = c.Dir
		cmd.Env = env
		if r.SpawnUser != nil {
			if cred := r.SpawnUser(c); cred != nil {
				cmd.SysProcAttr = &syscall.SysProcAttr{Credential: cred}
			}
		}
	}

	logf, err := os.OpenFile(sp.log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		cleanup()
		return nil, err
	}
	fmt.Fprintf(logf, "--- gen %d start %s ---\n", gen, time.Now().Format(time.RFC3339))
	logVerdict(logf, netWhy)
	out := logRef{sp.log, logSize(sp.log)} // health.go: what the backend printed since
	cmd.Stdout, cmd.Stderr = logf, logf

	if err := cmd.Start(); err != nil {
		logf.Close()
		cleanup()
		r.sbxFail(c, sbx.Start, err)
		return nil, fmt.Errorf("start backend: %w", err)
	}
	listen, err := r.startedListener(sb != nil, cmd.Process.Pid, sp.rel) // backendsock.go: no namespace, no start
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		logf.Close()
		cleanup()
		r.sbxFail(c, sbx.Start, err)
		return nil, fmt.Errorf("start backend: %w", err)
	}
	// limits.go: flat while main runs alone; the registry lists the leaf the
	// generation is placed in
	leaf := r.leafOf(c, dep)
	mode, unlist := r.modeOf(c, sock), r.sbxAddLeaf(c, gen, sock, cmd.Process.Pid, r.listedLeaf(leaf))
	r.registerGen(token, c, dep) // a person's partition's with its partition (partitions.go)
	seat := r.joinLeaf(c.Path, dep, leaf, sock, cmd.Process.Pid)
	// Range-uid sandbox: map the child's uids and release its init (which is
	// blocked waiting) before anything reads back from it (e.g. the TUN fd).
	if err := sb.SetupUserns(); err != nil {
		fmt.Fprintf(logf, "userns setup: %v\n", err)
	}

	inst := &instance{gen: gen, sock: sock, listen: listen, token: token, cmd: cmd, started: time.Now(), egress: pol.Strings(), waitCh: make(chan struct{}), hold: hold, leaf: leaf, seat: seat, out: out}
	if sb == nil {
		r.live.keepLoose(c.Path, inst) // no sandbox: its end isn't that of all it started
	}

	// Network setup: the init handed back its TUN fd(s) — egress first, then one
	// per provider client-link, then this component's own lan-ingress legs. The
	// egress is either spliced to a provider tile (this component is a client of
	// it) or run through the userspace relay.
	if sb.NeedsRelay() {
		np := r.netPlanFor(c, dep, logf) // netmux.go: a non-primary view gets no primary-only wiring (D127o)
		if fd, err := sb.RecvTUN(); err != nil {
			fmt.Fprintf(logf, "egress tun: %v (egress disabled)\n", err)
		} else if np.spliced {
			r.ensureProvider(np.provider) // provider must be up so its links are registered
			if pfd, ok := r.netmux.get(np.provider, c.Path); ok {
				inst.splicer = relay.Splice(fd, pfd)
				inst.provider = np.provider
			} else {
				_ = syscall.Close(fd)
				fmt.Fprintf(logf, "net provider %s link not ready — no egress\n", np.provider)
			}
		} else {
			cfg := relay.Config{TunFD: fd, CloseTUN: true, Allow: pol.Allow, Resolver: sandbox.HostResolver()}
			if pol.HasHostRules() {
				cfg.AllowHost = pol.AllowsHost // DNS-pinned hostname egress (D35)
			}
			if pol.Empty() {
				// Ingress-only plumbing: the relay exists so xbind can dial IN
				// (bound stream exposes); outbound stays deny-all — including
				// DNS, which would otherwise be a free exfiltration channel.
				cfg.Resolver = ""
			} else if r.Published != nil && r.HairpinDial != nil {
				// Split-horizon for published names rides only on tiles that
				// have SOME egress — a no-egress tile gets no hairpin either.
				cfg.Published = r.Published
				cfg.HairpinDial = r.HairpinDial
			}
			if len(np.fwd) > 0 {
				cfg.Gateway = netip.MustParseAddr(sandbox.GatewayIP)
				cfg.HostFwd = np.fwd
				cfg.HostDial = np.dial // ingress.go: checked at each dial, as the generation's deployment
			}
			if rl, err := relay.Start(cfg); err != nil {
				fmt.Fprintf(logf, "egress relay: %v (egress disabled)\n", err)
			} else {
				inst.relay = rl
			}
		}
		// Provider tile: receive one TUN per client link and register it.
		for _, cl := range np.clients {
			if fd, err := sb.RecvTUN(); err != nil {
				fmt.Fprintf(logf, "client link %s: %v\n", cl.Name, err)
			} else {
				r.netmux.register(c.Path, cl.Name, fd)
			}
		}
		// Lan-ingress legs: splice each to the provider's matching client link
		// (registered under "<client>#<slot>" in its roster).
		for _, ll := range np.links {
			fd, err := sb.RecvTUN()
			if err != nil {
				fmt.Fprintf(logf, "lan-ingress link %s: %v\n", ll.Slot, err)
				continue
			}
			r.ensureProvider(ll.Provider)
			if pfd, ok := r.netmux.get(ll.Provider, c.Path+"#"+ll.Slot); ok {
				inst.linkSplicers = append(inst.linkSplicers, relay.Splice(fd, pfd))
			} else {
				_ = syscall.Close(fd)
				fmt.Fprintf(logf, "lan-ingress provider %s link not ready for %s\n", ll.Provider, ll.Slot)
			}
		}
		if len(np.clients) > 0 {
			// This provider (re)started with fresh link fds; any client already
			// running is spliced to a now-stale fd, so nudge each to re-splice.
			// Lan-ingress roster entries are keyed "<client>#<slot>" — strip to
			// the component for the nudge.
			go func(clients []sandbox.NetClient) {
				for _, cl := range clients {
					name := cl.Name
					if i := strings.IndexByte(name, '#'); i >= 0 {
						name = name[:i]
					}
					if cc, ok := r.Reg.Component(name); ok {
						r.ChangedTile(cc)
					}
				}
			}(np.clients)
		}
	}

	go func() {
		_ = sandbox.Wait(cmd)
		if ns := inst.listen.pidns; ns != nil {
			ns.Close() // a dial of the ended generation now fails its listener check
		}
		unlist()
		r.sbxExited(c, mode, cmd.ProcessState, inst.started)
		if inst.relay != nil {
			inst.relay.Close()
		}
		if inst.splicer != nil {
			inst.splicer.Close() // stop the L3 splice (leaves the provider link open)
		}
		for _, s := range inst.linkSplicers {
			s.Close()
		}
		r.noteExit(c, dep, inst, logf) // its OOM kills read, then its own deployment's leaf alone (oom.go)
		cleanup()                      // remove the sandbox spec temp file (init self-removes; this is a backstop)
		logf.Close()
		r.Auth.RevokeInstance(token)
		inst.over() // the last of it: who waits for its end wants what it had
	}()
	return inst, nil
}
