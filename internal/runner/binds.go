package runner

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/util"
)

func within(p, root string) bool {
	return p == root || strings.HasPrefix(p, strings.TrimRight(root, "/")+"/")
}

func pathExists(p string) bool { _, err := os.Stat(p); return err == nil }

// dataBinds are the binds of the file resources of a generation spawning from
// view c, whose env is env: one for each folder that the env names in an
// XBIN_RES_* variable, from the volume that hold has behind it (VolumeHold),
// and nothing else of the env. The values are the same in every deployment and
// for every person (D127j): a filesystem's is the folder itself, a sqlite
// resource's the file <name>.sqlite in it. Behind main's folders is main's own
// data, each at itself; behind another deployment's, or a person's, a volume
// of their own.
//
// The folder is what is bound, from .xbin/resenc and without following a link
// (sandbox.Beneath): a fresh database, and sqlite's -wal and -shm beside it,
// land in the resource, and whatever a backend made of the file's name is its
// own, inside its own resource. The disk isn't asked what a path is.
//
// What it refuses fails the start:
//   - Only XBIN_RES_* count. The run directory and the gateway socket are the
//     launch spec's own binds. This once bound the directory of EVERY path
//     under the workspace an env variable held, and where xbind's run
//     directory is under the workspace (runDirFor's fallback) XBIN_GATEWAY made
//     that the whole run directory, read-write in every backend (D257).
//   - A path that hold has nothing for. Whatever the env was made from can
//     have changed since the volumes were taken: a volume that is bound and
//     not held is taken from under the backend.
//   - Main's data, but for who has it: main itself (mainsOwn), and a person
//     for what their scope shares, by the registry's word (sharedResources).
//     Nobody else gets it, whatever hold says (06-security C7, T18).
//
// A blocked edge (ResBind.Omit) binds nothing and its variable stays: its path
// is absent in the sandbox. Values that aren't paths (kv, blob, bus) and paths
// outside the workspace are skipped.
func (r *Runner) dataBinds(c *registry.Component, env []string, hold *VolumeHold) ([]sandbox.Bind, error) {
	base := filepath.Join(r.Root, ".xbin", "resenc")
	who, shared := holder(c, r.viewDeployment(c)), r.sharedResources(c)
	seen := map[string]bool{}
	var binds []sandbox.Bind
	for _, e := range env {
		k, v, ok := r.resPath(e)
		if !ok {
			continue
		}
		dir, b, ok := hold.behind(filepath.Clean(v))
		switch {
		case !ok:
			whose := cmp.Or(strings.TrimPrefix(c.Partition, "user:"), r.viewDeployment(c))
			return nil, notHad{fmt.Errorf("component %s is held: no data namespace for %s's resource %s (its resources may have changed as it started)", c.Path, whose, k)}
		case seen[dir] || b.Omit:
			seen[dir] = true
			continue
		}
		seen[dir] = true
		src := filepath.Clean(b.Src)
		mode, isShared := shared(dir)
		switch {
		case b.Shared && !(isShared && src == dir):
			return nil, fmt.Errorf("%s's resource %s isn't shared in its scope.json: refused", who, k)
		case src == dir && !b.Shared && !r.mainsOwn(c, dir), src != dir && (mainData(r.Root, src) || !within(src, base)):
			return nil, fmt.Errorf("%s's resource %s would bind data that isn't its own (%s): refused", who, k, src)
		case hold.at(src) == nil:
			return nil, fmt.Errorf("%s's resource %s: its volume at %s isn't held: refused", who, k, src)
		}
		bind := sandbox.Beneath(base, src, dir, b.RO || isShared && mode == registry.SharedRead)
		bind.Dev = hold.at(src).Device() // the view that hold has, not the bare folder if it is gone by then
		binds = append(binds, bind)
	}
	return binds, nil
}

// resPath is the variable and the path of an env entry that names a file
// resource of the workspace.
func (r *Runner) resPath(e string) (k, v string, ok bool) {
	k, v, ok = strings.Cut(e, "=")
	return k, v, ok && strings.HasPrefix(k, "XBIN_RES_") && strings.HasPrefix(v, "/") && within(v, r.Root)
}

// namesFiles reports whether a version of view c will have files, by what it
// declares. No disk is looked at and no volume.
func (r *Runner) namesFiles(c *registry.Component) bool {
	return slices.ContainsFunc(r.genEnv(c, r.viewDeployment(c)), func(e string) bool { _, _, ok := r.resPath(e); return ok })
}

// behind is what h has for v, a file resource's value, and the folder it is
// bound at: v itself, or the folder of the sqlite file it names.
func (h *VolumeHold) behind(v string) (dir string, b ResBind, ok bool) {
	if h == nil {
		return "", b, false
	}
	if b, ok = h.Binds[v]; ok {
		return v, b, true
	}
	if dir = filepath.Dir(v); filepath.Base(v) != filepath.Base(dir)+".sqlite" {
		return "", b, false
	}
	b, ok = h.Binds[dir]
	return dir, b, ok
}

// mainsOwn reports whether the folder dir is main's data and of the kind that
// view c has at its own path: main's of a resource of its own scope. A tile
// that has no scope has the workspace's, and those are its primary's, whatever
// that is called (they aren't split by deployment).
func (r *Runner) mainsOwn(c *registry.Component, dir string) bool {
	if c.Partition != "" || r.viewDeployment(c) != util.MainDeployment && (c.Scope != "" || c.Deployment != "") {
		return false
	}
	return filepath.Dir(dir) == filepath.Join(r.Root, ".xbin", "resenc", util.ScopeKey(c.Scope))
}

// sharedLookup answers the share mode the registry gives the resource whose
// canonical directory is canon; ok false when it isn't a shared resource of
// a partitioned scope.
type sharedLookup func(canon string) (mode registry.SharedMode, ok bool)

// sharedResources is the runner's own reading of which file resources of
// c's scope a person's partition shares with others (plans/partitions/03
// §B.4): none for any other view, nor unless the registry says the scope is
// partitioned (Registry.PartitionedScope), then each filesystem or sqlite
// resource the scope declares "shared": true or "read", by its canonical
// directory (main's mount, resenc.MountPath). A "read" one is bound read-only,
// whatever backs it. It never reads the env or asks the broker.
func (r *Runner) sharedResources(c *registry.Component) sharedLookup {
	out := map[string]registry.SharedMode{}
	if r.Reg != nil && c.Scope != "" && c.Partition != "" {
		if _, ok := r.Reg.PartitionedScope(c.Scope); ok {
			if sm, _ := r.Reg.Scope(c.Scope); sm != nil {
				for name, res := range sm.Resources {
					if (res.Shared == registry.SharedAll || res.Shared == registry.SharedRead) &&
						(res.Type == "filesystem" || res.Type == "sqlite") {
						out[resenc.MountPath(r.Root, util.ScopeKey(c.Scope), name)] = res.Shared
					}
				}
			}
		}
	}
	return func(canon string) (registry.SharedMode, bool) {
		m, ok := out[filepath.Clean(canon)]
		return m, ok
	}
}

// mainData reports whether host path p lies in main's data namespace: the
// resource mounts under .xbin/resenc, the ciphertext under
// data/resources-enc and the plaintext under data/resources, each without
// its .deployments and .partitions trees, names no ScopeKey produces
// (08-data §3.1; plans/partitions/03 §B.3).
func mainData(root, p string) bool {
	for _, base := range []string{".xbin/resenc", "data/resources-enc", "data/resources"} {
		b := filepath.Join(root, filepath.FromSlash(base))
		if within(p, b) && !within(p, filepath.Join(b, ".deployments")) && !within(p, filepath.Join(b, ".partitions")) {
			return true
		}
	}
	return false
}
