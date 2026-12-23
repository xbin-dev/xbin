# Views & the shell

Every piece of UI on screen is a component's own document in an iframe —
including the workspace shell that arranges them. This chapter covers the
no-build frontend doctrine, the single sanctioned HTML transform that wires
a view into the workspace, the `window.xbin` in-frame API, `<bx-frame>`,
the shell chrome (sidebar, screens, grants panel, per-tile admin), and a
tile's optional native view in the mobile app.

**Related:** [03-components.md](03-components.md) (what a view belongs to),
[05-identity.md](05-identity.md) (frame tokens), [09-terminals.md](09-terminals.md)
(the frame's terminal window), [07-users-orgs.md](07-users-orgs.md) (who sees
which tiles) · [/docs/elements.md](/docs/elements.md) §Views,
[/docs/sdk.md](/docs/sdk.md) §In-frame JS API,
[/docs/native.md](/docs/native.md) · decision D4.

## The no-build doctrine

There is **no JS build step, ever**. Views are plain ES modules resolved
through browser import maps; the few third-party deps (lit, xterm, marked)
are vendored as single files and served — together with xbin's own core
elements (`bx-frame`, `bx-terminal`, …) — under one stable `/vendor/` root.
TypeScript syntax is banned from core web code.

Why this is a load-bearing decision and not an aesthetic one: the workspace
is edited *live*, by humans in terminals and by agents, and every
transformation between source and screen is a thing that can drift, break,
or need a toolchain inside the sandbox. With zero build, "edit the shell's
CSS" is `vim shell/bx-shell.js` and a reload — for a human or an agent, in
any component, with nothing installed. Cross-component code reuse works the
same way: import another component's modules by URL (`/c/lib/ui-kit/…`) or
put it in `deps` for a stable relative path
([03-components.md](03-components.md)).

## Serving views: `/c/` and the one transform (D4)

`GET /c/<component>/<file>` serves component files byte-exact — except HTML,
which gets the **single sanctioned transform**: an injection into `<head>`
(nothing else is ever rewritten). Exactly four things are added:

| injected | purpose |
|----------|---------|
| `<script type="importmap">` | the workspace import map overlaid with the component's scope map (scope wins) — how `import 'lit'` resolves |
| `<meta name="xbin-component">` | the document's verified identity (its component path) |
| `<meta name="xbin-frame-token">` | a short-lived (15 min) HMAC token binding *this component + this signed-in human*; minted only if the caller may read the tile |
| `<meta name="xbin-interfaces">` (when bound) + `<script src="/vendor/xbin-client.js">` | resolved http-interface endpoints, and the client module that turns all of the above into `window.xbin` |

Serving is gated by tile-level RBAC: a user loads only tiles they can
*read* (D16); the chrome components (`root`, `shell`) are always loadable —
the shell itself then only shows tiles the user may see. This is a live
system: documents are `Cache-Control: no-store`; every other file (up to
1 MiB) is revalidated on each load under a strong ETag of its bytes, so
an unchanged one costs a `304` and an edited one is fetched at once
(D299).

`"inject": false` in the manifest opts a component out — its HTML is served
byte-exact. The cost is the whole contract: no import map, no `window.xbin`,
and no frame-token attribution, so requests from that document carry only
the login cookie and act as the *human* — admins pass (as admin, so the
component's own grants are never exercised), non-admin users get 403 on any
element API. An escape hatch for fully self-contained pages, not a default.

## The in-frame API: `window.xbin`

`xbin-client.js` exposes one frozen global (the full surface — verified
against the module):

| member | what it does |
|--------|--------------|
| `xbin.self` | this component's path (from the injected meta) |
| `xbin.deployment` | only in a document of a tile deployment other than the primary (`/c/<tile>+<name>/`): its name; absent means the primary ([tile-deployments.md](../tile-deployments.md)) |
| `xbin.partition` | only in a partitioned tile's document: the partition the viewer reaches, `user:<id>` or `global`; absent otherwise ([partitions.md](../partitions.md), in development) |
| `xbin.fetch(url, opts)` | `fetch` with the frame token attached — **required for calling any other element's API**; streams (SSE/chunked) work. `opts.partition: 'global'` calls the tile's global instance from a user partition's document, on the tile's own `/api/<self>/…` only ([partitions.md](../partitions.md)) |
| `xbin.ws(path)` | attributed WebSocket — browsers can't set WS headers, so the token rides a `?frame=` query param that xbind *consumes* (never forwarded to the callee) |
| `xbin.iface(slot)` | a bound http interface: `{url, service}` (or `{service, multi, endpoints}` for a `multi:true` slot) — call a typed, swappable dependency instead of a hard-coded path ([11-interfaces.md](11-interfaces.md)) |
| `xbin.bus.on(prefix, cb)` / `xbin.bus.publish(res, topic, data)` | pub/sub on granted bus resources ([10-resources.md](10-resources.md)) |
| `xbin.events.on(cb)` | the raw event stream (reload / build / bus), over a frame-token-authenticated WS |
| `xbin.url(path)` | a same-host URL carrying the current frame token as `?frame=` — for tag-driven requests that can't set headers (`<a download>`, media `src`); build it at click time, the token rotates |
| `xbin.download(name, data, type?)` | hand a Blob/string to the browser's download UI (call from a user gesture) |
| `xbin.status(state, msg?)` / `xbin.clearStatus()` / `xbin.notify(msg)` | report tile health / a one-off notification to the shell (`POST /tile-report`) |
| `xbin.dialog(spec)` | a shell-rendered trusted modal → `Promise<{button, values}>` (in-frame fallback when standalone) |
| `xbin.window(spec)` | a floating top-level workspace window framing one of your own sub-paths (or, via `spec.src`, another component — subject to normal tile RBAC) |

Links that open a **new tab** (`<a target="_blank">`, `window.open`) need the
tile to hold the `cap:open-links` grant (ND11): its frame's sandbox then
carries `allow-popups allow-popups-to-escape-sandbox`, in the iframe
attribute and the CSP header alike. Ungranted, such links are dropped and
the console names the grant.

The client also auto-refreshes the frame token every 10 minutes and reports
the document's height to the embedding frame (with hysteresis) so
auto-sized tiles work.

**Why raw `fetch` is wrong for cross-element calls:** attribution *is* the
security model. The cookie proves the human; the injected token attributes
the request to *the component whose document made it* — that pair is what
xbind turns into the element principal with the element's own grants
([05-identity.md](05-identity.md)). A raw `fetch` to a sibling API carries
only the cookie: for a non-admin user it simply 403s; for an admin it
"works" — but as the admin, meaning the component's declared grants are
never exercised and the missing `uses` entry surfaces only when someone
else opens the tile. Use `xbin.fetch` for anything beyond your own API.

## `<bx-frame>`: a tile is a document

`<bx-frame src="apps/calendar">` renders the component's `index.html` in a
same-origin iframe and is the mechanism behind every card, floating window,
and embedded panel:

- **Identity by construction.** For messages from the framed document, the
  *sender window is the identity*: bx-frame only trusts messages from its
  own iframe's `contentWindow` and, when relaying dialog/window requests up
  to the shell, stamps them with its own `src` — a tile cannot spoof another
  component's requests no matter what it posts.
- **Auto-height** from the client's resize reports (clamped, hysteresis to
  prevent feedback loops); or a fixed `height`.
- **Live reload, precisely targeted.** On a `reload` event the *most
  specific* mounted frame wins — a change in `apps/cal/widgets/x` reloads
  the widget's frame, not the whole calendar (longest-`src`-prefix over the
  registry of mounted frames). A tile whose live reload is paused sends no
  `reload` on saves, only one after a deploy that changed its code
  ([/docs/tile-deployments.md](/docs/tile-deployments.md)).
- **Build errors as an overlay** — compiler output rendered over the tile on
  `build-error`, cleared on `build-ok` ([03-components.md](03-components.md)).
- **Grant changes reload the frame**, so a frontend that was 403ing retries
  against its new permissions without a manual refresh. A reload (of any
  cause) never changes the tile's z-order and hands back any focus its new
  document grabbed — your caret stays in the terminal that made the edit.
- **The edit button** (the 7×7 corner dot; the shell renders its own header
  button instead) opens the floating per-tile work window, laid out like an
  IDE (D202): a tool strip down its left (Files, Changes, PRs, Deploy, and
  Logs in a dock along the bottom — each a drawn glyph and one word, D184),
  panes of tabs that split and take dragged tabs (terminal and agent
  sessions, files, diffs, change proposals, the Deployments panel), and a
  status bar with the settings of the session in view. Which sessions are
  yours on a tile is the server's knowledge — the **session directory**
  (`GET /api/xbin/term/sessions`, D73): every browser you sign into shows
  the same tabs, names included, and attaches to the same still-running
  PTYs; another user on the same browser sees only their own. The window's
  state (open, active tab, geometry, panes and tabs) is a per-user pref; the browser keeps
  no session ids. The window is clamped to
  the viewport whenever it opens, restores or the browser window shrinks,
  and the canvas menu's **Bring windows on-screen** recovers any floating
  window still out of reach. Per-session pickers for
  network scope, live tile-API access, and GPU each restart the session —
  those properties are fixed at sandbox spawn. Typing is **predicted
  locally** (D70): the terminal draws a keystroke's likely effect as an
  overlay and confirms or withdraws it when xbind acks the input 50 ms after
  the PTY took it — mosh's prediction engine in `/vendor/term-predict.js`,
  on by default once the measured round trip exceeds 100 ms (🔧 menu:
  auto / on / off, per browser). A program that hides the cursor and draws
  its own (Ink apps such as Claude Code) gets predictions at the place its
  echo taught the terminal to expect them (D71). The whole terminal plane —
  what those sessions can see and do — is [09-terminals.md](09-terminals.md).

## The shell: chrome is just components

The root page (`root/index.html`) is a thin document composing
`<bx-shell>`; the shell implementation lives in the workspace's own
`shell/` component. There is **no privileged chrome** — open a terminal on
`shell/` and restyle the workspace live. The `<bx-frame>` children of
`<bx-shell>` only *seed* a user's first screen, in the mode its
`seed-mode` attribute names (a new workspace's root page: `tiled`, the
welcome tile alone; a root page without it seeds a Canvas, two tiles per
row — D277); a workspace default screen an admin set wins over both (D37).
After that the per-user layout, saved server-side through the prefs API
(so it follows you across browsers), is the source of truth.

What the shell provides:

- **Screens & cards** — named tabs, each an independent set of tiles on
  a fixed snappable grid (48px); drag a card by its head to reposition —
  cards in the way are pushed aside in the direction they are hit, with a
  dashed ghost previewing where they land (D66); a neighbour the card mostly
  covers steps to the far side into the space the drag freed instead, so two
  neighbours swap (D69) — drag its corner to
  resize, or unpin it into a floating window; all persisted per user. The
  layout is logical (multiples of the 48px grid); each browser renders it at
  its own **grid scale** (top bar → settings, 0.5×–1.5×, kept in `localStorage`, D68),
  so one shared screen fits a laptop and a 4K display unchanged. **Org screens** (D37/D55) are tabs an organisation
  shares with every member: read-only in view mode, edited like a
  dashboard — *edit layout* opens a personal draft, *Save and update for
  everyone* publishes it, and a save that lost a race gets a conflict
  dialog (reload theirs / overwrite) instead of silently clobbering. The
  strip under the screen tabs says who saved a shared screen last; members can hide or
  reorder org tabs and *copy to my screens*; org admins rename from the
  tab and can replace an org screen with a personal one.
- **Mobile screens** (D348) — the xbin app's screens are built here too:
  the sidebar's *Mobile* tab lists them (and the organisations'),
  each with its emoji, and opens one in an editor that draws the phone's
  grid as the app will — each card the app's title bar over the tile's own
  card, live, or its status line — with drag to reorder, corners that snap
  to columns and rows, keys for every action and an iPad width. A web
  screen's *Layout ▸ Mobile copy* makes a new mobile screen of its tiles
  (the web screen stays). Every screen, web or mobile, may carry one emoji.
  `/xbin/mobile` is the same editor for any shell ([elements.md](/docs/elements.md)
  §The mobile screen editor).
- **The sidebar** — the openable-tile list from `GET /api/xbin/components`,
  which the server already filters to the caller's *readable* tiles (chrome
  excepted) — visibility is enforced server-side, the shell just renders
  it. Templates (blueprints) and offloaded tiles are hidden; offloaded
  tiles are also auto-closed from open screens. It is in sections (D405):
  **Tiles**, **Screens** and **Mobile screens**, one at a time behind tabs or
  pulled out into panes, each a tree or, with A–Z, one alphabetical list, and
  **System** for an admin
  ([elements.md](/docs/elements.md) §The sidebar). In Tiles each **owner**
  (mine, each org, the workspace) is one tree (D55): the owner's **shared folders** — curated by the org's
  admins, or by ws-admins for workspace-owned tiles, through the same
  draft / *Save for everyone* flow as org screens, read-only for everyone
  else — then every remaining tile flat at the root. No directory headers.
  Your own folders, above the owners, group anything (tiles from any owner,
  screens, mobile screens) without moving a thing on disk.
- **Context menus** (`<bx-menu>`, D56) — right-click the empty canvas for
  **open tile** (the five most recently opened tiles not already on this
  screen, plus a find box over every readable tile), **create a new tile**
  as a specific owner (mine · each org you hold Create in · workspace), a
  new screen, and the org-screen draft actions. The find box filters only
  the list it sits in. Right-click a card head or
  a sidebar row (or press its ⋯) for the **tile menu**: four squares —
  terminal · logs · source · change proposals — then open/close, pin,
  full page, and for admins the lifecycle actions plus one line per admin
  section that opens the ⚙ window there. A tile opened or created from
  either menu lands **at the click** (D80): its top-left cell is the one
  under the pointer, pulled in just enough to fit the visible pane; when
  that overlaps a card it takes the nearest free spot. No card is moved
  (a sidebar row's menu opens it at the canvas's left edge, level with the
  row). Opening from the sidebar with a plain click still fills the first
  free spot, top row first. Native menus stay where they
  belong: inputs, textareas, editable text and links, in the shell and inside
  tiles (that is where paste lives), and any right-click on selected shell
  text. Selected text *inside a tile* is relayed with the right-click and the
  tile menu leads with **Copy**; the shell writes the clipboard
  (`navigator.clipboard` on https / localhost, `execCommand('copy')` on plain
  http) and toasts *copied*. On phones the same menus open as bottom sheets
  from ⋯ or a long-press; a live selection defers to the platform toolbar.
- **The grants panel** (`<bx-grants>`) — pending `uses` requests with the
  callee's role descriptions and one-click approve; rows a policy ceiling
  blocks are greyed with the blocking row named; renders nothing when
  there's nothing to decide. The shell puts it, with `<bx-bindings>`, on
  the window of the tile that asked (D195): a key badge in its title bar,
  a popover over its top, and a key flag on its sidebar row.
- **Per-tile ⚙ admin popover** (`<bx-tile-admin>`) — lifecycle, access,
  runtime, vault, grants, interfaces, backup and cron for one tile, in a
  wide, resizable popover next to the card (a sheet on phones) with
  context-menu manners: click outside or Escape closes it; the tile menu's
  "Access…", "Interfaces…" lines open it at that section. Shown to
  workspace admins and — for tiles
  inside their org — org admins ([07-users-orgs.md](07-users-orgs.md)). It
  uses *raw* fetch deliberately: the window is workspace chrome acting as
  the signed-in human, never as a tile — handing a non-admin a tile's frame
  token would hand them that tile's capabilities (D21).
- **Orgs & teams popover** (`<bx-org-admin>`) — the same chrome-plane
  surface for org admins to manage members, teams, and per-tile access.
- **Dialog/window service** — shell-rendered modals and pop-out tile
  windows spawned on behalf of tiles via the verified relay above.
- The **Welcome tile** (`apps/welcome`) is a new workspace's first screen,
  alone and Tiled (D277); the Tile Manager, API docs and admin console are
  a click away in the sidebar and a screen's **Open tile** menu.
- The **first-run sheet** (`/vendor/bx-first-run.js`, D237, D276) is
  xbind's own chrome over the shell on the owner's first visit: the shell
  only asks whether to show it and mounts it (`shell-first-run.js`).

## The admin tile is just a tile

`tiles/admin` has no special code path in xbind. Its power is a grant — the
reserved target `xbin` at role `admin` — pre-approved in the workspace
template's manifest and revocable like any other
(`bx grant --revoke tiles/admin xbin:admin` disarms every panel; the
request reappears in the grants panel). The Tile Manager similarly holds
`xbin:writer` for component creation. This is the self-hosting rule applied
to administration: management UI is workspace code you can read, edit, and
strip of capability ([06-authorization.md](06-authorization.md)).

## Native views: the same tile on a phone

The xbin mobile app opens every tile as its web page. A tile may add a
second view for phones, `native.js`: a module that renders a small semantic
vocabulary (`screen`, `section`, `row`, `field`, `transcript`, …) through
`/vendor/xb-native.js`, a lit-shaped `html`/`render`, and the app draws it
with platform controls. The design keeps this chapter's rules intact:

- **No build, one transform.** `native.js` is a plain module. The app loads
  it through a document xbind generates, `/c/<tile>/?native=1`, which gets
  the same head injection as `index.html` — so `window.xbin`, the frame
  token and the opaque-origin sandbox are exactly the web view's, and the
  module imports the same `./model.js` the page does.
- **A rendering format, not an API bridge.** The tile describes semantic UI
  and the app decides how it looks; no device API is exposed, `text` is
  never markup, and markdown arrives pre-lexed and sanitized.
- **Web stays the fallback.** A module error, no tree within 5 s, or a tree
  an older app can't draw shows the web page instead. The desktop shell only
  ever shows web pages.
- **Additive forever.** Shipped apps lag, so the vocabulary, the runtime and
  the bridge only grow ([/docs/compat.md](/docs/compat.md)).

Agents check what they wrote without a phone: `bx lint --native`, `bx
preview --native … --out shot.png` (the reference renderer's picture) and
`bx native tree` ([/docs/native.md](/docs/native.md)).

## The live loop

One event stream (`/ws/events`, shared per page; per-frame streams
authenticate with the frame token) drives the whole editing UX:

```
save ─▶ watcher ─▶ hub ──▶ reload ──────▶ most specific frame reloads
                     ├──▶ build-error ─▶ red overlay on the tile
                     ├──▶ build-ok ────▶ overlay clears
                     ├──▶ grants ──────▶ affected frame reloads;
                     │                   grants panel & admin views refetch
                     └──▶ bus ─────────▶ app-level pub/sub (xbin.bus)
```

Bus events are authorization-filtered per subscriber; everything else is
workspace-plane housekeeping. The effect: edit any component — view, backend,
or the shell itself — and the running workspace converges on the change
within a second, with failures rendered where you're looking.
