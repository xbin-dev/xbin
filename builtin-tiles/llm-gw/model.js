// model.js — what the LLM gateway's native view and card say, as pure
// functions of GET /overview, /config, /v1/models and /stats (API.md): no
// DOM, no calls. hack/tile-views.test.mjs pins them.

export const count = (n) => {
  const v = Math.round(Number(n) || 0);
  if (v < 10000) return String(v).replace(/\B(?=(\d{3})+(?!\d))/g, ',');
  for (const [at, u] of [[1e9, 'B'], [1e6, 'M'], [1e3, 'K']]) if (v >= at) return `${(v / at).toFixed(v / at < 100 ? 1 : 0).replace(/\.0$/, '')}${u}`;
  return String(v);
};
export const money = (c) => {
  const v = Number(c) || 0;
  return v > 0 && v < 0.01 ? 'under $0.01' : `$${v.toFixed(v >= 1000 ? 0 : 2).replace(/\B(?=(\d{3})+(?!\d))/g, ',')}`;
};
const n = (a, b, c) => `${a} ${a === '1' ? b : c}`;
export const requests = (x) => n(count(x), 'request', 'requests');

// today(o): the counters of the day (UTC, as they are kept), zeros for none.
export const today = (o) => (o?.days || []).find((d) => d.day === o.today) || { reqs: 0, tokIn: 0, tokOut: 0, cost: 0 };

// FIGURES: what the graph of days shows; the money only where something has
// a price.
export const FIGURES = {
  cost: { label: 'Cost', of: (d) => d.cost || 0, words: money },
  reqs: { label: 'Requests', of: (d) => d.reqs || 0, words: count },
  tokens: { label: 'Tokens', of: (d) => (d.tokIn || 0) + (d.tokOut || 0), words: count },
};
export const figures = (o) => Object.keys(FIGURES).filter((k) => k !== 'cost' || (o?.days || []).some((d) => d.cost));

// series(o, figure, days): the last days, a bar each, also the ones nothing
// was asked on: {points: [[label, value]], sum}.
export function series(o, figure, days = 14) {
  const f = FIGURES[figure] || FIGURES.reqs, by = new Map((o?.days || []).map((d) => [d.day, d]));
  const end = Date.parse(`${o?.today || '2026-01-01'}T00:00:00Z`), points = [];
  let sum = 0;
  for (let i = days - 1; i >= 0; i--) {
    const t = new Date(end - i * 86400000), v = f.of(by.get(t.toISOString().slice(0, 10)) || {});
    sum += v;
    points.push([String(t.getUTCDate()), Math.round(v * 1000) / 1000]);
  }
  return { points, sum: f.words(sum) };
}

// state(backend, errors): how a provider is: {ok, tone, icon, word}. errors:
// /v1/models' by backend, null while it isn't read.
export function state(b, errors) {
  if (!b.hasToken) return { ok: false, tone: 'warn', icon: 'key', word: 'No key' };
  const e = errors && errors[b.name];
  if (e) return { ok: false, tone: 'danger', icon: 'error', word: why(e) };
  if (b.last?.fail && b.last.fail > (b.last.ok || 0)) return { ok: false, tone: 'warn', icon: 'warning', word: 'Last call failed' };
  if (errors || b.last?.ok) return { ok: true, tone: 'ok', icon: 'check-circle', word: 'Up' };
  return { ok: true, tone: 'muted', icon: 'server', word: '' };
}
// why('GET https://…/models: 401 Unauthorized: …') → 'Refused the key'
export function why(e) {
  const s = String(e);
  if (/^no API token/.test(s)) return 'No key';
  const code = +(/: (\d{3})\b/.exec(s)?.[1] || 0);
  if (code === 401 || code === 403) return 'Refused the key';
  if (code === 404) return 'Not an API address';
  if (code === 429) return 'Over its limit';
  if (code >= 500) return `Its own error (${code})`;
  if (/no such host|lookup/.test(s)) return 'No such host';
  if (/refused|unreachable|timeout|dial|EOF/i.test(s)) return 'Doesn\'t answer';
  return code ? `Error ${code}` : 'Doesn\'t answer';
}

export const PROBLEMS = {
  unreachable: { title: 'Didn\'t answer', icon: 'network', tone: 'danger' },
  key: { title: 'Refused the key', icon: 'key', tone: 'danger' },
  quota: { title: 'Quota used up', icon: 'card', tone: 'danger' },
  rate: { title: 'Rate limited', icon: 'timer', tone: 'warn' },
  model: { title: 'No such model', icon: 'question', tone: 'warn' },
  request: { title: 'Request not taken', icon: 'warning', tone: 'warn' },
  provider: { title: 'Provider\'s own error', icon: 'error', tone: 'danger' },
};
export function problem(p) {
  const k = p.code === 'no_key' ? { title: 'No key', icon: 'key', tone: 'danger' } : PROBLEMS[p.kind] || PROBLEMS.request;
  return { ...k, id: `${p.kind}:${p.backend}:${p.model || ''}:${p.code || ''}`, where: [p.model, p.backend].filter(Boolean).join(', '), at: p.at,
    times: p.count > 1 ? `${count(p.count)} times` : '', code: p.code || (p.status ? String(p.status) : '') };
}

export const USES = { agent: 'Agents', chat: 'Chat', pipeline: 'Pipelines', vlm: 'Pictures', coding: 'Coding', summarizing: 'Summaries' };
export const use = (u) => USES[u] || u[0].toUpperCase() + u.slice(1);

// shortModel('openrouter/anthropic/claude') → 'claude': a model by its last
// name; the whole id stands wherever there is a line for it.
export const shortModel = (id) => String(id || '').split('/').pop();

// models(list, config, query): the models to show: the aliases, then each
// provider's: [{id, title, rows: [{id, alias, target, uses}]}].
export function models(list, cfg, query = '') {
  const words = query.toLowerCase().trim().split(/\s+/).filter(Boolean);
  const uses = {};
  for (const [u, m] of Object.entries(cfg?.preferred || {})) (uses[m] ||= []).push(use(u));
  const hit = (m) => words.every((w) => `${m.id} ${m.alias_of || ''} ${m.owned_by || ''}`.toLowerCase().includes(w));
  const groups = new Map();
  for (const m of list || []) {
    if (!hit(m)) continue;
    const g = m.alias_of ? '' : m.backend || (String(m.id).includes('/') ? String(m.id).split('/')[0] : 'default');
    if (!groups.has(g)) groups.set(g, []);
    groups.get(g).push({ id: m.id, name: !m.alias_of && g && String(m.id).startsWith(`${g}/`) ? m.id.slice(g.length + 1) : m.id, target: m.alias_of || '', uses: uses[m.id] || [] });
  }
  return [...groups].sort(([a], [b]) => (a === '' ? -1 : b === '' ? 1 : a.localeCompare(b))).map(([id, rows]) => ({ id: id || 'aliases', title: id || 'Aliases', rows }));
}

// callers(stats): who uses it, where partitioned tiles call: a tile's people
// together, its shared instance, and the viewer's own.
export function callers(stats) {
  const tot = (stats?.callerTotals || []).map((t) => ({ id: `all:${t.from}#${t.deployment || ''}`, tile: t.from, who: t.partitions === 1 ? 'One person' : `${t.partitions} people together`, ...pick(t) }));
  const own = (stats?.callers || []).map((r) => ({ id: `${r.from}#${r.deployment || ''}:${r.partitionId || r.partition}`, tile: r.from,
    who: r.partition === 'global' ? 'Shared' : String(r.partition).replace(/^user:/, ''), ...pick(r), last: r.last || 0, active: r.active || 0 }));
  return [...tot, ...own].sort((a, b) => b.reqs - a.reqs);
}
const pick = (r) => ({ reqs: r.reqs, tokens: (r.tokIn || 0) + (r.tokOut || 0), cost: r.cost || 0 });

// backendProblem({name, baseURL}, taken): why it can't be added ('' = it can).
export function backendProblem(b, taken = []) {
  if (b.name && !/^[a-z0-9][a-z0-9._-]*$/.test(b.name)) return { name: 'Small letters, digits, . _ -' };
  if (b.name && taken.includes(b.name)) return { name: 'There is one with this name' };
  if (b.baseURL && !/^https?:\/\/[^/\s]+/.test(b.baseURL)) return { baseURL: 'An address starts with https://' };
  return {};
}
