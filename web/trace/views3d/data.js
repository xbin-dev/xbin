/**
 * trace/views3d/data.js — what the creative views read from a TraceSource
 * (docs/protocol/trace.md), read once per source and shared by them: the
 * call index (columnar, every page), the timeline (every page), and call
 * recipes — loaded progressively, coarse to fine, a few at a time, since a
 * real source answers each over HTTP or ACP. Nothing here draws.
 */
import { PART_GROUP, CALL_COLS } from '../model/shapes.js';
import { GROUP_INDEX } from '../gl/colors.js';

const GROUP_COLS = CALL_COLS.filter((c) => c[0].startsWith('g.')).map((c) => c[0]);
export const INDEX_FIELDS = Object.freeze(['run', 'purpose', 'at', 'ms', 'model', 'in', 'out', 'cached', 'status', 'tools', 'flags', 'retryOf', ...GROUP_COLS]);
const DICT = new Set(CALL_COLS.filter((c) => c[1] === 'dict').map((c) => c[0]));

const shared = new WeakMap();
const cacheOf = (src) => { let c = shared.get(src); if (!c) shared.set(src, (c = { recipes: new Map() })); return c; };

/**
 * The whole call index: {total, n: Int32Array (call numbers), col: {name:
 * Float64Array}, dict: {name: string[]}} — a dict column's values index its
 * dict (merged across pages).
 */
export function loadIndex(src) {
  const c = cacheOf(src);
  if (c.index) return c.index;
  c.index = (async () => {
    const parts = [];
    let from = 1, total = 0;
    for (;;) {
      let page;
      try { page = await src.calls({ from, fields: INDEX_FIELDS }); } catch (e) {
        if (e?.body?.code === 'unsupported') break; // the event log only: no calls
        throw e;
      }
      total = page.total;
      if (!page.count) break;
      parts.push(page);
      if (page.next == null) break;
      from = page.next;
    }
    const count = parts.reduce((s, p) => s + p.count, 0);
    const n = new Int32Array(count), col = {}, dict = {};
    for (const f of INDEX_FIELDS) { col[f] = new Float64Array(count); if (DICT.has(f)) dict[f] = []; }
    let at = 0;
    for (const p of parts) {
      for (let i = 0; i < p.count; i++) n[at + i] = p.from + i;
      for (const f of INDEX_FIELDS) {
        const v = p.cols[f];
        if (!v) { col[f].fill(-1, at, at + p.count); continue; }
        if (DICT.has(f)) {
          const map = (p.dict[f] || []).map((s) => { let k = dict[f].indexOf(s); if (k < 0) { k = dict[f].length; dict[f].push(s); } return k; });
          for (let i = 0; i < p.count; i++) col[f][at + i] = map[v[i]] ?? -1;
        } else for (let i = 0; i < p.count; i++) col[f][at + i] = v[i];
      }
      at += p.count;
    }
    return { total: total || count, count, n, col, dict };
  })();
  return c.index;
}

/** Forget what was read of a source but its recipes (a request never changes once sent): its head moved. */
export function invalidate(src) {
  const c = shared.get(src);
  if (c) { delete c.index; delete c.steps; delete c.analyses; }
}

/** Every step of the timeline, in seq order. */
export function loadSteps(src, limit = 2000) {
  const c = cacheOf(src);
  if (c.steps) return c.steps;
  c.steps = (async () => {
    const out = [];
    let from = 1;
    for (;;) {
      const page = await src.steps({ from, limit });
      out.push(...page.items);
      if (page.next == null || !page.items.length) break;
      from = page.next;
    }
    return out;
  })();
  return c.steps;
}

/** The analyses, whole (newest first); [] when the source has none. */
export function loadAnalyses(src) {
  const c = cacheOf(src);
  if (c.analyses) return c.analyses;
  c.analyses = (async () => {
    const out = [];
    let from = 0;
    try {
      for (;;) {
        const page = await src.analyses({ from });
        for (const s of page.items) if (s.status === 'done') out.push(await src.analysis({ id: s.id }));
        if (page.next == null) break;
        from = page.next;
      }
    } catch (e) { if (!['unsupported', 'forbidden', 'not_found'].includes(e?.body?.code)) throw e; }
    return out;
  })();
  return c.analyses;
}

/**
 * A call's recipe as the views use it: its part entries in order, each with
 * its group and its place in the prompt in tokens (part tokens as served;
 * the literals' `litTokens` shared out by their length).
 * @returns {{n:number, h:string[], kind:string[], g:Uint8Array, tok:Float32Array, off:Float32Array, total:number, truth:string}}
 */
export function recipeOf(call, entries) {
  const req = call.request;
  let litLen = 0;
  for (const e of entries) if ('lit' in e) litLen += e.lit.length;
  const parts = entries.filter((e) => !('lit' in e));
  const h = new Array(parts.length), kind = new Array(parts.length);
  const g = new Uint8Array(parts.length), tok = new Float32Array(parts.length), off = new Float32Array(parts.length);
  let at = 0, k = 0;
  const litTok = req.litTokens || 0;
  for (const e of entries) {
    if ('lit' in e) { at += litLen ? litTok * e.lit.length / litLen : 0; continue; }
    h[k] = e.h; kind[k] = e.kind;
    g[k] = GROUP_INDEX[PART_GROUP[e.kind] || 'other'] ?? GROUP_INDEX.other;
    tok[k] = e.tokens; off[k] = at;
    at += e.tokens;
    k++;
  }
  return { n: call.n, h, kind, g, tok, off, total: at, truth: req.truth };
}

/**
 * The recipe loader of a source: get(n) → Promise of recipeOf(); at most
 * `concurrency` reads at once; a recipe past one page is read to its end.
 */
export function recipes(src, concurrency = 6) {
  const c = cacheOf(src);
  let active = 0;
  const queue = [];
  // each read starts on a task of its own: a source that answers at once (synth, a cache) must not keep the page from drawing
  const later = (f) => setTimeout(f, 0);
  const pump = () => {
    while (active < concurrency && queue.length) {
      const job = queue.shift();
      active++;
      later(() => job().finally(() => { active--; pump(); }));
    }
  };
  async function read(n) {
    const first = await src.call({ n });
    const entries = [...first.request.recipe];
    let next = first.request.next;
    while (next != null) {
      const more = await src.call({ n, from: next });
      entries.push(...more.request.recipe);
      next = more.request.next;
    }
    return recipeOf(first, entries);
  }
  return {
    get(n) {
      let p = c.recipes.get(n);
      if (!p) {
        p = new Promise((resolve, reject) => { queue.push(() => read(n).then(resolve, reject)); pump(); });
        c.recipes.set(n, p);
        p.catch(() => c.recipes.delete(n));
      }
      return p;
    },
    /** Drop what is queued and not yet asked (a view closed). */
    cancel() { queue.length = 0; },
  };
}

/** A ref's kind and id: 'call:12' → ['call', '12']. */
export function parseRef(ref) {
  const i = typeof ref === 'string' ? ref.indexOf(':') : -1;
  return i < 0 ? [null, null] : [ref.slice(0, i), ref.slice(i + 1)];
}

/**
 * The lanes of an index: per run, its calls that carry the run's own
 * context (purpose `turn`, or `harness` through the connector), in order;
 * a run whose calls are all of other purposes keeps them all.
 * @returns {Map<string, number[]>} run id → indexes into the index's rows
 */
export function lanesOf(index) {
  const runs = index.dict.run || [], purposes = index.dict.purpose || [];
  const own = new Set(['turn', 'harness'].map((p) => purposes.indexOf(p)).filter((i) => i >= 0));
  const all = new Map(), mine = new Map();
  for (let i = 0; i < index.count; i++) {
    const r = runs[index.col.run[i]] ?? '';
    if (!all.has(r)) { all.set(r, []); mine.set(r, []); }
    all.get(r).push(i);
    if (own.has(index.col.purpose[i])) mine.get(r).push(i);
  }
  const out = new Map();
  for (const [r, rows] of all) out.set(r, mine.get(r).length ? mine.get(r) : rows);
  return out;
}
