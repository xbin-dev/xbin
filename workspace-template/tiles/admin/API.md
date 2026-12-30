# tiles/admin

The workspace admin console. It exposes no API of its own; it *consumes*
xbind's admin-capable endpoints using the `xbin:admin` capability
(declared in `uses`, pre-granted in the workspace manifest).

## What it needs

`xbin:admin` — a grant on the reserved target `xbin`. This is the
heaviest capability in the system: it can read every element's vault
secrets and add/revoke any grant. Granting it to an element is equivalent
to trusting that element as the owner for administration. It is shipped
pre-granted only to this tile.

## Tabs

The router (`admin.js`, `GROUPS`) and one element per tab under `tabs/`
(docs/maintenance.md → "The admin console's tabs"):

- **runtime** — *components* (the tile roster: owner, runtime, state —
  every state badge one width, a pending retry's words in its title and
  the expanded row — how each backend is sandboxed (VM, namespace or
  host), exposes, vault, created, last change, lifecycle; a control row
  filters it by owner, state, runtime, sandbox and text and orders it by
  name, state, runtime, owner, created or last change, all kept in the
  hash, `#components/org=org%3Asales&sort=-changed`; a row opens to what it
  uses and what uses it, each a link to that row, who can reach it and the
  backend's sandbox, process, namespaces and egress; code & history
  drill-in; D323), *resources* (two tabs, `#resources` and
  `#resources/tab=brokered`: live usage — host health, how near the server
  is to its ends (a gauge each for people's instances at once, backends,
  encrypted volumes, requests a minute and the backends' memory: now, the
  highest of 30 days as a mark, the limit as the end; `GET /capacity`,
  nothing on an xbind without it), the active
  sandboxes, workspace totals, live per-tile stats and, under them, the
  running sessions on several tiles with theirs (`stats.several`, D441:
  in no tile's use and not in the totals) — and the brokered
  resources by type, every column sortable), *sandboxes* (every sandbox
  xbind runs — backend generations, terminals, agent sessions, tile
  sandboxes — with the host's isolation and VM health, the VM budget per
  tile, the VM policy editor, the active sandboxes and the aggregate
  figures — by class, state, isolation and org, the memory in use, the
  oldest — each a filter of the listing (`#sandboxes/cls=terminals`), the
  listing sortable and, past 100 rows, folded by tile or org; the sessions
  on several tiles are a group of their own, *Multi-tile*, first however the
  listing is grouped, found by each of their tiles, their VMs under it in the
  budget; **Stop** on every terminal's and agent session's row ends it, asked
  once; VM disks and
  what the sandbox layer refused or failed at; D112, D323, D441). The *active
  sandboxes* chart, on resources and sandboxes alike, counts the running
  sandboxes in three classes — apps, terminals, sub-sandboxes — now and
  over a range picked beside it (3 min of the 2-second series; 1 h, the
  default, or 24 h of the minute series xbind keeps from its start —
  `stats.active.long` / `active.long`, its points with `?long=1`, asked
  for at most once a minute; the range in the hash, `range=24h`), with the
  peak of the range's total. The charts are `<bx-chart>`s
  (`/vendor/bx-chart.js`, D389), one cursor a tab: the pointer over one, or
  ← → with it focused, puts a line at that time on every chart of the tab —
  on resources the active sandboxes, the workspace totals, each tile's
  cells and its opened row — each saying its value then, the one under the
  pointer with a tooltip; on an xbind without the module they are drawn as
  before; *deployments* (every tile
  with a deployment record: its primary, 🛡 protection, live reload, its
  deployments and the last deploy; protect / unprotect the primary,
  reassign it behind the terminal window's loud confirmation, deliveries
  and alwaysOn per non-primary deployment, and ⇈ to the tile's Deployments
  panel for everything else — see *Tile managers' acts* below),
  *partitions* (tiles that keep each person's data apart: their mode and
  any request, people's metadata rows — never what a partition holds —,
  Keep / Switch…, reviewed code only, limits, stop / reset / restore of a
  person's partition, personal-bind records, orphans and their purge, the
  mode history; docs/partitions.md §Operating people's partitions),
  *deleted tiles* (D351: every deleted tile xbind holds until its wipe —
  the tile, who deleted it and when, the wipe's date with a countdown, its
  state: scheduled, waiting 24 hours after a start that found it overdue,
  wiping, failed with why; **Restore** in place, then the bindings and
  grants the delete unbound as a ticked checklist re-applied in one click;
  **Download…** the recovery archive — an optional password with
  *Generate*, shown once, never kept by xbin; a GPG key where the route
  takes one — through the browser's own download; **Postpone…** 1–30
  days; **Wipe now…**, the red confirmation with the path typed; live
  through `deleted-tiles`; `#deleted=<id>` opens one; docs/protocol/tiles.md
  §Deleting a tile), *backup*, *cron*. The components list's *lifecycle*
  filter (and its *switched off* count) finds the disabled and hidden tiles
  the shell no longer lists, each with **enable**. The sandboxes tab labels a person's partition instance, their
  sessions (without names) and their terminal disks.
- **user management** — users, sign-in (SSO, tokens), browser sessions,
  organisations (and the workspace policy ceiling and defaults),
  permission sets, network sets, the access map.
- **vault** — every vault's secret names (never a value); a search by
  tile, org or key name; seal/unseal/rekey; set/rotate/delete.
- **binding** — roles, grants (approve/revoke/add), interface providers,
  binding wiring.
- **ingress** — endpoints, services / expose.
- **workspace** — branding; the xbin app's native-runtime switch, its
  phone notifications (D396: *Send notifications to phones* on and off —
  `PUT`/`DELETE /push/config` — with the relay, who turned it on or off and
  when, the key's check, the registrations, the counts and the last
  errors; nothing on an xbind without the route), its iroh tunneling and
  the devices per person;
  *settings* (D180) — every workspace setting, by topic: terminals (base
  auto-update, D175) and partitioned tiles (asking each person before
  another partitioned tile uses their data; credential resets waiting for
  the person). Against an older xbind it reads what that one has (v0.3.66:
  the partitioned tiles' switches through `/workspace-policies`) and says
  what it lacks; the old `#terminals` and `#policies` links open it.

## In the xbin app

`native.js` (its words: `native/model.js`) is what an admin does with a phone
in hand: **Waiting**, what needs a decision (people asking for a tile, tiles
asking for a grant; a grant over the workspace itself, `xbin` or a `cap:`, is
approved on its own screen and asks once more), what is down with the line that
says why and the end of its log, and the workspace's alerts; **Tiles**, switched
off and on; **People**, invited, switched off, signed out everywhere;
**Updates** of builtin tiles, applied where nothing local is lost (`mode:
safe`), else filed as a proposal. Approving, switching off and updating are the
page's own calls with the same grant: the view can do nothing the page can't.
Every other tab is the page, in the view's ⋯. Addresses: `#now`,
`#tiles[=<path>]`, `#people[=<id>]`, `#updates`; a link to another tab
(`#orgs`) offers it. `card.js` is the card on a mobile screen.

## Endpoints used

All under `/api/xbin`, gated by owner-or-`xbin:admin` unless
/docs/protocol.md says otherwise: `/auth-overview`, `/runtime`, `/capacity`,
`/sandboxes`, `/term/sessions/<id>` (DELETE alone: Stop), `/vm`, `/vm/policy`, `/alerts`, `/access`, `/access-matrix`,
`/access-requests`, `/lifecycle`, `/components`, `/code/tree`,
`/code/file`, `/git/log`, `/git/diff`, `/backup`, `/backups`,
`/backup-schedule`, `/restore`, `/cron/jobs`, `/users`, `/owner`,
`/impersonate`, `/sessions`, `/devices`, `/auth-settings`,
`/auth-rotate-token`, `/orgs`, `/policy`, `/defaults`,
`/permission-sets`, `/net-sets`, `/vaults`, `/vault/<c>/<k>`,
`/vault-status`, `/vault-seal`, `/vault-unseal`, `/vault-rekey`,
`/grants`, `/bindings`, `/ingress`, `/branding`, `/native-runtime`,
`/push/config` (workspace → xbin app, D396), `/workspace-settings`, `/workspace-policies`, `/partitions/edges`,
`/deployments`, `/deployments/protect`, `/deployments/primary`,
`/deployments/deliveries`, `/deployments/always-on`, `/partitions`,
`/partitions/mode`, `/partitions/reviewed`, `/partitions/limits`,
`/partitions/stop`, `/partitions/reset`, `/partitions/purge`,
`/partitions/binds`, `/partitions/backups`, `/partitions/restore`,
`/llm`, `/llm/config`, `/llm/upstreams/<name>` (+ `/test`), `/llm/quotas`,
`/llm/usage`, `/llm/v1/models`, `/logs`, `/builtins/updates`, `/builtins/update` (the app's view), `/llm/setup/dismiss` (workspace → LLM, the
users and organisations tabs' quota rows, the setup card; D226).

The partitions tab reads and acts as the person who opened the console,
like the deployments tab below — not with the tile's `xbin:admin` grant:
xbind lists people's rows, totals, orphans and the mode history only when
that person is an admin, and judges each act as theirs (a mode decision
needs a manager of the tile; the limits, a reset of someone else's
partition, a restore, the purge, a personal bind's removal and reviewed
code only an admin).

## Tile managers' acts (the deployments tab)

Protect, unprotect, reassign the primary, deliveries and alwaysOn are tile
managers' acts. The admin tile's frame does them **as the person who
opened it**, not as the tile (D127m;
docs/auth.md §Tile deployments): xbind judges that person — the tile's
owner, its org's admins, or a workspace admin — so an admin manages every
tile and anyone else only what they manage in their own session. The
`xbin:admin` grant alone manages nothing, a view-as session is read-only,
and the admin tile's terminal and agent sessions are refused like any
tile's. Every other deployment act (code moves, edges, data, vault copy,
limits) is in the tile's Deployments panel, which the tab's ⇈ opens
(the `xbin:open-deployments` message, docs/protocol.md). New in an existing
workspace after `bx builtin update scaffold:tiles/admin`.

Revoke the grant to disarm it. Nothing here works for an unprivileged tile.
