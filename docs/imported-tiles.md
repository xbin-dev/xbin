# Imported tiles

An **imported tile** is a tile whose code comes from a git repository, or
from one folder of a repository. The repository is the source of truth: the
workspace holds no copy of the code that anyone edits. This page says what
such a tile is, how to make one, what the folder must hold, and what you can
and can't do with it. The routes are in
[protocol/imports.md](/docs/protocol/imports.md).

This is not the Tile Manager's "from git" (`POST /api/xbin/git/import`).
That one clones a repository once, into the tile's directory, and gives you
an ordinary tile you edit here. An imported tile stays the repository's.

## The words

| Word | Meaning |
|---|---|
| **imported tile** | a tile whose code comes from a git repository |
| **source** | the repository's address, the folder in it, and what the import follows |
| **follows** | a branch, the repository's **version tags** (the highest `v1.2.3`-style tag), or one **pinned** tag or commit |
| **version** | one commit of the source; shown as its tag when it has one, else the commit's first seven digits |
| **update** | moving `main` to a newer version |
| **check** | asking the repository what it publishes now |
| **wait** | how long a version must have been seen before it is installed by itself |
| **held** | updates are stopped at a version until someone resumes them |

## What you get

- The tile's `main` is pinned to a checkpoint that xbind made from the
  repository's files at one commit. Pages and the backend come from that
  checkpoint; a restart runs it again and compiles nothing new. This is the
  machinery of [tile-deployments.md](/docs/tile-deployments.md), and `main`
  is the tile's primary.
- The tile's directory in the workspace is **empty**. A terminal opened on
  the tile starts in an empty directory; the tile window's Files lists the
  version `main` runs, and every file opens read-only.
- The grants its code asks for (`uses` in its `xbin.json`) are filed as
  pending, as for any tile: someone approves them after the import. Its
  roles, interfaces, deps and limits are the ones the repository declares.
- Its deployment record says where the code comes from and which version
  runs: `GET /api/xbin/deployments?tile=<tile>` carries it as `import`, and
  every row of `GET /api/xbin/components` for an imported tile has `import:
  {spec, version}`.

## Importing one

What you type is the **source**, in one of these forms:

- `github.com/acme/calendar` — a repository, by host and path;
- `github.com/acme/tiles/calendar` — a folder of a repository;
- `github.com/acme/calendar@v1.2.0` — with `@` and a branch, a tag, a commit
  or `latest`;
- a git address: `https://example.com/x/repo.git`, `ssh://…`,
  `git@host:owner/repo.git`, with the folder after `.git/` or after `//`
  (`https://example.com/x/repo.git//tiles/calendar`);
- the address of a folder as a browser shows it on a known host:
  `https://github.com/acme/tiles/tree/main/calendar`.

What follows the `@` decides what the import follows: a branch follows that
branch; a tag, or a commit, pins it there; `@latest` follows the
repository's version tags, and `@calendar-v*` the version tags with that
prefix. **Without an `@` it follows the version tags when the repository
has any for that folder, else its default branch** — a release is a tag,
so a CI pipeline can run on the branch and nothing is installed until a
release is tagged.

A version tag is a prefix followed by `v1`, `v1.2` or `v1.2.3` (the `v`
may be left out; no `-rc1` or other suffix). For a folder, xbind looks for
the tile's own releases first, in the forms the common release tools write
them — for the folder `tiles/calendar`: `tiles/calendar/v1.2.0` (Go's),
`calendar/v1.2.0`, `calendar-v1.2.0` (release-please), `calendar@1.2.0`
(changesets) — and then the repository's own `v1.2.0`. Another tile's
releases in the same repository are never versions of this one.

Look first, then import:

```sh
S=github.com/acme/tiles/calendar
curl -s -H "Authorization: Bearer $XBIN_TOKEN" "$XBIN_URL/api/xbin/imports/resolve?source=$S"
# → the source made exact, the version it names now, the tile found there, a free path for it

curl -s -H "Authorization: Bearer $XBIN_TOKEN" -X POST "$XBIN_URL/api/xbin/imports" \
     -d '{"source":"github.com/acme/tiles/calendar","dryRun":true}'      # what it would create; nothing is made
curl -s -H "Authorization: Bearer $XBIN_TOKEN" -X POST "$XBIN_URL/api/xbin/imports" \
     -d '{"source":"github.com/acme/tiles/calendar","path":"apps/calendar"}'
```

- **Who:** whoever may create a tile at that path, with the same rules as
  creating a blank one (the owner, the path, an organisation's Create
  permission). `owner` in the body is `/create`'s.
- **`path`** is where the tile goes; left out, it is `apps/<the folder's or
  the repository's name>`, numbered when that is taken.
- **`follow`** chooses what it follows when the source's text doesn't:
  `{"kind":"branch","name":"main"}`, `{"kind":"tags"}` (the version tags,
  their prefix found as above), `{"kind":"tags","name":"calendar-"}` (those
  with that prefix) or `{"kind":"pin","name":"v1.2.0"}`.
- **`policy`** sets the tile's own updates (below); left out, the
  workspace's apply.
- The answer names the tile's `path`, its `import`, the grants waiting for
  approval, and the id of its first deploy. A tile with a backend is built
  and started by that deploy; watch it in the deploy log (`GET
  /api/xbin/deployments/log?tile=<tile>`, where it reads `how: "import"`).
- An import that is refused leaves nothing behind: no directory, no record,
  no stored code.

With `bx`, in a terminal: `bx import github.com/acme/tiles/calendar` (it
shows what it would create and asks), `bx import ls`, `bx import status
apps/calendar` ([bx.md](/docs/bx.md)).

## What must be at the folder

- An `xbin.json`, or an `index.html`, at the folder you name (the
  repository's root when you name none). Nothing is required at the
  repository's root, so one repository can hold many tiles.
- Everything its `uses` name must exist in this workspace: a tile or a
  resource that doesn't is a refusal that says which, not a warning.
- A folder that holds another tile further down (a nested `xbin.json`) is
  imported whole, as one tile.
- A tile with a backend (`runtime` go, node or python) needs a host that
  runs tiles isolated (`xbind --isolate`). On a host that doesn't, the
  import is refused: `This tile has a backend, and this host doesn't run
  tiles isolated, so it can't be imported here. Its pages alone could be;
  ask the host's admin to start xbind with --isolate.`
- The checkpoint caps apply to the folder: 200 000 entries, 2 GiB of
  content, 256 MiB for one file. Only the folder you name counts, not the
  rest of the repository.
- Git submodules are not brought: a folder that has one is refused, naming
  it. The repository must hold those files itself.

## The lock

Nobody deploys other code onto an imported tile's `main`, and nobody moves
its primary: not a tile manager, not a workspace admin. Deploy, promote,
roll back, reload now, resuming or attaching live reload onto `main`,
reassigning the primary and protecting or unprotecting it all answer:

```
apps/calendar runs github.com/acme/tiles/calendar: its code changes by
updating the import. To change it, get your change into the repository, or
stop following it.
```

The answer is a `409` whose `refusal` is `imported`, for a dry run too, and
`bx` prints the sentence. What stays as on any tile:

- **Restart**: `POST /api/xbin/deployments/deploy {"tile": "<tile>",
  "restart": true}`.
- **Other deployments.** `bx deployment add staging --from primary` gives the
  tile a second deployment that runs the same version, with its own data and
  URL; you operate and remove it as on any tile.
- **Data, secrets, limits, grants, lifecycle** (disable, enable), backups of
  its data, and a partition mode's switch.

Nothing can be deployed from the tile's own directory while it is empty:
adding a deployment from the work tree, or pointing live reload at one,
answers `409`.

## Updates

xbind keeps an imported tile up to date with its repository. This section
is for the people who run the workspace and the tile; the routes are in
[protocol/imports.md](/docs/protocol/imports.md).

**Checking.** Once a day, xbind asks each imported tile's repository what
it publishes now — one short question, nothing is downloaded. Each tile is
asked at a time of day of its own, so a workspace's tiles, and the
workspaces that import from one repository, don't all ask at once. A
person with write access can ask at once: **Check for updates** in the
tile's Deploy panel, or `bx import check`. A pinned tile is never checked
by itself (it never updates); a person's check tells what newer version
tags exist. When the repository can't be reached, xbind tries again in an
hour, then in four, then at the usual time, and says why on the tile.

**The wait, and its clock.** A newer version is installed once this
workspace has known of it for the tile's **wait** — none by default, or
one day, three days, a week. The wait counts from when xbind first saw the
version, never from the date written in the commit (whoever made the
commit wrote that date). With a daily check and a one-day wait, a version
is installed between one and two days after it was published: time for
someone to notice a bad release and take it back first. Restarting xbind
doesn't restart the wait.

**What is never installed by itself:**

- a version the repository no longer publishes: a branch reset past it, a
  tag deleted or moved. It is dropped, and the next newer one is tried;
- a version whose install failed (its backend didn't build, or it didn't
  start): `main` keeps running what it ran, and nothing is tried again for
  that version until a person does, or a newer version comes;
- a version that needs a person: it would switch the tile's partition
  mode, it isn't a tile any more, its `xbin.json` doesn't parse, or it
  uses something that doesn't exist in this workspace. New uses that are
  merely not granted yet don't stop an update: they wait for approval as
  for any tile;
- anything, while updates are **held**, or in mode **notify**.

**Modes.** **Install by themselves** (`auto`, the default): xbind installs
a version once its wait is over. **Tell tile managers** (`notify`): they
are told of each new version and install it themselves. Each tile can
have its own mode and wait; the workspace's apply otherwise, and a
workspace admin sets those, with how often tiles are checked (every 24
hours by default, at least every hour; at most every 30 days), in the
admin console's Imported tiles section or `PUT
/api/xbin/workspace-settings {"imports": {"mode": "auto", "wait": "24h",
"every": "24h"}}`.

**What tile managers can do** — the tile's owner, its organisation's
admins and workspace admins, in their own session:

- **Update now**: install the newest version seen (or one they name),
  whatever the wait and the mode — also a version that failed or needs a
  person;
- **Roll back** to a version the tile ran before (its deploy log lists
  them). Updates are then **held** there until someone resumes them. A
  roll back can name only a version this tile ran: a commit the repository
  never published as a version, even one its host would hand out, is
  refused;
- **Hold** and **Resume** updates;
- change the tile's **mode**, **wait** and what it **follows** (a branch,
  the version tags, or a pin). A new choice is checked with the repository
  at once, and its version installs at once unless updates are held;
- **Stop following** the repository (below).

Someone with write access sees all of this and can check; someone who can
only read the tile sees where its code comes from and the version it runs.

**What people are told.** Nothing, for an update that goes through by
itself: the deploy log has it (`how: "import"`, by `xbind`). The tile's
managers get an alert — in every shell, beside the tile — and one push
notice to their devices when an update waits for them (mode notify, or a
version that needs a person), when an update failed, or when the last
three checks couldn't reach the repository. The alert goes when the
reason does. Nobody else is told, and nothing tells someone who can't read
the tile which repository it comes from.

**Stop following.** The tile keeps running the version it runs and stops
updating: it becomes a tile like any other whose `main` is pinned, and the
lock is gone. Resume live reload on `main` to make it a plain tile again.
To follow the repository again, import it again.

## Credentials

xbind fetches with what the host has, as the Tile Manager's "from git" does:

- an `https://` source is fetched without credentials: the repository must
  be public, or readable from this host without a password;
- an `ssh://` or `git@host:…` source is fetched with the SSH key of the
  account xbind runs as (its `~/.ssh`, read-only, with its `known_hosts`).
  For a private repository, add that host key to the repository as a
  read-only deploy key.

Nothing is stored in the workspace, and an address with a password in it is
refused: put the credential in the host's git configuration, never in the
address.

## Backups, removal and other xbinds

- **A backup** of an imported tile carries its deployment record, the
  import included, and its checkpoint store, as for any tile that has
  deployments ([tile-deployments.md](/docs/tile-deployments.md)).
- **A restore** brings back the tile's data. This release doesn't put a
  deployment record and checkpoint store back, for any tile; an imported
  tile restored where none stood therefore has neither code nor a record,
  and is no tile until you import its source again at that path (xbind logs
  the source and the commit the archive ran).
- **Copying** an imported tile (clone, or instantiating it as a template)
  is refused: there are no files in the workspace to copy. Import its
  source again at the new path.
- **Removing** it is removing its (empty) directory, as for any tile. Its
  record and stored code stay as leftovers of the path, which an admin
  creates over.
- **A transfer** (`bx owner --transfer`) keeps the import.
- **An xbind that predates imported tiles** (it has tile deployments, and
  doesn't know `import`) keeps the record as it is and treats the tile as
  any tile whose `main` is pinned: it keeps serving the version it ran. It
  doesn't lock it, shows `the work tree has no valid xbin.json; serving the
  pinned primary` for the empty directory, makes that directory a git
  repository of its own, and leaves the import's entries out of the deploy
  log it reads. Upgrading again brings the import back whole.
- **While tile deployments are switched off** (`--tile-deployments=off`)
  nothing is imported; an imported tile that exists keeps running.
