# Each storage name has one tile; '~' is refused in new tile names

**BREAKING for a workspace whose tiles already share a storage name, and for
new tile names with '~'.** A security fix of 2026-11-27, closing a hole
present in every release up to v0.3.85.
[elements.md](/docs/elements.md) §Tile paths and the names xbind keeps is
the reference.

## What changed

xbind keeps a tile's state under its **storage name** — the first 24
characters of its path (`/` written as `~`) and a 32-bit hash: its vault
(`data/vault/<name>.json`), its build (`.xbin/build/<name>/`), Go caches,
env layer, terminal layer, logs, run directory, cgroup, backup archives,
PRs and prefs buckets. A scope's resource data is kept under its **scope
data key**, the path with `/` written as `~`. Neither name is one-to-one,
so two tiles could share one — and with it the other's secrets, its
backend binary, and the terminal environment its people open.

From this release each name has one owner path, recorded in
`data/tile-names.json` (xbind's own; never in a sandbox):

- **At the first boot** xbind gives every tile its names. Nothing on disk
  is moved or renamed.
- **A directory whose storage name another path owns is not a tile**: no
  backend, vault, build, resources, terminal layer or frame of its own. Its
  files are served as those of the tile it sits in. An alert (the shell's
  banner, the admin console, `bx doctor`) and `GET
  /api/xbin/components/<path>` say why: `<path> is not registered as a
  tile: its storage name <key> … belongs to <tile> — rename the directory; a
  workspace admin can give the name to it instead (bx tile-names assign
  <path>)`. A reader who can't see the other tile reads "another tile".
- **Creating** a tile at such a path is refused for everyone, admins
  included, on every creation route and `bx new`: 403 `can't create <path>:
  its storage name <key> … belongs to <tile> — pick another path` (409 when
  a create racing for the same name took it first).
- **Names stick to a removed tile.** Its vault, data and build may still be
  on disk, so a later path with the same name does not take them over. The
  same path re-created gets them back. A scope's data key, too: until now a
  key passed to another scope once its holder's directory was gone (D118).
- **'~' in a new tile's path is refused**, like '+': 403 `can't create
  <path>: '~' isn't allowed in tile names ("/" and "~" map to one data key)
  — pick another path`. A directory spelled with '~' that appears after
  the first boot is not a tile.
- **Two tiles that already shared a name at the first boot** are both
  refused, with the reason, until an admin decides. xbind never guesses
  which one was there first.
- A terminal opened in a directory whose layer name another path owns is
  refused; a frame of such a sub-path reads empty prefs and can't write
  any; `GET /backups?component=`, `POST /restore` and `POST /lifecycle`
  answer 409 for a path whose storage name is another's.

## Who's affected

- **A workspace where two tiles share a storage name.** Both stop running
  at the upgrade, and the alert names them. This takes paths with the same
  first 24 characters and a 32-bit hash collision: about one chance in four
  billion per such pair, or someone chose the name to share another tile's
  state. Treat it as the latter: look at who wrote the newer one.
- **A tile whose path holds '~' that is made after the upgrade** — by any
  route, or a directory with an `xbin.json` or `index.html` made by hand.
  Existing ones keep working.
- **A tile made at the path of a removed one with the same name** (not the
  same path). It gets the refusal above where it used to inherit the
  removed tile's vault and build.

Everyone else sees no change: an ordinary workspace boots with every tile
as before, and `data/tile-names.json` is the one new file.

## How to migrate

- **A refused directory**: rename it (any path whose first 24 characters
  differ, or another name, is fine), or have a workspace admin give it the
  name: `bx tile-names assign <path>` (`POST /api/xbin/tile-names/assign`).
  Assigning takes the name, and what its stores hold — vault, build,
  terminal layer, data — from the path that had it, which is refused from
  then on if it is still there.
- **Two tiles that already shared a name**: decide which one the vault,
  build and data belong to, `bx tile-names assign <that path>`, and rename
  the other.
- **A removed tile's names**, once its state is gone or meant for whoever
  takes the name next: `bx tile-names release <path>` (`POST
  /api/xbin/tile-names/release`). `bx tile-names` lists every refused
  directory and `bx tile-names <path>` what owns a path's names.
- **'~'**: pick another character for new tiles. A '~' directory made since
  the upgrade can be admitted as it is by an admin (`bx tile-names assign
  <path>`), which also gives it the scope data key when it is a scope.
- **Downgrading**: an older xbind ignores `data/tile-names.json` and shares
  names again as before. The file is read again at the next upgrade; a tile
  removed in between keeps its names. `data/scope-keys.json`, where D118
  kept contested scope keys, is read once at the first boot and no longer
  written.

## Why

A storage name can be ground: a member who may create a tile, or who
writes one whose path shares another's first 24 characters, makes a
directory whose name hashes the same in seconds. That tile's backend then
read the other tile's vault secrets, its build landed where the other
tile's backend binary is started from, and a terminal opened in it mounted
the other tile's terminal layer — everyone who opened a terminal there ran
what it left. Renaming every store would move each workspace's state and
break a downgrade, so the names stay and each gets one owner.
