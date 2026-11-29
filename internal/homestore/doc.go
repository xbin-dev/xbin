// Package homestore keeps people's homes encrypted at rest (D254,
// plans/homes/encrypted-homes.md): one gocryptfs volume per account,
// keyed from the vault as tile data is, mounted only inside a hold's
// namespaces (internal/sandbox, hold_linux.go) and handed to sessions as
// clones of a kernel overlay over it — an empty lower, the volume as the
// upper, so every write lands in the volume and the home is as read-write
// and as persistent as a directory was.
//
//	homes/.enc/<id>.<instance>/     one account's — id AND instance (Account)
//	    vol/         the gocryptfs cipher directory
//	    state.json   encrypted, whose it is, and the plaintext home it replaced
//	                 (Previous, D262) — written atomically
//	    lock         flocked by the running hold: one hold per volume, ever
//	homes/.enc/.xbin-homestore      xbind's marker: it made this directory
//	data/homestore/homes.json       xbind's own record of the homes it keeps
//	                                encrypted, outside homes/ (record.go)
//
// # What it protects, and what it does not
//
// Protected: a home that is at rest. Its files, their names, link targets
// and xattr values are ciphertext on the disk, so a copy of the workspace
// without the vault's passphrase — a backup, a snapshot, a stolen disk on
// an install that is unsealed by hand — gives nothing of it; a sealed
// vault means no key for it exists anywhere; other users of the host
// cannot read the ciphertext (mode 0700) nor get at an open home (tested
// with a second uid); and an OPEN home is mounted nowhere the host's own
// mount table shows: there is no decrypted path for the host's indexers,
// backup agents or an admin's grep to walk into.
//
// NOT protected, while a person has a session open: the host's root, and
// ANY PROCESS OF XBIND'S OWN UID on the host. That uid owns the hold's
// user namespace and so holds every capability in it: it reads the open
// home through /proc/<hold>/root, the whole raw volume through the hold's
// descriptors, and gocryptfs's memory, keys included (measured; asserted
// in TestHomeHostView so this sentence stays true). Nothing in this
// package stops it, and only a separate host uid for holds — a privileged
// helper — would. Code INSIDE a sandbox is another matter: it is that
// same uid on the host, but it has no name for a hold's processes — its
// pid namespace, its /proc, its cgroup view hold only its own
// (TestSandboxesCannotReachAHold).
//
// Tile data's gocryptfs is weaker than this today: its decrypted view is
// an ordinary mount on the host, at .xbin/resenc/…, for every host tool
// to walk while the vault is unsealed.
//
// # What it never does
//
// It never removes anything of a person's: not a volume, not a plaintext
// home, not a home copy — not after a failure, not when an account is
// deleted, not when its id is used again (the earlier account's volume is
// another instance's: kept, and never opened by the new one). The only
// things it removes are work files of its own that no session ever saw —
// a volume whose creation did not finish, a probe's throwaway volume,
// each recognised by its name AND a marker file (each call says why:
// "removes-ok:", held by TestNothingOfAPersonsIsRemoved).
//
// It never guesses. "This account has no home yet" is answered only when
// neither a volume nor xbind's own record says otherwise; a volume
// without a readable state, a record without its volume (homes/ on a disk
// that is not mounted), a homes/ that is not the directory it was at
// boot — each refuses that person's sessions with the reason: never a
// fresh empty volume, never an empty plaintext home, never the plaintext
// home beside it. Opening never creates; creating is Create, which
// refuses an account that has a home of any kind.
//
// It never gives an account a second home. An account whose record lost
// its instance — users.json restored from an older copy, or rewritten by
// an older xbind — finds its volume under the old one; no deleted account
// explains that volume, so it is the account's own, and the account is
// refused until an admin re-attaches it (ErrHomeDetached). Nothing is
// adopted by guess.
//
// It never says "sealed" while something may hold a key: a hold, or a
// creation's gocryptfs, that could not be ended is noted, keeps its
// account closed until it is gone, and makes every seal an error
// meanwhile (stuck.go).
//
// It never mounts on the host, and never falls back: a home that is
// encrypted is opened through its hold or not at all — whatever the
// availability probe says (that answer is for homes that do not exist
// yet).
//
// # Where the key is, at each moment
//
//   - At rest: nowhere. The vault's data key is wrapped by the passphrase
//     (data/vault/.barrier.json); the volume's own master key is wrapped,
//     in vol/gocryptfs.conf, by the volume's password.
//   - While the vault is unsealed: the data key is in xbind's memory
//     (vault.Barrier; kept out of swap only where mlock succeeds) — and
//     with it every home's key can be derived. No home's key IS derived
//     until that home is opened.
//   - Opening a home (Acquire, the first lease): xbind derives the
//     password — Barrier.DeriveKey("home:<id>:<instance>"), 32 bytes, as
//     its base64 text — writes the text and a newline into a pipe, and
//     overwrites the slices it owns (keys.go says what that does and does
//     not reach: copies stay in memory xbind cannot get at until the
//     collector reuses it).
//   - The hold's init inherits the pipe's read end and does not read it:
//     it starts gocryptfs with it (-passfile /proc/self/fd/N) and closes
//     its own copy. xbind closes its copy once the hold has started. The
//     password is never an argument, never in an environment (the init
//     gets three variables of its own, gocryptfs none of xbind's), never
//     in a file.
//   - gocryptfs reads the password out of the pipe, derives the key that
//     unwraps the volume's master key, and holds the keys derived from
//     that for as long as it serves the volume. It runs with four to six
//     file capabilities and no_new_privs, its core limit is 0, it makes
//     itself non-dumpable and stays so across its changes of ids (its
//     patch), and where the hold has a cgroup leaf its memory cannot be
//     swapped. Where there is no leaf (no delegated cgroup) it can be —
//     encrypted swap is then the host's business.
//   - The last lease released, a seal, or the hold's death: the hold's
//     init — pid 1 of a pid namespace — is killed, the kernel kills
//     gocryptfs with it, and Release and Seal return once it is reaped: the
//     keys are gone with its memory, and a sealed vault cannot derive them
//     again. If the hold cannot be ended they return an ERROR instead:
//     "the key is out of memory" is never said when it may not be true.
package homestore
