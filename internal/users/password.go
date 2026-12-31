package users

// password.go: how a password is stored (Argon2id, PHC-ish format), and how many
// are hashed at once.

import (
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"runtime"
	"strings"

	"golang.org/x/crypto/argon2"
)

// argonTime, argonMemory and argonThreads: argon.go (argon_cheapkdf.go in
// the unit tests' builds).
const argonKeyLen = 32

// keyTurns is how many passwords are hashed at once. A hash takes 64 MiB and has
// work for argonThreads processors, so more of them than the machine has
// processors for are through no sooner. Six people who signed in at the same
// moment had xbind hold 500 MB for four minutes, on a server with 2 GB too.
var keyTurns = make(chan struct{}, max(1, runtime.NumCPU()/argonThreads))

// argonKey is Argon2id, a variable for the tests.
var argonKey = argon2.IDKey

// passwordKey is password's hash with salt, n bytes of it.
func passwordKey(password string, salt []byte, n uint32) []byte {
	keyTurns <- struct{}{}
	defer func() { <-keyTurns }()
	return argonKey([]byte(password), salt, argonTime, argonMemory, argonThreads, n)
}

func hashPassword(password string, salt []byte) string {
	h := passwordKey(password, salt, argonKeyLen)
	return fmt.Sprintf("argon2id$%s$%s",
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(h))
}

func verifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 3 || parts[0] != "argon2id" {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[1])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	got := passwordKey(password, salt, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}
