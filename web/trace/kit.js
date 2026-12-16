/**
 * trace/kit.js — the debugger kit's extension points ("Diagnose context",
 * D355): what a host implements, and what a builder adds without forking
 * the kit (/vendor/trace/kit.js).
 *
 * One kit, three hosts: xbind's chrome (tile agent sessions), an agent
 * template instance's own debug/ page (AgTT: its builders may change it),
 * the sealed workspace agent's. Each hands createDebugger a TraceSource —
 * the read interface of docs/protocol/trace.md over its own transport —
 * its DbgCtx, and its extensions. An instance adds or replaces views, adds
 * detectors, node kinds, provenance resolvers and menu items as data, and
 * may wrap its source (to add fields from its own tables); the kit's own
 * code stays xbind's.
 *
 * Kit revision 1 (rev.js) holds the contract only: the typedefs below,
 * checkExt, and createDebugger's signature — which throws until the views
 * are built. The shapes are model/schema.js's.
 */
import { TRACE } from './rev.js';
import { ENUMS, READS } from './model/shapes.js';

/**
 * @typedef {import('./model/schema.js').Head} Head
 * @typedef {import('./model/schema.js').Caps} Caps
 * @typedef {import('./model/schema.js').CallsReq} CallsReq
 * @typedef {import('./model/schema.js').CallsPage} CallsPage
 * @typedef {import('./model/schema.js').CallReq} CallReq
 * @typedef {import('./model/schema.js').Call} Call
 * @typedef {import('./model/schema.js').PartsReq} PartsReq
 * @typedef {import('./model/schema.js').PartsAnswer} PartsAnswer
 * @typedef {import('./model/schema.js').Part} Part
 * @typedef {import('./model/schema.js').Prov} Prov
 * @typedef {import('./model/schema.js').BodyReq} BodyReq
 * @typedef {import('./model/schema.js').BodyAnswer} BodyAnswer
 * @typedef {import('./model/schema.js').StepsReq} StepsReq
 * @typedef {import('./model/schema.js').StepsPage} StepsPage
 * @typedef {import('./model/schema.js').SearchReq} SearchReq
 * @typedef {import('./model/schema.js').SearchAnswer} SearchAnswer
 * @typedef {import('./model/schema.js').FindingsReq} FindingsReq
 * @typedef {import('./model/schema.js').FindingsAnswer} FindingsAnswer
 * @typedef {import('./model/schema.js').Finding} Finding
 * @typedef {import('./model/schema.js').AnalysesReq} AnalysesReq
 * @typedef {import('./model/schema.js').AnalysesPage} AnalysesPage
 * @typedef {import('./model/schema.js').AnalyseReq} AnalyseReq
 * @typedef {import('./model/schema.js').AnalysisStarted} AnalysisStarted
 * @typedef {import('./model/schema.js').AnalysisReq} AnalysisReq
 * @typedef {import('./model/schema.js').Analysis} Analysis
 * @typedef {import('./model/schema.js').Severity} Severity
 */

/**
 * A trajectory's reads — what every host implements over its transport
 * (docs/protocol/trace.md: an instance's /runs/{id}/trace/…, xbind's
 * /api/xbin/term/sessions/<id>/trace/… and …/agent/history/<id>/trace/…,
 * ACP's _xbin/trace/*). Each read takes the request object the protocol
 * names and resolves to its answer; a refusal rejects with an Error whose
 * `body` is the TraceError. A source may serve more than a host's caps say
 * nothing of; the kit asks only for what `caps` allows.
 * @typedef {object} TraceSource
 * @property {Caps} caps                                        what it serves (Head.caps, known before the first read)
 * @property {function(): Promise<Head>} head
 * @property {function(CallsReq=): Promise<CallsPage>} calls
 * @property {function(CallReq): Promise<Call>} call
 * @property {function(PartsReq): Promise<PartsAnswer>} parts
 * @property {function(BodyReq): Promise<BodyAnswer>} body
 * @property {function(StepsReq=): Promise<StepsPage>} steps
 * @property {function(SearchReq): Promise<SearchAnswer>} search
 * @property {function(FindingsReq=): Promise<FindingsAnswer>} findings
 * @property {function(AnalysesReq=): Promise<AnalysesPage>} analyses
 * @property {function(AnalyseReq): Promise<AnalysisStarted>} analyse
 * @property {function(AnalysisReq): Promise<Analysis>} analysis
 * @property {function(function(Head): void): function(): void} [watch]  call back with each new head while it runs (Head.rev moved); returns the unsubscribe
 */

/**
 * What the host gives the debugger: who reads, and how to leave it for the
 * host's own places. Every function is optional but `close`; the kit hides
 * what a host leaves out.
 * @typedef {object} DbgCtx
 * @property {string} id                             the host: one of HOSTS
 * @property {string} me                             the reader's user id
 * @property {string} role                           what they may do: `viewer` (reads), `participant` (also starts analyses), `owner`
 * @property {function(string): void} [openInHost]   open a ref in the host's own view of it (a run's conversation, a session's Agent tab)
 * @property {function(string): void} [openFile]     open a workspace path in the code editor
 * @property {function(Prov): void} [openSource]     open where a part came from (a class's settings, an MCP server's row)
 * @property {function(string): string} [link]       a deep link to a ref, for Copy link
 * @property {function(string): void} [copy]         put text on the clipboard
 * @property {function(): void} close                close the debugger
 */

/**
 * A view: a tab of the debugger, loaded when first shown.
 * @typedef {object} ViewDef
 * @property {string} id                             unique; an extension's own view takes an id the kit does not use
 * @property {string} title                          its tab's words
 * @property {string} [icon]                         a /vendor/bx-icons.js name
 * @property {number} [order]                        where its tab sits (the kit's: 10, 20, …)
 * @property {string} [replaces]                     the id of a kit view it stands in for
 * @property {function(Head): boolean} [when]        shown only for heads it says yes to
 * @property {function(): Promise<ViewModule>} load  import() of its module
 */

/**
 * A view's module.
 * @typedef {object} ViewModule
 * @property {function(HTMLElement, ViewApi): ViewHandle} mount
 */

/**
 * What a mounted view is given. It grows with the kit's revisions.
 * @typedef {object} ViewApi
 * @property {TraceSource} source                    the (wrapped) source
 * @property {Head} head                             the head as last read
 * @property {DbgCtx} ctx
 * @property {function(string): void} select         select a ref: every view follows
 * @property {function(): (string|null)} selection   the ref selected now
 * @property {function(string, function(*): void): function(): void} on   'select' | 'head' | 'findings' events; returns the unsubscribe
 */

/**
 * @typedef {object} ViewHandle
 * @property {function(string): void} select        the selection moved
 * @property {function(): void} update              the head moved (new calls, steps)
 * @property {function(): void} destroy
 */

/**
 * A deterministic detector: pure, run over what it `needs`, reporting
 * through `emit`.
 * @typedef {object} DetectorDef
 * @property {string} id                             `x.<name>` for an extension's (a Finding's `detector`)
 * @property {string} title
 * @property {Severity} severity                     what its findings are, unless one says otherwise
 * @property {string[]} needs                        the reads it uses (READS' names: `calls`, `steps`, `parts`, …)
 * @property {function(object, function(FindingDraft): void): void} run   (trajectory model, emit)
 */

/**
 * What a detector emits; the kit makes the Finding (id, detector).
 * @typedef {object} FindingDraft
 * @property {string[]} refs
 * @property {string} text
 * @property {string} [title]
 * @property {Severity} [severity]
 * @property {number[]} [calls]                      [from, to]
 * @property {boolean} [possible]
 * @property {object} [data]
 */

/**
 * A node kind of a builder's own agent (a journal step kind its backend
 * writes, served as an Event of that kind).
 * @typedef {object} KindDef
 * @property {string} kind                           `x.<name>`
 * @property {string} label
 * @property {string} [icon]                         a /vendor/bx-icons.js name
 * @property {string} [lane]                         the lane it is drawn in (`events` by default)
 * @property {string} token                          its colour: a theme token, `--bx-term-green`
 * @property {function(object, function): *} [detail]  (node, lit's html) → its inspector body
 */

/**
 * A provenance resolver: says where a part came from, and opens it.
 * @typedef {object} ProvDef
 * @property {function(Part): boolean} match
 * @property {function(Part): string} label
 * @property {function(Part, DbgCtx): void} [open]
 */

/**
 * A menu item on a node.
 * @typedef {object} MenuDef
 * @property {string} id
 * @property {string} where                          the ref kind it is offered on: `call`, `part`, `step`, `run`, `session`, `analysis`
 * @property {string} label
 * @property {function(string): boolean} [when]
 * @property {function(string, DbgCtx): void} run
 */

/**
 * A builder's additions, as data.
 * @typedef {object} TraceExt
 * @property {string} id
 * @property {ViewDef[]} [views]
 * @property {DetectorDef[]} [detectors]
 * @property {KindDef[]} [kinds]
 * @property {ProvDef[]} [provenance]
 * @property {MenuDef[]} [menus]
 */

/**
 * @typedef {object} DebuggerOpts
 * @property {HTMLElement} el                        where it mounts (it fills it)
 * @property {TraceSource} source
 * @property {DbgCtx} host
 * @property {TraceExt[]} [extensions]
 * @property {string} [at]                           a ref to select first (a deep link's)
 * @property {string} [view]                         the view to show first
 * @property {number[]} [range]                      [a, b]: UTF-16 units of `at`'s part text to mark (a deep link's &range=, with &part=)
 */

/**
 * @typedef {object} Debugger
 * @property {function(string): void} select
 * @property {function(string): void} show           show a view by id
 * @property {function(): void} destroy
 */

/** The hosts: xbind's chrome, an agent template instance, the workspace agent. */
export const HOSTS = Object.freeze(['xbind', 'agtt', 'ws']);

/** Where a MenuDef may be offered. */
export const MENU_WHERE = Object.freeze(['call', 'part', 'step', 'run', 'session', 'analysis']);

export const NOT_BUILT = `the debugger kit's views are not built yet: kit revision ${TRACE} holds its contract only`;

/**
 * Mount the debugger. Not built yet: it throws.
 * @param {DebuggerOpts} opts
 * @returns {Debugger}
 */
export function createDebugger(opts) {
  void opts;
  throw new Error(NOT_BUILT);
}

/**
 * The problems of an extension (its shape, not what its functions do); []
 * when the kit can take it. createDebugger refuses one with problems.
 * @param {TraceExt} ext
 * @returns {string[]}
 */
export function checkExt(ext) {
  const out = [];
  const fn = (v) => typeof v === 'function';
  const str = (v) => typeof v === 'string' && v.length > 0;
  if (!ext || typeof ext !== 'object') return ['an extension is an object'];
  if (!str(ext.id)) out.push('id: a string');
  const list = (name, each) => {
    if (ext[name] === undefined) return;
    if (!Array.isArray(ext[name])) return void out.push(`${name}: an array`);
    ext[name].forEach((x, i) => { if (!x || typeof x !== 'object') out.push(`${name}[${i}]: an object`); else each(x, `${name}[${i}]`); });
  };
  const own = /^x\.[a-z][a-z0-9.-]*$/;
  const reads = READS.map((r) => r[0]);
  list('views', (v, p) => {
    if (!str(v.id)) out.push(`${p}.id: a string`);
    if (!str(v.title)) out.push(`${p}.title: a string`);
    if (!fn(v.load)) out.push(`${p}.load: a function`);
    if (v.when !== undefined && !fn(v.when)) out.push(`${p}.when: a function`);
    if (v.order !== undefined && typeof v.order !== 'number') out.push(`${p}.order: a number`);
  });
  list('detectors', (d, p) => {
    if (!own.test(d.id || '')) out.push(`${p}.id: x.<name>`);
    if (!str(d.title)) out.push(`${p}.title: a string`);
    if (!ENUMS.Severity[0].includes(d.severity)) out.push(`${p}.severity: ${ENUMS.Severity[0].join(' | ')}`);
    if (!Array.isArray(d.needs) || d.needs.some((r) => !reads.includes(r))) out.push(`${p}.needs: reads of ${reads.join(', ')}`);
    if (!fn(d.run)) out.push(`${p}.run: a function`);
  });
  list('kinds', (k, p) => {
    if (!own.test(k.kind || '')) out.push(`${p}.kind: x.<name>`);
    if (!str(k.label)) out.push(`${p}.label: a string`);
    if (!/^--bx-[a-z0-9-]+$/.test(k.token || '')) out.push(`${p}.token: a theme token (--bx-…)`);
    if (k.detail !== undefined && !fn(k.detail)) out.push(`${p}.detail: a function`);
  });
  list('provenance', (r, p) => {
    if (!fn(r.match)) out.push(`${p}.match: a function`);
    if (!fn(r.label)) out.push(`${p}.label: a function`);
    if (r.open !== undefined && !fn(r.open)) out.push(`${p}.open: a function`);
  });
  list('menus', (m, p) => {
    if (!str(m.id)) out.push(`${p}.id: a string`);
    if (!MENU_WHERE.includes(m.where)) out.push(`${p}.where: ${MENU_WHERE.join(' | ')}`);
    if (!str(m.label)) out.push(`${p}.label: a string`);
    if (!fn(m.run)) out.push(`${p}.run: a function`);
  });
  return out;
}
