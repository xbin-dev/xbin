//go:build linux && integration

package checkpoint

import "testing"

// covers D292 D293 D78 — the filling under real confinement, with the
// sandbox's own shell and mv: a raced name is taken back the same way, and
// a filling killed while it moved files is cleaned up by the next.
func TestSeedRacedNameConfined(t *testing.T) {
	needGitBinary(t)
	confined(t)
	seedRacedName(t)
}
