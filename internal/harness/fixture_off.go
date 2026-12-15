//go:build !harnessfixture

package harness

// fixtureHarness: a release build has no fixture harness (fixture.go is
// compiled only with -tags harnessfixture, for the end-to-end tests).
func fixtureHarness() (Harness, bool) { return Harness{}, false }
