package term

import (
	"slices"
	"testing"

	"github.com/xbin-dev/xbin/internal/harness"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// covers D339 — a session's environment with the coding agents' store:
// with no release for its base the env and binds are today's, byte for
// byte (but for the store's bind); with one, only PATH differs — the
// releases before the rootfs's PATH; a PATH set otherwise stays; without a
// hook there is no store at all; the hook is asked with the session's base.
func TestHarnessChangesOnlyThePATH(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	today := m.sessionEnv("apps/x", false, "/w/homes/ana", "T", openOpts{homeKey: "ana"})
	path := "/opt/xbin/harness/claude/r1/bin:" + sandbox.RootfsPATH
	got := setPATH(today, path)
	if len(got) != len(today) {
		t.Fatalf("lengths %d %d", len(got), len(today))
	}
	for i := range got {
		if today[i] == "PATH="+sandbox.RootfsPATH {
			if got[i] != "PATH="+path {
				t.Fatalf("PATH: %q", got[i])
			}
			continue
		}
		if got[i] != today[i] {
			t.Fatalf("%q became %q", today[i], got[i])
		}
	}
	if slices.Contains(today, "PATH="+path) {
		t.Fatal("setPATH changed its argument")
	}
	if own := []string{"PATH=/mine"}; !slices.Equal(setPATH(own, path), own) {
		t.Fatal("a PATH set otherwise was replaced")
	}

	// no hook: nothing; a hook: asked with the spec's base
	spec := &sandbox.Spec{Lower: []string{"/bases/rootfs-old"}, Env: today, ReadGuard: &sandbox.ReadGuardSpec{}}
	var hm harness.Mount
	if env := m.withHarness(spec, today, &hm); !slices.Equal(env, today) || len(spec.Binds) != 0 || hm.Has() {
		t.Fatalf("no hook: %v %+v", spec.Binds, hm)
	}
	asked := ""
	m.Harness = func(base string) harness.Mount { asked = base; return harness.Mount{} }
	if env := m.withHarness(spec, today, &hm); asked != "/bases/rootfs-old" || !slices.Equal(env, today) || len(spec.Binds) != 0 {
		t.Fatalf("asked %q, binds %v", asked, spec.Binds)
	}
}
