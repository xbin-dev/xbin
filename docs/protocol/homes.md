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
            migration?: { instance, result, why?, path?, at },
                           // the last POST …/migrate's outcome (below); at in Unix ms
            verified?: { digest, at },
                           // a migrated home: the digest its unencrypted home
                           //  and its volume both had when the volume became
                           //  the home, and when
            kept?: { path, bytes, allocated, entries, since } }],
                           // a migrated home: the unencrypted original, kept
                           //  on the host as it was (never removed by xbind)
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
encrypted volume (D256): a preflight, a copy, a verify, a flip. Every step
that reads the home or writes the volume runs in a throwaway sandbox (xbind
reads no byte of a home itself). The unencrypted home is bound **read-only**
into those runs and is **never changed, moved or removed**: after the move
it is the *kept original* — never mounted or written again, listed with
its size (`kept`) — and removing it is a separate admin act of a later
release. Until then the host still holds that plaintext.

The person must have **no live session**: nothing here ends one (a later
release does that, and starts moves by itself). No body. The answer comes
when the run is over (a large home takes as long as copying it twice and
reading it twice); a client that goes away does not stop it, and a run
again resumes where it was.

```
{ result,          // "encrypted" | "not-migrated" | "migrating"
  state,           // plain | migrating | encrypted: the home's, at the end
  why?, path?,     // not encrypted: why; path — the entry of the home it is
                   //  about (relative), when there is one
  digest?, verified?, kept?,   // encrypted: as in GET /homes
  copied?, skipped?, written?, // what the copy did (files written, files
                   //  already copied by an earlier run, bytes)
  notes? }         // e.g. that --homes-encrypt=off switches off new homes
                   //  only, and this move was asked for
```

- `encrypted` — the volume is the home from now on (or was already). A
  session opened after it gets the volume, with everything the home had.
- `not-migrated` — the home is not moved, and stays the home in use, with
  the reason: an entry the volume cannot be given (a mount beneath the
  home, an overlay's `user.overlay.*` attribute, a `0:0` character device —
  an overlay's whiteout —, any device node, an owner the sandboxes do not
  map, an extended attribute the volume refuses; each with its `path`),
  not enough space (after the copy, the disk that holds `homes/.enc` keeps
  the larger of 10 % and 5 GiB free: "needs X GiB free, Y available"), a
  live session, or no unencrypted home to move.
- `migrating` — begun and not done: the copy did not finish, the copy did
  not match the home (it changed meanwhile — the next run copies every
  file), or a session opened before the flip. The unencrypted home stays
  the home in use; the partial volume is kept, and a run again resumes it.

Errors: 403 not an admin; 404 no such account, or the root token's home
(`owner` has no account and is never moved); 409 a home that cannot be
judged (its state, a detached volume, a kept original — below), or a run
already under way (one home is moved at a time); 503 a sealed vault, a workspace without
`--isolate` or without a vault passphrase, or a host that cannot mount an
encrypted home. `--homes-encrypt=off` does not stop an asked-for move; the
answer says so in `notes`. `bx homes migrate <user>` asks it and prints
the outcome.

**A deleted account's kept original.** When an account whose home was
moved is deleted and its id is given again, `homes/<id>` is the earlier
account's kept original: it is given to nobody — the new account's
sessions (and a move of its home) are refused with the reason until an
admin decides what it is. It is never moved to `data/orphans/` either.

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
- on a tile the person has not trusted, a session would work on a copy of
  their home (D245) and that home is encrypted: a copy of an encrypted
  home cannot be made yet;
- the account the request was authenticated as is not the account with
  its id any more (deleted, and made again in between);
- xbind is stopping.

A person whose home is not encrypted is not affected by any of these. The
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
