// hack/trace-cache-real.test.mjs — the prompt cache's verdicts on a real
// conversation's numbers (sdk/acp/testdata/trace/cache-s37.json: the
// real-model run of 2026-12-18, scenario 37, DeepSeek over the chat wire —
// numbers and part kinds only, none of its text), run by `make js-test`:
//   - the fixture reproduces what the ledger first said, walking the body's
//     order (call 7 "a break at msg.reminder, 6,058 could have been cached"
//     while the provider read 21,184; calls 5–6 "could" below "cached");
//   - read in the provider's order (model/order.js: the system prompt, the
//     tools, the conversation), call 7 is none, calls 5–6 are consistent,
//     calls 2–3 are the true breaks at the coordination section;
//   - "could" is never below "cached", and a change the provider read past
//     is no break: the estimate says it was contradicted;
//   - which entries the cached count covers (attribution.js) walks the
//     same order: the tools, sent after the messages, are cached.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { CacheLedger, cacheVerdict, firstChange, cumTokens } from '../web/trace/model/cache.js';
import { promptOrder, regionOf } from '../web/trace/model/order.js';
import { attribute } from '../web/trace/model/attribution.js';
import { T } from '../web/trace/detect/thresholds.js';

const FX = JSON.parse(readFileSync(new URL('../sdk/acp/testdata/trace/cache-s37.json', import.meta.url), 'utf8'));
/** A fixture call as a whole `call` answer: entries with their hashes (the placeholder ids), kinds, tokens and offsets. */
function whole(c) {
  let at = 0;
  const recipe = c.recipe.map((e) => {
    const x = typeof e === 'string' ? { lit: e, at } : { h: e[0], kind: e[1], tokens: e[2], len: e[2] * 4, s: 0, at };
    at += typeof e === 'string' ? e.length : e[2] * 4;
    return x;
  });
  return { n: c.n, run: c.run, purpose: c.purpose, model: c.model, wire: c.wire, served: '', at: c.at, ms: c.ms, usage: { ...c.usage, out: 100, reasoning: 0 },
    request: { recipe, litTokens: 0, from: 0, next: null, bodyLen: at } };
}
const CALLS = FX.calls.map(whole);
const byN = new Map(CALLS.map((c) => [c.n, c]));
const prevOf = (n) => [...CALLS].reverse().find((c) => c.n < n && c.run === byN.get(n).run) || null;
const gapOf = (n) => { const p = prevOf(n); return p ? byN.get(n).at - (p.at + p.ms) : null; };
const verdict = (n, c = byN.get(n)) => cacheVerdict(prevOf(n), c, { gap: gapOf(n) });

test('the fixture reproduces the body-order verdicts the ledger first gave on the real conversation', () => {
  for (const [n, [, could]] of Object.entries(FX.wrong)) {
    const c = byN.get(Number(n)), ch = firstChange(prevOf(c.n).request.recipe, c.request.recipe);
    assert.ok(Math.abs(cumTokens(c)[ch.at] - could) <= 10, `call ${n}: in the body's order the prefix was cut at ${cumTokens(c)[ch.at]} tokens (the table: ${could})`);
  }
  const c7 = byN.get(7), ch = firstChange(prevOf(7).request.recipe, c7.request.recipe);
  assert.deepEqual([ch.at, ch.a.kind, cumTokens(c7)[ch.at]], [24, 'msg.reminder', 6058], 'the body\'s order: call 3\'s reminder, entry 24, 6,058 tokens before it');
  assert.ok(c7.usage.cached > cumTokens(c7)[ch.at] * 3, 'while the provider read 21,184 of them');
});

test('in the provider\'s order: call 7 is none, calls 5–6 consistent, calls 2–3 the breaks at the coordination section', () => {
  const v = Object.fromEntries(CALLS.map((c) => [c.n, verdict(c.n)]));
  assert.deepEqual([v[1].kind, v[4].kind], ['first', 'first']);
  assert.equal(v[7].kind, 'ok', `call 7: ${JSON.stringify(v[7])}`);
  assert.ok(v[7].could >= v[7].cached && v[7].could <= v[7].cached + T.cacheSlack, `call 7 could have read ${v[7].could}: about what it read (${v[7].cached})`);
  assert.equal(v[7].estimate, '', 'the estimate agrees with the provider\'s count');
  for (const n of [5, 6]) {
    assert.equal(v[n].kind, 'ok', `call ${n}`);
    assert.ok(v[n].could >= v[n].cached, `call ${n}: could ${v[n].could} ≥ cached ${v[n].cached}`);
  }
  for (const n of [2, 3]) {
    assert.deepEqual([v[n].kind, v[n].cause, v[n].partKind, v[n].at], ['break', 'part', 'sys.coord', 5], `call ${n}: the coordination section changed`);
    assert.ok(v[n].cached <= v[n].could && v[n].could - v[n].cached < T.cacheSlack, `call ${n}: the provider read up to the change (${v[n].cached} of ${v[n].could})`);
    assert.ok(v[n].lost > 15000, `call ${n}: the tools and the conversation after it sent again in full (${Math.round(v[n].lost)})`);
  }
  for (const c of CALLS) assert.ok(v[c.n].could >= (v[c.n].cached ?? 0) || v[c.n].kind === 'first', `call ${c.n}: could is never below cached`);
});

test('the provider\'s count bounds the verdict: a change it read past is no break, and says so', () => {
  // call 2 as a provider that renders the tools before the system prompt would have read it: past the changed coordination section
  const c2 = byN.get(2);
  const v = verdict(2, { ...c2, usage: { ...c2.usage, cached: 19968 } });
  assert.deepEqual([v.kind, v.estimate, v.part, v.at], ['ok', 'contradicted', null, -1], JSON.stringify(v));
  assert.equal(v.could, 19968, 'what was read could be read');
  // within the tolerance it stands: the provider read a block past the estimated change
  const w = verdict(2, { ...c2, usage: { ...c2.usage, cached: 4852 + 256 } });
  assert.deepEqual([w.kind, w.estimate, w.could], ['break', '', 4852 + 256]);
});

test('which entries the cached count covers walks the provider\'s order: the tools, sent after the messages, are cached', () => {
  const c7 = byN.get(7), at = attribute(c7);
  const r = c7.request.recipe;
  const tools = r.map((e, i) => [e, i]).filter(([e]) => e.kind === 'tool.def');
  assert.ok(tools.length && tools.every(([, i]) => at.mask[i] === 1), 'every tool definition is in the cached prefix');
  assert.ok(r.every((e, i) => e.kind !== 'sys.coord' || at.mask[i] === 1), 'and the system prompt');
  const last = r.findIndex((e) => e.h === 'A.rem7');
  assert.equal(at.mask[last], 0, 'the last message\'s reminder is new input');
  assert.equal(r[at.cachedUpTo].h, 'A.tool6', `the provider's 21,184 end 47 tokens short of call 3's last tool result's end (its blocks): the cache ends there (entry ${at.cachedUpTo})`);
  // the order itself: system, tools, conversation, each in the body's order, a literal with the part after it
  const order = [...promptOrder(r)];
  const reg = order.map((i) => (r[i].h ? regionOf(r[i].kind) : null)).filter((x) => x !== null);
  assert.deepEqual(reg, [...reg].sort((a, b) => a - b), 'regions in order');
  assert.equal(order.length, r.length);
});

test('the ledger on the real conversation: two breaks at the coordination section, nothing else', async () => {
  const col = (k, n) => byN.get(n)?.[k];
  const idx = { count: CALLS.length, num: (k, n) => (k === 'in' || k === 'cached' ? byN.get(n).usage[k] ?? -1 : typeof col(k, n) === 'number' ? col(k, n) : -1),
    str: (k, n) => String(col(k, n) ?? ''), ixOf: (k, n) => col(k, n) ?? '', flag: () => false };
  const L = new CacheLedger(idx, { read: async (n) => byN.get(n) });
  for (const c of CALLS) await L.read(c.n);
  const t = L.totals();
  assert.deepEqual([t.breaks, t.misses], [2, 0]);
  assert.deepEqual(L.notable().map((v) => [v.n, v.kind, v.partKind]), [[2, 'break', 'sys.coord'], [3, 'break', 'sys.coord']]);
});
