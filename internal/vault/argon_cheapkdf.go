//go:build xbin_cheapkdf

package vault

import "testing"

// The unit tests' Argon2id parameters for a new keyfile (make test and make
// check build them with -tags xbin_cheapkdf): the cheapest Argon2id, so that
// a test which initialises a vault doesn't spend 64 MiB and three passes on
// it. The keyfile records them, as it records the real ones; one written by
// a release opens here at its own cost. A release never has the tag, and a
// program that isn't a test binary refuses to start with it (init).
const (
	argonTime    = 1
	argonMemory  = 8 // KiB, Argon2's minimum for one lane
	argonThreads = 1
)

func init() {
	if !testing.Testing() {
		panic("vault: built with -tags xbin_cheapkdf, the unit tests' cheap key derivation; never a program's build")
	}
}
