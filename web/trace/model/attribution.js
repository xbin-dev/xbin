/**
 * trace/model/attribution.js — where a request's tokens went
 * (/vendor/trace/model/attribution.js, D355; kit revision 2). Pure.
 *
 *   attribute(call) → {total, groups, parts, cached, cachedUpTo, …}
 *
 * The provider counts a prompt's tokens as one number (`usage.in`); a part
 * entry's `tokens` is the source's estimate of its share, scaled so the
 * entries and `litTokens` add up to that number. When they do not (a source
 * that estimated without scaling), attribute scales them here and says so
 * (`scale` ≠ 1). Every per-part number is an estimate; the total, and the
 * cached tokens, are the provider's.
 *
 * The cached prefix: the provider read `usage.cached` tokens of the prompt
 * from its cache — always a prefix of the prompt it renders, whose order is
 * not the body's (model/order.js: the system prompt, the tools, the
 * conversation; revision 4 fixed walking the body's order, which marked a
 * chat request's tools — sent after the messages — as not cached). Walking
 * the entries in that order, those whose tokens end at or before that
 * count are cached (`mask[i]` 1, by body index; `order` the walk, `pos[i]`
 * an entry's place in it); `cachedUpTo` is the body index of the first that
 * is not (the recipe's length when all are), `cachedAt` its byte offset,
 * `cachedCount` how many are. Literal entries get the literals' tokens in
 * proportion to their bytes.
 */
import { GROUPS, groupOf } from './index.js';
import { utf8Len } from './sha256.js';
import { promptOrder } from './order.js';

/**
 * @param {object} call  a `call` answer with its whole recipe
 * @param {{top?: number}} [o]  how many parts to list (by tokens, largest first)
 */
export function attribute(call, o = {}) {
  const top = o.top ?? 50;
  const r = call?.request || {};
  const recipe = r.recipe || [];
  const total = call?.usage?.in ?? 0;
  const cached = call?.usage?.cached ?? null;
  let partTok = 0, litBytes = 0;
  for (const e of recipe) { if ('lit' in e) litBytes += utf8Len(e.lit); else partTok += e.tokens || 0; }
  const lit = r.litTokens || 0;
  const est = partTok + lit;
  const scale = total > 0 && est > 0 ? total / est : 1;
  const groups = new Map(GROUPS.map((g) => [g, { group: g, tokens: 0, parts: 0, bytes: 0, cached: 0 }]));
  const parts = new Map();
  let cum = 0, cachedUpTo = recipe.length, cachedAt = r.bodyLen ?? 0, cachedCount = 0;
  const litPerByte = litBytes > 0 ? (lit * scale) / litBytes : 0;
  const order = promptOrder(recipe), mask = new Uint8Array(recipe.length), pos = new Int32Array(recipe.length);
  for (let q = 0; q < order.length; q++) {
    const i = order[q];
    pos[i] = q;
    const e = recipe[i];
    const t = 'lit' in e ? utf8Len(e.lit) * litPerByte : (e.tokens || 0) * scale;
    const inCache = cached !== null && cum + t <= cached + 0.5 && (q === 0 || mask[order[q - 1]] === 1);
    if (inCache) { mask[i] = 1; cachedCount++; }
    if (!inCache && cachedUpTo === recipe.length && cached !== null) { cachedUpTo = (r.from || 0) + i; cachedAt = e.at; }
    cum += t;
    if ('lit' in e) continue;
    const g = groups.get(groupOf(e.kind)) || groups.get('other');
    g.tokens += t; g.parts++; g.bytes += e.len || 0;
    if (inCache) g.cached += t;
    let p = parts.get(e.h);
    if (!p) parts.set(e.h, (p = { h: e.h, kind: e.kind, group: groupOf(e.kind), tokens: 0, bytes: 0, count: 0, first: (r.from || 0) + i, cached: true }));
    p.tokens += t; p.bytes += e.len || 0; p.count++;
    if (!inCache) p.cached = false;
  }
  if (cached === null) cachedUpTo = -1;
  const g = [...groups.values()].filter((x) => x.parts > 0);
  for (const x of g) x.share = total > 0 ? x.tokens / total : 0;
  const all = [...parts.values()].sort((p, q) => q.tokens - p.tokens);
  for (const p of all) p.share = total > 0 ? p.tokens / total : 0;
  return {
    total, cached, lit: lit * scale, scale,
    estimated: true,
    cachedUpTo, cachedAt, cachedCount, order, mask, pos,
    groups: g,
    parts: all.slice(0, top),
    partCount: all.length,
    whole: !r.next && (r.from || 0) === 0,
  };
}

/** Tokens by group for every call of an index: {group: Float64Array(count)} — the stacks of the graph, from the g.* columns. */
export function groupColumns(calls) {
  const out = {};
  for (const g of GROUPS) out[g] = calls.column(`g.${g}`);
  return out;
}
