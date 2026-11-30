# Protocol: homes

Where each person's home is kept (D254, D262; [isolation.md](../isolation.md#your-home-and-what-the-host-sees)).
A person's home is **encrypted** — a gocryptfs volume keyed from the
vault, mounted only inside sessions — where the workspace runs with
`--isolate`, has a vault passphrase and this host can mount one, and the
operator has not switched it off (`--homes-encrypt=off`,
`XBIN_HOMES_ENCRYPT=off`). Every other home is the unencrypted directory
it always was, `homes/<user>`.

**A person who has an unencrypted home gets a new, empty encrypted one**
at their first session where a home can be encrypted (D262). Nothing of
the unencrypted home is carried over: it stays at `homes/<user>`, exactly
as it was — never bound into a session again, never written, moved or
removed by xbind — recorded by the directory's identity (device, inode,
birth time) as that account's *previous home*. While a session of theirs
is open on the unencrypted home, a new one joins it (one person never has
two homes in use); the first one after they have all ended makes the
encrypted home. The session that does says so in its first lines, once.
The root token's `homes/owner` is never touched.

**Switched off** (`--homes-encrypt=off`), no home is made encrypted, and a
person whose previous home is still at `homes/<user>` — the very
directory, by its identity — uses it again: their encrypted home is kept,
untouched and unmounted, and its tile homes are not listed, until it is
switched on again. A person with only an encrypted home (born so, or whose
previous home was removed or replaced) keeps using it. A previous home
restored from a backup has a new identity: it is "not recognised", and
never used.

## `GET /api/xbin/homes` — admins

```
GET    /homes                     admin. where each person's home is kept, and the unencrypted homes kept on this host
```

```
{ homes: [{ user,
            encryption?,   // "encrypted" | "not encrypted yet" | "not encrypted"
                           //  (the root token's homes/owner, listed as "owner")
            why?,          // not encrypted: no-vault | no-isolation | unavailable |
                           //  off | in-use (a session of theirs is open on it)
                           //  | no-account
            says?,         // …in a sentence
            new?,          // no home yet: encryption is what it will be created as
            replaces?,     // their next session replaces the unencrypted home
                           //  with a new, encrypted one (the old one is kept)
            devKey?,       // encrypted with xbin's built-in development key
                           //  (--dev), which is no secret: says says so
            refused?,      // a session of theirs would be refused now: why
            keptTiles?: [path],
                           // their unencrypted tile homes from before the home
                           //  was encrypted (data/home-copies/<user>/<id>/home):
                           //  not carried over, kept until they forget them
            tileHomes? }], // how many of the person's homes on tiles they
                           //  have not trusted the volume holds (D258)
  newHomes: { encrypted, why?, says?, devKey? },   // how a new home is created now
  volumes:  [{ Name, Path, ID, Instance, State, Since, Born, Retired, Err }],
                           // every volume under homes/.enc: Retired — a deleted
                           //  account's home, kept (never opened, never removed);
                           //  one that is neither an account's own nor Retired
                           //  is a detached home an admin re-attaches
  kept: [{ user, path, what, since?, bytes, measuredAt? }],
                           // the unencrypted homes kept on this host (below)
  problems: [string] }     // what could not be ended and may still hold a key;
                           //  xbind's record of the encrypted homes unreadable
```

403 for anyone else. `bx homes status` prints it, and fails while
`problems` is not empty.

**`kept`** is read from the disk at every call: each `homes/<user>` that
no session uses and that is

- `previous` — the person's previous home, which their encrypted home
  replaced (`since`: when);
- `earlier-account` — the previous home of an earlier account with the
  id, deleted since: nobody's now;
- `unrecognised` — an unencrypted `homes/<user>` beside an encrypted home
  that is not the one it replaced: made since (an older xbind after a
  downgrade, by hand) or restored from a backup. Never used.

`path` is absolute; `bytes` is its size on disk as last measured (`-1`:
not yet), measured by a confined `du` at most once an hour. **Anyone with
access to the host can read these until they are removed.** xbind never
removes one and has no route that does: an admin removes one on the host
— `sudo rm -rf --one-file-system -- '<path>'` — and its row goes with it.
Not in the new homes: coding-agent logins kept in the home, SSH keys, git
config, shell history; saved sign-ins are kept in the vault and are still
there. To hand a person a file from their previous home, copy it on the
host into a directory of a tile only they can read, as that tile's files
are owned; or switch encryption off for a while: their sessions use the
old home again, and they copy what they need into a tile of theirs, then
from there into the new home once it is back on.

**A deleted account's previous home.** When an account whose home was
replaced is deleted and its id is given again, `homes/<id>` is the earlier
account's previous home (recognised by its identity): it is given to
nobody. The new account gets an encrypted home of its own beside it; with
the switch off, its sessions are refused with the reason (an unencrypted
home there would be the earlier one's). It is never moved to
`data/orphans/`. Do the same with `data/home-copies/<id>/`: the earlier
account's tile homes there would reach the new account of that id (listed
as its kept rows when its home is encrypted, bound in its sessions on
those tiles when it is not).

## What a session meets for its home

Opening a terminal (`/ws/term`) or an agent session (`POST /term/sessions`)
is refused — the error says which, and nothing is made — when:

- the vault is **sealed** and the person's home is encrypted, does not
  exist yet and would be created encrypted, or is unencrypted and would be
  replaced by an encrypted one: "the vault is sealed — ask an admin to
  unseal it";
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
- where the home is kept changed while the session was starting (another
  session made the encrypted home, or took the unencrypted one): start it
  again;
- xbind is stopping.

A session on a tile the person has not trusted has that tile's fresh
home (D255); when the person's home is encrypted it is kept in their
volume and opened the same way, so the same refusals apply to it. The
session row's `home.encryption` says how the home is kept
([protocol/signins.md](signins.md)); a session whose home is created by
its start says so in its first lines. When the home's server ends — it
crashed, it was killed, the vault was sealed — that person's sessions on
it end, each saying why in its last lines; the next session starts it
again. What the home keeps then is every `write` that returned (no write
cache: it is in the ciphertext before it returns); not a write still
under way, nor a change to a shared mapping that was not `msync`'d
([isolation.md](../isolation.md#your-home-and-what-the-host-sees)). On a
stop of xbind its terminals on encrypted homes are hung up first (a
shell writes its history), then the homes' servers end; those ignore the
service manager's own stop signal (SIGTERM, SIGINT, SIGHUP).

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
unreadable; `kind: "homes-kept"` (`warn`) — unencrypted homes are kept on
this host (how many; `bx homes status` lists them and says what to do);
`kind: "homes-not-encrypted"` (`warn`) — new homes are not created
encrypted, and why.
