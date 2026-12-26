// store.js — what the app keeps of this tile on the phone, for its native
// view and its card: the metrics a person keeps, and the last hour of them,
// so a graph is there before the first scrape. The tile has no backend; the
// rest of a series lives as long as the view is open.
import { native } from '/vendor/xb-native.js';
import { histKey } from './prom.js';

const HOUR = 3600e3, EVERY = 15000;   // an hour, a sample each 15 s

export const readKept = async () => { try { return (await native.store.get('kept')) || []; } catch { return []; } };
export const writeKept = (ids) => native.store.set('kept', ids).catch(() => {});

// readSamples(hist, sources): puts the kept hour in hist, before anything newer.
export async function readSamples(hist, sources) {
  let was;
  try { was = await native.store.get('samples'); } catch { return; }
  for (const [source, series] of Object.entries(was || {})) {
    const i = sources.indexOf(source);
    if (i < 0) continue;
    for (const [key, points] of Object.entries(series)) {
      const k = histKey(i, key), have = hist.get(k) || [], first = have[0]?.t ?? Infinity;
      hist.set(k, [...points.filter(([t]) => t > Date.now() - HOUR && t < first).map(([t, v]) => ({ t, v })), ...have]);
    }
  }
}
// writeSamples(hist, sources, metrics): the last hour of the kept metrics.
export function writeSamples(hist, sources, metrics) {
  const out = {};
  for (const m of metrics) {
    for (const s of m.series.slice(0, 8)) {
      for (const key of s.keys) {
        const points = [];
        for (const p of hist.get(histKey(m.src, key)) || []) {
          if (p.t > Date.now() - HOUR && Number.isFinite(p.v) && p.t - (points.at(-1)?.[0] ?? 0) >= EVERY - 500) points.push([p.t, p.v]);
        }
        (out[sources[m.src]] ||= {})[key] = points;
      }
    }
  }
  return native.store.set('samples', out).catch(() => {});
}
