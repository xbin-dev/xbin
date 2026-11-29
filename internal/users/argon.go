//go:build !xbin_cheapkdf

package users

// Argon2id parameters for a password's hash (OWASP-ish; ~50 ms a hash).
// The hash doesn't record them: every build that verifies a stored hash
// uses these. Unit-test builds only (-tags xbin_cheapkdf, never a release):
// argon_cheapkdf.go.
const (
	argonTime    = 3
	argonMemory  = 64 * 1024 // KiB → 64 MiB
	argonThreads = 4
)
