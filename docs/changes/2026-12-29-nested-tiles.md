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
  without its directory.

**What the outer tile's git repository holds of it is not closed.** Files of the
nested tile that were committed there can still be read with `git show`: in a
session on the outer tile, and in a copy made with `POST /clone`, which has the
repository with its history. xbind's own first commit of a tile takes in what
lies in its directory then, also a tile that had no repository of its own yet.

## Who's affected

- A member who changed or read such a tile's files through the outer one and has
  no access to it of their own.
- Another tile with a `code` grant on the outer one, or a person's workspace
  agent, that read them the same way.

Not affected: whoever may read the nested tile, admins among them, and the outer
tile's own page, backend and build as xbind runs them. (A build started by hand
in such a session doesn't find those files.) Nor is a tile that nobody gave an
owner or an access of its own: every directory with an `index.html` is a tile, so
a tile's own pages and builds are among them, and they stay as they were. Giving
*somebody else* access to a nested tile doesn't set it apart.

## How to migrate

**Give the member access of their own to the nested tile**, on its access page or
through an organisation they are in ([auth.md](/docs/auth.md)). If they have
`none` on it by name, change that entry: it outweighs what an organisation gives.
`read` shows its files, read-only, in their sessions on the outer tile, from the
next one they start; `terminal` lets them open a session on it. For a change in
both, start one session on both tiles ([several-tiles.md](/docs/several-tiles.md)).

**A tile** that read the files through the outer one needs a grant of its own,
`code:<nested tile>`. With it the outer tile's path works again too.

**Take the nested tile out of the outer tile's git repository**, once, in the
outer tile's own directory:

```
git rm -r --cached <its directory>
echo '/<its directory>/' >> .gitignore
git add .gitignore && git commit -m "a tile of its own"
```

That deletes nothing on the disk. Until then its files read as deleted in such a
session, and `git stash` and `git restore .` fail there. **Don't make that commit
in another clone and pull it into the tile's directory: the pull deletes the
nested tile's files.** What was committed before stays in the outer repository's
history. If it mustn't be read there, that history has to be rewritten.

## Why

The nested tile was given to somebody else, or the member was kept out of it by
name, and its files were open and writable to them all the same.
