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
                                   its updates stand. For the write audience
                                   an item also carries next: {commit, tag?,
                                   subject?, seen, installsAt?} — the newest
                                   version seen, and when it installs by
                                   itself (mode auto, not held, not failed or
                                   waiting for a review; in the past: as soon
                                   as it can) — and installing: {commit, tag?,
                                   by, deploy?} while an install runs, and
                                   a pinned import newerTags: [the version
                                   tags above it a person's check saw].
                                   effective.error says why the policy reads
                                   notify when a setting can't be read. A
                                   person's workspace agent reads the person's
                                   rows less the tiles their orgs keep it out
                                   of.
POST   /imports/check              write on the tile. body {tile, install?} → the item (as GET /imports
                                   answers it), and deploy when an update
                                   started — ask the repository what it
                                   publishes now (one git ls-remote) and,
                                   unless install is false, apply the tile's
                                   policy: a version whose wait is over
                                   installs (mode auto), its managers are told
                                   (notify). install false only looks: nothing
                                   is recorded, nothing installs. A person's
                                   workspace agent only looks, whatever it
                                   sends. A check that can't reach the
                                   repository is no error: state.check.error
                                   says why. One check per tile at a time; a
                                   second within 30 s gets the first one's
                                   answer.
POST   /imports/update             a tile manager, in their own session. body {tile, to?, expect?} →
                                   {deploy, item} — install a version now,
                                   whatever the wait, the mode, a failure or a
                                   review: the newest version seen, or to — a
                                   version seen (its tag, its commit or 7+ of
                                   its hex digits), or one the tile ran before
                                   (a roll back: updates are then held at it;
                                   the deploy log's import field names them).
                                   Any other commit is refused: 400
                                   unknown-version. expect is the commit main
                                   runs as the caller saw it: 409 moved when it
                                   runs another now. deploy is the deploy's id
                                   (0: the version's files are the ones main
                                   runs, and current moved at once); the build
                                   goes on after the answer, and the item and
                                   the imports event say how it ended. 409
                                   up-to-date, pinned, busy (another version
                                   is being installed); 502 unreachable.
POST   /imports/fetch              a tile manager, in their own session. body {tile, commit} → {checkpoint}
                                   — bring a version seen into the tile's stage
                                   and record its checkpoint, deploying
                                   nothing: what GET /deployments/diff?to=
                                   compares main with. 400 unknown-version for
                                   a version not seen.
POST   /imports/settings           a tile manager, in their own session. body {tile, policy?: {mode, wait},
                                   follow?: {kind, name?}, hold?} → the item,
                                   and deploy when a changed follow started an
                                   install — at least one of them. policy is
                                   the tile's own (an empty field takes the
                                   workspace's); a changed follow is checked
                                   first (400 unknown-version when the
                                   repository publishes no such branch or
                                   tag; nothing changes), then what was seen of
                                   the old one is forgotten and the new head
                                   installs unless updates are held. hold true
                                   holds updates at the version main runs,
                                   false resumes them (what waited may install
                                   at once). 400 invalid for a mode or wait
                                   that is no setting.
POST   /imports/detach             a tile manager, in their own session. body {tile} → {tile} — stop
                                   following the repository: the tile keeps
                                   running the version it runs, as an ordinary
                                   tile whose main is pinned, and the usual
                                   rules apply from then. 409 busy while an
                                   update is being installed.
```

Every act answers 404 `not-imported` for a tile that isn't imported — to
someone who could have done the act; 403 for anyone else — and 501 on an
xbind without imported tiles. Errors are `{error, refusal?, docs}`: `error`
is a sentence for people, `refusal` a word for clients.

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
  held?}` for whoever may read the tile (`GET /components/<path>` too):
  `version` is the tag main runs, or the commit's first seven digits;
  `update` is true when a newer one is known and `held` when updates are
  held — both for the tile's write audience only. Its `uses`, `deps` and
  `roles` are the import's — what the code main runs declares — and it
  reports no `manifestError` for its empty directory. **`GET
  /tile-status`** carries the same `import: {spec, version, held?}`.
- **The deploy log** (`GET /deployments/log`): an entry of `how: "import"`
  carries `import: {commit, tag?, subject?}`, the version it installed
  (while its checkpoint is kept) — what `POST /imports/update {to}` accepts
  as a roll back.
- **`GET /alerts`** carries, for the tile's managers in their own session
  and nobody else, `{level: "warn", kind, tile, message}` while an update
  waits for them: `import-update` (mode notify), `import-review` (a
  version only a person may install), `import-failed`, `import-unreachable`
  (the last three checks failed). The same goes to their devices once per
  state and version (push kinds `tile.import-update`, …), at most once per
  tile every 15 minutes.
- **`GET /code/tree` and `/code/file`** on a tile whose directory was never
  filled read the commit main runs, with `writable: false` and `readonly:
  "imported"`. **`PUT /code/file`** there answers **409** `{error, refusal:
  "imported"}`. `/git/log`, `/git/diff` and `/git/activity` answer `repo:
  false`: the directory is no repository.
- **The `imports` event** (`/ws/events`): `{type: "imports", component:
  "<tile>", data: {op, …}}` to the tile's write audience. The ops:
  `imported {by, deploy, version}`; `checked {next, error?}` (a check
  ended; next is when the next one is due); `available {commit, tag?}` (a
  newer version was seen); `installing {commit, tag?, by}`; `updated
  {commit, tag?, by, deploy}`; `failed {commit, tag?, error, deploy?}`;
  `review {commit, tag?, why}`; `held {commit, by, why}`; `resumed {by}`;
  `settings {policy, follow, by}`; `detached {by}`. For `imported`,
  `updated`, `settings` and `detached` the rest of its readers get `data:
  {op, source: {spec, url, folder, follow}, version}` — the source and the
  version main runs, nothing of how its updates stand; for the others,
  nothing.
- **A system (sealed) component** is never imported: `POST /imports` with a
  `path` under `xbin/`, and `GET /imports?tile=xbin/…`, answer 400.
