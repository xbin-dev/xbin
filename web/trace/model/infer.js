/**
 * trace/model/infer.js — a harness's compaction, read from its requests
 * (/vendor/trace/model/infer.js, D354): for a coding agent whose model
 * calls the workspace's LLM connector captured, xbind never sees the
 * harness compact — but two consecutive requests of one conversation show
 * it. The later one should hold the earlier one's items (its messages,
 * tool calls and results) in order, and append the new turn; items that
 * vanished, or were replaced in place, are a compaction ("31 items
 * removed, 1 added").
 *
 *   const r = inferCompaction(prev, next, { seq, msgOf });
 *   r.compacted   → true | false
 *   r.why         → "31 items removed, 1 added", "a plain append: 2 items added", …
 *   r.step        → the contract's Compaction step (reason `inferred`, truth `inferred`) or null
 *
 * `prev` and `next` are two calls of one conversation, in order, as
 * {n, recipe, usage?, at?, run?} (a Call's fields: `recipe` the whole
 * recipe, e.g. TrajModel.call's). What is not a compaction:
 *   - a plain append (the earlier items all kept, in order, new ones after);
 *   - a change of the fixed parts only — the system prompt, the tools, an
 *     instruction file — with the items kept (a prompt edit, a note);
 *   - the last item rewritten in place (a reminder moved off it);
 *   - two requests whose fixed parts share nothing (another system prompt,
 *     no tool in common): another conversation — a titler's, a
 *     summariser's own call, which may well carry the first message — not
 *     this one's. (A harness with no tools that writes its summary into its
 *     system prompt would read so too; coding agents carry tools.)
 * Pure: no DOM, no clock.
 */
import { PART_GROUP } from './shapes.js';

/** Part kinds that stay put from request to request: the system prompt's, the tools', instruction files'. */
const FIXED = new Set(['sys', 'instr', 'tools', 'summary']);
const fixed = (kind) => FIXED.has(PART_GROUP[kind] || 'other') && kind !== 'msg.reminder';

/** A recipe's part entries split into fixed parts and items, the same part's slices joined. */
function split(recipe) {
  const items = [], fix = [];
  let last = null;
  for (const e of recipe || []) {
    if (!e || 'lit' in e || !e.h || e.kind === 'msg.reminder') continue;
    if (last && last.h === e.h && (e.s || 0) > 0) { last.tokens += e.tokens || 0; continue; } // a slice continuing its part
    const x = { h: e.h, kind: e.kind, tokens: e.tokens || 0 };
    (fixed(e.kind) ? fix : items).push(x);
    last = x;
  }
  return { items, fix };
}

const plural = (n, one, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

/**
 * Which item of `b` each item of `a` is, in order (-1: gone) — a patience
 * alignment: the items found once in each are anchors (the longest run of
 * them in the same order), and between two anchors the rest are matched in
 * order within that gap only, so a part that recurs (the same tool output
 * twice) is never matched far ahead.
 * @param {string[]} a
 * @param {string[]} b
 * @returns {number[]}
 */
export function align(a, b) {
  const ca = new Map(), cb = new Map(), pb = new Map();
  for (const h of a) ca.set(h, (ca.get(h) || 0) + 1);
  b.forEach((h, i) => { cb.set(h, (cb.get(h) || 0) + 1); pb.set(h, i); });
  const pairs = [];
  a.forEach((h, i) => { if (ca.get(h) === 1 && cb.get(h) === 1) pairs.push([i, pb.get(h)]); });
  // the longest increasing run of B positions (patience sorting)
  const tails = [], prev = new Array(pairs.length).fill(-1);
  pairs.forEach(([, y], k) => {
    let lo = 0, hi = tails.length;
    while (lo < hi) { const mid = (lo + hi) >> 1; if (pairs[tails[mid]][1] < y) lo = mid + 1; else hi = mid; }
    if (lo > 0) prev[k] = tails[lo - 1];
    tails[lo] = k;
  });
  const anchors = [];
  for (let k = tails.length ? tails[tails.length - 1] : -1; k >= 0; k = prev[k]) anchors.unshift(pairs[k]);
  const out = new Array(a.length).fill(-1);
  let ai = -1, bi = -1;
  for (const [x, y] of [...anchors, [a.length, b.length]]) {
    let j = bi + 1;
    for (let i = ai + 1; i < x; i++) {
      for (let k = j; k < y; k++) if (b[k] === a[i]) { out[i] = k; j = k + 1; break; }
    }
    if (x < a.length) out[x] = y;
    ai = x; bi = y;
  }
  return out;
}

/**
 * @param {{n: number, recipe: object[], usage?: {in: number}, at?: number, ms?: number, run?: string}} prev
 * @param {{n: number, recipe: object[], usage?: {in: number}, at?: number, run?: string}} next
 * @param {{seq?: number, id?: string, msgOf?: function(string): string}} [opts]
 *   seq: the step's place in the caller's timeline (default 0: the caller numbers it);
 *   msgOf: a part's message id, when the caller knows it (Part.source.id) — for `masked` and `folded`
 * @returns {{compacted: boolean, why: string, removed: number, added: number, kept: number, appended: number,
 *   masked: number, fixedChanged: boolean, other: boolean, step: object|null}}
 */
export function inferCompaction(prev, next, opts = {}) {
  const A = split(prev.recipe), B = split(next.recipe);
  // keep A's items that B holds, in order
  const kept = align(A.items.map((x) => x.h), B.items.map((x) => x.h));
  const matchedB = new Set(kept.filter((k) => k >= 0));
  const lastKept = kept.reduce((m, k) => Math.max(m, k), -1);
  const removed = A.items.filter((_, i) => kept[i] < 0);
  let inserted = B.items.filter((x, i) => i < lastKept && !matchedB.has(i));
  let appended = B.items.filter((x, i) => i > lastKept && !matchedB.has(i));
  if (lastKept < 0 && B.items.length) {
    // nothing kept: the new turn is what follows the last message of the person's; the rest stands in for what went
    let u = B.items.length - 1;
    while (u > 0 && B.items[u].kind !== 'msg.user') u--;
    if (B.items[u]?.kind === 'msg.user' && u > 0) { inserted = B.items.slice(0, u); appended = B.items.slice(u); } else { inserted = []; appended = B.items.slice(); }
  }
  const fa = new Set(A.fix.map((x) => x.h)), fb = new Set(B.fix.map((x) => x.h));
  const fixedChanged = fa.size !== fb.size || [...fa].some((h) => !fb.has(h));
  const sharedFixed = [...fa].some((h) => fb.has(h));
  const keptN = A.items.length - removed.length;
  const base = { removed: removed.length, added: inserted.length, kept: keptN, appended: appended.length, masked: 0, fixedChanged, other: false, step: null };
  if (fa.size && !sharedFixed) {
    return { ...base, compacted: false, other: true, why: 'another conversation: the two requests share no system prompt and no tool' };
  }
  if (!removed.length) {
    const what = appended.length ? `a plain append: ${plural(appended.length, 'item')} added` : 'the same items';
    return { ...base, compacted: false, why: fixedChanged ? `${what}; the fixed parts changed (the system prompt, the tools or an instruction file), the items kept` : what };
  }
  if (removed.length === 1 && removed[0] === A.items.at(-1) && keptN === A.items.length - 1) {
    return { ...base, compacted: false, why: 'the last item was rewritten in place (a reminder moved): nothing removed before it' };
  }
  // a compaction: stubs stand for masked results, anything else inserted for what was folded
  const stubs = inserted.filter((x) => x.kind === 'msg.stub');
  const results = removed.filter((x) => x.kind === 'msg.tool');
  const masked = Math.min(stubs.length, results.length);
  const others = inserted.filter((x) => x.kind !== 'msg.stub');
  const newSummary = B.fix.find((x) => x.kind === 'sys.summary' && !fa.has(x.h));
  const summary = newSummary || (others.length === 1 ? others[0] : null);
  const msgOf = opts.msgOf || (() => '');
  const ids = (xs) => xs.map((x) => msgOf(x.h)).filter(Boolean);
  const maskedParts = results.slice(0, masked);
  const folded = removed.filter((x) => !maskedParts.includes(x));
  const saved = masked ? maskedParts.reduce((s, x) => s + x.tokens, 0) - stubs.slice(0, masked).reduce((s, x) => s + x.tokens, 0) : null;
  const why = `${plural(removed.length, 'item')} removed, ${inserted.length} added` +
    (masked ? ` (${plural(masked, 'result')} masked into stubs)` : '') + (fixedChanged ? '; the fixed parts changed with it' : '');
  const step = {
    seq: opts.seq ?? 0, at: next.at ?? 0, run: next.run || prev.run || '', kind: 'compaction', truth: 'inferred',
    id: opts.id || `inf-${next.n}`, step: '', reason: 'inferred', budget: null, budgetFrom: '', window: null, windowFrom: null,
    promptTokens: Number.isSafeInteger(prev.usage?.in) ? prev.usage.in : null, overheadTokens: null, tight: false,
    savedTokens: saved, summaryTokens: summary ? summary.tokens : null,
    masked: ids(maskedParts), folded: ids(folded), stubs: stubs.slice(0, masked).map((x) => x.h),
    summary: summary ? summary.h : null, summaryCall: 0, before: prev.n, after: next.n,
  };
  return { ...base, masked, compacted: true, why, step };
}
