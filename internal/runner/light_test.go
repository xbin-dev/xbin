package runner

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/cgroup"
	"github.com/xbin-dev/xbin/internal/gpu"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/util"
)

// setHostProcs stands a server with n processors in.
func setHostProcs(t *testing.T, n int) {
	t.Helper()
	was := hostProcs
	hostProcs = func() int { return n }
	t.Cleanup(func() { hostProcs = was })
}

// An ordinary backend gets no huge pages, and a Go one at most sixteen
// processors on a server with more. A VM, a container host and a tile with a
// GPU start as they always did, and a number that was set for the tile stays.
func TestLightBackends(t *testing.T) {
	node := filepath.Join(t.TempDir(), "nvidia0")
	if err := os.WriteFile(node, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	containers := func(r *Runner) { r.ContainerCaps = func(*registry.Component) bool { return true } }
	withGPU := func(r *Runner) {
		r.GPU = func(*registry.Component) []gpu.Device { return []gpu.Device{{UUID: "GPU-0", Node: node}} }
	}
	provider := func(r *Runner) { r.NetCaps = func(*registry.Component) bool { return true } }
	for _, tc := range []struct {
		name, manifest string
		procs          int
		wire           func(*Runner)
		env            []string
		light          bool
		told           string // GOMAXPROCS, "": not set
	}{
		{name: "go, 192 processors", manifest: `{"runtime":"go"}`, procs: 192, light: true, told: "16"},
		{name: "go, 17", manifest: `{"runtime":"go"}`, procs: 17, light: true, told: "16"},
		{name: "go, 16", manifest: `{"runtime":"go"}`, procs: 16, light: true},
		{name: "go, 2", manifest: `{"runtime":"go"}`, procs: 2, light: true},
		{name: "a network provider", manifest: `{"runtime":"go"}`, procs: 192, wire: provider, light: true, told: "16"},
		{name: "a number of its own", manifest: `{"runtime":"go"}`, procs: 192, env: []string{"GOMAXPROCS=3"}, light: true, told: "3"},
		{name: "node", manifest: `{"runtime":"node"}`, procs: 192, light: true},
		{name: "python", manifest: `{"runtime":"python"}`, procs: 192, light: true},
		{name: "a container host", manifest: `{"runtime":"go"}`, procs: 192, wire: containers},
		{name: "a GPU", manifest: `{"runtime":"go"}`, procs: 192, wire: withGPU},
		{name: "a VM", manifest: `{"runtime":"go","vm":true}`, procs: 192},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLaunchFixture(t)
			setHostProcs(t, tc.procs)
			r, c := f.runner(), f.comp(t, tc.manifest)
			if tc.wire != nil {
				tc.wire(r)
			}
			env := slices.Grow(lsEnv(tc.env...), 4)
			spec := r.launchSpec(c, f.bin(c), lsDir, env, sandbox.EgressPolicy{}, "")
			if spec.NoHugePages != tc.light {
				t.Errorf("NoHugePages %v, want %v", spec.NoHugePages, tc.light)
			}
			var told []string
			for _, e := range spec.Env {
				if v, ok := strings.CutPrefix(e, "GOMAXPROCS="); ok {
					told = append(told, v)
				}
			}
			if got := strings.Join(told, ","); got != tc.told {
				t.Errorf("GOMAXPROCS %q, want %q", got, tc.told)
			}
			if spare := env[len(env):cap(env)]; slices.ContainsFunc(spare, func(e string) bool { return e != "" }) {
				t.Errorf("the caller's env was written into: %q", spare)
			}
			if s := r.envSetupSpec(c, "/upper", "/work"); s.NoHugePages || slices.Contains(s.Env, "GOMAXPROCS=16") {
				t.Error("the tile's setup script runs as a small backend does; it may compile")
			}
		})
	}
}

// When memory runs out a person's instance is ended before the tile's own
// backend and everybody else's (sandbox.Spec.FirstToGo).
func TestPeoplesInstancesGoFirst(t *testing.T) {
	f := newLaunchFixture(t)
	r, c := f.runner(), f.comp(t, `{"runtime":"go"}`)
	r.PartitionEnv = func(*registry.Component, string, string) []string { return nil }
	for v, want := range map[*registry.Component]bool{c: false, partitionView(c, "user:alice", pkA): true} {
		if s := r.launchSpec(v, f.bin(c), lsDir, lsEnv(), sandbox.EgressPolicy{}, ""); s.FirstToGo != want {
			t.Errorf("partition %q: FirstToGo %v, want %v", v.Partition, s.FirstToGo, want)
		}
	}
}

// A Go backend is told what its version may use, where something holds it to a
// limit, and never by GOMEMLIMIT: that would reach a build whose SDK doesn't
// move the target.
func TestGoBackendIsToldItsMemoryLimit(t *testing.T) {
	const gib = 1 << 30
	for _, tc := range []struct {
		name, manifest string
		limit          int64
		noCgroups      bool
		primary        string // "": main
		told           string
	}{
		{name: "go", manifest: `{"runtime":"go"}`, limit: 2 * gib, told: "2147483648"},
		{name: "another primary", manifest: `{"runtime":"go"}`, limit: 1 * gib, primary: "prod", told: "1073741824"},
		{name: "no limit", manifest: `{"runtime":"go"}`},
		{name: "no cgroups", manifest: `{"runtime":"go"}`, limit: 2 * gib, noCgroups: true},
		{name: "node", manifest: `{"runtime":"node"}`, limit: 2 * gib},
		{name: "a VM", manifest: `{"runtime":"go","vm":true}`, limit: 2 * gib},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLaunchFixture(t)
			r, c := f.runner(), f.comp(t, tc.manifest)
			if !tc.noCgroups {
				r.cgOps = newFakeCgroup(cgroup.Limits{})
			}
			primary := cmp.Or(tc.primary, util.MainDeployment)
			r.Primary = func(string) string { return primary }
			r.LimitsFor = func(tile, dep string) cgroup.Limits {
				if tile != c.Path || dep != primary {
					t.Errorf("the limit of %s, deployment %s is asked for", tile, dep)
				}
				return cgroup.Limits{MemMax: tc.limit}
			}
			spec := r.launchSpec(c, f.bin(c), lsDir, lsEnv(), sandbox.EgressPolicy{}, "")
			var told []string
			for _, e := range spec.Env {
				if v, ok := strings.CutPrefix(e, "XBIN_MEMORY_LIMIT="); ok {
					told = append(told, v)
				}
				if strings.HasPrefix(e, "GOMEMLIMIT=") {
					t.Errorf("it starts with %s", e)
				}
			}
			if got := strings.Join(told, ","); got != tc.told {
				t.Errorf("XBIN_MEMORY_LIMIT %q, want %q", got, tc.told)
			}
		})
	}
}
