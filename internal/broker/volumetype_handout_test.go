package broker

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/util"
)

// The record of what a volume is (volumetype.go) must say "a backend's"
// before any backend is given a bind on it — at every place a bind is handed
// out, whether the volume was mounted just now or long before (as a blob, by
// a blob request). Fix round of the 2026-11-27 sweep, F2.

// redeclare rewrites a scope.json's declaration of name to typ and rescans,
// without a provision: a backend start can come before it.
func redeclare(t *testing.T, b *Broker, scopeFile, name, typ string) {
	t.Helper()
	raw, err := os.ReadFile(scopeFile)
	if err != nil {
		t.Fatal(err)
	}
	var from string
	for _, old := range []string{"filesystem", "sqlite", "blob"} {
		if s := `"` + name + `":{"type":"` + old + `"`; strings.Contains(string(raw), s) {
			from = s
		}
	}
	if from == "" {
		t.Fatalf("fixture: %s isn't declared in %s", name, raw)
	}
	if err := os.WriteFile(scopeFile, []byte(strings.Replace(string(raw), from, `"`+name+`":{"type":"`+typ+`"`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
}

// covers F2 (sweep 2026-11-27 fix round) — the reviewer's probe: a volume
// beyond main mounted as a blob, then used as a filesystem resource with it
// still mounted (ensureVolume's fast path), is recorded as the backend's —
// a deployment's (.deployments/…/fs) and a person's partition's
// (.partitions/…/fs) alike.
func TestEnsureVolumeRecordsWhenMounted(t *testing.T) {
	b, _ := newNSBroker(t)
	nsFakeVolumes(t, b)
	dev, err := b.resKeys(resTarget{Scope: fxCalendar, Name: "devpics"}, "dev")
	if err != nil {
		t.Fatal(err)
	}
	part, err := b.resKeysIn(resTarget{Scope: fxCalendar, Name: "pics"}, util.MainDeployment, util.PartitionKey("alice", "uid-alice"))
	if err != nil {
		t.Fatal(err)
	}
	for name, k := range map[string]resKeys{"deployment": dev, "partition": part} {
		if !b.ensureVolume(k, fxCalendar, "blob") || b.volumeType(k) != "blob" {
			t.Fatalf("%s: the first mount, as a blob: recorded %q", name, b.volumeType(k))
		}
		if !b.ensureVolume(k, fxCalendar, "filesystem") {
			t.Fatalf("%s: the mounted volume, as a filesystem resource: not ready", name)
		}
		if got := b.volumeType(k); got != "filesystem" {
			t.Errorf("%s volume %s: recorded %q after it was ensured as a filesystem resource while mounted, want filesystem", name, k.DirKey, got)
		}
	}
}

// covers F2 (sweep 2026-11-27 fix round) — every hand-out of a volume to a
// backend records its type first, mounted long before or just now: a start of
// main, of a deployment, of a person's partition, and of a tile sandbox. Each
// case mounts the volume as a blob first (a blob request), re-declares it a
// filesystem resource without a provision, hands it out, and then — declared a
// blob again — the blob plane refuses it. The env and the questions hand
// nothing out, and record nothing.
func TestHandOutRecordsTheType(t *testing.T) {
	t.Run("plain scope", func(t *testing.T) {
		fx := newBlobFx(t)
		k := fx.keys(t, "pics")
		if got := fx.b.volumeType(k); got != "blob" {
			t.Fatalf("fixture: pics recorded %q", got)
		}
		redeclare(t, fx.b, filepath.Join(fx.root, "apps", "calendar", "scope.json"), "pics", "filesystem")
		cal, _ := fx.b.Reg.Component(fxCalendar)
		env, _ := fx.b.DeploymentEnv(cal, util.MainDeployment)
		if !strings.Contains(strings.Join(env, "\n"), "XBIN_RES_PICS="+fx.mount(t, "pics")) {
			t.Fatalf("fixture: main's env doesn't name pics' directory: %v", env)
		}
		if got := fx.b.volumeType(k); got != "blob" {
			t.Errorf("the env alone recorded pics as %q", got)
		}
		h := startOf(t, fx.b, fxCalendar, cal, "", "")
		defer h.Release()
		if h.Binds[fx.mount(t, "pics")].Src != fx.mount(t, "pics") {
			t.Fatalf("fixture: main's start doesn't have pics: %v", h.Binds)
		}
		if got := fx.b.volumeType(k); got != "filesystem" {
			t.Errorf("main started with pics as a filesystem resource; recorded %q", got)
		}
		fx.retype(t, "pics", "blob")
		if code, body := fx.call(t, "GET", "res:apps/calendar/pics/", ""); code != http.StatusConflict {
			t.Errorf("declared a blob again: %d %s", code, body)
		}
	})
	t.Run("tile sandbox", func(t *testing.T) {
		fx := newBlobFx(t)
		redeclare(t, fx.b, filepath.Join(fx.root, "apps", "calendar", "scope.json"), "pics", "filesystem")
		m, err := fx.b.ResourceMount(fxCalendar, "res:apps/calendar/pics")
		if err != nil || m.Src != fx.mount(t, "pics") {
			t.Fatalf("ResourceMount: %+v %v", m, err)
		}
		if got := fx.b.volumeType(fx.keys(t, "pics")); got != "blob" {
			t.Errorf("the question alone recorded pics as %q", got)
		}
		held, err := fx.b.HoldResourceMount(fxCalendar, "res:apps/calendar/pics", "sandbox s1", 0)
		if err != nil || held.Dir != m.Src {
			t.Fatalf("HoldResourceMount: %+v %v", held, err)
		}
		defer held.Release()
		if got := fx.b.volumeType(fx.keys(t, "pics")); got != "filesystem" {
			t.Errorf("a tile sandbox was handed pics as a filesystem resource; recorded %q", got)
		}
	})
	t.Run("deployment", func(t *testing.T) {
		b, f := newNSBroker(t)
		nsFakeVolumes(t, b)
		f.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: "", "dev": nsCheckpoint(t, calDevScope)})
		if w := zeroDataCall(t, b.apiBlobPut, "PUT", "res:apps/calendar/devpics/a.png", "png", calDev); w.Code != 200 {
			t.Fatalf("dev's blob PUT: %d %s", w.Code, w.Body)
		}
		k, _ := b.resKeys(resTarget{Scope: fxCalendar, Name: "devpics"}, "dev")
		first, _ := b.resKeys(resTarget{Scope: fxCalendar, Name: "devonly"}, "dev")
		cp := nsCheckpoint(t, strings.Replace(calDevScope, `"devpics":{"type":"blob"}`, `"devpics":{"type":"filesystem"}`, 1))
		f.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: "", "dev": cp})
		cal, _ := b.Reg.Component(fxCalendar)
		v, err := b.Reg.View(cal, registry.ViewCode{Deployment: "dev", Tree: "tree-" + filepath.Base(cp), Root: cp})
		if err != nil {
			t.Fatal(err)
		}
		h := startOf(t, b, fxCalendar, v, "dev", "")
		defer h.Release()
		if _, ok := h.Binds[b.fsResPath(fxCalendar, "devpics", false)]; !ok {
			t.Fatalf("fixture: dev's start doesn't bind devpics: %v", h.Binds)
		}
		if got := b.volumeType(k); got != "filesystem" {
			t.Errorf("already mounted: dev started with devpics as a filesystem resource; recorded %q", got)
		}
		if got := b.volumeType(first); got != "filesystem" {
			t.Errorf("first mount: dev's devonly recorded %q", got)
		}
	})
	t.Run("partition", func(t *testing.T) {
		w := partFx(t)
		b := w.b
		nsFakeVolumes(t, b)
		if r := zeroDataCall(t, b.apiBlobPut, "PUT", "res:apps/docs/box/a.txt", "alice's", aliceDocs); r.Code != 200 {
			t.Fatalf("alice's blob PUT: %d %s", r.Code, r.Body)
		}
		pkey := util.PartitionKey("alice", "uid-alice")
		k, _ := b.resKeysIn(resTarget{Scope: "apps/docs", Name: "box"}, util.MainDeployment, pkey)
		first, _ := b.resKeysIn(resTarget{Scope: "apps/docs", Name: "files"}, util.MainDeployment, pkey)
		if got := b.volumeType(k); got != "blob" {
			t.Fatalf("fixture: alice's box recorded %q", got)
		}
		redeclare(t, b, filepath.Join(b.Reg.Root, "apps", "docs", "scope.json"), "box", "filesystem")
		c, _ := b.Reg.Component("apps/docs")
		h := startOf(t, b, "apps/docs", c, "", "user:alice")
		defer h.Release()
		if rb, ok := h.Binds[b.fsResPath("apps/docs", "box", false)]; !ok || rb.Src != b.resMount(k, false) {
			t.Fatalf("fixture: alice's start doesn't bind her box: %v", h.Binds)
		}
		if got := b.volumeType(k); got != "filesystem" {
			t.Errorf("already mounted: alice started with her box as a filesystem resource; recorded %q", got)
		}
		if got := b.volumeType(first); got != "filesystem" {
			t.Errorf("first mount: alice's files recorded %q", got)
		}
		redeclare(t, b, filepath.Join(b.Reg.Root, "apps", "docs", "scope.json"), "box", "blob")
		if r := zeroDataCall(t, b.apiBlobGet, "GET", "res:apps/docs/box/a.txt", "", aliceDocs); r.Code != http.StatusConflict {
			t.Errorf("alice's box declared a blob again: %d %s", r.Code, r.Body)
		}
	})
}
