# Maximized windows, the images an agent read, pretty by default, panes (D397–D400)

> Status: live (approved by the owner 2026-12-22, being built on `nx/batch4`)

The owner's request, 2026-12-22, verbatim: "shell - next to each tile X add a
maximize button which makes the window use the entire current canvas, showing
a switcher to other windows, consider also minimize; separate - when (any)
agent reads a .png (or any other image) clicking on the read line should show
a preview of the image, clicking into it a larger version that the agent has
seen; Next to 'Diagnose' button put a 'Recent Media' which is a gallery view
of the media the agent or (if reasonable to implement) its subagents have
read - this is useful to see and relate to what the agent is seeing (part of
show pretty? Also show-pretty should be on by default on read(etc) calls if
pretty formatting is small enough); UI visual guidelines and theme - audit
and propose fixes for visual language, among other things eg we could employ
very subtle gradients on big vertical/horizontal panes like menus to make each
more distinct." He approved the ten calls on windows and media ("Review looks
good"), then the eight on the visual language with pane colours he set himself
("Basically shades and soft gradient, bit softer on top bar … rest makes
sense, the ux debugging all seems as improvements").

## D397 — a window takes the whole canvas

- **Maximize** beside every window's close, and a double click on its title
  bar. The window covers the canvas's visible pane (`main`'s box), restyled in
  place: its frame is never moved in the DOM, so the tile's page, its scroll
  and a running chat stay. The other windows are hidden, not unmounted.
- **The switcher** takes the place of the maximized window's name: the
  screen's windows, tile order, each its icon and name (its state square only
  when it is not healthy, its badge, its needs-you mark), the shown one
  selected. No height is added. Too many: they shrink to icons, then scroll.
- **View state of this browser tab**, per screen, in sessionStorage; never the
  layout. A shared screen's reader may maximize; nobody else's screen moves.
  A maximized tile that is closed or gone leaves the screen as it was.
- **Minimize** only on what covers other windows: floating tiles and the
  pop-outs tiles open. They wait in a row at the canvas's foot, still running.
  A grid tile has none: it would leave a hole.
- **A narrow title bar keeps the name:** controls that do not fit move into ⋯
  in this order: terminal, tile admin, unpin/pin, minimize. Maximize, ⋯ and
  close stay.
- **Glyphs:** the square is maximize (restore when maximized); pinning back is
  `pin`, unpinning `popout`. The square meant "pin back" before.
- Every display mode (Canvas, Fixed width, Document, Tiled). A tile's own
  terminal window opens over a maximized tile as over any. Phones: neither
  button. Opening a tile from the sidebar while another is maximized shows the
  opened one maximized. The prototype is `nx/win-proto` (for reading only).

## D398 — the images an agent read

- **The line of an image read** ends with a small thumbnail and its size. A
  click opens the card on the preview (at most 260 px tall) with its facts; a
  click on the preview opens the large view: next and previous, actual size,
  go to the call.
- **What the agent saw, or a word that it is not.** The picture comes from the
  call's own result where the adapter sends it (Claude Code, OpenCode). An
  agent that reports a path or a name only (Codex, the xbin Agent) gets no
  picture passed off as seen: the file as it is now is offered, marked so,
  where the viewer may read it by a route that exists. AgTT serves the version
  the run read.
- **Recent media** beside Diagnose: a gallery of the conversation's images,
  newest first, This agent and Sub-agents as filters where both exist, each
  with its file, who read it and when. Drawn from the events the page loaded
  (it says so when older ones are not loaded, with Load older). No button
  while there is none. The workspace agent has no vision and gets none.
- Claude's second copy (`rawOutput`) is dropped before it is stored when the
  same bytes are in `content`.
- Types by their bytes: PNG, JPEG, GIF, WebP. Never SVG. A `data:` URL, as the
  pages' CSP blocks `blob:`. An image is never put in markdown (D224 stands).
- iOS draws the same: a thumbnail in the row, the preview, the gallery (the
  app already parses the image part). Agent features ship complete.
- Later, not now: images kept beside the log with a route of their own.

## D399 — pretty by default

In an opened call, the pretty view is drawn in place when the value is at most
4096 bytes and at most 16 lines (a line counts `ceil(length / 100)`), with Raw
beside it; larger ones keep the Show Pretty button. Calls stay closed. A read's
text stays verbatim or fenced: source is never drawn as markdown. Edits and
commands keep the views they have.

## D400 — the visual language

- **Panes** (`--bx-pane-*`, `--bx-titlebar*` in `web/theme.css`; the owner's
  own values): every big pane of the workspace has its own shade and a soft
  gradient, over 240 px on the tall ones. `linear-gradient(to bottom, var(--bx-pane-side),
  var(--bx-pane-side-to) var(--bx-pane-run))`; the bar and the menu run their
  whole height. Workspace chrome only: a tile's surfaces, the brand fields and
  the site keep the no-gradient rule (`docs/design.md` rule 8 says the
  exception). Night's are written from the old names, so a palette of a
  person's own carries.
- **The active window** has the lighter title bar; an idle one's name is muted
  and its path subtle (a name is never fainter than its path).
- **The warning colour says "waits for you" and nothing else means it:**
  pending decisions take it (they were the accent); a running agent takes the
  agent colour, as its working line has; idle and ended are a hollow square,
  an error stays danger.
- **The sidebar** fills the active window's tile only; a tile open on this
  screen has a rule and strong text; one that is not open is muted.
- **The live square** shows only while a tile builds, failed or is off.
- **Tables** take the row token (28 px, 32 comfortable) in the admin console,
  organisations, llm-gw, traefik and webhooks.
- **Labels start with a capital** in every shipped surface.
- **Small:** selects as tall as inputs with room for their arrow; one tab
  look; a fade where the sidebar's list is cut; org tags with a plain border;
  the looping animations beside the one working line go.

The audit and its numbers: `~/buxon-keep/2026-12-22/visual-language/findings.md`
(not in the repo).

## Tests

Harness passes for the windows (every mode, a reload, a reader of a shared
screen, a tile's document surviving), the image card and the gallery with the
fake agent, and the pretty rule; node tests for the pure parts; `make
theme-check` for the tokens and their contrast.
