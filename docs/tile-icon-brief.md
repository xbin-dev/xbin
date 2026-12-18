# Draw this tile's icon

You draw one file: `icon.svg` at the tile's root. You are given the tile's title and one line on what it does.
The icon is a square plate of one colour with one heavy pictogram cut out of it in a second tone, like a
newspaper's section tab. It shows at 16 px in lists and title bars, so it must read at 16 px.

## 1. Pick the plate: ask in order, the first yes wins

1. Is its main object a model or an agent: a chat with a model, agents at work, model keys and names, tools made for models to call? magenta
2. Does it give a shell, a machine or source code? green
3. Is its job to grant or refuse: people, roles, access, approvals? yellow
4. Does it ship with xbin and run the workspace itself: installing tiles, the guide, the API? cobalt
5. Does it carry, keep or watch other tiles' traffic and data: doors, routes, hooks, bridges, backups, metrics, uptime? cyan
6. Otherwise: it is people's own work. violet

| plate | plate fill | pictogram fill |
|---|---|---|
| cobalt | #3350FF | #FFFFFF |
| green | #00A86B | #0B0C12 |
| magenta | #DB0072 | #FFFFFF |
| yellow | #FFD000 | #0B0C12 |
| cyan | #00C2F2 | #0B0C12 |
| violet | #8A1FE0 | #FFFFFF |

Use the plate fill and one pictogram fill of one row: exactly two colours. Where a row offers more than one
pictogram fill, take the one its words say fits the tile. No third colour, no other shade, no spot of colour.

## 2. Pick the thing

Name the tile's main object as one concrete thing you can draw: a key, a hook, a receipt, a pot. Not a verb,
not a letter, not a brand or logo. Draw the thing, not a symbol for good or bad: the colour is never a status.
Not a glyph that already means a control in an app either: a grid of squares (apps), a gear (settings),
three lines (menu), a magnifier (search), a plus (add), a bell (alerts), a check box (done).

## 3. Draw it

Start from exactly this, add shapes, close with `</svg>`:

    <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" fill="PLATE"/>

- Shapes: rect, polygon, path (absolute M, L, H, V, Z only), and circle or ellipse only for round things.
  A shape carries its geometry and `fill`, nothing else: no stroke, style, class, transform, opacity, text, comments.
- Every number is a whole even number from 0 to 32.
- Everything after the plate stays inside 4..28 on both axes, and the pictogram reaches both 4 and 28 on at
  least one axis. The plate's 4-unit margin stays empty.
- Every part is at least 4 units thick each way (a circle's r at least 4). Thin parts vanish at 16 px.
- Slanted edges only at 45 degrees (dx = dy) or 2:1 (dx = 2dy or dy = 2dx).
- A hole or a line inside the pictogram is a cut: a shape in the plate colour drawn on top, at least 2 units wide.
- The pictogram covers 15% to 55% of the plate. At most 16 shapes, under 2048 bytes: put many rectangles in one
  path, like `d="M4 20H10V28H4ZM12 12H18V28H12Z"`.
- Never: letters, digits, words, check marks, crosses, exclamation or question marks, small dots, stars,
  sparkles, faces, robots, brains, hazard stripes, real logos. A plate with a letter on it means "no icon".

Example, a backup tile (cyan): an archive box, its lid and body in the tone, a handle slot cut in the plate colour.

    <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" fill="#00C2F2"/><path d="M4 6H28V12H4ZM6 14H26V28H6Z" fill="#0B0C12"/><path d="M12 18H20V20H12Z" fill="#00C2F2"/></svg>

## 4. Check, then look

Run `bx icon` (in the tile's own sandbox it checks that tile; elsewhere `bx icon <tile>`). It lists every rule
the file breaks (`FAIL`) with what to change, names the installed icons nearest to yours, and writes pictures
of it. Fix every FAIL and run it again until it exits 0. Then open the 16 px picture it writes
(`look-16.png`, in the directory it prints: yours first, then its nearest neighbours) and look. Would a person tell yours from each neighbour at 16 px by its shape alone?
Does it read as the thing you meant? If not, change the shape, never the colour. When a neighbour is too
close, move the mass (top-heavy or bottom-heavy, wide or tall, solid or open), not a detail; then check again.

## 5. Hand back

`icon.svg` at the tile's root, and one line: what you drew and why that plate. For example:
"A receipt with a torn edge, because the tile keeps invoices; its plate is the first yes in step 1."
