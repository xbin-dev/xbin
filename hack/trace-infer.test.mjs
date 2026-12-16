// hack/trace-infer.test.mjs — a harness's compaction read from two of its
// requests (web/trace/model/infer.js, D354), run by `make js-test`:
//   - not a compaction: a plain append, a system prompt edit, the last item
//     rewritten in place, another conversation's request;
//   - a compaction: a fold (items gone, a summary in their place), a
//     masking (results replaced by stubs), a sliding window (the oldest
//     items dropped) — with the contract's Compaction step;
//   - against synth's ground truth: on every pair of consecutive requests of
//     the main conversation, in the connector and the engine flavors, it
//     says "compacted" exactly where a compaction happened.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { inferCompaction, align } from '../web/trace/model/infer.js';
import { synth } from '../web/trace/model/synth.js';
import { validate } from '../web/trace/model/validate.js';
import { sha256Hex } from '../web/trace/model/sha256.js';

const h = (name) => sha256Hex(name);
/** A recipe from [kind, name, tokens] rows, literals between them. */
function recipe(rows) {
  const out = [{ lit: '{"input":[', at: 0 }];
  let at = 10;
  for (const [kind, name, tokens = 100] of rows) { out.push({ h: h(name), kind, at, len: 50, tokens }); at += 50; out.push({ lit: ',', at }); at++; }
  return out;
}
const call = (n, rows, extra = {}) => ({ n, recipe: recipe(rows), usage: { in: 9000, out: 10, cached: 0, reasoning: 0 }, at: 1767225600000 + n * 1000, run: 'sess', ...extra });
const SYS = [['harness.system', 'sys'], ['harness.tools', 'tools']];
const turn = (k) => [['msg.user', `u${k}`], ['msg.assistant', `a${k}`], ['msg.tool', `t${k}`]];

test('not a compaction: an append, a prompt edit, a tail rewritten, another conversation', () => {
  const a = call(1, [...SYS, ...turn(1), ...turn(2)]);
  const append = inferCompaction(a, call(2, [...SYS, ...turn(1), ...turn(2), ...turn(3)]));
  assert.deepEqual([append.compacted, append.appended, append.removed, append.why], [false, 3, 0, 'a plain append: 3 items added']);
  const edit = inferCompaction(a, call(2, [['harness.system', 'sys v2'], ['harness.tools', 'tools'], ...turn(1), ...turn(2), ...turn(3)]));
  assert.equal(edit.compacted, false);
  assert.ok(edit.fixedChanged && /the fixed parts changed/.test(edit.why));
  const tail = inferCompaction(a, call(2, [...SYS, ...turn(1), ['msg.user', 'u2'], ['msg.assistant', 'a2'], ['msg.tool', 't2 with a reminder'], ['msg.user', 'u3']]));
  assert.deepEqual([tail.compacted, tail.removed], [false, 1]);
  assert.match(tail.why, /rewritten in place/);
  const titler = inferCompaction(a, call(2, [['harness.system', 'Name this conversation'], ['msg.user', 'u1']]));
  assert.deepEqual([titler.compacted, titler.other, titler.step], [false, true, null], 'the titler\'s own request: another system prompt, no tools — though it carries the first message');
});

test('a compaction: folded into a summary, masked into stubs, the oldest dropped', () => {
  const before = call(7, [...SYS, ...turn(1), ...turn(2), ...turn(3), ...turn(4), ...turn(5)]);
  // Codex's: the history replaced by a summary item, the new turn after it
  const fold = inferCompaction(before, call(8, [...SYS, ['harness.item', 'summary of turns 1-4', 400], ...turn(5), ['msg.user', 'u6']]), { seq: 41, msgOf: (x) => (x === h('u1') ? 'm1' : '') });
  assert.equal(fold.compacted, true);
  assert.equal(fold.why, '12 items removed, 1 added');
  const s = fold.step;
  assert.deepEqual(validate('Step', s), []);
  assert.deepEqual([s.kind, s.reason, s.truth, s.seq, s.before, s.after, s.summary, s.summaryTokens, s.promptTokens], ['compaction', 'inferred', 'inferred', 41, 7, 8, h('summary of turns 1-4'), 400, 9000]);
  assert.deepEqual(s.folded, ['m1'], 'message ids where the caller knows them');
  // everything replaced: the new turn is what follows the person's last message
  const all = inferCompaction(before, call(8, [...SYS, ['msg.user', 'summary as a user message', 300], ['msg.user', 'u6']]));
  assert.deepEqual([all.compacted, all.removed, all.added, all.appended], [true, 15, 1, 1]);
  // masking: results replaced in place by stubs
  const mask = inferCompaction(before, call(8, [...SYS, ['msg.user', 'u1'], ['msg.assistant', 'a1'], ['msg.stub', 's1', 10], ['msg.user', 'u2'], ['msg.assistant', 'a2'], ['msg.stub', 's2', 10],
    ...turn(3), ...turn(4), ...turn(5)]));
  assert.deepEqual([mask.compacted, mask.masked, mask.why], [true, 2, '2 items removed, 2 added (2 results masked into stubs)']);
  assert.deepEqual(mask.step.stubs, [h('s1'), h('s2')]);
  assert.equal(mask.step.savedTokens, 180);
  assert.equal(mask.step.summary, null);
  // a sliding window: the oldest turns gone, nothing in their place
  const slide = inferCompaction(before, call(8, [...SYS, ...turn(3), ...turn(4), ...turn(5), ['msg.user', 'u6']]));
  assert.deepEqual([slide.compacted, slide.why], [true, '6 items removed, 0 added']);
});

test('align: anchors on unique items; a part that recurs is not matched far ahead', () => {
  assert.deepEqual(align(['a', 'b', 'c'], ['a', 'b', 'c', 'd']), [0, 1, 2]);
  assert.deepEqual(align(['a', 'x', 'b', 'x', 'c'], ['a', 's', 'b', 'x', 'c']), [0, -1, 2, 3, 4], 'the first x masked, the second kept');
  assert.deepEqual(align(['a', 'b'], ['c', 'd']), [-1, -1]);
  assert.deepEqual(align([], ['a']), []);
});

/** Every recipe entry of call n. */
function whole(s, n) {
  const c = s.sync.call({ n });
  let r = c.request.recipe, next = c.request.next;
  while (next != null) { const p = s.sync.call({ n, from: next }); r = r.concat(p.request.recipe); next = p.request.next; }
  return { n, recipe: r, usage: c.usage, at: c.at, run: c.run };
}

test('on synth: compacted exactly where a compaction happened, in both flavors', () => {
  for (const flavor of ['connector', 'engine']) {
    const s = synth({ seed: 3, calls: 400, flavor, budget: 12000 });
    const n = s.sync.head().totals.calls;
    const cmps = [];
    for (let f = 1; ;) { const p = s.sync.steps({ from: f, limit: 2000, kinds: ['compaction'] }); cmps.push(...p.items); if (p.next == null) break; f = p.next; }
    assert.ok(cmps.length >= 10, `${flavor}: ${cmps.length} compactions`);
    let prev = null, pairs = 0, found = 0;
    for (let i = 1; i <= n; i++) {
      const c = whole(s, i);
      const tools = c.recipe.filter((e) => e.kind === 'tool.def' || e.kind === 'harness.tools').length;
      if (tools < 12) continue; // the main conversation: every tool (not the titler, the summariser, a sub-run)
      if (prev) {
        const r = inferCompaction(prev, c);
        const truth = cmps.find((x) => x.before >= prev.n && x.after <= c.n && x.after > prev.n);
        assert.equal(r.compacted, !!truth, `${flavor} ${prev.n}→${c.n}: ${r.why}${truth ? ` (${truth.id}: ${truth.masked.length} masked, ${truth.folded.length} folded)` : ''}`);
        if (truth && !truth.folded.length) assert.equal(r.masked, truth.masked.length, `${flavor} ${truth.id}: the masked results counted`);
        if (r.step) assert.deepEqual(validate('Step', r.step), []);
        pairs++; if (r.compacted) found++;
      }
      prev = c;
    }
    assert.ok(pairs > 300 && found >= 10, `${flavor}: ${pairs} pairs, ${found} compactions`);
  }
});
