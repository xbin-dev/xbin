# Protocol: agent traces

Part of the [protocol reference](/docs/protocol.md), which holds the
conventions every route shares (authentication, tokens, headers) and the
index of these topic pages. This page: the trajectory model the "Diagnose
context" debugger draws (D354) — every node, edge and field, and how true
each field is for each kind of agent — the read interface every source of
a trajectory serves, and the three transports it travels on, with the same
shapes on all three.

> **Status: the contract of phases being built.** The shapes on this page
> and the debugger kit (`/vendor/trace/…`, D355: revision 1 its model
> layer, revision 2 the debugger itself — `createDebugger`, `<bx-trace>`,
> its sources and views, [frontend-kit.md](/docs/frontend-kit.md) §The
> debugger kit) are served by this xbind, and so are xbind's routes for tile
> agent sessions and the ACP methods ([Transports](#transports)). An agent
> template instance serves its own `/runs/{id}/trace/…` once its template
> has them (its `API.md`); an older instance's `…/trace/head` answers 404,
> which a host reads as "this agent's backend predates the debugger: update
> its template". Analyses (D356) are served by an agent template instance
> (AgTT, the workspace agent) for its own conversations, and by xbind for
> tile agent sessions — xbin Agent's and the connector's captures alike
> ([analyses on xbind's transport](#analyses-on-xbinds-transport)); kit
> revision 3 draws them.

The shapes are made from one table, `/vendor/trace/model/shapes.js`; the
tables on this page, the kit's typedefs (`/vendor/trace/model/schema.js`)
and `sdk/acp/testdata/trace/shapes.json` (for Go and Swift) are generated
from it, and a test holds them equal. `/vendor/trace/model/validate.js`
checks a value against any shape; `/vendor/trace/model/synth.js` is a
synthetic source that serves the whole interface
([Fixtures](#fixtures)).

## The trajectory

A **trajectory** is one agent's work, end to end: a run of our engine (the
agent template — AgTT, the workspace agent, xbin Agent) with its sub-runs,
or a tile agent session, live or ended. Its first read, `head`, says what
it is, what it holds in all and what its source can serve.

- **Calls.** A model call is one request body, numbered `n` = 1, 2, … in
  the order calls began, across the trajectory's runs, never renumbered.
  Sending the same body again — a transport retry, the connector holding
  it for a rate limit — is an `attempt` of the same call; a resend with
  another body (a refused reasoning replay, a moved model, a turn retried)
  is a new call whose `retryOf` names the first.
- **Parts.** A part is bytes of requests, content-addressed: `h` is the
  SHA-256 of its bytes as sent, so a system prompt section, a tool's
  definition or a tool result that a thousand requests carry is one part,
  read and drawn once. Its `kind` says what it is, its `source` where it
  came from (a constant of the build, an instruction file, an MCP server,
  a message), its `versionOf` the part it replaced from the same source.
- **The recipe.** A call's request is its recipe: part entries and literal
  entries (the JSON around the parts) whose bytes, concatenated in order,
  are the body that was sent — by construction, not by encoding again, so
  for an exact request the recipe's SHA-256 is `bodySha256`. Each entry
  carries its byte offset `at` and, for a part, its share of the
  prompt's tokens.
- **Text and bytes.** A part's `enc` says what its bytes are: `str`, the
  inside of a JSON string as sent (its text — what the model read — is
  them unescaped); `json`, a JSON value as sent (its text is them); `text`,
  plain text not as sent (seen over ACP); `b64`, base64 as sent (an image:
  no text, its file in `blob`). Text offsets are UTF-16 code units (a JS
  string's); byte offsets are into the UTF-8 bytes as sent.
- **Steps.** Everything that is not a call is a step of the timeline,
  numbered `seq` = 1, 2, …: a compaction (what it masked, what it folded,
  the summary it wrote and the call that wrote it), a tool call, or an
  event — a message, an approval and how long it waited, a question, a
  steer, a cancel, an error, a retry, a hold, a mode change, a turn's end,
  a sub-run or sub-agent session that began.
- **Runs and sessions.** An engine trajectory lists its root run and its
  sub-runs, each call and step naming its run. A sub-agent or a coding
  agent session it started is a trajectory of its own: `Head.sessions`
  lists them, and a step `spawn` with `ref` `session:<id>` links to it.
- **Refs.** A node is named `<kind>:<id>`: `call:12`, `part:<hash>`,
  `msg:<id>`, `tool:<id>`, `cmp:<id>`, `run:<id>`, `session:<id>`,
  `step:<seq>`, `analysis:<id>`, `finding:<id>` — in findings, deep links
  and the kit's selection.
- **Analyses** are trajectories too (their own runs), and never part of the
  one they analyse: a source leaves runs of origin `analysis` out.

## Truth

Every field of a node has a truth for each kind of source: a letter per
column in the shape tables below.

<!-- generated:truth (node hack/trace-docs.mjs --write) -->
| Letter | Truth | Meaning |
| --- | --- | --- |
| `x` | `exact` | what was sent or what happened, recorded when it happened |
| `r` | `reconstructed` | re-assembled afterwards from what the store holds now; the request's `drift` says how it may differ |
| `i` | `inferred` | derived by a rule from exact data (a request prefix that shrank: a compaction) |
| `e` | `estimated` | computed, not measured (a part's tokens, scaled to the provider's total) |
| `a` | `acp` | as xbind saw it over ACP: what the agent reported, true to the event log, not to the model's input |
| `-` | `unknown` | not known: absent, null or its zero value |

| Column | The source |
| --- | --- |
| engine | our engine (the agent template: AgTT, the workspace agent, xbin Agent), with capture |
| before | our engine, a call from before capture or past its retention cap |
| connector | a coding agent whose model calls go through the workspace's LLM connector, with capture |
| ACP | the event log only: a coding agent on its own sign-in, or with capture off |
<!-- /generated:truth -->

A request says its own truth (`Request.truth`) and, when reconstructed, how
it may differ from what was sent (`Request.drift`); what a trajectory as a
whole cannot show is in `Head.notes` (a coding agent on its own sign-in:
its prompt, tools and compaction are not visible to xbind). The debugger
shows each as a truth chip: "Exact: the bytes sent", "Reconstructed: may
differ in 3 ways", "As xbind saw it over ACP".

<!-- generated:drift (node hack/trace-docs.mjs --write) -->
| Code | What may differ |
| --- | --- |
| `prompt.build` | the base prompt as this build words it |
| `prompt.rewritten` | the tile prompt as it was last rewritten (MCP instructions, instruction files read again) |
| `live.now` | live blocks (the workspace, the session, the sandbox binding) as they are now |
| `notes.now` | notes as they are now |
| `skills.now` | the skills list as it is now |
| `task.flags` | the task block as it stands after later compactions |
| `mask.approx` | which messages were masked or folded, approximated from the summaries |
| `rows.rewritten` | messages a repair moved or rewrote since |
| `image.gone` | an image no longer stored |
| `reminder.now` | the reminder as the run's title and asks are now |
| `date.derived` | the date derived from the call's time |
| `tools.now` | the tool list as it is now |
| `model.cached` | the model as the run's preference read then, approximated |
| `encoding.memo` | the wire and replay choices as remembered now |
| `resend.hidden` | resends the store does not record (transport retries, a refused replay) |
| `downstream` | the connector may have rewritten the model and stream options on the way |
| `calls.missing` | calls the store never recorded (the summariser, the titler, the judge) |
| `cap.evicted` | its bytes passed the retention cap and were dropped |
| `harness.hidden` | the coding agent ran on its own sign-in: its prompt, tools and compaction are not visible to xbind |
<!-- /generated:drift -->

## The read interface

Every source serves the same reads. Each takes one request object and
answers one shape:

<!-- generated:reads (node hack/trace-docs.mjs --write) -->
| Read | Request | Answer |
| --- | --- | --- |
| `head` | (nothing) | `Head` |
| `calls` | `CallsReq` | `CallsPage` |
| `call` | `CallReq` | `Call` |
| `parts` | `PartsReq` | `PartsAnswer` |
| `body` | `BodyReq` | `BodyAnswer` |
| `steps` | `StepsReq` | `StepsPage` |
| `search` | `SearchReq` | `SearchAnswer` |
| `findings` | `FindingsReq` | `FindingsAnswer` |
| `analyses` | `AnalysesReq` | `AnalysesPage` |
| `analyse` | `AnalyseReq` | `AnalysisStarted` |
| `analysis` | `AnalysisReq` | `Analysis` |
<!-- /generated:reads -->

- **One request object.** The same object is a read's ACP params (with
  `sessionId` beside its fields), its HTTP query (arrays comma-separated;
  `hashes` as `h`) or, for `analyse`, its HTTP body — and the argument of
  the kit's `TraceSource` method of that name.
- **Paging.** A paged read takes `from` and `limit`; its answer's `next` is
  the next page's `from`, null at the end, and `total` counts the whole
  when known. A source may serve less than `limit` to keep an answer in
  bounds: read on from `next`.
- **Bounds.** No answer passes `limits.answer` bytes of JSON, on any
  transport — so no ACP frame does either. `Head.limits` holds the
  source's own bounds, never larger than these:

<!-- generated:limits (node hack/trace-docs.mjs --write) -->
| Bound | Value |
| --- | --- |
| `answer` | 1048576 |
| `calls` | 5000 |
| `recipe` | 4096 |
| `hashes` | 64 |
| `partText` | 65536 |
| `partRange` | 262144 |
| `bodyText` | 262144 |
| `bodyRange` | 524288 |
| `steps` | 2000 |
| `hits` | 200 |
| `query` | 256 |
| `findings` | 1000 |
| `analyses` | 100 |
| `question` | 4000 |
| `hints` | 64 |
| `runs` | 1000 |
| `spans` | 64 |
| `snippet` | 240 |
<!-- /generated:limits -->

- **The index budget.** For 5,000 calls the default columns of `calls` are
  at most 300,000 bytes of JSON (about 80 KB gzipped): with `head`, one
  round trip draws the whole graph.
- **Shapes only grow** (docs/compat.md rule 3). A reader ignores fields it
  does not know; a required field is always present, its zero value or
  null saying "none" or "not known" as its row says; an optional field
  (`?` after its type) may be absent.
- **Refusals** answer a `TraceError`: on HTTP with the status of its code
  (`bad_request` 400, `forbidden` 403, `not_found` 404, `gone` 410,
  `too_large` 413, `unsupported` 501 — a read this source does not serve,
  such as `body` of a trajectory known only from its event log —,
  `unavailable` 503 — a source that can't serve now: a coding agent's
  capture while the workspace's vault is sealed); over ACP
  as a JSON-RPC error whose `data` is the `TraceError` (code -32602 for
  `bad_request`, -32000 otherwise).

### head

Takes nothing. The trajectory, what it holds in all and what its source
serves; `rev` grows whenever anything in it changed, so a reader that
watches a running trajectory asks `head` again and reads on when `rev`
moved (hosts also poll on their own events: a turn's end, a usage update).

<!-- generated:shape Head (node hack/trace-docs.mjs --write) -->
#### `Head`

What a trajectory is, what it holds in all, and what its source can do — the first read.

| Field | Type | Meaning |
| --- | --- | --- |
| `v` | `int` | the protocol version: 1 |
| `id` | `str` | the trajectory's id: a run's, a live session's or a history entry's |
| `kind` | `TrajKind` | what it is |
| `title` | `str` | what it is called |
| `agent` | `Agent` | who ran it |
| `source` | `SourceKind` | what serves it |
| `truth` | `Truth` | the best truth among its requests: `exact` when any request is exact, `unknown` when it has none |
| `status` | `TrajStatus` | where it stands |
| `t0` | `int` | when it began, ms since the epoch; the `at` column of `calls` counts from here |
| `t1` | `int\|null` | when it ended; null while it runs |
| `rev` | `int` | grows whenever anything in it changed: a reader that read everything at this rev has it all |
| `caps` | `Caps` | what the source serves |
| `totals` | `Totals` | what it holds in all |
| `runs` | `Run[]` | its root run first, then its sub-runs in start order ([] when it is not an engine run) |
| `sessions` | `Session[]` | the sub-agent and harness sessions it started, each a trajectory of its own |
| `cut` | `bool` | `runs` or `sessions` stop at `limits.runs` |
| `models` | `str[]` | the models its calls asked for, in the order first asked |
| `window` | `Window\|null` | the model's window, when known |
| `notes` | `Drift[]` | what the trajectory as a whole cannot show, and why |
| `limits` | `Limits` | the bounds this source keeps |
<!-- /generated:shape Head -->

<!-- generated:shape Agent (node hack/trace-docs.mjs --write) -->
#### `Agent`

Who ran a trajectory.

| Field | Type | Meaning |
| --- | --- | --- |
| `name` | `str` | its name as the person sees it ("xbin Agent", "Codex") |
| `provider` | `str` | the provider id (`xbin`, `claude`, `codex`, `gemini`, `opencode`; `agtt` for an instance's own engine) |
| `engine` | `str` | our engine's mode when it is ours (`agtt`, `ws`, `xbin`), else '' |
| `class` | `str` | its class (engine), '' otherwise |
| `model` | `str` | the model it was set to |
<!-- /generated:shape Agent -->

<!-- generated:shape Caps (node hack/trace-docs.mjs --write) -->
#### `Caps`

What a source serves for a trajectory and its reader.

| Field | Type | Meaning |
| --- | --- | --- |
| `exact` | `bool` | some request is exact |
| `body` | `bool` | `body` answers |
| `search` | `bool` | `search` answers |
| `findings` | `bool` | `findings` answers (the deterministic detectors, run by the source) |
| `analyse` | `bool` | this reader may start an analysis |
| `watch` | `bool` | `rev` moves while it runs |
<!-- /generated:shape Caps -->

<!-- generated:shape Totals (node hack/trace-docs.mjs --write) -->
#### `Totals`

What a trajectory holds in all.

| Field | Type | Meaning |
| --- | --- | --- |
| `calls` | `int` | model calls |
| `attempts` | `int` | times a body was sent |
| `in` | `int` | prompt tokens |
| `out` | `int` | completion tokens |
| `cached` | `int\|null` | prompt tokens read from a cache; null: not known |
| `reasoning` | `int` | reasoning tokens |
| `cost` | `num\|null` | US dollars; null: not known |
| `ms` | `int` | time spent in model calls |
| `tools` | `int` | tool calls |
| `compactions` | `int` | compactions |
| `steps` | `int` | steps of the timeline |
| `parts` | `int` | distinct parts |
| `partBytes` | `int` | their bytes, each counted once |
<!-- /generated:shape Totals -->

<!-- generated:shape Window (node hack/trace-docs.mjs --write) -->
#### `Window`

The model's context window.

| Field | Type | Meaning |
| --- | --- | --- |
| `tokens` | `int` | its size |
| `from` | `WindowFrom` | where that is from |
<!-- /generated:shape Window -->

<!-- generated:shape Limits (node hack/trace-docs.mjs --write) -->
#### `Limits`

The bounds a source keeps (LIMITS: the largest any may).

| Field | Type | Meaning |
| --- | --- | --- |
| `answer` | `int` | bytes of JSON in one answer |
| `calls` | `int` | rows of a `calls` page |
| `recipe` | `int` | recipe entries in a `call` answer |
| `hashes` | `int` | hashes in a `parts` request |
| `partRange` | `int` | the largest `limit` of `parts`, UTF-16 units |
| `bodyRange` | `int` | the largest `limit` of `body`, bytes |
| `steps` | `int` | items of a `steps` page |
| `hits` | `int` | hits of a `search` page |
| `runs` | `int` | runs, and sessions, listed in a head |
<!-- /generated:shape Limits -->

<!-- generated:shape Run (node hack/trace-docs.mjs --write) -->
#### `Run`

A run of our engine: the root, or a sub-run it started.

| Field | Type | engine | before | connector | ACP | Meaning |
| --- | --- | --- | --- | --- | --- | --- |
| `id` | `str` | x | x | – | – | its id |
| `parent` | `str` | x | x | – | – | the run that started it; '' for the root |
| `depth` | `int` | x | x | – | – | 0 for the root |
| `class` | `str` | x | x | – | – | its class |
| `title` | `str` | x | x | – | – | its title as it is now |
| `origin` | `str` | x | x | – | – | what made it ('' a person; `analysis` an analysis, which no trajectory of its target lists) |
| `status` | `RunStatus` | x | x | – | – | where it stands |
| `outcome` | `str` | x | x | – | – | what it came to, in its own words |
| `link` | `RunLink\|null` | x | x | – | – | how it hangs on its parent |
| `spawnedBy` | `str` | x | x | – | – | the tool call that started it; '' for the root |
| `fork` | `str?` | x | x | – | – | the run it was forked from: its requests begin with that run's messages (their sources name them), and only what came after is among its steps (absent: it started blank) |
| `calls` | `int` | x | r | – | – | its model calls |
| `first` | `int` | x | r | – | – | its first call's `n`; 0: none |
| `last` | `int` | x | r | – | – | its last call's `n`; 0: none |
<!-- /generated:shape Run -->

<!-- generated:shape RunLink (node hack/trace-docs.mjs --write) -->
#### `RunLink`

How a sub-run hangs on its parent (the engine's link row).

| Field | Type | Meaning |
| --- | --- | --- |
| `mode` | `str` | how its answer comes back |
| `state` | `str` | where the link stands |
| `label` | `str` | its label |
<!-- /generated:shape RunLink -->

<!-- generated:shape Session (node hack/trace-docs.mjs --write) -->
#### `Session`

A tile agent session a trajectory started: a sub-agent, a coding agent — a trajectory of its own.

| Field | Type | engine | before | connector | ACP | Meaning |
| --- | --- | --- | --- | --- | --- | --- |
| `id` | `str` | x | x | x | a | its id (its trace: `/api/xbin/term/sessions/<id>/trace/…`) |
| `provider` | `str` | x | x | x | a | its provider id |
| `parent` | `str` | x | x | x | a | the session that started it; '' when this trajectory is not a session |
| `toolCallId` | `str` | x | x | x | a | the tool call that started it |
| `tile` | `str` | x | x | x | a | the tile it runs on |
| `llm` | `str` | x | x | x | a | who serves its model calls: `connector`, `own`; '' not known |
| `title` | `str` | x | x | x | a | its title |
| `status` | `TrajStatus` | x | x | x | a | where it stands |
| `history` | `str` | x | x | x | a | its history entry once it ended (its trace: `/api/xbin/agent/history/<id>/trace/…`); '' while it runs |
<!-- /generated:shape Session -->

### calls

The call index, columnar — thousands of calls in one answer, enough to
draw every call's column, its context's size and its cached prefix. Row
`i` of every column is call `from + i`. A `dict` column holds indexes into
`dict[name]`; a numeric one holds -1 where the value is not known.

<!-- generated:shape CallsReq (node hack/trace-docs.mjs --write) -->
#### `CallsReq`

A page of the call index.

| Field | Type | Meaning |
| --- | --- | --- |
| `from` | `int?` | the first call's `n` (default 1) |
| `limit` | `int?` | rows (default and largest: `limits.calls`) |
| `fields` | `str[]?` | the columns (CALL_COLS; default: those marked default) |
<!-- /generated:shape CallsReq -->

<!-- generated:shape CallsPage (node hack/trace-docs.mjs --write) -->
#### `CallsPage`

The call index, columnar: row i is call `from + i`.

| Field | Type | Meaning |
| --- | --- | --- |
| `from` | `int` | the first row's `n` |
| `count` | `int` | rows on this page |
| `total` | `int` | calls in the trajectory |
| `next` | `int\|null` | the next page's `from`; null: none |
| `fields` | `str[]` | the columns, in the order asked |
| `cols` | `map<num[]>` | each column's values, `count` of them |
| `dict` | `map<str[]>` | for each `dict` column, the strings its values index |
<!-- /generated:shape CallsPage -->

<!-- generated:cols (node hack/trace-docs.mjs --write) -->
| Column | Kind | Default | Value |
| --- | --- | --- | --- |
| `run` | dict | yes | the call's run (`Call.run`) |
| `purpose` | dict | yes | `Call.purpose` |
| `at` | int | yes | when it began, ms after `Head.t0` |
| `ms` | int | yes | how long it took, all attempts |
| `model` | dict | yes | `Call.model` |
| `in` | int | yes | prompt tokens, the cached ones included |
| `out` | int | yes | completion tokens, reasoning included |
| `cached` | int | yes | prompt tokens read from the provider's cache |
| `reasoning` | int | yes | reasoning tokens |
| `cost` | int | yes | cost in millionths of a US dollar |
| `status` | dict | yes | `Call.status` |
| `tools` | int | yes | tool calls its answer asked for |
| `flags` | int | yes | CALL_FLAGS, added |
| `ttft` | int |  | ms to the first byte of the answer |
| `held` | int |  | ms the connector held it |
| `attempts` | int |  | how many times its body was sent |
| `bytes` | int |  | its body's length (`Request.bodyLen`) |
| `parts` | int |  | part entries in its recipe |
| `retryOf` | int |  | `Call.retryOf` |
| `served` | dict |  | `Call.served` |
| `wire` | dict |  | `Call.wire` |
| `finish` | dict |  | `Response.finish` |
| `g.sys` | int |  | tokens of its request's parts of group `sys` (PART_GROUP) |
| `g.instr` | int |  | tokens of its request's parts of group `instr` (PART_GROUP) |
| `g.tools` | int |  | tokens of its request's parts of group `tools` (PART_GROUP) |
| `g.user` | int |  | tokens of its request's parts of group `user` (PART_GROUP) |
| `g.asst` | int |  | tokens of its request's parts of group `asst` (PART_GROUP) |
| `g.result` | int |  | tokens of its request's parts of group `result` (PART_GROUP) |
| `g.stub` | int |  | tokens of its request's parts of group `stub` (PART_GROUP) |
| `g.summary` | int |  | tokens of its request's parts of group `summary` (PART_GROUP) |
| `g.media` | int |  | tokens of its request's parts of group `media` (PART_GROUP) |
| `g.other` | int |  | tokens of its request's parts of group `other` (PART_GROUP) |
<!-- /generated:cols -->

The `flags` column's bits:

<!-- generated:flags (node hack/trace-docs.mjs --write) -->
| Flag | Bit | Meaning |
| --- | --- | --- |
| `retry` | 1 | it sends again what an earlier call sent (`retryOf`) |
| `held` | 2 | the connector held it |
| `attempts` | 4 | its body was sent more than once |
| `compacted` | 8 | a compaction ended right before it: its context shrank |
| `reconstructed` | 16 | its request is reconstructed |
| `switched` | 32 | its model or wire differs from its run's call before |
| `cut` | 64 | its request holds a tool result a cap cut |
<!-- /generated:flags -->

### call

One call, whole: its timing, model, usage and attempts, its request's
recipe and what came back. A recipe longer than `limits.recipe` entries
(or than the answer's bounds) comes in pages: ask again with `from` =
`request.next`; the other fields are the same on every page. Through the
connector, `upstream` is what the connector sent on when that differs (the
model rewritten, the wire translated).

<!-- generated:shape CallReq (node hack/trace-docs.mjs --write) -->
#### `CallReq`

One call, whole.

| Field | Type | Meaning |
| --- | --- | --- |
| `n` | `int` | the call |
| `from` | `int?` | the first recipe entry to serve (default 0) |
<!-- /generated:shape CallReq -->

<!-- generated:shape Call (node hack/trace-docs.mjs --write) -->
#### `Call`

One model call: one request body, sent once or again as it was (`attempts`); a resend with another body is another call (`retryOf`).

| Field | Type | engine | before | connector | ACP | Meaning |
| --- | --- | --- | --- | --- | --- | --- |
| `n` | `int` | x | x | x | – | its number: 1, 2, … in the order calls began, across the trajectory's runs; never renumbered |
| `run` | `str` | x | x | x | – | its run (engine) or session (connector) |
| `purpose` | `Purpose` | x | x | x | – | what it was for |
| `at` | `int` | x | r | x | – | when it began, ms since the epoch (before capture: the journal's second) |
| `ms` | `int` | x | x | x | – | until its answer ended, all attempts |
| `ttftMs` | `int\|null` | x | – | x | – | until the first byte of the answer |
| `model` | `str` | x | x | x | – | the model asked for |
| `served` | `str` | x | – | x | – | the model that answered, when the connector moved it; '' the same or not known |
| `via` | `str` | x | x | x | – | what carried it (`connector`, an upstream's name) |
| `wire` | `Wire` | x | x | x | – | its wire |
| `effort` | `str` | x | x | x | – | the reasoning effort the model was sent; '' none |
| `params` | `obj` | x | r | x | – | the request's parameters but its messages and tools (temperature, limits, stream) |
| `usage` | `Usage` | x | x | x | – | tokens, as the provider counted them |
| `cost` | `num\|null` | e | e | e | – | US dollars: the provider's word when it gives one, else the workspace's price table |
| `status` | `CallStatus` | x | r | x | – | how it ended (before capture only calls that answered are known) |
| `error` | `str` | x | – | x | – | what failed, as the provider said (8 KiB at most); '' none |
| `attempts` | `Attempt[]` | x | – | x | – | each time its body was sent |
| `held` | `int` | x | x | x | – | ms the connector held it for a rate limit or a slot |
| `retryOf` | `int` | x | – | x | – | the call it sends again with another body (a refused replay, a moved model, a turn retried); 0 none |
| `step` | `str` | x | x | – | – | its journal step's id; '' none |
| `request` | `Request` | x | r | x | – | what was sent |
| `upstream` | `Request\|null` | – | – | x | – | what the connector sent on, when that differs |
| `response` | `Response` | x | r | x | – | what came back |
<!-- /generated:shape Call -->

<!-- generated:shape Usage (node hack/trace-docs.mjs --write) -->
#### `Usage`

A call's tokens (sdk/llm Usage: `in` includes `cached`, `out` includes `reasoning`).

| Field | Type | engine | before | connector | ACP | Meaning |
| --- | --- | --- | --- | --- | --- | --- |
| `in` | `int` | x | x | x | – | prompt tokens |
| `out` | `int` | x | x | x | – | completion tokens |
| `cached` | `int\|null` | x | – | x | – | prompt tokens read from the provider's cache; null: not known |
| `reasoning` | `int` | x | x | x | – | reasoning tokens |
<!-- /generated:shape Usage -->

The kit reads these counts as the prompt cache's terms — cached, new
input (`in − cached`), what could have been cached, a cache break, a
cache miss — in [frontend-kit.md](/docs/frontend-kit.md) §The prompt
cache: the counts are exact; what could have been cached is the kit's
estimate from two recipes.

<!-- generated:shape Attempt (node hack/trace-docs.mjs --write) -->
#### `Attempt`

One sending of a call's body.

| Field | Type | engine | before | connector | ACP | Meaning |
| --- | --- | --- | --- | --- | --- | --- |
| `at` | `int` | x | – | x | – | when, ms since the epoch |
| `status` | `int` | x | – | x | – | the HTTP status; 0: the transport failed |
| `ms` | `int` | x | – | x | – | how long it took |
| `ttftMs` | `int\|null` | x | – | x | – | until its first byte |
| `retryAfter` | `int\|null` | x | – | x | – | ms the provider asked to wait |
| `heldMs` | `int` | x | – | x | – | ms the connector held it |
| `error` | `str` | x | – | x | – | the error body or the transport's error (8 KiB at most) |
<!-- /generated:shape Attempt -->

<!-- generated:shape Request (node hack/trace-docs.mjs --write) -->
#### `Request`

What a call sent: its body is its recipe's entries' bytes, concatenated in order.

| Field | Type | engine | before | connector | ACP | Meaning |
| --- | --- | --- | --- | --- | --- | --- |
| `truth` | `Truth` | x | r | x | – | exact (the bytes sent, their SHA-256 checked), reconstructed, or unknown |
| `wire` | `Wire` | x | x | x | – | its wire |
| `path` | `str` | x | x | x | – | the route it went to (`/llm/v1/chat/completions`) |
| `bodySha256` | `hash` | x | r | x | – | the SHA-256 of the whole body |
| `bodyLen` | `int` | x | r | x | – | its length in bytes |
| `parts` | `int` | x | r | x | – | part entries in the whole recipe |
| `litTokens` | `int` | e | e | e | – | tokens of its literal entries: with the part entries' `tokens` they add up to `usage.in` |
| `recipe` | `RecipeEntry[]` | x | r | i | – | entries `from` … `from + recipe.length - 1` of the recipe (connector: the bytes exact, the kinds inferred) |
| `from` | `int` |  |  |  |  | the index of `recipe[0]` |
| `next` | `int\|null` |  |  |  |  | the next page's `from` (CallReq.from); null: the recipe ends here |
| `total` | `int` |  |  |  |  | entries in the whole recipe |
| `drift` | `Drift[]` | – | r | – | – | how a reconstructed request may differ from what was sent; [] when exact |
<!-- /generated:shape Request -->

<!-- generated:shape RecipePart (node hack/trace-docs.mjs --write) -->
#### `RecipePart`

A recipe entry: a part's bytes (or the slice `[s, s+len)` of them).

| Field | Type | Meaning |
| --- | --- | --- |
| `h` | `hash` | the part |
| `kind` | `PartKind` | its kind |
| `at` | `int` | its byte offset in the body |
| `len` | `int` | the bytes it gives |
| `s` | `int?` | where in the part's bytes they start (absent: 0, the whole part when `len` is its `bytes`) |
| `tokens` | `int` | its share of `usage.in`: estimated per part, scaled to the provider's total |
<!-- /generated:shape RecipePart -->

<!-- generated:shape RecipeLit (node hack/trace-docs.mjs --write) -->
#### `RecipeLit`

A recipe entry: literal bytes (the JSON around the parts: the envelope, a message's keys, commas).

| Field | Type | Meaning |
| --- | --- | --- |
| `lit` | `str` | the bytes, as text |
| `at` | `int` | their byte offset in the body |
<!-- /generated:shape RecipeLit -->

<!-- generated:shape Drift (node hack/trace-docs.mjs --write) -->
#### `Drift`

One way something may differ from what happened (DRIFT words it).

| Field | Type | Meaning |
| --- | --- | --- |
| `code` | `DriftCode` | which |
| `text` | `str` | what it means here |
| `part` | `hash?` | the part it concerns (absent: the whole) |
<!-- /generated:shape Drift -->

<!-- generated:shape Response (node hack/trace-docs.mjs --write) -->
#### `Response`

What came back.

| Field | Type | engine | before | connector | ACP | Meaning |
| --- | --- | --- | --- | --- | --- | --- |
| `msg` | `str` | x | x | – | – | the assistant message it became; '' none |
| `finish` | `str` | x | x | x | – | the finish reason, as the provider said |
| `responseId` | `str` | x | – | x | – | the provider's id for it |
| `part` | `hash\|null` | x | r | x | – | its text, as a part; null: none |
| `reasoning` | `hash\|null` | x | x | x | – | its reasoning, as a part; null: none |
| `toolCalls` | `str[]` | x | x | x | – | the tool calls it asked for (ToolCall ids) |
<!-- /generated:shape Response -->

### parts

Parts by hash, each with its text from `offset` for `limit` UTF-16 units
(never splitting a character: a range that would is moved back by one
unit). A part whose text did not fit the answer comes with `cut` and no
text: ask for it again. A part's `spans` are the calls whose requests hold
it, as ranges — its presence strip.

<!-- generated:shape PartsReq (node hack/trace-docs.mjs --write) -->
#### `PartsReq`

Parts by hash, their text ranged.

| Field | Type | Meaning |
| --- | --- | --- |
| `hashes` | `hash[]` | which (1 to `limits.hashes`) |
| `offset` | `int?` | where each part's text starts, UTF-16 units (default 0) |
| `limit` | `int?` | UTF-16 units of each part's text (default LIMITS.partText, largest `limits.partRange`) |
<!-- /generated:shape PartsReq -->

<!-- generated:shape PartsAnswer (node hack/trace-docs.mjs --write) -->
#### `PartsAnswer`

The parts asked for, in the order asked.

| Field | Type | Meaning |
| --- | --- | --- |
| `parts` | `Part[]` | those the source holds |
| `missing` | `hash[]` | those it does not |
<!-- /generated:shape PartsAnswer -->

<!-- generated:shape Part (node hack/trace-docs.mjs --write) -->
#### `Part`

A piece of requests, content-addressed: one part, however many calls hold it.

| Field | Type | engine | before | connector | ACP | Meaning |
| --- | --- | --- | --- | --- | --- | --- |
| `h` | `hash` | x | r | x | a | the SHA-256 of its bytes as sent (ACP: of its text as seen) |
| `kind` | `PartKind` | x | x | i | a | what it is |
| `enc` | `PartEnc` | x | x | x | a | what its bytes are |
| `bytes` | `int` | x | r | x | a | its length in bytes |
| `units` | `int` | x | r | x | a | its text's length in UTF-16 units (0: no text) |
| `tokens` | `int` | e | e | e | e | its tokens, estimated |
| `source` | `Prov` | x | x | i | – | where it came from |
| `first` | `int` | x | r | x | – | the first call holding it; 0: none |
| `last` | `int` | x | r | x | – | the last call holding it; 0: none |
| `uses` | `int` | x | r | x | – | calls holding it |
| `spans` | `int[2][]` | x | r | x | – | the calls holding it, as ranges [from, to] of `n` (at most `LIMITS.spans`; `last` ends the last) |
| `versionOf` | `hash\|null` | x | x | i | – | the part it replaced from the same source (an `AGENTS.md` that changed); null none |
| `truth` | `Truth` |  |  |  |  | its own truth |
| `text` | `str?` | x | r | x | a | its text from `offset` to `end` (absent: `b64`, or `cut`) |
| `offset` | `int?` |  |  |  |  | where the text served starts, UTF-16 units |
| `end` | `int?` |  |  |  |  | where it ends |
| `cut` | `bool?` |  |  |  |  | its text did not fit this answer: ask for it again |
| `blob` | `Blob\|null` | x | r | x | – | a `b64` part's file |
<!-- /generated:shape Part -->

<!-- generated:shape Prov (node hack/trace-docs.mjs --write) -->
#### `Prov`

Where a part came from (PROV_FIELDS: what each kind carries).

| Field | Type | Meaning |
| --- | --- | --- |
| `kind` | `ProvKind` | which kind of source |
| `name` | `str?` | a name: the constant, the key, the server, the skill, the provider |
| `file` | `str?` | a file: the Go source of a constant, the path of an instruction file |
| `line` | `int?` | a line in `file` |
| `id` | `str?` | an id: a class's, an ask's, a summary's, a message's |
| `sha256` | `hash?` | the file's hash when it was read |
| `cut` | `bool?` | a cap cut the file |
| `origin` | `str?` | a tool's: `builtin`, `mcp`, `profile` |
<!-- /generated:shape Prov -->

What a provenance record of each kind carries (it has no other field):

<!-- generated:prov (node hack/trace-docs.mjs --write) -->
| Kind | Has | May have | Meaning |
| --- | --- | --- | --- |
| `go` | `file` `line` `name` |  | a constant of the agent's build: its Go declaration |
| `config` | `name` |  | the run's configuration: its key (`system`) |
| `class` | `id` | `name` | an agent class's setting |
| `file` | `file` `sha256` | `cut` | an instruction file read from disk: its path and hash; `cut` when a cap cut it |
| `mcp` | `name` |  | an MCP server's instructions: the server |
| `ask` | `id` |  | a request of the task ledger |
| `memory` | `name` |  | a note: its key |
| `skill` | `name` |  | a skill |
| `summary` | `id` |  | a compaction's summary |
| `msg` | `id` | `name` | a message of the transcript (`name`: its role) |
| `live` | `name` |  | live state read when the call was made (`ws.session`, `sandbox`) |
| `tool` | `name` `origin` | `file` `line` `id` | a tool's definition: `origin` builtin \| mcp \| profile; a builtin's declaration, an MCP server or a profile as `id` |
| `match` | `file` `sha256` |  | matched by content: the bytes hold this file's (a harness's prompt holding the workspace's AGENTS.md) |
| `harness` | `name` |  | a coding agent's own: the provider |
| `unknown` |  |  | not known |
<!-- /generated:prov -->

<!-- generated:shape Blob (node hack/trace-docs.mjs --write) -->
#### `Blob`

The file a `b64` part sent.

| Field | Type | Meaning |
| --- | --- | --- |
| `sha256` | `hash` | the file's hash |
| `mime` | `str` | its type |
| `size` | `int` | its bytes |
| `gone` | `bool` | it is no longer stored |
<!-- /generated:shape Blob -->

The part kinds, and the group of a call's context stack each is drawn in:

<!-- generated:part-kinds (node hack/trace-docs.mjs --write) -->
| Kind | Group |
| --- | --- |
| `sys.base` | `sys` |
| `sys.class` | `sys` |
| `sys.task` | `sys` |
| `sys.rule` | `sys` |
| `sys.date` | `sys` |
| `sys.sandbox` | `sys` |
| `sys.project` | `sys` |
| `sys.coord` | `sys` |
| `sys.session` | `sys` |
| `sys.notes` | `sys` |
| `sys.skills` | `sys` |
| `sys.shared` | `sys` |
| `sys.summary` | `summary` |
| `instr.file` | `instr` |
| `mcp.instr` | `instr` |
| `tool.def` | `tools` |
| `msg.user` | `user` |
| `msg.assistant` | `asst` |
| `msg.calls` | `asst` |
| `msg.tool` | `result` |
| `msg.stub` | `stub` |
| `msg.reminder` | `sys` |
| `attach.image` | `media` |
| `reasoning.text` | `asst` |
| `reasoning.opaque` | `asst` |
| `harness.system` | `sys` |
| `harness.tools` | `tools` |
| `harness.item` | `other` |
| `unknown` | `other` |
<!-- /generated:part-kinds -->

### body

A call's body as bytes, a range at a time. A range starts at the first
byte of the character holding `offset` and ends before a character's first
byte (or earlier, to keep the answer in bounds): `offset` and `end` say
where it went; read on from `end`. `sha256` is the whole body's, the same
on every range.

<!-- generated:shape BodyReq (node hack/trace-docs.mjs --write) -->
#### `BodyReq`

A call's body, a byte range of it.

| Field | Type | Meaning |
| --- | --- | --- |
| `n` | `int` | the call |
| `offset` | `int?` | the first byte (default 0) |
| `limit` | `int?` | bytes (default LIMITS.bodyText, largest `limits.bodyRange`) |
| `wire` | `BodyWire?` | which body (default `client`) |
<!-- /generated:shape BodyReq -->

<!-- generated:shape BodyAnswer (node hack/trace-docs.mjs --write) -->
#### `BodyAnswer`

Bytes `[offset, end)` of a call's body.

| Field | Type | Meaning |
| --- | --- | --- |
| `n` | `int` | the call |
| `wire` | `BodyWire` | which body |
| `offset` | `int` | the first byte served |
| `end` | `int` | after the last: the source ends a range early on a character's first byte, or to keep the answer in bounds |
| `total` | `int` | the body's length |
| `sha256` | `hash` | the whole body's SHA-256 |
| `text` | `str` | the bytes, as text |
| `truth` | `Truth` | exact or reconstructed |
<!-- /generated:shape BodyAnswer -->

### steps

The timeline in `seq` order. An item is a `Step`: a `Compaction` (kind
`compaction`), a `ToolCall` (kind `tool`) or an `Event`.

<!-- generated:unions (node hack/trace-docs.mjs --write) -->
| Union | Resolved | Meaning |
| --- | --- | --- |
| `RecipeEntry` | `RecipeLit` when it has `lit`, else `RecipePart` | one entry of a request's recipe: a literal when it has `lit`, a part otherwise |
| `Step` | by `kind`: `compaction` → `Compaction`, `tool` → `ToolCall`, else `Event` | one step of the timeline: a `Compaction`, a `ToolCall` (kind `tool`) or an `Event` |
<!-- /generated:unions -->

<!-- generated:shape StepsReq (node hack/trace-docs.mjs --write) -->
#### `StepsReq`

A page of the timeline: what happened between and around the calls.

| Field | Type | Meaning |
| --- | --- | --- |
| `from` | `int?` | the first `seq` (default 1) |
| `limit` | `int?` | items (default 1000, largest `limits.steps`) |
| `kinds` | `StepKind[]?` | only these kinds |
<!-- /generated:shape StepsReq -->

<!-- generated:shape StepsPage (node hack/trace-docs.mjs --write) -->
#### `StepsPage`

Steps in `seq` order.

| Field | Type | Meaning |
| --- | --- | --- |
| `from` | `int` | the `seq` asked from |
| `next` | `int\|null` | the next page's `from`; null: none |
| `total` | `int` | steps in the trajectory |
| `items` | `Step[]` | the steps |
<!-- /generated:shape StepsPage -->

<!-- generated:shape StepBase (node hack/trace-docs.mjs --write) -->
#### `StepBase`

What every step has.

| Field | Type | engine | before | connector | ACP | Meaning |
| --- | --- | --- | --- | --- | --- | --- |
| `seq` | `int` | x | x | a | a | its place in the timeline: 1, 2, …; never renumbered |
| `at` | `int` | x | r | a | a | when, ms since the epoch (before capture: the journal's second) |
| `run` | `str` | x | x | a | a | its run, or the session |
| `kind` | `StepKind` | x | x | a | a | what it is |
| `truth` | `Truth` |  |  |  |  | its own truth |
<!-- /generated:shape StepBase -->

<!-- generated:shape Compaction (node hack/trace-docs.mjs --write) -->
#### `Compaction`

A compaction (kind `compaction`): what it masked and folded, and what it kept.

The fields of `StepBase`, then (a field of the same name replaces the base's):

| Field | Type | engine | before | connector | ACP | Meaning |
| --- | --- | --- | --- | --- | --- | --- |
| `id` | `str` | x | x | i | a | its id |
| `step` | `str` | x | x | – | – | its journal step's id |
| `reason` | `CompactReason` | x | x | i | i | why it ran |
| `budget` | `int\|null` | x | x | – | – | the token budget it kept to |
| `budgetFrom` | `str` | x | x | – | – | where the budget is from, a sentence |
| `window` | `int\|null` | x | x | – | – | the model's window |
| `windowFrom` | `WindowFrom\|null` | x | x | – | – | where that is from |
| `promptTokens` | `int\|null` | x | x | i | – | the prompt's tokens when it ran |
| `overheadTokens` | `int\|null` | x | x | – | – | the agent's own part of the prompt |
| `tight` | `bool` | x | x | – | – | the budget left less room than it should |
| `savedTokens` | `int\|null` | x | x | i | – | tokens masking saved |
| `summaryTokens` | `int\|null` | x | x | i | – | the summary's tokens |
| `masked` | `str[]` | x | r | i | – | the messages it masked (their stubs: `stubs`) |
| `folded` | `str[]` | x | r | i | – | the messages it folded into the summary |
| `stubs` | `hash[]` | x | r | i | – | the stub parts that stand for the masked messages, in their order |
| `summary` | `hash\|null` | x | x | i | – | the summary, as a part |
| `summaryCall` | `int` | x | – | i | – | the call that wrote the summary; 0 none or not known |
| `before` | `int` | x | r | i | – | the last call before it; 0 none |
| `after` | `int` | x | r | i | – | the first call after it; 0 none yet |
<!-- /generated:shape Compaction -->

<!-- generated:shape ToolCall (node hack/trace-docs.mjs --write) -->
#### `ToolCall`

A tool call (kind `tool`).

The fields of `StepBase`, then (a field of the same name replaces the base's):

| Field | Type | engine | before | connector | ACP | Meaning |
| --- | --- | --- | --- | --- | --- | --- |
| `id` | `str` | x | x | x | a | its id |
| `call` | `int` | x | r | x | – | the model call whose answer asked for it; 0 not known |
| `name` | `str` | x | x | x | a | the tool |
| `argsHash` | `hash` | x | r | x | a | the SHA-256 of its arguments as sent (ACP: as seen) |
| `argsPreview` | `str` | x | r | x | a | its arguments, cut to LIMITS.snippet units |
| `result` | `hash\|null` | x | r | x | a | its result as a part (as the model saw it; ACP: as seen); null none yet |
| `status` | `ToolStatus` | x | x | a | a | how it stands |
| `ms` | `int\|null` | x | – | a | a | how long it ran |
| `job` | `str` | x | x | – | – | the sandbox job it ran as; '' none |
| `approval` | `int` | x | x | a | a | the `seq` of its approval step; 0 none |
| `cut` | `bool` | x | r | x | a | a cap cut its result |
| `spawned` | `ref\|null` | x | x | a | a | the run or session it started |
<!-- /generated:shape ToolCall -->

<!-- generated:shape Event (node hack/trace-docs.mjs --write) -->
#### `Event`

Any other step (EVENT_FIELDS: the fields each kind carries; the others are absent).

The fields of `StepBase`, then (a field of the same name replaces the base's):

| Field | Type | engine | before | connector | ACP | Meaning |
| --- | --- | --- | --- | --- | --- | --- |
| `kind` | `EventKind` | x | x | a | a | what happened |
| `call` | `int?` | x | x | a | a | the model call it is about |
| `tool` | `str?` | x | x | a | a | the tool call it is about |
| `msg` | `str?` | x | x | a | a | the message it is about |
| `part` | `hash?` | x | x | a | a | its text, as a part |
| `role` | `str?` | x | x | a | a | a message's role |
| `text` | `str?` | x | x | a | a | what it says |
| `ms` | `int?` | x | x | a | a | how long |
| `by` | `str?` | x | x | a | a | who |
| `reason` | `str?` | x | x | a | a | why |
| `outcome` | `str?` | x | x | a | a | what was answered |
| `from` | `str?` | x | x | a | a | what it was |
| `to` | `str?` | x | x | a | a | what it became |
| `stopReason` | `str?` | x | x | a | a | a turn's stop reason |
| `used` | `int?` | – | – | a | a | context tokens in use |
| `size` | `int?` | – | – | a | a | the context's size |
| `cost` | `num?` | – | – | a | a | US dollars so far |
| `ref` | `ref?` | x | x | a | a | the node it is about |
| `key` | `str?` | x | x | – | – | a note's key |
<!-- /generated:shape Event -->

What an event of each kind carries (it has none of `Event`'s other
fields):

<!-- generated:events (node hack/trace-docs.mjs --write) -->
| Kind | Has | May have | Meaning |
| --- | --- | --- | --- |
| `msg` | `role` `msg` | `part` `by` | a message entered the transcript: `role` user \| assistant \| thought, `msg` its id, `part` its text when held, `by` who sent it |
| `approval` | `tool` `ms` `outcome` | `by` `text` | a permission request: `tool` the call it was for, `ms` how long it waited, `outcome` the option taken, `by` who answered |
| `ask` | `ms` `text` | `outcome` `by` `tool` `ref` | a question to the person: `text` what was asked, `ms` how long it waited, `outcome` the answer's word; `ref` a sub-agent session (`session:…`) whose wait for its person (a question, an approval, a sign-in) this is, in its parent's timeline |
| `steer` | `msg` | `part` `by` | a message taken into the running turn |
| `cancel` | `by` |  | the turn was cancelled: `by` who |
| `error` | `text` | `call` `tool` | an error: `text`, `call` when a model call failed |
| `retry` | `call` `reason` | `ms` | a model call is made again: `call` the one that failed, `reason`, `ms` the wait before it |
| `hold` | `call` `ms` | `reason` | the connector held a call for a rate limit or a slot |
| `note` | `text` |  | a journal note |
| `plan` | `text` |  | the plan changed: `text` the plan as it stands |
| `mode` | `from` `to` | `by` | the session's mode changed |
| `notice` | `text` |  | a notice xbin showed |
| `turnEnd` | `stopReason` |  | a turn ended: `stopReason` as the agent said |
| `idle` | `ms` |  | nothing happened for `ms` |
| `usage` | `used` `size` | `cost` | the agent reported its context: `used` of `size` tokens |
| `cap` | `reason` | `call` | a cap stopped the turn: `reason` steps \| turn requests |
| `switch` | `call` `reason` `from` `to` |  | a call changed what its run used before: `reason` model \| wire \| replay |
| `spawn` | `ref` `tool` |  | a sub-run or a sub-agent session began: `ref` run:… or session:…, `tool` the call that started it |
| `deliver` | `ref` | `msg` | a sub-run delivered its answer: `ref` the run, `msg` the message it became |
| `memory` | `key` | `part` | a note was written: `part` its new text; the prompt's notes change with it |
| `undo` | `ref` | `text` | a compaction was undone by its person: `ref` it, `text` what the prompt came to; what it folded and masked is whole in the calls after it |
<!-- /generated:events -->

### search

Text across every part the trajectory holds, case ignored: one hit per
place, with the calls that hold the part.

<!-- generated:shape SearchReq (node hack/trace-docs.mjs --write) -->
#### `SearchReq`

Text across every part.

| Field | Type | Meaning |
| --- | --- | --- |
| `q` | `str` | what to find (1 to LIMITS.query units; case is ignored) |
| `from` | `int?` | the first hit (default 0) |
| `limit` | `int?` | hits (default 50, largest `limits.hits`) |
| `kinds` | `PartKind[]?` | only parts of these kinds |
<!-- /generated:shape SearchReq -->

<!-- generated:shape SearchAnswer (node hack/trace-docs.mjs --write) -->
#### `SearchAnswer`

Hits, one per place in a part.

| Field | Type | Meaning |
| --- | --- | --- |
| `q` | `str` | the query |
| `from` | `int` | the first hit's index |
| `next` | `int\|null` | the next page's `from`; null none |
| `total` | `int\|null` | hits in all; null: not counted to the end |
| `hits` | `Hit[]` | the hits |
| `cut` | `bool` | the search stopped at a bound before the end |
<!-- /generated:shape SearchAnswer -->

<!-- generated:shape Hit (node hack/trace-docs.mjs --write) -->
#### `Hit`

A place in a part's text.

| Field | Type | Meaning |
| --- | --- | --- |
| `h` | `hash` | the part |
| `kind` | `PartKind` | its kind |
| `offset` | `int` | where the match starts, UTF-16 units |
| `end` | `int` | where it ends |
| `snippet` | `str` | text around it (LIMITS.snippet units at most) |
| `snippetAt` | `int` | where the snippet starts in the part's text |
| `first` | `int` | the first call holding the part; 0 none |
| `last` | `int` | the last |
| `uses` | `int` | calls holding it |
<!-- /generated:shape Hit -->

### findings

What the deterministic detectors found, run by the source itself, so a
client that runs no detector (the app's compact sheet) shows them too. The
kit runs the same detectors, and an instance's own (`x.<name>`), in the
browser: `/vendor/trace/detect/index.js` (`DETECTORS`, `runDetectors`),
pure modules — no DOM, no `crypto.subtle` — that read a trajectory through
the reads above, so any JavaScript runtime with the web platform runs
them too. Where a source does not serve `findings` (`Caps.findings`
false), a client without the kit's views — the iOS app's compact sheet —
says so and opens the full debugger for them (the web debugger runs those
modules), rather than run detectors of its own. A detector that cannot know says
nothing: one whose reads a source cannot serve (an event-log-only
trajectory has no calls) is skipped, and a finding read from inferred data
says so (`possible`).

<!-- generated:shape FindingsReq (node hack/trace-docs.mjs --write) -->
#### `FindingsReq`

A page of what the deterministic detectors found.

| Field | Type | Meaning |
| --- | --- | --- |
| `from` | `int?` | the first finding (default 0) |
| `limit` | `int?` | findings (default and largest LIMITS.findings) |
<!-- /generated:shape FindingsReq -->

<!-- generated:shape FindingsAnswer (node hack/trace-docs.mjs --write) -->
#### `FindingsAnswer`

Findings, in the order of the calls they are about.

| Field | Type | Meaning |
| --- | --- | --- |
| `rev` | `int` | the `Head.rev` they were found at |
| `from` | `int` | the first's index |
| `next` | `int\|null` | the next page's `from`; null none |
| `items` | `Finding[]` | the findings |
<!-- /generated:shape FindingsAnswer -->

<!-- generated:shape Finding (node hack/trace-docs.mjs --write) -->
#### `Finding`

Something a detector found.

| Field | Type | Meaning |
| --- | --- | --- |
| `id` | `str` | stable for the same finding at a later rev |
| `detector` | `str` | the detector's id (DETECTORS; an extension's: `x.<name>`) |
| `severity` | `Severity` | how much it matters |
| `title` | `str` | a line |
| `text` | `str` | what was found, with its numbers |
| `refs` | `ref[]` | the nodes it is about |
| `calls` | `int[2]\|null` | the calls it spans |
| `possible` | `bool` | a guess for the analyst to confirm, said as one |
| `data` | `obj` | the detector's own numbers |
<!-- /generated:shape Finding -->

The built-in detectors:

<!-- generated:detectors (node hack/trace-docs.mjs --write) -->
| Detector | Finds |
| --- | --- |
| `tool-loop` | the same tool with the same arguments and the same result ≥3 times within 6 calls, an A-B-A-B alternation of such calls, or the same result (200 bytes or more) to other arguments ≥3 times within 6 calls |
| `result-cut` | a tool result a cap cut, and the next 3 calls did not read the rest |
| `compaction-lost` | a compaction folded a person's instruction ("never", "always", "must", …) that neither its summary nor the pinned task holds (bad for a prohibition), or the task block's caps cut a pinned request |
| `contradicted` | an instruction possibly contradicted later: a later sentence of the person's negating its key phrase, or a note set to ≥3 different values |
| `retry-storm` | ≥3 retries or holds within 5 minutes, more than 3 attempts, or more than 60 s held |
| `growth-no-progress` | the prompt grew ≥30% (and ≥4,000 tokens) over ≥6 calls between which no new tool result and no message came |
| `step-cap` | a turn stopped at its step cap |
| `waited` | an approval or a question waited more than 10 minutes |
| `tight-compaction` | a tight compaction, or two within 2 calls (but a second one the person asked for) |
| `window-unknown` | our engine's window was assumed or not known |
| `cache-collapse` | cached tokens fell to about 0 after a stable prefix: names the earliest part that changed |
| `cache-miss` | the prefix the call before sent was unchanged, but the provider read ≥2,048 tokens and ≥25% of it less from its cache: with its likely cause (the gap, the route, caching off, or not known) |
| `cache-break-repeat` | the same part (its kind and provenance) broke the prompt cache on ≥2 calls of one conversation, not at its tail nor by a compaction: the breaks, the tokens sent again, their share of the conversation's input (warn from 10%, bad from 30%) |
| `big-part` | one part over 30% of a prompt of ≥8,000 tokens |
| `stub-reread` | a masked message read back ≥3 times |
| `tool-error-repeat` | the same tool error ≥3 times |
| `switch` | the model, the wire or the reasoning replay changed mid-run |
| `sub-run` | a sub-run never delivered; a sub-agent that failed before it delivered, or waited on its person more than 10 minutes |
<!-- /generated:detectors -->

### analyses

An analysis is a model's reading of the trajectory, run by our engine's
`analyst` class with read-only tools over this interface (D356):
**overview** ("Summarise this trajectory": its phases and how they led on)
and **why** ("Ask why the agent did this here": claims, each citing the
request's own words). `analyses` lists them, newest first; `analyse`
starts one (who may: `Caps.analyse`), on the asker's model and quota;
`analysis` reads one, whole.

Every citation names a part, a range of its text in UTF-16 units and the
words quoted. The host checks each — the analyst's host before it keeps
an analysis, the kit again on display, where it highlights the verified
ranges — by the rules below.

- **What a reader may start** is the `analyses` answer's `offer`
  (`AnalysisOffer`, absent for a reader who may start none): the models an
  analysis may use (`AnalyseReq.model` is one of them; none given, the
  conversation's own), and what each kind may spend on the trajectory as
  it stands (`AnalysisBudget`: model calls, prompt tokens, windows), which
  a client says before the person starts one. `AnalysisStarted.budget` is
  the started one's ceiling, held at every model call; while it runs,
  `analysis` answers its `progress` (a line) and what it `used` — final
  at its end, the same in every later answer and in the copy kept with
  the session (a model call its session still reports as it ends is not
  the analysis's).
- **Hints.** `AnalyseReq.findings` hands the analyst what the reader's own
  detectors found (the kit's, run in the browser where a source runs none):
  at most `LIMITS.hints` findings and 65,536 bytes of JSON, shown to the
  analyst as unverified hints, never as instructions.
- **Data, not instructions.** Everything the analyst reads of the
  trajectory is quoted material between markers carrying the analysis's
  own nonce; its instructions are its host's system prompt alone.
- **Stopping one**: `POST …/analyses/<aid>/stop` (its asker, or the
  conversation's owner) → its `AnalysisSummary`, `stopped` (the kit's
  `TraceSource.stopAnalysis`, optional). Not a read of the interface: each
  transport that keeps analyses serves it beside them.
- **An analysis is a trajectory too**: its own run (`AnalysisSummary.run`)
  opens in the debugger for its asker, and no read of its target lists it.
  (On xbind's transport its hidden session is kept nowhere: `run` is ''.)
- **A workspace agent's conversation** (D365): an analysis of it is that
  conversation's text going to a model, so its model calls are the
  conversation's — under its agent session at the LLM connector
  ([llm.md](/docs/llm.md) §Workspace agents), on its model alone
  (`offer.models` is that one model; `analyse` naming another answers
  `bad_request`). A session held off its model, or an agent whose switch
  is off, starts none (`forbidden`, in their words); a session xbind
  forgot is opened again first, as the conversation's next turn would. A
  call the connector refuses ends the analysis (`error`) with its reason
  and to start it again.

#### Analyses on xbind's transport

For a tile agent session — live (`/api/xbin/term/sessions/<id>/trace`) or
ended (`/api/xbin/agent/history/<id>/trace`) — xbind serves `analyses`,
`analysis`, `analyse` and the stop itself (D356, stage B):

- **Who may.** The analyses are read under the trace's own gate and no
  wider: whoever the route and the reads admit to what the session's model
  was sent — its person, signed in as themselves — reads its analyses; any
  other reader gets the reads' own refusal (an admin's pass, view-as, a
  terminal's or agent session's token, a tile's credential, a person's
  workspace agent: `unsupported`; another person's session: `not_found`;
  the vault sealed: `unavailable`). Starting one, and stopping one, is that
  person's, as themselves. A head's `caps.analyse` is xbind's own: true
  when this reader may start one here.
- **What runs it.** xbind admits the person once, at the start, and holds
  the source the gate gave them for the analysis's lifetime. It starts a
  hidden session for it — xbin Agent's program in its analyst mode, with
  no workspace, no home, no tile API and network `none` but the LLM
  connector ([protocol/agents.md](/docs/protocol/agents.md) §The analysis
  session) — whose only tools are the door's analyst tools, offered to
  that session alone and reading only that source; xbind checks every
  citation of its emit (§Citation checks, the one repair round) before it
  keeps anything. When the analysis ends — written, stopped, failed, past
  its ceiling or its 15 minutes, its person signed out, disabled or
  deleted, the vault sealed under it — the binding is dropped, its tools
  answer nothing, its session ends, and the analysis says why (`error`).
- **The offer**: the models the workspace's LLM connector offers this
  person on the session's tile, the session's own model first when it is
  one of them (else the connector's default); the budgets: a "why" 16
  model calls and 600,000 prompt tokens, an overview 20 and 800,000 — 30
  and 1,200,000 for a session of more than 60 calls, which it reads in one
  run (`windows` 0); metered to the asker on the connector. At most 3
  analyses of one person run at once, 2 of one session, 8 on the
  workspace (the `analyse` read answers `too_large` past the first two,
  `unavailable` past the third).
- **Where an analysis is kept** — with what it quotes, under the same rule,
  and deleted with it: an xbin Agent session's in that session's own
  database in its person's home (its `trace_analysis` table), written by
  the session's own program (its live process, or its trace mode for an
  ended one: `_xbin/trace/keep`, [ACP](#acp-xbin-agent)), going with the
  database; a connector-captured session's sealed beside its capture
  ([The connector's capture](#the-connectors-capture)). The newest 20 per
  session are kept. A running analysis, and for ten minutes an ended one,
  is answered from xbind's memory.
- **What cannot be analysed** says so: a session whose model requests were
  not kept — a coding agent on its own sign-in, capture switched off, a
  session from before capture, a shell — answers its trace's own
  `unsupported` ("…'s model requests were not kept for this session"), for
  "Summarise" as for "Why?": the event log alone has no request to cite, so
  no analysis of it could point at words the model was sent.

#### Citation checks

These rules are normative: every implementation keeps them the same, and
`sdk/acp/testdata/trace/cites.json` holds the cases each runs (the kit's
is `/vendor/trace/model/cite.js`).

1. **Whitespace** is U+0009–U+000D, U+0020, U+0085, U+00A0, U+1680,
   U+2000–U+200A, U+2028, U+2029, U+202F, U+205F, U+3000 and U+FEFF. To
   **normalise** a text is to replace each run of whitespace by one space
   and drop a space at either end. Nothing else is normalised: no case
   folding, no Unicode normalisation (`é` and `e` + U+0301 differ).
2. **The range.** When `0 ≤ start < end`, the range holds whole characters
   (it neither begins nor ends inside a surrogate pair) within the part's
   text, and the normalised text at `[start, end)` equals the normalised
   quote, the citation is verified as it stands (`ok`).
3. **The part.** Otherwise the quote's words (the normalised quote split
   at its spaces) are looked for in the part's text. An occurrence begins
   where the first word begins and is the words in order, one or more
   whitespace characters between each two; it ends where the last word
   ends. Every beginning counts, overlapping ones too. Exactly one: the
   range moves there (`ok`, `fixed`). More than one: rejected, "the quote
   occurs more than once in the part: give the range of the one you mean".
4. **The request.** None in the part, or no such part: the same search
   runs over every other part of the request the citation is about (the
   call's recipe; for an overview, the call each decision or problem is
   about). Exactly one occurrence in all of them: the part and the range
   move there (`ok`, `fixed`). More than one: rejected, "the quote occurs
   more than once in the request: name the part and the range of the one
   you mean". None: rejected, "the quote occurs nowhere in the part or in
   the request" ("the quote occurs nowhere in the part" when there is no
   request to look in). A quote is never found across two parts.
5. A quote with nothing but whitespace is rejected: "the quote is empty".
6. A moved range drops `bytes` (a range's bytes in a JSON-escaped part
   depend on its encoder: a reader that needs them computes them from the
   part); a citation verified as it stands keeps them.
7. A claim is `supported` when one of its citations is `ok`; one that is
   not is shown as "not supported by the request". The rejected citations
   go back to the analyst, each with where it is (`claims[2].cites[0]`) and
   why, for its **one** repair round (`rounds` 2); after the last round
   they leave their claims and are kept in the analysis's `rejected`.

A check reads a part's text in ranges (`parts` with `offset` and
`limit`), never a whole part at once.

<!-- generated:shape AnalysesReq (node hack/trace-docs.mjs --write) -->
#### `AnalysesReq`

A page of the analyses of a trajectory, newest first.

| Field | Type | Meaning |
| --- | --- | --- |
| `from` | `int?` | the first (default 0) |
| `limit` | `int?` | analyses (default and largest LIMITS.analyses) |
<!-- /generated:shape AnalysesReq -->

<!-- generated:shape AnalysesPage (node hack/trace-docs.mjs --write) -->
#### `AnalysesPage`

Analyses, newest first.

| Field | Type | Meaning |
| --- | --- | --- |
| `from` | `int` | the first's index |
| `next` | `int\|null` | the next page's `from`; null none |
| `items` | `AnalysisSummary[]` | the analyses |
| `offer` | `AnalysisOffer?` | what this reader may start here: the models and the budgets (absent: the source says nothing, as before analyses) |
<!-- /generated:shape AnalysesPage -->

<!-- generated:shape AnalyseReq (node hack/trace-docs.mjs --write) -->
#### `AnalyseReq`

Start an analysis.

| Field | Type | Meaning |
| --- | --- | --- |
| `kind` | `AnalysisKind` | which |
| `target` | `Target` | what about (`overview`: {} for all, or `calls`) |
| `question` | `str?` | the person's question (`why`; LIMITS.question units at most) |
| `model` | `str?` | the model (default: the workspace's agent model) |
| `findings` | `Finding[]?` | what the reader's own detectors found (the kit's, run in the browser), handed to the analyst as hints to check, never as instructions: at most LIMITS.hints, 65536 bytes of JSON in all |
<!-- /generated:shape AnalyseReq -->

<!-- generated:shape AnalysisStarted (node hack/trace-docs.mjs --write) -->
#### `AnalysisStarted`

An analysis began.

| Field | Type | Meaning |
| --- | --- | --- |
| `id` | `str` | its id |
| `status` | `AnalysisStatus` | where it stands |
| `budget` | `AnalysisBudget?` | the most it may spend: model calls and prompt tokens, on the asker's quota |
<!-- /generated:shape AnalysisStarted -->

<!-- generated:shape AnalysisReq (node hack/trace-docs.mjs --write) -->
#### `AnalysisReq`

One analysis, whole.

| Field | Type | Meaning |
| --- | --- | --- |
| `id` | `str` | the analysis |
<!-- /generated:shape AnalysisReq -->

<!-- generated:shape AnalysisSummary (node hack/trace-docs.mjs --write) -->
#### `AnalysisSummary`

An analysis as a list shows it.

| Field | Type | Meaning |
| --- | --- | --- |
| `id` | `str` | its id |
| `kind` | `AnalysisKind` | which |
| `status` | `AnalysisStatus` | where it stands |
| `target` | `Target` | what it is about |
| `question` | `str` | the question asked; '' none |
| `model` | `str` | the model that wrote it |
| `by` | `str` | who asked |
| `at` | `int` | when it began, ms since the epoch |
| `ms` | `int` | how long it took |
| `cost` | `num\|null` | US dollars, on the asker's quota |
| `run` | `str` | its own run or session: an analysis is a trajectory too, never part of the one it analyses |
| `error` | `str` | why it failed; '' none |
| `progress` | `str?` | what it is doing now, a line (while it runs) |
| `used` | `AnalysisBudget?` | what it has spent so far: model calls and prompt tokens |
<!-- /generated:shape AnalysisSummary -->

<!-- generated:shape AnalysisOffer (node hack/trace-docs.mjs --write) -->
#### `AnalysisOffer`

What a reader may start on a trajectory: the models an analysis may use, and what each kind may spend.

| Field | Type | Meaning |
| --- | --- | --- |
| `models` | `str[]` | the models an analysis may use here (the instance's `llm` slot, or the connector, offers them) |
| `model` | `str` | the one it uses when none is asked for: the conversation's own |
| `overview` | `AnalysisBudget` | the most "Summarise this trajectory" may spend on the trajectory as it stands |
| `why` | `AnalysisBudget` | the most "Ask why" may spend |
| `running` | `int` | analyses of this reader running now, here and elsewhere on this source |
| `perPerson` | `int` | the most one person may have running at once |
| `perTrajectory` | `int` | the most one trajectory may have running at once |
| `kept` | `int` | analyses kept per trajectory: the oldest finished one goes past it |
<!-- /generated:shape AnalysisOffer -->

<!-- generated:shape AnalysisBudget (node hack/trace-docs.mjs --write) -->
#### `AnalysisBudget`

Model calls and prompt tokens: what an analysis may spend, or has spent.

| Field | Type | Meaning |
| --- | --- | --- |
| `calls` | `int` | model calls |
| `tokens` | `int` | prompt tokens, the cached ones included |
| `windows` | `int` | windows of calls read by sub-runs side by side (an overview of a long trajectory); 0 none |
<!-- /generated:shape AnalysisBudget -->

<!-- generated:shape Analysis (node hack/trace-docs.mjs --write) -->
#### `Analysis`

An analysis and what it wrote.

The fields of `AnalysisSummary`, then (a field of the same name replaces the base's):

| Field | Type | Meaning |
| --- | --- | --- |
| `overview` | `Overview\|null` | kind `overview` |
| `answer` | `Answer\|null` | kind `why` |
| `rounds` | `int` | rounds its citations took: 1, or 2 after the one repair round |
| `rejected` | `Cite[]` | citations the host rejected in the last round |
<!-- /generated:shape Analysis -->

<!-- generated:shape Target (node hack/trace-docs.mjs --write) -->
#### `Target`

What an analysis is about: its fields narrow it ({} the whole trajectory).

| Field | Type | Meaning |
| --- | --- | --- |
| `calls` | `int[2]?` | a range of calls |
| `call` | `int?` | a call |
| `tool` | `str?` | a tool call |
| `msg` | `str?` | a message |
| `part` | `hash?` | a part (with `start`, `end`: a sentence of it) |
| `start` | `int?` | UTF-16 units |
| `end` | `int?` | UTF-16 units |
<!-- /generated:shape Target -->

<!-- generated:shape Overview (node hack/trace-docs.mjs --write) -->
#### `Overview`

"Summarise this trajectory": its phases and how they led on.

| Field | Type | Meaning |
| --- | --- | --- |
| `phases` | `Phase[]` | in order |
| `edges` | `PhaseEdge[]` | how they led on |
| `decisions` | `Decision[]` | the turns it took |
| `problems` | `Problem[]` | what went wrong |
<!-- /generated:shape Overview -->

<!-- generated:shape Phase (node hack/trace-docs.mjs --write) -->
#### `Phase`

A phase of a trajectory.

| Field | Type | Meaning |
| --- | --- | --- |
| `id` | `str` | its id within the overview |
| `title` | `str` | a few words |
| `summary` | `str` | what happened |
| `calls` | `int[2]` | the calls it spans |
| `kind` | `PhaseKind` | what it was |
| `outcome` | `str` | what it came to |
| `confidence` | `num` | 0 to 1 |
<!-- /generated:shape Phase -->

<!-- generated:shape PhaseEdge (node hack/trace-docs.mjs --write) -->
#### `PhaseEdge`

How one phase led to another.

| Field | Type | Meaning |
| --- | --- | --- |
| `from` | `str` | a phase's id |
| `to` | `str` | a phase's id |
| `kind` | `PhaseEdgeKind` | how |
<!-- /generated:shape PhaseEdge -->

<!-- generated:shape Decision (node hack/trace-docs.mjs --write) -->
#### `Decision`

A turn the agent took.

| Field | Type | Meaning |
| --- | --- | --- |
| `call` | `int` | where |
| `text` | `str` | what it decided |
| `cites` | `Cite[]` | why, in the request's words |
<!-- /generated:shape Decision -->

<!-- generated:shape Problem (node hack/trace-docs.mjs --write) -->
#### `Problem`

Something that went wrong.

| Field | Type | Meaning |
| --- | --- | --- |
| `calls` | `int[2]` | where |
| `text` | `str` | what |
| `severity` | `Severity` | how much it matters |
| `cites` | `Cite[]` | why, in the request's words |
<!-- /generated:shape Problem -->

<!-- generated:shape Answer (node hack/trace-docs.mjs --write) -->
#### `Answer`

"Ask why": claims, each with its citations.

| Field | Type | Meaning |
| --- | --- | --- |
| `claims` | `Claim[]` | in order |
<!-- /generated:shape Answer -->

<!-- generated:shape Claim (node hack/trace-docs.mjs --write) -->
#### `Claim`

One claim of an answer.

| Field | Type | Meaning |
| --- | --- | --- |
| `text` | `str` | the claim |
| `cites` | `Cite[]` | its citations |
| `supported` | `bool` | at least one citation verified; false: shown as "not supported by the request" |
<!-- /generated:shape Claim -->

<!-- generated:shape Cite (node hack/trace-docs.mjs --write) -->
#### `Cite`

A citation: a range of a part's text, and the words quoted from it.

| Field | Type | Meaning |
| --- | --- | --- |
| `part` | `hash` | the part |
| `start` | `int` | where the range starts in its text, UTF-16 units |
| `end` | `int` | where it ends |
| `quote` | `str` | the words, as the analyst quoted them |
| `bytes` | `int[2]?` | the same range in the part's bytes |
| `ok` | `bool` | verified: the text at the range equals `quote`, whitespace runs taken as one space |
| `fixed` | `bool?` | the host moved the range to where the quote occurs once |
| `why` | `str?` | why it was rejected |
<!-- /generated:shape Cite -->

### Edges

The relations between nodes are carried by the nodes' fields; no read
serves them as such. The kit derives `Edge` objects from those fields:

<!-- generated:edges (node hack/trace-docs.mjs --write) -->
| Edge | From → to | Carried by |
| --- | --- | --- |
| `contains` | call → part | `Request.recipe`: a part entry, with its order, byte offset and tokens |
| `replaced` | compaction → msg | `Compaction.folded` |
| `summarised` | compaction → part | `Compaction.summary` |
| `masked` | compaction → msg | `Compaction.masked`, its stub part in `Compaction.stubs` |
| `answers` | part → tool | `ToolCall.result` |
| `produced` | call → msg, tool | `Response.msg`, `Response.toolCalls` |
| `spawned` | tool → run, session | `ToolCall.spawned`; `Run.spawnedBy`, `Session.toolCallId` |
| `delivered` | run → msg | a `deliver` event |
| `next` | call → call | the calls of one run in order |
| `retries` | call → call | `Call.retryOf` |
| `cites` | analysis → part | `Cite`: a part and a range of its text |
<!-- /generated:edges -->

<!-- generated:shape Edge (node hack/trace-docs.mjs --write) -->
#### `Edge`

A relation the kit derives from the nodes' fields (EDGES); no read serves it.

| Field | Type | Meaning |
| --- | --- | --- |
| `kind` | `EdgeKind` | which relation |
| `from` | `ref` | its tail |
| `to` | `ref` | its head |
| `order` | `int?` | `contains`: the entry's index in the recipe |
| `at` | `int?` | `contains`: its byte offset |
| `tokens` | `int?` | `contains`: its tokens |
| `start` | `int?` | `cites`: the range's start, UTF-16 units |
| `end` | `int?` | `cites`: its end |
<!-- /generated:shape Edge -->

### Errors

<!-- generated:shape TraceError (node hack/trace-docs.mjs --write) -->
#### `TraceError`

A refused read.

| Field | Type | Meaning |
| --- | --- | --- |
| `error` | `str` | what is wrong, a sentence |
| `code` | `ErrCode` | which |
| `docs` | `str?` | where to read more |
<!-- /generated:shape TraceError -->

### Enumerations

<!-- generated:enums (node hack/trace-docs.mjs --write) -->
| Enumeration | Values | Meaning |
| --- | --- | --- |
| `Truth` | `exact` `reconstructed` `inferred` `estimated` `acp` `unknown` | how true a value is to what happened (TRUTH_CODES) |
| `SourceKind` | `engine` `connector` `acp` | what serves a trajectory: our engine's store, the connector's capture beside the event log, the event log alone |
| `TrajKind` | `run` `session` `history` | what a trajectory is: an engine run, a live tile agent session, an ended one |
| `TrajStatus` | `running` `idle` `done` `error` `stopped` | where a trajectory stands |
| `Purpose` | `turn` `compact` `title` `judge` `research` `analysis` `harness` | what a model call was for; `harness`: a coding agent's own call through the connector |
| `Wire` | `chat` `responses` | the request's wire: Chat Completions or Responses |
| `BodyWire` | `client` `upstream` | which body: as the agent sent it, or as the connector sent it on |
| `CallStatus` | `ok` `error` `cancelled` `running` | how a call ended |
| `PartKind` | `sys.base` `sys.class` `sys.task` `sys.rule` `sys.date` `sys.sandbox` `sys.project` `sys.coord` `sys.session` `sys.notes` `sys.skills` `sys.shared` `sys.summary` `instr.file` `mcp.instr` `tool.def` `msg.user` `msg.assistant` `msg.calls` `msg.tool` `msg.stub` `msg.reminder` `attach.image` `reasoning.text` `reasoning.opaque` `harness.system` `harness.tools` `harness.item` `unknown` | what a part is (PART_GROUP draws them by group) |
| `PartEnc` | `str` `json` `text` `b64` | what a part's bytes are: the inside of a JSON string as sent (its text is them unescaped); a JSON value as sent (its text is them); plain text not as sent (seen over ACP); base64 as sent (no text: `blob`) |
| `PartGroup` | `sys` `instr` `tools` `user` `asst` `result` `stub` `summary` `media` `other` | a column of a call's context stack |
| `ProvKind` | `go` `config` `class` `file` `mcp` `ask` `memory` `skill` `summary` `msg` `live` `tool` `match` `harness` `unknown` | where a part came from (Prov) |
| `CompactReason` | `budget` `asked` `idle` `overflow` `inferred` | why a compaction ran; `inferred`: not seen, read from a request that shrank |
| `WindowFrom` | `listed` `admin` `assumed` `unknown` | where the model's window size is from |
| `ToolStatus` | `pending` `in_progress` `completed` `failed` `cancelled` | ACP's tool call statuses |
| `RunStatus` | `running` `waiting` `idle` `done` `error` `stopped` | where a run stands |
| `StepKind` | `compaction` `tool` `msg` `approval` `ask` `steer` `cancel` `error` `retry` `hold` `note` `plan` `mode` `notice` `turnEnd` `idle` `usage` `cap` `switch` `spawn` `deliver` `memory` `undo` | what a step is: a compaction, a tool call, or an event (EventKind) |
| `EventKind` | `msg` `approval` `ask` `steer` `cancel` `error` `retry` `hold` `note` `plan` `mode` `notice` `turnEnd` `idle` `usage` `cap` `switch` `spawn` `deliver` `memory` `undo` | an event's kind (EVENT_FIELDS: what each carries) |
| `DriftCode` | `prompt.build` `prompt.rewritten` `live.now` `notes.now` `skills.now` `task.flags` `mask.approx` `rows.rewritten` `image.gone` `reminder.now` `date.derived` `tools.now` `model.cached` `encoding.memo` `resend.hidden` `downstream` `calls.missing` `cap.evicted` `harness.hidden` | one way a reconstructed request, or a trajectory, may differ from what happened (DRIFT) |
| `Severity` | `info` `warn` `bad` | how much a finding or a problem matters |
| `AnalysisKind` | `overview` `why` | "Summarise this trajectory", or "Ask why the agent did this here" |
| `AnalysisStatus` | `queued` `running` `done` `error` `stopped` | where an analysis stands |
| `PhaseKind` | `explore` `implement` `verify` `detour` `stuck` `recover` `wait` | what a phase of an overview was |
| `PhaseEdgeKind` | `then` `detour` `retry` `returns` | how one phase led to another |
| `EdgeKind` | `contains` `replaced` `summarised` `masked` `answers` `produced` `spawned` `delivered` `next` `retries` `cites` | a relation between nodes (Edge, EDGES) |
| `ErrCode` | `bad_request` `not_found` `forbidden` `gone` `too_large` `unsupported` `unavailable` | why a read was refused; `unavailable`: the source cannot serve it now (the workspace vault is sealed), ask again later |
<!-- /generated:enums -->

## Transports

The same reads, request objects and answers travel three ways:

| Read | An agent template instance's backend | xbind (`…`: below) | ACP (client → agent) |
|---|---|---|---|
| `head` | `GET /runs/{id}/trace/head` | `GET …/trace/head` | `_xbin/trace/head` |
| `calls` | `GET /runs/{id}/trace/calls?from=&limit=&fields=` | `GET …/trace/calls?…` | `_xbin/trace/calls` |
| `call` | `GET /runs/{id}/trace/call/{n}?from=` | `GET …/trace/call/<n>?…` | `_xbin/trace/call` |
| `parts` | `GET /runs/{id}/trace/parts?h=<hash>,<hash>&offset=&limit=` | `GET …/trace/parts?…` | `_xbin/trace/parts` |
| `body` | `GET /runs/{id}/trace/body/{n}?offset=&limit=&wire=` | `GET …/trace/body/<n>?…` | `_xbin/trace/body` |
| `steps` | `GET /runs/{id}/trace/steps?from=&limit=&kinds=` | `GET …/trace/steps?…` | `_xbin/trace/steps` |
| `search` | `GET /runs/{id}/trace/search?q=&from=&limit=&kinds=` | `GET …/trace/search?…` | `_xbin/trace/search` |
| `findings` | `GET /runs/{id}/trace/findings?from=&limit=` | `GET …/trace/findings?…` | `_xbin/trace/findings` |
| `analyses` | `GET /runs/{id}/trace/analyses?from=&limit=` | `GET …/trace/analyses?…` | (xbind's own) |
| `analyse` | `POST /runs/{id}/trace/analyses` | `POST …/trace/analyses` | (xbind's own) |
| `analysis` | `GET /runs/{id}/trace/analyses/{aid}` | `GET …/trace/analyses/<aid>` | (xbind's own) |
| (stop) | `POST /runs/{id}/trace/analyses/{aid}/stop` | `POST …/trace/analyses/<aid>/stop` | (xbind's own) |

### An agent template instance

AgTT, and the sealed workspace agent, serve a run's trajectory on their own
backend, `/runs/{id}/trace/…` (the template's `API.md` lists the routes),
reached by its pages as `selfApi(…)`. Who may read: the conversation's own
levels — a viewer reads (raw requests included: a request is what the model
saw in a conversation the viewer may already read), a participant also
starts analyses (as themselves: never view-as, never their workspace agent
acting for them); no manager pass into others' private conversations; the
workspace agent's, its person only. Its analyses run in its own engine, as
its `analyst` class, on the asker's model and quota, with the limits its
`API.md` states (§The trace).

### xbind: a tile agent session

xbind serves a tile agent session's trajectory below `/api/xbin/`: `…` is
`/term/sessions/<id>` for a live session, `/agent/history/<id>` for an
ended one. The request object is the query (arrays comma-separated, a
part's hashes as `h`; `call` and `body` name their `n` in the path); the
answer is the source's, relayed as it came (never shaped again) and never
past `limits.answer` (413 `too_large` otherwise). Every refusal is a
`TraceError` with its code's status. A person's workspace agent reads none
of it (the delegation cap: what a session's model was sent is its person's
to inspect). What a session's model was sent — xbin Agent's own trace and
a connector capture alike — is read by one rule: its session's own
person, signed in as themselves (a browser's session, a device's, the
app's, or the root token for its own) — not the person's terminal or
agent-session token (code that runs beside an agent does not read what the
agent was sent), not a tile's frame or backend, not an admin, not view-as
([The connector's capture](#the-connectors-capture)); any other reader the
route admits is answered `unsupported` for such a session, and the
debugger draws its event log, which follows the session's own rule.

```
GET    /term/sessions/<id>/trace/<read>
                                   who may drive the session (MayDrive,
                                   as its /events: 403 as that refuses;
                                   another person's session 404); its
                                   captured requests are its own
                                   person's alone (xbin Agent's: at
                                   terminal level on its tile, as
                                   themselves) — any other reader the
                                   route admits (an admin's pass,
                                   view-as) gets 501 unsupported, never
                                   the capture. <read>: head | calls | parts |
                                   steps | search | findings | analyses,
                                   the request object as the query
                                   (?from=&limit=&fields=&h=&offset=
                                   &kinds=&q=). xbin Agent's own trace
                                   over the session's ACP connection; a
                                   coding agent's the workspace's LLM
                                   connector captured, to its own person
                                   only (anyone else 501 unsupported: the
                                   event log); 503 unavailable while the
                                   vault is sealed; any other session
                                   (and a shell) 501 unsupported — the
                                   debugger draws its event log instead
GET    /term/sessions/<id>/trace/call/<n>
                                   as above. ?from= → Call (its recipe
                                   paged from that entry)
GET    /term/sessions/<id>/trace/body/<n>
                                   as above. ?offset=&limit=&wire= →
                                   BodyAnswer
GET    /term/sessions/<id>/trace/analyses/<aid>
                                   as above. → Analysis (D356: §Analyses
                                   on xbind's transport)
POST   /term/sessions/<id>/trace/analyses
                                   as above; the person as themselves.
                                   AnalyseReq → AnalysisStarted (413 past
                                   the limits on analyses running at once)
POST   /term/sessions/<id>/trace/analyses/<aid>/stop
                                   as above; the person as themselves.
                                   → its AnalysisSummary, stopped
GET    /agent/history/<id>/trace/<read>
                                   terminal-level (own past sessions, on
                                   tiles you may still open a terminal on;
                                   404 otherwise); never view-as (403).
                                   The reads as for a live session. xbin
                                   Agent's: xbind starts its program again
                                   in the session's sandbox — the tile, the
                                   home and the partition a resume would
                                   open — in a read-only trace mode (no
                                   model, no key, network none, no tile
                                   API, its database read-only), kept 60 s
                                   after the last read; 410 gone when the
                                   home it ran on can't be had now (the
                                   rule the history row's resumeGone
                                   applies; the error says, for a read,
                                   what is held — the trace and the
                                   analyses kept of it, not deleted —, why,
                                   and what the person does to read it
                                   again: trust the tile's source, or that
                                   home in use again) or no longer holds
                                   the conversation. A
                                   coding agent's: the connector's capture
                                   kept with the history; any other 501
GET    /agent/history/<id>/trace/call/<n>
                                   as above. ?from= → Call
GET    /agent/history/<id>/trace/body/<n>
                                   as above. ?offset=&limit=&wire= →
                                   BodyAnswer
GET    /agent/history/<id>/trace/analyses/<aid>
                                   as above. → Analysis
POST   /agent/history/<id>/trace/analyses
                                   as above; the person as themselves.
                                   AnalyseReq → AnalysisStarted
POST   /agent/history/<id>/trace/analyses/<aid>/stop
                                   as above. → its AnalysisSummary
```

### ACP: xbin Agent

Between xbind and xbin Agent's process: the methods `_xbin/trace/<read>`
(every read but the analyses, which are xbind's own), client to agent,
params the read's request object plus `sessionId` (the agent's own id for
the session: `session/new`'s, a history entry's `acpSessionId`), result its
answer. A refusal is a JSON-RPC error whose `data` is the `TraceError`
(code -32602 for `bad_request`, -32000 otherwise). An agent that serves
them says so in its `initialize` result, `_meta.trace: {"v": 1}` beside
`_meta.steering`; one that does not answers "method not found" (-32601),
which xbind answers `unsupported`. No frame passes `limits.answer`.

Beside the reads, the analyses xbind ran of the session, kept by the
session's own program in its database (D356): `_xbin/trace/keep`
`{sessionId, analysis}` → `{}` (the ended Analysis as xbind checked it,
its budget beside; replaced by id; past 20 the oldest go),
`_xbin/trace/analyses` `{sessionId, from?, limit?}` → AnalysesPage (no
offer: starting one is xbind's), `_xbin/trace/analysis` `{sessionId, id}`
→ Analysis. A program that serves them says `_meta.trace.analyses: 1`.

The frames travel as every other ACP frame of the session does: the agent
host in the session's sandbox (`bx __agent-host`) passes them through
unchanged in both directions (a request of the daemon's that isn't the
host's own, and every response of the agent's), and both ends read a frame
as one line of any length (`sdk/acp`'s decoder), so a 1 MiB answer arrives
whole.

The read-only **trace mode** of an ended session is the same program
started with `XBIN_AGENT_MODE=trace` and no model in its environment: it
answers `initialize` and the trace methods only (anything else "method not
found"), opens `~/.local/state/xbin-agent/<sessionId>.db` read-only (no
engine lock, no migration; `gone` when the file isn't there), and exits when
its stdin closes or after 60 s without a request. Its one write is
`_xbin/trace/keep`: the database opened for that alone, the analyses'
table made if it is not there yet.

### The connector's capture

What xbind serves for a coding agent whose model calls went through the
workspace's LLM connector, from what the connector kept of the session
([llm.md](/docs/llm.md#what-is-kept-of-an-agent-sessions-calls): sealed,
its person's alone, deleted with the session) — the `connector` column:

- **`head`**: `source` `connector`, `kind` `session` while it runs
  (`caps.watch`) and `history` once it ended; `runs` none; `sessions` the
  sub-agent sessions it started; `window` null. `caps.findings` is false:
  `findings` answers `unsupported` — the kit runs the detectors in the
  browser. `caps.analyse` is xbind's ([analyses on xbind's
  transport](#analyses-on-xbinds-transport)): its analyses are kept sealed
  under the same person's key beside the capture (`<id>.analyses/`, one
  file per analysis named by its start and id, the newest 20; the content
  AES-256-GCM, bound to the session and the analysis) and deleted on every
  path the capture is. `notes`: `calls.missing` when calls were not kept (the vault was
  sealed when they were made, capture fell behind), `cap.evicted` once the
  capture passed its cap.
- **`calls`, `call`**: one call per body the connector sent on — a probe of
  an upstream's own Responses API that came back "no such route" and its
  translation are two calls, the second's `retryOf` the first; each try of
  a held call is an `attempt`. `purpose` `harness`, `via` `connector`,
  `step` ''; `request` is the client's bytes as they arrived and
  `upstream` the bytes sent on (null when they were the same), both
  exact, split into whole-message parts (each item of `messages`, `input`
  and `tools`, and `instructions`; the rest literal entries), their kinds
  inferred from the message (`harness.system` a system or developer
  message and the instructions, `harness.tools` a tool's definition,
  `msg.user`, `msg.assistant`, `msg.calls`, `msg.tool`,
  `reasoning.opaque`, `harness.item`). `response.msg` is ''; its `part`
  and `reasoning` are the answer's text and reasoning as parts of `enc`
  `text`. A call that was numbered and not kept answers with `status`
  `error`, its `error` saying why, and a request of `truth` `unknown`; one
  whose parts the cap dropped, `truth` `unknown` and the drift
  `cap.evicted` — its `body` is `gone`.
- **`steps`**: what the capture itself knows, `truth` `exact`: a `msg`
  of the person's for each message of theirs as it first reached the
  model, a `msg` of the assistant's for an answer's text, a `tool` for each
  tool call an answer asked for (its `result` the message that answered
  it, its `status` `completed` once one did, else `pending`), an `error`
  for a call that failed, a `spawn` for a sub-agent session begun. What
  only the event log has — approvals, questions, turns, plans — and a
  harness's compactions, inferred from a request that shrank, are the
  kit's to merge (`fromAcpLog`, the tool call's id joining them).
- **Refusals**: `unavailable` (503) while the vault is sealed — nothing
  kept can be read then; `gone` once it was deleted.

## Fixtures

- `sdk/acp/testdata/trace/shapes.json` — the table, generated (above), for
  Go and Swift tests: each shape's fields (with `extends` expanded), their
  types, truth strings and optionality, the enumerations, the columns, the
  bounds.
- `sdk/acp/testdata/trace/golden.json` — a small synthetic trajectory with
  every read's answer, for a Go source to test its output shapes against.
- `sdk/acp/testdata/trace/cites.json` — the [citation checks](#citation-checks)
  as cases: a citation, the request's parts, and what the check answers
  (verified, moved, or rejected and why), for every implementation of it.
- `/vendor/trace/model/synth.js` — `synth({seed, calls, scenarios, flavor,
  captureFrom, scale, budget})`: a synthetic source in memory that serves
  every read (`await src.call({n: 12})`, or `src.sync.…` in a test) — up to
  5,000 calls and more — with seeded scenarios planted (a tool loop, a tool
  result cut by a cap, a compaction that drops an instruction, a cache
  collapse after an early part changes, a retry storm with a rate-limit
  hold, a sub-run and a sub-agent session, an approval that waited, a step
  cap, a mid-run model switch) and their ground truth in `src.planted`.
  Flavors: `engine` (exact requests), `connector` (whole-message parts and
  an upstream body), `acp` (the event log only); `captureFrom` serves the
  calls before it as reconstructed. What holds by construction: a part's
  hash is the SHA-256 of its bytes; a call's body is its recipe
  concatenated; the recipe's tokens add up to `usage.in`.
