# Encrypted homes

> Status: live

D254. A person's home is a gocryptfs volume keyed from the vault, mounted
only inside a hold's namespaces and handed to sessions as clones of a kernel
overlay over it. This is the design the owner read on 2026-11-18 and
approved on 2026-11-21 ("start impl work for encrypted homes; Makes sense
with the overlay"), brought up to date with the tree it is being built on.

**How to read the references.** The design was written against v0.3.81 and
the then-unmerged copy-on-write home (D245). D245 shipped in v0.3.82
(`internal/sandbox/hold_linux.go`, `internal/term/home.go`,
`internal/term/homecopy.go`, `plans/wsagent/home-on-untrusted-tiles.md`,
`docs/changes/2026-11-18-home-on-untrusted-tiles.md`) and three releases
followed. Every reference below was located again in this tree (v0.3.85's
candidate) and is given as a file and the function or sentence it means —
never a line number, which the next commit would move.

**Experiments.** Kernel 7.2.15-arch1, btrfs `/home`, sub-uid mapping, the
repo's gocryptfs (v2.6.1+xbin). "Measured" without a date is the design's
measurement of 2026-11-18 (scripts were in a scratch directory and are not
in the repo); what was measured again on 2026-11-21 by the tests of this
programme is listed in §0.3.

## 0. Where this stands

### 0.0 As built (D262, 2026-11-29): no migration — a new home in place of the old

The owner's words: "Encrypted homes (migration - I told you we can skip
the migration implementation fully, after upgrade I expect fresh homes -
maybe keep unencrypted old ones for ability to revert / manually roll back
+ add admin warning with cleanup instructions". What is built:

- **The switch.** A person with a plaintext `homes/<id>` and no volume
  gets a NEW, empty encrypted home — seeded as a new account's — at their
  first session where a home can be born encrypted (isolation, a vault
  passphrase, a host the probe found able, the switch not off) and while
  no session of theirs holds the plaintext home (`Policy.decide` →
  `Store.Replace`; the plain-use count under the id lock, which `usePlain`
  takes too: a session that starts meanwhile joins the plaintext home).
  The volume's `state.json` records `previous: {path "homes/<id>", id
  (dev, inode, birth time), since}`. A sealed vault refuses that session
  ("ask an admin to unseal it"). The root token's `homes/owner`: never.
- **The old home** stays exactly where and as it is: never bound again
  (`usePlain` refuses once the state is encrypted), never written, moved
  or removed by xbind (partition deletion's orphans move skips it,
  `KeptOriginal`). It is that account instance's previous home by its
  identity; an earlier, deleted account's previous home is nobody's — a
  new account of the id gets a volume beside it, and is refused with the
  switch off.
- **Rollback** (`--homes-encrypt=off`): `Policy.reverted` — off, and
  `homes/<id>` is the very directory `previous` names — answers the
  plaintext home; the volume is not acquired; tile homes are D255's again
  (`encryptedAccount` is false). A person with only a volume keeps it; an
  old home removed by hand, or restored from a backup (a new identity),
  is never used. On again: the volume.
- **Admins**: `GET /homes` `kept` (read from the disk at every call:
  `previous`, `earlier-account`, `unrecognised`; sizes by a confined `du`
  at most hourly, in the background), the standing alert `homes-kept`,
  `bx homes status` with the cleanup instructions. No delete route.
- **The person** is told once, in the first session on the new home
  (`term.replacedNote`, the record's `told`), what is not in it.
- **Removed**: `Store.Migrate`/`Policy.Migrate`, the drop, the state
  `migrating`, `migrations.json`, the space rule, `internal/hometree` and
  its `bx __…` tools, the throwaway volume's xattr probes, the tool cgroup
  leaf, `POST`/`DELETE /homes/{user}/migrate`, `bx homes migrate`. A
  `state.json` that says `migrating` (only this branch's development
  builds wrote one) is refused as unreadable.
- **Why** no migration: a byte-for-byte move into a volume was a large
  piece of machinery and attack surface (three review rounds) for what an
  admin does by hand for the few files that matter; the old home stays to
  fall back on.

§3.14, §3.15, §3.17 and §5 are superseded; §3.16 (tile homes in the
volume) stands, with "a migration" read as "the switch".

### 0.1 The owner's words

- The goals: "1. root OS where xbin is running only sees encrypted homes,
  2. homes are encrypted with vault secrets as is tile data; 3. ideally root
  OS (whete xbin runs) does not see the actual encfs mounts (ie they exist
  only inside mount namespaces - as much as possible to have multi-instance
  mounts, maybe some cursed internal/hidden mount namespace off of which we
  bind mount? Or bit more bespoke FUSE?)".
- Existing data: "homes - must not remove old ones / needs migration".
  xbind never deletes an existing home, a home copy or any person's data on
  its own: not after a migration, not at account deletion, not on failure.
- 2026-11-21: homes stay fully read-write and persistent inside sessions —
  coding agents keep their session history and databases under `~`, saved
  sign-ins stay a feature. The overlay has an EMPTY lower and the volume as
  its upper, so every write lands in the volume.

### 0.2 The six decisions, as taken

The design asked six questions, each with a recommendation. The owner
overruled none; the recommendations stand.

1. A sealed vault stops terminals and agent sessions for a person whose home
   is encrypted, and sealing ends such running sessions.
2. A workspace with no vault passphrase keeps plaintext homes, with a
   standing notice. Never forced.
3. Migration (release B) starts by itself, per person, with a setting to
   turn it off.
4. **Two releases.** Release A: new homes are born encrypted; existing homes
   are untouched and labelled "not encrypted yet". Release B: migration.
5. gocryptfs per person, not a bespoke FUSE server.
6. Scope: homes and the D245 copies, plus sealing agent-session transcripts
   (WP9). Tile data's host-visible mounts and the terminal layers later.

`privilege-model.md` (the root token stops being a person) is **not decided
and not being built**. Wherever this design says "§10" or "if the privilege
model has landed", the branch taken is "it has not": the root token's
`homes/owner`, which has no account, is left exactly alone — never
migrated, never born encrypted, never listed as kept.

### 0.3 What is built, and what was measured again

Release A is WP0–3, the words of WP6, WP7 and WP8 (§8.2): new accounts'
homes are born encrypted, every existing home is untouched and labelled.
Release A is **not** migration, not the D245 copies inside the volume
(WP4), not the admin's "kept" list (WP5).

| Slice | State |
|---|---|
| This document, D254 | written |
| WP1 the gocryptfs patch, its build, the probe | built: `hack/gocryptfs-patches/0002-xbin-fuse-fd.patch`, `hack/build-gocryptfs.sh` (which refuses a build without it), `homestore.CheckGocryptfs` |
| WP0 the hold as a stack | built: `sandbox.HoldSpec.Volume` + `Overlays`, `StartHoldWith`, `InitVolume`, `Hold.MountOf` / `Raw` / `AddOverlay` / `DropOverlay`, `confine.Mounted`, `term`'s `layerAt` (§3.9). D245's hold is the same code path as before, its tests unchanged and green |
| WP2 `internal/homestore` | built, **not wired in**: `Store` (`StateOf`, `Create`, `Acquire` → `Lease.Mount` / `RawVolume` (confine only) / `Release`, `Kept`, `Seal`, `Close`, `Probe` / `Available`), `CgroupLeaf`, `CheckGocryptfs` (§3.10). Nothing calls it yet |
| The security review of WP0–2 (one High, four Mediums, nine Lows) | fixed, each seen red first: §3.11. The threat model is rewritten to what was measured (§1); five decisions are the owner's (§9.0). Not done: the builder image's digest (needs a registry lookup); the CI job `homes` and the docker build path have not been seen to run |
| WP3 terminal integration, WP6 words, WP7 docs | built (2026-11-27): §3.12. The confirm-review's two findings fixed first (§3.11) |
| WP8 helpers and the kernel matrix | the helpers for the tests that write into homes from the host are the switch (`XBIN_HOMES_ENCRYPT=off`) for those tests; the kernel matrix not run |
| WP5a the migration engine and its explicit trigger (D256) | REMOVED by D262 (2026-11-29, §0.0); was built (2026-11-27), and fixed after its data-loss review: §3.14, §3.15 — `bx __treesum`/`__homecheck`/`__homecopy` (`internal/hometree`), `homestore.Store.Migrate` / `Policy.Migrate`, the sessions' plain use, `POST /homes/{user}/migrate`, `bx homes migrate` |
| WP4, rewritten for D255: a tile's fresh home inside the person's volume (D258); a migration moves the home alone (§3.17) | built (2026-11-28): §3.16, §3.17 |
| The rest of WP5 (the worker, pre-emption, the kept list and its delete, export/import, attach/keep), WP9 | not started |

Since WP3 (§3.12) a NEW account's home is created encrypted where it can
be; every existing home is untouched.

Measurements: every number in this document is the design's of 2026-11-18
unless this section says it was taken again.

**Taken on 2026-11-21, the one the design could not take before the patch
existed (§9 item 4) — owners over a handed-over fd.** A user + mount + pid
namespace with the sub-uid mapping; the process mounts FUSE on an fd it
opened (`fd=N,rootmode=40000,user_id=0,group_id=0,default_permissions`, no
`allow_other`) and starts the patched gocryptfs on `/dev/fd/N` with
`-xbin-fuse-fd`; a `userxattr` overlay with an empty lower over a directory
of the volume; a process of uid 1000 writes through the overlay.

| gocryptfs run with | uid 1000's file, seen through the overlay | its ciphertext file on the host | root's file |
|---|---|---|---|
| `-xbin-fuse-fd -allow_other` | **1000:1000** | owned by the sub-uid that 1000 maps to | 0:0 |
| `-xbin-fuse-fd` alone | 0:0 — the owner is lost | owned by xbind's uid | 0:0 |

So owners ARE preserved over a handed-over fd, with `-allow_other` (which
then means only that: gocryptfs mounts nothing, so the kernel's
`allow_other` is not in play). In the same run: the mount answered 9–11 ms
after gocryptfs started; `statfs` through the overlay gave real numbers to
root and zeros to uid 1000 (E5, again); uid 1000 got `EACCES` on the FUSE
mount itself (E2, again); the namespace's parent had no mount; and the
stock binary given `-xbin-fuse-fd` exited at once (unknown flag), leaving
the mount answering `ENOTCONN` — it fails closed.

**Taken on 2026-11-21, the other one the design had only for one clone
(§9 item 8) — two clones are one filesystem.** Two sandboxes up at the same
time, each with its own clone of the `own` overlay
(`TestHoldStackClonesShareOneSuperblock`): what one writes the other reads
at once; a `flock` and a POSIX lock (`lockf`) held in one make the
non-blocking attempt in the other fail; an inotify watch (`IN_CREATE` on
`~`) in one reports a file the other creates. The same test with the
second sandbox on the volume's own clone instead (another superblock)
takes both locks — so it does tell one filesystem from two.

**Also taken again by the tests of WP0** (sub-uid mapping, tmpfs backing):
the host's mount table (the test's own and pid 1's) has no entry for the
volume while a hold is up; a recursive read of the cipher directory finds
no plaintext name or content (E1, E7); the volume's own clone serves root
of a sandbox and refuses uid 1000 (E2); gocryptfs killed → the clone
answers "Transport endpoint is not connected" and the hold ends (E7); a
copy overlay with lower and upper in the same volume (E3). Thirty
start-and-stop cycles of the stack (hold, gocryptfs, one overlay) take
0.6–1.6 s in the test.

**Cost, taken again by WP2's tests (E6)**, tmpfs and btrfs, both uid
modes: creating a home (a hold's namespaces, `gocryptfs -init -scryptn
10`, state, rename) 8–27 ms; opening one (the hold, gocryptfs, the overlay,
ready for its first clone) 11–21 ms; the availability probe (create,
mount, write through a clone, remove) 25–34 ms; gocryptfs with a home open
and a few files written 20–23 MiB resident (the design: 30 MiB idle).
Not taken again: §3.8's speed table, the 81 MiB after a large checkout.

**Single-uid hosts** (no sub-uid range: one uid mapped, `setgroups`
denied): owner preservation cannot be used there — gocryptfs calls
`setgroups` before every create — and is not needed, since uid 0 is the
only uid a session has. The hold runs gocryptfs without `-allow_other`
there (§3.4).

---

## Summary

1. A person's home becomes a **gocryptfs volume, one per account**, keyed from the vault exactly as tile data is (`Barrier.DeriveKey` → gocryptfs passfile). Ciphertext lives at `homes/.enc/<account id>.<instance>/vol/`; a sealed vault means no terminals and no agent sessions for that person. The root token's `homes/owner` has no account and is **left alone** until an account adopts it (§10).
2. The volume is mounted **only inside a D245 "hold"** (a process in namespaces of its own) and cloned into each session with `open_tree`/`move_mount`. Nothing is ever mounted in the host's mount namespace. Measured: the host's mount table has no entry and a grep of the host's files finds no plaintext.
3. A session cannot use a FUSE mount held in a sibling user namespace with any uid but root (measured). So the home a session gets is a **kernel overlay over the volume** (empty lower, the volume as upper) — the same trick D245 already uses. It works with every uid; it costs a few behaviour differences (Appendix B).
4. The D245 copy-on-write layers move **into the same per-person volume**: one process per person, however many tiles.
5. **Existing homes are migrated by copy + verify, and the old plaintext home is never deleted by xbind** (owner's rule, below). Until an admin deletes it, the host still holds the old plaintext.

### The owner's constraint (2026-11-18, verbatim: "homes - must not remove old ones / needs migration")

- xbind **never deletes an existing plaintext home on its own**: not after a verified migration, not after a time, not at account deletion.
- Migration copies a home into the encrypted volume and verifies it. The old directory **stays where it is, untouched**, at `homes/<user>/`; xbind stops mounting and writing it from the moment the encrypted copy becomes the one in use.
- Removing it is a separate, explicit act by an admin: a list "old unencrypted homes kept on this host" (size, since when) with delete-one and delete-all, and `bx homes kept rm`.
- The same rule covers the D245 home copies (`data/home-copies/…`) and everything else this plan could have deleted (a deleted account's home, a failed migration's source).
- Consequence, stated plainly: **goal 1 ("the host sees only encrypted homes") is not met for a migrated home until the admin deletes the kept original.** The admin UI and `GET /alerts` say so for as long as one exists. Keeping both costs the home's size a second time on disk.

## The decisions as they were asked

Kept as asked, for their alternatives and costs; what was taken is §0.2
(every recommendation).

1. **A sealed vault stops terminals and agent sessions, and sealing ends running ones.**
   Today terminals work while the vault is sealed; only tiles with encrypted data are held. With encrypted homes a session cannot start while sealed, and "seal" has to end the sessions that hold a home (the key sits in their gocryptfs process).
   *Recommend: yes — it is what "encrypted with the vault, as tile data is" means; tile sandboxes are already stopped on seal (`internal/broker/resenc_wire.go` (`SealResources`)).*
   Alternative: leave running sessions alive on seal. Cost: "sealed" no longer means "only ciphertext is reachable"; the key stays in memory until the last session ends.
   Who feels it: installs with **manual unseal** — after every restart nobody gets a terminal until an admin unseals.

2. **Workspaces that never set a vault passphrase keep plaintext homes, with a standing notice.**
   *Recommend: do not force the vault. Homes stay plaintext and in use; the admin console and `/alerts` say "homes are not encrypted: this workspace has no vault passphrase". Setting one starts migration.*
   Alternative: refuse sessions until a passphrase is set. Cost: breaks a running workspace on upgrade.

3. **Migration starts by itself, per person, while that person has no open session.**
   *Recommend: automatic, in the background after unseal, one home at a time, only when the disk keeps a safety margin; a session start interrupts it and the person works on the plaintext home as before; an admin can also press "encrypt now (ends N sessions)". A workspace setting turns the automatic start off.*
   Alternative: only when an admin clicks. Cost: every existing install stays plaintext until someone finds the button.
   Note: because originals are kept, automatic migration **doubles** the disk used by homes until the admin deletes the kept ones. That is why the margin exists (§5.4).

4. **Ship in two releases.**
   *Recommend: release A — new homes are born encrypted, existing homes untouched and labelled "not encrypted yet"; release B — migration. A proves the mount in production before any existing data moves through it.*
   Alternative: one release. Cost: the first production exposure of the mount and the first bulk copy of people's data happen together.

5. **gocryptfs per person, not a bespoke xbind FUSE server.**
   *Recommend: gocryptfs. One process (30–80 MB measured) per person **with open sessions**; a crash takes one person's sessions down; the on-disk format is one that exists, is documented and has `-fsck`.*
   Alternative: one xbind FUSE server for all homes. Saves processes and memory at ~100+ concurrent people. Cost: a new encrypted on-disk format that we would own and have to get reviewed, and one crash ends everybody's sessions. Revisit only if the process count hurts.

6. **Scope: homes and D245 copies now; three neighbours later, in this order.**
   Homes are not the only plaintext about a person on the host (§1.5). *Recommend adding the small one to this programme and scheduling the others:*
   (a) agent-session transcripts in `data/agent-history/` — plaintext JSON today; write new ones sealed with `Barrier.EncryptFor` (small; include). Existing plaintext transcripts fall under the same never-delete rule: sealed copies are made, the old files are kept and listed, removed by a click;
   (b) tile data's decrypted mounts, which **are visible on the host today** at `.xbin/resenc/…` (`internal/resenc/resenc.go` (`MountPath`)) — move them into holds too (next project; goal 3 is otherwise not met for tile data);
   (c) the per-tile terminal layers `.xbin/term/<tile>/upper` (hold `/root`, `/tmp`, `/etc` of a dev sandbox) — later.
   Alternative: homes only. Cost: a person's agent conversations stay readable on the host next to their encrypted home.

---

## 1. Threat model

Rewritten on 2026-11-27, after the security review, to say only what the
build was seen to do. **Tested** names the test that fails when the claim
stops being true; **reasoned** means no test stands behind it. Everything
was measured on one machine (Linux 7.2, `fs.suid_dumpable=2`, a piped
`core_pattern`, `kernel.yama.ptrace_scope=1`).

### 1.1 What an encrypted home is protected from

| Reader | What they get | How it is known |
|---|---|---|
| **The disk at rest** — a stolen or copied disk, a snapshot, the workspace directory with xbind stopped or the vault sealed, without the vault's passphrase | ciphertext: file contents, names, symlink targets, xattr values. Visible: the shape of the tree, sizes (to 4 KiB + header), mtimes, owners, modes; the account's id and instance in the volume's directory name; `data/homestore/homes.json` (which accounts have an encrypted home, and since when) | tested: `TestHomeEncrypted` writes a marker as a file's content and as a file's name and finds it nowhere under the workspace, with the session open and after it; `TestHoldStack` the same for the stack alone |
| **Backups** of the workspace directory (the documented backup is a copy of it) | the same ciphertext; it restores only with the passphrase | reasoned: a backup is a copy of the files the at-rest test reads. No backup tool was run |
| **A sealed vault** on a running xbind | no session starts and no key is derived; sealing ends the sessions and the holds, and no gocryptfs is left with a key | tested: `TestHomeSealedVault`, `TestSeal` (an open made while the seal runs is refused; a seal does not return while an open is still starting a hold), `TestAHoldThatWillNotEnd` (a hold that cannot be ended is an error the seal returns — it is not passed over) |
| **Other users of the host** — neither root nor xbind's uid | nothing | tested: `TestHomeHostView` — a process of another uid (a sub-uid, no capabilities) tries `/proc/<pid>/root`, `fd`, `environ` and `mem` of the hold's init and of gocryptfs, a signal to each, and the ciphertext itself (the volume, `gocryptfs.conf`, `state.json`, `homes/`, `homes/.enc`); all 15 attempts are refused while the workspace's own directory is reachable to it (the control, so the refusals are about the home). On a host with no sub-uid range the test cannot play a second user and says so: the claim is then reasoned (mode 0700; `/proc/<pid>` of another uid's process). A ptrace attach was not tried from that uid: reasoned (it needs the target's uid or `CAP_SYS_PTRACE`) |
| **Host tools that walk the filesystem**, as any user, root included: `updatedb`, backup agents, antivirus, `du`, an admin's `grep -r` | ciphertext only: the decrypted home is in **no mount table of the host** — not xbind's, not pid 1's — so there is no path to walk into | tested with a session open: `TestHomeHostView`, `TestHoldStack` |
| **Code in a sandbox** — a tile's backend, a build, xbind's own file tools, a terminal or an agent session of anybody, with sub-uids or on a single-uid host | no way to a hold or to gocryptfs, and none to the volume beneath its own home: they are in no pid namespace it has (no `/proc` entry — also in a `/proc` it mounts itself — no signal, no `ptrace`, no `pidfd_open`), in a sibling user namespace (no capability over them), in no cgroup it can see, and behind no descriptor it inherits | tested: `TestSandboxesCannotReachAHold` — six kinds of sandbox, both uid modes; the control binds the HOST's `/proc` into one and reaches only the listing of the holds' fd numbers. The raw volume is handed to `internal/confine` alone (`TestRawVolumeIsConfinesAlone`) |

### 1.2 What it is NOT protected from, while a session is open

**Root on the host, and any process running as xbind's own uid on the
host, read an open home.** Measured, and asserted by a test so that the
documentation cannot drift from the code: `TestHomeHostView` reads a file
of the home from a host process of xbind's uid through
`/proc/<hold pid>/root/v/home/…`. The reason is the kernel's, not a gap in
the build: the hold's user namespace is owned by xbind's uid, and the
owner of a user namespace has every capability over it from outside; root
has them over everything.

- **The files**: `/proc/<pid>/root` of a hold or of a session, `nsenter
  -U -m`, ptrace of a session process.
- **The key**: gocryptfs holds the volume's master key for as long as a
  session is open, and every home's key follows from the vault's data key,
  which is in xbind's memory for as long as the vault is unsealed
  (`internal/vault/barrier.go`: mlock is best-effort). What xbind does
  about its own copies is small and is said as it is (`keys.go`): the two
  buffers it owns are overwritten once the key is in the hold's pipe; the
  HKDF reader's last block — which IS the subkey — and whatever copies Go
  made are not reachable and stay until the collector reuses the space.
  Wiping is not the boundary.
- **Core files**: with `fs.suid_dumpable=2` and a piped `core_pattern` a
  process that changed its ids is dumped to root's collector whatever its
  `RLIMIT_CORE` says. gocryptfs is therefore non-dumpable, and stays so
  across its changes of ids (measured: dumpable reads 2 without the
  patch's re-assertion, 0 with it; `TestHoldStackKeyHoldersAreNotDumpable`,
  and `TestAsUserKeepsUndumpable` in the patch). The hold's init sets the
  same flag; that cannot be observed from outside it and is not claimed.
- **Swap**: a home's plaintext pages and gocryptfs' heap can be written to
  swap unless the hold has a cgroup leaf of its own (`memory.swap.max=0`),
  which needs cgroup delegation. Without delegation nothing prevents it
  (§9.0, decision 2).
- **gocryptfs itself** runs as root of the hold's user namespace with four
  capabilities (`CHOWN`, `DAC_OVERRIDE`, `FOWNER`, `FSETID`; `SETUID` and
  `SETGID` too where sub-uids are mapped), `no_new_privs`, an empty
  environment, and no seccomp filter (§9.0, decision 3;
  `TestHoldStackGocryptfsIsConfined`).

- **A descriptor open across the seal** (measured 2026-11-27, Linux 7.2,
  `TestHomeOpenFileAfterTheSeal`): a process that held a file of the home
  open and had read from it when the seal ended the home's server goes on
  reading what of the file was in the page cache, through that descriptor;
  reopening the file and listing the home fail ("Transport endpoint is not
  connected"). The seal ends every session on the home first (their
  processes are killed), then the server — so this is a process that
  outlived its session's end — and the pages stay in kernel memory until
  evicted. Tested; the test fails the day the kernel answers otherwise.

So **xbind's uid is inside the trust boundary**: whatever runs as that uid
on the host outside a sandbox reads every open home. The owner was told so
and did not object. Whether holds should run under another host uid is an
open decision (§9.0, decision 1), not work in this plan.

One reader inside the workspace, not on the host: an **admin's session**
keeps `CAP_SYS_ADMIN` in its user namespace today and can re-bind the
workspace without its masks (D245's review H1, `plans/wsagent/
home-on-untrusted-tiles.md` §2) — so tile code in an admin's session can
read every plaintext home, and after migration every *kept original*. Of an
encrypted home it finds only ciphertext, and it cannot reach a hold (the
row above: an admin's terminal is one of the six sandboxes tested).

### 1.3 Tile data is protected less than a home

Tile data is encrypted by the same gocryptfs with keys from the same
vault, and at rest or sealed it is as safe as a home. Unsealed it is
weaker, and this plan does not change that (decision 6b):

- its decrypted view is an **ordinary mount in the host's mount
  namespace**, at `.xbin/resenc/<scope>/<name>` (`internal/resenc/
  resenc.go`, `MountPath`): every host tool that walks the workspace as
  xbind's uid or as root reads plaintext by path, with no namespace to
  enter, and the recursive workspace bind carries the mount into every
  terminal's mount table;
- its gocryptfs runs in the host's namespaces as xbind's uid, with
  **xbind's whole environment** — on an auto-unseal install that includes
  the vault's passphrase. Seen in this review; released code, not changed
  here.

A home's "no host tool reads it by path" is a property of homes only.

### 1.4 Auto-unseal installs — what they actually gain

Auto-unseal keeps the passphrase on the host: `/etc/xbin/xbin.env`, mode 0600 (`deploy/install.sh` (the `XBIN_VAULT_PASSPHRASE=` line, `chmod 600`)), and in xbind's process environment (`docs/install.md` ("Env auto-unseal")). (The brief mentions the journal: I found the one-time login URL there, `docs/install.md` ("The login URL is in the log"), and no code that logs the passphrase — not exhaustively verified.)

- **Gained:** copies of the *workspace directory alone* are useless (backups, snapshots, an rsync target, a mis-shared folder); host tools no longer index or copy plaintext; nothing decrypted is mounted where the host sees it.
- **Not gained:** anyone with the whole disk or root on the host has `/etc/xbin/xbin.env` and decrypts everything offline. Against disk theft an auto-unseal install gains **nothing** unless `/etc` is on another device. Only manual unseal (or a passphrase from an external secret store) closes that.

The UI should label such an install truthfully: "encrypted at rest; this host can unlock by itself".

### 1.5 What this plan does not cover

Still plaintext on the host after this change, per person or per tile:

- the kept original of every migrated home, until an admin deletes it (owner's rule);
- agent-session transcripts: `data/agent-history/<user>/<tile>/<id>.json` (`internal/term/history.go` (its header), written) — decision 6a;
- per-tile terminal layers `.xbin/term/<key>/upper` (`internal/term/term.go` (the layer's `upper`/`work`)) — decision 6c;
- tile source and work trees (workspace files by nature), logs, prefs;
- tile data **while unsealed** (§1.3) — decision 6b;
- homes on a workspace run **without `--isolate`** (§3.6) and on hosts where the mount cannot be made (§3.7).

Not provided by gocryptfs: protection against an offline attacker who *rolls back* or deletes individual ciphertext files (each block is authenticated; the tree as a whole is not).

### 1.6 A residual: the record has to be in every backup of `data/`

"This person's home is encrypted" is written in two places: the volume
under `homes/.enc/`, and xbind's record in `data/homestore/homes.json`.
With either one a missing volume is noticed and refused. With BOTH gone —
`data/` restored from a copy older than the record (or without it), AND a
`homes/` that is present but has no `.enc/` (an empty disk mounted in its
place, a restore that left it out) — the workspace cannot be told from one
that never had an encrypted home, and such a person is answered "plain":
a first session makes them an empty plaintext home. Nothing is disclosed
and the volume, wherever it is, is not touched; but the person works in
an empty home until somebody notices. The record is small and lives
beside the vault: a backup of `data/` that has the vault has it. (A
dangling `homes/` link is refused for everybody, record or no record.)

## 2. Keys

### 2.1 Derivation — the tile-data path, a label of its own

Tile data today: `resenc.Manager.password(resID)` calls `Barrier.DeriveKey("fs:"+resID)` — HKDF-SHA256 over the vault DEK — and base64-encodes the 32 bytes as the gocryptfs password, fed on stdin (`internal/resenc/resenc.go` (`Manager.password`); `internal/vault/barrier.go` (`DeriveKey`)). gocryptfs wraps its own random master key with that password in `gocryptfs.conf`.

Homes use the same two functions with the label **`home:<account id>:<instance>`**. A volume always belongs to an **account** — to one INSTANCE of an account id, since an id can be deleted and given again (§3.11): the label and the directory `homes/.enc/<account id>.<instance>/` are keyed by the account's id and the nonce the users store gave that account record, never by the id alone, and never by the home key `owner` (the root token's, `internal/term/homes.go` (`HomeKey`, `sanitizeHomeKey`)) — the token is no person and gets no key (§10). For every account today the id *is* the home key (`internal/users/users.go` (`userIDRe`)). Not `fs:home/<key>`: a tile scope named `home` with a resource named after a user would derive the same label (`resLabel`, `internal/broker/resenc_wire.go` (`resLabel`)). New volumes are initialised with `-scryptn 10`, as partition volumes are and for the same reason — the password is already a 256-bit key (`internal/resenc/resenc.go` (`partitionScryptN`)). Measured: init 12 ms, mount 16 ms (default cost: 120 ms each).

The password reaches the hold on an inherited pipe (`-passfile /dev/fd/N`); never argv, environment or disk.

### 2.2 Lifecycle

| Event | What happens |
|---|---|
| **Creation** | Lazily, at the person's first session, as homes are created today (`internal/term/term.go` (`os.MkdirAll(homeDir, 0o700)` and `SeedHome` at every open)): `gocryptfs -init` in `homes/.enc/<key>/vol/`, state `encrypted`. Needs the vault unsealed. |
| **Vault passphrase change** | Nothing. `Barrier.Rekey` re-wraps the DEK and leaves it unchanged (`internal/vault/barrier.go` (`Rekey`)), so every derived password is unchanged — the same as tile data. |
| **Re-keying one home** | Not planned. `gocryptfs -passwd` only re-wraps the master key (the broker already does this for deployments: `internal/broker/deployseed_copy.go` (the `gocryptfs -passwd` re-wrap)); new data keys mean copying into a new volume — the migration engine can do it later. |
| **Account deletion** | Sessions end, the hold ends (key out of memory). The ciphertext is **kept**, as a deleted person's plaintext home is kept today (`docs/auth.md` ("their `homes/<old>` stays on disk")); for a partition holder it moves to `data/orphans/<id>-<uid8>/` (`internal/broker/partitionpeople.go` (the move to `data/orphans/<id>-<uid8>/`)) — the move becomes a rename of `homes/.enc/<key>` as well. **Key destruction is the admin's explicit purge**: remove `gocryptfs.conf` first, then the tree. After that the data is unrecoverable on this disk; copies in host backups remain decryptable with the vault passphrase until those backups are pruned. |
| **Same user id created again** | An **encrypted** home: never the old one — the new account is another instance, with another key and another directory name; the old volume is kept beside it, unopened (§3.11). A **plaintext** home `homes/<id>`: still goes to whoever has the id, as today — WP3 has to decide that case (§3.11, item 4). Deleted ids are remembered (`retiredIds`); refusing to give one again is an open decision (§9.0, 5). |
| **Restore on another host** | Copy the workspace directory (it contains `data/vault/.barrier.json` and `homes/.enc/`), unseal with the passphrase. The derivation is deterministic and `gocryptfs.conf` is self-contained. Not run end to end here. |

### 2.3 A sealed vault

- **Starting a session** for a person whose home is encrypted: refused with "the vault is sealed — an admin has to unseal it before terminals and agent sessions can start (your home is encrypted with it)". `DeriveKey` returns `ErrSealed` (`internal/vault/barrier.go` (`DeriveKey`)); there is no fallback. The launcher learns it before the click from the session's home rule (`internal/term/home.go` (`Manager.HomeRule`)), which gains the reason.
- **Sealing while sessions run** (`POST /vault-seal`, `internal/broker/vault.go` (`apiVaultSeal`)): after `Seal()`, a new `SealHomes` ends every session that holds an encrypted home (with a line in the session saying why), waits for them, and closes every hold. Then `SealResources` as today. The response gains `endedSessions`. (Decision 1.)
- A person whose home is **still plaintext** (not migrated, or no vault) is unaffected by seal state.

## 3. The mount

### 3.1 Why a FUSE mount in a hold needs an overlay on top — measured

Sessions and the hold are **sibling** user namespaces with the same uid mapping (`internal/sandbox/hold_linux.go` (its header, "Sibling user namespaces")). The kernel serves a FUSE mount either to the mounter's kuid only, or (`allow_other`) to the mounting user namespace and its children. Experiment E2, sub-uid mapping, clone attached in a sibling namespace:

| What the session gets | root in session | uid 1000 in session |
|---|---|---|
| clone of gocryptfs, no `allow_other` | works | **EACCES** on everything |
| clone of gocryptfs, `allow_other` | **EACCES** | **EACCES** |
| clone of a **kernel overlay** (`userxattr`, empty lower, upper+work inside the gocryptfs mount) | works | works; files owned 1000:1000 when gocryptfs preserves owners |

The overlay works because overlayfs reaches its layers with the *mounter's* credentials. The kernel accepted gocryptfs as `upperdir`/`workdir` and as `lowerdir` (E1, E3). This is D245's own finding (L5, `plans/wsagent/home-on-untrusted-tiles.md` §4 (review L5)) applied to the real home.

### 3.2 Options compared

| | **A. gocryptfs per person in a hold + kernel overlay** (recommended) | B. gocryptfs on the host, as tile data today | C. one xbind FUSE server for all homes | D. kernel fscrypt | E. LUKS image per person |
|---|---|---|---|---|---|
| Plaintext visible in the host mount namespace | no (measured) | **yes**, at a host path; root tools walk it | no (same hold) | **yes** — an unlocked key opens the files to every process with DAC access | yes (needs a host mount) |
| Needs | user namespaces, FUSE in a userns (as every sandbox root already does: `internal/sandbox/fuseroot_linux.go`), kernel ≥ 5.11 for the overlay | `fusermount3`, and `user_allow_other` in `/etc/fuse.conf` for other uids (`internal/resenc/resenc.go` (`Ensure`: the `user_allow_other` hint)) | as A | ext4/f2fs with the `encrypt` feature turned on by root; not btrfs, xfs, zfs (this dev host's `/home` is btrfs) | real root (`losetup`, `cryptsetup`); xbind runs as an unprivileged user (`deploy/install.sh` (the unit's `User=`)) |
| Processes / mounts | 1 hold + 1 gocryptfs per person **with open sessions**; 1 FUSE mount + 1 overlay (+1 per untrusted tile in use) | 1 gocryptfs per person | 1 process, N mounts | none | none |
| Memory | 30 MB idle, 81 MB after a 4.8k-file checkout (measured) | same | shared | none | none |
| A crash of the server | that person's sessions end | same | **everybody's** sessions end | — | — |
| On-disk format | gocryptfs (documented, `-fsck`) | same | **new, ours** | ext4's | LUKS |
| Speed | FUSE + thin overlay (§3.8) | FUSE | FUSE | native | native |
| Other uids in a session | yes (overlay) | yes with `allow_other` (host-mounted, so every sandbox is a child) | as A | yes | yes |
| Verdict | **recommended** | fails goal 3 and leaks names to host indexers | decision 5 | fails goals 1 (live) and 3; host-dependent. Details unverified here | not possible unprivileged |

Also considered: *mount on the host, clone into a hold, unmount from the host* — needs `fusermount3`, leaves a window with a host mount, and a `kill -9` in the window leaves one behind; rejected. *Sessions' user namespaces as children of the hold's*, so `allow_other` works and no overlay is needed — the clean end state, and a rewrite of sandbox launch (uid maps through two levels, the D18 ucount pin); not now (§9).

### 3.3 Where things live

```
homes/
  <user>/                 plaintext: a home not migrated yet (in use), or the KEPT original
                          of a migrated one (never shown to a session, never written by xbind again)
  .enc/<user>/
     vol/                 the gocryptfs cipher directory (gocryptfs.conf, encrypted names)
     state.json           xbind's: state, since, digests, format version
     lock                 flock'ed by the running hold
data/home-copies/<user>/<id>/meta.json     D245's metadata — stays xbind's, stays here
```

Inside the volume (seen only in the hold): `home/` (the person's home), `work/` (the overlay's work directory), `copies/<id>/{upper,work}` (D245 layers).

Why `homes/.enc/` and not `data/`: an operator may have put `homes/` on another disk (`docs/isolation.md` ("an operator's `homes/` → `.homes`, or → another disk"), tested `internal/vm/vm_linux_test.go`); the ciphertext should land on the disk they chose. `homes/` is masked in every sandbox (`internal/term/binds.go` (the `homes` mask)), never bound into one, skipped by the registry and watcher (`internal/util/util.go` (the skipped names)), git-ignored (`internal/term/homes.go` (`ensureGitignoreLine`)). No user id starts with a dot (`internal/users/users.go` (`userIDRe`)), so `.enc` collides with no home.

Why **not** ciphertext in place at `homes/<user>/`: an older xbind binds that path as `$HOME` and seeds dotfiles into it (`internal/term/term.go` (`os.MkdirAll(homeDir, 0o700)` and `SeedHome` at every open)) — it would write plaintext into the cipher directory and show the person garbage. And the kept original has to stay there for a downgrade (§5.6).

The path **inside a session does not change**: `$HOME` is still `<workspace>/homes/<home key>` (absolute paths in tool configs, virtualenvs and agent project keys keep working). The home key is what `term.HomeKey` answers — for an account that adopted the token's home it stays `owner` (§10) — while the volume on disk is named by the account id. `<user>` in the tree above means the account id for `.enc/`, the home key for the plaintext directory and for `data/home-copies/`.

### 3.4 The hold

One **home hold per person**, started by a new package `internal/homestore` (the terminal manager calls it where it calls `homeBind` today, `internal/term/home.go` (`Manager.homeBind`), `internal/term/term.go` (the `m.homeBind` call of a sandboxed start)). It generalises `sandbox.StartHold` (`internal/sandbox/hold_linux.go` (`StartHold`)), whose init mounted exactly one overlay (`holdMount`):

```
<tmp>/bxhold.<pid>/        private tmpfs (as today)
  cipher/                  bind of homes/.enc/<user>/vol
  vol/                     FUSE, mounted by the init itself: fd=N,rootmode=40000,user_id=0,group_id=0,
                           default_permissions,nosuid,nodev — NO allow_other — served by gocryptfs on /dev/fd/N
                           (exactly how holdFuse starts fuse-overlayfs, hold_linux.go)
  empty/                   lower of "own"
  lower-ro/                read-only bind of vol/home (lower of the copies)
  root/m/own               overlay: lowerdir=empty, upperdir=vol/home, workdir=vol/work, userxattr
  root/m/copy-<id>         overlay: lowerdir=lower-ro, upperdir=vol/copies/<id>/upper, workdir=…/work
```

then pivot into `root/` as today. The socket protocol grows from one byte (`'m'`, `Hold.Mount`) to named requests: `m own`, `m copy <id>` (mounts that overlay on first use), `x copy <id>` (unmount when its last session went), and `raw` — a clone of `vol/` itself, **for xbind's confined helpers only**, never for a session.

- **Why the init mounts FUSE itself, without `allow_other`:** with kernel-level `allow_other`, `statfs` through the overlay returns zeros to *everyone* in a sibling namespace (`df ~` shows 0 bytes); without it, root in the session gets real numbers (measured, E5). Other uids still get zeros — a kernel property (Appendix B).
- **gocryptfs must serve an inherited `/dev/fuse` fd.** The shipped binary does not: as root it ignores the `/dev/fd/N` convention and mounts a new filesystem over that path (measured, E5). A second small patch beside `hack/gocryptfs-patches/0001-…` (skip the direct mount when the mountpoint is `/dev/fd/N`). With the fd handed over, `-allow_other` only switches on owner preservation in gocryptfs (new files belong to the calling uid — measured with a self-mounted volume; **not yet verified with a handed-over fd**, it needs the patch).
- **Owner mode:** stock owner preservation, not `-xbin-single-tenant`. Single-tenant keeps every ciphertext file owned by xbind's uid (measured) and would simplify host-side handling, but it is xbin's own 50 KB patch with an unexplained production EIO in its history (D46, `plans/decisions/D001-D099.md`). People's daily work should run on the upstream path. Cost: in sub-uid mode ciphertext files are owned by sub-uids, as plaintext home files are today, so xbind removes and measures them through `confine` (it already does for layers: `internal/term/holdenv.go` (`removeLayer`)).
- **Lifetime:** reference-counted like D245's (`internal/term/homecopy.go` (`homeCopies.acquire`)): started at the person's first session (or a helper run), ended — pid 1 killed, reaped — when the last reference goes. No linger: a start costs ~16 ms plus a sandbox launch, and a running hold is a key in memory.
- **One hold per volume:** the init holds `flock(homes/.enc/<user>/lock)` for its lifetime (`sandbox.Spec.Lock` exists for this, `internal/sandbox/sandbox.go` (`Spec.Lock`)). A second hold — a second xbind on the workspace — fails at once. tile data's way of finding a stale daemon by its command line (`internal/resenc/daemon_linux.go` (`daemonsOn`)) does not work here: the path gocryptfs is given is the hold's own.
- **Death:** a hold that dies by itself ends its sessions with the reason, as today (`internal/term/homecopy.go` (`homeCopies.watch`)). Core dumps off in the hold.
- **Accounting:** the hold and gocryptfs are outside the session's cgroup leaf, like D245's hold (`plans/wsagent/home-on-untrusted-tiles.md` §11 (review L6c)); encryption CPU is not charged to a tile. Give each home hold a leaf of its own with a memory ceiling (WP2).

### 3.5 How a clone reaches a sandbox

- **Namespace sandbox:** unchanged from D245. `homeBind` returns `sandbox.Bind{Dst: <ws>/homes/<user>, Mount: clone}` (`internal/term/home.go` (`homeBind`)); the init attaches it with `move_mount` on a mount point it walked without following links (`internal/sandbox/sandbox.go` (`Bind.Mount`)). For an encrypted home this is now the path for **both** modes: `own` gets `m own`, a D245 copy gets `m copy <id>`. `Bind.Src` must stop meaning "a host directory to look at" — for a home born encrypted there is none.
- **VM sandbox (Firecracker / QEMU):** the guest gets the home today as a FUSE filesystem over vsock, served by xbind's shim *inside the namespace jail*, which exports the jail's own view (`internal/sandbox/vm/fusefs/fs_linux.go` (its header), `internal/sandbox/init_vm_linux.go` (its header)). The jail attaches the clone like any sandbox and the shim exports it — D245 already runs a guest on a copy this way (`plans/wsagent/home-on-untrusted-tiles.md` §3 (the VM row)). Three hops (guest FUSE → vsock → overlay → gocryptfs); **speed not measured**.
- **Confined helpers** (`internal/confine`): a run gets the `raw` clone as a bind. `confine.Cmd.Binds` are `sandbox.Bind`s (`internal/confine/confine.go` (`Cmd.binds`)), so this is `Bind.Mount` allowed there plus a test.

### 3.6 Without `--isolate`

No sandboxes: a session is a host shell with `HOME=homes/<user>` (`internal/term/term.go` (the unsandboxed start: `HOME=`+homeDir)). There is no namespace to hide a mount in, and D245 already says nothing is protected there (`internal/term/home.go` (its header)). **Homes are plaintext in this mode and the row says so.** An xbind started without `--isolate` over a home that is already encrypted refuses that person's sessions with a text naming `--isolate` — the same stance as pinned backends (`docs/isolation.md` → "Pinned backends and tile deployments") — never a plaintext fallback, never a host mount.

Note `make dev` *is* isolated and unseals with a built-in dev key (`Makefile` (`dev`), `internal/boot/vault.go` (`ResolveVaultMode`, `devVaultPassphrase`)): homes there are encrypted with a key everybody knows. It exercises the path; it protects nothing.

### 3.7 When the mount cannot be made

Encryption is **available** when: isolation is on, the vault is initialised (not `--insecure-vault`/`--no-auth` plaintext mode), gocryptfs with the fd patch is present, and a throwaway hold started at boot succeeds (this probes FUSE-in-userns and `userxattr` overlay, i.e. Linux ≥ 5.11, by doing it, not by version). Where it is not available, homes stay plaintext and in use, and the admin sees why. A home that is already encrypted on a host that lost the ability: sessions refused with the reason.

### 3.8 Speed (measured, E4)

Backing store tmpfs, so this is pure overhead — the worst ratio there is. Seconds; 4,823-file / 73 MB source tree.

| Workload | plain tmpfs | gocryptfs only | **overlay + gocryptfs** | D245 copy (reads from lower) |
|---|---|---|---|---|
| untar the tree | 0.09 | 1.19 | 1.46–1.63 | — |
| `git init && add -A && commit` | 0.62 | 2.29 | 2.86–3.08 | — |
| `git status`, warm | 0.01 | 0.08 | 0.08–0.09 | 0.09 |
| `find` over 14.5k files | 0.03 | 0.29 | 0.27 | 0.29 |
| `grep -r` over the tree | 0.07 | 0.43 | 0.36–0.43 | 0.57 |
| `cp -a` the tree | 0.11 | 1.73 | 1.91–2.44 | 2.34 |
| 1000 × create+fsync+rename | 0.03 | 0.17 | 0.25–0.28 | 0.31 |
| `rm -rf` 19k files | 0.17 | 1.11 | 1.15–1.23 | — |

Sequential through the overlay: ~750–900 MiB/s write, ~1.6 GiB/s read. sqlite, 300 commits: 0.23 s (rollback journal), 0.04 s (WAL). Reading: about 3–4 thousand file creations per second on one thread; the overlay adds 20–35 % to creation-heavy work and nothing measurable to reads. Not measured: `npm install`, a real disk, concurrent sessions, the VM path, kernels other than 7.2.

### 3.9 As built (WP0–WP1), where it differs from §3.4

The design of §3.4 stands; these are the places the code had to differ, and
why.

- **gocryptfs is started after the pivot, and everything it needs is in the
  hold's root.** §3.4 drew `cipher/` and `vol/` beside `root/`, outside the
  root the hold pivots into. gocryptfs opens its cipher directory BY PATH
  on every root-level operation, so the path must exist in the root it
  runs in. The hold's root is `/proc`, `/dev/null` (gocryptfs exits
  without one), `/c` (the cipher directory, a bind), `/v` (the volume),
  `/e` (the empty lower), `/m` (a small tmpfs: overlays at `/m/o/<name>`,
  read-only binds of their lowers at `/m/l/<name>`). The binary is opened
  before the pivot and run through `/proc/self/fd`; its environment is
  empty (xbind's own may hold the vault passphrase).
- **`-xbin-fuse-fd`**, not a silent skip of the direct mount: the patch
  adds a flag, passed on every run, so a stock binary exits on the unknown
  flag instead of mounting (§0.3, `hack/gocryptfs-patches/0002`). The
  password is `-passfile /proc/self/fd/N`, the read end of a pipe.
- **An overlay's directories are named to the kernel by fd.** `upperdir`
  and `workdir` are `/proc/self/fd/N` of directories the init opened
  beneath the volume one component at a time without following a link
  (`holdDir`): a link planted where an overlay's directory should be is
  refused, never followed. Two overlays whose upper or work directories
  lie in one another are refused before the kernel is asked.
- **The socket's requests**: `m` (D245's one overlay, as before), `m <name>`,
  `raw`, `o <json>` (mount another overlay), `x <name>` (unmount one). A
  hold of one overlay answers every message with a clone, as it always
  did, so xbind's side never sends it a stack request (`errNoStack`).
- **Creating a volume is a run of its own** (`sandbox.InitVolume`):
  `gocryptfs -init` in a hold's namespaces, nothing mounted. Opening a
  volume never creates one: an empty or missing cipher directory is
  refused.
- **Owner mode**: `-allow_other` (owner preservation) only where the hold
  maps more than one uid (§0.3).
- **`Bind.Src`** of a mount bind is not looked at by `sandbox.SubMode`
  (a VM's exports); the namespace init never looked at it.
- **D245's layer location** is `term`'s `layerAt` — the one function that
  says where a layer's upper and work directories are; WP4 gives it its
  second answer.

### 3.10 As built (WP2): `internal/homestore`

A package with tests and a probe. Wired into the terminals by WP3 (§3.12).

*(Read with §3.11: the review changed the names, the meaning of "plain",
the seal and the sweep. Where the two differ, §3.11 is the code.)*

**On disk.** `homes/.enc/<account id>.<instance>/` holds `vol/` (the
cipher directory), `state.json` (`{"v":1,"state":"encrypted",
"account":"<id>","instance":"<32 hex>","since":…,"born":true}` — the
account and instance the key was derived for, so a directory renamed by
hand is noticed) and `lock`. `StateOf` answers plain (no directory AND no
entry in xbind's record, §3.11), migrating or encrypted; a directory that is
there with no `state.json`, one that does not parse, a state or a format
it does not know, another account's, a link or a file in its place, or
`encrypted` without a volume, is `ErrStateUnreadable` — the person's
sessions are refused with the reason, and neither `Acquire` nor `Create`
gets past it or changes anything.

**Birth** (`Create`). For an account with NO home: it refuses an existing
`homes/.enc/<id>` of any kind and an existing `homes/<id>` (a link there
counts) — a plaintext home is migrated, never shadowed by an empty volume.
The volume is made under `homes/.enc/.new-<id>-<random>/` by
`sandbox.InitVolume`, its `state.json` and `lock` written, and the
directory given its name by ONE rename that replaces nothing
(`RENAME_NOREPLACE`). §2.2 had `gocryptfs -init` run in place; that leaves
a window in which `homes/.enc/<id>` exists without a state, which by this
document's own rule refuses that person for good. A creation that fails
removes the files it made, each by name; a directory with anything else
in it is left whole. A stale `.new-…` from a crash is no home (no account
id starts with a dot) and is cleared at the next boot by its name and its
marker (§3.11).

**Opening** (`Acquire` → a `Lease`). Per account, under that account's
lock: state must be encrypted; the host must be able (`Available`); the
volume's `lock` is flocked (waiting up to 3 s for a hold that is just
ending, then "this home is already being served"); the key is derived and
put on a pipe; the hold is started with the `own` overlay (`Upper: home`,
`Work: work`, an EMPTY lower) in its cgroup leaf. Leases are counted; the
last `Release` ends the hold and returns once it is reaped. Concurrent
opens share one hold. A hold that dies by itself is reported once
(`Options.Ended`) and replaced at the next open — also at one that comes
before the report is done; the sessions to end are those whose lease is
`Done`. `Seal` bumps an epoch, ends each person's sessions
(`Options.EndSessions`), then their hold whether or not a session is
left; an open that was starting a hold across the seal closes it again.

**Where the key is** — in the package's own words, `doc.go`. In short:
derived in xbind at the first lease (32 bytes and their base64 text: the
two buffers xbind owns are overwritten once written — which is not every
copy, §1.2), then only in a pipe the hold's init passes on and
never reads, then in gocryptfs (non-dumpable, core limit 0, no swap where
it has a leaf) until the last lease, a seal or a death kills it. Never an
argument, an environment variable or a file. The hold's init gets a
three-variable environment of its own, gocryptfs an empty one: xbind's
may hold `XBIN_VAULT_PASSPHRASE`.

**The cgroup leaf** (`CgroupLeaf`): `home-<id>.<instance>` under xbind's delegated
subtree, `memory.max` 1 GiB (`HoldMemMax` — this document's §3.4 asked for
a ceiling and named none; the number is the build's, far above the
measured use, and reaching it ends that one person's sessions),
`memory.swap.max` 0. Without delegation the hold runs in xbind's cgroup,
as D245's do.

**Availability** (`Probe`, `Available`; §3.7). Static: sandboxes on, a
vault (`Options.NoVault` carries boot's reason for none), user namespaces,
`CheckGocryptfs`. Then by doing it: a throwaway volume under
`homes/.enc/.probe-<random>/` — on the filesystem homes live on, with a
random password of its own, so it works while the vault is sealed — is
created, mounted with the `own` overlay, and xbind itself makes a
directory, writes, renames, reads and removes a file through a clone.
xbind works through a clone only there, never in a person's home. The
throwaway is removed by a walk that cannot leave it (`os.Root`) and that
refuses any directory without the probe's name, place and marker file.

**What it removes** (`TestNothingOfAPersonsIsRemoved` holds the list, by
a `removes-ok:` reason on each call): a failed `Create`'s own files; the
probe's throwaway volume and the probe's own test file inside it; its
cgroup leaf. One rename: the new volume getting its name, replacing
nothing. Nothing else — no volume, no plaintext home, no home copy, on no
path.

**For WP3**: §3.11, "What WP3 has to do with this" — the list written
before the review is replaced by it.

### 3.11 After the security review (2026-11-27) — as built, where it differs from §3.9 and §3.10

The review of `d2dbcab1` found one High, four Mediums and nine Lows. Each
fix was seen to fail first with its rule taken out (the log of those runs
is kept with the branch's notes). Where this section and an earlier one
disagree, this one is the code.

**Whose a volume is — an account's INSTANCE.** A user id is a login name
and can come again: an account is deleted, another is made under the same
id. xbind never deletes the first one's volume, so at `homes/.enc/<id>`,
keyed by `home:<id>`, the second person would have opened it. A home is
now an `Account{ID, Instance}`: the id and the nonce the users store gives
each account record once (`users.User.UID`, 32 hex digits, minted by
`EnsureUID`; partitions are keyed by it for the same reason). The volume's
directory is `homes/.enc/<id>.<instance>/`, its key label
`home:<id>:<instance>`, and `state.json` says both. Another account of the
id does not find the volume (its own name is another), derives another
key, is answered "plain", and gets a volume of its own BESIDE the old one;
`Kept(a)` lists the volumes of other instances of the id. A directory
renamed by hand to pass for the new account's is refused — "a kept home
of a deleted account" — and one whose `state.json` was rewritten too is
refused by gocryptfs ("Password incorrect": the key is the instance's;
`TestHomeOfAnotherAccountWithTheSameID`, on a real volume). The old volume
is never opened, moved or deleted. An account without an instance is
refused (`ErrStateUnreadable`, wrapping `ErrHomeDetached` when a volume or
xbind's record names the id under another instance) — never a volume keyed
by the id alone, and never "not an account": `ErrNotAnAccount` is the root
token's `owner` and ids that are no account's at all, and the terminals
read it as "the plaintext home, as always" (the confirm-review, below).

**Ids that come again** are also remembered where they are deleted:
`users.Store.Delete` writes the id's tombstone (`retiredIds` in
`data/users.json`: when, and the deleted account's uid) in the write that
deletes the account. REFUSING to give such an id to a new account is built
(`RefuseRetiredIDs`: `Upsert` of a new id and `UpsertInvited` answer "this
id belonged to a deleted account", the API 409) and **switched off** —
§9.0, decision 5.

**"Plain" needs two silences (M3).** `StateOf` answered "plain" for a
missing `homes/.enc/<id>`: with `homes/` on a disk that is not mounted, a
person whose home is encrypted would have been given an empty plaintext
home on the root disk. Now xbind keeps its own record of the homes it
keeps encrypted OUTSIDE `homes/` — `data/homestore/homes.json`, written
when a home is born and repaired from a volume it had lost track of — and
"plain" is answered only when neither the volume nor the record exists. A
record without its volume ("is homes/ on a disk that is not mounted?"), a
record that cannot be read, and a `homes/` that is no longer the directory
it was when xbind started (device and inode of what the path resolves to)
are refused with the reason. An unreadable record is never rewritten.

**A seal lets nothing in (M2).** An open on a hold that already ran did
not look at the seal and got a live lease. A hold now carries the epoch it
was started in and is leased in no other; `Seal` sets a flag before the
first session is ended, under which nothing is opened or created; and it
waits for an open that was starting a hold (which ends it again) before
it returns. `Seal` returns `(accounts, ended, err)` and `Close` an error:
every hold that could not be ended (L1) — `sandbox.Hold.End` kills the
init, waits 15 s, kills again, waits again, and answers an error when the
process is still there; the home's cgroup leaf is emptied with
`cgroup.kill` as well.

**The probe's "no" is asked again (M1b)** after a wait that doubles from
5 s to 5 min; a "no" that follows from how xbind was started (no
sandboxes, no vault, no binary) is kept. It is never an answer about a
home that IS encrypted: `StateOf` does not ask it, and `Acquire` on such
a host is refused ("is not opened any other way").

**What a killed xbind left (L9)** under `homes/.enc` — a probe's volume, a
volume whose creation never got its name — is cleared at boot, once,
before the first probe. Only an entry whose NAME is a probe's or a
creation's (`.probe-…`, `.new-…`: a home's name starts with an account
id, which never starts with a dot), that is a real directory and not a
link, AND that holds the marker file only those have (`Create` writes it
first and takes it out before the volume gets its name; a named volume
never holds it at its top). A creation goes file by file, by name, and
stays whole if anything else is in it. `TestSweep` plants both markers
inside a real home, links with the names, and directories with the name
alone: none is touched.

**The hold (H1, M1, L1, L2, L6; and the review of that fix, M-1, L-1,
L-2).** Every request on the hold's socket carries an id that the answer
echoes, so a late answer can never be taken for a later request's. A
request that only READS the hold's state — a clone — and is not answered
in time is abandoned: the caller gets the error, the hold and its
sessions go on, and the late answer is drained and its clone closed. A
request that CHANGES the stack (`o`, `x`) and is not answered in time
ends the hold; so do a socket error, a malformed answer, an id that is
neither the request's nor an abandoned one's, a missing or unexpected
mount, and a fifth unanswered clone in a row. Every clone is checked to
be what was asked for: the root's device — its mount's superblock's
alone, so the volume never passes for an overlay — and inode.

**xbind's own process never asks a FUSE server a question without a
bound** (the hold review's M-1: a fuse-overlayfs that had stopped
answering held `Mount`, and the layer's lock with it, for good). The
places where xbind touches a clone or a volume itself, and how each is
bounded:

| Where | What it asks | Bound |
|---|---|---|
| `checkClone`, for `Mount`, `MountOf` and `Raw` | the root's device and inode | `statx` with `AT_STATX_DONT_SYNC`: the kernel's own knowledge, no request to gocryptfs or fuse-overlayfs (`TestHoldServerThatHasStopped`, `TestHoldStackServerThatHasStopped`, `TestHomeCopyServerThatHasStopped`: the server SIGSTOPped, the call returns at once) |
| the request for a clone itself | the hold's init | `holdWait`, then abandoned |
| homestore's probe: mkdir, write, rename, read, remove through a clone of its OWN throwaway volume | gocryptfs | a goroutine given up after `probeWait` (20 s), the hold ended, which fails what waits (`TestHomeProbeServerThatHasStopped`) |
| `Create`, the sweep, `removeProbe`, `state.json`, the record | the ciphertext directory on the host's filesystem | not FUSE |
| sizes, copies, forget (WP4, WP5) | the volume | confined runs with their own timeouts — never xbind itself |

**Ending a hold kills its server itself.** A stack's init works in the
volume for `o` and `x`, and an init waiting for an answer its server has
already taken is woken by no signal, SIGKILL included; the kernel kills
the namespace's other processes only once the init has gone. So a
gocryptfs that stopped answering after taking a request kept the killed
init, itself and the key alive. The init now hands xbind a pidfd of its
FUSE server with its first message, and `End` — and a request that
fails — kills the server through it as well: the connection is aborted
and the init dies (`TestHoldEndKillsTheServerItself`). This was found as
a flake (7 failures in 60 runs without it, none in 60 with it).

**What a launch makes on the host** is at no fixed or guessable path: the
base directories are `MkdirTemp` under a directory only xbind can write
(`<runtime dir>/xbin-<hash>/sbx` — `/run/xbin/…` under the shipped unit,
whose `RuntimeDirectory=xbin`, 0700, is already there: `deploy/` needs no
new line; `$XDG_RUNTIME_DIR/…` for a user's install; `$TMPDIR` only for
an xbind started by hand from a bare shell, from cron or in a container).
What a crash leaves there is an empty directory that a later boot removes
by an exact, owned pattern — only a boot that is ALONE in the directory:
every process using it holds a shared flock on it and the sweep needs
the exclusive one, since one process's leftover is another's live mount
point (L-1). The run directory's own temp fallback, `$TMPDIR/xbin-<hash>/
run`, is used only when it is this user's own; otherwise a private one
beside it (L-3). gocryptfs keeps four capabilities (six with sub-uids)
and `no_new_privs`, and is non-dumpable across its changes of ids.

**The raw volume** is reached through `confine.MountedVolume` and no other
way: `Lease.RawVolume` takes a token only `internal/confine` can make.

**A copy of an encrypted home is refused** until WP4: `term.Manager.
EncryptedHome`, asked in `homeBind` where a D245 copy is about to be made.
The old way would put a plaintext lower and a plaintext upper on the host.
WP3 wires it (§3.12), and refuses such a session earlier still, before
anything is made. (Since §3.16 there is no copy — D255 gives a fresh home,
which for an encrypted home is kept in its volume — and `EncryptedHome`
is removed.)

**The build (L3, L7; the re-review's B).** The release's gocryptfs — the
binary that holds people's keys — is built from pinned inputs or not at
all. Sources: gocryptfs v2.6.1 and go-fuse v2.8.0 by module hash and
commit. Builder image: `docker.io/library/golang:1.26.11-alpine3.24` by
digest `sha256:ecb67f987aa1a57794c91d19ade7ae0209f2f0f5496aaef9e6ae85ddf92d02ab`
(the image index, so it holds for amd64 and arm64; looked up 2026-11-27 —
what `golang:1.26-alpine` named that day; it was 1.26.3-alpine3.23 until
the confirm-review asked for the newest 1.26.x). The helpers' key and CI's
cache key include `hack/applypatch/main.go`, which applies the patches in
the build. **Still not run through docker** with this image: the machine
it was moved on has no network for containers.
Nothing is installed into the image: the patches are applied by
`hack/applypatch` (the standard library, compiled by the image's go) — it
was `apk add patch`, whatever the mirror had that day; the applier was
checked to leave exactly the trees `patch -p1` leaves for all three
patches. `deploy/publish-release.sh` and `hack/publish-helpers.sh` set
`GOCRYPTFS_REQUIRE_PINNED=1`: a missing digest, another image, an
unpinned source version or a local build then FAIL, and the patch's own
test (`TestAsUserKeepsUndumpable`) must run and pass. `hack/check-pins.sh`
(a guard of `make check`) fails on a missing pin, a moving tag, an `apk`
line, or a release script without the flag. **Not run through docker**
(containers on the machine this was built on have no network): the local
path was. CI's job `homes` runs `make gocryptfs-patch-test homes-check`:
the patch's test required, then the hold and homestore tests with their
prerequisites REQUIRED — a missing userns, FUSE, patched or stock
gocryptfs, fuse-overlayfs or rootfs fails instead of skipping; where the
runner gives no delegated cgroup, the job's summary says that the no-swap
check did not run. The job has not been seen on a runner.

**The seal's accounting (the re-review's A).** `Seal` returns nil only
when nothing that could hold a key is left:

- every failure to end a hold is NOTED in the Store (`stuck.go`), whoever
  met it — a release, the seal itself, or an open that raced the seal and
  ended the hold it had started (that one used to be dropped, and the seal
  said "done"). The seal reads the notes after its wait. An account with
  such a note is not opened and gets no new volume (`ErrHoldStuck`) until
  its process is seen to be gone — looked at again at every question,
  never forgotten; `Stuck()` and `Problems()` list them for an admin;
- a home's CREATION is in the same accounting as an open that starts a
  hold (`join`): it derives the key and runs `gocryptfs -init`. A seal
  waits for one under way and refuses one that comes after it began; a
  creation whose run could not be ended is noted like a hold
  (`sandbox.HoldStillRunning`);
- seals can overlap (a `Seal` and xbind's `Close`): "sealing" is a count
  under the lock, so the one that finishes first does not open the door
  for the other.

**The lock (the re-review's E).** gocryptfs holds the volume's lock
itself, as its own descriptor, for its own life — not only the hold's
init: a gocryptfs stuck in the kernel can outlive its init, and nothing
may start a second server over its cipher directory meanwhile
(`TestHoldStackGocryptfsHoldsTheLock`, with a duplicate of gocryptfs's
very descriptor). The refusal says "still held".

**An account that lost its instance (the re-review's C).** If
`users.json` loses an account's uid — restored from an older copy, or
rewritten by an xbind that does not know the field — `EnsureUID` would
mint a new one, and the person would silently get a fresh, empty volume
beside their real one. So:

- a volume `homes/.enc/<id>.<other instance>` that NO TOMBSTONE explains
  is this account's own home under an instance its record has lost. The
  account is refused (`ErrHomeDetached`: "this account's encrypted home
  belongs to an earlier record of the account … an admin re-attaches
  it"), nothing is made, and the volume is listed (`Detached`, `Volumes`);
- a volume a tombstone DOES explain (`Options.Retired`, wired to
  `users.Store.WasRetired`) is a deleted account's kept home and does not
  stand in a later account's way. A tombstone keeps EVERY uid its id has
  had, not the last one;
- nothing is adopted by guess — no "the home is older than the account";
- WP3 asks `Detached(id, "")` BEFORE it gives an account without a uid
  one, and gives none while that answers anything. As built after the
  confirm-review: the asking is not each caller's — `users.Store.EnsureUID`,
  the one way any record gets a uid (the partitions' first use and their
  re-adoption at boot included), asks its guard first, and boot wires the
  guard to `Detached(id, <the uid it would give>)`. An adopted uid that IS
  the volume's instance passes (that is the record getting its own back);
  any other is refused, and the record stays without one;
- `Detached` counts what xbind's record lists, too: a volume whose
  directory is not there (an operator's `homes/` back without it) names
  the id's lost instance as well as one on disk does.

What v0.3.79 does to `users.json` (read from its source): it reads the
file into structs of the keys it knows and rewrites it from them at its
next change. It knows `uid` (partitions, since v0.3.66) and writes it
back; it does not know `retiredIds`, and drops it. So a downgrade to
v0.3.79 and back keeps every account's instance and loses the
tombstones: a deleted account's kept volume is then unexplained, and a
LATER account under that id is refused until an admin says what the
volume is. An xbind older than v0.3.66 drops the uids too, and every
encrypted home meets the refusal. The refusal's text names both causes.

**State cells, as decided (the re-review's D).** For an account with no
volume directory of its own:

| xbind's record | `homes/` | answer |
|---|---|---|
| lists the account | anything | refused: its volume is not there |
| any, or lost | a link that dangles (at boot or later) | everybody refused |
| any | not the directory it was at boot | everybody refused; "put it back, or restart xbind" |
| there (readable or not) | present, no `.enc/` | everybody refused: not the disk it was |
| readable, does not list the account | `.enc/` present | plain |
| cannot be read | `.enc/` present WITH xbind's marker | by the disk: plain; the record is a standing problem (`Problems`), never rewritten |
| cannot be read | `.enc/` present without the marker | refused |
| lost | present, no `.enc/` | **plain** — the residual of §1.6 |

`migrating` is a state this release never writes: it is what a later
release's migration leaves and a downgrade to this one meets. It resolves
to the plaintext home; the partial volume is never opened or touched.
`ErrNotAnAccount` (the root token's `owner`, and an id that is no
account's) is no refusal: its home is plain and untouched. An account id
with no instance is never that (above).

**What WP3 has to do with this.**

1. The instance is `users.EnsureUID(id, "")` — whose guard asks
   `Detached` first (above). Never adopted by guess.
2. `Options.Retired` is `users.Store.WasRetired`.
3. `StateOf` refuses (`ErrStateUnreadable`, which `ErrHomeDetached`
   wraps) → the session is refused with the reason. Never the plaintext
   bind, never `Create`. `ErrNotAnAccount` → the plaintext home, as today.
4. `StatePlain` and **no** `homes/<id>` → `Create` when `Available()` is
   nil; sealed → refused; unavailable → plaintext as today, labelled.
5. `StatePlain` and `homes/<id>` **exists**: today that directory goes to
   whoever has the id — also to a new account made under a deleted one's
   id (§2.2). This is the one place left where a deleted person's home
   reaches the next person, and it is WP3's to decide (refuse when the id
   has a tombstone; an admin hands it over explicitly).
6. Every session watches its own `Lease.Done()`; `Options.Ended` and
   `EndSessions` are wired to the terminal manager.
7. `Seal` runs from `apiVaultSeal` after `barrier.Seal()`; its error goes
   into the response, and `Problems()` into the admin console and
   `bx doctor`, for as long as it answers anything.
8. `term.Manager.EncryptedHome` is wired to `StateOf` (removed with
   §3.16: nothing is refused for it any more); `Probe` runs at
   boot with boot's own `Isolated` and `NoVault`.
9. Before a release: the docker build of gocryptfs and the `homes` job
   seen to run; the kernel matrix (§8.1 test 13).

### 3.12 As built (WP3, 2026-11-27): the terminals

**One question per session.** Every terminal and coding-agent session —
`ServeWS` and `OpenAgentWith`, a restart and a resume included, VM or not —
goes through `term.Manager.prepare` and, isolated, `sandboxShell` →
`homeBind`: the only two places a home is made or bound. `prepare` asks
`homestore.Policy.Look` (nothing made, nothing opened) before it makes
anything; `homeBind` asks `Policy.Open` (born encrypted when new, a lease
when encrypted) where the sandbox is built. Plaintext: `MkdirAll` +
`SeedHome` + the real-home bind, exactly as before. Encrypted: no host
directory, `Bind{Dst: <ws>/homes/<key>, Mount: <clone of own>}`, the lease
released by the sandbox's cleanup on every path (200 open/close cycles in
`TestEncHomeLiveCycles` leave no lease, hold or gocryptfs). The root token
(`UserID == ""`) is never asked about: its `homes/owner` is the plaintext
home, as ever.

**Where the spec was silent — each choice fails closed:**

- *A home judged encrypted at `prepare` and not at `homeBind`* (the switch
  or the probe changed mid-start): refused, "start it again" — never a
  plaintext directory made in its place mid-start.
- *A vault that is LOCKED* (no barrier set up yet, no env passphrase) is
  treated as sealed: a new account's first session is refused until an
  admin sets the vault up. Only `--insecure-vault`/`--no-auth` mean "no
  vault passphrase" (plaintext, with the notice).
- *A new account's first session on a tile it has not trusted* (a D245
  copy): refused, as a copy of an encrypted home is — the home would be
  born encrypted, and a copy of it cannot be made until WP4. It is not
  born plaintext to make the copy possible. (Since §3.16: it is born
  encrypted, and the tile's fresh home is made inside it.)
- *`Look` says what `Open` would meet* (an unmountable host, a sealed
  vault) so the launcher's home rule and `GET /agent/signins?tile=` carry
  the refusal before the click.
- *Without `--isolate`* an encrypted home is refused twice: by the policy,
  and by `prepare` itself (a host shell's `HOME=` is never a volume's
  path).
- *A uid for an account that has none* is given (through `EnsureUID`, which
  asks `Detached`) only for the birth of an encrypted home: a workspace
  that never creates one keeps `users.json` as it was.
- *Seeding* a new encrypted home's dotfiles is at its birth only (the
  session that created it), by a confined run with a clone attached at
  `/home/new` and the skeleton bound read-only: missing names only, mode
  0644. A plaintext home is still seeded at every open, as before. A failed
  seed is a warning, as a plaintext home's is.
- *A session on a dead hold* is ended twice over: by its own watcher on
  `Lease.Done()` and by the store's `Ended` (sessions whose lease is
  done); the seal's `EndSessions` ends the sessions on each open home
  first, with the seal's reason, and waits for them (20 s).
- *§3.11 item 5 (a deleted account's PLAINTEXT home reaching a later
  account of the id)*: NOT changed in release A. Refusing it needs a way
  for an admin to hand a kept home over (release B's) or it is a dead end
  for a person re-added under their own id; refusing reused ids is the
  owner's open decision (§9.0, 5), and the switch for it stays off. An
  encrypted home never reaches a later account (it is per instance).

**The seal.** `POST /vault-seal` calls `Store.Seal` after `barrier.Seal()`
and before `SealResources`; its answer gains `endedSessions`, and
`homesError`/`homesStuck` when a hold would not end (also in `GET
/alerts`, kind `homes`, for as long as it is there; `bx vault seal` exits
non-zero). `Store.Close` runs at xbind's shutdown.

**Words.** A session row's `home` gains `encryption` ("encrypted" | "not
encrypted yet" | "not encrypted" — the root token's) and `encryptionWhy`,
shown as an element of its own (the status bar's lock chip); a home born
for a session says so in its first lines; `GET /api/xbin/homes` and `bx
homes status` list every person; `GET /alerts` carries
`homes-not-encrypted` while new homes are not born encrypted. The iOS app
decodes `home` leniently (`mode` only) and is unchanged.

**The switch** is `--homes-encrypt auto|off` / `XBIN_HOMES_ENCRYPT`, the
`--tile-deployments` layering (flag > env > default).

**VM sessions** follow §3.5: the jail attaches the clone and the guest's
export serves it (`TestEncryptedHomeVM`, on KVM). Speed not measured.

**Found while building, for the security review:** a session that ends
within 10 s of its start has its last 2 KiB of terminal output written to
xbind's log (`pump`, since before D254) — what it showed on its screen,
which can be a home's content. And an agent's transcript
(`data/agent-history`) is plaintext (§1.5, decision 6a, WP9).

### 3.13 After the security review of WP3 (2026-11-27)

Each fix seen red first (the branch's red-run log).

- **F1 — a session's output in xbind's log.** A session that ended within
  10 s had its last 2 KiB logged, and an exit 127 / VM 125 copied 400 bytes
  into the admins' sandbox failure record — `cat ~/secret; exit` put a
  home's plaintext in the journal. Nothing a session printed is logged or
  recorded now (`term.diedAtStart`, `sbxExited`): when, how, how fast. The
  init's error and the `[sbx]` trace go to the same terminal a program
  writes to, and a program can print the same words, so no line of it is
  trusted as xbind's: they stay on the person's screen. (A separate
  channel for the init's own error is possible — the init could write it to
  a descriptor of its own that the entry never inherits — and was not
  built: it changes the launch path, which another branch is working on.)
- **F2 — the plaintext seeding wrote through a link** (fixed on master,
  b4b2da8d: one exclusive create inside the home); merged here.
- **F3 — a uid given before the guard.** The proxy step's re-adoption of
  partition uids ran before the guard was installed. The guard is installed
  where the users store is opened (`stepAuthUsers`), and `EnsureUID`
  without a guard refuses (`users.ErrNoUIDGuard`) in a workspace that has
  `homes/.enc` or the record (`TestTheUIDGuardIsInstalledWithTheUsersStore`
  runs the boot steps).
- **F4 — a plaintext home beside a volume.** `prepare` made `homes/<id>`
  for a look's "plain, new" without the account's lock while another
  session's start created the volume. A new plaintext home is born by
  `Store.BirthPlain`, under the account id's lock that `Create` takes too,
  and refused when a volume of the id appeared
  (`TestPolicyPlainBirthAndCreateAreOneAtATime`, held deterministically).
- **F5 — an account replaced between the look and the open.** Every look
  and open is pinned to the account the request was authenticated as
  (`homestore.Pin`: the record's uid and creation time, from the request's
  own snapshot); a change refuses, also one between the uid's giving and the
  creation (`TestPolicyPinnedToTheAccount`).
- **F6 — the seal one account at a time.** Every account's sessions and
  hold are ended at once; the whole is bounded by the slowest (about 50 s,
  plus a release still ending a hold); `bx vault seal` waits 5 minutes and,
  if it stops waiting, says the vault IS sealed (the barrier first).
- **F7 — the switch off still probed.** With `--homes-encrypt=off` no probe
  runs at boot unless a home is encrypted already; then at its first open,
  off the volume's lock. The log says what is true.
- **F8, notes (a)** — docs: what stays plaintext outside the home
  (transcripts, the dev layer, xbind's log of session metadata); `--dev`'s
  homes are labelled as encrypted with a public key (`Home.DevKey`).
- **F9 — a home without its dotfiles for good.** A home is seeded at any
  open whose record does not say it is (`recordEntry.Seeded`, so xbind
  never reads the home to know), and the script never writes a name that
  is there: its bytes go into a file of its own that is then linked to the
  name (`seedScript`, run by a shell over a directory in a test).
- **Note (b)** — a plaintext home born here keeps the reason it was born so
  (`data/homestore/plain.json` — not the encrypted homes' record, whose
  existence says "this workspace keeps encrypted homes").
- **Note (c)** — the probe is never run where somebody waits: callers read
  its last answer, a stale "no" is looked at again in the background, one
  look at a time (`TestNobodyWaitsForAProbe`).
- **Note (d)** — `Store.Close` refuses every open from its first step on,
  for good, and runs after every listener is closed.
- **Note (e)** — measured, §1.2 ("A descriptor open across the seal").

### 3.14 As built (WP5a, 2026-11-27): the migration engine

*Superseded by D262 (2026-11-29, §0.0): there is no migration. Kept as the
record of what was built, reviewed and removed.*

D256. One account's plaintext home moved into its volume, when an admin
asks, for an account with no live session. Where this section and §5
differ, this one is the code; §5 is annotated where it was departed from.

**What is built, and where.**

| Piece | Where |
|---|---|
| the digest, the preflight, the copier — bx's hidden `__treesum <dir>`, `__homecheck <dir>`, `__homecopy` (its spec on stdin) | `internal/hometree` (`TreeSum`, `CheckTree`, `CopyTree`, `Main`); `cmd/bx/hometree.go` |
| the engine: preflight → space → xattr probe → volume (`migrating`) → copy → both digests → the hold ended, the ciphertext synced → the flip | `internal/homestore/migrate.go` (`Store.Migrate`), `Policy.Migrate` (policy.go) |
| the sessions' hold on a plaintext home (for the flip) | `internal/homestore/plain.go` (`usePlain`, `Policy.UsePlain`), taken in `term.Manager.prepare` (`usePlainHome`, enchome.go) |
| the last run's note per account | `internal/homestore/notes.go`: `data/homestore/migrations.json` |
| the trigger and the list | `POST /api/xbin/homes/{user}/migrate`, `GET /homes`'s new fields (`internal/boot/enchomes.go`); `bx homes migrate <user>`, `bx homes status` (`cmd/bx/homes.go`) |
| a kept original at its account's deletion | `broker.Broker.KeptHome` → `homestore.Store.KeptOriginal`; `moveToOrphans` leaves it |

**On disk.** As built in §3.10–§3.11, not §5.1's `homes/.enc/<user>/state.json`:
the state is `homes/.enc/<id>.<instance>/state.json`, format 1, which gains
one ADDITIVE field — an xbind of release A reads it as before (json
ignores the field): `migration: {source: "homes/<id>", started, full?,
digest?, verified?, kept?: {path, bytes, allocated, entries, since}}`.
`readState` refuses a migration whose source is not `homes/<that id>`, and
an `encrypted` state with a migration and no digest (the flip writes both
at once: such a file is no flip's). xbind's record (`data/homestore/
homes.json`) gets the entry at the flip, after the state — as for a born
home, StateOf repairs it after a crash between the two.

**The order, and why a crash is safe at every instant.**

1. *Preflight* (`bx __homecheck`, the home bound read-only at `/mnt/home`,
   the file capabilities): counts, logical and allocated bytes, an estimate
   of the ciphertext (a block per directory and per file, 32 bytes per
   4 KiB of content; holes stay holes), every refusal with its path — a
   mount beneath (another `st_dev`; not walked into), a `user.overlay.*`
   (or `trusted.overlay.*`) xattr, a 0:0 character device, any device node,
   an owner or group the run's user namespace does not map (shown as the
   overflow id) — and each distinct xattr the copy would carry with its
   first entry. The run reports the root's device and inode; xbind compares
   them with its own `Lstat` of `homes/<id>` (a bind follows a link that is
   swapped in), and again in the copy's and the source digest's runs.
2. *Space* (§5.4): `statfs` of the filesystem of `homes/.enc` (or `homes/`);
   needed = the estimate, less what a partial volume already holds
   (`confine.DiskUsage` of its cipher directory); refused unless
   free − needed ≥ max(MarginPercent % of the filesystem, MarginMin) —
   10 % and 5 GiB unless the caller says (`MigrateOptions`; the next
   package makes it a workspace setting).
3. *The xattr probe* — new, not in §5: each distinct xattr is set, with
   its first entry's value, on an entry of the same kind in a THROWAWAY
   volume (`homes/.enc/.probe-…`, a random password, removed as the
   availability probe's; `Store.throwawayVolume`), and READ BACK. Measured
   on this rig: gocryptfs as the hold mounts it refuses POSIX ACLs
   (`system.posix_acl_access`/`default`: EOPNOTSUPP) — and takes
   `security.capability`, lists it, and refuses to read it. Without the
   read-back the copy carried it and the copy's digest failed (the home
   stuck in "migrating"). A refused attribute is "not migrated" with the
   entry's path. `user.*` values of 3,900 bytes were taken. `trusted.*`
   cannot be set in a session (EPERM) and is invisible to a sandbox.
4. *The volume*, made like a born one (`makeVolume`: a `.new-` directory,
   `gocryptfs -init`, the state, one rename that replaces nothing) with
   the state `migrating`. Steps 1–3 refuse BEFORE this: a home that is not
   migrated stays `plain`, nothing is made, and its reason is the note in
   `data/homestore/migrations.json` (§5 put the reason in the volume's
   state, which a refused home then does not have).
5. *The copy* (`bx __homecopy`): the source read-only, the volume's raw
   clone read-write — from a hold of the volume ALONE (no overlay: nothing
   a session could be given), registered as the migration's (`held.
   migration`), never leased by `Acquire`, ended by a seal like any hold.
   Into `vol/home` (`volHome`): the own overlay's upper; `work/` is made by
   the first session's hold.
6. *Verify* — in the order the data-loss review asked for (its F1; the
   build first took the home's digest first, and a host edit while the
   copy was summed and synced went unseen: 0.69 s on the reviewer's
   400 MiB home, the whole copy's digest and sync at scale): `bx
   __treesum` of the volume's home (raw clone, read-only) FIRST; the
   volume's hold ended (its writes are in the ciphertext files); `syncfs`
   of the cipher directory's filesystem through a descriptor opened BEFORE
   the copy wrote (its F6: one opened later is not told of an earlier
   writeback error; an error is an unfinished run); THEN the generation of
   the person's plain uses read (refused if one is out) and `bx __treesum`
   of the home (read-only) LAST; xbind compares two hex strings. A
   mismatch → `migrating`, `full: true` in the state (the next copy writes
   every file: a change in place with its mtime set back is invisible to
   the skip rule), and the reason names the FIRST DIFFERING ENTRY and what
   about it (`bx __treediff`, the volume opened again for it — its F2: a
   mismatch is never an unexplained loop).
7. *The last look*, inside the flip (under its locks): `bx __treesum
   --stat` of the home — its MANIFEST, a digest of every entry's lstat
   (path, type, inode, ctime, mtime, size, mode, owner), nothing read —
   against the one the home's digest's own walk took. Any change to an
   entry moves its ctime (a content write, a chmod, an xattr, a rename into
   or out of a directory moves that directory's), so a change made after
   the digest read the entry is seen here, also one that set its mtime
   back; it refuses the flip and marks the next copy full.
8. *The flip*, under the id's lock (`id:<id>`, which every plain use and a
   plaintext birth take) and then the volume's: refused while a plain use
   is out, when the generation moved since step 6 (a session opened AND
   closed in between may have written), while a hold of the volume runs,
   while the caller counts a session (`Busy`: the term manager's), when the
   state is no longer that migration, when `homes/<id>` is not the
   directory the copy was begun from, or when the last look differs.
   Otherwise ONE `fsutil.WriteFileAtomic` of the state: `encrypted`,
   `since` = now, the digest, `verified` = now, `kept` with its identity.

Before step 8's rename the state says `migrating` and the plaintext home is
the home (Policy: `WhyMigrating`); after it, the verified digest is in the
same file. There is no instant at which "encrypted" stands for a volume
that was not verified. Tested by crashing (a hook returning an error, then
a new Store — a restart) after the volume's birth, the copy, the digests,
the verify, the sync, at the flip, in the flip's write before its rename
and after it: `migrating` or `encrypted`, encrypted only with the digest,
a run again finishes (`TestMigrateCrashPoints`); and by SIGKILLing the
copier at 12 exact counts of its changes (`TestMigrateCopyKilled`).

**The copier is bx's own — measured, not assumed.** The base rootfs's GNU
`cp -a --preserve=all` and `rsync -aHAXS --numeric-ids`, in a confined run
with the file capabilities, through a volume's raw clone, BOTH give the
fixture's exact digest (36 entries: holes — a 5 GiB-offset hole took 12 KiB
of ciphertext —, hard links, owners of other uids, set-id modes, xattrs,
FIFOs, sockets, nanosecond mtimes). Without the file capabilities both fail
(no read of other uids' 0600 files or of a 0000 directory, no `mknod` of a
FIFO or socket under the default profile's filter, no chown). So rsync
would copy; bx copies because (a) its destination side is provably unable
to leave the copy — every write is relative to a directory opened beneath
the copy's root with `O_NOFOLLOW` (a hard link's first name through
`openat2` `RESOLVE_BENEATH|RESOLVE_NO_SYMLINKS`), and a link where a
directory belongs is removed, not followed (rsync's receiver has had
symlink path-traversal advisories, CVE-2024-12087 among them — reasoned,
not tried here); (b) its crash points are deterministic (a
test's kill at the N-th change); (c) it relies on no tool a custom rootfs
may lack; (d) its resume rule and its removals are this package's to state:
a file whose copy has its size and mtime to the nanosecond is not written
again (metadata made right), a file is written under a temporary name and
renamed, and what the copy holds that the source does not — a deleted
file, a killed run's temporary — is removed from the COPY first. GNU `cp`
has no resume rule; `cp -u` would keep a file a killed run left
half-written (its mtime is newer). Both rootfs copiers need the file
capabilities (measured: without them both fail; which of the six each
needs was not separated); bx's copier runs with them too
(`confine.Cmd.FSCaps`), as `confine.CopyTree` does.

**The digest** ("xbin-treesum/1", `internal/hometree/doc.go`): per entry,
in a fixed order, length-prefixed: path, type, mode with set-id and sticky,
uid, gid (as the sandboxes' mapping shows them — a session sees the same),
mtime with nanoseconds, size and content SHA-256 (holes as zeros, skipped
by SEEK_DATA where the filesystem has it), or, for a later name of an
inode, the path of its first name (hard-link groups); symlink target;
device numbers; the person's xattrs with values. NOT in it: atime and
ctime (a copy can set neither as the source's; ctime is the kernel's),
inode and device numbers (the groups say what matters), the link count (a
link outside the tree cannot be copied), directory sizes and allocation,
symlinks' mode (constant), the host's xattrs — LSM labels (`security.
selinux`, `.apparmor`, `.SMACK64*`, `.ima`, `.evm`) and btrfs properties —
which are neither copied nor compared, and `trusted.*`, which no sandbox
can list.

**The source is not touched.** Bound read-only — a read-only mount moves
no atime, so not even atimes change: `TestMigrateEveryKindOfEntry` takes
a snapshot of every entry's lstat WITH atime and ctime and of every file's
content through a read-only bind of its own, before and after, in both uid
modes, and finds them equal; the home's own digest too. What a run cannot
avoid: nothing measured — reads through a read-only bind are invisible.
Unseen — what is left of the review's F1: a change made after the last
look's lstat of an entry and before the flip's rename. Measured on the
51,102-entry home (tmpfs): the last look and the write take 179 ms, so the
window is at most that for the first entries the walk met and nothing for
the last (a cold disk walks slower: not measured). Who can write in it:
only a process of xbind's own uid or root on the host — or an admin's
unrestricted session that unmasks `homes/` (§1.2); no session of the
person, whose start waits for the flip's lock and is then refused. Such a
change stays in the kept original, and the volume lacks it: not lost,
stale by that edit.

**Sessions and the flip (plain.go).** A session whose home is plaintext
takes a plain use in `prepare` — before `MkdirAll`/`SeedHome`/the bind —
and releases it with its terminal token, which the session's end (after
its sandbox, and a home copy's hold, are gone) and every failed start
revoke. The use reads the account's instance UNDER the id's lock, so a use
that waited for a flip sees the instance the migration gave the account and
the state "encrypted", and is refused (`ErrNowEncrypted`, "start the
session again") — never handed the kept original. The trigger also counts
the term manager's live sessions (`Manager.LiveSessionsOf`).

**Kept originals.** After the flip `homes/<id>` is bound by nothing: the
policy answers encrypted (the volume), a plain use is refused, `prepare`
makes and seeds nothing there, `realHomeBind` is reached only for a home
judged plaintext; boot's legacy-home move runs only when `homes/` does not
exist. For a LATER account of the id (the first deleted, its instance a
tombstone's): `homes/<id>` is the kept original of another instance's
volume (`keptBy`) and is given to nobody — `Look`, `Open`, a plain use and
a migration of the later account are refused (`ErrKeptOriginal`, wrapping
`ErrStateUnreadable`), and no new home is made over it. Without this the
policy would have answered "plain, existing" and handed the new person the
old one's home — a deleted person's data reaching the next one, which
§3.11 item 5 left open for plaintext homes and which this closes for
migrated ones. A partition holder's deletion leaves a kept original where
it is (S17's move to `data/orphans` skips it; its agent history still
moves). The kept original is recognised by its IDENTITY, recorded at the
flip (device, inode, and the birth time through statx where the
filesystem has one), never by its path (the review's F4): once an admin
moves it out of `homes/` it is in nobody's way, a `homes/<id>` made since
is not taken for it, and `Look` and a plain use agree; put back, it is
refused again. What an admin does with a deleted account's kept original:
move it out of `homes/` (into the account's orphans, or off the host), or
delete it — then the later account's next session makes its own home.

**Found while building, for the next package.** A kernel overlay's FIRST
mount writes `user.overlay.uuid` on its upper's root — `vol/home` (kernel
7.2, measured: absent before the first session, present after). The
verify is before any overlay mount, so it is not affected; but a later
"has the volume changed since the flip?" can never be the flip's digest
against the volume — the kept original is what is compared with it (§5.5's
delete re-check).

**Measured** (tmpfs backing, the rig's kernel 7.2, sub-uid mode,
`TestMigrateMeasure`; after §3.15's reorder, the same home: preflight to
the volume's birth 0.51 s, copy 18.3 s, the copy's digest 7.7 s, end and
sync 0.23 s, the home's digest 1.2 s, the flip with its last look 0.18 s —
28.1 s; a resumed run with all copied 14.3 s. Before it): a home of 1.05 GiB logical / 1.15 GiB allocated in
51,102 entries (48,500 files, ~2,600 directories): preflight, space, probe
and the volume's birth 0.34 s; the copy 16.9 s; both digests 8.6 s; the
hold's end and the sync 0.22 s; the flip 1 ms — 26.0 s in all. A resumed
run whose copy finds everything done: its copy 2.8 s (48,500 skipped), 12.2
s in all (the digests are taken again). Ciphertext 1.17 GiB: 1.5 % over
the allocated plaintext. The 5 GiB-offset sparse file: 12 KiB of
ciphertext. Not measured: a real disk (the sync's cost there), a home of
many GiB, the VM path.

**Departures from §5, each on purpose.**

- §5.1's `homes/.enc/<user>/state.json`: the built layout (§3.10/§3.11) —
  `<id>.<instance>`, and xbind's record outside `homes/`.
- §5.2: no worker, no pre-emption, no wait for a session's start — the
  explicit trigger alone, for an account with no session (the next
  package).
- §5.3 step 1: refused homes are refused BEFORE a volume exists (they stay
  `plain`); the xattr check is a probe on a throwaway volume, with a
  read-back; the root's identity is checked across the runs; the D245
  layers are neither checked nor copied (another change in flight
  replaces the copies with a plain per-tile home; `data/home-copies/` is
  untouched).
- §5.3 step 2: the copy is "tree → a named directory of the volume"; it
  REMOVES, inside the partial copy only, what the source does not have
  (a migrating volume is the engine's own and was never a home); a
  mismatch makes the next copy full.
- §5.3 step 3: the volume's digest is taken through a hold with no
  overlay, before any session (the `user.overlay.uuid` finding).
- §5.3 step 4: before the flip the volume's server is ended and its
  filesystem synced; the flip refuses on the sessions' generation as well
  as on open ones; the kept original's entry count and allocated size are
  recorded too.
- §5.5's routes: only `POST /homes/{user}/migrate` and the new fields of
  `GET /homes`; no `homes` event, no alerts (the next package's kept list).
- New, not in §5: a kept original is nobody's after its account's deletion
  (above), and is not moved to the orphans.
- `--homes-encrypt=off` does not stop an asked-for migration (the switch is
  about NEW homes); the outcome says so.

**What the next package needs from this one.** The worker calls
`Policy.Migrate` (or `Store.Migrate` with an account) with `MigrateOptions{
Tool, Busy, MarginPercent, MarginMin}`; it gets an `Outcome` (result, state,
why, path) and finds the last one in `MigrationNoteOf`. Pre-emption must
end the sessions and wait for their plain uses to be released before
calling it (the gate refuses otherwise — by design). A session start
during a copy gets the plaintext home and makes the run end "migrating"
(the generation): the worker resumes later. The kept list reads `Kept` from
the state (`Policy.HomeState`); its delete must re-verify the kept
original against `Migration.Digest` with `bx __treesum` (not the volume —
above), then `confine.RemoveAll`. Export is `bx __homecopy` the other way
(volume → a host directory) with the same tools; the D245 copies are more
(source, directory) pairs through the same tools. Attach/keep touch the
users store only (§5.5a).

### 3.15 After the data-loss review of WP5a (2026-11-27)

*Superseded by D262 (2026-11-29, §0.0): there is no migration. Kept as the
record of what was built, reviewed and removed.*

The review said "ready after fixes". Each fix was seen red first (the
branch's red-run log); where this and §3.14 differ, this is the code.

| Finding | The fix | Where |
|---|---|---|
| F1 a host edit after the home's digest unseen (0.69 s at 400 MiB; the copy's digest + sync at scale) | the home's digest LAST (after the copy's, the hold's end, the sync); the flip's last look — the manifest, a stat-only walk — against the digest's; a change seen there marks the next copy full. Left: ≤ the last look's own time (179 ms at 51k entries, tmpfs), for xbind's uid or root | `migrate.go` (`Migrate`, `flip`); `hometree` (`TreeManifest`, `--stat`) |
| F2 mtimes the volume cannot hold looped "migrating" | measured: tmpfs and btrfs keep exactly the int64-nanosecond range, 1677-09-21 … 2262-04-11, and wrap past it; the preflight names the earliest and latest mtime and the probe sets and reads back both; every mismatch names its first differing entry (`bx __treediff`) | `check_linux.go`, `copy_linux.go` (probe), `diff_linux.go`, `migrate.go` (`whereTheyDiffer`) |
| F3 unmapped owners not refused in sub-uid mode (they show as 65534, inside the range) | owner or group = the kernel's overflow id is refused, with the path — a genuine `nobody` too, which looks the same (told: `chown` it in a session); the copier refuses it as well | `check_linux.go`, `copy_linux.go` |
| F4 a later account refused after the admin moved the kept original | the kept original's identity (dev, ino, btime) recorded and matched | `plain.go` (`keptBy`), `state.go` (`DirID`), `dirid_linux.go` |
| F5 resumes trusted "migrating" alone | the source's identity recorded at the volume's birth, a resume into a copy of another directory refused (nothing changed); "migrating" of a home xbind's record lists as encrypted refused as rolled back; the copier refuses a volume with a session's traces (`work/`, `user.overlay.*`) | `migrate.go` (`notTheSource`), `state.go` (`stateOf`), `copy_linux.go` (`sessionTraces`) |
| F6 `syncfs` on an fd opened after the copy | the cipher directory opened before the copy writes, that fd synced; an error is an unfinished run. The kernel's own errseq report is not produced by any test here (a fault hook is) | `migrate.go` |
| F7 no memory ceiling over a tree the person controls | limits whatever the tree holds — 2^20 entries per directory (read in batches), 512 levels, 2^20 hard-link groups — each a refusal naming it; the runs in a cgroup leaf with a 1 GiB ceiling where xbind has a delegated cgroup (`ToolCgroupLeaf`), meeting it an unfinished run. The ceiling is not exercised on this rig (no delegation); its wiring is | `tree_linux.go`, `leaf.go`, `migrate.go` (`run`) |
| an unfinished copy with no way out | the outcome says where it is (`partial`); an admin drops it (`DELETE /homes/{user}/migrate`, `bx homes migrate --drop`): only state migrating, no hold, never mounted as a home (a look inside), renamed out of the account's name, removed by a confined run | `migrate.go` (`DropMigration`) |
| the probe tried each xattr at its first value | at its LARGEST value (the volume takes 65,504-byte `user.*` values, tmpfs 65,536) | `check_linux.go` |
| test gaps | a plain use released after the process is reaped and the session removed, on the terminal's and the agent's real pump (`TestPlainUseIsReleasedAfterTheSession`); the e2e waits on the move's own refusal, not the session row | `term/plainuse_test.go`, `test/isolated/enchomemig_test.go` |

**The merge with the WP3 review (homes/encrypted 83b69e36).** One lock
order: the id's lock (`idLock`, the merged one) before a volume's — Create,
`BirthPlain`, a plain use, `createMigrating` and the flip take it; Acquire
and the migration's holds take the volume's only. A session takes its
plain use BEFORE a plaintext birth, so a birth in flight is a use the
flip sees (and a birth the store refuses gives the use back); the plain
use is pinned like a look (`UsePlain(id, pin)`, ErrAccountReplaced under
the id's lock); a pinned open of an encrypted home is Acquire's, which
never leases a migration's hold.

**Noted for the next package (not built):** `MigrationNoteOf` ignores the
instance (a note of a deleted account's run shows for a later one of the
id); chattr flags (immutable, append-only, nodump…) are neither copied nor
in the digest; a btrfs subvolume inside a home has its own device number
and is refused as a mount; the limits above (and no PATH_MAX limit: every
call is `*at`); no progress, no cancel, no worker, no pre-emption, no kept
list.

### 3.16 As built (WP4 rewritten, 2026-11-28): a tile's fresh home inside the volume

D255 gives a person, on a tile they have not trusted, a FRESH home of that
tile's — none of the real home. For a person whose home is plaintext it
lives under `data/home-copies/<key>/<id>/home` (D255). For a person whose
home is ENCRYPTED it is a directory of their volume (D258):

    vol/home              the real home (the `own` overlay's upper)
    vol/work              its work directory
    vol/tiles/<id>/home   a tile's fresh home (the overlay `t.<id>`'s upper)
    vol/tiles/<id>/work   its work directory

`<id>` is D255's id for the person and the tile (`hc_` and a hash of the
tile's identity): the same id in both stores, so the question, the
answer, the chip, the list and "forget" are D255's as they were. What
stays under `data/home-copies/<key>/<id>/` for an encrypted home is
xbind's record of the tile — `meta.json` (the tile, its identity, the
answer) and the `told` mark — and never anything of the home.

**Which store** is decided at each session's start from the home's state
then (`prepare` → `decideHomeStore`): encrypted (or about to be born so)
→ the volume; plaintext or `migrating` → `data/home-copies`. A session's
plain use of the home (D256's gate) is taken for a fresh-home session of
a plaintext person too, so a migration's flip never happens under one.

**Who mounts what.** One hold per person, as for the real home
(`homestore.Store.Acquire`). A session on an untrusted tile takes a lease
and asks it for that tile's home (`Lease.MountTile(id)`): the hold mounts
the overlay `t.<id>` — the kernel's, `userxattr`, an EMPTY lower, upper
`tiles/<id>/home`, work `tiles/<id>/work`, both made inside the volume by
the hold without following a link (`holdDir`) — the first time a session
needs it, and unmounts it when the last session on it is gone (the hold
itself ends with its last lease, as before). A lease is one home's: its
own (`Mount`) or one tile's (`MountTile`), never both, never two tiles.
The session gets a detached clone of that overlay at the real home's path
(`$HOME` unchanged), in a namespace sandbox or in a VM's jail. Its end
gives the lease back; the hold's death and the seal end it with the
reason, as a real-home session is ended (`watchEncHome`,
`EndEncryptedHomes`: the person's sessions are the ones with their lease).

**What such a session can reach** (measured, `TestEncHomeTileLive` in
both uid modes, `TestEncHomeTileVM`): its home is an overlay whose mount
table line reads `lowerdir=/e,upperdir=/proc/self/fd/12,workdir=/proc/self/fd/14`
— an empty lower and two fds of the hold's, which name nothing in the
session; `~/..` holds only the home's own mount point; no line of its
mount table names `.enc`, `tiles/`, `home-copies` or a hold; the real
home's files are not there by `~`, by the workspace's path of it, or as a
mount root. The raw volume is never handed to a session (§3.11: only
`confine.MountedVolume`). Another tile's home is another overlay, never
mounted in this session. The host finds no name, content or extended
attribute of the tile home in plaintext anywhere under the workspace or
the temp dir — with the session open and after — and no mount. What it
SHARES with the real home: the volume's one gocryptfs process and the
disk (§9 item 7, the residual).

**Seeding, size, forget** — confined runs only, and only while the vault
is unsealed:

- a tile home is seeded once, at its first session, with the skeleton a
  new home gets — the encrypted home's script (`seedClone`) into another
  clone of the tile's overlay; xbind's record marks it (`MarkTileSeeded`);
- its size is one `du -skx` over the raw volume for all of a person's
  tile homes (`MeasureTiles`), when due: an open home's again after 30 s,
  one that is not open after an hour (a hold is started for that, and
  ended); never while sealed — the list then says each size as last
  measured, with when (`bytesAt`);
- "forget" (the person's own click, `term.ForgetHomeCopy`) ends the
  sessions on it, waits for them, then `Store.ForgetTile`: refused while
  a lease is on it (`ErrTileInUse`) or while sealed (nothing removed), it
  unmounts the tile's overlay in the hold, keeps any session from
  mounting it until it is done, removes `tiles/<id>` by a confined run
  over the raw volume (`find -xdev -mindepth 1 -delete`, `rmdir`), and
  takes it out of the record. The layer's record under `data/home-copies`
  goes with it unless something is kept there.

**xbind's record** (`data/homestore/homes.json`, the volume's entry) gains
`tiles`: each tile home's `since`, `seeded`, `bytes`, `measured`,
`migrated` — added within format 1 (an older xbind drops the key the
next time it rewrites the record; the homes are in the volume, and a
migration's are named by its `state.json` as well, which `TileHomes`
reads too).

**A plaintext tile home of an encrypted person** — one from before the
home was migrated (§3.17: not carried over), or one an xbind without
§3.16 made in between (a downgrade) — is KEPT where it is: never shown to a session again,
listed to its person as `kept` (id `<id>.kept`), forgotten by its own id
by a confined run. A D245 layer (`upper/`) is kept as D255 keeps it.

**Words and API (additive).** A row of `GET /agent/signins` homes gains
`encrypted`, `bytesAt` and `kept`; `GET /homes` rows gain `tileHomes`
(how many the volume holds); `bx homes status` says it.

### 3.17 A migration moves the home alone (the owner's decision, 2026-11-28)

*Superseded by D262 (§0.0): there is no migration. What stands: the
switch to a new encrypted home carries no tile home over either — they
stay under `data/home-copies`, kept and listed, and the next session on
such a tile gets a new fresh home in the volume (`leftNote`).*

**A migration moves the person's home, and nothing else.** A plaintext
person's fresh homes on tiles they have not trusted
(`data/home-copies/<id>/<layer id>/home`, D255) are not read, listed,
copied, summed, locked or waited for by it. After the switch-over they
stay exactly where they are, untouched — kept originals, listed to their
person as `.kept` rows ("from before your home was encrypted: not carried
over; kept until you forget it") and in `GET /homes`'s `keptTiles`, both
read from the disk; forgettable by their person as before; never shown
to a session again for an encrypted person (the only binder of one needs a plaintext
decision, `prepare` with the plain use held). The person's next session on
such a tile gets a NEW fresh home inside the volume (§3.16) and says once,
in its first lines, that the earlier one was not carried over and is kept
(`term.leftNote`).

Why: carrying a fresh home over made an untrusted tile's content an input
of the person's migration — two review rounds found that content able to
keep the real home unencrypted (planted overlay attributes and devices, a
path longer than PATH_MAX, the copier's own temporary names, a tile home
written during the move) — and the machinery to keep it from doing so (the
trees, their classification, the left-out records, the flip's second
listing, resumes that remove copies) was not worth carrying a fresh home
over. A tile home is a scratch home for an untrusted tile's code; a new
one is what such a session gets on any other tile.

The plain-use gate is unchanged: every plaintext session of the person's
— on their home or on a tile's fresh home — holds a plain use, so a
session on any tile blocks the flip. A fresh-home session does not touch
`homes/<id>`; the gate is kept as it is because it is the simplest rule
that is safe (no new code to tell the two apart), and the words say
"a session of this person", not "a session on the home". A Forget of a
plaintext tile home is independent of the migration again (it touches
nothing the migration reads).

A migrating volume holds the home's copy alone; a drop that finds
anything under `vol/tiles` refuses (that volume was a person's home).
State written by this branch's earlier commits (`migration.tiles`) was
never released: nothing reads it.

### 3.18 After the reviews (2026-11-28)

What the reviews of §3.16 and of the tile-home migration (since cut, §3.17)
found that concerns the home itself, or §3.16, stays fixed (each seen red
first, the branch's red-run log):

- **Shutdown**: `Broker.Close` closes the deliveries in flight and waits
  for them before it takes the resources' decrypted views down, and
  `resenc` refuses a mount after `Close` (`ErrClosed`): a holder notice
  sent by a session that ended at shutdown — its person's hold had ended —
  mounted a tile's volumes again, and that gocryptfs outlived xbind. The
  e2e harness fails a test whose daemon leaves a process naming its
  workspace or a mount under it.
- **The copier** (removed with the migration since, D262) walked a path
  one component at a time and named its temporary files at random.
- **EBUSY**: a file of a tile home handed out of a session keeps that
  overlay alive; the next mount is refused with what is true (§9 item 10).
- **Admins** (the coordinator's decision): no attach, drive or view-as
  into another person's session whose home is in their volume.
- **Tests**: the canary is searched for in the whole tree a session can
  see, in both uid modes and the VM.

## 4. Every host-side access to a home

Rule (D78): nothing runs as xbind on data a sandbox can write. Each access below either goes away or runs in a confined helper with a clone attached.

### 4.1 Before D245 (v0.3.81; every row still holds on this tree)

| # | Where | What xbind does today | Replacement |
|---|---|---|---|
| 1 | `internal/term/term.go` (`os.MkdirAll(homeDir, 0o700)` in the open) | `os.MkdirAll(homes/<user>)` at every open | encrypted: `homestore.Acquire` (creates the volume on first use). The host directory is neither made nor needed. Plaintext state: unchanged |
| 2 | `internal/term/term.go` (`m.SeedHome`) → `internal/boot/workspace.go` (`seedHomeSkeleton`; wired in `internal/boot/boot.go`, `tm.SeedHome`) | writes missing `.zshrc`/`.bashrc`/`.bash_profile` into the home **as xbind** (`Lstat` then `WriteFile`) — already a write into sandbox-writable data | the hold's init writes them into `vol/home` with `openat2(RESOLVE_BENEATH\|RESOLVE_NO_SYMLINKS)` + `O_EXCL`, from content in its spec |
| 3 | `internal/term/binds.go` (`pathIsDir(homeDir)`, `realHomeBind`) | `pathIsDir(homeDir)`, then a read-write bind of the host directory | `Bind{Mount: clone}`; no stat of a host path |
| 4 | `internal/term/binds.go` (`stageView`) | makes the `homes/<user>` mount point in the staged view | unchanged (a mount point in xbind's own view directory) |
| 5 | `internal/term/term.go` (`ReadGuardSpec.AllowUnder`) | Landlock read guard allows the session's own home path | unchanged: the rule is on the path inside the sandbox, where the clone is mounted (D245 runs with it) |
| 6 | `internal/term/term.go` (the unsandboxed start) | no-isolation host shell with `HOME=` the directory | §3.6: plaintext only; refused for an encrypted home |
| 7 | `internal/boot/boot.go` → `internal/term/homes.go` (`MigrateLegacyHome`) | legacy `home/` → `homes/<user>`: a rename; reads a legacy `home/`'s files to test "pristine" | unchanged, runs before anything here; its result is a plaintext home, which then migrates like any other |
| 8 | `internal/broker/partitionpeople.go` (the move to `data/orphans/<id>-<uid8>/`, at account deletion) | deleted partition holder: renames `homes/<user>` to `data/orphans/<id>-<uid8>/home` | also renames `homes/.enc/<user>` to `…/home-enc` (a rename of xbind's own directory entry; no walk). Purge is the admin's (§2.2) |
| 9 | `internal/runner/build.go` (`confine.Mask(…"homes")`), `internal/term/binds.go` (the `homes` mask) | masks `homes/` in builds and terminals | unchanged; now also hides `.enc` and kept originals |
| 10 | sign-in store | not in homes: `data/signins`, sealed with `EncryptFor` (`internal/signins/store.go`) | none. The "signed in in your home" hint is reported by the agent host from inside the sandbox (`internal/term/signin.go`) |
| 11 | agent history / transcripts | not in homes: `data/agent-history/…` (`internal/term/history.go:96`) | none here; decision 6a |
| 12 | files API, static serving | never serves `homes/` (`docs/protocol/core.md`, `docs/auth.md`) | none |
| 13 | sizes | none for homes (no quota: `plans/wsagent/home-on-untrusted-tiles.md` §5 (Quota)) | new: `confine.DiskUsage` of `homes/.enc/<user>/vol` — ciphertext size ≈ plaintext + ~1–2 %, works sealed. Kept originals: `confine.DiskUsage` of `homes/<user>` |
| 14 | backup / restore | homes are in **no** xbind backup (`internal/backup/backup.go:7-27`: source, data, term layer, deployments) | none; §6 |
| 15 | `bx` on the host | no command reads a home | new `bx homes …` (§5.5), all through the API |
| 16 | docs that tell people to touch homes from the host | `docs/getting-started.md` (`cp ~/.zshrc $XBIN_WORKSPACE/homes/<you>/`), `docs/auth.md` ("stays on disk for you to move"), `internal/boot/boot.go` (`mv homes/owner homes/<user>`) | `bx homes import <user> <path>` / `export`; docs rewritten. The `mv` advice still holds for a plaintext home; for an encrypted one it is `bx homes rename` (rename of `.enc/<a>` + `gocryptfs -passwd` re-wrap to the new label, as `deployseed_copy.go:205-223` does) |

### 4.2 D245 (shipped v0.3.82) — additional

| # | Where | Today | Replacement when the person's home is encrypted |
|---|---|---|---|
| 17 | `internal/term/homecopy.go` (`prepareCopy`) | makes `upper/`, `work/` under `data/home-copies/…`; **`os.Stat` of the real home** for its mode | the hold makes `vol/copies/<id>/{upper,work}` and reads the mode inside |
| 18 | `homecopy.go` (`startHold`, `acquire`) | one hold per (person, tile) over host paths | a named overlay in the person's one hold |
| 19 | `homecopy.go` (`homeCopies.size`, `HomeCopies`) | size by `confine.DiskUsage(<layer>/upper)` | confined `du` with the `raw` clone; needs the vault unsealed — sealed: the last measured size from `meta.json`, marked as such |
| 20 | `homecopy.go` (`ForgetHomeCopy`, `EndHomeCopySessions`, `FollowHomeCopies`) | forget: `confine.RemoveAll(<layer>)`. As shipped, D245 already follows the owner's rule: a deleted tile's and a deleted account's layers are kept and listed ("its tile is gone"), and only a forget removes one | confined `find -delete` inside the `raw` clone, then the metadata. **Forget stays the person's explicit act**, or an admin's for an account that no longer exists |
| 21 | `homecopy.go` (`readCopyMeta`, `writeCopyMeta`), `layers.Read/Stamp` | `meta.json`, flavour stamp | unchanged, xbind's own files in `data/`; gains `store: "volume"` |
| 22 | `internal/server/signinshome.go` | lists copies, forget route | unchanged surface; rows gain `encrypted` |

### 4.3 Tests and harness that poke `homes/` from the host

They need a helper ("write/read a file in X's home") that goes through a session or a confined run when the home is encrypted:

- write fake credentials into a home: `test/llm/sessions_test.go`, `test/llm/onlylive_test.go`;
- assert a host file after a session wrote it: `internal/vm/vm_linux_test.go`, and the home assertions in `internal/term/home_linux_test.go`, `test/isolated/homecopy_test.go` (the byte-identity checks of the real home hash the host tree);
- orphans: `internal/broker/partitionops_test.go`;
- legacy boot fixtures: `test/legacy_workspace_test.go`, `internal/boot/boot_test.go`, `legacy_nodeploy_test.go` — the allowed-paths list gains `homes/.enc/` (compat rule 9);
- pure path/bind unit tests (`internal/term/{homes,deploy,remote,sessiondir,scope,partition}_test.go`, `internal/sandbox/*_linux_test.go`, `internal/confine/*_test.go`) keep working on plaintext homes; add the encrypted variant where they assert binds.

The UI harness seeds nothing into homes (`hack/ui-harness/passes/agenthomes.js` is about something else).

## 5. Migration

*Superseded by D262 (2026-11-29, §0.0): there is no migration. Kept as the
record of what was built, reviewed and removed.*

### 5.1 States, per person (`homes/.enc/<user>/state.json`, written atomically)

*(As built, WP5a — §3.14: `homes/.enc/<id>.<instance>/state.json` and
xbind's record; a refused home stays `plain` with no volume, its reason in
`data/homestore/migrations.json`.)*

| State | Home in use | `homes/<user>/` is |
|---|---|---|
| *(no `.enc/<user>`)* **plain** | plaintext | the home |
| **migrating** | plaintext | the home; a partial volume exists beside it |
| **encrypted** | the volume | absent (born encrypted), or the **kept original** — never shown to a session or written again |

`.enc/<user>` exists but `state.json` is missing or unreadable → that person's sessions are refused with the reason. Never a guess, never a fresh empty volume, never the plaintext.

### 5.2 When

- **New accounts** (no `homes/<user>` yet): born encrypted (release A).
- **`homes/owner` with no account** (the root token's home, or a legacy `home/` that boot renamed to it — `internal/boot/boot.go` (the legacy-home migration before `term.MigrateLegacyHome`)): **never migrated, never born encrypted, never touched.** While the token can still open sessions it gets that plaintext home as today, and the list says "not encrypted: the owner key has no account". Once an account adopts it (`privilege-model.md` §B.4), it is that account's plaintext home and migrates like any other — one copy, into `homes/.enc/<account id>/` (§10).
- **Existing homes** (release B): after the vault unseals, a background worker takes one person at a time who has **no live session**. A restart ends all sessions (`docs/protocol/terminals.md` ("an xbind restart kills them")), so the period after boot is the natural window.
- A session start for that person while their copy runs: if the copy will finish within a short wait (default 20 s) the start waits and shows progress; otherwise the copy is abandoned for now and the session opens on the plaintext home, exactly as before. The partial volume is kept and resumed later.
- People who are never idle are listed as "waiting for a moment with no open sessions"; the person or an admin can press **Encrypt now** (ends their sessions, then migrates).
- Never while sealed, never without the vault (decision 2).

### 5.3 How

*(As built, WP5a — §3.14, "Departures from §5": refusals before a volume
exists, an xattr probe with a read-back, the copy removing what the source
lacks inside the partial copy only, the verify before any overlay mount,
the hold ended and the disk synced before the flip, the flip refused on
the sessions' generation. The D245 layers are not copied by WP5a.)*

All in confined runs (file capabilities, as `confine.CopyTree` — `internal/confine/tree.go` (`CopyTree`)), with `homes/<user>` bound **read-only** and the `raw` clone read-write. A new tool inside the daemon's own `bx` (already bound into sandboxes as the agent host, `internal/term/term.go` (`agentHostPath`)):

1. **Preflight.** Measure the source (`du`), check space (§5.4). Refuse — leave plaintext, record why — a home with mounts beneath it, with overlay artefacts (0:0 character devices, `user.overlay.*` xattrs: they would be read as whiteouts behind the overlay, Appendix B), with xattrs or ACLs the volume will not take, or with a D245 copy written by the fuse-overlayfs flavour (it cannot be mounted by the kernel overlay; the person can forget it).
2. **Copy** `homes/<user>/` → `vol/home/`, and each of the person's D245 layers `data/home-copies/<user>/<id>/upper` → `vol/copies/<id>/upper` (whiteouts and `user.overlay.*` kept). rsync-like and restartable: a file whose size and mtime already match is skipped. Preserves owners, modes, mtimes, symlinks, hard links, FIFOs, sockets, sparse holes, xattrs.
3. **Verify.** `bx __treesum` over source and destination, each in its own confined run: one digest over every entry's path, type, mode, uid, gid, size, mtime, link target, xattrs, hard-link grouping and content SHA-256. xbind compares two hex strings. A mismatch (someone edited the plaintext from the host meanwhile) → back to step 2 later.
4. **Flip.** Under the person's lock — no session can start — write `state: encrypted` with the digest, the time, and the kept original's size. One atomic file write. From here the volume is the home.
5. **Nothing is removed.** `homes/<user>/` and the old `data/home-copies/<user>/<id>/{upper,work}` stay byte for byte.

A crash anywhere before step 4 leaves `migrating`: the plaintext home was the one in use throughout, so nothing is at risk; the worker resumes. A crash after step 4 has nothing left to do.

### 5.4 Space

Keeping the original means a migrated home is on disk **twice** (ciphertext is the plaintext size plus about 1–2 %: 32 bytes per 4 KiB block, a header per file, one small file per directory) until an admin deletes the kept one.

- A home is migrated only if, after the copy, the filesystem holding `homes/.enc` keeps a margin free: the larger of 10 % of the filesystem and 5 GiB (a workspace setting).
- **Not enough space → that home is not migrated. It stays plaintext and in use; sessions keep working.** It is listed with "needs X GiB free, Y available". Recommended over refusing sessions: it never breaks a running workspace. Deleting other people's kept originals frees space; the worker retries on its own.
- ENOSPC during a copy: the copy stops, the partial volume stays (it is ours, and resumable), state stays `migrating`.

### 5.5 What people see

- **The person:** the session row and status bar gain a word — "home: yours, encrypted" / "home: yours, not encrypted yet" (D245's `SessionHome`, `internal/term/home.go` (`SessionHome`), gets an additive field). The first session after the flip says once: "Your home is now stored encrypted on this host." Nothing to do.
- **The admin**, console → workspace → homes, and `bx homes status`:
  - per person: encrypted / migrating (progress) / not encrypted (why: no vault, no space, waiting for no sessions, a refused item with its path, unavailable on this host);
  - **"Old unencrypted homes kept on this host"**: each with size and since when, whether it changed after it was encrypted (§5.6), **Delete** per home and **Delete all**, both behind a typed confirmation; `bx homes kept ls`, `bx homes kept rm <user>|--all`. The same list carries the kept D245 layers and the homes of deleted accounts.
  - This is the **same list** as `privilege-model.md`'s "Kept from before the upgrade" panel and its `bx kept ls|forget` — one panel, one command, several kinds of item (home, home copy, transcripts, prefs, push rows). Whichever plan lands first builds it; `bx homes kept …` is then an alias (§10).
  - A delete re-checks first: state is `encrypted`, the volume mounts, its digest still matches what was verified at the flip. Then `confine.RemoveAll(homes/<user>)`. It says honestly that deleting is not wiping: filesystem snapshots, host backups and SSD remapping may still hold the data.
- `GET /alerts` carries two standing notices so that an old admin tile shows them too: "N homes are not encrypted" and "N old unencrypted homes (X GiB) are kept on this host".
- New routes (additive; documented in a new `docs/protocol/homes.md`, indexed from `docs/protocol.md`): `GET /homes` (admin), `POST /homes/{user}/migrate`, `DELETE /homes/{user}/kept`, `DELETE /homes/kept`, `POST /homes/{user}/export`, `POST /homes/{user}/import`, a `homes` event. `bx homes export` writes a plaintext tree to `<workspace>/homes-export/<user>-<time>/` — an explicit act that puts plaintext on the host, and says so.

### 5.5a Re-attaching a detached home (design; not built)

A volume that §3.11 calls detached — `homes/.enc/<id>.<instance>` whose
instance is no current account's and that no tombstone explains — is
settled by an admin, one of two ways. Both are WP5's; release A builds the
refusal and the listing only.

Until then — what release A does with such an account, as built after the
confirm-review (§3.11): its sessions are refused with the reason, whether
its record kept a uid (another one: `ErrHomeDetached` from `StateOf`) or has
none at all (`ErrStateUnreadable` wrapping `ErrHomeDetached` — an account
id with no instance is never "not an account", which would have been the
plaintext home). And it is given no uid while the volume is there: every
uid any record gets goes through `users.Store.EnsureUID`, which asks its
guard — `Detached(id, <the uid it would give>)` — first. That covers the
partitions' mint (`broker.mintPartitionUID`, which used to mint without
asking) and their re-adoption at boot as well as the terminals. An
attach (below) is then the one way the record gets its uid back.

- **`bx homes attach <user> <volume>`** (route `POST /homes/attach`
  `{user, volume}`, admin only): "this volume is this account's home". It
  sets the account's uid to the volume's instance — and only that: the
  volume is not moved, renamed or re-keyed. Refused unless ALL hold: the
  volume's id is the account's id; the volume's state reads and is
  `encrypted`; the account has NO volume of its own (the uid it has now
  names none); the account's sessions are ended and none of its
  partitions is live under the uid it has now (its partitions are keyed
  by the uid too — an account that already has partition data under the
  new uid is not re-keyed by this, and the command says so and stops);
  the vault is unsealed and the volume opens with the key of that
  instance (a mount in a hold, then closed) — the proof that it is this
  workspace's volume of that id. Audited (`home.attach`, who, account,
  from uid, to uid), and shown in the admin console's list of homes.
- **`bx homes keep <volume>`** (route `POST /homes/keep`): "this volume is
  a deleted account's". It adds the volume's instance to the id's
  tombstone (`retiredIds[<id>].uids`), nothing else. The account that now
  has the id is then no longer refused, and gets a home of its own. Same
  audit.

Neither is done by xbind on its own, whatever the dates say.

### 5.6 Downgrade

`docs/install.md` ("roll back by pinning the previous version") promises "roll back by pinning the previous version"; the compat page's pattern is "downgrading loses no state" (`docs/compat.md` ("Downgrading loses no state")).

- An older xbind knows nothing of `homes/.enc/` and uses `homes/<user>/` — **the kept original**. The person sees their home **as it was on the day it was encrypted**. Everything written since is in the volume, which the older xbind neither reads nor damages. Nothing is lost; it is not visible until the upgrade is redone.
- How stale: exactly the time since that person's flip. To carry the current home back before a downgrade: `bx homes export --all`, then put each export in place of `homes/<user>` by hand (xbind never overwrites a kept original itself).
- If the admin already **deleted** the kept original, an older xbind creates an empty home with the skeleton dotfiles. The data is safe in the volume; the person sees an empty home. The delete dialog says this; the migration note says "export before downgrading".
- After re-upgrading, the volume is authoritative again. A kept original that the older xbind wrote to is flagged "changed after it was encrypted" (a cheap check at boot on the top directory's mtime; the digest when the admin opens the list or deletes) so those changes can be exported rather than silently ignored.
- A home **born encrypted** has no original: on an older xbind that person gets an empty home. Same remedy (export first). This is the one way release A is visible in a downgrade; it goes in the changelog as a migration note.

### 5.7 Compat checklist (`docs/compat.md`)

Rule 1 (boot migrations additive, idempotent): boot itself changes nothing — the worker runs later, and a second run finds nothing to do. Rule 2 (API additive): new routes and fields only. Rule 6 (CLI superset): new `bx homes` commands. Rule 9: the legacy-boot fixture's allowed list gains `homes/.enc/`. Rule 11: changelog entry; migration note `docs/changes/<date>-encrypted-homes.md` covering decision 1's effect on manual-unseal installs, the host-side `cp` into homes that no longer works for an encrypted home, the downgrade steps, and Appendix B.

## 6. Backup, restore, partitions, QA

- **xbind's own backups do not contain homes** and still will not (`internal/backup/backup.go` (its header)). Homes travel with a copy of the workspace directory (`docs/install.md` ("To back up, copy the workspace directory")). After this change that copy holds ciphertext plus the wrapped vault key (`data/vault/.barrier.json`) — and any kept originals, in the clear, until deleted.
- **Restore onto a new host:** copy the directory, unseal with the passphrase. A restore gives every tile directory a new identity, so every D245 copy is an orphan and every trust is asked again (`plans/wsagent/home-on-untrusted-tiles.md` §5 (a restored workspace)) — unchanged, and the orphans now sit inside the volume, listed, removed only by a click.
- **A backup taken while a hold runs** is crash-consistent at best, like any copy of a live filesystem; gocryptfs has no journal. Quiesce (seal, or stop xbind) for a clean one — the same advice as for tile data.
- **Partitions:** a partition's backend never sees a home (`homes/` is masked for backends and builds, `internal/runner/build.go` (`confine.Mask(…"homes")`)). A person's sessions on a partitioned tile use their one home and start in it (`docs/partitions.md`), so on those tiles the home holds the person's own files — more reason to encrypt it. The partition key hierarchy (volume passwords `fs:.partitions/…`, backup subkeys `internal/broker/backupkeys.go`) is untouched; `home:<user>` is a sibling under the same DEK. Deleting a partition does not touch the home. Partition volumes' idle unmount (`internal/broker/partitionns.go` (`resenc.UnmountIdle`)) has no counterpart here: a home hold ends with its last session.
- **QA box / updater:** `deploy/qa/xbin-qa-update.sh:37-66` reinstalls with auto-unseal and restarts. A restart ends sessions and holds; after it the vault unseals from the env file and the worker continues any migration. Nothing to change in the script. The QA box is the first place release B's migration should run against a real aged workspace.

## 7. Failure modes — fail closed

| Failure | Behaviour |
|---|---|
| Hold or gocryptfs cannot start (no userns, FUSE refused, binary missing or unpatched, wrong key, volume damaged) | the session fails with the reason. No code path leads from an `encrypted` state to a bind of `homes/<user>`: the bind is built from the state, and that state has no source path — D245's own rule (`plans/wsagent/home-on-untrusted-tiles.md` §4) |
| Vault sealed | refused with the reason (§2.3) |
| **gocryptfs dies mid-session** (OOM, crash, `kill -9`) | measured (E7): open files answer `ESTALE`, everything else `ENOTCONN`. The hold's init sees its child exit and exits; xbind ends that person's sessions with the reason (`internal/term/homecopy.go` (`homeCopies.watch`)); the next session starts a new hold. Every `write(2)` that RETURNED before the death is in the ciphertext — the volume has no writeback cache, so gocryptfs has written it before the call returns (into the host's page cache: on disk once the host writes it back, or at once for a program that fsyncs) — measured with the hold killed 2 ms after a write of 5 B and of 1 MiB, file unclosed and unsynced (`TestHoldStackKillKeepsWhatWasWritten`, D273). NOT kept: a write still under way (`> file` truncates, then writes: the kill between the two leaves an empty file — `TestHoldStackDies` on v0.3.88's tag, 9 runs in 300 on two busy cores), and a store to a shared mapping that was never `msync`'d (it is written back through gocryptfs on the kernel's own time; `syncfs` does not wait for a FUSE file's writeback — measured on Linux 7.2, it returns at once with gocryptfs stopped — so nothing xbind could do before a kill would promise it either). `bx homes check <user>` runs `gocryptfs -fsck` confined |
| **xbind stopped by its service manager** (`systemctl stop`/`restart`: SIGTERM to every process of the unit at once, `KillMode=control-group`) | since D273 the holds' inits and gocryptfs ignore SIGTERM, SIGINT and SIGHUP (a hold is xbind's to end); xbind hangs up the terminals on encrypted homes (a shell writes its history, its jobs get the hangup), waits up to 5 s for them, and only then ends the holds (`Store.Close`). Through v0.3.88 both exited on the SIGTERM: the home died at the start of the stop, and what sessions wrote on their way out (shell history; a program's save on SIGTERM) failed with `ENOTCONN` — a regression against an unencrypted home, which outlives xbind. Agent sessions go with xbind as before (D271) |
| **`kill -9` of xbind** | holds see their socket close and exit (`internal/sandbox/hold_linux.go` (`runHold`: the socket's EOF)), taking gocryptfs with them (pid 1 of its namespace); sessions lose their PTY and end. No host mount exists to leak. A session that lingers holds a dead mount — no daemon, no key. The next xbind takes the flock and starts clean; no "recover stale mounts" pass is needed (compare `internal/resenc/resenc.go` (`RecoverStale`)) |
| **Leaked mounts** | none possible on the host. A mount point directory is only ever inside the hold's private tmpfs, so a failed mount can never lead to plaintext written under a bare mount point on the host's disk. (My own test scripts did exactly that once when a mount failed — the classic leak, and the reason this must hold by construction.) |
| **ENOSPC** | a write in the session fails with ENOSPC like on any filesystem. gocryptfs preallocates to avoid half-written blocks where the filesystem allows; on btrfs it does not, and a full disk can leave a damaged block — upstream's documented caveat, unverified here. Add a low-space alert on the filesystem holding `homes/` (the disk monitor exists: `internal/broker/diskmon.go`) |
| **Two xbinds on one workspace** | the second cannot take a volume's flock and its sessions fail with "this home is already being served". Two gocryptfs on one cipher directory never run |
| Seal / shutdown race with a start | `homestore` keeps an epoch like `resenc`'s (`internal/resenc/resenc.go`: `Manager.epoch`, `record`): a start that began before a seal closes the hold it made |
| `state.json` unreadable, or `.enc/<user>` without state | sessions refused (§5.1) |
| The host's `homes/` is a symlink that now dangles, or resolves to an empty mount point (the other disk is not mounted) | refused, for every person xbind's own record (`data/homestore/homes.json`) says has an encrypted home, and for everybody when `homes/` is not the directory it was at boot (§3.11). Never a new empty volume, never an empty plaintext home |
| A person's hold uses too much memory | its own cgroup leaf; an OOM kill is the "gocryptfs dies" row |
| A hold, or a creation's `gocryptfs -init`, cannot be ended | noted; that account is not opened or given a volume until it is gone; a seal returns an error for as long as it is there; listed for an admin (§3.11) |
| `homes/` is remounted or re-linked to another directory while xbind runs | everybody refused until it is put back or xbind is restarted (it never takes another `homes/` for its own while it runs) |
| `users.json` lost an account's uid (an older copy restored, a downgrade below v0.3.66) | the account is refused with the reason; an admin re-attaches the volume (§5.5a). Never a fresh empty volume |

## 8. Tests and work

### 8.1 Tests that prove the claims

Under isolation, real sandboxes, sub-uid and single-uid mapping:

1. **Host sees only ciphertext.** A session writes a random marker into a file's *content*, a file's *name* and an xattr under `~`; with the session still open the test (a) greps every regular file under the workspace root and (b) lists every name — the marker appears nowhere; (c) the same after the session ends. Run for a terminal, an agent session, a D245 copy session and a VM session.
2. **No host mount.** While sessions are open: xbind's own `/proc/self/mountinfo` has no entry under `homes/`, none of type `fuse.gocryptfs` beyond tile data's, and the count of mounts is what it was before; after 50 open/close cycles: no hold process, no gocryptfs, no mount (as `TestHoldCycles`).
3. **The honest negative.** A same-uid host process *can* read through `/proc/<pid>/root` — asserted, so the docs' claim stays true to the code.
4. **Every uid.** In sub-uid mode a non-root uid in the session reads and writes `~`, files are owned by it, a second session sees them; `statfs` as root reports real numbers (D245's `TestHomeCopyNonRootUser` for the real home).
5. **Semantics** (the list of E3: hard links, rename, xattrs, sockets, FIFOs, flock and POSIX locks **across two sessions**, shared mmap, sqlite in both journal modes, inotify across two sessions, sparse files, 255-byte names).
6. **Migration byte identity.** A fixture home with every entry kind → migrate → `treesum` equal; the kept original's own digest unchanged before and after; kill the copy at ten points → resume → equal; no space → not migrated, sessions still open on plaintext; a refused item (0:0 device) → not migrated, reason listed; a session start during the copy → the session has the plaintext home, the copy resumes after.
7. **Never deletes.** After migration, account deletion, tile deletion and a 30-day clock jump, `homes/<user>` and the old copy layers are byte-identical; only the explicit route removes them, and it refuses when the volume does not verify.
8. **Sealed vault.** A start is refused with the text; sealing ends the sessions, no gocryptfs remains, and the marker test still passes; unseal → the home is as it was.
9. **Restart and kill.** `kill -9` of xbind with sessions open → no process left holding a key within a bound; restart → sessions open, data intact. `kill -9` of gocryptfs → sessions end with the reason; the next start works.
10. **Fail closed.** gocryptfs binary removed; unpatched; wrong key (another workspace's vault); `state.json` corrupted; started without `--isolate`: each refuses, and the plaintext kept original is not opened.
11. **Downgrade.** Boot the previous release (the dev setup keeps one, `hack/dev-setup.sh`) on a migrated workspace: sessions get the kept original, `homes/.enc` is untouched; boot the new one again: the volume is in use and the kept original is flagged if it changed.
12. **Compat fixture.** The aged-workspace boot test with `homes/.enc/` in its allowed list; second boot changes nothing.
13. **Kernel matrix** on the QA box and CI images: the oldest supported kernel, Ubuntu 22.04 (5.15), Debian 12 (6.1), Ubuntu 24.04 (6.8) — the hold probe and tests 1, 4, 5.

### 8.2 Work packages

| WP | What | Depends on | Size | Independent security review |
|---|---|---|---|---|
| **0** | (D245 shipped in v0.3.82.) Generalise the hold — a spec that is a stack (optional crypt volume, named overlays), named requests on the socket, `raw` clone; `Bind.Mount` usable from `confine.Cmd`; `Bind.Src` no longer stat'ed for a `Mount` bind; D245's layer location behind one function so "inside a volume" can be an answer. D245's behaviour unchanged, its tests green | D245 | M | with WP2 |
| **1** | gocryptfs patch 0002 (serve an inherited `/dev/fuse` fd as root), build, a boot probe that refuses a binary without it; verify owner preservation with a handed-over fd | — | S | no |
| **2** | `internal/homestore`: keys (`home:<id>:<instance>`), volume init, the home hold (FUSE by the init, gocryptfs, `own` overlay, flock, cgroup leaf, no core dumps), refcounts, death watch, seal hook, availability probe | 0, 1 | L | **yes** |
| **3** | Terminal integration: born-encrypted homes, `homeBind` from state, skeleton seeding in the hold, sealed-vault refusal and wording, `SealHomes` on seal, refusal without `--isolate`, session rows, VM path, tests 1–5, 8–10 | 2 | M | **yes** (with 2) |
| **4** | (Rewritten 2026-11-28: D255 replaced D245's copies with a FRESH home per untrusted tile.) A tile's fresh home inside the volume of a person whose home is encrypted — `vol/tiles/<id>/home`, an overlay with an empty lower in the person's one hold, mounted on demand; seeding, size and forget by confined runs while unsealed; a migration does not carry the plaintext ones over (§3.17)| 2, D255 | M | **yes** (the shared-volume residual, §9 item 7) |
| **5** | Migration engine: state machine, `bx __treesum`, the restartable copier, preflight refusals, space rule, worker and pre-emption, flip, kept list and explicit delete (shared with `privilege-model.md` B3's panel), export/import/rename, API + `bx homes`, events, alerts, tests 6, 7, 11, 12; the source directory comes from the `HomeKey` resolver, and `owner` without an account is skipped (§10) | 2, 3 (and 4 for people with copies); `privilege-model.md` B3 if it has landed | L | **yes** — a data-loss review more than a security one |
| **6** | Admin console tab, status-bar words, iOS words | 3, 5 | S–M | no |
| **7** | Docs: `docs/isolation.md` ($HOME), `docs/getting-started.md`, `docs/auth.md`, `docs/install.md` (backup, vault), `docs/agent-signins.md`, new `docs/protocol/homes.md`, `docs/compat.md`, changelog, the migration note, a DECISIONS entry (D254) | with each | S | no |
| **8** | Test helpers for §4.3; the kernel matrix | 3 | M | no |
| **9** | Decision 6a: seal `data/agent-history` with `EncryptFor` | — | S | light |

**Release A (useful first slice): WP0–3, 6 (words only), 7, 8.** New homes are encrypted; existing homes untouched and labelled. **Release B: WP4, 5, rest of 6.** D245 shipped before release A, so plaintext copy layers exist in the wild; D255 keeps them as they are ("kept from before", never mounted) and gives each untrusted tile a fresh home instead. As built (§3.16, §3.17): a person whose home is encrypted has their tile homes inside their volume; a person whose home is plaintext has them under `data/home-copies/` (D255), and their migration does not carry them over (kept where they are); D245's `upper/` layers are not moved. (Until §3.16 was built, a session that would have had a tile's fresh home was refused for a person whose home is encrypted.)

## 9. Open and unverified

Riskiest unknowns, in order:

1. **Kernels.** Everything was measured on 7.2. `userxattr` overlay with a FUSE upper (whiteouts are `mknod` through gocryptfs, `RENAME_WHITEOUT`, no `O_TMPFILE`) on 5.11–6.8 is **unverified**; so is Ubuntu's AppArmor with this stack. Test 13 before release A.
2. **gocryptfs under every person's daily work.** Tile data has run on it in production, but homes are a different workload (language servers, package managers, agents writing thousands of small files). The D46 EIO was never explained. Release A limits the exposure to new homes.
3. **The behaviour differences of Appendix B** with real tools — which ones care about `statfs` zeros for non-root uids, `O_TMPFILE`, or container storage in `$HOME` is unverified.
4. **Owner preservation over a handed-over fd** — needs WP1 to exist before it can be measured.
5. **Memory** at scale: 30–80 MB per person with open sessions measured on one tree; growth with very large trees unmeasured.
6. **VM sessions' speed** through three hops — unmeasured.
7. **One volume for the home and its homes on untrusted tiles (a residual, accepted for now; §3.16).** Since D255 code on an untrusted tile no longer reads the home at all — its session has the tile's fresh home only — but for a person whose home is encrypted that fresh home is an overlay over a directory of the SAME volume, served by the SAME gocryptfs process as the real home. What separates them is the kernel's overlay (a clone whose root is `tiles/<id>/home`, no lower, no path above it) and nothing in gocryptfs: a bug in gocryptfs's FUSE request handling that a session can reach (a crafted name, a request sequence that confuses its inode table) could reach the real home's data, for reading or writing; and a session can make that one process slow or end it (the hold's death ends every session of the person, real home included, with the reason). The disk is shared too (a tile home can fill it). The alternative is one volume per tile home — its own key label, its own `gocryptfs -init` (~100 ms), its own gocryptfs process (~30–80 MB resident measured for one tree, §1) and its own hold while a session is on it, a confined probe/size/forget path per volume, and a migration that makes N+1 volumes. Not built: the cost is a process and its memory per untrusted tile in use, and the kernel's overlay already gives the separation that matters for everything but a gocryptfs bug. For the review of §3.16.
8. **Sharing locks and inotify across two sessions' clones** follows from one superblock and D245 relies on it; I measured both only within one clone.
9. fscrypt's exact limits (unprivileged key add, user namespaces) — not measured; it was rejected on host visibility and filesystem support, which do not depend on them.
10. **A tile home's file handed out of a session.** A process outside the
   person's sessions (a tile's backend that was given an fd over a socket)
   keeps that tile home's overlay alive after the sessions are gone: it
   can go on reading and writing the tile home through it, and every new
   session on that tile is refused (EBUSY) until it lets go, or the person
   forgets the tile's home. Nothing of the real home is reachable that
   way (the fd is the tile home's). Not fixed: the hold cannot revoke an
   open file.
11. **A deleted migrated account's kept tile homes** (data-loss F6).
   The admin step for a deleted account's kept original (`homes/<id>`)
   must also name `data/home-copies/<id>/`: the old account's plaintext
   tile homes there (kept, not carried over by its move, §3.17) reach the
   next account of that id — listed as its
   `.kept` rows if its home is encrypted, bound in its sessions if
   plaintext. Not changed in code; it belongs with the retired-ids
   decision (§9.0, decision 5).

**Found by the soaks of 2026-11-27** (`-race -count=20 -cpu 1,2`, two
cores) — neither is a bug of this programme's code, both are written down
so the next soak is not surprised:

- `internal/users` outlasted the default 600 s `go test` timeout under the
  race detector. The cause is argon2id at xbind's cost — 64 MiB and three
  passes per password, for every `Upsert` and `Verify` the package's tests
  make — not a hang. The package's unit tests now run on a cheap cost
  (the speed work's `-tags xbin_cheapkdf`, `argon_cheapkdf.go`, which
  replaced this branch's `kdf_test.go` at the merge with rel/0.3.86); the
  cost xbind hashes with is unchanged and asserted
  (`TestArgonProductionParameters`); a stored hash records no cost, so
  nothing outside the test process sees the difference.
- `/tmp` ran out of INODES (another session's files on a shared machine;
  the space was there). Tests then failed far from the cause — a deploy
  test timed out "waiting for an event" because the agent history's
  `mkdir` answered `ENOSPC` (reproduced with a tmpfs of 14–17 inodes; kept
  with the branch's notes, `soak-causes/inode-repro.txt`). Runs on that
  machine put `TMPDIR` and `GOTMPDIR` on another tmpfs; a red run that
  times out in an unrelated package is worth a `df -i` first.

**Since measured** (§0.3): item 4 — owners are preserved over a
handed-over fd, with `-allow_other`; item 8 — locks and inotify are shared
across two sessions' clones. Still open: 1 (every test so far ran on 7.2
only), 2, 3, 5, 6, 7, 9.

### 9.0 Decisions for the owner

Open after the security review. None blocks WP3 except where it says so;
each has a recommendation in one line.

1. **Is xbind's own uid inside the trust boundary?** Today it is: a host
   process of xbind's uid reads an open home (§1.2, tested). Moving the
   holds under another host uid needs a privileged helper (setuid, or a
   root service) to start them — new privileged code on every install.
   *Recommendation: keep xbind's uid inside the boundary for release A and
   say so in the docs; revisit only together with the privilege model.*
2. **Keys and plaintext can reach swap where xbind has no delegated
   cgroup.** With delegation a hold has `memory.swap.max=0`; without it
   nothing keeps gocryptfs' heap or the page cache out of swap.
   *Recommendation: do not refuse such installs; label them ("homes are
   encrypted on disk; this host can swap their keys") in `bx doctor` and
   the admin console, and document encrypted swap or delegation as the
   fix.*
3. **A seccomp filter for gocryptfs.** It runs with four to six
   capabilities, `no_new_privs`, no network and an empty environment, and
   no syscall filter. A filter narrows what a compromised gocryptfs could
   try against the kernel; a wrong one breaks a file operation in
   somebody's daily work.
   *Recommendation: not in release A; add it after the kernel matrix, from
   a recorded syscall profile, behind a switch for one release.*
4. **The 1 GiB memory ceiling of a person's hold** (`HoldMemMax`). The
   number has no measurement behind it at scale (20–80 MiB seen); reaching
   it ends that one person's sessions.
   *Recommendation: keep 1 GiB for release A, alert when a hold passes
   half of it, and make it a workspace setting before release B.*
5. **Never giving a deleted account's id to a new account** (the owner:
   "ideally we'd just not reuse IDs also"). Recording is live: every
   deletion writes the id's tombstone into `data/users.json`. Refusing is
   built and switched OFF (`users.Store.RefuseRetiredIDs`), because
   refusing breaks flows that exist today:
   - an admin, or a provisioning script, removes a person and later adds
     them again under their id (`bx user rm` then `bx user add`) — the
     refusal is the point, but it is a change to what a workspace of
     v0.3.79 could do, and there is no way back from a mistaken delete;
   - **SSO**: a person whose account was deleted signs in again and is
     provisioned under the id their email gives. Options: refuse the
     sign-in until an admin acts; give the next free id (`jane-2`); give
     the same id as a new account (as today — no uid, so none of the old
     data);
   - xbind's own end-to-end tests against a workspace that outlives a run
     (`test/xbindtest` `AddUser`: delete the earlier run's account, make
     it again), and about ten tests that model "an id comes again" through
     the admin API to prove the partitions' defence.

   Existing workspaces have no tombstones: ids deleted before the upgrade
   are not known. An older xbind that rewrites `users.json` drops them.
   *Recommendation: switch the refusal on for accounts an admin creates,
   with an explicit per-request "this is a new person, reuse the id" that
   the tests and scripts pass; let SSO keep the id as a new account. The
   instance already keeps the data apart whatever is chosen.*

### 9.1 For the security review of WP0–2

*(Answered by the review and §3.11: 1 — gocryptfs keeps four to six
capabilities and `no_new_privs`, seccomp is §9.0 decision 3; 2 — `raw`
is a policy now, `confine.MountedVolume` alone; 7 — §9.0 decision 4;
9 — §1.2 and §9.0 decision 1; 10 — `Seal` reports a hold it could not
end. Still open: 3, 4, 5, 6, 8.)*

Questions the build leaves for an independent reader, before WP3 hands a
home to a session:

1. **What runs in the hold.** Its init keeps every capability in its user
   namespace (as D245's does) and gocryptfs runs as that namespace's root
   — it needs `CAP_SETUID`/`CAP_SETGID` for owner preservation and file
   capabilities for the ciphertext of other uids. Neither has a seccomp
   filter. Is a narrower profile for gocryptfs worth its risk of breaking
   a file operation?
2. **`raw`**, the clone of the volume itself, is given to whoever holds a
   `Lease`. Only xbind's confined runs are meant to get it (WP4, WP5); a
   session's sandbox must never. It is a method, not a policy.
3. **xbind works through a detached clone in the probe** — its own
   throwaway volume, never a person's. Is that line firm enough, or
   should the probe run its file work in a confined sandbox too (it then
   needs the rootfs at boot)?
4. **The overlay's directories are named to the kernel as
   `/proc/self/fd/N`**, which is what a session's `/proc/self/mountinfo`
   then shows for its home (`upperdir=/proc/self/fd/7`). It names nothing
   of the host; it is odd to read.
5. **The lock is advisory** (`flock` on `homes/.enc/<id>/lock`): it holds
   between xbinds, not against a program that ignores it, and its meaning
   on a network filesystem under `homes/` was not looked at.
6. **The password's time in the pipe**: from xbind's write until gocryptfs
   reads it, the hold's init could read it too. The init is xbind's own
   binary; it is one more process the key passes by, though not through.
7. **The memory ceiling** (1 GiB, no swap) is a number without a
   measurement behind it at scale (§9 item 5): too low and a large
   checkout ends a person's sessions.
8. **Owner preservation rests on upstream behaviour**: gocryptfs switches
   it on for `-allow_other` as root. A later gocryptfs that changed that
   would lose owners silently in the sub-uid mode; `TestHoldStack` and
   `TestHomeEncrypted` would catch it (their red runs are on record), a
   host without sub-uids would not notice.
9. **Same-uid readers** (§1.2) are unchanged by this build: a process of
   xbind's uid on the host can enter a session's or the hold's namespaces.
   `PR_SET_DUMPABLE 0` on the init and gocryptfs stops core files, not
   that.
10. **A seal that cannot end a session** still ends the hold: the
    session's home then answers errors. Is "errors" acceptable for the
    seconds until the session is gone, or should Seal wait and report?

Not decided here, deliberately: the nested-user-namespace launch that would remove the overlay (§3.2); moving tile data's mounts into holds (decision 6b); a "direct" (no overlay) home for single-uid hosts — possible, since no other uid exists there, but a second code path.

## 10. Where this plan touches `privilege-model.md`

**Not decided, not being built (§0.2).** This section records how the two would fit; every rule below that says "after adoption" is for a future that may not come, and the rules for `homes/owner` with no account are the ones in force. That plan: the root token stops being a person; on an upgraded install the new admin account **adopts `homes/owner` in place** — a mapping in `data/adoption.json`, read by a resolver behind `term.HomeKey`, no copy, no rename (its §B.4) — and every session gets the member sandbox (Part A). The two plans are consistent under these rules:

| Point | Rule |
|---|---|
| **Who owns a volume** | An account, always. Directory `homes/.enc/<account id>/`, label `home:<account id>`. `home:owner` is never derived (`owner` is a reserved id, `internal/users/users.go` (`reservedUserIDs`), so no account can collide with it). |
| **`homes/owner` with no account yet** | This plan does nothing with it: not migrated, not encrypted, not listed as "kept" — it is the live plaintext home of a principal that has no key. It is shown as "not encrypted: no account". This holds in either shipping order. |
| **Order** | Adoption first, or in the same release as migration (release B). Release A (new accounts born encrypted) is independent and can ship before or after. If migration ships before adoption, `homes/owner` simply waits. |
| **After adoption** | The account's plaintext home is `homes/owner` (via the resolver). The migration worker asks the resolver for the source directory, copies it **once** into `homes/.enc/<account id>/vol/home`, verifies, flips. `homes/owner` is then the kept original — the "kept from before" entry that plan expects. No second copy is ever made. |
| **The path in a session** | Stays `homes/<home key>` — `homes/owner` for the adopted account, before and after encryption — so nothing in the home that names its own path breaks. The volume's name on disk (account id) and the mount path (home key) are deliberately two things; `state.json` records the source directory. If `adoption.json` were lost, the volume is still found by account id; only the mount path would change. |
| **Adopting into an account that already has a home** | That plan refuses the mapping and offers a confined copy into `~/owner-home`. If the account's home is already encrypted, that copy runs through this plan's import (a confined run with the `raw` clone); `homes/owner` stays, listed. |
| **Fresh installs** | Its onboarding always sets a vault password and creates the admin account, so the first home is born encrypted and `homes/owner` never exists. `--insecure-vault`: plaintext homes, said so (§3.7) — the same words as its onboarding page. |
| **Sealed vault** | Decision 1 here (no sessions while sealed) relies on sign-in and its onboarding "Unlock" step working while sealed — they do (`docs/install.md` ("Manual unseal")). |
| **One "kept" list** | Its "Kept from before the upgrade" panel and `bx kept ls\|forget` are this plan's kept list (§5.5). One implementation, removal through `internal/confine`, nothing without a click. |
| **Downgrade** | Both plans agree that an older xbind's token login gets `homes/owner`. Under adoption alone that is the account's latest home; **after encryption it is the home as of the flip** (§5.6). The migration note has to say this once, for both. |
| **Agent history** | It maps `data/agent-history/owner` with the home key. Decision 6a here must seal through the same resolver and keep the plaintext files. |
| **Part A (member sandbox for everyone)** | Removes the one in-workspace reader of kept originals (§1.2), makes D245's "a copy session is confined" the general case, and removes the only sessions in which the overlay's limits on container storage in `$HOME` could be met (Appendix B). Containers move to VM terminals; there, container storage has to live on the guest's own disk, not in `$HOME` (the guest's `$HOME` is an export of this overlay) — a note for that plan's VM work. |
| **D-numbers, release notes** | Both take numbers after D245 at merge time; one migration note should cover "the admin account, its adopted home, and its encryption". |

---

## Appendix A — experiments

All in private user + mount (+ pid) namespaces with a sub-uid mapping (`unshare -U -m --map-root-user --map-auto`), tmpfs backing, the repo's helper binaries; nothing left mounted or running. A "hold" namespace mounted the stack; a **sibling** namespace played the session and attached clones passed over a socket (`open_tree(OPEN_TREE_CLONE)` → `SCM_RIGHTS` → `move_mount`), i.e. D245's mechanism.

| # | Question | Result |
|---|---|---|
| E1 | Does a `userxattr` kernel overlay accept gocryptfs as upper and work, in a user namespace? | **Yes.** gocryptfs logs "Unimplemented opcode TMPFILE" once; the overlay falls back. Host: no mount in its namespace, only encrypted names, marker not found by grep |
| E2 | Who can use a clone in a sibling namespace? | Table in §3.1. Raw FUSE: mounter's kuid only, or nobody with `allow_other`. Overlay on top: every uid. Owners are right only when gocryptfs preserves them (`-allow_other` as root, or single-tenant); otherwise a non-root uid's files come out owned by root |
| E2 | What does the host see of ownership? | Owner-preserving mode: ciphertext files owned by the sub-uid (xbind's uid could not delete my test tree — it took a user namespace). Single-tenant: all owned by xbind's uid |
| E3 | Semantics through overlay + gocryptfs | Pass: hard links, symlinks, directory rename, rename-over, `user.*` xattrs, `security.capability`, unix sockets, FIFOs, flock, POSIX locks, shared writable mmap, sqlite rollback and WAL, unlink-while-open, 255-byte names, inotify, sparse files, mode bits. `trusted.*` refused (as on any filesystem in a userns). `O_TMPFILE` → `ENOTSUP` |
| E3 | D245 copy with lower and upper **in the same volume** | Works: reads the real home (also files written after the overlay was mounted), writes and whiteouts land in the layer, the real home is unchanged; `rename(2)` of a directory from the real home → `EXDEV` (`mv` copies), as D245 documents |
| E4 | Speed | §3.8 |
| E5 | `statfs` through the stack | Raw gocryptfs: real numbers. Overlay over an `allow_other` mount: **all zeros for everyone**. Overlay over a mount without `allow_other`: real for root in the session, zeros for other uids |
| E5 | Will gocryptfs serve a FUSE fd the hold mounted (`/dev/fd/N`)? | **No, not this binary**: as root it mounted a new filesystem over the `/dev/fd/3` path instead, and the hold's own mount never answered. Needs the patch (WP1). It does mount by itself in a user namespace without `fusermount3` |
| E6 | Cost of a volume | init 12 ms / mount 16 ms at `-scryptn 10` (120 ms each at the default); RSS 30 MB idle, 81 MB after untarring 4.8k files; 63 threads; ciphertext 79 MiB for 67 MiB of content on tmpfs |
| E7 | Host view with a live session; a killed daemon | Host mount table: nothing. Grep of the ciphertext for the marker: nothing. `/proc/<session pid>/root/…` from the same uid: **plaintext readable**. gocryptfs killed: `ESTALE` on open files, `ENOTCONN` elsewhere |

Also learnt: gocryptfs does not exit on SIGTERM while an overlay sits on its mount (it tries to unmount and cannot) — the hold must end it by killing pid 1 of the namespace, which D245's `Close` already does (`internal/sandbox/hold_linux.go` (`Hold.Close`)).

## Appendix B — what is different inside an encrypted home

For the migration note. All follow from "a kernel overlay over a FUSE filesystem".

| Difference | Who notices |
|---|---|
| `statfs` reports zeros to non-root uids (`df ~` as another user shows 0) | a tool that checks free space while running as another uid |
| `O_TMPFILE` is refused (`ENOTSUP`) | programs fall back to a named temp file; glibc's `tmpfile()` does |
| The home is an overlay: it cannot be the upper directory of another kernel overlay, and a 0:0 character device or `user.overlay.*` xattr created in it is read as a whiteout | rootless container storage kept under `$HOME` with the native overlay driver (admins' unrestricted sessions only; restricted sessions cannot mount at all, and `privilege-model.md` Part A makes every session restricted). Such a home is not migrated (§5.3) |
| On a D245 copy, `rename(2)` of a directory that exists in the real home → `EXDEV` | already true of D245 |
| Metadata-heavy work is slower (§3.8) | large checkouts, package installs |
| The mount is `nosuid,nodev` | a setuid binary in `$HOME` (whether today's bind honours setuid was not checked) |
| Nothing under `homes/<user>` can be reached from the host | anyone who copied files in from a host shell — use `bx homes import` |
| File names are limited to 255 bytes as before; file contents, names, link targets and xattr values are encrypted; sizes, times, owners, modes and the shape of the tree are not | — |
| A store to a shared mapping (`mmap`, `MAP_SHARED`) that was not `msync`'d when the home's server ends — xbind stopping, a crash — is lost: the kernel had not yet written it back through gocryptfs. In a home that is not encrypted the page cache outlives xbind and writes it later (D273) | a program that writes through a shared mapping and leaves the write-back to the kernel; one that `msync`s (as it must to survive a host crash anyway) loses nothing |
