/**
 * trace/model/synth.js — a synthetic trajectory that serves the whole read
 * interface of the trace protocol from memory (/vendor/trace/model/synth.js,
 * D354): the source the kit's views, its detectors and the analyst are
 * tested on before — and beside — any real capture. Pure and seeded: node
 * tests and the UI harness get the same bytes from the same options.
 *
 *   const src = synth({ seed: 7, calls: 5000 });
 *   await src.head();  await src.calls({ from: 1 });  await src.call({ n: 12 });
 *   src.sync.parts({ hashes: [...] })   // the same reads, synchronous (tests)
 *   src.planted                         // where each scenario was planted
 *
 * What holds by construction, for later phases to test against:
 *   - a part's `h` is the SHA-256 of its bytes as sent;
 *   - a call's body is its recipe's entries' bytes, concatenated in order:
 *     `bodySha256` and `bodyLen` are computed from them, and `body` serves
 *     the same bytes;
 *   - a recipe's part tokens plus `litTokens` add up to `usage.in`.
 *
 * Options (all optional):
 *   seed         the generator's seed (default 1)
 *   calls        about how many model calls (default 200; 5,000 is the budget's size)
 *   scenarios    which of SCENARIOS to plant (default all), and of EXTRA_SCENARIOS (only by name)
 *   flavor       'engine' (our engine with capture), 'connector' (a coding agent through
 *                the connector: whole-message parts, an upstream body, inferred
 *                compactions), 'acp' (the event log only: no calls)
 *   captureFrom  calls before this `n` are served as reconstructed (default 1: none)
 *   scale        multiplies tool output sizes (default 1)
 *   budget       the token budget compactions keep to (default 40000)
 *   t0           when it began, ms since the epoch (default 2026-01-05T09:00Z)
 */
import { buildWorld } from './synth-world.js';
import { play, SCENARIOS, EXTRA_SCENARIOS } from './synth-plan.js';
import { PROTOCOL, LIMITS, CALL_COLS, PART_GROUP, DRIFT } from './shapes.js';
import { Sha256, sha256Hex, utf8, utf8Len } from './sha256.js';
import { findingsOf, analysesOf } from './synth-analyses.js';

export { SCENARIOS, EXTRA_SCENARIOS };

export const SYNTH_DEFAULTS = Object.freeze({
  seed: 1, calls: 200, scenarios: SCENARIOS, flavor: 'engine', captureFrom: 1, scale: 1, budget: 40000, t0: Date.UTC(2026, 0, 5, 9, 0, 0),
});

/** A refused read: `body` is the TraceError a transport answers. */
export class TraceError extends Error {
  constructor(code, error) {
    super(error);
    this.body = { error, code, docs: '/docs/protocol/trace.md' };
  }
}

const SESSION = 'sess-c0dex1';
const HISTORY = 'h-claude1';
const dec = new TextDecoder();
const strip = (o) => Object.fromEntries(Object.entries(o).filter(([k]) => k[0] !== '$'));
const jsonLen = (v) => utf8Len(JSON.stringify(v));

export function synth(opts = {}) {
  const o = { ...SYNTH_DEFAULTS, ...opts };
  o.scenarios = [...o.scenarios];
  const W = buildWorld(o);
  play(W);
  const flavor = o.flavor;
  const P = (h) => W.parts.get(h);
  const recon = (c) => c.n < o.captureFrom;

  // ---- what each flavor serves ---------------------------------------------------------
  const calls = flavor === 'acp' ? [] : W.calls;
  const acp = flavor === 'acp' ? acpView(W) : null;
  const parts = acp ? acp.parts : W.parts;
  const steps = (acp ? acp.steps : flavor === 'connector' ? connectorSteps(W) : W.steps).map(strip);
  const cutParts = W.steps.filter((s) => s.kind === 'tool' && s.cut).map((s) => (flavor === 'connector' ? jsonPartOf(s) : s.result));

  /** Every part a call's request holds, by hash: computed once, on first use. */
  let held = null;
  function holdIndex() {
    if (held) return held;
    held = new Map();
    const add = (h, n) => { let l = held.get(h); if (!l) held.set(h, (l = [])); if (l.at(-1) !== n) l.push(n); };
    for (const c of calls) {
      const x = c.ctx;
      for (const h of x.tools.hashes) add(h, c.n);
      for (const h of x.sys.set) add(h, c.n);
      for (let i = 0; i < x.count; i++) for (const e of x.epoch.msgs[i].head) if (typeof e !== 'string') add(e.h, c.n);
      if (x.reminder) add(x.reminder, c.n);
    }
    return held;
  }
  const flagsOf = (c) => {
    let f = c.flags | (recon(c) ? 16 : 0);
    const x = c.ctx;
    for (const h of cutParts) if ((x.epoch.first.get(h) ?? Infinity) < x.count) f |= 64;
    return f;
  };

  // ---- recipes and bodies --------------------------------------------------------------
  const shas = new Map();
  /** A call's recipe as served: literals merged, byte offsets and tokens on each entry. */
  function recipe(c, wire = 'client') {
    const x = c.ctx;
    const raw = [wire === 'upstream' ? upstreamHead(x.model) : W.env.envHead(x.model), ...x.tools.entries, W.env.envMid, ...x.sys.msg.head, x.sys.msg.close];
    for (let i = 0; i < x.count; i++) {
      const m = x.epoch.msgs[i];
      raw.push(...m.head);
      if (i === x.count - 1 && x.reminder) raw.push({ h: x.reminder });
      raw.push(m.close);
    }
    raw.push(W.env.envTail);
    const out = [];
    let at = 0;
    for (const e of raw) {
      if (typeof e === 'string') {
        if (!e) continue;
        const last = out.at(-1);
        if (last && 'lit' in last) last.lit += e; else out.push({ lit: e, at });
        at += utf8Len(e);
        continue;
      }
      const p = P(e.h);
      out.push({ h: p.h, kind: p.kind, at, len: p.blen, tokens: p.tokens });
      at += p.blen;
    }
    return out;
  }
  const upstreamHead = (model) => `{"model":${JSON.stringify(`openai/${model}`)},"stream":true,"stream_options":{"include_usage":true},"tools":[`;
  /** A body's SHA-256 and length, walking its recipe. */
  function bodySum(c, wire = 'client') {
    const k = `${c.n}/${wire}`;
    let s = shas.get(k);
    if (s) return s;
    const h = new Sha256();
    let len = 0;
    for (const e of recipe(c, wire)) {
      const b = 'lit' in e ? e.lit : P(e.h).bytes;
      h.update(b);
      len += utf8Len(b);
    }
    s = { sha: h.hex(), len };
    shas.set(k, s);
    return s;
  }
  const bodyText = (c, wire) => recipe(c, wire).map((e) => ('lit' in e ? e.lit : P(e.h).bytes)).join('');

  // ---- the reads -----------------------------------------------------------------------
  const callOf = (n) => {
    const c = calls[n - 1];
    if (!Number.isSafeInteger(n) || !c) throw new TraceError(flavor === 'acp' ? 'unsupported' : 'not_found', flavor === 'acp' ? 'this trajectory has no model calls: only its event log is known' : `no call ${n}`);
    return c;
  };
  const runOf = (c) => (flavor === 'connector' ? SESSION : c.run);
  const purposeOf = (c) => (flavor === 'connector' ? 'harness' : c.purpose);

  function head() {
    const t = { calls: calls.length, attempts: 0, in: 0, out: 0, cached: 0, reasoning: 0, cost: 0, ms: 0, tools: 0, compactions: 0, steps: steps.length, parts: parts.size, partBytes: 0 };
    for (const c of calls) {
      t.attempts += recon(c) ? 1 : c.attempts.length;
      t.in += c.usage.in; t.out += c.usage.out; t.reasoning += c.usage.reasoning; t.ms += c.ms; t.cost += c.cost;
      if (t.cached !== null) t.cached = recon(c) ? null : t.cached + c.usage.cached;
    }
    t.cost = calls.length ? Math.round(t.cost * 1e6) / 1e6 : null;
    if (flavor === 'acp') t.cached = null;
    for (const s of steps) { if (s.kind === 'tool') t.tools++; if (s.kind === 'compaction') t.compactions++; }
    for (const p of parts.values()) t.partBytes += p.blen;
    const exact = calls.some((c) => !recon(c));
    const notes = flavor === 'acp' ? [{ code: 'harness.hidden', text: `Claude Code ran on its own sign-in: ${DRIFT['harness.hidden']}` }]
      : o.captureFrom > 1 ? [{ code: 'calls.missing', text: `Calls before capture: ${DRIFT['calls.missing']}` }] : [];
    const agent = flavor === 'engine' ? { name: 'Coding agent', provider: 'agtt', engine: 'agtt', class: 'coding', model: W.MAIN }
      : flavor === 'connector' ? { name: 'Codex', provider: 'codex', engine: '', class: '', model: W.MAIN }
        : { name: 'Claude Code', provider: 'claude', engine: '', class: '', model: '' };
    return {
      v: PROTOCOL, id: flavor === 'engine' ? 'r1' : flavor === 'connector' ? SESSION : HISTORY,
      kind: flavor === 'engine' ? 'run' : flavor === 'connector' ? 'session' : 'history',
      title: W.root.title, agent, source: flavor, truth: exact ? 'exact' : calls.length ? 'reconstructed' : 'unknown', status: 'done',
      t0: o.t0, t1: W.t, rev: 1,
      caps: { exact, body: flavor !== 'acp', search: true, findings: true, analyse: flavor !== 'acp', watch: false },
      totals: t,
      runs: flavor === 'engine' ? W.runs.map(runShape) : [],
      sessions: W.sessions.map((s) => ({ ...s, parent: flavor === 'engine' ? '' : head0Id() })),
      cut: false,
      models: [...new Set(calls.map((c) => c.model))],
      window: flavor === 'acp' ? null : { tokens: 400000, from: 'listed' },
      notes,
      limits: { answer: LIMITS.answer, calls: LIMITS.calls, recipe: LIMITS.recipe, hashes: LIMITS.hashes, partRange: LIMITS.partRange, bodyRange: LIMITS.bodyRange, steps: LIMITS.steps, hits: LIMITS.hits, runs: LIMITS.runs },
    };
  }
  const head0Id = () => (flavor === 'connector' ? SESSION : HISTORY);
  function runShape(r) {
    const mine = calls.filter((c) => c.run === r.id);
    return { id: r.id, parent: r.parent, depth: r.depth, class: r.class, title: r.title, origin: r.origin, status: r.status, outcome: r.outcome,
      link: r.link, spawnedBy: r.spawnedBy, calls: mine.length, first: mine[0]?.n || 0, last: mine.at(-1)?.n || 0 };
  }

  const colValue = {
    run: runOf, purpose: purposeOf, at: (c) => c.at - o.t0, ms: (c) => c.ms, model: (c) => c.model, in: (c) => c.usage.in, out: (c) => c.usage.out,
    cached: (c) => (recon(c) ? -1 : c.usage.cached), reasoning: (c) => c.usage.reasoning, cost: (c) => Math.round(c.cost * 1e6),
    status: (c) => c.status, tools: (c) => c.response.toolCalls.length, flags: flagsOf, ttft: (c) => (recon(c) || c.ttftMs === null ? -1 : c.ttftMs),
    held: (c) => c.held, attempts: (c) => (recon(c) ? -1 : c.attempts.length), bytes: (c) => c.m.blen, parts: (c) => c.m.np,
    retryOf: (c) => (recon(c) ? 0 : c.retryOf), served: (c) => servedOf(c), wire: (c) => c.wire, finish: (c) => c.response.finish,
  };
  for (const g of new Set(Object.values(PART_GROUP))) colValue[`g.${g}`] = (c) => c.m.g[g] || 0;
  const COLS = new Map(CALL_COLS.map((c) => [c[0], c]));
  const servedOf = (c) => (flavor === 'connector' && !recon(c) ? `openai/${c.model}` : '');

  function callsPage(req = {}) {
    const fields = req.fields || CALL_COLS.filter((c) => c[2]).map((c) => c[0]);
    for (const f of fields) if (!COLS.has(f)) throw new TraceError('bad_request', `no column ${f}`);
    const from = req.from ?? 1;
    if (!Number.isSafeInteger(from) || from < 1) throw new TraceError('bad_request', 'from is a call number, 1 or more');
    let limit = Math.min(req.limit ?? LIMITS.calls, LIMITS.calls);
    for (;;) {
      const rows = calls.slice(from - 1, from - 1 + limit);
      const cols = {}, dict = {};
      for (const f of fields) {
        const get = colValue[f];
        if (COLS.get(f)[1] === 'dict') {
          const d = [], idx = new Map();
          cols[f] = rows.map((c) => { const v = get(c); if (!idx.has(v)) { idx.set(v, d.length); d.push(v); } return idx.get(v); });
          dict[f] = d;
        } else cols[f] = rows.map(get);
      }
      const end = from - 1 + rows.length;
      const page = { from, count: rows.length, total: calls.length, next: end < calls.length ? end + 1 : null, fields, cols, dict };
      if (jsonLen(page) <= LIMITS.answer || limit <= 1) return page;
      limit = Math.floor(limit / 2);
    }
  }

  function request(c, wire, from) {
    const r = recipe(c, wire);
    const sum = bodySum(c, wire);
    const rc = recon(c);
    const req = {
      truth: rc ? 'reconstructed' : 'exact', wire: c.wire, path: '/llm/v1/chat/completions', bodySha256: sum.sha, bodyLen: sum.len,
      parts: c.m.np, litTokens: c.m.litTokens, recipe: r.slice(from, from + LIMITS.recipe), from, next: null, total: r.length,
      drift: rc ? ['prompt.build', 'notes.now', 'tools.now', 'mask.approx', 'reminder.now'].map((code) => ({ code, text: DRIFT[code] })) : [],
    };
    if (rc && c.ctx.sys.sections.includes(W.sec.notes)) req.drift[1].part = W.sec.notes;
    for (;;) {
      req.next = from + req.recipe.length < r.length ? from + req.recipe.length : null;
      if (jsonLen(req) <= LIMITS.answer / 2 || req.recipe.length <= 1) return req;
      req.recipe = req.recipe.slice(0, Math.floor(req.recipe.length / 2));
    }
  }

  function callRead(req) {
    const c = callOf(req?.n);
    const from = req.from ?? 0;
    const rc = recon(c);
    return {
      n: c.n, run: runOf(c), purpose: purposeOf(c), at: rc ? Math.floor(c.at / 1000) * 1000 : c.at, ms: c.ms, ttftMs: rc ? null : c.ttftMs,
      model: c.model, served: servedOf(c), via: c.via, wire: c.wire, effort: c.effort, params: c.params,
      usage: { ...c.usage, cached: rc ? null : c.usage.cached }, cost: c.cost, status: c.status, error: rc ? '' : c.error,
      attempts: rc ? [] : c.attempts, held: c.held, retryOf: rc ? 0 : c.retryOf, step: flavor === 'connector' ? '' : c.step,
      request: request(c, 'client', from),
      upstream: flavor === 'connector' && !rc ? request(c, 'upstream', from) : null,
      response: { ...c.response, msg: flavor === 'connector' ? '' : c.response.msg, responseId: rc ? '' : c.response.responseId },
    };
  }

  /** A part's text served [offset, offset+limit), never splitting a surrogate pair. */
  function slice(text, offset, limit) {
    let a = Math.min(offset, text.length);
    if (a > 0 && a < text.length && (text.charCodeAt(a) & 0xfc00) === 0xdc00) a--;
    let b = Math.min(text.length, a + limit);
    if (b < text.length && b > a && (text.charCodeAt(b) & 0xfc00) === 0xdc00) b--;
    return [a, b];
  }
  function spansOf(list) {
    const out = [];
    for (const n of list) {
      const last = out.at(-1);
      if (last && n === last[1] + 1) last[1] = n; else out.push([n, n]);
    }
    if (out.length > LIMITS.spans) { const keep = out.slice(0, LIMITS.spans); keep[LIMITS.spans - 1][1] = out.at(-1)[1]; return keep; }
    return out;
  }
  function partRead(p, offset, limit, room) {
    const list = flavor === 'acp' ? [] : holdIndex().get(p.h) || [];
    const truth = flavor === 'acp' ? 'acp' : list.length && list.every((n) => n < o.captureFrom) ? 'reconstructed' : 'exact';
    const out = { h: p.h, kind: p.kind, enc: p.enc, bytes: p.blen, units: p.units, tokens: p.tokens, source: p.source,
      first: list[0] || 0, last: list.at(-1) || 0, uses: list.length, spans: spansOf(list), versionOf: p.versionOf, truth, blob: p.blob };
    if (p.enc !== 'b64') {
      const [a, b] = slice(p.text, offset, limit);
      const text = p.text.slice(a, b);
      if (jsonLen(text) + 1024 > room.left) out.cut = true;
      else { Object.assign(out, { text, offset: a, end: b }); room.left -= jsonLen(text); }
    }
    room.left -= 700;
    return out;
  }
  function partsRead(req) {
    const hashes = req?.hashes;
    if (!Array.isArray(hashes) || !hashes.length || hashes.length > LIMITS.hashes) throw new TraceError('bad_request', `hashes: 1 to ${LIMITS.hashes}`);
    const offset = req.offset ?? 0;
    const limit = Math.min(req.limit ?? LIMITS.partText, LIMITS.partRange);
    const room = { left: LIMITS.answer - 4096 };
    const out = { parts: [], missing: [] };
    for (const h of hashes) { const p = parts.get(h); if (p) out.parts.push(partRead(p, offset, limit, room)); else out.missing.push(h); }
    return out;
  }

  function bodyRead(req) {
    if (flavor === 'acp') throw new TraceError('unsupported', 'this trajectory has no request bodies: only its event log is known');
    const c = callOf(req?.n);
    const wire = req.wire || 'client';
    if (wire === 'upstream' && (flavor !== 'connector' || recon(c))) throw new TraceError('not_found', 'no upstream body: the connector sent this one on as it was');
    const bytes = utf8(bodyText(c, wire));
    let a = Math.min(Math.max(0, req.offset ?? 0), bytes.length);
    while (a > 0 && a < bytes.length && (bytes[a] & 0xc0) === 0x80) a--;
    let limit = Math.min(req.limit ?? LIMITS.bodyText, LIMITS.bodyRange);
    for (;;) {
      let b = Math.min(bytes.length, a + limit);
      while (b > a && b < bytes.length && (bytes[b] & 0xc0) === 0x80) b--;
      const ans = { n: c.n, wire, offset: a, end: b, total: bytes.length, sha256: bodySum(c, wire).sha, text: dec.decode(bytes.subarray(a, b)), truth: recon(c) ? 'reconstructed' : 'exact' };
      if (jsonLen(ans) <= LIMITS.answer || limit <= 4) return ans;
      limit = Math.floor(limit / 2);
    }
  }

  function stepsRead(req = {}) {
    const from = req.from ?? 1;
    const limit = Math.min(req.limit ?? 1000, LIMITS.steps);
    const kinds = req.kinds ? new Set(req.kinds) : null;
    const items = [];
    let i = from - 1;
    for (; i < steps.length && items.length < limit; i++) if (!kinds || kinds.has(steps[i].kind)) items.push(steps[i]);
    while (i < steps.length && kinds && !kinds.has(steps[i].kind)) i++;
    return { from, next: i < steps.length ? i + 1 : null, total: steps.length, items };
  }

  function searchRead(req) {
    const q = req?.q;
    if (typeof q !== 'string' || !q.length || q.length > LIMITS.query) throw new TraceError('bad_request', `q: 1 to ${LIMITS.query} units`);
    const from = req.from ?? 0;
    const limit = Math.min(req.limit ?? 50, LIMITS.hits);
    const kinds = req.kinds ? new Set(req.kinds) : null;
    const needle = q.toLowerCase();
    const hits = [];
    let total = 0;
    const idx = flavor === 'acp' ? null : holdIndex();
    for (const p of parts.values()) {
      if (p.enc === 'b64' || (kinds && !kinds.has(p.kind))) continue;
      const hay = p.text.toLowerCase();
      for (let at = hay.indexOf(needle); at >= 0; at = hay.indexOf(needle, at + needle.length)) {
        if (total >= from && hits.length < limit) {
          const [sa, sb] = slice(p.text, Math.max(0, at - 100), needle.length + 200);
          const list = idx?.get(p.h) || [];
          hits.push({ h: p.h, kind: p.kind, offset: at, end: at + q.length, snippet: p.text.slice(sa, sb).slice(0, LIMITS.snippet), snippetAt: sa,
            first: list[0] || 0, last: list.at(-1) || 0, uses: list.length });
        }
        total++;
      }
    }
    const next = from + hits.length < total ? from + hits.length : null;
    return { q, from, next, total, hits, cut: false };
  }

  const ana = analysesOf(W, { flavor, P: (h) => parts.get(h) });
  const fnd = findingsOf(W, { flavor, steps });
  const page = (list, req, max) => {
    const from = req?.from ?? 0;
    const limit = Math.min(req?.limit ?? max, max);
    const items = list.slice(from, from + limit);
    return { from, next: from + items.length < list.length ? from + items.length : null, items };
  };
  const summaryOf = (a) => strip(Object.fromEntries(Object.entries(a).filter(([k]) => !['overview', 'answer', 'rounds', 'rejected'].includes(k))));

  const sync = {
    head,
    calls: callsPage,
    call: callRead,
    parts: partsRead,
    body: bodyRead,
    steps: stepsRead,
    search: searchRead,
    findings: (req) => ({ rev: 1, ...page(fnd, req, LIMITS.findings) }),
    analyses: (req) => { const p = page(ana, req, LIMITS.analyses); return { ...p, items: p.items.map(summaryOf) }; },
    analyse: (req) => {
      if (flavor === 'acp') throw new TraceError('forbidden', 'nothing to analyse: no request of this trajectory is known');
      if (!['overview', 'why'].includes(req?.kind) || typeof req.target !== 'object') throw new TraceError('bad_request', 'kind overview | why, and a target');
      const a = { id: `a${ana.length + 1}`, kind: req.kind, status: 'queued', target: req.target, question: req.question || '', model: req.model || W.MAIN,
        by: 'ana', at: W.t, ms: 0, cost: null, run: '', error: '', overview: null, answer: null, rounds: 0, rejected: [] };
      ana.unshift(a);
      return { id: a.id, status: a.status };
    },
    analysis: (req) => {
      const a = ana.find((x) => x.id === req?.id);
      if (!a) throw new TraceError('not_found', `no analysis ${req?.id}`);
      return strip(a);
    },
  };
  const src = { caps: head().caps, planted: W.planted, options: o, sync, watch: () => () => {} };
  for (const [k, fn] of Object.entries(sync)) src[k] = async (req) => fn(req);
  return src;

  /** The connector's part for a tool's result: the whole tool message, as the model saw it. */
  function jsonPartOf(s) { return s.$msg ? s.$msg.head.find((e) => typeof e !== 'string')?.h ?? s.result : s.result; }

  function connectorSteps(W) {
    const drop = new Set(['hold', 'retry', 'memory', 'cap', 'deliver', 'switch', 'note']);
    const out = [];
    for (const s of W.steps) {
      if (drop.has(s.kind) || (s.kind === 'spawn' && s.ref.startsWith('run:'))) continue;
      const x = { ...s, seq: out.length + 1, run: SESSION, truth: s.kind === 'compaction' ? 'inferred' : 'acp' };
      if (s.kind === 'tool') Object.assign(x, { result: jsonPartOf(s), job: '', spawned: s.spawned?.startsWith('run:') ? null : s.spawned });
      if (s.kind === 'compaction') {
        Object.assign(x, { step: '', reason: 'inferred', budget: null, budgetFrom: '', window: null, windowFrom: null, overheadTokens: null, tight: false });
      }
      out.push(x);
    }
    return renumberApprovals(out);
  }
}

/** The event log only: the same story as xbind saw it over ACP — text parts, no calls, no compactions. */
function acpView(W) {
  const parts = new Map();
  const map = new Map();
  const textPart = (h) => {
    if (!h) return h;
    if (map.has(h)) return map.get(h);
    const p = W.parts.get(h);
    const nh = sha256Hex(p.text);
    if (!parts.has(nh)) parts.set(nh, { h: nh, kind: p.kind, enc: 'text', bytes: p.text, blen: utf8Len(p.text), text: p.text, units: p.text.length, tokens: p.tokens, source: { kind: 'unknown' }, versionOf: null, blob: null });
    map.set(h, nh);
    return nh;
  };
  const keep = new Set(['msg', 'steer', 'tool', 'approval', 'ask', 'cancel', 'plan', 'mode', 'notice', 'turnEnd']);
  const out = [];
  let used = 0;
  for (const s of W.steps) {
    if (s.kind === 'spawn' && s.ref.startsWith('session:')) { out.push({ ...s, run: HISTORY, truth: 'acp' }); continue; }
    if (!keep.has(s.kind)) continue;
    const x = { ...s, run: HISTORY, truth: 'acp' };
    if (s.part) x.part = textPart(s.part);
    if (s.kind === 'tool') Object.assign(x, { call: 0, result: textPart(s.result), job: '', spawned: s.spawned?.startsWith('run:') ? null : s.spawned });
    out.push(x);
    if (s.kind === 'turnEnd') {
      const last = W.calls.filter((c) => c.at <= s.at && c.run === 'r1').at(-1);
      if (last) { used = last.usage.in; out.push({ seq: 0, at: s.at, run: HISTORY, kind: 'usage', truth: 'acp', used, size: 400000 }); }
    }
  }
  return { parts, steps: renumberApprovals(out) };
}

/** After steps were dropped and renumbered, a tool's `approval` points at its approval step's new `seq`. */
function renumberApprovals(out) {
  out.forEach((s, i) => { s.seq = i + 1; });
  const now = new Map();
  for (const s of out) if (s.kind === 'approval') now.set(s.tool, s.seq);
  for (const s of out) if (s.kind === 'tool' && s.approval) s.approval = now.get(s.id) || 0;
  return out;
}
