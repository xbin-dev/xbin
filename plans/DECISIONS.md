# XBin — Decision Log

> Status: **live** — the decision log; every non-obvious choice gets an entry here.

Status meanings:
- **NEEDS CALL** — blocks or shapes early work; want an explicit decision.
- **DEFAULT SET** — a default is picked and the plans assume it; veto if wrong.
- **ACCEPTED TRADE-OFF** — known wart, recorded so it's deliberate.
- **RESOLVED** — decided (date, decider).

## Where the entries are

The log is split to stay under the 1 MiB guard on committed files
(`make large-files`). This file is the entry: the status meanings above, this
index and the recent entries below. Older entries were moved, byte for byte,
into archives:

| File | Holds |
|---|---|
| [decisions/D001-D099.md](decisions/D001-D099.md) | the opening sections (resolved calls, needs-a-call, the RT, ISO, CM, BU, ND, ING series, accepted trade-offs, review findings, implementation notes, residual risks, LC series) and D1–D99 |
| [decisions/D100-D149.md](decisions/D100-D149.md) | D100–D149 |
| [decisions/D150-D179.md](decisions/D150-D179.md) | D150–D179 |
| [decisions/D180-D229.md](decisions/D180-D229.md) | D180–D229 |
| [decisions/D230-D258.md](decisions/D230-D258.md) | D230–D258 |
| [decisions/D260-D287.md](decisions/D260-D287.md) | D260–D287 |
| [decisions/D288-D359.md](decisions/D288-D359.md) | D288–D359 |

An archived entry stands until a later entry supersedes it; nothing is added
to an archive. A new entry goes at the end of this file, in number order.
When this file passes about 450 KB, move its oldest whole entries into a new
archive `decisions/D<first>-D<last>.md` (three-digit numbers) and add its row
here: cut from the old end, never reword.

---

## Recent decisions (from D360)

- **D360 — Plan usage and the account's name come from what the coding
  agents already report, and are the person's alone** (2026-12-17; the
  owner's request: "Claude and Codex sign-ins - show plan usage (some
  other acp workspaces do somehow), show some account name and/or email
  if possible").
  - **What.** xbin consumes what the running adapters send over ACP —
    `auth/status` and `quota/status`, their updates, and a turn's
    quota-exceeded error — and shows it: the plan's name, the account
    (email, else name), and the plan's meters (the 5-hour and weekly
    windows, or what the adapter names) with their reset times, in
    Settings → You → Coding agents, in the Agent tab's header (the meter
    closest to its limit; "Plan limit reached" and when it resets), and in
    the agent template's harness account line. The last snapshot is kept
    per person and per sign-in source (a saved sign-in, or a coding
    agent's own login in a home; never the workspace's LLM connector), in
    memory only, said with its age. **xbind never calls a provider and
    never reads a credential file for it.** It is the person's alone, on
    the saved sign-ins' own rule: a person-only route (`GET /agent/usage`)
    and a person-scoped event (`agent-usage`); nothing of it enters a
    session's events, history or log — a quota-exceeded turn records one
    fixed sentence there, and the reset time goes to the person.
  - **Why.** Both pinned adapters already report it, so nothing has to be
    scraped, and a provider is never called with a person's token by
    xbind (D230). An email and an organisation are personal data: other
    people may read some sessions' events, and the workspace agent reads
    the sessions it started.
  - **What it cannot show, said in words rather than a blank.** A saved
    Claude token (inference scope only) has no email, and its usage
    appears after the first turn; an API key has no plan; nothing shows
    before a session has run.
  - **Rejected.** A "refresh now" that starts a CLI for the purpose; xbind
    calling the providers' usage endpoints with stored tokens (what the
    menu-bar tools do: undocumented endpoints, and against "xbind calls no
    provider").
  - **Mine, not confirmed by the owner:** memory only (gone at a
    restart); "Show my account's email" as one switch per device.
  - **Unverified without real accounts:** the real payloads, whether a
    setup-token's meters appear after a turn, Codex Business credits —
    the owner's checklist is in the keep folder
    (nx-usage/real-account-checklist.md).
  - **The app (D359 and D360 on iOS, 2026-12-18).** The app draws the
    device sign-in and the usage from the answers the web's cards use and
    nothing else: the page and the code from the person's own
    `…/signin/device` answer (never an event, a push or a log), the usage
    from `GET /agent/usage` and the `agent-usage` event. The banner's one
    button starts the sign-in and opens the sheet; closing the sheet
    leaves it running. The page opens in Safari, never an in-app web view;
    a page that is not the provider's is selectable text only. The code
    view is privacy-sensitive and blurred while the scene is not active,
    and Copy writes a local-only pasteboard entry that expires with the
    code. Sign out of a CLI's own login runs its logout line, never
    deletes a file. The header shows usage only once its session's agent
    said it; while it has no key it asks again on load, on every
    agent-usage event and on its minute tick, and a late "none" never
    takes a key away. A session whose status is an error WITH a device
    sign-in offered is not ended (xbind keeps it up for the sign-in). A
    read of the dismissals that began before a change made on the device
    is dropped (it put a dismissed line back).

- **D361 — Switch the sign-in of an open coding-agent session** (2026-12-18).
  **Owner's request (verbatim):** "ACP harnesses - make it possible to switch
  Sign In on an open/started session (currently that requires setting new
  default signin, then stopping and starting sessions)". It completes his
  2026-10-01 ruling: "Multiple logins per harness (e.g. personal + company
  subscription); ideally switch within one session (adapter restart with the
  other credential + session/load resume)."

  **Decided (by the coordinator; the owner has not confirmed these):**
  - The switch is the existing restart in place (D75/D267): `POST
    /term/sessions/<id>/restart {signin}` now also takes `"home"` (the CLI's
    own login in the $HOME the session mounts) and `"connector"` (the
    workspace's models) beside a saved sign-in's id. A saved id is always
    `si_…`, so the words never collide; the field stays a string, which an
    older client (the app's `RestartOptions.signin: String?`) already carries.
    An older xbind answers the words 404 "no such saved sign-in" with the
    session running. Nothing else changes: not the default, not other
    sessions. The conversation resumes where the coding agent can reopen it
    (the home is kept; Claude Code's and Codex's conversations live in the
    home, Codex's private key home links `sessions/`).
  - `GET /agent/signins?session=<id>` answers `switch`: current, busy,
    conversation (resumes | new | none), and per option ok / state (refused,
    expired, trust, home-first, unavailable) / why / trust question / D360
    snapshot — the menu draws it and decides nothing. `fixed` (no options)
    for a sub-agent (D345) or a scheduled job's run (D346): their own rules
    decide, and a restart naming a sign-in for them is 409.
  - Who: the person themselves (`term.SigninOwnAct` = `signinPerson` minus
    their workspace agent), checked FIRST in both routes
    (`term.switchWho`): anyone else gets the same 403 words whatever the id,
    another person (an admin too) the 404 of a made-up id. A session the
    workspace agent started is switched by its person alone (D267's bound
    otherwise stands; its row and notice still name no sign-in).
  - The rule stands: refused/expired not choosable (the restart now refuses a
    refused one too, 409); a tile that isn't only theirs asks the existing
    trust card first; the connector's gate as for an open.
  - The old credential: the old adapter and sandbox end before the new one
    opens (a Codex key file lived in that sandbox's private key home); the
    new session ALSO masks the old secret (its redactor adopts the old one's
    needles), because a resumed replay carries what the old process printed.
    Audit: `signin.switch` lines, from/to as ids and names.
  - UI: the Agent tab's sign-in line is a menu (`<bx-agent-switch>`). A turn
    at work: the switch WAITS for the turn to end ("Switches to ‹name› when
    this turn ends", the one working mark, Cancel), and "Switch now" stops
    the turn after a confirmation naming what is lost. Rejected: stopping the
    turn by default as the network/tile-API pickers' restart does — a sign-in
    switch is often wanted because a plan is near its limit, and waiting
    costs nothing; the pickers' restart is unchanged.
  - Rejected: an object form `signin: {use, id}` (an older xbind would 400
    the whole restart body; an older app's typed string field couldn't send
    it); a separate "switch" route (the restart already keeps tab, name,
    options and resume); deciding options in the client.
  - Not done: `bx agent` has no restart and no sign-in listing — nothing to
    extend (a `bx agent restart <id> --signin <name|id|home|connector>` would
    be refused from a tile's terminal anyway: a terminal's token is not the
    person themselves).
  - The app (iOS): the agent screen's sign-in line is the anchor at the head
    of D360's plan line; its menu is a popover under the anchor (a sheet on
    iPhone), as tall as what it holds and no taller (past a maximum it
    scrolls), drawn from `switch` alone — no SwiftUI Menu (it can't draw
    meters or greyed rows with reasons). Decided by the app stream (the
    owner has not confirmed):
    - `conversation: "new"` is asked first in a plain question ("Switch to
      ‹name›?", Switch / Cancel, `fresh` as its body) — the web says it in the
      menu without asking.
    - A switch that waits for the turn's end is held by the screen only:
      leaving the screen drops it (never a switch later, behind the person's
      back); the menu says so ("Leaving this screen cancels a switch that
      waits."); from the background, the catch-up's turn end runs it.
      Rejected: keeping it across screens — it would need a workspace-wide
      holder that follows the turn of a session no screen shows.
    - Trust stays web-only in the app: a saved sign-in in state `trust` is
      tappable, says where the question is answered, and "Open on the web"
      opens the session's tab (`/?tile=…&session=…`) in the browser; the app
      trusts nothing.
    - Add a sign-in… opens Settings' add sheet for that coding agent over the
      menu (guided where offered, else a pasted key; the default changes only
      where the sheet already says so); once it closes the menu is read again.
      Where one can't be added (switched off, the most kept) it opens Settings
      → Sign-ins, which says why. Sign-ins… opens Settings → Sign-ins.
    - A sub-agent's or a scheduled job's run: the line is plain words (what
      `current` names) with an info mark; a tap shows `fixed`.

  **Unverified without real accounts:** whether Claude Code and Codex
  accept a resumed conversation under another account (thinking-block
  signatures; Codex's reasoning bound to an organisation). Where one does
  not, the menu must say "new conversation" for it: the owner's checklist
  is in the keep folder (signin-switch/real-account-checklist.md).

- **D362 — The workspace agent makes and arranges screens, as lines of a plan** (2026-12-18).
  The owner: "Can the workspace agent lay out screens / mobile screens? If
  not give it the abilities". It could not: it read only the workspace
  default and the org screens, as names and tile paths, and a person's own
  screens — web and phone — live in their `layout` pref, which delegation
  refuses. The design is the coordinator's; the owner has not confirmed it.
  - **What it sees.** `/delegate/map`'s screens gain the person's own and,
    for each screen, a `ref` (`me/<id>`, `org/<org>/<id>`, `default`), whose
    it is, web or phone, its mode, its tiles in reading order, `others` (a
    count of tiles on it the conversation may not see), `canEdit`, and — for
    a Tiled and a phone screen — its arrangement in the layout language.
    Text blocks are never sent. The person's switch "Let my agent see and
    arrange my screens" (agentprefs `screens`, on by default) takes their
    own screens out of the map and refuses a line on one; shared screens are
    not the person's to hide. A delegate's `GET /screens` passed a Tiled
    tree's leaves and a screen's blocks unfiltered: pruned and dropped now.
  - **The layout language.** A tile, a row (side by side) or a column
    (stacked) of layouts, each with a size relative to its siblings; for a
    phone screen the cards in order with their span and rows. xbind owns the
    geometry (`internal/screenlayout`): a Tiled screen's tree compiled
    exactly and held to `tiling.js` by vectors Go writes and JavaScript
    checks; the phone writer ported from `mobile-screens.js` and held to
    `writerProblems`, sizes clamped to the tile's card range; on a Document,
    Fixed or Canvas screen only which tiles — a tile that stays keeps its
    place, a new one is placed by the mode.
  - **Three plan-only kinds**, all "newer kinds" (`knows`): `screen.new`,
    `screen.layout`, `screen.set` (name, icon, mode). A line on the person's
    own screens is personal, starts ticked, and is applied by xbind into
    the approver's own layout (D363) — only for the plan's own person, never
    sent to an admin. An org's screen goes through `PUT /screens/org` as the
    approver under the route's own rule (`orgScreenMay`, now the rule's one
    home) at the revision the line was described at; the default is a
    workspace admin's line. A line on a shared screen is warned, so it
    starts unticked.
  - **Tiles the conversation may not see or name** (`lineAgentRefusal`'s
    per-tile rules) stay where they are and are a count — in the map, a dry
    run, the line, before and after, the outline, a refusal and an inverse.
  - **Undo**: `screen.set` the old values; `screen.layout` on a Tiled or a
    phone screen when every tile was seen; otherwise by hand.
  - **Clients.** The review draws xbind's outline as an outline (the code
    face, a line a block, indents kept; the app draws each line as its own
    text so a wrapped line keeps its depth at large text sizes) — rejected:
    a tree widget (xbind's text is the contract). A note xbind writes
    without a caps tag reads NOTE on the web and in the app (it read
    WARNING). After the person's own Apply in that page the shell reads the
    layout itself, with its writer id, then shows the screen the plan made
    or arranged and opens only the created tiles no screen line places
    (`agent-follow.js`) — rejected: switching at once (a save from a tab
    that has not read the line); the shell, not xbind's dock, drops those
    tiles, so an older shell behaves as before.
  - **The agent's side.** A look tool `screens` (the list; one screen's
    arrangement as a line takes it) rather than layouts in `workspace_map`,
    which stays a line a screen. The backend maps a screen's name to its
    ref, a tile's title to its path and an org's name to its id, and never
    checks the layout language: xbind is the one validator. A refused line
    refuses the plan, and the model is told to propose the rest again.
    Verified against a real model (deepseek-v4.1-flash, 2026-12-18,
    scenarios 32–35: a screen with one tile beside two stacked, a new tile
    onto Home, a phone screen with its first card large, "tidy my screen"
    touching that screen only — each one look and one plan, no question).
  - Rejected: a `screen.delete` (the person closes a screen with one click);
    a picture of the layout on the review (the line's outline says it; a
    follow-up if wanted); arranging Document, Fixed and Canvas screens by
    coordinates (the agent makes a screen Tiled when an arrangement is
    asked for); naming hidden tiles in an inverse; a later line naming a
    tile an earlier `tile.import` line makes (D291 refuses that for every
    kind).

- **D363 — xbind writes a person's own layout, and mends a save made in ignorance of it** (2026-12-18).
  Until now only clients wrote the `layout` pref, whole and with no
  revision. An approved line on the person's own screens (D362) is applied
  by xbind: under the bucket's lock it describes the line again from the
  layout as stored, writes that one screen only while it is what the review
  showed, and publishes the `prefs` event with no writer id, so every open
  client of the person reloads. It never changes `active` (D281).
  - **Why mending.** A client that has not reloaded saves its whole stale
    layout and would undo the line: a tab mid-edit, and above all an older
    shell opening a plan's new tile on the current screen (D281) in the
    moment of the Apply — the main path of "make a tile and put it on a
    screen".
  - **Who has seen a line** is decided by reads, not by what a save holds:
    a client that fetched the person's layout after the line was applied has
    seen it — by its writer id where the read carries `X-Prefs-Writer` (the
    shell and the mobile editor from this release), else by its login
    session or device (all tabs of that browser; counted only from 5 s
    after the plan's apply ended, so another tab's read does not excuse an
    older shell's save that was already on its way). The first design
    judged by the save's content and was wrong: removing by hand the tile
    the agent had just added made the screen "exactly as before", so the
    tile came back.
  - **The rule**, per remembered line, for a `PUT /prefs/layout` of that
    person's own bucket: a client that has seen the line — its save stands
    (without the screen: the person closed it, the line is forgotten). One
    that has not: a screen the line made and the save lacks is added; a
    screen that was there and the save lacks was closed (forgotten); a
    screen exactly as before the line gets the line's result; anything else
    within 60 s of the apply's end gets the result plus any tile only the
    save has (the tile the shell just opened), and later stands, that
    client then counting as having seen it. A save xbind changed is
    published with no writer id, so the tab that wrote it reloads too.
  - Lines are remembered in memory only: 32 a person, 24 h. An xbind
    restart forgets them, and a stale tab then wins, as between two clients
    today. Nothing else about `PUT /prefs` changes: no other key, no tile's
    bucket, no other person's.
  - Rejected: a revision on the layout pref (every client in the wild
    writes it whole without one); a marker inside the screen for clients to
    carry back (an edit path that drops it would turn a person's own edit
    into a stale one); persisting the entries.


- **D365 — An analysis of a workspace agent's conversation runs under that conversation's agent session** (2026-12-18).
  "Why" and "Summarise" (D356) failed on every workspace-agent
  conversation in v0.3.99 and v0.3.100: the LLM connector's holder rule
  (D228 C0) refused the analyst's calls, `403 xbin_llm_policy`, because an
  analysis's runs carry origin `analysis` and the backend sent the
  session's handle only for runs of origin `workspace`. The owner reported
  it; the rule below is the coordinator's and he has not confirmed it.
  - **Decided.** An analysis of a workspace conversation is that
    conversation's text going to a model. So its model calls — its own run
    and every window under it — carry the analysed conversation's handle
    (`wsSessionOfText` follows an analysis run's `origin_id` to the
    conversation, the same person at every hop), and the three hooks apply
    to them as to the conversation's own calls: the header, no call while
    the session is held, none while the agent is off. It runs on that
    conversation's model alone: the offer is that one model, another is
    refused at the start, and every tier of the analyst's config is that
    model (the analyst compacting its own context would otherwise ask for
    the instance's summarising model, which the session does not serve).
    Before it starts, the session is made ready as the conversation's next
    turn would: a handle xbind forgot is opened again holding what the
    conversation holds, a held conversation or a switched-off agent starts
    nothing, in their own words.
  - A call the connector refuses ends the analysis with the connector's
    reason, once, and what to do ("start it again"): no silent retry, and
    not the chat's "write again". A handle that goes while it runs is not
    reopened mid-run (a conversation's turn has nothing for that either).
  - xbind's side is unchanged. AgTT and a tile session's analysis send no
    session, as before.
  - Why: the holder rule makes where a conversation's text goes the
    decision of the orgs whose data it holds; an analysis is the same text.
  - Rejected: an exemption for analyses at the connector (the text could
    then reach any model); a session of the analysis's own (a second record
    of what is held, to keep in step); offering the instance's model list
    (the connector refuses all but the session's); starting while the agent
    is off and letting the first call fail.
  - Tests: the backend's with a stand-in connector that applies the rule;
    `test/isolated` `TestWorkspaceAgentAnalysis` through xbind's real rule
    (the test whose absence let this ship); the browser pass
    `traceWs[why]`.

- **D370 — xbind reads an agent session's stderr itself, from the process's start; the reap ends that read, not a timer** (2026-12-18).
  Found while asking why twelve tests of `internal/term` each took an exact
  5.0 s. A session's stderr was read by the ACP client, which starts its
  reader only once the spawn frame is written. A process gone before that
  frame reached it (ended at once, or dead on its own) had no reader, so a
  failed start waited out a 5 s timer for a drain that could not happen
  and then quoted nothing of what the process wrote. People met it in one
  case: an xbin Agent session ended while a development xbind was still
  building the agent's program stayed "starting" for the whole build plus
  the 5 s (19.6 s measured; 8 ms now).
  - **Decided.** `createAgent` gives the process a pipe of xbind's own and
    reads it from `cmd.Start` on into the session's log, line by line. The
    reader ends at the pipe's end, or when the process was waited for: the
    reap sets a read deadline in the past and the reader takes exactly
    what the pipe holds then, so no line written before the exit is lost
    and a process that escaped the kill cannot keep it reading. A line is
    held up to 16 KiB and logged in pieces beyond (the process is the
    sandbox's). The start's context is the session's: ending the session
    stops its wait for xbin Agent's program, while the shared build goes on
    for the sessions still waiting.
  - `exitWait` stays only as a bound on a broken premise (an error that
    says the process went away while it is never reaped).
  - Rejected: a shorter timer (still a wait, still quotes nothing);
    skipping the wait for killed sessions (every end kills, so a deliberate
    end can't be told from a failure, and the failure still loses its
    lines); the same reader on `exec`'s `StderrPipe` (the wait's close cuts
    off lines still in the pipe); `exec`'s writer with `WaitDelay` (changes
    every session's wait and brings a timer back).
  - Left: a release xbind's verification of the program (milliseconds,
    once per boot) does not follow the context.

- **D368 — Tile icons: two fixed files, drawn in a sandbox, served as xbind's own PNGs** (2026-12-18).
  The owner (verbatim): "Icon mechanics - probably one of two fixed
  filenames, icon.png, at least 256x256, up to 1k, recommended 512, or
  icon.svg, which xbin runtime renders (safely with some pretty
  memory-safe/sandboxed renderer) to .png before serving to frontend."
  The file names and the PNG's bounds are his; the renderer and the rest
  below are the coordinator's and he has not confirmed them.
  - **The files.** `icon.svg` (at most 64 KiB, a square viewBox, at most
    4096 elements 64 deep, UTF-8, no entity declarations) or `icon.png`
    (square, 256 to 1024 px, 512 recommended, 8-bit RGB/RGBA or a palette,
    still, at most 1 MiB) at the tile's root; with both, the SVG wins. No
    manifest field. Anything else is "no icon" with a reason a person can
    act on.
  - **A client only ever gets a PNG xbind encoded.** `GET
    /api/xbin/tile-icon?tile=&size=[&ground=][&v=]` at ten fixed sizes
    (16 to 512), immutable when `v` names the icon's content tag, `nosniff`
    and a sandboxing CSP. A tile author's PNG chunks and SVG never reach a
    browser or the app.
  - **The SVG renderer** is resvg (Rust; no text, fonts, raster images or
    svgz, every image resolver answering nothing) compiled to WebAssembly
    with no imports at all, run inside xbind by wazero: memory-safe and
    sandboxed. 64 MiB per render, 2 s (the context closes the module), two
    renders at once, a fresh instance per render (nothing crosses between
    tiles), the module answering pixels whose length xbind checks before it
    encodes. A Go check refuses what safety needs before the module sees
    the file. The module is committed (`internal/tileicon/xbin-icon.wasm.gz`,
    410 KB, the same for every architecture) with its hash; `make
    icon-check` and `make release` rebuild it from the pinned image and
    must reproduce it, so a plain build needs neither docker nor Rust.
  - **A PNG** has its chunks walked and its header held to the rules
    before Go's decoder sees it; nothing after its end chunk is read.
  - **Who may read it**: whoever the `/components` listing shows the tile
    to (`listable`, the one rule for both); anyone else gets the answer of
    a tile that does not exist, before any file is opened.
  - **No walk, nothing at boot**: found when asked for (two names in a
    tile the registry knows), kept in memory (256 icons, 32 MiB; nothing on
    disk), a tile's state under its code root and save generation — and a
    save elsewhere in the tile costs a stat of the icon, not a read.
  - `/components` rows gain `iconImage` (the tag; `icon` was taken by the
    manifest's glyph name, D194), `/tile-status` gains `icon`, `bx icon
    <tile>` says what xbind makes of an icon and writes the PNG, so the
    agent that drew it can look.
  - `ground=day|night` is in the route, the tag's cache key and the ETag,
    and is the identity today: room for a design that swaps a colour per
    theme (the chosen one, D369, swaps nothing).
  - Rejected: native resvg through `internal/confine` (a sandbox launch per
    render, and none where isolation is off); a pure-Go rasteriser in
    process (a hang cannot be cut off); a pool of module instances (state
    could cross tiles); the module returning PNG bytes; a disk cache
    (ceph); a render per size (one at 512, the rest area-averaged).
  - Known: one tile whose author keeps rewriting a slow SVG can hold both
    render slots (2 s each), delaying other tiles' first draw; drawn icons
    are unaffected. The compiled module stays resident (about 25 MB) after
    first use.

- **D364 — "Show Pretty": one viewer that lays a prompt, a tool description or raw JSON out for reading** (2026-12-18).
  The owner's request (verbatim): "All places that show prompts/tool
  descriptions etc - add a button on those code blocks 'Show Pretty' that
  opens a popup with a json formatted such that eg strings are printed
  rendered markdown blocks which are actually human readable". The full
  entry — the viewer's contract (`/vendor/chat/pretty.js`, chat kit
  revision 9), the layout rules and size thresholds, where the button is
  and where it is not, what was rejected — is in
  [show-pretty.md](show-pretty.md).
  - Untrusted text reaches the page as text; markdown only through the
    hardened renderer (D224), its one `innerHTML`.
  - Found on the way and fixed in that renderer: a link whose scheme hid a
    tab or a newline (`<java⇥script:…>`) was live, because a browser drops
    those inside a URL. The address is now judged as the browser reads it,
    and a link is live only with no scheme or on http, https or mailto (a
    list of what is allowed: any other scheme hands the click to a program
    on the person's machine). The coordinator's tightening; the owner has
    not confirmed that `tel:` and other schemes are no longer links.

- **D366 — The prompt cache, call by call, in Diagnose context; a token axis that zooms; "Ask why" shows its element** (2026-12-18).
  The owner's request (verbatim): "Diagnose context tool - Show Cached
  part of the conversation, show new input&cache miss, add vertical
  stretch/zoom controls (incl shift+scroll etc.); […] In Why explainer -
  1. Show the contents of the element that the why is on". The full entry
  — the terms (cached, new input, could have been cached, a break, a miss
  and its likely cause), the thresholds and their reasons, how each is
  drawn across a column's whole width, the wheel and key map, what was
  rejected — is in [agent-trace.md](agent-trace.md) (trace kit revision
  4). The thresholds and "a miss after a long gap is information, not a
  warning" are the builder's defaults; the owner has not confirmed them.

- **D367 — The checks are fast enough to run: sharded, filtered, and waiting for the thing itself** (2026-12-18).
  The owner asked where the development, pre-release and release time goes
  and to shorten every loop "without sacrificing useful coverage or
  correctness". What was built from the analysis:
  - `make check` 93 s → about 31 s: its two long end-to-end tests
    (`internal/boot`) wait for a settle signal read from the daemon — a
    barrier through the watcher's own event queue (`watch.Watcher.Sync`),
    then "nothing in progress and no counter moved" in the watcher, the hold
    tracker and the runner — instead of fixed sleeps, and their cases run
    side by side. A negative after it is still a proof (mutations of the
    product fail the tests; with the signal switched off two cases pass
    vacuously). The hooks are test-only: xbind uses none of them.
  - `make test PKGS=… [RUN=…] [TESTFLAGS=…]` runs some packages exactly as
    the whole check would (tags, shards, the timing store). `make check`
    refuses the variables: it stays the definition of done.
  - `hack/tile-check.sh` runs a tile backend's tests as shards of ONE test
    binary (`hack/check tiletest`): 393 s → about 21 s here. Every test
    runs exactly once; a shard that dies names what it had not finished; no
    result caching (a stamp would miss the files and environment a test
    reads). The shard count follows the CPUs it may use.
  - The fake iOS end-to-end cases of `ci-local-check` no longer sleep
    through a simulator warm-up (a `sleep` that only logs, its values
    asserted from the log): 417 s → 73 s; CI's critical path.
  - A release builds both architectures at once, packs each as it is built,
    keeps a build cache that outlives the builder, and uploads to a draft
    it publishes after the manifest (`deploy/publish-release.sh`;
    `--build-only` rehearses).
  - The pre-push set is in the repo as `make prepush`: declared once, run
    as a graph by what each step needs.
  - Rejected: shorter sleeps, longer timeouts, retries; `t.Parallel` in the
    agent backend (56 `t.Setenv`, 65 package-variable overrides); moving
    budget tests off the pre-push set; a filter on `make check` itself;
    exporting the image's filesystem directly (it loses hardlinks).

- **D369 — Tile icons: section plates whose colour says the tile's subject** (2026-12-18).
  The owner asked for a design system for tile icons ("clean, brutalist
  newspaper", "easy to distinguish with clear shapes", colours with roles,
  rules and meanings), compared four candidates and chose "A, Section
  plates"; then redirected what the colours mean: "new system makes a lot
  of sense, keep categories, 7 plates are ideal, automations!=infrastructure",
  chose "Dark = Automation", and added: "Special case for cobalt tiles
  which are primarly human-interactive - admin, manager but not eg Backups
  - make their inside yellow/gold instead of white."
  - **The icon**: a full square plate of one colour, edge to edge, with one
    heavy pictogram knocked out in one tone; exactly two colours; a 32-unit
    grid of even coordinates, the pictogram inside 4..28; no letters, no
    second colour, no status mark.
  - **The plate says what the tile is about**, by seven questions asked in
    order, the first yes deciding: dark graphite `#44475A` Automation (a
    tile whose main job is to act on its own, whatever its subject — asked
    first, so it wins); green Money (its main object); magenta AI and code;
    cyan People; yellow Operations; cobalt Workspace (the workspace itself
    and what it stands on: what the workspace stands on wins over
    Automation); violet Knowledge and work, and the default. A connector, a
    store or a dashboard takes its subject's plate.
  - **Cobalt has two tones**: gold `#FFD000` for a workspace tile a person
    mainly works in, white for what runs underneath. Gold is allowed on
    cobalt only.
  - **A tile with no icon** shows what xbind draws from its title: a
    concrete-grey plate `#666A7E` with one white block capital — it claims
    no subject and reads as missing. Every listable tile has a picture:
    `/components` rows always carry `iconImage`, `iconOwn` for the tile's
    own file.
  - **The profile is data** (`internal/tileicon`: plates, tones, meanings,
    questions, the geometry rules), the one home of the meanings; the guide
    (`docs/tile-icons.md`) and the sub-agent's brief
    (`docs/tile-icon-brief.md`) are generated from it. Safety refuses an
    icon (D368); the design profile advises and never refuses — someone's
    own logo still shows — and `bx icon` exits 3 on design findings so the
    agent that drew an icon can loop until it is clean.
  - **Every tile gets one**: every shipped tile, template and example has
    an `icon.svg`; the starter template has none, on purpose, and a test
    keeps it so. Every place a coding agent learns to build a tile says the
    same paragraph: a tile is not finished without an icon; the building
    agent gives the job to a sub-agent of its own with the brief, then
    checks with `bx icon` and looks at the picture. A session that starts on
    a tile without an icon of its own is told so (the door).
  - **On screen** (`/vendor/bx-tile-icon.js`): wherever a tile's name is a
    row's or a title's subject, its plate stands left of it, never tinted,
    rounded or clipped; dimming is by opacity only.
  - The workspace's own chrome keeps its colours (terminals green,
    administration and elevated modes yellow): a different layer; the
    owner was asked and did not change it.
  - Rejected: colour by kind of tile (the first reading: six plates —
    workspace's own, machines, agents, access, infrastructure, people's
    work); ink with one spot colour (needs a colour swap per theme); a
    typographic system (read, not recognised); overprint blocks (white
    tiles are loud on Concrete Night); the dark plate as infrastructure
    with automations following their subject; a lighter second plate or a
    rule mark to split people's own apps; refusing an icon on design
    findings.

- **D371 — An agent session's whole log is kept on disk as it goes; the Agent tab scrolls back to the first message** (2026-12-18).
  The owner: "Tile agent - not possible to scroll up, at least with xbin
  agent, more than 1-2 screens, we had and should have dynamic loaded
  scroll-up (not jumpy) for agent transcripts from storage, now half/one
  screen up I just see '… earlier events dropped (log limit)'". A session's
  log was a ring of 5,000 events in memory, and a streaming model produces
  an event per chunk: two to four minutes of streaming.
  - **Decided.** The log is written beside the session's history entry as
    it goes (`<id>.events/`: segments of about 1 MiB, each starting with the
    page state before it; 64 MiB a session, the oldest segments going
    first), by a writer of its own that never blocks the agent's stream. A
    page older than the ring comes from it through the page read clients
    already use. It is the history entry, kept early, under exactly the
    history's rules: where it lives, who reads it (the person; never an
    admin through their pass into the session, who gets the ring), and
    deletion with the entry. The ring is bounded by bytes (up to 40,000
    events).
  - **Tightened with it**: someone viewing as a person reads neither the
    history entry nor the kept log of a session whose home was kept
    encrypted for that person — live, view-as was already refused such a
    session, but its history was readable.
  - The Agent tab's "Diagnose" stands at the end of its status row, for
    every tile agent.
  - Not decided here, and said to the owner: history and the kept log are
    plain files in xbind's data directory (unsealed, as before); the 64 MiB
    cap; a "keep no history" switch.
  - Rejected: a bigger ring alone; coalescing deltas harder (a worse live
    display, and no byte-for-byte storage); reading the coding agents' own
    stores (sandbox-written data, D78); a separate tree (every deletion
    path would need a hook).

- **D372 — Several waiting requests are one approval; an "always" answers what it covers** (2026-12-18).
  The owner: "tile agent - when multiple actions for a tile are proposed -
  1. approvals aren't grouped, so 10 calls are 10 separate approvals, 2.
  when I Always-allow for some action or always-allow a tile the other
  pending approvals that this always-approve would cover should get
  automatically approved".
  - **In xbind**: when a person's "always allow" records a session rule,
    every request of that session still waiting that the rule covers — by
    the same matching a later request gets, never a wider one — is answered
    by it, oldest first, logged as answered by the rule
    (`permission.resolved` `by: "auto"` with `rule`). One lock holds the
    answer, the rule and the sweep; filing holds it too. Never a plan
    approval or a mode switch, never with an option that raises the mode.
  - **In the Agent tab and the dock**: two or more waiting requests that a
    plain "allow once" can answer are one approval (`/vendor/chat/permgroup.js`,
    chat kit revision 10): every line ticked except one the agent marks as
    refuse-by-default; Allow answers exactly the lines ticked and armed when
    it is clicked; it waits 600 ms again whenever what it stands for
    changes, so a request that arrives late is never taken by a click
    already on its way; Deny answers only what was seen; one "Always allow"
    per rule two or more lines share.
  - xbin Agent asks a step's calls together (it asked one at a time, so
    nothing ever waited beside another).
  - The workspace agent's own requests (the dock's approval sheet, its
    "this call" and "this tile" standing choices) get the same two things.
  - Rejected: a sweep inside `Resolve` (embedders reply one resolution); a
    batch route; late arrivals unticked (against "preselected");
    docking the group in the tab's foot.
- **D373 — A part that keeps breaking the prompt cache is a finding** (2026-12-18).
  After the first real conversation looked at in Diagnose context: the
  workspace agent's coordination section, rewritten before every call,
  cost 31k of 85k input tokens and no detector said so. The full entry —
  the detector `cache-break-repeat`, its thresholds, why `cache-collapse`
  could not see it, what was rejected — is in
  [agent-trace.md](agent-trace.md). What it found is fixed by D376.
- **D374 — An "always" grants what was shown, never more** (2026-12-18).
  From the real-model run of the grouped approvals (D372): xbin Agent's
  "Always allow" recorded its rule by the tool's kind, so allowing one
  command "always" allowed every later command.
  - A rule is a request's kind AND title (`sdk/acp` `RuleFor`): a command
    is allowed only as it was written; a different one asks again.
  - A request may declare the wider rule "every one of this kind"
    (`_meta.permission.rule: "kind"`), honoured for `RuleWideKinds` only —
    edit, delete and move: changes to the session's files, which a person
    reviews as a diff. The surface words it from the rule ("every edit"),
    so no title is shown for a rule wider than that title. Never a command,
    a fetch, another kind or a mode switch, whatever a request declares.
  - A command shown clipped or on several lines offers no "always": what
    would be granted could not be read whole.
  - A session kept from before asks again for commands (its old kind-wide
    rules are not carried over).
  - The coordinator's rule; the owner was asked which width he wants for
    edits and has not answered — the default above is the narrow one that
    still lets "always" answer the edits waiting beside it.
  - Rejected: prefix or pattern rules for commands (what a pattern covers
    cannot be shown as words a person can check); keeping kind-wide rules
    and warning.
- **D375 — A tool call a model writes as text is not its answer** (2026-12-18).
  Two real runs (2026-12-15, 2026-12-18): DeepSeek V4.1 Flash, through an
  OpenAI-compatible upstream, wrote its `plan_propose` call as its own
  tool-call markup inside its text, malformed; the turn ended with raw
  markup as the reply and no plan.
  - A reply with no tool call whose text holds a call written out — one of
    the listed markup families (`leaked_call.go`, the one place they are
    listed, each with where it was seen), outside code, naming a tool this
    request offered — is kept out of what the person sees, noted in the
    transcript, metered and counted against the step cap, and the model is
    told once, on the next call only, to make the call itself. A second
    leak in the step ends the turn in words a person can act on. The text
    stays in Diagnose context as the call's response.
  - It is never parsed and run: both leaks seen were malformed, and running
    half-understood arguments is how a wrong plan gets proposed.
  - Strict by design, so prose about a tool call is not taken for one:
    outside fenced and inline code, a tool of this request; the JSON-fenced
    form counts only as the whole reply.
  - Rejected: repairing the markup; a provider-side parser setting (not
    ours to set on every upstream); a silent retry (a person debugging a
    slow turn must see why it took two calls).
- **D376 — The workspace agent's per-call block ends the request; the rest of its prompt is read from the cache** (2026-12-18).
  The owner, on D373's finding: "Move the coordination block in this
  release as well, seems like a big win even for speed".
  - The block that changes before every call (This session, Notebook — who
    waits, what was approved, what the notes hold) no longer sits inside
    the system prompt, 4.8k tokens in, where every rewrite made the
    provider read everything after it again. It is appended to the request's
    last message, fenced as xbind's own (`live_prompt.go`: its tag, the rule
    that says what it is, text from anywhere else that imitates or closes
    the tag neutralised). The system prompt and the tools are then the same
    bytes call after call (`prompt_cache_test.go` holds two calls of a turn
    to ≥ 95 % of their prefix shared).
  - Measured on the real model: a turn's second call read 20,096 of 20,836
    input tokens from the cache — 740 new, against about 16,000 before.
  - The standing rules — what untrusted text is, what a tile's output may
    not do — stay in the system prompt: only facts that change ride at the
    end.
  - The block is never stored: a conversation's history is the same with
    and without it, and the call after reads everything before it from the
    cache. Unchanged-prefix share between two calls of a turn: 22.7 % with
    the block inside the system prompt, 96.3 % with it last.
- **D377 — The pre-push set is a table scheduled by what each step needs** (2026-12-18).
  The cycle-time analysis' item 2: the full set before a push took about
  56 minutes run one after another on a machine with 192 threads.
  - `hack/prepush.sh` (`make prepush`): every step once, in a table, with
    its needs — `quiet` (asserts a time budget: never two at once, and only
    steps marked safe beside it), `pair` (its own two cores, siblings idle,
    everything else pinned to the rest), `heavy` (sizes itself to every
    CPU: one at a time), `build` (docker and Swift builds, which escape
    CPU pinning) — and a scheduler that runs what may run together.
    13–15 minutes measured; the budget steps keep their margins (worst
    integration latency budget: 63 % of its limit alone, 64–65 % in the
    graph).
  - Measured runs set the exclusions, not a model: starting everything at
    once made timed tests fail (four Go runners stacked), so `heavy` and
    `build` exist.
  - A step is dropped only with proof that another step runs the same
    thing (the four dropped ones are named in
    [maintenance.md](../docs/maintenance.md) §Before a push).
  - A failure seen only in the graph is a bug to root-cause — in the test
    or the product — never a reason to rerun or to take the step out.
  - Rejected: all steps at t=0; a CPU-weight model; editing the build
    scripts' docker network (the iroh helper's cache key); a drawn
    schedule that rots when a step's time changes.
- **D378 — A standing approval allows what it covers that waits, and takes it back with itself; the workspace agent's calls are one approval** (2026-12-19).
  D372's two things for the workspace agent's own requests (the owner:
  "10 calls are 10 separate approvals"; "the other pending approvals that
  this always-approve would cover should get automatically approved"), and
  what the coordinator's review of the gate added.
  - **The sweep.** A decision that records a standing approval ("this exact
    action", "this tool", "every change to this tile"; for an hour or until
    taken back) allows, in the same step and under the same person lock,
    every waiting request of the same agent that the approval covers — by
    the gate's own function (`Approval.covers`), never a wider one. Narrower
    where a sheet asks more than a plain Allow: only tile calls and MCP tool
    calls (a tool only under its own approval with the definition it was
    asked with, never from a conversation whose every outside call is
    asked), never a body nobody can read, never another agent's. Each is an
    ordinary once-ticket with `under: "approval:<id>"`; the answer lists
    them (`swept`); a request filed later that an approval covers is filed
    allowed. Verified against `apiDelegateRequestNew`: a request of kind
    call on a tile is a tile API call and nothing else.
  - **A conversation that read the web.** Its requests are decided where
    their banner shows: swept only by a decision made on such a request,
    never filed allowed. In return they join the group (below) under that
    banner — left out, a research-then-update conversation kept its ten
    sheets.
  - **Taking it back.** Dropping an approval voids the unused tickets it
    allowed (`200 {voided}`, a log row each); a ticket never outlives an
    hour approval; the same approval given again keeps its id; and whatever
    the store could write, a ticket is honoured at redeem only while its
    approval stands (`RedeemCall` reads it under the lock) — the revoke
    drops the approval first, and a failed write must not leave fifteen
    minutes of tickets.
  - **The group.** In the dock's foot and on `/xbin/agent`, two or more
    waiting tile calls are one approval (`agent-group-words.js` over the
    chat kit's `permgroup.js`): every line ticked but a warned one; a body
    longer than a line held, unticked, until its line is opened and all of
    it is on screen; Allow answers exactly the ticked and armed lines, each
    the sheet's own once; the standing choices are the sheet's, the wider
    one through its second step, which says how many others it allows; a
    choice that covers a web-read line is sent through one that was read.
    Starts, messages, new tiles, web pages, MCP calls, ends of sessions and
    binary bodies keep their own sheet.
  - Rejected: a sweep across agents; a sweep from an approval added in
    Preferences (no agent's request made it); a group Allow that counts a
    held body as seen; sweeping a web-read request from a plain decision;
    trusting the revoke's own write to end its tickets.
- **D379 — The workspace agent's session files: text it writes once and uses by name** (2026-12-19; reworked 2026-12-20, before any release).
  The owner: "Workspace agent - let it write plans in some eg session
  file? (workspace agent sess files should have some auto-cleanup and
  strong cleanup-after-use), so that the agent can dry run huge plans then
  quickly iterate, re-dry-run and then run for real without rewriting
  constantly" — after a real model, before proposing for real a plan it had
  dry-run: "I need paste the whole JSON again. Sigh huge." Built first as
  plan drafts with an edit tool of their own; then, seeing that: "Plan
  drafts - general session files make more sense, less new tools and more
  general". So the storage and the tools are general — one mechanism for
  any large thing the agent writes once and uses or changes by reference.
  - **What.** Text files of ONE conversation, named by the agent
    (`plan.json`, `brief-crm.md`; `[a-z0-9][a-z0-9._-]{0,63}`), rows in the
    agent backend's own database (`ws_files`, `ws_files.go`) — nothing on
    disk, nothing walks the workspace. At most 256 KiB a file, 16 files and
    1 MiB a conversation; a new file past that replaces the files not held
    that were unused longest, said by name (when only held files would make
    room, nothing is written, in words); an edit never deletes another
    file to fit.
  - **Three tools, shaped like the notebook's** (`ws_tools_files.go`):
    `file_write {name, text}` makes or replaces; `file_edit {name, old,
    new, all?}` replaces an exact piece (`old` exactly once unless `all`;
    the template's own exact-edit matcher, `applyEdit`), and for a `.json`
    file says whether it is still valid JSON and, if not, the line, column
    and why — it doesn't refuse: the model mends it; `file_read {name?}` a
    file's text (paged past 32 KiB), or with no name the conversation's
    files with size, last use and the request each is held for. The names
    are the template's own file tools' (`files.go`), whose toolset the
    workspace class doesn't have: a profile may take a core tool's name
    when it answers at once, changes nothing outside its conversation and
    its class lacks that toolset (`coordShadows`, coord_tools.go) — a
    workspace conversation runs these, every other conversation the
    template's. They are not side effects (as the template's aren't): no
    approval. `plan_draft` is gone.
  - **Used by reference, the content never sent again.** `plan_propose
    {from}`: the file holds `{title, changes}` as JSON and nothing else
    (another key, or text that isn't a plan, is refused in words with
    where it breaks); title and changes are then not given; `dry_run` and
    `replaces` as before. `tile_call {body_from}`: the body is the file's
    text exactly (not JSON: refused, with where); everything else of
    `tile_call` is unchanged, and the approval shows xbind's reading of the
    exact body, as always. Next to take a `…_from`, each one small change
    (the same `wsFileUse`, a wrapper and its sentence): a brief's text
    (`tile_agent_brief`'s fields, an `agent.start` line's `goal`/`known`),
    `mcp_call`'s arguments, `admin_propose`'s changes — not built until a
    real conversation needs one.
  - **Kept without being asked.** An inline `plan_propose` whose arguments
    parse as a title and 1–20 changes is saved as `plan-<n>.json` (n never
    given twice in a conversation; a name the model gave a file of its own
    is skipped): a dry run, a call this backend refuses, one xbind's
    description says it can't apply, one that was proposed. The answer ends
    with ONE short sentence naming it and how to reuse it (`Kept as
    plan-1.json: plan_propose {from: "plan-1.json"} proposes exactly this;
    file_edit changes a part.`; after a refusal it says to mend it; a
    proposal says `It is request 1; plan-1.json is kept while it waits: to
    change it, file_edit, then plan_propose {from: "plan-1.json", replaces:
    1}.`). The file is written as indented JSON in a stable layout — the
    title, then one change after another, each key of its args on a line of
    its own, keys in order, each value compact, no HTML escapes — so an
    exact piece is easy to pick out and to get right. An inline `tile_call`
    body is NOT kept: bodies are usually small, and a body worth keeping is
    one the model writes as a file on purpose. The prompt's standing part
    gains nothing: the tools' descriptions, the parameters and the answers
    carry it.
  - **The model knows what it has.** The per-call block (D376: the part of
    the prompt that ends each request) lists the conversation's files in
    one line — `Your session files (file_read reads one): brief.md 8 B,
    unused 2 h; plan-1.json 196 B, held for request 1.` — at most six named
    and the rest counted, nothing when there are none (107 bytes for two
    files; at most about 560 with sixteen of the longest names); a file past
    its day isn't listed. Listing is not a use. The cached system prompt
    and the tools don't change with it.
  - **Clean-up, automatic and strong after use.** A file a request was made
    from — a proposed plan, a tile call that asks — is HELD for that
    request: kept while it waits (`wsWaitStates`, the one definition), so
    changing a waiting plan is `file_edit`, then `plan_propose {from,
    replaces}`; deleted the moment the request is decided, withdrawn,
    expired or replaced from another file (`wsSettled`). Using a held file
    for a new request without `replaces: <its request>` is refused in words
    (the same plan, or call, filed twice). A file not held and not used for
    24 h goes; a conversation's files go with it. The sweep is SQL, on each
    file read and write, each reconcile pass and at start; its clock is one
    the tests drive. The hold is order-independent with the settle: the
    bind writes the row whole (an upsert of the text the call used, held
    for the new request), so a settle of the replaced request landing just
    before it deletes nothing that stays deleted; a request decided before
    its bind takes the file with it; a file whose request was settled
    between the call's read and its end, with nothing filed, is kept again,
    not held, in one sentence — each order forced by a test seam.
  - **What it doesn't change.** What a person reviews is xbind's
    description of what was actually proposed or asked: a file is never
    shown to anyone as the plan, its names are resolved again on every use,
    and nothing is proposed, asked or applied by writing or editing one. A
    halted agent proposes and asks nothing and may still write, edit and
    dry-run. Every query is scoped by the run and its owner. Keeping a file
    never makes a proposal fail (an error is logged once and the call goes
    on). A file holds only what this conversation's own tool calls hold in
    its transcript (`file_write`'s and `file_edit`'s arguments, an inline
    `plan_propose`'s); it is read only by this conversation's tools, and
    what they answer goes back into that transcript, to that conversation's
    model — which moves to another model only as the whole conversation
    does, under the orgs' rules that hold its transcript. So it adds no flow
    of data to another session or model, and needs no org stamp: a notebook
    page has them because other sessions read it (D231); research
    subagents, other conversations and the person's views read no session
    file. (A development build's `ws_drafts` table, this decision's first
    form, is left in place, unused: never released, never migrated.)
  - Rejected: plan-specific drafts with a line-op tool (`plan_draft {draft,
    ops}`: set, args, why, kind, drop, add/after, title — built first,
    2026-12-19: one tool per kind of large argument, and each the model
    must learn; the owner chose one general mechanism); refusing to edit
    JSON as text (the edit a model can get wrong — answered instead by
    saying, on every edit of a `.json` file, whether it still parses and
    where it breaks, and by the stable layout); keeping a body sent inline
    (bodies are small; a call that is changed is the rare case); a "repeat
    the last dry run" handle only (no way to change a part — and changing
    a part is the iteration); keeping files on disk beside the conversation
    (a walk, a second store to secure); showing the person the file (they
    review xbind's description, never the agent's own copy); other names
    for the tools (the owner's `file_*`, which a model already knows the
    shape of; the template's tools of those names stay its own).
- **D380 — A coding agent and a model the workspace agent names are preselected on the start's approval** (2026-12-19; the coding agent 2026-12-20).
  The owner: "when tile agent proposes a model, eg Sonnet, xbin proposal
  still defaults to opus, in the list it just says that agent suggested
  sonnet, but that's a manual change for me, plans should use whichever
  model is suggested by the workspace agent by default if a suggestion is
  made"; and the next day, of the coding agent: "if (optional normally
  agent should select 'default/null') an agent suggests an agent the
  suggested agent should be used". D250 ranked the agent's suggestion
  below the person's remembered and preferred choices for every field;
  this reverses that order for the MODEL and the CODING AGENT. The mode
  keeps D250's order.
  - **The model's order** (`startPick`): the person's pick on the approval
    > the model the start names, where it can be picked for the coding
    agent that ends up selected — named with it or with none, and IN its
    list where xbind knows the list (the connector's, `modelsKnown`),
    anything where it doesn't, as before — > this tile's remembered model
    > the person's preference > the default. `from.model` says `agent`; a
    suggestion that is the person's own model too says theirs. Their own
    model stays in the list, its `from` theirs — now also on a connector's
    model — one pick away.
  - **The coding agent's order** (`startPick`, 2026-12-20): the person's
    pick on the approval > the coding agent the start names (it exists and
    may run on the tile: a start naming one that may not is refused when
    filed, as before) > this tile's remembered one > the person's
    preference > the default. `from.harness` says `agent`; one that is the
    person's own choice too (the tile's, their preference) says theirs, one
    that is only the workspace's default says `agent`. Their own coding
    agent stays in the list labelled theirs: each harness of `choices`
    gains `from` (`tile` | `preference` | `agent`), which the sheet says
    beside each one not selected — "Claude Code (your preference)" — as the
    model list does (web `startView`, XbinCore `StartWords`).
  - **The agent names none, normally.** Its tools say `harness` (and
    `model`, `mode`) is normally left out: xbin then uses the person's own
    choice; one it passes is what the approval preselects. tile_agent_start's
    texts 89 bytes fewer than before (its description 1,086 of its 1,100),
    plan_propose's 7 fewer. Its prediction ("It would run on …") reads
    xbind's dry run of the start, whose answer gains `chosen` — what the
    approval would preselect, with `modeHeld` — so it names the coding
    agent "as you named it: the approval preselects it" and a held mode;
    the brief's card reads the waiting request's preview when the start
    named a coding agent or a model, and an edit of the brief keeps the
    coding agent named, as it kept the model.
  - **The mode: a suggested coding agent never asks less than the
    person's own chain.** The mode's chain is unchanged — the person's pick
    > this tile's remembered mode (of that coding agent) > their preference
    for that coding agent > the suggested mode (named with it or with no
    coding agent; never a bypass one) > its work mode (`modeFor`). The rule
    added: let OWN be the person's own chain — the coding agent the start
    would get had the agent named nothing (tile's, preference, default)
    in the mode the chain gives it with no suggestion. Where the
    suggested coding agent differs from OWN's and OWN's mode asks
    (`Provider.Asks`: its ask or plan mode) while the mode the chain gives
    the suggested one does not (whatever step it came from — its work mode,
    the suggested mode, even the person's own preference for it), the
    suggested one's `Provider.AskingMode` is preselected instead
    (`from.mode: "held"`); a coding agent with none (Codex, OpenCode) keeps
    its mode. Either way xbind's line says it, `modeHeld` ("Your own choice
    asks before acting, so Gemini CLI opens in Ask before acting, not Auto
    edit, which acts without asking." / "Your own choice asks before acting;
    Codex has no mode that does, so it opens in Approve for me, which acts
    without asking."), beside the mode on the sheet, among a plan line's
    effects, in the dry run's `chosen`, and keeping the start off the
    one-click row. "Asks less" is Asks's yes/no: a person whose own chain
    doesn't ask (their coding agent in its work mode: the ordinary case)
    sees no change. The person's own pick on the sheet wins, a bypass mode
    is never preselected (D251). Each harness of `choices` gains `mode`,
    `modeFrom` beside `model`, `modelFrom`: switching back to their own
    coding agent selects their own mode for it, not its work mode (an
    older xbind's sheet resets to `defaultMode`).
  - **Start without asking runs only on the person's own chain.**
    `unaskedStart` now compares what a start names with the chain without
    the agent's step: a coding agent other than its result, a model other
    than its model, or any mode, is 403 `needs-approval` — filed, its sheet
    preselects the suggestion — and the dry run says `needsApproval: true`.
    Before (D250, kept by D380's first part), the person's choice won only
    where they had one: a coding agent named where their chain fell to the
    workspace's default started unasked on it, and a model named where they
    had none of their own (`from.model: "default"`) started unasked too —
    the model case is what D380's first part let through; both ask now
    (`TestUnaskedStartTakesNoSuggestion`). `startPick(p, tile,
    startSuggestion{}, nil)` without a suggestion stays where it is the
    person's own chain by design: `unaskedStart` and start-defaults'
    `chosen` (what the agent reads of its person's choice).
  - **Sign-in.** Unchanged and pick-based: the sheet draws the sign-in row
    for the coding agent picked (`picked`, `sessionRows`), so a preselected
    suggestion the person is not signed in to says "Needs your … sign-in"
    and the signed-out line above the buttons, and Start is the secondary
    "Start signed out"; a row of Waiting for you offers no one-click Start
    for it unless a saved sign-in's tick is all it asks (D266/D267) — the
    rule for a coding agent picked by hand, the same.
  - **Remember.** A coding agent preselected from the suggestion, left as
    it came, is never kept — not as the tile's choice, not as the person's
    preference — and neither is a model or mode the person changed on it,
    which are kept only with their coding agent (`ownFields` returns
    nothing; the sheet doesn't offer Remember there). Their own coding agent
    picked back, or another picked by hand, is theirs to keep, with what
    they changed.
  - **Not taken, and said.** A suggestion outside a known list, or named
    with another coding agent than the one selected — since the coding
    agent named leads, only on a sheet the person switched to another —
    leaves today's result;
    the preview carries xbind's line (`modelNotTaken`: "Your agent
    suggested sonnet, which isn't offered for Codex here." / "… with Claude
    Code, not Codex."), drawn beside the model on the web and in the app,
    among a plan line's effects, and keeping a start off the one-click row
    (the sheet's to show).
  - **One path.** A single start and a plan's `agent.start` line resolve by
    the same `startPick`; the agent template now passes a plan line's
    `model` on (it dropped it before, so no plan ever named one).
  - **What stays.** The mode keeps D250's order (the person's choices
    first); a suggested bypass mode is never preselected (D251); the
    person's pick wins over everything; nothing is granted, started or
    remembered by a preselection — "Remember for this tile" keeps only what
    the person changed (D250 review M1), so a suggested model or coding
    agent left as preselected is never kept, ticked or not; nothing new
    starts unasked; the agent still names a coding agent or a model only
    when its person named one (the tools say so).
  - **Switching coding agent on the sheet.** Each harness of `choices`
    carries the model the chain preselects for it and where from (`model`,
    `modelFrom`, as `defaultMode` is its mode): a sheet that switches to the
    coding agent the suggestion was named with (or any, named with none)
    selects the suggested model there, not its default — else it is again a
    manual change. The clients read xbind's value, never the chain; an older
    xbind sends none and its sheet resets to the default. What came with a
    switched-to harness (its `model`, or its default) is not the person's
    to have remembered.
  - **A model is a model id** (the coordinator's review). The model is the
    agent's text, and since this decision the preselected value one click
    sends and the subject of a sentence in xbind's voice. A start's
    `model`/`options.model` must be a `sdk/acp` `ValidConnectorModel` id
    (1–200 of letters, digits and . _ : / @ + ~ = , -: what model ids are
    made of, nothing a configuration format gives a meaning to) —
    checked in `startScopeRefusal`, which the filing, its dry run, the open,
    the ticket's redeem, a resume and a plan's planned-tile line all pass,
    and in `previewStart`; refused with words that never repeat it. A stored
    choice that isn't one (the store takes any text up to its length) is
    never listed, preselected or said. How a start's model reaches each
    coding agent — every one in the registry is an ACP agent, and the model
    is the ACP config option `model`, set with `session/set_config_option`
    after the session is up and the CLI loaded its own configuration (a
    strict start sets nothing but a model or a thinking level; a session the
    connector serves takes only the connector's models, `AllowsOption`):
    - xbin Agent: that option, over ACP; the connector's models reach it as
      `XBIN_LLM_MODEL`/`XBIN_LLM_MODELS` (validated ids).
    - Claude Code (claude-agent-acp): that option; the connector's default
      is rendered into `ANTHROPIC_MODEL` and its kin, from validated ids.
    - Codex (codex-acp): that option; the connector's default model is
      rendered into its `CODEX_CONFIG` override, from a validated id.
    - Gemini CLI (`gemini --acp`): that option only (no connector).
    - OpenCode (`opencode acp`): that option; the connector's models are
      rendered into its inline config as `xbin/<id>`, from validated ids
      (braces there would be `{env:…}`/`{file:…}` substitutions).
    - the scripted agent (tests): that option.
    No coding agent gets a start's chosen model rendered into a
    configuration file or an argument; the check is still at the door,
    since the same text is drawn on the sheet and said in xbind's words.
  - Rejected: preselecting a suggestion a known list lacks (the start
    would fail, or run something else); saying the suggestion's source
    when it equals the person's own model or coding agent (theirs is the
    truer word); remembering a preselected suggestion when Remember is
    ticked (D250 review M1 stands), or a coding agent along with a model or
    mode changed on it (it would make the agent's pick the tile's choice
    from a mode tweak — Remember ticks itself on any change); holding the
    mode only where it came from the suggestion and not from the person's
    own preference for the suggested coding agent (they did not choose that
    coding agent for this start: their own chain is the bar); letting a
    suggestion that only differs from the workspace's default start unasked
    (the default isn't the person's choice either).

- **D381 — What waits is shown from the moment it is filed; it opens when the agent's turn ends** (2026-12-19).
  The owner: "orange 'Waiting for your approval' appears as soon as the
  toolcall runs, but the real plan opens only on turn end; The initial
  approval dialog should show at the toolcall and open should say that it
  will be available on turn end (we are doing turn end because workspace
  agent has the option to withdraw/modify proposal before ending turn)".
  Before (measured, the earlyApproval pass on the tree before this): while
  the turn ran the dock's foot was a strip ("Waiting for your approval in
  this conversation", Review), the card a needs-you marker with "Show it",
  the header counted it, the tray's rows were live, a notification went out
  at once — and the strip's Review and the card's Show it both opened the
  approval LIVE mid-turn (Apply armed 600 ms later); the app's dock was its
  quiet line with a live Review… into its sheet. So a person saw a "needs
  you" mark with nothing behind it, or a live approval the agent could
  still replace.
  - **The rule.** The hold until the turn's end stays (request_withdraw,
    plan_propose's `replaces`). From the moment xbind lists it, the foot
    shows the approval in its initial form — the plan's review, the call's
    sheet, a group (D372/D378) — HELD: everything on it that opens or
    decides (Allow, Deny, Apply, Reject, Open full review, Ask for changes,
    Ask an admin, a danger line's confirmation and red button, the ticks,
    Change…, the grant's choices, a group's Allow N, Deny all, line Deny and
    tick, the standing choices) is disabled in its place, label kept, each
    `aria-describedby` one line (role=status, never aria-hidden): "Available
    when your agent finishes its turn", smaller "Until then your agent can
    still change or withdraw it." — one wording true of every kind (no
    kind's verb). Reading stays: Show all, details, a group line's ▸, its ×
    (decide later), "Or tell your agent what to do instead…" (the composer
    queues a message mid-turn as it always did; D335 unchanged). Held, the
    dock tells the page `expanded: false` — the page keeps its composer and
    its Stop; at the turn's end the SAME element comes alive (no new epoch:
    a person who scrolled the held plan keeps their place), takes the
    composer's place, and each component re-arms on its own `hold` change:
    Allow/Apply answer only ARM_MS after they came alive (the pass records
    alive→armed ≥ 600 ms and a trusted click in the first alive frame sends
    nothing). Focus: a held approval takes none; coming alive with focus in
    the page, it goes to the heading (S4). Withdrawn or replaced mid-turn,
    the foot follows xbind's lists: gone, or the replacing plan held in its
    place — never a live frame (recorded per frame).
  - **Only this turn's filings are held.** The reason is that the agent can
    still change what it JUST filed; the workspace agent gets turns of its
    own all the time (xbin's updates, a tile agent's event), and a hold on
    whatever waits made a plan read for a minute go dead and re-arm under
    the person. So the page says which of the ids its running turn filed —
    `turn` in `xbin:agent-waits`, additive (compose(): a card placed at the
    end of the turn that has no end yet, never an earlier card) — and the
    foot holds exactly those while `busy`. An earlier turn's approval while a
    later turn runs is shown live and expanded as it was — not folded to the
    pre-D381 strip: no fold, no hold, Apply stays armed (earlyApproval checks
    it per frame and applies mid-turn). This turn's filings form a group of
    their own (held); an earlier group takes a new call in, marked new, once
    the turn ended. A replacing plan is this turn's (held); the old goes as
    xbind lists. A page that sends no `turn` holds nothing (pre-D381 for a
    page that doesn't know the rule). While ANY turn runs the page keeps its
    composer (`expanded: false`) and "Or tell your agent what to do
    instead…" is not drawn under the approval — the composer is the way to
    say something; it comes back when the approval takes the composer's
    place. The app's view sends `busy` on its docked request only for its
    running turn's filing (vocab doc), and the dock hides its "Or tell…"
    while held; Needs you's line marks that one row.
  - **Never held again once live** (found by a loaded pre-push run: part E's
    earlier plan, Apply not armed mid-turn). The page sent `busy: true,
    turn: [<the earlier plan>]` for ~2 ms at the later turn's start — its
    "running" event painted before the person's message arrived, so
    compose() still saw the earlier turn as the running one — then `turn:
    []`: held, then alive, re-armed for 600 ms. A request is its turn's
    filing only before it is ever alive, so the dock keeps what it has shown
    alive (`restedNow`: listed at rest, or busy but not in `turn`) and never
    holds it again; the page is untrusted anyway, so the rule lives in the
    chrome. No identical re-read re-arms an approval in the foot: the dock
    reads an item again only when xbind's list row of it changes (a new
    element then, by design), and a group keeps each line's arming across
    new arrays.
  - **The card.** "Waiting for your approval" and its needs-you mark stay;
    while the turn that filed it runs (`busy: true` on the card's data, only
    for that turn's filings) it has no "Show it": it would only point at what the foot already
    shows, and for an id the dock's store hadn't listed yet it opened the
    LIVE sheet.
  - **Trust (item 7).** `busy` is the page's word, and xbind keeps no record
    of the workspace agent's turn (its state's "working" counts tile agents;
    a request knows its conversation, not the turn). So the hold is the
    page's power over its own foot only — where it already decides whether
    and when anything shows (ids, draft) — and it only ever delays: footState
    gives `hold` from `busy` and nothing the page sends enables a control
    (`_may`/`_deny`/`_apply`/`_reject` refuse while held, besides the
    disabled attribute). Everything else is xbind's alone and stays live:
    the header's Waiting for you tray (its rows of those ids say "Your agent
    can still change or withdraw this until it finishes its turn." and keep
    Deny, Review…, Allow and their select boxes; Review all walks them), the
    sheet, the plan dialog. A page that says busy forever delays its own
    foot; the tray is the way out. Rejected: holding the tray's rows on the
    page's word (a broken page would lock the person out of their approvals
    on the web), a time bound on the hold (a heuristic that still delays),
    a server-side "held while its turn runs" (not built; reported).
  - **Left as it is** (the chrome can't know the turn): another
    conversation's items (its tray rows and sheets, live), another device,
    and notifications — pushed when the request is filed, Review…/Allow on a
    push as before. A notification's Allow mid-turn is the one way a person
    decides something the agent may still replace; xbind refuses nothing
    there because it knows no turn. **Changed by D383**: the notification of
    a turn's filing now waits for that turn's end (the backend says so,
    xbind's bound covers it).
  - **The app.** The same rule above its message box: the docked card is
    shown expanded while `busy`, Review… disabled under the same two lines
    (`AgentBridge.holdLine/holdSub`, held equal to `HOLD` by
    hack/agent-foot.test.mjs), alive at the turn's end and answering only
    after `AgentChoices.armSeconds` (AgentArming); Not now and "Or tell your
    agent…" stay. Needs you's rows of the loaded conversation
    (`heldHere`, set by the dock from the view's `busy` and `here`) say
    `holdRow` and stay live, as the web's tray.
  - Found on the way: a `<bx-agent-group>` the foot had let go of still drew
    when a decision it awaited ended (its `rearm()`), and its view moved the
    document's kept state (Allow's key and when it changed) under the group
    on screen, whose Allow then never armed — dockGroup hit it once the
    agent's update turns held the group. A disconnected group now draws
    nothing and re-arms nothing.
  - Compat: `xbin:agent-waits` gains `turn` (an older chrome ignores it).
    An older page with this chrome: no `turn`, nothing held — what waits is
    shown live, the composer kept while its turn runs. This page with an
    older chrome: the strip while a turn runs, its Review as before; the
    card lacks "Show it" only while the turn that filed it runs. An older
    app with this view: its quiet line, now only for the running turn's
    filing (the node is unchanged).
- **D382 — A seal ends a decrypted view that is still in use, after a short grace; a view is never forgotten while it is mounted** (2026-12-19).
  Found by a test that failed once ("device or resource busy" removing a
  test's directory): `resenc.Manager.UnmountAll`, the last step of a vault
  seal, asked for a plain unmount of each view and, when one was refused
  as busy, dropped it from its table all the same and said nothing. The
  seal answered `{"sealed": true}`; the view stayed mounted, decrypted and
  readable, its gocryptfs holding the volume's key, known to nothing until
  xbind exited.
  - **A seal means locked.** A view something still has open — a backup
    or a download reading it, a process inside it — is detached (a lazy
    unmount: no path reaches it any more) and its gocryptfs is ended:
    asked to go, given the 5 s an idle one already gets, then killed
    (`endView`, `endDaemons`). What was reading it gets an error. A seal is
    the person's word that the data is locked now; a reader's convenience
    does not outrank it.
  - **Never silent.** `UnmountAll` returns what it could not end and keeps
    such a view as its own, so the next seal or the stop tries again;
    `SealResources` logs it; `POST /vault-seal` answers it as
    `resourcesError` beside `homesError` (D254), and `bx vault seal` exits
    non-zero on it. `Close` (xbind stopping) logs a view that stays.
  - **What did not change.** The unmounts that already kept a busy view
    and removed nothing — a reset, a removal, a restore, an idle sweep, a
    tile's wipe — wait as before: they are not a lock, and ending a
    reader for them would lose its work for nothing.
  - Rejected: refusing the seal while a view is busy (a lock that a slow
    download can hold off is no lock; and the barrier is sealed first, so
    the answer would be half true); ending the gocryptfs at once (an idle
    one is given the grace to flush; a busy one gets no less); a seal that
    waits for every reader (unbounded).
  - Known cost: a seal with several busy views waits the grace for each
    in turn. Not established: what held the volume in the run that found
    this (nothing in that test opens it; the fix does not depend on it).
- **D383 — The phone's notification of what the agent files mid-turn waits for the turn's end** (2026-12-20).
  The owner, told that after D381 the app still got its push 3 s after a
  request or a plan was filed — "Approval needed" with Deny and Review…
  (Allow once where the person turned it on), "A plan to review" with
  Reject and Review… — so a push could decide something the agent may
  still change or withdraw before its turn ends: "iOS mid turn - should
  wait till end turn". D381 had left notifications as they were (xbind
  knows no turn).
  - **The mark.** xbind still keeps no record of turns; the backend runs
    them. A filing — `POST /delegate/requests`, `/delegate/changesets`,
    `/delegate/plans` (not a dry run) — with `?announce=turn` is listed at
    once exactly as any other (the person's lists, the dock's held
    approval, Needs you, the counts, its inbox row at the usual 3 s) and
    carries `announceBy` (filing + 10 min, persisted on the request or the
    set); its push is held — owed, its row written (delegatepush.go
    `dpushDeliver`). A query, not a body field: xbind reads bodies strictly
    (`DisallowUnknownFields`), so a body field would be a 400 on an older
    xbind — not "ignored" as the request assumed; an unknown query is
    ignored. Ignored without an agent session (the gate refuses a delegate
    act without one anyway); another value is a 400.
  - **The announcement.** `POST /delegate/announce {requests?,
    changesets?}` (1–64 ids): each named id that is the caller's own has
    its mark cleared and its push follows as at filing — the 3 s grace,
    then only if it still waits; every rule of delegatepush.go as before
    (the inbox's cap and quiet hours: the owed push keeps the row's push
    decision; the budget; the actions; the badge counts read at sending).
    Withdrawn, replaced or decided while held: the hold goes with the
    thing (`dpushClear`), nothing is ever pushed — a replacement's survivor
    is announced, the replaced one never.
  - **Who may announce.** Only the agent session that filed it: the same
    holder (as `DELETE /delegate/requests/<id>`'s `agentsOwn`) AND the
    same handle (`Request.Session` / `ChangeSet.Session` ==
    `X-XBin-Agent-Session`; 403 without a handle). Any other id — never
    filed, another person's, agent's, conversation's — is `unknown`, one
    answer for all, nothing done. The class is DelegateAct (counted,
    logged; dry run: its gate verdict is everything, delegateDryWhole), the
    person's own credentials 403 (agent-only caller). It only brings a
    push forward: nothing it does suppresses one that is due, decides,
    withdraws or grants, or changes who may approve.
  - **The bound: 10 minutes** (`delegation.AnnounceBound`). A tool may run
    2 minutes (the engine's default tool timeout), a research sub-agent
    several, and a turn up to 96 steps: a turn that keeps working after it
    filed is announced at its end well inside 10 minutes in practice;
    and a backend that stopped without a word — crashed, or the turn
    never ends — keeps an approval from the phone for at most 10 minutes,
    which is the cost of today's mid-turn decision avoided. xbind also
    announces at once when the person's agent may not act (`decideRefusal`
    on a `state` event: paused, held, switched off) — its turn is over and
    the gate refuses it the announcement. The bound is a timer in memory
    plus the persisted `announceBy`: after an xbind restart the first read
    of a held one (the person's list, the agent's poll of the request)
    re-arms it, or announces it when the time passed — no walk at boot.
    Tests drive the clock (`delegatePushes.clock`/`afterFn`).
  - **The backend.** A filing made by a tool call of a running turn
    (`toolCallOf(ctx) != ""`) carries the mark (`wsFilingPath`, in
    `wsHTTP.Ask` — every request kind — and `propose` — plans and admin
    changes). Its row is marked (`ws_requests.announce`) only when xbind's
    answer carries `announceBy`, so an older xbind leaves nothing to
    announce. Every turn end announces the run's marked rows in one call,
    the ids read inside the transaction that ends it (a filing of the turn
    that starts next is that turn's): `turnEndHooks` (answered, finished,
    an error, the cap, a cancel, an interrupt — a halt cancels the run —, a
    coding agent's end) and `runStatusHooks` on `waiting_input` (parked on
    its person: the page shows the approval live then, D381's `busy`). A
    row is unmarked once xbind answered (or refused the call for good: a
    4xx but 429); one that didn't reach xbind goes at the run's next turn
    end, or from the next backend at its start (`wsAnnounceLeft`, for runs
    at rest). A handoff does not end a turn — the successor carries it on
    (the run stays running, recover pokes it) and its end announces from
    the same rows; a backend that never comes back is the bound's.
  - **Filing paths without a turn — no mark, notified at filing as
    before**: the brief card's Start (ws_routes.go), a brief its person
    edited, asked again (replacing; ws_routes.go), a start confirmed on its
    card that xbind wants approved after all (`wsRefile`), a person's Try
    again (`…/retry`: no new filing), an undo set and an admin's copy of an
    ask (the person's own acts, xbind's filings), what a standing approval
    allows at filing (approved: nothing pushed). xbind's waiting plan lines
    file nothing new.
  - **Compat.** An older backend: no mark, pushed at filing. A newer
    backend, older xbind: the query unread, pushed at filing, no
    `announceBy` — nothing marked, no announcement sent (the route would be
    the gate's "no such route" there). A request written before this has
    no `announceBy`: as before. Never a thing listed that can never be
    pushed.
  - **The app.** Nothing to build: a push for something decided or
    withdrawn meanwhile is simply not sent; Needs you, the dock and the
    counts read xbind's lists (and the inbox row, which keeps its time),
    so they are right from filing on; the extension's badge offset
    (`inboxAdjust`) is not thrown off because the row is there at once and
    the owed push carries the counts as they are when it goes.
  - Rejected: holding the inbox row too (the web's bell and inbox and the
    iOS badge arithmetic read it: a 10-minute lag, and a badge one too
    high); a body field (strict decoding: a 400 on an older xbind);
    announcing at the handoff (the turn goes on in the successor, which
    may still change what it filed); keying "who" on the holder alone (the
    owner's "only the session that filed it").
- **D384 — xbind keeps a tile's use over time, in rollup rings aligned to the clock** (2026-12-20; plans/tile-runtime.md §History).
  internal/tilehist (ring.go, tilehist.go, sample.go, persist.go,
  view.go), internal/runner/hist.go (histSnapshot), the sandbox registry's
  `SetOnAdd`, internal/boot/tileruntime_hist.go, `GET /tiles/runtime`. The
  owner asked for a tile's resource use over 1h, 24h and 30d in the tile
  window, with when it was active and woke up.
  - **What.** Three rings a tile: 10 s × 360 (memory only), 5 min × 288,
    2 h × 360, bucket index = unix / step; a slot holding another index is
    stale. A sample or a count goes to the current bucket of all three at
    once (no cascade: three adds are cheaper than a roll-up timer, and the
    rings agree by construction). A bucket holds cpu (sum, n, max), memory
    (sum, max), processes (max), io and network bytes, requests, errors,
    durations, active milliseconds and wakes. The spans xbind was observing
    are kept (edges.bin), so a bucket it wasn't is null and an observed idle
    one zeros; before this xbind's start the 1h range is null.
  - **Sampling.** One slow tick every 10 s on the wall clock's grid, an
    AfterFunc chain that re-arms only while its source (the runner) says
    something runs, armed again by a backend's start mark or a registry Add.
    The source reads in-memory tables only: each running tile's backends'
    cgroup totals (TileUsage: every deployment's and partition's leaf), its
    other sandboxes' own leaves (a /proc tree without delegation), the
    relays' and splices' counters. Cumulative counters become each
    interval's numbers per source; a counter that went back counts nothing
    that interval rather than a spike. The 2 s demand-driven sampler and
    `GET /runtime` are untouched.
  - **Kept.** `.xbin/hist/<CompKey>.bin` (24h and 30d rings, marks, last
    request) and `.xbin/hist/edges.bin` (the edge table and the observed
    spans): varints with a field mask (only non-zero fields), a CRC-32, a
    version byte; written with `WriteFileAtomicIn` by one timer at most
    every 10 minutes and only for what changed, and at shutdown after the
    backends' stop marks. A file is read the first time it is needed (a
    read of the tile, or its next write, which merges memory's buckets onto
    the file's): never at boot, never by listing the directory — workspaces
    on ceph. Damaged, truncated or of another version: empty, logged once.
    A tile busy in every kept bucket with 200 marks is 36.9 KB. Deleting a
    tile removes its file and edges (TileDeleteHooks.ForgetHistory, after
    its stop); a restore brings none back — the history is xbind's
    observation, not the tile's data.
  - **Supersedes** D215's "nothing is persisted: an hour's chart isn't
    worth a write a minute" for tiles (not for tile sandboxes, whose usage
    stays as D215 has it): a tile's day and month are worth one small write
    in ten minutes. And D323's "in memory, nothing on disk" for the
    runtime's long series: the sandbox counts keep D323's way, a tile's
    history is kept.
  - Rejected: a ticker (ticks while nothing runs); a goroutine per tile; a
    cascade from the fine ring to the coarse (a timer per ring, and a crash
    between loses a bucket); JSON files (three times the size); one file
    for every tile (every write rewrites everyone's); reading the files at
    boot (a walk of `.xbin/hist` on every start); a tile's 1h ring on disk
    (360 writes' worth of churn for a range that matters while one watches).

- **D385 — The proxy counts each call it sends on to a tile's backend, and who made it; egress through another tile is counted too** (2026-12-20; plans/tile-runtime.md §Requests and peers).
  internal/proxy/meter.go (`PeerKey`, `StartCause`, `meter`), proxy.go and
  ingress.go (a line each), internal/tilehist/edges.go, the splicer's
  counters (internal/sandbox/relay/splice_linux.go), `GET
  /tiles/runtime/peers`. The owner asked for requests per second, minute
  or hour, and the top tiles calling a tile and called by it, egress
  binds included.
  - **What.** One request, its status class (5xx = error), its duration
    and the body bytes whose length was declared, into the callee's
    history, after the call (no lock across it, a WebSocket or a stream
    once at its end); one edge from the caller's peer key — the verified
    principal identify writes into X-XBin-From, never a client's header: a
    tile's path (its backend; its page or terminal calling another tile),
    `people` (a person, never which one; a tile's own page and terminal on
    it; a public visitor through ingress), `agents`, `cron`, `bus`,
    `xbind`. A call xbind answers for the backend counts with the status
    it answered; a caller that left is no error. The status rides the
    per-call transport the proxy already allocates: 130 ns and no
    allocation a call (BenchmarkMeter; Store.Request 105 ns).
  - **Edges.** One table of 4,096, the least recently seen dropped for a
    new one; coarse rings per edge (12 × 5 min, 24 × 1 h, 30 × 1 d); a
    list is the ten largest, then "other". Egress: a tile's relay is the
    edge to `internet` (allowed, denied, tx, rx: cumulative per
    generation, deltas a tick); a splice to a provider tile counts bytes
    each way and the client's TCP SYNs on atomics, before each write and
    taken back if it fails, so what is pumped and when is unchanged (UDP
    has no connection at L3: bytes only). A peer the caller can't read is
    `{peer: "", hidden: true}` with its numbers.
  - Rejected: wrapping the ResponseWriter for exact bytes (an allocation a
    call, and the hijack and flush interfaces to keep — `bytes` counts
    declared lengths instead); a per-person breakdown (never recorded);
    the URL path (never recorded: it can hold anything); counting in the
    backend's SDK (a tile could forge it).

- **D386 — A backend's start, stop and wake-up are recorded with their cause** (2026-12-20; plans/tile-runtime.md §History).
  internal/runner/hist.go (`WithStartCause`, `SetStartCauseOf`,
  `histCause`, `histStarted`, `histStopped`, `histCrashed`), hooks of a
  line in runner.go, deployments.go (install, stopState), states.go (the
  reaper, the deploy crash watch, StopAll), deployworker.go,
  partstop.go, partadmit.go; the contexts of changed.go, deploy.go,
  alwayson.go, retry.go, netmux.go.
  - **What.** A start's cause rides the context of the call that takes
    the build: the proxy's request (read from the call's principal only
    when it starts something), cron, bus; the runner's own reload,
    always-on, retry; a provider started for its consumer's network is a
    request by xbind. It is kept beside the state until install makes the
    generation current — a deploy's is deploy, or the context's (an
    admin's restart says manual). A demand start on a deployment with
    nothing running is a wake. A blue/green swap is one start. Stops are
    marked where they are decided: idle (both reapers), crash or oom (both
    crash watches; oom when the leaf's OOM mark is recent), stop (Stop,
    StopAll, a partition's stop), reload and deploy (a generation stopped
    before its successor). The last 200 marks a tile; active time accrues
    from the marks, split at the 10 s grid, and the slow tick reconciles a
    missed mark against the runner's states.
  - **terminal is never set today**: nothing starts a backend when a
    terminal opens (checked: no Ensure caller in internal/term or the
    partition terminals); the cause is in the vocabulary for when one does.
  - Rejected: marking at the process's exit (one place, but it can't tell
    an idle stop from a deploy, and the fake engine's generations have no
    process); a stop mark for each generation a swap replaces (two marks a
    save, and the 200 fill in a morning's work).
- **D387 — A tile's sandboxes and their processes are listed; a workspace admin can end one** (2026-12-20).
  The owner asked the tile window's Runtime view for "a tree of active
  sandboxes/processes (incl terminals) and if user is workspace admin, have
  the ability to kill processes, view of current resources used by each
  process (incl open FDs)" (plans/tile-runtime.md, the build's contract).
  Built: `internal/tileprocs` (the listing, the kill), `GET
  /tiles/runtime/procs`, `POST /tiles/runtime/kill`, `POST
  /tiles/runtime/backend` (boot `tileruntime_procs.go`;
  docs/protocol/runtime.md §A tile's runtime).
  - **What is listed.** Every sandbox registry entry (D112) of the tile:
    each deployment's and each person's partition's backend generations,
    terminals, agent sessions, tile sandboxes. A sandbox's usage is the 2 s
    sampler's, read as `GET /sandboxes` reads it (one helper, `statsOf`, for
    both), its caps the leaf's own files (`cgroup.ReadCaps`), its processes
    its cgroup leaf's members (`ProcsTree`) or, without a leaf, its first
    process's descendants (the scan `stats.go` falls back to), in tree
    order, at most 500. Per process: the pid in the sandbox's own pid
    namespace (its first process's level of `NSpid`) and the host's, the
    parent in the same numbering, comm, state, threads and start time from
    `stat`, resident memory from `status`'s VmRSS (stat's field 24 is a
    per-CPU approximation since Linux 6.2 and read 0 for a live process),
    the command line where allowed, the open descriptors, the uptime, and
    CPU from two readings of utime+stime kept per (reader, tile) for 30 s
    (null on a first; a reading less than a second old is not replaced, so
    a second tab doesn't shorten the span). Nothing samples while nobody
    asks: the listing reads /proc when called, the usage is the
    demand-driven sampler's.
  - **What xbind can read**, by experiment on Linux 7.2.15: a namespace
    sandbox's root is xbind's own uid on the host, so a backend, a
    restricted user's terminal and an agent session are read in full; a
    process under another uid in the sandbox runs under a sub-uid, of
    which `stat`, `status` and `cmdline` are readable, `io` and the fd
    listing are not, and the size `stat()` gives for `/proc/<pid>/fd` is
    the descriptor count (6.2+; xbind trusts it only once its own reads
    more than 0). What can't be read is null — never a guess, a helper in
    the sandbox or an exec.
  - **Who sees what** (the contract's rules). A workspace admin, or a
    person with terminal level on the tile, in their own session; never a
    tile's credential, a delegate (`dNo`) or a system component. A
    non-admin gets the shared backends and what they drive (`mine`: their
    own sessions, their own partition's backend); the rest is counted.
    Another person's session on a partitioned tile keeps its owner and
    loses its name (PD-09). `cmd` only for the shared backends and what the
    caller drives — for admins too: another person's partition's backend
    counts as theirs, not as the tile's shared one, and a tile sandbox as
    its manager tile's.
  - **The kill's guards**, in `tileprocs/kill.go`, in the order checked:
    (1) a workspace admin in their own session — `Principal.IsAdmin` with
    no component, no delegate and no view-as (`AdminPerson`): a tile
    holding `xbin:admin`, an admin's frame or terminal, an admin's
    workspace agent are refused; (2) TERM or KILL; a system component's
    tile refused; xbind's own pid and init refused outright; (3) the
    sandbox must be that tile's, now; (4) the sandbox's first process is
    never signalled: naming it is the sandbox's own stop — a session's end
    (`term.Manager.Kill`, its bookkeeping as the session's close), a tile
    sandbox's stop (state kept), the runner's asked-for stop of a backend
    (`StopAsked`: the state forgets the generation before it ends, so the
    crash watch counts nothing, the retry is dropped, the next request
    starts it again) — and a stale listing's first process (another start
    time) stops nothing; another sandbox's first process (blue/green
    generations share a leaf) is refused; (5) a sandbox without a cgroup
    leaf takes no kill, nor does a VM (the host's side of a VM is the VM
    itself): both answer with the stop on offer; (6) the pid is in the
    sandbox's leaf now and has the listing's start time; (7) a pidfd is
    opened, the leaf and the start time are checked again, the pidfd must
    still name that pid (its fdinfo: the process not reaped, so the pid
    named it throughout the second check), and the signal goes through the
    pidfd; (8) every kill and stop is logged (`slog`: the admin, the tile,
    the sandbox, the pid, its name, the signal) and is one line of the
    tile's backend log (the deployment's, a partition's own, the primary's
    for a session or a tile sandbox, named by its id, never its person).
  - **A backend's stop and restart** (`POST /tiles/runtime/backend`,
    admin): the runner's own `StopAsked` (an idle stop's path: no crash,
    no retry, started again on its next request) or `Restart` (a new
    generation of the deployment's current code, the breaker cleared); a
    person's partition takes the stop only (`StopPartition`), and starts
    again on its next request.
  - **VMs: not listed yet.** The guest agent (xbin-vmagent) ships with
    xbind and boots as the initramfs, so no base image would change — but
    xbind holds no channel to a backend's or a terminal's guest: the shim
    (`bx __vm-host`, the sandbox's first process) owns the vsock control
    connection and talks to xbind by signals and stdio alone. A listing
    needs an agent op and a new xbind-to-shim channel (a resident tile
    sandbox's agent xbind does reach); until then a VM's row lists its
    host side and says `procsNote`.
  - Rejected: a helper run inside the sandbox to read what xbind can't
    (code execution in a tile's sandbox for a read, and its answer is the
    sandbox's word); killing by pid alone (a pid the kernel reused would
    be signalled — the start time and the pidfd close that); signalling a
    first process (the sandbox's end would be counted as a crash and trip
    the breaker); letting tile managers or people with terminal level kill
    (a terminal-level person reaches only their own sessions, which they
    can end themselves, and a manager's word over a backend is the
    deployments plane's); a cgroup-wide kill for a leafless sandbox (an
    admin's terminal without a leaf shares xbind's cgroup); reading stat's
    rss (approximate).
- **D388 — The tile window's Runtime tool: a process manager for one tile** (2026-12-20).
  The owner: "Tile Terminal/ide should have a section on tile resources,
  runtime, with charts of tile resource use (over time, 1h/24h/30d),
  including when tile is active, wakeups, chart of requests per
  second/minute/hour (togglable, default to whichever is closest to ~10
  per X on avg), allow setting resource limits like in admin UI when the
  user is permitted to do so, additionally should have a tree of active
  sandboxes/processes (incl terminals) and if user is workspace admin,
  have the ability to kill processes, view of current resources used by
  each process (incl open FDs), list of top tiles that are making requests
  to the tile (incl egress binds) and top tiles this tile is making
  requests to - just a mega-sophisticated process manager for the tile."
  `plans/tile-runtime.md` §The Runtime tool is the contract.
  - **What.** A tool in the tile window's strip, **Runtime** (a new glyph,
    `gauge`, drawn on the icon set's grid: an octagon's top half and a
    needle at 45°), right above Logs — both are about the running backend.
    It opens an editor tab, `runtime`, as Deployments and Scheduled do: one
    a window (the tool again shows it where it is), never saved in the
    pref's tabs, `open('runtime')` too. The tab is
    `<bx-tile-runtime tile>` (`web/bx-tile-runtime.js`, loaded with the
    tab's first render; its arithmetic `tile-runtime-model.js` and words
    `tile-runtime-words.js` pure and node-tested, its process table
    `tile-runtime-procs.js`, its styles `tile-runtime-css.js`). Top to
    bottom, no cards in cards: a bar (the range as a three-way control;
    the state now as separate facts — running or stopped since, restarts,
    last request, the wake-ups in range, since when xbind kept it; the
    requests unit), the charts in one `<bx-chart>` group
    (`runtime:<tile>`: one cursor, each heading its values at that time),
    the processes, the peers, `<bx-limits view="section">` unchanged.
  - **The charts.** CPU (avg area, max line, the limit as the ceiling),
    Memory (the same), Requests (ok = req − err and errors stacked, in the
    unit), Duration (durMs / req — `null` where a bucket had no request,
    never a zero that reads as fast), I/O and Network (bytes a bucket as
    bytes a second), Processes (max, the pids limit). One unit a chart:
    the duration is its own chart, never a second axis. Every chart gets
    the active band (active seconds / step) and the marks, each worded by
    its cause — "woke by a request from CRM" (the peers' name for a tile
    where they know it), "stopped: idle", "restarted by a deploy". A
    series missing from the answer leaves its chart out; a chart is never
    drawn empty. Two columns from 900 px of the tab's own width (a
    container query: a pane is as wide as it is), one at 96 px under
    640 px.
  - **The unit.** The person's pick, else `nearestTenUnit` of the average
    requests a second over the buckets xbind saw (a `null` bucket is in
    neither sum). Preselected again when the range changes, until picked.
    The range and the unit picked are the window pref's `runtime:
    {range?, unit?}` beside its `ide` (no new pref key, no new request; an
    older shell ignores the field; each value read back only when this
    frame knows it). The pref goes with the window's: a window closed with
    no tab left forgets it.
  - **The processes.** One table (Name, PID, Cores, Memory, Threads, FDs,
    Uptime): a sandbox row (kind glyph, its name or — withheld — whose it
    is, "another person's terminal"; its deployment, partition, owner,
    isolation and process count as facts; cores, memory with a 2 px bar
    against its limit, uptime), its processes under it by `ppid`, a
    sandbox under its `parent`. A command line in mono, cut with the whole
    in its title; a name alone where the command is withheld; `null` an
    em dash. Sandboxes fold, the fold kept across refreshes. Narrow:
    threads and uptime go, a backend's acts are their glyphs.
  - **Acts.** Only with `canKill` (an admin) is any act in the DOM. End
    sends TERM; once sent the row says so and offers Kill (KILL); Shift
    (or Alt) with End asks Kill at once. Restart and Stop on a backend
    row. Each asks in a row under the one it is for, the confirm button
    focused (Enter confirms, Escape cancels, the keyboard back on the
    row's button), says what it will do ("End node (pid 412)? It gets TERM
    and may save its work."), posts exactly the route's body, shows a
    refusal's own words in that row and reads the list again. A
    sandbox's first process (the listing's `first: true`; the tree's one
    root for a listing without the mark) offers no act: the contract's
    step 4 makes its end the sandbox's stop, which a backend's Stop is.
    As built (the integration round): a kill names the listing's
    `hostPid` (its `pid` where it gave none); a refusal that offers
    `stop: {sandbox, pid, start}` (no cgroup leaf of its own, a VM) is
    asked in the same row — "End shell instead? The terminal's session
    ends, and every process in it." — and posts exactly that; an answer
    of `action: "stop"` marks no process as signalled; a person's
    partition of a backend offers Stop alone; a VM's `procsNote` is the
    server's sentence, as given.
  - **The peers.** "Calls this tile" and "This tile calls" side by side
    from 760 px, stacked below: the tile's icon and name, or People,
    Agents, Cron, Bus, Internet, xbind, All others, "a tile you can't
    see"; `egress` as a tag, its connections and denied counted where an
    API edge has requests and errors; errors only when there are some, in
    the danger tone; bytes; last seen (on xbind's clock: the history's
    `now`, never the browser's); a bar over the list's largest.
  - **Refreshing.** Only while the element is on screen (an
    IntersectionObserver) and the document visible: the history every
    10 s, 1 min or 5 min by range, the processes every 3 s while their
    table is in view, the peers every 30 s; no timer otherwise, and
    what fell due meanwhile is read when it is seen again. A part keeps
    what it had until the answer comes; an answer for a range no longer
    shown is dropped; the charts are the same elements throughout (their
    properties change), so the cursor, the scroll and an open question
    stay.
  - **Failures.** A 403 on the history is one line — "Only people who can
    open this tile's terminal see its runtime." — and nothing else is
    asked or drawn. Any other failure is a line in its part ("The peers
    didn't load: <xbind's words>.") with Retry; the other parts stay.
    Before a part's first answer, its grey shape.
  - **Who sees the tool.** The window doesn't know the person's level on
    the tile (no listing it reads carries it), so the tool is in every
    window's strip and the tab's 403 line explains — rather than the
    contract's "the GET's 403 hides the tool", which would make a tool
    vanish after a click. The routes judge every read and act.
  - Rejected: **a separate window** (a second window per tile to place
    and keep, apart from the terminal and code it is read beside — the
    IDE's panes already split it beside a shell or the logs); **a tab per
    part** (charts, processes, peers each a tab: the cursor's point is
    seeing a wake-up beside the CPU, the requests and the peer that caused
    it at once; three tabs to open, three to lay out); **putting it in the
    admin tile only** (the owner asked for it in the tile's own window, and
    for the people who can open its terminal, not only admins; the admin
    tile keeps the workspace-wide view).
- **D389 — One chart component for time series; its cursor is shared by the charts of a view** (2026-12-20).
  The owner: "would be nice if charts in both the tile resource monitor
  and in admin panel had on-hover tooltip + synced cursor showing usage at
  the highlighted point across all charts". Every chart but the admin
  tile's active-sandboxes one was a bare SVG polyline, each drawn its own
  way; the Runtime view (D388) needs a dozen more.
  - **What.** `/vendor/bx-chart.js`, `<bx-chart>` — a module tiles may
    import ([frontend-kit.md](../docs/frontend-kit.md) §Charts; its URL is
    frozen from here): `series` (line, area, bars; `stack`; `tone` 0–5;
    a number or `null` a bucket), `t0`, `step`, `marks`, `bands`,
    `ceiling`, `group`, `heading`, as `plans/tile-runtime.md` §The chart
    has them, plus `compact` (an attribute: a sparkline for a table cell,
    the heading line and the plot only) and a read-only `cursor`. Exports
    `formatValue(unit, v)`, `UNITS`, `formatTime(t, step, withDay)` (the
    charts' clock, for the words a page prints beside one), and the Runtime view's two helpers,
    `nearestTenUnit(avgPerSecond)` (the rate unit whose average is nearest
    10 on a log scale, a tie to the finer) and `rescale(values, step,
    unit)`. Its arithmetic is `web/bx-chart-model.js` (pure, node-tested;
    not a tile module).
  - **The cursor** is a module-level registry keyed by group (on
    `globalThis`, so two copies of the module share it), never a DOM
    query: the charts of a view live in different shadow roots. The person
    moves over one chart (pointer, touch drag, ← → Home End, Escape); the
    group's cursor is that chart's bucket; every chart of the group draws
    its own bucket holding the middle of that one — so charts of other
    `t0` or `step` line up by time, and one whose range doesn't reach it
    draws none and says "—". Each heading says its own values; only the
    chart moved over shows a tooltip (inside its box) and speaks
    (`aria-live`, throttled to 0.8 s). `bx-chart-cursor` (bubbles,
    composed, `{group, t}`) tells a page.
  - **Drawing.** One `<svg>` at the box's pixel width (a shared
    ResizeObserver), one path a series whatever the bucket count; a run of
    values between gaps is one subpath and a lone value is drawn across its
    slot. Points sit in the middle of their bucket's slot so lines, areas
    and bars line up. The y axis: 0, the half and a nice top (1, 1.5, 2, 3,
    4, 5, 6, 8 a power of ten — of the unit's tier for bytes — so the half
    is round; a count is never split in halves; two lines under 72 px). A
    ceiling shares the scale only within four times the largest value,
    else it is said, not drawn: a 2 GB limit over 50 MB of use would
    flatten the data. The time axis: local round times that fit with room,
    HH:MM up to two days (a midnight says its day), the day and month
    beyond, a week's ticks on Mondays. Bars get a pixel of air from 4 px a
    bucket; narrower, bars side by side alias into stripes (an hour's 360
    buckets on a phone), so each run of a series is one stepped area — the
    same shape the bars have at 1,600 px; a stacked segment starts a pixel
    above the one under it; a non-zero bar is at least a pixel high. The
    tooltip keeps clear of the chart's own labels (the other side of the
    line, else under the label), and where no place is clear the labels it
    covers step aside while it is there: nothing is half covered. The y
    values and the ceiling's words have a backing of the panel's colour,
    so they read over a filled mark. Nothing moves when the cursor comes and goes:
    each heading value is as wide as the widest it will say, the tooltip
    floats.
  - **Theme.** Tokens only, with Night's fallbacks: the tones are the
    terminal palette's normal six in the admin tile's order (blue,
    magenta, cyan, green, yellow, red), no new token. Checked against the
    dataviz palette rules: tones 0 and 1 — what most charts use — pass the
    colour-blind separation in both themes; the later pairs don't
    (cyan↔green, yellow↔red), which is why a series is always its label
    beside a key in its tone, in the heading and the tooltip, never colour
    alone. Text never wears a tone.
  - **The admin tile's charts.** Runtime → resources (the active
    sandboxes, the four workspace totals, every tile's four cells and its
    opened row) is one group, runtime → sandboxes (the active sandboxes)
    another. xbind's samples are points with a time, not buckets: every
    tile's series is bucketed onto one grid of 2-second buckets from the
    oldest sample of the snapshot (`tabs/chart-model.js`), so a tile that
    started later is empty (null) before its first sample and a cursor is
    one time on every row; a sampler's jitter that puts two samples in one
    bucket moves the earlier back a bucket, never leaving a false gap. The
    cells are `compact` charts whose value line replaces the number above
    the old sparkline. The active chart's heading line is its readout (the
    three numbers at the cursor, the latest at rest) and its tooltip the
    time: the old readout line under it would have said the numbers a third
    time, beside the figures and the heading, and the clock a second time
    in another format, so it is gone; the total stays with the figures,
    which say "now" (a total series would draw a line over the stack's
    top). One clock: the times printed beside a chart (the peak's, "since
    …") are the module's `formatTime`, its axis' and tooltip's. The tile imports the module guarded
    (`tabs/charts.js`): on an xbind without it every view keeps the drawing
    from before, kept verbatim and marked FALLBACK.
  - Rejected: a vendored chart library (every one worth having is built,
    and would be a frozen dependency a tile inherits forever, for
    features none of these charts use); canvas (the axis text, the
    tooltip and the readout would be pixels: no theme type, no
    accessibility, a repaint per theme change); a tooltip on every chart
    of the group at once (a dozen boxes covering the data — the headings
    already say each chart's values, the tooltip belongs to the chart the
    person is looking at); an element per point (thousands of nodes a
    chart).

- **D390 — On a phone, the way back to a screen is the chevron alone; the tile's name keeps the bar's middle** (2026-12-21; amends D125's panel bar).
  D125 drew a panel's way back as "‹ the screen's name on a tile". The
  complete iOS UI suite found a phone's bar without the tile's name and
  plate (D369) at all: the counter, opened from a screen named "E2E
  screen", had the switcher, "‹ E2E screen", More and the agent's button
  around it, and iOS dropped the principal item — no tile-bar-title in the
  bar's tree. A person opening a tile from a screen with a long name saw
  the same; a screen's ▦ Home leaves room, so it showed only one level in.
  - **What.** On a compact width the level-2 back button is the chevron
    alone, as iOS collapses a back title; the screen's name stays its
    accessibility label (VoiceOver says where back goes), and its
    identifier (panel-back) is unchanged. A regular width keeps "‹ the
    screen's name". #74's rule stands: the tile's own bar title only where
    a split's columns don't carry theirs (D369).
  - Not chosen: shortening the tile's title (its name is what the panel is,
    and the plate beside it was already its narrowest form); hiding More or
    folding the agent's button (D233 keeps the agent's button in every
    bar, and More holds the tile's own actions); truncating the back title
    to a width (a guess that a longer tile name or a larger text size
    defeats).

- **D391 — A notification has a trail its person can read: pushed, not pushed and why, taken back** (2026-12-21; contract: plans/push-diagnostics.md).
  The owner's agent notified him, the row was in his inbox, his iPhone
  stayed silent, and nothing said why ("Let's build some more debug infra
  around notifications, especially for the ios app"). A notification can be
  dropped at twenty points, all silent, and the tools said "Sent" at each.
  xbind now keeps, per notification, what became of its push — a state, one
  code of eleven, its own sentence, the registrations it was handed to and
  accepted for, and whether the alert was taken back — on the person's own
  row, in a per-person log of 200, and on each registration (last try, last
  result). `GET /push/status` is the person's view; `POST /push/test` waits
  for each phone's answer. Kept: no admin route into a person's rows (an
  admin sees registrations and errors); a sender learns nothing new (a tile
  is never told whether a person has a phone) — the tools' sentence becomes
  "Listed in NAME's notifications", which is true; the trail holds no title
  and no body.
  Rejected: telling the agent "not pushed" (a tile learning a person's
  devices); an admin's view of everyone's rows; a write per notification
  (the log rides the push state's file, at most once in 30 s).

- **D392 — The relay passes on Apple's reason for a refusal** (2026-12-21).
  `apns_refused` and the relay's 502 carry `reason` and `apnsStatus`, and
  the relay logs it with the handle's first 8 characters: it logged nothing
  for a 400 from Apple, so a wrong topic or environment looked like
  silence. Nothing of an envelope is logged, as before (D94).

- **D393 — Phone notifications have a place on the web and in `bx`** (2026-12-21).
  Push is off until an admin opts in (D94), and the only way was an API
  call nobody knew of. xbind's own `/xbin/devices` page gains Phone
  notifications: the status, an admin's Turn on / Turn off, a person's
  phones with each one's last result, a test with each phone's answer, and
  their log; the inbox says a row's trail when it is not the expected one;
  `bx push status|on|off|test|log`. On xbind's own page, not in the admin
  tile: a scaffold copy reaches an existing workspace only by an update.

- **D394 — The app has notification diagnostics, and no registration fails silently** (2026-12-21).
  Settings shows the first thing that is wrong (not allowed on this
  iPhone, no token from Apple, not registered at the relay or with the
  workspace, off for the workspace) with the way to fix it, a test that
  reports each phone's answer, and a Diagnostics screen: this iPhone's
  state, the last 50 pushes the app handled and what became of each, the
  workspace's own record, Register again, Copy diagnostics. The record of
  what was received is shared with the notification service extension
  through the keychain group the two already share (no app group exists,
  and no entitlement is added for this) — kept, unlike the tunnel's log
  (D211), because the extension is another process and the record holds no
  address and no content.

- **D395 — The app's mark says what it is doing; a refresh has steps, deadlines and one flight** (2026-12-21; amends D213's "layers above don't care" for words, and D348's one "Refreshing" mark).
  The owner: "sometimes I have 'Refreshing' spinner but that doesn't say
  what is happening actually, would be better as 'connecting/loading xyz'".
  The mark covered one refresh of about eight request stages with no time
  limit and swallowed errors; the tunnel's state showed only in Settings.
  The mark now reads Connecting, Signing in, Loading tiles, Loading the
  rest, with seconds after five, and a failure says what failed, why (the
  transport's own words) and when it tries again; Offline is only a phone
  without a network; the mark opens Connection, which every workspace has.
  A refresh is single, stepped and bounded, a failed one runs again when
  the transport comes back, and a tunnel request that cannot open its
  stream in 10 s fails over. D213 stays for behaviour (nothing above the
  transport branches on tunnel or internet); the words may say what the
  transport does, because he asked to be told. In the bar the title comes
  first and the mark gives way to it, but never to nothing: it keeps its
  working line or its glyph, and on Home a working step keeps its word
  (the title is cut in the middle meanwhile); a failure's reason is
  Home's row's and Connection's, not the bar's (`plans/push-diagnostics.md`).

- **D396 — Push is turned on where its being off is said; its home is the admin console's "xbin app" tab** (2026-12-22; extends D393).
  The owner, on his own workspace: "I saw 'Push notifications are off on
  this workspace: an admin turns them on, and registrations wait until
  then.' in devices, in ws settings, especially in Notifications tab that
  should be more visible. In admin tile in 'xbin app' and also seemingly
  nowhere else - there's no enable push notifications setting it seems".
  Push was off there, and that was why his iPhone stayed silent: it is
  opt-in, and until D393 only an API call turned it on. D393 put the switch
  on `/xbin/devices`, in `bx` and in the app, none of them a place he
  looked, and left the sentence he quoted as a dead end. Now every place
  that says push is off to someone who can turn it on carries Turn on, one
  click, no confirmation: Settings › Notifications (xbind's row, always
  shown, a warning while off, Send a test notification while on), Settings
  › Devices (the line at the top, in xbind's words), and a banner for
  admins while push is off and a phone is registered. The setting's home is
  the admin console's "xbin app" tab, where he looked first: the switch,
  the relay, the key's check, registrations, counts and the last errors.
  Turn off stays in that home and on `/xbin/devices`; a person's
  preferences tab does not switch the workspace off. Push stays opt-in:
  turning it on registers the workspace with a relay outside it, which is
  an admin's act and not a default. The banner tells admins only that a
  registration exists, which `GET /push/config` already tells them, and
  its words carry no number and no name so that a dismissal holds. The
  Notifications row and the banner's words are xbind's and arrive with the
  upgrade; the Devices line, the banner's button and the admin card are a
  workspace's own files and arrive with `bx builtin update`
  (`plans/push-diagnostics.md`).

- **D397 — A window takes the whole canvas, its title bar the switcher** (2026-12-22).
  Maximize on every window, minimize on what floats; a state of the browser
  tab, never of the layout, so a shared screen moves for nobody else. The
  frame stays where it is in the DOM: a tile never reloads for it. The
  switcher replaces the name instead of adding a strip: no height is spent.
- **D398 — The images an agent read are shown, and only what it saw is called that** (2026-12-22).
  A thumbnail on the read's line, a preview, a large view, and Recent media
  beside Diagnose, sub-agents included where they are told apart. The bytes
  were already on the wire for Claude Code and OpenCode and were dropped when
  the card was drawn. Where an adapter reports a path only, the file as it is
  now is offered under those words. No new storage in this step.
- **D399 — A small value is laid out pretty where it is** (2026-12-22; extends D364).
  At most 4096 bytes and 16 lines, in an opened call, Raw beside it.
  Rejected: opening small calls by themselves (a 28 px line would become up
  to 350 px).
- **D400 — Panes have a shade of their own and a soft gradient; the warning colour only waits for you** (2026-12-22; amends D184's no-gradient rule for workspace chrome).
  Night's idle title bar, settings navigation and menus were the colour of
  what they sat on (1.00:1). The shade separates, the gradient is the depth
  the owner asked for; the values are his, set on a live mock-up. The rest of
  the audit's findings with it. All four: `plans/canvas-media-visual.md`.
- **D401 — A published port that does not open is tried until it does; the newest workspace edit wins over a scan** (2026-12-23).
  Found by a harness pass that failed once in five full runs. A port whose
  tile port changed is closed and opened again, and a program being started
  at that moment still holds the closed listener between its fork and its
  exec: the bind failed, was kept as an error nobody was told, and was tried
  again only at the next change. Two orderings came out of the search: a scan
  that read `xbin.json` before a `MutateWorkspace` put the older manifest back
  in effect (the next write then lost the edit), and the port relay could
  apply an older set after a newer one. Rejected: keeping the listener when
  only the tile port changes, which leaves a port another program holds for a
  moment as dead as before.
- **D402 — The mark hangs under the bar's title and moves nothing; "Signing in" begins at the workspace's answer** (2026-12-23; amends D395's bar and its step words).
  The owner's app stood at "Signing in", then "request timed out", with no
  way to tell the tunnel from the key, and the header slid about all the
  while. (1) The working line was a SwiftUI `withAnimation(… repeatForever)`
  started as it appeared: it took the bar's layout along, so the icon slid
  and the name faded for as long as a step lasted. The UI tests freeze the
  marks and saw nothing. Core Animation moves the line now, a lint refuses
  the form, and one test looks at the header with the line moving. (2) The
  mark stood beside the title, so each word and each digit moved the title.
  It is under it: the title keeps its width and its place with any mark, and
  D395's order of giving way is gone with the need for it. (3) A sign-in
  counted as begun before the way there was up (the live-updates socket
  starts one at launch), so a tunnel that could not connect read "Signing
  in". It reads Connecting until the workspace has answered the challenge.
  (4) A sign-in's two requests have 15 s each, not URLSession's 60 s idle
  timeout, and say which was not answered; an unanswered one, and a change
  of network, has the tunnel probe the connection it holds. The challenge is
  asked for once more; the signature never is, as its nonce is spent and a
  second would read as a refused key.
- **D403 — A handler iOS calls on its own queue is written outside the main actor** (2026-12-23).
  Twelve TestFlight reports since 2026-11-18, one crash: the background
  refresh's handler was a closure in a main-actor method, so main-actor by
  inheritance, and Swift 6 ends the app when BackgroundTasks enters it on
  another queue. No background refresh had ever run. The method is
  `nonisolated` now and hops to the main actor itself. It also answers iOS's
  expiry: a tunnel that can't connect takes longer than a refresh is given.
- **D404 — A silent n0 relay is looked past, on n0's other relays** (2026-12-23; amends D204 §3 "exactly the ticket's relay").
  A ticket names one relay and is renewed only over the tunnel. On n0's
  public relays the workspace's sidecar picks its home relay and may move,
  so a phone away during a move dialed a relay where nobody answers, for
  good. Reproduced on n0's relays: a ticket with a relay the endpoint isn't
  at gives iroh's `timed out` after 30 s, the owner's report word for word
  (his phone's ticket itself was not seen). The app dials the ticket's relay
  alone for 2 s, then the other three too, on the same endpoint; the first
  connection is kept, late ones are closed, and the ticket is renewed as
  after any connect. n0 learns no more than it does: both ends are its
  clients already. A custom relay, or a ticket with a token, is never tried
  elsewhere. Rejected: n0's DNS lookup from the phone (a third party told of
  every connect, and a stale record has the same fault); all relays in the
  ticket (a denser QR code, and phones already paired keep the old one); all
  four at once every time (four connections for each return to the app).
- **D405 — The sidebar is sections, tabbed by default and split at will; closing a tab keeps the screen** (2026-12-23; replaces D348's group at the top and D24's owner filter).
  The owner asked for an IDE's sections, each as an organised tree with an
  alphabetical view beside it, then, seeing them stacked, for tabs with icons
  by default and a split view for who wants it: one list has the whole height,
  and a pane pulled out (side.sec.<key>.split) keeps its header in view and
  its own scroll. The filter looks in all three, whichever is shown. They share one list of personal folders,
  shown by what they hold, since the app files its screens in the same list.
  What holds rows, a folder or an owner's group, is a line drawn around them
  with its name set into it (the owner's pick of five; it shows where a folder
  ends, and lights up with anything inside it), without a fold glyph, a folder
  icon or a count. A folder's own emoji stays. Rejected: a warm colour for
  folders (tried, "not amazing"), names up the side as spines, terminal paths,
  a pixel for each tile, a woven edge. Rows that aren't open have a colour of
  the sidebar's own, brighter than --bx-muted, which is too grey there.
  A–Z is a state of a section and lists filed rows too: it answers "where is
  it", which a tree cannot. Now that every screen has a row, closing a tab no
  longer deletes it (it did unless the screen was in a folder); an untouched
  new screen still goes, so closed experiments don't pile up. The admin's
  status block is one line until opened: it took a quarter of the height.
  Rejected: an activity bar down the side (28 px of every list's width for
  three icons without words); counting a folder's rows across sections.
- **D406 — Mobile screens are tabs; which are open is the layout's `side.mobileTabs`** (2026-12-23; amends D348).
  In the strip among the web screens, in one order, the one in front a
  history entry. The layout's `active` stays the web screen behind it, as an
  older shell and the app read that key; `side` is kept whole by every shell.
- **D407 — A card's tile is worked on beside the phone, in the tile's own window** (2026-12-23).
  `<bx-frame docked>`: the same window without its page, so sessions, agents,
  files and rights are what they are everywhere, and xbind's editor has it on
  `/xbin/mobile` too. It leaves the tile's own window's place and open state
  alone. Rejected: a terminal alone (no agent tabs, files or logs); the
  floating window over the editor (it covers the card being worked on).
- **D408 — Only the workspace open in front asks for Face ID or Touch ID, one prompt at a time, and a refused one isn't repeated** (2026-12-23).
  The owner, on v0.3.105: Touch ID "looping between two workspaces", wanting
  one request at a time and only for the open one. Any request can start a
  device sign-in, 38 paths of them, most for every workspace; two prompts at
  once cancel each other, and iOS says "active" when a prompt goes away,
  which the app took for coming to the front and started all of it again.
  D404 brought it out: the second workspace could be reached now, so it asked
  too. The rule is in one place, `SignInGate` (XbinCore, unit-tested), which
  each workspace's sign-in passes: open and unlocked, not turned down since
  the person last did something, and in its turn. "Active" counts as coming to
  the front only from the background. The app's lock takes a turn too.
  In two windows only the one in use is "open"; the other signs in when it is
  touched. Two reasons for needless prompts went with it: the idle end of a
  session was taken from the sign-in and never moved (12 hours, however much
  it was used), and a Keychain read behind a locked screen was remembered as
  "no session" (D403 made background starts common). Rejected: leaving the
  paths as they are and adding a check to each (one was always missed: D275
  fixed this for a removed device alone); reusing one LAContext for all
  workspaces (one touch would open keys the person didn't mean).
- **D409 — xbin Agent has sub-agents of its own in every mode** (2026-12-23; amends D342 and D345).
  The owner saw the tile agent say that it has none: D345 gave it only the
  door's `agent_spawn`, for other coding agents, off by default. The engine's
  own sub-agents run in the same process and sandbox, on the workspace's
  models, so they need no switch. A tile agent's turn is over when its children
  are; the workspace agent's look and never act. Contracts:
  `plans/agent-fanout.md`.
- **D410 — A fork is a sub-agent that starts with the whole conversation, rendered as its parent** (2026-12-23).
  Our wires cache by prefix alone, and the tool list and system prompt depend
  on a run's depth and parent, so a fork is rendered with its parent's place and
  held to its own. Rejected: the usual child with the history pasted in (nothing
  cached, the history as one message).
- **D411 — A workflow is a script the model writes, run as a run of its own** (2026-12-23).
  JavaScript in the REPL's VM, with `agent()`, `parallel()`, `pipeline()`; its
  calls are journaled and the script runs again from its top after a restart.
  Rejected: a graph in JSON (loops and what depends on an answer don't fit), a
  tool for each step (that is `after:`), a script in the sandbox (it would hold
  a credential, and dies with it).
- **D412 The workspace agent has one head: one row, one menu, no Pause.** The
  chrome's parts lie over the top edge of the agent's frame and the page keeps
  clear of them (`xbin:agent-chrome {left, right}`), so that xbin's controls
  and the page's share a row while the frame still can't draw on xbin's. One ⋯,
  the chrome's, holds both sides' items; Diagnose is there and nowhere else.
  What waits for a decision is called Approvals and shares its panel with the
  standing ones. Pause is no longer offered: Stop ends a turn and what it
  started; an agent that is paused (from before, or by the API) can be resumed.
  Rejected: the chrome drawing the page's words (a session's name is model
  text), the page drawing the approvals count (it could lie), a head that hides
  while one scrolls.
- **D413 The agent template's settings are the whole agent's, in a dialog;
  what is one conversation's is beside it.** Memory and Files moved out of the
  settings into This conversation, a panel at the transcript's edge. Settings
  save as they are changed. In the head a button says what it does (Share, not
  Private), a state shows only when there is one, and the model is the
  composer's alone. Rejected: a settings page with a back button (it reads as
  another place), a Save for each page (a closed dialog loses edits).
- **D414 An agent's UI explains nothing in the open.** Labels, values, states,
  errors, actions; a word more is a tip after the pointer has rested, with a
  link to a page of the docs with a picture where that isn't enough. How full
  something is is drawn. What an approval lets happen, why something was
  refused and what a destructive act loses stay said. Chat kit revision 14
  (`tip.js`, `gauge.js`, `model-name.js`). Rejected: a help mode (one more
  state), `title` attributes (slow, unstyled, nothing by keyboard or touch).
- **D415 Opening the workspace agent never waits for a compile or a model
  list.** Measured on a new workspace of eight CPUs, the 10 s were a new
  database set up in 263 commits, volumes made with a key cost that bought
  nothing, a backend started by the click, and beside it llm-gw's compile. The
  agent is started ahead of its person's click, only for people given it by
  name or who have used it, within half the running caps and evicting nobody.
  A release carries builds of its Go builtins, used only while the workspace's
  copy is byte for byte the release's: the copy decides that one bit, and
  nothing of it is run. The page opens by one answer and waits for no model
  list. Rejected: starting everybody's agent at boot (a workspace of hundreds),
  shipping a filled Go build cache (hundreds of MiB, and a compile still).
- **D416 A picture in a session's log is sent by reference to a client that asks.** A screenshot was part of its event,
  so the tail page of a working day was 5.4 MB, 29 s on a phone's 1.5 Mbit/s, before a word was drawn. The event now
  carries the picture's type, weight and size, and a route serves it, whole or as a small copy. xbind makes the copies
  itself with Go's decoders, after the header is held to a pixel limit, two at a time (as D368's icons). A page can be
  bounded by weight as well as by events. Clients that ask for nothing get what they always did. Rejected: small
  previews inside the page (each would have to be decoded before the first word could go out), a second stored form of
  the log (nothing to migrate this way), scaling in the client (the bytes are what is slow).
- **D417 A conversation opens at its end with a small page; a picture has its box before its bytes and its bytes only
  when opened.** The same rules in the Agent tab, the agent template and the app. The template's previews are JPEG where
  the picture is opaque, and its backend compresses its own answers, since xbind passes a backend's on as they come
  (D303).
- **D418 A workflow has no limit of tokens unless its person sets one; past 3 million it is marked as large.** The
  owner's call, over D411's limit of 3 million, which ended work that was wanted. Two figures, *Warn past* and *Stop
  past*, a person's own for the tile agent and the workspace agent, the whole agent's in the template's settings. A
  workflow keeps the figures it started with. What still ends one that runs away: 200 agents, each one's own limit of
  steps, the LLM connector's quotas, Stop. Rejected: asking at the soft figure whether to go on (a workflow runs while
  nobody looks, and would stand still until someone does).
- **D419 The native vocabulary grows by what an inbox needs and what a phone app has besides.** The list and the pass
  over the platform are `plans/native-ux.md`. New primitives only where no old one says it (`separator`, `pager`,
  `edits`, `files`, `player`, `map`, `tokenfield`); the rest are new props on what is there, nearly all soft. Events can
  be soft too: an app below one never sends it, and the view is drawn there without what it stands for. What both
  renderers must answer alike exists once: the word diff is the runtime's (change 3 is change 3 everywhere), a letter's
  measuring is one script, rows are named by wire keys that the runtime translates, the rest are pure rules held to
  shared vectors. A letter in HTML loads pictures from the web only where the tile says so, without cookies or referrer,
  and nothing else ever; a tile's own page could do as much before. Markup among a tile's files is shown as text.
  The viewer's pages are the app's own, each drawn by a web view that runs and loads nothing, the system's player, or
  Quick Look for the kinds only it knows: Quick Look with all of them now and then never said that a page was turned
  (it draws in another process), and that page stayed blank; a swipe over its view never reaches the app, so the bar
  turns the pages too. Rejected: an `inbox` primitive (every tile's list is a little
  different; a row that can carry a picture, marks and labels serves them all), a style sheet for rows (tokens stay the
  only way to say how something looks), a diff or a measurement in each renderer.
- **D420 A tile that may open links opens the person's mail, phone and messages too.** `native.open` takes `http:`,
  `mailto:`, `tel:` and `sms:` beside `https:`, a `link` action the last three, under the same grant
  (`cap:open-links`). Each ends in the system's own screen, where the person sends or calls, or doesn't. `http:` is for
  letters: the links in them are what they are. Refused: every other scheme, a draft's fields but the plain ones, a
  number that begins with * or # (call forwarding). Rejected: asking before each (the grant has asked), a grant for each
  scheme.
- **D421 What the app does when a tile's code asks: a toast, an undo, a choice, a tap.** `native.toast`, `undo`,
  `haptic`, `choose`, `preview`, `addEvent`: calls, not nodes, because each is over in a moment and belongs to no place in
  the tree. An undo is the system's own (shake, three fingers, ⌘Z), so it outlives its toast. All of it happens only in
  front of the person: from the tile on the screen, one screen at a time, three in a row without a touch at most, every
  argument checked again by the app (a tile's code can post anything). Rejected: a `toast` node (its life would be the
  tile's to keep), an undo stack the tile draws, a touch before every call (a choice after a fetch is legitimate).
- **D422 The person picks, the tile gets what was picked.** Contacts, a scanned code or page, photos, files, a calendar
  entry: always the system's own screen, never access to the thing behind it. xbin's own codes (sign-in, pairing,
  invites) are never handed to a tile that scans. Location, motion and the like have no such screen, so tiles still have
  none of them.
- **D423 A tile's notification can carry buttons.** Up to four, one of which may take words (a reply); each calls the
  tile's own API with the tile's own credential, as a card's action does (D350), from the lock screen, the app's inbox
  and the web's. A button that destroys, and a reply, need the phone unlocked. The call never leaves xbind: the phone and
  the relay see a label, and a press is served with a freshly minted frame token, as the tile's own page open before that
  person would be. It runs once; a failure frees the buttons. Rejected: a button that runs the tile's code on the phone
  (there is none running), one that decides something of xbind's, the call in the push, a queue for presses made offline
  (an Archive that runs hours later is worse than one that says it did not).
- **D424 The agent template's phone view is an app of its own: four places in a bar of tabs.** Chats, Projects, Automations and Agents
  were a list and a menu (D190); half of what the template does was behind a ⋯. What is pushed covers the tabs, so a
  conversation has the whole screen, and the one route stack stays: a link picks its tab. On a wide screen the split of D190 stays, the places as chips
  atop its first column. Rejected: a drawer (hidden as a menu is), the places as rows of the list (three rows before the first
  conversation, on every visit).
- **D425 The work behind an answer is one line.** A turn is the person's words, a line for what was done, the answer. The line is live
  while it goes on and says how long it took afterwards; opened, each step is a line that opens. A new control, `steps`, and a frameless
  `toolcard`: forty framed cards between a question and its answer were the most looked-at part of the view and the least read. What
  folds is the model's to decide, once for a turn as it streams, so nothing jumps under a finger. What waits for the person leaves the transcript for a
  `dock` over the composer. Rejected: hiding the steps behind a switch (they are how one trusts it), a separate screen for them.
- **D426 A tile's composer may be one box, and may have the app's mic.** `composer` `dictate` gives any tile what D241 kept for the
  workspace agent: the app turns speech into text on the device, shows it, and puts it in the draft when the person accepts it. The tile
  gets words it would have got from the keyboard, never sound, and nothing before the person taps the mic. This narrows D241's "no
  tile gets a microphone" to what it was for. Rejected: leaving it to the keyboard's own mic (gone while the keyboard is down, where a long ask is spoken).
- **D427 A conversation's row says the last thing said and what it is at.** The template's run summaries carry `last` and `now`, kept as
  steps are stored, sent at most once a second. Rejected: reading transcripts for a list, a model's summary of each conversation (tokens for a glance).
- **D428 An answer where it is seen: the dock, the row, the notification.** The template's `/needs` pushes carry D423's buttons. Approve is
  among them only where the notification says all of what would run; else Open. A grant is given in the app alone. Rejected: Approve on everything
  (a press on words that left something out), a second confirmation in the app after a press on the phone's lock screen.
- **D429 What the app keeps while a tile's tree changes (2026-12-26).** From the runs of D424 to D428 in the app.
  - A whole tree sent again (`mount`) is what became of the one shown: the same key and type is the same node, with its text, caret, place and folds
    (`native/spec/tree.md`). A sheet beside a tile's one view sends one each time; with new nodes the box under it took the keyboard back.
  - What a `nav` or a bar of tabs pushes goes onto the app's own stack, from beside the tabs, never from inside one: SwiftUI lets go of what a tab holds
    once it is covered, and with it of the push. What was left is told by the node, not by its key.
  - A `confirm` opens at its button; a menu's, a swipe's and a card's from the level they are on. A sheet that opens puts the keyboard down.
  - Nothing of the system's is asked on the main thread as a tile opens (the speech service held the whole app for half a minute).
  - A tile's view is a `split` with a sheet over it too (`Tree.viewEntry`): the app built the whole view anew as the root became a `fragment`. A `focus`
    is spent when the caret is there, not when it is first read: an iPad builds a column's content twice, once for a screen nobody sees.
  - What a tile hears between its `render()` and the frame that sends it stands over that render's value (`rt-runtime.js` keepTold): the diff took the
    older one for a reset, and ". " of "Draft. " was gone. It was there since rev 1; `native/screens.js`, which makes a screen as it is drawn, let the agent's editor meet it.
  - A node's value changes first and is told of then (`TreeModel.swift` Held). `@Observable` tells first, and SwiftUI drew in that moment as the first
    keyboard of a session came up: the old value, with nothing left to hear. One start in ten a line stayed as it was until the next change.
  - Who answers a shake while an undo is on offer has a keyboard of its own, an empty one: without it an iPad brought up the system's with any menu.
  Rejected: keeping the caret by a token alone (the text, the place and the folds went too), longer waits in the tests that found these.
- **D430 Who may edit the egress approver answers in it (2026-12-26).** The owner: "egress tile net access approval - that should be edit access users".
  Allow, Block and removing a rule need the person's write level on the tile, asked in its backend (a page of a tile has the tile's own role, whoever
  clicks), and at least `writer` as the call's role, so a tile that may only read here can't answer for a person who may edit. Who may only open it sees
  the same lists without buttons ("View only"), and is not asked on the phone; who loses the access is asked no more (`xbin.AccessOf` at each notification).
  Rejected: hiding the tile from them (they come to see why a connection waits), a setting for it (one more thing to get wrong for a way out).
- **D431 The workspace agent reads the pull requests open to a tile (2026-12-27).** The owner: "It can't see that tiles have PRs open to them, its
  research agents should be able to view and browse tile PR contents." `GET /code/prs?target=`, `/code/pr` and `/code/pr/series` join the delegation cap as
  reads of the tile in `?target=`, logged like a code read; filing, commenting and deciding stay on the never-list, and so does every read without a target.
  - The conversation sees that there are some: a count on the map's rows, the newest twenty by title in a tile's standing. What one says and changes is
    code, so research reads it (`pr_list`, `pr_read`: overview, a file's diff, the thread, in pieces), under the bounds of its file reads.
  - Who filed one or wrote in its thread may be a tile this conversation can't see: "another tile", as a bound provider is; one it can see taints it.
  - The map is read at nearly every tool call, so open counts are kept per tile: one listing of `data/prs`, and a tile's metas only after a write.
  - A series is somebody's text: hunks are counted off by their headers, and a header that promises more lines than it has hides no file after it.
  Rejected: PR tools in the conversation itself (it keeps out of code, and the text is another tile's), an agent that comments or merges (a tile agent
  does, in the tile, where its person reviews), delegating `/code/prs/summary` (the map says it).
- **D432 A compaction says what it came to, and is taken back by its flags, newest first (2026-12-27).** The owner: "on the compaction message show a line
  'N tokens -> M tokens' and in that line also an 'undo' button which allows the user to explictitly resume the previous un-compacted conversation".
  - A compaction rewrites no message, so an undo clears the flags its step names (`foldedIds`, `maskedIds`), and puts back the summary kept beside its own
    (`summaries.prior`) and the one-time note: the next request is, byte for byte, what it would have been, with what was said since after it.
  - Only the newest that stands can be undone, since its summary merged the one before; undone, the one before is the newest. The server says which
    and whether it fits (the view's `undo`): over its budget, or the model's window, the conversation would be folded again before its next call.
  - `POST /runs/{id}/compact {"undo": step}` is a row of the run's inbox, taken when no turn runs and before one begins. Its reason is `idle`, so an older
    backend does nothing with it. The idle rule takes an undo for a judgement: it stays undone until something is added and the conversation rests again.
  - The figures are the provider's. A message's cost is read from how the run's own counts grew between turns (`compact_measure.go`), and the first call
    after it puts the counted figure on the line. The token estimate was 20 to 66% off: some providers leave earlier reasoning out of their count, and the
    instructions' row, folded with the rest, is sent on all the same (it no longer counts toward an idle compaction being worth its call, D317).
  - The undone summary leaves `recall`'s index and "Show the summary"; its row stays, for the trace of the calls it was in.
  Rejected: a copy of the conversation from before (it loses what was said since), deleting the summary (the trace names it), a confirmation (Summarise
  now reverses it), one ratio over the estimate (wrong where reasoning isn't counted), a boxed notice in the app (the heaviest thing on the screen for
  the quietest).
- **D433 Highlighted words: the runtime finds them, a renderer paints them (2026-12-28).** The owner: "one tile I have has a usecase for rendering
  highlighted text, seems not easy today" — its builder drew marked messages in a canvas. `highlights` on `text`, `markdown` and, since it draws the same
  words, `message`; soft, so a tile uses it at once and an older app shows plain words.
  - A highlight is given by its words. That is what a search and a model's quote have, it survives an edit of the text, and markdown has no other way: a
    position in the source is none in what is shown. Plain text takes `start` and `end` too. Found once, in the runtime (`rt-highlights.js`), so the web
    preview and the app can't differ; the wire has places (`marks`) and tokens (`mark`), never a pattern to look for.
  - Blanks and capitals don't count and a match goes across bold, links and paragraphs: a quote is given back with other line ends than it was read with.
  - A tone's tint is stronger than a badge's (24 % by day, 32 % by night), and the words on it always have the text colour, so a muted line's mark is
    read as well. A link in one keeps its underline, not its blue, which held only on tints too faint to notice.
  - A tap needs an `id` and a listener, and only then are the words underlined: what looks like a button is one.
  Rejected: `==words==` in the markdown source (it changes what `a == b` means in every document there is), colours beyond the tones, finding the words
  in the app (a second matcher to keep equal to the first).
- **D434 Tab groups: one tab that unfolds in place; where a drop goes is what is shown (2026-12-28).** The owner: "allow putting a tab on top of another
  tab to group them (middle 75%), when dragging tabs in-between show re-order preview; When a tab group is created prompt for a tab group name, show the
  groupped tab with a different icon; Allow tab groups to be added to sidebar too".
  - The groups are the person's, `side.tabGroups`: `side` is the one key every shell keeps whole, and `tabOrder` keeps a group's tabs side by side, so an
    older shell shows the same strip without them. A group's own order is its list, and it stands where its first tab does.
  - What the pointer is on is judged by the tabs as they stand at rest, not as the preview moved them: a preview that moved its own targets would flicker.
    The strip accepts on `dragenter` too, since the preview brings another tab under the pointer and a quick drop was refused there.
  - A tab over its own group's tabs, and a group over anything, only changes the order: halves in place of edges. No groups in groups.
  - The far edge of a group's last tab is inside it, the near edge of the next one outside: both can be reached without a dead spot.
  - Closing a tab keeps its place in the group, as closing a screen keeps the screen (D405). A group goes with its last tab, or by Ungroup.
  - In the sidebar only when put there. It lists its screens in place of Mine, by section as a folder does; its name folds it, as every bracket's does,
    and a button opens it. A folder's own item for a screen stands beside that: both were asked for.
  Rejected: a second row of tabs for the group in front (a row of height for all), folding a group when another tab is picked (the tabs would move under the
  pointer), a count on it (the owner took those out as noise), tab groups for an organisation (its screens are shared, how one keeps them isn't).
- **D435 An icon is an emoji, picked in xbind's own picker and drawn in one font token (2026-12-28).** The owner: "allow setting tab group (and tab) icons -
  emoji picker probably, maybe pick some toned down emoji font? (I can also choose one just show some options)". A screen's emoji was typed into a text
  field, with a hint at the system's picker.
  - `/vendor/bx-emoji.js` is one pop-up for tabs, tab groups, folders and mobile screens: search by name and keyword, the recent ones, the keys. Its list
    (Unicode's, with CLDR's English keywords, 90 KB) loads on its first open and holds only what xbind takes as a screen's icon. Emoji 16.0, not the
    newest: a set older than the list draws boxes.
  - Every emoji beside a name is `.emo`, in `--bx-emoji-font` and `--bx-emoji-filter`: which set, and how loud, is one line of the theme.
  - A tab group keeps its own glyph beside its emoji, as a mobile screen does: an emoji alone would look like a screen's.
  - The shell loads the picker when it is asked for one: on an older xbind it asks in a text field, and nothing else of it depends on the file.
  - The set is OpenMoji's black one (the owner, of six on a page in the workspace's own tabs and sidebar: "Let's use OpenMoji black"): line drawings in
    the text's colour, as the drawn glyphs are. Cut to the picker's list (0.42 of 0.53 MB), fetched by the first emoji drawn. CC BY-SA 4.0: the copy is
    changed, says so, and stays under it; it is a file beside the code, not part of it.
  - It has rules of its own for joined emoji. U+FE0F makes a browser take the system's colour font over the one asked for (365 of 1,906 in Chromium), and
    without it OpenMoji's own font drew 146 joined ones as two. All of the list was drawn in Chromium, Firefox and WebKitGTK to see it.
  - Flags are the system's: in that set all of them are one empty frame. So are "new", which is blank, and the black flag, which the regions' build on.
  Rejected: xbin's own drawn glyphs as icons (a few dozen, and a screen's icon is one emoji to xbind and the app), a picker of a library's (a dependency
  with its own look).
- **D436 Pinned tabs, and a top bar with the room for them (2026-12-28).** The owner: "All tabs in the tab bar: Add support for pinning tabs which just shows
  the tab icon (like pinning browser tabs); Tabs bar: Collapse 'Settings/Docs/Sign out' into a dropdown menu, 'Workspace Agent' - give it some
  agent-looking icon and shorter name to just 'Workspace'; … remove the 'WORKSPACE' label, that just eats space in the bar."
  - Pinned is `side.pinnedTabs`, or a group's own `pinned`; they are drawn first and the saved order has them first, for a shell that knows no pins. As in a
    browser a pinned tab is in no group, has no ×, and a drag stops where the pinned end: crossing it by accident would undo the pin.
  - Without an icon of its own a pinned tab shows a letter: its layout's glyph would be the same on most of them.
  - The agent's glyph is the pointer on the agent tile's icon, everywhere an agent is named, not on this button alone: two marks for one thing would be
    worse than the old one. No robot, no sparkle (D184).
  - Before setup an admin's button says what it does, "Set up agent". A root page's own name for its shell stays; "workspace" was the scaffold's.
  Rejected: an avatar with initials for the menu (one more coloured thing), pinning by dragging to the front (nothing would say it had happened).
- **D437 A tile pinned in the top bar is a window of the shell's, over the tabs (2026-12-28).** The owner: "allow dragging tiles onto the top bar, a tile
  'pinned' in the top bar when clicked opens as a pop-up window above whatever tab is currently open (above the tab, not in the tab), which can be used to
  have few favourite tiles always on-hand".
  - The list is the person's, `side.pins`, with where each window was put: `side` is the one key every shell keeps whole. Which windows are open isn't
    kept, as a pop-out's isn't: a pin is a click away, and a page shouldn't load tiles nobody asked for.
  - Hiding keeps the page and ✕ drops it. The pin is the way to put it aside, so the window has no Minimize of its own.
  - A window dragged onto the bar: over the bar its drag is as if cancelled, so the screen shows what letting go does, nothing. One hook in the canvas
    (`dragCard`) for its five drags, not a sixth kind of drag. A float that stands over the bar is dragged off it before the bar takes it.
  - The place shown is under the pointer. The pins stand against the chips, so those before the place give way to the left.
  - Over a tab's terminal windows too: they start at a z-index of 2000, over all else of the shell's, and a favourite that opens under one isn't at hand.
    Until one is pressed or opened: the person's last word wins. A terminal that comes back by itself with its tab isn't that.
  - The pin of a covered window brings it to the front. Hidden, it would look as if the click did nothing.
  - A second one opens beside the first: under their pins, 30 px apart, one would lie on the other.
  - The tabs keep 240 px before the pins do, and nothing pushes the chips out; an end with more past it fades.
  - A window put aside, a minimized one too (D397), is out of view and not only undrawn: its page goes on, and one that marks what it shows as read (an
    agent's conversation) can't know otherwise. Behind a maximized window a page still counts as in view: only Chromium could tell, and not surely.
  - No terminal and no agent panel: the tile's window on a screen has those, and Open on this screen is in the menu.
  Rejected: a window on the screen, floating (it would be in that tab's layout, and gone in the next); a panel hung under the pin that closes at a click
  elsewhere (it couldn't be used beside the tab); a screen of favourites (what the owner has, and it takes them off the tab they are in).
- **D438 Notifications: seen for certain, or not in the way (2026-12-28).** The owner: "make 'mark as read' on non-quite notifications only happen if the user
  dismisses the notification pop-up in the webui explicitly … generally allow non-quitet notifications to self-dismiss but only when the action was done …
  Dismiss on iphone should be separate from dismiss on web. The heuristic should be 'User WILL see important stuff, user will not be bothered much with
  un-important stuff'". The rest of it stands at the top of `plans/notification-attention.md`. Amends D347, D391, D423.
  - Two kinds. A quiet one says something finished and goes when it is looked at, or in a week; it reaches the phone now, without a sound. Any other
    stands until its sender says it is done or the person puts it away. Opening it, being at its place, a tile's `read` end nothing.
  - A row's `state` is answered as the surface that asks has it (`dismissed` where it was put away, `unread` where it still stands), with `away` beside it.
    So the shipped app and an older panel, which know only states, draw and count right, and no client has a rule of its own to get wrong.
  - Put away on the web clears no phone. A quiet one read on the web does: that is for both, and a day of "Agent finished" already seen at the desk would
    stand on the lock screen.
  - A dismissal says which send it was about (`seen`): a phone that was offline tells hours later, and what was sent again since is something else.
  - xbind's own end where the thing is done, by whoever does it. A job's failures are one row, not one a run: hourly ones would stand 24 to the day.
  - What waits is never made quiet by a budget, a tile's neither: the busiest hour is when a question is missed. The flood bound and the person's cap hold.
  - What was put away isn't told again for the same thing: the workspace agent's request read once more by a later op stays away. A session's own
    `notify_user` is its turn's end, a quiet one too: "All 5 passed" and "Agent finished" were two pushes for one finish. A run its person stopped is quiet.
  - The `hint` is for who writes the tile: the send's answer, and the last stored one in `GET /tile-status` (`notifyHint`: `tile_status`, `bx status`), with
    no person, title or time in it. A route of its own would have said when somebody was notified.
  - Rows from before are read by the rules of then as they are decoded: a read one stays over, an old "Agent finished" is quiet. Nothing is walked.
  - A picture never costs the notification: what can't be used is left out, and the sender is told in `hint`. xbind decodes PNG and JPEG and keeps its own
    128 px; no WebP (D416: there is no decoder of it in the daemon). The phone's extension has no session, so its link is a random token for a day.
  - `NotifyFinished`, `NotifyNeeds`, `NotifyKnow`, `NotifyDone`, in Go and in a page: the sender says what it asks of the person, the level follows.
  - `NotifyWaiting`: a tile says everything that waits right now, and xbind works out what is new and what is over. Real models that built a tile with
    NotifyNeeds paired every end in one build of seven, while their daily check knew the whole truth each time. It takes the function, not a list: one
    built before its turn could bring back what was settled meanwhile. Who was told is kept beside the rows, not in them: a row put away is deleted in a
    month, and the thing isn't new. Its buttons stay those a person was shown, so a press answers what they read. New entries have a bucket of their own
    (100 at once): a morning's check finds many, and past it they wait for the next call, never quiet. A backend's alone: a page knows one person's part.
    A person's partition has lists of its own, or the global instance's, which sees no partition's data, would end them.
  - And declared once: `Waits(list, function)` before `Serve`, which asks the function after every request that isn't a GET and every minute, and sends
    what differs. With `NotifyWaiting` alone the models built the right list and then forgot the call: of 12 tiles for contracts with a deadline, 6 told
    and ended everything right, 2 had the list right and said it in the daily check alone, 3 went back to `NotifyNeeds` by hand, all wrong. So the call is
    the SDK's, `NotifyNeeds` left AGENTS.md, and `NotifyWaiting` stays for what no request changes. The function's own error ends nobody's.
  - A scheduled job's run is told what earlier ones told and never said done, not whether its person put it away: a sender doesn't learn that.
  - On the web what stands is whole for eight seconds, then a line: six whole ones would cover the work they are about. Three at most, "N more" opens the
    list. Its pop-up is held back only while the exact thing it links to can be seen (not its tile, not a window under another): a tile left open all day
    would have hidden everything it sends. They hang one title bar below the top bar, beside the dock and beside a pinned tile's window, never over either:
    the first cut covered the dock's Approvals, which is where such a thing is answered. A press is ignored for 350 ms after a line comes or goes.
  - The agent template: each of its notifications ends by something that came about, never by the absence of a sign. A schedule's failures are one. A
    person's `needs` is important unless the model says less, and no budget of the agent's makes it quiet. A chat's turn that ended unseen is told, quiet:
    that is the "running in the background has finished" of the owner's words. `notify_user` ends what it told with `key` and `done`, in a later run too;
    the person does it on the call's card. The rule is one sentence, `push.NotifyRule`, in every prompt and doc, and a test compares them.
  - The phone keeps a book of the alerts it was handed, since iOS tells of one alone of a stack cleared together: one missing twice, four seconds apart, was
    put away, and every doubt (a week old, a new install, summaries, notifications switched off) leaves the row standing. An alert never carries a badge of
    0: with a number on the icon that empties Notification Center, itself included; `setBadgeCount(0)` doesn't (both seen on iOS 27).
  - A person's picture is a communication notification (their face, xbin's mark on it); a tile's icon is an attachment at the alert's end, for a tile is
    nobody who writes. The simulator draws no thumbnail for it on the closed alert; whether a phone does is still to be seen.
  Rejected: one `dismissed` for both surfaces with a list of exceptions, a dismissal by time instead of `count` (two clocks), a 400 for a bad picture (a
  sender's broken avatar would lose the message), the workspace's address in the push (the app has it).
- **D439 The start screen: one grid by its pane, one start at a time (2026-12-28).** The owner: "Tile terminal/agent 'Start a session in ..' screen is a bit
  jank, can overflow etc, the agent tile list should arrange more neatly and be more responsive." In the default window with five agents 181 px of it lay
  above what scrolls, Bash and the first agent among them, and the hand-off's "not your words" line too. `web/frame-start.js`, words in `web/start-cells.js`.
  - Every size is asked of the pane (container queries), never of the window: a split window's pane is as narrow as a small window. It starts at its top and
    has no sideways scroll at all; what doesn't fit a line is cut there and whole in its title.
  - What one came for is first: heading, grid, then notices, recent sessions, jobs. The notices stood above and filled a small window alone; the status bar
    says both of them as well.
  - A cell has only what tells it from its neighbours. "coding agent" is gone, and so are "in a VM" and the target: they are one answer for the whole tile, so
    they stand once beside the heading (the switch, "target: main") and in every cell's title. On the cells they pushed out the word that differs. Where
    nothing differs a cell is its name.
  - Two columns from 800 px, not from about 700 as asked: at 720 a recent title had 124 px where one column gives it 349, so a wider window told less. The
    right column has the larger share; the agent and the turns are columns only while the title keeps about 260 px. There are two columns there whatever the
    right one turns out to hold: an empty history that arrived made three cells a row four, under the pointer.
  - "last" is on the line of the cell's fact, which gives way to it. On the name's line it cut the name of the cell that is pressed most.
  - One primary button per view is the status bar's: the notices' buttons are plain. The warning colour is for files that changed, a failed deploy, a branch to
    resume on; "paused, no changes" waits for nobody.
  - Opened by the person, the window has the keyboard on the cell started last where it is in sight, else on Bash (nothing scrolls by itself). Not when it
    restores itself, not for the hand-off, not while they type somewhere; a key held down since before starts nothing.
  - What isn't offered is a cell, last, `aria-disabled`: the arrows and a screen reader reach it and its reason. xbind's sentences have short forms in the page,
    and a test compares them with the Go source; one it doesn't know is shown as it is, cut.
  - One start at a time in a window (`begin`): between the click and the tab stands xbind's word on the home and perhaps the person's, and a double click was
    two sessions. The `+` menu keeps to it; what a program starts (a session's Restart, `/clear`) doesn't. The hand-off keeps its words until the session is there.
    A start has its pane: the mark is there alone, and the session opens there wherever the focus went. It is dropped, and its question with it, by Not now and
    by closing the window (`dropStart`), unless the question is already before the person.
  - The listing: a failure is kept by nobody, and it is asked again when a session of the tile starts or ends and when a sign-in changes on the page, what is
    shown staying meanwhile (it was asked once for the page's life). Loading is grey cells; the jobs' table comes last and draws nothing until it has something.
  - The hand-off lies over the panes and the logs dock, and its line is outside what scrolls, not sticky in it: no length of the draft and no size of the window takes it away. Its cells don't take the
    focus when it opens: a page asked for it, and Enter would start. What it covers is `inert`: the focus stayed on a covered Bash, and Enter started it unseen.
    A narrow window's side panel lies over the panes: it is shut for the hand-off, and while one is opened later the hand-off waits whole, line and cells.
  - A cell is data and what it does a function: one that leads to a step of its own draws it in `startBody`'s place.
  Rejected: `justify-content: safe center` alone (reachable, still one ragged cell a row), the cells' own widths with a minimum (four cut cells in the default
  window), hiding what isn't offered (people ask where it went), a guard in `_startKind` (a program may start two at once), raising the hand-off over the side panel (its
  tool would then do nothing one sees). The app's own screen stays.
- **D440 A page's token asks the level again; what a session mints ends with it (2026-12-28).** Found while the multi-tile agent was researched; none of it hangs on
  that plan. All ran before it was mended.
  - *A renewal asks what the first mint asked.* D93 bound a page's token to the sign-in, so that a sign-out ends it. A level that is taken away ends no sign-in, and the
    renewal asked nothing else: a page left open stayed the tile in that person's name for up to 30 days. `frameTokenOf` asks `CanReadTile` for the person behind the token,
    and so does the token put into the tile's own document, which a page can fetch as well. In `legacy` a page's own static files still pass (as before): they end with its token.
  - *A session's token mints for the session, not for its person.* Its generation is `x.<TermRef>`, live while that terminal token is; one without a person carries the owner
    token's hash too, so a rotation still ends it. `u.` and `t.` were alive for as long as the person's credentials were. An asset token and a path ticket follow their page's.
    A page that holds a `u.` token from before renews nothing (401): the session it came from is over since the restart.
  - *The shell's page is asked no level.* It is every signed-in person's (`isChrome`). Refused, a shell left open while its person's levels were narrowed answered every
    `xbin.fetch` with 401 a quarter of an hour later and lost the layouts they saved (the review; ran). An `xbin.window` sub-path asks its tile, for the renewal and for a login.
  - *What stays open is asked again* (`whileItStands`, `Auth.Still`): every request runs under a context that ends when its credential doesn't stand any more, looked at once a
    minute; the proxy, the event socket and a terminal's socket end with it. A socket outlived "sign out everywhere", a stolen laptop's shell among them. The credential's
    generation is asked, never the token's age: a page's token lives 15 minutes and its socket longer. A person's running session isn't ended, only who sits at it.
  - *Ending a session has one rule*, `MayKill`, on both routes: an admin; the person in their own login whatever level is left, since it is their process and it runs on
    otherwise; a tile's credential by the drive rule. `CanTouch` compared persons only and is gone.
  - *Which rules an agent reads is a fact of its CLI* (`Provider.Docs`), and an `AGENTS.md` it doesn't read is named by xbind's tool server: the one road every one of them shows
    its model (run: all four). Claude Code's own setting makes it read a tile's `AGENTS.md` beside the root's `CLAUDE.md`; it stands above the person's file, which has two ways
    to switch it off, and a Claude Code too old for it is opened without.
    Asked of a real model (deepseek flash, two tasks each with OpenCode and Codex): with the note opening that file was the first thing done, 4 of 4; without it 0 of 4, and one of
    the four came upon it halfway.
  - *`xbin.Serve` returns when what it was answering is over.* `http.Server.Serve` returns as soon as a shutdown begins, and the process went with it: eight POSTs on their way, one
    save, eight 502s. A client's event stream is ended at once (a GET that asks for one: `EventSource` always says so), or a page would listen to the old generation for the 25 s it
    never did before; other GETs after 5 s, POSTs never. AgTT's engine hands its lock over after that, so its successor finds in the db what the last requests wrote.
  - *Whose account an id names is asked in one place* (`users.Since`, `users.ActiveSince`). Five closures did it by hand, and two read `u.Created` before asking whether there was
    a `u`: with the person deleted, the inbox's own question panicked. A browser pass that deletes a member found it (their agent's change set waited its grace on a timer, where nothing
    recovers, so xbind went down); the same line cut a deletion short and left a tile's waiting list unanswered for good. A search by types over every `v, ok := f()` with a pointer found
    no third. Not done: a `recover` around timers. Half of them hold a lock without a `defer`, and an xbind that hangs is worse than one that restarts.
  - *A version is started with what its own code declares* (`deploystart.go`). A save gives the registry the new `scope.json`, makes its resources, then starts. A
    pinned deployment had it the other way round: the record moves at the swap (D119e), so while B started every declaration was A's, and a B with one more database died of
    `KeyError: XBIN_RES_…` at every try. The runner's `Prepare` makes what B declares (volumes mounted) before anything of A is touched, B's env is its view's, and
    B's backend is told apart by its token (`Principal.CodeRoot`), so A, the pages and other tiles see A's set until the swap, a changed type too. Same names, same scope key, `uses`
    needed, other scopes' grants asked for. Why not declare B's names for everybody while it starts: a name with another type can't be both, and a failed start would have to be taken back.
    A record that moves before the start (what a pause does) would serve B's roles and pages with A's process.
    An imported tile's first `scope.json` needs the registry to know the scope before it can hold a data key: `NextScopes`, an empty scope for the length of the start.
    The same reading gave three more: 05-model §6 promises that a save can't strip a pinned deployment, and the union of `uses` was then filtered by the work tree's alone (`CodeUses`);
    a roll back to a removed resource; a cron or bus only `dev` declares was looked up in the primary's set.
    The review showed four ways a start that fails still hurt A, all mended:
    - *a type that takes the volume* (a blob that becomes a directory, for good by the volume rule of 2026-11-27; a container store that becomes anything else, whose view is mounted
      anew) is refused before anything mounts, with the advice to take a new name. It never started beside a running A before, so nobody loses a way. Rejected: undoing the record after a failed
      start (B's backend may have written there, which is what the rule is about), and stopping A first (a start that fails would be an outage);
    - *what B registers* on a cron or bus only it declares waits in memory for the end of its start (`startregs.go`): stored at the swap, forgotten otherwise. Rejected: a check at each tick of
      whether the running code declares the job's resource. It silences jobs of today whose resource was removed long ago, and A's own job of the same name was overwritten all the same;
    - *the hold and the seal* asked the work tree's `uses`: a backend wrote on with the vault sealed, or failed its start and stayed down. They ask the running code's too (`usedBy`).
    Left: a job on a resource both declare counts at once, as after a failed save. Left for the owner: a save that deletes `scope.json` takes a paused version's resources at once, because whether a
    directory is a scope is the work tree's word (08-data §6.6, `TestPinnedPrimarySurvivesMissingManifest`); an imported tile's version decides for itself since this point.
  - *Each version has the tile's memory limit for itself* (`runner/leafroom.go`). Old and new share one cgroup leaf, and its `memory.max` was one version's: with more than half of it
    in use, a save on a host without swap ended one of them or both (ran, on a real xbind: the held POST a 502, the new one "exited before it listened"). Now the leaf's cap is the sum over
    the versions that live in it, written before one joins and after one is gone, in the two places every version passes, so no way of ending needs a case of its own. A sum and
    not "twice": a lowered limit is the new version's alone, a raise is everyone's, and a third version that comes while two still answer (25 s, since `Serve` waits) has its room.
    Three at most, or a tile could take many times its limit by saving itself. A VM's leaf keeps its two when alone.
    The sum never leaves the runner: Runtime, `bx status`, the limits page, a kill's words and alert name the tile's own number. While it was one number for both, a new version too
    large for the limit was killed at its start and the old one stayed; with room it would have taken over and died with the old one gone. So one that holds more than the limit before
    it answers is refused while the old one serves, only where that is certain (its processes' private memory, no swap). It is told as a kill is, to the approvers, and a raise starts
    it: without a kill there was no alert, and nothing that tried again. With nobody serving it is started: a refusal kept the tile down until the next save (the review; ran).
    A version's place in the leaf's books is its own, not its socket's path: a person's partition that is stopped and asked for again counted from g1 once more while the old g1 still
    ended, and kept twice its limit for good. Numbers now go on while xbind runs (`nextGen`), since the socket was shared as well: the old one's end removed it under the new one, and
    55 of 64 calls at once got a 502 (ran, on a real xbind; older than this decision).
    `pids.max` stays shared: nobody met it, and a fork bomb's ceiling is not to double by itself.
    Rejected: a cgroup for each version under the leaf (exact, but every reader of a leaf's processes, the kill route and the sweep would change), ending the oldest version when a
    third starts (its answers are lost on tiles with room to spare), lowering the cap by `memory.high` first (D306), judging a new version by the leaf's memory less the old one's
    (page cache and shared pages belong to nobody: only `Pss_Anon` is a version's own).
  Rejected: ending a person's running sessions when their level sinks (docs/overview/09-terminals.md says they live on; a change of its own), a level check on every call of a page
  (each request, for the last 15 minutes), the workspace's 79 KB in Codex's and OpenCode's context by configuration (Codex cuts at 32 KB; a pointer costs a sentence), a `CLAUDE.md` written
  into people's tiles.
- **D441 A session can have several tiles (2026-12-28).** The multi-tile agent, as the owner decided it: "direct mounts", live "at end of agent turn", "on all tiles a given person can edit", "bound to a
  user who spawned them, and opening them requires that that user has edit access to the related tiles". plans/multi-tile-agent.md is the whole of it.
  - *An ordinary session with more tiles*, not a new thing beside sessions: `kind` and `cwd` stay, `tiles` is added. The tile it starts in stands for it wherever one tile has to; each tile has to pass
    whatever admits, any tile matches whatever ends.
  - *One token for each tile*, each acting as its tile as today, and all of them known as the session's. A principal that is a set has no answer at about 200 places (whose grant, whose vault, `X-XBin-From`).
  - *A tile nested in a session's own directory that was set apart* (an owner of its own, or `none` for this person) is masked now, in sessions on one tile too, and isn't read through the outer one's path
    (`broker/codeapart.go`): D257's "known and left (3)" no longer holds for those (2026-12-29). For the others it does: they are the outer tile's own pages and builds.
  - *It is its person's alone.* No admin's pass, no other session's token, not even one on its first tile: a shell there could drive an agent that writes all the others.
  - *What is said around going live is said in one tile's order, and is so* (2026-12-29): a tile that fails has its pages reloaded right before its `build-error`, since a `reload` ends a failure for whoever shows one;
    what a question in the middle of a turn let go of is a build that `tile_build` waits for; the let-go that is done last tells the agent. A build now of one tile said its failure before the `reload`, in
    any session: the same code does both now. A page whose event socket was closed gets the reloads it missed, by
    their number (`/ws/events?reloads=`). Rejected: the same `build-error` twice, before and after the reload (a retry's countdown is lost, and who counts them counts two); every page reloading after every
    reconnect (each time a laptop wakes); a queue without a bound for a page that doesn't read.
  - *The changed tiles take over together*: one wait before a new version is installed. With today's release each tile switches when its own build is done, and the first meets the last one's old version for as
    long as the slowest build takes. And one wait before that, compiled and not started (2026-12-29): a new version that changed its stored data as it started had its old version answer 44 of 120 requests with an
    error beside a tile that took 4 s. Now that lasts for the slowest start, as one tile's lasts for its own.
  - *What takes over together is one change, whole* (2026-12-29): a version whose tile has changed since its build began never counts as ready; a start that fails is tried once more after the others took over, before
    anybody hears of it (two tiles that are right together, one of which asks the other's new version as it starts, always failed first and were live 10 s later); a tile the next turn writes already goes with that turn.
    Where the tiles don't fit twice into what memory is free they take over one after the other: twenty of 176 MiB in 5.5 GiB had the kernel end xbind 1.3 s after the prompt. And the kernel ends a sandbox first whatever
    happens (`oom_score_adj` 250 above xbind's; 300 would put a browser level with its own pages, 500 a tile sandbox's agent with its commands). Rejected: a reserve for the second versions, which most machines would
    hold for nothing; a bound on how many tiles a session changes at once.
  - *A replaced version is told to stop once it has answered* (2026-12-29), ten seconds after its 250 ms at most, by the proxy's own count of the requests that can't be sent again. The documents ask a backend to finish them
    itself; one that ends at once lost 34 of 344 answers of 300 ms over 40 saves, and none of 297 since.
  - *A changed tile that isn't running is built and started too* (2026-12-29), and nobody waits for it: else its new code is first tried by whoever opens it next, and an agent that has ended its turn never hears
    that it doesn't build. It costs a start that wasn't asked for; the idle stop takes it down again. In a session on one tile it starts with its next request, as always.
  - *More tiles, or another sign-in, during a turn wait at xbind* (2026-12-29; `when: "idle"`), not in the page that asked: a closed window lost it, and what others wrote in between went into a session about to end.
    The one that takes over keeps the tab, the place and what was held. Where it starts in a fresh home its agent is told the conversation as text. Rejected: carrying the coding agent's own store of it over, which is
    a file of a home that other people's tiles must not reach.
  - *The agent is told to leave in place what the old versions read* (2026-12-29), in the note of a session on several tiles and in the workspace's guide. A new version that replaces a table as it starts breaks the
    old one until the switch, here for as long as the slowest start: 4 of 28,017 requests in a run with a real model. "Add, don't replace" was read and reasoned past ("SQLite can't alter a column's type"), "a column that
    changes its type is a new column" was followed. Rejected: holding every request from a version's start to the switch, which each save on each tile would pay for.
  - *A save is an exchange, not a compare and a replace* (2026-12-29; `sdk/savefile`, so that Go tiles have it): what lay there is looked at after it was taken, and put back when it isn't what was read. The same for
    what xbind writes into the workspace's `xbin.json`, which is refused while that file doesn't parse. Rejected: locks, which no editor and no `git` asks for.
  - *A stop ends what is on its way* (2026-12-29): a state counts its stops, and what was taken before one is neither started nor installed. A disabled tile that was compiling ran until it was idle. A restart or a
    deploy that was asked for goes on after a stop that only stopped.
  - *A start shows its whole brief at once, up to 16,000 characters* (2026-12-29), with its length under the box, on the web and in the app. A sheet showed the first 4,000 of any text and held Start until "Show all"
    was pressed. The three briefs a real model wrote for six tiles had 6,800 to 8,200, so each took two presses. The box scrolls either way, and xbind still allows only the whole length (D252). Messages and bodies
    keep the 4,000. Rejected: counting only what the tiles' rows don't say again, which the first version did (the rest was too long as well).
  - *The workspace agent hears of a turn when what it saved has settled*, two minutes at most: it told its person "done" of tiles that were still being built.
  - Rejected by the owner: copies of the tiles, with a trial and a merge (two versions of the plan; four prototypes said it works). What they were for, other people's saves not waiting and new and old never meeting
    in front of users, is what one tile lives with today, and the wait above takes the second down to milliseconds.
- **D442 A session file is looked at as what it is, and a stranger's file is read where it can reach nothing (2026-12-29).** The owner: "in file list add the ability to preview .xlsx", "make sure
  .pdf/.docx/.png etc etc previews also work", "any format parsers run either client side (in wasm if easier) or in a sandbox server side, don't use non-memory-safe parsers". builtin-templates/agent: `file-view.js`,
  `sheet-*.js`, `pages-view.js`, `file-pane.js`, `model/{file-views,sheet}.js`; `_backend/{sheet_*,docproc*,drawn_http,files_pages,pages_draw,docs_docx_*,docs_pptx_*}.go`; API-documents.md §Files looked at.
  - *A grid, not a picture of one.* The snapshot `sheet_write` draws has 120 rows of 30 columns on white. A workbook somebody sends has thousands and is scrolled, so the page draws the rows in sight and asks for
    them by the page, from a layout it has from the start: nothing moves while it loads. Colours are the file's where a cell has a fill, and made to read on the page's own paper where it has none.
  - *A reader of our own for the cells, excelize for the colours and for writing.* excelize holds a sheet as a tree: 100,000 rows of ten took it 8.5 s and 600 MB, and a 17 MB workbook was past its limits. Streamed
    into a flat list it is 1 s and 50 MB. Number formats are ours too (`sheet_format.go`): excelize has no section for a zero (every accounting sheet), no condition, no billions, one scientific format, and no 1904. 104
    workbooks with LibreOffice's answers (740,138 cells) differ in 49, all on purpose: 40 short dates, which are year-month-day for everybody, whole numbers without a format, which keep their digits, and four of other kinds.
  - *A calculator of our own, which would rather say nothing* (`sheet_calc*.go`). excelize's was wrong for everyday formulas (ROUNDDOWN(10,2) is 9.99, SUMPRODUCT with a condition takes the first row alone), and since D201
    `doc_read` told the model its answers as the sheet's. A missing result is a small loss, a wrong one is believed: so there is one only where it is certainly Excel's, and a formula that reads a cell without one has
    none. TODAY and what counts on it is what it comes to now, not on the day the file was saved. The grid, `doc_read` and `sheet_write` say the same. `sheet_write` also stores the results (`sheet_store.go`): Apple's viewer, which is the app's, calculates nothing, and showed every total of a workbook of
    ours as an empty cell.
  - *A change leaves nothing in a workbook that isn't so* (`sheet_write*.go`). excelize writes a cell and leaves the rest: a formula's old result beside its new inputs, a renamed sheet's old name in every
    formula and chart, a style in place of the one a cell had. A preview that calculates nothing shows all of that as the truth. So a stored result stays only where nothing it counts on has changed, a name
    is changed in every part that has it, and a formula with a mistake is named to the model instead of being written in silence. excelize still writes the cells; what it doesn't do is done on the package's
    parts, and a workbook that doesn't open afterwards isn't stored.
  - *A process for each document.* The readers are memory-safe (Go; PDFium only as WebAssembly), and the tile's sandbox is around them. It wasn't enough: formulas that wait for each other 100,000 deep overflow Go's
    stack, which nothing catches, and `doc_read` of such a workbook ended the backend with everybody's conversations (since D201). So the backend starts itself again for a document: no environment, no file, no
    connection, no program, nothing executable, two minutes of processor time, the memory its size asks for out of a gigabyte that all of them share (`docroom.go`: whose turn it is), and an end. It starts in 10 ms. A PDF stays
    in the backend: WebAssembly is that sandbox already, and compiling PDFium takes two seconds. So do PNG, JPEG and GIF, which Go's own library decodes, their size looked at first; BMP and WebP
    (golang.org/x/image) and TIFF are decoded in that process.
  - *A reader of our own for scans too* (`tiff_*.go`). golang.org/x/image has a TIFF's first page alone (a contract from an office scanner is all its pages in one file), shows a fax whose black is 0 as a
    negative, knows neither JPEG nor CMYK in one, and held a page in colour at 600 dpi three times over: one in ten was refused, as the garbage collector would have it. Unpacked row by row and made smaller as it
    comes, that page takes 180 MB, every time. About 550 files of other programs were compared with libtiff's and Pillow's pictures of them.
  - *A person goes first by ten seconds, not always.* People before tools without a bound starved the tools: with four people at large workbooks somebody nearly always waits, and an agent's change of one cell was
    refused after 40 s, again and again. Now it has its turn after 15. A workbook keeps its memory while somebody waits for another sheet of it: given back first, as it was, that click held up everybody else at the
    workbook, and giving up ended it for them. Calls of one step about one file run in the order the model wrote them (`actor_order.go`): side by side, totals were worked out before their figures were written.
  - *The filter is a list of the calls it keeps, not of those it gives up.* It was the other way round first, and a reviewer found what was missing in an hour (extended attributes, another process's priority, a
    pipe's owner, memory no limit counts). What spoke against it: a newer Go may need another call, in tiles whose source nobody touches for years. So the first document waits 15 ms for a try with a workbook of our
    own, and where that works without the filter alone, documents are read without it and the log says so; no stranger's file has a part in that. A kernel without filters gets the same: the code is memory-safe and the
    tile's sandbox (or VM) is there, and refusing would take `doc_read` away from it.
  - Rejected: readers in the browser (a phone would load 60 MB for the first page, and a second set of formats would have to agree with the agent's), pdf.js (the same, and 1.5 MB more to vendor), LibreOffice in the
    sandbox (C++, 700 MB, seconds a file), libheif as WebAssembly for the photos of an iPhone (LGPL, a megabyte: the owner's to say).
  - Known and left: a workbook's charts, pictures and comments are counted, not drawn; conditional formats and the colours of table styles aren't there; .xls, .doc, .ppt (which say what they are), OpenDocument and
    (but in Safari) HEIC have no view, nor have the rarer kinds of TIFF. Nothing finds words in a file: the browser's own search sees the rows that are drawn. A text in ISO 8859-2 or a DOS code page that doesn't say
    so is read as Windows'. In the large view of pictures, which is the chat kit's, black on nothing is dark on dark.
- **D443 xbind leaves its cgroup before it starts anything (2026-12-30).** The owner: "Tile limits with auto unseal - fix". Limits come from xbind's delegated cgroup, and the kernel enables no controller for the children of a
  cgroup with processes in it. The vault step started the volumes' gocryptfs there, the later cgroup step moved xbind alone, the write failed with EBUSY and nobody was told: every workspace that unseals by itself and has a
  file-backed resource ran without limits after each restart (found on the QA box in October, plans/partitions/records/I2.md bug 1). `own-cgroup` is now the first step after `privileges` (as the user it is delegated to, and
  before anything is started), `cgroup.New` says why when there are no limits, the log, `health.isolation.cgroupNote` and the admin console's Sandboxes tab repeat it, and the controllers are asked for one by one where the
  whole line is refused (a user manager that passes on no `cpu`). It switches limits on at an upgrade, hence the migration note.
  Rejected: moving every process of the base into `init` (in a desktop's or a tmux's scope that is somebody's shell; what is there before xbind starts isn't xbind's to move), and a soft start (a raise for whoever is above the
  limit at the first boot): what a tile held in the version before isn't known, and the alert's one click does it.
- **D444 What a sandbox is started with is what its spec names, and the init sees to it (2026-12-30).** Found while measuring what a backend costs: a backend held up to fourteen `/dev/net/tun`, none its own. `recvFD` took the TUN that a
  sandbox's init sends without `MSG_CMSG_CLOEXEC` (since the relay exists, v0.1.0), and the rule "xbind's descriptors are close-on-exec, Go's are" was the only thing between that and the next sandbox's program. The flag is there now; and
  because one forgotten flag, or a library's (gVisor's eventfd has none), would do it again, `dropForeign` closes in the init, before it starts anything, every descriptor above stderr that is neither close-on-exec nor named in the spec.
  Rejected: closing all but the named ones (Go's runtime in the init has its own, which are close-on-exec), and a list of what to close (the point is what nobody thought of).
- **D445 WebAssembly backends: planned, nothing built (2026-12-30).** The owner: "Next Plan (don't implement yet) a wasm backend/sandbox mode … ideally can have the same codebase as Namespace backend, but is waay lighter … targetting millions of
  'warm/tepid' backends per server". `plans/wasm-backends.md` with its parts in `plans/wasm/`: twelve studies with programs that run, ten reviews, three versions. What the plan holds to until he decides otherwise (its §6):
  - *Repairs first, without WebAssembly.* On a machine with huge pages for everybody they are a third of the 30 MB a tile with a database takes; the process that encrypts its volume is nearly half. Those off and the volumes lighter, one more person of a small tile costs 2.7 MB instead of 5.7. In a process of its own WebAssembly isn't lighter than that. The first version had promised it was, measured against a
    "today" that one setting changes; the second had 0.4 MB for an instance, measured with everybody copied from one prepared start, which a tile that reads whom it serves can't have (1.5 MB).
  - *WebAssembly for some thousands of warm people on one server and more*, and then to the end of step 3: a tile's people share a process, and a quiet one is kept only as the 64-byte pieces in which their memory differs from a fresh start (tens to hundreds of kilobytes, a million held in a prototype). A process for each tile, owners never together. The storage service, frames, one copy of Go's library for all tiles
    each wait for the number that calls for them.
  - *The same source, two builds.* The stock Go toolchain with an overlay, the SDK's own side, a driver at modernc's path. Nothing may ever work only in wasm. Rejected: WASI 0.3 and the component model (four times the time a request, no WebSocket), TinyGo (its ServeMux matches no pattern with a method and says nothing), 32-bit integers by default
    (`int` overflows in silence), the host's TLS in place of the guest's (a tile's own certificates and checks would be lost in silence).
  - *No instrumentation for preemption and no scheduler of our own*: a thread for each guest that runs, the kernel shares them out, nobody's request is ended for taking long.
  - *Found on the way*: a power cut can leave an encrypted SQLite database that doesn't open, today, above all one with a write-ahead log. Reading every unreadable block of a journal as empty, the cure that comes to mind, opens some with half a transaction in them; three blocks may (`plans/wasm/08-now.md`, 16 and 17).
- **D446 Step 0: what a running backend costs, and how many people fit (2026-12-31).** The owner: "Let's keep the plan, execute Step 0 for now": the eighteen repairs of `plans/wasm/08-now.md`, which need no WebAssembly. D446 and the entries behind it are what was decided on the way; the figures are in that page. This one: rows 1, 9, 11
    and 13. `internal/sandbox/hugepages_linux.go`, `reap_linux.go`; `internal/runner/light.go`, `parttable.go`, `partroom.go`, `partadmit.go`; `internal/boot/orphans.go`, `threads.go`.
  - **Huge pages are switched off in the sandbox's init, for ordinary backends only** (`Spec.NoHugePages`), in the form of Linux 6.18 that leaves them to a program that asks. Older kernels know only "none at all"; that is used only where the
    system gives them to everybody. The task had it on EINVAL always: on Ubuntu, whose kernels give them to who asks, it would have taken them from those and saved nothing. Rejected: in xbind (its VMs and terminals inherit it), a manifest key (a program asks for
    itself with one call).
  - **`GOMAXPROCS=16` whatever the CPU limit.** The task wanted Go's own reading of the cgroup to win under a lower limit. There is no such reading: a sandbox shows no cgroupfs, and Go took all 192 processors under a quota of two (tried). Backends have no CPU cap
    of ours either, only a weight. So 16 is never more than it was. A lower number at a lower quota was rejected: a raise at run time would not reach a program that runs. Tiles with a VM, containers or a GPU keep the server's number, as they keep huge pages.
  - **Children are waited for in Go's poller** (`sandbox.AwaitExit`, `sandbox.Wait`): `pidfd_open`, then a signal 0 through the handle that Go has from the child's birth, which shows that the number was still the child's when it was opened. `Process.WithHandle`'s descriptor
    can't be used itself: making it non-blocking changes what `waitid` answers to Go. Short confined runs keep their thread.
  - **PID 1's duty waits ten seconds before it reaps anybody.** It took every ended child, xbind's own too, and their exit statuses with them whenever it won the race; a waiter in the poller would lose it more often. It also freed an init's pid while newuidmap may still be given it (D257). Rejected: a
    list of xbind's own children (some thirty places start one).
  - **People's instances are weighed, on top of what got in before.** The task wanted at least 4 of a tile and 8 in all whatever the memory. As many as v0.3.111 let in (up to 32 and 128) still start whatever they take, or a tile of 150 MB a person that serves ten
    people on 4 GB today would serve six after the upgrade. The two numbers stay in the code for that alone.
  - **Past those, the memory must be free as well**, so that an upgrade doesn't fill a server whose memory VMs and terminals have. A sixteenth of it, 128 MB to 1 GB, is "short" (then program pages are what is dropped, and everything crawls), twice that is "enough": a start stops at enough,
    a shortage begins at short, so neither sets off the other.
  - **One more is reckoned at the average or at what nine of ten stay under**, not at the largest: one long conversation would turn everybody away. While nothing is known of a tile it is 96 MB, and one quiet instance goes for one start.
  - **A shortage stops nobody who would be back at once**: no open page (it reconnects), nothing called by a job in the last two minutes. An eviction for a start still may stop one with an open page, as before.
  - **An admin's number takes the memory's place, a tile manager's doesn't.** The task had both win. A manager may only lower, and a number of theirs, set while the tile was small, would have let it have the server's memory once it was large. It holds beside the memory or the admin's number.
    So any number of theirs is taken where no admin set one: a refusal above "what fits now" would have refused, on a busy day, what v0.3.111 took.
  - **`maxRunning` keeps its place in the API** and means, where no number is set, how many could run at once as things are now; `byMemory` tells which, `atMost` what was set. It is never 0 for want of room: pages and `bx` of before read 0 as "no cap". How many run now is told only to who sees
    the tile's totals.
  - **`/ws/events` subscribes before it answers the handshake** (found while testing: a test of it hung when the event it had just published was lost). The other way, a wait in the test, would have left the same gap to every page.
  - **A crowd starts a few at a time** (`startPlace`, found in the review). A start takes 12 MB on a small server and 0.1 to 0.2 s of a processor, because what sets the sandbox up is xbind's own program. With nothing but the memory of
    running instances to stop it, 170 people who came back to a server with 2 GB at the same moment had xbind itself ended by the kernel (80 with 1 GB; with 4 GB it went as far as 3.98 of 4.1). As many start at once as the memory that is to stay free carries at 16 MB each, eight for
    each processor at most, one tile's three quarters of that. Rejected: reckoning a start at 16 MB when it is let in, which turns away hundreds who have room a second later; a place that is kept until the backend is up, since a backend may call another before it listens; one queue for all, in which one
    tile whose backend hangs would hold up everybody's.
  - **When memory runs out a person's instance goes before anybody's tile** (`Spec.FirstToGo`, 500 above xbind's score, the others 250). They are let in while they are small, by the hundred; when they grow together, the largest sandbox was somebody else's ordinary tile. Rejected: a hard limit on
    the node of a tile's people, which would end what runs today where few people hold much.
  - **Whether an instance is quiet is asked again as it is stopped**, under the lock that hands it out.
  - **The server's figures have a limit for people only where a number is set.** "Room for so many more at 96 MB" as a limit called a server full at 81 of 204, and was compared with the most of a month ago.
  - Taken out: the ways into the table of instances by place and by tile (the one of an earlier account is found by the partition id that was resolved last), and one of two readings of what a leaf holds.
- **D447 Work that grows with the workspace leaves the request and the save (2026-12-31).** Step 0, rows 7, 8, 10 and 12. `internal/registry/wsview.go`, `internal/revproxy`, `internal/broker/nssweep.go`.
  - **One view of the workspace manifest for each change, with an index of the grant table by caller
    and target** (`internal/registry/wsview.go`). Made at the first question after a change, dropped
    under the lock that replaces the manifest, so no question asked after a revoke has answered gets
    an older one.
    - Against a generation number that the broker compares: two reads (the number, the table) that
      have to belong together. Kept beside the table and replaced with it there is nothing to compare.
    - Against making it in `MutateWorkspace` and `Rescan` at once: one of its inputs changes without
      the registry being told (whether a sealed component's default provider is there), so a question
      has to be able to make it anyway. That input is asked at every question, as before.
    - Against an index in `grantedRole` alone: `Workspace()` was copied by every other reader on the
      way too (each http slot, a page's interfaces, the ingress lookup at each public request, what
      waits for approval at each save).
    - The price: all readers share one manifest. Nobody may write into what `Workspace()` returns;
      checked over the suites of twelve packages, and a test keeps the usual readers to it. The index
      is separate from the rows it was made of, so even such a mistake would not change who may call what.
  - **`Registry.Scope` and `Registry.ScopeAbove`** for one scope. `Scopes()` still copies, for what goes
    through all of them. Against handing out the map itself: one caller that writes into it would
    break everybody.
  - **A short answer waits 10 ms at most, not for its end** (`internal/revproxy`). The plan said
    `FlushInterval` 0 for a declared length of up to 32 KiB. Then an answer that declares its length and
    takes its time (a long poll that sends its header first, progress in dots) is held back until it is
    whole, which works today. With 10 ms it isn't, and the cost is the same within what can be measured.
  - **What came of an answer that breaks off still goes out before the connection is cut.** With one
    write it would have been a connection that closes without a byte, and Chromium sends such a request
    again on a connection it had used before, a POST too (its `ShouldResendRequest`, read on 2026-12-30:
    it asks for no method).
  - **The copy buffer of the reverse proxy is kept for the next answer.** Not in the plan; the profile
    showed that it is 72 % of what a small request allocates. `httputil` gives it back itself after every
    answer; over HTTP/2 too that is safe, because Go's server encodes a frame before a write can return
    (since 1.21, go.dev/issue/58446; tried in a forced order).
  - **One place for all reverse proxies of xbind**, with a test that finds a new one. The third was the
    port of a tile sandbox. The SDK's and the agent template's own (a manager that relays a sandbox's
    port) stay as they are.
  - **The namespaces are swept when a tile, a scope or a deployment came or went, and when a mark's time
    is up** (`internal/broker/nssweep.go`). "Came or went" is asked by comparing who is there with who was
    there at the last sweep, from memory; a tile that is paused or runs again counts too, because nothing
    of a paused one is deleted before a manager decided.
    - Against counters in the registry and the deployments plane that say "something changed": every
      way a deployment can come, go or stop counting (a record that isn't the tile's any more) would
      have to raise one. The comparison asks exactly what the sweep asks, 0.02 ms for 1,000 tiles.
    - Against a hook where a deployment's record changes: while a deployment is being removed its data
      is about to be deleted by the removal itself; a sweep in between takes hold of it, and the removal
      fails. The clock's look can fall into that moment too: a removal waits for a sweep that is at its data, up to
      5 seconds (for another act it doesn't).
    - Against a sweep once a day, which I had first: it reads four small files for each person's
      partition, nearly always for nothing, and nothing may walk the workspace on a timer. All that time
      decides is when a mark is 14 or 30 days old, so the sweep that finds a mark tells the clock when
      that is, and whoever sets one asks for one more sweep, which finds it. The clock sweeps then, once a day at most, and never in a workspace where nothing is marked.
    - What a sweep had to leave (an act holds it, it failed, it could not be read) is tried again after a
      minute, then after twice as long each time, up to a day. Before, any save tried it.
    - The sweep a save causes comes last in its batch: the reloads go out first.
  - **What a save asks of the machine for limits** (`RefreshLimitAsks`: its memory, its disk, six times a
    tile) is asked for tiles whose manifests name a limit, not for all. Not in the plan; it
    was a third of a save's work at 1,000 tiles once the rows above were mended.
  - **A purge asks again.** Orphaned partitions were purged by their mark. The mark of a removed tile
    is no reason any more once the tile is there.
  - **A small answer whose backend names no Content-Type has none, as before** (declared length under 4 KiB). With header and body in one write Go's server looks at the body and names
    one: text/html for what somebody typed, beside nosniff too, text/plain for a stylesheet, which browsers refuse, and only for answers that are there within 10 ms. Measured on real xbinds
    with a Node backend: before, 1 to 3 of 40 small answers had a type of xbind's making, 27 to 40 of 40 from 4,000 bytes on; the author's version 40 of 40 of every length; now none of the small
    ones, and the longer ones as they were. Against naming none for any (which I had first, and what the documentation says): a page of 10 KB in the wild may lean on the
    `charset=utf-8` it got without knowing. **For the owner**: whether xbind should never name one. It would be one answer instead of two, and the text a person wrote would never
    be called HTML by xbind; it needs a changelog entry and perhaps a release that warns.
  - **A deleted account's tombstone orphans what it left** (`partitionOrphanEvent`, `users.Store.WasRetired`). Until now a sweep couldn't tell a deleted person from an unknown one, so
    what the deletion couldn't mark was kept for good. Against marking over a mark (a person deleted while the tile is away) and against looking after each new account (somebody new
    under the id), both of which I had first: two rules for two of the orders of events, where this one has them all. What is left: an account deleted without a tombstone, by an old xbind
    or by hand, whose id somebody new gets; that waits for a sweep with another reason, or the next start.
  - **A sweep reads what a person's partition says of an act once more when it holds it**: an act that ended in between was taken for a crash, and the partition for partial.
  - **A removal that couldn't delete its data asks for a sweep at the next look.** Against leaving it to a reason of its own: none comes when a deployment of the name is added
    again within the minute, and the mark "being removed" then stays on the new one's data.
  - **A purge asks again before each deletion**, not only when it lists: the list may hold thousands.
  - **A tile whose deployment record can't be used claims every deployment's data in its scope.** Found while asking what a sweep may delete too early; not from this package (it
    was so since D127t), but the clock made it certain. Against a grace period of its own: nobody would know how long.
  - **The copy of the old authority code goes out of the tests.** It was the package's proof that the answers are the same; a proof is made once. It was made again here
    with the tree before the change itself instead of a copy, and two tables keep what only it had covered.
  - Found and left: a tile with two `provides` of the same service and different roles: which of the two a binding grants is decided by the order Go goes
    through a map, anew at each call (`httpProvideFor`). It was so before; the fix is one line (by name), but it decides something for tiles in the wild. The rest of what a save walks (every folder, `Provision`, `go.work`): step 5 of the plan.
- **D448 A server has room for more than a thousand encrypted volumes, and says how near it is to its ends (2026-12-31).** Rows 14 and 15 of `plans/wasm/08-now.md`. `internal/resenc/mountlimit.go`,
  `internal/tilehist/highs.go`, `internal/boot/capacity.go`, `internal/runner/capacity.go`, `cmd/bx/doctor_capacity.go`, `workspace-template/tiles/admin/tabs/capacity*.js`; `deploy/install.sh` between "BEGIN fuse.conf" and
  "END fuse.conf" (`hack/dev-setup.sh` cuts the same functions out of it).
  - *The installer appends `mount_max = 20000`.* fusermount3 counts everybody's FUSE mounts on the server and refuses a user that isn't root at 1,000. A volume's process takes some 4 MB, so 20,000 volumes end with the
    server's memory, not there; the kernel's own end is 100,000 mounts of any kind. It can't be "none" by default: a program that mounts in a loop should still find an end. The last mount_max of the file counts, so a line at
    its end is enough: a higher number and -1 are kept, and every line there is. No setting for another number: who wants one writes it into the file.
  - *openSUSE's fusermount3 reads `/etc/fuse3.conf`*, so the installer (zypper), xbind and bx use that one there. It exists nowhere else.
  - *A sandbox's root doesn't count.* The plan said each fuse-overlayfs root is one, too. It is mounted in the sandbox's own namespaces, where fusermount3 has no part. So the limit was about 1,000 volumes, not 500 tiles with files.
  - *Many mounts cost each start.* A new sandbox begins with a copy of the server's table: 8 ms for each thousand mounts here, 170 ms at 20,000. The limit is room, not a goal: what isn't used should be closed (row 3).
  - *xbind counts its own mounts*, and reads the server's table once a minute for other programs' (2 ms at 1,000 mounts, 44 at 20,000).
  - *The highs are one small JSON file beside the tiles' histories* (`.xbin/hist/capacity.json`), with their clock, their writer and their rule: at most every ten minutes, only when something grew, and as xbind stops. No timer
    and no table of its own, and an xbind from before leaves it alone. A day is one of the server's clock. Days that don't count are dropped only as the file is written: a server that starts with a wrong clock must not lose them.
    The busiest minute is read from the tiles' ten-second buckets, not counted a second time.
  - *People's instances have a limit only where an administrator set a number.* Since they are limited by the memory they take, how many more fit moves with each that starts: as a limit it read "194 of 208" where the tile had
    room for 310, and "0 (most 194) of 21" an hour later. That the memory was the limit shows as `capsHit`: each start refused or put off, each quiet instance stopped for somebody's start or for want of memory.
  - *The memory is what the kernel can't take back* (`cgroup.Held`), not `memory.current`: thirty small tiles have 782 MiB there and hold 332, the rest are their programs' pages. The totals on the same page count those; the gauge's
    tooltip says so.
  - *Near is 80 % of the limit of today, now.* `bx doctor` counts that as a problem. What was near in the thirty days is a warning that doesn't count, as a pending reboot is: it may be over, nobody can end it before the month
    does, and a script that reads the exit status would hear of nothing else for as long. For backends, volumes and requests there is no limit in xbind, and one that we made up would be wrong on most servers.
  - *Four gauges.* People's instances (one a person and tile, so not "People"), volumes against the limit of mounts with other programs' as the pale part, requests a minute, the backends' memory with everything else on the server as
    the pale part, which counts for the colour: the server's memory runs out whoever takes it. The backends that run are no gauge: they have no end, and are the first number of the next block on the page.
  - Rejected: `memory.current` against the server's (above), `mount_max = -1` (above), raising it from xbind (it isn't root, and /etc isn't its), a start that is refused *before* fusermount3 says no (another program's mount may
    end in that moment; only fusermount3 knows), telling root to run the installer for a refused mount (beside a user install that makes a second, system-wide one), a flag "near" in the API (now and thirty days ago are two things).
- **D449 A start builds nothing when nothing its last build read has changed (2026-12-31).** Step 0, row 5: 90 of the 130 ms from a stopped Go tile to its first answer were a `go build` that had nothing to do. A build of a work tree that went well is written
  down with all it read (`.xbin/cache/tile/<key>/built.json`, in a directory that no build is given) and a start looks at each of those files and directories again: 0.5 ms for a small tile, 3 to 7 for the agent template's thousand files.
  - *What a build reads is the go command's word* (`go list -deps`, beside the build in its sandbox), with what it looks for and doesn't find: a `go.mod` between a package and its module or what it embeds, a second module that could hold the package (at its root too), `default.pgo`, a missing `go.sum`. Go's library and downloaded modules
    aren't looked at: the toolchain's programs and the `go.sum` files stand for them, the go command doesn't look at an unpacked module again either, and what a tile's build can write into its own module cache it could as well compile into its binary.
  - *A file is its size, mtime, ctime and inode; whatever is younger than the build's begin less 50 ms isn't written down* (3 s where a time has no fraction), by xbind's clock and by the file system's, which is read off the go.work written for the build. That is git's rule for its index.
  - *A directory is its times and a hash of its names.* Its times alone say that a file came too late on CephFS: files are created asynchronously there (the default since Linux 5.16), everybody on the machine sees the file, and the directory's times change when the server answers. A start in between left the new file out. Its size is left out: on
    CephFS it is that of all beneath it and arrives late as well.
  - *In doubt, build.* Links in a tile, more than 20,000 files, two builds of a tile at once, a clock that was set, any setting of the operator's own for Go (`goSettings`, the rule that the release's own builds go by, D415): such a tile builds at every start, as all did. The first version knew which `GOFLAGS` do no harm; that was forty lines for
    servers that nobody has named.
  Not seen: what a program writes through a file mapping that it keeps open, for which the kernel gives no new time until the page was written back. The go command, which hashes every file, would see that.
  Rejected: trusting the watcher (a tile's dependencies tell nobody, and what happens while xbind is down is missed), hashing the files (a thousand reads at each start, for a certainty that ctime gives but for the case above, and "changed while it was built" would still be told by times), the go command's own `-n` or `list -export` (they cost what
  the build costs), a sandbox of its own for the list (twice the sandboxes for a look at the files in the middle of the build), and keeping the record beside the binary (a tile's build writes there).
- **D450 Go's library is compiled once for the server, and SQLite once a tile asks for it; the path of a tile's modules is constant for new tiles alone (2026-12-31).** Step 0, row 4. Two read-only caches in the go command's own layout under `.xbin/cache/go-shared/`, made in the background by confined runs that are given nothing of the workspace, and
  asked through `bx __go-cache` (GOCACHEPROG) before the tile's own cache, which stays the only one that a build writes (D78 stands: no tile can put anything where another reads).
  - *In `bx`, not in xbind and not a third program*: it is a fifth of xbind's size, static, already there in every release, and starts in 9 ms (xbind in 15).
  - *SQLite's modules are at `/run/gomod` in every sandbox*, because a package outside GOROOT has its directory in its key. A tile with a cache from before keeps its path (`modules.json`) until another Go builds: its cache would be of no use then anyway. Until then it is built exactly as before, without the helper: it has Go's library, and nothing
    shared fits the rest. Rejected: `-trimpath` for all builds (it changes every key and every stack trace at once), and moving old tiles at their next build (fifty tiles that compile their modules again at one boot).
  - *The shared modules stand in for the tile's module cache* when its go.mod files ask for SQLite's modules and nothing else: unpacking SQLite's sources alone takes 1.8 s of processor, more than all the rest of such a build. A build that then misses something is run again with a module cache of the tile's own, which it keeps.
  - *Hence a version of SQLite is never removed*, and its sources are apart from what a Go compiled of them (`sqlite-<version>/{go.mod,go.sum,mod,go-build-<go>}`). The next one who changes the version of SQLite needs to do nothing for tiles with this one; a server that lived through it has 350 MB more.
  - *Only Go's library and `modernc.org/sqlite` in one version* (v1.60.1: the agent template's; docs/resources.md named none before), and the ones an earlier xbind named, checked by a `go.sum` that xbind carries. Whatever else tiles use has too many versions to be kept for all.
  - *Go's library without being asked for*, on servers without a Go tile too: 170 MB and half a minute of processor at the lowest priority, no network, so that the first tile somebody makes is the quick one. *SQLite when a tile that was built names that version*: many servers have none, and it is 350 MB from the network. The first such tile pays as
    before.
  - *What is missing is looked for after each build*, not only after a start: the host's Go is updated under a running xbind too. *Another Go is one with other programs* (their paths, sizes and times), not one of another version: distributions mend theirs without a new version, and the library of the one before would have stayed for good, of use to
    nobody.
  - *With settings of the operator's own for Go nothing compiled is shared*, rather than a library for each set of them.
  Rejected: a shared cache that builds write (D78), one filled by copying entries out of tiles' caches (a tile could have put them there), hard links from the shared cache into each tile's (a build could write through them), and shipping the compiled cache in the release (170 MB for one version of Go, which is the host's to choose).
- **D451 A backend gets no `AF_ALG` socket any more; it loses io_uring and new user namespaces with the next release, and this one says who uses those (2026-12-31).** Row 18 of `plans/wasm/08-now.md`, rule 11 of `docs/compat.md`.
  - *`AF_ALG` at once.* CVE-2026-31431: on a kernel from before the fix of April and May 2026 whoever has such a socket with a key becomes root of the server. A hole closes in the release that finds it, and nothing we ship uses these sockets. `socket(AF_ALG)` is `EAFNOSUPPORT` for backends, xbind's own confined tools and a VM's jail, which share the list
    (`backendProgram`); `cap:net-admin` and `cap:containers` keep what they had.
    That alone wouldn't close it: from Linux 5.19 on a ring of io_uring makes such a socket and no filter sees it (tried on 6.1, 6.8, 6.12, 6.18, 7.2). On the affected kernels only `setsockopt(2)` gives it its key, but for stable releases of March and April 2026 (6.12.78 to .84, 6.18.16 to .21, 6.19.6 to .11), so the filter refuses the level `SOL_ALG`
    too. It is whole with io_uring's refusal, or with an updated kernel; the documentation says so.
  - *It is about a backend, not about who writes the tile*: a tile's `setup` script runs without a filter and with all capabilities of its namespace, and has the three (tried). Left for the owner.
  - *Who uses the two others is read off `/proc`* (`internal/runner/refusednext.go`): among what a running backend's processes have open a ring of io_uring, and a process in another user namespace than the backend's first. Every ten minutes from the tile history's slow tick, and when somebody asks. Told in the log once for each tile and kind, in one line of `bx doctor`
    that is no problem (it reads `GET /runtime`, which has `refusedNext` while there is something to say), and in one alert to administrators for all tiles together. Not looked at: `cap:net-admin`, `cap:containers`, VMs, and sealed components (nobody in the workspace could change those). In memory only. A tile stays named until every backend of it that runs has started
    since and none does it: a use between two looks isn't forgotten with the next one, and a mended tile is off the list as soon as it runs.
  - *Rejected: a watch that asks xbind at each such call.* The backends' filter answered with `SECCOMP_RET_USER_NOTIF`, xbind let every call go on and looked who it was. It was built, reviewed, tried on 13 kernels from 4.19 to 7.4, and it worked. But it was
    1,300 lines of code and 2,300 of tests in the way of every backend's system calls, with a store and two routes that would have had to stay (rule 2), to warn for one release. The look is 260 lines and can hurt nobody.
    What is lost: a program that lives for seconds can be missed (the pages say so, and how to try one without). The tile's managers aren't told, only administrators. Nobody dismisses it for everybody; each person hides the alert for themselves. The log names the process by its number, not by its program.
  - *Node isn't named, nor anything else on libuv.* The plan's remedy for it (`UV_USE_IO_URING=0`) doesn't work: libuv sets up a ring for `epoll_ctl` at every start, whatever the variable says, three times in a Node process. It goes on when that is refused (tried: Node 22.23, 26.15, uvloop 0.24, CMake 4.5, with `ENOSYS` and `EPERM`). Its two ring sizes (256, 64; `SqMask` in `fdinfo`) don't
    count in Node and Python tiles, nor in a process that has libuv in its maps. A kernel before 5.16 doesn't say how large a ring is: there a ring counts only where no libuv is.
  - *A look ends after a second for each tile.* A tile can open millions of descriptors, and a ring with half a million registered files takes the kernel 0.6 s to describe (measured). Whoever asks meanwhile gets what is known and doesn't wait.
  - Rejected also: `SECCOMP_RET_LOG` (the kernel's log, which xbind may not read); `ptrace`; a file with what was seen; an alert for a refused `AF_ALG` socket (the program says what it was told).
  - The next release refuses: `ENOSYS` for the three io_uring calls and for `clone3`, `EPERM` for `clone` and `unshare` with `CLONE_NEWUSER`, and `max_user_namespaces` 0 beside it (`scCall` and `scAnswer` are there). `refusednext.go` in the runner and in boot goes with it, and every line that says `refusedNext` or `refused-next`: `GET /runtime` has the field only while there is something to say, so nobody misses it.
  - *Nobody waits for a look.* A program can make a read of its own `/proc/<pid>/maps` wait for ever (a page fault on a file system that it serves itself and doesn't answer for, with its address space locked). The look has a goroutine of its own, one at a time; the slow tick and whoever asks wait three seconds at most and get what was seen before.
