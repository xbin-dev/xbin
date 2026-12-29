# Protocol: code, git and change proposals

Part of the [protocol reference](/docs/protocol.md), which holds the
conventions every route shares (authentication, tokens, headers) and the
index of these topic pages. This page:
reading a tile's code and git history, writing a tile's file from the
tile window's editor, importing a repository, and cross-tile change
proposals (code PRs).

Rows are paths below `/api/xbin/`; the words before the first full stop
of a row say who may call it.

## Code, git and change proposals

```
GET    /code/tree                  read on the tile, admin OR code[:<component>]. ?component=<path> → {component, files:
                                   [{path,size}], writable} — its files;
                                   writable: true when this caller could
                                   write files there now (PUT below: a
                                   person with terminal on the tile, the
                                   component in no directory nothing is
                                   edited in) — the tile window's New file
                                   and the assistant's edits are offered by
                                   it; each file's own GET still says its
                                   writable. A tile nested in it that was
                                   set apart is left out (below the table).
                                   With writable: false also
                                   readonly, the word for why: access (not
                                   a person with terminal on the tile),
                                   path (a directory nothing is edited in),
                                   sealed, or imported — an imported tile
                                   whose directory was never filled
                                   (docs/imported-tiles.md): files then
                                   lists the commit its main runs, read
                                   from that checkpoint, since the
                                   directory holds nothing.
GET    /code/file                  read on the tile, admin OR code[:<component>]. ?component=<path>&file=<rel> →
                                   {path, content|binary|truncated}; a link out of the tile, or
                                   a file of a nested tile that was set
                                   apart (below the table): 404.
                                   With content also rev — the lowercase
                                   hex SHA-256 of the file's bytes, and the
                                   answer's strong ETag "<rev>":
                                   If-None-Match answers 304, no body
                                   (Cache-Control: private, no-cache) — and
                                   writable: true when this caller could
                                   PUT the file now (PUT below, and the
                                   file is valid UTF-8, a regular file at
                                   its own path). The ETag names the bytes
                                   only: a 304 keeps the writable the
                                   client read with them. With writable:
                                   false also readonly, the word for why: a
                                   PUT's refusal word (access, path,
                                   sealed, imported), binary (not valid
                                   UTF-8) or notfile (a link on the way).
                                   On an imported tile whose directory was
                                   never filled the file is read from the
                                   commit its main runs, readonly:
                                   "imported"; at=head answers norepo.
                                   &at=head: the file as committed at the
                                   component's HEAD, read by git confined —
                                   {path, at: "head", content, rev}, or
                                   absent: true (not in HEAD, or no commit
                                   yet), norepo: true (the component is no
                                   git repository), or binary|truncated
                                   with size, as above. Any other at: 400.
PUT    /code/file                  a person with terminal on the tile (D285). ?component=<path>&file=<rel>,
                                   body {content, base} → {path, rev,
                                   size}: the tile window's editor writes
                                   one file. A person's own session, app or
                                   device, or the owner token, with
                                   terminal level on the tile the file
                                   lies in (a nested tile's own) — the
                                   level a shell there needs; never a
                                   tile's, terminal's or agent session's
                                   credential, view-as, a person's
                                   workspace agent or an LLM key: 403
                                   {error, refusal: "access"}. base is the
                                   rev last read: when the file is no
                                   longer that, 409 {error, refusal:
                                   "changed", rev} (its rev now; "" when it
                                   is gone, or past 32 MiB, or swapped
                                   while the write ran). base "" creates
                                   the file and the directories it needs:
                                   409 {error, refusal: "exists", rev}
                                   when something is there. content is written as sent
                                   (CRLF stays CRLF), to a temporary file
                                   beside it that changes places with it in
                                   one step; what came out is compared with
                                   base again, and a save made in that very
                                   moment goes back to its place (409, as
                                   above). A file some program has open
                                   for writing is waited for, half a second
                                   at most. On a file system that can't
                                   exchange two files (NFS, CephFS) the new
                                   one is renamed over the old one right
                                   after the last look at it. No link
                                   on the way is followed; an existing
                                   file keeps its mode bits, a new one is
                                   0644. Writing what the file holds
                                   writes nothing (200 all the same).
                                   Refused (refusal): content over 512 KiB
                                   413 "size"; a NUL byte in it 400
                                   "binary"; a path under .git, .xbin,
                                   node_modules or data at any depth of its
                                   tile (whichever component path names
                                   it), 403 "path"; a link, a FIFO, a socket, a
                                   device or a directory at the target, or
                                   a link or a file on the way to it, 409
                                   "notfile"; a tile deployment's
                                   checkpoint (component=<tile>+<name>)
                                   400 "checkpoint"; an imported tile whose
                                   directory was never filled 409
                                   "imported" (it has no files of its own);
                                   a body that isn't
                                   {content, base} 400 "body"; an inert
                                   entry or a path in no tile 404; a
                                   sealed component 400. A write is a save
                                   like a terminal's: the watcher reloads
                                   the tile and rebuilds its backend, or —
                                   live reload paused — counts it as the
                                   work tree's drift.
GET    /git/log                    read on the tile, admin OR code[:<component>]. ?component=<path>&limit=N → {repo,
                                   commits:[{hash,short,author,date,subject,
                                   add,del,files}], remote, truncated?, note?}.
                                   From the component's
                                   OWN repo (each component is its own git repo);
                                   add/del/files = that commit's churn; remote =
                                   origin. git's answer is kept to 64 MiB:
                                   past it the commits that fit are listed
                                   (the one it cut into left out, so no
                                   churn is counted short), with truncated:
                                   true and a note in words. note alone:
                                   git failed (commits empty).
GET    /git/diff                   read on the tile, admin OR code[:<component>]. ?component=<path>&rev=<hash> → {repo,
                                   diff, truncated?, note?}. rev empty =
                                   uncommitted changes vs HEAD. Past 64 MiB
                                   the diff is its first 64 MiB, cut at a
                                   line, with truncated: true and a note.
                                   note alone: git failed (diff empty).
GET    /git/activity               read on the tile, admin OR code[:<component>]. ?component=<path> → {repo,
                                   remote, upstreamRef, local:[{t,a}],
                                   upstream:[{t,a}]|null}. Author-date (t, unix)
                                   + author (a) timeline of the component's
                                   history and, if a remote-tracking branch
                                   exists, its upstream — for activity charts.
GET    /git/remote-info            xbin:writer. ?url=<git-url> → {defaultBranch,
                                   tags:[…] (newest first), remote}. git ls-remote
                                   of HEAD and the tags (nothing else the
                                   remote holds is asked for) on a URL to
                                   preview versions before install. 502
                                   "cannot reach the repo: …"; 502 "the repo
                                   lists more tags than can be shown: git
                                   said more than 64 MiB: stopped". It dials
                                   out, so it is held as GET /imports/resolve
                                   is (protocol/imports.md, *Routes that
                                   dial*): 403 not-a-page-request for a
                                   navigation, and for a cookie session
                                   whose request isn't this workspace's own
                                   page's fetch; 429 rate-limited; 503 busy.
                                   Since D295 it reaches the hosts imports
                                   reach (imports.md, *Routes that dial*):
                                   a host that is this server or inside its
                                   network, and that a workspace admin
                                   didn't allow (imports.allowHosts,
                                   imports.privateHosts), is refused before
                                   anything is dialed — 502 {error, refusal:
                                   "unreachable", marker: "private-host",
                                   host}, the imports' sentence; under
                                   --isolate a host that isn't allowed is
                                   reached through the relay (public
                                   addresses alone). It still takes http://
                                   and git:// addresses, ports and a
                                   credential in an https address; one
                                   whose host xbind can't read (a stray %,
                                   more than one @, a host that ends in a
                                   number but isn't an IPv4 address
                                   written in full) is 400 with a sentence,
                                   never dialed.
POST   /git/import                 same authority as /create on the
                                   resolved path. body {url, path?, ref?,
                                   owner?} — clone a
                                   component in from a git remote (GitHub/GitLab/
                                   any git URL); path defaults to apps/<repo>, ref
                                   = a tag/branch. Its origin remote is kept (so
                                   it's updatable). → {path, remote, ref,
                                   pendingGrants}. Rejects local/file:// URLs and
                                   repos with no xbin.json/index.html (a
                                   regular file at the repo's top: a link
                                   there counts as none). The target is
                                   made by this call beneath the workspace,
                                   following no link: 409 "<path> already
                                   exists" for anything there, 409 "can't
                                   import to <path>: a symbolic link or a
                                   file is on the way to it …" before any
                                   git runs. The host rule of GET
                                   /git/remote-info (D295) holds before the
                                   path is made: 502 {error, refusal:
                                   "unreachable", marker: "private-host",
                                   host} and nothing made; the clone runs
                                   through the relay under --isolate for a
                                   host that isn't allowed. http:// and
                                   git:// are still taken.

Cross-tile change proposals ("code PRs", docs/bx.md §code pr). READ visibility
on the target is the whole gate (read = suggest, D48): admins; the target's
own principals; terminals/frames whose driving user can read the tile (D40);
elements holding code[:<target>]. xbind stores proposals under data/prs/ and
NEVER applies one — the target's own plane reviews and `git am`s it in its
terminal. A person's workspace agent reads the PRs of a tile its person can
read — the list, one, its series, always with ?target= — and never files,
comments on or decides one (delegation.md, D431). A `pr` event (read-filtered like the mounts) fires on every
open/comment/state change.

POST   /code/prs                   read gate (above). body {target, title,
                                   message?, base?, series} — open a proposal.
                                   series = git format-patch mbox (≤4 MiB, must
                                   contain a diff), stored verbatim; base = the
                                   target rev it was formatted against (lifted
                                   from the base-commit trailer by bx). → the
                                   PR meta {number, target, from:{component,
                                   user,via} (verified, never self-reported),
                                   title, state:"open", created, …}.
GET    /code/prs                   ?target=<path>[&state=…][&brief=1] →
                                   {target, prs:[…]} (read gate; brief: each
                                   without its message and events, with
                                   comments, how many it has); or ?from=1 → {prs:[…]} — the
                                   caller's own outgoing PRs across targets;
                                   admins with neither param get everything.
GET    /code/prs/summary           any authenticated → {counts: {path: n}} —
                                   open-PR counts, filtered to targets the
                                   caller can read (the shell's proposal badges).
GET    /code/pr                    read gate. ?target=<path>&n=<n> → full meta
                                   + events (the review thread).
GET    /code/pr/series             read gate. ?target=<path>&n=<n> → the raw
                                   mbox, text/plain, byte-exact (review first,
                                   then pipe into `git am --3way`).
POST   /code/pr/comment            read gate. {target, n, body} — append to
                                   the review thread (author ↔ maintainer).
POST   /code/pr/state              {target, n, state, comment?}. merged and
                                   rejected are the TARGET side's call (its
                                   own principals, write-level users, admins);
                                   withdrawn is the author's. Only open PRs
                                   close; no reopen — refile instead. 409 on
                                   double-close. A non-primary deployment's
                                   backend decides none: 403 "deciding a PR
                                   is the primary's act: a non-primary
                                   deployment's backend can't do it
                                   (<deployment>)". A builtin-update
                                   proposal (kind "builtin-update") closes
                                   merged only by a person — an admin, a
                                   user who may write the tile, or a
                                   terminal session in the tile (a
                                   person's, or one the root token opened)
                                   — never by the tile's backend, a frame
                                   of it, a cron job, another tile, a
                                   deployment's terminal, a person's agent
                                   or a view-as session (403): tile code
                                   can't bury an update. Its merged close
                                   records as updated only the files that
                                   contain the update's changes (equal to
                                   upstream's, or carrying them beside
                                   edits of their own — it doesn't parse
                                   code, and a tile's writers can undo a
                                   change afterwards, which then lists as
                                   a local edit);
                                   the others keep their recorded base, so
                                   the update stays offered for them, and
                                   the PR's meta names them: pending
                                   [paths] (absent when none).
```

**A tile that lies in another tile's directory** is read with the outer one: a page's
directory, a build's output, whatever nobody decided anything about. One that was set
apart isn't, for who may not read it: it has an owner of its own, or this person has
`none` on it by name. `/code/tree`, `/code/file` (also `at=head`, and by a link that
leads there), `/git/diff` and `/git/log` of the outer tile leave its files out, and so
does a copy (`POST /clone`, `POST /templates/new`), as a session on the outer tile does
([isolation.md](/docs/isolation.md)). The outer tile's own page and backend read its
whole directory. Its git repository isn't rewritten: what was committed there of the
nested tile can be read with git in a session on the outer tile and in a clone.
