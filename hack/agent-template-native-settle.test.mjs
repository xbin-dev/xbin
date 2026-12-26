// hack/agent-template-native-settle.test.mjs — a project task's settling
// (D272, API-projects.md §Projects and tasks, "Settling a task") in the agent
// template's native view, beyond its board's row (agent-template-native-
// projects.test.mjs): Needs you atop the conversation list, the tile's badge,
// the line over a task's conversation, and New task from a done task whose workspace
// is gone. Rendered in node with hack/xbn/node.mjs over the browser tests'
// stubs (test/native-projects-stub.mjs). Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { runNative } from './xbn/node.mjs';
import { PHONE } from './agent-template-native-caps.mjs';
import { installHooks } from './xbn/hooks.mjs';

installHooks();
const { projSeed, task } = await import('../builtin-templates/agent/test/projects-stub.mjs');

const TPL = new URL('../builtin-templates/agent/', import.meta.url).pathname;
const NOW = Date.UTC(2026, 8, 21, 12);

async function run(seed, steps = [], hash = '') {
  const r = await runNative({ caps: PHONE, entry: TPL + 'native.js', data: { now: NOW, self: 'apps/agent', setup: TPL + 'test/native-projects-stub.mjs', seed },
    steps: [{ wait: 60 }, ...steps], state: hash ? { hash } : null });
  assert.equal(r.fatal, null);
  assert.deepEqual(r.errors, [], 'no runtime errors');
  assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), [], 'no diagnostics');
  r.calls = (r.extra && r.extra.calls) || [];
  return r;
}

// all/find: nodes of a tree by type and props, optionally inside an ancestor that matches `in`
function all(root, m, out = [], inside = !m.in) {
  if (!root) return out;
  const hit = (n, q) => (!q.t || n.t === q.t) && Object.entries(q.p || {}).every(([k, v]) => JSON.stringify((n.p || {})[k]) === JSON.stringify(v));
  if (inside && hit(root, m)) out.push(root);
  const deeper = inside || hit(root, m.in);
  for (const c of root.c || []) all(c, m, out, deeper);
  return out;
}
const find = (tree, m) => all(tree.root || tree, m)[0] || null;
const called = (r, method, re) => r.calls.filter((c) => c.method === method && re.test(c.url));
const bodies = (r, method, re) => called(r, method, re).map((c) => JSON.parse(c.body));
const nav = (tree) => find(tree, { t: 'nav' });
const topScreen = (tree) => { const n = nav(tree); return n.c[n.c.length - 1]; };
const btn = (label, extra = {}) => ({ t: 'button', p: { label }, ...extra });
// D272: a task handed to you or blocked on you is an ask in the app's Needs you (atop the conversation
// list, and the tile's badge), in its coordinator's — or the platform's — words; a task's own conversation
// says how it is settled in a line over the transcript ("to settle", "done" with what it delivered, "handed
// to you", "yours" — a rest yours unasked), your Mark done and Back to work in it; Back to work on a done task
// whose workspace was cleaned up is New task from it — its project's New task, filled in with the follow-up
test('Needs you: handed to you and blocked on you; a task conversation\'s settling in a line over it; New task from a cleaned one', async () => {
  const tasks = [
    task(7, 1, { title: 'Investigate the flake', column: 'working', state: 'to-settle', waitingFor: 'coordinator', runStatus: 'idle', deliver: 'answer',
      settle: { state: 'coord', note: 'its turn ended with its answer ready', by: 'platform' } }),
    task(7, 4, { title: 'Clone, build and run the tests', column: 'done', state: 'done', phase: 'done', runStatus: 'idle', deliver: 'answer',
      settle: { state: 'done', note: 'make test passed: 412 tests', by: 'coordinator' } }),
    task(7, 5, { title: 'Pick the API shape', column: 'needs-you', state: 'needs-you', waitingFor: 'you', runStatus: 'idle', settle: { state: 'you', note: 'REST or RPC?', by: 'coordinator' } }),
    task(7, 7, { title: 'Tidy the README', column: 'needs-you', state: 'needs-you', waitingFor: 'you', runStatus: 'idle',
      settle: { state: 'person', note: 'no coordinator settles it: yours', by: 'platform' } }),
    task(7, 9, { title: 'Find the slow query', column: 'done', state: 'done', phase: 'done', runStatus: 'idle', deliver: 'answer', ws: 'cleaned',
      settle: { state: 'done', note: 'the orders index is missing', by: 'coordinator' }, last: 'EXPLAIN shows a seq scan on orders.' }),
  ];
  const seed = projSeed({ tasks: { 7: tasks, 8: [] } });
  seed.runs = [...seed.runs.filter((x) => !tasks.some((t) => t.run === x.id)),
    ...tasks.map((t) => ({ id: t.run, title: t.title, status: t.runStatus, parentId: 0, rootId: t.run, origin: 'project', originId: 7, activityMs: NOW }))];
  seed.views = { ...seed.views, ...Object.fromEntries(tasks.map((t) => [t.run, { run: { id: t.run, title: t.title, status: t.runStatus, parentId: 0, rootId: t.run,
    origin: 'project', originId: 7 }, project: { id: 7, name: 'Web', n: t.n, role: 'task' }, projectTask: t }])) };
  seed.needs = [
    { reason: 'handed', subRun: 0, run: { id: 105, title: 'Pick the API shape' }, project: { id: 7, name: 'Web', n: 5 }, text: 'REST or RPC?', by: 'coordinator', since: NOW - 60e3 },
    { reason: 'blocked', subRun: 0, run: { id: 106, title: 'Deploy the preview' }, project: { id: 7, name: 'Web', n: 6 }, text: 'the API key', by: 'coordinator', since: NOW - 60e3 },
    { reason: 'handed', subRun: 0, run: { id: 108, title: 'Bump deps' }, project: { id: 7, name: 'Web', n: 8 }, text: 'the coordinator didn\'t settle it within 30 minutes: read it', by: 'platform', since: NOW },
  ];
  const home = await run(seed, [{ wait: 40 }, { snapshot: 'list' }]);
  const sec = find(topScreen(home.snapshots.list), { t: 'section', p: { title: 'Needs you' } });
  const rows = all(sec, { t: 'row' }).map((x) => [x.p.title, x.p.subtitle]);
  assert.deepEqual(rows, [['Pick the API shape', 'Handed to you: REST or RPC?'], ['Deploy the preview', 'Blocked on you: the API key'],
    ['Bump deps', 'The coordinator didn\'t settle it within 30 minutes: read it']], 'in whose words it is');
  assert.equal(home.messages.filter((m) => m.op === 'meta').pop().badge, '3', 'the tile\'s badge counts them');

  // the line over a task's own conversation: how it stands, what it needs or delivered, its next step in the open
  const lineOf = async (n, title, steps = []) => {
    const r = await run(seed, [{ wait: 40 }, { snapshot: 'chat' }, ...steps], `c=${100 + n}`);
    return { r, line: find(topScreen(r.snapshots.chat), { t: 'row', p: { title } }) };
  };
  const open = (m) => all(m, { t: 'button', in: { t: 'stack' } }).map((b) => b.p.label);
  const { r: r1, line: m1 } = await lineOf(1, 'The coordinator decides', [{ tap: btn('Done') }, { wait: 60 }]);
  assert.deepEqual(open(m1), ['Done'], 'yours, though its coordinator would');
  assert.deepEqual(bodies(r1, 'POST', /\/runs\/101\/task\/settle$/), [{ state: 'done' }]);
  const { line: m4 } = await lineOf(4, 'Done');
  assert.deepEqual([m4.p.subtitle, open(m4)], ['make test passed: 412 tests', ['Back to work']]);
  const { line: m5 } = await lineOf(5, 'Handed to you');
  assert.deepEqual([m5.p.subtitle, m5.p.tone, open(m5)], ['REST or RPC?', 'warn', ['Done']]);
  const { line: m7 } = await lineOf(7, 'Answered');
  assert.ok(m7, 'a rest yours unasked: no one asks');

  const { r: r9, line: m9 } = await lineOf(9, 'Done', [{ tap: btn('New task from it') }, { wait: 80 }, { snapshot: 'form' }]);
  assert.deepEqual(open(m9), ['New task from it'], 'its workspace gone');
  assert.equal(called(r9, 'POST', /\/runs\/109\/task\/settle$/).length, 1, 'the backend names the follow-up');
  const form = find(topScreen(r9.snapshots.form), { t: 'sheet', p: { title: 'New task' } });
  assert.equal(topScreen(r9.snapshots.form).p.title, 'Web', 'its project\'s New task, over it');
  assert.equal(find(form, { t: 'field', p: { label: 'Title' } }).p.value, 'Follow-up: Find the slow query');
  assert.match(find(form, { t: 'field', p: { kind: 'multiline' } }).p.value, /EXPLAIN shows a seq scan on orders\./);
  assert.equal(find(form, { t: 'picker', p: { label: 'It delivers' } }).p.value, 'answer');
});
