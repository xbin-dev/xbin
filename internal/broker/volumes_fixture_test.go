package broker

// volumes_fixture_test.go: volumes as a test needs them. fakeVolumes puts
// plain folders in the place of gocryptfs, realGocryptfs the real one, and
// nothing is mounted until somebody uses it: a start (startOf), or useMain.

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/runner"
)

// useMain has every volume that main's namespaces declare used once, as its
// resource is declared: made, recorded and mounted, as what a tile that ran a
// moment ago leaves. For tests that look into a view, or put something there.
func useMain(t *testing.T, b *Broker) {
	t.Helper()
	b.eachMainVolume(func(scope, typ string, k resKeys) { usedAs(t, b, k, scope, typ) })
}

// usedAs has k's volume, of scope, used once as a resource of type typ: made,
// recorded and mounted, as what a backend or a request leaves.
func usedAs(t *testing.T, b *Broker, k resKeys, scope, typ string) {
	t.Helper()
	h, err := b.resenc.Use(resenc.Volume{Label: k.FSLabel, ScopeKey: k.DirKey, Name: k.Name, SingleTenant: b.resSingleTenant(scope, typ)}, "the test", 0, nil)
	if err != nil {
		t.Fatalf("%s: %v", k.FSLabel, err)
	}
	defer h.Release()
	if !b.recordHanded(k, scope, typ) {
		t.Fatalf("%s: its type can't be recorded", k.FSLabel)
	}
}

// tryStart has k's volume, a filesystem of scope's deployment dep, as a start
// that needs it does, and lets it go again.
func tryStart(b *Broker, k resKeys, scope, dep string) error {
	h, err := b.haveOne(&volumeUse{rt: resTarget{Scope: scope, Name: k.Name}, typ: "filesystem", ns: nsOf(scope, dep), k: k}, "a start", 0)
	if err == nil {
		h.Release()
	}
	return err
}

// startOf has the volumes of a version of tile, as its runner takes them for a
// start; the test ends it. v is its view, nil for the registry's own.
func startOf(t *testing.T, b *Broker, tile string, v *registry.Component, dep, part string) *runner.VolumeHold {
	t.Helper()
	if v == nil {
		var ok bool
		if v, ok = b.Reg.Component(tile); !ok {
			t.Fatalf("no tile %s", tile)
		}
	}
	h, err := b.HoldVolumes(v, dep, part, tile, 0)
	if err != nil {
		t.Fatalf("%s doesn't start: %v", tile, err)
	}
	return h
}

// realGocryptfs puts the real gocryptfs under b (XBIN_GOCRYPTFS, or bin/'s) and
// opens its vault. It skips where this machine can't mount a volume, which it
// finds out with one of its own: a volume that a test misses is a failure of
// what it tests, never a reason to skip.
func realGocryptfs(t *testing.T, b *Broker) {
	t.Helper()
	bin := os.Getenv("XBIN_GOCRYPTFS")
	if bin == "" {
		bin, _ = filepath.Abs(filepath.Join("..", "..", "bin", "gocryptfs"))
	}
	if fi, err := os.Stat(bin); err != nil || fi.Mode()&0o111 == 0 {
		t.Skip("no gocryptfs (make build, or XBIN_GOCRYPTFS): skipping the FUSE test")
	}
	if _, err := os.Stat("/dev/fuse"); err != nil {
		t.Skip("/dev/fuse absent: skipping the FUSE test")
	}
	if _, err := exec.LookPath("fusermount3"); err != nil {
		if _, err := exec.LookPath("fusermount"); err != nil {
			t.Skip("fusermount(3) absent: skipping the FUSE test")
		}
	}
	m := resenc.New(b.Reg.Root, bin, func(label string) ([]byte, error) { return b.barrier.DeriveKey(label) })
	b.resenc = m
	t.Cleanup(func() {
		m.Close()
		if n := m.Lost(); n > 0 {
			t.Errorf("volumes: %d times somebody used a view and wasn't counted as its user", n)
		}
	})
	if err := b.UnsealOrInit("namespace-pass"); err != nil {
		t.Fatal(err)
	}
	if err := m.Probe(false); err != nil {
		t.Skipf("gocryptfs can't mount a volume here: %v", err)
	}
}
