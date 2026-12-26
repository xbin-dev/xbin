// hack/agent-template-project-rows.test.mjs — what the app's lists say of
// projects, tasks, checks, changes, runs and workflows: the pure models under
// builtin-templates/agent/model (project-rows.js, project-change.js,
// project-seen.js, project-order.js, checks.js, run-tree.js, flow-view.js).
// The screens drawn from them: agent-template-native-project-inbox.test.mjs.
// Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { installHooks } from './xbn/hooks.mjs';

installHooks();
const M = '../builtin-templates/agent/model/';
const { taskRow, taskGroups, groupOf, stateOf, taskActs, projectRow, feedRow, feedDays, movedBefore, changeWords, hostName, mergeable, oneLine } = await import(M + 'project-rows.js');
const { hunksOf, nameParts, taskChange } = await import(M + 'project-change.js');
const { projectSeen } = await import(M + 'project-seen.js');
const { orderTask, waitingOrder } = await import(M + 'project-order.js');
const { checkList, checksHead } = await import(M + 'checks.js');
const { watchRows } = await import(M + 'ci.js');
const { treeRows } = await import(M + 'run-tree.js');
const { flowView, agentsOf } = await import(M + 'flow-view.js');
const { appLinks, slugOfLink } = await import(M + 'project-wiki.js');
const { task } = await import('../builtin-templates/agent/test/projects-stub.mjs');
const { fullSeed, ciOf, PATCH } = await import('../builtin-templates/agent/test/projects-full.mjs');
const { fixtures } = await import('../builtin-templates/agent/test/workflow-fixtures.mjs');
const K = await import('../web/chat/workflow-model.js');

const NOW = Date.UTC(2026, 8, 21, 12);
const T = (o = {}) => task(7, 3, { title: 'Fix it', updatedMs: NOW, ...o });
const PR = (o = {}) => ({ column: 'pr', phase: 'pr', runStatus: 'idle', prs: [{ repo: 'acme/web', number: 42, url: 'https://github.com/acme/web/pull/42', state: 'open', draft: false, checks: 'none', ...o }] });
const ids = (list) => list.map((a) => a.id);

test('a task stands where a person looks for it, its state in words with its mark', () => {
  const say = (o) => { const r = taskRow(T(o)); return [r.group, r.line, r.live, r.tone]; };
  assert.deepEqual(say({}), ['working', '#3 Working', 'work', '']);
  assert.deepEqual(say({ engine: 'harness', harness: 'codex' }), ['working', '#3 Working', 'agent', '']);
  assert.deepEqual(say({ state: 'preparing', ws: 'preparing', step: 'cloning acme/api' }), ['working', '#3 Cloning acme/api', 'work', '']);
  assert.deepEqual(say({ column: 'queued', state: 'queued', place: 2 }), ['next', '#3 2nd in line', '', '']);
  assert.deepEqual(say({ column: 'queued', state: 'queued', place: 11 }), ['next', '#3 11th in line', '', '']);
  assert.deepEqual(say({ state: 'to-settle', runStatus: 'idle' }), ['working', '#3 The coordinator decides', '', '']);
  assert.deepEqual(say({ state: 'blocked-on', runStatus: 'idle', blocked: { on: 'task', task: 5, why: 'needs its endpoint' } }), ['working', '#3 Waits for #5', '', '']);
  assert.deepEqual(say({ ...PR(), state: 'ci-passed', change: { files: 1, add: 2, del: 0 } }), ['pulls', '#3 Ready to merge, +2 in 1 file', '', 'ok']);
  assert.deepEqual(say({ ...PR(), state: 'ci', ci: { state: 'pending', jobs: { total: 5, done: 3 } } }), ['pulls', '#3 Checks running, 3 of 5', 'work', '']);
  assert.deepEqual(say({ ...PR(), state: 'ci-failed', ci: { state: 'failure', jobs: { total: 5, failed: 1 } } }), ['pulls', '#3 Checks failed, 1 of 5', '', 'danger']);
  assert.deepEqual(say({ ...PR({ draft: true }), state: 'ci-passed' }), ['pulls', '#3 Draft, checks passed', '', '']);
  assert.deepEqual(say({ column: 'needs-you', state: 'agent-signin', harness: 'claude', runStatus: 'waiting_input' }), ['needs', '#3 Sign in to Claude Code', 'needs', 'warn']);
  assert.deepEqual(say({ column: 'needs-you', state: 'failed', ws: 'failed', error: 'no such repo' }), ['needs', '#3 Its workspace failed', '', 'danger']);
  assert.deepEqual(say({ column: 'needs-you', state: 'needs-you', runStatus: 'idle', settle: { state: 'person' } }), ['needs', '#3 Answered', '', ''], 'an answer to read is no question');
  assert.deepEqual(say({ column: 'done', state: 'merged', phase: 'merged' }), ['done', '#3 Merged', '', 'ok']);
  assert.deepEqual(say({ column: 'working', state: 'dreaming-up' }), ['working', '#3 Dreaming-up', '', ''], 'a newer backend\'s state: its word');
  assert.equal(groupOf({ phase: 'open', ws: 'queued' }), 'next', 'an older answer without a column');
});

test('what stands under the state: why it waits, what it delivered, why it failed, else how its answer starts — plain', () => {
  const under = (o, need) => taskRow(T(o), { need }).text;
  assert.equal(under({ last: '# Done\n\n**All** of `it` [here](https://x.example).' }), 'Done All of it here.');
  assert.equal(under({ column: 'needs-you', state: 'failed', error: 'git clone: not found', last: 'x' }), 'git clone: not found');
  assert.equal(under({ column: 'done', state: 'done', phase: 'done', settle: { state: 'done', note: '412 tests pass' }, last: 'x' }), '412 tests pass');
  assert.equal(under({ now: 'npm test', last: 'x' }), 'npm test', 'at work: what it is at');
  assert.equal(under({ column: 'needs-you' }, { reason: 'question', text: 'Which one?' }), 'Which one?');
  assert.equal(oneLine('```js\nlong\n```\nAfter the code'), 'After the code');
});

test('an approval says what would run, and may be answered there only when that is all of it', () => {
  const need = (ps) => ({ reason: 'action', tone: 'bad', text: 'clipped…', since: 5, item: { reason: 'action', subRun: 103, run: { id: 103, pendingState: ps } } });
  const long = 'x'.repeat(400);
  const row = (command) => taskRow(T({ column: 'needs-you' }), { need: need({ kind: 'approval', harness: { tool: { command }, options: [{ optionId: 'y', kind: 'allow_once' }] } }) });
  assert.deepEqual([row('rm -rf dist').text, row('rm -rf dist').would.whole, row('rm -rf dist').line, row('rm -rf dist').at], ['$ rm -rf dist', true, '#3 Needs your approval', 5]);
  assert.equal(row(long).would.whole, false, 'cut: read in the conversation');
  assert.equal(taskRow(T({ column: 'needs-you' }), { act: false, need: need({ kind: 'approval', toolCalls: [{ function: { name: 'bash', arguments: '{"command":"ls"}' } }] }) }).would, null, 'someone who may only read');
});

test('the list: what needs you (the newest first), pull requests by what they need, the line in its order, done last', () => {
  const s = fullSeed(NOW), needs = [{ n: 12, reason: 'handed', tone: 'bad', since: 1, text: 'Decide' }, { n: 0, key: 'c', reason: 'question', tone: 'bad', since: 2, text: 'Which repo?', run: 900 }, { n: 17, reason: 'action', tone: 'bad', since: 3 }, { n: 19, reason: 'question', tone: 'bad', since: 4 }];
  const g = taskGroups(s.tasks[7], { needs });
  assert.deepEqual(g.map((x) => [x.title, x.rows.map((r) => r.n)]), [['Needs you', [0, 19, 17, 12]], ['Pull requests', [9, 11, 14]], ['Working', [20, 18, 16]], ['Next', [21, 22, 23]], ['Done', [8, 7, 6, 5, 4, 3, 2, 1]]]);
  assert.deepEqual([g[0].rows[0].title, g[0].rows[0].line, g[0].rows[0].run], ['Coordinator', 'Asks you', 900]);
  assert.deepEqual(g.flatMap((x) => x.rows).filter((r) => r.task && r.run !== r.task.run), [], 'each row knows its conversation');
  assert.deepEqual(taskGroups([]), [], 'an empty part isn\'t there');
  assert.deepEqual(g.flatMap((x) => x.rows).filter((r) => r.opens === 'task').map((r) => r.group).filter((x, i, a) => a.indexOf(x) === i), ['pulls', 'next', 'done'], 'a pull request opens its own screen, what works its conversation');
});

test('what can be done: a swipe for the next step, the rest behind; nothing a person may not do', () => {
  const acts = (o, x) => { const a = taskActs(T(o), x); return [a.lead && a.lead.label, a.trail.map((y) => y.label), ids(a.menu), a.main && a.main.label]; };
  assert.deepEqual(acts({ ...PR(), state: 'ci-passed' }), ['Merge on GitHub', ['Send back', 'Stop'], ['details', 'chat'], 'Merge on GitHub']);
  assert.deepEqual(acts({ ...PR(), state: 'ci-failed' }), ['Open on GitHub', ['Send back', 'Stop'], ['details', 'chat'], 'Send back'], 'nothing to merge: sent back');
  assert.deepEqual(acts({ ...PR(), state: 'ci' })[3], null, 'nothing to do while they run');
  assert.deepEqual(acts({ ...PR({ url: 'javascript:alert(1)' }), state: 'ci-passed' })[3], null, 'an address that isn\'t https is no button');
  assert.deepEqual(acts({ column: 'needs-you', state: 'needs-you', runStatus: 'idle', settle: { state: 'you' } }), ['Done', ['Send back', 'Stop'], ['details', 'chat'], 'Done']);
  assert.deepEqual(acts({ column: 'queued', state: 'queued', place: 1 }), [null, ['Take off'], ['details', 'chat', 'write'], null], 'the first in line needs no First');
  assert.deepEqual(acts({ column: 'queued', state: 'queued', place: 2 })[0], 'First');
  assert.deepEqual(acts({}), [null, ['Stop', 'Write to it'], ['details', 'chat'], null]);
  assert.deepEqual(acts({}, { pr: true })[3], 'Open a pull request');
  assert.deepEqual(acts({ deliver: 'answer' }, { pr: true })[3], null, 'an answer has none');
  assert.deepEqual(acts({ column: 'done', state: 'done', phase: 'done', ws: 'cleaned', settle: { state: 'done' } }), ['New task from it', [], ['details', 'chat'], 'New task from it']);
  assert.deepEqual(acts({ ...PR(), state: 'ci-passed' }, { act: false }), ['Merge on GitHub', [], ['details', 'chat'], 'Merge on GitHub'], 'who only reads: the links');
  assert.equal(taskActs(T(), {}).trail[0].confirm.destructive, true, 'stopping asks');
  assert.equal(mergeable(T({ ...PR({ draft: true }), state: 'ci-passed' })), false);
  assert.deepEqual([hostName({ host: 'github.com' }), hostName({ host: 'gitlab.com' }), hostName({ host: 'git.acme.example' })], ['GitHub', 'GitLab', 'git.acme.example']);
});

test('a project\'s row: what waits, what runs, the last thing that happened, a dot for news', () => {
  const pv = { id: 7, name: 'Web', state: 'active', kind: 'personal', updatedMs: 5, counts: { working: 2, queued: 1, asks: 1, failed: 0, coord: 0, ready: 1 }, repos: [{ repo: 'acme/web' }], last: { id: 9, n: 3, title: 'Fix it', kind: 'ci.failed', body: { text: 'x' }, created: 77 } };
  const r = projectRow(pv, { seen: 8 });
  assert.deepEqual([r.line, r.text, r.at, r.unread, r.live], ['1 needs you, 1 ready to merge', 'Fix it: CI failed', 77, true, 'needs']);
  assert.equal(projectRow(pv, { seen: 9 }).unread, false);
  assert.equal(projectRow(pv).unread, false, 'never looked at: no dot');
  assert.deepEqual(projectRow({ ...pv, counts: { working: 2 }, last: undefined }).line, '2 working');
  assert.deepEqual([projectRow({ ...pv, counts: {}, last: undefined }).line, projectRow({ ...pv, counts: {}, last: undefined }).text], ['Nothing at work', 'acme/web']);
  assert.deepEqual([projectRow({ ...pv, state: 'archived' }).line, projectRow({ ...pv, state: 'archived' }).live], ['Archived', '']);
  assert.equal(projectRow({ ...pv, counts: {}, workspace: { state: 'creating' } }).live, 'work');
  assert.deepEqual(projectRow({ ...pv, kind: 'membership' }).marks, [{ icon: 'people', label: 'team project' }]);
});

test('the feed as letters: from which task, what happened, by day, what is new', () => {
  const f = feedRow({ id: 5, n: 11, kind: 'comment', body: { text: 'too low‮', by: 'bob', url: 'http://x.example' }, created: NOW, wake: true }, 'Dark mode');
  assert.deepEqual([f.title, f.line, f.text, f.url, f.woke, f.icon], ['Dark mode', '#11 Comment by bob', 'too low', '', true, 'chat']);
  assert.equal(feedRow({ id: 1, n: 0, kind: 'issue', body: {}, created: 1 }).title, 'The project');
  assert.deepEqual([feedRow({ id: 1, n: 4, kind: 'merged', body: { text: 'merged PR #3' } }).line, feedRow({ id: 1, n: 4, kind: 'merged', body: {} }).line], ['#4 Merged PR #3', '#4 Merged'], 'what says itself is said once');
  const rows = [feedRow({ id: 3, n: 1, kind: 'merged', body: {}, created: NOW }), feedRow({ id: 2, n: 1, kind: 'note', body: {}, created: NOW - 36e5 }), feedRow({ id: 1, n: 1, kind: 'note', body: {}, created: NOW - 3 * 864e5 })];
  assert.deepEqual(feedDays(rows, { seen: 2, dayOf: (ms) => new Date(ms).toISOString().slice(0, 10) }).map((x) => (x.day ? 'day' : [x.row.id, x.row.unread])), ['day', [3, true], [2, false], 'day', [1, false]]);
});

test('how far one has read is kept: a project seen for the first time has no news, looking at the feed takes the dot away', async () => {
  const g = globalThis.xbin, puts = [];
  globalThis.xbin = { fetch: async (u, o) => { if (o && o.method === 'PUT') { puts.push(JSON.parse(o.body)); return new Response(null, { status: 204 }); } return new Response('{"7": 5}', { status: 200 }); } };
  try {
    const s = projectSeen({ emit() {} });
    s.start([{ id: 7, last: { id: 9 } }, { id: 8, last: { id: 3 } }]);
    await s.read(); await Promise.resolve();
    assert.deepEqual([s.of(7), s.of(8)], [5, 3], 'what was kept stands; a new one starts at its newest');
    s.look(7, 9); s.look(7, 4);
    assert.equal(s.of(7), 9);
    await new Promise((r) => setTimeout(r, 1300));
    assert.deepEqual(puts, [{ 7: 9, 8: 3 }], 'written once');
  } finally { globalThis.xbin = g; }
});

test('the line: a task before another at once, and back when it is refused', async () => {
  assert.deepEqual(movedBefore([1, 2, 3], 3, 1), [3, 1, 2]);
  assert.deepEqual(movedBefore([1, 2, 3], 1, null), [2, 3, 1]);
  assert.deepEqual(movedBefore([1, 2, 3], 1, 9), [1, 2, 3], 'before one that isn\'t there: as it was');
  const g = globalThis.xbin;
  let status = 200;
  globalThis.xbin = { self: 'a', fetch: async (u, o) => new Response(status === 200 ? '{"items":[3,1,2]}' : '{"error":"it has started"}', { status, headers: { 'Content-Type': 'application/json' } }) };
  try {
    const items = [{ n: 1, place: 1 }, { n: 2, place: 2 }, { n: 3, place: 3 }, { n: 4 }];
    const pj = { taskList: () => ({ items }), changed() {}, err: '', app: {} };
    const p = orderTask(pj, 7, 3, 1);
    assert.deepEqual(waitingOrder(pj, 7), [3, 1, 2], 'before the answer');
    assert.equal(await p, true);
    status = 409;
    assert.equal(await orderTask(pj, 7, 2, 3), false);
    assert.deepEqual([waitingOrder(pj, 7), pj.err], [[3, 1, 2], 'it has started']);
  } finally { globalThis.xbin = g; }
});

test('a change: its hunks by where they stand, git\'s own lines left out; read again when the task moved', async () => {
  const h = hunksOf(PATCH);
  assert.deepEqual(h.map((x) => [x.from, x.at, x.where, x.add, x.del]), [[12, 12, 'export interface Line {', 4, 2], [48, 53, 'function applyVoucher(cart: Cart, code: string) {', 1, 1]]);
  assert.ok(!/^(diff|index|---|\+\+\+|@@)/m.test(h[0].patch.split('\n').filter((l) => !l.startsWith('-export')).join('\n')));
  assert.deepEqual(hunksOf(''), []);
  assert.deepEqual(hunksOf('@@ -0,0 +1 @@\n+x\n\\ No newline at end of file\n')[0].patch, '+x');
  assert.deepEqual([nameParts('src/a/b.ts'), nameParts('b.ts')], [{ name: 'b.ts', dir: 'src/a' }, { name: 'b.ts', dir: '' }]);
  assert.deepEqual([changeWords({ files: 1, add: 0, del: 3 }), changeWords(null), changeWords({ files: 2, add: 0, del: 0 })], ['−3 in 1 file', '', 'renamed in 2 files']);
  const g = globalThis.xbin, asked = [];
  let answer = () => new Response(JSON.stringify({ count: 1, add: 1, del: 0, repos: [{ slug: 'web', repo: 'a/web', files: [{ path: 'x', status: 'added', add: 1, del: 0 }] }] }), { status: 200 });
  globalThis.xbin = { self: 'a', fetch: async (u) => { asked.push(u); return answer(); } };
  const tick = () => new Promise((r) => setTimeout(r, 5));
  try {
    const c = taskChange({ emit() {} });
    c.ensure(3, 10); await tick(); c.ensure(3, 10); await tick();
    assert.equal(asked.length, 1, 'once for one state of the task');
    answer = () => new Response('{"error":"it is stopped","refusal":"asleep"}', { status: 409 });
    c.ensure(3, 11); await tick();
    assert.deepEqual([c.item(3).asleep, c.item(3).files.length], [true, 1], 'asleep: what was read stays');
    c.ensure(3, 12); await tick();
    assert.equal(asked.length, 2, 'a sleeping sandbox isn\'t asked at each step');
    answer = () => new Response('404 page not found\n', { status: 404 });
    const old = c.ensure(4); await tick();
    assert.equal(old.supported, false, 'an older backend');
  } finally { globalThis.xbin = g; }
});

test('checks as one list: what failed first, what runs with the step it is at, what passed apart', () => {
  const run = checkList(watchRows(ciOf(5, NOW, 'run'), NOW));
  assert.deepEqual([run.bad.length, run.going.map((x) => [x.name, x.line, x.live]), run.passed.map((x) => x.name)], [0, [['unit tests (node 22)', 'npm test -- --coverage, step 3 of 4', true], ['browser tests (webkit)', 'npx playwright test --project=webkit, step 2 of 2', true],
    ['build', 'Waits for a runner', false], ['size limit', 'Waits for a runner', false], ['codecov/patch', '91% of the change is tested', false]], ['lint']]);
  const bad = checkList(watchRows(ciOf(5, NOW, 'bad'), NOW));
  assert.deepEqual([bad.bad.map((x) => [x.name, x.line, x.time]), bad.runs.length], [[['unit tests (node 22)', 'npm test -- --coverage, 2 notes', '2:11']], 1]);
  assert.deepEqual(checksHead({ state: 'pending', jobs: { done: 3, total: 5 } }).text, 'Checks 3 of 5');
  assert.deepEqual([checksHead({ state: 'failure', jobs: { failed: 2 } }, 'lint').text, checksHead({ state: 'failure', jobs: { failed: 2 } }).short], ['Failed: lint', '2 failed']);
  assert.equal(checksHead({ state: 'none', jobs: {} }), null);
  assert.equal(checksHead(null), null);
});

test('the runs below a conversation: a tree in the order they began, each with what it is at and how long', () => {
  const n = (id, parentId, status, o = {}) => ({ id, parentId, title: `r${id}`, status, created: 100 + id, updated: 200, ...o });
  const t = { root: 1, nodes: [n(3, 1, 'error', { result: 'no\nbenchmark' }), n(1, 0, 'running', { lastStep: 'waits' }), n(2, 1, 'blocked', { blockReason: 'dep', blockedOn: [3] }), n(4, 2, 'done', { settledAt: 164 }), n(5, 99, 'cancelled')], totals: { promptTokens: 5, completionTokens: 6, llmCalls: 7, active: 1, limit: 4 } };
  const v = treeRows(t, { now: 300 });
  assert.deepEqual(v.rows.map((r) => [r.id, r.level, r.line, r.took, r.live]), [[1, 0, 'waits', '', 'agent'], [2, 1, 'Waits for r3', '', ''], [4, 2, '', '1:00', ''], [3, 1, 'no benchmark', '1:37', ''], [5, 0, 'Stopped', '1:35', '']], 'one whose parent isn\'t here stands at the top');
  assert.deepEqual([v.words, v.counts.failed, v.places, v.spent.calls], ['1 at work, 1 waiting, 1 failed, 2 done', 1, { used: 1, max: 4 }, 7]);
  assert.deepEqual(treeRows(t, { now: 300, only: 'failed' }).rows.map((r) => [r.id, r.level]), [[3, 0]]);
  assert.deepEqual(treeRows(null).rows, []);
});

test('a workflow of sixty: phases with who is at work and what failed, the rest counted, the limit it nears', () => {
  const S = NOW / 1000, F = fixtures(S), f = flowView(K, F.big.view, S);
  assert.deepEqual([f.total, f.done, f.failed, f.waiting, f.took], [60, 34, 4, 1, '21:24']);
  assert.deepEqual(f.phases.map((p) => [p.title, p.count, p.work.length, p.failed.length, p.done.length, p.queued]), [['Inventory', '1 of 1', 0, 0, 1, 0], ['Move', '24 of 38', 8, 3, 24, 3], ['Verify', '9 of 21', 2, 1, 9, 9], ['Report', 'not started', 0, 0, 0, 0]]);
  assert.deepEqual([f.phases[1].work[0].live, f.phases[1].work[0].line], ['needs', 'Waits for you: read middleware.go'], 'who waits for a person is first');
  assert.deepEqual([f.limit.words, f.limit.tone, f.limit.warn], ['1.8M of 2M', 'warn', 1500000]);
  const d = flowView(K, F.done.detail, S);
  assert.deepEqual([d.live, d.took, d.phases[0].took, d.phases[0].failed[0].line, d.limit], [false, '3:35', '1:34', 'The model provider answered 529 three times.', null]);
  assert.equal(agentsOf(K, F.big.view, S).length, 60);
});

test('a wiki page\'s links to pages come back as the page they name', () => {
  const src = appLinks('See [[money]] and [web](https://x.example).');
  assert.equal(src, 'See [money](https://wiki.invalid/money) and [web](https://x.example).');
  assert.deepEqual([slugOfLink('https://wiki.invalid/money'), slugOfLink('https://wiki.invalid/a-b?x=<script>'), slugOfLink('https://x.example/money')], ['money', 'a-b', '']);
});

test('the state of a placeholder and of who waits for a person', () => {
  assert.deepEqual(stateOf({ placeholder: true, stateText: 'waiting for the project workspace' }), { text: 'Waiting for the project workspace', tone: '', live: '' });
  assert.deepEqual(taskRow({ placeholder: true, title: 'Build it', stateText: 'waits', column: 'queued' }).opens, '');
});
