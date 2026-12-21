# AGENTS.md — developing xbin itself

This file is for agents and humans hacking on the **xbin platform** in this
repo (daemon, CLI, SDK, core elements, builtin tiles, docs). For building
tiles *inside* a workspace, the reference is `workspace-template/AGENTS.md` —
the file every workspace ships to its own agents. Design docs live in
`ARCHITECTURE.md` and `plans/` (with `plans/DECISIONS.md` recording every
decision + rationale — the recent entries there, the older ones in the
archives it indexes, `plans/decisions/D<first>-D<last>.md`; **check it
before re-litigating a choice**).

## Layout

| Path | What |
|---|---|
| `cmd/xbind`, `cmd/bx` | daemon, CLI |
| `internal/{server,registry,watch,term,runner,proxy,broker,sandbox,auth,vault,resenc,events,deps,jsonc,util,…}` | the platform |
| `sdk/` | Go SDK — **own module, zero dependencies, forever** (components inherit it) |
| `web/` | core elements (bx-frame, bx-terminal, bx-grants, bx-bindings, bx-multiselect, xbin-client, theme.css), served at `/vendor/` |
| `workspace-template/` | the scaffold `xbind init` stamps out — incl. the shell, admin/manager tiles, welcome tile, and the workspace `AGENTS.md` |
| `builtin-tiles/`, `builtin-templates/` | optional importable tiles / blueprints |
| `docs/` | builder docs, **embedded into xbind**, served at `/docs/` |
| `examples/` | doubles as integration fixtures and docs — keep them working |
| `native/` | the mobile app (iOS first) — design in `plans/native.md`, dev loop (Linux + CI, no Mac) in `native/AGENTS.md`; `web/xb-native.js` + `web/xb/` are its tile runtime and reference renderer |
| `relay/` | the push relay (`xbin-relay`) — **own module, stdlib only** (go.work); holds the APNs key, sees no content (D94, `relay/README.md`) |

## Dev flow

```sh
make dev            # xbind from source against ./devws — isolated, auth ON
                    # (login admin/admin), dev vault key, web/ + docs/ served
                    # FROM DISK: frontend and doc edits are live, Go changes
                    # need a restart
make dev-noauth     # frictionless: every request is admin (plaintext vault)
make test           # unit tests — fast, no network
hack/dev-setup.sh   # this machine vs what the checks need: reports each gap
                    # and the tests it costs, then fixes them (one sudo for the
                    # system steps) and writes .dev.mk for make (--check: report)
make integration-deps  # what integration needs: the native helpers (prebuilt,
                    # verified — `make helpers`; from source when their inputs
                    # changed or with `make helpers-build`), Firecracker,
                    # bin/{xbind,bx,xbin-vmagent} from the tree, and .rootfs
                    # when missing (docker, several GB, once)
make integration    # end-to-end; compiles real Go backends (network on first
                    # run for module downloads). Includes the container-store
                    # fs suites (test/containerfs/): those need bin/gocryptfs
                    # (`make helpers`) + unprivileged userns, and skip with
                    # instructions when missing. Its suites (hack/
                    # integration.jsonc) run as shards, all at once, each
                    # into a log; SHARD=i/N runs one as a CI job does
make check          # the definition of done: the guards (fmt-check vet
                    # js-check shellcheck pins-offline large-files …, alone:
                    # `make guards`) and test, all at once, sized to the
                    # machine (seconds on a big one; CHANGED=<rev> narrows
                    # gofmt/vet/shellcheck to a change) — CI runs the same
                    # split over parallel jobs, with integration's shards
make prepush        # before a push: the whole set (check, oldest Go,
                    # tile-check, integration, harness, two-core pass,
                    # native, agent page, icon module, the release's
                    # gates) as a graph, ~15 min on a big machine
make hooks          # once per clone: fmt-check + js-check run pre-commit
make agent-ui-check # the builtin templates' browser scripts (builtin-templates/
                    # agent/test/*.mjs and every other template's test/, as
                    # coding-sandbox/web: the real page in Chromium, a stubbed
                    # backend), all ~50 at once in 30 s; needs Playwright
                    # (PLAYWRIGHT_DIR, hack/dev-setup.sh). Not in `check`;
                    # CI runs it. Run it when the template's page or what it
                    # loads from web/ changed
make sidecar-check  # the app tunnel's iroh sidecar (Rust, sidecar/xbin-iroh,
                    # D204): cargo fmt, clippy, test in its pinned builder
                    # image (docker); `make build` embeds the binary in xbind
make vulncheck      # the release's vulnerability gate (network): govulncheck
                    # over the Go a release builds from this checkout —
                    # xbind's programs (linux/amd64 and arm64), the relay,
                    # the sdk, each builtin tile's and template's backend
                    # read-only against its go.mod.tile, as xbind builds it —
                    # failing on a known vulnerability their code reaches
                    # that hack/vulncheck-allow.txt doesn't list with why.
                    # Standard-library findings gate xbind's programs and the
                    # relay, judged on the release of the go running it (run
                    # it with the go that builds the release; a devel go
                    # fails it). Not scanned: prebuilt helpers (gocryptfs)
                    # and the rootfs's tools (gopls, dlv). VULNCHECK=<target…>
                    # narrows it. Not in `check`; `make release` runs it
make release TAG=vX.Y.Z   # the whole release (docs/maintenance.md → Releasing):
                    # make check, make vulncheck, tag, push, build, publish
./hack/vendor.sh    # refresh pinned frontend deps (lit, xterm, marked) + hack/vendor.sha256
```

- `devws/` is throwaway state; never ship anything that lives there. `make
  dev` serves the scaffold (shell, admin tile, …) from `workspace-template/`
  via `--dev-overlay`, so edit the source and reload — never copy files into
  `devws/` (docs/maintenance.md → "the dev overlay").
- Build output is ignored (`bin/`, `dist/`, `/bx`, `*/backend/backend`);
  `git status` after a build must be clean. The five embedded trees (`web/`,
  `docs/`, `workspace-template/`, `builtin-tiles/`, `builtin-templates/`)
  ship inside every xbind and are guarded by `assets_test.go`: no binaries,
  nothing over 512 KB outside `web/vendor/`, no nested repos, and **no
  `plans/` pointers** — inside those trees cite the served docs and decision
  IDs (`docs/maintenance.md` → "Embedded assets").
- Frontend has no unit-test runner: `make js-check` parses every shipped
  `.js` and inline `<script type="module">` block (part of `make check`);
  behaviour is verified by clicking through in `make dev` or the harness
  below. Say so honestly in the commit if you couldn't drive the UI.
  To *look* without a browser session — and to run the browser regression
  passes — `hack/ui-harness/run.sh` seeds a throwaway workspace (orgs,
  network sets, users, org tiles in every binding state) and runs the
  Playwright passes in `shots.js`: screenshots + `<select>` dumps, plus
  asserting passes (windows, reload focus, net pickers, permission sets,
  open-links, context copy) that fail the run. `--shots <pass>` runs one;
  `run.sh --all` runs every pass in parallel, each on the instance it
  declares in `needs.js` (hack/ui-harness/README.md).
  Passes drive `testApi()` on bx-shell / bx-frame / bx-admin, never private
  members (`make js-check` enforces it); rules in `docs/maintenance.md` →
  "UI harness". It found real bugs on its first run — use it for UI work.
- Builtin tile backends aren't part of the workspace build: `make tile-check`
  vets and tests each one (and the agent template's) against its own
  `go.mod.tile` in a scratch copy, the way a workspace builds it (CI runs
  it; `hack/tile-check.sh traefik` for one). Each package's tests run as
  shards of one test binary, one per CPU from four CPUs, every test once
  (the agent template's in seconds on a big machine, about 100 s on 4 CPUs;
  `TILE_TEST_FLAGS="-run …"` narrows, `TILE_TEST_SHARDS=1` is one process;
  docs/maintenance.md → "Builtin tiles and templates").
  Never copy `go.mod.tile` to `go.mod` in place.
- The agent template's page has browser scripts of its own,
  `builtin-templates/agent/test/*.mjs`, and so does any other template with a
  `test/` (coding-sandbox's `test/web.mjs`): `make agent-ui-check` runs them all
  (`AGENT_UI="attach coding-sandbox/web"` for some) and fails on a script that fails, skips,
  ends without `all … checks passed` or runs past its timeout. Don't run
  them with a bare `node test/x.mjs` in this checkout: without Playwright
  beside them they print SKIP and exit 0. Writing one:
  `docs/maintenance.md` → "Builtin tiles and templates".
- The short loop, while you iterate (then one `make check` at the end):
  - one Go package: `make test PKGS=./internal/broker/ [RUN=TestX]
    [TESTFLAGS='-count=20 -race']` — its tests as `make check` runs them
    (parts, cheap KDF, seconds where a plain `go test` of the broker takes
    minutes); a pattern that names nothing fails. Not the same as plain
    `go test`: the production Argon2 tests of `internal/users` and
    `internal/vault` only build without the tag — `go test
    ./internal/users/ ./internal/vault/` after touching them (CI's unit
    shards run them too);
  - one builtin tile or template backend: `TILE_TEST_FLAGS='-run TestX'
    hack/tile-check.sh agent` (not in `make check`);
  - one page: its harness pass, `hack/ui-harness/run.sh --all <pass>` (or
    `--changed origin/master`), a `node --test hack/<file>.test.mjs`, and
    `make agent-ui-check AGENT_UI=<script>` for the agent template's page.
- Done with a change: `make check` (every guard and the unit tests at
  once; its last line is `>> make check: green`) — and
  `make integration` when you touched the runner/sandbox/broker path. The
  guards and what each protects: `docs/maintenance.md`. `make check` (and
  the short loops above) stays the loop; `make prepush` below is for before
  a push, never between edits.
- Before a push: `make prepush` (`hack/prepush.sh`) — make check,
  tile-check and the unit tests on the oldest Go too, integration, the UI
  harness, the two-core pass, the native client's Linux checks, the agent
  template's page, the icon module and the release's vulnerability and
  licence gates, as a graph: about a quarter of an hour on a big machine (an
  hour one after another), every core busy (on a shared machine, one such
  run at a time). It refuses a tree
  with changes (commit first), prints a line per step and a table at the
  end, and keeps a log per step. A step that failed: find why, fix it, then
  `make prepush PREPUSH_FLAGS='--failed <its results.txt>'` runs again what
  failed — never a rerun to see it pass (docs/maintenance.md → "Before a
  push").
- `make test` is green on a machine with no user namespaces (or ones that
  give no capabilities, as under Ubuntu's AppArmor restriction), no sub-uids,
  FUSE, delegated cgroup or KVM — inside a tile sandbox, a container: the
  tests that need one skip, naming what is missing (`go test -v` shows it),
  and none reads the machine's size (the caps that derive from it run on a
  fixed machine) or your `~/.gitconfig` (a package whose tests run git calls
  `test/gitenv`). `hack/dev-setup.sh --check` lists what this machine lacks
  and the tests that costs; most of it is `make integration`'s.

## Hard rules

- **No JS build step, ever.** Plain ES modules + import maps; vendored
  single-file deps in `web/vendor/`. TS syntax is banned in `web/`.
- **One sanctioned HTML transform** (`internal/server/static.go`). No other
  rewriting.
- `sdk/` stays zero-dependency.
- Grants/identity keep `plans/auth.md` semantics: xbind strips inbound
  `X-XBin-*`, default-deny for element principals, owner is admin.
- **Nothing runs with xbind's privileges on data a sandbox can write**
  (D78). Tile directories and homes are written from inside sandboxes —
  terminals, coding agents — and tools read content as configuration: a
  repo's `.git/config` names commands (`core.fsmonitor`, filters,
  `diff.external`), `go build` runs git for VCS stamping, `go.mod` steers
  downloads. So a host-side `git log` on a tile is code execution as xbind
  for whoever last wrote that tile. Every tool on workspace data runs through
  `internal/confine` — `confine.Git` / `GitRead` / `Run`: a throwaway sandbox
  with only the paths it needs, no capabilities, no network unless asked.
  A direct `exec.Command` in daemon code needs `// exec-ok: <why>` on the
  call — legitimate only when isolation is off (no sandbox exists; tiles
  already run as xbind) or the input is xbind's alone (`data/`, `.xbin/`,
  host inventory); `TestNoDirectExec` (internal/confine) fails otherwise.
  With isolation on, a sandbox that will not start is an error: never fall
  back to running on the host (a terminal once did — a non-admin got a
  host shell).
- Pseudo-terminals are opened through `internal/pty`, never with
  `github.com/creack/pty` directly (`TestOnlyThisPackageOpensTerminals`):
  the library can open another session's terminal (D257). The rule under
  it: a pointer goes to the kernel as a `uintptr` only in the argument list
  of `unix.Syscall*` itself — never through a Go function in between.
- Never hardcode an install path in tiles OR persist one into workspace
  state — paths change under rename/clone.
- **Never break an existing workspace.** `docs/compat.md` is the contract
  and every change to shipped files, routes, manifests, `bx`, the SDK or
  boot-time migrations is checked against it: API additive-only, shipped
  URLs frozen, scaffold layouts additive (entry files keep their names, new
  siblings imported relatively, no bare import-map specifiers), theme
  fallbacks kept, CLI a superset, migrations idempotent with a fixture test.
  A silent path that must become an error warns for one release first —
  except a security hole: that closes now, with a changelog entry.

## Docs discipline — docs are the contract

`docs/` is what `bx`, the SDKs, workspace agents, and every tile builder
program against; drift there becomes other people's 404s. **Update docs in
the same commit as the change**, per this table:

| You changed | Update |
|---|---|
| HTTP/WS surface (any `/api/xbin/*`, `/ws/*`) | its topic page `docs/protocol/<topic>.md` (`docs/protocol.md` is the entry: the shared conventions and the index of the topic pages — a new area gets a new page and a row in its Topics table) **and** `internal/server/openapi.go` — `make test` fails on drift (`internal/apicheck`; rules in `docs/maintenance.md`) |
| builder-visible behavior | the relevant `docs/*.md`, `workspace-template/AGENTS.md`, and the welcome tile notes (`workspace-template/apps/welcome/notes.js`) if it teaches that area |
| a design decision | `plans/<area>.md` + an entry at the end of `plans/DECISIONS.md` (never in an archive under `plans/decisions/`; when the log passes about 450 KB, move its oldest whole entries into a new archive, as its index says) |
| a guard, budget or check | `docs/maintenance.md` (what it protects, how to satisfy it) |
| the upgrade contract | `docs/compat.md` — and a changelog line when a rule gains a warned transition |
| `bx` | `docs/bx.md` + the usage strings in `cmd/bx` |
| **anything builder-visible** | **a `docs/changelog.md` entry (see below)** |
| **a breaking change** | **also `docs/changes/YYYY-MM-DD-<slug>.md`, linked from the changelog** |

When you change a *contract*, grep for **every place it is stated** — docs,
examples, error messages, comments — and fix them all. Cautionary tale: the
instance-path contract was correct in `plans/` and in code, but one
misleading example literal (`"/api/path/prefix"`) repeated across
`protocol.md`, `elements.md`, the workspace `AGENTS.md` *and the endpoint's
own 400 message* taught two independent teams the wrong contract
(`docs/changes/2026-07-06-instance-paths.md`). The API's error strings are
documentation too.

## The changelog (`docs/changelog.md`)

Every **builder-visible** change lands a changelog entry in the same commit:
new/changed endpoints or env vars, manifest fields, SDK/`xbin.*` API, core
element behavior, builtin tile capabilities, wire/on-disk formats. Internal
refactors don't.

- Newest first, grouped by date under `## YYYY-MM-DD`, one `- area: what
  changed` line each — written for a tile builder, not for us.
- Entries go at the **top of `docs/changelog.md`**, which holds the recent
  weeks only. Older months live, unchanged, in `docs/changelog/<YYYY-MM>.md`
  (listed under "Older entries" at its end): every embedded file is capped
  at 512 KB, so when the changelog passes about 200 KB, move its oldest
  whole months there — cut from the old end, never reword
  (`docs/maintenance.md` → "Embedded assets").
- A change is **BREAKING** when existing tiles/providers must change code or
  config, or a wire/persisted format changes incompatibly. Mark the entry
  `**BREAKING**`, and add a migration note at
  `docs/changes/YYYY-MM-DD-<slug>.md` with exactly these sections:
  **What changed · Who's affected · How to migrate · Why**. Link it from the
  entry.
- These files are embedded and served at `/docs/changelog.md`,
  `/docs/changelog/…` and `/docs/changes/…` — workspace agents are told (in the workspace
  `AGENTS.md`) to check the changelog after an xbind upgrade, so this is the
  channel by which every workspace learns what moved. Keep it true.

## Commit style

Small commits, imperative subject with an area prefix (`interfaces:`,
`shell:`, `term:`, `vault:`, `install:`, `docs:` — see `git log`). The body
explains *why* and names the failure mode fixed, not just the diff. Report
verification honestly (what was tested, what wasn't).
