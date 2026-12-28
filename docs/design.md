# Designing a tile: the Base Two guide

How a tile should look and read in this workspace. This is the product
side of xbin's brand, Base Two (D183), as the workspace draws it in two
themes, Concrete Day and Concrete Night (D184). It is written for people
and for coding agents building tiles. The mechanics (opting in, every
token, `<bx-icon>`, `/vendor/bx-theme.js`) are in
[frontend-kit.md](/docs/frontend-kit.md) §Theme; this page is how to use
them well.

## The idea

The brand is loud on its posters and quiet at work. The workspace is where
people spend the day, so a tile is a working surface: concrete, ink and one
accent, with colour only where it means something. Three tests for every
screen:

- **Calm.** Could someone look at it all day, in light and in dark, on a
  laptop and on a large monitor? Nothing decorates; nothing moves unless
  something changed.
- **Labelled.** Every state is named in words. Colour is the second cue,
  never the only one.
- **Honest.** Show the real thing: paths, commands, hostnames, measured
  times, the actual rule or grant. No invented numbers, no estimate shown
  as a fact, no progress percentage without a source.

## Start from this

```html
<!doctype html>
<html lang="en" data-bx-theme="auto">
<head>
  <meta charset="utf-8">
  <link rel="stylesheet" href="/vendor/theme.css">
  <script type="module" src="/vendor/bx-icons.js"></script>
</head>
<body class="bx">
```

`bx new` writes this page (the icons' script aside).
`data-bx-theme="auto"` makes the page follow the person's light or dark
choice; `body.bx` gives it the panel, the text colour, the UI type and the
workspace's controls. Then style with the tokens, and look at the tile in
both themes (Settings → Appearance → Theme: Light, then Dark) before you call it done.

## The rules

1. **Tokens only.** Every colour, font, corner and shadow is a
   `var(--bx-…)`. A literal colour is right in one theme and wrong in the
   other.
2. **One accent, for actions.** `--bx-accent` (cobalt in Day, periwinkle in
   Night) marks the primary button, the selection, the active tab's
   underline and links in prose. Nothing else: not identifiers, paths,
   status, table row actions or decoration. One primary button per view.
3. **Status is a glyph, a word and a colour**: the `ok`, `warning`,
   `error` or `info` glyph from `<bx-icon>`, the word beside it, the glyph
   in `--bx-ok` / `-warn` / `-danger` / `-info`, and that status's `-bg`
   tint behind an alert or a badge. Never a coloured dot alone; a field
   colour (below) never means a status. **The warning colour means one
   thing: this waits for a person**: an approval, a question, a setting
   that wants a look. What runs is not a warning (it takes the accent, a
   coding agent's work the live line below), what is idle or ended is a
   hollow square in `--bx-muted`, and only what went wrong is danger.
4. **Square corners.** `border-radius: var(--bx-radius)` (2px) or 0. No
   pills, no circles: a status dot is an 8px square, an avatar a square (the
   one round picture is of the person a notification is from, as phones draw it).
5. **Small, steady type.** `font: var(--bx-font)` for UI text (14.5px on
   an 18px line). Nothing goes below 13px: 13px is the caps section label
   (`.bx-label`) and the mono beside UI text, 14px timestamps and meta
   (`--bx-font-meta`). Paths, commands, hostnames, ids and times are mono
   (`--bx-mono`). The heading tokens (`--bx-font-heading`, `--bx-font-hero`)
   are for headings and empty states only. Numbers that line up use tabular
   figures. Where a rule sets a role's font it sets that role's tracking
   beside it (`letter-spacing: var(--bx-tracking-meta)` with
   `--bx-font-meta`, `-code` with the mono face); `body.bx` already sets
   the UI one ([frontend-kit.md](/docs/frontend-kit.md) §Theme).
6. **Dense, on a 4px grid.** Rows `var(--bx-row)` (28px, 32px for people
   who chose Comfortable), controls `var(--bx-control-h)`, panel padding
   `var(--bx-pad)`, gaps in multiples of 4. Tiles are often narrow: reflow,
   never scroll sideways. A tile may also be short or tall: on a screen in
   Document mode it is as tall as its page (frontend-kit.md §Document
   mode), so a view that reads as a page lets its height be its content's.
7. **Glyphs, not emoji.** `<bx-icon name="…">` draws the workspace's 16px
   glyphs in `currentColor`. No emoji as icons; never sparkles, robots,
   brains, stars or faces. A person's own emoji (a name they typed) is
   their content: show it as they wrote it.

   **A tile is named with its icon.** Where a tile's name is the subject
   of a row, a title or a card — yours or another tile's — its icon stands
   left of the name at the row's text height (16 px in a 28 px row, 20 or
   24 where the surface is larger); where space is a strip of things, the
   icon stands alone with the name as its tooltip and accessible name. The
   icon is a full square plate of one colour, drawn edge to edge: never
   rounded, bordered, tinted or recoloured, and it replaces the tile's
   glyph rather than standing beside it (one mark for one tile). Dim it
   with opacity when the tile is switched off. `<bx-tile-icon>` draws it
   ([frontend-kit.md](/docs/frontend-kit.md#a-tiles-icon)); what goes in
   one and how to draw your own: [tile-icons.md](/docs/tile-icons.md).
8. **A tile is flat.** Borders separate things; shadows only lift what
   floats over the page (`--bx-shadow-pop` for menus and popovers). No
   gradients, glows, blur, glass, illustrations or photographs (the welcome
   tile's tour is the one exception, below rule 10). The workspace's own big
   panes are the exception around your tile, not in it (D400): the top bar,
   the sidebar, a menu, the settings window's navigation and the tile
   window's side panel each have a shade of their own with a soft gradient,
   so that two panes side by side never look like one. Those are the
   `--bx-pane-*` tokens, for the workspace's chrome alone; a tile, a
   navigation inside a tile included, uses `--bx-panel`, `--bx-panel-2` and
   a border.
9. **No brand fields in a tile.** The four field colours (yellow, green,
   magenta, cobalt) belong to the workspace's own chrome: the part tabs on
   system windows, the yellow banner of an elevated mode, the first-run
   screen. A tile shares the screen with other tiles, so it uses none, and
   it never draws a part tab of its own.
10. **Motion confirms a change and stops.** Use `--bx-dur-ui` /
    `--bx-dur-panel` with `--bx-ease-out` (all 0 under reduced motion).
    Nothing loops, pulses or shimmers; a "working" label with the elapsed
    time shows progress. **One loop is sanctioned, the live line**
    (`.bx-working`, below): a 2px line that keeps moving along the top
    edge of the thing that work is going on for. It is the same line
    everywhere, so it is read at a glance; it goes beside the "working"
    label, never instead of it, and it is still under reduced motion.
11. **Every tile has an icon.** `icon.svg` at the tile's root: a square
    plate in the two colours of one of the design system's plates, with
    one heavy pictogram, on its grid ([tile-icons.md](/docs/tile-icons.md);
    D369). It is the one place a tile carries a plate colour — rule 9 is
    about its page. Until it has one the shell shows a grey plate with the
    tile's letter, which reads as not finished.

**Every tile has an icon.** A tile is not finished without `icon.svg` at
its root. When the tile has none, start with it, before you build: start a
sub-agent of your own in the background, which draws while you work — hand
it the text of `/docs/tile-icon-brief.md`, the tile's title and one line on
what the tile does. Then check its work with `bx icon <tile>` until it exits
0, and look at the picture it writes (`look-16.png`). Only when you have no
tool that starts a sub-agent, say so and do the brief yourself as a
separate, focused step, first. A sub-agent given another job leaves the icon
alone.

**One exception, the welcome tile's** (D278, D328). Its showcase is the
workspace's one teaching animation: an abstract workspace drawn from
blocks and lines in the tokens, with the real names of the controls,
played as short scenes under captions. It never starts by itself: the
person starts it, each scene plays once and stops on its last frame, and
the button under it, Next, waits for them — the one place a control may
breathe (its edge, slowly, only while it waits, never under reduced
motion). It holds while the tile or the tab is hidden; under reduced
motion it is a slideshow of stills. The small pictures on its notes move
only under the pointer or the keyboard's focus (once as a note opens, on
touch), and are still glyphs otherwise; its drawing of the mental model is
still. It uses no field colour, no gradient and no glow. That licence is
the welcome tile's alone: no other tile takes it as one for an
illustration, a loop or a pulse of its own.

## Components

The `.bx` controls are already right; build the rest from these.

**Buttons** are verbs: "Approve grant", "Restore backup", "Open
terminal". A `.bx` button is secondary; add `primary` for the one action
that matters, `quiet` for a text-only action (a table row's), `danger`
for a destructive one (a red fill only inside the confirmation that asks).

```html
<button class="primary">Approve grant</button>
<button>Deny</button>
<button class="quiet">Show rule</button>
```

**Live marks** (D313) say the two states a person looks for across the
whole workspace, the same way everywhere: `bx-working` — work goes on in
the background for what this element stands for (an agent at work in a
tile, a job, a backend that is starting) — and `bx-needs-you` — it waits
for the person (an approval, a question, a sign-in). Put the class on the
card, the row or the chip that names the thing, beside the status words:

```html
<div class="card bx-working agent">   <!-- a coding agent works on it: the line in the agent field -->
  <b>Bookkeeping</b> <span class="st"><bx-icon name="clock"></bx-icon> working 2:41</span>
</div>
<div class="card bx-working">…</div>  <!-- other background work: the line in the accent -->
<div class="card bx-needs-you">
  <b>Bookkeeping</b> <span class="st warn"><bx-icon name="bell"></bx-icon> waiting for you</span>
  <button class="primary">Answer</button>
</div>
```

`bx-working` is a moving line on the element's top edge (the element gets
`position: relative`; it needs no `overflow`), `bx-needs-you` a warning
rule on its left edge over the warning's tint, drawn over the element's
own background and under its content. Each takes one pseudo-element
(`::before` the line, `::after` the tint): an element that draws its own
there takes the mark on a wrapper. Take a mark away the moment
the state ends: a line that keeps moving over finished work is worse than
none. `agent` is the one place a tile shows a field colour, and only on
this line. In a shadow root, include `liveCssText` from
`/vendor/bx-live.js` ([frontend-kit.md](/docs/frontend-kit.md)).

**Fields** are 28px, a select as tall as the input beside it, with the strong
edge and the focus ring (`.bx input`, `select`, `textarea`); a placeholder is an example, not the label. Put the
label above the field, and set paths and hostnames in mono.

**Lists and trees**: rows of `var(--bx-row)`; `--bx-hover` under the
pointer; the selected row on `--bx-selection` with a 2px accent rule on its
left.

```css
.row { display: flex; align-items: center; gap: 8px; min-height: var(--bx-row); padding: 0 8px; }
.row:hover { background: var(--bx-hover); }
.row[aria-selected="true"] {
  background: var(--bx-selection); color: var(--bx-selection-text);
  box-shadow: inset 2px 0 0 var(--bx-accent);
}
```

**Tabs** are words with 12px at each side and a 2px accent underline on the
active one: below it, never above. No pills, no rounded tab tops.

```css
/* button.tab: as specific as the sheet's .bx button, and later, so it wins */
button.tab { padding: 0 12px; min-height: var(--bx-row); border: 0; border-bottom: 2px solid transparent;
  border-radius: 0; background: none; color: var(--bx-muted); }
button.tab[aria-selected="true"] { color: var(--bx-text); border-bottom-color: var(--bx-accent); }
```

**Tables**: rows of `var(--bx-row)` with what they hold on one centre line, a
sticky header with a 2px rule in the text colour, hairlines
between rows, tabular figures, mono for times and ids, and row actions as
quiet buttons.

```css
table { border-collapse: collapse; width: 100%; font: var(--bx-font-ui); letter-spacing: var(--bx-tracking-ui); font-variant-numeric: tabular-nums; }
th { position: sticky; top: 0; background: var(--bx-panel); text-align: left; font-weight: 600;
  border-bottom: 2px solid var(--bx-text); }
td { height: var(--bx-row); padding: 0 8px 0 0; vertical-align: middle; border-top: 1px solid var(--bx-border); }
td.mono { font-family: var(--bx-mono); font-size: var(--bx-mono-size); letter-spacing: var(--bx-tracking-code); }
```

**Settings rows** (the settings window's, D341; a tile's own settings page
reads the same way): a setting is a row of one aligned grid — its name, and
under it one line saying what it *does* ("Scales the whole workspace, text
and layout alike", not "The font size setting"), on the left; its control
on the right, every row's control starting at the same edge; hairlines
between rows. A list of things of one shape (devices, sign-ins) is a table,
not a stack of cards; never join facts with "·" — give each its own column
or chip, or its own element in a `.bx-facts` row
([frontend-kit.md](/docs/frontend-kit.md) §Controls). On a narrow page a
row stacks, the name over its control.

```html
<div class="bxs-rows">
  <div class="bxs-row">
    <div class="bxs-label"><span class="bxs-name" id="s-den">Density</span>
      <span class="bxs-about">Compact fits more on the screen: 28 px rows, 14.5 px text.</span></div>
    <div class="bxs-ctl"><span class="bxs-seg" role="group" aria-labelledby="s-den">
      <button aria-pressed="true">Compact</button><button aria-pressed="false">Comfortable</button></span></div>
  </div>
</div>
```

```css
.bxs-rows { display: grid; grid-template-columns: minmax(0, 1fr) minmax(min(360px, 45%), max-content); column-gap: 32px; }
.bxs-row { display: grid; grid-column: 1 / -1; grid-template-columns: subgrid; align-items: center;
  padding: 8px 0; border-top: 1px solid var(--bx-border); }
```

**Switches** are for a setting that is on or off and takes effect at once:
a real checkbox (`role="switch"`, its name in its label) drawn square — a
32 × 18 track with a 12px block that moves right and turns the accent ink
on the accent when on — never a pill. A choice between named values is a
segmented control; an action is a button.

**Badges** are square, 20px tall, caps, with a 1px border; a status badge
carries its glyph.

```html
<span class="badge warn"><bx-icon name="warning"></bx-icon> Degraded</span>
```

```css
.badge { display: inline-flex; align-items: center; gap: 4px; box-sizing: border-box; height: 20px; padding: 0 6px;
  border: 1px solid currentColor; border-radius: var(--bx-radius);
  font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; }
.badge.warn { color: var(--bx-warn); background: var(--bx-warn-bg); }
```

**Alerts** inside a tile: the status tint behind the glyph, the word and
the sentence, in the text colour.

```html
<div class="alert error" role="alert"><bx-icon name="error"></bx-icon>
  <span><b>Sync failed.</b> The last good copy from 14:02 is still served. Check the token in the vault.</span></div>
```

```css
.alert { display: flex; gap: 8px; align-items: flex-start; padding: 8px 12px; border-radius: var(--bx-radius); }
.alert.error { background: var(--bx-danger-bg); }
.alert.error bx-icon { color: var(--bx-danger); }
```

**Dialogs: show the plan, then ask.** Before any consequential action
(deleting, restoring, granting, restarting, sending), say what will
change, then offer the action as its verb. Ask the shell for the dialog,
so it floats over the workspace and names your tile:

```js
const r = await xbin.dialog({
  title: 'Restore backup',
  message: 'This replaces 3 files in apps/invoices and restarts its backend:\n'
    + '  data/invoices.db\n  data/customers.db\n  config.json\n'
    + 'Its page reloads for everyone who has it open.',
  buttons: [{ label: 'Cancel', value: null }, { label: 'Restore backup', value: 'restore', primary: true }],
});
if (r.button === 'restore') await restore();
```

**Status and toasts** belong to the shell: report a lasting condition with
`xbin.status(level, msg)` and a one-off event with `xbin.notify(level,
msg)` ([elements.md](/docs/elements.md)). The shell draws the glyph, the
word and the colour; don't build a toast stack of your own.

**Plates** summarise one thing (a grant request, an app's identity, a
backup's details), like an enamel sign: a header bar in the text colour
with the plate's name in caps (it inverts with the theme), then label and
value rows divided by hairlines, then the actions. The shell's grant
requests are drawn this way.

```html
<div class="plate">
  <div class="ph">Backup</div>
  <div class="pr"><span class="k">Sealed</span><span class="mono">2026-10-03 14:02</span></div>
  <div class="pr"><span class="k">Size</span><span>3.2 GB</span></div>
</div>
```

```css
.plate { border: 1px solid var(--bx-border-strong); border-radius: var(--bx-radius); background: var(--bx-panel); overflow: hidden; }
.plate .ph { padding: 4px 12px; background: var(--bx-text); color: var(--bx-panel);
  font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; }
.plate .pr { display: grid; grid-template-columns: 88px minmax(0, 1fr); gap: 12px; padding: 4px 12px; border-top: 1px solid var(--bx-border); }
.plate .ph + .pr { border-top: 0; }
.plate .k { color: var(--bx-muted); font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; }
.mono { font-family: var(--bx-mono); font-size: var(--bx-mono-size); letter-spacing: var(--bx-tracking-code); }
```

**Empty states** say what is there and what to do next, in one line, with
the one action as a button: "No invoices yet. Import a CSV or create one."
A heading in `--bx-font-heading` is enough; no illustration, no field.

## Words

The workspace's voice is plain and exact. Write a tile's labels, errors
and notices the same way.

- **Buttons are verbs, titles are nouns.** "Approve", "Open terminal";
  "Grants", "Audit log".
- **Errors say what happened, what is still safe and what to do next.**
  "Blocked: invoices tried to reach api.example.com. Outbound network is
  closed until a destination is granted."
- **Agents are software.** They run, build, change and ask for grants:
  "The agent changed 2 files", "Claude Code is waiting for a grant". Never
  a teammate or a colleague; no faces, no "I'm on it!".
- **Labels start with a capital**: buttons, tabs, headings, field labels and
  the choices of a menu, in sentence case ("Add member", not "add member" or
  "Add Member"). What is a name keeps its own spelling: a path, a permission
  (`term-api`), xbin.
- **Short declaratives, sentence case, no exclamation marks.** No hype:
  not "seamless", "magic", "instant" or "blazing fast".
- **Numbers carry units and a space** ("214 ms", "3.2 GB"), measured by
  something you can point to. Say "about" or "under" when it is a bound.
- **Name the real thing** in mono: `apps/invoices`, `api.example.com:443`,
  `bx logs invoices`.

## Both themes

**Concrete Day** is white panels on a light concrete canvas with ink text
and a cobalt accent. **Concrete Night** is dark concrete panels on an ink
canvas with near-white text and a periwinkle accent. Night is not Day
inverted: surfaces get lighter as they come forward (canvas, then panel,
then inset), and shadows get deeper. Both follow the person's choice in
Settings → Appearance → Theme, or their system's when they chose System.

What keeps a tile right in both:

- every colour is a token, including inside a shadow root (the
  document's rules don't reach it: [frontend-kit.md](/docs/frontend-kit.md)
  §Theme lists what a shadow root needs);
- text sits on the surface tokens it was made for (`--bx-text` and
  `--bx-muted` on `--bx-panel` and `--bx-panel-2`; `--bx-accent-ink` on the
  accent), so its contrast holds;
- code that paints (a canvas, a chart, an SVG built in JS) reads
  `token(name, el)` and paints again in `onAppearance()`
  (`/vendor/bx-theme.js`); chart series take the terminal's colours in the
  order blue, magenta, cyan, green, yellow, red (`--bx-term-blue` …);
- an image with a background of its own sits on a panel, framed by a
  border, never straight on the canvas.

## Do and don't

```css
/* do: a card is a panel with an edge */
.card { background: var(--bx-panel); border: 1px solid var(--bx-border); border-radius: var(--bx-radius); padding: var(--bx-pad); }

/* don't: a literal white, a big radius, a glow, a gradient (a workspace pane's --bx-pane-* neither) */
.card { background: #fff; border-radius: 12px; box-shadow: 0 8px 30px rgba(0, 0, 0, .3);
  background-image: linear-gradient(135deg, #6a5cff, #ff5ca8); }
```

```html
<!-- do: a glyph, a word, a colour -->
<span class="st warn"><bx-icon name="warning"></bx-icon> 2 jobs waiting</span>

<!-- don't: colour alone, an emoji, a pill -->
<span style="color: orange; border-radius: 99px">● ⚠️</span>
```

```css
.st { display: inline-flex; align-items: center; gap: 4px; }
.st.warn { color: var(--bx-warn); }
```

```html
<!-- do: one primary action, named by its verb; a destructive one in the danger outline -->
<button class="primary">Import 3 invoices</button>
<button class="danger">Delete invoice</button>

<!-- don't: a vague label, an exclamation, an emoji, several primaries -->
<button class="primary">Go! 🚀</button> <button class="primary">OK</button>
```

Don't:

- set a colour, a font family or a radius by hand, or tune a style for
  one theme only;
- use the warning colour for work in progress, or anything that waits for
  nobody;
- use yellow, green or magenta as a background, a button or a link, or the
  accent for anything but actions, selection and links;
- show status by colour alone, or draw a part tab;
- use emoji, sparkles or robot faces as icons, or give an agent a face;
- animate for decoration, loop anything but the live line
  (`.bx-working`), or show a spinner where a "working 0:42" label would
  do;
- show a number nobody measured.

Look at the tile in both themes, at a narrow width and at a wide one.
When in doubt, use concrete and ink.
