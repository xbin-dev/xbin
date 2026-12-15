package term

// harness.go — the coding agents' managed versions in a session (D339,
// internal/harness): every sandboxed terminal and agent session gets the
// store's store/ directory read-only at /opt/xbin/harness — even empty, so
// a session sees a release installed after it started — and, first on its
// PATH, the bin/ of each active release that the base its layer resolved to
// doesn't carry at least as new (a session on an older image runs the
// release; one on an image that ships it, the image's own). That PATH is
// the agent host's too: the adapter an agent session starts is resolved on
// it. The releases a session was shown are held until it ends (GC never
// takes one from under it). The bind is not a directory the harness is told
// it may reach (agentreach.go hands it ExtraBinds alone); the read guard
// allows reading it.

import (
	"slices"

	"github.com/xbin-dev/xbin/internal/harness"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// harnessMount is a launch's Mount on base: the zero Mount without a store
// (nil hook, isolation off, or the store unavailable) — the session's binds
// and PATH exactly as before.
func (m *Manager) harnessMount(base string) harness.Mount {
	if m.Harness == nil {
		return harness.Mount{}
	}
	return m.Harness(base)
}

// withHarness gives spec — its base settled (Lower) — the store: its bind,
// the read guard's leave to read it, and env's PATH with the releases that
// base doesn't carry first (setPATH; spec.Env is env). *hm is the Mount,
// for the session's teardown to release.
func (m *Manager) withHarness(spec *sandbox.Spec, env []string, hm *harness.Mount) []string {
	if len(spec.Lower) == 0 {
		return env
	}
	*hm = m.harnessMount(spec.Lower[0])
	if !hm.Has() {
		return env
	}
	spec.Binds = append(spec.Binds, hm.Bind)
	if spec.ReadGuard != nil {
		spec.ReadGuard.AllowUnder = append(spec.ReadGuard.AllowUnder, hm.Readable()...) // read, never written
	}
	env = setPATH(env, hm.PATH())
	spec.Env = env
	return env
}

// setPATH is env with its rootfs PATH replaced by path (a PATH someone set
// otherwise, or none, stays as it is).
func setPATH(env []string, path string) []string {
	if i := slices.Index(env, "PATH="+sandbox.RootfsPATH); i >= 0 {
		env = slices.Clone(env)
		env[i] = "PATH=" + path
	}
	return env
}
