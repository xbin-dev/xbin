/**
 * trace/detect/traj.js — the trajectory as the detectors read it
 * (/vendor/trace/detect/traj.js, D354): a TraceSource paged into what a
 * detector needs and no more — the call index as columns, the timeline as
 * steps — with the rest read on demand: a part's metadata and text (ranged,
 * cached a few hundred at a time), a call whole (its recipe's pages
 * merged). 5,000 calls are a few hundred kilobytes of columns; no part is
 * held that a detector did not ask for, and those asked for are kept only
 * while they fit (4,096 parts' metadata, about 8 MB of text, 16 calls).
 *
 * This is the `model` a DetectorDef's `run(model, emit)` gets (kit.js):
 *
 *   model.head                      the Head
 *   model.calls                     the call index (CallCols) or null: the source has no calls
 *   model.steps                     every step, in seq order
 *   model.tools                     the tool calls (kind `tool`), in seq order
 *   await model.parts(hashes)       Map hash → Part (metadata, a unit of text)
 *   await model.text(hash)          a part's text (up to T.maxText units), null when it has none
 *   await model.call(n)             a Call with its whole recipe, null when the source serves none
 *   await model.tick()              let the page breathe in a long loop
 *
 * Pure: no DOM, no clock; it reads only through the source it is given.
 */
import { CALL_COLS, LIMITS } from '../model/shapes.js';
import { T } from './thresholds.js';

const DEF_COLS = CALL_COLS.filter((c) => c[2]).map((c) => c[0]);
const DICT = new Set(CALL_COLS.filter((c) => c[1] === 'dict').map((c) => c[0]));

/** A refusal's code, when a read was refused with a TraceError (its `body`). */
const codeOf = (e) => e?.body?.code || e?.code || '';

/** A small LRU: a Map kept in use order, bounded by a weight (each entry's `size`, 1 by default). */
class Lru {
  constructor(max, size = () => 1) { this.max = max; this.size = size; this.m = new Map(); this.w = 0; }
  get(k) { const v = this.m.get(k); if (v !== undefined) { this.m.delete(k); this.m.set(k, v); } return v; }
  set(k, v) {
    if (this.m.has(k)) { this.w -= this.size(this.m.get(k)); this.m.delete(k); }
    this.m.set(k, v);
    this.w += this.size(v);
    while (this.w > this.max && this.m.size > 1) { const [old, x] = this.m.entries().next().value; this.m.delete(old); this.w -= this.size(x); }
  }
}

/** The most text the model keeps read at once, in UTF-16 units (about 8 MB): a detector re-reads past it. */
const TEXT_KEPT = 4 * 1024 * 1024;

/**
 * The call index, as columns: `col.in[n - 1]` is call n's prompt tokens.
 * Dict columns hold their strings; a numeric column -1 where not known.
 * @typedef {object} CallCols
 * @property {number} count
 * @property {Object<string, Array<number|string>>} col
 * @property {function(number): number} start   call n's start, ms since the epoch
 */

export class TrajModel {
  /**
   * @param {object} source  a TraceSource (its reads may answer at once or as promises)
   * @param {object} head
   * @param {{tick?: function(): Promise<void>, progress?: function(object): void}} [opts]
   */
  constructor(source, head, opts = {}) {
    this.source = source;
    this.head = head;
    this.flavor = head.source;
    this.calls = null;
    this.steps = [];
    this.loaded = { calls: false, steps: false };
    this.refused = {};
    this.tickFn = opts.tick || (() => Promise.resolve());
    this.progress = opts.progress || (() => {});
    this.partCache = new Lru(4096);
    this.textCache = new Lru(TEXT_KEPT, (t) => 64 + (t ? t.length : 0));
    this.callCache = new Lru(16);
    this._tools = null;
    this._toolIdx = null;
    this._prev = null;
  }

  tick() { return this.tickFn(); }

  /** The bounds the source keeps (never larger than LIMITS). */
  limit(name) { return Math.min(this.head.limits?.[name] || LIMITS[name], LIMITS[name]); }

  /**
   * Read what `needs` asks for: the call index (with `cols` beside the
   * default columns) and the timeline.
   * @param {string[]} needs
   * @param {string[]} [cols]
   */
  async load(needs, cols = []) {
    const want = new Set(needs);
    if ((want.has('calls') || want.has('call')) && !this.loaded.calls) await this.loadCalls(cols);
    if (want.has('steps') && !this.loaded.steps) await this.loadSteps();
  }

  async loadCalls(extra) {
    this.loaded.calls = true;
    const total = this.head.totals?.calls || 0;
    if (!total) { this.refused.calls = 'this trajectory has no model calls: only its event log is known'; return; }
    const known = new Set(CALL_COLS.map((c) => c[0]));
    const fields = [...new Set([...DEF_COLS, ...extra.filter((f) => known.has(f))])];
    const col = Object.fromEntries(fields.map((f) => [f, []]));
    let from = 1;
    for (;;) {
      let page;
      try {
        page = await this.source.calls({ from, limit: this.limit('calls'), fields });
      } catch (e) {
        this.refused.calls = codeOf(e) === 'unsupported' ? 'this source serves no call index' : `the call index could not be read: ${e.message}`;
        return;
      }
      for (const f of page.fields) {
        const v = page.cols[f] || [];
        if (DICT.has(f)) { const d = page.dict[f] || []; for (const i of v) col[f].push(d[i] ?? ''); } else for (const x of v) col[f].push(x);
      }
      this.progress({ phase: 'calls', done: from - 1 + page.count, total: page.total });
      await this.tick();
      if (page.next == null || page.count === 0) break;
      from = page.next;
    }
    const t0 = this.head.t0;
    const at = col.at;
    this.calls = { count: at.length, col, start: (n) => t0 + (at[n - 1] ?? 0) };
  }

  async loadSteps() {
    this.loaded.steps = true;
    let from = 1;
    const out = [];
    for (;;) {
      const page = await this.source.steps({ from, limit: this.limit('steps') });
      for (const s of page.items) out.push(s);
      this.progress({ phase: 'steps', done: out.length, total: page.total });
      await this.tick();
      if (page.next == null || !page.items.length) break;
      from = page.next;
    }
    this.steps = out;
  }

  /**
   * Why this model cannot serve `needs` ('' when it can): a detector that
   * cannot know says nothing.
   * @param {string[]} needs
   */
  lacks(needs) {
    for (const n of needs) {
      if ((n === 'calls' || n === 'call') && !this.calls) return this.refused.calls || 'the call index was not read';
      if (n === 'body' && !this.head.caps?.body) return 'this source serves no request bodies';
      if (n === 'search' && !this.head.caps?.search) return 'this source serves no search';
    }
    return '';
  }

  // ---- the timeline ----------------------------------------------------------------------

  /** The tool calls, in seq order. */
  get tools() {
    if (!this._tools) this._tools = this.steps.filter((s) => s.kind === 'tool');
    return this._tools;
  }

  /** A tool call by its id (the newest of an id, as ACP may use one again). */
  tool(id) {
    if (!this._toolIdx) { this._toolIdx = new Map(); for (const t of this.tools) this._toolIdx.set(t.id, t); }
    return this._toolIdx.get(id) || null;
  }

  /** The steps of these kinds. */
  of(...kinds) { const k = new Set(kinds); return this.steps.filter((s) => k.has(s.kind)); }

  /** The root run's id: its first run's, else the trajectory's own. */
  get root() { return this.head.runs?.[0]?.id || this.head.id; }

  /** Whether a step's run is a sub-run of an engine trajectory. */
  isSub(run) { return !!run && (this.head.runs || []).some((r) => r.id === run && r.depth > 0); }

  /**
   * The call that began last at or before `ms` (ms since the epoch): where a
   * step falls among the calls; 0 before the first or without calls.
   */
  callAt(ms) {
    if (!this.calls) return 0;
    let lo = 1, hi = this.calls.count, best = 0;
    while (lo <= hi) {
      const mid = (lo + hi) >> 1;
      if (this.calls.start(mid) <= ms) { best = mid; lo = mid + 1; } else hi = mid - 1;
    }
    return best;
  }

  /**
   * The call before n in its lineage — the same run, purpose and model: the
   * conversation it continues (a titler's or a summariser's call is not
   * one); 0 none.
   */
  prev(n) {
    if (!this.calls) return 0;
    if (!this._prev) {
      const c = this.calls.col, last = new Map();
      this._prev = new Int32Array(this.calls.count + 1);
      for (let i = 1; i <= this.calls.count; i++) {
        const k = `${c.run[i - 1]}\u0000${c.purpose[i - 1]}\u0000${c.model[i - 1]}`;
        this._prev[i] = last.get(k) || 0;
        last.set(k, i);
      }
    }
    return this._prev[n] || 0;
  }

  // ---- read on demand --------------------------------------------------------------------

  /**
   * Parts by hash: their metadata and the first unit of their text (a
   * detector that wants text asks `text`). Missing parts are left out.
   * @param {string[]} hashes
   * @returns {Promise<Map<string, object>>}
   */
  async parts(hashes) {
    const out = new Map();
    const need = [];
    for (const h of new Set(hashes)) { const p = this.partCache.get(h); if (p) out.set(h, p); else if (h) need.push(h); }
    const per = this.limit('hashes');
    for (let i = 0; i < need.length; i += per) {
      const ans = await this.source.parts({ hashes: need.slice(i, i + per), offset: 0, limit: 1 });
      for (const p of ans.parts) { const meta = { ...p }; delete meta.text; delete meta.offset; delete meta.end; delete meta.cut; this.partCache.set(p.h, meta); out.set(p.h, meta); }
      if (need.length > per) await this.tick();
    }
    return out;
  }

  /**
   * The heads of many parts' texts — their first `units` UTF-16 units — read
   * a batch of hashes at a time (what a detector compares, without reading
   * whole parts one by one). A part without text maps to ''.
   * @param {string[]} hashes
   * @param {number} [units]
   * @returns {Promise<Map<string, string>>}
   */
  async heads(hashes, units = 4096) {
    const out = new Map();
    const need = [];
    for (const h of new Set(hashes)) {
      if (!h) continue;
      const t = this.textCache.get(h);
      if (typeof t === 'string') out.set(h, t.slice(0, units)); else if (t === null) out.set(h, ''); else need.push(h);
    }
    const per = Math.max(1, Math.min(this.limit('hashes'), Math.floor(LIMITS.answer / 2 / Math.max(1, units * 2))));
    for (let i = 0; i < need.length; i += per) {
      const batch = need.slice(i, i + per);
      const ans = await this.source.parts({ hashes: batch, offset: 0, limit: units });
      for (const p of ans.parts) {
        if (p.text !== undefined && (p.end ?? p.text.length) >= p.units) this.textCache.set(p.h, p.text); // the whole text: text() needs no read
        out.set(p.h, p.text ?? (p.cut ? ((await this.text(p.h)) || '').slice(0, units) : ''));
      }
      await this.tick();
    }
    return out;
  }

  /**
   * A part's text, from its start, up to T.maxText units, read range by
   * range; null when the part is missing or has no text (an image).
   * @param {string} h
   */
  async text(h) {
    const hit = this.textCache.get(h);
    if (hit !== undefined) return hit;
    let text = '', offset = 0, limit = this.limit('partRange');
    for (;;) {
      const ans = await this.source.parts({ hashes: [h], offset, limit });
      const p = ans.parts[0];
      if (!p || p.enc === 'b64') { this.textCache.set(h, null); return null; }
      if (p.cut || p.text === undefined) { if (limit <= 1024) break; limit = Math.floor(limit / 2); continue; }
      text += p.text;
      const end = p.end ?? offset + p.text.length;
      if (end >= p.units || end <= offset || text.length >= T.maxText) break;
      offset = end;
    }
    this.textCache.set(h, text);
    return text;
  }

  /**
   * A call, whole: its recipe's pages merged into `request.recipe`. Null
   * when the source serves no calls.
   * @param {number} n
   */
  async call(n) {
    const hit = this.callCache.get(n);
    if (hit !== undefined) return hit;
    let c = null;
    try {
      c = await this.source.call({ n });
      const recipe = [...c.request.recipe];
      let next = c.request.next;
      while (next != null) {
        const page = await this.source.call({ n, from: next });
        recipe.push(...page.request.recipe);
        next = page.request.next;
      }
      c = { ...c, request: { ...c.request, recipe, from: 0, next: null } };
    } catch (e) {
      if (!['unsupported', 'not_found'].includes(codeOf(e))) throw e;
      c = null;
    }
    this.callCache.set(n, c);
    return c;
  }
}
