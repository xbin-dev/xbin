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
- The tile's directory in the workspace is **empty** until you create an
  editable deployment ([Changing an imported tile](#changing-an-imported-tile)).
  Until then a terminal opened on the tile starts in an empty directory; the
  tile window's Files lists the version `main` runs, and every file opens
  read-only.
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

While the tile's directory is empty nothing is deployed from it: a deploy
of the work tree, a reload now, or live reload pointed at a deployment that
exists answers `409`. Adding a deployment that follows the work tree is how
the directory gets its files (next).

## Changing an imported tile

You don't change `main`. You change a copy of the code in an **editable
deployment** that runs beside it, and you get your change into the
repository; the next update brings it to `main`.

### The editable deployment

```sh
bx deployment add dev --attach          # in the tile's terminal; or Create an editable deployment in the tile window
```

The first deployment that follows the work tree **fills the tile's folder**
first:

- with the files of the version `main` runs, byte for byte;
- as a git repository on branch `main`, whose newest commit is that
  version's **import commit** (author `xbin import`, message `Import
  <source>@<version>`, trailers `Xbin-Import-Source`, `Xbin-Import-Commit`,
  `Xbin-Import-Folder`). When the import had earlier versions, their import
  commits are behind it, oldest first: the history of what `main` ran.

Then the deployment is added as on any tile: it follows the work tree with
live reload, at `/c/<tile>+dev/`, with its own empty data. From here the
folder is yours: edit, commit, branch, run a coding agent, as on any tile.
`main` keeps running the repository's version whatever you do there.

- **Nothing is fetched** for it: the files come from what xbind already
  holds.
- **A dry run** (`bx deployment add dev --attach --dry-run`, or `dryRun:
  true`) says `the tile's folder is filled from <source>@<version> first`
  and writes nothing.
- **The folder must be empty.** If somebody put files there, the answer is
  a `409` that names up to five of them (`apps/calendar's folder must be
  empty to be filled with the files it runs, and it holds notes.md. Move
  that out of the folder, then try again.`). Nothing is written around
  them.
- **If the add fails after the folder was filled**, the files stay — they
  are yours now — and the answer says so. Add the deployment again.
- A deployment added `--from primary` reads nothing from the folder and
  doesn't fill it.
- What your `xbin.json` in the work tree **adds** — a `uses` entry, an
  interface, a dep — is added to what the repository's version declares
  and asks for approval like any tile's; it never replaces or removes an
  entry the repository's version has.

### Bringing a newer version into your work

When `main` is updated, your work tree is not touched. The version `main`
runs is on the tile's fetch-only remote as `import/main`:

```sh
git fetch xbin-deploy
git merge import/main
```

It is a fast-forward when you changed nothing, an ordinary merge when you
did: the import commits are the same commits in your repository and on the
remote. The tile window says how the two stand (`2 commits not in the
repository`, `the import is 1 version ahead`), and `GET
/api/xbin/imports?tile=<tile>` carries it as `workTree`. After a roll back
`import/main` names the older version again; a merge then has nothing to
bring.

A terminal opened before the tile had deployments has no `xbin-deploy`
remote: open a new one.

### Sending your change to the repository

Commit in the work tree and run `bx import upstream` in the tile's
terminal: it replays your commits onto the repository's own commit your
work started from, pushes them as a branch with your git credentials, and
prints where to open the pull request ([bx.md](/docs/bx.md#notes-per-command)).
xbind is not involved, and nothing reaches `main` until the change is in
what the import follows and an update installs it.

### Stop following

**Stop following** ends the import: the tile keeps running the code it
ran, and from then on it is an ordinary tile whose `main` is pinned
([tile-deployments.md](/docs/tile-deployments.md)); **Resume live reload on
main** makes it a plain tile again.

- A tile whose folder was never filled is filled first, as above, so that
  it has files to edit. A folder that holds somebody's files refuses it
  the same way, and the tile keeps following.
- A folder that was filled, or was the tile's own, is left as it is.
- `import/main` is no longer served. The import commits in your work tree
  stay, and `bx import upstream` still finds the repository from them.

## Making an existing tile follow a repository

A tile that was made here can become an imported one **in place**: for
instance once its code has been put into a repository as a folder, and it
should run that repository's releases from now on. Its path, data,
secrets, grants, bindings, deployments and files all stay.

```sh
curl -s -H "Authorization: Bearer $XBIN_TOKEN" -X POST "$XBIN_URL/api/xbin/imports/attach" \
     -d '{"tile":"apps/calendar","source":"github.com/acme/tiles/calendar","dryRun":true}'
# → what main would run instead, and whether it is what main runs now
curl -s -H "Authorization: Bearer $XBIN_TOKEN" -X POST "$XBIN_URL/api/xbin/imports/attach" \
     -d '{"tile":"apps/calendar","source":"github.com/acme/tiles/calendar","expect":"c:8c1d2aa","seq":7}'
```

- **Who:** a tile manager (the tile's owner, its organisation's admins, a
  workspace admin), in their own session.
- **The dry run** fetches the version, and says `same: true` when its
  files are exactly what `main` runs now, or how many files differ
  (`changed`), with the checkpoint to look at in the deployment diff. For
  a tile that has no deployments yet it says `same: null`: xbind has no
  checkpoint of what `main` runs to compare with, and a dry run makes
  none. Pause live reload first if you want the comparison.
- **The act** deploys that version to `main` like any update. The tile
  becomes an imported one only when that deploy has gone through: **a
  deploy that fails leaves the tile exactly as it was** — still not
  imported, running what it ran, live reload where it was.
- **Live reload** leaves `main` (your files stay as they are); if it
  followed another deployment, it stays there.
- **Your files are kept as your own.** Nothing fills or rewrites the
  folder, and an editable deployment needs no filling. Their history is
  not connected to the repository's until you connect it once, in the
  tile's terminal:

  ```sh
  git fetch xbin-deploy
  git merge --allow-unrelated-histories import/main
  ```

  After that `git merge import/main` and `bx import upstream` work as in a
  folder xbind filled. Where your files differ from the repository's, that
  first merge asks you to settle the differences, as any merge does.
- **Refused:** a tile that already follows a repository; workspace chrome
  (root, shell, a tile whose code asks for `chrome`), a tile holding an
  `xbin` grant and a tile whose name holds `+` — they can't have the
  editable deployment an imported tile is changed through; a tile whose
  primary isn't `main`; and what importing refuses (not a tile at the
  folder, a backend on a host that doesn't run tiles isolated, `uses` that
  name nothing here).
- `expect` (the dry run's `checkpoint`) and `seq` (its `seq`) make the act
  refuse anything else than what you looked at; on a protected primary
  they are required.

Putting the tile's code into the repository in the first place is your own
git's work: copy the tile's files into a folder of the repository, commit,
and release it as that repository does. Then make the tile follow that
folder.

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
