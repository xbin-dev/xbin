# How many people's instances run at once follows from the memory they take

**A changed default.** Nothing stops working, and as many people get in as
before. Read on if you want a fixed number, or if something of yours reads
`maxRunning`.

## What changed

Each person who uses a tile that keeps people apart has an instance of its
backend. Each was reckoned at 96 MB, whatever it took: with 4 GB of memory ten
of one tile and 21 in all ran at once, and never more than 32 and 128.

- What counts now is **the memory they take**. One tile's people may have a
  quarter of the server's memory together, everybody's instances half of it.
  With 4 GB that is some three hundred people of a small tile.
- As many as got in before still do, whatever they take. Who comes after them
  also needs the memory to be free: an eighth of it (256 MB to 2 GB) stays so.
- Of many who come at the same moment, a few start at a time. The others wait for
  some seconds.
- While the server is short of memory (less than a sixteenth is free, 128 MB to
  1 GB), the instances that nobody used for the longest stop. None that is in
  use, or that somebody has open. The next request starts them again.
- `GET /api/xbin/partitions?tile=`: **`limits.maxRunning` is no longer the same
  at every look** where no number was set. It says how many could run at once as
  things are now, and the new `byMemory` is `true`.

A number that an admin or a tile manager set works as it did.

## Who's affected

- Servers where people's instances should leave more room to something else than
  half of the memory: more of them may run now.
- Scripts and pages that take `limits.maxRunning`, `workspace.maxRunning` or
  `defaults` for a constant.

## How to migrate

An admin sets a number, for the workspace or for a tile:

```sh
bx partition limits --max-running 21            # the whole workspace
bx partition limits apps/crm --max-running 10   # one tile; 0 clears it
```

A script reads `byMemory` beside `maxRunning`, and `atMost`, which is the number
that was set, if one is.

## Why

A small backend takes 3 MB for a person, not 96. The eleventh person was turned
away from a server that had most of its memory free.
[partitions.md](/docs/partitions.md), *Limits*, has the rule in full.
