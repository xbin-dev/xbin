# The native tree wire contract (v1)

What a tile's native runtime (`/vendor/xb-native.js`, running in the app's
hidden WebKit document for the tile) and the app (XbinCore + the SwiftUI
renderer, or a preview host) say to each other. The design is
plans/native.md §7–§11; this file is the precise contract. The vocabulary —
every primitive's props, events, child rules and revision — is
[`vocab.json`](vocab.json), the JSON export of `web/xb/vocab.js`
(`node hack/xbn/vocab-json.mjs > native/spec/vocab.json`; a test keeps them
equal).

**Additive only.** Shipped apps lag by months: messages, ops, node fields,
primitives, props, events, token values and features are only ever added.
Receivers ignore fields and messages they do not know. Changing or removing a
meaning needs a new major `v`, served side by side (docs/compat.md).

Reference implementations: `web/xb/rt-diff.js` (`diff`, `applyOps`,
`normalize`), `web/xb/rt-runtime.js` (the runtime side of every message),
`hack/xbn/node.mjs` (runs a `native.js` in node and returns the tree).

## 1. The runtime document and the transport

The app loads the runtime document for a tile (`/c/<tile>/?native=1`, through
its scheme handler with the tile's frame token — plans/native.md §6.1/§7.2).
Before any page script runs (a `WKUserScript` at document start) the app
evaluates:

```js
window.xbin = { native: { caps: {/* §8 */}, state: /* the saved blob or null */ } };
```

`xbin-client.js` (injected by xbind) carries that `native` object into the
frozen `window.xbin`; `xb-native.js` reads `caps`/`state` from it and adds its
methods (§9). Without an injection the runtime assumes the full vocabulary.

**Runtime → app.** Every message is posted as a **JSON string** to the
`WKScriptMessageHandler` named `xbn`
(`window.webkit.messageHandlers.xbn.postMessage(JSON.stringify(msg))`).
Strings keep JSON booleans distinct from numbers: decode with a real JSON
codec, never through `NSNumber`. Without WebKit (previews, tests) the same
message objects go to a host's `post(msg)` (`attach(post)` or
`globalThis.xbnHost = {post}`); until one exists they queue.

**App → runtime.** `callAsyncJavaScript` on `globalThis.xbn` (§4).

Messages are delivered and processed in order. One render produces at most
one tree message (`mount` or `patch`), preceded by any `error`/`diag` messages
about it (an app that falls back on `unsupported` can do so before drawing).

## 2. Nodes

```json
{"k": "r.0.1", "t": "button", "p": {"label": "+1", "role": "primary"}, "e": ["tap"], "c": [ … ]}
```

| Field | Meaning |
|---|---|
| `k` | the node's key: a string, unique in the whole tree, stable across renders (§3) |
| `t` | the primitive (`vocab.json` `prims`), or `fragment` |
| `p` | props, a JSON object; absent = `{}` |
| `e` | the events the tile listens to, in template order; absent = `[]` |
| `c` | children, in order; absent = `[]` |

- **Absent and empty are the same thing** (`p`, `e`, `c`). The runtime omits
  empty `p` and `e`; it sends `c` (possibly `[]`) for an element whose
  template has child content and omits it for a leaf. Renderers must not
  distinguish absent from empty.
- **`fragment`** has no visual of its own: its children render in its place,
  in order (a `nav` with a `sheet` laid over it). The root is a fragment when a
  render has several top-level nodes, or none.
- **Tabs are materialized lazily**: under a `tabs` with a `selected` prop, a
  `tab` whose `key` prop differs has `"c": []` (its content is not even
  evaluated); selecting it (a `change` the tile applies) inserts it. Without
  `selected` every tab is materialized.
- A node of a type the app does not know (a newer runtime) is drawn as a
  neutral placeholder; the runtime has already sent `unsupported` (§8).

## 3. Keys

The root is `r`. For a template rendered at position `P`:

- a **template child** (element, hole or non-blank static text) at slot `i`
  of an element keyed `K` has position `K.i` — slots count every element,
  hole and text run of the element's content, whatever they render, so keys
  do not shift when a conditional hole renders nothing;
- a **hole** at position `P` renders its value there:
  - a single-root template: its root is keyed `P`;
  - a multi-root template: its slot `i` is at `P.i`;
  - an array (or iterable): item `i` is at `P.i`;
  - `repeat(items, keyFn, tplFn)`: the item with key `x` is at `P:x`
    (`repeat(items, tplFn)` keys by index: `P:0`, `P:1`, …);
  - a string or number: a `text` node keyed `P`;
  - `nothing`, `null`, `undefined`, `false`, `true`, `''`: nothing;
- `key=${x}` on an element at position `P` keys it `P:x` (the attribute is
  not a prop) — except on primitives that declare a `key` prop (`tab`), where
  `key` is that prop and the node keeps `P`;
- the render's own value is at position `r`: when it yields exactly one node
  that node is the root (keyed `r`, or `r:x` with `key=`); otherwise the root
  is a `fragment` keyed `r` holding them (a multi-root template's slots at
  `r.i`).

Keys are opaque strings on the wire: they may contain `.`, `:`, `/`, spaces —
never parse them. The runtime guarantees uniqueness: a key that would repeat
(two repeat items with one key) gets `~2`, `~3`, … appended and a
`duplicate-key` diagnostic.

Examples (plans/native.md §18): `r.1.0:1` is item `1` of a repeat in slot 0
of `r.1`; `r.1.0:3.1` is slot 1 of the multi-root template item `3` renders;
`r.0.0.2.0.1.0.1` is slot 1 of a multi-root template in slot 0 of `r.0.0.2.0.1`.

## 4. App → runtime

| Call | Meaning |
|---|---|
| `xbn.event(k, type, payload, n?, target?)` | the user acted on node `k`. `type` is in the node's `e` (or reports a controlled prop, §6); `payload` is the event's object (§6), `{}` when it has none. `n` (optional, recommended): the `n` of the last `mount`/`patch` the app had applied **to that tree** when the user acted (§5). `target`: `"widget"` for a node of the widget tree (§13); absent/`undefined` = the main tree. Returns `true` when a handler ran. |
| `xbn.visibility(state)` | `"visible"` / `"hidden"`: the tile's surface is on or off screen. Drives `document.visibilityState` (tiles slow their polling) and fires `visibilitychange`. |
| `xbn.resolve(id, value, error?)` | answers `{op:"call"}` `id`; a non-null `error` (a string) rejects the tile's promise instead. |
| `xbn.frame()` | the renderer's frame clock: flush a pending render now (§7). Returns whether a tree message was sent. |
| `xbn.remount(target?)` | send a whole tree again as a fresh `mount` (the app lost its copy or failed to apply a patch): the main tree, or with `"widget"` the widget tree (§13). |
| `xbn.widgetSize(size)` | the app shows the widget at another size class, `"small"` or `"wide"` (§13); the tile hears it and re-renders. Returns whether the size changed. |
| `xbn.width(w)` | the screen the tile is drawn on is now `"compact"` (a phone, an iPad's narrow Split View) or `"regular"` wide (a horizontal size class); the tile hears it (`xbin.native.on('width')`) and lays out for it. The first one travels in `caps.width`. A runtime from before has no such function (call it as `xbn.width?.(…)`). Returns whether the class changed. |
| `xbn.navigate(hash)` | a deep link into the running view (D189): the document's `location.hash` becomes `hash` (`"#c=42"`; the `#` is optional, `""` clears it) and `hashchange` fires — also when it was that hash already. The first link needs no call: the app loads the runtime document with the link's fragment (`/c/<tile>/?native=1#c=42`), so the tile reads `location.hash` as it starts. A runtime from before has no such function (call it as `xbn.navigate?.(…)`). Returns whether it navigated. |
| `xbn.agent(msg)` | the app's chrome tells the tile it shows as the person's **workspace agent** something (D233): `msg` is an object `{type, …}` — `{"type": "xbin:agent-context", "tile": "apps/orders"}` or `{…, "screen": "<id>"}`: what the agent was opened about (once the view is up, and when it changes; neither field: nothing in particular). The tile hears it with `xbin.native.on('agent', fn)`. Only a runtime whose caps list the wire feature `agent` delivers it (§8); a runtime from before has no such function (call it as `xbn.agent?.(…)`). Returns whether a listener heard it. |
| `xbn.open()` | a runtime the app opened for a card (`xbin.native.surface = 'card'` at document start, D348) imports the tile's full entry now, into the same document — when the person opens the tile or one of its inner screens from the card. A promise of whether it loaded. |
| `xbn.card(box)` | the card is shown at another box (D350, §15): `box` is `{span, rows, cols, width, height}`; the tile hears `xbin.native.on('card')`, and `widgetsize` when the size class changed. Only with the wire feature `cards`. Returns whether the box changed. Call it as `xbn.card?.(…)`. |
| `xbn.changed({keys})` | the tile's backend said its data changed (the `tile-changed` event, D349; §17): the tile hears `xbin.native.on('changed')` with `{keys}` (strings, at most 32; `[]`: anything may have). Only an app whose caps list `changed` calls it. Returns whether a listener heard it. Call it as `xbn.changed?.(…)`. |
| `xbn.undo(id)` | the person asked for an undo the tile offered (D421): the button of a toast, a shake, three fingers, ⌘Z. `id` is the one the runtime sent with `undo` or `toast` (§5). The function runs once; an id that already ran, was taken back, or is an earlier runtime's does nothing. Returns whether it ran. Call it as `xbn.undo?.(…)`. |
| `xbn.refresh(reason)` | the card is to refresh (D350): `"pull"` — the person pulled the screen of cards — or `"action"` — an action's call came back with `then: "refresh"` (§14). The tile hears `xbin.native.on('refresh')` with `{reason}`. Returns whether a listener heard it. Call it as `xbn.refresh?.(…)`. |

The tile's handler receives `{type, value, ...payload}` (`value` is
`payload.value`, possibly `undefined`).

## 5. Runtime → app

### `mount`

```json
{"op": "mount", "v": 1, "n": 1, "root": {"k": "r", "t": "screen", "p": {"title": "Counter"}, "c": []}}
```

Replaces the whole tree. Sent for the first render, whenever the root's key or
type changes, and on `xbn.remount()`. `v` is this format's major version (1).
A node whose key and type were in the tree before is the same node: a renderer
keeps what it holds by key (what is typed, the caret, a scroll position, a
fold) and answers a `focus` it has answered once no second time. A sheet beside
a tile's one view comes and goes this way: the root is a `fragment` meanwhile.

A `mount` or `patch` of the **widget** tree carries `"target": "widget"`
(§13); main-tree messages have no `target`. Each tree has its own `n`.

### `patch`

```json
{"op": "patch", "n": 2, "ops": [["remove", "r.0.3"], ["insert", "r.0", 2, {"k": "r.0.2", "t": "notice", "p": {"tone": "ok", "text": "saved"}}], ["set", "r.0.0", {"detail": "43"}], ["move", "r.1:a", "r.1", 0]]}
```

`n` increases by one with every `mount`/`patch` of the same tree (the main
tree and the widget count separately). Ops apply **in order**, each
to the tree as the previous ops left it:

| Op | Effect |
|---|---|
| `["set", k, {prop: value, …}]` | merge: each listed prop takes the value (JSON; replace, never deep-merge) |
| `["unset", k, [prop, …]]` | delete the listed props |
| `["events", k, [type, …]]` | replace the node's `e` (`[]`: listens to nothing) |
| `["insert", parentK, i, node]` | insert the complete subtree `node` into `parentK`'s children so it ends at index `i` |
| `["remove", k]` | remove `k` and its whole subtree |
| `["move", k, parentK, i]` | move `k` within its parent `parentK` so it ends at index `i` (the index counts the list without `k`, i.e. `k`'s final position) |

Guarantees the runtime keeps (XbinCore may assert them):

- every `k` an op names exists when the op applies; `insert` never reuses a
  live key; `move` never changes parents (a key belongs to one parent — keys
  carry their parent's key);
- per node, in tree order: its own `set`/`unset`/`events`, then its children's
  `remove`s, then their `insert`s/`move`s from the last position to the first,
  then the ops of the kept children; a child whose type changed under the same
  key is `remove`d and re-`insert`ed;
- the number of `move`s is minimal (the kept children not moved form a longest
  increasing subsequence);
- an unchanged render sends **no message at all**.

`applyOps` in `web/xb/rt-diff.js` is the reference; the node tests check that
applying `diff(a, b)` to `a` yields `b` over thousands of random trees.

### `meta`

`{"op": "meta", "title"?: string|null, "icon"?: string|null, "badge"?: string|null, "live"?: "work"|"agent"|"needs"|null}` —
`xbin.native.meta()`: the tile's title/icon/badge for the navigator and
switcher. Only the fields given change; `null` clears one. `live` (D350):
the live mark the app draws on the card's title bar and the tile's bar
(D313) — work goes on for it, a coding agent works on it, it waits for the
person — beside the words that say so.

### `ready`

`{"op": "ready"}` — `xbin.native.ready()` (D350, §17): the tile shows real
data now. Sent once per runtime, after the tree messages of the renders
before it (the runtime flushes them first).

### `cardState`

`{"op": "cardState", "state": "loading"|"error"|"empty"|null, "text"?: string}` —
`xbin.native.cardState()` (D350, §15): what the app draws over the card's
tree in its own look; `null` clears it. `text` at most 200 characters. Sent
only to an app whose caps list `cards`.

### `call`

`{"op": "call", "id": "c1", "what": "copy"|"share"|"open"|"agent"|"toast"|…, "args": {…}}` — app
UI acting on data the tile hands over; answer with `xbn.resolve(id, …)`:

| `what` | `args` | Resolve with |
|---|---|---|
| `copy` | `{text}` | `true` when copied |
| `share` | `{text?, url?, file?}` — `file` is a tile-relative path the app downloads with the frame token | `true` when shared, `false` when dismissed |
| `open` | `{url}` — `https:`; with the feature `open.schemes` (§8) also `http:`, `mailto:`, `tel:`, `sms:` (D420, below); the app also requires `cap:open-links`, and the tile on screen — its card alone: one for each event of the person's | whether it opened; reject when not allowed |
| `toast` | `{text, action?, undo?, icon?, tone?, seconds?}` — a bar above what the screen keeps at its foot; one at a time. `text` one line of at most 200 characters; `action` its button's words (at most 30); `undo` an undo's id: the button asks for it (`xbn.undo`), and the app offers it as an `undo` call does, labelled with the text; `tone` a `tone` token; `seconds` 2–30 (absent: 4, with a button 8; longer with VoiceOver, and never while it is read or held) | `"action"` (the button, or its undo asked for another way), `"gone"` (its time, a swipe, the tile's screen left; at once for a tile not in front), `"replaced"` |
| `undo` | `{id, label}` — offer “Undo <label>” with the system's own undo, until `{id, drop: true}`, the tile's screen or its runtime goes; at most 20, the oldest dropped. `label` one line, at most 60 characters | `true`; reject for a tile not in front (the runtime forgets the function) |
| `haptic` | `{kind}`: `success`, `warning`, `error`, `light`, `medium`, `heavy`, `selection` — by the person's setting, for the tile in front, at most 10 a second | nothing: the runtime waits for no answer |
| `choose` | `{title?, message?, options: [{id, label, icon?, role?: "destructive", disabled?}], cancel}` — the system's sheet of actions; 1 to 12 options with ids of their own | the chosen `id`, or `null`; `null` at once while one is open |
| `preview` | `{files: [{src, name?, mime?}], index}` — 1 to 100 paths of the tile's (`assetPath`, as an image's), in the app's viewer | `true` when shown |
| `contact` | `{kind: "email"|"tel", multiple}` — the system's own list of contacts | `[{name, value}]` of who was picked, or `null` |
| `scan` | `{}` — one QR or bar code through the camera, on a screen titled with the tile's name. A code of xbin's own (an `xbin:` link, an invite, a sign-in ticket) is not taken: the screen says so and looks on | `{text, format}`, or `null` |
| `addEvent` | `{title, start, end, allDay, location?, notes?, url?}` — the system's own sheet for a calendar entry. `start` and `end`: ms since the epoch, or with `allDay` a day, `"2026-12-25"`, `end` the last one; `url` http(s) | `"saved"` or `"cancelled"` |
| `store` | `{op, key?, value?, prefix?}` — `xbin.native.store` (D350, §16); only to an app whose caps list `store` | `get`: the value or `null`; `set`: `true`; `delete`: whether it was there; `keys`: the keys with `prefix`, sorted. Reject with the error's message, which starts with its code (`bad-key:`, `bad-value:`, `too-big:`, `full:`, `bad-op:`) |
| `agent` | `{msg}` — `xbin.native.agent(msg)` (D233): the workspace agent's view asks the app's chrome to show something of its own, **by id**. `msg` is one of the messages a workspace agent's page sends xbin's chrome (docs/protocol/delegation.md §The chrome): `{"type": "xbin:agent-open-request", "id"}` (the approval of one request), `{"type": "xbin:agent-open-changeset", "id"}` (the review of one change set), `{"type": "xbin:open-session", "session", "tile"[, "draft"]}` (one of the person's sessions on the app's own agent screen; `session: "new"` with `draft`: a new session of the tile's own agent with that text waiting, unsent, labelled as the agent's view's suggestion — never as the person's words), `{"type": "xbin:agent-open", "view"}` (`needs` \| `approvals` \| `activity`: a view that changes nothing — never Preferences) | `true` when the app showed it, `false` when it had nothing to show (an id that isn't the person's, an unknown `type` or `view`); reject for a tile the app doesn't show as the person's workspace agent |

**What leaves the app** (D420): `web/xb/actions.js` `checkOpen` and XbinCore
`NativeLink.checkOpen` answer alike ([`action-vectors.json`](action-vectors.json)
`opens`), and every way out goes by it: `open`, a `link` action (all but
`http:`), a tapped link of the tile's words. `http:`/`https:` by a link's
rules (§14). `mailto:` at most 64 KiB, with `to`, `cc`, `bcc` (plain
addresses, commas between), `subject`, `body` and `in-reply-to` alone, each
once, percent-encoded; decoded, a line break is allowed in `body` only.
`tel:` digits after an optional `+`, then also `* # , ;`, at most 64; `sms:`
such a number (or none, with a body) and `?body=`. No space, control or
format character unencoded; no other scheme, whatever its case or what
blank stands before it.

**The calls of D421 and D422** — `toast` to `addEvent` — are wire features by
their own names (§8): without one the runtime rejects at once with a plain
sentence naming the call (`undo` throws it, `haptic` does nothing). It checks
the arguments (`web/xb/calls.js` `checkCall`), and **the app checks them
again**, whatever posted them (XbinCore `NativeTileCall.check`; the vectors'
`calls`): words are cut and made one line, a path that isn't the tile's own
is refused. The five that open a screen are refused unless the tile's own
screen is in front — nothing of the app's over it, no other tile — while
another of a tile's screens is up, and past the third in a row with no
event of the person's (§6) in between. An answer goes only to the runtime
that asked: after a reload the ids are another runtime's.

The runtime sends an `agent` call only when the caps list the wire feature
`agent` (§8); otherwise `xbin.native.agent` rejects without a message. The
app honours it **only for the one tile it shows as the person's workspace
agent** (the `agent` of `GET /api/xbin/delegate/state`), reads the fields
named above as ids and no other, and reads everything it then shows — the
request, the change set, the session — from xbind with the person's own
session. No `agent` message approves, denies, resumes or changes a
preference: those are the person's taps in the app's own sheets.

### `state`

`{"op": "state", "state": <JSON>}` — `xbin.native.saveState(obj)`: the app
keeps the blob (≤ 64 KiB, per tile per workspace) and injects it as
`xbin.native.state` when it recreates the runtime.

### `error`

`{"op": "error", "kind", "message", "where", "stack"?, "target"?}`:

| `kind` | When | The app |
|---|---|---|
| `unsupported` | the tree uses a primitive, prop revision or feature the app's caps lack (once per distinct message) | falls back to the web tile ("update the app for the native view") |
| `exception` | the render threw (a template syntax error, a throwing `repeat` callback); the previous tree stays | falls back if no tree was ever mounted; otherwise logs it |
| `module` | the tile's `native.js` failed to load (`boot()`) | falls back to the web tile |
| `uncaught` | a tile event handler, timer or promise threw | logs it (the tile's report) |

With `"target": "widget"` an `unsupported` or `exception` is about the widget
tree (§13): the tile's screen does not fall back; the app shows the standard
card instead of the widget.

### `diag`

`{"op": "diag", "level": "info"|"warn"|"error", "code", "message", "where", "target"?}` —
validation findings, once per distinct finding: the Xcode console, `bx lint
--native`, the preview. `where` is `<file>:<line>:<col> <tag>` (the template's
call site) when known. Codes: `unknown-tag`, `unknown-prop`, `unknown-event`,
`runtime-prop`, `bad-type`, `bad-token`, `bad-value`, `bad-handler`,
`bad-children`, `bad-child`, `child-rule`, `duplicate-key`, `lit-template`,
`unvalidated`, `widget-tag` (a primitive a widget may not use — dropped, §13).
`target` is `"widget"` for findings about the widget tree. A diagnostic never
stops a render: an invalid prop is dropped (a `shortcut` no app can bind too,
by `bad-value`; what one is: controls-vectors.json beside this file),
an unknown icon is kept (the renderer draws a placeholder), a child-rule
violation keeps the child.

## 6. Events and controlled props

The events of each primitive and their payloads are `vocab.json`
`prims.<name>.events` (`payload`: field → type). The app sends an event when
its type is in the node's `e` — and an event that reports a controlled prop
(below) whenever the node has that prop, listened to or not, so the shadow
stays true (no handler runs; `xbn.event` returns `false`).

**Controlled props.** Some events report the app-side value of a prop
(`reports` in the vocabulary):

| Primitive | Event → prop |
|---|---|
| `field`, `composer` | `input`/`change`/`submit`/`send` `{value}` → `value` |
| `toggle`, `picker`, `stepper`, `slider` | `change {value}` → `value` |
| `picker` of several (`multiple`, rev 4) | `select {values}` → `values`; an `action`'s call carries them all as its `value` (§14) |
| `tabs` | `change {key}` → `selected` |
| `pager` | `change {key}` → `selected`: the page's own `key=` — what follows the first `:` of its key after the pager's (§3) — or its whole key where it has none. The app takes either as `selected`; a key no page has is the first page |
| `section` | `toggle {collapsed}` → `collapsed` |
| `disclosure`, `thinking`, `toolcard` | `toggle {open}` → `open` |
| `sheet` | `dismiss` → `open: false` |
| `screen` | `search {value}` → `search` |
| `list` | `selecting {value}` → `selecting`, `select {keys}` → `selected` |

**Files pasted or dropped** (D419). An app with `button` rev 6 uploads a file
pasted or dropped into a `composer` with `upload`, and into a multiline `field`
whose nearest `screen` or `sheet` holds a `button` with `attach` that can be
pressed (the first in order, none inside a further `screen` or `sheet`), as if
it had been picked there: `uploaded {name, response}` on the composer, or on
that button. What can be read as words goes into the text instead.
| `tokenfield` | `input {value}` → `query` |

A prop the tile binds is **controlled** (the tile owns it); an unbound one is
the renderer's. The runtime keeps a shadow of what the app shows: a report
for a bound prop updates the shadow first, so

- a re-render with the value the app reported sends nothing (typing costs one
  event per keystroke and no patch back);
- a re-render with a different value sends it as a plain `set` (a reset such as
  `draft = ''`, or the tile refusing a toggle), which the app applies;
- a report the tile heard after the `render()` that waits for its frame, and
  before that frame, stands: the waiting template could not know it, so its
  older value is not sent as a reset (another control in the same place — other
  `label`, `title` or `kind` — keeps its own). A tile that wants another value
  renders again, and that render's value is sent;
- a report for an unbound prop changes nothing;
- a bound prop with no listener is read-only: the app's change is reported,
  the tile's next render puts its own value back.

**Ordering.** If the app passes `n` and a report was produced before the app
applied the patch that last `set` that prop (`n` < that patch's `n`), the
runtime keeps the value it sent (the app shows that one) — so a tile that then
accepts the typed text resends it. What the app does:

- apply a `set` of a controlled prop when the value differs from what the
  control currently shows (a focused field included — that is how resets
  work); while an IME composition is in progress, defer it to the end of the
  composition;
- report each change with the event its type lists, passing `n`.

**Rows by key.** A tile names a `list`'s rows by its own keys (`key=`, else
the key of the `repeat` item the row comes from; two rows of one item share
it). On the wire they are **wire keys** both ways, since those are opaque
(§3): `selected` carries them, and the app sends them in `select {keys}` and
`move {key, before}`. The runtime translates: the tile's handler gets its own
keys. A key in `selected` that no row has now travels as the tile wrote it; the
app keeps it and sends it back with the others (a picked row that is filtered
out stays picked).

**A dropped row** (`move`, list rev 3) is shown where it was dropped at once,
in the app's copy of the tree: `key` leaves its place among its siblings (the
list's children, or its section's) and stands right before `before`, or last
when `before` is null. The runtime moves it in its shadow the same way before
the handler runs, so a tile that takes the new order sends nothing back and one
that keeps the old gets the row put back by an ordinary `move` op. When a patch
crossed the event (`n` is not the last one sent), the runtime sends the order of
the list's children again, a `move` op each.
**Asked once** (D419). Some props ask the app for something whenever their
value changes, and say nothing by staying: `focus` (`field`, `tokenfield`,
`composer`: the caret, the keyboard up) and `searchFocus` (`screen`) — a token
the app has not seen last on that node, `""` and absent asking nothing, the
first one asking when the node is first drawn; `insert` (`field`: `{id, text}`,
the text put in at the caret and reported as `input`) — a changed `id`, one
that is there when the node is first drawn counting as done. The app remembers
the last value by node, not by view: a field scrolled away and back asks
nothing again. An `insert` waits for the end of a composition in progress.

## 7. Rendering and frames

`render(tpl)` schedules a flush; renders before the flush coalesce (the last
wins). A flush happens at the first of: `xbn.frame()`, the document's
`requestAnimationFrame` (a 50 ms timer backs it up where frames stall, such as
a hidden view), or — with no `requestAnimationFrame` (node) — a 0 ms timer. The
app should call `xbn.frame()` on its display link while the tile is on screen;
calling it with nothing pending is cheap.

## 8. Caps

```json
{"v": 1, "renderer": "ios", "app": "1.0 (42)", "prims": {"screen": 1, "row": 1, "…": 1}, "features": ["chart.area", "markdown.tables", "widget"], "widgetSize": "small"}
```

- `v`: the tree format / vocabulary major the app speaks.
- `prims`: every primitive the app renders, with its revision (`vocab.json`
  `prims.<name>.rev`). A prop or event with `since: n`, an enum value in a
  prop's `enumSince` and a child in a child rule's `since` need revision ≥
  `n` (a soft prop is left out below it, one with a value from later as well;
  rev 2, D189: `screen`, `toolbar`, `list`, `actions`, `sheet`,
  `split`, `menu`, `transcript`; D233: `transcript` rev 3, `question`,
  `plan` and `composer` rev 2, and the new `card`, `connection`, `request`
  and `session` at rev 1; D413: `composer` rev 3, a `toolbar` among its
  children).
- `features`: flags for capabilities within a primitive (`vocab.json`
  `features`); an enum value that needs one says so (`chart` `kind: area` →
  `chart.area`); `action.link` — the app runs an action of the kind `link`
  (§14); an action holding one for an app without it is `unsupported`. Without `markdown.tables` the runtime turns tables into
  `code` blocks of their source instead of failing.
- The runtime checks every rendered node: a primitive missing from `prims`, a
  prop, listened-to event, enum value or child newer than its revision, or a
  value needing a missing feature → `{op:"error", kind:"unsupported"}` (§5).
- **Soft props** (`vocab.json`: `soft: true` beside `since`; D350's second
  round) are the exception: an app below their revision does without them.
  The runtime leaves such a prop out of that app's tree — no error, no
  diagnostic — and, for a moment the app can't format, writes the words
  itself in the runtime's locale when it renders: `row` `detailAt` into
  `detail` (when the tile set none), `row` `titleAt` and `button`
  `labelAt` into the `{time}` of `title` and `label`. The soft props:
  `row` rev 3 (`titleLines`, `subtitleLines`, `detailAt`, `detailFormat`,
  `titleAt`, `titleFormat`, `hour12`), `stat` rev 2 (`valueTone`), `time`
  rev 2 (`hour12`), `button` rev 4 (`labelAt`, `labelFormat`, `hour12`);
  D414's: `button` rev 5 (`gauge`, `spoken`), `row` rev 4 (`level`, `open`), `meter` rev 2 (`marks`), `field` rev 2 (`tip`, `inline`), `toggle`
  and `picker` rev 3 and `section` rev 2 (`tip`);
  D416's: `image` rev 2 (`w`, `h`, `low`) and `message` rev 3.
- **Soft events** (D419; `soft: true` beside an event's `since`): an app below
  the revision never sends such an event; the runtime leaves it out of the
  node's `e` for that app, with no error and no diagnostic, and the tile is
  drawn there without what it stands for (a list that can't be reordered).
- **Soft fields** (D416): a field of an object prop's shape may carry
  `since` and `soft: true` as a prop does; for an app below the revision the
  runtime leaves the field out of the value and sends the rest. The soft
  fields: `w` and `h` of an entry of `message` `files` (rev 3).
- **An image's box** (`image`; a `message`'s image files) is made before the
  image is loaded, from `height`, else from `w` and `h`, else the app's own
  plate, and the image never changes it. `low` is loaded as `src` is — the
  same resolution, the same refusals, the same size limits — and drawn in the
  box, and in the app's own viewer (`preview`), until `src` is there; when
  `src` fails it stays.
- `widget` is a **wire** feature, not a vocabulary one (it is not in
  `vocab.json` `features`): the app shows widget trees (§13). Without it the
  runtime never sends one. `widgetSize` (optional, `"small"` | `"wide"`,
  default `"small"`): the size class the widget is first shown at.
- `agent` is a **wire** feature too (D233), listed **only for the one tile
  the app shows as the person's workspace agent**: the runtime then sends
  `{op:"call", what:"agent"}` (§5) and delivers `xbn.agent` (§4). Every
  other tile's caps lack it, whatever the app can do. With it an app since
  D412 lists `agent.menu`: its own bar holds the agent's one ⋯ and Approvals,
  so the view draws no menu, and hears `{"type": "xbin:agent-show", "view":
  "notebook"|"can"}` through `xbn.agent` when that menu asks for a view of it.
- **`request` and `session` are drawn by the app, not from the tree.** A
  node carries an id (`request`: `id`, `kind`; `session`: `id`, `tile`) and
  nothing else; the app reads the request or change set
  (`GET /api/xbin/delegate/requests/<id>`, `/delegate/changesets/<id>`) and
  the session directory with the person's own session and draws what it
  read — the state, the words, the button. It draws them only in the tree
  of the tile it shows as the person's workspace agent; in any other tile's
  tree they are an inert line. A renderer without xbind (previews, the
  snapshot tests) draws a placeholder.
- **D350's wire features** (like `widget`, not vocabulary ones): `cards` —
  the app shows the widget as a card of its mobile screens: the card
  vocabulary (`vocab.json` `card`), the box in `card` (§15), `cardState`
  messages; `store` — the app keeps the tile's store and answers
  `{op:"call", what:"store"}` (without it the store lives in the runtime's
  memory); `changed` — the app delivers `tile-changed` with `xbn.changed`
  (without it the runtime listens on its document's event stream, the
  tile's own events only).
- **D421's and D422's wire features**: `toast`, `undo`, `haptic`, `choose`,
  `preview`, `contact`, `scan`, `addEvent` — the app answers the call of
  that name (§5). `open.schemes` is a vocabulary feature (`vocab.json`
  `features`): `open` and a `link` action take D420's other schemes; a
  `link` action holding one for an app without it is `unsupported`.
- `card` (optional, with `cards`): the card's box `{span, rows, cols,
  width, height}` (§15); later changes come as `xbn.card`.
- `width` (optional, `"compact"` | `"regular"`): the horizontal size class of
  the screen the tile is drawn on; later changes come as `xbn.width`. Absent:
  the app doesn't say (an older app, a preview) — `xbin.native.width` is
  `null`.
- Tiles test with `xbin.native.supports(name[, rev])` (a primitive with at least
  that revision, or a feature flag — `supports('widget')` and
  `supports('agent')` included).

## 9. `xbin.native` (tile side)

| Member | Wire |
|---|---|
| `caps` | the injected caps (normalized) |
| `supports(name[, rev])` | local |
| `meta({title, icon, badge})` | `{op:"meta"}` |
| `copy(text)` / `share({text, url, file})` / `open(url)` | `{op:"call"}` → a promise settled by `xbn.resolve` |
| `toast(o)` | `{op:"call", what:"toast"}`; `o.undo`, a function, travels as an id of the runtime's (`xbn.undo`); it runs once, also when the app only answers `"action"` |
| `undo(label, fn)` | `{op:"call", what:"undo", args:{id, label}}`; returns a function that sends `{id, drop: true}` |
| `haptic(kind)` | `{op:"call", what:"haptic"}`; no promise |
| `choose(o)` / `preview(files, index)` / `contact(o)` / `scan()` / `addEvent(o)` | `{op:"call"}` of that name → a promise settled by `xbn.resolve` |
| `state` / `saveState(obj)` | the injected blob / `{op:"state"}` |
| `widgetSize` | the widget's size class, `"small"` \| `"wide"` (§13) — `caps.widgetSize`, then `xbn.widgetSize` |
| `on('widgetsize', fn)` | `fn(size)` after each `xbn.widgetSize` change; returns an unsubscribe function |
| `width` | the screen's horizontal size class, `"compact"` \| `"regular"`, or `null` when the app doesn't say — `caps.width`, then `xbn.width` |
| `on('width', fn)` | `fn(width)` after each `xbn.width` change; returns an unsubscribe function |
| `agent(msg)` | `{op:"call", what:"agent", args:{msg}}` → a promise settled by `xbn.resolve`; rejects at once (no message) without the wire feature `agent`, or when `msg` is not an object with a string `type` |
| `on('agent', fn)` | `fn(msg)` for each `xbn.agent(msg)` — delivered only with the wire feature `agent`; returns an unsubscribe function |
| `card` / `on('card', fn)` | the card's box (§15), `null` without `cards` — `caps.card`, then `xbn.card` |
| `ready()` | `{op:"ready"}`, once (§17) |
| `cardState({state, text})` | `{op:"cardState"}` — only with `cards` |
| `store` | `get`/`set`/`delete`/`keys` → `{op:"call", what:"store"}` with `store`, else memory (§16) |
| `on('changed', fn)` | `fn({keys})` for each `xbn.changed` — or, without the wire feature `changed`, each `tile-changed` event of the tile on `xbin.events` |
| `on('refresh', fn)` | `fn({reason})` for each `xbn.refresh` |

## 10. Props and values

Types (`vocab.json`): `string`, `number` (finite), `bool`, `json` (any JSON),
`array` (`of`: the item schema), `object` (`shape`: field schemas; unknown
fields are kept with a `bad-value` diagnostic), or a list of these (the first
that matches). `enum` restricts strings; `token` names a set in `tokens`
(`tone`, `noticeTone`, `type`, `gap`, `height`, `icon`). Coercions the runtime
applies before sending: a number bound to a string prop becomes its decimal
string (`detail=${42}` → `"42"`); static attributes convert to the prop's type
(`lines="3"` → `3`, a bare `nav` → `true`); `?name=${v}` is `!!v`; `null`,
`undefined` and `nothing` leave the prop out. Values are snapshots — mutating
a bound array and re-rendering sends the change.

Text content becomes a prop for `text`, `badge`, `code` (`text`) and `button`
(`label`): static runs collapse whitespace like HTML and trim at the ends
(`code` keeps them verbatim, minus a leading line break and trailing
whitespace); bound values are inserted verbatim.

`text` is always verbatim (`Text(verbatim:)`); markup exists only as markdown
tokens.

## 11. Markdown tokens

`markdown` nodes carry `tokens` instead of `source`; `message` nodes with
`markdown: true` carry `tokens` beside `text`. The runtime lexes with the
vendored marked (gfm, single newlines are breaks) into this subset — raw HTML
dropped, images as the text `[image: alt]`, never loaded:

Blocks:

| Token | Shape |
|---|---|
| heading | `{"t": "heading", "depth": 1…6, "c": [inline…]}` |
| paragraph | `{"t": "paragraph", "c": [inline…]}` |
| list | `{"t": "list", "ordered": bool, "start"?: n (ordered only), "loose": bool, "items": [{"c": [block…], "task"?: true, "checked"?: bool}]}` |
| code | `{"t": "code", "text": "…", "lang"?: "go"}` |
| blockquote | `{"t": "blockquote", "c": [block…]}` |
| table | `{"t": "table", "align": ["left"\|"center"\|"right"\|null…], "header": [[inline…]…], "rows": [[[inline…]…]…]}` |
| hr | `{"t": "hr"}` |

Inline:

| Token | Shape |
|---|---|
| text | `{"t": "text", "text": "…"}` (entities decoded; adjacent runs merged) |
| strong, em, del | `{"t": "strong"\|"em"\|"del", "c": [inline…]}` |
| codespan | `{"t": "codespan", "text": "…"}` (verbatim) |
| link | `{"t": "link", "href": "https:…"\|"http:…"\|"mailto:…", "c": [inline…]}` — other schemes and relative links become their text |
| br | `{"t": "br"}` |
| mark | `{"t": "mark", "tone"?: "warn", "id"?: "…", "label"?: "…", "c": [text or codespan]}` — highlighted words (below) |

A tapped link fires the node's `link {href}` event (`markdown`, `message`)
when the tile listens; opening it needs `cap:open-links`. While `streaming` is true the
runtime re-lexes only the tail of an append-only source; the render with
`streaming` false is always a full lex.

**Highlights** (D433: `text` and `markdown` rev 3, `message` rev 6). A tile's
`highlights` never reach the wire: the runtime finds the places
(`xb/rt-highlights.js`) and sends

- on `text`, and a `message` without `markdown`, the prop `marks`:
  `[{"start": n, "end": n, "tone"?, "id"?, "label"?}…]`, in order, none in
  another, in UTF-16 units of `text`, never half a character;
- in markdown, a `mark` token round the words, always the innermost: a passage
  across bold, a link or two paragraphs is several `mark`s of one `id`. A
  `code` block carries `marks` as above.

`tone` absent is a highlighter's yellow. The words are drawn in the text colour
on the tone's tint, whatever colour the rest has. `id` is there only where the
node listens for `highlight`: those words are underlined, and a tap on them
sends `highlight {id}`. A link in a highlight stays a link, and has the tap.
`label` is for VoiceOver. An app below the revision gets neither (soft, §8).

## 12. A round trip

```js
render(html`<screen title="Counter" style="form"><section>
  <row title="Count" detail=${count}/>
  <button role="primary" @tap=${inc}>+1</button></section></screen>`);
```

1. runtime → `{"op":"mount","v":1,"n":1,"root":{"k":"r","t":"screen","p":{"title":"Counter","style":"form"},"c":[{"k":"r.0","t":"section","c":[{"k":"r.0.0","t":"row","p":{"title":"Count","detail":"42"}},{"k":"r.0.1","t":"button","p":{"role":"primary","label":"+1"},"e":["tap"]}]}]}}`
2. user taps → app calls `xbn.event("r.0.1", "tap", {}, 1)`
3. the tile's `inc` runs, re-renders → runtime → `{"op":"patch","n":2,"ops":[["set","r.0.0",{"detail":"43"}]]}`

## 13. Widgets

A tile may render a second, small tree — its **widget**: a card the app shows
on its screens (the phone's grid of tiles), next to the full screen `render()`
draws. The tile calls `widget(template)` (`import { widget } from
'/vendor/xb-native.js'`), which works exactly like `render()` on a tree of
its own.

**Gated by caps.** The runtime sends widget trees only when the app's caps
list the feature `widget` (§8). Otherwise `widget()` is dropped silently and
the app sees exactly what it saw before widgets existed — no message, field
or counter differs. An app without widget support draws a standard card.

**Messages.** The widget tree is the ordinary `mount`/`patch` (§5) with
`"target": "widget"`:

```json
{"op": "mount", "target": "widget", "v": 1, "n": 1, "root": {"k": "r", "t": "stack", "c": [{"k": "r.0", "t": "text", "p": {"text": "42", "style": "largeTitle"}}, {"k": "r.1", "t": "button", "p": {"label": "+1", "icon": "plus"}, "e": ["tap"]}]}}
{"op": "patch", "target": "widget", "n": 2, "ops": [["set", "r.0", {"text": "43"}]]}
```

- Keys follow §3 with the widget's own root `r`: they are unique within a
  tree, not across the two — the same key may name a node in each.
- `n`, the shadow and the handlers are per tree: an event the app sends for
  the widget passes `target: "widget"` (`xbn.event(k, type, payload, n,
  "widget")`, `n` being the widget's last applied `n`) and runs only the
  widget's handler — never a main-tree one; `xbn.remount("widget")` resends
  it.
- One flush sends the main tree's message first, then the widget's.
- `error`/`diag` messages produced while rendering the widget carry
  `"target": "widget"`: an `unsupported` or `exception` about the widget
  never means the tile's screen falls back — the app shows the standard card.

**Size classes.** `small` — one column of the screen's two-column grid (on a
390 pt phone: 177 × 132 pt, the widget itself 157 × 112 inside the card's
10 pt inset); `wide` — both columns (366 × 132 pt). The app
tells the runtime the first size in `caps.widgetSize` and every change with
`xbn.widgetSize(size)`; the tile reads `xbin.native.widgetSize` and hears
changes with `xbin.native.on('widgetsize', fn)`, re-rendering its widget. The
app draws the widget root at the card's fixed size — no scrolling, no screen
chrome, clipped. Above the default text size the cards grow with the
reader's Dynamic Type as body text does (xxxLarge: about 179 pt tall), so
larger text makes a taller box rather than clipping the widget.

**Vocabulary.** A widget may use `stack`, `text`, `icon`, `badge`, `chart`,
`progress`, `button` and `row` (`vocab.json` `widget.prims`); a `fragment`
root holds several. Any other primitive is dropped from the widget tree with
an `error` diagnostic `widget-tag` (`bx lint --native` fails on it), so an app
only ever receives these. A `button` or a `row` with `tap` is interactive in
the card; **a tap anywhere else opens the tile**.

The vocabulary list, the feature name and the size classes are `vocab.json`
`widget` (`{feature, sizes, prims}`).

## 14. Actions

`action` (D350; `vocab.json`: `button` rev 3, `row`, `toggle`, `picker` rev 2,
`stat`, a `kv` row, an `agenda` row, `stepper`, `slider`) is what **the app** does when the
person taps the node — or changes a valued control's value — whether or
not the tile's runtime is live: a card drawn from a kept copy still
responds. `web/xb/actions.js` is the reference; XbinCore's `NativeAction`
answers the same; both are held to [`action-vectors.json`](action-vectors.json).

**The wire.** A JSON object, the prop's value as the tile wrote it, with
exactly one kind:

| Kind | Value | The app |
|---|---|---|
| `open` | a route: the view's `location.hash` without `#` (a leading `#` is dropped); at most 512 characters, no control characters | opens the tile at that inner screen: a runtime started with that fragment (`/c/<tile>/?native=1#<route>`), or `xbn.navigate` on a live one (after `xbn.open()` for a runtime booted for its card) |
| `web` | a path of the tile (`""`: its page) | opens the tile's web page at `/c/<tile>/<path>` — `pagePath` of `xb/tile-resource.js`; anything else is refused |
| `copy` | text, at most 64 KiB | the clipboard |
| `share` | `{text?, url?, file?}`, one at least: `text` at most 64 KiB, `url` an `http:`/`https:` URL, `file` a path of the tile (`assetPath`) | the share sheet; the file downloaded with the tile's frame token |
| `call` | `{method?, path, body?, confirm?, then?}` | below |
| `link` | an https URL (D350's second round; the feature `action.link`); with `open.schemes` (D420) also a `mailto:`, `tel:` or `sms:` address by §5's rules | opens it in the system browser — never a web view of the app's, never with the tile's credential or the person's session — or in Mail, the phone, Messages; only when the tile holds `cap:open-links`, after naming where it goes on the control (`NativeLink.accessibilityWords`: "opens github.com outside the app", "opens Mail", "calls +48…") |

An https `link` is refused (nothing opens) unless it is `https://` (any case)
followed by a host: never another scheme, a scheme-relative (`//host`) or
relative URL; no user or password before the host (`@` in the authority);
no space, backslash, C0 or C1 control, DEL or format character (bidi
overrides, zero-widths) anywhere; a host of ASCII letters, digits and
hyphens in labels of 1–63 that don't begin or end with a hyphen, or a
bracketed IPv6 address; a port 1–65535; at most 2048 UTF-16 units. The
resolved action is `{kind: "link", url, host}`: the URL with its scheme
lower-cased, its host and port lower-cased; another scheme's is `{kind:
"link", url, scheme, number?}`; `http:` is never a link action. A valued control's action is
never a link. XbinCore: `NativeCardAction.check` (the link and every other
kind; `NativeAction.check` is unchanged and refuses a link), `NativeLink`,
`NativeCaps.linkFeature`.

A `call`: `method` `POST` (the default), `PUT`, `PATCH` or `DELETE` (case
does not matter); `path` resolves only to the tile's **own API** —
`apiPath` of `xb/tile-resource.js`, the composer upload's rule: relative
to `/api/<tile>/`, a root-relative `/x` under it too, or `/api/<tile>/…`
itself; never another tile's or a nested tile's, never xbind's `/api/xbin/…`,
no traversal, no scheme or host; a `frame` query parameter is dropped.
`body` any JSON, sent as `application/json`; `confirm {title, message,
label, destructive}` is asked first; `then: "refresh"` refreshes the card
after a 2xx. Anything else (an unknown kind, two kinds, a `GET`, a path
outside the tile's API, an unknown `then`) is **refused**: nothing runs. A
valued control's (`toggle`, `picker`, `stepper`, `slider`) action is a
`call` only, carrying the new value: an object body (or none) gets
`value` — `{value: 22}`, `{"scene": "evening", "value": 40}` — any other
body goes as it is.

**When.** A user's event on a node with an action: `tap` (`kv`, `agenda`: `tap
{index}`, the row's action), or `change {value}` for a valued control.
While the runtime is live and the node listens to that event, the
**handler wins**: the event goes to the tile (`xbn.event`) and the action
doesn't run. Otherwise the app runs the action — still reporting a
`change` of a controlled value to a live runtime, so its shadow stays true
(§6). The control shows busy while it runs.

**Credential.** A call goes with the tile's frame token (the one the app's
scheme handler uses for the tile, renewed the same way), from the app's
own transport — the person's session never. The routes that decide (an
approval, a standing approval, the agent's switches, a change set) refuse
a tile's credential (D233; `TestNativeActionCredentialDecidesNothing`),
and an action can't name them anyway.

**After a call.** To a live runtime whose node listens to `done`:
`xbn.event(k, "done", {status, ok, body, index?}, n, target)` — `status`
the HTTP status (`0`: no answer), `ok` a 2xx, `body` the answer's JSON
(else its text, `null` when empty), `index` a `kv`'s row. A 2xx with
`then: "refresh"`: `xbn.refresh("action")` to a live runtime; a kept copy
is refreshed by the app (its runtime started, the card redrawn when its
tree changed). A failed call shows on the control; a kept copy's valued
control goes back to its value. Nothing is queued: offline, a call's
control is disabled.

## 15. Cards

A card of the app's mobile screens (D350) is the tile's **widget tree**
(§13) for an app whose caps list `widget` and `cards`: the same messages
(`target: "widget"`), events and keys, with

- **the box**: `caps.card` = `{span, rows, cols, width, height}` — the
  columns of the screen's grid the card spans (1–12; at most `cols`), its
  rows (1–8, or `"auto"`: the full width, its height following its content
  up to 8 rows), the screen's columns, and the size in points of the
  card's content: inside its 8-point inset, under the 28-point title bar the
  app draws (the grid: docs/native.md §The grid and the card;
  `xb/kit-format.js` `cardBox`, XbinRendererModel `XbinCardGrid`). Later
  boxes come as `xbn.card(box)`. `widgetSize` follows the span (`small` up
  to 2, else `wide`). Larger text grows the card by whole rows
  (`grownRows`); the box keeps the person's span and rows. With the
  reader's text size (D350's second round) the box also carries
  `textScale` (1 at the default; `XbinCardGrid.textScale(scaledBody:)`)
  and the box the card grows to, `grownRows` and `grownHeight` (its
  content's points) — `XbinCardGrid.box(span:rows:screenWidth:textScale:)`,
  `kit-format.js` `cardBox(spec, width, textScale)`, `kit-vectors.json`
  `cards` — and the app sends `xbn.card(box)` again when the reader changes
  their text size. An `auto` card's bound grows the same way: 8 rows at the
  default size, `grownRows(8)` at a larger one (its `grownHeight`).
- **its metrics**: a row outside a list and a card group is at least 44 pt
  tall, its text 10 pt from top and bottom, with no side padding on a card
  (XbinRendererModel `XbinRowMetrics`); each card fixture's content height
  is the same in both renderers within `card-heights.json`'s tolerance, and
  fits its box (or not) alike.
- **the card vocabulary**: `vocab.json` `card.prims`. A primitive outside
  it is dropped with `widget-tag`. Without `cards`, a widget keeps §13's
  list — a primitive of the vocabulary before D350 outside it is dropped
  with `widget-tag` as before, and a kit primitive the app doesn't know is
  `unsupported` (target `widget`): that app shows its standard card.
- **its state**: `{op:"cardState"}` (§5) — the app draws `loading` (its grey
  loading shapes), `error` or `empty` (one line: the `text`, else its own
  words) over the tree, until a `null` state.
- **an older kit**: an `unsupported` error about the widget from an app
  with `cards` (a newer prop, a newer primitive) keeps the kept copy of the
  card and says over it "Update the xbin app to show this tile's newest
  card" (`NativeCardWords.updateApp`).

## 16. The store

`xbin.native.store` (D350): `get(key)`, `set(key, value)`, `delete(key)`,
`keys(prefix?)`, each a promise. With the wire feature `store` each is a
`{"op": "call", "what": "store", "args": {"op": "get"|"set"|"delete"|"keys",
"key"?, "value"?, "prefix"?}}` the app answers (§5); without it, the
runtime's memory answers (`xb/store-memory.js`), for the runtime's life.
The rules, the same on both sides ([`store-vectors.json`](store-vectors.json);
`web/xb/store-memory.js`, XbinCore `NativeTileStore`):

- a key is a string of 1–200 UTF-16 units without control characters; a
  value is JSON — the runtime refuses `undefined`, functions and
  non-finite numbers before anything is sent (`bad-value`);
- a value is at most 1 MiB, and a tile's store at most 5 MiB, counted as
  the UTF-8 bytes of each key plus its value's JSON text as
  `JSON.stringify` writes it (`too-big`, `full`; nothing changes);
- past 50 MiB for the workspace, the app drops the least recently used
  OTHER tiles' stores, whole;
- a refusal rejects with `"<code>: <words>"`: `bad-key`, `bad-value`,
  `too-big`, `full`, `bad-op`;
- `keys` sorts by UTF-16 code units; `get` of a missing key is `null`.

Never secrets. The app keeps it per (workspace, tile scope) in
Application Support, out of backups, and clears a scope when the tile
leaves `/components`, on a partition change, when the workspace is removed
and at sign-out.

## 17. Paint from the kept copy: `ready` and `changed`

The app keeps the last tree each card and inner screen showed, and draws
it at once next time while the runtime starts. Then:

- a runtime that has sent `ready` (§5) once is a tile that says when its
  data is real: from then on, while the app shows a kept copy, it applies
  that runtime's trees **off screen** until the runtime's `ready`, and then
  adopts the runtime's tree into the shown one as a patch of the
  differences by key (XbinCore `TreeDiff.ops`, `TreeStore.adopt`): an
  unchanged tree changes nothing on screen, a changed prop is one updated
  node. The app remembers that the tile uses `ready`; a tile that never
  sent it is shown at its first mount (and adopted by key the same way).
- `tile-changed` (D349): with the wire feature `changed` the app follows
  the workspace's events and calls `xbn.changed({keys})` on the tile's live
  runtime; a kept copy whose tile changed is marked stale and refreshed
  when it is visible. Without the feature (an older app, a preview) the
  runtime subscribes to its own document's events when the tile listens
  (`xbin.events`), and takes the tile's own `tile-changed` only.

## 18. Edits

`edits` (D419) takes two texts, `before` and `after`. The runtime compares them
once, word by word (`web/xb/rt-edits.js`), and the node carries `parts` in
their place, so every renderer and the tile agree on which change is number 3:

```json
{"k": "r.0", "t": "edits", "p": {"decisions": ["open"], "parts": [{"same": "the "}, {"old": "quick", "new": "slow"}, {"same": " fox"}]}, "e": ["decide"]}
```

- A part is `{"same": text}`, what both texts have, or a **change**, `{"old":
  text, "new": text}`: `old` is `""` where words come, `new` where they go.
  Same and change take turns. Every `same` and `old` in order is `before`,
  every `same` and `new` is `after`; line endings are `\n`.
- Changes are numbered in reading order, from 0. `decisions[i]` is `open`,
  `accept` or `reject`; one that is missing, or anything else, is `open`, and
  more than there are changes are ignored.
- Compared are words, numbers, punctuation marks and line breaks; blanks go
  with them. Script written without spaces is cut into words where the engine
  knows them (`Intl.Segmenter`), else into characters. A deletion and an
  insertion at one place are one change, and so are changes with only blanks
  between them; a line break both texts have parts them. A small word left
  alone between two rewritten phrases goes with them, and a sentence with
  little left of it is one change.
- At most 20,000 characters a side. A longer text is one change between the
  first and the last common line, with the diagnostic `edits-long`.

**`decide`.** The person accepts or rejects the change in focus: the app shows
the new `decisions` (a controlled prop, §6) and sends `decide {decisions, text,
open}` — one decision per change; `text`, the whole text by them, a change
still open left as it was; `open`, how many are. Accepting an accepted change
again opens it again. After a decision the focus goes to the next open change,
else to the first one, else it stays. A renderer forgets its own focus and
unbound decisions when `parts` change.

The parts, what a decision makes of the text, the words a change is read out in
and where the focus goes next are [`edits-vectors.json`](edits-vectors.json).
