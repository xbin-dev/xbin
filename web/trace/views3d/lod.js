/**
 * trace/views3d/lod.js — level of detail for the creative views (pure): which
 * calls' recipes to read when a lane has more calls than the budget, and in
 * what order (coarse to fine, so the picture fills in everywhere at once);
 * binning many items into fewer screen cells.
 */

export const FLAG = Object.freeze({ retry: 1, held: 2, attempts: 4, compacted: 8, reconstructed: 16, switched: 32, cut: 64 });

/**
 * The calls of a lane whose recipes the volume reads: all of them when they
 * fit the budget; else the ones that matter — the first and the last, each
 * side of a compaction, a model switch or a cache drop — then an even
 * stride to fill the budget.
 * @param {number[]} lane       rows of the index, in call order
 * @param {object} col          the index's columns (flags, cached, in), by row
 * @param {number} budget
 * @returns {number[]} rows, ascending
 */
export function pickSamples(lane, col, budget) {
  if (lane.length <= budget) return lane.slice();
  const keep = new Set([lane[0], lane[lane.length - 1]]);
  const want = [];
  for (let i = 1; i < lane.length; i++) {
    const r = lane[i], p = lane[i - 1];
    const f = col.flags[r] | 0;
    const drop = col.cached[p] > 2048 && col.cached[r] >= 0 && col.cached[r] < col.cached[p] * 0.5;
    const shrink = col.in[r] < col.in[p] * 0.8;
    if ((f & (FLAG.compacted | FLAG.switched)) || drop || shrink) want.push(p, r);
  }
  for (const r of want) { if (keep.size >= budget * 0.5) break; keep.add(r); }
  const room = budget - keep.size;
  if (room > 0) {
    const step = lane.length / room;
    for (let k = 0; k < room; k++) keep.add(lane[Math.min(lane.length - 1, Math.floor(k * step + step / 2))]);
  }
  return [...keep].sort((a, b) => a - b);
}

/**
 * An order to read samples in: the must-haves first, then every 2^k-th
 * sample from coarse to fine — after any prefix of it, the loaded samples
 * are spread over the whole lane.
 * @param {number[]} samples   ascending
 * @param {Set<number>} [first] read these before the rest
 */
export function coarseToFine(samples, first = new Set()) {
  const out = samples.filter((s) => first.has(s));
  const seen = new Set(out);
  let stride = 1;
  while (stride * 2 < samples.length) stride *= 2;
  for (; stride >= 1; stride = Math.floor(stride / 2)) {
    for (let i = 0; i < samples.length; i += stride) if (!seen.has(samples[i])) { seen.add(samples[i]); out.push(samples[i]); }
    if (stride === 1) break;
  }
  return out;
}

/**
 * Bin `n` items into at most `cells` cells: [start, end) item ranges, in
 * order, each one or more items.
 */
export function bins(n, cells) {
  const k = Math.max(1, Math.min(n, Math.floor(cells)));
  const out = [];
  for (let i = 0; i < k; i++) {
    const a = Math.floor(i * n / k), b = Math.floor((i + 1) * n / k);
    if (b > a) out.push([a, b]);
  }
  return out;
}

/** Round a step for axis ticks: 1, 2, 5 × 10^k at least `raw`. */
export function niceStep(raw) {
  const p = Math.pow(10, Math.floor(Math.log10(Math.max(raw, 1e-9))));
  for (const m of [1, 2, 5, 10]) if (m * p >= raw) return m * p;
  return 10 * p;
}

/** Tokens as people say them: 950, 12.4k, 1.2M. */
export function fmtTok(t) {
  t = Math.round(t);
  if (Math.abs(t) < 1000) return String(t);
  if (Math.abs(t) < 1e6) return `${(t / 1000).toFixed(t < 1e4 ? 1 : 0).replace(/\.0$/, '')}k`;
  return `${(t / 1e6).toFixed(1).replace(/\.0$/, '')}M`;
}
