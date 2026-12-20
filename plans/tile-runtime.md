# The tile window's Runtime view: a process manager for one tile

> Status: **live** — the contract of a build that started 2026-12-20
> (D384–D389) and what it became: the four parts are built and merged
> locally (2026-12-20); "As built" at the end says where they differ.

## The request

The owner (2026-12-20): "Tile Terminal/ide should have a section on tile
resources, runtime, with charts of tile resource use (over time, 1h/24h/30d),
including when tile is active, wakeups, chart of requests per
second/minute/hour (togglable, default to whichever is closest to ~10 per X
on avg), allow setting resource limits like in admin UI when the user is
permitted to do so, additionally should have a tree of active
sandboxes/processes (incl terminals) and if user is workspace admin, have the
ability to kill processes, view of current resources used by each process
(incl open FDs), list of top tiles that are making requests to the tile (incl
egress binds) and top tiles this tile is making requests to - just a
mega-sophisticated process manager for the tile." And: "would be nice if
charts in both the tile resource monitor and in admin panel had on-hover
tooltip + synced cursor showing usage at the highlighted point across all
charts".

## What exists (study of 2026-12-20)

- Per-tile cpu / memory / io / pids every 2 s for 3 minutes, in memory, only
  while someone reads (`internal/runner/stats.go`), served to admins by `GET
  /runtime`. Nothing is kept longer or across a restart (D215, D323 chose so:
  nobody had asked).
- Backend start, idle stop and crash are log lines. Cron keeps the last run
  only. The proxy counts nothing per tile and records no caller. The only
  per-edge counters are a non-primary deployment's refused / clamped.
- The sandbox registry (`internal/sbx`) knows each sandbox of a tile — kind,
  owner, cgroup leaf, first pid — and lists them to admins (`GET
  /sandboxes`). No route lists processes, none kills a pid, none stops main's
  backend.
- `<bx-limits view="section" tile=…>` is reusable as it is.
- One chart has a cursor (the admin tile's `active-chart.js`); every other is
  a bare SVG polyline. No chart module is shared.

## Decisions

- **D384** tile history — xbind keeps a tile's use over time in rollups.
- **D385** requests and peers — the proxy counts a tile's requests and who
  made them; egress through another tile is counted too.
- **D386** lifecycle marks — a start, a stop and a wake-up are recorded with
  their cause.
- **D387** processes — a tile's sandboxes and their processes are listed;
  a workspace admin can end one.
- **D388** the Runtime tool of the tile window.
- **D389** one chart component, its cursor shared by the charts of a view;
  the admin tile's charts use it.

Each worker writes its decision's full entry in `plans/DECISIONS.md` (what,
why, what was rejected) from this page; the ids are taken — use no other.

## Who may see and do what *(contract)*

- **See** a tile's Runtime (every GET below): a workspace admin, or a person
  whose level on the tile is **terminal** (`CanTerminalTile`) — the people
  who can open its terminal and IDE. Not elements, not delegates (agents) in
  this version (`dNo`), not the tile itself.
- **Limits**: whoever `<bx-limits>` already lets decide (D203). Unchanged.
- **End a process, stop or restart a backend**: a workspace admin
  (`Principal.IsAdmin`: a person; never a tile holding `xbin:admin`, never a
  delegate).
- **Other people's sandboxes.** A non-admin sees the tile's shared backend(s)
  and the sandboxes they drive themselves; every other sandbox is counted
  (`others`) and not described. An admin sees every sandbox; a personal or
  partitioned sandbox of another person keeps its owner and loses its name
  (as PD-09 has it for `GET /sandboxes`).
- **Command lines** can hold secrets. A process's `cmd` is given for the
  tile's backend(s) and for sandboxes the caller drives; for anyone else's
  sandbox only its name (`comm`) — to admins too.
- **Peers.** A peer tile the caller can't read by name is `{peer: "",
  hidden: true}` with its numbers.
- A partitioned tile's history and peers are the tile's totals (all
  partitions). Per-person breakdowns are not kept.

## History *(contract — D384, D386)*

New package `internal/tilehist`. Per tile, three rings of buckets aligned to
the wall clock (bucket index = unix / step):

| range | step | buckets |
|---|---|---|
| `1h` | 10 s | 360 |
| `24h` | 5 min | 288 |
| `30d` | 2 h | 360 |

A sample or a count is added to the current bucket of all three at once (no
cascade). A bucket holds: cpu (sum, n, max — cores, 1.0 = one core), memory
(sum, n, max — bytes), processes (max), io read / write bytes, egress tx / rx
bytes, requests, errors (5xx), request-duration sum (ms), active seconds,
wakes. A bucket xbind did not observe (it was down) is absent — `null` on the
wire, distinct from an idle tile's zeros.

- **Sampling**: one slow tick (10 s) samples only tiles that have something
  running (the sandbox registry says which: no listing, no walk), from the
  cgroup leaves the 2 s sampler already reads. A tile with nothing running
  costs nothing. The 2 s demand-driven sampler stays as it is.
- **Lifecycle**: the runner reports `start`, `stop` and their cause; a start
  that demand caused on a stopped backend is a **wake**. Causes: `request`
  (with the caller's peer key, below), `cron`, `bus`, `always-on`, `deploy`,
  `reload`, `retry`, `terminal`, `manual` — and for a stop `idle`, `crash`,
  `oom`, `stop`, `reload`, `deploy`. The last 200 marks a tile are kept.
- **Persistence**: `.xbin/hist/<CompKey>.bin` (the `24h` and `30d` rings and
  the marks; the `1h` ring is memory only), a versioned binary, written
  atomically at most every 10 minutes and only for a tile whose history
  changed, and at shutdown. Read lazily, the first time a tile's history is
  needed — never at boot, never by listing the directory. An unknown version
  or a damaged file is an empty history, logged once. Deleting a tile removes
  its file. Budget: under 40 KB a tile on disk.

```
GET /tiles/runtime?tile=<path>&range=1h|24h|30d
→ { tile, range, step, t0, n, now,
    since,                       // unix: when this tile's history begins
    series: { cpuAvg, cpuMax, memAvg, memMax, procsMax, ioRead, ioWrite,
              netTx, netRx, req, err, durMs, active, wakes },   // n numbers or nulls each
    marks: [ { t, kind: "start"|"stop"|"wake", cause, by? } ],   // in range, oldest first
    limits: { memBytes?, cpu?, pids? },                          // today's caps, for the charts' ceilings
    state: { running, since?, restarts?, lastRequest? } }        // now
```

## Requests and peers *(contract — D385)*

The proxy meters every request it forwards to a tile's backend: one count, the
status class, the duration, into the callee's history — and one **edge** from
the caller's **peer key**:

| peer key | who |
|---|---|
| `<tile path>` | another tile, through an interface binding (`X-XBin-From`) |
| `people` | a person's browser or app (never broken down by person) |
| `agents` | a delegate (a person's agent) |
| `cron`, `bus` | xbind's own deliveries |
| `xbind` | health checks and xbind's own calls |

Edges are kept in one bounded table (4,096 edges, the least recently seen
dropped) with counts per range in coarse rings (12 × 5 min, 24 × 1 h, 30 ×
1 d): requests, errors, bytes where known, last seen. `kind` is `api` for
these. **Egress** is an edge of `kind: "egress"`: a tile whose network goes
through a provider tile (the splicer counts connections and bytes per
consumer → provider), and a tile's own relay (`to: "internet"`: allowed,
denied, tx, rx). The table persists as one file, `.xbin/hist/edges.bin`,
under the same rules as a tile's history.

```
GET /tiles/runtime/peers?tile=<path>&range=1h|24h|30d
→ { tile, range,
    in:  [ { peer, name?, hidden?, kind: "api"|"egress", req, err, bytes?, conns?, denied?, last } ],
    out: [ … the same … ] }        // each: the ten largest, then one { peer: "other", … }
```

## Processes *(contract — D387)*

New package `internal/tileprocs`. For a tile, the sandbox registry's entries
(backends of every deployment and partition, terminals, agent sessions, tile
sandboxes), each with its cgroup usage and limits, and the processes in its
cgroup leaf: pid as the sandbox sees it (`NSpid`) and the host's, parent,
name, state, cpu (from two readings, kept per reader for 30 s), resident
memory, threads, start time, and **open file descriptors**. Only what xbind
can read of a sandbox's process without running anything in it; what it can't
read is `null`, never guessed. A VM's guest processes are listed only if the
guest agent can be asked without a new base image; else the sandbox says
`procsNote`. A sandbox with no cgroup leaf lists the descendants of its first
process.

```
GET /tiles/runtime/procs?tile=<path>
→ { tile, at, canKill,
    sandboxes: [ { id, kind, name?, deployment?, partition?, owner?, mine, mode, parent?, started, status,
                   usage: { cpu, mem, pids, ioRead?, ioWrite? }, limit: { mem?, cpu?, pids? },
                   procs: [ { pid, hostPid?, ppid, start, first?, name, cmd?, state, cpu, rss, threads, fds, uptime } ],
                   procsNote? } ],
    others: { sandboxes } }

POST /tiles/runtime/kill   { tile, sandbox, pid, start, signal: "TERM"|"KILL" }   admin
POST /tiles/runtime/backend { tile, deployment?, partition?, action: "restart"|"stop" }   admin
```

**Ending a process** is the sensitive part:

1. `pid` and `start` are as the listing gave them (`hostPid` is what is
   signalled; `start` is its start time from `/proc/<pid>/stat`).
2. The process must be in the cgroup leaf of that sandbox of that tile *now*;
   a sandbox without a leaf takes no kill (its stop is offered instead).
3. A pidfd is opened, membership and start time are checked again through
   it, and the signal goes by `pidfd_send_signal` — a recycled pid is never
   signalled.
4. A sandbox's first process is not killed: that is the sandbox's stop, and
   goes through its owner's own stop (a terminal's end, a tile sandbox's
   stop, the runner's Stop) so nothing counts it as a crash.
5. Every kill, stop and restart is logged with who did it, and is a line of
   the tile's backend log.

## The chart *(contract — D389)*

`/vendor/bx-chart.js` — a module tiles may import (documented in
`docs/frontend-kit.md`; its URL is then frozen). No dependency, inline SVG,
theme tokens only.

```js
import '/vendor/bx-chart.js';
// <bx-chart> properties
chart.series = [ { id, label, unit, kind: 'line'|'area'|'bars', stack?: 'a', tone?: 0..5,
                   values: [number|null, …] } ];      // one value a bucket
chart.t0 = 1766253600; chart.step = 10;               // unix seconds of values[0], seconds a bucket
chart.marks = [ { t, kind, label } ];                 // drawn on the time axis
chart.bands = [ { values: [0..1 …], label } ];        // shaded where > 0 (active time)
chart.ceiling = { value, label };                     // a limit line
chart.group = 'runtime';                              // charts of one group share a cursor
chart.heading = 'Memory';                             // the line above: heading, then each series' value
```

- `unit`: `bytes`, `percent`, `cores`, `count`, `ms`, `per-s`, `per-min`,
  `per-h`, `bytes-per-s` — formatted by the module (`formatValue(unit, v)`
  exported).
- **Cursor**: moving over a chart (pointer, touch, or ← → when focused) puts
  a vertical line at the nearest bucket on **every chart of the same
  `group` in the document**; each chart's heading line then shows its own
  series' values at that time, and the hovered one also a tooltip with the
  time and its values. Leaving clears it everywhere; the headings go back to
  the latest value. `bx-chart-cursor` (a bubbling event, `detail: {group, t}`)
  for a host that wants to follow.
- Accessible: series are told apart by label, not colour alone; the cursor's
  readout is text; `role="img"` with a summary.
- The admin tile's charts (`tabs/active-chart.js`, `runtime-resources.js`
  sparklines and totals) are drawn with it, one group a tab, loaded with
  `import('/vendor/bx-chart.js').catch(…)` so an admin tile on an xbind
  without the module keeps drawing as it does today.

## The Runtime tool *(contract — D388)*

A tool in the tile window's strip, **Runtime** (glyph `gauge`), above Logs;
it opens an editor tab (`runtime`, like `deploy`: one a window, not saved in
the pref's tabs) drawn by `<bx-tile-runtime tile=…>` (`web/bx-tile-runtime.js`
and siblings; lazily loaded). The tool is in every tile window's strip (the
window doesn't know the person's level on the tile); whoever may not see a
tile's Runtime gets one line saying so in the tab. Top to bottom, dense, no
cards-in-cards:

1. **A bar**: the range (`1h`, `24h`, `30d`), the tile's state now (running
   since, restarts, last request), the requests unit (`per second`, `per
   minute`, `per hour` — preselected: the unit whose average over the range
   is nearest 10; a pick is remembered for the tile in the person's prefs).
2. **Charts**, one group (one cursor): CPU (avg, max; ceiling = limit),
   Memory (avg, max; ceiling), Requests (bars; errors stacked) with the
   average duration as a second chart, I/O (read, write), Network (tx, rx),
   Processes. Each carries the **active** bands and the wake / start / stop
   marks on its time axis.
3. **Processes**: a tree — sandbox rows (kind glyph, name, owner, mode,
   uptime, cpu, memory against its limit, pids) with their process rows
   (pid, name or command, cpu, memory, threads, fds, uptime), refreshed
   every 3 s while the tab is visible and the tree is in view. For an admin:
   End (TERM), then Kill (KILL) on a process row, Restart / Stop on a
   backend, each confirmed in place (no modal), each saying what it will do.
4. **Peers**: two lists side by side — "Calls this tile", "This tile calls" —
   peer (tile icon and name, or People, Agents, Cron, Bus, Internet), kind,
   requests, errors, bytes, last seen; a bar per row scaled to the largest.
5. **Limits**: `<bx-limits view="section">`, as the tile's ⚙ has it.

Narrow (≤ 640 px): one column, charts 96 px high, the process table drops
threads and uptime, the peers lists stack. Loading: grey layouts of the same
shape (never a spinner page); an error says which part failed and offers
Retry. No '·' anywhere.

## Workers *(contract)*

| | branch | owns |
|---|---|---|
| A | `nx/rt-hist` | `internal/tilehist/**`, the runner's and broker's hooks for samples, marks and causes, the proxy's metering, egress counters, `GET /tiles/runtime`, `GET /tiles/runtime/peers` (`internal/boot/tileruntime_hist.go`), D384–D386, `docs/protocol/runtime.md` §"A tile's runtime" (its two routes), `bx` nothing |
| B | `nx/rt-procs` | `internal/tileprocs/**`, `GET /tiles/runtime/procs`, the two POSTs (`internal/boot/tileruntime_procs.go`), D387, the same docs section (its three routes) |
| C | `nx/rt-chart` | `web/bx-chart.js` and its tests, the theme's series tokens if any are missing, `docs/frontend-kit.md` (the module), the admin tile's charts, D389 |
| D | `nx/rt-view` | `web/bx-tile-runtime*.js`, the IDE's tool and tab (`web/frame-ide*.js`), words, node tests, a UI-harness pass `tileRuntime`, `docs/elements.md`, D388 |

Shared files (`plans/DECISIONS.md`, `docs/changelog.md`,
`internal/server/openapi*.go`, the route-class tables, the apicheck goldens):
each worker adds its own lines only; the merge keeps all.

## As built (2026-12-20)

- **CPU is in cores** on every Runtime route (the history's series, a
  sandbox's usage and limit, a process's cpu); `GET /sandboxes` keeps its
  percent.
- **A VM's guest processes are not listed.** The guest agent is delivered by
  xbind (no base image is needed for a new message), but xbind has no
  channel to a backend's or a terminal's guest: the shim owns it. The row
  lists the VM's host processes and says so (`procsNote`); a kill there is
  refused with the stop offered. Open.
- **`terminal` is never a start's cause**: nothing starts a backend when a
  terminal opens.
- **A blue/green swap is one `start` mark** (the replaced generation gets no
  stop mark, or every save would be two marks).
- **Request bytes** are the declared lengths only; a streamed body is not
  counted. **Egress rows** carry connections, denied and bytes, not requests.
- **A tile sandbox is nobody's "mine"**: a non-admin sees it only counted.
- **Kill** takes the host's pid (the listing's `hostPid`, its `pid` where it
  gave none); a sandbox's first process (`first`) is the sandbox's stop;
  Kill is offered once End was sent, or at once with Shift or Alt.
- **Spans xbind was observing** are kept with the edge table; a run in which
  nothing changed writes nothing, so its span reads as not observed.
