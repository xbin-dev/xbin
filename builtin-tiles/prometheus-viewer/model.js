// model.js — what the Prometheus viewer's native view and card make of a
// scrape (prom.js), as pure functions: metrics named and measured as a
// person reads them, a histogram as its average, a counter as its rate,
// graphs of any range thinned to what a screen can show. No DOM, no calls.
// hack/tile-views.test.mjs pins them.
import { histKey, fmtN } from './prom.js';

export const RANGES = [{ value: 300, label: '5 min' }, { value: 900, label: '15 min' }, { value: 3600, label: '1 h' }];
export const KEEP = 1200;            // samples of a series: an hour at one every 3 s
const POINTS = 90;                   // of a line on a phone: more can't be told apart

// ── figures ─────────────────────────────────────────────────────────────────
const round = (v) => (v >= 100 ? String(Math.round(v)) : v >= 10 ? v.toFixed(1).replace(/\.0$/, '') : v.toFixed(2).replace(/\.?0+$/, ''));
function big(v) {                    // 48210 → "48.2K"
  const a = Math.abs(v), s = v < 0 ? '-' : '';
  for (const [at, u] of [[1e12, 'T'], [1e9, 'G'], [1e6, 'M'], [1e4, 'K']]) if (a >= at) return `${s}${round(u === 'K' ? a / 1e3 : a / at)}${u}`;
  return a >= 1 || a === 0 ? s + round(a) : fmtN(v);
}
export function figure(v, unit = '') {
  if (!Number.isFinite(v)) return Number.isNaN(v) ? 'No value' : v > 0 ? '∞' : '-∞';
  const a = Math.abs(v), s = v < 0 ? '-' : '';
  if (unit === 'bytes') {
    let x = a, i = 0;
    while (x >= 1024 && i < 5) { x /= 1024; i++; }
    return `${s}${round(x)} ${['B', 'KB', 'MB', 'GB', 'TB', 'PB'][i]}`;
  }
  if (unit === 'seconds') {
    if (a === 0) return '0 s';
    if (a < 1e-3) return `${s}${round(a * 1e6)} µs`;
    if (a < 1) return `${s}${round(a * 1e3)} ms`;
    if (a < 120) return `${s}${round(a)} s`;
    if (a < 7200) return `${s}${round(a / 60)} min`;
    return a < 172800 ? `${s}${round(a / 3600)} h` : `${s}${round(a / 86400)} days`;
  }
  if (unit === 'ratio') return `${s}${round(a * 100)}%`;
  if (unit === 'usd') return `${s}$${a.toFixed(2)}`;
  return big(v);
}
// A rate is told for the time in which something happens: 2.2/s, 20/min,
// 3/h: per(v) → {k, word}, v a second's.
export const per = (v) => { const a = Math.abs(v); return a === 0 || a >= 1 ? { k: 1, word: 's' } : a * 60 >= 1 ? { k: 60, word: 'min' } : { k: 3600, word: 'h' }; };
export const each = (v, unit, p = per(v)) => (v === 0 ? '0' : `${figure(v * p.k, unit)}/${p.word}`);

const UNITS = [[/(^|_)bytes$/, 'bytes'], [/(^|_)seconds$/, 'seconds'], [/(^|_)ratio$/, 'ratio'], [/(^|_)usd$/, 'usd']];
// name('llmgw_tokens_in_total', 'llmgw_') → {title: 'Tokens in', unit: ''}
export function name(metric, prefix = '') {
  let n = metric.startsWith(prefix) ? metric.slice(prefix.length) : metric, unit = '';
  n = n.replace(/_total$/, '');
  if (/_timestamp_seconds$/.test(n)) return { title: words(n.replace(/_timestamp_seconds$/, '')), unit: 'moment' };
  for (const [re, u] of UNITS) if (re.test(n)) { n = n.replace(re, ''); unit = u; break; }
  return { title: words(n || metric), unit };
}
const words = (n) => { const w = n.replace(/[_:]+/g, ' ').trim(); return w ? w[0].toUpperCase() + w.slice(1) : n; };

// prefixOf(names): the word most of a source's metrics start with ("llmgw_"):
// it says the source again, so the titles go without it.
export function prefixOf(names) {
  const by = new Map();
  for (const n of names) { const p = /^[a-zA-Z0-9]+_/.exec(n)?.[0]; if (p) by.set(p, (by.get(p) || 0) + 1); }
  const [p, k] = [...by].sort((a, b) => b[1] - a[1])[0] || ['', 0];
  return k > 1 && k >= names.length * 0.6 ? p : '';
}

// ── metrics ─────────────────────────────────────────────────────────────────
// labelsOf(samples): each series by what tells it from the others: the values
// of the labels that differ ("fake", "GET, 200"); '' for the only one.
export function labelsOf(samples) {
  if (samples.length < 2) return samples.map(() => '');
  const keys = [...new Set(samples.flatMap((s) => Object.keys(s.labels)))]
    .filter((k) => new Set(samples.map((s) => s.labels[k])).size > 1);
  return samples.map((s) => keys.map((k) => s.labels[k] ?? 'none').join(', ') || 'none');
}

// catalogue(metrics, i, source): a source's metrics: [{id, src, name, title,
// unit, how, help, type, series: [{key, label, keys, value}]}]. how: 'rate' (a
// counter: how fast it grows), 'mean' (a histogram's or a summary's average)
// or 'value'. A histogram's parts are one metric; its buckets are left out.
export function catalogue(metrics, i, source) {
  const names = [...metrics.keys()], prefix = prefixOf(names.filter((n) => !/^(go|process|promhttp)_/.test(n))), out = [];
  const parts = new Set();
  for (const n of names) {
    const m = metrics.get(n);
    if (m.type !== 'histogram' && m.type !== 'summary') continue;
    for (const s of ['_bucket', '_sum', '_count', '_created']) parts.add(n + s);
    const sum = metrics.get(`${n}_sum`)?.samples || [], count = metrics.get(`${n}_count`)?.samples || [];
    if (!count.length || !sum.length) continue;
    const labels = labelsOf(count), id = (s) => s.key.slice(s.key.indexOf('{'));
    const sums = new Map(sum.map((s) => [id(s), s]));
    const { title, unit } = name(n, prefix);
    out.push({ id: `${source}|${n}`, src: i, name: n, title, unit, how: 'mean', help: m.help, type: m.type,
      series: count.filter((s) => sums.has(id(s))).map((s, k) => ({ key: s.key, label: labels[k], keys: [sums.get(id(s)).key, s.key], value: s.value ? sums.get(id(s)).value / s.value : NaN })) });
  }
  for (const n of names) {
    const m = metrics.get(n);
    if (parts.has(n) || !m.samples.length) continue;
    const { title, unit: u } = name(n, prefix), labels = labelsOf(m.samples);
    const how = m.type === 'counter' || (m.type === 'untyped' && /_total$/.test(n)) ? 'rate' : 'value';
    const unit = u === 'seconds' && how === 'value' && m.samples.every((s) => s.value > 1e9) ? 'moment' : u;   // seconds since 1970: when, not how long
    out.push({ id: `${source}|${n}`, src: i, name: n, title, unit, how, help: m.help, type: m.type,
      series: m.samples.map((s, k) => ({ key: s.key, label: labels[k], keys: [s.key], value: s.value })) });
  }
  const own = (m) => (/^(go|process|promhttp)_/.test(m.name) ? 1 : 0);   // what every program says of itself comes last
  return out.sort((a, b) => own(a) - own(b) || a.title.localeCompare(b.title));
}

// line(metric, series, hist, {since, total}): the series as a graph's points,
// [[t, v]], at most POINTS of them: a counter's growth a second between the
// points (or, total, where it stands), a histogram's average between them.
export function line(m, s, hist, { since = 0, total = false } = {}) {
  const at = (k) => hist.get(histKey(m.src, k)) || [];
  const raw = at(s.keys.at(-1)).filter((p) => p.t >= since && Number.isFinite(p.v));
  if (m.how === 'value' || (m.how === 'rate' && total)) return thin(raw).map((p) => [p.t, p.v]);
  if (m.how === 'rate') {
    const p = thin(raw), out = [];
    for (let i = 1; i < p.length; i++) out.push([p[i].t, Math.max(0, p[i].v - p[i - 1].v) / Math.max(0.001, (p[i].t - p[i - 1].t) / 1000)]);
    return out;
  }
  const sums = new Map(at(s.keys[0]).map((p) => [p.t, p.v])), p = thin(raw), out = [];
  for (let i = 1; i < p.length; i++) {
    const n = p[i].v - p[i - 1].v, d = sums.get(p[i].t) - sums.get(p[i - 1].t);
    if (n > 0 && Number.isFinite(d)) out.push([p[i].t, d / n]);
  }
  return out;
}
function thin(list) {
  if (list.length <= POINTS) return list;
  const step = (list.length - 1) / (POINTS - 1);
  return Array.from({ length: POINTS }, (_, i) => list[Math.round(i * step)]);
}

// now(metric, series, hist): the figure that stands for it at this moment:
// {v, text}. A counter needs two samples for its rate: until then its total,
// said as one ("10 in all").
export const inAll = (v, unit) => `${figure(v, unit)} in all`;
export function nowOf(m, s, hist) {
  if (m.unit === 'moment') return { v: s.value, text: '', at: s.value * 1000 };
  if (m.how === 'value') return { v: s.value, text: figure(s.value, m.unit) };
  const l = line(m, s, hist, { since: Date.now() - 60000 });
  if (m.how === 'mean') { const v = l.length ? l.at(-1)[1] : s.value; return { v, text: figure(v, m.unit) }; }
  if (!l.length) return { v: s.value, text: inAll(s.value, m.unit) };
  const v = l.reduce((a, p) => a + p[1], 0) / l.length;
  return { v, text: each(v, m.unit), rate: true };
}

// row(metric, hist): the metric on one line: its figure (of several series
// a counter's together, else the highest) and whose that is.
export function row(m, hist) {
  const all = m.series.map((s) => ({ s, n: nowOf(m, s, hist) })).filter((x) => Number.isFinite(x.n.v)).sort((a, b) => b.n.v - a.n.v);
  if (!all.length) return { text: 'No value', who: '' };
  if (all.length === 1) return { text: all[0].n.text, at: all[0].n.at, who: '', per: all[0].n.rate ? per(all[0].n.v) : undefined };
  if (m.how === 'rate') {
    const v = all.reduce((a, x) => a + x.n.v, 0), rated = all.every((x) => x.n.rate);
    return { text: rated ? each(v, m.unit) : inAll(v, m.unit), who: `${all.length} together`, per: rated ? per(v) : undefined };
  }
  return { text: all[0].n.text, at: all[0].n.at, who: `${all[0].s.label}, highest of ${all.length}` };
}

// graph(metric, hist, opts): the chart's props: the six highest series, in
// the order they are exported (so none changes its colour as they overtake
// each other); null until there is a line to draw. A rate is drawn in the
// time its figure is told in (per).
export function graph(m, hist, opts = {}) {
  const lines = m.series.map((s, i) => ({ i, name: s.label || m.title, points: line(m, s, hist, opts) })).filter((s) => s.points.length > 1);
  if (!lines.length) return null;
  const top = lines.slice().sort((a, b) => b.points.at(-1)[1] - a.points.at(-1)[1]).slice(0, 6).sort((a, b) => a.i - b.i);
  const k = m.how === 'rate' && !opts.total ? (row(m, hist).per || { k: 1 }).k : 1;
  return { series: top.map((s) => ({ name: s.name, points: k === 1 ? s.points : s.points.map(([t, v]) => [t, v * k]) })), y: { bytes: 'bytes', ratio: 'percent' }[m.unit] || 'number' };
}
// rangesFor(hist, now): the ranges there is something for: the first always.
export function rangesFor(hist, now) {
  let first = now;
  for (const l of hist.values()) if (l.length && l[0].t < first) first = l[0].t;
  return RANGES.filter((r, i) => i === 0 || (now - first) / 1000 > RANGES[i - 1].value);
}

export const matches = (m, q) => q.toLowerCase().trim().split(/\s+/).filter(Boolean)
  .every((w) => `${m.title} ${m.name} ${m.help} ${m.series.map((s) => s.label).join(' ')}`.toLowerCase().includes(w));
// suggest(all, q): names the search may mean, at most six.
export function suggest(all, q) {
  const w = q.toLowerCase().trim();
  if (!w) return [];
  return all.filter((m) => m.name.includes(w.replace(/\s+/g, '_')) || m.title.toLowerCase().includes(w)).slice(0, 6).map((m) => ({ value: m.name, label: m.title }));
}

export const short = (p) => String(p).split('/').pop();
export function why(e) {
  const s = String(e || '');
  if (/HTTP 50[234]/.test(s)) return 'Not running';
  if (/HTTP 40[13]/.test(s)) return 'Refuses to be read';
  if (/HTTP 404/.test(s)) return 'Exports no metrics';
  return /^HTTP/.test(s) ? `Answers ${s.slice(5)}` : 'Doesn\'t answer';
}
