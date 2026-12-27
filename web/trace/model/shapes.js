/**
 * trace/model/shapes.js — the table every shape of an agent trace is made
 * from (/vendor/trace/model/shapes.js, D354). Pure data, no imports.
 *
 * This table is the source. Three things are made from it and held to it by
 * hack/trace-schema.test.mjs (`make js-test`):
 *   - the JSDoc typedefs in model/schema.js — the reference a builder reads;
 *   - the shape tables of docs/protocol/trace.md — the wire contract;
 *   - sdk/acp/testdata/trace/shapes.json — the same table for Go and Swift;
 * all three rewritten by `node hack/trace-docs.mjs --write`. The validator
 * (model/validate.js) reads the table itself. Change a shape here, never in
 * one of those.
 *
 * Shapes only grow (docs/compat.md rule 3): a field is never removed or
 * given another meaning; a reader ignores fields it does not know.
 *
 * A field is [name, type, doc] — or [name, type, truth, doc] in a shape
 * marked `truth` (a node of the trajectory). Its type:
 *   str int num bool       a JSON string, integer, number, boolean
 *   obj any                any JSON object; any JSON value
 *   hash                   a SHA-256, 64 lowercase hex digits
 *   ref                    a node reference, '<kind>:<id>' (REF_KINDS)
 *   Name                   a shape, a union (UNIONS) or an enumeration (ENUMS)
 *   T[]  T[2]  map<T>      an array; an array of exactly 2; an object whose
 *                          every value is a T
 *   T|null                 T or null
 *   …?                     optional: the field may be absent
 * Its truth is four letters, one per column of TRUTH_COLUMNS (engine,
 * before, connector, ACP), each one of TRUTH_CODES — or '' where truth does
 * not apply (a paging field).
 */

/** The protocol's version: Head.v. */
export const PROTOCOL = 1;

/** The four sources a field's truth is given for, in the order of a truth string. */
export const TRUTH_COLUMNS = Object.freeze([
  ['engine', 'our engine (the agent template: AgTT, the workspace agent, xbin Agent), with capture'],
  ['before', 'our engine, a call from before capture or past its retention cap'],
  ['connector', 'a coding agent whose model calls go through the workspace\'s LLM connector, with capture'],
  ['ACP', 'the event log only: a coding agent on its own sign-in, or with capture off'],
]);

/** A truth string's letters. */
export const TRUTH_CODES = Object.freeze({
  x: ['exact', 'what was sent or what happened, recorded when it happened'],
  r: ['reconstructed', 're-assembled afterwards from what the store holds now; the request\'s `drift` says how it may differ'],
  i: ['inferred', 'derived by a rule from exact data (a request prefix that shrank: a compaction)'],
  e: ['estimated', 'computed, not measured (a part\'s tokens, scaled to the provider\'s total)'],
  a: ['acp', 'as xbind saw it over ACP: what the agent reported, true to the event log, not to the model\'s input'],
  '-': ['unknown', 'not known: absent, null or its zero value'],
});

/** A ref's kinds: 'call:12', 'part:<hash>', 'msg:<id>', … */
export const REF_KINDS = Object.freeze(['call', 'part', 'msg', 'tool', 'cmp', 'run', 'session', 'step', 'analysis', 'finding']);

export const ENUMS = Object.freeze({
  Truth: [['exact', 'reconstructed', 'inferred', 'estimated', 'acp', 'unknown'], 'how true a value is to what happened (TRUTH_CODES)'],
  SourceKind: [['engine', 'connector', 'acp'], 'what serves a trajectory: our engine\'s store, the connector\'s capture beside the event log, the event log alone'],
  TrajKind: [['run', 'session', 'history'], 'what a trajectory is: an engine run, a live tile agent session, an ended one'],
  TrajStatus: [['running', 'idle', 'done', 'error', 'stopped'], 'where a trajectory stands'],
  Purpose: [['turn', 'compact', 'title', 'judge', 'research', 'analysis', 'harness'], 'what a model call was for; `harness`: a coding agent\'s own call through the connector'],
  Wire: [['chat', 'responses'], 'the request\'s wire: Chat Completions or Responses'],
  BodyWire: [['client', 'upstream'], 'which body: as the agent sent it, or as the connector sent it on'],
  CallStatus: [['ok', 'error', 'cancelled', 'running'], 'how a call ended'],
  PartKind: [['sys.base', 'sys.class', 'sys.task', 'sys.rule', 'sys.date', 'sys.sandbox', 'sys.project', 'sys.coord', 'sys.session',
    'sys.notes', 'sys.skills', 'sys.shared', 'sys.summary', 'instr.file', 'mcp.instr', 'tool.def', 'msg.user', 'msg.assistant',
    'msg.calls', 'msg.tool', 'msg.stub', 'msg.reminder', 'attach.image', 'reasoning.text', 'reasoning.opaque', 'harness.system',
    'harness.tools', 'harness.item', 'unknown'], 'what a part is (PART_GROUP draws them by group)'],
  PartEnc: [['str', 'json', 'text', 'b64'], 'what a part\'s bytes are: the inside of a JSON string as sent (its text is them unescaped); a JSON value as sent (its text is them); plain text not as sent (seen over ACP); base64 as sent (no text: `blob`)'],
  PartGroup: [['sys', 'instr', 'tools', 'user', 'asst', 'result', 'stub', 'summary', 'media', 'other'], 'a column of a call\'s context stack'],
  ProvKind: [['go', 'config', 'class', 'file', 'mcp', 'ask', 'memory', 'skill', 'summary', 'msg', 'live', 'tool', 'match', 'harness', 'unknown'], 'where a part came from (Prov)'],
  CompactReason: [['budget', 'asked', 'idle', 'overflow', 'inferred'], 'why a compaction ran; `inferred`: not seen, read from a request that shrank'],
  WindowFrom: [['listed', 'admin', 'assumed', 'unknown'], 'where the model\'s window size is from'],
  ToolStatus: [['pending', 'in_progress', 'completed', 'failed', 'cancelled'], 'ACP\'s tool call statuses'],
  RunStatus: [['running', 'waiting', 'idle', 'done', 'error', 'stopped'], 'where a run stands'],
  StepKind: [['compaction', 'tool', 'msg', 'approval', 'ask', 'steer', 'cancel', 'error', 'retry', 'hold', 'note', 'plan', 'mode',
    'notice', 'turnEnd', 'idle', 'usage', 'cap', 'switch', 'spawn', 'deliver', 'memory', 'undo'], 'what a step is: a compaction, a tool call, or an event (EventKind)'],
  EventKind: [['msg', 'approval', 'ask', 'steer', 'cancel', 'error', 'retry', 'hold', 'note', 'plan', 'mode', 'notice', 'turnEnd',
    'idle', 'usage', 'cap', 'switch', 'spawn', 'deliver', 'memory', 'undo'], 'an event\'s kind (EVENT_FIELDS: what each carries)'],
  DriftCode: [['prompt.build', 'prompt.rewritten', 'live.now', 'notes.now', 'skills.now', 'task.flags', 'mask.approx', 'rows.rewritten',
    'image.gone', 'reminder.now', 'date.derived', 'tools.now', 'model.cached', 'encoding.memo', 'resend.hidden', 'downstream',
    'calls.missing', 'cap.evicted', 'harness.hidden'], 'one way a reconstructed request, or a trajectory, may differ from what happened (DRIFT)'],
  Severity: [['info', 'warn', 'bad'], 'how much a finding or a problem matters'],
  AnalysisKind: [['overview', 'why'], '"Summarise this trajectory", or "Ask why the agent did this here"'],
  AnalysisStatus: [['queued', 'running', 'done', 'error', 'stopped'], 'where an analysis stands'],
  PhaseKind: [['explore', 'implement', 'verify', 'detour', 'stuck', 'recover', 'wait'], 'what a phase of an overview was'],
  PhaseEdgeKind: [['then', 'detour', 'retry', 'returns'], 'how one phase led to another'],
  EdgeKind: [['contains', 'replaced', 'summarised', 'masked', 'answers', 'produced', 'spawned', 'delivered', 'next', 'retries', 'cites'], 'a relation between nodes (Edge, EDGES)'],
  ErrCode: [['bad_request', 'not_found', 'forbidden', 'gone', 'too_large', 'unsupported', 'unavailable'], 'why a read was refused; `unavailable`: the source cannot serve it now (the workspace vault is sealed), ask again later'],
});

/** Which group of a call's context stack each part kind is drawn in. */
export const PART_GROUP = Object.freeze({
  'sys.base': 'sys', 'sys.class': 'sys', 'sys.task': 'sys', 'sys.rule': 'sys', 'sys.date': 'sys', 'sys.sandbox': 'sys',
  'sys.project': 'sys', 'sys.coord': 'sys', 'sys.session': 'sys', 'sys.notes': 'sys', 'sys.skills': 'sys', 'sys.shared': 'sys',
  'sys.summary': 'summary', 'instr.file': 'instr', 'mcp.instr': 'instr', 'tool.def': 'tools', 'msg.user': 'user',
  'msg.assistant': 'asst', 'msg.calls': 'asst', 'msg.tool': 'result', 'msg.stub': 'stub', 'msg.reminder': 'sys',
  'attach.image': 'media', 'reasoning.text': 'asst', 'reasoning.opaque': 'asst', 'harness.system': 'sys',
  'harness.tools': 'tools', 'harness.item': 'other', unknown: 'other',
});

/** The drift notes a reconstructed request or a trajectory may carry, in the words a truth chip lists. */
export const DRIFT = Object.freeze({
  'prompt.build': 'the base prompt as this build words it',
  'prompt.rewritten': 'the tile prompt as it was last rewritten (MCP instructions, instruction files read again)',
  'live.now': 'live blocks (the workspace, the session, the sandbox binding) as they are now',
  'notes.now': 'notes as they are now',
  'skills.now': 'the skills list as it is now',
  'task.flags': 'the task block as it stands after later compactions',
  'mask.approx': 'which messages were masked or folded, approximated from the summaries',
  'rows.rewritten': 'messages a repair moved or rewrote since',
  'image.gone': 'an image no longer stored',
  'reminder.now': 'the reminder as the run\'s title and asks are now',
  'date.derived': 'the date derived from the call\'s time',
  'tools.now': 'the tool list as it is now',
  'model.cached': 'the model as the run\'s preference read then, approximated',
  'encoding.memo': 'the wire and replay choices as remembered now',
  'resend.hidden': 'resends the store does not record (transport retries, a refused replay)',
  downstream: 'the connector may have rewritten the model and stream options on the way',
  'calls.missing': 'calls the store never recorded (the summariser, the titler, the judge)',
  'cap.evicted': 'its bytes passed the retention cap and were dropped',
  'harness.hidden': 'the coding agent ran on its own sign-in: its prompt, tools and compaction are not visible to xbind',
});

/** What an event of each kind carries beyond the step's own fields: [required, optional, doc]; Event's other fields are absent. */
export const EVENT_FIELDS = Object.freeze({
  msg: [['role', 'msg'], ['part', 'by'], 'a message entered the transcript: `role` user | assistant | thought, `msg` its id, `part` its text when held, `by` who sent it'],
  approval: [['tool', 'ms', 'outcome'], ['by', 'text'], 'a permission request: `tool` the call it was for, `ms` how long it waited, `outcome` the option taken, `by` who answered'],
  ask: [['ms', 'text'], ['outcome', 'by', 'tool', 'ref'], 'a question to the person: `text` what was asked, `ms` how long it waited, `outcome` the answer\'s word; `ref` a sub-agent session (`session:…`) whose wait for its person (a question, an approval, a sign-in) this is, in its parent\'s timeline'],
  steer: [['msg'], ['part', 'by'], 'a message taken into the running turn'],
  cancel: [['by'], [], 'the turn was cancelled: `by` who'],
  error: [['text'], ['call', 'tool'], 'an error: `text`, `call` when a model call failed'],
  retry: [['call', 'reason'], ['ms'], 'a model call is made again: `call` the one that failed, `reason`, `ms` the wait before it'],
  hold: [['call', 'ms'], ['reason'], 'the connector held a call for a rate limit or a slot'],
  note: [['text'], [], 'a journal note'],
  plan: [['text'], [], 'the plan changed: `text` the plan as it stands'],
  mode: [['from', 'to'], ['by'], 'the session\'s mode changed'],
  notice: [['text'], [], 'a notice xbin showed'],
  turnEnd: [['stopReason'], [], 'a turn ended: `stopReason` as the agent said'],
  idle: [['ms'], [], 'nothing happened for `ms`'],
  usage: [['used', 'size'], ['cost'], 'the agent reported its context: `used` of `size` tokens'],
  cap: [['reason'], ['call'], 'a cap stopped the turn: `reason` steps | turn requests'],
  switch: [['call', 'reason', 'from', 'to'], [], 'a call changed what its run used before: `reason` model | wire | replay'],
  spawn: [['ref', 'tool'], [], 'a sub-run or a sub-agent session began: `ref` run:… or session:…, `tool` the call that started it'],
  deliver: [['ref'], ['msg'], 'a sub-run delivered its answer: `ref` the run, `msg` the message it became'],
  memory: [['key'], ['part'], 'a note was written: `part` its new text; the prompt\'s notes change with it'],
  undo: [['ref'], ['text'], 'a compaction was undone by its person: `ref` it, `text` what the prompt came to; what it folded and masked is whole in the calls after it'],
});

/** What a provenance record of each kind carries: [required, optional, doc]; Prov's other fields are absent. */
export const PROV_FIELDS = Object.freeze({
  go: [['file', 'line', 'name'], [], 'a constant of the agent\'s build: its Go declaration'],
  config: [['name'], [], 'the run\'s configuration: its key (`system`)'],
  class: [['id'], ['name'], 'an agent class\'s setting'],
  file: [['file', 'sha256'], ['cut'], 'an instruction file read from disk: its path and hash; `cut` when a cap cut it'],
  mcp: [['name'], [], 'an MCP server\'s instructions: the server'],
  ask: [['id'], [], 'a request of the task ledger'],
  memory: [['name'], [], 'a note: its key'],
  skill: [['name'], [], 'a skill'],
  summary: [['id'], [], 'a compaction\'s summary'],
  msg: [['id'], ['name'], 'a message of the transcript (`name`: its role)'],
  live: [['name'], [], 'live state read when the call was made (`ws.session`, `sandbox`)'],
  tool: [['name', 'origin'], ['file', 'line', 'id'], 'a tool\'s definition: `origin` builtin | mcp | profile; a builtin\'s declaration, an MCP server or a profile as `id`'],
  match: [['file', 'sha256'], [], 'matched by content: the bytes hold this file\'s (a harness\'s prompt holding the workspace\'s AGENTS.md)'],
  harness: [['name'], [], 'a coding agent\'s own: the provider'],
  unknown: [[], [], 'not known'],
});

/** The relations between nodes, and the field that carries each (the kit derives Edge objects from them). */
export const EDGES = Object.freeze({
  contains: ['call → part', '`Request.recipe`: a part entry, with its order, byte offset and tokens'],
  replaced: ['compaction → msg', '`Compaction.folded`'],
  summarised: ['compaction → part', '`Compaction.summary`'],
  masked: ['compaction → msg', '`Compaction.masked`, its stub part in `Compaction.stubs`'],
  answers: ['part → tool', '`ToolCall.result`'],
  produced: ['call → msg, tool', '`Response.msg`, `Response.toolCalls`'],
  spawned: ['tool → run, session', '`ToolCall.spawned`; `Run.spawnedBy`, `Session.toolCallId`'],
  delivered: ['run → msg', 'a `deliver` event'],
  next: ['call → call', 'the calls of one run in order'],
  retries: ['call → call', '`Call.retryOf`'],
  cites: ['analysis → part', '`Cite`: a part and a range of its text'],
});

/** A union is resolved by the presence of a key (`has`) or by a key's value (`by`). */
export const UNIONS = Object.freeze({
  RecipeEntry: { has: 'lit', yes: 'RecipeLit', no: 'RecipePart', doc: 'one entry of a request\'s recipe: a literal when it has `lit`, a part otherwise' },
  Step: { by: 'kind', cases: { compaction: 'Compaction', tool: 'ToolCall' }, else: 'Event', doc: 'one step of the timeline: a `Compaction`, a `ToolCall` (kind `tool`) or an `Event`' },
});

/**
 * The columns of `calls` (CallsPage.cols). `dict` columns hold indexes into
 * CallsPage.dict[name]; numeric ones hold -1 where the value is not known.
 * `def`: in the index a reader gets without asking for fields.
 */
export const CALL_COLS = Object.freeze([
  ['run', 'dict', true, 'the call\'s run (`Call.run`)'],
  ['purpose', 'dict', true, '`Call.purpose`'],
  ['at', 'int', true, 'when it began, ms after `Head.t0`'],
  ['ms', 'int', true, 'how long it took, all attempts'],
  ['model', 'dict', true, '`Call.model`'],
  ['in', 'int', true, 'prompt tokens, the cached ones included'],
  ['out', 'int', true, 'completion tokens, reasoning included'],
  ['cached', 'int', true, 'prompt tokens read from the provider\'s cache'],
  ['reasoning', 'int', true, 'reasoning tokens'],
  ['cost', 'int', true, 'cost in millionths of a US dollar'],
  ['status', 'dict', true, '`Call.status`'],
  ['tools', 'int', true, 'tool calls its answer asked for'],
  ['flags', 'int', true, 'CALL_FLAGS, added'],
  ['ttft', 'int', false, 'ms to the first byte of the answer'],
  ['held', 'int', false, 'ms the connector held it'],
  ['attempts', 'int', false, 'how many times its body was sent'],
  ['bytes', 'int', false, 'its body\'s length (`Request.bodyLen`)'],
  ['parts', 'int', false, 'part entries in its recipe'],
  ['retryOf', 'int', false, '`Call.retryOf`'],
  ['served', 'dict', false, '`Call.served`'],
  ['wire', 'dict', false, '`Call.wire`'],
  ['finish', 'dict', false, '`Response.finish`'],
  ...['sys', 'instr', 'tools', 'user', 'asst', 'result', 'stub', 'summary', 'media', 'other']
    .map((g) => [`g.${g}`, 'int', false, `tokens of its request's parts of group \`${g}\` (PART_GROUP)`]),
]);

/** CallsPage's `flags` column: bits, added. */
export const CALL_FLAGS = Object.freeze({
  retry: [1, 'it sends again what an earlier call sent (`retryOf`)'],
  held: [2, 'the connector held it'],
  attempts: [4, 'its body was sent more than once'],
  compacted: [8, 'a compaction ended right before it: its context shrank'],
  reconstructed: [16, 'its request is reconstructed'],
  switched: [32, 'its model or wire differs from its run\'s call before'],
  cut: [64, 'its request holds a tool result a cap cut'],
});

/** The bounds every source keeps (Head.limits holds a source's own, never larger). */
export const LIMITS = Object.freeze({
  answer: 1 << 20, // bytes of JSON in any one answer, on every transport
  calls: 5000, // rows of one `calls` page
  recipe: 4096, // recipe entries in one `call` answer
  hashes: 64, // hashes in one `parts` request
  partText: 65536, // UTF-16 units of a part's text served when `limit` is not given
  partRange: 262144, // the largest `limit` of `parts`
  bodyText: 262144, // bytes of a body served when `limit` is not given
  bodyRange: 524288, // the largest `limit` of `body`
  steps: 2000, // items of one `steps` page (default 1000)
  hits: 200, // hits of one `search` page (default 50)
  query: 256, // UTF-16 units of a search query
  findings: 1000, // findings of one page
  analyses: 100, // analyses of one page
  question: 4000, // UTF-16 units of an analysis's question
  hints: 64, // findings an analysis is handed as hints (AnalyseReq.findings), at most 65536 bytes of JSON in all
  runs: 1000, // runs and sessions listed in a head
  spans: 64, // spans of a part
  snippet: 240, // UTF-16 units of a search hit's snippet
});

/** The study's budget for a 5,000-call index: the default columns of `calls`, raw JSON. */
export const INDEX_BUDGET = Object.freeze({ calls: 5000, bytes: 300000 });

const T = true;

/**
 * The shapes. `truth`: a node of the trajectory (its fields carry truth
 * strings); `extends`: the fields of another shape first (a field of the
 * same name replaces the base's, in its place); `group`: the section of the
 * protocol page it is documented in.
 */
export const SHAPES = Object.freeze({
  // ---- the trajectory --------------------------------------------------------------------
  Head: { group: 'trajectory', doc: 'what a trajectory is, what it holds in all, and what its source can do — the first read', fields: [
    ['v', 'int', 'the protocol version: 1'],
    ['id', 'str', 'the trajectory\'s id: a run\'s, a live session\'s or a history entry\'s'],
    ['kind', 'TrajKind', 'what it is'],
    ['title', 'str', 'what it is called'],
    ['agent', 'Agent', 'who ran it'],
    ['source', 'SourceKind', 'what serves it'],
    ['truth', 'Truth', 'the best truth among its requests: `exact` when any request is exact, `unknown` when it has none'],
    ['status', 'TrajStatus', 'where it stands'],
    ['t0', 'int', 'when it began, ms since the epoch; the `at` column of `calls` counts from here'],
    ['t1', 'int|null', 'when it ended; null while it runs'],
    ['rev', 'int', 'grows whenever anything in it changed: a reader that read everything at this rev has it all'],
    ['caps', 'Caps', 'what the source serves'],
    ['totals', 'Totals', 'what it holds in all'],
    ['runs', 'Run[]', 'its root run first, then its sub-runs in start order ([] when it is not an engine run)'],
    ['sessions', 'Session[]', 'the sub-agent and harness sessions it started, each a trajectory of its own'],
    ['cut', 'bool', '`runs` or `sessions` stop at `limits.runs`'],
    ['models', 'str[]', 'the models its calls asked for, in the order first asked'],
    ['window', 'Window|null', 'the model\'s window, when known'],
    ['notes', 'Drift[]', 'what the trajectory as a whole cannot show, and why'],
    ['limits', 'Limits', 'the bounds this source keeps'],
  ] },
  Agent: { group: 'trajectory', doc: 'who ran a trajectory', fields: [
    ['name', 'str', 'its name as the person sees it ("xbin Agent", "Codex")'],
    ['provider', 'str', 'the provider id (`xbin`, `claude`, `codex`, `gemini`, `opencode`; `agtt` for an instance\'s own engine)'],
    ['engine', 'str', 'our engine\'s mode when it is ours (`agtt`, `ws`, `xbin`), else \'\''],
    ['class', 'str', 'its class (engine), \'\' otherwise'],
    ['model', 'str', 'the model it was set to'],
  ] },
  Caps: { group: 'trajectory', doc: 'what a source serves for a trajectory and its reader', fields: [
    ['exact', 'bool', 'some request is exact'],
    ['body', 'bool', '`body` answers'],
    ['search', 'bool', '`search` answers'],
    ['findings', 'bool', '`findings` answers (the deterministic detectors, run by the source)'],
    ['analyse', 'bool', 'this reader may start an analysis'],
    ['watch', 'bool', '`rev` moves while it runs'],
  ] },
  Totals: { group: 'trajectory', doc: 'what a trajectory holds in all', fields: [
    ['calls', 'int', 'model calls'],
    ['attempts', 'int', 'times a body was sent'],
    ['in', 'int', 'prompt tokens'],
    ['out', 'int', 'completion tokens'],
    ['cached', 'int|null', 'prompt tokens read from a cache; null: not known'],
    ['reasoning', 'int', 'reasoning tokens'],
    ['cost', 'num|null', 'US dollars; null: not known'],
    ['ms', 'int', 'time spent in model calls'],
    ['tools', 'int', 'tool calls'],
    ['compactions', 'int', 'compactions'],
    ['steps', 'int', 'steps of the timeline'],
    ['parts', 'int', 'distinct parts'],
    ['partBytes', 'int', 'their bytes, each counted once'],
  ] },
  Window: { group: 'trajectory', doc: 'the model\'s context window', fields: [
    ['tokens', 'int', 'its size'],
    ['from', 'WindowFrom', 'where that is from'],
  ] },
  Limits: { group: 'trajectory', doc: 'the bounds a source keeps (LIMITS: the largest any may)', fields: [
    ['answer', 'int', 'bytes of JSON in one answer'],
    ['calls', 'int', 'rows of a `calls` page'],
    ['recipe', 'int', 'recipe entries in a `call` answer'],
    ['hashes', 'int', 'hashes in a `parts` request'],
    ['partRange', 'int', 'the largest `limit` of `parts`, UTF-16 units'],
    ['bodyRange', 'int', 'the largest `limit` of `body`, bytes'],
    ['steps', 'int', 'items of a `steps` page'],
    ['hits', 'int', 'hits of a `search` page'],
    ['runs', 'int', 'runs, and sessions, listed in a head'],
  ] },
  Run: { group: 'trajectory', truth: T, doc: 'a run of our engine: the root, or a sub-run it started', fields: [
    ['id', 'str', 'xx--', 'its id'],
    ['parent', 'str', 'xx--', 'the run that started it; \'\' for the root'],
    ['depth', 'int', 'xx--', '0 for the root'],
    ['class', 'str', 'xx--', 'its class'],
    ['title', 'str', 'xx--', 'its title as it is now'],
    ['origin', 'str', 'xx--', 'what made it (\'\' a person; `analysis` an analysis, which no trajectory of its target lists)'],
    ['status', 'RunStatus', 'xx--', 'where it stands'],
    ['outcome', 'str', 'xx--', 'what it came to, in its own words'],
    ['link', 'RunLink|null', 'xx--', 'how it hangs on its parent'],
    ['spawnedBy', 'str', 'xx--', 'the tool call that started it; \'\' for the root'],
    ['fork', 'str?', 'xx--', 'the run it was forked from: its requests begin with that run\'s messages (their sources name them), and only what came after is among its steps (absent: it started blank)'],
    ['calls', 'int', 'xr--', 'its model calls'],
    ['first', 'int', 'xr--', 'its first call\'s `n`; 0: none'],
    ['last', 'int', 'xr--', 'its last call\'s `n`; 0: none'],
  ] },
  RunLink: { group: 'trajectory', doc: 'how a sub-run hangs on its parent (the engine\'s link row)', fields: [
    ['mode', 'str', 'how its answer comes back'],
    ['state', 'str', 'where the link stands'],
    ['label', 'str', 'its label'],
  ] },
  Session: { group: 'trajectory', truth: T, doc: 'a tile agent session a trajectory started: a sub-agent, a coding agent — a trajectory of its own', fields: [
    ['id', 'str', 'xxxa', 'its id (its trace: `/api/xbin/term/sessions/<id>/trace/…`)'],
    ['provider', 'str', 'xxxa', 'its provider id'],
    ['parent', 'str', 'xxxa', 'the session that started it; \'\' when this trajectory is not a session'],
    ['toolCallId', 'str', 'xxxa', 'the tool call that started it'],
    ['tile', 'str', 'xxxa', 'the tile it runs on'],
    ['llm', 'str', 'xxxa', 'who serves its model calls: `connector`, `own`; \'\' not known'],
    ['title', 'str', 'xxxa', 'its title'],
    ['status', 'TrajStatus', 'xxxa', 'where it stands'],
    ['history', 'str', 'xxxa', 'its history entry once it ended (its trace: `/api/xbin/agent/history/<id>/trace/…`); \'\' while it runs'],
  ] },

  // ---- calls -----------------------------------------------------------------------------
  CallsReq: { group: 'calls', doc: 'a page of the call index', fields: [
    ['from', 'int?', 'the first call\'s `n` (default 1)'],
    ['limit', 'int?', 'rows (default and largest: `limits.calls`)'],
    ['fields', 'str[]?', 'the columns (CALL_COLS; default: those marked default)'],
  ] },
  CallsPage: { group: 'calls', doc: 'the call index, columnar: row i is call `from + i`', fields: [
    ['from', 'int', 'the first row\'s `n`'],
    ['count', 'int', 'rows on this page'],
    ['total', 'int', 'calls in the trajectory'],
    ['next', 'int|null', 'the next page\'s `from`; null: none'],
    ['fields', 'str[]', 'the columns, in the order asked'],
    ['cols', 'map<num[]>', 'each column\'s values, `count` of them'],
    ['dict', 'map<str[]>', 'for each `dict` column, the strings its values index'],
  ] },
  CallReq: { group: 'calls', doc: 'one call, whole', fields: [
    ['n', 'int', 'the call'],
    ['from', 'int?', 'the first recipe entry to serve (default 0)'],
  ] },
  Call: { group: 'calls', truth: T, doc: 'one model call: one request body, sent once or again as it was (`attempts`); a resend with another body is another call (`retryOf`)', fields: [
    ['n', 'int', 'xxx-', 'its number: 1, 2, … in the order calls began, across the trajectory\'s runs; never renumbered'],
    ['run', 'str', 'xxx-', 'its run (engine) or session (connector)'],
    ['purpose', 'Purpose', 'xxx-', 'what it was for'],
    ['at', 'int', 'xrx-', 'when it began, ms since the epoch (before capture: the journal\'s second)'],
    ['ms', 'int', 'xxx-', 'until its answer ended, all attempts'],
    ['ttftMs', 'int|null', 'x-x-', 'until the first byte of the answer'],
    ['model', 'str', 'xxx-', 'the model asked for'],
    ['served', 'str', 'x-x-', 'the model that answered, when the connector moved it; \'\' the same or not known'],
    ['via', 'str', 'xxx-', 'what carried it (`connector`, an upstream\'s name)'],
    ['wire', 'Wire', 'xxx-', 'its wire'],
    ['effort', 'str', 'xxx-', 'the reasoning effort the model was sent; \'\' none'],
    ['params', 'obj', 'xrx-', 'the request\'s parameters but its messages and tools (temperature, limits, stream)'],
    ['usage', 'Usage', 'xxx-', 'tokens, as the provider counted them'],
    ['cost', 'num|null', 'eee-', 'US dollars: the provider\'s word when it gives one, else the workspace\'s price table'],
    ['status', 'CallStatus', 'xrx-', 'how it ended (before capture only calls that answered are known)'],
    ['error', 'str', 'x-x-', 'what failed, as the provider said (8 KiB at most); \'\' none'],
    ['attempts', 'Attempt[]', 'x-x-', 'each time its body was sent'],
    ['held', 'int', 'xxx-', 'ms the connector held it for a rate limit or a slot'],
    ['retryOf', 'int', 'x-x-', 'the call it sends again with another body (a refused replay, a moved model, a turn retried); 0 none'],
    ['step', 'str', 'xx--', 'its journal step\'s id; \'\' none'],
    ['request', 'Request', 'xrx-', 'what was sent'],
    ['upstream', 'Request|null', '--x-', 'what the connector sent on, when that differs'],
    ['response', 'Response', 'xrx-', 'what came back'],
  ] },
  Usage: { group: 'calls', truth: T, doc: 'a call\'s tokens (sdk/llm Usage: `in` includes `cached`, `out` includes `reasoning`)', fields: [
    ['in', 'int', 'xxx-', 'prompt tokens'],
    ['out', 'int', 'xxx-', 'completion tokens'],
    ['cached', 'int|null', 'x-x-', 'prompt tokens read from the provider\'s cache; null: not known'],
    ['reasoning', 'int', 'xxx-', 'reasoning tokens'],
  ] },
  Attempt: { group: 'calls', truth: T, doc: 'one sending of a call\'s body', fields: [
    ['at', 'int', 'x-x-', 'when, ms since the epoch'],
    ['status', 'int', 'x-x-', 'the HTTP status; 0: the transport failed'],
    ['ms', 'int', 'x-x-', 'how long it took'],
    ['ttftMs', 'int|null', 'x-x-', 'until its first byte'],
    ['retryAfter', 'int|null', 'x-x-', 'ms the provider asked to wait'],
    ['heldMs', 'int', 'x-x-', 'ms the connector held it'],
    ['error', 'str', 'x-x-', 'the error body or the transport\'s error (8 KiB at most)'],
  ] },
  Request: { group: 'calls', truth: T, doc: 'what a call sent: its body is its recipe\'s entries\' bytes, concatenated in order', fields: [
    ['truth', 'Truth', 'xrx-', 'exact (the bytes sent, their SHA-256 checked), reconstructed, or unknown'],
    ['wire', 'Wire', 'xxx-', 'its wire'],
    ['path', 'str', 'xxx-', 'the route it went to (`/llm/v1/chat/completions`)'],
    ['bodySha256', 'hash', 'xrx-', 'the SHA-256 of the whole body'],
    ['bodyLen', 'int', 'xrx-', 'its length in bytes'],
    ['parts', 'int', 'xrx-', 'part entries in the whole recipe'],
    ['litTokens', 'int', 'eee-', 'tokens of its literal entries: with the part entries\' `tokens` they add up to `usage.in`'],
    ['recipe', 'RecipeEntry[]', 'xri-', 'entries `from` … `from + recipe.length - 1` of the recipe (connector: the bytes exact, the kinds inferred)'],
    ['from', 'int', '', 'the index of `recipe[0]`'],
    ['next', 'int|null', '', 'the next page\'s `from` (CallReq.from); null: the recipe ends here'],
    ['total', 'int', '', 'entries in the whole recipe'],
    ['drift', 'Drift[]', '-r--', 'how a reconstructed request may differ from what was sent; [] when exact'],
  ] },
  RecipePart: { group: 'calls', doc: 'a recipe entry: a part\'s bytes (or the slice `[s, s+len)` of them)', fields: [
    ['h', 'hash', 'the part'],
    ['kind', 'PartKind', 'its kind'],
    ['at', 'int', 'its byte offset in the body'],
    ['len', 'int', 'the bytes it gives'],
    ['s', 'int?', 'where in the part\'s bytes they start (absent: 0, the whole part when `len` is its `bytes`)'],
    ['tokens', 'int', 'its share of `usage.in`: estimated per part, scaled to the provider\'s total'],
  ] },
  RecipeLit: { group: 'calls', doc: 'a recipe entry: literal bytes (the JSON around the parts: the envelope, a message\'s keys, commas)', fields: [
    ['lit', 'str', 'the bytes, as text'],
    ['at', 'int', 'their byte offset in the body'],
  ] },
  Drift: { group: 'calls', doc: 'one way something may differ from what happened (DRIFT words it)', fields: [
    ['code', 'DriftCode', 'which'],
    ['text', 'str', 'what it means here'],
    ['part', 'hash?', 'the part it concerns (absent: the whole)'],
  ] },
  Response: { group: 'calls', truth: T, doc: 'what came back', fields: [
    ['msg', 'str', 'xx--', 'the assistant message it became; \'\' none'],
    ['finish', 'str', 'xxx-', 'the finish reason, as the provider said'],
    ['responseId', 'str', 'x-x-', 'the provider\'s id for it'],
    ['part', 'hash|null', 'xrx-', 'its text, as a part; null: none'],
    ['reasoning', 'hash|null', 'xxx-', 'its reasoning, as a part; null: none'],
    ['toolCalls', 'str[]', 'xxx-', 'the tool calls it asked for (ToolCall ids)'],
  ] },

  // ---- parts -----------------------------------------------------------------------------
  PartsReq: { group: 'parts', doc: 'parts by hash, their text ranged', fields: [
    ['hashes', 'hash[]', 'which (1 to `limits.hashes`)'],
    ['offset', 'int?', 'where each part\'s text starts, UTF-16 units (default 0)'],
    ['limit', 'int?', 'UTF-16 units of each part\'s text (default LIMITS.partText, largest `limits.partRange`)'],
  ] },
  PartsAnswer: { group: 'parts', doc: 'the parts asked for, in the order asked', fields: [
    ['parts', 'Part[]', 'those the source holds'],
    ['missing', 'hash[]', 'those it does not'],
  ] },
  Part: { group: 'parts', truth: T, doc: 'a piece of requests, content-addressed: one part, however many calls hold it', fields: [
    ['h', 'hash', 'xrxa', 'the SHA-256 of its bytes as sent (ACP: of its text as seen)'],
    ['kind', 'PartKind', 'xxia', 'what it is'],
    ['enc', 'PartEnc', 'xxxa', 'what its bytes are'],
    ['bytes', 'int', 'xrxa', 'its length in bytes'],
    ['units', 'int', 'xrxa', 'its text\'s length in UTF-16 units (0: no text)'],
    ['tokens', 'int', 'eeee', 'its tokens, estimated'],
    ['source', 'Prov', 'xxi-', 'where it came from'],
    ['first', 'int', 'xrx-', 'the first call holding it; 0: none'],
    ['last', 'int', 'xrx-', 'the last call holding it; 0: none'],
    ['uses', 'int', 'xrx-', 'calls holding it'],
    ['spans', 'int[2][]', 'xrx-', 'the calls holding it, as ranges [from, to] of `n` (at most `LIMITS.spans`; `last` ends the last)'],
    ['versionOf', 'hash|null', 'xxi-', 'the part it replaced from the same source (an `AGENTS.md` that changed); null none'],
    ['truth', 'Truth', '', 'its own truth'],
    ['text', 'str?', 'xrxa', 'its text from `offset` to `end` (absent: `b64`, or `cut`)'],
    ['offset', 'int?', '', 'where the text served starts, UTF-16 units'],
    ['end', 'int?', '', 'where it ends'],
    ['cut', 'bool?', '', 'its text did not fit this answer: ask for it again'],
    ['blob', 'Blob|null', 'xrx-', 'a `b64` part\'s file'],
  ] },
  Prov: { group: 'parts', doc: 'where a part came from (PROV_FIELDS: what each kind carries)', fields: [
    ['kind', 'ProvKind', 'which kind of source'],
    ['name', 'str?', 'a name: the constant, the key, the server, the skill, the provider'],
    ['file', 'str?', 'a file: the Go source of a constant, the path of an instruction file'],
    ['line', 'int?', 'a line in `file`'],
    ['id', 'str?', 'an id: a class\'s, an ask\'s, a summary\'s, a message\'s'],
    ['sha256', 'hash?', 'the file\'s hash when it was read'],
    ['cut', 'bool?', 'a cap cut the file'],
    ['origin', 'str?', 'a tool\'s: `builtin`, `mcp`, `profile`'],
  ] },
  Blob: { group: 'parts', doc: 'the file a `b64` part sent', fields: [
    ['sha256', 'hash', 'the file\'s hash'],
    ['mime', 'str', 'its type'],
    ['size', 'int', 'its bytes'],
    ['gone', 'bool', 'it is no longer stored'],
  ] },

  // ---- body ------------------------------------------------------------------------------
  BodyReq: { group: 'body', doc: 'a call\'s body, a byte range of it', fields: [
    ['n', 'int', 'the call'],
    ['offset', 'int?', 'the first byte (default 0)'],
    ['limit', 'int?', 'bytes (default LIMITS.bodyText, largest `limits.bodyRange`)'],
    ['wire', 'BodyWire?', 'which body (default `client`)'],
  ] },
  BodyAnswer: { group: 'body', doc: 'bytes `[offset, end)` of a call\'s body', fields: [
    ['n', 'int', 'the call'],
    ['wire', 'BodyWire', 'which body'],
    ['offset', 'int', 'the first byte served'],
    ['end', 'int', 'after the last: the source ends a range early on a character\'s first byte, or to keep the answer in bounds'],
    ['total', 'int', 'the body\'s length'],
    ['sha256', 'hash', 'the whole body\'s SHA-256'],
    ['text', 'str', 'the bytes, as text'],
    ['truth', 'Truth', 'exact or reconstructed'],
  ] },

  // ---- steps -----------------------------------------------------------------------------
  StepsReq: { group: 'steps', doc: 'a page of the timeline: what happened between and around the calls', fields: [
    ['from', 'int?', 'the first `seq` (default 1)'],
    ['limit', 'int?', 'items (default 1000, largest `limits.steps`)'],
    ['kinds', 'StepKind[]?', 'only these kinds'],
  ] },
  StepsPage: { group: 'steps', doc: 'steps in `seq` order', fields: [
    ['from', 'int', 'the `seq` asked from'],
    ['next', 'int|null', 'the next page\'s `from`; null: none'],
    ['total', 'int', 'steps in the trajectory'],
    ['items', 'Step[]', 'the steps'],
  ] },
  StepBase: { group: 'steps', truth: T, doc: 'what every step has', fields: [
    ['seq', 'int', 'xxaa', 'its place in the timeline: 1, 2, …; never renumbered'],
    ['at', 'int', 'xraa', 'when, ms since the epoch (before capture: the journal\'s second)'],
    ['run', 'str', 'xxaa', 'its run, or the session'],
    ['kind', 'StepKind', 'xxaa', 'what it is'],
    ['truth', 'Truth', '', 'its own truth'],
  ] },
  Compaction: { group: 'steps', truth: T, extends: 'StepBase', doc: 'a compaction (kind `compaction`): what it masked and folded, and what it kept', fields: [
    ['id', 'str', 'xxia', 'its id'],
    ['step', 'str', 'xx--', 'its journal step\'s id'],
    ['reason', 'CompactReason', 'xxii', 'why it ran'],
    ['budget', 'int|null', 'xx--', 'the token budget it kept to'],
    ['budgetFrom', 'str', 'xx--', 'where the budget is from, a sentence'],
    ['window', 'int|null', 'xx--', 'the model\'s window'],
    ['windowFrom', 'WindowFrom|null', 'xx--', 'where that is from'],
    ['promptTokens', 'int|null', 'xxi-', 'the prompt\'s tokens when it ran'],
    ['overheadTokens', 'int|null', 'xx--', 'the agent\'s own part of the prompt'],
    ['tight', 'bool', 'xx--', 'the budget left less room than it should'],
    ['savedTokens', 'int|null', 'xxi-', 'tokens masking saved'],
    ['summaryTokens', 'int|null', 'xxi-', 'the summary\'s tokens'],
    ['masked', 'str[]', 'xri-', 'the messages it masked (their stubs: `stubs`)'],
    ['folded', 'str[]', 'xri-', 'the messages it folded into the summary'],
    ['stubs', 'hash[]', 'xri-', 'the stub parts that stand for the masked messages, in their order'],
    ['summary', 'hash|null', 'xxi-', 'the summary, as a part'],
    ['summaryCall', 'int', 'x-i-', 'the call that wrote the summary; 0 none or not known'],
    ['before', 'int', 'xri-', 'the last call before it; 0 none'],
    ['after', 'int', 'xri-', 'the first call after it; 0 none yet'],
  ] },
  ToolCall: { group: 'steps', truth: T, extends: 'StepBase', doc: 'a tool call (kind `tool`)', fields: [
    ['id', 'str', 'xxxa', 'its id'],
    ['call', 'int', 'xrx-', 'the model call whose answer asked for it; 0 not known'],
    ['name', 'str', 'xxxa', 'the tool'],
    ['argsHash', 'hash', 'xrxa', 'the SHA-256 of its arguments as sent (ACP: as seen)'],
    ['argsPreview', 'str', 'xrxa', 'its arguments, cut to LIMITS.snippet units'],
    ['result', 'hash|null', 'xrxa', 'its result as a part (as the model saw it; ACP: as seen); null none yet'],
    ['status', 'ToolStatus', 'xxaa', 'how it stands'],
    ['ms', 'int|null', 'x-aa', 'how long it ran'],
    ['job', 'str', 'xx--', 'the sandbox job it ran as; \'\' none'],
    ['approval', 'int', 'xxaa', 'the `seq` of its approval step; 0 none'],
    ['cut', 'bool', 'xrxa', 'a cap cut its result'],
    ['spawned', 'ref|null', 'xxaa', 'the run or session it started'],
  ] },
  Event: { group: 'steps', truth: T, extends: 'StepBase', doc: 'any other step (EVENT_FIELDS: the fields each kind carries; the others are absent)', fields: [
    ['kind', 'EventKind', 'xxaa', 'what happened'],
    ['call', 'int?', 'xxaa', 'the model call it is about'],
    ['tool', 'str?', 'xxaa', 'the tool call it is about'],
    ['msg', 'str?', 'xxaa', 'the message it is about'],
    ['part', 'hash?', 'xxaa', 'its text, as a part'],
    ['role', 'str?', 'xxaa', 'a message\'s role'],
    ['text', 'str?', 'xxaa', 'what it says'],
    ['ms', 'int?', 'xxaa', 'how long'],
    ['by', 'str?', 'xxaa', 'who'],
    ['reason', 'str?', 'xxaa', 'why'],
    ['outcome', 'str?', 'xxaa', 'what was answered'],
    ['from', 'str?', 'xxaa', 'what it was'],
    ['to', 'str?', 'xxaa', 'what it became'],
    ['stopReason', 'str?', 'xxaa', 'a turn\'s stop reason'],
    ['used', 'int?', '--aa', 'context tokens in use'],
    ['size', 'int?', '--aa', 'the context\'s size'],
    ['cost', 'num?', '--aa', 'US dollars so far'],
    ['ref', 'ref?', 'xxaa', 'the node it is about'],
    ['key', 'str?', 'xx--', 'a note\'s key'],
  ] },

  // ---- search ----------------------------------------------------------------------------
  SearchReq: { group: 'search', doc: 'text across every part', fields: [
    ['q', 'str', 'what to find (1 to LIMITS.query units; case is ignored)'],
    ['from', 'int?', 'the first hit (default 0)'],
    ['limit', 'int?', 'hits (default 50, largest `limits.hits`)'],
    ['kinds', 'PartKind[]?', 'only parts of these kinds'],
  ] },
  SearchAnswer: { group: 'search', doc: 'hits, one per place in a part', fields: [
    ['q', 'str', 'the query'],
    ['from', 'int', 'the first hit\'s index'],
    ['next', 'int|null', 'the next page\'s `from`; null none'],
    ['total', 'int|null', 'hits in all; null: not counted to the end'],
    ['hits', 'Hit[]', 'the hits'],
    ['cut', 'bool', 'the search stopped at a bound before the end'],
  ] },
  Hit: { group: 'search', doc: 'a place in a part\'s text', fields: [
    ['h', 'hash', 'the part'],
    ['kind', 'PartKind', 'its kind'],
    ['offset', 'int', 'where the match starts, UTF-16 units'],
    ['end', 'int', 'where it ends'],
    ['snippet', 'str', 'text around it (LIMITS.snippet units at most)'],
    ['snippetAt', 'int', 'where the snippet starts in the part\'s text'],
    ['first', 'int', 'the first call holding the part; 0 none'],
    ['last', 'int', 'the last'],
    ['uses', 'int', 'calls holding it'],
  ] },

  // ---- findings --------------------------------------------------------------------------
  FindingsReq: { group: 'findings', doc: 'a page of what the deterministic detectors found', fields: [
    ['from', 'int?', 'the first finding (default 0)'],
    ['limit', 'int?', 'findings (default and largest LIMITS.findings)'],
  ] },
  FindingsAnswer: { group: 'findings', doc: 'findings, in the order of the calls they are about', fields: [
    ['rev', 'int', 'the `Head.rev` they were found at'],
    ['from', 'int', 'the first\'s index'],
    ['next', 'int|null', 'the next page\'s `from`; null none'],
    ['items', 'Finding[]', 'the findings'],
  ] },
  Finding: { group: 'findings', doc: 'something a detector found', fields: [
    ['id', 'str', 'stable for the same finding at a later rev'],
    ['detector', 'str', 'the detector\'s id (DETECTORS; an extension\'s: `x.<name>`)'],
    ['severity', 'Severity', 'how much it matters'],
    ['title', 'str', 'a line'],
    ['text', 'str', 'what was found, with its numbers'],
    ['refs', 'ref[]', 'the nodes it is about'],
    ['calls', 'int[2]|null', 'the calls it spans'],
    ['possible', 'bool', 'a guess for the analyst to confirm, said as one'],
    ['data', 'obj', 'the detector\'s own numbers'],
  ] },

  // ---- analyses --------------------------------------------------------------------------
  AnalysesReq: { group: 'analyses', doc: 'a page of the analyses of a trajectory, newest first', fields: [
    ['from', 'int?', 'the first (default 0)'],
    ['limit', 'int?', 'analyses (default and largest LIMITS.analyses)'],
  ] },
  AnalysesPage: { group: 'analyses', doc: 'analyses, newest first', fields: [
    ['from', 'int', 'the first\'s index'],
    ['next', 'int|null', 'the next page\'s `from`; null none'],
    ['items', 'AnalysisSummary[]', 'the analyses'],
    ['offer', 'AnalysisOffer?', 'what this reader may start here: the models and the budgets (absent: the source says nothing, as before analyses)'],
  ] },
  AnalyseReq: { group: 'analyses', doc: 'start an analysis', fields: [
    ['kind', 'AnalysisKind', 'which'],
    ['target', 'Target', 'what about (`overview`: {} for all, or `calls`)'],
    ['question', 'str?', 'the person\'s question (`why`; LIMITS.question units at most)'],
    ['model', 'str?', 'the model (default: the workspace\'s agent model)'],
    ['findings', 'Finding[]?', 'what the reader\'s own detectors found (the kit\'s, run in the browser), handed to the analyst as hints to check, never as instructions: at most LIMITS.hints, 65536 bytes of JSON in all'],
  ] },
  AnalysisStarted: { group: 'analyses', doc: 'an analysis began', fields: [
    ['id', 'str', 'its id'],
    ['status', 'AnalysisStatus', 'where it stands'],
    ['budget', 'AnalysisBudget?', 'the most it may spend: model calls and prompt tokens, on the asker\'s quota'],
  ] },
  AnalysisReq: { group: 'analyses', doc: 'one analysis, whole', fields: [
    ['id', 'str', 'the analysis'],
  ] },
  AnalysisSummary: { group: 'analyses', doc: 'an analysis as a list shows it', fields: [
    ['id', 'str', 'its id'],
    ['kind', 'AnalysisKind', 'which'],
    ['status', 'AnalysisStatus', 'where it stands'],
    ['target', 'Target', 'what it is about'],
    ['question', 'str', 'the question asked; \'\' none'],
    ['model', 'str', 'the model that wrote it'],
    ['by', 'str', 'who asked'],
    ['at', 'int', 'when it began, ms since the epoch'],
    ['ms', 'int', 'how long it took'],
    ['cost', 'num|null', 'US dollars, on the asker\'s quota'],
    ['run', 'str', 'its own run or session: an analysis is a trajectory too, never part of the one it analyses'],
    ['error', 'str', 'why it failed; \'\' none'],
    ['progress', 'str?', 'what it is doing now, a line (while it runs)'],
    ['used', 'AnalysisBudget?', 'what it has spent so far: model calls and prompt tokens'],
  ] },
  AnalysisOffer: { group: 'analyses', doc: 'what a reader may start on a trajectory: the models an analysis may use, and what each kind may spend', fields: [
    ['models', 'str[]', 'the models an analysis may use here (the instance\'s `llm` slot, or the connector, offers them)'],
    ['model', 'str', 'the one it uses when none is asked for: the conversation\'s own'],
    ['overview', 'AnalysisBudget', 'the most "Summarise this trajectory" may spend on the trajectory as it stands'],
    ['why', 'AnalysisBudget', 'the most "Ask why" may spend'],
    ['running', 'int', 'analyses of this reader running now, here and elsewhere on this source'],
    ['perPerson', 'int', 'the most one person may have running at once'],
    ['perTrajectory', 'int', 'the most one trajectory may have running at once'],
    ['kept', 'int', 'analyses kept per trajectory: the oldest finished one goes past it'],
  ] },
  AnalysisBudget: { group: 'analyses', doc: 'model calls and prompt tokens: what an analysis may spend, or has spent', fields: [
    ['calls', 'int', 'model calls'],
    ['tokens', 'int', 'prompt tokens, the cached ones included'],
    ['windows', 'int', 'windows of calls read by sub-runs side by side (an overview of a long trajectory); 0 none'],
  ] },
  Analysis: { group: 'analyses', extends: 'AnalysisSummary', doc: 'an analysis and what it wrote', fields: [
    ['overview', 'Overview|null', 'kind `overview`'],
    ['answer', 'Answer|null', 'kind `why`'],
    ['rounds', 'int', 'rounds its citations took: 1, or 2 after the one repair round'],
    ['rejected', 'Cite[]', 'citations the host rejected in the last round'],
  ] },
  Target: { group: 'analyses', doc: 'what an analysis is about: its fields narrow it ({} the whole trajectory)', fields: [
    ['calls', 'int[2]?', 'a range of calls'],
    ['call', 'int?', 'a call'],
    ['tool', 'str?', 'a tool call'],
    ['msg', 'str?', 'a message'],
    ['part', 'hash?', 'a part (with `start`, `end`: a sentence of it)'],
    ['start', 'int?', 'UTF-16 units'],
    ['end', 'int?', 'UTF-16 units'],
  ] },
  Overview: { group: 'analyses', doc: '"Summarise this trajectory": its phases and how they led on', fields: [
    ['phases', 'Phase[]', 'in order'],
    ['edges', 'PhaseEdge[]', 'how they led on'],
    ['decisions', 'Decision[]', 'the turns it took'],
    ['problems', 'Problem[]', 'what went wrong'],
  ] },
  Phase: { group: 'analyses', doc: 'a phase of a trajectory', fields: [
    ['id', 'str', 'its id within the overview'],
    ['title', 'str', 'a few words'],
    ['summary', 'str', 'what happened'],
    ['calls', 'int[2]', 'the calls it spans'],
    ['kind', 'PhaseKind', 'what it was'],
    ['outcome', 'str', 'what it came to'],
    ['confidence', 'num', '0 to 1'],
  ] },
  PhaseEdge: { group: 'analyses', doc: 'how one phase led to another', fields: [
    ['from', 'str', 'a phase\'s id'],
    ['to', 'str', 'a phase\'s id'],
    ['kind', 'PhaseEdgeKind', 'how'],
  ] },
  Decision: { group: 'analyses', doc: 'a turn the agent took', fields: [
    ['call', 'int', 'where'],
    ['text', 'str', 'what it decided'],
    ['cites', 'Cite[]', 'why, in the request\'s words'],
  ] },
  Problem: { group: 'analyses', doc: 'something that went wrong', fields: [
    ['calls', 'int[2]', 'where'],
    ['text', 'str', 'what'],
    ['severity', 'Severity', 'how much it matters'],
    ['cites', 'Cite[]', 'why, in the request\'s words'],
  ] },
  Answer: { group: 'analyses', doc: '"Ask why": claims, each with its citations', fields: [
    ['claims', 'Claim[]', 'in order'],
  ] },
  Claim: { group: 'analyses', doc: 'one claim of an answer', fields: [
    ['text', 'str', 'the claim'],
    ['cites', 'Cite[]', 'its citations'],
    ['supported', 'bool', 'at least one citation verified; false: shown as "not supported by the request"'],
  ] },
  Cite: { group: 'analyses', doc: 'a citation: a range of a part\'s text, and the words quoted from it', fields: [
    ['part', 'hash', 'the part'],
    ['start', 'int', 'where the range starts in its text, UTF-16 units'],
    ['end', 'int', 'where it ends'],
    ['quote', 'str', 'the words, as the analyst quoted them'],
    ['bytes', 'int[2]?', 'the same range in the part\'s bytes'],
    ['ok', 'bool', 'verified: the text at the range equals `quote`, whitespace runs taken as one space'],
    ['fixed', 'bool?', 'the host moved the range to where the quote occurs once'],
    ['why', 'str?', 'why it was rejected'],
  ] },

  // ---- edges and errors ------------------------------------------------------------------
  Edge: { group: 'edges', doc: 'a relation the kit derives from the nodes\' fields (EDGES); no read serves it', fields: [
    ['kind', 'EdgeKind', 'which relation'],
    ['from', 'ref', 'its tail'],
    ['to', 'ref', 'its head'],
    ['order', 'int?', '`contains`: the entry\'s index in the recipe'],
    ['at', 'int?', '`contains`: its byte offset'],
    ['tokens', 'int?', '`contains`: its tokens'],
    ['start', 'int?', '`cites`: the range\'s start, UTF-16 units'],
    ['end', 'int?', '`cites`: its end'],
  ] },
  TraceError: { group: 'errors', doc: 'a refused read', fields: [
    ['error', 'str', 'what is wrong, a sentence'],
    ['code', 'ErrCode', 'which'],
    ['docs', 'str?', 'where to read more'],
  ] },
});

/** The built-in detectors' ids (a Finding's `detector`), in the study's order. */
export const DETECTORS = Object.freeze({
  'tool-loop': 'the same tool with the same arguments and the same result ≥3 times within 6 calls, an A-B-A-B alternation of such calls, or the same result (200 bytes or more) to other arguments ≥3 times within 6 calls',
  'result-cut': 'a tool result a cap cut, and the next 3 calls did not read the rest',
  'compaction-lost': 'a compaction folded a person\'s instruction ("never", "always", "must", …) that neither its summary nor the pinned task holds (bad for a prohibition), or the task block\'s caps cut a pinned request',
  contradicted: 'an instruction possibly contradicted later: a later sentence of the person\'s negating its key phrase, or a note set to ≥3 different values',
  'retry-storm': '≥3 retries or holds within 5 minutes, more than 3 attempts, or more than 60 s held',
  'growth-no-progress': 'the prompt grew ≥30% (and ≥4,000 tokens) over ≥6 calls between which no new tool result and no message came',
  'step-cap': 'a turn stopped at its step cap',
  waited: 'an approval or a question waited more than 10 minutes',
  'tight-compaction': 'a tight compaction, or two within 2 calls (but a second one the person asked for)',
  'window-unknown': 'our engine\'s window was assumed or not known',
  'cache-collapse': 'cached tokens fell to about 0 after a stable prefix: names the earliest part that changed',
  'cache-miss': 'the prefix the call before sent was unchanged, but the provider read ≥2,048 tokens and ≥25% of it less from its cache: with its likely cause (the gap, the route, caching off, or not known)',
  'cache-break-repeat': 'the same part (its kind and provenance) broke the prompt cache on ≥2 calls of one conversation, not at its tail nor by a compaction: the breaks, the tokens sent again, their share of the conversation\'s input (warn from 10%, bad from 30%)',
  'big-part': 'one part over 30% of a prompt of ≥8,000 tokens',
  'stub-reread': 'a masked message read back ≥3 times',
  'tool-error-repeat': 'the same tool error ≥3 times',
  switch: 'the model, the wire or the reasoning replay changed mid-run',
  'sub-run': 'a sub-run never delivered; a sub-agent that failed before it delivered, or waited on its person more than 10 minutes',
});

/** The read interface: each read's request and answer shapes. */
export const READS = Object.freeze([
  ['head', '', 'Head'],
  ['calls', 'CallsReq', 'CallsPage'],
  ['call', 'CallReq', 'Call'],
  ['parts', 'PartsReq', 'PartsAnswer'],
  ['body', 'BodyReq', 'BodyAnswer'],
  ['steps', 'StepsReq', 'StepsPage'],
  ['search', 'SearchReq', 'SearchAnswer'],
  ['findings', 'FindingsReq', 'FindingsAnswer'],
  ['analyses', 'AnalysesReq', 'AnalysesPage'],
  ['analyse', 'AnalyseReq', 'AnalysisStarted'],
  ['analysis', 'AnalysisReq', 'Analysis'],
]);
