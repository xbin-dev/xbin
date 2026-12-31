# Tile lifecycle: backup, sharing & updates

A tile is not always-on and not forever-local: it has an owner-controlled
runtime **state** (running, stopped, or archived off-box), a **backup unit**
(one self-describing tar), and a **provenance story** (where its code came
from, and how newer upstream code reaches it without trampling your edits).
This chapter covers all three, because they compose into one system: the same
archive path powers manual backups, scheduled backups, offload, and restore
(LC-4); the same create authority gates every way code enters the workspace;
and per-component git repos are the substrate that makes all of it diffable
and reversible.

**Related:** [03-components.md](03-components.md) (what a component is) ·
[06-authorization.md](06-authorization.md) (the create/read clamps imports
run through) · [10-resources.md](10-resources.md) (resource data & the vault
barrier this interacts with) · [11-interfaces.md](11-interfaces.md) (the
binding model `@archive` reuses) · [09-terminals.md](09-terminals.md) (the
terminal dev layer that travels in backups) — reference:
[/docs/protocol.md](/docs/protocol.md); design records in the xbin repo:
`lifecycle`, `tile-sharing`, `builtin-updates`.

## Runtime lifecycle states (LC-1)

Every component has a lifecycle state stored in the workspace manifest
(`WorkspaceManifest.Lifecycle`, machine-managed like grants and bindings).
**Absent means `enabled`** — existing workspaces needed no migration, and an
enabled component carries no entry at all.

| state | backend runs | resource data | source + term layer | frees |
|---|:---:|---|---|---|
| `enabled` (default) | ✓ | local | local | — |
| `disabled` | ✗ | local | local | compute |
| `offloaded` | ✗ | **archived + removed**¹ | local | disk (data) |
| `offloaded-full` | ✗ | **archived + removed**¹ | **archived + removed** (a manifest stub stays) | disk (nearly all) |

¹ Encrypted file resources are archived, but their `data/resources-enc/`
volumes stay on disk (§Offload).

The state is enforced at every path that could start a backend, not just the
friendly one:

- **The proxy** answers requests to a non-enabled component with **409** and
  an `X-XBin-Lifecycle` header naming the state, so frames can render an
  "enable/restore to use" placeholder instead of a 502.
- **`runner.Ensure` refuses to spawn** a non-enabled component. This is the
  authoritative gate: the watcher's rebuild-on-save, a grant-change respawn,
  an inbound ingress connection — no path can resurrect a disabled backend,
  because they all go through `Ensure`.
- **Enabling starts an `alwaysOn` backend now**; others start on their first
  request.
- **Disabling stops a running backend now** (not at next idle-reap) — the
  point of disabling is to free compute immediately.
- **Ingress drops non-enabled tiles**: published HTTP routes stop resolving
  and bound host-port stream listeners are reconciled away
  ([13-ingress.md](13-ingress.md)), so an offloaded tile is not publicly
  reachable either.
- The grants panel skips offloaded components' `uses` (they make no live
  requests), and a component held by encryption (below) is treated like
  disabled at spawn.
- **A switched-off tile leaves the shell** (D351, the owner's ruling of
  2026-12-16): a `disabled` or `hidden` tile is out of every listing the
  shell draws — the sidebar (behind its *show hidden* toggle), *Open tile*
  and every screen's card — for everyone. A screen keeps the tile's place,
  so enabling it brings its card back where it was. It waits in the admin
  console (Runtime → components, with **enable**), where a workspace admin
  switches it on again; its managers can from its tile menu too (the
  sidebar's *show hidden*), or with `bx enable`. Its **terminals and agent
  sessions keep working** — that is how a tile is repaired — and are not
  ended by the disable. A document of the tile loaded directly (a bookmark,
  *Open full page*, an older shell or the app still drawing its card) is
  xbind's own page saying it is switched off and who switches it on again
  (409, `X-XBin-Lifecycle`; its scripts, styles and other files are served
  as before). The workspace chrome, the essential tiles under `tiles/` and
  the system components never get that page. `hidden` (D42) now reads the same in the shell, so
  the shell offers Disable alone; the state, `bx hide` and the admin
  console keep it.
- **A manager tile's sandboxes stop too** (D120): disabling, hiding or
  offloading a tile that runs tile sandboxes stops them, their state kept.
  Removing the tile altogether stops them the same way at the next rescan
  — and keeps their definitions and state as leftovers of its path, which a
  non-admin can't create a tile over; a workspace admin deletes them in the
  admin console (runtime → sandboxes).

Transitions are **the owner's** (`POST /api/xbin/lifecycle {component,
state}`, `bx enable|disable|offload|restore`; D24): a workspace admin, the
tile's user-owner, or an admin of the organisation that owns it — its
**tile managers**
([tile-deployments.md](/docs/tile-deployments.md)) — so an org admin can
stop their runaway tile without paging a workspace admin. A tile holding
the `xbin` admin capability or `xbin:users` at writer (the admin console)
passes too, for every tile. Enable⇄disable is a pure state flip; the heavy
transitions run their work *before* the state flips, so a failure leaves
the component untouched.

Pausing a tile's **live reload** is not a lifecycle state: such a tile stays
`enabled` and keeps serving, from a checkpoint
([/docs/tile-deployments.md](/docs/tile-deployments.md)). Lifecycle is the
tile's, whatever **tile deployments** it has: disabling, hiding or
offloading it stops every deployment; enabling starts the primary (an
`alwaysOn` primary at once), and a deployment beyond it by its own alwaysOn
switch or on its next request to its deployment URL. A change emits the bare
`reload` as today and, for each deployment that isn't the primary, a
`deployments` event `{"op": "reload", "deployment": "<name>"}`; a qualified
name has no lifecycle of its own (404). A transfer (`bx owner --transfer`)
keeps every deployment, its settings and edge policies, and restarts each
running one under the new owner's ceilings.

### The offload safety gate — `lifecycleAt`

Alongside the state, `WorkspaceManifest.LifecycleAt` records **when the
state last changed** (RFC3339). Its job is consistency: the admin tile
deliberately makes offload a two-step flow — **disable first** (stops the
backend, so the database is quiescent), **then back up**, and only a backup
whose timestamp is **newer than the disable timestamp** un-gates the offload
buttons. You can never free local data on the strength of a snapshot taken
while the backend was still writing. (The API itself will offload on demand
— `offload()` stops the backend and takes a fresh archive inline; the UI
gate is the guided, verifiable version of the same discipline.)

## The backup unit (LC-2)

A backup is **one tar per component**, built by xbind and streamed out —
never buffered to workspace disk. Its first entry is `backup.json`, a
manifest that fully describes the component (path, scope, what's included,
xbind version, creation time, its cron jobs), so restore needs **no local
metadata** — the archive alone is enough, which is exactly what disaster
recovery wants.

| in the tar | why |
|---|---|
| `source/…` — the component's files, **including `.git`** | history and remotes travel with the code; a restore is a full, re-pullable clone (skips `node_modules`, `.xbin` — reproducible/runtime) |
| `data/…` — the scope's resources, **only when the component roots its scope** | kv as `data/kv.json` (values base64), sqlite/filesystem/blob as whole directory trees |
| `term/…` — the terminal dev layer | hand-installed (`apt` in the shell), *not* reproducible, so it travels ([09-terminals.md](09-terminals.md)) |
| cron jobs (in the manifest) | re-registered on restore |
| `deployments/…` — the deployment record and checkpoint store, **only for a tile that left the zero state** | what the tile runs while its live reload is paused, and its deploy log ([/docs/tile-deployments.md](/docs/tile-deployments.md)) |
| a manager tile's sandbox definitions (in the manifest) | merged back on restore, by the sandbox's uid (below); **not** their state — an upper or a VM disk is large, sandbox-written, and moves only through the sandbox's snapshots and clones |

| deliberately excluded | why |
|---|---|
| the `setup` env layer | reproducible — rebuilt from the manifest's `setup` script on first spawn after restore |
| logs, run sockets, in-memory bus | runtime noise |
| **the vault** | secrets don't travel by default (docs/auth.md); the tar format reserves a `withVault` manifest flag, but no backup path writes vault content today — treat vault export as a separate, deliberate act |

A component that *doesn't* root a scope backs up source + terminal layer
only; its data belongs to the scope root's backup (the manifest records
which ancestor scope that is).

A tile with **tile deployments** — its live reload paused, or named
deployments — adds its deployment state to every backup: its deployment
record and its checkpoint store, under `deployments/` in the archive right
after `backup.json`, and a `deployments` section in the manifest (`{record,
checkpoints}`; the schema stays 1). A tile without one gets exactly today's
archive — one that opted out and kept its old store included — and an older
xbind restores such an archive as a tile without deployments, skipping the
prefix.

The archive's `data/…` is always `main`'s. When a tile's primary isn't
`main`, every backup also archives the primary's data, first, in a
**deployment archive** of its own (`.deployments.<tile-key>.<name>`), which
the tile's archive lists; restoring the tile's archive restores both. Other
deployments' data is archived only when an admin asks
(`POST /api/xbin/deployments/backup`, or a deployment's own schedule), under
its own key, so it never uses the tile's retention. A deployment archive has
schema 2, which older xbinds refuse. Restoring into a deployment beyond
`main` (`POST /api/xbin/deployments/restore`) replaces its data: each
archived resource is emptied first, and resources the target doesn't
declare are skipped and listed.

The trees a backup reads were written by sandboxes, so xbind reads them
without following anything: symlinks, sockets and FIFOs are left out (as
they always were), and a file or directory swapped for a symlink while the
backup runs is left out too, never read through. A tile whose own directory
has turned into a symlink (a nested tile its parent replaced) fails the
backup instead of archiving wherever the link points.

Two honesty notes. **Backups need the vault unsealed**: xbind reads
resources through the decrypted view and re-encrypts on restore, and it
seals every archive itself (§Sealed archives below), which needs the
vault's data key. And **sqlite is copied as files** (the db
plus its `-wal`/`-shm` sidecars), not `VACUUM INTO`-checkpointed yet: the
copy is guaranteed-consistent when the backend is stopped — which is what
the disable-first offload gate above ensures — while a backup of a live,
mid-write component is best-effort (the design record lists a checkpoint
driver as a drop-in hardening).

**A backup has all of the data, or it isn't stored.** Every volume of the
scope is mounted before the first byte is sent. One that can't be mounted
fails the backup, and the error names it (it used to be left out, and the
backup said ok). A volume that was never written is left out, and so is one
whose resource the tile no longer declares: that is the way out where an old
volume that nothing opens any more fails every backup (take the resource out
of `scope.json`). A backup that finds the data being reset, restored or
seeded is refused (409), and one that is under way is cut off when such an
act has waited ten seconds for it; a scheduled one begins again when the act
is over. When a scheduled backup fails, admins see an alert until one works
(`/alerts` kind `backup-failed`), and also when such acts have kept one away for
ten minutes.

**A damaged block doesn't end the backups.** A power failure can leave a block
of a file (4,096 bytes) that doesn't decrypt any more, and a folder that can't
be listed. The archive goes on, with zeros in that block's place (and without
a kv value that doesn't decrypt), and says what it lacks: in the backup's
answer (`unreadable`: file and block, for a person's partition the resource
alone), in its last member (`data/unreadable.json`), in the lists of versions
(*incomplete*), and when it, or a single file of it, is restored. While all
the backups that retention keeps lack something, it also keeps the newest one
that has everything. Take the file from there (`bx restore <tile> --file
data/sqlite/db/db.sqlite --version <v>`), put it in the damaged one's place,
and the next backup is whole.

The same goes for data that a restore, a reset or a seed has left **partial**,
because it failed or xbind was stopped in the middle of it. It is backed up as it
is, and *incomplete*, so the last whole backup stays however many nights go by.
Restore that one, and the next backup is whole.

## Sealed archives

In a workspace with a vault barrier, **every archive xbind writes is
sealed** — main archives, data archives and deployment archives alike —
and an archiver only ever holds ciphertext (decisions PD-25, PD-56):

```
vault passphrase ─Argon2id→ KEK ─wraps→ data key (DEK)
DEK ─wraps→ backup key       data/vault/.backup-keys/bk-<32 hex>.json
backup key ─HKDF(salt of the archive)→ archive key ─AES-256-GCM→ the archive
```

- **One backup key per subject, one archive object per key.** A tile's
  main archive (source, terminal layer, deployment records) is sealed under
  its `tile:` key; a scope root's main data now goes to a **data archive**
  of its own, `.data.<tile-key>`, under the namespace's `ns:` key, written
  just before the main archive, whose manifest (schema 3) names it
  (`data: {key, version, subkey}`); a deployment archive is sealed under its
  namespace's `ns:` key. Keys are random, not derived, so deleting one
  **crypto-erases** that data in every archive ever sealed under it.
- **The format.** `XBINSEAL`, a 4-byte header length, a cleartext JSON
  header (`{"v":1, "subkey":"bk-…", "salt", "chunk":65536, "kind":
  "main|data|deployment|partition", "created"}`), then the same tar as
  before, in 64 KiB chunks, each AES-256-GCM-sealed with its index and a
  last-chunk flag in the nonce and the header bound to the first — so a
  chunk changed, reordered, dropped or appended, or a header edited, fails
  to open. A restore authenticates the whole archive before it writes
  anything.
- **What an archiver sees:** the object key (as before), the backup key's
  opaque id (on the PUT, `X-XBin-Backup-Subkey`, which it may store to
  delete by key), sizes, times and the cleartext header. Never plaintext,
  never key material.
- **Where keys live:** only in `data/vault/.backup-keys/`, wrapped under
  the vault's data key — never in an archive, at an archiver, in an API
  answer or in a sandbox. A key is unwrapped only for one backup or
  restore. A **sealed vault stops every backup** (none can be sealed
  without the data key), and so does a vault **not set up yet** — a
  production workspace before its first `bx vault unseal` (`GET
  /api/xbin/backup-keys` says `vault-locked`); a scheduled run logs and
  skips, with no alert of its own.
- **Plaintext archives still restore.** Every restore sniffs the magic: an
  archive made before sealing — or in the plaintext-vault mode
  (`--insecure-vault`, `--no-auth`, which keeps writing today's schema-1
  tars, data inline) — restores exactly as it always did.
- **A main archive and its data archive are one backup.** Both carry the
  same random `backupId`, and the data archive must be sealed under the key
  the main archive's pointer names: a restore never pairs a main archive
  with another backup's data. A scope that declares no resource gets no
  data archive. Retention deletes a data archive when no kept main archive
  names it — never by a count of its own — so a data archive a failed main
  PUT left behind goes at the next scheduled run, and the oldest kept
  backup keeps its data. A main archive whose data archive is **missing**
  (the archiver lost it; its key isn't erased) restores its source and
  terminal layer and says so (`dataMissing`), as one whose data was erased
  does (`dataErased`).
- **People's partitions have archives of their own.** On a partitioned
  tile each person's partition is archived after the main archive, under
  `.partitions.<tile-key>.<deployment>.<partition id>` and a `part:` key of
  its own (kind `partition`): its data, its vault file (values still sealed
  by the vault), its registrations and records. The tile's main, data and
  deployment archives hold none of it, and only the person (or an admin)
  restores it, into that person's partition only
  ([partitions](../partitions.md) §Backups). The plaintext-vault mode
  archives no partition.

**Erase.** `bx backup erase <tile> --data` deletes the tile's data keys
(main's namespace, every deployment's and every person's partition's);
`--all` also its `tile:` key
(`POST /api/xbin/backup/erase`, an admin in their own session — never a
tile's backend, terminal or agent). The erase waits for the tile's backups
in flight. Each key is first **tombstoned** — metadata only, and the
erase's commit point — then its file deleted (the directory fsynced), so a
restore says why an archive is unreadable: `this backup's data was erased
on <date> (<reason>)`. A main archive whose data key alone was erased
restores its source and terminal layer, and says so (`dataErased`). The
subject gets a new key at its next backup. xbind then asks the archiver to
delete the dead versions (`POST /archive/erase`, below); one that can't
keeps them, unreadable, until retention prunes them. **Plain archives made
before sealing are no key's**: they hold the data until deleted at the
archiver, and the erase's answer says so. A tile that doesn't root its
scope has no data keys of its own — its scope root's archives hold its
data.

**Disaster recovery.** The keys aren't in any archive, so a new machine
needs them: `bx backup keys export > keys.xbk` (an admin in their own
session; or *export key bundle* on the admin console's Backup tab) writes
the vault's barrier descriptor (the data key wrapped under the
passphrase), every backup key (wrapped under the data key) and the
tombstones. Without the vault passphrase it opens nothing; **with the
passphrase in force when it was exported it opens the workspace's data key
itself** — every vault secret and all resource data at rest, not only the
backups — and the data key never rotates. Keep it apart from the
passphrase. On the new workspace, `bx backup keys import keys.xbk` asks for
the *old* vault passphrase, unwraps the old data key in memory, re-wraps
each backup key under the new vault, and takes the tombstones; it never
adopts the old key or passphrase. An archive sealed by a workspace whose
keys were never imported is refused: `this backup was sealed by another
workspace: import its keys (bx backup keys import)`. Until the first
export, admins see an alert (`/alerts` kind `backup-keys`: "N backup keys
aren't in any export yet"), and `bx doctor` says so. A bundle exported
before an erase still holds the erased key, and one exported before a
passphrase change still opens with the old passphrase (the alert says so
after `POST /vault-rekey`, until a fresh export): **export again after
erasing or changing the passphrase, and destroy older bundles.** The
export is recorded when xbind answers it, whether or not the bundle was
saved.

**Downgrades.** An older xbind can't read a sealed archive (it finds no
`backup.json` and refuses it, writing nothing); it writes plaintext
archives of its own, which the newer one restores.

## The archiver is an interface (LC-3)

Where do the bytes go? Not into xbind. `archive` is an **interface kind**
([11-interfaces.md](11-interfaces.md)): an archiver **tile** declares
`provides: {store: {kind: "archive"}}` and implements a small HTTP contract
on its ordinary component API; **xbind is the client**, calling it
internally *as the owner* through the same proxy every element call uses
(the archiver spawns lazily like any backend, and never sees element
principals).

```
PUT    /archive/<key>                        archive stream in → {version, size}; version is
                                             [A-Za-z0-9][A-Za-z0-9._:-]{0,127}, and an error
                                             answer means nothing was kept
                                             (sealed: X-XBin-Backup-Subkey: bk-…, which it MAY store)
GET    /archive/<key>/versions               → {versions: [{version, time, size, subkey?}]}  (newest first)
GET    /archive/<key>/versions/<v>           archive stream out ("latest" accepted)
GET    /archive/<key>/versions/<v>/file?path=…   one member's bytes (older xbinds only; a
                                             sealed archive can't be read: xbind extracts it)
DELETE /archive/<key>/versions/<v>           prune (retention)
POST   /archive/erase {"subkeys": ["bk-…"]}  OPTIONAL → {deleted}: every version sealed under
                                             those keys, across keys; 404/405 = unsupported
```

`<key>` is the component's stable hashed key (`.deployments.<tile-key>.<name>`
and `.data.<tile-key>` for the other archives). What the archiver does behind
the contract — S3 objects, dedupe, compression — is its business: it stores
opaque bytes, so an older archiver keeps working with sealed archives, only
without deleting by key.

**Binding is the authorization.** The component being backed up declares
nothing; the *owner* binds an archiver under the reserved pseudo-slot
`@archive` — a workspace default plus optional per-component overrides:

```
bx bind '*' @archive=apps/s3-archiver        # workspace default
bx bind apps/crm @archive=apps/other-arch    # per-component override
```

Unbound means no backups, loudly, on the first attempt. That's deliberate:
an archiver is a **privileged tap** — it holds a component's entire state
(sealed, in a workspace with a vault; in the clear without one) and decides
what survives — so pointing one at your data is an explicit owner decision,
exactly like binding a `net` provider.

The worked example is the **s3-archiver builtin**: SigV4-signed, path-style,
dependency-free S3 client (works against AWS, MinIO, R2, B2), storing
`<prefix>/<key>/<version>.tar`, plus an empty marker
`<prefix>/.subkeys/<id>/<key>/<version>` per sealed version, which its
`POST /archive/erase` follows (a PUT whose marker fails keeps nothing, and a
pruned version takes its marker with it; `bx builtin update s3-archiver`
brings it to an existing workspace). Its endpoint/region/bucket/prefix are
configured on its own page; **credentials live in its vault**, never in a
resource; and it declares a `net` interface the owner must bind
(`net=internet` for a public bucket, a `lan:` or provider tile for a LAN
MinIO) — under isolation it has zero egress until then, and its settings
page probes the bucket on every save so a missing binding surfaces
immediately.

## Restore

`POST /api/xbin/restore {component, version?, file?}` (`bx restore`) is
fully **archive-driven**: the tar's manifest says where everything goes.

- **Whole version** (version defaults to `latest`): stop the backend, unpack
  — source into place, file resources through freshly mounted encrypted
  views (re-encrypted under the *current* vault), kv re-encoded key by key,
  cron jobs re-registered — then mark the component enabled, rescan, and
  reprovision. The **terminal layer** is rebuilt apart and swapped in whole:
  the tile's terminal sessions are closed first, the layer becomes exactly
  what the archive holds, and a VM terminal's disk (never in a backup) stays.
  A restore overwrites wholesale. Each file gets back the permission bits it
  was archived with — an executable stays executable — but never a setuid,
  setgid or sticky bit.
- **Tile sandboxes** (a manager tile's, D120) are stopped first, and their
  definitions come back **by uid**, `stopped`: a definition of the same
  sandbox replaces the live one, which keeps its state; one whose name a
  *different* sandbox holds now is left out, and the restore's answer lists
  it — the live sandbox is never displaced, and a backup never adopts
  another sandbox's state; one that had state which is gone comes back in
  `error` ("restored without state — reset it"), never as a blank sandbox
  that would quietly start from nothing. A restore never touches their
  state on disk.
- **Nothing in the archive or on disk redirects a write.** The archive must
  be the component's own (its manifest names the component being restored),
  and resource data comes back only for the scope the component roots. Tar
  entry names are traversal-proofed (a hostile `../../` clamps inside the
  target). A symlink met on the way to a restored file — one a sandbox
  planted in the source, the terminal layer or a resource — is replaced by
  the real directory or file, never followed, and a tile directory reached
  through a symlink refuses the restore.
- **Single file** (`file` set): xbind fetches the version, extracts the
  member itself (from the data archive for a split archive's `data/…`) and
  hands you the bytes — a download for recovering a clobbered config
  or database *without* rolling the whole component back. It does not write
  into the live tree; putting the file back where you want it is your move.

Compatibility is guarded by the tar's schema number: an archive written by a
*newer* format refuses to restore ("upgrade to restore") rather than
half-applying.

**Deployment state in a restore.** A restore refuses an archive whose
deployment state — by its manifest or its record — belongs to another tile,
before it writes anything. An archived store's config, hooks, info and
alternates are never restored. This release doesn't put deployment state
back yet: the record and the store are left out, which the daemon logs
(archived objects pass through `.xbin/restore/`, a restore's transient
staging area), so a tile restored where none stood comes back with plain
live reload. When the archive lists deployment archives, the restore puts
their data back too, and its answer names them (`"deployments":
{"restored": [...], "skipped": ["<name>: <why>"]}`).

## Offload — the same path, plus deletion

Offload composes what's above: **stop → back up → verify → remove**. Nothing
is deleted until the archiver has confirmed the PUT (`archive before offload
failed (nothing removed)` is a real error string, and the invariant it
states is the design). A manager tile whose sandboxes hold state (an
upper, a disk or a snapshot) can't be offloaded yet — **409**, nothing
archived: a backup doesn't carry that state, and offload never drops it.
Delete the sandboxes first (their manager, or the admin console). `offloaded` removes the scope's resource data (files
and kv buckets — encrypted file resources are archived but their
`data/resources-enc/` volumes stay on disk); `offloaded-full` also removes the terminal layer — its
live sessions are ended first, and one that won't end fails the offload
after the archive, with nothing removed — and the source subtree — keeping
just `xbin.json`/`scope.json` so the tile stays
listed, renders its "offloaded — restore to use" placeholder, and remains
restorable from the admin tile. Re-enabling an offloaded component *is* a
restore of the latest version (LC-4: one archive path for everything), and
answers what that restore left out, as `POST /restore` does (`dataErased`,
`dataMissing`, `unreadable`, the deployments restored or skipped). The tile
is marked as offloaded before the first byte goes, so one that xbind was
stopped in the middle of comes back whole in the same way. While it is
offloaded nothing backs it up: its archives are the tile, and a newer one, of
what is left here, would take their place. Its schedule passes it over, and a
backup by hand is refused (409). Offloading a tile with tile deployments archives every deployment's data
before removing anything; beyond `main` it frees the kv data, and file
resources stay on disk.

## Deleting a tile (D351)

Deleting is not offload: it needs **no archiver**, and nothing is destroyed
when it happens. A tile manager — a workspace admin, the tile's
user-owner, an admin of its owning org — deletes a tile in their own
session, typing its path (`POST /api/xbin/tiles/delete`; a tile's backend,
frame, terminal or agent session, cron, bus and the workspace agent never
can). In order, each step written into the delete's journal first:

1. the tile is disabled, so nothing starts it again; every deployment's
   backend and every person's partition stop, its tile sandboxes stop, its
   terminal and agent sessions end (their transcripts saved), its scheduled
   agent jobs leave the scheduler; no new session opens on it meanwhile;
2. its encrypted volumes are unmounted and held;
3. everything bound to it, and its own bindings, are **unbound**; every
   grant naming it, either way, is **revoked**; its people's entries, its
   cron jobs, bus subscriptions, backup schedule, agent level and limits
   are taken out — each recorded;
4. every store xbind keeps under its path or a key of it **moves by rename**
   into the holding area `data/deleted/<id>/` (`.xbin/deleted/<id>/` for
   `.xbin`'s stores when `.xbin` is another filesystem): its source and
   `.git`, its scope's data, kv buckets (copied, still sealed, then
   dropped), vaults, deployments and checkpoints, people's partitions,
   terminal layers, builds, logs, prefs, agent history and jobs, PRs, its
   import, its backup keys. Each move is one rename: a delete costs the
   same for a tile of tens of gigabytes;
5. its names are released: **the path is free at once**, and a new tile
   there starts with nothing of the old one — no kv bucket, vault, data,
   layer, history, lifecycle row or backup key, and none of its archives
   in `GET /backups`.

A failure before the commit undoes every step, newest first; a boot that
finds a delete left open undoes it, and says so (`/alerts` kind
`tile-delete`). After the commit nothing rolls back.

Until the wipe — due 7 days after the delete, or at once when a workspace
admin asks (a second typed confirmation), later when one postpones it —
**restore** puts the tile back in place
(`POST /api/xbin/tiles/deleted/{id}/restore`, an admin or one of the
managers it had): the reverse moves, its rows, its jobs (on as they were),
its names, the lifecycle state it had. What was unbound is offered back,
never applied: each binding and grant is re-applied through the usual
routes, as the restorer, under their checks. A restore is refused while
the path, its names or one of its stores' places is taken; delete the tile
that took it first.

What a delete never touches, and every record says so: people's homes and
the fresh homes made for the tile (theirs); data it stored in other tiles
through their APIs (theirs); archives made before backups were sealed (no
key erases them). v1 refuses, with nothing done, a tile holding other
tiles, an offloaded one, a store on another filesystem than the holding
area, and an act under way on it; system components, the chrome and the
essential tiles are never deleted. `POST /restore` (a backup's) of a
deleted tile's path is refused while its record exists and no tile stands
there: what is held is newer than any backup.

**The wipe (D352).** When a deleted tile's time comes, xbind wipes what
its record holds, keys first: its backup keys are erased (tombstoned, so
a restore of one of its archives says why it can't, and the archiver it
had is asked to drop every version sealed under them), each encrypted
volume's `gocryptfs.conf` is destroyed, then what the vault's own key
seals; from that point its data is unreadable whatever else happens.
Then its files are overwritten where that means something (ext4 or xfs
on a local spinning disk; never on btrfs, ceph, an overlay, tmpfs or a
solid-state disk, where the record says why not) and unlinked, both by
fixed tools in a throwaway sandbox that sees the record's holding root
alone. One line in `data/deleted/log.jsonl` keeps who deleted it, who or
what wiped it, when, and what was destroyed how; then the record goes.
A wipe that was already due when xbind started waits **24 hours** from
that start, its admins told at once (the owner's decision: someone who
counted on the week can still restore or postpone it). Each step is
journaled: a crash goes on forward, a failure is retried and said. Before
it, a workspace admin downloads the tile's **recovery archive** (a raw
tar, its data decrypted, optionally an age file encrypted to a
password); people's partition data is never in it — each person
downloads their own. docs/protocol/tile-wipe.md §The wipe says what it never
reaches.

**Where people do it.** In the shell, a tile's menu, **Admin ▸ Delete…**
(its managers; never offered for the chrome and the essential tiles): a
dialog that reads the preview first and shows, before anything can be
typed, why this tile can't be deleted (a system component, a tile holding
others, an offloaded one, an act under way) or what deleting it does —
what stops, every binding and grant unbound in both directions by name,
what is held and until which date, people's data in it (each person
downloads their own), what is never held. Then the tile's path, typed; the
red Delete button is never the focused one and never answers Enter. A
workspace admin may tick *Wipe now instead of in 7 days*, which asks for
the path a second time below what that destroys. After it the card leaves
every screen (its place kept, so a restore brings it back where it was)
and a notice with **Undo** stands for as long as the record does: Undo
restores the tile and re-applies every binding and grant the delete
unbound, as the person, saying what couldn't be. The admin console's
**runtime → deleted tiles** lists every record — tile, who deleted it and
when, the wipe's date and countdown, its state — with **Restore** (then
the bindings and grants, ticked, re-applied in one click), **Download…**
(the recovery archive: an optional password with *Generate*, shown once),
**Postpone…** and **Wipe now…**; `#deleted=<id>` opens one record. A
person whose partition a deleted tile holds downloads their own data from
Your partitions until the wipe. From a terminal: `bx tile delete |
deleted | restore | wipe | postpone | archive`. **Disable** stays the
lighter act: the tile leaves the listing, its terminals and agent sessions
keep working, and it is enabled again from the admin console's components
list (its *switched off* filter finds it).

## Scheduled backups (LC-5)

Schedules are **owner jobs on the existing cron engine**, persisted in
`data/backup-schedule.json` — `{component, schedule, retention}` with
five-field cron or `@every 24h` syntax (`bx backup-schedule apps/crm --every
24h --keep 7`). Each tick runs the standard backup, then prunes the
archiver's version list down to the retention count (the list is
newest-first; everything past `keep` is deleted through the same contract).
Retention `0` keeps everything. A sealed workspace's data archives go with
the main archives that name them (§Sealed archives). A tile deployment beyond the primary has
schedules of its own (`POST /api/xbin/deployments/backup-schedule`, admin,
stored with the deployment's files under `data/deployments/`), keeping the
last 3 archives unless told.

## Encryption interplay

Two rules connect this system to the vault barrier
([10-resources.md](10-resources.md)):

- **A tile whose encrypted state is inaccessible does not spawn.**
  `EncryptionHold` is composed into the runner's spawn gate alongside the
  lifecycle state: a sealed vault (kv values undecodable, volumes that can't be
  mounted) holds the backend rather than letting it run against missing or
  ciphertext data. A start mounts the file resources it gets before anything
  runs, and is refused where one can't be.
- **Backups and restores refuse while sealed** — both directions need the
  decrypted view, and every archive is sealed under a backup key the vault's
  data key wraps (§Sealed archives). Unseal first; the error says exactly
  that.

## Getting code in

Every road into the workspace converges on the same authority checks
([06-authorization.md](06-authorization.md)): the caller must be allowed to
**create at the target path** (admin, a user creating a tile they will
own, or a tile holding `xbin:writer` — clamped to the attributed human's
own rights), the path must survive the ownership path rule (reserved
names, other owners' scopes, leftovers of a removed tile — D82), and the
target must not nest with an existing component. Whatever a new tile's `uses` demands lands as **pending grants**
for the owner to approve — imported code never arrives pre-authorized.

| road | mechanics |
|---|---|
| **Builtin tiles** (`bx tile import`, Tile Manager) | A curated catalog embedded in the xbind binary (`tile.json` metadata: title, default path, version, changelog) — trusted like the binary itself, but *not* auto-installed (rung 1 of the sharing ladder). Import copies the files; installing under a non-default path rewrites the tile's *own* authored path in its text files (self-references, its scope's `res:` ids) and sets a unique Go module path — a Go backend ships as `go.mod.tile` (restored to `go.mod` on import) because `go:embed` skips nested modules. Cross-tile references stay intact. Never overwrites an existing component. |
| **Git import** (`POST /git/import`, Tile Manager "from git") | Any https/ssh/scp-style remote (local paths, `file://`, and git's `ext::` transports are rejected; URLs are option-injection-guarded). The UI first inspects the remote (default branch + version-sorted tags) so you can pick a ref. The clone keeps its `origin`, so updating later is `git pull`. A repo that isn't a component (no `xbin.json`/`index.html`) — or whose `uses` reference resources/components that don't exist — is **removed again and rejected**, not half-installed. |
| **Imported tile** (`POST /imports`, `bx import <source>`, the shell's "Import from git") | The tile's code stays a git repository's, or one folder of one ([imported-tiles.md](/docs/imported-tiles.md), D288–D291): its directory is empty, its `main` is pinned to a checkpoint of one commit, and nobody deploys other code onto it. xbind checks the repository daily, at a time of the tile's own, and installs a newer version once this workspace has seen it for the tile's wait (counted from the first sight, never the commit's date) and only while the repository still publishes it; a version that fails, or would switch the partition mode or use what doesn't exist, waits for a tile manager, who is told. An import with no `@ref` follows the repository's release tags when it has any. A change reaches `main` only through the repository; stop following makes it an ordinary pinned tile. |
| **Clone** (`POST /clone`, `bx`/manager) | Fork an existing component: copies the directory *including `.git`* (the fork stays related to its source history), rewrites whole-word occurrences of the old path (so `apps/x` never corrupts `apps/x2`), and commits the rewrite. Requires **read on the source** — attributed through element principals, so a manager-style tile can't be driven into source exfiltration. Vault secrets and resource *data* are deliberately not copied: a fork is a new app. |
| **Templates** (`POST /templates/new`, `bx template new`) | A template is a component carrying a `template` block in its manifest — a blueprint that never runs. Instantiation copies it (builtin or workspace template) and **strips the block**, producing a normal, independent component. Builtin templates are additionally materialized as read-only git repos under `.xbin/template-repos/` and served over dumb HTTP; each instance gets that repo as a **`template` remote**, so a builder pulls upstream fixes with `git fetch template && git merge` — the fork-upstream model, with the builder in control (D50); the instance's `xbin.json` merges by keys, through a merge driver xbind names in its repo ([03-components](03-components.md#templates-blueprint-components)). |

## Keeping code fresh

Builtins are copied once and then **owned by you** — so updates can't be
blind overwrites. The updater (D49) records
**provenance at install time**: an origin marker (`.xbin/builtins.json`)
plus a full **base snapshot** of the installed form (`.xbin/builtins/<id>/`)
for every imported tile and every scaffold component seeded at `xbind init`.
Content hashes decide whether an update exists at all (BU-1); when a newer
embed ships in an upgraded xbind, each file is classified by a three-way
comparison — base / yours / theirs:

| status | meaning | on apply |
|---|---|---|
| `clean` | upstream changed, you didn't | fast-forward |
| `user` | you changed, upstream didn't | kept |
| `new` / `removed` | added/removed upstream | added / removed (if unmodified) |
| `conflict` | both changed | **merge** leaves `git merge-file --diff3` conflict markers to resolve |

Apply modes: **replace** (take upstream wholesale, discarding local edits)
or **merge** (per-file three-way); **pin** mutes offers for a unit. A tile
that exists at a builtin's path *without* recorded provenance is "adopted" —
no trustworthy base, so any divergence is a conflict and merge is refused in
favor of replace-or-hand-diff. No mode touches a manifest's `partition`:
each `xbin.json` keeps its installed value (present, absent or its list),
and the answer notes where upstream asks otherwise — only a deliberate
edit requests a partition mode switch ([partitions](../partitions.md)).
An update reads and writes a tile's files as the files at their paths: a
symbolic link, a FIFO or a directory where a file was, or a file in a
component nested in the unit that it doesn't ship, is never followed, read
or written through — it lists as a conflict that says why, and only a
replace puts upstream's file in place of a link or a FIFO (and says so).
What an update leaves alone keeps its recorded base: the update stays
offered for those files only. A merge writes each file only while it is
what the merge read, so an edit made meanwhile stops it there, said; files
keep their permission bits. A **pr** proposal's merged close (a person's call,
never the tile's own code) records the files that then contain the
update's changes (it doesn't parse code; a tile's writers can undo a
change afterwards, which then lists as a local edit); the update stays
offered for the rest.
Template *instances* are deliberately never tracked here: they're forks meant to diverge, served by the `template`
remote instead. A builtin xbind stops shipping is **retired** (`devbox`,
2026-09-27): copies already imported are left alone and no longer offered
updates, and importing it again answers 410 with what replaces it.

Underneath all of this sits the versioning substrate: **each component is
its own git repo** (created/migrated idempotently at startup and after
structural changes), with the workspace root a repo as well for layout-level
files (D2: auto-init, `.xbin/`/`data/` ignored, xbind never auto-commits —
committing is the agent's/human's act, CM-2). Per-component repos are what
make a component *installable, forkable, and updatable as a unit* — import
is a clone, a fork keeps history, backups carry `.git`, and template updates
are ordinary merges.

Finally, the platform's own upgrade contract is documentation, enforced as
process: every builder-visible xbind change lands a
[/docs/changelog.md](/docs/changelog.md) entry in the same commit, and
breaking changes add a migration note under `/docs/changes/` — the first
thing to read (or have an agent read) after upgrading the daemon.

## Surface summary

| action | API | CLI |
|---|---|---|
| set state | `POST /api/xbin/lifecycle {component, state}` | `bx enable\|disable <c>`, `bx offload <c> [--full]` |
| delete, restore | `GET /api/xbin/tiles/delete-preview?tile=`, `POST /tiles/delete {tile, confirm}`, `GET /tiles/deleted`, `POST /tiles/deleted/{id}/restore` | `bx tile delete <c> [--wipe-now]`, `bx tile deleted`, `bx tile restore <id\|c>`, `bx tile wipe\|postpone\|archive <id>` |
| back up now | `POST /api/xbin/backup {component}` | `bx backup <c>` |
| list versions | `GET /api/xbin/backups?component=` | `bx backups <c>` |
| restore | `POST /api/xbin/restore {component, version?, file?}` | `bx restore <c> [--version v] [--file path]` |
| schedules | `GET/POST /api/xbin/backup-schedule`, `DELETE ?component=` | `bx backup-schedule <c> --every 24h [--keep N]` |
| archiver binding | `POST /api/xbin/bindings` (`@archive`) | `bx bind '*' @archive=<tile>` |
| catalog / import | `GET /api/xbin/builtins`, `POST /builtins/import` | `bx tile ls`, `bx tile import <name> [as <path>]` |
| updates | `GET /builtins/updates`, `POST /builtins/update {id, mode}` | `bx builtin updates`, `bx builtin update <id> [--replace\|--merge\|--safe\|--pr]` (`--safe`: merged when clean, else filed as a proposal — never a lost edit, D248) |
| templates | `GET /templates`, `POST /templates/new` | `bx template ls`, `bx template new <source> [as <path>] [--no-partition]` |
| fork / git | `POST /clone`, `GET /git/remote-info`, `POST /git/import` | Tile Manager UI |

Everything above is admin-gated except setting the state, deleting and
restoring (a tile's managers, above), catalog/template *listing* (any
authenticated principal) and the template git repos (readable by any
principal — they're embedded, identical-everywhere sources with no
secrets). All of it is driveable from the admin tile's **backup** tab and
the Tile Manager.
