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
const lineOf = (r) => { const t = find(r.tree, { t: 'transcript' }), i = t.c.findIndex((n) => n.t === 'step' && /summar/.test(n.p.text)); return t.c.slice(i, i + 3); };

test('the workspace agent\'s native view: the figures and Undo under the line; a tap undoes it; not now, with why; queued', async () => {
  const r = await ws('idle', [{ snapshot: 'before' }, { tap: BTN }, { wait: 200 }]);
  const [line, bar] = lineOf({ tree: r.snapshots.before });
  assert.equal(line.p.text, 'Earlier turns were summarised after 9 hours without activity');
  assert.deepEqual([bar.t, bar.p.text, bar.p.tone, all(bar, BTN)[0].p.icon], ['notice', '41.2k tokens → 14.1k tokens', 'muted', 'undo']);
  assert.deepEqual(JSON.parse(sent(r, 'POST', /\/runs\/1\/compact$/)[0].body), { undo: 5 });
  const after = lineOf(r);
  assert.equal(after[0].p.text, 'The summary of earlier turns was undone (14.1k tokens → 41.2k tokens)');
  assert.equal(find(r.tree, BTN), null);
  assert.equal(all(r.tree.root, { p: { muted: true } }).length, 0, 'nothing dimmed');
  assert.ok(all(r.snapshots.before.root, { p: { muted: true } }).length > 0);

  const not = lineOf(await ws('cannot'));
  assert.equal(not[0].p.text, 'Earlier turns were summarised when the conversation reached its context budget');
  assert.deepEqual([not[1].p.title, not[1].p.text], ['85.1k tokens → 14.1k tokens', 'The whole conversation would be 86.2k tokens, and its context budget is 60k.']);
  assert.equal(all(not[1], BTN)[0].p.disabled, true);

  const q = await ws('queued');
  assert.equal(lineOf(q)[0].p.text, 'Earlier turns were summarised after 9 hours without activity (41.2k tokens → 14.1k tokens, will be undone when the turn ends)');
  assert.equal(find(q.tree, BTN), null);
});

test('an older app has the line with its figures, and nothing it can\'t draw', async () => {
  const caps = JSON.parse(JSON.stringify(BEFORE));
  caps.prims.notice = 1;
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
  assert.equal(all(r.snapshots.at.root, { t: 'notice' }).find((n) => all(n, BTN).length).p.text, '41.2k tokens → 14.1k tokens');
  assert.deepEqual(sent(r, 'POST', /\/runs\/1\/compact$/).map((c) => JSON.parse(c.body)), [{ undo: 5 }]);
  assert.ok(find(r.tree, { t: 'text', p: { text: '41.2k tokens → 14.1k tokens, will be undone when the turn ends' } }) && !find(r.tree, BTN), 'queued');

  const mid = TALK.asked(), at = mid.messages[4].created;
  mid.messages.push({ id: 20, seq: 20, runId: 1, role: 'assistant', content: '', created: at + 2, toolCalls: [{ id: 'z', type: 'function', function: { name: 'recall', arguments: '{"query":"late"}' } }] },
    { id: 21, seq: 21, runId: 1, role: 'tool', toolCallId: 'z', name: 'recall', content: 'none', created: at + 2 }, { id: 22, seq: 22, runId: 1, role: 'assistant', content: 'Nobody has it.', created: at + 9 });
  mid.messages = mid.messages.filter((m) => m.id !== 8);
  mid.steps[0].created = at + 4;
  const w = await chat(mid, [{ event: [{ t: 'steps' }, 'toggle', { open: true }] }]);
  const group = find(w.tree, { t: 'steps' });
  assert.ok(all(group, LINE).length === 1 && all(group, BTN).length === 1, 'among the work\'s steps');
});
