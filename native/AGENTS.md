# AGENTS.md — working on the native client

The design is **plans/native.md** (with plans/tile-asset-auth.md and
plans/agent-template-native.md). Read it first; decisions are recorded in
plans/DECISIONS.md once taken. This file is the **dev loop**: how to build,
test and see native work on a Linux box with no Mac, and how to use CI as the
only Apple toolchain.

## The situation

- **No Mac, no Xcode, no simulator locally.** The Apple toolchain is GitHub
  Actions (the hosted `xcode-27` runner) and, once it exists, the owner's
  **Mac mini**: the same CI on it is one repository variable away, and
  `native/ios/scripts/mac-remote.sh` drives it over ssh ("Mac mini" below).
  Nothing here may depend on the Mac being there.
- **Fast local loops exist** for everything that isn't SwiftUI/UIKit: Go
  (xbind), JavaScript (the runtime, the Lit reference renderer), Swift 6 on
  Linux (Foundation only), headless chromium for screenshots.
- **Each CI round trip takes 10–20 minutes** (push to green). Batch changes;
  never push to "see if it compiles" what could have been checked locally.

## Layout (as it lands)

```
native/
  AGENTS.md, README.md
  fixtures/<name>/          the contract every renderer is tested against
    native.js               tile code under test
    data.json               scripted xbin stub: responses, SSE frames, bus events, now/locale/tz
    expected.json           the rendered tree {"v":1,"root":…}
  spec/                     the wire contracts: tree.md (the runtime bridge), vocab.json (exported
                            from web/xb/vocab.js), device-login.md, push.md (+ push-vectors.json)
  ios/
    project.yml             XcodeGen spec — the .xcodeproj is generated, never committed
    Packages/XbinCore/      Foundation only, tests on Linux: JSON, tree + patches, the runtime bridge,
                            deep links, device login, and Client/ (the app's workspace logic)
    Packages/XbinTerm/      Foundation only, tests on Linux: /ws/term codec + session, the predictive
                            echo port, the keyboard model
    Packages/XbinAgent/     Foundation only, tests on Linux: ACP agent sessions (models, transcript
                            reducer, feed, HTTP client), held to the web's output
    Packages/XbinRenderer/  XbinRendererModel (tests on Linux) + the SwiftUI views, one per primitive,
                            a #Preview per fixture; Tests/XbinRendererTests = the snapshot tests (CI)
    App/                    the app target: Model/ (workspaces, sessions, transport, device keys),
                            Shell/ (root, switcher, navigator, add-workspace, inbox, settings; Agent*.swift:
                            the workspace agent's chrome, D233), Tiles/ (scheme handler, web tiles, native
                            tiles, AgentTile: the workspace agent's native view), Terminal/, Agent/, Push/
    Shared/                 compiled into the app AND the notification extension (push crypto, Keychain)
    NotificationService/    the Notification Service Extension (decrypts pushes)
    Widgets/                the widget extension: the agent turn's Live Activity (Shared/: also in the app)
    Support/                Info.plists and entitlements; review-notes.md (the App Review Notes draft)
    SnapshotHost/           the empty app the hosted snapshot tests run in (CI only, see §4)
    UITests/                XbinUITests: the app end to end on a simulator against a real xbind
    scripts/                CI: pick-sim.sh, ci-*.sh (what ios.yml runs), ci-local-check.sh and the
                            dry tests; the Mac: mac-setup.sh, mac-remote.sh, mac-cleanup.sh,
                            release-build.sh (the release user's signed build; unused yet),
                            e2e-xbind.sh (the UI tests' xbind, on this box), footage.sh (screen
                            recordings for the promo video and the website), licences.sh (the
                            open-source licences list)
  tools/                    fixture runner (fixture.mjs), shots.mjs + gallery/ (reference screenshots),
                            swiftui-stubcheck/, term-stubcheck/ (App/Terminal against stubs),
                            uitest-stubcheck/ (the UI tests vs XCUITest stubs),
                            app-stubcheck/ (Model, Shell, hatches, Agent against stubs),
                            widget-stubcheck/ (the widget extension and Live Activities),
                            app-check/ (the app's UIKit-free sources on Linux),
                            term-live/, hatches-live/, events-live.mjs, agent-parity.mjs,
                            bridge-check.mjs, runtime-check.mjs, markdown-parity.mjs
web/xb-native.js            the runtime's template layer, served at /vendor/ (frozen once shipped)
web/xb/                     the runtime's modules (rt-*.js, vocab.js) and the Lit reference renderer
                            (render*.js, preview-host.js — previews and tests only)
relay/                      the push relay (Go, stdlib only, its own module)
.github/workflows/ios.yml   the Apple CI (ci.yml's `native` job: the Linux half, below)
```

## The loop, fastest first

### 1. Go — xbind additions (seconds)

Routes, the runtime document, device auth, notify, the relay: ordinary repo
work (`make test`, `make check`; AGENTS.md at the root has the rules — docs in
the same change, additive APIs, D78 confinement). With a read-only module
cache, set only `GOMODCACHE` for `make check`. `GOFLAGS=-mod=mod` fails
`make vet` under the repo's go.work ("-mod may only be set to readonly or
vendor when in workspace mode"); it is for single-module builds only.

### 2. JavaScript — runtime and reference renderer (seconds)

- `xb-native.js` and the Lit renderer are plain ES modules: **no build step,
  no TypeScript** (root AGENTS.md hard rules). `make js-check` covers syntax.
- The fixture runner (`node native/tools/fixture.mjs`, `make native-check`)
  renders `native/fixtures/<name>/native.js` against its `data.json` in node
  (xb-native's JSON target), plays its interactions and diffs with
  `expected.json`; a full check also demands that the fixtures exercise the
  whole vocabulary. `--update <name>` rewrites one and prints what changed.
  Updating a fixture is a reviewed diff of `expected.json`, never a blind
  regenerate. Format and how to add one: native/fixtures/README.md.
- The JSON target is `hack/xbn/node.mjs`: `runNative({entry, data, steps})`
  (or `node hack/xbn/node.mjs native.js [data.json] [steps.json]`) runs a
  `native.js` in a worker with `/vendor/` resolved from `web/`, a scripted
  `xbin` stub and a virtual clock, and returns the tree and every message.
  The wire contract is `native/spec/tree.md`; the vocabulary
  `native/spec/vocab.json` (from `web/xb/vocab.js`). `make js-test` runs
  `hack/xb-native*.test.mjs`, including the plans/native.md §18 trees.
  For a real tile's tests, `data.setup` swaps in the tile's own fake backend
  (a module), steps may name nodes by what they are (`{tap: {t: 'button',
  p: {label: 'Retry'}, in: {t: 'composer'}}}`) and `{snapshot: name}` keeps
  the tree mid-run — see `hack/agent-template-native.test.mjs`.
- Screenshots of the reference renderer (`web/xb/render.js`, `<xb-view>`):
  `PLAYWRIGHT_DIR=~/lcad-wasm node native/tools/shots.mjs --out <dir>` draws
  every `native/fixtures/*/expected.json` (or, with none, the design's §18
  trees) at **390×844**, light **and** dark, default and large text
  (`--trees native/tools/gallery` adds trees that exercise every primitive;
  `--full` grows the view to its content; `--sheet` makes a contact sheet).
  **Look at the PNGs** (the Read tool shows images) and fix what's wrong
  before moving on. `node --test hack/xb-render.test.mjs` checks that every
  visible node is drawn and drives a runtime through the preview host.

### 3. Swift 6 on Linux — the packages (tens of seconds)

```sh
export PATH="$HOME/.local/share/swiftly/bin:$PATH"   # swiftly-installed Swift 6.4
make swift-test                                      # all four packages (skips without swift)
cd native/ios/Packages/XbinCore && swift test        # or one of them
make swift-stubcheck                                 # the SwiftUI/UIKit code against SDK stubs (every *-stubcheck)
```

Everything that doesn't draw lives in four SwiftPM packages that build and
test here. **XbinCore**: the JSON value type, tree decoding, patch
application, the runtime bridge (native/spec/tree.md), deep links, the
workspace records, device-login messages (native/spec/device-login.md), the
fixture codec, and `Client/` — the app's workspace logic (sessions and
re-sign, enrollment, the catalog, the scheme handler's rules, the tile
bridge, native tile fallback, push, markdown). Rules for all of them:

- **Foundation only.** No SwiftUI, UIKit, Combine, OSLog — and no
  `#if canImport(SwiftUI)` escape hatches. Transports are injected (a protocol
  for "send/receive frames"), so Core never needs URLSession (which lives in
  FoundationNetworking on Linux).
- JSON booleans stay distinct from numbers (don't round-trip through
  `NSNumber`); key order doesn't matter, key presence does.
- Anything testable here is tested here — CI time is for what only Xcode can do.
- **Stacks are small on Apple platforms.** Swift Testing runs tests on the
  cooperative pool, whose threads get 512 KiB stacks there and 8 MiB on
  Linux: a recursive JSON parser passed here and crashed CI's run with
  SIGBUS (fixed in 3facd67). `make swift-test` therefore runs the tests
  under `ulimit -s 512` (glibc sizes new threads from it; the old parser
  fails that way here too). By hand: `swift build --build-tests && (ulimit
  -s 512; swift test --skip-build)`. Code that recurses on tile-supplied
  input keeps an explicit stack instead.

**XbinTerm**, the terminal's half, is its own package under the same rules,
`Packages/XbinTerm` (`swift test` there; its README says how the app glues
SwiftTerm to it): the `/ws/term` codec and session state machine, the
predictive echo port and the keyboard model. The port's conformance is every
case of `hack/term-predict.test.mjs` plus a differential trace of the JS
engine: a change to `web/term-predict.js` runs `node
hack/term-predict-trace.mjs` and ports the change in the same commit (`make
js-test` fails until the trace matches). `native/tools/term-live` checks a
session against a running xbind.

**XbinAgent** is the native model of ACP agent sessions (the Agent tab):
Codable models of every agent route and event, the transcript reducer
(bx-agent.js's `_blocks()` made incremental), the D77 permission and
headline rules, diffs, and `AgentSessionFeed` (replay, follow, catch-up).
It is held to the web's own output: `node native/tools/agent-parity.mjs`
runs the web's modules over a corpus and the captured sessions
(`Tests/XbinAgentTests/Fixtures`, written by the gated Go test
`internal/term/agent_capture_test.go` driving `hack/fakeacp`) and
`ParityTests` requires the Swift port to match exactly — regenerate both
together (the package README says how). xbin's own slash commands are held
the same way (`CommandsParityTests`, `AgentTabParityTests`: the web's
web/chat/commands.js and web/agent-commands.js over a corpus), and
`hack/agent-parity.test.mjs` in `make js-test` fails while the committed
js-parity.json isn't what the generator writes today.

**XbinRenderer** follows the same split: it keeps everything that doesn't
draw in its `XbinRendererModel` target (the tree as observable nodes,
controlled props, the vocabulary tables, markdown/chart/question/chat view
models — `swift test` there, held to `vocab.json`, the fixtures and the Lit
renderer's output); its SwiftUI target is empty off Apple platforms. After changing a view, run
`native/tools/swiftui-stubcheck/run.sh` (and `--sendable-bindings`): it
type-checks the views against stubs of the SDK — our mistakes, not SDK drift.
The Live Activity code (`Widgets/`, `App/Push/`) has its own:
`native/tools/widget-stubcheck/run.sh` (strict ActivityKit/WidgetKit stubs —
`Activity` is not Sendable there — plus shims of the app types it touches);
its model is XbinAgent's `LiveActivity.swift`, tested with the package.

### 3b. The app's own code on Linux (a minute)

The app target is SwiftUI/UIKit/WebKit and only compiles on CI, so its
decisions live in the packages (XbinCore `Client/`: sessions and re-sign,
enrollment, the catalog, the scheme handler's rules, the tile bridge, native
tile fallback, push, markdown) and are tested there. What remains in the
app but needs no UIKit is checked by `native/tools/app-check`, which compiles
the very files (symlinks) against swift-crypto and SwiftTerm's headless
`Terminal`:

```sh
cd native/tools/app-check && swift test          # push vectors, device-login vector, SwiftTermScreen + predictor,
                                                 # the terminal's selection vs SwiftTerm's own copy, TerminalPrefs,
                                                 # the app tunnel's Noise layer (TunnelTests: the published IK/IKpsk2
                                                 # vectors, pairing, frames, rekey, close/truncation, the splice)
make app-check                                   # the same with 512 KiB stacks (ci.yml's native job runs it)
swift run app-live 127.0.0.1:9461 admin admin    # the workspace client against a running xbind (--dev: admin/admin)
PLAYWRIGHT_DIR=~/lcad-wasm node native/tools/bridge-check.mjs http://127.0.0.1:9461
                                                 # the tile bridge + xbin-client in headless Chromium
```

The rest of the app's Model and Shell (SwiftUI, windows, the events socket's
owners), a native tile's hatches and the Agent tab type-check together
against stubs of the SDK — `native/tools/app-stubcheck/run.sh` (and
`--sendable-bindings`), the app's counterpart of swiftui-stubcheck: run it
after touching `App/Model`, `App/Shell`, `App/Agent` or a hatch in
`App/Tiles` (its README lists what it covers and how the stubs layer).

`app-live` covers password sign-in, in-app enrollment, device login, one
re-sign for concurrent requests on a dead session, the app's `/ws/events`
socket (the device session as its bearer, via `native/tools/events-live.mjs`
since libcurl here has no WebSockets; `APPLIVE_WORKSPACE=<dir>` adds a file
change → the open tile's reload), the web ticket through its "Continue as"
page to a cookie session (or its fallback), minting a code that enrolls a
second device, a tile page by frame token, push
registration, the secret pushes are sealed with (and, with a relay that
spools, `APPLIVE_RELAY` and `APPLIVE_RELAY_SPOOL`, notifications opened with
it), the second sign-in key and device removal. Before touching an app file,
`swiftc -frontend -parse <file>` at least catches syntax errors here; for
`App/Terminal`, `native/tools/term-stubcheck/run.sh` (and `--sdk-27-1`)
type-checks the whole directory against stubs, as the renderer's stubcheck
does for XbinRenderer. `native/tools/hatches-live` (its header says how)
runs the hatches' non-UI halves — the frame-token upload, the tile pty
socket, prompt attachments — against a running xbind with its test tile.

### 4. Apple — GitHub Actions (minutes), or the Mac mini

The workflow is `.github/workflows/ios.yml`. It runs on a push to **any
branch but master** that touches `native/ios/**`, `native/fixtures/**`,
`native/spec/**` or the workflow itself, and by hand (`gh workflow run
ios.yml --ref <branch>`); a newer push to the same branch cancels the run
in progress. Three independent jobs — a broken app build still yields
snapshots:

| job | does | artifacts |
|---|---|---|
| `packages` | logs the toolchain (`xcodebuild -version`, `-showsdks`, simulator device types and runtimes); `swift test` in `Packages/XbinCore`, `XbinTerm`, `XbinAgent` — each if present, all run even when one fails (XbinRenderer's model tests run in `snapshots`) | — |
| `app` | xcodegen if missing (`ci-xcodegen.sh`) → `xcodegen generate` → `xcodebuild build -scheme Xbin` for a simulator, `CODE_SIGNING_ALLOWED=NO` → `build-for-testing -scheme XbinUITests` (compile only: there is no xbind to test against; "Mac mini" below runs them) | `xcresult-app` (`app-build.xcresult` + the full `app-build.log`, `uitests-build.*`) |
| `duo` | the iPhone Duo code (D200) against an iOS SDK that has it (27.1 or later): `ci-pick-xcode.sh --sdk-min 27.1 --beta` takes the runner's newest release Xcode once it has that SDK and until then the newest beta that does (the Mac mini's `Xcode-beta.app`), the packages' `swift test` on that toolchain, and the app built for `generic/platform=iOS` (no simulator: a beta Xcode's simulators need its own CoreSimulator, see "Mac mini"), which fails unless the Duo code is in it (D275) | `xcresult-duo` |
| `snapshots` | `xcodebuild test -scheme XbinRenderer` in `Packages/XbinRenderer` on a simulator: every fixture, light/dark × the default, xxxLarge (`large`, the reference's large text) and accessibility2 (`ax2`) Dynamic Type sizes; then the same tests hosted by an app (`ci-hosted-snapshots.sh`, below) | `snapshots` (the PNGs; the hosted ones under `hosted/`), `xcresult-snapshots` (`.xcresult` + log of both) |

Artifacts upload even when a step fails; each job's summary page has a
one-line result (toolchain, package table, PNG count, cache).

**Where it runs.** Every job's `runs-on` is `${{ fromJSON(vars.XBIN_IOS_RUNNER
|| '"xcode-27"') }}`: without the repository variable, GitHub's hosted
`xcode-27` runner; with `XBIN_IOS_RUNNER=["self-hosted","macOS","xbin-mini"]`,
the Mac mini ("Mac mini" below). Switching is one command either way:

```sh
gh variable set XBIN_IOS_RUNNER --body '["self-hosted","macOS","xbin-mini"]'   # the Mac mini
gh variable delete XBIN_IOS_RUNNER                                             # back to xcode-27
```

**Caches.** Each job's DerivedData and SwiftPM clones (`SourcePackages`,
shared by every xcodebuild of the job through
`-clonedSourcePackagesDirPath`) outlive it (`ci-cache.sh`): on a hosted
runner through `actions/cache`, keyed `ios-<job>-<Xcode version>-<hash of
native/ios's committed tree, project.yml and every
Package.swift/Package.resolved>`, with the newest entry for that Xcode as
the fallback (the build is incremental; a stale tree beats none), saved
after a green job whose sources changed; on a self-hosted runner in
`~/Library/Caches/xbin-ci/<runner>/<Xcode>/` on its own disk (nothing
uploaded; `mac-cleanup.sh` drops trees unused for a week). A restored tree
only helps because `ci-cache.sh` also gives every tracked file under
`native/ios` an mtime derived from its content (a checkout stamps them all
"now", and Xcode and the Swift driver decide by mtime) and sets XCBuild's
`IgnoreFileSystemDeviceInodeChanges` default (inodes differ per checkout):
before that a hit still recompiled all our sources; after it, an unchanged
app builds in 14 s with nothing compiled (run 36260203523). Builds skip the
index store (`COMPILER_INDEX_STORE_ENABLE=NO`). A suspected stale cache:
`gh variable set XBIN_CI_CACHE --body off` (a clean build; delete the
variable after), or bump `XBIN_CI_CACHE_VERSION` in the workflow to drop
every entry. xcodegen is used when on PATH, else the pinned release zip
(SHA-256 checked), else Homebrew; the Metal toolchain is fetched only when
`xcrun metal` fails.

The logic is in `native/ios/scripts/`, so it runs the same on any Mac (the
Mac mini over ssh included) and most of it is checked here:

- `pick-sim.sh` — prints the destination (`platform=iOS Simulator,id=…`):
  an iPhone on the newest iOS runtime, newest model generation, base model
  before Pro/Max; no iPhone → any iOS simulator; none at all → creates one.
  Never the UI tests' own `xbin-e2e*` (an e2e run erases it), not even
  through `XBIN_SIM` — only `XBIN_SIM_ENSURE` reaches it.
  `XBIN_SIM="iPhone 17 Pro"` prefers a name; `XBIN_SIM_ENSURE=xbin-e2e` uses
  (or creates) the device of exactly that name; `XBIN_SIM_TYPE="iPhone
  Duo"` makes a device it creates of that type (on the newest runtime that
  has it).
- `ci-toolchain.sh` (every job), `ci-cache.sh`, `ci-xcodegen.sh`,
  `ci-swift-test.sh`, `ci-build-app.sh`, `ci-uitests.sh`, `ci-snapshots.sh`,
  `ci-hosted-snapshots.sh`, sharing `ci-lib.sh`. Bash 3.2 (macOS's), no
  GNU-only flags. Results go to `$RUNNER_TEMP/xbin-ci/`, which is what the
  workflow uploads.
- **The Xcode** (D275): every script builds with the newest **release**
  Xcode under `/Applications` (`XBIN_XCODE_ROOT`) — the newest iOS SDK,
  then the newest version; never a beta, and whatever `xcode-select` names
  (`ci-lib.sh` sets `DEVELOPER_DIR` for the script and all it runs;
  `ci-pick-xcode.sh` prints the choice, `ci-toolchain.sh` logs it and hands
  it to a job's later steps). A newer Xcode unpacked beside the others is
  used from the next run on, with no edit and no `xcode-select`. A beta is
  known by its name (`Xcode-beta.app`, `Xcode_<v>_beta.app` or a link to
  one, xcodes' `…-Beta…`): nothing inside an Xcode says so — the 27.1 beta
  (27A9269) carries the release's licence type and keys.
- Knobs in the workflow's `env`: `XBIN_XCODE: /Applications/Xcode_27.2.app`
  pins an Xcode instead (empty = the rule above); `XBIN_SWIFT_CONDITIONS`
  adds compilation conditions to every build (`SWIFT_ACTIVE_COMPILATION_
  CONDITIONS=$(inherited) …`; none is needed for the iPhone Duo).
  `XBIN_SIGNING=adhoc` signs to run locally (the scripts' default is
  unsigned; `mac-remote.sh run`/`e2e` use adhoc, the app's Keychain needs
  its entitlements).

What the packages and tests must do for CI:

- **`swift test` runs on the macOS host**, not a simulator: in XbinCore,
  XbinTerm and XbinAgent, UIKit-only code sits behind `#if canImport(UIKit)`;
  anything needing a simulator is tested through xcodebuild (XbinRenderer).
  Declare a macOS platform next to iOS in `Package.swift` (`platforms:
  [.iOS(.v18), .macOS(.v15)]`, say) — otherwise SwiftPM builds for its old
  default macOS target and newer Foundation APIs fail availability checks
  on CI though they pass on Linux, where `platforms` is ignored.
- **The app scheme is `Xbin`**, shared, declared in `project.yml`
  (`targets.Xbin.scheme` or `schemes.Xbin`); the package scheme is
  `XbinRenderer` (`XbinRenderer-Package` is used if that's the only one);
  the UI tests' is `XbinUITests` (`schemes.XbinUITests`).
- **Snapshot tests write PNGs to `SNAPSHOT_DIR`** (the environment of the
  test process; the workflow sets `TEST_RUNNER_SNAPSHOT_DIR` and xcodebuild
  strips the prefix), named `<fixture>-<light|dark>-<default|large|ax2>.png`:
  `default`, `large` (xxxLarge — what `shots.mjs` draws as large, so the two
  compare like for like) and `ax2` (accessibility2, iOS only: the overflow
  test). A fixture with a `split` is also drawn as an iPad shows it,
  1180×820 points at a regular width, as `<fixture>-<light|dark>-ipad.png`
  (D189). `FIXTURES_DIR` is the absolute path of `native/fixtures`. When
  `SNAPSHOT_DIR` is unset (Xcode locally) tests skip writing rather than
  fail. Images a test only *attaches* to the result are exported into
  `snapshots/attachments/` as a fallback.
- **Two snapshot runs, one test file.** The package run has no app, so its
  windows are offscreen and drawn with `layer.render`, which skips Liquid
  Glass, materials and vibrancy: bar items, back buttons, tab bars and the
  bottom search field come out white or blank, and a scrolled navigation bar
  shows the content under it. `project.yml` therefore also declares
  `XbinSnapshotHost` (an empty app) and `XbinSnapshotTests` (the same
  `SnapshotTests.swift`, compiled with `XBIN_SNAPSHOT_HOST`), scheme
  `XbinSnapshots`: there the windows sit on the host's window scene and are
  drawn with `drawHierarchy`, as the screen shows them
  (`ci-hosted-snapshots.sh`, PNGs in `snapshots/hosted/`, same names). Use the
  hosted PNGs for comparisons when the run produced them.
- **Letters are tested in WebKit there too** (`SnapshotTests/LetterTests.swift`,
  D419): the hosted tests compile the app's own `App/Tiles/LetterCanvas.swift` —
  how tall a letter's island is, and that the letter that tries everything
  (`native/tools/testdata/hostile-letter.html`, played against servers inside the
  test with the key `localhost.p12` beside it) reaches pictures only. Chromium
  plays the same letters in `hack/xb-canvas-letter.test.mjs`: change `fitPage`
  (`web/xb/fit-page.js`) there first, then copy it into `CanvasFit.source`
  (`canvas-parity.test.mjs` fails until they are equal).
- **Who has the caret is tested there too** (`CaretTests`, `UndoAnchorTests`):
  a sheet over a box one writes in, a field that asks by `focus`, a menu with an
  undo on offer — with the keyboard on the screen, in the tree a tile sends for
  the width. An iPad answers differently (a form sheet, a column whose content
  SwiftUI builds twice), so after a change to `TextEditing.swift`, `Sheets.swift`
  or `TileUndo.swift` run them on both: `ci-hosted-snapshots.sh "$(XBIN_SIM="<an
  iPad>" pick-sim.sh)"`.
- **UI tests** (`native/ios/UITests`, target and scheme `XbinUITests`, host
  app `Xbin`) skip unless `XBIN_E2E_URL`, `XBIN_E2E_USER` and
  `XBIN_E2E_PASSWORD` reach them (`TEST_RUNNER_XBIN_E2E_*`); they sign in
  through the app's Log in as a person does (the app has no token login)
  and query the app by what a person sees
  (labels, placeholders), so a renamed button breaks them — run
  `native/tools/uitest-stubcheck/run.sh` after editing them, and "Mac mini"
  below to run them.

Before pushing anything under `.github/workflows/` or `native/ios/scripts/`:

```sh
native/ios/scripts/ci-local-check.sh   # ios.yml + ci.yml shape (the runner expression evaluated,
                                       # the cache wiring, action majors), actionlint if installed,
                                       # bash -n + shellcheck, ci-dry-test.sh + mac-dry-test.sh (the
                                       # scripts against fake xcrun/xcodebuild/xcodegen/swift/ssh…),
                                       # the UI tests against XCUITest stubs (with swift on PATH)
CI_LOCAL_BASH32=1 native/ios/scripts/ci-local-check.sh   # + the dry tests under bash 3.2
                                       # (macOS's) in a container — after editing a script
XCODEGEN=/path/to/xcodegen native/ios/scripts/ci-local-check.sh   # + project.yml generates, with
                                       # the three schemes (XcodeGen builds on Linux: swift build)
CI_LOCAL_FETCH_ACTIONLINT=1 native/ios/scripts/ci-local-check.sh   # + the pinned actionlint, fetched
```

Its summary lists every check it skipped (`SKIPPED`): a skipped check is not
a pass. actionlint shellchecks each `run:` script only with `shellcheck` on
PATH (CI's runners have it; a container image is not enough).

The dry tests wait on nothing real: where a script sleeps (`ci-uitests.sh`'s
simulator warm-up, `mac-remote.sh`'s grace for an ssh a forward holds up),
the run has a `sleep` that only logs (`dry-lib.sh`: `PATH=$FS`) and the test
asserts the waits from the log (`warmup_of`); a fake that must really wait
(the fake ssh's linger) uses `$FAKE_REAL_SLEEP`. Give a new wait the same,
never a real one: `ci-local-check.sh` takes about a minute and a half.

`make shellcheck` (part of `make check`) covers `native/ios/scripts/` too,
`make actionlint` (part of `make check`) lints both workflows when actionlint
is installed and prints `SKIP` when it isn't, and
ci.yml's **`native` job** (Linux, on master and pull requests) runs Swift 6.4
through swiftly (`ci-linux-swift.sh`: the pinned swiftly, SHA-256 checked;
the toolchain cached on the script's pins) with `make swift-test` and `make
swift-stubcheck`, then `make native-check` and `CI_LOCAL_BASH32=1
ci-local-check.sh` with actionlint.

Then:

```sh
git push -u origin <feature-branch>                     # never master
gh run list --workflow ios.yml --branch <feature-branch> -L 1
gh run watch <run-id> --exit-status
gh run view <run-id> --log-failed                       # on failure: read, fix, batch, push once
gh run download <run-id> -D "$SCRATCH/ios-<run-id>"     # snapshots/, xcresult-app/, xcresult-snapshots/
gh run download <run-id> -n snapshots -D "$SCRATCH/ios-<run-id>/snapshots"   # just the PNGs
```

- **Check the SDK before using new APIs.** Every job logs `xcodebuild
  -showsdks` and `xcrun simctl list devicetypes` / `runtimes` (its
  "toolchain" step). The iPhone Duo APIs come with the **iOS 27.1** SDK:
  they sit behind `#if canImport(SwiftUI, _version: 8.0.85)` and
  `#available(iOS 27.1, *)` (D275). That gate is the SDK's own SwiftUI
  module version (`-user-module-version` in its swiftinterface: 8.0.84.1.104
  in the iOS 27.0 SDK, 8.0.85.27 in 27.1's), which the compiler reads from
  whatever SDK the build uses — so every build against 27.1 or later has the
  Duo code, the app target and the packages alike, from a script, CI or
  Xcode's own Build, and no setting turns it on or off. Why not a build
  setting: the Duo code is mostly in the XbinRenderer package, which no
  project or xcconfig setting reaches (only an xcodebuild command line
  does, and Xcode's UI has none), and an `[sdk=iphoneos27.1*]` condition
  must list every later SDK by name. A module without a version passes such
  a gate with a warning — the stubchecks therefore build their SwiftUI stub
  with `-user-module-version` 8.0.84, and 8.0.85 for their 27.1 pass. The
  scripts confirm the result: a built app has the code when `axisBehavior`
  is among its symbols (`ci_duo_linked`); `ci-build-app.sh` and
  `release-build.sh` fail when the SDK is 27.1 or later and it isn't.
  Confirmed against Xcode 27.1 (27A9269)'s
  SDK on 2026-10-26 (D200): SwiftUICore's `ArrangementView(primary:secondary:)`
  and `GeometryProxy.reservedRegions(kind:)` → `ReservedRegion.frame`;
  SwiftUI's `ToolbarContent.axisBehavior(.verticalPreferred)` (an item
  prefers the vertical bar an open Duo draws at its side); UIKit's
  `UITraitCollection.verticalBarEdge` (`.unspecified` where the system
  never draws one) and `systemTraitsAffectingVerticalBarEdge`. Read a new
  name in the Mac's SDK (`…/iPhoneOS27.1.sdk/System/Library/Frameworks/
  <F>.framework/Modules/<F>.swiftmodule/*.swiftinterface`, UIKit's headers)
  before writing it, and stub it in swiftui-stubcheck with that signature.
- **Batch.** One push should carry every fix you can make from one failure log.
- **A clean merge proves nothing about the scripts.** native and
  native-ios2 both reserved the UI tests' simulator in `pick-sim.sh`, each
  under the name `reserved`: a function on one side, a set on the other.
  git merged them without a conflict, the set shadowed the function, and
  every pick crashed. After merging branches that both touched
  `native/ios/scripts/` or the Swift sources, run `ci-local-check.sh` (with
  `CI_LOCAL_BASH32=1`), `make swift-test` and `make swift-stubcheck`
  before pushing.

What the hosted runner turned out to be (runs 36237646621–36243877514,
2026-09-26):

- `xcode-27` defaults to Xcode 27.0 (27A266a) with Swift 6.4, the iOS 27.0
  SDK and only the 27.0 simulator runtimes. Since 2026-09-26 the image also
  carries **Xcode 27.1 (27A9269)** at `/Applications/Xcode_27.1_beta.app`
  (`Xcode_27.1.app` links to it) and Xcode 27.2 beta (27B5019j) —
  `ci-toolchain.sh` prints every Xcode, release or beta, and the one the
  job builds with. Under the scripts' rule (D275) the jobs there take the
  newest release Xcode on the image — 27.0 as of that run, a 27.1 or 27.2
  release as soon as the image carries one — and the `duo` job the newest
  with the iOS 27.1 SDK (the 27.2 beta until then). The Mac mini: see "A new
  Xcode" below.
- The image has no **Metal Toolchain**, and SwiftTerm's shader needs it.
  `ci-build-app.sh` fetches it (`xcodebuild -downloadComponent
  MetalToolchain`, about 840 MB, a few seconds). The build runs with
  `-IDEBuildingContinueBuildingAfterErrors=YES`, so one log lists every
  target's errors.
- Job times on `xcode-27` (runs 36256774609–36261195423, 186 PNGs per
  snapshot run): `packages` 1.5 minutes, `app` 1.5–2.5 (a cache hit with
  unchanged sources: under 1.5), `snapshots` 10–15. The `snapshots`
  artifact is about 115 MB.
- **A fresh hosted VM's first package-mode xcodebuild waits 3–7 minutes**
  before doing anything (`xcodebuild -list` or `test` in
  `Packages/XbinRenderer`: 184–406 s), in
  `waitForRemoteSourcePackagesToFinishLoading` while SwiftPM reads a child
  process, though every dependency is local; later ones start at once and
  project-mode ones never wait. `ci-snapshots.sh` starts the listing next
  to the simulator's boot and, while it outlives the boot, prints the
  process tree under it every 10 s — the next hosted run names the child.
  On the Mac mini the listing takes 2 s.
- The Mac mini (run 36261923449, its first on this branch): `packages`
  31 s, `app` 28 s, `snapshots` 3.5 minutes, one job at a time. Its PNGs are
  not byte-identical to the hosted runner's (90 of 372 differ: antialiasing
  in charts, and `folded-actions`' thread sheet scrolled differently, the
  same way in every hosted run) — compare snapshots from the same runner.
  Even there a few differ from run to run (31 of 372 between two hosted
  runs: `tile-prometheus-viewer`, `notices-empty-progress`,
  `chat-transcript`, `escape-hatches`, `chat-tools`).
- **Xcode's type checker gives up where the stub check doesn't.** One big
  initializer call full of inline closures, one of them behind `?:`, failed
  with "failed to produce diagnostic for expression" (`NativeTile.swift`'s
  `services`, 1904702). Build such arguments as typed locals first. A
  ternary between closures also loses `@Sendable` inference, which shows up
  as a Swift 6 data-race warning.
- The actions are on their Node 24 majors (`checkout@v7`,
  `upload-artifact@v7`, `cache@v6`; `ci-local-check.sh` refuses older
  ones). They need runner ≥ 2.327.1 — a self-hosted runner updates itself.

## Comparing iOS with the reference

After a green run, download the snapshots (the `hosted/` ones when present:
they show bars and materials as a device does), render the same fixtures with
the reference renderer (`shots.mjs`), and compare side by side, fixture by
fixture. Both sides name a PNG `<fixture>-<light|dark>-<default|large|ax2>.png`
(`ax2` is iOS only), so the same name is the same fixture, scheme and text
size. Differences that are intended platform conventions stay:
fonts and their metrics, control chrome (glass bar items, segmented controls
without badges, switches, menus), list insets and grouped section headers,
swipe actions for the reference's `⋯` menus, pull to refresh for its refresh
button, a floating tab bar or bottom search field over the content, a chat
anchored at the bottom. Anything else (missing content, wrong tone, broken
layout, clipped text at large Dynamic Type) gets fixed. Not bugs, the
harness: a secure field's text never shows in a capture (iOS keeps it out),
and without the app's services a `canvas` or `terminal` is a placeholder and
tile images are grey boxes (the reference's previews show the same boxes).
Then make the contact sheets, one per size:

```sh
gh run download <run-id> -n snapshots -D "$SCRATCH/snap"
ios=$SCRATCH/snap; [ -d "$ios/hosted" ] && ios=$ios/hosted      # the hosted run when there is one
PLAYWRIGHT_DIR=~/lcad-wasm node native/tools/shots.mjs --out "$SCRATCH/web"
# one row per fixture: iOS light | web light | iOS dark | web dark
for size in default large; do
  rm -f "$SCRATCH"/row-*.png
  for f in $(ls native/fixtures | grep -v README); do
    montage -label "$f · iOS light" "$ios/$f-light-$size.png" -label "$f · web light" "$SCRATCH/web/$f-light-$size.png" \
      -label "$f · iOS dark" "$ios/$f-dark-$size.png" -label "$f · web dark" "$SCRATCH/web/$f-dark-$size.png" \
      -tile 4x1 -geometry 390x844+8+8 -background '#111' -fill '#ccc' -pointsize 18 "$SCRATCH/row-$f.png"
  done
  montage "$SCRATCH"/row-*.png -tile 1x -geometry +0+12 -background '#111' -depth 8 "$SCRATCH/contact-sheet-$size.png"
done
# ax2 has no web side: an iOS-only sheet, light | dark
montage $(for f in $(ls native/fixtures | grep -v README); do echo "$ios/$f-light-ax2.png $ios/$f-dark-ax2.png"; done) \
  -tile 2x -geometry 390x844+8+8 -background '#111' -depth 8 "$SCRATCH/contact-sheet-ax2.png"
```

Look at every sheet (the Read tool shows images) before calling a
comparison done.

## Mac mini

The owner's Mac mini (24 GB, Apple silicon) is the CI machine and an Apple
toolchain reachable over ssh. `XBIN_IOS_RUNNER` has pointed ios.yml at it
since run 36261923449, and every run there has been green. **What has run
on it:** the Actions runner and every ios.yml job. **What hasn't yet:**
`mac-setup.sh` end to end (the box was set up by hand, see "What the box
turned out to be"), the ssh dev loop (`mac-remote.sh`), the UI tests
(`e2e`), and `release-build.sh`. Those are checked here only against fake
Mac tools (`ci-local-check.sh`).

### What the box turned out to be (2026-09-26)

- **The runner is a system LaunchDaemon that enters ci's session, not
  `svc.sh`'s LaunchAgent.** A user's LaunchAgent only loads with a GUI
  login, and this box has none. `dev.xbin.actions-runner` in
  `/Library/LaunchDaemons` runs `launchctl asuser <ci's uid> sudo -u ci -H
  bash -c 'cd ~ci/actions-runner && exec ./runsvc.sh'` (RunAtLoad,
  KeepAlive), which gives ci a session the way an ssh login does. The daily
  cleanup, `dev.xbin.ci-cleanup` at 04:30, runs the same way. Simulators
  boot and run in that session: an 18 s boot, and every job green. So
  neither automatic login nor a ci FileVault login is needed. The admin's
  `mac-setup.sh --no-runner --daemons` installs both (one cleanup per user,
  `dev.xbin.ci-cleanup.ci` and `.dev`; the runner's waits for ci's
  registration, `KeepAlive` on `~ci/actions-runner/.runner`), and ci's and
  dev's own runs then install no LaunchAgent (since the 2026-10-31
  reinstall; before, a one-off installer did it).
- **FileVault is on. After a reboot the admin unlocks it over ssh**
  (macOS 27's pre-boot ssh unlock works), and then the daemon starts the
  runner. The KVM is only needed when ssh is down.
- Xcode 27.0 is selected, with Xcode 27.1 (27A9269) beside it as
  `Xcode-beta.app` (2026-11-30: still so; the scripts build with 27.0, the
  newest release there, and `XBIN_DUO=1` with the beta — "A new Xcode"
  below installs 27.2). Homebrew belongs to the admin.
- **The beta's first launch hasn't run** (2026-10-26): every xcodebuild
  under it prints "Install Failed: Authorisation is required to install the
  packages", and its simulators are off ("CoreSimulator is out of date.
  Current version (1171.7.0) is older than build version (1174.9.2)") — it
  builds for a device (`generic/platform=iOS`, what the `duo` job does),
  not a simulator. `sudo DEVELOPER_DIR=/Applications/Xcode-beta.app/Contents/Developer
  xcodebuild -runFirstLaunch`, as the admin, installs its CoreSimulator.
  The iOS 27.1 simulator runtime (24A94232; after the 2026-10-31
  reinstall 24A94401, downloaded again 2026-11-16) is installed (dev, via
  `xcodebuild -downloadPlatform iOS`); its one device type, iPhone Duo,
  arrives with that first launch (see "No simulator draws an iPhone Duo"). Xcode 27.0 lists
  that runtime but can't run a device on it ("Incompatible device"), so
  `pick-sim.sh` skips runtimes newer than the selected Xcode's simulator
  SDK.
- The users so far are the admin, ci and release. **dev does not exist
  yet**, so the ssh dev loop has nowhere to run. The fork pull request
  approval is set to *all external contributors*.
- **The runner's job hook is older than the foreign-job refusal.**
  `~ci/xbin-ci/bin/` holds the hook from the first setup: it shuts the
  simulators down, but its `mac-cleanup.sh` has no `job_allowed`, and
  `job-hook.sh` sets no `XBIN_CI_REPO`. Until both are replaced with what
  `mac-setup.sh` writes today (`hook_body`), the fork approval is the only
  gate. Rerunning `mac-setup.sh` as ci would also reinstall the
  LaunchAgents that the daemons replaced, so copy the two files by hand,
  or fold the daemons into the script first.
- An ios.yml run takes about 4.5 minutes there (the jobs run one at a
  time), against 10–15 minutes on `xcode-27`.

### The box

It lives headless in a datacenter, on an isolated VLAN: nothing reaches it
from the internet, and ssh comes in over a VPN (WireGuard or Tailscale on
the Mac or on the VLAN's router) — never a public ssh port. Around it:

- **A KVM-over-IP** on its HDMI and USB: the console for the FileVault
  unlock after a power loss, the login window, and anything ssh can't do
  (System Settings, a stuck boot). It is the way in when ssh is down, so it
  sits on the same VPN-only network.
- **An HDMI dummy plug** when the KVM isn't attached: without a display the
  login session has no real screen — a tiny default resolution for Screen
  Sharing, and simulators and UI tests that don't render as on a desk.
- **A switchable PDU** outlet: a power cycle is the last resort for a hung
  Mac, and with `autorestart` (below) the Mac boots when power returns.
- **No Apple ID signed in** — for any user. Nothing on this box syncs,
  buys or backs up to iCloud; Xcode needs no Apple ID to build (signing
  uses an App Store Connect API key, below). Install Xcode with `xcodes`
  or a downloaded `.xip` rather than the App Store for the same reason.
- **Power:** `sudo pmset -a sleep 0 autorestart 1 womp 1` (never sleep,
  boot after a power loss, wake for network access) and `sudo systemsetup
  -setrestartfreeze on` (reboot after a kernel freeze).
- **sshd, keys only**, in `/etc/ssh/sshd_config.d/100-xbin.conf` (macOS's
  `sshd_config` includes that directory first, and the first value wins):

  ```
  PasswordAuthentication no
  KbdInteractiveAuthentication no      # PAM would still ask for a password through it
  PermitRootLogin no
  AllowUsers owner ci dev release      # the four accounts below, nobody else
  # ListenAddress <the VPN address>    # optional: only the VPN interface
  ```

  with each user's `~/.ssh/authorized_keys`; test a second login before
  closing the first. Remote Login on in System Settings → General →
  Sharing ("Allow full disk access for remote users" off).
- **Firewall on, stealth mode on** (`sudo /usr/libexec/ApplicationFirewall/socketfilterfw
  --setglobalstate on --setstealthmode on`); Screen Sharing off, or on and
  allowed for the admin only (System Settings → General → Sharing → Screen
  Sharing → Only these users) — the KVM-over-IP covers the rest.

**FileVault or an unattended reboot — pick FileVault.** With FileVault on,
the disk is encrypted at rest (a stolen or decommissioned Mac leaks
nothing), but after any unplanned restart — a power loss, a panic — the Mac
stops at the unlock screen until someone types a password, and macOS turns
automatic login off. With it off, the Mac comes back by itself (automatic
login as ci starts the runner), but the disk holds the release user's App
Store Connect key and the runner's registration in the clear. This box
holds signing material, so: **FileVault on**, the unlock through the
KVM-over-IP after a power loss, and planned reboots with `sudo fdesetup
authrestart` (it asks for a FileVault user's name and password and boots
once past the unlock). Make ci a FileVault user (`sudo fdesetup add
-usertoadd ci`) and unlock as ci — FileVault then logs ci in, so the
runner's LaunchAgent starts; check that once, with the KVM watching, after
the first authrestart. (The owner's box skips this: its runner is a
LaunchDaemon and the admin unlocks over ssh, see "What the box turned out
to be".) A CI Mac that is down until someone unlocks it is
the price; the PDU's power cycle can't bring it back on its own.

### The users

Four accounts, each doing one thing:

| user | kind | does | never |
|---|---|---|---|
| the owner's (e.g. `owner`) | admin | setup, updates, Xcode, Homebrew, `sudo` | runs the runner or holds the release key |
| `ci` (`XBIN_CI_USER`) | standard | the GitHub Actions runner and its simulators | reads the release key (different uid, `~release` mode 700); the ssh dev loop |
| `dev` (`XBIN_DEV_USER`) | standard | the ssh dev loop (`XBIN_MAC=dev@…`): builds, runs, snapshots, the UI tests' e2e and its tunnel | runs CI jobs |
| `release` (`XBIN_RELEASE_USER`) | standard | owns the App Store Connect key, runs `release-build.sh` by hand | runs CI jobs or anything from a pull request |

The dev loop is not ci's because a CI job is code from any pushed branch
running as ci: it could leave a `~/.zshenv` behind that reads the e2e
account's password off the next ssh session, or reach the e2e tunnel's port, and every
job shuts ci's simulators down — the dev loop's included, were they the
same user's. Each user has its own simulators (CoreSimulator is per user).
`mac-remote.sh` refuses `e2e` and `tunnel` as the runner's user.

`sudo sysadminctl -addUser ci -fullName 'xbin CI' -password -` (and the same
for `dev` and `release`) makes a standard user; `chmod 700 /Users/release`.

### Setting it up (once, then after each Xcode update)

With Xcode 27 installed (`brew install xcodes && xcodes install 27.0`, or
a downloaded `.xip`) and opened once, first as the **admin** (sudo: Xcode's
licence and first launch, the simulator platform, Homebrew):

```sh
native/ios/scripts/mac-setup.sh --check          # what is missing; changes nothing
native/ios/scripts/mac-setup.sh --no-runner      # the system half
native/ios/scripts/mac-setup.sh --no-runner --daemons   # a headless box, once ci and dev exist:
                                                 # the runner and the cleanups as LaunchDaemons
```

then as **ci**, with a runner registration token from GitHub → the
repository → Settings → Actions → Runners → New self-hosted runner (valid
an hour) — the system items are already ok, and ci gets its own simulator,
cleanup agent and runner — and as **dev** with `--no-runner` (its own
simulator and cleanup agent: `XBIN_MAC=dev@mini native/ios/scripts/mac-remote.sh setup --no-runner`):

```sh
native/ios/scripts/mac-setup.sh --runner-token <token>
# or from this box, over ssh (interactive: the token prompt; it ships only
# the scripts, by tar — the full mirror needs the Homebrew rsync this installs):
XBIN_MAC=ci@mini native/ios/scripts/mac-remote.sh setup
```

It is idempotent — each item is checked and only fixed when missing — and
does: Xcode (`XBIN_XCODE`, else the newest release Xcode in
`/Applications` — the one every script builds with — else the selected
one, else the newest `Xcode*.app`); `xcode-select`, set only when it names
no Xcode at all (a fresh Mac) — otherwise a warning says the scripts use
the other one and how to move it once it has proven itself; the licence;
the first-launch packages; the iOS simulator runtime matching the SDK
(`xcodebuild -downloadPlatform iOS`); the Metal toolchain; Homebrew with
xcodegen, xcbeautify and rsync; the simulator `xbin-e2e` (the UI tests'
own); a LaunchAgent `dev.xbin.ci-cleanup` running `mac-cleanup.sh` daily at
04:30 (DerivedData, CI caches and the ssh loop's trees unused for 7 days,
unavailable simulators; skipped while a job runs; log in
`~/Library/Logs/xbin-ci/`); and the GitHub Actions runner in
`~/actions-runner` — the pinned release, SHA-256 checked, registered to the
**repository** with the labels `self-hosted`, `macOS`, `xbin-mini`,
installed as a launchd service, with a job hook (`~/xbin-ci/bin/job-hook.sh`)
that fails every job but this repository's `ios.yml` on a push or a manual
dispatch before any of its steps run (Security, below), and shuts the
simulators down before and after every job. It refuses to put the runner
under the release or the dev user and warns when an admin would hold it.

Then it reports **the box** — never changing it: pmset (sleep 0,
autorestart 1, womp 1), restart after a freeze, FileVault, automatic login,
the users (an admin, ci and release standard), Remote Login and sshd
(passwords off, root off, `AllowUsers`), the firewall and stealth mode,
Screen Sharing restricted, no Apple ID (for the user running it — run
`--check` as each), a display, free disk (`XBIN_MIN_FREE_GB`, default 50),
the installed Xcodes, SDKs and simulator runtimes, whether the runner
runs, and — with `gh` signed in as a repository admin — whether fork pull
requests' workflows wait for approval from all external contributors. Every warning names the command or setting that fixes it; warnings
don't fail `--check` (only missing build items do). `systemsetup` needs an
admin, so run `--check` as the admin for the whole picture. Then point the
CI at it:

```sh
gh variable set XBIN_IOS_RUNNER --body '["self-hosted","macOS","xbin-mini"]'
gh workflow run ios.yml --ref <feature-branch>    # and watch it as in §4
```

On the Mac the jobs keep DerivedData and SwiftPM clones on disk
(`~/Library/Caches/xbin-ci/`), run one at a time (one runner), and start
from a clean checkout (`actions/checkout` cleans the workspace;
`$RUNNER_TEMP` is emptied per job).

### A new Xcode (the admin's steps)

Every script builds with the newest **release** Xcode in `/Applications`,
whatever `xcode-select` names (D275, "§4 → The Xcode"), so a new Xcode is
unpacked *beside* the others and the scripts take it from their next run;
the selection moves later, by hand, once the new one has proven itself. As
of 2026-11-30 the Mac mini has Xcode 27.0 (selected) and the 27.1 beta: no
release with the iOS 27.1 SDK, so **no TestFlight build so far has the
iPhone Duo code**. Xcode 27.2 (27B52, iOS 27.2 SDK; it includes the 27.1
Duo APIs and the Duo simulator; needs macOS 26.6+, the box runs 27.2) fixes
that. As the **admin** (magik), with the owner's Apple ID only on the
owner's own computer (no Apple ID on the box):

1. **Download** `Xcode_27.2.xip` (about 3 GB) from
   developer.apple.com/download/all, signed in there, and copy it over:
   `scp Xcode_27.2.xip magik@<mini>:/Users/Shared/`. (Or on the box,
   `brew install xcodes && xcodes download 27.2 --directory /Users/Shared`
   — it asks for the Apple ID and a 2FA code; `xcodes signout` after.)
2. **Unpack it under a name of its own** — never in `/Applications`
   directly: the `.xip` expands to `Xcode.app`, which would replace 27.0
   (and a beta's expands to `Xcode.app` too — a beta keeps "beta" in its
   name, which is how the scripts tell it):

   ```sh
   cd /Users/Shared && xip --expand Xcode_27.2.xip   # a few minutes; wait until Xcode.app is there
   sudo mv /Users/Shared/Xcode.app /Applications/Xcode_27.2.app
   rm /Users/Shared/Xcode_27.2.xip
   ```

3. **Licence, first launch, the iOS 27.2 simulator runtime, the Metal
   toolchain** — `mac-setup.sh` picks `Xcode_27.2.app` by itself and leaves
   `xcode-select` alone (it warns that the scripts use 27.2 and names the
   `xcode-select -s` for later). From this box (scripts of D275 or later):
   `XBIN_MAC=magik@<mini> native/ios/scripts/mac-remote.sh setup --no-runner`
   (interactive: sudo's password). By hand, the same:

   ```sh
   X=/Applications/Xcode_27.2.app/Contents/Developer
   sudo DEVELOPER_DIR=$X xcodebuild -license accept
   sudo DEVELOPER_DIR=$X xcodebuild -runFirstLaunch          # the shared CoreSimulator; 27.0's runs go on working
   DEVELOPER_DIR=$X xcodebuild -downloadPlatform iOS         # the iOS 27.2 simulator runtime, about 8 GB (27.1's was 7.85)
   DEVELOPER_DIR=$X xcodebuild -downloadComponent MetalToolchain   # about 840 MB
   ```

4. **Check** — one command from this box, as dev:
   `XBIN_MAC=dev@<mini> native/ios/scripts/mac-remote.sh build` builds the
   app with whatever the scripts pick and ends with "The iPhone Duo code is
   in (iOS SDK 27.2)." (`mac-remote.sh toolchain` prints "builds with: Xcode
   27.2 (27B52, release) at /Applications/Xcode_27.2.app, iOS SDK 27.2: the
   iPhone Duo code is in" without building). As release,
   `release-build.sh --team … --key-id … --issuer … --dry-run` prints the
   same line. CI's runner (ci) takes it on its next job, as does `XBIN_DUO=1`
   (then the same Xcode as everything else: only the simulator differs).
5. **The TestFlight build** is then the usual one, with no variable:
   `ssh release@<mini> 'cd xbin && git fetch && git checkout <tag> &&
   native/ios/scripts/release-build.sh --team <TEAM> --key-id <KEY>
   --issuer <ISSUER> --upload'` (it prints "the archive has the iPhone Duo
   code (iOS SDK 27.2)" before uploading).
6. **Afterwards**, once a TestFlight build made with it has been tried:
   `sudo xcode-select -s /Applications/Xcode_27.2.app/Contents/Developer`
   (only Xcode's own window and a bare `xcodebuild` follow it), and
   `sudo rm -rf /Applications/Xcode-beta.app` — 27.2 has everything the
   beta was kept for, and `XBIN_DUO=1` then uses 27.2. The Duo simulators
   made on the iOS 27.1 runtime keep working under 27.2; the runtime can go
   once they are gone (`xcrun simctl runtime list`, `xcrun simctl runtime
   delete <id>`). Keep `Xcode.app` (27.0) until nothing needs it.

The next Xcode goes the same way (`Xcode_<version>.app`); a `brew install
xcodes && xcodes install <v>` (it names it `Xcode-<v>.app`) works too, as
long as nobody passes `--select`.

### Signing and releases

The release user signs and uploads with an **App Store Connect API key**
and Xcode's automatic signing, which uses Apple's **cloud-managed
distribution certificate**: no distribution private key is created on the
Mac, and none is ever exported or copied to it. (The archive step is signed
with the release user's development identity, which Xcode makes the first
time — a development key can't publish anything.)

**The key** — the owner (Account Holder or an Admin) makes it once:
App Store Connect → **Users and Access → Integrations** → App Store Connect
API → Team Keys (the Account Holder requests access the first time) → **+**,
a name like "xbin-mini release", role **Admin** → Generate. Download the
`.p8` (it can be downloaded only once) and note the **Key ID** and the
**Issuer ID** (above the list). Admin, because automatic signing with
`-allowProvisioningUpdates` registers the bundle ids and profiles and uses
the cloud-managed distribution certificate, which Apple lets team keys do
only with the Admin role as of this writing — if the key page offers App
Manager with certificate and cloud-signing access, take that instead
(least privilege). A team key reaches every app of the team: only the
release user reads it, and it is revoked in App Store Connect the moment
the Mac is suspect (lost, reinstalled, a user it shouldn't have).

```sh
scp AuthKey_<KEYID>.p8 release@mini:        # then delete the downloaded copy
ssh release@mini 'mkdir -p ~/.appstoreconnect/private_keys && chmod 700 ~/.appstoreconnect ~/.appstoreconnect/private_keys &&
  mv ~/AuthKey_*.p8 ~/.appstoreconnect/private_keys/ && chmod 600 ~/.appstoreconnect/private_keys/AuthKey_*.p8'
```

**Once per team: a registered device.** The archive is signed with a
development profile, and Apple issues one only to a team with at least one
device ("Your team has no devices from which to generate a provisioning
profile"): register an iPhone under Certificates, Identifiers & Profiles →
Devices (its UDID; neither Developer Mode nor leaving Lockdown Mode is
needed). The export's App Store profiles need none.

**A build**, as release, over ssh, from its own clean checkout (a tag).
Nothing to unlock:

```sh
native/ios/scripts/release-build.sh --team <TEAMID> --key-id <KEYID> --issuer <ISSUERID> --dry-run
native/ios/scripts/release-build.sh --team <TEAMID> --key-id <KEYID> --issuer <ISSUERID> [--version 1.0.0] [--upload]
```

It builds with the newest release Xcode in `/Applications` (`XBIN_XCODE`
overrides). A beta is refused before anything is built — App Store Connect
refuses its builds — unless `--allow-beta-xcode` (a build nobody uploads).
It says which Xcode and iOS SDK it archives with and whether the iPhone Duo
code is in (a warning when the SDK predates it), and checks the archive for
that code (`ci_duo_linked`): an SDK with the Duo's APIs and an archive
without its code stop the run before the export. It archives (`xcodebuild
archive … -allowProvisioningUpdates -authenticationKeyPath/-KeyID/-IssuerID`,
`DEVELOPMENT_TEAM`, the build number from the UTC time or `--build`) and
exports with `method app-store-connect` — an `.ipa` in `~/xbin-release/<build>-<commit>/`
(mode 700), or with `--upload` straight to App Store Connect for TestFlight.
It refuses to run as ci or an admin, as anyone but the release user, from
a pull_request- or fork-triggered workflow — or from any workflow without
`XBIN_RELEASE_FROM_ACTIONS=1`, reserved for a protected, manually
dispatched one that does not exist —, with a key that isn't the user's own
at mode 600 outside any checkout, or from a dirty tree; and it warns when an
Apple Distribution identity is in the keychain (it would be used instead of
the cloud certificate, and is a distribution key on disk). The team id is
on developer.apple.com → Membership details.

**The signing keychain.** Over ssh, with no desktop session, codesign can't
use a key in the login keychain: it fails with `errSecInternalComponent`
(and "unable to build chain to self-signed root") whether the keychain is
unlocked in that session or not, and with codesign in the key's partition
list. It can in a keychain made with `security create-keychain` — what CI
setups do. So release-build.sh keeps its own,
`~/Library/Keychains/xbin-signing.keychain-db`, made on its first run with a
random password in `~/.appstoreconnect/signing-keychain.pass` (mode 600,
next to the API key, which is worth more). For the build it unlocks it,
copies Apple's public WWDR intermediates in (G3–G6 from
`scripts/apple-wwdr-intermediates.crt`, apple.com/certificateauthority: a
release user who never logged in to the desktop has no login keychain for
Xcode to have put them in, and the System keychain holds only the first,
expired one — then nothing chains), makes it the user's only and
default keychain — xcodebuild then makes the development identity there —
lets codesign use its keys (`set-key-partition-list`, retried once after the
first run makes the identity mid-build), and puts the user's keychain list
and default (if it had any) back on exit. It holds only that development identity. Apple
keeps **one development certificate per Mac**: one made before (whose key is
in the login keychain) must be revoked in Certificates, Identifiers &
Profiles first — the script says so when xcodebuild asks.

### App Store: the icon, privacy, export compliance

What App Store Connect asks for besides a signed build, and where each
answer lives. `native/tools/store-check.py` (in `ci-local-check.sh`) keeps
the files in agreement with the code.

**The icon** is `App/Resources/AppIcon.icon`, an Icon Composer document (the
iOS 26+ format: Liquid Glass, with the clear and tinted looks derived by the
system). It is the mark, M3 (D183, D185; the masters are
`plans/brand/marks/`, `icon-1024.svg` the full-bleed drawing): a solid
cobalt `#1F3DFF` fill, square art the system masks, and two flat layers on
the 1024 canvas, `b.svg` (the white b, even-odd) and `x.svg` (the yellow x
`#FFD000`, in a group of its own above it), with no specular highlight and
no translucency (the brand's mark never glows). The Dark look is the
Default's, because the tile never changes between themes
(`plans/brand/marks/README.md`): the fill is given for the dark appearance
too (`fill-specializations`, cobalt in both). With a fill for the default
appearance alone, iOS derived its own Dark, a near-black tile with a cobalt
b and the yellow x loose on it, which the mark's rules forbid (D185's
review). Clear and Tinted are the system's monochrome. BrandMastersTests
holds the layers and the fills to the masters. Edit the SVGs from the
masters, or open the document in Icon Composer
(`/Applications/Xcode.app/Contents/Applications/Icon Composer.app`).
Preview every look on the Mac without a build:

```sh
T="/Applications/Xcode.app/Contents/Applications/Icon Composer.app/Contents/Executables/ictool"
for r in Default Dark ClearLight ClearDark TintedLight TintedDark; do
  "$T" AppIcon.icon --export-image --output-file $r.png --platform iOS --rendition $r \
    --width 512 --height 512 --scale 2   # Tinted*: add --tint-color 0.25 --tint-strength 0.75
done
```

The build compiles it into `Assets.car` (`ASSETCATALOG_COMPILER_APPICON_NAME:
AppIcon` in project.yml), with the marketing icon App Store Connect wants.

**The faces** (D185, D305) are `App/Resources/Fonts/`: Atkinson
Hyperlegible Next 800 (large titles, the first-run stair), Atkinson
Hyperlegible Mono 500 and 800 (terminals, code, `mono`: the web's cuts) and
JetBrains Mono regular and bold, with their OFL texts, listed in
`App-Info.plist`'s `UIAppFonts`. They are the workspace's own
(`web/vendor/fonts`, pinned by `hack/vendor.sh`), converted by
`native/ios/scripts/app-fonts.sh` (woff2_decompress and fontTools: each
variable font instantiated at its weight, its latin and latin-ext halves
merged; the same bytes every run): rerun it when vendor.sh moves a font,
then `licences.py --fonts-only --out App/Resources/Licences/
OpenSourceLicences.json` if the families changed. XbinRendererModel's
`XbinFaces` names them (BrandMastersTests holds them to the files and
`UIAppFonts`); a face that isn't registered falls back to the system's.
Atkinson Mono is Latin only: the terminal and its key row take
`XbinFont.monoUIFont`, Atkinson Mono with JetBrains Mono of the same weight
on its cascade list, so arrows, symbols, Greek and Cyrillic draw in
JetBrains Mono as before, not in Menlo (what CoreText picks without the
list: thinner, smaller arrows). SwiftTerm sets each glyph at its cell's
origin and draws box drawing, blocks and Powerline separators itself, at
the cell (`customBlockGlyphs`, on by default), so no face has to fit the
cell for a frame to join; JetBrains Mono is therefore bundled as published,
not scaled to Atkinson's cell as the web's "JetBrains Mono Fit" is: scaled,
it looked the same in the terminal with its letters 15 % taller than
Atkinson's instead of 9 %. SwiftUI's `Font.custom` takes no cascade list:
`mono` and `code` text elsewhere falls back to the system (Menlo) for those
characters. Bold mono is `XbinFont.mono(_:bold: true)`: SwiftUI matches
`.weight(.semibold)` and `.weight(.bold)` on the Atkinson pair to its 500.
The snapshot tests (both runs) register the faces from the source tree
beside the fixtures, so their PNGs show the app's type; the hosted run also
draws the terminal (`SnapshotTests/`: `terminal-13pt.png`,
`terminal-20pt.png`: a box-drawing frame, bold, colours, the fallback's
characters).

**Privacy.** The app's code collects nothing for the developer. It talks to
the workspaces its user adds, which are their servers, and fetches the kill
switch (`https://xbin.dev/app/ios.json`) with no identifier. App tunnels
(D204) don't change that: the app links IrohLib (n0's iroh-ffi) and reaches a
tunnelled workspace through the relay the workspace names — n0's public
relays or its operator's own — which sees the device's IP address and
connection metadata, never content (Noise inside QUIC). That is the user's
connection to their own server, so nothing is declared as collected;
`website/privacy.html` says who sees what (n0 states its relays don't record
it). The phone uses iroh's Minimal preset and publishes nothing. Push is the
exception: once the user allows notifications for a workspace, the app
registers its APNs token with the relay the xbin project runs
(`https://notif-fwd.xbin.dev`, spec/push.md), which
`XbinPushRelay` names. Three places say this and must agree (the right
column is the state now):

| | While `XbinPushRelay` (Support/App-Info.plist) is empty: push off | Once it names the project's relay |
|---|---|---|
| `App/Resources/PrivacyInfo.xcprivacy` → collected data | none | `NSPrivacyCollectedDataTypeDeviceID`, linked false, tracking false, purpose App Functionality |
| App Store Connect → App Privacy | "Data Not Collected" | Identifiers → Device ID: App Functionality, not linked to identity, not used for tracking |
| https://xbin.dev/privacy.html (`website/privacy.html`) | already describes the relay as opt-in, and app tunnels' relays | unchanged |

The manifest also declares the required-reason APIs the binary uses (`nm -u`
on a build: `NSUserDefaults`, `stat`, `fstat`). They are UserDefaults
`CA92.1` for the app's own settings, and file timestamp `C617.1` for SwiftTerm's
kitty-graphics `stat`/`fstat` of files in the app's temporary directory.
Neither extension uses one, so neither has a manifest; store-check.py fails
when the app's sources use UserDefaults without the declaration. IrohLib
adds its own: they come from `nm -u` on its library and on a build that links
it (SystemBootTime `35F9.1` if `_mach_absolute_time` appears, DiskSpace only
for statfs-type symbols) and go into the manifest and store-check.py's
`IROHLIB_APIS`, which it enforces while project.yml links IrohLib. IrohLib
2.0.0 has `fstat` alone, as 1.2.0 had (measured 2026-12-31). The privacy
policy URL for App Store Connect is `https://xbin.dev/privacy.html` (deploy
with the website: `make website`). Its sentence that the relay does not
store IP addresses holds only if the relay's deployment (its reverse proxy
included) keeps no access logs with them — the project's deployment (its
infrastructure repository, kept apart from this one) logs no client addresses
or headers.

**Plain http (App Review).** `NSAllowsArbitraryLoads` is on, alone: the
app connects to servers its user runs, at whatever address they give —
often http on a tailnet or LAN. (With `NSAllowsLocalNetworking` beside
it, iOS ignores the allow-any rule and only localhost-like names get
http.) App Review asks why: "xbin is a client for self-hosted
workspaces; users enter their own server's address, which may be plain
http on a private network or VPN. The app warns when an http address may
travel unencrypted." The sign-in page's note is
`ServerOrigin.isEncryptedInTransit` (https, loopback, Tailscale).

**Local Network.** iroh looks for a direct path on the LAN, and iOS asks
before the first one: `NSLocalNetworkUsageDescription` is "Connect directly
to your workspaces on your local network, including through their encrypted
tunnel." (store-check.py requires it to name the tunnel), and the pairing
page explains the prompt before it appears. Denied, the tunnel uses the
relay. No Bonjour services, no multicast entitlement.

**Export compliance.** `ITSAppUsesNonExemptEncryption` is `false`
(store-check.py holds it there). Besides TLS through URLSession and CryptoKit,
the app ships encryption of its own since D204: the Noise layer of app
tunnels (`Shared/NoiseTunnel.swift`, ChaChaPoly/X25519/SHA-256 through
CryptoKit) and, in IrohLib, rustls and QUIC, whose key exchange is X25519 with
ML-KEM-768 (FIPS 203) since IrohLib 2.0.0 — standard algorithms (IETF/NIST),
none proprietary. The owner answered App Store Connect's encryption questions
for it on 2026-10-28 as the account holder ("standard encryption algorithms
instead of, or in addition to, Apple's"; the France question to match where
the app is sold), and App Store Connect concluded that no documents are
needed and that the build may declare it in Info.plist, which this key does —
so builds upload without a compliance code and without per-build questions.
`true` without an `ITSEncryptionExportComplianceCode` is refused at upload
("Invalid Export Compliance Code"). A change to the app's encryption, or to
where it is sold, means answering the questions again first. ML-KEM-768 is
such a change (2026-12-31): the answers above are from before it, so the owner
goes through the questions again before the first build with it is uploaded.

**Open-source licences.** Settings → About → Open-source licences
(`App/Shell/Licences.swift`) shows `App/Resources/Licences/
OpenSourceLicences.json`: SwiftTerm, the faces' OFL, and IrohLib with every
Rust crate it builds in for iOS. `native/ios/scripts/licences.sh` makes it
(cargo-about 0.6.x over iroh-ffi's `Cargo.lock` for the iOS targets, the
licences we accept in `licences-about.toml`; a cargo of 1.85 or newer, since
iroh-ffi is edition 2024): rerun it whenever project.yml moves the SwiftTerm
or IrohLib pin — store-check.py fails until the list matches the pins.

**App Review Notes** for a submission are drafted in
`Support/review-notes.md`: not a VPN, plain http, the Local Network prompt,
how to test pairing (with a demo workspace's details filled in at submission),
and every feature a reviewer must be told about (guideline 2.5.19) — the
workspace agent among them: it runs on the person's own server, the app runs
no model and downloads no code for it, and every approval is the person's
tap in the app's own sheet. App Store Connect's field takes 4000 characters:
store-check.py counts what follows the file's rule and fails when the app
has a feature the notes don't name. A new feature of that kind gets its
paragraph there in the same change.

**Face ID** (D233) gates the wider grant and applying admin changes
(`AgentGate`, through `AppLock.unlock`: `.deviceOwnerAuthentication`, so the
passcode stands in). `NSFaceIDUsageDescription` — already declared for the device key
— now names those approvals too; no new permission, entitlement or background
mode came with the workspace agent, and it collects nothing (the privacy
table above is unchanged).

**Stage 2** (D241) added, and the owner's steps for each are
plans/wsagent/ios-stage2.md §12: the background modes `remote-notification`
and `fetch` (Info.plist keys only: the `agent.clear` background push and
`BGAppRefreshTask` `dev.xbin.app.refresh`, listed in
`BGTaskSchedulerPermittedIdentifiers`) — the review notes say what they are
for; the microphone and speech-recognition purpose strings
(`NSMicrophoneUsageDescription`, `NSSpeechRecognitionUsageDescription`) for
a composer's dictation, which is on-device only
(`requiresOnDeviceRecognition`: no audio leaves the phone, nothing is
collected — the privacy table stays as it is; since D426 they name tiles
too, and store-check holds them to it); notifications at
`.timeSensitive` for approvals: **Time Sensitive Notifications** is enabled
on the App ID and `Support/Xbin.entitlements` carries
`com.apple.developer.usernotifications.time-sensitive` (2026-11-18). No
associated domains: a self-hosted workspace's domain can't be claimed by
the App Store app; the browsing-web continuation handler is there for a
domain the project might add.

### The help screenshots

The app's "where do I find the QR code?" help shows two pictures of the web
shell: `App/Resources/Help/help-1-settings.png` (the top bar's **settings**
chip and its menu, **add a device** ringed) and `help-2-add-device.png`
(the add-device panel with its QR code and *address your phone uses*).
They are made by the UI harness, not by hand — the `appHelp` pass
(`hack/ui-harness/passes/apphelp.js`) on a fresh seeded workspace, dev1's
view, dark theme, 2×, cropped to about 1000–1100 px wide, with the
enrollment answer stubbed to a fixed code at `https://xbin.example.com` so
nothing of a real workspace shows and the files change only when the shell
does. Rerun whenever the top bar, the settings menu or the device panel
changes, then look at both before committing:

```sh
PLAYWRIGHT_DIR=~/lcad-wasm PORT=8931 hack/ui-harness/app-help-shots.sh   # a private port, never the default
```

It runs `run.sh --keep appHelp`, stops the harness xbind and copies the two
PNGs from `$HARNESS_DIR/out/app-help-*.png` into `App/Resources/Help/`. The
pass also asserts what it shows (the chip, "add a device" first, the QR code
decoding to the example link — `zbarimg` when installed).

### The ssh dev loop

`native/ios/scripts/mac-remote.sh`, from this box, with `XBIN_MAC=user@host`
(key-based ssh; `XBIN_MAC_SSH_OPTS` for a port or key): it mirrors the
working tree to `~/xbin-remote/tree` on the Mac (tracked and untracked
files as git sees them, deletions included; the Mac's `.build` and
generated `.xcodeproj` stay), runs the same scripts CI runs there, and pulls
the results into `$XBIN_MAC_PULL` (default `${TMPDIR:-/tmp}/xbin-mac/<command>/`):

```sh
export XBIN_MAC=dev@mini.local                    # the dev user, never ci
native/ios/scripts/mac-remote.sh build            # xcodegen + build Xbin: app-build.log, .xcresult
native/ios/scripts/mac-remote.sh packages         # swift test, on macOS
native/ios/scripts/mac-remote.sh snapshots        # renderer snapshots, package + hosted: the PNGs
native/ios/scripts/mac-remote.sh run --url 'xbin://127.0.0.1:9871/c/apps/counter' --wait 10
                                                  # build (signed to run locally), boot, install,
                                                  # launch, open the link: screen.png + app.log
native/ios/scripts/mac-remote.sh shell            # a shell in the mirror
```

DerivedData stays on the Mac (`~/xbin-remote/derived`), so the second
build is incremental. The Xcode is the scripts' (the newest release one,
`XBIN_XCODE` to pin another); `build` and `run` end with whether the
iPhone Duo code is in. `XBIN_SIM`, `XBIN_XCODE`, `XBIN_SIGNING`,
`XBIN_SWIFT_CONDITIONS`, `XBIN_SIM_GUI=1` (show the simulator on the Mac's
screen), `XBIN_SIM_ENSURE`, `XBIN_E2E_ERASE` and `XBIN_DUO=1` (an iPhone
Duo, see "The iPhone Duo") pass through. Look at the pulled PNGs.

### The UI tests against a real xbind

```sh
native/ios/scripts/mac-remote.sh e2e              # all of XbinUITests
native/ios/scripts/mac-remote.sh e2e --only XbinUITests/XbinE2ETests/test03NativeCounter --keep
```

This starts `e2e-xbind.sh` here — a fresh workspace with
`examples/counter-go` (its `native.js` included) as `apps/counter` and the
scripted fake ACP agent, xbind started as the UI harness starts it: `xbind
--dev --dev-overlay workspace-template --workspace <ws> --listen
127.0.0.1:9871 --external-url http://127.0.0.1:9871` with
`XBIN_AGENT_FAKE=bin/fakeacp XBIN_BIN=bin XBIN_SDK_PATH=sdk` — creates the
admin account `e2e` with a random password (with the owner token from
`<ws>/.xbin/token`, which stays on this box), deletes the `admin`/`admin`
login `--dev` seeds, and waits until the counter's backend answers. The
run's ssh connection carries a reverse tunnel (`-R
127.0.0.1:9871:127.0.0.1:9871`), so the simulator reaches the same origin,
`http://127.0.0.1:9871`; the account's name and password travel on ssh's
stdin, a line each. The password is the only way in from the Mac; without
`--isolate` (`XBIN_E2E_XBIND_ARGS="--isolate --rootfs …"`) its terminals
are shells as you on this box, and `mac-remote.sh` says so. On the Mac,
`XbinUITests` runs on `xbin-e2e` (`XBIN_SIM_ENSURE=<name>` for a simulator
of your own), erased first. `XbinE2ETests`: sign in by Log in → Enter
workspace address → the password (discovery, enrollment and device login
on every run), open the web tile `apps/welcome` from Home's search (its 13 px heading
readable at 1:1), open the native counter and tap +1 (checked on the
server and in the row), type into a terminal on `apps/welcome`, opened
from the tile's long press → New session… → the launcher's Bash (its output — an OSC
title only the shell's arithmetic makes — must reach the navigation bar;
the key row sits right on the software keyboard and its ↑ recalls a
command; back on Home the tile's row counts the shell and its long press
lists it, D128), an agent session with the fake agent (its `echo: …`
answer in the transcript), the viewports (`apps/wide`, a desktop-first
page from `scripts/testdata/e2e-tiles/`, laid out at its 1200 px and
fitted, pinch zoom; `apps/phone` keeps its own viewport) and the key row
docked at the bottom with no software keyboard (test07). A headless
simulator can't attach a hardware keyboard — XCUITest always brings the
software one up — so test07 launches the app with `-XbinNoSoftKeyboard
YES` (Debug builds: the terminal gets an empty input view).
`XbinScreensTests` (D125, D348) seed the account's `layout` pref as the
app writes it (a web screen, `E2E web`, and the mobile screen `E2E screen`
of three tiles beside it: `mode: "mobile"`, parked, each card's place in
`tiles[].mobile`) and clear its old `mobile-screens`, then: Home → the
screen's cards → a tile, a left-edge
swipe back and a right-edge one forward (`E2E.edgeSwipe`: a press at the
edge, dragged, held a moment), a short slow one only peeks — on an iPad
with the workspace agent's column open, one from the screen's edge over
the column leaves the panels (`test01b`, D275); Edit on the grid presses
and drags a card by its bar (`card-grip:<path>`) to another's place, its
corner (`card-resize:<path>`) two rows down, removes one by its badge
(`card-remove:<path>`), Done writes the layout pref and a relaunch shows it
so; + Create tile → the build
chooser → the fake agent answers its prompt in the new tile; a chrome tile
(`tiles/organisations`) in the app's web view through the web ticket's
"Continue as" page; the terminal's keyboard follows a drag down
(`keyboardDismissMode`); the switcher's "Used recently"; and `test09Gallery`
shoots Home, All tiles (with a seeded personal folder), a screen, edit
mode, the create sheet and the chooser, light and dark
(`gallery-<light|dark>-NN-<screen>.png`). The tests find panels by
the bar's identifiers (`panel-back`, `panel-home`), screens by
`screen:<id>`, cards by `card:<path>`, All tiles' folders by
`folder:<context>/<id>`, a tile's row by its path (in the row's
accessibility label: the row shows the name only); a panel not in front is hidden from
accessibility, its web view and terminal included.
`XbinMobileScreensTests` (D348, D349): with web screens only (one the old
app arranged, `E2EServer.seedWebScreensOnly`) Home says "No screens on this
phone yet." (`home-empty`); From a web screen… (`home-from-web`) lists it
marked "Arranged on your phone" and its pick opens a COPY — the old
arrangement's order and sizes, the web screen and the old pref untouched,
checked on the server — with the app's title bars (`card-bar:<path>`);
Edit reorders and resizes it into the layout pref; a relaunch with Debug's
`-XbinUnreachable YES` (every request of the workspace fails as a server
that doesn't answer does) paints Home and the screen from the device with
the Can't connect mark (`failed-mark`; D395: `offline-mark` is the phone's
network only); `apps/slow` (a native view that draws after a minute,
`scripts/testdata/e2e-tiles/slow`) shows the stuck bar (`stuck-bar`,
`stuck-reason`) and never its web page by itself until Open the web page
(`stuck-open-web`); `apps/inner` (`mobile.screens` [orders]) lists Orders
in its long press and opens the panel at `#orders`; a card whose tile was
deleted says when, and until when it can be restored (`test07`, from the
admin's `GET /tiles/deleted`); `test05Gallery`
shoots Home, the grid, edit mode, the name sheet and the list editor
(`mobile-<light|dark>-NN-*.png`).
`XbinConnectionStatusTests` (D395): the mark in Home's header says each
step — Connecting, Signing in, Loading tiles, Loading the rest — held there
by Debug's `-XbinHoldStep connect|signIn|whoami|agent` (signIn: as while the
key signs, D402; once per launch,
before the step's deadline starts, until Connection's `debug-release-step`
or `-XbinHoldSeconds N`), its seconds (`mark-seconds`) beside the word from
5 s on; `-XbinFailStep whoami` fails that step every time ("Can't connect"
and, beside it, `mark-retry` "trying again in N s"; `failed-mark`; the
reason is the title's accessibility value and Home's `home-error` row,
never in the bar) and Connection lists it failed (`refresh-step:<step>`);
test06 and test07 hold the bar to D402's rule: the mark is under the title,
which stands where it stands with none, as wide and as far across, a long
one (its branding title set by `PUT /branding`) too; test08 looks at the
header with the working line MOVING (`-XbinLiveMarks YES`, against
`-XbinUITesting`'s freeze) and compares the icon's and the name's pixels
over 48 pictures; Connection for the e2e workspace (direct, or
through the forwarder with XBIN_E2E_TUNNEL_FORWARD=1) has the last
refresh's steps, live updates (`connection-live`), Try again and Copy
diagnostics; `-XbinTunnelForward YES -XbinHoldTunnel forwarder` has the
transport's words as Connecting's value. The mark is read in one
`XCUIElement.snapshot()`: a retry starting between two reads can't split
it. Screenshots `status-<light|dark>-NN-*.png`.
`XbinSignInPromptTests` (D408): one Touch ID prompt at a time, for the
workspace that is open. A simulator signs with no prompt, so they launch with
`-XbinFakePrompt YES` (Debug builds on a simulator only: `App/Model/
FakePrompt.swift`), a stand-in over the whole app for the sign-ins' prompt
and the app's lock's. It behaves as LocalAuthentication does: a second one
cancels the first, and one that goes away, for whatever reason, makes the
scene active (`AppModel.sceneActive()`, the very function the scene phase
calls: put what the app does on `.active` there, never in XbinApp).
`fake-prompt-confirm` and `fake-prompt-cancel` answer it; `fake-prompts`
lists every one since the launch and whose workspace is in front
(`front=e2e|1 e2e confirmed|2 bob up`: up, confirmed, cancelled, replaced by
the next, left with the app; `lock` for the app's lock). The app has two
workspaces, the e2e xbind under two accounts, and launches with both
sessions gone and push allowed: one prompt for the open one and none after
it, one for the other once it is opened, none after Cancel until Try again
or a return from the background, the lock's first (`-appLock YES`), and six
cold starts that each get theirs. On v0.3.105 test01 fails with prompts
alternating between the two. A simulator can show the system's own prompt
too (how the stand-in was held against it): enroll a face with `xcrun simctl
spawn <udid> notifyutil -s com.apple.BiometricKit.enrollmentChanged 1` and
`-p` the same name, let the code call `LAContext.evaluatePolicy`, and answer
by posting the Darwin notification `com.apple.BiometricKit_Sim.pearl.match`
(`fingerTouch.match` for Touch ID), which a UI test can do itself; the
simulator's key needs none, so the app doesn't ask by itself.
`XbinWidgetTests` (D125, D350): the counter's kit card and its +1, live and
from a kept copy (`-XbinCardsKept YES`); then `apps/cardlab`
(`scripts/testdata/e2e-tiles/cardlab`, a card alone whose `auto` card says
the box it is told and its runtime's starts, holds `ready()` 8 s and
carries a `link` action): its card drawn from its card entry and sized to
its content, its title bar and `open` action opening its web page (at
`#second`), the box at xxxLarge (`scale 1.35 grown 11`, a 2 × 3 card at 5
rows), the link refused in a line (`card-notice`) without cap:open-links
and opening Safari with it (the test grants and takes it back through
`/grants`), and a relaunch's kept card under the working mark (the title
bar's value says "refreshing") adopting its runtime's tree by key — Debug's
`card-mirror:<path>` element reads "1 live", never a second mount.
`XbinCardsGalleryTests` (D350) shoots a mobile screen of the cards xbin
ships — the agent template, the calendar and email examples, the counter,
the coding sandbox, GitHub and messaging bridge templates (made through the API), the starter, the admin
console — light and dark, at the default text size and xxxLarge, top to
bottom (`cards-<light|dark>-<default|large>-NN.png`): pictures to look at,
not a check of any one card.
`XbinTemplateTilesTests` uses the native views the repository ships besides
the agent's and the builtin tiles': `apps/counter`, `apps/email`,
`apps/calendar` (examples/, their real backends, built on first use),
`apps/things` (the starter's `native.example.js` as a tile's `native.js`),
`tiles/admin`, and in its extensions the GitHub, coding-sandbox and messaging
bridge templates. GitHub and the sandboxes have no backend that could run
there, so `e2e-xbind.sh` puts the template's own view files under `tile/` of a
stand-in (`e2e-tiles/gh`, `e2e-tiles/sandboxes`: a `stub.js` that answers their
API from memory). Pictures: `tiles-*.png`, `github-*`, `sandboxes-*`.
`XbinSessionsTests` (D132): a tile's sessions screen — the launcher from
the long press, a Bash tab, `+`, an agent tab beside it, switching and a
tab's End session; then Tools → Live reload & deployments on `apps/wide`
(a static tile: the e2e xbind has no `--isolate`) with a `dev` deployment
the test adds, and — dev assigned a branch the work tree isn't on, live
reload paused — the "Keep dev on <branch> this time" offer confirmed from
its dry run; the test puts the tile back in the zero state; then on
`apps/counter` Tools → Code opens `xbin.json`, Logs shows the backend's
log, and PRs opens a proposal the test files through the API and rejects
it through its confirmation.
`XbinPartitionsTests` (D181) use the workspace's `apps/parted`, a static
tile declaring `"partition": ["user"]` (`scripts/testdata/e2e-tiles/`):
its row's accessibility value carries the partitioned marker's words (and
`apps/welcome`'s doesn't), Settings → Your partitions and the push link
`xbin://<host:port>/xbin/partitions` each open xbind's partitions page in
the app's web view through the web ticket's "Continue as" page, with no
password form and no page-back onto the spent ticket.
`XbinNavigationTests` (D189) use `apps/desk` (a rev-2 `split`) and
`apps/stack` (a rev-1 `nav`): a deep link into a native view, the split's
Back on an iPhone, its sidebar button on an iPad, a second link into the
running view. `XbinAgentNativeTests` (D190) drive the agent template's
native view on `apps/agent` — e2e-xbind.sh makes it from the builtin
template (unpartitioned), its model `fake/fake-chat` through `apps/llm-gw`
from `hack/fakeopenai` (on the port after xbind's; words of the message pick
its script: `hello`, `quick`, `delegate` — a subagent —, `long N`). Each test
empties the e2e account's conversations and schedules and seeds its own
through the agent's API: the list root, a conversation pushed and Back to
the list (an iPad: both columns, the sidebar button), deep links `#c=<id>`
cold and into the running view, New chat → the started conversation in its
place, a subagent's card → the subagent pushed → Back, More → Automations →
a schedule's run pushed → Back, the jump-to-latest pill, and `test06Gallery`
(`agent-<light|dark>-NN-<screen>.png`). `XbinAgentHeadTests` (D413, D414) seed
a conversation with files in directories: its one ⋯, the controls by the
message box, Files as a tree (folded, one list, Select), Settings in a sheet
over the conversation (a value saved by leaving, and by pulling it away), and
`test03Gallery` in light, dark and the largest text
(`head-<light|dark|largest>-NN-<screen>.png`). The agent's data are encrypted
resources: an xbind without gocryptfs holds the tile, so e2e-xbind.sh leaves
it out (the tests skip) unless it finds one (`XBIN_GOCRYPTFS`,
`bin/gocryptfs`, PATH); where fusermount3's setuid can't work (a sandbox with
no_new_privs) `XBIN_E2E_UNSHARE=1` runs xbind in a user and mount namespace
of its own, where FUSE mounts. Every test launches with `-XbinUITesting
YES` (Debug builds): UIKit animations are off and the terminal's cursor
doesn't blink, so the app idles between steps — XCUITest otherwise waited
60 s for "animations complete" after each step with a terminal on screen
(test04 took 1129 s; 157 s now) and after each long press or menu. A test that signs
in on a fresh start can forget what it added: `E2E.forgetFreshWorkspaces`
(a Debug fresh start forgets the previous one's workspaces as Remove does
— test09's two same-server workspaces, left behind, stalled the next
test's native widget).
`XbinDuoBarTests` (D200, D275) walk every screen — Home, a screen and its
edit mode, a web tile and its ⋯, a native tile, a collapsed split's detail
and its list, a terminal tab with the software keyboard up and down and its
⋯, an agent session with and without the keyboard, the switcher, Settings,
the workspace agent, Needs you, an approval, xbind's own page — in the
agent's demo state with five things waiting, and check the bar: the items
that belong there (by identifier or label), each tappable, whole, inside
the window and apart; on an iPhone Duo (the runner's
`SIMULATOR_MODEL_IDENTIFIER` iPhone19,4) every one in the vertical bar at
the side — a Duo whose items sit in a top bar is a build without the Duo
code — nothing there twice, and the agent's button never folded into the
bar's overflow ⋯. Elsewhere the same items are checked in the top bar.
Each screen leaves `duo-NN-<screen>.png` and `.txt`, the bars' items with
their frames as the accessibility tree has them. `test05PushedScreens`
opens, on every device, what a tile pushes over its panel — a collapsed
split's detail (`apps/desk`; an iPad's two columns push nothing), the
agent template's conversation and its subagent (`apps/agent`, where the
xbind has gocryptfs), a rev-1 nav's screen (`apps/stack`) and a window a
web tile opens (`apps/phone`'s Open a window → `apps/wide`) — and checks
Back, the agent's button and, where the bar has room (a Duo, an iPad), the
switcher, none twice (an iPad with the agent's column open too), the
title in view and clear of them, then all again at the largest
accessibility text size (`duo-5N-…`, `duo-6N-…`). On a Duo the system's
vertical bar is a *toolbar* to XCUITest and a panel kept aside keeps its
items in the tree: find Back with `E2E.navBack` and a bar item with
`E2E.barItem` (the hittable one in the window), never through
`navigationBars` or `app.buttons["Workspaces"]` alone.
`XbinWorkspaceAgentTests` (D233; skipped unless the xbind was started with
`XBIN_E2E_WSAGENT=1`, which needs `XBIN_E2E_XBIND_ARGS="--isolate --rootfs
…"` and gocryptfs: e2e-xbind.sh then connects `hack/fakeopenai` as the LLM
connector's upstream, turns workspace agents on for everyone, adds
`apps/note` — a tile with a small backend the agent may write to,
`scripts/testdata/e2e-wsagent-tiles/` — and waits for the e2e account's
agent, which a `--dev` xbind compiles from the checkout the first time; its
`smoke` also checks that approving with the agent's frame token is refused
while the person's session approves) drive the person's workspace agent:
Home's row and the bar's last button on Home, a screen and a tile, the
context chip when opened from a tile; a request filed through the scripted
model (`ws: tile_call …` sent to the agent's own API) → the app-drawn card
→ Review… → the approval sheet, Allow unarmed at first (Debug's
`-XbinAgentArmSeconds` stretches the 600 ms so a test sees it for certain;
it never shortens it) → Allow once → the card settled and the note
changed; Deny; the wider grant's second sheet — Go back first, then
`-XbinAgentGate allow` (Debug: the Face ID gate's answer; `deny` approves
nothing) → the standing approval in Approvals → Take back; a tile
agent's start (the Mode row leading) → its card → Open → the app's agent
screen; Needs you, and Approvals from the agent's bar; the scope, the model
and the context by the message box, a tip and the docs behind it; paused by
the API, and Resume; that the next
request opens on Once with Allow unarmed; that a screen the view pushes
keeps the cards; on an iPad (`XBIN_SIM_ENSURE=xbin-e2e-w2-ipad`) the
trailing column and an approval over it; and `test10Gallery`
(`wsagent-<light|dark>-NN-<screen>.png`). `XbinWorkspaceAgentStatesTests` cover the states and rules those don't.
Demo tests (`…Demo…`, `-XbinAgentDemo`): an admin before setup, turned off
/ no model / locked / older xbin / held, an admin without an agent, an
admin batch with a warned item unticked and a blocked one → Face ID → the
password step (a wrong one, then the right one) → partial results and
Undo, starts in a mode that never asks and in one xbind doesn't vouch for
(danger wording, Deny first), the arming of every widening control, the
spoken label of every control of the grant sheets and their order, and
the sheets at the largest accessibility text size (nothing cut, Deny and
Allow stacked and reachable). Live tests (`…Live…`, the e2e xbind): who
has an agent (an admin who gave another account one; nobody chosen),
the workspace's switch turned while the agent is open, a typed draft
through a pause, an admin batch proposed by the scripted model, applied
and undone, a lost connection (Debug's offline demo cuts the chrome's
requests after a trip to the background), an ask for Preferences that
opens nothing, and a handed-over draft labelled as the page's suggestion.
`test20Gallery`: `wsagent2-<light|dark>-NN-<state>.png`.
`test21DemoBarButtonEverywhere`: the bar's agent button with a count,
paused and before setup, on Home and over a tile — there, tappable, the
size of the bar's other items, inside the window (on a closed iPhone Duo, in the
system's vertical bar: `XBIN_DUO=1`), `wsagent3-<light|dark>-NN-<state>-<where>.png`.
The seeded
conversations use hack/fakeopenai's phrases ("Set the note in <tile> to
…"), so a shot shows a turn a person would read. Not covered: real Face
ID, VoiceOver's own speech (the tests read labels, traits and order), and
an open iPhone Duo (Book, Open: no test can set the pose, see "The iPhone
Duo" below) — a closed one runs every test with `XBIN_DUO=1`.
`XbinWorkspaceAgentParityTests` (D324, the same e2e xbind): a session
compacted by the person's /compact — the summarised turns read again, the
line's second sentence, Show the summary; the composer's "/" palette and
/help drawn with nothing sent — and a tile agent at work: the bar's control,
its sheet, Show in conversation (`parity-<light|dark>-NN-<what>.png`); and
a summarised turn holding an allowed note change and an allowed tile agent
start — the app's own request and session cards drawn quiet there
(`muted`, `parity-<light|dark>-22-quiet-cards.png`).
`XbinWorkspaceAgentFollowupsTests` (D253, demo `followups`: the
start-words corpus): a start's pickers (where each value came from, a pick
of the person's own, another coding agent's defaults and sign-in line, a
bypass mode warned), a follow-up continuing the agent's session or a new one,
messages short, long (Send once its end was in view) and clipped (Show all
first) — the demo holds Send to all of the text as xbind does —, Send from a
Needs you row, Try again; `test05Gallery` shoots each, light and dark
(`followups-<light|dark>-NN-<what>.png`).
`XbinWorkspaceAgentEndTests` (D325; `XBIN_E2E_WSAGENT=1`): two terminals
opened on apps/note through `/ws/term`, the scripted model's `session_end`
→ Needs you's row → the end's sheet (both ticked, one unticked, none) →
"End 1 session" ends exactly that one (xbind's directory, its `ticked`) and
the card says "1 ended, 1 not"; a plan whose second tile was made by hand
first → its card's failure mark and Dismiss → "Dismissed" and the time,
kept across a relaunch; light and dark (`wsend-…`, `wsdismiss-…`).
`XbinAgentReviewTests` (D210) make apps/welcome a git repo (snapshot
diffs need one), have the fake agent's `run:` write 31 files and 12 000
lines, and review the turn on the Agent screen: the card folded, its first
files, a file's diff, next/previous, the list behind Back, the last file
(past the event's patch) from the full-diff route, "Show all", wrap; the
swipes through the diff are timed (`xbin-e2e: swipe …`).
`XbinAgentCommandsTests` (D326) drive xbin's own slash commands in the
Agent tab with the fake agent, light and dark (`cmd-<light|dark>-NN-*.png`):
`/` lists xbin's commands (`slash:xbin:<name>`, the tag in the label) with
the agent's (`slash:agent:<name>`), `/help` is a sheet and nothing reaches
the agent, `/etc/hosts is broken` is a message; `/compact` refused in words
after the fake's `commands review,init` and sent as text once it advertises
it again; `/clear` puts a new fake session in the tab's place (checked on
the server: the old one ended and in `/agent/history`), refused while
`stall` runs, `/stop` stops it; a failed start (the fake's
`~/.fakeacp/start-dies`, written by a `run:`) says xbind's sentence once,
with nobody sending (the session's last status's `why`, D329:
`cmd-*-09-failed-start-nobody-sent`) and with a message sent meanwhile (its
refusal: `cmd-*-06-failed-start`), and /clear's "Starting a new …" line
is gone once that session has ended;
and with the e2e account's own session limit at 1 (`PUT /limits/sessions/
people/e2e`, put back in a teardown) a terminal says "Not started: …" and a
second agent's start the limit's words; with a terminal open beside the
agent (`openTerminal`) and the limit at 1, a /clear's start is refused and
its words stay over the old session's ended line
(`cmd-*-10-clear-start-refused`).
`XbinCodingAgentSettingsTests` (D340) drive Settings → Coding agents and
Sign-ins against the e2e xbind's catalog (xbin's four coding agents and the
fake, which keeps saved sign-ins as Claude Code does): another agent made
the default with one tap and kept across a relaunch; one hidden — the
tile's launcher leaves it out and names it on a line (`agents-hidden-line`)
that opens Settings right on Coding agents, where it is shown again and
the open launcher offers it once more; hiding the default clears it; an
agent's page — its mode (`agent-detail-mode:<id>`; no bypass mode offered),
a model and a setting cleared back to the agent's own; the fake's saved
sign-ins — a pasted key, a second, Make default, Rename, Remove through its
confirmation — each checked on the server through `agent/prefs` and
`agent/signins`; `test05Gallery` (`agents-<light|dark>-NN-<screen>.png`).
Each test puts the account's agent preferences back and removes the
sign-ins it saved. Not covered there: the guided sign-in (the e2e xbind
has no sandbox to run the CLI in), a refused or expired sign-in's mark
(XbinCore's tests hold those states).
`XbinAgentJobsTests` (D346; skipped on an xbind without `/agent/jobs`)
make the e2e account's jobs through the API and drive the tile's
Scheduled list (`apps/welcome`, the sessions screen's Tools → Scheduled):
the rows with xbind's cadence words, the switch on and off and Run now,
each checked on the server, the run's outcome in the job's view (with
`XBIN_E2E_WSAGENT=1`, where xbin Agent's program — the scripted agent,
`XBIN_AGENT_PROGRAM` — runs on the connector, `finished` with the agent's
`echo:` answer); Settings → Coding agents listing every tile's job with
its switch; a proposal an xbin Agent session made through the door (`mcp
schedule_propose …` sent as a prompt) as the card under its call, whose
Enable switches it on in the device's zone (skipped where xbin Agent can't
start on the tile); and `test04Gallery` (`jobs-<light|dark>-NN-*.png`).
Each test removes the account's jobs before and after. e2e-xbind.sh's
`XBIN_AGENT_JOBS_MIN_EVERY` (default `1m`, `XBIN_E2E_JOBS_MIN_EVERY`)
lowers the 15-minute gap for cadences a test schedules.
`XbinTileAgentProgrammeTests` (D342, D344, D345, Copy as Markdown;
xbin Agent's program is the scripted agent, `XBIN_AGENT_PROGRAM`, offered
where the connector serves the account — `XBIN_E2E_WSAGENT=1`): xbin Agent
first in `apps/welcome`'s launcher and the default it starts on, then not
offered with xbind's words once the connector is off for coding agents
(`PUT /llm/config {sessions:{agents:false}}`, put back after); Settings →
Coding agents' xbin Agent row and page, the sub-agent switches and the
admin's turn hold, each checked on the server; Reload held on the
sessions screen while a fake session's steps sleep after a save, and its
Reload now; xbin Agent's `mcp agent_spawn` as cards, the result's line,
the child's tab after its parent's, needs you on both, Open; a copy pasted
back into the composer as the markdown source (`tap-NN-*.png`).
`XbinThemeGalleryTests` shoot the app's own surfaces light and dark
(`theme-<light|dark>-NN-*.png`); its terminal step types `seq 80; clear; …`
and counts the bright-black blocks printed after the `clear` on screen —
SGR 90 in palette 8 (D185), and the output after an erase of the
scrollback in view (D331).
`XbinOnboardingTests` launch the app as a fresh install (Debug builds'
`-XbinFreshStart YES`: no workspace, the saved list untouched): the
Welcome's levels and the help, Install xbin, address → methods →
password, joining with an invite the test makes (spent on the server
afterwards), an unreachable address ("Can't connect"), a code the
workspace never minted ("Code refused"), "Sign in again" replacing its
workspace after the device is removed, and `test10Gallery`: every
onboarding screen in light and dark (`-XbinAppearance`), as
`gallery-<light|dark>-NN-<screen>.png`; `test12PairingGallery` every app
tunnel pairing screen (D204) from Debug builds' `-XbinPairingDemo <state>`
(`ask`, `required`, `connecting`, `sas`, `signingIn`, `declined`,
`expired`, `unreachable`, `limit`: no server or tunnel behind them), as
`gallery-<light|dark>-pairing-NN-<state>.png`. `XbinTunnelTests` (D204,
skipped unless `XBIN_E2E_TUNNEL=1`) mints a pairing link through the
API, pastes it on Log in, reads the phone's code (`pairing-sas`),
confirms it through `POST /api/xbin/devices/pairing/{id}/confirm`, and
uses the workspace through the tunnel — a web tile (the scheme handler),
the native counter, a terminal (`/ws/term`), a chrome tile's "Continue
as" on the forwarder's `127.0.0.1` origin, Settings → Connection, a
background round trip; "They don't" and a pairing-only workspace's
sign-in page too. `test04ResumeInPlace` (D211, #42) leaves the native
counter and then an agent session in front, goes Home for 70 s (or
`XBIN_E2E_SUSPEND` seconds in the runner's environment) and, back without navigating,
needs a +1 and the agent's answer on the same screen within 15–20 s, then
Settings → Connection's diagnostics. `test06SessionOverAndTunnelDown`
(D402) relaunches the paired workspace (`-XbinFreshStart YES -XbinFreshKeep YES`)
with its session gone (`-XbinForgetSessions YES`) and the
tunnel off: Connecting, never "Signing in", the tunnel's reason on Home,
and signed in by itself once it is back. The simulator never reclaims a
suspended app's sockets as a device does (TN2277, iroh #4289), so the test
launches with Debug's `-XbinTunnelEmulateSuspend YES`: coming back, every
forwarder that lived through the background has its listener and
connections killed. A tunnel run's results hold `tunnel.log`, the app's
`xbin-tunnel` lines (ci-uitests.sh reads them off the simulator). Run them with the real sidecar and a relay: `XBIN_E2E_TUNNEL=1
XBIN_IROH=<xbin-iroh> XBIN_IROH_RELAY_BIN=<iroh-relay 1.7> mac-remote.sh e2e
--only XbinUITests/XbinTunnelTests` — e2e-xbind.sh starts `iroh-relay --dev`
on P+2 with a shared token, turns the tunnel on with that custom relay,
and mac-remote.sh carries the relay's port like xbind's, so both iroh
endpoints meet on `http://127.0.0.1:P+2` (UDP never crosses the ssh).
The sidecar builds with `hack/build-xbin-iroh.sh bin` or `cargo build
--release` in `sidecar/xbin-iroh`; the relay is in iroh's GitHub releases
(`iroh-relay-v1.7.0-x86_64-unknown-linux-musl`). While a phone is connected,
`GET /api/xbin/app-tunnel` (or `bx app tunnel`) says which key exchange it has:
X25519MLKEM768, or the app was built with an IrohLib before 2.0.0.
`XBIN_IROH_LOG=debug`
makes the sidecar talkative; the app's Debug builds log `xbin-tunnel …`,
and every build keeps the tunnel's events in memory (`TunnelLog`: Settings
→ Connection → Diagnostics, **Copy diagnostics** — what to ask a device's
owner for). The screenshots land in
`$XBIN_MAC_PULL/e2e/e2e/` (and in `uitests.xcresult`): **look at them**.
XCUITest types with key presses: the software keyboard hides while
`typeText` types and slides back up a moment later, so a control that rides
on the keyboard (the composer's Send) is found at one place and tapped when
the keyboard is back there — the tap presses a key. Tap such a control
with `E2E.tapAfterTyping` (Connect, the agent's Send; the terminal's key
row waits in `keyRowAboveKeyboard`). Where a tap landed is in the
simulator's log (`xcrun simctl spawn <udid> log show`): testmanagerd's
"Synthesizing event … Touch down at x, y".
`typeKey` is a hardware keyboard, plugged in for that press: with the
software keyboard up iOS gives the first ones of a launch (one or two, at
times five) to SpringBoard, not to the app, so a test about ⌘V in a field
starts with `E2E.plugInKeyboard`. On an iPad the last 20 points of a
split's list column are where the system resizes it: swipe a row from
inside.
`XBIN_E2E_AGENT_PARTITION=1` (with `XBIN_E2E_XBIND_ARGS="--isolate
--rootfs …"`, `XBIN_FUSE_OVERLAYFS` and gocryptfs) keeps `apps/agent`
partitioned, as a workspace runs it: the e2e account's conversations live
in its own partition, whose model e2e-xbind.sh sets as the account
(XbinAgentNativeTests test01/test02 passed that way, 2026-10-26, #28).
`XBIN_E2E_TUNNEL_FORWARD=1 mac-remote.sh e2e …` runs the tests with the
app reaching the xbind through its app-tunnel loopback forwarder (D204;
Debug's `-XbinTunnelForward YES`: each workspace on a plain-http address
gets a `TunnelTransport` whose forwarder on `127.0.0.1:<port>` splices to
that address over TCP — no iroh, no xbin layer), so the whole suite checks
the transport refactor, the forwarder and WebKit on a second loopback
origin.
`--keep` leaves the xbind up; `--port` moves it; an xbind the Mac reaches
by itself: `XBIN_E2E_URL=… XBIN_E2E_USER=… XBIN_E2E_PASSWORD=…
mac-remote.sh e2e` (no tunnel; an admin account, the tests make invites).
`e2e-xbind.sh smoke` checks here, over HTTP and `/ws/term`, everything
the tests need of the server; `e2e-xbind.sh invite` makes an invited
account and prints its link. `mac-remote.sh tunnel` holds only the
tunnel, for running the tests from Xcode on the Mac
(`TEST_RUNNER_XBIN_E2E_URL`/`_USER`/`_PASSWORD` in the environment of
`xcodebuild test -scheme XbinUITests`).

Sharing the Mac (learned 2026-09-26, several agents at once):

- **A simulator, a port and a mirror of your own**: `XBIN_SIM_ENSURE=
  xbin-e2e-<you>` (made if missing; the run erases it, never anyone
  else's), `--port` other than 9871, `XBIN_MAC_DIR=xbin-remote-<you>`,
  `XBIN_MAC_PULL` and `XBIN_E2E_DIR` of your own (the latter defaults to
  `/tmp/xbin-e2e`, whose `stop` kills whichever xbind is recorded there).
  `XBIN_E2E_ERASE=0` keeps the simulator's app and workspace between runs.
- **Never switch the checkout under a running e2e xbind.** The `--dev`
  xbind builds tile backends (the workspace agent's, `apps/note`'s, a
  template's) from the checkout it runs in, whenever it (re)builds one,
  and serves the scaffold from it (`--dev-overlay workspace-template`): a
  `git checkout` of another commit while it is up changes what it builds
  and serves under the tests (2026-12-14: 13 tests failed so). To compare
  with another commit, give that commit a worktree of its own (`git
  worktree add`) and an xbind of its own (another `--port`,
  `XBIN_E2E_DIR`, `XBIN_MAC_DIR`), and run its tests from there.
- **A freshly erased simulator needs a moment.** Right after `bootstatus`
  it is still setting itself up, and the first test's first tap could hang
  (an iPad, 2026-10-07). `ci-uitests.sh` therefore warms an erased one up:
  it waits `XBIN_E2E_WARMUP` seconds (an iPad 90 — 30 was not enough for
  an iPad Pro 13" —, else 30; 0 skips it) and opens Settings once before
  the tests.
- **After a failed run, reboot the simulator** (`xcrun simctl shutdown
  <udid>; xcrun simctl boot <udid>`): the next run otherwise often dies
  with "Timed out waiting for AX loaded notification", and xcodebuild then
  waits up to 600 s on `simctl diagnose` (kill that one — it's yours by
  its `--udid`).
- **"Critical process Xbin crashed in (null)" may be someone else's
  crash.** xcodebuild watches crash reports by process *name* for the
  whole Mac user (the session log: "Registering/updating daemon-based
  crash report observer for process names (Xbin)"), so an Xbin crashing
  in another agent's simulator — or the owner's — fails whatever test
  runs in yours, while your app lives on (it ends with the run's
  SIGTERM). Before chasing it, find the pid: `xcrun xcresulttool export
  diagnostics --path uitests.xcresult --output-path <dir>` and grep its
  `Session-*.log` for "Process crashed with pid" (here, without
  xcresulttool: `zstd -dc uitests.xcresult/Data/* | grep -a "Process
  crashed"`). Not your app's pid: not your bug — run again. (2026-09-27:
  Xbins with pids 4638, 7163 and 7305, none of them the run's own app,
  failed test04 and test05 this way.)
- **An e2e run ends when the Mac says so, not when ssh does** (2026-11-16):
  ssh returns only once every forwarded connection has closed, and after
  an iPad pass something on the Mac kept one open to the tunnelled port —
  the run sat for over three hours with no xcodebuild left. `mac-remote.sh
  e2e` now waits for a line its Mac side prints when the command returned
  and then ends its own ssh (`remote_until_done`); `XBIN_E2E_TIMEOUT`
  (default 3600 s) bounds a run that never says it. Give a run you start a
  ceiling of your own too (`timeout 40m mac-remote.sh e2e …`) and never
  wait on one without.
- **The simulators the UI tests run on** (the default is CI's; the rest
  are opt-in, each a simulator of your own):

  | device | how | Xcode | what it adds |
  |---|---|---|---|
  | iPhone 18 Pro, iOS 27.2 | default (`pick-sim.sh`; e2e: `XBIN_SIM_ENSURE=xbin-e2e[-<you>]`) | the scripts' (the newest release: 27.2 since 2026-11-30, D275) | the sheet over the panels, the top bar |
  | iPad Pro 11-inch (M5), iOS 27.2 | `XBIN_SIM_ENSURE=xbin-e2e-<you>-ipad` (made by hand with `simctl create`, on the 27.2 runtime) | the scripts' | the agent's trailing column, sheets as cards |
  | **iPhone Duo, its own iOS 27.2 runtime** | `XBIN_DUO=1` (below) | the scripts' (27.2; before it `Xcode-beta.app`, 27.1) | the system's vertical bar at the side; `XbinDuoBarTests` |
  | iPhone 18 Pro, iOS 27.0 | `XBIN_XCODE=/Applications/Xcode.app` and `XBIN_SIM_ENSURE` naming a simulator on the 27.0 runtime | 27.0 | the app as an iOS 27.0 SDK build has it: no Duo code; a TestFlight build before D275 |

- **The iPhone Duo** (D200; drawn since 2026-11-16). Apple ships it with
  Xcode 27.1 (Xcode 27.1 Release Notes → Simulator, "the iPhone Duo
  Simulator runtime"): the device type `iPhone Duo`
  (`com.apple.CoreSimulator.SimDeviceType.iPhone-Duo`, `iPhone19,4`,
  `minRuntimeVersion` 27.1) comes in `Xcode-beta.app`'s
  `XcodeSystemResources.pkg`, which the admin's `sudo
  DEVELOPER_DIR=/Applications/Xcode-beta.app/Contents/Developer xcodebuild
  -runFirstLaunch` installs into `/Library/Developer/CoreSimulator/Profiles`
  with CoreSimulator 1174.9.2 (done 2026-11-16; Xcode 27.0's runs went on
  passing on it). The iOS 27.1 runtime (24A94401, 7.85 GB, `xcodebuild
  -downloadPlatform iOS` under the beta, as dev) supports that one device
  type. `XBIN_DUO=1 mac-remote.sh e2e|run|build …` makes and uses the
  simulator `xbin-e2e-duo` (`pick-sim.sh` creates it as an iPhone Duo,
  `XBIN_SIM_TYPE`, on the newest runtime that has one; give
  `XBIN_SIM_ENSURE=xbin-e2e-duo-<you>` to keep off another's) and builds
  with an Xcode that has the iOS 27.1 SDK (`ci-pick-xcode.sh --sdk-min 27.1
  --beta`): the scripts' own once it has (Xcode 27.2 — then only the
  simulator differs), until then the beta, with its DerivedData apart
  (`derived-duo/`). The Duo code is in every such build by itself (D275).
  `XBIN_E2E_WARMUP=120` gives its first boot time.
  From iOS 27.2 the Duo has a runtime of its own,
  `com.apple.CoreSimulator.SimRuntime.iOS-27-2-iPhone19-4` (24B91016s,
  "iOS 27.2" as the ordinary 24B8117 is), where CoreSimulator makes an
  "iPhone Duo" for every user: `pick-sim.sh` never picks or creates a Duo by
  its rule (under Xcode 27.2 the rule took that one, 2026-11-30 — an iPhone
  of the newest generation with the shortest name), `XBIN_SIM_TYPE` creates
  it on that runtime, and a Duo made earlier on 27.1 stays there (it says
  so; `xcrun simctl delete` it to move). No command sets a Duo's pose under
  Xcode 27.2 either: `simctl` (`io`, `ui`) and `devicectl device`
  (`orientation`, `settings standby`, `simulate`) have none.
  What it shows: a booted Duo is **closed** — the outer display, 466 × 678
  pt, with the system's vertical bar at the trailing side (the time, the
  signal, then the bar items that prefer it: the workspace switcher, the
  agent's button, at the foot Home's search folded into a button —
  `E2E.findTile` taps it). A screenshot of a closed Duo is the outer
  display (1398 × 2034 px). **Book and Open can't be set from a test**:
  DeviceHub's pose buttons are the only control (Xcode 27.1 has no simctl
  or XCUIDevice call for it; the hinge reaches the runtime as a HID event),
  and DeviceHub needs a GUI login of the simulator's user, which dev on
  this box has not. So `XbinTwoPanes`' halves and the `split`'s
  `ArrangementView` on an open Duo are still undrawn; drawing them needs a
  person at DeviceHub in dev's own GUI session (Screen Sharing as dev).
  `xcrun simctl io <udid> screenConfig --display=<outer> power off` does
  not open it (the inner display stays black).
  Found on a closed Duo (2026-11-16, shots of every workspace-agent
  gallery): the agent's button stays in the vertical bar on Home, screens
  and tiles, in every state (`test21DemoBarButtonEverywhere`); the vertical
  bar is one glyph wide, so Back shows only its chevron there (its name
  spilled out); the grant sheets' trusted bar stops at the vertical bar
  (it hid the time). The agent's sheet stays large there — the grabber's
  tap scrolls the conversation to its top and a drag does not lower it —
  so the tile behind is out of reach while the agent is open (the wider
  grant's sheet does take a medium detent); test10 skips the medium step
  on a side bar.
  Every screen on a closed Duo (2026-11-30, `XbinDuoBarTests`, shots
  `duo-NN-*`): the bar's items are where they belong on Home, a screen,
  web and native tiles, terminals and agent sessions, and the sheets keep
  their own bars (the agent's sheet has Close and its ⋯ in a vertical
  bar of its own). With the software keyboard up the vertical bar has room
  for three places (a terminal) or two (an agent session's composer), and
  the system folds the rest into its ⋯ — it took the agent's button too,
  until `preferVerticalBar(hold:)`: `.highest` (`visibilityPriority`) on
  the agent's button, `.high` on the way back. A screen a native tile pushes (a split's detail)
  had only the system's Back: the app's `XbinPushedChrome` now gives it
  the switcher and the agent's button. A screen's Edit and Done are glyphs
  there (Done's word filled its capsule). `xcrun simctl` of the 27.1 beta
  still has no posture verb: the open and book poses stay unverified.
  What a test must expect on a closed Duo (2026-12-01, D275): a sheet's
  bar *minimizes* as its list scrolls down (iOS 27's bar minimization, the
  system's choice on that screen) and comes back on a scroll the other way
  — Done is not in the tree until then (`E2E.tapSheetDone` drags back a
  little first); a lazy list makes a row only once scrolled to, so a row
  below the fold of the Duo's outer screen is scrolled for before it is
  waited on, and rows are counted as the list is read (a conversation held
  three of four asks at once); a sheet, and a panel's content,
  stop at the vertical bar (394 of 466 pt), so "full width" and "kept
  aside, off screen" are measured against that, not the window; a tap
  at the window's top edge is the status bar's scroll-to-top; and
  `XCUIDevice`'s Home press leaves the app in front — send it away with
  `E2E.toBackground` (Settings in front of it where Home did nothing). In every
  test, a lazy list or a sheet is judged and dragged by its own frame
  (`fuReveal`, `wsScrollTo`), never the window's: an iPad's sheet is a card
  in the middle of the window, which still holds the rows outside it. A
  control is tapped only once it is wholly below a sheet's bar: XCUITest
  calls one under the bar hittable (its hit test passes through the bar's
  empty places), but the bar takes the touch — nothing happens, or Done
  closes the sheet (Needs you on an iPhone 18 Pro: the bar is y 62–131,
  the frame XCUITest gives it 78–184; D275). And
  no test taps an iPad keyboard's own Hide key: it leaves the software
  keyboard minimized for every later test in that simulator (the key row
  docked at the bottom, as with a hardware keyboard) — drag the view down,
  or use the app's Hide keyboard.
  More ways the pose was looked for (2026-11-16, none sets it): `simctl`
  has no posture verb (`help`, `ui`, `io`); `xcrun devicectl device` (it
  sees simulators) only *monitors* the hinge (`motion hinge-angle`) and
  sets orientation; the pose buttons live in DeviceHub's
  `CoreDevicePopDeviceKitExtension` plugin ("Send a commanded angle to the
  device"), with no command line; the runtime has posture override hooks
  (`DevicePoseOverride`, `hingePoseForTestIfNeeded:`) but no documented
  default or launch key; DeviceHub has a URL scheme, but no GUI session
  exists for dev (`launchctl print gui/<uid>`: none).
- **Recording the app** (videos for people, not checks):
  `XBIN_E2E_RECORD=1 mac-remote.sh e2e --only XbinUITests/XbinDuoRecordingTests`
  films the simulator for the whole test run (`simctl io recordVideo`,
  H.264; `XBIN_E2E_RECORD_DISPLAY=LCD` on a closed Duo — unset, simctl
  picks a screen and on a Duo that may be the black inner one), and
  `XbinDuoRecordingTests` (skipped unless `XBIN_E2E_RECORD=1`; the live ones
  need `XBIN_E2E_WSAGENT=1`) mark each clip's start and end in
  `e2e/clips.tsv` after the app is already where the flow starts. Then
  `rec-clips.sh` cuts and transcodes them with macOS's `avconvert`
  (`Preset1280x720`: 880 × 1280 for a closed Duo) into `e2e/clips/`.
  `XBIN_E2E_RECORD_THEMES="light"` records one theme.
  `XBIN_E2E_RECORD_OPEN=1` adds `open-sim-*` clips of the open layout on
  **simulated geometry**: Debug's `-XbinDuoOpenGeometry YES`
  (`DuoOpenGeometry` in `App/Shell/RootView.swift`, Release has none) lays
  the workspace out on the inner screen's 669 × 951 pt at a regular width
  and scales it into the closed Duo's outer screen — the agent in its half
  beside a tile, each with its own vertical bar; sheets still come up on
  the real outer screen, and the composer's text view takes no focus in
  the scaled canvas (the request is sent through the agent's API there).
  Never a test of the layout: say "simulated" wherever these are shown.
- **A link into the running app**: `XCUIApplication.open(url)` relaunches
  the app (a cold start with the link); `XCUIDevice.shared.system.open(url)`
  hands it to the running app as a notification's tap does
  (XbinNavigationTests `openInRunningApp`). The app's Debug builds log
  navigation as `xbin-nav …` (NSLog): `xcrun simctl spawn <udid> log show
  --last 20m --style compact --predicate 'eventMessage CONTAINS "xbin-nav"'`.
- **`--keep` and a second run**: point the second at the kept xbind with
  `XBIN_E2E_URL`/`_USER`/`_PASSWORD` from `$XBIN_E2E_DIR/env` and hold the
  tunnel yourself. Under an ssh ControlMaster `mac-remote.sh tunnel`
  returns at once — the forward lives on the master connection; drop it
  with `ssh -O cancel -R 127.0.0.1:P:127.0.0.1:P <mac>`.

### The workspace agent's chrome (D233)

What the app shows of a person's workspace agent, and where each part is
(docs/workspace-agent.md §In the xbin app is the behaviour; the design is
plans/wsagent/ux.md):

- **XbinCore `Client/Delegation.swift`, `DelegationWords.swift`,
  `AgentBridge.swift`** — xbind's delegation as the app reads it, what the
  chrome says, and what the agent's view may ask. The words are a port of
  `web/agent-chrome-words.js`, held to it by vectors: after changing that
  file run `node native/tools/delegation-words.mjs >
  native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/delegation-words.json`
  and port the change (`make js-test` fails while the vectors are stale,
  `swift test` while the port differs). The vectors hold every shape the
  port decides — the sheets' words, the cards the app draws for `request`
  and `session` nodes (`requestCard`, `changeSetCard`, `sessionCard`,
  `homeStatus`), and what `pageMessage()` makes of a corpus of messages
  (ids, sessions, drafts), which `AgentBridge.decide` must match — so a
  test of the port never writes its own expectations. The design's open choices are
  `AgentChoices`, one place. **`DelegationStartWords.swift`** (`StartWords`,
  D253) is the port of `web/agent-start-words.js` — a start's pickers and
  pick, a continue, a message, the whole-text rule, what an Allow sends
  (`sheetBody`), the rows that wait and Send on a row (`appInPlace`) — held
  to it by `start-words.json` (`node native/tools/delegation-words.mjs
  --start-words > …/Resources/start-words.json`): each start of the corpus
  played step by step through the pickers, as the web's sheet plays it.
  **`DelegationEndWords.swift`** (`EndWords`, D325) ports
  `web/agent-end-words.js` and what the end's sheet sends;
  **`AgentPageCards.swift`** (`PageCards`,
  `PageRoute`, `PageWords`) reads the agent's own record of its cards —
  an end's result, a plan's Dismiss, a tile agent it ended — and ports
  ws/words.js's planLines and Dismiss — both held by `end-words.json`
  (`node native/tools/delegation-words.mjs --end-words > …/Resources/end-words.json`;
  a file of its own: delegation-words.json is at the repository's 1 MiB cap).
- **`App/Model/WorkspaceAgentModel.swift`** (`workspace.agent`) — the state,
  the requests and change sets that wait, the standing approvals; read with
  the device's session, refreshed by the `delegate` events. Every grant
  goes out from here.
- **`App/Shell/AgentChrome.swift`** — the bar button (`PanelBar` adds it
  last, `preferVerticalBar()`), Home's row, the container (`AgentSheet`
  with its detents on a compact width; `XbinTwoPanes` in `WorkspaceView` on
  a regular one) and its bar (D412): Close, Approvals while something is
  pending, the one ⋯ — the view gives the bar its title alone, and is asked
  for its notebook and what it can do (`AgentRuntimeBox.show`) —, the paused
  bar, the states. The bar button is added
  from an overlay AFTER the panel's content, at `.primaryAction`: a bar
  lays its items out in the order their views come, and an ancestor's item
  would land before the panel's own Edit or ⋯.
  **`AgentApproval.swift`**, **`AgentChangeSet.swift`** — the grants; a
  plan's lines as elements, its contents and a card's Details are
  **`AgentPlanPicture.swift`** ("A plan's lines as elements" below);
  **`AgentPanels.swift`** — What my agent did, Preferences, and what is
  always allowed: the second part of Approvals, whose first is Needs you's
  own list held to this agent (`InboxView(approvals:)`);
  **`DocsSheet.swift`**, **`TipLabels.swift`** — an info button's words and
  the page of the docs behind them (D414);
  **`AgentCards.swift`** — the `request` and `session` nodes, drawn from
  xbind. **`App/Tiles/AgentTile.swift`** — the sealed component's native
  view in the container, with the `AgentHost` that answers its asks.
- **The rules a change there must keep**: a sheet is drawn only from what
  xbind answers for an id (never from the tree, never from a message's
  other fields); the agent's text is `AgentReveal` in a labelled quote —
  verbatim, but each character that reorders or hides text drawn as its
  escape, `⟨U+202E⟩` (`DelegationWords.reveal`, pinned to the web's);
  Allow is armed by `AgentArming` (600 ms after the sheet is shown, again
  after the choice changes or the app comes back to the front) and no
  default action allows; Deny left, Allow right, at the bottom; the wider
  grant is a second sheet whose primary button is Go back; while the agent
  is stopped (`DelegationWords.stopRefusal` of the state, or xbind's `409
  {refusal}` — `DelegateOutcome.stopped`) the sheet says why where Allow or
  Apply would be (`AgentDecisionBar.stopped`) and never sends it again;
  `trustedNode`
  and the `agent` caps go only to the component `GET /delegate/state`
  names as the person's agent (`NativeTileRuntime.isAgent`), and only
  while the agent's container shows it.
- **The holder never enters the catalog**: its row is read with
  `GET /components?sealed=1` by `WorkspaceAgentModel.readHolder` alone, so
  Home, search and the switcher never list it; an xbind without
  `/delegate/state` gives no state and no button.
- **What widens is armed like Allow** (`ArmingClock`, `AgentWidening` in
  XbinCore; `.widens(armed:)` in the app): a standing choice, the longer
  duration, Preferences' "Start without asking" and the admin opt-in ON. A
  new control that gives the agent more (a network, other tiles' APIs)
  goes through the same gate; one that gives it less never does. Put
  `.widens`/`.disabled` AFTER `.accessibilityElement(children: .ignore)`:
  inside it, the element VoiceOver reads is not dimmed (a UI test caught
  this).
- **A state the app doesn't know is not actionable**: `DelegateRequest.State`
  and `AdminChangeSet.State` read anything else as `.unknown` — no Allow,
  no Apply, not in Needs you, and `DelegationWords.unknownState`'s line
  ("This app is older than the workspace — open it on the web.").
- **An id from the tile is xbind's shape or nothing** (`DelegateID`): a
  `request` node's and a bridge message's request or change-set id is 24
  lowercase hex digits, a session's a word without dot or slash —
  `XbinTrustedNode.init` and `AgentBridge` both use it, and
  `DelegateRoute.seg` encodes a dot as well. They go into URLs sent with
  the person's session.
- **The view asks for views that change nothing**: `AgentBridge.View` is
  the web chrome's `PAGE_VIEWS` (needs, approvals, activity), pinned by the
  vectors; Preferences opens from the app's ⋯ alone. A draft the view hands
  a tile agent's launcher is labelled with `AgentBridge.draftLabel` until
  the person edits or sends it (`AgentSuggestedDraft`), and a launcher the
  view opened creates no session by itself, even with one coding agent
  there (`AgentLaunch`, `WorkspaceModel.markOpenedByAgentView`): only the
  person's Start does.
- Debug builds' `-XbinAgentGate allow|deny` answers the Face ID gate (a
  simulator has no face); `-XbinAgentArmSeconds N` stretches the arming
  delay (never shortens it); `-XbinAgentDemo <state>` answers the chrome's
  own reads from canned xbind JSON with no network (`App/Model/
  AgentDemo.swift`; states: setup, setup-who, off, nomodel, locked, older,
  held, none, paused, grants, offline, followups, plan, plan-nine, …: the
  file's head has them all) for what a test xbind can't be put
  in — the data is the delegation words' corpus, generated (`node
  native/tools/delegation-words.mjs --demo-swift >
  native/ios/App/Model/AgentDemoData.swift`; `make js-test` fails while it
  is stale); `-XbinAgentDebugAsk prefs|approvals|needs|draft` sends an ask
  as the view would. A Release build has none of them.

### A plan's lines as elements (D471)

- **The model** is XbinCore's `PlanPicture` (`Client/
  DelegationPlanPicture.swift`), a port of `web/agent-plan-picture.js`: a
  line's verb, tile, slot, what was there, what comes, its risks and marks
  in few words, and the plan's contents by tile. After a change there run
  `node native/tools/delegation-words.mjs --plan-pictures >
  native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/plan-pictures.json`
  and port it (`make js-test` fails while the vectors are stale,
  `DelegationPlanPictureTests` while the port differs). The plans are the
  words' own and those of `native/tools/plan-pictures.mjs`, whose lines have
  real arguments for every kind: a new kind, warning or effect of xbind's
  gets a line there. Patterns are NSRegularExpression's with `\z` for the
  web's `$` and `[0-9]` for its `\d`.
- **The view** is `App/Shell/AgentPlanPicture.swift`; `AgentChangeSet.swift`
  lays the cards out. `PlanPicture.details` is what the web shows on hover,
  under the card's info button (`changeset-details-<n>` opens
  `changeset-detail-<n>`); a test holds that all xbind says of a line is on
  the card or in there. The line's one accessibility element is its tick
  (`changeset-tick-<n>`: xbind's whole sentence and warnings); its few words
  are one more (`changeset-marks-<n>`), a warning without few words its own
  (`changeset-warning-<n>`), a line it needs a button
  (`changeset-needs-<n>-<k>`). The contents: `changeset-contents:<tile>` and
  a button a line, `changeset-step-<n>`.
- **UI tests**: `XbinPlanPictureTests` on `-XbinAgentDemo plan-nine` (light,
  dark, the largest text size; pictures `planpicture-*`).

### Screens the workspace agent proposes (D362, D363)

- **The lines** `screen.new`, `screen.layout`, `screen.set` are known kinds
  and newer kinds (`PlanWords`; an Apply names them in `knows`), with the
  web's tags and "Changed a screen as you" in What my agent did. Their
  before and after are xbind's outline: `AgentStateText` (AgentChangeSet.swift)
  draws `DelegationWords.outline` a line a block, each indent as the code
  face's blanks (it scales with Dynamic Type), a long line hanging under its
  own text; each line is `changeset-<before|after>-<n>-<i>`. A note with no
  caps tag of its own is a NOTE (`DelegationWords.note`, the web's
  `noteOf`). A decided plan's card rows (`PageWords.rows`) have their glyphs,
  and a new screen's name, whose and phone as parts — the agent page's
  ws/plan-rows.js says the same. All of it, and the Preferences switch
  (`AgentScreensWords`, `prefs-screens`), is held by `node
  native/tools/screen-words.mjs > …/Resources/screen-words.json` (it reads
  `noteOf` out of web/bx-agent-changes.js; `make js-test` fails while it is
  stale, `ScreenWordsTests` while the port differs).
- **xbind writes the layout** for a line on the person's own screen and
  publishes `prefs` with no writer: Home reloads (`LayoutPref.concernsHome`).
  The app reads the layout with the same `X-Prefs-Writer` as its writes
  (`LayoutPref.get`), so xbind's stale-save rule (docs/protocol/workspace.md
  §Screens a plan writes) counts this app as having seen a line from that
  read on.
- **UI tests**: `XbinWorkspaceAgentScreensTests` (XBIN_E2E_WSAGENT=1; the
  scripted model's `plan_propose`): the review's rows, outline (indents
  measured, also at AccessibilityXXXL) and NOTE, the own lines ticked, an
  org's line unticked with SHARED, one Apply, the phone screen on Home with
  its cards; an Apply made elsewhere while Home shows; the switch.

### The second batch of 2026-12-18 (D364–D372)

- **Tile icons (D369)**: `TileInfo.iconImage`/`iconOwn`; `TileIcon` (XbinCore)
  is web/bx-tile-icon.js's arithmetic (the served size at least the drawn
  pixels, the URL, `ground=night` in dark mode, a sub-path's tile);
  `TilePlate` (App/Shell/TilePlate.swift) draws the picture edge to edge and
  square — the workspace's rule, kept on the phone too: the system's
  home-screen mask is for the app's own icon, and a plate in a list or on a
  card bar is the workspace's mark, never the platform's —, a grey square
  of its size while it loads, dimmed by opacity when switched off, the app's
  glyph only where a row has no `iconImage`. `TileIconCache` keeps pictures
  by their immutable URL (memory and Caches), fetched through
  `WorkspaceAuth`. Placed: Home's search and All tiles rows (20 pt), card
  bars (16 pt; a switched-off card's dimmed), a tile's bar (`TileBarTitle`:
  20 pt beside the name, the plate alone where it is narrow; an iPhone's
  full bar drops the principal item, so a phone's web tile shows none), the
  switcher's Used recently, the inbox's source headings. Debug's
  `-XbinPlateProbe YES` lists what each place drew (`plate-probe`:
  `place:path=ready <px> <day|night>[ dim]`); `XbinTileIconsTests` read it,
  light and dark.
- **Approvals (D372)**: `PermGroup` (XbinAgent) is web/chat/permgroup.js
  (PermGroupTests hold hack/chat-permgroup.test.mjs's cases);
  `AgentPermGroupCard` draws two or more waiting requests where the first
  stands (`perm-group`, `perm-line:<pid>`, `perm-group-allow` whose value is
  `waiting`/`armed`, `-deny`, `-always`), answers each on the existing route;
  a rule's answer reads "allowed by your ‘Always allow’ for ‘…’".
  `XbinAgentApprovalsTests` (the scripted agent's `permset`). The workspace
  agent's own: `DelegationGroup` (XbinCore) is web/agent-group-words.js
  (DelegationGroupTests hold hack/agent-group.test.mjs's cases); the dock's
  Review… opens `AgentGroupSheet` when its request is one of two or more
  tile calls the conversation on screen shows (the agent tree's `request`
  nodes): lines `group-line:<id>`, ticks `group-tick:<id>` (value ticked /
  not ticked / held), `group-open:<id>`, `group-line-deny:<id>`,
  `group-allow` / `group-deny`, `group-always-call`, `group-always-tile:<tile>`
  and its second step (`group-wider-allow`, gated as the single sheet's
  wider grant). Needs you, notifications and the cards still open a request's
  own sheet. `XbinWorkspaceAgentGroupTests` (XBIN_E2E_WSAGENT=1).
- **The transcript (D371)**: a page's `truncatedBy` is the top line's words
  (`KeptWords`, held to web/agent-top.js through js-parity.json's
  `keptWords`); a page's `gap {from, to}` sits before `from`; the loading
  row is grey with the web's words. `XbinAgentLongTests.test02` needs the
  e2e xbind started with `XBIN_TEST_AGENT_RING=80` (it skips otherwise).
- **Why (D365, D366)**: the compact sheet shows "About message …" and the
  message (`TraceOpen.about`, handed by the screen that asked); a failed
  Why is said once with Ask again; the head says New input and missed (the
  source's `cache-miss` findings). `XbinDiagnoseTests.test08` (the workspace
  agent's answer gets an answer), `test09` (the debugger's controls by
  touch).
- **Links (D364)**: links.json (XbinCore's Resources/markdown) is run by
  hack/bx-md.test.mjs and by `MarkdownLinkVectorTests`/`MarkdownLinkRuleTests`.

### Coding agents and sign-ins in Settings (D340)

The app's half of the web's You → Coding agents and You → Sign-ins:

- **XbinCore `Client/CodingAgents.swift`** — `GET /agent/providers`
  (version, hidden, `llm`, `saved`, `savable`), `GET/PUT /agent/prefs`
  and the saved sign-ins as Settings' rows; each row's sign-in state (only
  what the routes report; a refused or expired default `needsYou`); the
  merge patches; what a PUT answered is the state (hiding the default
  leaves none; an xbind that didn't keep `hidden` says so).
  **`Client/SignInsManager.swift`** — `GET /agent/signins` as the manager
  reads it, `whyNot`, the row's facts, the routes (paste, rename, make
  default, remove, the guided sign-in) and what each answer comes to.
  Words are the web's (agent-signins.js, agent-signin-list.js), checked
  against its functions; none has a "·". Read leniently: an xbind before
  D339/D340 sends no version and no hidden.
- **XbinAgent `AgentOffer`, `AgentStartPrefs`** — what a launcher offers
  (the hidden left out, named for the line to Settings; the default
  first) and the web's `startWith` (a new session's saved mode, model and
  settings; never a bypass mode, never on a resume).
- **`App/Model/CodingAgentsModel.swift`** reads and writes with the
  device's session; a change bumps `WorkspaceModel.codingAgentsChanged`,
  which an open launcher and a signed-out session's card follow.
  **`App/Shell/CodingAgentSettings.swift`** — the pages (`SettingsPage`,
  pushed by value on Settings' path so a launcher's line can open Settings
  on Coding agents), the rows in aligned columns, an agent's page, the
  sign-ins sections and the add sheet, `HiddenAgentsLine`.
- The workspace agent's start sheet is drawn from xbind's start-defaults
  as before: hiding is for what a person is offered to start themselves.

### Codex's Sign in with ChatGPT, plan usage and the account (D360)

- **XbinCore `Client/DeviceSignIn.swift`** (the device sign-in's wire and
  words, held to web/agent-signin-device.js, agent-signin-own.js and
  agent-signins.js' `ACCESS_TOKEN_WHO` by `device-words.json`, from
  `native/tools/device-words.mjs`) and **`Client/AgentUsage.swift`** (`GET
  /agent/usage`, `?session=`, the `agent-usage` event as
  `AppEvent.agentUsage`; the words by `usage-words.json`). XbinAgent's
  `LoginNeeded.device` is the status's `login.device`.
- **`App/Agent/AgentDeviceSignIn.swift`** — the signed-out banner (the
  device sign-in first) and its sheet: the page and the code from the
  POST/GET answer alone, read again every 2 s while the sheet is up;
  privacy-sensitive, blurred off-active, copied to this device only, until
  the code expires; the page opened with `openURL` (Safari).
  **`App/Model/AgentUsageModel.swift`** (on `WorkspaceModel.usage`; a 403
  or 404 draws nothing; `said` counts what was said live, so a header shows
  only what its session's agent said), **`App/Agent/AgentUsageHeader.swift`**,
  **`App/Shell/CodingAgentUsage.swift`** (meters, rows, the home login's
  row and Sign out through **`App/Terminal/HiddenShell.swift`**: the CLI's
  logout in a `purpose=signin` shell no tab shows), Show my account's email
  (`UserDefaults` `usage.showEmail`).
- **UI tests**: `XbinPlanUsageTests` on the bundle's xbind (the home's
  `~/.fakeacp/account.json` and `quota.json`, written through
  `E2EServer.shell`, removed after); `XbinCodexSigninTests` on an xbind of
  its own — `XBIN_E2E_FAKE_ARGS="--require-login --codex-auth
  --device-ms=20000 --account=codex" mac-remote.sh e2e --only
  XbinUITests/XbinCodexSigninTests` (the fake Codex-shaped for every
  session: the rest of the bundle doesn't hold there, and each suite skips
  on the other's xbind). Its foreign page and refusal are the home's
  `~/.fakeacp/device.json` (`{"url": …}`, `{"refuse": true}`).

### Switching an open session's sign-in (D361)

- **XbinCore `Client/AgentSigninSwitch.swift`** (`AgentSwitchWords`: the
  web's agent-switch-words.js `switchMenu`, held by `switch-words.json`
  from `native/tools/switch-words.mjs`; plus the app's own words — the
  anchor, a new conversation's question, the web tab's link) and
  `SigninSwitch` (`GET /agent/signins?session=` → `switch`).
- **`App/Agent/AgentSigninSwitch.swift`** — the anchor at the head of the
  usage header's row (`AgentUsageHeader`'s `signin`), the menu (a popover
  under the anchor, clear of the top bar; a sheet on iPhone) as big as what
  it holds — `MenuFit`, measured where it is drawn: the popover as wide as
  its rows' first lines (300–520 pt) and as tall as its content (to 560 pt,
  then it scrolls), the sheet's one detent its content's height — the line
  of a switch that waits for the turn's end, and the restart (both the next
  section's). No menu where the read is refused or fails, or the answer has
  no `switch`.
- **UI tests**: `XbinSigninSwitchTests` on the bundle's xbind (a trusted
  tile of its own, two saved fake tokens, the home's
  `~/.fakeacp/credentials`, the connector; all removed after). test05 (a
  refused sign-in) needs a fake that refuses: `XBIN_E2E_FAKE_ARGS=
  "--require-login"` (it skips otherwise); test03 forces "a new
  conversation" with `-XbinSwitchConversationNew YES` (the fake always
  reopens); test02 runs dark. Each menu shot first checks the fit (`fits`:
  little under the actions, nothing over the anchor). App log lines (DEBUG):
  `xbin-switch` — counts, statuses and the menu's measured sizes.

### A session opened again (docs/protocol/agents.md)

More tiles, another sign-in: the session ends and another takes its place.

- **What waits for the turn's end is xbind's** (`POST …/restart {when:
  "idle"}`, where whoami lists `restart-waits/1`): the screen draws the
  session's `restart` (XbinAgent `RestartWait`: its row, its tail page, its
  `restart` events), whoever asked, and takes it back with `DELETE …/restart`.
  The words are the web's (`RestartWords`, in `switch-words.json`). On an older
  xbind the screen keeps the switch itself, as long as it is there (`ownWait`).
- **`App/Agent/AgentGoesOn.swift`** is the way from one session to the next. The
  feed says which (`AgentSessionFeed.next`: the old one's last word, or the `to`
  of a 404), or the directory does (`TermDirectoryEntry.stands(for:)`: a row's
  `was`). What was said stays until the new one's agent has replayed it; then
  `AgentRows.goOn` puts the new log's rows in the old ones' place, and those that
  are the same keep their name in the list (`SameRows`), so the reader stays where
  they are. A row's `id` is therefore not always its item's: a jump goes to
  `rows.listID(item)`. The view is the same one too: `WorkspaceNav.screen(of:)`,
  `SessionTabs.sync`.
- **UI tests**: `XbinGoesOnTests` on the bundle's xbind, whose scripted agent
  replays what was said (`--persist`). test05 (an agent that lost the
  conversation, by a fresh home) needs `--isolate`. test06 reads the events
  socket on `events-probe`: how often it opened, and how many reloads it had
  missed (docs/protocol/events.md §Missed reloads).

### xbin Agent, the turn hold, sub-agents, Copy as Markdown (D342, D344, D345)

The app's half of the xbin-tile-agent programme (docs/protocol/agents.md,
docs/protocol/runtime.md §Build now and the turn hold, docs/harnesses.md):

- **The default coding agent is xbind's** (D342): `GET /agent/providers`
  rows carry `default`, `connectorOnly`, `hostProgram` (XbinAgent
  `AgentProvider`, XbinCore `CodingAgent`); every launcher — the tile's
  sessions screen, the agent screen, the build chooser — reads the tile's
  rows (`?cwd=&all=1`), opens on the row marked default (`AgentOffer`) and
  says each coding agent that can't start there with xbind's reason
  (`AgentOffer.notOfferedLine`). Settings: xbin Agent's row says Workspace
  models or Not available with the reason, has no sign-ins; the default
  falls back to xbind's row (`CodingAgents.defaultFooter`); versions show
  only where a CLI other than xbin Agent has one (`showsVersions`).
- **Reload held** (D344): XbinCore `TileHold`, `TileBuildResult`,
  `TileHoldWords` (the web's frame-hold.js), the `hold` event
  (`AppEvent.hold`, `WorkspaceEvents.holds(of:)`); `App/Model/
  TileHoldModel.swift`, `App/Shell/Screens/TileHoldBar.swift` — under the
  tabs of the tile's sessions screen and on the tile's agent strip. The
  admin's Builds while an agent works (`agentTurnHold`) and Scheduled jobs
  (`agentJobs`) sit in Settings → Coding agents → This workspace
  (`App/Shell/CodingAgentWorkspace.swift`).
- **Sub-agents** (D345): XbinAgent `Subagent.swift` (`SubagentInfo`,
  `SubagentView`: the port of agent-fold.js `subBlock`) and the reducer's
  `subagent` case (onto the agent_spawn call, else `TranscriptItem
  .subagent`); held to the web by the hand-written corpus
  `Fixtures/xbinsub.json` in agent-parity.mjs. `App/Agent/
  AgentSubagents.swift` draws the card (Open: the child's tab, its screen,
  or — ended — its transcript from history, read-only: `AgentScreen`'s
  `historyID`, also what a 404 on a session falls back to). XbinTerm nests
  a sub-agent's tab, row and past session under its parent
  (`TermDirectory.nested`, `SessionTabs.sync`) and says "needs you" on both
  (`TermDirectory.needs`). XbinCore `Subagents.swift` (subagent-words.js)
  is Settings' block.
- **Copy as Markdown**: XbinRenderer `CopyMarkdownButton` (Copied for
  1.5 s) and `XbinPasteboard.copyMarkdown` (plain text only); a message
  node draws its copy action as that button (`MessageNodeView`, docs/
  native.md); the tile agent's screen copies `AgentWindow
  .markdown(ofMessage:)` (the web's messageText: one ACP message's parts
  joined). No long-press menu on a bubble: it would take text selection
  away (#34); VoiceOver has the copy as the message's action.

### Workflows, forks, sub-agents' figures (D409-D411)

plans/agent-fanout.md §4-§5, the app's part of docs/protocol/agents.md
`tool.call` (`workflow`, `stats`, `fork`):

- **XbinAgent `Workflow.swift`, `WorkflowFigures.swift`** read a workflow's
  view and say it: the port of web/chat/workflow-model.js, held to it by
  `Fixtures/workflow-views.json` and `workflow.json` (agent-parity.mjs writes
  both; `WorkflowTests`, `ParityTests`). A word or a figure that changes on
  the web changes here. Each update carries the whole view, once a second:
  the log keeps the newest alone. **`SubagentCall.swift`**: a crowd (three or
  more started together are a line each), and which cards start open, which
  `AgentRows` applies until the reader says otherwise.
- **`App/Agent/AgentFlow.swift`** (the card), **`AgentFlowParts.swift`** (a
  mark, the cells, an agent's row, a clock), **`AgentFlowSheet.swift`** (every
  agent, one of them, the script, over the transcript). A part is a view on
  plain values, `Equatable`: an update draws the rows that changed and
  nothing else; a time that moves is SwiftUI's own timer text. A new part
  keeps to that, and `test03` counts it.
- **`-XbinAgentPlay <file>`** (Debug, `App/Agent/AgentPlay.swift`) plays a
  session's log from a file in the Agent tab (`xbin://<ws>/agent/play`), each
  event at its time or once a permission is answered; `probe` in the file
  makes the app scroll by itself and say what the updates cost
  (`agent-play-probe`: late frames with and without them, how often each part
  was drawn).
- **Settings**: XbinCore `AgentWorkflowsWords` (web/workflow-words.js, held by
  `workflow-words.json` from `native/tools/workflow-words.mjs`), drawn by
  `WorkflowsSection` where `GET /agent/prefs` has the key `workflows`.
- **UI tests**: `XbinAgentWorkflowTests` plays the fixtures (they are
  resources of the bundle, project.yml); `XbinAgentWorkflowEngineTests` runs a
  workflow on apps/agent and in the workspace agent, whose native views draw
  it with primitives (builtin-templates/agent/native/flow.js), and the fake
  agent's `workflow N`. Shots `flow-*.png`.

### Sessions on several tiles (D441)

- **One type answers "is this session on this tile"**: XbinTerm's
  `SessionTiles` (first, others), asked by every list, badge, strip and
  launcher; `TilePick` is the list of *Add tiles*. Their words, and which
  tiles a permission request is about (XbinAgent's `TilePlace`), are the
  web's web/several.js and several-place.js, held by `node
  native/tools/several-words.mjs` (it writes `several-words.json` and
  `several-places.json`; `make js-test` fails while they are stale).
- **Where each tile stands** (`TileStanding`, `SessionTilesModel`): the
  events since the socket opened, else what xbind says: a build under way in
  `GET /components`, a failure in `GET /tile-build`'s `failed` — an old
  version may be serving, which no listing tells apart. `buildHeard` is
  emptied when the socket opens again.
- **A start the workspace agent asks for** (`SeveralWords`,
  `AgentApprovalTiles.swift`): the rows come from the request as it first
  came, everything else from the request read again for the ticks left
  (`GET …?tiles=`); Allow waits for that answer and until each row's end was
  on screen. Its words and bodies are web/agent-several-words.js's, held by
  `node native/tools/several-start-words.mjs > …/Resources/several-start-words.json`
  (`SeveralStartWordsTests`). The body names the tiles left and says `knows: ["tiles"]`; trusting
  says the bases shown (`seen.trust`). No row and no notification allows one.
- **Trying it**: `-XbinAgentDemo several` (AgentDemoSeveral.swift; with
  `-XbinAgentDemoReadFails YES` the first read for fewer tiles is refused): six
  tiles, one more for a running session, a plan's line, each held as xbind
  holds it.
- **UI tests**: `XbinSeveralTilesTests` (test06, the home question, needs
  `XBIN_E2E_XBIND_ARGS="--isolate --rootfs …"`), `XbinSeveralTilesStatesTests`
  (five tiles in five states the app never heard of, fifty tiles, a group of
  requests, a picture two tiles have), `XbinSeveralApprovalTests` (the demo),
  `XbinSeveralApprovalLiveTests` (`XBIN_E2E_WSAGENT=1`).

### Scheduled tile-agent jobs (D346)

The app's half of docs/agent-jobs.md (the web's agent-jobs.js,
bx-agent-jobs.js, agent-job-card.js):

- **XbinCore `Client/AgentJobs.swift`** — `AgentJob`, `AgentJobRun`,
  `AgentJobList` (`GET /agent/jobs`: the jobs, the workspace's switch, the
  limits in xbind's words), `AgentJobsEvent` (the `agent-jobs` event), the
  routes (`AgentJobRoute`: on with the device's IANA zone; PATCH sends only
  what changed), `AgentJobDraft`, the proposal a `schedule_propose` call
  names (`AgentJobs.proposal`), the push link `agent-jobs/<id>` (`DeepLink
  .agentJob`) and collapse ids, and `AgentJobWords` — the web's words, its
  `when` and `firstLines`, the admin's `agentJobs` row. The cadence's
  words (`every`) and `next` are xbind's: nothing parses cron.
  `AgentJobsTests` port hack/agent-jobs.test.mjs's cases.
- **`App/Model/AgentJobsModel.swift`** — one tile's jobs or all of the
  person's, read and changed with the device's session (the person's own
  acts: on/off, Run now, Save, New job, Remove); `AgentJobCardModel` (one
  proposal); both follow `WorkspaceEvents.agentJobs()` (each `agent-jobs`
  event, nil after a reconnect).
- **`App/Shell/Screens/AgentJobs.swift`** — `TileScheduledView` (the
  tile's Scheduled list), `PersonJobsSection`/`PersonJobsView` (Settings ›
  Coding agents), `AgentJobRow`, `AgentJobProposalCard` (under the call in
  the Agent screen's transcript: Enable, one tap). **`AgentJobEditor.swift`**
  — `AgentJobView` (the job: notes, fields, Save, Remove, last runs, each
  opening its session) in `AgentJobSheet`, and the new job's form.

### The notification inbox (D347, D438)

The app's half of docs/protocol/notifications.md and native/spec/push.md
§2.2, §2.4, §4 — all of it only where the workspace lists `inbox/1`. With
`inbox/2` (`InboxModel.stands`) a row that isn't quiet stands on the phones
until it is done or put away here; with `inbox/1` alone the app is what it
was (opening one ends it, a swipe says nothing):

- **XbinCore `Client/Inbox.swift`** — the rows, counts, pages, the sweep's
  answer, the `notifications` event (`AppEvent.notifications`), selectors and
  routes (`InboxRoute`), the preferences, and `InboxMirror`: the live rows
  reconciled by `seq` as the web's inbox-model.js does (a `reset` is a fresh
  list). **`Client/InboxNotice.swift`** — what a push's row fields draw
  (`InboxNotice`: interruption level, thread, subtitle), the places links
  name (`InboxPlace`) and the banner rule (`InboxPresence`: the very
  conversation, session, job or page), how one that arrives in front is
  presented, which delivered notifications a sweep takes back
  (`InboxSweepRule`), the clearing push (`InboxClear`), the badge
  (`InboxBadge`: the phones' own count), the section's three parts
  (`InboxList`: Needs you, Take note, Quiet, as the web's) and words. `PushPayload` reads
  `id`, `level`, `group`, `badge`, `count`, `person`, `picture`, `icon`.
  `InboxTests` hold all of it, against push-vectors.json too.
- **Put away on the phone: XbinCore `Client/PhoneAlerts.swift`** — iOS tells
  of an alert swiped away by its category's `customDismissAction`
  (`NoticeCategories.make`: every category is made there), but of one alone
  of a stack. `AlertLedger` is the book of the alerts this phone was handed
  (the extension's numbered ring, what the app finds in Notification Center)
  that `App/Push/PhoneAlerts.swift` compares at every run. **Whatever takes an
  alert off the phone goes through `PhoneAlerts.takeBack` or `.left`**, never
  `removeDeliveredNotifications` itself: what is missing and wasn't said there
  is the person's dismissal, told to xbind and taken off the badge.
  `PhoneAlertsTests` hold every way one can go for another reason.
- **Pictures: XbinCore `Client/NoticePicture.swift`**, `Shared/
  NoticePictures.swift` (decode, the attachment, a person's message) and
  `Shared/NoticeFetch.swift`, the extension's one request — the only file of
  its that may name URLSession (store-check.py). native/tools/app-check runs
  it against a server that redirects, never ends, says nothing
  (`NoticeFetchTests`). **Communication Notifications** is enabled on the App
  ID `dev.xbin.app` alone (2026-12-28); `Support/Xbin.entitlements` and
  `NSUserActivityTypes` carry it, and store-check holds the two together.
- **`Shared/PushDraw.swift`** — what the extension draws (and the app's
  Debug in-app draw): AgentNoticeDraw's kinds, then the row's level, thread,
  subtitle, `nid` and badge (`AgentNoticeStore`'s inbox adjust).
- **`App/Model/InboxModel.swift`** — one workspace's inbox
  (`WorkspaceModel.inbox`): the sweep, the event, open/read/dismiss/restore,
  History, the caps; `InboxPlaces` (a surface as a place: a native view's
  live `location.hash`); `AppModel.isAt`. **`App/Push/InboxNotifications.swift`**
  — what was put away here is told, after each sweep the alerts of what ended
  go and the badge is set; a tap's open; `inbox.clear`; the badge per
  workspace, whose last count stands while nothing could be read.
- **`App/Shell/InboxSection.swift`** (Needs you's Notifications, History) and
  **`InboxPrefsView.swift`** (Settings › Notifications › Sources: the caps,
  unmute, quiet hours as stored).
- **Debug hooks**: `-XbinDrawPushInApp` draws every sealed push with
  PushDraw (any kind, not only the agent's); `-XbinInboxProbe YES` puts an
  element `inbox-probe` over each window whose label lists the delivered
  notifications (`title|thread|level|nid`, and `drawn=<title>|<n>|<subtitle>|<badge>`,
  `<n>` the pictures at its end, `-` no badge) and `badge=<n>`: Springboard says
  neither a thread nor an interruption level. `-XbinUnreachable YES` is a
  phone with no connection, `-XbinPictureAddress <origin>` where a picture is
  fetched instead of at the workspace. A simulator (iOS 27.0) draws no
  thumbnail of a picture at an alert's end (SpringBoard's log: "Was unable to
  generate thumbnail"): `drawn=` says it was attached; a person's avatar it
  draws. Nor does it wake the app for a stack cleared.
- **UI tests**: `XbinInboxTests` (`XBIN_E2E_PUSH=1` for the push ones; the
  section and caps run without): `mac-remote.sh e2e --only
  XbinUITests/XbinInboxTests` with `XBIN_E2E_PUSH=1` and the agent template
  (gocryptfs). The rows are made as a tile's frontend makes them (a frame
  token of `apps/agent` or `apps/welcome`, `POST /api/xbin/notify`) and read
  as the web reads them: the test's sign-in is the `web` surface, the app's
  the `app`, and a row's `away` says which put it away.

### The images an agent read (D398, D416)

docs/protocol/agents.md §Images a call answered with, the app's part:

- **XbinAgent `Pictures.swift`** — a picture never stays in the log. Every
  read asks `images=ref`, so an event names it: a `ToolImage` is its facts and
  a `PictureRef`. An older xbind sends the base64: as the transcript folds the
  event it is taken out (`AgentEvent.lifted`), type and size read from the
  bytes, never from `mimeType`.
- **`PictureLoader.swift`** — what is drawn is fetched: a box asks for a copy
  as wide as it draws the picture (`need`; 512 pixels at most, which is about
  35 KB of a large screenshot), three at a time, when a lazy list makes it
  near the view, and gives it up when it leaves. The picture itself is read
  for the large view alone. A session that ended meanwhile is read from its
  history. A loader belongs to one conversation's screen
  (`AgentMediaModel.pictures`) and everything it fetched goes with it.
- **What lies on the phone**: bytes over 32 KB are files in the process's
  temporary directory (`PictureStore`: 256 MB at most, the oldest go first,
  protected while the phone is locked), deleted with their last reference and
  swept at launch. No URL cache, nothing in `WorkspaceCacheDir`.
- **Boxes first**: a picture's box is made from the size its event tells, and
  `PictureView` takes the box it is given: nothing moves when it comes. A size
  that isn't known is a fixed box that stays.
- **`Media.swift`**
  — the port of web/chat/media-model.js (the words, `pathOf`, `tileFile`,
  `mediaOf`, `Shelf`), held to it by js-parity.json's `media` section:
  regenerate it when that module changes.
- **`App/Agent/AgentPictures.swift`** — drawing: ImageIO decodes to the
  pixels of the box, off the main thread, two at a time, into a cache of
  32 MB; the large view at most 4096 px on its long side, one at a time; a
  picture of more than 64 million pixels is refused before it is decoded.
  `ZoomPicture` is the zooming scroll view. **`AgentMedia.swift`** — the
  session's images (`AgentMediaModel`: the shelf, Load older, the sub-agents'
  own sessions, the file as it is now), the row's thumbnail (`ToolCardView`'s
  `trailing`), the card, Recent media, Go to the call. **`AgentLargeMedia.swift`**
  — the large view: the best copy there is, enlarged, at once; the picture in
  its place when it came, its progress a line along the top; the copies of the
  two beside it meanwhile.
- **The agent template's native view** draws a call's `images` with the
  vocabulary there is (`builtin-templates/agent/native/media.js`).
- **UI tests**: `XbinAgentMediaTests` over the fake agent's `media` scripts
  (`sdk/acp/acptest/media.go`), and apps/agent (test05). Debug's
  `-XbinMediaMemory YES` puts the app's `phys_footprint` and its peak in a
  1 pt element (`media-memory`), which test03 reads over thirty 2 MB
  pictures. Shots `media-<light|dark>-NN-*.png`.

### A long conversation on a slow link (D416)

plans/agent-light-loading.md §4, the app's part:

- **`App/Agent/AgentScreenLoad.swift`** — what the agent screen asks for, and
  in which order: the conversation's last page (60 events or 128 KB) alone,
  the rest of the screen once it is drawn, together. Put nothing before it.
- **One live source**: a conversation reads its own follow stream
  (`AgentSessionFeed`); the app's `/ws/events` asks `skip=session`
  (`EventsRoute.query`) and only says that something may have been missed.
- **`XbinAgentSlowLinkTests`** — over the fake agent's `workday 40`
  (sdk/acp/acptest/workday.go). Debug's `-XbinCopyDelay <ms>` and
  `-XbinWholeDelay <ms>` (`AgentProbes.swift`) keep a picture's copy, or the
  picture itself, on its way, so a test compares the screen before and after;
  `agent-pictures` says what was fetched, `agent-window` ends with the ms from
  the screen to its last row. No test holds a time.
- **To measure**: `e2e-xbind.sh start --port P` with `--external-url
  http://127.0.0.1:Q` in `XBIN_E2E_XBIND_ARGS`, `go run ./hack/demo/latency
  -listen 127.0.0.1:Q -to 127.0.0.1:P -delay 60ms -kbit 1500`, then
  `mac-remote.sh e2e --only XbinUITests/XbinAgentSlowLinkTests` with
  `XBIN_E2E_URL=http://127.0.0.1:Q` and the account of `<dir>/env`. test01
  writes what it took to `slowlink.txt` beside its pictures.

### A conversation's list, and a tile's tabs (D424, D425)

`XbinUxStepsTests` and `XbinUxTabsTests`, on `apps/ux-steps`, whose turns stream
from its Go backend; the same tile drives the reference renderer in
`hack/xb-steps.test.mjs`. `XBIN_E2E_APPLOG=xbin-` brings the app's own words
(`xbin-nav`, `xbin-emit`) back beside the results. Measured there on iOS 27.2:

- `ScrollGeometry.containerSize` is what is clear of the bars, and
  `contentOffset` counts from under the top one: with a navigation bar and a
  composer a list at its end is 116 points short by the two alone. Ask
  `clearTop` and `clearBottom` (Chat/Transcript.swift).
- `defaultScrollAnchor` without a role has the last word over one with a role:
  give each role its own. And a list that opened at its end goes back there with
  the next update until a finger has scrolled it, whatever its anchors say: what
  a person tapped is held by its own view (Chat/FoldKeeper.swift).
- Only the tab in front is in the tree. `XbinTreeModel` keeps the nodes of the
  others (`park`), so a list has its place when one comes back; they take no event.
- The navigation bar follows the scroll view of the screen it is over, and over a
  TabView it finds none: `TabScrolls` (BarTabs.swift) names the tab's list, else a
  large title neither shows on the second tab nor goes by. A `searchable` there
  lies at the foot, under the tabs: a phone's is the list's first row, which
  attaches the system's as it opens; an iPad's is a button of the bar. Setting
  `isPresented` as it is attached doesn't open it reliably: `SearchOpener` makes
  the bar's `UISearchController` active, and `BarTabsTests` opens it 20 times.

### The notification diagnostics (D394)

plans/push-diagnostics.md's app part; native/spec/push.md §4.3:

- **XbinCore `Client/PushDiagnostics.swift`** — the permission and its parts
  (`PushPermission`), each step's last attempt (`PushStep`, `PushSteps`),
  `GET /push/status` and `GET /devices/push` read alike
  (`PushServerStatus`), the status line (`PushStatusLine.decide`: the first
  thing wrong), the test's answer (`PushTestAnswer`: each phone's words, a
  409's by its `code`), the words, and Copy diagnostics' text
  (`PushDiagnosticsReport`: a token or handle as its first 8 characters).
  **`Client/PushReceipts.swift`** — the received record (`PushReceipt`, the
  ring of 50 `PushReceiptLog`, `PushReceivedRow`: one row per notification,
  its last outcome) and `PushOpener.openReporting` (why a push didn't
  open). `PushDiagnosticsTests` hold all of it.
- **`Shared/PushReceived.swift`** (the app and the extension) — the record
  in the shared Keychain group, one item per writer (`nse`, `app`), and
  `PushUnseal` (the extension's opening, with its reason; Debug's in-app
  draw uses it). **`Shared/PushSecret.swift`** — the secrets of a workspace
  in the push key ring, when the app makes another (`PushManager.
  maintainSecret`) and how many it keeps (native/spec/push.md §1.1).
  **`App/Push/PushDiagnostics.swift`** — the permission read
  (every start, foreground and Settings visit), `cameToFront` (Apple asked
  again once allowed), Apple's refusal kept, Register again, the app's
  receipts (`here`, `removed`, `opened`, `dismissed`). **`App/Model/PushHealth.swift`** —
  what is kept and shown; **`App/Shell/NotificationDiagnosticsView.swift`** —
  the section's first rows and the Diagnostics screen.
- **Debug hook**: `-XbinPushPermission denied|notDetermined|authorized|…`
  is the system's permission as the app reads it (and no permission alert):
  a simulator's can't be scripted.
- **UI tests**: `XbinPushDiagnosticsTests` (`XBIN_E2E_PUSH=1` for all but
  test01): not allowed, off for the workspace (the admin's `DELETE
  /push/config`, put back; the line at the top of Needs you, the admin's
  Turn on, then no line), on with the test's answer and the test push in
  Received, a row its tile says is done listed as taken back; light and dark
  (`pd-<light|dark>-NN-*.png`). They read xbind's words from `GET
  /push/status` when it answers, and expect an older xbind's shapes when it
  doesn't.

### The workspace agent away from the app (D241)

What plans/wsagent/ios-stage2.md built, and where (the rules of the
section above hold for all of it):

- **XbinCore `Client/AgentNotice.swift`** — a payload's `agent` member
  (`AgentNoticeData`), the action matrix (`AgentNotice.category`: Allow once
  needs xbind's `offer` AND `AgentNotice.eligible`, the app's own check of
  the same fields, AND the person's setting), the text the extension draws
  from those fields (`content`: the call in full only where eligible,
  xbind's sentence otherwise, the agent's question quoted below xbind's
  title, all revealed), the check an action runs (`AgentNoticeDecision.verify`:
  as shown, still waiting, the setting on now — unreachable sends nothing),
  the follow-ups' words, the sweep and the badge; `AgentRoute` and
  `DeepLink.workspaceAgent` (`xbin/agent#r=` `cs=` `ts=` `c=` `needs`
  `first`: stage 1's app reads them as the agent page, an older one as the
  workspace). **The tests name the security rules** (`AgentNoticeTests`:
  words never make an action, both checks needed, hidden characters, wider
  shapes, every changed field, the setting at action time, a reply is a
  message).
- **`NotificationService`** draws the agent kinds through it; it holds the
  push keys and reads the settings (`Shared/AgentNoticeStore.swift`, the
  shared Keychain group: per workspace `AgentNotifyPrefs` and the last
  count) — no session, no device key.
- **`App/Push/AgentNotifications.swift`** — the categories (every action
  `.authenticationRequired`; Allow once and Deny never `.foreground`), the
  actions (re-read with `WorkspaceAgentModel.readForNotice`, then
  `DelegateRoute.approveFromNotification` / `denyFromNotification` /
  `rejectFromNotification` — `via: "notification"`), the follow-ups (same
  identifier: they replace the notification acted on; Retry carries the
  shown fields again), Reply (`WorkspaceAgentModel.message`: `POST
  /api/<holder>/runs/<conversation>/message`), the background `agent.clear`
  (`PushOpen`, the extension's opening rule in the app), the sweep on every
  foreground and refresh, the badge (`setBadgeCount`, the NSE's
  `content.badge`), `BGAppRefreshTask`.
- **The app's lock and the device** (review finding 2): `.authenticationRequired`
  asks nothing on an unlocked phone or one without a passcode. So under
  "Require Face ID to open" (copied into the shared settings as
  `AgentNoticeStore` `@device`, at every launch and change) notifications
  offer Review…/Open only, Allow once is never offered without a passcode
  (`LAContext.canEvaluatePolicy(.deviceOwnerAuthentication)`), and
  `AgentNoticeGate` refuses at action time — the app's lock, no passcode, no
  protected data (a Watch, a locked phone) — whatever an old category offered.
- **A notification's response** (`AppDelegate.userNotificationCenter(_:didReceive:withCompletionHandler:)`)
  hands its completion back on the main thread (`MainThreadCompletion`):
  for an action that leaves the app in the background UIKit snapshots the
  app when it is called, and the `async` form of the method resumes off the
  main thread — an uncaught exception after the action's effect, seen only
  in the simulator's log. `XbinWorkspaceAgentNotifyTests` checks the app
  still runs after Allow once, Deny and Reply.
- **The router** is `SceneModel.openAgent(_:in:)` (a cold start's link waits
  in `AppModel.register`); the approval sheet says where a settled request
  was decided (`AgentNotifications.placeOf`, `AgentNoticeWords.decidedWhere`).
- **The Live Activity**: XbinAgent `WorkspaceAgentActivity.swift` (state,
  attributes, policy, words), `Widgets/WorkspaceAgentActivityWidget.swift`,
  `App/Push/AgentLiveActivity.swift` (one card per workspace from
  `WorkspaceAgentModel.cardCounts`, Observation-tracked; its token as
  `{agent: true}`, its push-to-start as `agentStartHandle` from
  `PushManager.maintainAgentStart`, only with an xbind listing
  `agent-activity/1`).
- **Settings**: `App/Shell/AgentNotifySettings.swift` (Settings → the
  workspace, and the agent's Preferences); the registration's kinds follow
  (`AgentNotifyPrefs.kinds`).
- **Dictation** (any tile whose composer has `dictate`, D426; the person's
  agent's without asking): who is heard and who is told is `DictationDesk`
  (XbinRendererModel, `DictationTests`), the engine and the room
  `App/Tiles/Dictation.swift`, what a composer sees `XbinDictation`. It hears
  only while its tile is in front (`TileFront.isOpen`). A simulator recognizes
  nothing: a Debug build's `-XbinDictates "words | after a pause"` plays them
  (`XbinUxBoxTests` test02, test03). **The agent's suggestions**:
  `XbinServices.suggestionsLabel`, given only to the person's agent's view
  (`NativeTileRuntime.services`).
- **Handoff**: `HandoffActivity.fill(…, agent:)` → `/xbin/agent`;
  `HandoffLink.agentLink` maps a web URL handed to the app.
- **Debug hooks**: `-XbinAgentNotice request:<id>|changeset:<id>|ask:<conv>|done:<conv>`
  (`-XbinAgentNoticeDelay N`) posts the notification such a push makes, drawn
  by the same `AgentNotice` (a simulator gets no push sealed to the
  install's key); `-XbinAgentAllowOnce YES` turns Allow once on for the first
  workspace; `-XbinAgentCardDemo running|waiting|paused|idle` starts the card
  in that state. `XbinWorkspaceAgentNotifyTests` drives them in Springboard.
  Its test01 takes the real path instead (review finding 8; `XBIN_E2E_PUSH=1`
  for `mac-remote.sh e2e`): e2e-xbind.sh runs the real relay with
  `-spool-dir` (relay/README.md) and turns xbind's push on with it; the app
  registers through it (`-pushRelay`, and `-XbinFakeAPNsToken` where the
  Mac can't reach Apple for a token); what xbind sends — sealed to the
  install's key — is spooled, and mac-remote.sh hands each file to the
  simulator (`sim-push.sh` → `xcrun simctl push`). `simctl push` doesn't wake
  the Notification Service Extension, so `-XbinDrawPushInApp` has the app,
  in front, open the sealed push (`PushOpen`, the extension's rule) and draw
  it with the extension's own code (`Shared/AgentNoticeDraw.swift`) — the
  extension's class around it is all a device adds.
- **Stub checks**: widget-stubcheck covers `App/Push` (with
  `Shared/AgentNoticeStore.swift`, UserNotifications and BackgroundTasks
  stubs), app-stubcheck `App/Shell` and `App/Tiles/Dictation.swift` (Speech and
  AVFoundation stubs). `NotificationService` and `XbinApp.swift` are type-checked
  only by a real build (`mac-remote.sh build`).

### Footage (the promo video, the website)

```sh
PORT=9400 DEMO_DIR=/tmp/me/set hack/demo/up.sh --isolate     # the film set (Larkspan), sandboxed
XBIN_MAC=dev@mini XBIN_E2E_SET=/tmp/me/set/ws FOOTAGE_AGENT=claude \
  native/ios/scripts/footage.sh --out ~/buxon/.film-media/ios   # [--appearance dark] [--name N]
XBIN_MAC=dev@mini native/ios/scripts/footage.sh clean   # its Mac tree (xbin-footage/) and simulator, gone
```

Footage is of the demo film set (`hack/demo/README.md`): `XBIN_E2E_SET`
names its workspace, and footage.sh signs in as the set's phone persona
(Maya Okafor) with the set's random password — and refuses to tunnel a set
that runs without `--isolate` (its terminals would be shells on this box).
It refuses the walk's default agent, the scripted test one (`fake`), unless
`FOOTAGE_ALLOW_FAKE=1` (a test take, never footage). The Mac's results land
in `…/footage/raw/` (replaced by each run, never by a failed one) and the
named take in `--out` (default `…/footage/takes/`).

`simctl io <udid> recordVideo` records a simulator while a walk through the
app runs with UIKit's animations on: Home → a screen → the native counter
(+1 twice) → a terminal (`ls`) → an agent (a prompt and its answer), a beat
on each. Without a set it starts the xbind here like `e2e` (`e2e-xbind.sh`,
port 9871, its own `XBIN_E2E_DIR`) and tunnels it, dressed as the film
set's company (`hack/demo/company.json`: its branding and mark, the phone
persona's name, the calendar example with a day of meetings, a prompt and
terminal title that name the person and the tile, not this box; the UI
tests' fixture tiles gone); it builds in its own
`XBIN_MAC_DIR=xbin-footage`, and films the simulator `xbin-e2e-footage`
(erased, US English, status bar at 9:41). Out come the clip, a 60 fps copy,
a cue sheet (each step's second in the clip) and a full-size still at each
beat. A run takes about four and a half minutes once the Mac has built the
app (the xbind and its backends, the simulator's erase and two boots, the
sign-in, the walk); the first build adds about three. The script's header
lists the knobs. The walk itself is `UITests/XbinFootageTests.swift`, which
is not committed: footage.sh needs a copy in the tree, and it skips without
`FOOTAGE=1`.

What the first takes taught (2026-10-02, Xcode 27.0, iOS 27.0):

- **Recording needs no screen.** It ran from an ssh session (`launchctl
  managername`: Background); no Simulator or DeviceHub window. (The dev
  user also had a console login then, the owner's; the CI user's runner
  boots simulators with none.) H.264 at the display's pixels — 1206×2622 on
  an iPhone 18 Pro — and a frame only when the screen changes: about 22
  fps on average over a take, 60 in an animation, none while it stands
  still.
- **"Recording started" on stderr is the first frame; SIGINT ends it**, and
  simctl finalizes the file before it exits. A background job of a script
  ignores SIGINT: footage.sh resets it before simctl starts.
- **The file trips ffmpeg**: large composition offsets (and a duplicated
  timestamp) make it fall back to decode times, and frames land seconds out
  of place. `-fflags +igndts` keeps the real ones; the 60 fps copy is made
  so, for editors that want a constant rate.
- **A simulator takes the Mac's region**: here en_PL, a 24-hour "09:41" and
  a Polish keyboard beside the English one. footage.sh sets en_US and boots
  again.
- **XCUITest is the slow part.** Without `-XbinUITesting` every step waits
  for animations to end, which a terminal's blinking cursor never does (60 s
  a step); every query snapshots the app (about a second here). The walk
  replaces XCUIApplicationProcess's private quiescence wait, taps at points
  read from one snapshot once an element's frame holds still (a panel still
  sliding moves it — a tap at its first frame opened the next card over),
  and types on the software keyboard's keys in one synthesized event
  (XCPointerEventPath, private too) — `typeText` slides the keyboard away
  and back, and a tap per key took a second. The clip runs 65–90 s, with
  a few still stretches an editor cuts (the agent's session starting).
- **The app holds the tunnel.** ssh doesn't end while a forwarded
  connection is open, and the app's sockets are: the walk quits it, and
  footage.sh shuts the simulator down after.
- **The Home Screen shows the test runner's icon** (`XbinUITests-Runner`),
  so the clip starts in the app, not on the springboard.

What read as a test fixture in the first takes (2026-10-02: the e2e xbind,
dressed as another company, and the fake agent): the launcher's "Fake agent
(tests)" box, the tab "fake: …", the author "fakeacp" and its scripted
answer, a counter at 26. Those takes are gone; footage.sh now films the
film set and refuses the fake agent. A real provider is what an agent step
needs (`FOOTAGE_AGENT=claude` once the xbind can run its ACP adapter and has
its key; footage.sh's header). The walk (`XbinFootageTests.swift`) still
taps a native counter's +1 — the set's tiles have none, so `FOOTAGE_TILE`
names one of the set's (`apps/onboarding`, `apps/crm`) and the walk needs a
step for it before the next take. And the messages' times are the Mac's
clock, not 9:41.

What the camera caught in the app: **a panel push blanks the panel it
leaves at once** — three or so frames of plain background, then the new one
slides in over it, where the old one should slide aside under it (it looks
as if PanelStack's delayed `opacity` change takes effect at once). The UI
tests never show it: their animations are off.

### Security

- **The runner is repository-scoped** (registered with the repository's
  URL), never an organization's, and runs as an ordinary user on a machine
  that does nothing else.
- **A fork's pull request never runs on the Mac — the Mac enforces it.**
  `ios.yml` runs on pushes to this repository's branches and by hand only,
  but that alone keeps nothing out: the runner serves every workflow of the
  repository, and a pull request's workflows run from its own merge commit
  — it can add a file naming the runner, or edit away the checks in this
  repository that would object. So the runner's job hook
  (`mac-cleanup.sh --job-hook`, the Mac's own copy, installed by
  `mac-setup.sh`) runs before any step and fails every job that isn't this
  repository's `.github/workflows/ios.yml` on a push to a branch or a
  manual dispatch: a `pull_request*` event, a pull request's head, a fork's
  event, another workflow file. Keep GitHub's approval for fork workflows
  on *all external contributors* too (`mac-setup.sh --check` reads it with
  `gh`): the approval is the gate, the hook the lock. `ci-local-check.sh`'s
  checks (no `pull_request*` in `ios.yml`, no `ci.yml` job on a
  self-hosted runner) catch our own mistakes only.
- **No secrets on the runner.** The workflows use none (`permissions:
  contents: read`, no signing, no provisioning, no TestFlight); the runner's
  own credentials are its registration, nothing else.
- **The e2e xbind is the dev user's.** A throwaway workspace on the Linux
  box whose only way in from the Mac is the `e2e` admin account's random
  password (the seeded dev login is deleted; the owner token stays on the
  Linux box); the tunnel binds the Mac's loopback, which every local user
  can reach, and an xbind without `--isolate` hands whoever signs in a
  shell as you on the Linux box. So the password and the tunnel go only to
  the dev user's ssh session — never ci's, whose jobs are code from any
  pushed branch (`mac-remote.sh` refuses `e2e` and `tunnel` as ci).
- **The release key is another user's.** It lives in the release user's
  home (mode 700, the `.p8` 600), which the runner's user ci — standard,
  no sudo — can't read; `release-build.sh` refuses to run as ci, as an
  admin, or from a pull request's or fork's workflow. FileVault keeps it
  encrypted at rest.
- **Reachable only over the VPN**, keys only, `AllowUsers` the four
  accounts; the KVM-over-IP and the PDU sit on the same isolated network.
- **Clean workspaces.** Every job checks out clean, `$RUNNER_TEMP` is
  emptied per job, the job hook shuts the simulators down, the UI tests
  erase their simulator first; caches (`~/Library/Caches/xbin-ci`) hold only
  build products keyed by their inputs, and the daily cleanup drops what
  goes unused.

## Rules

- **Push only to feature branches.** No signing, no secrets, no TestFlight,
  no provisioning — not even "just to try". `release-build.sh` is the
  owner's, run as the Mac's release user; an agent never runs it or
  touches its key.
- **Never commit the `.xcodeproj`**; `project.yml` is the source.
- **The fixtures are the contract.** A vocabulary change updates, in one
  change: the fixture(s), `expected.json`, the runtime, the reference renderer,
  the SwiftUI renderer, and the design (plans/native.md now; docs/native.md once
  the runtime ships — docs describe what exists).
- **Additive only** for anything a shipped app or a shipped tile depends on:
  the vocabulary, the tree format, `xb-native.js`, `xbin.native`, the bridge
  (docs/compat.md).
- **A vocabulary change, step by step** (rev 2, D189, is the worked
  example): in `web/xb/vocab.js` raise the primitive's `rev` and mark the
  addition — `since` on a prop or event, `enumSince` on a new enum value,
  the child rule's `since` for a newly allowed child; `node hack/xbn/vocab-json.mjs
  > native/spec/vocab.json`; the runtime's checks (`rt-build.js`) and a
  `hack/xb-native.test.mjs` case for a rev-1 app; the reference renderer and
  a `hack/xb-render.test.mjs` case; the model in XbinRendererModel (tested
  on Linux, `VocabularyTests` holds the revision table and the reports) and
  the SwiftUI view (stubcheck; new SDK APIs get stubs in
  `tools/swiftui-stubcheck/Stubs`); a fixture whose final tree exercises
  every new prop, event, enum value and child (`make native-check` counts
  them), plus a `#Preview`; `node hack/native-docs.mjs --write`, prose in
  docs/native.md, a changelog entry, plans/native.md. An older app is a
  fixture too: `caps` with the old revisions and `expectUnsupported` listing
  exactly what it must refuse (`old-app`). Never re-mean a rev-1 prop: a
  rev-1 tree on a newer app must look as before (a `split` without `detail`
  still stacks).
- **No device APIs for tile code**, ever (plans/native.md §2).
- **Report honestly** what was verified where: "passes `swift test` on Linux",
  "compiles on CI", "snapshot looked right", "not run on a device".
- **Shared checkout:** other agents often work in `~/buxon`. Use a worktree
  (`git worktree add ~/buxon-native -b <branch> master`) and review
  `git status`/diffs before committing.
