# A member no longer makes a tile of a directory that is already there

A security fix: it closes a hole present in every release up to v0.3.85.
What was a `200` is now a `409` for some creations.

## What changed

`POST /api/xbin/create`, `POST /api/xbin/templates/new` (and the dry run a
person's agent is shown) and `POST /api/xbin/builtins/import` made a tile of
a directory that was already at the path, with whatever files were in it:
`/create` added its scaffold beside them, template instantiate and builtin
import wrote over them. The files — a removed tile's (its `xbin.json`
deleted), an admin's scratch directory — became the new tile's, and its
owner could read them, though nothing had decided they may.

Now a directory at the path that holds files and isn't a tile becomes a
tile only for:

- a workspace admin;
- unattributed automation holding the workspace-management grant (the
  manager tile, driven by no person);
- the path's recorded owner, when that owner is the person themselves (their
  own removed tile);
- an admin of the org that owns the path.

Anyone else — a member, and an org member who holds the org's Create
permission but isn't its admin — gets
`409 {"error": "can't create <path>: a directory with files in it is there,
and it isn't a tile — only a workspace admin can make a tile of a
directory's files; pick another path"}` (a person's agent is told
`can't create <path>: the place is taken — pick another path`). Nothing is
written. A new path and an empty directory work as before.

The same rule now decides who takes the state a removed tile left at its
path (grant rows, bindings, vault, others' access entries — the leftovers
`/create` lists in a `403`): the path's owner is exempt only when that is
the person, or an admin of the owning org. An org member with Create who
isn't its admin gets the `403` listing them, as anyone else.

Clone and git import never took an existing directory, anyone's: unchanged.
`bx new` without `--owner` writes on the host as the operator and still
scaffolds into an existing directory, never overwriting its files.

## Who's affected

A member — or an org member with Create who isn't the org's admin — who
creates a tile (through the shell's *New tile*, the manager tile, `bx new
--owner`, a template or a builtin) at a path where a directory with files
already sits and isn't a tile. Typically: a removed tile whose directory
stayed, re-created by someone other than its owner; or an org's removed
tile re-created by a member instead of the org's admin.

## How to migrate

Pick another path for the new tile. To keep what is in the directory,
ask a workspace admin — or, for an org's tile, the org's admin — to create
the tile there (they may), or to move or remove the directory first.

## Why

What a creation writes must be what was decided: a new tile's owner reads
its files, and the decision (the path rule, the guards) never looked at
what was already in the directory. The org case is the same: holding the
org's Create permission lets a member make new org tiles, not read what an
org tile the member couldn't read left behind (the sweep of 2026-11-27, H2;
fix round F4).
