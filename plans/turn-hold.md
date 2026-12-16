# Held while an agent works — design record

> Status: implemented (2026-12-16, branch ta/hold; phase 2 of the
> xbin-tile-agent programme). The builder-facing contract is
> docs/protocol/runtime.md §Build now and the turn hold and docs/compat.md
> §Held while an agent works.

The owner's words: "auto-refresh/rebuild on save when agents are working
should be paused when agent rounds are active, with tool for agents to
cause a build/reload (agents may need to diagnose logs etc), but by default
build should happen at the end of acp turn iff files changed".

### D344 — a tile is held while a coding agent works on it

**Decided.** While any coding-agent session on a tile works, the tile is
held: a save neither reloads its frames nor rebuilds its backend; xbind
remembers the files the watcher saw. When the last working session stops
and saves were withheld, the tile reloads and rebuilds once, for the target
live reload names then, through the save router's own drive (the `reload`
event, then `ChangedSaved`).

- *Working* is per (tile, session): from a prompt the agent took (or a
  turn of its own: codex's detached turn) until the turn's `turn.end`, the
  agent waiting for its person (status `waiting_permission`: a permission
  or a question — an answer holds again), or the session's end however it
  ends (a crash says no `turn.end`). A turn that ends with messages queued
  keeps holding until the next turn started or they were dropped. The hold
  is not read off the status alone: an idle status can be logged after the
  next prompt was taken (an update riding the old word), and a turn's own
  running status reaches the log a moment after the prompt returned.
- In memory beside the save router (`internal/turnhold`), not the paused
  live reload of tile deployments (D119): no record, no checkpoint, no
  `--isolate`, nothing to clean after a restart. A tile a person paused
  yields no target to the router, so nothing is withheld or built for it.
  Everything the watch loop does before routing (rescan, grants and
  manifest provisioning, deps, go.work) runs for withheld saves as for any.
- "Files changed" is what the watcher saw and the router withheld — works
  for tiles without git. Kept deduplicated, at most 1000 paths, the count
  going on.
- A person's own saves while an agent works are held too; the tile
  window's status bar shows "Reload held" with the count and Reload now.
- Build now (`POST /api/xbin/tile-build`, `bx build`, Reload now, and the
  tile agents' `tile_build` later) builds and reloads at once, waits and
  answers a structured result (`runner.BuildResult`: ok, phase, error, the
  first log lines, generation, duration). It clears what was withheld; the
  tile stays held. Judged by reload now's row of the deployments authority
  table (ruleCode), not a rule of its own.
- Build first: a holding session's own request to its own tile, while its
  saves wait, builds first (one build for concurrent requests); the answer
  says how in `X-XBin-Build` / `X-XBin-Build-Error`; a failed build serves
  the generation before it, as a failed save does.
- One workspace setting, `agentTurnHold`, on by default, turns it off; off
  while unreadable (today's behaviour is the fail-safe).
- A save made as the turn ends, or just before a build now, reaches the
  router only after the watcher's debounce — after the release or the
  build that already read it. The tracker remembers when its own last
  drive of a tile began; a batch whose every save was seen before that
  (and that needs no rebuild the drive didn't do) is neither driven again
  nor remembered. The watcher's batch time is at or after each of its
  writes, so this never drops a save the drive could have missed: a
  watcher running late only costs the second reload it used to cost.

**Why.** An agent's turn saves many times; each save rebuilt and reloaded
the tile, interrupting the people using it with half-done states and
spending builds. Building once at the end of the turn gives one reload of a
finished change, and build now plus build first keep the agent able to see
its code run when it needs to.

**Rejected.** Reusing D119's pause (it pins a checkpoint, persists across
restarts, records a person, needs isolation for backend tiles, and a
person's pause must stay theirs). Holding on the session's status alone
(the gaps above build in between). Building at every turn end whether or
not files changed (a turn that only read builds nothing). A rule of its own
for who may build now (reload now's row already says who changes what a
tile runs). Releasing at the cancel request rather than the cancelled
turn's end (the agent may still be writing; a wedged cancel is one Reload
now away). Holding the tile a fixed moment longer after the last session
lets go, to catch the late batch (a guess at the watcher's delay: too short
under load, and a delay on every turn's build otherwise).
