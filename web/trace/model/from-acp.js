/**
 * trace/model/from-acp.js — a tile agent session's event log as a
 * trajectory (/vendor/trace/model/from-acp.js, D354): the source of the
 * "acp" flavour, for a session whose agent serves no trace of its own and
 * whose model calls no connector captured — every field as xbind saw it
 * over ACP, the requests unknown (Head.notes says why).
 *
 *   const src = fromAcpLog(events, meta);      // events: the log ({seq, ts, type, data}), meta: the session's
 *   await src.head();  await src.steps({});   // the read interface (TraceSource): calls is empty, call and body refuse
 *   src.push(...more);                         // a live session: new events extend it, no rebuild; watchers hear of it
 *   src.sync.steps({})                         // the same reads, synchronous
 *
 * `meta` takes the fields of a history entry or a live session (HistoryMeta:
 * id, provider, name, tile, created, ended, parent, …) and, optionally,
 * `kind` ('session' | 'history'), `agent` (the agent's name as people see
 * it), `now` (ms since the epoch: how long a wait still open has lasted;
 * default the newest event's time). Every answer has its shape
 * (model/validate.js, strict) and keeps the protocol's bounds.
 */
import { AcpFold } from './acp-fold.js';
import { PROTOCOL, LIMITS, CALL_COLS, DRIFT } from './shapes.js';
import { utf8Len } from './sha256.js';

const NAMES = { xbin: 'xbin Agent', claude: 'Claude Code', codex: 'Codex', gemini: 'Gemini CLI', opencode: 'OpenCode' };
const DICT = new Set(CALL_COLS.filter((c) => c[1] === 'dict').map((c) => c[0]));
const DEF = CALL_COLS.filter((c) => c[2]).map((c) => c[0]);
const jsonLen = (v) => utf8Len(JSON.stringify(v));

/** A refused read: `body` is the TraceError a transport answers. */
function refuse(code, error) {
  const e = new Error(error);
  e.body = { error, code, docs: '/docs/protocol/trace.md' };
  return e;
}

/** ms since the epoch of a time a history entry gives (RFC 3339 text or a number); 0 when it has none. */
function msOf(v) {
  if (typeof v === 'number' && Number.isFinite(v)) return v;
  if (typeof v === 'string' && v) { const t = Date.parse(v); return Number.isFinite(t) ? t : 0; }
  return 0;
}

/** A part's text served [offset, offset+limit), never splitting a surrogate pair. */
function slice(text, offset, limit) {
  let a = Math.min(Math.max(0, offset), text.length);
  if (a > 0 && a < text.length && (text.charCodeAt(a) & 0xfc00) === 0xdc00) a--;
  let b = Math.min(text.length, a + limit);
  if (b < text.length && b > a && (text.charCodeAt(b) & 0xfc00) === 0xdc00) b--;
  return [a, b];
}

/**
 * @param {object[]} [events]  the event log, in seq order
 * @param {object} [meta]
 * @returns {object} a TraceSource with `push`, `sync` and `fold`
 */
export function fromAcpLog(events = [], meta = {}) {
  const F = new AcpFold(meta);
  const watchers = new Set();
  let rev = 0;
  for (const e of events) F.apply(e);
  rev = F.events;

  const ended = () => !!meta.ended || F.status === 'done' || F.status === 'error';
  const caps = () => ({ exact: false, body: false, search: true, findings: false, analyse: false, watch: !meta.ended });
  const partOf = (h) => F.parts.get(h) || (F.open && F.openPart()?.h === h ? F.openPart() : undefined);

  function head() {
    F.settle();
    const provider = String(meta.provider || '');
    const steps = F.steps;
    const t = { calls: 0, attempts: 0, in: 0, out: 0, cached: null, reasoning: 0, cost: F.cost, ms: 0, tools: F.nTools, compactions: F.nCmp, steps: steps.length,
      parts: F.parts.size, partBytes: F.partBytes };
    const sessions = [...F.sessions.values()].map((s) => ({ ...s }));
    const name = String(meta.agent || NAMES[provider] || F.agentName || provider || 'Coding agent');
    const t1 = msOf(meta.ended) || (ended() ? F.tLast : 0);
    return {
      v: PROTOCOL, id: String(meta.id || ''), kind: meta.kind || (meta.ended ? 'history' : 'session'),
      title: String(meta.name || meta.title || F.title || meta.preview || name), agent: { name, provider, engine: provider === 'xbin' ? 'xbin' : '', class: '', model: F.model || '' },
      source: 'acp', truth: 'unknown', status: meta.ended ? (F.status === 'error' ? 'error' : 'done') : F.status,
      t0: F.t0 || msOf(meta.created), t1: t1 || null, rev,
      caps: caps(),
      totals: t, runs: [], sessions: sessions.slice(0, LIMITS.runs), cut: sessions.length > LIMITS.runs, models: [...F.models], window: null,
      notes: [{ code: 'harness.hidden', text: `${name} is known here from its event log only: ${DRIFT['harness.hidden']}` }],
      limits: { answer: LIMITS.answer, calls: LIMITS.calls, recipe: LIMITS.recipe, hashes: LIMITS.hashes, partRange: LIMITS.partRange, bodyRange: LIMITS.bodyRange, steps: LIMITS.steps, hits: LIMITS.hits, runs: LIMITS.runs },
    };
  }

  function callsRead(req = {}) {
    const fields = req.fields || DEF;
    for (const f of fields) if (!CALL_COLS.some((c) => c[0] === f)) throw refuse('bad_request', `no column ${f}`);
    const from = req.from ?? 1;
    if (!Number.isSafeInteger(from) || from < 1) throw refuse('bad_request', 'from is a call number, 1 or more');
    return { from, count: 0, total: 0, next: null, fields, cols: Object.fromEntries(fields.map((f) => [f, []])), dict: Object.fromEntries(fields.filter((f) => DICT.has(f)).map((f) => [f, []])) };
  }

  const noCalls = () => { throw refuse('unsupported', 'this trajectory has no model calls: only its event log is known'); };

  function partsRead(req) {
    const hashes = req?.hashes;
    if (!Array.isArray(hashes) || !hashes.length || hashes.length > LIMITS.hashes) throw refuse('bad_request', `hashes: 1 to ${LIMITS.hashes}`);
    const offset = req.offset ?? 0;
    const limit = Math.min(req.limit ?? LIMITS.partText, LIMITS.partRange);
    let left = LIMITS.answer - 4096;
    const out = { parts: [], missing: [] };
    for (const h of hashes) {
      const p = partOf(h);
      if (!p) { out.missing.push(h); continue; }
      const x = { h: p.h, kind: p.kind, enc: p.enc, bytes: p.bytes, units: p.units, tokens: p.tokens, source: p.source, first: 0, last: 0, uses: 0, spans: [], versionOf: null, truth: 'acp', blob: null };
      const [a, b] = slice(p.text, offset, limit);
      const text = p.text.slice(a, b);
      if (jsonLen(text) + 1024 > left) x.cut = true;
      else { Object.assign(x, { text, offset: a, end: b }); left -= jsonLen(text); }
      left -= 700;
      out.parts.push(x);
    }
    return out;
  }

  /** A step as served: the open message's part as it stands, the waits brought up to now. */
  const served = (s) => (F.open && F.open.step === s ? { ...s, part: F.openPart().h } : { ...s });

  function stepsRead(req = {}) {
    F.settle();
    const from = req.from ?? 1;
    if (!Number.isSafeInteger(from) || from < 1) throw refuse('bad_request', 'from is a seq, 1 or more');
    const limit = Math.min(req.limit ?? 1000, LIMITS.steps);
    const kinds = req.kinds ? new Set(req.kinds) : null;
    const steps = F.steps;
    const items = [];
    let left = LIMITS.answer - 4096;
    let i = from - 1;
    for (; i < steps.length && items.length < limit; i++) {
      if (kinds && !kinds.has(steps[i].kind)) continue;
      const s = served(steps[i]);
      const n = jsonLen(s) + 1;
      if (n > left && items.length) break;
      left -= n;
      items.push(s);
    }
    while (i < steps.length && kinds && !kinds.has(steps[i].kind)) i++;
    return { from, next: i < steps.length ? i + 1 : null, total: steps.length, items };
  }

  function searchRead(req) {
    const q = req?.q;
    if (typeof q !== 'string' || !q.length || q.length > LIMITS.query) throw refuse('bad_request', `q: 1 to ${LIMITS.query} units`);
    const from = req.from ?? 0;
    const limit = Math.min(req.limit ?? 50, LIMITS.hits);
    const kinds = req.kinds ? new Set(req.kinds) : null;
    const needle = q.toLowerCase();
    const hits = [];
    let total = 0;
    const all = [...F.parts.values(), ...(F.open ? [F.openPart()] : [])];
    for (const p of all) {
      if (kinds && !kinds.has(p.kind)) continue;
      const hay = p.text.toLowerCase();
      for (let at = hay.indexOf(needle); at >= 0; at = hay.indexOf(needle, at + needle.length)) {
        if (total >= from && hits.length < limit) {
          const [sa, sb] = slice(p.text, Math.max(0, at - 100), needle.length + 200);
          hits.push({ h: p.h, kind: p.kind, offset: at, end: at + q.length, snippet: p.text.slice(sa, sb).slice(0, LIMITS.snippet), snippetAt: sa, first: 0, last: 0, uses: 0 });
        }
        total++;
      }
    }
    return { q, from, next: from + hits.length < total ? from + hits.length : null, total, hits, cut: false };
  }

  const sync = {
    head,
    calls: callsRead,
    call: noCalls,
    parts: partsRead,
    body: () => { throw refuse('unsupported', 'this trajectory has no request bodies: only its event log is known'); },
    steps: stepsRead,
    search: searchRead,
    findings: () => { throw refuse('unsupported', 'this source runs no detectors: the debugger runs them on the event log itself'); },
    analyses: (req) => ({ from: req?.from ?? 0, next: null, items: [] }),
    analyse: () => { throw refuse('forbidden', 'nothing to analyse: no request of this trajectory is known'); },
    analysis: (req) => { throw refuse('not_found', `no analysis ${req?.id ?? ''}`); },
  };

  const src = {
    get caps() { return caps(); },
    sync,
    fold: F,
    /** Append events of a live session (in seq order); watchers get the new head. */
    push(...more) {
      for (const e of more) F.apply(e);
      rev = F.events;
      if (watchers.size) { const h = head(); for (const fn of watchers) fn(h); }
    },
    /** Call back with each new head while the session runs; returns the unsubscribe. */
    watch(fn) { watchers.add(fn); return () => watchers.delete(fn); },
  };
  for (const [k, fn] of Object.entries(sync)) src[k] = async (req) => fn(req);
  return src;
}
