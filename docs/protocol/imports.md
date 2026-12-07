# Protocol: imported tiles

Part of the [protocol reference](/docs/protocol.md), which holds the
conventions every route shares (authentication, tokens, headers) and the
index of these topic pages. This page: importing a git repository, or a
folder of one, as a tile whose code stays the repository's (D288), and what
the rest of the API answers about such a tile. What an imported tile is, for
people: [imported-tiles.md](/docs/imported-tiles.md).

Rows are paths below `/api/xbin/`; the words before the first full stop
of a row say who may call it.

## Imported tiles

```
GET    /imports/resolve            whoever may create a tile. ?source=<text>[&ref=<branch|tag|commit|latest>]
                                   → {source: {spec, url, folder, follow: {kind, name?}},
                                   defaultBranch, tags: [version tags, newest
                                   first, at most 50], version: {commit, tag?,
                                   subject, committed}, tile: {title?, runtime,
                                   hasIndex, uses: [{target, role}], partition?,
                                   native?} | null, notATile?: "<sentence>",
                                   refused?: {refusal, error}, suggestedPath,
                                   notes: ["<sentence>"]} — what a source is,
                                   before anything is made. source is what a
                                   person types: github.com/owner/repo[/folder][@ref],
                                   a git address (https://…, ssh://…, git@host:…;
                                   the folder after .git/ or //), or a browser
                                   address of a known host (…/tree/<ref>/<folder>).
                                   follow.kind is branch (name: the branch),
                                   tags (the highest version tag) or pin (name:
                                   one tag or commit). version is the commit
                                   that names now. tile is what the folder
                                   declares (its xbin.json, and whether an
                                   index.html is there); null with notATile when
                                   it has neither, or its xbin.json doesn't
                                   parse. refused says what POST /imports would
                                   refuse it for on this host (not-a-tile,
                                   isolation, uses), with the sentence.
                                   suggestedPath is a free path for it. It
                                   dials out (git ls-remote of the source, then
                                   a fetch of that one commit into a directory
                                   of xbind's own, removed again): 403 for a
                                   view-as session or a preview. Refusals
                                   {error, refusal}: 400 address (not a
                                   repository address), 404 ref (no such branch,
                                   tag or commit), 404 folder (no such folder at
                                   that commit), 502 unreachable, 504
                                   unreachable (no answer in time). 501 on an
                                   xbind without a git source.
POST   /imports                    same authority as /create on the resolved path. body {source, path?,
                                   owner?, follow?: {kind, name?}, policy?:
                                   {mode?, wait?}, dryRun?} → {path, import,
                                   pendingGrants: [{from, target, role}], notes,
                                   checkpoint, deploy, owner?} — import the
                                   source as a tile at path (default: resolve's
                                   suggestedPath). The tile's directory is made
                                   and stays empty; its main deployment, the
                                   primary, is pinned to a checkpoint of the
                                   source's commit (checkpoint: its id; deploy:
                                   the id of its first deploy, followed with GET
                                   /deployments/log?tile=&id=). import is the
                                   object below. follow chooses what it follows when
                                   the source's text doesn't (400 ref when the
                                   repository has no such branch or tag);
                                   policy is the tile's own update policy: mode
                                   "auto" | "notify" | "" and wait, a duration
                                   ("0s", "24h") or "" — empty takes the
                                   workspace's. dryRun: true answers {dryRun,
                                   path, import, pendingGrants, notes} — what
                                   it would create, every refusal that can be
                                   known without making the tile judged — and
                                   makes nothing. Refusals, each leaving the
                                   workspace as it was: resolve's own; 400
                                   not-a-tile; 409 isolation (the tile has a
                                   backend and this host runs nothing
                                   isolated); 400 uses with missing: [targets]
                                   (it uses a resource or a tile that doesn't
                                   exist here); 409 "<path> already exists"; 409
                                   while tile deployments are switched off; the
                                   checkpoint caps' 409; /create's 403s. 403 for
                                   a read-only session. 501 on an xbind without
                                   a git source.
GET    /imports                    read on the tile. [?tile=<path>] → {defaults: {mode, wait, every},
                                   items: [{tile, import, state, effective:
                                   {mode, wait, every}, can: {check, update,
                                   settings}}]} — the imported tiles the caller
                                   may read, or one (404 when it isn't
                                   imported). defaults is the workspace's
                                   update policy; effective the one in force
                                   for the tile (its own, where set). state is
                                   what xbind last saw of the source: an empty
                                   object until it has looked. can says what
                                   the caller could do: check (ask the source
                                   what it publishes: write on the tile),
                                   update and settings (a tile manager, in
                                   their own session). Someone who may read the
                                   tile and not write it gets import as {spec,
                                   url, folder, follow, current: {commit, tag?,
                                   subject, committed}} and every can false:
                                   the source and what runs, nothing of how
                                   its updates stand.
POST   /imports/attach             a tile manager, in their own session. body {tile, source, follow?:
                                   {kind, name?}, policy?: {mode?, wait?},
                                   dryRun?, expect?, seq?} — make an existing
                                   tile follow a repository, in place: its main
                                   runs the source's version from then on and
                                   updates with it; its path, data, secrets,
                                   grants, deployments and files stay (D292).
                                   source, follow and policy are POST
                                   /imports'. dryRun: true answers {dryRun,
                                   source, version, checkpoint, same, changed?,
                                   impact, seq, note?, notes}: checkpoint is
                                   the version's (recorded, so GET
                                   /deployments/diff shows what differs — only
                                   named for a tile without deployments); same
                                   is true when its files are exactly what
                                   main runs now, false when they differ
                                   (changed: how many files), and null with a
                                   note for a tile without deployments, which
                                   has no checkpoint to compare and gets none
                                   from a dry run; impact is a deploy's
                                   (code, pausesLiveReload, reloads,
                                   partition); seq is the record's. The act
                                   answers {deploy, item, notes}: deploy is the
                                   id of the deploy that puts the version on
                                   main (how import; 0 when main already ran
                                   that very checkpoint, pinned), item the
                                   tile's GET /imports item once it follows —
                                   at once for a tile without a backend, null
                                   while a backend's deploy runs: follow it
                                   with GET /deployments/log?tile=&id=&wait=.
                                   The record changes once, where the deploy's
                                   swap commits: main pinned, live reload off
                                   main when it followed it (it stays on
                                   another deployment), and import with
                                   seeded: {commit: "", at, by} — the tile's
                                   own files, adopted. A deploy that doesn't go
                                   through leaves the tile as it was, a tile
                                   without deployments included. expect (the
                                   dry run's checkpoint) and seq refuse an act
                                   on anything else (409); on a protected
                                   primary both are required (400). Refusals
                                   {error, refusal?}: resolve's own; 403 for
                                   anyone but a tile manager in their own
                                   session, judged before anything dials out;
                                   409 imported (it follows a repository
                                   already); 409 for a tile whose primary isn't
                                   main, workspace chrome, a holder of an xbin
                                   grant and a name with '+' (none could have
                                   an editable deployment); 400 not-a-tile; 409
                                   isolation; 400 uses with missing; 409 while
                                   tile deployments are switched off. 403 for a
                                   read-only session. 501 on an xbind without a
                                   git source. Never a workspace agent's call.
```

## The import object

A tile is imported while its deployment record has `import`
([tile-deployments.md](/docs/tile-deployments.md) describes the record's
other fields):

```jsonc
"import": {
  "spec": "github.com/acme/tiles/calendar",          // the source as people read and type it
  "url": "https://github.com/acme/tiles",            // the address git is given
  "folder": "calendar",                              // the tile's folder in the repository; "" is its root
  "follow": {"kind": "branch", "name": "main"},      // | {"kind": "tags"} | {"kind": "pin", "name": "v1.2.0"}
  "policy": {"mode": "", "wait": ""},                // the tile's own; "" takes the workspace's
  "current": {"commit": "<40 hex>", "tag": "v1.2.0", "subject": "Fix the week view",
              "committed": "2026-12-05T10:00:00Z",   // the commit's own date: its author's word
              "at": "2026-12-07T09:30:00Z", "by": "user:ana"},   // installed here, by whom ("xbind": by itself)
  "hold": {"commit": "<40 hex>", "by": "user:ana", "at": "…", "why": "rolled back"},   // absent: not held
  "seeded": {"commit": "<40 hex>", "at": "…", "by": "user:ana"}                         // absent: the directory was never filled
}
```

Times are RFC 3339. `current` is the commit main runs; it moves only when a
deploy of another commit of the source has swapped in. Fields a later xbind
adds are kept by this one through every rewrite.

## What the rest of the API answers for an imported tile

- **The lock.** No request puts other code on its main or moves its
  primary, whoever asks — tile managers and workspace admins included:
  `POST /deployments/deploy`, `/promote`, `/rollback`, `/live-reload/now`,
  `/live-reload/resume`, `/live-reload/attach` and `/live-reload/pause`
  onto main, and `/primary` and `/protect` (on or off) for the tile,
  answer **409** `{error, refusal: "imported", docs}`: `apps/calendar runs
  github.com/acme/tiles/calendar: its code changes by updating the import.
  To change it, get your change into the repository, or stop following it.`
  A dry run is refused the same way, and `can` in `GET /deployments` carries
  `{ok: false, why, kind: "policy", refusal: "imported"}` for those acts. A
  restart (`deploy` with `restart: true`) is allowed; so are adding,
  removing and operating the tile's other deployments, its data and
  settings, and a partition mode's switch.
- **Nothing is deployed from its directory while that was never filled.**
  `POST /deployments/add` with no `from` (or `from: "work-tree"`, or
  `attach: true`), a deploy, a reload now, a resume or an attach that
  would run or capture the directory answer **409** `{error, refusal:
  "imported"}`; `add` with `from: "primary"` gives the tile a second
  deployment of the commit main runs.
- **`GET /deployments?tile=`** carries the record's `import` for the write
  audience; a reader gets `{spec, url, folder, follow, current: {commit,
  tag?, subject, committed}}`. A deploy of a commit of the source is in the
  deploy log with `how: "import"` and `feed: "import"`, `by` the person who
  asked or `xbind`. `workTree` reports no `changed` while the directory was
  never filled.
- **`GET /components`** entries gain `import: {spec, version, update?,
  held?}`: `version` is the tag main runs, or the commit's first seven
  digits; `update` is true when a newer one is known; `held` when updates
  are held. Its `uses`, `deps` and `roles` are the import's — what the
  code main runs declares — and it reports no `manifestError` for its empty
  directory.
- **`GET /code/tree` and `/code/file`** on a tile whose directory was never
  filled read the commit main runs, with `writable: false` and `readonly:
  "imported"`. **`PUT /code/file`** there answers **409** `{error, refusal:
  "imported"}`. `/git/log`, `/git/diff` and `/git/activity` answer `repo:
  false`: the directory is no repository.
- **The `imports` event** (`/ws/events`): `{type: "imports", component:
  "<tile>", data: {op: "imported", by, deploy, version: {commit, tag?,
  subject, committed}}}` to the tile's write audience when a tile is
  imported; the rest of its readers get `data: {op: "imported", source:
  {spec, url, folder, follow}, version}`.
- **A system (sealed) component** is never imported: `POST /imports` with a
  `path` under `xbin/`, and `GET /imports?tile=xbin/…`, answer 400.
