/**
 * xb/chart-read.js — what a finger held on a chart reads, as pure functions
 * (the app's ChartModel.columns, Chart.swift, answers the same): the chart's
 * moments from left to right, each with every series' value there, and the
 * one nearest to a place. `series` as render-chart.js cleans it:
 * [{name, pts: [[x, y], …]}].
 */

// columns(series, xKind) → [{x, ys: [number | null, …]}], ys by series: a
// category keeps its first place, numbers and times are in order.
export function columns(series, xKind) {
  const by = new Map();
  series.forEach((s, i) => {
    for (const [x, y] of s.pts) {
      if (!by.has(x)) by.set(x, series.map(() => null));
      by.get(x)[i] = y;
    }
  });
  const out = [...by].map(([x, ys]) => ({ x, ys }));
  return xKind === 'category' ? out : out.sort((a, b) => a.x - b.x);
}

// nearest(places, at) → the index of the place nearest to `at` (-1 of none).
export function nearest(places, at) {
  let best = -1;
  places.forEach((p, i) => { if (Number.isFinite(p) && (best < 0 || Math.abs(p - at) < Math.abs(places[best] - at))) best = i; });
  return best;
}
