# Maintaining xbin — guards, budgets, checklists

For people (and agents) changing **xbin itself**: the checks CI runs, what
each one protects, and the checklists that keep the repo in the shape a
maintainer can work in after a long absence. Workspace builders can skip
this page; the builder contract is [compat.md](/docs/compat.md).

Every guard here is a red CI line, not a remembered rule. If you find
yourself writing "remember to…" in a commit message or a doc, the fix is a
test or a Makefile target next to the thing that needs remembering.

## Definition of done

```
hack/dev-setup.sh       # once per machine (and after an upgrade): what the checks need here, fixed
make check              # the guards (make guards: fmt-check vet js-check js-test native-check theme-check shellcheck pins-offline large-files website-guard) and test, all at once
make check CHANGED=rev  # the same, gofmt / vet / shellcheck narrowed to what changed since rev
make integration-deps   # once, and after a pull: the helpers (prebuilt), Firecracker, xbind/bx/xbin-vmagent, .rootfs if missing
make integration        # when the runner / sandbox / broker path changed
make agent-ui-check     # when a builtin template's page (the agent's, coding-sandbox's), or what it loads from web/, changed (Playwright)
make prepush            # before a push: the whole set as a graph (below, "Before a push"), 13–15 min on 192 threads
make hooks              # once per clone: the sub-second subset runs pre-commit
```

**How `make check` runs** (`hack/check`, its doc comment has the
details): every guard is `make <guard>`, all of them at once and beside
the unit tests; a guard's output is held until it ends and printed as one
block under `>> <guard>: ok (1.2s)` or `>> <guard>: FAIL (…)`. The unit
tests are `make test`'s packages (`go test ./...` and the sdk, relay and
MCP-example modules) as several `go test -json` processes: a package whose
tests take longer than a few seconds runs as parts, each a `-run` share of
its top-level tests and part 0 `-skip` of the others' (so every test,
example and fuzz seed runs exactly once), dealt longest first from the
times earlier runs recorded. The split is kept per checkout in
`~/.cache/xbin-dev/check/` until the package's list of tests or the
machine's thread count changes, so a package nothing touched has the
flags it had and Go's test cache answers it: a second `make check` after
a small change re-runs what the change reaches (Go's cache follows
imports, test files, embedded files and the files and environment a test
read). The tests build with `-tags xbin_cheapkdf` — the cheapest Argon2id
for passwords and vault keys (`internal/users`, `internal/vault`:
`argon_cheapkdf.go`; a program built with it refuses to start; CI's unit
shards keep the real parameters) — and with `-vet=off`, since the vet guard
runs the full `go vet` over the same packages. Parallelism comes from the
machine (every thread; on a small one nothing splits). The scratch
directory (TMPDIR, GOTMPDIR) is `$XBIN_SCRATCH`, else the RAM filesystem
with the most room among `$TMPDIR`'s, `/dev/shm`, `$XDG_RUNTIME_DIR` and
`/tmp` (a full uncached run holds ~80k inodes and ~4 GiB there at its
peak); a full disk is said once as `>> scratch full: …`. The summary
names the slowest guards, tests and processes; the last line is `>> make
check: green` only when everything passed (`>> make check: FAILED: …`
names what didn't). `CHANGED=rev` narrows gofmt to the changed Go files,
vet to the changed packages and their importers, shellcheck to whether a
script changed; every other guard runs whole, and everything when go.mod,
the Makefile or hack/check changed. `make test PKGS='./internal/broker/ …'
[RUN=<regexp>] [TESTFLAGS='-count=20 -race']` is the short loop: those
packages' tests (of them, the top-level ones RUN's first level matches,
dealt into parts by their times; its deeper levels narrow each part's
subtests) run exactly as the check runs them; the first line says what was
chosen, a pattern that names no package `make test` runs or a RUN that picks
no test fails, and TESTFLAGS takes -count -race -cpu -timeout -short
-failfast -shuffle -parallel (times measured under -race, -cpu or -short
don't go into the store); `make check` refuses them. A checkout's first run
takes the times and splits of the newest store beside its own in
`~/.cache/xbin-dev/check/` (one file per checkout: no walk), so a new
worktree splits by real times at once. On this repo's 192-thread machine
`make check` with every test run again (`GOFLAGS=-count=1`) takes ~31 s:
the js-test guard (~31 s) is the floor; the unit tests take 23–29 s, their
longest processes `internal/term`'s parts (sessions killed while starting
wait out 5 s each) and `internal/boot`'s with `TestTurnHoldEndToEnd`.

**A machine that runs everything.** Much of `make integration` skips
quietly where the machine lacks something (a delegated cgroup, KVM, sub-uid
ranges, the previous release's xbind…), so a green local run can cover less
than CI. `hack/dev-setup.sh` checks every item first (Linux: tools, Go and
CI's gofmt, Node, a container engine, user namespaces, sub-uids, FUSE, tun,
KVM, cgroup delegation, inotify, AppArmor, WSL, the module cache, the
helpers, Firecracker, the rootfs, the downgrade binary, Playwright, Swift,
the hooks; macOS: the tools, Go, Node, Playwright and `mac-setup.sh`), says
what each gap costs, then fixes what you agree to — the system steps in one
`sudo` (`--no-root` prints that command instead), the rest as you, into
`${XDG_CACHE_HOME:-~/.cache}/xbin-dev` — and checks again. It writes
`.dev.mk` (gitignored), which the Makefile includes: the paths the tests read
(`XBIN_TEST_ROOTFS`, `XBIN_GOCRYPTFS`, `XBIN_DOWNGRADE_BIN`, the VM assets,
`PLAYWRIGHT_DIR`), `GOFMT` (CI's Go's) and `PATH` for a toolchain it
installed. `eval "$(hack/dev-setup.sh --env)"` gives your shell the same.
`make integration` runs the cgroup tests under `$(DELEGATE)`, a
`Delegate=yes` scope of your systemd user manager, where one can be made.

CI (`.github/workflows/ci.yml`) runs what `make check` and `make
integration` run, split over parallel GitHub-hosted jobs (below,
"Integration shards"): the guards (`make guards`), the unit tests in two
shards, `make tile-check`, `make sidecar-check`, `make icon-check`, the integration tests in four shards, the VM
suite in a `vm` job with KVM, the split's own guard (`shards`), and the
native client's Linux half in three jobs: `make swift-test` and `make
swift-stubcheck` (the app's SwiftUI/UIKit code against SDK stubs) under
Swift 6.4, `make native-check` and the iOS CI's own check
(`native/ios/scripts/ci-local-check.sh`, with its bash 3.2 dry tests). A
release (`make release TAG=vX.Y.Z`) runs `make check` and the
online pin checks before building. Builder-visible behaviour also
needs a `docs/changelog.md` entry and the relevant `docs/*.md` update; every
non-obvious choice gets a numbered entry in the decision log
(`plans/DECISIONS.md` in the repo). Each guard below is its own Makefile
target, so a red line names the guard that failed.

| Guard | Target | Protects |
|---|---|---|
| gofmt over `GOFMT_DIRS` | `fmt-check` | formatting drift (CI's gofmt must match go.mod's minor — the pins check enforces that) |
| `go vet ./...` | `vet` | the usual |
| `node --check` over every shipped script and inline module block — a `.js` written as an ES module is checked as one (node's detection on a plain `.js` is lenient); named imports resolved against the exports of the relative / `/vendor/` module they name | `js-check` | a syntax error in a tile's inline `<script type="module">` or an unbalanced template expression in a module, or an import of a renamed or mislocated export — none is parsed by anything else before a user's browser (the trees include `website/`, so the landing page's inline module and its `js/` are covered) |
| `node --test hack/*.test.mjs` — unit tests for pure frontend modules, and for the installer's host-editing helpers (`hack/install-sh.test.mjs`: functions cut out of `deploy/install.sh` by name, run by bash against temp files), and for the prebuilt-helpers scripts and the large-files guard (`hack/helpers.test.mjs`: throwaway repos with fake build scripts, `python3 -m http.server` as the public bucket, `rclone serve s3` as the signed side when installed), and for the release's publish script (`hack/release.test.mjs`: throwaway repos with fake make, go, docker and gh) | `js-test` | the release's order (each bundle uploaded to a draft as soon as it is packed, the manifest last, then published; an already published release in the old order), a bundle over 2 GiB refused before anything is created, a failed build or upload publishing nothing and stopping the other steps, the base image's build cache replaced whole; the helper keys, the manifest's syntax, a sha256 mismatch refused with nothing installed, the source-build fallback and its CI warning, publish's refusals and its upload round trip; the installer's AppArmor block in `/etc/apparmor.d/local/fusermount3` (replaced in place, never duplicated, other lines kept, a hand-broken file left alone), the limit it sets in `/etc/fuse.conf` (read as fusermount3 reads it, a higher one and every other line kept; `hack/dev-setup.sh` cuts the same functions out of the installer) and the VM policy it writes (xbind's field names, never over an existing file); the shell's context-menu builders (`shell/menus.js`), revisioned-draft helpers (`shell/rev-draft.js`), grid math (`shell/grid-layout.js` — the push a drag performs) the terminal's prediction engine (`web/term-predict.js` — what a keystroke predicts, what an ack confirms), the frame's view of the session directory (`web/term-sessions.js` — how a listing becomes the tab bar, how the legacy browser record is adopted), the terminal window's live reload view (`web/deploy-state.js` — which chip, menu items and API select entries a state and a viewer's permissions yield, and every string they show), the Deployments panel's view (`web/deploy-panel.js`), branch-assigned deployments' offers, forms and lines (`web/deploy-branch.js`: `hack/deploy-branch.test.mjs`), session targets and deployment frames (`hack/deploy-target.test.mjs`), a person's agent preferences as the launcher uses them (`web/agent-prefs.js`: `hack/agent-prefs.test.mjs` — the server's answer wins, this browser's older record is moved once and stays the fallback, a bypass mode is never remembered), how the binary-served components treat a tile deployment (`web/frame-info.js`, `web/term-sessions.js`, `web/xbin-client.js`: `hack/deploy-aware.test.mjs`), and old clients as fixtures (`hack/events-socket.test.mjs`: the web shell's reload targeting exactly as it ships, replayed against a deploy's event tape, so no frame of an old event type names a non-primary deployment): every branch a menu can show, how a stale save is classified, where a pushed tile lands, which predictions survive, which tabs a listing yields — without a browser |
| the native client's contract: xb-native's own tests, the fixture runner's, and every `native/fixtures/<name>` rendered in node and compared with its `expected.json`, plus the vocabulary coverage gate | `native-check` | the tree a tile's `native.js` renders — what the app's renderer and the reference renderer draw — drifting unreviewed, and a vocabulary item no fixture exercises (native/fixtures/README.md) |
| shellcheck at warning level over `deploy/`, `hack/`, `.githooks/`, the site's `website/install.sh` bootstrap and the iOS CI scripts in `native/ios/scripts/` | `shellcheck` | the installer and release scripts (1,600 lines of bash; only the installer's host-editing helpers have unit tests, above); the iOS CI scripts, which only a macOS runner executes |
| vendor checksums, Go-version agreement, alpine pins, the helpers manifest (well-formed; each group's current key published — a warning, never a failure) | `pins-offline` | pins drifting apart between the files that state one; build inputs changed without a published helper set (see "Prebuilt helpers") |
| nothing in the index over 1 MiB, no ELF / Mach-O / PE binary, unless `hack/large-files.allow` names it with a reason (`hack/check-large-files.sh`; also in the pre-commit hook) | `large-files` | a built binary or a big blob committed by accident — history keeps it forever; helpers live in the bucket, bundles on release tags |
| the xbin.dev site (`hack/check-website.sh`, its rules in `website/README.md` → "Checks"; `hack/check-website.test.mjs` breaks each one on a copy of the site): `install.sh` byte-identical and the privacy page's words unchanged, `app/ios.json` parses, no third-party loads or storage, the per-page size budgets, one header and footer on every page, direct browser trial links in each header, external links limited to the project, trial, workspace and pinned GitHub push data, every image's `alt` and size, no `id` twice on a page, the mark's files the brand's masters (`plans/brand/marks/`), `website/media.lock` | `website-guard` | a redesign or a new page quietly changing what `curl … install.sh \| sh` runs, the iOS app's kill switch or the privacy wording; a CDN font, an analytics tag or a cookie on a site that promises none; pages drifting apart or past their budgets; a second element taking an `id` a script writes to |
| unit tests incl. the embed guard, route inventory and route classes, docs check and wording guard, the exec, cgi and no-following-walk guards, the zero-state goldens | `test` | see the sections below |

Not in `check`: `make swift-test` runs the native client's Swift packages
(`native/ios/Packages/*`, Foundation only) on any machine with a swift
toolchain, Linux included — ci.yml's `native` job installs one to run them,
and the Apple CI (`.github/workflows/ios.yml`) runs them on macOS; `make
tile-check` needs the network (CI runs it); `make sidecar-check` runs the app
tunnel's iroh sidecar's own checks (`sidecar/xbin-iroh`: `cargo fmt --check`,
clippy with `-D warnings`, `cargo test` — the header and control lines
against the wire vectors Go writes, the fd pass, the hook, a loopback round
trip) in its pinned builder image (docker; `XBIN_IROH_LOCAL=1` uses this
machine's cargo), and CI runs it as a job of its own; `make icon-check` does
the same for the tile icon renderer (`sidecar/xbin-icon`, D368: fmt, clippy
for the host and for wasm32, `cargo test`) and then rebuilds its WebAssembly
module, failing unless the build is the committed
`internal/tileicon/xbin-icon.wasm.gz` byte for byte (CI's `icon-check`
job; below, "The icon renderer's module"); `make website-check` runs the site's
guard and then every page of xbin.dev in Chromium (`hack/website-check.mjs`,
Playwright from `PLAYWRIGHT_DIR`; six widths in light, dark and reduced motion:
console errors, requests that leave the local server, horizontal overflow, layout
shift, focus rings, missing images; `website/README.md` → "Checks"); `make
agent-ui-check` runs the builtin templates' browser scripts (Playwright from
`PLAYWRIGHT_DIR` too; "Builtin tiles and templates" below), and CI runs it as
a job of its own.

### Before a push: `make prepush`

`hack/prepush.sh` (`make prepush`) runs everything a push needs on the
commit the checkout holds, as a graph. The set is one table in the script
(`hack/prepush.sh --list` prints it): each step's name, what it needs, its
command and what it is there to catch —

- `check` (`make check`, every test run again), `test_gomin` (`make test`
  on the oldest Go go.mod allows: `./...`, the sdk, relay and MCP example)
  and `kdf_gomin` (`internal/users` and `internal/vault` plain on that Go:
  the production Argon2's known answers, the two files the unit tests'
  cheap-KDF tag leaves out — the only ones it selects). Both do nothing where
  the Go on PATH is that one: `check` and the two-core steps are the same;
- `tileall`, `tileall_gomin` (`hack/tile-check.sh`, and again on the oldest Go
  that the builtin tiles' go lines promise a builder: a server's own Go can
  be that old);
- `integration` and `harness` (`hack/ui-harness/run.sh --all`);
- the two-core pass: `twocore_go1`/`twocore_go2` (plain `go test` of the
  main module's packages in two round-robin halves),
  `twocore_broker1`/`twocore_broker2` (`internal/broker`, whose tests take
  nine minutes on two cores, in two halves by name), `twocore_sdk`,
  `twocore_tiles` (`TILE_TEST_FLAGS=-count=1 hack/tile-check.sh`: one
  process below four CPUs), `twocore_agentui`;
- `agentui` (`make agent-ui-check`); the native client's Linux half:
  `swifttest`, `swiftstub` (`make swift-stubcheck`, `app-stubcheck` among
  its five), `appcheck`, `cilocal` (`native/ios/scripts/ci-local-check.sh`,
  `uitest-stubcheck` inside it);
- the release's gates: `vulncheck` (on the Go that builds the release),
  `cargodeny` and `icondeny` (cargo deny over the iroh sidecar and the
  icon renderer), `iconcheck` (`make icon-check`: the icon module rebuilt
  to the committed bytes).

Not separate steps, being duplicates: `make js-test` and `make
native-check` (guards of `make check`), `native/tools/app-stubcheck/run.sh`
(`make swift-stubcheck` runs the same command), `native/tools/
uitest-stubcheck/run.sh` (`ci-local-check.sh` runs it), and a plain `go
test ./...` and `cd sdk && go test ./...` on the oldest Go (`test_gomin`
runs the same 131 packages with go test's vet on, `kdf_gomin` the two test
files its tag drops). A step whose tool is missing fails (`need swift`, the
rootfs) rather than skipping quietly, as `make swift-test` and
`ci-local-check.sh` would.

**How it runs.** Every step whose needs are free starts, in the table's
order, and the next as each one ends:

- `quiet` — the steps that assert wall-clock budgets, `integration` (its
  `alone` latency tests) and `harness` (its alone phase): never two at
  once, and beside one only steps marked `beside-quiet` — measured not to
  move the budgets (below); a step without the mark never overlaps a quiet
  one.
- `pair` — the two-core steps, each on a pinned pair of its own (`taskset`):
  the first threads of two physical cores from the bottom of the machine,
  their hyperthread siblings kept idle, and every other step pinned to the
  CPUs left, so a two-core step has its two cores to itself, as in a serial
  run. One pair per two-core step, at most one per 16 cores
  (`PREPUSH_PAIRS`).
- a named exclusion — steps that name the same word never overlap:
  `heavy`, the steps that size themselves to every CPU they are given
  (`make check`, `make test`, `tile-check` twice, the agent template's
  page, the Swift tests, `vulncheck`) and the harness, one at a time —
  stacked, their timed tests met each other's whole-machine load and
  failed (the agent template's job tests wait 400 ms for a 200 ms command;
  `make check`'s push key check was read before it was recorded);
  `integration` keeps its own token pool and process cap and runs beside
  them; `build`, the compile-only steps (the stub check, the docker
  steps), one at a time — BuildKit's processes are dockerd's, not ours to
  pin, and land on the pairs too.
- The docker steps run their engine through `hack/docker-hostnet.sh`:
  every `build` on the host's network, never on docker's default bridge,
  whose new interface makes every running Chromium fail its loads
  (`hack/check-sh.sh`); `ip monitor link` stays silent through a run.

Each step runs in a session of its own (`setsid`), its output in
`<logs>/<name>.log` (integration's per-process logs in `<logs>/
integration/`); what a step leaves running when it ends is stopped and
said. A step that stands still, nothing in its log and no CPU time for 20
minutes (`PREPUSH_STUCK`, seconds), hangs: its processes are listed in
`<logs>/<name>.stuck` and it is stopped, so it fails by name (a Swift test
that waits for what never comes has no time limit of its own). Every step
runs even after one failed. A line as each step starts
and ends, a table by end time with the wall time and the sum of the
steps' times, `<logs>/results.txt` (`name=rc (Ns)`); the exit status is
non-zero when any failed. It refuses a tree with changes (`--dirty`
overrides); `--list`, `--only a,b`, `--serial` (one after another: to
compare, or a small machine), `--failed <results.txt>` — only what failed
there, for after a fix: on the same unchanged commit it refuses, since
running again what failed with nothing changed is a retry. The machine's
facts come from the environment, else `.dev.mk`: `XBIN_TEST_ROOTFS`,
`PLAYWRIGHT_DIR`, `HARNESS_PORTS`/`HARNESS_ROOT`, `XBIN_SCRATCH`,
`DOCKER`/`DOCKER_CONFIG`, `PREPUSH_GO_MIN` (go.mod's go line),
`PREPUSH_GO_TILES` (the highest go line of the builtins' `go.mod.tile`),
`PREPUSH_GO_VULN` (the Go that builds the release), `PREPUSH_LOGS`; it
prints them before it starts. Bash 5.1 or later, Linux, util-linux.
`hack/prepush.test.mjs` (`make js-test`) drives it with fake steps.

**Measured** (2026-12-18, the 192-thread box): the hand-run list took ~56
min one after another. As a graph the wall is the quiet lane, integration
then the harness: 13–15 min in the three proof runs (integration ~325 s
alone, ~355–405 s beside the heavy lane; the harness ~280 s with 29
instances at once, but 435–530 s, alone too, when the scratch quota it
shares with everyone's runs holds it to 12–16 at once); the heavy lane fits
inside integration, the two-core steps (the longer half ~610 s) beside
both. A pinned pair runs ~1.5× slower while the rest of the chip is
busy (its shared power budget) — the reason the plain two-core `go test`
runs as two halves. The agent template's job tests, which failed in the
first graph runs, passed 60 times of 60 on an idle pinned pair, beside a
busy chip, beside one docker build and beside integration alone; they
failed only beside the stacked whole-machine steps, which `heavy` now keeps
apart. Integration's latency budgets (the worst at 63% of its limit alone,
61–66% in the graph) and the harness's alone budgets (the 3D view's first
frame 309 ms alone, 305–339 ms in the graph, against 400) keep
their margins in the graph (the alone phase's check files, kept since,
carry the numbers: `<run>/logs/*.txt`). A test that fails in the graph
and passes alone is a finding — a race or a fixed wait that load exposes —
to fix in the test or the product, never a reason to rerun.

### Integration shards

`make integration`'s suites — the integration tests (`-tags=integration`)
of one package each, with their environment, filters and timeout — are
listed in `hack/integration.jsonc`, with what each covers and what it skips
without. `hack/testshard` lists every suite's top-level tests from source
(what `go test -list` prints) and runs them two ways.

**On CI, by shard.** The tests are split into the plan's `shards` (4):
measured tests longest first onto the least-loaded shard by
`hack/integration-timings.json`, a test without a time onto the shard its
name hashes to (so adding a test moves nothing else); a shard runs one `go
test -count=1 -v` per suite. A suite with a `job` (the VM suite) runs whole
in that CI job. The unit packages split the same way into `unit_shards`
(2). The tests the plan names `alone` (the latency budgets) stay in their
shard, where a shard has a runner to itself.

**Locally, as the machine has room.** A `make integration` without
`SHARD` builds every suite's test binary once (`go test -c`, all at once)
and the helpers the suites run — xbind, bx, xbin-vmagent, the fakes — once,
handed to the tests through `XBIN_TEST_PREBUILT` (`test/prebuilt`; a test
without it builds its own, as on CI). It groups the tests into test
processes by their times — a long test, or one without a time, a process of
its own; short ones packed into chunks of a share of the run — and runs
them longest first, as many at once as there is room for:

- **tokens**: one per CPU, in a pool every local run of the user shares
  (`$XDG_RUNTIME_DIR/xbin-testshard`, flock'ed files a dying run lets go
  of): a process holds its suite's `cpu`; two runs at once take an equal
  share each while the other waits, any free token otherwise;
- **processes**: at most the plan's `local.max_procs` (32) of all runs at
  once. The cap is not the CPUs': a sandbox whose root is fuse-overlayfs
  launches at about 40 a second machine-wide on a 192-thread box (the
  kernel overlay's roots about four times that), and a fresh isolated
  xbind's first boot is 47 of them (a confined git run per scaffold
  component) — 60 boots at once took 78 s each;
- **RAM and scratch**: a process's `mem`, `tmp_mib` and `tmp_inodes`
  within what was free at the start, and checked live before a start.

The scratch — every process's `TMPDIR` and `GOTMPDIR`, the binaries, the
logs unless `LOGS` keeps them — is `SCRATCH=<dir>` (`XBIN_TEST_SCRATCH`),
else the RAM filesystem with the most room for this user among `$TMPDIR`,
`/dev/shm`, `$XDG_RUNTIME_DIR` and `/tmp`, room being free bytes and inodes
and what this user's quota leaves (`quotactl_fd`: logind gives each user
80 % of `/tmp` and `/dev/shm`; systemd's `/tmp` has a million inodes, which a
parallel run on a big machine exhausts — `hack/dev-setup.sh` checks it). A
process's tree is removed once it passed and kept when it failed; a process
that ran out of room (no space left, quota exceeded) is named first in the
summary as the scratch being full, never as a broken test. Keep `SCRATCH`
short (37 bytes, as `/tmp/claude-1000/wsagent/x`): a test binds unix
sockets under its `TempDir`.

The `alone` tests wait for a quiet machine: they start once every other
process of the run has started and at most `local.alone_quiet` (8) others —
of every run — still run, each pinned to a block of `local.alone_cpus` CPUs
of its own (whole cores) with every other process pinned off the blocks
held, and no run starts more than `alone_quiet` others while one runs.
Pinning alone doesn't keep their samples clean: what the others contend for
is the sandboxes' launches, not CPU. A machine with fewer than
`local.alone_min_cpus` CPUs, or a run with `JOBS` set, runs them after
everything else, one at a time.

A local run checks that every test it planned reported a result (a
process that ended first, or a `-run` that missed, fails it), keeps the
failed processes' logs, prints their `--- FAIL`, `panic:` lines and tails,
one `FAIL <suite>/<Test>` line per failed test and a `build failed:` line
per package that didn't build, and exits non-zero. It records the times it
measured (passing tests) in `~/.cache/xbin-testshard/local-timings.json`,
which the next run on the machine balances by over the committed `local`
profile.

| Command | Runs |
|---|---|
| `make integration` | every suite on this machine as above (`LOGS=dir`: every process's log kept there, green or not; `JOBS=n`: at most n tokens; `SCRATCH=dir`: the scratch) |
| `make integration CHANGED=origin/master` | only the suites the changes since that rev can affect: a changed file in one of their packages' directories (Go dependencies, `go list -deps -test`), its testdata or embedded files, or under their `inputs` (what they build and run, fixtures); every suite when a file no suite claims changed (outside the plans, the site, the app, CI's workflows), or the plan, the runner, a go.mod/go.sum/go.work, the Makefile. For iterating — the full run is the definition of done |
| `make integration ONLY='^test/TestLatency'` | the tests whose `<suite>/<Test>` the regexp matches, for iterating; a pattern that matches none fails the run (in an alternation across suites write `$$|`: make reads `$|` as its own variable) |
| `make integration SHARD=2/4` | one shard in the foreground, as CI's job does; `SHARD=vm` the vm job's suites |
| `make test SHARD=1/2` | one unit shard, plain `go test` (a bare `make test` runs every package through hack/check, above) |
| `go run ./hack/testshard list [-shard 2/4] [-unit] [-changed rev]` | a local run's processes, or the go test commands a shard runs, without running them |
| `go run ./hack/testshard timings -profile ci <logs…>` | refresh the timing file from shard logs (`gh run view --log`); `-profile local` from a local run's `LOGS` |

**The app tunnel end to end** (`test/apptunnel`, suite `apptunnel`):
phones made of `internal/apptunnel/devclient` (`StartIrohClient` runs
`xbin-iroh client` as the device's iroh identity, one per ALPN;
`ParseTicket` reads the server's EndpointId and relay from the link's
ticket) against an `xbind --isolate` running `bin/xbin-iroh`
(`XBIN_IROH_TEST` names another): relays off for pairing, the tunnel's
HTTP and `/ws/events`, bound sessions, They don't, replacing at the limit,
iroh-only and revocation; a real `iroh-relay --dev` with an access token as
the custom relay (`XBIN_IROH_RELAY_TEST`, `bin/iroh-relay` or PATH — iroh's
GitHub releases; the test skips without one, so CI skips it today); and
xbind built with the sidecar embedded (`go build -tags xbin_iroh -overlay`,
nothing written to the tree) running it from a memfd. A phone's endpoint
must be the only one with its key at a time (two processes would take each
other's place at a relay): a pairing's client goes before the tunnel's
starts. Each of them reads the key exchange of the phone's connections, which
must be the post-quantum one (X25519MLKEM768).

**When iroh moves** (`iroh` in `sidecar/xbin-iroh/Cargo.toml` and `VERSION` in
its `serve.rs`, `IrohLib` in `native/ios/project.yml`), phones that keep the
app they have must still get in. The crate's own test tries that with a
stand-in; for the real thing build a phone of that time and run the suite with
it, once with each version of iroh-relay that people may have:

```sh
hack/build-xbin-iroh.sh --at v0.3.111 /tmp/old   # iroh 1.4.1, as in the apps built before 2026-12-31
XBIN_IROH_PHONE_TEST=/tmp/old/xbin-iroh XBIN_IROH_RELAY_TEST=<iroh-relay> make integration ONLY='^apptunnel/'
```

`XBIN_IROH_TEST=/tmp/old/xbin-iroh` instead is an xbind from before with a phone
of today. What to check in the app is in `native/AGENTS.md` → "App Store".

Every test runs exactly once: hack/testshard's tests (in `make test`)
recompute the split under both timing profiles and fail when an
integration test lands in no shard or two, a unit package in no unit shard
or two, a suite's filter matches nothing, or `ci.yml` doesn't run each
shard and job exactly once (or runs anything unsharded beside them); they
group a local run's processes for machines of 1 to 1000 tokens, with and
without times, and fail when a test is in no process or two. CI's
`shards` job (`testshard verify`) also compiles every suite package and
checks the source listing against `go test -list`. A shard runs each of its
suites whatever failed before; a balanced shard takes about a minute and a
half of tests on a 4-vCPU runner — add a shard (the plan's `shards` and
ci.yml's matrix, together) when the timing file says they grew past that.

**Ports.** A test that picks a port for a program to bind later — an
xbind's `--listen`, a fake upstream, a relay — takes it from
`test/portlease` (`Addr(t)`, `Port(t)`; `Reserve()` where there is no
`t`), never by listening on `:0` and closing: between that close and the
program's bind the kernel hands the port to the next asker, and shards
running side by side gave one port to two daemons. A lease is an flock'ed
file per port in a directory every harness of the user shares, held until
the test ends; `xbindtest`'s daemons hold one for as long as they live. A
listener the test itself keeps open needs none.

### `make homes-check`: encrypted homes with their prerequisites required

The tests of encrypted homes (D254) — the hold's stack
(`internal/sandbox`: `TestHoldStack*`), `internal/homestore` over real
holds and a real vault (`TestHome*`, `TestSandboxesCannotReachAHold`, and
the migration's, `TestMigrat*`, which build `./cmd/bx` for their confined
runs; D256) and a confined run with a volume attached (`internal/confine`:
`TestMountedVolume`) — are integration tests, and like every one of those
they **skip** on a machine that lacks a prerequisite: user namespaces,
FUSE, a rootfs to run their sandboxes on, xbin's gocryptfs with
`-xbin-fuse-fd`. A skip is silent, so a prerequisite that goes missing —
a gocryptfs built without its patch, a runner image without FUSE — would
leave them green and unrun. `make homes-check` runs the same tests with
`XBIN_E2E_REQUIRE=1`: a skip fails. CI runs it as the job **`homes`**
(`.github/workflows/ci.yml`: `make gocryptfs-patch-test homes-check`),
after `make helpers HELPERS=containerfs` has fetched or built the patched
gocryptfs. Its sandboxes run on `XBIN_TEST_ROOTFS`, the repo's `.rootfs`,
or — neither there, as on a runner — the machine's own root (its `sh`,
`python3` and `setpriv`, through `bin/fuse-overlayfs`). What it requires
beyond that:

- **a stock gocryptfs** — any build WITHOUT `-xbin-fuse-fd` — for the
  cases "a binary without the mode is refused": `XBIN_GOCRYPTFS_STOCK`, or
  a `gocryptfs` on `PATH` (the CI job installs the distribution's). None:
  those cases fail.
- **a delegated cgroup**, for the one check that a home's key is kept out
  of swap (`TestHomeKeyHolders`: `memory.swap.max=0` in the hold's leaf).
  A home works without one, so a machine whose systemd cannot delegate is
  not failed for it — but it is not passed in silence either: the target
  prints, and writes into the job's summary, that the no-swap rule was
  NOT TESTED in that run.
- `make gocryptfs-patch-test` builds the patched gocryptfs from its
  pinned sources with this machine's go and requires the patches' own
  tests to RUN and pass: those named `TestXbin…`, which every build runs,
  and `TestAsUserKeepsUndumpable`, which needs a user namespace with a uid
  range. It needs the module proxy.

### `make torn`: encrypted databases after a power cut

gocryptfs rewrites a block of 4,096 bytes as one piece where SQLite wrote a
few, so a power cut in the middle leaves a block that can't be read, and
SQLite has no answer to that. `test/torn` (a Go module of its own) decides
whether a gocryptfs brings databases back: it records every write the
program makes while SQLite works on a volume, makes the folders that a cut
at each moment could have left on ext4 or xfs, and opens each with the real
program and SQLite. What it assumes of the disk, what the columns of its
report mean and what it doesn't cover is in its `README.md`.

- `make torn` is the short run, which `make integration` has as the suite
  `torn`, together with two checks of the judge itself: without encryption
  no state may be bad, and two cures that are known to be wrong must be
  found. The suite skips without FUSE, user namespaces or gocryptfs.
- `make torn TORN=-full` is all of it: every journal mode, page sizes from
  1,024 to 65,536 bytes, transactions larger than SQLite's cache, a second
  cut while the first is being put right. Run it before a change ships to
  `hack/gocryptfs-patches/`, to gocryptfs's or go-fuse's version, or to how
  a volume is mounted, with the last release's program as
  `XBIN_GOCRYPTFS_STOCK`: that one must still read every volume, going back
  to it and forward again must do no harm, and the report says how many
  syncs a commit takes more than with it. A second time with
  `TORN='-full -single-tenant'` for the volumes of tiles that run containers.
  The machine should have nothing else to do meanwhile.
- What xbind does with a volume before it mounts it (`internal/resenc`) is
  copied in `test/torn/program.go`; a change to it belongs there too.
- `make torn TORN='-full -keep DIR'` keeps bad states and prints, for each,
  the line that judges it again.

### Changing gocryptfs: its patches as commits

Each patch in `hack/gocryptfs-patches/` is one subject with its tests
(`xbin_*_test.go`, named `TestXbin…`) and says at its top what it does and
why. To change or add one, work in a git tree of them:

- Commit the pinned source as it is (`go mod download -json
  github.com/rfjakob/gocryptfs/v2@<version>` prints its folder), then each
  patch by itself, in name order (`go run hack/applypatch/main.go -p 1 -d
  <tree> < <patch>`), with the patch's top as the commit's message. Do the
  same with go-fuse beside it, and let a `go.work` above both `use` the one
  and `replace` the other, so that `go.mod` stays as it is.
- Change the commit the subject belongs to (`git commit --fixup`, `git
  rebase -i --autosquash`). Each has to build, and pass its tests, without
  those after it: `go test -tags without_openssl -run '^TestXbin' .
  ./internal/...`.
- Write the commits out again: `From:` and `Subject: [PATCH] <the first
  line>`, an empty line, the rest of the message, `---`, `git diff
  <commit>^ <commit>`.

Then `make gocryptfs-patch-test`, `make homes-check`, `make torn
TORN=-full`, and `make integration ONLY='^isolated/TestStop'`: only the tests
of xbind's stop see a gocryptfs that doesn't end when it should. A new flag
goes into `check_built` of `hack/build-gocryptfs.sh`.

**A patch never makes a file shorter than a program made it, and nobody is told
that it is.** The kernel keeps each file's length and pages in its own memory,
and a write waits there until gocryptfs fetches it. When the kernel hears of a
shorter length than it believes in (any `stat` by anybody brings that), it
makes zeros of its page at the new end, also of the bytes of a write on its
way. It takes care only with a write that makes the file longer. No power cut
is needed for that, and none of the patches' own tests has a kernel in it. Two
tries went wrong so, and each destroyed databases that use one journal again
and again (`journal_mode=PERSIST`, an exclusive lock) within minutes, beside
programs that look at the journal: a journal that was cut to nothing as part of
a write; and the same with its old length told for as long as somebody had it
open, for when the last one closed it the kernel still believed in the old
length. So where gocryptfs empties a file by itself (`xbin_length.go`: a journal
that begins anew, a file whose 18 bytes can't be read), it makes it as long
again at once, up to the end of its last block, with a hole. The length comes
first and the new header after it: a hole needs no room, so a full disk can't
come between the two. Who asks for the length just then waits. What the undo
log has to know about such a file's real end it keeps in memory.

**An old page can come back into the kernel's memory.** The kernel drops a
file's pages when it hears that the file was changed, also a page that a write
under way has just put there. Whoever reads it then gets it from gocryptfs as
it was before. The next look at the file mends that, but not after somebody has
set the file's mode or times: the kernel takes the new time from that answer
without a look at its pages. So those answers have a time that is off by a
nanosecond (`xbin_touched.go`), and the kernel looks again. What can't be mended
from here: two who ask at the same moment, of whom the second reads before the
first has dropped the pages. That takes a program that reads the database's
files without a pause while they are written to, and was so with every release.

`TestJournal…` and `TestWhatWasWritten…` in `internal/resenc` show the kernel's
part with a real mount: a write that is held up in the middle of its bytes while
somebody asks for the length, or reads the page and touches the file, and what
every way to look at such a file says (`stat`, a second handle, `mmap`,
`SEEK_END`, a copy by the kernel, the next mount). They need FUSE and
`XBIN_GOCRYPTFS`, and skip without. After a change to what a patch does to an
open file, also run SQLite itself for some minutes with rollbacks and commits
in every journal mode and under an exclusive lock, with pages of 4,096 and
65,536 bytes, with one connection and with a new one for each transaction,
beside programs that do each of these without a pause: `stat` the files, open,
read and close them, list the folder, set their time of access, keep them open
and read a page here and there, and read the database with SQLite. It takes
several kinds at once: the second fault above lost five of the six databases
with `PERSIST` and one connection within four minutes, and none with only one
kind of them. And on a disk that something else keeps full.

### The gocryptfs build is pinned, and a release fails without its pins

`hack/build-gocryptfs.sh` builds the binary that holds people's keys:
sources by module hash and commit, the builder image by an explicit
version and its digest (`BUILDER_IMAGE`, `BUILDER_DIGEST`), nothing
installed into the image (the patches are applied by `hack/applypatch`).
`deploy/publish-release.sh` and `hack/publish-helpers.sh` set
`GOCRYPTFS_REQUIRE_PINNED=1`, under which a missing or different pin, an
overridden image, a local build, or a patch test that did not run fails
the build. To move to another go: one lookup,
`docker buildx imagetools inspect docker.io/library/golang:<go>-alpine<ver> --format '{{.Manifest.Digest}}'`,
and both variables changed together. `hack/check-pins.sh` fails on a
missing pin, a moving tag (`alpine`, `latest`), an `apk` line, or a
release script without the flag.

## Exec guard (nothing runs as xbind on tile data)

`internal/confine` `TestNoDirectExec` fails `make test` when daemon code
(`internal/`, `cmd/xbind`) starts a program — `exec.Command`,
`CommandContext`, `exec.Cmd{}`, `os.StartProcess`, `syscall.Exec` — outside
`internal/confine` (the confined run), `internal/sandbox` (the sandbox
itself) and `internal/agent/host` (runs inside a sandbox), unless the call
carries `// exec-ok: <reason>` on its line or the two above. Tools on
workspace data — git on a tile, `go build` of a backend — go through
`confine.Git` / `GitRead` / `Run`, which sandbox them when isolation is on
(D78, [isolation.md](/docs/isolation.md) → "Confined tool runs"). An
`exec-ok` is for isolation-off paths and input only xbind writes; a reviewer
reads each one. The sandboxed half is exercised by `go test -tags=integration
./internal/confine/ ./internal/runner/` (needs `.rootfs` + user namespaces).

`TestNoPlainBind`, beside it, keeps a sandbox's mounts to what xbind named
(D257). A sandbox's bind (`sandbox.Bind`) and a confined run's working
directory and binds (`confine.Cmd`, `RO`, `RW`, `At`, `Git`, `GitRead`,
`DiskUsage`, `RemoveAll`, `CopyTree`) are host paths the sandbox's init
opens as they are named, following the links on the way: right for a path
whose every component is xbind's or the host's own, and a hole for one a
sandbox can write a component of — a tile's directory, a directory in one,
a nested tile, a file inside a resource — where a session puts a link after
any check. Such a path is named with the root it lies in and walked from it
without following a link: `sandbox.Beneath` / `Bind{Src: root, Sub: rel}`,
`confine.Cmd.Root`, `ROIn`, `RWIn`, `AtIn`, `GitIn`, `GitReadIn`. The test
type-checks every package under `internal/` and `cmd/` (go/types over the
export data `go list -export` names — it needs `go` on PATH and about a
second) and fails for a `sandbox.Bind` with a `Src` and no `Sub` and a
`confine.Cmd` with a `Dir` or `DirFrom` and no `Root` — by any name: an
alias, a dot-import, an elided element type — for a write to a Bind's
`Src`/`Sub` or a Cmd's `Dir`/`DirFrom`/`Root` wherever the value sits, a
Bind that follows its last link (`Follow`), a conversion to either type,
and any use of a *wrapper*, unless the place
carries `// bind-ok: <why>` on its lines or the two above. The reason
answers one question for each directory on the path — who can rename an
entry in it? — and a reviewer reads each one; "the caller checked it" is
never a reason (the check is over when the sandbox mounts).

A wrapper is a function (or a field holding one) that takes a plain path
from its caller: confine's `RO`, `RW`, `At`, `Git`, `GitRead`, `DiskUsage`,
`RemoveAll`, `CopyTree`, and the daemon's helpers over them, listed in the
test (`bindWrappers`). Its own bind-ok says "the caller's word", so every
*use* of it needs a bind-ok where the path is chosen. The list cannot fall
behind: a bind-ok that vouches for a string parameter of the function it
sits in fails unless that function is listed. When the test asks you to
list a function, first see whether the path is a root plus something —
then name it that way (`sandbox.Beneath(root, …)`, `Cmd.Root`) and no
exemption is needed.

What it cannot see: a root chosen wrongly for the root-relative forms, a
path that reaches the site through a local variable, a Bind built by
reflection. The other line is the init itself, which opens every source
once and mounts the file it opened (`internal/sandbox` `bindSource`). The behaviour is exercised by
`go test -tags=integration` over `internal/sandbox`, `confine`, `term`,
`runner`, `tilesbx`, `checkpoint`, `deployments` and `broker` (the
`…SwappedForALink` and `…SwapRace` tests).

Its sibling `TestNoCGIHandler` fails when daemon code imports `net/http/cgi`
— no exemption, no annotation. `cgi.Handler` execs a program from inside the
standard library, where the regex above cannot see it; it is how the removed
`cgi` runtime ran a tile's handler on the host as xbind (D117). Tile code
runs in a backend's sandbox, never through the proxy.

`TestNoFollowingHostWalks`, in the same package, keeps xbind from following a
symlink a tile planted: inside a work tree, a resource mount, an extracted
checkpoint or a quarantine, a host-side `os.Open`/`OpenFile`/`ReadFile`/
`ReadDir`/`Stat`/`Chmod`/`Chown` or `filepath.Walk`/`WalkDir`/`EvalSymlinks`
would follow wherever the tree's writer points it (and an open blocks on a
FIFO). In the packages and files that open those trees
(`internal/checkpoint`, `internal/deployments`, the deployment files of
the registry, server, broker and runner, and the broker's code API,
`code.go`, with the editor's write, `codewrite.go` — its
`nofollowScope`) every such
call carries `// walk-ok: <why>` on its line or the two above (an
xbind-owned file under `data/deployments`, say); `fsutil.OpenBeneath`/
`OpenIn`, `os.Lstat` and `os.RemoveAll` need none. Its behavioural half
drives checkpoint capture, extraction and GC, the drift count and the
backup of a checkpoint store through a hostile tree aimed at a FIFO. And
`TestIntegrationPackagesListed` fails when a package with
`integration`-tagged tests is missing from `make integration`'s suites
(`hack/integration.jsonc`), which is how `internal/sandbox`'s tests once
went unrun.

`TestOnlyThisPackageOpensTerminals` (`internal/pty`) keeps pseudo-terminals
to that package (D257). The library xbind used before
(`github.com/creack/pty`) names a stack variable to the kernel as a
`uintptr` and makes Go calls before the system call; when the runtime
moves the stack in between it opens `/dev/pts/0` — another session's
terminal — in place of the new pair's slave. Anything that needs a
terminal takes `pty.Open` / `pty.Start` / `pty.StartWithSize` /
`pty.Setsize` from `internal/pty`. The rule behind it, for any system call
written by hand: `uintptr(unsafe.Pointer(p))` appears in the argument list
of `unix.Syscall*` itself, never in a call to a Go function that makes the
system call later (`unix.Prctl` with a pointer argument is one).

`TestEveryProxyAnswersThroughServe` (`internal/revproxy`) keeps one rule for
when a backend's answer goes on to whoever asked: a reverse proxy anywhere in
`internal/` is made for one request and answers through `revproxy.Serve`,
which sets `FlushInterval`. Streams go on piece by piece, a short answer in
one write, one that breaks off is cut after what came of it.

## Size budget (the ratchet)

`internal/sizebudget` reads `hack/size-budget.txt` (`<path> <max-lines>
[ceiling]`) and fails `make test` when a listed file grows past its budget,
when an unlisted non-test Go file or a shipped `.js`/`.mjs`/`.html` passes
1000 lines, or when a listed file has shrunk below 90 % of its budget —
then the number in the file comes down, so a split never quietly regrows.
A budget marked `ceiling` is room a core file may grow into (the agent
template's `agent.js`, 1500) and is never asked to come down. Raising a
budget is the wrong fix for an ordinary file; splitting it is the right one
(the admin console's tabs and the shell's children are the pattern). The
seed numbers are the sizes on 2026-09-09; `notes.js` (prose in JS) is
listed deliberately. The caps were 800 (Go) and 900 (JS) until D219.

## Docs check (decision ids, links, plan status)

`internal/docscheck` fails `make test` when:

- a decision id (`D48`, `ND8`, `ING-3`, `IFACE-1`, `VD-2`, …) cited anywhere
  in `docs/`, `plans/`, `internal/`, `web/`, `workspace-template/`, `cmd/`,
  `sdk/` or the builtin trees has no definition — a bullet or heading opening
  with the bold id — in any `plans/*.md` (core `D`/`ND` numbers live in
  `plans/DECISIONS.md` and the archives it indexes, `plans/decisions/
  D<first>-D<last>.md`; the per-domain series in their design record). A
  trailing letter (`D17a`) names a labelled sub-point of the base entry and
  resolves to it;
- a core `D` number has more than one entry across the decision log and its
  archives, an archive is missing from the log's index, or holds a number
  outside the range its name says. The log keeps the recent entries; when it
  passes about 450 KB its oldest whole entries move, byte for byte, into a
  new archive (it is not embedded, but `large-files` caps it at 1 MiB);
- a relative or `/docs/`-absolute markdown link in `docs/` or `plans/` points
  at a file that does not exist;
- a `plans/*.md` has no `> Status: live | implemented | superseded |
  historical` line in its first 12 lines. *live* = still steers work;
  *implemented* = shipped as described, kept as rationale; *superseded* =
  read the newer record; *historical* = no longer applies.

So a new decision is written once, in the log, and cited by id everywhere
else; a design record that stops being true gets its status flipped rather
than deleted.

`TestDecisionClassesHaveWords` (same package) reads every
`"decision:<what>"` class xbind writes to a person's log out of
`internal/`'s Go source and fails while one has no sentence in
`web/agent-chrome-words.js` `DECISION_WORDS` (the log once said "You
allowed a request" for every class it didn't know). A class written as
`"decision:" + <expression>` must have the expression's values named in
the test; give a new class its words there and its line in
`hack/agent-did-words.test.mjs`.

`TestDeploymentWording` (same package) guards the vocabulary of tile
deployments and live reload: the prose strings of the terminal window's
modules (`web/deploy-state.js`, `web/deploy-panel.js`, `web/frame-deploy.js`,
`web/bx-deploy.js`) and of bx's live-reload, deploy, promote, rollback and
deployment commands, the builder page
`docs/tile-deployments.md`, and every docs section whose heading names live
reload or tile deployments may not use a word another feature already owns —
identity, instance, environment, snapshot, version, preview, slot, "pause
the tile", ⏸ … (the list in the test, each with what to say instead). It
also wants the builder page linked from `docs/index.md` and
`docs/elements.md`, and "no deploy step" still said in the scaffold's
`AGENTS.md`: a tile that never opts in has none. A new user-visible file of
the feature joins `wordingSources`.

## Releasing

```
make release TAG=v0.3.44            # hack/release.sh
make release TAG=v0.3.44 RELEASE_FLAGS=--dry-run
```

The script: preflight (tag shape, clean tree, on master, `gh` authenticated)
→ `make check` → `make vulncheck` (below) → annotated tag + push of the
branch and the tag → build and publish from a **detached worktree of the
tag** (`deploy/publish-release.sh` builds whatever checkout it runs in; an
edit on master during the build must not leak into the bundles) → watch the
commit's CI runs → `gh release view` → prune `dist/` to the two newest
tags' bundles and logs. `--no-check`, `--arch`, `--no-watch`, `--keep N`,
`--allow-branch` exist for the unusual day; the release notes and the
changelog entry are still yours to write.

**The build and the upload** (`deploy/publish-release.sh`; its header has
the details, `--dry-run` prints the sequence). Both architectures' base
images build at once from the start, the binaries beside them one arch
after another (`make build` writes the shared `bin/`; this machine's arch
last, so `bin/` is left with binaries that run here). An arch is packed as
soon as its binaries and image are there, to a `.part` name renamed when
whole, and uploaded as soon as it is packed, to a **draft** release. When
every bundle is up the manifest goes up, the assets are checked against
what was packed, and the draft is published. Installers and the QA box
fetch `releases/download/<tag>/release-manifest.json`, which a draft does
not serve: before the publish they see the tag without a manifest (as
during any build: the installer builds from source, `--prebuilt-rootfs`
refuses, the QA box waits), after it everything at once. A release that is
already published (a re-run) is never made a draft again: its bundles go up
when all are packed, then the manifest. A failure of any step stops the
others and publishes nothing; a draft left behind holds what was uploaded,
and the next run reuses it. The terminal shows a line per step with its
time; each arch's output is in `dist/logs/xbin-<tag>-<arch>.log`, a line
prefixed by its step. `--build-only --out DIR` builds and packs both arches
with no tag, gh or upload: a rehearsal. `hack/release.test.mjs` (`make
js-test`) holds the order against a fake `gh`.

**The base image's build cache.** With `XBIN_BUILDX_BUILDER=<builder>` (a
BuildKit builder, `docker buildx ls`) the base image is built there by
`hack/build-rootfs-buildx.sh`, for every arch or those in
`XBIN_BUILDX_ARCHES` (e.g. `arm64`, when the engine's own cache keeps the
native arch warm). Its cache is exported to
`XBIN_BUILD_CACHE/<arch>` (default `~/.cache/xbin/rootfs-buildcache`;
`off`: none) with every layer of the build (mode=max) and imported by the
next one, so a builder created for each release starts warm: arm64 under
qemu takes about 13 minutes cold and under a minute from the cache. Each
build exports a new one beside it and replaces the old one whole once the
build succeeded, so it holds one build's layers (about 2.3 GB for arm64);
a failed build keeps the previous one. The image is still loaded into the
engine and a container of it exported (the tree is made as
`hack/build-rootfs.sh` makes it): the builder's own filesystem export
(`--output type=tar`) walks its live snapshots, where a step that only
touches a hardlinked file (each `bun add -g` re-chmods every global bin)
copies that name up and breaks the link that the image's layers keep — 13
links and a second copy of the 335 MB arm64 `claude` binary, depending on
whether the builder ran the steps or took them from a cache. With a warm
cache the load costs seconds. `hack/build-rootfs.sh` itself is unchanged:
its bytes are part of the base version, and the buildx script stamps the
same hash. Without a builder the engine builds as before (an image name per
arch, `xbin-rootfs:dev-<arch>`, so the two build at once) and nothing of
ours is cached.

**A bundle must stay under 2 GiB**: GitHub refuses a larger release file.
`deploy/publish-release.sh` packs at zstd level 19 with a 128 MiB window
(`--long=27`, the largest a plain `zstd -d` — what `install.sh` runs — reads
without flags) and refuses a bundle over the limit before it is uploaded —
before the release is created when it is the first one packed, and with
nothing published when another is already up. The tag is pushed by then:
the cure is a lighter base image and the next tag. v0.3.98 met the limit
(2.15 GiB at the old level 6, after the coding agents' versions moved; 1.74
GiB as packed now), and its bundles were packed again by hand from the same
files.

**The vulnerability gate** (`make vulncheck`, `hack/vulncheck`) runs
govulncheck, in source mode, over the Go a release builds from this
checkout. It scans these targets:

- `xbind` and `xbind/arm64`: xbind's programs (`./cmd/...` with the repo's
  `go.work`), as `make build` builds them for each bundle (CGO_ENABLED=0,
  linux/amd64 and linux/arm64);
- `relay` and `sdk`;
- each builtin tile's and template's backend, against its own
  `go.mod.tile` and `go.sum`, read-only, through a `go.work` shaped as the
  one xbind builds it with (the sdk replaced by the checkout). A
  requirement or checksum that's missing fails the gate; it is never
  fetched.

It fails on a known vulnerability their code *reaches* (a call path, not
just a required module) that `hack/vulncheck-allow.txt` doesn't list. An
entry there reads `<OSV id> <target> # <why>`; keep the file empty or
nearly so, and fix the finding instead (bump the dependency, and for a
builtin bump its tile version too). Standard-library findings gate xbind's
programs and the relay only. They are judged on the release of the `go`
running the gate: `go1.27.0-X:nodwarf5` counts as go1.27.0, and a devel
go fails the gate (govulncheck would match it against no advisory). So run
it with the go that builds the release, and keep that go current. A tile's
standard library is its workspace host's Go. Go the bundles carry without
building it here is **not** scanned: the prebuilt helpers (`bin/gocryptfs`,
pinned in `hack/helpers.sha256`) and the rootfs's tools (gopls, dlv).
`--no-check` doesn't skip the gate. It needs network (the vulnerability
database, each module's dependencies), so it is not part of `make check`.
`make vulncheck VULNCHECK=<target…>` checks some targets only.

**The sidecar's gate.** xbind embeds the app tunnel's iroh sidecar
(`sidecar/xbin-iroh`, Rust, D204), which govulncheck can't see. Right after
`make vulncheck`, the release runs `hack/build-xbin-iroh.sh --deny`:
`cargo deny check advisories licenses` (cargo-deny pinned in the script, in
the sidecar's builder image) against `sidecar/xbin-iroh/deny.toml`. A RustSec
vulnerability anywhere in its graph fails it; an *unmaintained* notice fails
only on a crate the sidecar depends on directly (one deep in iroh's graph is
iroh's to replace). Licences: the permissive list in `deny.toml` only — no
copyleft (GPL, LGPL, AGPL, MPL, EUPL…), and a licence the list doesn't name
fails until someone reads it and decides. Fix a finding by bumping the crate
(`cargo update -p <crate>`; `iroh` is pinned `=1.x.y` in `Cargo.toml`), and
the release builds the new `Cargo.lock` (`--locked`).

**The icon renderer's module.** Tile icons' SVGs are drawn by resvg compiled
to WebAssembly (`sidecar/xbin-icon`, D368) and run inside xbind by wazero
(`internal/tileicon`). A `.wasm` is the same file on every architecture, so
the built module is committed: `internal/tileicon/xbin-icon.wasm.gz`, with
its sha256 in `xbin-icon.wasm.sha256` beside it (`TestModuleIsPinned`
checks the embedded one against it; `TestModuleImports` that it imports
nothing). `make dev`, `go test` and CI's unit jobs need no docker or Rust.
After a change to the crate (or a resvg bump: `=0.x.y` in `Cargo.toml`, then
`cargo update -p resvg`), run `make icon-wasm` — `hack/build-xbin-icon.sh`
rebuilds it in the iroh sidecar's digest-pinned builder with the wasm32
standard library added, `--locked`, at fixed paths — and commit both files.
The release runs `hack/build-xbin-icon.sh --deny` (cargo deny over the
crate, `sidecar/xbin-icon/deny.toml`: the sidecar's rules) and `--verify`,
which rebuilds the module from scratch and fails unless it is the committed
one byte for byte; so does CI's `icon-check` job. A build that differs
without a crate change means the build isn't reproducible any more (a
different builder image, a path in the output): find why rather than
recommitting.

## Embedded assets

`assets.go` embeds five trees into every xbind byte-for-byte: `web/`
(served at `/vendor/…` and the injected client), `docs/` (served at
`/docs/`), `workspace-template/` (copied by `xbind init`),
`builtin-tiles/` (copied by `bx tile import`) and `builtin-templates/`
(copied by *new from template*). What lands in them is therefore a release
decision, and `assets_test.go` refuses:

- **compiled binaries** (ELF magic anywhere). A bare `go build` inside
  `builtin-tiles/<t>/backend` leaves `backend/backend`; that once rode along
  in every xbind (+10 MB) and would have been copied into workspaces by
  `bx tile import`. `.gitignore` covers those paths, and the copier
  (`internal/builtins` `strayBuildOutput`) skips an ELF named after its own
  directory even when it finds one in a workspace template. xbind never runs
  an in-tree binary — Go backends compile into `.xbin/build/`; a compiled
  file not named after its directory (a tool a tile ships under `bin/`) is
  never matched.
- **files over 512 KB** outside `web/vendor/` — the vendored frontend deps
  are the only big files by design. A doc that grows without end is split
  before it gets there: the protocol reference is one page per topic
  (`docs/protocol/<topic>.md`, Route inventory below), and the changelog
  keeps its recent weeks in `docs/changelog.md` with older months moved,
  unchanged, to `docs/changelog/<YYYY-MM>.md` and listed under its "Older
  entries" — cut whole months from the old end, leave the top to the
  entries being added.
- **an `API.md` within 16 KiB of that cap** (or a part split out beside
  it, `API-<part>.md`; `TestAPIDocHeadroom`). It is read whole — by `bx
  api`, the workspace agent's `tile_api_doc` and every `/code/file` reader,
  whose own cap is 512 KiB and which answer no content past it — so the
  test fails while a split still has room to be made: move a
  self-contained section into `API-<topic>.md` beside it and leave a short
  section that names it and says how to read it (`tile_api_doc {tile,
  file}`, `bx api <tile> API-<topic>.md`), as the agent template's
  `API.md` does for `API-projects.md`; or cut what is stale.
- **nested repos and dependency trees** (`.git`, `node_modules`, `.claude`,
  `deps`): `all:` embeds dotfiles too.
- **pointers into `plans/`**. The design records are *not* embedded, so a
  `plans/x.md` citation in a served doc, the scaffolded `AGENTS.md`, or an
  imported tile's comments is a dead path for the reader. Cite the served
  docs (`docs/auth.md`, `docs/overview/11-interfaces.md`, …) and decision
  IDs (`D48`, `ND8`, `ING-3`) instead; the decision IDs resolve in the repo's
  `plans/DECISIONS.md`, and `docs/overview/00-index.md` tells a reader where
  the design records live. In Go/JS source that only the repo sees
  (`internal/`, `cmd/`, `sdk/`), `plans/` citations are fine and welcome.

The test walks the real embed, so it catches anything `go:embed` picked up —
run `make test` after adding files under those trees.

xbin's mark ships in `web/` as copies of the brand's masters (D183;
`plans/brand/marks/` in the repo), and `TestProductMarksAreTheMasters`
holds `/vendor/favicon.svg` (the hinted favicon) and `/vendor/logo.svg`
(the lockup with wordmark A) to them byte for byte. The PNGs beside them
are rendered from the masters, never from each other: `favicon-32.png`
from `favicon-32.svg` (`rsvg-convert -w 32 -h 32`), `favicon.png` and
`favicon-256.png` from `mark.svg` (512 and 256), `logo.png` from
`lockup-a.svg` (1200 wide), and `apple-touch-icon.png` is the site's
(180, from `icon-1024.svg`). The drawings inlined where no image may load
— xbind's own pages (`internal/server/brandmark.go`) and the shell's
default brand (`shell/shell-brand.js`) — are checked against `logo.svg`'s
paths by their tests. The iOS app draws the mark and wordmark A from the
masters' path data (`XbinBrandPaths` in the renderer's model) and its icon's
layers are the master's b and x; `BrandMastersTests` checks both against
`plans/brand/marks/` (D185). A swap of the wordmark (A for B) changes all of
these together.

## Go builds of tiles: when they run, and the shared Go caches

A tile's Go backend is built in a sandbox (`internal/runner/build.go`,
[isolation.md](/docs/isolation.md) → Confined tool runs). Two things keep that
from costing more than it must; the files named here say how each works.

**No build where nothing has changed** (`uptodate.go`, `buildreads.go`). After
a build that went well xbind writes down what it read, in
`.xbin/cache/tile/<key>/built.json`. A start looks at all of it again, about 1 ms
for a small tile and 5 for one of a thousand files, and builds only when
something isn't as it was, or can't be told. Whatever else a build comes to read
has to be added to `readsOf`, with a case in `TestNoBuildWhereNothingChanged`:
what is missing there is a tile that goes on with its old code, and nothing says
so. xbind's log says for each build what had changed (`go build … changed=…`),
and for one that isn't written down why. `XBIN_GO_BUILD=always` has every start
build.

**Shared caches** (`sharedcache.go`, `gocaches.go`, `internal/gocache`). What
programs use of Go's library, and SQLite's packages in the version
[resources.md](/docs/resources.md) names, are compiled once for the server:

| in `.xbin/cache/go-shared/` | | size |
|---|---|---|
| `library-<go>/` | a build cache with the parts of Go's library that `libraryParts` names, and all that they need. What is for work on Go code itself, for tests and for measuring isn't in it: a tile that uses some of that compiles it for itself | 115 MB |
| `sqlite-<version>/` | one version of SQLite: the `go.mod` and `go.sum` it is made from, whose hash is its name, and its sources (`mod/`, a module cache) | 290 MB |
| `sqlite-<version>/go-build-<go>/` | what those compile to: a build cache beside the library's | 60 MB |

- **xbind makes them itself**, for Go 1.26 and later: the library 20 s after a
  start that finds it missing, SQLite's part after a build of a tile whose go.mod
  files name that version, and either at once for a build that waits for it
  (below). `<go>` is the Go that builds, by its programs' paths, sizes and times
  (`goID`); what another one compiled is removed. Each part is a confined run
  behind everything else. The library takes 22 s of processor time on a fast
  machine and SQLite 15 s, and the largest compiler holds 290 MB of memory for the
  one and 620 for the other: the background waits until 600 MB and 1 GB are free,
  and 3 GB on the drive. SQLite's sources come from the host's module cache, or
  from the operator's `GOPROXY` (Go's own where none is set). A part that can't be
  made is tried again after ten minutes, then ever more rarely, and builds go on
  without it. With settings of the operator's for Go (`goSettings`) each tile
  compiles for itself, and so does one whose go.mod asks for a newer Go than the
  server's own: the base image's builds it (`goBuild.toolchain`).
- **A build that begins with an empty cache waits for them** (`awaitShared`): a new
  tile's, and after an update of Go every tile's, until one of its builds has gone
  well (`full` in `modules.json`). The first makes what it lacks, with all
  processors, and the others wait for that, 20 minutes at most; for what has to be
  downloaded, and for what the background is at, five. Otherwise each tile
  compiles Go's library for itself: a server with two processors and 2 GB answered
  for none of its 25 tiles in 25 minutes.
- **A tile whose code hasn't changed isn't built at the price of the server**
  (`forWantOfMemory`): Go's library takes 400 MB to compile, and modules that no
  cache has up to 700. Where less is free, a tile goes on with its program of the Go
  before until a start finds enough; its log and xbind's say so. One that has none
  is built whatever is free.
- **As many builds run at once as the memory holds** (`buildRoom`): one for each
  512 MB and two for each processor at most; one with modules to compile takes the
  room of three. One that takes longer than three minutes gives its room back: it
  most likely waits for a download.
- **Builds end with xbind** (`StopBuilds`), and it waits for their processes to be
  gone: one that is left in the unit's cgroup makes systemd's next start fail.
- **A build asks the shared caches through `bx __go-cache`** (`GOCACHEPROG`) and
  writes into the tile's own cache alone. One whose helper fails is run again
  without it, and the log says so.
- **A tile that has a cache from before is built as before**, with its own caches at
  their own paths (`modules.json` beside them), until another Go builds: the
  modules' path is part of what is compiled (`TestSharedGoKeepsAnOldTilesCache`).
- **A version of SQLite is never removed.** A tile whose go.mod files require
  SQLite's modules and nothing else has no copies of its own
  (`TestSharedGoOutlivesAVersion`).
- **Never beside a tile's own build where less than 1.5 GB are free**
  (`sharedaside.go`): a large tile's compiler takes 750 MB by itself. What is
  made in the background waits until no tile has been built for 20 s, ends when a
  tile's build begins, and begins anew after it.
- **Another version of SQLite**: change it in `builtin-templates/agent/go.mod.tile`
  and its `go.sum`, copy the lines into `internal/runner/sqlite/go.mod.txt` and
  `go.sum.txt`, and name it in `docs/resources.md` and in
  `workspace-template/AGENTS.md`; `TestOneSQLite` compares them. Each server that
  uses it then has both, 350 MB more.

All of it can be deleted while xbind is stopped, and is made again; for SQLite's
sources that takes a network, and so does the next build of a tile that uses
them. `XBIN_GO_CACHE=own` has each tile use its own caches alone, and makes no
shared ones.

## Editing the scaffold: the dev overlay

A workspace owns its copies of `workspace-template/` (the shell, the admin
and organisations tiles, the welcome app…) from `xbind init` on, and `--dev`
only serves `web/` and `docs/` from the source tree. `--dev-overlay DIR`
(dev only) makes the `/c/` static plane look in DIR first: `make dev` and the
UI harness pass `workspace-template/`, so an edit to `bx-shell.js` or
`admin.js` is live on reload with nothing copied into `devws/`. Files only —
manifests (`xbin.json`, `scope.json`) always come from the workspace, because
the registry read those and grants, chrome and inject state must agree with
what is served; a file only the overlay has (a scaffold file you just added)
is served too, so no re-init is needed. `internal/server/overlay_test.go`
pins the rules.

## The legacy-workspace fixture (never break users)

`test/legacy_workspace_test.go` (in `make integration`) ages a fresh
scaffold into what an old workspace looks like — a legacy shared `home/`
with real data, no `homes/`, no backfill ledger, no builtins provenance
(an *adopted* workspace), no `tiles/organisations`, a `.gitignore` without
`homes/` — and boots the real binary on it twice. The first boot may
change only the paths the contract allows (`.xbin/`, `data/`, `homes/`,
the removed `home/`, the essential `tiles/organisations/`, `go.work`,
`.gitignore`, `AGENTS.md`/`CLAUDE.md`, materialised `deps/`) and must
leave the root `xbin.json` byte-identical; the second boot must change
nothing at all. A second test asserts the hard stop when both `home/` and
`homes/` hold data. **Every new boot-time migration extends this test**
(docs/compat.md rule 9): add what it may touch to the allowed list with
the reason, and make sure the second boot still changes nothing.

`TestLegacyWorkspaceNoDeploymentState` (beside it, and in-process as
`TestLegacyWorkspaceNoDeploymentStateInProcess`) boots the same aged
workspace and asserts that tile deployments add nothing to it: no
`data/deployments/`, `data/checkpoints/` or `.xbin/deploy/`, the cron and
bus-subscription stores byte-equal, an old tile repository's HEAD, config
and refs untouched. New assertions go in new functions reusing the
fixture's helpers; the fixture and its allowed list don't change.

The same fixture boots **in-process** in `internal/boot`
(`TestLegacyWorkspaceBootsTwiceInProcess`, part of `make check`, 0.2 s):
`boot.Run(ctx, cfg)` with a `:0` listener, `NoPrivileges`, and a cancel
once `/healthz` answers. Extend both when a migration lands — the
in-process one is the fast loop, the binary one proves the packaging.

## Boot (`internal/boot`)

`cmd/xbind/main.go` parses the command line and owns the log level, the
signals and the exit code; everything else is `boot.Run(ctx, cfg)`.

- **`boot.Config` is the one list of settings.** Its struct tags declare
  the flags (`RegisterFlags`: a flag's default is its env value, so the
  precedence is flag > env > default) and render
  [config.md](/docs/config.md); `TestConfigDoc` fails when the page is
  stale — `UPDATE_DOCS=1 go test ./internal/boot -run TestConfigDoc`
  rewrites it. A setting another package reads where it is used gets a
  `readBy` tag instead of a code move, so the reference stays complete.
  Adding a flag or variable: a field with tags, then regenerate the page.
- **`boot.Steps` is the boot order.** Sixteen named stages; the edges
  that carry migrations (workspace before privileges, users before homes,
  registry before broker, …) are comments on the list and assertions in
  `TestStepsOrder`. A new migration is a step (or a line in the step that
  owns its data) plus a line in the fixture test's allowed list.
- **Nothing in `boot` exits or handles signals.** Failures are errors
  prefixed by the step name; the console listener, the privilege drop
  (`Privileges`), a `Ready` callback and stdout are injectable, which is
  what lets a test boot a workspace in-process. `Broker.Close` releases
  what a boot holds (the KV database's file lock, cron, the disk
  monitor) so the same process can boot the workspace again.
- **`ResolveVaultMode`** is the one pure decision (passphrase → env
  unseal; `--insecure-vault`/`--no-auth` → plaintext; `--dev` → dev key;
  else sealed or locked), table-tested.
- **An end-to-end test waits for the daemon, never for time.** The
  in-process rig of the hold and tile-tool tests (`turnhold_e2e_test.go`,
  `settle_e2e_test.go`) has `settle`: a barrier through the watcher's
  event queue (`watch.Watcher.Sync`), then nothing under way and no step
  counted across it in the watcher, the hold tracker and the runner
  (their `Activity`), then a hub event the rig must receive. A count of
  reloads or builds after it is a proof that none came: whatever a broken
  hold would have driven has happened and been seen. A scripted step that
  must last ("the turn runs while…") waits on a `gate` the test opens once
  it saw what the step stood for. Cases share the daemon and run at once
  on tiles of their own; one that touches what all share (the process's
  environment, a workspace setting) runs alone, first. `watch.Watcher.Hold`
  forces an order the watcher's timing decides otherwise (a save taken in
  before a turn ends, handed over after the release). What stays real
  time is a product timer under test (the door's `wait_seconds`, the
  detached turn's 5 s quiet).

## Server helpers and durable writes

- **Every non-2xx answer of the built-in API goes through
  `server.WriteError(w, code, msg[, docs])`** — the `{"error", "docs"}`
  shape is a wire contract; `server.WriteOK(w)` writes the historical
  `{"ok":"true"}`; `server.DecodeJSON(r, v)` decodes strictly (unknown
  fields are 400s). A handler that must accept unknown fields from older
  clients decodes by hand and says so in a comment.
- **Every on-disk store writes through `fsutil.WriteFileAtomic`** (same-dir
  temp, fsync, rename, fsync dir; the temp name `.<name>.<random>.tmp` is
  ignored by the workspace watcher). `WriteFileAtomicIn` creates the parent
  first. A file in a tile, which its agents and shells save too, is written
  with `fsutil.WriteIn` and removed with `fsutil.RemoveIn`, with a `Check`
  that says whether what is there is still what the write was decided on:
  the new file and the old one change places in one step (`renameat2`'s
  exchange), what came out is asked about again, and somebody's save in
  between is put back. A `Check` that reads, compares and then renames by
  hand loses such saves. A write that is killed leaves
  `.<name>.<16 hex digits>.tmp` beside the file (`fsutil.IsTemp`): the new
  text before the exchange, the old one after it; the next write of that
  name removes it once it is an hour old. A plain `os.WriteFile` is for content that is not state: a
  scaffold file being seeded, a clone's rewritten source. A file xbind
  changes at the workspace root while terminals read it is rewritten with
  `fsutil.WriteFileInPlace` instead, only when it changed: the terminal
  read guard allows a root file by its inode, so one renamed over it is
  unreadable in every open session (isolation.md → read guard). The write
  is never truncated first (one write, padded with newlines to the old
  length, then cut), but it isn't atomic, so only two kinds of file may be
  written so: one whose next generation repairs a torn write (`go.work`,
  a restricted view's copy), and the workspace `xbin.json`, which goes
  through its journal (`internal/registry/wsfile.go`: the whole manifest
  to `.xbin/xbin.json.journal` first, finished from there after a crash
  before the registry is opened). xbind's own reads of either take the
  same lock as its writes; nothing else in xbind reads the manifest file
  (the registry's copy: `Workspace`, `ImportMapFor`).
- **The broker is being split into planes** (D63). `internal/obs` was
  the first: tile status reports, per-user prefs and backend logs as a
  `Plane` whose fields are exactly the answers it needs from the rest
  (the workspace root, the hub, `IsAdmin`, `HasComponent`); the broker
  builds and mounts it in `Register`, and its tests run on a fixture of
  those answers, not a whole broker. Lifting the next plane: pick a file
  set that touches only its own state (the per-file field map in the
  decision), give it a struct with those answers as fields, move the
  files and their tests, keep every `RegisterAPI` literal (the route
  inventory scans `internal/`), and expect a wire-identical diff.
- **What the broker decides for the server is one interface,
  `server.Policy`** (`internal/server/policy.go`): admin status, tile
  owners, bus visibility, the interface meta a document gets, the sandbox
  tokens its grants unlock, code grants on the static plane. The broker
  installs `brokerPolicy` at boot (`InstallPolicy`); a server without one
  runs `NoopPolicy` — owner-only and fail-closed — which is also what
  tests start from (embed it and override one answer). A new question the
  server must ask the broker is a method on `Policy`, never another
  nullable func field.

## Encrypted volumes (`internal/resenc`)

Each filesystem, sqlite and blob resource is a gocryptfs volume, and its
decrypted view is mounted while somebody has it and for a while after. Nothing
can ask the kernel whether a view is in use (the package's comment says why), so
there is one rule, and it is for everybody who touches one:

- **Who reads or writes a view, or gives it to a sandbox, has it** from
  before it is mounted (`Manager.Use`) until the last process that can reach
  it is gone (`Held.Release`). Files are reached beneath `Held.Root`, never by
  a path: once a view is gone, its path leads to the bare folder, and what is
  written there lies on the disk in plain.
- **Who needs a volume for himself** (a reset, a restore, a delete, a copy of
  the ciphertext) shuts everybody else out (`Manager.Exclude`), and touches
  the ciphertext only when that has answered.

Somebody who breaks it shows up later, at a tile that loses its writes. That
is why xbind says it as soon as it can be seen: an error in the log, "a volume
that was unmounted is still in use by somebody xbind doesn't count", with the
processes' names, and `Manager.Lost` counts them. It is 0 at the end of every
test.

Which volumes a version of a tile gets is said in one place (`volumesOf` in the
broker's `volumes.go`). A version has them from before the one it replaces is
touched until its last process is gone (`internal/runner/volumes.go`), a tile
sandbox does the same (`internal/tilesbx`), and a blob request has its volume
until its answer is out (`blobVolume`). Whether a tile may start (`holdReasonOf`)
is asked at every request, so it only answers: a mount, a wait or a look into a
view there would stand in the way of all of them.

**In tests**, `internal/resenc/resenctest` stands in for gocryptfs and FUSE:
the Manager is the real one, a view is a plain folder that is there while its
volume is mounted, and a `Bind` is a sandbox's own bind of it. It fails the
test when something happens that never may: a second gocryptfs on one
ciphertext, a view unmounted under a sandbox that has it, a ciphertext removed
under its view, plain files where a view was. `Manager.OnStep` forces an order
of events. No script that "mounts" by exiting 0: a view that isn't there is no
view.

`TestRealStorm` has everybody at once over the real program with real sandboxes.
It needs FUSE, user namespaces and a gocryptfs with our patches (`XBIN_GOCRYPTFS`),
and skips without. Run it for longer (`XBIN_STORM_SECS=90`) after a change to the
package.

### Who waits for whom around a tile's data

A backup, a reset, a restore, a seed, an offload, a delete, a seal, a start, a
stop, a person's upload and a download can all want the same data at the same
moment. Whoever adds one of them, or a wait to one, keeps to this.

**The order**, from the outside in. Nobody who has one of these waits for one
above it:

1. the tile's lock in the deployments plane (`tileLocks`). An act on data takes
   none.
2. the tile's backup lock: `holdBackups` for a backup, `takeBackups` for an act
   that removes what a backup reads. (A restore of a whole tile takes none: its
   flag keeps new backups away, and the volumes tell it of one under way.)
3. the act's flag (`holdNS`, `holdScopeForDelete`). It is no lock: who comes from
   here on is refused, or waits a while and is told to come again.
4. the stops of backends and tile sandboxes. No lock of the runner's is held
   while somebody is waited for, and a version lets its volumes go before
   anybody hears of its end (`instance.over`).
5. the write gate (`gates`): no write by the API is under way.
6. the volumes (`Use`, `Exclude`). A volume's `work` before the manager's own
   `mu`, and nobody has the `work` of two.
7. the locks of tables in memory (`nsTable.mu`, `holders`, the registry's, the
   runner's `partAdmission.mu`, then a state's, then its own). Nothing that can
   take long is done under one of these: no file of a tile, no child process,
   nobody's connection. One lock for the whole workspace that is held over a
   file is a queue of all tiles as soon as the drive is slow. (Where this isn't
   so yet: what a pinned tile declares is asked under some of them, and that
   unpacks its checkpoint if its tree is gone from `.xbin/deploy`; the records of
   people and the list of backup keys are each read and written under one lock.)

**Each wait has an end.** Who is waited for may be stuck in the kernel, or be a
laptop that was closed in the middle of an upload.

| who waits | for | how long | and then |
|---|---|---|---|
| an act | a backup, an upload, a download | `actWait` 10 s | it is cut off, and gets `cutWait` 10 s; then the act is refused with 409, and nothing was touched |
| a write by the API | an act that has the gate | `nsWriteWait` 30 s | 503 with `Retry-After` |
| a start | somebody who has the volume in the other mode | `modeWait` 10 s | it can't have it now, and is tried again |
| whoever wants a volume | its mount | `mountLimit` 60 s, `mendLimit` 2 min more after a power cut | the mount is ended; `workWait` 90 s for who only stands behind it |
| a stop | the backend | `stopWait` 5 s, `killWait` 10 s | it goes on, and the volumes stay counted |
| a stop of many sandboxes | one that just starts, or is copied | `endWait` 15 s | its processes are ended, and the stop goes on |
| a seal | the stops, then a mount under way | `sealStops` 20 s, `sealWait` 10 s | the views are taken from whoever is left |
| the saves | a sweep of all data | `sweepBeside` 1 s | the sweep goes on beside them |
| the end of xbind | a sweep | `sweepEnds` 5 s | the next start's sweep goes on |

A sweep (`aSweep`) waits for nobody and cuts nobody off: it comes again. What
somebody started and must hear of is never cut off without a word: a download
breaks off instead of ending early, and a cut backup is an error, not a short
archive.

**When a stop comes in the middle of something**, what it interrupts leaves its
place in order for the next: a start that was to be tried again is the next
request's (`leaveRetryLocked`), a deploy that fails gives back what a change had
asked for meanwhile, and data that is half written says so on the disk before
the first byte of it is written (`markBusy`).

A test forces the order it is about: a hook or a channel holds one side at the
point, and the other side has to come through (`TestASealWaitsForNoStuckStop`,
`TestOneKVFileKeepsNobodyFromTheOthers`). It never sleeps and hopes.

## Tile deployments (`internal/deployments`, `internal/checkpoint`)

Pausing live reload and the deployments plane ([tile-deployments.md](/docs/tile-deployments.md))
are opt-in per tile, and the zero state — a tile that never opted in — must
stay byte for byte what it was.

- **The zero-state goldens are hand-maintained.** `TestZeroState*` (the
  listings, documents, `/components` entries, tokens, storage keys, launch
  specs, backend env, backup members, a tile's life on the real binary) and
  `TestZeroStateCreatesNoDeploymentFiles` pin today's bytes, with no update
  switch. A failing golden is a compatibility change, not a stale fixture:
  never regenerate one to make a change pass.
- **The deployment record,** `data/deployments/<key>.json`, is xbind's
  (terminals don't see it); never edit it by hand. A record that can't be
  read, fails validation or was written by a newer xbind holds its tile —
  its backend doesn't start and it serves nothing until the record is fixed
  or removed, and xbind logs why at startup. A record made for another owner
  (a transfer under an older xbind, say) is ignored until an admin removes
  it — unless the tile is an **imported** one: ignoring its record would run
  whatever is in the tile's folder in place of the repository's code, so it
  holds the tile instead, and the hold's sentence says how it ends: a
  workspace admin sets the tile's owner again (`bx owner <tile> --transfer
  <owner>`; the owner it has now will do), in their own session or the
  admin tile, and the record is the tile's again. Transfers and deleting an
  account keep every record with its tile, so neither state arises on an
  xbind of today. Creating a tile removes any record left at its path.
- **The checkpoint store,** `data/checkpoints/<key>.git` (and its
  `.view.git`, the only thing the fetch remote serves), is written and read
  only by confined git. Extracted checkpoints live under
  `.xbin/deploy/<key>/<full tree id>/`, directories 0755 and files 0444 or
  0555, so `rm -rf .xbin` still works while xbind is stopped and trees are
  rebuilt on demand; a `.tmp-*` entry is an interrupted extraction, safe to
  delete while xbind is stopped. Kept builds are
  `.xbin/build/<key>/c/<tree>/{bin,build.json}`.
- **Retention** runs after each successful deploy of a tile with a record,
  in the goroutine that finishes it (so a deploy's waiters, and a static
  tile's reload, wait for it): the store's GC (every deployment's current
  checkpoint, its last 20 successful deploys and anything younger than 24 h
  kept; deploy logs trimmed to 50 entries; the first GC after a start also
  repacks), then the pruning of kept builds (each deployment's current
  checkpoint and its three newest other successful ones). Once a record
  governs some tile, boot sweeps the `.tmp-*` extractions killed runs left.
  A failed or cancelled deploy collects nothing, and a tile without a record
  is never touched.
- **Named deployments' state** lives beside `main`'s, never in it: each
  deployment's registration files (cron jobs, bus subscriptions,
  interface instances, ingress hosts, a backup schedule) under
  `data/deployments/<key>/<name>/`, written through the plane's records lock
  (`idx.writeIn`, so one tile's opt-out never removes the directory under
  another tile's write); its data under
  `data/resources-enc/.deployments/<scope>/<name>/` (`kv.db`, `fs/<res>/`),
  mounted from `.xbin/resenc/.deployments/…`; its vault at
  `data/vault/.deployments/<key>/<name>.json`; prefs at
  `data/prefs/<user>/.deployments/<key>/<name>.json`; its backend log at
  `.xbin/deploy/<key>/d/<name>/backend.log`. `main` keeps today's keys and
  stores byte for byte. Never add a non-`main` row to today's stores
  (`data/cron-jobs.json`, `data/bus-subscriptions.json`, the root
  `xbin.json`): an older xbind would load it as `main`'s and fire it.
- **The primary is a role, and old types speak only of it.** `Runner.Ensure`
  stays the primary's funnel, with `EnsureDeployment` and friends beside it;
  `TestEnsureCallSitesPassPrimary` pins the callers that still mean the
  primary. `reload`, `build-*`, `status` and notify never carry a
  non-primary deployment or a qualified `component`: its facts ride the
  `deployments` event, delivered to the tile's write audience only
  (`TestEventBytesZeroState` and the old-client fixtures above). `main`'s
  sandbox registry rows keep their ids (`backend:<key>:g<gen>`); another
  deployment's are `backend+<name>:<key>:g<gen>`.
- **Route classes.** xbind's API is default-deny for a non-primary
  deployment's credentials: every `/api/xbin/*` route has a class in
  `internal/server/deployclass.go` — deployment-scoped, primary-only or
  neutral — and `internal/apicheck`'s `TestDeploymentRouteClasses` fails on
  a route without one (and on a row naming no route);
  `TestDeploymentRouteClassesLive` drives the refusals with real
  credentials. A new route gets its row in the same commit (§Route
  inventory).
- **Isolated integration tests** (the checkpoint, runner and broker packages'
  confined tests, `startIsolatedDaemon` under `test/`) need
  `XBIN_TEST_ROOTFS` — a rootfs whose image has git — user namespaces and a
  shell whose own sandbox allows re-executing `/proc/self/exe`; without them
  they skip with the reason.
- **The downgrade and latency knobs.** `TestDowngradeStatic` and
  `TestDowngradeDormantRegistrations` run the previous release's xbind,
  named by `XBIN_DOWNGRADE_BIN`, on a workspace this tree left deployment
  state in; without it they skip, and they skip against a binary that
  already speaks tile deployments. CI extracts `bin/xbind` from the release
  bundle of the last release before tile deployments; locally, build it
  from the tag (`git archive <tag> | tar -x -C <dir>`, then
  `go build ./cmd/xbind` there). `XBIN_TEST_FULL=1` takes 30 samples of
  every latency row, and with `XBIN_BASELINE_BIN` (the same previous
  release) the save budgets are compared back to back with it.
- **Shipping dark.** `--tile-deployments=off` (`XBIN_TILE_DEPLOYMENTS`)
  closes opting in, enforced in the plane's one authorize function: a
  release that must ship before the feature is ready carries it off, and
  the next release turns it on with a changelog line. Off never unpins
  anything, and resuming live reload onto `main`, restarting, removing a
  deployment, resetting its data, unprotecting, run now and purging stay
  allowed (the acts `grows` doesn't mark, in `authz.go`), so every tile can
  return to the zero state without a downgrade. `Plane{}` in a test is
  open.

## Builtin tiles and templates

- `make tile-check` (`hack/tile-check.sh`, a CI step) vets and tests every
  `builtin-tiles/*/backend` and the agent template's `_backend` against
  its own `go.mod.tile` in a scratch copy with the sdk replaced by the
  checkout — what a workspace actually builds. `make vet` compiles the
  same sources against the root `go.mod`, which is not what runs. Each
  package's test binary is built once and run as shards, several processes
  at once (`hack/check/tiletest.go`): the agent template's ~1,300 tests
  mostly wait, and one process took six minutes on any machine. Every test
  runs exactly once — the shards' lists are the binary's own `-test.list`,
  placed by the times earlier runs recorded (by name without them), and a
  shard passes only when each of its tests reported there; a failure prints
  that shard's output and the command that runs it again
  (`TILE_TEST_SHARDS=1 TILE_TEST_FLAGS='-run ^(…)$' hack/tile-check.sh
  agent`). Three shards per CPU the run may use (`taskset` counts) from
  four CPUs, one per CPU below four, at most 48, one per four CPUs under
  `-race`: those tests mostly wait — on four CPUs twelve shards run them
  in about 40 s where four took 100 — and the two-core pass, there to find
  tests that fail only when starved, runs two at once on its two CPUs,
  more starved than its one process was, in half the time (the
  measurements are in `shardCount`'s comment). A test that fails only
  when the CPUs are over-subscribed is a bug, in the test or the product:
  fixed so the order is forced or the condition waited for, never
  retried, slowed or isolated. `TILE_TEST_FLAGS` takes go test's flags
  (`-run` narrows the lists; any flag it can't give a shard runs plain `go
  test`), and `TILE_TEST_SHARDS` the shard count. No result caching:
  every run runs every test. Since the shards are processes of one binary,
  a test that passes only after another (package state it leaves) fails in
  some shard — fix that state, never pin the test to a shard.
- `internal/builtins` `TestBuiltinManifestsAndRoleGuards`: every shipped
  manifest parses with xbind's JSONC reader, and every role a backend
  guards with `sdk.Role` / `RoleFunc` is declared under `expose.roles`
  (`admin` excepted) — a guard on an undeclared role is a 403 nobody can
  grant their way past. `expose` (roles other tiles may be granted) and
  `exposes` (ports published through ingress) are different keys on
  purpose; both stay.
- `internal/assetscan` `TestShippedTilesPassStrictGating`: every tile xbin
  ships — the scaffold's, builtin tiles and templates, the examples — loads
  under strict tile asset gating (docs/auth.md §Tile asset gating): no
  absolute `/c/` reference a strict mode refuses, no `inject: false`, no
  symlink leaving the tile. Reference a tile's own files relatively; `bx fix
  assets <tile> --write` rewrites what the guard names. Chrome (root, shell,
  `chrome: true`) is not gated and not scanned.
- A tile's `tile.json` `version` bumps whenever its files change, with a
  changelog line — that is how `bx builtin updates` offers the update.
  `internal/builtins` `TestTileVersions` enforces it: `hack/tile-versions.txt`
  records each tile's version and a rollup hash of its files (tile.json
  excluded); a changed hash with an unchanged version is a red line. After
  the bump, `UPDATE_TILE_VERSIONS=1 go test ./internal/builtins -run
  TestTileVersions` moves the baseline.
- **Tile icons** (D369, [tile-icons.md](/docs/tile-icons.md)). Every tile
  the product ships but the starter template has an `icon.svg` the design
  profile has no finding on, distinct from every other shipped icon;
  the starter has none, on purpose (`internal/tileicon`
  `TestShippedTilesHaveIcons`, `TestStarterHasNoIcon`). The profile —
  the plates, their colours, names and meanings, the questions that
  choose one, the rules and their messages — is
  `internal/tileicon/profile.json` (and the fallback's glyphs
  `alphabet.json`), the designer's files embedded unchanged: the one
  place they live. `docs/tile-icons.md` and `docs/tile-icon-brief.md` are
  generated from `internal/tileicon/docs/*.tmpl`, the profile and the
  shipped icons (the worked examples): edit the template, then
  `UPDATE_ICON_DOCS=1 go test ./internal/tileicon -run
  TestIconDocsFromProfile`; the test fails on drift, and
  `TestIconDocsNameNoPlate` on a template that types a plate. **Replacing
  the system**: the new `profile.json`/`alphabet.json` into
  `internal/tileicon/`, the designer's test set into
  `internal/tileicon/testdata/design/` (icons, lint cases,
  `lint-results.txt`, fallback examples), each shipped tile's `icon.svg`
  copied over, the builtin tiles' version bumps with a changelog line
  and `UPDATE_TILE_VERSIONS=1 …`, then `UPDATE_ICON_DOCS=1 …`; a new
  profile version changes every fallback's tag (clients fetch the new
  pictures). The fallback's character table is
  `internal/tileicon/fallback_fold.go`, written by
  `python3 hack/icon-fold.py` from the reference's own steps.
- `make agent-ui-check` (`hack/agent-ui-check.mjs`; CI's `agent-ui` job)
  runs the agent template's browser scripts —
  `builtin-templates/agent/test/*.mjs`: the template's real page in Chromium
  against the stubbed backend of `test/backend.mjs`, with `/vendor/` served
  from this checkout's `web/` — every one, 8 at a time (at most the cores),
  each in its own node and browser: about 50 scripts in 30 s. Every other
  builtin template with a `test/` of its own is run the same way, its
  scripts named `<template>/<script>`: coding-sandbox's `test/web.mjs`
  (its pages against `test/stub.mjs`), which nothing ran before and which
  kept three checks a late answer beat. Run it when
  the template's page changed, or anything of `web/` it loads (the kit, the
  chat kit, `bx-terminal`, the native reference renderer): nothing else
  drives those together. A script passes only when it exits 0, prints no
  `SKIP` line and ends with `all … checks passed`; a script still running
  after `AGENT_UI_TIMEOUT` (180 s) is stopped and fails. The scripts
  `import('playwright')` as they do inside a workspace, where the rootfs has
  it; `hack/playwright-dir.mjs` (a module hook the runner preloads) answers
  that import from `PLAYWRIGHT_DIR`, and without Playwright, or its
  Chromium, the target stops with what to install instead of skipping —
  run by hand the scripts skipped quietly, which is how four of them went
  stale unseen. `make agent-ui-check AGENT_UI="attach ci"` runs those;
  `AGENT_UI_JOBS=1` one at a time. It is not in `make check`: that stays
  browser-free. Rules for a script, each one a failure this target has
  already had:
  - It is every `.mjs` in `test/` that `NOT_SCRIPTS` (the agent template's)
    or `HELPERS` (another template's; `hack/agent-ui-check.mjs`) doesn't
    name: a new helper gets a line there with what it is, or the target
    fails on it (no verdict line); `hack/agent-ui-check.test.mjs` (`make
    js-test`) holds the lists against the directories, that every template
    with a `test/` is run, and the runner against a fake template.
  - Its last line is `all <what> checks passed` (`checker().done`), and it
    exits non-zero otherwise.
  - Wait for a condition, never read once or sleep. The page's load isn't
    the app's — `boot.js` imports `agent.js` after asking which xbind this
    is (D224) — so wait for something the app drew, or a request it made,
    before the first click; and what follows an element leaving the page
    (a terminal's socket closing) comes a task later.
  - Serve what the page imports by following its imports
    (`fake-tty.mjs` `serveTerminal`), not from a list of today's modules;
    read a limit from the page's own module, not a copy of its number.
- The pure cores have tests that run under `make tile-check`: traefik's
  static/dynamic config renderers are pinned verbatim, the egress approver's
  packet decoding likewise.
  Response bodies go through `xbin.WriteJSON` / `xbin.WriteError` from the
  SDK — a backend defining its own `writeJSON` is a copy to delete.

## Sealed components (`internal/sealed`, D227)

A sealed component ([sealed.md](/docs/sealed.md)) is a row of the table
`sealed.Table()` returns: its code is embedded in xbind and is the running
release's, always. The table has one row, the workspace agent's
(`xbin/wsagent`, `internal/sealed/table.go`): the agent template's own
tree, `builtin-templates/agent`, started in workspace mode.
`TestTheReleasesTable` pins what the row says — a row that appears, or one
of its fields that changes, appears or changes in every workspace.

**Adding a row.** Name (the path is `xbin/<name>`), an embedded source tree
(`xbin.BuiltinTemplatesFS()` sub-tree, or one of its own under an embedded
directory), `Authored` (the path the source calls itself by), the partition
mode, the slots an admin may bind, the providers each slot may be bound to
(`Providers`, beside its `Defaults` entry — a model slot's provider reads
people's conversations, so a row that lets a workspace tile in says so in
review), the grants and capabilities (`Delegate`: the row holds delegation,
D228 — boot feeds `auth.SetDelegateHolders` from it; `Agent`: the one
row that is people's workspace agent, whose page xbin's chrome frames —
boot's `Server.AgentHolder`, D232), `Env` (fixed
environment for the backend), `Notify` (the backend path holder
notifications are delivered to — boot feeds `auth.SetDelegateNotify`
from it), `FrameReads` (exact
GET paths under `/api/xbin/` its page may read beside a viewer's list —
never a write, a data route or another API; `Load` refuses those), and
`Data`, the data format. The name
is at most 18 characters (`util.SealedNameMax`): `xbin~<name>` must be
shorter than the 24 characters `CompKey` keeps of a path, or the cut form
of every longer tile path beginning with it has the same readable part
and only 32 hash bits to grind. Top-level tile names starting `xbin~` are
reserved at creation for the same reason. What a row may never do:

- **take a name xbind uses.** `/api/xbin/<name>/…` is the component's API,
  so the name can't be the first segment of an xbind route, nor an xbind
  page (`/xbin/<name>`), nor `cron`, `bus` or `mail`. Boot refuses a table
  that does; `internal/apicheck` `TestSealedNamesShadowNoRoute` walks the
  route table. Adding a *route* whose first segment is a sealed name fails
  the same way.
- **change its partition mode** once released: a mode switch of a component
  that holds data deletes the data.
- **lower `Data`**, or raise it without a forward migration in the
  backend. Raise it only when a release's migrations leave a store the
  previous release's code can't read: a downgrade below it holds the
  component (`newer-data`).

**The build.** `make build` ends with `make sealed`, which runs `xbind
sealed-build` with the host's go and builds every Go row's backend into
`bin/sealed/<name>-<digest>` for the target `GOOS`/`GOARCH` (static,
stripped, `-trimpath`, the SDK replaced by the checkout's). The digest is
the rendered source's, computed by the code that looks the file up at boot:
a build of other source has another name and is never run. The directory is
made to hold exactly the table's builds and `sealed.json`, the manifest of
what each was built from (source digest, SDK tree digest, go version) and
its SHA-256. xbind runs only a file the manifest lists for its source with
that hash: checked at boot (a definite mismatch holds the component) and
where a backend is spawned (`sealed.Set.Verify`, the runner's
`SealedVerify` hook in `startFor`) — never per request, and a failed check
there fails that start alone, to be tried again by the next one. A start
reads the 48 MB again only when the file isn't the one last hashed: another
inode, size, mtime or ctime (`fileStamp`), or one written less than two
seconds before it was hashed.
The manifest sits beside the binaries: it catches a build of other source
or another SDK, a damaged or replaced file and a half-finished install, not
someone who can write the install prefix (who can replace xbind). The SDK
is a module of its own that xbind neither embeds nor ships a digest of, so
the SDK and go version are recorded in the manifest and compared at release
time (`--check --sdk`), not folded into the file name.

**What the build needs.** The workspace agent's backend is the agent
template's: its own module (`go.mod.tile`, `go.sum`) with dependencies
(`modernc.org/sqlite` and what it pulls). `sealed-build` builds it with
`-mod=readonly` against that `go.sum`, so the modules must be in the
module cache or downloadable (`GOPROXY`): `make build`, `make sealed` and
`deploy/publish-release.sh` need them, once per machine — the same
modules `make tile-check` already fetches to test the template's backend,
and the ones a workspace downloads to build an instance of it. `make
check` builds no sealed backend and stays offline: the unit tests load the
table and render its tree, and the tests that run the agent are the
integration suites' (`test/isolated/wsagent_dev_test.go`: a development
xbind compiles it from the checkout on first use;
`test/isolated/wsagent_test.go`: an install-like xbind runs the release's
build, end to end). The backend is
about 45 MB per architecture (linux/amd64 44.8 MB, linux/arm64 41.9 MB;
static, stripped) and adds about 16 MB to a release bundle (zstd: 16.4 MB
and 15.1 MB); a warm build takes about ten seconds.

- A **production** xbind (`--dev` and `--no-auth` both off) runs only that
  file. Without it the component is held (`no-build`); nothing compiles on
  the host.
- A **development** xbind uses the file when `bin/sealed/` beside it has
  it, and otherwise compiles the materialized source through the tile
  build (against no workspace module and no line of the root `go.work`).
  `make dev` (`go run`) has no `bin/sealed/` beside it and compiles.
- `deploy/publish-release.sh` copies `bin/sealed/` into each
  architecture's bundle and runs `xbind sealed-build --check` on it: a
  missing or stray file, one that isn't the file the manifest lists, or a
  build against another SDK tree than the checkout's fails the release.
  `deploy/install.sh` replaces `$PREFIX/bin/sealed` whole.
- **The builtin tiles' builds** (`internal/sealed/tiles.go`, D415) are in the
  same directory and manifest, `tile-<name>-<digest>`: every builtin tile
  and template with a Go backend, as installed at its default path.
  `sealed-build --tiles` builds them (`make sealed`, `make build`) and
  `--check --tiles` is the release's gate; the harness's and the tests'
  `sealed-build` leave them out and their workspaces compile. A build gets
  only the files the comparison covers (`go.mod`, `go.sum`, everything
  beneath the entry's directory), so a backend that comes to read another
  file fails the release's build, never runs stale. The runner asks for one
  in `stockBuild` (`internal/runner/stock.go`), which also refuses where
  the workspace or the operator would change what `go build` makes. Whoever
  touches either file: what decides is written by sandboxes, so it may only
  ever pick between the install's file and a compile; the attacks thought of
  are `tiles_test.go`'s and `stock_test.go`'s cases. The ten of them are
  about 120 MB unpacked, 8.5 MiB in a bundle (they share most of their bytes with
  one another and with the agent's), and five seconds of a warm `make
  build`, half a minute of a cold one. A Go security fix reaches an
  unchanged builtin with the next release, not with the host's next Go;
  `make vulncheck` judges their code on every release.
- **How long the workspace agent takes** from the click to a message sent is
  `node hack/wsagent-start-bench.mjs --port P` (D415; half a minute a run,
  its head has the options): a release-shaped xbind held to 8 CPUs, cold
  caches, five opens from a new workspace to an idle-stopped one. Goals:
  300 ms on a workspace that runs, 1 s on one whose xbind started a moment
  ago. `--disk DIR` puts the workspace on a file system whose fsyncs take as
  long as a customer's (on RAM they are free, and a start that commits 260
  times looks like one that commits twice), `--rtt 40` the browser at a
  person's distance, `--load` keeps the CPUs busy. The harness's
  `agentAhead` pass pins what makes it so, without a clock.
- `make vulncheck` scans a sealed backend as the builtin template or tile
  its source is. A row whose source is neither needs a target of its own in
  `hack/vulncheck`.

**Where it is kept sealed.** Three layers, and the first is not the
boundary:

1. *The route gate* (`internal/server/sealedclass.go`) answers early, with
   the reason, from a request's parameters. It reads the request beside
   the handler, and two readers of one body can disagree, so nothing rests
   on it.
2. *The code that acts* refuses on the value it acts on:
   `internal/broker/sealedguard.go` lists the places (resources and
   secrets, registrations, grants, bindings, owner, partitions, creation,
   source, restore), the deployments plane refuses in its judge and its
   record writer, and `registry.MutateWorkspace` — the one writer of the
   workspace file — takes no row about a sealed component the file may not
   hold. **A new function that acts on a component named by a request
   refuses a sealed one itself** (`sealedOwn` for what is the component's
   own, `sealedNone` for what doesn't exist for one).
3. *The credential*: a sealed component's frame token (and its origin's
   cookie) is a viewer's, allowed its own backend and little else
   (`server.sealedViewerAllowed`, called where a credential becomes a
   request's principal). A new way for a credential to become a principal
   calls it too, and `sealedViewAs` beside it.

**One spelling of a path.** `util.SealedPath` (and `SealedTarget`) ask a
path's canonical form (`util.CanonPath`), so every sealed test sees
`/xbin/x`, `xbin//x` and `a/../xbin/x` as what the code after it would
make of them. Never test a sealed path with `strings.HasPrefix(p,
"xbin/")`. Three more places keep spellings apart: no credential yields a
principal whose component isn't canonical (`auth.canonicalComponent`);
what stores a component's name — a registration, a restore — takes it as
xbind stores one (`broker.componentNamed`); and the API's edge refuses an
odd spelling of a sealed path outright (`util.SealedSpelledOddly` in the
route gate).

**The guards.**

- `internal/boot` `TestSealedBoundaryWithoutTheGate` runs every refused and
  self row **with the route gate switched off**, as a request its handler
  would act on for a tile (`boundaryReqs`), as the root token, an admin, a
  reader, another tile's backend, the component's page and its backend. A
  new refused or self row needs a request there, and the refusal must come
  from layer 2. The same test drives the rows the handler decides (every
  change an admin may make, and the ones nobody may) as each kind of
  principal. `TestSealedNoTileRowsTakeNoSealedPath` sends the no-tile
  rows a sealed path in every wildcard, query and body name, and
  `TestSealedPathSpellings` sends every refused and self route each
  spelling of the path, gate on and off. A route without a row refuses a
  sealed path at runtime too (`TestSealedGateOnUnclassifiedRoutesAndSpellings`).
- `internal/server/sealedclass.go` has a row for every `/api/xbin` route:
  what a path under `xbin/` gets on it (`no-tile`, `refused`, `self`,
  `handled`). `internal/apicheck` `TestSealedRouteClasses` fails for a
  route without one; `internal/boot` `TestSealedRouteAnswers` drives every
  refused and self row from the table through a production-mode daemon
  (one request per parameter the row names) and needs a case for every
  handled row. A new route that takes a tile path gets a row *and*, when
  the handler decides, a case.
- `internal/boot` `TestSealedUpgradeAndDowngrade` is the upgrade contract:
  new code and build, the stamp raised at the first start, a downgrade held
  with data and stamp untouched, a release without the component, forward
  again.
- A loop over `Registry.Components()` sees sealed components
  (`c.Sealed`). That is what lets limits, cron, bus, partitions and
  bindings work for them unasked; a loop that treats `c.Dir` as a work
  tree — writes into it, runs git in it, binds it into a terminal — must
  skip them. `c.Dir` of a sealed component is xbind's read-only tree under
  `.xbin/sealed/`, verified and rewritten at every boot and before every
  start of its backend. Nothing served to a browser is read from it
  (`server/sealedfile.go` answers the release's bytes from memory).
- `test/isolated` `TestSealedComponentsOnAProductionXbind` runs the real
  binary (built with `-tags sealedfixture`, its backends by its own
  `sealed-build`). It needs user namespaces, the base rootfs and gocryptfs,
  and **skips silently without them** in a plain `go test`: run it with
  `XBIN_E2E_REQUIRE=1`, which turns a missing prerequisite into a failure
  (`xbindtest.Skip`), and outside a tool sandbox.
- Run the sealed suites both ways: the default build (an empty table) and
  `-tags sealedfixture` (`internal/sealed`, `cmd/xbind`).
- User-facing strings say "system component", never "sealed" (the vault's
  word); `internal/sealed`'s tests check the hold reasons.

## Frontend kit and the theme guard

`web/bx-kit.js` is the one home of the helpers every frontend used to copy
(`api`/`xbinApi`/`selfApi`, `jbody`, `esc`, `deepActive`, `pathHas`,
`clampBox`); `web/bx-code.js` owns the highlight helpers (`hl`, `langFor`,
`diffHTML`), `web/bx-theme.js` a document's appearance (`setAppearance`,
`onAppearance`, `appearanceMessage`, `applyAppearanceMessage`,
`rememberTheme`), `web/bx-icons.js` the drawn glyphs (`iconSvg`,
`hasIcon`) and `web/chat/md.js` the markdown renderer for untrusted text
(`mdInto`, `mdCssText`, `closedFence`, `onHighlighter`, `useHighlighter`;
D224 — the agent template's copy became a re-export, and a new copy would be
a second sanitizing policy), `web/chat/tools.js` the model of a tool call
(`mergeTool`, `stripAnsi`, `outputTail`, `describeCommand`, `unifiedDiff`,
`joinPatches`, `patchLines`, `diffFiles`, `diffTotals`, `contentPreview`,
`diffsPreview`, `filesStat`, `rawText`) and `web/chat/ask.js` the model of
what an agent asks (`formFields`, `formContent`, `missingRequired`,
`nativeSchema`, `nativeContent`, `cleanCode`, `slashQuery`, `matchCommands`,
`commandHint`, `optionConfirm`, `modeConfirm`, `composerWords`,
`steerTracker`; D224 — the Agent tab and the agent template each had these
and they had drifted: two escape rules, a form reader that labelled a plain
enum's choices "false"). `make js-check` refuses a second definition of
any of them in the shipped trees — a module that must keep an old name
re-exports it (`export { stripAnsi } from '/vendor/chat/tools.js'`, which
the check does not match); import from `/vendor/…` by absolute URL instead
([frontend-kit.md](/docs/frontend-kit.md) lists what tiles may import and
why bare specifiers are banned).

`make theme-check` is the theme guard (D184): the workspace has a light and
a dark theme, and a colour written anywhere but `web/theme.css` is a colour
one of them never sees. Two scripts, both run, both must pass:

- **`hack/theme-fallbacks.mjs`** — every `var(--bx-x, <literal>)` fallback in
  `web/`, `workspace-template/`, the builtin trees, `examples/` and
  `hack/demo/tiles/` equals `theme.css`'s Concrete Night, and the Day block
  `theme.css` carries twice (the person's light; the system's light) is the
  same text in both places (between the `bx-day:start`/`end` markers). The
  fallbacks are the theme for a document that never linked `theme.css` —
  the sheet is deliberately **not** injected into tile documents, and a
  document turns light only when it opts in ([compat.md](/docs/compat.md)
  rule 5) — so they are Night's values. Old names, composites and the roles
  Night writes from other tokens resolve to literals (`var(--bx-red,
  #FF7A7A)`, never `var(--bx-red, var(--bx-danger))`; a `color-mix()` in
  sRGB is computed, as the browser does, to its hex colour); font tokens
  are exempt (a fallback may abbreviate the stack). It also checks that the
  block a document that didn't opt in gets (`bx-compat:start`/`end`) sets
  the old status names and the status colours that follow them, nothing
  else. `--fix [path…]` rewrites them; paths limit either mode.
- **`hack/theme-lint.mjs`** — over the same trees plus the string literals
  of `internal/server/*.go` (not `web/vendor/`, tests, `testdata/` or
  `_backend/`), comments stripped first, it fails with `file:line: check:
  literal` on: a **colour** literal on a line that styles (`filter:
  drop-shadow()` and `-webkit-text-fill-color` included), or a string that
  is nothing but a colour, a CSS named colour (`red`, `lightgray`, … every
  one but `transparent`, `currentColor` and the system colours) where a
  colour-bearing property's value stands, and a colour an SVG `data:` URI
  draws (`%23`-escaped hex too) — the fallback of a token `theme.css`
  defines is fine, of one it doesn't (`--bx-yellow`, your own `--my-x`) is
  not, and a mask declaration's value (alpha) is fine; a **radius** other
  than `0` or `var(--bx-radius…)`, an SVG `rx`/`ry` included; a **font**
  family outside `var(--bx-…)`; **small** type, a size under 13px — px,
  pt, a relative size under 0.9em/rem/%, `x-small`, `xx-small`,
  `smaller`, a `var()` fallback of an undefined token included (13px, the
  micro caps' and the mono's, is the smallest the tokens have); a role's
  font without its **tracking** — a rule, or an inline style, that sets
  `font` or `font-family` to a `--bx-font*` token, the `--bx-mono` /
  `--bx-sans` / `--bx-display` stack or `inherit` and declares no
  `letter-spacing` (D305: the shorthand carries none, and an em of it does
  not follow a child's size; the message names the token to write); an
  **emoji**, or one of the text glyphs used as icons (`✕ ⋯ ☰ ⚙ ✉ ✏ ★ ⏸ ▣`
  and the rest D184 replaces with drawn glyphs; typography like `– « › →`
  is fine) — draw `<bx-icon>` instead; a **middot**, a middle dot between
  two facts in UI text (`·`, `&middot;`, an escape of it) — make them two
  elements (spans in a row with a gap, chips) or one sentence. The middot
  check alone also reads the string literals of the Go that writes UI text
  (`internal/agentpolicy`, `internal/term`, `internal/broker` — a package
  each, not its subpackages — and the agent template's
  `builtin-templates/agent/_backend`, where text a model reads is excepted
  with `theme-ok: model-facing` on its line, or a whole file of it in the
  allowlist) and of the app's Swift, `native/ios/**/*.swift` (`//`, `///`
  and nested `/* */` comments stripped; `"…"`, `"""…"""`, raw `#"…"#`
  strings and what an interpolation holds read; tests — `Tests/`, `*Tests/`
  — `testdata/` and `fixtures/` skipped): the app draws two facts with its
  `FactsRow` (XbinRenderer), or says them in one sentence; a **pane** token
  (`--bx-pane-*`) outside the workspace's chrome (`web/` but `web/xb/`, and
  the shell): a tile is flat; and the **contrast** pairs of the token table
  (the panes' text and muted text at both ends of each gradient among them), recomputed from `theme.css` in both themes (4.5:1 text, 3:1
  UI parts), and the not-opted-in document's old status values, so a token
  edit can't quietly drop one. `--checks a,b` runs some; paths limit the
  scan.

To satisfy it: use the tokens ([frontend-kit.md](/docs/frontend-kit.md)
§Theme). Where a literal is right, say why, where it is: a `theme-ok:
<reason>` comment on the line, or on the line before when that line is the
comment and nothing else (a QR code that must stay
dark on light for scanners, a data table mapping a person's emoji to glyph
names, an avatar hue derived from an id), or — for a whole file —
`hack/theme-allow.txt`, `<path-glob>  <checks>  <reason>`: the token file,
the terminal's named palettes, the native renderer's iOS shapes. Both need
a reason that holds; a bare `theme-ok:` excepts nothing. The tests are
`hack/theme-fallbacks.test.mjs` and `hack/theme-lint.test.mjs` (`make
js-test`). The runtime half is the harness's `themeCanary` pass: every
colour token set to a fingerprint, the fonts to families nobody has, the
radius to an odd 1.75px, then every visible element of the shipped UI (the
sign-in page, the shell, a terminal and the code window, the agent chat,
the admin console, the partitions page) is checked for anything else, in
both schemes — the UA defaults and runtime colours a source scan can't see
(`CANARY_REPORT=1` lists without failing). The harness's `panes` pass reads
the neighbours off the screen's pixels in both themes (`$OUT/panes.json`), and
row and select heights, capitals and loops. Its few exceptions, with
reasons, are `EXEMPT` in the pass (xbin's mark among them: its tile's
shapes, classed `m-tile`, `m-b` and `m-x`, keep the brand's colours in
both themes, D183); text a person wrote (a folder's emoji)
sits in an element marked `data-bx-content` and isn't counted as an emoji.
`appearance` is the mechanism's pass: no flash at the first frame in every
kind of document, the relay, the hint cookie, density, fonts in every
asset mode.

**The words guard** (D414): an agent's UI has labels, values, states, errors
and actions, and explains nothing in the open. `hack/words-lint.mjs` reads
the strings of the agents' web files (comments, styles and what only a
screen reader hears aside) and finds a string of over 12 words, or of over 8
that ends in a full stop; a tip of over two sentences or 30 words; and a
`title=` where `data-tip` belongs. To satisfy it: say it shorter, or make it
a tip (`data-tip`, a constant whose name ends in *tip*, what a `TIPS = {…}`
holds), with `data-tip-doc` for a page of the docs with a picture. A file
whose tips have another name says so in a comment of its own: `// tips: hint,
n()` (a key, a constant, a function's arguments). A sentence that has to
stay in the open — what an approval does, why something failed, what is lost,
what stops the agent — has a line in `hack/words-allow.txt` with that word;
`node hack/words-lint.mjs --lines` prints the lines to choose from, and a
line that holds nothing any more fails too. `hack/words-lint.test.mjs` runs
it (`make js-test`), and checks that every `/docs/<page>.md#<anchor>` the
agents' pages name is there.

**Pictures in the docs** are SVG files in `docs/img/`, each a markdown image
on a line of its own whose text says what it shows: xbind serves them as
images alone (`static.go` `handleDocs`), the viewer at their own size.
Their colours are the theme's Day values, and Night's under `@media
(prefers-color-scheme: dark)`, which an image follows from its page; no
text under 13 px, at most 760 px wide, under 30 KB. The harness's
`docsPage` pass opens every one, in both themes.

[theme-tokens.md](/docs/theme-tokens.md) is generated from `web/theme.css`:
every custom property the sheet defines, with its value in Night, in Day
and in the other blocks that set it, and the comment beside it — so "does
`--bx-x` exist" is one docs search (`GET /api/xbin/docs/search` ranks the
table row a name keys first). `TestThemeTokensDoc` (`internal/docscheck`,
part of `make test`) fails when the page and the sheet disagree, and when
the sheet declares a property its parser didn't read; after a token edit,
`UPDATE_DOCS=1 go test ./internal/docscheck -run TestThemeTokensDoc`
rewrites the page.

### The chat kit's fixtures

`web/chat/blocks.js` is the block model the chat kit draws from
([frontend-kit.md](/docs/frontend-kit.md)); two reducers make its blocks —
the Agent tab's fold (`web/agent-fold.js`) and the agent template's
(`model/fold.js`, over rows its backend made of the same events). Both are
held to one set of fixtures, `sdk/acp/testdata/transcripts/`:

| File | Made by | Held by |
|---|---|---|
| `<name>.json` — an event log, xbind's served shape, with checkpoints | `sdk/acp/acptest` `TestTranscripts`: the scripted agent through `acp.Client` (`xbind-shell.json`: the native capture's events) | the same test (`go test ./sdk/...`) fails when the client no longer emits it |
| `<name>.agtt.json` — the agent template's run view at each checkpoint | the template backend's `TestChatTranscripts` (the log through `harness_map.go`) | the same test (`make tile-check`) |
| `<name>.records.json`, `<name>.blocks.json` — the log's tool records and its blocks | `hack/chat-fixtures/expect.mjs` — the records are what `web/chat/tools.js` (`records()`, the kit's merge rules) makes of the log | `hack/chat-fixtures.test.mjs` (the Agent tab's fold) and `hack/chat-fixtures-agtt.test.mjs` (the template's, and that the kit says each call the same from either side's record), both in `make js-test` |

A reducer that cannot produce a field yet has a **gap** in
`hack/chat-fixtures/expect.mjs` (`GAPS`: an id, the reason, what makes the
two sides comparable); the tests compare through the gaps and fail when a
listed gap no longer shows — delete its line when you close one. A change
that moves a fixture regenerates in this order, reviewing each diff (the
header of `hack/chat-fixtures.test.mjs` has the commands): the logs
(`ACP_TRANSCRIPTS_WRITE=1`), the template's views
(`CHAT_TRANSCRIPTS_WRITE=1`), the expectations (`CHAT_FIXTURES_WRITE=1`).
The files are plain JSON so the Swift port and `sdk/acp` can read them.

The kit's views (`web/chat/views.js`, `cards.js`, `asks.js`,
`composer.js`, `css.js`) have a contract a host's own CSS and code rely on,
held by `hack/chat-views.test.mjs` (`make js-test`): a view writes only
`bxc-` classes and each has its rule in `css.js`; the stylesheet styles
nothing outside that prefix and takes every colour from a theme token; a
view imports by `/vendor/` URL only and never reaches into a host element
or calls xbind's API. What they draw is driven by the UI harness:
`agentTab` (the Agent tab, then the same functions in the shell's document
with a plain `ChatCtx`, and on a page with no import map), `agentReview`,
`agentLong`, `agentPolicy`, `agentGroup` (several waiting requests as one
approval: the guard's timing on Playwright's clock, a late arrival, an
"always" that answers what it covers, 430 px).

## The native reference (`docs/native.md`)

The builder reference for a tile's `native.js` is partly generated: the
primitive tables, the controlled props, the tokens, the icons and the
feature flags come from the vocabulary (`web/xb/vocab.js`) through
`node hack/native-docs.mjs --write`, between `<!-- generated:… -->`
markers. `hack/native-docs.test.mjs` (`make js-test`) fails when those
blocks are stale; when a template in the page's examples — or in the
workspace AGENTS.md's "Native app UI" section — uses a tag, prop, event or
enum value the vocabulary lacks; when the quick start drifts from
`examples/counter-go/native.js` or stops rendering the tree printed under
it; when a complete example renders with errors or warnings; and when an
`xbin.native` member or an `xb-native.js` export goes undocumented. So a
vocabulary change lands with its docs: edit `vocab.js`, then regenerate
`native/spec/vocab.json` and the page.

## The trace contract (`docs/protocol/trace.md`)

The agent trace's shapes (D354) are one table, `web/trace/model/shapes.js`.
`node hack/trace-docs.mjs --write` makes three things from it: the shape
and reference tables of `docs/protocol/trace.md` (between
`<!-- generated:… -->` markers), the typedefs of
`web/trace/model/schema.js`, and `sdk/acp/testdata/trace/shapes.json` (the
table for Go and Swift tests). `hack/trace-schema.test.mjs` (`make
js-test`) fails when any of them is stale, when the table itself does not
hold together (a type that does not parse, a truth string without a letter
per source, a per-kind row naming no field), when the page shows a route
row in a fence before the route is mounted (`internal/apicheck` would read
it as mounted), and when the kit's model layer imports anything but its
own modules or reaches for the DOM, `Math.random` or the clock.
`hack/trace-synth.test.mjs` holds the synthetic source
(`web/trace/model/synth.js`) to the contract — every answer validated
strictly, a body equal to its recipe, the scenarios where they were
planted, the default call index for 5,000 calls under its 300,000-byte
budget — and `sdk/acp/testdata/trace/golden.json` to what the source makes
now (`TRACE_GOLDEN_WRITE=1 node --test hack/trace-synth.test.mjs`
rewrites it; review the diff). So a shape changes in the table, then
`--write`, then the golden; never in one of the generated files.

## The admin console's tabs (`workspace-template/tiles/admin`)

`admin.js` is the router: the two-level nav (`GROUPS`), hash deep-links and
their alias map, `_refresh()` (the shared lists: overview, users, orgs,
policy, sets, defaults, requests, sessions), the global `.err` /
`.notice` slots — about 300 lines. Every tab is its own element under
`tabs/<name>.js` (`runtime` for components + the code drill-in + live
stats + resources — one element, split by view into mixins:
`runtime-components.js` and `runtime-resources.js`, their list logic
lit-free in `runtime-model.js` (facets, orders, uses / used by, a state's
words, the hash state), D323 —, `sandboxes` for every sandbox, its
figures, filters and folded groups in the lit-free `sbx-model.js` (the
three classes, aggregates, grouping), the host's isolation and
VM health and the VM policy, `limits` for every tile's resource limits
(D203: a thin wrapper around `<bx-limits-table>` from
`/vendor/limits-table.js`, which the `/xbin/limits` page and the shell's ⚙
share; an org's ceilings are `<bx-org-limits>` on its `orgs` page),
`llm` for the LLM connector (D226: a thin wrapper around `<bx-llm-admin>`
from `/vendor/llm-admin.js`, which the `/xbin/llm` page shares — its words
in `/vendor/llm-kit.js`, every call in `/vendor/llm-client.js`; a person's
quota is `<bx-llm-quota standalone>` in `users`, an org's on its `orgs`
page, both asking `hasLLM()` first; the setup card is `alertBar`'s drawing
of the `llm-setup` alert, in `shared.js`),
`deployments` for every tile's deployment
record and a tile manager's protect / reassign / deliveries / alwaysOn — its
words and confirmations imported from `/vendor/deploy-state.js` and
`/vendor/deploy-panel.js`, never copied — `map`, `netsets`, `permsets`, `vault`, `cron`,
`backup`, `binding` for grants/roles/providers/wiring, `ingress` for
expose/endpoints, `orgs` for the org list, one org's page (`#orgs/<id>`
— the router passes the hash's `sub` down), policy ceilings and the
workspace defaults, `users`, `signin`, `sessions`, and the workspace
group's `branding`, `nativeapp` and `settings` — every workspace setting
by topic, terminals and partitioned tiles, D180, its words and old-xbind
detection in `settings-view.js`; `terminals` and `policies` are its two
sections alone, kept for an older `admin.js`); the
router renders it with its inputs as properties and imports it
**relatively** (`./tabs/map.js`) — a sandboxed tile may import its own
siblings, and `bx builtin update` delivers new files inside the unit, so an
older workspace's monolith keeps working while a fresh one gets the split
([compat.md](/docs/compat.md) rule 4). A tab element:

- either takes its data as properties from the router's shared lists or
  loads its own in `connectedCallback` and exposes `refresh()` for the
  router's event-driven refresh;
- owns its state, endpoints and CSS: `static styles = [base, <slice>]`
  from `admin-css.js` (synchronous — never a `<link>` or a `fetch()`);
- extends the mixins in `shared.js` it needs: `WithRouter` (the composed
  events below, `_fail`/`_ok`, and `_orgAPI` = one write then a refresh),
  `WithDrafts` (`_draft`/`_setDraft`/`_dropDraft`/`_toggleDraft`, the
  `_tilesEditor` / `_patternsEditor` row editors, `draftApi()` for the
  harness) and `WithFilter` (`_match`, `_filterBar`, category chips);
  `shared.js` also holds the datalists (`targetDatalist`,
  `serviceDatalist`, `groupsDatalist`), `allowRows`, the membership
  presets (`PRESETS`, `presetOf`) and `setLifecycle`;
- reports through composed events the router already handles:
  `bx-admin-err` (message; `''` clears), `bx-admin-notice` (message),
  `bx-admin-refresh` (reload the shared lists), `bx-admin-tab` (navigate),
  and any shared toggle it changes (`bx-admin-show-hidden`);
- keeps the markup hooks the harness locates (`.mcell`, `.maprow`,
  `[data-set]`, `[data-netset]`, `[data-edit-allow]`, the sandboxes tab's
  `[data-sbx-*]` / `[data-vm-*]` / `[data-tsbx-*]` (its tile sandboxes
  part, `tabs/tilesbx.js`) and the components tab's
  `[data-sbx-cell]`, …) and, if it holds
  drafts, is routed to from the router's `testApi()` by key namespace
  (`permset:`, `netset:`, `bindcustom:`, `orgallow:`/`ws:`, `user:`).

How near the server is to its ends (`GET /capacity`) is a block of gauges on
runtime → resources: `tabs/capacity.js` draws them and asks for them every ten
seconds, `tabs/capacity-model.js` is their numbers, tones and words without
lit (`hack/admin-capacity.test.mjs`).
The active sandboxes chart is one element, `tabs/active-chart.js`
(`<bx-admin-active>`), on both runtime → resources and runtime →
sandboxes; the vault page's search is `vault-model.js`. The charts of
those tabs are `<bx-chart>`s (D389) of one group a tab (`tabs/charts.js`
`GROUPS`, which imports `/vendor/bx-chart.js` guarded: on an xbind without
it the views keep their drawing from before, marked FALLBACK), their
samples bucketed onto one grid by `tabs/chart-model.js`
(`hack/admin-charts.test.mjs`); `hack/admin-charts-page.test.mjs` draws the
resources view in Chromium both ways (Playwright, skipped without it), and
`hack/bx-chart.test.mjs` / `hack/bx-chart-page.test.mjs` are the
component's own. A view's filters,
order and tab are its hash's drill-in (`#components/org=…&sort=-changed`,
`#resources/tab=brokered`, `#sandboxes/cls=terminals`: the router hands
`sub` down, the element writes it back with `history.replaceState`).
`hack/admin-runtime.test.mjs` and `hack/admin-sandboxes.test.mjs`
unit-test the three models (`make js-test`).

Adding a tab: the element under `tabs/`, an entry in `GROUPS`, one arm in
`render()` — or, for a tab that takes no inputs (sandboxes, deployments,
branding, nativeapp, policies), its import and one line in
`plain-tabs.js`'s `PLAIN_TABS` instead — and the `adminTabs` harness pass opens every id in `GROUPS`
(it reads them from `BxAdmin.tabsFlat()`) and fails on an empty or `.err`
body (`hack/ui-harness/shots.js`). The `sandboxes` pass
(`hack/ui-harness/passes/sandboxes.js`) checks the sandboxes tab live —
the harness runs without `--isolate`, so it sees host-mode sandboxes and
refused VMs — and against a routed VM-capable host. The `adminRuntime` pass
(`hack/ui-harness/passes/adminruntime.js`, D323) drives the runtime tabs
for a big workspace: the active sandboxes on resources and sandboxes (three
named series, the figures equal to `GET /sandboxes`' rows counted by
class, the numbers on focus), one cursor across the resources tab's charts
(the CPU total hovered: every chart of the tab at that time, the tiles'
cells included, the tooltip on the hovered one only; leaving clears all), a figure filtering the sandboxes listing
(said, cleared, through a reload of the hash), the listing folded past
100 rows and ordered, a component's uses / used by and its link, every
state badge one measured width and a failed start's retry in words, the
org filter and the last-change order as the API's data says through a
reload, the resources tabs and the brokered table's numeric order, the
vault search, the chart's ranges (1 h by default, 24 h and 3 min through
the control and a reload of the hash; the real minute series drawn since
this xbind started, said so; the peak figure equal to the drawn data's, and
to a routed day's known spike), no middle dot in any of those views, and a scale check
(3000 routed components and sandboxes: the paint and a filter keystroke
timed, reported, not asserted); its shots are every view in both themes
at 1600 and 720 px. The `adminSeveral` pass
(`hack/ui-harness/passes/adminseveral.js`, D441) runs sessions on several
tiles and checks their group in the sandboxes tab, their table in resources,
*Stop*, and what a tile's Runtime says of them. The `adminDeployments`
pass (`hack/ui-harness/passes/admindeploy.js`) drives the deployments tab
inside the shell on the deployments pass's fixture: protect, deliveries,
unprotect and the reassign confirmation, each through the admin tile's
frame, and the link to the tile's Deployments panel. `adminTabs` also
counts the settings tab's three switches; the `adminSettings` pass
(`hack/ui-harness/passes/settings.js`; `adminPolicies` is its old name)
drives it: the old `#terminals`/`#policies` bookmarks, base auto-update
off and on, the confirmation before "ask each person" turns on (cancel,
then Turn on), the credential-reset switch saving at once, a second
console following the `workspace-settings` event (a write through the
`/workspace-policies` alias too), a user's read-only access, the tab
against an older xbind (v0.3.66's and v0.3.65's answers stubbed), and the
console from before the tab (from git) against this xbind;
`hack/admin-settings.test.mjs` unit-tests `settings-view.js`. The `personalBinds` pass
(`hack/ui-harness/passes/personalbinds.js`) checks bind types on a
partitioned tile: an admin refused a personal bind of someone else's tile,
the person's own bind, their document's `xbin-interfaces` meta (the global
row, then theirs with `personal: true`) against the admin's (the global row
alone), and the binding → wiring view's `global` and personal labels (a
muted `personal`, then `<user> → <provider>`), whose remove control (the
`xmark` glyph) removes the bind. The runtime → partitions tab
is `tabs/partitions.js` (the list, a `PLAIN_TABS` entry), its tile view
`tabs/partition-tile.js`, and their words and request bodies
`tabs/partitions-view.js` — lit-free, tested in
`hack/admin-partitions.test.mjs`; the `adminPartitions` pass
(`hack/ui-harness/passes/adminpartitions.js`) drives it: people's rows
(each person gets a partition by opening a terminal), a personal bind
removed, the limits, reviewed code only refused with its reason, a reset
behind the typed text, a restore with no backup, a stop (the listing
stubbed running), the untracked check asked once, the console opened by a
person who isn't an admin, Keep and Switch… on two pending tiles, the
orphans' purge (one request per listed row), the sandboxes tab's labels
and the Backup tab's partition failure (both stubbed), an xbind without
partitions (the route stubbed 404) and the admin scaffold from before the
tab (read from git) over the same tiles. The logs panel's partition
switcher is `web/logs-partition.js` (tested in
`hack/logs-partition.test.mjs`) inside `web/bx-logs.js`; the
`partitionLogs` pass (`hack/ui-harness/passes/partitionlogs.js`) writes
each partition's log into the workspace and checks what the admin, a
person, a writer (no global instance's log) and the tile's owner (a
shared log) may pick, and that an unpartitioned tile's panel is
unchanged. Both passes take their non-admin people's access away at the
end.

## The shell (`workspace-template/shell`)

`bx-shell.js` is being taken apart the same way as the admin console: its
stylesheet is `shell-css.js` (`shellCss`), every pointer drag goes through
the kit's `dragPointer` (a window's corner through `/vendor/win-resize.js`,
never CSS `resize`: D217), and the context menus are pure builders in
`menus.js` — `canvasMenuItems(state, actions)`, `tileMenuItems(path,
state, actions)`, `openTileItems`, and `workspaceItems`, the section both
menus share (D247: same lines, same order) — over the plain state view and the
actions object the shell assembles in `_menuState()` / `_menuActions()`.
A new menu line is a builder change plus a case in `hack/menus.test.mjs`
(`make js-test`); the module imports nothing, so it runs under node. The
three revisioned-draft flows (org screens, shared folders, share-to-org;
D55) share `rev-draft.js`: `newDraft`/`withDraft`/`withoutDraft` for the
draft maps, `publish(url, body)` classifying a PUT's answer into
`ok | conflict | error | offline`, `conflictDialog(…)` for the "someone
saved first" dialog, and `ago()` — tested in `hack/rev-draft.test.mjs`
with an injected `fetch`. `zorder.js` is the one z counter floats and
spawned windows share (`nextZ()`, `raiseTo(z)`). `grid-layout.js` is the
grid module (`GRID`, `GAP`, `DEF_W/H`, `MIN_W/H`, `snap`) plus the pure
layout math — `overlaps()` and `pushLayout()`, the push a dragged or
resized tile performs on its neighbours (D66) — lit-free, tested in
`hack/grid-layout.test.mjs`; `shell-kit.js` re-exports the constants and
holds the rest of what the shell and its children share: `RUNTIME_COLOR`,
the partitioned marker (`partitionMark(c)`), the partition chip's tag
(`chipTag`) and a pop-out window's head (`spawnTitle`: the framed tile's
marker, the title and its chip), the `LongPress` gesture,
`selectedText()` and the `prBadge()` template. `partition-mode.js` is
partitioned tiles' words and decisions, lit-free: what a row's `partition`
reads as, the marker's tooltip, the window's partition chip
(`partitionChip`: yours / shared / global / no partition, from the row,
the deployment shown and `/whoami`; `framedTile` finds the tile a
pop-out frames), a pending card's text, the POST
`/partitions/mode` bodies and the typed confirmation's spec, and the
consent prompts' words, what they show (`consentPrompts`) and their
calls — tested in `hack/partition-mode.test.mjs` (xbind's switch words are
pinned against it by the registry's `TestShellSwitchWords`), end to end by
the harness's `partitionMark` pass (the marker on row and head, none on a
deployment's window; the chip on a person's, a deployment's and the
workspace token's windows and on pop-outs; Keep, and Switch… through the
confirmation, on pending cards). `bx-part-consent.js` is the consent
prompts' panel in the shell's decision strip (beside `<bx-grants>`,
`hidden` while there is nothing to answer): it reads `GET
/partitions/consents` as the person (never view-as or the workspace
token), follows the `partitions` consent ops and `policies` on the page's
own events socket (the person's, never the shell tile's), keeps a
person's "Don't allow" in `localStorage` under a key of their own, and
keeps Allow disabled while anything covers an ask (a timer hit-tests it;
`coverPoints`); the harness's `partitionConsent` pass drives it over a
real refused cross-partition kv read. The `partitionSwitch` pass is the old-shell
check: its browsers load the shell
from before partitioned tiles out of git (the parent of the commit that
added `partition-mode.js`) over the dev overlay, so it needs the repo's
history.
`win-max.js` is a window that takes the whole canvas (D397): the card's class
`maxw` puts it over `<main>`'s box (`position: fixed`, the box as
`--max-l/-t/-w/-h` on the shell, in its own zoomed px), so it never moves in
the DOM and its frame never reloads; `<bx-canvas data-max>` hides the rest
by `visibility`. Anything that reads a card's place asks `canvas.maxed`
first (`rectOf`, `gridPoint`, the pop-up bounds, the anchor), and anything
that brings a tile to the person calls `revealWindow` (a link, a tile
menu's panel, the sidebar). The state is `sessionStorage`'s, per screen,
with its rules, the switcher's keys and the narrow title bar's order pure in
`win-state.js` (`hack/win-state.test.mjs`); the harness's `maxWindow` pass
drives every mode.
`shell-anchor.js` keeps the focused card's title bar at its height in
the window (D191): a reactive controller on `<bx-canvas>` (a
ResizeObserver on the canvas, `<main>` and main's children, plus every
canvas render, moves main's `scrollTop` by the head's drift before
paint; a bottom spacer, padding under the canvas, when the page would end
too soon); its arithmetic (`hold`, `trim`, `scrolled`, `clamped`,
`inView`) is pure and tested in `hack/shell-anchor.test.mjs`, the
behaviour by the harness's `focusAnchor` pass.
`layout-sync.js` is how an open shell follows a layout another client (the
app, another tab) saved: `follow(shell, event, key)` on a `prefs` event —
skip our own writes (`X-Prefs-Writer`), hold the reload while `editing()`
— tested in `hack/layout-sync.test.mjs`, end to end by the harness's
`layoutSync` pass.

The first child element is `bx-canvas.js` — the snappable grid of cards
and the floating windows, with every pointer gesture on them (grid
drag/resize, float drag/raise/resize-commit, pin/unpin, long-press and
right-click). The tiles array is a property; each geometry change comes
back as one `bx-tiles` event carrying the new array, which the shell
persists (`_mutateTiles`). What needs the shell arrives as events —
`bx-tile-menu`, `bx-canvas-menu`, `bx-admin-win`, `bx-toggle-tile` — and
the shell reaches the cards through `frameFor` / `frameOpen` / `frames`
/ `rectOf` / `raiseFocusedFloat` / `togglePin`. Its stylesheet is the
`canvasCss` slice of `shell-css.js` (the badge rule, `prbCss`, is shared
with the sidebar rows). A `.pop`, `.card` or `.float` locator in the
harness still resolves: Playwright's CSS engine pierces open shadow
roots.

The sidebar is `bx-side.js` (D405): the sections Tiles, Screens, Mobile
screens and System, the filter and the organisations button. What each
section lists is `side-model.js` (pure: `hack/side-model.test.mjs`), its
menus are `side-menus.js`, and the pass `sidebar` drives it. Tab groups (D434)
are `tab-groups.js` (pure: `hack/tab-groups.test.mjs`, which holds every place a
drag can end against the order the drop makes), `tab-drag.js` (the preview, drawn
on the strip's elements without a render) and `shell-tabgroups.js` (what is done
with them, in the strip and the sidebar); the pass is `tabGroups`. A drop in a
synthetic drag needs two moves to its place: the first is a `dragenter`. Tiles
pinned in the top bar (D437) are `tile-pins.js` (pure:
`hack/tile-pins.test.mjs`) and `shell-pins.js`; every drag of a tile's window
goes through `<bx-canvas>`'s `dragCard`, which the bar takes over while the
pointer is on it, and the pass `tilePins` holds a window to its place in every
layout. The
sidebar is coupled to more of the shell's state than props
and events would carry cleanly, so it renders from one `state` view the
shell builds in `_sideState()` and acts through one `actions` object
from `_sideActions()` — every mutation (filing, folders, drafts,
screens, opening a tile or a menu) stays the shell's, which keeps one
owner for layout persistence and the draft flows. Its own state is the
filter text and the drag-hover highlights. The host element is the
aside: the shell sizes it and marks it `drawer`/`open` on phones; its
stylesheet is `side-css.js`, with `statusCss` (the level colours a status
glyph and a tinted row inherit) shared with the screen tabs. `shell-kit.js` also carries the pure tree
helpers both sides use (`isScreenItem`, `screenIdOf`, `scopeOf`,
`sectionOf`, `ownerKeyOf`, `worstStatus`). Next: `bx-screens`,
`bx-toasts` the same way. `bx-shell.js` keeps its name and imports the
siblings relatively (compat rule 4). The harness passes `windows`, `screens`,
`menus`, `mobile`, `reloadFocus` and `contextCopy` are the gate for every
slice.

The settings are `shell-settings.js` (D341): the chip, the font size and
the grid scale (with its zoom hint), the screen's share and default, and
the shell's own sections of xbind's settings window — each a `<div>` the
hook draws with lit (`hostSections`) on every render while the window is
open, from the siblings' row templates (`appearanceRows`, `accountMenu`,
`notificationsRows`) and its own. The window is `/vendor/bx-settings.js`,
imported on the chip's first press; where it won't load, the same
sections go in the small menu (`.wsmenu`, styled in `shell-css.js` for the
`.bxs-*` classes). A class a section row uses must not collide with one of
the shell's own in the small menu (the shell's shadow root): a row's
modifiers are `bxs-` names. The gate is `settingsWindow`.

## UI harness (`hack/ui-harness`)

The frontend has no unit-test runner; browser behaviour is pinned by
`hack/ui-harness`: `run.sh` builds xbind, seeds a throwaway workspace
(orgs, network sets, users, org tiles in every binding state, the
`focusy`, `linky`, `reloady` and `deployy` fixture tiles, the agent template wired to
`hack/fakeopenai` through llm-gw and to `apps/fakesbx` — `hack/fakesandbox`
as a sandbox manager tile; `agentTemplateLong` drives it through a long
conversation; `agentHarness` drives the coding agents — fakesbx's image
advertises the scripted ACP agent `fake` from `FSB_HARNESS_FAKE`, set by
`run.sh` — in the web view and in the native view the reference renderer
draws at `/c/apps/agent/?native=1&preview=1`) and runs Playwright passes from
`shots.js` — screenshots and `<select>` dumps to look at, plus asserting
passes that write `PASS`/`FAIL` lines under `$HARNESS_DIR/out/<pass>.txt`
and exit 1 on any FAIL. A part the environment cannot exercise writes a
`SKIP <reason>` line instead (`checker().skip`, echoed at the end of
`run.sh`) — never a timeout, never a silent pass: without a `gocryptfs`
binary (a fresh worktree has no `bin/gocryptfs`: `make helpers`, `make
gocryptfs`, or `XBIN_GOCRYPTFS`) the seeded agent tiles are held, so `agentTemplate`,
`agentTemplateLong`, `agentConvs`, `agentSandbox`, `agentHarness` and `channels` skip; a harness xbind that can
run VM sandboxes skips `vmToggle`'s disabled-toggle half. `livereload` pauses,
reloads now and resumes live reload on the static `reloady` from the
terminal window; the harness xbind runs without `--isolate`, so on a node
backend it asserts the isolation refusal and skips pausing it (`SKIP …
needs HARNESS_ISOLATE`). `HARNESS_ISOLATE=1` — with `XBIN_TEST_ROOTFS`, user
namespaces, and the agent's own tool sandbox off — runs that half.
`agentPolicy` (D229) drives agent preferences, a session's origin mark,
`open({session})` with its link and `xbin.openSession`, an org's harness
list in the launcher, and the admin console's `<bx-org-agents>` editor on
`apps/focusy` with the scripted `fake` provider; it sets org rules and the
workspace's bounds and puts every one back.
`welcome` (D278, D328) drives the welcome tile alone on a Tiled screen, as
a new workspace shows it (the showcase at the tempo it was composed at,
through its `testApi().pace(1)`: the pass's waits are that tempo's; the
tour's own pace is checked once in real time — scene 1, pauses and
pointer travel, takes twice as long, while a transition of the drawing and
scene 2's typing keep their speed). It reads where the tour stands from
the page (`#tour[data-mode][data-at][data-held]`, `body[data-view]`) and
waits on those, and it clears the person's record of the showcase (the
tile's `tour` pref) for a first visit: only the showcase in the layout,
centred; nothing starts by itself (idle on every frame across 3 s);
"Start the N-second showcase" with N within a second of the scenes' own
length, which the measured play agrees with — on a busy machine too,
forced (every timer the tour sets 6 ms late: scene 2's 83 steps still
take its length, laid end to end); each scene plays and waits,
Next quiet while it plays and breathing only while it waits, one scene
on per press; → ← Home End, the markers, Replay; after the last scene the
working parts take the showcase's place, the record says `ended` and a
reload opens on them; Watch the showcase again; Skip recorded; a note's
link opens the board whatever the record says; a playing scene holds on
another screen; reduced motion's stills (nothing moving on any frame after
each Next, all twelve, watched from the click's own task); a hovered note's picture; deep
links; `xbin:open-agent` opening the dock on a click and not on a page's
own message; the phone's dock under the top bar; no sideways scroll at 360
and 390 px. It holds the tour's drawn menus to the shell's own lines and
order (`tileMenuItems`, `canvasMenuItems`, `modes.js`, the literals in
`shell-tabs.js` and the agent's words), so a renamed control fails it
until the tour says the new name. It holds the motion to its rules from
inside the page, every animation frame (an init script, `WATCH`): the
stage, the caption block, the controls and the box under them keep their
boxes through the first 2.5 s of playing and across every scene's end, at
1280 and 390; no tile named welcome is drawn; slack-bridge is under
*mine* from the first frame; scene 1 starts with no tile and no callout;
the tile agent's window shows only once 90 % of the new tile's page is in
place; the Configure tab shows while the page is part built, its key only
dots; a plan's review is drawn over the dock, never in it, and closes
itself `PLAN_CLOSE_MS` after its results; wbr-bot's rows say bound, and
the plan's card that its waiting lines were applied, only after the
plan's results and once its page shows the two slots; each still shows
its control; at 390 the stage, caption, button and all twelve markers
(≥ 24 px, with a gap) are on screen unscrolled; no word of either example
page or of a review is cut, outside its box or over another. It holds a
plan's review and the plans' cards word for word to the product — the
chrome's own functions (`planWords`, `lineNotes`, `resultsWords`, …) run
on the same plan, and xbind's sentences to the format strings in its Go
sources. Each scene's end as it waits lands in
`out/welcome-<theme>-<width>-s<n>.png`; `WELCOME_VIDEO=1` also records
a whole self-paced run in each theme and logs each scene's length.
`welcomeClicks` (D328) plays the whole showcase at six widths at once —
the desktop's drawing at three stage widths, the phone's at three — and
holds every click label clear of the typed text (each line of it), its
caret and the control pressed, from the word's first frame until the
next word; it checks it saw every click the scenes make (the tour's own
count, `testApi().clicks()`) and logs the smallest gap. `welcomeNotes`
(D328) holds the working parts at 1280, 720, 400 and 320 px in both
themes: the mental model only as its note, in "start here" beside
Workspace agent, its drawing inside its figure with no word under 13 px
and its caption saying every part; the old `#model-h` anchor; the way back
from a note — at least the control's height, in contrast, first in the
keyboard's order, by click, Enter and Escape.
`codeEdit` (D286) drives the tile window's editor on a tile it makes
(`apps/codeedit`, two committed files): autosave and the tab's word,
Ctrl/Cmd+S (never reaching the shell's own), the gutter against HEAD and
Revert, autosave off, a conflict resolved both ways, a clean buffer
following the disk, New file, proposals (one chunk accepted, one
rejected; a new file), the inline edit through a fake provider
(`f.code.fakeInline`) — no model —, Ctrl/Cmd+L's `bx-assist-open`, a
reader (`infra1`, read on the tile) and a phone; it reads the editor
through `testApi().code` (`editor(path)`, `stageProposal`,
`proposalResult`, `open`, `active`), never the elements' members. Run it
in both themes; it puts the admin's `editor` pref back.
`settingsWindow` (D341) drives the settings window through the shell's
`testApi()` (`openSettings(section?)`, which settles once the window shows,
`closeSettings()`, `settingsKind`, `settingsWindow()` — the window's own
`testApi()`: `sections()`, `section`, `hits`, `list`, `whenReady()`,
`setFilter(q)`, `show(id)`) and Playwright's piercing locators
(`bx-shell bx-settings …`): its size at 2560 × 1440, the groups, every
section's controls, a change in each taking effect, the filter, the
keyboard, Esc and the scrim with the focus back on the chip, the
remembered section, who sees This screen and Workspace, the workspace
agent's Preferences on `agentchrome.js`'s faked delegation,
`/xbin/settings#sign-ins`, a phone, and the small menu with
`/vendor/bx-settings.js` routed to a 404. `SETTINGS_SHOTS=<dir>` also
writes the review set (every section, both themes, both densities, three
widths); the passes that opened the old menu (`gridScale`, `layoutSync`,
`grantDismiss`, `deviceTheme`, `partitionsEntry`, `devices`, `appHelp`,
`firstRun`, `screens`) go through the window, and `pairing` and most of
`devices` through the devices panel as a modal (`openDevices`).
`mobileEditor` (D348) drives the mobile screen editor through the shell's
`testApi()` (`newMobileScreen()`, `openMobile(id)`, `mobileOpen`,
`mobileScreens`, `orgMobile`, `mobileAddTile(path)`, `mobileEditor()` —
the editor's own `testApi()`: `cards`, `selected`, `select(path)`,
`width`, `scale`) and real pointers and keys on its piercing locators: it
writes two native tiles into the workspace (a counter card that takes
taps, a list), makes a screen from the sidebar's group, its name and
emoji, adds tiles through the shell's picker and the sidebar, taps inside
a live card's frame, reorders and resizes by pointer and by keys, the
iPad width, Mobile copy, a second browser context following, an org
screen's draft and publish, a reload, and `/xbin/mobile` with every
`/c/shell/` request aborted and in a narrow window; it puts the layout
back. Run it in both themes. `MOBILE_SHOTS=<dir>` also writes the review
set (the theme in each name), with two shots at 2560 × 1440 at 1.5×.
`emojiPicker` opens the emoji picker (`/vendor/bx-emoji.js`) with that
editor's button and drives it through its `testApi()` (`ready`, `failed`,
`query`, `active`, `foot`, `groups`, `group`, `results(n)`, `drawn`,
`focus`): its list held back and failing, the keys, the search, Remove, each
way to dismiss it, over a dialog, the recent ones over a reload, an org's
refused save, and the phone's sheet by touch. It logs what an open costs.
`inbox` (D347) drives the notification inbox against the real routes —
a tile's own page notifies its person (`POST /api/xbin/notify` from the
frame) — through the shell's `testApi()` (`inboxChip`, `inboxOpen`,
`openInbox(open)`, `inbox()`, `inboxPopups()`: the panel's and the
popups' own `testApi()`) and piercing locators (`bx-shell bx-inbox …`):
the chip's count and popups, a row opened landing on its place, a second
browser reading what the first shows, dismiss, History, Restore, Undo,
levels, filters, the keyboard, Settings › Notifications, the Agent tab
reading its session's row (the scripted agent: unisolated), `/xbin/inbox`,
a phone, and an older xbind (the module, then the routes, routed to a
404); it ends its agent session and drops the window's saved state, which
a phone would draw over the next pass. `INBOX_SHOTS=<dir>` writes the
review set (faked lists by route: empty, one row, a hundred, sticky
popups, history, settings; 1440 and 2560 × 1440 at 1.5×, 390; both
themes).
`pushDiag` (D393, D396) drives phone notifications where people look —
`/xbin/devices#push`, the inbox row's trail, Settings › Notifications'
row — against the real routes (D391) and a **fake push relay**
(`hack/ui-harness/fakerelay.js`, which `devices` and `appPush` start too)
on `$PORT+8`, which `run.sh` gives every harness xbind as
`XBIN_PUSH_RELAY` (so no harness xbind ever registers with the project's
relay; a kept instance from before that gets the fake stored first): it
registers the workspace, knows its key, lists background pushes, accepts a
push to a handle starting `okok` and refuses one starting `apap` as Apple
does (`apns_refused`, `BadDeviceToken`). An admin with an enrolled phone
and a browser's registration turns push on in one click, sends a test
notification (each phone's answer, verbatim), reads each phone's last
result, the log and the last errors; a tile's notification is pushed,
read on the web and taken back — said in the page's log, nothing in the
inbox —; one the fake refuses for both phones wears the inbox row's "not
delivered"; Turn off is asked once, the next notification is not sent and
its row says nothing (Settings › Notifications' line does); dev1, who
isn't an admin, gets no button and xbind's refusal of a test. First, in the
settings window (D396): no mark on Notifications while the admin has no
phone; with two, the admins' `push-off` alert (`GET /alerts`) and the
shell's banner with Turn on (a refusal, served, in a toast; then on in
one click with the person's own session, no frame token, a toast, the
banner gone; never in dev1's shell or alerts, each read waited on), the
needs-you mark, the row first — xbind's words as a
warning, Turn on, Phones and log —, Turn on there (one `PUT {}`, the mark
gone), a test with each phone's answer under the row; last, dev1's row
(the words, no Turn on, no mark) and Devices note. It waits on the
window's `testApi().whenBadges()` (this opening's sections known, every
badge asked for answered) and the row's `testApi()` (`push`, `pushBusy`,
`test()`, `whenPush()`). It reads the section through the devices
page's `testApi().push()` (`state`, `busy`, `confirming`, `phones()`,
`log()`, `test()`) and the inbox's `drawn()` (`trail`). Run it in both
themes; it puts push off and removes its registrations and device.
`PUSHDIAG_SHOTS=<dir>` also writes its review set (off, admin, the log,
a person, the inbox row; 1440 and 390; the settings window's off, nav
mark, tested and person shots and the top bar's chip). The same section,
row and preferences' row on faked answers in every state are
`hack/push-diag-page.test.mjs`'s (a browser, no xbind: `make js-test`).
`appPush` (D396) drives the admin console's workspace → xbin app → Phone
notifications against the real routes and the fake relay, in both themes:
off (the relay Turn on uses, the registrations), on in one click (`PUT
{}`, no confirmation; who and when, the key's check), a test from the
admin's session for the counts and the last errors (one phone the fake
refuses as Apple does), off in one click (`DELETE`; the registrations
stay) — the console's `push-off` alert row with "turn on…" there while off,
gone at once when on; by route interception a refusal (the box put back, xbind's words),
the environment's relay and an xbind without the route; a phone's width.
`APPPUSH_SHOTS=<dir>` writes its shots. `devices` checks the window's
Devices and the panel saying push off in xbind's words with Turn on,
first (under Add a device; under the panel's lede), and
turns push on from the panel against the fake relay (`DEVICES_SHOTS=<dir>`
writes those two shots); both leave push off.
`harnessAdmin` (D340) drives Workspace → Coding agents through every
state on the backend's own example answers of `GET /agent/harnesses`
(`hack/ui-harness/fixtures/harnesses/*.json`, written by
`internal/harness` `TestWriteExamples` — copy them again when the view
changes), served by route interception: unavailable, never checked,
checking, updates, installing (one at a time), a 409, failed, a registry
that couldn't be reached, an update only older images need, managed with
the previous release kept; the last shown one switched off on the real
bound, the filter, the keyboard, the admin console's tab and its one line
when `/vendor/harness-admin.js` answers 404, and a person who isn't an
admin. `harnessPrefs` drives You → Coding agents on the real API with the
scripted agent: Default, hiding (the launchers' "Hidden by you" in the
cards, the + menu and the Agent tab, and the way to the setting), Mode and
Model reaching a new session, saved sign-ins. Both run in both themes;
`CODING_AGENTS_SHOTS=<dir>` writes their review set (every state at 2560 × 1440
compact and comfortable, 1440 × 900, 390 × 844). `startScreen` (D439)
measures the tile window's start screen in both themes, over panes of 220 to
1400 px by 150 to 700 px with little, usual and everything on it: all of it
within what scrolls, equal cells, one column width or two, what has to be in
sight in the default and the smallest window; and the double click, the failed
listing, listings and starts answered in another order than asked, the keys,
the hand-off's line and what lies under it, and a phone. A rule of its goes in
`wrong()`, over what `measure()` reads. `harnessReal` runs on the
`isoharness` profile: `--isolate` on an xbind built with `-tags
harnessfixture`, whose store knows a fifth harness, "fake", installed from
`$HARNESS_DIR/harness-fixture` (the pass writes it, with a static build of
the scripted agent as its program: `bin/harness/harnessfixture/fakeacp`)
— opening the section checks, Update goes through Installing and the
release's check to Updated, the person's section shows the version, Use
built-in, and a release whose check fails shows Failed with its reason.
Every harness xbind is given a closed local port as its npm and GitHub
mirrors (`run.sh`), so no pass ever asks a real registry.
`deployments` drives the terminal window's Deployments panel on the static,
org-owned `deployy` (so it needs no `--isolate`): a manager, a terminal-level
user and a reader add `dev` with live reload attached, see the rows, the
tile API select's targets and the reader's filtered view; promote, roll
back, set an edge, read registrations and "would notify", protect the
primary, and restore the zero state at the end — a part this xbind can't
exercise prints `SKIP` with what it got. The
agent passes don't run under `HARNESS_ISOLATE`: their scripted fake agent is
a host path the tile sandbox can't see. The harness xbind serves the source
tree's scaffold over the workspace's copies (`--dev-overlay`);
`HARNESS_NO_OVERLAY=1` serves the workspace's own, which `oldScaffold` needs:
it swaps `shell/` and `tiles/admin/` for the last release's
(`HARNESS_OLD_SCAFFOLD`, a git tag), checks them against partitioned and
pending tiles, and puts the workspace's back byte for byte; it also serves
a tile limits alert (D203) and checks the old shell and admin console show
its words, `/xbin/limits` in them. Under the overlay
— the default run — it `SKIP`s, said so, so only a run with the switch covers
it (give a `--shots` run against that instance the switch too).
`systemPage` drives `/xbin/system` (D227) against the real API, and
`oldScaffold` checks the last release's shell and admin console show no
tile, card or sidebar row for a system component while `/xbin/system` lists
them. A default xbind has one, the workspace agent (`xbin/wsagent`): held
without sandboxes, so run them with `HARNESS_ISOLATE=1` to have it up, in
any order: `systemPage` takes the component's access entries away before it
checks that nobody but admins has it, and it, `wsAgentPage` and
`agentChrome` put back what they changed (the switch, who has one, pause,
the entries), however they end. `HARNESS_GO_TAGS=sealedfixture`
builds the harness xbind with the fixture table instead (two fixture
components, `internal/sealed/table_fixture.go`; `bin/xbind` is then a
fixture build — rebuild it before using it for anything else).
`agentChrome` drives xbin's chrome for the workspace agent twice: a faked
matrix (the delegation routes answered by the pass: every request kind,
the states, a hostile page in the dock's frame, the sign-in step) and,
with sandboxes, a **real-holder** section with nothing intercepted —
setup by the chrome's own buttons, the holder's frame, a request filed by
the scripted model (`hack/fakeopenai`'s `ws:` lines), the tray by live
events, the sheet from the page's message and from the tray, the ticket
used, pause, an admin change set. `wsAgentPage` is the agent's own page in
the dock on that real backend — empty state, sessions, the scope panel, a
scripted turn's cards, the notebook — in dark and light, at 1280 and 430.
`wsAgentLoad` is that page while its backend starts (`ws/loading.js`): the
page's `GET /ws/state` held by a route (as xbind holds it during a start)
or failed, it asserts from the frame's first byte (an init script samples
every mutation and animation frame) that the normal page's shell is never
on screen, the loading state and typing into it, one swap that keeps the
text, caret and focus and moves neither the strip nor the box (±1 px), and,
on Playwright's fake clock, tries past the old budget (no connection, a
503, Try again, "taking longer" after 20 s); its shots,
`out/wsagent-load-*.png`, are dark and light at 840 and 420.
All three need `HARNESS_ISOLATE=1`; a development xbind compiles the agent's
backend on first use (about 15 s warm). After a decision on a sheet the
dock shows the next request that waits once it has read it — for a moment
there is no sheet at all — so a pass waits with `afterDecision`
(`passes/agentchrome-settle.js`: that next sheet, put off with its ×),
never with one look that saw none (on a loaded machine the next sheet
came up after it, over the pass's next step).
`agentSigninRows` draws a start's coding-agent sign-in (D266, D267) on
`agentChrome`'s faked delegation with xbind's own sign-in store — the
sheet's in-place card runs the guided sign-in on fakebin's `claude` —:
the sheet's signed-out line and its secondary Start, and the saved
sign-in's tick on a pending row of Approvals, its body held to the sheet's.
`agentSigninWait` boots an xbind of its own the journeys' way (below; the
scripted coding agent planted with `--require-login`) and drives a tile
agent the workspace agent started that comes up signed out: its row's
`needsSignin`, Approvals' row, the session's card and "Use my …
sign-in in this session", the restart and the held brief sent once.
`journeyManual` and `journeyAgent` measure the first-run journey — from the
first login on a fresh install with a host-provided LLM to an agent
instance that calls a tool of a new MCP tile — by hand and through the
workspace agent, counting every interaction through one counter
(`passes/journey.js`: a navigation, a click, a field, a key; waits timed,
what no screen says and the agent's dead ends listed beside). Each boots an
xbind of its own as an install runs one (no `--dev`, `--isolate`, the
owner-token login, the vault unconfigured, `XBIN_LLM_CONFIG` naming
`hack/fakeopenai`) on a workspace `xbind init` just made, on `$PORT+3`
(`JOURNEY_PORT`; its model on the port after), and stops it — so they need
`HARNESS_ISOLATE=1` and the release's build of the agent (`make sealed`:
without `--dev` xbind never compiles one), and `SKIP` otherwise, said so.
They use nothing of the seeded workspace, so `--shots journeyManual
journeyAgent` runs them with no harness xbind up. The step tables land in
`out/journey-<name>.md`, a screenshot a step in `out/journey-shots/`
(`JOURNEY_SHOTS`). The scripted coding agent is planted in the tile it
works in (`XBIN_AGENT_FAKE` names a path inside it, which the tile's
sandbox sees) and copies `fixtures/journey-dice` into place where a real
one would write the server. It is also xbin Agent's program there
(`XBIN_AGENT_PROGRAM`, D342: xbind runs that command instead of its own
build of the agent — the plain harness's `run.sh` sets it too), so a
start that names no coding agent, which opens xbin Agent wherever a model
is connected, runs a script and not the template's tile mode. `journeyAgent` plays the one-plan path (D238)
and asserts it: one prompt, no single request filed, xbin's review of the
plan — the lines' words, which start ticked, what needs what, the opt-in
offered on the review — applied in one go, the agent's own check of the
hook-up (the assistant's `GET /tools`), no dead end; a regression that
brings a dead end back, or a second approval, fails it. After the count it
plays a second plan with a tile agent's start (the scripted coding agent,
planted then) to drive the start line and its apply with no sign-in step;
its screenshots of the review are `out/journey-shots/plan-*.png`. Both go
through the first-run sheet (D237, D276) the login URL now lands on — the
host's model, so one page: the username, a password, Generate and Copy —
and open the Tile Manager from the sidebar, and the dock from its chip:
a new workspace's first screen is the welcome tile alone (D277), and the
dock no longer opens by itself. The review's
other states — a mode that doesn't ask, a person who is no admin and Ask an
admin, a request from another person, a kind the page doesn't know — are
`agentChrome`'s, on its faked delegation (`passes/agentchrome-plan.js`,
`out/agent-plan-*.png`, both widths; run it in both themes).
`journeyReal` is the same journey with **nothing scripted** — a real model
behind the workspace agent and a real coding agent from the rootfs in the
tile — for a run against an endpoint you name (`JOURNEY_REAL_BASE`,
`JOURNEY_REAL_MODEL`, `JOURNEY_REAL_KEYFILE`: xbind reads the key from the
file; the pass never sees it) and `SKIP`s without one. It asserts nothing
about what the model says: it drives what a person would (Review…, the
ticks, Apply, each permission request in Needs you, its own roll in the
assistant) and records what happened — `out/journey-real.md` (the counted
steps), `-notes.md`, `-summary.json` (interactions, seconds per stretch,
tokens) and `-transcript.md`. `hack/wsagent-real-run.sh <base-url> <model>
<key-file>` runs it (`--bench N`) together with the scenario list of
`builtin-templates/agent/_backend/testdata/ws-real-model-scenarios.md`
(`test/isolated/wsagent_real*_test.go`: skipped unless
`XBIN_REAL_LLM_BASE` is set, so CI never calls a provider) and writes the
graded table; `plans/wsagent/real-model-run-2026-11-17.md` is the first
such run.
Scenarios 36–40 (`test/isolated/wsagent_real_checks_test.go`,
`wsagent_real_icon_test.go`) are the 2026-12-18 batch's agent features,
run once against a real model before a release: Why and Summarise on a
workspace conversation (36, D365), that conversation's prompt cache call by
call — `node hack/trace-cache-table.mjs <trace-url>`, the kit's own
`cache.js` on the served trajectory, its credential in `TRACE_HEADER` —
(37, D366), a new tile's icon from its building agent with the person's
sub-agents off and on (38a, 38b, D369), a tile's own icon left alone (39)
and several approvals at once answered by one "always" (40, D372). Their
tile agents are xbin Agent on the connector, which takes at most 6 calls
of a person at once; each tile agent is stopped at a model-call cap and a
wall clock. A row's grade is `pass`, `partial` (a "should" missed),
`model` (the model did not do its part: the product was not reached) or
`fail` (the product did not do its part). `--scenarios` naming only these
runs only their test; `hack/wsagent-real-run.sh --rehearse [--scenarios …]
[--port P] [--out DIR]` plays them on the scripted model
(`hack/fakeopenai` on P+20, its `ws:` scripts carried by what the person
says) so the plumbing is proven before a real token is spent. 38's
connector quota is at least 20 M tokens per person and day (a building
turn passed 3 M on a real model; a turn the run's quota stopped is graded
as such, not as the model's), and its Apply sends the line kinds the
chrome shows (`knows`). 38 runs over
a reflinked copy of the base rootfs whose `bx` is this tree's (set
`XBIN_ITEST_DIR` on the rootfs's filesystem; default
`~/.cache/xbin-real-rootfs`). What each run keeps under `--out`:
`table.md`, `transcripts/s<id>.md` and `s<id>-tile-<session>.md`,
`analyses/` (36: the analyses whole and their claims with quotes),
`cache/s37/cache-table.{md,json}`, `icons/38a|38b/` (the SVG, `bx icon`'s
words and `look/look-16.png`, the check), `events/s40-*.json`.
The tile agents have their own real-model run: `test/llm`
`TestTileAgentReal` (D342–D346; skipped unless `XBIN_TILEAGENT_REAL_OUT`
is set) boots a release-style xbind — sealed builds, auth, sandboxes —
whose connector's upstream is the endpoint `TestHarnessReal`'s
`XBIN_HARNESS_REAL_*` name, opens sessions as a person does (no coding
agent named: xbin Agent) and grades fifteen scenarios from what reached
xbind: coding on Go, Python and frontend tiles, a failing start,
deployments, a long task, ask mode, cancel and steering, compaction and
resume, `xbin_docs`, sub-agents, a scheduled job, a session without the
tile API, the door from Codex and OpenCode.
`XBIN_TILEAGENT_REAL_WITH=xbin,opencode` runs the coding scenarios with
each agent for a comparison (time, model calls, tokens, memory). Its
header says how to run it so the memory figures are the sessions' cgroup
leaves. Its `fan-…` scenarios are about xbin Agent's own sub-agents,
forks and workflows (D409–D411): whether a model shares work out where
that helps and not where it doesn't, what its scripts get wrong, Stop, a
message and Ask before changes in the middle. They are about rates:
`XBIN_TILEAGENT_REAL_TIMES=3`, and `XBIN_TILEAGENT_REAL_SHORT=1` where
what the workspace's AGENTS.md says doesn't matter. `TestAgentReal` asks
the same of an instance of the agent template, on both wires, and
`TestWsRealModelKids` of the workspace agent
(`hack/wsagent-real-run.sh … --scenarios k1,…,k8`).
**All of these ask the provider through one gate** when several run side by
side, or when an allowance of tokens has to hold over them:
`hack/llmgate`, a proxy on loopback that holds the key and lets at most 8
requests be upstream at once and about 1.5 M prompt tokens with them, the
rigs in turns; the rest wait. So the number of rigs isn't the limit: run
as many as 8 requests keep busy, two or three times what they would be
without it.

```
go build -o "$TMPDIR/llmgate" ./hack/llmgate
"$TMPDIR/llmgate" -up https://<provider>/v1 -key ~/.cache/xbin-llm/key -budget 20000000 &
export XBIN_LLM_GATE=http://127.0.0.1:28080     # no base URL, no key file for any rig
hack/wsagent-real-run.sh deepseek/deepseek-v4.1-flash --out … --scenarios …
XBIN_HARNESS_REAL_MODEL=deepseek/deepseek-v4.1-flash XBIN_TILEAGENT_REAL_OUT=… …   # test/llm, as above
curl -s $XBIN_LLM_GATE/gate                     # in flight, queued, spent; by rig
```

What was spent, cached tokens counted, is kept in `-spend`
(`~/.cache/xbin-llm/spend.jsonl`), a line a request, over every run of the
gate; past `-budget` each request is answered 402. A new allowance is a new
file. A provider's 429 or 5xx holds everybody for as long as it says, then
one request goes first. A stream that waits gets a comment every 15 s, so
that no agent takes it for dead (90 s). The connector's own quota per person
is the rig's still: raise it (`XBIN_TILEAGENT_REAL_QUOTA`, `--quota`) where
a scenario costs more: `fan-audit`, an audit of eighteen modules with faults
planted in thirteen, had not ended at 18 M (2026-12-24). Changing `-budget`
means a restart, which cuts the requests under way; the agents ask again.
`TestNotifyReal` (test/llm) asks whether a model notifies as people want
(D438): automations and a chat on an instance of the agent template, each for
a person of their own, graded from that person's inbox as xbind stored it;
`TestNotifyBuildReal` whether the code it writes for a tile does: the backend
is built, run in bubblewrap with a clock of its own and led through two weeks
by its routes, and what people were told is held against what waited for them
(`TestNotifyGrader`, part of `make integration`, tests that; `…AGAIN=1` leads
kept code again without a model). `TestTileAgentReal`'s `tell-needs` and
`tell-ready` ask it of a scheduled job of xbin Agent's. Run them
after changing `notify_user`'s words, the prompts' line for a run nobody
watches, or what AGENTS.md and sdk.md say of notifying:
`XBIN_NOTIFY_REAL_OUT=… XBIN_NOTIFY_REAL_ONLY=needs,export …`, the variables in
`notify_real_test.go`.
The gate's tests (`go test ./hack/llmgate`) run on a provider and a clock of
their own.
`firstRun` asserts that sheet (D237, D276) and a new workspace's first
screen (D277) on xbinds of its own, booted the journeys' way
(`boot(name, {llm, host, vault, insecure, fakeKey, prepare, demo,
keep})`: no host file, more of the host's keys, the host unsealing,
`--insecure-vault`, the one key `hack/fakeopenai -key` takes, a hook that
changes the workspace before xbind starts, `XBIN_TEMP_DEMO=on`, a restart
on the same workspace), each state on an instance of its own
(`HARNESS_PART` A–J): A the installer's default with the host's model — the username's
rule, the keyboard path, a weak password, Generate and Copy (the
clipboard read back), a repeat edited to differ, a browser that said
"Not now" before, the framed shell, the phone (16 px fields, 44 px
targets, the button above a keyboard), then the whole of it with no page 2,
no dock, the Tiled first screen with the Tile Manager, API docs and
admin console in the sidebar and Open tile, a second browser after and
the swap refused; B no model — page 2, an address that answers nothing
and a refused key said in place with nothing kept, the right key, the
model picked, a reload on each phase; C the host's `workspaceAgent` on
for admins with the vault's setup answered 500 (what is left); D the
host's `false` and a sealed vault (answered by the pass); E the previous
release's shell and root page (`HARNESS_PREV_SCAFFOLD`, default v0.3.89,
by `git archive`) mounting this sheet, the vault failing on page 1 and
asked again on page 2, a second tab of the old shell — no gate — and its
Canvas first screen; F no vault, on a phone, both pages by touch; G–J a
temporary demo (D304) — G with the host's model: the login URL ends in
the workspace as the account `admin` (vault unsealed, the agent on for
admin alone, one account, recorded by id and uid), a second browser and a
restart land there with no sheet, a cookie the link set before the
account existed gets the sheet's demo state and no second account; then
the link's sessions: rotating the owner token (or turning token sign-in
off) from the link's browser answers 409, rotating it as a bearer signs
that browser out at once (a reload lands on `/login`, whose note says the
demo's sign-in link gets them back in), the old link is refused and the
new one signs in; H without a model: page 2, signed in
already; I the demo's call held (its status under the words, the sheet's
layer over the phone drawer's) and answered 500: said in place, Try again
focused, then completing — and the call's other ends, each in a browser
with the token's cookie from before the account: another tab signing it
in meanwhile, the answer lost after xbind signed it in, a 409 — never an
error view or a form, always `admin`; J a demo whose vault was set up
before it was one: sealed, the sheet's "the vault is locked" left to do,
Continue (G–J live in `passes/firstrun-demo.js`, what both halves use in
`passes/firstrun-lib.js`). Through G–J an init script (`WATCH`)
observes every document from its first byte, so page 1's form never
existing is asserted, not sampled: a MutationObserver's records reach it
before the next paint and hold the inserted nodes themselves (a form
present for one microtask fails it). Its
screenshots — every state at 1280 and 390, dark and light, and at 200 % —
go to `FIRSTRUN_SHOTS` (default `out/firstrun-shots`); its passwords, keys
and passphrases are made per run. Same needs as the journeys. The seeded
workspace keeps the first screen from before D277 for every other pass:
`seed.sh` sets a workspace default screen of the four tiles (D37 wins
over the root page's seed).
`limitsCaps` drives the tile limits (D203) end to end against the real API
in both themes: the harness xbind enforces only the data disk quota (no
cgroup delegation, VM runtime or tile sandboxes), so its tiles root their
scope and ask `"disk"`; a cap hit can't be produced, so its OOM and
full-quota alerts are served by route interception while their raises go
to the real `POST /limits`, and it `SKIP`s the real hit and the VM and
sandbox kinds, said so (`test/limits` drives the real OOM and quota path).
`apptunnel` and `pairing` cover app tunnels' UI (D204) in both themes and
at phone width, against the real API: `run.sh` gives the harness xbind an
iroh sidecar (`HARNESS_IROH`: `bin/xbin-iroh` when built, else
`bin/fakeiroh`, which it builds; `XBIN_IROH_RELAY=disabled`, so nothing
leaves the box), and a pass's phone is `hack/ui-harness/phone.js` running
`bin/tunnelpair` — devclient over the same binary's client mode — on the
link the dialog shows: it prints the code it computed, hears enrolled or
rejected, leaves on SIGTERM (ending its stream, so xbind sees it abandon at
once) and, with `-connect`, signs in over tunnel/1 and stays connected.
`apptunnel` turns the real tunnel on (running, sandboxed as xbind says, the
endpoint id, the relay `XBIN_IROH_RELAY` overrides), counts a connected,
synced phone and a classic device, runs Test, refuses app connections
outside the tunnel through its confirm, saves the default and a person's
own device limit; `pairing` draws the big QR code (decoded by `zbarimg`),
rewrites the address (the dialog keeping its push-off note away while the
code is on screen, D396, so the code still fits), and has phones pair with
the same code on both screens: They don't, Codes match, replacing a device at the limit, a phone
leaving (abandoned), the classic code, iroh-only's `rq=1`, the panel at
the limit with tunnels on and off, and `/xbin/devices`. Each puts the
workspace back (tunnel off, no devices, limits default). Only what the
real xbind can't produce on demand is served by route interception: n0's
relay, a custom relay's token slots (`XBIN_IROH_RELAY` makes a relay PUT
409), a failed unsandboxed sidecar, an xbind without the routes, a pairing
that expired or that xbind forgot (404), and a 409 at the limit the device
list didn't predict. Without `bin/tunnelpair` or a sidecar the real halves
`SKIP`, said so. `pairing` serves `web/devices.html` itself when xbind
doesn't. `devices` gives the admin an own limit of 3 for its two classic
devices (the workspace default is 1, D204) and clears it after.
`llm` covers the LLM connector's UI (D226) end to end against the real API,
with `hack/fakeopenai` as the one provider: `run.sh` starts the harness
xbind with a deployment file (`XBIN_LLM_CONFIG=$HARNESS_DIR/llm-host.jsonc`,
written empty — it sets and locks nothing — so no other pass is affected),
and the pass writes a host's settings into it for its locks half (xbind
reads a changed file again) and empties it after. The seed dismisses the
setup card for the workspace, or it would sit on every admin page of every
pass; `llm` re-arms it by removing `data/llm/setup.json` and dismisses it
again — on a workspace whose connector was configured before (a `--shots`
rerun) that half `SKIP`s, said so, as the card is then gone for good. It
adds a provider through the form and checks the key is nowhere on the page
afterwards (text, attributes, field values), runs Test, saves the default
model, the people switch and three quotas, has dev1 call until an org's
warning limit and then the default's stopping one are reached (limits are
set relative to what was already counted today, so a rerun holds), reads
the alerts, the usage tables and dev1's own page, and drives the admin
console's tab and its users and organisations quota rows. Run it in both
themes; it leaves the connector unconfigured. `oldScaffold` also checks
that the last release's shell and admin console show the setup alert's
words — `/xbin/llm` in them — with no tab and no card, and that the page
works beside them.

**The test run is `hack/ui-harness/run.sh --all`** (`all.js`): every
asserting pass on a fresh instance of the kind `hack/ui-harness/needs.js`
declares for it (plain, `--isolate`, partitioned, the sealedfixture build,
strict asset gating, a light system, an xbind of its own), as many at once
as the machine holds (isolated ones at most 8: their sandbox launches
serialise machine-wide), each need built or the run `NOT RUN` with the
reason, a `SKIP` needs.js doesn't expect a failure, one summary, non-zero
on anything but all green. `--changed REV` runs what a change can reach.
A pass that asserts a wall-clock budget (a first frame ≤ 400 ms, Stop
within 2 s) is marked `alone` in needs.js — the whole pass, or the part
that times — and runs after every other run, one at a time, with nothing
else of the harness running: a budget timed beside 31 other instances
measures them (a check saying "≤ … ms" in a pass not marked fails `make
js-test`). Keep the timed part a part of its own: the alone phase adds to
the whole run's time.
`hack/ui-harness/README.md` has the options; a pass added to `shots.js`
goes into `needs.js` too (`make js-test` checks). The commands below are
the by-hand uses — one instance, to look:

```
hack/ui-harness/run.sh --all              # the test run: every pass, in parallel, one summary
hack/ui-harness/run.sh                    # build, fresh workspace, seed, every pass, stop
hack/ui-harness/run.sh --keep             # …and leave xbind up on $PORT
hack/ui-harness/run.sh --shots windows    # one pass against the running instance
hack/ui-harness/run.sh --restart          # rebuild xbind, same workspace, every pass
HARNESS_ISOLATE=1 hack/ui-harness/run.sh --keep livereload   # xbind with --isolate on $XBIN_TEST_ROOTFS
HARNESS_NO_OVERLAY=1 hack/ui-harness/run.sh --keep oldScaffold  # no --dev-overlay: the workspace's own scaffold (below)
HARNESS_GO_TAGS=sealedfixture HARNESS_NO_OVERLAY=1 hack/ui-harness/run.sh --keep oldScaffold systemPage  # with two fixture system components
HARNESS_ISOLATE=1 HARNESS_NO_OVERLAY=1 hack/ui-harness/run.sh --keep systemPage oldScaffold agentChrome wsAgentPage  # the workspace agent, for real (this order)
HARNESS_THEME=light hack/ui-harness/run.sh --shots appearance themeCanary  # a light system (default dark)
hack/ui-harness/app-help-shots.sh         # the iOS app's help screenshots (native/AGENTS.md)
(cd hack/ui-harness && node shots.js --list)
```

Rules that keep it cheap to maintain:

- **Passes drive the elements' `testApi()`** — `bx-shell`, `bx-frame` and
  `bx-admin` each expose stable names over their private state (open a
  tile, set a float, open the admin window, read the toasts…; the frame's
  `layouts` is what its `open(layout)` takes — a pass compares against
  it, never a count — `ide` drives its panes, tabs, tools, dock and status
  bar (D202: `panes`, `focus`, `openTool`, `openFile`, `open(ref)`,
  `split`, `move(ref, pane, zone)`, `setDock`, `sessionRef(i)`, `status`),
  `code` its editor (D286: `editor(path)` — text, save, marks, chunks,
  conflict and their controls —, `stageProposal`, `proposalResult`,
  `fakeInline`, `open`, `active`),
  `reloads` the reloads it completed, and `deploy` its
  live reload controls: `state`, `chip`, `offer`, `entry`, `banner`,
  `chipItems()`, `chipAction(label)`, the tile API select's
  `target()`, `apiOptions()` and `setTarget()`, `panel()` — the Deployments
  panel's own `testApi()` — and `refresh()`). A pass
  never touches a `_member` or walks `shadowRoot` by hand; `make js-check`
  fails on `._x` in that directory. When a refactor renames state, only
  `testApi()` moves. The surface reads and writes existing state — no
  test-only branches in production code.
- **DOM hooks are part of the markup contract**: `.card[data-path]`,
  `.item[data-path]`, `.float[data-path]`, `.ghost[data-path]`, `.spawn`, `.admin-pop`,
  `details[data-sec]`, `.netsetcard[data-netset]`, `.setcard[data-set]`,
  `[data-new-set]`, `[data-save-set]`. Keep them when restructuring
  templates. Playwright selectors pierce open shadow roots, so
  `bx-frame[src="apps/x"] .pop` reaches into a frame.
- **Terminal windows**: the pickers of the session in view live on the
  window's status bar (D202), and only while it has a session; a window
  under 640 px, or one whose bar doesn't fit them, folds them into one
  chip's menu (`testApi().narrow` says so). `showPickers(page, src)`
  opens that menu in a folded window (an empty window has no pickers: a
  pass that wants them starts a session first), and `PICKERS` scopes a
  selector to the status bar; never assume `.titlebar select.scope`. A
  session's element is in the window's stage, not in its pane: find it by
  `data-key`, through `testApi()` (`agent(i)`, `focusTerminal()`), never
  by its position in a pane. A pass that opens a window leaves nothing
  behind: it ends its sessions and deletes the `term:<tile>` window pref,
  or the window restores over the tile in the next pass (a right-click
  on the canvas then lands on it) — and the `termvm:<tile>` VM choice if
  it set one, or the next pass's sessions start in a VM.
- **The system theme is dark** in every context the harness makes (lib.js:
  `login()`, and `themed()` on the shared browser), as Playwright's own
  default would be light; `HARNESS_THEME=light` runs the same passes on a
  light system. A pass that needs a scheme of its own passes `colorScheme`
  (D184: documents that opt in follow it).
- **The browser has a network namespace of its own**
  (`hack/ui-harness/quietnet.js`). Chromium on Linux fails every request
  that is waiting for a socket with `net::ERR_NETWORK_CHANGED` whenever a
  link or an address changes anywhere on the machine — loopback requests
  included, and a page here queues a hundred module requests six at a
  time — so a sandbox starting next door (a veth, a tap) could cost a
  pass a module or a navigation. It has no switch for that. `shots.js`
  therefore starts it through `quietnet.sh` (`unshare -Urn`: netlink
  reports a namespace's own interfaces only, and nothing changes in this
  one), with xbind's port relayed across a unix socket so every URL,
  origin and cookie is what it was; a pass whose page must reach another
  loopback port adds it to the list in `shots.js`. Measured with 40
  modules a page for 12 s while veth pairs came and went beside the
  browser: 0 pages and 100-odd failed requests on the shared network, 75
  pages and none in the namespace. Where a namespace can't be had (no
  unprivileged user namespaces, no `ip`) the browser starts on the host
  and the log says so; `HARNESS_HOST_NET=1` asks for that.
  `hack/ui-harness-quietnet.test.mjs` holds the namespace and its relay.
  The agent template's browser scripts need none of it: every request of
  theirs is answered by a route in the test (`test/backend.mjs`), so none
  ever waits for a socket — `make agent-ui-check` passes whole under the
  same churn.
- **Wait for a condition, never for time**: `waitFor(page, (t) => …)`
  polls the shell's test surface, `waitSel` a selector, `settle` two
  animation frames after a state change. A fixed `sleep` is only right
  for a negative ("no menu appears") or a timer inside the element.
- One `lib.js` holds login, the in-page plumbing (`sh`, `fr`), waits,
  screenshots and the checker; a new pass is a function added to
  `PASSES` in `shots.js` — as its own module under `passes/<name>.js`
  (`shots.js` is at its size budget; `passes/users.js` is the model).
- **Headless Chromium hides scrollbars** (`--hide-scrollbars`): every
  scroller measures 0px wide and screenshots show no bars. A pass about
  them launches its own browser without the flag — `scrollbars` (D123: the
  6px bars, the focused-scroll tint across the shell and a tile document).
  `agentLong` (D124) streams the fake agent's `long N` script (hack/fakeacp)
  and pins the Agent tab's window: what is rendered, pages loading at the
  top without moving the row being read, a reload and a past session
  opening windowed at the bottom.

On this box: `PLAYWRIGHT_DIR=~/lcad-wasm` (Playwright + its Chromium) and
`HARNESS_DIR` somewhere outside the repo.

## Route inventory (routes ↔ OpenAPI ↔ protocol.md)

`internal/apicheck` mounts the broker on a server exactly as the daemon does
(plus the runtime handlers `internal/boot/api.go` registers, read from its
source) and reconciles three lists:

- what is mounted — `Server.APIRoutes()` (every `RegisterAPI` pattern) and
  `Server.CoreRoutes()` (login, `/c/`, `/vendor/`, `/docs/`, `/api/`, the
  WebSockets);
- `internal/server/openapi.go` — the `/api/xbin` surface with the capability
  each operation needs (served at `/api/xbin/openapi.json`);
- the protocol reference — `docs/protocol.md` (the entry: the shared
  conventions and the index) and its topic pages `docs/protocol/<topic>.md`,
  read as one list: every route row inside a code fence, i.e. a line
  starting at column 0 with `GET|POST|PUT|PATCH|DELETE|ANY` and a path
  (continuation lines are indented, so prose never matches).

A route's row goes in the topic page its area has (the entry's Topics table
names each; a new area gets a new page and a row in that table) — never in
`protocol.md` itself, which stays small on purpose: every embedded file is
capped at 512 KB (Embedded assets, above), and the reference once sat 14
bytes under it in one file. Split a topic page long before it gets there.
A code fence left open fails the test: it would flip prose and rows for the
rest of the page.

Rules: every mounted API route has an OpenAPI entry **and** a protocol
row; every core route has a protocol row; every documented row is a
mounted route; every `RegisterAPI("…")` literal under `cmd/` and `internal/`
is one the fixture mounts (a new registration site must be wired into the
test, or it silently stops being covered). Wildcards reconcile as you would
expect: a mux `{rest...}` covers one or more documented segments, so
`GET /vault/{rest...}` is documented as both `/vault/<component>` and
`/vault/<component>/<key>`; `<x>`, `{x}`, `[x]` and `res:<scope>` segments
are all "one segment"; `?query` suffixes are ignored — which is why an
*optional* query goes in the row as `?frame=<token>`, never `[?frame=…]`
(the bracket would turn the segment into a wildcard).

Adding a route is therefore six edits in one commit — `RegisterAPI` (or
`Handler`), an `openapi.go` row, a row in its `docs/protocol/<topic>.md`
page, a row in `internal/server/deployclass.go` (its class for a
non-primary tile deployment's credentials, docs/protocol/deployments.md),
one in `partitionclass.go` (a person's partition's) and one in
`sealedclass.go` (what a sealed component's path gets on it, Sealed
components above) — and `make test` says which one you forgot.

## Pins (`hack/check-pins.sh`)

Offline (`make pins-offline`, part of `make check`):

- `web/vendor/` matches `hack/vendor.sha256` and every file is listed,
  `fonts/` included (the self-hosted fonts and their OFL texts, D184).
  `hack/vendor.sh` fetches the pinned builds and rewrites the list; to bump
  a dependency edit the version there, run it, commit both. Never edit a
  vendored file by hand — the checksum exists so a hand edit cannot reach a
  release unnoticed. CodeMirror 6 (`cm/`, D286) is no bundle: each
  package's own ESM file, its bare import specifiers rewritten to
  `/vendor/cm/` URLs by the script, which fails when an import of any file
  is still bare or names a file it didn't vendor (`hack/vendor.sh cm`
  refreshes that set alone); `TestVendorCodeMirror` (internal/server) holds
  the same against what /vendor/ serves. A package that grows a new
  dependency is added to the script's list; a file dropped from it stays
  (its URL is shipped). The emoji picker's list (`emoji-data.js`) is made
  there too, by `hack/gen-emoji-data.mjs` from Unicode's emoji-test.txt and
  CLDR's English annotations at the versions pinned in the script
  (`hack/vendor.sh emoji` does that and the emoji's font, `openmoji-black.woff2`,
  which `hack/emoji-font.py` cuts from OpenMoji's to the list, in a Python venv
  thrown away after; the same input gives the same bytes): the emoji version is one the
  systems in use can draw, not the newest.
- Go versions agree: `go.mod`, `go.work`, the relay's and the test modules'
  `go.mod`, `deploy/install.sh` (`XBIN_GO_VERSION` and `GO_MIN`), the base image
  (`docker/rootfs.Dockerfile` `GO_VERSION`, which most servers build tiles with)
  and `docs/elements.md` say the same; CI installs go.mod's (`go-version-file`:
  gofmt output and vet differ across versions); the base image's satisfies every
  shipped `go` directive (sdk, builtin tiles' `go.mod.tile`, examples), because
  terminals build tiles with it; gocryptfs's builder image has none older than
  go.mod's. (`hack/check-pins.test.mjs` forgets each of them once.)
- The alpine pins in `hack/build-*.sh` and `deploy/install.sh` agree.
- gocryptfs's build inputs (it holds the keys of people's homes, D254):
  `hack/build-gocryptfs.sh` pins gocryptfs and go-fuse each by Go module
  hash and by commit (a failure when either pin is gone), and its builder
  image by digest — a **warning** while `BUILDER_DIGEST` there is empty,
  and `make helpers-publish` refuses to build a gocryptfs for publishing
  until it is filled in (the lookup is in the script). Both builds — in
  the image, and `GOCRYPTFS_LOCAL=1` with this machine's go — run the same
  inner script, which checks the module's hash and the commit the proxy
  reports against the pins before it patches and compiles.

Online (`make pins`, run by every release): EOL dates of the pinned Alpine
and Ubuntu releases against endoflife.date, a warning when go.dev has a newer
stable Go than the pins (below) or there is a newer Traefik than the public
HTTPS tile's, and a HEAD request for every
tarball a build or a tile setup script downloads (Alpine APKINDEX, the Go
toolchains, the traefik release the builtin tile fetches, whose own list of
SHA-256 sums must have the tile's, and the VM
sandboxes' Firecracker release, guest kernel tarball and the Firecracker
guest config it builds on).

VM sandbox pieces (D89) carry their own pins: `hack/fetch-firecracker.sh`
(version + per-arch sha256 of the upstream static release),
`hack/build-vmkernel.sh` (kernel version + sha256 from kernel.org's signed
sums, Firecracker's CI config by tag + sha256; `hack/vmkernel/xbin.config`
is merged on top and every line must survive `olddefconfig`), and
`hack/build-mkfs-erofs.sh` (erofs-utils tag, alpine pin), and for emulated
VMs (D90) `hack/build-qemu.sh` (QEMU version + tarball sha256; the device
set is in the script) and `hack/build-vhost-vsock.sh` (crate version,
`--locked`). Bump Firecracker and the config tag together — `make pins` warns
when they differ. CI gets them with `make helpers` (next section) and the
Firecracker fetch, turns on KVM for the runner, and boots the VM
integration tests on a small exported ubuntu image twice: on KVM, then with
`XBIN_VM_ACCEL=emulate`.

### Moving to another traefik

The public HTTPS tile (`builtin-tiles/traefik`) ends TLS for everybody who
visits a published tile, and its Traefik is as old as the pin in its setup.
`make pins` warns when a newer one is out.

1. **Read** Traefik's migration notes (`docs/content/migrate/v3.md` at the new
   tag) for what the tile uses: the file provider, two entry points, `Host`
   rules, one service, the redirect, `tlsChallenge` and its `acme.json`.
2. **The pin**: `V` and both sums in the `setup` of `xbin.json`, from the
   release's `traefik_v<V>_checksums.txt`, `traefikWanted` in `backend/main.go`,
   and the tile's version with a line in its changelog. `make pins` compares the
   sums with the release's.
3. **Try it** against the version before, with an ACME server of your own
   (pebble): the `acme.json` of the old one is taken over without a new order,
   renewed, and read by the old one again; the same requests get the same
   answers; WebSockets, event streams and an upload of some hundred MB pass;
   the new backend runs with the old one, too (a wrong sum in the setup, then a
   restart of xbind: the sites stay up, `setupFallback`);
   `openssl s_client -groups` gets X25519MLKEM768, and X25519 for an old client.
4. **Changelog**: the new version reaches a workspace only when somebody updates
   the tile there. If they should, say so in a migration note.

### Moving to another Go

Everything of ours is built with the newest stable Go; `make pins` warns when
go.dev has a newer one than the pins. The change, in this order:

1. **Read** its release notes and `doc/godebug.md` in its tree. A setting that
   was removed ends the build of a tile that sets it (`//go:debug`), and a
   module can use something that is gone. A `go` line decides about defaults, and
   the go.work of a tile's build says 1.24 at least.
2. **The pins, in one commit**: `go.mod`, `go.work`, `relay/go.mod`,
   `test/torn/go.mod`, `test/reusefs/go.mod`; `GO_VERSION` and `GO_MIN` in
   `deploy/install.sh`; `GO_VERSION` in `docker/rootfs.Dockerfile` (a new base
   image, and what most servers build tiles with); `BUILDER_IMAGE` and
   `BUILDER_DIGEST` in `hack/build-gocryptfs.sh`, both from one lookup (the
   helper set has another key then: publish it); the version in
   `docs/elements.md`. `make pins-offline` names what was forgotten, and
   gocryptfs's build a digest that isn't the image's. CI takes go.mod's. The
   `go` lines of the sdk, the examples, the builtin tiles and the templates stay:
   they are a promise ([compat.md](/docs/compat.md)). Where a package of the
   library is gone, `libraryParts` (`sharedcache.go`) can't name it any more:
   `TestLibraryParts` says so.
3. **`make fmt`**, and what `make vet` finds. Run `hack/dev-setup.sh` again on each
   machine: its `.dev.mk` may name the gofmt of the version before.
4. **Check**: `make check`, `make tile-check`, the same on the oldest Go that the
   tiles promise (`GOTOOLCHAIN=go1.26.0 hack/tile-check.sh`), the integration
   suites `runner`, `test` and `isolated`, `GOCRYPTFS_LOCAL=1 make gocryptfs`.
5. **For a new minor version, measure the first start after an upgrade**, where
   every tile is compiled anew: virtual servers with two processors and 2 GB, and
   with one and 1 GB, each with 20 small tiles and 5 with SQLite that the release
   before has built, upgraded with the new bundle, and all tiles asked at once
   when xbind is back. Each must answer, and the kernel must have ended nothing
   (`dmesg`). On 2026-12-31, on a host that was busy with other things, the last one
   answered after 49 to 418 s with 2 GB (32 with the Go unchanged), and after 97 to
   306 s with 1 GB (17 to 30), where those with SQLite go on as they were. So on
   such a host compare with the release before side by side. Then restart xbind while
   the tiles are being built: it must be back in seconds, and go on where it was.
6. **Changelog**, and a migration note when a setting is gone or a module that
   people use doesn't build.

**With 1.27.6** (or whichever has the mend; go.dev/issue/83882 must be closed in
it): a Go program can stand still for a minute (go.dev/issue/81759, in 1.26.0
to 1.27.5), and two timers hold that to a second: `endLongStops` in
`internal/boot/threads.go`, and the one in gocryptfs's patches. Both go then.

## Prebuilt helpers (`make helpers`, D126)

xbind runs native helpers it doesn't compile: the **containerfs** group
(patched static `gocryptfs`, static `fuse-overlayfs`), the **vm** group
(the guest `vmlinux`, static `mkfs.erofs`, the TCG-only
`qemu-system-x86_64` with `qemu-bios-microvm.bin` + `qemu-pvh.bin`,
`vhost-device-vsock`; amd64 only) and the **iroh** group (`xbin-iroh`, the
app tunnel's sidecar, D204: static musl, amd64 and arm64, both
cross-compiled natively by cargo-zigbuild in a digest-pinned image —
`hack/build-xbin-iroh.sh`, `PLATFORM` picks the arch). Every one is built from source by its
`hack/build-*.sh` (docker, pinned, above) — that stays the source of
truth. The prebuilt sets are a verified cache of those builds, so CI and
developers don't compile a kernel and QEMU on every cold cache.

- **Key.** Each group's key (`hack/helpers-lib.sh`) is the first 12 hex of
  a sha256 over its build scripts (their pinned versions and checksums live
  inside them), its patches (`hack/gocryptfs-patches/`,
  `hack/gofuse-patches/`) or `hack/vmkernel/xbin.config` — for iroh, every
  file under `sidecar/xbin-iroh` but cargo's `target/` (the Makefile's
  `IROH_INPUTS` are the same) — and its file list. Any input change is a new
  key. `hack/fetch-helpers.sh --status` prints the keys.
- **Manifest.** `hack/helpers.sha256` (committed) pins every published
  set: `<group> <key> <arch> <file> <sha256>`, where `<file>` is
  `<arch>.tar.zst` (the bucket object) or a file inside it. Only
  `make helpers-publish` writes it.
- **Where they're served.** Any plain-HTTPS origin laid out as
  `<url>/<prefix><group>/<key>/<arch>.tar.zst`. `make helpers` reads only
  that URL and prefix — `HELPERS_URL_DEFAULT` / `HELPERS_PREFIX_DEFAULT` in
  `hack/helpers-lib.sh`, overridden by `XBIN_HELPERS_URL` /
  `XBIN_HELPERS_S3_PREFIX`; no credentials. **For now it's the website:**
  `https://xbin.dev/static/helpers` (static files, deployed with the site);
  an S3-compatible public bucket (`make helpers-publish`, `s3secret.env`)
  can replace it later by changing those two defaults. Helper binaries
  never go on GitHub (only release tags carry binaries there) and never
  into git (`make large-files`).
- **Publishing to the website** (maintainers): `hack/publish-helpers.sh
  --stage-only DIR` (build + pack from a clean tree), then
  `hack/helpers-static.sh DIR` (checks each staged tarball, copies it to
  the gitignored `website/static-helpers/`, merges the entries into
  `hack/helpers.sha256`), `make website` (→ `website/dist/static/helpers/`),
  deploy the site (the maintainers' playbook, in the project's
  infrastructure repository — kept apart from this one), then commit the manifest. Until the site serves a
  set, `make helpers` falls back to building it from source; `make pins`
  (online, and so a release) fails on a pinned set the URL doesn't serve —
  deploy first.

**Developers and users.** `make helpers` (or `make integration-deps`, which
adds Firecracker, xbind/bx/xbin-vmagent from the tree, and `.rootfs` when
missing) does, per group, for this arch (`PLATFORM`'s, else the host's):
`bin/.helpers-<group>` names the current key → nothing to do; the manifest
pins the current key → download, check the object's sha256 and every
file's (a mismatch is fatal and installs nothing), install; otherwise → build
from source with the group's scripts, saying why. The source build also
happens when a download fails (with a warning) and when a version override
the scripts read (`QEMU_VERSION`, `NATIVE=1`, …) is set. `HELPERS=vm`
narrows it to one group. To rebuild everything from source regardless:
`make helpers-build` (the Makefile's own `make gocryptfs fuse-overlayfs
vm-assets` targets still work too; `GOCRYPTFS_LOCAL=1 make gocryptfs`
builds gocryptfs with this machine's go instead of docker — the pinned
modules, each checked against the hash in `hack/build-gocryptfs.sh`, and
the same patches; a release's binary still comes from the docker build).
Either build runs the patches' own tests first and refuses a gocryptfs
that lacks one of xbin's five modes (`-xbin-single-tenant`,
`-xbin-fuse-fd`, `-xbin-stop-fd`, `-xbin-event-fd`, `-xbin-no-undo`:
`hack/gocryptfs-patches/`, applied in name order). A published key with no URL configured
fails with what to set.

**CI.** The test job runs `make helpers HELPERS=containerfs` before `make
check`, `make helpers HELPERS=iroh` in the integration shards (the
apptunnel-sidecar and apptunnel suites run the real `bin/xbin-iroh`) and `make helpers
HELPERS=vm` before the VM suite, each under an
`actions/cache` of `bin/` keyed on the manifest and every build input — a
repeat run neither downloads nor builds. A PR that changes a group's inputs
builds that group from source and carries a `::warning` annotation to
publish it; `make check`'s pins-offline says the same. Neither blocks: a
maintainer publishes, the manifest commit makes CI fetch again.

**Maintainers: publishing.** On a machine with docker and the publisher's
credentials, never in CI:

1. `cp s3secret.env.example s3secret.env` (gitignored), fill it in,
   `chmod 600`; `hack/check-s3.sh` proves it (signed put, anonymous public
   get, signed delete).
2. On a clean tree (the key must describe committed inputs):
   `make helpers-publish` [`HELPERS=vm`] — builds each group whose current
   key the manifest lacks, packs `<arch>.tar.zst`, uploads it with curl
   `--aws-sigv4` (credentials on curl's stdin, never a command line),
   downloads it back from the public URL to compare, and rewrites
   `hack/helpers.sha256`. An object already at that key is never
   overwritten (builds aren't byte-reproducible; a committed manifest may pin
   it): its entries are taken from it instead.
3. Commit `hack/helpers.sha256`.

**The iroh group** publishes the same way, per arch: `make helpers-publish
HELPERS=iroh` (or `hack/publish-helpers.sh --stage-only DIR iroh`, then
`hack/helpers-static.sh DIR` for the website) builds `xbin-iroh` for amd64
and, with `PLATFORM=linux/arm64`, arm64 — no emulation, the builder
cross-compiles — and pins both. Publish after every change under
`sidecar/xbin-iroh` (its key moves with any file there, the wire vectors
included): until then CI's integration shards build it from source (a
minute or two, plus the builder image). `make build` doesn't need a
published set: `bin/xbin-iroh` is a file target, built with docker when
missing or older than its inputs, then gzipped into the gitignored
`internal/apptunnel/sidecar/embedded/xbin-iroh.linux-<GOARCH>.gz` that
`-tags xbin_iroh` embeds; `make dev*` pass `XBIN_IROH=bin/xbin-iroh` when
it's there (they `go run` xbind without the embed).

`hack/publish-helpers.sh --stage-only DIR` builds and packs into a
bucket-shaped `DIR` without uploading; `--staged DIR` uploads that later.
It refuses when `s3secret.env`'s URL/prefix differ from the lib's defaults
(`make helpers` would look elsewhere), and notes while the defaults are
still empty.

**Releases** keep building every helper from source
(`deploy/publish-release.sh` → `make build`/`vm-assets`), so a bundle never
depends on the bucket. An unpublished key doesn't block a release — it only
means CI builds from source — and `make pins` (run by every release) warns
about it, and fails when a published set's object isn't served.

## gofmt scope

`make fmt-check` runs gofmt over `GOFMT_DIRS` (Makefile): the root `*.go`,
`cmd`, `internal`, `sdk`, `test`, `builtin-tiles`, `builtin-templates`,
`examples`. It is explicit so gofmt never walks `devws*/` or `.rootfs/`
(a whole distro of files). When Go sources appear in a new top-level tree,
add it there. `make fmt` rewrites in place.

## Build output that must not be committed

`bin/` (with `bin/sealed/`, the sealed components' backends), `dist/` (release bundles), the root `bx`, `website/dist/`, packed
helper sets (`*.tar.zst`), the iroh sidecar's `sidecar/xbin-iroh/target/`
and the gzip xbind embeds (`internal/apptunnel/sidecar/embedded/`), and
`*/backend/backend` / `*/_backend/_backend` build leftovers are ignored; `make large-files` (in `check` and the
pre-commit hook) fails on anything over 1 MiB or any native binary that gets
into the index anyway.
`git status` after a build should be clean; if it is not, the fix goes in
`.gitignore` (and in `assets_test.go` when the path is under an embedded
tree), not in a commit.
