/**
 * trace/model/cache.js — the provider's prompt cache, call by call
 * (/vendor/trace/model/cache.js, D366; kit revision 4). Pure: no DOM.
 *
 * The terms, held by every surface of the kit (words.js CACHE_WORDS says
 * them to a person; docs/protocol/trace.md §The prompt cache):
 *
 *   cached          the provider's count of the prompt's tokens it read
 *                   from its cache (`usage.cached`): exact; null not known,
 *                   never zero.
 *   new input       in − cached: sent and billed in full. Exact where
 *                   cached is known.
 *   could have been the prompt's prefix that the call before it in the
 *   cached          same conversation (its run and purpose) already sent
 *                   unchanged: the two recipes compared entry by entry, the
 *                   tokens of the entries before the first that differs.
 *                   Estimated: a part's tokens are the source's estimate.
 *   cache break     the prefix changed at a part (the system prompt, the
 *                   tool list, a compaction, an edited message, the
 *                   model): everything after it is new input by necessity.
 *   cache miss      the prefix was unchanged but the provider read much
 *                   less than it could have (T.cacheSlack, T.missShare).
 *                   Its likely cause, worded as likely: the gap since the
 *                   call before when it is long (T.cacheTtlMs), a model or
 *                   upstream change, caching off for the conversation (it
 *                   read nothing on almost every call), else unknown.
 *
 * Two depths. The call index alone (`CacheLedger` rows: every call at once,
 * no read): the conversation's call before, the new input, an upper bound
 * of what could have been cached — the smaller of the two prompts — and a
 * guess: `ok` when the provider read about that much, `drop` when it read
 * much less (a break or a miss, not yet told apart). Two recipes
 * (`cacheVerdict`, `CacheLedger.read(n)`): the entry where the prefix
 * changed, the tokens before it, and the verdict. A debugger reads the
 * verdicts of the calls it shows, the one it inspects and, in the
 * background, the drops (at most T.cacheReads): never every recipe up
 * front.
 */
import { T } from '../detect/thresholds.js';
import { utf8Len } from './sha256.js';

/** Verdict kinds: what a call's cache reading comes to. */
export const CACHE_KINDS = Object.freeze(['ok', 'first', 'break', 'miss', 'drop', 'unknown', 'other']);
const K = Object.freeze(Object.fromEntries(CACHE_KINDS.map((k, i) => [k, i])));
/** The purposes whose calls are one conversation (judged); a titler's or a summariser's calls are drawn, not judged. */
export const CACHE_PURPOSES = Object.freeze(['turn', 'harness']);

/** The first recipe entry where two recipes differ: {at, a, b} (entries, or undefined past an end), null when equal. */
export function firstChange(ra, rb) {
  const n = Math.max(ra.length, rb.length);
  for (let i = 0; i < n; i++) {
    const a = ra[i], b = rb[i];
    if (!a || !b) return { at: i, a, b };
    if ('lit' in a || 'lit' in b) { if (a.lit !== b.lit) return { at: i, a, b }; continue; }
    if (a.h !== b.h || (a.s || 0) !== (b.s || 0) || a.len !== b.len) return { at: i, a, b };
  }
  return null;
}

/**
 * A recipe's tokens, cumulative, scaled to the provider's count as
 * attribution.js scales them (the literals' tokens in proportion to their
 * bytes): out[i] the tokens of the entries before entry i; out[length] the
 * whole prompt. Estimated.
 */
export function cumTokens(call) {
  const r = call?.request || {};
  const recipe = r.recipe || [];
  const total = call?.usage?.in ?? 0;
  let partTok = 0, litBytes = 0;
  for (const e of recipe) { if ('lit' in e) litBytes += utf8Len(e.lit); else partTok += e.tokens || 0; }
  const lit = r.litTokens || 0;
  const est = partTok + lit;
  const scale = total > 0 && est > 0 ? total / est : 1;
  const perByte = litBytes > 0 ? (lit * scale) / litBytes : 0;
  const out = new Float64Array(recipe.length + 1);
  for (let i = 0; i < recipe.length; i++) {
    const e = recipe[i];
    out[i + 1] = out[i] + ('lit' in e ? utf8Len(e.lit) * perByte : (e.tokens || 0) * scale);
  }
  return out;
}

/** The entry index at which `tokens` of a cumulative array are used up: the first entry that does not fit whole. */
export function entryAt(cum, tokens) {
  let lo = 0, hi = cum.length - 1;
  while (lo < hi) { const m = (lo + hi + 1) >> 1; if (cum[m] <= tokens + 0.5) lo = m; else hi = m - 1; }
  return lo;
}

const judged = (purpose) => CACHE_PURPOSES.includes(purpose);
/** Whether a shortfall is past the slack (and its share of what it is out of). */
const past = (short, of, share, t) => short >= t.cacheSlack && short >= share * of;

/**
 * The verdict on call `call` against `prev`, the call before it in its
 * conversation (both whole: `whole(n)`), from their recipes.
 * @param {object|null} prev
 * @param {object} call
 * @param {{gap?: number, off?: boolean, T?: object}} [o]  gap: ms since prev ended; off: its conversation read nothing on almost every call
 * @returns {CacheVerdict}
 */
export function cacheVerdict(prev, call, o = {}) {
  const t = o.T || T;
  const cached = call.usage?.cached ?? null;
  const inN = call.usage?.in ?? 0;
  const v = { n: call.n, prev: prev?.n || 0, kind: 'ok', cause: '', cached, fresh: cached === null ? null : Math.max(0, inN - cached), could: 0, missed: 0, lost: 0,
    at: -1, part: null, was: null, partKind: '', gap: o.gap ?? null, exact: true };
  if (!judged(call.purpose)) return { ...v, kind: 'other' };
  if (!prev) return { ...v, kind: 'first', fresh: v.fresh };
  const inP = prev.usage?.in ?? 0;
  const bound = Math.min(inP, inN);
  if (prev.model !== call.model) return { ...v, kind: 'break', cause: 'model', lost: bound, missed: 0 };
  const ch = firstChange(prev.request?.recipe || [], call.request?.recipe || []);
  const cum = cumTokens(call);
  const could = ch ? cum[ch.at] : inN;
  v.could = could;
  v.lost = Math.max(0, bound - could);
  if (ch) {
    v.at = ch.at;
    v.part = ch.b && !('lit' in ch.b) ? ch.b.h : null;
    v.was = ch.a && !('lit' in ch.a) ? ch.a.h : null;
    v.partKind = (ch.b && !('lit' in ch.b) ? ch.b.kind : '') || (ch.a && !('lit' in ch.a) ? ch.a.kind : '') || '';
  }
  // a break: the change is inside what the call before sent, and it cost more than the slack
  if (ch && ch.a !== undefined && past(v.lost, bound, t.breakShare, t)) {
    v.kind = 'break';
    v.cause = o.compacted ? 'compaction' : v.part || v.was ? 'part' : 'envelope';
  }
  if (cached === null) { if (v.kind !== 'break') v.kind = 'unknown'; return v; }
  v.missed = Math.max(0, could - cached);
  if (past(v.missed, could, t.missShare, t)) {
    if (v.kind !== 'break') { v.kind = 'miss'; v.cause = missCause(o, t, call, prev); }
  } else v.missed = v.kind === 'break' ? v.missed : 0;
  return v;
}

/** A miss's likely cause: the gap, an upstream change, caching off, else unknown. */
function missCause(o, t, call, prev) {
  if (o.gap !== undefined && o.gap !== null && o.gap > t.cacheTtlMs) return 'gap';
  if (o.upstream || (prev && call && ((prev.served || '') !== (call.served || '') || (prev.wire || '') !== (call.wire || '')))) return 'upstream';
  if (o.off) return 'off';
  return 'unknown';
}

/**
 * A trajectory's calls and their cache readings: the index's rows for every
 * call, the recipes' verdicts as they are read.
 */
export class CacheLedger {
  /**
   * @param {import('./index.js').CallIndex} calls
   * @param {{read?: (n: number) => Promise<object>, T?: object}} [o]  read: a whole call (`whole(n)`)
   */
  constructor(calls, o = {}) {
    this.calls = calls;
    this.readCall = o.read || null;
    this.t = o.T || T;
    this.n = 0;
    this.prev = new Int32Array(1);
    this.kind = new Uint8Array(1);
    this.bound = new Float64Array(1);
    this.gap = new Float64Array(1);
    this.verdicts = new Map(); // n → the recipes' verdict
    this._reading = new Map(); // n → its promise
    this._off = new Set(); // conversation keys that read nothing on almost every call
    this.sync();
  }

  /** Bring the rows up to the index (it grows as pages and a live trajectory's calls arrive). */
  sync() {
    const c = this.calls, count = c.count;
    if (count === this.n) return false;
    const prev = new Int32Array(count + 1), kind = new Uint8Array(count + 1), bound = new Float64Array(count + 1), gap = new Float64Array(count + 1);
    const last = new Map(), zero = new Map();
    const keyOf = (n) => `${c.ixOf('run', n)}\u0000${c.ixOf('purpose', n)}`;
    for (let n = 1; n <= count; n++) {
      if (!judged(c.str('purpose', n))) { kind[n] = K.other; continue; }
      const key = keyOf(n), p = last.get(key) || 0;
      last.set(key, n);
      prev[n] = p;
      const cached = c.num('cached', n), inN = c.num('in', n);
      if (!p) { kind[n] = cached < 0 ? K.unknown : K.first; continue; }
      gap[n] = c.num('at', n) - (c.num('at', p) + Math.max(0, c.num('ms', p)));
      const b = Math.min(Math.max(0, c.num('in', p)), Math.max(0, inN));
      bound[n] = b;
      if (c.ixOf('model', n) !== c.ixOf('model', p)) { kind[n] = K.break; continue; }
      if (cached < 0) { kind[n] = K.unknown; continue; }
      if (b >= this.t.cacheSlack) { const z = zero.get(key) || [0, 0]; z[0]++; if (cached === 0) z[1]++; zero.set(key, z); }
      // a drop right after a compaction is the compaction's break: the index names it, no read needed
      kind[n] = !past(b - cached, b, this.t.missShare, this.t) ? K.ok : c.flag(n, 'compacted') ? K.break : K.drop;
    }
    this._off = new Set([...zero].filter(([, [all, none]]) => all >= this.t.cacheOffCalls && none >= this.t.cacheOffShare * all).map(([k]) => k));
    this._keyOf = keyOf;
    Object.assign(this, { prev, kind, bound, gap, n: count });
    return true;
  }

  /** What the index says of call n: {n, prev, kind, cached (null not known), fresh, bound, gap, suspect}. */
  row(n) {
    if (n < 1 || n > this.n) return null;
    const c = this.calls, cached = c.num('cached', n), inN = Math.max(0, c.num('in', n));
    const kind = CACHE_KINDS[this.kind[n]];
    return { n, prev: this.prev[n], kind, cached: cached < 0 ? null : cached, fresh: cached < 0 ? null : Math.max(0, inN - cached), bound: this.bound[n],
      gap: this.prev[n] ? this.gap[n] : null, suspect: kind === 'drop' || kind === 'break' };
  }

  /** The verdict of call n: the recipes' when read, else the index's guess (`exact` false). */
  verdict(n) {
    const v = this.verdicts.get(n);
    if (v) return v;
    const r = this.row(n);
    if (!r) return null;
    const model = r.prev && this.calls.ixOf('model', n) !== this.calls.ixOf('model', r.prev);
    return { n, prev: r.prev, kind: r.kind, cause: model ? 'model' : r.kind === 'break' ? 'compaction' : '', cached: r.cached, fresh: r.fresh, could: r.bound, missed: 0, lost: model ? r.bound : 0, at: -1, part: null, was: null, partKind: '',
      gap: r.gap, exact: false };
  }

  /**
   * The calls worth a mark, in call order: the misses and the breaks at a
   * part or the envelope read so far, and the drops not yet read (their
   * guess). Kept until the index or the verdicts change.
   */
  notable() {
    const key = `${this.n}:${this.verdicts.size}`;
    if (this._notableKey === key) return this._notable;
    const out = [];
    for (let n = 1; n <= this.n; n++) {
      if (this.kind[n] !== K.drop && !this.verdicts.has(n)) continue;
      const v = this.verdict(n);
      if (v.kind === 'miss' || v.kind === 'drop' || (v.kind === 'break' && (v.cause === 'part' || v.cause === 'envelope'))) out.push(v);
    }
    this._notableKey = key;
    this._notable = out;
    return out;
  }

  /** Whether call n's verdict needs its recipes: a drop (a break by the model or a compaction the index names). */
  wants(n) {
    if (this.verdicts.has(n) || !this.readCall) return false;
    return this.kind[n] === K.drop;
  }

  /** Read call n's verdict from the two recipes (kept). Resolves to the verdict, or the guess when a read failed. */
  read(n) {
    if (this.verdicts.has(n)) return Promise.resolve(this.verdicts.get(n));
    if (!this.readCall || n < 1 || n > this.n) return Promise.resolve(this.verdict(n));
    let p = this._reading.get(n);
    if (p) return p;
    p = (async () => {
      const pn = this.prev[n];
      try {
        const [a, b] = await Promise.all([pn ? this.readCall(pn) : null, this.readCall(n)]);
        const c = this.calls;
        const v = cacheVerdict(a, b, { gap: pn ? this.gap[n] : null, compacted: c.flag(n, 'compacted'), off: this._off.has(this._keyOf(n)),
          upstream: !!pn && c.ixOf('wire', n) !== c.ixOf('wire', pn), T: this.t });
        this.verdicts.set(n, v);
        return v;
      } catch { return this.verdict(n); } finally { this._reading.delete(n); }
    })();
    this._reading.set(n, p);
    return p;
  }

  /** The calls whose verdicts the background reads: the drops (a break or a miss the index can't tell apart), in call order, at most T.cacheReads. */
  suspects(max = this.t.cacheReads) {
    const out = [];
    for (let n = 1; n <= this.n && out.length < max; n++) if (this.wants(n)) out.push(n);
    return out;
  }

  /**
   * Read the suspects' verdicts, `each` after each (a view repaints), two at a time; `stop()` to end it early.
   * @returns {{done: Promise<void>, stop: () => void}}
   */
  readSuspects(each, o = {}) {
    let stopped = false;
    const todo = this.suspects(o.max);
    let i = 0;
    const one = async () => { while (!stopped && i < todo.length) { const n = todo[i++]; await this.read(n); if (!stopped) each?.(n); if (o.yield) await o.yield(); } };
    const done = Promise.all([one(), one()]).then(() => {});
    return { done, stop: () => { stopped = true; } };
  }

  /**
   * The trajectory's cache in numbers: {calls, known, in, cached, fresh, missed, lost, misses, breaks, drops, unread}.
   * cached null when no call's is known. missed and lost count the verdicts read; drops not read are counted in `unread`.
   */
  totals() {
    const c = this.calls;
    const out = { calls: this.n, known: 0, in: 0, cached: null, fresh: 0, missed: 0, lost: 0, misses: 0, breaks: 0, drops: 0, unread: 0 };
    for (let n = 1; n <= this.n; n++) {
      const inN = Math.max(0, c.num('in', n)), k = c.num('cached', n);
      out.in += inN;
      if (k >= 0) { out.known++; out.cached = (out.cached || 0) + k; out.fresh += Math.max(0, inN - k); }
      const v = this.verdicts.get(n);
      const kind = v ? v.kind : CACHE_KINDS[this.kind[n]];
      if (kind === 'miss') { out.misses++; out.missed += v ? v.missed : 0; }
      if (kind === 'break' && v && v.cause !== 'compaction' && v.cause !== 'model') { out.breaks++; out.lost += v.lost; }
      if (kind === 'drop') { out.drops++; if (!v) out.unread++; }
    }
    return out;
  }
}

const LEDGERS = new WeakMap();
/**
 * The ledger of a debugger's store (one per store, kept in step with its
 * index): `dbg.calls`, read through `dbg.src.whole`.
 */
export function ledgerOf(dbg) {
  if (!dbg?.calls) return null;
  let l = LEDGERS.get(dbg);
  if (!l || l.calls !== dbg.calls) { l = new CacheLedger(dbg.calls, { read: dbg.src?.whole ? (n) => dbg.src.whole(n) : null }); LEDGERS.set(dbg, l); }
  else l.sync();
  return l;
}

/**
 * @typedef {object} CacheVerdict
 * @property {number} n
 * @property {number} prev  the call before it in its conversation; 0 none
 * @property {'ok'|'first'|'break'|'miss'|'drop'|'unknown'|'other'} kind
 * @property {''|'compaction'|'model'|'part'|'envelope'|'gap'|'upstream'|'off'|'unknown'} cause
 * @property {number|null} cached  the provider's count; null not known
 * @property {number|null} fresh  new input: in − cached
 * @property {number} could  tokens the call before sent unchanged (estimated; the index's bound when not exact)
 * @property {number} missed  could − cached, for a miss (estimated)
 * @property {number} lost  tokens the call before sent after the change, sent again in full: a break's cost (estimated)
 * @property {number} at  the recipe entry where the prefix changed; -1 none or not read
 * @property {string|null} part  the part there now
 * @property {string|null} was  the part there before
 * @property {string} partKind
 * @property {number|null} gap  ms since the call before ended
 * @property {boolean} exact  from the two recipes (else the index's guess)
 */
