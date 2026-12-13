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

export const ownerOf = (e) => e.owner || 'workspace';
export const MODES = ['vm', 'namespace', 'host'];

// aggregate(rows, failureCounts): the figures above the listing.
//   classes {apps, terminals, sub}; states {running, draining}; modes
//   {vm, namespace, host, …}; orgs [[owner, n]] most first; memBytes (what
//   the sampler measured, each leaf once) and measured (whether any was);
//   reservedMiB (VMs' guest memory); oldest (the row up longest); failed
//   (failures since xbind started, every stage).
export function aggregate(rows, failureCounts) {
  rows = rows || [];
  const gens = currentGens(rows);
  const a = { total: rows.length, classes: { apps: 0, terminals: 0, sub: 0 }, states: { running: 0, draining: 0 },
    modes: {}, orgs: [], memBytes: 0, measured: false, reservedMiB: 0, oldest: null, failed: 0 };
  const orgs = new Map();
  for (const e of rows) {
    a.classes[classOf(e)]++;
    a.states[stateOf(e, gens)]++;
    a.modes[e.mode || 'host'] = (a.modes[e.mode || 'host'] || 0) + 1;
    orgs.set(ownerOf(e), (orgs.get(ownerOf(e)) || 0) + 1);
    a.reservedMiB += e.memMiB || 0;
    if (!a.oldest || (e.uptimeSec || 0) > (a.oldest.uptimeSec || 0)) a.oldest = e;
  }
  for (const e of statRows(rows)) { a.memBytes += e.stats.mem || 0; a.measured = true; }
  a.orgs = [...orgs].sort((x, y) => y[1] - x[1] || (x[0] < y[0] ? -1 : 1));
  for (const n of Object.values(failureCounts || {})) a.failed += n || 0;
  return a;
}

// The listing's filters: one value per dimension, composed. q matches the
// tile, user, id, name, label, deployment, owner (case-insensitive).
export const FILTER_KEYS = ['cls', 'state', 'mode', 'org', 'q'];
export function filterRows(rows, f) {
  rows = rows || [];
  const q = (f.q || '').trim().toLowerCase();
  const gens = f.state ? currentGens(rows) : null;
  return rows.filter((e) => (!f.cls || classOf(e) === f.cls) && (!f.mode || (e.mode || 'host') === f.mode) &&
    (!f.org || ownerOf(e) === f.org) && (!f.state || stateOf(e, gens) === f.state) &&
    (!q || [e.tile, e.user, e.id, e.name, e.label, e.deployment, e.owner].some((s) => (s || '').toLowerCase().includes(q))));
}

// Beyond this many rows the listing opens grouped and folded (a heading a
// tile or an org, with its counts) instead of every row: a hundred rows of
// 32 px are about a screen and a half on the reference 4K monitor, and
// several screens on a laptop — past that a flat list stops being read.
export const GROUP_AT = 100;
// An open group draws at most this many rows before "show all".
export const OPEN_ROWS = 200;

// groupRows(rows, by): [{key, rows}] in first-seen order — by 'tile', or by
// 'org' (the tile's owner).
export function groupRows(rows, by) {
  const m = new Map();
  for (const e of rows) {
    const k = by === 'org' ? ownerOf(e) : e.tile;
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
// "-<col>" descending; '' is today's order (by name).
export const SORTS = { name: 'name', n: 'sandboxes', cpu: 'cpu', mem: 'memory', pids: 'pids', up: 'up' };
export function sortGroups(groups, sort) {
  const desc = (sort || '').startsWith('-'), col = (sort || '').replace(/^-/, '') || 'name';
  if (!SORTS[col]) return groups;
  const stats = new Map(groups.map((g) => [g.key, groupStats(g.rows)]));
  const val = (g) => (col === 'name' ? g.key : stats.get(g.key)[col]);
  return groups.slice().sort((a, b) => {
    const x = val(a), y = val(b);
    const c = typeof x === 'string' ? (x < y ? -1 : x > y ? 1 : 0) : x - y;
    return (desc ? -c : c) || (a.key < b.key ? -1 : a.key > b.key ? 1 : 0);
  });
}
