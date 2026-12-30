package runner

// sandboxcmd.go — the isolated backend's command: which runtimes run in a
// sandbox, and the sandbox spec a backend generation launches with.

import (
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"

	"github.com/xbin-dev/xbin/internal/gpu"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/util"
)

func sandboxable(runtime string) bool {
	switch runtime {
	case "go", "node", "python":
		return true
	}
	return false
}

// sandboxCmd builds and launches the isolated backend command
// (plans/isolation.md): the generation's launch spec, with the components
// nested in pinned code bound back from their own code (nestedBinds) and its
// deployment's own data (dataBinds), turned into a VM sandbox when the tile
// runs its backend in one (vmApply reserves the VM's memory), then
// sandbox.Launch. A deployment whose data can't be bound fails the start
// before anything is reserved or launched (06-security C7).
func (r *Runner) sandboxCmd(c *registry.Component, bin, dir, sock string, env []string, pol sandbox.EgressPolicy, envLower string) (*exec.Cmd, *sandbox.Handle, error) {
	nested, err := r.nestedBinds(c)
	if err != nil {
		return nil, nil, err
	}
	data, err := r.dataBinds(c, env)
	if err != nil {
		return nil, nil, err
	}
	spec := r.launchSpecWith(c, bin, dir, env, pol, envLower, data, nested)
	if r.wantsVM(c) {
		if err := r.vmApply(c, spec, dir, sock, filepath.Join(r.RunDir, "gateway.sock")); err != nil {
			return nil, nil, err
		}
	}
	return sandbox.Launch(spec)
}

// launchSpec is launchSpecWith with the view's own data binds: none of them
// when dataBinds refuses them, a start sandboxCmd fails.
func (r *Runner) launchSpec(c *registry.Component, bin, dir string, env []string, pol sandbox.EgressPolicy, envLower string, nested ...sandbox.Bind) *sandbox.Spec {
	data, err := r.dataBinds(c, env)
	if err != nil {
		data = nil
	}
	return r.launchSpecWith(c, bin, dir, env, pol, envLower, data, nested)
}

// launchSpecWith is the sandbox spec of an isolated backend generation: a
// per-component namespace set over an overlay of r.Rootfs. The component's
// code is read-only at its own path — the work tree, or for pinned code its
// materialized checkpoint (c.CodeRoot) with each nested component's code
// bound after it (nested, from nestedBinds; D119e) — its run dir and its
// deployment's resource files (data, from dataBinds) are read-write, the
// gateway socket is the one door out, and the netns is empty (default-deny
// egress) unless the tile's grants and bindings wire a relay, a splice or
// the host network. A non-primary view never gets the primary-only wiring,
// whatever a hook answers (07-runtime §10.4; D127o): no provider roster, no
// lan-ingress legs, no splice, no host network and no ingress plumbing; the
// relay under its egress policy, capabilities and GPUs stay the hooks'. It
// is pure: it reads the runner's hooks and the host paths it binds, and
// launches, reserves and records nothing.
func (r *Runner) launchSpecWith(c *registry.Component, bin, dir string, env []string, pol sandbox.EgressPolicy, envLower string, data, nested []sandbox.Bind) *sandbox.Spec {
	gw := filepath.Join(r.RunDir, "gateway.sock")
	binds := []sandbox.Bind{r.codeBind(c)} // the code, read-only by the bind, never through a link (treeBind)
	binds = append(binds, nested...)
	binds = append(binds,
		// The run directory itself is in no sandbox: a backend has its own
		// instance directory and the gateway socket of it and nothing else,
		// wherever the run directory is — under the workspace too
		// (runDirFor's fallback), since resourceBinds binds resources only.
		// Each is named from the run directory — xbind's own — and its own
		// entry is never followed: an instance directory outside it is refused.
		sandbox.Beneath(r.RunDir, dir, dir, false), // run dir — the listen socket lands here; the backend writes inside it
		sandbox.Beneath(r.RunDir, gw, gw, false),   // the gateway socket (component↔component + RBAC)
	)
	// File-backed resources (filesystem, sqlite) are handed to the backend
	// as absolute XBIN_RES_* env paths; their views are bound read-write.
	binds = append(binds, data...)

	var entry string
	var argv []string
	switch c.Manifest.Runtime {
	case "go":
		entry = "/run/backend" // the built static binary, bound in
		argv = []string{entry}
		// the artifact's directory is xbind's; its name in it is what a
		// confined build wrote, and is opened without following it
		binds = append(binds, sandbox.Beneath(filepath.Dir(bin), bin, entry, true))
	case "node":
		entry, argv = rootfsBin(r.Rootfs, "node"), []string{"node", bin} // bin is a script at its canonical path under c.Dir (bound)
	case "python":
		entry, argv = rootfsBin(r.Rootfs, "python3"), []string{"python3", bin}
	}

	// Granted GPUs (gpu:*): bind the device nodes + driver libs and add env.
	hasGPU := false
	if r.GPU != nil {
		if gb, genv := gpu.Binds(r.GPU(c)); len(gb) > 0 {
			hasGPU = true
			binds = append(binds, gb...)
			env = append(env[:len(env):len(env)], genv...) // a copy: never into the caller's spare capacity
		}
	}

	// Overlay lowers: the component env layer (setup deps) on top of the base
	// rootfs, so the layer's files win.
	lower := []string{r.Rootfs}
	if envLower != "" {
		lower = []string{envLower, r.Rootfs}
	}
	spec := &sandbox.Spec{
		Lower:        lower,
		Binds:        binds,
		Entry:        entry,
		Argv:         argv,
		Env:          env,
		Cwd:          c.Dir,
		HostUID:      os.Getuid(),
		HostGID:      os.Getgid(),
		Unprivileged: true, // tile backends need no caps: drop them + seccomp block-list
		// the env layer is the setup script's: its symlinks never place a
		// mount point, the image's own may (WP-2b)
		NoFollow: true, FollowBase: true, RootHint: envRootHint,
		FirstToGo: c.UserPartition(), // hundreds of them may have filled the memory
	}
	// Interface wiring (plans/interfaces.md): a net-provider tile gets one TUN per
	// bound client; a component's `net` interface resolves to host-share, a splice
	// through a provider tile, or the relay under a builtin (internet/lan) policy.
	// the rest is the primary's wiring alone (07-runtime §10.4), never a
	// person's partition's (plans/partitions/03 §A.4, S5)
	primary := c.Deployment == "" && !c.UserPartition()
	if primary && r.NetRoster != nil {
		spec.NetClients = r.NetRoster(c)
	}
	if primary && r.NetLinks != nil {
		spec.NetLinks = r.NetLinks(c) // lan-ingress legs (plans/ingress.md)
	}
	if r.NetCaps != nil && r.NetCaps(c) {
		spec.NetAdmin = true // net-provider tile (cap:net-admin) keeps net-admin caps
	}
	if r.ContainerCaps != nil && r.ContainerCaps(c) {
		spec.Containers = true // container-host tile (cap:containers): keep caps, minimal seccomp
	}
	spec.Surface = r.surfaceOf(c) // …and a plain one is watched for what the next release refuses it (surface.go)
	switch {
	case !primary: // never the host network or a provider's splice (D127o)
	case r.NetHost != nil && r.NetHost(c):
		spec.HostNet = true // net → host builtin (share the host network)
	case r.NetTarget != nil:
		if _, addr, gw, ok := r.NetTarget(c); ok {
			spec.Net, spec.NetAddr, spec.NetGw = "splice", addr, gw
		}
	}
	if spec.Net == "" && !spec.HostNet && !pol.Empty() {
		spec.Net = "relay" // granted / bound builtin egress → TUN + userspace relay
	}
	if spec.Net == "" && !spec.HostNet && primary {
		// Ingress plumbing without egress (plans/ingress.md): a bound stream
		// expose / stream interface / lan-ingress leg needs the TUN so xbind
		// can reach in — the relay runs with a deny-all outbound policy.
		if (r.IngressNet != nil && r.IngressNet(c)) || len(spec.NetLinks) > 0 {
			spec.Net = "relay"
		}
	}
	r.light(c, spec, hasGPU) // light.go
	return spec
}

// dataBinds are the resource binds of view c's generation, whose env is env
// (07-runtime §10.4; 08-data §5): main's are today's, every path at itself;
// any other deployment's come from the resource remap its EnvFor hook
// answers, and fail closed (resourceBindsFor). An answer without a remap is
// never read as main's for another deployment: it binds no path, and a
// path-valued resource then fails the start. main never asks the hook here,
// so a zero-state start calls it no more than before.
//
// A person's partition's binds come from its PartitionEnv remap, on main
// as anywhere: never a path at itself, which is the tile's (global's) data.
func (r *Runner) dataBinds(c *registry.Component, env []string) ([]sandbox.Bind, error) {
	dep := r.viewDeployment(c)
	if dep == util.MainDeployment && c.Partition == "" {
		return resourceBinds(env, r.Root, c.Path, c.Scope)
	}
	if c.Partition != "" { // a person's partition: its own volumes, and its scope's shared ones (03 §B.4)
		var remap map[string]ResBind
		if r.PartitionEnv != nil {
			_, remap = r.PartitionEnv(c, dep, c.Partition)
		}
		return partitionBindsFor(env, r.Root, c.Path+":"+c.Partition, remap, r.sharedResources(c)) // a nil remap is refused
	}
	var remap map[string]ResBind
	if r.EnvFor != nil {
		_, remap = r.EnvFor(c, dep)
	}
	if remap == nil {
		remap = map[string]ResBind{}
	}
	return resourceBindsFor(env, r.Root, c.Path, c.Scope, dep, remap)
}

// codeRoot is the host directory a view's code is in, which its sandboxes
// show at c.Dir: its materialized checkpoint, or the work tree.
func codeRoot(c *registry.Component) string {
	if c.CodeRoot != "" {
		return c.CodeRoot
	}
	return c.Dir
}

// codeBind is the read-only bind of view c's code at the tile's own path.
func (r *Runner) codeBind(c *registry.Component) sandbox.Bind {
	return r.treeBind(codeRoot(c), c.Dir)
}

// treeBind is the read-only bind, at dst, of dir — a tile's work tree, a
// materialized checkpoint, a sealed component's tree — named from treeRoot
// and never through a link (sandbox.Beneath, D257).
func (r *Runner) treeBind(dir, dst string) sandbox.Bind {
	return sandbox.Beneath(r.treeRoot(dir), dir, dst, true)
}

// treeRoot is the directory a tree of code is named from wherever a
// sandbox is shown it (treeBind, a build's working directory): one whose
// every component is xbind's or the host's own, beneath which the rest of
// dir's path is walked without following a link.
//
// A tile's directory is named from the workspace root. Its path is not
// xbind's: a tile nested in another has every directory entry on the way
// owned by the outer tile's writers, who replace one with a link to the
// workspace root whenever they like — after the registry read the nested
// tile's manifest, after any check. Bound by its path (as it was), a
// nested tile at …/x/data then showed xbind's data/ to its backend, to its
// `setup` script and to its build as their own code.
//
// A tree of xbind's own — a checkpoint under .xbin/deploy, a sealed
// component's under .xbin/sealed — is named from its parent directory,
// which xbind made: its last component (a checkpoint's tree is extracted
// by a confined run, then moved into place) is opened without following
// it, and nothing above it is asked to be more than it was.
func (r *Runner) treeRoot(dir string) string {
	if r.Root != "" && dir != r.Root && within(dir, r.Root) && !within(dir, filepath.Join(r.Root, ".xbin")) {
		return r.Root
	}
	return filepath.Dir(dir)
}

// nestedBinds are the binds of the components nested in c's pinned code,
// each at its own path from its own primary's code (showCode), read-only:
// a checkpoint excludes them. The sandbox init makes their mount points
// inside the checkpoint without following a symlink, and fails the start on
// one in the way (06-security T18.3). The work tree shows its nested
// components itself: nothing to bind.
func (r *Runner) nestedBinds(c *registry.Component) ([]sandbox.Bind, error) {
	if c.CodeRoot == "" {
		return nil, nil
	}
	shown, err := r.showCode(c, nil)
	if err != nil {
		return nil, err
	}
	var binds []sandbox.Bind
	for _, s := range shown {
		binds = append(binds, r.treeBind(s.root, s.comp.Dir))
	}
	return binds, nil
}

// shownComp is a component a sandbox shows from its primary's code rather
// than through the tree around it.
type shownComp struct {
	comp *registry.Component
	root string // the host directory bound at comp.Dir
	tree string // its checkpoint's tree; "" = its work tree
}

// showCode lists the components a sandbox of c's pinned code binds at their
// own paths, ancestors first, each from its own primary's code: its work
// tree, or its pinned checkpoint (05-model §6). They are every component
// nested in c, since a checkpoint excludes them, and every component of
// modules (a Go build's go.work modules) whose primary is pinned; then, in
// both, what nests in a tree shown from a checkpoint. A work-tree component
// inside a work tree already shown needs no bind of its own.
func (r *Runner) showCode(c *registry.Component, modules map[string]bool) ([]shownComp, error) {
	fromCkpt := map[string]bool{c.Path: true} // what is shown so far: from a checkpoint?
	var out []shownComp
	for _, n := range r.components() {
		if n.Path == c.Path {
			continue
		}
		enc, under := nearestShown(fromCkpt, n.Path)
		if !under && !modules[n.Path] {
			continue
		}
		tree, root, err := r.primaryCode(n)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", n.Path, err)
		}
		switch {
		case under && !fromCkpt[enc] && tree == "":
			fromCkpt[n.Path] = false // in the enclosing work tree already
			continue
		case !under && tree == "":
			continue // a module on its work tree: the workspace shows it
		}
		fromCkpt[n.Path] = tree != ""
		out = append(out, shownComp{comp: n, root: root, tree: tree})
	}
	return out, nil
}

// nearestShown is the nearest ancestor of p that shown holds.
func nearestShown(shown map[string]bool, p string) (string, bool) {
	for q := path.Dir(p); q != "." && q != "/"; q = path.Dir(q) {
		if _, ok := shown[q]; ok {
			return q, true
		}
	}
	return "", false
}

// primaryCode is the code n's primary runs: its checkpoint's tree and
// materialized tree, or ("", n.Dir) for its work tree.
func (r *Runner) primaryCode(n *registry.Component) (tree, root string, err error) {
	code, err := r.codeFor(n.Path, r.primary(n.Path))
	switch {
	case err != nil:
		return "", "", err
	case code.WorkTree:
		return "", n.Dir, nil
	case !fullTree(code.Tree):
		return "", "", fmt.Errorf("%q is not a checkpoint tree", code.Tree)
	}
	root, err = r.materialize(n.Path, code.Tree)
	return code.Tree, root, err
}

// components is the registry's components, sorted by path; none without one.
func (r *Runner) components() []*registry.Component {
	if r.Reg == nil {
		return nil
	}
	return r.Reg.Components()
}
