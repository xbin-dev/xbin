# Protocol: a deleted tile's wipe and recovery archive

A deleted tile (D351, [protocol/tiles.md §Deleting a tile](/docs/protocol/tiles.md#deleting-a-tile))
is held until its **wipe** (D352): 7 days after the delete, at once when a
workspace admin asks, later when one postpones it. Until then a workspace
admin downloads its **recovery archive**, and each person whose partition
data it holds downloads their own. The record's `wipe` and `archive`
fields, the events and the notices are on the tiles page; the routes,
the archive and the wipe itself are here.

The routes are a person's own (as the delete's: a tile's backend, frame,
terminal or agent session, cron, bus, view-as and the workspace agent are
refused, 403); the admin console's frame an admin drives stands in for
its admin.

```
POST   /tiles/deleted/{id}/wipe      a workspace admin, in their own session
                                     or the admin console they drive — never
                                     a manager alone (403). body {confirm}:
                                     the tile's path (409 {error, confirm}).
                                     The wipe begins now: 202 {id, tile,
                                     state: wiping, wipe}. It runs in the
                                     background; once it ends the record is
                                     gone and data/deleted/log.jsonl keeps
                                     its line. 409 {error, state} when the
                                     record isn't deleted (a restore or a
                                     wipe won the race).
POST   /tiles/deleted/{id}/postpone  a workspace admin, as wipe. body {days:
                                     1..30} (400 otherwise): the wipe runs
                                     that many days later than it would, or
                                     than now when that is later; a grace
                                     ends with it. → {id, tile, state, wipe}.
                                     409 {error, state} once it began.
POST   /tiles/deleted/{id}/archive   a workspace admin (the whole tile's
                                     archive), in their own session or the
                                     admin console they drive, or — with
                                     part: "mine" — a person whose partition
                                     data it holds (theirs, and nobody
                                     else's). body
                                     {password?, recipient?, part?}. → {url,
                                     expires, file, encrypted?: "age", open}:
                                     url is a one-time link (below) that
                                     lives 60 seconds, for the session that
                                     asked; open says how the file opens, in
                                     words. password: the archive is an age
                                     file encrypted to it (age's scrypt
                                     passphrase recipient,
                                     https://age-encryption.org; at most
                                     1024 bytes). recipient (an OpenPGP key):
                                     501, not built — use a password. 403 for
                                     someone else's, 409 {error, state} once
                                     the wipe began, 404 for a record the
                                     caller may not see.
GET    /tiles/deleted/{id}/archive/{ticket}
                                     the session the link was made for: the
                                     same person under the same login — the
                                     admin console's frame under it too (it
                                     downloads with ?frame=). The
                                     archive, streamed (Content-Disposition:
                                     attachment; application/x-tar, or
                                     application/octet-stream for an age
                                     file). The link is spent by its first
                                     use, whoever tries it; an unknown,
                                     spent, expired or another session's
                                     link: 404. 409 when the wipe or a
                                     restore began meanwhile, or no volume
                                     can be mounted at that moment (nothing
                                     is sent). A wipe asked now and a
                                     restore cut a download under way (the
                                     stream ends short: no tar or age reader
                                     takes it whole).
```

A person's document request for a deleted tile's path (`GET /c/<path>/`,
a page of it, as a page or a frame) while its record stands and no tile is
there is xbind's own page: **410**, `X-XBin-Lifecycle: deleted`, saying it
was deleted and when — nothing of who did it or what it held, no script.
Its other files answer 404 as before; a new tile at the path serves its
own.

A password never travels in a URL and is never logged: it is posted to
`POST …/archive`, kept in xbind's memory with its link for 60 seconds at
most, and gone once the download ends.

## What the recovery archive holds

A raw tar — not a backup archive — whose first entry, `README.txt`, says
what is in it and what is not, and why. The tile's own (a workspace
admin's): `deleted.json` (the delete's record: who deleted it and when,
what was unbound and revoked, both directions), `source/` (its directory:
code, `.git`, everything), `term/<layer>/` (its terminal layers),
`data/files/<resource>/` (each filesystem or sqlite resource, **decrypted**),
`data/kv/<resource>/<key>` (each kv value, decrypted, a file per key, named
by the key path-escaped, RFC 3986), `data/plain/` (data from before
resources were encrypted), `deployments/record.json`,
`deployments/checkpoints.git/` and `deployments/<name>/files|kv/…` (each
deployment's data, decrypted), `prs/`. Never in it: people's own data in
their partitions (each person downloads theirs, `part: "mine"`), the
tile's vault values (secrets), its backup keys, people's agent
conversations and preferences, its runtime (build output, caches, logs,
tile sandboxes, pinned deployment trees), data it stored in other tiles.
A person's own (`part: "mine"`): `partition/<deployment>/records/`,
`partition/<deployment>/files|kv/…` (decrypted), `term/` (their terminal
layers in it), `agent-history/`.

What can't be read doesn't end the archive. A block of a file that doesn't
decrypt (4,096 bytes, typically cut short by a power failure) is zeros in
it, and the last entry, `UNREADABLE.txt`, says which: the file, the block. A
folder that can't be listed is named there too, and what was in it is
missing. Such a file is in the tar twice; unpacking leaves the second one,
which has everything that can be read. A kv value that doesn't decrypt is
named there and isn't in the archive; nor is a kv file that can't be opened,
or a volume that nothing opens any more. `README.txt` says of that one why.

Decrypted data needs the vault unsealed (409 otherwise). The tar is made
by confined tools from the held tree (a throwaway sandbox that sees only
that directory, read-only) and streamed; nothing is written to disk in
plaintext. With a password the stream is an age file: open it with the
age tool, `age -d -o x.tar x.tar.age` (it asks for the password), then
`tar -xf x.tar` — or `age -d x.tar.age | tar -xf -`; rage and the age
libraries open it too.

## The wipe

A deleted tile's held data is wiped once its time comes (D352): 7 days
after the delete, at once when a workspace admin asks (`wipe: "now"` at
the delete, `POST …/wipe` later), later when one postpones it. **A wipe
that was already due when xbind started waits 24 hours from that start**,
and its admins and managers are told at once: someone who relied on the
week (a host snapshot restored, an xbind that was down) can still restore,
download or postpone it. A restart inside those 24 hours doesn't lengthen
them. Once a wipe begins nothing goes back: no restore, no archive, no
postpone.

The wipe is journaled step by step in the record (`wipeSteps`); a crash or
a restart goes on forward; a step that fails leaves it `failed` with the
reason (`/alerts` kind `tile-wipe`, crit) and is tried again — after 1, 5
and 15 minutes, an hour, then every 6 hours. In order:

1. Nothing of it is downloaded or mounted any more.
2. **Its backup keys** are erased: tombstoned in
   `data/vault/.backup-keys/erased.json` (a restore of one of its archives
   says why it can't), their files destroyed, and the archiver bound when
   it was deleted asked to delete every version sealed under them
   (`POST /archive/erase`). Every archive of it sealed under them is
   unreadable from then on, wherever a copy is.
3. **Each encrypted volume's key** — its `gocryptfs.conf`: main's, each
   deployment's, each person's partition's — is destroyed. Its ciphertext
   is unreadable from then on.
4. What the vault's own key seals — its vault values, its kv copy, its
   namespaces' kv files — is removed. `keysGone` is set: from here the
   record says its data is unreadable even if a later step fails.
5. Where a holding root's filesystem makes it mean something, every file
   with one link is **overwritten** once with zeros (confined).
6. Everything held is **unlinked** (confined).
7. One line in `data/deleted/log.jsonl`: `{op: "wiped", id, tile, by (who
   asked it at once, or {via: "schedule"}), at, deleted: {who deleted it,
   when}, began, destroyed: [what each step destroyed, how], shred: [{hold,
   viable, why}], note}`. Then its admins and managers are told, and the
   record goes.

**What "shredded" means where.** An overwrite reaches the blocks a file
had only on ext4 or xfs on a local spinning disk; there each file with
one link is overwritten before it is unlinked (on xfs, blocks a file
shares with a copy are copied on write and not reached). Everywhere else
it is not done, and the record says why: btrfs, zfs, bcachefs (copy on
write: the old blocks and every snapshot's stay), f2fs (log-structured),
cephfs, nfs, smb (network filesystems: the servers decide where a write
lands; replicas and snapshots keep old data), an overlay or FUSE (the
filesystem beneath decides), tmpfs (memory), a solid-state disk (its
controller remaps blocks), a loop device. There the guarantee is the keys:
a volume whose `gocryptfs.conf` is gone, an archive whose backup key is
erased, can't be read by anyone — as far as that one small file left no
copy on the medium (on a copy-on-write filesystem it may have), and even
then only with the vault passphrase.

**What a wipe never reaches**, said in its line: people's homes and the
fresh homes made for the tile (theirs); data it stored in other tiles
through their APIs (theirs); the freed pages of `data/kv.db` that held its
kv values (sealed under the vault's key, until the database reuses them);
archives made before backups were sealed (plain tars: no key erases them —
delete them at the archiver); key bundles exported earlier (`bx backup keys
export`), which still open its archives with the vault passphrase; and,
off the filesystems above, the blocks a filesystem or disk keeps of what
was unlinked.
