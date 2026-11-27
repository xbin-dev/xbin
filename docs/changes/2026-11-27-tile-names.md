# Each storage name has one tile; '~' is refused in new tile names

**BREAKING for a workspace whose tiles already share a storage name, for new
tile names with '~', and for re-creating a tile at a removed one's path.**
Security fixes of 2026-11-27, closing holes present in every release up to
v0.3.85. [elements.md](/docs/elements.md) §Tile paths and the names xbind
keeps is the reference.

## What changed

xbind keeps a tile's state under its **storage name** — the first 24 bytes
of its path (`/` written as `~`) and a 32-bit hash: its vault
(`data/vault/<name>.json`), its build (`.xbin/build/<name>/`), Go caches,
env layer, terminal layer, logs, run directory, cgroup, backup archives,
PRs and prefs buckets. A scope's resource data is kept under its **scope
data key**, the path with `/` written as `~`. Neither name is one-to-one,
so two paths could share one — and with it the other's secrets, its
backend binary, and the terminal environment its people open.

From this release each name has one owner path, recorded in
`data/tile-names.json` (xbind's own; never in a sandbox). It holds tiles
and scopes only, by path:

- **At the first boot** xbind gives every tile its names, and the paths it
  holds records for (an offloaded tile, an owner entry, a deployment
  record, a grant, a PR target) theirs. Nothing on disk is moved or renamed.
- **A directory whose storage name another path owns is inert**: no tile,
  nothing in it served, no frame, session, backend, vault or resources, and
  never part of the tile it sits in. An alert (the shell's banner, the
  admin console, `bx doctor`) and `GET /api/xbin/components/<path>` say why:
  `<path> is not registered as a tile: its storage name <key> (…) is
  <tile>'s — rename this directory`. A reader who can't see the other tile
  reads "another path".
- **Paths that meet sharing a name none held** — two new directories in one
  scan, or tiles that already shared one at the first boot — are
  **contested**: all inert until a workspace admin assigns the name; no
  later scan, rename of the others, terminal or prefs write gives it to one.
- **Creating** a tile at a path whose name is owned or contested is refused
  for everyone, admins included, on every creation route and `bx new`: 403
  `can't create <path>: its storage name <key> … is <tile>'s — pick another
  path` (409 when a create racing for the same name took it first).
- **Names stick to a removed tile.** Its vault, data and build may still be
  on disk, so a later path with the same name does not take them over. The
  same path re-created gets them back. A scope's data key, too: until now a
  key passed to another scope once its holder's directory was gone (D118).
- **Re-creating at a removed tile's path** by someone other than its
  previous owner: an admin is shown the leftovers a member is refused for
  (vault secrets, resource data, grants, owner and access entries,
  deployment state) and takes them over with `?takeOver=1`; the runtime
  state — terminal layer, env layers, build, Go caches, log — is moved to
  `.xbin/aside/<UTC time>-<key>/`. Until now the new tile silently mounted
  the removed one's terminal layer and ran its build.
- **'~' in a new tile's path is refused**, like '+'. A directory spelled
  with '~' that appears after the first boot is inert — one made while
  running an older xbind too, once you upgrade again.
- **A directory that is no tile claims nothing.** A terminal's layer in it
  and a frame's prefs bucket of it record their owner directory inside the
  store (`.xbin/term/<key>/owner`, `data/prefs/<user>/<key>.owner`); a store
  from before is adopted by its first user (a warning in xbind's log). They
  are refused while a tile, scope or contest holds the name, or the store is
  another directory's: the terminal doesn't start, the frame reads empty
  prefs and its writes get 409. A frame token is minted only for a tile or a
  directory of one, at most 1 KiB; a path in no tile keeps nothing.
- **Assigning a live tile's name** (`bx tile-names assign <path>`) is
  refused with what would move — the vault, build, terminal layer,
  resources — unless forced (`--force`); the tile that held it then stops
  being one.
- **New user ids**: `root` is refused for a new account (its preferences are
  the owner token's; SSO's `root@…` becomes `root-2`), and so is an id
  whose storage name is an existing account's. An existing `root` account
  keeps working; admins get an alert.
- **One xbind per workspace**: a second one started on a workspace another
  serves stops at boot (`.xbin/xbind.lock`).
- `GET /backups?component=`, `POST /restore` and `POST /lifecycle` answer
  409 for a path whose storage name is another's.

## Who's affected

- **A workspace where two tiles share a storage name.** Both stop running at
  the upgrade, and the alert names them. It takes paths with the same first
  24 bytes and a 32-bit hash collision: one chance in four billion per
  pair, which a workspace of ~10^4 nested pages under one 24-byte prefix
  makes about 1 % likely — or someone chose the name. It is either an
  accident or an attack: check who made the newer one.
- **A tile whose path holds '~' that is made after the upgrade** — by any
  route, or a directory with an `xbin.json` or `index.html` made by hand.
  Existing ones keep working.
- **An admin making a tile at the path of someone else's removed tile**:
  refused until they take the leftovers over (`?takeOver=1`), and the old
  terminal layer and build are no longer theirs to inherit.
- **A tile made at the path of a removed one with the same name** (not the
  same path): refused where it used to inherit the removed tile's vault and
  build.

Everyone else sees no change: an ordinary workspace boots with every tile
as before; `data/tile-names.json` is the one new file in `data/`, and
`.xbin/xbind.lock` in `.xbin/`.

## How to migrate

- **An inert directory whose name another path owns**: rename it (any path
  whose first 24 bytes differ, or another name). Don't assign it the name:
  that would hand it the other tile's vault, build and terminal layer.
- **A contested name**: decide which path the vault, build and data belong
  to, `bx tile-names assign <that path>` (`POST
  /api/xbin/tile-names/assign`; the answer spells out what moves), and
  rename the other.
- **A removed tile's names**, once its state is gone or meant for whoever
  takes the name next: `bx tile-names release <path>` (`POST
  /api/xbin/tile-names/release`). `bx tile-names` lists every inert
  directory, contested names, and state named after no tile xbind knows;
  `bx tile-names <path>` says what owns a path's names.
- **Re-creating someone else's removed tile as an admin**: look at the
  leftovers the refusal lists; take them over with `?takeOver=1`, or clear
  them first. The old runtime state is in `.xbin/aside/`; remove it when
  you are done with it.
- **'~'**: pick another character for new tiles. A '~' directory made since
  the upgrade can be admitted by an admin (`bx tile-names assign <path>`).
- **An account named root**: move the person to an account of another name.
- **Downgrading**: an older xbind ignores `data/tile-names.json`, the
  owner records and `.xbin/aside/`, and shares names again as before. The
  table is read again at the next upgrade; a tile removed in between keeps
  its names. `data/scope-keys.json`, where D118 kept contested scope keys,
  is read once at the first boot and no longer written.

## Why

A storage name can be ground: a member who may create a tile, or who
writes one whose path shares another's first 24 bytes, makes a directory
whose name hashes the same in seconds. That tile's backend then read the
other tile's vault secrets, its build landed where the other tile's backend
binary is started from, and a terminal opened in it mounted the other
tile's terminal layer — everyone who opened a terminal there ran what it
left. Renaming every store would move each workspace's state and break a
downgrade, so the names stay and each gets one owner.
