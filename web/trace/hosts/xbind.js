/**
 * trace/hosts/xbind.js — the debugger in xbind's own chrome ("Diagnose
 * context" host H1, D355): a tile agent session of any coding agent, live or
 * ended, read through xbind's routes (docs/protocol/trace.md §Transports):
 *
 *   /api/xbin/term/sessions/<id>/trace/<read>   a live session
 *   /api/xbin/agent/history/<id>/trace/<read>   an ended one
 *
 * Where xbind serves no trace for a session — its routes answer 501
 * `unsupported` (a coding agent on its own sign-in: xbind never sees its
 * model calls), or this xbind has no such routes (a plain 404, not a
 * TraceError) — the trajectory is built here from the event log the Agent
 * tab already reads (`…/events`), by the kit's model (`fromAcpLog`,
 * /vendor/trace/model/from-acp.js), and the overlay says so: "As xbind saw
 * it over ACP". A refusal (403) or a session that is gone (a TraceError
 * `not_found`, `gone`) is said as such and never answered from the log.
 *
 * Loaded by /vendor/trace/open.js when the debugger opens, never before;
 * loadKit() below names the kit's debugger; a connector's capture also takes
 * the kit's composing source (/vendor/trace/sources/compose.js), the log beside it.
 *
 *   mount(el, {kind, id, at, view, range, title, ctx}, ui) → Debugger
 *   sessionSource({kind, id}) → {source, truth, note}
 *   httpSource(base, opts) → TraceSource over a trace route's base URL
 */

/** loadKit(): the debugger kit's createDebugger (/vendor/trace/kit.js) — the kit's default views and detectors are its own (defaults.js). */
export async function loadKit() {
  const kit = await import('/vendor/trace/kit.js');
  return { createDebugger: kit.createDebugger, NOT_BUILT: kit.NOT_BUILT || '' };
}

// ---- a TraceSource over HTTP ------------------------------------------------------------

const enc = encodeURIComponent;

// a read's request object as its HTTP query: arrays comma-separated, `hashes` as `h`, absent fields left out
export function queryOf(req, skip = []) {
  const q = [];
  for (const [k, v] of Object.entries(req || {})) {
    if (v == null || skip.includes(k)) continue;
    const name = k === 'hashes' ? 'h' : k;
    q.push(`${name}=${Array.isArray(v) ? v.map(enc).join(',') : enc(String(v))}`);
  }
  return q.length ? `?${q.join('&')}` : '';
}

/** A refused read, as kit.js types it: an Error whose `body` is the TraceError. */
export class TraceRefused extends Error {
  constructor(status, body) {
    super((body && body.error) || `HTTP ${status}`);
    this.status = status;
    this.body = body && typeof body === 'object' && body.code ? body : null;
  }
}

/** pathOf(read, req): the route under a trace base for a read (docs/protocol/trace.md §Transports) */
export function pathOf(read, req = {}) {
  switch (read) {
    case 'call': return `/call/${enc(req.n)}${queryOf(req, ['n'])}`;
    case 'body': return `/body/${enc(req.n)}${queryOf(req, ['n'])}`;
    case 'analysis': return `/analyses/${enc(req.id)}`;
    case 'analyse': return '/analyses';
    case 'stop': return `/analyses/${enc(req.id)}/stop`;
    default: return `/${read}${queryOf(req)}`;
  }
}

/**
 * httpSource(base, {fetch, head}): the read interface over a route's base
 * (…/trace). fetch is the transport (the page's own; a tile's xbin.fetch);
 * head, a head already read (the source's caps from it). watch polls head
 * while the trajectory runs and the page is shown.
 */
export function httpSource(base, opts = {}) {
  const f = opts.fetch || ((u, o) => globalThis.fetch(u, o));
  const read = async (name, req) => {
    const post = name === 'analyse' || name === 'stop';
    const r = await f(base + pathOf(name, req), post
      ? { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(req || {}) } : undefined);
    const body = await r.json().catch(() => null);
    if (!r.ok) throw new TraceRefused(r.status, body);
    return body;
  };
  const src = {
    caps: (opts.head && opts.head.caps) || { exact: false, body: false, search: false, findings: false, analyse: false, watch: false },
    head: async () => { const h = await read('head'); if (h && h.caps) src.caps = h.caps; return h; },
    watch(cb) {
      let rev = opts.head ? opts.head.rev : -1, stop = false;
      const tick = async () => {
        if (stop) return;
        if (globalThis.document?.visibilityState !== 'hidden') {
          try { const h = await src.head(); if (h.rev !== rev) { rev = h.rev; cb(h); } if (h.t1) { stop = true; return; } } catch { /* the next tick tries again */ }
        }
        if (!stop) setTimeout(tick, WATCH_MS);
      };
      setTimeout(tick, WATCH_MS);
      return () => { stop = true; };
    },
  };
  for (const name of ['calls', 'call', 'parts', 'body', 'steps', 'search', 'findings', 'analyses', 'analyse', 'analysis']) src[name] = (req) => read(name, req);
  src.stopAnalysis = (req) => read('stop', req); // rev. 3
  return src;
}
const WATCH_MS = 2000;

// ---- a tile agent session's source -----------------------------------------------------------

/** traceBase({kind, id}): the trace routes of a session, or of a past one */
export const traceBase = ({ kind, id }) => (kind === 'history' ? `/api/xbin/agent/history/${enc(id)}/trace` : `/api/xbin/term/sessions/${enc(id)}/trace`);
const sessionRow = ({ id }) => `/api/xbin/term/sessions/${enc(id)}`;
const eventsBase = ({ kind, id }) => (kind === 'history' ? `/api/xbin/agent/history/${enc(id)}/events` : `/api/xbin/term/sessions/${enc(id)}/events`);

/** What the overlay's chip says of each kind of source. */
export const TRUTH_WORDS = Object.freeze({
  engine: ['Exact: the requests as sent', 'xbin Agent recorded each model request when it sent it'],
  connector: ['Exact: the requests through the workspace\'s models', 'the workspace\'s LLM connector kept each request of this session, as the agent sent it'],
  acp: ['As xbind saw it over ACP', 'this coding agent\'s model requests are not visible to xbind (its own sign-in, or capture off): what is shown is what the agent reported — its messages, tool calls and usage'],
});

/**
 * sessionSource({kind, id}, fetch, model): the source for a session — its trace
 * routes when xbind serves them, else its event log — and the words for
 * how true it is ({source, kind: 'engine' | 'connector' | 'acp', head, st}).
 * A live session that is not found there any more has ended: its history
 * (the same id) is read instead, and `st` says so. Rejects with what to say
 * when neither can be read.
 */
export async function sessionSource(st, f = (u, o) => globalThis.fetch(u, o), model = fromAcp) {
  try {
    return await sourceAt(st, f, model);
  } catch (e) {
    if (st.kind !== 'session' || !e || e.status !== 404) throw e;
    return sourceAt({ ...st, kind: 'history' }, f, model);
  }
}

async function sourceAt(st, f, model) {
  const base = traceBase(st);
  const r = await f(`${base}/head`);
  const body = await r.json().catch(() => null);
  if (r.ok && body && body.caps) {
    const http = httpSource(base, { fetch: f, head: body });
    // the connector's capture holds what reached the model; the approvals, questions, plans and turn ends are the
    // session's event log's: the kit's composing source lays the log's steps beside the capture's (matched by tool call id)
    if (body.source === 'connector') {
      const { composeSource } = await import('/vendor/trace/sources/compose.js');
      const source = composeSource({ trace: http, merge: true, log: () => readLog(st, f), fromLog: async ({ events, meta }) => (await model()).fromAcpLog(events, logMeta(st, meta)) });
      return { source, kind: 'connector', head: body, st };
    }
    return { source: http, kind: body.source || 'engine', head: body, st };
  }
  const code = body && body.code;
  // xbind serves this session no trace (unsupported), or has no trace routes at all (a 404 that is no TraceError): the log
  if (r.status === 501 || code === 'unsupported' || (r.status === 404 && !code)) return { source: await logSource(st, f, model), kind: 'acp', head: null, st };
  throw new TraceRefused(r.status, body);
}

// the whole event log (a live session's from its first event, a page at a time; a past one's in one answer), the
// pictures in it by reference (D416): the reducer reads no picture, and they are most of what a log weighs
async function readLog(st, f) {
  if (st.kind === 'history') {
    const r = await f(`${eventsBase(st)}?images=ref`);
    if (!r.ok) throw new TraceRefused(r.status, await r.json().catch(() => null));
    const d = await r.json();
    return { events: d.events || [], meta: d.meta || null };
  }
  const events = [];
  let since = 0;
  for (let i = 0; i < LOG_PAGES; i++) {
    const r = await f(`${eventsBase(st)}?since=${since}&images=ref`);
    if (!r.ok) throw new TraceRefused(r.status, await r.json().catch(() => null));
    const d = await r.json();
    const got = d.events || [];
    events.push(...got);
    if (!got.length || d.next == null || d.next <= since) break;
    since = d.next;
  }
  // which coding agent it is, and its name: the session's own row (best effort — the log alone still reads)
  let meta = null;
  try {
    const r = await f(sessionRow(st));
    if (r.ok) meta = await r.json();
  } catch { /* the log is enough */ }
  return { events, meta };
}
const LOG_PAGES = 200;

/**
 * logMeta(st, facts): what the kit's reducer is told of the session beside
 * its log (fromAcpLog's meta: id, kind, provider, name, tile, created,
 * ended, preview) — a history entry's own facts, or a live session's row;
 * the id and the kind are the ones that were asked for, whatever a row says.
 */
export function logMeta(st, facts) {
  const m = facts && typeof facts === 'object' ? facts : {};
  const out = { id: st.id, kind: st.kind };
  for (const k of ['provider', 'name', 'created', 'ended', 'preview']) if (m[k] != null && m[k] !== '') out[k] = m[k];
  const tile = m.tile || m.cwd;
  if (tile) out.tile = String(tile);
  return out;
}

// the kit's reducer of an event log (the model's fromAcpLog), imported only for a session that needs it
const fromAcp = () => import('/vendor/trace/model/from-acp.js');

async function logSource(st, f, load) {
  const [{ events, meta }, model] = await Promise.all([readLog(st, f), load()]);
  const out = await model.fromAcpLog(events, logMeta(st, meta));
  if (!out || typeof out.head !== 'function') throw new Error('the kit read no trajectory from this session\'s event log');
  // (a model that answers synchronously is a source too: each read becomes a promise)
  const src = { caps: out.caps };
  for (const k of Object.keys(out)) src[k] = typeof out[k] === 'function' ? (...a) => Promise.resolve(out[k](...a)) : out[k];
  return src;
}

// ---- mounting ----------------------------------------------------------------------------

/** refusal(e): what the overlay says of a read that failed — [head, text] */
export function refusal(e) {
  const code = e && e.body && e.body.code, st = e && e.status;
  if (code === 'forbidden' || st === 403) return ['You may not read this session\'s trace', 'Its trace is for whoever may drive the session — its creator — and, once it ended, its owner; an admin\'s pass doesn\'t reach it.'];
  if (code === 'gone' || code === 'not_found' || st === 410) return ['This session is gone', 'Its history was forgotten or is no longer kept: there is nothing left to show.'];
  if (code === 'unavailable' || st === 503) return ['The workspace\'s vault is sealed', 'This session\'s requests are kept sealed in the vault: ask again once the vault is unsealed.'];
  if (/not built yet/.test((e && e.message) || '')) return ['The debugger isn\'t built in this xbind yet', 'This xbind serves the trace\'s contract only (kit revision 1): its views come with a later xbind.'];
  return ['The context debugger couldn\'t read this session', 'Try again in a moment; if it stays so, the session\'s agent may have stopped answering.'];
}

let me = null; // the reader's id (GET /api/xbin/whoami), once a page
const whoami = () => (me ||= fetch('/api/xbin/whoami').then((r) => (r.ok ? r.json() : {})).then((w) => w.user || w.id || '', () => ''));

/**
 * mount(el, opts, ui): the debugger on a session in el. opts.ctx: the
 * host's own hooks (openInHost: show a session's Agent tab). ui: the
 * overlay's (open.js): title, truth, fail, close.
 */
export async function mount(el, opts, ui) {
  let st = { kind: opts.kind === 'history' ? 'history' : 'session', id: opts.id };
  let got;
  try {
    [got] = await Promise.all([sessionSource(st), whoami()]);
  } catch (e) {
    const [h, t] = refusal(e);
    ui.fail(h, t, e && e.body ? e.body.error : e && e.message);
    return null;
  }
  st = got.st || st; // (a live session that ended meanwhile is read from its history)
  const [chip, tip] = TRUTH_WORDS[got.kind] || TRUTH_WORDS.acp;
  ui.truth(chip, tip);
  if (!opts.title && got.head && got.head.title) ui.title(got.head.title);
  let kit;
  try { kit = await loadKit(); } catch (e) { ui.fail('The debugger didn\'t load', 'This xbind could not load the debugger\'s kit (/vendor/trace/kit.js). Reload the page.', e && e.message); return null; }
  const own = opts.ctx || {};
  const host = {
    id: 'xbind',
    me: await whoami(),
    role: 'owner', // the session's own reader: its creator (the routes decide; caps.analyse says whether they may start one)
    truth: got.kind,
    openInHost: (ref) => {
      if (own.openInHost && own.openInHost(ref)) { ui.close(); return; } // the host shows it (a session's tab): the debugger steps aside
      const m = /^session:(.+)$/.exec(ref || ''); // another session (a sub-agent): its debugger in this one's place
      if (m) import('/vendor/trace/open.js').then((o) => o.openTrace({ kind: 'session', id: m[1], ctx: opts.ctx }));
    },
    link: (ref) => {
      const c = /^call:(\d+)$/.exec(ref || ''), p = /^part:([0-9a-f]{64})$/.exec(ref || '');
      return `${location.origin}/xbin/trace#${st.kind === 'history' ? 'h' : 's'}=${enc(st.id)}${c ? `&call=${c[1]}` : ''}${p ? `&part=${p[1]}` : ''}`;
    },
    copy: (text) => navigator.clipboard?.writeText(text),
    close: () => ui.close(),
  };
  if (!ui.open) return null; // closed meanwhile
  try {
    el.replaceChildren(); // the grey layout goes: the debugger fills el (and says its own loading)
    return kit.createDebugger({ el, source: got.source, host, extensions: [], at: opts.at || undefined, view: opts.view || undefined, range: opts.range || undefined });
  } catch (e) {
    const [h, t] = refusal(e);
    ui.fail(h, t, e && e.message);
    return null;
  }
}
