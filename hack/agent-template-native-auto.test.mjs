// hack/agent-template-native-auto.test.mjs — the Automations place of the
// agent template's app view (native/auto*.js): one list by when each runs,
// swipes with an undo, an automation's own screen, a schedule's form as picks
// (a cron line only under Custom), a trigger's and a channel's own parts.
// Rendered in node like hack/agent-template-native.test.mjs; what a row and a
// cron line say is hack/agent-template-auto-list and -cadence. Run by
// `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { runNative } from './xbn/node.mjs';
import { FULL, OLD } from './agent-template-native-caps.mjs';

const TPL = new URL('../builtin-templates/agent/', import.meta.url).pathname;
const NOW = Date.UTC(2026, 8, 21, 12), now = NOW / 1000;
const ME = { kind: 'user', user: 'admin', level: 'terminal', manager: true, halted: false, epochMs: 0 };
const PHONE = { ...FULL, width: 'compact', features: [...FULL.features, 'toast', 'undo', 'haptic', 'choose'] };
process.env.TZ = 'Europe/Warsaw'; // the person's clock (the machine's is the seed's autoZone)

async function run(seed, steps, { state = { hash: 'auto' }, caps = PHONE } = {}) {
  const r = await runNative({ caps, entry: TPL + 'native.js', data: { now: NOW, self: 'apps/agent', setup: TPL + 'test/native-stub.mjs', seed }, steps: [{ wait: 40 }, ...steps, { wait: 40 }], state });
  assert.equal(r.fatal, null);
  assert.deepEqual(r.errors, [], 'no runtime errors');
  assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), [], 'no diagnostics');
  r.app = r.calls; // what it asked of the app
  r.calls = (r.extra && r.extra.calls) || [];
  return r;
}
function all(root, m, out = [], inside = !m.in) {
  if (!root) return out;
  const hit = (n, q) => (!q.t || n.t === q.t) && Object.entries(q.p || {}).every(([k, v]) => JSON.stringify((n.p || {})[k]) === JSON.stringify(v));
  if (inside && hit(root, m)) out.push(root);
  const deeper = inside || hit(root, m.in);
  for (const c of root.c || []) all(c, m, out, deeper);
  return out;
}
const find = (tree, m) => all(tree.root || tree, m)[0] || null;
const called = (r, method, re) => r.calls.filter((c) => c.method === method && re.test(c.url)).map((c) => (c.body ? JSON.parse(c.body) : null));
const said = (r, what) => r.app.filter((c) => c.what === what);
const screens = (t) => all(t.root, { t: 'nav' })[0].c;
const top = (t) => { const s = screens(t); return s[s.length - 1]; };
const sheet = (t, title) => find(t, { t: 'sheet', p: { title } });
const LIST = { t: 'screen', p: { title: 'Automations' } };
const tap = (label, where) => ({ tap: { t: 'button', p: { label }, ...(where ? { in: where } : {}) } });
const pick = (label, value) => ({ event: [{ t: 'picker', p: { label } }, 'change', { value }] });
const kv = (scr) => Object.fromEntries((find(scr, { t: 'kv' }).p.rows).map((x) => [x.label, x.value]));

const AUTOS = () => [
  { kind: 'schedule', id: 3, name: 'digest', access: 'owner', owner: 'admin', enabled: true, mode: 'isolated', config: { cron: '0 9 * * *', goal: 'sum up', class: 'internal' }, unread: 2, runs: 4,
    next: now + 7200, lastRunAt: now - 3600, lastStatus: 'ok', last: { run: 20, text: 'Two orders came in.', ms: NOW - 3600000 } },
  { kind: 'schedule', id: 8, name: 'report', access: 'owner', owner: 'admin', enabled: true, mode: 'persistent', config: { cron: '0 8 1 1,7 *', goal: 'write it' }, next: now + 600, lastRunAt: now - 9000, lastStatus: 'error: llm-gw 502', runs: 1 },
  { kind: 'watcher', id: 4, name: 'prices', access: 'oversee', owner: 'bob', enabled: false, summary: '@every 1h', runs: 0 },
  { kind: 'channel', id: 5, name: 'slack', access: 'claim', enabled: false, summary: 'Acme on slack, via apps/slack', config: { adapter: 'apps/slack', platform: 'slack', accountName: 'Acme', connected: true, lastSeen: now - 60 } },
  { kind: 'channel', id: 7, name: 'support', access: 'owner', owner: 'admin', enabled: true, visibility: 'team', runs: 1, summary: 'x', config: { adapter: 'apps/tg', platform: 'telegram', accountName: 'Shop', connected: false, lastSeen: now - 900, pendingPeers: 1, failedDeliveries: 1, policy: {} } },
  { kind: 'trigger', id: 6, name: 'deploys', access: 'owner', owner: 'admin', enabled: true, mode: 'isolated', runs: 1, lastRunAt: now - 60, summary: 'a push from apps/webhooks', lastStatus: 'ok',
    config: { name: 'deploys', source: 'push', sourceRef: 'apps/webhooks', match: 'deploy', toolset: 'private', dataClass: 'public', goal: 'check it', mode: 'isolated', maxPerHour: 30 } },
];
const seedOf = (o = {}) => ({ me: ME, runs: [{ id: 20, title: '⏱ digest', status: 'idle' }], automations: AUTOS(), autoZone: 'Europe/Warsaw',
  autoRuns: { 3: [{ id: 20, title: '⏱ digest', activityMs: NOW - 5000, status: 'idle', unread: true, last: { role: 'assistant', text: 'Two orders came in. Both are paid.', ms: NOW } }, { id: 19, title: '⏱ digest', activityMs: NOW - 90000000, status: 'error', result: 'llm-gw 502' }],
    7: [{ id: 31, title: 'Dana', activityMs: NOW - 5000, status: 'idle', origin: 'channel', last: { role: 'assistant', text: 'We open at nine.', ms: NOW } }] },
  routes: [['GET', '/triggers/unmatched$', { items: [{ from: 'apps/webhooks', name: 'release', count: 2, at: now - 50 }] }],
    ['GET', '/triggers/6/events$', { events: [{ eventId: 'e1', topic: 'deploy.prod', at: now - 60, accepted: true, runId: 20 }, { eventId: 'e2', topic: 'deploy.dev', at: now - 30, accepted: false, reason: 'rate' }] }],
    ['GET', '/channels/\\d+/(peers|sessions|outbox.*)$', { peers: [], sessions: [], items: [] }],
    ['GET', '/channels/7/peers$', { peers: [{ peerId: 'U1', name: 'Ann', state: 'pending', codeExpires: now + 3600 }, { peerId: 'U2', name: 'Eve', state: 'blocked' }, { peerId: 'U3', name: 'Dan', state: 'allowed', trusted: true }] }],
    ['GET', '/channels/7/sessions$', { sessions: [{ key: 'chan:7:dm:U3', runId: 31 }] }],
    ['GET', '/channels/7/outbox', { items: [{ id: 9, kind: 'answer', body: { text: 'the offer' }, error: 'channel_not_found' }] }],
    ...(o.routes || [])], ...(o.seed || {}) });

test('one list: what needs you, then by when each runs, then on events, then paused; its filters by kind', async () => {
  const r = await run(seedOf(), [{ snapshot: 'all' }, { event: [{ t: 'picker', p: { style: 'chips' }, in: LIST }, 'change', { value: 'schedule' }] }, { snapshot: 'kind' }]);
  const l = top(r.snapshots.all);
  assert.deepEqual(all(l, { t: 'section' }).map((s) => [s.p.title, all(s, { t: 'row' }).map((x) => x.p.title)]),
    [['Needs you', ['slack', 'support']], ['Next', ['report', 'digest']], ['When something happens', ['deploys']], ['Paused', ['prices']], ['Events without a trigger', ['release']]]);
  assert.deepEqual(find(l, { t: 'picker', p: { style: 'chips' } }).p.options.map((o) => o.label), ['All', 'Schedules', 'Watchers', 'Triggers', 'Channels']);
  const row = (title) => find(l, { t: 'row', p: { title } }).p;
  assert.deepEqual([row('digest').subtitle, row('digest').text, row('digest').detailAt, row('digest').unread], ['Every day at 09:00', 'Two orders came in.', NOW + 7200000, true]);
  assert.deepEqual([row('report').subtitle, row('report').text, row('report').marks.map((m) => m.label)], ['On the 1st of January and July at 08:00', 'Failed: llm-gw 502', ['failed']]);
  assert.deepEqual([row('support').live, row('support').text], ['needs', 'Someone wants to pair, a reply was not delivered']);
  assert.equal(row('prices').subtitle, 'Every hour, bob\'s');
  assert.ok(!JSON.stringify(l).includes('* * *'), 'no cron line to read');
  assert.deepEqual(all(l, { t: 'menu', p: { label: 'New' } })[0].c.map((b) => b.p.label), ['Schedule', 'Watcher', 'Trigger', 'Channel']);
  assert.ok(all(l, { t: 'actions' }).every((a) => a.p.menu === 'press'), 'no ⋯ on a row');
  assert.deepEqual(all(top(r.snapshots.kind), { t: 'section' }).map((s) => (s.p || {}).title ?? ''), [''], 'one kind, all of it next: no header');
});

test('its states: grey rows while it is read, the one button that fills it, why it can\'t be read with a way to try', async () => {
  const wait = await run(seedOf({ seed: { hang: ['/automations$'] } }), []);
  assert.equal(all(top(wait.tree), { t: 'skeleton' }).length, 5);
  assert.equal(find(top(wait.tree), { t: 'progress' }), null);
  const none = await run(seedOf({ seed: { automations: [] }, routes: [['GET', '/triggers/unmatched$', { items: [] }]] }), []);
  assert.equal(find(top(none.tree), { t: 'button', p: { label: 'New schedule' }, in: { t: 'empty' } }).t, 'button');
  const bad = await run(seedOf({ routes: [['GET', '/automations$', { error: 'the agent is restarting' }, 503]] }), []);
  assert.deepEqual([find(top(bad.tree), { t: 'empty' }).p.text, !!find(top(bad.tree), { t: 'button', p: { label: 'Try again' } })], ['The agent is restarting', true]);
});

test('opened by its link, an automation is in front at once, before anything is read, and fills in place; Back meanwhile holds; one that can\'t be read says so', async () => {
  const at = (r, n) => screens(r.snapshots[n]).map((s) => s.p.title);
  const link = { state: { hash: 'auto=schedule:3' } };
  const wait = await run(seedOf({ seed: { hang: ['/automations$'] } }), [{ snapshot: 'one' }, { event: [{ t: 'nav' }, 'pop', { depth: 1 }] }, { wait: 20 }, { snapshot: 'back' }], link);
  assert.deepEqual(at(wait, 'one'), ['Automations', 'Schedule'], 'nothing slides in later over what a person does meanwhile');
  assert.equal(all(top(wait.snapshots.one), { t: 'skeleton' }).length, 4);
  assert.deepEqual(at(wait, 'back'), ['Automations']);
  const r = await run(seedOf(), [{ snapshot: 'one' }], link);
  assert.deepEqual(at(r, 'one'), ['Automations', 'digest']);
  assert.equal(called(r, 'GET', /\/automations\/schedule\/3\/runs/).length, 1, 'its runs, once');
  assert.equal(called(r, 'POST', /\/automations\/schedule\/3\/read$/).length, 1);
  const bad = seedOf({ routes: [['GET', '/automations$', { error: 'the agent is restarting' }, 503]] });
  for (const how of [link, { state: { nav: [], tab: 'auto', at: { kind: 'schedule', id: 3 } } }]) {
    const b = await run(bad, [], how);
    assert.deepEqual([find(top(b.tree), { t: 'empty' }).p.text, !!find(top(b.tree), { t: 'button', p: { label: 'Try again' } })], ['The agent is restarting', true]);
  }
});

test('a place comes back as it was left: an automation gone since is no news, one gone back from stays closed', async () => {
  const back = (id) => ({ state: { nav: [], tab: 'auto', at: { kind: 'schedule', id } } });
  const go = (key) => ({ event: [{ t: 'tabs' }, 'change', { key }] });
  const gone = await run(seedOf(), [], back(99));
  assert.deepEqual(screens(gone.tree).map((s) => s.p.title), ['Automations']);
  assert.equal(find(top(gone.tree), { t: 'notice' }), null);
  // (kept with the chats in front: read once its tab comes)
  const later = await run(seedOf(), [{ snapshot: 'at' }, { event: [{ t: 'nav' }, 'pop', { depth: 1 }] }, { wait: 20 }, go('chats'), { wait: 20 }, go('auto'), { wait: 20 }, { snapshot: 'again' }], back(3));
  assert.deepEqual(screens(later.snapshots.at).map((s) => s.p.title), ['Automations', 'digest']);
  assert.deepEqual(screens(later.snapshots.again).map((s) => s.p.title), ['Automations'], 'the list, where it was left');
});

test('a row\'s swipes: run now, pause with an undo that puts it back, delete asked first', async () => {
  const at = (title) => ({ t: 'row', p: { title } });
  const r = await run(seedOf(), [tap('Run now', at('digest')), { wait: 20 }, tap('Pause', at('digest')), { wait: 20 }, { snapshot: 'end' }]);
  assert.deepEqual(called(r, 'POST', /\/schedules\/3\/trigger$/), [null]);
  assert.deepEqual(called(r, 'PUT', /\/schedules\/3$/), [{ enabled: false }]);
  const row = find(top(r.snapshots.end), at('digest'));
  const [lead, trail] = [all(row, { t: 'actions', p: { edge: 'leading' } })[0], all(row, { t: 'actions' }).find((a) => !a.p.edge)];
  assert.deepEqual([lead.p.full, lead.c.map((b) => b.p.label)], [true, ['Run now']]);
  assert.deepEqual([trail.p.full, trail.c.map((b) => [b.p.label, b.p.place ?? 'both'])], [true, [['Pause', 'both'], ['Edit', 'menu'], ['Delete', 'both']]]);
  assert.deepEqual(trail.c[2].p.confirm, { title: 'Delete "digest"?', message: 'Its runs stay.', label: 'Delete', destructive: true });
  assert.deepEqual(all(find(top(r.snapshots.end), at('prices')), { t: 'button' }).map((b) => b.p.label), ['Resume', 'Delete'], 'a manager over another\'s: off, or away');
  assert.deepEqual(said(r, 'toast').map((c) => [c.args.text, !!c.args.undo]), [['Started', false], ['Paused', true]], 'said, with a way back');
});

test('a schedule: when next and how the last went, what it is told, its runs by what they came to; opening it reads them', async () => {
  const r = await run(seedOf(), [{ snapshot: 'one' }, { tap: { t: 'row', p: { title: 'Two orders came in' } } }, { wait: 30 }, { snapshot: 'run' }, { event: [{ t: 'nav' }, 'pop', { depth: 2 }] }, { wait: 30 }, { snapshot: 'back' }], { state: { hash: 'auto=schedule:3' } });
  const s = top(r.snapshots.one);
  assert.deepEqual([s.p.title, s.p.subtitle], ['digest', 'Every day at 09:00']);
  assert.deepEqual(all(s, { t: 'time' }).map((t) => t.p.at).slice(0, 1), [NOW + 7200000], 'the app words the moment');
  assert.equal(find(s, { t: 'button', p: { label: 'Run now' }, in: { t: 'toolbar' } }).p.style, 'filled');
  assert.deepEqual(all(find(s, { t: 'section', p: { title: 'Runs' } }), { t: 'row' }).map((x) => [x.p.title, x.p.subtitle]), [['Two orders came in', 'Both are paid.'], ['Failed: llm-gw 502', undefined]]);
  assert.deepEqual(kv(s), { When: 'Every day at 09:00', Chat: 'New each time', Class: 'Internal', 'Seen by': 'You alone' });
  assert.ok(called(r, 'POST', /\/automations\/schedule\/3\/read$/).length);
  assert.deepEqual(screens(r.snapshots.run).map((x) => x.p.title), ['Automations', 'digest', 'digest'].map((x, i) => (i === 2 ? screens(r.snapshots.run)[2].p.title : x)), 'a run is pushed over it');
  assert.ok(find(top(r.snapshots.run), { t: 'composer' }), 'the run, open');
  assert.deepEqual(screens(r.snapshots.back).map((x) => x.p.title), ['Automations', 'digest']);
  const f = await run(seedOf(), [tap('Run again')], { state: { hash: 'auto=schedule:8' } });
  assert.deepEqual(called(f, 'POST', /\/schedules\/8\/trigger$/), [null], 'one that failed: why, and again');
});

const GOAL = { t: 'field', p: { kind: 'multiline' }, in: { t: 'sheet' } };
test('a new schedule: a sheet with the caret in it, picks in place of a cron line; Create once there is something to create', async () => {
  const r = await run(seedOf(), [tap('Schedule'), { snapshot: 'open' }, { input: [GOAL, 'post the standup'] }, pick('Repeats', 'week'), { event: [{ t: 'picker', p: { label: 'Days' } }, 'select', { values: [5, 1] }] },
    { event: [{ t: 'field', p: { label: 'At' } }, 'change', { value: '08:30' }] }, pick('Class', 'coding'), { snapshot: 'filled' }, tap('Create'), { wait: 30 }, { snapshot: 'made' }]);
  const open = sheet(r.snapshots.open, 'New schedule');
  assert.ok(!open.p.hold, 'nothing typed: a swipe closes it');
  assert.ok(find(open, { t: 'field', p: { kind: 'multiline' } }).p.focus);
  assert.equal(find(open, { t: 'button', p: { label: 'Create' } }).p.disabled, true);
  assert.equal(find(open, { t: 'field', p: { label: 'Cron' } }), null);
  assert.deepEqual(find(open, { t: 'picker', p: { label: 'Repeats' } }).p.options.map((o) => o.label), ['Daily', 'Weekdays', 'Weekly', 'Monthly', 'Hourly', 'Minutes', 'Custom']);
  const f = sheet(r.snapshots.filled, 'New schedule');
  assert.equal(f.p.hold, true, 'something unsaved: it holds');
  assert.equal(find(f, { t: 'row', p: { title: 'First run' } }).p.detailAt, Date.UTC(2026, 8, 25, 6, 30), 'Friday, 08:30 in Warsaw');
  assert.deepEqual(called(r, 'POST', /\/schedules$/), [{ name: '', cron: '30 8 * * 1,5', goal: 'post the standup', mode: 'isolated', visibility: 'private', watcher: false, class: 'coding', toolset: 'web', targetRun: 0 }]);
  assert.equal(all(r.snapshots.made.root, { t: 'sheet' }).length, 0);
  assert.equal(screens(r.snapshots.made).length, 2, 'and it is open');
});

test('the time in the form is the person\'s own, on a machine with another clock', async () => {
  const r = await run(seedOf({ seed: { autoZone: 'UTC' } }), [{ snapshot: 'list' }, tap('Schedule'), { input: [GOAL, 'x'] }, tap('Create')]);
  assert.deepEqual(called(r, 'POST', /\/schedules$/).map((b) => b.cron), ['CRON_TZ=Europe/Warsaw 0 9 * * *']);
  assert.equal(find(top(r.snapshots.list), { t: 'row', p: { title: 'digest' } }).p.subtitle, 'Every day at 09:00 UTC', 'one without a zone is the machine\'s, and says so');
});

test('what the picks can\'t say opens under Custom, said in words; a wrong line says why and can\'t be saved', async () => {
  const cron = { t: 'field', p: { label: 'Cron' } };
  const r = await run(seedOf(), [tap('Edit', { t: 'toolbar' }), { snapshot: 'open' }, { input: [cron, '0 25 * * *'] }, { snapshot: 'wrong' }, { input: [cron, '0 6 1 1,7 *'] }, { snapshot: 'right' }, tap('Save')], { state: { hash: 'auto=schedule:8' } });
  const f = (n) => sheet(r.snapshots[n], 'Edit schedule');
  assert.equal(find(f('open'), { t: 'picker', p: { label: 'Repeats' } }).p.value, 'custom');
  assert.equal(find(f('open'), cron).p.value, '0 8 1 1,7 *');
  assert.ok(find(f('open'), { t: 'row', p: { title: 'On the 1st of January and July at 08:00' } }));
  assert.equal(find(f('open'), { t: 'button', p: { label: 'Save' } }).p.disabled, true, 'nothing changed yet');
  assert.equal(find(f('open'), { t: 'picker', p: { label: 'Class' } }), null, 'fixed when it was made');
  assert.deepEqual([find(f('wrong'), cron).p.error, find(f('wrong'), { t: 'button', p: { label: 'Save' } }).p.disabled], ['One of the five is out of range', true]);
  assert.ok(find(f('right'), { t: 'row', p: { title: 'On the 1st of January and July at 06:00' } }));
  assert.equal(called(r, 'PUT', /\/schedules\/8$/)[0].cron, '0 6 1 1,7 *');
});

test('a sheet with something unsaved asks before it goes', async () => {
  const S = { t: 'sheet', p: { title: 'New schedule' } };
  const r = await run(seedOf(), [tap('Schedule'), { input: [GOAL, 'x'] }, { event: [S, 'attempt', {}] }, { wait: 20 }, { snapshot: 'asked' }]);
  assert.deepEqual(said(r, 'choose').map((c) => [c.args.title, c.args.options.map((o) => o.label)]), [['Leave without saving?', ['Discard', 'Go on editing']]]);
  assert.ok(sheet(r.snapshots.asked, 'New schedule'), 'there until it is answered');
});

test('a trigger: what starts it and whether it arrives, its events, the line to copy while nothing has; the firewall holds Save', async () => {
  const r = await run(seedOf(), [{ snapshot: 'one' }, tap('Edit', { t: 'toolbar' }), pick('Class', 'web'), pick('Takes', 'private'), { snapshot: 'clash' }], { state: { hash: 'auto=trigger:6' } });
  const s = top(r.snapshots.one);
  assert.equal(s.p.subtitle, 'When webhooks sends deploy…');
  assert.ok(all(s, { t: 'text' }).some((t) => t.p.text === 'Connected'));
  assert.deepEqual(all(find(s, { t: 'section', p: { title: 'Events' } }), { t: 'row' }).map((x) => [x.p.title, x.p.subtitle]), [['deploy.prod', 'Ran'], ['deploy.dev', 'Not run: over its hourly cap']]);
  assert.equal(find(s, { t: 'code' }), null, 'it arrives: nothing to do');
  assert.deepEqual([kv(s).From, kv(s).Takes, kv(s)['At most']], ['apps/webhooks', 'Public data', '30 an hour']);
  const f = sheet(r.snapshots.clash, 'Edit trigger');
  assert.match(find(f, { t: 'notice', p: { tone: 'danger' } }).p.text, /^Its answers leave the workspace/);
  assert.equal(find(f, { t: 'button', p: { label: 'Save' } }).p.disabled, true);

  const quiet = AUTOS(); quiet[5].lastRunAt = 0;
  const q = await run(seedOf({ seed: { automations: quiet } }), [{ snapshot: 'one' }, { event: [{ t: 'nav' }, 'pop', { depth: 1 }] }, tap('Create a trigger'), { snapshot: 'form' }, { input: [GOAL, 'read it'] }, tap('Create')], { state: { hash: 'auto=trigger:6' } });
  assert.equal(find(top(q.snapshots.one), { t: 'code' }).p.text, 'bx bind apps/webhooks agents=apps/agent');
  assert.deepEqual(find(top(q.snapshots.one), { t: 'button', p: { label: 'Share this line' } }).p.action, { share: { text: 'bx bind apps/webhooks agents=apps/agent' } });
  const g = sheet(q.snapshots.form, 'New trigger');
  assert.deepEqual([find(g, { t: 'field', p: { label: 'Tile' } }).p.value, find(g, { t: 'field', p: { label: 'Topic starts with' } }).p.value], ['apps/webhooks', 'release'], 'made of what came');
  assert.equal(called(q, 'POST', /\/triggers$/)[0].name, 'release');
});

test('a channel: whether it is connected, who waits and what was not delivered answered on the row, its people, its rules; one to claim', async () => {
  const r = await run(seedOf(), [{ snapshot: 'one' }, tap('Allow', { t: 'row', p: { title: 'Ann' } }), { wait: 20 }, tap('Send again', { t: 'row', p: { title: 'the offer' } }), { wait: 20 },
    { tap: { t: 'row', p: { title: 'People' } } }, { snapshot: 'people' }, { event: [{ t: 'nav' }, 'pop', { depth: 2 }] }, tap('Rules', { t: 'toolbar' }), pick('From', 'open'), { snapshot: 'rules' }, tap('Save'), { wait: 20 }, { snapshot: 'saved' }], { state: { hash: 'auto=channel:7' } });
  const s = top(r.snapshots.one);
  assert.ok(all(s, { t: 'text' }).some((t) => t.p.text === 'Not connected' && t.p.tone === 'warn'));
  assert.deepEqual(all(find(s, { t: 'section', p: { title: 'Conversations' } }), { t: 'row' }).map((x) => [x.p.title, x.p.subtitle]), [['Dana', 'We open at nine.']]);
  assert.ok(find(s, { t: 'button', p: { label: 'Start afresh' }, in: { t: 'row', p: { title: 'Dana' } } }));
  assert.deepEqual(called(r, 'PUT', /\/channels\/7\/peers\/U1$/), [{ state: 'allowed' }]);
  assert.equal(called(r, 'POST', /\/channels\/7\/outbox\/9\/retry$/).length, 1);
  const people = top(r.snapshots.people);
  assert.deepEqual(all(find(people, { t: 'section', p: { title: 'Known' } }), { t: 'row' }).map((x) => [x.p.title, x.p.subtitle]), [['Eve', 'Blocked, U2'], ['Dan', 'U3']]);
  assert.equal(sheet(r.snapshots.rules, 'Rules').p.hold, true);
  assert.equal(called(r, 'PUT', /\/channels\/7$/)[0].policy.dm.policy, 'open');
  assert.equal(sheet(r.snapshots.saved, 'Rules'), null);

  const c = await run(seedOf(), [{ snapshot: 'one' }, tap('Claim…'), { snapshot: 'form' }, tap('Claim', { t: 'sheet' })], { state: { hash: 'auto=channel:5' } });
  assert.equal(find(top(c.snapshots.one), { t: 'notice' }).p.title, 'Not claimed yet');
  const web = find(sheet(c.snapshots.form, 'Claim'), { t: 'picker', p: { label: 'Everyone' } });
  assert.deepEqual([web.p.value, web.p.options.map((o) => o.value)], ['web', ['web', 'coding']], 'everyone\'s: classes that reach outside and nothing within');
  assert.equal(called(c, 'POST', /\/channels\/5\/claim$/).length, 1);
});

test('an app from before these controls draws it all the same: no chips, menus for picks, its ⋯ on a row', async () => {
  const r = await run(seedOf(), [{ snapshot: 'list' }, tap('Schedule'), { snapshot: 'form' }], { caps: OLD });
  assert.equal(find(r.snapshots.list, { t: 'picker', p: { style: 'chips' } }), null);
  assert.ok(find(r.snapshots.list, { t: 'row', p: { title: 'digest' } }));
  assert.equal(find(sheet(r.snapshots.form, 'New schedule'), { t: 'picker', p: { label: 'Repeats' } }).p.style, 'menu');
  const s = await run(seedOf(), [{ wait: 10 }], { caps: OLD, state: { hash: 'auto=channel:7' } });
  assert.deepEqual(all(top(s.tree), { t: 'stack', p: { axis: 'h', gap: 's' } })[0].c.map((b) => b.p.label), ['Allow', 'Block']);
});
