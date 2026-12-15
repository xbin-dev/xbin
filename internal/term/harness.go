package term

// harness.go — the coding agents' managed versions in a session (D339,
// internal/harness): every sandboxed terminal and agent session gets the
// store's store/ directory read-only at /opt/xbin/harness — even empty, so
// a session sees a release installed after it started — and the active
// releases' bin/ first on its PATH, which is the agent host's too: the
// adapter an agent session starts is resolved on it. The releases a session
// was shown are held until it ends (GC never takes one from under it). The
// bind is not a directory the harness is told it may reach (agentreach.go
// hands it ExtraBinds alone); the read guard allows reading it.

import "github.com/xbin-dev/xbin/internal/harness"

// harnessMount is a launch's Mount: the zero Mount without a store (nil
// hook, isolation off, or the store unavailable) — the session's binds and
// PATH exactly as before.
func (m *Manager) harnessMount() harness.Mount {
	if m.Harness == nil {
		return harness.Mount{}
	}
	return m.Harness()
}
