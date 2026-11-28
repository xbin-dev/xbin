//go:build !xbin_cheapkdf

package vault

// Argon2id parameters a new keyfile records (OWASP-ish defaults;
// interactive-tolerable). An existing keyfile is unwrapped with the ones it
// records. Unit-test builds only (-tags xbin_cheapkdf, never a release):
// argon_cheapkdf.go.
const (
	argonTime    = 3
	argonMemory  = 64 * 1024 // KiB → 64 MiB
	argonThreads = 4
)
