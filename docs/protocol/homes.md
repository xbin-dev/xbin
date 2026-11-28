# Protocol: homes

Where each person's home is kept (D254; [isolation.md](../isolation.md#your-home-and-what-the-host-sees)).
A new person's home is created **encrypted** — a gocryptfs volume keyed
from the vault, mounted only inside sessions — where the workspace runs
with `--isolate`, has a vault passphrase and this host can mount one, and
the operator has not switched it off (`--homes-encrypt=off`). Every other
home is the unencrypted directory it always was, `homes/<user>`.

## `GET /api/xbin/homes` — admins

```
GET    /homes                     admin. where each person's home is kept
POST   /homes/{user}/migrate      admin. move the person's unencrypted home into their encrypted volume now
DELETE /homes/{user}/migrate      admin. drop an unfinished move (its partial copy), so that one starts afresh
```

```
{ homes: [{ user,
            encryption?,   // "encrypted" | "not encrypted yet" | "not encrypted"
                           //  (the root token's homes/owner, listed as "owner")
            why?,          // not encrypted: no-vault | no-isolation | unavailable |
                           //  off | existing (made before homes were created
                           //  encrypted) | migrating | no-account
            says?,         // …in a sentence
            new?,          // no home yet: encryption is what it will be created as
            devKey?,       // encrypted with xbin's built-in development key
                           //  (--dev), which is no secret: says says so
            refused?,      // a session of theirs would be refused now: why
            state?,        // plain | migrating | encrypted (D256)
            migration?: { instance, result, why?, path?, tree?, at },
                           // the last POST …/migrate's outcome (below); at in Unix ms
            verified?: { digest, at },
                           // a migrated home: the digest its unencrypted home
                           //  and its volume both had when the volume became
                           //  the home, and when
            kept?: { path, bytes, allocated, entries, since },
                           // a migrated home: the unencrypted original, kept
                           //  on the host as it was (never removed by xbind)
            keptTiles?: [path],
                           // …and the originals of the tile homes it moved
                           //  (data/home-copies/<user>/<id>/home), kept so
            tileHomes? }], // how many of the person's homes on tiles they
                           //  have not trusted the volume holds (D258)
  newHomes: { encrypted, why?, says?, devKey? },   // how a new home is created now
  volumes:  [{ Name, ID, Instance, State, Since, Born, Retired, Err }],
                           // every volume under homes/.enc: Retired — a deleted
                           //  account's home, kept (never opened, never removed);
                           //  one that is neither an account's own nor Retired
                           //  is a detached home an admin re-attaches
  problems: [string] }     // what could not be ended and may still hold a key;
                           //  xbind's record of the encrypted homes unreadable
```

403 for anyone else. `bx homes status` prints it, and fails while
`problems` is not empty.

## `POST /api/xbin/homes/{user}/migrate` — admins

Moves `homes/<user>` — an existing, unencrypted home — into the person's
encrypted volume (D256): a preflight, a copy, a verify, a switch-over (the
"flip"). Every step that reads the home or writes the volume runs in a
throwaway sandbox (xbind reads no byte of a home itself). The unencrypted
home is bound **read-only** into those runs and is **never changed, moved
or removed**: after the move it is the *kept original* — never mounted or
written again, listed with its size (`kept`) — and removing it is a
separate admin act of a later release. Until then the host still holds
that plaintext.

The person must have **no live session**: nothing here ends one (a later
release does that, and starts moves by itself). No body. The answer comes
when the run is over (a large home takes as long as copying it once and
reading it three times); a client that goes away does not stop it, and a
run again resumes where it was.

```
{ result,          // "encrypted" | "not-migrated" | "migrating"
  state,           // plain | migrating | encrypted: the home's, at the end
  why?, path?,     // not encrypted: why; path — the entry of the home it is
                   //  about (relative), when there is one
  partial?,        // an unfinished copy is kept here (its volume's
                   //  directory): a run again resumes it; DELETE drops it
  digest?, verified?, kept?,   // encrypted: as in GET /homes
  copied?, skipped?, written?, // what the copy did (files written, files
                   //  already copied by an earlier run, bytes), all trees
  tree?,           // the tile home why/path are about (its id; absent: the
                   //  home itself)
  trees?: [{ id?, tile?, source, result, why?, path?, digest?,
             copied?, skipped?, written? }],
                   // every tree of the run — the home (no id), then each
                   //  tile home — result: "moved" (digest: its own
                   //  verified one) | "left-out" (why, path: refused for
                   //  what it holds, or the space; kept where it is) |
                   //  "pending" (the run ended before the switch-over)
  notes? }         // e.g. that --homes-encrypt=off switches off new homes
                   //  only, and this move was asked for
```

**The person's tile homes go with the home** (D258). A plaintext home's
fresh homes on tiles the person has not trusted (D255,
`data/home-copies/<user>/<id>/home`) are moved in the same run, each into
the volume's `tiles/<id>/home`: each tree its own preflight, probes, copy
and digest pair, the last look at every one — and all of them made the
volume's in the one switch-over, or none. Two rules decide which trees go:

- **The home never waits on a tile home's content** (a tile's code
  writes it). A tile home refused for what it holds — its own preflight,
  probe or copy: an overlay's attribute, a device, an owner or a time the
  volume does not keep, its limits — is **left out**: the home and the
  other tile homes move, and it stays where it is, kept (`trees[].result`
  `left-out`, with `why` and `path`). The space is the home's first, then
  the tile homes' in their order, as far as the margin allows; the ones
  that do not fit are left out the same way ("needs X, Y is left"). The
  person's next session on such a tile gets a new fresh home in the
  volume and says, once, why the old one was not moved.
- **A tile home the run does not cover stops the switch-over.** The run
  lists the person's tile homes itself (an error refuses it), and the
  switch-over lists them again: one made while the home was copied (a
  session on a new tile) makes the run end `migrating` with "a home on
  tile X was made while the home was copied: a run again takes it".

A tile home its person forgets during a move (forget holds their home's
use, as a session does) stops that run; the next one goes on without it,
removing the unfinished copy of it from the volume — no drop needed. One
forgotten or made again between runs is handled the same way (made
again: copied in full). The originals are kept as they were
(`keptTiles`; the person's list shows them as kept). A copy an earlier
xbin kept for a tile (`upper/`, v0.3.82–85) is not a tile home and is not
moved.

- `encrypted` — the volume is the home from now on (or was already). A
  session opened after it gets the volume, with everything the home had.
- `not-migrated` — the home is not moved, and stays the home in use, with
  the reason and, where it is about one, the entry's `path`; nothing is
  made. What the volume cannot be given: a mount beneath the home (a
  btrfs subvolume inside it counts as one), an overlay's `user.overlay.*`
  attribute, a `0:0` character device (an overlay's whiteout), any device
  node; an owner or group the sandboxes do not map — and owner or group
  65534, which is also what such an owner looks like (a file of another
  host user) and what `nobody` is: xbind cannot tell the two apart, so
  give the file to a user of the home in a session (`chown`) or move it
  out; an extended attribute the volume does not take or does not give
  back (POSIX ACLs; `security.capability`; a `user.*` value over 65,504
  bytes — each name is tried at its largest value in the home); a
  modification time the volume does not keep (before 1677-09-21 or after
  2262-04-11: `touch` the file in a session); more than 1,048,576 entries
  in one directory, directories nested more than 512 deep, or more than
  1,048,576 files with several names (hard links). Also: not enough space
  (after the copy, the disk that holds `homes/.enc` keeps the larger of
  10 % and 5 GiB free: "needs X GiB free, Y available"), a live session,
  no unencrypted home to move.
- `migrating` — begun and not done, and `partial` says where the
  unfinished copy is: the copy did not finish; the copy did not match the
  home (`why` names the first entry that differs and what about it — the
  next run copies every file); the home changed after its digest was
  taken; a session opened before the flip; the ciphertext could not be
  written to disk; `homes/<user>` — or a tile home the unfinished copy
  holds a copy of — is not the directory the copy was begun from (deleted
  and made again, or forgotten — nothing is changed: drop the copy to
  start over; a tile home that is new since is simply taken); the volume
  was mounted as a home since (nothing is changed). The unencrypted home
  stays the home in use.

**What a move cannot see.** The home's digest is taken last, after the
copy's; just before the flip a last stat-only walk of the home is compared
with the digest's (every entry's ctime moves with any change). A change
made after that walk looked at an entry and before the flip's write is
not seen — measured, 0.18 s for a home of 51,000 entries on tmpfs (a
cold disk walks slower), and only for a process of xbind's own user or
root on the host (or an admin's unrestricted session that unmasks
`homes/`; no session of the person can start meanwhile). Such a change
stays in the kept original.

Errors: 403 not an admin; 404 no such account, or the root token's home
(`owner` has no account and is never moved); 409 a home that cannot be
judged (its state — one rolled back to "migrating" while xbind's record
says encrypted —, a detached volume, a kept original — below), or a run
already under way (one home is moved at a time); 503 a sealed vault, a
workspace without `--isolate` or without a vault passphrase, or a host
that cannot mount an encrypted home. `--homes-encrypt=off` does not stop
an asked-for move; the answer says so in `notes`. `bx homes migrate
<user>` asks it and prints the outcome.

`DELETE /api/xbin/homes/{user}/migrate` (admins) drops an unfinished copy:
only a volume in state migrating, that no hold has open, and that a look
inside finds never mounted as a home; it is renamed out of the account's
name and removed. The unencrypted home is not touched; an encrypted home
is never dropped. `{dropped}` — the volume's directory. 409 when there is
nothing to drop, or a move is under way. `bx homes migrate --drop <user>`.

**A deleted account's kept original.** When an account whose home was
moved is deleted and its id is given again, `homes/<id>` is the earlier
account's kept original, recognised by the directory itself (its device,
inode and birth time, recorded at the flip — not by its path): it is
given to nobody — the new account's sessions (and a move of its home) are
refused with the reason. It is never moved to `data/orphans/`. To let the
new account have a home of its own, an admin **moves the kept original
out of `homes/`** (for instance into the deleted person's orphans,
`data/orphans/<id>-…/`, or off the host) — or deletes it, if that old
plaintext is to go: the new account's next session then makes its own
home. Put back at `homes/<id>`, it is refused again. Do the same with
`data/home-copies/<id>/`: the earlier account's kept tile-home originals
there are not recognised yet, and would reach the new account of that id
(listed as its kept rows when its home is encrypted, bound in its
sessions on those tiles when it is not).

## What a session meets for its home

Opening a terminal (`/ws/term`) or an agent session (`POST /term/sessions`)
is refused — the error says which, and nothing is made — when:

- the vault is **sealed** and the person's home is encrypted, or does not
  exist yet and would be created encrypted: "the vault is sealed — an
  admin has to unseal it before terminals and agent sessions can start";
- the person's encrypted home cannot be judged: a volume whose state does
  not read, xbind's record of a volume that is not there (`homes/` on a
  disk that is not mounted), an account whose record lost the instance its
  volume is keyed by (an older `users.json` restored) — "an admin
  re-attaches it";
- an earlier server of the home could not be ended and may still be
  running;
- the home is encrypted and xbind runs without `--isolate`, or this host
  cannot mount it — never opened any other way;
- the account the request was authenticated as is not the account with
  its id any more (deleted, and made again in between);
- xbind is stopping.

A session on a tile the person has not trusted has that tile's fresh
home (D255); when the person's home is encrypted it is kept in their
volume and opened the same way, so the same refusals apply to it. A
person whose home is not encrypted is not affected by any of these. The
session row's `home.encryption` says how the home is kept
([protocol/signins.md](signins.md)); a session whose home is created by
its start says so in its first lines. When the home's server ends — it
crashed, it was killed, the vault was sealed — that person's sessions on
it end, each saying why in its last lines; the next session starts it
again.

## The seal's share

`POST /api/xbin/vault-seal` drops the vault's key first, then ends every
session on an encrypted home (saying why in each) and each home's server
— its key with it — every person's at once, before it seals the tile data
as before. It can take a minute or so; a client that stops waiting has
not stopped the seal. Its answer gains:

```
endedSessions,        // how many sessions it ended
homesError?, homesStuck?   // a home's server that could not be ended (the
                           //  accounts): its key may still be in memory — said
                           //  here and in GET /alerts until it is gone
```

## Alerts

`GET /alerts` shows admins, for as long as each holds: `kind: "homes"`
(`crit`) — a home's server that could not be ended, xbind's record
unreadable; `kind: "homes-not-encrypted"` (`warn`) — new homes are not
created encrypted, and why.
