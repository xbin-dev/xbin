// tabs/chart-model.js — the console's sampled series as the buckets a
// <bx-chart> draws (D389): xbind's samples are points with a time (unix
// millis), every 2 s or every minute; a chart is a value a bucket from t0.
// Pure (node-tested by hack/admin-charts.test.mjs).

// gridOf(lists, stepSec): one grid of step-second buckets over every point
// of the lists (each a series of {t}), so the charts of a tab share their
// times — a tile that started later has nothing (null) before its first
// point. n 0 for no point.
export function gridOf(lists, stepSec) {
  let lo = Infinity, hi = -Infinity;
  for (const pts of lists) for (const p of pts || []) if (p?.t > 0) { if (p.t < lo) lo = p.t; if (p.t > hi) hi = p.t; }
  if (!(hi >= lo)) return { t0: 0, step: stepSec, n: 0 };
  return { t0: lo / 1000, step: stepSec, n: Math.round((hi - lo) / (stepSec * 1000)) + 1 };
}

// spanGrid(startMs, endMs, stepSec): the grid over a window (the active
// chart's range), from its start to its end
export const spanGrid = (startMs, endMs, stepSec) => ({
  t0: startMs / 1000, step: stepSec, n: Math.max(1, Math.round((endMs - startMs) / (stepSec * 1000)) + 1),
});

// bucketsOf(points, grid, value): n values, each point's value in the
// bucket its time rounds to; null where no point fell (not sampled: a gap,
// never a zero). Two points of one bucket (a sampler's jitter) take two
// neighbours: the later one this bucket, the earlier the one before when it
// is free, else the later the one after.
export function bucketsOf(pts, grid, value) {
  const out = new Array(grid.n).fill(null);
  for (const p of pts || []) {
    if (!(p?.t > 0)) continue;
    let i = Math.round((p.t / 1000 - grid.t0) / grid.step);
    if (i < 0 || i >= grid.n) continue;
    if (out[i] !== null) {
      if (i > 0 && out[i - 1] === null) out[i - 1] = out[i];
      else if (i + 1 < grid.n && out[i + 1] === null) i++;
    }
    out[i] = value(p);
  }
  return out;
}

// sumBuckets(arrays, n): the sum a bucket of what is there; null where
// none of them has a value
export function sumBuckets(arrays, n) {
  const out = new Array(n).fill(null);
  for (const a of arrays) for (let i = 0; i < n; i++) if (a[i] !== null && a[i] !== undefined) out[i] = (out[i] || 0) + a[i];
  return out;
}

// pointAt(points, t, stepSec): the point a cursor at t (the start of a
// bucket, unix seconds) stands on — the nearest to that bucket's middle,
// within a bucket of it; -1 for none
export function pointAt(pts, t, stepSec) {
  if (t === null || t === undefined || !pts?.length) return -1;
  const mid = (t + stepSec / 2) * 1000;
  let best = -1, far = Infinity;
  pts.forEach((p, i) => { const d = Math.abs(p.t - mid); if (d < far) { far = d; best = i; } });
  return far <= stepSec * 1000 ? best : -1;
}
