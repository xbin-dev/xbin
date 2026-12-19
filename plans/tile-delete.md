# Deleting a tile: the holding area, unbinding, restore

> Status: **live** — phases 0 and 1 of the tile-lifecycle programme are
> built on branch `nx/tile-delete`, the wipe (D352) on `nx/tile-wipe`, the
> surfaces on `nx/tile-ui`, the workspace agent's proposals (D353) on
> `nx/tile-agent`. The decision text
> below is this stream's; the coordinator folds it into `DECISIONS.md` at
> merge (then this page keeps the design and drops the definitions).

The owner's request (2026-12-16): disable and delete become first-class acts;
delete disables the tile and unbinds related tiles at once, keeps its data for
a week, recoverable from the admin UI, then wipes it (keys first, shredded
where that means something); no backup destination is needed; an admin can
wipe at once; the workspace agent may only propose either, behind a very red
approval.

## Decisions

- **D351 — Deleting a tile: the holding area, unbinding, restore.** A
  switched-off tile (`disabled`, `hidden`) leaves every listing the shell
  draws and every screen's card, for everyone; a screen keeps its place; its
  terminals and agent sessions keep working; a direct URL to its page is
  xbind's own switched-off page (phase 0, the owner's ruling of
  2026-12-16). Deleting a tile (phase 1) is a person's own act — a tile
  manager in their own session, with the tile's path typed — that moves
  every per-tile store aside by rename into the holding area
  `data/deleted/<id>/`, unbinds and revokes everything naming the tile
  (recorded, so a restore offers it back), and frees the path at once: a
  new tile there inherits nothing. Until the wipe the tile is restored in
  place by the reverse moves. Details: the sections below.
  *The restore's offer is judged for the person restoring (2026-12-17,
  after the real-model run):* each offered binding and grant carries
  `may`, and when not, `why` and `needsAdmin` — computed by `bindingCheck`
  and `grantCheck`, the checks `POST /bindings` and `POST /grants`
  themselves run, and those routes stay the gate. Clients re-apply only
  what the person may and list the rest apart, never ticked; the delete's
  preview says before the delete what only an admin could put back.
  `/xbin/deleted` is xbind's own page of the deleted tiles a person may
  see, for a manager who cannot open the admin console; notices and words
  name a place their reader can open. Rejected: an apply step inside the
  restore route (a second gate); a second copy of the binding rule;
  opening the admin console to managers.
- **D352 — The wipe and the recovery archive.** A deleted tile's held
  data is wiped when its record falls due — 7 days after the delete, at
  once when a workspace admin asks, later when one postpones it (1–30 days
  a time) — by one service with one timer over the records (one listing of
  `data/deleted/` a pass, never a walk). **A wipe that was already due when
  xbind started waits 24 hours from that start** (the owner's decision),
  its admins and managers told at once (important). The wipe begins with
  a compare-and-set (deleted → wiping, under the record's lock: of a
  restore, a postpone and a wipe racing, one wins whole) and then nothing
  goes back. **Keys first** (the owner: "should remove encryption keys to
  that tile"): its backup keys tombstoned and destroyed and the archiver
  bound at the delete asked to drop every version sealed under them (its
  archived backups are unreadable: the owner confirmed), each encrypted
  volume's `gocryptfs.conf` destroyed, what the vault's own key seals
  removed — from then on the record says its data is unreadable
  (`keysGone`). **Then the held trees**: overwritten once where the
  holding root's filesystem makes it mean something (ext4 or xfs on a
  local spinning disk; the record says why not everywhere else), then
  unlinked — both in `internal/confine`, a throwaway sandbox that sees
  that holding root alone, fixed tools in the directory as it was opened.
  Journaled step by step; a crash goes forward; a failure is retried with
  backoff and said (alert, an important waiting notice). When it ends one
  line in `data/deleted/log.jsonl` says who deleted it, who or what wiped
  it, when, and what was destroyed how; the record goes. Before it a
  workspace admin downloads the **recovery archive** — a raw tar, its data
  decrypted, streamed from confined tars of the held tree, optionally an
  age file encrypted to a password — through a one-time link; people's
  partition data is never in it (each person downloads their own, `part:
  "mine"`). People are told through their inbox at the delete, a day
  before, on the 24-hour wait, on a failure and after the wipe. Details:
  §The wipe below.
- **D353 — The workspace agent may propose disabling or deleting a tile;
  only its person's approval of that line does it.** Two plan line kinds,
  `tile.disable {tile}` and `tile.delete {tile}` — words until the person
  approves the line on xbin's own review, inside a red frame with hazard
  bands saying DANGER ("very red, danger danger danger wrapped around
  approval dialog", the owner); then xbind makes the act as that person
  through the routes their own click uses (`POST /lifecycle`, `POST
  /tiles/delete` with the path they typed), so who may is the routes'
  rule. The delete and lifecycle routes still refuse every delegate. Such a
  line is never preticked and is chosen only by its own confirmation (the
  path typed; a tick naming the tile for a disable), always with a recent
  sign-in, never from a notification or a quick allow, never asked of an
  admin; a moved preview is described anew and asked again. A plan deletes
  at most one tile (the coordinator's default), never one it makes; "wipe
  now" is no kind and no field. Details: §The workspace agent's lines,
  below.

  *The agent knows its person's role (2026-12-17):* `GET /delegate/state`
  says `admin`, and the agent's context says it by role; a danger line
  says whether its person manages the tile; no plan line enables or wipes
  a tile, and the agent offers neither. Rejected: role rules in the
  stable prompt (its byte budget).

## Where it lives, and why

- `internal/tiledelete` — the holding area alone: the record and its
  journal (`Record`, `Step`), the per-record lock with compare-and-set
  transitions (`Area.Transition`), the area's log, and the one mover
  (`Mover.In`, `Mover.Out`) every rename goes through. It imports nothing
  of xbind's, so it is tested alone (escapes, races) and the wipe (D352)
  builds on it.
- `internal/broker/tiledelete*.go` — what a tile's stores are and how
  each is moved: nearly every store's owner is broker state (the cron and
  bus engines, the vault, the namespaces and their gates, the partition
  planes, the tile-names table), so the registry of stores, the steps, the
  routes, the preview, the restore and the boot's settling sit beside
  them. The planes outside the broker are reached through
  `TileDeleteHooks` (boot): the agent jobs service (`Forget`, `Adopt`) and
  the deployments plane (`ForgetForDelete`, `ReadmitAfterDelete`, `Paths`).

## The record (`data/deleted/<id>/record.json`)

`<id>` is `d<UTC time>-<8 hex>`, never derived from the path. Fields:
`schema` (1), `id`, `tile`, `state` (`deleting | deleted | restoring |
failed`), `at`, `by {user?, owner?, via, at}`, `committed`, `wipeAt`
(committed + 7 days, or committed when `wipeNow {by}` asked it at once),
`overdueSince` (the wipe's, D352), `owner`, `managers` (who may restore
besides admins), `lifecycle` (its state before, "" enabled), `rootsScope`,
`holds` (its holding roots), `journal` (`[{n, op, store, from?, to?, data?,
done, undone?}]`), `partitions` (people whose partitions are held),
`backupKeys` (held key ids), `archiver` (bound at the delete), `volumes`
(held encrypted roots), `unbound {bindings, grants, admin?}`, `kept`,
`restore {by, error?}`, `error`, `told`.

## The steps

Each is journaled before it runs (`done: false`) and after (`done: true`);
a rollback undoes every begun step newest first, idempotently.

1. `lifecycle` — the tile disabled (its previous row in the step).
2. `stop` — every deployment's backend, people's partitions, tile
   sandboxes, terminal and agent sessions (sub-paths' too). The delete's
   hold (the partition switch's, `beginSwitch`) refuses new sessions and
   spawns.
3. `jobs` — its agent jobs out of the scheduler's memory.
4. `unmount` — main's volumes under its write gate, every deployment's and
   partition's namespace held (`holdNS`), unmounted, kv closed. Provision
   and the mounts skip the scope meanwhile (`scopeHeldForDelete`), and at a
   boot before the record is settled (`holdOpenDeletes`, before the boot's
   first rescan). A mount or a volume-type record asked once the act is
   over, from a view taken before it (a provisioning pass that listed the
   scopes, a start past its gate), is refused too: the scope is no longer
   registered (`volumeGate`), so nothing is made at the deleted tile's
   places. A backup's restore of the tile's own archive is an act for the
   scope, not a view: it takes the scope's names first and may come before
   any scan registered it (a fresh workspace, a tile removed long ago), so
   only the hold refuses it (`actVolumeGate`).
5. `registrations` — its deployments' and partitions' cron and bus rows,
   its partition mode record and ledgers, out of memory. From the act's
   start to its end (a restore's too) no rescan decides or records the
   tile's partition mode (`tileMoving`): it keeps the mode the registry
   has, and the act's own settling decides it once the record is back.
6. `deployments` — the plane forgets it in memory.
7. `rows` — one step a shared file: `workspace` (grants either way,
   bindings both ways with their caps, interface instances, ingress hosts,
   lifecycle: one `MutateWorkspace`, removed only while still what was
   recorded), `users` (owner, user and org entries, default visibility,
   chrome approval, access requests and cooldowns: one write),
   `cron`, `bus`, `backup-schedule`, `agent-levels`, `tile-limits`,
   `partition-limits`.
8. `kv-copy`, `kv-drop` — its buckets copied, still sealed, into
   `data/deleted/<id>/kv.db`; then dropped from `data/kv.db`.
9. `sandboxes` — tilesbx parks them (definitions and state).
10. `move` — one step a path, `Mover.In` (see the stores below).
11. `move source` — the tile's directory, last.
12. `unregister` (a rescan), `names` (released).
13. The commit: `deleted`, `wipeAt`. Then the events.

## The stores, and how each is moved (`deleteStores`)

By rename into `<hold>/tree/<path>`: `data/vault/<CK>.json`,
`data/vault/.deployments/<TK>/`, `data/vault/.partitions/<TK>/`, its backup
keys (`data/vault/.backup-keys/<id>.json`, the ones naming it),
`data/resources(-enc)/<SK>/` and `data/resource-types/<SK>/` (a tile owning
its scope's main data), `data/resources-enc/.deployments|.partitions/<escS>/`
and their resource-type records, the deployment state the plane names
(`data/deployments/<TK>.json` and `<TK>/`, `data/checkpoints/<TK>.git`,
`.view.git` and its siblings, `.xbin/deploy/<TK>/`, `data/imports/<TK>.json`,
`.xbin/imports/<TK>.git`), `data/partitions/<TK>/`, `.xbin/partition/<TK>/`,
`.xbin/term-part/<TK>/`, `data/agent-history/<home>/<CK>/` and
`.partitions/<pk>/<TK>/`, its jobs' files, `data/prefs/<user>/<CK>.json`,
`<DirKey>.json` and `.deployments/<TK>/`, `data/prs/<CK>/`,
`data/backup-refs/<CK>.json` and `partitions/<CK>.json`, `.xbin/env|build|
cache/tile/<CK>`, `.xbin/log/<CK>.log`, `.xbin/term/<CK>` and its
directories' layers (each held while it moves), the source.

`TestDeleteStoresCoverEveryStore` fails for a store named by the
registry's lists (`NameStorePatterns`, `RuntimeStorePatterns`), the
deployments plane's `Paths`, the partition switch's wipe hooks or this
inventory without an entry here.

**Left in place, said:** people's consents naming the tile (the scan that
finds a partitioned tile gone drops them, as it always did: a restore
doesn't bring them back) and personal binds naming it (kept; a creation
at the path drops them, as it always did); the sandbox policy's override
for the tile (`.xbin/sandboxes/policy.json`); a builtin's provenance naming
the path (`.xbin/builtins.json`); agent history of sessions opened in the
tile's sub-directories (keyed by the sub-directory, found only by a walk);
standing approvals (ended by the scan, as on any removal); screens'
layouts, push mutes, metering history and audit logs (people's and the
workspace's records). Homes and fresh homes are never touched.

## Who may (where each refusal is enforced)

`deletePerson` (broker `tiledelete.go`) refuses, for every route, a
principal with a component (a tile's backend, frame, terminal or agent
session token, cron, bus — for listing and restoring the admin console's
frame alone stands in for its person, `AdminFrameDriver`), a delegate
(`Agent`, `Via: delegate`), view-as, and one naming no person. The routes
then ask `IsAdmin || mayManageTile` (delete, preview) or `IsAdmin ||
recorded manager` (list, read, restore); `wipe: "now"` asks `IsAdmin` and a
second typed confirmation. The gates before the handler say the same: the
delegate class `dNever(neverDelete)`, the deployment class `PrimaryOnly`,
the partition class `GlobalOnlyRefused`. `TestDeleteWhoMay` is the table.

## The workspace agent's lines (D353)

Phase 4 of the programme. Built in `internal/delegation/tileline.go` (the
kinds, `TileOf`, the plan line's context), the broker's `tileline.go` (the
two previews, from the delete's own preview and the lifecycle's facts),
the server's `changeset_danger.go` (the plan's rules, the approve's rules,
the fresh preview, the act with the plan line on its context, what the
agent reads), and on the web `agent-danger-words.js` (the rules and words)
and `agent-danger.js` (the frame) in `bx-agent-changes.js`.

- **Who:** a line on a tile the person manages (its user-owner, the owning
  org's admin) is personal; on another's tile, for a workspace admin, an
  admin's line; for anyone else blocked with the route's refusal — never
  `needsAdmin`, so never sent to the admins: deleting someone else's tile
  is not a thing a person asks the admins for through their agent.
- **Refused as a proposal (400):** a system component, a workspace agent,
  the chrome and the essential tiles; arguments beyond `{tile}`; a second
  `tile.delete`; one tile twice; a tile the same plan creates or imports,
  or one inside or around it, whichever line comes first (a blocked
  creation counts: `PlanTargetOf` reads its path from its arguments).
- **Blocked:** the delete's own refusals, a tile switched off already (a
  disable), a tile not there or hidden from the person (one sentence).
- **The approve:** `confirm {"<n>": "<tile>"}` for each chosen line (409
  `confirm` otherwise — an approve-all included, nothing applied), the
  step-up always, `knows` naming the kind while the set holds such a line
  undecided whatever is chosen of it (an older client can't approve past
  a line it can't draw), and the line described again: moved → stored as
  now, 409 `changed` + `danger`, nothing applied. At apply each line is
  previewed once more (stale, failed with the route's words).
- **The record:** `by` is the person, `by.plan {set, line, agent}`; the
  person's log row carries `ticket` and `line`; the daemon's audit line
  `plan`, `line`, `agent`. A delete line's `out` is `{id, tile, wipesAt}`.
- **The agent** reads the line, its reason, its outcome, `out` and
  `undoByHand` — never xbind's facts of the tile. Its prompt: such a line
  only when the person asked for the tile to go, never as a fix.
- **The review (web):** the frame (border, hazard bands top and bottom,
  static), the headline, xbind's facts, the agent's reason; no tick on the
  line; the path typed (a disable: "Yes, disable …"); the red button on the
  last such line, left, disabled (out of the Tab order) until confirmed,
  armed after 600 ms, never Enter's; Decline at the foot's end, the
  primary, and Enter's action from anywhere but a field or a control; a
  quiet "Apply N other changes — not this" that never takes a danger line;
  the results stay open and say where the tile is restored.

## Choices made here

- The admin console's frame may list and restore but never delete (the
  brief: never a tile's frame). The shell, a top-level page under the
  person's own session, is where a delete starts.
- Restore puts back what grants no authority (its own interface instances,
  ingress hosts, lifecycle, its people's entries; a default visibility or
  chrome approval only for an admin) and offers every binding and grant,
  both directions, for the restorer to re-apply through `POST /bindings`
  and `POST /grants`. A rollback puts everything back.
- A restore that can't finish (a place taken) moves what it took back into
  the area: the record is `deleted` again, with `restore.error`. A boot
  that finds a restore open does the same.
- `POST /restore` of a deleted tile's path is refused only while no tile
  stands there: a new tile's own backups restore.
- The kv copy is synchronous: bounded by the tile's own kv (values ≤ 1 MiB),
  never a walk; a background copy past a cap is left for later.
- v1 refuses, nothing done: a system component; the chrome and the
  essential tiles (`root`, `shell`, `tiles/…`); a tile holding other tiles;
  an offloaded one; a store on another filesystem than its holding root
  (one device probe a store); an act under way (a creation, delete or
  restore at the path, a partition switch, a backup or key erase).

## The wipe (D352)

**Where.** `internal/tiledelete` holds the acts on one record, alone and
tested alone: the schedule (`Due`, `WipeState`, `MarkOverdue`,
`PostponeBy`, `AskNow`), what an overwrite means where (`Viability`),
`CheckWipeTargets` (a record's own holding roots — `data/deleted/<id>`
first, `.xbin/deleted/<id>` only — its volumes under its own tree, key
ids), the key acts through descriptors (`DestroyVolumeKeys`,
`RemoveSealed`, `DestroyFile`, `RemoveHold`), the confined tree acts
(`Overwrite`, `Unlink`). `internal/broker/tiledelete_wipe*.go` is the
service, the steps (the backup keys' tombstones and the archiver live
there), the routes; `tiledelete_archive*.go` the archive;
`tiledelete_notice.go` the notices; `tiledelete_index.go` the paths a
deleted tile's 410 page answers for. `internal/agefile` writes and reads
age files (passphrase recipient) on `golang.org/x/crypto`.

**The record gains** `state: wiping`, `wipe {by, began, steps: [{n, op,
target?, done, note?, at?}], shred: [{hold, viable, why}], keysGone,
error?, failedAt?, failures?, nextTry?}` and `postponed: [{by, days, from,
to}]`; `overdueSince` is now set. The area's log gains `wiped` lines
(`deleted`, `began`, `destroyed`, `shred`).

**The steps**, each journaled before and after, each idempotent:
`prepare` (downloads cut, views unmounted, the empty directories its
volumes were mounted on removed), `backup-keys`, `volume-keys`, `sealed`
(then `keysGone`), `overwrite` per holding root, `unlink` per holding
root, `log`, `tell`; then the record. The order is the point: a kill
after any step leaves no moment with data removed and a key left
(`TestWipeKilledAtEveryStep`).

**Escapes** (each a test): a planted link (never followed: find -P, an
O_NOFOLLOW descriptor), a directory swapped for a link after the checks
(the confined run is in the directory as it was opened from the workspace
root with no link on the way; a holding root that became a link fails the
run, nothing done), a record naming another record's root or a path
outside the area (refused before anything, alerted), a hard link to a
file outside (never overwritten: one link only, checked by find and again
on the file the overwrite opens; unlinking it leaves the other name and
its content). The sandbox sees the holding root alone, read-write, no
network, with the file capabilities a tree of other sub-uids needs.

**Rejected.** Running the overwrite or the removal as xbind (a tree of
sub-uids and locked modes, and the rule: nothing as xbind on
sandbox-written data); `shred`'s own open (it follows a final link: dd
with `oflag=nofollow` instead); overwriting ciphertext whose key is gone
(adds nothing) or claiming "shredded" on copy-on-write, network,
overlay, tmpfs or solid-state storage; compacting `data/kv.db` to reach
the freed pages of the tile's kv values (a rewrite of every tile's kv:
said instead); a listing of the archiver to delete plain pre-sealing
archives (said instead); OpenPGP for the password (no library left in
`x/crypto`; a new dependency or a hand-made CFB+MDC for what age does
better on what the module has); restarting the 24 hours at every restart
(a daily restart would never wipe: a restart inside the grace keeps it,
one after it ended gives a new one).

**Defaults that are the coordinator's, not the owner's:** postpone (1–30
days a call, an admin's); the backoff (1, 5, 15 minutes, an hour, then 6
hours); the download link's 60 seconds; the archive's content and its
exclusions (people's agent conversations and preferences, the runtime,
the vault's values, pinned deployment trees); the age format and its
work factor (scrypt 2^18, the age tool's own); GPG recipients answered
501; a person with partition data seeing the record's tile, dates and
their own archive; the 410 page at a deleted tile's path; a timer wipe
that falls due during a download waits for it (a day at most) while a
wipe asked at once cuts it.

