// hack/agent-template-compacted.test.mjs — a compaction's figures and its
// undo (builtin-templates/agent/model/compacted.js, model/session.js
// undoCompaction, compacted-line.js, native/compacted.js): what the line
// says and offers in each state, that an undo brings the dimmed turns back
// without a reload, and both native views' line, in an app of today and one
// without a button in a notice. The pages' own are test/ws-compacted.mjs and
// test/compacted.mjs (make agent-ui-check).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { installHooks } from './xbn/hooks.mjs';
import { app, BEFORE, run, seedOf, all, find, sent } from './agent-template-ws-run.mjs';
import { SCENES as TALK } from '../builtin-templates/agent/test/compacted-seeds.mjs';
import { runNative } from './xbn/node.mjs';
import { PHONE as TPHONE } from './agent-template-native-caps.mjs';

installHooks();
globalThis.window ??= globalThis;
const C = await import('../builtin-templates/agent/model/compacted.js');
const { Session } = await import('../builtin-templates/agent/model/session.js');
const R = await import('../builtin-templates/agent/model/rules.js');
const W = await import('../builtin-templates/agent/ws/words.js');
const TPL = new URL('../builtin-templates/agent/', import.meta.url).pathname;

const D = { messages: 12, promptTokens: 41213, afterTokens: 14102, reason: 'idle', idleMs: 9 * 3600e3, summaryId: 3 };

test('the figures: both sides of it, exact in the tip; an old step has none; undone, the other way', () => {
  assert.deepEqual([0, 980, 1000, 1249, 41249, 99949, 99950, 984900, 1048000, 12e6].map(C.amount), ['0', '980', '1k', '1.2k', '41.2k', '99.9k', '100k', '985k', '1.05M', '12M'], 'as the backend writes them (TestAmountWords)');
  assert.deepEqual(C.tokensOf(D), { text: '41.2k tokens → 14.1k tokens', tip: 'The context: 41,213 tokens before, 14,102 after' });
  assert.equal(C.tokensOf({ messages: 12, promptTokens: 41213 }), null, 'a step from before');
  assert.equal(C.tokensOf({ masked: 2, promptTokens: 41213, afterTokens: 30000 }), null, 'one that only masked folded nothing');
  const un = { ...D, undone: { at: 1, step: 9, promptTokens: 15000, afterTokens: 42200 } };
  assert.equal(C.tokensOf(un).text, '15k tokens → 42.2k tokens');
  assert.equal(W.compactedLine(un), 'The summary of earlier turns was undone');
  assert.equal(W.compactedNext(un), '');
  assert.equal(W.compactedFrom({ ...un, reason: 'budget', budgetFrom: 'x' }), '');
  assert.equal(R.compactionWords(un), 'the summary of 12 message(s) was undone');
  // what was in use is said once: beside the line where the step has both sides
  assert.equal(R.compactionWords({ ...D, reason: 'budget', budget: 40000 }), 'compacted 12 message(s) into the summary, when the conversation reached its context budget (budget 40k)');
  for (const s of [C.UNDO.label, C.UNDO.tip, C.UNDO.queued, C.UNDO.undone, C.tokensOf(D).text, C.tokensOf(D).tip]) assert.ok(!s.includes('·'), s);
});

// a Session over a fake backend: views are what GET /view answers; posts what was sent
function sessionOf(views, answer = () => ({ ok: 'true' })) {
  const posts = [];
  globalThis.xbin = { self: 'apps/agent', fetch: async (u, o = {}) => {
    const m = /\/runs\/(\d+)\/(view|compact)/.exec(u);
    if (m[2] === 'view') {
      const q = new URL(u, 'http://x').searchParams, v = JSON.parse(JSON.stringify(views[m[1]])), keep = q.get('compacted') === '1';
      const shown = v.messages.filter((x) => keep || !x.compacted), upto = q.has('before') ? shown.filter((x) => x.seq < +q.get('before')) : shown;
      const from = Math.max(0, upto.length - (+q.get('limit') || 1e9));
      Object.assign(v, { messages: upto.slice(from), hasOlder: from > 0, nextBefore: (upto[from] || {}).seq });
      if (q.get('part') === 'transcript') { delete v.run; delete v.undo; }
      return new Response(JSON.stringify(v));
    }
    posts.push(JSON.parse(o.body));
    const a = answer(posts.length);
    return new Response(JSON.stringify(a), { status: a.status || 200 });
  } };
  globalThis.fetch = globalThis.xbin.fetch;
  const s = new Session('/api/apps/agent', { frame: (f) => f() }, { page: 10, compacted: true });
  s.live.follow = s.live.close = () => {};
  return { s, posts };
}
const view = (n, folded, extra = {}) => ({ run: { id: 1, status: 'idle' }, access: 'owner', cursor: 'g.1', links: [], queued: [], summaries: [{ step: 7, id: 3, text: 'S' }],
  messages: Array.from({ length: n }, (_, i) => ({ id: i + 1, seq: i + 1, role: i % 2 ? 'assistant' : 'user', content: `m${i + 1}`, created: 100 + i, ...(i < folded ? { compacted: true } : {}) })),
  steps: [{ id: 7, runId: 1, seq: 1, kind: 'compaction', detail: JSON.stringify(D), created: 100 + folded }], undo: { step: 7, ok: true, tokens: 42200, limit: 60000 }, ...extra });
const settle = () => new Promise((r) => setTimeout(r, 20));

test('what the line offers: Undo on the newest, disabled with why, queued, nothing on an older one, a sub-agent\'s or for a reader', async () => {
  const { s } = sessionOf({ 1: view(8, 4) });
  await s.select(1);
  const of = (step = 7, d = D) => C.undoOf(s, 1, step, d), v = s.views.get(1);
  assert.deepEqual(of(), { state: 'can', tip: 'The agent works from the whole conversation again (42.2k tokens)', err: '' });
  assert.equal(of(5), null, 'not the newest');
  assert.equal(of(7, { ...D, undone: {} }), null, 'undone');
  const key = C.undoKey(s, 1);
  v.undo = { step: 7, ok: false, why: 'The whole conversation would be 85.1k tokens, and its context budget is 60k.', tokens: 85100, limit: 60000 };
  assert.deepEqual(of(), { state: 'cannot', tip: v.undo.why, err: '' });
  assert.notEqual(C.undoKey(s, 1), key, 'a kept row is drawn again');
  v.undo = { step: 7, ok: true, tokens: 1, queued: true };
  assert.equal(of().state, 'queued');
  v.access = 'viewer';
  assert.equal(of(), null, 'who may only read');
  v.access = 'owner'; s.sel = 2;
  assert.equal(of(), null, 'the open conversation\'s alone');
});

test('undone: asked once, the turns whole again without a reload, whatever the page holds', async () => {
  const views = { 1: view(30, 24) };
  const { s, posts } = sessionOf(views);
  await s.select(1);
  assert.equal(s.views.get(1).messages.length, 10);
  assert.ok(s.blocks(1).some((b) => b.summarised));
  await Promise.all([s.undoCompaction(1, 7), s.undoCompaction(1, '7')]); // a double tap
  assert.deepEqual(posts, [{ undo: 7 }]);
  // what the backend sends: its own step, the state, and a resync
  views[1] = view(30, 0, { undo: undefined, summaries: [], steps: [{ id: 7, runId: 1, seq: 1, kind: 'compaction', created: 124, detail: JSON.stringify({ ...D, undone: { promptTokens: 15000, afterTokens: 42200 } }) },
    { id: 8, runId: 1, seq: 2, kind: 'compaction_undo', detail: '{"step":7}', created: 131 }] });
  s.apply({ type: 'step', run: 1, data: views[1].steps[1] });
  s.apply({ type: 'undo', run: 1, data: { undo: null } });
  s.apply({ type: 'resync', run: 1 });
  await settle();
  const v = s.views.get(1), blocks = s.blocks(1);
  assert.ok(!blocks.some((b) => b.summarised), 'none dimmed');
  assert.equal(v.messages.length, 10, 'what was held is held');
  assert.equal(v.undo, null);
  assert.deepEqual(blocks.filter((b) => b.k === 'step').map((b) => [b.kind, !!b.detail.undone]), [['compaction', true]], 'its line says it; the undo\'s own step is not drawn');
});

test('a page that leaves folded turns out has them back, a page of them, with the rest above', async () => {
  const views = { 1: view(60, 54) };
  const { s } = sessionOf(views);
  s.keepCompacted = false; s.shownMsg = (m) => m.role !== 'system' && !m.compacted;
  await s.select(1);
  assert.equal(s.views.get(1).messages.length, 6);
  views[1] = view(60, 0, { undo: undefined });
  s.apply({ type: 'undo', run: 1, data: { undo: null } });
  s.apply({ type: 'resync', run: 1 });
  await settle();
  const v = s.views.get(1);
  assert.deepEqual([v.messages.length, v.messages[0].seq, v.hasOlder], [10, 51, true]);
});

test('the provider\'s own figure, once it is known: the held step says it, with no page read again', async () => {
  const { s } = sessionOf({ 1: view(8, 4) });
  await s.select(1);
  const f = globalThis.xbin.fetch;
  let reads = 0;
  globalThis.xbin.fetch = globalThis.fetch = (...x) => { reads++; return f(...x); };
  const before = s.blocks(1).find((b) => b.k === 'step');
  s.apply({ type: 'step', run: 1, data: { ...s.views.get(1).steps[0], detail: JSON.stringify({ ...D, afterTokens: 13900 }) } });
  await settle();
  const after = s.blocks(1).find((b) => b.k === 'step');
  assert.deepEqual([C.tokensOf(before.detail).text, C.tokensOf(after.detail).text, s.views.get(1).steps.length, reads], ['41.2k tokens → 14.1k tokens', '41.2k tokens → 13.9k tokens', 1, 0]);
});

test('a second press on a line not drawn again yet asks nothing: the event first, the answer first, queued', async () => {
  // (whatever came last, the button the person pressed is still on the screen: the call is made again before any redraw)
  const undone = { type: 'undo', run: 1, data: { undo: null } };
  for (const [name, answer, event, order] of [['the event, then the answer', { ok: 'true', undone: 'true' }, undone, 'event'], ['the answer, then the event', { ok: 'true', undone: 'true' }, undone, 'answer'],
    ['queued, the event first', { status: 202, ok: 'true', queued: 'true' }, { type: 'undo', run: 1, data: { undo: { step: 7, ok: true, tokens: 1, queued: true } } }, 'event'],
    ['queued, the answer first', { status: 202, ok: 'true', queued: 'true' }, null, 'answer']]) {
    let s;
    const x = sessionOf({ 1: view(8, 4) }, () => { if (order === 'event') s.apply(event); return answer; });
    s = x.s;
    await s.select(1);
    await s.undoCompaction(1, 7);
    await s.undoCompaction(1, 7);
    if (order === 'answer' && event) s.apply(event);
    await s.undoCompaction(1, 7);
    assert.deepEqual(x.posts, [{ undo: 7 }], name);
  }
  // nor what the view doesn't offer: another step, one that doesn't fit
  const { s, posts } = sessionOf({ 1: view(8, 4, { undo: { step: 7, ok: false, why: 'x', tokens: 9 } }) });
  await s.select(1);
  await s.undoCompaction(1, 7);
  await s.undoCompaction(1, 5);
  assert.deepEqual(posts, []);
});

test('refused, or queued: the line says it', async () => {
  const views = { 1: view(8, 4) };
  let a = { status: 409, error: 'Earlier turns were summarised again since. Undo that first.', code: 'newer' };
  const { s } = sessionOf(views, () => a);
  await s.select(1);
  await s.undoCompaction(1, 7);
  assert.equal(C.undoOf(s, 1, 7, D).err, a.error);
  a = { status: 202, ok: 'true', queued: 'true' };
  await s.undoCompaction(1, 7);
  assert.equal(C.undoOf(s, 1, 7, D).state, 'queued');
  s.apply({ type: 'undo', run: 1, data: { undo: { step: 9, ok: true, tokens: 1 } } });
  assert.equal(C.undoOf(s, 1, 7, D), null, 'a newer one stands on it');
  assert.equal(C.undoOf(s, 1, 9, D).state, 'can');
});

// ---- the native views -----------------------------------------------------------------------

const none = { requests: [], agents: [], briefs: [], plan: [], refusals: [] };
const ws = (name, steps = [], o) => run(seedOf({ cards: { 1: none }, views: { 1: TALK[name]() }, ...(TALK[name].seed || {}) }), steps, o);
const BTN = { t: 'button', p: { label: 'Undo' } };

// under(tree): the compaction's words, then the line under them: its figures, its button, and the words under that
const under = (r) => {
  const t = find(r.tree, { t: 'transcript' }), i = t.c.findIndex((n) => /summar/i.test(n.p.text || n.p.title || '') && ['step', 'toolcard'].includes(n.t)), row = t.c[i + 1], next = t.c[i + 2];
  return { said: t.c[i].p.text || t.c[i].p.title, row: row.t, axis: row.p.axis, line: (row.c || []).map((n) => [n.t, n.p.text || n.p.label]), btn: all(row, BTN)[0] || null, words: next && next.t === 'text' ? next.p.text : '' };
};

test('the workspace agent\'s native view: the figures and Undo in one line under the words; a tap undoes it; not now, with why; queued', async () => {
  const r = await ws('idle', [{ snapshot: 'before' }, { tap: BTN }, { wait: 200 }]);
  const at = under({ tree: r.snapshots.before });
  assert.deepEqual([at.said, at.row, at.axis, at.line, at.words], ['Earlier turns were summarised after 9 hours without activity', 'stack', 'h', [['text', '41.2k tokens → 14.1k tokens'], ['button', 'Undo']], '']);
  assert.deepEqual([at.btn.p.icon, at.btn.p.size, at.btn.p.style, !!at.btn.p.disabled], ['undo', 's', 'plain', false]);
  assert.deepEqual(JSON.parse(sent(r, 'POST', /\/runs\/1\/compact$/)[0].body), { undo: 5 });
  const after = under(r);
  assert.deepEqual([after.said, after.line], ['The summary of earlier turns was undone', [['text', '14.1k tokens → 41.2k tokens']]], 'the figures where they were');
  assert.equal(all(r.tree.root, { p: { muted: true } }).length, 0, 'nothing dimmed');
  assert.ok(all(r.snapshots.before.root, { p: { muted: true } }).length > 0);
  assert.equal(all(r.snapshots.before.root, { t: 'notice' }).length, 0, 'no box');

  const not = under(await ws('cannot'));
  assert.deepEqual([not.said, not.line[0][1], not.btn.p.disabled, not.words], ['Earlier turns were summarised when the conversation reached its context budget', '85.1k tokens → 14.1k tokens', true,
    'The whole conversation would be 86.2k tokens, and its context budget is 60k.']);

  const q = under(await ws('queued'));
  assert.deepEqual([q.line, q.words], [[['text', '41.2k tokens → 14.1k tokens']], 'Will be undone when the turn ends']);
});

test('one that can\'t be undone has its figures in the same place; an old step says what it said', async () => {
  const v = TALK.idle(), t = v.steps[0].created, d = JSON.parse(v.steps[0].detail);
  v.steps.push({ ...v.steps[0], id: 9, created: t + 1, detail: JSON.stringify({ ...d, promptTokens: 30000, afterTokens: 12000 }) });
  v.undo = { step: 9, ok: true, tokens: 31000 };
  const r = await run(seedOf({ cards: { 1: none }, views: { 1: v } }));
  const lines = all(r.tree.root, { t: 'stack', in: { t: 'transcript' } }).map((s) => s.c.map((n) => n.p.text || n.p.label));
  assert.deepEqual(lines, [['41.2k tokens → 14.1k tokens'], ['30k tokens → 12k tokens', 'Undo']]);
  const old = await ws('old');
  assert.ok(find(old.tree, { t: 'step', p: { text: 'Earlier turns were summarised when the conversation reached its context budget (985k / 985k)' } }) && !find(old.tree, { t: 'stack', in: { t: 'transcript' } }));
});

test('an app whose buttons have no small size has the figures in the line, and nothing it can\'t draw', async () => {
  const caps = JSON.parse(JSON.stringify(BEFORE));
  caps.prims.button = 2;
  const r = await ws('idle', [], { caps });
  assert.ok(find(r.tree, { t: 'step', p: { text: 'Earlier turns were summarised after 9 hours without activity (41.2k tokens → 14.1k tokens)' } }));
  assert.equal(find(r.tree, BTN), null);
});

test('the template\'s native view: the same under its line, one that stands alone and one in the middle of the work', async () => {
  const chat = async (v, steps) => {
    const run = { id: 1, title: 'Late orders', status: 'idle', parentId: 0, rootId: 1, ...v.run };
    const seed = { me: { kind: 'user', user: 'admin', level: 'terminal', manager: true, halted: false, epochMs: 0 }, runs: [run],
      views: { 1: { access: 'owner', config: {}, memory: {}, files: [], queued: [], drafts: [], chain: [], links: [], messageFiles: {}, cursor: 'g.1', ...v, run, messages: v.messages.filter((m) => !m.compacted) } },
      routes: [['POST', '/runs/\\d+/compact$', { ok: 'true', queued: 'true' }, 202]] };
    const r = await runNative({ caps: TPHONE, entry: TPL + 'native.js', state: { hash: 'c=1' }, data: { now: Date.now(), self: 'apps/agent', setup: TPL + 'test/native-stub.mjs', seed }, steps: [{ wait: 200 }, ...steps] });
    assert.deepEqual([r.fatal, r.errors], [null, []]);
    assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), []);
    r.calls = r.extra.calls;
    return r;
  };
  const LINE = { t: 'toolcard', p: { title: 'Summarised 4 earlier messages' } };
  const r = await chat(TALK.asked(), [{ snapshot: 'at' }, { tap: BTN }, { wait: 60 }]);
  assert.ok(find(r.snapshots.at, LINE), 'its line');
  assert.deepEqual(under({ tree: r.snapshots.at }).line, [['text', '41.2k tokens → 14.1k tokens'], ['button', 'Undo']]);
  assert.deepEqual(sent(r, 'POST', /\/runs\/1\/compact$/).map((c) => JSON.parse(c.body)), [{ undo: 5 }]);
  assert.deepEqual([under(r).line, under(r).words], [[['text', '41.2k tokens → 14.1k tokens']], 'Will be undone when the turn ends'], 'queued');

  const mid = TALK.asked(), at = mid.messages[4].created;
  mid.messages.push({ id: 20, seq: 20, runId: 1, role: 'assistant', content: '', created: at + 2, toolCalls: [{ id: 'z', type: 'function', function: { name: 'recall', arguments: '{"query":"late"}' } }] },
    { id: 21, seq: 21, runId: 1, role: 'tool', toolCallId: 'z', name: 'recall', content: 'none', created: at + 2 }, { id: 22, seq: 22, runId: 1, role: 'assistant', content: 'Nobody has it.', created: at + 9 });
  mid.messages = mid.messages.filter((m) => m.id !== 8);
  mid.steps[0].created = at + 4;
  const w = await chat(mid, [{ event: [{ t: 'steps' }, 'toggle', { open: true }] }]);
  const group = find(w.tree, { t: 'steps' });
  assert.ok(all(group, LINE).length === 1 && all(group, BTN).length === 1, 'among the work\'s steps');
});
