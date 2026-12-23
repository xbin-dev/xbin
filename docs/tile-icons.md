# Tile icons

Every tile has an icon: `icon.svg` at the tile's root. A tile is not
finished without one. This page says what it is for, how to choose its
colour, how to draw it, and how to check it. It is written for people and
for coding agents alike; the short brief a coding agent hands the
sub-agent that draws one is [tile-icon-brief.md](/docs/tile-icon-brief.md).

**Every tile has an icon.** A tile is not finished without `icon.svg` at
its root. When the tile has none, start with it, before you build: start a
sub-agent of your own in the background, which draws while you work — hand
it the text of `/docs/tile-icon-brief.md`, the tile's title and one line on
what the tile does. Then check its work with `bx icon <tile>` until it exits
0, and look at the picture it writes (`look-16.png`). Only when you have no
tool that starts a sub-agent, say so and do the brief yourself as a
separate, focused step, first. A sub-agent given another job leaves the icon
alone.

The system is **Section plates, subjects (v3)** (version 3). The plates, their
colours and what they mean, and the questions that choose one, are the
design profile's data: the tables below are generated from it, and the
linter reads the same data.

## What the icon is for

The icon stands for the tile wherever the tile's name is too long or too
slow to read:

- the launcher's list, 16 to 20 px
- a window's title bar and tabs, 16 px
- a screen's tile header, 16 to 20 px
- the dock, 24 px
- cards, 28 to 40 px, and notifications, 40 px
- the phone's home grid, 60 pt (up to 180 px)

16 px decides. A person scans a list of twenty tiles and tells them apart
by shape first and colour second. The icon has to hold there.

## The system

An icon is a square plate of one colour, edge to edge, with one heavy
pictogram cut out of it in a second tone, like the section tabs of a
newspaper. The plate's colour says what the tile is about. The
pictogram's shape tells tiles on one plate apart. The plate carries its
own ground, so the same file reads the same on Concrete Day and Concrete
Night, and nothing is swapped between themes.

## The plates

| Plate | Hex | Pictogram | Kind | What goes here |
|---|---|---|---|---|
| graphite | `#44475A` | white `#FFFFFF` | Automation | a tile whose main job is to act on its own, whatever its subject. For example: bots, reconcilers, triage helpers, bridges, schedulers, webhook routes, workflows, rebalancers |
| green | `#00A86B` | ink `#0B0C12` | Money | money is its main object. For example: payments, banking, invoices, accounting, payroll, budgets, prices, portfolios |
| magenta | `#DB0072` | white `#FFFFFF` | AI and code | models, the agents a person works with, and the tools for writing software. For example: models, agents, coding tools, sandboxes, terminals, repositories, datasets |
| cyan | `#00C2F2` | ink `#0B0C12` | People | messages and the people behind them. For example: mail, chat, contacts, customers, support, meetings, hiring |
| yellow | `#FFD000` | ink `#0B0C12` | Operations | the things the workspace runs in the world. For example: orders, catalogue, stock, shipping, bookings, devices, sensors, energy |
| cobalt | `#3350FF` | gold `#FFD000` when a person mainly works in it (the console), or white `#FFFFFF` when it runs underneath | Workspace | the workspace itself and what it stands on. For example: access, tiles, organisations, docs, onboarding, health, storage, backups, network, gateways |
| violet | `#8A1FE0` | white `#FFFFFF` | Knowledge and work | tasks, projects and what you know; anything else that is simply yours. For example: tasks, projects, plans, notes, documents, references, calendars |

## Which plate: ask in order

The first yes wins.

1. Is its main job to act on its own, whatever its subject: a bot, a reconciler, a triage helper, a bridge, a scheduler, a webhook route, a workflow? Not a place a person works in, not a store, not a dashboard, not one outside service's connector. **graphite**
2. Is money its main object: payments, accounts, invoices, payroll, budgets, prices, portfolios? **green**
3. Is it about models, the agents a person works with, or writing software: coding tools, sandboxes, terminals, repositories, datasets? **magenta**
4. Is it about people and what they say: mail, chat, contacts, customers, support, meetings, hiring? **cyan**
5. Is it about things the workspace runs in the world: orders, catalogue, stock, shipping, bookings, devices, sensors, energy? **yellow**
6. Is it the workspace itself or what it stands on: access, tiles, organisations, docs, onboarding, health, storage, backups, network, gateways? **cobalt**
7. Otherwise: it is knowledge, work, or simply yours. **violet**

Some tiles sit between two. The order settles it. Connectors, stores and dashboards take their subject's plate: a bank connector is Money, a mail connector is People, a sales dashboard is Money. Only a tile whose main job is to act on its own is Automation.

On a **cobalt** plate, one more question picks the tone: Does a person mainly work in it? Yes: **gold**. No: **white**.

## Two colours, always

An icon has exactly two colours: its plate and one pictogram tone its
plate allows. White on graphite, magenta, cobalt and violet. Ink on green, cyan and yellow. Gold on cobalt. Where a plate allows more than one tone, the
table above says which a tile takes; an icon never mixes them.

There is no third colour, no lighter or darker shade, and no spot of
colour. At 16 px a small spot reads as a status or an unread dot, and the
corner belongs to the badge.

Colour never means a status: no plate is a status colour (red, orange,
olive). Colour never means who owns the tile, whether it is running, or
how important it is. A disabled tile is dimmed by the shell; its icon is
never repainted grey.

## The grid

- The file is `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32">`.
- One unit is half a pixel at 16 px. Every number is a whole even number
  from 0 to 32, so every straight edge lands on a whole pixel at
  16 px. The 512 px master is the same drawing, scaled.
- The first shape is the plate: `<rect width="32" height="32" fill="..."/>`,
  square corners, edge to edge.
- The pictogram stays inside 4..28 on both axes. The 4-unit margin keeps the
  plate whole on both themes and is where a badge lands.
- Slanted edges run at 45 degrees or 2:1, the two angles that step
  cleanly in pixels.

## What a pictogram is made of

- Rectangles for stems, bars and blocks. Many rectangles go in one path:
  `d="M4 20H10V28H4ZM12 12H18V28H12Z"`.
- Polygons and paths for chevrons, arrowheads, roofs, sawtooth edges.
  Path data uses absolute M, L, H, V and Z only.
- Circles and ellipses only where the thing is round: a key's bow, a
  head, a globe, a hook's eye.
- Cuts: a hole or a line inside the pictogram is a shape in the plate
  colour, drawn on top.
- Every shape carries its geometry and a fill, nothing else. No strokes,
  styles, classes, transforms, opacity, gradients, masks, text or
  comments.
- At most 16 shapes and 2048 bytes.

## How heavy

- Every part of the pictogram is at least 4 units thick each way (2 px at
  16 px). A circle's radius is at least 4. Cuts are at least 2 units wide.
- The pictogram fills the safe area: it reaches both 4 and 28 on at least
  one axis.
- It covers between 15% and 55% of the plate. Lighter and it vanishes at
  16 px; heavier and the plate stops reading as a plate.

## What never goes in

- Letters, digits and words. A plate with a letter on it means a tile
  with no icon.
- Check marks, crosses, exclamation and question marks, small dots: they
  read as a status.
- Faces, robots, brains, stars, sparkles.
- Glyphs that already mean a control in an app: a grid of squares, a
  gear, three lines, a magnifier, a plus, a bell, a check box.
- Hazard stripes: the workspace uses them for destructive acts.
- Real logos and marks of any company or product, even simplified.
- A second colour, a shade, a gradient, a shadow.

## Making one

1. Answer the questions above. The answer is the plate, and the plate
   gives the tone.
2. Name the tile's main object as one concrete thing you can draw: a key,
   a hook, a receipt, a pot.
3. Look at the tiles already on that plate. Pick a thing and a silhouette
   none of them has: wide or tall, solid or open, heavy at the top or at
   the bottom.
4. Start from the plate and draw the thing in the tone, on the grid,
   inside 4..28.
5. Cut holes and lines in the plate colour.
6. Check it, then look at it at 16 px next to its neighbours. If two look
   alike, change the shape, never the colour.

## Checking it

Run `bx icon <tile>` (in the tile's own terminal, `bx icon`). It says
what xbind makes of the icon:

- every rule the file breaks, each as `FAIL [rule] (line n)` with what it
  found and one sentence on what to change;
- the icons of other tiles nearest it at 16 px, and how far it is from
  each: it must differ from any icon in 32 of the 256 pixels at
  16 px, and from one on the same plate in 40;
- the plate and how much of it the pictogram covers (too light, too
  heavy), and whether it looks like one of the fallback's letters;
- the pictures it wrote, in the directory it prints (`--look <dir>`
  chooses it): `icon-16.png`, `icon-32.png` and `icon-512.png` as xbind
  serves them, and `look-16.png` — the 16 px picture enlarged with hard
  pixels, yours first and then the nearest icons, on the day theme's
  panel above and the night theme's below.

It exits 0 when the icon is clean, 3 while the profile has findings on
it, 1 when the tile has no usable icon. Fix every failure and run it
again until it exits 0; then open `look-16.png` and look. A passing check
is the floor. The real test is whether a person tells your icon from its
neighbours at 16 px by its shape alone.

Design advises; it never refuses. An icon outside the system — a logo of
your own, a PNG of any picture — is still drawn and shown; the check only
says how far it is from the system. (Safety does refuse: an SVG xbind
can't draw safely is no icon at all — [elements.md](/docs/elements.md#tile-icon).)

The full list of rules, precise enough to implement, is the design
profile; xbind's linter holds an icon to it, and
[protocol/tiles.md](/docs/protocol/tiles.md#tile-icons) says how the
check reaches you.

## A PNG instead of an SVG

An SVG is better: xbind can lint it and draw it crisp at every size. If
you ship `icon.png` instead:

- 512 by 512 px, square;
- the plate edge to edge, no transparency, no rounded corners (a phone
  may round them itself);
- exactly the plate's hex and its tone's hex, with only the antialiased
  blend between them along edges;
- drawn on the same grid (one unit is 16 px), with the same margin,
  weights and never list.

xbind cannot read a PNG's shapes, so only the checks that render (how
heavy it is, how far it is from its neighbours, whether it looks like a
letter) apply to it; its plate is taken to be the plate colour nearest
its corner pixel.

## The badge

The shell puts a status or count badge on the plate's top-right corner,
centred on the corner point, at most 6 px at 16 px. Three quarters of it
hang outside the icon; the rest lands on the margin. Keep the margin
empty and the badge never hides what tells your icon apart.

## A tile with no icon

xbind draws a fallback for a tile with no icon: a concrete-grey plate
(`#666A7E`) with one heavy white capital, the first letter or digit that
starts a word in the tile's title (or, when it has no title, its name),
or `?` when there is none. It is a placeholder. Its letter collides with
other tiles' letters, its grey claims nothing about the tile, and in a
list it reads as "not finished". Do not ship it: draw the icon.

## Worked examples

Each is a tile xbin ships; the file shown is its `icon.svg`.

### Webhooks: public URLs that outside services POST to, routed to agents

1. The plate: **graphite**, white pictogram — the first yes is question 1:
   "Is its main job to act on its own, whatever its subject: a bot, a reconciler, a triage helper, a bridge, a scheduler, a webhook route, a workflow? Not a place a person works in, not a store, not a dashboard, not one outside service's connector."
2. The thing: a hook, the one outsiders hang their requests on. A hook is tall and open, with its weight at
   the bottom.
3. An eye on top (a circle with a plate-coloured circle cut in it), a shank, a U-shaped bowl with 45 degree
   corners and a barbed point, opening to the right so it does not read as the letter J.

```
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" fill="#44475A"/><circle cx="12" cy="8" r="4" fill="#FFFFFF"/><circle cx="12" cy="8" r="2" fill="#44475A"/><path d="M10 12H14V18H10ZM10 18L14 18L14 22L16 24L18 24L20 22L20 18L18 16L22 12L24 12L26 14L26 24L22 28L14 28L10 24Z" fill="#FFFFFF"/></svg>
```

### Egress approver: an outbound firewall where a person approves each new destination

1. The plate: **cobalt**, gold pictogram, as a person mainly works in it (the console) — the first yes is question 6:
   "Is it the workspace itself or what it stands on: access, tiles, organisations, docs, onboarding, health, storage, backups, network, gateways?"
2. The thing: a shield with an arrow pointing out. Wide at the top, pointed at the bottom.
3. One polygon for the shield (45 degree sides to the point), the arrow cut in the plate colour.

```
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" fill="#3350FF"/><path d="M6 4L26 4L26 18L16 28L6 18Z" fill="#FFD000"/><path d="M10 12H16V16H10ZM14 8L20 14L14 20Z" fill="#3350FF"/></svg>
```

### Backups: copies of every tile's data in object storage

1. The plate: **cobalt**, white pictogram, as it runs underneath — the first yes is question 6:
   "Is it the workspace itself or what it stands on: access, tiles, organisations, docs, onboarding, health, storage, backups, network, gateways?"
2. The thing: an archive box, its lid, body and handle slot.

```
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" fill="#3350FF"/><path d="M4 6H28V12H4ZM6 14H26V28H6Z" fill="#FFFFFF"/><path d="M12 18H20V20H12Z" fill="#3350FF"/></svg>
```

### Sandbox terminal: terminals onto coding sandboxes

1. The plate: **magenta**, white pictogram — the first yes is question 3:
   "Is it about models, the agents a person works with, or writing software: coding tools, sandboxes, terminals, repositories, datasets?"
2. The thing: the prompt, a chevron and a cursor bar. A wedge on the left and a bar on the right.
3. The chevron is one polygon whose arms are 6 units across at 45 degrees; the bar sits on the baseline.

```
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" fill="#DB0072"/><path d="M4 4L10 4L22 16L10 28L4 28L16 16ZM20 24H28V28H20Z" fill="#FFFFFF"/></svg>
```

### Invoices: bills sent to customers

1. The plate: **green**, ink pictogram — the first yes is question 2:
   "Is money its main object: payments, accounts, invoices, payroll, budgets, prices, portfolios?"
2. The thing: a receipt, tall and narrow with a torn sawtooth foot and three line items cut in the plate
   colour.

```
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" fill="#00A86B"/><path d="M8 4L24 4L24 28L20 24L16 28L12 24L8 28Z" fill="#0B0C12"/><path d="M12 8H20V10H12ZM12 12H20V14H12ZM12 16H16V18H12Z" fill="#00A86B"/></svg>
```

