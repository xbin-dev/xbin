//go:build !xbin_cheapkdf

package vault

import (
	"encoding/hex"
	"testing"
)

// The production Argon2id parameters a new keyfile records, byte for byte
// what they were before the unit tests' cheap build (-tags xbin_cheapkdf,
// argon_cheapkdf.go) existed: the known answer is the KEK 50ce4232's code
// derived from the same passphrase and salt. This build only (see
// internal/users' TestArgonProductionParameters).
func TestArgonProductionParameters(t *testing.T) {
	if argonTime != 3 || argonMemory != 64*1024 || argonThreads != 4 || keyLen != 32 {
		t.Fatalf("Argon2id %d passes, %d KiB, %d lanes, %d bytes: want 3, 65536, 4, 32", argonTime, argonMemory, argonThreads, keyLen)
	}
	kf := &keyfile{Salt: []byte("0123456789abcdef"), Time: argonTime, Memory: argonMemory, Threads: argonThreads}
	const known = "df3fb0e00551e929963f0fccadea6dc5c8481df0eab4969a430965ec45796bcc"
	if got := hex.EncodeToString(deriveKEK("pass phrase", kf)); got != known {
		t.Fatalf("KEK %s, want %s", got, known)
	}
}
