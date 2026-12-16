# Deleting a tile: the holding area, unbinding, restore

> Status: **live** — phases 0 and 1 of the tile-lifecycle programme are
> built on branch `nx/tile-delete`; the wipe (D352), the surfaces and the
> workspace agent's proposals (D353) are later phases. The decision text
> below is this stream's; the coordinator folds it into `DECISIONS.md` at
> merge (then this page keeps the design and drops the definitions).

The owner's request (2026-12-16): disable and delete become first-class acts;
delete disables the tile and unbinds related tiles at once, keeps its data for
a week, recoverable from the admin UI, then wipes it (keys first, shredded
where that means something); no backup destination is needed; an admin can
wipe at once; the workspace agent may only propose either, behind a very red
approval.

## Decisions

- **D351 — Deleting a tile: the holding area, unbinding, restore.** A
  switched-off tile (`disabled`, `hidden`) leaves every listing the shell
  draws and every screen's card, for everyone; a screen keeps its place; its
  terminals and agent sessions keep working; a direct URL to its page is
  xbind's own switched-off page (phase 0, the owner's ruling of
  2026-12-16). Deleting a tile (phase 1) is a person's own act — a tile
  manager in their own session, with the tile's path typed — that moves
  every per-tile store aside by rename into the holding area
  `data/deleted/<id>/`, unbinds and revokes everything naming the tile
  (recorded, so a restore offers it back), and frees the path at once: a
  new tile there inherits nothing. Until the wipe the tile is restored in
  place by the reverse moves. Details: the sections below.
- **D352 — The wipe (phase 2; not built in this stream).** A service with
  one timer wipes a deleted tile's held data when its record falls due:
  keys first, overwrite only where that means something, confined unlink,
  an audit line per wipe, a 24-hour grace for a wipe overdue at boot. This
  stream only records what it needs (see the record below); nothing here
  destroys data or keys.
- **D353 — The workspace agent proposes `tile.disable` and `tile.delete`
  (phase 4; not built in this stream).** xbind's own words, the whole
  approval framed red, never preticked, the path typed, step-up always;
  "wipe now" is no kind. This stream refuses the delete routes to every
  delegate (`dNever(neverDelete)`).
