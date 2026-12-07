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
repository's version tags. Without an `@` it follows the repository's
default branch.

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
  `{"kind":"branch","name":"main"}`, `{"kind":"tags"}` or
  `{"kind":"pin","name":"v1.2.0"}`.
- The answer names the tile's `path`, its `import`, the grants waiting for
  approval, and the id of its first deploy. A tile with a backend is built
  and started by that deploy; watch it in the deploy log (`GET
  /api/xbin/deployments/log?tile=<tile>`, where it reads `how: "import"`).
- An import that is refused leaves nothing behind: no directory, no record,
  no stored code.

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
