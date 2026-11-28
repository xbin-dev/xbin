# Each storage name has one tile; '~' is refused in new tile names

**BREAKING for a workspace whose tiles already share a storage name, and
for new tile names with '~'.** Security fixes of 2026-11-27, closing holes
present in every release up to v0.3.85. [elements.md](/docs/elements.md)
§Tile paths and the names xbind keeps is the reference.

## What changed

xbind keeps a tile's state under its **storage name** — the first 24 bytes
of its path (`/` written as `~`) and a 32-bit hash: its vault
(`data/vault/<name>.json`), its build (`.xbin/build/<name>/`), Go caches,
env layer, terminal layer, logs, run directory, cgroup, backup archives,
PRs and prefs buckets. A scope's resource data is kept under its **scope
data key**, the path with `/` written as `~`. Neither name is one-to-one,
so two paths could share one — and with it the other's secrets, its
backend binary, and the terminal environment its people open.

**What holds a name.** From this release each name has one owner path,
recorded in `data/tile-names.json` (xbind's own; never in a sandbox): a
tile, from its creation, and a scope. At the first boot xbind gives every
tile its names, and the paths it holds records for (an offloaded tile, an
owner entry, a deployment record, a grant, a PR target) theirs. A claim
stays when its tile is removed, so a removed tile's vault and layer go to
no other path, and the same path re-created gets them back. A name is free
again only once its path has been gone for 30 days (across a restart of
xbind), nothing is left under it — a vault, resource data, a terminal
layer, a build, a log, anyone's prefs for it, an owner entry, a grant, a
deployment or checkpoint record — and no directory kept inert for that
name would take it. Nothing on disk is renamed, moved or deleted, at the
upgrade or at any scan. The first boot is one scan, and writes the table;
the second boot changes nothing. A directory that scan — or any later one —
can't open or list for a reason that says nothing (an I/O error, out of
descriptors, a FUSE server gone) is **pending**, recorded in the table with
why and since when, and admins are alerted while it lasts: nothing beneath
it is registered that wasn't before (the last read is kept), and when a
scan reads one pending since the first boot, the tiles found beneath it
are admitted as the first boot would have — a tile whose directory failed
to open then is never taken for a newcomer. Everywhere else the rules
below hold at once. A path longer than the kernel resolves, one xbind may
not enter, and one that isn't there are answers, never pending: no tile,
as with v0.3.79.

**What a refused directory is: inert.** A directory with an `xbin.json` or
`index.html` is not a tile, and nothing in it is served, framed, run or
given a vault or resources — nor is it part of the tile it sits in, its
checkpoints or its deployments — when:

- another path holds its storage name: `<path> is not registered as a
  tile: its storage name <key> (…) is <tile>'s — rename this directory`
  ("another path" for a reader who can't see that tile);
- it met other paths sharing a name none of them held — two new
  directories in one scan, or tiles that already shared one at the first
  boot: **contested**, all inert until a workspace admin assigns the name;
  no later scan, rename of the others, or route gives it to one;
- it is spelled with `~` and xbind didn't know it (new tile names can't
  hold `~`, like `+`);
- it appeared after the upgrade and its path is over 1 KiB;
- its name is new to it and xbind keeps state under that name that no
  claim explains — a vault, a terminal layer, a build, resource data … left
  by a tile removed before this version (with no record of it), or made
  while an older xbind ran: it stays inert until an admin who knows the
  state is this directory's assigns it the name;
- it lies inside such a directory.

The shell's alert, the admin console, `bx doctor`, `bx tile-names` and `GET
/api/xbin/components/<path>` say which. Creating a tile at a path whose
name another path holds or several contest is refused for everyone, admins
included, on every creation route and `bx new` (403; 409 for a create
racing another for the same name), and so is creating one at or beneath an
inert directory (409) — a path beneath one inside a tile is that tile's
tree: nobody else makes a tile there, and its owner settles the directory
through an admin's assignment. **A refused creation changes nothing**: no
claim, nothing moved aside, nothing written.

**Directories inside a tile.** A terminal opened in a directory inside a
tile, and a frame of a tile's sub-path, used to keep their layer and prefs
bucket under the directory's own storage name — the one a ground path
could share with a tile. They are now named after the tile and the
directory's full path (`.xbin/term/<tile's name>+<32 hex digits>`,
`data/prefs/<user>/<tile's name>+<32 hex digits>.json`), which no other path
can share; they claim nothing. A tile's own layer and prefs keep their
names. **A terminal opened in a sub-directory of a tile starts with a fresh
root layer once after the upgrade**: the layer an older xbind kept for that
directory, under `.xbin/term/<the directory's storage name>`, is never
mounted again — xbind can't tell it from one a ground directory would take
— but stays on disk, untouched. Admins see how many there are in the
alert, and each in `GET /api/xbin/tile-names` (`bx tile-names`); a
directory that later becomes a tile under such a name stays inert until an
admin assigns it.

A sub-path frame's remembered layout and other prefs **start fresh once**.

**Re-creating at a removed tile's path.** Unless the creator is the person
the path's owner entry names (re-creating your own tile keeps everything,
as before — and, of the nested tiles under it, those whose owner entry is
theirs), a creation route (`/create`, `/clone`, `/templates/new`,
`/builtins/import`, `/git/import`) first moves the runtime state the
removed tile left under the names of the path and of every nested tile
under it that still holds one — terminal layers, whatever they
hold, their directories' layers, env layers, builds, Go caches, logs,
people's prefs for them, and the tile sandboxes the removed manager tile
defined (stopped; their definitions and state) — to `.xbin/aside/<UTC
time>-<key>/`, and says so in its answer (`movedAside: {dir, path, time,
moved, kept}`; `kept`: the vault, resource data, PR and backup records it
left). A create refused or failing after the move puts it all back and
drops its claim — and removes what its writer had written (a scaffold, a
builtin or a template whose write failed midway: everything in a directory
the create made, and in a directory that was there only what is new), and
puts back the removed tile's deployment record and journal it reset; only
what could not be put back is said, in the error answer. Every terminal layer that moves is held while it moves: its
sessions are ended, and one that still holds on is named in a 409 (try
again). An org's
or the workspace's tile has no such person, so its leftovers are always
moved. Until now the new tile silently mounted the removed one's terminal
layers, built with its caches and inherited its sandboxes. A move that
fails fails the create, with nothing claimed. Vault secrets, resource data
(new in the list), grants and entries left there still refuse a member; an
admin creates there and keeps them, as before. A directory that appears on
disk (a restored branch, `git checkout`) moves nothing.

**Also:**

- **New user ids**: `root` is refused for a new account (its preferences
  are the owner token's; SSO's `root@…` becomes `root-2`), and so is an id
  whose storage name is an existing account's. An existing `root` account
  keeps working; admins get an alert.
- `GET /backups?component=`, `POST /restore` and `POST /lifecycle` answer
  409 for a path whose storage name is another's. **A restore claims the
  path's names** before it stops the tile or writes anything, as a
  creation does: restoring a tile whose path holds no claim — every tile of
  a disaster recovery into a fresh workspace, one removed before the
  upgrade, one whose claim was pruned — brings it back registered, its
  state its own, and takes the scope data key when its archive roots a
  scope; a restore that fails drops what it claimed. The `~` rule is for
  new names only: a `~` tile is restored, or brought back from offload, as
  before. A restore is refused (409, with nothing stopped or written) when
  another path holds the storage name or the scope data key, the name is
  contested or may be a tile's in a directory not read yet (pending, below),
  the archive roots a scope and another registered tile or scope spells
  the same scope data key (`apps/a~b` beside `apps/a/b`), or the path lies
  inside an inert directory.
- `bx tile-names assign` of a name a registered tile holds is refused with
  what would move — the vault, build, terminal layer, resources — unless
  forced (`--force`); the tile that held it then stops being one.

## Who's affected

- **A workspace where two tiles share a storage name.** Both stop running at
  the upgrade, and the alert names them. It takes paths with the same first
  24 bytes and a 32-bit hash collision: one chance in four billion per
  pair, which a workspace of ~10^4 nested pages under one 24-byte prefix
  makes about 1 % likely — or someone chose the name. It is either an
  accident or an attack: check who made the newer one.
- **New tiles whose path holds '~'** — by any creation route, or a
  directory with an `xbin.json` or `index.html` made by hand. Existing ones
  keep working, and are restored and brought back from offload as before.
- **A restore of a tile whose archive roots a scope while another live tile
  or scope spells the same scope data key** (`apps/a~b` and `apps/a/b`):
  refused, 409; rename one of them.
- **While a directory is pending since the upgrade** (unreadable at its
  first scan): a new tile whose storage name could be one of a tile in it
  is refused, 409 "not yet", until it is read.
- **New accounts named `root`**, or with an existing account's storage name.
- **A member creating a tile where only a removed scope's resource data is
  left**: refused, as for the other leftovers.
- **A directory made by hand after the upgrade with a path over 1 KiB**, and
  **one appearing under a name that still has state nothing explains** (a
  tile removed before the upgrade with no record left, restored from git;
  a tile made while running an older xbind): inert until an admin assigns
  it.
- **Terminals in sub-directories of a tile** and **sub-path frames'
  prefs**: start fresh once.
- **Re-creating someone else's removed tile**: the old terminal layer and
  build are no longer inherited (they are in `.xbin/aside/`).

Everyone else sees no change: an ordinary workspace boots with every tile
as before, and `data/tile-names.json` is the one new file.

## How to migrate

- **An inert directory whose name another path holds**: rename it (any path
  whose first 24 bytes differ, or another name). Don't assign it the name:
  that would hand it the other tile's vault, build and terminal layer.
- **A contested name**: decide which path the vault, build and data belong
  to, `bx tile-names assign <that path>` (`POST
  /api/xbin/tile-names/assign`; the answer spells out what moves), and
  rename the other.
- **A directory refused for state nothing explains**: if that state is
  this directory's (a restored tile, one made while downgraded), `bx
  tile-names assign <path>`; otherwise rename the directory. `bx
  tile-names` lists every inert directory, contested names, the state no
  claim explains and what creates moved aside; `bx tile-names <path>` says
  what owns a path's names. `bx tile-names release <path>` drops a removed
  tile's names once its state is gone or meant for the next tile created
  there.
- **Something moved aside you want back**: each create's directory under
  `.xbin/aside/` holds `moved.json` (the path, the time, what moved, what
  was kept, any error) and every moved store under its workspace-relative
  path. To put a terminal layer back, stop the tile's terminals and move it
  by hand: `mv .xbin/aside/<dir>/.xbin/term/<key> .xbin/term/<key>` (the
  build and caches are rebuilt anyway); tile sandboxes: their state back
  to `.xbin/sbx/<key>`, and their definitions from the directory's
  `sandboxes.json` into `data/sandboxes.json` (the same shape) while xbind
  is stopped. Remove what you don't want; xbind never deletes anything
  there.
- **A terminal layer of a sub-directory you miss**: it is still at
  `.xbin/term/<the directory's old storage name>` (`bx tile-names` lists
  them); copy what you need from its `upper/` into the directory's new
  layer (`.xbin/term/<tile's name>+<32 hex digits>`) by hand, or reinstall.
- **A pending directory** (`bx tile-names`, the admins' alert): make it
  readable — the disk, the mount, the descriptors — and the next scan
  decides what is beneath it.
- **'~'**: pick another character for new tiles.
- **An account named root**: move the person to an account of another name.
- **`data/tile-names.json` that can't be read** (it fails the boot,
  saying why; one written by a newer xbind says so): run the xbind that
  wrote it, or move the file aside to have xbind claim the names of the
  tiles there anew. A removed tile's names are then forgotten.
- **Downgrading**: an older xbind ignores `data/tile-names.json` and
  `.xbin/aside/`, and shares names again as before; it uses the old names
  for directories' terminal layers again, so the layers this version made
  for them are ignored (they stay on disk, and are used again after the
  next upgrade). At the next upgrade the table is read again: a tile the
  older xbind made that left state under its name is inert until an admin
  assigns it, and layers it made for sub-directories are not mounted.
  `data/scope-keys.json`, where D118 kept
  contested scope keys, is read once at the first boot and no longer
  written.

## Why

A storage name can be ground: a member who may create a tile, or who
writes one whose path shares another's first 24 bytes, makes a directory
whose name hashes the same in seconds. That tile's backend then read the
other tile's vault secrets, its build landed where the other tile's backend
binary is started from, and a terminal opened in it mounted the other
tile's terminal layer — everyone who opened a terminal there ran what it
left. Renaming every tile's stores would move each workspace's state and
break a downgrade, so tiles keep their names and each gets one owner; only
the stores of directories, which no tile names, get names of their own.
