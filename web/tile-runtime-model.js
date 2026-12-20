// web/tile-runtime-model.js — the Runtime tool's arithmetic (D388): the
// routes' JSON (docs/protocol/runtime.md §A tile's runtime) turned into what <bx-tile-runtime>
// draws — the charts' series, the active bands, the marks, the requests
// unit, the process tree, the peers' bars. Pure: no DOM, no fetch, so
// hack/tile-runtime-model.test.mjs runs it under node. Its words are
// tile-runtime-words.js; its helpers from the chart are /vendor/bx-chart.js's.
//
// Every field the contract marks `?` may be absent and every series may be
// missing from `series`: a chart whose series are all missing is left out.
// `null` is "not known" (xbind was down, a value it couldn't read) — never 0.
import { nearestTenUnit, rescale } from './bx-chart.js';

export const RANGES = ['1h', '24h', '30d'];
export const UNITS = ['per-s', 'per-min', 'per-h'];
// how often each part is read again while it is on screen, ms
export const HIST_MS = { '1h': 10000, '24h': 60000, '30d': 300000 };
export const PROCS_MS = 3000;
export const PEERS_MS = 30000;

const finite = (v) => typeof v === 'number' && Number.isFinite(v);
export const num = (v) => (finite(v) ? v : null);

// the series of a history answer, by name, or null when it isn't there
const ser = (hist, k) => (Array.isArray(hist?.series?.[k]) ? hist.series[k] : null);
const at = (vals, i) => (vals ? num(vals[i]) : null);

// avgPerSecond(hist) → the requests a second over the buckets xbind saw
// (a null bucket is left out of both sums); 0 when it saw none.
export function avgPerSecond(hist) {
  const req = ser(hist, 'req'), step = Number(hist?.step);
  if (!req || !(step > 0)) return 0;
  let sum = 0, k = 0;
  for (const v of req) if (finite(v)) { sum += v; k++; }
  return k ? sum / (k * step) : 0;
}

// unitFor(hist, picked) → the requests unit: the one the person picked when
// it is one, else the rate whose average over the range is nearest 10.
export const unitFor = (hist, picked) => (UNITS.includes(picked) ? picked : nearestTenUnit(avgPerSecond(hist)));

// activeBand(hist) → the share of each bucket the tile was running
// (active seconds / step, 0..1), a null where xbind didn't see; null when
// the series is missing.
export function activeBand(hist) {
  const a = ser(hist, 'active'), step = Number(hist?.step);
  if (!a || !(step > 0)) return null;
  return a.map((v) => (finite(v) ? Math.max(0, Math.min(1, v / step)) : null));
}

// marksOf(hist, label) → the chart's marks: [{t, kind, label}] in range,
// oldest first; label(mark) gives each its words.
export function marksOf(hist, label) {
  const list = Array.isArray(hist?.marks) ? hist.marks : [];
  const t0 = Number(hist?.t0), end = t0 + Number(hist?.n) * Number(hist?.step);
  return list.filter((m) => m && finite(m.t) && (!(end > t0) || (m.t >= t0 && m.t <= end)))
    .map((m) => ({ t: m.t, kind: m.kind === 'stop' || m.kind === 'wake' ? m.kind : 'start', label: label(m) }))
    .sort((a, b) => a.t - b.t);
}

// durAvg(durMs, req) → the average duration of a bucket's requests, ms; null
// where the bucket had no request or either value is unknown.
export function durAvg(durMs, req) {
  if (!durMs || !req) return null;
  return req.map((r, i) => (finite(r) && r > 0 && finite(durMs[i]) ? durMs[i] / r : null));
}

// okOf(req, err) → the requests that didn't fail (req − err), so ok and
// errors stack to the total; a missing err leaves the total.
export function okOf(req, err) {
  return req.map((r, i) => (finite(r) ? Math.max(0, r - (at(err, i) ?? 0)) : null));
}

// perSecond(values, step) → bytes a bucket as bytes a second
const perSecond = (vals, step) => vals.map((v) => (finite(v) ? v / step : null));

// chartsOf(hist, unit) → the charts in their order, each {id, heading,
// series, ceiling?}: a series per one the answer has, a chart only when it
// has a series; `unit` is the requests' rate. The labels are the series'
// words (avg, max, ok, errors, read, write, sent, received).
export function chartsOf(hist, unit) {
  const step = Number(hist?.step) > 0 ? Number(hist.step) : 1;
  const lim = hist?.limits || {};
  const s = (k) => ser(hist, k);
  const line = (id, label, u, vals, tone, kind = 'line', stack) => (vals ? [{ id, label, unit: u, kind, tone, ...(stack ? { stack } : {}), values: vals }] : []);
  const ceil = (v) => (finite(v) && v > 0 ? { value: v, label: 'limit' } : null);
  const req = s('req'), err = s('err');
  const out = [
    { id: 'cpu', heading: 'CPU', ceiling: ceil(lim.cpu), series: [...line('avg', 'avg', 'cores', s('cpuAvg'), 0, 'area'), ...line('max', 'max', 'cores', s('cpuMax'), 1)] },
    { id: 'mem', heading: 'Memory', ceiling: ceil(lim.memBytes), series: [...line('avg', 'avg', 'bytes', s('memAvg'), 0, 'area'), ...line('max', 'max', 'bytes', s('memMax'), 1)] },
    { id: 'req', heading: 'Requests', ceiling: null, series: req ? [
      ...line('ok', 'ok', unit, rescale(err ? okOf(req, err) : req, step, unit), 0, 'bars', 'r'),
      ...line('err', 'errors', unit, err ? rescale(err, step, unit) : null, 5, 'bars', 'r'),
    ] : [] },
    { id: 'dur', heading: 'Duration', ceiling: null, series: line('avg', 'avg', 'ms', durAvg(s('durMs'), req), 0) },
    { id: 'io', heading: 'I/O', ceiling: null, series: [
      ...line('read', 'read', 'bytes-per-s', s('ioRead') && perSecond(s('ioRead'), step), 0),
      ...line('write', 'write', 'bytes-per-s', s('ioWrite') && perSecond(s('ioWrite'), step), 1),
    ] },
    { id: 'net', heading: 'Network', ceiling: null, series: [
      ...line('tx', 'sent', 'bytes-per-s', s('netTx') && perSecond(s('netTx'), step), 0),
      ...line('rx', 'received', 'bytes-per-s', s('netRx') && perSecond(s('netRx'), step), 1),
    ] },
    { id: 'procs', heading: 'Processes', ceiling: ceil(lim.pids), series: line('max', 'max', 'count', s('procsMax'), 0) },
  ];
  return out.filter((c) => c.series.length);
}

// sumOf(hist, k) → the series' total over the buckets xbind saw, or null
// when the series is missing.
export function sumOf(hist, k) {
  const v = ser(hist, k);
  if (!v) return null;
  let sum = 0;
  for (const x of v) if (finite(x)) sum += x;
  return sum;
}

// ---- the processes ----

// tree(procs) → the sandboxes in tree order — a sandbox whose `parent` is
// listed goes under it — each {sb, depth, rows, first}, rows its processes
// in tree order by ppid, each {p, depth}; a process whose parent isn't
// listed is a root. `first` is the sandbox's first process — the one the
// listing marks `first: true`, else (a listing without the mark) the one
// root when there is exactly one: it isn't ended from here — that is the
// sandbox's stop (docs/protocol/runtime.md §Ending a process).
export function tree(procs) {
  const sbs = (Array.isArray(procs?.sandboxes) ? procs.sandboxes : []).filter((x) => x && x.id != null);
  const ids = new Set(sbs.map((x) => x.id));
  const kids = new Map();
  const roots = [];
  for (const x of sbs) {
    if (x.parent != null && x.parent !== x.id && ids.has(x.parent)) {
      if (!kids.has(x.parent)) kids.set(x.parent, []);
      kids.get(x.parent).push(x);
    } else roots.push(x);
  }
  const out = [], seen = new Set();
  const walk = (x, depth) => {
    if (seen.has(x.id)) return; // a cycle of parents: each once
    seen.add(x.id);
    const t = procTree(x.procs);
    out.push({ sb: x, depth, rows: t.rows, first: t.first });
    for (const k of kids.get(x.id) || []) walk(k, depth + 1);
  };
  for (const x of roots) walk(x, 0);
  for (const x of sbs) walk(x, 0); // what a cycle left out
  return out;
}

// procTree(list) → {rows: [{p, depth}], first}: the processes by parentage,
// siblings by pid; a process seen twice is drawn once; first as tree()'s.
export function procTree(list) {
  const ps = (Array.isArray(list) ? list : []).filter((p) => p && finite(p.pid));
  const pids = new Set(ps.map((p) => p.pid));
  const kids = new Map(), roots = [];
  for (const p of ps) {
    if (p.ppid !== p.pid && pids.has(p.ppid)) {
      if (!kids.has(p.ppid)) kids.set(p.ppid, []);
      kids.get(p.ppid).push(p);
    } else roots.push(p);
  }
  const byPid = (a, b) => a.pid - b.pid;
  roots.sort(byPid);
  for (const k of kids.values()) k.sort(byPid);
  const rows = [], seen = new Set();
  const walk = (p, depth) => {
    if (seen.has(p.pid)) return;
    seen.add(p.pid);
    rows.push({ p, depth });
    for (const k of kids.get(p.pid) || []) walk(k, depth + 1);
  };
  for (const p of roots) walk(p, 0);
  for (const p of ps) walk(p, 0);
  const marked = ps.find((p) => p.first === true);
  const first = marked ? marked.pid : roots.length === 1 ? roots[0].pid : null;
  return { rows, first };
}

// procKey(sb, p) → a process's identity across refreshes: its sandbox, its
// pid and its start (a recycled pid is another process).
export const procKey = (sb, p) => `${sb.id}:${p.pid}:${p.start}`;

// uptimeOf(sb, at) → the seconds a sandbox has run, or null
export const uptimeOf = (sb, at) => (finite(sb?.started) && finite(at) ? Math.max(0, at - sb.started) : null);

// memShare(sb) → its memory against its limit, 0..1, or null without a limit
export function memShare(sb) {
  const m = num(sb?.usage?.mem), l = num(sb?.limit?.mem);
  return m !== null && l !== null && l > 0 ? Math.min(1, m / l) : null;
}

// killBody / backendBody — exactly what the routes take: a kill names the
// host's pid (the listing's hostPid, its pid where it gave none) and the
// listing's start; stopBody is the request a refusal offers instead
// ({sandbox, pid, start}: the sandbox's first process, which stops it)
export const killBody = (tile, sb, p, signal) => ({ tile, sandbox: sb.id, pid: finite(p.hostPid) ? p.hostPid : p.pid, start: p.start, signal });
export const stopBody = (tile, offer) => ({ tile, sandbox: offer.sandbox, pid: offer.pid, start: offer.start, signal: 'TERM' });
// canRestart(sb) — a person's partition of a backend takes stop only
export const canRestart = (sb) => sb?.kind === 'backend' && !sb.partition;
export function backendBody(tile, sb, action) {
  const b = { tile };
  if (sb.deployment) b.deployment = sb.deployment;
  if (sb.partition) b.partition = sb.partition;
  b.action = action;
  return b;
}

// ---- the peers ----

// weightOf(row) → what a peer's bar measures: an API edge its requests, an
// egress edge its connections
export const weightOf = (r) => (r?.kind === 'egress' ? num(r.conns) ?? num(r.req) ?? 0 : num(r?.req) ?? 0);

// peerBars(list) → the rows with `share`, their weight over the list's
// largest (0..1; 0 for all when nothing was counted), in the order given.
export function peerBars(list) {
  const rows = (Array.isArray(list) ? list : []).filter((r) => r && typeof r === 'object');
  const max = Math.max(0, ...rows.map(weightOf));
  return rows.map((r) => ({ ...r, share: max > 0 ? weightOf(r) / max : 0 }));
}
