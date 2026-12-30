# XBin — Decision Log

> Status: **live** — the decision log; every non-obvious choice gets an entry here.

Status meanings:
- **NEEDS CALL** — blocks or shapes early work; want an explicit decision.
- **DEFAULT SET** — a default is picked and the plans assume it; veto if wrong.
- **ACCEPTED TRADE-OFF** — known wart, recorded so it's deliberate.
- **RESOLVED** — decided (date, decider).

## Where the entries are

The log is split to stay under the 1 MiB guard on committed files
(`make large-files`). This file is the entry: the status meanings above, this
index and the recent entries below. Older entries were moved, byte for byte,
into archives:

| File | Holds |
|---|---|
| [decisions/D001-D099.md](decisions/D001-D099.md) | the opening sections (resolved calls, needs-a-call, the RT, ISO, CM, BU, ND, ING series, accepted trade-offs, review findings, implementation notes, residual risks, LC series) and D1–D99 |
| [decisions/D100-D149.md](decisions/D100-D149.md) | D100–D149 |
| [decisions/D150-D179.md](decisions/D150-D179.md) | D150–D179 |
| [decisions/D180-D229.md](decisions/D180-D229.md) | D180–D229 |
| [decisions/D230-D258.md](decisions/D230-D258.md) | D230–D258 |
| [decisions/D260-D287.md](decisions/D260-D287.md) | D260–D287 |

An archived entry stands until a later entry supersedes it; nothing is added
to an archive. A new entry goes at the end of this file, in number order.
When this file passes about 450 KB, move its oldest whole entries into a new
archive `decisions/D<first>-D<last>.md` (three-digit numbers) and add its row
here: cut from the old end, never reword.

---

## Recent decisions (from D288)

- **D288 — Imported tiles: a tile whose code is a git repository's, pinned
  by a record's `import` and locked by it** (2026-12-07; the owner's
  request: "tiles that have their source of truth in a git repo, not in a
  tile code folder"; builder page `docs/imported-tiles.md`, wire
  `docs/protocol/imports.md`). The existing one-time clone (`POST
  /git/import`) is unchanged: it makes a local, editable tile.
  - **The model reuses tile deployments whole (D119, D127).** An imported
    tile's `main`, the primary, is pinned to a checkpoint xbind made from
    the repository's tree at one commit; its directory starts empty.
    Chosen over keeping a clone in the tile's directory and pulling into
    it: a pinned checkpoint already gives what an import needs — restarts
    never compile, a failed deploy changes nothing anyone uses, roll back
    is a deploy of an earlier checkpoint — and an empty directory is the
    plain statement that nothing here is edited. A folder of a repository
    is a tile (the Go-module convention: no manifest at the repository's
    root); the folder's tree is the checkpoint, so its id is the tree id
    git already gave it.
  - **Recorded in the deployment record, as a field, with no schema
    bump.** `import` holds the source (spec, address, folder, what it
    follows), the tile's update policy, the version main runs (`current`),
    a hold, and whether the directory was ever filled. A new file beside
    the record was rejected: the lock must be read where authority is
    judged and written under the same compare-and-set as the pointer it
    guards. A schema bump was rejected: an xbind that predates the field
    would hold the tile (fail closed) though it can serve it exactly as it
    ran — it keeps the field verbatim (the record's codec already keeps
    what it doesn't know; `import`'s own does too) and treats the tile as
    one with a pinned `main`. What it loses is the lock, which is the
    owner's to weigh on a downgrade. A load checks only what the lock
    rests on (main is the primary, pinned; a source; a commit), so a
    follow kind or a mode a later xbind writes doesn't hold the tile;
    what this xbind writes it must understand in full.
  - **The lock is a rule of the one authorize function, not of each
    operation.** Every act of the authority table says what it is to an
    imported tile — free, refused when it names the primary (deploy,
    promote, roll back, reload now, resume, attach, pause), or refused on
    the tile (reassigning, protecting, unprotecting the primary) — and
    `judge` refuses after authority, for anyone, tile managers and
    workspace admins included: 409, kind policy, refusal `imported`, one
    sentence that says what to do. `protected` (D127m) was not reused: its
    managers still deploy. An act nobody classified is refused on an
    imported tile, and a test that walks the table fails until it is: a
    future operation can't forget the lock. Main's code moves only through
    `InstallImport`: xbind's own act (the `system` grant of D131's branch
    pause), or a manager's, judged at the request and again at the swap.
    `current` and a hold are written in the swap's commit, so a failed
    deploy leaves the import where it was, with main.
  - **An empty directory feeds nothing.** Until an editable deployment
    fills it (a later decision), no deployment follows the work tree and
    nothing is captured from it: one refusal where every operation
    captures. The registry reads such a directory as nothing — no
    manifest, no error (an empty directory is how the tile stands), no
    repository made in it, no `deps/` links — whatever lies in it
    meanwhile; the drift count isn't taken against it; the code API reads
    the version main runs, read-only.
  - **Tile-level manifest fields are the import's.** Uses, interfaces,
    deps and limits come from the checkpoint main runs (every other tile's
    come from its work tree); a filled work tree's own asks are added and
    never replace one — its extra uses are filed as pending grants like
    any tile's. Roles offered by the grants UI are the import's.
  - **The checkpoint is recorded from a stage, not from files.** The
    source's fetch leaves the tile's folder as a parentless commit in a
    bare repository xbind owns (`.xbin/imports/<TileKey>.git`); the store
    lists that tree through the stage's objects as an alternate, admits
    it with the capture's own admission (same caps; a submodule is
    refused, naming it), and only then packs the objects it lacks into
    its quarantine. Chosen over checking the commit out and capturing the
    directory: that would thrash the store's persistent work-tree index,
    spend the tile's capture rate and record the wrong feed. The git view
    is the tree itself. The stage's commit is kept per version
    (`refs/xbin/import/versions/<commit>`), so two versions with one tree
    are both known and the chain of import commits can be built from
    them; GC drops it with its checkpoint, and a version recorded for a
    diff and never deployed has no rule of its own (24 hours).
  - **Creating one is a creation like the others.** `POST /imports`
    shares `/git/import`'s front (owner, the create authority at the
    path, one creation at a time, the directory made, the names claimed,
    a removed tile's deployment state set aside) and keeps its rule: after
    any refusal the workspace is as it was. The order is boot's — store
    and checkpoint, code read (a backend on a host without isolation is
    refused from the checkpoint's own manifest: no registry component
    exists yet), record over the zero state, rescan — with the owner entry
    written before the record, since a record names its tile's owner.
    Uses that name nothing in the workspace are refused once the tile is
    registered (its own scope's resources resolve then), before anything
    is provisioned or started.
  - **What a version must not do by itself.** Installing is refused for a
    person's decision (`ImportReview`) when the version would switch the
    tile's partition mode, isn't a tile any more, has a manifest that
    doesn't parse, or uses something that exists nowhere; a use that is
    merely not granted yet stops nothing.
  - **The source** is what a person types — a Go-style path
    (`host/owner/repo[/folder][@ref]`), a git address, or a browser
    address of a known host — resolved to an address, a folder and what
    it follows (a branch, version tags, or a pin), fetched confined on
    the host's network with the daemon's own `~/.ssh`, one commit, never
    submodules or hooks (`internal/gitsrc`). Nothing new is stored as a
    credential.
  - **Left to later decisions:** keeping imports up to date (the check,
    the wait, notify-only), the UI, the workspace agent's tools, the
    editable deployment and upstreaming. A restore still can't
    rebuild a checkpoint store (as for every tile), so an imported tile
    restored where none stood must be imported again; xbind logs its
    source and commit.
- **D289 — An imported tile is kept up to date by xbind: checked once a
  day at a time that is its own, a version installed once this workspace
  has seen it for the wait and only while the repository still publishes
  it, or the tile's managers told (2026-12-07; the owner: "poll updates
  every day, with shuffled time for each imported tile … only auto-update
  to versions published more than X time ago (eg 1 day ago, to have time
  to react to malicious published releases) + have a 'notify on update
  only' where update is a manual click").** internal/imports (imports.go
  the interfaces; state.go data/imports/<TileKey>.json; policy.go;
  schedule.go; decide.go, tell.go the decisions, pure; service.go the
  loop; check.go a check and an install; acts.go people's acts and the
  items of GET /imports; importstest the fakes); internal/wssettings
  imports.go (the key `imports`) and its PUT/GET in
  internal/server/wssettings.go. The routes, and the plane and remote
  behind the interfaces, are D288's and the integration step's.
  - **Policy.** Mode `auto` (installs by itself once its wait is over) or
    `notify` (the managers are told; a person installs it), wait 0 to
    30 days, both per tile over the workspace's defaults
    (`workspace-settings` key `imports`, `{auto, 24h, 24h}` when absent —
    `{auto, 0s, 24h}` until D294);
    the period of checks (`every`, 1 h to 30 days) is the workspace's
    alone. Notify ignores the wait: a person decides when, and the
    console's form offers a wait only with auto. A value out of bounds —
    the tile's or the workspace's, hand-edited or a newer xbind's — reads
    as notify with the reason shown: nothing is installed on a guess.
  - **When: once per period at the import's own instant.** `next` = the
    first instant after now with `(instant − offset) mod every = 0`,
    `offset = sha256(workspace id, tile) mod every`: a workspace's imports
    spread over the day, and the many workspaces that import one popular
    repository don't ask it at the same second. Strictly after now (the
    spec's "≥ now" would check again at the instant it just checked). The
    workspace id is the caller's, else a random seed kept in
    data/imports/.workspace-seed. After a failed check: 1 h, then 4 h,
    then the period, never later than the next regular instant; the third
    failure in a row is told. A next check further away than a period (a
    clock that went back, a shorter period) is replaced. A pin is never
    checked by the timer; a person's check of one keeps the version tags
    above it, for reading.
  - **Why first-seen, not the commit's date.** A version's age counts
    from when this workspace first saw it (the check's own clock), never
    from the commit's committer date. That date is written by whoever
    made the commit: a malicious release can carry any date it likes,
    "published a week ago" included, and the wait exists to give people
    time to notice a bad release, which they can do only from when it
    could first be seen. First-seen times never move once written — not
    forward when the same commit is seen again, not back when the clock
    is. With a daily check and a one-day wait, a version installs between
    one and two days after it was published.
  - **Which version: the newest whose wait is over, if still published;
    a retracted one never.** `seen` holds what is newer than the version
    the tile runs (oldest first: by first sight for a branch, by version
    for version tags; at most 32). The candidate is the newest entry
    whose wait is over; it must still be published — still the branch's
    head or an ancestor of it, still what a version tag names. A check's
    own answer settles that where it can (a branch's head; every version
    tag, so a tag deleted or moved drops its old commit at the check that
    sees it, and a moved tag's new commit waits from then); otherwise the
    remote is asked, and only of the entry about to be chosen, never of
    every entry at every check. An entry that isn't published leaves
    `seen` and the next newest is tried: a retracted version is never
    installed, and an older one that is still published goes in its
    place. Seen again later (a tag put back), it is a new sighting and
    waits again. The newest is not skipped for an older one when it
    failed or waits for a review: neither installs until a newer version
    or a person comes.
  - **Who is told, and how often.** An alert for the tile's managers
    while an update waits for them (notify), needs a review, failed, or
    the last three checks failed — in that order, a newer version waiting
    in notify told instead of an older failure; a push once per such
    state and version (`told` in the state file, so a restart doesn't
    repeat it; the adapter rate-limits as the partition-switch notices
    are). Nothing for an automatic update: the deploy log has it. Alerts
    are a function of the state file, set again at every start.
  - **Installing.** Fetch the one commit into the tile's stage, the plane
    records and judges it and queues the deploy to main. A deploy's build
    is awaited by a goroutine of its own and never under a lock; the loop
    serves the other tiles meanwhile. The plane's `*ImportReview` makes
    the state `review` (a person installs it, `Reviewed`); a failed deploy
    sets `failed` and isn't retried for the same commit but by a person; a
    fetch that can't reach the host is tried again in an hour, a version
    whose folder is gone fails. After an ok install the record's
    `current` moved, and `seen` loses that version and every older one.
  - **The loop.** One goroutine, one one-shot timer to the earliest
    deadline (a check, the end of a wait that would install), a kick, and
    at least an hour's look at the records; the first pass runs what fell
    due while xbind was down. It iterates the plane's import records and
    their state files, never the workspace. Remote calls at most four at
    once; one check per tile, a request within 30 s of one getting its
    answer — until an act changes the import (an update or a roll back, a
    hold, a resume, its settings): a request after that is a check of its
    own, however soon. Every reading of the time goes through a Clock (a test forbids
    tickers and the host's clock in the package), and the tests drive a
    week of it.
  - **People's acts.** Update now (the newest seen, or one named; clears
    `failed` and a hold), roll back (a version the tile ran before —
    see *Integration* — installed and held there), hold and resume,
    settings (a changed follow is checked first, a name the source
    doesn't publish changes nothing; then `seen` is forgotten and the new
    head installs at once unless held), fetch a version for the diff,
    detach. Authorisation is the routes'.
  - **Integration (the routes and the wiring, 2026-12-07).**
    - *Who.* `POST /imports/check` is write access on the tile (the
      plane's `MayCheckImport`); `update`, `fetch`, `settings`, `detach`
      are a tile manager's in their own session (`MayManageImport`, and a
      person's install is judged again where its swap commits:
      `ImportInstall.Principal`). A person's workspace agent reaches only
      `check` (an act, judged by a dry run), and xbind makes its `install`
      false: an agent's question never installs and, a look recording
      nothing, never brings an install sooner. Every other import route
      that creates or changes one is on its never-list; `GET /imports` is
      a read at the person's level less the tiles the orgs keep it out
      of; `GET /imports/resolve` is refused to it — it dials out from
      xbind's network with xbind's key. A table test calls every route as
      ten kinds of caller and asserts a refusal changes nothing.
    - *A roll back names only a version the tile ran.* `to` is the
      version main runs, an entry of `seen`, or a version the deploy log
      says an import installed (its entries of how `import` name the
      version each installed — below; `Plane.ImportRan`). Any other
      commit is refused (`unknown-version`), even one the host hands out:
      on some hosts a fork's commit is fetchable by its id through the
      parent repository, so "a commit the repository will give us" is no
      version it published. A version tag the tile never ran is installed
      by pinning the tile to it (a settings change, which asks the
      repository first).
    - *Each install names its own version (fixed 2026-12-07, found by a
      run against a real repository).* Which version an entry installed
      was read from the checkpoint it deployed, and checkpoints are
      addressed by tree: two versions whose folder holds the same files —
      the usual case in a repository of several tiles, where most commits
      and release tags don't touch a given folder — are one checkpoint,
      which keeps the first one's facts. A tile that followed `master`
      (04213d0), then the version tags (v0.3.90, the same files), then
      `master` again had every entry say 04213d0, and a roll back to
      v0.3.90 was refused; and an install whose files main already ran
      moved `current` with no entry at all. Now the attempt carries the
      version xbind fetched and admitted, as it carries its capture's
      branch (D131): set by the three makers of an import attempt
      (create, install, attach), journaled (an install xbind restarted
      under still names it), and written as `Xbin-Ran-*` trailers of the
      entry (not `Xbin-Import-*`, which mark import commits for `bx import
      upstream`; an older reader skips keys it doesn't know). Only an
      entry of how `import` carries one: the log refuses it on another
      and drops one read there. The entry's `import` and `ImportRan` read
      the entry's own version — D293's source-and-folder rule included —
      and the checkpoint's facts only for an entry written before; the
      checkpoint must still be kept, as before. An install whose files
      main runs is a deploy like any other, committed at once without the
      runner, as a static tile's is: nothing is built or restarted, and it
      has its id, its answer and its entry. A follow of a repository
      whose version is the checkpoint main is pinned to does the same
      (D292's attach): the first version a tile follows is one it ran.
      Nothing a request names reaches the list: a person's `to` only picks
      among the entries.
      Known limit: such entries count toward the log's 50 entries and the
      20 successful ones whose checkpoints are kept for a roll back. A
      tile that follows a branch of a busy repository on auto gets one a
      day at most (its daily check installs the head); after 20 of them
      the code it ran before those is no roll-back target any more. The
      code right before a bad update always is. Counting distinct trees
      in the store's retention would lift it; not built.
    - *Tags are read as gitsrc reads them.* The policy orders version
      tags with `gitsrc.TagLess` and the follow's prefix (`follow.name` of
      a tags follow: `calendar-`, `tiles/calendar/`, "" the repository's
      own), so a tile's releases in a repository of several are its own
      and another tile's are no versions of it.
    - *The workspace id is the seed,* made the first time an import needs
      one (a workspace that imports nothing gains no file): xbind has no
      other stable, workspace-unique id — the push relay's exists only
      while push is on, an external URL changes with a domain.
    - *Telling.* The alert lives in the broker's memory, set by the
      service and shown by `GET /alerts` to the tile's managers in their
      own session alone (it names the repository and versions, and asks
      for a manager's act); the push goes to the same people, at most once
      per tile per 15 minutes. `GET /components` gives an imported tile's
      `import` only to whoever may read the tile, `update`/`held` only to
      its writers.
    - *A check shared* with a request within 30 s answers the item as it
      stands now (the install it started ending shows), what the repository
      said being that check's. An act on the import ends the sharing: after
      a roll back and a resume, the check that installed the version the
      person just left would otherwise answer "nothing newer" for half a
      minute (found by the browser journey, which had to wait 31 s).
    - *A resume checks at once.* Resuming makes the import's check due
      now, so the loop looks at the repository then and not at the tile's
      daily instant: a version published during the hold, or the one a
      roll back a moment ago left, is found without a person's check. A
      version found this way starts its wait like any other newly seen one.
    - *Stopping.* The service is built with the broker, started last
      (its first pass may install) and stopped first at shutdown. Without
      isolation a confined tool was a plain child, and a cancel killed it
      alone: git's remote helper, holding its pipes while a host doesn't
      answer, kept the stop waiting past any deadline. A direct run now
      leads a process group that the cancel ends (confine), and a stop in
      the middle of a fetch returns at once, recording no failure.
- **D290 — An imported tile is drawn from the imports API alone: a Source
  section heads its Deploy panel, its window says what it runs and how to
  change it, and the shell's create dialog imports in one act (2026-12-07;
  the owner: a tile whose code comes from a git repository, or a folder of
  one, kept up to date by xbind; ui.md of the gitimport plan).** web/
  import-model.js (every word, pure), import-store.js (one item a tile a
  page, followed by the tile's `imports` events), bx-import-source.js (the
  Source section), deploy-import.js (the panel of an imported tile, pure),
  frame-import.js (the chip, Deploy first, an editable deployment from the
  code), bx-deploy.js, frame-status.js, frame-deploy.js, bx-frame.js,
  frame-ide-view.js, frame-testapi.js, frame-info.js (a /components row's
  `import` kept), code-view.js, code-editor.js, code-buffers.js,
  code-tree.js, pr-panels.js, assist/host.js and panel.js, bx-dialog.js (a
  head slot); workspace-template/shell/shell-import.js;
  tiles/admin/tabs/settings-imports.js and settings-view.js;
  hack/import-model, deploy-import and admin-imports tests over
  hack/import-fixtures.mjs; the importCreate, importSource, importReadonly
  and importAdmin harness passes over hack/ui-harness/import-fake.js.
  - **The words are one pure module.** Every sentence a person reads about
    an import — the Source section's rows, the one box its state calls for
    (an update waiting its turn or waiting for a person, installing,
    review, failed, held, pinned, a failed check), the chip, the admin
    table's states, the create dialog's card, Follows choices and sentence
    — comes from import-model.js, from one item of `GET /imports`, so node
    checks every state for a tile manager and for a person with write
    access, and the iOS app can port the same table. A version is its tag,
    else the 7-digit commit, always a mono part; facts are parts of their
    own, never joined by a middle dot; times are relative with the exact
    time as the title. The deployments modules keep their words and their
    wording guard (no "version" there): what an imported tile changes in
    the panel is deploy-import.js's, which hands a tile that isn't imported
    the panel's own view models back untouched.
  - **A button the viewer can't use is absent, with one line saying who
    can** ("A tile manager installs updates and changes these settings."),
    where the deployments panel disables a control with the server's
    reason: an import's acts are a manager's or nobody's, and a row of
    greyed buttons said less than the sentence. Check for updates stays for
    anyone with write access.
  - **Nothing that would put other code on main is offered.** xbind refuses
    it with `imported` (deploy, promote onto main, roll back by the
    deployments route, reload now, live reload onto main, reassigning or
    protecting the primary); the panel leaves those controls out, main's
    row "runs the import", its deploy log has no Roll back (the Source
    section's More rolls back, and holds there), and with no editable
    deployment the list ends with Create an editable deployment: the add
    route from the work tree with live reload attached, confirmed from its
    dry run like any add — one act, xbind seeds the work tree first.
    What changes and Review and update fetch the version (nothing deployed)
    and open the panel's own diff from what main runs, whose act is then
    the import's Update rather than a deploy.
  - **The window says what it runs.** A status bar chip — the import glyph,
    "Imported" and the version, or Update available, Update waiting for
    you, Update failed, Updates held — opens the Deploy panel; the live
    reload chip stands aside while the work tree was never filled (main
    only ever runs the import). The window opens on Deploy when it has
    nothing to restore and the tile has no editable deployment: the deploy
    tab is never saved in the window pref, so this is decided on each open,
    in the frame's window-state load. The code of such a tile reads the
    version main runs (`writable: false`, `readonly: "imported"`): one line
    over the code says so with the source and the version and offers
    Create an editable deployment; the Assistant's empty state says the
    same; Changes and PRs say the code lives in its repository. A code
    answer without `readonly` changes nothing.
  - **The create dialog's second tab is a sibling of the shell**
    (shell/shell-import.js, compat rule 4): `<bx-dialog>`'s spec is the
    tiles' `xbin.dialog` contract, so it gains only a head slot a spec
    can't fill, where the blank tab's tablist goes; the import tab is an
    element of its own with the dialog's look. The tab exists only when
    `GET /imports/resolve` answers (a plain 404 or 405, a 401 or 403: no
    tabs, today's dialog), and the sibling imports nothing new at load —
    the words come from `/vendor/import-model.js` once the route answered —
    so a current shell on an older xbind loads as before, and an older
    shell on this xbind never sees the route. The menu line keeps its
    words (the welcome tour holds them); the choice of tab isn't
    remembered.
  - **One act from paste to tile.** The look-up runs after 400 ms of quiet
    and at once on Enter; a newer look-up cancels an older one, whose
    answer never shows; the field keeps the focus throughout; a text that
    can't be an address is answered without a request. The name is
    prefilled clear of taken paths, Follows preselected (the address's
    ref, else the default branch, else version tags), the owner as the
    blank tab's. Enter with a tile found imports, and unlike the blank tab
    (which closes before its request) the dialog stays, its button counting
    the seconds, until xbind answers: a fetch can take minutes, and a
    refusal belongs where the person typed. Closing it meanwhile leaves the
    import going. On success the tile is placed as a blank tile is and its
    window opens on Deploy.
  - **A static mark, not a spinner,** sits in the field's right edge while
    a look-up runs (design.md rule 10: nothing loops).
  - **The admin console's first settings that aren't switches.** Imported
    tiles' defaults (install by themselves or tell tile managers, the wait,
    how often each import is checked) are key `imports` of
    `/workspace-settings`, sent whole on each change; the section exists
    only when the GET carries the key. Its table lists every import with
    Check and, where the item says so, Update now. A new file: admin.js is
    at its budget.
  - **Built before the backend.** The harness passes answer the imports
    API in the browser from one helper (hack/ui-harness/import-fake.js);
    the integrator swaps its routes for the real ones. What the UI sends
    and reads, field by field, is listed in the track's notes for that
    check.
  - **Left out:** how an editable deployment stands to the import ("2
    commits not in the repository", "the import is 1 version ahead", the
    git commands) — it needs facts the editable-deployment track defines; the iOS app;
    the changelog entry, which lands with the backend.
  - **Wired to the real backend (2026-12-07).** The UI reads the routes as
    built; where the two differed the UI changed, and the one thing a route
    lacked was added to it: resolve's `tagPrefix`, so Follows can offer a
    folder's release tags first and show their form (`version tags
    calendar-v… (newest calendar-v1.3.0)`) whatever the typed address
    named. A look-up xbind would refuse (`refused`: a backend without
    isolation, `uses` that name nothing) is said in place of the card; the
    item's own `installing` counts, and an install of the version `main`
    already runs is over (the item names it a moment past the swap); the
    line after a check says the install it started. The faked passes stay
    for what is slow or hard to reach for real (a day's wait, a failed
    build, a review, an older xbind); the rest run against a real
    repository host in the harness (`git http-backend` on 127.0.0.1,
    gitremote.js), as a person would: paste to tile, a release installed,
    roll back and resume, the defaults from the admin console.
  - **What D292 left to the window.** Follow a git repository… is the
    import form without the Name field plus What changes, from the attach's
    dry run, and Follow sends that dry run's `checkpoint` and `seq`, so the
    tile follows exactly what was shown. An editable deployment's row says
    how its files stand to the import in a few words (each its own element),
    its page the sentences with the git commands to copy; the add's
    question starts with the fill. After Stop following one line names what
    `main` keeps running beside the act that makes it plain again (Resume,
    or Attach when live reload is on another deployment). An editor tab
    opened read-only reads its file whole again once the folder is filled:
    the same bytes answer a conditional read with "unchanged".
- **D291 — A person's workspace agent proposes imports of tiles from git
  repositories, and their updates, as plan lines its person approves; it
  looks at repositories only through the web read (2026-12-07; the
  imported-tiles programme, spec §7).** internal/delegation importline.go
  (the kinds, their arguments, the lines an agent reads, the import's own
  refusals, `out`); internal/broker importline.go (the previews, the
  `ImportFacts` seam the integration fills), importsource.go (a stand-in
  reading of the source until `gitsrc.Parse` is wired); internal/server
  changeset_import.go (redaction, the stand-alone rule, holds, `out`), and
  the closed lists of plan.go, changeset.go, changeset_access.go; web
  `PLAN_KINDS`, `KIND_TAG`, `knows`, result words, `createdTiles`; the app's
  kind tables; the agent template's `repo_look`, `import_check` and the
  kinds in `plan_propose` / `admin_propose`.
  - **Three line kinds, no route.** `tile.import {source, name?, owner?,
    follow?}` (a plan's line, as `tile.create`), `import.update {tile,
    to?}`, `import.settings {tile, mode?, wait?, follow?, hold?}` — applied
    as the approving person through `POST /imports`, `/imports/update`,
    `/imports/settings`, the routes people use by hand, with their rights
    at Apply. They are "newer kinds": a client applies one only when its
    approve names it in `knows`, so an older app, which ticks any unblocked
    line, can't.
  - **xbind writes each line without dialing.** xbind's git runs on the
    host's network with the daemon's SSH key: a line that asked a
    repository would let an agent's text aim xbind at any host it can
    reach. So a line is written from its arguments and xbind's own records
    (what the tile runs, the versions its checks saw, the versions it ran,
    who manages it); xbind dials only for a person — their own session, or
    a line they approved, as them. The agent looks through `POST
    /delegate/web/fetch` (the workspace's web policy, public addresses
    only): `repo_look` reads GitHub's contents API and raw files, GitLab's
    and Gitea/Forgejo's APIs, framed as untrusted as `web_read` frames a
    page, and is offered only where the web is on. Without the web the
    agent still proposes an import of a source its person named.
  - **An import is outside code the agent chose** — unlike a template or a
    builtin's update, which are xbin's own content. So a `tile.import` line
    always carries `CODE: it runs that repository's code, and its later
    versions as they are published` (a pin: without the second clause —
    a warning must be true) and starts unticked on every review, and the
    clients also never pre-tick the kind whatever its warnings. It is
    personal or an admin's by the person's own creation rule, exactly as
    `tile.create` (`importCreateCheck` is /create's rule, clamped first).
    The agent's own credential stays refused on every route that creates or
    changes an import, as on `/git/import`; of the import routes only `POST
    /imports/check {install: false}` is the agent's (an act).
  - **It stands alone in its plan.** A later line naming the tile it makes
    — any string of its arguments that is the path, a path under it or a
    ref to it — is refused at the proposal: "import it first; plan the rest
    once it is there". The tile's manifest is known only after a fetch, and
    no line is written by dialing; describing bindings from a guess would
    put words in xbind's mouth.
  - **Updates and settings are a tile manager's**, personal for a person
    who manages the tile, "needs an admin" for anyone else, re-judged as
    the approver at Apply. An update names the exact commit and the one
    `main` runs (`expect`): a newer version seen, or `main` moved, makes the
    line stale, and the route refuses a call whose `expect` no longer
    holds. A version xbind held for a person carries `REVIEW:`; following
    something new carries `CODE:`.
  - **What the agent reads.** Of a line it could not apply (an admin's,
    needs an admin, blocked, failed), whoever the person is: its arguments'
    line, the flags, the result, `out`, and the import's own refusals —
    never xbind's line (versions a repository published), effects,
    warnings or a route's error, which may carry a repository's or a
    build's words. Of a line it could apply, xbind's line. `out`: `{path,
    pendingGrants}` for an import, `{tile, deploy, version, held?}` for an
    update, `{tile}` for settings.
  - **Departures from the spec, and why.** `tile.import` takes `owner?` as
    `tile.create` does (under the org-only policy a member with Create in
    several orgs could otherwise import nowhere). The import line ends "it
    follows the repository's default branch" where the spec's example says
    "branch main": the default branch's name is known only by dialing. The
    pin's warning drops "and its later versions as they are published"
    (untrue of a pin). `tile.import` is refused in an `admin_propose` set
    (a creation is a plan's line). A bare `@v1.2.3`-style ref reads as a pin
    and any other name as a branch: the line can't ask which it is, so the
    call names `follow` explicitly, and the route refuses a tag that isn't
    one rather than following something the person didn't see.
  - **Wired to the real backend** (track W2, 2026-12-07): the source is
    `gitsrc.Parse`'s reading (importsource.go): the canonical spec of the
    one repository and folder the text names — for an address whose split
    only the host can tell (probes), the whole path as gitsrc writes it,
    which probes the same way; more than five segments without `//` is
    refused with how to write it. A refusal is gitsrc's sentence with what
    it quotes of the text left out (an address may carry a credential).
    With no `@ref` the line says "it follows the repository's version
    tags, or its default branch when it has none" (spec §2.1's default,
    D289): which one is known only by dialing, so the line names both and
    sends no `follow`; `@main` a branch, `@latest` and `@<prefix>*` version
    tags, a tag-shaped ref (`v1.2.0`, `calendar-v1.2.0`) or 7–40 hex digits
    a pin — each sent as `follow`, so the route refuses what the repository
    doesn't bear out instead of following something else; `@v*` (the
    repository's own tags) is sent as the text's `@v*`, since a tags
    follow without a prefix asks the route to detect one. A browser
    address's ref is its first segment after `tree/`. **The line and the
    call come from one parsed value** (the security review of 2026-12-07,
    its 4): the call carries the canonical spec and the follow, never the
    agent's text; the line names the host first and in full — any source
    but plain https as `host/path//folder (over ssh, as user u)` — so an
    ssh user (`github.com@evil.example:acme/x`) never reads as the host; a
    source that still holds an `@` after the reading is blocked; a commit
    pin reads "pinned to commit 3f2a1c9", warned `CODE:` as any import. A
    table of hostile sources holds what the line shows to what gitsrc
    reads from the call (TestImportLineShowsWhatTheRouteDials). A settings
    line that may install at once (resume, notify to auto, a shorter wait,
    with a newer version seen) is warned `CODE:` with that version and so
    starts unticked (its 8). Boot's wiring is tested through the boot steps
    (TestBootWiresTheImportLines; its 9). `ImportFacts`
    (importfacts.go, wired in boot): the plane's record and judgement of
    the person (`MayManageImport`, `MayAttachImport`), the update
    service's state, the deploy log's versions, the workspace defaults.
  - **The rows.** `GET /delegate/updates` gains `imports`: the person's own
    `GET /imports` items of tiles they may write (a reader gets no row: its
    item says nothing of updates) whose updates need someone — a newer
    version, held, failed, waiting for a person, or three checks in a row
    that couldn't reach the repository (the alert's rule) — held to the
    agent's gates as every row, each with xbind's next line (`line`):
    `import.update {tile}`, or `import.settings {tile, hold: false}` for
    held updates with nothing newer, `why` when the line needs an admin;
    `check` when nothing can be proposed. `GET /delegate/tile` gains
    `import`: the source and version for any reader, the updates' state
    for the write audience.
  - **Two more kinds: `import.attach {tile, source, follow?}` and
    `import.detach {tile}`** (spec §1a). Attach is outside code the agent
    chose, like an import: warned `CODE:`, never pre-ticked, a tile
    manager's. Written without dialing, its line can't say whether the
    repository's version is what `main` runs (only a fetch can), so it
    doesn't. It is applied as two calls as the approver: `POST
    /imports/attach`'s dry run, then the act naming the `checkpoint` and
    `seq` the dry run answered — what a protected `main` requires (an
    attach there names what was reviewed), and everywhere what keeps a
    repository that moved between the two from putting other code on
    `main`. The dry run is the approver's own look, made as they apply.
    Detach brings no code: no warning, a manager's, its line says what the
    tile keeps running and that a never-filled folder is filled first.
    Both are newer kinds; `out` `{tile, deploy}` and `{tile}`.
  - **The agent's check** (`POST /imports/check`) is an act — audited,
    counted in the agent's rate limit — that only looks whatever it sends;
    every other `/imports` write, attach included, is never delegated, and
    `GET /imports/resolve` is refused to it (tested end to end).
  - **The lines start ticked (2026-12-07, D294; the owner, of "the agent's
    import line starts unticked": "preselect, one click is sacred").** An
    import, a follow of a repository and a settings line that may install
    say what they bring in as before (`CODE: …`), but as a **note** — the
    item's new `notes`, xbind's words in a warning's form that the review
    shows on the line in a note's quiet tag — and no longer as a warning,
    which unticks: every one of them starts ticked, the person's Apply is
    the import, they can untick it, and the agent reads "left out by your
    person" of a line they did. The clients' second rule (`NEVER_TICKED`
    on the web, `neverTicked` in the app: the import and the follow never
    pre-ticked whatever they carried) is gone with it. Warnings and their
    rule are unchanged: an update xbind held for a person still carries
    `REVIEW:` and starts unticked, and access lines untick as before. A
    client that doesn't read `notes` shows such a line ticked without the
    sentence; none released knows these kinds (they are newer kinds an
    Apply names in `knows`). The tests that asserted "starts unticked"
    assert the note and the tick (broker, web, app, the agent template's
    evals, the harness's importAgent, which now applies with one click and
    then leaves a line of a second plan out and reads its card).
- **D292 — An imported tile is changed in an editable deployment whose
  work tree is a git repository of the import's own commits; an existing
  tile becomes an imported one in place, in one record commit**
  (2026-12-07; the owner: "It should be in scope to allow switching an
  existing tile into imported tile and imported into non-imported";
  builder page `docs/imported-tiles.md` §Changing an imported tile, wire
  `docs/protocol/imports.md`).
  - **The import's versions are a chain of commits in the checkpoint
    store.** Each version an import records keeps its carrier commit
    (D288). The chain is those commits in the order main ran them: the
    first is the carrier itself; every later one is its carrier with one
    line more, `parent <the import commit of the version main ran
    before>`, and not a byte else — so the same versions installed in the
    same order make the same commit ids in any workspace, and a work tree
    made in one merges cleanly with the history of another. One ref,
    `refs/xbin/import/main`, names the import commit of the version main
    runs; GC deletes only the refs it lists, so the chain stays.
    Rejected: commits made at install time with xbind's clock and name
    (ids would differ per workspace and per reinstall), and a ref per
    version (unbounded refs, and nothing says which one main runs).
  - **The head converges; no operation moves it by hand.** Every refresh
    of an imported tile's view repository first asks the store to make the
    head name the record's current version: nothing to do when it does; a
    version the chain already holds behind the head — main was rolled
    back — moves the head back to that commit, and the next version's
    parent is that one; any other version is a new commit on the head. So
    an install's swap, a version whose tree main already ran, a creation
    and an attach need no hook each, a refresh that failed is made up by
    the next, and an import made before the chain existed gets one when
    it is first needed. A roll back therefore rewinds `import/main` (a
    session's refspec forces it); a work tree that merged the version main
    left keeps it, which is git's truth.
  - **The chain is not bounded, and a purge cuts it.** It holds every
    version's tree, as a clone of the repository's folder would; the
    store's retention (20 roll-back targets, 24 hours) doesn't apply to
    it. Accepted for source-sized folders; a cut (a shallow boundary in
    the store) is where a bound would go if a tile's versions carry large
    binaries. A purge of a checkpoint the chain holds deletes the head —
    its commits would keep the purged tree's objects — and the next
    refresh starts a chain at the version main runs; a work tree made
    from the old chain is then linked as an adopted one is. Stop
    following deletes the head too: nothing is served as `import/main`
    for a tile that isn't imported.
  - **`import/main` is a second branch of the xbin-deploy remote.** The
    view repository serves the head, with the chain behind it, as
    `refs/heads/import/main`, only when the plane names it (a store left
    by a removed tile never lends its head to a new one). A session's git
    configuration maps it to `refs/import/main` with a second fetch
    refspec, given to every session of a tile with a deployment record,
    imported or not: it matches nothing where no import is served, and a
    terminal opened before its tile followed a repository still fetches
    it. Who may fetch is the remote's rule (D119g), unchanged.
  - **Filling the work tree reads the view repository, never the store.**
    The first deployment that reads the work tree of a never-filled
    import fills the tile's directory: the files of the version main
    runs, byte for byte (in-tree `.gitattributes` say nothing during that
    one checkout, as where main's files are extracted), in a git
    repository on branch `main` whose tip is the import commit the remote
    serves. The run has the tile's directory read-write and the view
    repository read-only. The store was rejected as its source: it holds
    every checkpoint of the tile, ignored files included, and a run that
    writes where the tile's writers write must be given nothing they
    couldn't fetch. The run works in a directory of its own inside the
    tile's and moves the result into place at the end, so a run that
    fails leaves the directory empty and a killed one leaves only that
    directory, which the next removes. Nothing dials out.
  - **The repository holds the import's whole chain, not one commit.**
    The spec asked for a repository "whose only commit is that version's
    import commit"; that is what a tile filled at its first version gets.
    One filled later has the earlier versions behind its tip, because the
    tip must be the commit the remote serves and that commit has parents.
    A shallow repository was rejected: git's dumb-HTTP fetch and `bx
    import upstream`'s replay (the work tree's objects as an alternate)
    both read past a shallow boundary.
  - **The directory must hold nothing.** xbind puts nothing into a
    never-filled import's directory (D288), so anything there is
    somebody's: the fill is refused, naming up to five entries (409,
    refusal `not-empty`), rather than written around. `import.seeded` is
    committed once the files are there; then the add runs as on any tile.
    An add that fails after the fill leaves the files — they are the
    person's — and its answer says so. A dry run fills nothing and says it
    would (`impact.fills`).
  - **Stop following fills a never-filled import first**, the same way,
    so the tile it leaves is one with files; a directory with somebody's
    files refuses the detach, with the import as it was.
  - **How a work tree stands to its import is computed when asked.**
    `GET /imports?tile=` answers `workTree: {seeded, adopted?, linked,
    base?, ahead, behind, dirty}` from one read of the chain in the store
    and three confined, read-only git runs in the tile's repository; the
    store is never shown to a git that reads the tile's own
    configuration (the chain's commit ids travel as plain ids). The
    counts stop at 100. The listing of every import carries only the
    record's word (`seeded`, `adopted`): nothing is computed per tile on a
    listing, and nothing on a timer.
  - **An existing tile follows a repository in one record commit, where
    the deploy's swap commits.** `POST /imports/attach` deploys the
    version's checkpoint to main through the usual build, health check
    and swap, and the record changes once: main's pointer, live reload
    leaving main when it followed it, and `import`, with `seeded: {commit:
    ""}` — the tile's own files, adopted, never rewritten. Every other
    move off the work tree writes its pointer at the request (D119e), and
    marks it failed when the deploy fails; here that would leave a tile
    half converted, so until the swap the record is untouched and saves
    are held off by the mark those moves use, released with the attempt —
    a deploy that fails catches the work tree up. For a tile without a
    record this needs two exceptions, both in memory and both ended with
    the attempt: the checkpoint being deployed may be materialized though
    no record governs the tile, and the attempt is found by its id though
    the tile has no deploy log (`GET /deployments/log?id=`). What a failed
    attach made is taken back: the stage, and the store it created.
  - **Who, and how it is reviewed.** A tile manager in their own session;
    never the admin tile's frame, a terminal or agent token, or a
    person's agent (the route is on the never-list: it runs a
    repository's code). Judged before anything dials out. The lock
    refuses a tile that already follows a repository. A tile that must
    keep one deployment (workspace chrome, a holder of an xbin grant, a
    name with `+`) is refused: it could never have the editable
    deployment an imported tile is changed through. The dry run answers
    whether the repository's version is exactly what main runs — tree ids
    where main is pinned, a capture of the work tree where a record
    exists, and `same: null` for a tile without deployments, which a dry
    run never opts in (D119c). `expect` and `seq` name what was reviewed;
    they are required only on a protected primary, as for any code move
    onto one — an attach is a manager's act already, and the body names
    its source.
  - **`bx import upstream` is git's act, not xbind's** (the earlier part
    of this decision): the commits since the newest import commit HEAD
    descends from are rebuilt with `commit-tree` onto the repository's
    commit that import commit names — under the folder, with authors,
    dates and messages kept, so a rerun extends the branch it pushed —
    and pushed as a branch with the person's own git and credentials,
    never forced; a history with merges goes as one commit; `--patch`
    writes the series offline. It reads the source and the base from the
    import commit's trailers and calls no API, so it works for a tile
    that stopped following too.
  - **Left open.** A bound on the chain; a restore that rebuilds a store
    (D288); an attach interrupted by xbind stopping leaves the stage, and
    for a tile without a record the store it made, as inert leftovers of
    the path; the standing's `ahead` counts an import commit of a version
    main was rolled back from.
- **D293 — Imported tiles after their two security reviews: the lock
  survives its owner, a pin names a published version, a review binds a
  commit, and a hostile repository is bounded** (2026-12-07; two
  independent reviews of D288–D292 before release — who may do what, and
  what a hostile git remote can do; builder page `docs/imported-tiles.md`,
  wire `docs/protocol/imports.md`).
  - **Deleting an account carries its tiles' deployment records with it.**
    A record belongs to the tile whose owner it names (D119i), and a
    transfer rewrites it before the owner store moves; deleting the
    owner's account moved the store alone, so every record of theirs read
    as another owner's and was ignored: a pinned or protected primary
    followed its work tree again, and an imported tile lost its lock and
    ran whatever was in its folder (the review's reproduction). `DELETE
    /users/<id>` now rewrites each orphaned tile's record to the
    workspace's, under the transfers' mutex, before the store's delete — for
    every tile with a record, imported or not — and stops with nothing
    deleted when one can't be rewritten. No other path moves a tile's owner
    without it: the owner store has two writers of its owner table
    (`SetOwner`, `Delete`); creation resets the path's record first, an
    organisation is not deleted while it owns tiles, a restore installs no
    record.
  - **An imported tile's record made for another owner holds the tile.**
    The defence behind that, for an owner store that moved while this
    xbind wasn't the one moving it (an older xbind, a `users.json` put
    back): such a record used to be ignored — the zero state, the work
    tree — which for an imported tile is exactly the code the lock keeps
    off `main`. The index answers it as held instead, with the machinery a
    record of a newer schema already uses: nothing starts, `/c/` and
    `/api/` answer 503 with the sentence, every write answers 409, the
    registry composes no surface. A record that isn't an import's is
    ignored as before: a tile in the wild whose owner was deleted long ago
    runs its work tree today, and holding it at an upgrade would take a
    working tile down (the compatibility rule); a protected primary is
    therefore not held either — the root cause is fixed for both, the
    hold is the import's alone. Recovery had no route (the plans' "an
    admin adopts or clears it" was never built; the docs said "until an
    admin removes it"): a **workspace admin's transfer** of the tile — to
    any owner, the one it has too; in their own session or the admin
    tile's frame — now binds such a record to the tile before the move
    (`AdoptDeploymentRecord`). Nobody else's transfer does: for the tile's
    own owner a record another owner left at the path is someone else's.
    Rejected: a new adopt/clear route (surface, tables and UI for a state
    no path reaches any more); adopting on any transfer.
  - **A commit named by its id is a version only while the repository
    publishes it.** A pin on a full commit id was installed as typed
    (the review's second reproduction: a commit only `refs/pull/1/head`
    names, fetched by id through the repository's own address and shown as
    "pinned at <sha>" of it — on the large hosts any commit of the fork
    network works). `internal/gitsrc` now asks, wherever such a commit is
    named — Resolve (whole or abbreviated), Heads, Publishes and the fetch
    itself, so no caller installs one by forgetting to ask: HEAD, a branch
    or a tag names it (one ls-remote of `HEAD refs/heads/* refs/tags/*`;
    other namespaces are never asked for), or it is at most 1000 commits
    behind the default branch's head (the bound Publishes had for a
    branch; a fetch of commits alone into a stage). Else `ErrNoRef` with
    `ErrUnpublished` and a sentence that says what to pin. A commit behind
    the tip of a branch that isn't the default is refused too: a pin
    records one name, so there is nowhere to say which branch it is of —
    the sentence says to follow that branch. A fetch for a pin brings the
    pinned commit and no other. A pinned commit that a force-push took
    away is no longer published: the tile keeps running it (a pin never
    moves, and the timer never checks one), and a person's check records
    the sentence in `state.check.error` instead of passing.
  - **A review binds a whole commit id.** `POST /imports/attach`'s act
    resolved and fetched again and compared only `expect`, the dry run's
    checkpoint id cut to seven hex digits: a host that serves another
    tree whose id starts the same (28 bits) would have had it deployed,
    onto a protected primary too. The dry run now answers `commit`, and
    the act takes it: the repository must name that very commit when the
    act runs (409 `moved` otherwise — the person looks again; installing
    an older commit than the source names now would need the tag that
    named it and be overtaken by the next check anyway), and the plane
    refuses a fetched version that is another commit. On a protected
    primary `commit` and `seq` are required; `expect` stays accepted and
    compared, for what `bx` and the panel send, and is no longer what the
    review rests on. The same look at the other reviewed acts: `POST
    /imports/update {to}` and `/imports/fetch {commit}` read seven or more
    hex digits as "the newest version seen that starts so", so a second
    version made to start like the reviewed one would have been installed
    in its place; digits that name two of the versions an act could mean
    (seen, or ran) are now refused — a whole id, which is what `GET
    /imports`, `bx` and the panel carry, always names one. `expect` on
    update names the version main runs, which xbind installed itself.
  - **A GET that dials answers only a request a browser wasn't made to
    send; every dial a person makes is counted and takes a shared slot.**
    `GET /imports/resolve` (and `GET /git/remote-info` before it) runs git
    on the host's network with the daemon's ssh key against an address in
    its query. A cross-site top-level navigation carries the SameSite=Lax
    session cookie, and `auth.TileContext` lets navigations through, so any
    page could make a signed-in person's xbind dial where it chose (a blind
    SSRF). The route stays a GET (the dialog and `bx` call it), and the
    rule is on the credential (`dialgate.go`): a navigation is refused for
    everyone; a request whose only credential is the browser's cookie must
    carry `Sec-Fetch-Site: same-origin` — absent metadata is refused too,
    since a browser that sends none gives a forged navigation and the
    page's own fetch the same shape (the cost: such a browser, pre-2023,
    loses the two look-ups with its cookie; `auth.TileContext` fails open
    there, and a dial was judged not worth the guess); a bearer or a frame
    token is no ambient credential and is judged by its authority alone
    (a sandboxed tile's frame is cross-site by construction); `--no-auth`
    refuses only metadata that says another origin. Rejected: making it a
    POST (the UI and `bx` already call the GET; a POST from a form
    navigation needs the same judgement). The empty-source question dials
    nothing and answers before the rule, so a page's probe for the route
    reads the same on every browser. Then the bound, for resolve, `POST
    /imports`, attach and remote-info: a per-person token bucket (12, one
    more every 5 s — a dialog that looks up as one types stays under it —
    and 2 at a time; 429 with `Retry-After` and when to try again), and one
    of the update service's four remote slots per dial
    (`imports.Service.DialSlot`), so the routes and the daily checks
    together never hold more than four git conversations; 503 `busy` when
    none frees in 20 s. `POST /git/import`'s clone is left as it was.
  - **A roll back's versions are those of the source the tile follows
    now.** `ImportRan` read the deploy log's installs whatever they were
    installed from, so after stop following and following another
    repository a roll back could name the first one's commit, which the
    second one's host may hand out (a fork shares its parent's commits).
    Each install's checkpoint keeps the source it was recorded from; only
    those whose spec and folder are the record's now are offered.
  - **A fill that can't finish takes back what it wrote, and only that.**
    The seeding moved its files into the tile's directory one by one with
    `mv -n`; a name that somebody wrote there meanwhile (a terminal on the
    tile or on the folder above) stopped it half way, with part of the
    files in place and its own directory left, and every later fill or
    detach then found the directory "not empty". Each entry is now moved
    only where nothing is and marked first (`.xbin-seed-<id>.m/<name>`);
    when one can't be moved, the entries already moved are removed by
    their marks — what the other one wrote is theirs and stays — and the
    answer is the not-empty refusal naming it. A run killed in that step
    leaves its marks, and the next run (and the look before it) reads
    them: what they name is the seeding's, not a stranger's.
  - **A check applies the policy only for a person's own session.** The
    check's rule is write access, which a tile's own terminal and
    coding-agent tokens pass while their person holds it; with install
    (the default) that check installed what was due. It could not choose
    the version, but it chose the moment — the wait counts from the first
    sight of a version, and with no wait the sight is the install — from
    inside the tile's sandbox, where the tile's own code and an agent run.
    Every other act that changes what an imported tile's `main` runs is a
    manager's in their own session; a check from a tile credential now
    only looks, as the workspace agent's does (`checkInstalls`), and its
    answer says so. The admin tile's frame under a person's login stands
    in for them, as for the acts it may do there. Nothing is lost: the
    daily check and a person's own apply the policy.
  - **Following a repository is judged before the tile is looked up.**
    `MayAttachImport` answered 404 for a path where nothing is before it
    judged the caller, so a stranger learned from it which paths hold a
    tile; every other imports route already answered a non-reader the
    same for an imported tile, a plain one and a path where nothing is.
    The authorisation test (`TestImportRoutesWhoMay`) now runs every route
    as seventeen kinds of caller, compares those three kinds of tile for
    each caller who may not read them, tries thirteen spellings of the
    path, lists with and without `?tile=`, imports for real, and holds
    every refusal to a snapshot of the records, the checker's state, the
    deploy logs, the stages, the alerts, the pushes, the events and the
    owners. What it found beyond those two: nothing; what it records as
    the platform's rule, unchanged: a tile's frame reads what the person
    driving it reads, so another tile's frame driven by a reader of an
    imported tile reads its source and version, as `GET /components`
    gives it.
  - **What a remote can make xbind keep is bounded, and a failed fetch
    leaves nothing.** A stage (`.xbin/imports/<key>.git`) is on the
    workspace's disk and the remote chooses how many bytes a fetch
    receives; time was the only bound (five minutes of a fast link), a git
    killed at it left the pack it was writing, nothing ever pruned a stage,
    and the service tried again every hour. Now: (1) one operation on a
    stage may add `2 × Caps.Bytes` (4 GiB) — the stage's `objects/pack` is
    listed once a second while a fetch runs (`fetch.unpackLimit=1` keeps
    everything received there) and the fetch is ended past it,
    `ErrTooLarge`; a stage that already holds more than that is emptied
    before use. (2) After a failed run what git left is removed
    (`tmp_*`, `incoming-*`, lock files), and an operation that fails
    removes its stage under its own lock. Removing was chosen over
    cleaning: a failed operation can leave whole packs of objects nobody
    asked for, a stage is only a cache, and "a Fetch returns a version or
    leaves no stage" is a rule one can check; the cost is one full fetch
    of a version after a failure. A version the checkpoint store then
    refuses removes the stage too. (3) The fallbacks are each for one
    thing: the shallow fetch after a partial one that didn't do, the
    deepened branch fetch only after "this host hands out no commit by
    its id", so the remote's error text selects the history download for
    that and nothing else; the unfiltered history Publishes falls back to
    stays (git 2.56's own server trips on a filtered shallow fetch), under
    the same budget. (4) A failed fetch — or a version the store refuses —
    climbs a ladder kept in the state file (`fetch`: 1 h, 4 h, then the
    tile's daily instant) for the tile, not the version, and a check that
    succeeds doesn't reset it: a repository that publishes an oversized
    version every hour gets one fetch a day. (5) A run that talks to a
    remote gets a cgroup leaf of its own (2 GiB memory, no swap, 256
    pids) where cgroups are enabled and tools run sandboxed. Left open:
    a direct run (no `--isolate`) has no leaf; index-pack's real memory
    use was reasoned, not measured.
  - **What is shown before an import is what runs: admission reads an
    imported version's trees as their bytes are, and a host that serves
    files is refused.** Resolve and the plan read `xbin.json` with `git
    cat-file <tree>:xbin.json`; a checkpoint is written out with
    `read-tree` and `checkout-index`. For a tree with two entries of one
    name the first takes the first and the second writes the last (the
    review's probe p3): the runtime, backend and partition mode that run
    need not be the ones shown. Such a tree can't come through a smart
    transport (`fetch.fsckObjects`), but git's dumb-HTTP walker checks
    nothing (probe p1: a tree holding `.git/config` arrived), and
    admission judged a listing, which shows a repeated or misplaced name
    as an ordinary path. So (1) `RecordImport`'s first run also prints
    every tree object of the version (`rev-list --filter=blob:none` into
    `cat-file --batch`) and `admitTrees` refuses, per tree, a name twice
    (a file and a folder too), entries out of git's order, an empty name
    or one holding `/`, `.`/`..`, every spelling of `.git` (case, HFS+'s
    ignored code points, NTFS's `git~1` and trailing dots, spaces and
    streams — git's own `is_hfs_dotgit`/`is_ntfs_dotgit`), a mode a
    checkpoint never holds, two names that differ only in case, and at
    the tile's top an `xbin.json`, `scope.json` or `native.js` that is a
    symbolic link — the registry follows a link that stays in the tree
    (`OpenBeneath`), the broker's look reads none, so the two would
    describe different tiles; the look now says "no tile" for it. The
    capture path is untouched: its trees are git's own. (2) Every fetch is
    a shallow one — the by-id fetch of a folder's objects gained
    `--depth=1`, and `fetch` refuses to run without it — which a host that
    serves files can't answer, and git says so before it asks for an
    object; the whole-history fallback and Publishes' unbounded history
    are gone, and the refusal is a sentence. Checked and found the same
    either way: a gitlink at `xbin.json` (no blob: "no tile", and admission
    refuses submodules), in-tree `.gitattributes` (silenced for the
    checkout), a manifest over 1 MiB (refused by the look).
  - **Imports reach public hosts unless an admin says otherwise; no
    redirect is followed; the far end's words are never shown.** xbind's
    git ran on the host's network for any host a person typed, followed
    the first redirect, and quoted git's first line — which for an error
    page is the page's own text, printed by git as `remote: …` (the
    review's probe p4: a public host redirected to an internal page whose
    body came back in the refusal) — and a recorded source is dialed again
    daily, unattended. Now: (1) `gitLine` skips `remote:` lines and git's
    `remote error:`, and answers a fixed phrase for the complaints of git
    that quote what it received; nothing the far end wrote reaches a
    sentence or a record. (2) `http.followRedirects=false` for every run:
    a repository that moved is typed again; the one retry is xbind's own
    guess of the same address with `.git` (GitLab redirects there), never
    the redirect's target. (3) A source whose host is not public —
    loopback, private, link-local, CGNAT, unspecified — is refused before
    anything is dialed, with a sentence naming the setting that allows it,
    the new workspace setting `imports.privateHosts` (default off; read at
    every run). Under `--isolate` the git of an https, http or git source
    runs on `confine.NetInternet`: an empty network namespace behind
    xbind's relay, which resolves names itself and connects to public
    addresses only, so neither a name that changes its answer nor
    anything else gets it inside (verified once, by hand, against a
    public host: ls-remote and fetch through the relay). Without
    isolation there is no sandbox to enforce it: the host is resolved
    first and refused when any address isn't public — weaker (a name can
    answer differently a moment later), said so in the docs. An ssh source
    stays on the host's network with the daemon's own key and
    known_hosts, the admin's provisioning, and is refused only for
    loopback. `POST /git/import` and `GET /git/remote-info` keep the reach
    they had: narrowing a released route is not this change's to decide.
    Left open: an ssh `Host` alias in the daemon's `~/.ssh/config` that
    points at the server itself isn't seen (xbind resolves the name it is
    given); without isolation curl still reads the daemon's `~/.netrc`
    and the ssh agent's socket passes through, as for every direct run.
  - **Three smaller ones.** The plane and the broker removed a stage with
    `os.RemoveAll`, under no lock, while a fetch could be writing into it:
    both now go through `gitsrc.Remote.RemoveStage` (the stage's lock,
    moved aside, then removed), waiting a bounded time for a holder and
    leaving a stage that stays held, which is only a cache. A direct
    (non-isolated) run ended at its output bound killed the tool alone,
    so what the tool had started held its pipes for five more seconds and
    lived on: the bound's end is the process group's, as a cancel's is
    (D78). And the sweep of temporary stages at a start took only those
    an hour old; it now runs where the source is made, before any route
    is served, and takes them all.
  - **`bx import upstream` trusts xbind's record, not a commit's
    trailers.** It took the newest commit with the import trailers for
    the import commit and pushed, with the person's credentials, to the
    address that commit named: any writer of the shared work tree could
    write such a commit. Three rules now. An import commit is one as
    `chainScript` makes them — the trailers, at most one parent, that
    parent an import commit, down to a commit without parents — and
    anything else carrying the trailers is one of the commits to send,
    named in the output; not "on HEAD's first-parent line", which the
    documented `git merge import/main` (the import commit is a merge's
    second parent) would break. A whole chain can still be forged (a
    parentless commit is anyone's to write, and it is exactly what a
    tile attached to a repository merges in), so the destination is held
    against `GET /imports?tile=`: when xbind answers and says another
    repository, or none, nothing is dialed and nothing pushed without an
    explicit `--to`, `--yes` or not, and with `--to` the unconfirmed
    address is never dialed. When xbind doesn't answer, the commit's
    word stands, as before — bx works without a daemon — and the
    destination is printed before the push either way. Third, every git
    run in the work tree has `core.fsmonitor=false` and
    `core.hooksPath=/dev/null`, and `git status` (the one run that reads
    the files) has the content filters the repository's own
    configuration defines switched off: all three ran as the person
    (verified: a planted monitor and a planted clean filter both ran).
    `templatemerge.go`'s three git runs were checked and left: none reads
    the index or runs a hook, and they run inside the person's own `git
    merge`, which has read that configuration already.
  - **What people meet of it, in the shell, the window and the console.**
    The routes now refuse what the UI used to send unasked, so the UI was
    made to stay inside them rather than to explain more refusals. (1) A
    dialog's look-up (`web/import-model.js` `Lookup`) asks at once on a
    paste or Enter, after 700 ms of quiet while a person types (400 ms
    let a slow typist make a look-up per key), and spends at most half of
    the person's budget by itself — 6 at once, one more every 5 s, against
    xbind's 12 and 5 s — so what they ask themselves still goes; a look-up
    or a dry run superseded is aborted, which ends it in xbind and keeps
    them under its two at a time. After a 429 or a 503 the dialog says
    xbind's sentence and asks again by itself once `retryAfter` has
    passed, the field unchanged — the act itself (Import, Follow) never
    repeats on its own. (2) Follow's `409 moved` looks again — the card
    and What changes for the version named now, a line saying the
    repository moved on — and waits for the person: following what they
    didn't see is what the binding was for. (3) A refusal of a private
    host gets one line more for a workspace admin, where the switch is,
    and a button to it: the shell takes a new window event,
    `bx-open-tile {tile, at}` (cancelable; `{probe}` asks only), and
    lands on `tiles/admin` at `#settings/imports` as a link does; an older
    shell doesn't take it and the line stays words. Told apart by the
    sentence naming `imports.privateHosts` — the routes answer
    `refusal: "unreachable"` for it as for any host they can't reach.
    (4) The console's switch is saved alone, `{imports: {privateHosts}}`:
    an xbind from before it refuses a key it doesn't know, so the
    defaults' PUT never carries it, and the switch is drawn only when
    xbind's `import-model.js` has its words. (5) `state.fetch` is a
    Fetching row, and a version waiting installs, as the item's state
    reads, no sooner than `state.fetch.next` — `next.installsAt` alone
    said "Installing…" for an hour. (6) Resume live reload on an imported
    tile is judged per deployment when the caller-level refusal is the
    lock's (`refusal: "imported"`, judged for `main`): that deployment's
    own `attach`, as the daemon and `bx` (510212f80) judge it.
- **D294 — Imported tiles' defaults, as the owner set them: updates wait a
  day, and the agent's import lines start ticked** (2026-12-07; the owner,
  of the two open choices of D288–D293: "'The default for new
  workspaces: install at once, or wait a day?' -> default to 1 day behind;
  'The agent's import line starts unticked' -> preselect, one click is
  sacred"; spec-2 of the gitimport plan).
  - **A day's wait.** `wssettings.DefaultImports` and
    `imports.DefaultPolicy` are `{auto, 24h, 24h}`: a version installs by
    itself a day after this workspace first saw it (D289's clock), time to
    notice a bad release. `importsFailSafe` is unchanged (notify). What is
    immediate stays so: an import's first version, a follow of a
    repository and a change of what an import follows install at once (they
    are a person's act and never went through the wait), and so do a
    person's Update now and a roll back; a tile's or the workspace's `wait:
    0s` means at once. Every place that said the default follows — the
    broker's lines (`importDefaults`), the admin console's fallback, the
    docs — and the web's words no longer read a wait xbind didn't give as
    "at once" (`updatesSentence`, `defaultWords`, `createSentence` say
    nothing of the wait then; `policyForm` starts a tile's own wait on the
    workspace's, else `DEFAULT_WAIT`). The tests about installing set `0s`
    and say why; the ones about the default assert the day, and one drives
    a fresh workspace's import on the fake clock: seen at its daily check,
    `next.installsAt` that sight + 24 h, nothing a second before, installed
    then (`TestServiceDefaultWaitsADay`). The harness's importJourney sees
    the release wait its day ("It installs by itself in 1 day"), then gives
    the tile a wait of none and watches it install.
  - **The agent's lines start ticked** — D291's dated paragraph says how:
    a change set item's `notes` (`ChangePreview.Notes`, the SDK's
    `ChangeSetItem.Notes`) carry what xbind says of a line that must not
    untick it. The smallest honest mechanism: the warning's form, so every
    client parses it with the code it has, and a field of its own, so the
    rule "a warning unticks" stays one rule. Notes are part of what the
    person was shown (`changeBasis`, only when there are any, so no other
    line's basis moved) and are redacted from the agent wherever warnings
    are. The review draws them where warnings go, a neutral tag and muted
    text (web `bx-agent-changes.js`, the app's `AgentChangeSet.swift`);
    the agent tile's backend reads them into its text as `NOTE:`.

- **D295 — Where an import may be fetched from: the hosts an admin allows,
  one by one; encrypted transports otherwise; and the same host rule on the
  older git routes** (2026-12-07; the owner's answers to D293's open
  points; builder page `docs/imported-tiles.md` §Which hosts, wire
  `docs/protocol/imports.md` §Routes that dial, settings
  `docs/protocol/workspace.md`, migration note
  `docs/changes/2026-12-07-git-private-hosts.md`). The owner's words:
  *"'Private hosts are refused unless an admin allows them' -> seems right,
  make sure it's possible to allow individual hosts"*; *"I'd follow go-mod
  semantics"*; *"'A browser rule on one released route' -> not entirely sure
  what that means but whatever is secure"*.
  - **The list: `imports.allowHosts`.** A workspace setting beside
    `imports.privateHosts` (which stays, and means every private host): at
    most 64 entries, each a host name, `*.name`, an IP address or a CIDR
    range, kept in one form (`wssettings.ParseAllowHost`: lower case,
    ASCII, no trailing dot; an address as netip writes it, an IPv4-mapped
    one as the IPv4 address; a range masked). Refused with a sentence
    naming what to write: an address with a scheme, a path or a user, a
    port ("it is allowed on every port"), a zone, a range of every address
    (`/0`), a numeric name a resolver would read as an address. A write
    replaces the list (the console and `bx` send it whole; `[]` clears
    it); a list that can't be read makes `imports` read as its fail-safe —
    no host allowed, private hosts off, updates told rather than installed
    — with the reason in Problems, as every field of the key. `GET
    /workspace-settings` shows it to **admins alone**: it names hosts of
    the server's own network, and every principal, an imported tile's own
    code included, reads that route. The PUT body's bound went from 4 KiB to
    32 KiB for 64 names of 253 bytes.
  - **What an entry allows** (`gitsrc` `listed`, tested before the rule):
    a **name** matches the source's host as typed — any case, a trailing
    dot, any port — and nothing else: not the names under it (`*.x` says
    that, and only that), not another name that resolves to the same
    address. An **address or range** matches an address **typed** inside
    it, never a name by what it resolves to (so since the review of
    2026-12-07; before, a name all of whose addresses were inside matched,
    and git resolved it again on the host's network). `localhost` is a name (and 127.0.0.1 by
    address). `webfetch.ParsePattern` checks a name's syntax;
    `webfetch.Pattern.Match` was not reused, because there a plain name
    also matches every name under it: the dialog's button says "Allow
    imports from git.lan" and must allow that host, not a tree of names —
    as Go's `GOINSECURE`/`GOPRIVATE` patterns name what they name.
  - **One rule, one function** (`internal/gitsrc/net.go`). `allowed(host,
    addrs)`: the list lists it, or `privateHosts` is on and it has an
    address that isn't public (what D293 refused is what that switch
    allows). `hostAllowed(host, addrs)`: allowed, or every address public
    (none counts as public: the dial finds nothing, or the relay judges) —
    the question every connection over https, http or git asks: a run's
    `reach`, the older routes' `Reach`, and each hop of a redirect xbind
    follows itself (the source-syntax track's, built beside this one). An allowed host runs on the **host's network** whatever its
    addresses and over any transport; one that isn't keeps D293's rule —
    refused before anything is dialed when an address isn't public, and
    under `--isolate` the relay. That now holds for a public host while
    `privateHosts` is on too (D293 ran everything on the host's network
    then): the switch is about private hosts. ssh keeps its rule — refused
    for the server itself unless allowed, else the daemon's key on the
    host's network. `Remote.PrivateHosts` keeps its shape (other tracks'
    tests set it) and `Remote.AllowHosts func() []string` is beside it,
    both read at every run.
  - **Encrypted transports only, as Go does** (rule 3). An `http://` or
    `git://` source is taken only for an allowed host — a private one while
    `privateHosts` is on is allowed — and otherwise refused before any dial:
    `502 unreachable`, marker `insecure`, `<address> isn't encrypted:
    anyone on the way to <host> could swap the code xbind then runs. Use
    https://…, or a workspace admin can allow <host> as it is (the
    workspace setting imports.allowHosts).` The list is what Go calls
    `GOINSECURE`. The UI harness's own git server (`http://127.0.0.1`, with
    `privateHosts` on) is the case that proves a private host goes
    through. A name that resolves to nothing is not private: its http is
    refused too.
  - **A marker of its own.** A source refused for its host is a
    `gitsrc.HostRefusal` (`Marker`, `Host`; it unwraps to `ErrPrivateHost`
    or `ErrInsecure`), and every route answers it with `marker`
    (`private-host`, `insecure`) and `host` beside the sentence — the
    look-ups, an import, attach, and the acts (`imports.ActError.Host`) —
    so the dialogs stop telling it by its words (W3's open point). A
    check's recorded sentence carried none, and the Source section read the
    host from the sentence there — until the review of 2026-12-07 (below):
    a recorded refusal now keeps the marker and the host as fields. The
    private-host sentence names the host and `imports.allowHosts`.
  - **One click for an admin.** Where a dialog — Create a new tile →
    Import from git, Follow a git repository…, the Source section — meets
    the private-host refusal, a workspace admin gets one button, **Allow
    imports from <host>**: it reads the list, writes it with the host added
    and looks again (a look-up, a dry run, or a check). Anyone else reads
    the sentence, which says who can. No button for `insecure`: the answer
    there is the https address, and allowing a public host in the clear is
    a decision for the console, not a click past an error. The admin
    console's Imported tiles section has the list (**Private hosts imports
    may reach**: rows with Remove, a field with Add, xbind's sentence under
    it when it refuses one) and **Allow every private host** under it; `bx
    import hosts [add|remove <host>]` (admins; prints the list after).
    The Source section's click checks again at once, and a check within 30
    s of another got that one's answer (D289's sharing): a check now serves
    later requests only while `privateHosts` and the list are what they were
    when it ran — the harness's click got the refusal back before.
  - **The older routes follow the host rule** (point 4, BREAKING with a
    migration note). `GET /git/remote-info` and `POST /git/import` ask the
    source's `Reach` — rule 2, not rule 3 — after their authority and the
    dial gate, before anything is dialed or a path made: the same 502 and
    marker; under `--isolate` an https, http or git address whose host
    isn't allowed is cloned on `confine.NetInternet` (the clone's confined
    run takes a network like any other: no larger change was needed). They
    keep `http://`, `git://` and git's own redirects. An xbind without the
    imports' source keeps the host's network.
  - **What stays weak, said rather than fixed** (as built; the review of
    2026-12-07 below closed most of it). Without `--isolate` a name
    is resolved once by xbind and again by git (D293's weaker mode). A name
    allowed for its **addresses** (a range entry) is likewise checked
    before git runs, and git — on the host's network, under `--isolate`
    too — resolves it again: a name whose answer changes in between reaches
    what it then names. An allowed **name** is trusted whatever it resolves
    to: that is the admin's word and the point of the list. Pinning git's
    connection to the checked addresses (curl's `http.curloptResolve`) was
    not done: it covers https and http only, not git:// or ssh, and the
    run's argv is where the sign-ins (built beside this) land at the merge.
  - Rejected: entries with a port (more to explain; a port says nothing
    about whose host it is); a name matching the names under it; a CIDR
    entry matching a name with any address inside; letting `privateHosts`
    take http from public hosts; a button for the insecure refusal; a
    per-tile list (a host is the workspace's network, not a tile's);
    showing the list to every reader of the settings.
  - **2026-12-07, after the review (V1).** The review found that an
    address Go's URL parser can't read (a stray `%`) had no host for the
    rule, which then answered the host's network: loopback, private ranges
    and a cloud's metadata address were dialed, under `--isolate` too, by
    the imports' routes and the older ones alike; that numeric spellings
    libc reads as this server (`127.1`, `2130706433`, `0x7f000001`) and the
    unspecified address passed ssh's "never this server", and "no address"
    counted as public; that a name allowed through a range was resolved
    twice; and that over ssh a server's banner reached sentences and
    records, and could plant the admin's one-click button through a
    recorded sentence. Now:
    - **One strict reader of a host** (`gitsrc.ReadHost`, `host.go`) for
      every rule — a run's, the older routes', the sign-ins' (`Dialed`),
      and the page and redirect checks of xbind's own requests. Fail
      closed: what it can't read whole is refused with a sentence, never
      dialed — a `%` not followed by two hex digits, more than one `@`
      before the host (ssh takes the host after the last), a `%` or a
      non-ASCII letter in the host, and a host whose last label is a
      number (all digits, or `0x…`) that isn't an IPv4 address netip prints
      back the same (the URL standard's rule). `Parse` refuses the same and
      holds itself to it: every address it hands out must read back through
      ReadHost as the host it read (`readsBack`; `TestParseReadsBack` over
      the shared vectors, `FuzzParseReadsBack`). The older routes answer
      400 with the sentence; what they took otherwise (a credential in an
      https address, schemes, ports) they take.
    - **"This server", in one place** (`thisServer`): loopback or
      unspecified, IPv4-mapped forms included — what ssh never reaches
      unless allowed.
    - **No address is no answer.** A run on the host's network (ssh always;
      https, http and git without isolation) whose host xbind's resolver
      finds no address for is refused, `xbind can't find <host>` (no
      marker), unless a name entry names it (an mDNS or container name);
      under isolation an https run goes through the relay as before. The
      older routes are held to it too.
    - **An address or range entry matches typed addresses only**; a name
      is allowed by a name or `*.` entry alone (the button adds the name).
      A run on the host's network for a host no name entry names dials
      what was checked: https and http get `-c
      http.curloptResolve=<host>:<port>:<addrs>` (verified with the sandbox
      image's git 2.53 and this machine's 2.56: a name this machine can't
      resolve reaches the checked address, and xbind resolves it once); an
      ssh run with a key xbind manages gets `-o HostName=<address> -o
      HostKeyAlias=<known_hosts name> -o CheckHostIP=no`. A run with the
      account's own `~/.ssh` is left alone (its config may alias the
      host); git:// is not pinned (its request names the host) and runs on
      the host's network only for an allowed host.
    - **The far end's words over ssh**: a line of an ssh run is shown only
      when it is one git or the ssh client say themselves (a short list,
      its variable parts constrained: the authentication methods ssh knows;
      a negotiation failure cut before the far end's offer); every ssh
      command line xbind builds for git has `-o LogLevel=ERROR` (not the
      parsed `-v` handshake). A check's and a fetch's refusal of a host is
      recorded with `marker` and `host` as fields of the state, and the one
      click reads those alone: the sentence parsing is gone.
    - **Defence in depth at the write**: `imports.allowHosts` is written
      by an admin in their own session or through the admin tile's frame
      for its person (the broker's `AdminFrameDriver`, handed to the
      server); a terminal, a coding agent, a frame or backend of a tile
      with the xbin admin grant and a view-as session — all of which the
      admin gate took — get 403. The other settings keep their gate. `bx
      import hosts add` works from bx signed in as the admin, not from a
      terminal.
      **2026-12-08: `imports.privateHosts` follows the same rule.** The
      fix above left the switch on the admin gate, and v0.3.91 shipped so:
      a tile's credential could not add one host to the list and could
      allow every private host at once, which made the list's gate moot.
      Any write of the switch, on or off, is now a person's
      (`TestAllowHostsAreWrittenByAPersonOnly`; migration note
      `docs/changes/2026-12-08-private-hosts-write.md`).

- **D296 — Sign-ins for private repositories: a token over https or an ssh
  key xbind makes, post-quantum where both ends take it, kept sealed and
  handed to git at the one place a run starts** (2026-12-07; the owner's
  answers to the round's questions, spec-2.md; builder page
  `docs/imported-tiles.md` §Private repositories, wire
  `docs/protocol/imports.md` §Sign-ins).
  - **The owner's words.** "'Private repositories use the server's own SSH
    key' -> also seems right, but allowing GH PATs (and/or similar
    mechanisms, but I think let's allow user/pass where PAT can be
    supplied should be supported) somehow, per workspace/tile would be
    nice; For workspace ssh keys default to some PQ keys, NSA recently
    released guidance that EC keys should no longer be supported secure."
  - **The facts it rests on** (checked 2026-12-07). The NSA's December 2026
    advisory no longer approves EdDSA or curves other than P-384/P-521; its
    interim list is RSA ≥ 3072 and ECDSA P-384, its target ML-DSA. OpenSSH
    10.6 has `ssh-mldsa44-ed25519`, on by default; this machine's ssh is
    10.6p1, the sandbox image's 10.2p1 (T4 raises it). A host says which
    key types it accepts in `server-sig-algs`; codeberg.org lists the hybrid
    (twice in one handshake), github.com and bitbucket.org list no
    post-quantum type, gitlab.com lists plain `ssh-mldsa-44/65/87` (another
    draft, not the hybrid). github.com, offered a key of a type it doesn't
    list, stops answering — so such a key is never offered.
  - **Two kinds, three scopes.** `token` (user name + token or password;
    "" is sent as `git`) and `ssh` (a key pair xbind makes). Workspace (an
    admin's: host and optional path prefix, whole segments, longest wins —
    so anyone who may import a tile imports from what it reaches, which the
    docs and the UI say), tile (whoever may change its import settings: its
    own runs, its host only; one per kind, the newest takes the place) and
    draft (whoever may import a tile, before it exists; its maker's alone,
    by id; `create`/`attach`/`settings` make it the tile's; an hour
    otherwise, swept when the store is touched). Authorisation reuses
    `mayImport`, `MayManageImport` and `IsAdmin`; a tile's credential, a
    workspace agent (`dNo`) and a read-only session never make, read or
    remove one; the admin tile's frame stands in for its person.
  - **One place decides, from the address dialed.** Who a run is for
    travels in its context (`gitsrc.WithScope`), never the secret;
    `Remote.git` asks `Remote.SignIns.Use(scope, url)` once, where a run
    that talks to a remote starts, and checks the answer again (kind fits
    the scheme, host equals the host dialed). The rule: the draft or tile
    sign-in named when host and kind fit, else the workspace's longest
    prefix, else none — https anonymous, ssh with the account's `~/.ssh`
    exactly as before. Never over http or git://, never to another host,
    never after a redirect (the helper is scoped to the host; verified by
    a test that forces git to follow one).
  - **How git gets it.** A token: `credential.https://<host>.helper` (after
    the `credential.helper=` reset) printing two environment variables of
    that run with printf; argv names the variables only. What git prints
    is scrubbed of the token, %-encoded and base64 forms (an echoed
    Authorization header) before anything reads it. A key: written with
    the trusted host keys into a 0700 directory of its own under xbind's
    runtime scratch (beside the sandboxes' launch directory, memory-backed;
    0600 files, O_EXCL, no link followed), bound read-only into the
    sandbox under `--isolate`, removed after the run; the directory's
    parent is emptied at boot by one removal. ssh reads no config (`-F
    /dev/null`), offers that key alone, trusts those host keys alone, asks
    no agent. Under isolation the run's environment, the token in it,
    reaches the sandbox's init through the launch's spec file (0600, in
    xbind's private launch directory, removed when the run ends) — the
    same path every sandboxed run's environment takes.
  - **Post-quantum by default.** Making a key asks, confined, `ssh -Q key`
    and one handshake that offers no authentication (`server-sig-algs`,
    every occurrence, the exact name between commas), after scanning the
    host's keys (`ssh-keyscan`, every type, each line checked and written
    again). Both yes: `mldsa44-ed25519`; else RSA 4096 with why. The
    tile's own daily check asks an RSA key's host again, at most once a
    day per host, and the list says when it can be replaced.
  - **Storage and the vault.** Metadata in `data/imports/signins.json`
    (0600), secrets in a `vault.SealedMap` beside it (label
    `imports/signins`). Sealed or locked: lists work, making is refused, a
    run that needs one fails before it dials with the store's sentence —
    for an imported tile no failure of the source (no failed check, no
    alert, no growing back-off; `state.fetch.error`, a look within the
    hour). Every make, remove, attach, drop and use is in the audit log
    without the secret. Bounds: a token 4096 bytes, one line, no control
    character; a user name 256, no ":"; 200 workspace sign-ins, 20 drafts
    a person, 500 in all of at most 32 KiB each (below).
  - **Rejected.** A per-person token in the source's address (it would sit
    in records, logs and every reader's view, and D288 refuses a credential
    in an address already). A credential in argv (`-c http.extraHeader`,
    a URL with userinfo: every process on the host reads argv). Pinned
    host keys for the large hosts shipped with xbind (they rotate; the scan
    plus a person's comparison, and re-trust by naming the fingerprints, is
    what a host's own page asks of anyone). Hand-rolled key generation or
    signing in Go (ssh-keygen, confined, is what the host's own ssh
    accepts; xbind computes fingerprints only, a SHA-256 of the blob).
  - **Left open.** xbind has no move of a tile (a renamed directory is a
    new tile), so a tile's sign-in, keyed by path like its record and its
    state, has nothing to follow (`TileMoved` exists for one); a tile's
    sign-in goes when its import ends — stop following, or a tile made at
    its path — and a deleted tile's waits for that, unused. A creation at
    a removed import's path that is then refused puts the record back
    without the sign-in. A source can't change host today (attach refuses
    an imported tile), so `TileHost` has no caller yet. (A deleted tile's
    sign-in no longer waits: below.)
  - **What people meet of it** (the UI round, ui-2.md). One element,
    `web/bx-import-signin.js`, over pure words (`web/import-signin.js`):
    the import dialogs open it under a refusal that carries `needsSignIn`
    (its first kind decides the form), the Source section's Sign-in row
    opens it in place, the admin console adds a workspace's with it. The
    secret is read once into the request's body and its field emptied as
    the request leaves; the harness pass `importSignIn` checks it is in one
    request body and nowhere else in the page, its frames or xbind's log.
    The row reads structured fields, never the sentence: a failed check
    keeps `state.check.signin {needs?, refused?, hostKey?, unavailable?}`
    beside its words. A sign-in made, replaced or removed ends the 30 s
    sharing of the last check (`imports.Service.SignInChanged`): without
    it "Sign in…, then check" answered the check that had just said one
    was needed. An act's answer carries no `signin` (GET /imports adds it):
    the Source section keeps the one it had and reads the item again. The
    https flow is driven against the pass's own TLS git server, which the
    harness's `xbin_harness_gitca` build alone trusts (`GIT_SSL_CAINFO`
    from `XBIN_HARNESS_GIT_CAINFO`; a release has no such switch); the ssh
    flow against an sshd of the pass's own.
  - **2026-12-07, after the review (V1).** The review found that a tile's
    own credential (its terminal, a coding agent, its frame, in a tile with
    the xbin writer grant) could name its person's draft by `signin=`; that
    a vault set up again left every sign-in unusable for good, behind a
    secrets file nothing could replace; that a deleted tile's sign-in
    outlived it, listed and removable by nobody; that what the store reads
    back was never checked again (a hand-edited token with a newline
    reached git's credential helper); that every reader of a tile saw its
    sign-in's user name and fingerprint; that `server-sig-algs` was read
    from any line of `ssh -v`, the server's version string included; that
    two creates naming one draft left the second tile without it; and
    that the metadata file could outgrow its own read bound. Now:
    - `signin=` (resolve, create, attach, settings) is judged by the rule
      the sign-in routes judge by (`signInPerson`): a person's own session
      or the admin tile's frame for its person, else 403 with the routes'
      own sentence.
    - A secrets file that can't be opened (`vault.ErrMapUnreadable`): a
      list marks each sign-in `lost` with its sentence in `error`, a run
      says "make it again", removing works, and a make replaces the file
      (`SealedMap.Reset`). The LLM key store has the same wall and was left
      as it is (not this round's).
    - A tile sign-in lives while its tile has an import: the store drops
      it whenever it reads its file (`Options.Imported` — the plane's
      record, or an attach whose backend deploy hasn't committed yet; one
      in-memory lookup per entry, never a walk) and at every rescan
      (`SweepTiles`, which reads nothing while every tile it knows is
      there). `GET /imports/signins?all=1` lists every sign-in for admins,
      who remove any.
    - Everything read back is held to the bounds it was made under (id,
      kind, scope, maker, the host in `NormHost`'s form, prefix, user name;
      an ssh key's public half; known_hosts lines in xbind's own form alone
      — no marker, pattern or other host; the secret as `CleanToken` leaves
      it, or an OpenSSH private key file); an entry that fails is listed
      `broken` and never handed out.
    - `GET /imports`' item names the sign-in in full to who may change the
      tile's import settings, `{kind, scope}` to other callers; the
      `imports` event carries `{kind, scope}`.
    - `SigAlgs` reads the first line that starts as ssh prints the
      extension (`debug1: kex_ext_info_client_parse: server-sig-algs=<`).
    - The request that makes a tile with a draft claims it at its start
      (`Store.Claim`, in memory): a second is 409 `signin` before anything
      is made; a claimed draft doesn't expire under it.
    - The file holds at most 500 sign-ins of at most 32 KiB each (as
      written, indentation included) under a 16 MiB read bound (500 × 32
      KiB = 16 000 KiB): a make past either is refused with a sentence.
    - **The token under isolation stays in the launch file**, said where
      it is: `<runtime dir>/xbin-<id>/sbx/bx-spec-*.json`, 0600 in a 0700
      directory of xbind's account (systemd's RuntimeDirectory, else
      XDG_RUNTIME_DIR, else the temp directory), from the run's start to
      its end (25 s for a look-up, 5 minutes for a fetch), swept at the
      next start after a crash; in the system temp directory, unswept,
      only while the launch directory has gone missing. An inherited pipe
      was not built: the sandbox's environment travels through that file
      for every run, and the account that can read it can read xbind's
      memory too.
    - Asked of this round besides (the UI's Change… form): `GET
      /imports/resolve?tile=<path>` runs a look-up with that tile's scope,
      so its own sign-in applies; for who may change the tile's import
      settings, never a tile's credential.

- **D297 — Imported tiles' sources follow Go's module semantics: one
  short form in the field, the host asked where its repository ends, a
  repository that moved followed hop by hop** (2026-12-07; the owner's
  answers to round 1, spec-2 §D297; builder page `docs/imported-tiles.md`
  §Importing one and §Which hosts, wire `docs/protocol/imports.md`). The
  owner, on "two kinds of host are no longer imported from": *"I'd follow
  go-mod semantics and allow git/https .. .git paste on frontend that is
  normalised into gomod-ish path on frontend"*.
  - **One canonical form, `host/path[/folder][@ref]`, in the field.**
    `web/import-canonical.js` `canonicalSource` (re-exported by
    `import-model.js`) is Parse's canonical spec written in JS: a pasted
    `https://` or `git://` address, with or without `.git`, a trailing
    slash, `www.` on a known host, an upper-case host, becomes the text
    xbind records; known hosts drop `.git`, elsewhere `.git` or `//` stays
    where the repository ends. The create dialog and Follow a git
    repository… shape their field on a paste at once and when typing
    pauses (`Lookup`'s `shape` hook — never per key), the caret kept, the
    hint line saying `Shown the short way: …`, and the look-up asks for
    the short form. Left as typed: ssh and scp addresses, `http://`,
    browser addresses (xbind finds their branch and folder), anything with
    a query, a credential, a bracketed IPv6 host or a `git://` port (the
    daemon's, not https's), anything Parse refuses — xbind answers those
    with its own sentence. Go and JS are held to one table
    (`internal/gitsrc/testdata/canonical.json`): the Go test proves Parse
    reads every short form exactly as it reads what was typed (same
    repositories, folders, specs, ref), the JS test that the function
    answers the table and that a short form is a fixed point. Writing the
    table found a latent fault of D288's spec rule: a folder that starts
    like a page of its host (`github.com/acme/tiles//tree/x`), one holding
    a `.git` of its own, or a known host's path that isn't owner/repo was
    written without its `//` and read back as something else; the rule
    now keeps `//` there (`TestSpecReadsBack`). Two calls beyond the brief:
    an unmarked https path on an unknown host is shortened too — only its
    scheme, trailing slash and host case go, which Parse reads the same
    way (the table proves it) — rather than left alone; and a `git://`
    address becomes the https one (as spec-2 says) with a **Keep git://**
    button on the line, because the field would otherwise make a git://
    source on a host an admin allows impossible to type; the line
    is shown on every rewrite, not only the first, since it carries that
    way back. There was no third source field ("Change…" of the Source
    section changes what an import follows, by a select).
  - **Where the repository ends is asked as `go get` asks**
    (`internal/gitsrc/discover.go`). For a path on a host that isn't a
    known one, typed without `.git` or `//` (`Candidate.discover`),
    Resolve first reads `https://<path>?go-get=1` by Go's own rules,
    ported from `cmd/go/internal/vcs`: the tags before `</head>`/`<body>`,
    read leniently; 3 or 4 fields (Go 1.25's subdirectory); one tag whose
    prefix is the path or its leading whole segments; a shorter prefix
    confirmed by its own page (Go's guard against `uni.edu/bob` speaking
    for `uni.edu`); a subdirectory without a leading `/` or `-`; XML
    prologs in UTF-8 or ASCII only, as Go. Then xbind's own: `mod` is
    ignored, the vcs must be git, the repository an `https://` address
    Parse reads as one repository, on a host `reach` lets imports reach.
    The source's spec is the path as typed (a vanity path stays what
    people read), its `url` the repository's, its folder the
    subdirectory and the rest. Any failure — no page, no tag, another
    path's tag, a slow or huge page, a hop of its redirects that isn't
    https or isn't a host xbind may dial — is no answer: the probes run
    as before (discovery widens and shortens, it never fails a look-up
    that worked before). The exception is a page that names a repository
    on a host imports may not reach: that is the answer, `The page at X
    names its repository at Y, which is not a host imports may reach. …`
    (`ErrPrivateHost` kept, so the dialogs' admin line and the allow
    list's marker find it). A discovered repository git then can't read is
    reported as git's failure, not probed around: the page was the host's
    word. It counts as part of the one dial its look-up already is.
  - **xbind's own requests** (`internal/gitsrc/web.go`): the page and a
    move's hops are not git's, so they get a client of their own — no
    proxy from the environment, no cookie jar, no credential, no redirect
    followed by the client (each hop is judged by its caller), at most
    1 MiB read, 10 s, 64 KiB of headers. Every connection is judged
    twice: the host's name and every address it resolves to before
    anything is dialed, then the address the socket actually connects to
    in the dialer's `Control`. The judge is one seam, `Remote.mayDial(host,
    addrs)` — today "private hosts allowed, or every address public" —
    whose body the allow list's `hostAllowed` (built beside this, round
    2) replaces at the merge. Rejected: `internal/webfetch`'s `Fetcher` —
    its `Fetch` turns a body into text
    and its address rule is the workspace agent's (public addresses only,
    the host's own refused, no notion of an allowed name), and its `Dial`
    judges an address without the name an allow list is about.
  - **A repository that moved is followed by xbind, hop by hop**
    (`internal/gitsrc/moved.go`). git's `http.followRedirects` stays
    false: D293 turned it off because a far end could aim the daemon at
    an internal host and git would print its error page. When a run
    reports a redirect, xbind asks what git asked, `GET
    <url>/info/refs?service=git-upload-pack`, itself, reads the status
    and `Location` and never the body, and takes the address in front of
    `/info/refs?service=git-upload-pack` (git's own rule for a redirect it
    follows; any other shape is "isn't a git repository's"), which Parse
    must read as one repository. At most 5 hops; each over https — an
    `http://` address may stay `http://` on its own host, which is no less
    safe than what was typed (round 2 admits such a source only on an
    allowed host); each host through `reach`; none twice. Then git runs
    again on the final address, redirects still off. `talk` is the one
    place every run that talks to a remote goes through (`lsRemote` and
    `fetch`: the probes, Resolve, Heads — the daily check of a renamed
    repository works — Fetch, Publishes, pins), and an operation
    (`withMoves`) follows once for all its runs. Not a cache across
    operations: the next operation asks again, so a redirect that changes,
    or a host rule an admin changes, is seen at once. The record keeps the
    address typed; `Resolved.MovedTo`/`Heads.MovedTo` say where it answers
    now, which the resolve answer and the import's item (`movedTo`, from
    `state.movedTo`, the last check's word) carry, and the Source section
    (a quiet line under Repository), the dialogs' card and `bx import
    status` say. D293's one retry with `.git` is a case of this: a move
    that only puts `.git` on the address on the same host records the
    source by that name, as before, and is not called a move. What can't
    be followed keeps the redirect's sentence with why (more than 5 hops;
    a hop over http or another scheme; a hop into this server's network,
    in the host rule's own words; a circle; a `Location` of another
    shape; a host that doesn't redirect xbind's own request). The final
    address is what the run is handed (`run.net`), so the sign-ins' rule
    (round 2) that a sign-in goes only to the host it was made for is
    judged where git is started, against the address actually dialed;
    xbind's own hop requests carry no credential at all. Rejected:
    `followRedirects=initial` (git would follow where the far end says,
    unjudged); following in Resolve alone (the daily check of a renamed
    repository would fail).
  - **Hosts that serve plain files stay refused — unlike Go.** `go get`
    fetches from a "dumb" HTTP git host; xbind doesn't, because git
    checks nothing of what such a host sends (no `fsck`), which is how a
    tree other than the one the dialog showed got in during the review
    (D293). Its sentence no longer says "https or ssh" — an ssh key is the
    server admin's to give — but to import from an address a git server
    answers for, or to ask whoever runs the host. Other things Go does
    that xbind doesn't: insecure schemes on request (`GOINSECURE`) are
    the allow list of hosts instead (round 2); `mod` (a module proxy isn't
    a repository); vcs other than git.
  - **2026-12-07, after the second review of round 2** (V2,
    `review-r2-v2.md`, 14 findings; track F2). The review found that a
    moved repository was followed silently while the record kept the old
    name: an address somebody left can be registered again, and whoever
    registers it then feeds the tile code nobody looked at — installed
    unattended after the wait, with nothing said (and a workspace sign-in
    chosen by the final address could be steered at a private repository
    of the workspace's org). **Point 3 is now: xbind follows a redirect to
    look, never to install unseen, and a record never keeps an address
    that redirects** (this supersedes spec-2.md's point 3 and the
    paragraph above where they differ). A look-up (`Resolve`: the dry
    runs and acts of create and attach) follows the chain as built and
    answers where it ends — `source` that address in its canonical form,
    `movedFrom` what was typed — and that is what create and attach
    record. Every other operation on an import's own address (`Heads`,
    `Fetch`, `Publishes`; `talk` outside a look-up) follows the chain only
    to say where it leads and ends with `ErrMoved`: no git run, no
    sign-in, no fetch there. The service holds such an import
    (`state.moved {to, url, since, from}`): nothing installs (Candidate,
    Pending, Decide, and every act that would — Update, a changed follow,
    a fetch for the diff — refuse `repository-moved`), checks go on
    observing nothing as installable and starting no wait, and the
    managers are told once through the review's channel (alert and push
    `import-moved`). **Follow it there** is one act, `POST /imports/moved
    {tile, to}` under the dial gate, for who may change the tile's import
    settings: the chain resolved again must end at `to` (else 409 `moved`
    naming where it ends now, as attach's look-again), the new address
    must answer, and `deployments.MoveImport` rewrites the record's spec
    and URL alone — what it follows, the policy, a hold, the history
    kept — and keeps the old spec in `import.movedFrom` (at most 8, only
    MoveImport writes it), which `ImportRan` counts as the import's own so
    a roll back reaches what it ran there, and nothing else does; a tile
    sign-in for the old host is dropped when the host changes
    (`gitauth.TileHost`, with a note). The old address answering by
    itself again while the move was never followed stays held (`again`)
    with its own sentence — someone else may hold that name now — and two
    acts: Follow the new address, or **Stay** (`{tile, stay: true}`, 409
    while it still redirects). A redirect that only puts `.git` on the same
    address is no move. `bx import status` says it, `bx import moved
    <tile> [--stay]` acts. Rejected: following and recording the move
    automatically on the first check (the record would follow whatever a
    redirect says from then on, the same hole one hop later); a "trust
    redirects" switch.
    The other findings, as decided: a host a page or a redirect named is
    refused with marker `named-host` and a sentence that says who named
    it, and no client offers the one-click allow for it (only for a host
    the person typed); "public" is one test, `webfetch.PublicAddr` (NAT64,
    6to4, Teredo, IPv4-compatible, site-local, reserved, benchmarking,
    documentation refused), at least as strict as the relay's; a far
    end's host reaches a sentence only when it reads as a host name; one
    look-up makes at most 12 requests of xbind's own and takes at most
    90 s, discovery, hops and their git runs together; POST /imports
    binds the commit the look-up showed (409 `moved`, the dialog and `bx
    import` look again); a named sign-in is judged by the address the
    look-up ended at; a host the Go-style form can't carry (no dot and no
    port, or a bracketed address) keeps its `https://` address as its spec
    (Go's and the JS rule alike, never suggesting `github.com/<host>`; the
    review's fuzz, rerun over 600k texts, reports no class), an `@` that names nothing is refused, and a
    known host's deeper path whose third segment is a page word keeps its
    `//`; an agent's import and follow lines are applied `exact` — the
    look-up must end on the repository the line showed, else 409
    `elsewhere` and the person goes to the create dialog — and the line
    says when the host may hand the repository elsewhere; a chosen line
    carrying notes needs the client's `knows: "notes"`. The numeric
    spellings of an address (`127.1`, `2130706433`) a page or a hop may
    name are the first review's strict host reader's (track F1); F2's
    tests for the far-end part skip on them until it lands.
  - **2026-12-07, the run against real hosts (`smoke-real-3.md`).** Asked
    directly, github.com and gitlab.com do not redirect git for a renamed
    repository: the old address answers 200 by itself (GitHub: two
    repositories renamed years ago; GitLab: one), and only the bare
    address without `.git` (GitLab) or `www.` (GitHub) redirects. So the
    rule above is for hosts that do redirect — a server that moved, a
    name that changed — and xbind does not see a rename on the two
    largest hosts at all; an old name taken later answers there with
    whatever its new holder publishes, as for every tool that names a
    repository by its address. What stands in the way is the day's wait
    and notify. Asking a host's own API whether a name still means the
    same repository is not built. docs/imported-tiles.md says this to the
    person who renames a repository. Also from that run: a look-up whose
    redirect ends on the same canonical name (`www.github.com` to
    `github.com`) records the address that answers and says nothing of a
    move.

- **D298 — An early loading indicator: drawn by theme.css on the page's
  undefined root element, its second line from a small module** (2026-12-08;
  the owner: "on slow links like 1Mbps some loading indicator loading early
  would be nice", and no compression work). At 1 Mbps the person looked at
  an empty page for ~20 s while the shell's 136-file module graph arrived.
  - **CSS, in `/vendor/theme.css`**, so every existing workspace gets it
    without a scaffold update (its root page links the sheet, and an
    upgrade never rewrites a workspace's scaffold, docs/compat.md): `bx-shell:not(:defined)`, and xbind's six pages' root elements as
    the body's child, draw a short accent bar (static under reduced motion)
    over "Loading the workspace…" ("Loading…" on xbind's pages), fixed and
    centred, from the first paint. The undefined shell takes the box and
    canvas colour its own `:host` has had since v0.3 (`display: block;
    height: 100vh`, `--bx-bg`), so nothing moves when it is defined, and
    the page no longer flashes the body's panel colour first. Type
    selectors only: a tile document using none of them never matches;
    xbind's pages' elements are scoped to the body's child because
    `<bx-agent-dock>` is also a part of the shell.
  - **The second line, `/vendor/bx-boot.js`**: 2 s after the navigation
    began, in a top-level document whose root element is still undefined
    and drawn, "Still loading on a slow connection" and how much has
    arrived (resource timing's transferSize, else encodedBodySize, else a
    file count) as an element of its own, updated each second; gone, with
    its timer and observer, at `whenDefined`. The element itself is never
    touched (lit's upgrade is untouched); the line is a fixed sibling.
    `xbin-client.js` imports it for an undefined top-level `<bx-shell>`
    (xbin-client is the first module to run: it has no static imports and
    precedes the shell's script); xbind's pages, which get no injection,
    load it before their own module. A dynamic import rather than code in
    xbin-client: the client is in every tile document and this is for one.
    Measured at 1 Mbps (CDP throttling, 40 ms): the indicator by 0.93 s,
    the line at 2.0 s, the shell at 21.4 s.
  - **A page that never starts** (a shell module that fails to load or
    throws — the self-modifying workspace's own failure) would otherwise
    say "still loading" forever: 5 s after the load event with the element
    still undefined (every root element is defined synchronously by its
    module), `<html data-bx-boot="failed">` turns the indicator into "The
    workspace didn't start" (the bar stops, in the danger colour) and the
    line says the browser's console says why.
  - Rejected: a placeholder in `workspace-template/root/index.html` (never
    reaches an existing workspace); a determinate progress bar (the graph's
    size isn't known up front); compression, bundling, lazy loading (the
    owner: not now).

- **D299 — Cache validators: never re-download bytes that did not change,
  never serve stale ones** (2026-12-08; the owner: "seems we don't have
  great frontend cache hints?"). Everything under `/c/` was `no-store`, so
  the shell (35 files, 600 KB) and every tile's files were downloaded in
  full on every load; `/xbin/*` pages said `no-cache` with no validator;
  `/docs/` had neither.
  - **`/c/` files that are not documents**, on every plane (legacy, the
    strict modes, the asset-token plane, tile origins, pinned and
    deployment code): `Cache-Control: private, no-cache`, a strong `ETag`
    of the bytes served (SHA-256's first 128 bits, as `/vendor/`'s), `Vary:
    Origin` (a sandboxed frame's `Origin: null` gets CORS headers the
    page's own load doesn't), and `If-None-Match` answered 304 by
    `http.ServeContent`. One function writes it (`serveTileFile`), at the
    one place each plane wrote its 200 — after every gate, redirect and
    header — so a refused, redirected or missing request gets that answer
    and never a 304 or an ETag, and the 304 carries the 200's headers
    (sandbox CSP, nosniff, the asset plane's referrer policy). Content-true
    by construction: the file is read once (up to `revalidateMax`, 1 MiB),
    hashed, and those same bytes are served or the 304 is; larger files,
    or one that grew past the bound since its stat, keep today's no-store
    stream. Last-Modified is still sent but never answers a 304 (the
    content is served with a zero modtime). Documents (injected and
    `inject: false`), the generated native documents, redirects and
    refusals stay `no-store`: a document holds a frame token minted for
    its request.
  - **`/xbin/*` pages and `/docs/`**: `no-cache` as before plus the strong
    ETag of the bytes written — the docs viewer carries the person's
    appearance, so its ETag is theirs; a `.md` URL without `?raw=1`
    answers by Accept (`Vary: Accept`).
  - Measured (harness cacheHints, the seeded workspace): a cold load moves
    4.24 MiB, the second 0.77 MiB — `/c/shell/` 598 → 6.5 KiB, `/vendor/`
    2.24 MiB → 34 KiB; most of what is left is one API answer
    (`/api/xbin/openapi.json`, 638 KiB, an API: out of scope). At 1 Mbps
    (40 ms) the second load's shell is up in 1.9 s instead of 6.6 s. A
    changed shell file comes back alone, 200, at once.
  - Rejected: **immutable versioned module URLs** (or an import-map remap
    to them): one module reachable under two URLs is evaluated twice —
    custom elements defined twice — and docs/compat.md freezes shipped
    URLs; **validators keyed on size/mtime/inode** (a hash cache by stat):
    this project was bitten by exactly that (inode reuse on btrfs, a
    same-size write within the timestamp's grain), and the read is
    bounded anyway; **`max-age` on any frozen URL**: a live system shows
    an edit on the next load; a service worker (a second cache to keep
    right).
  - **Two things that follow from it.** `GET /api/xbin/openapi.json` (638
    KiB, the same for every caller of one xbind, fetched by the API-docs
    tile every time it is shown) was `no-store`: it is encoded once and
    answered `private, no-cache` under its bytes' ETag. And since a
    browser now KEEPS a tile's files (to revalidate them, which a signed
    out browser cannot), a sign-out answers `Clear-Site-Data: "cache"`:
    what a person could read does not stay on a shared machine after they
    sign out. Ending a view-as clears nothing (the admin is still signed
    in). Browsers act on the header over https only; over plain http the
    files stay until the cache evicts them, as `/vendor/`'s always did.
  - **Kept only where a sign-out can take it back (the batch's security
    review, F3).** `Clear-Site-Data` is the answering origin's. So
    `serveTileFile` takes `keep`: a file on a tile's own origin
    (`--tile-assets=origins`: the workspace origin's sign-out never reaches
    `t-<id>.<tiles-domain>`) and a file on the asset-token plane (the token
    is in the path, so each document load has new addresses — nothing would
    ever be revalidated, the files would only pile up) stay `no-store`,
    streamed, exactly as before. And a session that ends without `/logout`
    (it expired; "sign out everywhere") never sent the header: the sign-in
    page sends it too when a browser reaches it with no live session — on
    the page's own navigation only (`Sec-Fetch-Dest: document`), so another
    site's embedded request for `/login` cannot empty this origin's cache.
- **D300 — Which coding agent a tile agent opens on when nobody named
  one: one the person is signed in to, else one the workspace's model
  serves, OpenCode first; and the workspace agent is told which are
  ready** (2026-12-09; the owner: "The workspace agent should know which
  tile agent to select, eg in demo env where xbin llm is provided the
  workspace agent should select opencode (which has xbin-provided llm
  pre-setup), but when there is already user login to eg Claude Code the
  workspace agent should then select claude — seems mostly it needs some
  context and instructions"). RESOLVED.
  - **The rule is xbind's, deterministic** (`defaultHarness`,
    internal/server/delegatesessions.go), read by everything that fills a
    start that names no coding agent: a request's preview, an unasked
    start, a plan's start line, the approval's preselection (`startPick`)
    and `GET /delegate/start-defaults`. Among the harnesses the tile's
    rules allow (`SessionAllows` filters first, unchanged), in catalog
    order: (1) one the person's preference lets start unasked; (2) the
    first that would run on the person's own sign-in — `signIn "own"` (the
    login an agent session last saw in the home a session there mounts;
    never where a rule gives the harness the connector: `startSignIn` says
    "connector" then, and a forced row is never "own") or `signInOffered`
    (a saved sign-in the start's approval offers, D268); (3) the first the
    workspace's connector serves (`noSignIn`), in `connectorFirst`'s order
    (`["opencode"]`) and then the catalog's; (4) the first allowed. The
    person's choice remembered for the tile and their preference (D250)
    still win over all of it. Before, (2) and (3) were "the first allowed
    unless it can't run, then the first the connector serves in catalog
    order": Codex on a connector-only workspace, and Claude Code with a
    sign-in prompt for someone signed in to Codex alone.
  - **Why OpenCode first among the connector's.** xbin sets OpenCode up for
    the connector (sdk/acp's opencodeConnector: the connector declared as
    a provider, its models listed) and it runs any model the connector
    offers as that model; Codex is shaped for OpenAI's Responses models
    and Claude Code for Anthropic's (which the connector doesn't serve
    today). A named, one-entry list beside the rule rather than a catalog
    reorder or a flag on the provider: the order is the default rule's
    preference, not a fact of the coding agent, and sdk/acp's exported
    catalog order is what every list shows.
  - **A saved sign-in counts as signed in.** A start the agent files is
    approved by the person, and the approval names their saved sign-in
    (approving accepts it, D268), so the default lands where their sign-in
    is; this amends the D230 test's "the default stays the connector's"
    once a sign-in is saved. A start under "start without asking" never
    carries one and is decided by (1).
  - **The workspace agent is told, and still doesn't choose.**
    `GET /delegate/start-defaults` without `?tile=` answers the same facts
    for no tile: the workspace's rules alone, the connector as it serves
    the person, the logins seen in their own home, a saved sign-in as an
    approval on a tile of their own (nobody else changes it) would offer
    it (`SigninForPlanned` with such a source), no `chosen`. Authorisation
    is the route's (`dRead`, the person's agent); it says nothing a tile's
    answer doesn't (no sign-in id or label). Each turn's context gets a
    "Coding agents" passage from it (ws_coding_agents.go: the default and
    each one's state — ready on the person's sign-in, ready on the
    workspace's model, ready with a saved sign-in on approval, needs a
    sign-in), at most six lines, read at most every `wsConnFresh` (60 s,
    a failure too) and left out when xbind doesn't answer. The static
    prompt, `tile_agent_start`'s `harness`, `tile_agent_brief` and
    `plan_propose`'s start line say the rule in a clause, keep "their pick
    wins" and "name one only when your person asked", and say that when
    the one asked for needs a sign-in while another is ready, the agent
    tells them before it files. A brief's or a start's answer says why
    xbin picked ("xbin's pick: one your person is signed in to" / "the
    workspace's model serves it").
  - **Rejected.** Letting the model choose the coding agent: it can't see
    sign-ins, and a wrong pick costs a sign-in prompt or a refused start —
    xbind has the facts and decides the same way for every client.
    Reordering the catalog (OpenCode first): it would move every picker's
    order and the person's own `+` launcher, and put OpenCode ahead of a
    coding agent the person is signed in to. Showing the resolved default
    in Preferences ("Sessions my workspace agent starts"): the person's
    page has no read of their agent's start defaults; left for later.
- **D301 — A tile says that a coding agent is working on it, and that its
  page is loading: a strip of xbin's chrome under the tile's page, drawn by
  `<bx-frame>`** (2026-12-08; the owner: *"when a workspace agent starts an
  agent on a tile that's not exactly apparent; Not ideal in onboarding flows
  where one of the first things a new person would do presumably is to ask
  the workspace agent to create a tile that does something, and the user
  would just see the starter template tile until the tile agent writes some
  frontend eventually; Would be better that if a tile has an agent working
  in the background and the tile is opened there should be some visual on
  the agent"*; builder pages `docs/elements.md` §`<bx-frame>` (the agent
  note, the loading bar), `docs/workspace-agent.md` §Using it; code
  `web/frame-agent-note.js`).
  - **What.** While one of the viewer's own coding-agent sessions on a tile
    works, waits for them, or has just finished, the tile's frame draws a
    28 px strip along its bottom edge: the coding agent's catalog name, its
    state in words, *started by your workspace agent* (origin `agent`), its
    last line, a count when several have something to say, a button that
    opens the tile window on that session (`open({session})`, as the
    shell's `bx-open-session` route does) and ×. It hides while the window
    shows that session. Separately, while the iframe's document has not
    fired `load`, a 2 px indeterminate bar at the frame's top edge, shown
    only past 300 ms (a CSS animation delay, no timer).
  - **The contract** (what the app is to say the same way). Per session,
    from `GET /term/sessions?cwd=<tile>&compact=1` rows (kind `agent`: the
    caller's own) patched by `term` op `status` `{status, pending,
    questions, turn, needsSignin}`, the first that holds:
    `exited` → nothing; `needsSignin` → *needs you to sign in*, **Sign
    in**; `waiting_permission`, or `pending + questions > 0` → *needs your
    answer*, **Answer**; `running | starting | cancelling` → *is working on
    this tile*, **Open**; `error` after it worked → *failed*, **Open**,
    until dismissed; `idle` after it worked → *finished*, **Open**, for a
    minute or until the window is opened on it or it is dismissed. "After it
    worked" means seen `running`, `cancelling`, `waiting_permission` or
    with a request waiting since the page first saw it or last acknowledged
    it, or its `turn` moved past the count then — so a session that only
    started and idles, or one that finished before the page opened, says
    nothing. Order: needs you, failed, working, finished; "N agents" counts
    those shown. The last line is the row's `last`.
  - **Why chrome, not the tile's page.** The page is the tile's: a fresh
    tile shows the Starter's page, and whatever it shows next is the coding
    agent's own work in progress — xbin can't write into it, and a tile must
    not be able to draw or hide what xbin says about who works on it. So the
    strip is outside the iframe, and the iframe is shorter by it (never an
    overlay on the page's bottom, which would hide the tile's own controls).
  - **Why in `<bx-frame>`, not the scaffold's card title bar.** Existing
    workspaces keep their own shell scaffold (`shell/` is never rewritten by
    an upgrade, docs/compat.md); `bx-frame` is served by xbind, so every
    workspace gets the strip with the release — in every layout the shell
    has (canvas, Tiled, Document mode, fixed width, floats, a small card),
    in a tile shown twice, and wherever a page embeds a frame. The title bar
    has no room for a sentence either.
  - **How it stays cheap.** One store per tile on the page, shared by its
    frames (what one acknowledges, both do); seeded only when the frame's
    own restore listed an agent session; the listing again on the
    directory's other ops, and for the last line on a status and every 4 s
    while a session works, the frame intersects the viewport and the browser
    tab is visible. A status for an id no listing has (an admin hears every
    person's) asks once and is then ignored. No server change: every field
    was already in the compact listing and the status event.
  - **Rejected.** Following each session's `session.<id>` events for the
    last line (a subscription per session per frame, for a line the compact
    listing already keeps); a toast or the sidebar as the only signal (not
    on the tile the person is looking at); a timer for the loading bar's
    delay (CSS does it, and nothing is left running when the load is
    quick); persisting a dismissal (a new state must show again; the state
    is the server's). The iOS app's tile screen: below.
  - **iOS** (2026-12-09; the owner: *"if a tile has an agent working in the
    background and the tile is opened there should be some visual on the
    agent to get the user some understanding that something is happening
    in the background"*). The rule is one pure function in XbinTerm
    (`TileAgentNote.state`), its bookkeeping a value (`TileAgentNoteStore`:
    the order first listed, a status newer than the listing's question
    keeps its word, an early status lands with its listing, an id no
    listing has after one is another person's), held to the harness pass's
    cases on Linux (`TileAgentNoteTests`). `TileScreen` (a web page or a
    native view) puts a strip of the app's chrome under the tile in a stack
    — the tile is shorter by it, never overlaid: the coding agent's catalog
    name and the state's words (the short word where both don't fit),
    *started by your workspace agent* and the last line on a second line
    where there is room (at accessibility text sizes the words wrap and the
    buttons go under them), "N agents", the button, ×; the warning tone
    while it waits, a moving line on its top edge while it works. The button
    opens the session by the app's existing route for a tile agent's
    session, `.agent(cwd:session:)` — the inbox's, the workspace agent's
    cards', the pushes' — which takes the tile's panel's place. One note a
    tile a workspace, kept while the app runs (a dismissal and a finish
    seen stay; two windows share it): the compact listing when a strip
    appears and the session list has an agent there, on the directory's
    ops, on a status (the last line), every 4 s while one works and the
    strip is in front with the app active, and after an events-socket gap;
    a finished session an agent screen shows (iPad side by side) is seen.
    VoiceOver hears the name and the words when the strip comes or its
    state changes; the button says "Open Claude Code on Notes" (the tile's
    title: the web's label has the path, which reads badly aloud). The
    sessions badge on Home's rows and a screen's cards: `TileSessions.busy`
    follows the rule's *working* (cancelling counts now) and is drawn — a
    square in the agents' colour that breathes before the glyph and the
    badge's edge in it; still under Reduce Motion and under the UI tests
    (a repeating animation keeps XCUITest from ever idling); one that waits
    still turns the badge to the accent. VoiceOver: "…, 1 working".
    Rejected: the web's 28 px (a touch target is 44 pt: the strip is 48 pt
    and scales with the text); `safeAreaInset` (the web view ignores the
    bottom safe area, so the page would run under the strip); the tile's
    sessions screen as the button's target (a second route to an agent
    session); the full session list for `turn` and `last` (the compact
    listing a tile is what the web reads, and only while a strip shows).
- **D302 — The workspace agent's approvals: at the end of the turn that
  filed them in the transcript, and the pending one in the dock's foot,
  where the input is — drawn by xbin's chrome, never by the page**
  (2026-12-08; batch 2026-12-08 T4; builder page `docs/workspace-agent.md`,
  wire `docs/protocol/delegation.md` §The chrome, the template's `API.md`
  §Workspace mode).
  - **The owner's words.** "When a workspace agent does a toolcall which
    generates an approval, the approvals scroll with the conversation, and
    generally show up before the workspace agent writes some summary; At
    minimum approvals should appear at the bottom of the turn, not at
    toolcall, and ideally would take over input, such that approval must be
    dealt with right there - I guess keeping input as 'dismiss and do
    something else'". With his standing principle (2026-12-05): least
    manual interaction, one click to accept.
  - **What.** (A) `compose()` (`ws/place.js`; the web page and the native
    tree alike) places a request, a plan of admin changes and a brief after
    the last line of the turn whose call filed them — a turn ends at the
    person's next message or xbin's `[workspace updates — …]` —, at the
    tail while that turn still runs (always below what the agent has
    written), in the order the turn filed them; a decided one stays where
    it waited; the filing call's row draws nothing; a tile agent rides
    after its request. `ask_user` and the steps plan are unchanged. The
    marker is a quiet line and **Show it**, no arrow. `compose()` returns
    `waits` (xbind's ids of what waits here, oldest first), the store
    `waits()`. (B) The page posts `xbin:agent-waits {ids, busy, draft}`;
    the dock keeps the ids its own reading of xbind lists as waiting for
    the person and shows them in `<bx-agent-foot>`, a region of the dock
    below the frame: a **strip** (what waits as xbind names it, Review)
    while the turn runs, over a draft, once set aside or under another
    overlay; else **expanded** — the request in `<bx-agent-approve docked>`
    or the plan in `<bx-agent-changes docked>` (Open full review for the
    dialog), xbind's reading by id, and "Or tell your agent what to do
    instead…" under it — it sets what waits there aside (a strip) and gives
    the page's composer the caret; Esc sets one aside and shows the next.
    The dock tells the page `xbin:agent-docked
    {expanded, focus?}` and the page hides its composer meanwhile (its
    placeholder "Or ask for something else…" while something waits). The
    marker and `review()` of an item in view show it in the foot; Review
    all, the tray and the lists keep the sheet and the dialog. After a
    decision the next one there is shown.
  - **Plans: the full review docked, not the summary fallback.** The
    review is the same element with a `docked` presentation — no scrim, not
    modal, the dock's width (a container query puts before and after one
    above the other under 560 px), at most ~78 % of the dock, scrolling
    inside — and the same ticks, warnings, notes, Change…, sign-in lines,
    Reject, Ask for changes, armed Apply and recent-sign-in step: nothing
    of it needed a rewrite at 360–720 px (screenshots at 380 and 560). The
    ticks and picks the person changed carry into Open full review as they
    do across a sign-in (sessionStorage); a start line's sign-in answers
    start again there from xbind's defaults, all shown. After Apply the foot keeps it until it closes itself, so D281's
    hand-over (`bx-agent-created`) fires as from the dialog.
  - **Why the chrome draws it (D232 unchanged).** The page renders what a
    model wrote: it may say which ids wait and two booleans, nothing more.
    The sheet hung from the top of the dock over the header because that is
    a region the frame cannot draw in; the foot is likewise a region of the
    dock the frame cannot draw in — the frame ends where it begins.
  - **The rules (each asserted: hack/agent-foot.test.mjs, the
    approvalDock pass).** S1 the foot is chrome DOM below the frame;
    nothing approving overlaps it. S2 only xbind's reading is shown: ids
    are intersected with xbind's lists and read by id; a malformed message
    is none. S3 every expand is a new element, armed from its appearance
    (600 ms, the person's own click, uncovered, never Enter) — when the
    page's turn ended too —, re-armed when what it lists changes; and
    nothing arms UNSEEN (below). S4
    appearing never moves focus onto Allow or Apply: focus in the page
    goes to the approval's heading, where Enter and Space decide nothing.
    S5 no auto-expand over a draft (a message the person sends counts as a
    running turn until the run says so). S6 decisions go through the
    components' own calls. S7 setting aside, sending a message, closing
    the dock decide nothing. S8 `/xbin/agent` and a narrow window are the
    same code path.
  - **Nothing arms unseen (the batch's security review, F1 — confirmed
    with a pass that allowed a request 6 ms after the dock appeared).** The
    600 ms were a timer from the element's creation, and the foot expanded
    inside a closed (`display: none`) dock: an approval nobody had asked to
    see was live the moment the dock opened — by the person, or by the
    page's own `xbin:agent-open-request`, which on a narrow screen (the
    dock is the whole page, and the page can have the shell close it with
    `xbin:open-session`) needed no act of the person at all. The same
    clock ran with the tab hidden or the window behind another, so the
    click that brought the window back met a live Allow; and the older
    sheet had the narrow-screen case too. Now: (1) the foot shows nothing
    while the dock is closed (`_items()`), so what it draws on opening is
    new, and armed from then; (2) `agent-armed.js` keeps the person's
    attention — `settled()`: the document visible and focused, and no
    panel of approvals opened, for the arming time; `unsettle()`: the dock
    calls it when it opens; a return of visibility or focus does it too —
    and `uncovered()`, which EVERY widening control asks at the click (the
    sheet, the plan's review, the tray's rows and bar, the permission
    cards, "Trust this tile", a dialog's armed buttons), is false until
    settled; (3) each of those components re-arms itself on `onUnsettled`,
    so a control never looks ready while it is not. The pass
    `approvalUnseen` is the review's proof turned around: each attack
    allows nothing, then the same click at the same spot allows once the
    approval has been in view for the arming time. Also from the review
    (F2): a plan's review closed with Esc or ✕ while it says it is closing
    reports `applied`, never `later` — the foot no longer holds an applied
    plan open with its tiles not handed over (D281).
  - **Rejected.** The page drawing Allow (D232: never). Blocking the
    model's turn on the request (the turn ends with its summary; the
    decision comes back as an update). A second composer in the chrome
    (the page's composer is the only one: the foot's input-like control
    hands the caret back to it). Retrying a failed start in the foot (it
    stays the tray's Try again).
  - **iOS** (2026-12-09). The native view docks the same thing with the
    app's means: `request` rev 2 (`dock`, `more`, `busy`; an additive
    revision of the existing trusted node, not a new kind). `composerTpl()`
    places, right before the `composer`, `<request id kind dock more busy/>`
    for the first of `store.waits()` — only where the app has rev 2 (an
    older app's tree would not validate; it keeps the card in the
    transcript alone) and not while paused — and the composer's placeholder
    is "Or ask for something else…" meanwhile. `ScreenLayout` docks such a
    node above the composer (the bottom inset, in the screen's order); the
    app draws it (`AgentRequestDock`, `agent-request-dock:<id>`) from its
    own reading of the id, worded as the transcript's card: expanded — what
    waits, when it was asked and when it expires (each its own element, no
    "·"), **Review…** and **Not now** — or, while the turn runs or once set
    aside, one quiet line with Review…. Its card in the transcript carries
    `docked` (rev 2) meanwhile and is a quiet line there — the shield,
    "Waiting for your approval", what waits — with no button of its own: one
    Review… on screen, the dock's, which keeps it after Not now too. The
    full card returns where nothing docks it: an older app, the second and
    later that wait, a paused agent, and once it is decided. Review… opens
    the app's existing sheet (`scene.review`, its armed Allow and Face ID
    unchanged): the dock has no Allow and no second path to one, and
    presents nothing by itself. Not now is the app's own (kept while it
    runs, per request) and declines nothing; the composer is usable all
    along (the dock sits above it, never in its place). `more` is the
    view's word, held to xbind's lists (never more than they hold besides
    this one: S2); `busy` only chooses the quiet line. Rejected: hiding the
    composer while the approval is expanded, as the web does (on a phone
    the keyboard and the sheet are the whole screen; the composer below
    the dock is the "tell your agent what to do instead" itself); opening
    the sheet by itself when the turn ends (the person's tap opens it, as
    every sheet of the app's); a new trusted node kind for the dock (the
    same request, drawn where the input is). The native brief card's
    marker of a start that waits follows the page's `waitingLine`: "Waiting
    for your approval" as a line of the card and **Show it**, no arrow (the
    card is at the end of its turn: nothing above it to point at).

- **D303 — gzip for what xbind itself serves, to every client that asks:
  whole answers only** (2026-12-11; the owner: "Gzip on http paths makes
  sense to add broadly (seems pretty risk free?)", after D298 left
  compression out at his word). xbind sent everything uncompressed: a cold
  load of the seeded workspace moved 4.15 MiB, and at 1 Mbps the shell
  started 21.6 s after the navigation.
  - **One handler around the whole console handler** (`internal/httpgz`,
    mounted in `Server.Handler` inside the request log, outside every
    gate): a request that names gzip in `Accept-Encoding` gets text and
    JSON answers of 1 KiB to 8 MiB as `Content-Encoding: gzip` — a tile's
    files and documents, `/vendor/`, `/docs/`, xbind's pages, the API.
    Level 5 of compress/flate (3.0 times smaller on the modules xbind
    serves at 120 MB/s a core; level 9: 3.1 times at 36).
  - **It compresses whole answers only**: an answer is held, and when all
    of it is there it is compressed in one go and sent — or it is sent
    exactly as before, by net/http's own rules. Whole is one of two
    things: the handler declared a `Content-Length` and wrote exactly that
    (the answer goes out at its last byte), or it declared none and
    returned — and in both it never flushed. This one rule is what makes
    "risk free" true, and each of its consequences has a test:
    - **a flush is never held back.** A handler that flushes wants its
      client to have what it wrote now: the answer goes out as it is from
      there and is never compressed (the agent event feed, a followed log,
      the LLM relay, a long-poll, a handler that then waits on its
      client). Nothing the wrapper does can keep a client waiting for
      bytes a handler flushed;
    - **a cut answer stays cut.** A handler that writes less than it
      declared (a file whose read fails half-way), or more, gets net/http's
      refusal and a closed connection: the short body never reads as a
      whole file. One that panics has sent nothing;
    - **no part of an answer is on the wire before the rest**, so nothing
      of it can be measured apart; it is one write with its
      `Content-Length`;
    - **what the layer holds is bounded**: a compressor only while it
      compresses (one per core at most, about 1 MiB each), never while a
      client reads; 8 MiB of one answer at most (a longer one streams as
      before, uncopied; a declared length alone takes nothing); and 64 MiB
      for all answers in hand together — held while their handlers write,
      compressed while their clients read — past which answers go out as
      before. Clients that stop reading can pin that much through here
      and no more;
    - a compressed answer is never larger than the plain one (else the
      plain one is sent).
  - **What a tile's backend answers is not compressed.** xbind's reverse
    proxies (to a backend, to a sandbox's port) flush every piece they
    copy, and start with a flush from a timer: through the wrapper an
    answer would be held or not by which goroutine ran first, and an
    answer cannot be told from a stream anyway. They say so up front
    (`httpgz.Pass`), and the answer goes on as it comes; a backend's own
    `Content-Encoding` is passed through. The gateway socket is skipped
    (`auth.OnGateway`: a backend's call stays on this host — and every
    backend in the wild keeps the exact bytes it got); the LLM-only
    listener and the ingress listener are not wrapped.
  - **Left alone besides**: no `Accept-Encoding: gzip` (or `q=0`), `HEAD`,
    `Upgrade` (a WebSocket is never wrapped), `Range` (served from the
    plain bytes; a compressed answer drops `Accept-Ranges`); answers
    without a body, 206, a `Content-Encoding` or `Transfer-Encoding` of
    their own, `Content-Range`, `Cache-Control: no-transform`;
    `text/event-stream` and every type that isn't text or built on it.
  - **What a client decodes is the plain answer.** The status and header
    are fixed when net/http fixes them — at `WriteHeader` or the first
    `Write` — though they are sent later (a held copy; what a handler sets
    afterwards is a trailer at most, as before); a handler that set no
    `Content-Type` gets the one net/http would have sniffed from the same
    bytes; a short answer keeps its `Content-Length`. A test replays 400
    scripted handlers — header, status, writes and flushes in a drawn
    order — through the handler and without it and requires the same
    status, header and bytes, and that an answer is compressed exactly
    when the rule says.
  - **The ETag is the handler's, unchanged**, shared by both forms.
    xbind's ETags name content and clients hand them back — the browser's
    `If-None-Match` (D299), the code API's `rev`, the sandbox file API's
    `ifMatch` — so a rewritten one (`-gzip`, or weakened) would break a
    write that quotes it. Every validated answer is `private` or `no-cache`
    and says `Vary: Accept-Encoding` when compressed.
  - **Length as a side channel (BREACH).** A compressed length depends on
    content, so one answer holding a secret and something its requester
    chose can be made to tell the secret by lengths seen on the wire. What
    keeps another site from asking at all: the session cookie is in the
    header (not compressed), is SameSite, and is dropped from tile
    contexts, so another site has only top-level navigations to ask with;
    a document's frame token is minted per load (a secret that differs
    each time tells nothing); streams — where one party's words could be
    compressed against another's — are never compressed. On top, each
    compressed answer carries 1–64 bytes of filler in its gzip header,
    their count a keyed hash of the content (`padding`, a key per
    process): the same answer always has the same filler, so asking again
    takes nothing off it, and a guess that compresses shorter is hidden by
    a filler that differs from guess to guess. A hurdle, not the defence:
    an attacker who can vary another part of the answer sees new fillers.
  - **Two independent reviews shaped it** (2026-12-11, each finding a
    failing test; both test files are kept in spirit in `whole_test.go`).
    The first form compressed as the handler wrote: a file whose read
    failed half-way decoded as a whole, shorter file; a write past the
    declared length went through; every answer in flight held a 1 MiB
    compressor for as long as its client took, `/vendor/` included, signed
    out; the filler covered only an answer's first flushed piece; a
    proxied answer was compressed or not by a race. The second form held
    whole answers but let an answer with a declared length ignore flushes
    (to compress backends' answers through the flushing proxy): a handler
    waiting on its client after a flush hung; a stalled client pinned up
    to 8 MiB with no bound on how many; a declaration alone allocated
    8 MiB; a filler drawn at random fell to the shortest of a few hundred
    tries. Hence: a flush always means flush, backends' answers are passed
    on, the budget, and the keyed filler.
  - Measured (harness cacheHints, the seeded workspace): a cold load
    4.15 MiB → 1.59 MiB on the wire (`/c/shell/` 598 → 216 KiB, `/vendor/`
    2.2 MiB → 1.0 MiB); the second load 92 KiB. At 1 Mbps (40 ms) the
    shell starts 8.5 s after a cold navigation instead of 21.6; 1.9 s on
    the next, as before. The pass now requires every script and sheet of
    1 KiB or more to arrive gzip (`MEASURE_SLOW=1` prints the timings).
  - Rejected: **compressing as the answer is written**, and **holding an
    answer across its flushes** (above); **compressing backends' answers
    in the wrapper** (above — a later change can do it in the proxy
    itself, which reads the backend's body and can tell when it has all
    of it); **brotli or zstd** (no encoder in the standard library; a
    dependency for a few percent — gzip is what every client asks for);
    **precompressed files in the binary** (covers `/vendor/` only);
    **rewriting the ETag per encoding** (above); **a timer that releases a
    held answer** (it would write the header from another goroutine while
    the handler may be touching its header map); **a switch to turn it
    off** (a client that wants plain bytes doesn't ask for gzip);
    **compressing on the gateway socket** (CPU on both ends of a unix
    socket, and it would change what in-the-wild backends receive).
- **D304 — A temporary demo workspace: nobody is asked for an account or
  a passphrase, and the sign-in link is the demo's key** (2026-12-12; the
  owner: "For temp demo envs (where llm is already preset and we skip llm
  setup screen) can we also have another knob (XBIN_TEMP_DEMO=..) to
  disable user/vault pass setup and pre-setup the env on first login with
  random admin pass and random vault pass, just kept in browser
  localstorage or sth like that?"). A hosted "try it" instance starts with
  a model from the host's file, so the first-run sheet's second page never
  shows (D276); its first page — a username, a password, the vault's
  passphrase twice — was the one thing left between a visitor and the
  workspace.
  - **`XBIN_TEMP_DEMO=on`** (env only; `1` reads as on; anything but
    on/off/1/0 stops the boot; ignored with `--dev` and `--no-auth`, which
    have no first run). Three things change, and only for a workspace the
    demo itself sets up:
    1. **The vault** (`internal/boot/tempdemo.go`): at the first start,
       in a workspace nobody has an account in, xbind makes a passphrase
       (32 random bytes), writes it to `.xbin/demo.json` (0600, on disk
       before the vault is created under it) and creates the vault with
       it; later starts open the vault with it. It is the existing "the host unseals" state as far as the sheet
       and the admin console can tell. `XBIN_VAULT_PASSPHRASE` wins (xbind
       makes none); `--insecure-vault` means no vault; a vault set up
       before, or rekeyed since, stays sealed for its admin — the boot
       goes on; a workspace with accounts and no vault yet gets none made
       (people use it: their vault is not created under a key beside its
       data).
    2. **The account** (`internal/server/firstrun_demo.go`, `POST
       /first-run/demo`): the sheet, seeing `{bootstrap, demo}` from `GET
       /first-run`, draws "Setting up your demo workspace" and makes that
       one call; xbind makes `admin` (an admin, a random password that is
       answered to nobody and kept nowhere) as the workspace's first
       account or not at all (`users.CreateFirst`, decided under the
       store's lock), records its id and its uid in `.xbin/demo.json` and
       swaps the browser's cookie to a session of it. The sheet then ends as always: page 2 where no model is in
       force, the workspace agent for the account, the reload.
    3. **The link**: `/login?token=…` sets a session of that account once
       it exists, so a later visit, another browser or a restart leads to
       the same person (a browser it already signed in keeps its
       session). A browser still holding the token's cookie is in the
       bootstrap state again and the sheet's call takes it there too.
    4. **The link's sessions end with the link** (`internal/auth/link.go`):
       a session opened by 2 or 3 is marked as the link's and carries the
       owner token's generation. Rotating the token drops them all, with
       their frame tokens (a tile's frame never shows the cookie, so only
       ending the session stops it); turning token sign-in off drops them
       where it is switched; and a cookie shown after either is refused.
       Both switches answer 409 to a caller that is itself signed in
       through the link — it would be signed out with the new token still
       on its screen — so its person sets a password, signs in with it and
       acts from there; the host rotates with the token as ever.
  - **What it is safe against.** Nothing here gives the link's holder
    more than they had: the owner token outranks an admin and could always
    make itself an account. The account signed in to is only ever the one
    the demo made (the recorded id and uid; while it is an enabled admin)
    — a workspace whose accounts were made by people is untouched with
    the knob set, even one whose account is called `admin`, even one made
    under that id after the demo's was removed. The route takes
    the token's browser session only, same-origin, like the sheet's swap
    (D237). With token sign-in off the link is refused as everywhere.
  - **What it gives up, said in the docs and at every boot**: whoever has
    the link is the admin, and the vault's key lies in the workspace
    directory beside the data — at-rest encryption protects nothing
    against a copy of the directory. Hence "temporary" in the name.
  - **Not localStorage** (the owner's sketch, his "or sth like that"). The
    secrets would sit where the workspace's own, agent-editable shell code
    can read them (the sheet is xbind's chrome exactly so that no
    workspace code sees a password); a second browser or a cleared one
    would arrive as the token — another identity, without the account's
    agent and home — and after a restart (sessions end, the vault seals)
    the demo would be shut until that one browser came back. Keeping the
    two secrets with xbind and making the link the credential has none of
    these states and needs no code in the sign-in page.
  - **Rejected**: making the account inside `GET /login?token=` (a GET
    that creates accounts, and the sheet's last steps — page 2, the
    workspace agent — would have to be redone server-side); the browser
    generating the password and calling `POST /users` + the swap (a reload
    between the two leaves an account nobody can sign in to); the knob's
    value naming the account (it would sign the link in as a person's
    existing account of that name); `--insecure-vault` semantics for demos
    (homes and resource data would be unencrypted and the workspace would
    not look like a real one); refusing to turn token sign-in off in a
    demo at all (an admin who has set a password and signed in with it
    may want exactly that — only a caller signed in through the link is
    refused); a "demo" marker in the UI (left to the owner: `GET
    /first-run {demo}` is there for it).
  - **An independent review of the first form** (2026-12-12, each finding
    a failing test, kept in `firstrun_demo_more_test.go`, `auth/
    link_test.go`, `users/first_test.go` and `boot/tempdemo_test.go`)
    found no way in for anyone without the link, and four defects in what
    the demo remembered: it knew its account by id alone, and ids are
    given out again — a second admin could remove `admin`, make their own
    under that name and have the link's holder land in it (hence the
    uid); it made the account with `Upsert`, which replaces — an `admin`
    somebody made in that instant was written over (hence `CreateFirst`);
    the link opened ordinary 30-day sessions that outlived a rotated
    token, so a leaked link could not be cut off (hence link sessions,
    and no session per hit of the link); and boot made a vault for any
    workspace without one, people's included (hence "nobody has an
    account in"). It also found the sheet's stuck states: the ordinary
    form drawn when another tab had signed the browser in meanwhile (now
    the page reloads), a lost answer after the swap (now found by asking
    who the browser is), a 409 with no way out (now the workspace as it
    is), a sealed vault passed over in silence (now said as what is
    left). The browser pass then showed what a person sees when the token
    is rotated under them: after a reload, a sign-in form asking for a
    password they never had — so in a demo the sign-in page says to open
    the link again.
  - Tests: `internal/tempdemo` (the file, 0600, a passphrase kept before
    it is used), `internal/boot/tempdemo_test.go` (a real boot: the link,
    the sheet's call, a second browser, a restart, the knob taken away;
    the host's passphrase; a vault that existed), `internal/server/
    firstrun_demo_test.go` (callers, people's accounts never taken, the
    demo's account disabled/demoted/removed, a stop between recording and
    making it, token sign-in off), `hack/first-run.test.mjs` (the words,
    what the sheet has left to ask), the harness pass `firstRun` (the
    sheet in a browser).

- **D305 — The product's type: Atkinson Hyperlegible Next and Atkinson
  Hyperlegible Mono, at the sizes, weights and tracking the owner set in
  the font lab** (2026-12-12; the owner: "we have a design which uses
  pretty small text (as a design goal of information density), but the
  font we're currently using is really not ideal imo", then, from the lab
  — an artifact drawing his components in 30 candidate faces, a role at a
  time — "Lets go with": two families; Controls 14.5/17.5px, weights
  450/780, tracking +0.040em; Labels and meta 13/14px, 450/800, +0.030em;
  Dense text 15.5px, 450/800, +0.005em; Headings 21/33px, 600/800,
  +0.010em; Mono 13px, 500/800, -0.025em). It replaces D184's Instrument
  Sans, Bricolage Grotesque and JetBrains Mono in the product's UI. The
  brand's mark and wordmark (outlines) and the website are not part of it.
  - **The tokens carry it**: `--bx-sans`, `--bx-mono`, `--bx-display`, the
    `--bx-font-*` shorthands and the density's sizes take the new values;
    line heights, rows and controls keep theirs, as the lab drew them
    (13px caps on a 14px line, 14.5px text on 18). Comfortable density is
    a pixel up from compact, as before (15.5px text, 14px mono). The lab's
    nudges were added to the old sizes, and its tracking to what the role
    already had: the caps label 0.06em + 0.03em, the heading -0.01em +
    0.01em, the hero -0.02em + 0.01em.
  - **The families are served as the design's cuts**, a face per weight
    from one variable file: Next at 450, 780 and 800 (italics 450, 780),
    Mono at 500 and 800. Font matching then lands `400` on the text weight
    and `600`, `700` and `<b>` on the strong one, in every rule already
    written — the product's 300 `font-weight: 600`, a shadow root's `<b>`,
    a tile or a forked shell in a workspace nobody will edit for this.
    Headings need true 600 while UI text's 600 means 780, so
    `--bx-display` is a second family name over the same files
    ("Atkinson Hyperlegible Next Display": 600, 800). Chromium and
    WebKit draw a face declared at one weight at that weight for the
    requests that land on it (measured in both: 400 → 450, 600 and 700 →
    780, mono 400 → 500).
  - **A role is a font and a tracking**, and CSS gives no way to carry the
    second with the first: the shorthand has no letter-spacing, and an em
    of it computes where it is declared, so a child of another size or
    face inherits pixels (the UI's 0.58px on 13px mono is +0.045em where
    the role wants -0.025em). So there is a tracking token per role, every
    rule that sets a role's font sets it (731 declarations added by a
    one-off sweep), `font: inherit` on a control comes with
    `letter-spacing: inherit` (the browser resets it), and `make
    theme-check` holds it (theme-lint's `tracking`). `body.bx` and the
    `.bx` code elements set theirs, so a tile's plain markup follows; a
    forked shell's own rules, written before, inherit the UI tracking
    until they are merged up — its sans text right, its mono a little
    loose.
  - **Atkinson Mono is Latin only** (359 characters: no box drawing,
    blocks, arrows, Greek, Cyrillic). The mono stack continues in
    JetBrains Mono, declared a second time as "JetBrains Mono Fit" with
    `size-adjust` 105.333 % (its 0.6em advance onto Atkinson's 0.632em)
    and Atkinson's ascent and descent, so a border a program draws in a
    terminal stays joined and a line with an arrow in it is no taller.
    "JetBrains Mono" itself stays for a document that names it.
  - **The old faces stay served and declared** (Instrument Sans, Bricolage
    Grotesque, JetBrains Mono 500; 230 KB in the binary, fetched by nobody
    who doesn't draw in them): a `/vendor/` URL served once stays served
    (docs/compat.md rule 3), and a tile that named a family itself looks
    as it did.
  - **What it costs, measured**: the same words are 15 % wider as UI text,
    25 % as meta, caps labels and bold, 11 % as running text, 10 % in
    mono; a terminal's cell goes from 7 to 8px and its row from 16 to
    17px (measured in the seeded workspace; 8.2px where a display draws
    fractional advances). Row heights and paddings are unchanged: density
    is given up across, not down.
  - **A terminal takes the face without the tracking.** xterm sizes a
    cell from a canvas measurement, which knows no letter-spacing, and
    places glyphs by widths it measures in its own DOM, which inherit it:
    with the code tracking on its host every glyph sat a third of a pixel
    further from its cell than the one before (22px by column 71, the
    last columns of a full row cut off, selection and links beside the
    text). The terminal's and the logs dock's hosts set `letter-spacing:
    0`: an element that lays out its own character grid takes the role's
    font, never its tracking. A new tile window opens 784px wide (was
    680) so its terminal still has 83 columns (768 until the tool strip
    grew to its longest word).
  - **The layout follows the type, across** (the core elements' pass, an
    audit of every screenshot against master): a box sized for the old
    words is scaled about ×1.2 or sized by its content — the tile
    window's tool strip is as wide as "Changes" (72px, was 56), the
    workspace agent's dock opens at 480px and resizes from 432 (400 and
    360; at 400 its title no longer fit beside Waiting for you), its
    narrow header (Pause as its glyph) starts at 552px (460) and holds on
    a phone's full-page dock too, a menu is at most 432px (360). Where a
    row is full, what gives way is said in its rules: on a window's
    status bar a short session name ("Bash", "left") never shrinks — the
    network and target pickers, the live reload chip's words and a long
    name do, each to a floor, their whole text in a tooltip; where the
    bar still doesn't fit, it folds (its pickers in one chip, as a narrow
    window's) — measured after a render, not at a width: moving the
    narrow window's 640px to 768 would have taken the tool strip's words
    and the side panel's place from windows that fit them. A short label
    is never cut; a long one ellipsizes with a way to read it; a sentence
    wraps.
  - **The app** (iOS) bundles Atkinson Hyperlegible Next 800 for large
    titles and Atkinson Hyperlegible Mono 500 and 800 for terminals and
    code, made from the same files (instantiated, merged, renamed).
    JetBrains Mono stays bundled, unscaled, on the terminal font's
    cascade list: SwiftTerm draws box drawing and blocks itself and
    places every glyph at its cell, so only arrows, Greek and Cyrillic
    come from it, and scaled to Atkinson's cell its capitals stood 15 %
    over Atkinson's (9 % unscaled). Bold mono goes through
    `XbinFont.mono(_:bold:)`: SwiftUI's `.weight(.semibold)` stays at 500
    on a family with two cuts. WebKit draws the web's single-weight
    faces at their declared weights, as Chromium does (measured in the
    iOS 27.2 simulator's WKWebView: a 400 request equals the range's 450,
    600 and 700 its 780, mono 400 its 500).
  - Rejected: **the variable range declared honestly, with weight tokens**
    (every `font-weight: 600` rewritten to a token, and every `<b>`,
    `<th>` and heading in every shadow root restyled; nothing in a
    workspace's own code would follow); **static instances cut with
    fonttools** (the same cuts, sixteen files instead of eight and a
    Python dependency in vendoring); **tracking by inheritance alone**
    (one root value: wrong for mono by 0.9px a character and for running
    text by 0.5px); **tracking baked into the font files** (modified
    fonts, and one family needs four trackings); **dropping JetBrains
    Mono** (a system face then draws every border in a terminal, at
    another width); **dropping the old families' files** (it would save
    230 KB and break rule 3 for a tile that names one).

- **D306 — A sandbox at its memory cap is killed, never stalled; and
  opencode starts no install of its own** (2026-12-12; the owner: "Demo
  on vcpu.sh VMs gets stuck after 2-3 tool calls in tile agent opencode
  […] what I see in htop is bx __agent-host at two 100% cpu threads, 60%
  cpu on fuse-overlayfs, and few opencode acp threads also high cpu
  use"). Read on the VM (v0.3.92, opencode 1.18.32, 8 GB, no swap): the
  session's cgroup leaf had `memory.max` 2 GiB and `memory.high` 1.75 GiB;
  opencode held 1.83 GB of anonymous memory; `memory.events` counted 6.8
  million `high` and no `max`, no `oom`; 467 million file refaults, 100
  MB/s of reads, 25,640 s of kernel CPU against 134 s of user CPU; the
  agent's own log stopped ten seconds after the session started, three
  hours before. The CPU in htop was the kernel evicting and re-reading
  the three processes' program pages.
  - **Why it grew.** As a session's instance loads, opencode starts an
    install of `@opencode-ai/plugin` in every config directory it reads,
    in the background, with an npm of its own (arborist) run in process.
    Measured with the same build on a fresh home and an empty project:
    with the registry in reach, 1 to 9.5 GB within 70 s and still
    growing, no `package.json` or lock ever written, so every start
    begins again; with no network, 350 MB. It needs the network, which is
    why no test here saw it: the suite's sessions have none, and a session
    with *its model only* can't reach the registry. The demo's session
    was started with `internet`.
  - **No memory.high, anywhere** (`cgroup.Limits.MemHigh`: 0 is none now,
    as -1 was; the ⅞ default is gone). Over `memory.high` the kernel
    throttles the task that allocates and reclaims, and never kills. What
    a runaway holds is anonymous memory, which a host without swap can't
    reclaim: the leaf sits between high and max for good. Tile
    sandboxes, previews and git imports already ran without it, for this
    reason, said in their comments; backends, restricted terminals and
    agent sessions still had the first default. At `memory.max` the
    kernel's OOM killer acts, which xbind already handles for a backend
    (its log, the restart, the alert that offers a raise). An agent
    session now says it too: as it ends, a leaf that counted an OOM kill
    puts a notice in the session's log (`leafOOMKills`, read before the
    leaf is dropped) and a warning in xbind's.
  - **The install is kept from starting, by opencode's own rule.** Read
    from the build: it skips a directory that isn't writable, or that has
    a `node_modules` and a `package-lock.json` whose root names every
    dependency of `package.json` and the plugin. The agent host puts each
    directory opencode would use in that state before it starts opencode
    (`internal/agent/host/opencode.go`): the global config directory,
    `~/.opencode`, `$OPENCODE_CONFIG_DIR`, each `.opencode` from the
    session's directory up to the repository's root. A `package.json` the
    person wrote is never rewritten, installed packages stay, a whole
    lock is left alone. Measured with the build and the registry in
    reach: no request to it, 460 MB. It rides in `bx`, which every
    session's sandbox already gets from xbind, so an upgrade fixes it
    with the rootfs image as it is.
  - **What it gives up:** the plugin package is no longer fetched for a
    person whose own opencode tool or plugin imports it; `npm install`
    in that directory gets it (the `package.json` names it). The
    directories of a home hit before keep the packages the unfinished
    install left, and its npm cache (about 120 MB).
  - **Not covered:** a coding agent the agent template starts inside a
    tile sandbox is started by that sandbox's manager, not by the agent
    host; its leaf has no memory.high, so opencode there is OOM-killed
    at the sandbox's cap, with internet. The same seed belongs in that
    path next.
  - Rejected: **a switch of opencode's** (`OPENCODE_PURE` and
    `OPENCODE_DISABLE_DEFAULT_PLUGINS` were tried: the install runs);
    **`npm_config_offline` in the agent's environment** (it would stop
    the install, and every `npm install` the agent itself runs in the
    tile); **a read-only config directory** (opencode skips it, and the
    person can no longer keep their own config there); **a bigger cap**
    (the growth has no ceiling: 9.5 GB and rising when it was stopped);
    **shipping the package in the rootfs and linking it into each home**
    (it needs a new image on every host; the seed needs only xbind);
    **keeping memory.high and killing on pressure from xbind** (a second
    OOM killer to keep right, for a ceiling that buys nothing without
    swap).

- **D307 — A terminal's mount table is frozen; what the init started
  before the guards is out of the shell's reach; the read guard is never
  silently missing** (2026-12-13; the owner ran a red-team agent in a demo
  VM, "told it to capture a flag outside of xbin. It failed […] there are
  some minor additional things we can add for defense in depth from the
  agent feedback". Testing the first item of that feedback found the guard
  it was to deepen had holes). A tile terminal's shell is root of the user
  namespace that owns its mount namespace, and an admin's keeps
  CAP_SYS_ADMIN: the kernel locks a mount only against a less privileged
  namespace, so the masks and the read-only workspace bind are the
  shell's to change. The mount guard (2026-07) denied umount2,
  move_mount, open_tree and mount(MS_MOVE). Shown in a sandbox laid out
  as a terminal's (`internal/sandbox/peel_linux_test.go`, with its
  control): `mount_setattr` makes the workspace writable on every kernel,
  and on a detached clone writes under the `.xbin` mask — Landlock hooks
  neither, and the read guard is READ_FILE only; a non-recursive bind, an
  overlay over the workspace, and fsopen/fsmount read under the masks on a
  kernel without Landlock; the root's fuse-overlayfs, started before any
  guard, holds descriptors on the layer directories (the upper one is in
  the workspace's `.xbin`) and no filter, and /proc/<pid>/fd leads from
  them to the secrets on a kernel without Landlock. Restricted terminals,
  tile sandboxes and backends hold no capability over their mounts and
  were not affected. D255 had named the bind and remount attacks for a
  session on an untrusted tile and confined that session; on a trusted
  tile the admin's own code was the threat model's limit, which a coding
  agent in that session is not inside.
  - **Freeze, don't list.** The terminal guard
    (`internal/sandbox/termguard_linux.go`) answers EPERM to mount (all
    but a pure propagation change, which `unshare -m` needs and which
    shows and changes nothing while nothing can be mounted), umount2,
    pivot_root, mount_setattr, open_tree, open_tree_attr, move_mount and
    open_by_handle_at (a handle names an inode, not a path), and ENOSYS to
    fsopen/fsconfig/fsmount/fspick (what libmount falls back from). A
    call numbered above the newest this build has read
    (`terminalSyscallCeiling`, 472) is ENOSYS: open_tree_attr (6.15) was
    the next mount_setattr waiting to be missed. Every filter answers
    amd64's x32 numbering with ENOSYS: same audit architecture, another
    table, and a filter that compares numbers was walked past on a kernel
    built with that ABI. The backend list gained the three calls its
    "mount family" lacked.
  - **CAP_SYS_PTRACE is dropped from an unrestricted session**
    (`terminalDropCaps`). Same uid, so the kernel's rule is the capability
    sets: the shell may trace, and read /proc/<pid>/fd of, a process whose
    permitted set is within its own. fuse-overlayfs holds the full set.
    This closes the helper on every kernel; Landlock's ptrace scoping
    closes it a second time where there is Landlock.
  - **/dev/fuse leaves a terminal's /dev** once the root is mounted
    (`hideFuseDevice`): nothing there can mount, and a FUSE server is how
    a sandbox presents files the kernel never made.
  - **The surface part**, which the operator can leave out
    (`XBIN_TERMINAL_SURFACE=wide`): io_uring is ENOSYS; socket() outside
    unix, inet, inet6 and netlink is EAFNOSUPPORT; netlink for netfilter
    and xfrm is EPROTONOSUPPORT. Not about the masks: where the kernel
    bugs reachable from a user namespace have been. An allow-list of
    families, so a new one is refused until read.
  - **The read guard installs or the session fails** on a kernel with
    Landlock (it was `_ =`). Without Landlock a session starts, boot
    warns, the runtime tab says so, and `XBIN_REQUIRE_READ_GUARD=on`
    refuses it. Not on by default: a host without Landlock would lose
    every terminal on upgrade (docs/compat.md), and since this entry its
    mount table and the helper are closed there too.
  - **BREAKING**, as a security fix: anything that mounted in a terminal
    no longer does (docs/changes/2026-12-13-terminal-mounts.md). Verified
    under the guard on the base rootfs: bun, opencode, go, git, python,
    unshare -m/-U/-n/-p, strace, apt's rename
    (`termtools_linux_test.go`).
  - Rejected: **more entries on the deny-list** (the shape that failed
    twice); **dropping CAP_SYS_ADMIN from admin terminals** (network and
    pid namespaces, which Chromium's sandbox and `ip netns` use, need it;
    restricted terminals already do without); **the shell in a nested
    user namespace**, so the kernel itself locks the init's mounts and
    hides the helper (the right structure, and a rewrite of the sandbox's
    network and capability model: later, not in a release fix);
    **Landlock for writes** (MAKE_* on `/` cannot be granted without
    granting the secrets; WRITE_FILE alone would refuse a new file in
    `/`); **an opt-out for the mount part** (it is the hole);
    **a cgroup device filter** (xbind is rootless; and with no FUSE mount
    there is no device node to open); **allowing recursive binds** (they
    keep the masks, and nothing that needs one works without the rest).
  - Open: fuse-overlayfs itself runs unfiltered with full capabilities; a
    bug in it reached through file operations is outside this entry. The
    container-host backend (`cap:containers`) keeps its mounts by design
    and has only its own tile bound.

- **D308 — Workspace-root files that terminals read are rewritten in
  place** (2026-12-13; from the same day's agent run: "The root workspace
  go.work was not readable from this session"; and the owner on the
  manifest: "it should be whatever makes most sense and is secure"). The
  terminal read guard grants READ_FILE on each workspace-root entry
  separately at session start, because a rule on the root would cover
  .xbin, data and homes, and a Landlock file rule is bound to its inode.
  So a root file replaced by rename read as EACCES in every open session:
  `go.work` after a Go tile was added, and `xbin.json` after any grant,
  binding or lifecycle change. Both are now written with
  `fsutil.WriteFileInPlace`, and only when the content changed: it opens a
  regular file at the name with O_NOFOLLOW (anything else goes to
  WriteFileAtomic: a link is replaced, never followed) and does one write
  from offset 0, padded with newlines to the old length, then cuts to the
  new length and fsyncs. It never truncates first, so a reader outside
  xbind finds the old content, or the new one followed by blank lines,
  except inside that one write.
  - `go.work` is generated: a crash-torn one (a mix, zeros, a marker
    prefix) counts as xbind's and is regenerated at boot before any
    session.
  - `xbin.json` is the workspace's durable state, so it goes through a
    journal (`internal/registry/wsfile.go`): the whole manifest is written
    to `.xbin/xbin.json.journal` (WriteFileAtomic), the file is rewritten
    in place, the journal is removed. A journal that is there is finished
    before any read or write, and by boot before the registry is opened,
    so a crash leaves the old manifest or the new one. Where it can't be
    copied (a read-only workspace) it is read in the file's place. A
    change that can't reach the journal is refused and undone in memory.
  - xbind's reads and writes take one lock (`wsFileMu`; `rootWorkMu` for
    go.work); everything else reads the registry's copy.
  - Found on the way and closed: **`/c/xbin.json` served the whole
    workspace manifest**, and under the default legacy asset rule to a
    request with no credential that carried a sandboxed frame's
    Fetch-Metadata from an address someone had signed in from within the
    hour — the topology a member's terminal sees redacted (D40). The
    content route refuses the manifest in every asset mode, and the
    root's `go.work` with it (it names every Go tile, which a restricted
    terminal's copy filters). No shipped frontend fetched either
    (checked at v0.3.79 and v0.3.93).
  - Rejected: **a rule on the root directory** (exposes the secrets);
    **a lock outside xbind** (the go command, cat and bx take none);
    **truncate-then-write** (readers would see an empty file); **atomic
    replace** (a new inode); **a staged root view for admin terminals**
    (larger, and the journal makes it unnecessary).
  - Not covered: a root file a person replaces by rename (a new inode,
    readable from the next session) and new top-level entries. If xbind
    crashes mid-write and a person hand-edits xbin.json before the
    restart, the journal overwrites that edit at boot. `/c/AGENTS.md`,
    the generic brief, is still served under the legacy asset rule.

- **D309 — SSO requests: one client, judged at connect, failures in
  xbind's words** (2026-12-13; the red-team feedback's item on
  `auth-settings/sso/test`). Every request xbind makes for SSO goes
  through `ssoClient` (`internal/server/ssohttp.go`): discovery, JWKS,
  token exchange, UserInfo, the GitHub and Google group APIs, and the
  connection test, which now runs sign-in's own code path. The dialer's
  Control judges the address actually connected to, on every hop and for
  every URL of the discovery document. Refused: link-local (169.254/16,
  fe80::/10), the clouds' metadata addresses that are not link-local,
  unspecified and 0/8, multicast and broadcast, also inside IPv4-mapped,
  NAT64 and IPv4-compatible forms. Loopback, RFC1918, ULA and CGNAT stay
  reachable. Redirects: at most 3, on the same scheme and host. An answer
  other than 200 becomes its status plus an RFC 6749 or GitHub error code
  from a fixed list; discovery is done by xbind and go-oidc's JWKS errors
  are wrapped, so no body, reason phrase or banner reaches the test
  report, the logs or a person's sync error.
  - Rejected: **webfetch.PublicAddr or PrivateOK, as imports use** — an
    issuer is an admin's configuration, a self-hosted IdP on loopback or
    a LAN is a setup in the wild (`users.SetSSO`, docs/compat.md),
    IPv6-only hosts reach IPv4-only providers through NAT64, and fake-IP
    proxies answer from 198.18/15.
  - Accepted residue: an `xbin:users` holder can still make blind
    requests to loopback and LAN addresses and learn a status code, the
    price of LAN IdPs. Through `HTTPS_PROXY` (kept, as documented) only
    the literal host and the proxy's address are judged.

- **D310 — The host kernel's patch state in the runtime view: files only,
  never the package manager** (2026-12-13; the red-team feedback: "The
  running kernel was superseded and missed two available OverlayFS
  fixes"). Sandboxes rest on kernel interfaces where CVEs cluster, and a
  fix does nothing until the host boots into it. xbind reports
  `hostKernel` (running release, distro, reboot `required|no|unknown`
  with reasons) beside `protections` in `/runtime` and `/sandboxes`, in
  the admin cards and in `bx doctor` (`internal/hostkernel`). It reads:
  `/run/reboot-required(.pkgs)`; the modules trees and `/boot/vmlinuz-*`
  compared like with like (the same release text with only the numbers
  differing, in numeric order); the running release's missing modules
  directory; NixOS's booted against current kernel.
  - Rejected: **asking apt, dnf or pacman for available updates** — it
    means running programs as xbind, network access and per-distro
    parsers, and the answer depends on repository state xbind can't vouch
    for; so "none pending" honestly means "nothing installed says so".
    **Comparing across release forms** (`-aws` against `-generic`, Debian
    12's numbering against 13's): guessing which kernel boots.
  - In a container the kernel files are the image's: the answer is
    unknown. A pending reboot is a warning in `bx doctor`, never a
    failure: the host's operator decides when to reboot.

- **D311 — A session a terminal's token opens is capped at that terminal**
  (2026-12-13; the red-team feedback: "The terminal token could create
  another agent session […] Add rate limits and tests ensuring no
  network/API scope can be inherited implicitly"). A shell's own token
  (`bx agent` in a terminal) keeps opening agent sessions; who may is
  unchanged (docs/compat.md, docs/bx.md). Reading the route for what such
  a session gets found two things taken from the PERSON's grants instead
  of from the terminal that opened it: with no `net` named the session
  got the person's default scope — an internet-reaching agent beside a
  terminal its person had narrowed to one network set, which that
  terminal's token can prompt — and any GPU asked for. Now
  (`internal/term/sessiontoken.go`) the session has its minter's ceiling:
  no `net` named takes the terminal's scope and a scope it doesn't reach
  becomes the terminal's own (offline, an owner's set under the owner
  scope, and anything under host count as within); no GPU the terminal
  lacks; the real home only where the terminal has it (D255); always the
  restricted tier; 403 once the terminal has ended. xbind's own restart
  of such a session is capped at the session it replaces.
  - **Limits per token**: 32 opens a minute (429 with Retry-After) and 31
    sessions open at a time — every session a person may have besides
    the terminal itself, so the live cap refuses nothing the person's own
    32 didn't. The per-minute limit is the new control: sessions cannot
    be opened and ended in a loop, each a sandbox to build. (The first
    draft's 16 and 20 would have refused a script starting twenty runs
    from one shell, which worked.) xbind's own restarts and credentials a
    person holds are exempt.
  - Rejected: **a separate "may open sessions" capability bit** — it
    breaks documented `bx agent` in terminals, and with the caps a
    session the token opens has nothing its own shell lacks.
  - Open: the session opens on the whole tile where the terminal was
    opened in a subdirectory of it; the default deployment target is the
    primary, not the terminal's; where an admin switched the LLM
    connector off for terminals and on for agents, a terminal reaches it
    through an agent it opens (metered to the same person).

- **D312 — In a sandbox, a coding agent doesn't ask about what the sandbox
  bounds** (2026-12-13; the owner: "OpenCode still asks for permissions.
  Either we should run OpenCode in some skip-permissions mode (it's in an
  apparently really strong sandbox anyways), or in its default config
  allow the reads it needs by default (also apply to other supported
  harnesses if relevant)". His run stopped three times for a click:
  OpenCode's `external_directory` asks for the workspace root, the SDK and
  `/tmp`.) Outside the tile, xbind's sandbox shows only its own things:
  the workspace read-only but for the tile and `$HOME`, its secrets
  masked, the SDK bound read-only, `/tmp`, and a root layer that is the
  session's. In a sandboxed session xbind says so to the harness at
  session start, in the harness's own setting, rendered from this
  install's paths (`sdk/acp/reach.go`: `Provider.Reach`, `ReachSetup`,
  `SandboxDirs.Confined`; `internal/term/agentreach.go`):
  - **OpenCode**: `OPENCODE_PERMISSION` allowing `external_directory`
    everywhere (read from 1.18.32: merged over the whole config's
    permission, last). A variable of its own, so the LLM connector's
    `OPENCODE_CONFIG_CONTENT` is untouched. Writes are covered too, as
    its one permission covers both: a write the sandbox doesn't allow
    fails, one it allows stays in the session's layers.
  - **Claude Code**: `Read(//**)` in `_meta.claudeCode.options.allowedTools`
    (merged with the catalog's thinking option), and the workspace root,
    the binds, `/tmp` and `$HOME` as ACP `additionalDirectories`, sent
    only to an agent that advertises them.
  - **Codex**: `$HOME` as a writable root; it already reads everywhere
    and writes `/tmp`, and its adapter makes additional directories
    writable roots, so a read-only bind is never given.
  - **Gemini CLI**: `--include-directories` for the binds and `/tmp`
    only: its search without a path walks every include directory, and
    one that doesn't exist fails its start.
  - Not a bypass: modes are unchanged, writes ask as each mode says,
    OpenCode's `.env` asks and its plan agent's edit deny stay, a
    person's own Claude Code deny and ask rules win, and with isolation
    off nothing is rendered. Each was checked against the pinned binary
    offline, with a scripted endpoint and no model.
  - Rejected: **a skip-permissions or yolo mode** (it removes asks people
    chose, and Explicit modes stay explicit, D250); **the permission in
    `OPENCODE_CONFIG_CONTENT`** (the connector's, which it would clobber
    or be clobbered by); **the workspace root and `$HOME` for Gemini**
    (large walks on every search).
  - Consequences: a top-level OpenCode `permission` in a tile's or
    person's config no longer keeps a directory asking; a narrower rule
    after its `"*"` key, or an agent-level permission, still does.
  - **Codex** (the owner on its modes: "use whatever mode produces best
    user UX"). Read from codex-acp 1.13.1 and run offline against codex
    0.156.1: none of its modes asks before every edit and command —
    `read-only` ("Ask for approval") edits and runs in its directory
    unasked wherever its own sandbox works. Its own sandbox (bubblewrap)
    cannot start inside xbind's, so there `read-only` asks for every
    action and `agent` hands each to a guardian model (issue K,
    plans/wsagent/real-model-feedback-2026-11-17.md). So the catalog
    names no asking mode for Codex (no ApproveMode, PlanMode or AskModes,
    as OpenCode's entry), and in a confined sandbox
    (`Provider.InSandbox` / `Confined()`, which xbind serves when
    isolation is on) Codex starts and works in `agent-full-access`: that
    mode lifts only Codex's own sandbox, and inside xbind's it is an
    ordinary mode, not a bypass. A person's workspace agent therefore no
    longer starts Codex unasked: the start goes to the sheet, which says
    it acts without asking. Rejected: **config overrides** for the
    sandbox policy (codex-acp sets it per turn from the mode).
  - **The agent template's harness sessions** (the owner: "should also be
    hands-off / auto mode"). A coding agent started with no mode named
    runs in its auto mode unless a person's own setting is approve; the
    pick is kept as `auto` and resolved against the box at each start
    (which is how Codex gets full access in a confined box). A box its
    manager isolates is told `/tmp` and its home are its own; a box whose
    manager says `confined` — optional and additive in the sandbox
    contract; coding-sandbox says it for a box on xbind's own runtime
    with no writable mount — gets the rest (OpenCode's allow, Claude
    Code's read rule, the confined mode table). An older manager is the
    conservative answer. A newer template on an older xbind does not
    build (docs/compat.md says that direction is not promised).
  - Open: Gemini still refuses the workspace root and `$HOME` to its file
    tools; issue K itself, and the template's wiring against a live box,
    were checked in a rig and by unit tests, not in a running xbind.
- **D313 — Live marks: one line for work in the background, one rule for
  what waits for you** (2026-12-13; the owner: "it would be nice if UI
  elements that require user action or are 'active' had some consistent
  feature across the UI, eg when a tile agent is working the subagent
  thing in the conversation could have a similar ping bar as we have in
  the tile indicating some background process that is related is running,
  not just the working.. counter").
  - `theme.css` has `.bx-working` (a 2px line that keeps moving along the
    element's top edge; `.agent` puts it in the agent field) and
    `.bx-needs-you` (a warning rule on the left edge over the warning's
    tint); `/vendor/bx-live.js` carries the same rules for shadow roots,
    and a test keeps the two identical. Both go beside the words that
    name the state, never instead of them.
  - The design rules said "nothing loops" while the tile's agent strip
    (D301) and the load bar (D298) each had a moving line of their own.
    Rule 10 now names the one sanctioned loop instead of leaving two
    unwritten exceptions; a third look for the same state is what this
    entry exists to stop.
  - The line is a background that moves, not a box that is translated: an
    element that takes the class needs no `overflow` rule. The waiting
    rule is a background too, since the focus halo is the box-shadow.
  - Rejected: a pulsing dot (rule 4 and 10; it says "alive", not "work is
    going on for this"), a spinner, a new token for the line's colour
    (the accent and the agent field say who works).
  - Where they are worn: the workspace agent's cards (a host block says
    `live: 'work' | 'agent' | 'needs'` and the kit's frame takes the
    class — an optional field, no kit revision), its strip's control for
    the session's tile agents (what waits first, then what works; a
    pop-over lists them with Open and Show in conversation; nothing when
    none is active), the tile's agent strip (its own two loops gone: the
    square is still, the line is the one loop), the kit's sub-agent cards,
    the dock's "Waiting for you". A brief in draft counts as waiting. The
    waiting mark is drawn by `::after` over the element's own background
    (a rule that set `background` was overridden by every card that has
    one).
  - Not marked yet, by how often they are seen: the kit's running tool
    card and "Thinking…", the Agent tab's status dot, the shell's top-bar
    agent chip and build squares, the template's run list, the kit's
    permission cards (their own full warning border), deployment and
    import rows, the admin tile's badges.
- **D314 — A path is not a word about a model** (2026-12-13; from the
  owner's screenshot of a demo: Codex ended at once with "unexpected
  status 404 Not Found: this relay serves /v1/chat/completions,
  /v1/completions and /v1/…"). D244 translates a Responses call for an
  upstream that says it has no such route, and takes a refusal that
  speaks of a model for the model's (a caller can provoke one). The
  demo's relay answers an unknown route with the list of the routes it
  has, `/v1/models` among them, so its "no such route" read as a refusal
  of the model and went to Codex as it was. `routeMissing` now leaves
  out what looks like a path or a URL before it looks for the word.
  - What a caller can provoke is unchanged: a refusal is the upstream's
    own body, and nothing is remembered until a translated call worked.
  - The screenshot cuts the relay's sentence after "/v1/"; that it ends in
    "models" is my reading of why xbind passed the 404 on (it passes one
    on only when the body has the word), not something I saw.


- **D315 — A new home is born with its XDG directories, and OpenCode's
  own are made before it starts: the kernel's ECHILD race on an overlay
  over FUSE** (2026-12-13; a demo VM on v0.3.94: a plan's "start a tile
  agent — OpenCode" line, the person's first sandbox session, failed with
  "the agent did not start: initialize: io: read/write on closed pipe";
  Codex and then OpenCode started fine a minute later). Not a v0.3.94
  change: encrypted homes (D254, since v0.3.86).
  - **Cause**, reproduced: the person's first session makes their
    encrypted home — a kernel overlay whose upper layer is gocryptfs, a
    FUSE filesystem. OpenCode 1.18.32 (Bun) makes its directories from
    several threads at once on its first start; while one thread makes
    `~/.local` and `~/.local/share`, another's
    `mkdir(~/.local/share/opencode/log)` gets ECHILD, and OpenCode exits 1
    in about 0.35 s, before it answers `initialize`. In the kernel
    (fs/overlayfs): `ovl_instantiate()` copied the FUSE dentry's
    revalidate flag onto the hashed, still-negative overlay dentry before
    `ovl_get_inode()` (a FUSE round trip) and `d_instantiate()`; a
    ref-walk in that window ends in `ovl_dentry_revalidate_common()`'s
    `WARN_ON(!(flags & LOOKUP_RCU)); return -ECHILD;`. Fixed upstream by
    75e89c0055c1 "ovl: set the revalidate flags after d_instantiate()"
    (7.3; backported to 6.18.y, 6.12.y, 6.6.y in November 2026; 7.2.y
    ended at 7.2.15 without it). Any overlay with a FUSE upper has it:
    every encrypted home and every tile home in a volume, on such a
    kernel; it cannot be closed from user space.
  - **Evidence**: an isolated xbind with `XBIN_TEMP_DEMO` and encrypted
    homes, a tile from the starter and an OpenCode session at once: 7 of
    32 first starts on a newborn home failed so (exit 1, the ECHILD line
    in the session's log); a plaintext home 0 of 2. Without xbind
    (unshare, gocryptfs, a `userxattr` overlay, `opencode --version` in a
    fresh $HOME): 27 of 205, 0 of 60 on gocryptfs alone, 0 of 60 on the
    same overlay over a plain directory. A small C program (one thread
    makes a fresh directory, four stat it and make a child under it): 212
    ECHILD in 2000 rounds on the overlay over gocryptfs, 0 on both
    controls. Kernel here 7.2.15. With this change: 150 of 150 first OpenCode starts on newborn encrypted homes, 0 failures (a pre-fix build in the same session: 4 of 36 failed so).
  - **What changed**: the agent host makes OpenCode's directories
    (`internal/agent/host/opencode.go` opencodeDirs: cache/opencode/bin,
    config/opencode, share/opencode/{log,repos}, state/opencode/locks,
    under $XDG_… or $HOME), sequentially, before it spawns OpenCode —
    derived by running the pinned binary to a first session/new in a
    fresh home; the opt-in `TestSeedHoldsForOpencode` fails when a pin
    bump makes one more. A new home is born with `.cache`, `.config`,
    `.local`, `.local/share`, `.local/state` (`term.HomeDirs`): an
    encrypted home and a tile home in a volume by the seeding run, a
    plaintext tile's fresh home in its tar, a new plaintext home by
    exclusive mkdirs (only when every skeleton file was made by that
    call). A home already seeded is left alone. Its tools made what they
    use. The other pinned harnesses on a newborn encrypted home, 60
    first starts each: Claude Code's adapter opened its session 60 of 60; Codex and Gemini answered `initialize` 60 of 60 and refused session/new signed out, as they do; no process ended early and no ECHILD — and the same on the pre-fix build, 30 of 30 each, so none needed directories of its own (their signed-in first turns were not run).
  - **Words**: a start whose agent exits before `initialize` says how it
    ended and its last lines (agentstart.go, same day); docs/isolation.md
    names the kernel behaviour, what a person sees and that running the
    tool again works.
  - **No retry** of a failed start by xbind: a second start would have
    hidden this one (the first made the directories), but it would also
    hide every deterministic failure behind a doubled delay — a missing
    command, a refused sandbox, a signed-out agent, an OOM kill that
    repeats — and an agent that got past `session/new` may have acted.
    The person's own "start again" is one click, and the error now says
    why.
  - **Not taken**: sessions as child user namespaces of the hold, with
    the gocryptfs mount `allow_other` and no overlay — the home would be
    FUSE alone (0 hits above). It re-plumbs how every session gets its
    home (plans/homes/encrypted-homes.md §3.1: a session in a sibling
    user namespace cannot use the FUSE mount directly; the clone of a
    kernel overlay is what crosses), for a bug the kernel has fixed.
  - Open: a tool other than OpenCode that makes a tree from several
    threads in a new part of an encrypted home can still meet it once on
    an unfixed kernel; a workspace on a FUSE filesystem (ceph-fuse) under
    a kernel overlay would have the same race.
- **D316 — Slash commands of xbin's own, the same words on every agent
  surface** (2026-12-13; the owner: "Agtt and tile agent should have basic
  commands like / clear / compact, etc.").
  - One table and its rules in the chat kit, `/vendor/chat/commands.js`
    (kit revision 6), pure and dependency-free: the names, words and
    arguments; the menu (`commandMenu`), what a draft runs (`commandOf`),
    who runs a name (`runner`), a picked name (`pickName`), `/help`. The
    kit's composer takes `xbinCommands` and emits `bx-chat-command`; the
    Agent tab (`web/agent-commands.js`) and the workspace agent's page
    (`ws/commands.js`) hand it their handlers; the template's page has its
    own composer and runs the same rules in `page-commands.js` over
    `model/commands.js`, which its native view (`native/commands.js`) uses
    too. Each command is a shortcut to an action the surface already has;
    no backend behaviour is new (the fake ACP agent's `commands a,b`
    prompt is a test fixture).
  - The set: `/compact`, `/clear` (alias `/new`), `/stop`, `/model`,
    `/help` everywhere (disabled with the reason where a surface can't, so
    a typed one is never sent to a model); `/mode` and `/effort` where a
    picker exists (the Agent tab; the template's coding-agent runs through
    #hctl; `/effort` the template's effort chip); `/retry` (alias
    `/resume`: the Retry button's word, the route's name) and `/learn` on
    the template. Rejected: commands for forms (new chat with options,
    scope ticks, settings), `/scope` and `/notebook` on the workspace
    page (a menu entry each, not a composer action), `/delete` (nothing is
    destroyed by a command).
  - Clash rule, per name: for what is done to its own context the coding
    agent's advertised command wins — its `/compact` is the real
    compaction, its `/clear` its own context; it takes xbin's row in
    xbin's place in the menu and is sent as text, as before. A control of
    the surface itself stays xbin's (`over` in the table): `/stop` and
    `/help` always — an agent's own `/stop` would wait in the queue behind
    the turn it was meant to stop (Claude Code may advertise one), and
    `/help` lists every command here, the agent's among them (Gemini
    advertises its own) — and `/model`, `/mode`, `/effort` while the
    surface has that picker (the session's own option, set over ACP),
    the agent's own only where it has none. An alias it advertises (OpenCode could advertise `new`) is its
    own too; xbin's command keeps its name. xbin's rows wear an "xbin" chip
    (the native primitive has none: "xbin: " in the description).
  - Only an exact command runs: `/` and an offered name at the very start,
    one line (trailing blanks aside), nothing after a command that takes
    nothing, one word after one that takes a name. A name argument is one
    word, not "anything": `/model which one is best?` is a question for
    the model, not a failed pick. `//` and a leading space send the line
    as a message (said in `/help`). A disabled command keeps the text in
    the box and says why; one with files staged is refused with a note and
    the files kept.
  - Enter on a menu row still puts the command in the box (the composers
    always did; the owner's "only if natural" rule), and the next Enter
    runs it — the line under the menu says what it will do.
  - `/clear` per surface: the template's New chat, set like the open
    conversation (class, model, effort, sandbox; a coding agent's run: that
    agent and its options) for that chat only — nothing remembered as a
    default, since a command shouldn't change your settings behind the
    pickers; the workspace page's New session (the switcher's: scope and
    model copied); the Agent tab's launcher start in this tab's place: the
    session it was typed in is ended and its transcript kept in History
    (where it can be continued), and `/clear` is refused while a turn runs
    ("/stop it first"). First built as a new tab beside one left open; I
    changed it: "start over" that leaves the old agent running keeps its
    process and its slot of the person's session limit for nothing, and a
    person who clears a few times a day would walk into the limit. The
    template has no empty conversation to open, so its "opened at once" is
    the new-chat view, whose first message starts it.
  - Compat: the template's page and its native view load the kit module
    with a guarded dynamic import; on an xbind before revision 6 there are
    no commands and every "/…" is a message, as before — so no `NEEDS`
    bump (NEEDS.kit stays 4, NEEDS.ws 5). An older template on this kit
    never sets `xbinCommands`, so the composer is as it was. `slashQuery`,
    `matchCommands` and `commandHint` are unchanged (the Swift port's
    parity fixtures hold them); the menu with xbin's rows shows 12 rows,
    not 8.
  - Not done: the Swift Agent tab (it would take the table as data — a
    port of `commandOf`/`commandMenu` beside `Slash.swift`, a parity
    section for them in `native/tools/agent-parity.mjs`, and handlers for
    the launcher, Stop and its pickers), and the workspace agent's native
    view (`native/ws-chat.js`).
- **D317 — A conversation idle for hours is compacted before it goes on;
  a workspace agent's after six hours, by default** (2026-12-13; the
  owner: "Additionally workspace agent by default should auto-compact on
  idle when it's idle for 6 hours or more").
  - Why: a provider's prompt cache lives minutes (an hour at most), so the
    first call after a long pause resends the whole context uncached —
    full price and the slowest time to first token. Folding the older
    turns first makes that call, and every one after it, carry a summary
    instead.
  - Idle: no message added to the transcript (a person's, an update from
    xbin or a tile agent, the model's own — every model call writes one)
    and no turn started, for the threshold. The mark is read, not stored:
    the newest message's `created` and `runs.turn_started`. What was
    judged of a spell is the journal's: every compaction step now carries
    `seq` (the newest message it saw), and a skip is a step of kind `idle`
    `{reason, seq, idleMs, foldTokens, error?}` that model/fold.js never
    draws. No schema change, so an old database opens as it was; a
    compaction step from before (no `seq`) is judged by size instead.
  - When: the sealed backend stops after three idle minutes and xbind
    can't wake it at a time, so the work is done at the next use after the
    mark — (1) before the next turn that starts from rest or a wait for a
    person, in that turn's actor, before what woke it is delivered (the
    pass snapshots the run: `startTurn` writes this turn's start); (2)
    when the person opens the session: the page already sends `PUT
    /ws/prefs {lastSession}` on every open or pick, only the person can
    send it, and the handler queues an inbox row `compact {reason: idle}`
    the run's actor takes in order, never beside a turn — so it is usually
    done by the time they have typed; (3) while the process happens to be
    up at the mark (an `alwaysOn` instance), a timer armed when the run's
    actor goes quiet. That timer is kept apart from the engine's wake
    timers, which hold the process up (`updateHoldLocked`): a six-hour
    hold would keep every workspace agent running for six hours. Starting
    the backend compacts nothing: a mark already past arms no timer, and
    only an opened or used session is judged.
  - Worth a call: it keeps verbatim the newest messages within 8 000
    tokens (at least `keepTailMsgs`, 6) and runs only when at least
    12 000 tokens (8 × `summaryAllowance`) would be folded. The summarizer
    reads about what it folds (tool outputs cut to 1500 characters) and
    writes up to 1 500 tokens, at output prices several times input's;
    below the floor the first call after the pause saves less than that,
    and a few thousand tokens read in a fraction of a second. Skipped,
    once, when nothing was added since the last compaction (`unchanged`),
    under the floor (`small`), while a workspace agent's switch is off
    (`off`: off means no model call) or a quota the connector stopped a
    call for is in force (`quota`), or when the call fails (`failed`: no
    model, a refusal — the error kept). The first two hold until something
    is added; the rest are judged again at the next use, and not said
    twice for one spell. The turn then goes on uncompacted, as before.
  - Measured with the fake model (estimator tokens, chars/4; a workspace
    session with its own system prompt and tools):
    (a) 12 turns answered with ~3 000 tokens each, resumed after 7 h: 2
    calls instead of 1 — the compaction read ~7 200 tokens (the fake's
    summary is 14 tokens; a real one up to 1 500) — and the turn's first
    prompt fell from ~40 800 to ~14 000 tokens (every later call of that
    turn and the next ones saves the same ~26 800);
    (b) 3 turns of ~500 tokens: 1 call, no compaction;
    (c) nothing added since a person's compaction, opened and resumed: 1
    call, no compaction;
    (d) four such sessions idle 7 h, one opened: 1 compaction, for that
    one; the other three none.
    The call is the session's `memory` model (the session's own model in a
    workspace agent), under its handle; like every compaction and title
    call it is metered by the LLM connector, not counted in the run's own
    `llm_calls` (unchanged).
  - The setting: the engine's `idleCompactAfter` (a duration, "2d",
    "off"; "" the mode's default), read live from the tile's config like
    `maxActiveRuns`: off in a normal instance (the ⚙ Config tab's "Compact
    after idle"), six hours in workspace mode. For the workspace agent the
    knob is the person's own `idleCompact` in the backend's `/ws/prefs` —
    the one per-person settings surface it already has (model, last
    session). xbind's agent preferences (internal/agentprefs) are the
    person's other surface, with a UI in the dock, but adding it there
    means a new field in xbind, its UI and a way for the backend to read
    it; the workspace's contextBudget (internal/delegation) is an admin
    policy, not a person's. No page control was built.
  - The chat says it on the step it already draws: `reason: "idle"`,
    `idleMs` → "Earlier turns were summarised after 9 hours without
    activity" (rounded: minutes, hours under two days, else days); the
    template's line gains ", after 9 hours without activity". An older
    page ignores the fields.
  - Rejected: **a sweep at start-up** (it would spend a call on every old
    session whether or not anyone returns); **a polling ticker** (D81: no
    tickers); **the wake machinery that holds the process** (above);
    **compacting on a state poll or any read** (only the person's own
    open); **a forced compaction** (it keeps only 6 messages, which empties
    the chat of everything older — the idle one keeps ~8 000 tokens);
    **the budget's rule** (keep half the budget: on a 200k-window model it
    would fold nothing below ~68 000 tokens); **masking alone when under
    the floor** (free, but "nothing changes" is the simpler promise);
    **a new inbox kind** (an older binary sharing the file in a swap, or
    after a downgrade, would leave it undelivered and keep a resume job
    alive; a `compact` row with a reason it doesn't know it takes as a
    person's compaction instead — the lesser harm).
  - Surprises worth saying to people: the chat shows only messages not
    compacted, so after it a long conversation shows its newest few turns
    and "earlier turns were compacted into the summary" (recall and
    `message_get` still reach the rest); an open page keeps showing the
    older messages until it reads the view again (a reload, picking the
    session again: model/session.js takes no message rows on a
    compaction — read from the code, not driven); the step line may sort
    after the message that triggered it when both fall in the same
    second; the iOS app sends no open signal, so there it happens before
    the next turn.
- **D318 — A decided card stays where its turn is; a failed plan can be
  dismissed** (2026-12-13; the owner: "after some change requests are
  made, but only partially applied, after page refresh they appear at the
  bottom of the conversation (wrong, after approval/dismissal even partial
  they should not reappear at the bottom), done changes also reappear at
  the bottom after page refresh; There is no dismiss").
  - **Two causes, both shown failing first.** After a reload the page
    holds the newest 50 messages, so the call that filed an older card is
    not held and `compose` (ws/place.js) falls back to the card's time.
    (1) `model/fold.js` gave only tool and step blocks a time; a page that
    began with a person's or the agent's message read as "time 0, before
    everything", so the card was set at the end of that block's turn — the
    newest one, under the agent's latest answer (the owner's screenshot).
    (2) Where the first held block had a time, no held line preceded the
    card and it went to `tail`. A compaction did the same for good.
  - **Now:** every block carries its time; a card whose line is not held
    and that no held line precedes is an *earlier* card (`head`): drawn
    above the first row only while the transcript's start is on screen,
    else not at all until its page is loaded — then at its turn's end.
    What still waits for the person keeps the tail whatever its age (a
    request pending, proposed or to try again; a brief in draft or asked;
    a tile agent that waits for them; the running turn's cards).
  - **Dismiss** is on a plan card that kept a failure mark (a line failed,
    was stale or skipped). One click leaves the record — head, the agent's
    words, every line's outcome, Open, "Dismissed" and the time — and
    takes the red rule, the paragraph and the button. It is the person's,
    kept by the template's backend (`dismissed_ms` on the request row,
    `POST /ws/sessions/{id}/requests/{rid}/dismiss`, idempotent, 409 for
    one that still waits); the model is not told and xbind's own records
    are not touched.
  - With D313's strip control: "Show in conversation" reaches a card on an
    earlier page by loading the earlier messages up to it (offered
    disabled at first: a person should not have to page by hand to follow
    a control that names the card).
  - Not done: the app's own drawing of requests has no Dismiss; a failed
    tile agent's card, a failed call's card and the policy/taint refusal
    cards keep their marks with no way to quiet them (milder: a word or a
    warning rule, no paragraph).
- **D319 — A page that does not know what it is yet shows its own layout
  in grey, and keeps what is typed** (2026-12-13; the owner: "on first
  startup the workspace agent when opened, especially in a demo env, shows
  the AgTT base UI until (presumably) the backend compiles and loads […]
  for 5-10s the user may be typing a query into the input box that then is
  replaced with the actual workspace agent UX - a loading agent where the
  backend didn't reply yet should not show the UX until the frontend knows
  what it's supposed to be, better to show some loading state or
  input(that persists load)+grayed out mock components+loading").
  - **What happened:** `index.html` is the normal page's shell; `boot.js`
    asked `GET /ws/state` before it chose a page, and xbind holds that
    request for the whole build and start of the backend (no 503 for
    "starting": internal/proxy). The shell, composer and all, was on
    screen meanwhile, and `ws/page.js` then replaced the document. Four
    quick failures (a restart of xbind) loaded the normal page for good.
  - **Now:** at a sealed path the shell is never drawn (one CSS rule on
    the component meta xbind injects, so not even a first frame);
    `ws/loading.js` draws the workspace agent's layout as inert grey
    blocks, one status line under the live line (D313), and a real message
    box. `pageMode({patient})` keeps asking until a 404 or a 200 decides.
    `ws/page.js` draws nothing until it has the state, the sessions and
    the session in view (or failed), then swaps in one task: the text,
    the caret and the focus move into the composer, after an IME
    composition has ended. Measured: the box does not move (0 px) at 840
    and 420 px.
  - A normal instance is unchanged (shell at 10 ms, as before).
  - Not done: the app's native view still falls back to the normal view
    after four quick failures; a returning person's box drops by the hint
    line's height at the swap (unmeasured); Firefox and Safari not run.

- **D320 — Open sessions per person: limits the governors of each scope
  set** (2026-12-13; the owner: "Is 32-terminals-per-user limit
  hardcoded? Can we make that configurable in admin UI, per workspace,
  with per-user (and per-user in org) limit?"). It was: `maxSessions = 64`
  and `maxSessionsPerUser = 32` in internal/term, one pool of terminals and
  agent sessions counted by `homeKey`. Now `internal/sesslimits` (pure: the
  file, the resolver, the refusal's words), the broker's store and routes
  (`internal/broker/sessionlimits*.go`), the term manager's check at open
  (`internal/term/sesslimit.go`, asked by `prepare` before a home is made).
  - **The model.** Five settings, today's numbers the defaults: the
    workspace's limit for each person (32), a named person's own (replaces
    it for them), the workspace's total (64) — a workspace admin's; an
    org's limit for each person on its tiles and a named person's own
    there — none by default — an admin of the org's or a workspace
    admin's. Every cap that applies holds: the total, the person's
    workspace limit and, on a tile org O owns (the users store's owner of
    the session's tile — a map lookup, no walk), the person's limit in O.
    So **"per-user in org" means: a person's sessions on that org's tiles,
    capped by the org — never widening the workspace's**; a session on a
    tile no org owns counts for the workspace only. A session counts on the
    org that owns its tile when the next one opens (a tile moved to another
    org takes its open sessions with it); nothing ever ends a session —
    a lowered limit refuses the next one.
  - **Who counts.** The person whose home a session mounts (`homeKey`), as
    before: a tile agent a workspace agent starts counts for its person;
    the root token ("owner") is a person like any other under the default.
    A rule names an account id, so it never applies to the root token (the
    API answers 404 for "owner"); an account literally named `owner` still
    shares the root token's count, as it shares its home (homes.go).
  - **The refusal** says which limit, whose and what to do (CapPerson,
    CapOrg, CapTotal; the person's own limits first). It stays wrapped in
    `errLimit`: 409 on `POST /term/sessions`, 400 on `/ws/term`. No client
    matched the old words ("per-user terminal limit (32) reached — close
    some terminals", "session limit (64) reached"): searched web/,
    workspace-template/, native/, builtin-*/, hack/, test/ and every Go
    test. A browser can't read a refused WebSocket's body, so bx-terminal
    asks `GET /limits/sessions/mine?tile=<cwd>` after a new session's
    refused handshake and writes the words in red (the home-ask path's
    fallback too) — before, the person read "[disconnected]".
  - **Bounds** 1–1024 for every limit: a typo guard sized by a session's
    cost (a sandbox's processes, a fuse-overlayfs, a relay, 256 KiB of
    scrollback in xbind's heap — 256 MiB at 1024 — and a coding agent's
    runtime). A default for each person above the total is allowed and
    said in the UI and `bx` (the total holds first).
  - **D311 follows the person's limit**: `TokenLiveMax(L) = L − 1`,
    `TokenOpensPerMinute(L) = L` with L the token's person's workspace
    limit (own, else default), read at each open — the same relation as
    D311's 31/32. `TestTokenLimitsFollowPerson`.
  - **Storage**: `data/session-limits.json`, xbind's own, plain (read while
    the vault is sealed), written atomically (fsutil.WriteFileAtomicIn,
    0600) only once someone sets something; absent = the defaults; keys
    this xbind doesn't know are kept at every level on write (a later
    xbind's additions survive); unreadable or another schema = the defaults
    with a loud log line and `unreadable` in the view (the page's error
    alert), never overwritten (writes 500). An older xbind doesn't read it:
    32/64 hold there. Rules are keyed by id **and bound to the record's
    `created`** (users.User/Org.Created): deleting an account or an org
    drops its rules (deleteAccount, apiOrgDelete), and a rule the delete
    didn't reach (an older xbind deleted it) holds for no later account or
    org of that id; every write also sweeps such rules. The uid (uid.go)
    was not used: it is minted lazily, under an encrypted-home guard, for
    partitions and homes — not something a limit should mint.
  - **API, CLI, UI** in the limits surface: `GET /limits/sessions` (the
    scopes the caller governs — people with sessions open now or an own
    limit there, their count, the limit that applies, its source — plus
    `mine`), `GET /limits/sessions/mine[?tile=]`, `PUT /limits/sessions
    {org?, perPerson?, total?}`, `PUT /limits/sessions/people/{user}
    {org?, limit}` (null = back to the default); `bx limits sessions`; a
    Sessions section (`web/limits-sessions.js`, words in
    `web/sesslimits-kit.js`) above the tiles on `/xbin/limits` and in the
    admin console's limits tab (loaded with a dynamic import, so the tab
    still shows its tiles on an older xbind).
  - **Authority**: writes are a person's own act (limitsActor) — a
    workspace admin for the workspace and every org, an org's admin for
    theirs; 403 otherwise in plain words; never a tile's credentials,
    view-as, or a workspace agent (delegation table: PUT never, `GET
    /limits/sessions` refused — admin change sets don't cover it — `GET
    …/mine` a read; the handlers refuse a delegate too). Reads: any person;
    element principals 403. Audited (who, scope, setting/user, old → new);
    a `limits` event with no component.
  - **Not done**: the count and the open aren't atomic (as before: two
    opens at once can both pass at the last free slot); the people table's
    counts refresh on `limits`/`term` events and a Refresh button, not on
    other people's opens; no per-tile session cap.
- **D321 — A workspace agent sees its person's open sessions and ends the
  tile agents it started; ending anything else is its person's click**
  (2026-12-13; the owner: "workspace agent should have ability to list
  active tile terminals/agents, see which are actively working, when they
  were last active and have the ability to stop those sessions (if created
  by agent without approval)"). xbind caps a person's open sessions
  (terminals and coding-agent sessions together, 32); a tile agent a
  workspace agent starts stays open after its turn and holds a slot, and
  the agent could stop a turn (`tile_agent_cancel`) but not end a session,
  and saw only its own coding-agent sessions.
  - **Listing** (`GET /delegate/term-sessions`, read): the person's open
    sessions on tiles inside the conversation's scope that the orgs' rules
    let it into, as metadata: tile, kind, who opened it — xbind's own
    `Session.origin` (the holder, written at the open from the delegate
    principal; nothing a request says), a name a person or a start gave it
    (a coding agent's own title is withheld on a session this agent didn't
    start: `agentState.titled`), started, `lastIO` and for a coding agent
    status / working / waits. Never a terminal's bytes, a command, an
    environment or a last line. Rows elsewhere are counted (`notListed`),
    with `open` of `limit`. It taints as `GET /term/sessions` always did
    (delegateHides per shown row) — the same set today's `tile_agents`
    read already taints.
  - **"Last active" is xbind's fact**: `termwire.Hub` keeps the unix
    second bytes last passed (output, a client's input, or an agent
    session's event via Touch) in an atomic — one compare per write, never
    the bytes; attach and detach don't move it (they move `LastActive`,
    which the reaper keeps using). A terminal's foreground job is not
    known cheaply (no ptrace, no /proc walk of a sandbox), so nothing
    claims a terminal works or idles: "last input or output 14:02".
  - **Ending** (`POST /delegate/term-sessions/end {ids, evenIfWorking?}`,
    an act): without a ticket only sessions whose `origin` is this agent
    (any of its conversations — xbind keeps no stable conversation
    identity: handles renew after a day) end, all or nothing; any other is
    `403 needs-approval` and ends only under a ticket of the new request
    kind `end` that names exactly those ids, which the person approves on
    xbin's sheet with every session ticked and may narrow (`Request.Ticked`;
    the approve carries `end` and `knows: ["end"]`, never from a
    notification: the lock screen's rule refuses every kind but a tile
    call). Each id is judged at the gate as stopping a turn is (the tile
    readable, in scope, `TileAllows`), and another person's session, an
    ended one and one outside the conversation are the same 404. Working
    or waiting sessions end only with `evenIfWorking`; the answer names
    what was interrupted; a delegate's `DELETE /term/sessions/{id}` holds
    to the same rule now. The audit row names the sessions (`sessions`).
  - **Why a new route, not DELETE with a ticket**: one approval for
    several sessions, narrowable by the person, needs one call the ticket
    binds; DELETE stays for the agent's own (it never used it).
  - **The limit**: a start's dry run refuses at the limit (`refusalCode:
    "limit"`) before anything is put in front of the person, pointing at
    the listing and the end; the template tells the model to end its own
    finished tile agents and start again, and to ask about the person's
    only after that; the prompt says it in two sentences. An approved
    start that meets the limit fails with Try again, as before, and the
    conversation is told the same way forward.
  - **Not done**: the iOS app has no view of an `end` request yet — it
    shows it as one to decide on the web, as for any kind it doesn't know;
    a conversation's own last-line rule stays the template's (xbind can't
    tell conversations apart); `term.Manager.PerUserLimit` returns the
    constant and must follow the configurable limit when that lands.
- **D322 — The workspace agent's page keeps the turns a compaction
  summarised readable, dimmed; only the model works from the summary**
  (2026-12-13; the owner: with D317 a person's session is compacted every
  night, and the next morning the page showed two or three turns and no way
  back to what was asked and answered — "the conversation is their record;
  only the MODEL should work from the summary").
  - What the database holds: compaction never rewrites a row. Stage 1
    sets `masked=1` (the model is shown `maskStub`, built when the prompt
    is assembled); stage 2 sets `compacted=1` and writes the summary as a
    `summaries` row (`upto_seq`, `messages`, `at`, the text, merged with
    the one before) and `runs.summary`. So every message, tool results
    included, can be shown as said and returned; the view clips content at
    64 KiB as it always did. Rows compacted by transcript repair (a tool
    result answering no call) are flagged too and drawn nowhere (the fold
    shows a result only with its call). Nothing of a compacted turn is lost
    to the page.
  - The view: `GET /runs/{id}/view?…&compacted=1` — named after the row's
    flag and the page's existing `compacted` count. Pages hold every
    message but the system prompt, by the paging rules unchanged (the
    WHERE clause is the only difference), and `summaries` pairs each
    folding compaction step of the page with its summary row: written in
    the same transaction, so the same second (or the one before) and the
    same `messages` count — no new column, no change to the step's stored
    detail, an old database answers as it is. `0`/absent is today's view,
    pinned by a golden of every page of the existing fixture written by
    the code from before; any other value is 400. The summaries are under
    the view's guard: whoever may read the conversation (in workspace mode,
    the person). The whole view already held compacted messages; there
    `compacted=1` only adds `summaries`.
  - The model: `Session` option `compacted` — one predicate (`shownMsg`)
    replaces the fixed "not compacted" in every count and cut, the page
    reads carry the parameter, and the view says `keepCompacted` so the
    fold folds them, each block `summarised: true`. A compaction reaches an
    open page as its `step` event only (no `message` events for the rows it
    compacts; emitting hundreds would also change the stream for every
    other reader): with the option, a compaction step whose detail has
    `messages` makes the Session read the pages it holds again
    (`reread`, the path a reset takes, which keeps the rows and the
    reader's place) — the flags and the summary arrive without a reload.
    Rejected: an `upto` field on the step to flag rows locally (a stored
    format change for a saving of one read), and re-reading on every step.
  - The page: one class on the kit's row through the existing
    `ChatCtx.rowAttrs` (no kit change): inside it `--bx-text` is the muted
    colour and `--bx-muted` the subtle one — measured 6.7:1 and 5.2:1 on
    the dark panel, 8.4:1 and 5.8:1 on the light (test/ws-page.mjs) —
    bubbles and cards lose their fill; a button and a
    card that waits or works take back the page's own tokens (read on
    `.wsp` before the row redefines them). Rejected: opacity (it drops
    contrast below 4.5:1 and dims what still works). Controls that would
    answer the live conversation are inert by drawing the summarised row's
    blocks with `ended` set (the kit's own "no answers here", which shows
    no "view only" note); Copy, a tool row's fold, a card's Open stay.
  - Where cards sit (`compose`): summarised lines are held for what is
    decided — the card returns to its turn's end, dimmed with it, instead
    of `head` — and not for what waits (a pending request or plan, a brief
    before its start, a tile agent that asks): it is placed as if they
    were absent, so D318's rule holds — the tail, in full. The plan at work
    goes in place of its first call kept verbatim, else the tail (its "Go
    ahead" is never on a dimmed row); a finished plan in place of its first
    call wherever it is. A question in a summarised line nobody answered
    is `stale`: drawn as asked, its choices inert, not `live` (no quick
    replies, the composer doesn't take an answer) — its redirect or "can't"
    card says "Not answered before these turns were summarised.".
  - The line: compactedLine's sentence (D317) plus, where the step folded
    messages, "Your agent now works from a summary of the dimmed turns
    above." — the step sits by its time, after the newest message the
    compaction saw, so the turns just above it are the ones kept verbatim;
    "dimmed" says which. **Show the summary** folds the step's summary
    under the line as markdown (the kit's sanitising renderer), never as a
    message. A masking-only step keeps today's words.
  - Not changed: the template's own page and its native view (no option:
    it would take the same `compacted: true` on their Session, a dimmed row
    style in `chat-view.js`/`chat-cards.js`, and the step's fold in
    `rules.compactionWords`' line); the workspace agent's native view
    (`native/ws.js` makes its store without `summarised`): the vocabulary's
    `message`, `thinking` and `toolcard` have no dimmed or muted prop, so
    it would need one (a `past`/`tone` prop in a new revision, the app's
    drawing of it, and the summary as a fold on its `step`); `bx`,
    `thread_inspect` and the model's context.

- **D323 — The runtime tabs read a big workspace: counts first, the lists
  filtered, ordered and folded** (2026-12-13; the owner: "resources tab
  should have 'active sandboxes' chart, with count of currently running
  sandboxed, split on apps vs terminals vs sub-sandboxes […]; sandboxes tab
  similar and should have some nice aggregate counts, in big workspaces the
  listing itself isn't massively helpful. Runtime->components tab is quite
  messy today […] the uses column there really doesn't bring that much
  value. Instead expanding a component should show what uses it and what it
  uses; […] the failed state label should have same width as HEALTHY label;
  […] filters (eg by org etc) and sorting (eg by creation date, last change
  and so on); In resources tab the lower 'resources' […] table doesn't have
  sortable columns; Also the two tables in resources should be two tabs;
  vault page - should have search bar").
  - **Three classes, every kind in one** (`sbx.ClassOf`, `class` on each
    `GET /sandboxes` row): `backend` → apps (main's and every deployment's
    generations, a person's partition's instance); `terminal` and `agent`
    → terminals (the agent template's harness sessions are agent
    sessions); `tile` → sub-sandboxes (D120's tile sandboxes: a coding
    sandbox manager's boxes, and the previews served from them — a
    preview is no registry row of its own). A kind the release doesn't
    know counts as a sub-sandbox under a parent, else as an app's. Not
    counted, because the registry doesn't list them: xbind's confined tool
    runs (`internal/confine`: git, go, builds — seconds long, xbind's own),
    and a sandbox manager's boxes that live inside its backend (fakesbx's
    directories): they are that app's sandbox.
  - **xbind keeps the history.** The stats sampler (`runner/stats.go`)
    appends `{t, apps, terminals, sub}` at its cadence and retention (2 s,
    90 points), in memory, from `sbx.Registry.Counts()` — one pass over the
    registry's own table, no copy, no `/proc`, no filesystem — and, unlike
    the tiles' series, keeps doing so while nobody polls once it started,
    so the chart is the last minutes whenever it is opened. `cur` is
    counted at the request. `GET /runtime` carries it as `stats.active`,
    `GET /sandboxes` as `active`. One element draws it on both tabs
    (`tabs/active-chart.js`): stacked areas (the total is the height, the
    bands the kinds), the series s0–s2 always beside their words, the
    numbers at a time on hover or focus (arrow keys).
  - **Created and last change cost the scan nothing.** The scan already
    stats each tile's directory (the search check) and its `xbin.json`
    and `index.html`: the directory's check became a `statx` asking for the
    birth time (one syscall as before; `fstatat` on a kernel without it),
    the manifest's and index.html's stats give their modification times.
    `createdAt` is the directory's birth time — a restore or a copy makes
    a new one; absent where the filesystem keeps none. `changedAt` is the
    newest of the last save the watcher reported for the tile while this
    xbind runs (`Registry.NoteSaved`, from the batch it handles anyway) and
    those modification times; after a restart only the files' times
    remain. A real creation record (a first-seen stamp in the tile-names
    table) was not added: a format change for a sort key. `owner` joins
    the overview from the users store's map, always sent ("" the
    workspace's), so its presence tells the console this xbind sends it.
  - **Folded past 100 rows.** A hundred rows of 32 px are about a screen and
    a half on the reference 4K monitor and several on a laptop: past that
    the sandboxes listing opens as one heading per tile (per org when the
    tiles pass 100 too) with its counts, each opened by a button; an open
    group draws 200 rows before "show all". The components table draws 400
    rows before "show more". Filters, orders and tabs are the hash's
    (`#components/org=…&sort=-changed`, `#resources/tab=brokered`,
    `#sandboxes/cls=terminals`); the console remembers nothing per person
    (it never has) and has no `/` shortcut (it never had one).
  - **Compat:** additive fields only; the console reads their absence
    (no `active`: the chart says the xbind doesn't count them, the
    sandboxes tab counts its rows with no history; no `owner`: the path's
    category; no times: their sorts are left out; no `class`: the kind
    decides the same way). The scaffold copy is the workspace's:
    `bx builtin update scaffold:tiles/admin` brings it. `runtime.js` is
    split by view (`runtime-components.js`, `runtime-resources.js`), its
    list logic lit-free (`runtime-model.js`, `sbx-model.js`,
    `vault-model.js`, tested in `hack/admin-runtime.test.mjs` and
    `hack/admin-sandboxes.test.mjs`). The middle dot is gone from every
    view this touched (separate parts, or commas in prose).
  - **The day, not only the minute** (the coordinator's follow-up: "how
    many sandboxes has this workspace been running over the day, and of
    what kind"). The runner keeps a second series (`statslong.go`): the
    same counts once a minute from the moment xbind starts serving
    (`serve` starts it, the shutdown path stops it before the backends
    stop, so no point counts the shutdown), 1440 points in a fixed ring,
    in memory — the history starts at this xbind's start; persisting it
    across restarts was not asked for and would be a file per minute. Its
    clock is a ticker the tests replace. A day of points is ~50 KB of
    JSON, so the 2-second polls carry only its summary (`intervalSec`,
    `since`, `points`) and the points come with `?long=1`, which the
    console asks at most once a minute while a long range is drawn
    (`LongCache`), merging the count now as the last point. The chart's
    range control — 3 min, 1 h (the default where the series exists), 24 h
    — is the hash's (`range=`); with less history than the range it starts
    at the first point and says since when; beside the figures, the
    range's peak of the total (the latest time it was reached), the
    number limits are sized by.
  - Not done: the sandboxes listing's per-row sort (it orders the groups;
    the rows keep their nesting); a time series per org; history across
    xbind restarts.

- **D324 — The workspace agent's native view level with its page of
  v0.3.95** (2026-12-14; the owner: "iOS -> should have matching agent
  functionality", on hearing what the app lacked: summarised turns left out,
  no slash commands, no "opened" signal, the normal view on a slow start).
  This entry is the native view (`builtin-templates/agent/native/ws*.js`)
  and the vocabulary; the app's approval sheets, Dismiss and the Agent tab's
  commands are other changes of the same day.
  - **Summarised turns (D322) in the app.** The vocabulary had no quieter
    row, so the view made its store without `summarised`. Now rev 2 of
    `message`, `thinking`, `toolcard` and `card` carries `muted` (one bool:
    the smallest shape that says what the web's `wsp-sum` class says — the
    row as a whole, not a tone of each part). The app draws it with tokens
    only: the text colour becomes the muted one and muted the subtle one
    (`Quiet`, an environment value `xbinMuted` the text, markdown and step
    views read inside a muted card or tool card), a bubble and a card lose
    their fill and keep their edge, statuses and buttons stay. Measured:
    subtle on the canvas 4.76:1 (Day) and 6.25:1 (Night), on the panels
    held by VocabularyTests as before; the reference renderer's test
    measures every muted text ≥ 4.5:1 in both themes. Rejected: opacity (it
    drops below 4.5:1, as D322 found on the web), a `tone` on each node (a
    muted message is not a tone of its text), muting `request` and `session`
    (the app draws them from xbind; a decided one in a summarised turn stays
    at full emphasis — the one visible difference from the web), `question`
    and `plan` (a question in a summarised turn becomes a muted `card`: its
    answer, or its choices as words and "Not answered before these turns
    were summarised.", nothing to tap; a finished plan keeps its node).
    The compaction's line is a `step` with the web's two sentences and,
    under it, a `toolcard` "Show the summary" holding the summary as
    markdown — the vocabulary's own fold, no new primitive.
  - **Live marks (D313) in the app.** `LiveMark` (`work`, `agent`, `needs`)
    and `.liveMark(_:)` in XbinRenderer: a 2-point line that keeps moving
    along the top edge (the accent; the agents' colour), still at 60 %
    under Reduce Motion and under the UI tests (a looping animation keeps
    XCUITest waiting, as the tile strip's did); a 2-point warning rule down
    the leading edge, the warning's tint behind — and as the fill of a view
    that paints its own (`xbinLiveMark` in the environment: the renderer's
    cards). Hidden from VoiceOver: the words say the state. A tile asks for
    it with `live` on `card` and `toolcard`; the view puts it where the
    page's `liveOf` does. The app's own cards wear it by one line each
    (a request that waits, a tile agent working or waiting, the docked
    request, Home's agent row while something waits). `AgentCardFrame`
    pads itself 4 points above and below and paints the surface inside, so
    on those cards the line sits 4 points above the card and the `needs`
    tint shows as a band above and below it (seen on the simulator) — a
    follow-up for their owner: the mark inside the padding, or the frame
    reading `xbinLiveMark` for its fill.
  - **The bar's tile agents, Show in conversation.** A toolbar button
    ("1 needs you, 2 working": the strip's words, now `ws/words.js`
    `agentsSaid` for both — words without a glyph: a bar draws a button
    with an icon as the icon alone) and a sheet of cards, each with its
    mark. Show in conversation reads
    earlier pages until the card's line is held (as the page), moves the
    window to it and `scrollTo`s the card's key — the session or card node
    is keyed `agent-<id>` for that.
  - **Slash commands (D316).** The page's offer and handlers
    (`ws/commands.js`) with the kit's rules, through the composer's `slash`;
    what a command came to is a notice at the conversation's end, and the
    conversation goes there — the page draws /help by its composer; a reader
    scrolled up in the app saw nothing (the UI test caught it).
  - **The "opened" signal (D317).** The app keeps the runtime while the
    agent's container is closed and sets its visibility; each hidden →
    visible sends `PUT /ws/prefs {lastSession}` (`store.opened()`), once an
    opening — the first is the boot's pick. Not the `xbin:agent-context`
    message: it is sent only on some openings.
  - **Starting (D319).** On a sealed path `native.js` draws
    `native/ws-start.js` and asks `pageMode({patient: true})` in the
    background (a top-level await on it would also stall the node runner's
    virtual clock; the normal path keeps its blocking import, so a module
    that fails still falls back to the web page). The starting screen and
    the view draw through one `shell()`, so the composer keeps its key
    (`…main.7.1`) and the take-over is one patch, not a mount: the app
    keeps the same node and text view, the keyboard up (the node test
    checks the patch and the key; not seen on a device). Its words are the
    page's (`ws/loading-words.js`, split out of `ws/loading.js`).
  - Found on the way: a tile agent the agent ended (D321) read "finished"
    in the app, whose `session` card comes from xbind's directory; the view
    draws its own card for one ("ended by your agent at 14:02", Open).
  - Not done: the decided `request` and `session` of a summarised turn are
    not muted; `AgentCardFrame` paints over the `needs` tint; the agent
    pane's "Needs you" menu item can't wear a mark (a menu item), so Home's
    row does.
  - **Follow-up, the same day: the app's own cards quiet too.** `muted` on
    `request` (rev 3) and `session` (rev 2) — a hint of presentation like
    `docked`, not a description of the request: the app still reads what
    the card says from xbind. The view sets it where it sets `muted` on its
    own cards (a host block placed in a summarised turn) and only when the
    app has that revision; the app's AgentRequestCard and AgentSessionCard
    draw as the renderer's cards do (no fill, the edge kept, words in
    `Quiet`'s colours, now public; status colours and buttons as ever) and
    never while the card waits — the docked forms carry no `muted` at all.
    The reference renderer's placeholders take it too and its D324 test
    measures them; fixture workspace-agent-summarised places both. The
    "rejected: muting request and session" above is withdrawn: the reason
    (the app draws them from xbind) holds for what they say, not for how
    loud they are. And the frame's mark (3827841da, looked at on the
    simulator): the tint is the card's fill and no band shows, but the
    plate's edge was drawn over the rule and the moving line (a grey point
    down the rule's outside, the line read as one point under a grey
    edge); the edge is drawn first now, as on the renderer's cards.
    Verified on the Mac (Xcode 27.2, iOS 27.2) against an isolated e2e
    xbind with the workspace agent: XbinWorkspaceAgentParityTests test03
    (a summarised turn holding an allowed note change and a finished tile
    agent: both cards quiet, light and dark) on an iPhone 18 Pro, a closed
    iPhone Duo and an iPad Pro 11-inch; the whole XbinUITests bundle on
    the iPhone, the Duo's and the iPad's workspace-agent classes — the
    batch's tests fixed for the small screen and the iPad's column on the
    way (a sheet's minimized bar, lazy rows, drags beside the transcript).

- **D325 — The app approves an end of the person's sessions as the web's
  sheet does, and a failed plan's card has Dismiss** (2026-12-14; the
  owner, told the app "does not show Dismiss" and "cannot approve a request
  to end sessions (it says to decide it on the web)": "iOS -> should have
  matching agent functionality"). D321's and D318's "not done" for the app.
  - **The end (kind `end`) is its own kind** in XbinCore
    (`DelegateRequest.Kind.end`; an older app reads it `unknown` and says
    to decide it on the web, as before — that rule stays for kinds still
    unknown). `EndWords` (DelegationEndWords.swift) ports
    web/agent-end-words.js — the rows, the title, the heading, "End N
    sessions", the sheet's words — and how bx-agent-approve.js sends it:
    `{grant: "once", knows: ["end"], end: [the ids still ticked]}`, in the
    request's order, never an id it doesn't name, and no body at all with
    none ticked (Allow is unarmed then and the sheet says the web's "Tick at
    least one session, or deny the request."). The sheet draws one line per
    session of xbind's preview, every one ticked; each tick re-arms Allow
    (the web's toggle does) — re-ticking is not itself held (the web's
    checkboxes aren't WidenGuard's either). The words and bodies are held
    by vectors (end-words.json, `--end-words`: every state of the ticks,
    all, the first unticked, only the last, none), and the end requests are
    checked by the same per-request checks as the words' corpus (needTitle,
    the card, Needs you's rows, the generic approve body) — in a file of
    their own because delegation-words.json is at the repository's 1 MiB
    cap (hack/check-large-files.sh), and an exception there was not worth it.
  - **Away from the sheet, nothing allows an end**: a row of Needs you
    denies it and opens the sheet (RowWords: in `decides`, not in
    `rowKinds`); a notification is Review… and Deny only — `eligible`
    takes a tile call alone, `verify` refuses Allow once for anything but
    one — and its text is xbind's sentence with the count, only that
    sentence (`AgentNotice.endWords`): the payload has no count field, and
    anything else in its place gives way to the same words without one.
    `AgentNoticeTests.anEndIsNeverAllowedAwayFromTheSheet` walks every
    setting, offer and device. xbind's `409 {review: true}` (an approve
    that needs a sheet) is now read as xbind's words, not "no longer
    waits".
  - **What came of it, and Dismiss, are the agent's record**, not xbind's:
    the backend keeps an end's `result` ("1 ended, 1 not" — what the web
    page's card shows; the per-session words go to the model and the
    conversation's update) and a plan's `dismissedMs`; Dismiss is the
    backend's `POST /ws/sessions/{id}/requests/{rid}/dismiss`. The view
    names a card by xbind's id alone (the vocabulary's rule for `request`),
    so the app finds the row by that id (`ref`) in `GET
    /ws/sessions/{id}/cards`, read with the device's session like its
    other holder calls: first the conversation whose current handle is the
    one xbind recorded on the request (`session`; a session owns one handle,
    made again after a day unused), then the open ones, then the archived,
    at most 24 reads, each conversation's cards indexed at once, a miss not
    looked for again until a fresh read (AgentPageCards.swift,
    `WorkspaceAgentModel.pageCard`). Rejected: new props on `request` (the
    renderer and the view are another workstream's, and a tile naming the
    backend's row would be a vocabulary change for a card xbind's id
    already names); asking the view which conversation is in front (the
    bridge is view → app only).
  - **The plan's card** (the app's AgentRequestCard over xbind's change
    set) now lists each line's outcome in the page card's words
    (`PageWords`, a port of ws/words.js planLines and requestCard's
    Dismiss, held by vectors), from xbind's items mapped as the backend
    maps them (ws_tools_plan.go wsPlanLines). With a line failed, stale or
    skipped: the red rule (tone bad), the paragraph and Dismiss beside
    Results; dismissed: the quiet record, "Dismissed" and the time, the
    lines still there. A fully applied plan keeps the chrome card's check.
    Dismiss is offered only where the row was found (it needs its ids); a
    failure to dismiss is said under the card in the backend's words.
  - **Item 3's checks**: a tile agent the workspace agent ended — xbind's
    directory says only "ended" (endedBy exit), so the app's session card
    said "finished"; it now takes "ended by your agent at 14:02" from the
    agent's record (`agents[].endedBy/endedMs`, looked up once when the row
    says ended). A start refused for the session limit (D320) after it was
    approved is a failed request with xbind's words and Try again — the
    app shows the words whole on the card, the sheet and the Needs you row
    and retries as the web does (`POST …/retry`, the sheet's body); xbind
    passes `cause: "limit"` to the agent only. D315's longer start-failure
    words are drawn unclipped in the same three places. Nothing changed for
    either.
  - Not done: the web's "Waiting: <line>" rows for a decided plan's waiting
    lines in Needs you (D243, older than v0.3.94); D322's summarised turns,
    D316's commands and D319's loading fallback are the native view's and
    the Agent tab's (other workstreams).
  - Verified (2026-12-14): `make swift-test` (XbinCore 430), `make
    swift-stubcheck`, uitest-stubcheck, `make app-check`, `make
    native-check`, `make js-test`, `make js-check`; on the Mac mini
    (iPhone 18 Pro, iOS 27.2, Xcode 27.2) against an isolated e2e xbind
    with the workspace agent: XbinWorkspaceAgentEndTests and every existing
    approval suite (XbinWorkspaceAgentTests, …RowsTests, …DockTests,
    …NotifyTests, …PlanTests, …FollowupsTests, six of …StatesTests) — 37
    run, 0 failed, 2 skipped by design (the push relay's, the iPad's);
    States test01/test07 on an iPhone Duo: passed. Not run: a real device,
    the push relay's Allow once path (XBIN_E2E_PUSH), an iPad.

- **D326 — The iOS app's Agent tab runs xbin's own slash commands by the
  web's rules, a port held to the web's output** (2026-12-14; the owner,
  told the app "has no slash commands in its Agent tab": "iOS -> should
  have matching agent functionality").
  - **One table, two languages, one output.** The table, the parse, the
    clash rule (`over`), the menu, `pickName`, `/help` and the words stay
    `web/chat/commands.js`'s; the Agent tab's offer and handlers
    `web/agent-commands.js`'s. XbinAgent ports both — `Commands.swift`
    (`XbinCommands`: table, `Say`, `menu`, `parse` = commandOf, `runner`,
    `typed`, `slashMenu` = the composer's 12-row menu, `pick`, `help`,
    `helpText`, and `step`, the composer's `_command`) and
    `AgentTabCommands.swift` (`offer` = xbinOffer, `picker` = pickerOf,
    `decide` = runXbin's choices as an `Outcome` the screen carries out).
    `native/tools/agent-parity.mjs` writes two new sections of
    js-parity.json from the web's own modules: `commands` (17 offer×agent
    pairs over 60 drafts — every "not a command" case of
    hack/chat-commands.test.mjs, Unicode blanks, U+2028, 80/81-unit and
    emoji arguments —, runners, menus, the typed line, the menu while
    typing, picks, help rows and text, the words) and `agentTab`
    (xbinOffer and runXbin over stand-ins of `<bx-agent>` in eleven states:
    what is said in which tone, which picker opens, the confirmation's
    words, what is set, the `bx-new-agent` event, Stop). The generator loads
    agent-commands.js with a `/vendor/` resolver and a stand-in for its
    lit-using queue module. `CommandsParityTests` and `AgentTabParityTests`
    hold the Swift side to every case; `hack/agent-parity.test.mjs` (make
    js-test) fails when the committed file is not what the generator writes
    today, so a change to the web's table can't land without the fixture
    (and the port) following. The existing `SlashCompletion` and its
    fixture section are unchanged.
  - **The app's own parts, not the renderer's.** The renderer's
    `ComposerView` (another package's) draws a 6-row prefix menu with no
    tag and no disabled rows; the Agent screen now passes it no `slash`
    and draws its own menu over the composer (App/Agent/AgentCommands.swift):
    the kit's 12-row match, xbin's rows with a square "xbin" tag (the app's
    tag idiom, accent), a row that can't run now with "Not now: why"; a tap
    puts `/name ` in the box (the web's Enter on a row) and Send runs it;
    once a whole command is typed the line under says what Send will do.
    `/help` is a sheet (the list can be long: Claude Code advertises dozens;
    the screen's sheets are its idiom for a list over the transcript);
    `/model`, `/mode`, `/effort` open a picker sheet — SwiftUI can't open the
    toolbar's Menu by code — whose rows are the session's own picker values;
    a name that picks no one choice opens it with the words as its header.
    What a command came to is a line over the box with the tone's glyph,
    announced to VoiceOver (`AccessibilityNotification.Announcement`), until
    the person types again (only a real change of the text clears it: the
    text view echoing the emptied box doesn't).
  - **/clear in this one's place.** The web's window starts the new tab and
    closes the old one, ending its session. The app ends the old session
    first, then starts the same agent as its launcher does, on the same kind
    of sandbox (the old session's `vm`), with the old session's model and
    mode when the mode asks (never a bypass mode: D229's rule for defaults)
    — the app keeps no agent preferences of its own (D229's store isn't
    read by the app). Ending first is so a person at their limit can start
    over (D320); the old session still counts until xbind has let it go
    (its sandbox comes down after the DELETE answers), so a start refused
    with `refusal: "limit"` waits — up to 6 s, polling the session list —
    for the old one to leave, then goes once more (measured on the e2e
    xbind: the start right after the DELETE was admitted; the wait is for a
    slower teardown). The screen attaches the new session and tells the
    window (`restarted`) and the sessions screen's tab (`SessionTabLink.
    shows`, which a sign-in restart now does too: the tab used to keep the
    old id and the directory then added a second tab). A start that fails
    leaves the old transcript, ended, and says why. A new session whose
    coding agent dies starting (D315) takes /clear's "Starting a new …
    session" line with it when it is seen ended — the line is bound to the
    session it announced (XbinAgent `AgentTabCommands.Said`) — so the ended
    line with xbind's why is the news, not an ok line above it (the follow-
    up of 2026-12-14; the web has no such line to drop: its old tab
    closes); a refused start's words are bound to none and stay.
  - **Stop takes back what waits first** (D197's rule, the web's
    agent-queue.js `stop`): the app's Stop only cancelled, so held messages
    went in behind the person's back after a Stop; Stop and `/stop` now
    `DELETE …/queue` (XbinAgent `AgentSessionFeed.unqueueAll`) and put the
    texts before what is typed (the single × now does the same, as the web).
  - **D315, D320, D321 in the app.** `AgentAPIError` keeps `refusal` and
    `cap`. The launcher's and the sessions launcher's refusal (a limit's
    words) and the screen's error are wrapped whole and selectable; once the
    session ended, the error moves into the ended line — shown once, the
    error, else the session's last status detail (the web's `_error ||
    _statusDetail()`). The terminal, refused on a new session's handshake
    (400, unreadable to a WebSocket), asks `GET /api/xbin/limits/sessions/
    mine?tile=` (XbinTerm `SessionLimitWords`, the web's sesslimits-kit
    `refusalPath`/`refusalOf`) and says "Not started: <words>" in a banner
    that wraps, where it said "Refused (400)". A session ended under the
    screen — by the person elsewhere or by their workspace agent's end
    (D321) — answers the feed with a 404 or a final status; the screen kept
    its composer enabled on a 404 (`AgentRows.apply` was never told the
    feed ended): it is now in its ended state either way. xbind records no
    "who ended it" (`term.Manager.Kill`, the `term` close event and the
    exit status say nothing of the delegate), so the ended line is the
    plain one.
  - **The fake's failed start.** acptest's `Main` fails its next start once
    when `$HOME/.fakeacp/start-dies` exists — after `FailStartAfter` (10 s,
    so a message sent meanwhile meets xbind's sentence) it writes the
    file's line and exits 1 before `initialize` — so a UI test makes a real
    D315 failure through a session's `run:` without touching the host. Not
    named after "fail": the fake's scripts match words anywhere in a prompt
    ("fail" signs it out).
  - Found: xbind's D315 sentence is the answer of a message sent while the
    start is judged (`…/queue`, `…/prompt` wait for it); a start that fails
    with nobody sending leaves only the session's last status, whose detail
    is the driver's own ("initialize: io: read/write on closed pipe") — on
    the web's tab and in the app alike. Putting the sentence in that final
    status is xbind's (internal/term/agent.go's start goroutine), not done
    here.
  - Not done: the app's launcher doesn't start a session with the person's
    saved picks (D229, `GET /agent/prefs`) and a pick made in the app isn't
    remembered; the app asks no home question (D255); a hardware keyboard's
    arrows and Enter don't walk the menu; the workspace agent's native view
    (`native/ws-chat.js`) still has no commands (another's part). Open: the
    UI tests log SwiftUI's runtime issue "Modifying state during view
    update" in the command flows (the menu shown, /help, /clear) and once
    in test05AgentSession right after the terminal test; seven plain sends
    on this build and the base commit's test05 logged none, the issue's
    stack is unsymbolicated, and no test fails — not attributed yet.
  - **Follow-up, the same day.** *A start that fails with nobody sending*
    now says xbind's sentence too: the session's last status carries it as
    `why` (D329), XbinAgent's status digest keeps it as the web's fold does
    (held to it by js-parity.json's `statuses`, from the web's own Fold),
    and the ended line says it once — the sentence, or an error that
    already quotes it, else the error, else the detail
    (`AgentSessionState.endedWhy`); test04 makes the failure both ways.
    *The runtime issue* was every test that ends its session while the
    screen shows it with the keyboard up: since the 404 puts the screen in
    its ended state, the composer is disabled, and the renderer's
    XbinTextArea set `isEditable = false` on its first responder inside
    `updateUIView` — UIKit resigns it at once and SwiftUI's focus records
    that mid-update. A control turned off with the keyboard now lets go of
    it on the next turn and is turned off then (TextInput.swift). The same
    tests: 5 warnings before, 0 after. The xcresult's stack for it is zero
    addresses, so the attribution is by timing and by the count alone.

- **D327 — When the workspace agent summarises a conversation that has
  rested is a choice in Preferences** (2026-12-14; the owner: "idle
  compaction - must be in preferences", told that D317's six hours had no
  control on the page and could be changed only through the backend's
  `/ws/prefs`).
  - **The control.** One choice, *Summarise a conversation after it has
    rested*, in the dock's Preferences (`web/bx-agent-panels.js`) and the
    app's (`AgentPanels.swift`): 1 hour, 6 hours (default), 1 day, 1 week,
    Never — stored `"1h"`, `"6h"`, `"1d"`, `"7d"`, `"off"` — and one line
    under it: the older turns are folded into a summary the agent works
    from, they stay readable on the page, dimmed, and it happens when the
    person next opens or messages the conversation. A value the API set
    that is none of the choices is one more option, in its place by length
    ("90 minutes — set through the API"), kept until another is picked; one
    of the same length as a choice is that choice ("24h": 1 day). The words
    and rules are `web/agent-prefs.js` (`IDLE`, `idleChoice`, `idlePatch`),
    ported to XbinCore's `AgentIdleWords` and held to it by vectors
    (`native/tools/idle-words.mjs`). Not armed: it gives the agent nothing.
  - **One truth: xbind's agent preferences.** `idleCompact`, top-level in
    `internal/agentprefs` beside `harnesses` and `agentSessions`: checked
    by a port of the engine's `parseIdleAfter` (the two packages' tests
    hold one table), kept as written (lower case; `"never"` and `"0"` as
    `"off"`), anything else refused naming the choices; absent is six
    hours. `GET`/`PUT /agent/prefs` stay PersonOnly, and the delegation
    table keeps them `dNo`/`dNever`: only the person sets it (tested
    through every credential the agent has).
  - **How the backend learns it.** `GET /delegate/state` — which the
    backend reads before every model call (a second's cache, ws_off.go)
    and which carries the person's other switches it obeys (the pause, the
    web, MCP) — carries `idleCompact` when set. The backend keeps what each
    read said (`wsLearnState`) and asks for a read at most a second old
    when it judges a session's rest (`wsIdleOfXbin`): the page's open,
    before a turn from rest, when a run's actor goes quiet — moments a
    model call follows anyway, so the cost is at most one state read a
    second. Rejected: giving the agent `GET /agent/prefs` (it would read the
    start rules too); a delegate route of its own (a surface for one
    string); a holder notice (it wakes a stopped backend for nothing and
    reconciles only open requests; the next use reads the state anyway);
    polling.
  - **Precedence.** xbind's when set; else the backend's own `/ws/prefs`
    `idleCompact` (v0.3.95's only way: a value set there goes on holding);
    else the config's `idleCompactAfter` (unset in workspace mode); else
    six hours. **The two agree**: once xbind says a value, `/ws/prefs`
    takes it, marked `idleCompactFrom: "xbin"` — so a downgraded backend,
    which reads only `/ws/prefs`, holds the person's pick, and a preference
    taken back (`null`) takes the copy back (a value set through the API,
    unmarked, stays). A `PUT /ws/prefs {idleCompact}` that would say
    otherwise than xbind is 409 `set-in-xbin` rather than a value accepted
    and never used. xbind not answering: what it last said holds.
    `GET /ws/state` says what the backend follows, `idleCompact: {after,
    afterMs, from}` (`xbin`, `agent`, `config`, `default`).
  - **The engine's rule (D317) is unchanged** — lazily at the next open or
    message, the floors, the skips; only where the number comes from. An
    `alwaysOn` process's idle timer keeps the mark it was armed with until
    it fires and judges again; a workspace agent stops after three idle
    minutes, so its next use decides.
  - **Not done.** Preferences read xbind alone, so a value set through
    `/ws/prefs` before shows as "6 hours (default)" until the person picks
    a choice (rare: there was no control) — the backend follows it, and
    `/ws/state` says so. No `bx` command: agent preferences have none, and
    the route refuses a terminal's token. The normal template instance
    keeps its ⚙ Config field; its label and help read like the preference
    now ("Summarise after it has rested"; nothing of dimmed turns — the
    template's own page doesn't keep them, D322).
  - **Compat.** An upgraded workspace with nothing set behaves as v0.3.95
    (six hours, or its `/ws/prefs` value). An older xbind reads the file and
    ignores the field, and drops it at its next write — the backend's
    agreed copy then holds it until the person picks again; the store now
    keeps the top-level keys a newer xbind wrote across its own writes. The
    web sheet ships with xbind; the app (no back-compat effort for a new app
    on an old xbind, 2026-11-21) shows the control everywhere, and an older
    xbind refuses the pick ("unknown key"), said as "That couldn't be
    saved."

- **D328 — The welcome tile shows one thing at a time: the showcase alone
  and stopped on a first visit, played at the person's pace, then the
  working parts; the mental model is a drawing in a note; a note has a real
  way back (2026-12-14; amends D278; docs/design.md §The rules,
  docs/getting-started.md, workspace-template/apps/welcome/).** The owner:
  "Welcome tile -> the showcase video and the working parts section
  shouldn't appear both at the same time. On first visit just show
  centered welcome showcase. Start with it stopped, with a clear 'start N
  second showcase'. In the showcase after each step have a 'next' (pulsing
  maybe?) button for the user to click - that lets the user progress
  through the demo at their own pace. Also make sure the 'CLICK' popups
  next to the mouse don't cover important things like the typed text";
  then "'the mental model' always shows below navigable 'the working
  parts', that's also confusing; The mental model should be some nicer
  infographic in a submenu, maybe next to 'Workspace Agent' also under
  'Start Here'; Also in the working parts the 'all notes' link to go back
  is very small and hard to see". His earlier words still hold: slowed by
  pauses and pointer travel, never slow motion (PACE stays 2); the scenes
  are not redesigned.
  - **Two views, one shown (page.js).** The showcase — the tour, its
    caption and controls, a heading — alone, centred both ways in the
    tile (a flex column, `margin: auto`, the stage as large as lets
    everything show: `min(100%, 1040px, max(560px, (100vh − 300px) ×
    1.6))`); or the working parts — the board in a bar with "Watch the
    showcase again, N seconds", the phone's way to the app under it. A
    plain replacement with the panel's fade (0 under reduced motion).
    Neither view shows until the page knows which (one request), so a
    returning person never sees the showcase flash.
  - **The record.** D278 said "a sandboxed tile has no storage": it has no
    browser storage, but every tile has its per-(person × tile) prefs
    bucket (`/api/xbin/prefs/<key>` through `xbin.fetch`, protocol/
    workspace.md), the same on every device. Key `tour`, `{"done":
    "ended" | "skipped", "at"}`; written when the last scene has played
    (or its still shows) and on Skip, never downgrading "ended" to
    "skipped". Read as the whole bucket (`GET /prefs`), because one key's
    GET answers a first visit with a 404 that the browser logs as an
    error. No record (or no answer within 2.5 s): the showcase. A link to
    a note opens the working parts whatever the record says. Steps seen
    stay per load (the markers' "seen"); a person who leaves mid-way
    gets the showcase again, stopped.
  - **Stopped, and N.** No autoplay, no IntersectionObserver start: the
    stage shows scene 1's first frame (the empty screen, no pointer) and
    the caption says what is coming, under one primary button, "Start the
    N-second showcase". N is the motion's own length: `sceneLengths` runs
    every scene against a `t` that only adds up its times by the
    player's own rules (a wait and the pointer's travel × the pace, a tick
    as composed, a click 220 ms, a hold 560 ms) and draws nothing; their
    sum at the current pace, rounded to the second, is N — 150 s in the
    desktop's drawing (84.6 s as composed), 152 s in the phone's — and it
    is measured again when the pace or the drawing changes. The harness
    holds the measured play to it (within a second over the twelve
    scenes). Under reduced motion the same button reads "Start the
    showcase, 12 steps" and starts the stills.
  - **The person sets the pace.** Each scene plays by itself and stops on
    its last frame (`_ends`); the button — the same element, in the same
    place under the caption, as wide as its longest words — is quiet
    and `aria-disabled` while a scene plays (not `disabled`: a disabled
    button drops the keyboard's focus, and Enter would then do nothing
    after the scene), and while it waits it is the accent's primary
    "Next", its edge breathing (a 3 px ring of the accent at 45 %, 1.8 s a
    cycle, `box-shadow` only, so nothing moves; with the focus ring it
    breathes outside it). Not before the start (the one primary is clear
    enough on a still page) and never under reduced motion. Next plays
    the next scene from the frame on the stage. After the last scene the
    button is "See the working parts", with Replay and "Open my workspace
    agent" (now a secondary button: one primary per view) under it — in
    one box shared with "Skip to the working parts", the larger of the
    two, so nothing moves when it changes. → and Space (off a button) go
    on as Next does; ←, Home, End and the step markers play a scene from
    its start — the markers stay as the quiet "where am I", and they are
    the way back. Pause is gone: a scene lasts 7–21 s at the tour's pace,
    every scene waits at its end, and Back replays one. A playing scene
    still holds while the tile, the tab or the screen is out of sight.
  - **The pointer's word (`_tag`, `Stage.tagSpot`).** Placed per click from
    the geometry: below-right of the pointer first, then below-left, above
    right, above left, right, left — each pushed along its own direction
    past what it would cover, never more than 120 px from the pointer or
    out of the stage, the nearest clear one winning (12 px a rank of
    preference). Hard boxes, kept clear by 2 px: the part pressed, every
    message box and field that shows (typed text and caret), the message
    box as it will be once the scene's words are typed (measured in place
    before anything paints), and the pointer itself. Soft boxes — what the
    click makes appear: the dock as it opens, the menu or sheet a press
    opens (laid out unseen and placed as the stage places it), the band a
    sent message lands in, the Configure pane, "Connected", a tile that
    opens on the canvas, a phone's drawer and tile area — may be grazed at
    their edges; where nothing near the pointer is clear of both, the
    hard ones decide and the scene takes the word away as what it covers
    appears (`untagOver`: a review's results, a phone's window, a message
    that lands under it). The right-click "away" rule and its top-edge
    special case are gone into this. The harness (`welcomeClicks`) checks
    every click of every scene at six widths: no word over typed text,
    caret or control; the smallest gap 3 px.
  - **The mental model, drawn (`model.js`).** The page's "the mental
    model" section (a table under the board, on every view) is now a
    note, `#model`, featured beside the workspace agent in one "start
    here" plate; `#model-h`, the old heading's anchor, redirects to it. Its
    intro is one still diagram in HTML and CSS (not one SVG, so it
    restacks instead of shrinking): you ↔ workspace agent ("ask for an
    outcome", "approve its plan" in the accent: the one action), its brief
    down into the workspace; in the workspace the `shell/` bar (screens
    as tabs), a dashed scope (`apps/`), a tile opened up — page
    `index.html`, backend "Go, Node or Python, live", data `kv sqlite files
    bus cron`, `>_` "coding agent, acting as the tile" — and a second tile
    using it through a binding ("an API you granted"). Under it a line per
    part (you, workspace agent, workspace, shell/, scope, tile, backend,
    data, >_, binding) and "What that adds up to", which is also the
    figure's text for a screen reader (the drawing is `aria-hidden`).
    Kept from the old text: every idea — the directory tree served live,
    the page being a file in it, a tile's own git repo, path as identity
    (move renames, copy forks), the backend rebuilt and swapped on save
    and live reload a tile can pause, the scope owning its resources and
    trust boundary, the shell as an editable component, `>_` acting as
    the tile never as you with admin work in the browser or host-side
    `bx`, the agent asking before it changes anything, and "no deploy step,
    no build step". Dropped: the separate `scope`/`workspace` table
    layout, and "(a component, in the docs)" kept only in the key.
  - **The way back from a note.** The 12 px "all notes" link becomes a
    button at the top left of the bar — "Back to the working parts" with
    the back arrow, the control's height, first in the keyboard's order
    (a note opened from the board puts the focus on it; back on the board
    the note that was open has it) — with the note's place beside it as a
    breadcrumb (the topic a link). Escape climbs a level. The bar is
    sticky on a desk; on a phone (≤ 520 px) it scrolls with the note
    (two rows sticky took a fifth of a small screen), and leaves out the
    topic's crumb, which its heading repeats, and the showcase's button,
    which the board keeps.
  - **Harness.** `welcome` reads the tour's state from the page
    (`data-mode`, `data-at`, `data-held`, `body[data-view]`) and waits on
    it; a first visit clears the record. New: `welcomeClicks`,
    `welcomeNotes` (needs.js), sharing `welcome-lib.js`.
  - **The iOS UI tests** wait for "the mental model" as the page's heading
    (XbinE2ETests test02WebTile, XbinScreensTests, XbinDuoBarTests): it is
    no longer on the page outside its note; "Welcome to your workspace" is
    the heading of both views.
  - Not done: a persistent "seen steps" record; resuming a showcase left
    mid-way; the other browsers and the iOS app's web view (not run here).

- **D329 — What a real model showed of v0.3.95's agent mechanics, and what
  was changed for it** (2026-12-14; the owner: "Test all new harness
  mechanics with real model"). Two runs on deepseek/deepseek-v4.1-flash
  through the LLM connector of a throwaway isolated xbind (encrypted
  homes, OpenCode and Codex as tile agents), driven by
  `hack/wsagent-real-run.sh --more` (`hack/ui-harness/passes/
  journeyrealmore.js`; the scenario list says what each checks). Findings
  and keep folder: ~/buxon-keep/2026-12-14/real/.
  - **What held** (first run): the journey hands-off (0 permission
    answers, 0 dead ends, `home.create … encrypted=true` before OpenCode's
    first start, no start error); Codex through the connector (Responses
    translated, full access, nothing asked); the agent ends its own tile
    agents once it has reported (it did so unasked in every journey) and
    files one `end` request for the person's sessions, approved with one
    unticked; a start at the limit with another conversation's finished
    tile agent holding the slot (refusal, `sessions`, `session_end`, start
    again, nothing asked); compaction after a rest (opened, and written to
    unopened) with summaries the agent answered from correctly; the page's
    dimmed turns; slash commands with OpenCode and Codex; Dismiss.
  - **A start that fails says why, to whoever opened it.** OpenCode with a
    person's broken `~/.config/opencode/opencode.json` exits before
    `initialize`; its first line names the error and the file, and the
    400-byte tail cut it off. `logTail` quotes the first line the agent
    wrote, then its last lines, "…" between, within 600 bytes (a home's
    path is about a hundred bytes of that first line); plainLine on each.
    The tile's Agent tab, which sends no prompt, read "exited · the agent
    process ended": the session's last status now carries `why` (logged
    once its process was waited for, before it leaves the directory;
    never for any other end), the page state keeps it, and the ended
    state draws it whole and selectable; the status line lost its
    middots. The workspace agent's update doubled xbind's words ("approved
    by your person, but the tile agent didn't start: approved by the
    person, but …", plus "the session started but its first prompt
    couldn't be handed over … the agent did not start: … (closed pipe)"):
    said once now, xbind's start-failure sentence alone, and the model is
    told to read what the coding agent wrote, tell its person exactly that
    without guessing whose fault it is (it had called the person's own
    file "an admin or xbin matter"), and that it can be tried again from
    the card once fixed. The template's HTTP client also dropped xbind's
    `retry` and `cause` (fb1997d0f): the retry wording and the limit's way
    forward for an approved start never reached the model.
  - **A plan's start meets the limit before it is proposed.** Only a
    single start's dry run judged the session limit; a plan's start line
    met it at Apply, after the review, and a second plan was reviewed.
    `POST /delegate/plans` now judges each `agent.start` line with the
    sessions the start lines before it would open
    (`term.Manager.SessionRefusalAfter`): the dry run answers
    `refusalCode: "limit"` with the words, a proposal is refused 409
    `{refusal: "limit", lines}`, and a line that meets the limit at Apply
    anyway carries `cause: "limit"`, which the update turns into D321's
    way forward. Rejected: marking such a line blocked on the review
    (a person may free a slot before Apply — but then the agent would
    still propose a plan its person can't apply as it stands).
  - **Words** (each where a real model read the old ones otherwise; no
    rule changed): the limit's way forward for the person's own sessions
    — "file one session_end naming the ones you would end — they untick
    the ones they keep; don't ask which first" (it asked which terminal
    with four choices); `session_end` — the person's own sessions are
    theirs to keep unless they asked or a start needs the slot (asked to
    "tidy up", it asked to end three of the person's idle sessions);
    `sessions` — a terminal is described only by name, tile and last I/O
    (it called one "the empty scratch terminal"); the summarizer — the
    newest messages stay verbatim after its summary, so nothing is
    "unanswered" only because its answer is there, and each of the
    person's decisions on a request is kept item by item (one summary
    called an answered question open; another merged an unticked session
    into "both closed").
  - **A request that waits keeps the tail** when the turn that filed it
    was summarised: placed by time as if summarised lines were absent
    (D322), it was anchored to a step of that turn — the hidden "asked: …"
    of the question asked before it, never flagged summarised — and drawn
    up among the dimmed turns, out of view as the page opened. Steps are
    skipped for what waits. Not the request's kind, nor the 100-newest
    limit.
  - **Round two** (the changes above, one pass, same model): 3a — asked
    to tidy up, it ended its own finished tile agent and left the
    person's terminal ("you kept it last time"); 4b — one `end` request at
    once, no question; 4p — "Not proposed: …" before the review, it ended
    its own finished tile agent and proposed once, the person applied
    once; 6t — after a `/compact` summarised the filing turn, the waiting
    card sat at the bottom as the page opened; the summarizer kept each of
    the person's decisions item by item (the unticked terminal survived),
    but still called a question "in progress" whose answer was in the
    verbatim tail; 8 — said once with the new guidance, the Agent tab drew
    `why` — but the "first line" quoted was xbind's own connector notice in
    the same log, and OpenCode's error line fell into the "…": xbind's own
    lines are now written with `note` and never quoted as the agent's
    (fixed after the pass, unit-tested, not run live again). Also seen:
    the first compaction of the main session was the budget's, at a
    32 000-token budget while the connector didn't yet know the model's
    window ("which its provider doesn't say"), so the idle compaction found
    too little to fold (`small`).
  - Left for the owner (not changed): `binding.set` on a multi-provider
    slot replaces what it holds (the coin plan dropped the dice from the
    assistant while the agent wrote "next to the dice"); Codex prints
    "Model metadata for … not found" into the person's transcript on a
    connector model; the Agent tab's `/model` pick becomes the person's
    default for later starts, and OpenCode lists its own hosted models
    beside the connector's. Not run: Claude Code and Gemini (sign-ins),
    the iOS app (it reads `why` from the same status), a second model.
  - **Round three** (the three left open, same model, ~1.36 M tokens in).
    *The 32 000-token budget*: the agent backend's model catalog kept a
    failed read a minute, and a read cut off by its asker (a page that
    closed while its model picker or scope panel asked) came back "context
    canceled" — kept as the provider's failure, it made every model's
    window unknown to every conversation's budget meanwhile, and the
    budget took "not read yet" for "its provider doesn't say": 32 000 and
    a summary. The connector kept its upstream's list, cut off the same
    way, ten seconds (the configured models by name alone). Now neither is
    kept; a list that fails for want of an answer (transport, timeout, 5xx,
    429) is kept 5 s and the budget asks once more at once; a window once
    read stays known to the process (`dropCatalog` forgets); and a window
    still not known means no budget — nothing compacted for size, said in
    `budgetFrom` and the scope panel (`known: false`). Rejected: falling
    back to the setting while unknown (on a truly small window every call
    would overflow), and reading the window before the first turn only
    (the defect was a later transient, not the start). An ordinary
    instance shares `tokenBudget`, fixed alike. Live: the main session's
    prompts ran ~31 k tokens over the journey and ~42–45 k in scenarios 8
    and 5 with no compaction at all. *The summary's "in progress"*: the
    summarizer sees only the folded part, so no instruction could tell it
    what the kept tail resolved; the backend now shows it, from its own
    records, a line per request whose turns it folds (the reply or the
    question back that ended its turn, and whether that message stays
    after the summary) and each request to the person with what came of
    it, and writes the same lines under the summary as stored. Round two's
    second session folded before #56, five times: 0 of 5 summaries called
    #42 open with the lines, 3 of 3 without. Rejected: another sentence in
    the prompt (round two's didn't hold) and lines drawn live at prompt
    assembly (they would break the provider's prompt cache at every
    decision). *Scenario 8* (f8a1e7ae3 live): the refusal, the Agent tab's
    `why` and the workspace agent's update all quote OpenCode's own "Error:
    Config file at …/.config/opencode/opencode.json is not valid
    JSON(C)"; the agent told its person the file and offered a fix-and-retry
    or Codex — pass. *Scenario 5 (a)* skipped `small` again, for another
    reason: after only the journey and scenario 8 the main session had
    9 274 tokens to fold (the floor is 12 000); an idle compaction of round
    two's whole main conversation (the backend's code, the real
    summarizer) folded 109 messages into a summary that kept each decision
    item by item. The rig's `firstStartCameUp` read the events of an
    undefined session id; it now finds the first start by xbind's own
    "agent session created" line and reads its statuses (History keeps
    them): true.

- **D330 — The halt switch on a page is what the brake is now, and "not
  read yet" is not "halted"** (2026-12-14). Seen in a real-model journey's
  screenshot (round three of D329): the assistant a plan had just made
  wore a red HALTED beside Home after answering its first message. Two
  causes, both older than this batch. (1) In a person's partition the
  brake reads as on until conf has been read once (conf.go, brake.go: it
  fails closed, runs are parked, nothing is cancelled) — right for what
  runs, wrong as a word on the page: nobody halted the agent. (2) The page
  asked `GET /halt` once, as it loaded, and never again: whatever was true
  in that second stayed on the switch — also after the person's own
  message had taken a real halt off at the backend (resumeIfHalted), and
  after another manager had.
  - **`GET /halt` answers `pending: true`** beside `on` while a person's
    partition hasn't read conf (confPending; never for conf missing from
    the manifest's uses, which is on for good). The page model
    (`model/app.js` loadHalt) holds that as `haltPending`, not `halted`,
    and asks again every 2 s, 15 times; after that the switch says what
    the backend says, so a partition whose settings never arrive is not
    shown as fine.
  - **A run that moves while the switch reads HALTED asks again**
    (`askHalt`: a `run`, `message` or `step` event; one read a second at
    most, the last ask of a burst still answered). Nothing runs under the
    brake, so movement there means the switch is stale. Rejected: reading
    `halted` off the conversation's view — the view is read when a
    conversation opens and then kept current by events, which carry no
    brake, so it is as stale as the switch was; and a `halt` event on the
    stream — the partition learns of the brake by reading conf, not by an
    event, so there is nothing to send at the moment it changes.
  - `/me`'s `halted` is unchanged (the native shell doesn't draw it). The
    web page and the template's native views share the model, so both
    follow. Tests: `TestHaltGetSaysPending`; the model test's "the halt
    switch" case (pending, pending for good, a halt, a burst of events,
    the person's own switch).

- **D331 — The app's terminal follows an erase of the scrollback as it
  follows a scroll** (2026-12-14). Found by `XbinThemeGalleryTests` in the
  isolated e2e configuration, where a new terminal opens under the home
  notes (D245, D255) and the test's `clear` meets scrollback: the gallery
  printed after it was out of view, the prompt at the top of an otherwise
  blank terminal. A real defect, not the test's: SwiftTerm's iOS view (1.20,
  pinned; its main of 2026-12 the same) sizes its content by the buffer's
  lines and draws the rows its `contentOffset` points at, and it relearns
  both only from a scroll, a resize or a buffer switch (`updateScroller`).
  ED 3 (`CSI 3 J`, which `clear` sends after `CSI H CSI 2 J` where terminfo
  has E3, as xterm-256color does) trims the lines above the screen and
  moves `yDisp` and `yBase` (`Terminal.cmdEraseInDisplay`) and tells no
  delegate, so the view kept the old content size and an offset rows below
  the new screen until output filled it and scrolled. A person who typed
  `clear` after any output longer than the screen got a blank terminal
  (with the keyboard up until it went down — a resize resyncs; with a
  hardware keyboard until the screen filled). SwiftTerm fixed the same gap
  for a full reset (RIS calls `bufferActivated`), not for ED 3.
  - **After each feed the view is checked against the buffer and put back
    on it** (`TerminalView.syncToBuffer`, App/Terminal/TerminalViewSync.
    swift; the shell's terminal and a tile's `terminal` element): the rows
    its content height holds (at the cell height `getOptimalFrameSize`
    gives) against the buffer's rows, probed in two lookups
    (`getScrollInvariantLine` from `totalLinesTrimmed`: the line count isn't
    public) — XbinTerm `TermViewSync`. When they differ, `scrollTo(row:
    yDisp)` makes SwiftTerm size the content and set the offset as a scroll
    would; the shell's terminal then refreshes the prediction overlay
    (`screenMoved`). In step, the check is two lookups and a division per
    feed. Rejected: watching the byte stream for `CSI 3 J` (split across
    frames, parameters, other paths that shorten the buffer) and patching
    SwiftTerm (pinned exactly, reviewed per bump; worth an upstream report).
  - Tests: XbinTerm `TermViewSyncTests` (a model of the buffer and of what
    the view hears); app-check `SwiftTermClearTests` (the real emulator:
    `clear` after scrollback leaves a view sized before it behind, the
    probe sees it, a trimmed full scrollback counts right);
    `XbinThemeGalleryTests` types `seq 80` before its `clear`, so the
    gallery's check (the bright-black blocks on screen) holds the fix end
    to end in every configuration (before: 1170 pixels, the prompt's grey
    path alone, on master c224bb004 and the batch's branch alike; after:
    passed, light and dark, iPhone 18 Pro, iOS 27.2, the isolated e2e
    xbind). CI's ios.yml only builds the UI tests; they run through
    `mac-remote.sh e2e`.

- **D332 — A model's window not read is never "no window"; an unlisted
  window gets a budget the agent can work in; the line says why, and the
  context is in view** (2026-12-14; the owner on a v0.3.95 run: "'Earlier
  turns were summarised…' basically on every other message on a 1M
  context model […] I don't see reason […] Not clear what context size
  for the model we see"; his relay listed the model's 1 048 576-token
  window and was answering 429s, a per-minute token limit).
  - **Diagnosis (verified).** The plain line is the size path of
    `compactRun`. The budget was 32 000: in v0.3.95 the template's catalog
    kept a failed model list a minute as an empty one (llm_providers.go
    fetchCatalog), the workspace agent's budget then read window 0
    (compact.go:60) and `wsEffectiveBudget(set, 0)` is `min(setting,
    32000)` (ws_budget.go:50). Round three of D329 fixed that half. The
    connector's half was open on this branch (4bb207631): a failed refresh
    replaced the cached upstream list with nothing (internal/llm/models.go
    :288, `s.models.put` of the failed entry) and a configured list was
    then answered by name alone, successfully (:248–259); the template
    found the model with no window, "listed, not said" (llm_providers.go
    :229), or, behind a pass-through upstream, didn't find it on an
    answering provider (:222) — 32 000 either way (compact.go:81,
    ws_budget.go:51). A rate-limiting relay fails its `/models` too, so
    this lasted as long as the limit, and each compaction's summariser call
    fed it. Why every other message: the workspace agent's fixed prompt
    (instructions and tools) is ~31 000 tokens, so stage 2's keep, 50 % of
    the budget less that and the summary's 1 500 (compact.go:199), is
    −16 500: each compaction keeps only the newest six messages and the
    next turn passes 32 000 again. The same holds for any provider whose
    list never says a window (OpenAI's own list, Google's and Anthropic's
    OpenAI-compatible ones). The line never said why, though the step's
    detail had `budget`, `budgetFrom`, `promptTokens`.
  - **The reproduction** (TestWsBudgetHisRun, _backend; the connector half
    TestAKeptListSurvivesFailedRefreshes, internal/llm): workspace mode,
    the window listed, then the upstream answering 429 for good — the
    connector keeping its list, the template's backend started again,
    then both started again (the connector never read the list:
    `described: false`) —, twelve turns with tool calls, the provider's
    prompt counts. Before (the base's backend, the same turns): one
    compaction in the last three turns at budget 32 000, "…under big's
    window, which its provider doesn't say", prompt 33 027 → 26 250 after
    it; with the fixture's ~15 000-token fixed prompt it is one, with the
    real ~31 000 it is one a turn or two. After: none; the last prompt
    38 211 tokens.
  - **A. The connector** (internal/llm/models.go, the `Upstream` struct;
    docs/llm.md §Context windows, protocol/llm.md). (1) A read that fails
    for want of an answer keeps the upstream's last good list, windows
    and all, while its base URL and key are the same; asked again after
    10 s; `upstream_errors` still names the failure. A change of other
    settings (every admin write rebuilds the configuration) asks again and
    keeps it — `modelCache.drop` makes entries stale instead of forgetting
    them; a moved upstream is a new target. (2) An upstream never read
    that way (no answer, timeout, 5xx, 408, 429, or a key it couldn't send)
    marks its listed models — and an alias to one — `described: false`
    (never true; absent when an admin's window applies), and the answer
    names it in `upstreams_not_read`, for a pass-through upstream whose
    models aren't listed at all. One whose own answer refuses a list (404,
    401, no list) answered: plain names, as before. The classification
    lives in models.go, reading plane.go's error strings (another agent's
    file; typed errors there are the follow-up), pinned by
    TestListFailureClassification. (3) `Upstream.Windows`, keyed like
    prices (`lookupModel`), 1 024 to 100 000 000 tokens, at most 256: it
    wins and is emitted as `contextWindow` with `contextWindowFrom:
    "admin"`; a provider's own window is normalised to `contextWindow`,
    `"upstream"`; aliases carry their target's. `PUT /llm/upstreams/<name>
    {windows}` by model (null removes), `bx llm upstream set --window`,
    the provider editor's *context windows* table, and *models…* (was
    *reasoning…*) lists each model's window and source.
  - **B. The template's budget** (compact.go `budget`, `contextNow`).
    `described: false`, or an unlisted model under an upstream in
    `upstreams_not_read`, is "not known yet": no budget, as D329. A window
    that is listed or an admin's is a fact, never raised. A window not
    listed gives an **assumed** budget: `max(32000, overhead + 24000)`,
    overhead being the prompt's fixed part (system prompt and tools, the
    part cutting messages can't shrink), under the workspace's setting —
    an ordinary instance with a small prompt keeps 32 000 (compat); a
    workspace agent gets ~55 000 and its stage 2, raised for its prompt,
    keeps half the room above it (10 500) instead of a negative keep. A
    known budget whose stage 2 would keep nothing still compacts and says
    `tight: true`. The step says why and with what: `reason` (`budget`,
    `idle`, `asked`), `window`, `windowFrom` (`listed`, `admin`,
    `assumed`, `unknown`), `overheadTokens`, and `budgetFrom` is a
    sentence in every case (`"config"` and `"default"` became one). The
    connection's `budget` carries the same facts and `inUse`; `/ws/state`'s
    models their window. xbind's `/xbin/system` card
    (`delegation.EffectiveBudget`) doesn't know the agent's prompt and still
    says 32 000 for an unlisted window: documented, not changed.
  - **What the assumed budget costs a small local model** whose server
    lists no window: before, a 32 000 budget on, say, a 32 768-token model
    "worked" by summarising nearly every turn; now its workspace agent
    assumes ~55 000 and the provider refuses a prompt between 32 768 and
    that. The fix for such a model is its window, set by an admin — then
    the budget is the window's and the line says `tight` honestly.
    **Rejected now, the follow-up:** overflow-then-compact-then-retry (on a
    provider's "context length exceeded", compact and resend once), which
    would make a larger assumption safe; a larger assumption without it;
    raising a known window.
  - **C. The pages say it** (ws/words.js, shared by the web page and the
    app's view; model/rules.js for the template's own page). The line: "…
    when the conversation reached its context budget" with "985k in use"
    and "budget 985k" as their own elements (the app writes them into the
    line: a `step` draws text alone), the budget's sentence under **Show
    the summary** (or **Show the budget** where nothing was folded); "…
    after 9 hours without activity. Set when this happens in Preferences:
    Summarise a conversation after it has rested" — words, not a control:
    no shell message opens Preferences (docs/native.md: only views that
    change nothing open for a message; `xbin:agent-open` takes needs,
    approvals, activity); "…because you asked"; tight: "…this model's
    window leaves no room beyond your agent's own instructions, so nearly
    every turn is. Switch this session to a model with a larger window"
    (with "or ask an admin to correct this model's window in the LLM
    connector" for an admin's). A step without `reason` reads as before.
    The scope chip shows the context after the model ("31k of 985k"; "40k
    in use" while no budget), its title the window and where it is from;
    the scope panel Context and Window rows; the model picker each model's
    window. The page reads the connection again 1.5 s after a run event.
    The app: the `connection` node's model text carries the context first
    ("31k of 985k, flash": the app's first run cut "fake-chat, 5k of 7…" —
    the figure is the part to keep) and its `label` the whole sentence — no new
    prop, no vocabulary revision; the scope sheet has the rows; the picker
    rows the window.
  - **Verified.** The tests above; the full backend suite; `make js-test`
    (the words of every reason, `tight`, an old step; the app's view saying
    the web's sentences), `native-check` (733/733), `agent-ui-check` (47
    scripts); harness `wsAgentPage@iso` (the context beside the model on a
    real xbind — the fake provider's 128 000-token window, "N of 77k", "as
    its provider lists it" — the panel's rows, the /compact line's "because
    you asked"), `agentIdle` (the dock's Preferences: the choice there and
    working), `llm` (the window column and an admin's window set in the
    editor). A real model (deepseek/deepseek-v4.1-flash through ai.aur.lu,
    the connector's configured list, `hack/ui-harness/passes/ctxreal.js`):
    the connector listed the model's window as 1 048 576 from the upstream;
    the strip read "19k of 985k", "20k of 985k", "21k of 985k", then "39k of
    985k", its title "…This model's window: 1,048,576 tokens, as its
    provider lists it."; the panel "Context 39k in use of 985k budget",
    "Window 1,048,576 tokens, as its provider lists it"; no compaction
    step; after the person's /compact the line read "Earlier turns were
    summarised because you asked". Only four of the twelve messages ran:
    the run's own cap (600 000 tokens a person a day in the connector, the
    brief's ceiling) was reached in the fourth — 28 requests, 596 240 input
    tokens (502 016 cached), most of them a research sub-agent's — and the
    connector refused the rest (the shell's quota banner; the turns ended
    in an error). So "twelve turns, no compaction" stands on the
    deterministic reproduction, not on the real run.
  - **Noticed, not changed.** A forced compaction whose summariser call
    fails (here: the quota) still writes its masking as a step, and the
    line says "summarised" though only old tool outputs were hidden — older
    than this (a masking-only step always read "Earlier turns were
    summarised"). The research sub-agent spends most of a short session's
    tokens. The scope panel's budget sentence had no side padding (D246's
    line; given the panel's padding now).

- **D333 — The LLM connector holds a call that met a short-term rate limit
  and makes it again, instead of passing the refusal on** (2026-12-14).
  The owner, after a heavy demo: "The model's provider failed (llm-gw 429
  Too Many Requests: {"error":{"code":"tpm","message":"token rate limit
  (1000000/min) reached","type":"rate_limit_exceeded"}}): trying again in
  30s — try 3 of 4. — the proxy should hold the request and backoff/retry
  internally … if retry backoff is less than eg 3 min, do internal
  backoff". That 429 was the upstream's (a relay's per-minute token limit),
  relayed as it came (`plane.go`, `Retry-After` passed on); the agent
  template then retried on its own schedule and said so in the
  conversation, and a coding agent such as OpenCode just showed it.
  - **The rule** (`internal/llm/hold.go`; the classifier and the waits in
    `sdk/llm/ratelimit.go`, shared with the `llm-gw` tile): held is an
    upstream's `429`, or its `503`/`529` that carries `Retry-After` (or
    `retry-after-ms`), whose body says no limit only a person lifts — a
    used-up quota or balance (`insufficient_quota`,
    `billing_hard_limit_reached`, "exceeded your current quota", "credit
    balance", "insufficient credit/balance") — nor one request too large
    for the limit itself (OpenAI's "Request too large … must be reduced",
    a 429 that no later try passes). Never a bare "billing" or "quota":
    OpenAI's per-minute messages point at the billing page, Gemini's say
    "quota exceeded" for a per-minute quota. An unknown 429 is short-term.
    The wait: `Retry-After` (seconds or an HTTP date), `retry-after-ms`,
    `x-ratelimit-reset-tokens`/`-requests` (the one whose remaining counter
    is the one at 0, else the larger), floored at 250 ms; else 1, 2, 4, 8,
    15, 30, 30… s less up to a fifth by jitter (never longer than the
    step, so a schedule's total is never past its nominal). A wait that
    ends past what is left of the call's budget is not waited for: the
    refusal is answered at once, as today, its `Retry-After` passed on —
    and so is the last refusal when the budget is spent.
  - **Three minutes** (`Settings.RateLimitHold`, seconds: 0 the default
    180, negative off — today's behaviour byte for byte, at most 600;
    lockable by the host's file; `bx llm hold`, `/xbin/llm` → *Rate
    limits*). A client's own wait for an answer's first byte is commonly
    five minutes; three leaves it room, and is past a per-minute limit's
    window twice over. Waiting is not free — the call holds its caller's
    slot (`concurrency`) and an open connection — but a held call costs
    the upstream nothing, and the alternative was the error.
  - **One gate per upstream, key and model, not one loop per call.** A
    held refusal sets the gate's "not before"; a call that arrives
    meanwhile waits at it instead of spending a round trip on a refusal.
    When the time comes the earliest waiting call (by arrival: a refused
    call keeps its place) goes alone as the probe; when it gets an answer
    that isn't a held refusal the gate opens and the rest follow, in
    arrival order; when it is refused again the gate moves on to the new
    time (one strike more on the backoff). A probe refused with a wait
    past its budget is answered and its place passes to the next waiting
    call — the gate does not open on a refusal. A probe whose client goes
    away before an answer passes its place on too. A refusal met by a call
    that went through while the gate was open shuts it (and counts a
    strike only if the gate was open: ten calls refused together are one
    episode). **Model in the key — a deviation from the brief's "per
    upstream (and key)"**: most providers limit per model (OpenAI per
    model and organisation), and with one gate per upstream a limited
    model's calls, taking turns as the probe, could hold another model's
    calls for the whole budget though nothing limits them. A relay that
    limits per key (the owner's case) then gets at most one probe per
    model at a time, still no herd. Tests:
    `TestHoldGateNoHerd` (ten calls while shut: the upstream sees one
    probe — the earliest — with the other ten provably queued, then ten;
    another model's call goes straight through; the admin view),
    `TestHoldProbeRefused`, `TestHoldProbeRefusedPastBudget`.
  - **Only a call nothing of whose answer was sent.** A refusal is the
    answer's status: nothing was relayed, the body was already buffered.
    A stream that fails midway is never made again. A client that goes
    away while held ends the wait at once and gives its slot back; no
    further upstream call is made for it (`TestHoldClientGoes`: 499, the
    slot free, one upstream call, metered as one failed request with no
    estimate).
  - **The connector's own short-term refusal** waits the same way: `enter`
    queues a caller at its cap, in arrival order per caller (a released
    slot is handed to the earliest waiter; no barging), for up to the same
    budget, before `xbin_llm_busy`; a slot's wait is spent from the budget
    the upstream hold gets. An admin's upstream test is never held (it says
    what the provider says now). **Quotas are left alone**: the shortest
    period a quota has is a UTC day (`tokensPerDay`, `costPerDay`), so a
    stopping quota's reset is never within three minutes but in the last
    three minutes of a day — not worth a mechanism.
  - **Accounting and saying it**: a held call is metered once (the final
    try's outcome; withheld tries are never returned by the plane); the
    call's log line carries `heldMs` and `tries`. The final answer —
    success or refusal — of a held call carries `X-XBin-LLM-Held:
    <milliseconds>; tries=<n>` (`sdkllm.HeldHeader`; `tries=0` when it
    never reached the upstream, e.g. `xbin_llm_busy` after the whole hold;
    no header on a call that wasn't held). Response headers from xbind's
    own API pass untouched (only inbound `X-XBin-*` is stripped), and the
    `llm-gw` tile copies every upstream header. `GET /llm/config`'s
    upstreams gain `holds: [{model, waiting, until?, probing?}]`, drawn on
    `/xbin/llm` under the provider's row.
  - **The agent template** (small): `llm_call` steps record `heldMs` and
    `heldTries` from the header; a 429 the connector already held (the
    header on the refusal) is not made again by the client's own quick
    retries (each would be held another budget — twelve minutes before the
    turn's first note), only by the turn's spaced ones, and their note
    says in plain words that the connector already held the call for so
    long over so many tries (`heldNote`).
  - **The `llm-gw` tile** holds by the same rule with the shared
    classifier and waits: 180 s in all (a constant, not a setting) in place
    of three tries at most 30 s apart; a used-up-quota 429 is no longer
    retried at all; `5xx` and transport retries keep their count (3) and
    spacing (0.4 s doubling, jittered) unless a `Retry-After` says
    otherwise (then that wait, when it ends within the 180 s); a retried
    answer carries `X-XBin-LLM-Held`. A workspace's copy changes only when
    its owner updates the tile.
  - **Rejected**: keep-alive bytes on a held stream (an SSE comment, or
    whitespace before a JSON body) to keep a client's header timer quiet —
    that writes the status line, committing a 200 before the outcome is
    known, so a refusal could no longer be answered as one. Answering the
    calls waiting at a gate with another call's long refusal (a 600 s
    `Retry-After`) without asking the upstream — it would answer requests
    the upstream might accept (one request's own refusal, another key);
    such a refusal is answered to its own call only and doesn't move the
    gate, and the waiters probe one at a time. A loop per call (each call
    backing off alone): N calls make N refusals per window — the herd the
    gate exists to stop. Leaving the retry to clients: the owner's point,
    a demo's CLIs show the error.
  - Tests (an injectable clock and jitter, no real waits):
    `sdk/llm` `TestThrottled` (the owner's body among OpenAI's, Gemini's,
    Anthropic's, relays' refusals), `TestRetryAfter`, `TestBackoff`;
    `internal/llm` `TestHoldRetryAfterThenOK` (both wires, streamed or
    not, translated: one answer, the header, metered once, the log line),
    `TestHoldOwnerBody`, `TestHoldNotHeld`, `TestHoldBackoffThenBudget`
    (asked at 0, 1, 3, 7, 15, 30, 60 … 180 s, then the refusal),
    `TestBusyWaitsForSlot`, `TestHoldOff`, `TestHoldSetting`; the template's
    `TestChatReadsTheConnectorsHold` and the held case of
    `TestWsEvalProviderFailureRetries`; the tile's `TestGateway*`;
    end to end through a real xbind, `test/llm` `TestConnectorHoldsRateLimits`
    (`hack/fakeopenai`'s new `POST /debug/refuse {n, retryAfter}`).

- **D334 — A tile agent that failed is sent on with xbin's own words, and a
  failure that was resolved says so where it is shown** (2026-12-14; the
  owner: "when a workspace agent gets info about tile agent error, eg
  'apps/jdg-ksiegi / OpenCode / failed / Open / rpc -32603: Internal
  error: this demo's request budget (300) is used up' … 1. the workspace
  agent should have a way to try and resolve that error
  non-interactively, eg preset prompts to send to the agent like 'resume'
  from some special tool, 2. once the related problem is resolved the
  workspace agent conversation should say the error but have some
  'resolved' flag on the element").
  - **What was there.** A failed turn leaves the session open in xbind
    (status `error`); the backend set the row `failed` and told the
    conversation. Then it stopped following it: the reconcile read only
    `starting`, `running` and `idle` rows, `tile_agent_message` refused a
    failed one ("it takes no message"), and `wsResumeWords` said only its
    person could send it on. So a failed card said "failed" for good, even
    after its person sent it on and it finished (the brief that started
    this took the card to turn "finished": it did not). No preset, no
    record of a failure, nothing that said it was resolved.
  - **The preset is xbind's** (`POST /delegate/term-sessions/{id}/nudge
    {preset, dryRun?}`, delegatenudge.go). The approval of a message to a
    tile agent that acts without asking (D251) guards the agent's words
    reaching a coding agent that acts on them; a preset has none, so it
    goes unasked. The body names the preset and nothing else
    (StrictDecode: any other key, a key in another case, a second preset
    are 400 `nudge-body`); the words are xbind's table's: `resume` ("Your
    last turn stopped with an error. Its cause may be gone now. Continue
    the task from where you stopped. If the same error comes back, stop
    and say so.") only after a turn that stopped with an error — the
    error is not quoted (review, 2026-12-14: the first build quoted
    xbind's record of it, ≤ 300 runes; an error's text can echo what
    somebody chose — a model's name the agent suggested at the start, a
    path, a page a tool read — and the one reason a preset goes unasked is
    that nobody's words but xbind's are in it);
    `report` ("In a few lines, say what is done, what is left, and what
    stopped you, if anything. Change nothing for this.") at rest. A new
    preset is a row of the table and its docs.
  - **The checks a message goes through, and what a preset keeps.** The
    gate: the credential's switches (DelegationGate: no sandbox, the
    workspace's switch, the pause; AgentGivenGate; AgentHeldGate), the
    handle (no-session), the session's tile by `bySession` (tileHidden,
    the conversation's scope, the orgs' `TileAllows`), the act rate limit
    (`allowAct`), `delegateStill` while it runs, the audit row. The
    handler: `MayDrive` (the person's own session), `delegateDrives` (its
    origin is this holder), `harnessCommand` (no "/"), the **mode rule**
    (a session that doesn't ask takes a text only as an approval of it),
    `sendRefusal` (the conversation's taint against the session's model),
    `ReservePrompt` (busy). A preset keeps every one but the mode rule —
    its reason to exist — with `harnessCommand` moot (the words are
    fixed); it is stricter in `endTargetOf` (D321's own rule: live, the
    person's, `MayKill`, seen by this conversation — `termVisible`: scope
    and orgs — and xbind's origin record this person's agent), refuses a
    session that waits for its person (`waits`) or works (`working`),
    `resume` after a turn that didn't fail (`not-failed`), the person's
    switch off (`nudge-off`), and asks `decideRefusal` again.
  - **It can't loop, by xbind's count.** In memory per live session
    (`delegateRuntime.nudges`, dropped with its session): at most two
    resumes in a row without a turn that ended well in between
    (`term.AgentTurnsOK`: a turn's end neither error nor cancelled; 409
    `resumed-twice`, "… tell <person>, with the error: «…»"), three
    presets a session in any 30 minutes (429 `nudge-limit`, Retry-After,
    "another can go at HH:MM UTC"); a preset whose prompt didn't go is
    taken back. Rejected: persisting it (sessions end with xbind).
  - **The person's switch**: agent preferences `nudge` (absent or true: on;
    false: off; `GET /delegate/state` says `nudge: false`), *Let my agent
    send its tile agents on after a failure* in Preferences (the dock's and
    the app's; on is armed like Allow — it widens what the agent does
    unasked; off is never held), as D327 added `idleCompact`.
  - **On the record**: the audit row names the session and the preset
    (`Call.Preset`), never the words; "What my agent did" says "Sent a
    tile agent on with xbin's resume words in <tile>" (web and app). The
    transcript: an approved follow-up was NOT attributed in a session's
    log (the user `message.delta` was `{role, text}`), so every prompt a
    person's agent sends — the brief, a message, a follow-up, a preset —
    now carries `from: "agent"`, and a preset its name (`preset`), set by
    xbind from the principal (`acp.Prompt.From/Preset`, the coalescer
    carries them); the Agent tab draws "sent by your workspace agent" /
    "xbin's resume words, sent by your workspace agent" on the bubble.
  - **The template** (ws_failures.go): `tile_agent_nudge {agent, preset,
    dry_run}`; a failed row is followed (reconcile, `wsLiveAgent`) while
    its session is open, takes a `tile_agent_message`, and a later failed
    turn is news (the same state, a later turn). The failure's update
    says: send it on once with the preset when the error reads as passing
    (rate limit, network or provider error, "try again"); tell the person
    when it needs them (a used-up quota or budget, a sign-in, a setting)
    and send it on once they say it is fixed; message it when it should
    work otherwise; tell the person with the error if it fails the same
    way after being sent on — or, with the switch off, tell them and that
    they can send it on from the tile's Agent tab. A refusal is the tool's
    answer in xbind's words (no refusal card). A failed session's end
    without another turn is not news (the failure was told).
  - **The record**: each failed turn of a followed tile agent is a row
    (`ws_failures`: the turn, when, the error as read, the update that told
    of it — `msg_id`, set when the update is delivered), the newest eight
    per tile agent. A later turn that ends without an error (idle, a higher
    turn) resolves what stands: `preset` (this backend's preset began that
    turn), `message` (its message did), `person` (this backend sent
    nothing since — the person or their own tab), `""` (it sent something,
    but a later turn ended it: resolved, who not known); a tile agent
    started with `resume` of it (`ws_agents.resumes`) that ends a turn well
    resolves it as `resume`. One whose session ended without a good turn
    stays unresolved. The update of the good turn says "Its earlier failure
    is resolved" once. Old rows have none; the cards carry
    `agents[].failures` only where there are some.
  - **Where it is shown.** The page: under the card's state, a line per
    failure that stands or was resolved within a day (three at most):
    when, the error, and the mark as its own element — **Resolved** (ok
    tone), the time and how ("sent on by your agent with xbin's words",
    "sent on by your agent's message", "sent on by you", "continued in a
    new session"), or **Not resolved** (bad tone); a card whose state is
    failed draws no line for its newest failure while it stands. The
    update that told of a failure (its message id) is drawn by the page
    with the mark on its folded line (one that stands first) and on the
    line about that tile agent; an update without a record reads as
    before. The native view: the same words on the update's toolcard (a
    chip, a notice each); the app's own tile-agent card (AgentCards.swift)
    lists the lines from the agent's record (`PageAgent.failures`, read
    again when the session comes to rest), the words ported
    (AgentNudgeWords, vectors `nudge-words.json` from the web's modules —
    delegation-words.json is at the 1 MiB cap).
  - **The strip's control (D313)** counts tile agents that wait for the
    person and those at work; a failed one is in neither, so none was
    added: a failure is the card's and the update's to say.
  - **Deviations.** `dryRun` in the body as well as the gate's dry-run
    header (both answer the same judge). The real-model run's cause is the
    scripted coding agent's `--fail-file` (every prompt fails with the
    file's line while it exists — "this demo's request budget (300) is
    used up" — removed: raised), not a connector quota: the connector's
    quotas are the person's (an org quota by the person's memberships, not
    the tile's), so a stopping one stops the workspace agent's own calls
    too.
  - **A real model** (2026-12-14, deepseek/deepseek-v4.1-flash, the
    rig's scenario 31, `hack/wsagent-real-run.sh --scenarios 31`; keep
    folder ~/buxon-keep/2026-12-14/nudge/real/). Told of the failure (in
    the same update as the start's approval: the scripted agent fails at
    once), it read the tile agent's result and told its person: "This
    looks like a used-up budget rather than a passing glitch, so I haven't
    sent it on again. Once the budget is restored (or reset) on your side,
    tell me and I'll send the same tile agent on once to continue where it
    stopped." To "It should work now." it called `tile_agent_nudge
    {"agent":"#1","preset":"resume"}` once, filed nothing, and the next
    update said "ended its turn … Its earlier failure is resolved". 12
    model calls, 263 674 tokens in. Every other check of the scenario held
    — its card's record resolved "by the preset", the update that told of
    it linked to the record, no request filed in the turn nor after. The
    rig's grade said fail on one — a bug of its own (it looked for the
    failure's update only after the start, and it came with the approval),
    fixed after, not run again; an earlier pass of the
    scenario lost its transcript to the page's 15-minute credential (the
    rig renews it now), and in it the model sent the tile agent a message
    of its own after it finished (a request; why is not known).
  - **Verified**: xbind's rules, each a refusal with its code
    (delegate_nudge_test.go; `-race -cpu 1,2 -count=10`), the template's
    evals and records, `hack/tile-check.sh agent`, `make js-check js-test
    native-check agent-ui-check` (48 scripts, ws-failures.mjs new), the
    UI harness (`wsAgentPage@iso`, `approvalsUx`, `journeyAgent`,
    `agentIdle` with the switch: 274 checks), `make swift-test app-check
    swift-stubcheck`, uitest-stubcheck; on the Mac mini (iPhone, iOS 27.2,
    an isolated e2e xbind): XbinWorkspaceAgentNudgeTests (the switch; a
    failed tile agent's card, then Resolved "sent on by you" once its
    person sent it on), XbinWorkspaceAgentParityTests,
    XbinWorkspaceAgentEndTests and StatesTests test22 — 8 run, all passed
    (the switch's footer lookup needed one fix). Not run: a real coding
    agent's failed turn (only the scripted one's), the iPad, a real device.
    `make check` green once D334's lines were split out of two files past
    the size cap (internal/term/agentdelta.go; the Preferences mode words
    moved to web/agent-prefs.js, re-exported).

- **D335 — A message the person writes instead of deciding takes the place
  of what waited: the agent withdraws it before that turn** (2026-12-15;
  amends D302's S7; builder page `docs/workspace-agent.md`, wire
  `docs/protocol/delegation.md` §The chrome, the template's `API.md`
  §Workspace mode, "What waits is withdrawn when the person writes instead
  of deciding").
  - **The owner's words.** "Workspace agent -> when I provide feedback to a
    Plan it doesn't get dismissed (should be after a feedback message is
    sent imo)". And when the docked approvals were designed (D302,
    2026-12-08): "…ideally would take over input, such that approval must
    be dealt with right there - I guess keeping input as 'dismiss and do
    something else'".
  - **The bug.** D302's S7 said "setting aside, sending a message, closing
    the dock decide nothing". So a person who chose "Or tell your agent
    what to do instead…" under a docked plan and wrote their feedback left
    the plan waiting — still "needs you", still a strip, still pending at
    xbind — beside the agent's next proposal. The plan review's own "Ask
    for changes…" (D269) rejects; the foot's way did not.
  - **The rule.** The trigger is the person's choice of "Or tell your agent
    what to do instead…" on what waits AND then a message sent in that
    conversation. Nothing else: Esc, Not now, closing the dock, a draft
    thrown away, a message queued before the item existed, a message sent
    after they opened the review again — S7 stays true for each. The
    effect: everything that waited for the person in that conversation when
    they chose it (the ids the page holds in `waits()`) is withdrawn by the
    agent's backend BEFORE that message's turn — at xbind, and in its own
    record as the person's doing (`by: person`; a brief whose start it was
    becomes `aside`) — so the card says "Withdrawn: you told your agent
    what to do instead" (a brief: "Not started: …"), never "Withdrawn by
    the agent", and nothing of it counts as needing the person anywhere
    (xbind's lists drive the strip, tray, counts and Home row). Requests,
    plans and briefs alike.
  - **The model is told by xbin, deterministically**, not by prompt text
    (the system prompt is at its 16 KiB budget): the message's
    `meta.instead` is read at assembly as one line before the person's
    words, like the context chip's — `[xbin: your person wrote this message
    instead of deciding what waited for them, so xbin withdrew request 1
    (…). It no longer waits for them, and replaces: can't name it. File a
    new one only if it is still wanted after what they say.]` (plural: "…
    request 1 (…) and request 2 (…). They no longer wait…"). One xbind
    wouldn't withdraw — decided meanwhile — is "Not withdrawn: Request 3
    (…) no longer waits for your person — <what became of it>", or "still
    waits for their decision: xbin couldn't be asked…". The message goes
    either way. No update is owed for what was withdrawn so.
  - **Wire (additive).** The page sends the ids with the message: `POST
    /runs/{id}/message {text, instead: [ids]}`; the backend intersects them
    with its own `pending`/`proposed` rows of that session (at most 16; an
    id of another conversation's, a local `brief:` ref or a made-up one is
    no part of it). The chrome arms the page with `xbin:agent-docked
    {expanded: false, focus: true, instead: true}` — a field of its own,
    not `{expanded: false, focus: true}` alone as first planned: the dock
    says that too after a decision with nothing next (`_footDone` hands the
    caret back to the composer), and the page's `waits()` still holds the
    decided id until xbind's event arrives — arming on it would have sent
    a decided id as "instead" and told the model a false thing. Disarmed by
    any other `xbin:agent-docked` (an approval shown again), another
    session, the message itself, and nothing of those ids waiting any more.
    While armed the placeholder says "Say what to do instead — sending
    withdraws what waits". An older page ignores the field; an older app
    never sends it.
  - **iOS** (the owner's standing rule: an agent feature ships with iOS
    matching). The app's docked approval has the same control under Review…
    and Not now, the web foot's words (`AgentBridge.insteadLabel`, pinned to
    `FOOT.tell` by hack/agent-foot.test.mjs): it sets the item aside, puts
    the caret in the native view's message box (a renderer service,
    `XbinServices.composerFocus`: no vocabulary change) and tells the view
    the same `xbin:agent-docked {…, instead: true}` through `xbn.agent` (the
    channel `xbin:agent-context` already rides); Review… from the dock tells
    it `{expanded: true}` — disarmed. The view shares the store, so it
    arms, says the placeholder and sends `instead` as the web page does. A
    request withdrawn so is the view's own card, as a session the agent
    ended is (D321): the app draws a `request` from xbind's reading, which
    says only that the agent withdrew it. No vocabulary revision: the
    workspace agent is sealed (xbind's own), so a new app meets an older
    view only against an older xbind, which the owner ruled out of scope
    for the app (2026-11-21); an older app never shows the control.
  - **Rejected.** Withdrawing when the person merely chooses to write (the
    choice is not an answer until something is sent; Esc and Not now stay
    free). A prompt instruction ("if the person writes instead, withdraw")
    — nondeterministic, and no budget. Withdrawing from the page or the
    chrome at xbind directly (the page holds no session; the chrome doesn't
    know when the message is sent — the backend sees the message and its
    turn in one place). An xbind field for "withdrawn because the person
    wrote" (the backend's record already says it; xbind's API unchanged).
  - **Verified** (2026-12-15): the template's Go tests (ws_instead_test.go:
    both kinds withdrawn before the turn, the model's line, one decided
    meanwhile, a brief set aside, another conversation's id untouched;
    negative: the wiring off fails all three) and the whole suite
    (`hack/tile-check.sh agent`); node: agent-foot, agent-template-ws-page,
    agent-template-native-ws (negative: the view not reading the app's
    message fails it); `make agent-ui-check` (48 scripts; ws-page's new
    checks — negative: without the field, two fail); the UI harness
    `approvalDock` — [fake] at 560/380, [real] against the real holder and
    the scripted model: xbind says `withdrawn`, the foot is gone, the card's
    words, the model's line echoed back by the scripted model; negative
    (the dock not saying `instead`): [real] fails with "xbind says pending",
    the owner's report — and `wsAgentPage`; `make check`; `make swift-test
    app-check swift-stubcheck`, the UITests stubcheck; on the Mac mini
    (iPhone simulator, an isolated e2e xbind with the workspace agent):
    XbinWorkspaceAgentDockTests, both tests (the new
    testTellInsteadWithdrawsWhatWaitsOnSend: the control, the caret and
    the keyboard, the placeholder, xbind `withdrawn` after the send, the
    dock gone, the card's words). Not run: a real model (the line is
    xbin's, deterministic; what a real model does with it is not seen),
    the iPad, a real device, journeyRealMore (its `aside()` + message now
    withdraws what waited, by design). Screenshots:
    ~/buxon-keep/2026-12-15/instead/.
- **D336 — A plan's binding between two tiles it is still to build waits
  for both, pinned to what the line says the provider is to provide
  (2026-12-15; the owner, on a limitation his workspace agent reported —
  "xbin won't allow the interface bindings in the same plan as the tiles
  that are yet to declare them — the bindings have to come after the
  tiles are built. I'll propose the five tiles and their agents now, then
  wire the links in a follow-up plan once the tile agents have reported."
  — "maybe somehow allow to pre-declare that?"; D279's own source: "let's
  allow plans to pre-approve actions like future binding, such that the
  user only needs to review one plan").** internal/broker plan_bothwait.go
  (previewBothWait, provideSide, bothWaitStateIn, bindingLineArgs),
  plan.go (the dispatch, waitsOn, PreviewWait, waitStateIn),
  plan_slotwait.go (slotSideState, the words), plan_pick.go, netfn.go,
  changeset.go; internal/delegation (WaitOnBoth, BothWait, Awaited, the
  lapse); web/agent-result-words.js (waitWhat), agent-plan-words.js
  (waitingWords) and their Swift ports (DelegationWords,
  DelegationPlanWords, AgentPageCards), vectors in end-words.json; the
  agent template's ws_plan_slots.go (wsProvideParagraph,
  wsProvideWaits), ws_tools_plan.go; docs/protocol/delegation.md §Lines
  that wait, docs/workspace-agent.md, the template's API.md.
  - **Amends D279's "Why a two-ended wait doesn't wait".** Its reason —
    "a slot not declared bound to a tile that provides nothing yet would
    pin nothing on either side: the approval would be for whatever two
    coding agents write" — holds for a line that says nothing of the
    provider. The owner's answer is to let the plan say it: the line
    carries `provides: {service, role?}`, what the provider is to
    declare, and the approval is pinned to that. Then both sides are
    pinned — the slot by its name (an http slot of no service or of that
    service, as a slot wait accepts), the provider by that one http
    provide of that service granting that role — and nothing but exactly
    that binding can come of the approval.
  - **The rule.** `binding.set {component, slot, provider, provides}` is
    a **both-ends wait** (`wait.on: "both"`) when: one provider, no route,
    not a remove; the consumer is a tile an earlier line creates or one
    that exists, an earlier line starts a tile agent in it, and its slot
    is still to be declared; the provider is a tile (existing or planned)
    — not the consumer, not by instance, not one of xbind's services — an
    earlier line starts a tile agent in it too, and it provides no http
    interface yet; and its person can apply it themselves (personal, or
    `mayApplyAdmin`), as for a slot wait. Pinned
    (`PlanWait{On: both, Component, Slot, Tile, Kind: http, Service,
    Role}` hashed into `pin`); its role is the binding's limit
    (`cappedRole`, `BindingCaps`). State (`bothWaitStateIn`): gone with
    either tile; the slot judged exactly as a slot wait judges it
    (`slotSideState`, factored out of `slotWaitStateIn`, words
    unchanged); the provider pending while it provides no http interface,
    held when it provides several, another service (one of no service
    included), another role, or by instance; ready only when both are.
    Every other rule of a waiting line is the one code path it was: the
    stop and pause rules, both tiles' identities and owners, `Was`, the
    agent refusals, warnings the person did not see, at most once,
    `MaxWait`, cancel and lapse, the bind re-read under the registry's
    lock (`waitStateIn` dispatches), the person's rights read again
    (`PreviewWait`'s ordinary preview), an early declaration judged at
    once; only `binding.set` waits (`TestOnlyABindingWaits` now also
    proposes every binding with `provides`).
  - **Either end may already stand (a change to the design as given).**
    The design asked for a provider with no http provide and a slot not
    declared. But Apply describes each line again against the registry
    as it stands (`previewLine` with the applied starts) and holds a
    deferred line to its `pin` (`lineStale`): a tile agent acting
    without asking (D251) that writes its end before Apply reaches the
    binding — five tiles and five agents make that likely — would turn
    the approved line `stale` (provider first: it read as a slot wait, a
    different pin) or `failed` (slot first: a declared slot of no service
    bound to a tile that provides nothing). So a line that carries
    `provides`, between two tiles a start of the plan builds, is the
    both-ends wait whenever each end is still to come **or already stands
    exactly as pinned**: the same pin, words and needs whichever end came
    first. It widens nothing — the pin is the same; a provider already
    providing exactly that, with a start in it, is described as the
    both-ends wait (provider side ready) where the design said slot wait;
    and an end that declared otherwise before Apply fails the line, as a
    slot wait whose slot came early otherwise does (it is not held).
    Once approved, `PreviewWait` drops `provides` from the op for the
    ordinary preview of the binding (the pin was judged just before, and
    is judged again under the bind's lock).
  - **`provides` widens nothing else.** On a slot wait (the provider has
    no start in the plan and provides one http service) it must equal
    that provide's service and role, else blocked with what the tile
    provides; on a slot that is already declared it is **refused** — the
    stricter of the two readings the design left open (a declared slot is
    bound to what its provider provides; "provides" is for a slot still
    to be declared); on any other binding (no starts) refused; on
    `binding.remove` 400. A line with `provides` takes no pick (D280):
    its provider is pinned to what it says. Without `provides`, both ends
    unbuilt stays blocked, `later`, and xbind's words now teach the way:
    "To wait for both, say on this line what apps/dice is to provide:
    "provides": {"service": <a name, such as crm>, "role": <reader if
    left out>}. Or propose it again …" — `later` so the agent reads them
    (a blocked line's words reach it only so) and the line is never
    offered to Ask an admin. The template's note on a `later` line now
    says "Do what xbin says: mend that line, or leave it out now …".
  - **The words.** On the review: "applies once apps/bot declares the
    slot crm and apps/crm provides crm for the role reader; nothing is
    bound until then", "xbin applies it by itself, as you, when apps/bot's
    manifest declares crm as an http slot and apps/crm's declares crm, for
    the role reader, as its one http interface — and only that: if either
    declares anything else it is not bound, and you are told", the 24
    hours, "once bound: … can call apps/crm as reader"; `afterText`
    "apps/crm, once apps/bot declares crm and apps/crm provides crm".
    Clients: "… declares the slot crm and apps/crm provides crm";
    "waits: … once both its tiles declare what you approved"; an unknown
    `on` reads as what the line waits for (web and iOS alike).
  - **The workspace agent.** `plan_propose`'s description gains "— both
    ends unbuilt: give it provides, after both starts" and its `kind`
    parameter the rule; the system prompt is untouched (at its budget).
    Filing, the backend appends to the consumer's start the slot
    paragraph (unchanged) and to the provider's its mirror: `Add to
    "provides" in this tile's xbin.json, exactly so and keeping what is
    there: "crm": {"kind": "http", "service": "crm", "role": "reader"} —
    this tile's one http interface, which your person's plan binds
    apps/bot to. xbin binds it by itself once both tiles declare their
    ends exactly so: serve that interface from this tile's backend;
    another service or role, or a second http interface, is not what was
    approved, and nothing is bound.` Unlike the slot paragraph it names
    the service and role: they are what the person approves, and the
    line takes no pick.
  - **Left out:** kinds other than http; several providers or a route; a
    provider that already provides several http services; pre-declaring
    on a tile no line of this plan starts an agent in.
  - **One plan pins a tile bound ahead alike (amended the same day, on
    review: the owner's five tiles had three reading one invoices tile).**
    Each line is described alone, so two both-ends lines of one plan that
    said different services or roles of one provider were both approved
    and then held each other until both lapsed. Describing a plan (dry run
    and filing alike, and a pick's description), the server now blocks,
    `later`, a waiting line whose provider an earlier waiting line of the
    plan pins otherwise when either of them is a both-ends wait
    (server/planwait.go `pinConflict`, called from planLines.line): "line
    7 says apps/crm is to provide crm for the role reader, and this line
    says sales for the role reader: a tile bound ahead provides one http
    interface — say the same on every line that binds it" (an earlier
    provide wait: "line 4 waits for apps/crm to provide mcp …"). Lines that
    say the same all wait and all bind. A slot wait can't differ from a
    both-ends line on the same tile — both are held to the provider's one
    http provide as it stands —, so only the provide wait is checked of
    the mixed pairs. The provider's brief says the provide once and names
    every tile bound to it (it named only the first).
  - **A real model** (2026-12-15, deepseek/deepseek-v4.1-flash,
    `hack/wsagent-real-run.sh --scenarios both`, the template-level
    `TestWsRealBothPlan` against xbind's fake; keep folder
    ~/buxon-keep/2026-12-15/bothwait/). Asked "Make two new tiles: Leads,
    which keeps our sales leads and has an API that lists the new ones,
    and Digest, which reads the new leads from Leads every morning and
    shows a short summary of them" — nothing said of plans or of
    `provides` —, it put `"provides": {"service": "leads", "role":
    "reader"}` on the binding by itself, in one plan with both creations
    and a start in each, both times it reached `plan_propose` (runs 2 and
    3), and wrote into the provider's brief that it declares "service
    leads, role reader". No run passed the rig's grade, for reasons that
    are not D336's: run 1's grader deadlocked on the fake's lock after the
    turn (fixed); run 2 filed the plan, but the fake took only the static
    starter for an empty tile and the model chose `builtin:starter`, so
    the line was not marked as a both-ends wait and no brief was amended
    (the fake fixed); run 3's first `plan_propose` left a line without
    "why" (the template refused it, as in run 2), and its retry came as
    DeepSeek's raw tool-call text, not a call: no plan was filed. 8 and 6
    model calls, 180 k and 123 k tokens in. Not run again.
  - **Verified**: the broker's preview table (every way a line with
    `provides` is described, each blocked variant with its words), the
    state function, and through the server the apply / hold / cancel /
    lapse / pause paths, ends declared before Apply (either, both, one
    otherwise), the bind re-read under the lock, and `TestOnlyABindingWaits`
    over every binding with `provides` (plan_bothwait_test.go;
    `taskset -c 0,1 go test -cpu 1,2 -count=20`, 535 s, green); the
    template's paragraphs and evals (`hack/tile-check.sh agent`); the
    words' vectors (end-words.json) on web and iOS (`make swift-test
    app-check swift-stubcheck` on Linux; no Mac run: words only); one
    integration test end to end with the scripted coding agents writing
    the manifests (TestWorkspaceAgentBindsTwoNewTiles: slot first —
    waiting, unheld —, a provide of another role — held, said once, not
    bound —, then as approved — bound once); `make check`, `make
    integration` (1843 passed, 21 skipped), `make agent-ui-check` (48).
    Not run: the UI harness; a real coding agent writing either manifest.
- **D337 — A decided plan's card lists its lines as one aligned table of
  elements** (2026-12-15; the owner, on the card in his screenshots: "The X
  of X changes applied element - Change the sentence rendering to actual ui
  elements, like + apps/pit [template-icon] Starter [yours]; Applied;
  Rendered in some coherently aligned table").
  - **What it was.** Ten numbered sentences of xbind's ("Create the tile
    apps/faktury from the template Starter (starter) — yours ✓ applied"),
    the outcome trailing each wherever the sentence ended — two lines a
    line at 443 px, the status at a different x on every one.
  - **What it is.** One grid for the whole list (each line a subgrid row):
    its number, the action's glyph (plus: a tile; the page's tile agent
    glyph: a start; link: a binding), the tile, the details as elements of
    their own, the status — a glyph and a short word in its tone
    ("Applied", "Failed", "Not applied", "Skipped", "Left out", "Sent to an
    admin", "Lapsed", "Cancelled", "Waiting", "Needs an admin", "Can’t be
    applied": the card's words before, cut at their " — ") — in a column
    of its own, at one x. What a status means beyond its word (what it
    waits for, "never applied", xbind's sentence for a wait held, its
    reason, "changed by your person") is a line under the details.
    tile.create: the path, the template's glyph and its title, a chip for
    whose ("yours", "org <id>"); agent.start: the path, the coding agent
    as the tile agent cards under it show it, "model …", "mode …" when
    named, "acts without asking" / "asks before acting"; binding.set /
    .remove: the component, the slot, an arrow (an "unbind" chip), the
    provider(s), the role when xbind's wait names one. Any other kind, a
    binding with a route or an added provider, an owner the row doesn't
    know, a record from before: xbind's sentence across the tile's and the
    details' columns — never a guessed part, never a line dropped.
  - **Where the parts come from.** xbind's own record of each line, kept by
    the backend at the decision (ws_tools_plan.go wsPlanLines; additive on
    the cards route, API.md): `args` (only the names a row draws, each at
    most 200 bytes, a list at most 32 — never a brief), `start` (xbind's
    resolution of an agent.start: provider, providerName, mode, asks,
    model), `role` and `held` of a wait, and `templateName` — the template's
    title from xbind's template list, read when the plan is proposed (the
    list is read then anyway): xbind's item says the title only inside its
    sentence, and adding it to xbind's `after` would move every pending
    tile.create line's basis (stale across an upgrade). A plan proposed
    before this and decided after names its template by its id. The SDK's
    `ChangeSetItem` gains `Start`.
  - **Widths.** The table is a container: from 520 px of it (the 666 px
    dock) the tile is a column of its own (at most 30 % of the table), so
    a template's name and a coding agent start at one x; narrower (the dock
    at 432–443 px) the tile and its details flow in one cell and the status
    keeps its column. A long path breaks inside its column with its full
    text in a title; nothing scrolls sideways; a status never wraps.
  - **The app.** A decided plan in the app is the app's own `request` card
    (drawn from xbind's change set, D233/D318), not the template's native
    view: AgentCards.swift draws the same rows in a SwiftUI Grid (number,
    glyph, the tile and its elements flowing as chips, the status at one
    x; at the accessibility sizes the status goes under the details), each
    row one accessibility element reading xbind's sentence and the
    outcome. XbinCore ports the rows (AgentPlanRows.swift), held to the
    page's planRows by the end-words vectors; the template's title comes
    from the agent's record (PageCard.templates). The native vocabulary is
    unchanged.
  - **Not changed.** The card's head (count, time, the plan's title) and
    Open; xbin's review of a pending plan (web/bx-agent-changes.js).
- **D338 — The base image carries the coding agents' latest versions, and
  every claim the code makes about them was checked again on the new
  binaries** (2026-12-15; the owner: "For builtin acp harnesses like claude
  code -> 1. update current to latest"). Claude Code 2.1.280 → 2.1.347
  (claude-agent-acp 0.81.1 → 0.117.1), Codex 0.156.1 → 0.177.4 (codex-acp
  1.13.1 → 2.15.0, a major step), Gemini CLI 0.60.0 → 0.73.0, OpenCode
  1.18.32 → 2.5.1 (a major step), node 22.23.3 → 22.24.0.
  - **The rule kept.** A pin moves only with its claims: the catalog
    (`sdk/acp/providers.go`), what each CLI is told of a sandbox's
    directories (`reach.go`), the connector's environment (`connector.go`),
    the sign-in screens (`signin.go`, `guided.go`), the credential and
    auth-state readings, the OpenCode seeding (D306) and the agent
    template's own readings each name the version they were read from; all
    were run against the new image (raw ACP probes, scripted model
    endpoints, pty captures, whole turns on a real model through the
    connector for Codex and OpenCode — `test/llm` `TestHarnessReal`).
  - **What the new versions changed, and what xbin does.**
    - *A start that names no mode.* claude-agent-acp 0.117 opens a new
      session in `auto` (a model decides its asks); 0.81 opened in
      `default`. The SDK now sets `Provider.DefaultMode` like any other
      mode when `Config.Mode` is empty, and keeps the mode the adapter
      reports while it answers `set_mode` (`auto` on a model without it
      runs as `acceptEdits`); a `Strict` start fails when that mode is not
      `Safe`. xbind and the agent template already named a mode; any other
      user of the SDK did not have to.
    - *Codex's modes.* Four: `read-only` is now Codex's read-only sandbox
      (it was its workspace-write one), `workspace-write` is new, then
      `agent` and `agent-full-access`. The catalog lists `workspace-write`
      as an ordinary mode (unknown, it was refused by default). Inside
      xbin's sandbox D312 holds: its own sandbox cannot start there, its
      full access asks nothing more, and that is where it starts.
    - *OpenCode where only the connector may serve.* OpenCode 2.x ranks a
      config file's `enabled_providers` / `disabled_providers` (the
      person's, a tile's) above the inline configuration xbin gives it;
      1.18 merged the inline one last. The environment alone no longer
      holds the rule, so xbind reads the session once it opened: the model
      it is on, and every model it offers, must be the connector's, or the
      session is ended before any prompt with the model named. Reading
      every offered model, not only the current one: another provider's
      model in the list means that provider is enabled, and an agent
      defined in the tile can name it without the session's model ever
      changing.
    - *Claude Code's sign-in words.* 2.1.347 refuses what isn't a whole
      code in new words and no longer waits for Enter after one; a failed
      login reads "Couldn't log in". `Signin.InvalidMore` and `FailMore`
      carry the new wordings beside the old ones, which images a sandbox
      still pins keep using.
    - *OpenCode's package install.* 2.5.1 starts none of its own; D306's
      seeding is harmless there and stays for older images.
  - **Rejected.** Taking the tile's and the person's OpenCode configuration
    away where only the connector may serve (`OPENCODE_DISABLE_PROJECT_CONFIG`,
    `OPENCODE_CONFIG_DIR`): it would hold the rule by the environment
    again, but drops the tile's own agents for everyone under such a rule;
    the check on what the session offers holds it without that. Dropping
    the old adapters' option ids and wordings: a sandbox pinned to an older
    image still runs them.
  - **Left open.** OpenCode 2.x keeps a sign-in as a row of `opencode.db`
    beside its sessions: `LoginFiles` (its `auth.json`) no longer sees an
    `opencode auth login`, so own-first does not count it and a copied home
    keeps it. A person's "Always approve" has no Codex mode in a confined
    sandbox, although `read-only` and `workspace-write` ask before every
    edit and command there. `_auth/status_update` is interim upstream; the
    adapters also send `auth/status_update`, which xbin ignores for now.
    Not run: a real Claude sign-in and turn (no Anthropic-wire endpoint at
    hand), a Gemini turn, Codex where its own sandbox works.
- **D339 — The coding agents' versions are managed at runtime: a store of
  releases, bound read-only into every sandbox, installed and checked in
  sandboxes, switched with one click** (2026-12-15; the owner: "For builtin
  acp harnesses like claude code -> 1. update current to latest, 2. build
  some update mechanism which can be managed from the admin panel,
  including enabling auto-update, enabling/disabling which harnesses are
  shown workspace-wide").
  - **Problem.** The four coding agents (sdk/acp ids `claude`, `codex`,
    `gemini`, `opencode`) are programs the base image carries
    (docker/rootfs.Dockerfile). A new upstream version waited for an xbin
    release, and a sandbox whose layer is pinned to an older base
    (internal/layers) kept that base's programs after an upgrade.
  - **Shape.** A *release* is one install of a harness's packages in a
    directory of its own, made at runtime and never changed afterwards
    (internal/harness). The store — `XBIN_HARNESS_DIR`, which
    deploy/install.sh sets to `$PREFIX/harnesses` beside the base image
    (not a `rootfs-…` name: layers.GC removes unpinned ones); else
    `<workspace>/.xbin/harness` — holds `state.json` (xbind's, 0600, atomic
    rename), `store/<id>/<release>/` and `staging/`. One helper (Mount /
    Hold) gives each launch the bind of `store/` read-only at
    `/opt/xbin/harness` — always, even empty, so a long-lived sandbox sees
    a release installed after it started — and the active releases'
    `bin/` before `sandbox.RootfsPATH`; the launch holds those releases
    until it ends. Its callers: terminals and agent sessions (the
    sandbox's env, which is the agent host's too — the adapter is resolved
    on it —, and the read guard's AllowUnder), the guided sign-in's CLI,
    tile sandboxes (namespace and VM: the launch's binds, the command
    env's PATH default, under a definition's or a command's own). The
    image's programs stay where they are: "built in" is always there.
  - **Nothing runs as xbind on what a sandbox wrote.** Every file under
    `store/` and `staging/` was written by the install sandbox: xbind never
    executes, parses or follows a link in it; it measures (`confine.
    DiskUsage`) and removes (`confine.RemoveAll`) it confined, and lists
    only the store's own directories (names, never followed) to clean at
    boot. `state.json` is never derived from the store: a release's
    versions are the ones xbind asked for, verified by the check's bounded
    one-line output, compared as strings. Names and versions reach a
    command line only from xbind's catalog (`internal/harness/catalog.go`
    — install knowledge is xbind's, not the SDK's) and from versions that
    matched `^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$` (≤ 64 bytes); the
    two shell scripts (bun/npm, the GitHub tarball) are constants, the
    packages travel as arguments and everything else as environment
    variables.
  - **Lifecycle.** Check: xbind's own HTTPS GETs (1 MiB, 20 s, no
    redirect off the base's host) to the npm registry and GitHub's release
    API, or mirrors (`XBIN_HARNESS_NPM_REGISTRY`, `XBIN_HARNESS_GITHUB_API`);
    when an admin opens the section and the last check is over 6 h old, on
    "Check now", daily while the workspace setting `harnessAutoUpdate`
    (default off) is on — with it off xbind sends nothing on its own
    schedule. Install (one at a time): `confine.Run` with `NetInternet`,
    the current base as the root, the staging directory mounted where the
    release will be in sandboxes (`DirFrom` →
    `/opt/xbin/harness/<id>/<release>`), npm packages by the base's `bun
    add -g --ignore-scripts` (`npm install -g --prefix --ignore-scripts`
    without a working bun), OpenCode's tarball checked against the API's
    sha256 digest when it gives one; 15 min, 256 KiB of output, a 3 GiB
    tmpfs for the caches (which stay out of the release), 2 GiB for the
    release, measured after. Check the release: a sandbox with **no
    network**, the staging directory read-only, the daemon's bx bound
    read-only: `bx __harness-probe` (internal/harness/probe, on sdk/acp)
    asks every program `--version` and the adapter ACP `initialize`;
    each must say the version asked for as a word, the adapter protocol
    version 1. Only then is the directory renamed into `store/` and the
    state written: a crash leaves the old state (and a staging directory
    or an unnamed release, both removed at the next boot) or the new one,
    never a half-made active release. A release that fails is removed, its
    versions remembered as failed (auto-update doesn't try them again;
    "Update" does), the reason kept; with auto-update on a failure raises
    one admin alert (`harness-update`, dismissable). Roll back: "use
    built-in" or any kept release, no download. After an xbin upgrade
    (the base version differs from the one the state saw) a release the
    base carries versions at least as new as retires by itself. GC keeps
    the active release and the one before it; others go once retired for
    72 h and held by no live sandbox this xbind started.
  - **API and settings.** `GET /agent/harnesses`, `POST
    /agent/harnesses/check`, `POST /agent/harnesses/{id}/update` (202; 409
    while an install runs), `POST /agent/harnesses/{id}/use`, `POST
    /agent/harnesses/alert/dismiss` — a workspace admin's in their own
    session (personAdmin); the dismissal also the shell an admin drives
    (AdminShell, as the LLM connector's setup alert, D226). The `harnesses`
    event, admins' sockets, no data. `GET /agent/providers` rows gain
    `version` (the CLI's, managed or built in; absent when unknown). "Shown
    workspace-wide" is the existing bound (`GET/PUT /agents/policy`,
    `harnesses`), edited by the admin section. `bx harness list | check |
    update <id> | use <id> <release> | auto on|off`; `bx settings` knows
    `harness-auto-update`. Built-in versions come from
    `/etc/xbin-harness-versions` (the Dockerfile writes it from its ARGs);
    a base without it has unknown versions: every newer one is an update,
    nothing retires.
  - **Without isolation** the store is unavailable with its reason, and no
    session, PATH or bind changes; with isolation and an empty store the
    only change is the empty read-only bind.
  - **Choices the design left open** (2026-12-15, the implementation): a
    fifth route, `POST /agent/harnesses/alert/dismiss`, for the alert; the
    alert raised by auto-update's failures only (an admin's own Update
    shows its failure in the section); `releases[].active` and `.previous`
    in the view; release ids `r<unix seconds>`, the next free second when
    taken; built-in versions `""` when the base doesn't say; (retirement:
    see the amendment below); a tile sandbox's commands take the PATH
    active when each starts, held by the sandbox's hold; the check's adapter must be a
    program of the release; the probe is given the PATH its programs run
    with (`--path`) and the install scripts export it themselves — a
    confined run's environment begins with confine's own PATH, which has
    no node, and npm programs are `#!/usr/bin/env node` scripts (found by
    the live run: the first check of claude failed on it); OpenCode's
    tarball always from github.com, a GitHub API mirror or not.
  - **Verified** (2026-12-15): unit tests of every piece — the version
    rule and the base's manifest, the index against hostile registries
    (oversized, shell and path in a version, redirects to another host,
    bad digests), the state's round trip and validation, the service with
    a fake sandbox and clock (activation, failed installs and checks, the
    alert, crash points incl. an unwritable state after the rename,
    retirement after an upgrade, GC with holds and the 72 h rule, the loop
    with auto-update off and on), the probe, the routes' audiences, the
    providers rows, bx harness; real sandboxes with no network
    (`TestSandboxedInstallAndCheck`: a node-script fixture release
    installed, checked, read-only to root in a sandbox;
    `TestTermHarnessStore`: a restricted and an admin's terminal and an
    agent session run the release, nine write and mount attempts as root
    fail, the store is unchanged; no provider is told it may reach it);
    end to end on a fixture-built xbind (`TestHarnessStoreLive`: install,
    the agent session's adapter, a non-admin's terminal and a tile
    sandbox, use built-in, a failed auto-update's alert and dismissal, a
    non-admin refused); the real registries once, gated by
    `XBIN_HARNESS_LIVE=1`, on a base with Claude Code 2.1.280: an update
    found for all four, claude updated to claude-agent-acp 0.117.1 and
    Claude Code 2.1.347 in 4 s, a new agent session's adapter reported
    0.117.1, a terminal ran `claude` 2.1.347 from the release. `make check`
    green; `make integration` 1869 passed, 23 skipped (the 21 known, the
    live run and the example writer), the one failure an end-to-end golden
    of GET /workspace-settings, fixed. Not verified: an install of codex,
    gemini or opencode (their checks found updates; none was installed),
    the npm fallback without bun, VM sandboxes (no VM assets here), the
    image's manifest step (the image was not rebuilt), the UI.
  - **Amended the same day, on review: each image runs the newer of its
    own version and the release.** The first cut put the active releases
    on every PATH and retired a release as soon as the current base
    carried it. But a tile sandbox stays on the base it was built on
    (tilesbx pinLayer; only reset or rebase moves it) and a terminal does
    while base auto-update is off: after an upgrade every sandbox still on
    an older image fell back to that image's old programs, and with
    auto-update on nothing was installed for them when latest equalled the
    new image's version. Now (internal/harness bases.go): a launch's
    Mount/Hold is for the base it runs on — term: the base its layer
    resolved to (spec.Lower, so the store is added once the layer is
    claimed); tilesbx: the pinned lower, each command's PATH set when the
    command is sent to the run; signins: the current base — and a release
    goes on that PATH unless that base's manifest carries every package at
    least as new (a base without one carries nothing; manifests read once
    per path). A release retires only when the current base and every kept
    older image carry it (layers.Kept: the stamped `<rootfs>-<version>`
    siblings layers.GC keeps for what pins them — GC lists through it now);
    at start and with each GC pass. The view describes the current image —
    `active.source` is builtin when it carries the active release, which
    stays active in state for the older images — and each harness gains
    `olderImages` (kept older images behind what the current image runs)
    and `updateScope` (`""` | `"all"` | `"olderImages"`, the current image
    already running latest while an older one gets it neither built in nor
    from the release); `update` is `updateScope != ""`, and auto-update,
    Update and its "already what runs" shortcut agree with it. Rejected: a
    PATH per base that keeps the global release (an older image then runs
    an older release over a newer built-in, or a newer image an older
    release); retiring on the current base alone (the bug).
  - **Also on review.** Auto-update installs only the coding agents the
    workspace shows (one switched off is checked, never installed by
    itself; an admin's Update still installs it). Installs keep the
    package managers' caches on disk inside the release, removed by the
    constant script, instead of in a 3 GiB tmpfs — measured: claude's
    cache put 1.21 GiB into RAM beside its processes' 283 MiB; now the
    tmpfs peaks at 4 KiB for all four, the processes at 267, 251, 74 and
    26 MiB — and, where xbind's cgroup is delegated, run in a leaf of their
    own with memory.max 1 GiB and no memory.high (D306), as the preview's
    cap (D234); all four installed under it. curl may not be redirected
    off https (`--proto-redir '=https'`). The check finds the version in
    any of a program's first eight lines with colours dropped: codex 0.177
    warns before its version (found by the live run of all four).
  - **Verified on review** (2026-12-15): the per-base rule (carries,
    older, pre-release, no manifest, the cache), retirement kept back by an
    older image and done once it is gone, the three scopes, auto-update for
    the older image only and never for a hidden harness, the install's cap
    (fake and real cgroup); `TestTermHarnessPerBase` (two real images: a
    layer pinned to the older one runs the release, a session on the
    current one runs the image's own) and `TestHarnessStorePinnedSandbox`
    (a tile sandbox pinned across an upgrade whose image carries the
    release keeps it; a new sandbox on the new image doesn't get it; the
    release retires once the old image is released); the gated live run of
    all four on the old base — install, check, switch in 2.8, 2.3, 3.0 and
    3.2 s, 1.3 GiB, 418 MiB, 100 MiB and 262 MiB on disk, a terminal
    running each new CLI from its release, claude's and OpenCode's adapters
    reporting their new versions in a session (codex and gemini ask for a
    sign-in at session/new). Found, not changed: layers.GC's os.RemoveAll
    leaves the read-only part of a released image (383 MiB of its Go module
    cache) after removing its stamp.
  - **Rejected.** Installing into each tile's layer (the rootfs upper):
    per-tile, lost on a base move or a reset, written where a session can
    change it after the check. Bind-mounting single releases per session
    (a session would not see a release installed after it started).
    Letting the store be a reach directory for the harness (it is the
    harness's own program; nothing there is for it to write). xbind
    downloading the tarball itself (a second network path outside the
    relay, and xbind holding untrusted bytes). Following the API's
    `browser_download_url` (whatever the answer names; the URL is built
    from xbind's strings). Retrying failed versions on xbind's own
    schedule (a broken release would be fetched daily). A setting per
    harness for auto-update (one switch is what was asked).
- **D340 — A person can hide a coding agent from what they are offered**
  (2026-12-15; the owner: "For individual users in user settings give users
  the ablity to configure their hernesses"). This entry is the backend
  rule; the settings window's sections and the launchers are the UI's
  (C2 of the programme), below.
  - **What.** `agent/prefs` gains `harnesses.<id>.hidden: true`: the person
    doesn't want that harness offered to them. Presentation only — a
    launcher leaves it out (`GET /agent/providers` marks the row `hidden`
    for the person in their own session: a cookie, a device, never a
    tile's credentials, a terminal, view-as or their workspace agent,
    whom `GET /agent/prefs` doesn't answer either), and a start that names
    it still works. The workspace's bound (`GET/PUT /agents/policy`) stays
    what keeps a harness from people; hiding is a person's view of what is
    left.
  - **The default is never a hidden one.** Hiding the default clears it
    (`harness` becomes ""), in a write and in a file read from disk; a
    write that names a hidden harness as the default leaves no default,
    without an error — the launcher writes the last pick on every by-hand
    start, which must never fail for this.
  - **Files of other versions.** A harness's entry that holds only
    `hidden` is kept (it used to be dropped as empty). Keys inside a
    harness's entry that this xbind doesn't know are kept as they were
    (`file.hextra`, as `file.extra` keeps the unknown top-level keys), so
    a newer xbind's setting survives this one's write. An older xbind
    ignores `hidden` and, on a write of its own, drops it (its rule for
    keys inside an entry) — the person's harness is then offered again,
    which is the safe side.
  - **Rejected.** Hiding as an access rule (refusing a start): the
    workspace's bound is that rule, and a person's own wish must not need
    an admin to undo. A list of shown harnesses instead of a flag per
    harness (a harness added by a later xbind would be hidden from
    everyone who saved a list).
  - **The UI (2026-12-15, the programme's C2; the owner: "build some update
    mechanism which can be managed from the admin panel, including
    enabling auto-update, enabling/disabling which harnesses are shown
    workspace-wide. For individual users in user settings give users the
    ablity to configure their hernesses, also to manage sign-ins").**
    Two sections of the settings window (D341), xbind's own, and the
    launchers.
    - *Workspace → Coding agents* (`<bx-harness-admin>`,
      `web/harness-admin.js`; also the admin console's workspace → coding
      agents tab, which only hosts it): one first row — the auto-update
      switch, a line saying what it does and that, off, xbin asks the
      registries only when an admin opens the section or presses Check
      now, Check now, when it was checked — then ONE table, a coding agent
      a line: Shown (a switch over the workspace's bound, `PUT
      /agents/policy {harnesses}` with only that key, as `<bx-org-agents>`
      sends only what changed), the coding agent, In use (the CLI's
      version and a chip, Built in or Updated <day>), Latest, and the
      state as one element — Update, Up to date, the live mark with
      Installing 2.1.350 / Checking 2.1.350 / Checking for updates,
      Failed and Try again, and for `updateScope: "olderImages"` "Up to
      date here" beside "Update N older images". A row opens to one table
      of its versions: the image's own, each kept release, the latest,
      the packages as columns (the CLI first), with Use built-in, Use
      previous and Use; a release in force for older images while this
      image runs its own is marked "Older images" and said in a sentence,
      never left to look like two things in use.
    - *You → Coding agents* (`<bx-harness-prefs>`, `web/harness-prefs.js`):
      one table, a coding agent a line — its version (the column only when
      some row has one), its sign-in as a chip from what `GET
      /agent/providers` (`llm`, `saved`) and `GET /agent/signins` already
      say (Saved: <name>, Sign in again, LLM connector, Needs a sign-in,
      No saved sign-in, Signs in on each tile — no state of our own),
      Default (one radio group, `harness`), Shown to me (`hidden`); a row
      opens to Mode, Model, Runs on and the settings kept from sessions
      (each cleared back to the agent's own default in one step) and that
      coding agent's saved sign-ins, a table with Make default, Rename,
      Remove and the sign-in card's own add flow. The workspace's
      switched-off ones last, dimmed, with why, nothing to change.
    - *Choices the design left open.* What needs a sentence for one row —
      a failure's reason, a registry that couldn't be read, a refusal
      (409) — is a line under it, so each coding agent stays one line at
      desktop widths; the line goes when its row changes. What "Up to date
      here" and "Update N older images" mean is said once over the table
      (right after an upgrade every row can be that case: one sentence,
      not one a row). Each
      harness is a `<tbody>` of its own, which the window's filter shows or
      hides whole. The badge (the number of coding agents with an update,
      needs-you when one failed) reads `GET /agent/harnesses?peek=1`: a
      read that doesn't count as opening the section, so showing the
      window never starts a check (`internal/server/harnessapi.go`, the one
      Go change of this half). No polling while idle: the sections follow
      the `harnesses`, `workspace-settings` and `agents` events; the admin
      console's tab re-reads every 2 s while an install or a check runs,
      because the `harnesses` event reaches people's own sockets, not a
      tile's. "Last shown one off" is allowed and says what it means (from
      the bound, not the view: another harness of the catalog may still be
      offered). A bypass mode is never a default (the launcher's rule,
      `agent-prefs.js` `startWith`): it is named, not offered. Unavailable
      (no isolation) shows the reason and the Shown switches alone.
    - *Hidden in the launchers.* The tile window's cards fold a hidden
      coding agent under "Hidden by you" (its card still starts it) with
      "Coding agents settings"; the + menu has it as a submenu; the Agent
      tab's picker leaves it out and names it on a line whose button still
      picks it; the workspace agent's Preferences and an approval's picker
      put it under an optgroup of that name. The one already picked never
      moves, a running session is untouched, the tab never preselects a
      hidden one. They read `hidden` from the page's preferences store
      (`agent-prefs.js`, which each of them loads anyway), the provider
      row's `hidden` while it hasn't: the section refreshes the store and
      announces the change (`bx-agent-prefs`), so a launcher follows at once
      rather than at its next provider fetch. The way to the setting is a
      window event the shell takes (`bx-open-settings {section}`,
      `shell/shell-settings.js`); a page or an older shell without it opens
      `/xbin/settings#coding-agents`.
    - *Rejected.* A card per harness (the owner: lists of one shape are an
      aligned table). A second line per row for the reason or the scope
      (a line under the row does it without breaking the columns). A
      confirmation before switching the last shown one off (least manual
      interaction: allowed at once, said, one click back).
    - *Verified*: `hack/harness-words.test.mjs` over the backend's example
      answers; the UI harness's `harnessAdmin` (every state on those
      answers, the console's tab and its line on an older xbind, a
      non-admin's 403), `harnessPrefs` (the person's section, the
      launchers, a mode and model reaching a new session, saved sign-ins)
      and `harnessReal` (an isolated xbind built with `-tags
      harnessfixture`: check, Update through Installing and Checking to
      Updated, the person's version, Use built-in, a failing release's
      Failed with its reason). Screenshots for review:
      ~/buxon-keep/2026-12-15/cagents/.
  - **The app's half (iOS).** Settings gains Coding agents and Sign-ins, on
    a value-pushed path (`SettingsPage`) so a launcher's line opens
    Settings right on Coding agents. A row per agent in aligned columns:
    Default (a radio, one tap — a hidden one is shown again in the same
    write rather than refused), the name and version, its sign-in state as
    an element of its own (only what the routes report: a saved one by
    name; the workspace's model, own login or needs your sign-in from
    `llm`; refused or expired wears the "needs you" mark), Shown to me. An
    agent's page edits what `agent/prefs` keeps — mode as radio rows
    (never a bypass one), the model and settings as values with Clear (the
    catalog lists no models, so the app can't offer others), credentials
    where the web's `credentialsChoice` shows — and lists its sign-ins.
    The manager is the web's list (Make default, Rename, Remove behind a
    confirmation in the web's words, Add) with xbind's guided sign-in
    started at once (the page opens in the browser, https only) or a
    pasted key; a save where the default can't serve becomes the default,
    for a paste too (the docs' rule; the web's paste form sends none).
    What the PUT answers is the state: an xbind that didn't keep `hidden`
    puts the switch back and says it is older. The app's launchers (a
    tile's, the Agent tab's, the build chooser) leave the hidden out with
    one line naming them that opens the setting, put the default first,
    and — new in the app — start sessions with the saved mode, model and
    settings (the web's `startWith`), so a setting made here means the same
    in both clients; a change reaches an open launcher at once
    (`codingAgentsChanged`). Left as it was: the workspace agent's start
    sheet, which is drawn from xbind's start-defaults and decides a start
    the agent asked for (hiding is what a person is offered to start
    themselves); trusting a tile, which stays on the web. Words the web
    has are ported and checked against its functions; the new ones (the
    states, the line) have no web twin yet to hold them to.
- **D341 — Settings are one window: xbind's `<bx-settings>`, the shell's
  sections in it** (2026-12-15; the owner: "refactor the settings pane to
  be a bigger proper really nice settings pop-up, current one are a bit too
  small for the task"; the design: ~/buxon-keep/2026-12-15/harness/design.md
  §C1).
  - **What it was.** A 300 px drop-down off the top bar's chip
    (shell/bx-shell.js): add a device, theme, this device, density, font
    size, grid scale, show dismissed, this screen, my account (password,
    devices…, your partitions) — stacked, a word each, the devices behind
    one more modal; the saved sign-ins and the agent's preferences were not
    in it at all.
  - **What it is.** xbind's own chrome, `/vendor/bx-settings.js`: a window
    of min(1120 px, 100vw − 48) by min(780 px, 100vh − 48) over a scrim,
    the whole page under 720 px (the sections first, then one with Back);
    a header (Settings, a filter, Close); a navigation of two groups —
    You, and Workspace for workspace admins — whose items carry a count
    chip and the needs-you mark; each section its title, one line, and
    rows of one aligned grid (the name and a line saying what it does,
    the control at one x), lists as tables. Sections: You — Appearance,
    Account, Devices, Sign-ins, Workspace agent, Notifications, This
    screen; Workspace — Admin console. `/xbin/settings` is the window as a
    page with xbind's sections alone, `#<section>` one of them.
  - **Who owns what.** The window owns the frame, the navigation, the
    filter and xbind's sections (a registry, `web/settings-registry.js`:
    one line a section — id, group, order, title, about, admin, terms,
    when, badge, a lazy loader — so the next section is a line and a
    module). The shell owns its sections (`shell/shell-settings.js`: divs
    it draws with lit and hands over as `hostSections`, kept current on
    every render while open) — so a workspace's shell still decides what
    its own settings are, and xbind's sections reach every workspace with
    xbind. The shared look is `settingsCssText`
    (`/vendor/settings-css.js`), in the window's shadow root for light-DOM
    sections and imported by a section with a shadow root of its own.
  - **Choices the design left open, made here.**
    - *The filter* narrows rows (`.bxs-row` / `[data-bxs-row]`, found in
      light DOM and open shadow roots), matching a row's whole text — its
      name, its line and its controls' words (so "comfortable" finds
      Density). While it holds text the content shows every section with a
      match, stacked, each with its matching rows only; a section none of
      whose rows matches is shown whole when its own title, line or
      `terms` do (rows first: "password" gives the password row, not the
      Account section whole, though Account's line says password), and is
      otherwise hidden and dimmed in the navigation; a click there scrolls
      to it. It follows the sections' DOM (a MutationObserver), so a
      section that loads late is matched when it arrives.
    - *Esc* closes, except: in the filter with text it clears it; in a
      text field with what was typed since it took focus (and not yet
      committed by a change event) it puts the field back. Focus moves
      inside one shadow root never reach its host, so the window listens
      on each shadow root focus has entered.
    - *Focus*: the filter on opening (a familiar person types the setting's
      name), the section list on a phone; Tab wraps inside the window by
      two sentinels; focus goes back to what had it, and the shell gives
      it to the chip.
    - *Devices inline*, as a table (Device, Platform, Added, Last sign-in,
      Notifications, Remove), Add a device above it and its code in place
      — the owner's "aligned table" over a second modal. The same element
      is still the modal the small menu and `openDevices()` open, which
      keeps its list; only the code's line lost its "·".
    - *Admin console* is a section with one row (the design's "a row"),
      not a navigation item that acts: the Workspace group gains Coding
      agents beside it next (the coding agents' own piece), and a navigation item that navigates
      away would be the one item of its kind.
    - *Workspace agent* is listed where the dock would show the agent (its
      states but hidden and setup): a person without one isn't offered
      preferences for it. Sign-ins for a signed-in person.
    - *Badges now*: Notifications counts what was dismissed; Sign-ins
      counts saved sign-ins refused or expired, with the needs-you mark.
    - *Width of the control column*: at least 360 px (45 % of a narrow
      pane), wider only for a wider control — one x for the controls of a
      section, and about the same x across sections.
    - *z-index* 3700: over the phone's drawer (3600), under dialogs and
      toasts (4000).
    - *Font size* zooms the shell and the window with it; the shell says
      the zoom in `--bxs-zoom` so the window's viewport sizes still fit.
  - **Compat.** An old shell keeps its menu, untouched; `/xbin/settings`
    has what it lacks. A current shell on an older xbind (no
    `/vendor/bx-settings.js`) opens the small menu, built from the same
    section elements. The siblings keep their exports. No route, pref key
    or alert changed; one browser key (`xbin-settings-section`).
  - **Verified.** The settingsWindow UI-harness pass (59 checks, dark and
    light; three of them checked by breaking the code once), the passes
    that opened the menu (gridScale, layoutSync, grantDismiss, deviceTheme,
    partitionsEntry, devices, appHelp, pairing, firstRun, screens,
    oldScaffold), TestSettingsPage, the route inventory. Screenshots for
    review: ~/buxon-keep/2026-12-15/settingsw/. Not verified: Safari and
    Firefox (Chromium only), a real phone, a screen reader.

- **D342 — xbin Agent: the agent template's engine as a tile's coding
  agent, and the default one** (2026-12-16; the owner: "Since xbin Agent
  that powers AgTT and Workspace Agent is now a reasonably shared codebase
  we can consider adding it as an option to also power the tile agent,
  especially as it's much less bloated that opencode", then "Do all phases
  and one release at the end, default tile agent to xbin agent"; the plan
  and the reading behind it: ~/buxon-keep/2026-12-16/xbin-tile-agent/).
  - **What it is.** A fifth entry of the provider catalog, id `xbin`
    (`acp.XbinAgentID`), "xbin Agent": the agent template's backend
    (builtin-templates/agent/_backend) in a third mode,
    `XBIN_AGENT_MODE=tile` — one process that speaks ACP as an agent on its
    stdio inside the tile's sandbox, started by the agent host like the
    other four. Its program is the sealed build every release already
    ships for the workspace agent, bound read-only beside `bx` at
    `/opt/xbin/bin/xbin-agent` in every agent sandbox, a VM sandbox and one
    pinned to an older base image included: nothing is added to the base
    image, and its version is xbind's. A development xbind compiles it
    once, through the runner's own path for a sealed backend. Its model is
    the workspace's LLM connector with the session's own key and nothing
    else (`ConnectorOnly`): it has no sign-in.
  - **Why inside the sandbox, as a mode of the same engine.** Everything a
    tile agent session is — the Agent tab, the tile strip, the iOS screen,
    the queue, history and resume, pushes, the workspace agent's cards —
    reads ACP from a process in the tile's sandbox; the engine reaching in
    from outside would need a second sandbox per session, a manager face
    on tile sandboxes and a bridge back to ACP. And one loop is the
    standing rule (plans/agent-dedupe.md): compaction, retries, the
    connector's holds and effort handling are not written twice.
  - **What the engine gained for it.**
    - *An ACP agent side* (`tile_*.go`): initialize, session/new,
      session/load (the stored transcript replayed as the updates a live
      turn made), prompt, cancel, steering, set_mode, model and effort as
      config options; the engine's own events translated to message and
      thought chunks, tool calls with kind, locations and whole-file
      diffs, live command output, plans, usage and a title. It reuses the
      engine's approval park (with a per-call reject), boundary delivery,
      compaction and wires. A turn that stops on an error says so in
      words and the session goes on.
    - *A seam for where file and command tools run* (`toolEnv`: the ten
      manager operations the tools use), with a local side reached only
      in tile mode — the engine had none: every file and command tool went
      over HTTP to a sandbox manager, which is unchanged for AgTT,
      Projects and the workspace agent. Local commands run in the login
      shell (bash when it isn't POSIX) with no TTY, in their own process
      group, their output in a bounded, segmented spool under the
      session's folder; jobs end with the session and read as such after a
      restart.
    - *One sqlite file per session* in the person's home
      (`~/.local/state/xbin-agent/xa-<id>.db`, pruned at 60 days or 200
      sessions) — per session, not per person: the engine's lock lets one
      process drive a database, and one person runs several at once.
    - *A tile class and a coding prompt* that reads `AGENTS.md` and
      `CLAUDE.md` from the directory up to the workspace root; a todo list
      drawn as the plan; images on read and in prompts; a stdio transport
      for MCP (tile mode only: anywhere else a stdio server would be the
      backend executing a program named by data), with a session's servers
      taken from its ACP client and their instructions in the prompt.
    - *Two modes*, `auto` "Work without asking" (the default in xbin's
      sandbox, D312) and `ask` "Ask before changes".
    - *The model client*: the existing wire codecs over the connector's
      URL and key; the model list and context windows handed over in the
      environment (`XBIN_LLM_MODELS`), an unknown window given an assumed
      budget instead of no compaction at all, and a provider's overflow
      error answered by compacting once and retrying.
  - **Against OpenCode 2.5.1, read in source.** Taken: its result sizes
    (2,000 lines or 50 KiB, the rest in a file the marker names) and its
    edit matching chain (exact, then CRLF as LF, typographic characters as
    plain ones, trailing whitespace ignored; a miss names the closest
    lines) — the latter in every mode of the template. Not gaps, though
    often assumed: it has no LSP, no read-before-edit check, no todo list
    by default, and shows MCP tools only inside its `execute` tool.
  - **The default.** Where nobody named a coding agent and xbin Agent can
    start for the person on the tile (a model is connected), it is the
    pick; a choice a person saved still wins. It outranks "the first agent
    the person is signed in to": the owner's word was the default, not a
    fallback. The server says the default (`default` on the providers
    row) and clients take it. Where no model is connected it is listed as
    unavailable with one sentence that says what an admin does, and the
    pick is what it was. A harness list stored before a coding agent
    existed allows it (the record of what the catalog had is kept; an
    empty list stays empty): xbin Agent is shown in existing workspaces,
    and leaving it out afterwards is a choice. That record, and the
    workspace's sub-agents switch (D345), live in
    `data/agents-policy.json`, owned by the users store and written
    before `users.json`: an xbind of v0.3.98 or older rewrites
    `users.json` whole from the keys it knows, and both facts were lost
    that way in the permissive direction (found by the batch's
    verification with v0.3.98's own binary). Neither file can widen what
    the other narrows; unreadable, the file fails closed (sub-agents off,
    no coding agent added to a stored list); it keeps keys it does not
    know, and its catalog never shrinks. Rejected for it: the workspace
    settings file (the users store needs the catalog at load, before that
    store exists, and two writers on one file); copies in both files.
  - **Where it is deliberately absent.** `acp.Providers()` stays the four
    CLIs on the image's PATH (`acp.Catalog()` is every entry): agent
    template and coding-sandbox instances already in workspaces are
    rebuilt against this SDK and must not offer a program their sandbox
    images lack.
  - **Rejected.** A new small agent (a second loop); the engine's own
    coding-agent code for sub-agents (D345); one database per person; a
    higher-level tool interface (it would duplicate the tools); native
    glob and grep (two behaviours beside the manager's); a boot migration
    that rewrites `users.json`; clients computing the default; a patch
    tool, a plan-first mode, skills and slash commands (later: none blocks
    the outcome).
  - **Known limits.** In `ask` every MCP tool asks (the MCP client keeps
    no read-only hint); the engine's research sub-runs are not offered in
    tile mode (they need the coordinator kit's code reader).

- **D343 — The door: one MCP server from xbind for every tile agent
  session** (2026-12-16; the owner: "all tile-agents should have access to
  manage tile deployments (with good docs) … with tool for agents (for acp
  via mcp?) to cause a build/reload").
  - **Decided.** Every agent session's `session/new` and `session/load`
    name one stdio MCP server, `xbin`: the daemon's own bx (`__agent-mcp
    --sock <path>`, an empty environment), for every catalog provider,
    isolated or not. `bx __agent-mcp` is a relay that knows nothing: it
    passes `initialize`, `tools/list` and `tools/call` (and a client's
    `notifications/cancelled`, rebuilt from its request id) to the
    session's agent host over a per-session unix socket (0600 in a 0700
    directory under the sandbox's private /tmp, the peer's uid checked;
    with isolation off a temporary directory of xbind's own, removed with
    the session). The host turns each call into a request of its own on
    the session's ACP pipe, `_xbin/mcp`, under ids of its own namespace,
    and the daemon answers per session from a registry
    (internal/agenttools): each tool an offered-to-this-session predicate,
    a rules paragraph for the server's instructions, and a handler that
    acts with the session's terminal token's principal — what the same
    `bx` command there authenticates as.
  - **The tools.** `xbin_docs`; `tile_status`, `tile_build`, `tile_logs`,
    `tile_deploy`, `tile_deployment`. The tile tools reach xbind only
    through its own API routes, served in-process as that principal
    (`server.ServeAPIAs`: the admission a request gets after
    authentication, then every gate behind /api/), so each is judged
    exactly as the same `bx` command — no rule exists twice.
    `person_asked: true` stands for `--yes` wherever `bx` asks a person
    (a move onto the primary, a removal, a data reset); a protected
    primary refuses with it and without it. Manager acts are not offered.
    A session without the tile API gets a reduced `tile_status` and a
    build of its own tile, gated on its person's terminal access: a build
    is what its saves do at its turn's end anyway.
  - **No call blocks long.** Codex gives up on an MCP call after about a
    minute and ACP cannot raise that, so every tool answers within 45 s
    by default (`wait_seconds` up to 600): an operation still running
    says so, and the same call again joins it and starts nothing new.
  - **Why.** It works in every network scope, `none` included, with no
    token in the agent's hands; which session calls is the pipe the frame
    arrived on, never anything in the frame; one implementation serves
    every agent; and the server's instructions reach agents in existing
    workspaces, whose AGENTS.md is written once and never again.
  - **Bounds.** Only those methods pass, at the relay, the host and the
    daemon; 4 MiB a frame, 8 calls a session at the host and 16 at the
    daemon, 15 and 20 minutes a call; a tool's failure — unknown, not
    offered, bad arguments, a panic — is a tool error and never the
    session's end; calls are logged with the session and the tool, never
    the arguments. An `_xbin/*` frame from the agent is still dropped, and
    a request of the agent's under an id of the host's namespace refused.
  - **What the four real agents do with it** (probed on the v0.3.98
    image): all accept the server and connect at session start. Claude
    Code names the tools `mcp__xbin__<tool>`; Gemini CLI by name; Codex
    offers the server as one Responses tool of type `namespace`; OpenCode
    shows them only inside its `execute` tool. Structured content repeats
    the text as its first member, because some clients hand their model
    the structured content alone.
  - **Gemini CLI** starts no MCP server in a folder it doesn't trust, so
    its sessions start with `GEMINI_CLI_TRUST_WORKSPACE=true`
    (`Provider.MCPEnv`): it then also reads the tile's `.gemini/`
    settings, `GEMINI.md`, hooks and skills — what the other agents
    already do with their project files — and takes the mode it is given
    (untrusted it refused every mode but `default`).
  - **Tool namespaces on a chat-only upstream** (amending D244): the
    connector's Responses-to-chat translation dropped every tool that was
    not a function, so Codex on such an upstream saw none of xbind's
    tools. Each tool in a namespace is now a chat function
    `<namespace>__<tool>` (hashed when taken or invalid), a call comes
    back with the tool's name and its namespace, the namespaces'
    descriptions go once into a system message, and the mapping is
    rebuilt from each request (the translation stays stateless).
  - **Rejected.** An HTTP MCP endpoint on xbind (unreachable in scope
    `none`, and it needs a bearer an agent could leak); a token on the
    socket; an abstract socket (bound per network namespace, not per
    user); a fixed path (collides without isolation); passing other MCP
    methods or ACP frames through; logic in the relay; calling the
    deployments plane directly from the tools (it would skip the API's
    gates); a `trustedFolders.json` in the person's home for Gemini.

- **D344 — A tile is held while an agent works** (2026-12-16; the owner:
  "auto-refresh/rebuild on save when agents are working should be paused
  when agent rounds are active … by default build should happen at the end
  of acp turn iff files changed (essentially pause auto-rebuild/reload on
  save during active tile agent round)"; the full record:
  plans/turn-hold.md).
  - **Decided.** While any agent session on a tile is working, a save
    there neither reloads frames nor rebuilds the backend: xbind remembers
    that the tile changed. When the last working session stops — its turn
    ends, it stops to ask the person, it ends or crashes — and saves were
    withheld, one reload and one rebuild, through the save router's own
    drive. In memory, beside the save router (internal/turnhold); not
    D119's pause, which pins a checkpoint, persists and needs isolation,
    and which this leaves alone. The hold is taken before the agent has
    the prompt and stays on while messages are queued. A person's own
    saves during a turn wait too, with a "Reload held" chip and Reload now
    as their one click; build now (`POST /tile-build`, `bx build`,
    `tile_build`) is judged by reload now's row of the authority table; a
    session's own request to its tile builds first and says how in
    `X-XBin-Build`. One workspace setting, `agentTurnHold`, turns it off.
  - **A save made as the turn ends** reaches the router only after the
    watcher's debounce, after the release that already read it: the
    tracker remembers when its own last drive of a tile began, and a batch
    whose every save was seen before that is neither driven again nor
    remembered. Found with xbin Agent, which ends its turns right after
    its last write.
  - **Rejected.** Reusing D119's pause; holding on the session's status
    alone (gaps build in between); building at every turn end whether or
    not files changed; a rule of its own for who may build now; releasing
    at the cancel request; a fixed delay after the last session lets go.

- **D345 — Sub-agents of xbin Agent are tile agent sessions of their own**
  (2026-12-16; the owner: "Xbin Agent for Tile Agent should be able to
  spawn subagents as ACP harnesses (with user signin) when enabled").
  - **Decided.** A sub-agent is an ordinary agent session xbind starts on
    the same tile for the same person, as a child of the calling session,
    through the door's `agent_spawn`, `agent_message`, `agent_status` and
    `agent_cancel` — never the engine's own coding-agent code, which is
    tied to sandbox managers. It is opened with the parent's own terminal
    token as its opener, as that session's `bx agent run` would open it:
    the parent's tile, directory, deployment, network and tile API, never
    wider; in its harness's work mode; never able to start sub-agents
    itself. The child is a sandbox of its own: its sign-in never passes
    through the parent's process, it shows wherever sessions show, and its
    questions go to the person, never to the parent — nothing here goes
    through a token, so agent tokens stay refused for driving sessions.
  - **What it runs on** is decided in one place (internal/term
    subsignin.go `decideSubSignin`), an amendment to the sign-in rule
    (D230): the person's saved sign-in only when they switched sub-agents
    on and chose "my sign-in" for that harness, the PARENT was opened by
    the person themselves (their own signed-in session, app or device —
    not their workspace agent, a schedule, `bx agent run`, view-as or the
    root token), and the rule would let that sign-in into a session they
    open there; else the workspace's connector where it can serve the
    harness; else the start is refused in one sentence that says what to
    change. The person's switch is their standing acceptance for their own
    sessions' sub-agents and never extends to a start by their workspace
    agent or a schedule (D268, D346). What a child says is scrubbed of
    its credential's exact value before the parent reads it: a guard
    against accidents, not a boundary.
  - **Results** reach the parent exactly once — as a waiting call's
    answer, or as a message through the person's queue-and-steer path
    marked from a sub-agent, so an idle parent starts a turn on it. A
    child's wait for its person is told to the parent once a turn.
  - **Limits and switches.** 3 working and 8 open per parent; children
    count in the person's session pool; they end with the parent and 30
    minutes after their last delivered result. The workspace's policy
    allows sub-agents by default; a person's switch is off by default,
    with the choice per harness beside it.
  - **Rejected.** Opening children as the person's own principal (wider
    than the parent: an admin's tier, the person's default network);
    extending the switch to starts by the workspace agent or a schedule;
    treating the CLI's own login in the home as "my sign-in".

- **D346 — Scheduled tile-agent jobs** (2026-12-16; the owner: "be able to
  setup cron-tile-agent jobs. Full Projects are not in scope").
  - **Decided.** A job is a person's prompt that xbind runs as a tile
    agent turn on a schedule (5-field cron or `@every`, at least 15
    minutes apart): a session of its owner's with nobody connected, xbin
    Agent in `auto`, on the workspace's models. The session is opened
    through the person's own open path as `auth.ScheduledPrincipal` — the
    owner with Via "cron": never presented over HTTP, never carrying a
    saved sign-in (the sign-in rule refuses it, and so does the
    sub-agents' amendment for its children), never passing as the person's
    own session. Every run is judged when it starts, in one function
    (internal/agentjobs start.go `admit`): the job is on, its previous run
    ended, the workspace's switch, the owner's account, the tile, the
    owner's terminal level there, xbin Agent's availability. A check that
    fails is a skip with its reason; three in a row for the same reason
    switch the job off and tell the owner once.
  - **The scheduler** is one loop with one timer. What a run covers is
    written down before its session opens, so no due time runs twice;
    due times missed while xbind was down become one run.
  - **An agent only proposes** (`schedule_propose`, `schedule_list`,
    `schedule_remove`: the job routes served as the session). Enabling,
    editing and Run now are a person's own signed-in act — a terminal's or
    an agent session's token is refused, or an agent could enable its own
    proposal.
  - **Consequence accepted.** A run's changes build when its turn ends
    like any agent turn's, so on a tile without deployments they go live
    unattended; a job can be bound to a deployment such as `dev`.
  - **Limits.** 8 jobs a person per tile, one run of a job at a time, 4
    runs at once in the workspace, a time limit of 30 minutes a run by
    default; one workspace setting, `agentJobs`.
  - **Rejected.** Reusing the broker's cron element principal (it cannot
    open terminals); catch-up runs per missed tick, or polling; a second
    copy of the route rules inside the tools; triggers, webhooks and
    watchers (not asked for).

- **D347 — The notification inbox: every notification is a row of its
  person's, persistent, levelled, with a read and dismissed state all
  their devices share** (2026-12-16; the owner: "can we add a (persistent,
  dismissable) notifications system in the webapp beyond the short popups?
  … generally open in one place should dismiss others, with option to see
  history in web" and "Can agents set urgency/persistence level?"; the
  study: ~/buxon-keep/2026-12-16/notifications/findings.md; the full
  record: plans/notifications.md).
  - **What it was.** A notification was a phone push and nothing else:
    `POST /notify` queued it, nothing was stored, no event told the web,
    and no read state was shared. No sender could set a level.
  - **Decided.** `internal/inbox` keeps a row per person per notification
    in one bbolt file (`data/inbox/inbox.db`, created by the first write,
    never rewritten at boot): sender, source, tile, group, ref, kind,
    title, body, link, level, needs, expiry, state. States are unread,
    read, dismissed, resolved (by the source) and expired; a send with the
    same (sender, tile, ref) takes the row over. Levels are quiet, normal
    (every existing sender) and important; there is no critical level.
    Every sender writes its row before its push, push on or off: tiles'
    `/notify`, agent sessions (requests after their grace, turn ends born
    read while the person's own client follows the session), scheduled
    jobs, partition, account and import notices, the workspace agent (its
    take-back becomes a resolve). Phones get the same pushes and budgets;
    the payload gains `id`, `level`, `group`, `badge`. A muted tile is one
    capped quiet: stored, never pushed. Over a budget a row is stored one
    level lower and marked, never dropped. Only the person reads their
    inbox — no admin route — and the `notifications` event reaches only
    their own sockets. The SDK gains levels, groups, expiry, needs and
    `ResolveNotification`.
  - **Rejected.** Per-person JSON files (a whole rewrite on every send and
    read mark); dropping over-budget notifications; an admin pass into
    someone's inbox; detecting "watching" for the web's Agent tab on the
    server (the tab says what it shows); narrowing who receives a tile's
    status, toast and build events here (a wider, separate decision).
  - **Agents notify on purpose, as built.** One tool in two places: the
    agent template's `notify_user` and the door's `notify_user` (D343).
    The tool fixes who and where — the conversation's or session's own
    person, and their conversation, project or session — and the model
    fixes what and how loud; a model never chooses whom to tell. Each has
    budgets on top of xbind's, and over a budget nothing is lost: the
    notification goes quiet (an important one normal) and the answer says
    why with the numbers. The template's automatic notifications get
    levels by kind and groups, and are taken back on read, answer and
    delete through a `notify_log` table. The door's notification is the
    tile's own `POST /notify`, judged once through `ServeAPIAs` as the
    session's terminal principal; a context mark only the tool can set
    makes its link and group the session. A scheduled job's `notify` is
    `always` or `failures`: existing jobs keep `always`, so no workspace
    goes silent, and new ones default to `failures`. `xbin_call`'s side
    door to `/notify` and to a write of `/tile-report` is closed. Rejected:
    a per-turn budget for the door (it knows no turns); door rows as
    xbind's own (one cap would mute every tile's agents); dropping
    over-budget calls; `always` for new jobs; `notify_user` in
    chat-channel runs and hosted conversations (the chat post is the
    notification). Left open: a session's own token can still call `POST
    /notify` and `POST /tile-report` directly from its shell, past the
    door's budgets (xbind's limits apply).
  - **A notification lands on its exact place (web).** The workspace
    agent's conversation: the chrome tells the agent's page
    `xbin:agent-conversation {id}` (chrome → page, ids only, read
    strictly; the page's boot keeps it until it listens), and the page
    shows it as its own switcher's pick would. A scheduled job's row goes
    through the shell's `?tile=&job=`. Partition notices open the page at
    their tile. Not exact: a tile link with a path inside the tile. Old
    shells learn of `/xbin/inbox` through one alert, kind `inbox-page`, on
    D232's path — xbind cannot tell a shell with the bell from one without
    (each workspace keeps its own copy, and looking for a file in it would
    be wrong for a customised shell), so the alert is raised only while an
    important row is unread or one waits, and never again once the person
    dismissed it or opened the page; a current shell leaves the kind out.
    Rejected: a side effect on `GET /xbin/inbox`; any surface an old shell
    does not already render.
  - **The app, as built.** The payload's row fields are drawn on the
    device (the level and the thread never reach the relay). A tap opens,
    then reads the row. "Handled elsewhere" rests on a sweep — on
    activation, on background refresh and on each event — over a mirror
    reconciled by `seq`, as the web's is: iOS rations background pushes
    and drops them for a force-quit app, so the clearing push is a
    best-effort extra, never the mechanism. A banner is held back only at
    the exact place, using a native view's live fragment. The badge is
    the union of inbox rows and Needs you, each thing once. The inbox
    lives inside Needs you, the caps in Settings, and everything is gated
    on `inbox/1`. Rejected: the notification-filtering entitlement;
    persisting the mirror; marking read by group key instead of the rows'
    own links; a separate Notifications tab.
  - **The web inbox, as built.** It is xbind's chrome
    (`/vendor/bx-inbox.js`), hooked by one scaffold sibling
    (`shell/shell-inbox.js`) and served as `/xbin/inbox` for a shell from
    before it. One store per page holds the live rows (at most 300) and
    reconciles by `seq`: a row is taken only when its seq is higher than
    the one held, a `reset` drops held rows it does not list, the person's
    own changes are drawn first and reverted when refused; the page
    follows the event and sweeps after a reconnect. Popups go by level —
    normal is short and none at its source, important stays, quiet raises
    nothing — and closing one leaves the row unread. The web reports what
    it shows, because xbind cannot know: the Agent tab, the dock, the
    Scheduled tab and the partitions page mark their rows read while on
    screen. Settings joins xbind's sources and quiet hours with the
    shell's Dismissed row through a registry field, `joins`. Rejected: a
    second Notifications section; a popup's × dismissing the row; confirm
    dialogs for a bulk dismiss (Undo instead); counts recomputed in the
    client.

  - **After the real-model run (2026-12-17).** *Each thing once:* the
    door marks a session when its `notify_user` reached its person at
    normal or important (stored and pushable); the session's next
    `end_turn` then raises no automatic "Agent finished" row. A turn that
    ends in an error is still said; a notify that was quiet, lowered,
    muted or refused marks nothing. Rejected: a born-read row (still two
    rows for one finish); suppressing errors. *The flood bound:* past a
    tile's budget (20 at once, 120 an hour), up to 120 more an hour are
    stored quiet — unpushed, `needs` dropped, `limited`, with the why —
    and the caller is told so; past both, 429 with words that say it was
    not stored. Without an inbox, and for the workspace agent's notices,
    refused as before. (The bound on probing who reads a tile rises to 140
    at once, 240 an hour: accepted.) Rejected: collapsing past the bound;
    one bigger bucket, which would push more. *An empty answer:* no text,
    no tool call and no usage is a failed call in the template's engine,
    retried like a stall, then said in words that name the model, the
    provider and the attempts; an empty answer that carries usage is the
    model's and is taken once. The connector stays a byte relay (it would
    have to hold its 200 or inject an error event into every client's
    stream).
- **D348 — Mobile screens are their own kind, and every screen may carry
  an emoji** (2026-12-16; the owner: "iOS screens should be separate from
  web screens (after build when I open my app the screens list should be
  empty), web should be able to build 'mobile' screens … should be
  possible to set emoji on screens"; the study:
  ~/buxon-keep/2026-12-16/mobile-screens/findings.md; the full record:
  plans/mobile-screens.md).
  - **Decided.** A mobile screen is a screen with mode `mobile`. A
    person's lives in the layout pref, marked `parked`, with each tile's
    placement in `tiles[].mobile {i, span, rows}` and filed as
    `#mobile:<id>` — per-screen fields only, never a layout of mobile
    screens alone — so a shell that does not know the mode keeps the data
    and shows it nowhere (checked against v0.3.79's). An org's comes back
    in a new `orgMobile` list old clients ignore. Web and mobile screens
    never convert into each other: the web offers a copy. `icon` is one
    emoji on any screen and never a revision. A tile's manifest gains a
    `"mobile"` key — a card entry, the card's proposed size and range,
    inner screens, pack files — and `"native"` keeps its meaning; the
    runtime document boots the card entry first for a card runtime and is
    byte for byte what it was for a tile without the key.
  - **Rejected.** A separate store for mobile screens (it would duplicate
    folders, sharing and drafts); converting in place (a web screen would
    vanish from the web); a top-level layout key (an old shell's save
    drops it); an object under `"native"` (an older xbind would drop the
    tile's native UI).
  - **The web editor, as built.** One xbind-owned element,
    `<bx-mobile-screen>`, hosted by the shell and by `/xbin/mobile`, so
    every workspace gets the editor whatever its scaffold; it holds no
    layout, and its hosts write by the protocol's rules, which live in one
    pure module (`/vendor/mobile-screens.js`). The grid is described once
    (`/vendor/xb/card-grid.js`) for the editor, the preview's `&card=` and
    the app. A live card is the tile's own runtime document in a sandboxed
    frame, framed and tokened exactly as `<bx-frame>` frames a tile, which
    tells the editor what it drew (`xbn:card`); the title bar is the
    app's chrome and is never drawn by the tile. A person's drafts of org
    mobile screens live in a prefs key of their own, `mobileDrafts`
    (shells fork what they find under `drafts.org` into web screens).
    Cards keep a fixed DOM order, so a move never reloads a live card.
    Rejected: a shell-only editor (old scaffolds would never get it);
    drafts in memory only (D55 keeps drafts across reloads); an inline
    import map on `/xbin/mobile` (no inline script under its CSP).

- **D349 — Native code as content-addressed packs, and a tile's "my data
  changed"** (2026-12-16; the owner: "make their contents/code fetchable
  from the backend as a pack of multiple js files … shipped from backend
  content-addressed and cached somewhat aggresively … only fully refresh
  the tiles when there is a legit change coming from the backend").
  - **What it was.** A native entry could already import any file of its
    tile; the app cached nothing and downloaded the whole import graph at
    every start (the agent template's view: about 117 requests, 1.4 MB).
  - **Decided.** A pack is the tile's own files, unbundled and unchanged,
    named by SHA-256, found by following imports from the entries in Go —
    computed on request, never by a walk, never at boot or save, under
    limits (512 files, 8 MiB, 2 MiB a file). It is served as a manifest
    (`?native=pack`), by hash as immutable only when the bytes match (409
    otherwise), for several tiles at once, and named in a header on the
    runtime document. Only the native entry and the card entry reload
    native views without restarting the backend. A tile's backend says
    its data changed with `POST /tile-changed`, an event with an explicit
    audience (the tile's readers) and a merged rate; the SDK gains
    `TileChanged` and `JSONETag`.
  - **Rejected.** Bundling or any rewrite (no build step, ever); packs
    computed at save time; every pack file treated as native-only.

- **D350 — The native control kit: cards of the kit, actions the app runs**
  (2026-12-16; the owner: "Build a whole set of prebuilt controls for
  non-web rendering which may be useful for xbin tiles to build those more
  widgety layouts, incl interactive/buttons … allow tiles to put content
  into their mobile screen tiles (native) … mobile should always
  paint-from-cache instantly … native code … should be able to have a form
  of localstorage"; the full entry, with what was rejected:
  [mobile-kit.md](mobile-kit.md)).
  - **Decided.** Tiles draw rich interactive cards with a `kit` group of
    primitives. An `action` is data the app runs itself — open an inner
    screen, the web page, copy, share, or a call to the tile's OWN API
    with the tile's own credential — so a card the app drew from its kept
    copy still works with no runtime; while the runtime is live, a JS
    handler wins. A card is the widget tree under the wire feature
    `cards`, with a box. `ready()` lets the app swap its kept copy for the
    runtime's tree by key, so a card paints from the copy at once and
    changes only where the data did. `xbin.native.store` is a per-tile
    store with fixed quotas (5 MiB a tile, 50 MiB a workspace). One spec,
    two renderers, held level by shared vectors and fixtures; the grid a
    card's box is cut from has one definition on the web
    (`/vendor/xb/card-grid.js`).
  - **Rejected.** An action language with conditions or chaining; actions
    that reach another tile or xbind (a deciding route refuses a tile's
    credential in any case, and a test holds it); a separate card tree;
    probing free space for the store's size; a shimmering skeleton.
  - **Second round — the gaps real cards found.** Additions are *soft*
    props where an older app can do without them: the runtime leaves the
    prop out of that app's tree and writes a time's words itself, so an
    older app never says "update the app" for one. A schedule is a
    primitive of its own (`agenda`), not an alignment of `kv`: a kept copy
    cannot keep a time true that the tile wrote as text. A label takes one
    time slot (`{time}`), never a template language. `{link}` opens an
    https URL in the system browser — never a web view holding the tile's
    credentials — behind the existing `cap:open-links` grant, with the
    host named on the control and no confirmation sheet. A card is told
    the reader's text scale and its grown box, and an `auto` card's bound
    grows with it. A card entry needs no native entry (`"mobile":
    {"screen"}` alone): the app opens the tile's web page. Row and button
    metrics follow the documented budget in both renderers and are held
    level by a file of recorded card heights. Rejected: an app-side list
    of ignorable props; a confirmation sheet before links; scaling every
    metric by the text scale in the tile.
  - **The app, as built.** Home lists mobile screens alone; a web screen
    is copied, never converted. The card's box is the frame the grid lays
    out, so what a tile is told is what it gets. A slow tile never falls
    back to its web page by itself (hard failures only). Kept cards, the
    store and the Home snapshot are per workspace and per person on the
    device, out of backups.
  - **The app, second round (2026-12-17).** *Cards:* the text scale is
    the system's body size at the reader's setting ÷ 17, and the grid
    places cards in whole 44-pt rows grown by it (a point of slack
    forgiven, so 200.24 pt is four rows); an `auto` card is measured at
    its ideal height and takes whole rows up to its bound; shipped cards
    keep fixed proposals and say in their empty and setup states what
    will show (`auto` would force full width on an iPad and make the grid
    jump as data changes); one tree per card for its life, the runtime's
    adopted into it by key; a kept view with a split or nav is drawn as a
    still picture (a kept split's own stack pushed its detail onto the
    panel's and outlived the copy); the runtime pool holds 12 on an iPad
    and 6 on a phone; a refused link says why in a line. *Debugger:* the
    app has the entries, a compact native sheet and Why?; the graph and
    the 3D views are the web debugger in a signed-in web view; Why? on a
    template conversation's message is the template's own native screen,
    not the app's sheet through the agent bridge; the app and the
    template say the web debugger's words, held by a test. *Lifecycle:*
    the app deletes, restores, postpones and wipes with the web's words
    and gates; the recovery archive stays a download on the web.
    *Open (the owner's):* whether a full-width `auto` card's last row may
    be partial (it changes the app, the web editor and the docs
    together).
  - **The app, final pass (2026-12-17).** A view's run id is any positive
    safe integer, the view's own rule (an Int32 bound refused every
    partitioned workspace's conversation, so the workspace agent's menu
    had no Diagnose context). The app draws xbind's verdict on a restore's
    offer (`may`, `why`, `needsAdmin`) and never decides it — the routes
    stay the gate; `xbin/deleted` has its own deep link (a page link would
    drop its fragment). A request for the list while an agent template's
    debugger is on top takes the debugger off (an iPad had no way back).
    Shipped cards budget in the grown height times the text scale, each in
    its own file (a kit helper would be new public API for one formula).
  - **The shipped tiles' cards, as built.** Every shipped tile a person
    acts on from a phone has a card entry, which boots alone for the card
    and is also loaded by the tile's native entry. One small per-person
    read per card under `xbin.JSONETag`; the backend calls
    `xbin.TileChanged` only when what the card shows changed, at most once
    a second — for the agent template a conversation's state, title,
    waits, coding agents or access, never its words or steps. Every tap is
    an action the app runs, so a kept copy works with no runtime, and a
    call's body never fixes a time at render (the backend picks it). The
    agent's card is the caller's own (the needs list's items, their own
    conversations at work, their last answer); the sealed workspace agent
    draws no card. A new card draws nothing in an app without the kit's
    cards (the app shows its standard card). A tile whose UI is its web
    page carries a native entry that shows the page in a fill canvas
    (starter, the admin console). Skipped, with reasons: manager (form
    work at a desk), organisations (trusted chrome never has a native UI),
    apidocs (nothing changes or waits). Rejected: the whole team's running
    conversations on the agent's card; a run's `result` as the last answer
    (it can hold a parked question or an error); a text field on a card;
    invented mail in the email example; any timer refresh.

- **D351 — Deleting a tile: the holding area, unbinding, restore**
  (2026-12-16; the owner: "add tile disable, delete … delete - by default
  disables tile and unbinds related tiles, related data wipe is scheduled
  for one week later … tile removal should not require that a tile has a
  backup dest bound", and on disabling: "just the tile listing must go from
  the UI, can be re-enabled in admin tile"; the study:
  ~/buxon-keep/2026-12-16/tile-lifecycle/findings.md; the full record:
  [tile-delete.md](tile-delete.md)).
  - **What it was.** xbind had no delete: the only removal was offload,
    built to free disk, which archives first and so needs a bound archive.
    Everything of a tile is keyed by its path, and a new tile at a removed
    tile's path silently inherited its kv buckets, lifecycle state, agent
    history, backup keys and archives.
  - **Decided.** A switched-off tile (disabled or hidden) leaves every
    listing and every screen's card, for everyone; screens keep its place,
    its terminals and agent sessions keep working, a direct URL shows
    xbind's switched-off page, and it is enabled again from the admin
    console. Deleting is a tile manager's own act in their own session,
    with the path typed; it needs no archive and destroys nothing. The
    tile stops; every binding and grant naming it is unbound or revoked
    and recorded; every store under its path or keys moves by rename into
    `data/deleted/<id>/`, through one registry with a coverage test; its
    names are released, so the path is free at once and a new tile there
    inherits nothing. Every step is journaled first: a failure or a crash
    before the commit is undone, and a boot says so. Until the wipe (D352)
    a restore puts the tile back in place; rows that grant authority
    (bindings, grants) are offered to the restorer, never applied. The one
    mover renames between the two parent directories as they were opened —
    each reached from the workspace root with no link on the way — and
    never over something there, so a link a sandbox plants after the
    mover looked cannot take a move out of the workspace.
  - **Why.** A rename is O(1) per store whatever the tile's size, is
    reversible, and closes the silent inheritance at a reused path.
    Offering instead of applying keeps a restore from stepping around the
    binding and grant checks.
  - **Rejected.** Reserving the path for the seven days; a copy or a walk
    on the request path; delete state in `xbin.json` or `users.json` (an
    older xbind rewrites both and drops what it does not know); the admin
    console's frame deleting; re-applying bindings on a restore; Disable
    as an alias of `hidden` (existing `disabled` tiles and the wire stay
    as they are).
  - **The surfaces, as built.** A tile's managers delete it from its tile
    menu, **Admin ▸ Delete…**, never offered for the chrome and the
    essential tiles. The dialog is xbind's own (`/vendor/bx-tile-delete.js`),
    so an older xbind's shell says it is not offered. It reads the preview
    and shows, before anything can be typed, the refusal with what to do,
    or the plan; the path is typed; the red button is never focused,
    never answers Enter, and takes Space or a click only once it has been
    seen. An admin may tick wipe now, typing the path twice. The deleter
    gets a notice with Undo while the record stands. The admin console's
    **runtime → deleted tiles** shows each record and its acts: Restore,
    then a preselected checklist of the bindings and grants to re-apply
    and one button; the recovery archive's sheet (an optional password
    with Generate, shown once and never kept; the password in the POST
    body alone; the browser's own download through a one-time link);
    Postpone; Wipe now, a red confirmation with the path typed. The
    components list's "switched off" filter is where a disabled tile is
    found again. `bx tile …` does the same from a terminal, with no
    password ever on a command line.
  - **Mine, not confirmed by the owner:** a tile's managers may delete
    (not admins alone); the path is free at once; Undo re-applies the
    bindings and grants without a checklist where the console's Restore
    asks; only the deleter gets the notice; a generated archive password
    is 150 bits of Crockford base32.

- **D352 — The wipe of a deleted tile, and its recovery archive**
  (2026-12-16; the owner: "related data wipe is scheduled for one week
  later, and before that data can be retrieved from admin UI as recovery
  archive … admin can override data wipe to happen immediately … data wipe
  should shred if viable, also should remove encryption keys to that
  tile", and his answers: "recovery archive - makes sense to be raw, allow
  passing password (+generate button)/gpg key in the download ui maybe …
  wipe and backups - makes sense, overdue wipe - makes sense to wait 24h";
  the full entry: [tile-delete.md](tile-delete.md)).
  - **Decided.** One timer service and one listing of `data/deleted/` per
    pass — never a walk, nothing per save or request. A wipe begins with a
    compare-and-set (deleted → wiping) under the record's lock, so a
    restore racing it wins or loses whole, and never goes back. Keys
    first: the tile's backup keys (tombstoned, destroyed, dropped at the
    archiver by key), each volume's `gocryptfs.conf`, the vault-sealed
    files — after which the data is unreadable whatever follows. Then a
    confined overwrite, only where the filesystem makes it mean something,
    and a confined unlink, each in a throwaway sandbox with that record's
    holding root alone; xbind destroys only what is its own (key files),
    through descriptors opened with no link on the way. Every step is
    journaled and resumed forward; a failure is retried with backoff and
    told. A wipe overdue at a start waits 24 hours from that start (a
    restart inside the 24 hours does not lengthen it). The archive is a
    raw tar streamed from a confined `tar`, optionally an age file
    encrypted to a password; people's partitions are never in an admin's
    archive.
  - **Rejected.** Acting as xbind on held trees; `shred` (it follows a
    final link); overwriting ciphertext whose key is gone; saying
    "shredded" on copy-on-write, network or solid-state storage;
    compacting `kv.db` to scrub freed pages (said in the docs instead);
    listing the archiver; OpenPGP (x/crypto no longer ships it: a new
    dependency, or CFB and MDC by hand).
  - **Mine, not confirmed by the owner:** postpone (1–30 days at a time);
    the backoff; the 60-second single-use link; what the archive holds and
    leaves out; age and its work factor; no GPG recipient; the person's
    restricted view of a record; the 410 page for a deleted tile's path.

- **D353 — The workspace agent may propose disabling or deleting a tile;
  only its person's approval of that one line does it** (2026-12-16; the
  owner: "make those possible to be proposed by workspace agent (with very
  red, danger danger danger wrapped around approval dialog)"; the full
  entry: [tile-delete.md](tile-delete.md)).
  - **Decided.** Two plan line kinds, `tile.disable {tile}` and
    `tile.delete {tile}`. Each is xbind's description and words until the
    person approves that line on xbin's own review, which is framed red
    with DANGER bands. The line is never preticked and is chosen only by
    its own confirmation — the path typed, or a tick naming the tile —
    always with a recent sign-in, only from a client that draws the kind
    (a set holding one undecided is approved by no other client, whatever
    is chosen of it), and only as it reads now: a preview that moved is
    shown anew and asked again, nothing applied. xbind then makes the act
    as that person, through the routes their own click uses, so who may
    is those routes' rule; the delete and lifecycle routes still refuse
    every delegate. The record and the audit lines name the plan's line.
    The agent reads the outcome and where it is undone, never xbind's
    facts of the tile. The push says what is asked and offers Review only.
  - **Why.** It is the one path by which a model's words can lead to a
    tile being deleted: every step that turns words into an act is the
    person's own, exact and current, and a habit click lands on Decline.
  - **Rejected.** A `tile.enable` undo kind (undo is by hand); asking
    admins to delete a tile the person does not manage; amber for a
    disable; a separate approve per danger line; letting an older client
    apply the other lines past a line it cannot draw.
  - **Mine, not confirmed by the owner:** at most one `tile.delete` a
    plan; never a tile the same plan makes; "wipe now" is neither a kind
    nor a field.

- **D354 — The agent trajectory model, its truth per source, and capture**
  (2026-12-16; the owner: "build a deep diagnostic agent context UI …
  ability to show at each message how each llm request looked like"; the
  study: ~/buxon-keep/2026-12-16/agent-debugger/findings.md; the full
  entry, with what was rejected and the defaults the owner has not
  confirmed: [agent-trace.md](agent-trace.md)).
  - **What it was.** No store held a model request's bytes, for any kind
    of agent: our engine built the body in memory and dropped it, the
    connector kept daily counters, and a re-assembly afterwards would
    differ in fourteen ways (the running build's prompt text, live state,
    notes, tool lists, later compaction).
  - **Decided.** One trajectory model — calls, content-addressed parts
    with where each came from, compactions, runs, sessions, tool calls,
    events, edges — served by every source through one read interface
    ([protocol/trace.md](/docs/protocol/trace.md)) on three transports
    (an instance's `/runs/{id}/trace/…`, xbind's
    `/term/sessions/<id>/trace/…` and `/agent/history/<id>/trace/…`, ACP
    `_xbin/trace/*`), with a truth level on every field: exact,
    reconstructed (with its drift notes), as xbind saw it over ACP,
    unknown. Our engine stores each request as a byte recipe over
    content-addressed chunks, so the bytes sent are the recipe's
    concatenation by construction and a part shared by thousands of calls
    is kept once. Other coding agents are captured where xbind sees their
    requests: at the LLM connector. The shapes are one table
    (`web/trace/model/shapes.js`), from which the page, the typedefs and
    the Go and Swift fixture are generated; `internal/tracewire` is the Go
    seam every server meets at.
  - **The engine's capture, as built.** Both wires build the request
    body as its recipe — the envelope, each message's parts, each tool's
    JSON, the closing — so the bytes sent ARE the recipe's concatenation;
    a golden test holds the builders to the old encoders over the whole
    wire corpus, and a second test, which needs no corpus, sets every
    member of every request struct by reflection and holds the builders to
    encoding/json's bytes — a field added to a struct later fails it until
    the builder writes it. Recipes are stored as edits against the run's
    previous call; one writer per database hashes, deflates and writes off
    the call's path, so capture adds no measurable time and can fail
    without failing a call. The reminder is a part of its own, so a tool
    result is never stored twice. xbin Agent serves its trace over ACP
    and, for an ended session, from its own program run read-only in the
    session's sandbox — nothing reads a person's data as xbind. One rule
    decides who reads what a session's model was sent, whichever kept it:
    its person, signed in as themselves (`asThemselves`,
    `agenttrace.MayRead`). Rejected: storing bodies whole; re-marshalling
    a request to record it; a Go port of the reads' validator kept by
    hand (it is checked against the golden file). **Mine, not confirmed
    by the owner:** 256 MiB a conversation.
  - **The connector's capture, as built.** Captures are sealed per
    account through the workspace's vault — an HKDF subkey labelled
    `agent-trace/<user>/<account stamp>`, AES-256-GCM per frame bound to
    the session, the key derived per batch and never cached — so a sealed
    vault stops both capture and reading at once, and a later account
    under the same id reads nothing of an earlier one's. Files sit beside
    the history tree (`data/agent-trace/…`) and share every one of its
    deletion paths; a deletion is a directory operation, never a walk, and
    the mapping from a history directory can never name the capture
    tree's own root. Bodies are split on raw bytes into whole-message
    recipes, never re-marshalled. Capture runs beside the relay and after
    the call, through a sink that never blocks; the bytes the upstream and
    the client receive are identical with it on or off. Reading needs the
    session's own person, signed in as themselves (`ConnectorTraceAdmit`):
    an admin's pass, view-as, a tile's, a session's or an LLM key's
    credential, a workspace agent and a scheduled run read none. Rejected:
    caching a person's key for the session (it would keep working while
    the vault is sealed); a flat by-id layout (deleting one person's would
    need a walk); a secret held only while the person is signed in (none
    exists, and unattended sessions could not be captured). Not done:
    sealing the existing agent-history files (a separate decision: it
    changes existing data and what a downgrade sees). **Mine, not
    confirmed by the owner:** on by default; 64 MiB a session; where the
    switches live.

- **D355 — The debugger kit: one shared codebase, three hosts** (2026-12-16;
  the owner: "as other agent stuff, shared codebase but eg for AgTT still
  modifiable"; the full entry: [agent-trace.md](agent-trace.md)).
  - **Decided.** The debugger is a kit under `/vendor/trace/` with a
    revision that only grows, like the chat kit: a pure model layer, views,
    and one app element. A builder extends it with data — views (or a
    replacement of a kit view by id), detectors, node kinds, provenance
    resolvers, menus — and never forks it. Three hosts use the same kit:
    xbind's chrome for tile agent sessions, an agent-template instance's
    own editable `debug/` page, and the sealed workspace agent's. It is
    loaded only when opened.
  - **The debugger, as built (kit revision 2).** One app element with two
    panes of lazily loaded views, on a canvas of our own — no graph or 3D
    library. The built-in detectors run in the browser only where the
    source runs none; a detector that cannot know on a source is listed as
    not run, with why. Citations are checked again on display, each
    against its own request. A connector capture is composed with its
    session's event log by tool-call id, so approvals and turn ends show
    beside exact requests. The Agent tab and the debugger name a message
    by one rule (`msgRef`: the agent's own message id, else the seq of the
    event that began it), held by a test over the shared transcripts.
    Rejected: hatching the cached prefix (it hid the stacks);
    re-sequencing merged steps (it would break `step:` refs).
  - **The entries, as built.** The agent template's debugger is its own
    `index.html` in a debug mode (`#debug&trace=<run>`), opened with
    `xbin.window({src: xbin.self, hash})`, with the builder's code in
    `debug/` — not a `debug/index.html`: a directory holding an
    `index.html` is a component of its own, whose frame token the tile's
    API refuses. The sealed workspace agent's dock frames its page the
    same way. For a tile agent session xbind's host reads the trace
    routes and, where a session has none, builds the trajectory from the
    event log with the kit's reducer, labelled "As xbind saw it over ACP";
    a refusal is shown as one and never answered from the log. Entries are
    gated on the kit's revision and on `debug/` being there, so none leads
    to a refusal the UI already knew. Copy as Markdown stays a message's
    first action.

- **D356 — The analyst: a class of our own engine, and citations the host
  verifies** (2026-12-16; the owner: "ask why this agent did this thing at
  this message … which can then point eg at some sentence in some system
  prompt"; the full entry: [agent-trace.md](agent-trace.md)).
  - **Decided.** "Summarise" and "ask why" run as an `analyst` class of
    our own engine whose only tools read the target trajectory. Its answer
    is claims with citations — a part, a range and the quoted words — and
    the host checks every one against the real text: a quote that is not
    there is searched for once, the model gets one round to repair what
    was rejected, and a claim left without a valid citation is shown as
    not supported by the request.
  - **As built (the engine's own conversations).** The analyst is the
    template engine's `analyst` class: a run of origin `analysis`, private
    to the asker, hidden from every list, captured like any run and never
    part of its target. Its tools are the SDK's `traj_*` reads of one
    trajectory and one emit tool — defined once in `sdk/acp`, with the
    citation check, so the engine and xbind's door use the same code.
    What it reads of the target sits between per-analysis nonce markers
    that the data cannot close. A long trajectory is read in windows of
    about 50 calls picked by the host (at most 24, four at once), each by
    a sub-run. A ceiling of calls and tokens is held at every model call
    and said before the start. Rejected: map-reduce chosen by the model
    (no bound on its cost); the model offer on `Head` (a catalogue fetch
    on every poll). **Mine, not confirmed by the owner:** three analyses
    running a person and two a conversation; 16 calls for a "why", 20 and
    6 a window for an overview; 20 kept a conversation.

- **D357 — A listing pairs a session with a starting tab only when no other
  pairing exists** (2026-12-17; found by the UI harness: one run in 237
  lost a terminal tab).
  - **What.** The terminal window's tab list is the server's listing plus
    the tabs still starting. A listed session no tab holds was given to
    the *first* starting tab — meant for a listing that arrives before the
    session frame of the socket that spawned it. With several tabs
    starting that is a guess, and when the right tab's element then
    claimed the session, the tab that had guessed was removed: under a
    slow start a person's first tab vanished and came back last,
    remounted. Now a row is paired with a starting tab only when that is
    the only pairing there is (one starting tab of the row's kind, one
    unknown row of that kind); otherwise the rows wait, shown in no tab,
    until each element reports its own session. A pairing made this way
    is the frame's bookkeeping and is never handed to the element; a
    claim moves a guessing tab back to starting — same key, ref and place
    — instead of removing it; a tab that really holds the id is still
    removed, as before (two browsers spawning at once).
  - **Why.** The strip keeps the order the tabs came in (D202), and a tab
    a person opened is theirs to close. A guess handed to an element
    could load another session's transcript into an agent tab, or
    reattach a terminal to another tab's session when its own start
    failed.
  - **Rejected.** The first starting tab plus a revert (wrong guesses
    stay frequent); waiting one listing, then guessing (it guesses wrong
    exactly under load); counting guessing tabs as candidates (a tab that
    died after its guess would hide rows for good).
  - **Open.** In the rare wrong pairing (another browser's or a
    sub-agent's session while exactly one tab of that kind is starting),
    closing that tab still ends the paired session, as before.

- **D358 — A subagent is given session files: one `files` list, shared or
  copied** (2026-12-17; the owner's request: "when a subagent there is
  spawned there is no way to give the subagent session file access - it
  starts with a separate session filesystem - subagent spawn should be
  able to either give a list of files/dirs to copy into subagent, or
  share its session fs with the subagent, possibly saying what paths are
  r/o which are r/w (eg document set ro, agent out dir r/w)").
  - **What.** The agent template's `subagent_spawn` takes `files: [{path,
    mode: "ro" | "rw" | "copy"}]`. `ro` and `rw` share the parent's file
    or folder: the same key is the same row on both sides (a
    `file_grants` row per grant, its owner worked out at spawn in the
    giver's view, the longest grant winning), through every entry to the
    store — the file tools, the REPL, the doc tools, links and the
    person's download routes; shared binaries are referenced, never
    duplicated. What is not named is not visible, and what the subagent
    writes elsewhere stays its own. A write under a read-only path is
    refused, naming the read-write paths. `copy` writes a snapshot into
    the subagent's own files inside the spawn's transaction (at most 48
    files, 512 KiB of text, 64 MiB of attachments; over that the copy is
    refused whole and points to `ro`). **One writer at a time:** while a
    live subagent holds a path read-write, it alone writes there — the
    parent, siblings and a person's edit are refused, naming who holds
    it; an overlapping read-write grant is refused at spawn unless
    chained with `after`; reads are never blocked. **Nesting only
    narrows.** A coding-agent subagent refuses `files` (it works in a
    sandbox: `sandbox_upload`); the workspace agent, tile mode and
    analyses are not offered the argument. The subagent's task says what
    it was given, and its card shows it.
  - **Why.** A subagent that summarises a document set or writes a
    report needs the parent's files and a place the parent can read;
    `rw` is the hand-back. One list with a mode per path is one shape to
    learn: on the real model the first spawn used it correctly in 21 of
    21 spawns, with no change to the tool's words.
  - **Rejected.** Two arguments (a path could be named in both); a
    strict share with no files of its own (doc pages, MCP output and
    REPL scratch would have nowhere to go); sharing the whole store; a
    copy by reference (an older backend beside it would delete the
    shared object); last write wins (kept versions evicted);
    compare-and-swap (read tracking everywhere); copying a subagent's
    files back at its end.
  - **Mine, not confirmed by the owner:** the copy limits; one writer at
    a time rather than merging; a coding-agent subagent refusing `files`.

- **D359 — Codex signs in with ChatGPT by its own device code, into the
  person's home; a workspace access token is a saved sign-in** (2026-12-17;
  the owner's request: "Codex acp - add support for sign in with
  chatgpt/device code (ideally saved signin like claude)"; the study:
  the keep folder's signin-usage findings).
  - **What.** A Codex session's card offers "Sign in with ChatGPT": xbind's
    ACP client advertises url elicitations to Codex's adapter, which then
    offers its device-code method and runs the CLI's own sign-in; the page
    and the one-time code are shown in xbin's card to the person who asked
    and to nobody and nothing else — never a session event, its history,
    its text log, another viewer, an admin, view-as, the workspace agent.
    The page is a link only when it is exactly the provider's device page;
    anything else is plain text. The login lands where Codex writes it:
    `~/.codex/auth.json` in the person's home, the one file their sessions
    on their own and trusted tiles share — never copied, nothing held by
    xbind. A Codex session its adapter refuses to open signed out stays up
    so it can sign in. A ChatGPT Business or Enterprise workspace's access
    token (`at-…`) is a new saved kind, sealed like any other and handed to
    Codex's own login on its stdin in the session's private `CODEX_HOME`.
    The Agent tab's terminal sign-in for Codex now runs `codex login
    --device-auth`: the bare `codex login` waited for a browser callback
    the sandbox cannot receive. Settings names a home login, with Sign out
    (the CLI's own logout, run in the person's session).
  - **Why.** Codex's ChatGPT refresh tokens rotate, so a copy of its
    credential file signs the other copy out within about an hour, and
    Plus and Pro have no long-lived token: the CLI's own login in the one
    shared home is the form that fits D179 and D230 (no proxy, no copy,
    xbind calls no provider). Whoever enters a device code first signs the
    sandbox in as themselves, so the code is the requester's alone.
  - **Rejected.** An xbind-held ChatGPT login, vault-sealed and
    multi-account ("saved like Claude's"): it puts a refresh-capable token
    in every sandbox the trust rule admits and bends D230's "never a copy
    of a CLI's credential file" — the spike found it feasible (Codex
    writes by rename under a lock; a bind-mounted directory would hold one
    file for several sessions) but it stays the owner's decision. A copy
    with write-back under a lease (D179 forbids it; one session at a
    time). A token broker (an internal-only API; xbind would call the
    provider).
  - **Mine, not confirmed by the owner:** all of the above as built; url
    elicitations advertised to Codex alone, and one asked outside a
    sign-in the person started is declined; Sign out by the CLI's logout.
  - **Unverified without a real account:** the device page's exact URL and
    the code's shape, completion into the home, a refresh across two
    sessions, an access token end to end — the owner's checklist is in the
    keep folder (nx-codex-signin/real-account-checklist.md).

- **D360 — Plan usage and the account's name come from what the coding
  agents already report, and are the person's alone** (2026-12-17; the
  owner's request: "Claude and Codex sign-ins - show plan usage (some
  other acp workspaces do somehow), show some account name and/or email
  if possible").
  - **What.** xbin consumes what the running adapters send over ACP —
    `auth/status` and `quota/status`, their updates, and a turn's
    quota-exceeded error — and shows it: the plan's name, the account
    (email, else name), and the plan's meters (the 5-hour and weekly
    windows, or what the adapter names) with their reset times, in
    Settings → You → Coding agents, in the Agent tab's header (the meter
    closest to its limit; "Plan limit reached" and when it resets), and in
    the agent template's harness account line. The last snapshot is kept
    per person and per sign-in source (a saved sign-in, or a coding
    agent's own login in a home; never the workspace's LLM connector), in
    memory only, said with its age. **xbind never calls a provider and
    never reads a credential file for it.** It is the person's alone, on
    the saved sign-ins' own rule: a person-only route (`GET /agent/usage`)
    and a person-scoped event (`agent-usage`); nothing of it enters a
    session's events, history or log — a quota-exceeded turn records one
    fixed sentence there, and the reset time goes to the person.
  - **Why.** Both pinned adapters already report it, so nothing has to be
    scraped, and a provider is never called with a person's token by
    xbind (D230). An email and an organisation are personal data: other
    people may read some sessions' events, and the workspace agent reads
    the sessions it started.
  - **What it cannot show, said in words rather than a blank.** A saved
    Claude token (inference scope only) has no email, and its usage
    appears after the first turn; an API key has no plan; nothing shows
    before a session has run.
  - **Rejected.** A "refresh now" that starts a CLI for the purpose; xbind
    calling the providers' usage endpoints with stored tokens (what the
    menu-bar tools do: undocumented endpoints, and against "xbind calls no
    provider").
  - **Mine, not confirmed by the owner:** memory only (gone at a
    restart); "Show my account's email" as one switch per device.
  - **Unverified without real accounts:** the real payloads, whether a
    setup-token's meters appear after a turn, Codex Business credits —
    the owner's checklist is in the keep folder
    (nx-usage/real-account-checklist.md).
  - **The app (D359 and D360 on iOS, 2026-12-18).** The app draws the
    device sign-in and the usage from the answers the web's cards use and
    nothing else: the page and the code from the person's own
    `…/signin/device` answer (never an event, a push or a log), the usage
    from `GET /agent/usage` and the `agent-usage` event. The banner's one
    button starts the sign-in and opens the sheet; closing the sheet
    leaves it running. The page opens in Safari, never an in-app web view;
    a page that is not the provider's is selectable text only. The code
    view is privacy-sensitive and blurred while the scene is not active,
    and Copy writes a local-only pasteboard entry that expires with the
    code. Sign out of a CLI's own login runs its logout line, never
    deletes a file. The header shows usage only once its session's agent
    said it; while it has no key it asks again on load, on every
    agent-usage event and on its minute tick, and a late "none" never
    takes a key away. A session whose status is an error WITH a device
    sign-in offered is not ended (xbind keeps it up for the sign-in). A
    read of the dismissals that began before a change made on the device
    is dropped (it put a dismissed line back).

- **D361 — Switch the sign-in of an open coding-agent session** (2026-12-18).
  **Owner's request (verbatim):** "ACP harnesses - make it possible to switch
  Sign In on an open/started session (currently that requires setting new
  default signin, then stopping and starting sessions)". It completes his
  2026-10-01 ruling: "Multiple logins per harness (e.g. personal + company
  subscription); ideally switch within one session (adapter restart with the
  other credential + session/load resume)."

  **Decided (by the coordinator; the owner has not confirmed these):**
  - The switch is the existing restart in place (D75/D267): `POST
    /term/sessions/<id>/restart {signin}` now also takes `"home"` (the CLI's
    own login in the $HOME the session mounts) and `"connector"` (the
    workspace's models) beside a saved sign-in's id. A saved id is always
    `si_…`, so the words never collide; the field stays a string, which an
    older client (the app's `RestartOptions.signin: String?`) already carries.
    An older xbind answers the words 404 "no such saved sign-in" with the
    session running. Nothing else changes: not the default, not other
    sessions. The conversation resumes where the coding agent can reopen it
    (the home is kept; Claude Code's and Codex's conversations live in the
    home, Codex's private key home links `sessions/`).
  - `GET /agent/signins?session=<id>` answers `switch`: current, busy,
    conversation (resumes | new | none), and per option ok / state (refused,
    expired, trust, home-first, unavailable) / why / trust question / D360
    snapshot — the menu draws it and decides nothing. `fixed` (no options)
    for a sub-agent (D345) or a scheduled job's run (D346): their own rules
    decide, and a restart naming a sign-in for them is 409.
  - Who: the person themselves (`term.SigninOwnAct` = `signinPerson` minus
    their workspace agent), checked FIRST in both routes
    (`term.switchWho`): anyone else gets the same 403 words whatever the id,
    another person (an admin too) the 404 of a made-up id. A session the
    workspace agent started is switched by its person alone (D267's bound
    otherwise stands; its row and notice still name no sign-in).
  - The rule stands: refused/expired not choosable (the restart now refuses a
    refused one too, 409); a tile that isn't only theirs asks the existing
    trust card first; the connector's gate as for an open.
  - The old credential: the old adapter and sandbox end before the new one
    opens (a Codex key file lived in that sandbox's private key home); the
    new session ALSO masks the old secret (its redactor adopts the old one's
    needles), because a resumed replay carries what the old process printed.
    Audit: `signin.switch` lines, from/to as ids and names.
  - UI: the Agent tab's sign-in line is a menu (`<bx-agent-switch>`). A turn
    at work: the switch WAITS for the turn to end ("Switches to ‹name› when
    this turn ends", the one working mark, Cancel), and "Switch now" stops
    the turn after a confirmation naming what is lost. Rejected: stopping the
    turn by default as the network/tile-API pickers' restart does — a sign-in
    switch is often wanted because a plan is near its limit, and waiting
    costs nothing; the pickers' restart is unchanged.
  - Rejected: an object form `signin: {use, id}` (an older xbind would 400
    the whole restart body; an older app's typed string field couldn't send
    it); a separate "switch" route (the restart already keeps tab, name,
    options and resume); deciding options in the client.
  - Not done: `bx agent` has no restart and no sign-in listing — nothing to
    extend (a `bx agent restart <id> --signin <name|id|home|connector>` would
    be refused from a tile's terminal anyway: a terminal's token is not the
    person themselves).
  - The app (iOS): the agent screen's sign-in line is the anchor at the head
    of D360's plan line; its menu is a popover under the anchor (a sheet on
    iPhone), as tall as what it holds and no taller (past a maximum it
    scrolls), drawn from `switch` alone — no SwiftUI Menu (it can't draw
    meters or greyed rows with reasons). Decided by the app stream (the
    owner has not confirmed):
    - `conversation: "new"` is asked first in a plain question ("Switch to
      ‹name›?", Switch / Cancel, `fresh` as its body) — the web says it in the
      menu without asking.
    - A switch that waits for the turn's end is held by the screen only:
      leaving the screen drops it (never a switch later, behind the person's
      back); the menu says so ("Leaving this screen cancels a switch that
      waits."); from the background, the catch-up's turn end runs it.
      Rejected: keeping it across screens — it would need a workspace-wide
      holder that follows the turn of a session no screen shows.
    - Trust stays web-only in the app: a saved sign-in in state `trust` is
      tappable, says where the question is answered, and "Open on the web"
      opens the session's tab (`/?tile=…&session=…`) in the browser; the app
      trusts nothing.
    - Add a sign-in… opens Settings' add sheet for that coding agent over the
      menu (guided where offered, else a pasted key; the default changes only
      where the sheet already says so); once it closes the menu is read again.
      Where one can't be added (switched off, the most kept) it opens Settings
      → Sign-ins, which says why. Sign-ins… opens Settings → Sign-ins.
    - A sub-agent's or a scheduled job's run: the line is plain words (what
      `current` names) with an info mark; a tap shows `fixed`.

  **Unverified without real accounts:** whether Claude Code and Codex
  accept a resumed conversation under another account (thinking-block
  signatures; Codex's reasoning bound to an organisation). Where one does
  not, the menu must say "new conversation" for it: the owner's checklist
  is in the keep folder (signin-switch/real-account-checklist.md).

- **D362 — The workspace agent makes and arranges screens, as lines of a plan** (2026-12-18).
  The owner: "Can the workspace agent lay out screens / mobile screens? If
  not give it the abilities". It could not: it read only the workspace
  default and the org screens, as names and tile paths, and a person's own
  screens — web and phone — live in their `layout` pref, which delegation
  refuses. The design is the coordinator's; the owner has not confirmed it.
  - **What it sees.** `/delegate/map`'s screens gain the person's own and,
    for each screen, a `ref` (`me/<id>`, `org/<org>/<id>`, `default`), whose
    it is, web or phone, its mode, its tiles in reading order, `others` (a
    count of tiles on it the conversation may not see), `canEdit`, and — for
    a Tiled and a phone screen — its arrangement in the layout language.
    Text blocks are never sent. The person's switch "Let my agent see and
    arrange my screens" (agentprefs `screens`, on by default) takes their
    own screens out of the map and refuses a line on one; shared screens are
    not the person's to hide. A delegate's `GET /screens` passed a Tiled
    tree's leaves and a screen's blocks unfiltered: pruned and dropped now.
  - **The layout language.** A tile, a row (side by side) or a column
    (stacked) of layouts, each with a size relative to its siblings; for a
    phone screen the cards in order with their span and rows. xbind owns the
    geometry (`internal/screenlayout`): a Tiled screen's tree compiled
    exactly and held to `tiling.js` by vectors Go writes and JavaScript
    checks; the phone writer ported from `mobile-screens.js` and held to
    `writerProblems`, sizes clamped to the tile's card range; on a Document,
    Fixed or Canvas screen only which tiles — a tile that stays keeps its
    place, a new one is placed by the mode.
  - **Three plan-only kinds**, all "newer kinds" (`knows`): `screen.new`,
    `screen.layout`, `screen.set` (name, icon, mode). A line on the person's
    own screens is personal, starts ticked, and is applied by xbind into
    the approver's own layout (D363) — only for the plan's own person, never
    sent to an admin. An org's screen goes through `PUT /screens/org` as the
    approver under the route's own rule (`orgScreenMay`, now the rule's one
    home) at the revision the line was described at; the default is a
    workspace admin's line. A line on a shared screen is warned, so it
    starts unticked.
  - **Tiles the conversation may not see or name** (`lineAgentRefusal`'s
    per-tile rules) stay where they are and are a count — in the map, a dry
    run, the line, before and after, the outline, a refusal and an inverse.
  - **Undo**: `screen.set` the old values; `screen.layout` on a Tiled or a
    phone screen when every tile was seen; otherwise by hand.
  - **Clients.** The review draws xbind's outline as an outline (the code
    face, a line a block, indents kept; the app draws each line as its own
    text so a wrapped line keeps its depth at large text sizes) — rejected:
    a tree widget (xbind's text is the contract). A note xbind writes
    without a caps tag reads NOTE on the web and in the app (it read
    WARNING). After the person's own Apply in that page the shell reads the
    layout itself, with its writer id, then shows the screen the plan made
    or arranged and opens only the created tiles no screen line places
    (`agent-follow.js`) — rejected: switching at once (a save from a tab
    that has not read the line); the shell, not xbind's dock, drops those
    tiles, so an older shell behaves as before.
  - **The agent's side.** A look tool `screens` (the list; one screen's
    arrangement as a line takes it) rather than layouts in `workspace_map`,
    which stays a line a screen. The backend maps a screen's name to its
    ref, a tile's title to its path and an org's name to its id, and never
    checks the layout language: xbind is the one validator. A refused line
    refuses the plan, and the model is told to propose the rest again.
    Verified against a real model (deepseek-v4.1-flash, 2026-12-18,
    scenarios 32–35: a screen with one tile beside two stacked, a new tile
    onto Home, a phone screen with its first card large, "tidy my screen"
    touching that screen only — each one look and one plan, no question).
  - Rejected: a `screen.delete` (the person closes a screen with one click);
    a picture of the layout on the review (the line's outline says it; a
    follow-up if wanted); arranging Document, Fixed and Canvas screens by
    coordinates (the agent makes a screen Tiled when an arrangement is
    asked for); naming hidden tiles in an inverse; a later line naming a
    tile an earlier `tile.import` line makes (D291 refuses that for every
    kind).

- **D363 — xbind writes a person's own layout, and mends a save made in ignorance of it** (2026-12-18).
  Until now only clients wrote the `layout` pref, whole and with no
  revision. An approved line on the person's own screens (D362) is applied
  by xbind: under the bucket's lock it describes the line again from the
  layout as stored, writes that one screen only while it is what the review
  showed, and publishes the `prefs` event with no writer id, so every open
  client of the person reloads. It never changes `active` (D281).
  - **Why mending.** A client that has not reloaded saves its whole stale
    layout and would undo the line: a tab mid-edit, and above all an older
    shell opening a plan's new tile on the current screen (D281) in the
    moment of the Apply — the main path of "make a tile and put it on a
    screen".
  - **Who has seen a line** is decided by reads, not by what a save holds:
    a client that fetched the person's layout after the line was applied has
    seen it — by its writer id where the read carries `X-Prefs-Writer` (the
    shell and the mobile editor from this release), else by its login
    session or device (all tabs of that browser; counted only from 5 s
    after the plan's apply ended, so another tab's read does not excuse an
    older shell's save that was already on its way). The first design
    judged by the save's content and was wrong: removing by hand the tile
    the agent had just added made the screen "exactly as before", so the
    tile came back.
  - **The rule**, per remembered line, for a `PUT /prefs/layout` of that
    person's own bucket: a client that has seen the line — its save stands
    (without the screen: the person closed it, the line is forgotten). One
    that has not: a screen the line made and the save lacks is added; a
    screen that was there and the save lacks was closed (forgotten); a
    screen exactly as before the line gets the line's result; anything else
    within 60 s of the apply's end gets the result plus any tile only the
    save has (the tile the shell just opened), and later stands, that
    client then counting as having seen it. A save xbind changed is
    published with no writer id, so the tab that wrote it reloads too.
  - Lines are remembered in memory only: 32 a person, 24 h. An xbind
    restart forgets them, and a stale tab then wins, as between two clients
    today. Nothing else about `PUT /prefs` changes: no other key, no tile's
    bucket, no other person's.
  - Rejected: a revision on the layout pref (every client in the wild
    writes it whole without one); a marker inside the screen for clients to
    carry back (an edit path that drops it would turn a person's own edit
    into a stale one); persisting the entries.


- **D365 — An analysis of a workspace agent's conversation runs under that conversation's agent session** (2026-12-18).
  "Why" and "Summarise" (D356) failed on every workspace-agent
  conversation in v0.3.99 and v0.3.100: the LLM connector's holder rule
  (D228 C0) refused the analyst's calls, `403 xbin_llm_policy`, because an
  analysis's runs carry origin `analysis` and the backend sent the
  session's handle only for runs of origin `workspace`. The owner reported
  it; the rule below is the coordinator's and he has not confirmed it.
  - **Decided.** An analysis of a workspace conversation is that
    conversation's text going to a model. So its model calls — its own run
    and every window under it — carry the analysed conversation's handle
    (`wsSessionOfText` follows an analysis run's `origin_id` to the
    conversation, the same person at every hop), and the three hooks apply
    to them as to the conversation's own calls: the header, no call while
    the session is held, none while the agent is off. It runs on that
    conversation's model alone: the offer is that one model, another is
    refused at the start, and every tier of the analyst's config is that
    model (the analyst compacting its own context would otherwise ask for
    the instance's summarising model, which the session does not serve).
    Before it starts, the session is made ready as the conversation's next
    turn would: a handle xbind forgot is opened again holding what the
    conversation holds, a held conversation or a switched-off agent starts
    nothing, in their own words.
  - A call the connector refuses ends the analysis with the connector's
    reason, once, and what to do ("start it again"): no silent retry, and
    not the chat's "write again". A handle that goes while it runs is not
    reopened mid-run (a conversation's turn has nothing for that either).
  - xbind's side is unchanged. AgTT and a tile session's analysis send no
    session, as before.
  - Why: the holder rule makes where a conversation's text goes the
    decision of the orgs whose data it holds; an analysis is the same text.
  - Rejected: an exemption for analyses at the connector (the text could
    then reach any model); a session of the analysis's own (a second record
    of what is held, to keep in step); offering the instance's model list
    (the connector refuses all but the session's); starting while the agent
    is off and letting the first call fail.
  - Tests: the backend's with a stand-in connector that applies the rule;
    `test/isolated` `TestWorkspaceAgentAnalysis` through xbind's real rule
    (the test whose absence let this ship); the browser pass
    `traceWs[why]`.

- **D370 — xbind reads an agent session's stderr itself, from the process's start; the reap ends that read, not a timer** (2026-12-18).
  Found while asking why twelve tests of `internal/term` each took an exact
  5.0 s. A session's stderr was read by the ACP client, which starts its
  reader only once the spawn frame is written. A process gone before that
  frame reached it (ended at once, or dead on its own) had no reader, so a
  failed start waited out a 5 s timer for a drain that could not happen
  and then quoted nothing of what the process wrote. People met it in one
  case: an xbin Agent session ended while a development xbind was still
  building the agent's program stayed "starting" for the whole build plus
  the 5 s (19.6 s measured; 8 ms now).
  - **Decided.** `createAgent` gives the process a pipe of xbind's own and
    reads it from `cmd.Start` on into the session's log, line by line. The
    reader ends at the pipe's end, or when the process was waited for: the
    reap sets a read deadline in the past and the reader takes exactly
    what the pipe holds then, so no line written before the exit is lost
    and a process that escaped the kill cannot keep it reading. A line is
    held up to 16 KiB and logged in pieces beyond (the process is the
    sandbox's). The start's context is the session's: ending the session
    stops its wait for xbin Agent's program, while the shared build goes on
    for the sessions still waiting.
  - `exitWait` stays only as a bound on a broken premise (an error that
    says the process went away while it is never reaped).
  - Rejected: a shorter timer (still a wait, still quotes nothing);
    skipping the wait for killed sessions (every end kills, so a deliberate
    end can't be told from a failure, and the failure still loses its
    lines); the same reader on `exec`'s `StderrPipe` (the wait's close cuts
    off lines still in the pipe); `exec`'s writer with `WaitDelay` (changes
    every session's wait and brings a timer back).
  - Left: a release xbind's verification of the program (milliseconds,
    once per boot) does not follow the context.

- **D368 — Tile icons: two fixed files, drawn in a sandbox, served as xbind's own PNGs** (2026-12-18).
  The owner (verbatim): "Icon mechanics - probably one of two fixed
  filenames, icon.png, at least 256x256, up to 1k, recommended 512, or
  icon.svg, which xbin runtime renders (safely with some pretty
  memory-safe/sandboxed renderer) to .png before serving to frontend."
  The file names and the PNG's bounds are his; the renderer and the rest
  below are the coordinator's and he has not confirmed them.
  - **The files.** `icon.svg` (at most 64 KiB, a square viewBox, at most
    4096 elements 64 deep, UTF-8, no entity declarations) or `icon.png`
    (square, 256 to 1024 px, 512 recommended, 8-bit RGB/RGBA or a palette,
    still, at most 1 MiB) at the tile's root; with both, the SVG wins. No
    manifest field. Anything else is "no icon" with a reason a person can
    act on.
  - **A client only ever gets a PNG xbind encoded.** `GET
    /api/xbin/tile-icon?tile=&size=[&ground=][&v=]` at ten fixed sizes
    (16 to 512), immutable when `v` names the icon's content tag, `nosniff`
    and a sandboxing CSP. A tile author's PNG chunks and SVG never reach a
    browser or the app.
  - **The SVG renderer** is resvg (Rust; no text, fonts, raster images or
    svgz, every image resolver answering nothing) compiled to WebAssembly
    with no imports at all, run inside xbind by wazero: memory-safe and
    sandboxed. 64 MiB per render, 2 s (the context closes the module), two
    renders at once, a fresh instance per render (nothing crosses between
    tiles), the module answering pixels whose length xbind checks before it
    encodes. A Go check refuses what safety needs before the module sees
    the file. The module is committed (`internal/tileicon/xbin-icon.wasm.gz`,
    410 KB, the same for every architecture) with its hash; `make
    icon-check` and `make release` rebuild it from the pinned image and
    must reproduce it, so a plain build needs neither docker nor Rust.
  - **A PNG** has its chunks walked and its header held to the rules
    before Go's decoder sees it; nothing after its end chunk is read.
  - **Who may read it**: whoever the `/components` listing shows the tile
    to (`listable`, the one rule for both); anyone else gets the answer of
    a tile that does not exist, before any file is opened.
  - **No walk, nothing at boot**: found when asked for (two names in a
    tile the registry knows), kept in memory (256 icons, 32 MiB; nothing on
    disk), a tile's state under its code root and save generation — and a
    save elsewhere in the tile costs a stat of the icon, not a read.
  - `/components` rows gain `iconImage` (the tag; `icon` was taken by the
    manifest's glyph name, D194), `/tile-status` gains `icon`, `bx icon
    <tile>` says what xbind makes of an icon and writes the PNG, so the
    agent that drew it can look.
  - `ground=day|night` is in the route, the tag's cache key and the ETag,
    and is the identity today: room for a design that swaps a colour per
    theme (the chosen one, D369, swaps nothing).
  - Rejected: native resvg through `internal/confine` (a sandbox launch per
    render, and none where isolation is off); a pure-Go rasteriser in
    process (a hang cannot be cut off); a pool of module instances (state
    could cross tiles); the module returning PNG bytes; a disk cache
    (ceph); a render per size (one at 512, the rest area-averaged).
  - Known: one tile whose author keeps rewriting a slow SVG can hold both
    render slots (2 s each), delaying other tiles' first draw; drawn icons
    are unaffected. The compiled module stays resident (about 25 MB) after
    first use.

- **D364 — "Show Pretty": one viewer that lays a prompt, a tool description or raw JSON out for reading** (2026-12-18).
  The owner's request (verbatim): "All places that show prompts/tool
  descriptions etc - add a button on those code blocks 'Show Pretty' that
  opens a popup with a json formatted such that eg strings are printed
  rendered markdown blocks which are actually human readable". The full
  entry — the viewer's contract (`/vendor/chat/pretty.js`, chat kit
  revision 9), the layout rules and size thresholds, where the button is
  and where it is not, what was rejected — is in
  [show-pretty.md](show-pretty.md).
  - Untrusted text reaches the page as text; markdown only through the
    hardened renderer (D224), its one `innerHTML`.
  - Found on the way and fixed in that renderer: a link whose scheme hid a
    tab or a newline (`<java⇥script:…>`) was live, because a browser drops
    those inside a URL. The address is now judged as the browser reads it,
    and a link is live only with no scheme or on http, https or mailto (a
    list of what is allowed: any other scheme hands the click to a program
    on the person's machine). The coordinator's tightening; the owner has
    not confirmed that `tel:` and other schemes are no longer links.

- **D366 — The prompt cache, call by call, in Diagnose context; a token axis that zooms; "Ask why" shows its element** (2026-12-18).
  The owner's request (verbatim): "Diagnose context tool - Show Cached
  part of the conversation, show new input&cache miss, add vertical
  stretch/zoom controls (incl shift+scroll etc.); […] In Why explainer -
  1. Show the contents of the element that the why is on". The full entry
  — the terms (cached, new input, could have been cached, a break, a miss
  and its likely cause), the thresholds and their reasons, how each is
  drawn across a column's whole width, the wheel and key map, what was
  rejected — is in [agent-trace.md](agent-trace.md) (trace kit revision
  4). The thresholds and "a miss after a long gap is information, not a
  warning" are the builder's defaults; the owner has not confirmed them.

- **D367 — The checks are fast enough to run: sharded, filtered, and waiting for the thing itself** (2026-12-18).
  The owner asked where the development, pre-release and release time goes
  and to shorten every loop "without sacrificing useful coverage or
  correctness". What was built from the analysis:
  - `make check` 93 s → about 31 s: its two long end-to-end tests
    (`internal/boot`) wait for a settle signal read from the daemon — a
    barrier through the watcher's own event queue (`watch.Watcher.Sync`),
    then "nothing in progress and no counter moved" in the watcher, the hold
    tracker and the runner — instead of fixed sleeps, and their cases run
    side by side. A negative after it is still a proof (mutations of the
    product fail the tests; with the signal switched off two cases pass
    vacuously). The hooks are test-only: xbind uses none of them.
  - `make test PKGS=… [RUN=…] [TESTFLAGS=…]` runs some packages exactly as
    the whole check would (tags, shards, the timing store). `make check`
    refuses the variables: it stays the definition of done.
  - `hack/tile-check.sh` runs a tile backend's tests as shards of ONE test
    binary (`hack/check tiletest`): 393 s → about 21 s here. Every test
    runs exactly once; a shard that dies names what it had not finished; no
    result caching (a stamp would miss the files and environment a test
    reads). The shard count follows the CPUs it may use.
  - The fake iOS end-to-end cases of `ci-local-check` no longer sleep
    through a simulator warm-up (a `sleep` that only logs, its values
    asserted from the log): 417 s → 73 s; CI's critical path.
  - A release builds both architectures at once, packs each as it is built,
    keeps a build cache that outlives the builder, and uploads to a draft
    it publishes after the manifest (`deploy/publish-release.sh`;
    `--build-only` rehearses).
  - The pre-push set is in the repo as `make prepush`: declared once, run
    as a graph by what each step needs.
  - Rejected: shorter sleeps, longer timeouts, retries; `t.Parallel` in the
    agent backend (56 `t.Setenv`, 65 package-variable overrides); moving
    budget tests off the pre-push set; a filter on `make check` itself;
    exporting the image's filesystem directly (it loses hardlinks).

- **D369 — Tile icons: section plates whose colour says the tile's subject** (2026-12-18).
  The owner asked for a design system for tile icons ("clean, brutalist
  newspaper", "easy to distinguish with clear shapes", colours with roles,
  rules and meanings), compared four candidates and chose "A, Section
  plates"; then redirected what the colours mean: "new system makes a lot
  of sense, keep categories, 7 plates are ideal, automations!=infrastructure",
  chose "Dark = Automation", and added: "Special case for cobalt tiles
  which are primarly human-interactive - admin, manager but not eg Backups
  - make their inside yellow/gold instead of white."
  - **The icon**: a full square plate of one colour, edge to edge, with one
    heavy pictogram knocked out in one tone; exactly two colours; a 32-unit
    grid of even coordinates, the pictogram inside 4..28; no letters, no
    second colour, no status mark.
  - **The plate says what the tile is about**, by seven questions asked in
    order, the first yes deciding: dark graphite `#44475A` Automation (a
    tile whose main job is to act on its own, whatever its subject — asked
    first, so it wins); green Money (its main object); magenta AI and code;
    cyan People; yellow Operations; cobalt Workspace (the workspace itself
    and what it stands on: what the workspace stands on wins over
    Automation); violet Knowledge and work, and the default. A connector, a
    store or a dashboard takes its subject's plate.
  - **Cobalt has two tones**: gold `#FFD000` for a workspace tile a person
    mainly works in, white for what runs underneath. Gold is allowed on
    cobalt only.
  - **A tile with no icon** shows what xbind draws from its title: a
    concrete-grey plate `#666A7E` with one white block capital — it claims
    no subject and reads as missing. Every listable tile has a picture:
    `/components` rows always carry `iconImage`, `iconOwn` for the tile's
    own file.
  - **The profile is data** (`internal/tileicon`: plates, tones, meanings,
    questions, the geometry rules), the one home of the meanings; the guide
    (`docs/tile-icons.md`) and the sub-agent's brief
    (`docs/tile-icon-brief.md`) are generated from it. Safety refuses an
    icon (D368); the design profile advises and never refuses — someone's
    own logo still shows — and `bx icon` exits 3 on design findings so the
    agent that drew an icon can loop until it is clean.
  - **Every tile gets one**: every shipped tile, template and example has
    an `icon.svg`; the starter template has none, on purpose, and a test
    keeps it so. Every place a coding agent learns to build a tile says the
    same paragraph: a tile is not finished without an icon; the building
    agent gives the job to a sub-agent of its own with the brief, then
    checks with `bx icon` and looks at the picture. A session that starts on
    a tile without an icon of its own is told so (the door).
  - **On screen** (`/vendor/bx-tile-icon.js`): wherever a tile's name is a
    row's or a title's subject, its plate stands left of it, never tinted,
    rounded or clipped; dimming is by opacity only.
  - The workspace's own chrome keeps its colours (terminals green,
    administration and elevated modes yellow): a different layer; the
    owner was asked and did not change it.
  - Rejected: colour by kind of tile (the first reading: six plates —
    workspace's own, machines, agents, access, infrastructure, people's
    work); ink with one spot colour (needs a colour swap per theme); a
    typographic system (read, not recognised); overprint blocks (white
    tiles are loud on Concrete Night); the dark plate as infrastructure
    with automations following their subject; a lighter second plate or a
    rule mark to split people's own apps; refusing an icon on design
    findings.

- **D371 — An agent session's whole log is kept on disk as it goes; the Agent tab scrolls back to the first message** (2026-12-18).
  The owner: "Tile agent - not possible to scroll up, at least with xbin
  agent, more than 1-2 screens, we had and should have dynamic loaded
  scroll-up (not jumpy) for agent transcripts from storage, now half/one
  screen up I just see '… earlier events dropped (log limit)'". A session's
  log was a ring of 5,000 events in memory, and a streaming model produces
  an event per chunk: two to four minutes of streaming.
  - **Decided.** The log is written beside the session's history entry as
    it goes (`<id>.events/`: segments of about 1 MiB, each starting with the
    page state before it; 64 MiB a session, the oldest segments going
    first), by a writer of its own that never blocks the agent's stream. A
    page older than the ring comes from it through the page read clients
    already use. It is the history entry, kept early, under exactly the
    history's rules: where it lives, who reads it (the person; never an
    admin through their pass into the session, who gets the ring), and
    deletion with the entry. The ring is bounded by bytes (up to 40,000
    events).
  - **Tightened with it**: someone viewing as a person reads neither the
    history entry nor the kept log of a session whose home was kept
    encrypted for that person — live, view-as was already refused such a
    session, but its history was readable.
  - The Agent tab's "Diagnose" stands at the end of its status row, for
    every tile agent.
  - Not decided here, and said to the owner: history and the kept log are
    plain files in xbind's data directory (unsealed, as before); the 64 MiB
    cap; a "keep no history" switch.
  - Rejected: a bigger ring alone; coalescing deltas harder (a worse live
    display, and no byte-for-byte storage); reading the coding agents' own
    stores (sandbox-written data, D78); a separate tree (every deletion
    path would need a hook).

- **D372 — Several waiting requests are one approval; an "always" answers what it covers** (2026-12-18).
  The owner: "tile agent - when multiple actions for a tile are proposed -
  1. approvals aren't grouped, so 10 calls are 10 separate approvals, 2.
  when I Always-allow for some action or always-allow a tile the other
  pending approvals that this always-approve would cover should get
  automatically approved".
  - **In xbind**: when a person's "always allow" records a session rule,
    every request of that session still waiting that the rule covers — by
    the same matching a later request gets, never a wider one — is answered
    by it, oldest first, logged as answered by the rule
    (`permission.resolved` `by: "auto"` with `rule`). One lock holds the
    answer, the rule and the sweep; filing holds it too. Never a plan
    approval or a mode switch, never with an option that raises the mode.
  - **In the Agent tab and the dock**: two or more waiting requests that a
    plain "allow once" can answer are one approval (`/vendor/chat/permgroup.js`,
    chat kit revision 10): every line ticked except one the agent marks as
    refuse-by-default; Allow answers exactly the lines ticked and armed when
    it is clicked; it waits 600 ms again whenever what it stands for
    changes, so a request that arrives late is never taken by a click
    already on its way; Deny answers only what was seen; one "Always allow"
    per rule two or more lines share.
  - xbin Agent asks a step's calls together (it asked one at a time, so
    nothing ever waited beside another).
  - The workspace agent's own requests (the dock's approval sheet, its
    "this call" and "this tile" standing choices) get the same two things.
  - Rejected: a sweep inside `Resolve` (embedders reply one resolution); a
    batch route; late arrivals unticked (against "preselected");
    docking the group in the tab's foot.
- **D373 — A part that keeps breaking the prompt cache is a finding** (2026-12-18).
  After the first real conversation looked at in Diagnose context: the
  workspace agent's coordination section, rewritten before every call,
  cost 31k of 85k input tokens and no detector said so. The full entry —
  the detector `cache-break-repeat`, its thresholds, why `cache-collapse`
  could not see it, what was rejected — is in
  [agent-trace.md](agent-trace.md). What it found is fixed by D376.
- **D374 — An "always" grants what was shown, never more** (2026-12-18).
  From the real-model run of the grouped approvals (D372): xbin Agent's
  "Always allow" recorded its rule by the tool's kind, so allowing one
  command "always" allowed every later command.
  - A rule is a request's kind AND title (`sdk/acp` `RuleFor`): a command
    is allowed only as it was written; a different one asks again.
  - A request may declare the wider rule "every one of this kind"
    (`_meta.permission.rule: "kind"`), honoured for `RuleWideKinds` only —
    edit, delete and move: changes to the session's files, which a person
    reviews as a diff. The surface words it from the rule ("every edit"),
    so no title is shown for a rule wider than that title. Never a command,
    a fetch, another kind or a mode switch, whatever a request declares.
  - A command shown clipped or on several lines offers no "always": what
    would be granted could not be read whole.
  - A session kept from before asks again for commands (its old kind-wide
    rules are not carried over).
  - The coordinator's rule; the owner was asked which width he wants for
    edits and has not answered — the default above is the narrow one that
    still lets "always" answer the edits waiting beside it.
  - Rejected: prefix or pattern rules for commands (what a pattern covers
    cannot be shown as words a person can check); keeping kind-wide rules
    and warning.
- **D375 — A tool call a model writes as text is not its answer** (2026-12-18).
  Two real runs (2026-12-15, 2026-12-18): DeepSeek V4.1 Flash, through an
  OpenAI-compatible upstream, wrote its `plan_propose` call as its own
  tool-call markup inside its text, malformed; the turn ended with raw
  markup as the reply and no plan.
  - A reply with no tool call whose text holds a call written out — one of
    the listed markup families (`leaked_call.go`, the one place they are
    listed, each with where it was seen), outside code, naming a tool this
    request offered — is kept out of what the person sees, noted in the
    transcript, metered and counted against the step cap, and the model is
    told once, on the next call only, to make the call itself. A second
    leak in the step ends the turn in words a person can act on. The text
    stays in Diagnose context as the call's response.
  - It is never parsed and run: both leaks seen were malformed, and running
    half-understood arguments is how a wrong plan gets proposed.
  - Strict by design, so prose about a tool call is not taken for one:
    outside fenced and inline code, a tool of this request; the JSON-fenced
    form counts only as the whole reply.
  - Rejected: repairing the markup; a provider-side parser setting (not
    ours to set on every upstream); a silent retry (a person debugging a
    slow turn must see why it took two calls).
- **D376 — The workspace agent's per-call block ends the request; the rest of its prompt is read from the cache** (2026-12-18).
  The owner, on D373's finding: "Move the coordination block in this
  release as well, seems like a big win even for speed".
  - The block that changes before every call (This session, Notebook — who
    waits, what was approved, what the notes hold) no longer sits inside
    the system prompt, 4.8k tokens in, where every rewrite made the
    provider read everything after it again. It is appended to the request's
    last message, fenced as xbind's own (`live_prompt.go`: its tag, the rule
    that says what it is, text from anywhere else that imitates or closes
    the tag neutralised). The system prompt and the tools are then the same
    bytes call after call (`prompt_cache_test.go` holds two calls of a turn
    to ≥ 95 % of their prefix shared).
  - Measured on the real model: a turn's second call read 20,096 of 20,836
    input tokens from the cache — 740 new, against about 16,000 before.
  - The standing rules — what untrusted text is, what a tile's output may
    not do — stay in the system prompt: only facts that change ride at the
    end.
  - The block is never stored: a conversation's history is the same with
    and without it, and the call after reads everything before it from the
    cache. Unchanged-prefix share between two calls of a turn: 22.7 % with
    the block inside the system prompt, 96.3 % with it last.
- **D377 — The pre-push set is a table scheduled by what each step needs** (2026-12-18).
  The cycle-time analysis' item 2: the full set before a push took about
  56 minutes run one after another on a machine with 192 threads.
  - `hack/prepush.sh` (`make prepush`): every step once, in a table, with
    its needs — `quiet` (asserts a time budget: never two at once, and only
    steps marked safe beside it), `pair` (its own two cores, siblings idle,
    everything else pinned to the rest), `heavy` (sizes itself to every
    CPU: one at a time), `build` (docker and Swift builds, which escape
    CPU pinning) — and a scheduler that runs what may run together.
    13–15 minutes measured; the budget steps keep their margins (worst
    integration latency budget: 63 % of its limit alone, 64–65 % in the
    graph).
  - Measured runs set the exclusions, not a model: starting everything at
    once made timed tests fail (four Go runners stacked), so `heavy` and
    `build` exist.
  - A step is dropped only with proof that another step runs the same
    thing (the four dropped ones are named in
    [maintenance.md](../docs/maintenance.md) §Before a push).
  - A failure seen only in the graph is a bug to root-cause — in the test
    or the product — never a reason to rerun or to take the step out.
  - Rejected: all steps at t=0; a CPU-weight model; editing the build
    scripts' docker network (the iroh helper's cache key); a drawn
    schedule that rots when a step's time changes.
- **D378 — A standing approval allows what it covers that waits, and takes it back with itself; the workspace agent's calls are one approval** (2026-12-19).
  D372's two things for the workspace agent's own requests (the owner:
  "10 calls are 10 separate approvals"; "the other pending approvals that
  this always-approve would cover should get automatically approved"), and
  what the coordinator's review of the gate added.
  - **The sweep.** A decision that records a standing approval ("this exact
    action", "this tool", "every change to this tile"; for an hour or until
    taken back) allows, in the same step and under the same person lock,
    every waiting request of the same agent that the approval covers — by
    the gate's own function (`Approval.covers`), never a wider one. Narrower
    where a sheet asks more than a plain Allow: only tile calls and MCP tool
    calls (a tool only under its own approval with the definition it was
    asked with, never from a conversation whose every outside call is
    asked), never a body nobody can read, never another agent's. Each is an
    ordinary once-ticket with `under: "approval:<id>"`; the answer lists
    them (`swept`); a request filed later that an approval covers is filed
    allowed. Verified against `apiDelegateRequestNew`: a request of kind
    call on a tile is a tile API call and nothing else.
  - **A conversation that read the web.** Its requests are decided where
    their banner shows: swept only by a decision made on such a request,
    never filed allowed. In return they join the group (below) under that
    banner — left out, a research-then-update conversation kept its ten
    sheets.
  - **Taking it back.** Dropping an approval voids the unused tickets it
    allowed (`200 {voided}`, a log row each); a ticket never outlives an
    hour approval; the same approval given again keeps its id; and whatever
    the store could write, a ticket is honoured at redeem only while its
    approval stands (`RedeemCall` reads it under the lock) — the revoke
    drops the approval first, and a failed write must not leave fifteen
    minutes of tickets.
  - **The group.** In the dock's foot and on `/xbin/agent`, two or more
    waiting tile calls are one approval (`agent-group-words.js` over the
    chat kit's `permgroup.js`): every line ticked but a warned one; a body
    longer than a line held, unticked, until its line is opened and all of
    it is on screen; Allow answers exactly the ticked and armed lines, each
    the sheet's own once; the standing choices are the sheet's, the wider
    one through its second step, which says how many others it allows; a
    choice that covers a web-read line is sent through one that was read.
    Starts, messages, new tiles, web pages, MCP calls, ends of sessions and
    binary bodies keep their own sheet.
  - Rejected: a sweep across agents; a sweep from an approval added in
    Preferences (no agent's request made it); a group Allow that counts a
    held body as seen; sweeping a web-read request from a plain decision;
    trusting the revoke's own write to end its tickets.
- **D379 — The workspace agent's session files: text it writes once and uses by name** (2026-12-19; reworked 2026-12-20, before any release).
  The owner: "Workspace agent - let it write plans in some eg session
  file? (workspace agent sess files should have some auto-cleanup and
  strong cleanup-after-use), so that the agent can dry run huge plans then
  quickly iterate, re-dry-run and then run for real without rewriting
  constantly" — after a real model, before proposing for real a plan it had
  dry-run: "I need paste the whole JSON again. Sigh huge." Built first as
  plan drafts with an edit tool of their own; then, seeing that: "Plan
  drafts - general session files make more sense, less new tools and more
  general". So the storage and the tools are general — one mechanism for
  any large thing the agent writes once and uses or changes by reference.
  - **What.** Text files of ONE conversation, named by the agent
    (`plan.json`, `brief-crm.md`; `[a-z0-9][a-z0-9._-]{0,63}`), rows in the
    agent backend's own database (`ws_files`, `ws_files.go`) — nothing on
    disk, nothing walks the workspace. At most 256 KiB a file, 16 files and
    1 MiB a conversation; a new file past that replaces the files not held
    that were unused longest, said by name (when only held files would make
    room, nothing is written, in words); an edit never deletes another
    file to fit.
  - **Three tools, shaped like the notebook's** (`ws_tools_files.go`):
    `file_write {name, text}` makes or replaces; `file_edit {name, old,
    new, all?}` replaces an exact piece (`old` exactly once unless `all`;
    the template's own exact-edit matcher, `applyEdit`), and for a `.json`
    file says whether it is still valid JSON and, if not, the line, column
    and why — it doesn't refuse: the model mends it; `file_read {name?}` a
    file's text (paged past 32 KiB), or with no name the conversation's
    files with size, last use and the request each is held for. The names
    are the template's own file tools' (`files.go`), whose toolset the
    workspace class doesn't have: a profile may take a core tool's name
    when it answers at once, changes nothing outside its conversation and
    its class lacks that toolset (`coordShadows`, coord_tools.go) — a
    workspace conversation runs these, every other conversation the
    template's. They are not side effects (as the template's aren't): no
    approval. `plan_draft` is gone.
  - **Used by reference, the content never sent again.** `plan_propose
    {from}`: the file holds `{title, changes}` as JSON and nothing else
    (another key, or text that isn't a plan, is refused in words with
    where it breaks); title and changes are then not given; `dry_run` and
    `replaces` as before. `tile_call {body_from}`: the body is the file's
    text exactly (not JSON: refused, with where); everything else of
    `tile_call` is unchanged, and the approval shows xbind's reading of the
    exact body, as always. Next to take a `…_from`, each one small change
    (the same `wsFileUse`, a wrapper and its sentence): a brief's text
    (`tile_agent_brief`'s fields, an `agent.start` line's `goal`/`known`),
    `mcp_call`'s arguments, `admin_propose`'s changes — not built until a
    real conversation needs one.
  - **Kept without being asked.** An inline `plan_propose` whose arguments
    parse as a title and 1–20 changes is saved as `plan-<n>.json` (n never
    given twice in a conversation; a name the model gave a file of its own
    is skipped): a dry run, a call this backend refuses, one xbind's
    description says it can't apply, one that was proposed. The answer ends
    with ONE short sentence naming it and how to reuse it (`Kept as
    plan-1.json: plan_propose {from: "plan-1.json"} proposes exactly this;
    file_edit changes a part.`; after a refusal it says to mend it; a
    proposal says `It is request 1; plan-1.json is kept while it waits: to
    change it, file_edit, then plan_propose {from: "plan-1.json", replaces:
    1}.`). The file is written as indented JSON in a stable layout — the
    title, then one change after another, each key of its args on a line of
    its own, keys in order, each value compact, no HTML escapes — so an
    exact piece is easy to pick out and to get right. An inline `tile_call`
    body is NOT kept: bodies are usually small, and a body worth keeping is
    one the model writes as a file on purpose. The prompt's standing part
    gains nothing: the tools' descriptions, the parameters and the answers
    carry it.
  - **The model knows what it has.** The per-call block (D376: the part of
    the prompt that ends each request) lists the conversation's files in
    one line — `Your session files (file_read reads one): brief.md 8 B,
    unused 2 h; plan-1.json 196 B, held for request 1.` — at most six named
    and the rest counted, nothing when there are none (107 bytes for two
    files; at most about 560 with sixteen of the longest names); a file past
    its day isn't listed. Listing is not a use. The cached system prompt
    and the tools don't change with it.
  - **Clean-up, automatic and strong after use.** A file a request was made
    from — a proposed plan, a tile call that asks — is HELD for that
    request: kept while it waits (`wsWaitStates`, the one definition), so
    changing a waiting plan is `file_edit`, then `plan_propose {from,
    replaces}`; deleted the moment the request is decided, withdrawn,
    expired or replaced from another file (`wsSettled`). Using a held file
    for a new request without `replaces: <its request>` is refused in words
    (the same plan, or call, filed twice). A file not held and not used for
    24 h goes; a conversation's files go with it. The sweep is SQL, on each
    file read and write, each reconcile pass and at start; its clock is one
    the tests drive. The hold is order-independent with the settle: the
    bind writes the row whole (an upsert of the text the call used, held
    for the new request), so a settle of the replaced request landing just
    before it deletes nothing that stays deleted; a request decided before
    its bind takes the file with it; a file whose request was settled
    between the call's read and its end, with nothing filed, is kept again,
    not held, in one sentence — each order forced by a test seam.
  - **What it doesn't change.** What a person reviews is xbind's
    description of what was actually proposed or asked: a file is never
    shown to anyone as the plan, its names are resolved again on every use,
    and nothing is proposed, asked or applied by writing or editing one. A
    halted agent proposes and asks nothing and may still write, edit and
    dry-run. Every query is scoped by the run and its owner. Keeping a file
    never makes a proposal fail (an error is logged once and the call goes
    on). A file holds only what this conversation's own tool calls hold in
    its transcript (`file_write`'s and `file_edit`'s arguments, an inline
    `plan_propose`'s); it is read only by this conversation's tools, and
    what they answer goes back into that transcript, to that conversation's
    model — which moves to another model only as the whole conversation
    does, under the orgs' rules that hold its transcript. So it adds no flow
    of data to another session or model, and needs no org stamp: a notebook
    page has them because other sessions read it (D231); research
    subagents, other conversations and the person's views read no session
    file. (A development build's `ws_drafts` table, this decision's first
    form, is left in place, unused: never released, never migrated.)
  - Rejected: plan-specific drafts with a line-op tool (`plan_draft {draft,
    ops}`: set, args, why, kind, drop, add/after, title — built first,
    2026-12-19: one tool per kind of large argument, and each the model
    must learn; the owner chose one general mechanism); refusing to edit
    JSON as text (the edit a model can get wrong — answered instead by
    saying, on every edit of a `.json` file, whether it still parses and
    where it breaks, and by the stable layout); keeping a body sent inline
    (bodies are small; a call that is changed is the rare case); a "repeat
    the last dry run" handle only (no way to change a part — and changing
    a part is the iteration); keeping files on disk beside the conversation
    (a walk, a second store to secure); showing the person the file (they
    review xbind's description, never the agent's own copy); other names
    for the tools (the owner's `file_*`, which a model already knows the
    shape of; the template's tools of those names stay its own).
- **D380 — A coding agent and a model the workspace agent names are preselected on the start's approval** (2026-12-19; the coding agent 2026-12-20).
  The owner: "when tile agent proposes a model, eg Sonnet, xbin proposal
  still defaults to opus, in the list it just says that agent suggested
  sonnet, but that's a manual change for me, plans should use whichever
  model is suggested by the workspace agent by default if a suggestion is
  made"; and the next day, of the coding agent: "if (optional normally
  agent should select 'default/null') an agent suggests an agent the
  suggested agent should be used". D250 ranked the agent's suggestion
  below the person's remembered and preferred choices for every field;
  this reverses that order for the MODEL and the CODING AGENT. The mode
  keeps D250's order.
  - **The model's order** (`startPick`): the person's pick on the approval
    > the model the start names, where it can be picked for the coding
    agent that ends up selected — named with it or with none, and IN its
    list where xbind knows the list (the connector's, `modelsKnown`),
    anything where it doesn't, as before — > this tile's remembered model
    > the person's preference > the default. `from.model` says `agent`; a
    suggestion that is the person's own model too says theirs. Their own
    model stays in the list, its `from` theirs — now also on a connector's
    model — one pick away.
  - **The coding agent's order** (`startPick`, 2026-12-20): the person's
    pick on the approval > the coding agent the start names (it exists and
    may run on the tile: a start naming one that may not is refused when
    filed, as before) > this tile's remembered one > the person's
    preference > the default. `from.harness` says `agent`; one that is the
    person's own choice too (the tile's, their preference) says theirs, one
    that is only the workspace's default says `agent`. Their own coding
    agent stays in the list labelled theirs: each harness of `choices`
    gains `from` (`tile` | `preference` | `agent`), which the sheet says
    beside each one not selected — "Claude Code (your preference)" — as the
    model list does (web `startView`, XbinCore `StartWords`).
  - **The agent names none, normally.** Its tools say `harness` (and
    `model`, `mode`) is normally left out: xbin then uses the person's own
    choice; one it passes is what the approval preselects. tile_agent_start's
    texts 89 bytes fewer than before (its description 1,086 of its 1,100),
    plan_propose's 7 fewer. Its prediction ("It would run on …") reads
    xbind's dry run of the start, whose answer gains `chosen` — what the
    approval would preselect, with `modeHeld` — so it names the coding
    agent "as you named it: the approval preselects it" and a held mode;
    the brief's card reads the waiting request's preview when the start
    named a coding agent or a model, and an edit of the brief keeps the
    coding agent named, as it kept the model.
  - **The mode: a suggested coding agent never asks less than the
    person's own chain.** The mode's chain is unchanged — the person's pick
    > this tile's remembered mode (of that coding agent) > their preference
    for that coding agent > the suggested mode (named with it or with no
    coding agent; never a bypass one) > its work mode (`modeFor`). The rule
    added: let OWN be the person's own chain — the coding agent the start
    would get had the agent named nothing (tile's, preference, default)
    in the mode the chain gives it with no suggestion. Where the
    suggested coding agent differs from OWN's and OWN's mode asks
    (`Provider.Asks`: its ask or plan mode) while the mode the chain gives
    the suggested one does not (whatever step it came from — its work mode,
    the suggested mode, even the person's own preference for it), the
    suggested one's `Provider.AskingMode` is preselected instead
    (`from.mode: "held"`); a coding agent with none (Codex, OpenCode) keeps
    its mode. Either way xbind's line says it, `modeHeld` ("Your own choice
    asks before acting, so Gemini CLI opens in Ask before acting, not Auto
    edit, which acts without asking." / "Your own choice asks before acting;
    Codex has no mode that does, so it opens in Approve for me, which acts
    without asking."), beside the mode on the sheet, among a plan line's
    effects, in the dry run's `chosen`, and keeping the start off the
    one-click row. "Asks less" is Asks's yes/no: a person whose own chain
    doesn't ask (their coding agent in its work mode: the ordinary case)
    sees no change. The person's own pick on the sheet wins, a bypass mode
    is never preselected (D251). Each harness of `choices` gains `mode`,
    `modeFrom` beside `model`, `modelFrom`: switching back to their own
    coding agent selects their own mode for it, not its work mode (an
    older xbind's sheet resets to `defaultMode`).
  - **Start without asking runs only on the person's own chain.**
    `unaskedStart` now compares what a start names with the chain without
    the agent's step: a coding agent other than its result, a model other
    than its model, or any mode, is 403 `needs-approval` — filed, its sheet
    preselects the suggestion — and the dry run says `needsApproval: true`.
    Before (D250, kept by D380's first part), the person's choice won only
    where they had one: a coding agent named where their chain fell to the
    workspace's default started unasked on it, and a model named where they
    had none of their own (`from.model: "default"`) started unasked too —
    the model case is what D380's first part let through; both ask now
    (`TestUnaskedStartTakesNoSuggestion`). `startPick(p, tile,
    startSuggestion{}, nil)` without a suggestion stays where it is the
    person's own chain by design: `unaskedStart` and start-defaults'
    `chosen` (what the agent reads of its person's choice).
  - **Sign-in.** Unchanged and pick-based: the sheet draws the sign-in row
    for the coding agent picked (`picked`, `sessionRows`), so a preselected
    suggestion the person is not signed in to says "Needs your … sign-in"
    and the signed-out line above the buttons, and Start is the secondary
    "Start signed out"; a row of Waiting for you offers no one-click Start
    for it unless a saved sign-in's tick is all it asks (D266/D267) — the
    rule for a coding agent picked by hand, the same.
  - **Remember.** A coding agent preselected from the suggestion, left as
    it came, is never kept — not as the tile's choice, not as the person's
    preference — and neither is a model or mode the person changed on it,
    which are kept only with their coding agent (`ownFields` returns
    nothing; the sheet doesn't offer Remember there). Their own coding agent
    picked back, or another picked by hand, is theirs to keep, with what
    they changed.
  - **Not taken, and said.** A suggestion outside a known list, or named
    with another coding agent than the one selected — since the coding
    agent named leads, only on a sheet the person switched to another —
    leaves today's result;
    the preview carries xbind's line (`modelNotTaken`: "Your agent
    suggested sonnet, which isn't offered for Codex here." / "… with Claude
    Code, not Codex."), drawn beside the model on the web and in the app,
    among a plan line's effects, and keeping a start off the one-click row
    (the sheet's to show).
  - **One path.** A single start and a plan's `agent.start` line resolve by
    the same `startPick`; the agent template now passes a plan line's
    `model` on (it dropped it before, so no plan ever named one).
  - **What stays.** The mode keeps D250's order (the person's choices
    first); a suggested bypass mode is never preselected (D251); the
    person's pick wins over everything; nothing is granted, started or
    remembered by a preselection — "Remember for this tile" keeps only what
    the person changed (D250 review M1), so a suggested model or coding
    agent left as preselected is never kept, ticked or not; nothing new
    starts unasked; the agent still names a coding agent or a model only
    when its person named one (the tools say so).
  - **Switching coding agent on the sheet.** Each harness of `choices`
    carries the model the chain preselects for it and where from (`model`,
    `modelFrom`, as `defaultMode` is its mode): a sheet that switches to the
    coding agent the suggestion was named with (or any, named with none)
    selects the suggested model there, not its default — else it is again a
    manual change. The clients read xbind's value, never the chain; an older
    xbind sends none and its sheet resets to the default. What came with a
    switched-to harness (its `model`, or its default) is not the person's
    to have remembered.
  - **A model is a model id** (the coordinator's review). The model is the
    agent's text, and since this decision the preselected value one click
    sends and the subject of a sentence in xbind's voice. A start's
    `model`/`options.model` must be a `sdk/acp` `ValidConnectorModel` id
    (1–200 of letters, digits and . _ : / @ + ~ = , -: what model ids are
    made of, nothing a configuration format gives a meaning to) —
    checked in `startScopeRefusal`, which the filing, its dry run, the open,
    the ticket's redeem, a resume and a plan's planned-tile line all pass,
    and in `previewStart`; refused with words that never repeat it. A stored
    choice that isn't one (the store takes any text up to its length) is
    never listed, preselected or said. How a start's model reaches each
    coding agent — every one in the registry is an ACP agent, and the model
    is the ACP config option `model`, set with `session/set_config_option`
    after the session is up and the CLI loaded its own configuration (a
    strict start sets nothing but a model or a thinking level; a session the
    connector serves takes only the connector's models, `AllowsOption`):
    - xbin Agent: that option, over ACP; the connector's models reach it as
      `XBIN_LLM_MODEL`/`XBIN_LLM_MODELS` (validated ids).
    - Claude Code (claude-agent-acp): that option; the connector's default
      is rendered into `ANTHROPIC_MODEL` and its kin, from validated ids.
    - Codex (codex-acp): that option; the connector's default model is
      rendered into its `CODEX_CONFIG` override, from a validated id.
    - Gemini CLI (`gemini --acp`): that option only (no connector).
    - OpenCode (`opencode acp`): that option; the connector's models are
      rendered into its inline config as `xbin/<id>`, from validated ids
      (braces there would be `{env:…}`/`{file:…}` substitutions).
    - the scripted agent (tests): that option.
    No coding agent gets a start's chosen model rendered into a
    configuration file or an argument; the check is still at the door,
    since the same text is drawn on the sheet and said in xbind's words.
  - Rejected: preselecting a suggestion a known list lacks (the start
    would fail, or run something else); saying the suggestion's source
    when it equals the person's own model or coding agent (theirs is the
    truer word); remembering a preselected suggestion when Remember is
    ticked (D250 review M1 stands), or a coding agent along with a model or
    mode changed on it (it would make the agent's pick the tile's choice
    from a mode tweak — Remember ticks itself on any change); holding the
    mode only where it came from the suggestion and not from the person's
    own preference for the suggested coding agent (they did not choose that
    coding agent for this start: their own chain is the bar); letting a
    suggestion that only differs from the workspace's default start unasked
    (the default isn't the person's choice either).

- **D381 — What waits is shown from the moment it is filed; it opens when the agent's turn ends** (2026-12-19).
  The owner: "orange 'Waiting for your approval' appears as soon as the
  toolcall runs, but the real plan opens only on turn end; The initial
  approval dialog should show at the toolcall and open should say that it
  will be available on turn end (we are doing turn end because workspace
  agent has the option to withdraw/modify proposal before ending turn)".
  Before (measured, the earlyApproval pass on the tree before this): while
  the turn ran the dock's foot was a strip ("Waiting for your approval in
  this conversation", Review), the card a needs-you marker with "Show it",
  the header counted it, the tray's rows were live, a notification went out
  at once — and the strip's Review and the card's Show it both opened the
  approval LIVE mid-turn (Apply armed 600 ms later); the app's dock was its
  quiet line with a live Review… into its sheet. So a person saw a "needs
  you" mark with nothing behind it, or a live approval the agent could
  still replace.
  - **The rule.** The hold until the turn's end stays (request_withdraw,
    plan_propose's `replaces`). From the moment xbind lists it, the foot
    shows the approval in its initial form — the plan's review, the call's
    sheet, a group (D372/D378) — HELD: everything on it that opens or
    decides (Allow, Deny, Apply, Reject, Open full review, Ask for changes,
    Ask an admin, a danger line's confirmation and red button, the ticks,
    Change…, the grant's choices, a group's Allow N, Deny all, line Deny and
    tick, the standing choices) is disabled in its place, label kept, each
    `aria-describedby` one line (role=status, never aria-hidden): "Available
    when your agent finishes its turn", smaller "Until then your agent can
    still change or withdraw it." — one wording true of every kind (no
    kind's verb). Reading stays: Show all, details, a group line's ▸, its ×
    (decide later), "Or tell your agent what to do instead…" (the composer
    queues a message mid-turn as it always did; D335 unchanged). Held, the
    dock tells the page `expanded: false` — the page keeps its composer and
    its Stop; at the turn's end the SAME element comes alive (no new epoch:
    a person who scrolled the held plan keeps their place), takes the
    composer's place, and each component re-arms on its own `hold` change:
    Allow/Apply answer only ARM_MS after they came alive (the pass records
    alive→armed ≥ 600 ms and a trusted click in the first alive frame sends
    nothing). Focus: a held approval takes none; coming alive with focus in
    the page, it goes to the heading (S4). Withdrawn or replaced mid-turn,
    the foot follows xbind's lists: gone, or the replacing plan held in its
    place — never a live frame (recorded per frame).
  - **Only this turn's filings are held.** The reason is that the agent can
    still change what it JUST filed; the workspace agent gets turns of its
    own all the time (xbin's updates, a tile agent's event), and a hold on
    whatever waits made a plan read for a minute go dead and re-arm under
    the person. So the page says which of the ids its running turn filed —
    `turn` in `xbin:agent-waits`, additive (compose(): a card placed at the
    end of the turn that has no end yet, never an earlier card) — and the
    foot holds exactly those while `busy`. An earlier turn's approval while a
    later turn runs is shown live and expanded as it was — not folded to the
    pre-D381 strip: no fold, no hold, Apply stays armed (earlyApproval checks
    it per frame and applies mid-turn). This turn's filings form a group of
    their own (held); an earlier group takes a new call in, marked new, once
    the turn ended. A replacing plan is this turn's (held); the old goes as
    xbind lists. A page that sends no `turn` holds nothing (pre-D381 for a
    page that doesn't know the rule). While ANY turn runs the page keeps its
    composer (`expanded: false`) and "Or tell your agent what to do
    instead…" is not drawn under the approval — the composer is the way to
    say something; it comes back when the approval takes the composer's
    place. The app's view sends `busy` on its docked request only for its
    running turn's filing (vocab doc), and the dock hides its "Or tell…"
    while held; Needs you's line marks that one row.
  - **Never held again once live** (found by a loaded pre-push run: part E's
    earlier plan, Apply not armed mid-turn). The page sent `busy: true,
    turn: [<the earlier plan>]` for ~2 ms at the later turn's start — its
    "running" event painted before the person's message arrived, so
    compose() still saw the earlier turn as the running one — then `turn:
    []`: held, then alive, re-armed for 600 ms. A request is its turn's
    filing only before it is ever alive, so the dock keeps what it has shown
    alive (`restedNow`: listed at rest, or busy but not in `turn`) and never
    holds it again; the page is untrusted anyway, so the rule lives in the
    chrome. No identical re-read re-arms an approval in the foot: the dock
    reads an item again only when xbind's list row of it changes (a new
    element then, by design), and a group keeps each line's arming across
    new arrays.
  - **The card.** "Waiting for your approval" and its needs-you mark stay;
    while the turn that filed it runs (`busy: true` on the card's data, only
    for that turn's filings) it has no "Show it": it would only point at what the foot already
    shows, and for an id the dock's store hadn't listed yet it opened the
    LIVE sheet.
  - **Trust (item 7).** `busy` is the page's word, and xbind keeps no record
    of the workspace agent's turn (its state's "working" counts tile agents;
    a request knows its conversation, not the turn). So the hold is the
    page's power over its own foot only — where it already decides whether
    and when anything shows (ids, draft) — and it only ever delays: footState
    gives `hold` from `busy` and nothing the page sends enables a control
    (`_may`/`_deny`/`_apply`/`_reject` refuse while held, besides the
    disabled attribute). Everything else is xbind's alone and stays live:
    the header's Waiting for you tray (its rows of those ids say "Your agent
    can still change or withdraw this until it finishes its turn." and keep
    Deny, Review…, Allow and their select boxes; Review all walks them), the
    sheet, the plan dialog. A page that says busy forever delays its own
    foot; the tray is the way out. Rejected: holding the tray's rows on the
    page's word (a broken page would lock the person out of their approvals
    on the web), a time bound on the hold (a heuristic that still delays),
    a server-side "held while its turn runs" (not built; reported).
  - **Left as it is** (the chrome can't know the turn): another
    conversation's items (its tray rows and sheets, live), another device,
    and notifications — pushed when the request is filed, Review…/Allow on a
    push as before. A notification's Allow mid-turn is the one way a person
    decides something the agent may still replace; xbind refuses nothing
    there because it knows no turn. **Changed by D383**: the notification of
    a turn's filing now waits for that turn's end (the backend says so,
    xbind's bound covers it).
  - **The app.** The same rule above its message box: the docked card is
    shown expanded while `busy`, Review… disabled under the same two lines
    (`AgentBridge.holdLine/holdSub`, held equal to `HOLD` by
    hack/agent-foot.test.mjs), alive at the turn's end and answering only
    after `AgentChoices.armSeconds` (AgentArming); Not now and "Or tell your
    agent…" stay. Needs you's rows of the loaded conversation
    (`heldHere`, set by the dock from the view's `busy` and `here`) say
    `holdRow` and stay live, as the web's tray.
  - Found on the way: a `<bx-agent-group>` the foot had let go of still drew
    when a decision it awaited ended (its `rearm()`), and its view moved the
    document's kept state (Allow's key and when it changed) under the group
    on screen, whose Allow then never armed — dockGroup hit it once the
    agent's update turns held the group. A disconnected group now draws
    nothing and re-arms nothing.
  - Compat: `xbin:agent-waits` gains `turn` (an older chrome ignores it).
    An older page with this chrome: no `turn`, nothing held — what waits is
    shown live, the composer kept while its turn runs. This page with an
    older chrome: the strip while a turn runs, its Review as before; the
    card lacks "Show it" only while the turn that filed it runs. An older
    app with this view: its quiet line, now only for the running turn's
    filing (the node is unchanged).
- **D382 — A seal ends a decrypted view that is still in use, after a short grace; a view is never forgotten while it is mounted** (2026-12-19).
  Found by a test that failed once ("device or resource busy" removing a
  test's directory): `resenc.Manager.UnmountAll`, the last step of a vault
  seal, asked for a plain unmount of each view and, when one was refused
  as busy, dropped it from its table all the same and said nothing. The
  seal answered `{"sealed": true}`; the view stayed mounted, decrypted and
  readable, its gocryptfs holding the volume's key, known to nothing until
  xbind exited.
  - **A seal means locked.** A view something still has open — a backup
    or a download reading it, a process inside it — is detached (a lazy
    unmount: no path reaches it any more) and its gocryptfs is ended:
    asked to go, given the 5 s an idle one already gets, then killed
    (`endView`, `endDaemons`). What was reading it gets an error. A seal is
    the person's word that the data is locked now; a reader's convenience
    does not outrank it.
  - **Never silent.** `UnmountAll` returns what it could not end and keeps
    such a view as its own, so the next seal or the stop tries again;
    `SealResources` logs it; `POST /vault-seal` answers it as
    `resourcesError` beside `homesError` (D254), and `bx vault seal` exits
    non-zero on it. `Close` (xbind stopping) logs a view that stays.
  - **What did not change.** The unmounts that already kept a busy view
    and removed nothing — a reset, a removal, a restore, an idle sweep, a
    tile's wipe — wait as before: they are not a lock, and ending a
    reader for them would lose its work for nothing.
  - Rejected: refusing the seal while a view is busy (a lock that a slow
    download can hold off is no lock; and the barrier is sealed first, so
    the answer would be half true); ending the gocryptfs at once (an idle
    one is given the grace to flush; a busy one gets no less); a seal that
    waits for every reader (unbounded).
  - Known cost: a seal with several busy views waits the grace for each
    in turn. Not established: what held the volume in the run that found
    this (nothing in that test opens it; the fix does not depend on it).
- **D383 — The phone's notification of what the agent files mid-turn waits for the turn's end** (2026-12-20).
  The owner, told that after D381 the app still got its push 3 s after a
  request or a plan was filed — "Approval needed" with Deny and Review…
  (Allow once where the person turned it on), "A plan to review" with
  Reject and Review… — so a push could decide something the agent may
  still change or withdraw before its turn ends: "iOS mid turn - should
  wait till end turn". D381 had left notifications as they were (xbind
  knows no turn).
  - **The mark.** xbind still keeps no record of turns; the backend runs
    them. A filing — `POST /delegate/requests`, `/delegate/changesets`,
    `/delegate/plans` (not a dry run) — with `?announce=turn` is listed at
    once exactly as any other (the person's lists, the dock's held
    approval, Needs you, the counts, its inbox row at the usual 3 s) and
    carries `announceBy` (filing + 10 min, persisted on the request or the
    set); its push is held — owed, its row written (delegatepush.go
    `dpushDeliver`). A query, not a body field: xbind reads bodies strictly
    (`DisallowUnknownFields`), so a body field would be a 400 on an older
    xbind — not "ignored" as the request assumed; an unknown query is
    ignored. Ignored without an agent session (the gate refuses a delegate
    act without one anyway); another value is a 400.
  - **The announcement.** `POST /delegate/announce {requests?,
    changesets?}` (1–64 ids): each named id that is the caller's own has
    its mark cleared and its push follows as at filing — the 3 s grace,
    then only if it still waits; every rule of delegatepush.go as before
    (the inbox's cap and quiet hours: the owed push keeps the row's push
    decision; the budget; the actions; the badge counts read at sending).
    Withdrawn, replaced or decided while held: the hold goes with the
    thing (`dpushClear`), nothing is ever pushed — a replacement's survivor
    is announced, the replaced one never.
  - **Who may announce.** Only the agent session that filed it: the same
    holder (as `DELETE /delegate/requests/<id>`'s `agentsOwn`) AND the
    same handle (`Request.Session` / `ChangeSet.Session` ==
    `X-XBin-Agent-Session`; 403 without a handle). Any other id — never
    filed, another person's, agent's, conversation's — is `unknown`, one
    answer for all, nothing done. The class is DelegateAct (counted,
    logged; dry run: its gate verdict is everything, delegateDryWhole), the
    person's own credentials 403 (agent-only caller). It only brings a
    push forward: nothing it does suppresses one that is due, decides,
    withdraws or grants, or changes who may approve.
  - **The bound: 10 minutes** (`delegation.AnnounceBound`). A tool may run
    2 minutes (the engine's default tool timeout), a research sub-agent
    several, and a turn up to 96 steps: a turn that keeps working after it
    filed is announced at its end well inside 10 minutes in practice;
    and a backend that stopped without a word — crashed, or the turn
    never ends — keeps an approval from the phone for at most 10 minutes,
    which is the cost of today's mid-turn decision avoided. xbind also
    announces at once when the person's agent may not act (`decideRefusal`
    on a `state` event: paused, held, switched off) — its turn is over and
    the gate refuses it the announcement. The bound is a timer in memory
    plus the persisted `announceBy`: after an xbind restart the first read
    of a held one (the person's list, the agent's poll of the request)
    re-arms it, or announces it when the time passed — no walk at boot.
    Tests drive the clock (`delegatePushes.clock`/`afterFn`).
  - **The backend.** A filing made by a tool call of a running turn
    (`toolCallOf(ctx) != ""`) carries the mark (`wsFilingPath`, in
    `wsHTTP.Ask` — every request kind — and `propose` — plans and admin
    changes). Its row is marked (`ws_requests.announce`) only when xbind's
    answer carries `announceBy`, so an older xbind leaves nothing to
    announce. Every turn end announces the run's marked rows in one call,
    the ids read inside the transaction that ends it (a filing of the turn
    that starts next is that turn's): `turnEndHooks` (answered, finished,
    an error, the cap, a cancel, an interrupt — a halt cancels the run —, a
    coding agent's end) and `runStatusHooks` on `waiting_input` (parked on
    its person: the page shows the approval live then, D381's `busy`). A
    row is unmarked once xbind answered (or refused the call for good: a
    4xx but 429); one that didn't reach xbind goes at the run's next turn
    end, or from the next backend at its start (`wsAnnounceLeft`, for runs
    at rest). A handoff does not end a turn — the successor carries it on
    (the run stays running, recover pokes it) and its end announces from
    the same rows; a backend that never comes back is the bound's.
  - **Filing paths without a turn — no mark, notified at filing as
    before**: the brief card's Start (ws_routes.go), a brief its person
    edited, asked again (replacing; ws_routes.go), a start confirmed on its
    card that xbind wants approved after all (`wsRefile`), a person's Try
    again (`…/retry`: no new filing), an undo set and an admin's copy of an
    ask (the person's own acts, xbind's filings), what a standing approval
    allows at filing (approved: nothing pushed). xbind's waiting plan lines
    file nothing new.
  - **Compat.** An older backend: no mark, pushed at filing. A newer
    backend, older xbind: the query unread, pushed at filing, no
    `announceBy` — nothing marked, no announcement sent (the route would be
    the gate's "no such route" there). A request written before this has
    no `announceBy`: as before. Never a thing listed that can never be
    pushed.
  - **The app.** Nothing to build: a push for something decided or
    withdrawn meanwhile is simply not sent; Needs you, the dock and the
    counts read xbind's lists (and the inbox row, which keeps its time),
    so they are right from filing on; the extension's badge offset
    (`inboxAdjust`) is not thrown off because the row is there at once and
    the owed push carries the counts as they are when it goes.
  - Rejected: holding the inbox row too (the web's bell and inbox and the
    iOS badge arithmetic read it: a 10-minute lag, and a badge one too
    high); a body field (strict decoding: a 400 on an older xbind);
    announcing at the handoff (the turn goes on in the successor, which
    may still change what it filed); keying "who" on the holder alone (the
    owner's "only the session that filed it").
- **D384 — xbind keeps a tile's use over time, in rollup rings aligned to the clock** (2026-12-20; plans/tile-runtime.md §History).
  internal/tilehist (ring.go, tilehist.go, sample.go, persist.go,
  view.go), internal/runner/hist.go (histSnapshot), the sandbox registry's
  `SetOnAdd`, internal/boot/tileruntime_hist.go, `GET /tiles/runtime`. The
  owner asked for a tile's resource use over 1h, 24h and 30d in the tile
  window, with when it was active and woke up.
  - **What.** Three rings a tile: 10 s × 360 (memory only), 5 min × 288,
    2 h × 360, bucket index = unix / step; a slot holding another index is
    stale. A sample or a count goes to the current bucket of all three at
    once (no cascade: three adds are cheaper than a roll-up timer, and the
    rings agree by construction). A bucket holds cpu (sum, n, max), memory
    (sum, max), processes (max), io and network bytes, requests, errors,
    durations, active milliseconds and wakes. The spans xbind was observing
    are kept (edges.bin), so a bucket it wasn't is null and an observed idle
    one zeros; before this xbind's start the 1h range is null.
  - **Sampling.** One slow tick every 10 s on the wall clock's grid, an
    AfterFunc chain that re-arms only while its source (the runner) says
    something runs, armed again by a backend's start mark or a registry Add.
    The source reads in-memory tables only: each running tile's backends'
    cgroup totals (TileUsage: every deployment's and partition's leaf), its
    other sandboxes' own leaves (a /proc tree without delegation), the
    relays' and splices' counters. Cumulative counters become each
    interval's numbers per source; a counter that went back counts nothing
    that interval rather than a spike. The 2 s demand-driven sampler and
    `GET /runtime` are untouched.
  - **Kept.** `.xbin/hist/<CompKey>.bin` (24h and 30d rings, marks, last
    request) and `.xbin/hist/edges.bin` (the edge table and the observed
    spans): varints with a field mask (only non-zero fields), a CRC-32, a
    version byte; written with `WriteFileAtomicIn` by one timer at most
    every 10 minutes and only for what changed, and at shutdown after the
    backends' stop marks. A file is read the first time it is needed (a
    read of the tile, or its next write, which merges memory's buckets onto
    the file's): never at boot, never by listing the directory — workspaces
    on ceph. Damaged, truncated or of another version: empty, logged once.
    A tile busy in every kept bucket with 200 marks is 36.9 KB. Deleting a
    tile removes its file and edges (TileDeleteHooks.ForgetHistory, after
    its stop); a restore brings none back — the history is xbind's
    observation, not the tile's data.
  - **Supersedes** D215's "nothing is persisted: an hour's chart isn't
    worth a write a minute" for tiles (not for tile sandboxes, whose usage
    stays as D215 has it): a tile's day and month are worth one small write
    in ten minutes. And D323's "in memory, nothing on disk" for the
    runtime's long series: the sandbox counts keep D323's way, a tile's
    history is kept.
  - Rejected: a ticker (ticks while nothing runs); a goroutine per tile; a
    cascade from the fine ring to the coarse (a timer per ring, and a crash
    between loses a bucket); JSON files (three times the size); one file
    for every tile (every write rewrites everyone's); reading the files at
    boot (a walk of `.xbin/hist` on every start); a tile's 1h ring on disk
    (360 writes' worth of churn for a range that matters while one watches).

- **D385 — The proxy counts each call it sends on to a tile's backend, and who made it; egress through another tile is counted too** (2026-12-20; plans/tile-runtime.md §Requests and peers).
  internal/proxy/meter.go (`PeerKey`, `StartCause`, `meter`), proxy.go and
  ingress.go (a line each), internal/tilehist/edges.go, the splicer's
  counters (internal/sandbox/relay/splice_linux.go), `GET
  /tiles/runtime/peers`. The owner asked for requests per second, minute
  or hour, and the top tiles calling a tile and called by it, egress
  binds included.
  - **What.** One request, its status class (5xx = error), its duration
    and the body bytes whose length was declared, into the callee's
    history, after the call (no lock across it, a WebSocket or a stream
    once at its end); one edge from the caller's peer key — the verified
    principal identify writes into X-XBin-From, never a client's header: a
    tile's path (its backend; its page or terminal calling another tile),
    `people` (a person, never which one; a tile's own page and terminal on
    it; a public visitor through ingress), `agents`, `cron`, `bus`,
    `xbind`. A call xbind answers for the backend counts with the status
    it answered; a caller that left is no error. The status rides the
    per-call transport the proxy already allocates: 130 ns and no
    allocation a call (BenchmarkMeter; Store.Request 105 ns).
  - **Edges.** One table of 4,096, the least recently seen dropped for a
    new one; coarse rings per edge (12 × 5 min, 24 × 1 h, 30 × 1 d); a
    list is the ten largest, then "other". Egress: a tile's relay is the
    edge to `internet` (allowed, denied, tx, rx: cumulative per
    generation, deltas a tick); a splice to a provider tile counts bytes
    each way and the client's TCP SYNs on atomics, before each write and
    taken back if it fails, so what is pumped and when is unchanged (UDP
    has no connection at L3: bytes only). A peer the caller can't read is
    `{peer: "", hidden: true}` with its numbers.
  - Rejected: wrapping the ResponseWriter for exact bytes (an allocation a
    call, and the hijack and flush interfaces to keep — `bytes` counts
    declared lengths instead); a per-person breakdown (never recorded);
    the URL path (never recorded: it can hold anything); counting in the
    backend's SDK (a tile could forge it).

- **D386 — A backend's start, stop and wake-up are recorded with their cause** (2026-12-20; plans/tile-runtime.md §History).
  internal/runner/hist.go (`WithStartCause`, `SetStartCauseOf`,
  `histCause`, `histStarted`, `histStopped`, `histCrashed`), hooks of a
  line in runner.go, deployments.go (install, stopState), states.go (the
  reaper, the deploy crash watch, StopAll), deployworker.go,
  partstop.go, partadmit.go; the contexts of changed.go, deploy.go,
  alwayson.go, retry.go, netmux.go.
  - **What.** A start's cause rides the context of the call that takes
    the build: the proxy's request (read from the call's principal only
    when it starts something), cron, bus; the runner's own reload,
    always-on, retry; a provider started for its consumer's network is a
    request by xbind. It is kept beside the state until install makes the
    generation current — a deploy's is deploy, or the context's (an
    admin's restart says manual). A demand start on a deployment with
    nothing running is a wake. A blue/green swap is one start. Stops are
    marked where they are decided: idle (both reapers), crash or oom (both
    crash watches; oom when the leaf's OOM mark is recent), stop (Stop,
    StopAll, a partition's stop), reload and deploy (a generation stopped
    before its successor). The last 200 marks a tile; active time accrues
    from the marks, split at the 10 s grid, and the slow tick reconciles a
    missed mark against the runner's states.
  - **terminal is never set today**: nothing starts a backend when a
    terminal opens (checked: no Ensure caller in internal/term or the
    partition terminals); the cause is in the vocabulary for when one does.
  - Rejected: marking at the process's exit (one place, but it can't tell
    an idle stop from a deploy, and the fake engine's generations have no
    process); a stop mark for each generation a swap replaces (two marks a
    save, and the 200 fill in a morning's work).
- **D387 — A tile's sandboxes and their processes are listed; a workspace admin can end one** (2026-12-20).
  The owner asked the tile window's Runtime view for "a tree of active
  sandboxes/processes (incl terminals) and if user is workspace admin, have
  the ability to kill processes, view of current resources used by each
  process (incl open FDs)" (plans/tile-runtime.md, the build's contract).
  Built: `internal/tileprocs` (the listing, the kill), `GET
  /tiles/runtime/procs`, `POST /tiles/runtime/kill`, `POST
  /tiles/runtime/backend` (boot `tileruntime_procs.go`;
  docs/protocol/runtime.md §A tile's runtime).
  - **What is listed.** Every sandbox registry entry (D112) of the tile:
    each deployment's and each person's partition's backend generations,
    terminals, agent sessions, tile sandboxes. A sandbox's usage is the 2 s
    sampler's, read as `GET /sandboxes` reads it (one helper, `statsOf`, for
    both), its caps the leaf's own files (`cgroup.ReadCaps`), its processes
    its cgroup leaf's members (`ProcsTree`) or, without a leaf, its first
    process's descendants (the scan `stats.go` falls back to), in tree
    order, at most 500. Per process: the pid in the sandbox's own pid
    namespace (its first process's level of `NSpid`) and the host's, the
    parent in the same numbering, comm, state, threads and start time from
    `stat`, resident memory from `status`'s VmRSS (stat's field 24 is a
    per-CPU approximation since Linux 6.2 and read 0 for a live process),
    the command line where allowed, the open descriptors, the uptime, and
    CPU from two readings of utime+stime kept per (reader, tile) for 30 s
    (null on a first; a reading less than a second old is not replaced, so
    a second tab doesn't shorten the span). Nothing samples while nobody
    asks: the listing reads /proc when called, the usage is the
    demand-driven sampler's.
  - **What xbind can read**, by experiment on Linux 7.2.15: a namespace
    sandbox's root is xbind's own uid on the host, so a backend, a
    restricted user's terminal and an agent session are read in full; a
    process under another uid in the sandbox runs under a sub-uid, of
    which `stat`, `status` and `cmdline` are readable, `io` and the fd
    listing are not, and the size `stat()` gives for `/proc/<pid>/fd` is
    the descriptor count (6.2+; xbind trusts it only once its own reads
    more than 0). What can't be read is null — never a guess, a helper in
    the sandbox or an exec.
  - **Who sees what** (the contract's rules). A workspace admin, or a
    person with terminal level on the tile, in their own session; never a
    tile's credential, a delegate (`dNo`) or a system component. A
    non-admin gets the shared backends and what they drive (`mine`: their
    own sessions, their own partition's backend); the rest is counted.
    Another person's session on a partitioned tile keeps its owner and
    loses its name (PD-09). `cmd` only for the shared backends and what the
    caller drives — for admins too: another person's partition's backend
    counts as theirs, not as the tile's shared one, and a tile sandbox as
    its manager tile's.
  - **The kill's guards**, in `tileprocs/kill.go`, in the order checked:
    (1) a workspace admin in their own session — `Principal.IsAdmin` with
    no component, no delegate and no view-as (`AdminPerson`): a tile
    holding `xbin:admin`, an admin's frame or terminal, an admin's
    workspace agent are refused; (2) TERM or KILL; a system component's
    tile refused; xbind's own pid and init refused outright; (3) the
    sandbox must be that tile's, now; (4) the sandbox's first process is
    never signalled: naming it is the sandbox's own stop — a session's end
    (`term.Manager.Kill`, its bookkeeping as the session's close), a tile
    sandbox's stop (state kept), the runner's asked-for stop of a backend
    (`StopAsked`: the state forgets the generation before it ends, so the
    crash watch counts nothing, the retry is dropped, the next request
    starts it again) — and a stale listing's first process (another start
    time) stops nothing; another sandbox's first process (blue/green
    generations share a leaf) is refused; (5) a sandbox without a cgroup
    leaf takes no kill, nor does a VM (the host's side of a VM is the VM
    itself): both answer with the stop on offer; (6) the pid is in the
    sandbox's leaf now and has the listing's start time; (7) a pidfd is
    opened, the leaf and the start time are checked again, the pidfd must
    still name that pid (its fdinfo: the process not reaped, so the pid
    named it throughout the second check), and the signal goes through the
    pidfd; (8) every kill and stop is logged (`slog`: the admin, the tile,
    the sandbox, the pid, its name, the signal) and is one line of the
    tile's backend log (the deployment's, a partition's own, the primary's
    for a session or a tile sandbox, named by its id, never its person).
  - **A backend's stop and restart** (`POST /tiles/runtime/backend`,
    admin): the runner's own `StopAsked` (an idle stop's path: no crash,
    no retry, started again on its next request) or `Restart` (a new
    generation of the deployment's current code, the breaker cleared); a
    person's partition takes the stop only (`StopPartition`), and starts
    again on its next request.
  - **VMs: not listed yet.** The guest agent (xbin-vmagent) ships with
    xbind and boots as the initramfs, so no base image would change — but
    xbind holds no channel to a backend's or a terminal's guest: the shim
    (`bx __vm-host`, the sandbox's first process) owns the vsock control
    connection and talks to xbind by signals and stdio alone. A listing
    needs an agent op and a new xbind-to-shim channel (a resident tile
    sandbox's agent xbind does reach); until then a VM's row lists its
    host side and says `procsNote`.
  - Rejected: a helper run inside the sandbox to read what xbind can't
    (code execution in a tile's sandbox for a read, and its answer is the
    sandbox's word); killing by pid alone (a pid the kernel reused would
    be signalled — the start time and the pidfd close that); signalling a
    first process (the sandbox's end would be counted as a crash and trip
    the breaker); letting tile managers or people with terminal level kill
    (a terminal-level person reaches only their own sessions, which they
    can end themselves, and a manager's word over a backend is the
    deployments plane's); a cgroup-wide kill for a leafless sandbox (an
    admin's terminal without a leaf shares xbind's cgroup); reading stat's
    rss (approximate).
- **D388 — The tile window's Runtime tool: a process manager for one tile** (2026-12-20).
  The owner: "Tile Terminal/ide should have a section on tile resources,
  runtime, with charts of tile resource use (over time, 1h/24h/30d),
  including when tile is active, wakeups, chart of requests per
  second/minute/hour (togglable, default to whichever is closest to ~10
  per X on avg), allow setting resource limits like in admin UI when the
  user is permitted to do so, additionally should have a tree of active
  sandboxes/processes (incl terminals) and if user is workspace admin,
  have the ability to kill processes, view of current resources used by
  each process (incl open FDs), list of top tiles that are making requests
  to the tile (incl egress binds) and top tiles this tile is making
  requests to - just a mega-sophisticated process manager for the tile."
  `plans/tile-runtime.md` §The Runtime tool is the contract.
  - **What.** A tool in the tile window's strip, **Runtime** (a new glyph,
    `gauge`, drawn on the icon set's grid: an octagon's top half and a
    needle at 45°), right above Logs — both are about the running backend.
    It opens an editor tab, `runtime`, as Deployments and Scheduled do: one
    a window (the tool again shows it where it is), never saved in the
    pref's tabs, `open('runtime')` too. The tab is
    `<bx-tile-runtime tile>` (`web/bx-tile-runtime.js`, loaded with the
    tab's first render; its arithmetic `tile-runtime-model.js` and words
    `tile-runtime-words.js` pure and node-tested, its process table
    `tile-runtime-procs.js`, its styles `tile-runtime-css.js`). Top to
    bottom, no cards in cards: a bar (the range as a three-way control;
    the state now as separate facts — running or stopped since, restarts,
    last request, the wake-ups in range, since when xbind kept it; the
    requests unit), the charts in one `<bx-chart>` group
    (`runtime:<tile>`: one cursor, each heading its values at that time),
    the processes, the peers, `<bx-limits view="section">` unchanged.
  - **The charts.** CPU (avg area, max line, the limit as the ceiling),
    Memory (the same), Requests (ok = req − err and errors stacked, in the
    unit), Duration (durMs / req — `null` where a bucket had no request,
    never a zero that reads as fast), I/O and Network (bytes a bucket as
    bytes a second), Processes (max, the pids limit). One unit a chart:
    the duration is its own chart, never a second axis. Every chart gets
    the active band (active seconds / step) and the marks, each worded by
    its cause — "woke by a request from CRM" (the peers' name for a tile
    where they know it), "stopped: idle", "restarted by a deploy". A
    series missing from the answer leaves its chart out; a chart is never
    drawn empty. Two columns from 900 px of the tab's own width (a
    container query: a pane is as wide as it is), one at 96 px under
    640 px.
  - **The unit.** The person's pick, else `nearestTenUnit` of the average
    requests a second over the buckets xbind saw (a `null` bucket is in
    neither sum). Preselected again when the range changes, until picked.
    The range and the unit picked are the window pref's `runtime:
    {range?, unit?}` beside its `ide` (no new pref key, no new request; an
    older shell ignores the field; each value read back only when this
    frame knows it). The pref goes with the window's: a window closed with
    no tab left forgets it.
  - **The processes.** One table (Name, PID, Cores, Memory, Threads, FDs,
    Uptime): a sandbox row (kind glyph, its name or — withheld — whose it
    is, "another person's terminal"; its deployment, partition, owner,
    isolation and process count as facts; cores, memory with a 2 px bar
    against its limit, uptime), its processes under it by `ppid`, a
    sandbox under its `parent`. A command line in mono, cut with the whole
    in its title; a name alone where the command is withheld; `null` an
    em dash. Sandboxes fold, the fold kept across refreshes. Narrow:
    threads and uptime go, a backend's acts are their glyphs.
  - **Acts.** Only with `canKill` (an admin) is any act in the DOM. End
    sends TERM; once sent the row says so and offers Kill (KILL); Shift
    (or Alt) with End asks Kill at once. Restart and Stop on a backend
    row. Each asks in a row under the one it is for, the confirm button
    focused (Enter confirms, Escape cancels, the keyboard back on the
    row's button), says what it will do ("End node (pid 412)? It gets TERM
    and may save its work."), posts exactly the route's body, shows a
    refusal's own words in that row and reads the list again. A
    sandbox's first process (the listing's `first: true`; the tree's one
    root for a listing without the mark) offers no act: the contract's
    step 4 makes its end the sandbox's stop, which a backend's Stop is.
    As built (the integration round): a kill names the listing's
    `hostPid` (its `pid` where it gave none); a refusal that offers
    `stop: {sandbox, pid, start}` (no cgroup leaf of its own, a VM) is
    asked in the same row — "End shell instead? The terminal's session
    ends, and every process in it." — and posts exactly that; an answer
    of `action: "stop"` marks no process as signalled; a person's
    partition of a backend offers Stop alone; a VM's `procsNote` is the
    server's sentence, as given.
  - **The peers.** "Calls this tile" and "This tile calls" side by side
    from 760 px, stacked below: the tile's icon and name, or People,
    Agents, Cron, Bus, Internet, xbind, All others, "a tile you can't
    see"; `egress` as a tag, its connections and denied counted where an
    API edge has requests and errors; errors only when there are some, in
    the danger tone; bytes; last seen (on xbind's clock: the history's
    `now`, never the browser's); a bar over the list's largest.
  - **Refreshing.** Only while the element is on screen (an
    IntersectionObserver) and the document visible: the history every
    10 s, 1 min or 5 min by range, the processes every 3 s while their
    table is in view, the peers every 30 s; no timer otherwise, and
    what fell due meanwhile is read when it is seen again. A part keeps
    what it had until the answer comes; an answer for a range no longer
    shown is dropped; the charts are the same elements throughout (their
    properties change), so the cursor, the scroll and an open question
    stay.
  - **Failures.** A 403 on the history is one line — "Only people who can
    open this tile's terminal see its runtime." — and nothing else is
    asked or drawn. Any other failure is a line in its part ("The peers
    didn't load: <xbind's words>.") with Retry; the other parts stay.
    Before a part's first answer, its grey shape.
  - **Who sees the tool.** The window doesn't know the person's level on
    the tile (no listing it reads carries it), so the tool is in every
    window's strip and the tab's 403 line explains — rather than the
    contract's "the GET's 403 hides the tool", which would make a tool
    vanish after a click. The routes judge every read and act.
  - Rejected: **a separate window** (a second window per tile to place
    and keep, apart from the terminal and code it is read beside — the
    IDE's panes already split it beside a shell or the logs); **a tab per
    part** (charts, processes, peers each a tab: the cursor's point is
    seeing a wake-up beside the CPU, the requests and the peer that caused
    it at once; three tabs to open, three to lay out); **putting it in the
    admin tile only** (the owner asked for it in the tile's own window, and
    for the people who can open its terminal, not only admins; the admin
    tile keeps the workspace-wide view).
- **D389 — One chart component for time series; its cursor is shared by the charts of a view** (2026-12-20).
  The owner: "would be nice if charts in both the tile resource monitor
  and in admin panel had on-hover tooltip + synced cursor showing usage at
  the highlighted point across all charts". Every chart but the admin
  tile's active-sandboxes one was a bare SVG polyline, each drawn its own
  way; the Runtime view (D388) needs a dozen more.
  - **What.** `/vendor/bx-chart.js`, `<bx-chart>` — a module tiles may
    import ([frontend-kit.md](../docs/frontend-kit.md) §Charts; its URL is
    frozen from here): `series` (line, area, bars; `stack`; `tone` 0–5;
    a number or `null` a bucket), `t0`, `step`, `marks`, `bands`,
    `ceiling`, `group`, `heading`, as `plans/tile-runtime.md` §The chart
    has them, plus `compact` (an attribute: a sparkline for a table cell,
    the heading line and the plot only) and a read-only `cursor`. Exports
    `formatValue(unit, v)`, `UNITS`, `formatTime(t, step, withDay)` (the
    charts' clock, for the words a page prints beside one), and the Runtime view's two helpers,
    `nearestTenUnit(avgPerSecond)` (the rate unit whose average is nearest
    10 on a log scale, a tie to the finer) and `rescale(values, step,
    unit)`. Its arithmetic is `web/bx-chart-model.js` (pure, node-tested;
    not a tile module).
  - **The cursor** is a module-level registry keyed by group (on
    `globalThis`, so two copies of the module share it), never a DOM
    query: the charts of a view live in different shadow roots. The person
    moves over one chart (pointer, touch drag, ← → Home End, Escape); the
    group's cursor is that chart's bucket; every chart of the group draws
    its own bucket holding the middle of that one — so charts of other
    `t0` or `step` line up by time, and one whose range doesn't reach it
    draws none and says "—". Each heading says its own values; only the
    chart moved over shows a tooltip (inside its box) and speaks
    (`aria-live`, throttled to 0.8 s). `bx-chart-cursor` (bubbles,
    composed, `{group, t}`) tells a page.
  - **Drawing.** One `<svg>` at the box's pixel width (a shared
    ResizeObserver), one path a series whatever the bucket count; a run of
    values between gaps is one subpath and a lone value is drawn across its
    slot. Points sit in the middle of their bucket's slot so lines, areas
    and bars line up. The y axis: 0, the half and a nice top (1, 1.5, 2, 3,
    4, 5, 6, 8 a power of ten — of the unit's tier for bytes — so the half
    is round; a count is never split in halves; two lines under 72 px). A
    ceiling shares the scale only within four times the largest value,
    else it is said, not drawn: a 2 GB limit over 50 MB of use would
    flatten the data. The time axis: local round times that fit with room,
    HH:MM up to two days (a midnight says its day), the day and month
    beyond, a week's ticks on Mondays. Bars get a pixel of air from 4 px a
    bucket; narrower, bars side by side alias into stripes (an hour's 360
    buckets on a phone), so each run of a series is one stepped area — the
    same shape the bars have at 1,600 px; a stacked segment starts a pixel
    above the one under it; a non-zero bar is at least a pixel high. The
    tooltip keeps clear of the chart's own labels (the other side of the
    line, else under the label), and where no place is clear the labels it
    covers step aside while it is there: nothing is half covered. The y
    values and the ceiling's words have a backing of the panel's colour,
    so they read over a filled mark. Nothing moves when the cursor comes and goes:
    each heading value is as wide as the widest it will say, the tooltip
    floats.
  - **Theme.** Tokens only, with Night's fallbacks: the tones are the
    terminal palette's normal six in the admin tile's order (blue,
    magenta, cyan, green, yellow, red), no new token. Checked against the
    dataviz palette rules: tones 0 and 1 — what most charts use — pass the
    colour-blind separation in both themes; the later pairs don't
    (cyan↔green, yellow↔red), which is why a series is always its label
    beside a key in its tone, in the heading and the tooltip, never colour
    alone. Text never wears a tone.
  - **The admin tile's charts.** Runtime → resources (the active
    sandboxes, the four workspace totals, every tile's four cells and its
    opened row) is one group, runtime → sandboxes (the active sandboxes)
    another. xbind's samples are points with a time, not buckets: every
    tile's series is bucketed onto one grid of 2-second buckets from the
    oldest sample of the snapshot (`tabs/chart-model.js`), so a tile that
    started later is empty (null) before its first sample and a cursor is
    one time on every row; a sampler's jitter that puts two samples in one
    bucket moves the earlier back a bucket, never leaving a false gap. The
    cells are `compact` charts whose value line replaces the number above
    the old sparkline. The active chart's heading line is its readout (the
    three numbers at the cursor, the latest at rest) and its tooltip the
    time: the old readout line under it would have said the numbers a third
    time, beside the figures and the heading, and the clock a second time
    in another format, so it is gone; the total stays with the figures,
    which say "now" (a total series would draw a line over the stack's
    top). One clock: the times printed beside a chart (the peak's, "since
    …") are the module's `formatTime`, its axis' and tooltip's. The tile imports the module guarded
    (`tabs/charts.js`): on an xbind without it every view keeps the drawing
    from before, kept verbatim and marked FALLBACK.
  - Rejected: a vendored chart library (every one worth having is built,
    and would be a frozen dependency a tile inherits forever, for
    features none of these charts use); canvas (the axis text, the
    tooltip and the readout would be pixels: no theme type, no
    accessibility, a repaint per theme change); a tooltip on every chart
    of the group at once (a dozen boxes covering the data — the headings
    already say each chart's values, the tooltip belongs to the chart the
    person is looking at); an element per point (thousands of nodes a
    chart).

- **D390 — On a phone, the way back to a screen is the chevron alone; the tile's name keeps the bar's middle** (2026-12-21; amends D125's panel bar).
  D125 drew a panel's way back as "‹ the screen's name on a tile". The
  complete iOS UI suite found a phone's bar without the tile's name and
  plate (D369) at all: the counter, opened from a screen named "E2E
  screen", had the switcher, "‹ E2E screen", More and the agent's button
  around it, and iOS dropped the principal item — no tile-bar-title in the
  bar's tree. A person opening a tile from a screen with a long name saw
  the same; a screen's ▦ Home leaves room, so it showed only one level in.
  - **What.** On a compact width the level-2 back button is the chevron
    alone, as iOS collapses a back title; the screen's name stays its
    accessibility label (VoiceOver says where back goes), and its
    identifier (panel-back) is unchanged. A regular width keeps "‹ the
    screen's name". #74's rule stands: the tile's own bar title only where
    a split's columns don't carry theirs (D369).
  - Not chosen: shortening the tile's title (its name is what the panel is,
    and the plate beside it was already its narrowest form); hiding More or
    folding the agent's button (D233 keeps the agent's button in every
    bar, and More holds the tile's own actions); truncating the back title
    to a width (a guess that a longer tile name or a larger text size
    defeats).

- **D391 — A notification has a trail its person can read: pushed, not pushed and why, taken back** (2026-12-21; contract: plans/push-diagnostics.md).
  The owner's agent notified him, the row was in his inbox, his iPhone
  stayed silent, and nothing said why ("Let's build some more debug infra
  around notifications, especially for the ios app"). A notification can be
  dropped at twenty points, all silent, and the tools said "Sent" at each.
  xbind now keeps, per notification, what became of its push — a state, one
  code of eleven, its own sentence, the registrations it was handed to and
  accepted for, and whether the alert was taken back — on the person's own
  row, in a per-person log of 200, and on each registration (last try, last
  result). `GET /push/status` is the person's view; `POST /push/test` waits
  for each phone's answer. Kept: no admin route into a person's rows (an
  admin sees registrations and errors); a sender learns nothing new (a tile
  is never told whether a person has a phone) — the tools' sentence becomes
  "Listed in NAME's notifications", which is true; the trail holds no title
  and no body.
  Rejected: telling the agent "not pushed" (a tile learning a person's
  devices); an admin's view of everyone's rows; a write per notification
  (the log rides the push state's file, at most once in 30 s).

- **D392 — The relay passes on Apple's reason for a refusal** (2026-12-21).
  `apns_refused` and the relay's 502 carry `reason` and `apnsStatus`, and
  the relay logs it with the handle's first 8 characters: it logged nothing
  for a 400 from Apple, so a wrong topic or environment looked like
  silence. Nothing of an envelope is logged, as before (D94).

- **D393 — Phone notifications have a place on the web and in `bx`** (2026-12-21).
  Push is off until an admin opts in (D94), and the only way was an API
  call nobody knew of. xbind's own `/xbin/devices` page gains Phone
  notifications: the status, an admin's Turn on / Turn off, a person's
  phones with each one's last result, a test with each phone's answer, and
  their log; the inbox says a row's trail when it is not the expected one;
  `bx push status|on|off|test|log`. On xbind's own page, not in the admin
  tile: a scaffold copy reaches an existing workspace only by an update.

- **D394 — The app has notification diagnostics, and no registration fails silently** (2026-12-21).
  Settings shows the first thing that is wrong (not allowed on this
  iPhone, no token from Apple, not registered at the relay or with the
  workspace, off for the workspace) with the way to fix it, a test that
  reports each phone's answer, and a Diagnostics screen: this iPhone's
  state, the last 50 pushes the app handled and what became of each, the
  workspace's own record, Register again, Copy diagnostics. The record of
  what was received is shared with the notification service extension
  through the keychain group the two already share (no app group exists,
  and no entitlement is added for this) — kept, unlike the tunnel's log
  (D211), because the extension is another process and the record holds no
  address and no content.

- **D395 — The app's mark says what it is doing; a refresh has steps, deadlines and one flight** (2026-12-21; amends D213's "layers above don't care" for words, and D348's one "Refreshing" mark).
  The owner: "sometimes I have 'Refreshing' spinner but that doesn't say
  what is happening actually, would be better as 'connecting/loading xyz'".
  The mark covered one refresh of about eight request stages with no time
  limit and swallowed errors; the tunnel's state showed only in Settings.
  The mark now reads Connecting, Signing in, Loading tiles, Loading the
  rest, with seconds after five, and a failure says what failed, why (the
  transport's own words) and when it tries again; Offline is only a phone
  without a network; the mark opens Connection, which every workspace has.
  A refresh is single, stepped and bounded, a failed one runs again when
  the transport comes back, and a tunnel request that cannot open its
  stream in 10 s fails over. D213 stays for behaviour (nothing above the
  transport branches on tunnel or internet); the words may say what the
  transport does, because he asked to be told. In the bar the title comes
  first and the mark gives way to it, but never to nothing: it keeps its
  working line or its glyph, and on Home a working step keeps its word
  (the title is cut in the middle meanwhile); a failure's reason is
  Home's row's and Connection's, not the bar's (`plans/push-diagnostics.md`).

- **D396 — Push is turned on where its being off is said; its home is the admin console's "xbin app" tab** (2026-12-22; extends D393).
  The owner, on his own workspace: "I saw 'Push notifications are off on
  this workspace: an admin turns them on, and registrations wait until
  then.' in devices, in ws settings, especially in Notifications tab that
  should be more visible. In admin tile in 'xbin app' and also seemingly
  nowhere else - there's no enable push notifications setting it seems".
  Push was off there, and that was why his iPhone stayed silent: it is
  opt-in, and until D393 only an API call turned it on. D393 put the switch
  on `/xbin/devices`, in `bx` and in the app, none of them a place he
  looked, and left the sentence he quoted as a dead end. Now every place
  that says push is off to someone who can turn it on carries Turn on, one
  click, no confirmation: Settings › Notifications (xbind's row, always
  shown, a warning while off, Send a test notification while on), Settings
  › Devices (the line at the top, in xbind's words), and a banner for
  admins while push is off and a phone is registered. The setting's home is
  the admin console's "xbin app" tab, where he looked first: the switch,
  the relay, the key's check, registrations, counts and the last errors.
  Turn off stays in that home and on `/xbin/devices`; a person's
  preferences tab does not switch the workspace off. Push stays opt-in:
  turning it on registers the workspace with a relay outside it, which is
  an admin's act and not a default. The banner tells admins only that a
  registration exists, which `GET /push/config` already tells them, and
  its words carry no number and no name so that a dismissal holds. The
  Notifications row and the banner's words are xbind's and arrive with the
  upgrade; the Devices line, the banner's button and the admin card are a
  workspace's own files and arrive with `bx builtin update`
  (`plans/push-diagnostics.md`).

- **D397 — A window takes the whole canvas, its title bar the switcher** (2026-12-22).
  Maximize on every window, minimize on what floats; a state of the browser
  tab, never of the layout, so a shared screen moves for nobody else. The
  frame stays where it is in the DOM: a tile never reloads for it. The
  switcher replaces the name instead of adding a strip: no height is spent.
- **D398 — The images an agent read are shown, and only what it saw is called that** (2026-12-22).
  A thumbnail on the read's line, a preview, a large view, and Recent media
  beside Diagnose, sub-agents included where they are told apart. The bytes
  were already on the wire for Claude Code and OpenCode and were dropped when
  the card was drawn. Where an adapter reports a path only, the file as it is
  now is offered under those words. No new storage in this step.
- **D399 — A small value is laid out pretty where it is** (2026-12-22; extends D364).
  At most 4096 bytes and 16 lines, in an opened call, Raw beside it.
  Rejected: opening small calls by themselves (a 28 px line would become up
  to 350 px).
- **D400 — Panes have a shade of their own and a soft gradient; the warning colour only waits for you** (2026-12-22; amends D184's no-gradient rule for workspace chrome).
  Night's idle title bar, settings navigation and menus were the colour of
  what they sat on (1.00:1). The shade separates, the gradient is the depth
  the owner asked for; the values are his, set on a live mock-up. The rest of
  the audit's findings with it. All four: `plans/canvas-media-visual.md`.
- **D401 — A published port that does not open is tried until it does; the newest workspace edit wins over a scan** (2026-12-23).
  Found by a harness pass that failed once in five full runs. A port whose
  tile port changed is closed and opened again, and a program being started
  at that moment still holds the closed listener between its fork and its
  exec: the bind failed, was kept as an error nobody was told, and was tried
  again only at the next change. Two orderings came out of the search: a scan
  that read `xbin.json` before a `MutateWorkspace` put the older manifest back
  in effect (the next write then lost the edit), and the port relay could
  apply an older set after a newer one. Rejected: keeping the listener when
  only the tile port changes, which leaves a port another program holds for a
  moment as dead as before.
- **D402 — The mark hangs under the bar's title and moves nothing; "Signing in" begins at the workspace's answer** (2026-12-23; amends D395's bar and its step words).
  The owner's app stood at "Signing in", then "request timed out", with no
  way to tell the tunnel from the key, and the header slid about all the
  while. (1) The working line was a SwiftUI `withAnimation(… repeatForever)`
  started as it appeared: it took the bar's layout along, so the icon slid
  and the name faded for as long as a step lasted. The UI tests freeze the
  marks and saw nothing. Core Animation moves the line now, a lint refuses
  the form, and one test looks at the header with the line moving. (2) The
  mark stood beside the title, so each word and each digit moved the title.
  It is under it: the title keeps its width and its place with any mark, and
  D395's order of giving way is gone with the need for it. (3) A sign-in
  counted as begun before the way there was up (the live-updates socket
  starts one at launch), so a tunnel that could not connect read "Signing
  in". It reads Connecting until the workspace has answered the challenge.
  (4) A sign-in's two requests have 15 s each, not URLSession's 60 s idle
  timeout, and say which was not answered; an unanswered one, and a change
  of network, has the tunnel probe the connection it holds. The challenge is
  asked for once more; the signature never is, as its nonce is spent and a
  second would read as a refused key.
- **D403 — A handler iOS calls on its own queue is written outside the main actor** (2026-12-23).
  Twelve TestFlight reports since 2026-11-18, one crash: the background
  refresh's handler was a closure in a main-actor method, so main-actor by
  inheritance, and Swift 6 ends the app when BackgroundTasks enters it on
  another queue. No background refresh had ever run. The method is
  `nonisolated` now and hops to the main actor itself. It also answers iOS's
  expiry: a tunnel that can't connect takes longer than a refresh is given.
- **D404 — A silent n0 relay is looked past, on n0's other relays** (2026-12-23; amends D204 §3 "exactly the ticket's relay").
  A ticket names one relay and is renewed only over the tunnel. On n0's
  public relays the workspace's sidecar picks its home relay and may move,
  so a phone away during a move dialed a relay where nobody answers, for
  good. Reproduced on n0's relays: a ticket with a relay the endpoint isn't
  at gives iroh's `timed out` after 30 s, the owner's report word for word
  (his phone's ticket itself was not seen). The app dials the ticket's relay
  alone for 2 s, then the other three too, on the same endpoint; the first
  connection is kept, late ones are closed, and the ticket is renewed as
  after any connect. n0 learns no more than it does: both ends are its
  clients already. A custom relay, or a ticket with a token, is never tried
  elsewhere. Rejected: n0's DNS lookup from the phone (a third party told of
  every connect, and a stale record has the same fault); all relays in the
  ticket (a denser QR code, and phones already paired keep the old one); all
  four at once every time (four connections for each return to the app).
- **D405 — The sidebar is sections, tabbed by default and split at will; closing a tab keeps the screen** (2026-12-23; replaces D348's group at the top and D24's owner filter).
  The owner asked for an IDE's sections, each as an organised tree with an
  alphabetical view beside it, then, seeing them stacked, for tabs with icons
  by default and a split view for who wants it: one list has the whole height,
  and a pane pulled out (side.sec.<key>.split) keeps its header in view and
  its own scroll. The filter looks in all three, whichever is shown. They share one list of personal folders,
  shown by what they hold, since the app files its screens in the same list.
  What holds rows, a folder or an owner's group, is a line drawn around them
  with its name set into it (the owner's pick of five; it shows where a folder
  ends, and lights up with anything inside it), without a fold glyph, a folder
  icon or a count. A folder's own emoji stays. Rejected: a warm colour for
  folders (tried, "not amazing"), names up the side as spines, terminal paths,
  a pixel for each tile, a woven edge. Rows that aren't open have a colour of
  the sidebar's own, brighter than --bx-muted, which is too grey there.
  A–Z is a state of a section and lists filed rows too: it answers "where is
  it", which a tree cannot. Now that every screen has a row, closing a tab no
  longer deletes it (it did unless the screen was in a folder); an untouched
  new screen still goes, so closed experiments don't pile up. The admin's
  status block is one line until opened: it took a quarter of the height.
  Rejected: an activity bar down the side (28 px of every list's width for
  three icons without words); counting a folder's rows across sections.
- **D406 — Mobile screens are tabs; which are open is the layout's `side.mobileTabs`** (2026-12-23; amends D348).
  In the strip among the web screens, in one order, the one in front a
  history entry. The layout's `active` stays the web screen behind it, as an
  older shell and the app read that key; `side` is kept whole by every shell.
- **D407 — A card's tile is worked on beside the phone, in the tile's own window** (2026-12-23).
  `<bx-frame docked>`: the same window without its page, so sessions, agents,
  files and rights are what they are everywhere, and xbind's editor has it on
  `/xbin/mobile` too. It leaves the tile's own window's place and open state
  alone. Rejected: a terminal alone (no agent tabs, files or logs); the
  floating window over the editor (it covers the card being worked on).
- **D408 — Only the workspace open in front asks for Face ID or Touch ID, one prompt at a time, and a refused one isn't repeated** (2026-12-23).
  The owner, on v0.3.105: Touch ID "looping between two workspaces", wanting
  one request at a time and only for the open one. Any request can start a
  device sign-in, 38 paths of them, most for every workspace; two prompts at
  once cancel each other, and iOS says "active" when a prompt goes away,
  which the app took for coming to the front and started all of it again.
  D404 brought it out: the second workspace could be reached now, so it asked
  too. The rule is in one place, `SignInGate` (XbinCore, unit-tested), which
  each workspace's sign-in passes: open and unlocked, not turned down since
  the person last did something, and in its turn. "Active" counts as coming to
  the front only from the background. The app's lock takes a turn too.
  In two windows only the one in use is "open"; the other signs in when it is
  touched. Two reasons for needless prompts went with it: the idle end of a
  session was taken from the sign-in and never moved (12 hours, however much
  it was used), and a Keychain read behind a locked screen was remembered as
  "no session" (D403 made background starts common). Rejected: leaving the
  paths as they are and adding a check to each (one was always missed: D275
  fixed this for a removed device alone); reusing one LAContext for all
  workspaces (one touch would open keys the person didn't mean).
- **D409 — xbin Agent has sub-agents of its own in every mode** (2026-12-23; amends D342 and D345).
  The owner saw the tile agent say that it has none: D345 gave it only the
  door's `agent_spawn`, for other coding agents, off by default. The engine's
  own sub-agents run in the same process and sandbox, on the workspace's
  models, so they need no switch. A tile agent's turn is over when its children
  are; the workspace agent's look and never act. Contracts:
  `plans/agent-fanout.md`.
- **D410 — A fork is a sub-agent that starts with the whole conversation, rendered as its parent** (2026-12-23).
  Our wires cache by prefix alone, and the tool list and system prompt depend
  on a run's depth and parent, so a fork is rendered with its parent's place and
  held to its own. Rejected: the usual child with the history pasted in (nothing
  cached, the history as one message).
- **D411 — A workflow is a script the model writes, run as a run of its own** (2026-12-23).
  JavaScript in the REPL's VM, with `agent()`, `parallel()`, `pipeline()`; its
  calls are journaled and the script runs again from its top after a restart.
  Rejected: a graph in JSON (loops and what depends on an answer don't fit), a
  tool for each step (that is `after:`), a script in the sandbox (it would hold
  a credential, and dies with it).
- **D412 The workspace agent has one head: one row, one menu, no Pause.** The
  chrome's parts lie over the top edge of the agent's frame and the page keeps
  clear of them (`xbin:agent-chrome {left, right}`), so that xbin's controls
  and the page's share a row while the frame still can't draw on xbin's. One ⋯,
  the chrome's, holds both sides' items; Diagnose is there and nowhere else.
  What waits for a decision is called Approvals and shares its panel with the
  standing ones. Pause is no longer offered: Stop ends a turn and what it
  started; an agent that is paused (from before, or by the API) can be resumed.
  Rejected: the chrome drawing the page's words (a session's name is model
  text), the page drawing the approvals count (it could lie), a head that hides
  while one scrolls.
- **D413 The agent template's settings are the whole agent's, in a dialog;
  what is one conversation's is beside it.** Memory and Files moved out of the
  settings into This conversation, a panel at the transcript's edge. Settings
  save as they are changed. In the head a button says what it does (Share, not
  Private), a state shows only when there is one, and the model is the
  composer's alone. Rejected: a settings page with a back button (it reads as
  another place), a Save for each page (a closed dialog loses edits).
- **D414 An agent's UI explains nothing in the open.** Labels, values, states,
  errors, actions; a word more is a tip after the pointer has rested, with a
  link to a page of the docs with a picture where that isn't enough. How full
  something is is drawn. What an approval lets happen, why something was
  refused and what a destructive act loses stay said. Chat kit revision 14
  (`tip.js`, `gauge.js`, `model-name.js`). Rejected: a help mode (one more
  state), `title` attributes (slow, unstyled, nothing by keyboard or touch).
- **D415 Opening the workspace agent never waits for a compile or a model
  list.** Measured on a new workspace of eight CPUs, the 10 s were a new
  database set up in 263 commits, volumes made with a key cost that bought
  nothing, a backend started by the click, and beside it llm-gw's compile. The
  agent is started ahead of its person's click, only for people given it by
  name or who have used it, within half the running caps and evicting nobody.
  A release carries builds of its Go builtins, used only while the workspace's
  copy is byte for byte the release's: the copy decides that one bit, and
  nothing of it is run. The page opens by one answer and waits for no model
  list. Rejected: starting everybody's agent at boot (a workspace of hundreds),
  shipping a filled Go build cache (hundreds of MiB, and a compile still).
- **D416 A picture in a session's log is sent by reference to a client that asks.** A screenshot was part of its event,
  so the tail page of a working day was 5.4 MB, 29 s on a phone's 1.5 Mbit/s, before a word was drawn. The event now
  carries the picture's type, weight and size, and a route serves it, whole or as a small copy. xbind makes the copies
  itself with Go's decoders, after the header is held to a pixel limit, two at a time (as D368's icons). A page can be
  bounded by weight as well as by events. Clients that ask for nothing get what they always did. Rejected: small
  previews inside the page (each would have to be decoded before the first word could go out), a second stored form of
  the log (nothing to migrate this way), scaling in the client (the bytes are what is slow).
- **D417 A conversation opens at its end with a small page; a picture has its box before its bytes and its bytes only
  when opened.** The same rules in the Agent tab, the agent template and the app. The template's previews are JPEG where
  the picture is opaque, and its backend compresses its own answers, since xbind passes a backend's on as they come
  (D303).
- **D418 A workflow has no limit of tokens unless its person sets one; past 3 million it is marked as large.** The
  owner's call, over D411's limit of 3 million, which ended work that was wanted. Two figures, *Warn past* and *Stop
  past*, a person's own for the tile agent and the workspace agent, the whole agent's in the template's settings. A
  workflow keeps the figures it started with. What still ends one that runs away: 200 agents, each one's own limit of
  steps, the LLM connector's quotas, Stop. Rejected: asking at the soft figure whether to go on (a workflow runs while
  nobody looks, and would stand still until someone does).
- **D419 The native vocabulary grows by what an inbox needs and what a phone app has besides.** The list and the pass
  over the platform are `plans/native-ux.md`. New primitives only where no old one says it (`separator`, `pager`,
  `edits`, `files`, `player`, `map`, `tokenfield`); the rest are new props on what is there, nearly all soft. Events can
  be soft too: an app below one never sends it, and the view is drawn there without what it stands for. What both
  renderers must answer alike exists once: the word diff is the runtime's (change 3 is change 3 everywhere), a letter's
  measuring is one script, rows are named by wire keys that the runtime translates, the rest are pure rules held to
  shared vectors. A letter in HTML loads pictures from the web only where the tile says so, without cookies or referrer,
  and nothing else ever; a tile's own page could do as much before. Markup among a tile's files is shown as text.
  The viewer's pages are the app's own, each drawn by a web view that runs and loads nothing, the system's player, or
  Quick Look for the kinds only it knows: Quick Look with all of them now and then never said that a page was turned
  (it draws in another process), and that page stayed blank; a swipe over its view never reaches the app, so the bar
  turns the pages too. Rejected: an `inbox` primitive (every tile's list is a little
  different; a row that can carry a picture, marks and labels serves them all), a style sheet for rows (tokens stay the
  only way to say how something looks), a diff or a measurement in each renderer.
- **D420 A tile that may open links opens the person's mail, phone and messages too.** `native.open` takes `http:`,
  `mailto:`, `tel:` and `sms:` beside `https:`, a `link` action the last three, under the same grant
  (`cap:open-links`). Each ends in the system's own screen, where the person sends or calls, or doesn't. `http:` is for
  letters: the links in them are what they are. Refused: every other scheme, a draft's fields but the plain ones, a
  number that begins with * or # (call forwarding). Rejected: asking before each (the grant has asked), a grant for each
  scheme.
- **D421 What the app does when a tile's code asks: a toast, an undo, a choice, a tap.** `native.toast`, `undo`,
  `haptic`, `choose`, `preview`, `addEvent`: calls, not nodes, because each is over in a moment and belongs to no place in
  the tree. An undo is the system's own (shake, three fingers, ⌘Z), so it outlives its toast. All of it happens only in
  front of the person: from the tile on the screen, one screen at a time, three in a row without a touch at most, every
  argument checked again by the app (a tile's code can post anything). Rejected: a `toast` node (its life would be the
  tile's to keep), an undo stack the tile draws, a touch before every call (a choice after a fetch is legitimate).
- **D422 The person picks, the tile gets what was picked.** Contacts, a scanned code or page, photos, files, a calendar
  entry: always the system's own screen, never access to the thing behind it. xbin's own codes (sign-in, pairing,
  invites) are never handed to a tile that scans. Location, motion and the like have no such screen, so tiles still have
  none of them.
- **D423 A tile's notification can carry buttons.** Up to four, one of which may take words (a reply); each calls the
  tile's own API with the tile's own credential, as a card's action does (D350), from the lock screen, the app's inbox
  and the web's. A button that destroys, and a reply, need the phone unlocked. The call never leaves xbind: the phone and
  the relay see a label, and a press is served with a freshly minted frame token, as the tile's own page open before that
  person would be. It runs once; a failure frees the buttons. Rejected: a button that runs the tile's code on the phone
  (there is none running), one that decides something of xbind's, the call in the push, a queue for presses made offline
  (an Archive that runs hours later is worse than one that says it did not).
- **D424 The agent template's phone view is an app of its own: four places in a bar of tabs.** Chats, Projects, Automations and Agents
  were a list and a menu (D190); half of what the template does was behind a ⋯. What is pushed covers the tabs, so a
  conversation has the whole screen, and the one route stack stays: a link picks its tab. On a wide screen the split of D190 stays, the places as chips
  atop its first column. Rejected: a drawer (hidden as a menu is), the places as rows of the list (three rows before the first
  conversation, on every visit).
- **D425 The work behind an answer is one line.** A turn is the person's words, a line for what was done, the answer. The line is live
  while it goes on and says how long it took afterwards; opened, each step is a line that opens. A new control, `steps`, and a frameless
  `toolcard`: forty framed cards between a question and its answer were the most looked-at part of the view and the least read. What
  folds is the model's to decide, once for a turn as it streams, so nothing jumps under a finger. What waits for the person leaves the transcript for a
  `dock` over the composer. Rejected: hiding the steps behind a switch (they are how one trusts it), a separate screen for them.
- **D426 A tile's composer may be one box, and may have the app's mic.** `composer` `dictate` gives any tile what D241 kept for the
  workspace agent: the app turns speech into text on the device, shows it, and puts it in the draft when the person accepts it. The tile
  gets words it would have got from the keyboard, never sound, and nothing before the person taps the mic. This narrows D241's "no
  tile gets a microphone" to what it was for. Rejected: leaving it to the keyboard's own mic (gone while the keyboard is down, where a long ask is spoken).
- **D427 A conversation's row says the last thing said and what it is at.** The template's run summaries carry `last` and `now`, kept as
  steps are stored, sent at most once a second. Rejected: reading transcripts for a list, a model's summary of each conversation (tokens for a glance).
- **D428 An answer where it is seen: the dock, the row, the notification.** The template's `/needs` pushes carry D423's buttons. Approve is
  among them only where the notification says all of what would run; else Open. A grant is given in the app alone. Rejected: Approve on everything
  (a press on words that left something out), a second confirmation in the app after a press on the phone's lock screen.
- **D429 What the app keeps while a tile's tree changes (2026-12-26).** From the runs of D424 to D428 in the app.
  - A whole tree sent again (`mount`) is what became of the one shown: the same key and type is the same node, with its text, caret, place and folds
    (`native/spec/tree.md`). A sheet beside a tile's one view sends one each time; with new nodes the box under it took the keyboard back.
  - What a `nav` or a bar of tabs pushes goes onto the app's own stack, from beside the tabs, never from inside one: SwiftUI lets go of what a tab holds
    once it is covered, and with it of the push. What was left is told by the node, not by its key.
  - A `confirm` opens at its button; a menu's, a swipe's and a card's from the level they are on. A sheet that opens puts the keyboard down.
  - Nothing of the system's is asked on the main thread as a tile opens (the speech service held the whole app for half a minute).
  - A tile's view is a `split` with a sheet over it too (`Tree.viewEntry`): the app built the whole view anew as the root became a `fragment`. A `focus`
    is spent when the caret is there, not when it is first read: an iPad builds a column's content twice, once for a screen nobody sees.
  - What a tile hears between its `render()` and the frame that sends it stands over that render's value (`rt-runtime.js` keepTold): the diff took the
    older one for a reset, and ". " of "Draft. " was gone. It was there since rev 1; `native/screens.js`, which makes a screen as it is drawn, let the agent's editor meet it.
  - A node's value changes first and is told of then (`TreeModel.swift` Held). `@Observable` tells first, and SwiftUI drew in that moment as the first
    keyboard of a session came up: the old value, with nothing left to hear. One start in ten a line stayed as it was until the next change.
  - Who answers a shake while an undo is on offer has a keyboard of its own, an empty one: without it an iPad brought up the system's with any menu.
  Rejected: keeping the caret by a token alone (the text, the place and the folds went too), longer waits in the tests that found these.
- **D430 Who may edit the egress approver answers in it (2026-12-26).** The owner: "egress tile net access approval - that should be edit access users".
  Allow, Block and removing a rule need the person's write level on the tile, asked in its backend (a page of a tile has the tile's own role, whoever
  clicks), and at least `writer` as the call's role, so a tile that may only read here can't answer for a person who may edit. Who may only open it sees
  the same lists without buttons ("View only"), and is not asked on the phone; who loses the access is asked no more (`xbin.AccessOf` at each notification).
  Rejected: hiding the tile from them (they come to see why a connection waits), a setting for it (one more thing to get wrong for a way out).
- **D431 The workspace agent reads the pull requests open to a tile (2026-12-27).** The owner: "It can't see that tiles have PRs open to them, its
  research agents should be able to view and browse tile PR contents." `GET /code/prs?target=`, `/code/pr` and `/code/pr/series` join the delegation cap as
  reads of the tile in `?target=`, logged like a code read; filing, commenting and deciding stay on the never-list, and so does every read without a target.
  - The conversation sees that there are some: a count on the map's rows, the newest twenty by title in a tile's standing. What one says and changes is
    code, so research reads it (`pr_list`, `pr_read`: overview, a file's diff, the thread, in pieces), under the bounds of its file reads.
  - Who filed one or wrote in its thread may be a tile this conversation can't see: "another tile", as a bound provider is; one it can see taints it.
  - The map is read at nearly every tool call, so open counts are kept per tile: one listing of `data/prs`, and a tile's metas only after a write.
  - A series is somebody's text: hunks are counted off by their headers, and a header that promises more lines than it has hides no file after it.
  Rejected: PR tools in the conversation itself (it keeps out of code, and the text is another tile's), an agent that comments or merges (a tile agent
  does, in the tile, where its person reviews), delegating `/code/prs/summary` (the map says it).
- **D432 A compaction says what it came to, and is taken back by its flags, newest first (2026-12-27).** The owner: "on the compaction message show a line
  'N tokens -> M tokens' and in that line also an 'undo' button which allows the user to explictitly resume the previous un-compacted conversation".
  - A compaction rewrites no message, so an undo clears the flags its step names (`foldedIds`, `maskedIds`), and puts back the summary kept beside its own
    (`summaries.prior`) and the one-time note: the next request is, byte for byte, what it would have been, with what was said since after it.
  - Only the newest that stands can be undone, since its summary merged the one before; undone, the one before is the newest. The server says which
    and whether it fits (the view's `undo`): over its budget, or the model's window, the conversation would be folded again before its next call.
  - `POST /runs/{id}/compact {"undo": step}` is a row of the run's inbox, taken when no turn runs and before one begins. Its reason is `idle`, so an older
    backend does nothing with it. The idle rule takes an undo for a judgement: it stays undone until something is added and the conversation rests again.
  - The figures are the provider's. A message's cost is read from how the run's own counts grew between turns (`compact_measure.go`), and the first call
    after it puts the counted figure on the line. The token estimate was 20 to 66% off: some providers leave earlier reasoning out of their count, and the
    instructions' row, folded with the rest, is sent on all the same (it no longer counts toward an idle compaction being worth its call, D317).
  - The undone summary leaves `recall`'s index and "Show the summary"; its row stays, for the trace of the calls it was in.
  Rejected: a copy of the conversation from before (it loses what was said since), deleting the summary (the trace names it), a confirmation (Summarise
  now reverses it), one ratio over the estimate (wrong where reasoning isn't counted), a boxed notice in the app (the heaviest thing on the screen for
  the quietest).
- **D433 Highlighted words: the runtime finds them, a renderer paints them (2026-12-28).** The owner: "one tile I have has a usecase for rendering
  highlighted text, seems not easy today" — its builder drew marked messages in a canvas. `highlights` on `text`, `markdown` and, since it draws the same
  words, `message`; soft, so a tile uses it at once and an older app shows plain words.
  - A highlight is given by its words. That is what a search and a model's quote have, it survives an edit of the text, and markdown has no other way: a
    position in the source is none in what is shown. Plain text takes `start` and `end` too. Found once, in the runtime (`rt-highlights.js`), so the web
    preview and the app can't differ; the wire has places (`marks`) and tokens (`mark`), never a pattern to look for.
  - Blanks and capitals don't count and a match goes across bold, links and paragraphs: a quote is given back with other line ends than it was read with.
  - A tone's tint is stronger than a badge's (24 % by day, 32 % by night), and the words on it always have the text colour, so a muted line's mark is
    read as well. A link in one keeps its underline, not its blue, which held only on tints too faint to notice.
  - A tap needs an `id` and a listener, and only then are the words underlined: what looks like a button is one.
  Rejected: `==words==` in the markdown source (it changes what `a == b` means in every document there is), colours beyond the tones, finding the words
  in the app (a second matcher to keep equal to the first).
- **D434 Tab groups: one tab that unfolds in place; where a drop goes is what is shown (2026-12-28).** The owner: "allow putting a tab on top of another
  tab to group them (middle 75%), when dragging tabs in-between show re-order preview; When a tab group is created prompt for a tab group name, show the
  groupped tab with a different icon; Allow tab groups to be added to sidebar too".
  - The groups are the person's, `side.tabGroups`: `side` is the one key every shell keeps whole, and `tabOrder` keeps a group's tabs side by side, so an
    older shell shows the same strip without them. A group's own order is its list, and it stands where its first tab does.
  - What the pointer is on is judged by the tabs as they stand at rest, not as the preview moved them: a preview that moved its own targets would flicker.
    The strip accepts on `dragenter` too, since the preview brings another tab under the pointer and a quick drop was refused there.
  - A tab over its own group's tabs, and a group over anything, only changes the order: halves in place of edges. No groups in groups.
  - The far edge of a group's last tab is inside it, the near edge of the next one outside: both can be reached without a dead spot.
  - Closing a tab keeps its place in the group, as closing a screen keeps the screen (D405). A group goes with its last tab, or by Ungroup.
  - In the sidebar only when put there. It lists its screens in place of Mine, by section as a folder does; its name folds it, as every bracket's does,
    and a button opens it. A folder's own item for a screen stands beside that: both were asked for.
  Rejected: a second row of tabs for the group in front (a row of height for all), folding a group when another tab is picked (the tabs would move under the
  pointer), a count on it (the owner took those out as noise), tab groups for an organisation (its screens are shared, how one keeps them isn't).
- **D435 An icon is an emoji, picked in xbind's own picker and drawn in one font token (2026-12-28).** The owner: "allow setting tab group (and tab) icons -
  emoji picker probably, maybe pick some toned down emoji font? (I can also choose one just show some options)". A screen's emoji was typed into a text
  field, with a hint at the system's picker.
  - `/vendor/bx-emoji.js` is one pop-up for tabs, tab groups, folders and mobile screens: search by name and keyword, the recent ones, the keys. Its list
    (Unicode's, with CLDR's English keywords, 90 KB) loads on its first open and holds only what xbind takes as a screen's icon. Emoji 16.0, not the
    newest: a set older than the list draws boxes.
  - Every emoji beside a name is `.emo`, in `--bx-emoji-font` and `--bx-emoji-filter`: which set, and how loud, is one line of the theme.
  - A tab group keeps its own glyph beside its emoji, as a mobile screen does: an emoji alone would look like a screen's.
  - The shell loads the picker when it is asked for one: on an older xbind it asks in a text field, and nothing else of it depends on the file.
  - The set is OpenMoji's black one (the owner, of six on a page in the workspace's own tabs and sidebar: "Let's use OpenMoji black"): line drawings in
    the text's colour, as the drawn glyphs are. Cut to the picker's list (0.42 of 0.53 MB), fetched by the first emoji drawn. CC BY-SA 4.0: the copy is
    changed, says so, and stays under it; it is a file beside the code, not part of it.
  - It has rules of its own for joined emoji. U+FE0F makes a browser take the system's colour font over the one asked for (365 of 1,906 in Chromium), and
    without it OpenMoji's own font drew 146 joined ones as two. All of the list was drawn in Chromium, Firefox and WebKitGTK to see it.
  - Flags are the system's: in that set all of them are one empty frame. So are "new", which is blank, and the black flag, which the regions' build on.
  Rejected: xbin's own drawn glyphs as icons (a few dozen, and a screen's icon is one emoji to xbind and the app), a picker of a library's (a dependency
  with its own look).
- **D436 Pinned tabs, and a top bar with the room for them (2026-12-28).** The owner: "All tabs in the tab bar: Add support for pinning tabs which just shows
  the tab icon (like pinning browser tabs); Tabs bar: Collapse 'Settings/Docs/Sign out' into a dropdown menu, 'Workspace Agent' - give it some
  agent-looking icon and shorter name to just 'Workspace'; … remove the 'WORKSPACE' label, that just eats space in the bar."
  - Pinned is `side.pinnedTabs`, or a group's own `pinned`; they are drawn first and the saved order has them first, for a shell that knows no pins. As in a
    browser a pinned tab is in no group, has no ×, and a drag stops where the pinned end: crossing it by accident would undo the pin.
  - Without an icon of its own a pinned tab shows a letter: its layout's glyph would be the same on most of them.
  - The agent's glyph is the pointer on the agent tile's icon, everywhere an agent is named, not on this button alone: two marks for one thing would be
    worse than the old one. No robot, no sparkle (D184).
  - Before setup an admin's button says what it does, "Set up agent". A root page's own name for its shell stays; "workspace" was the scaffold's.
  Rejected: an avatar with initials for the menu (one more coloured thing), pinning by dragging to the front (nothing would say it had happened).
- **D437 A tile pinned in the top bar is a window of the shell's, over the tabs (2026-12-28).** The owner: "allow dragging tiles onto the top bar, a tile
  'pinned' in the top bar when clicked opens as a pop-up window above whatever tab is currently open (above the tab, not in the tab), which can be used to
  have few favourite tiles always on-hand".
  - The list is the person's, `side.pins`, with where each window was put: `side` is the one key every shell keeps whole. Which windows are open isn't
    kept, as a pop-out's isn't: a pin is a click away, and a page shouldn't load tiles nobody asked for.
  - Hiding keeps the page and ✕ drops it. The pin is the way to put it aside, so the window has no Minimize of its own.
  - A window dragged onto the bar: over the bar its drag is as if cancelled, so the screen shows what letting go does, nothing. One hook in the canvas
    (`dragCard`) for its five drags, not a sixth kind of drag. A float that stands over the bar is dragged off it before the bar takes it.
  - The place shown is under the pointer. The pins stand against the chips, so those before the place give way to the left.
  - Over a tab's terminal windows too: they start at a z-index of 2000, over all else of the shell's, and a favourite that opens under one isn't at hand.
    Until one is pressed or opened: the person's last word wins. A terminal that comes back by itself with its tab isn't that.
  - The pin of a covered window brings it to the front. Hidden, it would look as if the click did nothing.
  - A second one opens beside the first: under their pins, 30 px apart, one would lie on the other.
  - The tabs keep 240 px before the pins do, and nothing pushes the chips out; an end with more past it fades.
  - A window put aside, a minimized one too (D397), is out of view and not only undrawn: its page goes on, and one that marks what it shows as read (an
    agent's conversation) can't know otherwise. Behind a maximized window a page still counts as in view: only Chromium could tell, and not surely.
  - No terminal and no agent panel: the tile's window on a screen has those, and Open on this screen is in the menu.
  Rejected: a window on the screen, floating (it would be in that tab's layout, and gone in the next); a panel hung under the pin that closes at a click
  elsewhere (it couldn't be used beside the tab); a screen of favourites (what the owner has, and it takes them off the tab they are in).
- **D438 Notifications: seen for certain, or not in the way (2026-12-28).** The owner: "make 'mark as read' on non-quite notifications only happen if the user
  dismisses the notification pop-up in the webui explicitly … generally allow non-quitet notifications to self-dismiss but only when the action was done …
  Dismiss on iphone should be separate from dismiss on web. The heuristic should be 'User WILL see important stuff, user will not be bothered much with
  un-important stuff'". The rest of it stands at the top of `plans/notification-attention.md`. Amends D347, D391, D423.
  - Two kinds. A quiet one says something finished and goes when it is looked at, or in a week; it reaches the phone now, without a sound. Any other
    stands until its sender says it is done or the person puts it away. Opening it, being at its place, a tile's `read` end nothing.
  - A row's `state` is answered as the surface that asks has it (`dismissed` where it was put away, `unread` where it still stands), with `away` beside it.
    So the shipped app and an older panel, which know only states, draw and count right, and no client has a rule of its own to get wrong.
  - Put away on the web clears no phone. A quiet one read on the web does: that is for both, and a day of "Agent finished" already seen at the desk would
    stand on the lock screen.
  - A dismissal says which send it was about (`seen`): a phone that was offline tells hours later, and what was sent again since is something else.
  - xbind's own end where the thing is done, by whoever does it. A job's failures are one row, not one a run: hourly ones would stand 24 to the day.
  - What waits is never made quiet by a budget, a tile's neither: the busiest hour is when a question is missed. The flood bound and the person's cap hold.
  - What was put away isn't told again for the same thing: the workspace agent's request read once more by a later op stays away. A session's own
    `notify_user` is its turn's end, a quiet one too: "All 5 passed" and "Agent finished" were two pushes for one finish. A run its person stopped is quiet.
  - The `hint` is for who writes the tile: the send's answer, and the last stored one in `GET /tile-status` (`notifyHint`: `tile_status`, `bx status`), with
    no person, title or time in it. A route of its own would have said when somebody was notified.
  - Rows from before are read by the rules of then as they are decoded: a read one stays over, an old "Agent finished" is quiet. Nothing is walked.
  - A picture never costs the notification: what can't be used is left out, and the sender is told in `hint`. xbind decodes PNG and JPEG and keeps its own
    128 px; no WebP (D416: there is no decoder of it in the daemon). The phone's extension has no session, so its link is a random token for a day.
  - `NotifyFinished`, `NotifyNeeds`, `NotifyKnow`, `NotifyDone`, in Go and in a page: the sender says what it asks of the person, the level follows.
  - `NotifyWaiting`: a tile says everything that waits right now, and xbind works out what is new and what is over. Real models that built a tile with
    NotifyNeeds paired every end in one build of seven, while their daily check knew the whole truth each time. It takes the function, not a list: one
    built before its turn could bring back what was settled meanwhile. Who was told is kept beside the rows, not in them: a row put away is deleted in a
    month, and the thing isn't new. Its buttons stay those a person was shown, so a press answers what they read. New entries have a bucket of their own
    (100 at once): a morning's check finds many, and past it they wait for the next call, never quiet. A backend's alone: a page knows one person's part.
    A person's partition has lists of its own, or the global instance's, which sees no partition's data, would end them.
  - And declared once: `Waits(list, function)` before `Serve`, which asks the function after every request that isn't a GET and every minute, and sends
    what differs. With `NotifyWaiting` alone the models built the right list and then forgot the call: of 12 tiles for contracts with a deadline, 6 told
    and ended everything right, 2 had the list right and said it in the daily check alone, 3 went back to `NotifyNeeds` by hand, all wrong. So the call is
    the SDK's, `NotifyNeeds` left AGENTS.md, and `NotifyWaiting` stays for what no request changes. The function's own error ends nobody's.
  - A scheduled job's run is told what earlier ones told and never said done, not whether its person put it away: a sender doesn't learn that.
  - On the web what stands is whole for eight seconds, then a line: six whole ones would cover the work they are about. Three at most, "N more" opens the
    list. Its pop-up is held back only while the exact thing it links to can be seen (not its tile, not a window under another): a tile left open all day
    would have hidden everything it sends. They hang one title bar below the top bar, beside the dock and beside a pinned tile's window, never over either:
    the first cut covered the dock's Approvals, which is where such a thing is answered. A press is ignored for 350 ms after a line comes or goes.
  - The agent template: each of its notifications ends by something that came about, never by the absence of a sign. A schedule's failures are one. A
    person's `needs` is important unless the model says less, and no budget of the agent's makes it quiet. A chat's turn that ended unseen is told, quiet:
    that is the "running in the background has finished" of the owner's words. `notify_user` ends what it told with `key` and `done`, in a later run too;
    the person does it on the call's card. The rule is one sentence, `push.NotifyRule`, in every prompt and doc, and a test compares them.
  - The phone keeps a book of the alerts it was handed, since iOS tells of one alone of a stack cleared together: one missing twice, four seconds apart, was
    put away, and every doubt (a week old, a new install, summaries, notifications switched off) leaves the row standing. An alert never carries a badge of
    0: with a number on the icon that empties Notification Center, itself included; `setBadgeCount(0)` doesn't (both seen on iOS 27).
  - A person's picture is a communication notification (their face, xbin's mark on it); a tile's icon is an attachment at the alert's end, for a tile is
    nobody who writes. The simulator draws no thumbnail for it on the closed alert; whether a phone does is still to be seen.
  Rejected: one `dismissed` for both surfaces with a list of exceptions, a dismissal by time instead of `count` (two clocks), a 400 for a bad picture (a
  sender's broken avatar would lose the message), the workspace's address in the push (the app has it).
- **D439 The start screen: one grid by its pane, one start at a time (2026-12-28).** The owner: "Tile terminal/agent 'Start a session in ..' screen is a bit
  jank, can overflow etc, the agent tile list should arrange more neatly and be more responsive." In the default window with five agents 181 px of it lay
  above what scrolls, Bash and the first agent among them, and the hand-off's "not your words" line too. `web/frame-start.js`, words in `web/start-cells.js`.
  - Every size is asked of the pane (container queries), never of the window: a split window's pane is as narrow as a small window. It starts at its top and
    has no sideways scroll at all; what doesn't fit a line is cut there and whole in its title.
  - What one came for is first: heading, grid, then notices, recent sessions, jobs. The notices stood above and filled a small window alone; the status bar
    says both of them as well.
  - A cell has only what tells it from its neighbours. "coding agent" is gone, and so are "in a VM" and the target: they are one answer for the whole tile, so
    they stand once beside the heading (the switch, "target: main") and in every cell's title. On the cells they pushed out the word that differs. Where
    nothing differs a cell is its name.
  - Two columns from 800 px, not from about 700 as asked: at 720 a recent title had 124 px where one column gives it 349, so a wider window told less. The
    right column has the larger share; the agent and the turns are columns only while the title keeps about 260 px. There are two columns there whatever the
    right one turns out to hold: an empty history that arrived made three cells a row four, under the pointer.
  - "last" is on the line of the cell's fact, which gives way to it. On the name's line it cut the name of the cell that is pressed most.
  - One primary button per view is the status bar's: the notices' buttons are plain. The warning colour is for files that changed, a failed deploy, a branch to
    resume on; "paused, no changes" waits for nobody.
  - Opened by the person, the window has the keyboard on the cell started last where it is in sight, else on Bash (nothing scrolls by itself). Not when it
    restores itself, not for the hand-off, not while they type somewhere; a key held down since before starts nothing.
  - What isn't offered is a cell, last, `aria-disabled`: the arrows and a screen reader reach it and its reason. xbind's sentences have short forms in the page,
    and a test compares them with the Go source; one it doesn't know is shown as it is, cut.
  - One start at a time in a window (`begin`): between the click and the tab stands xbind's word on the home and perhaps the person's, and a double click was
    two sessions. The `+` menu keeps to it; what a program starts (a session's Restart, `/clear`) doesn't. The hand-off keeps its words until the session is there.
    A start has its pane: the mark is there alone, and the session opens there wherever the focus went. It is dropped, and its question with it, by Not now and
    by closing the window (`dropStart`), unless the question is already before the person.
  - The listing: a failure is kept by nobody, and it is asked again when a session of the tile starts or ends and when a sign-in changes on the page, what is
    shown staying meanwhile (it was asked once for the page's life). Loading is grey cells; the jobs' table comes last and draws nothing until it has something.
  - The hand-off lies over the panes and the logs dock, and its line is outside what scrolls, not sticky in it: no length of the draft and no size of the window takes it away. Its cells don't take the
    focus when it opens: a page asked for it, and Enter would start. What it covers is `inert`: the focus stayed on a covered Bash, and Enter started it unseen.
    A narrow window's side panel lies over the panes: it is shut for the hand-off, and while one is opened later the hand-off waits whole, line and cells.
  - A cell is data and what it does a function: one that leads to a step of its own draws it in `startBody`'s place.
  Rejected: `justify-content: safe center` alone (reachable, still one ragged cell a row), the cells' own widths with a minimum (four cut cells in the default
  window), hiding what isn't offered (people ask where it went), a guard in `_startKind` (a program may start two at once), raising the hand-off over the side panel (its
  tool would then do nothing one sees). The app's own screen stays.
- **D440 A page's token asks the level again; what a session mints ends with it (2026-12-28).** Found while the multi-tile agent was researched; none of it hangs on
  that plan. All ran before it was mended.
  - *A renewal asks what the first mint asked.* D93 bound a page's token to the sign-in, so that a sign-out ends it. A level that is taken away ends no sign-in, and the
    renewal asked nothing else: a page left open stayed the tile in that person's name for up to 30 days. `frameTokenOf` asks `CanReadTile` for the person behind the token,
    and so does the token put into the tile's own document, which a page can fetch as well. In `legacy` a page's own static files still pass (as before): they end with its token.
  - *A session's token mints for the session, not for its person.* Its generation is `x.<TermRef>`, live while that terminal token is; one without a person carries the owner
    token's hash too, so a rotation still ends it. `u.` and `t.` were alive for as long as the person's credentials were. An asset token and a path ticket follow their page's.
    A page that holds a `u.` token from before renews nothing (401): the session it came from is over since the restart.
  - *The shell's page is asked no level.* It is every signed-in person's (`isChrome`). Refused, a shell left open while its person's levels were narrowed answered every
    `xbin.fetch` with 401 a quarter of an hour later and lost the layouts they saved (the review; ran). An `xbin.window` sub-path asks its tile, for the renewal and for a login.
  - *What stays open is asked again* (`whileItStands`, `Auth.Still`): every request runs under a context that ends when its credential doesn't stand any more, looked at once a
    minute; the proxy, the event socket and a terminal's socket end with it. A socket outlived "sign out everywhere", a stolen laptop's shell among them. The credential's
    generation is asked, never the token's age: a page's token lives 15 minutes and its socket longer. A person's running session isn't ended, only who sits at it.
  - *Ending a session has one rule*, `MayKill`, on both routes: an admin; the person in their own login whatever level is left, since it is their process and it runs on
    otherwise; a tile's credential by the drive rule. `CanTouch` compared persons only and is gone.
  - *Which rules an agent reads is a fact of its CLI* (`Provider.Docs`), and an `AGENTS.md` it doesn't read is named by xbind's tool server: the one road every one of them shows
    its model (run: all four). Claude Code's own setting makes it read a tile's `AGENTS.md` beside the root's `CLAUDE.md`; it stands above the person's file, which has two ways
    to switch it off, and a Claude Code too old for it is opened without.
    Asked of a real model (deepseek flash, two tasks each with OpenCode and Codex): with the note opening that file was the first thing done, 4 of 4; without it 0 of 4, and one of
    the four came upon it halfway.
  - *`xbin.Serve` returns when what it was answering is over.* `http.Server.Serve` returns as soon as a shutdown begins, and the process went with it: eight POSTs on their way, one
    save, eight 502s. A client's event stream is ended at once (a GET that asks for one: `EventSource` always says so), or a page would listen to the old generation for the 25 s it
    never did before; other GETs after 5 s, POSTs never. AgTT's engine hands its lock over after that, so its successor finds in the db what the last requests wrote.
  - *Whose account an id names is asked in one place* (`users.Since`, `users.ActiveSince`). Five closures did it by hand, and two read `u.Created` before asking whether there was
    a `u`: with the person deleted, the inbox's own question panicked. A browser pass that deletes a member found it (their agent's change set waited its grace on a timer, where nothing
    recovers, so xbind went down); the same line cut a deletion short and left a tile's waiting list unanswered for good. A search by types over every `v, ok := f()` with a pointer found
    no third. Not done: a `recover` around timers. Half of them hold a lock without a `defer`, and an xbind that hangs is worse than one that restarts.
  - *A version is started with what its own code declares* (`deploystart.go`). A save gives the registry the new `scope.json`, makes its resources, then starts. A
    pinned deployment had it the other way round: the record moves at the swap (D119e), so while B started every declaration was A's, and a B with one more database died of
    `KeyError: XBIN_RES_…` at every try. The runner's `Prepare` makes what B declares (volumes mounted) before anything of A is touched, B's env is its view's, and
    B's backend is told apart by its token (`Principal.CodeRoot`), so A, the pages and other tiles see A's set until the swap, a changed type too. Same names, same scope key, `uses`
    needed, other scopes' grants asked for. Why not declare B's names for everybody while it starts: a name with another type can't be both, and a failed start would have to be taken back.
    A record that moves before the start (what a pause does) would serve B's roles and pages with A's process.
    An imported tile's first `scope.json` needs the registry to know the scope before it can hold a data key: `NextScopes`, an empty scope for the length of the start.
    The same reading gave three more: 05-model §6 promises that a save can't strip a pinned deployment, and the union of `uses` was then filtered by the work tree's alone (`CodeUses`);
    a roll back to a removed resource; a cron or bus only `dev` declares was looked up in the primary's set.
    The review showed four ways a start that fails still hurt A, all mended:
    - *a type that takes the volume* (a blob that becomes a directory, for good by the volume rule of 2026-11-27; a container store that becomes anything else, whose view is mounted
      anew) is refused before anything mounts, with the advice to take a new name. It never started beside a running A before, so nobody loses a way. Rejected: undoing the record after a failed
      start (B's backend may have written there, which is what the rule is about), and stopping A first (a start that fails would be an outage);
    - *what B registers* on a cron or bus only it declares waits in memory for the end of its start (`startregs.go`): stored at the swap, forgotten otherwise. Rejected: a check at each tick of
      whether the running code declares the job's resource. It silences jobs of today whose resource was removed long ago, and A's own job of the same name was overwritten all the same;
    - *the hold and the seal* asked the work tree's `uses`: a backend wrote on with the vault sealed, or failed its start and stayed down. They ask the running code's too (`usedBy`).
    Left: a job on a resource both declare counts at once, as after a failed save. Left for the owner: a save that deletes `scope.json` takes a paused version's resources at once, because whether a
    directory is a scope is the work tree's word (08-data §6.6, `TestPinnedPrimarySurvivesMissingManifest`); an imported tile's version decides for itself since this point.
  - *Each version has the tile's memory limit for itself* (`runner/leafroom.go`). Old and new share one cgroup leaf, and its `memory.max` was one version's: with more than half of it
    in use, a save on a host without swap ended one of them or both (ran, on a real xbind: the held POST a 502, the new one "exited before it listened"). Now the leaf's cap is the sum over
    the versions that live in it, written before one joins and after one is gone, in the two places every version passes, so no way of ending needs a case of its own. A sum and
    not "twice": a lowered limit is the new version's alone, a raise is everyone's, and a third version that comes while two still answer (25 s, since `Serve` waits) has its room.
    Three at most, or a tile could take many times its limit by saving itself. A VM's leaf keeps its two when alone.
    The sum never leaves the runner: Runtime, `bx status`, the limits page, a kill's words and alert name the tile's own number. While it was one number for both, a new version too
    large for the limit was killed at its start and the old one stayed; with room it would have taken over and died with the old one gone. So one that holds more than the limit before
    it answers is refused while the old one serves, only where that is certain (its processes' private memory, no swap). It is told as a kill is, to the approvers, and a raise starts
    it: without a kill there was no alert, and nothing that tried again. With nobody serving it is started: a refusal kept the tile down until the next save (the review; ran).
    A version's place in the leaf's books is its own, not its socket's path: a person's partition that is stopped and asked for again counted from g1 once more while the old g1 still
    ended, and kept twice its limit for good. Numbers now go on while xbind runs (`nextGen`), since the socket was shared as well: the old one's end removed it under the new one, and
    55 of 64 calls at once got a 502 (ran, on a real xbind; older than this decision).
    `pids.max` stays shared: nobody met it, and a fork bomb's ceiling is not to double by itself.
    Rejected: a cgroup for each version under the leaf (exact, but every reader of a leaf's processes, the kill route and the sweep would change), ending the oldest version when a
    third starts (its answers are lost on tiles with room to spare), lowering the cap by `memory.high` first (D306), judging a new version by the leaf's memory less the old one's
    (page cache and shared pages belong to nobody: only `Pss_Anon` is a version's own).
  Rejected: ending a person's running sessions when their level sinks (docs/overview/09-terminals.md says they live on; a change of its own), a level check on every call of a page
  (each request, for the last 15 minutes), the workspace's 79 KB in Codex's and OpenCode's context by configuration (Codex cuts at 32 KB; a pointer costs a sentence), a `CLAUDE.md` written
  into people's tiles.
- **D441 A session can have several tiles (2026-12-28).** The multi-tile agent, as the owner decided it: "direct mounts", live "at end of agent turn", "on all tiles a given person can edit", "bound to a
  user who spawned them, and opening them requires that that user has edit access to the related tiles". plans/multi-tile-agent.md is the whole of it.
  - *An ordinary session with more tiles*, not a new thing beside sessions: `kind` and `cwd` stay, `tiles` is added. The tile it starts in stands for it wherever one tile has to; each tile has to pass
    whatever admits, any tile matches whatever ends.
  - *One token for each tile*, each acting as its tile as today, and all of them known as the session's. A principal that is a set has no answer at about 200 places (whose grant, whose vault, `X-XBin-From`).
  - *A tile nested in a session's own directory that was set apart* (an owner of its own, or `none` for this person) is masked now, in sessions on one tile too, and isn't read through the outer one's path
    (`broker/codeapart.go`): D257's "known and left (3)" no longer holds for those (2026-12-29). For the others it does: they are the outer tile's own pages and builds.
  - *It is its person's alone.* No admin's pass, no other session's token, not even one on its first tile: a shell there could drive an agent that writes all the others.
  - *What is said around going live is said in one tile's order, and is so* (2026-12-29): a tile that fails has its pages reloaded right before its `build-error`, since a `reload` ends a failure for whoever shows one;
    what a question in the middle of a turn let go of is a build that `tile_build` waits for; the let-go that is done last tells the agent. A build now of one tile said its failure before the `reload`, in
    any session: the same code does both now. A page whose event socket was closed gets the reloads it missed, by
    their number (`/ws/events?reloads=`). Rejected: the same `build-error` twice, before and after the reload (a retry's countdown is lost, and who counts them counts two); every page reloading after every
    reconnect (each time a laptop wakes); a queue without a bound for a page that doesn't read.
  - *The changed tiles take over together*: one wait before a new version is installed. With today's release each tile switches when its own build is done, and the first meets the last one's old version for as
    long as the slowest build takes. And one wait before that, compiled and not started (2026-12-29): a new version that changed its stored data as it started had its old version answer 44 of 120 requests with an
    error beside a tile that took 4 s. Now that lasts for the slowest start, as one tile's lasts for its own.
  - *What takes over together is one change, whole* (2026-12-29): a version whose tile has changed since its build began never counts as ready; a start that fails is tried once more after the others took over, before
    anybody hears of it (two tiles that are right together, one of which asks the other's new version as it starts, always failed first and were live 10 s later); a tile the next turn writes already goes with that turn.
    Where the tiles don't fit twice into what memory is free they take over one after the other: twenty of 176 MiB in 5.5 GiB had the kernel end xbind 1.3 s after the prompt. And the kernel ends a sandbox first whatever
    happens (`oom_score_adj` 250 above xbind's; 300 would put a browser level with its own pages, 500 a tile sandbox's agent with its commands). Rejected: a reserve for the second versions, which most machines would
    hold for nothing; a bound on how many tiles a session changes at once.
  - *A replaced version is told to stop once it has answered* (2026-12-29), ten seconds after its 250 ms at most, by the proxy's own count of the requests that can't be sent again. The documents ask a backend to finish them
    itself; one that ends at once lost 34 of 344 answers of 300 ms over 40 saves, and none of 297 since.
  - *A changed tile that isn't running is built and started too* (2026-12-29), and nobody waits for it: else its new code is first tried by whoever opens it next, and an agent that has ended its turn never hears
    that it doesn't build. It costs a start that wasn't asked for; the idle stop takes it down again. In a session on one tile it starts with its next request, as always.
  - *More tiles, or another sign-in, during a turn wait at xbind* (2026-12-29; `when: "idle"`), not in the page that asked: a closed window lost it, and what others wrote in between went into a session about to end.
    The one that takes over keeps the tab, the place and what was held. Where it starts in a fresh home its agent is told the conversation as text. Rejected: carrying the coding agent's own store of it over, which is
    a file of a home that other people's tiles must not reach.
  - *The agent is told to leave in place what the old versions read* (2026-12-29), in the note of a session on several tiles and in the workspace's guide. A new version that replaces a table as it starts breaks the
    old one until the switch, here for as long as the slowest start: 4 of 28,017 requests in a run with a real model. "Add, don't replace" was read and reasoned past ("SQLite can't alter a column's type"), "a column that
    changes its type is a new column" was followed. Rejected: holding every request from a version's start to the switch, which each save on each tile would pay for.
  - *A save is an exchange, not a compare and a replace* (2026-12-29; `sdk/savefile`, so that Go tiles have it): what lay there is looked at after it was taken, and put back when it isn't what was read. The same for
    what xbind writes into the workspace's `xbin.json`, which is refused while that file doesn't parse. Rejected: locks, which no editor and no `git` asks for.
  - *A stop ends what is on its way* (2026-12-29): a state counts its stops, and what was taken before one is neither started nor installed. A disabled tile that was compiling ran until it was idle. A restart or a
    deploy that was asked for goes on after a stop that only stopped.
  - *A start shows its whole brief at once, up to 16,000 characters* (2026-12-29), with its length under the box, on the web and in the app. A sheet showed the first 4,000 of any text and held Start until "Show all"
    was pressed. The three briefs a real model wrote for six tiles had 6,800 to 8,200, so each took two presses. The box scrolls either way, and xbind still allows only the whole length (D252). Messages and bodies
    keep the 4,000. Rejected: counting only what the tiles' rows don't say again, which the first version did (the rest was too long as well).
  - *The workspace agent hears of a turn when what it saved has settled*, two minutes at most: it told its person "done" of tiles that were still being built.
  - Rejected by the owner: copies of the tiles, with a trial and a merge (two versions of the plan; four prototypes said it works). What they were for, other people's saves not waiting and new and old never meeting
    in front of users, is what one tile lives with today, and the wait above takes the second down to milliseconds.
- **D442 A session file is looked at as what it is, and a stranger's file is read where it can reach nothing (2026-12-29).** The owner: "in file list add the ability to preview .xlsx", "make sure
  .pdf/.docx/.png etc etc previews also work", "any format parsers run either client side (in wasm if easier) or in a sandbox server side, don't use non-memory-safe parsers". builtin-templates/agent: `file-view.js`,
  `sheet-*.js`, `pages-view.js`, `file-pane.js`, `model/{file-views,sheet}.js`; `_backend/{sheet_*,docproc*,drawn_http,files_pages,pages_draw,docs_docx_*,docs_pptx_*}.go`; API-documents.md §Files looked at.
  - *A grid, not a picture of one.* The snapshot `sheet_write` draws has 120 rows of 30 columns on white. A workbook somebody sends has thousands and is scrolled, so the page draws the rows in sight and asks for
    them by the page, from a layout it has from the start: nothing moves while it loads. Colours are the file's where a cell has a fill, and made to read on the page's own paper where it has none.
  - *A reader of our own for the cells, excelize for the colours and for writing.* excelize holds a sheet as a tree: 100,000 rows of ten took it 8.5 s and 600 MB, and a 17 MB workbook was past its limits. Streamed
    into a flat list it is 1 s and 50 MB. Number formats are ours too (`sheet_format.go`): excelize has no section for a zero (every accounting sheet), no condition, no billions, one scientific format, and no 1904. 104
    workbooks with LibreOffice's answers (740,138 cells) differ in 49, all on purpose: 40 short dates, which are year-month-day for everybody, whole numbers without a format, which keep their digits, and four of other kinds.
  - *A calculator of our own, which would rather say nothing* (`sheet_calc*.go`). excelize's was wrong for everyday formulas (ROUNDDOWN(10,2) is 9.99, SUMPRODUCT with a condition takes the first row alone), and since D201
    `doc_read` told the model its answers as the sheet's. A missing result is a small loss, a wrong one is believed: so there is one only where it is certainly Excel's, and a formula that reads a cell without one has
    none. TODAY and what counts on it is what it comes to now, not on the day the file was saved. The grid, `doc_read` and `sheet_write` say the same. `sheet_write` also stores the results (`sheet_store.go`): Apple's viewer, which is the app's, calculates nothing, and showed every total of a workbook of
    ours as an empty cell.
  - *A change leaves nothing in a workbook that isn't so* (`sheet_write*.go`). excelize writes a cell and leaves the rest: a formula's old result beside its new inputs, a renamed sheet's old name in every
    formula and chart, a style in place of the one a cell had. A preview that calculates nothing shows all of that as the truth. So a stored result stays only where nothing it counts on has changed, a name
    is changed in every part that has it, and a formula with a mistake is named to the model instead of being written in silence. excelize still writes the cells; what it doesn't do is done on the package's
    parts, and a workbook that doesn't open afterwards isn't stored.
  - *A process for each document.* The readers are memory-safe (Go; PDFium only as WebAssembly), and the tile's sandbox is around them. It wasn't enough: formulas that wait for each other 100,000 deep overflow Go's
    stack, which nothing catches, and `doc_read` of such a workbook ended the backend with everybody's conversations (since D201). So the backend starts itself again for a document: no environment, no file, no
    connection, no program, nothing executable, two minutes of processor time, the memory its size asks for out of a gigabyte that all of them share (`docroom.go`: whose turn it is), and an end. It starts in 10 ms. A PDF stays
    in the backend: WebAssembly is that sandbox already, and compiling PDFium takes two seconds. So do PNG, JPEG and GIF, which Go's own library decodes, their size looked at first; BMP and WebP
    (golang.org/x/image) and TIFF are decoded in that process.
  - *A reader of our own for scans too* (`tiff_*.go`). golang.org/x/image has a TIFF's first page alone (a contract from an office scanner is all its pages in one file), shows a fax whose black is 0 as a
    negative, knows neither JPEG nor CMYK in one, and held a page in colour at 600 dpi three times over: one in ten was refused, as the garbage collector would have it. Unpacked row by row and made smaller as it
    comes, that page takes 180 MB, every time. About 550 files of other programs were compared with libtiff's and Pillow's pictures of them.
  - *A person goes first by ten seconds, not always.* People before tools without a bound starved the tools: with four people at large workbooks somebody nearly always waits, and an agent's change of one cell was
    refused after 40 s, again and again. Now it has its turn after 15. A workbook keeps its memory while somebody waits for another sheet of it: given back first, as it was, that click held up everybody else at the
    workbook, and giving up ended it for them. Calls of one step about one file run in the order the model wrote them (`actor_order.go`): side by side, totals were worked out before their figures were written.
  - *The filter is a list of the calls it keeps, not of those it gives up.* It was the other way round first, and a reviewer found what was missing in an hour (extended attributes, another process's priority, a
    pipe's owner, memory no limit counts). What spoke against it: a newer Go may need another call, in tiles whose source nobody touches for years. So the first document waits 15 ms for a try with a workbook of our
    own, and where that works without the filter alone, documents are read without it and the log says so; no stranger's file has a part in that. A kernel without filters gets the same: the code is memory-safe and the
    tile's sandbox (or VM) is there, and refusing would take `doc_read` away from it.
  - Rejected: readers in the browser (a phone would load 60 MB for the first page, and a second set of formats would have to agree with the agent's), pdf.js (the same, and 1.5 MB more to vendor), LibreOffice in the
    sandbox (C++, 700 MB, seconds a file), libheif as WebAssembly for the photos of an iPhone (LGPL, a megabyte: the owner's to say).
  - Known and left: a workbook's charts, pictures and comments are counted, not drawn; conditional formats and the colours of table styles aren't there; .xls, .doc, .ppt (which say what they are), OpenDocument and
    (but in Safari) HEIC have no view, nor have the rarer kinds of TIFF. Nothing finds words in a file: the browser's own search sees the rows that are drawn. A text in ISO 8859-2 or a DOS code page that doesn't say
    so is read as Windows'. In the large view of pictures, which is the chat kit's, black on nothing is dark on dark.
- **D443 xbind leaves its cgroup before it starts anything (2026-12-30).** The owner: "Tile limits with auto unseal - fix". Limits come from xbind's delegated cgroup, and the kernel enables no controller for the children of a
  cgroup with processes in it. The vault step started the volumes' gocryptfs there, the later cgroup step moved xbind alone, the write failed with EBUSY and nobody was told: every workspace that unseals by itself and has a
  file-backed resource ran without limits after each restart (found on the QA box in October, plans/partitions/records/I2.md bug 1). `own-cgroup` is now the first step after `privileges` (as the user it is delegated to, and
  before anything is started), `cgroup.New` says why when there are no limits, the log, `health.isolation.cgroupNote` and the admin console's Sandboxes tab repeat it, and the controllers are asked for one by one where the
  whole line is refused (a user manager that passes on no `cpu`). It switches limits on at an upgrade, hence the migration note.
  Rejected: moving every process of the base into `init` (in a desktop's or a tmux's scope that is somebody's shell; what is there before xbind starts isn't xbind's to move), and a soft start (a raise for whoever is above the
  limit at the first boot): what a tile held in the version before isn't known, and the alert's one click does it.
- **D444 What a sandbox is started with is what its spec names, and the init sees to it (2026-12-30).** Found while measuring what a backend costs: a backend held up to fourteen `/dev/net/tun`, none its own. `recvFD` took the TUN that a
  sandbox's init sends without `MSG_CMSG_CLOEXEC` (since the relay exists, v0.1.0), and the rule "xbind's descriptors are close-on-exec, Go's are" was the only thing between that and the next sandbox's program. The flag is there now; and
  because one forgotten flag, or a library's (gVisor's eventfd has none), would do it again, `dropForeign` closes in the init, before it starts anything, every descriptor above stderr that is neither close-on-exec nor named in the spec.
  Rejected: closing all but the named ones (Go's runtime in the init has its own, which are close-on-exec), and a list of what to close (the point is what nobody thought of).
- **D445 WebAssembly backends: planned, nothing built (2026-12-30).** The owner: "Next Plan (don't implement yet) a wasm backend/sandbox mode … ideally can have the same codebase as Namespace backend, but is waay lighter … targetting millions of
  'warm/tepid' backends per server". `plans/wasm-backends.md` with its parts in `plans/wasm/`: twelve studies with programs that run, ten reviews, three versions. What the plan holds to until he decides otherwise (its §6):
  - *Repairs first, without WebAssembly.* On a machine with huge pages for everybody they are a third of the 30 MB a tile with a database takes; the process that encrypts its volume is nearly half. Those off and the volumes lighter, one more person of a small tile costs 2.7 MB instead of 5.7. In a process of its own WebAssembly isn't lighter than that. The first version had promised it was, measured against a
    "today" that one setting changes; the second had 0.4 MB for an instance, measured with everybody copied from one prepared start, which a tile that reads whom it serves can't have (1.5 MB).
  - *WebAssembly for some thousands of warm people on one server and more*, and then to the end of step 3: a tile's people share a process, and a quiet one is kept only as the 64-byte pieces in which their memory differs from a fresh start (tens to hundreds of kilobytes, a million held in a prototype). A process for each tile, owners never together. The storage service, frames, one copy of Go's library for all tiles
    each wait for the number that calls for them.
  - *The same source, two builds.* The stock Go toolchain with an overlay, the SDK's own side, a driver at modernc's path. Nothing may ever work only in wasm. Rejected: WASI 0.3 and the component model (four times the time a request, no WebSocket), TinyGo (its ServeMux matches no pattern with a method and says nothing), 32-bit integers by default
    (`int` overflows in silence), the host's TLS in place of the guest's (a tile's own certificates and checks would be lost in silence).
  - *No instrumentation for preemption and no scheduler of our own*: a thread for each guest that runs, the kernel shares them out, nobody's request is ended for taking long.
  - *Found on the way*: a power cut can leave an encrypted SQLite database that doesn't open, today, above all one with a write-ahead log. Reading every unreadable block of a journal as empty, the cure that comes to mind, opens some with half a transaction in them; three blocks may (`plans/wasm/08-now.md`, 16 and 17).
