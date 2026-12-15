//go:build harnessfixture

package harness

// fixture.go — the test seam of an xbind built with -tags harnessfixture
// (test/xbindtest WithHarnessFixture): a fifth harness, "fake" — the
// scripted agent the daemon offers under XBIN_AGENT_FAKE — whose one
// package comes from a local directory instead of a registry, so an
// end-to-end test installs, checks, activates and rolls back a release
// with no network. A release build never compiles this file: no variable
// or workspace file of a deployed xbind can add a harness or a source.
//
// XBIN_HARNESS_FIXTURE names the directory: its file "version" holds the
// version the index answers as latest, and its "release" directory is
// what an install copies into the release (bin/fakeacp among it).

import (
	"os"
	"path/filepath"
)

// FixtureEnv names the fixture's directory (fixture builds only).
const FixtureEnv = "XBIN_HARNESS_FIXTURE"

func fixtureHarness() (Harness, bool) {
	dir := os.Getenv(FixtureEnv)
	if dir == "" || !filepath.IsAbs(dir) {
		return Harness{}, false
	}
	return fixtureAt(dir), true
}
