// tabs/sbx-model.js — the sandboxes the admin console counts, lit-free (D323):
// the three classes the "active sandboxes" chart draws, the aggregate figures
// of the sandboxes tab (each one a filter of its listing), and the listing's
// grouping and order. Pure functions over GET /sandboxes' rows; tested in
// hack/admin-sandboxes.test.mjs. Nothing here walks more than the rows it is
// given, once per call.

// The classes, in the chart's order (series s0, s1, s2: blue, magenta, cyan).
// xbind names a row's class (GET /sandboxes' `class`, sbx.ClassOf); an older
// xbind sends none and the kind decides here the same way.
export const CLASSES = [
  { id: 'apps', word: 'apps', series: 0,
    title: "tile backends: every deployment's generations, a person's partition's instance" },
  { id: 'terminals', word: 'terminals', series: 1,
    title: "terminals and coding-agent sessions (the agent template's harness sessions too)" },
  { id: 'sub', word: 'sub-sandboxes', series: 2,
    title: "sandboxes an app made: a manager tile's tile sandboxes (cap:sandboxes), its previews among them, and anything nested under another sandbox" },
];
const CLASS_IDS = new Set(CLASSES.map((c) => c.id));

// classOf(row): apps | terminals | sub.
export function classOf(e) {
  if (CLASS_IDS.has(e?.class)) return e.class;
  switch (e?.kind) {
    case 'backend': return 'apps';
    case 'terminal': case 'agent': return 'terminals';
    case 'tile': return 'sub';
    default: return e?.parent ? 'sub' : 'apps';
  }
}

// countClasses(rows) → {apps, terminals, sub}
export function countClasses(rows) {
  const c = { apps: 0, terminals: 0, sub: 0 };
  for (const e of rows || []) c[classOf(e)]++;
  return c;
}

// activeOf(d): the chart's data — GET /sandboxes' or /runtime's `active`, or,
// from an xbind that keeps none, the count of the rows it listed and no
// history (`history: false` says so).
export function activeOf(active, rows) {
  if (active && active.cur) return { ...active, series: active.series || [], history: true };
  if (!rows) return null;
  return { cur: { t: Date.now(), ...countClasses(rows) }, series: [], intervalSec: 2, history: false };
}

export const total = (p) => (p?.apps || 0) + (p?.terminals || 0) + (p?.sub || 0);

// The tile deployment a row runs for ('' = main) and its current generation:
// each deployment's — and each person's partition's — highest.
const depOf = (e) => e.deployment ?? '';
const genKey = (e) => `${e.tile}\u0000${depOf(e)}\u0000${e.partition || ''}`;
export function currentGens(rows) {
  const g = new Map();
  for (const e of rows) if (e.kind === 'backend') g.set(genKey(e), Math.max(g.get(genKey(e)) || 0, e.gen || 0));
  return g;
}
// stateOf(row, gens): running, or draining for a backend generation that is
// no longer its deployment's current one. The registry lists live sandboxes
// only: what failed is in its failure ring, not a row.
export const stateOf = (e, gens) => (e.kind === 'backend' && (e.gen || 0) < (gens.get(genKey(e)) || 0) ? 'draining' : 'running');

// A deployment's backend generations share a cgroup leaf: its stats are
// counted once (on its newest generation), as the listing does.
const sharedScope = (s) => s && (s.scope === 'tile' || s.scope === 'deployment' || s.scope === 'partition');
const statKey = (e) => (sharedScope(e.stats) ? `${e.tile}\u0000${e.stats.scope}\u0000${depOf(e)}\u0000${e.partition || ''}\u0000${e.leaf || ''}` : e.id);
// statRows(rows): the rows whose stats count, one per leaf.
export function statRows(rows) {
  const leaves = new Map();
  for (const e of rows) {
    if (!e.stats) continue;
    const k = statKey(e), had = leaves.get(k);
    if (!had || (e.gen || 0) >= (had.gen || 0)) leaves.set(k, e);
  }
  return [...leaves.values()];
}

// ---- a session on several tiles (D441): a row with `tiles`, all of them,
// the one it starts in first. It is one sandbox, in a group of its own
// whatever the listing is grouped by: it is no one tile's and no one org's ----
export const isSeveral = (e) => Array.isArray(e?.tiles) && e.tiles.length > 1;
export const SEVERAL = '*several'; // their group's key, beside tiles' paths and owners' refs: it is neither
export const SEVERAL_WORD = 'Multi-tile';
const baseOf = (tile) => String(tile || '').split('/').pop();
// setName(tiles): "orders and 5 more", as the tile's window calls such a session
export const setName = (tiles) => `${baseOf(tiles[0])} and ${tiles.length - 1} more`;
// placeOf(row): what a row is on, in one word: its tile, or its tiles' name
export const placeOf = (e) => (isSeveral(e) ? setName(e.tiles) : e.tile);
// isSession(row): a person's terminal or agent session, which an admin may end
export const isSession = (e) => e.kind === 'terminal' || e.kind === 'agent';

// stopAsk(row): what Stop asks, once: whose it is, what, on which tiles
export function stopAsk(e) {
  const what = e.kind === 'agent' ? `agent session${e.label ? ` (${e.label})` : ''}` : 'terminal';
  const more = isSeveral(e) ? e.tiles.length - 1 : 0;
  const on = more ? `${e.tiles[0]} and ${more} more tile${more === 1 ? '' : 's'}` : e.tile;
  const list = more ? `\n\n${[...e.tiles.slice(0, 12), ...(e.tiles.length > 12 ? [`and ${e.tiles.length - 12} more`] : [])].join('\n')}` : '';
  return `Stop ${e.user ? `${e.user}'s` : 'the'} ${what} on ${on}? It ends now, with whatever runs in it. What it has written stays.${list}`;
}

export const ownerOf = (e) => (isSeveral(e) ? SEVERAL : e.owner || 'workspace');
export const MODES = ['vm', 'namespace', 'host'];

// aggregate(rows, failureCounts): the figures above the listing.
//   classes {apps, terminals, sub}; states {running, draining}; modes
//   {vm, namespace, host, …}; orgs [[owner, n]] most first, and several (the
//   sessions on several tiles, which are no one org's); memBytes (what
//   the sampler measured, each leaf once) and measured (whether any was);
//   reservedMiB (VMs' guest memory); oldest (the row up longest); failed
//   (failures since xbind started, every stage).
export function aggregate(rows, failureCounts) {
  rows = rows || [];
  const gens = currentGens(rows);
  const a = { total: rows.length, classes: { apps: 0, terminals: 0, sub: 0 }, states: { running: 0, draining: 0 },
    modes: {}, orgs: [], several: 0, memBytes: 0, measured: false, reservedMiB: 0, oldest: null, failed: 0 };
  const orgs = new Map();
  for (const e of rows) {
    a.classes[classOf(e)]++;
    a.states[stateOf(e, gens)]++;
    a.modes[e.mode || 'host'] = (a.modes[e.mode || 'host'] || 0) + 1;
    if (isSeveral(e)) a.several++;
    else orgs.set(ownerOf(e), (orgs.get(ownerOf(e)) || 0) + 1);
    a.reservedMiB += e.memMiB || 0;
    if (!a.oldest || (e.uptimeSec || 0) > (a.oldest.uptimeSec || 0)) a.oldest = e;
  }
  for (const e of statRows(rows)) { a.memBytes += e.stats.mem || 0; a.measured = true; }
  a.orgs = [...orgs].sort((x, y) => y[1] - x[1] || (x[0] < y[0] ? -1 : 1));
  for (const n of Object.values(failureCounts || {})) a.failed += n || 0;
  return a;
}

// The listing's filters: one value per dimension, composed. q matches the
// tile, user, id, name, label, deployment, owner (case-insensitive) — of a
// session on several tiles, each of its tiles and their owners.
export const FILTER_KEYS = ['cls', 'state', 'mode', 'org', 'q'];
export function filterRows(rows, f) {
  rows = rows || [];
  const q = (f.q || '').trim().toLowerCase();
  const gens = f.state ? currentGens(rows) : null;
  return rows.filter((e) => (!f.cls || classOf(e) === f.cls) && (!f.mode || (e.mode || 'host') === f.mode) &&
    (!f.org || ownerOf(e) === f.org) && (!f.state || stateOf(e, gens) === f.state) &&
    (!q || [e.tile, e.user, e.id, e.name, e.label, e.deployment, e.owner, ...(e.tiles || []), ...(e.owners || []), ...(isSeveral(e) ? [SEVERAL_WORD] : [])].some((s) => (s || '').toLowerCase().includes(q))));
}

// Beyond this many rows the listing opens grouped and folded (a heading a
// tile or an org, with its counts) instead of every row: a hundred rows of
// 32 px are about a screen and a half on the reference 4K monitor, and
// several screens on a laptop — past that a flat list stops being read.
export const GROUP_AT = 100;
// An open group draws at most this many rows before "show all".
export const OPEN_ROWS = 200;

// groupRows(rows, by): [{key, rows}] in first-seen order — by 'tile', or by
// 'org' (the tile's owner); the sessions on several tiles are the group
// SEVERAL either way.
export function groupRows(rows, by) {
  const m = new Map();
  for (const e of rows) {
    const k = by === 'org' || isSeveral(e) ? ownerOf(e) : e.tile;
    (m.get(k) || m.set(k, []).get(k)).push(e);
  }
  return [...m].map(([key, rs]) => ({ key, rows: rs }));
}

// groupStats(g): a group's figures — count, cpu and mem (each leaf once),
// pids, up (its oldest row's), reservedMiB.
export function groupStats(rows) {
  const s = { n: rows.length, cpu: 0, mem: 0, pids: 0, up: 0, reservedMiB: 0 };
  for (const e of rows) { s.up = Math.max(s.up, e.uptimeSec || 0); s.reservedMiB += e.memMiB || 0; }
  for (const e of statRows(rows)) { s.cpu += e.stats.cpu || 0; s.mem += e.stats.mem || 0; s.pids += e.stats.pids || 0; }
  return s;
}

// The listing's order: its groups (tiles or orgs) by name, by how many
// sandboxes, or by what they use (cpu, mem, pids — each leaf once) or their
// oldest's uptime. Rows within a group keep their nesting (a sandbox under
// its backend): the order is the groups'. sort is "<col>" ascending or
// "-<col>" descending; '' is today's order (by name). The sessions on
// several tiles stand first in every order.
export const SORTS = { name: 'name', n: 'sandboxes', cpu: 'cpu', mem: 'memory', pids: 'pids', up: 'up' };
export function sortGroups(groups, sort) {
  const desc = (sort || '').startsWith('-'), col = (sort || '').replace(/^-/, '') || 'name';
  if (!SORTS[col]) return groups;
  const stats = new Map(groups.map((g) => [g.key, groupStats(g.rows)]));
  const val = (g) => (col === 'name' ? g.key : stats.get(g.key)[col]);
  return groups.slice().sort((a, b) => {
    if ((a.key === SEVERAL) !== (b.key === SEVERAL)) return a.key === SEVERAL ? -1 : 1;
    const x = val(a), y = val(b);
    const c = typeof x === 'string' ? (x < y ? -1 : x > y ? 1 : 0) : x - y;
    return (desc ? -c : c) || (a.key < b.key ? -1 : a.key > b.key ? 1 : 0);
  });
}

// sortRows(rows, sort): rows that nest nothing — the sessions on several
// tiles — in the listing's order, each by its own figures.
export const sortRows = (rows, sort) => sortGroups(rows.map((e) => ({ key: `${placeOf(e)}\u0000${e.id}`, rows: [e] })), sort === 'n' || sort === '-n' ? '' : sort).flatMap((g) => g.rows);

// ---- the chart's ranges (D323): 3 minutes of the 2-second series, an hour
// or a day of the minute series xbind keeps from its start (active.long;
// an older xbind keeps none: 3 minutes alone, and no range control) ----
export const RANGES = [
  { id: '3m', word: '3 min', spanMs: 3 * 60e3, long: false, words: 'last 3 minutes' },
  { id: '1h', word: '1 h', spanMs: 3600e3, long: true, words: 'last hour' },
  { id: '24h', word: '24 h', spanMs: 86400e3, long: true, words: 'last 24 hours' },
];
export const hasLong = (a) => !!a?.long;
// rangeOf(id, active): the range drawn — the one asked for when this xbind
// has its series, else the default: an hour with the long series, 3 minutes
// without.
export function rangeOf(id, a) {
  const want = RANGES.find((r) => r.id === id);
  if (want && (!want.long || hasLong(a))) return want;
  return hasLong(a) ? RANGES[1] : RANGES[0];
}
// everyWords(range, active): the cadence in words
export const everyWords = (r, a) => (r.long ? 'a point a minute' : `a point every ${a?.intervalSec || 2} s`);

// windowOf(active, range): the points drawn and the span they are drawn
// over. The long ranges end with the count now (cur), newer than the last
// minute's point. With less history than the range (xbind, or the 2-second
// sampler, started within it) the chart starts at the first point: partial,
// since its time; fromStart says the long series began with this xbind.
export function windowOf(a, r) {
  if (!a) return { pts: [], start: 0, end: 0, span: 0, partial: false, since: 0, fromStart: false };
  const end = a.cur?.t || Math.max(0, ...(a.series || []).map((p) => p.t || 0));
  let pts = r.long ? [...(a.long?.series || [])] : [...(a.series || [])];
  if (r.long && a.cur?.t && (!pts.length || a.cur.t > pts[pts.length - 1].t)) pts.push(a.cur);
  pts = pts.filter((p) => p && p.t && p.t >= end - r.spanMs && p.t <= end);
  const step = (r.long ? a.long?.intervalSec || 60 : a.intervalSec || 2) * 1000;
  const first = pts[0]?.t ?? end;
  const startedLate = r.long ? (a.long?.since || first) > end - r.spanMs : first > end - r.spanMs + 2 * step;
  const partial = pts.length > 0 && startedLate;
  const start = partial ? first : end - r.spanMs;
  return { pts, start, end, span: Math.max(1000, end - start), partial, since: partial ? first : 0, fromStart: partial && r.long };
}

// peakOf(points): the most sandboxes running at once in them, and when —
// the latest time it was reached; null for none.
export function peakOf(pts) {
  let best = null;
  for (const p of pts || []) {
    const n = total(p);
    if (!best || n >= best.n) best = { n, t: p.t };
  }
  return best;
}

// captionOf(range, window, active, at): the x-axis in words — "last hour, a
// point a minute", or "since 22:14, when this xbind started, a point a
// minute" with less history than the range. at(t) formats a time.
export function captionOf(r, w, a, at) {
  const every = everyWords(r, a);
  if (!w.partial) return `${r.words}, ${every}`;
  return `since ${at(w.since)}${w.fromStart ? ', when this xbind started' : ''}, ${every}`;
}

// LongCache: the day's points are asked for (?long=1, a request of their
// own beside the poll, whose URL stays as it was) once a long range is drawn
// and the poll's summary says xbind keeps them, then at most once a minute,
// and kept between — the poll's answer is merged with the last ones (the
// series moves a point a minute). A new `since` (xbind restarted) asks again.
export class LongCache {
  constructor(now = () => Date.now()) { this.series = null; this.at = 0; this.since = 0; this.now = now; }
  need(rangeId, a) {
    if (!a?.long || !rangeOf(rangeId, a).long) return false;
    return !this.series || a.long?.since !== this.since || this.now() - this.at >= 55000;
  }
  take(a) {
    if (a?.long?.series) { this.series = a.long.series; this.at = this.now(); this.since = a.long.since; }
    return this.merge(a);
  }
  merge(a) {
    if (!a?.long || !this.series || a.long.since !== this.since || a.long.series) return a;
    return { ...a, long: { ...a.long, series: this.series } };
  }
}
