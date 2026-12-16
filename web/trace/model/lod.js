/**
 * trace/model/lod.js — level of detail for the timeline
 * (/vendor/trace/model/lod.js, D355; kit revision 2). Pure.
 *
 *   const x = new XScale(calls, steps, {mode: 'calls' | 'time'})
 *   x.u0(n) x.u1(n)       a call's column in units (calls: one unit a call, a fold's gap
 *                          before the first call after a compaction; time: seconds, idle
 *                          gaps over `idle` ms drawn `idle` long, each a break)
 *   x.timeU(t)            ms after Head.t0 → units;  x.timeAt(u) back
 *   x.callAt(u)           the call whose column holds u (or the last before it)
 *   representatives(calls, x, view, width)   the calls to draw, one per pixel at most:
 *                          where calls are denser than pixels, each pixel's largest prompt
 *   clusterTools(toolSteps)   tool loops as one glyph: the same tool and arguments ≥3
 *                          times close together, or an A-B-A-B alternation
 *   callTicks(x, view, width) / timeTicks(…)   the axis
 *
 * The hierarchy the graph draws by zoom: turns (bands, the person's message
 * that began each) → calls (a column each, binned per pixel below one) →
 * parts (a column's recipe in its order, once a call is wide enough).
 */
import { lowerBound } from './index.js';

export const FOLD_UNITS = 3; // a compaction's fold, in calls' widths (call mode)
export const IDLE_MS = 60000; // a gap between calls longer than this is drawn this long (time mode)

export class XScale {
  constructor(calls, steps, { mode = 'calls', fold = FOLD_UNITS, idle = IDLE_MS } = {}) {
    this.mode = calls.count ? mode : 'time';
    this.calls = calls;
    this.fold = fold;
    this.idle = idle;
    this.breaks = []; // time mode: [{u, ms, t0, t1}] the idle gaps drawn short
    this.folds = []; // [{cmp, u0, u1}]
    const N = calls.count;
    this._u0 = new Float64Array(N + 1);
    this._u1 = new Float64Array(N + 1);
    const cmps = (steps?.compactions || []).slice().sort((a, b) => (a.after || Infinity) - (b.after || Infinity));
    if (this.mode === 'calls') {
      let k = 0, u = 0;
      for (let n = 1; n <= N; n++) {
        while (k < cmps.length && cmps[k].after > 0 && cmps[k].after <= n) { this.folds.push({ cmp: cmps[k], u0: u, u1: u + fold }); u += fold; k++; }
        this._u0[n] = u; this._u1[n] = u + 1; u += 1;
      }
      for (; k < cmps.length; k++) { this.folds.push({ cmp: cmps[k], u0: u, u1: u + fold }); u += fold; }
      this.total = Math.max(u, 1);
      this._T = null;
    } else {
      this._buildTime(calls, steps);
      for (let n = 1; n <= N; n++) {
        const at = calls.num('at', n), ms = Math.max(0, calls.num('ms', n));
        this._u0[n] = this.timeU(at);
        this._u1[n] = Math.max(this._u0[n] + 0.25, this.timeU(at + ms));
      }
      for (const c of cmps) {
        const a = c.before > 0 ? this._u1[c.before] : this.timeU(c.at - (calls.t0 || 0));
        const b = c.after > 0 ? this._u0[c.after] : a + 1;
        this.folds.push({ cmp: c, u0: a, u1: Math.max(a + 0.5, b) });
      }
    }
  }

  /** Time mode's map: knots (T ms after t0, U units) from the calls' busy intervals, idle gaps capped. */
  _buildTime(calls, steps) {
    const iv = [];
    if (calls.count) {
      for (let n = 1; n <= calls.count; n++) { const a = calls.num('at', n); if (a >= 0) iv.push([a, a + Math.max(0, calls.num('ms', n))]); }
    } else {
      const t0 = calls.t0 || 0;
      for (const s of steps?.list || []) {
        const a = s.at - t0;
        const ms = s.kind === 'tool' && s.ms > 0 ? s.ms : 0;
        iv.push([a, a + ms]);
      }
    }
    iv.sort((a, b) => a[0] - b[0]);
    const T = [], U = [];
    let u = 0, end = -Infinity;
    for (const [s, e] of iv) {
      if (!T.length) { T.push(s); U.push(0); end = s; }
      if (s > end) {
        const gap = s - end;
        if (gap > this.idle) {
          T.push(end); U.push(u);
          this.breaks.push({ u: u + this.idle / 2000, ms: gap, t0: end, t1: s });
          u += this.idle / 1000;
          T.push(s); U.push(u);
        } else { u += gap / 1000; T.push(s); U.push(u); }
        end = s;
      }
      if (e > end) { u += (e - end) / 1000; T.push(e); U.push(u); end = e; }
    }
    if (!T.length) { T.push(0); U.push(0); }
    this._T = Float64Array.from(T);
    this._U = Float64Array.from(U);
    this.total = Math.max(u, 1);
  }

  u0(n) { return this._u0[n] ?? 0; }
  u1(n) { return this._u1[n] ?? 0; }

  /** ms after Head.t0 → units. In call mode: the boundary after the last call that began by then. */
  timeU(t) {
    if (!this._T) { const n = this.calls.atTime(t); return n ? this._u1[n] : 0; }
    const T = this._T, U = this._U;
    if (t <= T[0]) return 0;
    if (t >= T[T.length - 1]) return U[U.length - 1];
    let i = lowerBound(T, t);
    if (T[i] === t) return U[i];
    i--;
    const span = T[i + 1] - T[i];
    return span > 0 ? U[i] + ((U[i + 1] - U[i]) * (t - T[i])) / span : U[i];
  }

  /** units → ms after Head.t0 (time mode; call mode: the call's start). */
  timeAt(u) {
    if (!this._T) { const n = this.callAt(u); return n ? this.calls.num('at', n) : 0; }
    const T = this._T, U = this._U;
    if (u <= 0) return T[0];
    if (u >= U[U.length - 1]) return T[T.length - 1];
    let i = lowerBound(U, u);
    if (U[i] === u) return T[i];
    i--;
    const span = U[i + 1] - U[i];
    return span > 0 ? T[i] + ((T[i + 1] - T[i]) * (u - U[i])) / span : T[i];
  }

  /** The call whose column holds u, else the last before u (1 when u is before every call); 0 no calls. */
  callAt(u) {
    const N = this.calls.count;
    if (!N) return 0;
    let lo = 1, hi = N + 1;
    while (lo < hi) { const m = (lo + hi) >> 1; if (this._u0[m] <= u) lo = m + 1; else hi = m; }
    return Math.max(1, lo - 1);
  }
}

/**
 * The calls to draw in a view of `width` px from unit `view.u0` at
 * `view.k` px a unit: every call when they are wider than a pixel, else one
 * per pixel column — the one with the largest prompt, so peaks survive.
 * @returns {Int32Array}
 */
export function representatives(calls, x, view, width) {
  const N = calls.count;
  if (!N) return new Int32Array(0);
  const first = x.callAt(view.u0);
  const last = Math.min(N, x.callAt(view.u0 + width / view.k) + 1);
  if (view.k >= 1 || last - first + 1 <= width) {
    const out = new Int32Array(last - first + 1);
    for (let i = 0; i < out.length; i++) out[i] = first + i;
    return out;
  }
  const inn = calls.column('in');
  const out = [];
  let px = -Infinity;
  for (let n = first; n <= last; n++) {
    const p = Math.floor((x.u0(n) - view.u0) * view.k);
    if (p !== px) { out.push(n); px = p; } else if (inn && inn[n - 1] > inn[out[out.length - 1] - 1]) out[out.length - 1] = n;
  }
  return Int32Array.from(out);
}

/**
 * Tool loops, for drawing one glyph instead of a row of boxes: `repeat`
 * (the same tool with the same arguments ≥3 times, each within `gap` calls
 * of the one before) and `alternate` (two such keys taking turns, ≥4
 * calls). A tool step is in at most one cluster.
 * @param {object[]} tools  ToolCall steps
 * @returns {{kind: string, name: string, from: number, to: number, tools: string[], count: number}[]}
 */
export function clusterTools(tools, { gap = 3, min = 3 } = {}) {
  const list = tools.filter((t) => t.call > 0).slice().sort((a, b) => a.call - b.call || a.seq - b.seq);
  const key = (t) => `${t.name}\u0000${t.argsHash}`;
  const used = new Set();
  const out = [];
  // repeats
  const byKey = new Map();
  for (const t of list) { const k = key(t); let l = byKey.get(k); if (!l) byKey.set(k, (l = [])); l.push(t); }
  for (const occ of byKey.values()) {
    let run = [occ[0]];
    const flush = () => {
      if (run.length >= min) {
        out.push({ kind: 'repeat', name: run[0].name, from: run[0].call, to: run[run.length - 1].call, tools: run.map((t) => t.id), count: run.length });
        for (const t of run) used.add(t.id);
      }
    };
    for (let i = 1; i < occ.length; i++) {
      if (occ[i].call - run[run.length - 1].call <= gap) run.push(occ[i]); else { flush(); run = [occ[i]]; }
    }
    flush();
  }
  // alternations over what is left, in order
  const rest = list.filter((t) => !used.has(t.id));
  for (let i = 0; i + 3 < rest.length;) {
    const a = key(rest[i]), b = key(rest[i + 1]);
    let j = i;
    if (a !== b) while (j < rest.length && key(rest[j]) === ((j - i) % 2 ? b : a) && (j === i || rest[j].call - rest[j - 1].call <= gap)) j++;
    if (j - i >= 4) {
      const run = rest.slice(i, j);
      out.push({ kind: 'alternate', name: `${rest[i].name} / ${rest[i + 1].name}`, from: run[0].call, to: run[run.length - 1].call, tools: run.map((t) => t.id), count: run.length });
      i = j;
    } else i++;
  }
  return out.sort((p, q) => p.from - q.from);
}

const NICE = [1, 2, 5];
/** Call-number ticks at least `minPx` apart: [{u, n}]. */
export function callTicks(x, view, width, minPx = 72) {
  const N = x.calls.count;
  if (!N) return [];
  const perCall = view.k; // units are calls, folds aside
  let step = 1;
  for (let e = 0; e < 8 && step * perCall < minPx; e++) for (const m of NICE) { step = m * 10 ** e; if (step * perCall >= minPx) break; }
  const first = x.callAt(view.u0), last = Math.min(N, x.callAt(view.u0 + width / view.k) + 1);
  const out = [];
  for (let n = Math.max(step, Math.ceil(first / step) * step); n <= last; n += step) out.push({ u: x.u0(n), n });
  if (first <= 1 && step > 1) out.unshift({ u: x.u0(1), n: 1 });
  return out;
}

const DUR = [1, 2, 5, 10, 15, 30, 60, 120, 300, 600, 900, 1800, 3600, 7200, 14400, 21600, 43200, 86400];
/** Time ticks (units are seconds of drawn time) at least `minPx` apart: [{u, t}] with t ms after t0. */
export function timeTicks(x, view, width, minPx = 84) {
  const s = DUR.find((d) => d * view.k >= minPx) || DUR[DUR.length - 1];
  const out = [];
  const u1 = view.u0 + width / view.k;
  for (let u = Math.max(0, Math.ceil(view.u0 / s) * s); u <= Math.min(u1, x.total); u += s) out.push({ u, t: x.timeAt(u) });
  return out;
}
