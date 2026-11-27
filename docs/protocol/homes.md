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
            refused? }],   // a session of theirs would be refused now: why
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
