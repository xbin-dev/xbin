package runner

// deploy.go — tile deployments in the runner: the hooks boot installs, what a
// generation runs, and the per-deployment names beside Ensure, Track, Changed
// and Stop; the deploy worker is deployworker.go's. Every hook is nil-safe:
// nil answers as a tile without a deployment record, whose one deployment is
// main, the primary, following the work tree. Ensure, Track, Changed and Stop
// keep meaning the primary, so every existing caller keeps today's behaviour
// (D127d).

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/cgroup"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/tilehist"
	"github.com/xbin-dev/xbin/internal/util"
)

// Code is what one generation of a deployment runs.
type Code struct {
	WorkTree bool   // it follows the work tree (the live reload target)
	Tree     string // the pinned checkpoint's full tree hash; "" iff WorkTree
	// Identical is the deployments plane's word, on a Deploy, that the
	// checkpoint holds exactly the files the deployment served until now: a
	// capture of the work tree it followed (pausing live reload, attaching it
	// elsewhere, a deploy of a fresh capture onto the live reload target), or
	// the checkpoint it is already pinned to. Its swap then announces no
	// reload (07-runtime §8.5). It describes a move, not what runs: CodeFor
	// never sets it, and no generation keeps it.
	Identical bool
}

// runs is the code a generation runs, without Identical.
func (c Code) runs() Code { return Code{WorkTree: c.WorkTree, Tree: c.Tree} }

// ResBind says what is behind a canonical resource folder (the one its
// XBIN_RES_* value names: main's mount) in one version's sandbox
// (VolumeHold.Binds). Behind main's it is that folder itself; a folder with no
// entry is never bound (for anybody else it would be main's data).
type ResBind struct {
	Src  string // the host dir backing the canonical path: a view that the version holds
	RO   bool   // read-only (a user partition's "shared": "read" resource)
	Omit bool   // no bind at all: a blocked edge, so the path is absent in the sandbox
	// Shared: a user partition's bind of a shared resource of its
	// partitioned scope, at its canonical path (Src == the path): allowed
	// only where the runner finds the resource shared in the registry
	// (dataBinds), never on the broker's word alone.
	Shared bool
}

// DeployProgress receives a deploy's phases and its result. A deploy that
// puts a checkpoint on a deployment reports only through it, never through
// build-* events.
type DeployProgress func(phase, result string, err error)

// DeploymentHooks are installed into the runner by the deployments plane at
// boot (Runner embeds them). The spawn-time hooks (Egress, GPU, NetRoster, …)
// keep their signatures: they learn the spawning deployment from the view's
// Deployment field, empty for the primary.
type DeploymentHooks struct {
	// CodeFor reads the deployment record: what deployment dep of tile runs.
	// Without a record it answers {WorkTree: true} for main and
	// util.ErrNoDeployment for any other name; nil answers the same.
	CodeFor func(tile, dep string) (Code, error)
	// SettledCodeFor is CodeFor once no operation is detaching tile's live
	// reload: it waits for one in progress (a pause between its request and
	// its commit) to end. A generation built from the work tree asks it
	// before it serves (workTreeLeft). nil: CodeFor, without waiting.
	SettledCodeFor func(tile, dep string) (Code, error)
	// Primary names tile's primary deployment; "main" without a record, and
	// when nil.
	Primary func(tile string) string
	// View is the deployment view a generation of c running code spawns
	// from: the registry's own component for the primary's code, the fields
	// of the deployment's own code otherwise. nil: only the work tree has a
	// view (c itself).
	View func(c *registry.Component, code Code) (*registry.Component, error)
	// Materialize returns the read-only host tree of tile's checkpoint tree,
	// preparing it when missing. nil: no checkpoint can be materialized.
	Materialize func(tile, tree string) (root string, err error)
	// EnvFor is the resource and identity env of deployment dep's generation
	// of c: the same values in each, whatever is behind them (HoldVolumes).
	// nil: EnvForComponent's.
	EnvFor func(c *registry.Component, dep string) (env []string)
	// Prepare makes ready what view v, a checkpoint a deploy is about to start
	// as deployment dep, declares and uses of its own scope, but for its volumes
	// (HoldVolumes), before the generation that runs now is touched. Its error
	// is why v can't start. ended, never nil, is told how the start ended:
	// runs, the record names v's code now. nil: nothing is made ahead.
	Prepare func(v *registry.Component, dep string) (ended func(runs bool), err error)
	// LimitsFor answers deployment dep's cgroup caps: the tile's unless a
	// tile manager set lower ones, never above the tile's ceilings (D127n).
	// nil: the caps installed on Cgroup, today's.
	LimitsFor func(tile, dep string) cgroup.Limits
	// Retained lists tile's retained checkpoint trees: each deployment's
	// current checkpoint and its roll-back targets, whose env layers the
	// env-layer GC keeps. ok false: they can't be read, so every layer is
	// kept. nil: none are retained.
	Retained func(tile string) (trees []string, ok bool)
	// ShouldRunDeployment gates a spawn of deployment dep of tile: the tile's
	// lifecycle and the encryption hold of the namespaces dep reaches (08-data
	// §3.6). nil: ShouldRun, per tile (the primary's hold).
	ShouldRunDeployment func(tile, dep string) bool
	// HoldReasonDeployment is HoldReason of a deployment that isn't the
	// primary: why ShouldRunDeployment refuses it.
	HoldReasonDeployment func(tile, dep string) string
}

// primary names tile's primary deployment.
func (r *Runner) primary(tile string) string {
	if f := r.Primary; f != nil {
		return f(tile)
	}
	return util.MainDeployment
}

// codeFor is the code a backend generation of deployment dep of tile starts
// from. A checkpoint starts only under isolation (D119h): without it the
// deployment is held with the reason, never started from its work tree in
// the checkpoint's place (06-security C7), so every restart path that builds
// from codeFor holds too.
func (r *Runner) codeFor(tile, dep string) (Code, error) {
	code, err := r.recordCode(tile, dep)
	if err != nil {
		return Code{}, err
	}
	if !code.WorkTree && !r.Isolate {
		return Code{}, needsIsolation(tile)
	}
	return code, nil
}

// recordCode is what deployment dep of tile runs, as its record says.
// Without CodeFor there is no record: the primary (main, unless Primary
// says otherwise) follows the work tree, and no other name exists.
func (r *Runner) recordCode(tile, dep string) (Code, error) {
	if f := r.CodeFor; f != nil {
		return f(tile, dep)
	}
	if dep != r.primary(tile) {
		return Code{}, util.NoDeployment(tile, dep)
	}
	return Code{WorkTree: true}, nil
}

// workTreeLeft says whether deployment dep of tile, a generation of which was
// just built from the work tree, has stopped following the work tree
// meanwhile: an operation that detaches live reload (a pause, a promote onto
// it, …) is waited out, then the record is read again. That generation never
// serves (D174): it read the work tree when it built, possibly after the
// checkpoint the operation took, and the deploy the operation queued starts
// that checkpoint. A record that can't be read changes nothing here.
func (r *Runner) workTreeLeft(tile, dep string) bool {
	read := r.SettledCodeFor
	if read == nil {
		read = r.recordCode
	}
	code, err := read(tile, dep)
	return err == nil && !code.WorkTree
}

// ErrNeedsIsolation refuses or holds a backend pinned to a checkpoint on an
// xbind without isolation (D119h): nothing can show the checkpoint at the
// tile's path there, and the work tree never runs in its place (C7).
var ErrNeedsIsolation = errors.New("pinning a backend to a checkpoint needs isolation (--isolate)")

func needsIsolation(tile string) error {
	return fmt.Errorf("%w — %s is pinned, and this xbind runs backends without a sandbox", ErrNeedsIsolation, tile)
}

// heldWithoutIsolation is the isolation hold alone: a pinned backend on an
// xbind without isolation. Other questions about the record stay Ensure's.
func (r *Runner) heldWithoutIsolation(tile, dep string) error {
	if r.Isolate {
		return nil
	}
	if code, err := r.recordCode(tile, dep); err == nil && !code.WorkTree {
		return needsIsolation(tile)
	}
	return nil
}

// prepare is the Prepare hook: nothing without one.
func (r *Runner) prepare(v *registry.Component, dep string) (ended func(runs bool), err error) {
	if f := r.Prepare; f != nil {
		return f(v, dep)
	}
	return func(bool) {}, nil
}

// view is the component a generation of c running code spawns from.
func (r *Runner) view(c *registry.Component, code Code) (*registry.Component, error) {
	if f := r.View; f != nil {
		return f(c, code)
	}
	if !code.WorkTree {
		return nil, fmt.Errorf("%s: no view of checkpoint %s without the deployments plane", c.Path, code.Tree)
	}
	return c, nil
}

// materialize returns the host tree of tile's checkpoint tree.
func (r *Runner) materialize(tile, tree string) (string, error) {
	if f := r.Materialize; f != nil {
		return f(tile, tree)
	}
	return "", fmt.Errorf("%s: checkpoint %s can't be materialized without the deployments plane", tile, tree)
}

// envFor is the env of deployment dep's generation of c.
func (r *Runner) envFor(c *registry.Component, dep string) []string {
	if f := r.EnvFor; f != nil {
		return f(c, dep)
	}
	if r.EnvForComponent != nil {
		return r.EnvForComponent(c)
	}
	return nil
}

// shouldRun gates a spawn of deployment dep of tile: the tile's lifecycle
// and dep's own encryption hold (ShouldRunDeployment), or the tile's
// (ShouldRun) without that hook.
func (r *Runner) shouldRun(tile, dep string) bool {
	if f := r.ShouldRunDeployment; f != nil {
		return f(tile, dep)
	}
	return r.ShouldRun == nil || r.ShouldRun(tile)
}

// sockDir names a deployment's directory under RunDir: CompKey(tile) for
// main, today's; "d-" and 16 hex digits of SHA-256(tile ‖ 0x00 ‖ dep) for any
// other deployment: a name no CompKey takes (a CompKey has its '-' nine
// characters from the end), and short enough for the 108-byte socket limit.
func sockDir(tile, dep string) string {
	if dep == util.MainDeployment {
		return util.CompKey(tile)
	}
	h := sha256.Sum256([]byte(tile + "\x00" + dep))
	return "d-" + hex.EncodeToString(h[:8])
}

// deployActivity is the data of a "deployments" event the runner publishes
// for a non-primary deployment.
type deployActivity struct {
	Op         string `json:"op"` // reload | build
	Deployment string `json:"deployment"`
	Phase      string `json:"phase,omitempty"` // build: start | starting (D196) | ok | error
	Text       string `json:"text,omitempty"`  // build: compiler output
}

// emit publishes one runner event of (tile, dep). The primary's keep today's
// types and the bare tile path. A non-primary deployment's never ride an old
// type: its reload and build-* become a "deployments" event (op reload or
// build) with the bare tile path, naming the deployment in data.
func (r *Runner) emit(tile, dep, typ, text string) {
	if typ == "build-error" {
		r.leadError(tile, dep) // errorlead.go
	}
	if dep == r.primary(tile) {
		r.Hub.Publish(events.Event{Type: typ, Component: tile, Text: text})
		return
	}
	a := deployActivity{Deployment: dep}
	switch typ {
	case "reload":
		a.Op = "reload"
	case "build-start", "build-ok", "build-error":
		a.Op, a.Phase, a.Text = "build", strings.TrimPrefix(typ, "build-"), text
	case "backend-starting": // D196: built, its backend starting
		a.Op, a.Phase = "build", "starting"
	default:
		return // the runner has no other event about a deployment
	}
	r.Hub.Publish(events.Event{Type: "deployments", Component: tile, Data: a})
}

// EnsureDeployment returns the unix socket of a healthy backend for
// deployment dep of c, single-flight per (tile, deployment): the primary's
// as Ensure's, any other from its own code (ensureOther). A name the record
// doesn't hold is refused with util.ErrNoDeployment and creates no state. A
// pinned backend on an xbind without isolation is held with the reason
// (C7).
func (r *Runner) EnsureDeployment(ctx context.Context, c *registry.Component, dep string) (string, error) {
	return sockOf(r.ensureDeployment(ctx, c, dep))
}

// EnsureDeploymentGen is EnsureDeployment answering the generation itself
// (EnsureGen).
func (r *Runner) EnsureDeploymentGen(ctx context.Context, c *registry.Component, dep string) (Gen, error) {
	inst, err := r.ensureDeployment(ctx, c, dep)
	return Gen{inst}, err
}

func (r *Runner) ensureDeployment(ctx context.Context, c *registry.Component, dep string) (*instance, error) {
	if dep != r.primary(c.Path) {
		return r.ensureOther(ctx, c, dep)
	}
	s, err := r.runnable(c, dep)
	if err != nil {
		return nil, err
	}
	return r.ensureState(ctx, c, s)
}

// runnable is the state deployment dep of c runs in, or why it may not run
// now: what every start asks before it takes a build.
func (r *Runner) runnable(c *registry.Component, dep string) (*state, error) {
	if dep != r.primary(c.Path) {
		return r.runnableOther(c, dep)
	}
	if c.HasBackend() {
		if err := r.heldWithoutIsolation(c.Path, dep); err != nil {
			return nil, err
		}
	}
	return r.runnablePrimary(c, dep)
}

// TrackDeployment marks one in-flight connection to deployment dep of tile,
// as Track does for the primary. Another deployment is tracked only once it
// has state (EnsureDeployment made it); before that there is nothing to
// keep from the reaper.
func (r *Runner) TrackDeployment(tile, dep string) func() {
	if dep == r.primary(tile) {
		return r.Track(tile)
	}
	if s := r.existingStateOf(tile, dep); s != nil {
		return r.track(s)
	}
	return func() {}
}

// ChangedDeployment marks deployment dep of c dirty and clears its crash
// history, as Changed does for the primary, and rebuilds it in the
// background when it had a generation, a build or an error. Another
// deployment without state has nothing to rebuild: its first request
// builds it.
func (r *Runner) ChangedDeployment(c *registry.Component, dep string) {
	if dep == r.primary(c.Path) {
		r.Changed(c)
		return
	}
	if s := r.existingStateOf(c.Path, dep); s != nil {
		r.changedState(c, s)
	}
}

// changedState is Changed for a non-primary deployment's state s.
func (r *Runner) changedState(c *registry.Component, s *state) {
	s.mu.Lock()
	r.markLocked(s) // together.go
	hadProcess := s.wasWantedLocked()
	follows := s.followLocked(context.Background()) // stopped.go
	s.mu.Unlock()
	if hadProcess && r.shouldRun(c.Path, s.dep) {
		ended := s.askedRebuild(true) // settling.go
		r.background(func() {         // counted: activity.go
			defer ended()
			ctx, cancel := context.WithTimeout(withCause(follows, tilehist.CauseReload), 10*time.Minute)
			defer cancel()
			_, _ = r.EnsureDeployment(ctx, c, s.dep) // deployment: the one ChangedDeployment or ChangedTile named (07-runtime §1.3)
		})
	}
}

// ChangedTile is ChangedDeployment for every deployment of c with a running,
// building or failed generation: tile-level restarts (a grant, a binding, a
// net set, a transfer, a provider's nudge) reach them all, since authority
// is the tile's (07-runtime §7 rows 5–6). The primary's is today's Changed.
func (r *Runner) ChangedTile(c *registry.Component) {
	primary := r.primary(c.Path)
	r.Changed(c)
	for _, s := range r.allStates(c.Path) {
		if s.dep != primary {
			r.changedState(c, s)
		}
	}
}

// StopDeployment stops one deployment of tile. For any deployment but the
// primary it is its removal: the runner forgets its state and its run dir,
// and a build still running for it stops the generation it starts (the
// deployments plane removes the rest of .xbin/deploy/<TileKey>/d/<name>/).
// The primary's stop stops its people's partitions too (a partition mode
// hold stops "every primary instance", plans/partitions/01 §6).
// Stop stops every deployment of the tile.
func (r *Runner) StopDeployment(tile, dep string) {
	if dep == r.primary(tile) {
		r.StopPartitions(tile)
	}
	s := r.existingStateOf(tile, dep)
	if s == nil {
		return
	}
	if dep != r.primary(tile) {
		r.dropState(s)
		if r.RunDir != "" {
			defer os.RemoveAll(filepath.Join(r.RunDir, sockDir(tile, dep)))
		}
	}
	r.stopState(s)
}
