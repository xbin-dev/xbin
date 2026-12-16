// tabs/runtime-model.js — the runtime group's list logic, lit-free (D323):
// the components list's facets, filters and orders, what a component uses
// and what uses it, a backend state's words, the resources table's order,
// and the view state a deep link carries in the hash. Pure functions over
// the API's rows; tested in hack/admin-runtime.test.mjs. Nothing here costs
// more than a pass over the rows per call: the console memoizes what a
// render reuses (the used-by index once per overview).

// ---- the view state in the hash: #<tab>/<key>=<value>&… ----
// readState(sub, defaults): the keys defaults names, from the hash's sub
// (a query string); anything else is ignored.
export function readState(sub, defaults) {
  const out = { ...defaults };
  let p;
  try { p = new URLSearchParams(sub || ''); } catch { return out; }
  for (const k of Object.keys(defaults)) if (p.has(k)) out[k] = p.get(k) ?? '';
  return out;
}
// writeState(state, defaults): the query string of what differs from the
// defaults ('' when nothing does), keys in the defaults' order.
export function writeState(state, defaults) {
  const p = new URLSearchParams();
  for (const k of Object.keys(defaults)) {
    const v = state[k];
    if (v != null && v !== '' && v !== defaults[k]) p.set(k, v);
  }
  return p.toString();
}

// ---- a backend's state ----
// The words of a failed start's pending retry (D242; an older xbind sends
// none): "retrying in 6 s", "try 3 of 3". Never in the badge, which says the
// state alone; in its title and the expanded row.
export const durWords = (s) => {
  s = Math.max(0, Math.round(s || 0));
  if (s < 60) return `${s} s`;
  if (s < 3600) return `${Math.floor(s / 60)} min ${s % 60 ? `${s % 60} s` : ''}`.trim();
  return `${Math.floor(s / 3600)} h ${Math.floor((s % 3600) / 60)} min`;
};
export const retryWords = (rt) => (rt ? [`retrying in ${durWords(rt.inSec)}`, `try ${rt.attempt} of ${rt.of}`] : []);
// stateTitle(state, retry): the badge's title and accessible name.
export const stateTitle = (st, rt) => [st, ...(st === 'failed' ? retryWords(rt) : [])].join(', ');

// compState(k, b): the state column's word — the backend's state, else idle
// (a runtime that isn't running) or static (no backend).
export const compState = (k, b) => (b ? b.state || 'idle' : k.runtime && k.runtime !== 'static' ? 'idle' : 'static');
// compLife(k): the lifecycle facet — 'off' for a switched-off tile
// (disabled, or hidden: out of every listing the shell draws, D351; this
// list is where an admin finds it to enable it again), 'offloaded', 'on'.
export const compLife = (k) => (k.state === 'disabled' || k.state === 'hidden' ? 'off' : k.state === 'offloaded' || k.state === 'offloaded-full' ? 'offloaded' : 'on');
export const LIFE_WORDS = { off: 'switched off', on: 'switched on', offloaded: 'offloaded' };
// the state column's order, the ones that need a look first
export const STATE_ORDER = ['failed', 'starting', 'building', 'healthy', 'idle', 'static'];

// compSbx(k, b, isolate): how the backend is isolated — vm | namespace |
// host — a running generation's, else how it would start; '' for a tile
// with no backend. (The sandbox cell's rule, D112.)
export function compSbx(k, b, isolate) {
  if (!k.runtime || k.runtime === 'static') return '';
  return b?.sandbox || (isolate && k.vm ? 'vm' : isolate && ['go', 'node', 'python'].includes(k.runtime) ? 'namespace' : 'host');
}

// ownerOf(k, catOf): a component's org — its owner ref (an xbind that sends
// owners) or, from an older one, the path's category (catOf).
export const ownerOf = (k, catOf) => (k.owner !== undefined || !catOf ? k.owner || 'workspace' : catOf(k.path));

// facets(rows, pick): [[value, count]] of pick(row), most first, then by name.
export function facets(rows, pick) {
  const m = new Map();
  for (const r of rows) { const v = pick(r); m.set(v, (m.get(v) || 0) + 1); }
  return [...m].sort((a, b) => b[1] - a[1] || (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0));
}

// The components list's sorts: column headers (name, state, runtime, org)
// and the two times. A time an xbind didn't send sorts last either way.
export const COMP_SORTS = { name: 'name', state: 'state', runtime: 'runtime', org: 'org', created: 'created', changed: 'last change' };
const ts = (s) => { const t = s ? Date.parse(s) : NaN; return Number.isNaN(t) ? null : t; };
// sortComponents(rows, sort, val): rows ordered by sort ("<col>" or
// "-<col>"; '' = by name), val(row) giving {state, runtime, org} for a row.
export function sortComponents(rows, sort, val) {
  const desc = (sort || '').startsWith('-'), col = (sort || '').replace(/^-/, '') || 'name';
  if (!COMP_SORTS[col] || (col === 'name' && !desc)) return col === 'name' ? rows.slice().sort(byPath) : rows;
  const key = new Map();
  for (const r of rows) {
    const v = val ? val(r) : {};
    key.set(r, col === 'name' ? r.path : col === 'state' ? STATE_ORDER.indexOf(v.state) >>> 0
      : col === 'created' ? ts(r.createdAt) : col === 'changed' ? ts(r.changedAt) : v[col] ?? '');
  }
  return rows.slice().sort((a, b) => {
    const x = key.get(a), y = key.get(b);
    if (x === null || y === null) return x === y ? byPath(a, b) : x === null ? 1 : -1; // unknown last
    const c = typeof x === 'string' ? (x < y ? -1 : x > y ? 1 : 0) : x - y;
    return (desc ? -c : c) || byPath(a, b);
  });
}
const byPath = (a, b) => (a.path < b.path ? -1 : a.path > b.path ? 1 : 0);
// hasTimes(rows): which of the two times this xbind sends.
export const hasTimes = (rows) => ({ created: rows.some((r) => r.createdAt), changed: rows.some((r) => r.changedAt) });

// ---- what a component uses, and what uses it ----
// usedByIndex(components): target path → [{from, role}] over every
// component's uses — computed once per overview, never per row.
export function usedByIndex(components) {
  const m = new Map();
  for (const c of components || []) {
    for (const u of c.uses || []) {
      if (!u?.target) continue;
      (m.get(u.target) || m.set(u.target, []).get(u.target)).push({ from: c.path, role: u.role || '' });
    }
  }
  for (const l of m.values()) l.sort((a, b) => (a.from < b.from ? -1 : a.from > b.from ? 1 : a.role < b.role ? -1 : 1));
  return m;
}
// usesOf(k, known): what k uses — {target, role, comp} where comp is the
// component the target names (a tile's path, or a resource's scope tile for
// res:<scope>/<name>), '' when it names none (xbin, cap:…, an unknown path).
export function usesOf(k, known) {
  return (k.uses || []).filter((u) => u?.target).map((u) => {
    let comp = known.has(u.target) ? u.target : '';
    if (!comp && u.target.startsWith('res:')) {
      const scope = u.target.slice(4).replace(/\/[^/]*$/, '');
      if (known.has(scope)) comp = scope;
    }
    return { target: u.target, role: u.role || '', comp };
  });
}

// ---- times in words ----
// ago(iso, now): "45 s", "12 min", "5 h", "3 d", "4 mo", "2 y" — a compact
// age for a table cell; '' for none.
export function ago(iso, now = Date.now()) {
  const t = ts(iso);
  if (t === null) return '';
  const s = Math.max(0, (now - t) / 1000);
  if (s < 60) return `${Math.round(s)} s`;
  if (s < 3600) return `${Math.round(s / 60)} min`;
  if (s < 86400) return `${Math.round(s / 3600)} h`;
  if (s < 86400 * 60) return `${Math.round(s / 86400)} d`;
  if (s < 86400 * 730) return `${Math.round(s / (86400 * 30))} mo`;
  return `${Math.round(s / (86400 * 365))} y`;
}
// when(iso): the local date and time a title shows; '' for none.
export const when = (iso) => { const t = ts(iso); return t === null ? '' : new Date(t).toLocaleString(); };

// ---- the resources table ----
// The columns each type shows, and the order it can take: every column with
// one (numbers as numbers). Today's order — the API's — is the default.
export const RES_COLS = {
  bus: ['id', 'events/min', 'events total'],
  cron: ['id', 'jobs'],
  kv: ['id', 'size', 'keys'],
  other: ['id', 'size', 'detail'],
};
export const resCols = (type) => RES_COLS[type] || RES_COLS.other;
// resKey(r, col, rate): the value a column sorts by.
export function resKey(r, col, rate) {
  switch (col) {
    case 'id': return r.id || '';
    case 'size': return r.size || 0;
    case 'events/min': return rate ? rate(r.id) ?? -1 : 0;
    case 'events total': return r.events || 0;
    case 'keys': case 'jobs': case 'detail': {
      const n = parseFloat(r.detail);
      return Number.isNaN(n) ? (r.detail || '') : n;
    }
    default: return '';
  }
}
// sortResources(rows, sort, rate): '' keeps the API's order.
export function sortResources(rows, sort, rate) {
  if (!sort) return rows;
  const desc = sort.startsWith('-'), col = sort.replace(/^-/, '');
  const key = new Map(rows.map((r) => [r, resKey(r, col, rate)]));
  return rows.slice().sort((a, b) => {
    const x = key.get(a), y = key.get(b);
    const c = typeof x === 'number' && typeof y === 'number' ? x - y : String(x).localeCompare(String(y), undefined, { numeric: true });
    return (desc ? -c : c) || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0);
  });
}
// nextSort(sort, col, firstDesc): a header click — the same column flips,
// another starts in its natural direction (numbers and times most first).
export const nextSort = (sort, col, firstDesc) => (sort === col ? `-${col}` : sort === `-${col}` ? col : firstDesc ? `-${col}` : col);
