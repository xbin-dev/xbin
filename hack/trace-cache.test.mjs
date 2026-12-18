// hack/trace-cache.test.mjs — the prompt cache, call by call
// (web/trace/model/cache.js, D366), run by `make js-test`:
//   - the terms on hand-built pairs of calls: cached, new input, what could
//     have been cached, a break (and its part) against a miss (and its
//     likely cause), the first call, a model change, cached not known;
//   - the ledger on the synthetic trajectory: the index's rows for every
//     call (no read), the drops it reads, the planted collapse a break at
//     the notes, the planted misses misses with their causes, the totals;
//   - caching off: a conversation that read nothing on almost every call.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { synth } from '../web/trace/model/synth.js';
import { CallIndex, INDEX_FIELDS } from '../web/trace/model/index.js';
import { CacheLedger, cacheVerdict, cumTokens, entryAt, firstChange, ledgerOf } from '../web/trace/model/cache.js';
import { firstChange as fromDetector } from '../web/trace/detect/cache-collapse.js';
import { T } from '../web/trace/detect/thresholds.js';

/** A call with a recipe of [hash, tokens] entries (a literal is a string), its usage, its purpose and model. */
function call(n, entries, usage, o = {}) {
  const recipe = entries.map((e) => (typeof e === 'string' ? { lit: e } : { h: e[0], kind: e[2] || 'msg.user', tokens: e[1], len: e[1] * 4, s: 0 }));
  const tokens = recipe.reduce((s, e) => s + (e.tokens || 0), 0);
  return { n, purpose: o.purpose || 'turn', model: o.model || 'm1', wire: 'chat', served: '', usage: { in: tokens, out: 10, reasoning: 0, ...usage }, request: { recipe, litTokens: 0 } };
}
const base = [['sys', 3000, 'sys.base'], ['notes', 200, 'sys.notes'], ['m1', 4000], ['m2', 4000]];

test('the terms: cached and new input, could have been cached, a break against a miss', () => {
  const a = call(1, base, { cached: 0 });
  const b = call(2, [...base, ['m3', 4000]], { cached: 11136 });
  const ok = cacheVerdict(a, b, { gap: 2000 });
  assert.deepEqual([ok.kind, ok.cached, ok.fresh, ok.could, ok.missed, ok.lost, ok.at], ['ok', 11136, 15200 - 11136, 11200, 0, 0, 4], 'the conversation grew: read about all it could');
  assert.equal(cacheVerdict(null, a).kind, 'first');
  // the provider read only the base prompt though nothing before changed: a miss, its cause not known
  const miss = cacheVerdict(a, call(2, [...base, ['m3', 4000]], { cached: 3072 }), { gap: 2000 });
  assert.deepEqual([miss.kind, miss.cause, miss.could, miss.missed], ['miss', 'unknown', 11200, 11200 - 3072]);
  assert.equal(cacheVerdict(a, call(2, [...base, ['m3', 4000]], { cached: 0 }), { gap: 9 * 60000 }).cause, 'gap', 'after a long gap: the gap is its likely cause');
  assert.equal(cacheVerdict(a, call(2, [...base, ['m3', 4000]], { cached: 0 }), { gap: 1000, off: true }).cause, 'off');
  assert.equal(cacheVerdict(a, { ...call(2, [...base, ['m3', 4000]], { cached: 0 }), wire: 'responses' }, { gap: 1000 }).cause, 'upstream');
  // the notes changed: everything after them is new by necessity — a break at the notes, not a miss
  const brk = cacheVerdict(a, call(2, [base[0], ['notes2', 210, 'sys.notes'], base[2], base[3], ['m3', 4000]], { cached: 3072 }));
  assert.deepEqual([brk.kind, brk.cause, brk.at, brk.part, brk.was, brk.partKind, brk.could, brk.lost], ['break', 'part', 1, 'notes2', 'notes', 'sys.notes', 3072, 8128], 'the provider read 72 tokens past the estimate (within the tolerance): could is what it read');
  assert.equal(cacheVerdict(a, call(2, [base[0], ['notes2', 210, 'sys.notes'], base[2], base[3]], { cached: 3072 }), { compacted: true }).cause, 'compaction');
  // an edit at the end of a long prompt (the last message's reminder) is how a conversation grows, not a break
  const tail = cacheVerdict(call(1, [...base, ['rem', 60, 'msg.reminder']], { cached: 0 }), call(2, [...base, ['m3', 4000]], { cached: 11136 }));
  assert.equal(tail.kind, 'ok');
  // a shortfall within the slack is the provider's block size
  assert.equal(cacheVerdict(a, call(2, [...base, ['m3', 4000]], { cached: 11200 - T.cacheSlack + 1 })).kind, 'ok');
  // the model changed: the cache is the model's own
  assert.deepEqual([cacheVerdict(a, call(2, [...base, ['m3', 4000]], { cached: 0 }, { model: 'm2' })).kind, cacheVerdict(a, call(2, base, { cached: 0 }, { model: 'm2' })).cause], ['break', 'model']);
  // not known: never zero
  const unk = cacheVerdict(a, call(2, [...base, ['m3', 4000]], { cached: null }));
  assert.deepEqual([unk.kind, unk.cached, unk.fresh], ['unknown', null, null]);
  assert.equal(cacheVerdict(a, call(2, base, { cached: 0 }, { purpose: 'title' })).kind, 'other', 'a titler\'s call is drawn, not judged');
});

test('tokens by entry: cumulative, scaled to the provider\'s count, literals by their bytes', () => {
  const c = call(1, [['a', 100], '{"x":', ['b', 300]], { in: 800 });
  c.request.litTokens = 0;
  const cum = cumTokens(c);
  assert.deepEqual([...cum], [0, 200, 200, 800], 'scaled by 2: the provider counted 800');
  assert.deepEqual([entryAt(cum, 0), entryAt(cum, 199), entryAt(cum, 200), entryAt(cum, 799), entryAt(cum, 800)], [0, 0, 2, 2, 3]);
  assert.equal(fromDetector, firstChange, 'cache-collapse.js still exports firstChange (revision 2), the model\'s own');
});

/** The synthetic trajectory's index, as the debugger reads it, and a whole-call reader that counts its reads. */
function world(opts) {
  const s = synth({ seed: 7, ...opts });
  const calls = new CallIndex();
  for (let from = 1; from;) { const p = s.sync.calls({ from, fields: INDEX_FIELDS.filter((f) => !f.startsWith('g.')) }); calls.add(p); from = p.next; }
  const reads = [];
  const whole = async (n) => {
    reads.push(n);
    let c = null, from = 0;
    do { const x = s.sync.call({ n, from }); if (!c) c = x; else c.request.recipe.push(...x.request.recipe); from = x.request.next; } while (from !== null && from !== undefined);
    return c;
  };
  return { s, calls, whole, reads };
}

test('the ledger on the synthetic trajectory: rows from the index, the drops read, the planted break and misses', async () => {
  const { s, calls, whole, reads } = world({ calls: 2000 });
  const L = new CacheLedger(calls, { read: whole });
  assert.equal(reads.length, 0, 'the rows read no recipe');
  const planted = s.planted.filter((p) => p.scenario === 'cacheMiss' || p.scenario === 'cacheCollapse');
  for (let n = 1; n <= calls.count; n++) {
    const r = L.row(n);
    assert.equal(r.fresh, calls.num('in', n) - calls.num('cached', n), `call ${n}: new input is in − cached`);
    if (r.kind === 'drop') assert.ok(planted.some((p) => p.call === n), `call ${n}: a drop the story did not plant`);
  }
  assert.ok(L.notable().every((v) => v.kind === 'drop' && !v.exact), 'before the reads: the drops, as the index guesses them');
  const sus = L.suspects();
  assert.deepEqual(sus, planted.map((p) => p.call).sort((a, b) => a - b), 'the drops are the planted collapse and misses (a compaction\'s break is named by the index)');
  let each = 0;
  await L.readSuspects(() => { each++; }).done;
  assert.equal(each, sus.length);
  assert.ok(reads.length <= 2 * sus.length, `two recipes a drop at most: ${reads.length} reads`);
  const cc = s.planted.find((p) => p.scenario === 'cacheCollapse');
  const vb = L.verdict(cc.call);
  assert.deepEqual([vb.kind, vb.cause, vb.part, vb.was, vb.partKind, vb.exact], ['break', 'part', cc.part, cc.prev, 'sys.notes', true]);
  for (const p of planted.filter((x) => x.scenario === 'cacheMiss')) {
    const v = L.verdict(p.call);
    assert.deepEqual([v.kind, v.cause, v.cached, v.prev], ['miss', p.cause, p.cached, p.prev], `the planted ${p.cause} miss at call ${p.call}`);
    assert.ok(Math.abs(v.could - p.could) <= 200, `could have been cached: ${v.could} (the recipes) and ${p.could} (the story's shared prefix)`);
  }
  // a compaction's break: named from the index, no read
  const cmp = [...Array(calls.count).keys()].map((i) => i + 1).find((n) => calls.flag(n, 'compacted') && L.row(n).kind === 'break');
  assert.ok(cmp && L.verdict(cmp).cause === 'compaction' && !L.verdict(cmp).exact);
  // the marks the graph draws: the misses and the break at a part, in call order (a compaction's break is the fold's)
  assert.deepEqual(L.notable().map((v) => [v.n, v.kind]), planted.map((p) => [p.call, p.scenario === 'cacheMiss' ? 'miss' : 'break']).sort((a, b) => a[0] - b[0]));
  const t = L.totals();
  const misses = planted.filter((x) => x.scenario === 'cacheMiss');
  assert.deepEqual([t.misses, t.breaks, t.drops, t.unread], [misses.length, 1, 0, 0]);
  assert.equal(t.fresh, t.in - t.cached, 'new input is in − cached over the trajectory');
  assert.ok(Math.abs(t.missed - misses.reduce((x, p) => x + (p.could - p.cached), 0)) <= 400, `missed ${t.missed}`);
});

test('the ledger: cached not known is never drawn as zero; caching off; a growing index', async () => {
  const { calls } = world({ calls: 300, captureFrom: 100 }); // calls before 100 reconstructed: their cached not known
  const L = new CacheLedger(calls);
  assert.deepEqual([L.row(50).kind, L.row(50).cached, L.row(50).fresh], ['unknown', null, null]);
  const t = L.totals();
  let known = 0, fresh = 0;
  for (let n = 1; n <= calls.count; n++) if (calls.num('cached', n) >= 0) { known++; fresh += calls.num('in', n) - calls.num('cached', n); }
  assert.deepEqual([t.known, t.fresh], [known, fresh], 'the totals count the calls whose cached is known, only');
  assert.ok(t.known < t.calls && t.cached !== null);
  const none = new CacheLedger(world({ calls: 40, captureFrom: 1000 }).calls).totals();
  assert.equal(none.cached, null, 'no count known: not known, not zero');
  // a provider that never read from its cache: every drop's likely cause is caching off
  const { calls: c2, whole } = world({ calls: 80, scenarios: [] });
  const zero = { ...c2, num: (k, n) => (k === 'cached' ? 0 : c2.num(k, n)), str: (k, n) => c2.str(k, n), ixOf: (k, n) => c2.ixOf(k, n), flag: (n, f) => c2.flag(n, f), count: c2.count };
  const Z = new CacheLedger(zero, { read: async (n) => { const c = await whole(n); return { ...c, usage: { ...c.usage, cached: 0 } }; } });
  const first = Z.suspects()[0];
  assert.ok(first, 'drops everywhere');
  assert.equal((await Z.read(first)).cause, 'off');
  // ledgerOf: one per store, in step with its growing index
  const store = { calls: new CallIndex(), src: { whole } };
  const l1 = ledgerOf(store);
  assert.equal(l1.n, 0);
  store.calls.add(synth({ seed: 7, calls: 80, scenarios: [] }).sync.calls({ from: 1, fields: INDEX_FIELDS.filter((f) => !f.startsWith('g.')) }));
  const l2 = ledgerOf(store);
  assert.ok(l2 === l1 && l2.n === 80, 'the same ledger, synced to the index');
});
