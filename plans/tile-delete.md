# Deleting a tile: the holding area, unbinding, restore

> Status: **live** — phases 0 and 1 of the tile-lifecycle programme are
> built on branch `nx/tile-delete`, phase 4 (the workspace agent's
> proposals, D353) on `nx/tile-agent`; the wipe (D352) and the surfaces are
> other streams'. The decision text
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
- **D352 — The wipe (phase 2; not built in this stream).** A service with
  one timer wipes a deleted tile's held data when its record falls due:
  keys first, overwrite only where that means something, confined unlink,
  an audit line per wipe, a 24-hour grace for a wipe overdue at boot. This
  stream only records what it needs (see the record below); nothing here
  destroys data or keys.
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
   boot before the record is settled (`holdOpenDeletes`).
5. `registrations` — its deployments' and partitions' cron and bus rows,
   its partition mode record and ledgers, out of memory.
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
