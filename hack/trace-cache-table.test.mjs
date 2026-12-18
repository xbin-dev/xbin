// hack/trace-cache-table.test.mjs — the real-model scenarios' cache table
// (hack/trace-cache-table.mjs, D366's terms by web/trace/model/cache.js), run
// by `make js-test`: on a hand-built trajectory, every call's row from the
// two recipes — the first call, none, a break at the notes, a miss, cached
// not known (null stays null), a call not judged — and a provider's count
// that is not consistent (cached > in) named as a problem.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mini } from './trace-mini.mjs';
import { cacheTable, tableMarkdown } from './trace-cache-table.mjs';

const parts = {
  sys: { kind: 'sys.base', text: 'S'.repeat(400) }, notes: { kind: 'sys.notes', text: 'N'.repeat(40) }, notes2: { kind: 'sys.notes', text: 'M'.repeat(40) },
  m1: { kind: 'msg.user', text: 'a'.repeat(400) }, m2: { kind: 'msg.asst', text: 'b'.repeat(400) }, m3: { kind: 'msg.user', text: 'c'.repeat(400) }, m4: { kind: 'msg.asst', text: 'd'.repeat(400) },
};
const sys = ['@sys', 4000], m1 = ['@m1', 4000], m2 = ['@m2', 4000], m3 = ['@m3', 4000], m4 = ['@m4', 4000];

test('every call of a conversation: in, cached, new input, could have been cached, the verdict', async () => {
  const t = await cacheTable(mini({ parts, calls: [
    { in: 8200, cached: 0, recipe: [sys, ['@notes', 200], m1] },
    { in: 12200, cached: 8192, recipe: [sys, ['@notes', 200], m1, m2] },
    { in: 16200, cached: 4096, recipe: [sys, ['@notes2', 200], m1, m2, m3] },
    { in: 20200, cached: 0, recipe: [sys, ['@notes2', 200], m1, m2, m3, m4] },
    { in: 20200, cached: null, recipe: [sys, ['@notes2', 200], m1, m2, m3, m4] },
    { in: 300, cached: 0, purpose: 'title', recipe: [m1] },
  ] }));
  assert.deepEqual(t.problems, []);
  assert.deepEqual(t.rows.map((r) => r.verdict), ['first', 'ok', 'break', 'miss', 'unknown', 'other']);
  const [first, ok, brk, miss, unk, other] = t.rows;
  assert.deepEqual([first.in, first.cached, first.fresh, first.could], [8200, 0, 8200, null]);
  assert.deepEqual([ok.cached, ok.fresh, ok.could, ok.words], [8192, 12200 - 8192, 8200, 'none']);
  // the provider read 4,096, 96 past the estimated 4,000 before the notes (within the tolerance): could is never below cached (D366)
  assert.deepEqual([brk.cause, brk.partKind, brk.could, brk.words], ['part', 'sys.notes', 4096, 'break (at entry 3, sys.notes)']);
  assert.equal(miss.words, 'miss (likely cause: unknown)');
  assert.equal(miss.could, 16200);
  assert.deepEqual([unk.cached, unk.fresh, unk.words], [null, null, 'not known (no cached count)'], 'not known stays null');
  assert.deepEqual([other.could, other.words], [null, 'not judged (title)']);
  assert.ok(t.rows.every((r) => r.exact), 'every verdict from the recipes');
  const md = tableMarkdown(t);
  assert.match(md, /^\| # \| Purpose \| Model \| In \| Cached \| New input \| Could have been cached \| Gap \(s\) \| Verdict \|/);
  assert.match(md, /\| 5 \| turn \| gpt-5\.1 \| 20200 \| — \| — \| 20200 \| 8\.0 \| not known/);
  assert.match(md, /Every row is consistent/);
});

test('a provider count that is not consistent is named', async () => {
  const t = await cacheTable(mini({ parts, calls: [
    { in: 8200, cached: 0, recipe: [sys, ['@notes', 200], m1] },
    { in: 12200, cached: 13000, recipe: [sys, ['@notes', 200], m1, m2] },
  ] }));
  assert.equal(t.problems.length, 1);
  assert.match(t.problems[0], /^call 2: cached 13000 > in 12200/);
  assert.match(tableMarkdown(t), /Inconsistent rows:\n- call 2: cached 13000 > in 12200/);
});

// run1 (2026-12-18, a real provider): a change at the end of the messages,
// and the provider read 93% of the prompt — the tool list, after the
// messages in the body, is read before them. The kit now reads a request in
// its provider's order, bounded by the provider's count (2de648658): no
// break is judged and "could have been cached" covers what was read, so the
// table has no row to warn about. (The note stays for a provider that reads
// in yet another order.)
test('a provider that read past the body\'s order: the verdict follows the provider, no note', async () => {
  const t = await cacheTable(mini({ parts, calls: [
    { in: 12200, cached: 0, recipe: [sys, m1, ['@notes', 200], m2] },
    { in: 12200, cached: 11500, recipe: [sys, m1, ['@notes2', 200], m2] },
  ] }));
  assert.deepEqual(t.problems, []);
  assert.deepEqual(t.notes, []);
  assert.deepEqual([t.rows[1].verdict, t.rows[1].could >= t.rows[1].cached], ['ok', true]);
});

test('a trajectory with no calls is an empty table', async () => {
  const t = await cacheTable(mini({ parts, calls: [] }));
  assert.deepEqual([t.rows, t.problems], [[], []]);
});
