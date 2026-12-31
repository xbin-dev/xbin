package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// partBindsWS is a workspace whose tile apps/docs asks for user partitions,
// its scope declaring a shared sqlite (team), a "read" filesystem (conf) and
// a partitioned filesystem (files); partitioned says whether the registry's
// mode store answers it partitioned. It answers a runner on it, the tile,
// the canonical and partition directories of each resource, and all of their
// volumes, held.
func partBindsWS(t *testing.T, partitioned bool) (*Runner, *registry.Component, map[string]string, []*resenc.Held) {
	t.Helper()
	root := t.TempDir()
	for rel, body := range map[string]string{
		"apps/docs/scope.json": `{"resources":{"team":{"type":"sqlite","shared":true},
			"conf":{"type":"filesystem","shared":"read"},"files":{"type":"filesystem"}}}`,
		"apps/docs/xbin.json": `{"runtime":"go","partition":["user"]}`,
	} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	reg := &registry.Registry{Root: root, PartitionModes: func(a registry.PartitionAsk) registry.PartitionMode {
		if partitioned && a.Requested != nil {
			return registry.PartitionMode{State: registry.PartitionPartitioned, Recorded: *a.Requested}
		}
		return registry.PartitionMode{}
	}}
	if err := reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	c, ok := reg.Component("apps/docs")
	if !ok {
		t.Fatal("apps/docs isn't registered")
	}
	r := &Runner{Root: root, Reg: reg, states: map[string]*state{}}
	vs := giveVolumes(t, r)
	dirs := map[string]string{
		"team": vs.view("apps~docs", "team"), "conf": vs.view("apps~docs", "conf"), "files": vs.view("apps~docs", "files"),
		"files@part": vs.view(".partitions/apps~docs/main/"+pkA+"/fs", "files"), "conf@dev": vs.view(".deployments/apps~docs/dev/fs", "conf"),
	}
	var held []*resenc.Held
	for _, d := range dirs {
		h, err := vs.use(d, "the test", 0, false)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(h.Release)
		held = append(held, h)
	}
	return r, c, dirs, held
}

// covers PD-45 C7 S8 — TestSharedBindNeedsRegistryShared (plans/partitions/03
// §B.4): main's data is behind a path of a user partition only at its own
// canonical path and only where the runner's own reading of the registry
// says the resource is shared — never on the word of what it holds: a Shared
// entry for a partitioned resource, one whose source isn't the canonical
// path, or any on a scope the registry doesn't partition, is refused; a
// "read" resource is bound read-only even when the entry says read-write,
// whatever backs it; a partition's own volume passes the main-data guard; a
// deployment never gets a Shared entry.
func TestSharedBindNeedsRegistryShared(t *testing.T) {
	r, c, d, held := partBindsWS(t, true)
	alice := partitionView(c, "user:alice", pkA)
	env := []string{"XBIN_RES_TEAM=" + filepath.Join(d["team"], "team.sqlite"), "XBIN_RES_CONF=" + d["conf"], "XBIN_RES_FILES=" + d["files"],
		"XBIN_RES_KV=res:apps/docs/kv"}
	good := map[string]ResBind{
		d["team"]:  {Src: d["team"], Shared: true},
		d["conf"]:  {Src: d["conf"], Shared: true}, // RW asked: bound RO all the same
		d["files"]: {Src: d["files@part"]},
	}
	binds, err := r.dataBinds(alice, env, &VolumeHold{Binds: good, Held: held})
	if err != nil {
		t.Fatal(err)
	}
	// each is named from .xbin/resenc by its relative path (D257)
	resencDir := filepath.Join(r.Root, ".xbin", "resenc")
	want := map[string]sandbox.Bind{
		d["team"]:  sandbox.Beneath(resencDir, d["team"], d["team"], false),
		d["conf"]:  sandbox.Beneath(resencDir, d["conf"], d["conf"], true),
		d["files"]: sandbox.Beneath(resencDir, d["files@part"], d["files"], false),
	}
	if b := want[d["team"]]; b.Src != resencDir || b.Sub == "" {
		t.Fatalf("the fixture's shared view is not under %s: %+v", resencDir, b)
	}
	if len(binds) != len(want) {
		t.Fatalf("binds %+v", binds)
	}
	for _, b := range anyDevice(binds) {
		if w := want[b.Dst]; b != w {
			t.Errorf("bind %+v, want %+v", b, w)
		}
	}

	refused := func(name string, r *Runner, v *registry.Component, binds map[string]ResBind, why string) {
		t.Helper()
		if _, err := r.dataBinds(v, env, &VolumeHold{Binds: binds, Held: held}); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v, want a refusal naming %q", name, err, why)
		}
	}
	with := func(k string, rb ResBind) map[string]ResBind {
		m := map[string]ResBind{}
		for kk, v := range good {
			m[kk] = v
		}
		m[k] = rb
		return m
	}
	const notShared, notItsOwn = "isn't shared in its scope.json", "data that isn't its own"
	refused("a partitioned resource marked Shared", r, alice, with(d["files"], ResBind{Src: d["files"], Shared: true}), notShared)
	refused("a Shared entry off its canonical path", r, alice, with(d["team"], ResBind{Src: d["conf"], Shared: true}), notShared)
	refused("a relative Shared source", r, alice, with(d["team"], ResBind{Src: "team", Shared: true}), notShared)
	refused("main's data without Shared", r, alice, with(d["team"], ResBind{Src: d["team"]}), notItsOwn)
	refused("nothing behind its paths", r, alice, nil, "no data namespace for alice's resource XBIN_RES_")
	refused("a missing entry", r, alice, map[string]ResBind{d["team"]: good[d["team"]]}, "no data namespace for alice's resource XBIN_RES_")
	refused("no registry reading", &Runner{Root: r.Root, states: map[string]*state{}}, alice, good, notShared)
	refused("a volume it doesn't hold", r, alice, with(d["files"], ResBind{Src: filepath.Join(filepath.Dir(d["files@part"]), "other")}), "isn't held")
	dev := *c
	dev.Deployment = "dev"
	refused("a deployment's Shared entry", r, &dev, good, notShared)
	refused("main's own Shared entry", r, c, good, notShared)

	pr, pc, _, _ := partBindsWS(t, false)
	pr.Root = r.Root // (its scope.json is the same)
	if _, ok := pr.sharedResources(partitionView(pc, "user:alice", pkA))(d["team"]); ok {
		t.Error("a scope that the registry doesn't partition shares a resource")
	}

	// A "read" resource backed by a deployment's volume (a primary beyond
	// main) is read-only too.
	binds, err = r.dataBinds(alice, env, &VolumeHold{Binds: with(d["conf"], ResBind{Src: d["conf@dev"]}), Held: held})
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range binds {
		if b.Dst == d["conf"] && (!b.RO || b.Source() != d["conf@dev"]) {
			t.Errorf("conf from dev's volume: %+v", b)
		}
	}

	// The main-data guard: .partitions is not main's.
	for p, want := range map[string]bool{
		d["team"]: true, d["files@part"]: false, filepath.Join(r.Root, "data/resources-enc/.partitions/apps~docs"): false,
		filepath.Join(r.Root, "data/resources-enc/apps~docs"): true,
	} {
		if got := mainData(r.Root, p); got != want {
			t.Errorf("mainData(%s) = %v", p, got)
		}
	}
}
