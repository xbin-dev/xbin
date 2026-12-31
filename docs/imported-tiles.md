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

What you type is the **source**. It has one form, the one Go gives a
module: **`host/path[/folder][@ref]`**.

- `github.com/acme/calendar` — a repository, by host and path;
- `github.com/acme/tiles/calendar` — a folder of a repository;
- `github.com/acme/calendar@v1.2.0` — with `@` and a branch, a tag, a commit
  or `latest`;
- `git.example.org/group/sub/repo.git/tiles/calendar` — `.git` (or `//`)
  where the repository ends, on a host that doesn't say it itself (below).

Other addresses are read too:

- an `https://` or `git://` address, with or without `.git`
  (`https://github.com/acme/tiles.git`): the dialogs show it the short way
  as soon as it is pasted, or once typing pauses — `Shown the short way:
  github.com/acme/tiles` under the field — by the rule xbind records it
  with, so the field shows what the tile will say it follows. Known hosts
  drop `.git`; elsewhere `.git` stays where it ends the repository, or `//`
  marks it. A `git://` address becomes the https one (git's own protocol
  isn't encrypted: anyone on the way could swap the code); **Keep git://**
  under the field puts back what was typed, for a host an admin allows
  that way. `bx import` and the API take every form as typed and print the
  short one xbind answers.
- `ssh://…`, `git@host:owner/repo.git` and `http://…` stay as typed, the
  folder after `.git/` or after `//`
  (`git@example.com:x/repo.git//tiles/calendar`); so does an `https://`
  address of a host whose name has no dot (`https://gitserver/team/tiles.git`:
  `gitserver/team/tiles` would name no host), and that address is its
  source. An `@` that names nothing (a trailing `@`) is refused;
- the address of a folder as a browser shows it on a known host:
  `https://github.com/acme/tiles/tree/main/calendar` — xbind finds the
  branch and the folder in it.

**Import imports what the card shows.** The dialog sends the version its
look-up showed; if the repository names another one by the time you click
Import (a release in between), nothing is made: the dialog looks again by
itself, says the repository changed since, and shows what it names now —
click Import once more. `bx import` does the same, asking again.

**Where the repository ends.** On github.com, codeberg.org and
bitbucket.org a repository is always `owner/repo`, and the rest of the path
is the folder. A `.git` or `//` in the path ends it. On any other host —
GitLab with its subgroups, Gitea, Forgejo, sourcehut, a domain of your own —
xbind first asks the host the way `go get` does: `GET
https://<host>/<path>?go-get=1`, and reads `<meta name="go-import"
content="<prefix> git <repository> [<subdirectory>]">` by Go's own rules
(the prefix is the path or its leading whole segments, one tag matches, a
shorter prefix's own page must say the same; only `git`, only an
`https://` repository). The folder is the rest of the path, under the
subdirectory when the tag names one. The source keeps the path as you typed
it (`go.acme.dev/tiles/calendar`), and git is given the repository the page
names, which may be on another host. When the host has no such page, or
its answer isn't one xbind takes, xbind probes as before: the path's first
2, 3, 4 and 5 segments, shortest first, until one answers. The page is
xbind's own request: at most 1 MiB of it is read, for at most 10 seconds,
with no cookie and no credential; its redirects (at most 5) are followed
over https only and to hosts imports may reach ([Which
hosts](#which-hosts)). A page that names a repository on a host imports
may not reach is refused for that, and the sentence says the page named
it: `The page at https://go.acme.dev/tiles/calendar names its repository at
https://10.0.0.5/tiles.git, which is inside this server's network: xbind
doesn't go there. A workspace admin who trusts 10.0.0.5 can add it to the
hosts imports may reach, in the admin console, and look again.` There is
no one-click "Allow imports from …" under it: that button is offered only
for a host you typed, never one a page or a redirect named (the answer's
marker is `named-host`).

**A repository that moved.** A host may answer git with a redirect: a
server that changed its address or its name, `www.` to the bare name, or
to put `.git` on an address (GitLab does). git follows none. xbind
follows a redirect to look, never to install unseen, and an import never
keeps an address that redirects: an address somebody left can be taken by
anyone, and whoever does would feed the tile their code.

GitHub and GitLab do **not** redirect git for a repository that was
renamed or handed to another owner: they keep answering at its old address
themselves, for as long as nobody registers the old name again (checked on
2026-12-07). xbind cannot see such a rename, so nothing here holds for it:
when you rename a repository that tiles follow, make them follow its new
name (Stop following, then Follow a git repository… with the new address;
the tile keeps its data and grants). The day's wait before an update
installs, and "tell me, I install" (notify), are what stand between a tile
and whoever takes an old name.

- **Looking a source up** — the create dialog, Follow a git repository…,
  `bx import`, `bx import attach`: xbind follows the redirect itself, hop by
  hop. It asks what git asked (`<address>/info/refs?service=git-upload-pack`),
  reads the answer's status and `Location` alone — never its body — and
  goes on to the address in front of `/info/refs`: at most 5 hops, each over
  https (an `http://` address of a host an admin allows may stay `http://`
  on that host), each to a host imports may reach, none twice. The look-up
  shows where the repository is — under Repository: `github.com/acme/tiles
  answers at github.com/acme/tiles-2 now.` — and the import records that
  address, not the one you typed. One look-up makes at most 12 requests of
  xbind's own and takes at most 90 seconds, whatever the host redirects:
  past that, `<host> answers with too many redirects or too slowly: …`.
- **An imported tile whose address starts to redirect** (found by a daily
  check, Check for updates, an update or a change of what it follows):
  nothing is installed from it, and nothing is fetched or asked at the
  address it leads to. Its managers are told once (an alert and a push, as
  for an update that waits for a review), and its Source section shows: `The
  repository moved: github.com/acme/tiles answers at github.com/acme/tiles-2
  now. Updates wait until you follow it there.` with one button, **Follow it
  there**. Checks go on and keep that address current; they see no version
  as one to install, and no version's wait starts. Update now is refused
  until then.
- **Follow it there** (`bx import moved <tile>`): xbind follows the chain
  again — it must end where you looked, or it says where it ends now and
  you look again — checks that the new address answers, and the tile
  follows it: its source is the new address; what it follows, its update
  settings, a hold and its history stay, and a roll back still reaches the
  versions it ran at the old address. It is checked at once, and a newer
  version installs as its settings say. A sign-in the tile had for the old
  host is removed when the new address is on another host (a sign-in is
  never sent to another host); make one for the new host if the repository
  is private.
- **The old address answers by itself again** while nobody followed the
  move: someone else may hold that name now. It stays held, with its own
  sentence — `github.com/acme/tiles redirected to github.com/acme/tiles-2
  since 4 December 2026 and now answers by itself again: someone else may
  hold that name now. Look at the repository before updates resume.` — and
  two buttons: **Follow github.com/acme/tiles-2**, and **Stay with
  github.com/acme/tiles** (`bx import moved <tile> --stay`), which keeps the
  old address and lets updates resume from what it publishes now (their
  waits start then).

A redirect that only puts `.git` on the address, on the same host, is the
same repository by its other name: it is followed, the source is recorded
with `.git`, and nothing is said. One that can't be followed says why:
`https://github.com/acme/old answers with a redirect xbind doesn't follow:
it leads on more than 5 times. The repository has moved, or this isn't its
git address: type the address it has now.` A host named by a redirect is
said only when it reads as a host name; anything else is "an address that
isn't a host name".

**Refused**, each with its own sentence: an address with a password or a
token in it; a path on this machine, `file://`, `ext::`, `fd::`; a folder
that climbs out (`..`) or names `.git`; and a host that serves its
repository as plain files (git's "dumb" HTTP). Go fetches from such a host;
xbind doesn't, because git checks nothing of what it sends (no `fsck`) — a
tree other than the one the dialog showed could be what runs: `<address>
serves its repository as plain files, not through a git server: … Import it
from an address where a git server answers for it (GitHub, GitLab, Gitea
and the like), or ask whoever runs <host> to serve it through git.`

What follows the `@` decides what the import follows: a branch follows that
branch; a tag, or a commit, pins it there; `@latest` follows the
repository's version tags, and `@calendar-v*` the version tags with that
prefix. **A commit you pin must be one the repository publishes**: a branch
or a tag names it, or it is among the last 1000 commits of the default
branch. A host hands out more commits by id than that — on GitHub every
commit of a repository's forks and every pull request's head can be fetched
through the repository's own address — and those are nobody's release, so
they are refused: `<source> doesn't publish commit 3f2a1c9: no branch or tag
names it, and it isn't in the last 1000 commits of main. Pin a tag or a
commit of main, or follow the branch it is on.` A pinned commit that is
later force-pushed away keeps running; a check then says the same sentence. **Without an `@` it follows the version tags when the repository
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

In the shell: right-click → **Create a new tile** → **Import from git**.
Paste the source; the dialog looks it up and shows what it found — the
tile's title, the repository and folder, what it will follow (the version
tags first when the repository has them, their prefix shown:
`version tags calendar-v… (newest calendar-v1.3.0)`), the version, whether
it has a backend and what it asks for — or why it can't be imported here.
Enter imports it; the tile appears on the screen with its window on the
Deploy panel, whose **Source** section says where its code comes from and
how it updates.

Each look-up makes xbind talk to the repository, and xbind counts them
([Which hosts](#which-hosts)), so the dialog asks sparingly: at once for a
paste or Enter, after a pause while you type (never per key), and never
more than half of what xbind would let you ask in a row — the rest stays
for what you ask yourself. When xbind says you asked too often, or that it
talks to as many repositories as it does at once, the dialog shows its
sentence and looks again by itself once the time it names has passed
("xbind looks again in 4 s"), unless you changed the field meanwhile.
**Follow a git repository…** asks the same way.

## What must be at the folder

- An `xbin.json`, or an `index.html`, at the folder you name (the
  repository's root when you name none). Nothing is required at the
  repository's root, so one repository can hold many tiles.
- The folder is one git itself could have written, and its `xbin.json`,
  `scope.json` and `native.js` are files, not symbolic links: the tile you
  are shown before importing must be the tile that runs. A folder that
  names something twice, lists its entries out of order, holds two names
  that differ only in case, or a name some file system reads as `.git`
  (`.GIT`, `git~1`, `.git.`), is refused, saying which.
- The repository is served by a git server (https, ssh or git). An address
  that only serves the repository's files (git's "dumb" HTTP — a plain web
  server, or another xbind's checkpoint address) is refused: nothing checks
  what such a host hands out.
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
- A fetch may bring 4 GiB at most (twice what a tile may hold: the folder,
  the commit's other directory listings, a short history where the host
  needs one). A repository that sends more is cut off there, with `What
  <address> sends for this version is larger than a tile may be (4 GiB):
  it can't be imported.` Nothing of a fetch that fails, times out or is
  refused stays on disk.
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
  commits are its ancestors: the history of what `main` ran.

Then the deployment is added as on any tile: it follows the work tree with
live reload, at `/c/<tile>+dev/`, with its own empty data. From here the
folder is yours: edit, commit, branch, run a coding agent, as on any tile.
`main` keeps running the repository's version whatever you do there.
A deployment added without live reload (`bx deployment add dev`, no
`--attach`) runs a checkpoint of the folder: `bx live-reload resume <tile>
--to dev` makes it follow your saves, and `bx deploy --to dev` ships them
once.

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
xbind does none of it — it is asked only what the tile follows, so that a
commit in the shared work tree can't send your work to a repository of its
own choosing: when the two differ, name the destination with `--to`. Nothing
reaches `main` until the change is in what the import follows and an update
installs it.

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
  stay, and `bx import upstream --to <address>` still sends your commits
  on top of the version they name (the tile follows no repository now, so
  the destination is yours to name).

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
     -d '{"tile":"apps/calendar","source":"github.com/acme/tiles/calendar","commit":"8c1d2aa…<all 40 digits>","seq":7}'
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
- `commit` (the dry run's `commit`, all 40 digits) and `seq` (its `seq`)
  make the act install exactly what you looked at, or nothing: when the
  repository names another version by then the answer is `409` `moved`,
  and you look again. On a protected primary they are required. (`expect`,
  the dry run's `checkpoint`, is still compared when you send it; it is a
  short id and doesn't bind the review by itself.) `bx import attach`
  sends all three.

In the tile window: **Deploy** → *tile-wide* → **Follow a git
repository…** (offered to tile managers, in their own session). Paste the
source; the dialog says what changes — identical, or how many files differ,
with the difference to look at — and **Follow** does the act above with
the dry run's `checkpoint` and `seq`.

Putting the tile's code into the repository in the first place is your own
git's work: copy the tile's files into a folder of the repository, commit,
and release it as that repository does. Then make the tile follow that
folder.

## Updates

xbind keeps an imported tile up to date with its repository. This section
is for the people who run the workspace and the tile; the routes are in
[protocol/imports.md](/docs/protocol/imports.md).

**Checking.** Once a day, xbind asks each imported tile's repository what
it publishes now — one short question, nothing is downloaded. Each tile is
asked at a time of day of its own, so a workspace's tiles, and the
workspaces that import from one repository, don't all ask at once. A
person with write access can ask at once: **Check for updates** in the
tile's Deploy panel, or `bx import check` (in their own session: from a
tile's own terminal, or by a coding agent there, a check only looks and
installs nothing). A pinned tile is never checked
by itself (it never updates); a person's check tells what newer version
tags exist. When the repository can't be reached, xbind tries again in an
hour, then in four, then at the usual time, and says why on the tile. The
same when a version can't be **fetched** (the host stops answering half
way, it sends more than a tile may be, the checkpoint store refuses what
came): xbind then fetches nothing for that tile by itself until that time,
whatever the repository publishes meanwhile; a manager's **Update now**
still tries at once. While that lasts the Source section has a
**Fetching** row: `xbind couldn't fetch this repository: <why>.` and when
it tries again; a version waiting says it installs no sooner. The row goes
with the first fetch that comes through.

**The wait, and its clock.** A newer version is installed once this
workspace has known of it for the tile's **wait** — **one day by
default**, or none, three days, a week. The wait counts from when xbind
first saw the version, never from the date written in the commit (whoever
made the commit wrote that date). With a daily check and a one-day wait, a
version is installed between one and two days after it was published: time
for someone to notice a bad release and take it back first. Restarting
xbind doesn't restart the wait. Only later versions wait: the version an
import brings in, a tile made to follow a repository, or a change of what
it follows installs at once, and so does whatever a person installs (Update
now, Roll back). A wait of none (`0s`) — a tile's own or the workspace's —
installs each version as soon as xbind sees it.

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
  them, each install its own version: one that changed none of the tile's
  files is a version it ran too, though the same files make one
  checkpoint). Updates are then **held** there until someone resumes them. A
  roll back can name only a version this tile ran from the repository it
  follows now: a commit the repository never published as a version, even
  one its host would hand out, is refused, and so is a version the tile
  ran while it followed another repository;
- **Hold** and **Resume** updates. When updates are resumed, xbin checks
  the repository right away instead of waiting for the tile's daily
  check;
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
To follow the repository again later, make the tile follow it (**Follow a
git repository…** in its Deploy panel, or `bx import attach <source>
<tile>`): it keeps its path, data and grants.

## Private repositories

A public repository needs nothing. For a private one, xbind signs in with
a **sign-in** the workspace keeps (D296) — or, as before, with what the
account xbind runs as has:

- **A token** — a user name and a token or password: a GitHub or GitLab
  personal access token, a GitLab deploy token, a Bitbucket app password, a
  Gitea or Forgejo token. git sends it as a password; an empty user name is
  sent as `git`. It goes **over https only**, to the host it was made for
  and nowhere else: never over `http://` or `git://` (anyone on the path
  could read it), never to another host, never after a redirect.
- **An ssh key xbind makes.** You add its public half at the host — as a
  read-only deploy key of the repository, or as a key of a user (a machine
  user) that can read it. xbind shows the host's own keys when it makes the
  sign-in, so you can compare them with the ones the host publishes, and
  trusts those from then on.

**Who can use one — three scopes.**

- **The workspace's** (an admin makes it) is for a host and, optionally, a
  path under it — `github.com`, `github.com/acme`, `github.com/acme/tiles` —
  matched by whole path parts, the longest one winning. Every import whose
  repository is under it uses it: **anyone who may import a tile can import
  from what it reaches**, so make it as narrow as the repositories people
  should import from.
- **A tile's** (whoever may change that tile's import settings makes it) is
  used for that tile's own look-ups, checks and installs alone — and the
  look-up of its Source section's Change… form — and only for its
  repository's host. It goes when the tile is deleted, stops following its
  repository, or a new tile is made at its path, and a newer one of the
  same kind takes its place.
- **A draft** is yours, made in the import dialog (or `bx`) before the tile
  exists: only you can name it, on the look-up and the import, in your own
  session (never from a tile's terminal, a coding agent or a tile's code),
  and the import makes it the tile's. Two imports can't share one: the
  second is refused while the first runs. One that no import took goes
  after an hour.

A workspace admin sees every sign-in of every scope (`GET
/api/xbin/imports/signins?all=1`) and removes any. Who may read an imported
tile and not change its import settings sees only that it has one, and of
which kind — never the user name, the key or the sign-in's id.

Which one a fetch uses is decided where git starts, from the address it
dials: the tile's (or the draft named) when it is for that host and that
kind of address, else the workspace's, else none — https anonymous, and
ssh with the `~/.ssh` of the account xbind runs as, as before D296 (an
admin's own provisioning: its key and `known_hosts`).

**Making one in the browser.** A look-up a host refused — a private
repository and a missing one look the same to git — opens the sign-in form
under xbind's sentence, in **Create a new tile → Import from git** and in
**Follow a git repository…**:

- **An https address** asks for a **User name** (any name works with a
  GitHub or GitLab token) and a **Token or password**. Enter in the token
  field (or **Sign in and look again**) makes the sign-in and looks the
  repository up again with it, by itself. The token field is a password
  field; it is emptied as the request leaves, whatever the answer, and the
  page keeps the token nowhere — not in its address, storage, or anything
  it shows. A token the host refuses: its sentence ("… refused the token
  sign-in of ana …"), the form still there, the token field empty and
  focused for the right one. Found: the card says **Sign-in  Token, as
  ana**, with **Remove** (the look-up runs again without it); the import
  makes it the tile's own.
- **An ssh address** has one button, **Make a key for this tile**: xbind
  asks the host which key types it takes and makes the key. The key box
  shows the public key with **Copy**, its **Key type** (`Post-quantum
  (ML-DSA-44 with Ed25519)`, or `RSA 4096` with why — "github.com does not
  accept post-quantum keys yet"), and the **Host key** fingerprints to
  compare with the ones the host publishes. Add the key where the
  repository's access is set (on GitHub: Settings, Deploy keys; on GitLab:
  Settings, Repository, Deploy keys; on Codeberg: Settings, Deploy keys; on
  Bitbucket: Repository settings, Access keys), then **Look again**. Before
  it is added the host's refusal is said and the box stays.
- **Use it for**: *this tile* (a draft of yours until the import, the
  tile's after). A workspace admin also gets *every import from
  github.com/acme* (the host and the repository's owner) and the line
  "Anyone who may import a tile here can then import from github.com/acme."
- The vault sealed (or not set up): the form's place says who unseals it,
  and there are no fields.

**The tile's Source section** (its window's Deploy panel) has a
**Sign-in** row while the tile's fetches use one or its last check needed
one:

| The row says | It means | What you can do (if you may change the tile's import settings) |
|---|---|---|
| `Token, as ana` | the tile's own token | **Replace…** (the form in place; a check follows), **Remove** |
| `SSH key, RSA 4096` / `SSH key, post-quantum` | the tile's own key | **Show key** (the key box), **Remove** |
| `The workspace's for github.com/acme` | a workspace sign-in reaches it | a workspace admin: **Manage** (the admin console, there) |
| xbind's sentence that it can't be read | a check needs a sign-in, and the tile has none | **Sign in…** (the form in place, then a check) |
| the host's refusal of the sign-in | the token was revoked or expired, or the key isn't added | the acts of its kind: **Replace…**, or **Show key** |
| `The vault is sealed: updates can't sign in until an admin unseals it.` | the vault holds the secret back | nothing: an admin unseals |
| xbind's sentence that the host key changed | the host presents a key the sign-in doesn't trust | **Look at the new key** (the keys trusted and the keys now), **Trust the new key** (then a check) |
| `<host> accepts post-quantum keys now.` under an RSA key | the host has begun to take them | **Make a new key** (said first: updates can't sign in until the new key is added) |
| `Its secret is gone: remove it and make it again.` | the vault was set up again since it was made | **Remove** |

Someone who may not change the tile's import settings reads the row's
words alone (`Token`, `SSH key`, `The workspace's sign-in`).

**The admin console** (workspace → settings → Imported tiles), under the
hosts imports may reach: **Sign-ins for private repositories** lists the
workspace's — where each serves, its kind, who made it and when — with
**Remove** (and **Show key** for a key). **Add a sign-in** asks **Where**
(`github.com`, `github.com/acme`, or `git.corp.example`) and the **Kind**
(Token, SSH key), then the form's fields; one act. Below, collapsed, the
**Tiles' own sign-ins**, so an admin sees and removes them. While the vault
is sealed the list stays and Add is off, its title saying why.

**Making one with `bx`:**

```sh
bx import signin apps/calendar --user ana            # the token: piped in, or typed at a prompt that doesn't show it
bx import signin --workspace github.com/acme         # an admin's: every import under github.com/acme
bx import key apps/calendar                          # an ssh key: prints the public half to add at the host
bx import signins [apps/calendar]                    # what there is
bx import signout sg_0123456789ab                    # remove one
```

`bx` never takes a token on its command line (`--token` is refused, with
why): a command line is seen by every process on the machine and kept in
shell history.

**Post-quantum ssh keys.** The NSA's 2026 advisory no longer approves
Ed25519 or elliptic curves other than P-384 and P-521; its target is ML-DSA.
OpenSSH 10.6 has a hybrid key type, `ssh-mldsa44-ed25519`. When xbind makes
a key it asks two things: does this server's ssh know that type (`ssh -Q
key`; under `--isolate`, the sandbox image's ssh), and does the host list
it among the key types it accepts (one ssh handshake that offers no key).
Both yes: the key is post-quantum. Otherwise it is **RSA 4096** — on the
NSA's interim list, accepted by every host, no elliptic curve — and the
sign-in says why (`github.com does not accept post-quantum keys yet`, or
`this server's ssh is older than 10.6`). A key of a type the host doesn't
list is never offered to it: some hosts stop answering instead of refusing.
When the host of an RSA key begins to accept the post-quantum type, the
list says it can be replaced by one (asked at most once a day, at the
tile's daily check). You can also ask for a type: `--type rsa4096` or
`--type mldsa44-ed25519` (refused for a host that doesn't take it).

**Host keys.** A sign-in trusts the host keys it saw when it was made. Of
those it asks for the post-quantum one first (where this server's ssh knows
the type), then for RSA of 2048 bits or more, and for the elliptic curves
last, where ssh itself asks for Ed25519. That is an order and refuses
nothing: a host that says it has its Ed25519 key alone is taken by that one,
if the sign-in knows it. A host that has changed one of its keys and kept
another goes on with the one it kept, and xbind's log names the sign-in. When
it has none of the keys known, its fetches stop with a sentence that says so
(refusal `host-key`): compare the keys it has now (`bx import hostkey <id>`)
with the ones the host publishes, then trust them (`bx import hostkey <id>
--trust`); that also takes in a type the host has got since. A fetch without
a sign-in, with the account's own `~/.ssh`, asks as that account's ssh
configuration says.

**The vault.** The token or private key is kept sealed in the workspace
vault (`data/imports/signin-secrets.json`, beside the metadata in
`data/imports/signins.json`); no answer, event, log line or error ever
carries it, and the audit log records every making, removal and use
without it. While the vault is sealed, lists work, making a sign-in is
refused, and a fetch that needs one fails saying an admin must unseal —
which for an imported tile is no failure of its repository: no alert, no
backing off, and xbind looks again within the hour. During one fetch an ssh
key is a file in a directory only xbind can read, in its runtime directory
(memory-backed), removed when the fetch ends; whatever a crash left there
is removed at the next start.

**Where a token is while git runs.** git gets it in two environment
variables of that one run, which its credential helper prints for the
host: never in an argument, never in a file of git's. Without `--isolate`
that is the environment of git's process, which the account xbind runs as
(and root) can read while it runs. With `--isolate`, xbind hands a
sandboxed run its environment through the run's launch file,
`<runtime directory>/xbin-<id>/sbx/bx-spec-*.json`: mode 0600 in a 0700
directory of the account xbind runs as, in its runtime directory (systemd's
`RuntimeDirectory`, else `XDG_RUNTIME_DIR` — memory-backed — else the
system's temporary directory), there from the run's start until it ends —
at most 25 seconds for a look-up, 5 minutes for a fetch — and removed then;
what a crash left there is removed at the next start. Should that directory
go missing while xbind runs, the file is made in the system's temporary
directory instead, with the same mode, and isn't swept there. Nothing but
xbind's account (and root) can read it.

**When the vault is set up again** (a new barrier: what it sealed before
can't be opened any more), every sign-in's secret is lost: lists still show
them, each marked `lost` with a sentence, a fetch that needs one says to
make it again, and making a new one replaces the file the old secrets were
in. A sign-in whose kept record isn't one xbind wrote — edited by hand, or
damaged — is listed as `broken` and never used: xbind checks everything it
reads back against the bounds it was made under.

An address with a password in it is still refused: a token goes in a
sign-in, never in the address.

## Which hosts

**Imported tiles are fetched from public hosts, over encrypted transports.**
xbind dials a source for whoever may own a tile, and again every day by
itself, from where the daemon runs. So, unless a workspace admin allows the
host:

- an `https://`, `http://` or `git://` source whose host is the server
  itself or inside its network — `localhost`, `10.…`, `172.16–31.…`,
  `192.168.…`, `169.254.…` (a cloud's metadata address), their IPv6 kin —
  is refused before anything is dialed: `gitlab.internal (10.1.2.3) is
  inside this server's own network. Imports are fetched from public hosts:
  a workspace admin can allow imports from gitlab.internal (the workspace
  setting imports.allowHosts).`
- an `http://` or `git://` source is refused on a public host too: nothing
  is encrypted on the way, so anyone on the path could swap the code xbind
  then runs. As Go does (the list below is what Go calls `GOINSECURE`):
  `http://git.example.com/acme/tiles isn't encrypted: anyone on the way to
  git.example.com could swap the code xbind then runs. Use
  https://git.example.com/acme/tiles, or a workspace admin can allow
  git.example.com as it is (the workspace setting imports.allowHosts).`
- an `ssh` source is fetched with the daemon's own key from the hosts that
  key was given to — an admin's provisioning — and is refused only when its
  host is the server itself: a loopback address (`127.…`, `::1`, and
  `localhost`) or an unspecified one (`0.0.0.0`, `::`, which Linux connects
  to the server itself).
- an address xbind can't read whole is refused with a sentence, never
  dialed: a `%` that isn't followed by two hexadecimal digits (write `%25`),
  more than one `@` before the host or an scp address's path (ssh takes the
  host after the last one), a host that ends in a number but isn't an IPv4
  address written in full — `127.1 is not a host name or an address: write
  the address in full (as 127.0.0.1), or the host's name.` (`127.1`,
  `2130706433`, `0x7f000001`, `0177.0.0.1` and `0` are what the system's
  resolver reads as this server; the URL standard says the same of them) —
  or a host with a `%` or a letter outside a–z (write a name's ASCII
  `xn--…` form). One reader decides this for every rule: the dialogs, `bx`,
  the daily checks and the Tile Manager's "from git" alike.
- a host xbind's resolver finds no address for is refused where its git
  would run on the server's own network — every ssh source, and https
  without `--isolate`: `xbind can't find printer.local: check the address.
  …`. A name only the server's own name service knows (an mDNS `.local`
  name, a container's) is fetched once an admin allows it **by name**.
- git follows no redirect. xbind follows a moved repository's itself, each
  hop under the same rule — a hop into this server's network is refused,
  saying the redirect named it (`<address> redirects to 10.0.0.5, which is
  inside this server's network: xbind doesn't go there. …`, marker
  `named-host`: no one-click allow) — and so does a `go-get` page's
  ([Importing one](#importing-one)). Both are xbind's own requests: every
  connection is judged before it is made and again at the address the
  socket connects to. "Public" is one test for xbind's own requests and
  every run's host, the strictest xbind has: besides loopback, private,
  link-local and carrier-grade NAT ranges, the forms that carry or route to
  an IPv4 address (NAT64, 6to4, Teredo, IPv4-compatible), the old
  site-local range, and the reserved, benchmarking and documentation ranges
  are not public.
- what the far end says is not shown: a server's own message (git prints
  it as `remote: …`) is left out of every sentence and every record. Over
  ssh nothing marks the far end's lines (a server's banner, what the
  command on the far end writes), so there a line is shown only when it is
  one git or the ssh client says itself — `Permission denied (publickey).`,
  `Host key verification failed.`, a connection refused or timed out, and
  the like — and ssh is told to print errors alone (no banner).

**To import from a host on your own network**, a workspace admin allows
that host:

- in the dialog that refused it: an admin sees one button, **Allow imports
  from &lt;host&gt;**, which puts the host on the list and looks again;
  anyone else reads the sentence, which says who can;
- in the admin console, under workspace → settings → **Imported tiles** →
  **Private hosts imports may reach**: the list, each host with Remove, and
  a field with Add;
- with `bx import hosts add <host>` (`bx import hosts` lists them, `bx
  import hosts remove <host>` takes one off);
- or with the workspace setting `imports.allowHosts`, which a write
  replaces whole (`[]` clears it) and `GET /api/xbin/workspace-settings`
  shows to admins while it has entries:

```sh
curl -s -H "Authorization: Bearer $XBIN_TOKEN" -X PUT "$XBIN_URL/api/xbin/workspace-settings" \
     -d '{"imports":{"allowHosts":["git.corp.example","*.lan.example","10.0.0.0/8"]}}'
```

An entry is one of, at most 64:

| Entry | Allows |
|---|---|
| `git.corp.example` | a source whose host is typed so (any case, any port) — not the names under it, and not another name that has the same address |
| `*.corp.example` | the names under `corp.example`, not `corp.example` itself |
| `10.0.0.5`, `fd00::5` | a source typed with that address — never a name that resolves to it |
| `10.0.0.0/8`, `fd00::/8` | a source typed with an address in the range — never a name that resolves into it |

A name is allowed by a name or `*.` entry alone: a name allowed because of
what it resolved to when xbind looked would be resolved again by git a
moment later, and could answer otherwise then. The one button of a refusal
adds the name.

An allowed host is fetched on the server's own network, whatever its
addresses, and over http and git:// too: listing it is the admin's word that
the host is theirs. Under the list, **Allow every private host** (the
setting `imports.privateHosts`) allows, at once, every host that has an
address inside the server's network, over http and git:// too — and
nothing else: a public host is still fetched over https or ssh only. Both
apply at once to every import of the workspace, and so does taking a host
off: the daily check of an import from it then fails with the sentence
above (the tile keeps running what it runs).

The list and the switch are changed by a workspace admin in their own
session — the admin console, `bx` or the API signed in as them — never
with a tile's credential (a terminal, a coding agent, a tile's frame or
backend, whatever grant the tile holds) and never by a workspace agent:
there the write answers `403` with a sentence that says so. Code that runs
in an admin's tile does not decide what every member's imports may reach.

**The Tile Manager's "from git"** (`GET /git/remote-info`, `POST
/git/import`) follows the same host rule since 2026-12-07: a repository on
the server's own network is refused there too, with the same sentence,
until an admin allows its host. It still takes `http://` and `git://`
addresses ([the migration note](/docs/changes/2026-12-07-git-private-hosts.md)).

How strong the default is depends on how xbind runs. With `--isolate`, the
git that talks to an https, http or git source of a host that isn't
allowed runs in a sandbox whose only way out is xbind's relay, which
connects to public addresses alone, whatever a name resolves to at that
moment. Without `--isolate` there is no sandbox: xbind resolves the host
first and refuses it when any of its addresses isn't public, and that is
all — a name that answers differently a moment later gets through. Run
xbind isolated where this matters. Either way, a run on the server's own
network for a host no admin named — every one without `--isolate`, an
allowed private host's under it — dials the addresses xbind checked, not
what the name resolves to a moment later: git's https and http are given
those addresses for the run, and an ssh run with a key xbind made connects
to the checked address (with the account's own `~/.ssh` its configuration
is left to name the host). git:// isn't pinned: it runs on the server's
network only for a host an admin allowed. An allowed name is trusted
whatever it resolves to.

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
- **A transfer** (`bx owner --transfer`) keeps the import, and so does
  deleting the account that owns the tile: it becomes the workspace's and
  keeps following its repository.
- **A record that names another owner than the tile has** — the owner
  store changed while xbind wasn't the one changing it (an older xbind
  deleted the account, a `users.json` put back from a copy) — **holds the
  tile**: it serves nothing and takes no change, and its pages answer `503`
  with `<tile>'s deployment record can't be used: it was made for owner
  "user:ana", and the tile's owner is the workspace. <tile> follows
  <source>, so it is held rather than run from the files in its folder: …`.
  It is never run from its folder instead: the record is what keeps other
  code off `main`. A workspace admin ends the hold by setting the tile's
  owner again — `bx owner <tile> --transfer workspace` (or any owner; the
  one it has now will do), in their own session or the admin tile — and
  the tile runs what it followed, as before. A transfer by anyone else
  leaves it held.
- **An xbind that predates imported tiles** (it has tile deployments, and
  doesn't know `import`) keeps the record as it is and treats the tile as
  any tile whose `main` is pinned: it keeps serving the version it ran. It
  doesn't lock it, shows `the work tree has no valid xbin.json; serving the
  pinned primary` for the empty directory, makes that directory a git
  repository of its own, and leaves the import's entries out of the deploy
  log it reads. Upgrading again brings the import back whole.
- **While tile deployments are switched off** (`--tile-deployments=off`)
  nothing is imported; an imported tile that exists keeps running.
