# A tile set apart inside another tile's directory is closed through the outer one

**BREAKING for a member who works on such a tile through the outer tile**: in
its terminal or agent session, or in the code view and its API. A security fix
(2026-12-29). [isolation.md](/docs/isolation.md) has the rule in full.

## What changed

A tile can lie in another tile's directory. It is *set apart* from that one when
it has an owner of its own, or when the member who asks has `none` on it by
name. Where they may not read it:

- **In their terminal and agent sessions on the outer tile** its directory is
  empty and read-only. Its files were there, writable.
- **`GET /code/tree`, `/code/file`, `/git/diff` and `/git/log`** with the outer
  tile as `component` leave it out: a file of it is a `404`, also where a link in
  the outer tile leads to it.
- **A copy of the outer tile** (`POST /clone`, `POST /templates/new`) comes
  without it.

## Who's affected

- A member who changed or read such a tile's files through the outer one and has
  no access to it of their own.
- Another tile with a `code` grant on the outer one, or a person's workspace
  agent, that read them the same way.

Not affected: admins, who may read the nested tile, and the outer tile's own
page, backend and build. Nor is a tile that nobody gave an owner or an access of
its own: every directory with an `index.html` is a tile, so a tile's own pages
and builds are among them, and they stay as writable as the tile around them.
Giving *somebody else* access to a nested tile doesn't set it apart.

## How to migrate

Give the member access of their own to the nested tile, on its access page or
through a group or an organisation ([auth.md](/docs/auth.md)): `read` shows its
files, read-only, in their sessions on the outer tile; `terminal` lets them open
a session on it. For a change in both, start one session on both tiles
([several-tiles.md](/docs/several-tiles.md)). A tile that read the files through
the outer one needs its `code` grant on the nested tile.

In the outer tile's git repository, files of the nested one that are tracked
there read as deleted in such a session. Don't commit that: remove them from the
outer repository once (`git rm --cached`), as somebody who may read both.

## Why

The nested tile was given to somebody else, or the member was kept out of it by
name, and its files were open and writable to them all the same.
