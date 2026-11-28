//go:build !xbin_cheapkdf

package users

import "testing"

// The production Argon2id parameters, byte for byte what they were before
// the unit tests' cheap build (-tags xbin_cheapkdf, argon_cheapkdf.go)
// existed: the known answer is the hash 50ce4232's code made of the same
// password and salt, so a stored hash from any release still verifies.
// This build only — CI's unit shards and a plain go test; make check builds
// with the tag, and hack/check's TestCheapKDFProductionFiles pins the
// source there.
func TestArgonProductionParameters(t *testing.T) {
	if argonTime != 3 || argonMemory != 64*1024 || argonThreads != 4 || argonKeyLen != 32 {
		t.Fatalf("Argon2id %d passes, %d KiB, %d lanes, %d bytes: want 3, 65536, 4, 32", argonTime, argonMemory, argonThreads, argonKeyLen)
	}
	const known = "argon2id$MDEyMzQ1Njc4OWFiY2RlZg$77UfmnZYT23WpPeUKhovauWm5OxRQv9nTf1dJ+tF5EY"
	if got := hashPassword("correct horse battery staple", []byte("0123456789abcdef")); got != known {
		t.Fatalf("hash %s, want %s", got, known)
	}
	if !verifyPassword("correct horse battery staple", known) || verifyPassword("wrong", known) {
		t.Fatal("the known hash doesn't verify as before")
	}
}
