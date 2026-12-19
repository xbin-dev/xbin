# Draw this tile's icon

You draw one file: `icon.svg` at the tile's root. You are given the tile's title and one line on what it does.
The icon is a square plate of one colour with one heavy pictogram cut out of it in a second tone, like a
newspaper's section tab. The plate says the tile's subject; the shape tells it from its neighbours.
It shows at 16 px in lists and title bars, so it must read at 16 px.

## 1. Pick the plate: ask in order, the first yes wins

1. Is its main job to act on its own, whatever its subject: a bot, a reconciler, a triage helper, a bridge, a scheduler, a webhook route, a workflow? Not a place a person works in, not a store, not a dashboard, not one outside service's connector. **graphite**: plate `#44475A`, pictogram `#FFFFFF`.
2. Is money its main object: payments, accounts, invoices, payroll, budgets, prices, portfolios? **green**: plate `#00A86B`, pictogram `#0B0C12`.
3. Is it about models, the agents a person works with, or writing software: coding tools, sandboxes, terminals, repositories, datasets? **magenta**: plate `#DB0072`, pictogram `#FFFFFF`.
4. Is it about people and what they say: mail, chat, contacts, customers, support, meetings, hiring? **cyan**: plate `#00C2F2`, pictogram `#0B0C12`.
5. Is it about things the workspace runs in the world: orders, catalogue, stock, shipping, bookings, devices, sensors, energy? **yellow**: plate `#FFD000`, pictogram `#0B0C12`.
6. Is it the workspace itself or what it stands on: access, tiles, organisations, docs, onboarding, health, storage, backups, network, gateways? **cobalt**: plate `#3350FF`, with a gold `#FFD000` pictogram if a person mainly works in it (the console), or a white `#FFFFFF` pictogram if it runs underneath.
7. Otherwise: it is knowledge, work, or simply yours. **violet**: plate `#8A1FE0`, pictogram `#FFFFFF`.

Connectors, stores and dashboards take their subject's plate: a bank connector is Money, a mail connector is People, a sales dashboard is Money. Only a tile whose main job is to act on its own is Automation.

Use exactly two colours: the plate and the one pictogram fill its question gives. No third colour, no other
shade, no spot of colour.

## 2. Pick the thing

Name the tile's main object as one concrete thing you can draw: a key, a hook, a receipt, a pot. Not a verb,
not a letter, not a brand or logo. Draw the thing, not a symbol for good or bad: the colour is never a status.
Not a glyph that already means a control in an app either: a grid of squares (apps), a gear (settings),
three lines (menu), a magnifier (search), a plus (add), a bell (alerts), a check box (done).

## 3. Draw it

Start from exactly this, add shapes, close with `</svg>`:

    <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" fill="PLATE"/>

- Shapes: rect, polygon, path (absolute M, L, H, V, Z only), and circle or ellipse only for round things.
  A shape carries its geometry and `fill`, nothing else: no stroke, style, class, transform, opacity, text.
- Every number is a whole even number from 0 to 32.
- Everything after the plate stays inside 4..28 on both axes, and the pictogram reaches both 4 and 28 on at
  least one axis. Every part is at least 4 units thick each way (a circle's r at least 4).
- Slanted edges only at 45 degrees (dx = dy) or 2:1 (dx = 2dy or dy = 2dx).
- A hole or a line inside the pictogram is a cut: a shape in the plate colour drawn on top, at least 2 wide.
- The pictogram covers 15% to 55% of the plate. At most 16 shapes, under 2048 bytes: put many rectangles in
  one path, like `d="M4 20H10V28H4ZM12 12H18V28H12Z"`.
- Never: letters, digits, words, check marks, crosses, exclamation or question marks, small dots, stars,
  sparkles, faces, robots, brains, hazard stripes, real logos. A plate with a letter on it means "no icon".

Example, backups (cobalt, white pictogram): an archive box with a handle slot cut in the plate colour.

    <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" fill="#3350FF"/><path d="M4 6H28V12H4ZM6 14H26V28H6Z" fill="#FFFFFF"/><path d="M12 18H20V20H12Z" fill="#3350FF"/></svg>

## 4. Check, then look

Run `bx icon` (in the tile's own sandbox it checks that tile; elsewhere `bx icon <tile>`). It lists every rule
the file breaks (`FAIL`) with what to change, names the installed icons nearest to yours, and writes pictures
of it. Fix every FAIL and run it again until it exits 0. Then open the 16 px picture it writes
(`look-16.png`, in the directory it prints: yours first, then its nearest neighbours) and look, once.
Would a person tell yours from each neighbour at 16 px by its shape alone? Does it read as the thing you meant?
If both, it is finished: stop. If not, change the shape, never the colour. When a neighbour is too close, move
the mass (top-heavy or bottom-heavy, wide or tall, solid or open), not a detail; then check and look again.
**Stop after two redraws**: a better likeness is not worth another round — hand back the best one that passes
and say what still bothers you. Judge by `look-16.png` alone; the larger pictures are for people.

## 5. Hand back

`icon.svg` at the tile's root, and one line: what you drew, which question decided the plate, and why.
For example: "A receipt with a torn edge; question 2, green: money is its main object."
