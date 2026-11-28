//go:build xbin_cheapkdf

package users

import "testing"

// The unit tests' Argon2id parameters (make test and make check build them
// with -tags xbin_cheapkdf): the cheapest Argon2id, so that a test which
// makes a person with a password doesn't spend 64 MiB and three passes on
// it — those hashes were most of the broker's and the server's test time.
// Same algorithm, same format, same code paths; a store written here is
// only readable by a build with the same tag. A release never has the tag,
// and a program that isn't a test binary refuses to start with it (init),
// so a stray GOFLAGS can't ship weak hashes.
const (
	argonTime    = 1
	argonMemory  = 8 // KiB, Argon2's minimum for one lane
	argonThreads = 1
)

func init() {
	if !testing.Testing() {
		panic("users: built with -tags xbin_cheapkdf, the unit tests' cheap password hashing; never a program's build")
	}
}
