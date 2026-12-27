/**
 * trace/model/schema.js — the shapes of an agent trace, as typedefs
 * (/vendor/trace/model/schema.js, D354): the reference a builder reads for
 * every request and answer of docs/protocol/trace.md, and the nodes of a
 * trajectory — calls, parts, steps, runs, sessions — with the truth of
 * each field per source (`[truth xrx-]`: engine, before capture,
 * connector, ACP; model/shapes.js TRUTH_CODES says what each letter means).
 *
 * The typedefs below are generated from the one table, model/shapes.js
 * (`node hack/trace-docs.mjs --write`); edit the table, never them. This
 * module re-exports that table and the validator, so a page or a test
 * imports one place:
 *
 *   import { SHAPES, validate } from '/vendor/trace/model/schema.js';
 *   validate('Call', await source.call({ n: 1 }))   // [] when it has the shape
 *
 * Conventions every shape keeps:
 *   - shapes only grow: a field is never removed or given another meaning,
 *     and a reader ignores fields it does not know;
 *   - a required field is always present: '' / 0 / [] / null say "none" or
 *     "not known" as its doc says; an optional one (`[name]`) may be absent;
 *   - times are ms since the epoch, durations ms; money is US dollars;
 *   - text offsets are UTF-16 code units (a JS string's), byte offsets are
 *     into UTF-8 bytes as sent; hashes are SHA-256, lowercase hex;
 *   - a ref names a node: `call:12`, `part:<hash>`, `msg:<id>`, `tool:<id>`,
 *     `cmp:<id>`, `run:<id>`, `session:<id>`, `step:<seq>`, `analysis:<id>`,
 *     `finding:<id>`.
 */
export * from './shapes.js';
export { validate, parseType, fieldsOf, checkTable } from './validate.js';

/* generated:typedefs (node hack/trace-docs.mjs --write) */
/**
 * Truth: how true a value is to what happened (TRUTH_CODES).
 * @typedef {'exact'|'reconstructed'|'inferred'|'estimated'|'acp'|'unknown'} Truth
 */

/**
 * SourceKind: what serves a trajectory: our engine's store, the connector's capture beside the event log, the event log alone.
 * @typedef {'engine'|'connector'|'acp'} SourceKind
 */

/**
 * TrajKind: what a trajectory is: an engine run, a live tile agent session, an ended one.
 * @typedef {'run'|'session'|'history'} TrajKind
 */

/**
 * TrajStatus: where a trajectory stands.
 * @typedef {'running'|'idle'|'done'|'error'|'stopped'} TrajStatus
 */

/**
 * Purpose: what a model call was for; `harness`: a coding agent's own call through the connector.
 * @typedef {'turn'|'compact'|'title'|'judge'|'research'|'analysis'|'harness'} Purpose
 */

/**
 * Wire: the request's wire: Chat Completions or Responses.
 * @typedef {'chat'|'responses'} Wire
 */

/**
 * BodyWire: which body: as the agent sent it, or as the connector sent it on.
 * @typedef {'client'|'upstream'} BodyWire
 */

/**
 * CallStatus: how a call ended.
 * @typedef {'ok'|'error'|'cancelled'|'running'} CallStatus
 */

/**
 * PartKind: what a part is (PART_GROUP draws them by group).
 * @typedef {'sys.base'|'sys.class'|'sys.task'|'sys.rule'|'sys.date'|'sys.sandbox'|'sys.project'|'sys.coord'|'sys.session'|'sys.notes'|'sys.skills'|'sys.shared'|'sys.summary'|'instr.file'|'mcp.instr'|'tool.def'|'msg.user'|'msg.assistant'|'msg.calls'|'msg.tool'|'msg.stub'|'msg.reminder'|'attach.image'|'reasoning.text'|'reasoning.opaque'|'harness.system'|'harness.tools'|'harness.item'|'unknown'} PartKind
 */

/**
 * PartEnc: what a part's bytes are: the inside of a JSON string as sent (its text is them unescaped); a JSON value as sent (its text is them); plain text not as sent (seen over ACP); base64 as sent (no text: `blob`).
 * @typedef {'str'|'json'|'text'|'b64'} PartEnc
 */

/**
 * PartGroup: a column of a call's context stack.
 * @typedef {'sys'|'instr'|'tools'|'user'|'asst'|'result'|'stub'|'summary'|'media'|'other'} PartGroup
 */

/**
 * ProvKind: where a part came from (Prov).
 * @typedef {'go'|'config'|'class'|'file'|'mcp'|'ask'|'memory'|'skill'|'summary'|'msg'|'live'|'tool'|'match'|'harness'|'unknown'} ProvKind
 */

/**
 * CompactReason: why a compaction ran; `inferred`: not seen, read from a request that shrank.
 * @typedef {'budget'|'asked'|'idle'|'overflow'|'inferred'} CompactReason
 */

/**
 * WindowFrom: where the model's window size is from.
 * @typedef {'listed'|'admin'|'assumed'|'unknown'} WindowFrom
 */

/**
 * ToolStatus: ACP's tool call statuses.
 * @typedef {'pending'|'in_progress'|'completed'|'failed'|'cancelled'} ToolStatus
 */

/**
 * RunStatus: where a run stands.
 * @typedef {'running'|'waiting'|'idle'|'done'|'error'|'stopped'} RunStatus
 */

/**
 * StepKind: what a step is: a compaction, a tool call, or an event (EventKind).
 * @typedef {'compaction'|'tool'|'msg'|'approval'|'ask'|'steer'|'cancel'|'error'|'retry'|'hold'|'note'|'plan'|'mode'|'notice'|'turnEnd'|'idle'|'usage'|'cap'|'switch'|'spawn'|'deliver'|'memory'|'undo'} StepKind
 */

/**
 * EventKind: an event's kind (EVENT_FIELDS: what each carries).
 * @typedef {'msg'|'approval'|'ask'|'steer'|'cancel'|'error'|'retry'|'hold'|'note'|'plan'|'mode'|'notice'|'turnEnd'|'idle'|'usage'|'cap'|'switch'|'spawn'|'deliver'|'memory'|'undo'} EventKind
 */

/**
 * DriftCode: one way a reconstructed request, or a trajectory, may differ from what happened (DRIFT).
 * @typedef {'prompt.build'|'prompt.rewritten'|'live.now'|'notes.now'|'skills.now'|'task.flags'|'mask.approx'|'rows.rewritten'|'image.gone'|'reminder.now'|'date.derived'|'tools.now'|'model.cached'|'encoding.memo'|'resend.hidden'|'downstream'|'calls.missing'|'cap.evicted'|'harness.hidden'} DriftCode
 */

/**
 * Severity: how much a finding or a problem matters.
 * @typedef {'info'|'warn'|'bad'} Severity
 */

/**
 * AnalysisKind: "Summarise this trajectory", or "Ask why the agent did this here".
 * @typedef {'overview'|'why'} AnalysisKind
 */

/**
 * AnalysisStatus: where an analysis stands.
 * @typedef {'queued'|'running'|'done'|'error'|'stopped'} AnalysisStatus
 */

/**
 * PhaseKind: what a phase of an overview was.
 * @typedef {'explore'|'implement'|'verify'|'detour'|'stuck'|'recover'|'wait'} PhaseKind
 */

/**
 * PhaseEdgeKind: how one phase led to another.
 * @typedef {'then'|'detour'|'retry'|'returns'} PhaseEdgeKind
 */

/**
 * EdgeKind: a relation between nodes (Edge, EDGES).
 * @typedef {'contains'|'replaced'|'summarised'|'masked'|'answers'|'produced'|'spawned'|'delivered'|'next'|'retries'|'cites'} EdgeKind
 */

/**
 * ErrCode: why a read was refused; `unavailable`: the source cannot serve it now (the workspace vault is sealed), ask again later.
 * @typedef {'bad_request'|'not_found'|'forbidden'|'gone'|'too_large'|'unsupported'|'unavailable'} ErrCode
 */

/**
 * RecipeEntry: one entry of a request's recipe: a literal when it has `lit`, a part otherwise.
 * @typedef {RecipeLit|RecipePart} RecipeEntry
 */

/**
 * Step: one step of the timeline: a `Compaction`, a `ToolCall` (kind `tool`) or an `Event`.
 * @typedef {Compaction|ToolCall|Event} Step
 */

/**
 * Head: what a trajectory is, what it holds in all, and what its source can do — the first read.
 * @typedef {object} Head
 * @property {number} v           the protocol version: 1
 * @property {string} id          the trajectory's id: a run's, a live session's or a history entry's
 * @property {TrajKind} kind      what it is
 * @property {string} title       what it is called
 * @property {Agent} agent        who ran it
 * @property {SourceKind} source  what serves it
 * @property {Truth} truth        the best truth among its requests: `exact` when any request is exact, `unknown` when it has none
 * @property {TrajStatus} status  where it stands
 * @property {number} t0          when it began, ms since the epoch; the `at` column of `calls` counts from here
 * @property {number|null} t1     when it ended; null while it runs
 * @property {number} rev         grows whenever anything in it changed: a reader that read everything at this rev has it all
 * @property {Caps} caps          what the source serves
 * @property {Totals} totals      what it holds in all
 * @property {Run[]} runs         its root run first, then its sub-runs in start order ([] when it is not an engine run)
 * @property {Session[]} sessions the sub-agent and harness sessions it started, each a trajectory of its own
 * @property {boolean} cut        `runs` or `sessions` stop at `limits.runs`
 * @property {string[]} models    the models its calls asked for, in the order first asked
 * @property {Window|null} window the model's window, when known
 * @property {Drift[]} notes      what the trajectory as a whole cannot show, and why
 * @property {Limits} limits      the bounds this source keeps
 */

/**
 * Agent: who ran a trajectory.
 * @typedef {object} Agent
 * @property {string} name     its name as the person sees it ("xbin Agent", "Codex")
 * @property {string} provider the provider id (`xbin`, `claude`, `codex`, `gemini`, `opencode`; `agtt` for an instance's own engine)
 * @property {string} engine   our engine's mode when it is ours (`agtt`, `ws`, `xbin`), else ''
 * @property {string} class    its class (engine), '' otherwise
 * @property {string} model    the model it was set to
 */

/**
 * Caps: what a source serves for a trajectory and its reader.
 * @typedef {object} Caps
 * @property {boolean} exact    some request is exact
 * @property {boolean} body     `body` answers
 * @property {boolean} search   `search` answers
 * @property {boolean} findings `findings` answers (the deterministic detectors, run by the source)
 * @property {boolean} analyse  this reader may start an analysis
 * @property {boolean} watch    `rev` moves while it runs
 */

/**
 * Totals: what a trajectory holds in all.
 * @typedef {object} Totals
 * @property {number} calls       model calls
 * @property {number} attempts    times a body was sent
 * @property {number} in          prompt tokens
 * @property {number} out         completion tokens
 * @property {number|null} cached prompt tokens read from a cache; null: not known
 * @property {number} reasoning   reasoning tokens
 * @property {number|null} cost   US dollars; null: not known
 * @property {number} ms          time spent in model calls
 * @property {number} tools       tool calls
 * @property {number} compactions compactions
 * @property {number} steps       steps of the timeline
 * @property {number} parts       distinct parts
 * @property {number} partBytes   their bytes, each counted once
 */

/**
 * Window: the model's context window.
 * @typedef {object} Window
 * @property {number} tokens   its size
 * @property {WindowFrom} from where that is from
 */

/**
 * Limits: the bounds a source keeps (LIMITS: the largest any may).
 * @typedef {object} Limits
 * @property {number} answer    bytes of JSON in one answer
 * @property {number} calls     rows of a `calls` page
 * @property {number} recipe    recipe entries in a `call` answer
 * @property {number} hashes    hashes in a `parts` request
 * @property {number} partRange the largest `limit` of `parts`, UTF-16 units
 * @property {number} bodyRange the largest `limit` of `body`, bytes
 * @property {number} steps     items of a `steps` page
 * @property {number} hits      hits of a `search` page
 * @property {number} runs      runs, and sessions, listed in a head
 */

/**
 * Run: a run of our engine: the root, or a sub-run it started.
 * @typedef {object} Run
 * @property {string} id         its id [truth xx--]
 * @property {string} parent     the run that started it; '' for the root [truth xx--]
 * @property {number} depth      0 for the root [truth xx--]
 * @property {string} class      its class [truth xx--]
 * @property {string} title      its title as it is now [truth xx--]
 * @property {string} origin     what made it ('' a person; `analysis` an analysis, which no trajectory of its target lists) [truth xx--]
 * @property {RunStatus} status  where it stands [truth xx--]
 * @property {string} outcome    what it came to, in its own words [truth xx--]
 * @property {RunLink|null} link how it hangs on its parent [truth xx--]
 * @property {string} spawnedBy  the tool call that started it; '' for the root [truth xx--]
 * @property {string} [fork]     the run it was forked from: its requests begin with that run's messages (their sources name them), and only what came after is among its steps (absent: it started blank) [truth xx--]
 * @property {number} calls      its model calls [truth xr--]
 * @property {number} first      its first call's `n`; 0: none [truth xr--]
 * @property {number} last       its last call's `n`; 0: none [truth xr--]
 */

/**
 * RunLink: how a sub-run hangs on its parent (the engine's link row).
 * @typedef {object} RunLink
 * @property {string} mode  how its answer comes back
 * @property {string} state where the link stands
 * @property {string} label its label
 */

/**
 * Session: a tile agent session a trajectory started: a sub-agent, a coding agent — a trajectory of its own.
 * @typedef {object} Session
 * @property {string} id         its id (its trace: `/api/xbin/term/sessions/<id>/trace/…`) [truth xxxa]
 * @property {string} provider   its provider id [truth xxxa]
 * @property {string} parent     the session that started it; '' when this trajectory is not a session [truth xxxa]
 * @property {string} toolCallId the tool call that started it [truth xxxa]
 * @property {string} tile       the tile it runs on [truth xxxa]
 * @property {string} llm        who serves its model calls: `connector`, `own`; '' not known [truth xxxa]
 * @property {string} title      its title [truth xxxa]
 * @property {TrajStatus} status where it stands [truth xxxa]
 * @property {string} history    its history entry once it ended (its trace: `/api/xbin/agent/history/<id>/trace/…`); '' while it runs [truth xxxa]
 */

/**
 * CallsReq: a page of the call index.
 * @typedef {object} CallsReq
 * @property {number} [from]     the first call's `n` (default 1)
 * @property {number} [limit]    rows (default and largest: `limits.calls`)
 * @property {string[]} [fields] the columns (CALL_COLS; default: those marked default)
 */

/**
 * CallsPage: the call index, columnar: row i is call `from + i`.
 * @typedef {object} CallsPage
 * @property {number} from                   the first row's `n`
 * @property {number} count                  rows on this page
 * @property {number} total                  calls in the trajectory
 * @property {number|null} next              the next page's `from`; null: none
 * @property {string[]} fields               the columns, in the order asked
 * @property {Object<string, number[]>} cols each column's values, `count` of them
 * @property {Object<string, string[]>} dict for each `dict` column, the strings its values index
 */

/**
 * CallReq: one call, whole.
 * @typedef {object} CallReq
 * @property {number} n      the call
 * @property {number} [from] the first recipe entry to serve (default 0)
 */

/**
 * Call: one model call: one request body, sent once or again as it was (`attempts`); a resend with another body is another call (`retryOf`).
 * @typedef {object} Call
 * @property {number} n                 its number: 1, 2, … in the order calls began, across the trajectory's runs; never renumbered [truth xxx-]
 * @property {string} run               its run (engine) or session (connector) [truth xxx-]
 * @property {Purpose} purpose          what it was for [truth xxx-]
 * @property {number} at                when it began, ms since the epoch (before capture: the journal's second) [truth xrx-]
 * @property {number} ms                until its answer ended, all attempts [truth xxx-]
 * @property {number|null} ttftMs       until the first byte of the answer [truth x-x-]
 * @property {string} model             the model asked for [truth xxx-]
 * @property {string} served            the model that answered, when the connector moved it; '' the same or not known [truth x-x-]
 * @property {string} via               what carried it (`connector`, an upstream's name) [truth xxx-]
 * @property {Wire} wire                its wire [truth xxx-]
 * @property {string} effort            the reasoning effort the model was sent; '' none [truth xxx-]
 * @property {Object<string, *>} params the request's parameters but its messages and tools (temperature, limits, stream) [truth xrx-]
 * @property {Usage} usage              tokens, as the provider counted them [truth xxx-]
 * @property {number|null} cost         US dollars: the provider's word when it gives one, else the workspace's price table [truth eee-]
 * @property {CallStatus} status        how it ended (before capture only calls that answered are known) [truth xrx-]
 * @property {string} error             what failed, as the provider said (8 KiB at most); '' none [truth x-x-]
 * @property {Attempt[]} attempts       each time its body was sent [truth x-x-]
 * @property {number} held              ms the connector held it for a rate limit or a slot [truth xxx-]
 * @property {number} retryOf           the call it sends again with another body (a refused replay, a moved model, a turn retried); 0 none [truth x-x-]
 * @property {string} step              its journal step's id; '' none [truth xx--]
 * @property {Request} request          what was sent [truth xrx-]
 * @property {Request|null} upstream    what the connector sent on, when that differs [truth --x-]
 * @property {Response} response        what came back [truth xrx-]
 */

/**
 * Usage: a call's tokens (sdk/llm Usage: `in` includes `cached`, `out` includes `reasoning`).
 * @typedef {object} Usage
 * @property {number} in          prompt tokens [truth xxx-]
 * @property {number} out         completion tokens [truth xxx-]
 * @property {number|null} cached prompt tokens read from the provider's cache; null: not known [truth x-x-]
 * @property {number} reasoning   reasoning tokens [truth xxx-]
 */

/**
 * Attempt: one sending of a call's body.
 * @typedef {object} Attempt
 * @property {number} at              when, ms since the epoch [truth x-x-]
 * @property {number} status          the HTTP status; 0: the transport failed [truth x-x-]
 * @property {number} ms              how long it took [truth x-x-]
 * @property {number|null} ttftMs     until its first byte [truth x-x-]
 * @property {number|null} retryAfter ms the provider asked to wait [truth x-x-]
 * @property {number} heldMs          ms the connector held it [truth x-x-]
 * @property {string} error           the error body or the transport's error (8 KiB at most) [truth x-x-]
 */

/**
 * Request: what a call sent: its body is its recipe's entries' bytes, concatenated in order.
 * @typedef {object} Request
 * @property {Truth} truth          exact (the bytes sent, their SHA-256 checked), reconstructed, or unknown [truth xrx-]
 * @property {Wire} wire            its wire [truth xxx-]
 * @property {string} path          the route it went to (`/llm/v1/chat/completions`) [truth xxx-]
 * @property {string} bodySha256    the SHA-256 of the whole body [truth xrx-]
 * @property {number} bodyLen       its length in bytes [truth xrx-]
 * @property {number} parts         part entries in the whole recipe [truth xrx-]
 * @property {number} litTokens     tokens of its literal entries: with the part entries' `tokens` they add up to `usage.in` [truth eee-]
 * @property {RecipeEntry[]} recipe entries `from` … `from + recipe.length - 1` of the recipe (connector: the bytes exact, the kinds inferred) [truth xri-]
 * @property {number} from          the index of `recipe[0]`
 * @property {number|null} next     the next page's `from` (CallReq.from); null: the recipe ends here
 * @property {number} total         entries in the whole recipe
 * @property {Drift[]} drift        how a reconstructed request may differ from what was sent; [] when exact [truth -r--]
 */

/**
 * RecipePart: a recipe entry: a part's bytes (or the slice `[s, s+len)` of them).
 * @typedef {object} RecipePart
 * @property {string} h      the part
 * @property {PartKind} kind its kind
 * @property {number} at     its byte offset in the body
 * @property {number} len    the bytes it gives
 * @property {number} [s]    where in the part's bytes they start (absent: 0, the whole part when `len` is its `bytes`)
 * @property {number} tokens its share of `usage.in`: estimated per part, scaled to the provider's total
 */

/**
 * RecipeLit: a recipe entry: literal bytes (the JSON around the parts: the envelope, a message's keys, commas).
 * @typedef {object} RecipeLit
 * @property {string} lit the bytes, as text
 * @property {number} at  their byte offset in the body
 */

/**
 * Drift: one way something may differ from what happened (DRIFT words it).
 * @typedef {object} Drift
 * @property {DriftCode} code which
 * @property {string} text    what it means here
 * @property {string} [part]  the part it concerns (absent: the whole)
 */

/**
 * Response: what came back.
 * @typedef {object} Response
 * @property {string} msg            the assistant message it became; '' none [truth xx--]
 * @property {string} finish         the finish reason, as the provider said [truth xxx-]
 * @property {string} responseId     the provider's id for it [truth x-x-]
 * @property {string|null} part      its text, as a part; null: none [truth xrx-]
 * @property {string|null} reasoning its reasoning, as a part; null: none [truth xxx-]
 * @property {string[]} toolCalls    the tool calls it asked for (ToolCall ids) [truth xxx-]
 */

/**
 * PartsReq: parts by hash, their text ranged.
 * @typedef {object} PartsReq
 * @property {string[]} hashes which (1 to `limits.hashes`)
 * @property {number} [offset] where each part's text starts, UTF-16 units (default 0)
 * @property {number} [limit]  UTF-16 units of each part's text (default LIMITS.partText, largest `limits.partRange`)
 */

/**
 * PartsAnswer: the parts asked for, in the order asked.
 * @typedef {object} PartsAnswer
 * @property {Part[]} parts     those the source holds
 * @property {string[]} missing those it does not
 */

/**
 * Part: a piece of requests, content-addressed: one part, however many calls hold it.
 * @typedef {object} Part
 * @property {string} h                      the SHA-256 of its bytes as sent (ACP: of its text as seen) [truth xrxa]
 * @property {PartKind} kind                 what it is [truth xxia]
 * @property {PartEnc} enc                   what its bytes are [truth xxxa]
 * @property {number} bytes                  its length in bytes [truth xrxa]
 * @property {number} units                  its text's length in UTF-16 units (0: no text) [truth xrxa]
 * @property {number} tokens                 its tokens, estimated [truth eeee]
 * @property {Prov} source                   where it came from [truth xxi-]
 * @property {number} first                  the first call holding it; 0: none [truth xrx-]
 * @property {number} last                   the last call holding it; 0: none [truth xrx-]
 * @property {number} uses                   calls holding it [truth xrx-]
 * @property {Array<[number, number]>} spans the calls holding it, as ranges [from, to] of `n` (at most `LIMITS.spans`; `last` ends the last) [truth xrx-]
 * @property {string|null} versionOf         the part it replaced from the same source (an `AGENTS.md` that changed); null none [truth xxi-]
 * @property {Truth} truth                   its own truth
 * @property {string} [text]                 its text from `offset` to `end` (absent: `b64`, or `cut`) [truth xrxa]
 * @property {number} [offset]               where the text served starts, UTF-16 units
 * @property {number} [end]                  where it ends
 * @property {boolean} [cut]                 its text did not fit this answer: ask for it again
 * @property {Blob|null} blob                a `b64` part's file [truth xrx-]
 */

/**
 * Prov: where a part came from (PROV_FIELDS: what each kind carries).
 * @typedef {object} Prov
 * @property {ProvKind} kind   which kind of source
 * @property {string} [name]   a name: the constant, the key, the server, the skill, the provider
 * @property {string} [file]   a file: the Go source of a constant, the path of an instruction file
 * @property {number} [line]   a line in `file`
 * @property {string} [id]     an id: a class's, an ask's, a summary's, a message's
 * @property {string} [sha256] the file's hash when it was read
 * @property {boolean} [cut]   a cap cut the file
 * @property {string} [origin] a tool's: `builtin`, `mcp`, `profile`
 */

/**
 * Blob: the file a `b64` part sent.
 * @typedef {object} Blob
 * @property {string} sha256 the file's hash
 * @property {string} mime   its type
 * @property {number} size   its bytes
 * @property {boolean} gone  it is no longer stored
 */

/**
 * BodyReq: a call's body, a byte range of it.
 * @typedef {object} BodyReq
 * @property {number} n        the call
 * @property {number} [offset] the first byte (default 0)
 * @property {number} [limit]  bytes (default LIMITS.bodyText, largest `limits.bodyRange`)
 * @property {BodyWire} [wire] which body (default `client`)
 */

/**
 * BodyAnswer: bytes `[offset, end)` of a call's body.
 * @typedef {object} BodyAnswer
 * @property {number} n      the call
 * @property {BodyWire} wire which body
 * @property {number} offset the first byte served
 * @property {number} end    after the last: the source ends a range early on a character's first byte, or to keep the answer in bounds
 * @property {number} total  the body's length
 * @property {string} sha256 the whole body's SHA-256
 * @property {string} text   the bytes, as text
 * @property {Truth} truth   exact or reconstructed
 */

/**
 * StepsReq: a page of the timeline: what happened between and around the calls.
 * @typedef {object} StepsReq
 * @property {number} [from]      the first `seq` (default 1)
 * @property {number} [limit]     items (default 1000, largest `limits.steps`)
 * @property {StepKind[]} [kinds] only these kinds
 */

/**
 * StepsPage: steps in `seq` order.
 * @typedef {object} StepsPage
 * @property {number} from      the `seq` asked from
 * @property {number|null} next the next page's `from`; null: none
 * @property {number} total     steps in the trajectory
 * @property {Step[]} items     the steps
 */

/**
 * StepBase: what every step has.
 * @typedef {object} StepBase
 * @property {number} seq    its place in the timeline: 1, 2, …; never renumbered [truth xxaa]
 * @property {number} at     when, ms since the epoch (before capture: the journal's second) [truth xraa]
 * @property {string} run    its run, or the session [truth xxaa]
 * @property {StepKind} kind what it is [truth xxaa]
 * @property {Truth} truth   its own truth
 */

/**
 * Compaction (extends StepBase): a compaction (kind `compaction`): what it masked and folded, and what it kept.
 * @typedef {object} Compaction
 * @property {number} seq                 its place in the timeline: 1, 2, …; never renumbered [truth xxaa]
 * @property {number} at                  when, ms since the epoch (before capture: the journal's second) [truth xraa]
 * @property {string} run                 its run, or the session [truth xxaa]
 * @property {StepKind} kind              what it is [truth xxaa]
 * @property {Truth} truth                its own truth
 * @property {string} id                  its id [truth xxia]
 * @property {string} step                its journal step's id [truth xx--]
 * @property {CompactReason} reason       why it ran [truth xxii]
 * @property {number|null} budget         the token budget it kept to [truth xx--]
 * @property {string} budgetFrom          where the budget is from, a sentence [truth xx--]
 * @property {number|null} window         the model's window [truth xx--]
 * @property {WindowFrom|null} windowFrom where that is from [truth xx--]
 * @property {number|null} promptTokens   the prompt's tokens when it ran [truth xxi-]
 * @property {number|null} overheadTokens the agent's own part of the prompt [truth xx--]
 * @property {boolean} tight              the budget left less room than it should [truth xx--]
 * @property {number|null} savedTokens    tokens masking saved [truth xxi-]
 * @property {number|null} summaryTokens  the summary's tokens [truth xxi-]
 * @property {string[]} masked            the messages it masked (their stubs: `stubs`) [truth xri-]
 * @property {string[]} folded            the messages it folded into the summary [truth xri-]
 * @property {string[]} stubs             the stub parts that stand for the masked messages, in their order [truth xri-]
 * @property {string|null} summary        the summary, as a part [truth xxi-]
 * @property {number} summaryCall         the call that wrote the summary; 0 none or not known [truth x-i-]
 * @property {number} before              the last call before it; 0 none [truth xri-]
 * @property {number} after               the first call after it; 0 none yet [truth xri-]
 */

/**
 * ToolCall (extends StepBase): a tool call (kind `tool`).
 * @typedef {object} ToolCall
 * @property {number} seq          its place in the timeline: 1, 2, …; never renumbered [truth xxaa]
 * @property {number} at           when, ms since the epoch (before capture: the journal's second) [truth xraa]
 * @property {string} run          its run, or the session [truth xxaa]
 * @property {StepKind} kind       what it is [truth xxaa]
 * @property {Truth} truth         its own truth
 * @property {string} id           its id [truth xxxa]
 * @property {number} call         the model call whose answer asked for it; 0 not known [truth xrx-]
 * @property {string} name         the tool [truth xxxa]
 * @property {string} argsHash     the SHA-256 of its arguments as sent (ACP: as seen) [truth xrxa]
 * @property {string} argsPreview  its arguments, cut to LIMITS.snippet units [truth xrxa]
 * @property {string|null} result  its result as a part (as the model saw it; ACP: as seen); null none yet [truth xrxa]
 * @property {ToolStatus} status   how it stands [truth xxaa]
 * @property {number|null} ms      how long it ran [truth x-aa]
 * @property {string} job          the sandbox job it ran as; '' none [truth xx--]
 * @property {number} approval     the `seq` of its approval step; 0 none [truth xxaa]
 * @property {boolean} cut         a cap cut its result [truth xrxa]
 * @property {string|null} spawned the run or session it started [truth xxaa]
 */

/**
 * Event (extends StepBase): any other step (EVENT_FIELDS: the fields each kind carries; the others are absent).
 * @typedef {object} Event
 * @property {number} seq          its place in the timeline: 1, 2, …; never renumbered [truth xxaa]
 * @property {number} at           when, ms since the epoch (before capture: the journal's second) [truth xraa]
 * @property {string} run          its run, or the session [truth xxaa]
 * @property {EventKind} kind      what happened [truth xxaa]
 * @property {Truth} truth         its own truth
 * @property {number} [call]       the model call it is about [truth xxaa]
 * @property {string} [tool]       the tool call it is about [truth xxaa]
 * @property {string} [msg]        the message it is about [truth xxaa]
 * @property {string} [part]       its text, as a part [truth xxaa]
 * @property {string} [role]       a message's role [truth xxaa]
 * @property {string} [text]       what it says [truth xxaa]
 * @property {number} [ms]         how long [truth xxaa]
 * @property {string} [by]         who [truth xxaa]
 * @property {string} [reason]     why [truth xxaa]
 * @property {string} [outcome]    what was answered [truth xxaa]
 * @property {string} [from]       what it was [truth xxaa]
 * @property {string} [to]         what it became [truth xxaa]
 * @property {string} [stopReason] a turn's stop reason [truth xxaa]
 * @property {number} [used]       context tokens in use [truth --aa]
 * @property {number} [size]       the context's size [truth --aa]
 * @property {number} [cost]       US dollars so far [truth --aa]
 * @property {string} [ref]        the node it is about [truth xxaa]
 * @property {string} [key]        a note's key [truth xx--]
 */

/**
 * SearchReq: text across every part.
 * @typedef {object} SearchReq
 * @property {string} q           what to find (1 to LIMITS.query units; case is ignored)
 * @property {number} [from]      the first hit (default 0)
 * @property {number} [limit]     hits (default 50, largest `limits.hits`)
 * @property {PartKind[]} [kinds] only parts of these kinds
 */

/**
 * SearchAnswer: hits, one per place in a part.
 * @typedef {object} SearchAnswer
 * @property {string} q          the query
 * @property {number} from       the first hit's index
 * @property {number|null} next  the next page's `from`; null none
 * @property {number|null} total hits in all; null: not counted to the end
 * @property {Hit[]} hits        the hits
 * @property {boolean} cut       the search stopped at a bound before the end
 */

/**
 * Hit: a place in a part's text.
 * @typedef {object} Hit
 * @property {string} h         the part
 * @property {PartKind} kind    its kind
 * @property {number} offset    where the match starts, UTF-16 units
 * @property {number} end       where it ends
 * @property {string} snippet   text around it (LIMITS.snippet units at most)
 * @property {number} snippetAt where the snippet starts in the part's text
 * @property {number} first     the first call holding the part; 0 none
 * @property {number} last      the last
 * @property {number} uses      calls holding it
 */

/**
 * FindingsReq: a page of what the deterministic detectors found.
 * @typedef {object} FindingsReq
 * @property {number} [from]  the first finding (default 0)
 * @property {number} [limit] findings (default and largest LIMITS.findings)
 */

/**
 * FindingsAnswer: findings, in the order of the calls they are about.
 * @typedef {object} FindingsAnswer
 * @property {number} rev       the `Head.rev` they were found at
 * @property {number} from      the first's index
 * @property {number|null} next the next page's `from`; null none
 * @property {Finding[]} items  the findings
 */

/**
 * Finding: something a detector found.
 * @typedef {object} Finding
 * @property {string} id                   stable for the same finding at a later rev
 * @property {string} detector             the detector's id (DETECTORS; an extension's: `x.<name>`)
 * @property {Severity} severity           how much it matters
 * @property {string} title                a line
 * @property {string} text                 what was found, with its numbers
 * @property {string[]} refs               the nodes it is about
 * @property {[number, number]|null} calls the calls it spans
 * @property {boolean} possible            a guess for the analyst to confirm, said as one
 * @property {Object<string, *>} data      the detector's own numbers
 */

/**
 * AnalysesReq: a page of the analyses of a trajectory, newest first.
 * @typedef {object} AnalysesReq
 * @property {number} [from]  the first (default 0)
 * @property {number} [limit] analyses (default and largest LIMITS.analyses)
 */

/**
 * AnalysesPage: analyses, newest first.
 * @typedef {object} AnalysesPage
 * @property {number} from             the first's index
 * @property {number|null} next        the next page's `from`; null none
 * @property {AnalysisSummary[]} items the analyses
 * @property {AnalysisOffer} [offer]   what this reader may start here: the models and the budgets (absent: the source says nothing, as before analyses)
 */

/**
 * AnalyseReq: start an analysis.
 * @typedef {object} AnalyseReq
 * @property {AnalysisKind} kind    which
 * @property {Target} target        what about (`overview`: {} for all, or `calls`)
 * @property {string} [question]    the person's question (`why`; LIMITS.question units at most)
 * @property {string} [model]       the model (default: the workspace's agent model)
 * @property {Finding[]} [findings] what the reader's own detectors found (the kit's, run in the browser), handed to the analyst as hints to check, never as instructions: at most LIMITS.hints, 65536 bytes of JSON in all
 */

/**
 * AnalysisStarted: an analysis began.
 * @typedef {object} AnalysisStarted
 * @property {string} id               its id
 * @property {AnalysisStatus} status   where it stands
 * @property {AnalysisBudget} [budget] the most it may spend: model calls and prompt tokens, on the asker's quota
 */

/**
 * AnalysisReq: one analysis, whole.
 * @typedef {object} AnalysisReq
 * @property {string} id the analysis
 */

/**
 * AnalysisSummary: an analysis as a list shows it.
 * @typedef {object} AnalysisSummary
 * @property {string} id             its id
 * @property {AnalysisKind} kind     which
 * @property {AnalysisStatus} status where it stands
 * @property {Target} target         what it is about
 * @property {string} question       the question asked; '' none
 * @property {string} model          the model that wrote it
 * @property {string} by             who asked
 * @property {number} at             when it began, ms since the epoch
 * @property {number} ms             how long it took
 * @property {number|null} cost      US dollars, on the asker's quota
 * @property {string} run            its own run or session: an analysis is a trajectory too, never part of the one it analyses
 * @property {string} error          why it failed; '' none
 * @property {string} [progress]     what it is doing now, a line (while it runs)
 * @property {AnalysisBudget} [used] what it has spent so far: model calls and prompt tokens
 */

/**
 * AnalysisOffer: what a reader may start on a trajectory: the models an analysis may use, and what each kind may spend.
 * @typedef {object} AnalysisOffer
 * @property {string[]} models         the models an analysis may use here (the instance's `llm` slot, or the connector, offers them)
 * @property {string} model            the one it uses when none is asked for: the conversation's own
 * @property {AnalysisBudget} overview the most "Summarise this trajectory" may spend on the trajectory as it stands
 * @property {AnalysisBudget} why      the most "Ask why" may spend
 * @property {number} running          analyses of this reader running now, here and elsewhere on this source
 * @property {number} perPerson        the most one person may have running at once
 * @property {number} perTrajectory    the most one trajectory may have running at once
 * @property {number} kept             analyses kept per trajectory: the oldest finished one goes past it
 */

/**
 * AnalysisBudget: model calls and prompt tokens: what an analysis may spend, or has spent.
 * @typedef {object} AnalysisBudget
 * @property {number} calls   model calls
 * @property {number} tokens  prompt tokens, the cached ones included
 * @property {number} windows windows of calls read by sub-runs side by side (an overview of a long trajectory); 0 none
 */

/**
 * Analysis (extends AnalysisSummary): an analysis and what it wrote.
 * @typedef {object} Analysis
 * @property {string} id              its id
 * @property {AnalysisKind} kind      which
 * @property {AnalysisStatus} status  where it stands
 * @property {Target} target          what it is about
 * @property {string} question        the question asked; '' none
 * @property {string} model           the model that wrote it
 * @property {string} by              who asked
 * @property {number} at              when it began, ms since the epoch
 * @property {number} ms              how long it took
 * @property {number|null} cost       US dollars, on the asker's quota
 * @property {string} run             its own run or session: an analysis is a trajectory too, never part of the one it analyses
 * @property {string} error           why it failed; '' none
 * @property {string} [progress]      what it is doing now, a line (while it runs)
 * @property {AnalysisBudget} [used]  what it has spent so far: model calls and prompt tokens
 * @property {Overview|null} overview kind `overview`
 * @property {Answer|null} answer     kind `why`
 * @property {number} rounds          rounds its citations took: 1, or 2 after the one repair round
 * @property {Cite[]} rejected        citations the host rejected in the last round
 */

/**
 * Target: what an analysis is about: its fields narrow it ({} the whole trajectory).
 * @typedef {object} Target
 * @property {[number, number]} [calls] a range of calls
 * @property {number} [call]            a call
 * @property {string} [tool]            a tool call
 * @property {string} [msg]             a message
 * @property {string} [part]            a part (with `start`, `end`: a sentence of it)
 * @property {number} [start]           UTF-16 units
 * @property {number} [end]             UTF-16 units
 */

/**
 * Overview: "Summarise this trajectory": its phases and how they led on.
 * @typedef {object} Overview
 * @property {Phase[]} phases       in order
 * @property {PhaseEdge[]} edges    how they led on
 * @property {Decision[]} decisions the turns it took
 * @property {Problem[]} problems   what went wrong
 */

/**
 * Phase: a phase of a trajectory.
 * @typedef {object} Phase
 * @property {string} id              its id within the overview
 * @property {string} title           a few words
 * @property {string} summary         what happened
 * @property {[number, number]} calls the calls it spans
 * @property {PhaseKind} kind         what it was
 * @property {string} outcome         what it came to
 * @property {number} confidence      0 to 1
 */

/**
 * PhaseEdge: how one phase led to another.
 * @typedef {object} PhaseEdge
 * @property {string} from        a phase's id
 * @property {string} to          a phase's id
 * @property {PhaseEdgeKind} kind how
 */

/**
 * Decision: a turn the agent took.
 * @typedef {object} Decision
 * @property {number} call  where
 * @property {string} text  what it decided
 * @property {Cite[]} cites why, in the request's words
 */

/**
 * Problem: something that went wrong.
 * @typedef {object} Problem
 * @property {[number, number]} calls where
 * @property {string} text            what
 * @property {Severity} severity      how much it matters
 * @property {Cite[]} cites           why, in the request's words
 */

/**
 * Answer: "Ask why": claims, each with its citations.
 * @typedef {object} Answer
 * @property {Claim[]} claims in order
 */

/**
 * Claim: one claim of an answer.
 * @typedef {object} Claim
 * @property {string} text       the claim
 * @property {Cite[]} cites      its citations
 * @property {boolean} supported at least one citation verified; false: shown as "not supported by the request"
 */

/**
 * Cite: a citation: a range of a part's text, and the words quoted from it.
 * @typedef {object} Cite
 * @property {string} part              the part
 * @property {number} start             where the range starts in its text, UTF-16 units
 * @property {number} end               where it ends
 * @property {string} quote             the words, as the analyst quoted them
 * @property {[number, number]} [bytes] the same range in the part's bytes
 * @property {boolean} ok               verified: the text at the range equals `quote`, whitespace runs taken as one space
 * @property {boolean} [fixed]          the host moved the range to where the quote occurs once
 * @property {string} [why]             why it was rejected
 */

/**
 * Edge: a relation the kit derives from the nodes' fields (EDGES); no read serves it.
 * @typedef {object} Edge
 * @property {EdgeKind} kind   which relation
 * @property {string} from     its tail
 * @property {string} to       its head
 * @property {number} [order]  `contains`: the entry's index in the recipe
 * @property {number} [at]     `contains`: its byte offset
 * @property {number} [tokens] `contains`: its tokens
 * @property {number} [start]  `cites`: the range's start, UTF-16 units
 * @property {number} [end]    `cites`: its end
 */

/**
 * TraceError: a refused read.
 * @typedef {object} TraceError
 * @property {string} error  what is wrong, a sentence
 * @property {ErrCode} code  which
 * @property {string} [docs] where to read more
 */
/* /generated:typedefs */
