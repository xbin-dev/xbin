# Sessions on several tiles

A terminal or a coding agent's session can have several tiles instead of one
(D441). It is for one change that has to fit in all of them at once: an API
that three other tiles call, a name that six tiles show. The agent has the
source of every one of them, writable, and what it changes goes live together.

Everything else is what a session on one tile does. This page says what is
different.

- The **first** tile is the one the session starts in, the one it was started
  from. The **others** stand beside it.
- There is no list of tiles that is kept or has a name. The set belongs to the
  session and doesn't change while it runs. *Add tiles* opens the session again
  with its conversation and one tile more: when its turn ends, if one runs. xbin
  sees to that whoever still watches, and what you write meanwhile goes in after it.
- At most 50 tiles.

## Starting one

- **In a tile's window**: *Add tiles* on the start screen, then Bash or a coding
  agent as always. The list offers last time's tiles, the ones this tile calls
  and the ones that call it, and says of each who else can edit it. A running
  session on several tiles has *Add tiles* in its head, behind the chip that says
  how many. One on a single tile has it in its tab's menu (a right click on the
  tab) and, in a narrow window, among its settings in the status bar. The iOS app
  has the same: *Add tiles* where a new session starts, and behind the tiles' icons
  at a session's head.
- **From a shell**: `bx agent run --tile apps/orders --tile apps/shop
  --tile apps/stock "<prompt>"`. The session starts in the first one. Run it in a
  terminal that has all of these tiles, or from a `bx` that is signed in as you. A
  terminal on one tile starts sessions on that tile alone: use *Add tiles* there.
- **Your workspace agent** starts one when you ask it for a change across tiles.
  You approve it once: every tile stands on that one approval with why it is
  needed, who else can change it and a tick you can take away
  ([workspace-agent.md](/docs/workspace-agent.md#several-tiles)).
- **Over HTTP**: `tiles` on `POST /api/xbin/term/sessions`, or repeated on
  `/ws/term` ([protocol/agents.md](/docs/protocol/agents.md),
  [protocol/terminals.md](/docs/protocol/terminals.md)).

It works on every tile you may open a terminal on, and only while you may: each
tile is asked for when the session starts and whenever you come back to it. One
that doesn't pass refuses the whole start, by name. Nothing opens in part.

The session is yours alone. An admin sees that it runs, whose it is and on what,
and can end it: the group *Multi-tile* in the admin console's Sandboxes, with
*Stop*, and the table of that name in its Resources. What it uses is counted
there and in none of its tiles. Nobody else reads, answers or drives it, and no
other session on one of its tiles either. Your workspace agent sees it while its
conversation may see every one of the tiles, and drives only one it started.

## What the session has

- **The files.** Each tile lies at its usual path, `$XBIN_WORKSPACE/<tile>`, and is
  writable. The rest of the workspace is read-only, as in every session. Each
  tile is a git repository of its own, so a change is a commit in each.
- **A token for each tile.** `$XBIN_COMPONENT`, `$XBIN_TOKEN` and
  `$XBIN_DEPLOYMENT` are the first tile's, so what is written for one tile works.
  `$XBIN_TILES` holds them all: a JSON object from each tile to its token, `""`
  for a tile whose API the session doesn't have. It isn't set in a session on one
  tile. Each token acts as its own tile and as no other, and can do what a session
  on that tile alone could.
- **Your home**, when each tile is yours alone or one whose source you trust. Else
  the fresh home of the first tile. The question at the start names every tile that
  others can edit, and one answer holds for all of them. So does the home chip in the
  session's status bar: it lists the tiles that keep your home out, and one press
  trusts them all ([agent-signins.md](/docs/agent-signins.md)). Where tiles added to a
  session move it from your home to a fresh one, its agent starts without its memory and
  is told what was said.
- **The network, coding agents and models** that every one of the tiles allows.

A session counts once for you and once for the workspace, and once for each
organisation that owns one of its tiles ([isolation.md](/docs/isolation.md#sessions-per-person-d320)).

## bx

A command is for one tile, with that tile's token:

1. the tile it names: `bx logs apps/shop`
2. else the tile whose directory you stand in: `cd "$XBIN_WORKSPACE/apps/shop" && bx build`
3. else the first tile.

Where a command has no place for a tile, `-t` names it: `bx -t apps/shop code prs
--from`. A refusal says which tile the command acted as.

`bx token apps/shop` prints that tile's token, for `curl`:

```
curl -H "Authorization: Bearer $(bx token apps/shop)" "$XBIN_URL/api/apps/shop/items"
```

A call from one of the tiles to another is worth trying as the caller, with the
caller's token: it needs the caller's grant, as it does in the running backend.

## When it goes live

As with one tile: when the agent's turn ends, by itself.

- From the moment the agent has its prompt until its turn ends, all of its tiles
  are held: nothing it saves reloads or rebuilds.
- Then every tile it changed is built, all at once. When the last is compiled, each
  new version starts beside the old one, and they take over together when the last is
  up: a new version meets another tile's old one for milliseconds, not for as long as
  the slowest build takes. The pages reload after that.
- Pages that are open don't change before that. Somebody who opens or reloads one
  while the agent works gets its files as they are saved then, with the backends
  from before.
- A tile whose backend isn't running is built and started too, so that you don't have
  to open it to learn whether it works. The others don't wait for it, and it stops
  again when nobody uses it. In a session on one tile it starts with its next request.
- A tile that doesn't build or start keeps the version it had, and the others go
  live. xbin tells the agent what the compiler said, and it goes on by itself, twice
  in a row at most. One that doesn't start is first started once more, beside the new
  versions of the others: it may have asked one of them for what is new there.
- If you write again before all of it is built, a tile that isn't built yet and that
  the agent changes again goes live when that turn ends. The others don't wait for it.
- While all wait for the last one, each runs twice, and needs its memory twice. Where
  there isn't that much free, they take over one after the other instead, and new
  versions meet old ones for as long as that takes.
- Of a partitioned tile ([partitions.md](/docs/partitions.md)) the global instance is
  started, and people's own instances that run are built again. One that has no global
  instance and that nobody uses is built when somebody opens it, and only then is it
  known whether it builds.
- A tile whose live reload is paused, that follows a branch or that another agent is
  working on does what it does in any session, and the answers say so.
- What a tile does by itself, a reminder it sends from a loop or a chat connection it
  holds, both of its versions do while the new one waits for the others: for seconds as
  a rule, five minutes at most. On one tile it is as long as its own start takes. If it
  mustn't happen twice, have the tile take a lock or mark what is done in its data
  ([elements.md](/docs/elements.md#runtimes--backend-lifecycle)).
- A terminal holds nothing: what you save in a shell is live at once, tile by tile.

Before its turn ends, an agent tries its work with `tile_build`: without a tile it
builds every tile with changes, together, with an answer for each. A call with the
session's own token to one of its tiles builds what it saved first, in all of them.
When the agent asked you something in between, what it had written until then is being
built already: both wait for that and say how it went.

## For the agent

The agent is told its tiles at the start: their directories, their names, who calls
whom among them, and that each tile's own `AGENTS.md` holds in that tile. It gets the
others as further directories in its own setting, so it doesn't ask before it reads
or changes a file there where it wouldn't in the first one.

- Name files by their whole path.
- Read a tile's own `AGENTS.md` before you change that tile.
- Write the whole change first, in every tile and its pages, then call `tile_build`:
  what it builds is live for everybody, as at the end of the turn.
- `bx preview 'apps/shop?track=7' --text` says what a tile's page shows, at such a link
  or without one, and where the picture of it lies ([bx.md](/docs/bx.md)). It presses
  nothing.
- `tile_status` says a line on each tile. `tile_logs`, `tile_deploy` and
  `tile_deployment` take a `tile`; without one they mean the first
  ([agent-tools.md](/docs/agent-tools.md)).
- A sub-agent has the same tiles as the session that started it.
- In xbin Agent, "Always allow edits in apps/shop" holds for that tile. Searches
  without a path look in every tile.

## What follows from it

- **The code of each tile runs in the session**: its tests, its build scripts, its git
  hooks. It runs with write access to the other tiles and with their tokens. Whoever
  can edit one of the tiles can reach the others through it. Put together what you
  would trust together.
- **While the agent's turn runs, everybody's saves in all of its tiles wait**, as they
  do on one tile. *Reload now* in a tile's window lets that tile go.
- **An agent that stops in the middle to ask you something lets go**, and what it has
  written so far goes live. An agent that works without asking doesn't stop.
- **The new version of a tile starts while the old one serves**, on the same data, and
  waits there until the last of the others is up. One that changes its stored data when
  it starts, a new column in its database say, leaves the old one with that until then:
  as long as the tiles take to start, never as long as one of them takes to build. The old
  one only fails then if what it reads was replaced or dropped: the agent is told to add
  a column or a table instead.
- **Taking a change back is git's**, tile by tile. There is no single press for all of
  them.
- **It ends like a session on one tile, when any of its tiles would end it**: a tile
  deleted, its source no longer trusted, its partition switched. Before it ends it
  says which tile and why. After a tile was deleted its conversation can be resumed
  without that tile, unless it was the first.
- On partitioned tiles the session's conversation is deleted with your partition of any
  of them.

## Limits

- 50 tiles.
- A person's session has the memory limit of a session on one tile, times the number of
  its tiles, four at most. An admin's has none, as on one tile.
- One session has one network scope, one coding agent and one model: what one of the
  tiles forbids isn't offered.
- Scheduled jobs run on one tile.
- When some of the tiles don't build, the others still go live. There is no holding all
  of them back for one.
