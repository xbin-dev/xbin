# Native app UI — `native.js`

The xbin app (iOS first) shows every tile of a workspace. By default a tile
opens as its web page — the same `index.html` the browser shell frames —
inside native chrome. A tile may also ship **`native.js`**: a module that
describes its UI in a small semantic vocabulary (screens, sections, rows,
fields, buttons, a chat transcript, …) which the app draws with platform
controls. This page is the builder's reference: when to write one, the
template API, every primitive, the rules, and how to check what you made
without a phone.

> **Status.** The app is in development. Everything on this page ships in
> xbind today — the runtime (`/vendor/xb-native.js`), the vocabulary, the
> runtime document and the checking tools (`bx lint --native`, `bx preview
> --native`, `bx native tree`) — so native UIs can be written and checked
> now. The app side described here is built: live reload, the `terminal`,
> `canvas` and composer-upload hatches, drawers, folded actions, message
> thumbnails and IME-safe fields; it has not run on a device yet. The
> desktop shell never shows native UIs: browsers keep showing
> `index.html`.

**Related:** [elements.md §Native app UI](/docs/elements.md) (what xbind
serves: discovery, the runtime document, entry paths, live reload) ·
[bx.md §Native UIs](/docs/bx.md) (previews, lint, fixture replays) ·
[compat.md](/docs/compat.md) (the additive contract) ·
[frontend-kit.md](/docs/frontend-kit.md) (the `/vendor/` modules) ·
decisions D91 (the runtime, vocabulary and wire format), D92 and D109 (how
the app and its renderers are verified), D99 (live reload in the app), D101
(switching native views off), D103 (the escape hatches) and D104 (drawers,
folded actions, input methods).

## When to write one

- **Every tile already works in the app**, as its web page. Add `native.js`
  when people use the tile on a phone and a list, a form or a chat would
  serve them better than a shrunken page: approval queues, settings, status
  lists, chat.
- **Visually complex tiles stay web**: custom graphics, many charts,
  canvases, editors, maps, dense dashboards. The page is the most expressive
  surface and remains the tile's UI everywhere else.
- **Native UI is for mobile.** The web page stays the fallback
  (§Fallback), so keep it working and test both.

## Quick start

`native.js` sits next to `xbin.json`. The counter example ships this one
(`examples/counter-go/native.js`):

```js
// examples/counter-go/native.js — the counter as a native view for the xbin app: a list screen, a form in a
// sheet, a write that can be taken back, and the card. Read it beside docs/native.md; the web page (index.html)
// stays the tile's UI in the browser.
import { html, render, repeat, nothing, native } from '/vendor/xb-native.js';
import { cachedApi, peekCached, selfApi, jbody } from '/vendor/bx-kit.js';
import './card.js'; // the tile's card on the app's mobile screens

let s = null;      // GET /stats: {count, step, goal, history: [{at, by, count}]}
let failed = '';   // why the last request didn't work
let draft = null;  // the open form: {goal, step}

async function load() {
  try { s = (await cachedApi('/stats')).data; failed = ''; } catch (e) { failed = String(e.message ?? e); }
  paint();
}
// act: one write, then what it changed
async function act(path, opts = { method: 'POST' }) {
  try { await selfApi(path, opts); } catch (e) { failed = String(e.message ?? e); paint(); return false; }
  await load();
  return true;
}
async function reset() { // it can be taken back, so it happens at once and nothing asks first
  if (await act('/reset')) native.toast({ text: 'Counter reset', undo: () => act('/reset/undo') }).catch(() => {});
}
async function save() {
  const { goal, step } = draft;
  if (await act('/goal', jbody({ value: goal }, 'PUT')) && await act('/step', jbody({ value: step }, 'PUT'))) edit(null);
}
const edit = (o) => { draft = o && { ...draft, ...o }; paint(); };

const counter = () => html`
  <screen title="Counter" style="list" refreshable @refresh=${load}>
    <toolbar>
      <menu icon="ellipsis" label="More">
        <button icon="sliders" ?disabled=${!s} @tap=${() => edit({ goal: s.goal, step: s.step })}>Goal and step</button>
        <button icon="history" ?disabled=${!s?.count} @tap=${reset}>Reset</button>
      </menu>
    </toolbar>
    <toolbar place="bottom">
      <button style="filled" ?disabled=${!s} @tap=${() => act('/count')}>${`+${s?.step ?? 1}`}</button>
    </toolbar>
    ${failed ? html`<notice tone="danger" text=${failed}><button @tap=${load}>Try again</button></notice>` : nothing}
    <section>
      <stack>
        ${s ? html`<stat label="Count" value=${s.count}/>
          <meter label="Goal" value=${s.count} max=${s.goal} detail=${`${s.count} of ${s.goal}`}/>` : html`<skeleton kind="stat"/>`}
      </stack>
    </section>
    ${s?.history.length ? html`<section title="Last counted">
      ${repeat(s.history, (h) => h.at, (h) => html`<row avatar=${{ name: h.by }} title=${h.count} subtitle=${h.by} detailAt=${h.at} detailPlace="title"/>`)}
    </section>` : nothing}
  </screen>`;

const form = () => html`
  <sheet open=${!!draft} title="Goal and step" detents="fit" @dismiss=${() => edit(null)}>
    <toolbar><button role="primary" ?disabled=${!draft || (draft.goal === s.goal && draft.step === s.step)} @tap=${save}>Save</button></toolbar>
    ${draft ? html`<section>
      <stepper label="Goal" value=${draft.goal} min="10" max="1000" step="10" @change=${(e) => edit({ goal: e.value })}/>
      <slider label="Step" value=${draft.step} min="1" max="10" step="1" @change=${(e) => edit({ step: e.value })}/>
    </section>` : nothing}
  </sheet>`;

const paint = () => render(html`${counter()}${form()}`);

native.on('changed', load);                      // the backend said something changed (xbin.TileChanged)
s = (await peekCached('/stats'))?.data ?? null;  // what this phone kept from last time, before anything is asked
paint();
load();
```

That is most of what a view needs:

| In the code | What it is |
|---|---|
| `peekCached`, `paint()`, `load()` at the end | what this phone kept from last time is drawn at once; `skeleton` shapes where nothing was kept; then the backend's answer (§Paint from the kept copy) |
| `<screen style="list" refreshable>` | a list screen with a large title, pulled to refresh |
| `<toolbar>`, `<toolbar place="bottom">` | what is done seldom behind ⋯, the one thing done most as the filled button under the thumb |
| `<notice>` with a button | a request that failed: why, and the one thing that helps |
| `repeat(list, key, row)` | rows with a stable key: they come, go and move with a motion; `detailAt` is a moment the app words and keeps current |
| `reset()` | something that can be taken back happens at once, with Undo in a `toast`; `confirm` is for what can't |
| `<sheet detents="fit">` | a form: a draft of its own, and one Save, disabled until there is something to save |
| `native.on('changed', load)` | the backend said its data changed (`xbin.TileChanged`): no timer |
| `import './card.js'` | the card on the app's mobile screens (§Build a card): `examples/counter-go/card.js` is a complete one |

Import `html` and `render` from `/vendor/xb-native.js`, call `render()` with
a template whenever your state changes, and talk to your backend with the same
calls your page makes (the kit's `selfApi` calls your own API through
`xbin.fetch` and returns the JSON). A list of many things with swipes,
picking, search and a letter to write is `examples/email`; days and moments are
`examples/calendar`; [native-patterns.md](/docs/native-patterns.md) has each
pattern by itself. What the app draws is a tree of vocabulary nodes (here with
nobody in the history yet):

```json
{"v":1,"root":{"k":"r","t":"fragment","c":[
  {"k":"r.0","t":"screen","p":{"title":"Counter","style":"list","refreshable":true},"e":["refresh"],"c":[
    {"k":"r.0.0","t":"toolbar","c":[
      {"k":"r.0.0.0","t":"menu","p":{"icon":"ellipsis","label":"More"},"c":[
        {"k":"r.0.0.0.0","t":"button","p":{"icon":"sliders","disabled":false,"label":"Goal and step"},"e":["tap"]},
        {"k":"r.0.0.0.1","t":"button","p":{"icon":"history","disabled":false,"label":"Reset"},"e":["tap"]}
      ]}
    ]},
    {"k":"r.0.1","t":"toolbar","p":{"place":"bottom"},"c":[
      {"k":"r.0.1.0","t":"button","p":{"style":"filled","disabled":false,"label":"+1"},"e":["tap"]}
    ]},
    {"k":"r.0.3","t":"section","c":[
      {"k":"r.0.3.0","t":"stack","c":[
        {"k":"r.0.3.0.0.0","t":"stat","p":{"label":"Count","value":"42"}},
        {"k":"r.0.3.0.0.1","t":"meter","p":{"label":"Goal","value":42,"max":100,"detail":"42 of 100"}}
      ]}
    ]}
  ]},
  {"k":"r.1","t":"sheet","p":{"open":false,"title":"Goal and step","detents":"fit"},"e":["dismiss"],"c":[
    {"k":"r.1.0","t":"toolbar","c":[
      {"k":"r.1.0.0","t":"button","p":{"role":"primary","disabled":true,"label":"Save"},"e":["tap"]}
    ]}
  ]}
]}}
```

Look at it before you ship it:

```sh
bx native tree apps/counter                              # the tree above
bx preview --native apps/counter --out /tmp/counter.png  # a picture — open it
bx lint --native apps/counter                            # problems, sizes, app revisions
```

A new tile made from the **starter** template has the start of a view in
`native.example.js` (a list, a swipe with Undo, a form): build in it, then name
it `native.js`.

To use another file than `native.js`, name it in the manifest:
`"native": "./mobile/main.js"` ([elements.md](/docs/elements.md)).

## How it runs

The app opens a native tile by loading its **runtime document**,
`/c/<tile>/?native=1`, in a hidden WebKit view. xbind generates it: the same
head injection as your `index.html` gets, plus one module script that
imports `/vendor/xb-native.js` and then loads your entry with its `boot()` —
so a `native.js` that fails to load is reported to the app at once. So:

- **Same identity and sandbox as your page.** `window.xbin` is the object
  your page gets — `xbin.fetch`, `ws`, `url`, `bus`, `events`, `iface`,
  `self`, `status`, `notify`, … — with your tile's frame token, grants and
  opaque-origin sandbox. Nothing in it runs as the signed-in user.
- **The whole web platform**: ES modules, `fetch` with streaming bodies,
  WebSocket, timers, `Intl`, `TextDecoderStream`. A `text/event-stream`
  body may carry extra SSE comment lines (`:`) when it goes quiet — the app
  sends them so WebKit hands over the newest event; skip lines starting
  with `:`, as SSE parsers do.
- **Shared code.** `native.js` imports your own modules (`./model.js`,
  `./fmt.js`) — the same files `index.html` imports, resolved against the
  tile directory. A module that imports `lit` still loads (the runtime is a
  real document; it just never shows one). Keep the logic in plain modules
  both views import and keep both views thin — the builtin chat tile's
  `chat-core.js` and the Prometheus viewer's `prom.js` are the pattern.
- **Deep links** (rev 2 apps). A link to the tile with a fragment —
  `xbin://<workspace>/c/apps/desk#t=t-2`, a push notification's link — opens
  the native view with that fragment as `location.hash` when your module
  starts; a link that arrives while the view runs sets `location.hash` and
  fires `hashchange` (also for the hash it already has: the user asked to
  go there again). Read the hash at start and listen to `hashchange`, as
  the web page would; an older app opens the view without it.
- **Visibility.** `document.visibilityState` is `visible` while the tile is
  on screen and `hidden` when it is not (with a `visibilitychange` event):
  poll slower when hidden, as the examples do.
- **Live reload.** Saving the entry reloads the native view the way a web
  frame reloads; the backend is not restarted for it
  ([elements.md](/docs/elements.md) has the one exception). The app follows
  the workspace's event stream while it shows the workspace: a change in
  your tile reloads its open native view (or web page) in every window
  that shows it — the most specific open tile, as in the shell.
- **Only the app loads it** (and the previews in §Checking it). The shell
  and `<bx-frame>` never run `native.js`.

## Templates

```js
import { html, render, repeat, nothing } from '/vendor/xb-native.js';
```

The API is lit's shape, but the markup is the vocabulary, not HTML:

- **Tags are primitives** (§The vocabulary). Self-closing tags are
  allowed (`<row title="x"/>`), attribute names keep their case, `&amp;
  &lt; &gt; &quot; &#39; &apos; &nbsp;` and numeric entities decode, and
  `<!-- comments -->` are dropped. A template is parsed once per call site,
  as in lit.
- **Bindings:**

  | Syntax | Meaning |
  |---|---|
  | `name="text"` | a static value, converted to the prop's type (`lines="3"` is 3, `options='[…]'` parses as JSON) |
  | `name` (bare) | `true` (`<row nav>`) |
  | `name=${v}` | the raw JS value — number, bool, array, object. A number bound to a string prop becomes its decimal string (`detail=${42}` → `"42"`); `null`, `undefined` and `nothing` leave the prop out |
  | `name="a ${v} b"` | string interpolation |
  | `?name=${v}` | a bool (`!!v`) |
  | `.name=${v}` | the same as `name=${v}` (a lit habit, accepted) |
  | `@event=${fn}` | an event handler (§Events) |
  | `key=${x}` | the node's key (§Keys) — not a prop, except on `tab`, whose `key` is its prop |

- **Children**: a hole takes a template, an array, `repeat(…)`, `nothing`, or
  a string or number (which becomes a `text` node); `null`, `undefined`,
  `false`, `true` and `''` render nothing.
- **Text content** is a prop for four primitives: `<text>`, `<badge>` and
  `<code>` put theirs in `text`, `<button>` in `label`. Static text collapses
  whitespace like HTML (in `code` it is kept, minus a leading line break and
  trailing whitespace); bound values go in verbatim; elements inside them
  are dropped.
- **Several top-level elements** render side by side — typically a `nav`
  with a `sheet` laid over it.
- **Not supported**: dynamic tag names (`<${tag}>`), bindings outside
  attribute values (`<row ${props}>`), lit directives (`classMap`,
  `styleMap`, `unsafeHTML`, …) and lit's own `html` — a lit template inside
  a native render is dropped with a `lit-template` error. `style` is a
  vocabulary prop (a screen's `list`·`form`·`scroll`, a text's type role),
  never CSS, and there is no `class`.

### `render()`

`render(template)` schedules a render; renders coalesce per frame and the
last one wins. The runtime diffs the new tree against what the app shows and
sends only the changes — **an unchanged render sends nothing**. So keep
state in plain variables and re-render after every change or poll (the
examples' `paint()`); there is no component model to learn.

**Render something at once.** A tile that has drawn nothing about 6 s after
it was opened gets a quiet "Still loading" bar under its spinner — why, when
the app knows (its code downloading, its backend being built or starting, the
workspace not answering yet, the tile not having drawn), and a button to open
its web page for this visit. The app never switches to the web page by itself
for slowness (D348), so a tile that waits on its backend before drawing looks
stuck: a screen with `<progress label="loading…"/>` is enough, and shows at
once.

### Keys

Every node has a key, stable across renders. The app keeps per-node state
by key (a scroll position, a focused field, a disclosure the user opened),
and `bx native tree` steps and fixtures name nodes by it. Keys come from
template positions: the root is `r`, the element in slot 1 of it is `r.1`,
and so on — a conditional hole keeps its slot even when it renders nothing,
so its siblings keep their keys.

Lists need identity: ``repeat(items, (x) => x.id, (x) => html`…`)`` keys each
item by its id (`r.1.0:42`), so a reorder moves nodes instead of rebuilding
them and each row keeps its state. `repeat(items, tplFn)` keys by index;
`key=${x}` keys a single element. A key that would repeat gets `~2`, `~3`
appended and a `duplicate-key` warning.

## Events

A handler receives one object, `{type, value, …payload}`:

```js
const paint = () => render(html`
  <screen title="Notes" style="form">
    <tabs selected=${tab} @change=${(e) => { tab = e.key; paint(); }}>
      <tab key="new" title="New">
        <section>
          <field label="Title" value=${draft} @input=${(e) => { draft = e.value; paint(); }} @submit=${save}/>
        </section>
      </tab>
      <tab key="all" title="All"><section><row title="…"/></section></tab>
    </tabs>
  </screen>`);
```

Each event's payload fields are in the tables of §The vocabulary
(`pop {depth}`, `choose {id, feedback}`, `uploaded {name, response}`, …).
Handlers may be async. A handler that throws — or a rejected promise, or a
failing timer — is reported to the app as an uncaught error; the tile keeps
running.

### Controlled and uncontrolled props

Some props are the user's to change: a field's `value`, a toggle's, a
sheet's `open`, a disclosure's `open`. Bind one and your tile owns it
(**controlled**); leave it unbound and the app owns it (**uncontrolled** — a
`disclosure` without `open` opens and closes by itself). For a controlled
prop the app reports each change with the event in the table below; store
the value and re-render:

- **Typing never fights a render.** A text field is the app's while it has
  focus, and a render with the value the app just reported sends no patch —
  typing costs one event per keystroke and nothing back. Neither does a render
  you made just before the last key: that key stays.
- **Resets work.** A render with a *different* value is applied, focused
  field included (`draft = ''` after sending; a tile refusing a toggle).
- **Input methods are respected.** While the user composes text with an
  input method (a Japanese reading before its kanji are chosen, a Korean
  syllable being built), a `field` or `composer` reports nothing; the
  committed text arrives as one `@input`. A value you set meanwhile is
  applied when the composition ends, replacing what was being composed —
  so normalizing what you receive (full-width digits to ASCII, say) is
  safe.
- **A bound prop with no listener is read-only**: the user's change is
  undone by your next render.

<!-- generated:controlled (node hack/native-docs.mjs --write) -->
| Primitive | Event → controlled prop |
|---|---|
| `screen` | `search` {value}, `submit` {value} → `search`; `scope` {value} → `scope` |
| `section` | `toggle` {collapsed} → `collapsed` |
| `list` | `selecting` {value} → `selecting`; `select` {keys} → `selected` |
| `disclosure` | `toggle` {open} → `open` |
| `tabs` | `change` {key} → `selected` |
| `sheet` | `dismiss` → `open` = false |
| `split` | `close` → `detail` = false; `columns` {value} → `columns` |
| `pager` | `change` {key} → `selected` |
| `edits` | `decide` {decisions} → `decisions` |
| `toggle` | `change` {value} → `value` |
| `field` | `input` {value}, `change` {value}, `submit` {value} → `value`; `month` {value} → `month` |
| `tokenfield` | `input` {value} → `query` |
| `picker` | `change` {value} → `value`; `select` {values} → `values` |
| `steps` | `toggle` {open} → `open` |
| `thinking` | `toggle` {open} → `open` |
| `toolcard` | `toggle` {open} → `open` |
| `composer` | `input` {value}, `send` {value} → `value` |
| `stepper` | `change` {value} → `value` |
| `slider` | `change` {value} → `value` |
<!-- /generated:controlled -->

## `xbin.native` — the small app API

In the runtime document `window.xbin` gains `native`; the same object is
exported as `native` from `/vendor/xb-native.js`. None of it is a device
API — each member is app UI acting on data your tile hands it.

| Member | What |
|---|---|
| `xbin.native.caps` | what the app renders: `{v, renderer, app, prims: {name: rev}, features: […]}`. Previews and `bx` report the full vocabulary |
| `xbin.native.supports(name[, rev])` | `true` when the app has primitive `name` at revision `rev` (default 1) or newer, or has the feature flag `name` |
| `xbin.native.meta({title, icon, badge, live})` | the title, icon and badge the app shows for the tile in its navigator and switcher; only the given fields change, `null` clears one. `icon` is an icon name (§Icons; an unknown one shows nothing there), `badge` a count or a short word (the first 8 characters show). The app remembers the last one it saw, so the badge shows before the tile is opened again. `live` (D350): the live mark on the card's title bar and the tile's bar — `work` (work goes on for it), `agent` (a coding agent works on it), `needs` (it waits for the person) — beside the words that say so, never instead of them |
| `xbin.native.copy(text)` | the app copies `text` to the clipboard → a promise of `true` when copied |
| `xbin.native.share({text, url, file})` | the share sheet; `file` is a path of your tile — relative, or your own `/c/<self>/…` or `/api/<self>/…`, as for an image — that the app downloads with your frame token and shares under the name its `Content-Disposition` gives, else its last path segment (an app before D208 took only a relative path, and named the file after the reference) → a promise of `true` when shared, `false` when dismissed |
| `xbin.native.open(url)` | opens a page (`https:`) in the system browser — and, in an app with `supports('open.schemes')`, an `http:` page (a letter's links are what they are), a `mailto:` draft in Mail, a `tel:` number or a `sms:` message: the system's own app comes up, where the person sends or calls, or doesn't → a promise of whether it opened. Percent-encode the parts (`encodeURIComponent`). Anything else rejects at once (§Security rules); so does an app where the tile doesn't hold `cap:open-links` (ND11), a tile that isn't on screen, and a fourth one in a row that nobody tapped anything for (from your card: one for each tap) |
| `xbin.native.toast({text, action, undo, icon, tone, seconds})` | a small bar at the foot of the screen, over a tab bar, a composer or the keyboard; the next one takes its place. It goes by itself (4 s, 8 with a button, or `seconds`, 2–30), at a swipe, and when your screen does; longer with VoiceOver, which reads it out. `action` is its button's word. `undo`, a function, makes that button Undo — and a shake, three fingers and ⌘Z run it too, once whichever way, also after the bar has gone → a promise of `'action'`, `'gone'` or `'replaced'` |
| `xbin.native.undo(label, fn)` | the system's own undo, without a toast: a shake, three fingers and ⌘Z offer “Undo `label`” (“Archive”) and run `fn`, once. Returns a function that takes it back. The newest 20 wait; they go with your screen, and a reload forgets them. A field being edited undoes its typing first |
| `xbin.native.haptic(kind)` | a tap in the hand: `success`, `warning`, `error`, `light`, `medium`, `heavy`, `selection` — by the person's setting, only while your screen is open, ten a second at most. Nothing to wait for; an app without it does nothing |
| `xbin.native.choose({title, message, options, cancel})` | the system's sheet of actions: `options` `[{id, label, icon, role: 'destructive', disabled}]`, 12 at most (a longer list: a `picker` of the style `sheet`), and a way out, `cancel` (“Cancel”) → a promise of the chosen `id`, or `null`. A second while one is open answers `null` |
| `xbin.native.preview(files, index)` | your files in the app's viewer (PDFs, documents, pictures, film), at the one at `index`: a path of your tile, `{src, name, mime}`, or a list of up to 100 → a promise of `true` when they show |
| `xbin.native.contact({kind, multiple})` | the person picks from their contacts, in the system's own list: `kind` `email` (default) or `tel` → a promise of `[{name, value}]`, or `null` when nobody was picked. You get who was picked and nothing else |
| `xbin.native.scan()` | the camera, for one QR or bar code, on a screen with your tile's name → a promise of `{text, format}` (`qr`, `ean13`, `code128`, …) or `null`. A code of xbin's own (to add a device, a sign-in) is never handed to you |
| `xbin.native.addEvent({title, start, end, allDay, location, notes, url})` | the system's own sheet for a new calendar entry, filled in: the person changes it and adds it, or doesn't → a promise of `'saved'` or `'cancelled'`. `start` and `end` are a time (ISO, milliseconds, a `Date`) or a day (`'2026-12-25'`: all day, `end` the last one); an hour without an `end`. You never read a calendar |
| `xbin.native.state` | the JSON blob you last saved (`null` at first) |
| `xbin.native.saveState(obj)` | keep a small JSON blob (at most 64 KiB — larger throws) that the app hands back as `state` when it recreates the runtime: the open screen, the selected tab. Never secrets |
| `xbin.native.widgetSize` | the size class the app shows your widget at: `"small"` or `"wide"` (§Widgets; `"small"` where the app shows none) |
| `xbin.native.on('widgetsize', fn)` | `fn(size)` runs when the app shows your widget at another size class — re-render it there; returns a function that stops listening |
| `xbin.native.width` | the horizontal size class of the screen your view is drawn on: `"compact"` (a phone, an iPad's narrow Split View) or `"regular"` (an iPad); `null` when the app doesn't say (older apps, previews) — lay out for a phone's narrow bar with it (at most two items in a compact bar keeps its title) |
| `xbin.native.on('width', fn)` | `fn(width)` runs when the screen changes width class (Split View, a rotation) — re-render for it; returns a function that stops listening |
| `xbin.native.agent(msg)` | only for the tile the app shows as the person's workspace agent (`supports('agent')`, D233): asks the app's chrome to show an approval, a change set, a session or a panel **by id** — `{type: 'xbin:agent-open-request', id}`, … (§The workspace agent's nodes) → a promise of `true` when it was shown, `false` when there was nothing to show; rejects without the feature. It decides nothing |
| `xbin.native.on('agent', fn)` | `fn(msg)` runs when the app's chrome tells that tile something — `{type: 'xbin:agent-context', tile}` or `{…, screen}`: what the agent was opened about; returns a function that stops listening |
| `xbin.native.card` | the box the app shows your card in (§Cards): `{span, rows, cols, width, height}` — columns of the screen's grid, rows (or `"auto"`), the screen's columns, the content's size in points — and, from an app that says it, the reader's text size `textScale` (1 at the default) with the box the card grows to at it, `grownRows` and `grownHeight`; `null` where the app shows no kit cards (older apps, a screen) |
| `xbin.native.on('card', fn)` | `fn(box)` runs when the person resizes the card, the screen changes width or the reader changes their text size — lay out for it; a change of size class is a `widgetsize` too |
| `xbin.native.ready()` | say you show real data now (§Paint from the kept copy): the app swaps the copy of your tree it kept for what you rendered, by key — nothing that didn't change moves. Once; call it after your first real render |
| `xbin.native.cardState({state, text})` | the app draws your card in its own look: `loading` (its grey shapes), `error` or `empty` (one line, `text` or its words); `cardState(null)` shows your tree again. Only where the app shows kit cards |
| `xbin.native.store` | your tile's small store on the device (§The store): `get(key)`, `set(key, value)`, `delete(key)`, `keys(prefix)`, all async — what you keep between runs, never secrets |
| `xbin.native.on('changed', fn)` | `fn({keys})` runs when your backend says its data changed (§The changed signal) — reload what those keys name |
| `xbin.native.on('refresh', fn)` | `fn({reason})` runs when the card is to refresh: `pull` (the person pulled the screen) or `action` (an action's call came back, §Actions) |

`xbin.native` exists only in the runtime document (the app, and the
previews `bx` draws); your web page does not have it.

Each call from `toast` to `addEvent` is a feature of its own:
`xbin.native.supports('toast')` before you offer what needs it. In an app
without it the call rejects at once with a sentence that names it (`undo`,
which returns no promise, throws it). Those that open a screen reject unless
your tile's own screen is what the person looks at (not its card, not from
behind another tile or a sheet of the app's), while another of a tile's
screens is up, and after three in a row with nothing touched in your tile
between them. [Native patterns](/docs/native-patterns.md#what-the-app-does-when-you-ask)
shows them in use.

## Widgets

The app's mobile screens (§Mobile screens) show each tile as a card on a
column grid, under a title bar the app draws — the tile's name (its
`meta({title})`, else its title), its status, badge and sessions, the one
"working" or "needs you" mark — and a tap on that bar opens the tile. A
tile with a native UI can draw the card's body — a **widget** — with
`widget()`, the twin of `render()`: same templates, events and keys, its own
tree. It is a glance and a quick action (a count and a +1, a deploy's
progress and a Promote), not a second app: its buttons and tappable rows
take their taps, and the rest of the body takes none (only the bar
navigates). A tile without a widget gets the default card: the bar and its
status line, which opens the tile wherever it is tapped.

```js
import { html, render, widget, native } from '/vendor/xb-native.js';

let open = 3, failing = 1;
const fix = () => { failing = 0; paint(); };

function paint() {
  render(html`<screen title="Checks"><section>
    <row title="Open" detail=${open}/><row title="Failing" detail=${failing} tone=${failing ? 'danger' : 'ok'}/>
  </section></screen>`);
  const wide = native.widgetSize === 'wide';
  widget(html`
    <stack axis=${wide ? 'h' : 'v'} gap="s">
      <row title="Checks" icon="shield" badge=${failing ? `${failing} failing` : 'green'} tone=${failing ? 'danger' : 'ok'}/>
      <progress value=${(open - failing) / open} label=${`${open - failing} of ${open} passing`}/>
      ${failing ? html`<button role="primary" icon="refresh" @tap=${fix}>Re-run</button>` : ''}
    </stack>`);
}
native.on('widgetsize', paint);   // the user made the card wide or small
paint();
```

- **Sizes.** A card is `span` columns by `rows` rows of the grid
  (§Mobile screens; what your manifest proposes, adjusted by the person).
  `xbin.native.widgetSize` is `small` for a card one or two columns wide and
  `wide` for a wider one; `xbin.native.on('widgetsize', fn)` tells you when
  it changes. On a 390-point phone (4 columns of about 88 pt, 8-pt gaps,
  rows of 44 pt) a 2 × 3 card's widget box is about 167 × 104 pt (the card
  less the 28-pt title bar and an 8-pt inset), a 4 × 3 one 366 × 104. The
  body is drawn at that fixed size, clipped — no scrolling, no screen
  chrome — so keep it to a few lines. A reader's larger text size grows the
  rows with the text, so the same lines still fit.
- **Vocabulary.** A widget may use `stack`, `text`, `icon`, `badge`,
  `chart`, `progress`, `button` and `row`. Anything else is dropped from the
  widget with a `widget-tag` error (`bx lint --native` fails on it).
- **Events** work as on the screen — `@tap` on a `button` or a `row` runs
  your handler — and belong to the tree they were rendered in: a widget's
  button never runs a screen handler, nor the reverse.
- **Older apps.** An app that doesn't show widgets never receives the tree:
  `widget()` does nothing there and the card is the standard one (title,
  badge, status). `xbin.native.supports('widget')` says which you have —
  you need not branch on it.
- **Keep it cheap.** The app may run your runtime just for the card while
  the tile is closed, and stop it when the card scrolls away; it shows the
  last widget it received meanwhile — a kept copy, whose title bar carries
  the working mark while the runtime comes up behind it and "kept" while
  nothing does — and its controls wait for the runtime (a kit card's
  actions don't, §The control kit). Render the widget from state you
  already have, at once: a tile that has sent no widget a few seconds
  after its first render is taken to have none — its card is the standard
  one, and the app doesn't start the tile just for its card again for a
  day (opening the tile looks again).

**Cards (D350).** An app with the control kit shows the widget as a card of
its mobile screens: a box of the grid's columns and rows instead of two
size classes, the kit's vocabulary, actions that work without your
runtime — §The control kit. `widget()` is how a card draws, in both.

Check it without a phone: `bx native tree <tile> --widget [--size wide]`,
`bx preview --native <tile> --widget [--size wide]` (a picture of the card),
and `bx lint --native`, which renders the widget at both sizes.

## Mobile screens: the card and inner screens

The xbin app's screens are its own list (D348): **mobile screens**, which a
person builds on the web (a screen display mode beside Canvas and Tiled) or
in the app, each with an emoji. A tile on one is a card in a grid of
columns about 96 pt wide — 4 on a phone, more on wider screens — and 44 pt
rows. The tile says how it wants to show there with the manifest's
`"mobile"` key; `"native"` keeps its meaning.

```jsonc
// xbin.json
"mobile": {
  "screen": "./native/card.js",          // the card entry (optional)
  "card": { "span": 2, "rows": 3,         // the size it proposes: columns, rows
            "min": { "span": 2, "rows": 2 }, "max": { "span": 4, "rows": "auto" } },
  "screens": [ { "route": "orders", "title": "Orders", "icon": "list" } ],
  "files": [ "native/", "model/fmt.js" ]  // more files for the pack (§Packs)
}
```

- **`screen`** — a small module that draws the card. It runs in the tile's
  one runtime: xbind's runtime document passes it to `boot()` as
  `{screen: "./native/card.js"}`, and a runtime the app opened for a card
  imports it **first**, alone; the full entry is imported into the same
  document when the person opens the tile (`xbn.open()`), so the modules
  both use load once. A card entry is cheap to start: the agent template's
  full view is 115 files, its card can be one. Without `screen`, the card
  is what `widget()` draws (§Widgets), or the app's default card. A runtime
  an app opened for the whole tile, and every app before D348, imports the
  full entry exactly as before. A path like the native entry's
  (`.js`/`.mjs` inside the tile, safe segments), existing, not the backend's
  entry; editing it reloads views without restarting the backend.
- **`card`** — the size the tile proposes, and the range a person may set:
  `span` 1–12 columns, `rows` 1–8 or `"auto"` (a full-width card whose
  height follows its content, up to 8 rows). The person's choice is kept
  on their screen (`tiles[].mobile` in the layout,
  [protocol/workspace.md](/docs/protocol/workspace.md) §Mobile screens).
  It applies to a tile with no native code too (its default card's size).
- **`screens`** — the tile's **inner screens**: routes of its native view
  the app can open directly, as panels over the screen (a card's action, a
  long press, a notification). A route is the view's `location.hash`
  without `#` — the deep links of §How it runs (`orders`, `c=42`), so a
  view that reads its hash at start and on `hashchange` has inner screens
  already. `title` 1–64 characters; `icon` an icon token name (§Icons);
  at most 32, routes unique.
- **`files`** — more files for the tile's pack, for what the entries load
  by a computed `import()` (§Packs). A path ending in `/` lists that
  directory's files (never `node_modules`, never hidden names; 512 entries
  for all of them together). At most 64.

**How the app draws them** (D348). Cards are placed in order as CSS
Grid's sparse auto-placement places them (`grid-auto-flow: row`: each at
the first place at or after the previous card's row where it fits, so a
short card may sit beside a tall one and nothing is reordered), with 8-pt
margins and gaps; the web's editor draws the same grid. A card the person
hasn't sized gets the size its tile proposes, else 2 × 3 when the tile draws
its own card and 2 × 2 for the default card (its title bar and status
line); a span wider than the screen's columns takes its width. A tile's
inner screens are offered in its long press and in the app's ⋯ on its panel
(not where the view's first screen has a ⋯ of its own, which takes the
app's Reload and the rest: that one gives the ways to the tile's screens
itself), and open as a panel at their route —
`xbin://<workspace>/c/<tile>#<route>` does the same. A runtime the app starts for a card boots the card entry; opening the
tile imports the full entry into that same runtime. The app keeps what each
card and each opened route last showed and draws it at once next time,
marked as a kept copy, while the runtime starts underneath — a still
picture of what was in front (a `split`'s front column, or both columns
side by side at a regular width; a `nav`'s top screen), with no navigation
of its own: nothing is pushed or presented until the live view takes over;
a kept kit card still runs its actions (§Actions). A screen's Edit mode offers **Edit on
the web**: the web's editor of that screen, `/xbin/mobile#<screen>`, opened
signed in.

A part that can't be used is left out — the rest stands — and said in
`/api/xbin/components`' `mobile.problem` and by `bx lint --native`. The key
is never a manifest error: the tile loads as before. `screens` and
`files` need a runtime: the native entry's, or the card entry's alone.

**A card without a native view** (D350's second round). A tile whose UI is
its web page gives itself a card with `"mobile": {"screen": "./card.js"}`
and no `native.js`: its runtime document boots the card entry alone, and
`/api/xbin/components` lists the card entry (`mobile.screen`) but no
`native` — so opening the tile, from its card's title bar, an `open`
action or one of its `screens`, opens its web page (at that fragment:
`screens` routes are the page's own `#tab`s then). A new tile from the
starter template is one. An xbind before this leaves the card entry out
(`mobile.problem`: it needs a native entry) and shows the default card; an app before this sees no `native` and never boots a
runtime for the tile: its default card too.

What the card entry draws with — the kit's primitives, its box
(`xbin.native.card`), its state, the actions the app runs without the
runtime — is §The control kit. It draws with `widget()`.

### The grid and the card

One description of a mobile screen's grid serves every drawer of it — the
web editor (`/xbin/mobile`, the shell's Mobile screens), the preview's
`&card=` (§Checking it) and the app: `/vendor/xb/card-grid.js`. All
sizes are points.

| | |
|---|---|
| Columns | `cols = max(4, floor(width / 96))`, rounded down to an even number, at most 12 — 4 on a 390 pt phone, 6 on a 744 pt iPad mini, 8 on an 820 pt iPad, 12 in landscape. Each column is `(width − 2·8 − (cols − 1)·8) / cols` wide: 87.5 pt on a phone, 93.5 on an iPad |
| Rows | 44 pt; a card is 1–8 rows, or `"auto"`. A larger text size grows every card by whole rows (its height times the text scale, rounded up past a point's slack — a 2 × 3 card's 148 points at xxxLarge are 200.2, 4 rows: `grownRows` of §Cards), past 8 when the text asks — the cards keep their order and the grid flows them anew |
| Gaps, margins | 8 pt between columns and rows; 8 pt at the screen's edges |
| A card's box | `span·col + (span − 1)·8` wide, `rows·44 + (rows − 1)·8` tall; a span wider than the screen is its width. A 2 × 3 card on a phone is 183 × 148 |
| `"auto"` | the whole width, and the rows its content needs (title bar, inset and content), up to 8 (grown with the text at a large size). The box the tile is told is that bound (8 rows); the app and the editor measure what the card draws and size the card to it in whole rows, so it ends within a row of its content (no band the size of its bound) |
| Flow | in order, never reordered: each card goes to the first place at or after the card before it — along that row, then the next row from its left — where its span and rows are free. A hole a card can't fill stays a hole |

**The card** is drawn by the app (and the editor), never by the tile:

- a **title bar**, 28 pt: the tile's name (its manifest's title, else the
  last segment of its path) in 13 pt semibold, one line, then its marks —
  a decision waiting for the person (the needs-you key and the warning
  rule, D313), the status glyph of a `warn` or `error` status — and a
  trailing chevron; while its backend builds or starts, the moving line on
  the bar's top edge (`.bx-working`). The bar is the card's `panel-2`
  colour over a 1 pt border; tapping it opens the tile.
- the **body** under it: the tile's card (its card entry, else its
  `widget()`), inset 8 pt, clipped, on the card's surface (`panel`); its
  controls take taps, empty space does nothing.
- the **default card**, for a tile without native code — and one whose
  native code draws no card a few seconds after its first tree, or fails
  to load: the title bar over one line, the tile's status message (its
  glyph and colour for `warn` and `error`), else "Building…" or
  "Starting…", else (the editor's words) what a tap does, "Opens its web
  page." — in the app "Opens the tile." for a tile that opens as its
  native view, which a tap opens. Its default size is 2 × 2; a tile with
  native code starts at 2 × 3, and a tile's `card` proposal wins over both.
- in the app, a card whose tile is **switched off** in the workspace
  (`disabled` or `hidden`, D351) stays where it was placed, as a static
  card: its name, and the web editor's words, "Switched off (disabled): an
  admin enables it again in the admin console. …". It loads nothing and
  opens nothing; the app lists the tile nowhere else, and its pickers don't
  offer it. A tile **no longer in the workspace** (deleted, or not shared
  with the person) says "No longer in this workspace, or not shared with
  you." — or, where the person may see the tile's deleted record (`GET
  /api/xbin/tiles/deleted`: a workspace admin, a manager recorded when it
  was deleted, a person whose own data it holds), as the web editor says
  it: "No longer in this workspace: deleted on Wed 23 Dec 2026; it can be
  restored until Wed 30 Dec 2026." (no restore date while its wipe runs).
  Either card comes back as it was when its tile does.
- corners 2 pt (Base Two), a 1 pt border; no icon plate, no path, no
  "native" chip.

## Packs

The app keeps a native tile's code on the device, by **content hash**, and
fetches only what changed — so a tile opens from what the phone already
holds, on any network (D349). xbind computes the tile's **pack**: the files
its runtime document loads, unchanged and unbundled (there is no build
step), each named by the SHA-256 of its bytes.

- **What is in it.** The native entry, the card entry, every file they
  import inside the tile — static `import`, `export … from`, and `import()`
  of a string literal or of a conditional whose branches are all literals
  (`import(ws ? './ws.js' : './main.js')`) — followed transitively; the
  files `mobile.files` names; and every `/vendor/` module they and the
  document import (`/vendor/xb-native.js`, `/vendor/xbin-client.js` and
  theirs), with bare specifiers resolved through the workspace's import map
  as the document resolves them. An `import()` of anything else (a
  variable, a concatenation) is not followed: the pack lists it under
  `unfollowed` with its file and line — name its targets in `mobile.files`.
  A file of another tile, a URL of another origin, a link out of the tile or
  a bare specifier the map doesn't name is never in a pack.
- **Limits.** 512 tile files, 8 MiB together, 2 MiB a file. A file past one
  is listed under `skipped` with why and loads the way it always has, by its
  URL — nothing breaks; it just isn't kept. `/vendor/` modules don't count.
- **Never a walk.** A pack is computed when it is asked for — by the
  runtime document, `?native=pack` or `/native/packs` — from the files the
  entries reach and the `files` list only; never at boot, upgrade or save.
  It is kept in memory per tile, deployment and code, and a save in the tile
  (the watcher's save path, which opens nothing) makes the next request
  compute it again.
- **A single `native.js`** is a one-file pack. Nothing changes for it.

**The routes** ([protocol/core.md](/docs/protocol/core.md),
[protocol/workspace.md](/docs/protocol/workspace.md)):

```text
GET /c/<tile>/?native=1                → the runtime document; header X-XBin-Native-Pack: <pack>
GET /c/<tile>/?native=pack             → the manifest (below), ETag "<pack>"; If-None-Match → 304
GET /c/<tile>/<path>?h=<sha256>        → the file, immutable, if its bytes hash to h; else 409 {pack: "changed"}
GET /vendor/<name>?h=<sha256>          → likewise for a /vendor/ module
GET /api/xbin/native/packs?tiles=a,b   → {packs: {a: <pack>, b: <pack>}, errors: {…}} — a screen in one request
```

A deployment's are its own: `/c/<tile>+<name>/?native=pack` (gated as that
deployment's documents), `<tile>+<name>` in `tiles=`. A person's partition
shares its tile's code: one pack for every partition. Every route is gated
exactly as the runtime document: whoever can't open the tile natively gets
the same refusal.

```jsonc
// GET /c/apps/shop/?native=pack
{ "v": 1, "pack": "9f2c…",                 // SHA-256 of this JSON with "pack": "" — the ETag
  "entry": "native.js", "screen": "native/card.js",
  "files":  { "native.js": { "h": "3b1e…", "size": 2210, "type": "text/javascript; charset=utf-8" },
              "native/card.js": { … }, "model.js": { … }, "data/prices.json": { … } },
  "vendor": { "/vendor/xb-native.js": { "h": "…", "size": 9100, "type": "text/javascript; charset=utf-8" }, … },
  "size": 48211,                            // the tile files' bytes
  "card": { "span": 2, "rows": 3 }, "screens": [ { "route": "orders", "title": "Orders" } ],
  "skipped":    [ { "path": "data/big.json", "why": "over 2 MiB" } ],
  "unfollowed": [ { "in": "native.js", "line": 38 } ] }
```

Hashes are lowercase hex SHA-256 throughout. The same files under the same
names, the same entries and card give the same pack hash, whatever order
they were found in; any change gives another.

**What an app does with it** (the contract the app builds on):

1. It learns the current pack: the runtime document's `X-XBin-Native-Pack`
   on open (no extra request), or `GET /api/xbin/native/packs` for a whole
   screen before its runtimes start.
2. It holds manifests and files by hash (its own store, per workspace). If
   it holds the manifest of the current pack, every module request of the
   runtime document is answered from the device; the runtime document
   itself is always fetched (it is small, `no-store`, and carries a fresh
   frame token).
3. Otherwise it fetches the manifest, then only the files it lacks, by
   hash, a few at a time, and checks each file's SHA-256 before keeping it.
4. A `409 {"pack": "changed"}` means the file changed since that manifest:
   fetch the manifest again. A by-hash answer is always the bytes of that
   hash — never other bytes under it — so nothing stale is ever kept.
5. A module the manifest doesn't list (a computed `import()`, a skipped
   file) loads as today, by its URL; tile files answer with a content ETag
   (revalidate with `If-None-Match`).
6. A `reload` event for the tile (a save) means "ask the pack hash again":
   an unchanged hash costs nothing more.

Under `--tile-assets=tokens` the document's module URLs go through the
asset-token plane (`/c/~<token>/<tile>/<path>`), which takes `?h=` too; the
manifest lists tile-relative paths, which the app maps from either URL.

**Native-only files.** Saving the native entry, or the card entry, reloads
native views without restarting the tile's backend (no backend reads them;
§Live reload in [elements.md](/docs/elements.md) has the one exception).
Every other file — the modules the entries import, `mobile.files` —
restarts the backend as any edit always has: a backend may read those, and
nothing proves it doesn't.

## The changed signal

A card that polls drains a phone; one that never refreshes is wrong. A
tile's backend says when its data changed, and the app refreshes only then
(D349):

```go
// after a write that changes what the tile shows
if err := store.SaveOrder(o); err == nil {
	_ = xbin.TileChanged(r.Context(), "orders", "order/"+o.ID)
}

// and answer reads under an ETag: an unchanged answer costs a 304
func orders(w http.ResponseWriter, r *http.Request) {
	xbin.JSONETag(w, r, store.Orders())
}
```

- **`POST /api/xbin/tile-changed {keys?}`** ([protocol/tiles.md](/docs/protocol/tiles.md))
  — the tile's own credential only: its backend, frame or terminal (a
  system component's backend). `keys` say what changed, in the tile's own
  words (at most 32, each up to 128 characters); none means anything may
  have. xbind sends at most one event a second per tile and merges the
  rest, so call it on every write.
- **The event**: `{"type":"tile-changed","component":"apps/shop",
  "data":{"keys":["orders"]}}` on `/ws/events`, to the people who can read
  the tile and the tile's own frames and runtimes — never another tile's.
  From a person's partition it carries `partition` and reaches that person
  alone; from a non-primary deployment it names `deployment` and reaches
  who may open it.
- **ETags** pass through xbind's proxy both ways (`ETag`, `If-None-Match`,
  `304`). `xbin.JSONETag` answers JSON under a strong ETag of its bytes, with
  `Cache-Control: private, no-cache`.
- **What an app does**: a live runtime hears the event (and refreshes as it
  sees fit); a card the app shows from its cache is marked stale and
  refreshed when visible, revalidating with `If-None-Match`, and the screen
  changes only where a refreshed tree differs. A tile that never calls it
  keeps working as now.
- **In a tile's native code** (the control kit, D350):
  `xbin.native.on('changed', ({keys}) => …)` hears the event for the
  running tile — from the app, which follows the workspace's events, or,
  where the app doesn't deliver it, from the document's own event stream;
  `cachedApi(path)` from `/vendor/bx-kit.js` keeps `{etag, body}` per path
  in the per-tile store `xbin.native.store`, sends `If-None-Match` with the
  kept ETag, and on a `304` answers the kept body marked `unchanged: true`
  (§The control kit → Paint from the kept copy).

## The control kit

The app's mobile screens show each tile as a **card** in a grid (§Mobile
screens). The control kit (D350) is what a card is drawn with: the
widget's primitives, the kit's own — `grid`, `group`, `stat`, `kv`,
`meter`, `time`, `avatar`, `stepper`, `slider`, `skeleton` (§The
vocabulary → The control kit) — and the controls that work in place, each
able to carry an **action** the app runs itself. A card is a glance and a
quick act: a few numbers, a state, two or three controls. Everything else
is the tile's screen, or one of its inner screens a card opens.

```js
// card.js — the card entry ("mobile": {"screen": "./card.js"}); native.js imports it
import { html, widget, native } from '/vendor/xb-native.js';
import { cachedApi, peekCached } from '/vendor/bx-kit.js';

let s = null;
async function load() {
  s = (await cachedApi('/stats')).data;   // If-None-Match with the kept ETag: a 304 costs nothing
  paint();
  native.ready();                          // real data: the app swaps its kept copy for this, by key
}
function paint() {
  if (!s) { widget(html`<grid columns="2"><skeleton kind="stat"/><skeleton kind="chart"/></grid>`); return; }
  const wide = (native.card?.span ?? 2) >= 4;
  widget(html`<stack gap="s">
    <grid columns=${wide ? 2 : 1} gap="m">
      <stat label="Open" value=${s.open} delta=${s.delta} trend="up" deltaTone="warn" action=${{ open: 'orders' }}/>
      ${wide ? html`<meter label="Quota" kind="ring" value=${s.used} max=${s.quota}/>` : ''}
    </grid>
    <stack axis="h" gap="s">
      <button style="filled" size="s" icon="plus" action=${{ call: { path: '/orders', then: 'refresh' } }}>New</button>
      <stepper label="Batch" value=${s.batch} min=${1} max=${50} action=${{ call: { method: 'PUT', path: '/batch' } }}/>
    </stack>
  </stack>`);
}
native.on('card', paint);       // the person made the card bigger or smaller
native.on('changed', load);     // the backend said something changed (TileChanged)
native.on('refresh', load);     // the screen was pulled, or an action asked for it
const kept = await peekCached('/stats');   // paint from the kept copy at once
if (kept) s = kept.data;
paint();
load();
```

### Cards

- **The box.** `xbin.native.card` is `{span, rows, cols, width, height}`:
  the columns of the screen's grid the card spans (4 on a phone, up to 12
  on an iPad), its rows (1–8, or `"auto"`: the whole width, as tall as its
  content up to 8 rows), the screen's columns, and the size of the content
  in points — inside the card's 8-point inset, under the 28-point title bar
  the app draws with the tile's name and marks (§Mobile screens). A 2 × 3
  card on a phone is 167 × 104; a 4 × 5 one 358 × 208. `on('card')` hears a
  new box; `widgetSize` keeps answering `small` (a span of 2 or less) or
  `wide`. Lay out for the box — fewer things on a small card, not smaller
  ones. The card is clipped, never scrolled.
- **Larger text grows the card by whole rows**, as the reader's text size
  grows its contents; `width` and `height` stay the box the person chose.
  An app that says the reader's text size adds it to the box: `textScale`
  (1 at the default size, 1.35 at the largest before the accessibility
  sizes) and the box the card grows to at it — `grownRows`, and
  `grownHeight`, its content's points. Lay out in `grownHeight` with each
  line `textScale` times its default height, and show fewer things rather
  than clipping them — every card xbin ships does, the starter's
  `card.js` in a few lines; no `textScale` means the default size. `on('card')` hears a new size.
- **The vocabulary** of a card is `vocab.json` `card.prims`: `stack`,
  `text`, `icon`, `badge`, `chart`, `progress`, `button`, `row` (the
  widget's), the kit's, and `toggle`, `picker`, `field`, `menu`, `divider`,
  `spacer`, `notice`, `image`, `empty`, `markdown`. Anything else is
  dropped with a `widget-tag` error (`bx lint --native` fails on it).
- **Taps.** A card's controls take taps; empty space does nothing (the
  title bar opens the tile). A control's `@tap` or `@change` runs in your
  runtime while it is live; its `action` runs without it (§Actions).
- **Its state.** `xbin.native.cardState({state: 'loading' | 'error' |
  'empty', text})` has the app draw the card in its own look over your
  tree — `loading` its grey shapes, never a spinner; `cardState(null)`
  shows the tree again. `meta({live})` puts the live mark on the title bar.
- **Where it runs.** A tile's card is its `"mobile"` `screen` entry, booted
  alone for a card (§Mobile screens); have `native.js` import it, so a
  runtime opened for the whole tile draws the card too. Without a card
  entry, the card is what `widget()` draws. The app may stop the runtime
  when the card scrolls away and draw the last tree it received meanwhile
  — a **kept copy**, whose actions still work.

### Actions

`action` on a `button`, `row`, `stat` or a `kv` row runs on a tap; on a
`toggle`, `picker`, `stepper` or `slider` it runs on a change, as a call
carrying the new value. The app runs it itself, from the live card or a
kept copy:

| Action | What the app does |
|---|---|
| `{open: "orders/42"}` | opens the tile at that inner screen: its view started with `location.hash = "#orders/42"` (the deep links of §How it runs; `"mobile"` `screens` lists the ones a person can open from the card's menu too) |
| `{web: "reports/q3.html"}` | opens the tile's web page at that path of the tile (`""`: its page) |
| `{copy: "v2.14.0"}` | copies the text |
| `{share: {text, url, file}}` | the share sheet; `file` a path of the tile, downloaded with its credential |
| `{call: {method, path, body, confirm, then}}` | a request to the tile's **own API**: `POST` (the default), `PUT`, `PATCH` or `DELETE` to `path` — relative to `/api/<self>/` (`count`, `/count`) or `/api/<self>/…` itself — with `body` as JSON; a control's new value goes in the body as `value` (`{value: 22}`, or merged into an object body). `confirm {title, message, label, destructive}` asks first; `then: "refresh"` refreshes the card after a 2xx |
| `{link: "https://github.com/…"}` | opens that **https** page outside the workspace, in the system browser — from the live card and from a kept copy. The control shows the external glyph and names the host it goes to ("opens github.com outside the app"). Needs the feature `action.link` (`xbin.native.supports('action.link')`; branch on it — the scm-github card opens its own pull request screen without it) and the grant `cap:open-links`, as `xbin.native.open` does. With `supports('open.schemes')` also `mailto:`, `tel:` and `sms:`: the control says “opens Mail”, “calls +48…” |

- **Exactly one kind** per action. The runtime checks each as it renders,
  and drops a broken one with a `bad-action` diagnostic: an unknown kind,
  two kinds, a control's action that isn't a call, a call to anything but
  your own API, a link that isn't one the app opens.
- **A link** is `https://` and a host — or, with `open.schemes`, an address
  of Mail's, the phone's or Messages' by the rules of §Security rules:
  never another scheme
  (`javascript:`, `data:`, `file:`, `http:`, an app's own scheme), never a
  scheme-relative or relative URL, never a user or password before the
  host, no spaces, backslashes, control or format characters (a
  right-to-left override can't disguise where it goes), a host of ASCII
  letters, digits and hyphens (punycode for others) or a bracketed IPv6
  address, at most 2048 characters. The app opens it in the system browser
  — never a web view of its own, never with your tile's credential or the
  person's session — and only when your tile holds `cap:open-links`.
- **Your own API, your own credential.** The app sends a call with your
  tile's frame token, as your page would — **never** to another tile,
  never to xbind's `/api/xbin/…` (so never to a route that decides: those
  refuse a tile's credential anyway, D233), never off the workspace. A
  backend sees an ordinary request from its tile; `xbin.Caller(r).User` is
  the person who tapped.
- **A JS handler wins while the runtime is live.** A node with both
  `@tap` (or `@change`) and an `action` runs your handler while your
  runtime runs, and the action when the card is a kept copy — keep the two
  doing the same thing.
- **What came back.** A live runtime that listens hears `@done {status,
  ok, body}` (a `kv`'s with `index`) when a call returns. A failed call
  shows on the control; on a kept copy a control whose call failed goes
  back to its value. `then: "refresh"` reaches a live runtime as
  `on('refresh')` (`reason: 'action'`); a kept copy is refreshed by the app.
- **Nothing is queued.** Offline, a call's control is disabled.

### Paint from the kept copy

The app keeps the last tree each card and inner screen showed, and draws it
at once when it comes back — on launch, on a screen, on a bad network —
while the tile's runtime starts behind it. Two calls make that seamless:

- **`xbin.native.ready()`** says you show real data now. Until then the
  app applies your renders off screen; at `ready()` it swaps its kept copy
  for your tree, matched by key — what didn't change keeps its views, and
  an unchanged card changes nothing on screen. Call it once, after the
  first render that shows what your backend said (a kept answer from the
  store is real data too). A tile that never calls it is shown at its
  first tree, as before — matched by key the same way. The app keeps a
  ready-saying tile's card only from its `ready()` on (what it renders
  before is never kept over a good copy), and a tile that drew its card and
  doesn't say `ready()` within 20 seconds is shown all the same and no
  longer waited for.
- While the app brings a kept card up to date this way, the card's title
  bar carries the one working mark (and says "refreshing" to VoiceOver);
  nothing else on the card moves until the new tree is in. A card no
  runtime is refreshing (the app's room for runtimes is taken, the
  workspace can't be reached) says "kept" there instead.
- **`cachedApi(path)`** (`/vendor/bx-kit.js`) is `selfApi` through your
  store: it keeps `{etag, body}` per path, sends `If-None-Match` with the
  kept ETag, and answers `{data, etag, unchanged}` — `unchanged: true` on a
  304 or a body equal to the kept one. **`peekCached(path)`** answers the
  kept copy alone, `{data, etag}` or `null`, with no request: paint from it
  first. Answer reads with `xbin.JSONETag` in the backend (§The changed
  signal) and an unchanged answer is a 304.

### The store

`xbin.native.store` keeps small JSON values on the device for your tile,
between runs of its runtime — the answers `cachedApi` keeps, a draft, a
choice:

```js
const { store } = xbin.native;
await store.set('draft', { title: 'Q3 report', body: '…' });
const d = await store.get('draft');          // the value, or null
const keys = await store.keys('api:');       // the keys with that prefix, sorted
await store.delete('draft');                 // whether it was there
```

- A key is a string of 1–200 characters (no control characters); a value
  is JSON, at most 1 MiB; a tile's keys and values at most **5 MiB**. A
  broken rule rejects with an `Error` whose message starts with its code:
  `bad-key:`, `bad-value:`, `too-big:`, `full:`. Past **50 MiB** for the
  whole workspace, the app drops the least recently used other tiles'
  stores. Fixed numbers: the app asks nothing about free space.
- **Never secrets**: it is plain data on the phone (as `saveState` is).
  The app clears a tile's store when the person loses access to the tile,
  on a partition change, when the workspace is removed and at sign-out.
- An app that keeps no store (one before D350, a preview without one)
  gives you a store in memory that lives as long as the runtime: your code
  runs the same, nothing is kept.

### Older apps

The checks against the app's revisions stay authoritative (§Fallback):

- **Soft props** (D350's second round) need no branch: `row`'s
  `titleLines`, `subtitleLines`, `detailAt`, `detailFormat`, `titleAt`,
  `titleFormat` and `hour12` (rev 3), `stat`'s `valueTone` (rev 2),
  `time`'s `hour12` (rev 2), `button`'s `labelAt`, `labelFormat` and
  `hour12` (rev 4), its `gauge` and `spoken` (rev 5), a `tip` (`field` and
  `section` rev 2, `toggle` and `picker` rev 3), `field`'s `inline` (rev 2),
  `row`'s `level` and `open` (rev 4), `meter`'s `marks` (rev 2). An app
  below that revision gets your tree without them
  — no line limit, no tone on the value, no info button, a flat list — and a moment it can't format
  arrives as words the runtime wrote when it rendered: the row's
  `detailAt` in its `detail` (yours wins when you set one), the `{time}`
  of a title or a label filled in. That app draws the card it always
  drew; nothing is `unsupported`. Only a kept copy's relative words
  ("10 min ago") stop moving there.
- **`agenda`** is a primitive: an app without it is `unsupported` (an app
  with cards says "update the app" over its kept copy). Branch on
  `xbin.native.supports('agenda')` and keep the lines you drew before —
  `examples/calendar/card.js` keeps its `kv` path.
- **A `link` action** needs `action.link`, and `open.schemes` too for a
  `mailto:`, `tel:` or `sms:` one; without it the action is `unsupported`
  — branch on `supports('action.link')`, `supports('open.schemes')`.

- **An app before the kit** shows widgets but no kit cards. A card that
  uses a kit primitive, an `action`, a button's `style` or `size` there is
  reported `unsupported` for the widget, and that app shows its standard
  card for the tile — never half of yours; your screen is not touched.
  Branch on `xbin.native.supports('cards')` for a card that works there
  too — `examples/counter-go/card.js` draws the card
  it always had.
- **An app with an older kit** (a later prop it doesn't know) keeps showing
  its kept copy of the card and says over it "Update the xbin app to show
  this tile's newest card".
- `chart` `kind="donut"` and `"stackedBar"` need the feature flags
  `chart.donut` and `chart.stackedBar`; branch on them as for `chart.area`.

## Build a card

A walk-through on the **starter** template's card (`builtin-templates/
starter/card.js`, in every copy of it: `bx template new starter as
apps/mine`), from its smallest correct form to a card worth a place on
someone's phone. The cards the tiles xbin ships draw are the worked
examples: `examples/counter-go/card.js` (a number and the controls that
change it), `examples/calendar/card.js` (what comes next, and one tap to
book a slot), `examples/email/card.js` (the newest letters, and another tile's
data read by the backend), the agent template's `native/card.js` (what waits for you, what
runs, New chat) and the coding-sandbox, scm-github and messaging-bridge
templates' cards.

**1. The smallest correct card.** Two files: the manifest names the card
entry, and the card draws with `widget()` (a tile whose UI is its web page
needs no native view; one that has one imports the card from it):

```jsonc
// xbin.json
"mobile": { "screen": "./card.js",
            "card": { "span": 2, "rows": 3, "min": { "span": 2, "rows": 2 }, "max": { "span": 4, "rows": 6 } } }
```

```js
// card.js
import { html, widget, native } from '/vendor/xb-native.js';

function paint() {
  if (!native.supports('cards')) return;      // an older app: its standard card, never half of yours
  const box = native.card ?? { span: 2, rows: 3 };
  widget(html`<stack gap="s">
    <text style="subheadline" tone="muted" lines=${box.span <= 2 ? 3 : 2}>A blank tile.</text>
    <button style="bordered" size="s" icon="external" action=${{ web: '' }}>Open the page</button>
  </stack>`);
}
native.on('card', paint);                      // the person resized it
paint();
native.ready();                                // what it shows is real: the app swaps its kept copy for this
```

```js
// native.js — only with a native view: `import './card.js';` beside what it draws
```

The card entry runs alone when the app wants only the card (cheap: one
file), and inside the full runtime when the tile is open; without a
`native.js` (a new starter's) it is all the runtime runs, and the app opens
the tile's page. Look at it: `bx preview --native apps/mine --card 2x3 --out
/tmp/card.png`.

**2. What to show.** The one or two things a person would open the tile
for, in words and numbers — what waits for them, what runs, what comes
next, whether it is healthy — and the one act they would open it to do.
Not the tile's name (the app's title bar says it) and not a menu of
everything. Say states in words; a tone only goes beside them.

**3. Sizes.** `"card"` proposes a size (`span` columns of the screen's
grid, `rows` of 44 pt, or `"auto"`) and the range a person may set; lay
out for the box you are told, `native.card` (`{span, rows, cols, width,
height}`, `height` the content's points; at a large text size also
`textScale` and `grownHeight`, §Cards). A card is clipped, never
scrolled: decide what fits. Rows of about 44 pt (one line) and 62 pt (two)
— the same in the app and the preview, held level by
`native/spec/card-heights.json` — and a 44 pt line of `stat`s are a good
budget; `titleLines`/`subtitleLines` hold a row to that; on two columns show the
counts and the top item; on four the items as rows and a row of small
buttons; `auto` grows to what it draws, up to 8 rows. A row's text wraps
unless you limit its lines (a title held to one has two at the accessibility
text sizes); a long identifier wraps inside only when it is wider than its
line. `bx lint --native` draws the card
at its proposed, min and max sizes and says which one clips.

**4. Data.** One small read of your backend, cheap to answer and to keep:

```go
// the backend: one route for the card, under an ETag of its bytes
mux.HandleFunc("GET /card", func(w http.ResponseWriter, r *http.Request) {
	xbin.JSONETag(w, r, cardFor(xbin.Caller(r).User)) // an unchanged answer is a 304
})
// …and after every write that changes what it shows
_ = xbin.TileChanged(r.Context(), "card")
```

```js
// card.js
import { cachedApi, peekCached } from '/vendor/bx-kit.js';
let data = null;
async function load() {
  try { data = (await cachedApi('/card')).data; native.cardState(null); }
  catch (e) { if (!data) native.cardState({ state: 'error', text: String(e.message ?? e) }); }
  paint();
  if (data) native.ready();                   // once, after the first paint of real data
}
native.on('changed', load);                    // the backend said so (TileChanged)
native.on('refresh', load);                    // a pull, or an action's then: 'refresh'
const kept = await peekCached('/card');        // what this phone kept from last time: paint it at once
if (kept) data = kept.data; else native.cardState({ state: 'loading' });
paint();
load();
```

Never a timer: the app refreshes a card when its backend says it changed,
and a 304 costs nothing. `cardState` draws the app's own look — `loading`
its grey shapes, `error` and `empty` one line — over your tree; use
`empty` only when there is nothing to act on either. A per-person tile
answers per person (`xbin.Caller(r).User`; a partitioned one already
answers from the person's partition). A card that `native.js` imports
shouldn't hold the module up at its top level (`await peekCached` above
is fine in a card entry booted alone; inside a bigger view, start it from
a function instead — the agent template's card does).

**5. Actions.** A tap on a card should do something without opening the
tile, and work from the app's kept copy while your code isn't running —
so put it in `action`, which the app runs itself (§Actions): `{open:
'orders/42'}` an inner screen (your native view reads `location.hash` at
start and on `hashchange`; list the ones a person may open from the card's
menu in `"mobile"` `screens`), `{web: 'reports/q3.html'}` your page,
`{call: {path: '/hold', then: 'refresh'}}` a write to your own API with
your tile's credential (`confirm` it when it destroys something; a body
fixed at render time is replayed from a kept copy, so let the backend pick
times and ids). An action reaches nothing but your own tile.

**6. Check it.** `bx native tree <tile> --card 4x3` (the tree), `bx preview
--native <tile> --card 4xauto --dark --out …` (a picture; `--width 820` an
iPad), `bx lint --native <tile>` (every size it declares, every action as
the app checks it, the card entry in the pack). On the web, a mobile
screen in the shell's Mobile screens (or `/xbin/mobile`) draws the card
live, with your access, at the size you give it — drag its corner to see
each box. A fixture (`native/fixtures`' format: `"card": "2x3"`, a kept
`"store"`, a `changed` step) pins what it draws for `node
native/tools/fixture.mjs` and the app's own renderer.

## The vocabulary

Props are JSON values. In the tables a bare `name` is a string; `bool` and
`number` say so; `a·b·c` is one of those strings; *italic* names a token
set (§Tokens); `[{…}]` is an array of objects with those fields and `{…}`
one object. **Children** says what may appear inside (*any* is any
primitive; *text → `label`* means the element's text content becomes that
prop). How the pieces go together (an inbox's
rows, a letter, files, undo, a chat) is [native-patterns.md](/docs/native-patterns.md).
Every primitive has a revision (1 unless shown); an app lists the
revisions it renders in `caps`. A **soft** prop (D350's second round —
`row`'s line limits, moments and tree (`level`, `open`), `stat` `valueTone`, `time` and `button`
`hour12`, `button` `labelAt`, `gauge` and `spoken`, `meter` `marks`, a `tip`, a field's `inline`, an `image`'s `w`, `h` and `low`, a message file's `w` and `h`, `highlights`) is one an older app does without: the
runtime leaves it out of that app's tree (§Older apps) instead of falling
back. The machine-readable vocabulary is
`/vendor/xb/vocab.js`. A prop of the wrong type, a raw colour or size where a
token belongs, an unknown prop or event: the runtime drops it and reports a
diagnostic (§Checking it) — the render goes on.

### Structure and navigation

- **One screen, or a stack of them.** A tile renders a `screen`, or a `nav`
  whose screens form a stack: the first is the root, each further one is
  pushed on top. Back hides the top screen at once and fires `@pop` with
  `depth`, the number of screens left — drop the pushed screen from your
  state and re-render.
- **`screen style`**: `list` and `form` screens hold `section`s (plus one
  `toolbar`); `scroll` holds anything. `refreshable` with `@refresh` is
  pull-to-refresh, a `search` prop (even `""`) shows a search field, and
  `@appear` fires each time the screen comes on screen. A title that switches
  what the screen shows (rev 3): listen to `@title` and the title is a button with
  a chevron; open your list on it (`supports('screen', 3)`, else a bar button).
- **`row`** in a tree: `level` steps it in (0 to 8), `open` draws a caret and says
  "expanded" or "collapsed" to VoiceOver; draw the rows under it while it is open,
  and turn it on `@tap`. An app before rev 4 draws a plain list: put a space or the
  path in front of the title there (`supports('row', 4)`).
- **`row`**: `detail` is the trailing value, `nav` shows a disclosure
  chevron (push your detail screen on `@tap`), `mono` picks the monospaced
  text. An `actions` child becomes the row's swipe actions, its context
  menu and a trailing ⋯ menu (`menu="press"`: no ⋯); other children draw
  under the row (a spark chart, a progress bar). A row with a person, unread,
  with labels, rows to pick or to drag: [native-patterns.md](/docs/native-patterns.md#rows-and-lists).
- **`tabs`** builds only the selected `tab`'s content; a `tab`'s `key` is its
  prop, matched against `selected`.
  A bar of them (`style="bar"`) that is your whole view: a `screen` in each
  `tab`, or a `nav` (what it pushes covers the tabs). The app's bar shows the
  buttons of the one in front; its `place="bottom"` toolbar stands above the tabs.
  A tab one leaves is drawn from what it showed when one comes back, its list
  where it was: [native-patterns.md](/docs/native-patterns.md#a-bar-of-tabs).
- **`sheet`** is modal over everything. Bind `open` and clear your state in
  `@dismiss` (the user swiped it away). It usually sits beside the `nav` in
  a two-root template. In the sheet's own `toolbar`, the first `plain`
  button is its cancel: it takes the close button's place at the leading
  end (close the sheet in its `@tap`), and the other items sit at the
  trailing end. `edge="leading"` makes it a **drawer** instead (a
  conversation list): it slides in from the leading edge over the screen,
  bar included, above a dimmed backdrop, and `@dismiss` fires when the
  user taps or swipes the backdrop away; `detents` don't apply.
- **`split`** is list/detail — exactly two children, side by side on wide
  screens and stacked when compact. Never for transcripts or terminals —
  except `halves` (rev 3): a document beside the conversation it belongs
  to (§A document to read).

<!-- generated:prims-structure (node hack/native-docs.mjs --write) -->
| Primitive | What | Props | Events | Children |
|---|---|---|---|---|
| `nav` | a navigation stack; the first screen is the root | — | `pop` {depth} | `screen`, at least 1 |
| `screen` (rev 4) | one screen: a list, a form or a scroll view with a title | `title`, `subtitle`, `style` list·form·scroll, `large` bool, `refreshable` bool, `search`, `refreshing` bool (rev 2+), `scopes` [{value, label}] (rev 2+), `scope` (rev 2+), `suggestions` [{value, label, icon}] (rev 2+), `searchPlaceholder` (rev 4+), `searchTokens` [{id, label, icon}] (rev 4+), `searchFocus` (rev 4+) | `refresh`, `search` {value}, `appear`, `submit` {value} (rev 2+), `scope` {value} (rev 2+), `remove-token` {id} (rev 4+), `title` (rev 3+) | any |
| `toolbar` (rev 3) | actions in the screen/sheet bar; a screen may have one per `place` | `place` trailing·leading·bottom (rev 2+) | — | `button`, `menu`, `picker`, `badge`, `text` (rev 3+) |
| `section` (rev 4) | a titled group of rows, controls or content | `title`, `badge`, `footer`, `collapsible` bool, `collapsed` bool, `tip` {text, doc} (rev 2+), `more` (rev 3+), `index` (rev 3+), `reorder` bool (rev 4+) | `toggle` {collapsed}, `more` (rev 3+) | any |
| `stack` (rev 2) | a vertical or horizontal stack | `axis` v·h, `gap` *gap*, `align` start·center·end, `wrap` bool, `scroll` bool (rev 2+) | — | any |
| `list` (rev 3) | a lazy list | `style` plain·inset·grouped, `anchor` (rev 2+), `scrollTo` (rev 2+), `density` regular·compact (rev 3+), `selecting` bool (rev 3+), `selected` [string] (rev 3+), `reorder` bool (rev 3+) | `more`, `edge` {edge, at} (rev 2+), `selecting` {value} (rev 3+), `select` {keys} (rev 3+), `move` {key, before} (rev 3+) | `row`, `section`, `empty`, `progress`, `notice`, `separator` (rev 3+) |
| `separator` | a line with a word on it, between rows or messages: a day, "New", "Earlier" | `text`, `at` number\|string, `tone` *tone* | — | — |
| `row` (rev 7) | a list row; optional swipe/context actions and content | `title`, `subtitle`, `detail`, `icon` *icon*, `badge`, `tone` *tone*, `mono` title·subtitle·detail·all, `nav` bool, `selected` bool, `disabled` bool, `action` {open, web, copy, share, call, link} (rev 2+), `titleLines` number (rev 3+), `subtitleLines` number (rev 3+), `detailAt` number\|string (rev 3+), `detailFormat` relative·time·date·datetime (rev 3+), `titleAt` number\|string (rev 3+), `titleFormat` relative·time·date·datetime (rev 3+), `hour12` bool (rev 3+), `level` number (rev 4+), `open` bool (rev 4+), `avatar` {name, src, tone} (rev 5+), `unread` bool (rev 5+), `text` (rev 5+), `textLines` number (rev 5+), `detailPlace` center·title (rev 5+), `badgeTone` *tone* (rev 5+), `marks` [{icon, tone, label}] (rev 5+), `chips` [{text, tone}] (rev 5+), `live` work·agent·needs (rev 6+), `picture` {src, low} (rev 7+) | `tap`, `done` {status, ok, body} (rev 2+) | any |
| `actions` (rev 4) | a row's swipe actions and context menu; a row may have one per `edge` | `edge` trailing·leading (rev 2+), `full` bool (rev 2+), `menu` button·press·foot (rev 3+) | — | `button`, `menu` (rev 3+), `divider` (rev 3+) |
| `disclosure` | a collapsible group | `title`, `open` bool | `toggle` {open} | any |
| `tabs` | segmented tabs; only the selected tab is materialized | `selected`, `style` segmented·bar | `change` {key} | `tab`; only the selected one is built |
| `tab` | one tab of tabs; `key` is a prop here (it does not key the node) | `key`, `title`, `icon` *icon*, `badge` | — | any |
| `sheet` (rev 3) | a modal sheet; a sheet among its children presents over it | `open` bool, `title`, `detents` medium·large·full·fit, or a list of them, `hold` bool (rev 3+), `edge` bottom·leading | `dismiss`, `attempt` (rev 3+) | any |
| `split` (rev 3) | list/detail: exactly two children; two columns when regular, a list with the detail pushed over it when compact | `prefer` auto·single, `halves` bool (rev 3+), `detail` bool (rev 2+), `columns` auto·all·detail (rev 2+) | `close` (rev 2+), `columns` {value} (rev 2+) | exactly 2 |
| `pager` | its children side by side, one at a time, swiped (pictures, steps, one message after another) | `selected`, `style` page·cards, `dots` bool, `height` *height* | `change` {key} | any |
| `spacer` | flexible space in a stack | — | — | — |
| `divider` | a separator line | — | — | — |

- `fragment` is made by the runtime, never written: several top-level elements; no visual of its own (a nav with a sheet laid over it).
- `screen` `search`: the search query; present (even "") shows the search field.
- `screen` `refreshing`: a refresh is under way: after `refresh` the app keeps its spinner until the tile sets this false (at most 60 s); without it the spinner ends after a moment.
- `screen` `scopes`: search scopes under the search field (shown while searching).
- `screen` `scope`: the selected search scope (a `scopes` value).
- `screen` `suggestions`: search suggestions under the field while it is focused; choosing one sets the query to its value and submits it.
- `screen` `searchPlaceholder`: the words in the empty search field (default: Search).
- `screen` `searchTokens`: filters already chosen, as tokens in the search field before the query ("from Ada"); deleting one reports `remove-token`.
- `screen` `searchFocus`: opens the search with the keyboard up whenever the value changes (a first value too).
- `toolbar` `place`: where its items go: the bar's trailing end (the default), its leading end, or a bottom toolbar.
- `section` `tip`: what it means, behind an info button after its label: only where a person can't choose without it.
- `section` `more`: a button at the end of the header, in these words ("See all"); a tap reports `more`.
- `section` `index`: its entry in the strip along a long list's edge (a letter); a list whose sections carry one shows the strip.
- `section` `reorder`: in a list with `reorder`: false where this section's rows stay where they are.
- `stack` `scroll`: `axis="h"`: its children keep their size and scroll sideways where they don't fit.
- `list` `anchor`: the key of a child (its key=, or its wire key): the view opens at it, and it keeps its place on screen when children are inserted or trimmed around it (a transcript stops following its end meanwhile).
- `list` `scrollTo`: scroll to a child by key, or to `start`/`end`, whenever the value changes — the first value is where the view starts, not a jump (text after a # is ignored: `end#3` jumps again).
- `list` `density`: `compact`: less room above and below each row (more of them on a screen; one to tap still has 44 pt, one that only says something is as high as its words).
- `list` `selecting`: the person picks rows: a circle before each, a tap picks, a drag down the circles picks many, and no swipe or menu opens. Bind it: two fingers drawn down the rows start it too, reported by `selecting`.
- `list` `selected`: the picked rows, by key (their key=); reported by `select`.
- `list` `reorder`: its rows can be dragged to another place (held first; while `selecting`, by a handle); the drop reports `move`.
- `separator` `text`: its words.
- `separator` `at`: a day instead of words, in the app's: Today, Yesterday, a weekday in the last week, else the date (ms since the epoch, or an ISO 8601 time).
- `separator` `tone`: the line and its words ("New" in accent); absent: quiet.
- `row` `action`: what the app does on a tap, runtime or not (tree.md §14): exactly one of open, web, copy, share, call, link.
- `row` `titleLines`: the title's lines at most, 1 to 4, the last ending in "…" (absent: it wraps).
- `row` `subtitleLines`: the subtitle's lines at most, 1 to 4, the last ending in "…" (absent: it wraps).
- `row` `detailAt`: the trailing detail is this moment, formatted and kept current by the app as `time` is (in place of `detail`; an app before rev 3 shows the runtime's words for it, fixed when rendered).
- `row` `detailFormat`: how `detailAt` reads (default relative).
- `row` `titleAt`: the moment the title's `{time}` stands for, formatted by the app ("Standup at {time}").
- `row` `titleFormat`: how `titleAt` reads (default time).
- `row` `hour12`: the clock `detailAt` and `titleAt` read on: true a 12-hour clock ("2:30 PM"), false a 24-hour one ("14:30"); absent, the reader's locale's.
- `row` `level`: how deep it stands in a tree, 0 to 8: stepped in under the rows above it.
- `row` `open`: a row of a tree that holds others: a caret before its icon, down while they show, and VoiceOver says expanded or collapsed. The tap is the tile's to answer: it adds or leaves out the rows.
- `row` `avatar`: whom it is from: a round picture, else initials, in place of `icon`.
- `row` `unread`: not read yet: the title in bold and a dot before the row; VoiceOver says "unread".
- `row` `text`: a third line under the subtitle, quieter (how a message starts); with it the subtitle stands in the text colour.
- `row` `textLines`: the text's lines at most, 1 to 4 (default 2).
- `row` `detailPlace`: `title`: the detail stands small at the end of the title's own line, and the lines under it keep the row's whole width (a message's time); `center` (the default): beside them all.
- `row` `badgeTone`: the badge's own colour (absent: `tone`).
- `row` `marks`: small glyphs at the end of the title, at most 4 (has a file, starred, muted); each `label` is read out.
- `row` `chips`: labels in a line under the words, each in its own tone.
- `row` `live`: the live mark in the margin before the row, in place of the unread dot: `work` something works on it, `agent` the same in the agents' colour, `needs` it waits for the person. The words of the row say it too; VoiceOver says "working" or "needs you".
- `row` `picture`: a small square picture in place of `icon` (a file, a product): as wide as an icon's column in a row of one line, larger in one of two or three; grey until it is there, `icon` in the square when it can't be loaded, or when it is `{}` (a row among others with pictures, so the titles line up). Not `avatar`, which is whom a row is from: round, and initials where it has no picture.
- `actions` `edge`: the edge its swipe actions come from: trailing (the default) or leading.
- `actions` `full`: a full swipe runs the first button.
- `actions` `menu`: how the menu opens: `button` (the default) a button at the row's end, and a long press; `press` a long press alone, so the row (or the message) keeps the width; `foot`, under a message: its first buttons (4 at most) stand as quiet glyphs in a line under it, after its `meta`, and all of them open by a long press (`place="menu"` keeps one for the menu alone). VoiceOver has the actions either way.
- `actions` `menu="foot"` is rev 4+.
- `sheet` `detents`: `full` covers the whole screen (no swipe to dismiss: give it a way out); `fit`: as tall as what it holds.
- `sheet` `detents="full"` is rev 2+.
- `sheet` `detents="fit"` is rev 3+.
- `sheet` `hold`: a swipe down (or a tap outside) doesn't close it but reports `attempt`: there is something unsaved. Ask with `xbin.native.choose`, then close it yourself.
- `sheet` `edge`: where it comes from: bottom (a sheet, the default) or leading (a drawer over the screen — a conversation list).
- `split` `halves`: regular width: the two columns share the width equally (a document beside its conversation) instead of a list column beside the detail — the second keeps at least 480 pt, so on a narrower regular width (an iPad in portrait) it gets more; on an open iPhone Duo one each side of the hinge; compact: as without.
- `split` `detail`: compact width: the detail is pushed over the list (Back reports `close`); regular: both show.
- `split` `columns`: regular width: both columns (auto, all) or the detail alone (the list behind the bar's sidebar button).
- `pager` `selected`: the key of the child in front (its key=).
- `pager` `style`: `page` (the default): the whole width each; `cards`: the next one shows at the edge.
- `pager` `dots`: dots under it, one for each child (default: up to 10 children).
- `pager` `height`: its height; absent: as tall as the child in front, or the rest of a `scroll` screen it is alone in.
<!-- /generated:prims-structure -->

### Content

- **`text` is verbatim**, always — never parsed as markup. `lines` clamps it,
  `selectable` lets the user select it. Formatting comes only from
  `markdown` (§Markdown).
- **`chart`**: `series` is `[{name, points: [[x, y], …]}]`; `x` is `time`
  (ms since the epoch), `number` or `category` (x values are strings); `y`
  formats as `number`, `bytes` or `percent`. `spark` is a small axis-less
  line for rows. A finger held on any other chart reads it: a rule stands at
  the nearest moment with each series' value there. That is the app's; your
  view has nothing to do.
- **`code`**: `copy` adds a copy button, `wrap` wraps long lines instead of
  scrolling sideways.
- **`progress`**: `value` from 0 to 1, or none for an indeterminate spinner.
- **`image`**: see §Images.

<!-- generated:prims-content (node hack/native-docs.mjs --write) -->
| Primitive | What | Props | Events | Children |
|---|---|---|---|---|
| `text` (rev 3) | verbatim text (never parsed as markup) | `text`, `style` *type*, `tone` *tone*, `mono` bool, `selectable` bool, `lines` number, `links` bool (rev 2+), `selectionMenu` [{id, label, icon}] (rev 2+), `highlights` [{text, exact, nth, start, end, tone, id, label}] (rev 3+) | `link` {href} (rev 2+), `selection` {id, text} (rev 2+), `highlight` {id} (rev 3+) | text → `text` |
| `markdown` (rev 3) | markdown; the runtime lexes `source` into `tokens` | `source`, `streaming` bool, `selectable` bool (rev 2+), `selectionMenu` [{id, label, icon}] (rev 2+), `highlights` [{text, exact, nth, start, end, tone, id, label}] (rev 3+) | `link` {href}, `selection` {id, text} (rev 2+), `highlight` {id} (rev 3+) | — |
| `edits` | a suggested rewrite, word by word: what goes is struck out, what comes is marked, and each change is accepted or rejected (Previous, Next, Reject, Accept under the text) | `before`, `after`, `decisions` [open·accept·reject], `disabled` bool | `decide` {decisions, text, open} | — |
| `image` (rev 2) | a tile-relative or data: (≤ 256 KiB) image, loaded by the app | `src`, `alt`, `aspect` fit·fill, `height` *height*, `preview` bool, `w` number (rev 2+), `h` number (rev 2+), `low` (rev 2+) | `tap` | — |
| `files` | files of the tile's: name, kind, size. A tap opens one in the app's viewer (PDF, office files, pictures, sound, film, text), a swipe there goes to the next, a long press shares or saves | `files` [{id, name, mime, src, size, w, h, low, progress, error}], `style` list·chips·grid | `open` {id}, `remove` {id} | — |
| `player` | sound or film of the tile's own: play and pause, where it is, how fast; film goes full screen | `src`, `kind` audio·video, `title`, `poster`, `w` number, `h` number, `duration` number | `ended` | — |
| `map` | places on a map (Apple Maps' tiles: what is shown is asked of Apple) | `markers` [{id, lat, lon, title, icon, tone}], `height` *height*, `interactive` bool | `tap` {id} | — |
| `icon` | a named icon (Icons below) | `name` *icon*, `tone` *tone* | — | — |
| `badge` | a small square label on its tone's tint | `text`, `tone` *tone*, `pulse` bool | — | text → `text` |
| `notice` (rev 2) | an inset banner | `tone` *noticeTone*, `title`, `text` | `tap` (rev 2+), `dismiss` (rev 2+) | `button` (rev 2+) |
| `progress` | value 0…1, or absent for indeterminate | `value` number, `label` | — | — |
| `chart` | a line, bar, area or spark chart | `kind` line·bar·area·spark·donut·stackedBar, `series` [{name, points}], `x` time·number·category, `y` number·bytes·percent, `height` *height* | — | — |
| `code` | monospaced text with horizontal scroll | `text`, `copy` bool, `wrap` bool | — | text → `text` |
| `empty` (rev 2) | an empty state | `icon` *icon*, `title`, `text` | — | `button` (rev 2+) |

- `text` `links`: web addresses, mail addresses and phone numbers in it are links, found by the app; a tap reports `link` and opens as a markdown link does.
- `text` `selectionMenu`: the tile's own items in the menu over selected text, before Copy (at most 4): "Quote", "Make a task". A choice reports `selection` with the words.
- `text` `highlights`: parts of the text marked as with a highlighter: what a search found, a passage somebody noted. Where two overlap the later is on top; at most 1,000 places.
- `text` `marks` is set by the runtime, never by a tile.
- `markdown` `source`: lexed by the runtime; the wire carries tokens instead.
- `markdown` `tokens` is set by the runtime, never by a tile.
- `markdown` `selectable`: its text can be selected, across paragraphs, and copied.
- `markdown` `selectionMenu`: the tile's own items in the menu over selected text, before Copy (at most 4): "Quote", "Make a task". A choice reports `selection` with the words.
- `markdown` `highlights`: parts of the text marked as with a highlighter: what a search found, a passage somebody noted. Where two overlap the later is on top; at most 1,000 places.
- `edits` `before`: the text as it is.
- `edits` `after`: the text as suggested.
- `edits` `parts` is set by the runtime, never by a tile.
- `edits` `decisions`: by change, in reading order (absent or short: open).
- `image` `w`: the picture's own width in pixels, with `h`: without a `height` its box is of that shape before it loads, as wide as there is room and never wider than `w` points.
- `image` `h`: the picture's own height in pixels.
- `image` `low`: a small copy, by `src`'s rules: drawn in the box, enlarged, until `src` is there and takes its place; it stays when `src` can't be loaded.
- `files` `files`: in order.
- `files` `style`: `list` (the default) a row each; `chips` a line of them; `grid` square thumbnails.
- `player` `src`: a file of the tile's own, as an image's src.
- `player` `kind`: default audio.
- `player` `poster`: video: a picture until it plays.
- `player` `w`: video: its width in pixels.
- `player` `h`: video: its height in pixels.
- `player` `duration`: seconds, shown before it is loaded.
- `map` `markers`: the places; the map shows them all.
- `map` `height`: default m.
- `map` `interactive`: it can be moved and zoomed (default: a still picture).
- `chart` `kind`: `donut`: the first series' points are its slices, `[label, value]`; `stackedBar`: a bar per x (category), one segment per series.
- `chart` `kind="area"` needs the app feature `chart.area`.
- `chart` `kind="donut"` needs the app feature `chart.donut`.
- `chart` `kind="stackedBar"` needs the app feature `chart.stackedBar`.
<!-- /generated:prims-content -->

### Controls

- **`button`**: `busy` shows a spinner and blocks taps; `confirm {title,
  message, label, destructive}` asks before `@tap` fires; `copy="text"`
  copies without a round trip to your code. In a `toolbar` a button with an
  icon shows just the icon (the label is read out by accessibility).
- **`tip`** (`field`, `toggle`, `picker`, `section`): what a control means,
  behind an info button after its label: `{text, doc}`, at most two short
  sentences and a page of xbin's docs (`/docs/agent-settings.md#limits`) its
  Learn more opens in the app. Give one only where a person can't choose
  without it; what an action will do, a refusal and an error stay in the
  open. An older app shows none.
- **`button` `gauge`** (rev 5): `{value, tone}`, 0 to 1: a ring in place of
  the icon, for what the button is about — how full an agent's context is.
  Its `label` says what it measures and how much ("Context 62%") and is what
  VoiceOver reads; in a bar and a composer's row the ring stands alone.
  Without a `tone` it warns from 0.7 and turns to danger at 0.9. An older
  app draws the `icon`: give one. For a bar with its figures, `meter`.
- **`field`**: `kind` picks the keyboard and control (`multiline` grows,
  `date`/`time` are pickers); `hint` and `error` sit under it; `submit`
  names the return key (`go`, `send`, `done`, `search`, `next`) and
  `@submit` fires on it. `inline` (rev 2) puts the label and the value on one
  line — a page of numbers. **Secrets go in `kind="secure"`** (§Security rules).
- **`picker`**: `options` are `[{value, label, icon}]`; `value` is a string,
  number or bool; `style` is `menu` (the default), `segmented` or `inline`.
- **`menu`**: a pull-down of `button`s (and `divider`s), each firing its own
  `@tap`.

<!-- generated:prims-control (node hack/native-docs.mjs --write) -->
| Primitive | What | Props | Events | Children |
|---|---|---|---|---|
| `button` (rev 6) | a button; `confirm` asks first, `copy` copies without a round trip | `label`, `icon` *icon*, `role` primary·secondary·destructive·plain, `disabled` bool, `busy` bool, `confirm` {title, message, label, destructive}, `copy`, `copyFormat` text·markdown (rev 2+), `style` filled·tinted·bordered·plain (rev 3+), `size` s·m (rev 3+), `action` {open, web, copy, share, call, link} (rev 3+), `labelAt` number\|string (rev 4+), `labelFormat` relative·time·date·datetime (rev 4+), `hour12` bool (rev 4+), `gauge` {value, tone} (rev 5+), `spoken` (rev 5+), `tone` *tone* (rev 6+), `place` both·swipe·menu (rev 6+), `shortcut` (rev 6+), `attach` {method, path, accept, multiple, from} (rev 6+) | `tap`, `done` {status, ok, body} (rev 3+), `uploaded` {name, response} (rev 6+) | text → `label` |
| `toggle` (rev 3) | an on/off switch | `label`, `value` bool, `disabled` bool, `action` {call} (rev 2+), `tip` {text, doc} (rev 3+) | `change` {value}, `done` {status, ok, body} (rev 2+) | — |
| `field` (rev 4) | a text field; app-owned while focused | `label`, `value`, `kind` text·secure·number·email·url·multiline·search·date·time·datetime·tel·code·color, `placeholder`, `hint`, `error`, `disabled` bool, `submit`, `tip` {text, doc} (rev 2+), `inline` bool (rev 2+), `focus` (rev 3+), `caret` end·start·all (rev 3+), `align` start·end (rev 3+), `plain` bool (rev 3+), `minLines` number (rev 3+), `maxLines` number (rev 3+), `format` plain·markdown (rev 3+), `insert` {id, text, after} (rev 3+), `suggestions` [{value, label, detail, icon, avatar}] (rev 3+), `autofill` none·name·email·tel·address·organization·username·password·new-password·one-time-code·url (rev 3+), `capitalize` none·words·sentences·characters (rev 3+), `correct` bool (rev 3+), `clear` bool (rev 3+), `max` number (rev 3+), `from` (rev 3+), `to` (rev 3+), `calendar` bool (rev 3+), `month` (rev 4+), `days` [{day, count, tone, label}] (rev 4+), `mono` bool (rev 4+) | `input` {value}, `change` {value}, `submit` {value}, `focus` {value} (rev 3+), `suggestion` {value} (rev 3+), `month` {value} (rev 4+) | `toolbar` (rev 3+) |
| `tokenfield` | a field that holds things, not words: the people a letter goes to, labels | `label`, `value` [{id, text, detail, icon, avatar, tone}], `query`, `placeholder`, `kind` text·email·tel, `suggestions` [{value, label, detail, icon, avatar}], `contacts` email·tel, `hint`, `error`, `disabled` bool, `focus` | `input` {value}, `add` {text, name, value}, `remove` {id}, `tap` {id}, `focus` {value} | — |
| `picker` (rev 4) | one value out of `options` | `label`, `value` string\|number\|bool, `options` [{value, label, icon, detail, badge, tone, section}], `style` menu·segmented·inline·chips·sheet·wheel, `multiple` bool (rev 4+), `values` [string\|number\|bool] (rev 4+), `action` {call} (rev 2+), `tip` {text, doc} (rev 3+) | `change` {value}, `done` {status, ok, body} (rev 2+), `select` {values} (rev 4+) | — |
| `menu` (rev 3) | a pull-down; its buttons fire, a menu inside it is a submenu | `label`, `icon` *icon*, `style` filled·tinted·bordered·plain (rev 3+), `role` primary·secondary (rev 3+), `disabled` bool (rev 3+) | `tap` (rev 3+) | `button`, `divider`, `menu` (rev 2+), `picker` (rev 3+), `toggle` (rev 3+) |

- `button` `copy`: copied natively on tap (no round trip).
- `button` `copyFormat`: `markdown`: `copy` is a message's Markdown source, put on the pasteboard as it is, as plain text only, so a paste anywhere is the markdown (a message's Copy as Markdown; the app also draws a message's one copy action as a button by it, "Copied" after a tap); until 2026-12-16 it was put as rich text (HTML) beside its plain text; `text` (the default): as it is.
- `button` `style`: the button's look, whatever its place: `filled` the role's colour, `tinted` its tint, `bordered` a line round it, `plain` its words alone; absent: as its place draws it (rev 2).
- `button` `size`: `s` a compact button (a card's row of small actions); `m` (the default) the regular size.
- `button` `action`: what the app does on a tap, runtime or not (tree.md §14): exactly one of open, web, copy, share, call, link.
- `button` `labelAt`: the moment the label's `{time}` stands for, formatted by the app in the reader's locale ("Hold {time}" → "Hold 14:30"; an app before rev 4 shows the runtime's words for it, fixed when rendered).
- `button` `labelFormat`: how `labelAt` reads (default time).
- `button` `hour12`: the clock `labelAt` reads on: true a 12-hour clock ("2:30 PM"), false a 24-hour one ("14:30"); absent, the reader's locale's.
- `button` `gauge`: a ring in place of its icon, filled as far as what the button is about is used up (an agent's context); the label says what it measures and how much, and is read out: in a bar and a composer's row the ring stands alone.
- `button` `spoken`: what VoiceOver says in place of the label, where the label is a value beside an icon ("14" with a plug: "Scope: 14 tiles connected").
- `button` `tone`: its colour: a swipe's plate, a filled or tinted button, the words of the others (a `destructive` one stays danger).
- `button` `place`: in a row's `actions`: `swipe` a swipe alone, `menu` the long-press menu alone, `both` (the default).
- `button` `shortcut`: its keys on a hardware keyboard: `cmd`, `shift`, `alt`, `ctrl` and one key, joined by + (`cmd+r`, `cmd+shift+d`, `cmd+return`, `delete`, `escape`, `up`); shown while ⌘ is held. On an iPad `tab`, the arrows, `space` and `return` by themselves may go to the system's own keyboard focus instead.
- `button` `attach`: a tap picks files and the app uploads each to this path of the tile's own, by the rules of a composer's `upload`; each reports `uploaded`.
- `toggle` `action`: what the app does when the value changes, runtime or not (tree.md §14): a call carrying the new value as the body's `value`.
- `toggle` `tip`: what it means, behind an info button after its label: only where a person can't choose without it.
- `field` `kind`: `datetime` a day and a time (`2026-12-25T14:30`, no zone); `code` a one-time code, offered from Messages; `color` a colour as data, six hex digits after a hash.
- `field` `kind="datetime"` is rev 3+.
- `field` `kind="tel"` is rev 3+.
- `field` `kind="code"` is rev 3+.
- `field` `kind="color"` is rev 3+.
- `field` `submit`: the return-key label (go, send, done, search, next).
- `field` `tip`: what it means, behind an info button after its label: only where a person can't choose without it.
- `field` `inline`: the label and the value on one line, the value at its end (a number, a short word); at the largest text sizes one under the other. Not for `multiline`.
- `field` `focus`: puts the caret in it, the keyboard up, whenever the value changes; a first value does so when it appears ("" or absent: no).
- `field` `caret`: where `focus` puts the caret: at the end (the default), the start (a reply above the quoted text), or all of it selected.
- `field` `align`: `inline`: where the value stands: at the line's end (the default), or right after the label (a letter's "Subject").
- `field` `plain`: no box round it (a page to write on).
- `field` `minLines`: `multiline`: as tall as this many lines at least (default 3).
- `field` `maxLines`: `multiline`: scrolls inside itself past this many (default 8); 0: grows with the text.
- `field` `format`: `multiline`: `markdown` puts a bar over the keyboard (bold, italic, strike, link, list, numbers, quote, code) that writes the marks round what is selected; the value is markdown.
- `field` `insert`: puts `text` in at the caret whenever `id` changes (a snippet, an emoji); reported as `input`.
- `field` `suggestions`: offered under it while it has the caret; a choice sets the value (`input`, `change`) and reports `suggestion`.
- `field` `autofill`: what the keyboard may fill in.
- `field` `capitalize`: default: sentences for `text` and `multiline`, else none.
- `field` `correct`: false: no autocorrection (names, codes).
- `field` `clear`: a button in it empties it.
- `field` `max`: characters at most; the count shows from four fifths of it.
- `field` `from`: `date`, `datetime`, `time`: the earliest, in the value's form.
- `field` `to`: the latest.
- `field` `calendar`: `date`, `datetime`: the month drawn in place.
- `field` `month`: `calendar`: the month shown (`2026-12`; default the value's, else this one). Set it to turn there; a `value` you set in another month turns there by itself.
- `field` `days`: `calendar`: what is on, as one to three dots under each day; a day named twice has the dots of both.
- `field` `mono`: `text`, `multiline`: what is written is code or an expression: fixed-width type, no corrections, predictions or capitals, quotes and dashes as typed; in `multiline` Return keeps the line's indentation. Keys (Tab, brackets) go in its `toolbar`.
- `tokenfield` `label`: before them, on the same line ("To").
- `tokenfield` `value`: what it holds: yours to change on `add` and `remove`.
- `tokenfield` `query`: what is being typed.
- `tokenfield` `kind`: the keyboard, and what is taken apart in a paste (default text).
- `tokenfield` `suggestions`: offered under it while something is typed; a choice reports `add` with its `value`.
- `tokenfield` `contacts`: a button opens the person's contacts (the system's own list: the tile gets who is chosen, and nothing else).
- `tokenfield` `focus`: puts the caret in it, the keyboard up, whenever the value changes; a first value does so when it appears ("" or absent: no).
- `picker` `style`: `chips` a line that scrolls sideways (a list's filters); `sheet` a row that opens a list with a search (many options); `wheel` a drum.
- `picker` `style="chips"` is rev 4+.
- `picker` `style="sheet"` is rev 4+.
- `picker` `style="wheel"` is rev 4+.
- `picker` `multiple`: `chips`, `sheet`, `inline`: any number of them, in `values`.
- `picker` `values`: `multiple`: the chosen ones.
- `picker` `action`: what the app does when the value changes, runtime or not (tree.md §14): a call carrying the new value as the body's `value`.
- `picker` `tip`: what it means, behind an info button after its label: only where a person can't choose without it.
- `menu` `style`: as a button's.
- `menu` `role`: as a button's.
<!-- /generated:prims-control -->

### The control kit

The kit's own primitives (D350, §The control kit), dense and drawn alike
by both renderers; each is at home on a card and on a screen.

- **`grid`** lays its children in 1–6 equal columns, row by row, with a
  gap token across and down. **`group`** is an inset panel round related
  content, with a small title; a `tone` tints it and rules its leading
  edge.
- **`stat`**: a number that matters — `label`, `value` large with its
  `unit` (in `valueTone`, rev 2: "Needs you 3" in warn, the label still
  saying what it means), how it moved (`delta` in `deltaTone`, with a
  `trend` arrow — say whether a rise is good: the tile knows), and
  `spark`, a few recent values as a sparkline. **`kv`**: `rows` of label
  and value, aligned, a hairline between; a row's value may be `mono` and
  in a `tone`, and carry an `action` (copy, open, a call).
- **`agenda`**: a schedule — `rows` of a muted time, then the title,
  left-aligned, with a quiet `detail` under it (where, with whom), in a
  `tone`, each with its `action`. The time is `at`, which the app formats
  in the reader's locale and keeps current (`format`, default `time`;
  `hour12` on the agenda), in one column as wide as the widest; `label`
  goes before it ("Tomorrow 9:00 AM") or stands for it without `at`
  ("All day"). A schedule is not a `kv`: those right-align values the tile
  formatted, which a kept copy can't keep true.
- **`meter`**: how full — a `bar` (the default) or a `ring` — of
  `value`/`max` (default 1), with its `label` and a figure (`detail`, else
  the percentage), filled in a `tone`.
- **`time`**: a moment (`at`: ms or ISO 8601) the app formats in the
  reader's locale and keeps current: `relative` (the default: "now",
  "4 min ago", "in 3 h", "2 d ago", the date after 6 days), `time`,
  `date` or `datetime`, in a type role (`style`) and `tone`. A relative time
  never needs a render to stay true. `hour12` (rev 2) sets the clock: true
  "2:30 PM", false "14:30" (zero-padded, "09:05") — the kit's own words, the
  same in every renderer; absent, the reader's locale decides (24-hour in
  most of Europe, 12-hour in the US). The relative words are English in
  every locale.
- **Moments in other primitives** (rev 3 of `row`, rev 4 of `button`): a
  row's trailing `detailAt` (with `detailFormat`, default `relative`) is a
  moment the app keeps current, as `time` is, in place of `detail`; a
  row's `title` or a button's `label` may hold ONE `{time}` the app fills
  from `titleAt` or `labelAt` (`titleFormat`, `labelFormat`, default
  `time`) — `label: "Hold {time}"` reads "Hold 14:30" in Warsaw and
  "Hold 2:30 PM" in Chicago, and stays right on a kept copy. `hour12` on
  the row or button sets their clock. No other templating: one slot, one
  moment.
- **`avatar`**: a person or a thing — its picture (`src`, a path of the
  tile, as an image's), else the initials of `name` on its tone's tint;
  `size` `s` 24, `m` 32 (the default), `l` 44 points.
- **`stepper`**: a number set with − and +, within `min`…`max` by `step`
  (default 1), with a `unit`; **`slider`**: a number in `min`…`max`
  (default 0…1) dragged, snapped to `step` when there is one, reported
  when the finger lifts. Both report `change {value}` (a controlled
  `value`, §Controlled props) and may carry an `action`: a call with the new
  value.
- **`skeleton`**: the grey shape of content still loading — `text` (its
  `lines`), `row`, `stat`, `chart` — the house loading look (D313), never a
  spinner.

<!-- generated:prims-kit (node hack/native-docs.mjs --write) -->
| Primitive | What | Props | Events | Children |
|---|---|---|---|---|
| `grid` | children in equal columns, row by row (stats side by side, a card's tiles) | `columns` number, `gap` *gap* | — | any |
| `group` | an inset panel: a quiet surface around related content inside a card or a screen | `title`, `tone` *tone* | — | any |
| `stat` (rev 2) | a number that matters: its label, the value large with a unit, how it moved, a sparkline | `label`, `value`, `unit`, `valueTone` *tone* (rev 2+), `delta`, `deltaTone` *tone*, `trend` up·down·flat, `spark` [number], `action` {open, web, copy, share, call, link} | `tap`, `done` {status, ok, body} | — |
| `kv` | label/value lines, aligned: a card's facts | `rows` [{label, value, mono, tone, action}] | `tap` {index}, `done` {index, status, ok, body} | — |
| `agenda` | a schedule: a line each — a muted time the app formats and keeps current, then the title, left-aligned, tappable | `rows` [{at, format, label, title, detail, tone, action}], `hour12` bool | `tap` {index}, `done` {index, status, ok, body} | — |
| `meter` (rev 2) | how full: a bar or a ring with its label and figure | `value` number, `max` number, `kind` bar·ring, `label`, `detail`, `tone` *tone*, `marks` [{at, label}] (rev 2+) | — | — |
| `time` (rev 3) | a moment, formatted by the app in the reader's locale and kept current by it ("3 min ago" ticks without a render) | `at` number\|string, `format` relative·time·date·datetime·timer, `style` *type*, `tone` *tone*, `hour12` bool (rev 2+) | — | — |
| `avatar` | a person or a thing: its picture, else its initials on its tint | `name`, `src`, `size` s·m·l, `tone` *tone* | — | — |
| `stepper` | a number set with − and + (a quantity, a limit) | `label`, `value` number, `min` number, `max` number, `step` number, `unit`, `disabled` bool, `action` {call} | `change` {value}, `done` {status, ok, body} | — |
| `slider` | a number in a range, dragged; the change is reported when the finger lifts | `label`, `value` number, `min` number, `max` number, `step` number, `unit`, `disabled` bool, `action` {call} | `change` {value}, `done` {status, ok, body} | — |
| `skeleton` | the grey shape of content still loading — never a spinner (the house loading look, D313) | `kind` text·row·stat·chart, `lines` number | — | — |

- `grid` `columns`: 1 to 6 (default 2).
- `grid` `gap`: between cells, across and down (default s).
- `group` `title`: a small heading inside the panel.
- `group` `tone`: a tinted panel (its tone's tint, a rule down the leading edge).
- `stat` `valueTone`: the value's colour ("Needs you 3" in warn); the words around it still say what it means.
- `stat` `delta`: how it moved, as the tile words it ("+12%", "−3").
- `stat` `deltaTone`: the delta's colour (a rise is not always good: the tile says).
- `stat` `trend`: an arrow by the delta.
- `stat` `spark`: a few recent values: a sparkline under the value.
- `stat` `action`: what the app does on a tap, runtime or not (tree.md §14): exactly one of open, web, copy, share, call, link.
- `agenda` `rows`: the lines: their times in one column as wide as the widest, the titles after it.
- `agenda` `hour12`: the clock the times read on: true a 12-hour clock ("2:30 PM"), false a 24-hour one ("14:30"); absent, the reader's locale's.
- `meter` `max`: default 1.
- `meter` `kind`: default bar.
- `meter` `detail`: the figure beside it (default: the percentage).
- `meter` `tone`: the fill (default accent).
- `meter` `marks`: a tick on the bar at each value (`at`, of `max`), its label read out with the figure: a part of what is used, a limit.
- `time` `at`: ms since the epoch, or an ISO 8601 time.
- `time` `format`: default relative; `timer`: minutes and seconds to it, or since it ("4:59").
- `time` `format="timer"` is rev 3+.
- `time` `hour12`: the clock `time` and `datetime` read on: true a 12-hour clock ("2:30 PM"), false a 24-hour one ("14:30"); absent, the reader's locale's.
- `avatar` `name`: whose: its initials, and what VoiceOver reads.
- `avatar` `src`: a picture of the tile's own, as an image's src.
- `avatar` `size`: 24, 32 (the default) or 44 pt.
- `stepper` `step`: default 1.
- `stepper` `unit`: after the value ("°C", "GB").
- `stepper` `action`: what the app does when the value changes, runtime or not (tree.md §14): a call carrying the new value as the body's `value`.
- `slider` `min`: default 0.
- `slider` `max`: default 1.
- `slider` `step`: absent: any value.
- `slider` `action`: what the app does when the value changes, runtime or not (tree.md §14): a call carrying the new value as the body's `value`.
- `skeleton` `kind`: default text.
- `skeleton` `lines`: text: how many lines (default 3).
<!-- /generated:prims-kit -->

### The chat family

The app draws these with the same components as its own agent screen.
(xbin's own slash commands — `/clear`, `/stop`, `/help`… — are that
screen's, D316/D326: a tile's `composer` lists only its own `slash`, as
given.)

- **`transcript`**: `follow` sticks to the bottom as content grows; `older`
  shows a loader at the top that fires `@more`; `@scrolled {atBottom}`
  reports the user scrolling away. Rev 3: `empty` is what it shows while it
  has no children — `{title, text, lists: [{title, items}],
  suggestionsTitle, suggestions: [{id, kind, text}]}`: a heading, a
  sentence, short titled lists, and suggestions (a kind in small caps and a
  line each) that fire `@suggestion {id}`. Fill your composer's `value`
  with the suggestion; a suggestion never sends.
- **`message`**: `role` is `user` (a bubble), `assistant` or `system`;
  `markdown` makes `text` markdown (§Markdown); set `streaming` while it
  grows; `time` is ms since the epoch or a string; `files` are
  `[{name, mime, src, w, h}]` — an image with a `src` shows as a thumbnail
  the app loads like an `image` (tap: a full-screen preview), in a box made
  from its size in pixels, `w` and `h` (§Images), anything else as a chip
  with its name; `queued` marks a message not yet sent. An
  `actions` child folds behind a ⋯ under the message (and its context
  menu on the web preview), however many buttons it holds — except its
  copy: the first `button` with a `copy` (a message's Copy as Markdown) is
  drawn as a button of its own beside the ⋯, says "Copied" for a moment
  after a tap, is an action of the message for VoiceOver, and stays in
  the ⋯ as well. With `copyFormat: "markdown"` it copies the text as it
  is, as plain text only (the app before 2026-12-16 put rich text beside
  it).
- **`thinking`** reads "Thinking…" while `live`, without a glyph or
  motion, and folds to "Thought for Ns" (`seconds`). **`toolcard`**: `state` is `writing`·`running`·`ok`·`error`·`canceled`;
  its children (the call's code, output, a diff, a nested `transcript` for a
  subagent) show when it is open; `@open` asks for a full-screen view.
  Rev 3: `style="line"` is one line without a frame, as a step is.
- **`steps`**: the work behind an answer as one line, live while it goes on, a
  line for each step when it is opened; `message` `meta` and `actions
  menu="foot"` are the line under the answer, `transcript` `latest` the button
  back to the end: [native-patterns.md](/docs/native-patterns.md#an-agents-conversation).
- **`approval`**: `options` are the answers `[{id, label, kind}]` (agent
  kinds such as `allow_once`, `allow_always`, `reject_once`); `feedback`
  adds a text box; `@choose {id, feedback}`; `settled {by, id}` shows who
  answered what. Rev 2: `icon` and `code` — what would be run or written,
  eight lines of it until a tap shows the rest; the answers then stand in one
  row where their words fit, the likely one filled at its end
  ([native-patterns.md](/docs/native-patterns.md#an-agents-conversation)).
- **`question`**: `schema` is a flat JSON Schema object — `string`,
  `number`, `integer` and `boolean` properties, choices from `enum` or
  `oneOf` consts, `format` `email`·`uri`·`date`·`date-time`, `required`,
  `default`, `title`, `description`. `@submit {content}` carries the answers
  keyed by property; `@skip` when the user skips; a non-null `settled`
  shows it answered. Rev 2: `style="rows"` draws a property's choices as
  full-width rows, one tap each, instead of a menu; `other` (`{<choice
  property>: <string property>}`) makes that string property the free text
  riding on the choices — "Something else": its `title` is the label, its
  `description` the placeholder, typing in it clears the choice and choosing
  clears it — so `content` carries one or the other; `paged` shows several
  questions one a page ("1 of 2", Back and Next at the bottom, the submit
  button on the last); `submitLabel` and `skipLabel` are the two buttons'
  words. Skipping is never an answer.
- **`plan`** entries have a `status` of `pending`, `in_progress` or
  `completed`. Rev 2: a `title`, `numbered` steps, `tags` — one per entry,
  by position, `{text, icon, tone}`: what the step does or where it stands
  ("reads only", "asks you", "done") —, a `note` under the entries and a
  quiet `meta` line beside the title. **`diff`**: `files` `[{path, status, add, del}]` plus a
  unified `patch`; `@open-file {path}`. Rev 2 (soft), for a change to read:
  `style="plain"` leaves the frame out and lets the lines reach the screen's
  edges, `wrap` continues a long line under its own start, and the lines are
  numbered — by the patch's `@@` lines, or, for one hunk without its `@@`
  line, from `from` and `to`. **`activity`** is a status line,
  **`step`** a glyph and a line.
- **`composer`**: bind `value` with `@input`, send on `@send {value}`;
  `busy` turns the send button into stop (`@stop`); `slash` lists commands
  `[{name, hint, description}]` offered when the text starts with `/`; child
  `button`s are chips above the box. **Attachments**: with `upload {method,
  path}` the composer gets an attach button — the app shows its own pickers
  (Photos, the camera, Files; `accept` filters the types), uploads each
  chosen file's bytes itself with your frame token and shows the progress,
  then fires `@uploaded {name, response}` per file with your backend's
  answer (parsed when it is JSON). `path` is under `/api/<self>/` (a
  relative `path`, or one starting with `/` but not `/api/`); one starting
  with `/api/` must be your own `/api/<self>/…` — the app refuses any other
  target (another tile, xbind's API, a `..`) and uploads nothing. `{name}`
  in it becomes the file's name, percent-encoded, and the path may carry a
  query (e.g. `/api/<self>/ask/upload?draft=…&name={name}`); `method` is
  `PUT` (the default), `POST` or `PATCH`. A JPEG, PNG or GIF photo arrives
  as it is; other photos (HEIC, …) and camera shots arrive as JPEG, videos
  as the movie file (`.mov`, `.mp4`). A file over 64 MiB is not sent (nor
  read): you still get `@uploaded` for it, with `response` `{error, status:
  413}`, and the app tells the user.
  Show the files as `attachments` `[{id, name, mime, progress}]`;
  `@remove {id}` when the user drops one. Rev 2: `context` `[{id, label,
  icon, tone}]` are chips in the box for what the next message is about
  ("About Orders") — a tap fires `@context {id}`, a chip's ✕
  `@remove-context {id}` (drop it from the list); `replies` `[{id, label}]`
  are quick replies in a row above the box (`@reply {id}` — send or fill, as
  you choose); `hint` is a quiet line under the box. Rev 3: a
  `toolbar` among its children is the composer's own row of controls, under
  the box, for what the next message goes to: a `picker` for the model, a
  `menu` for a mode, a `button` with a `gauge` for the context, which keeps
  the row's end. They scroll sideways where they don't fit. An app below
  rev 3 has no such row: ask `supports('composer', 3)` and keep them in the
  bar. Rev 5 (both soft): `style="box"` makes it one box over the
  transcript's end, `dictate` gives it the app's mic
  ([native-patterns.md](/docs/native-patterns.md#an-agents-conversation)).
- **`dock`** is a screen's child over its composer: what waits for the person
  ([native-patterns.md](/docs/native-patterns.md#an-agents-conversation)).
- **`card`**, **`connection`**, **`request`** and **`session`** are the
  workspace agent's (below).

<!-- generated:prims-chat (node hack/native-docs.mjs --write) -->
| Primitive | What | Props | Events | Children |
|---|---|---|---|---|
| `transcript` (rev 5) | a chat transcript (stick to bottom with follow) | `follow` bool, `older` bool, `anchor` (rev 2+), `scrollTo` (rev 2+), `empty` {title, text, lists, suggestionsTitle, suggestions} (rev 3+), `latest` {count} (rev 5+) | `more`, `scrolled` {atBottom}, `edge` {edge, at} (rev 2+), `suggestion` {id} (rev 3+), `latest` (rev 5+) | `message`, `thinking`, `toolcard`, `approval`, `question`, `plan`, `diff`, `activity`, `step`, `notice`, `text`, `markdown`, `image`, `progress`, `stack`, `card` (rev 3+), `request` (rev 3+), `session` (rev 3+), `separator` (rev 4+), `files` (rev 4+), `player` (rev 4+), `edits` (rev 4+), `steps` (rev 5+) |
| `steps` | what was done on the way to an answer, folded to one line: while it goes on, the live mark, what it is at now and the newest of its steps; afterwards how long it took and how many there were. A tap opens it in place | `title`, `detail`, `at` number\|string, `live` work·agent·needs, `tone` *tone*, `open` bool, `peek` number, `muted` bool | `toggle` {open} | `toolcard`, `thinking`, `step`, `message`, `markdown`, `text`, `notice`, `image`, `stack`, `files`, `card`, `steps` |
| `message` (rev 6) | one chat message (a user bubble, assistant text, a system line) | `role` user·assistant·system, `sender`, `text`, `markdown` bool, `streaming` bool, `time` string\|number, `queued` bool, `files` [{name, mime, src, w, h}], `muted` bool (rev 2+), `avatar` {name, src, tone} (rev 4+), `status` sending·sent·delivered·read·failed (rev 4+), `quote` {sender, text} (rev 4+), `reactions` [{emoji, count, mine, label}] (rev 4+), `emojis` [string] (rev 4+), `links` bool (rev 4+), `selectionMenu` [{id, label, icon}] (rev 4+), `highlights` [{text, exact, nth, start, end, tone, id, label}] (rev 6+), `meta` (rev 5+) | `tap`, `link` {href}, `quote` (rev 4+), `react` {emoji} (rev 4+), `retry` (rev 4+), `reply` (rev 4+), `file` {index} (rev 4+), `selection` {id, text} (rev 4+), `highlight` {id} (rev 6+) | `actions` |
| `thinking` (rev 2) | the model's reasoning, folded to "Thought for Ns" | `text`, `live` bool, `seconds` number, `open` bool, `muted` bool (rev 2+) | `toggle` {open} | — |
| `toolcard` (rev 3) | a tool call: title, state, chips; its children show when open | `title`, `icon` *icon*, `family`, `state` writing·running·ok·error·canceled, `chips` [{text, tone}], `open` bool, `muted` bool (rev 2+), `live` work·agent·needs (rev 2+), `style` card·line (rev 3+), `detail` (rev 3+) | `toggle` {open}, `open` | `code`, `text`, `diff`, `image`, `transcript`, `markdown`, `notice`, `steps` (rev 3+), `files` (rev 3+) |
| `approval` (rev 2) | a permission request: the options to choose from, optional feedback | `title`, `text`, `options` [{id, label, kind}], `note`, `feedback` bool, `settled` {by, id}, `icon` *icon* (rev 2+), `code` (rev 2+) | `choose` {id, feedback} | — |
| `question` (rev 2) | a form built from a flat JSON Schema | `title`, `schema` JSON, `settled` JSON, `style` form·rows (rev 2+), `other` JSON (rev 2+), `paged` bool (rev 2+), `submitLabel` (rev 2+), `skipLabel` (rev 2+) | `submit` {content}, `skip` | — |
| `plan` (rev 2) | a checklist of plan entries | `entries` [{text, status}], `title` (rev 2+), `numbered` bool (rev 2+), `tags` [{text, icon, tone}] (rev 2+), `note` (rev 2+), `meta` (rev 2+) | — | — |
| `diff` (rev 2) | changed files (+/-) and a unified patch | `files` [{path, status, add, del}], `patch`, `style` card·plain (rev 2+), `wrap` bool (rev 2+), `from` number (rev 2+), `to` number (rev 2+) | `open-file` {path} | — |
| `activity` | a status line, shimmering while `live` | `text`, `live` bool | — | — |
| `step` | a glyph and a line of text | `glyph`, `text`, `tone` *tone* | — | — |
| `dock` | a screen's child, over its composer (or at the screen's foot): what waits for the person — an approval, a question, the plan under way. It stays while the transcript scrolls and gives way to nothing but the keyboard; it takes half of the screen at most and scrolls in itself past that. An app without it: put its children at the transcript's end | `tone` *tone* | — | `approval`, `question`, `plan`, `notice`, `card`, `row`, `text`, `button`, `steps`, `request` |
| `composer` (rev 5) | the message composer; attachments are uploaded by the app | `value`, `placeholder`, `busy` bool, `disabled` bool, `attachments` [{id, name, mime, progress}], `accept`, `upload` {method, path}, `slash` [{name, hint, description}], `context` [{id, label, icon, tone}] (rev 2+), `replies` [{id, label}] (rev 2+), `hint` (rev 2+), `focus` (rev 4+), `style` bar·box (rev 5+), `dictate` bool (rev 5+) | `focus` {value} (rev 4+), `input` {value}, `send` {value}, `stop`, `uploaded` {name, response}, `remove` {id}, `context` {id} (rev 2+), `remove-context` {id} (rev 2+), `reply` {id} (rev 2+) | `button`, `toolbar` (rev 3+) |
| `card` (rev 2) | a card of the tile's own in a transcript: a title, then text, fields and rows, its buttons in a row at the bottom | `title`, `subtitle`, `icon` *icon*, `tone` *noticeTone*, `badge`, `note`, `muted` bool (rev 2+), `live` work·agent·needs (rev 2+) | — | `text`, `markdown`, `field`, `picker`, `toggle`, `button`, `notice`, `row`, `step`, `badge` |
| `connection` | the line that says what a conversation is connected to, above its transcript; a tap is the tile's to answer (its scope panel) | `connected`, `not`, `model`, `private` bool, `label`, `disabled` bool | `tap`, `model` | — |
| `request` (rev 3) | an approval request of the person's workspace agent, by id. THE APP draws it — what waits, for which tile, what came of it, and Review… — from xbind's own reading of the request, and presents its own sheet; a tile names the id and nothing else | `id`, `kind` call·session·template·changeset, `dock` bool (rev 2+), `more` number (rev 2+), `busy` bool (rev 2+), `docked` bool (rev 2+), `muted` bool (rev 3+) | — | — |
| `session` (rev 2) | a tile agent's session, by id. THE APP draws it — the tile, the coding agent, its status and last line — from xbind's session directory; Open (Answer when it waits for the person) goes to the app's own agent screen | `id`, `tile`, `muted` bool (rev 2+) | — | — |

- `transcript` `anchor`: the key of a child (its key=, or its wire key): the view opens at it, and it keeps its place on screen when children are inserted or trimmed around it (a transcript stops following its end meanwhile).
- `transcript` `scrollTo`: scroll to a child by key, or to `start`/`end`, whenever the value changes — the first value is where the view starts, not a jump (text after a # is ignored: `end#3` jumps again).
- `transcript` `empty`: what a transcript with no children shows: a heading, a sentence, short titled lists, and suggestions (each a kind in small caps and a line) that report `suggestion` — fill your composer with it.
- `transcript` `latest`: the reader is away from the end: a round button over the transcript's end, whose tap reports `latest`. For a tile that keeps a window of its rows; a `follow` transcript that holds all of them has the app's own.
- `steps` `title`: what it is at ("Reading 4 files"), afterwards what it was ("Worked for 2 min").
- `steps` `detail`: at the line's end, quieter ("12 steps").
- `steps` `at`: when it began: the app counts the time at the line's end while it is live.
- `steps` `live`: as `row` `live`, at the line's start.
- `steps` `tone`: of the line when something went wrong (danger) or was stopped (warn).
- `steps` `peek`: how many of its newest children show under the line while it is live and folded, 0 to 3 (default 1).
- `steps` `muted`: drawn quieter, as `toolcard` `muted`.
- `message` `tokens` is set by the runtime, never by a tile.
- `message` `muted`: drawn quieter: text in the secondary colours and a card without its fill, still readable (4.5:1) — a turn the agent now works from a summary of. A button keeps its own look.
- `message` `avatar`: whom another's message (`assistant`) is from, beside its bubble — it is drawn in one then; a sender's messages in a row show it once, by the last.
- `message` `status`: what became of the person's own message, a quiet word under it; `failed` offers Try again, which reports `retry`.
- `message` `quote`: what it answers, a line over its words; a tap reports `quote`.
- `message` `reactions`: under the bubble; a tap reports `react`.
- `message` `emojis`: the reactions a long press offers, at most 6; a choice reports `react`.
- `message` `links`: plain text: as `text` `links`.
- `message` `selectionMenu`: the tile's own items in the menu over selected text, before Copy (at most 4): "Quote", "Make a task". A choice reports `selection` with the words.
- `message` `highlights`: parts of the text marked as with a highlighter: what a search found, a passage somebody noted. Where two overlap the later is on top; at most 1,000 places.
- `message` `marks` is set by the runtime, never by a tile.
- `message` `meta`: a quiet word in the line under it, before the glyphs of `actions menu="foot"`: how long the answer took.
- `thinking` `muted`: drawn quieter: text in the secondary colours and a card without its fill, still readable (4.5:1) — a turn the agent now works from a summary of. A button keeps its own look.
- `toolcard` `muted`: drawn quieter: text in the secondary colours and a card without its fill, still readable (4.5:1) — a turn the agent now works from a summary of. A button keeps its own look.
- `toolcard` `live`: the live mark, beside the words that say the state and never instead of them: `work` a line that keeps moving along the top edge (work goes on for it), `agent` the same in the agents' colour (a coding agent works on it), `needs` a warning rule down the leading edge on the warning tint (it waits for the person).
- `toolcard` `style`: `line`: one line without a frame (its icon, its title on one line, `detail` at the end, its state as a glyph only where it runs or failed), as a step among `steps` is; it opens in place, its content stepped in under it. `chips` show once it is open.
- `toolcard` `detail`: at the end of a `line`, quieter: how long it took, how much came back.
- `approval` `icon`: before the title: what kind of thing it asks for.
- `approval` `code`: what would be run or written, as code: eight lines at most, a tap shows all of it.
- `question` `style`: `rows`: a property with choices (`enum`, `oneOf`) draws them as full-width rows, one tap each, instead of a menu; `form` (the default): as rev 1.
- `question` `other`: `{<choice property>: <string property>}`: that string property is the free text riding on the choices ("Something else": its `title` the label, its `description` the placeholder) — typing in it clears the choice, choosing clears it; it is not drawn as a field of its own.
- `question` `paged`: several questions: one a page ("1 of 2"), Back and Next at the bottom, submit on the last.
- `question` `submitLabel`: the submit button's words (default: Submit — Answer with `style="rows"`).
- `question` `skipLabel`: the skip button's words (default: Skip); skipping is never an answer.
- `plan` `numbered`: the entries are numbered steps.
- `plan` `tags`: a tag per entry, by position (what the step does or where it stands: "reads only", "asks you"); an item without `text` is no tag.
- `plan` `note`: a sentence under the entries.
- `plan` `meta`: a quiet line beside the title.
- `diff` `style`: `plain`: the patch alone on the screen itself, edge to edge, without a frame (a file of a change as a page to read).
- `diff` `wrap`: long lines go on under their own start; without it the patch scrolls sideways.
- `diff` `from`: the number of the patch's first line in the old file, with `to`: each line is numbered (as it is now; a line that went, as it was). For a patch without its @@ line; one that has it is numbered by that.
- `diff` `to`: the number of its first line in the new file.
- `dock` `tone`: a rule along its top edge in this tone (warn: it waits for the person).
- `composer` `context`: what the next message is about, as chips in the box ("About Orders"): a tap reports `context`, its remove button `remove-context`.
- `composer` `replies`: quick replies in a row above the box (they scroll sideways and stay with the keyboard down): a tap reports `reply`.
- `composer` `hint`: a quiet line under the box.
- `composer` `focus`: puts the caret in it, the keyboard up, whenever the value changes; a first value does so when it appears ("" or absent: no).
- `composer` `style`: `box`: one box over the transcript's end, and everything in it: chips and files, the text, and at its foot the +, the `toolbar`'s items (they scroll sideways), the mic and Send; nothing else under or beside it. While nobody writes in it and nothing is written it is one line, the controls beside the words. While `busy`, Stop stands before Send, which sends all the same: queue it, or pass it on. `bar` (the default): the parts beside and under the field.
- `composer` `dictate`: a mic where Send is while the draft is empty: what is said becomes text on the device, by the app, and goes into the draft. The tile hears the words when the person has accepted them, as if typed, and never any sound.
- `card` `note`: a quiet sentence above the buttons.
- `card` `muted`: drawn quieter: text in the secondary colours and a card without its fill, still readable (4.5:1) — a turn the agent now works from a summary of. A button keeps its own look.
- `card` `live`: the live mark, beside the words that say the state and never instead of them: `work` a line that keeps moving along the top edge (work goes on for it), `agent` the same in the agents' colour (a coding agent works on it), `needs` a warning rule down the leading edge on the warning tint (it waits for the person).
- `connection` `connected`: what is connected ("14 tiles in 3 orgs").
- `connection` `not`: what is not ("6 not connected"); absent: nothing is left out.
- `connection` `private`: the model is marked private.
- `connection` `label`: the whole line as one sentence, for VoiceOver.
- `request` `dock`: a screen's child, docked above its composer where the input is (D302): the app draws what waits there — compact, with Review… and a way to set it aside; while `busy`, shown the same with its Review… waiting (D381) — and it decides nothing by itself.
- `request` `more`: docked: how many more wait in the conversation besides it.
- `request` `busy`: docked: the turn that filed it is still running (an earlier turn's filing never carries it) — the app shows it with Review… disabled under xbin's line why and when ("Available when your agent finishes its turn", D381), alive once `busy` is gone, a moment later; an app from before D381 shows its quiet form.
- `request` `docked`: in a transcript: this is the request docked above the composer — the app draws it as a quiet line with no button of its own (the dock is where it is reviewed).
- `request` `muted`: drawn quieter, as `card`'s `muted`: a decided card of a turn the agent now works from a summary of — no fill, its words in the secondary colours, its button and status colours as ever. One that still waits for the person is never quieted.
- `session` `tile`: the tile it runs in (named while the session is being looked up).
- `session` `muted`: drawn quieter, as `card`'s `muted`: a decided card of a turn the agent now works from a summary of — no fill, its words in the secondary colours, its button and status colours as ever. One that still waits for the person is never quieted.
<!-- /generated:prims-chat -->

### The workspace agent's nodes

Four primitives and the revisions above came with the workspace agent in
the app (D233; [workspace-agent.md](/docs/workspace-agent.md)). Two of them
are ordinary and any tile may use them; two are **placed by a tile and drawn
by the app**.

- **`card`** is a card of your own in a transcript (or anywhere): a `title`
  with an `icon` and a `badge`, a `subtitle`, then its children one under
  another — `text`, `markdown`, `field`, `picker`, `toggle`, `notice`,
  `row`, `step`, `badge` — a quiet `note`, and its `button` children in a
  row at the bottom. `tone` marks it (`warn` and `danger` for something
  refused or failed, `ok` for a result, `accent` for the one that waits for
  the person). An editable brief, a redirect with two ways forward, a
  report with its next steps are all cards.
- **`connection`** is the line above a transcript that says what the
  conversation is connected to: `connected` ("14 tiles in 3 orgs"), `not`
  ("6 not connected" — leave it out when nothing is), the `model`, with
  `private` when it is one; `label` is the whole line as one sentence for
  VoiceOver. `@tap` is yours to answer — a sheet of your own that says why
  for each — and `@model` is the model segment's own tap, when you listen
  to it.
- **`request`** is an approval request of the person's workspace agent, and
  **`session`** a tile agent's session. A tile names them **by id** —
  `<request id=… kind="call|session|template|changeset"/>`, `<session id=…
  tile=…/>` — and says nothing else: the app reads the request
  (`GET /api/xbin/delegate/requests/<id>`, or the change set) and the
  session directory itself, with the person's own session, and draws what
  waits, for which tile, what came of it, and the one button. Review… opens
  the app's own approval sheet (decided as on the web's — a start's sign-in
  as its warning, Ask for changes…, several at once from Needs you:
  [workspace-agent.md](/docs/workspace-agent.md) §In the xbin app); Open (Answer, when the session waits for the
  person) the app's own agent screen — which, for a session the agent
  started that waits for its person's sign-in, says so and offers their
  saved sign-in (D267). A request of a kind the enum doesn't list — an end
  of the person's sessions (D321) — is placed with `kind="call"`: the app
  reads its kind from xbind and draws it as what it is. Beside xbind's
  reading, the app reads the workspace agent's own record of the card (its
  backend's `GET /ws/sessions/{id}/cards`, found by xbind's id; D325): what
  came of an end, and whether its person dismissed a decided plan's failure
  mark — **Dismiss** is the app's, on that card. **A tile's tree cannot describe a
  grant**: these two take no text, no state and no children, an id that
  isn't the person's draws nothing, and the app draws them only for the tile
  it shows as the person's workspace agent — anywhere else they are an inert
  line. Previews draw a placeholder that says so.
- **A docked `request`** (`request` rev 2, D302): placed as a child of the
  `screen`, before its `composer`, with `dock` — `<request id=… kind=… dock
  more=${n} busy/>` — it docks above the composer, where the input is: the
  approval that waits in the conversation, drawn by the app compact (what
  waits, as the transcript's card words it, and **Review…**, its own sheet),
  with **Not now**, which sets it aside to a quiet line and declines
  nothing. While `busy` — the turn that filed it is still running; the
  view says it only of that turn's filings — it is shown the same, from
  the moment it is filed, its **Review…** disabled in its place under
  xbin's line "Available when your agent finishes its turn" (D381) and
  without "Or tell your agent…" — alive by itself once `busy` is gone, a
  moment later. `more` says how many more
  wait there — the app shows no more than its own reading of what waits for
  the person holds. It approves nothing: the sheet does, with its guards.
  Its card in the transcript carries `docked` meanwhile — `<request id=…
  kind=… docked/>` — and the app draws that one as a quiet line, the shield,
  "Waiting for your approval" and what waits, with no button of its own:
  the dock right below is where it is reviewed. An app before rev 2 has
  neither: name them only when `xbin.native.supports('request', 2)` (the
  full card in the transcript is the way there otherwise).
- **A quieter row** (`muted`, rev 2 of `message`, `thinking`, `toolcard` and
  `card`, D324): a turn the agent no longer works from verbatim — a compaction
  summarised it — but the person still reads. The app draws it quieter, never
  faded: the text colour becomes the muted one and the muted one the subtle
  one (both 4.5:1 or more on the panel and the canvas in either
  appearance), a person's bubble and a card lose their fill and keep their
  edge, a status colour stays (its word says it too) and a button keeps its
  own look. What still waits for the person is never muted. The two cards
  the app draws itself take it too — `muted` on `request` (rev 3) and
  `session` (rev 2): a decided request or a tile agent's card set in a
  summarised turn is drawn as quietly as the rows around it (no fill, its
  words in the secondary colours, its button and status colours as ever);
  one that still waits is drawn in full whatever the prop says.
- **The live mark** (`live`, rev 2 of `card` and `toolcard`, D324): the
  workspace's one look for "work is going on for this" — `work`, a 2-point
  line that keeps moving along the top edge in the accent; `agent`, the
  same in the agents' colour, for a coding agent's work — and for "this
  waits for you" — `needs`, a 2-point warning rule down the leading edge on
  the warning's tint. It is the web's `.bx-working` and `.bx-needs-you`
  (D313), and the app's own cards wear the same (a request that waits, a
  tile agent at work or waiting, the docked request). Under Reduce Motion
  the line stands still; VoiceOver doesn't read the mark — **say the state
  in words as well**, the mark only goes beside them.

**The agent bridge.** For that one tile the app lists the wire feature
`agent` (`xbin.native.supports('agent')`), and two calls exist — the native
form of the messages a workspace agent's page exchanges with xbin's chrome
([protocol/delegation.md](/docs/protocol/delegation.md) §The chrome):

```js
// ask the app's chrome to show something of its own, by id
await xbin.native.agent({ type: 'xbin:agent-open-request', id });       // an approval
await xbin.native.agent({ type: 'xbin:agent-open-changeset', id });     // an admin change set
await xbin.native.agent({ type: 'xbin:open-session', session, tile });  // one of the person's sessions
await xbin.native.agent({ type: 'xbin:agent-open', view: 'approvals' }); // needs | approvals | activity
// the conversation on screen (its run id), for the app's own Diagnose context (D355), and the debugger itself
await xbin.native.agent({ type: 'xbin:agent-waits', ids: [], busy: false, draft: false, run });
await xbin.native.agent({ type: 'xbin:agent-trace', run, at, view });     // or {session}: a tile agent's
// …and hear what the chrome says: what the agent was opened about
xbin.native.on('agent', (m) => { if (m.type === 'xbin:agent-context') about = m.tile ?? m.screen; });
// …and which of the view's own screens the app's menu asks for (supports('agent.menu'), D412)
xbin.native.on('agent', (m) => { if (m.type === 'xbin:agent-show') show(m.view); }); // notebook | can
```

An app that lists `agent.menu` too (D412) has the agent's one ⋯ and its
Approvals in the bar itself: the view draws no menu there, gives its screen a
title that switches the session (`@title`) and puts what the session uses in
the composer's own `toolbar`.


`agent()` resolves `true` when the app showed it and `false` when it had
nothing to show (an id that isn't the person's); it rejects in an app, or
for a tile, without the feature. It can only ask: the app reads whatever it
then shows from xbind, and no message approves, denies, resumes or changes
a preference — or opens Preferences, where the agent's reach widens: only
views that change nothing open for a message. A new session's `draft`
(`session: "new"`) is shown labelled as the view's suggestion, never as the
person's own words, and waits unsent. Of `xbin:agent-waits` the app reads
only `run` — the conversation its menu's **Diagnose context** opens on, the
view's own page in debug mode (`#debug&trace=<run>`) full screen; what waits
it reads from xbind itself. `xbin:agent-trace` only shows: a conversation's
debugger (`run`), or xbind's on a tile agent's session (`session`).

**For that one tile, the composer** (D241) labels its `replies` "Suggested
by your agent: tap to edit, then send" (fill the composer on `@reply`;
never send from it — the workspace agent's own view does exactly that), and
has the app's mic without asking for it (any other tile's asks: `dictate`).
The notifications, their lock-screen actions and the Live Activity are the
app's and xbind's alone ([workspace-agent.md](/docs/workspace-agent.md)
§When the app is not open): no message or node of a tile makes one, and a
notification's Reply reaches the conversation as the person's message. What
the agent files in the middle of its turn is notified when that turn ends
(D383) — the view's `busy` and Needs you hold it from filing on, as before;
a push that comes for a thing decided or withdrawn meanwhile is not sent at
all.

**Older apps.** An app released before these shows your web page as soon as
the tree uses one of them (§Fallback, versions and older apps), so branch
with `supports()` and draw the older way:

| New | Ask | Without it |
|---|---|---|
| `request` | `supports('request')` | a `notice`: "Something waits for your approval. Update the app to review it." |
| `session` | `supports('session')` | a `notice` with the tile's name |
| `card` | `supports('card')` | `markdown` and `button`s (a composer's chips) |
| `connection` | `supports('connection')` | a `toolbar` `badge` with the line |
| `question` rev 2 | `supports('question', 2)` | rev 1: the choices as a menu, "Something else" as a field of its own |
| `plan` rev 2 | `supports('plan', 2)` | rev 1: the tag written into the entry's text |
| `composer` rev 2 | `supports('composer', 2)` | chips and quick replies as child `button`s |
| `transcript` rev 3 `empty` | `supports('transcript', 3)` | an `empty` node and `button`s beside the transcript |
| `muted` (D324) | `supports('message', 2)` (and `thinking`, `toolcard`, `card` at 2) | leave the quieter rows out, or draw them plain — the workspace agent's view keeps the summarised turns only where the app draws them quieter |
| `request` `muted`, `session` `muted` | `supports('request', 3)` / `supports('session', 2)` | leave it off: the card is drawn at full emphasis |
| `live` (D324) | `supports('card', 2)` / `supports('toolcard', 2)` | no mark: the words alone |
| `composer` rev 3 `toolbar` (D412) | `supports('composer', 3)` | the `connection` line, or bar buttons |
| `screen` rev 3 `@title` (D412) | `supports('screen', 3)` | a bar button that opens the list |
| the app's own ⋯ (D412) | `supports('agent.menu')` | the view's own `menu` in its bar |

Each of these is sent only when it is set: a `muted` of `false` or an absent
`live` is no prop at all (`muted=${on || nothing}`), so a tree that never
quiets a row validates on an older app.

### Escape hatches

- **`terminal`**: `src` is a WebSocket path of your own backend's pty
  endpoint speaking the `/ws/term` framing (binary data both ways,
  `{"op":"resize","cols","rows"}` from the app — first on every connect —
  [protocol/terminals.md](/docs/protocol/terminals.md) §The terminal wire). When the pty ends, send
  `{"op":"exit"}` or close the socket cleanly (a close frame with code
  1000, or none): the terminal shows it ended and the user may reconnect.
  A relative `src` is under `/api/<self>/`; like an upload target it must
  be your own. It connects as your tile (your frame token as `?frame=`,
  through xbind's proxy); the user's own xbind terminal is the app's, never
  a tile element. Alone in a `scroll` screen — or under one `picker` of the
  style `chips`, its tabs — it takes the whole screen and is typed into where
  it is, with the terminal's keys over the keyboard; beside anything else the
  app shows it as live output and opens it larger, with the keyboard, when
  tapped (an app before 2026-12-26: everywhere). Any other close (a drop, 1001,
  an error code) reconnects with backoff, keeping the screen (whether a new socket is the same shell
  is your backend's call); the backoff starts over only after a socket
  stayed open 5 s, so a backend that keeps closing new sockets at once is
  given up on after six tries.
  Previews draw a placeholder.
- **`canvas`**: a web view inside the native screen — `src` a page of your
  own tile (relative, or your own `/c/<self>/…`; loaded like your web page:
  your frame token, your sandbox, `xbin.dialog`, `alert`/`confirm`/`prompt`
  and downloads as on your web page) or `html`, static markup
  that runs no scripts and loads nothing — the app shows it under a CSP
  that allows only inline styles and `data:` images and fonts (with
  `images="web"`, rev 3, pictures from https too), and follows
  no link; its page is transparent over the screen, in the light or dark
  default colours (`color-scheme: light dark`), so give anything that
  needs a background its own (`bx preview --native` draws it the same
  way); `height` sizes it, or `fit` (rev 3) its own page: an HTML letter
  among native rows ([native-patterns.md §A letter](/docs/native-patterns.md#a-letter-in-html)).
  It is the one drawing escape:
  use it for the one chart the vocabulary cannot express, or a document to
  read (below), not for the whole UI. A tile whose UI is its web page and
  which has a card needs no canvas wrapper since D350's second round (a
  card entry stands alone, §Mobile screens); one that wraps its page in
  `<canvas src="index.html" fill/>` keeps working.

<!-- generated:prims-escape (node hack/native-docs.mjs --write) -->
| Primitive | What | Props | Events | Children |
|---|---|---|---|---|
| `terminal` | a terminal on the tile's own pty WebSocket (tile-relative). Alone in a `scroll` screen (or under one line of `chips`: its tabs) it takes the whole of it and is typed into where it is, its keys over the keyboard; among other things it is a box that shows, and a tap opens it large | `src`, `title` | — | — |
| `canvas` (rev 3) | a WebView island: a tile page (src) or static no-script html | `src`, `html`, `height` *height*, `fill` bool (rev 2+), `zoom` number (rev 2+), `fit` bool (rev 3+), `images` none·web (rev 3+), `selectionMenu` [{id, label, icon}] (rev 3+) | `selection` {id, text} (rev 3+), `link` {href} (rev 2+) | — |

- `canvas` `fill`: the island takes the rest of the screen (a document reader): its own page scrolls and pinch-zooms, and a `scroll` screen holding it no longer scrolls around it; `height` is ignored.
- `canvas` `zoom`: the page's zoom, 1 = 100 % (0.5 to 3): its text and layout scale and reflow as a browser's zoom does; pinch zoom magnifies on top of it.
- `canvas` `fit`: the island is as tall as its page (up to 20,000 pt, then it scrolls) and a page wider than the screen is scaled down to it, so an original letter lies in the screen among the rest; `height` is what an older app draws, and what stands until the page is measured.
- `canvas` `images`: `html`: `web` loads pictures from https addresses too, without cookies or a referrer. Whoever serves one learns that it was opened, and from where: ask first.
- `canvas` `selectionMenu`: the tile's own items in the menu over selected text, before Copy (at most 4): "Quote", "Make a task". A choice reports `selection` with the words.
<!-- /generated:prims-escape -->

### Navigation, search and scrolling (rev 2)

Revision 2 of `screen`, `toolbar`, `list`, `actions`, `sheet`, `split`,
`menu` and `transcript` (D189) is what a list-first app needs. Each item
below is new in rev 2: an app with rev 1 shows the tile's web page when the
tree uses it, so branch on `xbin.native.supports('split', 2)` (and so on)
to keep a rev-1 tree for older apps.

- **A split that collapses.** Give `split` a `detail` (even `false`): on a
  tablet both columns show; on a phone the list is the root of a stack and
  the detail is pushed over it while `detail` is true. Back (the button,
  the edge swipe) reports `close` and the detail is gone at once (`detail`
  is controlled). `columns="detail"` hides the list on a tablet behind the
  bar's sidebar button (`all` and `auto`, the default, show both); the
  user's toggle reports `columns {value}`. A `split` without `detail`
  stacks its two panes on a phone, as in rev 1.

  ```js
  html`<split detail=${open != null} @close=${() => { open = null; paint(); }}>
    <screen title="Tickets" style="list">…rows whose @tap sets open…</screen>
    <screen title=${ticket.subject}>…</screen>
  </split>`
  ```
- **Toolbars by place.** `toolbar place="leading"` puts its items at the
  bar's leading end (after Back), `bottom` in a bottom toolbar, `trailing`
  (the default) where they always were. A screen may have one of each.
- **Swipes and submenus.** A row may have two `actions`: `edge="leading"`
  swipes in from the leading edge, `trailing` (the default) from the
  trailing one; `full` lets a full swipe run its first button. A `menu`
  inside a `menu` is a submenu.
- **Refresh that ends when you say.** A screen that binds `refreshing`
  keeps the pull-to-refresh spinner up after `refresh` until you set it
  `false` (at most 60 s); set it `true` in the handler and `false` when the
  reload lands. Without it the spinner ends after a moment, as before.
- **Search.** The return key reports `submit {value}`; `scopes`
  (`[{value, label}]`, the selected one in `scope`, reported by `scope
  {value}`) show under the field while searching; `suggestions`
  (`[{value, label, icon}]`) list under it while it has focus — choosing
  one sets the query and submits it.
- **Sheets.** `detents="full"` covers the whole screen (no swipe to
  dismiss: give it a Cancel). A `sheet` inside a `sheet` presents over it.
- **Scrolling long lists and transcripts.** `anchor` names a child by its
  `key=`: the view opens at it and keeps it in place while children are
  inserted or trimmed around it (a `follow` transcript stops sticking to
  its end meanwhile). `scrollTo` jumps to a child, `start` or `end` each
  time it changes — its first value is where the view starts, not a jump;
  anything after a `#` only makes a new value, so `end#${n}` jumps again.
  `edge {edge, at}` reports the start or the end coming into (`at: true`)
  or out of view — enough for a "↓ 3 new" button:

  ```js
  html`<transcript follow anchor=${firstUnread} scrollTo=${`end#${jumps}`}
      @edge=${(e) => { if (e.edge === 'end') { atEnd = e.at; paint(); } }}>…</transcript>
    ${!atEnd && unseen ? html`<button @tap=${() => { jumps++; paint(); }}>${`${unseen} new`}</button>` : nothing}`
  ```

### A document to read (canvas rev 2, split rev 3)

Revision 2 of `canvas` and revision 3 of `split` (D208) make a document — a
report, an HTML page your tile made — something to read on a phone and to
keep beside its conversation on a tablet. Branch on
`xbin.native.supports('canvas', 2)` and `supports('split', 3)`: an older app
shows your web page when the tree uses them.

- **`fill`.** The island takes the rest of the screen instead of a `height`:
  a `scroll` screen holding it no longer scrolls — its other children (a
  notice, say) sit above the island, which runs to the screen's edges — and
  the page scrolls and pinch-zooms itself. Give the screen a bottom
  `toolbar` for page controls.
- **`zoom`.** The page's zoom, 1 = 100 %, from 0.5 to 3: its text and layout
  scale and reflow as a browser's zoom does, and the reader stays at their
  place in the page. Pinch zoom magnifies on top
  of it. Wire − and + buttons to it; for an app before rev 2, scaling the
  markup (`html{zoom:1.25}` in its style) does the same with a reload.
- **`@link {href}`** on an `html` island. A tapped link still never
  navigates; with a listener your code gets its `href` — a URL with a scheme
  as it is, anything else relative to the page and resolved as a browser
  resolves it (`./out/../a.pdf` → `a.pdf`, `my report.pdf` →
  `my%20report.pdf`, `#top`). Do something your own with it: share one of
  your files (`xbin.native.share({file})`), open a screen. Remove the hrefs
  you don't handle from the markup — a link the user taps that does nothing
  is a dead end.
- **`split halves`.** On a regular width the two columns share it equally —
  a document beside the conversation it belongs to, which stays live in the
  other half — instead of a list column beside the detail (the second keeps
  at least 480 points: on an iPad in portrait it gets a little more); on an open
  iPhone Duo one column each side of the hinge (app builds made with the
  iOS 27.1 SDK or later; an earlier build lays them out as an iPad does). The person drags the bar
  between them to any other ratio (each side keeps at least 280 points;
  the tile isn't told). The bar's sidebar button
  hides the first column, as for a list (`columns`). Compact, it collapses
  like any rev-2 split: the document pushed over the conversation, Back
  reporting `close`. Keep `halves` for a document and its conversation:
  everywhere else a transcript keeps the screen to itself.

```js
const reader = xbin.native.supports('canvas', 2);
html`<split halves detail=${open} @close=${() => { open = false; paint(); }}>
  <screen title="Q3 review">…the transcript and the composer…</screen>
  <screen title="q3-report.html" style="scroll">
    <toolbar place="bottom">
      <button icon="minus" @tap=${() => setZoom(zoom / 1.25)}>Zoom out</button>
      <button icon="plus" @tap=${() => setZoom(zoom * 1.25)}>Zoom in</button>
    </toolbar>
    ${reader ? html`<canvas html=${doc} fill zoom=${zoom} @link=${(e) => shareFile(e.href)}/>`
             : html`<canvas html=${doc} height="xl"/>`}
  </screen>
</split>`
```

## Tokens

Tiles name roles, never raw values: a `tone`, a type role, a gap, a height.
Each renderer maps them to Base Two (D184, D185), the workspace's own look:
Concrete Day and Concrete Night, the cobalt accent (periwinkle in dark),
ok, warn and danger in their status colours, square corners (2 pt) on
cards, badges and buttons. The app draws them with Dynamic Type, so every
native tile follows the person's light/dark setting (their theme in the
workspace, else the phone's) and text size: body and controls in the
system font, `largeTitle` in Atkinson Hyperlegible Next 800, `mono` in
Atkinson Hyperlegible Mono (D305), the `terminal` primitive dark in both
appearances, in the same mono with JetBrains Mono for the characters it
lacks (arrows, symbols, Greek, Cyrillic). The reference
renderer draws the same table (`web/xb/render-theme.js`), so a preview
shows what the phone draws. Padding, radii and elevation belong to the
renderer.
`bx lint --native` flags raw colours (`tone="#f00"`, `rgb(…)`).

<!-- generated:tokens (node hack/native-docs.mjs --write) -->
| Token set | Values | What | Used by |
|---|---|---|---|
| `tone` | `muted`, `accent`, `ok`, `warn`, `danger` | a semantic colour; the renderer picks the shade for text, icons or fills | `separator tone`, `row tone`, `row avatar.tone`, `row badgeTone`, `row marks[].tone`, `row chips[].tone`, `text tone`, `text highlights[].tone`, `markdown highlights[].tone`, `map markers[].tone`, `icon tone`, `badge tone`, `button gauge.tone`, `button tone`, `field suggestions[].avatar.tone`, `field days[].tone`, `tokenfield value[].avatar.tone`, `tokenfield value[].tone`, `tokenfield suggestions[].avatar.tone`, `picker options[].tone`, `steps tone`, `message avatar.tone`, `message highlights[].tone`, `toolcard chips[].tone`, `plan tags[].tone`, `step tone`, `dock tone`, `composer context[].tone`, `group tone`, `stat valueTone`, `stat deltaTone`, `kv rows[].tone`, `agenda rows[].tone`, `meter tone`, `time tone`, `avatar tone` |
| `noticeTone` | `info`, `muted`, `accent`, `ok`, `warn`, `danger` | `tone` plus `info`, a neutral banner | `notice tone`, `card tone` |
| `type` | `largeTitle`, `title`, `title2`, `title3`, `headline`, `body`, `callout`, `subheadline`, `footnote`, `caption`, `caption2`, `mono` | a type role (Dynamic Type text styles on iOS, so text scales with the user's setting) | `text style`, `time style` |
| `gap` | `none` 0, `xs` 4, `s` 8, `m` 12, `l` 16, `xl` 24, `xxl` 32 | the space between a stack's children | `stack gap`, `grid gap` |
| `height` | `xs` 48, `s` 96, `m` 160, `l` 240, `xl` 360 | the height of an image, chart or canvas | `pager height`, `image height`, `map height`, `chart height`, `canvas height` |
| `icon` | 145 names (Icons below) | a curated icon name; an unknown one draws a neutral placeholder | `screen suggestions[].icon`, `screen searchTokens[].icon`, `row icon`, `row marks[].icon`, `tab icon`, `text selectionMenu[].icon`, `markdown selectionMenu[].icon`, `map markers[].icon`, `icon name`, `empty icon`, `button icon`, `field suggestions[].icon`, `tokenfield value[].icon`, `tokenfield suggestions[].icon`, `picker options[].icon`, `menu icon`, `message selectionMenu[].icon`, `toolcard icon`, `approval icon`, `plan tags[].icon`, `composer context[].icon`, `card icon`, `canvas selectionMenu[].icon` |
<!-- /generated:tokens -->

`tone` means: `muted` secondary, `accent` the accent (cobalt; periwinkle in dark), `ok` success,
`warn` needs attention, `danger` failure or destructive. Gap and height
values are points (the reference renderer draws them as px).

### Icons

<!-- generated:icons (node hack/native-docs.mjs --write) -->
| Name | SF Symbol | Name | SF Symbol | Name | SF Symbol |
|---|---|---|---|---|---|
| `plus` | `plus` | `minus` | `minus` | `check` | `checkmark` |
| `xmark` | `xmark` | `copy` | `doc.on.doc` | `share` | `square.and.arrow.up` |
| `refresh` | `arrow.clockwise` | `gear` | `gearshape` | `terminal` | `apple.terminal` |
| `box` | `shippingbox` | `key` | `key` | `lock` | `lock` |
| `unlock` | `lock.open` | `globe` | `globe` | `shield` | `checkmark.shield` |
| `bolt` | `bolt` | `clock` | `clock` | `chart` | `chart.xyaxis.line` |
| `link` | `link` | `paperclip` | `paperclip` | `send` | `arrow.up.circle.fill` |
| `stop` | `stop.circle.fill` | `play` | `play.fill` | `pause` | `pause.fill` |
| `sparkles` | `sparkles` | `wrench` | `wrench.and.screwdriver` | `warning` | `exclamationmark.triangle` |
| `trash` | `trash` | `list` | `list.bullet` | `ellipsis` | `ellipsis` |
| `search` | `magnifyingglass` | `filter` | `line.3.horizontal.decrease` | `pencil` | `pencil` |
| `folder` | `folder` | `file` | `doc` | `doc` | `doc.text` |
| `photo` | `photo` | `bell` | `bell` | `person` | `person` |
| `people` | `person.2` | `star` | `star` | `heart` | `heart` |
| `pin` | `pin` | `archive` | `archivebox` | `tag` | `tag` |
| `calendar` | `calendar` | `mail` | `envelope` | `chat` | `bubble.left` |
| `info` | `info.circle` | `question` | `questionmark.circle` | `error` | `xmark.octagon` |
| `home` | `house` | `download` | `arrow.down.circle` | `upload` | `arrow.up.circle` |
| `cloud` | `cloud` | `server` | `server.rack` | `database` | `cylinder` |
| `cpu` | `cpu` | `network` | `network` | `code` | `chevron.left.forwardslash.chevron.right` |
| `branch` | `arrow.triangle.branch` | `eye` | `eye` | `eye-slash` | `eye.slash` |
| `external` | `arrow.up.right.square` | `back` | `chevron.left` | `forward` | `chevron.right` |
| `expand` | `chevron.down` | `collapse` | `chevron.up` | `power` | `power` |
| `sun` | `sun.max` | `moon` | `moon` | `agent` | `person.crop.circle.badge.checkmark` |
| `square` | `square` | `check-square` | `checkmark.square.fill` | `minus-square` | `minus.square.fill` |
| `plug` | `powerplug` | `hand` | `hand.raised` | `inbox` | `tray` |
| `compose` | `square.and.pencil` | `reply` | `arrowshape.turn.up.left` | `reply-all` | `arrowshape.turn.up.left.2` |
| `forward-mail` | `arrowshape.turn.up.right` | `undo` | `arrow.uturn.backward` | `redo` | `arrow.uturn.forward` |
| `waiting` | `hourglass` | `bell-off` | `bell.slash` | `snooze` | `moon.zzz` |
| `mail-open` | `envelope.open` | `spam` | `xmark.bin` | `flag` | `flag` |
| `flag-fill` | `flag.fill` | `star-fill` | `star.fill` | `heart-fill` | `heart.fill` |
| `bookmark` | `bookmark` | `folder-plus` | `folder.badge.plus` | `person-plus` | `person.badge.plus` |
| `contact` | `person.crop.circle` | `at` | `at` | `hash` | `number` |
| `quote` | `text.quote` | `mic` | `mic` | `camera` | `camera` |
| `video` | `video` | `phone` | `phone` | `location` | `mappin.and.ellipse` |
| `map` | `map` | `print` | `printer` | `scan` | `doc.viewfinder` |
| `qr` | `qrcode` | `save` | `square.and.arrow.down` | `history` | `clock.arrow.circlepath` |
| `timer` | `timer` | `calendar-plus` | `calendar.badge.plus` | `sliders` | `slider.horizontal.3` |
| `sort` | `arrow.up.arrow.down` | `grid` | `square.grid.2x2` | `sidebar` | `sidebar.leading` |
| `maximize` | `arrow.up.left.and.arrow.down.right` | `arrow-up` | `arrow.up` | `arrow-down` | `arrow.down` |
| `arrow-left` | `arrow.left` | `arrow-right` | `arrow.right` | `circle` | `circle` |
| `check-circle` | `checkmark.circle.fill` | `smile` | `face.smiling` | `thumbs-up` | `hand.thumbsup` |
| `thumbs-down` | `hand.thumbsdown` | `sound` | `speaker.wave.2` | `sound-off` | `speaker.slash` |
| `music` | `music.note` | `book` | `book` | `cart` | `cart` |
| `card` | `creditcard` | `gift` | `gift` | `ticket` | `ticket` |
| `briefcase` | `briefcase` | `building` | `building.2` | `car` | `car` |
| `plane` | `airplane` | `bulb` | `lightbulb` | `flame` | `flame` |
| `bold` | `bold` | `italic` | `italic` | `list-numbers` | `list.number` |
| `list-checks` | `checklist` |  |  |  |  |
<!-- /generated:icons -->

### Feature flags

Some values need more than the primitive's revision. An app without the
flag cannot draw the value — the tile then shows its web page — so branch
on it:

```js
html`<chart kind=${xbin.native.supports('chart.area') ? 'area' : 'line'} series=${series}/>`
```

<!-- generated:features (node hack/native-docs.mjs --write) -->
| Feature | What needs it |
|---|---|
| `chart.area` | `<chart kind="area">` |
| `markdown.tables` | markdown tables; without it the runtime sends each table as a `code` block of its source |
| `chart.donut` | `<chart kind="donut">` |
| `chart.stackedBar` | `<chart kind="stackedBar">` |
| `action.link` | an `action` of the kind `link` (an https page outside the workspace, §Actions); the app lists it once its action runner opens links |
| `open.schemes` | `xbin.native.open` takes `http:`, `mailto:`, `tel:` and `sms:` addresses too, and a `link` action the last three |
<!-- /generated:features -->

More names answer `supports()` without being vocabulary features — they
are about the messages, not a primitive: `widget` (the app shows widgets,
§Widgets), `cards` (it shows them as the kit's cards, with their box,
§The control kit), `store` (it keeps `xbin.native.store`), `changed` (it
delivers the changed signal itself), `toast`, `undo`, `haptic`, `choose`,
`preview`, `contact`, `scan` and `addEvent` (the app does it when your code
asks, §`xbin.native`) and `agent` (the app shows this tile as the person's
workspace agent, §The workspace agent's nodes).

## Markdown

`<markdown source=${md}/>`, or `<message markdown text=${md}/>` in a
transcript. The runtime lexes the source with the vendored `marked` (GFM,
single newlines are line breaks) into a small, sanitized token tree the app
renders natively — web and iOS agree on what a document is:

- headings, paragraphs, lists (ordered, task lists), code blocks (with their
  language), block quotes, tables, rules; bold, italic, strikethrough,
  inline code, links and line breaks;
- **raw HTML is dropped**, images show as the text `[image: alt]` and are
  never loaded, and links keep only `http:`, `https:` and `mailto:` targets
  (others become their text);
- tapping a link fires `@link {href}` when you listen; opening it outside
  the app takes `xbin.native.open(href)` and the `cap:open-links` grant;
- **streaming**: set `streaming` while text is being appended — the runtime
  re-lexes only the last block — and clear it when done (the final render is
  a full lex).

## Images

`<image src=… alt=…/>` (also `message files[].src`):

- `src` is a path on the workspace — relative to the tile directory
  (`icons/logo.png`) or your own API (`/api/${xbin.self}/thumbs/7`) — which
  the app loads **itself, with your frame token**, like `xbin.fetch`; or a
  `data:` image of at most 256 KiB. Serve remote images through your
  backend: an external URL is not a tile resource.
- Image bytes never cross the bridge between your code and the app.
- `aspect` `fit`·`fill`, `height` a token; `preview` opens a full-screen
  view on tap (Quick Look on iOS: zoom, share, save), and `@tap` fires as
  well when you listen.
- **Its box is there before the picture is**, and stays as it was when it
  comes, so nothing on the screen moves. With a `height` it is that tall and
  as wide as there is room. Without one, say the picture's own size, `w` and
  `h` in pixels: the box has its shape, as wide as there is room and never
  wider than `w` points. Without either it is a plate of 160 points, the
  picture fitted into it. A message's file takes `w` and `h` too; without
  them its thumbnail stays the size of its placeholder.
- **`low`** is a small copy of the picture, by `src`'s rules: it is drawn in
  the box, enlarged, until `src` is there and takes its place, and the
  `preview` opens with it. When `src` can't be loaded it stays, and says so.
  Give a phone small pictures: `src` a copy as wide as the box (at most 512
  pixels but for a picture opened large), and for one opened large `low` that
  copy and `src` the picture.
- `w`, `h` and `low` need `image` rev 2 (`native.supports('image', 2)`), a
  file's `w` and `h` `message` rev 3. They are soft: an older app does
  without them.

## Security rules

- **Your native UI runs as your tile.** Same frame token, grants and
  opaque-origin sandbox as `index.html`; the user's credential never reaches
  tile code. Trusted chrome (the shell, admin-approved `chrome: true`
  tiles) never gets a native UI; an unapproved `chrome: true` tile is
  sandboxed like any other and does.
- **No device APIs exist** for tiles: no camera, location, contacts, files,
  calendar, notifications. Where the user picks something (the composer's
  attachments, `contact`, `scan`, `addEvent`), the system's own screen does
  the picking, out of your code's reach, and your code gets the result —
  who was picked, one code's text, whether the entry was added — never the
  thing behind it. A composer's `dictate` is no microphone for you: the person
  taps the app's mic, the app turns what is said into text on the device and
  shows it, and your `@input` hears the words they accept. You aren't told that
  they spoke, nor anything they cancelled.
- **`text` is verbatim; markup comes only from `markdown`**, which is
  sanitized as above.
- **Secrets go in `field kind="secure"`**: the app never persists, logs or
  snapshots its value and clears it when it goes to the background. Every
  other prop is ordinary UI state — it shows up in previews, `bx native
  tree` output and diagnostics — and so does `saveState`: keep secrets out
  of both.
- **A tile cannot draw a grant.** An approval of a workspace agent's request
  is the app's own sheet, built from xbind's reading of the request and
  answered with the person's own session; a tile's tree can place a
  `request` by id and nothing more, and its runtime has no route to an
  approval (your frame token is refused by every route that decides, D233).
- **Leaving the app** (`xbin.native.open`, tapped links, a `link`
  action) takes the `cap:open-links` grant, as new tabs do on the web
  (ND11), and one rule for all of them (D420), checked in the runtime and
  again in the app: `https:`; `mailto:`, `tel:` and `sms:` in an app with
  `open.schemes`; `http:` for `open` and a letter's links, never a `link`
  action. Each ends in the system's own app, where the person sends, calls
  or doesn't. Every other scheme is refused, whatever its case and whatever
  blank it hides behind (`javascript:`, `data:`, `file:`, `xbin:`, another
  app's).
- **A draft can't carry what the person doesn't see** (D420). A `mailto:`
  has only `to`, `cc`, `bcc`, `subject`, `body` and `in-reply-to`, each
  once: no `attach`, no `from`; its addresses are plain (`ada@example.com`:
  a name beside one could say another), and a line break is allowed in the
  body alone, where it can't start a header of its own; 64 KiB at most. A
  number is digits, with a `+` before and `* # , ;` after the first: one
  that begins with `*` or `#` is a code to the operator (forwarding every
  call), refused. iOS asks before it dials, and never sends a message or a
  letter by itself.
- **A screen comes up only over your own** (D421, D422): `choose`,
  `preview`, `contact`, `scan` and `addEvent` reject unless your tile's
  screen is the one in front — not from its card, from behind another tile,
  over the switcher, over a sheet of the app's, and never over an approval
  of the workspace agent's; a toast is gone at once there. One at a time in
  the whole app; after three in a row with nothing touched in your tile the
  next is refused, so a tile can't hold the person in a loop. The words are
  drawn as they are, cut to a length, on one line, without characters that
  turn text around.
- **A scanned code of xbin's own stays the person's**: a link that adds a
  device, pairs one, invites or signs in is a credential. The scanner says
  so, hands your tile nothing, and goes on looking.
- **An undo is your own function**, by an id of your own runtime: after a
  reload the old ones do nothing, and an undo can't outlive your screen to
  be shaken out over another tile.
- **A `link` action leaves the app from a native card** (D350's second
  round) — what is new is the tap on a card, even a kept copy, rather than
  on your web page. The cases it is built against: a control whose words
  say one place and whose URL goes to another (the app names the host on
  the control — its glyph, VoiceOver's "opens github.com outside the app",
  the preview's tooltip — and the system browser shows the address); a URL
  that carries a password (refused: no user or password before the host),
  or that the app would open with the tile's or the person's credential
  (never: the system browser, no web view of the app's, no token); another
  scheme that runs code, reads files or drives another app (`javascript:`,
  `data:`, `file:`, an app scheme — refused; Mail, the phone and Messages
  only by their own rules above, and named on the control: “opens Mail”,
  “calls +48…”) or cleartext
  (`http:` refused); a host disguised by look-alike letters, a
  right-to-left override or a zero-width space (refused: ASCII hosts,
  punycode for others, no format characters); a URL long enough to hide
  its end (2048 characters at most). A kept copy's link goes where it
  pointed when it was kept, and the app checks the grant when it is tapped:
  a tile that lost `cap:open-links` opens nothing. A tile could already
  show the same link on its web page; it can't reach anything here it
  couldn't reach there.
- **Actions run only on your own paths** (D350): a call to your own API
  with your own credential, a page or file of your own — the app refuses
  any other, and the routes that decide refuse your credential anyway. An
  action decides nothing a person hasn't tapped.
- **`xbin.native.store` is no place for secrets**: plain data on the phone.
- **Images, files, sound and uploads** go to and from your own paths
  (`/c/<self>/…`, `/api/<self>/…`, not a nested tile's) with your frame token —
  the app refuses any other, and so does `bx preview --native`. The system's
  viewer shows markup (HTML, SVG, XML) as its text, and a link in a document
  leaves the app only with `cap:open-links`. A `canvas` with `html` runs no
  scripts and loads nothing — but pictures from https addresses where you set
  `images="web"`: no cookies, no referrer, nothing kept, and no script to send
  anything along; a `terminal` talks only to your own backend.

## Fallback, versions and older apps

The app shows the tile's **web page** instead, with a short banner and the
reason in the tile's report, when:

- `native.js` fails to load (a syntax error, a missing import);
- the first render throws (a later render that throws keeps the previous
  tree);
- the tree needs something this app lacks — a primitive, a prop newer than
  the app's revision of it (but a soft prop, which the runtime leaves out,
  §The vocabulary), a feature flag (an older app: "update the app for the
  native view");
- the runtime crashes again after the app restarted it once, the runtime
  document is refused (an HTTP error), or native views are switched off: by
  the user (the
  app's Settings), for the whole workspace by an admin (admin console →
  workspace → xbin app; `whoami` then says `native: {runtime: 0}`, see
  [elements.md](/docs/elements.md) §Native app UI — an app showing the
  workspace follows the switch at once), or for an app build with a known
  problem (the app's remote switch — so a bad app release falls back to web
  pages without an update).

Slowness is never a reason (D348, since the app's mobile screens): a tile
that hasn't drawn after about 6 s — 12 s while the app shows the tile's kept
copy — gets the "Still loading" bar described under `render()`, and the
person decides. A network failure (offline, a tunnel that can't come up)
keeps what the app has, with Retry, instead: the web page would fail the
same way. An app before D348 still falls back when no tree arrives within
5 s of the runtime document loading.

Shipped apps lag behind xbind by months. The vocabulary only grows
([compat.md](/docs/compat.md)): a new prop or event raises its primitive's
revision (as does a new enum value or a newly allowed child, marked *rev
2+* in the tables), a new value that needs app support may get a feature
flag. To use something new without dropping older apps to the web page,
branch on `xbin.native.supports(name, rev)` — `supports('split', 2)` before
a collapsing split, say. Keep `index.html` working — it is what
older apps, failures and every browser show — and check both.

**The web page on a phone.** In the app a tile's page is the whole screen,
not a card in a frame, so its viewport counts. A page with its own
`<meta name="viewport">` gets exactly that. A page without one — most
tiles: in the shell's frame it means nothing — is laid out at the
device's width, like a card as wide as the phone; when its content is
wider (a fixed-width table, a layout made for 1200 px, also content that
arrives within 10 s of `load`), the layout grows to the content's width, up
to 1280 px, fitted to the screen, and pinch zoom reads the detail. The app
does it by appending a `<meta name="viewport">` to such a page from its own
script, so the page sees one. To choose for yourself, set your own — for
a page made for phones, `width=device-width, initial-scale=1`. The page
starts right under the app's toolbar, and its background color (the
`<html>`/`<body>` background, else white) runs up behind the toolbar and the
status bar: a dark page gets a dark top, not a white strip.

## Performance

- Patches, not trees, cross to the app, and lists are lazy: re-render
  freely.
- Key lists with `repeat(items, keyFn, …)` so a changed list moves rows
  instead of rebuilding them.
- Keep props small. A list of thousands of rows is one screen of rows plus
  `@more` on a `list` (or `older` on a `transcript`) for the rest.
- Poll slower while `document.visibilityState` is `hidden`; the app may
  suspend a hidden tile's runtime and recreate it later — `saveState` what
  should survive (the open screen, the selected tab).
- Give images URLs, not `data:`; stream markdown with `streaming`.

## Checking it

An agent in a tile terminal cannot hold a phone. Three commands load the
tile's runtime document in headless Chromium — your code, identity and live
backend — and read what it renders ([bx.md §Native UIs](/docs/bx.md) has
every flag):

```sh
bx lint --native                                  # every native tile: errors, diagnostics, coverage
bx preview --native apps/x --out /tmp/x.png       # the reference renderer's picture — open it
bx preview --native apps/x --dark --large-text --out /tmp/x-dark.png
bx native tree apps/x                             # the tree JSON, cheapest to diff
bx preview --native apps/x --data fixture.json --out /tmp/x.png   # scripted data instead of the backend
bx native tree apps/x --widget --size wide        # the widget's tree (§Widgets)
bx preview --native apps/x --widget --out /tmp/x-card.png         # the widget's card
bx native tree apps/x --card 2x3                  # its card on a mobile screen (§Mobile screens)
bx preview --native apps/x --card 4x5 --out /tmp/x-4x5.png        # the card's body, in that box
bx preview --native apps/x --card 4xauto --width 820 --dark --out /tmp/x-ipad.png   # on an iPad
```

`--card <span>x<rows>` draws the card in the box of that many columns and
rows (1–8, or `auto`) of a phone's grid, or of a screen `--width` points
wide; the preview is the card's body (under the title bar the app draws),
and both say when what the card drew doesn't fit its box.

`bx lint --native` reports the runtime's diagnostics — `unknown-tag`,
`unknown-prop`, `unknown-event`, `bad-type`, `bad-token`, `bad-value`,
`bad-children`, `child-rule`, `duplicate-key`, `lit-template`,
`widget-tag`, `bad-action` (an error: the app would refuse that action), …
each with the template's file, line and tag (a finding about the widget
starts with `widget`) — plus uncaught errors, how long the first tree took,
the tree's and the widget's sizes and which app revision each primitive
needs. A tile with a `"mobile"` key has its card drawn at each size it
declares — the proposed `card` (else 2 × 3), its `min` and `max` — and
each box says whether the card's content fits at the default text size or
is clipped (`card 2x2  its content is 167 × 66 pt in a 167 × 52 pt
box…`); a tile without one has its widget rendered at both size classes.
Every `action` in the trees is checked as the app checks it, with the
workspace's tiles (a call into a nested tile's API is refused): a refused
one is an error naming the node; a `link` action in a tile without
`cap:open-links` is a warning (the app opens nothing for it). It also lints the card entry's imports,
warns about a part of `"mobile"` xbind left out, and reports the pack: its
files and size, what it skips (and why, and whether the card loads it), the
`import()` calls it couldn't follow, and — an error — a card entry the pack
doesn't hold (the app can't keep that card on the device).

In a browser, open `/c/<tile>/?native=1&preview=1` (add `&theme=dark`,
`&text=large`, or `&widget=small`/`&widget=wide` for the widget's card): the
reference renderer draws the tile's native UI there, and
it takes taps and typing. It is a preview of what the app draws, not a
pixel-exact one.

`&textScale=<n>` (D350's second round) plays a reader's text size: the
card's box says it and the box it grows to (`&text=large` alone is
xxxLarge's 23/17), and the reference draws its large type above 1.2.

`&card=<span>x<rows>` (rows a number or `auto`, D348) draws the widget as a
card of a mobile screen: the card's **body** — the box under the 28 pt
title bar, which the app draws — at the top left, its content inset 8 pt,
at the size §The grid and the card gives it on a phone (`&width=<pt>` for
another screen: 820 for an iPad). An `auto` card's box follows its
content. The widget is told the size class `small` for a span of 2 or
less, else `wide`. A tile that has drawn no widget 3 s after its first tree
has none: the box says so (the app shows its default card). The mobile
screen editor frames each live card this way, with the person's access as
`<bx-frame>` frames a tile, and hears from the frame what it drew —
`{type: "xbn:card", state: "widget" | "none" | "error", height}` posted to
its parent after each change (`height`: the body's content and inset, pt).

The preview plays the app's half of the control kit too (D350,
`/vendor/xb/preview-kit.js`): actions run as the app runs them (a call
through your own credential to your own API, `then: "refresh"`), the
store is in memory — `&store=<JSON object>` seeds it — `&now=<ISO time or
ms>` pins the clock a `time` reads, and `&kept=1` draws the trees as a kept
copy (actions run, handlers aren't asked). With `&widget=` and
`&card=<span>x<rows>` the card is drawn in its box.

What the app does when your code asks is played too (D421): a toast and a
choice are drawn, ⌘Z (or Ctrl+Z) runs the newest undo, and what would open
one of the phone's own screens is named in the strip at the foot and
answered from `&calls=<JSON object>` — `{"contact": [{"name": "Ada",
"value": "ada@example.com"}], "scan": {"text": "…", "format": "qr"}}` — or
as if the person had closed it. A composer's mic (`dictate`) hears
`{"dictate": "the words"}` there, one after another.

## Under the hood

- The runtime turns each render into a tree of nodes `{k, t, p, e, c}` — key,
  primitive, props, the events you listen to, children — and posts a `mount`,
  then `patch`es (`set`, `unset`, `events`, `insert`, `remove`, `move`); the
  app answers with events, visibility changes, frame ticks and call results.
  The exact contract, the vocabulary as JSON and the renderer fixtures live
  in the xbin repository under `native/`.
- A widget is the same kind of tree with `"target": "widget"` on its
  messages, sent only to an app whose `caps` list the `widget` feature; the
  app's events for it name that target. A card (D350) is the widget's tree
  for an app that also lists `cards`, with its box in `caps.card`.
- The kit's rules are plain modules both sides hold to: `/vendor/xb/actions.js`
  (what an action runs and what it refuses), `/vendor/xb/store-memory.js`
  (the store's limits), `/vendor/xb/kit-format.js` (relative times, the
  kit's clock, a `{time}` slot, initials, meters, steppers, sliders, the
  card's box at a text size), `/vendor/xb/controls-model.js` (a button's
  `shortcut`, a picker's sections and search, a pager's keys) — the app's Swift answers the same vectors
  (`native/spec/*-vectors.json` in the xbin repository), and both draw
  every card fixture to the heights of `native/spec/card-heights.json`.
- `/vendor/xb-native.js` also exports `createRuntime` (an independent runtime
  for tests), `attach` and `applyOps` (preview hosts), `boot` and `VOCAB`.
  `boot(entry, {screen})` boots a card entry first when the app injected
  `xbin.native.surface = 'card'` at document start, and imports the full
  entry on `xbn.open()`; otherwise it imports the entry as `boot(entry)`.
  The reference renderer is `/vendor/xb/render.js` (`<xb-view>`); it follows
  the app's look and is for previews and tests, not for tiles to import
  ([frontend-kit.md](/docs/frontend-kit.md)).
