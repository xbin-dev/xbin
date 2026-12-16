# The native control kit — cards, actions, the store, paint from cache

> Status: **live** (2026-12-16; D350). P2 of the mobile-screens programme
> (plans/mobile-screens.md: D348, D349), built on branch `nx/mobile-kit`:
> the vocabulary, the runtime, the reference renderer, XbinCore's and
> XbinRenderer's halves, the fixtures and the docs. The app's screens,
> card chrome and loading rules (P3) are another branch's (`nx/mobile-app`)
> and wire these pieces; the web editor's `&card=` preview (P4) is
> `nx/mobile-web`'s. The contract is docs/native.md §The control kit and
> native/spec/tree.md §14–§17. The decision log's entry is merged by the
> coordinator; this is the definition the code cites.

- **D350 — The native control kit: cards of the kit, actions the app
  runs, ready(), the per-tile store** (2026-12-16). Tiles draw rich,
  interactive cards natively with one more vocabulary group, `kit`: `grid`
  (1–6 equal columns, a gap token), `group` (an inset panel, a title, a
  tone), `stat` (label, value, unit, delta in a tone, a trend arrow, a
  sparkline), `kv` (label/value rows, mono, a tone, an action each),
  `meter` (bar or ring of value/max), `time` (a moment the APP formats and
  keeps current: relative words, time, date, datetime), `avatar` (a picture
  or initials on a tint, three sizes, square corners), `stepper`, `slider`
  (controlled `value`, reported on change — a slider when the finger
  lifts), `skeleton` (the house grey loading look, never a spinner) — all
  rev 1. `button` rev 3 gains `style` (filled, tinted, bordered, plain) and
  `size` (s, m); `chart` gains `donut` and `stackedBar` behind the feature
  flags `chart.donut` and `chart.stackedBar`. **Actions**: `action` on
  `button` (rev 3), `row`, `toggle`, `picker` (rev 2) and the kit's
  tappable ones — exactly one of `{open: route}`, `{web: path}`, `{copy:
  text}`, `{share: {text, url, file}}`, `{call: {method, path, body,
  confirm, then}}` — run by THE APP without the tile's runtime, so a card
  drawn from a kept copy still responds; a call goes with the tile's own
  frame token ONLY to the tile's own API (the composer upload's
  `apiPath` rule: never another tile, never xbind's `/api/xbin/…`, so never
  a route that decides — which refuses that credential anyway), POST, PUT,
  PATCH or DELETE, a valued control's new value in the body as `value`; a
  JS handler for the same event wins while the runtime is live; a live
  runtime hears `@done {status, ok, body}`; `then: "refresh"` refreshes
  the card. **Cards** are the widget tree for an app listing the wire
  feature `cards`, with the card vocabulary (`vocab.json` `card`) and the
  box `xbin.native.card` = `{span, rows, cols, width, height}` (`caps.card`,
  `xbn.card`, `on('card')`), `cardState({state, text})` for the app's own
  loading/error/empty look, `meta({live})` for the title bar's live mark;
  larger text grows a card by whole rows. Without `cards` a widget keeps
  rev 1's list exactly (an old primitive outside it is dropped as before)
  and only a kit primitive the app doesn't know is unsupported — that app
  shows its standard card. **Paint from cache**: `xbin.native.ready()`
  (once, after the renders before it) lets an app showing a kept copy
  apply a runtime's trees off screen and adopt them by key at `ready`
  (XbinCore `TreeDiff`, `TreeStore.adopt`: an unchanged card changes
  nothing); `on('changed')` hears `tile-changed` from the app (wire feature
  `changed`) or the document's own event stream; `on('refresh')` hears a
  pull or an action's then. **The store**: `xbin.native.store` (`get`,
  `set`, `delete`, `keys`, async) through `{op:"call", what:"store"}` with
  the wire feature `store`, else the runtime's memory; 1–200-character
  keys, JSON values ≤ 1 MiB, 5 MiB a tile, 50 MiB a workspace (least
  recently used other tiles dropped), fixed numbers, never secrets; XbinCore
  `NativeTileStore` behind a `NativeStoreBackend` (memory, files); bx-kit's
  `cachedApi` / `peekCached` keep `{etag, body}` there. One spec, two
  renderers, held level by shared vectors (`native/spec/kit-vectors.json`,
  `action-vectors.json`, `store-vectors.json`), the fixtures (14 new, the
  vocabulary covered 910 of 910, an action's fields counted once anywhere)
  and the parity shots. `examples/counter-go` gains a card entry
  (`card.js`, imported by `native.js`) that exercises the whole kit against
  its Go backend (`/stats` under an ETag, `TileChanged` on every write).
  Rejected: an action language with conditions or chaining (a tile with
  logic keeps a runtime; actions are the kept copy's few verbs); actions
  reaching another tile or xbind (the credential is the tile's; nothing a
  card does may decide); a separate `card` primitive or a second card tree
  (the widget tree is the card: one authoring model, old tiles keep
  theirs); the wire feature named `card` (`supports('card')` already
  answers the chat family's primitive — it is `cards`); app-side free-space
  probing for the store (a privacy-manifest reason; fixed quotas instead);
  a timer-driven `time` re-render in the tile (the app keeps it current);
  a shimmer on `skeleton` (nothing to still for Reduce Motion); diffing in
  the runtime at `ready` (the app holds the kept copy; the runtime never
  saw it).
