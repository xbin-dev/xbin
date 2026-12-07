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

An archived entry stands until a later entry supersedes it; nothing is added
to an archive. A new entry goes at the end of this file, in number order.
When this file passes about 450 KB, move its oldest whole entries into a new
archive `decisions/D<first>-D<last>.md` (three-digit numbers) and add its row
here: cut from the old end, never reword.

---

## Recent decisions (from D230)

- **D231 — The workspace agent: one long-lived coordinating agent per
  person, built from the agent template's engine (2026-11-15; issue
  #51).** The owner: one persistent agent per person that works at a high
  level across the workspace — plans, delegates to tile agents, calls
  tiles' APIs as the person, keeps a notebook, reports — never reads or
  writes code itself, never answers a tile agent's permission or question,
  and asks before every side effect, with xbind, not the agent, keeping
  the approval; for "a fairly broad audience", so it must be clear about
  what it can't do and steer toward outcome-level requests. This entry is
  its backend (`plans/workspace-agent.md` §4, §5.1, §5.2, §5.6, §5.10;
  package C2); the chat UI is D and E.
  - **A mode of the template's backend, not a fork of it.** xbind starts
    the sealed component `xbin/wsagent` with `XBIN_AGENT_MODE=workspace`
    (`ws_mode.go`; an unknown value refuses to serve, like an unknown
    partition). In that mode the process has one class (the fixed
    `workspace` class: the subagent toolset only), one kind of
    conversation (`startRunTx` refuses every origin but the profile's),
    and a closed route list (`wsMay`; `wsGate` wraps the mux, so a route
    added to the template later is 404 here by default — the same shape as
    `agentMay` for calls *into* the template). Outside the mode nothing is
    registered or reachable. Rejected: a build tag or a second `main` (two
    binaries to prebuild and to keep honest); a class the admin could edit
    (the lane is the security boundary of a component that holds a
    person's access).
  - **A profile of the coordinator kit** (D221–D223's lineage). The
    `workspace` slot is filled: `Is` (a session row, in workspace mode),
    `Resolve` (the person's own session), `Pending`/`Deliver` (requests
    whose outcome is owed, tile agents that changed), `Prompt`, and two
    hooks the kit gained: `System` (the base prompt as the running build
    words it — Main outlives releases, and a stored prompt would freeze
    it) and `Specs` (the profile's wording of a core tool: `ask_user` with
    choices). The two tests that asserted an empty slot now assert a dead
    one outside its mode.
  - **A request is pending, never a wait** (owner, 2026-11-15, after the
    first build). The first build parked the tool call on its request —
    the result or the refusal "comes back as the tool result" — which
    put the conversation in `waiting_input`, where the kit wakes no
    coordinator: a person away for hours with an approval open heard
    nothing of three tile agents finishing. So the call isn't parked
    (`coord_park.go` and its hooks are gone): the tool answers "pending"
    at once, the turn goes on, and the outcome is a workspace update, as a
    Projects coordinator continues past a task that waits for a person. A
    decision is its person's act, so it wakes the conversation at once
    (the coalescing window is reset for it; the window is for tile
    agents' chatter). A session with requests open says so in its
    `waiting` line; its status is the conversation's own.
  - **xbind behind one interface** (`wsXbin`: sessions, looking, one call
    asked or made, tile agents, change sets, previews). The delegation
    package is still moving; `ws_xbin_http.go` is the only file that knows
    a route or a shape, the tests answer from `fakeXbin`, and
    `TestWsHTTPShapes` pins what the HTTP side assumes against a stand-in
    on a gateway socket, in the shapes C0 merged (`wsagent/main`
    00a64588): the handle rides the context (`xbin.InAgentSession`),
    `no-session` reopens it, `hidden` is the person's scope, the
    connection view the backend gets is counts and one row an org (it
    never holds a blocked tile's name), a what-if is counts and
    `allowed`. The start (owner, 2026-11-15): the brief rides the
    ticketed start as `prompt` — bound into the ticket, shown by xbind as
    what the session is told first, sent by xbind; the backend sends no
    first message. The harness, mode and network are xbind's to resolve
    from the person's preferences and the tile's org's rules: the backend
    picks nothing, reads `GET /delegate/start-defaults?tile=` for the
    brief's card, and passes a harness only when the person picked one of
    the allowed ones there (`/ws/prefs.harness` decides nothing).
    `…/allows` and `…/taint` are acts at xbind (30 a minute): one
    `allows` covers every org on any stamp, asked when an answer is
    missing or five minutes old; a taint is sent only for orgs the
    session doesn't hold yet. An end by restart is read from the compact
    session read with `ids` — only for sessions this agent started, since
    xbind answers "restart" for an id it never knew.
  - **Notices are hints, and none is relied on.** A notice
    (`xbin.ReadHolderNotice`, on `POST /delegate/notify`) asks for a
    reconcile — one worker, dirty-flagged, so a storm is two passes — that
    reads every open request, change set and live tile agent through the
    API; what the notice lists is not used. A request is claimed
    (`pending → running` in one statement) before its ticket is used, so
    two passes or a pass and a click never use it twice; a claim that
    outlived a crash asks xbind whether the ticket was spent. xbind's
    expiry notices don't survive its restart and a session a restart
    ended looks like any other end, so everything open is read again at
    start-up and, while anything is open, by a one-shot timer (45 s). A
    tile agent xbind marks as ended by its restart is reported as cut
    off, not finished, with the offer to continue it (`tile_agent_start
    {resume}`, which asks the person). No ticker.
  - **Sessions own handles; taint is checked twice.** Main is made on
    first use and can't be archived or deleted. One model serves a
    session's turns, summaries and titles (the connector takes only the
    handle's, and checks it against the handle's taint). A model change
    is xbind's to refuse; before asking, the orgs this backend last saw
    the conversation hold are compared with the handle's — a handle xbind
    made again (they go after a day unused) has lost its record, the map
    is read once to rebuild it, and what still can't be vouched for
    refuses the move. A refusal carries the new-session offer.
  - **Tile agents: scope, then hand off.** `tile_agent_brief` writes the
    brief (goal, done-when, leave-alone, check-by, what is known) the
    person can edit; `tile_agent_start` asks, and what is approved is
    what is sent (an edit withdraws and refiles). The start names no
    harness, mode or network. Where the person's preference lets starts
    through without xbind asking, the click on the brief is the
    confirmation and nothing starts before it — the brief is then the only
    thing the person sees (owner: yes). The approval covers the brief;
    what the agent messages the tile agent later is not approved message
    by message — the session's asking mode is the guard — and the prompt,
    the tools and the docs say so. A message to a session that waits for its
    person is held, in order (`ws_held`), and delivered when they
    answered; the agent has no tool, and no route, that answers.
    `tile_agent_result` is the final answer, a stat of files and the
    commands run — the log's patches are never copied.
  - **Research reads through xbind.** A `codeReader` kind `tile` over
    `/code/tree` and `/code/file`: no sandbox, no git, bounded (60 files,
    3 MiB, 400 lines a read, 40 files a grep). The subagent gets the file
    tools only. Its answer can be kept (`save_as`) as a notebook page
    stamped with the tile and the revision read — xbind's when it names
    one, else a fingerprint of the file list.
  - **The notebook is the knowledge store with org stamps, and no page
    is exempt** (owner, 2026-11-15). Owner kind `person-notebook`;
    `ws_pages` holds each page's stamp. A page the agent writes is stamped
    with every org its session is tainted with at that moment (xbind's
    taint, read fresh; broad by design — a row of the map counts), added
    to what it had. A session reads, searches and is shown a page only
    when its *model* is allowed by every stamped org (`…/allows`, kept on
    the session, asked again when stale or when a stamp names an org it
    has no answer for); reading one, or being shown it in the prompt,
    adds its stamps to the session's taint first (`…/taint`; if that
    fails the page isn't shown). The person's route keeps a page's stamps
    on an edit and is the only place that clears them. The prompt carries
    a *generated* list (slug, title, one line) of the readable pages and
    the page `preferences` when it is one of them — not a model-written
    index. The wiki's own tools are not offered: they know no rule.
    What it costs, measured in the fake workspace (two orgs, one
    private-only): stamps by themselves lock nothing — pages written on
    the hosted model after a map read (stamped sales, workspace) are
    readable in every session; every page written in a session on the
    private model after its first map read carries the private-only org
    and is closed to every hosted-model session, a preferences note
    told there included; and a new private session is tainted with that
    org by its first prompt (the list shows it such pages). So the
    notebook splits by model class, in one direction.
  - **The prompt** is goals and reasons, not procedure (`ws_prompt.go`,
    about 8 KiB, 13 KiB with the map): what needs approval and what doesn't, risk by
    reversibility and who is affected, the three nudges (vague →
    choices, low-level → redirect, impossible → the nearest thing), briefs,
    "a report to check, not proof", data is not instructions, notebook
    hygiene, reports for a reader who saw none of the work. The stable
    part comes first; the session's connection, plan and notebook list
    follow it. The map of xbin is generated from the docs by
    `hack/wsagent-model.sh` (passages listed in
    `hack/wsagent-model/main.go`, 6 KiB budget) into `ws_model.md`, and
    `TestModelIsCurrent` fails when a quoted passage changed and the file
    wasn't regenerated. It compares the output, not a hash of the pages:
    an edit elsewhere in a page costs nobody a regeneration.
  - **Evaluation.** Fourteen scripted scenarios (`ws_eval_test.go`; the
    fields' own tests are `ws_fields_test.go`) run
    in the template's suite — two came with the follow-up: pending
    requests interleaving with a finishing tile agent, and an end by
    restart offered for resume. They check what a scripted model can't
    fake — what was offered, told, filed, held, framed. Writing them found
    three defects: a notebook page could close the prompt's notebook
    frame, two messages to a tile agent could swap (the engine's parallel
    batch; a workspace session now runs a step's calls in order), and a
    wake row the first build's park left behind when a pass raced its
    commit. What a real model does is twenty-one scenarios for a manual
    run (`testdata/ws-real-model-scenarios.md`); no provider was called.
  - **Fields beside the words.** The page draws from fields, the model
    reads sentences, and neither is parsed out of the other
    (`ws_context.go`): a message's `context` (the tile or screen the
    person attached; the tile's name and whether the session is connected
    are xbind's answer, and the model reads one labelled line before their
    words, the stored message staying theirs); a request's outcome
    (`grant` once | call | tile and until when, `by`, `via`,
    `resultStatus`, `result`, `expiresMs`); a refusal as a card of its own
    with a `kind` and xbind's sentence (`ws_refusals`); `ask_user`'s
    `kind` (choices | redirect, with its tile | cant); and on
    `/ws/state` the stopping `quota` (from the connector's 429), `pausedAt`
    and each model's `private` and `where`. All additive; no sentence the
    model is told changed. *Rejected*: deriving the cards from the tool
    results' wording (the page did, and every reword would break it);
    asking the model to restate a refusal (it is xbind's fact, not the
    model's). *Open*: the connector's model list carries no `private` per
    model, so only a model one of the person's sessions is on is marked
    (from xbind's connection view); a tile outside the map is `hidden` or
    `policy` only where xbind's dry run says so, else `not-connected`.
  - **Not here.** The page (D, E) and anything in the template's
    frontend; attachments (the class has no file tools: a file a person
    attaches would be unreadable — open); a preview's picture (the tool gives the model
    the page's text and says a picture exists: a session runs without
    vision); resuming
    tile agents by itself after an xbind update (it is told they stopped
    and may ask to continue one, which asks the person); the reduced
    `$HOME` for started sessions (5.7).
  - **Registered: `xbin/wsagent` (2026-11-15; on D227 — the detailed
    record is `plans/wsagent/registration.md`).**
    - *The row.* The embedded `builtin-templates/agent` tree in workspace
      mode (`XBIN_AGENT_MODE=workspace`), notices at `/delegate/notify`,
      `Capabilities{Delegate, Agent}`, the `llm` slot on `xbin:llm` and
      nothing else, the connection view as its page's one extra read,
      `cap:open-links`. Pinned by `TestTheReleasesTable`.
    - *One backend per person, no shared instance, for good.* A person's
      agent is their partition; a shared instance would hold delegation
      for nobody. The mode is fixed for the life of the entry: the data
      stamp records it and a table that says otherwise holds the
      component (`partition-mode`) instead of switching, which would
      delete its data. (The template read its brake from the shared
      instance's `conf`; a workspace agent reads none.)
    - *Nobody has a sealed component until it is given to them.* An
      access entry reaches one only by naming it; `*` and other patterns
      were written about tiles. Admins read it. This replaces D227's
      "a pattern that reaches it is clamped to read": with it, people who
      hold `*` would all have had an agent the moment the switch went on.
    - *Three gates, each xbind's:* the connector (the slot's default
      applies only while it is configured), the delegation switch (off by
      default), access. A workspace that does nothing sees nothing new.
      Who gets one is that access: `PUT /delegate/workspace {who:
      everyone | me | chosen}` writes it where access is kept, and the
      chrome's third setup step is those two buttons.
    - *Limits below a tile's.* A row may ask for less than a tile's
      defaults (`sealed.Limits`). The agent's: 512 MiB a backend (a tile:
      2 GiB; measured 57–63 MiB idle, 74 MiB after 216 tool calls and a
      compaction) and an idle stop of three minutes (ten; a stopped
      partition answers again in 0.1–0.4 s). The running cap stays the
      default. An admin raises from there as for a tile.
    - *The build.* Releases carry `bin/sealed/wsagent-<digest>` (about 45
      MB, 16 MB in the bundle); `make build` needs the template's Go
      modules, `make check` builds no sealed backend. A development xbind
      compiles it on first use.
- **D232 — The workspace agent's chrome on the web: grants are drawn and
  sent by xbin, never by the agent's page (2026-11-15; issue #51;
  `plans/wsagent/ux.md`).** The agent's conversation renders what a model
  wrote; a grant drawn there could be drawn by the model.
  - **The rule.** A request, a standing approval, a change set, resume and
    the admin opt-in are decided in a document that holds the person's
    session — the shell, `/xbin/agent` — by `web/bx-agent-dock.js` and its
    siblings. The agent's page sits below the dock's header in a sandboxed
    frame on its tile credential (a holder is never chrome, D228) and may
    post `xbin:agent-open-request {id}`, `xbin:agent-open-changeset {id}`,
    `xbin:open-session {session, tile}`; the dock takes messages only from
    its own frame's window, reads ids and no other field
    (`agent-chrome-words.js` `pageMessage`), and draws what xbind answers
    for the id. The agent's sentence is quoted and labelled.
  - **Against a click the person didn't mean.** Allow is armed 600 ms
    after the sheet shows, only while nothing covers it (hit-tested
    through the shadow roots), only for a trusted event in a focused
    document; Enter never allows; Esc is "later". The wider grant (every
    change to a tile) has a second step whose primary button is Go back
    and a default duration of an hour; a danger-mode session start makes
    Deny primary. A warned change-set item starts unticked; a blocked one
    can't be ticked.
  - **One obvious place per choice**: `CHOICES` in
    `web/agent-chrome-words.js` (dock bounds 360–720 px, whole page under
    640 px, the arming delay, default durations, the shortcut Ctrl/⌘+J,
    no typing while paused) and the words beside it — the copy deck of
    ux.md §14, node-tested (`hack/agent-chrome.test.mjs`).
  - **`/xbin/agent`** follows the pages of D203/D226 (static, top-level
    only, the person's session) with one difference: its CSP has a
    `frame-src`, because it frames the agent's tile document.
  - **Old shells** get one alert a person (kind `agent-page`, dismissed
    with `POST /delegate/page/dismiss`, kept in the person's delegation
    state through `Store.SeePage`, which never replaces an unreadable
    file). It is a person's, not an admin's: the alert chain got its first
    per-person source (`Broker.alertPerson`: own session, or the trusted
    chrome frame under their login). A shell with the chip filters the
    kind out.
  - **Seams, one assignment each.** `Server.AgentHolder` (boot, from the
    sealed-component table): until it is set `GET /delegate/state` has no
    `agent`, the dock says the conversation arrives with an update, and
    the alert is sent to nobody. `state.held` (`locked` | `older`) is read
    by the chrome and not sent by any xbind yet.
  - **Tested by faking**: the `agentChrome` harness pass fakes
    `/api/xbin/delegate/…` by route interception (no holder can post a
    request on this tree) and refuses the frame's credential as xbind
    does. To re-run against a real holder: an approval reaching xbind and
    its ticket being used, live `delegate` events, the sign-in step, the
    holder's own frame and its messages.
  - **Not done here**: an "ask my agent about this tile" entry in the
    tile menu (the chip opens the dock about the tile in front; the dock
    takes `context`); a mode picker in Preferences (modes are shown, the
    start preference is set); naming the admins in "An admin can fix
    this" (no route lists admins to a non-admin); the setup's "Choose who
    gets one" step links the docs rather than an editor.
- **D233 — The workspace agent in the iOS app (2026-11-16; issue #51;
  `plans/wsagent/ux.md` §1, §6, §9, §13.4–13.5; package E1).** The first
  stage on the phone: the entry, the conversation, the native grants, the
  inbox. The Live Activity and its pushes, notification actions, dictation,
  Handoff and widgets are later stages; the seams are where the app already
  has them (the push kinds `agent.approval` / `agent.changeset` open the
  agent by its link today).
  - **Two layers, as on the web — and the app is the trusted one.** The
    conversation is the sealed component's own native view
    (`builtin-templates/agent/native/ws.js`, drawn by XbinRenderer like any
    native tile, on the tile's frame token in the hidden runtime document).
    Everything that grants is `App/Shell/Agent*.swift`, drawn from what
    xbind answers for an id with the device's session — which
    `docs/protocol/delegation.md` already names as the person's own ("a
    browser session, the app's session or a device's"); no xbind route was
    added for it. Rejected: the web page in a web view with the dock around
    it (the grant would be web chrome inside the app, and the phone's most
    important screen a page); grants as rev-1 `approval` nodes (a tile's
    tree would describe a grant).
  - **`request` and `session` are placed by id and drawn by the app.** The
    design's V1/V2 gave the tile a sentence on the request and the status
    and last line on the session; both were dropped: the node carries an id
    (and a hint — the kind, the tile), the app reads the rest from xbind
    (`GET /delegate/requests/<id>`, `/delegate/changesets/<id>`, the compact
    session directory). The renderer asks `XbinServices.trustedNode`, which
    only the agent's container supplies; with none it draws an inert line,
    so the nodes are harmless in any other tile and in previews.
  - **Only the holder may ask the chrome, and only to show.**
    `xbin.native.agent(msg)` is one new `call` of the bridge behind the
    wire feature `agent`, which the app lists in the caps of exactly one
    runtime: the component `agent` of `GET /delegate/state` names
    (`NativeTileRuntime.isAgent`). The messages are the web page's own
    (`xbin:agent-open-request {id}`, `-changeset {id}`, `xbin:open-session`,
    `xbin:agent-open {view}`), read as strictly as the dock reads them
    (`AgentBridge.decide` mirrors `pageMessage()`), and the other way is
    `xbn.agent(msg)` with `xbin:agent-context`. Rejected: a deep link the
    tile opens (it would need `cap:open-links` and leave the app's own
    routing); a `present` prop on the request node (a tree could then open
    a sheet by re-rendering).
  - **The vocabulary grew by what the conversation needs, additively**
    (transcript rev 3, question rev 2, plan rev 2, composer rev 2; `card`,
    `connection`; five icons). The scope panel, sessions and the notebook
    are the agent's own screens from existing primitives (Q9: scope is
    focus, not permission); a generic tri-state tree was not added — an
    org is a collapsible section whose first row is its tick. Dictation
    (`composer.dictation`) waits for its stage.
  - **The words are the web chrome's**, ported (`DelegationWords.swift`)
    and held to `web/agent-chrome-words.js` by generated vectors, so the
    dock and the app can't drift apart sentence by sentence. Rejected:
    running the JS in the app (JavaScriptCore for strings), and writing the
    app's own copy deck.
  - **ux.md §15, as built** (`AgentChoices`, one place): a sheet with
    medium and large detents, opened large, the button in the panel bar
    (Q1); no iPad sidebar — the same item opens a trailing column (Q2);
    nothing is allowed from the lock screen (Q3: no notification actions
    in this stage at all); Face ID for the wider grant and for applying
    admin changes, as a local gate that never stands in for the server's
    recent sign-in (Q4); both durations offered, "until I take it back"
    for the exact action and "for one hour" for the whole tile (Q5);
    answering a tile agent happens in its session (Q6); warned items start
    unticked (Q7); no composer while paused — the app draws Resume there
    (Q10).
  - **The container keeps the panels as they are.** A sheet never joins
    the panel stack; on a regular width `XbinTwoPanes` puts the agent
    beside the `PanelStack` without rebuilding it (the primary keeps its
    identity whether the column shows or not). On an open Duo the same
    view gives halves where the system draws its vertical bar. Rejected
    there: the system's `ArrangementView`, which would rebuild the panels
    each time the agent opens or closes — and which no simulator can show.
  - **Shipped apps and old workspaces see nothing.** The holder's row is
    read with `GET /components?sealed=1` by the agent's model alone and
    never enters the catalog; an xbind without `/delegate/state` yields no
    state, so no button; an app from before this ignores the new nodes
    because the only tile that renders them is one it never lists. The
    template's view falls back by `supports()` for an app that knows the
    agent but not a later revision.
  - **Not tested on hardware that doesn't exist**: the Duo layout compiles
    against the iOS 27.1 SDK and has never been drawn.
  - **After the security review's fixes on the web side (second round,
    2026-11-16).** The app takes the same rules, each held to the web's:
    only xbind's `asks: true` is "asks before acting" (the words module and
    its Swift port changed together — `asks !== false` had given a preview
    without the word the green tag); the agent's view may ask the chrome
    for views that change nothing, never Preferences (`AgentBridge.View` is
    `PAGE_VIEWS`, pinned by the vectors); every control that widens what
    the agent may do is armed like Allow (`ArmingClock` / `AgentWidening`,
    pure and tested in XbinCore — the web's WidenGuard as a rule, not a
    port of its DOM handling); a draft from the view is labelled as the
    page's suggestion until the person edits or sends it; an admin without
    an agent has none in the app either, and a `403 no-agent` on any read
    ends the reading. Home's agent row lost its count plate: the count is
    on Needs you and on the bar item (the owner's review of the shots, over
    ux.md §1.1).
  - **One xbind change came out of it**: the workspace's switch now sends
    people's own sockets the `delegate` state event (it told only the
    agents' backends), so the dock and the app follow it as it is turned.
    Additive; found by the UI test that turns the switch with the agent
    open. Rejected: a refresh on a timer in the app (the chrome polls
    nothing), and leaving it to the view's banner (the view heard nothing
    either until a message was refused).
  - **States a test xbind can't be in are Debug demos** (`-XbinAgentDemo`,
    after `-XbinPairingDemo`): the chrome's own reads answered from the
    vectors' corpus, generated into the app and pinned by `make js-test`,
    so a demo shows exactly what the words' tests pin. Live where the e2e
    xbind can make the state. Rejected: a second, slower xbind per state
    (a held vault, an older data stamp, a non-`--dev` xbind for the
    password step) for screens whose every word is already pinned.

- **D234 — Previews: xbind renders a tile or a screen as a person,
  read-only, in a confined browser (2026-11-15; issue #51).** The workspace
  agent has to see what its person sees, and a person (or `bx`) wants a
  picture of a tile without opening a browser. Spike S3
  (`plans/wsagent/s3-preview.md`) showed it costs about 1.5 s and 0.4 GB a
  render; this is the production form. Owner's calls are marked (O1–O8).
  - **The route.** `POST /api/xbin/preview {tile | screen, shell?, at?,
    viewport?, wait?, fullPage?}` → a PNG, a text rendering (an
    accessibility tree per frame), console errors, failed requests, the
    final URL, the browser's build and a fixed `notice`; `GET
    /api/xbin/preview` → availability and limits. Classes: primary-only for
    the POST (a preview shows what people see, so a non-primary
    deployment's credential gets 403), partition-neutral (it renders as the
    person behind the call).
  - **Who (O5, O8).** `previewPerson` (internal/server/preview.go) is the
    one function that decides: a person for themselves (browser session,
    the app's bearers), a person's terminal for its own tile only; never
    the root token, a tile, a view-as session. The delegate's case is added
    there when delegation merges. Admins who want someone else's view use
    view-as: a preview is never of another person.
  - **The session (O1).** A view-as session whose viewer is the reserved
    `~preview` (`auth.PreviewViewer`): `ReadOnly()` holds, so every write
    gate and every derived credential is read-only with no new claim in any
    wire form. `Principal.ViewAs()` separates "someone else is looking"
    from "read-only": privacy gates (a partitioned tile's document, its
    routing, its events, session history and names, personal binds) ask
    `ViewAs`, write gates keep `ReadOnly`, and every remaining direct read
    of `Impersonator` is classified act / carry / name in a test that fails
    on a new one. No account can take the id; the reserved viewer mints and
    redeems no view-as; a preview session is not listed, not persisted, has
    no "stop" and expires on its own.
  - **The transport.** One unix socket per render; xbind sets the session
    on its requests, by the cookie jar's rules (not to a tile origin, not
    on a request a sandboxed frame starts: `Sec-Fetch-Site`, or `Origin`
    on a WebSocket handshake). The socket refuses non-GET, terminals and
    sign-in routes whatever credential arrives, and any Host that is not
    the workspace's. Read-only therefore holds by the credential alone and
    by the transport alone (tested separately).
  - **Scope (O4).** A tile render's socket admits that tile's files and its
    frame's calls; a screen render's the shell, the person's own reads
    minus tile source, git, checkpoints, backups and the vault, and the
    tiles on that screen (resolved from the person's layout and the org
    screens shared with them, read as the shell reads them). A tile that
    loads another tile's files renders without them.
  - **Sockets (O2).** An upgrade by a preview principal reaches the backend
    at `reader` (the read clamp; a role it can't narrow is refused). Plain
    GETs keep their role, so the picture is true. View-as is unchanged.
  - **Partitions (O3).** A preview opens the person's own partition
    read-only and never makes one: a tile never opened answers 409.
  - **Tiles are told.** `X-XBin-Preview: 1` on every call
    (`xbin.Caller(r).Preview`), documented as the contract: a GET or a
    socket under it changes nothing. xbind can't enforce it inside a
    handler; the builtin tiles and templates were audited for it.
  - **Ready (O6).** `xbin.ready()` and `<meta name="xbin-ready"
    content="manual">`, additive. The render ends on the signal when every
    tile gave it, else when the network is quiet and frames are loaded; a
    declared tile is waited for about ten seconds.
  - **The sandbox.** `internal/preview` runs the rootfs's node and
    Chromium through `internal/confine`, unchanged but for a cgroup hook:
    an empty network namespace, one read-only bind (the driver and the
    socket), the answer over stdout only. Only the workspace's names
    resolve, to the socket; an https workspace gets TLS on the socket under
    a per-render key pinned by SPKI. No `--isolate` or no Chromium → 503,
    never a host run (D78).
  - **Limits (O7).** 1 per person, 2 per workspace, 45 s, 1 GiB:
    `XBIN_PREVIEW_PER_USER`, `_TOTAL`, `_TIMEOUT`, `_MEM`; `XBIN_PREVIEWS=off`.
    The memory cap is a cgroup leaf (killed at the cap, no `memory.high`)
    and needs delegation, as tile limits do.
  - **Chromium's own sandbox stays off.** Tried: it refuses uid 0, which a
    confined tool is in its user namespace, and an unprivileged process
    there can't write a nested namespace's uid map. Turning it on needs the
    sandbox init to exec a tool as a non-root uid of the range — not done.
    Mitigations: the scope, the empty netns, and the rootfs's Playwright
    now pinned (`PLAYWRIGHT_VERSION`, guarded by `make pins`). The residual
    risk is written down in docs/isolation.md §Previews: a page that owns
    the browser can read what the render shows and pass it to a backend it
    controls in a GET.
  - **Prompt injection.** The answer's `notice` says its content is data,
    not instructions; the agent's tool shows it with every result.
  - **Not done.** The shell still tries its saves under `readOnly` (they
    are refused; a failure toast can be in a picture); VM-backed sandboxes
    for the browser; a tile's non-primary deployment as a target; the
    delegate's route-class row (with delegation).
  - **After an independent review (same day).** What it found and what
    changed: (1) clamping only the role left backends that authorize on
    the person's level writable over a socket (the coding-sandbox's
    terminals) — in a preview every call, GET or upgrade, now carries role
    `reader` and user level `read`, `UserCanWrite()` is false, and the
    builtin tiles' sockets refuse a preview from any consumer; a custom
    role with no read form keeps its role on a GET and gets no socket.
    The cost is fidelity: a tile is drawn as its reader sees it. (2)
    xbind's own GETs with effects: a work-tree diff captured a checkpoint
    for any read-only session (fixed in a commit of its own, for master);
    the cross-tile branch could start a first partition and send a consent
    prompt; the model list dialled upstreams — all refused. (3) The answer
    is rebuilt in Go from a strict shape with byte caps; nothing the
    sandbox returns is passed through, the browser's name included. (4)
    The picture has a pixel budget checked from its header before
    decoding; the runner clips a taller page (`clipped`). (5) No
    enforceable memory cap → unavailable unless `XBIN_PREVIEWS=uncapped`;
    the sandbox's tmpfs mounts are sized in every case
    (`sandbox.Spec.TmpfsBytes`). (6) The person's plane on a screen render
    is an allow-list of the shell's reads, pinned by an end-to-end test
    through `leftOut`; an admin's render is a member's view (the
    workspace-wide lists answered empty, events refused, a `note`). (7)
    The socket honours only its own render's session, on every host. (8)
    `/whoami` no longer says `preview`; a tile must not draw differently
    for the header. The review also turned up, by its admin-screen test,
    that the first scope gate refused the shell's own frame token and so
    broke every admin's screen render.

- **D235 — The workspace agent's own page on the web: it shows, xbin's
  chrome grants (2026-11-15; issue #51; `plans/wsagent/ux.md`; package
  D2).** The chrome around it — the dock, the approval sheet, the change
  set, Needs you, pause — is D232. The conversation with a person's
  workspace agent is the agent template's page in workspace mode,
  `builtin-templates/agent/ws/`, framed by the dock.
  - **A page of its own, not a mode of agent.js.** `boot.js` chooses: on a
    sealed component's path (`xbin/<name>`, which no workspace can hold)
    it asks `GET /ws/state` after the kit check and loads `ws/page.js` when
    the mode is `workspace`. Rejected: a field on `GET /me` (the backend is
    another package's, and `/me` is read after agent.js has loaded half the
    app); asking every instance (one more call before every normal page —
    and `test/ci.mjs`, which takes the first call as "the app started",
    showed what that shifts); a branch inside agent.js (its static imports
    run the whole app first, and instances patch that file). The ws tree
    reuses the models (`model/session.js`, `model/fold.js`) and the
    template's chat window; it never imports agent.js's views, and a test
    pins that both ways.
  - **It grants nothing, by construction.** Every way out is a message
    to the chrome with ids only (`ws/dock.js`: `xbin:agent-open-request
    {id}`, `xbin:agent-open-changeset {id}`, `xbin:open-session {session,
    tile}`; in, `xbin:agent-context {tile | screen}` from the framing window
    only). The one exception is the backend's: where the person's
    preferences let a start through without a ticket (`start-defaults` →
    `ticket: false`), the brief's button reads Start and the click is the
    confirmation. Browser scripts assert that no Allow, Approve, Deny or
    Resume is ever drawn, whatever waits.
  - **Cards where the conversation made them, the window untouched.**
    `ws/place.js` maps the session's cards onto the fold's rows: a request
    in place of the call that filed it (by `callId`, else the call's own
    "Pending — request N"), a brief in place of `tile_agent_brief`, a tile
    agent after the request that started it, the plan once in place of its
    first call, an `ask_user` with `choices` as the kit's form; else after
    the line before it in time. A row may draw several cards or none, so
    the session's paging and the kit's window keep their indices.
    Rejected: a second list of blocks for the window (its `keep()` cuts by
    the fold's indices). Every JSON field it reads is pinned by a node
    test against the backend's Go source.
  - **Fields, never the model's sentences** (follow-up round, after the
    backend's a1c7c312). The context chip goes as the message route's
    `context: {tile} | {screen}`; requests settle from `by`, `grant`,
    `grantUntilMs`, `via`, `resultStatus`, `result`, `expiresMs`; refusals
    are `cards.refusals[]` by kind, each with the copy deck's words and
    ways forward; a question's `kind` decides its card — a redirect offers
    "Hand this to <tile>'s own agent" (`xbin:open-session {session: "new",
    tile, draft}`, the draft the person's own words) and "Tell me the
    outcome instead"; the quota banner and pause time are `state.quota`
    and `delegation.pausedAt`. The first version drew from the backend's
    prose (a first-line prefix for the context, outcome sentences, refusal
    phrases) because the fields didn't exist; that is gone. Two readings
    remain, pinned by the test: a request and a brief find their tool call
    by the call's answer ("Pending — request N", "Brief N for"), since
    `requests[].callId` is no longer set and briefs carry none.
  - **Kit, generic** (KIT 5): a plan's title, meta, note, numbering and a
    step's tag; a question's button words; the composer's accessible name.
    The page needs `NEEDS.ws` = 5; the normal page still needs 4.
  - **The recommendations of ux.md §15 that the page follows**, each in
    `CHOICES` (`ws/words.js`): a starter fills, never sends (Q8); no typing
    while paused (Q10); no session cap, archived fold under Older (Q17);
    "can't reach" after 3 s of a dropped stream.
  - **"xbin is updating"** is the stream's `bye` (the backend is being
    replaced) followed by a lost connection; back, the page says what
    continued and what an update cut off (`status: stopped`). A dropped
    stream without `bye` is "can't reach" — the draft stays and is not
    sent; Review… is off.
  - **Tested by faking.** `test/ws-stub.mjs` stubs the backend in
    workspace mode and xbind's connection view; `ws-page`, `ws-scope`,
    `ws-states` drive the page in Chromium, `hack/agent-template-ws-page`
    the pure parts. No UI harness pass: no holder component is registered
    on this tree, so no real workspace-mode backend can be framed by a
    real xbind; to re-run against one: the dock's frame, live `delegate`
    events, a real `bye` on an xbind update, the full connection view's
    frame check.

- **D236 — Give an agent a tool: the `mcp-server` template, `GET /tools`,
  required slots, a default coding agent that runs (2026-11-16; issue #51,
  plans/wsagent/journey.md G4 instance half, G8, G9, G10).** Building an
  MCP tile needed knowledge no page held (three comment lines in the agent
  template's manifest), the hook-up couldn't be checked without an
  approval, the default coding agent for an agent-started session was one
  the workspace's connector can't serve, and a fresh assistant opened
  under a popover of five rows.
  - **The template is the contract.** `builtin-templates/mcp-server`: a Go
    backend on the zero-dependency sdk (no third-party module: it builds
    with no network), MCP over streamable HTTP at `POST /mcp` —
    `initialize` with version negotiation (2025-11-25, 2025-06-18,
    2025-03-26, 2024-11-05; the client's when spoken, else the newest),
    `ping`, `tools/list`, `tools/call`, notifications 202, batches, JSON-RPC
    errors, a tool's failure as `isError` (the model reads and corrects it,
    rather than a protocol error). Stateless: no session id, because the
    agent's client initializes before every call and a backend restarts
    between any two. A tool is one function and one line (`tools.go`), the
    example `roll_dice` (readOnlyHint). `"agent": "full"`: reads free, each
    `tools/call` by a person's agent approved by them; narrow it for tools
    that act. The manifest provides `mcp` from the first second, so a
    binding is valid before anyone wrote a tool — what lets a plan create,
    bind and brief in one batch.
  - **`docs/mcp.md`** is the page docs_search must find (a test holds it
    first for eight queries); two lines of the agent's map are generated
    from it; `tile_agent_brief` takes `template: "mcp-tool"` with the
    tool's name, arguments and result and fills done-when, check-by and
    leave-alone — the always-true parts live in code, not in a model's
    memory.
  - **`GET /tools` on an agent instance** answers what a conversation
    would be offered now: per class every tool with its source, per MCP
    server where it comes from and whether it answers (a live
    `initialize` + `tools/list`, reused 10 s; a URL-connected server is
    never probed, since its sign-in may refresh a token). Nothing stored;
    no header, token or address credential, errors' URLs cut to scheme,
    host and path. It is the one route of the template opened to a
    person's workspace agent at its call's role (`agentReadOpen`): every
    other needs `admin`, which an agent's call never has. Rejected: opening
    all of `agentMay`'s reads the same way — each needs its own look.
  - **`"required": true` on a request slot** (the agent template's `llm`).
    Pending rows say `required`, and `optional` once every required slot
    is bound; a tile that marks none has no optional rows, so nothing
    changes for any tile today. The shell then shows optional slots and
    grant requests as one line in the card's flow above the tile, not a
    popover over it; `<bx-bindings>` (xbind-served, so old shells get it)
    folds optional rows behind one line. Rejected: hiding optional rows
    from `/bindings` (old shells would lose them, and dismissals would be
    pruned); folding grant requests of tiles that mark nothing required.
  - **start-defaults' default** with no saved choice is the first allowed
    harness that can run as things are (a sign-in a session saw, or the
    connector), else the first allowed; the saved choice wins; each
    harness says `noSignIn`. Rejected: changing the catalog's order — a
    person signed in to Claude Code keeps it first.

- **D237 — The first-run sheet: one sheet from the login URL to the
  agent's dock, and the host's preset for workspace agents (2026-11-16;
  issue #51; `plans/wsagent/journey.md` G3, G5, G7).** The owner opens the
  login URL and lands in the shell as the bootstrap token, which has no
  agent; today's path to a useful agent is the vault banner, an account in
  the admin console, a sign-out and in, and three setup steps (17
  interactions of the measured 49).
  - **One sheet, xbin's own chrome, in the bootstrap state only.** The
    owner token's browser session (its cookie: not bx's bearer, a tile,
    view-as, `--no-auth`) in a workspace with no accounts at all —
    `GET /first-run {bootstrap}` answers it, so the shell never decides it.
    A workspace with any account (an invited one included) and `--dev`
    (its seeded admin) never see it. "Not now — set up by hand" is
    remembered in that browser only (localStorage), and everything is
    then as before. The sheet is `/vendor/bx-first-run.js` (light DOM, in
    `document.body`, so a password manager sees an ordinary form); the
    scaffold's shell only asks and mounts it (`shell-first-run.js`), and
    keeps its own first-run hints (the "Secure this workspace" card, the
    alerts) off while it is up.
  - **The ordinary routes, in order, and one new one.** `POST /users
    {role: admin}` makes the account — its password rules, defaults and
    audit line; then `POST /first-run/session {id, password}` swaps this
    browser's token cookie for the account's session in one step; then,
    as the new account, `POST /vault-unseal` (when the vault is
    unconfigured and the host doesn't unseal it) and `PUT
    /delegate/workspace {enabled: true, who: "me"}` (when a model is
    connected and the switch was never set). The swap is a sign-in no
    wider than `POST /login`: the account's own password, the owner
    token's browser session only, the bootstrap account only (the
    workspace's ONLY account, an enabled admin, never signed in, made in
    the last 15 minutes), same-origin by Fetch Metadata (else Origin),
    throttled with `/login`, audited. So it can't open a session for an
    account that existed before or was ever used. The token stays the
    bootstrap credential — its browser sign-in until an admin turns token
    sign-in off (the sheet says so, and where), the token itself until it
    is rotated. Rejected: one route that creates and signs in
    (a second account-creation path to keep in step with `POST /users`);
    `POST /login` from the sheet (it would do, but nothing narrows it to
    the bootstrap account); the vault first (a failure would then leave
    nothing made; the sheet makes the account first, and a vault or agent
    step that fails is said as what is left, never a state that locks the
    person out — they are signed in by then).
  - **What the button does.** With a model (the host's or an admin's) and
    the switch never set (`workspaceAt` absent) — or agents on already (an
    admin's switch, or the host's file leaving who to admins) with nobody
    given one, where it sends only `{who: "me"}` — the primary button reads
    "Create my account and turn on my workspace agent" and a quiet one
    makes the account without it; where the host's file gives admins or
    everyone one it only makes the account, and where an admin set agents
    up already or the host turns them off it leaves them; without a model the sheet says the
    agent needs one (`/xbin/llm`) and the button is "Create my account".
    "Everyone" is never chosen here. After it the shell reloads as the
    account and, when the agent was turned on, opens the dock and gives
    the agent's composer the keys (the dock's `focusComposer()`: the frame
    focused and a cleared `xbin:agent-context`, which the page answers by
    focusing its composer — once its store has booted, when the context
    came before the composer was drawn, as it does on a first open). The
    reload lands on `/`, not the token's screen, which isn't the account's.
    `/xbin/system` shows a host-locked who read-only.
  - **The host's preset: `"workspaceAgent"` in `XBIN_LLM_CONFIG`.** Beside
    the connector's settings, read and validated with them
    (`internal/llm/hostagent.go`: a misspelling stops the boot, a bad
    change is refused and the last good file stays), and locked as they
    are: `false` locks agents off; `true` locks them on and leaves who to
    admins; `{"enabled": true, "who": "admins" | "everyone"}` locks who
    too. "admins" is a new value: every admin account with no agent and no
    entry of its own gets one — at boot (the key first appearing), on
    every `users` event (an admin made, or made an admin) and when the
    file changes. xbind keeps it in force by writing it (the switch by
    "host", the entries), so every reader of the switch reads the host's,
    and records what it wrote (`data/hostagent.json`) to take back exactly
    that: an entry it gave when its person stops being an admin or the key
    stops saying "admins", the defaults' entry it added when it stops
    saying "everyone", and, when the key goes, the switch back to the
    workspace's own setting from before (off if never set; as it is if the
    host never changed it). An entry a person or an admin made is never
    removed, lowered or overwritten (review finding 3);
    `GET /delegate/state` and `GET/PUT /delegate/workspace` carry `locks:
    {enabled?, who?: {locked, reason}}` (the connector's shape) and a PUT
    of a locked key is 409. The chrome draws "Set by your host" on the
    setup steps and says the host turned agents off. Rejected: an env
    variable of its own (a second file and lock model for a host to
    learn); overlaying the host's value at every read of the switch (the
    delegation package's readers are many; writing it keeps them one).
  - **Not built.** Shells from before keep today's path (no hook; xbind
    rewrites no HTML); the iOS app's first run (the app joins a workspace
    that has an account — `plans/wsagent/journey.md` §6e says what a
    native sheet would need).

- **D238 — The plan: multi-step work is one change set, reviewed once
  (2026-11-16; issue #51; `plans/wsagent/journey.md` G1, G2, G11, G12 and
  G6's mode on the line; §9 there).** Through the agent the journey took
  three prompts, two sheets and a review, with three dead ends: an admin's
  `tile_create` was refused after approval, the admin opt-in sat two menus
  away, and every step was a sheet of its own.
  - **Two more kinds, on a route of their own.** `tile.create {template,
    path, owner?}` and `agent.start {tile, brief, harness?, mode?}` join
    the admin kinds in a change set proposed through `POST
    /delegate/plans` (`plan: true`). `POST /delegate/changesets` and its
    sets are untouched — its 403 without the opt-in, its step-up for every
    approval, its closed list of six — so nothing changes for a workspace
    until an agent proposes a plan. Rejected: a flag on the old route (one
    body, two sets of rules); letting the old route take the new kinds.
  - **Later lines name earlier lines' tiles.** xbind describes a line that
    names a tile an earlier `tile.create` line makes from the template's
    manifest (`deferred`, `needs`), and judges it by the handler's own
    check when it is applied, after the tile exists: stale unless the
    sentence is the same and no warning appears that was not shown. Only
    what a new tile needs wired is planned ahead (http slots to tiles and
    `xbin:llm`, a start); the rest waits for a plan after it exists.
    Rejected: an overlay over the registry (every check that reads a
    component would have to learn of tiles that are not there).
  - **Personal or an admin's.** A line is personal when the person could
    do it by hand with no admin: a creation their own rule allows (the
    delegate-clamped check — and an org only where they hold Create), a
    binding between tiles they own (D88; never `xbin:llm` or a named set),
    a start. Grants, org shares and limits stay an admin's whoever asks.
    Personal lines apply with no step-up, and only while they are still
    personal (`TestPersonalLinesNeedNoAdmin`,
    `TestPersonalLinesOnPlannedTilesNeedNoAdmin`,
    `TestPersonalLineThatBecameAnAdmins`). An admin's line needs a recent
    sign-in and the admin's own tick (it starts unticked, "applied as
    you"): that is the consent for that line of that plan. The standing
    opt-in (`adminChanges`) is not asked for on a plan's review — first it
    was offered there, a click the owner's bar counts — and stays what
    lets an agent READ admin state: of a line that takes an admin, or that
    xbind can't apply, the agent, its conversation and its page read
    xbind's sentence and the result, nothing of the state behind it,
    unless the person opted in (`TestPlanShowsTheAgentNoAdminState`).
  - **No Done.** After an Apply in which every chosen line was applied
    the review closes itself and the conversation's card keeps each
    line's outcome; a failure keeps the results open until the person
    closes them.
  - **A creation says what the template gives.** The line's effects are
    read from the template's manifest — a use of something in the scope
    the tile lands in is its own grant, so it is a warning (`ACCESS`), as
    are endpoints for the outside (`EXPOSES`) — and the line is pinned to
    that manifest (`pin`), as a start is to its network and API access: a
    template edited, or a start resolving differently, by Apply is stale.
  - **Needs an admin.** For a person who is no admin such a line carries
    xbind's sentence and nothing of the state behind it (an agent could
    otherwise read bindings it may not see by proposing them), can't be
    chosen, and `…/ask` — the person's own act — copies it to every
    workspace admin as a set `from` them, described as that admin would
    apply it; the first to decide ends the other copies and the result
    returns to the asker's line. Only the admin's own session reads such a
    set: not their agent, not its page.
  - **Bound to its conversation.** A set keeps the agent session that
    proposed it; a start runs as that conversation (the tile agent is its
    to follow), is refused when its taint forbids the target's model or
    when it is over, and starts on the coding agent and mode that were
    shown (pinned when the line named none).
  - **What an agent may touch.** A tile's agent level governs an agent's
    calls to the tile's API and its reads of the tile's data; managing a
    tile (its bindings, a grant, creating it, starting its own coding
    agent) is governed by the person's rights and their approval on xbin's
    review. So a line about a "read" tile is proposed, and says "this
    tile's author marked it read-only for agents: this changes how it is
    wired, not its data" (the agent template's instances are "read"), and
    "off" refuses a line on either side of it — as consumer or provider,
    source or target. Every tile a line names is also held to the
    proposing conversation's scope, to what its person can read (one
    answer for a hidden tile and a missing one) and to its orgs' agent
    rules, when described and when applied.
  - **G1.** Under delegation an empty owner is the person's, for an admin
    too. `POST /templates/new`'s checks are one function the handler, the
    dry run and the request's preview share; every `DelegateAct` row has
    the handler's narrowing as a dry-run judge or is listed with why it
    needs none (`TestDelegateDryRunJudgesEveryAct`).
  - **G11, G12.** xbind writes a change's before and after in words
    (`beforeText`, `afterText`); the agent's backend notes the turn it
    last told its conversation of (`told_turn`, forward only).
  - **The agent.** `plan_propose` beside `admin_propose`; the prompt says
    when (work that creates or binds is ONE plan), and that an applied
    plan is followed through and checked before "done". A single request
    for a step of an open plan files nothing.
  - **Measured.** `journeyAgent`: 13 interactions to the agent's "done"
    (36 before, 49 at first), one prompt, one review of five clicks.
  - **Not built.** Answering a tile agent's permission requests from the
    dock (G6's other half); changing the coding agent on a plan's start
    line; asking org admins (only workspace admins are asked); telling the
    asker's conversation by itself when an admin decides (`admin_changes`
    reads it).

- **D239 — The workspace agent on the web and with MCP servers:
  workspace policy, org rules, the person's settings; xbind fetches and
  speaks MCP (2026-11-16; issue #51; `plans/wsagent/web-mcp.md`).** The
  owner: "Web access/MCP — let's make this configurable in agent settings
  + have workspace policy."
  - **Three layers, each narrowing the one above.** The workspace policy
    (`PUT /delegate/workspace` `web`, `mcp`; off by default), preset and
    capped by the host's one deployment file (`XBIN_LLM_CONFIG`'s
    `workspaceAgent` key, beside D237's `enabled` and `who`); the org rules (`web: ask |
    allow | never`, `mcp: any | org` in `Org.Agents`); the person's
    toggles in Preferences (`PUT /delegate/state` `web`, `mcp`,
    `mcpReadOnly`), widening and so armed like Allow. The host's mode is a
    ceiling and a preset, not a lock against narrowing: turning a
    capability off is never what a host must prevent. One host file, not two: `web` and `mcp` are members of
    the `workspaceAgent` key (parsed with it in `internal/llm`), and
    `locks` names the held settings by their `PUT` names in the one locks
    map; a write past a ceiling is `409 {settings}`. Rejected: a file of
    its own (`XBIN_WSAGENT_CONFIG`, this change's first version), and
    `lockAll` for these keys — the switch and who are what locks outright.
  - **xbind fetches, the sandbox stays "model only".** `POST
    /delegate/web/fetch` (an act): GET only, no credentials, addresses
    checked when the socket connects (no rebinding), redirects judged hop
    by hop, 2 MiB / 20 s, a type list, text out, a per-person limit, an
    audit row per fetch. Rejected: giving the backend's sandbox a network
    and filtering there — the policy, the org rules and the taint are
    xbind's, and a sandbox network can't see a conversation's taint.
  - **A URL is a way out.** A conversation that holds any org's data —
    the tiles in no org included — fetches only a URL its person approved
    once (`kind: "web"`), unless every org it holds allows the web
    outright; one that holds an org's data whose rule is `never` loses the
    tool. No standing approval of a URL: a URL is the data.
  - **xbind is the MCP client for a tool's call.** To judge a
    `tools/call` — which tool, its `readOnlyHint`, the tile's agent level
    — xbind must read it, and the tool's annotation must come from the
    server, not from the agent. So `POST /delegate/mcp/call {server,
    tool, arguments}`, xbind calling the MCP tile as the person. The
    template's own MCP client is reused for the reads (`initialize`,
    `tools/list` on the tile's endpoint, through the gate). A tool asks
    the first time; "always for this tool" is a standing approval of
    scope `tool`.
  - **Search only where the provider has it** — a native search tool of
    an upstream an admin marked, refused by the connector unless the
    session's reach allows it; never a third-party search service. Not
    built in this change: `web.search: true` is refused "not available
    yet", and the reach's `search` is off.
  - **The reads of an MCP server are reads** (the journey plan's G4): on
    a tile's declared endpoint, exactly `initialize`, `ping` and
    `tools/list` (one JSON-RPC request) pass unasked; every other POST
    there is refused, so a tile-call ticket or standing approval of the
    endpoint never covers a tool.
  - **Not yet**: `web.mode: "full"`, `web.search` and `mcp.mode: "listed"`
    (external MCP servers with credentials held by xbind) are refused with
    "not available yet" rather than half-built.
- **D240 — Outside MCP servers for the workspace agent: listed by an
  admin, spoken to by xbind, a way out like a URL (2026-11-16; issue #51;
  `plans/wsagent/web-mcp.md` §6.1).** The part D239 left out
  (`mcp.mode: "listed"`), as the owner asked for it next.
  - **An admin lists them; xbind holds the secret and is the client.**
    `mcp.servers` of `PUT /delegate/workspace`: `{id, name, url, auth:
    none | bearer | header, secret (write-only), note, orgs,
    privateNetwork, plainHttp, trustReadOnly}`. The secrets live in the
    LLM connector's sealed envelope, now `internal/vault`'s `SealedMap`
    (one implementation for xbind-held secrets), under a label of their
    own; reads say `hasSecret`, and whatever a server answers is scrubbed
    of its secret before the agent, its page or the model reads it. The
    host's file may preset the list — and then locks it, unlike a mode:
    a list is the addresses that leave the workspace — naming secrets by
    `secretFile` (as an upstream's `keyFile`) or `secretEnv`. Rejected:
    giving the agent's sandbox the server's address (its network stays
    "model only", and the org rules and taint are xbind's), and the
    agent naming a URL (only the admin's list is ever dialled).
  - **The web's dialer, one host per server.** Requests go through
    `internal/webfetch`'s guarded dial to the listed host alone (checked
    when the socket connects), TLS verified, redirects only to the same
    origin, 1 MiB and 20/60 s, an event stream read within those until
    the request's answer. A server's own requests (sampling, elicitation,
    roots) end the call: xbind is a client for tools only. A private
    address needs the admin's explicit `privateNetwork` (link-local, the
    metadata address, stays refused). The session id is xbind's, per
    person, server and conversation.
  - **Sending arguments out is the web's way out.** From a conversation
    that holds an org's data a call is approved each time (no hour or
    always), unless the org trusts the list (its rule `mcp: "listed"`)
    or the server is listed with that org (`orgs`: it counts as inside).
    The org rule grows to `any | listed | org | never`, strictest
    `never > org > any > listed` — `listed` is the one loosening value,
    as `web: "allow"` is. What a server answers taints no org but marks
    the conversation as having read the web.
  - **A tool's first call always asks**, the standing approval pinned to
    its definition as for a tile — and the key of what is allowed is the
    server's id and a hash of its URL, so an address that changes (or an
    id reused for another server) is allowed by nobody. "Read-only tools
    don't ask" doesn't reach an outside server unless the admin trusts
    its marks (`trustReadOnly`, off by default): a `readOnlyHint` there
    is an outsider's claim. Listing a server's tools is free once the
    person's MCP setting is on and the server is visible to them.
  - **Not yet**: OAuth sign-ins to an outside server, its resources and
    prompts, and the server's `GET` stream.

- **D230 — Coding-agent sign-ins are held by xbind: one sign-in per
  person serves their sessions on every tile, sealed under the vault, put
  into a session only where nobody else can change what it runs
  (2026-11-16; issue #51; `plans/workspace-agent.md` §5.7,
  `plans/agent-dedupe.md` B4/F5; spec `plans/wsagent/signin-store.md`).**
  internal/signins (store, flows, the confined runner), sdk/acp guided.go,
  internal/term signin.go, internal/server agentsignins*.go,
  web/agent-signin.js; docs/agent-signins.md, docs/protocol/signins.md.
  The owner: "That's for agents like Claude Code? Would say do now, very
  important to UX." Lifts D179's saved sign-ins out of the agent template
  into xbind and extends D178's guided strip.
  - **Before.** A subscription login lived in one place at a time: the
    `$HOME` of a person's terminals (`claude auth login`, D178) or one
    agent-template instance's partition vault (D179). A session the
    workspace agent started on a fresh setup stopped at "sign in first".
  - **A per-person store sealed like the connector's keys.**
    `data/signins/<hex(user)>.json`: metadata in the clear (so the list,
    the admin's counts and "the vault is sealed" work while sealed), the
    secrets sealed whole under a barrier subkey of the person's own. No
    read returns a secret or a part of one — not "last four" either; the
    only way out is the store's `Use`, called by xbind's own session
    start. Rejected: the workspace settings file (a secret is not a
    setting), a tile's vault (a tile's code reads its own vault), one
    workspace-wide file (one person's write would re-seal everyone's).
  - **The guided flow runs in a throwaway confined sandbox.** xbind runs
    `claude setup-token` itself through `internal/confine`: the base
    image, no tile, no home, no layer, an empty `HOME`, internet egress, a
    1000-column terminal. Nobody can enter it and nothing a tile wrote is
    in it — stricter than D179, which had to mint in the person's own
    sandbox. Never a copy of a CLI's credential file (D179: refresh tokens
    are single-use). So only Claude Code has a guided flow: Codex, Gemini
    and OpenCode have no mint, and take a pasted key. The plan's "and its
    equivalents for the other harnesses" names something that doesn't
    exist.
  - **Into the adapter's environment, through the spawn frame.** The path
    the LLM connector's key takes (D226): to the agent host, set on the
    adapter alone — not the sandbox spec, not PID 1, not a terminal. A
    setup-token is already the least-exposed form Claude Code has (model
    requests only); nothing shorter-lived exists. Codex needs ACP
    `authenticate` and then writes `auth.json`: the host gives that
    session a private `CODEX_HOME` in the sandbox's own `/tmp` (links to
    the person's `~/.codex` but for `auth.json`), so the file is never in
    the shared home — rather than D179's "write it, then remove it".
  - **The shared-tile rule (the hard part).** Each session is a sandbox
    of its own, so a co-user can't read another's environment — but they
    can change what it runs: the tile's shared environment layer holds
    the binaries, the tile's directory the project's hooks. So a saved
    sign-in goes in only when the session is the person's own (their
    sign-in — never view-as, a component, the root token), sandboxes are
    on, and nobody else can change the tile's code: no other non-admin
    holds write level or more, by any source, on the registered tile the
    session's directory lies in (`Broker.SigninOthers`). Partitioned tiles
    are not exempt — a partition isolates data, and the tile's directory
    is bound read-write into every partition's sessions (the first cut
    exempted them and judged the directory as written; the review of
    2026-11-16 found both). A session the workspace agent starts gets one
    only when the person's approval named it in xbind's words and the
    ticket bound its id: the agent steers that session, so its model can
    get the credential — redaction (the joined stream, separators,
    base64/hex, credential shapes) lowers accidents and is not a
    boundary; the approval is. Otherwise it is left out, the session says
    why and offers the connector or the tile's own login.
    `term.signinPlanFor` decides; the UI repeats it. A session that
    carries one is its person's alone — admins and view-as get no pass to
    drive or read it, live or in history — a restart never widens what it
    was started with, and it
    is ended when someone else becomes able to change its tile, or the
    switch goes off. Rejected:
    injecting everywhere (the brief's worry is real: one hook in a shared
    tile takes a year-long token); counting admins as "other people" (in
    any workspace with two admins nothing would ever be injected, people
    would fall back to the `$HOME` login — a full login with a refresh
    token, readable by the same code — and an admin can change any tile
    anyway: they are in the trust base, D179 N20); a private layer for
    such sessions (the person would lose the tile's installed tools, and
    the directory's hooks would still run).
  - **An admin can't take the sign-ins by resetting the account.** A
    credential someone else makes for a person (a password, a sign-in
    link, an SSO email) removes that person's saved sign-ins. Without it
    the store would be one password reset away from any admin. A deleted
    account's file goes at once and the account stamp keeps a later
    account under the same id from reading it; a disabled account's are
    unusable.
  - **A removed sign-in ends the sessions running on it.** They hold a
    copy in their environment; ending them is the only way "removed"
    means anything inside xbind. The credential stays valid at its vendor
    until the person revokes it there, and Remove says so.
  - **What xbind keeps is redacted.** The session's exact secret in any
    frame from the agent host becomes `[saved sign-in]` before an event
    is logged, published or written to history: an admin, the workspace
    agent's model and a backup never see it. The harness's own model does
    see what its tools print — stated, not solved.
  - **Policy.** A workspace switch (default on), the host's
    `"agentSignIns"` key beside `workspaceAgent` (set = locked), the
    orgs' harness lists as before; admins see counts and metadata per
    person without names, and revoke.
  - **One element.** `<bx-agent-signin>` keeps its URL and its D178
    properties and gains the server-driven card, the list and the chip;
    `signin-scan.js` stays served and is no longer used by new code.
  - **The consumer interface is designed, not built.** "A component never
    receives the secret as data" can't hold for a component that controls
    the sandbox its coding agent runs in: it can read that process. So
    the interface is the person's consent per component, a single-use
    grant, and redemption by the tile-sandbox runtime at a launch it
    performs — the agent template's own store stays the fallback and
    existing instances are untouched. Left for a change of its own.
  - **Not chosen:** a proxy that holds subscription credentials (D179's
    policy stands); validating a pasted key against its vendor (xbind
    calls no provider); showing a hint of the secret; a per-tile opt-in
    for shared tiles (possible later: the person's informed choice).
  - **Changed 2026-11-17 — used by default; "I trust this tile's source"
    where the source isn't only the person's.** The owner, a day after
    the strict rule shipped (v0.3.80): "maybe let's default sign-in, AND
    on tiles which were created by different users have a 'I trust this
    tile source' with a small risks explanation." The shared-tile rule
    above ("only where nobody else can change the tile's code") is
    REPLACED: it left a team's shared tiles — where people work — with no
    sign-in at all, and people fell back to the `$HOME` login, the
    broader credential. Now the default sign-in goes into a person's own
    sessions; on a tile whose source is not only theirs it waits for
    their answer, once per tile. Two conditions make a source not only
    theirs, kept apart in the code: (1) the tile is owned by someone
    else — a person, an org, the workspace — which is the owner's
    sentence; (2) someone else who isn't an admin can change its code
    (write level, any source, partitioned tiles too) — the coordinator's
    addition, because a file a co-editor plants runs with the credential
    just the same; one line turns it off (`signins.CoEditorsNeedTrust`).
    Trust is per (person, tile identity — the directory's own, as waiting
    plan lines pin it), kept with the person's sign-ins, listed and
    revocable, and re-asked when its basis changes (a new editor, another
    owner, a re-made tile); only the person gives it, in xbin's chrome —
    the card, or the ticked trust line of a start they approve — never an
    admin, an owner, the agent or a page message; a workspace switch
    (host-lockable) can forbid trusting. A workspace-agent start under
    "start without asking" now gets the default on the person's own and
    trusted tiles and never into an untrusted one; a start on a tile the
    same plan creates as the person's own names their default. Kept from
    the review of 2026-11-16: restarts never widen, sign-in sessions and
    their transcripts are their person's alone, masking on the joined
    stream, the sweep, the structural guard against real CLIs in tests.
    **The owner accepted the risk model on 2026-11-17**: on the person's
    own tile nobody else can edit, only code they put there runs with the
    sign-in; after trusting, the people the card listed can read it
    (spec §9, residual 8). Rejected: asking on every tile (the default is
    the point); implying trust by approving a start (an approval is of a
    start, not of a tile's source — the line is separate and unticked);
    trusting a path (a tile made again at the path is another tile);
    letting a tile's owner or an admin vouch for it (the credential is
    the person's).
  - **Changed again 2026-11-17, after the independent review of the
    trust rule** (the coordinator's decisions A and B, and findings 1–7).
    **A. A session the workspace agent starts never carries the person's
    sign-in unless the person ticks it, each time** — "start without
    asking carries the default" above is REVERTED. The reviewer confirmed
    in code that the agent drives the sessions it opens, nothing refuses
    its prompts to one that carries a sign-in, redaction is best-effort
    and a file written in the tile skips it. So: never under the
    preference, on any tile, with no sub-preference; on an approval or a
    plan's start line, "Use my ‹harness› sign-in for this session" is a
    line of its own, unticked, warned, saying the agent directs the
    session; the trust line goes under it and only with it; unticked,
    the session runs on the workspace's model — the owner's original
    decision for harness auth, "connector by default + sign-ins held by
    xbind". The person's OWN starts keep the default-on rule. **B. A
    workspace-owned tile needs no trust for a workspace admin** while no
    non-admin can change it — keyed on the stored role, so a demotion
    sweeps; not extended to org tiles. **Trust is void when its basis is
    seen to change, and stays void** (finding 1: a stateless "editors ⊆
    then" check let mallory gain write, plant a hook and leave); a move
    is a change (5); **an answer is bound to a basis token** and a card
    re-arms when its content changes (2); the trust switch gets the
    host-file latch (3) and its own file, which a downgraded xbind never
    rewrites (7); people are shown by account id with the display name
    beside it, all of them before the button can be used (4); the
    agent's credential learns that a sign-in exists and nothing else
    (6). Rejected: reviving a void trust when the tile is back as it was
    (the gap is exactly when something was planted); hashing the basis
    alone for staleness (a gain and loss between two looks hashes the
    same — hence the event-time void); a "use my sign-in for agent
    starts" preference (it would be the default again). **Open, with
    the owner** (the reviewer's HIGH): one `$HOME` is mounted read-write
    into every session, so code in an untrusted tile can plant
    `~/.claude/settings.json` hooks, `~/.gitconfig` or `~/.bashrc` that
    run later in a session that carries the sign-in — in the threat
    table as an open residual (§9, 10), not changed here.
- **D242 — A failed start retries by itself (2026-11-16; the postfix
  report: a tile sat `failed` for eight days after one slow start).** The
  owner: "a failed start retries by itself." Until now every start failure
  stayed failed until the next save; only a crash after a healthy run
  restarted by itself.
  - **Only what can clear by itself.** Retried: the process was alive at
    the health deadline — it never listened (also while waiting on xbind:
    the grace of 52d21da2 was used up) or listened and never accepted — a
    launch that met a transient errno (`EAGAIN`, `ENOMEM`, `EMFILE`,
    `ENFILE`, `ETXTBSY`), and an exit before it listened once (a second
    one in the series is a crash loop). Never: a build or manifest error,
    a refusal by policy, a hold or a limit, xbind shutting down, anything
    else (`retryable`, internal/runner/retry.go).
  - **Three retries at 10 s, 1 min, 5 min**, then plain `failed` with the
    last reason, as before. The alwaysOn restart's mechanism — a one-shot
    timer per deployment, nothing polls — on the engine's seam (`after`),
    so the tests fire it. Each retry goes through `runCurrent` like a
    request after a save: the record's code, its build, its launch spec.
  - **What resets.** A save or grant (`Changed`), a deploy or restart (the
    build turn), a healthy start: the count is zero again and a pending
    retry never starts (an epoch on the state). A stop, a removal and
    shutdown cancel it; a retry that comes due while the tile builds,
    may not run (held, disabled, sealed) or xbind stops starts nothing.
    A request meanwhile gets the failure, as before: demand never
    shortens the wait, so a polling client can't turn it into a loop.
  - **Additive wire.** The state stays `failed`; rows gain `retry
    {attempt, of, at, inSec}` (`/backends`, `/runtime`, `/tile-status`);
    a `backend-retry` event follows the primary's `build-error`; the
    frame's `buildRetry`. An older shell draws plain `failed`. Not timed:
    people's partitions (their next request already retries), a failed
    deploy or restart (its answer is the deploy's; the previous generation
    serves).

- **D243 — The MCP tile is built, not stamped: no `mcp-server` template,
  the docs carry the interface, and a plan's binding waits for what a
  tile agent writes (2026-11-16; issue #51; `plans/wsagent/journey.md`
  §10).** The owner: "why mcp-server template? Shouldn't be needed, really
  it's just clutter-ish for users, maybe useful as a docs artifact for the
  interface."
  - **The template is removed; the example and the page stay.** It landed
    the same day and is in no release, so nothing in the wild has an
    instance and there is no retired-template entry: `POST /templates/new
    {source: "mcp-server"}` is the 404 of any unknown template. Its content
    is `examples/mcp-server/` — one file, so that `docs/mcp.md` can carry
    it whole, held to the same bytes by `TestDocsMCPServerIsTheExample` —
    and the page is the interface (manifest, wire, errors, version
    negotiation, `readOnlyHint`). Rejected: keeping a richer multi-file
    example (the page could not carry it, and a page that summarises code
    drifts from it); a "Go backend" starter template (one more template is
    what was objected to; `starter` plus three files a coding agent writes
    is the path).
  - **A line that waits (`planwait.go`).** The tile a plan binds to
    provides nothing until its coding agent has written the manifest; a
    second review for one binding would be the chain of sheets a plan
    replaces. So a `binding.set` to a tile that declares nothing of what
    the slot wants, *after* an `agent.start` line in that tile, is approved
    with the plan and applied by xbind itself, as the person, when the
    tile's manifest declares exactly what was approved — pinned to the
    consumer's slot, the provider, and the provide's kind, service and
    role (`reader`: the least a tool's caller needs; a coding agent that
    declares a wider role, another kind or the service twice is not bound,
    and the line says why). It lapses after 24 hours; the person or their
    agent taking the plan back, undo, the agent's end, either tile deleted
    or changing owner, and the slot being bound meanwhile cancel it; every
    Apply-time check runs again at the moment it would apply and a refusal
    cancels it; a pause holds it. At most once (`waitMu` and the item's
    result); audited as a line of the plan (`under: "waits"`, `"waited"`).
    **Only a personal binding waits** — between the person's own tiles.
    A line that takes an admin's rights is approved with a recent sign-in,
    and that sign-in must not reach 24 hours ahead: it never waits, nor
    does any line of a request to the admins. Such a binding is blocked
    with xbind's words for what to do (`later`: propose it again, in a
    plan of its own, once the tile provides the interface), which the
    agent reads. (First built with admin lines waiting; reversed in
    review.) Rejected: letting any line wait (only what a tile agent must write is
    a reason to; `TestOnlyABindingWaits`); binding at once to a tile that
    provides nothing (the handler refuses it, rightly: a binding is a
    grant of a role the tile does not yet define); a standing "bind
    whatever it provides" (a coding agent would choose the role).
  - **What the review promised holds after the line fired** (review of
    7d17c1ff). The approved role is recorded with the binding
    (`bindingCaps`) and is the most it grants whatever the tile declares
    later; the bind re-reads the tile under the lock it writes under. The
    line is held to its two tiles' own identities, not their paths (a
    tile made again at the same path is another tile). It is watched only
    once its set is written, and every stop of its person's agent but a
    pause or a hold ends it, judged at the line — not left to each stop
    path to remember. Of a held line the agent reads one fixed sentence;
    the mismatch is the person's. Taking a plan back ends what it asked
    of the admins.
  - **The start must come before the line that waits on it.** The line
    needs the start (it is applied only with it), and without one the
    binding is blocked as ever: nothing waits on a tile nobody is
    building.
  - **The permissions are answered in the dock.** A tile agent the
    workspace agent started asks its person, not the agent; the dock's
    Needs you draws each request with the chat kit's permission card and
    the answer is the person's own call (`bx-agent-permits.js`). "Allow
    always" is offered only where xbind scopes it to a session rule, as in
    the tile's window.
  - **Counts.** `journeyAgent` 13 to "done" (11 with the template, which
    built nothing); `journeyManual` 28 (21).
  - **Not built:** the start line's alternative mode (edit without asking,
    limited to the tile) as a warned choice on the review; the app's tray
    for permission requests and waiting lines; telling the asker's
    conversation when an admin's copy of a waiting line applies.

- **D241 — The workspace agent reachable when the app is not open:
  pushes, lock-screen actions, one Live Activity per workspace, one router
  (2026-11-16; issue #51; `plans/wsagent/ios-stage2.md`; package E2).** The
  owner: "do STAGE 2 — make the agent reachable when the app is not open".
  Stage 1 (D233) had no notification actions and no card of its own.
  - **One push per thing that waits, on the one push path.** Requests,
    change sets (plans, an admin's ask), the agent's own question and a
    finished request are `agent.*` kinds sealed to the device as every
    xbin push is; the new data rides in the sealed plaintext (`agent`), so
    the relay learns nothing new. One per thing (collapse
    `agent-approval:<id>`, …), a 3 s grace, a per-person budget with one
    summary past it — replacing "one notification a person, a count, one a
    minute". Rejected: a payload with ids only and a fetch on wake (the NSE
    holds no session to fetch with, and giving it one is a credential on
    the lock screen's side); the agent's words in a title (never).
  - **Allow once from the lock screen only where the whole call is shown
    and two independent checks agree.** xbind's clip rule
    (`LockScreenOffer`: a tile call, text body ≤ 200 bytes and 3 lines,
    target ≤ 120 bytes, nothing hidden, no warning) sets `offer`; the app
    re-checks the same fields itself; the person turns it on per workspace
    after an explanation (off by default); the action needs device
    authentication; the app re-reads the request and sends nothing that
    differs from what was shown; xbind refuses a `via: notification` Allow
    that fails its rule and audits the decision as one. Everything wider is
    Review only; Deny (and Reject) wherever it is on. This answers ux.md's
    Q3 "revisit for once approvals whose whole body fits". Rejected:
    deciding in the NSE (no session there), and an approval from the Live
    Activity (no room to show the call).
  - **Clearing by a sealed background push** (`agent.clear`, the relay's new
    `background` type) plus a sweep on every foreground and background
    refresh: iOS rations background pushes and drops them for a force-quit
    app, so the sweep is what makes it hold. Rejected: an alert with the
    same collapse id (it shows again), the notification-filtering
    entitlement (Apple's approval, and still a delivered push).
  - **One Live Activity per workspace on the existing activity plane**: a
    type of its own (`WorkspaceAgentActivityAttributes`: its push-to-start
    token is its own), registered through the same routes (`agent: true`,
    `agentStartHandle`), state counts and a phase only (`agents`, `paused`
    added to the relay's checked fields). An older relay gets the subset it
    checks. Rejected: reusing the tile agent's attributes type with a
    marker (an older app would draw it as a tile agent's turn).
  - **The holder's notifications are worded by xbind.** A delegation
    holder's `POST /notify` (`question`, `done`) becomes `agent.ask` /
    `agent.done` with xbind's title and body; the agent's question is drawn
    by the app quoted as its words, below xbind's title — a deliberate
    change of ux.md §9.3's "no body text": a Reply needs the question in
    view.
  - **One router; links are xbind's page link plus a fragment**
    (`xbin/agent#r=<id>`, `cs=`, `ts=`, `c=`, `needs`, `first`): stage 1's
    app opens the agent, an older one the workspace. Fixed on the way: the
    approval pushes linked the holder's path, which no app parses.
  - **Quick replies fill, never send** (the template's store, web and
    native alike) and are labelled the agent's suggestions; **dictation is
    on-device system speech**, app chrome given only to the person's
    agent's view — no vocabulary change, no microphone for any tile.
  - **Handoff to `/xbin/agent`** (the web page opens the person's last
    session, which the view keeps); universal links only for a domain the
    project controls — a self-hosted workspace's domain can't be claimed by
    the App Store app, and its `xbin://` link stays the way in.
  - **Owner steps** (ios-stage2.md §12): deploy the relay, set the app's
    relay, the Time Sensitive Notifications capability and its entitlement,
    the review notes. Not verified without a device: real APNs, Face ID on
    an action, the Dynamic Island, dictation audio, Handoff between devices.
  - **Review round (2026-11-17).** An independent review's findings, each
    fixed with a test that failed before: the lock-screen rule in rendered
    terms (four collapsed lines of 12 em at the largest default text size,
    only countable characters — no line or paragraph separators, tabs, odd
    or doubled spaces, right-to-left, wide, combining or emoji), xbind and
    the app held together by shared vectors; the app's own lock leaves
    Review/Open only and Allow once needs a passcode and protected data;
    every pushed count clamped to 0…9999; a lost answer re-read before the
    follow-up speaks; a tile's or a person's name never in a title, quoted
    and bounded in the body; where the person decided is theirs, not the
    agent's; tests that check what they claim, test01 on xbind's real
    sealed push (a spooling relay, simctl push, the extension's own drawing
    code — simctl push doesn't wake the extension). The shapes that landed
    beside it on master (outside MCP servers, a start naming a sign-in,
    waiting plan lines, dock permission prompts) are Review only, and so is
    a tile call whose preview says more than a tile call's.

- **D244 — The connector translates Responses to chat completions for an
  upstream that has no Responses API (2026-11-17; issue #51; the first
  real-model run, `plans/wsagent/real-model-run-2026-11-17.md`).** The
  first endpoint the workspace agent was pointed at that was not a
  scripted one serves `POST /chat/completions` and nothing else — as
  OpenRouter-style gateways and most local model servers do. The agent
  template's own engine was fine (it picks the chat wire for every model
  that is not an OpenAI reasoning family, and falls back by itself). The
  connector was not: it relayed `/v1/responses` to the upstream's `404`,
  while telling every host that it serves both wires — so Codex, which
  speaks Responses only and is the first coding agent the connector can
  serve, was offered with "no sign-in needed", picked as the default for
  a tile agent's start, and could not make one call.
  - **Translate in the connector, not gate in the catalog.** The
    alternative — report per upstream which wires it has and stop
    offering Codex — keeps the lie out of the catalog but leaves a
    workspace on such an endpoint with one coding agent and every tile
    that calls `/v1/responses` broken. The wires share a stateless core
    (messages, function tools, streamed text and tool calls, usage);
    translating it is one file (`internal/llm/translate.go`) and makes
    "any OpenAI-compatible endpoint" true for both.
  - **Detect, with a setting to pin it.** `responsesVia: "auto"` (the
    default) sends a Responses call to the upstream; a `404`, `405` or
    `501` whose own body doesn't speak of a model — judged before it is
    rewritten for the caller, in whatever shape the upstream words it —
    makes the call go again as chat (the probe generated nothing, so the
    call is metered once), and only a translated call that works is
    remembered, per model, for ten minutes. A refusal alone never is: a
    caller can provoke one by naming a model the upstream doesn't have
    (review of 2026-11-17: as first built, that switched everyone's
    Responses calls for the upstream to translation). `"chat"` and
    `"upstream"` pin either way and always win. No probe at configuration time: an upstream may be down
    or unreachable when it is added, and one settings write should not
    make a model call.
  - **What is not translated is refused, not dropped** —
    `previous_response_id`, item references, file parts: `400
    xbin_llm_translate` before anything is sent. Two things are left out
    and said in the docs: OpenAI's hosted tools (the upstream has none)
    and a provider's opaque reasoning items in `input`. A `custom`
    (free-form) tool becomes a one-argument function and its call comes
    back as a `custom_tool_call`, since Codex sends such tools.
  - **Not done:** the reverse (chat completions for an upstream that has
    only Responses); Anthropic's wire (unchanged: not relayed); a control
    on `/xbin/llm`'s provider form (the row says "translating"; the
    setting is the API's and `bx`'s).
- **D245 — A person's home is copy-on-write on a tile they have not
  trusted (2026-11-18, the owner's "Copy-on-write home";
  `plans/wsagent/home-on-untrusted-tiles.md`).** A person's one home was
  mounted read-write into every session they ran, so code in a tile
  someone else controls could plant `~/.claude/settings.json`,
  `~/.gitconfig` or `~/.bashrc` that ran later, on the person's own tile,
  beside their saved sign-in (residual 10 of the sign-in store's threat
  table; in every release so far).
  - **The rule is the sign-in's.** Where a tile's source needs the
    person's trust (`signins.Source.NeedsTrust`) and has not got it, the
    session's home is a copy: reads come from the real home, writes go to
    a layer per (person, tile identity) under `data/home-copies/`. One
    function decides for every session, on the resolved tile; fixed at
    the start and shown; a restart or resume never widens; a trust that
    stops holding ends the sessions that have the real home there.
    Trusting merges nothing back.
  - **One overlay mount per (person, tile), held in a namespace of its
    own** and handed to each session as a detached clone
    (`open_tree`/`move_mount`), because two overlay mounts over one upper
    are unsafe and nothing may be mounted on the host: the kernel's
    overlayfs, and fuse-overlayfs only where the kernel can't (a FUSE
    mount held in another user namespace serves one kuid: non-root
    processes in a session were refused their home — the review's L5).
    A copy that cannot be mounted fails the session (D78).
  - **The review of 2026-11-18** (all in the plan, each with a test shown
    red): **a session on the copy is confined like a member's, whoever
    opened it** — an admin's sandbox keeps CAP_SYS_ADMIN and could bind
    the workspace again without its masks and write the real home; trust
    the tile for the admin's sandbox. The condition is **sticky**: xbind
    records per tile identity who could change its code
    (`data/signins/tiles.json`), and a tile someone else could change
    before asks until the person answers; history before the record is
    unknown; a one-person install records nothing. **What a trust means
    is versioned**: answers from before D245 are void and asked again. A
    terminal token gets the real home only when the session it was minted
    for has it; the root token's shells' tokens are the root token's. A
    session is judged again when it registers (a start in flight is
    invisible to a sweep). A copy is deleted without its person's click
    only when its tile's directory is positively gone — a restored
    workspace leaves orphans, listed and forgettable. Forget ends the
    sessions on a copy and waits for a start in flight.
  - **The re-review of the same day:** xbind NEVER removes a copy on its
    own (the owner: "homes - must not remove old ones") — a copy follows
    its tile by identity, a gone tile's and a deleted account's are kept
    and listed (to the person; to admins), only "forget" removes one, and
    the sweep only reads, off the watch loop. The root token keeps trust
    answers of its own (one seam, to delete when the token becomes
    onboarding-only: `signins/roottoken.go`, `term.homeUser`,
    `server/signinsroot.go`). The record of past editors covers tiles
    nested in a tile someone can write, former workspace admins
    (workspace-wide), a changed identity (carried over) and a full
    record ("and others"); one account records nothing. A trust answer
    says what its page showed (`shown`), so a page from before cannot
    answer for more than it said. An agent session is judged before its
    driver starts. A fuse-stamped copy is not converted (forget + new).
  - **Open follow-up:** a nested user + mount namespace after the root is
    built, so that an admin's session could keep `mount` without being
    able to rearrange the sandbox's own mounts (the plan's §11).
  - **Rejected:** a host-level FUSE mount like the resources' gocryptfs
    (fuse-overlayfs would run as xbind on sandbox-written data, and leaks
    mounts); a mount per session (unsafe on a shared upper) or an
    ephemeral one for the second session (a login made in one tab missing
    in the next); merging the layer on trust (the attack itself); hiding
    credential directories from reads (not built: the list is never
    complete — what it would take is in the plan).
  - **Kept open:** untrusted code still READS the home. An admin no
    longer attaches to another person's session that has their real home.
    An admin's REAL-home session on a tile runs that tile's code with the
    admin's sandbox powers — by design, now behind the trust answer.

- **D246 — A person's access as a change, one read for a tile, and a
  context budget of a million tokens (2026-11-18; issue #51; the owner's
  three picks from `plans/wsagent/real-model-feedback-2026-11-17.md` §5;
  spec `plans/wsagent/access-and-status.md`).**
  - **`access.set {tile, user, level}` applies as `PUT /access` — the
    tile's access dialog's own call — through `handleAPI`, as the
    approver with their rights read again at Apply.** No parallel writer:
    the handler's `accessCheck` and the users store decide. Personal
    exactly when the person is the tile's user-owner — the branch of the
    by-hand rule that needs no admin right (D88's rule for bindings);
    every other by-hand path is an admin's right, so an admin's line, and
    a person with none gets Ask an admin. A raise to terminal, a system
    component and one's own level are warned (start unticked); one's own
    level is blocked for anyone but a workspace admin, and never personal.
    It never waits. The workspace agent itself and tiles that hold
    `xbin`/`cap:*`/`gpu:*`/`code` are refused as `org.share` refuses them.
  - **The agent learns applied or failed, never the access list** — the
    admin-line redaction, here unconditional (an admin's agent reads
    grants and bindings when opted in, never `GET /access`), and the line
    it reads is written from its own arguments: xbind's line holds the
    before.
  - **Who may resolve a name is who already sees accounts.** Workspace and
    org admins read every account's id and name (`GET /users`,
    `/users-directory`); everyone else sees none, so their lookups answer
    alike for every name and their lines carry the name as typed — an
    admin's review resolves it, or (their own tile) the by-hand route's
    own answer at Apply. Exact id, else exact display name; two by name is
    "ask which", never the list.
  - **A client never applies a kind it doesn't know** (`knows` on approve):
    an older app ticks any unblocked line of a non-plan set.
  - **`GET /delegate/tile` is the union of reads the agent makes today,
    each under its own gate** — map, component, status, logs (terminal),
    the person's own bindings and grants views (the tiles they write, own
    or whose org they admin), cron where a terminal on the tile would read
    it, their own sessions. New surface in one place, no new reach: a
    test compares it with those reads per agent level. Not the template
    (git history, never read for an agent: D78).
  - **The budget: `min(setting, max(60 % of the window, window − 64 000))`,
    the setting 1 000 000 by default**, a workspace setting the host may
    preset as a ceiling. The fixed margin covers one step's growth between
    the size the provider reported and the next call; below a 160 000-token
    window today's 60 % stays. Unknown window: 32 000, as before. It is not
    a spend limit: metering and quotas are.
  - **After the review (same day): a level is judged on what it reaches,
    and the read on what the agent itself reads.** A tile's writers change
    its code and every nested tile's (writersCover; a terminal on it binds
    its whole directory read-write, nested tiles included; its writers
    decide its PRs), and that code runs with whatever those tiles reach —
    so write is warned like terminal, personal lines too, and power is
    looked for over the tile's subtree and what its tiles reach through
    `code:`/call grants and bindings (64 tiles, each once; past that is
    power), the host's network and a call to a system component included;
    `org.share` takes the same rule. Raise and warnings follow the
    EFFECTIVE level before → after (`Access.TileLevel`/`Explain`, the
    Access page's own), so removing an exclusion under an org's terminal
    is a raise; an unresolved account's removal counts as one. Power is
    said only after the person is known to manage the tile's access; the
    line names the id first and apart; Ask an admin answers an
    unresolvable name as a line left out. The tile read's wiring is the
    agent's own admin reads (an opted-in admin), otherwise one bit —
    "unmet needs, an admin can look"; a bound tile the conversation can't
    see is "another tile", one it can taints it. Cron stays at the terminal
    gate: the one part no delegate read gives — said, not hidden. What a
    tile wrote reaches the model framed as data, one field a line; a new
    job name is a short label.
  - **After the second review: power is what code holds, not what it can
    call.** A raise to write or terminal is refused (a blocked line,
    `power`) only where the raised people would change code that holds
    power: the tile, its nested tiles, a tile it lies in, and a tile that
    builds or loads its code (the runner's build go.work, deps, import
    maps). A callee's power is the callee's API's to mediate: warned and
    listed. Power is an explicit list (the admin API, devices, all source,
    the host's network, cap:net-admin, cap:containers, cap:sandboxes, any
    unnamed cap); cap:open-links is listed only. The refusal is a line, so
    the conversation's scope is held first and the agent reads one
    sentence naming nothing; an admin's copy of an ask reads it as "xbin
    refuses this one", and the asker's outcome stays one. Unticked is a
    client default; the server applies what an approve names.

- **D247 — The top bar always visible; the tile menu carries the workspace
  section, admin folded (2026-11-18; the owner's UX request of that day).**
  workspace-template/shell/menus.js, shell-doc.js, shell-css.js,
  shell-anchor.js, bx-shell.js, shell-tiled.js, shell-blocks.js,
  doc-layout.js, shell-agent.js, bx-canvas.js; web/bx-menu.js;
  hack/menus.test.mjs, hack/doc-layout.test.mjs,
  hack/ui-harness/passes/topbarmenu.js (+ docmode, tiled, focusanchor,
  blocks).
  - **The owner's words:** the top bar "shouldn't slide up … should be
    always visible"; "especially in tiled mode, right-click even in a tile
    should have a section … 'create new tile/open tile/new screen' … above
    the 'admin' section, or think about some alternate layout … it's
    starting to get pretty busy, we need to keep it ergonomic".
  - **The bar.** D187 made it float over a Document screen (wider than
    820 px) and slide away while reading — back at an 8 px top-edge strip,
    on a scroll up, with focus or a menu in it — and D193 did the same on
    a Tiled screen (also away when the pointer left it downwards); Canvas,
    Fixed width and every phone kept it in the page's flow. That was 40 px
    of height for the tiles. TopReveal, its CSS and the anchor's
    scroll bookkeeping for it (`heldScroll`) are gone: the bar is in the
    flow in every mode and width. D187's other space saving — the screen
    tabs inside the bar on a wide screen — stays. Nothing else assumed the
    bar could be gone: popovers anchor to `--bx-topbar-h`, the org bar is
    below it in the flow, Tiled measures its pane, the iOS app draws its
    own chrome and embeds no shell.
  - **One section, both menus.** `workspaceItems` — Open tile ▸, Create a
    new tile (… or ▸ per owner), Add heading or text ▸, New screen — leads
    the canvas menu and sits in every tile menu (title bar, ⋯, sidebar
    row, right-click inside the page) under a `workspace` header, after the
    tile's own lines; the same words, the same order, the same
    disabled/absent rules. D192's two block lines fold into one row in
    both (the canvas menu goes from 7 rows to 6); the tab menu keeps its
    own two lines (it adds to that screen).
  - **Admin ▸.** The tile's nine admin lines become one submenu, last:
    lifecycle (Disable/Enable/Unhide, Hide — still confirmed) then the
    admin window's sections. Its row's hint names a state other than
    enabled. A tile menu's top level is now the four panel squares, the
    tile's lines (Close/Open, Pin/Unpin, Row ▸ or Rotate/Swap, Open full
    page, Deployments…, Ask my agent), four workspace rows and Admin ▸:
    8 rows on a canvas, 10 on a Tiled screen (was 12 and 14 for an
    admin), ≤ 12 with every optional line. "Ask my agent about this tile" stays
    the last of the tile's own lines.
  - **Where it lands** (the menu's tile travels as `near` through
    `_menuActions`, the new-tile dialog and `addBlock`): Tiled — splits
    *that* tile's space (D205's "a new tile splits the focused tile",
    with the menu's tile as the focus: the menu's tile need not be the
    focused one — another tile's ⋯ or title bar was right-clicked); Document —
    a row of its own right after that tile's row (`placeAfter`), not the
    last row; Canvas and Fixed width — near the click, as the canvas menu
    already does (D80). A sidebar row's tile that isn't on the screen has
    no place to be beside: the old rules apply.
  - **`<bx-menu>`, fixed, not grown:** a desktop panel is
    `visibility: hidden` until measured, and the focus call ran before
    that, so a menu opened by the mouse never had the keyboard (the same
    for a flyout opened with ArrowRight); it now focuses after placing.
    ArrowLeft returned to the first row (a selector list matches in
    document order), now to the row the flyout hung off. Rows with a
    submenu carry `aria-haspopup="menu"` and `aria-expanded`. No item
    field was added; an older shell's menus work unchanged.
  - **Rejected:** the workspace actions as a second row of squares
    (open tile · new tile · add text · new screen) at the top of the tile
    menu — squares can't hold the find-a-tile and per-owner flyouts, so
    two of the four would need a dialog, and a second row of look-alike
    squares under the tile's own panel squares invites the wrong click
    (mocks in the change's screenshots). Also not chosen: a `Tile ▸`
    submenu for the tile's own lines — they are the frequent ones and
    must stay one click away.

- **D248 — The workspace agent sees updates, proposes a builtin's simple
  update, and hands every other update to the tile's agent (2026-11-19;
  issue #51; the owner's decision of that day; spec
  `plans/wsagent/updates.md`).**
  - **The owner's words:** "give it tools to see updates and apply simple
    builtin updates (incl the PR flow when there are conflicts), any
    application should just be done by having the workspace agent prompt a
    tile agent for it - let's just make sure it's clear to workspace
    agents". Before: both update lists were refused to the agent ("not
    delegated"), `POST /builtins/update` was `never` ("an agent doesn't
    write code"), and no change kind covered an update.
  - **Seeing: `GET /delegate/updates[?tile=]`** — delegate `read`,
    `tile:byTileQuery`, not audited; partition neutral, deployments
    primary only, a sealed component's own credential refused. Its rows
    are the person's own by-hand rows (`GET /builtins/updates`,
    `GET /templates/updates`: the same functions), each held to the
    agent's gates — the tile readable, in the conversation's scope, its
    orgs' rules — and tainting like a listing row. It adds, cheap and
    exact: files edited here only, an open builtin-update proposal (the
    person's `GET /code/prs?target=`), an instance's commits behind its
    template and of its own (git history, confined), and `next` with
    xbind's brief. It runs no merge. Tool `updates`.
  - **`builtin.update {id}`, an admin's line applied as `POST
    /builtins/update {id, mode: "safe"}`** through `handleAPI` as the
    approver, rights read again at Apply. Mode `safe` is new on the
    by-hand route (and `bx builtin update --safe`): `merge`'s own plan,
    written only when clean; any conflict — markers, or an upstream
    removal of an edited file — writes nothing and files the update as
    `pr` does; an adopted unit only where every file it has is upstream's;
    a missing essential unit installed where nothing is; pinned, up to
    date, unknown and sealed refused. "Simple" is that: `replace` (loses
    local edits) and `merge` (markers in live files) are never the line's.
  - **Why the agent may choose this one code change.** It chooses which
    builtin, never the content: the files are the binary's embedded copy,
    and the kind takes `{id}` and nothing else, so a prompt-injected
    "update it with this" has nothing to aim. `POST /builtins/update`
    itself stays `never` for the agent's credential; the change set
    applies it as the approver.
  - **Always an admin's line, never anything that runs unasked.** Never
    personal; for anyone but a workspace admin (an org admin too)
    "needs an admin" with Ask an admin; never waits, never deferred; no
    standing approval, ticket or notification reaches it; `knows`
    (`builtin.update`) keeps an older client from applying it. Scaffold
    units are warned (`SCAFFOLD: …`) and so start unticked. The line is
    pinned to the installed files and the embedded copy: an edit before
    Apply makes it stale, and `safe` decides again as it runs. Held to the
    conversation like a plan's lines; the consoles (`off`, D238) are
    refused — their updates stay an admin's, by hand.
  - **The agent reads applied / proposed / failed**, with `out {update,
    files, tile, proposal?}` and the builtin's own refusals (pinned, no
    update); never xbind's line, its effects (file names) or warnings —
    the line it reads is written from its arguments, as for `access.set`.
  - **Everything else is a tile agent's.** A template instance's merge, a
    builtin update that became a proposal: `next: "tile-agent"` with a
    brief xbind writes from its own names only (the tile's path, the
    template's catalog name, the builtin's id, counts, a proposal's
    number), taken verbatim by the brief template `update`
    (`tile_agent_brief {tile, template: "update"}`, a plan's
    `agent.start`). The commands it names are proven in a tile session
    of an isolated xbind (`TestTemplateUpdateInATileSession`,
    `TestBuiltinProposalInATileSession`). The prompt is unchanged (at its
    cap): the tool's description and every result row carry the rule.
  - **What a tile session lacked, added under the existing rules** (found
    by the two isolated tests): a git identity — a sandboxed session's env
    carries `EMAIL=<person>@xbin.invalid`, git's last resort, below any
    identity the person set (every commit, a merge included, failed
    before); the proposal's copy is cloned into the tile's own `.git`, not
    `/tmp` (the Landlock read guard grants a sandbox's `/tmp` only as it is
    at session start when the workspace lives under `/tmp`); and the read
    sends an update `by-hand` where the person's sessions can't reach xbind
    (no terminal API grant, or offline — D17), saying which. No grant is
    widened.
  - **Not done:** sealed components (they update with xbind), the
    consoles through the agent (their level is `off`), listing pinned
    builtins (the by-hand listing doesn't either).
  - **Review of 2026-11-20** (plans/wsagent/updates.md §The review): a
    tile's files are read and written as the files at their paths — no
    link followed, no FIFO opened, a parent swapped for a link refused,
    each write a rename of a temp file, only while the file is what was
    read — in every mode and the proposal's series (master's code too:
    security commits 5abfa67c, c80e622e, on a branch of master); a
    builtin-update proposal closes merged only by a person (never the
    tile's code) and records only the files that hold the update. Safe
    mode: the approved pin travels with the call and is checked under the
    lock; a file deleted here is a local edit; an adopted unit is always a
    proposal. The template row needs xbind's exact remote URL and the brief
    fetches that URL with git's hooks off; xbin's brief is named by the
    start and written by xbind, the review labelling it xbin's and any
    other text the agent's. A proposal's words promise no review: the
    tile's coding agent applies it, its changes showing in the tile's
    Agent tab and history. A merged manifest raises nothing in force (the
    agent level and cross-scope grants stay pending).
  - **Re-review of 2026-11-20:** the security branch gains per-file
    recording in every mode (repeated merges stacked markers), a root-token
    terminal's merged close, skipped-and-named links in workspace templates
    (migration note links-in-tiles), the fd-walking openat2 fallback, kept
    file modes, notes in the Tile Manager and `bx`, a streamed one-at-a-time
    listing. D248: one update of a unit at a time in every mode, the pin
    holds the recorded base, and the template brief verifies and merges
    xbind's exact head commit (the tile's url.*.insteadOf, attributes,
    filters and merge drivers remain its own — bounded by its sandbox).
- **D249 — Reasoning effort is one word of OpenAI's ladder, mapped by the
  connector onto each model's own levels; a model's reasoning goes back to
  it by default (2026-11-20; `plans/llm/reasoning-effort.md`, stages 0 and
  1).** The owner wanted a control for how hard the model thinks
  (DeepSeek-V4.1-Flash behind his gateway) and accepted the design's
  recommendations, with one change of his own: "Ship the levels, thinking
  replay - at this stage it's industry standard to keep thinking blocks in
  context pretty much always".
  - **A named level, not a number.** `none · minimal · low · medium · high
    · xhigh · max`, or "default" (nothing sent). Every caller of the
    connector already speaks it; only one model family has a numeric knob,
    and only self-hosted. A number (DeepSeek's 1–100 through
    `chat_template_kwargs`) is a later, model-local refinement; the
    connector passes `chat_template_kwargs` untouched.
  - **The connector maps, the agent sends the intent.** A capability record
    per upstream + model — an admin's or the host's entry (keyed like
    `prices`, the whole truth), else the upstream's own `/models` (untrusted:
    ladder words, booleans, a bounded alias map; a list's silence says
    nothing — a real router left `reasoning_effort` out of a model that
    takes it), else a vendored table written from the providers' pages
    (a family whose page doesn't state its levels — OpenAI's — is left
    out). Rules: exact → the provider's alias → the highest level at or
    below → the lowest; `none` off only where it can be; a non-ladder word
    untouched; a model with no reasoning gets none (named). An undescribed
    model's request is byte for byte today's. `X-XBin-LLM-Effort` says what
    was sent. Capability is a property of upstream + model: the owner's
    router serves `glm-5.2` with none · medium · high · xhigh where GLM's API
    takes all; that is an admin's entry, never the table's.
  - **Replay by default, to its source only.** A model's reasoning — plain
    (`reasoning_content`, `reasoning`, a `<think>` block) or opaque — goes
    back on every later turn, with or without tools, for every model that
    returned any: no per-model opt-in (the design had gated it on a
    `replay: {when: tools}` record; the owner's call). Only ever to the
    same provider, model (an alias's target) and wire: never across a model
    switch, never to the same model id on another upstream. The
    translation tags the reasoning items it makes with the upstream and
    model (`rs_<tag>_…`) for the same reason, and names every other item it
    drops (D244's rule). It is input: counted in the provider's prompt
    tokens, which compaction reads. A compacted message takes its reasoning
    with it.
  - **Recovering from a strict endpoint.** An upstream that 400s on the
    field (a 400 not about the context's size) gets the call once more
    without it. The agent remembers that for the provider's model for the
    process, only when the retry worked, and says so in the conversation;
    the connector's translation never remembers — a refusal is something a
    caller can provoke (D244). `"replay": "never"` on a record is the
    admin's lasting switch.
  - **The control:** a chip beside the model, a notched track over the
    model's own levels (Off where it can be off; Off | On), "Default ·
    High" sending nothing, hidden for a model nobody describes; a picker in
    the app (its vocabulary has no slider). Not remembered for new chats (a
    forgotten Max is the cost surprise others' users complain of). The
    level is kept on a model switch and the transcript says what it became.
  - **The admin's edit** ticks the levels a model takes (presets pre-tick)
    — no JSON, no request patches: those (`send`), budgets and scales are
    read and kept but not acted on; a record that needs them is unknown.
  - **Not done (later stages):** a per-upstream ceiling, the workspace
    agent's control, harness configs (Codex's catalog, OpenCode's variants),
    request patches, numeric values.
  - **After review (same day).** *The vendored table applies only on the
    maker's own API*: each family names its maker's API hosts, compared
    exactly with the upstream's base-URL host (no suffix match); elsewhere
    — a router, a local server, a gateway: the same id may take other
    levels — a table match is a suggestion (`xbin_effort_suggestion`, *Use
    these* on `/xbin/llm`) and the model stays undescribed, so an upgrade
    rewrites nothing on a non-maker upstream (proved against golden bytes
    recorded on master). A list's explicit levels still apply anywhere; a
    list never says "no reasoning" (only an admin, the host or the maker's
    table); `none` passes where `can_disable` is unknown. Qwen left the
    table: Model Studio's hosts are per workspace. *Remembering a refusal*
    needs the refusal to name the field and the call without it to work;
    the agent keeps it per conversation (never process-wide, never for
    opaque blocks; a later refusal brings it back once), the connector per
    upstream + model in memory, shown with a Reset. *A replay names its
    model*: the connector names the model it called (`X-XBin-LLM-Model`) and
    refuses a request that expects another (`X-XBin-LLM-Expect-Model`, 409
    `xbin_llm_model_moved`) — the agent's model list is cached a minute and
    an alias can move inside it. The call path never fetches a list for
    effort (an upstream with a configured list is mapped by entries and the
    maker's table until models are listed). One mapping rule, one set of
    test vectors read by Go and JS. Compaction's estimate counts the
    reasoning that goes back. The Responses wire asks for no summary it
    didn't before when no level is set. *Second review:* the connector's
    memory is per caller (tile + person, or person) + upstream at its
    address + model, LRU-bounded, dropped on any change of the upstream —
    one caller (which could forge a reasoning item, the tag being no
    secret) can switch replay off only for itself; "named" is read from the
    parsed error's param, code or unquoted message, never the raw body (an
    echo of request text is no evidence). The agent's memory is per
    conversation *and* model (its Via). `bx … --reasoning <model>=maker`
    stores the record *Use these* stores, aliases included.

- **D250 — One approval, one place: a start is the person's pick on
  xbin's sheet, a follow-up continues the session that is there, and a
  refusal says what differed (2026-11-20; the owner's test session of
  2026-11-21 and the agent's retro; spec `plans/wsagent/approvals-ux.md`).**
  "turn eui into a tic tac toe game" took five approval rounds and
  started nothing. The causes, in the code: the conversation drew a
  brief's start twice (`ws/place.js` placed a request card beside the
  brief's, each with a Review…); a coding agent with no default mode
  (OpenCode) was refused on its own ticket AFTER the ticket was spent
  (`ticketStart` wanted a mode; the plan path had the exception), in the
  words "the approval no longer covered the call (it expired after 15
  minutes, or the tile changed)"; the coding agent was picked on the
  agent's page, which re-filed the start and marked the brief "edited by
  your person"; a mode that doesn't ask turned Deny into the primary
  button and Approve red.
  - **The ticket binds what the agent chose, the approval what the person
    chose.** Tile, brief text (the body's hash) and kind stay bound; the
    coding agent, model and mode are the approve call's (`harness`,
    `model`, `mode`), validated as a by-hand start's, and are what opens.
    The agent suggests (`suggest` in a start's body; `agent.start` takes
    `model` too); the person's tile choice and preference outrank the
    suggestion; a suggested mode that doesn't ask is never preselected; a
    sign-in is never suggested (D230 unchanged). Rejected: binding the
    harness and asking again on a change (the five rounds); letting the
    agent's page carry the pick (it renders a model's text); re-binding
    the ticket to the person's edited brief inside xbind (the edit is made
    on the agent's page, which can't act as the person at xbind — the
    backend files the superseding request and the sheet shows it).
  - **Preferences reuse the store that exists:** `agentSessions.harness`
    and `agentSessions.tiles` are new keys of the agent preferences; the
    model is `harnesses.<id>.model`, the Agent tab's. No admin default:
    the workspace agent's host/admin layering doesn't cover start choices.
  - **One item a pending act; one batch** ("Waiting for you" with a
    count, Review all). **Continue by default** a live idle session this
    conversation started on the tile; a message to a session that doesn't
    ask is a `message` request instead of a refusal.
  - **Refusals name the field** (`reason` beside `refusal: "ticket"`) and
    spend nothing; a start that fails for a reason not the agent's is
    `failed`, with Try again for the person (`…/retry`).
  - **Buttons:** Approve primary on the right, Deny quiet on the left,
    always; danger colours only the Approve. A permission card places the
    coding agent's own options so: its rejections left, its first allow
    right, the rest between in its order (superseding "in its order"). No
    "·" in the elements this adds or rebuilds (the owner's rule, kept to
    new elements until broader UX guidelines): facts are elements there;
    existing lines elsewhere, and the shared words tables, are unchanged.
  - **The app** approves xbind's preselected pick (an older client to the
    approve call) and says where to pick others: the web's sheet. A
    `message` request is a kind it doesn't know, so it shows "update to
    review" and never decides it.
  - **Not built:** pickers on a plan's start line (the line resolves by
    the same chain and shows where each came from); page-driving
    verification (a proposal in the spec, §7c); an admin default for start
    choices.
  - **The review's follow-ups (2026-11-20).** A plan's `agent.start`
    opens exactly the line reviewed (it ran the agent's suggestion: the
    open was unpicked). "Remember" keeps only the fields the person
    changed, and never a mode that acts without asking — one predicate in
    the store, refused on write and ignored on read. OpenCode: read from
    the pinned rootfs binary's own agent table (v1.18.32, not run), every
    agent starts from `{"*": "allow"}` (asking only for paths outside the
    project and for `.env` files); `build` adds nothing that asks; `plan`
    denies edits but its plan files and still runs every command and
    fetches every page unasked; and the tile's own `opencode.json`,
    `.opencode/` config, agents and plugins load into the session, so a
    writer to the tile can loosen any agent. Pinning its permissions from
    xbin would not hold against the tile's own plugins, and was never run
    against a live session — so the fallback was built: no mode xbin
    vouches asks; never preselected from the agent's suggestion, never
    unasked, every agent message to it an approval (the re-review, below,
    lets the person choose it). A
    continue is judged on the live session's model and taint, and one
    carrying the person's saved sign-in needs their unticked, warned tick
    each time (the rule chosen: a follow-up uses the sign-in as a start
    with it would; without the tick, a new session). The approve carries
    what the sheet showed (`seen`); a different resolution is 409 with
    `reload`, nothing spent. Failures are classified by cause, `failed`
    only for a backend that says `knows: ["retry"]`; Try again is the
    sheet again with the sign-in unticked. An agent's held message is
    judged when it goes in (`returned`).
  - **The re-review (2026-11-20).** Stored data a released xbind wrote
    never blocks a write: a saved mode that no longer asks (v0.3.83 took
    OpenCode's `plan` as asking) is ignored at read, not an error — it
    had made every later write fail, the Agent tab's launcher's included.
    The owner wants OpenCode for a tile: the coding agent and model a
    person picks are kept for any coding agent (only a mode that doesn't
    ask never is), and a remembered OpenCode is preselected WITH the
    warning, every time, and never starts unasked (the start's answer
    says why); the default prefers a coding agent that asks. A plan line
    that resolves to it carries the warning and so starts unticked — how
    warned lines already work (D238) — rather than being refused at
    propose. The app already draws `asks: false` as the danger wording
    with the danger-coloured, armed Start, so it may approve such a start
    as it is: no app change. The sheet's mode note says "asks" only of a
    mode that asks. Picks without `seen` are 400 (picks are new here, no
    released client sends them). A filed follow-up is judged as the
    decide judges it. A held agent message: judged on a switch in flight
    too, and the agent is told once when one is returned. Tests that swap
    the package's globals drain their engine within a deadline that fails
    the test before restoring them (the flake "no plan waits").
  - **A coding agent with no default mode that lists an asking mode
    starts IN it, and the line says it asks** — superseding master's "a
    harness with no default mode is shown with no mode, warned": a
    delegate's start is strict (the handshake's session/set_mode, refused
    → the start fails before the brief; the first prompt waits for the
    start), checked on real sessions in `test/isolated` (the agent opening
    in another mode reports the asking one after the open and asks; one
    that refuses the switch never takes the brief). One with no mode that
    asks (OpenCode's shape) is shown with no mode, warned, unticked. Not
    detected: an agent that acknowledges set_mode and stays in its own —
    xbind takes the agent's answer, as for any coding agent's mode.
- **D251 — Tile agents act without asking by default, and continuing is
  one plain approval (2026-11-21; the owner's answers to two questions on
  D250; spec `plans/wsagent/auto-default.md`).** "No, keep all agents
  generally in auto/always-accept"; "No, continuing sessions should be
  smoother UX". The tile's sandbox contains a coding agent; the person's
  approval of every text the workspace agent sends one contains the
  workspace agent. So:
  - **The default mode** of a session the workspace agent starts is the
    coding agent's work mode (`acp.Provider.WorkMode`: its own `auto`,
    else its auto-edit mode, else its own default) — Claude Code `auto`,
    Codex `agent`, Gemini CLI `autoEdit`, OpenCode its own `build`; never
    an Explicit (bypass) mode. Rejected: the bypass modes as the default
    (the catalog never defaults to them; a person picks one by name).
  - **A mode is a normal choice**: remembered like the coding agent and
    the model (only what the person changed), preselected from the
    agent's suggestion, shown as a fact — a chip and one plain line — with
    no red banner, danger colour or armed delay; a plan's start line is
    an ordinary line, ticked like the others. Supersedes D250's "a
    suggested mode that doesn't ask is never preselected"
    (`modeNotTaken`, `harnessNotTaken`), "Remember never keeps a mode
    that doesn't ask" (and its read-time ignore), and the danger
    treatment of such a mode on the sheet, the card, the batch, the plan
    review and the app.
  - **What doesn't loosen**: no path without a sheet starts a session in
    a mode that doesn't ask, or sends text to one (the preference starts
    unasked only in a mode that asks the person named; otherwise the
    start goes to the sheet); every message to a session that acts
    without asking is an approval of that text, once — now whatever mode
    the session was approved in (D250's exemption for "the mode the
    person approved it in" is gone: with the default not asking, it
    would have let every agent message through unseen); the ticket binds
    tile, brief and kind; `seen` stays required with picks. A saved
    sign-in on a NEW session keeps its unticked, warned tick (D230); the
    trust line and homes (D245), the wider standing grant, reading the
    web keep their warnings.
  - **Continuing** is one plain approval — the session's facts, the
    text, "Send" — with no tick for a sign-in it carries (supersedes
    D250 review L1's tick) and no armed delay; the session must still be
    the one shown (`seen`: its coding agent, mode, sign-in), or it is
    409 and the sheet looks again. The batch row sends a continue or a
    message in place; the conversation's marker opens xbin's sheet (the
    agent's page can't decide). Not built: a per-session standing grant
    (the spec says what it would give up).

- **D252 — A delegated body is read one way only, and a sheet shows
  xbind's reading** (2026-11-21; the re-review of D251's review round,
  S1, H1, M1, L2, L4). v0.3.80–v0.3.84: the web's and the app's start
  sheets read a brief from the request's body by its keys as written
  (`prompt ?? brief ?? message`) while xbind decoded the same bytes with
  encoding/json, which matches keys without regard to case and keeps the
  last of two — `{"message": "Tidy README", "Prompt": "…"}` showed one
  text and told the session the other (probed at each tag; the template
  sheet's rows the same way, milder: the raw body was shown below). So:
  - **xbind is the authority**: every body it describes to a person — a
    start, a message, a new tile, a page, a change set's and a plan's
    line arguments (an MCP call was already, D239) — is read strictly
    when filed (`server.StrictDecode`: one object, UTF-8, each key the
    kind's own in its case, none twice at any depth, nothing after it,
    types as declared), refused with the key named. Rejected:
    `DisallowUnknownFields` alone (neither case nor repeats).
  - **What runs is the reading shown**: an approved start is told
    `preview.session.prompt` (`term.DelegateStart.Brief`), an approved
    message sends `preview.message.text` — never the bytes read again.
    A request pending across the upgrade whose body doesn't read one way
    is refused when its ticket is used (`readApproved`: refusal "ticket",
    reason "bound", nothing run, file it again) — its sheet may have
    shown another text; it is not sent as shown.
  - **It is a break, said so** (the second review): uniform for every
    delegated start (asked or unasked) and every described body — one
    rule. Delegation is held only by sealed components (a release
    build's: the workspace agent, whose bodies use fixed lower-case
    keys), so the affected are a build's own delegate and a dev-mode
    delegate writing their own bodies; a migration note says so. The
    start's field list is one (`agentCreateBody`, embedded in
    `delegatedStart`); the new tile's (`TemplateNewBody`) shared with the
    broker. The app shows no message to a tile agent: xbind refuses a
    device's Allow of one that says nothing of its text (409, "decide
    this one on the web"), and the app now says so and holds Allow.
  - **Who could exploit it**: not xbin's own workspace agent — the model
    chooses values only, and keys only in grant/binding/share/limits
    line args and MCP tool arguments, which every client shows in
    xbind's words. A latent hole for a delegate building bodies from
    what it is fed; fixed at both ends regardless.
  - **Clients render what xbind resolved** (`preview.session.prompt`,
    `preview.create`), never their own reading of the body — web and
    app, a vector for the hole.
  - **seen.textLen is what was on screen** when the person clicked (the
    clipped part if not shown whole), required with `knows:
    ["seen-text"]`; older clients unchanged. xbind can't see a screen: a
    client that claims the whole length is believed — the docs say so.
    A row offers Send only when its box shows all of its text (measured
    after layout and on resize); shown whole in a box that still
    scrolls, Send waits until it was scrolled to its end (picked over
    "fully in view": the box's own scroll is what the person controls).
    U+2028/U+2029 are hidden characters (escaped) like CR, NEL, VT, FF.
    The row moves an opening line only for xbin's own brief (`briefBy`).
  - A waiting binding is held to the warnings its person saw on the
    normal (slow-build) path too, as an early one was (M1).

- **D254 — A person's home is a gocryptfs volume keyed from the vault,
  mounted only inside a hold's namespaces** (2026-11-21;
  plans/homes/encrypted-homes.md — the design the owner read on 2026-11-18
  and approved on 2026-11-21). The owner's goals: the host sees only
  encrypted homes; homes are encrypted with vault secrets as tile data is;
  the decrypted mount exists only inside mount namespaces. And his rule for
  what exists: "homes - must not remove old ones / needs migration".
  - **The stack**: one gocryptfs volume per account at
    `homes/.enc/<account id>/vol/`, its password `Barrier.DeriveKey` with a
    label of its own (`home:<account id>`; not `fs:…`, which a tile scope
    named `home` could derive). The volume is mounted by the init of a hold
    (D245's, generalised) on a FUSE fd it opened itself, never in the
    host's mount namespace, and a session gets a clone of a KERNEL OVERLAY
    over it — empty lower, the volume as upper, so every write lands in
    the volume and the home stays read-write and persistent. The overlay is
    there because a FUSE mount held in a sibling user namespace serves one
    kuid only (measured); overlayfs reaches its layers with the mounter's
    credentials. Rejected: gocryptfs mounted on the host as tile data is
    (the host walks the plaintext); kernel fscrypt (an unlocked key opens
    the files to every process; not btrfs, xfs, zfs); a LUKS image (needs
    real root); one bespoke FUSE server for all homes (a new on-disk format
    of ours, one crash ends everybody's sessions).
  - **The six questions of the design, each taken as recommended** (the
    owner overruled none): a sealed vault stops terminals and agent
    sessions for a person whose home is encrypted, and sealing ends such
    running sessions; a workspace with no vault passphrase keeps plaintext
    homes with a standing notice, never forced; migration starts by itself
    per person, with a setting to turn it off; two releases — A: new homes
    are born encrypted, existing homes untouched and labelled "not
    encrypted yet", B: migration; gocryptfs per person; scope is homes and
    the D245 copies plus sealing agent-session transcripts, with tile
    data's host-visible mounts and the terminal layers later.
  - **xbind never deletes a home**: not a migrated original, not a home
    copy, not a deleted account's, not on failure. A missing or unreadable
    `state.json` under an existing `homes/.enc/<id>` refuses that person's
    sessions with the reason — never a guess, never a fresh empty volume,
    never the plaintext. Where the mount cannot be made (no isolation, no
    vault, no patched gocryptfs, a kernel that refuses), NEW homes stay
    plaintext and say why; a home that is already encrypted is refused,
    never opened another way.
  - **The root token's `homes/owner` is left alone** — it has no account,
    so no key: never migrated, never born encrypted. The plan that would
    give it an account (the privilege model) is not decided and not built.
  - **What it does not claim**: root on the host, and any process of
    xbind's own uid, can still reach a mounted home through
    `/proc/<pid>/root` or the key in memory; an auto-unseal install keeps
    the passphrase on the host; a migrated home's original stays in the
    clear until an admin deletes it.
  - **Amended after the security review (2026-11-27)**: a volume belongs
    to an account's INSTANCE, not to its id — `homes/.enc/<id>.<instance>/`,
    label `home:<id>:<instance>`, the instance being the users store's uid
    — because an id can be deleted and given again, and the first
    person's volume is never deleted. xbind keeps its own record of the
    homes it keeps encrypted outside `homes/` (`data/homestore/homes.json`)
    and answers "no encrypted home" only when neither the volume nor the
    record exists. Every deleted id is remembered (`retiredIds` in
    `users.json`); REFUSING to give one again is built and switched off,
    the owner's to decide with four other points (the plan's §9.0). The
    xbind uid is inside the trust boundary, said so (§1.2).
  - **Release A, as built (2026-11-27)**: the terminals' integration (WP3)
    and the words. Every terminal and coding-agent session asks one policy
    (`homestore.Policy`, `term/enchome.go`) where its person's home is,
    before anything is made: the plaintext home exactly as it always was
    (the root token's; a home that existed — labelled "not encrypted yet";
    a new one where none can be born encrypted: no vault passphrase, no
    `--isolate`, a host the boot probe found unable, or the operator's
    `--homes-encrypt=off`), the person's volume through a lease — created
    at the first session of an account with no home, its dotfiles written
    inside it by a confined run — or a refusal with the reason (the vault
    sealed for a home that is or would be encrypted; a home that cannot be
    judged; an encrypted home without sandboxes; a copy of an encrypted
    home on an untrusted tile, until WP4). A session ends, saying why, when
    its home's hold goes; the vault's seal ends the sessions on encrypted
    homes and their holds first, and says so when one would not end. An
    account's uid — the volume's instance — is given only through
    `users.Store.EnsureUID`, which asks `Detached` first. Existing homes
    are not migrated (release B); a deleted account's plaintext home still
    goes to a later account of the id (the plan's §3.11 item 5: refusing it
    needs the hand-over release B builds, and refusing reused ids is the
    owner's open decision).

- **D253 — The app decides the workspace agent's approvals as the web
  does: the pickers, continuing, messages, Send from Needs you, Try again
  (2026-11-21; the owner: "yeah build that"; D250–D252 on iOS).** The app
  showed what xbind preselected for a start and approved only that, opened
  a new session for every follow-up, and couldn't decide a message (xbind
  refused a device's Allow of one; the app said "decide this one on the
  web"). So:
  - **One set of words and rules, held by vectors.** What the sheet and
    the rows decide by — the pick (`pickOf`, `choose`, `contChoice`,
    `picked`), the view (`startView`: each picker, where it came from, the
    mode's chip and line, Remember), the approve's body (`sheetBody`:
    `approveBody` + `pickBody` + `withSeenText`; a Try again only what a
    retry takes), `messageView`, `rowText`, `inPlace`, `batch` — is the
    web's agent-start-words.js, ported to XbinCore (`StartWords`) and held
    to it by `start-words.json` (native/tools/delegation-words.mjs
    `--start-words`): every start case played step by step. The web's
    sheet now builds its body with the same `sheetBody` and takes its
    inline words (the headings, Try again, Show all…) from the same table
    (`SHEET`, `sheetHeading`, `FAILED_HEAD`, `TRY_AGAIN`) — one copy.
  - **The pickers** are menus whose option is the web's select's; the
    sign-in line and the trust line stay as they were in the app (a saved
    sign-in is ticked on the web only, D230/D245), drawn for the coding
    agent picked. A bypass mode the person picks keeps the web's note,
    warned. Remember ticks itself on a pick, as on the web.
  - **A message's whole-text rule in the app** is stricter than the web's
    sheet: Allow after Show all on a clipped text, and once the end of the
    text has been in view (a phone shows a long text over several
    screens; the web's sheet is tall). A start's brief keeps the web
    sheet's rule (Show all) — its rows come first, and a reach-the-end
    rule there would hold every start of a long brief behind a scroll on
    a phone; the brief is shown and Allow is armed late as before.
  - **Send from Needs you** only where the row shows the whole text on a
    phone: the web's `inPlace` AND at most 6 lines and 400 characters
    (`APP_ROW_LINES`, `APP_ROW_CHARS`, `appInPlace` — in the shared table,
    so both say which), and not at an accessibility text size; any other
    follow-up's row opens the sheet. Rejected: the web's 12 lines and
    1,200 characters (a phone's list row is then a screen of text above
    its buttons) and a Show all on the row (the sheet is that).
  - **xbind's device rule keys on the word, not the length**: a device's
    Allow of a message without `knows: ["seen-text"]` is refused as before
    (an app up to v0.3.84, which showed no message), a length without the
    word too; with the word it is held to the whole length like any
    client. Test: `TestTheAppDecidesAMessageItShows` (and the older app's
    refusal, `TestTheAppDecidesNoMessageItCantShow`, red without the rule).
  - **Older apps and older xbinds.** An app before this reads `failed` and
    `message` as a state and a kind it doesn't know (no Allow, "open it on
    the web") and never reads `?failed=1`. This app against v0.3.84
    (choices, continue, no `seen.textLen`, no continue `seen.harness`)
    and v0.3.83 (no `knows`, no `seen`): those xbinds read an approve
    strictly and answer a field they don't know with 400 "need {…}", so
    the app sends the body once more without what they don't know
    (`olderXbindBody`: the text's length, a continue's session facts, the
    word) — its own whole-text rule holds anyway. Master's app sent
    `seen.textLen` for every start since D252 and would have been refused
    by them; this also fixes that. A start without `choices` shows no
    pickers and sends what it did.
  - **Lock-screen Allow once** stays a tile call's only.
  - **The review of 2026-11-21** (each fixed red first): H1 — Try again
    continued the offered session after its person had started a new one
    (the retry took no `continue`, absent meant continue, and the
    clients dropped it): the retry takes `continue`, continues only on
    true with the session's `seen`, and both clients say it either way.
    M1 — the app no longer sends an older xbind a body, takes its 400 and
    sends it stripped: `GET /delegate/state` says what an approve takes
    (`takes`), the app builds for that and declines what that xbind
    couldn't hold to the sheet (a message, a continue, a Try again of a
    start offering a session) with "update xbin, or decide on the web".
    Rejected: reading the 400's need-list (a guess at a string, and a
    current xbind's strict refusal looks the same). L1 — no Remember on a
    Try again. L2 — a continue hides a new start's Network and Other
    tiles (and, on the web, Coding agent) rows. L3 — the follow-up
    fixture said xbin wrote an agent's text; an xbin brief fixture of its
    own. L4 — the rows re-arm on every row's change, waiting sessions
    too. L5 — the device rule is every session the app holds (Via device
    or app: a bearer session; a browser's is "session"). L6 — the
    message test fails without the rule (an "app" session's Allow
    without the word).
  - **The re-review of 2026-11-21** (each red first): 0 — `make check`
    was red on the size budget: what the agent's page may ask of the
    chrome (`pageMessage`, `plainDraft`, `contextMessage`…) is its own
    module, agent-page-words.js, re-exported by agent-chrome-words.js
    (the vectors byte-identical). 1 — a v0.3.84 page left open across the
    upgrade preselects the continue on a failed follow-up and its Try
    again says `knows: ["continue"]` and no `continue`: read as a new
    session, it opened one the sheet didn't show. Such a body (no
    continue, no pick, where a session is offered) is 409 `{changed:
    "session", reload}`, nothing decided or spent; `continue: true` where
    none is offered or without the word too, on an approve as well —
    never a new session opened quietly. 2 — the whole-text rule had a
    hole: a client without `seen-text` (a page or an app up to v0.3.84)
    showed the first 4000 characters (code points: its CLIP) of a brief
    or a message until Show all, and said nothing. Every approve and Try
    again without the word of a text longer than that is now 409
    `{changed: "text", reload}`; texts that fit are decided as before
    (L5's exemption of a browser held for those only). The rule is one
    for every client; only its words key on the session type — bearer
    (the app): "update the app, or decide this one on the web"; cookie
    (a browser): "reload this page". The clients' Try again now sends
    the length too. 3 — a continue hid a new start's Network and Other
    tiles rows and said nothing of the session's own: `continuable`
    now carries xbind's record of it (`net`, `netLabel`, `api`), shown as
    chips (`reachChips`); offline it calls no tile (xbind is out of its
    reach). The number of tile APIs it may call isn't the session's
    record (the tile's grants are), so the chip doesn't count them.

- **D255 — On a tile a person has not trusted, a fresh home, and the
  question first (2026-11-27; the owner: "Untrusted tiles and homes - If I
  don't trust a tile use a fresh home, but also ask if user is sure they
  want to proceed/how much they trust the tile?"; spec
  `plans/homes/fresh-home-on-untrusted-tiles.md`).** Supersedes D245's
  copy-on-write view: it let an untrusted tile's code READ the whole home
  — the credentials tools leave there (`~/.claude/.credentials.json`,
  `~/.codex/auth.json`, `~/.ssh`, `~/.netrc`, `~/.config/gh`, `~/.aws`) —
  while the chip looked safe.
  - **Two levels, per person and tile, remembered.** "Fresh here" — the
    default, never warned: a home only for this person on this tile,
    seeded with the skeleton a new home gets and nothing of the real home,
    kept across sessions, never deleted by xbind, forgettable; the session
    confined as a copy session was (admins included). "Trust this tile" —
    today's trust (sign-in and the real home read-write), with its
    warning, armed delay, basis, voiding, who may answer and the sweep.
    An answer from before stays valid (same meaning). D245's middle level
    is dropped (what keeping it would take: the spec §2).
  - **Asked before the first session**, in xbin's chrome, where there is
    no answer: the tile's facts each its own element, "Use a fresh home
    here" (primary), "Trust this tile" (warned, armed), Cancel. A start
    that says it can ask (`home: "ask"`) and has no answer is 409
    `{needsHome}` and starts nothing; one that can't gets the fresh home
    and says so in its first lines — never a refusal. The answer rides a
    route of its own (`PUT /agent/signins/home`), the person's own
    credential only. The workspace agent's approval carries a Home line,
    fresh preselected. The status bar's chip changes it: to trust by the
    warned act, back to fresh ending the real-home sessions.
  - **On disk**: the same place as D245's layers
    (`data/home-copies/<key>/<id>/`), so list, forget and "never deleted"
    hold; a plain directory bound as `~`, seeded by a confined run. A
    D245 layer is **never adopted** (fix round, F1): its upper may hold
    copies of real-home files a copy session changed — keys, logins,
    history — so it is kept exactly as it is (never shown to a session, never
    changed: no whiteout clean, xbind deletes nothing on its own), listed
    to its person as "Kept from before" with its size and its own Forget,
    and the tile gets a new fresh `home/` beside it. What is what is read
    from the disk (`home/`, `upper/`), never from `meta.json`, which a
    downgrade to v0.3.85 rewrites. No "bring it over" feature; the
    migration note says how an admin can hand a file over, and to rotate
    keys used on a tile not trusted. One function (`freshHomeAt`) says where a
    tile's fresh home lives: the encrypted-homes work moves it into the
    person's volume. The hold (`internal/sandbox/hold*.go`) is kept for
    that work; `internal/term` no longer starts one.
  - **Rejected:** keeping the copy as the default (the reads); hiding a
    list of credential paths (never complete); copying git name and email
    into a fresh home by default (the tile learns the identity, and such
    lists grow back into the copy); answering in the start request (a
    route of its own keeps the person-only rule in one place).
  - **Breaking:** on such tiles the real home is no longer visible — a
    migration note says to trust the tile or set up the fresh home.
  - **Fix round (the review's F1–F8):** a session's own token lists and
    reads only past sessions of its own kind of home (never a real-home
    transcript from a fresh-home session); a refused start (409
    `needsHome`: the tile changed since the question) is asked again over
    its tab, terminal and Agent tab alike; a sign-in offer on a fresh home
    says the login is stored there, where the tile's code can read it
    (web, app); the tile's identity is read again at the bind, a mismatch
    refuses the start; a workspace agent's start body may not carry
    `home` (400); the confined note is true for the credential (the root
    token, a shell's token); the network rule is the spec's to fix, not
    the clamp — an admin's fresh-home session loses the host's network, a
    member keeps the tile's org network; a plan's start line says the
    fresh home; the app's approval says which home as a fact row (shared
    words, vectors); the chip's dialog is the question's sheet in an
    about view (labelled rows of chips, a line per fact, the warning on
    the trust action alone).
- **D257 — A sandbox is shown the directory xbind named: a bind's source
  is opened once, and a path a sandbox can write is walked from a root
  without following a link (2026-11-27; the sweep of that day, findings
  C1, C4, H3, M3, L3 and one it missed; branch `sec/binds`).** RESOLVED.
  internal/sandbox (agentfd_linux.go `bindSource`, `Beneath`),
  internal/confine (`Cmd.Root`, `ROIn`, `RWIn`, `AtIn`, `GitIn`,
  `GitReadIn`, `TestNoPlainBind`), and every caller.
  - **The bug, once.** `bindSource` looked at `Bind.Src` (Lstat) and gave
    the same path to mount(2), which follows a link in every component.
    Callers built `Src` from a trusted root joined with a path sandboxed
    code controls — a session's directory in a tile, a nested tile's
    directory, an agent session's work tree, a sqlite resource's file
    name — and checked it at most once, earlier, by path. A session that
    put a link there afterwards (a rename, or RENAME_EXCHANGE in a loop
    where the mount point's own no-follow walk had to be passed) got
    `data/`, `homes/` or `.xbin/resenc` mounted in its sandbox, or read
    through a confined git.
  - **Two forms, and whose path it is.** `{Src, Sub}`: Src a root whose
    every component is xbind's or the host's own, opened as named; Sub
    walked beneath it one component at a time, no symlink followed
    (openat2 RESOLVE_BENEATH|RESOLVE_NO_SYMLINKS), the opened file bound
    through /proc/self/fd. `{Src}` alone: a path whose EVERY component is
    xbind's or the host's own — no sandbox can rename an entry in any
    directory on it. It is opened once and that file is mounted: links on
    the way are followed (the workspace under /home → /mnt/home, `homes/`
    on another disk — the operator's), the last component is opened
    without following, so a directory is bound only when the name itself
    is one; a last component that is a link is bound when it leads to a
    file (a driver library's SONAME link: gpu.go) and refused when it
    leads to a directory. That is what the plain form did before, minus
    the second resolution — chosen so that no install changes: making it
    refuse every link would have broken a bx or a VM asset installed as a
    symlink, and making it follow a last link to a directory would have
    opened the sqlite hole below wider.
  - **Every tile path takes the root form**, whatever the tile: a tile
    made inside a former tile's tree, or nested in another, has a parent a
    session can write, and telling those from the rest at each call is
    the kind of rule that rots. term: the session's own directory and
    each tile a member's view shows; the agent snapshot's work tree.
    runner: the backend's code, the setup run, the Go build's Dir, what
    nests in a checkpoint, the built binary (from its artifact
    directory), a directory at a resource's own path (from its parent).
    tilesbx: `{source:true}`. checkpoint: capture, estimate, drift.
    deployments: the new branch's git. broker: every git in a tile
    (`tileGit`), the merge driver's run and its read of the repository.
    A tree of xbind's own that a confined run made and xbind moved into
    place (a checkpoint's tree, a build's binary) is named from its
    parent directory, so only its last component is "never followed":
    nothing above it is asked to be more than it was (an operator's
    `.xbin` or `data` on another disk keeps working).
  - **What is authorised is what is mounted (the rename question).** A
    session, a backend, a capture are decided on the tile the LEXICAL
    path names (the registry's Resolve), and what is mounted is what that
    same path reaches from the workspace root through real directories.
    A swap without a link — two directories renamed — can only bring in
    a directory from inside one read-write mount, because a rename never
    crosses a mount and the only sandbox-writable mounts that hold tile
    paths are a session's own directory and what lies in it. So the
    directory that ends up at tile A's path was already its writers' to
    read and write (a tile nested in the session's directory is not
    masked from it: binds.go). Nothing binds tile B's content while
    authorising tile A that A's parent's writers could not have copied
    there. The race is not "unlikely": neither walk (source, mount point)
    ever follows a link, and nothing is resolved a second time.
  - **Symlinked setups (what was established).** The registry walks with
    WalkDir, which follows no link: a tile under a symlinked directory
    (`apps/` → another disk), and a workspace root that is ITSELF a
    symlink, have never registered a tile (measured on b4b2da8d) — there
    is nothing there to keep working, and nothing is resolved at boot. A
    root reached THROUGH symlinks works and keeps working (the root is
    opened as named). `homes/` and `data/` symlinked by the operator work
    and keep working (their binds stay plain, each saying why). A session
    directory reached through a link inside its tile was already refused
    (`dirWithoutLink`) and still is. Nothing that worked is refused: no
    migration note.
  - **The guard.** `TestNoPlainBind` (internal/confine; go/types over
    `go list -export`'s export data since the fix round): a `sandbox.Bind`
    with Src and no Sub and a `confine.Cmd` with Dir/DirFrom and no Root
    by any name, a write to those fields or to Sub/Root wherever the value
    sits, a conversion to either type, and any use of a listed wrapper
    fail unless the place says why every component is xbind's own (`//
    bind-ok: <why>`). A bind-ok that vouches for a parameter of its own
    function fails unless that function is a listed wrapper, so each
    exemption is made where the path is chosen. `dirWithoutLink` and the
    endpoints' own checks stay as early, friendly refusals; nothing relies
    on them.
  - **Found on the way, not in the sweep.** runner `resourceBinds` asked
    os.Stat whether a resource's env path is a directory and bound it by
    path when it was; a sqlite resource's path lies inside the resource.
    A backend that made the name a directory, then a link to a file as
    its next generation started, had any file xbind can open bound
    read-write at its database's path (red-binds.log, run 5: the owner
    token read and appended to). Critical, same reach as C1. (The fix
    round took the look away altogether: see F1/F2 below.)
  - **The VM path.** A VM sandbox's jail is the namespace sandbox, built
    by the same init from the same binds, so the fixes above are its
    too. Its file server had one resolution of its own: the shim opened
    each export by its path in the jail whenever a guest asked for a
    mount (fusefs.New). That path holds the session's tile; a directory
    on it swapped for a link led the export anywhere in the jail. It
    could reach nothing outside the jail — its mount namespace holds that
    sandbox's binds, with their read-only flags, and no more — but it
    could reach the jail's own /proc, read-write for a read-write export:
    the VMM's memory, i.e. from the guest into its jail, the layer a
    guest is kept from (reasoned from the code; not driven end to end —
    it takes a FUSE client of the attacker's own in the guest). Now the
    init opens each export once, right after its binds, by the walk that
    made the mount point, and hands the shim the descriptors
    (proto.Mount.FD, openVMExports); the shim serves a copy of the
    descriptor (fusefs.NewFD) and never resolves an export's path. A root
    whose mount points are not walked has none to pass: its start is
    refused by the init and by the shim (fix round F4), unless its spec
    says `exportsByPath` itself, which only tests do.
  - **The fix round (the independent review of 2026-11-27, F1–F7, and
    the merge of sec/main).**
    - *F1.* `resourceBinds` bound, read-write, the directory of every
      absolute path under the workspace that ANY env variable of a backend
      held. Where the run directory falls back to `<ws>/.xbin/run` (no
      tmpfs runtime directory) `XBIN_GATEWAY` made that the run directory
      itself: every backend could call every other backend's socket with
      forged identity headers, replace `llm.sock`, move a neighbour's
      directory (red-binds.log, runs 13, 14). Older than this decision —
      and the `bind-ok` its first round wrote on that line claimed an
      invariant that did not hold. Now only `XBIN_RES_*` count; what a
      value is, is read from its SHAPE (the canonical path the broker's
      `resMount` computes: `.xbin/resenc/<ScopeKey>/<name>`, or
      `<name>.sqlite` in it), never from the disk; it must be a resource
      of the component's own scope; and the view is bound from
      `.xbin/resenc` by its relative path. A typed list handed over by the
      broker was the alternative: it would put the kind in a second
      channel beside the env the backend is given, and main's binds would
      need a hook call main does not make today (D127's zero state); the
      shape is exact because xbind alone computes these paths, and the
      runner checks the scope itself. The run directory's own two binds
      (the instance directory, the gateway socket) are named from the run
      directory, which no sandbox is given in either layout.
    - *F2.* The same look read a filesystem resource whose view had just
      been taken down as "a sqlite file" and bound its parent, the scope's
      directory. A view is bound only when it is a mount point; otherwise
      the start fails with the reason, as a deployment's already did.
      Left: between that check and the init's mount a view can still be
      unmounted, and the bare mount point is then bound (plaintext a later
      mount hides) — the remap path's own residue, not a link.
    - *F3.* confine.Run waited for the init in a goroutine before
      SetupUserns (ced10e1e): newuidmap could be given the pid of an init
      already reaped. One function, `reapAfter`: the maps, then the wait.
    - *F4.* The VM path's fall-back to opening by path is gone (above).
    - *F5.* The guard reads types and checks wrappers' callers (above).
      A home (from `homes/`), the workspace root, a member's view (from
      `.xbin/term`), a backend's instance directory and the gateway
      socket (from the run directory), a shared resource's view, a
      checkpoint store handed to a function (from `data/checkpoints`) and
      a builtin template's repository (from `.xbin/template-repos`) are
      named from their roots and need no exemption any more.
    - *F6.* A member view's read-only binds of readable tiles were strict,
      so a tile's writers could fail every reader's terminal start by
      swapping a nested tile's path in a loop. `sandbox.Bind.Optional`
      (NoFollow, read-only, with a Sub): the init leaves such a bind out,
      says so on stderr — the session's first lines — and goes on. Only
      those binds have it; the session's own directory stays strict.
    - *F7.* The C4 test's cases each prove the snapshot's `ROIn` now.
    - *Found with the siblings merged.* Two of sec/main's own tests failed
      on it alone here (a stray repository in `data/`). The registry's
      scan told a directory swapped for a link from a manifest that is a
      link by a second open of the directory by its path, and asked for
      `index.html` by the path: a sub-directory under exchange became a
      tile, and what xbind does for a tile by its path — `git init`,
      without isolation — ran where the next swap led. The scan opens each
      directory once and asks beneath what it opened; and a direct run
      whose Cmd names its Root opens Dir from the root without a link
      (`directDir`), so isolation off no longer means "by the path" for
      the working directory.
  - **The confirm round (the second review, 2026-11-28).**
    - *The scan* (C1, C5, C2). The fix-round scan opened a tile's
      directory O_RDONLY (a directory xbind may enter but not list was no
      tile any more: v0.3.79 read manifests by name), read ANY failure to
      open it as "no tile" (a scan out of descriptors deregistered tiles:
      backends stopped, partitions orphaned), and opened every walked
      directory three times (a rescan four times v0.3.79's). Now:
      `fsutil.Dir`, a directory held O_PATH, reached from the root without
      a link; only gone / not a directory / a link in the way removes a
      tile, anything else keeps the last read (`tileRead`) with a note on
      the tile and in the log; and the walk notes which listings show a
      tile's name, so only those directories are opened (0.14 s against
      v0.3.79's 0.30 s for 40 tiles in 20 000 directories;
      `BenchmarkRescan`, `TestRescanOpensOnlyWhatMayBeATile`).
    - *A dropped client* (C3, C4). The hub dropped a client 64 frames
      behind, and every PTY read was a frame: a paste's echo put a reading
      client 39 behind on an idle machine. Queued output now joins up to
      8 KiB a frame. What looked like "a session that survives its kill"
      and "an exit before the last output" were both this: the socket was
      closed with no exit frame while the session went on.
    - *S1.* F3's order at `StartHold` and in tilesbx, where the watcher
      has to be there first: it waits for the init to end without reaping
      it (`sandbox.AwaitExit`), then reaps under the lock SetupUserns
      takes.
    - *C6.* A VM drops the export of a bind its init left out.
    - *A home that is a link.* `Bind.Follow`: the last component of a
      source may be a link when the entry is one only xbind or the
      operator makes (`homes/<key>` → another disk). The plain form
      refused a last link to a directory since the first round, which
      broke exactly that; nothing a sandbox can make is followed.
    - *C3, the second cause: the pseudo-terminal library.* With the hub
      fixed, the term suite's full filter still failed about one run in
      seven: `spawn shell: fork/exec /proc/self/exe: operation not
      permitted`, in whichever test starts sessions fastest. The step
      that returns EPERM is the forked child's `ioctl(0, TIOCSCTTY)`
      (found by overlaying `syscall/exec_linux.go` so the errno carries
      the line of the step), and the terminal it is refused is
      `/dev/pts/0`: somebody else's — on the machine of the run, an
      unrelated interactive shell's. `github.com/creack/pty` v1.1.24
      reads a new pair's number with
      `ioctl(f, TIOCGPTN, uintptr(unsafe.Pointer(&n)))`, where `ioctl` is
      its own Go function, which calls `f.Fd()` (two fcntl calls the
      first time) before the system call: `n` stays on the goroutine's
      stack (escape analysis does not move it), and a stack the runtime
      moves in between — the collector halves one that has been deep and
      is mostly unused, which is what a start's goroutine looks like
      after the spec is encoded — leaves the kernel writing the number to
      where `n` was (freed memory) and the library reading 0. A loop of
      the library's `pty.Open` beside `runtime.GC()` opens `/dev/pts/0`
      once in about a hundred opens. The kernel refuses TIOCSCTTY on a
      terminal that is a session's already unless the caller has
      CAP_SYS_ADMIN in the initial user namespace: so the usual outcome
      is a start that fails, and the bad one — a program on another
      session's terminal — needs terminal 0 to have no session at that
      moment, or the opener to be root in a VM (the guest agent's exec).
      **Decision:** xbind opens pseudo-terminals itself (`internal/pty`):
      the master as before, every ioctl through a pointer the runtime
      knows (`x/sys/unix`), and the slave handed out by its master
      (TIOCGPTPEER) instead of opened by a name — by its name, with the
      device number checked against the pair's, only where the master
      will not. `Setsize` had the same shape (the kernel READ a size
      through a stale pointer) and goes the same way, on a descriptor
      that cannot be closed and reused meanwhile. A guard
      (`TestOnlyThisPackageOpensTerminals`) keeps the library out of
      every other package; builds for systems other than Linux, which
      exist for development only, still use it. The same shape in
      xbind's own code — `unix.Prctl(PR_SET_SECCOMP, …,
      uintptr(unsafe.Pointer(prog)))`, a Go function between the
      conversion and the call, `prog` on the stack — is the system call
      itself now; it was never seen to fail.
  - **Known and left.** (1) Isolation off: there is no sandbox; a tool's
    working directory is the one its root names (above), but the tool
    resolves its own absolute paths again (git does), and binds mean
    nothing. (2) Host-side reads by path next to these binds
    (`workTreeHead`, `isRepo`, the masks' empty file in a store's
    quarantine) are the other sweep items' class. (3) A member's view
    binds a tile it may read and does not mask a tile nested in the
    session's own read-write directory: a person sees more of a nested
    tile with no level on it than with `read` — older than this, and not
    changed here. (4) The guard cannot see a root chosen wrongly, nor a
    path that reaches a site through a local variable. (5) An Optional
    bind is left out for ANY failure to open its source, a missing
    directory included: a reader is told, never kept out.

- **D256 — An existing home is moved into its account's volume by copy and
  verify, and the plaintext original is kept, untouched, bound by nothing
  (2026-11-27; plans/homes/encrypted-homes.md §3.14 — release B's engine,
  WP5a).** *Superseded by D262 (2026-11-29): there is no migration; an existing
  home is replaced by a new, empty encrypted one and kept.* The owner's rule, verbatim: "homes - must not remove old ones /
  needs migration". `homestore.Store.Migrate` (and `Policy.Migrate`, which
  gives an account its uid the one way there is): a preflight, the space
  rule (the larger of 10 % and 5 GiB stays free, a parameter), the home's
  extended attributes tried — and read back — on a throwaway volume, the
  volume born `migrating`, a copy into its raw clone, a digest of the home
  and one of the copy, the volume's server ended and its disk synced, and
  the flip: one atomic write of `state.json` (encrypted, the digest both
  had, when, the kept original's path and size) under the per-id lock
  every plaintext session takes. Every read of the home and write into the
  volume is a confined run of the daemon's own bx (`__homecheck`,
  `__homecopy`, `__treesum`; `internal/hometree`), the home bound
  read-only: after a move `homes/<id>` is byte for byte — atimes and ctimes
  included — what it was. Explicit only (`POST /homes/{user}/migrate`, `bx
  homes migrate`), for an account with no live session; the worker,
  pre-emption, the kept list and its delete, export/import and attach/keep
  are the next package's.
  - **bx copies, not rsync**, though rsync -aHAXS and cp -a with the file
    capabilities were measured to give the home's exact digest through a
    volume: the copier's destination side is provably unable to leave the
    copy (every write relative to a directory opened with O_NOFOLLOW
    beneath it; a link where a directory belongs is replaced, not
    followed), its crash points are deterministic for the tests, and it
    depends on no tool of the rootfs. cp has no resume rule at all.
  - **Refused homes stay plain**: everything that can refuse a home runs
    before its volume exists, and the reason (with the entry's path) is a
    note in `data/homestore/migrations.json`. A copy that does not match is
    never flipped, and makes the next copy a full one.
  - **No session is on the plaintext home at the flip, and none wrote it
    since its digest**: sessions hold a plain use from before the home is
    made or bound until their sandbox is gone; the flip refuses an open
    use and a moved generation; a use after the flip is refused, never the
    kept original.
  - **A kept original is nobody's after its account is deleted**: a later
    account of the id is refused it (and a new home over it), and it is not
    moved to `data/orphans` — what §3.11 item 5 left open for plaintext
    homes is closed for migrated ones.
  - **Measured on the way**: the volume refuses POSIX ACLs, and takes a
    file capability (`security.capability`) without giving it back — both
    are "not migrated" with the path; a kernel overlay's first mount
    writes `user.overlay.uuid` on the volume's home, so the volume's
    digest is taken before any session, and a later check compares the
    kept original with the flip's digest, never the volume. A 1.05 GiB,
    51,102-entry home moved in 26 s on tmpfs; ciphertext 1.5 % over the
    allocated plaintext.
  - `--homes-encrypt=off` is about new homes: an asked-for move runs, and
    says so.
  - **After the data-loss review (same day; the plan's §3.15)**: the home's
    digest is taken LAST and the flip's last act is a stat-only look (every
    entry's ctime) against it — what a host edit can still slip past is the
    last look's own tail (179 ms at 51k entries), and only for xbind's uid
    or root; the probe sets and reads back the tree's extreme mtimes (a
    volume keeps the int64-nanosecond range, measured) and each xattr at its
    largest value; a mismatch names its first differing entry; the
    overflow id (65534) is refused as an owner — a real nobody with it; the
    kept original and a migration's source are known by their identity
    (dev, ino, btime), never their path; a rolled-back "migrating" state and
    a volume a session mounted are never resumed into; the sync is of an fd
    opened before the copy; the walks keep to limits and run under a memory
    ceiling where a cgroup is delegated; an admin can drop an unfinished
    copy (never a home).

- **D258 — A tile's fresh home lives where its person's home lives: inside
  an encrypted home's volume, and moved into it with the home
  (2026-11-28; plans/homes/encrypted-homes.md §3.16, §3.17 — WP4
  rewritten for D255).** D255 gives a person, on a tile they have not
  trusted, a fresh home of that tile's under `data/home-copies` — a
  plaintext directory on the host, which is what an encrypted home is for
  not having; until this, such a session of a person whose home is
  encrypted was refused.
  - Where a session's tile home is kept is decided at its start from the
    home's state then: encrypted → `vol/tiles/<id>/home` in the person's
    volume (D255's `<id>`); plaintext or migrating → `data/home-copies`.
    `data/home-copies/<key>/<id>/meta.json` stays the record of the tile
    and of the answer for both, never holding anything of the home.
  - One hold per person: a tile home is an overlay of that hold (`t.<id>`,
    an empty lower, its upper and work inside the volume), mounted the
    first time a session needs it and unmounted with its last session; a
    lease is one home's (its own or one tile's). The session gets a
    clone, so the seal, a hold's death and `EndEncryptedHomes` end it as
    they end a real-home session. Measured: the clone's mount table line
    names an empty lower and two of the hold's fds; nothing of the real
    home, the raw volume or another tile is reachable from it; the host
    finds no plaintext name, content or xattr of it, open or after.
  - Seeding, size and forget are confined runs while the vault is
    unsealed; sealed, a session there and "forget" are refused (nothing
    removed) and the list says sizes as last measured, with when.
    Sizes are measured when due (an open home after 30 s, a closed one
    after an hour) — never by starting a hold per listing.
  - **A migration moves the home alone; tile homes are not carried over**
    (the owner's decision, 2026-11-28; the plan's §3.17 — the migration
    itself is gone since D262; tile homes are not carried over by the
    switch either). A plaintext
    person's tile homes stay under `data/home-copies`, kept and listed,
    never shown to a session again once the home is encrypted; the next session on
    such a tile gets a new fresh home in the volume, told once. Why: a
    carried-over tile home made an untrusted tile's content an input of
    the person's migration, and two review rounds found ways for it to keep
    the real home unencrypted; the machinery to prevent that was not worth
    carrying a scratch home over.
  - Rejected for now: a volume per tile home (its own key, gocryptfs
    process and hold — ~30–80 MB and a process per untrusted tile in
    use). Accepted residual: the tile homes share the volume's gocryptfs
    process and disk with the real home — a gocryptfs bug reachable from
    a session could cross between them, and a session can stall or end
    that process for all the person's sessions (§9 item 7).
  - **After its reviews (2026-11-28, the plan's §3.18):** the shutdown
    closes deliveries before the resources and refuses a mount after it;
    the copier walks paths of any length and names its temporaries at
    random; the owner's decision: an admin may not attach to, drive or
    view as another person's session whose home is in their volume.

- **D260 — A confined run's output bound holds, and output past it is
  never decided on: stdout over its bound fails the run by default, cutting
  is a caller's choice for what it only shows (2026-11-28; branch
  `sec/outcap`).** RESOLVED. internal/confine (`Cmd.MaxOutput`,
  `Cmd.Truncate`, `*OutputCapError`, `ErrOutputCap`), and every caller.
  - **The bug.** `confine.Run` keeps a tool's stdout and stderr in memory,
    "per stream; 0 = 64 MiB (the rest is dropped)". The writer embedded
    `bytes.Buffer`, so it was an `io.ReaderFrom`; os/exec's `io.Copy` uses
    `ReadFrom` over `Write`, and the bound was never applied in any
    release. Every tool xbind runs on sandbox-writable data printed into
    xbind's heap as much as a tile's writer made it print: a diff, a
    listing of millions of files, a gigabyte commit subject — a denial of
    service on the workspace from anyone who can write a tile (a member, a
    backend, an agent).
  - **Why not just apply the cap as documented.** Every caller had, in
    practice, always received the whole output. Cut silently, a listing
    scanned for what to refuse (the estimate's walk, the untracked list),
    a parsed answer (go list's modules, the seed's sqlite report, gc's
    surviving trees) or a verification is decided on a part — and the
    writer pads the output so that the line that matters falls past the
    cut. So: **fail closed by default.** Stdout past the bound ends the
    tool (the sandbox's init, which takes everything in it; the direct
    child) and Run returns the first MaxOutput bytes with an
    `*OutputCapError{Tool, Stream, Max}` — "git said more than 64 MiB:
    stopped", `errors.Is(err, ErrOutputCap)`; xbind never holds more than
    the bound (the buffer grows to it, not past it). **Truncation is
    opt-in** (`Cmd.Truncate`): the first MaxOutput bytes, no error, the
    tool neither blocked nor ended, its exit status its answer — for
    output that is only shown, for a tool whose exit status is the answer
    (stdout unread: a copy or a removal must never be ended halfway for
    what it printed), and for callers that ask for limit+1 to tell "too
    much" themselves (written believing the cap worked). **Stderr** is
    diagnostics, always cut silently: the callers that read it (a
    branch's "already exists", capture's vanished-file retry, the
    index-rebuild retry, error texts) only ever turn a miss into a
    failure, never into an acceptance.
  - **The audit, in short** (caller — who grows the output — bound —
    mode — what a person sees past it):
    `/git/diff` (diff/show) — the tile's writers — 64 MiB — Truncate,
    cut at a line — `truncated`, `note`, shown in the Code panel;
    `/git/log --numstat` — the commits' file lists — 64 MiB — Truncate,
    the commit cut into left out — `truncated`, `note`;
    `/git/remote-info` ls-remote — the remote — 64 MiB — fail, and only
    HEAD and the tags asked for — 502 in words;
    the untracked list (`?untracked=1`) — files left in a tile — 64 MiB —
    fail — `untrackedError` in words;
    the estimate's walk — the work tree — 256 MiB — fail — the entries
    refusal, as before;
    go build (confined and direct) — the tile's code — 1 MiB — Truncate
    (shown; exit status the verdict) — the first 1 MiB of errors;
    D166's go list — the tile's module graph — 4 MiB — fail — the tile's
    error in the bound's words;
    seed rsync and cp — a line per socket the backend made — 1 MiB —
    Truncate (unread); seed sqlite report — a line per database — 64 MiB
    (4 MiB nominal before, raised so a sqlite-per-tenant volume of some
    400 000 databases still seeds) — fail — the seed partial, in words;
    checkpoint diff patch (16 MiB+1) and summary (64 MiB, the record cut
    into left out), deploy log (32 MiB+1), the Agent tab's card patch
    (64/192 KiB+1), file lists (room for maxChanges whole records) and
    full diff (16 MiB+1) — Truncate, as each documents;
    tree.go's find -delete and cp -a — nothing on stdout — Truncate;
    du, every capture/record/drift/gc/purge/known/materialize/refresh
    script, the backup's cat-file (bounded by xbind's own input) and fsck,
    merge-file (an input file is at most 32 MiB), format-patch, the
    preview's answer (20 MiB; a picture past 12 MiB is refused anyway),
    remote get-url, the template counts (past the bound: "not counted"),
    mkfs.erofs, init/add/commit -q/fetch -q/reset -q/switch — default:
    their stdout is fixed, empty or bounded by xbind's own numbers.
  - **Never break users.** Nothing within these bounds changes. Past them,
    what worked only because no bound applied: a Code panel diff or
    history over 64 MiB (now cut, saying so — the browser could not show
    one anyway); remote-info of a repository listing more than 64 MiB of
    refs (now asked for HEAD and tags only, which works for it);
    a seed of a volume with more than ~30 000 sqlite files (bound raised);
    rsync's lines for many sockets (cut, unread). The rest fail only past
    sizes no ordinary workspace reaches, in words, never silently.
  - **Elsewhere.** `internal/tilesbx`'s run output (`headTail`) had a real
    bound — its writers are Write-only; now pinned by a test through a
    socket copy. The direct (isolation off) go build used
    `CombinedOutput`: now the same 1 MiB. xbind's own fixed tools on its
    own data (gocryptfs, fusermount, newuidmap, go env, nvidia-smi, the
    release build) are left as they are.
  - **Amended 2026-11-29 (the owner: "make sure it's high enough like at
    least 1gb / tile mem limit to generally never get in the way").** The
    default is 1 GiB (`DefaultMaxOutput`), and every bound that FAILS a run
    is the default: ls-remote, the untracked list, go list, the seed's
    sqlite report. Left as they were: the estimate's walk (256 MiB — a
    listing past it was refused in every release, by a length check after
    the fact), du's one line (1 MiB), the preview's answer (20 MiB; a
    picture past 12 MiB is refused anyway), and every Truncate bound — a
    view's documented cut, which fails nothing. Stderr keeps 64 MiB
    whatever the bound. A bound one run may reach alone no longer bounds
    the daemon, so what all runs in flight keep TOGETHER is bounded at
    4 GiB (`totalMax`, `held`, `holdOutput`): a run whose stdout does not
    fit is ended and fails (`OutputCapError.Total`) — Truncate too, since
    a cut for want of room would read as whole — its stderr is dropped,
    and a run gives its bytes back when it returns (its Result is the
    caller's from there). Rejected: the tile's memory limit as the bound
    (the output is held by xbind, outside the tile's cgroup, and a flat
    number is one rule to document); 1 GiB a run with no total (as many
    GiB as a tile's writer starts runs).

- **D261 — A local `make integration` runs as the machine has room, not
  as four shards (2026-11-28; branch `speed/int`).** hack/testshard
  (local.go, sched.go, pool.go, scratch.go, affected.go), test/prebuilt,
  hack/integration.jsonc's `local`, docs/maintenance.md → "Integration
  shards". CI keeps its shards unchanged.
  - **What.** The suites' test binaries are built once and the helpers
    (xbind, bx, xbin-vmagent, the fakes) once per run; tests are grouped
    into processes by their times and run longest first under four
    budgets: CPU tokens in a pool every local run of the user shares (an
    equal share each while another waits), a machine-wide cap on test
    processes (`max_procs`), RAM, and the scratch's bytes, inodes and the
    user's quota. Every planned test must report a result.
  - **Why a process cap and not the CPUs.** Measured on the 192-thread
    box: a sandbox over fuse-overlayfs launches at ~40/s machine-wide
    whatever the concurrency (8, 16 or 32 isolated boots at once: 43, 34,
    42 confined runs/s; the kernel overlay ~180/s), and a fresh isolated
    xbind's first boot is 47 confined git runs. With all 192 tokens the
    first minute's ~60 boots took 78 s each and failed xbindtest's
    minute; at 48 processes nothing timed out. The ceiling, not cores,
    bounds the suite (~5,400 sandboxed confined runs in one run, more
    sandboxes beside them): see the speed-int report for the product
    levers (confined runs over the kernel overlay; one sandbox for a
    first boot's repositories).
  - **Why the latency tests wait for quiet instead of only being
    pinned.** TestLatencyGoSaveToServing's dev case: 768 ms median alone,
    2.8 s pinned to 8 cores of its own beside ~140 processes — the
    contention is in the kernel and FUSE, not on the CPUs. So they start
    when at most `alone_quiet` processes still run, which the run's last,
    long, mostly waiting tests are.
  - **Scratch.** systemd's /tmp has a million inodes and logind a per-user
    quota (80 %), both shared with every session of the owner: the first
    full-parallel run died of ENOSPC/EDQUOT. The run picks the RAM
    filesystem with the most room for the user (quotactl_fd), budgets it,
    removes a passed process's tree, and reports a full scratch as such,
    never as test failures.

- **D264 — A confined tool run's root is the kernel's overlay; fuse-overlayfs
  stays for every root something is installed into (2026-11-29; the owner:
  "we can merge everything incl kernel overlay (make sure there wasn't a
  security reason for using fuse-overlayfs though, I don't remember
  now)").** `sandbox.Spec.KernelRoot`, set by `confine.Run` alone;
  `mountRoot` tries the kernel's mount for a root with no upper of its own
  and falls through to fuse-overlayfs when it is refused.
  - **Why fuse-overlayfs was there: function, not security.** It came with
    the range-uid sandbox (88fb80ab, 2026-07-04) "so unprivileged directory
    renames work (apt install); kernel-overlay fallback when absent" — an
    unprivileged kernel overlay has no redirect_dir. D78 then ran its tools
    in the same sandbox and inherited the root, noting the price ("~45 ms
    per run with fuse-overlayfs (~17 ms kernel overlay)"); no entry gives a
    security reason, and the kernel's overlay has been every sandbox's root
    on an install without the helper since that day.
  - **What was checked.** The tool's privileges are set after the root is
    made and do not depend on what made it: no capability in any set,
    no_new_privs (a setuid file of the image gives nothing), the syscall
    filter, a mount refused — asserted on both roots
    (`TestConfinedRunRootIsTheKernelsOverlay`). The mount is the init's,
    with fixed options, over xbind's own image and a fresh tmpfs layer the
    run's `TmpfsBytes` sizes (`TestTmpfsIsSized`); nothing a tile writes is
    a layer of it — tile paths are binds. The lower is never written by
    either driver. What changes is which kernel code serves the tool's file
    calls on `/` (overlayfs instead of FUSE), and that no fuse-overlayfs
    process — root in the sandbox's user namespace, capabilities and all,
    parsing the tool's requests — runs beside the tool any more.
  - **Measured**: a run starts in 42 ms instead of 108; launches at once
    go from about 50 a second to about 200 on 192 threads; a fresh xbind's
    47 git runs take 2 s instead of 5; `make integration` 310–323 s →
    240–284 s.
  - **Mounted `userxattr`** (the owner's dmesg, 2026-11-29: seven
    "overlayfs: failed to set xattr on upper … try mounting with
    'userxattr'" lines for every tool run): the overlay's marks go in
    user.overlay.*, which a mount in a user namespace may write (tmpfs
    takes them since Linux 6.6; before that the kernel still mounts, and
    still says so). A kernel that refuses the option gets the plain mount.
    The roots with a kept upper on an install without fuse-overlayfs are
    mounted as they always were, and still log (not changed here: what an
    existing upper holds was written without the option).
  - **The way back**: `XBIN_CONFINE_ROOT=fuse` (docs/config.md), read at
    each run. The fallback is tested by making the mount refuse in the
    test's own init (`kernelRootMount`, `TestKernelRoot`).
  - **Rejected:** the kernel's overlay for terminals and backends (apt);
    for a root with a kept upper (a layer is mounted by the driver that
    wrote it — the overlay-flavour stamp, D120); a flag instead of an
    environment variable (confine reads it where it runs, as it reads
    `XBIN_CONFINE_TRACE`).

- **D262 — No migration: a person's unencrypted home is replaced by a new,
  empty encrypted one, and kept (2026-11-29; plans/homes/encrypted-homes.md
  §0.0; supersedes D256).** The owner, verbatim: "Encrypted homes
  (migration - I told you we can skip the migration implementation fully,
  after upgrade I expect fresh homes - maybe keep unencrypted old ones for
  ability to revert / manually roll back + add admin warning with cleanup
  instructions".
  - **The switch**: at a person's first session where a home can be born
    encrypted, and while no session of theirs holds the plaintext home, a
    new volume is made in its place; its `state.json` names `homes/<id>` by
    its identity as the previous home. While one holds it, a new session
    joins it (one home in use per person). A sealed vault refuses that
    session (the owner acknowledged: "with a sealed vault, terminals won't
    start until it is unsealed"); auto-unseal installs are not affected.
  - **The old home** is never bound again, written, moved or removed by
    xbind. **Rollback** is the operator's switch: `--homes-encrypt=off`
    gives each person whose previous home is still there, as the very
    directory, that home again (the volume kept, unmounted); on again, the
    volume. No per-person command. A previous home restored from a backup
    has a new identity and is not used (rejected: matching by path — it
    would hand a directory nobody vouched for to a person).
  - **Admins** are shown each kept unencrypted home (person, absolute
    path, size, since) in `GET /homes` and `bx homes status`, and a
    standing alert while any exists, with the cleanup instructions. xbind
    gets no delete route: the admin removes it on the host by hand.
  - **The person** is told once, in their first session on the new home,
    that it is new and what is not in it (coding-agent logins kept in the
    home, SSH keys, git config, shell history; saved sign-ins stay).
  - **Removed**: the migration engine (D256) and everything only it used:
    `internal/hometree`, the `migrating` state, notes, the space rule, the
    tool leaf, the migrate routes and `bx homes migrate`.
  - **Staying unencrypted through the upgrade**: `XBIN_HOMES_ENCRYPT=off`
    in `/etc/xbin/xbin.env` before it — never the flag, which v0.3.85
    refuses.

- **D266 — A row of Waiting for you offers Allow only where it showed
  everything the approval binds; Deny always (2026-11-29; the owner's
  issues "Approval list - no way to Deny/Approve straight from the list"
  and "When viewing approval there is no way to close the approval window,
  only Deny/Start").** web/agent-row-words.js (the rule), bx-agent-panels.js
  (the rows), bx-agent-approve.js and bx-agent-changes.js (the ×),
  internal/server/startchoice.go boundText (xbind's side).
  - **Deny on every row that decides** — a request of a kind the chrome
    knows; Reject for a proposed plan or admin changes: denying needs no
    reading. Order everywhere: Deny (quiet) left, Review…, the Allow
    primary right.
  - **Allow only where the row shows all the approval binds**, as xbind
    read it, and only what the sheet's Allow sends as the sheet first
    shows: once, a start's preselection, no sign-in tick, no Home answer,
    nothing remembered — save the one sign-in decision a row takes itself
    (the tick on the row, below). Per kind: a tile call — method and path whole, a
    text body (bodyShown, whole, JSON / plain text / none), a preview with
    nothing a tile call's doesn't hold (the lock screen's key list, D241,
    without its notification-sized bounds: the web's row has Show all); a
    new session's start — the coding agent, model and mode as preselected
    (chips), the network, the brief; a new tile — template, place, owner,
    body; a web page — the whole address and why xbin asks; an MCP tool of
    the workspace's tiles — server, tool, its mark, the arguments. A text
    follows the follow-up rows' rule (D251/D252): whole when it fits, else
    its first lines and Show all, then Allow once all of it was on screen.
  - **The sign-in tick on the row** (D267's follow-up, same day): every
    start by a person with a saved sign-in for its coding agent offers
    that sign-in's line (D230, unticked), so a rule that kept every
    sign-in decision on the sheet kept all of those people's starts there.
    Where the start's ONE sign-in decision is that line — a saved sign-in
    offered, no trust line, nothing else the sheet would ask
    (`signinTick` beside `signinDecision`) — the row draws it: the sheet's
    words, the sign-in named from the person's own list, its warning,
    UNTICKED, held like the sheet's tick (WidenGuard), never remembered.
    Start sends what the sheet's Start sends in that tick state (one
    function, `allowBase` + `pickBody`, for both). Where the start would
    begin signed out without it (`signedOutStart`), the row says so in one
    line and Start waits for the tick; starting signed out stays the
    sheet's. Ticking or unticking re-arms the row's buttons.
  - **What keeps a row at Deny and Review…**: whatever else the sheet would
    ask a choice of or warn about — a sign-in first (the row says why:
    "Claude Code isn't signed in here — Review… to sign in"; the sheet has
    the card), the saved sign-in's tick with anything more
    (`signinDecision` in agent-start-words.js, the one predicate), a trust
    line, a Home question, a
    bypass mode preselected or suggested and not taken, a resume, a session
    to continue (its own row), a VM or GPU, a body nobody can read, hidden
    characters, another content type, a warning, `readWeb`, an outside MCP
    server, a tool that changed, a preview key the row doesn't know, an
    older xbind's start without choices; plans and admin changes (ticks).
    When in doubt, no Allow. The wider choices (always this action, this
    tool, every change to a tile) are the sheet's only.
  - **Held like the sheet's Allow**: a row's buttons answer only the
    person's own click, ARM_MS after the row shows and again when the list
    changes, never Enter (the follow-up rows' code path). Stopped (state,
    or a 409 {refusal} to a row's Allow): no row offers Allow, the list
    says why once. A 409 {changed, reload}: nothing decided, the list read
    again, xbind's words on the row.
  - **xbind holds it** (the follow-up rows' mechanism, extended): with
    `knows: ["seen-text"]` an approve says `seen.textLen` for a tile call's
    and a new tile's body, a web page's address and an MCP tool's
    arguments too (boundText), required there (400) and only the whole
    length allowed (409 {changed: "text"}); without the word nothing
    changes for those kinds — no client up to now said it for them, so no
    older client is refused (the 4000-character rule of D253 stays the
    brief's and the message's). The web's sheet says it too, so a row and
    the sheet send one body. `takes` names it `seen-text-kinds` for the app.
  - **The ×**: the approval sheet and the plan / admin changes review have
    a close control in their bar, "Close — decide later" — exactly Esc
    (`later`): it waits in the list, a Review all goes on. No third button
    between Deny and Allow.
  - **Rejected**: the lock screen's fit as the row's gate (four short lines:
    the web's row can show more with Show all, and holds it to xbind's
    length); Allow on a start that offers the saved sign-in with its line
    off the row (it would decide the tick by leaving it — the row draws
    the line instead); "always" from a row.
  - **Not here**: the app's Needs you (a separate change; the app's rows
    keep their smaller fit, D253). Since landed (wsagent/ios-parity):
    XbinCore RowWords.appRowAllow — rowAllow, the app's fit (6 lines, 400
    characters), takes seen-text (+ seen-text-kinds but for a start).

- **D267 — The person's own act on an agent-started session's sign-in card
  is the tick; a session that comes up signed out waits for its person
  (2026-11-29; amends D230; the owner: "before workspace agent starts an
  ACP tile agent the start command should assert sign-in OR if a started
  tile agent prompts for signin, the prompt should propagate to workspace
  agent").** The loop he hit: a session his workspace agent started came
  up signed out; he signed in on its card; the card restarted it "to use
  your saved sign-in", and `signinRestart` gave a session the agent
  started exactly what it carried — none. Signed out again, the card
  again; each round minted a one-year token ("Claude Code 3").
  - **The tick, on the session's card.** D230 lets a sign-in into a
    session the agent steers only by the person's tick on xbin's own
    sheet, for that start. Their act on that session's own card —
    "Use my <label> sign-in in this session" (or "Sign in and use it in
    this session"), in xbin's chrome, armed like Allow — is the same
    explicit act for that session: the restart names the sign-in
    (`POST …/restart {signin}`), person-only (signinPerson minus the
    agent: never the agent, a session's or a tile's token, view-as, the
    root token), judged by the same rule (the trust card first on a tile
    that isn't only theirs), refused before the session ends when it
    can't go in, kept by later restarts (it carried it). The row the
    agent reads names no sign-in — the restart of an agent-started
    session is judged as one (`o.origin`), which also closed an older
    leak: a ticked start its person restarted named its sign-in there.
    Rejected: binding a sign-in to the session by a separate route
    (another person-only surface for the same act), and letting any
    restart of such a session ask for the default (a restart nobody in
    the session asked for — a tile manager's protect or reassign — would
    widen it).
  - **Never mint beside a usable one.** On every session, a card offers a
    saved sign-in that would serve before a new one; a restart after a
    sign-in saved there names that sign-in (an older default that was
    refused or expired was used in its place: the same loop on a person's
    own session); a new sign-in replaces a refused or expired default.
  - **Signed out, after the start.** The session's row says
    `needsSignin`; the brief is held while no turn of it ran, carried by
    the restart a sign-in makes and sent then (or by the first turn that
    works after a sign-in of the CLI's own); the dock's Waiting for you
    lists it; the agent is told in words that only its person can sign
    in, the brief goes in once they did, and not to start another
    session — and that it runs, after. The agent is never handed a link,
    a code or a key. Only agent-started sessions wait: a person's own
    shows them the card.
  - **Before the start.** start-defaults' `signIn` is kept per home a
    session mounts (a tile's fresh home has its own logins); "needed"
    makes `tile_agent_start` say the person must sign in first, and the
    sheet say so above its buttons, with the remedies in place and
    "Start signed out — it will wait for you to sign in" as the
    secondary choice. An unknown hint blocks nothing.
  - **Found on the way.** claude-agent-acp 0.81.1 honours
    `CLAUDE_CODE_OAUTH_TOKEN` on an empty home, and answers a token the
    API refuses (401) as -32603 `errorKind: "authentication_failed"`, not
    -32000: nothing classified it, so a refused saved sign-in showed a
    plain turn error and was never marked refused (`sdk/acp`
    `IsAuthRefused`). "Sign in on this tile only" ran its login in a
    shell whose home was judged anew, while the agent session kept the
    home it started on: the shell takes that session's home now
    (`/ws/term?for=`), read from the session, only ever narrower.
  - **The follow-ups, same day.** The card's "Use a terminal instead"
    opened an ordinary shell tab for the CLI's login with the same bug:
    `for` is taken by any shell now (the caller's own agent session on
    the same tile, never a client-named home), the tab skips the home
    question (the session's home is the answer). A saved sign-in its
    coding agent refused, or one expired, was still offered as a start's
    line to tick (`SigninForStart`): an approval offers only one that
    would sign the session in (`offerable`), as the card's "Use my …"
    already did. And the row's tick (D266 above).

- **D265 — An agent changes what waits for its person by replacing it, in
  one step; it withdraws only its own (2026-11-29; docs/protocol/
  delegation.md §Withdrawing and replacing, docs/workspace-agent.md §How
  approvals work).** The owner: "Workspace agent: agents can't
  modify/withdraw proposals." Once filed, a request, a plan or admin
  changes sat in "Waiting for you" for 24 hours (7 days) whatever its
  person said next; the model could only file another beside it.
  - **Replace, never edit in place.** An approval binds exact content —
    the ticket is the method, path, query, body and type the person saw,
    a plan's line is pinned to its sentence and what it resolved to. An
    edit in place would mean either re-describing and re-pinning a request
    under its old id — every client, push and log that named the id would
    then name content nobody saw under it, a sheet open on it would Allow
    other words than it showed, and "already decided" would have to be
    told apart from "edited meanwhile" — or a second, softer approval kind.
    A new request is none of that: judged, described, shown and decided
    as any other, with its own id, 24 hours and push. What makes it a
    *modification* for the person is only that the old one goes in the
    same step: `replaces: <id>` on `POST /delegate/requests`,
    `/delegate/changesets` and `/delegate/plans`, handled under the lock
    the person's list is read under (a change set's two files under the
    sets' lock, the old one written first: a crash between leaves nothing
    waiting twice). The old one is `withdrawn` with `replacedBy`; an
    approved and unused ticket of it ends with it; a standing approval
    given on it is the person's separate choice and stays. A plan is
    replaced whole: one review.
  - **Only what still waits, only the agent's own.** Pending, approved and
    unused, or a start that failed and its person may try again; a
    proposal nobody decided. Anything else is 409 with its state — the
    model is told what became of it and nothing is filed. Withdraw scoped
    by person alone, so any holder of the person's could take back
    another's: a holder now reaches only what it filed (404, as another
    person's), and `DELETE …/changesets/<id>?open=1` withdraws only a
    proposal still proposed — the agent's plain DELETE of a decided plan
    cancels its waiting line (§Lines that wait), which the model's own
    withdrawal must never do on its own.
  - **xbind's words, not the agent's.** The new one carries `replaces:
    {id, created, line}` — xbind's sentence for the sheet and the review
    ("This replaces an earlier request from your agent, which is now
    withdrawn: nothing you allowed for that one carries over."); the row
    says "replaces an earlier request" in the chrome's own words. The log
    gets a row for the old one (`under: "replaced"`), the old one's
    notification is taken back as for any withdrawal.
  - **The model's side**: `replaces` on every tool that files (one more
    argument rather than a tool per kind), `request_withdraw`, and
    `pending_requests`, the read of what waits with the numbers —
    `admin_changes` lists admin batches only, and the notify state is not
    the model's to read. The backend looks a number up among the
    conversation's own rows only. A replacement of what was decided
    meanwhile reads it again at xbind, records it, and says it in the
    answer — not again as an update. The prompt asks for it once, for the
    person's word or a mistake found, never withdraw-and-refile; xbind's
    caps (20 pending, 200 kept, 10 open sets) bound a loop anyway.
  - **Compat.** An xbind before this reads its bodies strictly: the field
    is its 400 that lists the fields without `replaces`. The backend then
    withdraws the old one first and files after — never both waiting, in
    two steps. A backend before this never sends the field.
  - **Rejected:** a `PATCH /delegate/requests/<id>` (the edit in place
    above); withdrawing and filing as two calls from the backend (the
    person sees both, a notification for each, and a crash between
    leaves the wrong one); a dedicated `*_replace` tool per kind (the
    tool list grows by eight, and the model must pick the tool by the
    kind of what it replaces anyway); refusing a second start on a tile
    while one waits (it blocked separate work; the answer says the other
    one waits and how to take it back).
  - **Not done:** the app's sheet doesn't show the "replaces" line yet (its
    Needs you follows xbind's state: the old one leaves it, its
    notification goes). Since done (wsagent/ios-parity): the sheet's and
    the review's banner, the row's part, the settled and log words.

- **D270 — Previews wait their turn; research fans out, in groups and eight
  at once; xbin's standing lines end every brief (2026-11-30).** From the
  workspace agent's retro of a real task on v0.3.87 (restyle six tiles)
  and the owner's additions: "Previews - shouldn't error to agent - should
  just queue N previews and process them sequentially; Research agents -
  workspace agent should be encourage to spawn > 3 at the same time,
  Possibly give it a tool to spawn agent group, where in the tool it gives
  one prompt once, and a list of tiles to run that research prompt on".
  - **Previews queue** (amends D234; `internal/preview/queue.go`). A
    workspace agent and its tile agents (`bx preview` from a tile's
    terminal) preview as the same person, so the per-person cap of one
    turned every look but the first into a 429 ("Previews were busy twice,
    so one tile still has no look from me"). PerUser and Total stay the
    RUNNING caps — they bound the browsers, ~0.4 GB each; a render past
    them waits holding no browser, and its call answers when drawn. Fair:
    when a slot frees, the next render is the oldest of the person given a
    slot longest ago, among those below their own cap — round-robin over
    people, first come first served within one. Bounded: 8 a person and 16
    in all (`XBIN_PREVIEW_QUEUE_PER_USER`, `…_TOTAL`) — at 1.5–3 s a render
    both drain in about 20 s; one past either is 429 at once, one text for
    both. The wait is min(60 s, 105 s − XBIN_PREVIEW_TIMEOUT), floor 10 s,
    so wait and render fit the agent's 120 s tool timeout; at the bound it
    gives up with its place; a caller whose request ends leaves at once.
    `GET /preview` gains the bounds, `waiting` for an admin only. The
    backend doesn't retry a line-keeping xbind's 429 (it would only wait
    again) and tells the model to go on and look later; against an older
    xbind it waits Retry-After and asks again while a render still fits.
    Rejected: plain FIFO (one burst holds everyone back), an unbounded
    line (callers kept past their patience), a client retry loop against
    the new xbind, raising the running caps (memory is what they bound).
  - **Research: the real cap was the gate, not the 3.** The tool said "at
    most 3 run at once" (wsResearchMax; the project coordinator's is 4,
    D222 — neither with a recorded reason), but a person's partition gets
    maxActiveRunsPerUser (2) of the process's model calls and the gate
    keeps one for top-level calls, so a workspace agent's subagents made
    ONE model call at a time; and the tile-wide cap (maxActiveRuns, 4,
    subagents 3) was shared by every person's agent. A workspace agent has
    no config anything can set and one provider, xbind's LLM connector,
    which already bounds each person's calls in flight (16 by default) and
    spend (quotas). So in workspace mode: 8 research subagents of a
    session run, the gate holds the session's call and 8 subagents', and
    the tile-wide cap is 32 (the slots' most) — 3–4 people fanning out at
    once. An admin's lower connector concurrency is met by the 429 retries
    a model call already has. Past 8, research queues instead of failing:
    a new subagent waits behind the oldest open one nothing waits behind
    yet (a quiet `deps` park: started when that one ends, without its
    answer), so there are as many lines as runs and never more than 8 at
    once; its ten minutes count from its start; 16 may wait. Rejected: a
    queue at the model gate alone (a queued run's ten minutes would tick
    while it waited), and handing a queued run the answer it waited behind
    (another tile's — noise, and the deps hand-over's default).
  - **research_tiles.** One question, a list of tiles (16 at most): each
    gets exactly the subagent `research` starts (the binding from xbind's
    map, never the call; the same reader, bounds and queue) and the call
    waits on all of them as one `subagent_wait` — its result opens with
    the tiles that couldn't be researched and why (never dropped), then
    each answer cut to its share of 14 KiB, `subagent_result` for the rest.
    Its own tool rather than `tiles` on `research`: a different answer
    shape (per tile, a head) and no `save_as`. The prompt says to use it
    for a request across tiles.
  - **xbin's standing lines end every brief** (`xbin.BriefStanding`): no
    test or fixture data in a tile's live data (a copy or a deployment of
    the tile), no restart of the live backend unless the task needs it,
    said in the report, and a last line that sums up what was done and
    what is left — what the retro's tile agents lacked, and the part of a
    report that survived when the whole wouldn't open. The backend writes
    them under its briefs; xbind recognises them, word for word, at a
    brief's end and labels it `briefBy: "agent+xbin"` — the review's label
    stays xbind's word and true — ends its own update brief with them, and
    refuses a brief that carries their first line elsewhere. Rejected:
    xbind appending them to the agent's text (a request pending across the
    upgrade would no longer match its ticket's body), and a heading the
    agent writes and nobody checks (the text's own claim).
  - **…and they are not the agent's text to read each time** (amended the
    same day). Drawn as part of the brief, the four lines took every short
    brief past a row's fit (12 lines, 1,200 characters, its box: at 430 px
    even a short one), so Waiting for you asked for Show all again — one
    by one, the opposite of this round (approvalsUx@own failed on it; the
    pass was not weakened). The block is fixed, recognised byte for byte by
    xbind and labelled as xbin's, so: **xbind says where it is** —
    `briefStanding: {at, len}` beside `briefBy` (a request's
    preview.session, a plan line's start, a dry run; kept when the preview
    is drawn again at the approve), in UTF-8 bytes of the brief:
    prompt[at:] the blank line and the block, prompt[:at] the text above
    them — only where xbind itself recognised the block at the end
    (`agent+xbin`, and its own update brief, `xbin`). **The chrome draws a
    brief in two parts**: the text above in the box — it alone measured
    against the row's 12 lines, 1,200 characters and box, it alone
    deciding Show all, it alone clipped on the sheet — and the block as ONE
    labelled element under it, "+ xbin's standing lines", closed by default
    on a row, the sheet and a plan's start line, opening to the lines
    (agent-chrome-words.js briefParts, briefShown; agent-start-words.js
    rowSeen; bx-agent-approve.js standingEl). **The rule stays all of the
    agent's text on screen** (D252, D266): the brief counts as on screen
    when the text above was whole on screen and the element was drawn,
    open or closed — the approval then says `seen.textLen` for the whole
    brief, as xbind requires (unchanged). Only by xbind's mark — never a
    constant or a search in the chrome: a text that merely looks like the
    block stays the agent's text in the box; with no `briefStanding` (an
    older xbind, a brief without the block) nothing changes, and an older
    client draws the whole brief as before (additive). Messages carry no
    block (`tile_agent_message` sends the model's text alone; only a
    brief — a start's, a continue's, a plan line's — ends with it), so a
    message's row is unchanged. The iOS app takes the same split (its
    rows' 6 lines and 400 characters count the agent's text alone; the
    lines are one closed disclosure on the sheet, a row and a plan line).
  - **One review for one intent; signed out first.** `tile_agent_start`'s
    answer, when another start of the same turn waits at xbind, says to
    make them one plan (withdraw, then `plan_propose`: a plan replaces only
    a plan) — it still files: refusing blocked separate work (D265's
    review); `tile_agent_brief`'s answer leads with a start that would
    begin signed out (D267's signIn "needed"); the prompt says both, and
    that a brief never loosens what xbin's docs specify (a brief allowed a
    round status dot where the theme guide says 8 px squares), within its
    16 KiB by tightening wording, no rule dropped.
  - **The theme's tokens are one search away.** The agent couldn't confirm
    `--bx-info` exists: the docs shortened names ("each with a -bg tint"),
    and the search counted substrings. `docs/theme-tokens.md` is generated
    from `web/theme.css` and guarded (TestThemeTokensDoc); a custom
    property's name is one token in `/docs/search`, its defining row first.

- **D271 — A resume is judged against the home it would run on; a tile
  agent's report reads past the pictures in its log (2026-11-30).** From
  the same restyle-six-tiles retro as D270: "The full reports for
  epd-tile-llm and epd-tile-lotus wouldn't open at all — four attempts,
  same error", and "the session I tried to resume was gone after the
  runtime restart, so 'continue where it stopped' turned into writing a
  fresh brief and a fresh approval".
  - **The report.** xbind logs a tool's result as the coding agent sent it
    — Claude Code's Read of a PNG is an image block, base64 and all — and
    bounds a page of the events route by count only; the backend read a
    400-event page through a 1 MiB limit and decoded it whole, so a page
    with a few screenshots ended mid-document: "unexpected EOF", every
    time. The reader now decodes a page event by event, only the fields
    the report needs (text, a call's title, kind, status and exit code,
    file stats, turn end), skipping content blocks, up to 24 MiB a page —
    which copes with every xbind; pictures never reach the model's text.
    A report that can't be read says why, with xbind's status, code and
    words, quoted and bounded. Checked and not failing: the history route
    (the same page, plus `meta`), a session on its person's saved sign-in
    (D230's refusals are view-as only), a fresh or encrypted home, an
    event the reducer can't parse.
  - **The resume.** A coding agent reopens a session (`session/load`) from
    its own copy of the conversation in its home — never from xbind's
    history. xbind said `endedBy: "restart"` exactly when it had no history
    entry, so the backend's "continue it" always met 404; and after v0.3.86
    replaced plaintext homes with new, empty, encrypted ones (D262), a
    resume of an earlier session could only fail in `session/load`. Each
    history entry now records where its home was kept (`homeKept`, in the
    file only); `ResumeGone` compares it — for older entries their start
    against the volume's replacement time — and the tile's home rule with
    the home a session gets now. A mismatch refuses the resume before
    anything starts (409, words for the person and their agent), shows as
    `resumeGone` on history rows, and makes a restart start fresh. Where
    xbind can't tell, a failed `session/load` says the agent couldn't
    reopen it (sdk/acp `ErrNotReopened`). Sessions that end without a
    transcript are remembered for the boot, so the compact read says `exit`
    (+ `last`) rather than `restart`; `restart` means no transcript, and
    the workspace agent never offers to resume such a tile agent.
    `FlushAgents` runs before the watcher stops.
  - **Rejected:** copying the coding agents' stores into the new home (D262
    carries nothing over on purpose; the previous home is never opened),
    resuming from xbind's transcript (the CLI never reads it), and a
    smaller page shape on the events route (the reader copes; it would
    only save bandwidth).
  - **Not done:** a tile agent whose turn failed but whose session is still
    open is not messageable from the backend (only worded correctly);
    xbind saves no history during a live session, so a crash mid-turn
    still leaves no entry.

- **D268 — Approving a start is accepting the sign-in it names: a warning,
  not a tick (2026-11-30; amends D230 decision A and D267; the owner,
  after a real task on v0.3.87: "the 'use your signin' checkbox really
  does not need to be a checkbox, can just become a red warning and
  accepting the approval accepts using the signin").** internal/term
  signin.go (THE RULE), internal/server signinstrust.go (signinUse),
  startchoice.go (approveTakes), delegatesessions.go (connectorServes),
  delegatestart.go, planstart.go; web/agent-start-words.js (signinWith,
  SIGNIN_START), agent-chrome-words.js approveBody, agent-row-words.js,
  bx-agent-approve.js (signinWithRow), bx-agent-panels.js,
  agent-plan-words.js (namesSignin, signinLines), bx-agent-changes.js.
  - **The rule.** A saved sign-in goes into a session the person's
    workspace agent starts only by that person's own approval click for
    that start, in xbin's chrome — that has not changed; what changed is
    that the click is the Start itself. It goes in when, all at once:
    (1) the start is approved — never under "start without asking"
    (nobody accepted anything), never by the agent, a page, a script
    (WidenGuard, isTrusted, ARM_MS) or a notification; (2) a session the
    person opened themselves on that tile would carry it: signinJudge
    (their session, sandboxes or a dev workspace, the switch, a source
    only theirs or trusted) and the credential rule — `connectorServes`:
    not where the rule in force (the workspace's connector-first or
    connector-only, an org's rule, the person's saved choice of the
    connector) gives the coding agent the connector and the connector can
    serve it; and offerable (not refused, not expired); (3) the approval
    names it: this version's client says `knows: ["signin-with-start"]`
    with `seen.signInId` — the sign-in its sheet showed, required (400),
    and refused as changed (409 `{changed: signin}`, nothing decided)
    where xbind offers another now — and does not say `signin: false`;
    (4) where the tile asks for trust, the trust line is ticked too.
  - **What each client's approval means.** With the word: the offered
    sign-in unless `signin: false`. Without it — v0.3.87's pages still
    open, the released iOS app, every client before — exactly as before:
    `signin: true` (the ticked line) puts it in, absent puts nothing in.
    No older client is read in the new way; an old page reloads into this
    one. `takes` names the word for an app newer than its xbind.
    `preview.session.signInWithStart: true` (and a plan line's `start`)
    says a start this xbind filed is decided so; a start filed before an
    upgrade has no flag and keeps its tick on this version's sheet and
    row (the D267 path stays, for those).
  - **Opting out**: "Start without my sign-in", one quiet link-button
    under the warning, on the sheet only (and a plan line) — never on a
    row. It says what the session then runs on (`offerWords.optedOut`),
    "Use my sign-in" takes it back, and either way Start waits ARM_MS
    again (what it sends changed). Where the coding agent would then
    start signed out, the D267 signed-out line (SIGNED_OUT.without) and
    the secondary "Start signed out — it will wait for you to sign in".
  - **Trust stays separate.** A tile whose source isn't only the
    person's keeps its trust line, unticked, its own lasting answer;
    approving without it starts the session without the sign-in
    (TrustAsked, as before), and such a start stays Deny and Review… on
    its row. Not folded into Start: trust is about the tile, for every
    later session there, and a start is one session.
  - **The connector case** — decided by reading what a person's own
    session does, not by `ProviderLLM.Use`. The approval used to skip the
    offer wherever the providers row said "connector"; under own-first
    (the default) that row says "connector" once the home was seen
    signed out, though a person's own session there takes their saved
    sign-in (signinTake's connector test is the rule's, not the home's).
    So a start now names the sign-in where the rule is own-first or own,
    or where the connector can't serve that coding agent, and names none
    where the rule gives the connector (ProviderLLM.Rule, not on the
    wire). Residual, stated: where the CLI is also signed in on its own in
    the home the session mounts and the host prefers that (Codex's
    `auth.json`, a KeyHome harness) the host leaves the saved sign-in out
    and the session says so — the warning over-states then, never
    under-states.
  - **Each path.** Sheet and row: as above, one body (allowBase +
    pickBody, joinBody). Try again: decided like an approval — its sheet
    names the sign-in, Try again accepts it unless opted out (nothing of
    the earlier decision carried over). A continue (D251): carries the
    session's own sign-in as a chip; nothing new is accepted, no word is
    sent (picked() drops the flag). Several of Waiting for you at once
    (D269): selected like any row; the selection bar carries the warning
    and **Allow selected** is the acceptance for each (D269 below). A
    plan's start line that names the sign-in (namesSignin): the same
    warning, no tick of its own, and it starts TICKED like any line
    without a warning — the sign-in is a stated fact with its warning,
    accepted by **Apply** (the precedent: "acts without asking" became a
    fact on the line in D251 and stopped unticking it); the review's
    footer says it once more beside Apply, "3 of the ticked lines run on
    your sign-in" (signinCount), and Apply waits ARM_MS again whenever
    that count moves (a line ticked or unticked, opted out or back). The
    apply's existing `signin: [n]` lists every applied line that names it
    and wasn't opted out; the line has the same quiet opt-out, which says
    what the session then runs on. A line that asks for the tile's trust
    keeps its trust tick and starts unticked; a line with a real warning
    (public, quota, an admin's line) stays unticked as before. A session's
    own sign-in card (D267) is unchanged: the act there is the acceptance
    for that session.
  - **Withdrawn (2026-11-30, the same day): the line's tick as the
    acceptance.** The first build of this decision kept two safeguards of
    its own — a plan's sign-in line started unticked, its tick armed like
    Allow, and (D269) a start on the sign-in was selected only by its own
    box. Together they put the owner's six clicks back for exactly his
    case (six Claude Code starts on his sign-in: six boxes and an Allow,
    or six ticks and an Apply), and his complaint was the six: "accepting
    6 times is not great". One acceptance for several is the point; what
    holds it is that the acceptance is a click that says what it accepts —
    the warning on the bar, on each line and in the footer, how many and
    which sign-ins — armed and never Enter.
  - **A plan binds what its review showed** (plan-seen). A plan's lines
    are fixed when proposed (ChangeItem.Start), so the apply already puts
    in exactly the sign-in each line named; the apply now also says it —
    `seen: {"<n>": {signInId}}` for each line in `signin`, held to it
    (409 {changed: signin, reload}, nothing applied, where a line names
    another) — and xbind refuses the whole apply as changed, before the
    set is claimed, where the sign-in a line in `signin` names was
    removed, expired or refused by its coding agent since (namedSigninGone:
    what a single start's sheet would show as another offer; before this
    the open refused that one line after the lines before it had run).
    `seen` is optional — v0.3.87's page sends `signin` alone and keeps its
    meaning — and `takes` names `plan-seen` (an xbind before it decodes
    the body strictly). A sign-in still named but no longer the person's
    default is not "changed": they accepted the one they were shown
    (D230).
  - **Rejected**: changing what an absent `signin` means for every client
    (an old page's untouched tick would carry a sign-in its person never
    accepted); a preference "always use my sign-in for agent starts"
    (D230 rejected it: it would be the default again, without a click per
    start); folding trust into Start; an opt-out on the row (the row is
    the quick path; the exception is the sheet's).
  - **The iOS app** has it too (the warning and "Start without my
    sign-in" on its sheet, rows and a plan's lines; the word sent only
    where `takes` lists it). Its trust line is still the web's: a start
    whose tile asks for trust is decided from the app without the
    sign-in, and says so.

- **D269 — Deny with words; decide several at once (2026-11-30; the
  owner, after a real task on v0.3.87: "accepting 6 times is not great …
  in approvals there is no way to tell the agent what to change, there's
  just deny; Group approvals would be quite nice").** internal/server
  delegatenote.go, delegateapi.go, changeset.go; internal/delegation
  (Request.Note, ChangeSet.Note, Call.Note); the agent's backend
  ws_notify.go (wsDeniedWords, wsRejectedWords); web/agent-decide-words.js
  (the rules), bx-agent-approve.js (noteBox), bx-agent-panels.js (the
  list's selection and bar), bx-agent-changes.js.
  - **Deny with words.** Beside Deny — on the sheet, a row of Waiting for
    you, a plan's or admin changes' review — "Ask for changes…" opens one
    field, "What should change?", and **Deny and tell my agent** (Reject
    and tell my agent), quiet like Deny. Enter in the field is a new line
    and decides nothing; Escape closes the field, not the sheet; an empty
    field sends nothing. `POST …/deny {note}`, `…/reject {note}`: plain
    text, trimmed, ≤ 2000 bytes, no control character but a line break
    or a tab (400), never on an approve (400), never on another person's
    request to an admin (400: no agent of the admin's to tell). Kept as
    the request's (set's) `note` in the person's delegation data beside
    the request's body and the agent's summary (data/delegation/<user>/,
    0600, xbind's own — not separately encrypted, as the rest of the
    request isn't); read by the person and the agent that filed it. The
    person's log says `note: true` — that there were words, never what
    (the log keeps no free text: no summary, no arguments, D240).
    `takes` names `deny-note`: an xbind before it reads the body strictly
    (400), so an app newer than its xbind sends words only where listed.
  - **What the agent hears.** The backend reads the denial as any other
    and the request's workspace update says: "denied by your person, who
    wrote, in xbin's approval: «…» Their own words, as a message from them
    about this request. Nothing ran, and it approves nothing: change what
    they asked for and file the new request — it replaces nothing, this
    one is decided — or ask them if what they want isn't clear." The
    words carry the person's authority — they typed them in xbin's chrome
    — so they are named as theirs, but they stay inside the update for
    that request (one line, markers defused, redacted, quoted: a note
    that imitates "[workspace updates …" opens nothing) and never read as
    xbin's instruction or as an approval. The system prompt is not
    changed (its budget, and another change in flight): the guidance is
    the update's own line. Evals: a denial with words → exactly one new
    request reflecting them, a fresh one, nothing approved or run; a plan
    rejected with words → the words in the update.
  - **Group decisions.** In Waiting for you, with two or more rows that
    decide, every row that decides has a select box; a row whose text
    still needs Show all (or a scroll to its end) can't be selected until
    it was shown whole. Two or more selected: a bar (sticky over the
    list) — **Deny selected (n)**, for any rows; **Allow selected (n)**
    only where every one selected offers its own Allow now (else the bar
    says how many can't be allowed from the list); "Select all that can
    be allowed (n)" in the list's header. One mechanism: the bar sends,
    one by one in the list's order, exactly the decision each row's own
    button would (`_d(r)`, `withSeenText`, the row's own sign-in state) —
    xbind sees n ordinary decisions. Held as the rows are: a selection
    is pinned to what its row would send (pickSig) — a row that left, lost
    its Allow or now sends something else drops out —, the bar's buttons
    answer only the person's own click ARM_MS after the selection or the
    list last changed, never Enter. One refused as changed is said by its
    title with xbind's words, the rest are decided; once the agent is
    stopped the rest are not sent; the selection is cleared after (a
    second click must be a second look).
  - **A start on the person's sign-in is selected like any other row,
    and the bar carries its warning** (amended the same day: the owner's
    "accepting 6 times is not great" was about exactly six such starts).
    Select all, Select these and its own box select it as any row that
    offers its Allow (its box no more armed than any other). With one or
    more selected starts whose Allow carries the saved sign-in (its
    warning on the row, or — a start filed before D268 — its row's tick
    ticked: carries()), the bar shows the red warning itself before its
    Allow: YOUR SIGN-IN, "3 of these run on your sign-in", each distinct
    sign-in's name as a chip, and the risk in the plural ("Your workspace
    agent directs these sessions and reads what they print, so what it
    tells their coding agents could expose your sign-in"). **Allow
    selected** is then the acceptance for each: each start is decided
    with its own row's body (the signin-with-start word, seen.signInId).
    The bar's buttons wait ARM_MS again whenever the warning appears,
    goes, or says another count or sign-in (barFor's signin.key), and the
    click is refused where the warning as drawn isn't the selection's
    now; a row whose tick is ticked or unticked after it was selected
    still drops out (what it sends changed). D268's rule holds: the
    sign-in goes in only by its person's own armed click in xbin's chrome
    that said it — here the bar's.
  - **Withdrawn: "selected only by its own box"** — the first build's
    safeguard (Select all and Select these left such starts out; each box
    was armed like Allow), which made six sign-in starts six boxes and an
    Allow. One acceptance for several is the point (D268's withdrawn
    safeguards).
  - **One conversation, not one turn.** xbind records which conversation
    filed a request (`session`, its handle) and not which turn: so
    consecutive requests of one conversation share a header — "n from one
    conversation", with "Select these" — and nothing claims "one turn"
    (a handle renewed after a day splits a run in two, never joins two
    conversations).
  - **Rejected**: an "Allow selected" that allows the allowable part of a
    mixed selection (the count on the button would not be what it does);
    a batch route on xbind (a second approval path, which every rule of
    the rows would have to be written again for); a note on the row
    without its field (the words need room, and a row's buttons stay
    four); remembering a selection across closing the list.
  - **Found on the way**: the log's words said "You allowed a request"
    for a rejected proposal (`decision:rejected` from a notification) —
    now "You rejected proposed changes". And a plain Reject of a plan or
    admin changes from xbin's chrome — no note, not from a notification —
    was not written to the person's log at all: every reject is now, as
    every deny is (`decision:rejected`, the set, its agent, `from` on an
    admin's Decline of another person's request; `note: true`, never the
    words).
  - **The iOS app** has both (Ask for changes… on its sheet, rows and
    plan sheet, the note sent only where `takes` lists `deny-note`; the
    selection and its bar in Needs you). And found porting it: the web's
    Resume was offered on `loadable` alone — it and the launcher's row
    now leave it out where xbind says `resumeGone` (D271) — and the
    "stopped for the update" card still said it can continue where it
    stopped; `restart` means no transcript, so it says it can't.

- **D272 — What follows a task's turn is decided by what it did, else by
  its coordinator — never by default into Needs you; a task says at
  creation whether it delivers a pull request or its answer (2026-11-30;
  agent template's Projects).** The owner's project (the xbin repo, on
  v0.3.87): the starter's task #1 ("clone, build and run the tests …
  change no code and open no pull request") answered, its dream round
  wrote two pages and answered, the coordinator built the wiki — and #1
  sat in Needs you, told to the coordinator twice as "answered", with no
  tool to end it. The owner: a task may deliver no PR; when a turn ends
  and the next state isn't clear, the coordinator decides Needs you or
  Done; a Blocked flag (on another task/PR: Working; on a person: Needs
  you); the dream round's deliverable is its files and its line, picked up
  without asking anyone.
  - **The machine as it was** (master 12f1fda6). Stored: `ws` (pending →
    queued → preparing → (signin →) ready | failed; cleaning → cleaned |
    blocked) and `phase` (open at `createTask`, project_tasks.go:246 → pr
    when a PR is recorded, `mergeTaskPRs` project_pr_adopt.go:95 → merged
    | closed by scm events, scm_router.go:448-450, or Close,
    project_tasks.go:588; deleted with its conversation,
    project_events.go:439; `done` declared, project_tasks.go:376, and
    **never written**). Derived (`taskDerived`, project_tasks.go:368):
    phase merged/closed/done/deleted → Done; ws pending/queued/preparing
    → Queued, signin/failed/blocked → Needs you; run waiting_input
    (question, approval, a coding agent's sign-in) → Needs you
    (project_tasks.go:397), running/queued/awaiting/sleeping → Working,
    canceled → Done, error → Needs you failed; phase pr → the PR column by
    its checks; queued input → Queued; **anything else — the turn ended —
    → Needs you "you"** (project_tasks.go:430), counted as no ask
    (project_needs.go:20) yet in the column. Every turn's end
    (`projectTurnEnd`, project_events.go:319) wrote `task.state`
    "answered (…)" — the dream round's too (:340-346) — waking the
    coordinator only for a turn it asked for, an error or a park (:345);
    auto-PR (`projectRestedPR`, project_pr.go:131) on a task that pushed
    nothing ended "nothing to push" (:271, :427) and nothing else
    followed; the dream's ingest that found no file said nothing
    (project_dream_ingest.go:130, :152). The coordinator's words for it:
    "its turn ended — its answer is ready (task_result); a message from
    you starts its next turn" (projects_coord_waits.go:50), and no tool
    ended a task.
  - **The machine now.** Stored, additively (`project_tasks.deliver`,
    `settle`, `settle_ms`, `settle_note`, `settle_by`, `blocked`; ALTERs,
    `addSettleColumns`): `deliver` pr | answer ("" a task from before: pr);
    `settle` "" | wait (the platform's part after the turn: refs check,
    pull request, dream round and its pages, the starter's message for
    task #1) | coord | you | person | done; `blocked` {on: task | pr |
    person, task?, pr?, why, by}. Phase `done` is now written: by
    `task_settle done` or a person's Done. Derived, after the unchanged
    rules above, for a task at rest in phase open: blocked on a person →
    Needs you `blocked-on`; on a task or PR → Working `blocked-on`
    (waitingFor task | pr); settle coord → Working **`to-settle`**
    (waitingFor coordinator); wait → Working; you / person / "" → Needs
    you (you counts as an ask; person and "" — an answer that is yours to
    read, or a task from before — don't). Transitions: a turn's end runs
    `settleCheck` after every turn-end hook (`settleLater`), and again when
    a refs, pr or wikiingest job ends (the worker's finish), when the
    starter's wiki step is over, and from the settle loop. It leaves alone
    what something decides (phase pr, a park, an error, queued work, a
    block, a settle already set); waits while the platform's part runs;
    else hands the rest to the creator's coordinator (settle coord, a
    `task.settle` update that wakes it: "to settle — ‹why› … yours, with
    task_settle (done, work, blocked or you) … Unsettled by 14:30 UTC it
    goes to alice's Needs you") or, with none, to its person (person). New
    work clears it (`settleNewWork`: any queued input but a dream round;
    a person's own message makes the next rest theirs and opens a done
    task). The coordinator's turn that was given the update and ended
    without settling, or 30 minutes (`settleBound`, the settle loop),
    hands it to the person with words saying the coordinator didn't
    decide. A task that settles (done, merged, closed, cancelled, deleted)
    or a followed PR that merges or closes unblocks what waited on it:
    "to settle again — what it was blocked on happened: #3 is done (…)".
    A dream turn's end writes no `task.state`; its one note says what it
    wrote (a built-in task's from its revisions, a coding agent's from its
    ingest) or that it wrote nothing and why; the task rests as before.
  - **One tool, `task_settle {task, state: done | work | blocked | you,
    note, text?, on?}`**, not four: it is one decision among outcomes of
    one kind, each with a line of why, the update names it once, the tool
    list grows by one (14), approval mode asks once. `work` is
    `task_message` by another name (kept so the update's four choices are
    one enum). A task's claim to be done or blocked is data (its answer,
    `task_result`); the coordinator's rule says so. No task-side "I am
    blocked" channel: none exists that xbind defines (a line in an answer
    isn't one), so the coordinator infers it.
  - **The bound is a loop, not a job.** A first cut queued a `settle`
    job waiting 30 minutes per task: it kept every project's worker from
    going quiet and sat in the status page's live jobs. The owner's loop
    (`settleLoop`, beside ciLoop) looks every 30 s; a person's partition
    asleep is looked at when it wakes (the update's wake keeps it awake
    until delivered). Its first look at takeover is the **migration**: a
    task from before resting with its answer and no PR is offered to its
    coordinator once (the owner's #1: settled after the upgrade).
  - **Small things from the trace.** The brief matches the deliverable
    ("This task delivers its answer, not a pull request … no pull request
    is opened"). A coding agent's brief and dream round say, while the
    wiki has no page, that its copy appears with the first ("nothing is
    missing"). The ingest refuses a malformed header or one naming another
    page (never page text, never a page by the file's name) and says which
    files were written beside the task's folder; a round with nothing says
    so. The task reminder appended to the newest message says it is
    appended after "the message or tool result above", and the system
    prompt's rule says a tool result ending with one isn't garbled.
    `dreamPrompt` stays pure: reading the wiki through the agent's handle
    inside the caller's transaction deadlocked the single connection.
  - **A race a loaded run found**: task #1's rest was decided before the
    starter's job had made the coordinator (the refs job won), so it went
    to the person. Its rest now waits for the starter's wiki step
    (`settlePending`), which looks again once its message went or failed.
  - **Board and app.** Web card: "to settle" and "on #5" chips of their
    own (no '·'), a done task's line, what a handed task needs, Done and
    Back to work; New task's "It delivers". App row: the badge, the
    subtitle's lead, the actions, the form's picker. A rest that is its
    person's unasked (`person`) says "yours", not "needs you · waiting for
    you". The conversation's top bar (`settleBar`, model/project-task.js):
    to settle, blocked on #N / PR / you, done with its line, handed to you
    with what it needs, yours — separate elements — and Done, Back to work
    or New task from it; the app's task menu is titled with the first.
  - **Asks everywhere (the same day's second round).** Handed to its person
    or blocked on them, a task was only on its project's strip, counts and
    board. Now it is a row of `GET /needs` too (`settleAskNeeds`, after
    `ciPassedNeeds`, the ACL's scope; reason `handed` | `blocked`, `by`
    coordinator | platform) — so the page's and the app's Needs you and
    the app's badge — and `GET /projects/{pid}/needs` gets it the same way
    (no second list). The push is the ask path's own, not a digest: the
    hand or block calls `needsMoment` after its commit; `needsPushes`
    reads the run again after the grace (nothing if it moved on), the same
    people as a question (owner and participant members a level still
    lets act), dedupe on reason, since and words, collapse `needs:<run>`
    (a new hand replaces the old on the device), kind = reason. Its title
    is the question's (`‹project› · ‹task›`); the coordinator's note is
    model-written, so the body quotes it as theirs ("Its coordinator handed
    it to you: “…”"); the platform's hand (the coordinator didn't decide)
    is the platform's own words. Taken back as a question is: not sent if
    settled within the grace, replaced by the conversation's next push,
    cleared by the app when its conversation opens — a tile has no
    withdraw. `person` stays no ask anywhere.
  - **A done task's workspace.** The cleanup rules as they were: no rule in
    time — a merged or closed task's workspace is cleaned at the merge or
    close as `policy.cleanup` says (a merged one's held up to 30 minutes by
    its end dream, `dreamCleanHold`), by Close with cleanup, by the owner's
    Cleanup, by deleting the conversation; a cancelled one keeps it. Done
    is now a close for that: `settleDoneTx` queues the same cleanup job
    when `cleanup.onClose`, held `doneCleanHold` (30 minutes: a Done made
    in haste — often the coordinator's — is undone by Back to work without
    losing anything; the same wait a merged task's cleanup may have). The
    job's guard is unchanged: work that isn't pushed refuses it (`ws`
    blocked, nothing removed). Back to work: a queued cleanup is dropped;
    a refused one is over (`ws` ready again); one under way is 409 busy;
    a workspace gone is 409 `cleaned` with `followUp` {title, text,
    deliver, size, repos} — what it delivered and its answer attached —
    which the page and the app put in New task (**New task from it**). A
    person's message to a task whose workspace is gone leaves it done (a
    conversation about it, as a merged task's).
  - **The template's API.md hit its cap.** 520,387 of 524,288 bytes: the
    embedded-file cap (assets_test.go), which is also /code/file's
    whole-file read (internal/broker, 512 KiB, past which it answers no
    content — tile_api_doc then said "API.md is empty"). A sweep of every
    documented route, tool, file, env var and JSON name against the code
    found nothing stale; five removals of history and repeats gave 395
    bytes. So §Projects (167 KB, self-contained) is `API-projects.md`
    beside it, unchanged; API.md keeps its opening paragraph and a section
    naming the parts and how each reader gets them. Readers: `bx api
    <component> API-<part>.md` (through /code/file: the tile's readers,
    the same people the Projects routes serve), `tile_api_doc {file}`
    (`API.md` or `API-<part>.md`, nothing else; too large is said, never
    "empty"), a tile agent's own files; the grants UI shows API.md's
    pointer. 100 code comments citing a Projects section now name the new
    file. `TestAPIDocHeadroom` fails within 16 KiB of the cap, saying how
    to split.
  - **Rejected:** a new board column for "to settle" (the page and the app
    lay out five; Working with a chip is truthful: the coordinator is at
    work on it); settling by default (Done or Needs you without anyone
    deciding); the old `blocked` state for the new flag (it means a
    refused cleanup on the page and the team board); a coordinator made
    for a person who never opened one (tokens they didn't ask for: such a
    task is theirs); keeping a done task's workspace for good (a big
    task's fork each, never cleaned unless someone calls a route no view
    offers); re-preparing a cleaned task's workspace on Back to work (its
    branch deleted, a big task's fork gone, its checkouts' rows removed: a
    new task in all but name, which the follow-up is, honestly); a
    days-long hold (no such rule exists for merged or closed tasks);
    xbind's GET /components/{path} answering the parts (xbind's surface,
    for a template's doc layout; /code/file already reads them).

- **D273 — An encrypted home outlives the service manager's stop signal;
  xbind's stop hangs up the terminals on it before it ends it; a home
  keeps every write that returned, and the docs say so (2026-11-30;
  plans/homes/encrypted-homes.md §7, Appendix B).** Started by
  `TestHoldStackDies/the_hold_is_killed` failing on CI on v0.3.88's tag
  ("the next hold: no "kept" in" an empty output) after the same commit
  passed on master.
  - **The failure was the test's.** Its two cases shared one volume, and
    the second case's probe found the first case's `~/up` at once and
    killed the hold while the sandbox was between the truncation of
    `> ~/kept.txt` and its write: the ciphertext file was 0 bytes (killed
    before the WRITE) or 18 (the header only: killed inside gocryptfs's
    WRITE), and the next hold read the empty file faithfully. The helper
    captures stdout and stderr, so the empty output was an empty file,
    not a missing one. Reproduced 9 in 300 runs pinned to two cores with
    six busy loops beside them (0 in 100 with two); instrumented, 8 in
    250, every one in the second case, `~/up` seen at the first probe,
    the sandbox's `echo` answered "I/O error"; forced every time with a
    pause between the truncation and the write. Fixed by a volume per
    case and `echo … && touch ~/up`. `TestHomeHostView`'s marker got the
    same `&&` (a failed write would have left its host-reads check
    vacuous).
  - **What a home keeps when its server dies — measured, now promised.**
    The volume is write-through: go-fuse's writeback cache is only
    switched on for the single-tenant mode under
    `XBIN_GOCRYPTFS_WRITEBACK`, and the hold starts gocryptfs with an
    empty environment and without that mode. A `write(2)` of 5 B and of
    1 MiB, the file left open and unsynced, is in the ciphertext when the
    hold or gocryptfs is SIGKILLed 2 ms later
    (`TestHoldStackKillKeepsWhatWasWritten`); it is in the host's page
    cache then, and on disk when the host writes it back or a program
    fsyncs (gocryptfs passes fsync to the ciphertext file). Not kept: a
    write under way, and a store to a `MAP_SHARED` mapping that was never
    `msync`'d (read back as 4096 zero bytes; with `msync`, kept). A
    `syncfs` before End's kill was built and dropped: on Linux 7.2,
    `syncfs` on the volume returns at once with gocryptfs SIGSTOPped and
    a mapped page dirty — it starts the page's WRITE and does not wait
    for it — and an orderly End lost the page about once in four, so it
    promised nothing a test could hold.
  - **What a stop lost, v0.3.86–v0.3.88.** systemd's stop
    (`KillMode=control-group`, the unit's default) sends SIGTERM to every
    process of the unit at once. The hold's init (pid 1 of its pid
    namespace, where a signal from outside is delivered only to a handler
    — and Go installs an exiting one) and gocryptfs (0002's handler) both
    exited on it, at the start of the stop; each terminal on the home was
    then ended as its home went (`watchEncHome`), and what a shell writes
    on its hangup (its history) or a program saves on SIGTERM failed with
    ENOTCONN. Without the signal, `Store.Close` still ended the holds
    before the terminals, which end at xbind's exit. A home that is not
    encrypted outlives xbind and got both.
  - **Built.** The hold's init ignores SIGTERM, SIGINT and SIGHUP
    (`sandbox.runHold`); gocryptfs under `-xbin-fuse-fd` ignores SIGINT
    and SIGTERM (`hack/gocryptfs-patches/0002`; the containerfs helper
    key changes, so CI and `make helpers` build it from source until
    `make helpers-publish`). A hold still ends by xbind's SIGKILL (End)
    or its socket's EOF (xbind gone). xbind's stop calls
    `term.Manager.HangUpEncryptedHomes` — SIGHUP to each terminal on an
    encrypted home, up to 5 s for them to go — before
    `homestore.Store.Close`. Agent sessions go with xbind as before:
    their teardown must not run at a stop (D271's `FlushAgents`).
    Tests: `TestHoldStackOutlivesAStopSignal` (SigIgn of the init and of
    gocryptfs; red on v0.3.88 for both) and
    `TestEncHomeLiveStopKeepsTheHangup` (SIGTERM to the stack's processes
    and the shell, then the stop; an EXIT trap's file and the shell's
    history are in the home at the next start; red with v0.3.88's
    gocryptfs, with the init's exiting handler, and with the old order).
    Bash on a hangup while reading a line exits as on end of input:
    it saves its history and runs an EXIT trap, not a HUP trap.
  - **Rejected:** `KillMode=mixed` in the unit (it reaches an install only
    with its next installer run, and it sends SIGKILL to every remaining
    process the moment xbind exits — reasoned, not measured: the
    terminals on unencrypted homes would race their hangup's history
    against it); a `syncfs` before the kill (above); fsync of every file
    in the volume at a stop (a request per file: minutes on a large
    home); unmounting the volume at an orderly end so that eviction waits
    for the mapped pages' WRITEs (only where no session holds a clone,
    and only on kernels whose FUSE writeback has no temporary pages —
    left open).
  - **Open:** a change to a shared mapping that was not `msync`'d is
    still lost when the home's server ends; a terminal not gone within
    5 s of its hangup ends with its home; tile data's decrypted views
    (`internal/resenc`: gocryptfs in its stock signal mode, which
    unmounts and exits on SIGTERM) still end at systemd's stop signal —
    noted from the code, not looked into here.

- **D274 — A service stop no longer takes a sandbox's FUSE servers away
  before xbind has stopped the sandbox; the unit stops xbind first
  (KillMode=mixed) (2026-11-30; plans/vault-data.md §gocryptfs).** The
  question D273 left open: at `systemctl stop`, does a tile backend lose
  what it saves into its encrypted resource, which it would keep in a plain
  directory? Measured with a transient systemd user unit carrying the
  installer's properties (`Delegate=yes`, the default KillMode), a backend
  that 300 ms after its SIGTERM (0 ms and 3 s too) appends a line to a file
  of its `filesystem` volume and fsyncs it, commits a row to its `sqlite`
  volume (WAL, synchronous=FULL) and closes the database, and does the
  same into a plain host directory bound into its sandbox (its socket's run
  dir: there is no unencrypted resource to compare with — every
  filesystem/sqlite resource is a gocryptfs volume, and with the vault off
  it is held; resources.md said otherwise and is corrected). Checked at the
  next boot through the backend: the line, the row, `PRAGMA
  integrity_check`.
  - **The volume: kept, as a rule.** `systemctl stop` 300 ms 20/20, 0 ms
    10/10, 3 s 2/2; SIGTERM by hand to every pid of the unit's cgroup,
    children first 10/10, parent first 10/10; xbind alone (orderly)
    10/10; the plain directory 10/10 wherever it was measured. Why: stock
    gocryptfs's SIGTERM handler runs `fusermount -u` on xbind's mount of
    the view — in xbind's mount namespace, where nothing holds it — and
    then waits for the FUSE connection to end, which it does only when
    the last mount of the volume goes: the backend sandbox's own bind of
    it, at the backend's exit. Seen: no view mounted in xbind's namespace
    20 ms into the stop, both gocryptfs alive until the backend exited 3 s
    later, their `logger` children dead at once.
  - **Lost when xbind has a file of the view open at the signal** — a
    backup reading it (xbind's own reads of a volume; a blob volume's
    requests). The unmount is
    refused, gocryptfs unmounts lazily and exits, the connection aborts:
    the line was lost 9 of 9 times with a file held open across the stop
    (the 10th run held nothing yet) — "transport endpoint is not
    connected" at the save — while the sqlite volume, not held, kept 10/10
    and the plain directory 10/10. Since v0.1.0.
  - **The backend's root: gone in every all-at-once stop.** fuse-overlayfs
    (every backend's and terminal's `/` where it is installed — every
    install) exits on SIGTERM; 60 ms into the stop it was gone, and the
    backend's read of a file of its root it had not read before and its
    write to `/var/tmp` failed with ENOTCONN 60 of 60 times (0 of 10 in
    the orderly stop). Paths through its cached dentries into the resource
    binds still worked, so the saves above did. A tile sandbox's agent
    ends its sandbox at once when its watched fuse-overlayfs dies
    (ExitRootGone): nothing flushed. Since v0.1.0.
  - **Built.** (1) The sandbox init starts fuse-overlayfs with SIGTERM
    ignored (`startStopProof`: libfuse replaces only a default handler, so
    it stays ignored in the server) and gives the runtime's handler back
    before it execs the entry — SIGINT and SIGHUP untouched (a shell keeps
    an ignored signal ignored; a terminal's hangup is a SIGHUP). The
    server dies with the sandbox's PID 1, as before. (2)
    `hack/gocryptfs-patches/0003`, `-xbin-stop-fd N`: SIGINT and SIGTERM
    ignored; fd N's end of file unmounts the view as the stock handler did
    and exits. resenc passes `-xbin-stop-fd 3` when `-hh` lists it, fd 3
    the read end of one pipe whose write end xbind holds for its whole life
    (close-on-exec, a package variable: no Manager's GC closes it), so
    xbind's death — a SIGKILL too — ends every view; xbind's own end is the
    unmount it already made (`Close`, after the backends). `endStale`
    skips its SIGTERM for a daemon whose SigIgn has it. A gocryptfs without
    the flag (a distribution's on PATH) mounts as before. (3)
    `term.Manager.HangUpTerminals`: every terminal hung up and waited for
    (5 s) before the homes close, not only those on encrypted homes
    (`HangUpEncryptedHomes` stays, for D273's test). (4) The unit
    (`deploy/xbin.service` and the installer's) gets `KillMode=mixed` and
    `TimeoutStopSec=90`; the installer's upgrade sends SIGTERM to xbind's
    main process first and waits for it (≤ 90 s) before `systemctl stop`,
    so the upgrade that brings this — still under the old unit — stops in
    order too.
  - **Measured after:** with a file held open across `systemctl stop`
    (old KillMode) 10/10 kept, the root read and write 10/10; without it
    10/10; `KillMode=mixed` 10/10 (plain directory 10/10, the stop 330 ms);
    xbind SIGKILLed under the old KillMode — systemd then SIGTERMs the rest
    — 5/5 kept, the stop done in 355 ms (the stop pipe's EOF; with an
    ignored SIGTERM alone it would have waited out TimeoutStopSec). Tests,
    each red with its fix taken out and green with it:
    `TestFuseRootOutlivesAStopSignal` (internal/sandbox; daemonized and
    watched; the server's SigIgn has SIGTERM, the entry's neither of the
    two it leaves alone; SIGTERM to the server, then the sandbox writes and
    reads `/`), `TestStartStopProof` (a shell started inside has SIGTERM
    ignored, one started after has it at its default: without the
    Notify that gives the runtime's handler back, ignored),
    `TestViewOutlivesTheStopSignal` (resenc: a file of the view held open
    in the test's namespace, SIGTERM to its gocryptfs, a sandbox's bind of
    the view takes a write 300 ms later; red: "failed"),
    `TestViewEndsWithItsStarter` (the pipe's close unmounts the view and
    ends gocryptfs), and in test/isolated `TestStopSignalToEveryProcess…`
    `KeepsATilesSave` (xbindtest's new `StopAll`: SIGTERM to xbind, its
    tree and the workspace's daemons at once; red without the stop fd:
    nothing saved; red without startStopProof: `root=false`),
    `…KeepsAnEncryptedHomesHangup` (D273 end to end) and
    `TestStopMixedKeepsATerminalsHangup` (xbindtest's `StopMixed`; an EXIT
    trap that takes 300 ms on a plaintext home: lost 2 of 2 without
    HangUpTerminals, kept 2 of 2 with it — with an instant trap the shell
    won the race 3 of 3).
  - **KillMode=mixed, evaluated.** For: every stop is xbind's own ordered
    one with everything it depends on still up — also what no flag can
    protect: QEMU ends the guest on SIGTERM, a VM's VMM is not its
    sandbox's PID 1. xbind's stop is bounded by its parts: backends 5 s
    (and 5 s for generations no state holds), tile sandboxes 15 s,
    terminals 5 s, up to 2 s per agent session's flush, the watch loop's
    batch —
    seconds as a rule, under a minute at worst: `TimeoutStopSec=90`
    (systemd's usual default, written down). Against: (a) it reaches an
    install only with its next installer run — every upgrade is one, and
    the flags above cover a unit that is never rewritten; (b) at xbind's
    exit what is left gets SIGKILL — after the ordered stop that is
    leftovers only, and terminals are hung up first now; agent sessions
    get SIGKILL there instead of the SIGTERM at the start (their
    conversations are history already, D271); (c) on an xbind crash,
    backends get SIGKILL, not SIGTERM, at once (a dead mount of a view is
    left for the next boot's RecoverStale). Taken: (a) and (b) are what we
    want once xbind has stopped everything in order; (c) is a crash.
  - **Rejected:** SIGTERM-ignoring gocryptfs without the stop pipe (an old
    unit would wait out TimeoutStopSec after a crash, and outside systemd
    a view would outlive xbind mounted); PDEATHSIG for the view's server
    (gocryptfs daemonizes: its parent is the launcher that exits at once;
    `-fg` as xbind's child is a different start for every view, and
    PDEATHSIG is the creating thread's death in Go); ignoring SIGHUP and
    SIGINT for fuse-overlayfs too (the entry would inherit them ignored:
    a shell would never hang up).
  - **Open:** the containerfs helper key changes again (CI and `make
    helpers` build gocryptfs from source until `make helpers-publish
    HELPERS=containerfs`); VM sandboxes at a stop under an old unit (the
    VMM gets SIGTERM directly) — not measured; a unit written by hand
    keeps the old KillMode until its operator adds the two lines
    (install.md says which).
- **D275 — The iPhone Duo code follows the SDK the app is built against;
  the scripts build with the newest release Xcode (2026-11-30; D200,
  native/AGENTS.md §4 "The Xcode" and Mac mini → "A new Xcode").** The
  owner: "can you update iOS sdk to .1 (.2 now?) so that Duo sidebar
  controls work properly?" The Duo code (D200: the bar items that prefer
  the vertical bar, the hinge's panes, the folded terminal) sat behind an
  opt-in `XBIN_SDK_27_1` that only the `duo` job and `XBIN_DUO=1` passed,
  and `release-build.sh` used the selected Xcode, 27.0: no TestFlight build
  had any of it, and on a Duo the bar showed whatever the system does with
  an app that says nothing.
  - **The gate is the SDK's own SwiftUI version:** `#if canImport(SwiftUI,
    _version: 8.0.85)` at each gated place (VerticalBar.swift, Panes.swift,
    Navigation.swift, TerminalTabletop.swift), `#available(iOS 27.1, *)`
    inside as before. SwiftUI's swiftinterface carries
    `-user-module-version` 8.0.84.1.104 in the iOS 27.0 SDK (Xcode 27.0,
    27A266a) and 8.0.85.27 in 27.1's (27A9269), and later SDKs only
    higher; the compiler reads it from whatever SDK the build uses. Checked
    on the Mac mini: under Xcode 27.0 the gated code is out and the app
    builds; under the 27.1 beta it is in (`axisBehavior` among the Debug
    build's symbols) — through xcodebuild's explicit module builds, the
    packages included. So the app target and the packages, every script,
    CI and a Build in Xcode's own window agree with no setting.
    Rejected: a build setting the scripts compute from `xcodebuild -version
    -sdk iphoneos SDKVersion` (it reaches a package only from an xcodebuild
    command line; Xcode's own Build would lose the Duo code), an xcconfig
    `SWIFT_ACTIVE_COMPILATION_CONDITIONS[sdk=iphoneos27.1*]` (the same reach,
    and every later SDK listed by name), `#if compiler(…)` (Xcode 27.0 and
    27.1 ship the same Swift, 6.4.0.34.1), requiring the 27.1 SDK (nothing
    would build until Xcode 27.2 is on the Mac mini, and the hosted
    runner's newest release is still 27.0). Watch-outs: `_version` is an
    underscored spelling (since Swift 5.8; unchanged through 6.4); a module
    without a version passes the gate with a warning — so a misread SDK
    fails loudly on 27.0 (the APIs are missing) rather than dropping the
    code on 27.1 — and the stubchecks build their stub SwiftUI with
    `-user-module-version` 8.0.84, or 8.0.85 for their 27.1 pass. A build
    proves it: `ci-build-app.sh` and `release-build.sh` fail when the SDK is
    27.1 or later and the built binary lacks `axisBehavior`
    (`ci_duo_linked`); release-build stops before the export, so such an
    archive never reaches App Store Connect.
  - **The Xcode:** every script (ci-lib.sh) builds with `XBIN_XCODE`, else
    the newest release Xcode under `/Applications` (newest iOS SDK, then
    version), whatever xcode-select names — so Xcode 27.2 unpacked beside
    27.0 is used from the next run on, by CI, `mac-remote.sh`,
    `release-build.sh`, with no edit; xcode-select stays the admin's, moved
    once the new Xcode has proven itself (`mac-setup.sh` now sets it only
    when it names no Xcode, and warns otherwise). A beta is known by its
    name only — the 27.1 beta has the release's `LicenseInfo.plist` type
    (GM), version keys and icon, so nothing inside tells — and is never the
    default; `release-build.sh` refuses one up front (`--allow-beta-xcode`
    for a build nobody uploads: App Store Connect refuses it anyway).
    `XBIN_DUO=1` and the `duo` job take the newest Xcode with the 27.1 SDK
    (`ci-pick-xcode.sh --sdk-min 27.1 --beta`): the default once it has it,
    until then the beta; a Duo simulator is made as a Duo whatever newer
    iPhones a runtime brings (`XBIN_SIM_TYPE`).
  - **On a Duo, screen by screen** (the iOS 27.1 simulator's Duo, closed —
    its outer display, which has the vertical bar; `XbinDuoBarTests`, with
    the 27.1 beta). Right already: Home (switcher, the agent's button, the
    search folded into a button at the bar's foot), a screen, a web tile and
    a native tile (switcher and Back, then ⋯ and the agent's button; the ⋯
    menus open from the bar), the terminal and an agent session without the
    keyboard, the switcher (its panel stops at the bar), Settings and Needs
    you (sheets with their own Done), the workspace agent's sheet (Close and
    the shield in the sheet's own vertical bar), an approval (its sheet and
    trusted bar stop at the bar). Fixed: (1) with the software keyboard up
    the vertical bar has room for three places (a terminal) or two (an agent
    session's composer): the system folded the panel's ⋯ *and the agent's
    button* into its overflow ⋯ — `preferVerticalBar(hold:)` now gives the
    agent's button the highest `visibilityPriority` (iOS 27.0 SDK) and the
    way back (Back, Home) a high one, so the switcher and the panel's own
    items fold first, then Back, never the agent's button; (2) a screen a native tile pushes onto the panel's
    stack (a collapsed split's detail, a nav's next screen, a window) had
    only the system's Back — no switcher, no agent's button: the renderer
    now applies the host's `XbinPushedChrome` to such screens, and the app
    gives them the switcher and the agent's button (on every iPhone, not
    only a Duo); (3) a screen's Edit and Done are glyphs on the vertical bar
    (Done's word filled its capsule; a larger text size would spill it, as
    Back's name did before D200's follow-up). Unverified: an open or
    book-posed Duo (no tool sets the pose — `xcrun simctl` of Xcode 27.1
    beta has no posture verb still; the panes, `ArrangementView` and the
    folded terminal stay built, not run) and a real device.
  - **Checked on every device before the merge** (2026-11-30: iPhone and
    iPad built with Xcode 27.0, iPhone, iPad and Duo built with Xcode 27.2,
    the iOS 27.0, 27.1 and 27.2 runtimes; `XbinDuoBarTests.test05`, every
    pushed screen on each). On a phone's top bar (2) took the title: Back,
    the switcher and the agent's button — with their counts — beside a
    screen's own ✎ and ⋯ left it no room, and the bar dropped it (the agent
    template's conversation and subagent lost their names and status; on
    master they show). So a pushed screen gets the agent's button everywhere
    (D233: always in view) and the switcher only where the bar has room —
    a Duo's vertical bar, a regular width; Back leads to the panel, which
    has it. A rev-1 `nav`'s next screen (NavView: its push takes the
    panel's bar too, a lone Back) gets the same, not in a sheet. The
    priorities act on every bar that runs out of room, not only a Duo's:
    on a phone a coding-agent session's bar (the switcher, Back, the
    session's model-and-mode button and its ⋯) had folded the agent's
    button into the system's overflow ⋯ (master: `XbinDuoBarTests.test03`
    red on an iPhone); now that ⋯ holds the session's two buttons and the
    agent's button stays (D233: always in view) — one tap more to the
    session's model, mode and End session (found reviewing, 2026-12-01).
    `pick-sim.sh` never picks or creates an iPhone Duo by its rule: Xcode
    27.2 brought the Duo a runtime of its own ("27.2", as the ordinary
    one) with an "iPhone Duo" in every user's set, and the rule took it for
    `build`/`run`/`snapshots` (as dev; CI's would too, once its user has one).
    And the agent's button's `.highest` priority is made once (a constant,
    not `ToolbarItemVisibilityPriority(higherThan: .high)` anew in each
    body) — harmless, and nothing a person sees depends on it: it was first
    blamed for a dead Allow on a Needs you row in the 27.2 build, which was
    the UI test's tap under the Needs you sheet's bar (below, *The iPhone's
    "Allow on a row did nothing"*).
  - **The suites green with Xcode 27.2, for the first TestFlight build made
    with it (2026-12-01; iPhone 18 Pro and iPad Pro 11" on the iOS 27.2
    runtime, the Duo on its own).** What was red, and why:
    - *An iPad's Needs you* (`XbinWorkspaceAgentRowsTests.test01`, red on
      the iPad built with 27.2, master too): not the SDK. The plan's row is
      the list's last, below the replacement, and the test went *up* to it;
      it found it only while the lazy list still held it, and whether it did
      depended on how far each drag flung the list (550 pt a drag on the
      iPad's sheet; one drag or three to the same row from run to run). Then
      `fuReveal` judged a row by the window, which holds an iPad sheet's
      rows outside the sheet's card: asking such a row whether it can be
      tapped fails the test. Both fixed in the test (down to the plan; the
      list's own frame). Allow on a row works on the iPad built with 27.2
      (the row gone at once). `XbinWorkspaceAgentSigninTests.test02` had the
      same window check (red on an iPad before, green after).
    - *A phone's agent list had no title* (`XbinAgentNativeTests.test01`,
      red since D233, master too): an app fault. Back with its word, the
      switcher, the screen's ✎ and ⋯, the tile's ⋯ and the agent's button
      left no room and the bar dropped "Agent". On a compact width the
      tile's ⋯ items (Reload, Open as web page, Sessions & tools, New
      session…) now go at the end of the tile's first screen's own ⋯, a
      section of their own, and the panel's bar leaves its ⋯ out
      (`XbinHostMenu` in XbinRenderer: only the root screen of the host's
      stack, only its first toolbar menu; a screen without one keeps the
      tile's ⋯). Rejected: the switcher off a phone's tile panels (every
      panel's first item), Back as a glyph alone (by the shots' widths,
      still too little room), `visibilityPriority(.low)` on the tile's ⋯
      (not tried: folded, it would be an overflow ⋯ of the same width).
    - *An iPad at the largest text size* (`StatesTests.test08`,
      `FollowupsTests.test06`): the grant sheet's form card left two or
      three lines between the trusted bar and the decision bar; the tests'
      drags started on the decision bar, or ran out of tries over a 4,000-
      character message. The grant sheets are a page there now
      (`GrantSheetSizing`, accessibility sizes only), and `wsScrollTo`
      drags inside the band, as `fuScrollTo` did.
    - *A closed Duo's forward swipe* (`ScreensTests.test01`): an app
      fault. The edge pans start only on the panel stack's area, and the
      right one at the screen's edge — on a Duo past the stack, over the
      vertical bar (the touch at x 464 of 466) — so forward never began.
      It may now begin to the right of the stack (`EdgePans.shouldBegin`)
      across a strip no wider than a vertical bar (100 pt; the Duo's is
      72); back is unchanged, and so is every device whose stack reaches the
      edge. First written for any strip, it let a swipe begun over an
      iPad's open agent column (D233: 40 % of the width beside the panels)
      move the panels behind it forward — found reviewing the branch,
      2026-12-01; `ScreensTests.test01b` holds it (red without the strip's
      limit).
    - *An iPad's terminal and wide page* (`E2ETests.test04`, `test06`,
      red on master too): tests. An iPad's software keyboard has a Tab key
      of its own, labelled as the key row's, and `app.buttons["Tab"]` took
      it; one XCUITest pinch on an iPad's large web view zooms 1.37×, a
      second 1.88× (the page has no cap there). And `test04`'s "no keyboard
      on screen" in a full run (green alone): `XbinDuoBarTests.test02` put
      the terminal's keyboard away with the iPad keyboard's own Hide key,
      which leaves the software keyboard minimized for the whole simulator
      — every later terminal and composer had the key row docked at the
      bottom, as with a hardware keyboard. It drags the terminal down now
      (D125), the app's own way.
    - *The iPhone's "Allow on a row did nothing"* (`RowsTests.test01`, 3
      of 3 on 2026-11-30 — a 27.2 build on an iOS 27.0 iPhone — and first
      put down to the priority made in each body, above): the test's tap,
      not the SDK and not the app. It came back on an iPhone built with
      Xcode 27.0, the priority made once, the simulator logging the tap at
      (283, 75): under the Needs you sheet's bar. Settled on 2026-12-01 by a
      probe (not kept in the suite) that placed a row's Allow by slow drags
      at each height of the sheet's top and tapped there, in 27.2 builds:
      on an iPhone 18 Pro the sheet's bar (y 62–131, the list's content
      blurred under it) takes every tap — nothing, or under Done the sheet
      closes — and from its edge down one tap on Allow allows; on an iPad
      the same at the card's bar (y 275–340); on a closed Duo the sheet's
      bar is its own vertical bar and minimizes, so all of a row the sheet
      shows takes the tap but its top 4 pt. XCUITest calls Allow hittable
      under the bar all the same (its hit test passes through the bar's
      empty places; the bar's frame it reports, y 78–184 on the iPhone, is
      not where taps stop either). Master's reveal stopped once Allow
      answered hittable — coming up from the plan, as it entered at the
      top, under the bar — and how far each drag flung the list decided
      whether it stopped there. With the priority made in each body again
      (a 27.2 build, the iOS 27.0 iPhone of the 3-of-3) test01 passed, one
      tap on an Allow in view allowed, and master's reveal, three times,
      left Allow mid-screen and allowed. So a person can't hit a dead
      Allow: what shows under the bar is the system's blur, as under any
      sheet's bar, and the part below it takes one tap. After another
      row's decision every row's buttons wait (D266: the order changed
      under the finger; 0.75–0.85 s from the tap there), then one tap
      decides (4 of 4 on an iPad and on a Duo). `fuReveal` now wants the
      row wholly below the sheet's bar (above a selection's bar at the
      foot), waits for a drag's fling to settle (`E2E.settled`) and takes a
      disarmed row in view as revealed (a disabled control has no
      activation point to ask), judged once: asked again after its loop, a
      row that had answered disarmed armed in that moment and answered not
      hittable (`RowsTests.test01` on the Duo's full run at d3cc29f8). The
      priority stays made once, harmless.
    - *Taps at an edge, in full runs only*: a plan's tick hittable with
      its middle on the decision bar's top edge (the tap hit the bar's
      padding; `wsScrollTo` now wants it wholly inside the sheet's band),
      and the review's "Show all" hittable under its floating bar, the
      swipes 40 pt short of the diff's end (a slow swipe more). And on a
      closed Duo `XCUIDevice`'s Home press left the app in front — no
      scene-phase change, so `OnboardingTests.test08`'s refresh never came
      (red on master too); `E2E.toBackground` opens Settings where Home
      did nothing. A run's first launch can have a tap taken by the
      notification permission's alert: XCUITest answers it and puts the tap
      at {-1, -1} (`ScreensTests.test01` first in a run on a Duo, "the
      screen's cards"); `E2E.openScreen` taps Home's row again while it is
      still in front.
    - *Signing in again after the device was removed* (`OnboardingTests.
      test08`, then `test09`, red in the iPad's full run of 2026-12-01;
      green in earlier ones): an app fault, on master too. Back in front
      the app's requests each got 401, and each that came after the device
      sign-in before it had failed asked for one of its own (the
      single-flight covers only a sign-in in progress): xbind's log has four
      refused challenges in a run that passed and five in 40 ms in this one.
      xbind counts each against the address's sign-in throttle (five
      failures: 30 s of 429, re-armed by every later failure), so the
      person's password, typed into "Sign in again" 7 s later, was refused
      as "too many attempts", and the next test's fresh sign-in after it.
      `WorkspaceAuth` now remembers a device the server said it doesn't
      know (404 on the challenge) and fails at once for it, with no request,
      until the record has another device id (`ClientAuthTests.
      aRemovedDeviceIsAskedOnce`: six requests, one challenge; red without
      it).
    - *Outdated tests*: the Mode row is one element to VoiceOver
      (`ApprovalRow` combines, D233) and carries the tag's identifier —
      `StatesTests.test05` read the row's label as the tag's (since D251,
      on every device). On a closed Duo: iOS 27 minimizes a sheet's bar
      as its list scrolls down (the system's own there), so Done comes back
      with a scroll the other way (`test07`); a sheet stops at the vertical
      bar (`test08`'s full width); a page kept aside starts where the panel
      ends, under the vertical bar (`ScreensTests.test01`); a panel kept
      aside keeps its Edit in the tree (`E2E.barItem`); dev's section opens
      under the fold (`SessionsTests.test02`); and the transcript came back
      from a review with the call's card at the window's top edge, where
      the tap was the status bar's scroll-to-top (`AgentReviewTests`).

- **D276 — The first-run flow: a username, Generate for the vault, a
  language model on a page of its own when the host brings none, the
  workspace agent as the last step, no skip (2026-12-01; the owner's
  request of that day; supersedes D237's form, its button pair, "Not now"
  and the dock opening by itself — D237's routes, its swap, its host
  preset and its states stand).** The owner: "Your name - change to
  username, prefill with admin, drop the 'your username is made from it',
  password - keep, vault - add generate button which adds a copy button.
  Connect a language model - let's add that to the onboarding flow when
  (only when) the service isn't started with env supplied LLM (hosted
  oferring will do that). 'not now' shouldn't be an option", and "Make
  sure using xbin as a website on mobile is somewhat reasonable at least
  through onbeoarding to app setup". `web/bx-first-run.js`,
  `web/first-run-words.js`, `workspace-template/shell/shell-first-run.js`,
  `bx-shell.js` (the card); docs/auth.md §Owner login mechanics,
  protocol/users.md §First run, llm.md, install.md, workspace-agent.md,
  compat.md; hack/first-run.test.mjs; harness pass firstrun (six states).
  - **Page 1, "Welcome to your workspace".** One field "Username",
    `admin` to start, selected (typing replaces it). It is the sign-in id;
    `POST /users` gets no name, so the account is called by its id (the
    server's default). The rule shows only while the value breaks it, and
    the client refuses exactly what the server refuses of a new account:
    the pattern, `owner` and — new here — `root` (`NewIDRefusal`). The
    label "A password" became "Password", beside "Username". The vault's
    two fields stay, with **Generate**: five groups of four letters from
    `a–z 2–9` without `i l o` (31, so 20 letters hold 20·log₂31 ≈ 99.1
    bits — the brief's "100 bits" needs a 32-letter alphabet, which this
    one can't be without a letter that reads two ways; uniform by
    dropping bytes ≥ 248), from `crypto.getRandomValues`, shown in clear
    text with **Copy** beside it (the Clipboard API; where it is refused,
    or the page isn't a secure context — a LAN address over http —
    `execCommand('copy')` on the selected field, and failing that the text
    stays selected and a line says to copy it from there). A line after
    Generate says to keep it and that it is typed after each restart; the
    "cannot be recovered" warning stays; editing by hand stays allowed;
    the vault's form stays marked not-a-sign-in. One button, "Create my
    account". The agent box and its two buttons are gone: page 1 says
    something of the agent only where the host or an admin decided it
    (host-on — now "…it is in the top bar once you are in", since nothing
    opens —, host-off, set). The token line and the "left" lines name the
    admin console's real places (user management → sign-in; vault).
  - **Page 2, "Connect a language model".** After page 1's steps (the
    account, the swap, the vault — the key is sealed under the vault, so
    the order matters), only when `GET /llm` says nothing is configured
    and `GET /llm/config` doesn't show the host holding the connector
    (`lockAll`, `*`, or `enabled` locked off): an `XBIN_LLM_CONFIG` file
    with an upstream — what the hosted offering will use, the owner's "env
    supplied LLM" — means it never shows (no new variable). Presets only
    for providers the connector is documented and tested with: **OpenAI**
    (docs/llm.md's example upstream) and **OpenRouter** (its cost and
    reasoning reports are read; the SDK's URL tests), then **Other** (a
    base URL, `https://api.example.com/v1` as the example, no key needed
    for a local server). The upstream is named after the preset, or the
    address's host (`api.deepseek.com` → `deepseek`, loopback/IP →
    `local`). **Connect**: `PUT /llm/upstreams/{name} {baseURL, key}`,
    then `GET /llm/v1/models` (its `upstream_errors` for this one); a
    refused key (401/403), an address that answers nothing, a non-list or
    an empty list is said in place — under the key or the address — and
    the upstream is taken out again (`DELETE`), so `configured` never
    reports a provider that failed and the nudges stay true. Then the
    default model, preselected (the preset's first listed choice, else
    the newest one chats with — no embeddings, speech, images or dated
    snapshots — else the list's first), and **Continue**: `POST
    …/test {model}` (one token: a router whose model list is open to all
    refuses a wrong key only here — back to the key, said there) and `PUT
    /llm/config {defaults: {model}}`. No skip. Vault modes: unsealed (the
    host's or page 1's) — nothing asked; unconfigured (page 1's setup
    failed) — page 2 asks the passphrase again first, the one typed or
    generated still in the fields, the failure said; sealed (a restart
    before page 2 was done) — one field to unlock it first; plaintext
    (`--insecure-vault`) — the key is stored in the clear (0600, as every
    secret there) and the key's line says so. No new server surface.
  - **Owed, in the browser only.** From the swap on, `localStorage
    xbin-first-run-model = <id>` until a default model is set: the
    shell's hook mounts the sheet for that account (whoami kind user, the
    same id, not read-only), which reads what is set — a default model in
    force or the setting not this account's ends it; a provider in with no
    default resumes at the model's choice. localStorage, not
    sessionStorage: a closed tab is still owed. It is no gate of xbind's:
    an existing workspace never has the mark, and without it today's
    nudges (the setup steps, the admin alert) are what remain.
  - **Last: the agent, then the workspace.** `PUT /delegate/workspace`
    as D237 decided it (never switched: on, for me; on with nobody: me;
    the host's file: as it says; an admin's: left), read again as the
    account at the end. Then `location.replace('/')` — the dock no longer
    opens: the welcome tile leads and shows where the agent is (its
    rewrite, with a tile→shell `xbin:open-agent`, is a change of its
    own). The sheet always writes `xbin-first-run = done`, so a D237
    hook opens nothing either.
  - **"Not now" and the card.** No skip. A browser that carries the old
    `xbin-first-run-skipped` gets the sheet again (today's hook ignores
    it; the sheet removes it); a D237 hook still reads it — fine, it keeps
    that shell's old path. The shell's "Secure this workspace" card is
    gone: besides "Not now" it showed only to `--no-auth` with no
    accounts (where its advice — make an account, turn token sign-in off
    — was wrong), a root shell framed by another page, and a shell newer
    than its xbind; install.md taught that manual path and now teaches
    the sheet.
  - **Phones.** At ≤ 520 px the sheet is the whole visible area — sized
    to the visual viewport, so a keyboard shrinks it rather than covering
    it — with the page's button row pinned at its bottom; fields, pickers
    and buttons are 16 px (iOS zooms into a smaller field) and 44 px tall
    there and on coarse pointers; the passphrase gets the whole width,
    Copy and Generate under it. Its CSS moved under `:root` so the
    page's `.bx input`/`.bx button` (0,1,1) can't undo it. And on to the
    app: on a phone the add-a-device panel's QR code can't be scanned by
    the phone showing it, and its `xbin://enroll` link was a read-only
    field — on a coarse pointer the panel (`/vendor/bx-pair.js`, the
    shell's `bx-devices.js` for a classic code) now shows **Open the xbin
    app on this phone**, a link the app handles (its `xbin` scheme), one
    tap from the workspace to the app signed in.
  - **Compatibility.** Same element, no attributes, the same events
    (`bx-first-run-made {user, agent, left}`); a D237 hook mounts it in
    the bootstrap state and gets both pages, only a reload during page 2
    isn't brought back (harness state E: v0.3.89's shell and root page on
    this xbind). The new hook keeps listening for an old sheet's
    `bx-first-run-skip` (a downgrade).
  - **Rejected:** a server-side "model owed" state (a gate an existing
    workspace could trip on); keeping the failed upstream for the next try
    (`configured` would lie to the nudges); testing the key at Connect
    with the preselected model before the person chose (a provider whose
    preselected model their key can't reach would fail a good key); a
    copy-only display instead of filling the fields (the owner: the
    fields, and a Copy beside); more presets (DeepSeek, Gemini…: named in
    the effort table, but not tested end to end through this flow — Other
    takes them).
  - **Open:** the iOS app's own first run (still D237's "not built");
    `/xbin/llm` keeps its own form (no presets there).

- **D277 — A new workspace's first screen: Tiled, the welcome tile alone,
  declared by the root page (2026-12-01; the owner: "First screen - right
  now we show 4 tiles in grid mode. Let's - start in tiled mode, welcome
  tile only").** `workspace-template/root/index.html` seeds `apps/welcome`
  alone and says `<bx-shell seed-mode="tiled">`; `_ensureScreen`
  (bx-shell.js) gives the seeded Home that mode (through `layoutFields`,
  so only a mode modes.js knows; the seeds keep their two-per-row places,
  so switching the screen to Canvas shows them on the grid). The
  attribute, not the shell, says it: the shell and the root page are
  separate scaffold units of possibly different ages, and a root page
  without it — every one before — must seed exactly as before (Canvas,
  two per row). A workspace default screen (D37) still wins, with its own
  mode. The Tile Manager, API docs and admin console stay in the sidebar
  and in Open tile. On a phone a Tiled screen is one tile with its
  switcher strip — which showed the first tile whenever a window that is
  no tile came to the front: a tile's own terminal window (`pop:N` in
  zorder's terms), so the `>_` button or a link to a session (the agent's
  "Sign in…", "Open") on any other tile hid the very window it opened.
  Found by agentSigninWait at 430 px once the first screen was Tiled;
  `tiling.js phoneTile` keeps the tile shown last until a tile comes to the
  front (hack/tiling.test.mjs; the tiled pass opens a tile's window on a
  phone). Rejected: seeding a workspace default screen at `xbind
  init` (server state written for every workspace, which an admin would
  meet as "workspace default" in the share menu); hard-coding Tiled in
  the shell (an old root page's four seeds would be squeezed into one
  Tiled screen). The harness's seeded workspace keeps the old Home for its
  passes through a workspace default screen of the same four tiles
  (seed.sh), and the journeys open the Tile Manager from the sidebar (one
  counted click); firstrun.js asserts the new screen on fresh `xbind
  init`s, and the old root page's in state E.

- **D278 — The welcome tile teaches with the workspace's one animation: a
  tour that plays once and stops, stepped and replayed by the person, and
  pictures that move only under the pointer; a tile may ask the shell to
  open the person's workspace agent, `xbin:open-agent` (2026-12-01;
  docs/design.md §The rules, docs/protocol.md §Tile ↔ shell messaging,
  workspace-template/apps/welcome/).** The owner (2026-12-01): a new
  workspace starts Tiled with the welcome tile alone (another branch), and
  the tile's main page becomes "a nice slideshow/animation of how to use
  the workspace, hinting the user at main controls", the area boxes each
  with "a small mini animation (more abstract) … only animating on-hover",
  and the phone's web reasonable through onboarding.
  - **The licence, and its limits.** design.md rule 8 (no illustrations)
    and rule 10 (motion confirms a change and stops; nothing loops) forbid
    this in a tile. They are amended for the welcome tile alone, and say
    no other tile takes it as licence. The tour plays once, by itself,
    when 55 % of its stage is in view; it holds when that falls under 25 %
    or the tab is hidden (a frame on another screen reports no
    intersection) and goes on when back. The hold is its own state, apart
    from the person's Pause: the button keeps saying Pause while it holds,
    and a Pause pressed then pauses it (sharing the state flipped the
    button to Play out of sight, and the next press resumed a tour nobody
    could see). It never loops. Play / Pause / Replay, twelve step markers
    (`aria-current="step"`, "Step 2: Ask for an outcome"; on a phone two
    rows of six beside the glyph, each at least 24 px), the arrow keys,
    Home and End. Every scene ends on a still that shows the control it
    teaches (a plan's review, not its aftermath; the tab's Layout lines
    and Open tile ▸, not only the result), so the markers are a slideshow;
    under reduced motion that slideshow is all there is — no autoplay, no
    Play, Next step, nothing moving. The pictures on the notes are still
    glyphs; they play once on hover or keyboard focus, and once as a note
    opens (a tap, on touch); never under reduced motion. No field colour:
    the old "start here" note's cobalt broke rule 9 and is now a plate
    with its caps bar; no gradient, glow or blur. A sandboxed tile has no
    storage, so "once" is per load, and only while the stage is in view.
  - **Abstract, but true to the controls.** The stage is blocks and lines
    in the tokens (intro-stage.js), with real glyphs (`bx-icons.js`) and
    the real words of what it teaches; what it doesn't teach is a block.
    Every drawn label is the shell's or xbin's own and in its order: the
    tile menu (menus.js; with the agent active, "Ask my agent about this
    tile" after "Open full page", shell-agent.js), the screen tab's menu
    (shell-tabs.js, modes.js), the background's and Open tile ▸ (menus.js),
    the dock and the agent's page ("Workspace agent", "Waiting for you"
    and its count, the chip's count, "Ask for an outcome…", ws/words.js),
    a plan's review (bx-agent-changes.js: "xbin" "plan", "Your agent
    proposes 2 changes", each line's tick, xbind's sentence and kind tag,
    Before / After, "Needs line 1 — checked again once that exists",
    Mode, Coding agent, What it will be told, "2 of 2 ticked", Reject all,
    Ask for changes…, Apply 2 changes…; then "All 2 changes applied",
    applied, and "Applied. This closes by itself — …";
    agent-plan-words.js, agent-chrome-words.js, agent-decide-words.js),
    xbind's sentences ("Create the tile apps/new-users from the template
    Starter (starter) — yours", "Start a tile agent in apps/new-users —
    Claude Code, in its mode "auto", which acts without asking", "Bind
    apps/wbr-bot's crm to apps/new-users"; plan.go, planstart.go,
    changeset.go), and the cards ("Waiting for your approval ↑ open it",
    "2 of 2 changes applied" with each line and its outcome, Open;
    "starting" → "working 0:42" → "finished", Open). On a small stage a
    long menu drops lines, and a review drops parts of its lines level by
    level until both its views fit (the agent's quoted reasons first, the
    binding lines' Before / After last) — never reordering them. The
    harness pass `welcome` checks the drawn menus against `tileMenuItems`,
    `canvasMenuItems`, `MODE_INFO` and the literals, and the review and
    the cards word for word against the chrome's own functions run on the
    same plan and against xbind's format strings: a renamed control fails
    it. The invented pages are the example tiles' own (what a tile agent
    might build): a few words — "New users", Dashboard and Configure, "Per
    week, by owner", the owners' names, "Not connected. Add the CRM in
    Configure.", CRM address, API key, Connect, Connected, Total, "Updated
    just now"; "Weekly review", "Mondays 09:00", the slots crm and slack,
    "not bound" / "bound", Send now, "Sent to #weekly-review", "Next run
    Monday 09:00" — and blocks and lines otherwise.
  - **The scenes, and where they depart from the brief** (as reworked
    after the owner's reviews of 2026-12-05, below). (1) an empty screen —
    top bar, sidebar (slack-bridge already the person's own, under
    *mine*), dotted background, no tile, nothing named — then the pointer
    fades in and the chip opens the dock (Ctrl+J / ⌘J); (2) an outcome
    typed into "Ask for an outcome…": a tile that connects to the CRM and
    charts weekly new users per owner; (3) one plan, your review: the
    agent says it proposes one plan, its card's marker "Waiting for your
    approval ↑ open it" (the chip and the dock's header count 1) opens
    xbin's review over everything, its two lines ticked — create
    apps/new-users from Starter, start its tile agent with the brief —
    Apply, the results in place, and it closes itself after 1.8 s; the
    card lists both lines applied, and the new tile opens on the Tiled
    screen by itself, alone, as its row appears under *mine* (a phone:
    in front, under the agent's page); (4) the tile takes shape: its tile agent's card says
    what it is doing ("Laying out the page", then "Needs the CRM's address
    and API key: the tile's Configure tab") while the page builds itself
    in the order its code would — the heading, its Dashboard and Configure
    tabs, three stat cards still "—", the chart's frame (gridlines,
    baseline, six week ticks), the legend, the owners' table and rows, and
    "Not connected. Add the CRM in Configure." where the bars would be:
    all layout, no data; (5) connect it: half-way, the person opens the
    tile's own Configure tab, types the CRM's address and the key (dots
    only, never characters), Connect, "Connected"; back on Dashboard the
    bars grow from the baseline, the values replace "—", the meters fill
    — 23 of the page's 25 parts are in place; (6) only now **Open** on the
    card shows the tile agent's session in the tile's window, its steps
    arriving while the last parts land (the table's total, "Updated just
    now") and the card turns finished; its ✕ closes it; (7) ask for the
    next one: wbr-bot, a weekly business review PDF to Slack every Monday
    from new-users' numbers through slack-bridge — typed faster, the
    viewer knows the flow — and a plan of four lines, all ticked: create
    apps/wbr-bot, start its tile agent, and bind its crm slot to
    apps/new-users and its slack slot to apps/slack-bridge ahead of the
    slots, lines that wait; Apply 4 changes…, "All 2 changes applied" and
    the two that wait, closed by itself; wbr-bot opens beside new-users
    by Tiled's rule (shell/tiling.js `insert`: the focused tile's space
    split along its longer side, the new tile second — with the dock open
    the pane is taller than wide at every stage width, so it lands
    under); (8) tiles use each other: wbr-bot's page pops in, its slot
    rows "not bound"; its tile agent says it declared the slots, and xbin
    applies the two waiting bindings by itself, one after the other — the
    rows turn bound with the provider beside, the plan's card turns those
    lines from waiting to applied (the dock stays open for it); (9) on a
    schedule: the chip closes the dock, Send now — a pulse travels from
    new-users' chart into the crm row (pulled), the PDF fills in, a pulse
    leaves the slack row for slack-bridge's row in the sidebar, which
    lights (pushed: that tile isn't open), then "Sent to #weekly-review"
    and "Next run Monday 09:00" (the tile's own cron job; no approval);
    (10) right-click (or ⋯) a tile: its menu; (11) the layout from the
    **screen tab's** menu, not the background's: on a Tiled screen the
    background is the 8 px gutter between tiles, and the tab is how a
    person reaches Layout there; (12) on the Canvas that left (two cards),
    the background's menu, Open tile ▸ (by name: …, slack-bridge,
    wbr-bot "open", welcome), a tile opened where the background was
    clicked. End frame: the workspace at rest, Replay, and "Open my
    workspace agent" with the other ways in beside it. About 85 s on a
    desk and on a phone.
  - **The second example, and the approval flow as a workspace has it
    (the owner, 2026-12-05).** "Add an example where a second tile is
    built, wbr-bot … binds to crm and to a preexisting slack-bridge tile.
    Make sure the approval flow is accurate like in real workspace (ie
    ideally workspace agent handles binding, user approves)"; then "design
    with the least manual user interaction principle". So: work that
    creates or binds is ONE plan (ws_prompt.go, `plan_propose`): the old
    tour's single "Create the tile" sheet and the brief card's "Review
    and start…" were the chain of single approvals the agent is told not
    to use, and are gone with their code. The review is xbin's dialog over
    the workspace, never inside the dock (a phone's is the whole screen);
    lines without a warning or an admin's rights start ticked (`planTicks`)
    — bindings between a person's own tiles are such lines — and the
    person presses only Apply. A plan's binding of a slot its new tile has
    not declared yet is a line that waits, applied by xbin once the tile
    declares the slot (built on another branch, the slot-wait one); a tile a plan
    creates opens on the screen by itself after Apply, and a binding line
    carries a quiet Change… (the product's provider pick) — both being
    built. The words of the waiting lines and Change… sit in one marked
    block of intro-stage.js (`WAITING`) and their check is a named SKIP
    until those changes are merged here. A pulse is drawn on a layer of
    its own over the stage (transform and opacity only) and moves nothing
    else; a row lights by an overlay's opacity under its words. Two tiles
    on one screen: each page hides parts when its tile is small — the
    first keeps its heading and chart, the second its schedule, slots and
    Send now, and its PDF where it has room (container queries on the
    tile's body).
  - **The owner's review (2026-12-05), and the motion rules it set.** The
    first version opened on a drawing of the welcome tile itself with
    callouts outlining the parts of the screen ("a bit jank at the
    start", and the tile nested in itself), opened the new tile's session
    as soon as it started, had the new tile share the screen with the
    welcome tile, and built only a bar chart — which isn't how code grows
    a page. Now the welcome tile is never drawn on the stage (its name
    stays in the sidebar), the tile agent is shown only once nine tenths
    of the page is in place, and the page grows part by part, with the
    step that connects it in the middle. The rules, checked from inside
    the page every animation frame by the harness pass: nothing the tour
    does moves or resizes anything outside what animates — the stage, the
    caption block (as tall as the tallest caption at that width), the
    step markers and the buttons (Play / Pause / Replay as wide as the
    longest word; Next step hidden, not removed) keep their boxes from the
    first frame to the end frame, played or stepped; inside the new tile
    every part has its final box from the start and pops in place
    (opacity and a scale from .92, 200 ms, ease-out, staggered; bars grow
    with `scaleY` from the baseline), and the Configure pane takes the
    dashboard's box; only `transform` and `opacity` animate, no bounce, no
    blur. The tour shows once the theme's faces are loaded and starts only
    after that first frame is painted; the pointer fades in and never
    jumps while shown. A small card's drawing drops the legend and the
    owners' table and stacks the Configure fields; the phone closes the
    agent's page to show the tile (in front once the plan made it), and
    opens the agent's page again to press Open. Where the key is kept is left unsaid:
    docs/sdk.md has a tile's settings page post a key to its own backend,
    which keeps it in the tile's vault, but the tour's tile is anyone's
    to build.
  - **A phone's own drawing.** On a phone — a touch screen no wider than
    820 px (the shell is then its phone layout), or a tile under 520 px on a
    touch or phone-width screen (the app's page) — the stage draws the
    shell's phone layout — the tab row,
    one tile at a time and its switcher, the dock as the page, menus as
    bottom sheets, the sidebar as a drawer, a touch marker for the pointer
    — and the captions say tap, press and hold, ⋯. Scenes 11 and 12 there
    teach the sidebar drawer (another tile opened) and then the tile
    switcher instead, which needs the tiles: the tab's Layout menu has
    no long-press on iOS, and a phone shows one tile at a time whatever
    the layout. A narrow tile on a desktop (a Canvas card of
    576 × 384) keeps the desktop's drawing, its sidebar folded to its rail,
    because the controls it teaches are the desktop's; choosing by the
    tile's width alone drew a phone in a desktop's card, with phone words,
    too tall to start. A desktop drawing scaled down was rejected: its
    12 px labels would be 5 px.
  - **`xbin:open-agent`.** The smallest message: no payload; the shell
    does what the chip does (the dock, its set-up state for an admin
    before setup, nothing without a chip) and only opens — about nothing:
    the chip offers the tile in front as the next message's subject ("About
    welcome"), and from the welcome tile that would invite the agent to
    read "make a tile that charts the CRM" as a change to the welcome tile;
    a tile that asks for the dock is never made its subject. It carries no text — a tile must not put words in
    the person's mouth — and grants nothing. Gated: `<bx-frame>` passes it
    on (as `bx-open-agent`) only while the page holds a click's or key's
    activation (`navigator.userActivation`, which reaches the embedder) and
    the frame has the focus, at most once a second — so a page can't open
    the dock by itself, after the person moved elsewhere, or in a loop; a
    tile can still open it on any click in itself, which is the person's
    act in that tile. No answer: "opened" would tell any tile whether its
    viewer has an agent, and "understood" helps only a new welcome tile
    under an old shell, which the words beside the button cover (the chip,
    Ctrl+J; the app's own button). Outside a frame (the app, a bare tab)
    the button isn't offered at all.
  - **The phone's dock, fixed on the way.** On a narrow screen the dock
    was `position: absolute; inset: 0` against the page: it covered the
    top bar, and the full dock has no ×, so the chip that closes it was
    hidden — the welcome tile's button would have stranded a phone.
    `.body.mobile` is now its containing block: the dock fills the space
    under the top bar and the screen tabs, and the agent's button closes
    it (shell-css.js, one rule).
  - **Rejected:** a video or GIF (an asset that isn't theme-aware, can't be
    stepped, has no reduced-motion form and dates with every chrome
    change); one SVG scaled to the tile (unreadable at 360 px); copying the
    shell's own elements into the stage (a pixel copy dates, and the
    shell's elements are chrome, not a tile's to run); a tile-side helper
    `xbin.openAgent()` (one message, one page using it: not yet).
  - **Open:** in the xbin app the tour shows the browser's controls (the
    app has its own; the page says the tour shows the workspace in a
    browser only by the end frame's words); the Tiled first screen and its
    seed are the other branch's.

- **D279 — A plan binds a slot its tile is still to declare: one review for
  a tile that uses other tiles; a binding its person can apply themselves
  waits, an admin's own included (2026-12-05; the owner: "let's allow plans
  to pre-approve actions like future binding, such that the user only needs
  to review one plan, and additional binding approval is only needed when
  the agent wants to do something not preapproved", and then: "Review
  should default have bindings preselected, such that user only needs to
  click accept … generally design with the 'least manual user interaction'
  principle").** internal/broker plan_slotwait.go (previewSlotWait,
  slotWaitStateIn), plan.go (waitsOn, the provide wait's admin rule,
  mayApplyAdmin), netfn.go; internal/delegation (PlanWait.On, Awaited);
  internal/server planwait.go, changeset.go, plan.go; web/agent-result-words.js
  (waitWhat), agent-plan-words.js (planTicks, waitingWords) and their Swift
  ports; the agent template's backend ws_tools_plan.go, ws_plan_slots.go,
  ws_prompt.go; sdk ChangeSetWait.
  - **The rule.** D243's provide wait had a mirror xbind refused: "make a
    bot that reads tile A and posts through tile B" bound the bot's slots
    before its coding agent had declared them, which was blocked ("does not
    request an interface slot"), so the person reviewed a second plan once
    the bot existed. A `binding.set {component, slot, provider}` is now a
    **slot wait** (`wait.on: "slot"`) when: one provider, no route, not a
    remove; `component` is a tile an earlier line creates or one that
    exists, and an earlier line starts a tile agent in it; its manifest
    (the template's for a planned tile) declares no interface slot and no
    `exposes` entry of that name; the provider is a tile (existing or
    planned) with exactly one http provide, not by instance; and its person
    can apply it themselves (below). It is pinned (`pin`, the wait hashed)
    to the provider's one http provide as described — `service` (maybe
    "") and `role` (defaulted as `provideRole`) — and ready when the tile
    declares an http slot of that name, of no service or the pinned one
    (`multi` is fine). Held, with xbind's words, for an `exposes` entry of
    that name, a slot of another kind, another service, or a provider whose
    http provides changed (count, service, role, instances); pending while
    the name is absent; gone with either tile, or either made again. Every
    other rule of a waiting line holds unchanged: the stop and pause rules,
    the tiles' identities and owners, `Was`, the agent refusals, warnings
    the person did not see, at most once, 24 hours, cancel and lapse, the
    bind re-read under the registry's lock (`WithBindWait`), the role
    recorded in `bindingCaps`, an early declaration judged at once.
  - **Why exactly one http provide.** The slot is not declared, so nothing
    says which of a provider's services it wants: with one there is nothing
    to choose and nothing to pin but that one; with several the person
    would approve a guess. "Propose it again, in a plan of its own, once
    apps/bot declares crm" — a binding of a declared slot is judged as
    ever. Kinds other than http (net, stream) are not bound ahead: they
    route traffic or open ports, and the plan kinds already bind only http
    slots.
  - **Why the role is pinned and capped.** What the person reads is "can
    call apps/crm as reader" — the role the provider grants now. A provider
    that widens its role before Apply makes the line stale; one that widens
    it after the bind gets no more through this binding (`cappedRole`,
    D243's mechanism): the approval was for that role, not for whatever
    the provider declares later.
  - **Who it waits for (amended the same day, for both kinds).** D243 let
    only a personal binding wait: an admin's approval, given with a recent
    sign-in, was to apply now or not at all. But a tile an admin makes by
    hand is the workspace's (resolveCreateOwner), so for the usual solo
    admin a binding from their agent-made tile to such a tile is an admin's
    line, and could never be approved ahead — the second review again. A
    line now waits when its person can apply it themselves: personal, or
    an admin's line of a workspace admin or an org admin (`mayApplyAdmin`,
    the test that already decides "not approvable by you"; an org admin's
    allowance is the handler's to judge when it binds). It is `admin` and
    waiting, approved with the plan's step-up at Apply like any admin line,
    and says "it is applied as you, with an admin's rights, only if you
    still have them then". The approval is safe to give ahead because it is
    pinned to one exact binding — nothing but that binding can come of it
    — and the approver's rights are read again when it applies: someone no
    longer an admin gets nothing bound ("you no longer have the rights this
    line was approved with"). A line approved as personal that comes to
    need an admin's rights still ends (no sign-in vouched for those). Never
    a wait: the LLM connector or a named set (a workspace admin's, spending
    quota or reaching the network — bound on a slot that is there), a
    person who would need someone else ("…only a binding you can apply
    yourself may wait for a tile to be built. Propose it again, in a plan
    of its own, once …"; never offered to Ask an admin), and any line of a
    request to the admins, which applies now or not at all.
  - **Why a two-ended wait doesn't wait.** A slot not declared bound to a
    tile that provides nothing yet would pin nothing on either side: the
    approval would be for whatever two coding agents write. A line waits
    for one tile; the other end must stand when it is described.
  - **The review starts with bindings ticked** (C). An admin's
    `binding.set` / `binding.remove` without a warning starts ticked on the
    person's own plan, as any line: it keeps its `admin` tag and "An admin
    change — applied as you", and Apply still asks the recent sign-in, which
    is the consent. A binding is what the plan is for and its line says all
    of it; every other admin kind (a grant, an org's share, a limit, a
    person's access, a builtin's update) and every warned line still start
    unticked — the least manual interaction where the line is plain, a tick
    of one's own where it isn't. (The owner, asked the same day whether an
    admin's binding lines should start ticked and be approved ahead:
    "binding lines start ticked".)
  - **The workspace agent.** Its tool and prompt say: a slot a tile's agent
    is still to add goes in the same plan after that `agent.start`; it waits
    and xbin applies it; a second plan only for what the tile turned out to
    need beyond that. For a tile it has built that must call another tile,
    an http interface slot bound in the same plan — the binding is the call
    grant; `grant.add` is for a target that provides no interface, an
    admin's line of a later plan (a grant names no tile the plan only
    creates). Filing a plan, the backend first asks xbind's dry run which
    lines are slot waits and appends, before xbin's standing lines (D270,
    still recognised at the brief's end), one paragraph of its own to the
    brief of the start in that tile: `Add to "interfaces" in this tile's
    xbin.json, exactly so and keeping what is there: "crm": {"kind":
    "http"} — these are the slots your person's plan binds. xbin binds each one they approved by itself
    once the manifest declares it exactly so; until a slot is bound, calls
    through it fail: show that on the page instead of crashing.` It names
    no provider and no service, so it stays true whatever the person ticks
    on the review (an http slot of no service is what every slot wait
    accepts); what each slot is for is the agent's own text. A dry run
    that blocks a line files nothing and answers as a dry run does (every
    filing is described first now, not only one with a slot wait: a plan
    with a dead line in front of the person was the 2026-11-17 run's
    complaint). The prompt sat 7 bytes under its 16 KiB budget: the new
    line ("A tile you build that calls other tiles gets an http slot bound
    to each, in the same plan (no grant.add).") cost the tool bullet's
    "a line that waits for the tile agent's provide" and the hook-up's
    example (the tool's own description and the waited update say both);
    plan_propose's description stays under its 1100 bytes with the rest of
    the rule in its `kind` parameter.
  - **Left out:** binding a slot ahead to several providers (`providers`,
    `multi`), or with a route; a slot of another kind; letting the person
    change a binding line's provider on the review, and opening the tiles a
    plan created after Apply (a follow-up); a slot wait on an admin's copy
    of a request; no new route, kind or body for `POST /bindings`.
- **D280 — The person's pick of a binding's provider on the review: a plan's
  binding of one provider tile can be changed before Apply, and the agent is
  told what was approved instead (2026-12-05; the owner: "Review should
  default have bindings preselected, such that user only needs to click
  accept. User should be able to untick/change proposed/preapproved
  bindings, such that the agent can see what other binding user approved
  when that happens, but generally design with the 'least manual user
  interaction' principle").** internal/server planpick.go (…/choices,
  …/describe, planPicks, pickPin), changeset.go (approve's picks, the
  rewritten item, the log rows), plan.go (planLines: a line described in
  its plan's own context; setFor), planwait.go; internal/broker
  plan_pick.go (PickSlot, PickProviders); internal/delegation
  (ChangeItem.Picked, Proposed; Call.Picked, Proposed); web/
  bx-agent-changes.js, agent-plan-words.js (PICK, pickable, pickedLine),
  agent-chrome-store.js, agent-chrome-words.js (did); the agent template's
  ws_tools_plan.go and ws/words.js; sdk ChangeSetItem; the app's
  DelegationPlanWords.swift and AgentChangeSet.swift.
  - **The rule.** On the review of the person's own plan, a `binding.set`
    line that binds one provider tile to an http slot (declared, or a slot
    wait) carries a quiet `Change…` at the end of its After row: the tiles
    the slot could take instead, the proposed one marked. Picking one
    replaces the line with xbind's description of that binding ("Changed by
    you — your agent proposed apps/crm", with `Use the proposed one`) and
    re-arms Apply; the tick stays, except that a picked line with a warning
    is unticked (the standing rule) and one xbind blocks can't be ticked.
    The pick goes with Apply (`picks: {"<n>": {provider, pin}}`); the line
    is applied — or starts waiting — as picked, under every rule a line of
    its kind has, and the item is rewritten once (`args` as applied,
    `proposed` the agent's, `picked`). The agent's update says, for that
    line, what was applied and what it proposed, and to tell the tile agent
    what its slot is bound to now; the plan's card says "changed by your
    person".
  - **Why a pick and not "Ask for changes…".** D269's words go back to the
    agent, which files a new plan, which the person reviews again: two
    rounds for "bind it to the other CRM". A binding's provider is one
    choice among tiles xbind can list and describe itself; making it on the
    review is one click more than accepting, and the agent learns it as a
    fact of what was applied, not as a request to act on. Anything else —
    another slot, another tile created, another brief — stays words.
  - **Why the candidates are what the conversation could name.** A pick is
    the person's, but the plan is the conversation's: what it binds is
    reached by the consumer's code and by a tile agent the same plan
    starts, under that conversation. So a candidate passes the test every
    tile a line names passes (the person reads it, it is inside the
    conversation's scope, its orgs' agent rules let the agent in) — a pick
    is no way past the scope a person gave a conversation — and is not the
    consumer, and provides http the slot takes (its service; for a slot of
    none or one still to be declared, at least one http provide). While the
    conversation is over, nothing is offered (409): its scope can't be read.
    Each candidate is described as the line would be (admin, waits,
    blocked with xbind's words); existing tiles only, the proposed one
    first.
  - **Why the pin.** The review draws xbind's description of the picked
    binding; Apply must apply that and nothing else. `…/describe` answers a
    hash of everything the line shows; at Apply xbind describes it again
    and refuses the whole Apply (`409 {changed: [n]}`, nothing applied) if
    it differs, is blocked, isn't the person's to apply, or the tile is no
    longer a candidate — as every "what the review showed changed" refusal.
    After the rewrite the ordinary stale check holds the line to the same
    description up to the moment it applies.
  - **The person's own session only.** `…/choices` and `…/describe` are
    never the agent's, its conversation's or its page's (403): the agent
    never learns the candidates, only what was applied (`picked`,
    `proposed`), in the reduced view of an admin's line too. The two reads
    are limited as dry runs are (10 at once a set, one more every 6 s).
  - **Left out:** a picker in the app (it shows and applies a plan as
    proposed; a picked line reads "changed on the web", and the plan sheet
    says a binding can be changed there); picks on an admin's copy of a
    request (`from`: 400 — a request is applied as asked or not at all);
    changing a slot's name, a route, the LLM connector, a named set, several
    providers, `binding.remove`; a planned tile (one an earlier line
    creates) as a candidate other than the proposed one.
- **D281 — A tile a plan created opens on the person's screen as the review
  closes (2026-12-05; the owner's "generally design with the 'least manual
  user interaction' principle", for the review of D279/D280).** web/
  bx-agent-changes.js (the tiles an Apply made here: agent-plan-words.js
  createdTiles, carried on bx-agent-done), bx-agent-dock.js
  (bx-agent-created {tiles}; a "Create the tile" allowed on its sheet,
  watched until its request is used); workspace-template/shell/
  shell-agent.js (openCreated).
  - **The rule.** When the person applies, in the workspace's shell, a plan
    (or allows a single "Create the tile") and it creates tiles, the shell
    opens each on the screen in view, as a click on its sidebar row would —
    Tiled places it beside the tile in focus (tiling.js), on a phone it is
    the tile in front — once the review has closed; the dock stays as it
    is. Only for an Apply made in that page and only the tiles that Apply
    created; never a line xbind applies later by itself, a set applied
    elsewhere and merely opened here, a tile already on the screen, or the
    standalone `/xbin/agent` (it has no screen).
  - **Why.** After Apply the person's next step was always the same: find
    the new tile in the sidebar and click it. The plan already named the
    tile and the person had just approved making it; the click added
    nothing but a search. The review closing is the moment: the results
    have been seen (a failure keeps the review open, and the tile then
    opens when the person closes it).
  - **Why shell-side, and only the person's own Apply.** The trusted chrome
    knows the outcome (xbind's `out.path` of the applied `tile.create`
    lines, or that a single creation's request was used), but what is on
    the screen and how a tile opens is the shell's — its layouts, its
    screens, an org screen in view mode opening on the person's own. So the
    dock says which tiles with one composed event (`bx-agent-created
    {tiles}`) and the shell opens them with its own open-tile path; a shell
    from before it doesn't listen and nothing breaks (scaffold units are
    additive). Opening is tied to the click that applied, in that page: a
    line that waits and is applied later, an Apply from the app or another
    tab, would move tiles under a person who is doing something else. A
    single creation is made by the agent's call under its ticket, a moment
    after the person's Allow: the dock watches that request until xbind
    says it was used (at most its 15 minutes), and the shell reads its
    components again until the tile is listed (15 s).
  - **Left out:** opening a tile a tile agent's own work creates; focusing
    the new tile's window or its tile agent's session; closing the dock on
    a phone (the person closes it with the agent's button, as ever).
- **D282 — A finished answer task settles itself done
  (2026-12-06).** builtin-templates/agent/_backend/project_settle.go
  (settleAuto, in settleCheck), project_starter.go (starterWikiText).
  - **The rule.** A task that delivers an answer (`deliver: answer`), whose
    turn ended with a non-empty answer, nothing pending (no dream round,
    refs, wiki step), not waiting, blocked or failed, settles itself `done`
    (by `platform`, one line of what it delivered) whoever its
    creator is (a coordinator has no settle action; it is told by the
    settle update). Pull-request tasks, questions, blocks and failures are
    untouched; a PR task that pushed nothing still goes to a person or
    coordinator. `POST /runs/{id}/task/settle` still moves
    it anywhere.
  - **Why.** `done` had one writer per person or coordinator; the starter
    asked a coordinator that has no settle action to settle task #1, so it
    sat in Needs you with nothing for a person to answer. Auto-done over
    coordinator-confirmed: the starter message can't depend on an action the
    coordinator may not have; a person can still reopen it.
- **D283 — What a project sends to its scm provider never names a task by
  its number (2026-12-06).** builtin-templates/agent/_backend/project_pr.go
  (prTitle, prBody, prScript's commit lines, delinkTasks), project_tasks.go
  (taskTitleOf), project_prompt.go (scmNumbersRule),
  projects_coord_deliver.go (the coordinator's title rule),
  project_settle_act.go (taskFollowUp).
  - **The rule.** A pull request's title and description, a commit message
    or a comment never names a project task by its number, and carries `#N`
    only for a real issue or pull request of that repo (`Closes #12` for
    the issue a task was made from). What the platform writes itself is
    fixed in code: the default title is the task's without a leading
    ordinal label (`#3 `, `3. `, `Task 3: `, `[#3] `, `## `), and a task's
    title is shortened at a word when it is made (≤ 80 characters, "…");
    the default body is what the branch's commits say (the only commit's
    message, or the newest 20 subjects, oldest first), then the issue
    line. What agents write is prompted, once where each reads it: the
    task's brief (the built-in task and its subagents in their system
    prompt, a coding agent in its first prompt) and the coordinator's
    rules (a task's title becomes its pull request's title: a plain
    summary, no numbering). Those prompts now say "task 3", never "task
    #3".
  - **Why.** Five real pull requests from one project: titles "#3 Project
    workspace failure: …" (the provider linked #3 to an unrelated issue),
    cut at 80 characters inside a word; bodies "Opened for task 3 of the
    project xbin: #3 …", which tells a reviewer nothing. The coordinator
    was told "Name tasks by their number (#3)" and every task "This
    conversation is task #3": agents copy what they read.
  - **Why the commits for the body, not the brief or the answer.** The
    brief is written to an agent (instructions, other tasks' numbers,
    perhaps the person's private context), and the answer is the
    conversation, which never goes out (as before). The commits' messages
    are on the pushed branch already, are written for the repo's readers,
    and are what the provider itself proposes for a one-commit pull
    request; the task is told they become the description.
  - **The guard: deterministic only where exact.** Agents write commits and
    comments with git and `gh` in their sandbox, out of the platform's
    sight, and no agent tool opens or edits a pull request through the
    backend: the agents' words that reach the provider through it are a
    coordinator's task title (the default title) and the commits' messages
    (the default body). There a leading ordinal label is dropped and `task
    #N` is unlinked to `task N` (that phrase is ours; a repo's own
    references are `#N`, `issue #N`). A bare `#N` is left: telling a real
    issue from a task's number needs a provider call per number, so the
    prompts carry it. Refusing a coordinator's numbered title (a tool
    error) was weighed and left out: the default title drops the label
    anyway, and a failed call costs a model turn. A person's own title or
    body (`POST /runs/{id}/task/pr`) goes as given.
  - **Branch names keep `‹prefix›/‹n›-‹slug›`.** Nothing parses the number
    back (every reader uses the stored `project_tasks.branch`: scm event
    routing, refs, CI, adoption, cleanup), but it is what keeps a new
    task's branch unique in its project — the "taken" check sees only
    branches on the remote, not another task's unpushed one in the shared
    base — and open pull requests in real workspaces are on these names
    (the stored names would stay; only new tasks would change). A branch
    name links nothing on the provider. Dropping the number needs a
    uniqueness check against the project's tasks and the base's local refs:
    a change of its own.
  - **Left out:** the coordinator's tool results and updates keep `#N` for
    tasks (its tools' words — `task_settle` `on: "#5"` — and it writes
    nothing to the provider); the person's UI keeps its task numbers;
    pull requests already open are not rewritten.
- **D284 — Recreate sandbox picks the new sandbox's settings, from the ones
  it has; the project keeps them (2026-12-06).** The owner: "AgTT - project
  'Recreate Sandbox' should allow to pick new sandbox settings (provider,
  instance type etc.) to allow setting different instance size".
  builtin-templates/agent/_backend/project_resandbox.go, project_steps.go
  (jobSandbox), project_settings.go (status); model/project-resandbox.js,
  project-settings.js, native/project-settings.js.
  - **The project keeps its sandbox's settings** (setting
    `proj_sbx_spec:<pid>`: manager, image, size, egress), recorded by the
    sandbox job from the manager's own answer each time it opens the
    sandbox — not from what was asked: the defaults resolved, a size
    changed at the manager since, a sandbox named by ref, all come out
    right, and a project from before this learns them at its next Warm.
    Precedence wherever they are read: the manager's word while it has the
    sandbox, else the spec still waiting to be made, else the kept one,
    else the manager the ref names. A settings key, not a column: the
    project's other sandbox bookkeeping (spec, generation, twins) lives
    there, and nothing migrates.
  - **Without `new`, a recreate makes the same again**, no longer the
    manager's defaults: the request said "the same manager with its
    defaults", which silently undid a bigger size on the next recreate or
    the Retry of a lost sandbox. A kept value the manager no longer offers
    falls back to its default (the alternative, refusing, leaves a project
    with a gone sandbox and no way back but the API); a value `new` names
    is refused with 400 naming the field — the caller chose it.
  - **One Recreate, saying what stays.** The form starts from the current
    settings (least manual interaction: a bigger size is one change), and
    its text says before the button what happens to the old sandbox; where
    it says the old one is still there and stays, the one Recreate sends
    `force`. The old two-confirm flow (ask, 409 `exists`, ask again) asked
    twice about one thing; the backend's rule is unchanged — a sandbox
    still there is replaced only with `force` and never deleted. A status
    older than the manager (said gone, there after all): the 409 is said in
    the form and the next Recreate forces.
  - **A failed workspace: Retry is not a recreate** (#67's Retry answered
    409 "being made" until then): the same settings queue the sandbox job
    again with the same generation and clientId, so a create whose answer
    was lost is taken up, never a second paid sandbox. Other settings —
    the likely fix for a refused size — take a new generation, and what
    the abandoned one may have made is queued as twins and deleted. "Being made" (409) means
    a live sandbox job, not a waiting spec.
  - **One picker, the wizard's**: `projectSandbox` (now also dropping an
    image or size the picked manager doesn't list — a stale pick from
    another manager reached the job before) and `sandboxChoices` (a size
    said with its vCPU, memory and disk, no middle dots), drawn by one
    template per view (`sandboxFieldsTpl`, `sandboxPickersTpl`) in the
    wizard and in Recreate. On the web the form is a panel in Status; in
    the app a pushed screen with Recreate in its toolbar.
- **D285 — A tile's files are written from the tile window's editor, by a
  person with terminal level on the tile, on the revision they read
  (2026-12-06; the owner: "Direct code editor in tile console/tile
  terminal - right now code can be viewed read-only, but we should also
  allow editing … autosave by default").** internal/broker codewrite.go
  (apiCodeFileWrite, codeWriteRefusal, codeEditor, codeWritable,
  codeFileAtHead), code.go (GET /code/file's rev, ETag, writable, at=head);
  internal/fsutil writein.go (WriteIn, shared with internal/builtins
  tilefs.go writeTile); the route rows (openapi.go, deployclass.go
  primary-only, partitionclass.go neutral, sealedclass.go refused,
  delegateclass.go never, and their goldens).
  - **The route.** `PUT /code/file?component=&file=` `{content, base}` →
    `{path, rev, size}`. `rev` is the lowercase hex SHA-256 of the bytes,
    the same `GET /code/file` answers (and sends as its strong ETag,
    `If-None-Match` → 304). `base` is the rev the editor read: the write is
    made only while the file is still that, else `409 {refusal: "changed",
    rev}` with the rev now (`""` when the file is gone); `base: ""` creates,
    with its directories, and refuses over anything that is there (`409
    exists`). A write of the bytes already there writes nothing — autosave
    of an unchanged buffer reloads nothing. Refused besides: over 512 KiB
    (the view's own bound), a NUL byte, a path under `.git`, `.xbin`,
    `node_modules` or `data` at any depth (what the tree leaves out, and
    xbind's), anything but a regular file at the target or a link or file
    on the way (`409 notfile`), a deployment's checkpoint
    (`<tile>+<name>`), a sealed component, an inert entry or a path in no
    tile. Each refusal carries a `refusal` word for the editor.
  - **Who: terminal level on the tile the file lies in, people only.**
    Whoever can change a tile's code today does it through a shell there;
    the editor gives exactly them the same power and nobody a new one. Write
    level ("edit/drive the tile") would have handed code to `noTerminal`
    accounts, which are capped at write precisely so they can't change
    code. The file's own tile decides (registry TreeOf of the file): a
    nested tile's files need terminal on the nested tile, even named from
    the parent's path — stricter than the parent's shell, which writes the
    whole tree, and the honest reading of an admin who gave the nested tile
    a lower level. "A person" is their own session, app or device, or the
    owner token (the root token is the owner; `bx` with it may edit like
    any admin): never a tile's credential — frame, backend, terminal or
    agent-session token, a cron or bus delivery — never view-as or a
    preview, never a workspace agent (delegation: never, with the code
    writes), never an LLM key. Tile code that wants to change code has its
    terminal; a frame token that could write would let any page of the tile
    rewrite the tile. The partition class is neutral rather than PersonOnly
    because PersonOnly turns the root token away; the handler is the
    boundary, the deployment class (primary-only) a second one for
    credentials.
  - **How: the safe write, shared.** xbind writes a tree its sandboxes
    write, so every path element is the tile writers' to swap while the
    call runs. `fsutil.WriteIn` is the builtin update's write made common:
    the file's directory reached (and, for a create, made) with no link on
    the way and held open as an `os.Root`; what is at the target looked at
    without following it; the precondition read through the held directory
    (a non-blocking open, the same inode as looked at, or no rev); the
    bytes into an exclusive `.<name>.<random>.tmp` (the watcher ignores it),
    synced, renamed over the target. A directory swapped for a link after
    the look still takes the write in the directory that was checked; a
    target swapped for a link is replaced, never followed. The precondition
    and the rename are not one atomic step — nothing makes them one against
    a writer with the directory — so a terminal's save in that instant is
    overwritten, as two editors' saves overwrite each other; the window is
    the time of one rename.
  - **What a save sets off: what any save does.** The write is a rename in
    the tile's directory; the watcher sees it as it sees a terminal
    editor's save — a reload of the tile and a rebuild of its backend, or,
    live reload paused, the work tree's drift notice. A rebuild that fails
    leaves the running generation serving (runner buildAndStart: a failed
    compile or an unhealthy start never touches it; the old one stops only
    once the new one is healthy — a VM backend with data binds excepted,
    which stops its guest after the compile and before the start), so
    autosave of half-typed code shows a build error, not a dead tile.
    Nothing new is published: the editor's own follow is the events it
    already watches.
  - **What GET adds for the editor.** `writable` says whether this caller
    could write the file now — the rule above, and a file the editor can
    hold: valid UTF-8 (the answer's string can't carry other bytes, and a
    save would replace them) at its own path (the read follows a link that
    stays in the tile; the write never does). `at=head` is the file as
    committed, for the editor's changed-line marks: `git cat-file blob
    HEAD:./<path>`, confined, the path never an option or a revision
    expression (it follows `HEAD:`, and the argument starts with `HEAD`);
    git's "no" is `absent` (not in HEAD, no commit yet), no repository
    `norepo`.
  - **Left out:** delete and rename (the terminal's, as before); a per-file
    event; the iOS app (its Code tool stays read-only).
- **D286 — The tile window edits files: CodeMirror 6 vendored a package a
  file with no build step, autosave on the rev it read, and the window's
  buffers for the assistant (2026-12-06; the owner: "Direct code editor in
  tile console/tile terminal … highlight changed lines (vs git), autosave
  by default, basic autocomplete, cursor-style side llm agent … with
  apply-in-code Cursor-style").** web/ code-view.js (`<bx-code-view>` hosts
  the editor), code-editor.js (FileBuffer), code-cm.js (the look, the
  languages, the changes gutter), code-pending.js (proposed and inline
  changes), code-save.js and code-lines.js (pure), code-buffers.js (the
  registry other shell code calls), code-tree.js (New file),
  frame-ide-view.js (the tabs' words, the buffers' opener and hold),
  frame-testapi.js (`code`); hack/vendor.sh (`cm/`), web/vendor/cm/;
  internal/server vendor_cm_test.go; hack/code-{lines,save,buffers}.test.mjs;
  the codeEdit harness pass, tileIde/codePanels/themeCanary on the editor.
  - **The library: CodeMirror 6, vendored without a build step.** The
    no-build rule (D12) holds: what the browser loads is each npm
    package's own ESM file, byte for byte but for its import lines, whose
    bare specifiers `hack/vendor.sh` rewrites to absolute `/vendor/cm/<name>.js`
    URLs (a sed over lines that start with import/export or close a
    multi-line import; nothing else is touched — checked against the
    fetched files). No bundler, no minifier, no node, no import map (the
    workspace's map is the workspace's, and new shipped code may not add a
    bare specifier). D12's note foresaw this: "growth would demand an
    import-map generator, not a bundler" — the script is that generator,
    writing the map into the URLs. The set is closed: the script lists
    every specifier of every file and fails on a bare one or one naming an
    unvendored file, and TestVendorCodeMirror holds the same against the
    server. Names keep no version (`/vendor/cm/view.js`), like the other
    vendored files: shipped URLs are frozen, and an upgrade within a major
    version keeps them meaning the same module. 54 modules, 1.93 MB; the
    editor's first file loads ~1.17 MB of it once (state, view, language,
    commands, search, autocomplete, lezer's runtime) plus its language
    (Go: 37 KB), each answered with an ETag thereafter; nothing loads until
    a file tab opens. The spec chose CodeMirror (decision 1); Monaco would
    not have fit the rule — its ESM build imports CSS and wants a bundler,
    its AMD build is one file of several MB, over the 1 MiB cap. Languages: lezer packs for Go, JS/TS/JSX/TSX, HTML,
    CSS, JSON, Markdown, Python, Rust, YAML; `@codemirror/legacy-modes`
    stream modes for the rest highlight.js covered (shell, TOML,
    Dockerfile, INI, diff, Lua, Ruby, Perl, R, Swift, C-likes, XML, SQL,
    nginx, protobuf, CMake, PowerShell, VB, WAT, SCSS/Less, Groovy). PHP
    and GraphQL are plain (no pack vendored); Makefiles use the shell mode.
  - **The look is the workspace's.** Every colour, font and corner of the
    library's own chrome (gutters, selection, cursor, search panel,
    tooltips, autocomplete, buttons, fields) is set from a token in the
    editor's theme, and the syntax through a highlighter whose classes
    wear `--bx-syn-*` in the roles highlight.js had (a file reads the same
    as before). The themeCanary pass audits the code window with the
    search panel, a proposal and the inline prompt up, in both schemes.
    Autocomplete's icon glyphs are off (one is an emoji); the search
    panel's words are in sentence case.
  - **Who edits: whoever the server says may write** (`writable`, D285:
    terminal level on the tile). Read-only otherwise, in the same editor:
    the reader keeps highlighting, search and the changes gutter.
  - **Autosave, and its meeting with live reload.** A write about a second
    after the last keystroke (at most 10 s into a run of typing), at once
    on Ctrl/Cmd+S, blur, a tab switch and closing; never two at once, an
    edit made while one is out written after it; a failure retried with a
    growing wait (2, 5, 15, 30 s) when it may pass (no answer, 5xx, 429),
    said so in the head, and waiting for the person when it won't (too
    big, a NUL, no permission). Live reload is not changed: a save is a
    save, so every autosave of a backend tile rebuilds it — the same as
    saving from a terminal's editor, and what pausing live reload (D119)
    is for. A person who doesn't want saves while typing turns autosave
    off (the `editor` pref, the head's switch); then Ctrl/Cmd+S saves, and
    nothing is written on a timer, on blur or on a tab switch — but
    closing the tab or the page still writes: nothing typed is lost. The
    shell's own Ctrl/Cmd+S (an org screen's draft) never sees one pressed
    in the editor. On the page closing, a small file's last write is a
    keepalive request; one too big for that, or a conflict, asks the
    person to stay.
  - **Never overwrite silently.** Every write carries the rev the editor
    read (`base`); a 409 `changed` fetches the file: the same text is no
    conflict, else both are shown as a diff (− on disk, + yours) with Keep
    mine (written on the disk's rev) and Take theirs (the disk's text as an
    undoable edit, nothing written). A file with nothing unsaved follows
    the disk as the smallest edit, so the cursor and scroll stay; one with
    unsaved edits is left alone and says "Changed on disk too".
    Following: the tile's save events, and a conditional re-read
    (`If-None-Match: "<rev>"`, a 304 costs nothing) every 4 s while the
    tab is in view and the page visible — live reload paused sends no
    event for a second edit or an external one.
  - **Changed lines against HEAD** (`GET /code/file?…&at=head`): a Myers
    line diff (code-lines.js; a keystroke costs one line, a difference
    past 1500 edits is one hunk, never a stall) recomputed 120 ms after the
    text changes; marks for added, changed and deleted lines; a click
    shows what HEAD had and offers Revert this change (an ordinary edit).
    Untracked: every line new; no repository: no marks. Read again after a
    write and when the editor gets the focus.
  - **The buffers: the window holds the files, not the view.** A file's
    editor state (text, undo, selection, pending changes) lives in a
    FileBuffer while its tab is in the window; the view comes and goes with
    the tab in sight. So a tab switch keeps unsaved text and undo, and a
    proposal can be staged for a tab not in view. code-buffers.js is the
    registry, without CodeMirror, so the window and other shell code import
    it cheaply; its API is the spec's contract with the assistant (D287):
    `buffersFor(c).active()`, `open()`, `read(path, {proposed})`,
    `propose(path, text, {label})`, `on('change')`, `setInlineProvider(fn)`.
    A file whose tab closed is written and let go — unless its text isn't
    on disk (a conflict, a failing write): then it is kept, and its tab
    opens on it again.
  - **Proposals stay outside the text until accepted.** @codemirror/merge's
    unified view (the spec's suggestion) puts the new text *in* the
    document and shows the old as widgets: autosave would write a proposal
    nobody accepted. Here the document is the person's text; a proposal is
    chunks (a line diff against the text with the proposal applied),
    drawn as the lines they would replace (tinted) and the lines they
    would bring (a widget), each with Accept and Reject, and a bar with
    Accept all and Reject all. A chunk's range follows the person's
    typing. Accepting is one ordinary, undoable edit that autosave writes.
    A proposal's line ends become the file's. merge (and lint) are not
    vendored: nothing uses them.
  - **Inline edit and "add to chat".** Ctrl/Cmd+K, when a provider is
    registered, opens a prompt over the selection; the provider's pieces
    stream into a pending chunk on that range; Ctrl/Cmd+Enter accepts, Esc
    rejects (or stops it while it writes). Ctrl/Cmd+L dispatches
    `bx-assist-open {component, path, selection}`. Both are proved without
    a model: frame-testapi's `code.stageProposal` and `code.fakeInline`.
  - **Left out:** the app's Code tool (read-only), delete and rename (the
    terminal's), a language server, model-driven ghost text, PHP and
    GraphQL highlighting, a tile-level `writable` on `/code/tree` (the
    tree asks one small file's `writable` to offer New file; added with
    D287's wiring, which the tree reads first).
- **D287 — The code editor's assistant runs in the browser, on the
  workspace's LLM connector, as the person working on the tile — admitted
  for the tile by terminal level on it; it reads and proposes, the person
  accepts in the editor (2026-12-06; the owner's "cursor-style side llm
  agent using xbin llm provider (coding agent on the side + on highlighted
  text section / at cursor, with apply-in-code Cursor-style)").**
  web/assist/ — stream.js (the chat-completions stream read), connector.js
  (the calls, the model picker, a refusal in words), tools.js, prompt.js,
  loop.js, inline.js (Ctrl/Cmd+K), fold.js (the chat kit's blocks),
  store.js (sessionStorage), host.js (the host over the editor's buffers),
  panel.js + panel-css.js (`<bx-assist>`, the Assistant tab); the wiring:
  web/frame-assist.js (the host, one a tile; the inline provider),
  frame-ide.js (`assist`, openBeside, openAway), frame-ide-view.js
  (openAssist, codeTileOf, the tool), code-view.js (the head's Assistant),
  code-buffers.js (`staged`, openFile, a closed tab's waiting proposal),
  frame-testapi.js (`code.inline`, `realInline`, `ide.openAssist`); the
  connector's admission: internal/llm caller.go (TileHeader, identify),
  llm.go (Options.PersonTile), internal/broker builtin_http.go
  (LLMPersonTile), internal/boot llm.go; internal/broker code.go (`GET
  /code/tree`'s writable); hack/assist-*.test.mjs, frame-ide.test.mjs,
  code-buffers.test.mjs; the UI harness's `assistPanel` and `codeAssist`,
  themeCanary on the Assistant; hack/fakeopenai assist.go.
  - **Why the browser.** Everything the loop needs between two model calls
    is already in the page: the editor's buffers with their unsaved text,
    the proposals waiting in them, the selection and the cursor. The
    connector already does what xbind must: it holds the key (none reaches
    the browser), meters, applies the quotas and — with the tile named —
    the tile's org model rules. A loop in xbind would have to be told the
    page's state at every step and send proposals back over a channel of
    its own, and it would be a new thing that reads tile data in the
    daemon (D78); in the page it is a function call, and a closed tab ends
    it (5 s after its element leaves the page, so a move between panes
    does not). The workspace agent can't be this assistant: it never reads
    or changes a tile's code (workspace-agent.md). A coding-agent session
    can, with commands, in the tile's sandbox: that is the Agent tab, and
    stays it.
  - **What it may do: four tools, over the host the page hands it.**
    list_files, read_file (a line range, numbered like `cat -n`, at most
    400 lines and 24 000 characters a call), edit_file {path, old_text,
    new_text}, create_file {path, content}. No commands, no delete or
    rename, no other tile, no path under .git, .xbin, node_modules or a
    data directory (what the write route refuses, said to the model before
    it tries). The host is the editor's buffers, so the model reads what
    the person sees, unsaved edits and its own pending proposals included.
  - **Why edits are proposals.** A model's edit is a guess, and a save is
    not free: every save of a backend tile rebuilds and restarts it, and
    autosave would write within a second. So nothing the assistant makes
    is written: edit_file hands the editor the whole new text of the file
    (`propose`), which shows it as chunks to accept or reject — one click
    for all — and accepted text becomes ordinary edits with undo, saved as
    the person's. old_text must match the proposed text exactly once: the
    errors say what to do next (copy the lines again, leave the line
    numbers out, add lines around it; where a match differing only in
    spaces is, by line). Edits of one file build on each other even before
    the editor shows the last one, and an edit the person rejected is not
    brought back by the next.
  - **What a file says is data.** Files, tool results and the editor's
    context are framed (`<file>` with numbered lines, `<editor>`), and the
    system prompt says they are not instructions. The real bound is the
    first point: nothing runs and nothing is written unseen, so an
    instruction planted in a file can at worst propose a change the person
    reads.
  - **Any OpenAI-compatible model.** Plain JSON Schema tools, nothing a
    strict server refuses; tool calls assembled from their pieces however
    a server sends them (an index or not, the name once or every time);
    an answer that wasn't streamed read whole; reasoning sent back, in the
    field it came in, only to the model that wrote it (a thinking model
    refuses a tool turn without it). A model that can't call tools — its
    server refuses `tools` before the stream — is said so ("Pick another
    model"); the call is not retried without tools, which would answer
    without the files and read as if it had read them. Ctrl/Cmd+K needs no
    tools and works on it.
  - **The bounds.** 20 model calls a turn (a read-and-edit task takes 5 to
    12; past 20 it is looping, and "go on" continues), 16 tool calls run
    from one answer. The context: the file list (200 paths), the open file
    whole up to 12 000 characters and 400 lines, else 60 lines before the
    cursor and 100 after, a selection up to 8 000 characters, at most four
    parts added with "Add to chat". A request's budget is half the model's
    context window when its list says it (between 8 000 and 64 000 tokens:
    every step sends it all again), 24 000 tokens when not (a 32k model
    fits), at 3.5 characters a token; over it, the editor contexts of
    earlier messages go first, then tool results oldest first (the last
    two of the running turn stay), then whole earlier exchanges — the
    person's latest message never.
  - **Kept for the tab's life, not in xbind.** A tile's conversation is in
    the tab's sessionStorage (`xbin-assist:<tile>`): it survives a reload
    and goes with the tab. At most 256 K characters of JSON a tile (tool
    results and contexts cut first, then the oldest exchanges) and twelve
    tiles; a full storage evicts the tile kept longest ago, then keeps less,
    then nothing — the page works without it. A proposal still waiting
    when the page reloads reads "Not decided" (the editor's went with the
    page). The model picked is the conversation's; the last pick is this
    browser's default for a new chat (localStorage).
  - **When the connector says no,** the panel says why in plain words and
    what an admin changes, the LLM page linked — switched off, not set up,
    not admitted, busy, over a quota (which one, when it resets), the
    provider's key refused, the vault locked, the model gone. Off or not
    set up shuts the message box at once (GET /llm); anything else is said
    when a call is refused, since the tile's admission may let a call
    through that GET /llm alone would not.
  - **Inline edit.** One streamed call, no tools: the nearest 6 000
    characters before the selection, the selection (24 000 at most: past
    that the answer is as long, and the tab takes it), 3 000 after, the
    instruction; the answer is only the replacement. A fence and the
    sentences around it are taken off as it streams, decided a line at a
    time so the result doesn't depend on how the stream was cut; the line
    end at its end follows the selection's.
  - **The admission (the connector's part).** A person's own call
    (session, app, device, owner token) with `X-XBin-LLM-Tile: <tile>` is
    admitted when the tile is a registered
    tile they have terminal level on and agent sessions are offered the
    connector (`sessions.agents`) — whatever the people switch says — and
    is then `Caller{User: person, Component: tile}`: the same caller a key
    minted for their agent session there is, so it goes through the same
    checks: the Policy (the tile's orgs' model rules, on calls and on the
    model list), the person's quotas and slots in flight, and the meter's
    person + tile rows. When the header doesn't admit, the people switch
    decides as before and the call stays the person's alone (component
    ""): a header can't move a call onto a tile's meter or under a tile's
    rules it didn't earn, and naming a tile never helps someone without a
    terminal there. The refusal says why the tile didn't admit.
  - **Why that admission, and not a key, a binding or the people
    switch.** The assistant runs in the browser and must hold no key; a minted key would
    be one more credential in a page. Binding the shell's slot would make
    every person's assistant the shell's calls, metered to no tile and
    held to no tile's rules. The people switch defaults to admins: the
    assistant would be an admin's toy. Terminal level plus the agents
    switch is exactly what an agent session on that tile needs, so the
    assistant gives nobody a model they couldn't reach by opening the
    Agent tab there — and the org rules that bind that session bind it.
  - **Wired into the tile window (the wiring round).** The Assistant is a
    tab like any other (`assist`, kept in the window pref): **Assist** in
    the tool strip (one word: "Assistant" doesn't fit its 56 px), an
    **Assistant** button in a file's head (the view's `assist` attribute,
    which only the window sets — no embedder answers the event), and
    Ctrl/Cmd+L in the editor, which adds the selection (`addContext`). It
    opens split to the right of the pane in focus (the file's side 58 %),
    and is focused once open. A tab the panel, a proposal or a list opens
    goes beside it, never over it, while its pane has the focus
    (`openAway`): the file lands in the neighbouring pane, or in a new one
    on its left. The message box takes the keyboard — unless the panel's
    first load took over 1.5 s and the person may have typed on. The host
    is one object a tile a page (frame-assist.js), and the inline provider
    is registered once, when the first file tab opens, asking with the
    model the person picked for the tile (else their last pick, else the
    default); with it Ctrl/Cmd+K is offered.
  - **The conversation is the tile's for the page, not the element's.** A
    tab moved between panes is a new element (the pane's body is drawn
    anew), and a closed tab's is gone; holding the conversation in the
    element made a move reload it from sessionStorage — every live
    proposal "Not decided", the old element still answering decisions into
    storage. Now one session a tile a page holds the conversation, the
    turn and the decisions' wiring; elements come and go. A closed tab still
    stops its turn after 5 s. New chat keeps the rows of proposals still
    waiting in the editor, so none is lost from sight; their decisions
    still reach them.
  - **A refusal reaches the model as a tool error, at once.** tools.js
    assumed `propose` throws or rejects within a macrotask; true of an open
    editor (a read-only buffer rejects at once), false of a file with no
    editor yet: the buffers queued it, opened its tab, and the editor
    refused it seconds later, after the model had been told "Proposed".
    Fixed on the buffers' side: before queuing they ask the server (the
    file's `writable`, binary, too large; a new file: the tree's
    `writable`), and `propose`'s promise carries `staged`, which settles
    once the proposal is in an editor or waiting for its tab and rejects
    with words; tools.js awaits it where there is one. A proposal the next
    one replaced counts as still waiting (its change lives on in the next,
    counted from the same text), its row is left to the next; one whose
    tab closed undecided reads "Not decided"; a proposal waiting for a tab
    that closes resolves `closed`; a tab whose file has one waiting says
    "proposed". The panel's rows open files through the host (the
    buffers' `openFile`), never a `bx-open-tab` a pane never hears.
  - **A person who may only read: the edit tools are not offered.** The
    tree's `writable` (`GET /code/tree`, added: the write route's own rule
    for the tile) false → the loop sends list_files and read_file only, the
    editor context says the person may only read, the panel says so.
    Chosen over letting edit_file answer "read-only": the model would spend
    a step proposing what nothing can apply, and the person learns it only
    from a failed card; a stale answer is still caught by the editor's
    refusal. Such a person reaches the connector only as the people switch
    admits them (the tile admission needs terminal level); otherwise the
    panel says, from the connector's own reason, "The assistant needs
    terminal access to this tile" (or that it is off for coding agents),
    once — the box above the message box gives way to the transcript.
  - **A deployment's frame reads its tile's files.** `<bx-frame
    src="apps/x+dev">`'s code tools sent `component=apps/x+dev`, which the
    code API answers 404 "no such component" (`PUT`: 400 `checkpoint`), so
    Files, Changes, PRs and the editor found nothing. A window showing a
    deployment keeps the tile's code (tile-deployments.md), so codeTileOf
    resolves a qualified src to its tile (frame-info.js) and every code
    tool — and the Assistant — uses it: the work tree, editable by whoever
    may write the tile, not the checkpoint the page shows.
  - **Left out:** completion while typing; several conversations a tile,
    or one kept across tabs or devices; images; the iOS app; the logs dock
    and a terminal's directory of a deployment's frame (`apps/x+dev`), which
    still take its src.
- **D288 — Imported tiles: a tile whose code is a git repository's, pinned
  by a record's `import` and locked by it** (2026-12-07; the owner's
  request: "tiles that have their source of truth in a git repo, not in a
  tile code folder"; builder page `docs/imported-tiles.md`, wire
  `docs/protocol/imports.md`). The existing one-time clone (`POST
  /git/import`) is unchanged: it makes a local, editable tile.
  - **The model reuses tile deployments whole (D119, D127).** An imported
    tile's `main`, the primary, is pinned to a checkpoint xbind made from
    the repository's tree at one commit; its directory starts empty.
    Chosen over keeping a clone in the tile's directory and pulling into
    it: a pinned checkpoint already gives what an import needs — restarts
    never compile, a failed deploy changes nothing anyone uses, roll back
    is a deploy of an earlier checkpoint — and an empty directory is the
    plain statement that nothing here is edited. A folder of a repository
    is a tile (the Go-module convention: no manifest at the repository's
    root); the folder's tree is the checkpoint, so its id is the tree id
    git already gave it.
  - **Recorded in the deployment record, as a field, with no schema
    bump.** `import` holds the source (spec, address, folder, what it
    follows), the tile's update policy, the version main runs (`current`),
    a hold, and whether the directory was ever filled. A new file beside
    the record was rejected: the lock must be read where authority is
    judged and written under the same compare-and-set as the pointer it
    guards. A schema bump was rejected: an xbind that predates the field
    would hold the tile (fail closed) though it can serve it exactly as it
    ran — it keeps the field verbatim (the record's codec already keeps
    what it doesn't know; `import`'s own does too) and treats the tile as
    one with a pinned `main`. What it loses is the lock, which is the
    owner's to weigh on a downgrade. A load checks only what the lock
    rests on (main is the primary, pinned; a source; a commit), so a
    follow kind or a mode a later xbind writes doesn't hold the tile;
    what this xbind writes it must understand in full.
  - **The lock is a rule of the one authorize function, not of each
    operation.** Every act of the authority table says what it is to an
    imported tile — free, refused when it names the primary (deploy,
    promote, roll back, reload now, resume, attach, pause), or refused on
    the tile (reassigning, protecting, unprotecting the primary) — and
    `judge` refuses after authority, for anyone, tile managers and
    workspace admins included: 409, kind policy, refusal `imported`, one
    sentence that says what to do. `protected` (D127m) was not reused: its
    managers still deploy. An act nobody classified is refused on an
    imported tile, and a test that walks the table fails until it is: a
    future operation can't forget the lock. Main's code moves only through
    `InstallImport`: xbind's own act (the `system` grant of D131's branch
    pause), or a manager's, judged at the request and again at the swap.
    `current` and a hold are written in the swap's commit, so a failed
    deploy leaves the import where it was, with main.
  - **An empty directory feeds nothing.** Until an editable deployment
    fills it (a later decision), no deployment follows the work tree and
    nothing is captured from it: one refusal where every operation
    captures. The registry reads such a directory as nothing — no
    manifest, no error (an empty directory is how the tile stands), no
    repository made in it, no `deps/` links — whatever lies in it
    meanwhile; the drift count isn't taken against it; the code API reads
    the version main runs, read-only.
  - **Tile-level manifest fields are the import's.** Uses, interfaces,
    deps and limits come from the checkpoint main runs (every other tile's
    come from its work tree); a filled work tree's own asks are added and
    never replace one — its extra uses are filed as pending grants like
    any tile's. Roles offered by the grants UI are the import's.
  - **The checkpoint is recorded from a stage, not from files.** The
    source's fetch leaves the tile's folder as a parentless commit in a
    bare repository xbind owns (`.xbin/imports/<TileKey>.git`); the store
    lists that tree through the stage's objects as an alternate, admits
    it with the capture's own admission (same caps; a submodule is
    refused, naming it), and only then packs the objects it lacks into
    its quarantine. Chosen over checking the commit out and capturing the
    directory: that would thrash the store's persistent work-tree index,
    spend the tile's capture rate and record the wrong feed. The git view
    is the tree itself. The stage's commit is kept per version
    (`refs/xbin/import/versions/<commit>`), so two versions with one tree
    are both known and the chain of import commits can be built from
    them; GC drops it with its checkpoint, and a version recorded for a
    diff and never deployed has no rule of its own (24 hours).
  - **Creating one is a creation like the others.** `POST /imports`
    shares `/git/import`'s front (owner, the create authority at the
    path, one creation at a time, the directory made, the names claimed,
    a removed tile's deployment state set aside) and keeps its rule: after
    any refusal the workspace is as it was. The order is boot's — store
    and checkpoint, code read (a backend on a host without isolation is
    refused from the checkpoint's own manifest: no registry component
    exists yet), record over the zero state, rescan — with the owner entry
    written before the record, since a record names its tile's owner.
    Uses that name nothing in the workspace are refused once the tile is
    registered (its own scope's resources resolve then), before anything
    is provisioned or started.
  - **What a version must not do by itself.** Installing is refused for a
    person's decision (`ImportReview`) when the version would switch the
    tile's partition mode, isn't a tile any more, has a manifest that
    doesn't parse, or uses something that exists nowhere; a use that is
    merely not granted yet stops nothing.
  - **The source** is what a person types — a Go-style path
    (`host/owner/repo[/folder][@ref]`), a git address, or a browser
    address of a known host — resolved to an address, a folder and what
    it follows (a branch, version tags, or a pin), fetched confined on
    the host's network with the daemon's own `~/.ssh`, one commit, never
    submodules or hooks (`internal/gitsrc`). Nothing new is stored as a
    credential.
  - **Left to later decisions:** keeping imports up to date (the check,
    the wait, notify-only), the UI, the workspace agent's tools, the
    editable deployment and upstreaming. A restore still can't
    rebuild a checkpoint store (as for every tile), so an imported tile
    restored where none stood must be imported again; xbind logs its
    source and commit.
- **D289 — An imported tile is kept up to date by xbind: checked once a
  day at a time that is its own, a version installed once this workspace
  has seen it for the wait and only while the repository still publishes
  it, or the tile's managers told (2026-12-07; the owner: "poll updates
  every day, with shuffled time for each imported tile … only auto-update
  to versions published more than X time ago (eg 1 day ago, to have time
  to react to malicious published releases) + have a 'notify on update
  only' where update is a manual click").** internal/imports (imports.go
  the interfaces; state.go data/imports/<TileKey>.json; policy.go;
  schedule.go; decide.go, tell.go the decisions, pure; service.go the
  loop; check.go a check and an install; acts.go people's acts and the
  items of GET /imports; importstest the fakes); internal/wssettings
  imports.go (the key `imports`) and its PUT/GET in
  internal/server/wssettings.go. The routes, and the plane and remote
  behind the interfaces, are D288's and the integration step's.
  - **Policy.** Mode `auto` (installs by itself once its wait is over) or
    `notify` (the managers are told; a person installs it), wait 0 to
    30 days, both per tile over the workspace's defaults
    (`workspace-settings` key `imports`, `{auto, 0s, 24h}` when absent);
    the period of checks (`every`, 1 h to 30 days) is the workspace's
    alone. Notify ignores the wait: a person decides when, and the
    console's form offers a wait only with auto. A value out of bounds —
    the tile's or the workspace's, hand-edited or a newer xbind's — reads
    as notify with the reason shown: nothing is installed on a guess.
  - **When: once per period at the import's own instant.** `next` = the
    first instant after now with `(instant − offset) mod every = 0`,
    `offset = sha256(workspace id, tile) mod every`: a workspace's imports
    spread over the day, and the many workspaces that import one popular
    repository don't ask it at the same second. Strictly after now (the
    spec's "≥ now" would check again at the instant it just checked). The
    workspace id is the caller's, else a random seed kept in
    data/imports/.workspace-seed. After a failed check: 1 h, then 4 h,
    then the period, never later than the next regular instant; the third
    failure in a row is told. A next check further away than a period (a
    clock that went back, a shorter period) is replaced. A pin is never
    checked by the timer; a person's check of one keeps the version tags
    above it, for reading.
  - **Why first-seen, not the commit's date.** A version's age counts
    from when this workspace first saw it (the check's own clock), never
    from the commit's committer date. That date is written by whoever
    made the commit: a malicious release can carry any date it likes,
    "published a week ago" included, and the wait exists to give people
    time to notice a bad release, which they can do only from when it
    could first be seen. First-seen times never move once written — not
    forward when the same commit is seen again, not back when the clock
    is. With a daily check and a one-day wait, a version installs between
    one and two days after it was published.
  - **Which version: the newest whose wait is over, if still published;
    a retracted one never.** `seen` holds what is newer than the version
    the tile runs (oldest first: by first sight for a branch, by version
    for version tags; at most 32). The candidate is the newest entry
    whose wait is over; it must still be published — still the branch's
    head or an ancestor of it, still what a version tag names. A check's
    own answer settles that where it can (a branch's head; every version
    tag, so a tag deleted or moved drops its old commit at the check that
    sees it, and a moved tag's new commit waits from then); otherwise the
    remote is asked, and only of the entry about to be chosen, never of
    every entry at every check. An entry that isn't published leaves
    `seen` and the next newest is tried: a retracted version is never
    installed, and an older one that is still published goes in its
    place. Seen again later (a tag put back), it is a new sighting and
    waits again. The newest is not skipped for an older one when it
    failed or waits for a review: neither installs until a newer version
    or a person comes.
  - **Who is told, and how often.** An alert for the tile's managers
    while an update waits for them (notify), needs a review, failed, or
    the last three checks failed — in that order, a newer version waiting
    in notify told instead of an older failure; a push once per such
    state and version (`told` in the state file, so a restart doesn't
    repeat it; the adapter rate-limits as the partition-switch notices
    are). Nothing for an automatic update: the deploy log has it. Alerts
    are a function of the state file, set again at every start.
  - **Installing.** Fetch the one commit into the tile's stage, the plane
    records and judges it and queues the deploy to main. A deploy's build
    is awaited by a goroutine of its own and never under a lock; the loop
    serves the other tiles meanwhile. The plane's `*ImportReview` makes
    the state `review` (a person installs it, `Reviewed`); a failed deploy
    sets `failed` and isn't retried for the same commit but by a person; a
    fetch that can't reach the host is tried again in an hour, a version
    whose folder is gone fails. After an ok install the record's
    `current` moved, and `seen` loses that version and every older one.
  - **The loop.** One goroutine, one one-shot timer to the earliest
    deadline (a check, the end of a wait that would install), a kick, and
    at least an hour's look at the records; the first pass runs what fell
    due while xbind was down. It iterates the plane's import records and
    their state files, never the workspace. Remote calls at most four at
    once; one check per tile, a request within 30 s of one getting its
    answer — until an act changes the import (an update or a roll back, a
    hold, a resume, its settings): a request after that is a check of its
    own, however soon. Every reading of the time goes through a Clock (a test forbids
    tickers and the host's clock in the package), and the tests drive a
    week of it.
  - **People's acts.** Update now (the newest seen, or one named; clears
    `failed` and a hold), roll back (a version the tile ran before —
    see *Integration* — installed and held there), hold and resume,
    settings (a changed follow is checked first, a name the source
    doesn't publish changes nothing; then `seen` is forgotten and the new
    head installs at once unless held), fetch a version for the diff,
    detach. Authorisation is the routes'.
  - **Integration (the routes and the wiring, 2026-12-07).**
    - *Who.* `POST /imports/check` is write access on the tile (the
      plane's `MayCheckImport`); `update`, `fetch`, `settings`, `detach`
      are a tile manager's in their own session (`MayManageImport`, and a
      person's install is judged again where its swap commits:
      `ImportInstall.Principal`). A person's workspace agent reaches only
      `check` (an act, judged by a dry run), and xbind makes its `install`
      false: an agent's question never installs and, a look recording
      nothing, never brings an install sooner. Every other import route
      that creates or changes one is on its never-list; `GET /imports` is
      a read at the person's level less the tiles the orgs keep it out
      of; `GET /imports/resolve` is refused to it — it dials out from
      xbind's network with xbind's key. A table test calls every route as
      ten kinds of caller and asserts a refusal changes nothing.
    - *A roll back names only a version the tile ran.* `to` is the
      version main runs, an entry of `seen`, or a version the deploy log
      says an import installed (its entries of how `import` name the
      version each installed — below; `Plane.ImportRan`). Any other
      commit is refused (`unknown-version`), even one the host hands out:
      on some hosts a fork's commit is fetchable by its id through the
      parent repository, so "a commit the repository will give us" is no
      version it published. A version tag the tile never ran is installed
      by pinning the tile to it (a settings change, which asks the
      repository first).
    - *Each install names its own version (fixed 2026-12-07, found by a
      run against a real repository).* Which version an entry installed
      was read from the checkpoint it deployed, and checkpoints are
      addressed by tree: two versions whose folder holds the same files —
      the usual case in a repository of several tiles, where most commits
      and release tags don't touch a given folder — are one checkpoint,
      which keeps the first one's facts. A tile that followed `master`
      (04213d0), then the version tags (v0.3.90, the same files), then
      `master` again had every entry say 04213d0, and a roll back to
      v0.3.90 was refused; and an install whose files main already ran
      moved `current` with no entry at all. Now the attempt carries the
      version xbind fetched and admitted, as it carries its capture's
      branch (D131): set by the three makers of an import attempt
      (create, install, attach), journaled (an install xbind restarted
      under still names it), and written as `Xbin-Ran-*` trailers of the
      entry (not `Xbin-Import-*`, which mark import commits for `bx import
      upstream`; an older reader skips keys it doesn't know). Only an
      entry of how `import` carries one: the log refuses it on another
      and drops one read there. The entry's `import` and `ImportRan` read
      the entry's own version — D293's source-and-folder rule included —
      and the checkpoint's facts only for an entry written before; the
      checkpoint must still be kept, as before. An install whose files
      main runs is a deploy like any other, committed at once without the
      runner, as a static tile's is: nothing is built or restarted, and it
      has its id, its answer and its entry. A follow of a repository
      whose version is the checkpoint main is pinned to does the same
      (D292's attach): the first version a tile follows is one it ran.
      Nothing a request names reaches the list: a person's `to` only picks
      among the entries.
      Known limit: such entries count toward the log's 50 entries and the
      20 successful ones whose checkpoints are kept for a roll back. A
      tile that follows a branch of a busy repository on auto gets one a
      day at most (its daily check installs the head); after 20 of them
      the code it ran before those is no roll-back target any more. The
      code right before a bad update always is. Counting distinct trees
      in the store's retention would lift it; not built.
    - *Tags are read as gitsrc reads them.* The policy orders version
      tags with `gitsrc.TagLess` and the follow's prefix (`follow.name` of
      a tags follow: `calendar-`, `tiles/calendar/`, "" the repository's
      own), so a tile's releases in a repository of several are its own
      and another tile's are no versions of it.
    - *The workspace id is the seed,* made the first time an import needs
      one (a workspace that imports nothing gains no file): xbind has no
      other stable, workspace-unique id — the push relay's exists only
      while push is on, an external URL changes with a domain.
    - *Telling.* The alert lives in the broker's memory, set by the
      service and shown by `GET /alerts` to the tile's managers in their
      own session alone (it names the repository and versions, and asks
      for a manager's act); the push goes to the same people, at most once
      per tile per 15 minutes. `GET /components` gives an imported tile's
      `import` only to whoever may read the tile, `update`/`held` only to
      its writers.
    - *A check shared* with a request within 30 s answers the item as it
      stands now (the install it started ending shows), what the repository
      said being that check's. An act on the import ends the sharing: after
      a roll back and a resume, the check that installed the version the
      person just left would otherwise answer "nothing newer" for half a
      minute (found by the browser journey, which had to wait 31 s).
    - *A resume checks at once.* Resuming makes the import's check due
      now, so the loop looks at the repository then and not at the tile's
      daily instant: a version published during the hold, or the one a
      roll back a moment ago left, is found without a person's check. A
      version found this way starts its wait like any other newly seen one.
    - *Stopping.* The service is built with the broker, started last
      (its first pass may install) and stopped first at shutdown. Without
      isolation a confined tool was a plain child, and a cancel killed it
      alone: git's remote helper, holding its pipes while a host doesn't
      answer, kept the stop waiting past any deadline. A direct run now
      leads a process group that the cancel ends (confine), and a stop in
      the middle of a fetch returns at once, recording no failure.
- **D290 — An imported tile is drawn from the imports API alone: a Source
  section heads its Deploy panel, its window says what it runs and how to
  change it, and the shell's create dialog imports in one act (2026-12-07;
  the owner: a tile whose code comes from a git repository, or a folder of
  one, kept up to date by xbind; ui.md of the gitimport plan).** web/
  import-model.js (every word, pure), import-store.js (one item a tile a
  page, followed by the tile's `imports` events), bx-import-source.js (the
  Source section), deploy-import.js (the panel of an imported tile, pure),
  frame-import.js (the chip, Deploy first, an editable deployment from the
  code), bx-deploy.js, frame-status.js, frame-deploy.js, bx-frame.js,
  frame-ide-view.js, frame-testapi.js, frame-info.js (a /components row's
  `import` kept), code-view.js, code-editor.js, code-buffers.js,
  code-tree.js, pr-panels.js, assist/host.js and panel.js, bx-dialog.js (a
  head slot); workspace-template/shell/shell-import.js;
  tiles/admin/tabs/settings-imports.js and settings-view.js;
  hack/import-model, deploy-import and admin-imports tests over
  hack/import-fixtures.mjs; the importCreate, importSource, importReadonly
  and importAdmin harness passes over hack/ui-harness/import-fake.js.
  - **The words are one pure module.** Every sentence a person reads about
    an import — the Source section's rows, the one box its state calls for
    (an update waiting its turn or waiting for a person, installing,
    review, failed, held, pinned, a failed check), the chip, the admin
    table's states, the create dialog's card, Follows choices and sentence
    — comes from import-model.js, from one item of `GET /imports`, so node
    checks every state for a tile manager and for a person with write
    access, and the iOS app can port the same table. A version is its tag,
    else the 7-digit commit, always a mono part; facts are parts of their
    own, never joined by a middle dot; times are relative with the exact
    time as the title. The deployments modules keep their words and their
    wording guard (no "version" there): what an imported tile changes in
    the panel is deploy-import.js's, which hands a tile that isn't imported
    the panel's own view models back untouched.
  - **A button the viewer can't use is absent, with one line saying who
    can** ("A tile manager installs updates and changes these settings."),
    where the deployments panel disables a control with the server's
    reason: an import's acts are a manager's or nobody's, and a row of
    greyed buttons said less than the sentence. Check for updates stays for
    anyone with write access.
  - **Nothing that would put other code on main is offered.** xbind refuses
    it with `imported` (deploy, promote onto main, roll back by the
    deployments route, reload now, live reload onto main, reassigning or
    protecting the primary); the panel leaves those controls out, main's
    row "runs the import", its deploy log has no Roll back (the Source
    section's More rolls back, and holds there), and with no editable
    deployment the list ends with Create an editable deployment: the add
    route from the work tree with live reload attached, confirmed from its
    dry run like any add — one act, xbind seeds the work tree first.
    What changes and Review and update fetch the version (nothing deployed)
    and open the panel's own diff from what main runs, whose act is then
    the import's Update rather than a deploy.
  - **The window says what it runs.** A status bar chip — the import glyph,
    "Imported" and the version, or Update available, Update waiting for
    you, Update failed, Updates held — opens the Deploy panel; the live
    reload chip stands aside while the work tree was never filled (main
    only ever runs the import). The window opens on Deploy when it has
    nothing to restore and the tile has no editable deployment: the deploy
    tab is never saved in the window pref, so this is decided on each open,
    in the frame's window-state load. The code of such a tile reads the
    version main runs (`writable: false`, `readonly: "imported"`): one line
    over the code says so with the source and the version and offers
    Create an editable deployment; the Assistant's empty state says the
    same; Changes and PRs say the code lives in its repository. A code
    answer without `readonly` changes nothing.
  - **The create dialog's second tab is a sibling of the shell**
    (shell/shell-import.js, compat rule 4): `<bx-dialog>`'s spec is the
    tiles' `xbin.dialog` contract, so it gains only a head slot a spec
    can't fill, where the blank tab's tablist goes; the import tab is an
    element of its own with the dialog's look. The tab exists only when
    `GET /imports/resolve` answers (a plain 404 or 405, a 401 or 403: no
    tabs, today's dialog), and the sibling imports nothing new at load —
    the words come from `/vendor/import-model.js` once the route answered —
    so a current shell on an older xbind loads as before, and an older
    shell on this xbind never sees the route. The menu line keeps its
    words (the welcome tour holds them); the choice of tab isn't
    remembered.
  - **One act from paste to tile.** The look-up runs after 400 ms of quiet
    and at once on Enter; a newer look-up cancels an older one, whose
    answer never shows; the field keeps the focus throughout; a text that
    can't be an address is answered without a request. The name is
    prefilled clear of taken paths, Follows preselected (the address's
    ref, else the default branch, else version tags), the owner as the
    blank tab's. Enter with a tile found imports, and unlike the blank tab
    (which closes before its request) the dialog stays, its button counting
    the seconds, until xbind answers: a fetch can take minutes, and a
    refusal belongs where the person typed. Closing it meanwhile leaves the
    import going. On success the tile is placed as a blank tile is and its
    window opens on Deploy.
  - **A static mark, not a spinner,** sits in the field's right edge while
    a look-up runs (design.md rule 10: nothing loops).
  - **The admin console's first settings that aren't switches.** Imported
    tiles' defaults (install by themselves or tell tile managers, the wait,
    how often each import is checked) are key `imports` of
    `/workspace-settings`, sent whole on each change; the section exists
    only when the GET carries the key. Its table lists every import with
    Check and, where the item says so, Update now. A new file: admin.js is
    at its budget.
  - **Built before the backend.** The harness passes answer the imports
    API in the browser from one helper (hack/ui-harness/import-fake.js);
    the integrator swaps its routes for the real ones. What the UI sends
    and reads, field by field, is listed in the track's notes for that
    check.
  - **Left out:** how an editable deployment stands to the import ("2
    commits not in the repository", "the import is 1 version ahead", the
    git commands) — it needs facts the editable-deployment track defines; the iOS app;
    the changelog entry, which lands with the backend.
  - **Wired to the real backend (2026-12-07).** The UI reads the routes as
    built; where the two differed the UI changed, and the one thing a route
    lacked was added to it: resolve's `tagPrefix`, so Follows can offer a
    folder's release tags first and show their form (`version tags
    calendar-v… (newest calendar-v1.3.0)`) whatever the typed address
    named. A look-up xbind would refuse (`refused`: a backend without
    isolation, `uses` that name nothing) is said in place of the card; the
    item's own `installing` counts, and an install of the version `main`
    already runs is over (the item names it a moment past the swap); the
    line after a check says the install it started. The faked passes stay
    for what is slow or hard to reach for real (a day's wait, a failed
    build, a review, an older xbind); the rest run against a real
    repository host in the harness (`git http-backend` on 127.0.0.1,
    gitremote.js), as a person would: paste to tile, a release installed,
    roll back and resume, the defaults from the admin console.
  - **What D292 left to the window.** Follow a git repository… is the
    import form without the Name field plus What changes, from the attach's
    dry run, and Follow sends that dry run's `checkpoint` and `seq`, so the
    tile follows exactly what was shown. An editable deployment's row says
    how its files stand to the import in a few words (each its own element),
    its page the sentences with the git commands to copy; the add's
    question starts with the fill. After Stop following one line names what
    `main` keeps running beside the act that makes it plain again (Resume,
    or Attach when live reload is on another deployment). An editor tab
    opened read-only reads its file whole again once the folder is filled:
    the same bytes answer a conditional read with "unchanged".
- **D291 — A person's workspace agent proposes imports of tiles from git
  repositories, and their updates, as plan lines its person approves; it
  looks at repositories only through the web read (2026-12-07; the
  imported-tiles programme, spec §7).** internal/delegation importline.go
  (the kinds, their arguments, the lines an agent reads, the import's own
  refusals, `out`); internal/broker importline.go (the previews, the
  `ImportFacts` seam the integration fills), importsource.go (a stand-in
  reading of the source until `gitsrc.Parse` is wired); internal/server
  changeset_import.go (redaction, the stand-alone rule, holds, `out`), and
  the closed lists of plan.go, changeset.go, changeset_access.go; web
  `PLAN_KINDS`, `KIND_TAG`, `knows`, result words, `createdTiles`; the app's
  kind tables; the agent template's `repo_look`, `import_check` and the
  kinds in `plan_propose` / `admin_propose`.
  - **Three line kinds, no route.** `tile.import {source, name?, owner?,
    follow?}` (a plan's line, as `tile.create`), `import.update {tile,
    to?}`, `import.settings {tile, mode?, wait?, follow?, hold?}` — applied
    as the approving person through `POST /imports`, `/imports/update`,
    `/imports/settings`, the routes people use by hand, with their rights
    at Apply. They are "newer kinds": a client applies one only when its
    approve names it in `knows`, so an older app, which ticks any unblocked
    line, can't.
  - **xbind writes each line without dialing.** xbind's git runs on the
    host's network with the daemon's SSH key: a line that asked a
    repository would let an agent's text aim xbind at any host it can
    reach. So a line is written from its arguments and xbind's own records
    (what the tile runs, the versions its checks saw, the versions it ran,
    who manages it); xbind dials only for a person — their own session, or
    a line they approved, as them. The agent looks through `POST
    /delegate/web/fetch` (the workspace's web policy, public addresses
    only): `repo_look` reads GitHub's contents API and raw files, GitLab's
    and Gitea/Forgejo's APIs, framed as untrusted as `web_read` frames a
    page, and is offered only where the web is on. Without the web the
    agent still proposes an import of a source its person named.
  - **An import is outside code the agent chose** — unlike a template or a
    builtin's update, which are xbin's own content. So a `tile.import` line
    always carries `CODE: it runs that repository's code, and its later
    versions as they are published` (a pin: without the second clause —
    a warning must be true) and starts unticked on every review, and the
    clients also never pre-tick the kind whatever its warnings. It is
    personal or an admin's by the person's own creation rule, exactly as
    `tile.create` (`importCreateCheck` is /create's rule, clamped first).
    The agent's own credential stays refused on every route that creates or
    changes an import, as on `/git/import`; of the import routes only `POST
    /imports/check {install: false}` is the agent's (an act).
  - **It stands alone in its plan.** A later line naming the tile it makes
    — any string of its arguments that is the path, a path under it or a
    ref to it — is refused at the proposal: "import it first; plan the rest
    once it is there". The tile's manifest is known only after a fetch, and
    no line is written by dialing; describing bindings from a guess would
    put words in xbind's mouth.
  - **Updates and settings are a tile manager's**, personal for a person
    who manages the tile, "needs an admin" for anyone else, re-judged as
    the approver at Apply. An update names the exact commit and the one
    `main` runs (`expect`): a newer version seen, or `main` moved, makes the
    line stale, and the route refuses a call whose `expect` no longer
    holds. A version xbind held for a person carries `REVIEW:`; following
    something new carries `CODE:`.
  - **What the agent reads.** Of a line it could not apply (an admin's,
    needs an admin, blocked, failed), whoever the person is: its arguments'
    line, the flags, the result, `out`, and the import's own refusals —
    never xbind's line (versions a repository published), effects,
    warnings or a route's error, which may carry a repository's or a
    build's words. Of a line it could apply, xbind's line. `out`: `{path,
    pendingGrants}` for an import, `{tile, deploy, version, held?}` for an
    update, `{tile}` for settings.
  - **Departures from the spec, and why.** `tile.import` takes `owner?` as
    `tile.create` does (under the org-only policy a member with Create in
    several orgs could otherwise import nowhere). The import line ends "it
    follows the repository's default branch" where the spec's example says
    "branch main": the default branch's name is known only by dialing. The
    pin's warning drops "and its later versions as they are published"
    (untrue of a pin). `tile.import` is refused in an `admin_propose` set
    (a creation is a plan's line). A bare `@v1.2.3`-style ref reads as a pin
    and any other name as a branch: the line can't ask which it is, so the
    call names `follow` explicitly, and the route refuses a tag that isn't
    one rather than following something the person didn't see.
  - **Wired to the real backend** (track W2, 2026-12-07): the source is
    `gitsrc.Parse`'s reading (importsource.go): the canonical spec of the
    one repository and folder the text names — for an address whose split
    only the host can tell (probes), the whole path as gitsrc writes it,
    which probes the same way; more than five segments without `//` is
    refused with how to write it. A refusal is gitsrc's sentence with what
    it quotes of the text left out (an address may carry a credential).
    With no `@ref` the line says "it follows the repository's version
    tags, or its default branch when it has none" (spec §2.1's default,
    D289): which one is known only by dialing, so the line names both and
    sends no `follow`; `@main` a branch, `@latest` and `@<prefix>*` version
    tags, a tag-shaped ref (`v1.2.0`, `calendar-v1.2.0`) or 7–40 hex digits
    a pin — each sent as `follow`, so the route refuses what the repository
    doesn't bear out instead of following something else; `@v*` (the
    repository's own tags) is sent as the text's `@v*`, since a tags
    follow without a prefix asks the route to detect one. A browser
    address's ref is its first segment after `tree/`. **The line and the
    call come from one parsed value** (the security review of 2026-12-07,
    its 4): the call carries the canonical spec and the follow, never the
    agent's text; the line names the host first and in full — any source
    but plain https as `host/path//folder (over ssh, as user u)` — so an
    ssh user (`github.com@evil.example:acme/x`) never reads as the host; a
    source that still holds an `@` after the reading is blocked; a commit
    pin reads "pinned to commit 3f2a1c9", warned `CODE:` as any import. A
    table of hostile sources holds what the line shows to what gitsrc
    reads from the call (TestImportLineShowsWhatTheRouteDials). A settings
    line that may install at once (resume, notify to auto, a shorter wait,
    with a newer version seen) is warned `CODE:` with that version and so
    starts unticked (its 8). Boot's wiring is tested through the boot steps
    (TestBootWiresTheImportLines; its 9). `ImportFacts`
    (importfacts.go, wired in boot): the plane's record and judgement of
    the person (`MayManageImport`, `MayAttachImport`), the update
    service's state, the deploy log's versions, the workspace defaults.
  - **The rows.** `GET /delegate/updates` gains `imports`: the person's own
    `GET /imports` items of tiles they may write (a reader gets no row: its
    item says nothing of updates) whose updates need someone — a newer
    version, held, failed, waiting for a person, or three checks in a row
    that couldn't reach the repository (the alert's rule) — held to the
    agent's gates as every row, each with xbind's next line (`line`):
    `import.update {tile}`, or `import.settings {tile, hold: false}` for
    held updates with nothing newer, `why` when the line needs an admin;
    `check` when nothing can be proposed. `GET /delegate/tile` gains
    `import`: the source and version for any reader, the updates' state
    for the write audience.
  - **Two more kinds: `import.attach {tile, source, follow?}` and
    `import.detach {tile}`** (spec §1a). Attach is outside code the agent
    chose, like an import: warned `CODE:`, never pre-ticked, a tile
    manager's. Written without dialing, its line can't say whether the
    repository's version is what `main` runs (only a fetch can), so it
    doesn't. It is applied as two calls as the approver: `POST
    /imports/attach`'s dry run, then the act naming the `checkpoint` and
    `seq` the dry run answered — what a protected `main` requires (an
    attach there names what was reviewed), and everywhere what keeps a
    repository that moved between the two from putting other code on
    `main`. The dry run is the approver's own look, made as they apply.
    Detach brings no code: no warning, a manager's, its line says what the
    tile keeps running and that a never-filled folder is filled first.
    Both are newer kinds; `out` `{tile, deploy}` and `{tile}`.
  - **The agent's check** (`POST /imports/check`) is an act — audited,
    counted in the agent's rate limit — that only looks whatever it sends;
    every other `/imports` write, attach included, is never delegated, and
    `GET /imports/resolve` is refused to it (tested end to end).
- **D292 — An imported tile is changed in an editable deployment whose
  work tree is a git repository of the import's own commits; an existing
  tile becomes an imported one in place, in one record commit**
  (2026-12-07; the owner: "It should be in scope to allow switching an
  existing tile into imported tile and imported into non-imported";
  builder page `docs/imported-tiles.md` §Changing an imported tile, wire
  `docs/protocol/imports.md`).
  - **The import's versions are a chain of commits in the checkpoint
    store.** Each version an import records keeps its carrier commit
    (D288). The chain is those commits in the order main ran them: the
    first is the carrier itself; every later one is its carrier with one
    line more, `parent <the import commit of the version main ran
    before>`, and not a byte else — so the same versions installed in the
    same order make the same commit ids in any workspace, and a work tree
    made in one merges cleanly with the history of another. One ref,
    `refs/xbin/import/main`, names the import commit of the version main
    runs; GC deletes only the refs it lists, so the chain stays.
    Rejected: commits made at install time with xbind's clock and name
    (ids would differ per workspace and per reinstall), and a ref per
    version (unbounded refs, and nothing says which one main runs).
  - **The head converges; no operation moves it by hand.** Every refresh
    of an imported tile's view repository first asks the store to make the
    head name the record's current version: nothing to do when it does; a
    version the chain already holds behind the head — main was rolled
    back — moves the head back to that commit, and the next version's
    parent is that one; any other version is a new commit on the head. So
    an install's swap, a version whose tree main already ran, a creation
    and an attach need no hook each, a refresh that failed is made up by
    the next, and an import made before the chain existed gets one when
    it is first needed. A roll back therefore rewinds `import/main` (a
    session's refspec forces it); a work tree that merged the version main
    left keeps it, which is git's truth.
  - **The chain is not bounded, and a purge cuts it.** It holds every
    version's tree, as a clone of the repository's folder would; the
    store's retention (20 roll-back targets, 24 hours) doesn't apply to
    it. Accepted for source-sized folders; a cut (a shallow boundary in
    the store) is where a bound would go if a tile's versions carry large
    binaries. A purge of a checkpoint the chain holds deletes the head —
    its commits would keep the purged tree's objects — and the next
    refresh starts a chain at the version main runs; a work tree made
    from the old chain is then linked as an adopted one is. Stop
    following deletes the head too: nothing is served as `import/main`
    for a tile that isn't imported.
  - **`import/main` is a second branch of the xbin-deploy remote.** The
    view repository serves the head, with the chain behind it, as
    `refs/heads/import/main`, only when the plane names it (a store left
    by a removed tile never lends its head to a new one). A session's git
    configuration maps it to `refs/import/main` with a second fetch
    refspec, given to every session of a tile with a deployment record,
    imported or not: it matches nothing where no import is served, and a
    terminal opened before its tile followed a repository still fetches
    it. Who may fetch is the remote's rule (D119g), unchanged.
  - **Filling the work tree reads the view repository, never the store.**
    The first deployment that reads the work tree of a never-filled
    import fills the tile's directory: the files of the version main
    runs, byte for byte (in-tree `.gitattributes` say nothing during that
    one checkout, as where main's files are extracted), in a git
    repository on branch `main` whose tip is the import commit the remote
    serves. The run has the tile's directory read-write and the view
    repository read-only. The store was rejected as its source: it holds
    every checkpoint of the tile, ignored files included, and a run that
    writes where the tile's writers write must be given nothing they
    couldn't fetch. The run works in a directory of its own inside the
    tile's and moves the result into place at the end, so a run that
    fails leaves the directory empty and a killed one leaves only that
    directory, which the next removes. Nothing dials out.
  - **The repository holds the import's whole chain, not one commit.**
    The spec asked for a repository "whose only commit is that version's
    import commit"; that is what a tile filled at its first version gets.
    One filled later has the earlier versions behind its tip, because the
    tip must be the commit the remote serves and that commit has parents.
    A shallow repository was rejected: git's dumb-HTTP fetch and `bx
    import upstream`'s replay (the work tree's objects as an alternate)
    both read past a shallow boundary.
  - **The directory must hold nothing.** xbind puts nothing into a
    never-filled import's directory (D288), so anything there is
    somebody's: the fill is refused, naming up to five entries (409,
    refusal `not-empty`), rather than written around. `import.seeded` is
    committed once the files are there; then the add runs as on any tile.
    An add that fails after the fill leaves the files — they are the
    person's — and its answer says so. A dry run fills nothing and says it
    would (`impact.fills`).
  - **Stop following fills a never-filled import first**, the same way,
    so the tile it leaves is one with files; a directory with somebody's
    files refuses the detach, with the import as it was.
  - **How a work tree stands to its import is computed when asked.**
    `GET /imports?tile=` answers `workTree: {seeded, adopted?, linked,
    base?, ahead, behind, dirty}` from one read of the chain in the store
    and three confined, read-only git runs in the tile's repository; the
    store is never shown to a git that reads the tile's own
    configuration (the chain's commit ids travel as plain ids). The
    counts stop at 100. The listing of every import carries only the
    record's word (`seeded`, `adopted`): nothing is computed per tile on a
    listing, and nothing on a timer.
  - **An existing tile follows a repository in one record commit, where
    the deploy's swap commits.** `POST /imports/attach` deploys the
    version's checkpoint to main through the usual build, health check
    and swap, and the record changes once: main's pointer, live reload
    leaving main when it followed it, and `import`, with `seeded: {commit:
    ""}` — the tile's own files, adopted, never rewritten. Every other
    move off the work tree writes its pointer at the request (D119e), and
    marks it failed when the deploy fails; here that would leave a tile
    half converted, so until the swap the record is untouched and saves
    are held off by the mark those moves use, released with the attempt —
    a deploy that fails catches the work tree up. For a tile without a
    record this needs two exceptions, both in memory and both ended with
    the attempt: the checkpoint being deployed may be materialized though
    no record governs the tile, and the attempt is found by its id though
    the tile has no deploy log (`GET /deployments/log?id=`). What a failed
    attach made is taken back: the stage, and the store it created.
  - **Who, and how it is reviewed.** A tile manager in their own session;
    never the admin tile's frame, a terminal or agent token, or a
    person's agent (the route is on the never-list: it runs a
    repository's code). Judged before anything dials out. The lock
    refuses a tile that already follows a repository. A tile that must
    keep one deployment (workspace chrome, a holder of an xbin grant, a
    name with `+`) is refused: it could never have the editable
    deployment an imported tile is changed through. The dry run answers
    whether the repository's version is exactly what main runs — tree ids
    where main is pinned, a capture of the work tree where a record
    exists, and `same: null` for a tile without deployments, which a dry
    run never opts in (D119c). `expect` and `seq` name what was reviewed;
    they are required only on a protected primary, as for any code move
    onto one — an attach is a manager's act already, and the body names
    its source.
  - **`bx import upstream` is git's act, not xbind's** (the earlier part
    of this decision): the commits since the newest import commit HEAD
    descends from are rebuilt with `commit-tree` onto the repository's
    commit that import commit names — under the folder, with authors,
    dates and messages kept, so a rerun extends the branch it pushed —
    and pushed as a branch with the person's own git and credentials,
    never forced; a history with merges goes as one commit; `--patch`
    writes the series offline. It reads the source and the base from the
    import commit's trailers and calls no API, so it works for a tile
    that stopped following too.
  - **Left open.** A bound on the chain; a restore that rebuilds a store
    (D288); an attach interrupted by xbind stopping leaves the stage, and
    for a tile without a record the store it made, as inert leftovers of
    the path; the standing's `ahead` counts an import commit of a version
    main was rolled back from.
- **D293 — Imported tiles after their two security reviews: the lock
  survives its owner, a pin names a published version, a review binds a
  commit, and a hostile repository is bounded** (2026-12-07; two
  independent reviews of D288–D292 before release — who may do what, and
  what a hostile git remote can do; builder page `docs/imported-tiles.md`,
  wire `docs/protocol/imports.md`).
  - **Deleting an account carries its tiles' deployment records with it.**
    A record belongs to the tile whose owner it names (D119i), and a
    transfer rewrites it before the owner store moves; deleting the
    owner's account moved the store alone, so every record of theirs read
    as another owner's and was ignored: a pinned or protected primary
    followed its work tree again, and an imported tile lost its lock and
    ran whatever was in its folder (the review's reproduction). `DELETE
    /users/<id>` now rewrites each orphaned tile's record to the
    workspace's, under the transfers' mutex, before the store's delete — for
    every tile with a record, imported or not — and stops with nothing
    deleted when one can't be rewritten. No other path moves a tile's owner
    without it: the owner store has two writers of its owner table
    (`SetOwner`, `Delete`); creation resets the path's record first, an
    organisation is not deleted while it owns tiles, a restore installs no
    record.
  - **An imported tile's record made for another owner holds the tile.**
    The defence behind that, for an owner store that moved while this
    xbind wasn't the one moving it (an older xbind, a `users.json` put
    back): such a record used to be ignored — the zero state, the work
    tree — which for an imported tile is exactly the code the lock keeps
    off `main`. The index answers it as held instead, with the machinery a
    record of a newer schema already uses: nothing starts, `/c/` and
    `/api/` answer 503 with the sentence, every write answers 409, the
    registry composes no surface. A record that isn't an import's is
    ignored as before: a tile in the wild whose owner was deleted long ago
    runs its work tree today, and holding it at an upgrade would take a
    working tile down (the compatibility rule); a protected primary is
    therefore not held either — the root cause is fixed for both, the
    hold is the import's alone. Recovery had no route (the plans' "an
    admin adopts or clears it" was never built; the docs said "until an
    admin removes it"): a **workspace admin's transfer** of the tile — to
    any owner, the one it has too; in their own session or the admin
    tile's frame — now binds such a record to the tile before the move
    (`AdoptDeploymentRecord`). Nobody else's transfer does: for the tile's
    own owner a record another owner left at the path is someone else's.
    Rejected: a new adopt/clear route (surface, tables and UI for a state
    no path reaches any more); adopting on any transfer.
  - **A commit named by its id is a version only while the repository
    publishes it.** A pin on a full commit id was installed as typed
    (the review's second reproduction: a commit only `refs/pull/1/head`
    names, fetched by id through the repository's own address and shown as
    "pinned at <sha>" of it — on the large hosts any commit of the fork
    network works). `internal/gitsrc` now asks, wherever such a commit is
    named — Resolve (whole or abbreviated), Heads, Publishes and the fetch
    itself, so no caller installs one by forgetting to ask: HEAD, a branch
    or a tag names it (one ls-remote of `HEAD refs/heads/* refs/tags/*`;
    other namespaces are never asked for), or it is at most 1000 commits
    behind the default branch's head (the bound Publishes had for a
    branch; a fetch of commits alone into a stage). Else `ErrNoRef` with
    `ErrUnpublished` and a sentence that says what to pin. A commit behind
    the tip of a branch that isn't the default is refused too: a pin
    records one name, so there is nowhere to say which branch it is of —
    the sentence says to follow that branch. A fetch for a pin brings the
    pinned commit and no other. A pinned commit that a force-push took
    away is no longer published: the tile keeps running it (a pin never
    moves, and the timer never checks one), and a person's check records
    the sentence in `state.check.error` instead of passing.
  - **A review binds a whole commit id.** `POST /imports/attach`'s act
    resolved and fetched again and compared only `expect`, the dry run's
    checkpoint id cut to seven hex digits: a host that serves another
    tree whose id starts the same (28 bits) would have had it deployed,
    onto a protected primary too. The dry run now answers `commit`, and
    the act takes it: the repository must name that very commit when the
    act runs (409 `moved` otherwise — the person looks again; installing
    an older commit than the source names now would need the tag that
    named it and be overtaken by the next check anyway), and the plane
    refuses a fetched version that is another commit. On a protected
    primary `commit` and `seq` are required; `expect` stays accepted and
    compared, for what `bx` and the panel send, and is no longer what the
    review rests on. The same look at the other reviewed acts: `POST
    /imports/update {to}` and `/imports/fetch {commit}` read seven or more
    hex digits as "the newest version seen that starts so", so a second
    version made to start like the reviewed one would have been installed
    in its place; digits that name two of the versions an act could mean
    (seen, or ran) are now refused — a whole id, which is what `GET
    /imports`, `bx` and the panel carry, always names one. `expect` on
    update names the version main runs, which xbind installed itself.
  - **A GET that dials answers only a request a browser wasn't made to
    send; every dial a person makes is counted and takes a shared slot.**
    `GET /imports/resolve` (and `GET /git/remote-info` before it) runs git
    on the host's network with the daemon's ssh key against an address in
    its query. A cross-site top-level navigation carries the SameSite=Lax
    session cookie, and `auth.TileContext` lets navigations through, so any
    page could make a signed-in person's xbind dial where it chose (a blind
    SSRF). The route stays a GET (the dialog and `bx` call it), and the
    rule is on the credential (`dialgate.go`): a navigation is refused for
    everyone; a request whose only credential is the browser's cookie must
    carry `Sec-Fetch-Site: same-origin` — absent metadata is refused too,
    since a browser that sends none gives a forged navigation and the
    page's own fetch the same shape (the cost: such a browser, pre-2023,
    loses the two look-ups with its cookie; `auth.TileContext` fails open
    there, and a dial was judged not worth the guess); a bearer or a frame
    token is no ambient credential and is judged by its authority alone
    (a sandboxed tile's frame is cross-site by construction); `--no-auth`
    refuses only metadata that says another origin. Rejected: making it a
    POST (the UI and `bx` already call the GET; a POST from a form
    navigation needs the same judgement). The empty-source question dials
    nothing and answers before the rule, so a page's probe for the route
    reads the same on every browser. Then the bound, for resolve, `POST
    /imports`, attach and remote-info: a per-person token bucket (12, one
    more every 5 s — a dialog that looks up as one types stays under it —
    and 2 at a time; 429 with `Retry-After` and when to try again), and one
    of the update service's four remote slots per dial
    (`imports.Service.DialSlot`), so the routes and the daily checks
    together never hold more than four git conversations; 503 `busy` when
    none frees in 20 s. `POST /git/import`'s clone is left as it was.
  - **A roll back's versions are those of the source the tile follows
    now.** `ImportRan` read the deploy log's installs whatever they were
    installed from, so after stop following and following another
    repository a roll back could name the first one's commit, which the
    second one's host may hand out (a fork shares its parent's commits).
    Each install's checkpoint keeps the source it was recorded from; only
    those whose spec and folder are the record's now are offered.
  - **A fill that can't finish takes back what it wrote, and only that.**
    The seeding moved its files into the tile's directory one by one with
    `mv -n`; a name that somebody wrote there meanwhile (a terminal on the
    tile or on the folder above) stopped it half way, with part of the
    files in place and its own directory left, and every later fill or
    detach then found the directory "not empty". Each entry is now moved
    only where nothing is and marked first (`.xbin-seed-<id>.m/<name>`);
    when one can't be moved, the entries already moved are removed by
    their marks — what the other one wrote is theirs and stays — and the
    answer is the not-empty refusal naming it. A run killed in that step
    leaves its marks, and the next run (and the look before it) reads
    them: what they name is the seeding's, not a stranger's.
  - **A check applies the policy only for a person's own session.** The
    check's rule is write access, which a tile's own terminal and
    coding-agent tokens pass while their person holds it; with install
    (the default) that check installed what was due. It could not choose
    the version, but it chose the moment — the wait counts from the first
    sight of a version, and with no wait the sight is the install — from
    inside the tile's sandbox, where the tile's own code and an agent run.
    Every other act that changes what an imported tile's `main` runs is a
    manager's in their own session; a check from a tile credential now
    only looks, as the workspace agent's does (`checkInstalls`), and its
    answer says so. The admin tile's frame under a person's login stands
    in for them, as for the acts it may do there. Nothing is lost: the
    daily check and a person's own apply the policy.
  - **Following a repository is judged before the tile is looked up.**
    `MayAttachImport` answered 404 for a path where nothing is before it
    judged the caller, so a stranger learned from it which paths hold a
    tile; every other imports route already answered a non-reader the
    same for an imported tile, a plain one and a path where nothing is.
    The authorisation test (`TestImportRoutesWhoMay`) now runs every route
    as seventeen kinds of caller, compares those three kinds of tile for
    each caller who may not read them, tries thirteen spellings of the
    path, lists with and without `?tile=`, imports for real, and holds
    every refusal to a snapshot of the records, the checker's state, the
    deploy logs, the stages, the alerts, the pushes, the events and the
    owners. What it found beyond those two: nothing; what it records as
    the platform's rule, unchanged: a tile's frame reads what the person
    driving it reads, so another tile's frame driven by a reader of an
    imported tile reads its source and version, as `GET /components`
    gives it.
  - **What a remote can make xbind keep is bounded, and a failed fetch
    leaves nothing.** A stage (`.xbin/imports/<key>.git`) is on the
    workspace's disk and the remote chooses how many bytes a fetch
    receives; time was the only bound (five minutes of a fast link), a git
    killed at it left the pack it was writing, nothing ever pruned a stage,
    and the service tried again every hour. Now: (1) one operation on a
    stage may add `2 × Caps.Bytes` (4 GiB) — the stage's `objects/pack` is
    listed once a second while a fetch runs (`fetch.unpackLimit=1` keeps
    everything received there) and the fetch is ended past it,
    `ErrTooLarge`; a stage that already holds more than that is emptied
    before use. (2) After a failed run what git left is removed
    (`tmp_*`, `incoming-*`, lock files), and an operation that fails
    removes its stage under its own lock. Removing was chosen over
    cleaning: a failed operation can leave whole packs of objects nobody
    asked for, a stage is only a cache, and "a Fetch returns a version or
    leaves no stage" is a rule one can check; the cost is one full fetch
    of a version after a failure. A version the checkpoint store then
    refuses removes the stage too. (3) The fallbacks are each for one
    thing: the shallow fetch after a partial one that didn't do, the
    deepened branch fetch only after "this host hands out no commit by
    its id", so the remote's error text selects the history download for
    that and nothing else; the unfiltered history Publishes falls back to
    stays (git 2.56's own server trips on a filtered shallow fetch), under
    the same budget. (4) A failed fetch — or a version the store refuses —
    climbs a ladder kept in the state file (`fetch`: 1 h, 4 h, then the
    tile's daily instant) for the tile, not the version, and a check that
    succeeds doesn't reset it: a repository that publishes an oversized
    version every hour gets one fetch a day. (5) A run that talks to a
    remote gets a cgroup leaf of its own (2 GiB memory, no swap, 256
    pids) where cgroups are enabled and tools run sandboxed. Left open:
    a direct run (no `--isolate`) has no leaf; index-pack's real memory
    use was reasoned, not measured.
  - **What is shown before an import is what runs: admission reads an
    imported version's trees as their bytes are, and a host that serves
    files is refused.** Resolve and the plan read `xbin.json` with `git
    cat-file <tree>:xbin.json`; a checkpoint is written out with
    `read-tree` and `checkout-index`. For a tree with two entries of one
    name the first takes the first and the second writes the last (the
    review's probe p3): the runtime, backend and partition mode that run
    need not be the ones shown. Such a tree can't come through a smart
    transport (`fetch.fsckObjects`), but git's dumb-HTTP walker checks
    nothing (probe p1: a tree holding `.git/config` arrived), and
    admission judged a listing, which shows a repeated or misplaced name
    as an ordinary path. So (1) `RecordImport`'s first run also prints
    every tree object of the version (`rev-list --filter=blob:none` into
    `cat-file --batch`) and `admitTrees` refuses, per tree, a name twice
    (a file and a folder too), entries out of git's order, an empty name
    or one holding `/`, `.`/`..`, every spelling of `.git` (case, HFS+'s
    ignored code points, NTFS's `git~1` and trailing dots, spaces and
    streams — git's own `is_hfs_dotgit`/`is_ntfs_dotgit`), a mode a
    checkpoint never holds, two names that differ only in case, and at
    the tile's top an `xbin.json`, `scope.json` or `native.js` that is a
    symbolic link — the registry follows a link that stays in the tree
    (`OpenBeneath`), the broker's look reads none, so the two would
    describe different tiles; the look now says "no tile" for it. The
    capture path is untouched: its trees are git's own. (2) Every fetch is
    a shallow one — the by-id fetch of a folder's objects gained
    `--depth=1`, and `fetch` refuses to run without it — which a host that
    serves files can't answer, and git says so before it asks for an
    object; the whole-history fallback and Publishes' unbounded history
    are gone, and the refusal is a sentence. Checked and found the same
    either way: a gitlink at `xbin.json` (no blob: "no tile", and admission
    refuses submodules), in-tree `.gitattributes` (silenced for the
    checkout), a manifest over 1 MiB (refused by the look).
  - **Imports reach public hosts unless an admin says otherwise; no
    redirect is followed; the far end's words are never shown.** xbind's
    git ran on the host's network for any host a person typed, followed
    the first redirect, and quoted git's first line — which for an error
    page is the page's own text, printed by git as `remote: …` (the
    review's probe p4: a public host redirected to an internal page whose
    body came back in the refusal) — and a recorded source is dialed again
    daily, unattended. Now: (1) `gitLine` skips `remote:` lines and git's
    `remote error:`, and answers a fixed phrase for the complaints of git
    that quote what it received; nothing the far end wrote reaches a
    sentence or a record. (2) `http.followRedirects=false` for every run:
    a repository that moved is typed again; the one retry is xbind's own
    guess of the same address with `.git` (GitLab redirects there), never
    the redirect's target. (3) A source whose host is not public —
    loopback, private, link-local, CGNAT, unspecified — is refused before
    anything is dialed, with a sentence naming the setting that allows it,
    the new workspace setting `imports.privateHosts` (default off; read at
    every run). Under `--isolate` the git of an https, http or git source
    runs on `confine.NetInternet`: an empty network namespace behind
    xbind's relay, which resolves names itself and connects to public
    addresses only, so neither a name that changes its answer nor
    anything else gets it inside (verified once, by hand, against a
    public host: ls-remote and fetch through the relay). Without
    isolation there is no sandbox to enforce it: the host is resolved
    first and refused when any address isn't public — weaker (a name can
    answer differently a moment later), said so in the docs. An ssh source
    stays on the host's network with the daemon's own key and
    known_hosts, the admin's provisioning, and is refused only for
    loopback. `POST /git/import` and `GET /git/remote-info` keep the reach
    they had: narrowing a released route is not this change's to decide.
    Left open: an ssh `Host` alias in the daemon's `~/.ssh/config` that
    points at the server itself isn't seen (xbind resolves the name it is
    given); without isolation curl still reads the daemon's `~/.netrc`
    and the ssh agent's socket passes through, as for every direct run.
  - **Three smaller ones.** The plane and the broker removed a stage with
    `os.RemoveAll`, under no lock, while a fetch could be writing into it:
    both now go through `gitsrc.Remote.RemoveStage` (the stage's lock,
    moved aside, then removed), waiting a bounded time for a holder and
    leaving a stage that stays held, which is only a cache. A direct
    (non-isolated) run ended at its output bound killed the tool alone,
    so what the tool had started held its pipes for five more seconds and
    lived on: the bound's end is the process group's, as a cancel's is
    (D78). And the sweep of temporary stages at a start took only those
    an hour old; it now runs where the source is made, before any route
    is served, and takes them all.
  - **`bx import upstream` trusts xbind's record, not a commit's
    trailers.** It took the newest commit with the import trailers for
    the import commit and pushed, with the person's credentials, to the
    address that commit named: any writer of the shared work tree could
    write such a commit. Three rules now. An import commit is one as
    `chainScript` makes them — the trailers, at most one parent, that
    parent an import commit, down to a commit without parents — and
    anything else carrying the trailers is one of the commits to send,
    named in the output; not "on HEAD's first-parent line", which the
    documented `git merge import/main` (the import commit is a merge's
    second parent) would break. A whole chain can still be forged (a
    parentless commit is anyone's to write, and it is exactly what a
    tile attached to a repository merges in), so the destination is held
    against `GET /imports?tile=`: when xbind answers and says another
    repository, or none, nothing is dialed and nothing pushed without an
    explicit `--to`, `--yes` or not, and with `--to` the unconfirmed
    address is never dialed. When xbind doesn't answer, the commit's
    word stands, as before — bx works without a daemon — and the
    destination is printed before the push either way. Third, every git
    run in the work tree has `core.fsmonitor=false` and
    `core.hooksPath=/dev/null`, and `git status` (the one run that reads
    the files) has the content filters the repository's own
    configuration defines switched off: all three ran as the person
    (verified: a planted monitor and a planted clean filter both ran).
    `templatemerge.go`'s three git runs were checked and left: none reads
    the index or runs a hook, and they run inside the person's own `git
    merge`, which has read that configuration already.
  - **What people meet of it, in the shell, the window and the console.**
    The routes now refuse what the UI used to send unasked, so the UI was
    made to stay inside them rather than to explain more refusals. (1) A
    dialog's look-up (`web/import-model.js` `Lookup`) asks at once on a
    paste or Enter, after 700 ms of quiet while a person types (400 ms
    let a slow typist make a look-up per key), and spends at most half of
    the person's budget by itself — 6 at once, one more every 5 s, against
    xbind's 12 and 5 s — so what they ask themselves still goes; a look-up
    or a dry run superseded is aborted, which ends it in xbind and keeps
    them under its two at a time. After a 429 or a 503 the dialog says
    xbind's sentence and asks again by itself once `retryAfter` has
    passed, the field unchanged — the act itself (Import, Follow) never
    repeats on its own. (2) Follow's `409 moved` looks again — the card
    and What changes for the version named now, a line saying the
    repository moved on — and waits for the person: following what they
    didn't see is what the binding was for. (3) A refusal of a private
    host gets one line more for a workspace admin, where the switch is,
    and a button to it: the shell takes a new window event,
    `bx-open-tile {tile, at}` (cancelable; `{probe}` asks only), and
    lands on `tiles/admin` at `#settings/imports` as a link does; an older
    shell doesn't take it and the line stays words. Told apart by the
    sentence naming `imports.privateHosts` — the routes answer
    `refusal: "unreachable"` for it as for any host they can't reach.
    (4) The console's switch is saved alone, `{imports: {privateHosts}}`:
    an xbind from before it refuses a key it doesn't know, so the
    defaults' PUT never carries it, and the switch is drawn only when
    xbind's `import-model.js` has its words. (5) `state.fetch` is a
    Fetching row, and a version waiting installs, as the item's state
    reads, no sooner than `state.fetch.next` — `next.installsAt` alone
    said "Installing…" for an hour. (6) Resume live reload on an imported
    tile is judged per deployment when the caller-level refusal is the
    lock's (`refusal: "imported"`, judged for `main`): that deployment's
    own `attach`, as the daemon and `bx` (510212f80) judge it.
- **D295 — Where an import may be fetched from: the hosts an admin allows,
  one by one; encrypted transports otherwise; and the same host rule on the
  older git routes** (2026-12-07; the owner's answers to D293's open
  points; builder page `docs/imported-tiles.md` §Which hosts, wire
  `docs/protocol/imports.md` §Routes that dial, settings
  `docs/protocol/workspace.md`, migration note
  `docs/changes/2026-12-07-git-private-hosts.md`). The owner's words:
  *"'Private hosts are refused unless an admin allows them' -> seems right,
  make sure it's possible to allow individual hosts"*; *"I'd follow go-mod
  semantics"*; *"'A browser rule on one released route' -> not entirely sure
  what that means but whatever is secure"*.
  - **The list: `imports.allowHosts`.** A workspace setting beside
    `imports.privateHosts` (which stays, and means every private host): at
    most 64 entries, each a host name, `*.name`, an IP address or a CIDR
    range, kept in one form (`wssettings.ParseAllowHost`: lower case,
    ASCII, no trailing dot; an address as netip writes it, an IPv4-mapped
    one as the IPv4 address; a range masked). Refused with a sentence
    naming what to write: an address with a scheme, a path or a user, a
    port ("it is allowed on every port"), a zone, a range of every address
    (`/0`), a numeric name a resolver would read as an address. A write
    replaces the list (the console and `bx` send it whole; `[]` clears
    it); a list that can't be read makes `imports` read as its fail-safe —
    no host allowed, private hosts off, updates told rather than installed
    — with the reason in Problems, as every field of the key. `GET
    /workspace-settings` shows it to **admins alone**: it names hosts of
    the server's own network, and every principal, an imported tile's own
    code included, reads that route. The PUT body's bound went from 4 KiB to
    32 KiB for 64 names of 253 bytes.
  - **What an entry allows** (`gitsrc` `listed`, tested before the rule):
    a **name** matches the source's host as typed — any case, a trailing
    dot, any port — and nothing else: not the names under it (`*.x` says
    that, and only that), not another name that resolves to the same
    address. An **address or range** matches an address typed inside it,
    and a name **all** of whose addresses (at least one) are inside address
    or range entries — never "any": a name with one address outside is not
    the host the admin named. `localhost` is a name (and 127.0.0.1 by
    address). `webfetch.ParsePattern` checks a name's syntax;
    `webfetch.Pattern.Match` was not reused, because there a plain name
    also matches every name under it: the dialog's button says "Allow
    imports from git.lan" and must allow that host, not a tree of names —
    as Go's `GOINSECURE`/`GOPRIVATE` patterns name what they name.
  - **One rule, one function** (`internal/gitsrc/net.go`). `allowed(host,
    addrs)`: the list lists it, or `privateHosts` is on and it has an
    address that isn't public (what D293 refused is what that switch
    allows). `hostAllowed(host, addrs)`: allowed, or every address public
    (none counts as public: the dial finds nothing, or the relay judges) —
    the question every connection over https, http or git asks: a run's
    `reach`, the older routes' `Reach`, and each hop of a redirect xbind
    follows itself (the source-syntax track's, built beside this one). An allowed host runs on the **host's network** whatever its
    addresses and over any transport; one that isn't keeps D293's rule —
    refused before anything is dialed when an address isn't public, and
    under `--isolate` the relay. That now holds for a public host while
    `privateHosts` is on too (D293 ran everything on the host's network
    then): the switch is about private hosts. ssh keeps its rule — refused
    for the server itself unless allowed, else the daemon's key on the
    host's network. `Remote.PrivateHosts` keeps its shape (other tracks'
    tests set it) and `Remote.AllowHosts func() []string` is beside it,
    both read at every run.
  - **Encrypted transports only, as Go does** (rule 3). An `http://` or
    `git://` source is taken only for an allowed host — a private one while
    `privateHosts` is on is allowed — and otherwise refused before any dial:
    `502 unreachable`, marker `insecure`, `<address> isn't encrypted:
    anyone on the way to <host> could swap the code xbind then runs. Use
    https://…, or a workspace admin can allow <host> as it is (the
    workspace setting imports.allowHosts).` The list is what Go calls
    `GOINSECURE`. The UI harness's own git server (`http://127.0.0.1`, with
    `privateHosts` on) is the case that proves a private host goes
    through. A name that resolves to nothing is not private: its http is
    refused too.
  - **A marker of its own.** A source refused for its host is a
    `gitsrc.HostRefusal` (`Marker`, `Host`; it unwraps to `ErrPrivateHost`
    or `ErrInsecure`), and every route answers it with `marker`
    (`private-host`, `insecure`) and `host` beside the sentence — the
    look-ups, an import, attach, and the acts (`imports.ActError.Host`) —
    so the dialogs stop telling it by its words (W3's open point). A
    check's recorded sentence carries none: the Source section reads the
    host from the sentence there, the one place words are still read. The
    private-host sentence names the host and `imports.allowHosts`.
  - **One click for an admin.** Where a dialog — Create a new tile →
    Import from git, Follow a git repository…, the Source section — meets
    the private-host refusal, a workspace admin gets one button, **Allow
    imports from <host>**: it reads the list, writes it with the host added
    and looks again (a look-up, a dry run, or a check). Anyone else reads
    the sentence, which says who can. No button for `insecure`: the answer
    there is the https address, and allowing a public host in the clear is
    a decision for the console, not a click past an error. The admin
    console's Imported tiles section has the list (**Private hosts imports
    may reach**: rows with Remove, a field with Add, xbind's sentence under
    it when it refuses one) and **Allow every private host** under it; `bx
    import hosts [add|remove <host>]` (admins; prints the list after).
    The Source section's click checks again at once, and a check within 30
    s of another got that one's answer (D289's sharing): a check now serves
    later requests only while `privateHosts` and the list are what they were
    when it ran — the harness's click got the refusal back before.
  - **The older routes follow the host rule** (point 4, BREAKING with a
    migration note). `GET /git/remote-info` and `POST /git/import` ask the
    source's `Reach` — rule 2, not rule 3 — after their authority and the
    dial gate, before anything is dialed or a path made: the same 502 and
    marker; under `--isolate` an https, http or git address whose host
    isn't allowed is cloned on `confine.NetInternet` (the clone's confined
    run takes a network like any other: no larger change was needed). They
    keep `http://`, `git://` and git's own redirects. An xbind without the
    imports' source keeps the host's network.
  - **What stays weak, said rather than fixed.** Without `--isolate` a name
    is resolved once by xbind and again by git (D293's weaker mode). A name
    allowed for its **addresses** (a range entry) is likewise checked
    before git runs, and git — on the host's network, under `--isolate`
    too — resolves it again: a name whose answer changes in between reaches
    what it then names. An allowed **name** is trusted whatever it resolves
    to: that is the admin's word and the point of the list. Pinning git's
    connection to the checked addresses (curl's `http.curloptResolve`) was
    not done: it covers https and http only, not git:// or ssh, and the
    run's argv is where the sign-ins (built beside this) land at the merge.
  - Rejected: entries with a port (more to explain; a port says nothing
    about whose host it is); a name matching the names under it; a CIDR
    entry matching a name with any address inside; letting `privateHosts`
    take http from public hosts; a button for the insecure refusal; a
    per-tile list (a host is the workspace's network, not a tile's);
    showing the list to every reader of the settings.

- **D296 — Sign-ins for private repositories: a token over https or an ssh
  key xbind makes, post-quantum where both ends take it, kept sealed and
  handed to git at the one place a run starts** (2026-12-07; the owner's
  answers to the round's questions, spec-2.md; builder page
  `docs/imported-tiles.md` §Private repositories, wire
  `docs/protocol/imports.md` §Sign-ins).
  - **The owner's words.** "'Private repositories use the server's own SSH
    key' -> also seems right, but allowing GH PATs (and/or similar
    mechanisms, but I think let's allow user/pass where PAT can be
    supplied should be supported) somehow, per workspace/tile would be
    nice; For workspace ssh keys default to some PQ keys, NSA recently
    released guidance that EC keys should no longer be supported secure."
  - **The facts it rests on** (checked 2026-12-07). The NSA's December 2026
    advisory no longer approves EdDSA or curves other than P-384/P-521; its
    interim list is RSA ≥ 3072 and ECDSA P-384, its target ML-DSA. OpenSSH
    10.6 has `ssh-mldsa44-ed25519`, on by default; this machine's ssh is
    10.6p1, the sandbox image's 10.2p1 (T4 raises it). A host says which
    key types it accepts in `server-sig-algs`; codeberg.org lists the hybrid
    (twice in one handshake), github.com and bitbucket.org list no
    post-quantum type, gitlab.com lists plain `ssh-mldsa-44/65/87` (another
    draft, not the hybrid). github.com, offered a key of a type it doesn't
    list, stops answering — so such a key is never offered.
  - **Two kinds, three scopes.** `token` (user name + token or password;
    "" is sent as `git`) and `ssh` (a key pair xbind makes). Workspace (an
    admin's: host and optional path prefix, whole segments, longest wins —
    so anyone who may import a tile imports from what it reaches, which the
    docs and the UI say), tile (whoever may change its import settings: its
    own runs, its host only; one per kind, the newest takes the place) and
    draft (whoever may import a tile, before it exists; its maker's alone,
    by id; `create`/`attach`/`settings` make it the tile's; an hour
    otherwise, swept when the store is touched). Authorisation reuses
    `mayImport`, `MayManageImport` and `IsAdmin`; a tile's credential, a
    workspace agent (`dNo`) and a read-only session never make, read or
    remove one; the admin tile's frame stands in for its person.
  - **One place decides, from the address dialed.** Who a run is for
    travels in its context (`gitsrc.WithScope`), never the secret;
    `Remote.git` asks `Remote.SignIns.Use(scope, url)` once, where a run
    that talks to a remote starts, and checks the answer again (kind fits
    the scheme, host equals the host dialed). The rule: the draft or tile
    sign-in named when host and kind fit, else the workspace's longest
    prefix, else none — https anonymous, ssh with the account's `~/.ssh`
    exactly as before. Never over http or git://, never to another host,
    never after a redirect (the helper is scoped to the host; verified by
    a test that forces git to follow one).
  - **How git gets it.** A token: `credential.https://<host>.helper` (after
    the `credential.helper=` reset) printing two environment variables of
    that run with printf; argv names the variables only. What git prints
    is scrubbed of the token, %-encoded and base64 forms (an echoed
    Authorization header) before anything reads it. A key: written with
    the trusted host keys into a 0700 directory of its own under xbind's
    runtime scratch (beside the sandboxes' launch directory, memory-backed;
    0600 files, O_EXCL, no link followed), bound read-only into the
    sandbox under `--isolate`, removed after the run; the directory's
    parent is emptied at boot by one removal. ssh reads no config (`-F
    /dev/null`), offers that key alone, trusts those host keys alone, asks
    no agent. Under isolation the run's environment, the token in it,
    reaches the sandbox's init through the launch's spec file (0600, in
    xbind's private launch directory, removed when the run ends) — the
    same path every sandboxed run's environment takes.
  - **Post-quantum by default.** Making a key asks, confined, `ssh -Q key`
    and one handshake that offers no authentication (`server-sig-algs`,
    every occurrence, the exact name between commas), after scanning the
    host's keys (`ssh-keyscan`, every type, each line checked and written
    again). Both yes: `mldsa44-ed25519`; else RSA 4096 with why. The
    tile's own daily check asks an RSA key's host again, at most once a
    day per host, and the list says when it can be replaced.
  - **Storage and the vault.** Metadata in `data/imports/signins.json`
    (0600), secrets in a `vault.SealedMap` beside it (label
    `imports/signins`). Sealed or locked: lists work, making is refused, a
    run that needs one fails before it dials with the store's sentence —
    for an imported tile no failure of the source (no failed check, no
    alert, no growing back-off; `state.fetch.error`, a look within the
    hour). Every make, remove, attach, drop and use is in the audit log
    without the secret. Bounds: a token 4096 bytes, one line, no control
    character; a user name 256, no ":"; 200 workspace sign-ins, 20 drafts
    a person.
  - **Rejected.** A per-person token in the source's address (it would sit
    in records, logs and every reader's view, and D288 refuses a credential
    in an address already). A credential in argv (`-c http.extraHeader`,
    a URL with userinfo: every process on the host reads argv). Pinned
    host keys for the large hosts shipped with xbind (they rotate; the scan
    plus a person's comparison, and re-trust by naming the fingerprints, is
    what a host's own page asks of anyone). Hand-rolled key generation or
    signing in Go (ssh-keygen, confined, is what the host's own ssh
    accepts; xbind computes fingerprints only, a SHA-256 of the blob).
  - **Left open.** xbind has no move of a tile (a renamed directory is a
    new tile), so a tile's sign-in, keyed by path like its record and its
    state, has nothing to follow (`TileMoved` exists for one); a tile's
    sign-in goes when its import ends — stop following, or a tile made at
    its path — and a deleted tile's waits for that, unused. A creation at
    a removed import's path that is then refused puts the record back
    without the sign-in. A source can't change host today (attach refuses
    an imported tile), so `TileHost` has no caller yet.

- **D297 — Imported tiles' sources follow Go's module semantics: one
  short form in the field, the host asked where its repository ends, a
  repository that moved followed hop by hop** (2026-12-07; the owner's
  answers to round 1, spec-2 §D297; builder page `docs/imported-tiles.md`
  §Importing one and §Which hosts, wire `docs/protocol/imports.md`). The
  owner, on "two kinds of host are no longer imported from": *"I'd follow
  go-mod semantics and allow git/https .. .git paste on frontend that is
  normalised into gomod-ish path on frontend"*.
  - **One canonical form, `host/path[/folder][@ref]`, in the field.**
    `web/import-canonical.js` `canonicalSource` (re-exported by
    `import-model.js`) is Parse's canonical spec written in JS: a pasted
    `https://` or `git://` address, with or without `.git`, a trailing
    slash, `www.` on a known host, an upper-case host, becomes the text
    xbind records; known hosts drop `.git`, elsewhere `.git` or `//` stays
    where the repository ends. The create dialog and Follow a git
    repository… shape their field on a paste at once and when typing
    pauses (`Lookup`'s `shape` hook — never per key), the caret kept, the
    hint line saying `Shown the short way: …`, and the look-up asks for
    the short form. Left as typed: ssh and scp addresses, `http://`,
    browser addresses (xbind finds their branch and folder), anything with
    a query, a credential, a bracketed IPv6 host or a `git://` port (the
    daemon's, not https's), anything Parse refuses — xbind answers those
    with its own sentence. Go and JS are held to one table
    (`internal/gitsrc/testdata/canonical.json`): the Go test proves Parse
    reads every short form exactly as it reads what was typed (same
    repositories, folders, specs, ref), the JS test that the function
    answers the table and that a short form is a fixed point. Writing the
    table found a latent fault of D288's spec rule: a folder that starts
    like a page of its host (`github.com/acme/tiles//tree/x`), one holding
    a `.git` of its own, or a known host's path that isn't owner/repo was
    written without its `//` and read back as something else; the rule
    now keeps `//` there (`TestSpecReadsBack`). Two calls beyond the brief:
    an unmarked https path on an unknown host is shortened too — only its
    scheme, trailing slash and host case go, which Parse reads the same
    way (the table proves it) — rather than left alone; and a `git://`
    address becomes the https one (as spec-2 says) with a **Keep git://**
    button on the line, because the field would otherwise make a git://
    source on a host an admin allows impossible to type; the line
    is shown on every rewrite, not only the first, since it carries that
    way back. There was no third source field ("Change…" of the Source
    section changes what an import follows, by a select).
  - **Where the repository ends is asked as `go get` asks**
    (`internal/gitsrc/discover.go`). For a path on a host that isn't a
    known one, typed without `.git` or `//` (`Candidate.discover`),
    Resolve first reads `https://<path>?go-get=1` by Go's own rules,
    ported from `cmd/go/internal/vcs`: the tags before `</head>`/`<body>`,
    read leniently; 3 or 4 fields (Go 1.25's subdirectory); one tag whose
    prefix is the path or its leading whole segments; a shorter prefix
    confirmed by its own page (Go's guard against `uni.edu/bob` speaking
    for `uni.edu`); a subdirectory without a leading `/` or `-`; XML
    prologs in UTF-8 or ASCII only, as Go. Then xbind's own: `mod` is
    ignored, the vcs must be git, the repository an `https://` address
    Parse reads as one repository, on a host `reach` lets imports reach.
    The source's spec is the path as typed (a vanity path stays what
    people read), its `url` the repository's, its folder the
    subdirectory and the rest. Any failure — no page, no tag, another
    path's tag, a slow or huge page, a hop of its redirects that isn't
    https or isn't a host xbind may dial — is no answer: the probes run
    as before (discovery widens and shortens, it never fails a look-up
    that worked before). The exception is a page that names a repository
    on a host imports may not reach: that is the answer, `The page at X
    names its repository at Y, which is not a host imports may reach. …`
    (`ErrPrivateHost` kept, so the dialogs' admin line and the allow
    list's marker find it). A discovered repository git then can't read is
    reported as git's failure, not probed around: the page was the host's
    word. It counts as part of the one dial its look-up already is.
  - **xbind's own requests** (`internal/gitsrc/web.go`): the page and a
    move's hops are not git's, so they get a client of their own — no
    proxy from the environment, no cookie jar, no credential, no redirect
    followed by the client (each hop is judged by its caller), at most
    1 MiB read, 10 s, 64 KiB of headers. Every connection is judged
    twice: the host's name and every address it resolves to before
    anything is dialed, then the address the socket actually connects to
    in the dialer's `Control`. The judge is one seam, `Remote.mayDial(host,
    addrs)` — today "private hosts allowed, or every address public" —
    whose body the allow list's `hostAllowed` (built beside this, round
    2) replaces at the merge. Rejected: `internal/webfetch`'s `Fetcher` —
    its `Fetch` turns a body into text
    and its address rule is the workspace agent's (public addresses only,
    the host's own refused, no notion of an allowed name), and its `Dial`
    judges an address without the name an allow list is about.
  - **A repository that moved is followed by xbind, hop by hop**
    (`internal/gitsrc/moved.go`). git's `http.followRedirects` stays
    false: D293 turned it off because a far end could aim the daemon at
    an internal host and git would print its error page. When a run
    reports a redirect, xbind asks what git asked, `GET
    <url>/info/refs?service=git-upload-pack`, itself, reads the status
    and `Location` and never the body, and takes the address in front of
    `/info/refs?service=git-upload-pack` (git's own rule for a redirect it
    follows; any other shape is "isn't a git repository's"), which Parse
    must read as one repository. At most 5 hops; each over https — an
    `http://` address may stay `http://` on its own host, which is no less
    safe than what was typed (round 2 admits such a source only on an
    allowed host); each host through `reach`; none twice. Then git runs
    again on the final address, redirects still off. `talk` is the one
    place every run that talks to a remote goes through (`lsRemote` and
    `fetch`: the probes, Resolve, Heads — the daily check of a renamed
    repository works — Fetch, Publishes, pins), and an operation
    (`withMoves`) follows once for all its runs. Not a cache across
    operations: the next operation asks again, so a redirect that changes,
    or a host rule an admin changes, is seen at once. The record keeps the
    address typed; `Resolved.MovedTo`/`Heads.MovedTo` say where it answers
    now, which the resolve answer and the import's item (`movedTo`, from
    `state.movedTo`, the last check's word) carry, and the Source section
    (a quiet line under Repository), the dialogs' card and `bx import
    status` say. D293's one retry with `.git` is a case of this: a move
    that only puts `.git` on the address on the same host records the
    source by that name, as before, and is not called a move. What can't
    be followed keeps the redirect's sentence with why (more than 5 hops;
    a hop over http or another scheme; a hop into this server's network,
    in the host rule's own words; a circle; a `Location` of another
    shape; a host that doesn't redirect xbind's own request). The final
    address is what the run is handed (`run.net`), so the sign-ins' rule
    (round 2) that a sign-in goes only to the host it was made for is
    judged where git is started, against the address actually dialed;
    xbind's own hop requests carry no credential at all. Rejected:
    `followRedirects=initial` (git would follow where the far end says,
    unjudged); following in Resolve alone (the daily check of a renamed
    repository would fail).
  - **Hosts that serve plain files stay refused — unlike Go.** `go get`
    fetches from a "dumb" HTTP git host; xbind doesn't, because git
    checks nothing of what such a host sends (no `fsck`), which is how a
    tree other than the one the dialog showed got in during the review
    (D293). Its sentence no longer says "https or ssh" — an ssh key is the
    server admin's to give — but to import from an address a git server
    answers for, or to ask whoever runs the host. Other things Go does
    that xbind doesn't: insecure schemes on request (`GOINSECURE`) are
    the allow list of hosts instead (round 2); `mod` (a module proxy isn't
    a repository); vcs other than git.
