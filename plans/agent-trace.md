# "Diagnose context": the agent trace and its debugger — design record

> Status: live — phase 0 (the contract) built 2026-12-16 on branch
> `nx/trace-spec`; phases 1 to 6 to come. The builder-facing contract is
> docs/protocol/trace.md (the trajectory model, its truth per source, the
> read interface and its three transports) and the kit's model layer in
> `web/trace/` (served as `/vendor/trace/…`, kit revision 1). The study
> this follows — what exists today with file:line, and the design — is
> `~/buxon-keep/2026-12-16/agent-debugger/findings.md`.

The owner's request (2026-12-16, verbatim): "All Agent UIs (ideally also
including ACP as much as possible), since this is about the most important
thing to get right for building Agents, build a deep diagnostic agent
context UI, where right click (on chat name/project/tab/some-relevant-ux-element)->menu->diagnose
context pulls up a very sophisticated agent context debug screen, viewable
as a graph (showing context / tool / etc compactions, summarisations),
showing raw system prompts, tool prompts, ability to show at each message
how each llm request looked like, ability to request an llm to summarise
the graph and provide some overview high level graph of how a given
trajectory progressed - the idea is to give humans the ability to asses
agent trajectory, spot issues in it, and see why a given issue may have
happened (lets throw in a 'ask why this agent did this thing at this
message' llm tool which can then point eg at some sentence in some system
prompt), use creative visualisation methods, including 3d etc; lazy load
the debugger, it's likely to be quite massive codebase itself".

His clarification (verbatim): "context debugger - as other agent stuff,
shared codebase but eg for AgTT still modifiable".

What the study found first: today no LLM request of any agent can be shown
exactly as it was sent. Our engine builds a request's body in memory and
drops it (a re-assembly would drift in 14 ways: the build's prompt text,
live state, notes, tool lists, later compactions); the connector holds a
coding agent's bodies in memory only; a coding agent on its own sign-in is
never visible to xbind. So capture comes first, and the model says, field
by field, how true each thing it shows is.

## Decisions

- **D354 — The trajectory model, its truth per source, and capture**
  (2026-12-16; the owner's request above; the study's §2.1–2.2).
  - **What.** One model of an agent's work for every kind of agent: a
    trajectory of **calls** (one per request body: sending the same body
    again — a transport retry, a connector hold — is an attempt of the same
    call; a resend with another body is a new call that names the first),
    **parts** (content-addressed by the SHA-256 of their bytes as sent: a
    section of the system prompt, a tool's definition, a message, a tool
    result, an image — one part however many requests carry it, with its
    kind and where it came from), **steps** (compactions with what they
    masked and folded and the call that wrote the summary, tool calls,
    events: approvals and how long they waited, questions, steers, cancels,
    errors, retries, holds, mode and model switches, turn ends, sub-runs and
    sub-agent sessions begun), **runs** and **sessions**. A call's request
    is its **recipe**: part entries and literal entries whose bytes,
    concatenated in order, are the body sent — by construction, not by
    encoding again. Every field carries a **truth per source**: exact (the
    bytes sent, recorded when sent), reconstructed (a request of a run from
    before capture, re-assembled, with its drift listed), inferred
    (derived by a rule: a request prefix that shrank is a harness's
    compaction), estimated (a part's tokens), as xbind saw it over ACP, or
    unknown — four columns: our engine with capture, our engine before it,
    a coding agent through the workspace's LLM connector, the event log
    alone. One **read interface** serves it — `head`, `calls` (a columnar
    index: 5,000 calls in about 250 KB), `call`, `parts` (by hash, text
    ranged), `body` (bytes ranged), `steps`, `search`, `findings`,
    `analyses` — with the same request and answer shapes on three
    transports: an agent template instance's own routes
    (`/runs/{id}/trace/…`), xbind's for tile agent sessions and their
    history (`/api/xbin/term/sessions/<id>/trace/…`,
    `/api/xbin/agent/history/<id>/trace/…`), and ACP methods `_xbin/trace/*`
    between xbind and xbin Agent's process (advertised as
    `_meta.trace: {v: 1}` in its `initialize` result). Every answer stays
    under 1 MiB of JSON on every transport. The shapes are one table
    (`web/trace/model/shapes.js`) from which the protocol page's tables, the
    kit's typedefs and `sdk/acp/testdata/trace/shapes.json` are generated
    and held equal by a test.
  - **Capture.** Our engine (AgTT, the workspace agent, xbin Agent) records
    each call's recipe over content-addressed chunks in the run's own
    database, beside the attempts, timings, cached tokens and response id,
    and compactions record the ids they masked and folded (the study's
    §2.2: new tables an older binary ignores; about 1–2 MB of rows for
    5,000 calls instead of a gigabyte of bodies). xbin Agent serves its
    trace over ACP; an ended session's is read by the sealed binary started
    read-only in the session's sandbox (D78: nothing runs as xbind on the
    person's home). For coding agents whose model calls go through the
    workspace's LLM connector, the connector records the client's bytes and
    the bytes it sent on, as recipes, attributed to the session (its key
    minted after its id). Other sessions: the event log only, said as such.
  - **Why.** "How each LLM request looked" must be the bytes that were
    sent, or the debugger shows a story; and every agent UI the person uses
    must open the same debugger, so the model has to hold an exact engine
    request and a Claude Code session on its own sign-in alike — saying
    plainly which is which. Content addressing makes exactness cheap
    (requests share their prefixes element by element) and lets the views
    draw a part once across thousands of calls. One interface on three
    transports keeps the kit unaware of where a trajectory lives.
  - **Rejected.** Re-assembling requests from today's rows (the 14 drifts;
    kept only as the "reconstructed" truth of runs from before capture).
    Storing bodies whole (about 1 GB for 5,000 calls). Exporting the
    engine's journal over ACP events (`_xbin` frames to the client): a
    pull over methods pages better and adds no event kinds. One node per
    attempt (the study's first sketch): an attempt sends the same body, so
    it is a field of its call, and "the body equals the recipe" holds per
    call.
  - **Defaults the owner has not confirmed (mine, from the study's §4):**
    - capture is **always on for our own engine** — the person's own data,
      in the same database, kept and deleted with the run; a per-run cap
      (256 MiB suggested) past which the oldest calls become
      "reconstructed";
    - for **other coding agents served by the workspace's LLM connector**,
      capture is **on by default**, with a per-person preference ("Keep my
      agent sessions' model requests for Diagnose context", web and app)
      and a workspace policy switch; **sealed per person** (a key derived
      from the vault), **kept and deleted with the session's history**
      (the newest 20 per person and tile; 64 MiB per session suggested),
      and **never readable by admins** — the admin pass into sessions does
      not extend to captures, and who may see a session's live events is
      never the rule. The history files are sealed in the same batch.
      Capture there makes `docs/llm.md`'s "only counts are kept" untrue:
      the phase that captures rewrites it (the connector keeps no bodies
      of its own; a session's requests are kept with that session, for its
      person, sealed, and deleted with it).

- **D355 — The debugger kit: one shared codebase, three hosts, opened from
  every agent UI** (2026-12-16; the owner's clarification: "context
  debugger - as other agent stuff, shared codebase but eg for AgTT still
  modifiable"; the study's §2.0, §2.3, §2.6).
  - **What.** The debugger is a kit xbind serves, as the chat kit is
    (D224): `web/trace/` served as `/vendor/trace/…`, three layers — the
    model (pure: the shapes, the sources, reducers, diff, attribution,
    detectors, citation checks), the views (lit, our own canvas and
    WebGL2), the element — with a revision `TRACE` in `/vendor/trace/rev.js`
    that only grows. Three **hosts** use it: xbind's chrome for tile agent
    sessions of every provider (`/vendor/trace/open.js` mounts it over the
    page; a page `/xbin/trace#…` for deep links); an agent template
    instance's own `debug/` page, opened with `xbin.window({path:'debug'})`
    so builder code runs with the tile's own identity, never in chrome;
    the sealed workspace agent's same page. Each hands
    `createDebugger({el, source, host, extensions})` a `TraceSource` — the
    read interface over its transport — a `DbgCtx` (who reads, how to open
    a ref in the host) and its extensions. **What a builder changes without
    forking** (AgTT "still modifiable"): views added or replacing the kit's
    by id, detectors (`x.<name>`), node kinds of its own journal
    (`x.<name>`, a theme token for colour), provenance resolvers, menu
    items, and a wrapped source adding fields from its own tables — all as
    data, in the template's own tree (`debug/`, `model/debug-menu.js`),
    guarded on `NEEDS.trace` like its pages' guard on the chat kit: an
    instance newer than its xbind says which xbind it needs; one from
    before the debugger shows no entry until its template update is
    merged, and its backend's 404 on `…/trace/head` says so. **Where it
    opens:** "Diagnose context" in every agent UI's menus — AgTT's
    conversation rows, top bar, projects and workflows; the chat kit's
    sub-agent cards and a message's "Inspect request" and "Why?" (kit
    revision 8, every host at once); the workspace agent's dock and page;
    a new right-click on the tile window's Agent tab, the launcher's recent
    sessions and job runs — plus Ctrl/⌘+Shift+D and deep links.
  - **Why.** The chat kit's pattern is the owner's standing rule for agent
    code: one implementation, hosts that differ only in wiring, and AgTT
    instances (forks in workspaces) that stay editable. A shared kit with
    extension points as data is what "shared codebase but still
    modifiable" means: the kit's code stays xbind's and grows by
    revision, the instance's additions live in its own tree and survive
    template updates (D72).
  - **Rejected.** A debugger in the shell (scaffold code: it reaches
    workspaces only through a scaffold update). Builder code mounted in
    chrome (an instance's code would run as the person). A fork of the kit
    per host. A third-party graph or 3D library (below).
  - **Defaults the owner has not confirmed (mine):**
    - **no third-party graph or 3D library**: our own small WebGL2
      renderer (instanced quads and lines, a text atlas) and our own force
      layout in a module worker; each 3D view has a 2D fallback, the
      default under reduced motion or without WebGL2. (Rejected for now:
      vendoring OGL or three.js; their sizes were not verified.)
    - **iOS** gets "Diagnose context" in every native agent menu, a
      compact native sheet (the truth chip, totals, the context-size
      curve with compactions, findings, the latest overview's phases) and
      "Why?" on a message with its cited ranges; the full debugger opens as
      a web view. The graph and 3D views are web only.
  - **Phase 0 (this branch):** the contract only — `rev.js` (`TRACE = 1`),
    `model/shapes.js` (the table), `model/schema.js` (the typedefs),
    `model/validate.js`, `model/sha256.js`, `model/synth.js` (a synthetic
    source serving the whole interface, up to 5,000 calls and more, with
    seeded scenarios and their ground truth), and `kit.js` (the extension
    points' typedefs, `checkExt`; `createDebugger` throws "not built yet").

- **D356 — The analyst: a class of our own engine, and citations the host
  verifies** (2026-12-16; the owner's request: "request an llm to summarise
  the graph … 'ask why this agent did this thing at this message' llm tool
  which can then point eg at some sentence in some system prompt"; the
  study's §2.4).
  - **What.** Two analyses: **overview** ("Summarise this trajectory":
    phases with their call ranges and kinds — explore, implement, verify,
    detour, stuck, recover, wait — how they led on, the decisions taken,
    the problems, each citing the request), written map-reduce over
    windows of calls by sub-runs; and **why** ("Ask why the agent did
    this here": claims about a call, a tool call or a sentence of an
    answer, each citing the request exactly as it was at that point). A
    citation is a part's hash, a range of its text in UTF-16 units (bytes
    beside) and the words quoted. **The host verifies every citation**:
    the text at the range must equal the quote, whitespace runs as one
    space; else the quote is looked for in the part, then in the whole
    request, and the range moved when it occurs exactly once; else the
    citation is rejected and the analyst gets **one** repair round. A
    claim left without a verified citation is shown as "not supported by
    the request"; the kit checks again on display. Analyses run as an
    engine class, `analyst`, with read-only trajectory tools only (no
    files, sandbox, web), as a run of origin `analysis` hidden from lists
    and excluded from the trajectory it analyses: in the AgTT or
    workspace-agent engine for its own conversations (builders may change
    its prompt and tools); for xbind's tile agent sessions, xbind starts the
    sealed xbin Agent as a hidden analysis session (network none, no tile
    API, not holding the tile, D344) whose only tools are door tools served
    by xbind as the person (D343), reading only the target. The model is
    the person's pick, defaulting to the workspace's agent model, on the
    asker's quota; anyone who may read a trajectory may read its analyses,
    starting one is a participant's.
  - **Why.** A model's explanation is only worth showing when it points at
    words that were really in front of the model; verification by the host,
    not the model, makes "points at some sentence in some system prompt"
    true or visibly false. Running it as our own engine's class keeps it
    alive past a closed tab, gives it map-reduce sub-runs and an audit
    trail, and makes its own trajectory debuggable with the same tool.
  - **Rejected.** A browser tool loop like the editor's assistant (dies
    with the tab, no audit; kept as a prototype path). Trusting the
    model's offsets. Free-text answers without citations.
  - **Default the owner has not confirmed (mine):** the analyst as a class
    of our own engine, as above — not a browser loop, and not a new model
    call path in xbind (xbind makes no model calls of its own; it starts
    the sealed engine).
  - **Stage B, as built (2026-12-17): the analyst of tile agent
    sessions.** xbind serves the two analyses for the Agent tab's sessions
    — xbin Agent's, and the connector's captures — beside the trace
    routes. *Admission once:* at the start, with the asker's principal, by
    the trace's own gate, as themselves; the source the gate gives is held
    as the binding for the analysis's lifetime. *The hidden session:* xbin
    Agent's program in analyst mode (`XBIN_AGENT_MODE=analyst`, set only by
    xbind), in a sandbox with nothing of the workspace, network none but
    the LLM door, a key metered to the asker, its conversation in memory;
    it is never a Session (no list, history, hold, notice or session
    limit sees it); 3 per person, 2 per session, 8 per workspace, 15
    minutes. *The door:* its only tools are the analyst's, marked
    `Analysis`, offered only to that session (by the analysis id and the
    session id xbind put on it) while it runs, and it is offered nothing
    else; no argument names a target. *The check:* emit, verify, one
    repair round — in xbind. *Where kept:* xbin Agent's by the session's
    own program in its database (so as trustworthy as that database, like
    the trace itself); a captured session's sealed beside its capture
    under its person's key. *Ends:* written, stopped, the time limit, the
    ceiling, its person signed out, disabled or deleted, the vault sealed
    — each drops the binding, the tools answer nothing, and the analysis
    says why. A session with an event log alone answers `unsupported`:
    there is no request to cite.
    *Why:* nothing of a person's is read or written as xbind; the
    capture's access rule is unchanged; no credential a session holds
    reaches it; the result never passes through the hidden session's own
    storage. *Rejected:* running it in the target's live process (no
    ended sessions; the check would sit in the target's storage); a full
    Session with a hidden flag (every list, limit, hold and notice would
    have to learn to skip it); the hidden session in the target's sandbox
    and home (a reader of model output beside the person's files; sealed
    captures' plaintext in the home); xbind keeping xbin Agent's analyses
    (xbind holding a person's data); windows by sub-runs (the hidden
    session is one run: a long session pages its index); a summary of an
    event log. *Defaults (mine, unconfirmed):* ended analyses answered
    from memory for 10 minutes; budgets — why 16 calls / 600k tokens,
    overview 20 / 800k, or 30 / 1.2M past 60 calls; 20 kept per session;
    the hidden session's own trajectory is kept nowhere (`run` is empty,
    so unlike an agent-template analysis it cannot itself be debugged).

- **D366 — The prompt cache, call by call: cached, new input, breaks and
  misses; the token axis zoomable; a Why shows its element** (2026-12-18;
  the owner's words: "Show Cached part of the conversation, show new
  input&cache miss, add vertical stretch/zoom controls (incl
  shift+scroll etc.); […] In Why explainer - 1. Show the contents of the
  element that the why is on". He had looked at the cached prefix — a
  2–3 px bar on a column's edge — and could not see what was cached.)
  - **What.** The terms, once (`web/trace/model/cache.js`, kit revision
    4): *cached* the provider's count (null not known, never zero); *new
    input* `in − cached`; *could have been cached* the prefix the
    conversation's call before (same run and purpose) sent unchanged, the
    two recipes compared entry by entry — an estimate; a *cache break* the
    prefix changed at a part with more than the slack after it (everything
    after it is new input by necessity); a *cache miss* the prefix
    unchanged and the provider read ≥2,048 tokens and ≥25% less than it
    could — its likely cause said as likely: the gap when longer than five
    minutes (as the gap, not a provider's rule), a wire or upstream change,
    caching off (nothing read on ≥90% of ≥4 calls), else not known. Two
    depths: the call index alone gives every call a row (no read); two
    recipes are read only for a *drop* (read much less than the smaller of
    the two prompts), at most 200 in the background after the first paint,
    or for a call a view shows; a drop right after a compaction is the
    compaction's break, named without a read. The graph draws it over the
    whole width of every column at every zoom: the cached part muted and
    hatched under a line, the new input at full colour, a miss's span in
    caution stripes of the warn colour, what a break sent again in the
    danger colour's, a mark with words above the column (● miss, ◆ break,
    ○ being read) that selects the call or the part where it broke. The
    head says new input and missed tokens; the Tokens tab the verdict;
    the Parts list where the cache ends and a word per entry. The token
    axis gets its own scale (buttons, Shift+wheel around the pointer, keys,
    a drag on the axis); the stacked panes' split drags on a phone. The
    Analyses view shows the element a Why is about (a part's words, a
    message, a tool call and its result, a call's answer), and a failed
    analysis says its failure once, in its detail, with Ask again.
  - **Why.** A cost the person cannot see is a cost nobody fixes: a break
    (a note rewritten into the system prompt) is the builder's to fix, a
    miss the provider's or the timing's — different colours, different
    words. Index first, recipes for the few that need them, keeps the
    5,000-call budgets.
  - **Rejected.** A bar on a column's edge (what the owner could not see).
    Reading every call's recipe up front. Calling a pause past five
    minutes "the TTL" as fact. Shift+wheel kept as a sideways pan (the
    owner asked for it by name; drag, the minimap and a trackpad's sideways
    scroll pan). A new colour outside the theme's tokens.
  - **Defaults the owner has not confirmed (mine):** the thresholds above
    (detect/thresholds.js, each with its reason); misses after a long gap
    are findings of severity info, the others warn; the synthetic world's
    provider reads the last message's text (it reads by prefix bytes).

- **D373 — A part that keeps breaking the prompt cache is a finding**
  (2026-12-18; the coordinator, after the first real conversation: the
  workspace agent's coordination section, 4.8k tokens into its prompt and
  rewritten before every call, cost 31k tokens of 85k — and the debugger
  said nothing by itself).
  - **What.** `cache-break-repeat`: in one conversation (run and purpose),
    the same part — its kind and provenance — broke the cache (the
    ledger's verdicts, provider's order, bounded by its count) on ≥2
    calls; quiet for the conversation's own tail (a change in the call
    before's last message), a compaction, a model switch. It says the
    calls, the tokens sent again and their share of the conversation's
    input; warn from 10%, bad from 30%; placed at the first break.
    Synth plants the pattern only by name (`cacheChurn`, opt-in), so the
    default trajectories, golden.json and the passes reading them stay.
  - **Why.** cache-collapse wants a stable prefix before a collapse; a part
    rewritten on every call never leaves one, so the costliest pattern had
    no finding. Twice in one conversation is a property of how the prompt
    is built, not an edit.
  - **Rejected.** Loosening cache-collapse (its rule names one collapse
    after stability; this is a different claim). Counting the tail's
    changes (the reminder is expected to change). A default scenario (it
    would move every default trajectory's numbers for no new truth).

## The phases (the study's §3), and what each must keep

| Phase | Holds | Must keep |
|---|---|---|
| **P0** (this branch) | the protocol page, the table, typedefs, validator, SHA-256, the synthetic source, golden fixtures, these decisions | — |
| **P1** | engine capture (recipe, sections with provenance, attempts, cached tokens, response id, compaction ids, non-turn calls); AgTT's `/runs/{id}/trace/…` routes and their API.md rows; tile mode's `_xbin/trace/*`; xbind's relay and the read-only trace mode for ended sessions | the shapes of docs/protocol/trace.md, tested against `sdk/acp/testdata/trace/shapes.json` and `golden.json`; the recipe's bytes are the body (`TestTraceRecipeEqualsBytesSent`); the routes move from the page's tables into route blocks and `openapi.go` as they mount; verify the agent host's ACP frame path carries 1 MiB frames |
| **P2** | the session id before its key; connector capture, sealed; the preference and the policy; history sealing; the privacy docs | `docs/llm.md`'s and `internal/llm/llm.go`'s statements rewritten in the same change; no admin pass into captures |
| **P3** | the kit's views (graph, inspector, prompts, findings, overview), its sources, the three hosts' wiring, every web entry, chat kit revision 8 | `TRACE` grows; the template's `NEEDS.trace` guard; budgets (the index served ≤ 200 ms, interactive ≤ 1 s for 5,000 calls); tested on `synth.js` |
| **P4** | the analyst class, its tools, the citation verifier, the overview view | the citation rules above; the golden's analyses as fixtures |
| **P5** | the 3D volume, the influence map, the state path; keyboard | a 2D fallback each; the theme's tokens for every colour |
| **P6** | iOS: entries, the compact sheet, "Why?", the preference | parity with the web's words; the full debugger as a web view |

## What phase 0 changed from the study, to make the contract consistent

- **A call is one body.** The study had a call node "per attempt, grouped
  by logical call" and also an `attempts` list on it; the contract keeps
  one call per body with its attempts inside, and a resend with another
  body is a new call with `retryOf`.
- **Every read takes one request object** (`calls({from, limit, fields})`,
  `parts({hashes, offset, limit})`, `body({n, offset, limit, wire})`, …),
  the same object as the ACP params and the HTTP query, instead of the
  study's positional arguments. `findings` and `analysis` (read one) join
  `analyses` and `analyse` as reads of every source; ACP carries no
  analyses (xbind keeps a tile session's own).
- **Parts are bytes as sent, with an `enc`**: `str` (a JSON string's inside:
  its text is them unescaped), `json`, `text` (seen over ACP), `b64` (an
  image, its file in `blob`) — so the hash is of what was sent and a
  citation's range is in what the model read. The recipe has literal
  entries for the JSON around parts.
- **Provenance is one shape** with a `kind` and the fields each kind has,
  instead of free-form records.
- **Kinds added:** parts `msg.calls` (an assistant message's tool calls)
  and `reasoning.text`; steps `msg`, `usage` (an agent's reported context,
  the curve of an event-log-only trajectory), `cap`, `switch`, `spawn`,
  `deliver`, `memory` (a note written: the cache-killer); compaction
  reasons `overflow` and `inferred`; compactions gain `stubs`, `before`,
  `after`; edges gain `retries`. The study's `session.runsOn` became
  `tile`, with `llm`, `title`, `status` and `history` beside it.
- **`Head`** is spelled out (the study had none), with `caps`, `totals`,
  `limits`, `rev` for watching, and `notes` for what the trajectory cannot
  show. The protocol's version (`Head.v`) is separate from the kit's
  revision.
- **Fixtures shared by Go, node and Swift** live beside the chat kit's,
  in `sdk/acp/testdata/trace/` (the study named no place).
- **Bounds** are numbers: 1 MiB per answer; 5,000 calls a page; 4,096
  recipe entries; 64 hashes a request (a URL's length); part text 64 Ki
  units by default, 256 Ki at most; body ranges 256 KiB by default,
  512 KiB at most; 2,000 steps; 200 hits.

## Open

- The ACP frame path through the agent host (the study's "to verify"):
  `sdk/acp`'s decoder reads lines with no cap; the MCP door caps frames at
  4 MiB (`internal/agent/host/door.go`); the ACP relay between xbind and
  the agent was not traced in phase 0. Every answer is under 1 MiB.
- Whether a cookie call from chrome to a sealed component's API is
  admitted (H3's wiring), whether codex-acp's `toolCallId` is the
  Responses `call_id` (matching connector calls to ACP tool events), and
  the third-party libraries' sizes — the study's open items, for P1–P3.
- A finding of the study outside this programme, for the owner:
  `/ws/events` may show an admin the live events of a session on an
  encrypted or real home that other paths refuse them.
