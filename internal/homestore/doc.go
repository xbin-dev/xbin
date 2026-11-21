// Package homestore keeps people's homes encrypted at rest (D254,
// plans/homes/encrypted-homes.md): one gocryptfs volume per account under
// homes/.enc/<account id>/, keyed from the vault as tile data is, mounted
// only inside a hold's namespaces (internal/sandbox, hold_linux.go) and
// handed to sessions as clones of a kernel overlay over it — an empty
// lower, the volume as the upper, so every write lands in the volume and
// the home is as read-write and as persistent as a directory was.
//
//	homes/.enc/<account id>/
//	    vol/         the gocryptfs cipher directory
//	    state.json   plain | migrating | encrypted — xbind's, written atomically
//	    lock         flocked by the running hold: one hold per volume, ever
//
// # What it never does
//
// It never removes anything of a person's: not a volume, not a plaintext
// home, not a home copy. The only things it removes are work files of its
// own that no session ever saw — the directory of a volume whose creation
// failed, and a probe's throwaway volume (each call says why:
// "removes-ok:", held by TestNothingOfAPersonsIsRemoved).
//
// It never guesses. A directory homes/.enc/<id> without a readable
// state.json, with a state it does not know, or without its volume refuses
// that person's sessions with the reason: never a fresh empty volume in
// its place, never the plaintext home beside it. Opening never creates;
// creating is Create, which refuses an account that has a home of any kind.
//
// It never mounts on the host, and never falls back: a home that is
// encrypted is opened through its hold or not at all.
//
// # Where the key is, at each moment
//
//   - At rest: nowhere. The vault's data key is wrapped by the passphrase
//     (data/vault/.barrier.json); the volume's own master key is wrapped,
//     in vol/gocryptfs.conf, by the volume's password.
//   - While the vault is unsealed: the data key is in xbind's memory
//     (vault.Barrier, an mlocked page). No home's key is derived until that
//     home is opened.
//   - Opening a home (Acquire, the first lease): xbind derives the
//     password — Barrier.DeriveKey("home:"+account id), 32 bytes, as its
//     base64 text — into two byte slices of its own, writes the text and a
//     newline into a pipe, and zeroes both slices. From then the password
//     is in the kernel's pipe buffer only.
//   - The hold's init inherits the pipe's read end and never reads it: it
//     starts gocryptfs with it (-passfile /proc/self/fd/N) and closes its
//     own copy. xbind closes its copy once the hold has started. The
//     password is never an argument, never in an environment (gocryptfs
//     gets an empty one), never in a file.
//   - gocryptfs reads the password out of the pipe, derives the key that
//     unwraps the volume's master key, and holds the keys derived from
//     that for as long as it serves the volume. It is non-dumpable, its
//     core limit is 0, and where the hold has a cgroup leaf its memory
//     cannot be swapped.
//   - The last lease released, a seal, or the hold's death: gocryptfs —
//     pid namespace and all — is killed, and the keys are gone with its
//     memory. A sealed vault cannot derive them again.
//
// What this does not hide (the design's §1.2): root on the host, and any
// process of xbind's own uid, can read a mounted home through
// /proc/<pid>/root of a session, or the keys out of memory.
package homestore
