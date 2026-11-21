// Package homestore keeps people's homes encrypted at rest (D254,
// plans/homes/encrypted-homes.md): one gocryptfs volume per account under
// homes/.enc/<account id>/, keyed from the vault as tile data is, mounted
// only inside a hold's namespaces (internal/sandbox, hold_linux.go) and
// handed to sessions as clones of a kernel overlay over it.
//
// The package never removes anything of a person's: not a volume, not a
// plaintext home, not a home copy.
package homestore
