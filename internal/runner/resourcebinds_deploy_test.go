package runner

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"

	"github.com/xbin-dev/xbin/internal/gpu"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/sbx"
)

// nsLayout is a workspace whose tile apps/counter has a filesystem resource
// (files) and a sqlite one (db) in main's data namespace, and the dev
// deployment's volumes for both, laid out as 08-data §3.1 has them.
type nsLayout struct {
	lsFixture
	mainFiles, mainDB string // main's canonical dirs: the XBIN_RES_* values (db's is its dir)
	devFiles, devDB   string // dev's volumes behind them
}

func newNSLayout(t *testing.T) nsLayout {
	t.Helper()
	f := newLaunchFixture(t)
	l := nsLayout{
		lsFixture: f,
		mainFiles: f.vs.view("apps~counter", "files"),
		mainDB:    f.vs.view("apps~counter", "db"),
		devFiles:  f.vs.view(".deployments/apps~counter/dev/fs", "files"),
		devDB:     f.vs.view(".deployments/apps~counter/dev/fs", "db"),
	}
	f.vs.up(l.devFiles, l.devDB)
	return l
}

// env is what the broker's EnvFor emits for either deployment: main's
// canonical values (08-data §5 item 1), plus kv and a blocked resource.
func (l nsLayout) env(extra ...string) []string {
	return lsEnv(append([]string{
		"XBIN_RES_FILES=" + l.mainFiles,
		"XBIN_RES_DB=" + filepath.Join(l.mainDB, "db.sqlite"),
	}, extra...)...)
}

// behind is what dev has behind the canonical directories.
func (l nsLayout) behind() map[string]ResBind {
	return map[string]ResBind{l.mainFiles: {Src: l.devFiles}, l.mainDB: {Src: l.devDB}}
}

// holding is a hold of every volume of the layout, and says that binds are
// behind the paths: so what is refused of it is refused for what it is.
func (l nsLayout) holding(t *testing.T, binds map[string]ResBind) *VolumeHold {
	h := &VolumeHold{Binds: binds}
	for _, dir := range []string{l.mainFiles, l.mainDB, l.devFiles, l.devDB} {
		held, err := l.vs.use(dir, "the test", 0, false)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(held.Release)
		h.Held = append(h.Held, held)
	}
	return h
}

// covers D127c D127j PO-2 T18 — what a deployment has behind its paths
// (07-runtime §10.4): main itself; dev its own volumes at the canonical paths,
// an Omit entry unbound; a missing entry, an entry in main's data namespace or
// overlapping the canonical path, a relative one and one that isn't held each
// refused; the read-only flag carried; only XBIN_RES_* values bound, never a
// run dir the env names under the workspace.
func TestResourceBindsBehind(t *testing.T) {
	l := newNSLayout(t)
	r, env := l.runner(), l.env()
	mainView, dev := l.view(t, "", `{"runtime":"go"}`), l.view(t, "dev", `{"runtime":"go"}`)

	t.Run("main: every path at itself", func(t *testing.T) {
		got, err := r.dataBinds(mainView, env, l.holding(t, map[string]ResBind{l.mainFiles: {Src: l.mainFiles}, l.mainDB: {Src: l.mainDB}}))
		if err != nil || len(got) != 2 {
			t.Fatalf("got %+v %v, want the two views", got, err)
		}
		for _, b := range got {
			if b.Source() != b.Dst || b.RO {
				t.Errorf("main's bind %+v isn't read-write at itself", b)
			}
		}
	})

	t.Run("dev: bound at the canonical paths from its own volumes", func(t *testing.T) {
		got, err := r.dataBinds(dev, env, l.holding(t, l.behind()))
		want := []sandbox.Bind{{Src: l.devFiles, Dst: l.mainFiles}, {Src: l.devDB, Dst: l.mainDB}}
		if err != nil || !reflect.DeepEqual(flat(got), want) {
			t.Fatalf("got %+v %v, want %+v", got, err, want)
		}
		for _, b := range got {
			if b.Sub == "" { // from .xbin/resenc, without a link followed (D257)
				t.Errorf("%+v is bound by its whole path", b)
			}
		}
	})

	t.Run("dev: an Omit entry binds nothing", func(t *testing.T) {
		m := l.behind()
		m[l.mainDB] = ResBind{Omit: true}
		got, err := r.dataBinds(dev, env, l.holding(t, m))
		if want := []sandbox.Bind{{Src: l.devFiles, Dst: l.mainFiles}}; err != nil || !reflect.DeepEqual(flat(got), want) {
			t.Fatalf("got %+v %v, want %+v", got, err, want)
		}
	})

	t.Run("dev: the read-only flag is carried", func(t *testing.T) {
		m := l.behind()
		m[l.mainFiles] = ResBind{Src: l.devFiles, RO: true}
		got, err := r.dataBinds(dev, env, l.holding(t, m))
		if err != nil || len(got) == 0 || !got[0].RO {
			t.Fatalf("got %+v %v, want the files bind read-only", got, err)
		}
	})

	t.Run("dev: the run dir under the workspace is never bound from the env", func(t *testing.T) {
		run := filepath.Join(l.root, ".xbin/run/apps~counter-0badc0de")
		if err := os.MkdirAll(run, 0o755); err != nil {
			t.Fatal(err)
		}
		e := append(l.env(), "XBIN_SOCKET="+run+"/g1.sock", "XBIN_GATEWAY="+filepath.Dir(run)+"/gateway.sock")
		got, err := r.dataBinds(dev, e, l.holding(t, l.behind()))
		if err != nil || len(got) != 2 {
			t.Fatalf("got %+v %v, want the two resource binds alone", got, err)
		}
	})

	const (
		notItsOwn = "XBIN_RES_DB would bind data that isn't its own"
		notHeld   = "isn't held: refused"
	)
	link := filepath.Join(l.root, ".xbin/resenc/.deployments/apps~counter/dev/fs/link")
	if err := os.Symlink(l.devDB, link); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		src  string // what is said to be behind the database's path
		want string
	}{
		{"main's own view", l.mainDB, notItsOwn},
		{"another of main's views", l.mainFiles, notItsOwn},
		{"main's ciphertext", filepath.Join(l.root, "data/resources-enc/apps~counter/db"), notItsOwn},
		{"main's plaintext", filepath.Join(l.root, "data/resources/apps~counter"), notItsOwn},
		{"the canonical dir's parent", filepath.Join(l.root, ".xbin/resenc"), notItsOwn},
		{"a relative path", "dev/fs/db", notItsOwn},
		{"a folder elsewhere", t.TempDir(), notItsOwn},
		{"a volume it doesn't hold", filepath.Join(l.root, ".xbin/resenc/.deployments/apps~counter/dev/fs/none"), notHeld},
		{"a link to its volume", link, notHeld},
	} {
		t.Run("dev refused: "+tc.name, func(t *testing.T) {
			m := l.behind()
			m[l.mainDB] = ResBind{Src: tc.src}
			got, err := r.dataBinds(dev, env, l.holding(t, m))
			if err == nil || !strings.Contains(err.Error(), tc.want) || isNotHad(err) || got != nil {
				t.Fatalf("got %+v %v, want an error with %q", got, err, tc.want)
			}
		})
	}
	t.Run("dev refused: a path that nothing is held for", func(t *testing.T) {
		m := l.behind()
		delete(m, l.mainDB)
		got, err := r.dataBinds(dev, env, l.holding(t, m))
		// what the env was made from changed since: the next start has it right
		if !isNotHad(err) || !strings.Contains(err.Error(), "XBIN_RES_DB") || got != nil {
			t.Fatalf("got %+v %v, want a start that is tried again, naming the variable", got, err)
		}
	})
	t.Run("dev refused: an entry overlapping a canonical dir elsewhere", func(t *testing.T) {
		canon := filepath.Join(l.root, "res/files")
		e := lsEnv("XBIN_RES_FILES=" + canon)
		for _, src := range []string{canon, filepath.Dir(canon)} {
			if _, err := r.dataBinds(dev, e, l.holding(t, map[string]ResBind{canon: {Src: src}})); err == nil {
				t.Errorf("Src %s over the canonical %s was bound", src, canon)
			}
		}
	})
}

// A tile without a scope of its own has the workspace's resources, which
// aren't split by deployment: its primary's, whatever that is called, and
// main's, never another deployment's.
func TestWorkspaceResourceBinds(t *testing.T) {
	r := &Runner{Root: t.TempDir(), states: map[string]*state{}}
	vs := giveVolumes(t, r)
	files := vs.view("workspace", "files")
	env := []string{"XBIN_RES_FILES=" + files}
	for _, tc := range []struct {
		name, primary, dep string // dep: the deployment its view names; "" is the primary
		binds              bool
	}{
		{"main, the primary", "main", "", true},
		{"dev, the primary", "dev", "", true},
		{"dev, beside it", "main", "dev", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r.Primary = func(string) string { return tc.primary }
			c := &registry.Component{Path: "apps/x", Deployment: tc.dep}
			got, err := r.dataBinds(c, env, had(r, c, env))
			if ok := err == nil && len(got) == 1 && got[0].Source() == files && got[0].Dst == files; ok != tc.binds {
				t.Errorf("%+v %v; bound: want %v", got, err, tc.binds)
			}
		})
	}
}

// nsRunner is an isolated runner over l whose primary is main and whose
// deployment dev has what behind answers behind its paths (nil: what a wrong
// answer gives, the paths themselves).
func (l nsLayout) nsRunner(behind func() map[string]ResBind) *Runner {
	r := l.runner()
	r.Primary = func(string) string { return "main" }
	r.EnvFor = func(*registry.Component, string) []string { return l.env() }
	l.vs.mu.Lock()
	defer l.vs.mu.Unlock()
	l.vs.behind = func(v *registry.Component, dep string) map[string]ResBind {
		if dep == "main" {
			return nil
		}
		return behind()
	}
	return r
}

func (l nsLayout) view(t *testing.T, dep, manifest string) *registry.Component {
	c := l.comp(t, manifest)
	c.Deployment = dep
	return c
}

// covers D127c D127i T18 SC-DATA — a non-primary deployment's data dirs are bound
// at the primary's paths (Src ≠ Dst): its XBIN_RES_* values are main's, and
// no bind of its launch spec has a Src in main's data namespace (08-data §5
// item 3); main's spec is today's, whatever hooks are wired. A dev start that
// has nothing of its own, or main's data, behind a path fails before anything
// launches, and its spec binds none of it.
func TestNonPrimaryResourceBindsNeverPrimary(t *testing.T) {
	l := newNSLayout(t)
	env := l.env()
	r := l.nsRunner(l.behind)

	mainView := l.comp(t, `{"runtime":"go"}`)
	mainSpec := r.launchSpec(mainView, l.bin(mainView), lsDir, env, sandbox.EgressPolicy{}, "")
	if zero := l.runner().launchSpec(mainView, l.bin(mainView), lsDir, env, sandbox.EgressPolicy{}, ""); !reflect.DeepEqual(mainSpec, zero) {
		t.Errorf("main's spec with the hooks wired differs from today's:\n%s\n%s", specJSON(t, mainSpec), specJSON(t, zero))
	}
	if !containsBind(mainSpec.Binds, sandbox.Bind{Src: l.mainFiles, Dst: l.mainFiles}) {
		t.Errorf("main's files aren't bound at themselves: %s", specJSON(t, mainSpec))
	}

	devView := l.view(t, "dev", `{"runtime":"go"}`)
	devSpec := r.launchSpec(devView, l.bin(devView), lsDir, env, sandbox.EgressPolicy{}, "")
	if !reflect.DeepEqual(resEnv(devSpec.Env), resEnv(mainSpec.Env)) || len(resEnv(devSpec.Env)) != 3 {
		t.Errorf("XBIN_RES_* differ: dev %q, main %q", resEnv(devSpec.Env), resEnv(mainSpec.Env))
	}
	for _, want := range []sandbox.Bind{{Src: l.devFiles, Dst: l.mainFiles}, {Src: l.devDB, Dst: l.mainDB}} {
		if !containsBind(devSpec.Binds, want) {
			t.Errorf("dev's spec lacks %+v: %s", want, specJSON(t, devSpec))
		}
	}
	for _, b := range devSpec.Binds {
		if !b.Mask && mainData(l.root, b.Source()) {
			t.Errorf("dev's spec binds main's data: %+v", b)
		}
	}

	for name, behind := range map[string]func() map[string]ResBind{
		"nothing of its own": func() map[string]ResBind { return nil },
		"another of main's volumes": func() map[string]ResBind {
			m := l.behind()
			m[l.mainFiles] = ResBind{Src: l.mainDB}
			return m
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := l.nsRunner(behind)
			cmd, h, err := r.sandboxCmd(devView, l.bin(devView), lsDir, lsDir+"/g1.sock", env, sandbox.EgressPolicy{}, "", had(r, devView, env))
			if err == nil || cmd != nil || h != nil {
				t.Fatalf("dev started with %s: %v", name, err)
			}
			spec := r.launchSpec(devView, l.bin(devView), lsDir, env, sandbox.EgressPolicy{}, "")
			for _, b := range spec.Binds {
				if within(b.Dst, filepath.Join(l.root, ".xbin/resenc")) || mainData(l.root, b.Source()) {
					t.Errorf("a refused spec binds %+v", b)
				}
			}
		})
	}
}

// A view is bound by its path, and named by its device as well: were it gone by
// then, the sandbox would find the bare folder on the disk there, and doesn't
// start (sandbox.Bind.Dev; TestAViewThatWentIsNotBound). Nothing else has one.
func TestAViewIsBoundByItsDevice(t *testing.T) {
	l := newNSLayout(t)
	r, views := l.nsRunner(l.behind), 0
	for _, dep := range []string{"", "dev"} {
		v := l.view(t, dep, `{"runtime":"go"}`)
		for _, b := range r.launchSpec(v, l.bin(v), lsDir, l.env(), sandbox.EgressPolicy{}, "").Binds {
			want := uint64(0)
			if within(b.Source(), filepath.Join(l.root, ".xbin/resenc")) {
				fi, err := os.Stat(b.Source())
				if err != nil {
					t.Fatal(err)
				}
				want = fi.Sys().(*syscall.Stat_t).Dev
				views++
			}
			if b.Dev != want {
				t.Errorf("deployment %q: %+v is to be on device %d, want %d", dep, b, b.Dev, want)
			}
		}
	}
	if views != 4 {
		t.Errorf("%d views are bound, want two for each", views)
	}
}

// covers T18 D127c — a VM backend of a non-primary deployment gets its data the
// same way: the launch spec a VM sandbox is made from binds dev's volumes at
// the canonical paths, and VM exports hand the guest each bind by its
// destination (internal/vm), so the guest sees dev's data where main's
// would be, and none of main's. The data check comes before the VM gate: a
// VM start whose data can't be bound fails before any VM is reserved.
func TestVMBackendNamespaceBinds(t *testing.T) {
	l := newNSLayout(t)
	env := l.env()
	r := l.nsRunner(l.behind)
	v := l.view(t, "dev", `{"runtime":"go","vm":true}`)
	if !r.wantsVM(v) {
		t.Fatal("the view doesn't want a VM")
	}
	spec := r.launchSpec(v, l.bin(v), lsDir, env, sandbox.EgressPolicy{}, "")
	var data []sandbox.Bind
	for _, b := range flat(spec.Binds) {
		if mainData(l.root, b.Src) {
			t.Errorf("the VM spec binds main's data: %+v", b)
		}
		if within(b.Dst, filepath.Join(l.root, ".xbin/resenc")) {
			data = append(data, b)
		}
	}
	if want := []sandbox.Bind{{Src: l.devFiles, Dst: l.mainFiles}, {Src: l.devDB, Dst: l.mainDB}}; !reflect.DeepEqual(data, want) {
		t.Errorf("the VM spec's data binds %+v, want %+v", data, want)
	}

	// with its data bound, the start reaches the VM gate (no manager here)
	_, _, err := r.sandboxCmd(v, l.bin(v), lsDir, lsDir+"/g1.sock", env, sandbox.EgressPolicy{}, "", had(r, v, env))
	if !errors.Is(err, sbx.ErrRefused) {
		t.Errorf("a VM start with its data mapped: %v, want the VM gate's refusal", err)
	}
	// without, it stops at the data check, before the VM gate
	_, _, err = r.sandboxCmd(v, l.bin(v), lsDir, lsDir+"/g1.sock", env, sandbox.EgressPolicy{}, "", &VolumeHold{})
	if err == nil || errors.Is(err, sbx.ErrRefused) || !strings.Contains(err.Error(), "no data namespace for dev's resource XBIN_RES_") {
		t.Errorf("a VM start with unmapped data: %v, want the data refusal", err)
	}
}

// covers D127o T18 PO-11 — whatever the spawn-time hooks answer, a non-primary
// generation's launch spec never takes the primary-only wiring (07-runtime
// §10.4): no provider roster, no lan-ingress legs, no host network (the
// host-sharing tile), no splice and no ingress plumbing; the relay under
// its egress policy, capability grants and GPUs stay the hooks' answers.
// The primary's spec keeps all of today's wiring.
func TestNonPrimaryLaunchWiring(t *testing.T) {
	f := newLaunchFixture(t)
	yes := func(*registry.Component) bool { return true }
	wired := func(host bool) *Runner {
		r := f.runner()
		r.NetRoster = func(*registry.Component) []sandbox.NetClient {
			return []sandbox.NetClient{{Name: "apps/client", Addr: "10.42.0.1/30"}}
		}
		r.NetLinks = func(*registry.Component) []sandbox.NetLink {
			return []sandbox.NetLink{{Provider: "apps/lan", Slot: "lan", Addr: "10.43.0.2/30"}}
		}
		r.NetHost = func(*registry.Component) bool { return host }
		r.NetTarget = func(*registry.Component) (string, string, string, bool) {
			return "apps/prov", "10.44.0.2/30", "10.44.0.1", true
		}
		r.IngressNet, r.NetCaps, r.ContainerCaps = yes, yes, yes
		r.GPU = func(*registry.Component) []gpu.Device { return nil }
		r.Primary = func(string) string { return "main" }
		return r
	}
	relay := egress(t, "net:internet")
	primary, dev := f.comp(t, `{"runtime":"go"}`), f.comp(t, `{"runtime":"go"}`)
	dev.Deployment = "dev"

	cases := []struct {
		name string
		host bool
		v    *registry.Component
		pol  sandbox.EgressPolicy
		net  string // spec.Net
		hn   bool   // spec.HostNet
		legs bool   // roster and lan-ingress legs
	}{
		{"primary, host-sharing tile", true, primary, sandbox.EgressPolicy{}, "", true, true},
		{"primary, spliced to a provider", false, primary, sandbox.EgressPolicy{}, "splice", false, true},
		{"dev, host-sharing tile, no egress", true, dev, sandbox.EgressPolicy{}, "", false, false},
		{"dev, host-sharing tile, relay egress", true, dev, relay, "relay", false, false},
		{"dev, provider splice, no egress", false, dev, sandbox.EgressPolicy{}, "", false, false},
		{"dev, relay egress", false, dev, relay, "relay", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := wired(tc.host).launchSpec(tc.v, f.bin(tc.v), lsDir, lsEnv(), tc.pol, "")
			if spec.Net != tc.net || spec.HostNet != tc.hn {
				t.Errorf("net %q hostnet %v, want %q %v", spec.Net, spec.HostNet, tc.net, tc.hn)
			}
			if legs := len(spec.NetClients) > 0 || len(spec.NetLinks) > 0; legs != tc.legs {
				t.Errorf("roster %v legs %v, want present=%v", spec.NetClients, spec.NetLinks, tc.legs)
			}
			if tc.v.Deployment != "" && (spec.NetAddr != "" || spec.NetGw != "") {
				t.Errorf("dev spliced: %q %q", spec.NetAddr, spec.NetGw)
			}
			if !spec.NetAdmin || !spec.Containers {
				t.Errorf("the capability hooks' answers were dropped: net-admin %v containers %v", spec.NetAdmin, spec.Containers)
			}
		})
	}
}

// resEnv is env's XBIN_RES_* entries.
func resEnv(env []string) []string {
	var out []string
	for _, e := range env {
		if strings.HasPrefix(e, "XBIN_RES_") {
			out = append(out, e)
		}
	}
	return out
}
