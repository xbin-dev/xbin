# Compatibility: what a workspace can rely on across xbind upgrades

A workspace is a directory seeded once (`xbind init`) and then owned by its
builders. Upgrading xbind swaps the binary, **not the workspace**: the
shell, admin tile and every other scaffolded file on disk stay exactly as
they were, and `bx builtin update` offers new scaffold versions only when a
person asks. Workspaces created before 2026-07-03 are *adopted* (no
recorded base, so `--merge` is refused and `--replace` deletes nothing).
That is why the rules below exist: a workspace whose chrome is a year old
must keep working against today's daemon. **Never break users.**

This page is the contract. The repo's `AGENTS.md` points here, and every
change to shipped files, routes, manifests, the CLI, the SDK or boot-time
migrations is checked against it.

## The rules

1. **Old workspaces boot on new binaries.** Boot-time migrations are
   additive and idempotent: running the same binary twice changes nothing
   the second time. The home-directory migration keeps its hard stop when
   both `home/` and `homes/` hold data (turning that into a warning would
   lose a user's home). Boot never records a user's edited scaffold files as
   pristine — that would freeze their chrome forever.
2. **Old chrome keeps working against new xbind.** Nothing in an existing
   workspace changes at boot except the essential `tiles/organisations`
   backfill, so the HTTP API is **additive only**: no route removed or
   renamed, no response field removed or retyped, new fields only. The
   shipped shell ignores unknown fields; an old one must be able to.
3. **Shipped URLs are frozen.** Every `/vendor/<name>` served today stays
   served (shipped documents link `/vendor/theme.css`; third-party tiles
   import `/vendor/bx-frame.js` and friends by absolute path). The import
   map lives in each workspace's `xbin.json`, which no upgrade rewrites, so
   shipped code never introduces a **bare specifier**: shared modules are
   imported by absolute `/vendor/…` URL. A moved file leaves a re-export
   shim at its old URL.
4. **Scaffold layouts are additive.** `bx builtin update` delivers new files
   inside a scaffold unit, but a renamed file orphans the old one in an
   adopted workspace. Entry files (`shell/bx-shell.js`,
   `tiles/admin/admin.js`, `index.html`) keep their names and import new
   siblings relatively; nothing shipped is renamed or removed.
5. **Theme.** Concrete Night is every document's default (D184): a
   document that links `/vendor/theme.css` gets it, as it got the dark
   palette before, and turns light only when it opts in with
   `<html data-bx-theme="auto">` — so a third-party tile that hard-codes
   light text stays legible. `theme.css` is never injected. Old token names
   keep working: in a document that didn't opt in, `--bx-green`,
   `--bx-amber` and `--bx-red` keep their old values (`#4CAF50`, `#F2A71B`,
   `#EF5350`: white text on a fill of one reads as it did) and the status
   colours follow them; in one that opted in they are ok, warn and danger.
   A document that sets the old names for a palette of its own keeps it:
   the roles Base Two added on top of them — the hover, the code well, the
   accent's hover and ink, links, the status tints, window chrome — are
   written from them in Night, so they follow the document's values; the
   rest a document sets itself if it wants them its own
   ([frontend-kit.md](/docs/frontend-kit.md) §Theme › A palette of your
   own). The `.bx` controls' variants (`button.primary`, `.quiet`,
   `.danger`, `:disabled`) and their 28 px size apply only in a document
   that opted in, at the base rule's specificity, so a document's own
   classes of those names keep their meaning. Third-party documents that
   never link `theme.css` are styled only by the fallback values in
   `web/bx-*.js`; fallbacks are not removed, and they equal Night's values
   (`make theme-check` regenerates them from `theme.css` when the palette
   changes). What a tile from before Base Two sees, and how to keep its
   look: [changes/2026-10-03-base-two.md](/docs/changes/2026-10-03-base-two.md).
6. **CLI is a superset.** Every `bx` invocation accepted today stays
   accepted: interleaved positionals, repeated accumulating flags, `--flag
   value` and `--flag=value`, `--no-x` pairs. Where behaviour changes (an
   unknown flag that was silently ignored starts to error) the release
   carries a changelog line and, for one release, a warning instead of the
   error.
7. **Manifest schema is additive.** Both `expose` (roles) and `exposes`
   (ports) keep working; new keys only; unknown keys are ignored, never
   rejected. The one removal was a security hole, closed at once:
   `"runtime": "cgi"` (and `bx new --runtime cgi`) — such a tile keeps
   serving its files and reports a manifest error
   ([changes/2026-09-27-cgi-removed.md](/docs/changes/2026-09-27-cgi-removed.md)).
   One key fails closed by design: `"partition"`. A word this xbind
   doesn't know (a later `"org"`), or a value that isn't a list, makes the
   tile's request invalid — its backend doesn't run, the manifest error
   says why, xbind logs it once per tile — rather than run a mode other
   than the one asked for. A tile that already kept a top-level
   `"partition"` key of its own is caught by this after the upgrade
   ([changes/2026-09-29-partition-key.md](/docs/changes/2026-09-29-partition-key.md)).
   Without the key nothing changes, and `partitionMail`, `partitionNote` and
   `scope.json`'s `shared` are ignored while no tile of the scope asks for
   partitions. A tile's partition mode changes by itself only while the
   tile holds no data; on one that does, a change pauses the tile until a
   tile manager keeps the mode or switches, deleting its data — nothing
   an upgrade, a `bx builtin update` or a template merge does starts that.
8. **The SDK stays zero-dependency**, and its semantics change only in the
   permissive direction (a call that succeeds today keeps succeeding), with
   a changelog entry.
9. **Every boot-time migration has a fixture test** — `make integration`
   boots an aged workspace (legacy `home/`, no ledger, no provenance, no
   essential tile) twice: the first boot may change only the listed paths
   and never the root `xbin.json`; the second boot changes nothing; a
   `home/` + `homes/` conflict stops the daemon. A new migration extends
   that test's allowed list with its reason.
10. **The native app contract is additive.** Shipped mobile apps lag
    behind xbind by months, so everything a tile's `native.js` and the app
    rely on only grows: the vocabulary (`/vendor/xb/vocab.js` — primitives,
    props, events, tokens, features), the tree format and bridge messages
    the runtime speaks, the exports of `/vendor/xb-native.js`, and
    `xbin.native`. A new prop bumps its primitive's revision; removing or
    re-meaning anything needs a new major version, served side by side
    (below).
11. **Enforcement.** A builder-visible change needs a `docs/changelog.md`
    entry; one that requires an operator action needs a migration note under
    `docs/changes/`; CI verifies what it can. When a silent path has to
    become an error, it warns for one release first — except a security
    hole, which closes in the release that finds it, with a changelog entry
    and a migration note (e.g. D118: `chrome: true` needs an admin's
    approval) — and a character refused in **new** tile names, which is
    refused at once and never touches an existing tile, also with a
    changelog entry and a migration note (D82's `:`; `+`, *Tile
    deployments* below; `~`, *Tile names* below).

## Tile asset URLs (strict tile asset gating)

Tile frontends' files are moving from a credential-less rule to strict,
per-user gating ([auth.md §Tile asset gating](/docs/auth.md)). The daemon
flag `--tile-assets` selects the mode:

- **this release** ships `legacy` as the default — today's credential-less
  rule and injection, unchanged, **except three security fixes** that apply
  in every mode (a security hole closes now, see *The rules* above): a
  symlink in a tile resolving outside the workspace or into `.xbin/`,
  `data/` or `homes/` answers 404 (a tile that served backend output
  through a `data/` symlink must serve it from its API instead); a tile's
  non-document files carry `Content-Security-Policy: sandbox` (inert as
  subresources; an SVG opened directly or framed no longer runs script
  as the workspace); and a tile document fetched — or opened or framed with
  `xbin.url()` — by *another* tile gets no frame token (navigations within a
  tile's own nested pages still do; docs/changes/2026-09-26-frame-tokens.md).
  Plus the strict `tokens` and `origins` modes, the detection (`bx doctor`,
  `GET /api/xbin/tile-assets`), the codemod (`bx fix assets <tile>`) and
  xbin-client's console diagnostics;
- **the next release enforces**: the credential-less rule is deleted, not
  kept behind a flag.

What a tile can rely on across that change: **relative URLs to its own and
other readable tiles' files keep working in every mode**, as do absolute
module imports of its own files and workspace import-map entries. What stops
working under `tokens`: absolute `/c/` URLs in HTML attributes, CSS and a
document's own import map, and `inject: false` documents. The breaking
change is announced in the changelog with a migration note
([changes/2026-09-26-tile-asset-gating.md](/docs/changes/2026-09-26-tile-asset-gating.md));
run `bx doctor` to find affected tiles now. Switching a workspace to
`origins` signs every browser out once (the session cookie is renamed
`__Host-xbin_session`).

## The native app contract

Rule 10 in detail. A tile's `native.js` ([native.md](/docs/native.md)) runs
against whatever xbind serves, and the app that draws it shipped months
before — or after. Both directions keep working because every surface
between them only grows:

| Surface | What stays |
|---|---|
| the vocabulary (`/vendor/xb/vocab.js`) | primitives, props, events and their payloads, child rules, token sets and values, icon names, feature flags — never removed or re-meant. A new prop raises its primitive's `rev` and carries `since`; a new primitive starts at rev 1; a new value an app must support to draw names a feature flag |
| `/vendor/xb-native.js` | its exports and what they do: `html`, `render`, `repeat`, `nothing`, the template syntax and bindings, how keys derive from template positions, `native`, `createRuntime`, `attach`, `applyOps`, `boot`, `VOCAB` |
| `xbin.native` | `caps`, `supports`, `meta`, `copy`, `share`, `open`, `state`, `saveState`; since D350 also `card`, `ready`, `cardState`, `store`, `on('card' / 'changed' / 'refresh')`, `meta`'s `live` |
| the tree and the bridge | nodes `{k, t, p, e, c}`; the `mount` and `patch` messages and their ops; the `meta`, `call`, `state`, `error` and `diag` messages; the app's calls into the runtime (`event`, `visibility`, `resolve`, `frame`, `remount`); the injected `caps` and `state`. Receivers ignore fields and messages they do not know. Since D350 also the `ready` and `cardState` messages, the `store` call, the calls `card`, `changed`, `refresh`, the caps' `cards`, `store`, `changed` and `card`, and the wire of an `action` (native/spec/tree.md §14–§17) |
| xbind's side | the runtime document `/c/<tile>/?native=1` (and `&preview=1`), `native: {entry}` in `/api/xbin/components`, `native: {runtime: 1}` in `/api/xbin/whoami`, the manifest's `"native"` key and the `native.js` convention; since D348/D349 also `boot()`'s second argument `{screen}`, `xbn.open()`, the `"mobile"` key, packs (`?native=pack`, `?h=`, `/native/packs`, `X-XBin-Native-Pack`, the manifest's fields), `tile-changed` |

- **New xbind, older app.** The runtime checks each render against the
  app's `caps`; a tree that needs a primitive, a prop revision or a feature
  flag the app lacks makes the app show the tile's web page instead ("update
  the app for the native view"). A tile that wants older apps to stay native
  branches on `xbin.native.supports()`.
- **Older xbind, new app.** An xbind without `native` in `/whoami` and
  `/components` has no native tiles: the app opens every tile as its web
  page. A newer app keeps speaking an older runtime's version.
- **Breaking** — removing or re-meaning anything — needs a new major `v` of
  the tree format and vocabulary, served side by side with the old one.
  Nothing ships that makes an installed app misdraw an existing tile.
- **Not covered:** the reference renderer (`/vendor/xb/render.js`,
  `preview-host.js`, `fixture.html`) follows the app's look for previews and
  tests; its internals and its pictures change freely (its URLs stay served,
  rule 3).

- **The control kit (D350).** Additive throughout: new primitives at rev 1,
  `action` and button `style`/`size` behind raised revisions, chart kinds
  behind feature flags, the card vocabulary behind the wire feature
  `cards`. A widget an app before D350 draws keeps the vocabulary it had:
  an old primitive outside its list is dropped as before, and only a kit
  primitive it doesn't know is reported unsupported (that app shows its
  standard card). A tile with `widget()` and a single `native.js` is
  untouched.
- **The kit's second round (D350).** Additive: `agenda` at rev 1, the
  action kind `link` behind the feature `action.link`, and SOFT props
  (`row` rev 3, `stat` and `time` rev 2, `button` rev 4) — props an older
  app does without: the runtime leaves them out of its tree and writes the
  words of a moment it can't format, so that app draws the card it always
  drew, never "update the app". A tree that uses none of them is byte for
  byte what it was. The card's box gains `textScale`, `grownRows` and
  `grownHeight`, which an older runtime drops and an older app never sends.
- **A card without a native view (D350's second round).** `"mobile":
  {"screen"}` without a native entry is no longer left out: the runtime
  document boots the card alone (`boot(null, {screen})`) and the pack holds
  the card entry; `/components` still lists no `native` for the tile. An
  xbind before it leaves the card entry out with a `mobile.problem` (never
  a manifest error) and the tile shows its default card; an app before it
  never boots a runtime for a tile without `native` (its default card); a
  tile with a native entry is untouched. Existing workspaces keep the
  starter's and the admin console's `native.js` wrappers they were made
  with, which keep working.

## Mobile screens, packs and the changed signal (D348, D349)

- **Additive.** `mode: "mobile"` on org screens, `orgMobile` and `icon` in
  `GET /screens`, the manifest's `"mobile"` key, `native.pack` and `mobile`
  in `/components`, `native.packs` and `native.card` in `whoami`,
  `?native=pack`, `?h=` on tile and `/vendor/` files, `GET /native/packs`,
  the `X-XBin-Native-Pack` header, `POST /tile-changed` and the
  `tile-changed` event are new; nothing existing changed meaning. A
  request without `?h=` is answered exactly as before (D299's validators).
- **A tile with a single `native.js`, or `widget()`**, changes nothing: it
  is a one-file pack automatically, its runtime document is byte for byte
  what it was (a frozen golden in `internal/server`'s tests), and an app
  that knows no card entry boots it as always. `"native"` keeps its meaning:
  the card lives under a new key, which xbinds before D348 ignore.
- **Old shells and mobile screens.** A shell scaffolded before D348 (the
  baseline v0.3.79's included) never sees an org mobile screen (it reads
  `org`, which holds web screens only). A person's mobile screens in the
  layout pref carry `parked: true`, so such a shell lists them in no tab and
  no tree row; its save keeps every per-screen and per-tile field, and drops
  only top-level keys it doesn't know — so nothing of a mobile screen lives
  there (`hack/mobile-screens.test.mjs` runs v0.3.79's code, frozen, over
  such a layout). Two writes would let an old shell show one, and the app
  never makes them: a layout of mobile screens alone (a web "Home" is
  seeded first) and a `#screen:<id>` folder item for one (`#mobile:<id>`
  instead). The current shell keeps them aside and writes them back.
- **The current app** (before its new screens) reads `layout.screens`
  whole and shows each screen's tiles, mode unread: a mobile screen shows
  there as one more screen of its tiles — not broken, the screens of a phone
  — and its edits (a new screen, a tile created on the phone) work on the
  stored JSON with every other field kept, so it loses none. It reads `org`,
  never `orgMobile`. A newer app with an older xbind is out of scope
  (owner, 2026-11-21).
- **The app from its new screens on** lists only mobile screens; a person's
  web screens stay the web's, and "From a web screen…" makes a mobile copy
  — nothing on the web changes. The D125 `mobile-screens` pref is read (the
  copy takes its order and sizes), never written or deleted, so an older
  app on another phone keeps its arrangement. What it writes into the
  layout pref is held to the rules above: `hack/mobile-screens-app.test.mjs`
  loads its writer's output (XbinCore's goldens) into v0.3.79's frozen
  shell. Against an xbind without packs (`whoami` has no `native.packs`)
  it fetches native code by URL, as before.
- **A downgrade** to an xbind before D348: org mobile screens come back in
  `org` (that xbind returns every org screen there) and an old shell shows
  them as canvases of their tiles — their tiles were kept canvas-valid, so
  they draw, read-only data loses nothing; that xbind refuses a `PUT
  /screens/org` naming `mode: "mobile"` (400) and keeps the stored mode on
  a PUT without one; its first write of `data/screens.json` (any org
  screen or folder save) drops the org screens' `icon`s, a field it doesn't
  know — the one thing a downgrade loses. Personal mobile screens and
  their icons stay in the layout as above. `"mobile"` in a manifest is ignored, `?native=pack` answers the
  tile's directory as any request without `?native=1` (its `index.html`, or
  a 404), `?h=` is ignored (the file, revalidated), `/native/packs` and
  `/tile-changed` are 404s: an app falls back to fetching files by URL and
  `xbin.TileChanged` returns the 404 as an error (call it best-effort).
  Nothing is written that a downgrade must undo.

**The web editor (D348, its P4).** Every write it makes keeps the rules
above — each one a check over its output, beside the frozen v0.3.79 shell,
in `hack/mobile-screens.test.mjs`:

- **Old shells** see nothing new: an edited mobile screen stays parked,
  per-screen, with its tiles' canvas places rewritten two to a row in card
  order (so the current app lists its cards in that order); `/xbin/mobile`,
  xbind's page, is the editor for a shell without the sidebar's Mobile
  screens group, and loads nothing of the shell. An org mobile screen's
  draft lives in a prefs key of its own, `mobileDrafts`, which no shell
  before it reads — never in the layout's `drafts.org`, which a shell would
  fork into a web screen. A screen's emoji on a web screen is a per-screen
  field (`icon`), kept by an old shell and shown nowhere there.
- **The scaffold's new files are siblings** (rule 4): `shell/shell-mobile.js`
  and `shell/mobile-order.js`, imported relatively by `bx-shell.js`,
  `bx-side.js` and `shell-tabs.js`, which keep their names and exports.
  The editor is xbind's (`/vendor/bx-mobile-screen.js` and what it loads),
  imported when a mobile screen is first opened. The shell's group fold
  state is `side.mobileFolded` (from D405 on in `side.sec`, and the open tabs in
  `side.mobileTabs`), inside `side`, which every shell keeps.
- **The sidebar's rework (D405).** `side.sec`, `side.tab`, `side.mobileTabs` and a
  folder's `for` are new keys inside `side`: an older shell keeps and ignores
  them. A screen whose tab was closed is `parked` without being in a folder;
  a shell from before D405 lists parked screens only in folders, so after a
  return to one such a screen is kept but shown nowhere until the person
  updates the shell again. New files `shell/side-model.js`, `side-css.js` and
  `side-menus.js` are siblings (rule 4). A current shell on an older xbind has
  the sidebar and the tabs; the docked window comes with xbind's editor, which
  also gives an older shell's editor its Terminal and Source (no tile menu)
- **Tab groups (D434)** are `side.tabGroups`, pinned tabs (D436)
  `side.pinnedTabs`, inside `side`, and a folder's item `#tabs:<id>`: an older shell and the app keep both, show the tabs one by one in
  the same order, and nothing for the item, which names no component. New files
  `shell/tab-groups.js`, `tab-drag.js`, `shell-tabgroups.js` and
  `shell-icon-pick.js` are siblings (rule 4). A current shell on an older xbind
  draws a group with the folder's glyph, and asks for an icon in a text field
  where there is no `/vendor/bx-emoji.js`; its emoji are the system's there. An
  older shell on this xbind draws them in the system's font, as it did.
- **Tiles pinned in the top bar (D437)** are `side.pins`, inside `side`: an older
  shell and the app keep them and show nothing of them. New files
  `shell/tile-pins.js` and `shell-pins.js` are siblings (rule 4). A current shell on
  an older xbind has them whole, but for one thing: a frame without `popZ` doesn't
  say where its terminal window is stacked, so a pin's window opens under it.
- **A current shell on an older xbind** (a downgrade) finds no
  `/vendor/bx-mobile-screen.js`: the group still lists the mobile screens
  (they are in the layout), and opening one says the editor needs a newer
  xbind; nothing is written.
- **Additive wire.** New: the page `GET /xbin/mobile` (rule 2); the modules
  under `/vendor/` (rule 3); the preview's `&card=` and `&width=`, which an
  older runtime document ignores; the prefs key `mobileDrafts`; one browser
  key, `localStorage['xbin-mobile-width']` (the editor's Phone or iPad). A
  menu whose first line is a find box (`<bx-menu>`, the editor's Add tiles)
  opens with the keys in it, as its flyouts always did.
- **Origins mode:** a browser opening a tile's runtime document
  (`/c/<tile>/?native=1`, a preview) on the workspace origin is now sent to
  the tile's own origin, as its `index.html` always was — before, it was
  served on the workspace origin, where its modules couldn't load. The
  app and `bx` (a header credential) are served in place, as before.

**The shipped tiles' cards (D350's content).** Each card is new files and
new keys, additive in every direction:

- **Builtin templates and examples** (the agent template, coding-sandbox,
  scm-github, agent-messaging-bridge, starter; examples/counter-go,
  calendar, email) gain a card entry, a `"mobile"` key and, for the card,
  one small read under an ETag (`GET /card`, `/api/card`, `/upcoming`) and
  `xbin.TileChanged` calls. A tile you already made from a template is a
  copy no upgrade rewrites: it gets its card when you merge the template's
  update (`git merge template/main`) — on an xbind with D349's SDK, which
  its backend then calls (a newer template on an older xbind is not
  promised, below). A new route answers only what the tile's page could
  read already, for the person asking.
- **The workspace's own tiles** (`tiles/admin`'s `card.js` and `native.js`,
  its manifest's `"mobile"`; the workspace `AGENTS.md`'s note on cards) are
  scaffold: an existing workspace gets them only through `bx builtin
  update` (rule 4: new siblings, nothing renamed), never at boot. Until
  then its admin console has no card — the app shows its default card —
  and opens as its page, as before. With them, the app opens the console
  as its page inside a native screen (a `canvas` that fills it), and an app
  without `fill` shows the page itself.
- **An app without the kit's cards** gets no widget from a new card entry
  (each draws nothing without `supports('cards')`): it shows its standard
  card, as before. `examples/counter-go` keeps the widget it always drew.
- **Native views gain addresses** for the card's inner screens (the agent
  template's `#new` and `#list`, coding-sandbox's `#mine`, `#mine=<id>`,
  `#ops`, `#images`, `#settings`, `#new`, scm-github's `#pulls` and
  `#pr=<owner>/<repo>/<n>`, calendar's `#new` and `#day=<date>`): an
  address a view didn't know before shows its root, as it always did.

**Their views in the app, rebuilt (D424–D428).** `scm-github`,
`coding-sandbox`, `agent-messaging-bridge`, the examples and the workspace's
`tiles/admin` draw with controls an app before D419 lacks:

- **Such an app** opens the examples and `tiles/admin` as their web page, as
  any tile that asks for more than it draws; the templates keep the shorter
  view they had for it. Their cards are drawn as before.
- **An instance made from an older template** changes only when its update is
  merged; its data stays as it is (new keys beside it). **`tiles/admin`** is
  scaffold (above): its view comes with `bx builtin update`. Then the app
  opens that view in place of the console's page; every tab of the page is in
  the view's ⋯, a link to one offers it, and the addresses `#components` and
  `#users` open its own Tiles and People.
- **Routes are added, none changed**: `examples/calendar` answers a range and
  changes and deletes events, `examples/email` has `/letters`,
  `examples/counter-go` `/reset/undo`; its card opens the tile where it opened
  `#history`, an address its view no longer has (it shows the counter).

## The app tunnel and device limits (D204)

- **Additive.** Nothing changes for an app or a shell until an admin turns
  the tunnel on: no `data/app-tunnel/` exists before that, and the routes,
  fields (`tunnel` in `/login/methods`, `enroll-code` and device views;
  `limit`, `count`, `maxDevices`, `deviceLimit`) and the page
  `/xbin/devices` only add.
- **Old apps** keep working over the web address until an admin turns on
  iroh-only — by design; they are then refused with `403 {tunnel:
  "required"}`, never 401 or 404. A tunnel QR code doesn't enroll an old
  app (its code answers 401 over `POST /devices/enroll`); while iroh-only
  is off the dialog offers a classic code.
- **Old shells** keep their classic add-device flow; under iroh-only their
  enroll-code is refused with an error naming `/xbin/devices`.
- **The device limit** reads 1 where `users.json` has none (no migration):
  devices already paired stay, but a second one is refused until an admin
  raises the limit (changelog, 2026-10-27).
- **Downgrade.** An older xbind drops the devices' `tunnelKey`/`endpoint`
  and `maxDevices`/`deviceLimit` on its first `users.json` write — tunnel
  pairings are lost and those devices pair again — and ignores
  `data/app-tunnel/` and frame-gens' `t`.

## Tile deployments and paused live reload

Pausing a tile's live reload and giving it tile deployments
([tile-deployments.md](/docs/tile-deployments.md)) are opt-in per tile, so
the rules above hold for every tile that never opts in, byte for byte: saves
reload live, there is no deploy step, and no existing route's answer, event,
header, env variable, token, backup archive or file differs.

- **No manifest key and no boot migration.** A tile's deployment state lives
  in new files under `data/` and `.xbin/` that only the new routes write,
  starting at the first opt-in; nothing is written for a tile before that
  (rules 1, 7, 9).
- **Additive wire.** New routes (`/api/xbin/deployments…`,
  `/api/xbin/checkpoints/…`), a new event type (`deployments`), new optional
  query parameters (`?deployment=` on the logs, tile-status, frame-token,
  vault, cron, bus-subscription, sandboxes, terminal and agent-session
  routes) and new fields that are absent for a
  tile without deployments; no existing request body gains a field (rule 2).
  Where an older xbind would silently ignore a new parameter, the answer
  echoes it, and new clients check the echo. Existing event types keep their
  shapes and speak only of the tile's primary, with the bare component: a
  non-primary deployment's builds, status and reloads ride `deployments`
  alone, a deploy of a checkpoint reports on `deployments`, never `build-*`,
  and one `reload` follows a swap that changed the code the primary serves.
  Lists keyed by tile keep one entry per tile.
- **A new URL form; the old ones stay (rule 3).** `/c/<tile>+<name>/` and
  `/api/<tile>+<name>/…` resolve only for a tile with deployments, and only
  when nothing answers the path today: an existing directory whose name holds
  `+` keeps resolving. The form lives in paths and JSON bodies only: a query
  string names the tile and `deployment=` apart (a `+` there reads as a
  space), and the routes that take a deployment answer a `tile+name` query
  parameter with 400.
- **`+` is refused in new tile names — the naming exception to rule 11,
  as D82's `:` was.** Creating a tile whose path holds `+` in any segment is
  refused at once, for admins too, on every creation path (`bx new`, create,
  clone, template instantiate, builtin and git import): `<tile>+<name>` is a
  deployment's URL. Existing tiles are untouched: a directory whose name
  holds `+` keeps resolving as an exact match and serving as before; it
  can't get deployments, and `bx doctor` flags it. The changelog marks it
  **BREAKING**, with
  [changes/2026-09-28-plus-in-tile-names.md](/docs/changes/2026-09-28-plus-in-tile-names.md).
- **The SDK changes only permissively (rule 8).** `xbin.Deployment()`,
  `CallerInfo.Deployment`, `xbin.deployment`, `XBIN_DEPLOYMENT`,
  `X-XBin-Deployment` and `<meta name="xbin-deployment">` are absent for the
  primary, so every call that succeeds for a tile today succeeds for its
  primary. A non-primary deployment is a new context someone opted into, and
  there some calls behave differently by design: writes to other tiles are
  read-clamped, edges that can't be clamped are blocked, a tile whose net
  shares the host's gives it no egress, notifications are held, and
  interface instances and ingress hosts are stored dormant — they still
  answer success, so start-up code keeps working (its cron jobs and bus
  subscriptions fire for it). `xbin.self`, `Self()` and resource ids stay the tile
  path in every deployment.
- **Old clients.** An old shell, admin tile, `bx` or app sees a tile with
  deployments as its primary: one row, one card, one status, and a tile with
  live reload paused as a tile that serves and doesn't reload; nothing new is
  required of it. The web shell's reload targeting and the shipped iOS app's
  are replayed against the new event stream as fixtures
  (`hack/events-socket.test.mjs`, the app's `ClientEventsTests.swift`), so a
  browser tab or an app that predates tile deployments is checked, not
  assumed. New clients detect the feature from `GET /api/xbin/deployments`: a
  plain 404 or 405 means an older xbind, and the new `bx` commands exit 6
  against one.
- **Tokens.** A frame token of a deployment other than `main` has a sixth
  field, which an older xbind refuses; `main`'s tokens, and every token of a
  tile without deployments, keep today's shape. The native app contract
  (rule 10) is unchanged: `/c/<tile>/?native=1` and `native: {entry}` in
  `/api/xbin/components` describe the primary's code.
- **Downgrading** loses no state: an older xbind ignores every deployment
  record, checkpoint store, non-`main` data, vault and registration file —
  none of it ever activates there — and serves every tile's work tree with
  live reload again. Reassign every primary back to `main` and align each
  pinned tile's work tree with what it runs first
  ([tile-deployments.md](/docs/tile-deployments.md), *A tile's life,
  backups and downgrades*).

## Tile resource limits (D203)

A tile that asks for nothing and is never raised runs exactly as before: the
same caps (`XBIN_LIMIT_MEM`, `XBIN_LIMIT_DISK`, the sandbox and VM
policies), which are now the *defaults*.

- **The manifest only asks.** A top-level `"limits"` key, and `vm` sizes
  above the workspace's VM policy, are requests an approver decides;
  nothing changes until one does. A `vm` size above the policy used to be
  clamped silently, and still is until approved. The key's parse never
  fails a manifest: a value xbind can't read is a warning (rule 7). A
  third-party manifest that already had a top-level `"limits"` key is now
  read as an ask — at worst a prompt an approver dismisses.
- **xbind-owned state, no migration.** Decisions and hits live in
  `data/tile-limits.json` (absent until the first one) and an org's
  ceilings in `data/users.json`'s `org.limits`; no boot rewrites anything
  (rules 1, 9). `bx limits` and `bx org limits` are new commands (rule 6).
- **Additive wire.** New routes (`/api/xbin/limits…`,
  `PUT /orgs/<org>/limits`, `/xbin/limits`), a new event type (`limits`),
  new alert kinds (`quota-near`, `sbx-cap`, `tile-limits`), and a new
  optional `action` on an alert; `oom` alerts are now sticky until a
  decision or a dismissal (rule 2).
- **Old shells and admin consoles** (rule 4) don't render the prompts, the
  raise buttons, the ⚙ section or the Limits tab until `bx builtin
  update`. They show an at-cap alert's message, which names
  `/xbin/limits` — an xbind-served page that needs no scaffold — and
  `bx limits`. Their Dismiss posts the alert's `dismiss` route with the
  shell's own token, which xbind resolves to the person driving it. The
  shipped iOS app ignores the new event type.
- **Downgrading** an xbind drops every tile back to the defaults (the older
  one ignores `data/tile-limits.json`), and its next write of `users.json`
  drops the orgs' ceilings.

## The LLM connector (D226)

A workspace that never configures the connector runs exactly as before:
its routes answer "not configured", no picker offers `xbin:llm`, and
nothing is written under `data/llm/`.

- **One thing an admin sees after the upgrade**: the setup card. While no
  upstream exists and no admin has changed the connector, `GET /alerts`
  carries one alert of kind `llm-setup` for workspace admins and the shell
  an admin drives — nobody else gets it — whose words name `/xbin/llm` and
  `bx llm upstream add`: a banner in an admin's shell, a card in the admin
  console. Its `dismiss` route ends it for the workspace, for good; adding
  an upstream ends it too. A host whose file locks every setting never
  shows it.
- **Old shells and admin consoles** (rule 4) have no LLM tab and no card.
  They show the alert as a line of text, which is why the text names the
  page; `/xbin/llm` is xbind's own page and needs no scaffold: a workspace
  admin configures everything there (providers, default models, who may
  call, quotas, usage), and everyone else reads their own usage and quota.
  A shell or console that knows an alert's `dismiss` route dismisses it
  with that (xbind accepts the post from the shell an admin drives); one
  that doesn't shows the line until an admin stops the reminder on
  `/xbin/llm` (*Stop reminding*) or adds a provider. Quota alerts
  (`llm-quota`) are lines of text in the same way.
- **The console's new files are siblings**: `tabs/llm.js`, imported
  relatively; `admin.js`, `plain-tabs.js`, `shared.js` and the users and
  organisations tabs keep their names. The tab's elements are xbind's
  (`/vendor/llm-admin.js`, `/vendor/llm-quotas.js` and the modules they
  import); those URLs are frozen like every `/vendor/` module a scaffold
  imports (rule 3).
- **Additive wire.** New: `POST /api/xbin/llm/setup/dismiss`, the page
  `/xbin/llm`, alert kinds `llm-setup` and `llm-quota`; `GET /api/xbin/llm`
  now answers `user` and `quota` to a person whose direct calls aren't
  admitted, too (rule 2). The connector's alert kinds (`llm` with them)
  are the first admin notices an admin's shell is answered: every other admin-only alert stays with
  the admin's own sign-in and the admin console, as before.
- **State.** `data/llm/setup.json` marks the card dismissed; an older xbind
  ignores it. **Downgrading** below the connector leaves `data/llm/`
  unread.

## The workspace agent's chrome (D232)

Until an admin turns workspace agents on, nothing is drawn for anyone but
an admin (a chip that reads "set up workspace agent" in a current shell).

- **Old shells** (rule 4) have no chip and no dock. `/xbin/agent` is
  xbind's own page and needs no scaffold: the same dock, full width —
  approvals, admin change sets, what the agent did, preferences, pause.
  Once an admin has turned workspace agents on and this xbind has an agent
  to show, `GET /alerts` carries one alert of kind `agent-page` for each
  person — their own session and the shell they drive — whose words name
  `/xbin/agent`: an old shell shows it as a line of text. A shell that
  knows an alert's `dismiss` route ends it for that person with it (xbind
  accepts the post from the shell they drive); the alert never returns.
  Pushes and direct links (`?request=<id>`, `?changes=<id>`) land on the
  page whatever the shell.
- **The scaffold's new file is a sibling**: `shell/shell-agent.js`,
  imported relatively by `bx-shell.js`, which keeps its name. The dock's
  modules are xbind's (`/vendor/bx-agent-dock.js` and what it imports),
  loaded on the first open; a current shell on an older xbind finds none
  (a guarded import) and draws no chip. A current shell leaves alerts of
  kind `agent-page` out: it has the chip.
- **Additive wire.** New: the page `/xbin/agent`,
  `POST /api/xbin/delegate/page/dismiss`, alert kind `agent-page`, and
  `workspaceAt`, `pausedAt` and `agent` in `GET /api/xbin/delegate/state`
  (rule 2). The messages between the agent's page and the chrome
  ([protocol/delegation.md](/docs/protocol/delegation.md) §The chrome)
  only grow.
- **State.** A person's dismissal and the time of their pause are two
  fields in their `data/delegation/…/state.json`; an older xbind ignores
  them, and its next write of that file drops them: after a downgrade and
  an upgrade the alert shows once more.

## Agent constraints, preferences and session links (D229)

With no rule set, nothing changes for anyone: every harness starts
everywhere, `users.json` is byte for byte what it was, and no route answers
differently.

- **xbind-owned state, no migration.** An org's rules are `org.agents` and
  the workspace's bounds a top-level `agents` key in `data/users.json`,
  written only when they narrow something; a person's agent preferences are
  `data/agent-prefs/<user>.json`, absent until their first write (rules 1,
  9). `bx org agents` and `bx agent connection` are new commands (rule 6).
- **Additive wire.** New routes (`/api/xbin/agents/policy`,
  `PUT /orgs/<org>/agents`, `PUT /orgs/<org>/agents/pin`, `/api/xbin/agents/connection`,
  `/api/xbin/agent/prefs`), a new optional query (`GET
  /agent/providers?cwd=`: without it the answer is what it always was), new
  optional fields (`agents` and `agentsPin` on an org; `origin` on a
  session row and a history entry; `unavailable` on a provider row asked
  with `&all=1`), a new event type (`agents`), a new frame
  message (`xbin:open-session`) and `xbin.openSession` (rule 2). The one
  new refusal — 403 from `POST /term/sessions` and `…/restart` for a
  harness the tile's orgs don't allow, or one that can't run on the LLM
  connector where a `models` rule or `connector-only` requires it — exists
  only once an admin sets a rule, and carries the reason; a session
  already running is never ended.
- **The shipped app and older frames** ask `GET /agent/providers` without
  `cwd`, list every harness, and show the refusal's reason when one is
  picked that the tile doesn't allow. They ignore `origin`.
- **The launcher's remembered choice** moves from the browser
  (`localStorage['bx-term-lastkind']`) to the server on the first window a
  person opens; the browser's record is still written and still answers
  for the root token, `--no-auth` and — after a downgrade — an xbind
  without the route.
- **Old shells and admin consoles** (rule 4). `?tile=…&session=<id>` is a
  plain link to the tile for a shell before D229 (it keeps the parameter it
  doesn't know); `xbin.openSession` still opens a session whose tile is on
  the page, and otherwise follows that link. The admin console's and the
  organisations tile's agents panels arrive with `bx builtin update`; until
  then `bx org agents` and the API set the same rules. The editor itself is
  xbind's (`/vendor/org-agents.js`); the scaffold gained one file
  (`tiles/organisations/agents.js`, imported relatively) and no entry file
  moved.
- **Downgrading** an xbind ignores the rules (every harness starts
  everywhere again, as before D229) and the preferences file; an older
  xbind that rewrites `users.json` drops the `agents` keys, as it drops
  every key it doesn't know.

## A person's home on a tile they have not trusted (D245)

(Superseded for the home itself by D255, below: the copy is now a fresh
home. What this section says of trust answers, the record of who could
change a tile, the root token, and removals still holds.)

- **What an upgrade does to an existing workspace:** nothing on disk. No
  home is moved, copied or rewritten; `homes/<user>` stays what it is.
  From the upgrade on, a session on a tile whose source isn't only its
  person's — and that they have not trusted — mounts a copy-on-write view
  of their home: it reads the home as before, and what it writes under
  `~` goes to `data/home-copies/<user>/<tile>/`, empty at first. A
  security fix (the changelog entry is marked BREAKING, with
  [changes/2026-11-18-home-on-untrusted-tiles.md](changes/2026-11-18-home-on-untrusted-tiles.md)).
- **Who sees no change:** sessions on a person's own tiles; a workspace
  admin on workspace-owned tiles nobody else can change — so a one-person
  workspace entirely, `bx agent` in the root token's shell included — and
  every workspace without `--isolate`.
- **Trust answers given before this release are void** (one question
  per tile, again): they were given for the sign-in only. Nothing is
  deleted; the list shows them as "asked again".
- **Additive state:** `data/signins/tiles.json` (who could change each
  tile's code, from this release on; none in a one-person workspace).
  An older xbind ignores it.
- **xbind removes no copy by itself** — not for a tile that is deleted,
  moved, re-made or restored from a backup (a moved tile keeps its
  copies; the others' are listed as gone), not for a deleted account
  (listed to admins). Only *forget* removes one.
- **The root token** keeps trust answers of its own (`data/signins/`,
  under the key of its home), so someone who works on the token gets the
  real home back on a person's tile by the same one click.
- **Additive API:** session rows gain `home`, `GET /agent/signins` gains
  `home` and `homes`, one new route (`DELETE /agent/signins/homes/<id>`).
  An older page ignores them.
- **Narrowed, on purpose:** an admin's attach to another person's session
  is refused when that session has the person's real home; a session whose
  copy cannot be mounted does not start; an admin's session on a tile they
  have not trusted (a person's, an org's) is a member's sandbox.
- **Downgrading** an xbind: it knows nothing of `data/home-copies/`,
  mounts the real home read-write on every tile again (the old exposure),
  and leaves the copies untouched for the next upgrade.

## The ids of deleted accounts (D254)

- **What an upgrade does to an existing workspace:** nothing. Ids that
  were deleted before the upgrade are not known to xbind, and no account
  is refused anything.
- **From then on**, deleting an account writes its id into
  `data/users.json` under `retiredIds` (when, and the deleted account's
  internal uid), in the same write that removes the account. A workspace
  that never deletes an account keeps its `users.json` as it was.
- **Nothing is refused on the strength of it today:** an id that was
  deleted can be given to a new account by every way of making one, as
  before. xbind only remembers.
- **Downgrading:** an older xbind ignores the key, and drops it the next
  time it rewrites `users.json`, as it drops every key it doesn't know.

## A fresh home on a tile they have not trusted (D255)

- **What an upgrade does to an existing workspace:** nothing to a real
  home. A session on a tile whose source isn't only its person's — and
  that they have not trusted — has a **fresh home** for that tile
  (`data/home-copies/<user>/<tile>/home/`, seeded with the shell skeleton
  by a confined run) and nothing of the real home. A security fix, marked
  BREAKING:
  [changes/2026-11-27-fresh-home-on-untrusted-tiles.md](changes/2026-11-27-fresh-home-on-untrusted-tiles.md).
- **What D245's copies become:** nothing. A layer v0.3.82–85 wrote
  (`upper/`, `work/`, its stamp) is **kept exactly as it is** — never
  mounted, never changed, never used — and the tile's fresh home is a new
  `home/` beside it, seeded as any other. It may hold copies of real-home
  files a copy session changed (keys, logins, history), so it is listed
  for its person as **kept from before**, with its size and a Forget of
  its own (`<id>.before`); xbind removes nothing of it on its own. Which
  directory is the home is read from the disk (`home/`), never from
  `meta.json` — whose `chosen`/`via` are the only fields D255 adds.
- **Trust answers given before this release still hold** (same meaning,
  `TrustMeans` 2).
- **Wire:** `home.mode` reads `fresh` where it read `copy` (an older page
  shows no home word for it; the app reads only modes it knows) — the
  breaking part; additive: `GET`/`PUT /agent/signins/home`, `home: "ask"`
  / `home=ask` on a start (no answer: 409 `{needsHome}`), `ask`,
  `choice`, `trusted` on a home, `before`/`chosen` on a homes row (a
  kept-from-before row's id ends `.before`), the approval's
  `preview.session.home` (`mode`, `trust?`, `trusted?`) and approve
  body's `home`. A workspace agent's start body may not carry `home`
  (400: its person chooses on the approval).
  A client that sends no `home=ask` is never refused: its session gets
  the fresh home and says so.
- **Who sees no change:** sessions on a person's own tiles and on tiles
  they trust; a one-person workspace; every workspace without
  `--isolate`.
- **Downgrading** to v0.3.82–85 mounts a copy over the real home again
  (its upper is the layer's `upper/`, empty where D255 made only
  `home/`), and rewrites `meta.json` with its own fields (a remembered
  "fresh" is lost: the person is asked again after the upgrade back). The
  upgrade back finds `home/` still the home, and any `upper/` that
  release wrote kept from before. To v0.3.79 or older: `data/home-copies/`
  is ignored and the real home is mounted read-write everywhere. Nothing
  is lost either way.

## Encrypted homes (D254, D258, D262)

- **BREAKING — what an upgrade does:** nothing on disk at boot. Where a
  home can be encrypted (`--isolate`, a vault passphrase, a host that can
  mount one, the switch not off), each person's **next session starts a
  new, empty encrypted home** in place of their unencrypted `homes/<id>`
  — nothing is carried over — and the old directory stays exactly where
  and as it is, recorded by its identity as the volume's `previous` home
  in its `state.json`. While the vault is sealed such a session is
  refused (an install that unseals by itself is not affected). To stay
  unencrypted through the upgrade, put `XBIN_HOMES_ENCRYPT=off` in
  `/etc/xbin/xbin.env` **before** upgrading (an older xbind ignores it; it
  rejects the flag). Migration note:
  [changes/2026-11-29-encrypted-homes.md](changes/2026-11-29-encrypted-homes.md).
- **Rollback on this version:** `--homes-encrypt=off` — a person whose
  previous home is still there, as the very directory, uses it again; the
  encrypted home is kept, unmounted; switched on again, they are back in
  it. Each side keeps its own writes; nothing is copied either way.
- **Downgrading to v0.3.85 or older:** each previous home is where it
  was, and is the person's home again; their encrypted home (and its tile
  homes) is not opened by the older xbind, and what they write while
  downgraded is in the old home, not in the encrypted one after the
  upgrade back (it is listed as `previous` again). A person whose home was
  born encrypted has no `homes/<id>`: the older xbind makes an empty one,
  and after the upgrade back that directory is listed as `unrecognised`
  (never used). To v0.3.80–86 (D245's copy) a session on an untrusted
  tile gets D245's view over `homes/<id>`; to a release with D255, the
  tile's kept unencrypted home is bound read-write again. Nothing is lost
  either way; nothing flags what was written while downgraded — move such
  files by hand.
- **Additive fields:** `previous` in a volume's `state.json` (format 1);
  `tiles` and `told` in its entry of `data/homestore/homes.json` (format
  1); `encrypted`, `bytesAt`, `kept` on a home row, `replaces`,
  `tileHomes`, `keptTiles` on `GET /homes` rows and its `kept` list. Ids
  ending `.kept` are new. A `state.json` that says `migrating` — written
  only by this version's unreleased development builds — is refused as
  unreadable.
- **Tile homes:** a person whose home is encrypted gets their next fresh
  home on a tile they have not trusted inside their volume
  (`tiles/<id>/home`); the layer's `meta.json` under
  `data/home-copies/<id>/<id>/` keeps its fields and is still where the
  answer is. Their unencrypted tile homes from before stay under
  `data/home-copies/<id>/<id>/home`, listed as kept (forgotten by their
  person; xbind removes none). An xbind that rewrites `homes.json` without
  `tiles` loses nothing: the tile homes are in the volume, and each is
  recorded again at its next session (until then it is not listed).

## Sealed components (system components, D227)

A release may ship **sealed components**: parts of xbin that run like
tiles at `xbin/<name>`, with the release's own code
([sealed.md](/docs/sealed.md)). The first is the workspace agent,
`xbin/wsagent`: inert until an admin connects a model, turns workspace
agents on and gives it to people, and reached by nobody's existing access
(no pattern, `*` included, gives a system component) — so a workspace that
does nothing sees no change. For every one a release adds:

- **Nothing in the workspace is written or renamed** (rules 1, 9). The
  component has no directory in the workspace tree and no row in
  `xbin.json`; what xbind keeps for it is its own (`.xbin/sealed/`,
  `data/sealed/<name>.json`, the component's data under `data/`). `xbin`
  has been a reserved top-level name in every release: no workspace has a
  tile at such a path, and a directory `<workspace>/xbin/…` is still never
  scanned or served.
- **Old shells, old admin consoles and the shipped app don't list it**
  (rules 2, 4). `GET /api/xbin/components`, `/auth-overview`, `/grants`,
  `/backends`, `/runtime`, `/access-matrix`, `/resources`, `/cron/jobs` and
  `/bus/subscriptions` answer exactly what they did — without sealed rows —
  unless the caller adds `?sealed=1`. A client written before sealed
  components would offer a terminal, the source view, deployments and
  grants on such a row, none of which exist for it. `sealed: true` is a new
  optional field on the rows of a caller that asked.
- **One place an old shell does name one**: its "interfaces to bind"
  prompt (from `GET /bindings`) lists a sealed component whose declared
  slot is unbound. Binding it there works — it is one of the four things
  an admin decides — and Dismiss hides it as for a tile.
- **The surface that is always there** is `/xbin/system`, a page xbind
  serves itself (as `/xbin/limits` and `/xbin/devices`): an admin on a
  workspace with an old scaffold sees each system component there, why one
  is held, its logs, who has access, its limits and its connections.
  `bx system` shows the same.
- **Additive wire** (rule 2): `GET /api/xbin/sealed`, the page, the
  `?sealed=1` switch, `sealedData` in a sealed component's backup manifest.
  A request that names a path under `xbin/` on a route that takes a tile
  used to answer 400 or 404 (no such tile could exist); it now answers as
  [protocol/sealed.md](/docs/protocol/sealed.md) lists — still a refusal
  wherever the operation doesn't apply.
- **Access entries above read** that name a path under `xbin/` (which no
  tile could be at) are refused wherever entries are written (`PUT
  /api/xbin/access`, a user's `tiles`, the defaults); a pattern such as
  `*` at terminal level keeps its meaning for tiles and reads as read
  access on a sealed component. A `users.json` that already holds such an
  entry still loads, and the entry reads as read.
- **A tile whose path maps to a sealed component's data key** — a
  top-level directory literally named `xbin~<name>` for a component
  `xbin/<name>` — would share its encrypted volumes. The sealed component
  holds the key: such a tile keeps running and loses its declared
  resources, with the reason on its row (the rule two tiles sharing a key
  already get, D118); data it had written there holds the sealed component
  instead of being adopted. Rename the directory. This is the one way an
  upgrade that adds a sealed component can change what an existing tile
  does, and it needs a directory with `~` in its name spelling `xbin~`
  followed by the component's name.
- **Tiles' pages, tokens and bindings are untouched** by the rules that
  apply only to a sealed component: the viewer-only frame token, the
  providers a slot may be bound to, the encrypted-only backup, the import
  map that leaves the workspace's entries out. A tile's frame token keeps
  the tile's authority, and the workspace `importMap` still applies to
  every tile's documents.
- **Two refusals that are new for tiles too**, both of an archiver that
  serves the wrong archive: `POST /api/xbin/restore` with `file` now
  refuses an archive whose manifest names another component (409), and a
  restore registers only the cron jobs its archive's own component owns
  (a job naming another component was silently registered before).
- **Three narrowings that reach existing workspaces**, each closing a
  hole rather than removing a feature:
  - *A terminal opens only on a registered tile* (or a directory inside
    one). It used to open on any workspace path the caller had terminal
    level on — which, for an admin, included xbind's own `.xbin`, `data`
    and `homes`, writable. A terminal on a plain folder that is no tile
    (`apps`, a directory without a manifest or an `index.html`) is refused
    now; every shipped shell and `bx` open terminals on tiles
    ([what to do instead](/docs/changes/2026-11-15-terminals-on-tiles.md)).
  - *A frame token is minted only for a path written canonically* (and,
    in xbind's own namespace, only for a registered component); a cron job, a bus subscription and a restore take a
    component's path as xbind stores it. A request that named a path with
    a stray slash for these gets `400`/`404` instead of a registration
    nothing would ever have delivered to.
  - *Top-level names starting with `xbin~` can't be created*. A directory
    of such a name that already exists is untouched.
- **`bx`** (rule 6): `bx system` is new; `bx ls` lists tiles as before.
- **Downgrading** to a release from before a sealed component existed
  leaves its data on disk, unused. Downgrading across a data format change
  of one holds that component and touches nothing
  ([sealed.md](/docs/sealed.md) → Upgrades, downgrades and data).

## Tile names (2026-11-27)

A tile's state is kept under names made from its path (its storage name,
its scope's data key); each name now has one owner path, recorded by path in
`data/tile-names.json` (tiles and scopes; [elements.md](/docs/elements.md)
§Tile paths and the names xbind keeps). Security fixes, closed at once
(rule 11):

- **Nothing is renamed, moved or deleted at the upgrade or at any scan**
  (rules 1, 9). The first boot — one scan, the first whose workspace root
  opened — writes the table, giving every tile there, and every path xbind
  holds records for, its names; a directory it couldn't read for a reason
  that says nothing is pending, and the tiles beneath it get their names
  as the first boot would once a scan reads it. The second boot changes
  nothing, the table included. The aged-workspace fixtures check that nothing in the workspace
  goes and that the files new after two boots are the previous release's
  plus the table; a workspace of the shipped scaffold, examples, builtin
  tiles and templates boots with no refusal and no unexplained state.
- **What an existing workspace can see at that boot**: nothing, unless two
  tiles already share a storage name (a 32-bit collision of paths with the
  same first 24 bytes — chosen, or an accident): then both are inert, with
  an alert for admins, until an admin assigns the name (`bx tile-names
  assign`). Two scopes sharing a data key were already refused that way
  (D118). Admins may also see an alert listing state no claim explains.
- **Answers that were 2xx at v0.3.79 and are 4xx now, on a workspace with
  no collision**: a create with `~` in the path (403; a `~` directory made
  by hand after the upgrade is inert, its `/c/` 404); `POST /users` for a
  new account named `root` or with an existing account's storage name
  (400); a member's create at a path where only a removed scope's resource
  data is left (403, listed among the leftovers); a directory made after the
  upgrade whose path is over 1 KiB, and one appearing under a name that
  still has state nothing explains — a tile removed before the upgrade with
  no record of it, or one made while an older xbind ran — inert until an
  admin assigns it (`/c/` 404); a restore of a tile whose archive roots a
  scope while another live tile or scope spells the same scope data key
  (409); while a directory is unreadable since the upgrade's first scan, a
  new tile whose storage name could be one of a tile in it (409 "not
  yet"). Nothing else: a `~` tile from before is restored and brought back
  from offload as at v0.3.79. (A terminal at a folder that
  is no tile answers 403 since 2026-11-15, not v0.3.79: that is the
  terminals-on-tiles change, *Three narrowings* above, not this one.)
- **Widened back**: an admin creating at another's removed tile's path is
  200 as at v0.3.79 (the runtime state is moved aside first, said in the
  answer); a frame token is minted as at v0.3.79 (but not at or inside an
  inert directory); terminals and prefs in directories need nothing new.
- **Additive wire** (rule 2): `GET /tile-names`, `POST
  /tile-names/assign|release`, `movedAside` in the creation routes'
  answers, alert kind `tile-name`, the reason in `GET /components/<path>`'s
  404; `bx tile-names` (rule 6). `.xbin/aside/` is new, xbind's own, and
  xbind never deletes in it.
- **Starting fresh, once**: a terminal opened in a directory inside a tile
  starts from a fresh root layer once after the upgrade (the old one stays
  on disk, never mounted again); a sub-path frame's prefs start empty once.
- **A removed tile's name stays reserved** for its path until the path has
  been gone 30 days, across a restart, with nothing left under it.
- **Old shells and consoles** show the alert as a line of text.
- **Downgrading**: an older xbind ignores the table and `.xbin/aside/`
  (names are shared again as before), uses the old names for directories'
  terminal layers again (the new ones stay on disk, ignored) and reads
  `data/scope-keys.json`, which this xbind imported and stopped writing. At
  the next upgrade the table is used again; a tile the older xbind made
  that left state under its name is inert until an admin assigns it.

## The first-run sheet and a new workspace's first screen (D276, D277)

The sheet runs once, in a workspace with no accounts, so an existing
workspace never meets it (a temporary demo, `XBIN_TEMP_DEMO`, shows its
sheet — which asks nothing — to any browser still on the token: off by
default, D304); what an upgrade can bring is an older scaffold
on a newer xbind (a workspace made but never opened, or one whose shell a
person kept):

- **The sheet is xbind's** (`/vendor/bx-first-run.js`, rule 3): the same
  element, mounted the same way, with no attributes; the hook that mounts
  it lives in the workspace's shell. A shell from D237 on mounts today's
  sheet in the bootstrap state: both pages, the agent turned on at the
  end, no dock opened by itself (the sheet leaves its old "open the dock"
  mark unset). Only a reload during page 2 differs: that shell's hook
  doesn't bring page 2 back, and the workspace is as it is without a
  model — its admin alert and the agent chrome's setup steps say what is
  missing. A shell from before D237 has no hook and keeps the old path.
  "Not now" is gone; that shell's hook still reads its old mark and skips
  the sheet in a browser that set it.
- **A current shell on an older xbind** (a downgrade) mounts that xbind's
  sheet in the bootstrap state only, and gives the shell back on its "Not
  now".
- **The first screen** is seeded from the root page's `<bx-frame>`
  children in the mode `<bx-shell seed-mode="…">` names (D277). A root page
  without the attribute — every root page before — seeds as ever: Canvas,
  two per row; a workspace default screen (D37) wins over both. Only a
  person with no saved layout is seeded, so nobody's screens change at an
  upgrade. A current root page on an older shell seeds the welcome tile
  alone, on a Canvas screen (the old shell ignores the attribute).
- **No new wire, no new state on the server**: the sheet uses the
  existing routes; "page 2 is owed" is a mark in the browser
  (`localStorage`), never a gate of xbind's.

## The settings window (D341)

- **Old shells** (rule 4) keep their small settings menu, as it was, on
  this xbind: nothing of it changes and nothing new is asked of it. What
  the window adds that such a menu doesn't have — the saved sign-ins, the
  workspace agent's preferences, the admin console's row — is on
  `/xbin/settings`, xbind's own page, which needs no scaffold (the
  sign-ins and the agent's preferences were already reachable from the
  Agent tab and the agent's dock). An old shell's settings code meets
  nothing it doesn't know: no route, prefs key or alert changed.
- **The scaffold's new file is a sibling**: `shell/shell-settings.js`,
  imported relatively by `bx-shell.js`, which keeps its name. The window
  is xbind's (`/vendor/bx-settings.js` and what it loads), imported on
  the chip's first press. The shell's siblings keep their exports
  (`appearanceRows`, `accountMenu`, `dismissedRow`, `openDevices`), now
  drawing the window's rows.
- **A current shell on an older xbind** (a downgrade) finds no
  `/vendor/bx-settings.js`: the import fails and the chip opens the small
  menu, built from the same sections (Appearance, Account, Devices — its
  two buttons and the devices panel as a modal — Notifications, This
  screen), without xbind's sections.
- **Additive wire.** New: the page `GET /xbin/settings` (rule 2), and the
  modules under `/vendor/` (rule 3). The person's settings are where they
  were — the prefs keys `theme`, `density`, `settings` (the font size) and
  `dismissed`, this browser's grid scale and device theme — and one new
  browser key, `localStorage['xbin-settings-section']`, the last section
  shown.

## Tiles named with their icon (D369)

- **Old shells** (rule 4) keep their glyphs: on this xbind they draw what
  they drew. What xbind draws itself shows the icons at once — a tile
  window's title bar, the inbox and its pop-ups, Settings ›
  Notifications, the mobile screen editor, Open tile ▸'s rows (xbind's
  menu, from the item's `tile`, which an old shell doesn't set: its rows
  keep their glyph place), the workspace agent's dock, the limits and
  partitions pages. `bx builtin update` brings the rest: the sidebar,
  every screen mode's window heads, the Tiled switcher, pop-outs, the tile
  admin pop-up, the admin console's and the organisations tile's lists,
  the workspace agent's page.
- **The scaffold's new files are siblings**: `shell/shell-icons.js`,
  `builtin-templates/agent/ws/tile-icon.js`, imported relatively; every
  file keeps its name and exports, and `menus.js`' items gain a field.
- **A current shell or page on an older xbind** (a downgrade) finds no
  `/vendor/bx-tile-icon.js`: the scaffold's pages import it dynamically,
  keep today's glyph as the element's child and style an undefined
  `<bx-tile-icon>` as `display: contents` — every row is as it was. On an
  xbind whose rows carry no `iconImage` the element shows that child too,
  never a broken image.
- **Additive wire.** New: the module `/vendor/bx-tile-icon.js` (rule 3)
  and its requests to `GET /tile-icon`; no prefs key, no browser key.

## A terminal's mounts and kernel surface (D307)

- **On upgrade:** nothing on disk changes. From the upgrade on, a tile
  terminal, an agent session and a tile sandbox cannot mount, unmount or
  re-flag a filesystem; an admin's session holds no `CAP_SYS_PTRACE`;
  `/dev/fuse` is not in their `/dev`; io_uring and the rarer socket
  families are refused. A security fix: an admin's session could get out of
  its tile's scope through its own mount table (the changelog entry is
  marked BREAKING, with
  [changes/2026-12-13-terminal-mounts.md](changes/2026-12-13-terminal-mounts.md)).
- **Who sees no change:** tile backends; a container-host tile's backend
  (`cap:containers`); a VM sandbox's guest; a workspace without
  `--isolate`; and every terminal in which nothing mounts, uses io_uring or
  opens a packet or netfilter socket — `apt`, builds, coding agents,
  `unshare`, Chromium's sandbox and a debugger on its own child work as
  they did.
- **The operator's levers:** `XBIN_TERMINAL_SURFACE=wide` gives back
  io_uring and the socket families, not the mounts.
  `XBIN_REQUIRE_READ_GUARD=on` is new and off by default: a kernel without
  Landlock starts sessions as before. On a kernel WITH Landlock a session
  whose read guard cannot be installed no longer starts; it used to start
  without it.
- **Downgrading** gives a terminal its mounts back, and the hole with them.

## The coding agents' versions (D339, D340)

With nothing installed, every session is what it was — but for one
read-only bind.

- **On upgrade:** nothing on disk changes, nothing is downloaded. The store
  (`XBIN_HARNESS_DIR`, `deploy/install.sh` → `$PREFIX/harnesses`; else
  `<workspace>/.xbin/harness`) is made empty at the first start, outside
  the workspace's files when the installer set it. With `--isolate` every
  terminal, agent session, guided sign-in and tile sandbox gets it
  read-only at `/opt/xbin/harness` (a path tile sandbox definitions could
  never mount: `/opt/xbin` is xbind's) and, once a release is active, that
  release's `bin/` before the base's `PATH` — unless the sandbox's own
  image carries it at least as new; a tile sandbox definition's or a
  command's own `PATH` still wins. Without `--isolate` nothing
  changes at all. Auto-update (`harnessAutoUpdate`) starts off: nothing is
  looked up on xbind's own schedule until an admin switches it on.
- **Additive wire.** New routes (`/api/xbin/agent/harnesses…`), a new
  workspace setting (`harnessAutoUpdate` in `GET /workspace-settings` and
  its event; old admin consoles and `bx settings` list the settings they
  know and ignore it), a new event type (`harnesses`), a new alert kind
  (`harness-update`: an old shell shows its words and its dismiss), new
  fields of the view as it grows (`olderImages`, `updateScope`: additive),
  new optional fields on a provider row (`version`, and `hidden` for a person —
  a row with neither is byte for byte what it was) and on a person's
  agent preferences (`harnesses.<id>.hidden`), and `bx harness` (rule 6).
- **The base image** gains `/etc/xbin-harness-versions`; a base without it
  reads "unknown" built-in versions (every newer one is an update, nothing
  retires by itself).
- **Preferences files** of any version keep loading: an entry that holds
  only `hidden` is kept, and keys inside a harness's entry that this xbind
  doesn't know are kept as they were (as unknown top-level keys always
  were). An xbind before D340 ignores `hidden` and drops it when it writes
  the file: the harness is offered to that person again.
- **Downgrading** an xbind ignores the store: every session runs the
  image's own coding agents again, and the store's directory and
  `state.json` stay untouched for an upgrade back. An older xbind keeps
  `harnessAutoUpdate` in the settings file (it keeps every key it doesn't
  know) and never reads it.
- **The settings window's two sections** (D340) are xbind's
  (`/vendor/harness-admin.js`, `/vendor/harness-prefs.js` and what they
  load, rule 3): a shell with the window gets them with xbind. **Old shells
  and old admin consoles** (rule 4) show neither and keep working: an old
  shell's small menu has no sections of xbind's, and an old console has no
  coding agents tab; the person's own section is on `/xbin/settings`
  (`#coding-agents`), the workspace's too for an admin
  (`#workspace-coding-agents`), and `bx harness` does it from a shell.
- **A current admin console on an older xbind** finds no
  `/vendor/harness-admin.js`: its workspace → coding agents tab says, in
  one line, that this xbind is older than the coding agents' versions;
  every other tab is as it was (the module is imported when the tab is
  first shown, never with the console).
- **Launchers** honour `hidden` as soon as this xbind serves them: the
  coding agents a person hid are folded under "Hidden by you", one step
  away. On an xbind before D340 nothing is hidden. The way to the setting
  asks the shell through a window event (`bx-open-settings`); a shell
  from before it doesn't take the event, and the setting opens as
  `/xbin/settings#coding-agents` in a new tab. The new scaffold code is
  in `shell/shell-settings.js` (the window's sibling, D341) and the admin
  console's new sibling `tabs/harnesses.js`, imported relatively from
  `plain-tabs.js`; no file is renamed.
- **Additive wire:** `GET /agent/harnesses?peek=1` (the same answer,
  without counting as an admin opening the section).

## xbin Agent, the default coding agent (D342)

xbin Agent is a fifth coding agent, first in the catalog: the workspace
agent's own build started as a tile's coding agent, on the workspace's
LLM connector only.

- **A new default, for people who never chose one, where a model is
  connected.** A start that names no coding agent — the tile window's
  launcher and Agent tab, `bx agent run` without `--provider` or
  `XBIN_AGENT_PROVIDER`, `POST /term/sessions` without `provider`, a
  start by the person's workspace agent — opens xbin Agent wherever it can
  run for that person on that tile. It can't (and the pick is exactly what
  it was) without a connector, with `bx llm sessions agents=off`, where no
  model the person may use there is offered, where a harness list keeps
  it out, or in an install that lacks its build. **A choice a person
  saved still wins**: their default coding agent (Settings, Coding agents,
  or the launcher's last pick — `harness` in their agent preferences), the
  one remembered for a tile and their preference for the sessions their
  agent starts; so does a start that names one. To keep the old default
  for everyone: switch xbin Agent off (Settings, Workspace, Coding agents,
  Shown, or leave `xbin` out of `PUT /agents/policy` `harnesses`); for
  one person: pick another default, or hide it.
- **`bx agent run` in a terminal is the base image's `bx`.** The image a
  release ships carries the release's `bx`; a terminal whose layer is
  still pinned to a base image from before D342 (base auto-update off)
  runs that image's `bx`, which names `claude` when no `--provider` is
  given — as it always did. `--provider xbin` names xbin Agent there.
- **Stored harness lists** (the workspace's bounds, an org's own rules, a
  pin) were written before xbin Agent existed: each that allows anything
  shows it as it is read — nothing about the other four changes, and an
  empty list stays empty. At the store's next write — any change of
  people, orgs or agent rules — xbind records the catalog the lists know
  (`agentCatalog`) in `data/agents-policy.json`, a file of its own beside
  `users.json`, and stores each such list with `xbin` in it; from then on
  a list that leaves xbin Agent out is a choice. **A downgrade keeps the
  choice:** an older xbind never opens that file, so after it has
  rewritten `users.json` (dropping every key it doesn't know) the upgrade
  still reads the lists as knowing xbin Agent. One case stays on the safe
  side: a list an admin saves *on* the older xbind (which knows four
  coding agents) leaves xbin Agent out after the upgrade — hidden until
  they tick it. An older xbind that reads a list naming `xbin` refuses a
  change to those rules that keeps the list (it knows no such harness)
  until the list is set again — set it on the older xbind, or upgrade
  again. While `data/agents-policy.json` can't be read, no coding agent is
  added to any stored list, and xbind's log says so.
- **Nothing new on the base image, nothing downloaded.** Its program is
  the workspace agent's release build, which every release already ships
  (`bin/sealed/wsagent-<id>`): every agent session's sandbox gets it
  read-only at `/opt/xbin/bin/xbin-agent` (`/opt/xbin` is xbind's), the
  version is xbind's, and a tile sandbox pinned to an older base image
  runs it all the same (a static file). An install without that build
  lists xbin Agent as unavailable, with why. A development xbind compiles
  it once into `.xbin/build/xbin-agent/<id>/` (xbind's own data) and
  removes the builds of other sources there.
- **Additive wire.** A provider row gains `default` (on the one row a
  start that names none opens on), `hostProgram` and `connectorOnly` (on
  xbin Agent's), and xbin Agent's row may carry `unavailable` without
  `?cwd=`; clients that ignore them offer xbin Agent like any coding
  agent, and its start is refused with the reason where it can't run.
  `GET /agent/harnesses` gains a first row with `partOf: "xbin"` (its
  update and use answer 409). `GET /agents/policy`'s `knownHarnesses`
  gains `xbin`. `POST /term/sessions` takes no `provider` (it was a 400).
- **Old clients.** The iOS app and old shells list xbin Agent from `GET
  /agent/providers` with its name and modes; an old launcher that picks
  the first row it is offered opens it where it can run, as the server's
  default does.

## Held while an agent works

D344. While a coding agent works on a tile — from the moment it takes a
prompt until its turn ends, it stops to ask its person, or its session
ends — the tile's frames reload and its backend rebuilds **once, at the end
of the turn**, instead of on each save; nothing happens at a turn's end that
saved nothing. A person's own saves while an agent works on the tile wait
too: the tile window's status bar says *Reload held* with the number of
changed files and offers **Reload now**, one click. Nothing else changes:

- **Every save is still seen.** The rescan, grants and manifest handling,
  `deps` and go.work run on each save as before; only the frames' `reload`
  and the rebuild wait, and when they come they are today's events
  (`reload`, `build-start`, `build-ok`/`build-error`, or `deployments` op
  `reload`/`build` for a non-primary live reload target), once. A tile
  nobody's agent works on, a tile whose live reload a person paused, and
  every save of a workspace with no coding-agent sessions behave byte for
  byte as before.
- **An agent's own calls see its new code.** A session that holds its tile
  and calls that tile with its own token (`/api/<tile>/…`) gets what it
  saved built first; the answer gains `X-XBin-Build` (and, after a failed
  build, `X-XBin-Build-Error`) — new response headers, absent on every
  other answer. A failed build serves the generation before it, as a failed
  save always did.
- **Additive wire.** New routes `GET`/`POST /api/xbin/tile-build` (the
  tile's hold; build now, with a structured result), a new event type
  (`hold`), a new optional field `hold` on `/tile-status` (absent while the
  tile isn't held), a new workspace setting `agentTurnHold` in `GET
  /workspace-settings` and its event (old consoles and `bx settings` list
  the settings they know), and `bx build` (rule 6). Old clients that ignore
  the event still get the `reload` at the turn's end.
- **A build now that fails** sends its `reload` right before the
  `build-error`, in the order of a save. It sent it last, which every
  client takes as the end of the failure: the card showed the page as if
  all were well. The two events and what they carry are the same.
- **The setting.** `agentTurnHold` (on by default; `bx settings set
  agent-turn-hold off`, or the settings window's Workspace → Coding agents)
  restores the old behaviour: every save reloads and rebuilds at once,
  while an agent works too, and what was held is built at once. Unreadable,
  it reads off. An xbind before D344 keeps the key in the settings file and
  never reads it.
- **Nothing to migrate or clean up.** The hold lives in memory beside the
  save router: no file, no record, no checkpoint; a restart ends the
  sessions and the holds with them. A downgrade loses nothing.

## Sub-agents and scheduled jobs (D345, D346)

xbin Agent starting other coding agents as sessions of their own, and
prompts xbind runs as tile agent turns on a schedule. Neither does anything
until a person turns it on: a person's sub-agent switch is off by default,
and a job exists only once a person makes one or enables an agent's
proposal. A workspace that does neither behaves as before.

- **Additive wire.** New routes `/agent/jobs…`
  ([protocol/agent-jobs.md](/docs/protocol/agent-jobs.md)), new events
  `agent-jobs` and `subagent`, `parent` on session rows and history
  entries, `from` and `child` on `message.delta`, the workspace setting
  `agentJobs`, the policy key `subagents` (`GET/PUT /agents/policy`), the
  preference key `subagents` (`GET/PUT /agent/prefs`), `bx agent jobs`.
  Old clients ignore them; a sub-agent shows in an old Agent tab as one
  more session of the person's.
- **On disk.** A job is a file of its own, `data/agent-jobs/<id>.json`;
  the workspace's `subagents` policy, once an admin switches it off, is
  kept in `data/agents-policy.json` (beside the harness lists' catalog,
  D342); nothing that exists is rewritten for either.
- **A downgrade.** An xbind before D346 leaves `data/agent-jobs/` as it is
  and runs no job (its `/agent/jobs` routes answer 404); upgraded again,
  the jobs are there as they were, and one that fell due meanwhile runs
  once. It keeps `agentJobs` and `agentTurnHold` in the settings file and
  a person's `subagents` preference as they are, ignoring them. It lists
  xbin Agent's past sessions in agent history (provider `xbin`) and
  answers a resume of one with 400 (it knows no such provider). It never
  opens `data/agents-policy.json`, where the workspace's `subagents`
  policy is kept: its rewrites of `users.json` (any change of people, orgs
  or agent rules) lose nothing of it, and a workspace that had switched
  sub-agents off still has them off after the upgrade. While that file
  can't be read, sub-agents are off for the workspace and xbind's log
  says why; it is read again at each start, and an admin's change of the
  agents policy writes it anew.

## Agent sessions' model requests, kept for Diagnose context (D354)

The LLM connector keeping, with each agent session, what its coding agent
sent its model ([llm.md](/docs/llm.md#what-is-kept-of-an-agent-sessions-calls)).
On by default; a session that keeps nothing behaves exactly as before, and
no call is sent, held or answered otherwise with it on (the bytes the
upstream and the client get are the same: tested).

- **Additive wire.** The key grant's `session`; the connector's switch
  `sessions.keep` (`GET/PUT /llm/config`, `GET /llm`, the host file's
  `sessions.keep`, `bx llm sessions keep=`); the preference key
  `keepRequests` (`GET/PUT /agent/prefs`); `DELETE /agent/requests`; the
  trace protocol's refusal code `unavailable` (503). Old clients ignore
  them; an agent session's connector notice gains a sentence.
- **On disk.** New files only, beside nothing an older xbind reads:
  `data/agent-trace/`, laid out as `data/agent-history/` is, one
  `<session id>.trace` per session that kept something — sealed, mode
  0600 in 0700 directories. Nothing that exists is rewritten: the history
  files, the usage counters and the preferences are as they were.
- **A downgrade.** An xbind before D354 never opens `data/agent-trace/`:
  it keeps nothing new and leaves what was kept as it is — sealed — and its
  own pruning and deletion of history entries don't reach it, so an entry
  deleted meanwhile leaves its capture behind until the person deletes
  what is kept (Settings, You, Coding agents) or their account goes.
  Upgraded again, what was kept reads as before. It keeps a person's
  `keepRequests` preference and the connector's `sessions.keep` as they
  are, ignoring them. Nothing walks `data/agent-trace/` at a boot, a save
  or an upgrade: a session's file is opened when the session starts or a
  reader is admitted to it.

## The notification inbox (D347)

Every notification a person gets is now also a row in their inbox, which
xbind keeps under `data/inbox/inbox.db` ([protocol/notifications.md](/docs/protocol/notifications.md)).
What existing senders and apps see:

- **A tile that notifies changes nothing.** `POST /notify` without the new
  fields (`level`, `group`, `expires`, `needs`) is pushed exactly as before:
  the same kinds, link, collapse, payload fields and truncation, the same
  limits and the same answers, which only gain `id` and `level` (and
  `limited` past the tile's row budget, which lowers the row, never the
  push). `xbin.NotifyUserWith` sends today's bytes when the new fields are
  empty. The agent template's notifications carry their levels (what waits
  for a person is `important`; "every task is finished" is `quiet` and no
  longer pushed) and its models can notify their person with `notify_user`
  (agent template API.md §Telling a person); its `xbin_call` no longer
  reaches `POST /notify` or `POST /tile-report`.
- **Scheduled jobs (D346) say when they notify.** A job's `notify` is
  `always` (every run's end, as every job did) or `failures` (a failed,
  stopped or waiting run, and what its agent tells its person with the
  door's `notify_user`). **A job that exists keeps `always`** (its file
  names none); a new one is `failures` unless its maker chooses. A run's
  prompt ends with a line saying which applies. An xbind before this
  ignores the field — every run notifies — and its next write of that job
  drops it, so after an upgrade again the job is `always`: louder, never
  silent.
- **Tile agent sessions** are offered one more door tool, `notify_user`
  ([agent-tools.md](/docs/agent-tools.md#notify_user)): its rows are the
  tile's (`sender: tile`, kind `tile.notify`) and link the session
  (`agent/<session>`); an old app opens that link as it opens an agent
  session's notification.
- **A muted tile** is a tile capped quiet: its notifications are kept in
  the person's inbox, quiet, and still never pushed (they were dropped);
  being stored, they count against the tile's 120-an-hour call limit
  (they cost nothing before). `GET`/`PUT /push/prefs` read and write the
  same mutes.
- **xbind's own pushes** — agent sessions' requests, questions and turn
  ends, scheduled jobs, partition and account notices, the workspace
  agent's — go out as before; each is also a row. One exception: a tile
  agent session's turn whose own `notify_user` reached its person at
  `normal` or `important` (from D438 at any level it asked for) ends without
  xbind's "Agent finished" row and push beside it (one notification for one finish; a turn that ends in an
  error is still said).
- **Past its call limit, a tile's notification is kept quiet.** Over 120
  calls an hour (20 at once) a tile was refused (429: nothing stored or
  pushed). Now up to 120 more an hour are stored as quiet rows — never
  pushed, no badge — answered 202 `{level: "quiet", limited: true, why}`;
  only past those is it refused (429 + `Retry-After`, as before). Nothing
  a tile got before is taken away: what was refused may now be kept. A
  tile that retried after `ErrNotifyRateLimited` now gets no error for
  those (`NotifyUserResult` says `Limited`, `Why`), so it doesn't send them
  again: they are in the inbox, quiet, not pushed later. An xbind without
  the inbox refuses past the limit as before.
- **An old app** ignores the payload's new fields (`id`, `level`, `group`,
  `badge`) and taps open the same links. It gets no new kind of push: the
  clearing push `inbox.clear` goes only to a registration that lists the
  kind `inbox`, which an old app never did (nor does one that lists no
  kinds).
- **The iOS app with the inbox** uses it only where `inbox/1` is listed:
  there it also registers the push kind `inbox` — under which xbind sends
  `inbox.clear`, a background push naming the rows handled elsewhere —
  reads the rows, marks an opened one read, and takes off the phone what
  was handled elsewhere. Against an older xbind it registers, draws,
  badges and opens exactly as before, and its sweep alone takes handled
  rows off the phone (an older xbind accepts the kind and sends nothing).
- **An older relay** (one whose `GET /v1/workspace` lists no `background`)
  gets no `inbox.clear`, as it gets no `agent.clear`: the app's sweep does
  the work.
- **An old shell** (rule 4: the scaffold isn't rewritten at boot) has no
  chip: the inbox is on `/xbin/inbox`, xbind's own page, which needs no
  scaffold — the list, its filters, History and Restore, a row opening
  its place in the workspace by link (`/?tile=…&at=…`, `&session=…`,
  `&job=…`, `/xbin/agent?request=…`, `/xbin/agent#c=…`). Its person
  learns of the page through one alert, as the workspace agent's page was
  introduced (D232): `GET /alerts` carries kind `inbox-page` for them —
  their own session, the shell they drive — while an important row is
  unread or a row waits for them, its words naming `/xbin/inbox`, its
  `dismiss` `/notifications/page/dismiss`. Every shell back to before the
  baseline shows an alert's text and posts its `dismiss` route, so an old
  shell shows it with the code it has; Dismiss ends it for that person for
  good, and so does opening `/xbin/inbox` (the page posts the same route).
  xbind can't tell a shell with the chip from one without — a workspace's
  shell is its own copy — so a current shell leaves alerts of this kind
  out (`shell/shell-inbox.js` `shownAlert`). The event type
  `notifications` is new; clients ignore what they don't know. A shell
  with the settings window (D341) gets xbind's Notifications rows in its
  Notifications section, above its own Dismissed row (the window joins
  the two: `joins` in `/vendor/settings-registry.js`); one without the
  window keeps its small menu as it was.
- **The scaffold's new file is a sibling**: `shell/shell-inbox.js`,
  imported relatively by `bx-shell.js`, which keeps its name. Everything
  it shows is xbind's (`/vendor/bx-inbox.js` and what it loads: the panel,
  the popups, the chip's look), loaded when the shell starts. Tiles'
  toasts (`xbin.notify`) are the shell's own, as before, and separate.
- **A current shell on an older xbind** (a downgrade): the import of
  `/vendor/bx-inbox.js` fails and the shell draws no chip; where the
  module is there but the inbox isn't this person's to read — the routes
  answer 404 (no inbox), 403 (a view of someone else) or 503 (a store
  that couldn't open) — no chip either. The rest of the top bar is as it
  was.
- **The web reads what it shows.** The Agent tab with a session's
  transcript on screen, the workspace agent's dock open, a tile's
  Scheduled tab and `/xbin/partitions` mark the rows of what they show
  read (`POST /notifications/read`, the person's own session; from D438 the
  quiet ones alone): a page
  tells xbind, which can't know what a tab shows. Two new browser keys:
  `localStorage['xbin-inbox-filter']` (the panel's filter; a filter it no
  longer has shows all) and `['xbin-inbox-down']` (how far the pop-ups were
  dragged down, D438). `['xbin-inbox-closed']` is gone with what it held, the
  pop-ups closed in one browser alone: such a row is still unread, so it
  stands again once, until it is done or dismissed.
- **Additive wire.** New routes `/notifications…` and `/notify/resolve`,
  the page `GET /xbin/inbox` (rule 2) and its modules under `/vendor/`
  (rule 3), the `notifications` event, `inbox/1` in `GET /devices/push`
  and `GET /whoami` `features`, and the SDK's `NotifyUserResult`,
  `ResolveNotification` and `UserNotification`'s new fields (an older xbind
  ignores them; a resolve against one wraps
  `ErrNotificationsUnsupported`).
- **Buttons are additive** (D423). `POST /notify`'s `actions`, a row's
  `actions` and `acted`, the payload's `count` and `actions`, `POST
  /notifications/<id>/act`, the SDK's `UserNotification.Actions`: without
  them every byte is as it was. An older xbind ignores `actions` and stores
  the row without them; an older app shows the notification without buttons;
  an xbind downgraded to one before them keeps the rows and drops their
  buttons as it next writes one (the calls are in a bucket of their own it
  never reads).
- **A notification that isn't quiet stands until it is done** (D438). It no
  longer ends because it was opened, was on the web's screen, or was read on
  another device; dismissing it on the web leaves it on the phones, and the
  other way round. What each client and sender from before sees:
  - **An older shell and `/vendor/bx-inbox.js`** (a page open across the
    upgrade): it draws by `state` and counts by `counts.unread`, both of
    which are now answered for the web, so it stays right: a row it marks
    read stays `unread`, counted, in place; a row it dismisses goes from the
    web. An older scaffold on the new chrome (the usual case: the shell is the
    workspace's copy, the chrome xbind's) has all of it but two places: the
    pop-ups stand under the window's own top edge, not under a banner that
    moved the bar, and over a tile's pop-out rather than beside it. Its
    `atSource` is asked no more. `away`, `opened`, `picture`, `counts.web`, `counts.app` it ignores.
  - **The app from before it** (`inbox/1`): `state`, `counts` and `badge` are
    answered for the app. Opening a notification that isn't quiet no longer
    takes the others' copies away or lowers the badge; dismissing the row in
    the app does. It shows a quiet push as passive (its `level` says so, and
    has since D347), takes the alert away on `inbox.clear`, and draws no icon
    and no picture. It registers with its `kinds`, so it gets nothing it
    didn't ask for.
  - **The app of this release on an xbind from before it** (`inbox/1` alone):
    as its last one did. Opening a notification ends it everywhere, and an
    alert swiped away is told to nobody: there a dismissal would be the
    web's too.
  - **A quiet notification is now pushed**, silently: a person who never
    chose gets them so (`phoneQuiet: silent`); one who chose `none` keeps it.
  - **A tile that says `read`** (`POST /notify/resolve {state: "read"}`,
    `xbin.NotificationRead`) for a row that isn't quiet marks it `opened`: it
    stands until `resolved`. An agent template's instance from before does
    this when its person opens a conversation, so its questions and failures
    stay until they are answered or put away; the next template says
    `resolved`. A tile that never resolved what it sent leaves it to its
    person to put away: louder than before, never quieter.
  - **The agent template** of this version on an xbind from before it: the
    levels it always sent (a finished turn isn't told of, a pull request ready
    for review and a non-secure conversation's question are `normal`), and what
    was seen is over there, as it was. An older build of its backend on the same
    database (a blue/green swap, an update taken back) ignores the columns
    `notify_log` gained and ends what it knows how to; its chat's cards say
    nothing of `notice`.
  - **A tile that sends no `level`** sends `normal`, as before.
  - **Rows from before.** Read then: read now, not counted, gone a week
    after. Unread then: they stand; xbind's own "finished" ones are read as
    quiet. Nothing is rewritten: a row changes on disk when it next changes.
  - **A downgrade.** The store's schema is the same; an older xbind ignores
    `away`, `opened`, `picture` and `person` and drops them from a row it
    writes, so a row put away on one surface alone stands again on both.
  - **The SDK on an older xbind**: `NotifyFinished`, `NotifyNeeds`,
    `NotifyKnow` send what it reads; `NotifyDone` is its resolve (from
    `inbox/1`; before that the error wraps `ErrNotificationsUnsupported`).
    It ignores `person` and a picture's path; it can't read a body as long as
    a picture's, so the SDK sends the notification again without one.
  - **`Waits` and `NotifyWaiting`** (`POST /notify/waiting`) on an xbind without it:
    `ErrNotificationsUnsupported` (said once in the log by `Waits`, which then stops
    asking), and nobody is told: sending each
    thing by itself would tell it again with every call. A tile that must run on
    both sends `NotifyNeeds` there. Downgraded, an xbind keeps the lists' rows and
    ends none of them (its person puts them away); upgraded again, the next call
    finds who was told as it was.
  - **What its person had put away and is then done** reads `resolved` in history,
    where it read `dismissed`.
  - **The agent door's `notify_user`** gains `done`; an xbind without it
    refuses the argument.
- **Nothing walks.** Opening the store reads no row; a person's rows are
  read, pruned and expired when that person's inbox is touched. A store
  that can't be opened leaves the workspace without the inbox (said in the
  log; the routes answer 503) and every notification pushed as before.
- **A downgrade.** An xbind before D347 never reads `data/inbox/` (left as
  it is) and pushes as it did; the mutes are in `push.json` as it reads
  them, because every cap change is written there too. A tile muted or
  unmuted on the older xbind is taken over at the person's next touch after
  the upgrade. What was notified while downgraded has no row.

## Hidden agent notices

- **Additive wire.** A `notice` event gains `info: true` where xbin
  writes a line that is information alone
  ([protocol/agents.md](/docs/protocol/agents.md) → `notice`); a client
  that doesn't know it shows the line as before. The person's `dismissed`
  pref gains a kind, `notices` (the line's words → when), in the shell's
  bucket ([elements.md](/docs/elements.md) `<bx-grants>` → Dismiss).
- **Old transcripts.** Lines logged before the mark — a past session's,
  a resumed one's replay — carry no `info` and are never hidden, nor
  offered the ×: they show as they did.
- **An older shell** (its own copy of `shell/shell-alerts.js`) counts the
  new kind in its settings window's Dismissed and brings it back with
  Show dismissed: both go over `/vendor/bx-dismiss.js`'s `KINDS`, which
  holds it; its count chip names the kind `notices`. A current shell
  imports nothing new from xbind's modules, so it runs on an older xbind
  too (which neither offers nor counts the kind).
- **Downgrading:** an older xbind's pages keep the `notices` key as they
  read and write the pref (they keep a kind they don't know), and draw
  every line.

## Switched-off tiles leave the shell (D351)

- **What an upgrade does to an existing workspace:** nothing on disk. No
  tile's state changes, nothing is moved, no screen is rewritten.
- **A tile that is `disabled` today leaves the shell** once the workspace
  runs this release's shell (a new workspace at once; an existing one after
  `bx builtin update`, which offers it): it is out of the sidebar (behind
  *show hidden*, with `hidden` ones), out of *Open tile*, and no screen
  draws its card. Each screen keeps its place, so enabling it brings the
  card back where it was. It waits in the admin console (Runtime →
  components, **enable**), where a workspace admin switches it on again;
  its managers can from its tile menu (*show hidden*) or with `bx enable`.
  A `hidden` tile, which only left the sidebar before, now also leaves
  every screen. The shell's tile menu and popover offer **Disable** alone
  (Hide is not offered any more: Disable now does what it did, and more);
  `hidden` stays a state of the wire, of `bx hide` and of the admin console.
- **Unchanged:** a disabled tile's terminals and agent sessions keep
  working (nothing ends them), its API answers 409 as before, and the
  routes, `bx enable|disable|hide|unhide` and the admin console are as they
  were.
- **Narrowed, in every shell, old ones and the app included:** a document
  of a `disabled` or `hidden` tile loaded as a page or a frame is xbind's
  own page saying it is switched off and who switches it on (409,
  `X-XBin-Lifecycle`), where it was the tile's page, whose API calls all
  answered 409. An older shell that still draws the card shows that page in
  it. The tile's other files and its HTML read as a file are served as
  before; the workspace chrome, the essential tiles under `tiles/` and the
  system components never get the page.
- **Downgrading:** an older xbind serves the tile's own page again, and an
  older shell draws the card again; nothing was written that it would read.

## Deleting a tile (D351)

- **What an upgrade does to an existing workspace:** nothing. Nothing is
  deleted, moved or rewritten until a tile manager deletes a tile.
- **Additive:** the routes `GET /tiles/delete-preview`, `POST
  /tiles/delete`, `GET /tiles/deleted`, `GET /tiles/deleted/{id}`, `POST
  /tiles/deleted/{id}/restore`; the admin-only event `deleted-tiles`;
  `/alerts` kind `tile-delete`; `hidden` in `GET /backups` (only when a
  version is left out). `xbin.json` and `users.json` gain no key: a delete
  only removes the deleted tile's own rows from them, so an older xbind's
  rewrite of either loses nothing.
- **The holding area** `data/deleted/` (and `.xbin/deleted/` when `.xbin`
  is on another filesystem) is xbind's own: under `data/`, which no
  sandbox sees and no periodic walk reads, one directory per deleted tile
  with its record and its stores at their workspace-relative paths, and
  `data/deleted/log.jsonl`, a line per delete, rollback, restore and wipe.
  A record is removed only by its wipe (below) or by its restore.
- **Answers that change, and only for a deleted tile's path:** `POST
  /restore` of a path whose tile was deleted, with no tile there since, is
  409 naming the record (it was a restore from the archiver); `GET
  /backups?component=` leaves out the versions sealed under a key the
  record holds. A new tile at the path starts with nothing of the deleted
  one — no kv bucket, vault, data, deployment or terminal state, agent
  history, job, lifecycle row or backup key — where a tile made at a
  removed tile's path used to inherit some of them.
- **Downgrading:** an older xbind never reads `data/deleted/`: the held
  tile is no tile there, nothing of it is at any path it reads, its backup
  keys are held too (so it can't reuse them for a new tile at the path),
  and it changes nothing in the area (`test/downgrade_tiledelete_test.go`
  boots the previous release on a workspace holding a tile). It may make a
  new tile at the path; this xbind then refuses that record's restore until
  the path is free again.
- **The wipe (D352).** What an upgrade does to records an earlier build
  of this release left: a record is wiped when its time comes — 7 days
  after its delete, at once when an admin asks, later when one postpones
  it — and **a record that was already due when xbind starts waits 24
  hours from that start**, its admins and managers told: an upgrade, a
  restart after a long stop, or a host snapshot restored never wipes
  anything at once. Additive: the routes `POST /tiles/deleted/{id}/wipe`,
  `…/postpone`, `…/archive` and `GET …/archive/{ticket}`; the record's
  state `wiping` and its fields `wipe` and `postponed` (a record of state
  `wiping` is refused for every act an older build knows — restore,
  archive); `wipe`, `archive` and `postponed` in `GET /tiles/deleted`, and
  the records a person whose partition data they hold now sees there;
  the `deleted-tiles` event's ops `wiping`, `grace`, `postponed`,
  `wipe-failed`, `wiped`; `/alerts` kind `tile-wipe`; the inbox kinds
  `tile.deleted`, `tile.deleted-mine`, `tile.wipe-soon`, `tile.wipe-grace`,
  `tile.wipe-failed`, `tile.wiped` (sender `xbin`, group
  `xbin/deleted/<id>`); `data/vault/.backup-keys/erased.json` gains a
  tombstone per wiped backup key, as a key erase always wrote; the area's
  log gains `wiped` lines with `deleted`, `began`, `destroyed` and
  `shred`. `POST /tiles/delete {wipe: "now"}` now begins the wipe (it
  recorded it due before, and a restore of it worked until a wipe ran).
  The test knob `XBIN_TEST_WIPE_CLOCK` shifts the wipe service's clock and
  is for tests only. Likewise `XBIN_TEST_MACHINE` (a fixed machine in place
  of the host's memory and disk readings, for the limits' UI tests): tests
  only, warned about at boot, never a setting. **Narrowed:** a person's page or frame request for a
  deleted tile's path, while its record stands and no tile is there, is
  xbind's 410 page saying it was deleted (`X-XBin-Lifecycle: deleted`)
  where it was a 404; an older shell that still draws the card shows it. **Downgrading:** an older xbind never wipes and never
  reads `data/deleted/` — a record it meets waits, `wiping` ones included,
  and nothing in the area changes (`TestDowngradeWipingTile`); back on
  this release, a wipe a crash or a downgrade cut short goes on forward,
  and one that fell due meanwhile waits its 24 hours from the start.
- **The surfaces (phase 3).** An **older shell has no Delete…**: its tile
  menu offers Disable as before, and a workspace that keeps it deletes from
  the admin console and `bx` — both new with this release, the console's
  tab arriving with `bx builtin update` like the shell's line (rule 4: new
  siblings, `shell/shell-delete.js` and `tiles/admin/tabs/deleted.js`,
  imported relatively by files that keep their names). The dialog, the
  console's tab, its sheets and the partitions page's card are xbind's own
  modules (`/vendor/bx-tile-delete.js`, `/vendor/bx-tiles-deleted.js`,
  `/vendor/tiles-deleted-sheets.js`, `/vendor/tile-delete-words.js`,
  `/vendor/tile-delete-css.js`, `/vendor/partitions-deleted.js`), which
  the scaffold imports only when first asked for, so a **current shell or
  console on an older xbind** (a downgrade) draws as before and its
  Delete… or Deleted tiles says in one line that this xbind doesn't offer
  it yet. An xbind whose routes are older than a control — the wipe's
  `wipe`, `postpone` and `archive` routes, a GPG recipient — answers a
  plain 404 or 405 (or 501): the control says the same, and `bx` exits 6
  with those words. The `deleted-tiles` event now also reaches the admin
  console's frame an admin drives (additive). The components list's
  lifecycle filter and its *switched off* count find the switched-off
  tiles the shell no longer lists. Nothing is written by any of it but
  through the routes above, and a person's dismissed Undo notices
  (`localStorage`, this browser only).
- **What a restore offers, judged for the restorer, and a page for every
  manager (2026-12-17).** Additive wire: each binding and grant of a
  restore's `offer` gains `may` (always, from this xbind), `why` and
  `needsAdmin` — the verdict of `POST /bindings`' and `POST /grants`' own
  checks for the person restoring, which stay the gate; the delete
  preview's `consumers`, `own` and `grants` gain `needsAdmin` and `why`,
  and its warnings `NEEDS AN ADMIN`; the page `GET /xbin/deleted` (rule 2)
  and `/vendor/deleted-page.js`; inbox rows about a deleted tile link
  `xbin/deleted#deleted=<id>` for its manager who is no admin (an admin's
  stay `c/tiles/admin/#deleted=<id>`). **An older shell** (v0.3.79's
  included) imports xbind's own `/vendor/tile-delete-words.js` when its
  Undo runs, so it already ticks only what the person may: the rest are
  `admin` rows, shown under its "Only a workspace admin puts this back"
  with the binding by name and xbind's words, never sent. Its route
  strip's words for a deleted tile stay its own ("by a workspace admin or
  its managers"); xbind's notices and `/xbin/inbox` carry the page's link.
  **An older `bx`** reads no `may`: it tries every entry as before, and an
  entry the route refuses fails it (exit 1) with the route's words — the
  tile itself is restored. **The app** reads the same offer: until it
  learns `may`, it may preselect an entry the route then refuses.
  **Downgrading:** an older xbind sends no `may` (every entry offered, as
  before) and has no `/xbin/deleted` (404); a row already in the inbox
  keeps its link, which then answers 404.

## Diagnose context (D355)

- **Chat kit revision 8** is additive: the kit draws Diagnose, Inspect
  request and Why? only for a host that sets `ChatCtx.diagnose`. An agent
  template instance from before it (and any tile's chat) sets none and
  draws exactly as before; Copy as Markdown stays its row's first button.
- **An instance from before the debugger** has no entry anywhere and no
  `debug/`: nothing changes for it until its template update is merged.
  An instance with the update shows its entries only where this xbind
  serves the debugger kit it needs (`/vendor/trace/rev.js` `TRACE` ≥ its
  `NEEDS.trace`) and its `debug/` is there; on an older xbind a deep link
  to its debugger says which xbind it needs. Its backend without trace
  routes (a plain 404 on `…/trace/head`) is said as "update the template".
- **Shells:** nothing of it is scaffold code. The tile window's tab menu,
  the launcher's and the jobs' entries and the overlay are xbind's own
  modules; `xbin.window`'s `spec.hash` is carried by `<bx-frame>` (an older
  shell passes the `#` through in the path it frames, as it always did).
- **The workspace agent's page** gains `xbin:agent-trace` and a `run` in
  `xbin:agent-waits`; an older dock ignores both (it reads only the fields
  it knows), and an older page sends neither: the dock's ⋯ then has no
  Diagnose context.
- **`GET /whoami` lists `trace/1` and `tile-delete/1`** in `features`,
  always, after `inbox/1` where the inbox is up — so `features` is now in
  every answer (additive: a reader that looks for `inbox/1` still finds it
  or not, as before). The iOS app shows its Diagnose context entries only
  where `trace/1` is listed, its Delete… and Deleted tiles only where
  `tile-delete/1` is: against an older xbind it shows none of them.
- **The workspace agent's native view** tells the app the conversation on
  screen with `xbin:agent-waits {ids: [], busy, draft, run}` through
  `xbin.native.agent` (the app reads `run` alone; what waits it reads from
  xbind). An app from before this refuses the message as a type it doesn't
  know, which the view ignores; that app's shield has no Diagnose context.

## The workspace agent's lines that disable or delete a tile (D353)

- **What an upgrade does to an existing workspace:** nothing. A plan holds
  such a line only when a person's agent proposes one after the upgrade.
- **Additive wire:** the plan kinds `tile.disable` and `tile.delete`;
  `confirm` in `POST /delegate/changesets/<id>/approve` and its `409
  {confirm}` and `409 {changed, danger: true}`; `danger` in an
  `agent.changeset` push's `changeset`; `line` in a row of the person's
  log; `plan` in a deleted tile's record's `by` (`data/deleted/`, which no
  older xbind reads). The lifecycle and delete routes are as they were, and
  still refuse every delegate.
- **An older page or app** shows such a line as a kind it doesn't know,
  which it can't tick (as every client since plans does). It can't approve
  the rest past it either: while a set holds one that is undecided, xbind
  applies nothing from a client that doesn't name the kind in `knows` (409
  "this app or page is older…" — review it on the web, or update the app).
  It may still reject the set. An older app offers Reject and Review on the
  notification, as for any plan, and shows xbind's title and body, which
  say what is asked.
- **Downgrading:** an older xbind (v0.3.98 and before) knows no such kind.
  A set proposed before the downgrade is listed as it was; at an approve
  its line is described again, which fails ("no such kind of change"), so
  it is never applied — the line reads `failed`, nothing is disabled or
  deleted. A plan proposed to it with such a line is refused (400). The
  `plan` of a held tile's record and a log row's `line` are ignored.

## An agent session's kept log

An agent session's whole event log, written to disk as it goes, so its
pages reach back past the in-memory ring ([protocol/agents.md](/docs/protocol/agents.md)
§The kept log).

- **Additive wire.** A page's `truncatedBy` (absent from an older xbind:
  read it as `ring`), and a `gap` event `{from, to}` inside a page where
  the kept log has a hole — a client that doesn't know its fields shows a
  gap as it does for a stream's. The page read's parameters and shape are
  as they were: an older client (the iOS app's, a page from before) pages
  further back with no change.
- **On disk.** New entries only, beside a history entry:
  `<session id>.events/` in the entry's directory, segment files
  `<first seq>.jsonl` (mode 0600 in a 0700 directory). The entry
  `<session id>.json` is written as before, with the ring's events as
  before — an older xbind reads it as it always did. An entry saved by
  v0.3.79…v0.3.100 has no kept log: its pages are cut from its events as
  before, its oldest page `truncatedBy: "ring"`.
- **A downgrade.** An xbind before the kept log reads the entries as
  before and never opens the directories beside them (its listing, its
  reads and its pruning take `.json` files alone); deleting or pruning an
  entry there leaves its kept log behind, and the next prune of that
  directory by a newer xbind removes it (one without its entry and no
  live session). Whatever removes a history directory whole — a tile
  deleted, a partition wiped, a person removed — takes them along on any
  version.
- **No walk.** A kept log is opened when its session takes its first
  prompt and when a page is read; a prune reads the one directory it
  prunes, as before. Nothing at a boot, a save or an upgrade.

## Phone notifications where people look (D393, D396)

- **With the upgrade alone** — xbind's own files, so every workspace gets
  them with no scaffold change: `/xbin/devices#push` (rule 2), the inbox
  row's trail, Settings › Notifications' first row (xbind's sentence in
  every state; Turn on for an admin; Send a test notification; Phones and
  log) and the settings window's needs-you mark on Notifications — modules
  under `/vendor/` (rule 3). A shell from before the settings window (D341)
  keeps its small menu, which shows none of xbind's sections:
  `/xbin/settings` has them.
- **With `bx builtin update`** — the workspace's scaffold copies: Settings ›
  Devices' line (push off in xbind's words, Turn on for an admin, also with
  no registration; `shell/bx-devices.js`) and the admin console's **Phone
  notifications** card (`tiles/admin/tabs/apppush.js`, a new sibling that
  `tabs/nativeapp.js` imports relatively; every file keeps its name and
  exports). Until then the old copies say what they said: the Devices
  panel's sentence while a registration waits, nothing in the console.
- **A current scaffold on an older xbind** (a downgrade): neither file
  imports anything new from `/vendor/`, so the shell and the console load
  on any xbind. The Devices line reads `GET /push/status`; where that
  answers 404 (an xbind before D391) or 403 it falls back to the sentence
  it had, under the condition it had. The card reads `GET /push/config`
  (there since the push plane): with no `errors` in it (before D391) it
  lists none, and with no route (404) it draws nothing.
- **The admins' push-off alert** (`GET /alerts`, kind `push-off`, warn)
  arrives with the upgrade: an admin's shell and admin console of any age
  show its words, which name `/xbin/devices` because an older shell or
  console shows an alert's text and nothing else. What stands beside it
  arrives with `bx builtin update`: the shell's **Turn on** button
  (`shell/shell-alerts.js`: `PUT /push/config {}` with the person's own
  session) and the console's "turn on…" link to workspace → xbin app
  (`tiles/admin/shared.js`). It has no `dismiss` route: a person's own
  dismissal hides it, keyed by its words, which carry no number or name.
- **Additive wire.** One new alert kind, `push-off` (rule 2: a reader that
  doesn't know a kind shows its words). No route, field, prefs key or
  browser key is new. xbind's section elements in the settings window get
  one more method on the object the window hands them,
  `settings.rebadge(id)`; a host's section is handed nothing new.

## The workspace agent's one row (D412, D414)

- **What an upgrade does to an existing workspace:** nothing is stored or
  read differently. The dock and the agent's page are xbind's own and
  change together; a page a browser still holds from before the upgrade
  keeps its own top row under the chrome's parts until it is reloaded.
- **Shells:** `<bx-agent-dock>`'s properties, methods and events are as they
  were. `show('needs')` opens the Approvals panel, one with
  `show('approvals')` now; `/xbin/agent?view=needs`, `#needs` and
  `xbin:agent-open {view: "needs"}` likewise.
- **Additive messages:** the chrome says `xbin:agent-chrome` and
  `xbin:agent-show`, which a page that doesn't know them ignores.
- **Pause:** the button is gone from the web; `PUT /delegate/state
  {paused}` and what it enforces are as they were. An agent paused
  before the upgrade stays paused, and the dock offers Resume.
- **The xbin app:** an app from before the upgrade keeps its shield menu;
  its caps list no `agent.menu`, `composer` rev 2 and `screen` rev 2, so the
  agent's native view gives it a short ⋯, a Sessions button and the
  `connection` line. The vocabulary's additions (`screen` rev 3 `@title`,
  `composer` rev 3 `toolbar`) are asked for with `supports()`, the rest
  (`gauge`, `spoken`, `tip`, `inline`, `level`, `open`, `marks`) are soft
  props the runtime leaves out for it. An agent template instance keeps the
  files it has until its owner upgrades it; a module of its own that
  registers `toolbar` or `menu` on `native/ext.js` still draws in an open
  conversation's bar and ⋯ (the new chat screen asks `controls`).

## Sessions on several tiles (D441)

[several-tiles.md](/docs/several-tiles.md).

- **A session on one tile is described and behaves as it did.** `tiles` is in a
  request, an answer, an event or the environment (`$XBIN_TILES`) only where a
  session has more than one; naming one tile in `tiles` opens an ordinary session.
- **Old clients** see such a session as one on its first tile: `kind`, `cwd` and an
  event's `component` are what they were. A list for another of its tiles leaves it
  out unless the request says `several=1`.
- **`bx`:** in a session on one tile, and on the host, every command means the tile it
  meant. `bx agent run` with `--tile` more than once ran on the last one; it opens one
  session on all of them now. `bx agent ls` and `history` with `--tile` ask with
  `several=1`, which an older xbind ignores; one that knows no such session opens a
  start with several tiles on the first alone, and `bx` ends that and says so.
- **xbin Agent** offers ACP's `additionalDirectories`; a client that sends none sees
  the agent it knew.
- **Permission requests** may name their rule (`_meta.permission.rule: "named"`); a
  client shows its `title` as it shows any other's.

## A tile inside another tile's directory

A member's terminal or agent session on a tile showed every tile inside its
directory that the member had no access to, writable. Such a tile is an empty,
read-only directory now where it was set apart from the outer one: it has an owner
of its own, or the member has `none` on it by name. A hole that is closed at once
(rule 11): [changes/2026-12-29-nested-tiles.md](/docs/changes/2026-12-29-nested-tiles.md).

- **Who notices:** a member who changed such a tile's files through the outer
  tile's session. They need `read` on it to see it there, and `terminal` to open a
  session on it. In the outer tile's repository, files of it that are tracked
  there read as deleted.
- **Who doesn't:** admins, and everybody whose tile has directories with an
  `index.html` or an `xbin.json` that nobody gave an owner or an access of its own.
  Those stay as they were.

The same tiles' files aren't read through the outer tile's path any more
(`GET /code/tree`, `/code/file`, `/git/diff`, `/git/log` with the outer tile as
`component`): the tree doesn't list them, a file of theirs is a `404`, also where a
link in the outer tile leads to it, and a diff or a history leaves them out. A copy of
the outer tile (`POST /clone`, `POST /templates/new`) comes without their directory.
What the outer tile's git repository holds of them can still be read there with git, in
a session and in what `POST /clone` made.

- **Who notices:** a person, their terminal, their workspace agent or another tile with
  a `code` grant, who may read the outer tile and not the nested one. They ask for the
  nested tile by its own path, and are told what they need for it.
- **Who doesn't:** who may read the nested tile, admins, and the outer tile's own pages,
  backend and build, which read its whole directory as before.

## Kernel interfaces of a tile's backend (2026-12-30)

`AF_ALG` sockets, the kernel's ciphers, are refused to a backend from this release
on. That closes a security hole, so it is done at once (rule 11). io_uring and new
user namespaces are refused from the next release on, and this one says who uses them
([isolation.md](/docs/isolation.md#kernel-interfaces-closed-to-a-backend),
[changes/2026-12-30-kernel-interfaces.md](/docs/changes/2026-12-30-kernel-interfaces.md)).

- **What no longer works in a backend:** `socket(AF_ALG, …)` answers `EAFNOSUPPORT`, as
  a kernel without these sockets does, and `setsockopt` at the level `SOL_ALG` answers
  `ENOPROTOOPT`. Nothing in the base image and no tile that comes with xbin asks for
  either. No setting brings them back.
- **io_uring and user namespaces, on upgrade:** every call works as before. While a tile
  uses one of them, administrators get one alert of the new kind `refused-next` for all
  such tiles together; an older shell shows it as it shows any alert. New beside it: an
  optional `refusedNext` in `GET /runtime`, a line of `bx doctor`, which isn't counted as
  a problem, and a line in xbind's log. Nothing is written to disk.
- **Who sees no change:** Node, uvloop and what else is built on libuv, which go on
  without io_uring and aren't named; tiles with `cap:net-admin` or `cap:containers`,
  which keep all three; `setup` scripts; VM backends; terminals, agent sessions, tile
  sandboxes; a workspace without `--isolate`.
- **Going back** to an older xbind: a backend has its `AF_ALG` sockets again.

## Where `bx preview` leaves its picture

Without `--out`, a `bx preview` that runs inside the workspace writes its picture to
the temporary directory; it wrote `preview-<name>.png` into the current one, mostly
a tile's. The line it prints still names the file, now by its whole path, and
`--json` has it in `png`. Outside the workspace nothing changed.

- **Who notices:** a script in the workspace that opens `./preview-<name>.png`
  without having asked for that name. It says `--out`.

## An agent session opened again

[protocol/agents.md](/docs/protocol/agents.md#a-session-opened-again).

- **A restart answers and works as it did** for a client that sends no `when`. New
  beside it: `was` and `restart` in a session's row, `restart` in its tail page's
  state, a `restart` event (a client that doesn't know the type skips it), `from` in a
  `notice`, `to` in the `404` of a session that was opened again.
- **Messages held when a session is restarted** went with it, and a notice said so; they
  go into the new session now. A message, a cancel or a `DELETE` that names the old
  session was a `404`; it is the new one's now.
- **`when: "idle"`** on an older xbind restarts at once, in the middle of the turn:
  `GET /whoami` lists `restart-waits/1` where it is known.
- **A second restart** of a session while the first is under way is a `409`; it used to
  make two sessions of one.

## Go builds: starts without one, and the shared caches

[elements.md](/docs/elements.md) §Runtimes & backend lifecycle,
[maintenance.md](/docs/maintenance.md) §Go builds of tiles. Under `--isolate`;
without it nothing changed.

- **A newer Go comes with a release**, and most servers build tiles with that
  one. A tile whose code hasn't changed never stops working for it: one that the
  newer Go doesn't build goes on with the program that it has, until its code
  changes ([elements.md](/docs/elements.md) §Runtimes & backend lifecycle,
  Another Go). The `go` lines of the SDK, the examples, the builtin tiles and the
  templates say how old a builder's Go may be. They rise only for a module that
  needs it.
- **Nothing to do for an upgrade.** Each Go tile is built once more at its first
  start, as after every upgrade, and what it read is written down then. A tile
  with a link in its code is built at every start, as before, and so is every
  tile where the operator has set something for Go itself (`GOFLAGS`, `GOAMD64`,
  `GOARM64`, `GOEXPERIMENT`, a `GOTOOLCHAIN`).
- **A tile that was built before** is built as before: on its own caches, in
  place, with nothing of the shared ones. What it has isn't compiled again. That
  holds for as long as the host's Go stays the same one; for another its cache
  is of no use, as ever, and it is built as a new tile is.
- **On disk.** New under `.xbin/cache/`: `go-shared/`, once for the server (115 MB,
  and 350 more once a tile uses SQLite in the version of
  [resources.md](/docs/resources.md)), and in a tile's `tile/<key>/` the files
  `built.json` and `modules.json`. Nothing that was there changed its place or
  its form.
- **The path of a downloaded module** in a new tile's binary, as in a stack
  trace, is `/run/gomod/<module>@<version>/…`; it was the workspace's
  `.xbin/cache/tile/<key>/mod/…`, which it stays for a tile built before.
- **A downgrade.** An xbind from before this reads none of the new files and
  finds each tile's caches as it would have written them. Every start builds
  again. A tile that was made in the meantime has only its own packages in its
  cache: its first build there compiles Go's library, as any new tile's did, and
  one with SQLite downloads that again. `go-shared/` can be deleted there. After
  another upgrade a tile's binary is taken only if it is still the one that was
  written down.
- **SQLite's sources in `go-shared/` stay.** A new tile that uses SQLite and no
  other downloaded module has no copies of them. Neither another Go on the host
  nor an xbind that names another version of SQLite takes them away from it.

## Encrypted volumes that are mounted while they are used (2026-12-30)

A tile's files, databases and blobs were mounted from the vault's unseal until it
was sealed. A volume is mounted by its first use now and goes a few minutes after
its last ([resources.md](/docs/resources.md#encryption-at-rest),
[changes/2026-12-30-volumes-close-when-idle.md](/docs/changes/2026-12-30-volumes-close-when-idle.md)).

- **What an upgrade does to an existing workspace:** nothing to its volumes. In a
  workspace from before v0.3.86 the unseal writes down in `data/resource-types/`
  what each of them is, a backend's or the blob API's; their first mount did.
- **Going back:** an older xbind mounts every volume of `main` at its unseal, as it
  always did, and finds them as it left them.
- **Tiles, pages, `bx` and the app** find the same files at the same paths and get
  the same answers. The first request to a tile that stood still takes a little
  longer.
- **A tile whose blob volume can't be mounted** runs; it was held for it. The calls
  for those blobs answer `503`, as they did.
- **A blob volume of `main` that nothing was ever written to** answers as it did: an
  empty list, and `404` for a name in it. The list of a tile's resources shows 0
  bytes for a resource that was never used; it was some hundred.
- **A script on the server** that reads `.xbin/resenc/` finds nothing there most of
  the time. What is under `.xbin/` was never promised (below), but it worked for as
  long as the vault was open, so there is a way back: `XBIN_VOLUME_IDLE=off` keeps
  every volume that was used once mounted until the vault is sealed.

## What this does *not* promise

- Undocumented internals: `.xbin/` contents, the on-disk shape of
  `data/`, and the names of temporary files may change between releases.
  That includes the tile-deployments state — `data/deployments/` (with
  each deployment's registration files), `data/checkpoints/`, the data,
  vault and prefs of deployments other than `main` (the `.deployments/`
  directories under `data/resources-enc/`, `data/vault/` and `data/prefs/`),
  `.xbin/deploy/` and the per-checkpoint builds under `.xbin/build/` —
  whose layout is not a builder contract; an older xbind started on the
  workspace never reads it. Likewise sealed components' state:
  `.xbin/sealed/`, `data/sealed/` and the install's `bin/sealed/`.
- Behaviour that `docs/changelog.md` marks **BREAKING** with a linked
  migration note under `/docs/changes/` — that note is the one place a
  workspace has to act after an upgrade.
- A newer agent template on an older xbind. An instance of the agent
  template is a copy in the workspace, and no upgrade rewrites it: an
  instance you have keeps working on every later xbind, since nothing it
  imports is removed or re-shaped (rules 2, 3 and 8). The other direction is
  not promised. Template code written against a later xbind needs that
  xbind: its backend may call SDK functions an older xbind's SDK lacks (it
  then doesn't build), and its page is drawn with the chat kit xbind serves
  (`/vendor/chat/…`, D224). The page asks for the kit's revision
  (`/vendor/chat/rev.js`) before it loads anything from it; on an xbind
  that serves none, or an older one, it shows "This agent needs xbind ≥ v…
  — update xbind" in place of the app, and loads once xbind is updated. The
  template's native view stands on the kit too (its models import
  `/vendor/chat/tools.js` and `/vendor/chat/ask.js`), and a native view
  cannot ask first: on such an xbind its `native.js` does not load, and the
  app shows the tile's web page ([native.md](/docs/native.md) → Fallback),
  which says the same. Update xbind before you
  merge a newer template into an instance
  ([frontend-kit.md](/docs/frontend-kit.md) `/vendor/chat/rev.js`).
- Building Go tiles after a downgrade to an xbind older than a `go` line
  the workspace's modules use. xbind v0.3.64 and older write `go 1.24`
  into the root `go.work` and build every Go tile with it. Once any
  `go.mod` says more, which `sandbox-terminal` v6 and the agent template
  do (`go 1.26.0`), every Go tile's build fails there. Set those lines to
  `go 1.24` before downgrading
  ([changes/2026-09-30-builtins-go-1-26.md](/docs/changes/2026-09-30-builtins-go-1-26.md)).
