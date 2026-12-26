// hack/agent-template-native-workflow.test.mjs — the agent template's native
// views: a workflow (D411; native/flow.js, model/flows.js), subagents
// started together (model/crowd.js) and a fork. The card in the
// conversation as a line of time (an older app: a card), and what is pushed
// over it: the whole of it, an agent, the script. The figures, pure:
// agent-template-project-rows.test.mjs. Run through
// hack/xbn/node.mjs over the workflows of test/workflow-fixtures.mjs.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { runNative } from './xbn/node.mjs';
import { BEFORE, OLD, PHONE } from './agent-template-native-caps.mjs'; // BEFORE: an app from before a turn folds (D425): what it draws stays; today's is agent-template-native-turns.test.mjs
import { fixtures } from '../builtin-templates/agent/test/workflow-fixtures.mjs';
import { CONVERSATION, SESSIONS, FULL, EMPTY, CARDS, msg as wsMsg, call as wsCall, fresh } from '../builtin-templates/agent/test/ws-stub.mjs';

const TPL = new URL('../builtin-templates/agent/', import.meta.url).pathname;
const NOW = Date.UTC(2026, 11, 23, 12), SEC = NOW / 1000;
const F = fixtures(SEC);
const ME = { kind: 'user', user: 'admin', level: 'terminal', manager: true, halted: false, epochMs: 0 };

function all(root, m, out = [], inside = !m.in) {
  if (!root) return out;
  const hit = (n, q) => (!q.t || n.t === q.t) && Object.entries(q.p || {}).every(([k, v]) => JSON.stringify((n.p || {})[k]) === JSON.stringify(v));
  if (inside && hit(root, m)) out.push(root);
  for (const c of root.c || []) all(c, m, out, inside || hit(root, m.in));
  return out;
}
const find = (tree, m) => all(tree.root || tree, m)[0] || null;
const topScreen = (tree) => { const nav = find(tree, { t: 'nav' }); return nav.c[nav.c.length - 1]; };
const called = (r, method, re) => r.calls.filter((c) => c.method === method && re.test(c.url));

const ROOT = { id: 9, rootId: 9, parentId: 0, title: 'ledger', status: 'running' };
const msg = (id, role, content, extra = {}) => ({ id, runId: 9, seq: id, role, content, created: SEC - 600 + id, ...extra });
const call = (id, name, args) => ({ id, type: 'function', function: { name, arguments: JSON.stringify(args) } });
const link = (id, childId, toolCallId, more = {}) => ({ id, parentId: 9, childId, toolCallId, mode: 'bg', state: 'running', label: '', result: '', created: SEC - 500, child: { id: childId, parentId: 9, rootId: 9, status: 'awaiting', engine: '' }, ...more });
const flowSeed = (detail, more = {}) => ({ me: ME, runs: [ROOT], views: { 9: { access: 'owner', run: ROOT, messages: [msg(1, 'user', 'review it'), msg(2, 'assistant', '', { toolCalls: [call('w1', 'workflow', { script: detail.script })] }), msg(3, 'tool', 'workflow #12 started', { toolCallId: 'w1', name: 'workflow' })],
  links: [link(1, 12, 'w1', { child: { id: 12, parentId: 9, rootId: 9, status: 'awaiting', engine: 'workflow' } })] },
104: { run: { id: 104, parentId: 12, rootId: 9, title: 'refute', status: 'running' }, messages: [msg(1, 'user', 'Try to refute it'), msg(2, 'assistant', 'I will run the test.')] } },
routes: [['GET', '/runs/12/workflow$', { ...detail, id: 12 }], ['POST', '/runs/\\d+/cancel$', { cancelled: [] }], ...(more.routes || [])] });

async function run(seed, steps, { caps = PHONE, self = 'apps/agent', setup = 'test/native-stub.mjs', state = { hash: 'c=9' } } = {}) {
  const r = await runNative({ caps, entry: TPL + 'native.js', data: { now: NOW, self, setup: TPL + setup, seed }, steps, state });
  assert.equal(r.fatal, null);
  assert.deepEqual(r.errors, [], 'no runtime errors');
  assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), [], 'no diagnostics: an app draws all of it');
  r.calls = (r.extra && r.extra.calls) || [];
  return r;
}
const card = (tree, name = 'Workflow: review') => find(tree, { t: 'toolcard', p: { title: name } });

test('an app from before `steps`: the workflow\'s figures as chips, its phases as a plan, who is at work, what failed', async () => {
  const r = await run(flowSeed(F.small.detail), [{ wait: 60 }, { snapshot: 'card' }], { caps: BEFORE });
  const c = card(r.snapshots.card);
  assert.ok(c, 'the card of the call');
  assert.deepEqual([c.p.state, c.p.live, c.p.open], ['running', 'agent', true]);
  assert.deepEqual(c.p.chips.map((x) => [x.text, x.tone]), [['running 2:41', 'accent'], ['1 waiting for you', 'warn'], ['2 of 6 agents', undefined], ['1 failed', 'danger'], ['197k tokens', undefined]]);
  const plan = find(c, { t: 'plan' });
  assert.deepEqual(plan.p.entries, [{ text: 'Find', status: 'completed' }, { text: 'Check', status: 'in_progress' }]);
  assert.deepEqual(plan.p.tags.map((t) => t.text), ['2 of 3, 1 failed', '0 of 3']);
  const steps = all(c, { t: 'step' }).map((s) => [s.p.glyph, s.p.text]);
  assert.deepEqual(steps, [['!', 'A second start reuses the first one\'s buffer: waiting for you'], ['•', 'The timeout is never cleared when the caller goes away: go test ./internal/proxy -run TestTimeout -count=20'],
    ['•', 'A path with an encoded slash reaches the wrong handler: read internal/router/match.go'], ['×', 'store/migrate.go: grep "ALTER TABLE"']]);
  assert.equal(called(r, 'GET', /\/runs\/12\/workflow$/).length, 1, 'read once');
  assert.equal(called(r, 'GET', /\/runs\/10\d\/view/).length, 0, 'none of its agents\' runs are read for it');
});

const line = (tree, name = 'review') => find(tree, { t: 'toolcard', p: { style: 'line', title: name } });
const phases = (c) => all(c, { t: 'steps' }).map((p) => [p.p.title, p.p.detail, p.p.live, p.p.tone, all(p, { t: 'toolcard' }).map((x) => [x.p.title, x.p.detail])]);

test('a workflow in the conversation: one line, its phases under it as a line of time — how far, since when, who works, what failed', async () => {
  const r = await run(flowSeed(F.small.detail), [{ wait: 60 }, { snapshot: 'card' }]);
  const c = line(r.snapshots.card);
  assert.deepEqual([c.p.state, c.p.live, c.p.open, c.p.detail], ['running', 'needs', true, '2 of 6'], 'one of its agents waits for its person');
  assert.deepEqual(c.p.chips.map((x) => x.text), ['1 waiting for you', '1 failed', '197k tokens']);
  assert.deepEqual(phases(c), [['Find', '2 of 3, 1:34', undefined, 'danger', [['store/migrate.go', '1:34']]], ['Check', '0 of 3', 'needs', undefined, [['A second start reuses the first one\'s buffer', '1:03'], ['The timeout is never cleared when the caller goes away', '1:03'], ['A path with an encoded slash reaches the wrong handler', '1:02']]]]);
  assert.equal(find(c, { t: 'steps', p: { title: 'Check' } }).p.at, (F.small.detail.started + 98) * 1000, 'the app counts from when it began');
  assert.equal(called(r, 'GET', /\/runs\/12\/workflow$/).length, 1, 'read once');
  assert.equal(called(r, 'GET', /\/runs\/10\d\/view/).length, 0, 'none of its agents\' runs are read for it');
});

test('it follows the stream; done, it is folded, with what it came to inside', async () => {
  const r = await run(flowSeed(F.small.detail), [{ wait: 60 }, { call: ['push', { type: 'workflow', run: 12, root: 9, data: { run: 12, view: { ...F.done.view, id: 12 } } }] }, { wait: 60 }, { snapshot: 'done' }]);
  const c = line(r.snapshots.done);
  assert.deepEqual([c.p.state, !!c.p.open, c.p.live, c.p.detail], ['ok', false, undefined, '5 of 6, 3:35']);
  assert.ok(find(c, { t: 'text', p: { text: 'holds: 2, refuted: 1, notReviewed: 1' } }));
  assert.equal(called(r, 'GET', /\/runs\/12\/workflow$/).length, 1, 'an event is not a reason to read');
});

test('the whole of it: how far, its limits, each phase with who works first, what failed and why, what is done a line; one agent; the script; Stop, confirmed', async () => {
  const r = await run(flowSeed(F.small.detail), [
    { wait: 60 },
    { event: [{ t: 'toolcard', p: { title: 'review' } }, 'open'] }, { wait: 40 }, { snapshot: 'all' },
    { tap: { t: 'row', p: { title: 'The timeout is never cleared when the caller goes away' } } }, { wait: 60 }, { snapshot: 'agent' },
    { event: [{ t: 'nav' }, 'pop', { depth: 3 }] }, { wait: 40 },
    { tap: { t: 'row', p: { title: 'main.go' } } }, { wait: 40 }, { snapshot: 'answer' },
    { event: [{ t: 'nav' }, 'pop', { depth: 3 }] }, { wait: 40 },
    { tap: { t: 'row', p: { title: 'Script' } } }, { wait: 40 }, { snapshot: 'script' },
    { event: [{ t: 'nav' }, 'pop', { depth: 3 }] }, { wait: 40 },
    { tap: { t: 'button', p: { label: 'Stop' }, in: { t: 'toolbar' } } }, { wait: 40 },
  ]);
  const s = topScreen(r.snapshots.all), rows = (title) => all(find(s, { t: 'section', p: { title } }), { t: 'row' }).map((x) => [x.p.title, x.p.subtitle, x.p.detail, x.p.live]);
  const first = find(s, { t: 'row' });
  assert.deepEqual([s.p.title, first.p.title, first.p.subtitle, first.p.detail, first.p.live], ['review', 'Running', '1 waits for you, 1 failed, 197k tokens', '2:41', 'needs']);
  assert.deepEqual([find(s, { t: 'meter' }).p.value, find(s, { t: 'meter' }).p.max], [3, 6], 'those that are over');
  assert.deepEqual(all(s, { t: 'section' }).map((x) => [x.p?.title, x.p?.badge]).filter((x) => x[0]), [['Find', '2 of 3, 1:34'], ['Check', '0 of 3, 1:03'], ['Log', '3']]);
  assert.deepEqual(rows('Check')[0], ['A second start reuses the first one\'s buffer', 'Waits for you: bash: go test -race ./...', '1:03', 'needs'], 'who waits for a person is first');
  assert.deepEqual(rows('Find')[0].slice(0, 2), ['store/migrate.go', 'The model provider answered 529 three times.']);
  assert.equal(find(s, { t: 'button', p: { label: 'Stop' } }).p.confirm.destructive, true);
  const agent = topScreen(r.snapshots.agent);
  assert.deepEqual(find(agent, { t: 'kv' }).p.rows.map((x) => [x.label, x.value]), [['State', 'Running'], ['Phase', 'Check'], ['For', '1:03'], ['Steps', '5'], ['Tokens', '22k'], ['Began with', 'the whole conversation']]);
  assert.ok(find(agent, { t: 'button', p: { label: 'Open its conversation' } }));
  assert.ok(find(agent, { t: 'message', p: { role: 'assistant' } }), 'at work: its steps are there at once, read from its run');
  assert.equal(find(agent, { t: 'transcript' }), null, 'which would make a conversation of the page, its facts at the very edge of the screen');
  assert.equal(called(r, 'GET', /\/runs\/104\/view\?limit=60&bytes=131072$/).length, 1);
  assert.match(find(topScreen(r.snapshots.answer), { t: 'code' }).p.text, /The timeout is never cleared/, 'done: what it answered');
  assert.ok(find(topScreen(r.snapshots.answer), { t: 'button', p: { label: 'Show its steps' } }) && !find(topScreen(r.snapshots.answer), { t: 'message' }), 'its steps when asked for');
  assert.ok(find(topScreen(r.snapshots.script), { t: 'code' }).p.text.includes("phase('Check')"));
  const stop = called(r, 'POST', /\/runs\/12\/cancel$/);
  assert.equal(stop.length, 1);
  assert.deepEqual(JSON.parse(stop[0].body), { scope: 'subtree', reason: 'stopped from the tile' });
});

test('sixty agents: a phase names those at work and the last that failed; the screen too, what is done behind a line', async () => {
  const r = await run(flowSeed(F.big.detail), [{ wait: 60 }, { snapshot: 'card' }, { event: [{ t: 'toolcard', p: { title: 'migrate-handlers' } }, 'open'] }, { wait: 40 }, { snapshot: 'all' }, { tap: { t: 'row', p: { title: '24 done' } } }, { snapshot: 'done' }]);
  const c = line(r.snapshots.card, 'migrate-handlers');
  assert.deepEqual(phases(c).map(([t, d, , , kids]) => [t, d, kids.length]), [['Inventory', '1 of 1, 0:38', 0], ['Move', '24 of 38', 3 + 8], ['Verify', '9 of 21', 1 + 2], ['Report', 'not started', 0]]);
  const s = topScreen(r.snapshots.all), n = all(s, { t: 'row' }).length;
  assert.ok(n < 24, `${n} rows for sixty agents`);
  assert.deepEqual(all(s, { t: 'meter' }).map((m) => [m.p.label, m.p.detail, m.p.tone]), [['Agents', '34 of 60', 'warn'], ['Tokens', '1.8M of 2M', 'warn'], [undefined, '8 at work, 3 in line, 3 failed', 'warn'], [undefined, '2 at work, 9 in line, 1 failed', 'warn']]);
  assert.equal(all(topScreen(r.snapshots.done), { t: 'row' }).length, n + 24);
});

test('an app from before the plan\'s tags: the counts in the line, nothing it can\'t draw', async () => {
  const r = await run(flowSeed(F.failed.detail), [{ wait: 60 }, { snapshot: 'card' }], { caps: OLD });
  const c = card(r.snapshots.card);
  assert.deepEqual(find(c, { t: 'plan' }).p, { entries: [{ text: 'Find: 0 of 3, 3 failed', status: 'completed' }, { text: 'Check: not reached', status: 'pending' }] });
  assert.equal(find(c, { t: 'notice', p: { tone: 'danger' } }).p.text, F.failed.view.error);
});

test('eight subagents at once are folded, and their views are not read; a fork says so', async () => {
  const ids = [...Array(8).keys()];
  const seed = { me: ME, runs: [ROOT], views: { 9: { access: 'owner', run: ROOT, messages: [msg(1, 'user', 'look'), msg(2, 'assistant', '', { toolCalls: ids.map((i) => call('s' + i, 'subagent_spawn', { task: `part ${i}`, label: `Part ${i}`, ...(i ? {} : { fork: true }) })) }),
    ...ids.map((i) => msg(3 + i, 'tool', `(waiting for subagent #${20 + i}…)`, { toolCallId: 's' + i, name: 'subagent_spawn' }))],
  links: ids.map((i) => link(i + 1, 20 + i, 's' + i, { mode: 'fg', label: `Part ${i}`, child: { id: 20 + i, parentId: 9, rootId: 9, status: 'running', engine: '', llmCalls: 4, promptTokens: 9000, completionTokens: 1000, cachedTokens: 5000 } })) } } };
  const r = await run(seed, [{ wait: 60 }, { snapshot: 'c' }], { caps: BEFORE }); // (today's conversation folds them to a line: its own tests)
  const cards = all(r.snapshots.c.root || r.snapshots.c, { t: 'toolcard', p: { family: 'agent' } });
  assert.equal(cards.length, 8);
  assert.ok(cards.every((c) => !c.p.open && c.p.live === 'agent'));
  assert.deepEqual(cards[0].p.chips.map((x) => x.text), ['#20', 'fork', '5k tokens', 'running']);
  assert.equal(called(r, 'GET', /\/runs\/2\d\/view/).length, 0);
});

test('a workspace agent\'s view: the same line and the same screens', async () => {
  const conv = { messages: [wsMsg(1, 'user', 'which tiles keep customer data?'), wsMsg(2, 'assistant', '', { toolCalls: [wsCall('w1', 'workflow', { script: F.small.script })] }), wsMsg(3, 'tool', 'workflow #12 started', { toolCallId: 'w1', name: 'workflow' })],
    links: [{ ...link(1, 12, 'w1'), parentId: 1 }], run: { status: 'running' } };
  const seed = { sessions: fresh(SESSIONS).slice(0, 1), full: FULL, empty: EMPTY, cards: { 1: { ...fresh(CARDS), requests: [], agents: [], briefs: [], plan: [] } }, views: { 1: conv }, routes: [['GET', '/runs/12/workflow$', { ...F.small.detail, id: 12 }]] };
  void CONVERSATION;
  const r = await run(seed, [{ wait: 120 }, { call: ['push', { type: 'workflow', run: 12, root: 1, data: { run: 12, view: { ...F.small.view, id: 12 } } }] }, { wait: 60 }, { snapshot: 'card' },
    { event: [{ t: 'toolcard', p: { title: 'review' } }, 'open'] }, { wait: 40 }, { snapshot: 'all' }], { self: 'xbin/wsagent', setup: 'test/ws-native-stub.mjs', state: null });
  assert.ok(line(r.snapshots.card), 'the line');
  const s = find(r.snapshots.all, { t: 'screen', p: { title: 'review' } });
  assert.ok(s, 'every agent, pushed');
  assert.deepEqual(all(s, { t: 'section' }).map((x) => x.p?.title).filter(Boolean).slice(0, 2), ['Find', 'Check']);
});
