# Mobile screens and native packs — the server's part

> Status: **live** (2026-12-16; D348, D349). P1 of the mobile-screens
> programme — the server, the SDK, the runtime's boot option, the docs —
> is built on branch `nx/mobile-server`. The app's new screens (P3), the
> control kit (P2) and the web editor (P4) are not; they build on the
> contract in `docs/native.md` (§Mobile screens, §Packs, §The changed
> signal), `docs/protocol/workspace.md` §Mobile screens, `docs/compat.md`.
> The owner has not yet confirmed the study's recommendations this follows;
> each is one place to change (named below). The decision log's entries
> are merged by the coordinator; these are the definitions the code cites.

- **D348 — Mobile screens are their own kind of screen, and every screen
  may carry an emoji** (2026-12-16). A mobile screen is a screen with
  `mode: "mobile"`, stored where screens live: a person's in their `layout`
  pref (parked, per-screen fields only, never alone in a layout, filed as
  `#mobile:<id>`), an org's as an org screen returned in a new
  `orgMobile` — never in `org`, the list every shell and app before draws.
  Each tile entry's placement is its `mobile` field `{i, span, rows}`. A
  web screen never becomes a mobile one or back (a mobile copy is made
  instead; one place: `broker.screenKindChangeAllowed`). Every screen may
  carry `icon`, one emoji (`broker.ValidScreenIcon`, `shell/modes.js`
  `screenIcon`; ≤ 32 bytes), meta like the name, never a revision. The
  manifest's new `"mobile"` key (card entry, proposed card size and range,
  inner screens, pack files) never a manifest error; `"native"` keeps its
  meaning. The runtime document boots the card entry first as `boot()`'s
  second argument for a runtime the app opened for a card; without one it
  is byte for byte as before. Rejected: a separate store for mobile screens
  (duplicates folders, sharing, drafts); converting a web screen in place
  (it would vanish from the web); a top-level layout key (an old shell's
  save drops it); an object under `"native"` (an older xbind would drop
  the tile's native UI).
- **D349 — Native code as content-addressed packs, and the changed
  signal** (2026-12-16). A pack is the tile's own files the runtime
  document loads, unchanged and unbundled, named by SHA-256: computed
  lazily in Go by following imports from the entries (static, export-from,
  literal and conditional-of-literal `import()`) plus `mobile.files`, with
  the document's import map; never at boot, upgrade or save, never by a
  walk; kept per (tile, deployment, code root, inputs, save generation).
  Limits 512 files, 8 MiB, 2 MiB a file — what passes one is listed as
  skipped and loads by URL. Served as `?native=pack`, files by `?h=`
  (immutable only when the bytes match; 409 "pack changed" otherwise, which
  also heals a pack a missed save left stale), `GET /native/packs` for a
  screen, and the `X-XBin-Native-Pack` header. Native-only files on save:
  the native entry (today's rule) and the card entry; nothing else.
  `POST /tile-changed` publishes `tile-changed` with an explicit audience
  (readers; a non-primary deployment's writers; the tile's own principals
  of that deployment; a partition's person alone), merged to one a second.
  The Go SDK gains `TileChanged` and `JSONETag`. Rejected: bundling or any
  rewrite (no JS build step; the one HTML transform); computing packs at
  save time (a walk on ceph); treating all pack files as native-only
  (a backend may read them).
