// hack/agent-template-native-task.test.mjs — the agent template's native
// view: the pinned task (D133), beside agent-template-native.test.mjs (at
// its size cap); run like it, through hack/xbn/node.mjs.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { runNative } from './xbn/node.mjs';
import { BEFORE as PHONE } from './agent-template-native-caps.mjs'; // an app from before a turn folds (D425) pins the task; today's has it among the details (agent-template-native-turns.test.mjs)

const TPL = new URL('../builtin-templates/agent/', import.meta.url).pathname;
const NOW = Date.UTC(2026, 8, 21, 12);
const ME = { kind: 'user', user: 'admin', level: 'terminal', manager: true, halted: false, epochMs: 0 };

async function run(seed, steps = [], { state = null, data = {} } = {}) {
  const r = await runNative({ caps: PHONE, entry: TPL + 'native.js', data: { now: NOW, self: 'apps/agent', setup: TPL + 'test/native-stub.mjs', seed, ...data }, steps, state });
  assert.equal(r.fatal, null);
  assert.deepEqual(r.errors, [], 'no runtime errors');
  assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), [], 'no diagnostics');
  r.calls = (r.extra && r.extra.calls) || [];
  return r;
}

// find/all: nodes of a tree by type and props (a subset, compared as JSON),
// optionally inside an ancestor that matches `in`.
function all(root, m, out = [], inside = !m.in) {
  if (!root) return out;
  const hit = (n, q) => (!q.t || n.t === q.t) && Object.entries(q.p || {}).every(([k, v]) => JSON.stringify((n.p || {})[k]) === JSON.stringify(v))
    && (q.has == null || JSON.stringify(n.p || {}).includes(q.has));
  if (inside && hit(root, m)) out.push(root);
  const deeper = inside || hit(root, m.in);
  for (const c of root.c || []) all(c, m, out, deeper);
  return out;
}
const find = (tree, m) => all(tree.root || tree, m)[0] || null;
const called = (r, method, re) => r.calls.filter((c) => c.method === method && re.test(c.url));
const topScreen = (tree) => { const nav = find(tree, { t: 'nav' }); return nav.c[nav.c.length - 1]; };
const oneSeed = (view, extra = {}) => ({ me: ME, runs: [{ id: 9, title: view.run.title || 'run 9', status: view.run.status }],
  views: { 9: { access: 'owner', ...view, run: { id: 9, rootId: 9, parentId: 0, ...view.run } } }, ...extra });

test('the pinned task (D133): the latest request over the transcript, and how many more; it opens every one, read-only', async () => {
  const task = { count: 2, first: { seq: 1, source: 'human', who: 'admin', text: 'reconcile the ledger\nby Friday' },
    latest: { seq: 7, source: 'schedule', who: 'nudge', text: 'check again' } };
  const r = await run(oneSeed({ run: { title: 'ledger', status: 'idle', task } }, { routes: [['GET', '/runs/9/asks$', { asks: [
    { id: 1, seq: 1, source: 'human', who: 'admin', text: 'reconcile the ledger\nby Friday', at: 1700000000, live: false },
    { id: 2, seq: 7, source: 'schedule', who: 'nudge', text: 'check again', at: 1700000100, live: true }] }]] }), [
    { snapshot: 'chat' },
    { tap: { t: 'row', p: { icon: 'pin' } } },
    { snapshot: 'task' },
  ], { state: { hash: 'c=9' } });
  const chat = topScreen(r.snapshots.chat);
  const pin = find(chat, { t: 'row', p: { icon: 'pin' } });
  assert.deepEqual([pin.p.title, pin.p.detail, pin.p.titleLines], ['check again', '+1', 1], 'a line');
  assert.ok(chat.c.indexOf(pin) < chat.c.findIndex((x) => x.t === 'transcript'), 'over the transcript');
  assert.equal(all(chat, { t: 'button', in: { t: 'menu' } }).some((x) => /^Task/.test(x.p.label)), false, 'and not in the ⋯ too');
  const screen = topScreen(r.snapshots.task);
  assert.equal(screen.p.title, 'Task');
  const heads = all(screen, { t: 'row' }).map((x) => [x.p.title, x.p.detailAt, x.p.badge]);
  assert.deepEqual(heads, [['You', 1700000000000, 'summarised'], ['schedule nudge', 1700000100000, undefined]], 'who, when, what a compaction took');
  assert.equal(find(screen, { t: 'text' }).p.text, 'reconcile the ledger\nby Friday', 'verbatim');
  assert.equal(find(screen, { t: 'field' }), null, 'nothing to edit');
  assert.equal(called(r, 'GET', /\/runs\/9\/asks$/).length, 1);
});

test('the pinned task: one request, on screen, is no news: no line, whatever else is said; a second one, at the end, pins it', async () => {
  const one = { count: 1, first: { seq: 1, source: 'human', who: 'admin', text: 'reconcile the ledger' } };
  const seed = oneSeed({ run: { title: 'ledger', status: 'idle', task: one } });
  const two = { ...one, count: 2, latest: { seq: 3, source: 'human', who: 'admin', text: 'and the March one' } };
  const r = await run(seed, [{ snapshot: 'one' },
    { call: ['push', { type: 'run', run: 9, root: 9, data: { id: 9, rootId: 9, parentId: 0, title: 'ledger', status: 'running', task: two } }] }, { wait: 50 }, { snapshot: 'two' }], { state: { hash: 'c=9' } });
  assert.equal(find(topScreen(r.snapshots.one), { t: 'row', p: { icon: 'pin' } }), null);
  const pin = find(topScreen(r.snapshots.two), { t: 'row', p: { icon: 'pin' } });
  assert.deepEqual(pin && [pin.p.title, pin.p.detail], ['and the March one', '+1']);
});
