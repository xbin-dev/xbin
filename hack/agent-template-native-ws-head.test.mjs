// hack/agent-template-native-ws-head.test.mjs — the workspace agent's bar in
// the app and what its session uses (D412): the title that is the switcher,
// no menu of the view's own where the app's bar has it, the scope, the model
// and the context as three controls in the composer's own row, each with its
// sheet (builtin-templates/agent/native/ws-uses.js, the words
// ws/head-words.js), and what an app from before gets instead. Rendered in
// node (hack/agent-template-ws-run.mjs). Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { FULL, EMPTY, fresh } from '../builtin-templates/agent/test/ws-stub.mjs';
import { W } from '../builtin-templates/agent/ws/words.js';
import { installHooks } from './xbn/hooks.mjs';
import { run, all, find, sent, json, talking, seedOf, app, EARLIER, BEFORE } from './agent-template-ws-run.mjs';

installHooks(); // /vendor/<name> as xbind serves it
const { TIPS, DOCS } = await import('../builtin-templates/agent/ws/head-words.js');

const row = (tree) => find(find(tree, { t: 'composer' }), { t: 'toolbar' });
const ctl = (icon) => ({ t: 'button', p: { icon }, in: { t: 'composer' } });
const budget = (over = {}) => ({ tokens: 984576, inUse: 31234, window: 1048576, windowFrom: 'listed', overheadTokens: 12000, known: true, ...over });
const withBudget = (b, over = {}) => talking({ conn: { 1: { connection: { counts: FULL.counts }, summary: FULL.counts.summary, model: 'hosted/big', handle: 'h1', budget: b } }, ...over });

test('one bar: the session\'s name, a control that opens the sessions; no menu of the view\'s own, no line over the conversation', async () => {
  const r = await run(withBudget(budget()), [{ snapshot: 'bar' }, { event: { k: { t: 'screen' }, type: 'title' } }]);
  const s = find(r.snapshots.bar, { t: 'screen' });
  assert.equal(s.p.title, 'Main');
  assert.ok(s.e.includes('title'));
  assert.deepEqual(s.c.filter((x) => x.t === 'toolbar' || x.t === 'connection'), [], 'the app\'s own ⋯ and Approvals stand there (agent.menu)');
  assert.ok(find(r.tree, { t: 'sheet', p: { title: 'Sessions' } }));
  for (const word of ['Pause', 'Resume', 'Diagnose', 'Preferences', 'What my agent did', '·']) assert.ok(!json(r.tree).includes(word), word);
});

test('what the session uses: agents, scope, model, context, each a value with words for VoiceOver', async () => {
  const r = await run(withBudget(budget()));
  const bs = all(row(r.tree), { t: 'button' });
  assert.deepEqual(bs.map((b) => [b.p.icon, b.p.label]), [['box', '1 needs you'], ['plug', '3 of 6'], ['cpu', 'big'], ['chart', 'Context 31k / 985k']]);
  assert.deepEqual(bs.map((b) => b.p.spoken), ['Tile agents: 1 needs you, 1 working', 'Scope: 3 tiles in 2 orgs connected, 3 not connected', 'Model: big', undefined]);
  assert.deepEqual(bs[3].p.gauge, { value: 31234 / 984576 }, 'a ring to the budget, its colour the app\'s');
  // the window not listed, or not known yet: the warning's tone, and said
  const assumed = await run(withBudget(budget({ tokens: 55000, windowFrom: 'assumed' })));
  assert.deepEqual([find(assumed.tree, ctl('chart')).p.gauge.tone, find(assumed.tree, ctl('chart')).p.label], ['warn', 'Context 31k / 55k, window not listed']);
  const unknown = await run(withBudget(budget({ tokens: 0, known: false, windowFrom: 'unknown' })));
  assert.deepEqual(find(unknown.tree, ctl('chart')).p.gauge, { value: 0, tone: 'warn' });
  // a backend that doesn't say what is in use: no gauge
  assert.equal(find((await run(withBudget({ tokens: 198144, window: 262144 }))).tree, ctl('chart')), null);
});

test('paused: the row stays, nothing is sent; the app\'s bar says it', async () => {
  const state = { user: 'ana', mode: 'workspace', delegation: { workspace: true, paused: true }, models: { default: 'hosted/big', models: [{ id: 'hosted/big', name: 'big' }] } };
  const r = await run(talking({ state }));
  assert.equal(find(r.tree, { t: 'composer' }).p.disabled, true);
  assert.ok(find(r.tree, ctl('plug')));
  assert.equal(find(r.tree, { t: 'notice', has: 'aused' }), null);
});

test('Scope: the counts and what reaches out as facts, orgs unfolding to tiles in their four states, ticks staged until Apply', async () => {
  const r = await run(talking(), [{ tap: ctl('plug') }, { snapshot: 'open' },
    { tap: { t: 'row', p: { title: 'Price list' } } }, { snapshot: 'staged' }, { tap: { t: 'button', p: { label: 'Apply' } } }, { wait: 200 }]);
  const sheet = find(r.snapshots.open, { t: 'sheet', p: { title: 'Scope' } });
  assert.equal(sheet.p.open, true);
  const rows = (title) => find(sheet, { t: 'row', p: { title } });
  const [facts] = all(sheet, { t: 'section' });
  assert.deepEqual([facts.p.title, facts.p.tip], ['3 tiles in 2 orgs', { text: TIPS.scope, doc: DOCS.scope }]);
  assert.deepEqual(all(facts, { t: 'row' }).map((x) => [x.p.title, x.p.detail]), [['2 blocked', undefined], ['1 hidden by you', undefined], ['Web', 'asks you each time']]);
  const sales = find(sheet, { t: 'section', p: { title: 'Sales' } });
  assert.equal(sales.p.badge, '2 of 3');
  assert.equal(find(sales, { t: 'row', p: { title: 'All of Sales' } }).p.icon, 'minus-square', 'a mixed box: some of its tiles');
  assert.equal(rows('Orders').p.icon, 'check-square');
  assert.deepEqual([rows('Price list').p.icon, rows('Price list').p.detail], ['square', 'hidden by you']);
  // blocked stays blocked whatever is ticked: its row is disabled, the org's sentence is said once
  assert.deepEqual([rows('Ledger').p.detail, rows('Ledger').p.disabled, rows('Ledger').p.icon], ['blocked', true, 'lock']);
  const finance = find(sheet, { t: 'section', p: { title: 'Finance' } });
  assert.equal(all(finance, { t: 'notice' }).length, 1);
  assert.match(find(finance, { t: 'notice' }).p.text, /^Finance allows private models only \(pinned by a workspace admin\)\.$/);
  assert.match(rows('Supplier portal').p.subtitle, /by its share apps\/\*/);
  assert.equal(find(sheet, { t: 'text' }), null, 'nothing explains the sheet');
  assert.equal(find(sheet, { t: 'button', p: { label: 'Apply' } }).p.disabled, true, 'nothing staged yet');
  assert.equal(find(sheet, { t: 'toolbar' }).p.place, 'bottom', 'Apply and Cancel where the thumb is');
  // a tick is staged…
  const st = find(r.snapshots.staged, { t: 'sheet' });
  assert.equal(find(st, { t: 'row', p: { title: 'Price list' } }).p.icon, 'check-square');
  assert.equal(find(st, { t: 'button', p: { label: 'Apply' } }).p.disabled, false);
  assert.equal(sent(r, 'PATCH', /\/ws\/sessions\/1$/).length, 1, '…and sent only by Apply');
  // every allowed tile ticked is "everything the rules allow": null
  assert.deepEqual(JSON.parse(sent(r, 'PATCH', /\/ws\/sessions\/1$/)[0].body), { scope: null });
  assert.equal(find(r.tree, { t: 'sheet' }), null, 'applied: the sheet closes');
});

test('Model: the what-if first, then the switch; one the conversation\'s data refuses offers a new session', async () => {
  const state = { user: 'ana', mode: 'workspace', delegation: { workspace: true, paused: false }, models: { default: 'hosted/big',
    models: [{ id: 'hosted/big', name: 'big', where: 'hosted', window: 262144, windowFrom: 'listed' }, { id: 'local/llama', name: 'local-llama', private: true, where: 'your organisation’s own server', windowFrom: 'assumed' }] } };
  const whatIf = { 'local/llama': { backend: { model: 'local/llama', connects: 2, disconnects: 0, allowed: true, counts: { summary: '5 tiles in 3 orgs connected, 1 not connected' } },
    full: { model: { upstream: 'local', model: 'llama', private: true }, connect: [{ tile: 'finance/ledger', name: 'Ledger' }, { tile: 'apps/supplier', name: 'Supplier portal' }], disconnect: [] } } };
  const steps = [{ tap: ctl('cpu') }, { snapshot: 'open' }, { tap: { t: 'row', p: { title: 'local-llama' } } }, { wait: 100 }, { snapshot: 'whatif' },
    { tap: { t: 'button', p: { label: 'Switch model' } } }, { wait: 200 }];
  const r = await run(talking({ state, whatIf }), steps);
  const list = all(find(r.snapshots.open, { t: 'sheet', p: { title: 'Model' } }), { t: 'row' });
  assert.deepEqual(list.map((x) => [x.p.icon, x.p.title, x.p.subtitle, x.p.detail, x.p.tone, !!x.p.selected]),
    [['cpu', 'big', 'current, hosted', '262k', undefined, true], ['lock', 'local-llama', 'private, your organisation’s own server', 'not listed', 'warn', false]]);
  const w = find(r.snapshots.whatif, { t: 'sheet' });
  assert.ok(find(w, { t: 'section', p: { title: 'If you switch to llama (private)' } }));
  assert.deepEqual([find(w, { t: 'row', p: { title: 'Connects 2 tiles' } }).p.subtitle, !!find(w, { t: 'row', p: { title: 'Disconnects none' } })], ['Ledger, Supplier portal', true]);
  assert.ok(find(w, { t: 'text', p: { text: '5 tiles in 3 orgs connected, 1 not connected' } }));
  assert.equal(sent(r, 'PATCH', /\/ws\/sessions\/1$/).filter((c) => JSON.parse(c.body).model === 'local/llama').length, 1);
  // refused: the conversation holds data the model may not see
  const no = await run(talking({ state, whatIf, taint: ['local/llama'] }), [...steps, { snapshot: 'refused' }, { tap: { t: 'button', p: { label: 'Start a new session on llama' } } }, { wait: 200 }]);
  const x = find(no.snapshots.refused, { t: 'sheet' });
  assert.equal(find(x, { t: 'screen' }).p.title, 'This session can’t move to llama');
  assert.deepEqual(all(x, { t: 'button' }).map((b) => [b.p.label, b.p.role]), [['Start a new session on llama', 'primary'], ['Stay on big', undefined]]);
  assert.deepEqual(JSON.parse(sent(no, 'POST', /\/ws\/sessions$/).pop().body), { from: 1, model: 'local/llama' });
});

test('Context: the bar to the budget with the agent\'s own part marked, the figures, Summarise now', async () => {
  const r = await run(withBudget(budget({ setting: 984576 })), [{ tap: ctl('chart') }, { snapshot: 'open' }, { tap: { t: 'button', p: { label: 'Summarise now' } } }, { wait: 200 }]);
  const sheet = find(r.snapshots.open, { t: 'sheet', p: { title: 'Context' } });
  const m = find(sheet, { t: 'meter' });
  assert.deepEqual([m.p.kind, m.p.value, m.p.max, m.p.detail, m.p.tone], ['bar', 31234, 984576, '31k / 985k', undefined]);
  assert.deepEqual(m.p.marks.map((k) => k.at), [12000], 'its one mark: the agent\'s own part');
  assert.equal(find(sheet, { t: 'section' }).p.tip.text, TIPS.context);
  assert.deepEqual(all(sheet, { t: 'row' }).map((x) => [x.p.title, x.p.detail, x.p.subtitle]), [['Instructions and tools', '12k', undefined], ['Conversation', '19k', undefined], ['Window', '1.05M', undefined], ['Workspace limit', '985k', undefined]]);
  assert.equal(sent(r, 'POST', /\/runs\/1\/compact$/).length, 1);
  assert.equal(find(r.tree, { t: 'sheet' }), null, 'done: the sheet closes');
  // a window its provider doesn't list: the warning, and what an admin can do about it
  const a = await run(withBudget(budget({ tokens: 55000, windowFrom: 'assumed' })), [{ tap: ctl('chart') }]);
  const win = find(a.tree, { t: 'row', p: { title: 'Window' } });
  assert.deepEqual([win.p.detail, win.p.icon, win.p.tone], ['not listed', 'warning', 'warn']);
  assert.match(win.p.subtitle, /An admin can set it/);
  // nothing said yet: nothing to summarise
  const none = { ...withBudget(budget()), views: {}, cards: {} };
  assert.equal(find((await run(none, [{ tap: ctl('chart') }])).tree, { t: 'button', p: { label: 'Summarise now' } }).p.disabled, true);
});

test('an app from before: its own menu is behind a shield, so the view keeps a short one, Sessions a button, one line for what it uses', async () => {
  const r = await run(withBudget(budget()), [{ snapshot: 'bar' }, { tap: { t: 'button', p: { label: W.whatCanItDo }, in: { t: 'menu' } } }, { wait: 50 }, { snapshot: 'can' }, { event: { k: { t: 'sheet' }, type: 'dismiss' } },
    { event: { k: { t: 'connection' }, type: 'model' } }, { snapshot: 'model' }], { caps: EARLIER });
  const s = find(r.snapshots.bar, { t: 'screen' });
  const [bar] = s.c.filter((x) => x.t === 'toolbar');
  assert.deepEqual(bar.c.map((x) => x.p.label), ['1 needs you, 1 working', 'Sessions', 'More']);
  assert.deepEqual(all(bar, { t: 'button', in: { t: 'menu' } }).map((x) => x.p.label), ['Notebook', W.whatCanItDo], 'none of what its shield has');
  assert.deepEqual(s.c.find((x) => x.t === 'connection').p, { connected: '3 connected', not: '3 not', model: '31k / 985k, big', private: false,
    label: 'Scope: 3 tiles in 2 orgs connected, 3 not connected. Model: big. Context: 31k / 985k' });
  assert.equal(find(find(r.snapshots.bar, { t: 'composer' }), { t: 'toolbar' }), null, 'its composer has no row');
  assert.ok(find(r.snapshots.can, { t: 'sheet', p: { title: W.whatCanItDo } }));
  assert.ok(find(r.snapshots.model, { t: 'sheet', p: { title: 'Model' } }));
  // …and one before the connection line, or beside no agent chrome at all, still draws
  for (const caps of [BEFORE, app('compact', false)]) assert.ok(find((await run(seedOf({ empty: fresh(EMPTY) }), [], { caps })).tree, { t: 'composer' }));
});
