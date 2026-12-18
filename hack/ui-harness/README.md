# hack/ui-harness — the browser regression tests (and a way to look)

The frontend has no unit-test runner: what the browser does is pinned by
this harness. `run.sh` builds xbind, seeds a throwaway workspace (seed.sh:
orgs, network sets, users, tiles in every binding state, the agent template
on `hack/fakeopenai`, scripted sandbox managers) and drives it with
Playwright (`shots.js`: one function a pass, most of them in `passes/`).
A pass takes screenshots, dumps `<select>`s, and — the asserting ones —
writes `PASS`/`FAIL`/`SKIP` lines to `out/<name>.txt` and throws on a FAIL.
The rules for writing one are in `docs/maintenance.md` → "UI harness".

## Run the tests: `run.sh --all`

```sh
hack/ui-harness/run.sh --all                 # every pass, in parallel, one summary
hack/ui-harness/run.sh --all -j 8            # at most 8 instances at once
hack/ui-harness/run.sh --all windows agentTab sandboxes@iso   # just these runs
hack/ui-harness/run.sh --changed origin/master   # what changed since there can reach
hack/ui-harness/run.sh --list-runs           # the runs, their needs and SKIPs
```

Needs: Go, node, Playwright with its Chromium (`PLAYWRIGHT_DIR`), and for
the isolated runs the rootfs and user namespaces — `hack/dev-setup.sh`
checks the machine and writes `.dev.mk`, which the runner reads too (a
variable already in the environment wins). Nothing else is set by hand:

- **What runs where** is `needs.js`, one table: each pass names the kinds of
  instance it runs on (`plain` — the default harness; `iso` — `--isolate`;
  `isopart` — and a partitioned agent; `fixture` — no `--dev-overlay`, the
  sealedfixture build; `isoscaffold`; `isoharness` — `--isolate` on the
  harnessfixture build (the coding agents' fixture harness); `codexdevice` —
  the scripted agent signing in as codex-acp does (a device code); `smallring` — an agent session's
  event ring of 80 events (`XBIN_TEST_AGENT_RING`), so a scripted turn overflows it; `tokens` / `origins` — strict tile
  asset gating; `light` — a light system; `own` — no harness xbind, the
  pass boots its own), what it needs (`bin/sealed`, zbarimg, ssh, room for
  a disk grant), and the `SKIP` lines each of its runs may print — a part
  that only another of its runs can exercise, or nothing here can. A pass
  added to `shots.js` and not to `needs.js` fails `make js-test`.
- **Every run gets a fresh instance**: its own xbind, port block, workspace,
  `TMPDIR` and browser; nothing a pass leaves behind reaches another.
  Ports come in blocks of ten from `HARNESS_PORTS` (default `22000-22999`),
  leased the way `test/portlease` leases them (an flock'ed file per port in
  `/tmp/xbindtest-ports-<uid>`) and checked free, so a Go test or a second
  `--all` beside this one never shares one. `HARNESS_PORTS_AVOID=a,b` skips
  blocks holding ports this machine keeps for something else. A range inside
  the kernel's ephemeral one (`ip_local_port_range`, 32768–60999 by default)
  shares its ports with every outgoing connection: a run waits for a free
  block (up to 2 minutes), and an instance that lost a port of its block
  before binding it (`bind: address already in use` in its `xbind.log` or
  `fakeopenai.log`) boots again on another block, up to four times.
- **The binaries are built once** per run (xbind, bx, the fakes, `bin/sealed`
  and the sealedfixture xbind when a run needs them), under a lock a second
  run waits on. A need the runner can't meet (no rootfs, no gocryptfs, no
  zbarimg…) makes the run `NOT RUN` with the reason — never a silent skip.
- **The tiles' Go builds share one cache** (`HARNESS_GOCACHE`, under the
  root): only the first instance on a machine compiles the agent template;
  the rest find even the linked binary in it (a plain boot: 31 s → 5 s).
- **Scratch**: instances live under `HARNESS_ROOT` (or `--root`); by default
  the RAM filesystem with the most room *for this user* (free bytes under
  the user's quota, free inodes) among `/dev/shm`, `$XDG_RUNTIME_DIR` and
  `$TMPDIR`. The runner knows an instance's footprint (measured at the end
  of each run, kept in `$HARNESS_ROOT/timings.json`), runs no more at once
  than the root holds, removes a green run's tree at once and keeps a
  failed one's. A run that hit ENOSPC/EDQUOT is reported `SCRATCH FULL`,
  not as a failure of its pass.
- **How many at once** (`-j`): by default a sixth of the cores, at most
  one per 3 GiB of free memory, at most 48, at most what the scratch root
  and the port range hold. A 4-core machine runs one at a time. Isolated
  instances (and the passes that boot their own) at most 8 at once
  (`--iso-jobs`, `HARNESS_ISO_JOBS`): their sandbox launches serialise
  machine-wide over fuse-overlayfs, so more only queue (a boot: 14 s alone,
  22 s with 8 at once, 56 s with 19); the unisolated runs take the cores.
- **Parts**: a long pass whose parts are independent reads `HARNESS_PART`
  and runs once per part on instances of its own (`agentChrome[1280]`,
  `[430]`, `[real]`; `firstRun[A]`…`[D]`); unset, it runs whole, as by hand.
- **Budgets, alone**: a pass that asserts a wall-clock budget (a first
  frame ≤ 400 ms, Stop within 2 s) is marked `alone` in `needs.js` —
  every run of it, or the part that times (`trace3d[budget]`,
  `traceDebug[budget]`). Those runs boot in the parallel phase's tail and
  are measured after every other run has ended, one at a time, with
  nothing else of the harness running: a budget timed beside 31 other
  instances measures them, not the product. The plan line names them, the
  summary marks them `alone` and says how long that phase took (~30 s).
  A check that says "≤ … ms" in a pass not marked fails `make js-test`.
- **Order**: longest first, from the last run's times on this machine
  (`$HARNESS_ROOT/timings.json`), else `timings.json` here (written by
  `--write-timings`). A run's time limit is four times its usual time, at
  least 3 minutes.

The summary lists every run — `PASS`, `FAIL` (with the error, an
unexpected `SKIP`, or what its instance left running after its stop),
`NOT RUN` (with the need) — its checks and seconds, then the totals; the
exit status is non-zero unless every run passed. It is saved as
`summary.txt` in the run's directory, with each run's log under `logs/`
— and, for a run measured alone, its check files (`<run>.<pass>.txt`):
their PASS lines carry the budgets' numbers, the margins a comparison of
runs reads.

`--changed REV` picks the passes the files changed since REV (committed,
staged, in the work tree, untracked) can reach: a pass's module under
`passes/` — and what requires it — reaches that pass; plans, iOS, the
website, Go tests and the like reach none; anything else reaches every
pass.

## Look at the UI: `run.sh` by hand

The screenshot uses are as they were: one instance on `$PORT` (default
8697), `$HARNESS_DIR` (default `$TMPDIR/xbin-ui-harness`), screenshots in
`$HARNESS_DIR/out`.

```sh
hack/ui-harness/run.sh                    # build, fresh workspace, seed, every pass, stop
hack/ui-harness/run.sh --keep windows     # …these passes, and leave xbind up on $PORT
hack/ui-harness/run.sh --boot             # fresh workspace and seed, no pass; xbind stays up
hack/ui-harness/run.sh --shots windows    # one pass against the running instance
hack/ui-harness/run.sh --restart          # rebuild xbind, same workspace, every pass
hack/ui-harness/run.sh --stop
HARNESS_ISOLATE=1 hack/ui-harness/run.sh --keep livereload    # an --isolate instance
HARNESS_THEME=light hack/ui-harness/run.sh --shots appearance # a light system
HARNESS_SEED=demo hack/ui-harness/run.sh --keep               # the demo film set (hack/demo)
(cd hack/ui-harness && node shots.js --list)
```

`run.sh`'s header lists every switch (`TILE_ASSETS`, `HARNESS_ISOLATE`,
`HARNESS_AGENT_PARTITION`, `HARNESS_NO_OVERLAY`, `HARNESS_GO_TAGS`,
`HARNESS_IROH`, `HARNESS_SEED`, `HARNESS_GOCACHE`…); `needs.js` says which
pass wants which.
