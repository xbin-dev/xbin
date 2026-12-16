/**
 * trace/model/index.js — the trajectory index the views draw from
 * (/vendor/trace/model/index.js, D355; kit revision 2). Pure: no lit, no
 * DOM, no clock — a native view and node load it.
 *
 *   const calls = new CallIndex();  calls.add(page)        // CallsPage, any columns, any order of pages
 *   calls.count  calls.num('in', 12)  calls.str('model', 12)  calls.group('result', 12)  calls.row(12)
 *   const steps = new StepIndex();  steps.add(page)        // StepsPage
 *   steps.anchor(step, calls)       // where on the call axis a step happened
 *   steps.turns(calls, run)         // a run's turns: the calls between its turn ends
 *
 * The call index keeps the columnar `calls` answer as typed arrays (row n-1
 * is call n), its dict columns as indexes into one dict of the index's own
 * (pages are merged: a page's dict is mapped on), so 5,000 calls take a few
 * hundred KB and every view reads them without objects per call. A numeric
 * column holds -1 where the value is not known; a column the source did not
 * serve is absent (`has(name)`).
 */
import { CALL_COLS, CALL_FLAGS, PART_GROUP } from './shapes.js';

/** The groups of a call's context stack, bottom to top: the prompt's own order (tools and system first). */
export const GROUPS = Object.freeze(['tools', 'sys', 'instr', 'summary', 'stub', 'user', 'asst', 'result', 'media', 'other']);

/** CALL_FLAGS as bits by name: FLAG.compacted === 8. */
export const FLAG = Object.freeze(Object.fromEntries(Object.entries(CALL_FLAGS).map(([k, v]) => [k, v[0]])));

/** A part kind's group (PART_GROUP; `other` for a kind this kit does not know). */
export const groupOf = (kind) => PART_GROUP[kind] || 'other';

const KIND = new Map(CALL_COLS.map((c) => [c[0], c[1]]));

/** The columns the kit asks for: the default ones, the group tokens and what the inspector's header and the strips use. */
export const INDEX_FIELDS = Object.freeze([
  ...CALL_COLS.filter((c) => c[2]).map((c) => c[0]),
  'ttft', 'held', 'attempts', 'bytes', 'parts', 'retryOf', 'wire', 'finish',
  ...GROUPS.map((g) => `g.${g}`),
]);

export class CallIndex {
  constructor() {
    this.count = 0; // calls 1 … count are known
    this.total = 0; // calls in the trajectory, as the last page said
    this._cap = 0;
    this._num = new Map(); // column → Float64Array
    this._dict = new Map(); // column → {ix: Int32Array, words: string[], at: Map<string, number>}
    this._runCalls = null;
    this.maxIn = 0;
    this.rev = 0; // grows with every page added
    this.t0 = 0; // Head.t0: the `at` column counts from here (a step's `at` is ms since the epoch)
  }

  /** Whether the source served a column. */
  has(col) { return this._num.has(col) || this._dict.has(col); }

  /** Whether the group columns are known (the context stack can be drawn by group). */
  get hasGroups() { return this._num.has('g.sys'); }

  /** Add a CallsPage: its rows are calls from … from+count-1, replacing what was known of them. */
  add(page) {
    const from = page.from, cnt = page.count;
    if (!Number.isSafeInteger(from) || from < 1 || !Number.isSafeInteger(cnt) || cnt < 0) throw new Error('a CallsPage: from ≥ 1, count ≥ 0');
    const end = from - 1 + cnt;
    this._grow(end);
    for (const f of page.fields) {
      const vals = page.cols[f];
      if (!vals || vals.length !== cnt) throw new Error(`a CallsPage: column ${f} has ${vals?.length} values for ${cnt} rows`);
      if (KIND.get(f) === 'dict') {
        const d = this._dictOf(f);
        const words = page.dict?.[f] || [];
        const map = words.map((w) => {
          let i = d.at.get(w);
          if (i === undefined) { i = d.words.length; d.words.push(w); d.at.set(w, i); }
          return i;
        });
        for (let i = 0; i < cnt; i++) d.ix[from - 1 + i] = vals[i] >= 0 && vals[i] < map.length ? map[vals[i]] : -1;
      } else {
        const a = this._numOf(f);
        for (let i = 0; i < cnt; i++) a[from - 1 + i] = typeof vals[i] === 'number' ? vals[i] : -1;
      }
    }
    if (end > this.count) this.count = end;
    if (Number.isSafeInteger(page.total)) this.total = Math.max(page.total, this.count);
    const inn = this._num.get('in');
    if (inn) { let m = 0; for (let i = 0; i < this.count; i++) if (inn[i] > m) m = inn[i]; this.maxIn = m; }
    this._runCalls = null;
    this.rev++;
    return this;
  }

  _grow(n) {
    if (n <= this._cap) return;
    let cap = Math.max(64, this._cap);
    while (cap < n) cap *= 2;
    for (const [k, a] of this._num) { const b = new Float64Array(cap).fill(-1); b.set(a); this._num.set(k, b); }
    for (const d of this._dict.values()) { const b = new Int32Array(cap).fill(-1); b.set(d.ix); d.ix = b; }
    this._cap = cap;
  }
  _numOf(f) { let a = this._num.get(f); if (!a) { a = new Float64Array(this._cap).fill(-1); this._num.set(f, a); } return a; }
  _dictOf(f) { let d = this._dict.get(f); if (!d) { d = { ix: new Int32Array(this._cap).fill(-1), words: [], at: new Map() }; this._dict.set(f, d); } return d; }

  /** A numeric column's value for call n; -1 when not known or not served. */
  num(col, n) { const a = this._num.get(col); return a && n >= 1 && n <= this.count ? a[n - 1] : -1; }
  /** A dict column's value for call n; '' when not known or not served. */
  str(col, n) { const d = this._dict.get(col); if (!d || n < 1 || n > this.count) return ''; const i = d.ix[n - 1]; return i >= 0 ? d.words[i] : ''; }
  /** A dict column's index for call n (-1 none) and its words: for drawing by category without strings. */
  ixOf(col, n) { const d = this._dict.get(col); return d && n >= 1 && n <= this.count ? d.ix[n - 1] : -1; }
  words(col) { return this._dict.get(col)?.words || []; }
  /** A numeric column as an array (row n-1 is call n), or null: for a strip that walks thousands of calls. */
  column(col) { return this._num.get(col) || null; }
  /** Tokens of a group in call n's request; -1 when the source did not serve the group columns. */
  group(g, n) { return this.num(`g.${g}`, n); }
  /** Whether call n has a flag (FLAG name or bit). */
  flag(n, f) { const v = this.num('flags', n); return v > 0 && (v & (typeof f === 'number' ? f : FLAG[f])) !== 0; }

  /** Every column of call n as an object (the tooltip's and a detector's view of one row). */
  row(n) {
    if (n < 1 || n > this.count) return null;
    const out = { n };
    for (const [k] of this._num) out[k] = this.num(k, n);
    for (const [k] of this._dict) out[k] = this.str(k, n);
    return out;
  }

  /** The calls of each run, in order: Map run → Int32Array of call numbers. */
  runCalls() {
    if (this._runCalls) return this._runCalls;
    const byRun = new Map();
    for (let n = 1; n <= this.count; n++) {
      const r = this.str('run', n);
      let l = byRun.get(r);
      if (!l) byRun.set(r, (l = []));
      l.push(n);
    }
    this._runCalls = new Map([...byRun].map(([k, v]) => [k, Int32Array.from(v)]));
    return this._runCalls;
  }

  /** The call before n in n's own run (0: none); `dir` 1 the one after. */
  stepInRun(n, dir = -1) {
    const list = this.runCalls().get(this.str('run', n));
    if (!list) return 0;
    const i = lowerBound(list, n);
    const j = i + (dir < 0 ? -1 : 1);
    return j >= 0 && j < list.length ? list[j] : 0;
  }

  /**
   * The call to compare n with: the one before it in its run made for the
   * same purpose (a turn's call before, not the summariser's in between),
   * within 64 calls; else the call before in its run; 0 none.
   */
  before(n) {
    const p = this.str('purpose', n);
    let m = n;
    for (let i = 0; i < 64; i++) { m = this.stepInRun(m, -1); if (!m) break; if (this.str('purpose', m) === p) return m; }
    return this.stepInRun(n, -1);
  }

  /** The last call that began at or before t (ms after Head.t0) — of `run` when given; 0 none. */
  atTime(t, run) {
    const at = this._num.get('at');
    if (!at) return 0;
    if (run !== undefined) {
      const list = this.runCalls().get(run);
      if (!list) return 0;
      let lo = 0, hi = list.length;
      while (lo < hi) { const m = (lo + hi) >> 1; if (at[list[m] - 1] <= t) lo = m + 1; else hi = m; }
      return lo ? list[lo - 1] : 0;
    }
    // calls are numbered in the order they began: `at` is sorted
    let lo = 0, hi = this.count;
    while (lo < hi) { const m = (lo + hi) >> 1; if (at[m] <= t) lo = m + 1; else hi = m; }
    return lo;
  }

  /** Prompt tokens read from the cache over prompt tokens, 0…1; -1 not known. */
  cacheShare(n) { const i = this.num('in', n), c = this.num('cached', n); return i > 0 && c >= 0 ? c / i : -1; }
}

/** The first index i of a sorted array with a[i] ≥ v. */
export function lowerBound(a, v) {
  let lo = 0, hi = a.length;
  while (lo < hi) { const m = (lo + hi) >> 1; if (a[m] < v) lo = m + 1; else hi = m; }
  return lo;
}

/** Event kinds that are about a model call they name (`call`). */
const ON_CALL = new Set(['error', 'retry', 'hold', 'switch', 'cap']);

export class StepIndex {
  constructor() {
    this.list = []; // in seq order
    this.total = 0;
    this.bySeq = new Map();
    this.byKind = new Map();
    this.tools = new Map(); // tool call id → its step
    this.toolsByCall = new Map(); // call n → its tool steps
    this.msgs = new Map(); // msg id → its msg (or steer) event
    this.compactions = []; // in seq order
    this.rev = 0;
  }

  /** Add a StepsPage's items (a step already known is replaced). */
  add(page) {
    const items = Array.isArray(page) ? page : page.items || [];
    let sorted = true;
    for (const s of items) {
      if (!s || !Number.isSafeInteger(s.seq)) continue;
      const old = this.bySeq.get(s.seq);
      this.bySeq.set(s.seq, s);
      if (old) { const i = this.list.indexOf(old); if (i >= 0) this.list[i] = s; } else {
        if (this.list.length && this.list[this.list.length - 1].seq > s.seq) sorted = false;
        this.list.push(s);
      }
    }
    if (!sorted) this.list.sort((a, b) => a.seq - b.seq);
    if (!Array.isArray(page) && Number.isSafeInteger(page.total)) this.total = Math.max(page.total, this.list.length);
    this._reindex();
    this.rev++;
    return this;
  }

  _reindex() {
    this.byKind = new Map();
    this.tools = new Map();
    this.toolsByCall = new Map();
    this.msgs = new Map();
    this.compactions = [];
    for (const s of this.list) {
      let l = this.byKind.get(s.kind);
      if (!l) this.byKind.set(s.kind, (l = []));
      l.push(s);
      if (s.kind === 'tool') {
        this.tools.set(s.id, s);
        if (s.call > 0) { let t = this.toolsByCall.get(s.call); if (!t) this.toolsByCall.set(s.call, (t = [])); t.push(s); }
      } else if (s.kind === 'compaction') this.compactions.push(s);
      else if ((s.kind === 'msg' || s.kind === 'steer') && s.msg) this.msgs.set(s.msg, s);
    }
  }

  of(kind) { return this.byKind.get(kind) || []; }

  /**
   * Where a step happened on the call axis: {n, side} — `on` call n (a tool
   * call its answer asked for, an error of the call), or `after` call n
   * (between n and the next: an approval, a message, a compaction's fold; n 0
   * before the first call). A step of a trajectory with no calls has n 0
   * and is placed by time alone.
   */
  anchor(s, calls) {
    if (s.kind === 'tool' && s.call > 0) return { n: s.call, side: 'on' };
    if (s.kind === 'compaction') {
      if (s.after > 0) return { n: s.after - 1, side: 'after', fold: true };
      if (s.before > 0) return { n: s.before, side: 'after', fold: true };
    }
    if (ON_CALL.has(s.kind) && s.call > 0) return { n: s.call, side: 'on' };
    if ((s.kind === 'approval' || s.kind === 'ask') && s.tool) {
      const t = this.tools.get(s.tool);
      if (t && t.call > 0) return { n: t.call, side: 'after' };
    }
    if (!calls || !calls.count) return { n: 0, side: 'after' };
    const at = s.at - (calls.t0 || 0);
    const n = s.run && calls.runCalls().has(s.run) ? calls.atTime(at, s.run) || calls.atTime(at) : calls.atTime(at);
    return { n, side: 'after' };
  }

  /**
   * A run's turns: [{from, to, end, user}] — calls `from`…`to` (inclusive),
   * the turnEnd step that closed it (null: open), the person's message that
   * began it (null: none seen). Calls of other runs inside a turn's range
   * stay in it (a sub-run works inside its parent's turn).
   */
  turns(calls, run) {
    const ends = this.of('turnEnd').filter((s) => !run || s.run === run || !s.run);
    const users = this.of('msg').filter((s) => s.role === 'user' && (!run || s.run === run));
    const out = [];
    let from = 1;
    const last = calls?.count || 0;
    for (const e of ends) {
      const a = this.anchor(e, calls);
      const to = Math.max(from - 1, a.n);
      if (to >= from) out.push({ from, to, end: e, user: null });
      from = to + 1;
    }
    if (from <= last) out.push({ from, to: last, end: null, user: null });
    for (const u of users) {
      const a = this.anchor(u, calls);
      const n = a.n + 1;
      const t = out.find((x) => x.from <= n && n <= x.to) || out.find((x) => x.from > a.n);
      if (t && !t.user) t.user = u;
    }
    return out;
  }
}
