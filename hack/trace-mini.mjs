// hack/trace-mini.mjs — small hand-built trajectories for the detectors'
// tests (hack/trace-detect*.test.mjs): a TraceSource over a few calls and
// steps written out by hand, every answer in the contract's shape (the
// tests validate them strict). Not a test file itself.
//
//   const src = mini({
//     parts: { log: { kind: 'msg.tool', text: '…' } },          // named parts: '@log' anywhere below is its hash
//     calls: [{ in: 9000, cached: 8000, recipe: [['@sys', 4000], ['@log', 5000]] }, …],
//     steps: [{ kind: 'tool', name: 'shell', args: { cmd: 'make' }, result: '@log', call: 1 }, …],
//   });
//
// source: 'engine' (default), 'connector' or 'acp' (no calls: `calls` is
// empty, `call` refuses). Unset fields take their zero values; a step's
// `at` defaults to its call's time (or its place), its `run` to 'r1'.
import { sha256Hex, utf8Len } from '../web/trace/model/sha256.js';
import { LIMITS, CALL_COLS, PROTOCOL } from '../web/trace/model/shapes.js';

const T0 = Date.UTC(2026, 0, 5, 9, 0, 0);
const DICT = new Set(CALL_COLS.filter((c) => c[1] === 'dict').map((c) => c[0]));
const DEF = CALL_COLS.filter((c) => c[2]).map((c) => c[0]);

function refuse(code, error) {
  const e = new Error(error);
  e.body = { error, code, docs: '/docs/protocol/trace.md' };
  return e;
}

export function mini(spec = {}) {
  const source = spec.source || 'engine';
  const acp = source === 'acp';
  const parts = new Map();
  const names = new Map();
  const reads = { parts: [], call: [], calls: 0, steps: 0 };
  const add = (name, p) => {
    const text = p.text ?? '';
    const h = sha256Hex(`${p.kind || 'unknown'}\u0000${text}`);
    names.set(name, h);
    parts.set(h, { h, kind: p.kind || 'unknown', enc: p.enc || (acp ? 'text' : 'str'), bytes: utf8Len(text), units: text.length,
      tokens: p.tokens ?? Math.max(1, Math.ceil(text.length / 4)), source: p.source || { kind: 'unknown' }, versionOf: null, text, blob: null });
  };
  for (const [name, p] of Object.entries(spec.parts || {})) add(name, p);
  const R = (v) => (typeof v === 'string' && v.startsWith('@') ? (names.get(v.slice(1)) ?? (() => { throw new Error(`mini: no part ${v}`); })()) : v);
  const deep = (v) => (Array.isArray(v) ? v.map(deep) : v && typeof v === 'object' ? Object.fromEntries(Object.entries(v).map(([k, x]) => [k, deep(x)])) : R(v));

  const calls = acp ? [] : (spec.calls || []).map((c, i) => {
    const n = i + 1;
    const recipe = [];
    let at = 0;
    const lit = (s) => { recipe.push({ lit: s, at }); at += utf8Len(s); };
    lit('{"messages":[');
    for (const [ref, tokens] of c.recipe || []) {
      const h = R(ref), p = parts.get(h);
      recipe.push({ h, kind: p.kind, at, len: p.bytes, tokens: tokens ?? p.tokens });
      at += p.bytes;
      lit(',');
    }
    lit(']}');
    return {
      n, run: c.run || 'r1', purpose: c.purpose || (source === 'connector' ? 'harness' : 'turn'), at: T0 + (c.at ?? n * 10000), ms: c.ms ?? 2000,
      model: c.model || 'gpt-5.1', wire: c.wire || 'chat', usage: { in: c.in ?? 1000, out: c.out ?? 100, cached: c.cached === undefined ? 0 : c.cached, reasoning: 0 },
      flags: c.flags || 0, attempts: c.attempts ?? 1, held: c.held || 0, retryOf: c.retryOf || 0, recipe, bodyLen: at, finish: c.finish || 'stop', status: c.status || 'ok',
    };
  });
  const callAt = (n) => calls[n - 1]?.at ?? T0 + n * 10000;

  const steps = (spec.steps || []).map((s0, i) => {
    const s = deep(s0);
    const base = { seq: i + 1, at: s.at ?? (s.call > 0 ? callAt(s.call) + 3000 : T0 + (i + 1) * 1000), run: s.run || 'r1', kind: s.kind, truth: s.truth || (acp ? 'acp' : 'exact') };
    if (s.kind === 'tool') {
      const args = JSON.stringify(s.args ?? {});
      return { ...base, id: s.id || `t${i + 1}`, call: acp ? 0 : s.call ?? 0, name: s.name || 'shell', argsHash: sha256Hex(args), argsPreview: args.slice(0, 240),
        result: s.result ?? null, status: s.status || 'completed', ms: s.ms ?? 100, job: '', approval: s.approval || 0, cut: !!s.cut, spawned: s.spawned ?? null };
    }
    if (s.kind === 'compaction') {
      return { ...base, id: s.id || `c${i + 1}`, step: s.step ?? '', reason: s.reason || 'budget', budget: s.budget ?? 40000, budgetFrom: s.budgetFrom ?? '',
        window: s.window ?? 400000, windowFrom: s.windowFrom === undefined ? 'listed' : s.windowFrom, promptTokens: s.promptTokens ?? null, overheadTokens: s.overheadTokens ?? null,
        tight: !!s.tight, savedTokens: s.savedTokens ?? null, summaryTokens: s.summaryTokens ?? null, masked: s.masked || [], folded: s.folded || [], stubs: s.stubs || [],
        summary: s.summary ?? null, summaryCall: s.summaryCall || 0, before: s.before || 0, after: s.after || 0 };
    }
    const ev = { ...base };
    for (const [k, v] of Object.entries(s)) if (!['kind', 'at', 'run', 'truth', 'seq'].includes(k)) ev[k] = v;
    return ev;
  });

  const runs = spec.runs || (source === 'engine' ? [{ id: 'r1', parent: '', depth: 0, class: 'coding', title: 'Mini', origin: '', status: 'done', outcome: '', link: null, spawnedBy: '', calls: calls.length, first: calls.length ? 1 : 0, last: calls.length }] : []);
  const head = () => ({
    v: PROTOCOL, id: spec.id || 'r1', kind: source === 'engine' ? 'run' : 'history', title: 'Mini', agent: { name: 'Mini', provider: source === 'engine' ? 'agtt' : 'codex', engine: source === 'engine' ? 'agtt' : '', class: '', model: 'gpt-5.1' },
    source, truth: acp ? 'unknown' : 'exact', status: spec.status || 'done', t0: T0, t1: T0 + 3600000, rev: spec.rev || 1,
    caps: { exact: !acp, body: false, search: false, findings: false, analyse: false, watch: false },
    totals: { calls: calls.length, attempts: calls.length, in: 0, out: 0, cached: acp ? null : 0, reasoning: 0, cost: null, ms: 0, tools: steps.filter((s) => s.kind === 'tool').length,
      compactions: steps.filter((s) => s.kind === 'compaction').length, steps: steps.length, parts: parts.size, partBytes: 0 },
    runs, sessions: spec.sessions || [], cut: false, models: [...new Set(calls.map((c) => c.model))],
    window: spec.window === undefined ? (acp ? null : { tokens: 400000, from: 'listed' }) : spec.window, notes: [],
    limits: { answer: LIMITS.answer, calls: spec.pageCalls || LIMITS.calls, recipe: LIMITS.recipe, hashes: LIMITS.hashes, partRange: LIMITS.partRange, bodyRange: LIMITS.bodyRange, steps: spec.pageSteps || LIMITS.steps, hits: LIMITS.hits, runs: LIMITS.runs },
  });
  const col = {
    run: (c) => c.run, purpose: (c) => c.purpose, at: (c) => c.at - T0, ms: (c) => c.ms, model: (c) => c.model, in: (c) => c.usage.in, out: (c) => c.usage.out,
    cached: (c) => (c.usage.cached === null ? -1 : c.usage.cached), reasoning: () => 0, cost: () => 0, status: (c) => c.status, tools: () => 0, flags: (c) => c.flags,
    ttft: () => -1, held: (c) => c.held, attempts: (c) => c.attempts, bytes: (c) => c.bodyLen, parts: (c) => c.recipe.filter((e) => e.h).length, retryOf: (c) => c.retryOf,
    served: () => '', wire: (c) => c.wire, finish: (c) => c.finish,
  };
  const sync = {
    head,
    calls(req = {}) {
      reads.calls++;
      const fields = req.fields || DEF;
      const from = req.from ?? 1;
      const limit = Math.min(req.limit ?? LIMITS.calls, head().limits.calls);
      const rows = calls.slice(from - 1, from - 1 + limit);
      const cols = {}, dict = {};
      for (const f of fields) {
        const get = col[f] || (() => 0);
        if (DICT.has(f)) { const d = []; cols[f] = rows.map((c) => { const v = get(c); let i = d.indexOf(v); if (i < 0) { i = d.length; d.push(v); } return i; }); dict[f] = d; } else cols[f] = rows.map(get);
      }
      const end = from - 1 + rows.length;
      return { from, count: rows.length, total: calls.length, next: end < calls.length ? end + 1 : null, fields, cols, dict };
    },
    call(req) {
      if (acp) throw refuse('unsupported', 'no calls');
      const c = calls[req.n - 1];
      if (!c) throw refuse('not_found', `no call ${req.n}`);
      reads.call.push(req.n);
      const from = req.from ?? 0;
      const page = spec.recipePage || LIMITS.recipe;
      const recipe = c.recipe.slice(from, from + page);
      return {
        n: c.n, run: c.run, purpose: c.purpose, at: c.at, ms: c.ms, ttftMs: null, model: c.model, served: '', via: 'connector', wire: c.wire, effort: '', params: {},
        usage: c.usage, cost: null, status: c.status, error: '', attempts: [], held: c.held, retryOf: c.retryOf, step: '',
        request: { truth: 'exact', wire: c.wire, path: '/llm/v1/chat/completions', bodySha256: '0'.repeat(64), bodyLen: c.bodyLen, parts: c.recipe.filter((e) => e.h).length, litTokens: 0,
          recipe, from, next: from + recipe.length < c.recipe.length ? from + recipe.length : null, total: c.recipe.length, drift: [] },
        upstream: null, response: { msg: '', finish: c.finish, responseId: '', part: null, reasoning: null, toolCalls: [] },
      };
    },
    parts(req) {
      const offset = req.offset ?? 0, limit = Math.min(req.limit ?? LIMITS.partText, LIMITS.partRange);
      const out = { parts: [], missing: [] };
      for (const h of req.hashes) {
        reads.parts.push(h);
        const p = parts.get(h);
        if (!p) { out.missing.push(h); continue; }
        let a = Math.min(offset, p.text.length);
        if (a > 0 && a < p.text.length && (p.text.charCodeAt(a) & 0xfc00) === 0xdc00) a--;
        let b = Math.min(p.text.length, a + limit);
        if (b < p.text.length && b > a && (p.text.charCodeAt(b) & 0xfc00) === 0xdc00) b--;
        out.parts.push({ h, kind: p.kind, enc: p.enc, bytes: p.bytes, units: p.units, tokens: p.tokens, source: p.source, first: 0, last: 0, uses: 0, spans: [], versionOf: null,
          truth: acp ? 'acp' : 'exact', text: p.text.slice(a, b), offset: a, end: b, blob: null });
      }
      return out;
    },
    body() { throw refuse('unsupported', 'no bodies'); },
    steps(req = {}) {
      reads.steps++;
      const from = req.from ?? 1;
      const limit = Math.min(req.limit ?? 1000, head().limits.steps);
      const items = steps.slice(from - 1, from - 1 + limit);
      const end = from - 1 + items.length;
      return { from, next: end < steps.length ? end + 1 : null, total: steps.length, items };
    },
    search() { throw refuse('unsupported', 'no search'); },
    findings() { throw refuse('unsupported', 'no findings'); },
    analyses: () => ({ from: 0, next: null, items: [] }),
    analyse() { throw refuse('forbidden', 'no'); },
    analysis() { throw refuse('not_found', 'no'); },
  };
  const src = { caps: head().caps, sync, reads, hash: (name) => names.get(name) };
  for (const [k, fn] of Object.entries(sync)) src[k] = async (req) => fn(req);
  return src;
}

export { T0 };
