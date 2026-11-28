# A fresh home on a tile you have not trusted, and the question before it

> Status: live

Decision D255 (the owner, 2026-11-27: "Untrusted tiles and homes - If I
don't trust a tile use a fresh home, but also ask if user is sure they want
to proceed/how much they trust the tile?"). Supersedes the copy-on-write
view of D245 (`plans/wsagent/home-on-untrusted-tiles.md`, whose status and
affected sections now point here); keeps everything else of D245 — who
must answer, the trust's basis, the sticky record of past editors, the
root token's seam, the confinement, the sweep.

## 1. Why

D245 gave a session on a tile that isn't only the person's, and that they
have not trusted, a copy-on-write view of their home: it READ the real
home and its writes stayed on the tile. That closed the planted-file
attack and left reads open (D245 §9): the tile's code could read every
credential a tool had left in the home — `~/.claude/.credentials.json`,
`~/.codex/auth.json`, `~/.ssh`, `~/.netrc`, `~/.config/gh`, `~/.aws` — while
the chip said the home was safe. A list of paths to hide is never complete
(D245 §9 says where that road ends): a home with nothing of the real one in
it is the honest form.

## 2. The rule: two levels, per person and tile, remembered

One function decides, for every session that mounts a home, on the
resolved tile: `homePlanFor` (`internal/term/home.go`). A session's home is

| Level | `home.mode` | What the session has |
|---|---|---|
| **yours** | `own` | the person's real home, read-write — on their own tiles (as before), and on a tile they trust |
| **fresh here** | `fresh` | a home that exists only for this person on this tile: seeded with the skeleton a new home gets (`.bashrc`, `.bash_profile`, `.zshrc`) and **nothing** from the real home; kept from session to session; never deleted by xbind; listed and forgettable by the person |

It is **fresh** exactly where D245 gave the copy: the tile's source needs
the person's trust (`signins.Source.NeedsTrust`) and has not got it
(`signins.Store.Trusts`, at every judgement: basis, voiding, the host's
switch). The level is **remembered** per (person, tile identity):

- **trust** — a live trust answer (`data/signins/<user>.json`, as since
  D230; an answer given before this change stays valid: it means the same,
  `TrustMeans` 2, the basis `tb2_`);
- **fresh** — the person chose "Use a fresh home here"
  (`chosen` in the fresh home's `meta.json`, §6);
- **nothing yet** — neither: a client that can ask asks before the session
  starts (§3); one that can't gets the fresh home (§4).

Trusting clears a remembered "fresh" (so a trust that goes void later asks
again, with the tile as it is then); choosing fresh, or withdrawing a trust
anywhere, records "fresh" and withdraws the trust — ending the sessions that
have the real home there, as withdrawing trust did. A void trust is no
answer: the person is asked again.

**A session on a fresh home is confined like a member's, whoever opened
it** (D245 review H1 holds: an admin's unrestricted sandbox could remount
the workspace without its masks and reach `homes/<them>`): the restricted
tier, the allow-list view. **The network** (fix round, F8 — the spec is
fixed, not the clamp): an admin's (the root token's) session on a fresh
home loses the host's network — asked for it, it runs on the tile owner's
network, or offline, and says so; a **member's** keeps whatever it would
have there anyway — the network the tile's org gives its members (a
member never had the host's). The root token's rules are unchanged (its
own trust answers, its home `homes/owner`); its confined note is true for
the credential that opened the session (§3.4).

The middle level of D245 — "read my home, keep changes here" — is
**dropped**. Keeping it as a third, warned level would take (not built):
1. a third answer value (`copy`) beside `fresh` and trust, remembered the same way;
2. the hold (`sandbox.StartHold`, kept on this branch for encrypted homes) wired back in as `homeCopies.acquire`;
3. a third choice on the sheet and the approval line, warned like trust ("this tile's code can read your home");
4. the copy's upper and the fresh home kept apart (two directories per layer), and its words in every client;
5. tests: D245's `TestHomeCopyAttack` and `TestHomeCopySeesTheRealHomeAsItIsNow` back, per flavour.

Who the session is for (D245's table, with the new level):

| Opener | Home |
|---|---|
| the person (browser, app, device, `bx` with their credential) | the rule; asked first when the client says it can ask and there is no answer |
| their workspace agent (a delegate start) | the rule, for the person: fresh unless they trust the tile. The approval sheet carries the home line (§3.3); a start their preference lets go unasked gets the fresh home |
| the root token | the rule, with its own trust answers (`signins.RootTokenUser`); asked like a person |
| a terminal's token (`bx agent` in a shell) | never more than the session it was minted for: `own` only when that shell has the real home, else the tile's fresh home (the same one the shell has). Never asked |
| any other credential, view-as | they open no session; the rule answers fresh for them all the same |

## 3. The question

Asked in xbin's own chrome, before a person's FIRST session on such a tile
— a terminal, a by-hand coding-agent session, a session their workspace
agent starts through an approval — and only where there is no remembered
answer. Who is asked: the person's own session, app or device, or the root
token itself (`signinPerson`, `RootTokenAsks`); never an agent, a delegate,
a tile credential, a terminal's token or view-as.

What it shows, each fact its own element (no "·" separators): the tile
(its name, its path), who owns it, who else can change its code (each
person a chip, by account id with the display name beside it — never
instead), who could before (`past`, with the day), and — where trusting is
switched off — why only the fresh home is offered. The words of the two
choices:

- primary — **Use a fresh home here**: "Nothing from your home is visible
  to this tile. What you set up here stays here." Never warned.
- secondary — **Trust this tile**, warned and armed like today's trust
  (`ArmedButtons`: the person's own click, a moment after it shows, never
  Enter or a script): "Trusting means this tile's code can read and change
  your home — your git identity, SSH keys, logins — and xbin uses your
  saved sign-in here. People who can change this tile could read them."
- **Cancel**: nothing is recorded and nothing starts.

### 3.1 The sheet, desktop (the tile window's modal)

```
+--------------------------------------------------------------+
| Which home on this tile?                                     |
| This tile isn't only yours. Choose what its code may see.    |
|                                                              |
|  TILE         [ Leads ]  [ apps/leads ]                      |
|  OWNER        [ org sales (Sales) ]                          |
|  CAN CHANGE   [ dev1 (Dev One) ]  [ sales1 (Sales One) ]     |
|  COULD BEFORE [ bob ]  [ until 2026-11-18 ]                  |
|                                                              |
| +----------------------------------------------------------+ |
| | Use a fresh home here                        (primary)   | |
| | Nothing from your home is visible to this tile.          | |
| | What you set up here stays here.                         | |
| +----------------------------------------------------------+ |
| +----------------------------------------------------------+ |
| | (!) Trust this tile                     (armed, warned)  | |
| | Trusting means this tile's code can read and change your | |
| | home ... People who can change this tile could read them.| |
| +----------------------------------------------------------+ |
|                                                   [ Cancel ] |
+--------------------------------------------------------------+
```

### 3.2 The sheet, phone (430 px: the window is the phone's sheet)

```
+------------------------------------+
| Which home on this tile?           |
| This tile isn't only yours. ...    |
| TILE                               |
| [ Leads ] [ apps/leads ]           |
| OWNER                              |
| [ org sales (Sales) ]              |
| CAN CHANGE                         |
| [ dev1 (Dev One) ]                 |
| [ sales1 (Sales One) ]             |
| +--------------------------------+ |
| | Use a fresh home here          | |
| | Nothing from your home ...     | |
| +--------------------------------+ |
| +--------------------------------+ |
| | (!) Trust this tile            | |
| | Trusting means ...             | |
| +--------------------------------+ |
| [ Cancel ]                         |
+------------------------------------+
```

More than three editors (or past editors): the first three and "Show all
N"; the trust choice stays disarmed until everyone has been shown (as the
approval's trust line).

### 3.3 The workspace agent's approval: the Home line

```
 Home    (*) A fresh home here
             Nothing from your home is visible to this tile.
             What you set up here stays here.
         ( ) Trust this tile            [NOT ONLY YOURS] whose...  (armed)
             Trusting means this tile's code can read and change ...
 Sign-in Runs without your saved sign-in.
         [ ] Use my Claude Code sign-in for this session   (only with Trust)
```

Fresh is preselected. The tile's facts are a grid of labelled rows, each
value a chip (`.homefacts`), and each choice is a radio beside its words
(`[data-row="home"] > label.row`; the trust one inside its warned box) —
drawn in a browser by the `approvalHome` harness pass (dark and light,
1400 and 430). The iOS app has no choice: its approval says which home
as a fact row, "Home: A fresh home on this tile" or "Your real home (you
trust this tile)" (`preview.session.home.trusted`), its words from the
web's (`HOME_FACT`, through `native/tools/delegation-words.mjs`'s
vectors); allowed there, a start on a tile not trusted gets the fresh
home. A plan's start line on a tile that is there says so among its
effects. A workspace agent's own start body may not carry `home` (400
naming it: its person chooses). Trust is a `data-widen` radio (the approval's
`WidenGuard`): the person's own click, armed, never Enter. A start on the
person's own tile, or one they trust, shows no Home row; a continue of a
session that is there (no new session) neither. Approved with
fresh, the answer "fresh" is remembered (`via: "approval"`); with trust,
the trust is kept as one ticked on the sheet's trust line is today
(`via: "approval"`, basis-bound). The sign-in line still needs the trust:
ticked without it, the session starts without the sign-in (today's
`unticked` words). The agent reads which home the session has (`home.mode`
on its row) and nothing of who owns the tile.

### 3.4 The status bar's home chip, and its change menu

```
 [>_ Bash] [^ home: fresh here]  [org network v] ...    (fresh: a button)
 [>_ Bash] [^ home: yours]       [org network v] ...    (own tile: a link to the docs)
 [>_ Bash] [^ home: yours v]     [org network v] ...    (a tile you trust: a button)
```

Clicked, the chip opens the question's sheet in its **about** view
(`<bx-home-choice .about>`, fix round): the same labelled rows (tile,
owner, can change its code — chips, no "·"), then one short line per fact
— what this session sees; for an admin only, that it is confined like a
member's until they trust the tile — and the actions. The warning is on
the trust action alone:

```
+----------------------------------------------------+
| Your home on this tile: fresh                      |
| TILE                 [apps/leads]                  |
| OWNER                [org sales (Sales)]           |
| CAN CHANGE ITS CODE  [dev1 (Dev One)] [sales1 ...] |
| This session sees a fresh home for this tile:      |
| nothing from your home. What you set up here ...   |
| You're an admin: until you trust this tile, ...    |
| +- warned ---------------------------------------+ |
| | [! Trust this tile]  (armed)                    | |
| | Trusting means this tile's code can read ...    | |
| | New sessions here then have your real home; ... | |
| +-----------------------------------------------+ |
| How homes on tiles work                            |
|                    [Forget this tile's home] [Close] |
+----------------------------------------------------+
```

and the trusted chip: "This session sees your real home, read and
written: you trust this tile. xbin uses your saved sign-in here." with
**Use a fresh home here** and Close.

"Use a fresh home here" says first how many sessions with the real home it
ends (this one included). "Forget this tile's home" asks first and ends the
sessions on it. One question is open per window at a time (a second start
waits for its answer); a start from outside the window opens it to ask. A session never switches home while it runs: a change is
for new sessions, and the sessions with the real home end.

A start that said it asked and is refused (409 `{needsHome}`: the tile
changed between the question and the start, or the answer was forgotten)
is asked again over its tab (fix round, F3): the terminal can't see a
refused handshake's status, so it tells its window (`bx-home-refused`),
which looks (`GET /agent/signins/home`) and, where there is a question,
asks it, then re-dials (at most twice); the Agent tab's POST sees the
409's `needsHome` and does the same — never raw error text; Cancel closes
the tab.

On a fresh home the Agent tab's sign-in offer (the guided card on its
tile flow, and the "Sign in to …" button) says first, in one sentence,
that the login is stored in this tile's fresh home where the tile's code
can read it (`homeLoginNote`); the app's signed-out banner says the same
(`AgentSignInWords.freshHome`, from the session row's `home`).

## 4. Every start path, and what it does with no answer

| Start | Path | No remembered answer |
|---|---|---|
| a terminal from the tile window | `GET /ws/term?cwd=…&home=ask` | the frame asked first (`GET /agent/signins/home`); a dial without an answer is 409 `{needsHome}` before the upgrade, nothing started |
| a by-hand agent session (the window's launcher) | `POST /term/sessions {…, home: "ask"}` | the same: asked first; 409 `{needsHome}` otherwise, nothing started |
| a guided sign-in's shell (`?purpose=signin`) | `/ws/term` without the word | the fresh home + the note |
| an older web page, the iOS app, `bx` from a terminal or the host, a script | `/ws/term` or `POST /term/sessions` without the word | **the fresh home** (never a refusal); the session's first lines (a terminal) or its first notice (an agent) say no one asked, which home it has, and how to change it |
| the workspace agent's start, approved | the delegate gate → `OpenAgentWith` | the sheet's Home line answered it (fresh preselected) |
| the workspace agent's start on the person's preference | the same, no sheet | the fresh home; the agent reads `home.mode: fresh` |
| `bx agent` in a shell (terminal token) | `POST /term/sessions` | never asked: the shell's own home (above) |
| a restart, a resume | `RestartAgentOnto`, `resume:` | a session that ran on a fresh home (or, before this change, a copy) stays on the tile's fresh home; one that had the real home is judged anew, never asked |
| the terminal relay (attach by id) | `/ws/term?session=` | no new session |

## 5. Wire additions (all additive except the mode's value)

- `GET /agent/signins/home?tile=<p>` — a person (or the root token
  itself). `{home}`: the home a session of theirs there would get now —
  `SessionHome` with `ask` (no answer yet: a client that can ask asks
  first), `choice` (`fresh` | `trust`: the remembered answer), `trusted`
  (the real home because they trust the tile), `trust` (the question:
  the facts the sheet shows, with its `basis`), `fresh` (the tile's
  fresh home's row, when there is one). Light: no sizes measured.
- `PUT /agent/signins/home {tile, choice: "fresh" | "trust", basis?,
  shown?}` — a person (or the root token itself): the answer. `trust`
  takes `basis` and `shown` and is refused exactly as `POST
  /agent/signins/trust` is (409 `{changed}`, `{reload}`, 403 off, 409 the
  tile is yours alone); `fresh` withdraws a trust for that tile (its
  sessions with the real home end: `ended`) and remembers fresh. →
  `{home, ended?, trust?}`.
- `home: "ask"` in `POST /term/sessions`, `home=ask` on `/ws/term` — the
  capability word: "this client asks". With it and no answer: **409
  `{error, needsHome: <the question>, docs}`**, nothing started.
- `SessionHome.mode` is `own` | `fresh` (was `own` | `copy`: **breaking**);
  new fields `ask`, `choice`, `trusted`; `GET /agent/signins` `homes[]`
  rows gain `chosen`, and a row of its own for a v0.3.82–85 copy kept
  from before: `before: true`, its id the layer's + `.before`, forgotten
  by that id (its own Forget; the tile's fresh home stays).
- Past sessions (fix round, F2): a session's own token (a terminal's, an
  agent session's) lists, reads, deletes and resumes only history entries
  of its own kind of home; one from a fresh-home session never an entry
  recorded with the real home, or with none (before D245: the real home).
  `(*Manager).HistoryHomeFilter`; the person's own credential unchanged.
- The approval: `preview.session.home` `{mode, trust?, trusted?}`; `POST
  /delegate/requests/{id}/approve` takes `trust: true` without `signin`
  where the preview carries `home.trust` (the Home line), and an approval
  of such a start without it records fresh.

## 6. Storage, seeding, and what is on disk

`data/home-copies/<home key>/<id>/` — the place D245's copies had, so the
list and forget routes, the identity-following and the "never deleted by
xbind" rules hold unchanged. `<id>` is a hash of the tile's identity.

```
data/home-copies/<home key>/<id>/
    meta.json   tile, name, ident, created; chosen (+ via): the answer
    home/       the fresh home — bound as ~
    seeded told xbind's marks beside it: the skeleton is in; a session said what it is
    upper/ work/ overlay   a D245 layer (v0.3.82–85): KEPT FROM BEFORE, never
                mounted, never changed
```

**What is what is read from the disk under xbind's own layout, never
from `meta.json`'s optional fields** (fix round, F8): `home/` is the
fresh home; `upper/` (whatever it is) is a copy kept from before. A
downgrade to v0.3.85 rewrites `meta.json` with its own fields (losing
`chosen`: the person is asked again) and makes `upper/` and `work/`
beside `home/`; after the upgrade back `home/` is still the home and
that `upper/` is kept from before. The marks are files beside the parts,
never in a home.

- **Where**: ONE function answers "where does this person's home for this
  tile live": `(*Manager).freshHomeAt` (`internal/term/homefresh.go`).
  The encrypted-homes branch changes that function to place it inside the
  person's volume (and the bind's source with it); nothing else names the
  path. (As built, D258 — `encrypted-homes.md` §3.16: `freshHomeAt` still
  names the LAYER, whose `meta.json` and marks stay under `data/home-copies`
  for every person; for a person whose home is encrypted the home itself
  is `vol/tiles/<id>/home` in their volume, mounted as a clone of the
  overlay `t.<id>` of their hold — `term/hometile.go` — and the plain
  bind below is the plaintext person's.)
- **The bind**: `Src` the fresh home, `Dst` `homes/<user>` — a plain bind
  mount nested over the `homes` mask, in every sandbox kind (the VM's jail
  takes the same spec). No overlay, no hold. The real home is mounted
  nowhere in such a session.
- **Seeding**: a fresh home made here is an empty directory xbind creates
  (mode 0700); the skeleton is written into it by a confined run
  (`confine.Run`: `tar -x --skip-old-files` from a stream xbind builds of
  the embedded skeleton) — never by xbind's own process.
- **D245's layers are never adopted** (fix round, F1 — decided: do not
  adopt, ever). v0.3.82–v0.3.85 could have written a layer per person
  and tile; its `upper/` holds what a copy session changed under `~` —
  which includes **copies of real-home files** it changed there (a key, a
  login, shell history), copied up by the overlay. Adopting it as the
  fresh home would have put those copies in front of the tile's code —
  the very thing a fresh home is for. So the layer is **kept exactly as
  it is**: never mounted, never modified (no whiteout clean: xbind
  deletes nothing on its own, and no failed adoption can strand a
  session; fuse-overlayfs's `.wh.*` files and `override_stat` xattrs stay
  as they are), and the tile gets a real fresh `home/` beside it, seeded
  as any other. It is listed for its person as **"Kept from before: this
  tile's copy of your home from an earlier version — it may hold copies
  of files from your real home that were changed here (keys, logins,
  history)"**, with its size (the confined size path, a link never
  followed) and its own Forget (by the person's click: the copy's
  `upper/`, `work/` and stamp by confined removals; the layer once
  nothing else is left). No "bring it into the fresh home" feature: the
  migration note says how a file can be had — an admin reads it on the
  host under `data/home-copies/<user>/<id>/upper/` and hands it over —
  and to rotate the keys and tokens used on a tile not trusted (its code
  could read them under v0.3.82–85).
- **The tile is read again where its home is had** (fix round, F5):
  `homeBind` asks the tile's identity again before it acquires the fresh
  home; one that differs from the plan's (the tile deleted and made
  again at its path while the session was being opened) or can't be read
  refuses the start — no home at all is mounted.
- **Never deleted by xbind**, persistent, followed by tile identity, a
  gone tile's kept and listed, a deleted account's kept and listed to
  admins (D245 §5, unchanged). Forget (`DELETE /agent/signins/homes/<id>`)
  is the person's act: its sessions end first, then a confined removal.
- **Downgrade**: an older xbind (≤ v0.3.79) ignores `data/home-copies/`
  and mounts the real home read-write everywhere (nothing lost); v0.3.82–85
  would mount a copy over the real home again (its upper the layer's
  `upper/`, empty where D255 made only `home/`); the upgrade back reads
  the disk as above.

## 7. Security rules, each with the test that holds it

Each shown red without its rule (the change's red-run log).

1. **A session on an untrusted tile with no trust cannot read the real
   home by any path** — `~`, the workspace path of `homes/<user>`; no
   mount of the real home in `/proc/self/mountinfo` — as a member, an
   admin and the root token's terminal. `TestFreshHomeHidesTheRealHome`
   (internal/term, real sandboxes), e2e `TestFreshHomeOnATileThatIsntOnlyYours`.
2. **What it writes under `~` is there next time on that tile, and only
   there**: not in the real home, not in another tile's fresh home, not
   in another person's. Same tests.
3. **A fresh-home session is confined whoever opened it**: an admin's and
   the root token's session is the restricted tier (the remount attack
   reaches neither the real home nor their own tile). `TestHomeFreshConfinesAdmins`,
   `TestFreshHomeAdminIsConfined`.
4. **Trust gives the real home read-write; withdrawing it ends those
   sessions and the next one is fresh** (untrust, a change to fresh, a
   void basis, trusting switched off). `TestFreshHomeTrustAndBack`,
   `TestHomeSweep`, `TestHomeTrustSwitchedOffByTheHost`.
5. **Only the person's own credential gives an answer**: an agent or
   delegate, a frame token, a terminal's token, a tile credential and
   view-as are refused (403) on both routes. `TestHomeChoiceRoutes`.
6. **A start with the capability word and no answer starts nothing** —
   no session, no sandbox, no fresh home made — and answers 409
   `{needsHome}`. `TestHomeAskStartsNothing`, `TestHomeChoiceRoutes`,
   `TestFreshHomeAskAndSeed`, e2e `TestFreshHomeOnATileThatIsntOnlyYours`.
7. **A start without the word gets the fresh home, and its first lines
   say so and how to change it.** `TestHomeUnaskedStartsFresh`.
8. **The workspace agent's start**: fresh by default, trust only by the
   person's tick on the Home line, the agent told the mode and nothing
   else. `TestApprovalHomeLine`.
9. **An existing copy layer is kept as it is, never used, never
   changed**: a session on its tile sees none of its copied-up files, the
   layer's tree is byte-for-byte as before (hashed), it is listed as kept
   from before, and a downgrade-shaped `meta.json` changes none of it.
   `TestHomeKeepsACopyLayerAsItWas`, `TestFreshHomeKeepsTheCopyFromBefore`
   (real sandboxes, whiteouts made with mknod).
10. **Forget is the person's act only**; nothing else removes a fresh home.
    `TestHomeLayerStore`, `TestHomeCopyRoutes`.
11. **The person's own tiles and trusted tiles are exactly as before**.
    `TestHomeRule`, `TestFreshHomeSoleAdmin`.
12. **A restart or resume of a session on a fresh home (or a D245 copy)
    stays on the tile's fresh home.** `TestFreshHomeAgentSessions`,
    `TestHomeRule` (keep).
13. **The skeleton is written by a confined run**, never by xbind's
    process. `TestFreshHomeAskAndSeed` (the confine trace: one sandboxed
    `tar`, none on a refused start).
14. **A terminal's token is never more than its shell**. `TestHomeTerminalToken`.
15. **A session's token reads only past sessions of its own kind of
    home** (F2). `TestHomeHistoryByHomeKind`; end to end in
    `TestFreshHomeConfinesAdminsAndBxAgentInAShell` (a fresh-home shell's
    token gets 404 for a real-home entry and an entry with no home).
16. **The tile is the plan's at the bind** (F5). `TestHomeTileIdentityAtTheBind`.
17. **A workspace agent never picks the home** (F8): `home` in its start
    body is 400. `TestAStartIsReadOneWayOnly`.
18. **What a confined session is told is true for its credential** (F8:
    the root token, its shell's token, a person, a person's shell's
    token). `TestHomeFreshConfinesAdmins`.

## 8. What this supersedes in D245

- §2 "copy" and its words → the fresh home; the rule's condition, the
  sticky record, the basis, `TrustShown`, `TrustMeans` and the root token's
  seam stand.
- §4 the mechanism → not used for homes. `internal/sandbox/hold*.go` and
  its tests stay (the encrypted-homes branch builds on the hold); removed
  from `internal/term`: the hold's start, clone, refresh-on-start, death
  watch and flavour stamping (`startHold`, `acquire`, `drop`, `watch`,
  `prepareCopy`, `overlayHold`, `homeCopies.{holds,prefer,start}`), the
  bind's fd (`homeStarted`), and their tests (`TestHomeLayerDeadHold`,
  `TestHomeCopySeesTheRealHomeAsItIsNow`, `TestHomeCopyServerThatHasStopped`,
  `TestHomeCopyNonRootUser`, `TestHomeCopyPerf`, the overlay halves of
  `TestHomeCopyCycles` and `TestHomeCopyFailsClosed`).
- §5 the layer's place, its life and forget stand; its content is a home.
- §6 the words; §9 "reads stay open" is closed.

## 9. Not built

- The third level (§2, five lines).
- **Copying anything from the real home automatically** — not even git
  `user.name`/`user.email`. A later nicety could offer "bring my git name
  and email" as the person's explicit act; its risk: the tile's code then
  knows the person's identity, and a careless list grows into the copy of
  the home this change removed (`~/.gitconfig` alone can carry
  `credential.helper`, `url.*.insteadOf` with tokens, `include.path`).
- Encrypted homes (D254, built in D258: `encrypted-homes.md` §3.16, §3.17):
  for a person whose home is encrypted a tile's fresh home lives in their
  volume (`vol/tiles/<id>/home`, the same `<id>`); the question, the
  answer, the chip, the list and "forget" are this design's as they are,
  rows gain `encrypted` / `bytesAt`, and a plaintext one left under
  `data/home-copies` once the home is encrypted is listed `kept`
  (`<id>.kept`). The home's migration does not carry the plaintext ones
  over: they are kept, and the next session there gets a new fresh home in
  the volume; a D245 `upper/` is not moved either.
- A plan's start line (`agent.start` in a change set) keeps its trust line
  under the sign-in line; it has no Home line of its own: a plan's start
  on such a tile without a trust gets the fresh home.

## 10. Never break users

- A person's own tiles, trusted tiles, a one-person install, the root
  token on the workspace's tiles: unchanged.
- **Breaking**: on a tile that isn't only theirs and that they haven't
  trusted, a person no longer sees their real home — dotfiles, git
  identity, SSH keys, a login kept in `~`. Migration note
  `docs/changes/2026-11-27-fresh-home-on-untrusted-tiles.md`: trust the
  tile, or set up in the fresh home what the work there needs. Marked
  BREAKING in the changelog.
- What a person wrote on a tile's copy (v0.3.82–85) is that tile's fresh
  home now; nothing is lost.
- `home.mode` reads `fresh` where it read `copy`; an app or page from
  before shows no home word for it (the app reads only modes it knows; an
  open page reloads).
