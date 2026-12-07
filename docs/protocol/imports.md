# Protocol: imported tiles

Part of the [protocol reference](/docs/protocol.md), which holds the
conventions every route shares (authentication, tokens, headers) and the
index of these topic pages. This page: importing a git repository, or a
folder of one, as a tile whose code stays the repository's (D288), and what
the rest of the API answers about such a tile. What an imported tile is, for
people: [imported-tiles.md](/docs/imported-tiles.md).

Rows are paths below `/api/xbin/`; the words before the first full stop
of a row say who may call it.

## Imported tiles

```
GET    /imports/resolve            whoever may create a tile. ?source=<text>[&ref=<branch|tag|commit|latest>][&signin=<id>]
                                   → {source: {spec, url, folder, follow: {kind, name?}},
                                   defaultBranch, tags: [version tags, newest
                                   first, at most 50], tagPrefix, version: {commit, tag?,
                                   subject, committed}, tile: {title?, runtime,
                                   hasIndex, uses: [{target, role}], partition?,
                                   native?} | null, notATile?: "<sentence>",
                                   refused?: {refusal, error}, suggestedPath,
                                   notes: ["<sentence>"], movedFrom?} — what a source is,
                                   before anything is made. source is what a
                                   person types: host/path[/folder][@ref] (Go's
                                   form for a module; source.spec answers it
                                   so), a git address (https://…, git://…,
                                   ssh://…, git@host:…; the folder after .git/
                                   or //), or a browser address of a known
                                   host (…/tree/<ref>/<folder>). Where the
                                   repository ends, on a host that isn't
                                   github.com, codeberg.org or bitbucket.org
                                   and a path without .git or //, is asked of
                                   the host as go get asks (its go-import tag;
                                   imported-tiles.md §Importing one), then
                                   probed. A source whose address redirects is
                                   followed to look: source is where the chain
                                   ends, in its own canonical form — what an
                                   import of it records: a record never keeps
                                   an address that redirects — and movedFrom
                                   the source as typed (its canonical spec).
                                   One look-up makes at most 12 requests of
                                   xbind's own and takes at most 90 s.
                                   follow.kind is branch (name: the branch),
                                   tags (the highest version tag) or pin (name:
                                   one tag or commit). tags are the source's
                                   version tags whatever it follows, and
                                   tagPrefix their prefix ("calendar-" of
                                   calendar-v1.2.0; "" for the repository's own
                                   v1.2.0, or none), so a look-up of a branch
                                   can offer them too. version is the commit
                                   that names now. tile is what the folder
                                   declares (its xbin.json, and whether an
                                   index.html is there); null with notATile when
                                   it has neither, or its xbin.json doesn't
                                   parse. refused says what POST /imports would
                                   refuse it for on this host (not-a-tile,
                                   isolation, uses), with the sentence.
                                   suggestedPath is a free path for it. It
                                   dials out (git ls-remote of the source, then
                                   a fetch of that one commit into a directory
                                   of xbind's own, removed again): 403 for a
                                   view-as session or a preview. signin names
                                   a draft sign-in of the caller's its runs
                                   use (*Sign-ins* below; 404 signin for one
                                   that isn't theirs, 400 signin for one made
                                   for another host). Refusals
                                   {error, refusal}: 400 address (not a
                                   repository address), 404 ref (no such branch,
                                   tag or commit — and a commit named by its
                                   id, whole or abbreviated, that the
                                   repository doesn't publish: no branch or
                                   tag names it and it isn't among the default
                                   branch's last 1000 commits, whether or not
                                   the host would hand it out), 404 folder (no such folder at
                                   that commit), 502 unreachable, 504
                                   unreachable (no answer in time), 502
                                   host-key and 503 signin-unavailable (*Sign-ins*
                                   below). A refusal of a host carries
                                   needsSignIn and signin when they apply
                                   (below). 501 on an
                                   xbind without a git source. A GET that
                                   dials: see *Routes that dial* below (403
                                   not-a-page-request, 429 rate-limited, 503
                                   busy). An empty source dials nothing and
                                   answers 400 address to anyone who may ask.
POST   /imports                    same authority as /create on the resolved path. body {source, path?,
                                   owner?, follow?: {kind, name?}, policy?:
                                   {mode?, wait?}, dryRun?, signin?, commit?, exact?} → {path, import,
                                   pendingGrants: [{from, target, role}], notes,
                                   checkpoint, deploy, owner?} — import the
                                   source as a tile at path (default: resolve's
                                   suggestedPath). The tile's directory is made
                                   and stays empty; its main deployment, the
                                   primary, is pinned to a checkpoint of the
                                   source's commit (checkpoint: its id; deploy:
                                   the id of its first deploy, followed with GET
                                   /deployments/log?tile=&id=). import is the
                                   object below. follow chooses what it follows when
                                   the source's text doesn't (400 ref when the
                                   repository has no such branch or tag);
                                   policy is the tile's own update policy: mode
                                   "auto" | "notify" | "" and wait, a duration
                                   ("0s", "24h") or "" — empty takes the
                                   workspace's. signin: a draft sign-in of the
                                   caller's, which its runs use and which
                                   becomes the tile's once it stands
                                   (*Sign-ins*). commit: the version the
                                   look-up showed (its version.commit, whole):
                                   the import is of that commit or nothing —
                                   409 moved with commit (the one the source
                                   names now) and a sentence when it names
                                   another by then; look again. exact: the
                                   look-up must end on the repository the
                                   source names — 409 elsewhere with source
                                   (where it ended) when it followed a move,
                                   or the host's go-import page named a
                                   repository on another host (an agent's
                                   line is applied so: delegation.md).
                                   dryRun: true answers {dryRun,
                                   path, import, pendingGrants, notes, movedFrom?} — what
                                   it would create, every refusal that can be
                                   known without making the tile judged — and
                                   makes nothing. Refusals, each leaving the
                                   workspace as it was: resolve's own; 400
                                   not-a-tile; 409 isolation (the tile has a
                                   backend and this host runs nothing
                                   isolated); 400 uses with missing: [targets]
                                   (it uses a resource or a tile that doesn't
                                   exist here); 409 "<path> already exists"; 409
                                   while tile deployments are switched off; the
                                   checkpoint caps' 409; /create's 403s. 403 for
                                   a read-only session. 501 on an xbind without
                                   a git source. 429 rate-limited and 503 busy
                                   as every route that dials (below).
GET    /imports                    read on the tile. [?tile=<path>] → {defaults: {mode, wait, every},
                                   items: [{tile, import, state, effective:
                                   {mode, wait, every}, can: {check, update,
                                   settings}}]} — the imported tiles the caller
                                   may read, or one (404 when it isn't
                                   imported). defaults is the workspace's
                                   update policy ({auto, 24h, 24h} where it
                                   sets none: a version installs a day after
                                   xbind first saw it, D294); effective the
                                   one in force for the tile (its own, where
                                   set). state is
                                   what xbind last saw of the source: an empty
                                   object until it has looked; its fetch:
                                   {failures, next, error} is there while
                                   fetching the source's versions fails —
                                   xbind fetches nothing for the tile by
                                   itself before next (an hour after the
                                   first failure, four more after the
                                   second, then the tile's daily instant),
                                   whatever is published meanwhile; a fetch
                                   that goes through ends it. can says what
                                   the caller could do: check (ask the source
                                   what it publishes: write on the tile),
                                   update and settings (a tile manager, in
                                   their own session). Someone who may read the
                                   tile and not write it gets import as {spec,
                                   url, folder, follow, current: {commit, tag?,
                                   subject, committed}} and every can false:
                                   the source and what runs, nothing of how
                                   its updates stand. state.moved: {to, url,
                                   since, from, again?} while the import's
                                   address redirects: nothing installs from
                                   it, checks observe nothing as installable
                                   and keep to (the canonical spec it answers
                                   at now; url that address) current, and
                                   the managers are told once (alert
                                   import-moved). again: the old address
                                   answers by itself again and the move was
                                   never followed — held until POST
                                   /imports/moved. For the write audience
                                   an item also carries next: {commit, tag?,
                                   subject?, seen, installsAt?} — the newest
                                   version seen, and when it installs by
                                   itself (mode auto, not held, not failed or
                                   waiting for a review; in the past: as soon
                                   as it can) — and installing: {commit, tag?,
                                   by, deploy?} while an install runs, and
                                   a pinned import newerTags: [the version
                                   tags above it a person's check saw], and
                                   signin: {id, kind, scope, host, username?,
                                   keyType?, fingerprint?, canBePostQuantum?}
                                   when its runs use a sign-in (its own, or
                                   the workspace's for its address; D296).
                                   effective.error says why the policy reads
                                   notify when a setting can't be read. A
                                   person's workspace agent reads the person's
                                   rows less the tiles their orgs keep it out
                                   of.
POST   /imports/check              write on the tile. body {tile, install?} → the item (as GET /imports
                                   answers it), and deploy when an update
                                   started — ask the repository what it
                                   publishes now (one git ls-remote) and,
                                   unless install is false, apply the tile's
                                   policy: a version whose wait is over
                                   installs (mode auto), its managers are told
                                   (notify). install false only looks: nothing
                                   is recorded, nothing installs. Only a
                                   person's own session's check (and the
                                   admin tile's frame under their login)
                                   applies the policy: a person's workspace
                                   agent only looks, whatever it sends, and so
                                   does a tile's own session — a terminal's or
                                   a coding agent's token, which lives in the
                                   tile's sandbox — whose answer then carries
                                   note, the sentence that says so (D293). A
                                   check that can't reach the
                                   repository is no error: state.check.error
                                   says why. One check per tile at a time; a
                                   second within 30 s gets the first one's
                                   answer, unless the import was changed in
                                   between (an update or a roll back, a hold,
                                   a resume, its settings) or the hosts
                                   imports may reach changed (D295:
                                   imports.allowHosts, imports.privateHosts),
                                   or a sign-in it would use was made,
                                   replaced, removed or trusts another host
                                   key (D296: the tile's, or a workspace's
                                   for any tile): then it is a check of its
                                   own.
POST   /imports/update             a tile manager, in their own session. body {tile, to?, expect?} →
                                   {deploy, item} — install a version now,
                                   whatever the wait, the mode, a failure or a
                                   review: the newest version seen, or to — a
                                   version seen (its tag, its commit or 7+ of
                                   its hex digits), or one the tile ran before
                                   from the source it follows now (a roll
                                   back: updates are then held at it; the
                                   deploy log's import field names them — a
                                   tile that followed another repository
                                   before can't be rolled back to that one's
                                   versions).
                                   Any other commit is refused: 400
                                   unknown-version — and so are hex digits
                                   that name more than one of those versions:
                                   send the whole commit id (what GET /imports
                                   answers) to install the version that was
                                   looked at; seven digits are no more than a
                                   convenience. expect is the commit main
                                   runs as the caller saw it: 409 moved when it
                                   runs another now. deploy is the deploy's id;
                                   the build goes on after the answer, and the
                                   item and the imports event say how it
                                   ended. A version whose files are the ones
                                   main runs (a commit or a tag that left the
                                   tile's folder as it was) builds and
                                   restarts nothing: its deploy has ended by
                                   the answer, current with it. 409
                                   up-to-date, pinned, busy (another version
                                   is being installed); 502 unreachable.
POST   /imports/fetch              a tile manager, in their own session. body {tile, commit} → {checkpoint}
                                   — bring a version seen into the tile's stage
                                   and record its checkpoint, deploying
                                   nothing: what GET /deployments/diff?to=
                                   compares main with. 400 unknown-version for
                                   a version not seen, and for digits that
                                   name two of them.
POST   /imports/settings           a tile manager, in their own session. body {tile, policy?: {mode, wait},
                                   follow?: {kind, name?}, hold?, signin?} → the item,
                                   and deploy when a changed follow started an
                                   install — at least one of them. policy is
                                   the tile's own (an empty field takes the
                                   workspace's); a changed follow is checked
                                   first (400 unknown-version when the
                                   repository publishes no such branch or
                                   tag, or — for a pin on a commit id — doesn't
                                   publish that commit, with what to pin
                                   instead; nothing changes), then what was seen of
                                   the old one is forgotten and the new head
                                   installs unless updates are held. hold true
                                   holds updates at the version main runs,
                                   false resumes them: xbind checks the
                                   repository at once instead of at the
                                   tile's daily time (a pin isn't checked),
                                   and what waited, or what it finds, may
                                   install at once. signin: a draft sign-in of
                                   the caller's for the tile's host becomes the
                                   tile's (in place of its own of that kind),
                                   before the rest is done. 400 invalid for a
                                   mode or wait that is no setting.
POST   /imports/detach             a tile manager, in their own session. body {tile} → {tile} — stop
                                   following the repository: the tile keeps
                                   running the version it runs, as an ordinary
                                   tile whose main is pinned, and the usual
                                   rules apply from then. 409 busy while an
                                   update is being installed.
POST   /imports/moved              who may change the tile's import settings, in their own session. body {tile, to} | {tile,
                                   stay: true} → the item, note? — the tile's
                                   repository moved (state.moved). With to
                                   (state.moved.to): Follow it there — xbind
                                   follows the chain again and it must end at
                                   to (else 409 moved with to, where it ends
                                   now: look again), the new address must
                                   answer (502 unreachable), the record's
                                   spec and url become it (import.movedFrom
                                   keeps the old spec: a roll back still
                                   reaches the versions it ran there; what it
                                   follows, its policy and a hold stay), and
                                   it is checked at once; where the old
                                   address answers by itself again, the
                                   address the move led to is followed. A
                                   tile sign-in for the old host is removed
                                   when the host changes (note says so). With
                                   stay: the old address, which answers by
                                   itself again, is kept — the move is
                                   forgotten and updates resume (409 moved
                                   with to while it still redirects). 409
                                   not-moved when there is nothing to follow.
                                   Under the dial gate (*Routes that dial*).
                                   Every other act on a moved import that
                                   would install or fetch (update, a changed
                                   follow, fetch) is 409 repository-moved,
                                   with to.
POST   /imports/attach             a tile manager, in their own session. body {tile, source, follow?:
                                   {kind, name?}, policy?: {mode?, wait?},
                                   dryRun?, commit?, expect?, seq?, signin?, exact?} — make an existing
                                   tile follow a repository, in place: its main
                                   runs the source's version from then on and
                                   updates with it; its path, data, secrets,
                                   grants, deployments and files stay (D292).
                                   source, follow, policy, signin and exact
                                   are POST /imports' (the act makes the
                                   draft the tile's; a source that redirects
                                   is followed to where it is, and that is
                                   recorded). dryRun: true answers {dryRun,
                                   source, version, commit, checkpoint, same,
                                   changed?, impact, seq, note?, notes,
                                   movedFrom?}: commit
                                   is the version's commit id, whole (also
                                   version.commit) — what the act sends back;
                                   checkpoint is
                                   the version's (recorded, so GET
                                   /deployments/diff shows what differs — only
                                   named for a tile without deployments); same
                                   is true when its files are exactly what
                                   main runs now, false when they differ
                                   (changed: how many files), and null with a
                                   note for a tile without deployments, which
                                   has no checkpoint to compare and gets none
                                   from a dry run; impact is a deploy's
                                   (code, pausesLiveReload, reloads,
                                   partition); seq is the record's. The act
                                   answers {deploy, item, notes}: deploy is the
                                   id of the deploy that puts the version on
                                   main (how import; when main already ran
                                   that very checkpoint, pinned, nothing is
                                   built or restarted and the deploy has
                                   ended by the answer: its log entry names
                                   the version, as every install's), item the
                                   tile's GET /imports item once it follows —
                                   at once for a tile without a backend, null
                                   while a backend's deploy runs: follow it
                                   with GET /deployments/log?tile=&id=&wait=.
                                   The record changes once, where the deploy's
                                   swap commits: main pinned, live reload off
                                   main when it followed it (it stays on
                                   another deployment), and import with
                                   seeded: {commit: "", at, by} — the tile's
                                   own files, adopted. A deploy that doesn't go
                                   through leaves the tile as it was, a tile
                                   without deployments included. commit (the
                                   dry run's, all 40 digits; 400 otherwise) and
                                   seq bind the act to what was looked at: the
                                   act installs that commit or nothing — 409
                                   moved when the repository names another
                                   version by then (look again), 409 when the
                                   record's seq moved — and on a protected
                                   primary both are required (400). expect, the
                                   dry run's checkpoint id, is still compared
                                   when sent (409), and is not required: a
                                   short id, it can't bind a review by itself
                                   (D293). Refusals
                                   {error, refusal?}: resolve's own; 403 for
                                   anyone but a tile manager in their own
                                   session, judged before anything dials out
                                   and before whether the tile exists (404
                                   "no such tile" is a manager's answer: a
                                   caller who couldn't manage a tile at that
                                   path gets the 403 whether one is there or
                                   not);
                                   409 imported (it follows a repository
                                   already); 409 for a tile whose primary isn't
                                   main, workspace chrome, a holder of an xbin
                                   grant and a name with '+' (none could have
                                   an editable deployment); 400 not-a-tile; 409
                                   isolation; 400 uses with missing; 409 while
                                   tile deployments are switched off. 403 for a
                                   read-only session. 501 on an xbind without a
                                   git source. Never a workspace agent's call.
```

Every act answers 404 `not-imported` for a tile that isn't imported — to
someone who could have done the act; 403 for anyone else — and 501 on an
xbind without imported tiles. Errors are `{error, refusal?, docs}`: `error`
is a sentence for people, `refusal` a word for clients. A source refused for
its host (below, *Routes that dial*) adds `marker` and `host`, on the
routes that look and on the acts alike.

### Routes that dial

`GET /imports/resolve` (`?tile=<path>`: the look-up of that imported
tile's Change… form, which runs with the tile's own sign-in — for someone
who may change the tile's import settings, in their own session or through
the admin tile's frame; never a tile's credential: 403), `POST /imports`,
`POST /imports/attach` and the
older `GET /git/remote-info` ([code.md](/docs/protocol/code.md)) make xbind
talk to a git host for the caller, against an address the caller chose; so
do `POST /imports/signins` for an ssh key and `POST
/imports/signins/{id}/hostkey` (*Sign-ins* below), under the same gate.

The three imports routes, and every check and install the update service
makes, reach (D293, D295; [imported-tiles.md §Which
hosts](/docs/imported-tiles.md#which-hosts)):

- a host a workspace admin **allowed** — the workspace setting
  `imports.allowHosts` lists it ([workspace.md](/docs/protocol/workspace.md)),
  or `imports.privateHosts` is true and it has an address inside the
  server's network — on the server's own network, whatever its addresses,
  over https, ssh, http or git;
- any other host over https or ssh, and only where every address it has is
  public. Under `--isolate` its git runs through xbind's relay, which
  connects to public addresses alone. An ssh host that isn't allowed is
  refused only when it is the server itself: a loopback address
  (`127.0.0.0/8`, `::1`) or an unspecified one (`0.0.0.0`, `::`, which
  Linux connects to this host), IPv4-mapped forms included.

A name entry matches the source's host as typed (any case, without its port
or a trailing dot) and no other name; `*.x` matches the names under `x`; an
address or a range matches an **address typed** inside it, never a name by
what it resolves to (git would resolve that name again; since the review
of 2026-12-07 a name is allowed by a name or `*.` entry alone). A run on
the server's own network for a host no name entry names dials the
addresses xbind checked, not what the name resolves to a moment later:
https and http are given them for the run (`http.curloptResolve`), and an
ssh run with a key xbind made connects to the checked address and checks
the sign-in's host keys under the host's name.

Every address is read by one strict reader before any rule judges it. An
address it can't read whole — a `%` not followed by two hexadecimal
digits, more than one `@` before the host (or before an scp address's
path), a host that ends in a number but isn't an IPv4 address written in
full (`127.1`, `2130706433`, `0x7f000001`, `0177.0.0.1`, `0`), a `%` or a
letter outside a–z in the host — is refused with a sentence (`400
{refusal: "address"}` on `resolve`; `400 {error}` on `GET /git/remote-info`
and `POST /git/import`), never dialed. A run on the server's own network
whose host xbind's resolver finds no address for is refused, `502
{refusal: "unreachable"}`, `xbind can't find <host>: check the address. …`
(no marker), unless a name entry names it; under `--isolate` an https run
to such a host goes through the relay as before. A refused source answers
`502 {refusal: "unreachable", marker, host}` before anything is dialed:

| `marker` | When | `error` |
|---|---|---|
| `private-host` | the host is this server or inside its network, and isn't allowed | `git.lan (10.0.0.4) is inside this server's own network. Imports are fetched from public hosts: a workspace admin can allow imports from git.lan (the workspace setting imports.allowHosts).` (`… is this server itself. …` for loopback; `An import over ssh isn't fetched from the server xbind runs on: …` for ssh) |
| `named-host` | a host a far end named — a go-import page's repository, a redirect's hop — is this server or inside its network, and isn't allowed. No client offers a one-click allow for it: the person never typed it | `The page at https://go.acme.dev/cal names its repository at https://10.0.0.5/cal.git, which is inside this server's network: xbind doesn't go there. A workspace admin who trusts 10.0.0.5 can add it to the hosts imports may reach, in the admin console, and look again.` (`<address> redirects to <host>, which is …` for a hop) |
| `insecure` | an `http://` or `git://` source whose host isn't allowed | `http://git.example.com/acme/tiles isn't encrypted: anyone on the way to git.example.com could swap the code xbind then runs. Use https://git.example.com/acme/tiles, or a workspace admin can allow git.example.com as it is (the workspace setting imports.allowHosts).` |

`host` is the host as an admin allows it: lower case, without its port. The
acts (`/imports/update`, `/imports/settings`, `/imports/fetch`) answer the
same marker when it is why; a check or a fetch records the sentence with
the marker and the host beside it (`state.check.marker`/`host`,
`state.fetch.marker`/`host`, cleared with the error), and a client reads the
host to allow from those fields alone, never out of a sentence.

git follows no redirect: xbind follows a moved repository's itself, hop by
hop (D297) — the status and `Location` of its own `GET
<address>/info/refs?service=git-upload-pack`, never the body; at most 5
hops, https only, each host under the same rule — to look, never to install
unseen: a look-up runs git where it ends and answers that address (source,
with movedFrom); an import's own address that redirects is never asked
further (state.moved, POST /imports/moved). One it can't follow is `502
unreachable`, `<address> answers with a redirect xbind doesn't follow:
<why>. …`; a host a redirect names is said only when it reads as a host
name. One look-up makes at most 12 requests of xbind's own (pages, hops)
and takes at most 90 s: past either, `502 unreachable`, `<host> answers
with too many redirects or too slowly: …`. A
look-up of a path that doesn't say where its repository ends may first read
the host's `?go-get=1` page (at most 1 MiB, 10 s, its redirects under the
same rule); a page that names a repository on a host imports may not reach
answers `502 unreachable`. xbind's own requests carry no sign-in. No
`error` carries text the far end wrote: over https git's own lines, never a
`remote:` one; over ssh — where nothing marks the far end's lines (a
server's banner, what the command on the far end writes) — only a line git
or the ssh client say themselves (permission denied, host key
verification failed, could not resolve hostname, a connection refused,
timed out, reset or closed, no route, "Could not read from remote
repository", a key-exchange or algorithm negotiation failure cut before the
far end's offer), else `the repository's server answered with an error (its
own words aren't shown)`. `GET /git/remote-info` and `POST
/git/import` follow the host rule since D295 — the same 502 with `marker:
"private-host"`, before anything is dialed or made, and the relay under
`--isolate` for a host that isn't allowed — and still take `http://` and
`git://` addresses, ports and a credential in an https address
([code.md](/docs/protocol/code.md)); an address the strict reader can't
read is their `400`.

Each of the four is also held to this, after its own authority and before
anything dials (D293):

- **Whose request it is** (the two GETs). A browser sends a GET by itself —
  a link on any page, a redirect, a typed address — and that carries the
  session cookie. So:
  - a **navigation** is refused, whoever asks (`Sec-Fetch-Mode: navigate`, or
    `Sec-Fetch-Dest` a document or frame);
  - a request whose only credential is the **browser's cookie** (a
    person's session, the root token's cookie) must be this workspace's own
    page's fetch: `Sec-Fetch-Site: same-origin`. Another site, a sibling
    host (`same-site`), `none`, and a browser that sends no
    `Sec-Fetch-Site` at all are refused;
  - a request with a **credential of its own** — `Authorization: Bearer …`
    (`bx`, a terminal, the app), a tile frame's token — is judged by its
    authority alone, with or without Fetch Metadata;
  - with `--no-auth`, Fetch Metadata that is there must be `same-origin`.

  The refusal is `403 {error, refusal: "not-a-page-request"}`; the sentence
  says to use the import dialog or `bx import`.
- **How often.** Per person (their session, their agent's line, a tile's
  frame they drive — one count; a tile with no person behind it counts as
  the tile): 12 dials at once, then one more every 5 seconds, and 2 under
  way together. Past it: `429 {error, refusal: "rate-limited", retryAfter:
  <seconds>}` with `Retry-After`; the sentence says when to try again.
- **How many at once, in all.** Every dial takes one of the four slots
  xbind has for git conversations, shared with the daily checks and the
  installs. When none comes free in 20 seconds: `503 {error, refusal:
  "busy", retryAfter: 10}` with `Retry-After`.

## Sign-ins for private repositories

How xbind proves who it is to a git host for imports (D296; for people:
[imported-tiles.md §Private repositories](/docs/imported-tiles.md#private-repositories)).
A sign-in is a **token** (a user name and a token or password, sent over
https to the host it was made for, nowhere else) or an **ssh** key xbind
makes. Its scope is the **workspace** (an admin's, for a host and an
optional path prefix: every import whose repository is under it, by whole
path segments, uses it — the longest prefix wins), a **tile** (that
imported tile's runs alone, for its host) or a **draft** (made by whoever
may import a tile, before the tile exists; usable by its maker alone, by
id, on `resolve`, `POST /imports`, `attach` and `settings`, which make it
the tile's; it goes an hour after it was made otherwise). `signin=` is
taken from the callers the sign-in routes take — a person in their own
session, or the admin tile's frame for its person — and refused (403, the
routes' own sentence) for a tile's credential or a workspace agent,
whatever grant its tile holds. The request that makes a tile with a draft
claims it at its start: a second one naming it meanwhile is `409 {refusal:
"signin"}`, before anything is made. A tile's sign-in goes when the tile is
deleted (at the next rescan, and whenever the store reads its file), stops
following, or a tile is made at its path. The run decides
from the address it dials: the draft or tile sign-in it is for when host
and kind fit, else the workspace's longest prefix, else none (https
anonymous; ssh with the account's own `~/.ssh` as before). Never over
`http://` or `git://`, never to another host, never after a redirect.

```
GET    /imports/signins            the workspace's: admins; ?tile=: who may change the tile's import settings;
                                   drafts: their maker; ?all=1: admins (every
                                   sign-in of every scope, a deleted tile's
                                   among them; 403 for anyone else).
                                   [?tile=<path> | ?all=1] →
                                   {vault: "open"|"sealed"|"locked"|"plaintext",
                                   signins: [sign-in]} — with tile, that
                                   tile's; without, the workspace's (for an
                                   admin) and the caller's own drafts.
                                   Metadata only; it works while the vault is
                                   sealed. 403 for a tile's own credential (its
                                   terminal, a coding agent, its frame — the
                                   admin tile's frame stands in for its
                                   person) and a person's workspace agent.
POST   /imports/signins            by scope: workspace an admin, tile who may change its import settings,
                                   draft whoever may import a tile. body {kind:
                                   "token"|"ssh", scope: "workspace"|"tile"|"draft",
                                   tile?, source? | host?+prefix?, username?,
                                   secret?, type?} → 201 {signin} — make one. A
                                   workspace sign-in names a source, or a host
                                   (host[:port]) and an optional prefix; a
                                   tile's names its imported tile (its host is
                                   its source's); a draft names the source it
                                   is for. kind token: secret is the token or
                                   password (one line, at most 4096 bytes, no
                                   control characters), username "" is sent as
                                   git; the source must be https (400 insecure
                                   for http:// or git://, 400 kind for ssh).
                                   kind ssh: send no secret; type is "auto"
                                   (default), "mldsa44-ed25519" or "rsa4096".
                                   xbind scans the host's keys and asks which
                                   key types it accepts (it dials: the gate of
                                   *Routes that dial*), then makes the key with
                                   ssh-keygen: post-quantum when this server's
                                   ssh and the host both take it, else RSA
                                   4096 with why. The answer carries the
                                   public key to add at the host, its
                                   fingerprint and the host keys it trusts.
                                   The secret travels in this JSON body alone
                                   (≤ 16 KiB: 413 too-large), is never
                                   answered, logged or published; a secret,
                                   token or password in the address is 400
                                   secret-in-address, and nothing is kept. A
                                   tile keeps one sign-in of each kind: a new
                                   one takes the old one's place. 503
                                   vault-sealed / vault-locked while no secret
                                   can be kept; 409 too-many past 200
                                   workspace sign-ins, 20 drafts of one
                                   person or 500 sign-ins in all; 400
                                   too-large for an ssh host that presents
                                   more or larger keys than a sign-in keeps
                                   (32 KiB in all); 409 not-imported for a
                                   tile that follows no repository. A sign-in
                                   whose secrets were sealed under a vault set
                                   up again since: making a new one replaces
                                   the file that can't be opened.
DELETE /imports/signins/{id}       as listing it; an admin any tile's. → {signin} — remove it, whatever the
                                   vault's state. One the caller may not act
                                   on is 404, as one that isn't there.
POST   /imports/signins/{id}/hostkey  as listing it. body {fingerprints?} — an ssh sign-in's host keys:
                                   xbind scans them (it dials) and answers
                                   {signin, trusted: [host key], now: [host
                                   key], same}. With fingerprints — exactly
                                   the ones of now, which the person compared
                                   with what the host publishes — the sign-in
                                   trusts those from then on: {signin}; 409
                                   moved when the host presents others.
```

A sign-in, as every answer shows it — never its secret:

```jsonc
{
  "id": "sg_0123456789ab", "kind": "ssh",            // | "token"
  "scope": "tile", "tile": "apps/calendar",          // | "workspace" | "draft"
  "maker": "user:ana", "host": "codeberg.org", "prefix": "acme/tiles",
  "username": "ana",                                  // a token's
  "keyType": "mldsa44-ed25519",                       // an ssh key's: | "rsa4096"
  "publicKey": "ssh-mldsa44-ed25519 AAAA… xbin-import",
  "fingerprint": "SHA256:…",
  "why": "github.com does not accept post-quantum keys yet",   // an RSA key's reason
  "hostKeys": [{"type": "ssh-ed25519", "fingerprint": "SHA256:…"}],
  "canBePostQuantum": true,          // the host has since begun to accept the type (asked at most once a day)
  "createdAt": 1765100000000, "lastUsedAt": 1765100000000,     // Unix milliseconds
  "expiresAt": 1765103600000,        // a draft's
  "checkedAt": 1765100000000,        // when its host was last asked about post-quantum keys
  "lost": true,                      // a list's finding: its secret is gone (the vault was set up again since)
  "broken": true,                    // a list's finding: its record isn't one xbind wrote (edited by hand, damaged)
  "error": "its secret was lost when the workspace vault was set up again: remove it and make it again"
}
```

`lost` and `broken` are a list's findings, never kept: such a sign-in is
never used, and a run that would use it fails saying so (`… was lost when
the workspace vault was set up again: make it again`, `… is broken: …`).
Everything the store reads back is held to the bounds it was made under
before any use (a user name, host, prefix, the host keys' known_hosts
lines, the secret itself).

**What a failed look-up says.** A refusal of a host (`resolve`, `POST
/imports`, `attach`) gains, when they apply: `needsSignIn: {host, prefix,
kinds: ["token"] | ["ssh"]}` — git was refused, or found nothing, at a
host a sign-in could open (a missing and a private repository look the
same; none for http:// or git://), with the repository's path as `prefix`
— and `signin: {id, kind, scope, host, username?, keyType?}` when a
sign-in was sent and refused (an expired or revoked token, a key not added
at the host yet); the sentence names it by kind and user name or id. A
host key the sign-in doesn't trust answers `502 {refusal: "host-key"}`: look
and trust again with `POST /imports/signins/{id}/hostkey`. A sign-in the
vault holds back (sealed) answers `503 {refusal: "signin-unavailable"}`
before anything is dialed; for an imported tile's own checks and installs
it is no failure of the source: no failed check is counted, nothing backs
off, and `state.fetch.error` says why until an admin unseals.

An imported tile's last failed check says the same beside its sentence:
`state.check.signin: {needs?: {host, prefix, kinds}, refused?: {id, kind,
scope, host, username?, keyType?}, hostKey?: true, unavailable?: true}` —
a sign-in could open the repository, the host refused the one sent, the
host's ssh key isn't one it trusts, or the vault holds it back. Metadata
alone; absent when the check said nothing of sign-ins, and gone with the
next check that goes through. The tile's Source section and the workspace
agent offer the act that mends it from these fields, never from the
sentence.

**The `imports` event** of a tile whose sign-in changed: `signin {signin:
{kind, scope} | null, by}`, to the tile's write audience — never a secret,
and since the review of 2026-12-07 nothing that names the sign-in or a
person: who may change the tile's import settings reads the rest with `GET
/imports`. **`GET /imports`' item** names `signin` in full (`{id, kind,
scope, host, username?, keyType?, fingerprint?, canBePostQuantum?}`) to
someone who may change the tile's import settings, `{kind, scope}` to
every other caller its item reaches.

## The import object

A tile is imported while its deployment record has `import`
([tile-deployments.md](/docs/tile-deployments.md) describes the record's
other fields):

```jsonc
"import": {
  "spec": "github.com/acme/tiles/calendar",          // the source as people read and type it
  "url": "https://github.com/acme/tiles",            // the address git is given
  "folder": "calendar",                              // the tile's folder in the repository; "" is its root
  "follow": {"kind": "branch", "name": "main"},      // | {"kind": "tags"} | {"kind": "pin", "name": "v1.2.0"}
  "policy": {"mode": "", "wait": ""},                // the tile's own; "" takes the workspace's
  "current": {"commit": "<40 hex>", "tag": "v1.2.0", "subject": "Fix the week view",
              "committed": "2026-12-05T10:00:00Z",   // the commit's own date: its author's word
              "at": "2026-12-07T09:30:00Z", "by": "user:ana"},   // installed here, by whom ("xbind": by itself)
  "hold": {"commit": "<40 hex>", "by": "user:ana", "at": "…", "why": "rolled back"},   // absent: not held
  "seeded": {"commit": "<40 hex>", "at": "…", "by": "user:ana"},                        // absent: the directory was never filled
  "movedFrom": ["github.com/acme/old-tiles/calendar"]                                    // absent: never moved (POST /imports/moved)
}
```

Times are RFC 3339. `current` is the commit main runs; it moves only when a
deploy of another commit of the source has swapped in. `seeded` says the
tile's directory holds files: `commit` is the version xbind filled it from,
or `""` for a tile that existed before it followed a repository, whose own
files were kept (adopted). `movedFrom` are the specs the import was at
before its repository moved and a tile manager followed it there, oldest
first, at most 8: the versions it ran there are still its own (a roll back
names them); only POST /imports/moved writes it. Fields a later xbind adds are kept by this one
through every rewrite.

## Changing an imported tile

For people: [imported-tiles.md §Changing an imported
tile](/docs/imported-tiles.md#changing-an-imported-tile).

- **The editable deployment fills the directory.** `POST /deployments/add`
  that reads the work tree (no `from`, `from: "work-tree"`, `attach: true`
  or `newBranch`) on an imported tile without `seeded` first writes the
  files of the version main runs into the tile's directory, as a git
  repository on branch `main` whose tip is that version's import commit,
  commits `import.seeded`, and then adds the deployment
  ([deployments.md](/docs/protocol/deployments.md)). A dry run carries
  `impact.fills: "<spec>@<version>"` and writes nothing. A directory that
  holds anything answers **409** `{error, refusal: "not-empty"}`, naming
  up to five entries. Nothing dials out.
- **`import/main`.** The tile's checkpoint remote (`GET
  /checkpoints/<tile>.git/…`, the sessions' `xbin-deploy`) serves
  `refs/heads/import/main`: the import commit of the version main runs. An
  import commit is the commit a fetch of the source writes for a version —
  author and committer `xbin import <import@xbin.invalid>` at the upstream
  commit's date, message `Import <spec>@<short>`, the upstream subject, and
  the trailers `Xbin-Import-Source`, `Xbin-Import-Commit` and
  `Xbin-Import-Folder` — with one parent: the import commit of the version
  main ran before it (none for the first). The same versions in the same
  order make the same commit ids everywhere. A roll back moves
  `import/main` back to the older version's commit.
- **`GET /imports` items gain `workTree`** for a caller who may write the
  tile: `{seeded, adopted?}` in the listing of every import — the record's
  word, nothing computed — and with `?tile=` the standing, computed on
  request: `{seeded, adopted?, linked, base?: {commit, tag?, subject?,
  committed?}, ahead, behind, dirty, error?}`. `linked`: an import commit
  is an ancestor of the work tree's HEAD, so `git merge import/main` is an
  ordinary merge (false for an adopted tree until it is linked once with
  `git merge --allow-unrelated-histories import/main`); `base`: the
  version of the newest import commit behind HEAD; `ahead`: commits HEAD
  has that the import doesn't; `behind`: versions the import installed
  since `base` (each count stops at 100); `dirty`: files git tracks hold
  changes that aren't committed, which is what `bx import upstream` stops
  for (files git doesn't track don't count). `error` says why the rest
  couldn't be read
  (the directory is no repository, git took too long). Without `seeded`
  the object is `{seeded: false}`.
- **`POST /imports/attach`** publishes the `imports` event `imported` when
  the tile follows (`data: {op, by, deploy, version}`), as an import does.
- **Stop following** an import whose directory was never filled fills it
  first, as the editable deployment does; a directory that holds anything
  refuses it with the same **409** `not-empty`, and the tile keeps
  following.

## What the rest of the API answers for an imported tile

- **The lock.** No request puts other code on its main or moves its
  primary, whoever asks — tile managers and workspace admins included:
  `POST /deployments/deploy`, `/promote`, `/rollback`, `/live-reload/now`,
  `/live-reload/resume`, `/live-reload/attach` and `/live-reload/pause`
  onto main, and `/primary` and `/protect` (on or off) for the tile,
  answer **409** `{error, refusal: "imported", docs}`: `apps/calendar runs
  github.com/acme/tiles/calendar: its code changes by updating the import.
  To change it, get your change into the repository, or stop following it.`
  A dry run is refused the same way, and `can` in `GET /deployments` carries
  `{ok: false, why, kind: "policy", refusal: "imported"}` for those acts. A
  restart (`deploy` with `restart: true`) is allowed; so are adding,
  removing and operating the tile's other deployments, its data and
  settings, and a partition mode's switch.
- **Nothing is deployed from its directory while that was never filled.**
  A deploy, a reload now, a resume or an attach that would run or capture
  the directory answer **409** `{error, refusal: "imported"}`. `POST
  /deployments/add` is how it is filled: with no `from` (or `from:
  "work-tree"`, `attach: true`, `newBranch`) it fills the directory first
  (above); with `from: "primary"` it gives the tile a second deployment of
  the commit main runs and fills nothing.
- **`GET /deployments?tile=`** carries the record's `import` for the write
  audience; a reader gets `{spec, url, folder, follow, current: {commit,
  tag?, subject, committed}}`. A deploy of a commit of the source is in the
  deploy log with `how: "import"` and `feed: "import"`, `by` the person who
  asked or `xbind`. `workTree` reports no `changed` while the directory was
  never filled.
- **`GET /components`** entries gain `import: {spec, version, update?,
  held?}` for whoever may read the tile (`GET /components/<path>` too):
  `version` is the tag main runs, or the commit's first seven digits;
  `update` is true when a newer one is known and `held` when updates are
  held — both for the tile's write audience only. Its `uses`, `deps` and
  `roles` are the import's — what the code main runs declares — and it
  reports no `manifestError` for its empty directory. **`GET
  /tile-status`** carries the same `import: {spec, version, held?}`.
- **The deploy log** (`GET /deployments/log`): an entry of `how: "import"`
  carries `import: {commit, tag?, subject?}`, the version that install
  installed — what `POST /imports/update {to}` accepts as a roll back while
  the entry's checkpoint is kept. Every install has its entry, one of a
  version whose files main already ran included, and two versions with the
  same files — one checkpoint — are each named by their own entries.
- **`GET /alerts`** carries, for the tile's managers in their own session
  and nobody else, `{level: "warn", kind, tile, message}` while an update
  waits for them: `import-update` (mode notify), `import-review` (a
  version only a person may install), `import-failed`, `import-unreachable`
  (the last three checks failed), `import-moved` (the import's address
  redirects: nothing installs until they follow it there; again once the
  old address answers by itself again). The same goes to their devices once per
  state and version (push kinds `tile.import-update`, …), at most once per
  tile every 15 minutes.
- **`GET /code/tree` and `/code/file`** on a tile whose directory was never
  filled read the commit main runs, with `writable: false` and `readonly:
  "imported"`. **`PUT /code/file`** there answers **409** `{error, refusal:
  "imported"}`. `/git/log`, `/git/diff` and `/git/activity` answer `repo:
  false`: the directory is no repository.
- **The `imports` event** (`/ws/events`): `{type: "imports", component:
  "<tile>", data: {op, …}}` to the tile's write audience. The ops:
  `imported {by, deploy, version}`; `checked {next, error?}` (a check
  ended; next is when the next one is due); `available {commit, tag?}` (a
  newer version was seen); `installing {commit, tag?, by}`; `updated
  {commit, tag?, by, deploy}`; `failed {commit, tag?, error, deploy?}`;
  `review {commit, tag?, why}`; `held {commit, by, why}`; `resumed {by}`;
  `settings {policy, follow, by}`; `detached {by}`; `moved {to, url}` (a
  check found the address redirects), `moved {from, to, by}` (a manager
  followed it there) and `moved {stay, by}` (stayed with the old address).
  For `imported`,
  `updated`, `settings` and `detached` the rest of its readers get `data:
  {op, source: {spec, url, folder, follow}, version}` — the source and the
  version main runs, nothing of how its updates stand; for the others,
  nothing.
- **A system (sealed) component** is never imported: `POST /imports` with a
  `path` under `xbin/`, and `GET /imports?tile=xbin/…`, answer 400.
