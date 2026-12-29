# Protocol: coding-agent sign-ins held by xbind

Part of the [protocol reference](/docs/protocol.md), which holds the
conventions every route shares (authentication, tokens, headers) and the
index of these topic pages. This page:
the sign-ins a person saves for their coding agents (D230) — the list, the
guided sign-in xbind runs, the admins' view and the workspace's switch.
What they are for, the rule for shared tiles and who can read what:
[agent-signins.md](/docs/agent-signins.md).

Rows are paths below `/api/xbin/`; the words before the first full stop
of a row say who may call it. "A person" here is a person's own session,
app or device: never a tile's credentials (a frame, a backend, cron), a
terminal's or an agent session's token, an admin viewing as someone, the
root token, or a person's workspace agent — each is 403.

```
GET    /agent/signins             a person. your saved sign-ins —
                                   metadata only (below); with ?tile=<p>,
                                   whether a session there would get one;
                                   with ?session=<id>, what that session
                                   of yours may switch to (D361, below)
POST   /agent/signins             a person. {harness, secret, name?,
                                   default?} → 201 {signin}: a pasted key
                                   or token
PUT    /agent/signins/<id>        a person. {name?, default?: true,
                                   secret?} → {signin}
DELETE /agent/signins/<id>        a person. → {ok, ended}: forgotten, and
                                   the sessions running on it ended
DELETE /agent/signins/notice      a person. the notice was read → {ok}
GET    /agent/signins/uses        a person. {uses: [{at, id, name, harness,
                                   tile, session, origin}]}, newest first
POST   /agent/signins/guided      a person. {harness, name?, default?} →
                                   202 {flow}: xbind runs the coding
                                   agent's own sign-in and answers the page
                                   to open
POST   /agent/signins/guided/<flow>
                                   a person. {code} → 201 {signin} · 409
                                   (the code again) · 502 · 504
DELETE /agent/signins/guided/<flow>
                                   a person. cancel → {ok}
GET    /agent/signins/people      a workspace admin. {available, why?,
                                   policy, vault, people: [{user, total,
                                   signins: [{id, harness, kind, createdAt,
                                   lastUsedAt?, expiresAt?, default}]}]} —
                                   no name, no secret
DELETE /agent/signins/people/<user>/<id>
                                   a workspace admin. revoke one →
                                   {ok, ended}
PUT    /agent/signins/policy      a workspace admin. {enabled?, trust?} →
                                   {policy, ended}; 409 while the host's
                                   file sets the one written
POST   /agent/signins/trust       a person. {tile} → 201 {trust}: "I trust
                                   this tile's source" — your saved sign-in
                                   is used in your sessions there. 409 the
                                   tile is yours alone; 403 trusting is off
DELETE /agent/signins/trust/<id>  a person. → {ok, ended}: no longer
                                   trusted; your sessions there on a saved
                                   sign-in, or with your real home, are
                                   ended
DELETE /agent/signins/homes/<id>  a person. → {ok, tile, ended}: forget
                                   that tile's fresh home (your real home
                                   is not touched)
GET    /agent/signins/home        a person. ?tile=<p> → {home}: the home a
                                   session of yours there would get now,
                                   and the question (D255, below)
PUT    /agent/signins/home        a person. {tile, choice: "fresh" |
                                   "trust", basis?, shown?} → {home,
                                   ended?, trust?}: your answer
GET    /agent/usage               a person (or the root token, for its own
                                   home). {usage: [snapshot]}: the account
                                   and plan usage your coding agents
                                   reported (below); ?session=<id> →
                                   {key, usage: snapshot|null}
```

**No answer of any route carries a secret, or a part of one** — not a
prefix, not the last four characters. A secret leaves the store one way:
xbind puts it into the environment of a coding agent it starts for its
person ([agent-signins.md](/docs/agent-signins.md)).

## The list

`GET /agent/signins`:

```
{ "available": true,            false: this xbind keeps none — "why" says
  "unisolated": true,           only on a development workspace run without
                                sandboxes (--dev)
  "vault": "open",              open | sealed | locked | plaintext
  "policy": {"enabled": true, "locked": true, "reason": "set by your host",
             "trust": {"allowed": true}},   people may trust a tile that isn't only theirs (locked?, reason?)
  "trusted": [ {"id": "tr_5d0e…", "tile": "apps/crm", "name": "CRM", "at": 1794846000000, "via": "card",
                "holds": true} ],           the tiles whose source you said you trust; holds false + why: xbin asks again
  "notice": {"at": 1794845000000, "text": "Your saved sign-in Work was removed by root."},
  "admin": true,                the caller may use the admins' routes
  "harnesses": [
    { "id": "claude", "name": "Claude Code",
      "guided": true,           xbind can run its own sign-in for you
      "keys": [ {"env": "CLAUDE_CODE_OAUTH_TOKEN", "label": "Claude subscription token (claude setup-token)", "kind": "setup-token"},
                {"env": "ANTHROPIC_API_KEY", "label": "Anthropic API key", "kind": "api-key"} ],
      "login": "claude auth login",   the line that signs it in on one tile, in a terminal
      "max": 8,
      "signins": [
        { "id": "si_3f0c…", "harness": "claude", "name": "Personal",
          "kind": "setup-token", "env": "CLAUDE_CODE_OAUTH_TOKEN",
          "createdAt": 1794840000000, "lastUsedAt": 1794844000000,
          "expiresAt": 1826376000000, "default": true,
          "refusedAt": 0, "refused": "" } ] },
    { "id": "codex", "name": "Codex", "guided": false, "keys": [ … ], "login": "codex login --device-auth", "max": 8, "signins": [],
      "ownLogin": {"via": "chatgpt", "wins": true, "tile": "apps/x", "logout": "codex logout"} } ],
  "flows": [ {"id": "sf_91ab…", "harness": "claude", "url": "https://claude.com/cai/oauth/authorize?…", "paste": true, "expiresAt": 1794840900000} ] }
```

- With `?tile=` (a tile you may open a terminal on, or a directory inside
  one — the rule is judged on the registered tile it lies in) each harness
  carries `here: {inject, why?, trust?, without}`: whether a session of
  yours on that tile would get a saved sign-in of it — the rule's answer,
  whether or not you saved one yet — and why not. `trust` is there when
  the only reason is that the tile's source isn't only yours and you
  haven't said you trust it — xbind's question, for the card:

  ```
  "trust": { "tile": "apps/crm", "name": "CRM",
             "basis": "tb_9c1e…",          a token of everything below: sent back with the answer
             "ownerKind": "person",        you | person | org | workspace
             "owner": "bob",               the owner's ACCOUNT (or org) id — what xbind enforces
             "ownerName": "Bob B.",        its display name, where it has another: beside the id, never instead
             "admin": false,               true: a workspace-owned tile, and you administer the workspace
             "editors": ["carol", "dave"], the account ids of ALL the others who can change it
             "names": {"carol": "Carol C."},  their display names, where they have another
             "allowed": true }             false + forbidden: trusting is switched off
  ```

  A client lists a few editors and must let the person see all of them
  before it offers the answer.

  `without` is what a session there runs on without a saved sign-in:
  `own` (the tile's own login), `connector` (the workspace's model) or
  `none` (it starts signed out).
- `harnesses` are the coding agents that take a credential xbind can keep
  (today: Claude Code, Codex, Gemini CLI, OpenCode). `guided` is true where
  the CLI has a sign-in that prints a long-lived credential — Claude Code's
  `claude setup-token`, a one-year token for model requests only. The
  others take a pasted key: their subscription sign-ins keep a refresh
  token in a file, which xbind never copies.
- `ownLogin` (absent: none seen) is the coding agent's own login in the
  caller's home — their real one, not a tile's fresh home — as a session of
  theirs last found it (xbind keeps it in memory: after a restart it is
  known again once a session looked). `via`: how xbin saw it made
  (`chatgpt`: Codex's device code on a session's card; absent: unknown);
  `wins`: it comes before a saved key there (Codex starts on its home's
  `auth.json`); `tile`: a tile of the caller's whose sessions mount that
  home, and `logout` the line that signs it out — a client runs it in a
  session of the caller's there (Settings' Sign out: a shell no tab shows);
  xbind never deletes the file. Room for what sessions learn of the
  account later.
- A sign-in's `kind` and `env` follow from the value: `keys` are matched by
  prefix, in order. Kinds: `setup-token`, `api-key`, and `access-token` —
  a ChatGPT workspace's `at-…` access token for Codex (`env`
  `CODEX_ACCESS_TOKEN`, label "ChatGPT workspace access token"), which a
  session's sandbox hands to Codex's own `codex login --with-access-token`
  on stdin, into a private `CODEX_HOME` — never in an environment variable
  or an argument of the agent's. A client that doesn't know a kind shows
  the key's `label`.
- Times are Unix milliseconds. `expiresAt` is known for a setup-token
  (created + 365 days) and absent for a key. `refusedAt`: the coding agent
  itself refused the credential when a session last used it — a -32000, or
  its vendor's refusal (claude-agent-acp: the API's 401 as -32603 with
  `data.errorKind: "authentication_failed"`, D267) — ; `refused` its
  words, with anything credential-shaped masked. A guided sign-in or a
  paste with `default: true` makes it the default; the card asks for that
  where the default is refused or expired.
- Names are one line, up to 40 characters, unique per person and harness
  (case-insensitive). One sign-in per harness is the `default`: the first
  saved, until another is made it; removing the default hands it to the
  newest one left. At most 8 per harness.
- `vault`: `sealed` — nothing can be used or saved until an admin unseals
  the workspace vault (the list still reads, and Remove still works);
  `locked` — no vault is set up, and a sign-in is never kept in the clear;
  `plaintext` — the workspace runs with `--insecure-vault` or `--no-auth`
  and keeps every secret in the clear, these too.
- `notice` is set when someone else removed sign-ins: an admin revoked
  one, or a credential someone else made for the account (a password set by
  an admin, a sign-in link, an SSO email) removed them all.

## Saving one

**Pasted** — `POST /agent/signins {harness, secret, name?, default?}`.
The value is trimmed and must be one line of printable ASCII, at most 4096
bytes, with no spaces, quotes, backslashes, `<`, `>` or `&`. Nothing is
checked against the vendor: xbind calls no provider. A name the harness
already has replaces that sign-in's secret and keeps its id.

| Status | When |
|---|---|
| 201 | `{signin}` |
| 400 | an unknown harness, an unfit secret or name |
| 403 | the workspace's switch is off |
| 409 | the harness takes no saved credential; 8 are kept already; this xbind keeps none |
| 503 | the vault is sealed, or not set up |

**Guided** — three calls:

1. `POST /agent/signins/guided {harness, name?, default?}` → 202 `{flow:
   {id, harness, url, paste, expiresAt}}`, once the CLI printed its page
   (30 s). xbind runs the CLI in a throwaway sandbox: the base image, no
   tile, no home, an empty `HOME`, internet egress only. `url` is https on
   the harness's own hosts with its path pinned; open it in your own
   browser and sign in there.
2. `POST /agent/signins/guided/<flow> {code}` with the code the page
   shows. xbind types it and waits for the CLI's word (60 s):

   | Status | Meaning | The flow |
   |---|---|---|
   | 201 `{signin}` | the credential the CLI printed is kept | over |
   | 409 | the CLI refused the code as malformed and asks again | open |
   | 502 | the CLI refused the sign-in (its reason line) or ended | over |
   | 504 | no word from the CLI | over |

3. `DELETE /agent/signins/guided/<flow>` cancels.

A person has one flow per harness — a second start answers the same one —
and it ends by itself after 15 minutes. A flow answers its starter only:
anyone else's call is 404. The workspace runs at most 8 at once (429).

## Admins

`GET /agent/signins/people` shows **that** people have sign-ins: per
person and sign-in the harness, kind and times — no name, which is the
person's own label, and no secret. `DELETE
/agent/signins/people/<user>/<id>` revokes one: it is removed, that
person's sessions running on it are ended, and their list carries a notice
naming who did it.

## Trusting a tile's source

A saved sign-in is used by default on a tile that is its person's alone.
On a tile whose source isn't only theirs — it is owned by someone else (a
person, an org, the workspace), **or** someone else who isn't a workspace
admin can change its code (write level or more; partitioned tiles too),
**or** someone else could before and can't now (xbind's record of who
could change each tile, kept from this rule on: `trust.past`) —
it is used only once the person says so
([agent-signins.md](/docs/agent-signins.md) → the rule).

`POST /agent/signins/trust {tile, basis, shown}` is that answer: "I trust this
tile's source". **`shown` is `"signin+home"`**: what the page that asked
said trusting means. A page loaded before it meant the home too sends
none: **409 `{error, changed: true, reload: true, trust}`** — the error
tells the person to reload — and nothing is recorded. The same goes for a
ticked trust line: `POST /delegate/requests/{id}/approve {signin, trust,
shown}` and a plan's `…/approve {signin: [n…], trust: [n…], shown}`. `tile` is a tile the caller may open a terminal on, or a
directory in one; **`basis` is the question's own** (`here.trust.basis`,
or a start's `signInTrust.basis`): the person trusts what they were
shown. 201 `{trust: {id, tile, name?, at, via, holds}}`. **409 `{error,
changed: true, trust}`** when the tile is no longer what that basis
stands for — another owner, someone else able to change it, moved, made
again: nothing is recorded, and `trust` is the question as it stands now
(a card draws it again and makes its button wait again). 400 without a
basis; 409 when the tile is the caller's alone (nothing to trust), or
xbind can't tell it from another tile at its path; 403 when the workspace
doesn't let people trust; 404 no such tile.

The question (`here.trust`, a row's `home.trust`, a start's
`signInTrust`) names, beside the owner and `editors`, **`past`** — the
account ids (and `org:<id>`) that could change the tile's code before and
can't now — with `pastUntil` (Unix ms: when the last of them was last
seen able to), their `names`, `pastAdmins` (the ones among them who were
workspace admins: they could change every tile) and `pastMore` (and
others the record had no room for) — and **`through`**: for an editor who
can change the tile because they can write a tile it lies in, that tile; and **`means`**, the version of what an
answer stands for (2: the saved sign-in is used there *and* the tile's
code can change the person's home). `means` is part of the basis (now
`tb2_…`): a card drawn by an older xbind, or an approval's stored
preview, gets the 409 above and is drawn again; an answer **kept** from
before (no `means`) is void — `holds: false`, `why` says trusting means
more now — and the question is asked again.

The answer is kept with the person's sign-ins **for the tile as it
stood** — the tile itself (its directory's identity) at its path, its
owner, and who could change it. It is **void from the moment xbind sees
any of that change** — on the event that changes it (an account, a role,
an access entry or pattern, a permission set, an org's members or
shares, an owner transfer; a tile moved, removed or made again on disk),
with or without a session running, and again at every judgement of the
rule as a backstop — and it **stays void** until the person answers
again: someone who gained write and lost it, or an owner changed and
changed back, do not bring it back. `holds` is then false (`why` says
what changed), `here.trust` is back, and the sessions that ran on it are
ended. People who can no longer change the tile are dropped from the
answer's record, so their return is someone new. `via` is `card`,
`approval` (the trust line of a start the person approved) or `plan`.

`DELETE /agent/signins/trust/<id>` takes it back → `{ok, ended}`: the
caller's sessions on that tile that run on a saved sign-in, or that have
their real home (below), are ended.

Only a person's own session, app or device calls either — never a tile's
frame, backend or terminal token, a person's workspace agent or an admin
viewing as them (403). **The root token itself** (a browser or CLI
session on it — not a terminal token of one of its shells) may call
`GET /agent/signins`, `POST /agent/signins/trust`, `DELETE
/agent/signins/trust/{id}` and `DELETE /agent/signins/homes/{id}`: it
keeps trust answers and fresh homes of its own, under the key of its
home, and may call `GET` and `PUT /agent/signins/home` too — and never a
saved sign-in (every other `/agent/signins` route answers it
403). The agent's page may open the
sign-in card (`xbin:agent-open-signin`); no message answers it.

## Your home on a tile that isn't only yours

The same answer decides which home a session mounts (D245, D255,
[agent-signins.md](../agent-signins.md#your-home-on-a-tile-that-isnt-only-yours)).
A person has one home for all their tiles. On a tile whose source isn't
only theirs and that they have not trusted, their terminals and agent
sessions have a **fresh home**: one that exists only for them on that
tile, seeded with the skeleton a new home gets (`.bashrc`,
`.bash_profile`, `.zshrc`) and **nothing of their real home** — not
read, not written. It is kept from session to session. Everywhere else —
their own tiles, trusted ones — the home is the real one.

**The question.** Where a person has no answer for such a tile, a client
that can ask asks before their first session there: which home — **a
fresh home here** (the default) or **trust this tile** (their real home
read-write, and their saved sign-in used: `POST /agent/signins/trust`'s
answer). The answer is remembered per person and tile:

`GET /agent/signins/home?tile=<path>` → `{home}`, the home a session of
theirs there would get now:

```
home: { mode: "own" | "fresh",
        ask?,         // no answer yet: ask (with trust's facts) before a session starts
        choice?,      // "fresh" | "trust": the answer remembered
        trusted?,     // the real home because they trust the tile
        why?, confined?, unsandboxed?, docs,
        trust?,       // the question (as here.trust): the tile, its owner, who can
                      //  change it, who could before — and its basis
        fresh? }      // the tile's fresh home, as a homes row (unmeasured)
```

`PUT /agent/signins/home {tile, choice, basis?, shown?}` is the answer.
`choice: "trust"` takes `basis` and `shown` and is refused exactly as
`POST /agent/signins/trust` is (409 `{changed, trust}`, 409 `{changed,
reload, trust}`, 403 when trusting is off). `choice: "fresh"` — "use a
fresh home here" — withdraws a trust in that tile (the caller's sessions
there with their real home or a saved sign-in are ended: `ended`) and is
remembered. 409 when the tile is the caller's alone; 404 no such tile.
Trusting (either route) forgets a remembered "fresh", so a trust that goes
void later asks again; `DELETE /agent/signins/trust/<id>` remembers
"fresh" for its tile.

**The capability word.** A start says it asks with **`home: "ask"`** in
`POST /term/sessions`, **`home=ask`** on `/ws/term`. With it and no
answer, the start is **409 `{error, needsHome, docs}`** — `needsHome` is
the question — and nothing starts (no session, no sandbox, no fresh home
made). Without it — an older page, the app, `bx`, a script — such a
session starts on the fresh home (never a refusal), and its first lines
(a terminal) or its first notice (an agent session) say that nobody asked,
which home it has, and how to change it. A person's workspace agent's
start is answered on its approval (below).

Every session row (`GET /term/sessions`, `POST /term/sessions`, `GET
/term/sessions/<id>`) carries its home, fixed at the session's start:

```
home: { mode: "own" | "fresh",  // "home: yours" | "home: fresh here"
        why?,                   // why it is the fresh home
        kept?,                  // it restarted or resumed a session that ran
                                //  on the fresh home, and stays on it
        ask?,                   // it started with no answer (its client
                                //  couldn't ask)
        choice?, trusted?,      // as above
        confined?,              // an admin's (the root token's) session on a
                                //  fresh home: it has a member's sandbox —
                                //  the restricted tier, its view, no host
                                //  network — until they trust the tile
        netInstead?,            // it asked for the host's network, which a
                                //  confined session is not given: the scope
                                //  it runs on instead (its label)
        unsandboxed?,           // the workspace runs without sandboxes:
                                //  nothing is protected
        trust?,                 // the question whose answer gives NEW
                                //  sessions there the real home
        encryption?,            // how the home is kept on the host's disk
                                //  (D254): "encrypted" | "not encrypted yet"
                                //  | "not encrypted" (the root token's home,
                                //  which has no account) — absent where
                                //  xbind decides nothing about it
        encryptionWhy?,         // why it is not encrypted, in a sentence
        docs }
```

`encryption` is an element of its own: a client shows it beside the
home's words, never joined to them. Where a session would be refused for
its home — the vault is sealed and the home is (or is to be) encrypted —
`GET /agent/signins?tile=` says so in `why` before the click
([protocol/homes.md](homes.md)).

`mode` read `copy` before D255 (a copy-on-write view of the real home);
a session that ran on one resumes on the tile's fresh home — a new one:
that copy is kept as it was and never used (a `before` row below).

`GET /agent/signins?tile=<path>` answers `home` the same way, with
`copy` — the tile's fresh home, when there is one — and `homes`, all the
caller's fresh homes:

```
homes: [{ id, tile, name?, created, bytes,   // bytes -1: not measured
          sessions,                           // live sessions on it
          gone?,                              // its tile is gone — deleted, or made again
                                              //  at its path: never shown to a session again, KEPT
                                              //  until forgotten (xbind removes none)
          before?,                            // this row is the copy of your home an earlier
                                              //  xbin (v0.3.82–85) kept for the tile: kept as
                                              //  it was, never shown to a session or used; it may hold
                                              //  copies of real-home files changed there. Its
                                              //  id is the layer's + ".before"; sessions 0
          chosen?,                            // you answered "a fresh home here"
          encrypted?,                         // kept inside your encrypted home's volume
                                              //  (D258); bytesAt?: bytes is as last
                                              //  measured then (Unix ms) — the vault is
                                              //  sealed, or it was not measured now
          kept?,                              // the tile's UNENCRYPTED home under
                                              //  data/home-copies, from before your home was
                                              //  encrypted: not carried over, kept as it was,
                                              //  never used again. Its id is the layer's +
                                              //  ".kept"; sessions 0
          unused }]                           // the tile is trusted now: kept, not used
kept:  [{ user, id, tile, name?, created, bytes, gone? }]   // admins only: the fresh homes kept
                                              //  from accounts that no longer exist
```

Trusting a tile copies nothing either way: the fresh home is kept, not
used, and is used again if the trust stops holding. New sessions on the
tile then mount the real home; the ones already open stay on the fresh
home (`kept` after a restart). A trust that stops holding ends the
sessions that have the real home on that tile. `DELETE
/agent/signins/homes/<id>` removes a fresh home: the caller's sessions on
it are ended first (`ended`), a start under way on it is waited for (up to
20 s) and ends as it registers; **409** when one is still starting or
ending then — nothing was removed, ask again; 404 when it isn't theirs.
With an id ending `.before` it removes the copy kept from before instead
(no session is on it: `ended` 0), and leaves the tile's fresh home. With
an id ending `.kept` it removes the unencrypted one kept beside an
encrypted home's (`ended` 0). For a fresh home kept in an encrypted
home's volume (`encrypted`) the removal runs inside the volume: **409**
while the vault is sealed — nothing was removed.
With **`?of=<user>`** an admin forgets one kept from an account that no
longer exists (404 for a living account's, the root token's, or a caller
who is no admin). **xbind never removes a fresh home by itself**: a moved
or renamed tile keeps them (`tile` follows it), a deleted or re-made
tile's are listed `gone`, a deleted account's are listed in `kept`.

The tile is read again where its fresh home is had: one deleted and made
again at its path while the session was being opened (another identity),
or whose identity can't be read just then, fails the start — no home is
mounted, neither the old tile's fresh home nor a new one.

A session is judged when it is opened and **again when it is listed** if
anything that ends sessions happened in between (a start takes seconds; a
VM's, longer): one that would no longer get its real home, or the saved
sign-in it carries, is ended with the reason as its first frame. A
session opened with a terminal's token (`bx agent` in a shell) has the
real home only when the session that token was minted for has it, and
otherwise that tile's fresh home; it is never asked. The root token's
terminals' tokens are the root token's.

A session that has its person's real home is that person's alone: an
admin's attach (`/ws/term?session=`) and the per-session routes answer 403
for anyone else, as on a partitioned tile; ending it stays allowed. A
session on a fresh home is confined like a member's whoever opened it
(`home.confined` for an admin and the root token). A fresh home that
cannot be had fails the session's start with the reason — `400` on
`/ws/term`, `POST /term/sessions` — and the real home is not opened in its
place. Without `--isolate` there are no sandboxes and no fresh homes:
`home.mode` is `own` with `unsandboxed: true`.

**A workspace agent's start** carries a Home line on its approval:
`preview.session.home: {mode, trust?}` — `trust` (the question) where the
tile isn't the person's and they have not trusted it. Their sheet
preselects the fresh home; `POST /delegate/requests/{id}/approve {home:
"fresh" | "trust", shown}` says how they left it: `"trust"` is their trust
in the tile, kept like a ticked trust line (basis-bound; it needs no
`signin`), `"fresh"` remembers the fresh home for the tile; a body without
`home` (a client that drew no Home line) answers nothing. A start their
preference lets go unasked gets the fresh home where they have no trust.
The agent reads its session's `home.mode` and nothing else of it.

## The switches

`PUT /agent/signins/policy {enabled?, trust?}` writes the workspace's two
switches. `enabled` is "people may
save coding-agent sign-ins", on by default. Off: nothing is put into a
session and nothing can be saved, replaced or made default; the running
sessions that carry a saved sign-in are ended (`ended`: how many), as when
one is removed; what is saved stays listed and removable, and works again
when the switch returns. A host
sets it for good with `"agentSignIns": true | false` in the deployment file
([llm.md](/docs/llm.md) → "The host's file"): the policy then reads
`{enabled, locked: true, reason: "set by your host"}` and a write is 409.
A host's file that turns them off while sessions run ends those sessions
the next time xbind judges the rule (anyone opens a launcher, starts an
agent or reads `?tile=`), not at the moment the file changes.

`trust` is "people may trust a tile that isn't only theirs", allowed by
default: `policy.trust: {allowed, locked?, reason?}`. Off: nothing can be
trusted, what was trusted isn't used (it is kept, and holds again when the
switch returns), `here.trust.allowed` is false with `forbidden` saying who
can change that, and the sessions that ran on a trust are ended. The
host's file sets and locks it with `"agentSignInTrust": true | false` —
turned off there while sessions run, they are ended the next time xbind
judges any tile's source, as with `agentSignIns`. The admins' word is
kept in `data/signins/policy.trust.json`, a file of its own: an xbind
from before this switch rewrites `policy.json` and would drop a ban kept
there, so a downgrade keeps it.

Every save, removal, revoke, switch and use is in xbind's audit log
(`audit` lines with `event` `signin.save`, `signin.remove`,
`signin.revoke`, `signin.policy`, `signin.use`, `signin.trust`,
`signin.untrust`, `signin.switch`) — ids, names, the tile and
the session; never a secret. A switch's line says who switched which
session (`session`, and the one that replaced it, `new`) from what to
what (`from`, `to`: `saved:<id> (<name>)`, `home`, `connector`, `none`).

## Switching a session's sign-in

`GET /agent/signins?session=<id>` (D361) adds `switch`: what a live agent
session of the caller's own runs on now and what it may switch to. A
client draws its menu from it and decides nothing.

```
"switch": { "session": "9c1e…", "harness": "claude",
  "current": "si_3f0c…",        a saved sign-in's id | home | connector | none (signed out, or not settled)
  "busy": true,                 a turn is at work: a switch ends it (a client may wait for it to end)
  "conversation": "resumes",    resumes | new (it can't be reopened: "why") | none (nothing said yet)
  "options": [
    { "use": "si_3f0c…", "source": "saved", "name": "Personal", "kind": "setup-token", "default": true,
      "current": true, "ok": false, "usage": { snapshot } },
    { "use": "si_77aa…", "source": "saved", "name": "Work", "kind": "setup-token", "ok": true },
    { "use": "si_0b2c…", "source": "saved", "name": "Old", "ok": false, "state": "refused", "why": "…" },
    { "use": "si_51d0…", "source": "saved", "name": "Team", "ok": false, "state": "trust", "why": "…", "trust": { … } },
    { "use": "home", "source": "home", "ok": true, "usage": { snapshot } },
    { "use": "connector", "source": "connector", "ok": false, "state": "unavailable", "why": "…" } ] }
```

- `options` are every saved sign-in of the caller's for the session's
  coding agent; the CLI's own login in the home the session mounts, once
  a session saw it there (or it is the current one); and the workspace's
  models for a coding agent that can run on the connector. `ok` false
  carries `state` and `why`: `refused` / `expired` (sign in again),
  `trust` (the tile's source isn't only the caller's and they haven't
  said they trust it — `trust` is the question the card asks, as in
  `here.trust`; once answered, the switch can go), `home-first` (Codex is
  signed in on its own in that home and starts on that login, outranking
  a saved key: sign out of it first), `unavailable` (the rule or the
  workspace keeps it out). `usage` is the D360 snapshot of that source
  ([below](#plan-usage-and-the-account)), absent when none was reported
  since xbind started.
- The switch itself is the restart: `POST /term/sessions/<id>/restart
  {signin: <use>}` ([agents.md](/docs/protocol/agents.md)). It ends the
  session and opens it again in place — same tile, coding agent, mode,
  settings, name and home — on what `use` names, resuming the
  conversation where the coding agent can reopen it (`resumed`). The
  restart judges the choice again; `ok` is what a menu offers.
- **Who.** Both routes check FIRST that the caller is the session's own
  person, as themselves: anyone else — view-as, a frame or a backend, a
  terminal's or an agent session's token, the root token, their
  workspace agent — is 403 with the same words whatever the id; another
  person (an admin too) gets 404, as for an id that doesn't exist. A
  session their workspace agent started is switched only by them: its row
  and events still name no sign-in.
- **The old credential** leaves with the old session: its coding agent's
  process and sandbox end before the new session opens (a key Codex wrote
  lived in that sandbox's private key home), and the new session masks
  the old secret too in what it shows — a resumed conversation replays
  what the old process printed.
- The words a session says after a switch, one quiet notice: "Now signed
  in with ‹name›." (in a session its workspace agent started: "with your
  saved sign-in"), "Now signed in with ‹coding agent›'s own login in this
  home.", "Now running on the workspace's models."
- `fixed` (with no `options`): this session's sign-in isn't switched here
  — a sub-agent's follows its person's sub-agent setting (D345), a
  scheduled job's run its job's rules (D346); a restart naming a sign-in
  for it is 409, the session running.
- An xbind before this answers no `switch`: a client offers no switch
  there (and its restart answers `home`/`connector` 404, the session
  running).

## Plan usage and the account

What a person's running coding agents say over ACP of the account they run
on and of its plan usage (D360). xbind asks no provider and reads no
credential file for it: it keeps what the adapters already send —
`auth/status` and `auth/status_update` (the account), `quota/status` and
`quota/status_update` (the usage; ACP marks these unstable), the older
`_auth/status_update` from an adapter without `auth/status`, and a turn
answered -32003 (Quota exceeded). It asks a session's agent once, when the
session opens, for what the agent advertised; everything else is pushed.
The answers and the pushes are taken in the order the agent sent them, so
a row is the agent's latest word. Claude Code (claude-agent-acp 0.117.1)
and Codex (codex-acp 2.15.0) send both; an agent that sends neither leaves
nothing — no row, no error.

`GET /agent/usage`:

```
{ "usage": [
  { "key": "home:claude",        saved:<sign-in id> | home:<harness> | home:<harness>:tile:<id> (a tile's fresh home)
    "harness": "claude",
    "source": "home",            saved (a saved sign-in) | home (the CLI's own login in your home)
    "signin": "si_3f0c…",        source saved: the sign-in
    "tile": "apps/crm",          a tile's fresh home: the tile its session ran on
    "state": "authenticated",    as the agent said: authenticated | unauthenticated | not_required | unknown
    "account": {"label": "Claude Max", "email": "ada@example.com", "organization": "Example Org",
                "active": true, "kind": "account", "plan": "max"},   name, description too where said
    "accountAt": 1794844000000,
    "quota": {"pools": [ {"poolId": "plan", "label": "Plan usage", "state": "available",
               "meters": [ {"meterId": "five_hour", "label": "5-hour limit", "usedPercent": 23,
                            "window": "PT5H", "resetsAt": "2026-12-17T15:00:00Z", "status": "ok"},
                           {"meterId": "seven_day", "label": "Weekly limit", "usedPercent": 41.5,
                            "window": "P7D", "resetsAt": "2026-12-21T09:00:00Z"} ]} ]},
    "quotaAt": 1794844100000,
    "exceeded": {"poolId": "plan", "meterId": "five_hour", "resetsAt": "2026-12-17T15:00:00Z"},
    "exceededAt": 1794844100000 } ] }
```

- One row per sign-in source that reported since xbind started: a saved
  sign-in (a removed one is not answered), the CLI's own login in your
  home, a tile's fresh home apart. Never the workspace's LLM connector (it
  has no plan). Kept in memory only: an xbind restart forgets them until
  the agents speak again. Times are Unix milliseconds — when each part was
  last said; a client says how old it is.
- `account` is the agent's active account as it named it, every field
  optional but `label`. Claude Code on a saved setup-token says
  `"Claude subscription"`, description `"OAuth token"`, and no email; an
  API key is `"Anthropic API key"` / `"OpenAI API key"`.
- `quota.pools` replaces the last snapshot whole. No pools: none known —
  an API key has no plan usage, and Claude Code says nothing before a turn
  ran. A meter's values are optional; `status` ok | warning | exceeded; a
  pool `state` a client doesn't know reads as unavailable.
- `exceeded`: a turn the limit refused, until a later snapshot shows
  nothing used up or `resetsAt` passed. The session's own `turn.end` says
  only `errorKind: "quota_exceeded"` and a fixed sentence
  ([agents.md](/docs/protocol/agents.md)).
- With `?session=<id>`: the row one of your own live agent sessions
  reports into — `key` `""` for someone else's session, an unknown one,
  or one the connector serves; `usage` `null` until its agent said
  something.
- The `agent-usage` event ([events.md](/docs/protocol/events.md)) carries
  a changed row, to your own sockets alone.

**Yours alone.** The route and the event follow the saved sign-ins' rule:
a person's own session, app or device (the root token for its own home).
An admin sees only their own — the people view stays counts —, view-as, a
preview, another viewer of a session, a tile's credentials, a terminal's
or an agent session's token and your workspace agent get 403 or nothing.
None of it is in a session's events, its history or its log, and xbind
logs none of it (ACP asks clients not to log name, email or organisation).

## What other routes say

- `POST /term/sessions` takes `signin`: one of the caller's sign-ins by
  id, `"none"`, or nothing for their default for the harness. 404 for an
  id that isn't theirs; a person's workspace agent can't send it (403).
- A session's row (`GET /term/sessions`, `GET /term/sessions/<id>`) and
  one of its first `notice` events carry `signin: {source, id?, name?,
  why?, trust?}` once the sandbox settled it:

  | `source` | The session signs in with |
  |---|---|
  | `saved` | the person's saved sign-in `name` |
  | `home` | the coding agent's own login in the session's `$HOME` — the tile's own login |
  | `connector` | nothing: the workspace's LLM connector serves it |
  | `none` | nothing was found: the agent will say it is signed out |

  `why` (with `id` and `name`) says why a saved sign-in the person has is
  not used: the tile's source isn't only theirs and they haven't said
  they trust it (`trust` then carries the question, as `here.trust`), a
  start by their workspace agent they approved without it (then with no
  `id`, `name` or `trust`: what the agent can read of a session names
  nothing of the person's — a session it started on an accepted sign-in
  says `source: "saved"` and no more),
  the connector alone may serve there or was chosen, the vault is sealed,
  a switch is off, it expired, or the CLI is signed in on its own in this
  home (Codex).
- `GET /agent/providers[?cwd=]` adds `saved: {id, name, kind, expiresAt?,
  inject, why?, trust?}` to a harness the caller has a default sign-in
  for: `inject` — a session of theirs on that tile would get it — `why`
  not, and `trust` where the tile asks for it first. Read by a person's
  workspace agent it is `saved: {inject: false}` — that one exists, and
  nothing of it. Its `llm.use` reads `own` where a saved sign-in would serve.
- A session that holds a saved sign-in has it masked in everything xbind
  keeps or sends of it — events, history, the session's log,
  `GET /delegate/sessions/<id>/result` — as `[saved sign-in]`: the value
  on the joined text of each stream (a message, thinking, a tool's output
  deltas), with anything between its characters, and its base64, hex and
  `%XX` forms; credential-shaped strings (`sk-…`, `AIza…`, `gsk_…`,
  `xai-…`) read `[redacted]`. A piece of a stream whose end could be the
  start of a match is delivered with the next piece. **This lowers
  accidental exposure and is not a guarantee**: the coding agent, its
  model and what it runs hold the credential
  ([agent-signins.md](/docs/agent-signins.md) → "Who can read it").
- `POST /term/sessions/{id}/restart` keeps the sign-in the session was
  started with and never adds one — unless `{signin: <id>}` names the
  sign-in its person chose for that session on its own card (D267): the
  person themselves only (403 for their agent, a session's or a tile's
  token, view-as, the root token), one of theirs (404), judged by the rule
  (409 with why, the session running on); a later restart keeps it. With
  `when: "idle"` it waits for the running turn's end
  ([agents.md](/docs/protocol/agents.md) §A session opened again). A
  session a person's workspace agent started that waits for their sign-in
  says `needsSignin: true` on its row ([agents.md](/docs/protocol/agents.md));
  the sign-in's shell for it is `/ws/term?…&purpose=signin&for=<session>`
  (an ordinary shell that runs the CLI's login: `…&for=<session>`), which
  takes that session's home ([terminals.md](/docs/protocol/terminals.md)).
  `GET /agent/history` entries carry
  `signin: true` for a session that ran on one, and an admin viewing as
  the person reads no such transcript (403).
- `GET /delegate/start-defaults` says per harness what a session would
  run on (`signIn`: `connector` | `own` | `needed` — never a saved
  sign-in) and `signInOffered` where the person has one; a start's
  preview carries `signIn`, `signInId` (the sign-in the sheet names —
  only where a session of the person's own there would carry it: not
  where the connector serves by a rule or their choice, never one its
  coding agent refused or that expired), `signInTrust`, and
  `signInWithStart: true` (D268: approving the start accepts that
  sign-in). A session a person's workspace agent starts has their sign-in
  only by their approval of that start — this version's (`knows:
  ["signin-with-start"]`, unless `signin: false`) or an older client's
  ticked line (`signin: true`) — never under "start without asking"
  ([delegation.md](/docs/protocol/delegation.md)).
- An admin's `GET`/`POST` on another person's session that carries a saved
  sign-in is 403, as on a partitioned tile; `DELETE` still ends it. Such a
  session's `session` events reach its person's sockets only.
