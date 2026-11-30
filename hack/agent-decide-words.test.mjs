// hack/agent-decide-words.test.mjs — deny with words and group decisions
// (D269): web/agent-decide-words.js. Run with `make js-test`.
import test from 'node:test';
import assert from 'node:assert/strict';
import * as D from '../web/agent-decide-words.js';
import * as R from '../web/agent-row-words.js';

const noDot = (v, what) => assert.ok(!JSON.stringify(v).includes('·'), `${what}: no "·" in what a person reads`);

test('a note: trimmed plain text within xbind\'s bound, or nothing to send', () => {
  assert.deepEqual(D.noteOf('  Only invoice 2.\n'), { body: { note: 'Only invoice 2.' }, too: 0 });
  assert.deepEqual(D.noteOf('line one\nline\ttwo'), { body: { note: 'line one\nline\ttwo' }, too: 0 });
  for (const bad of ['', '   ', '\n\t', 'a\u0007b', 'a\u001bb']) assert.equal(D.noteOf(bad).body, null, JSON.stringify(bad));
  const long = 'é'.repeat(1001); // 2002 bytes
  assert.deepEqual(D.noteOf(long), { body: null, too: 2002 });
  assert.equal(D.NOTE.long(2002), '2,002 of 2,000 bytes: make it shorter to send it');
  assert.ok(D.noteOf('x'.repeat(2000)).body);
  noDot(D.NOTE, 'the note words');
});

const at = (s) => `2026-11-30T${s}Z`;
const call = (id, o = {}) => ({ id, kind: 'call', state: 'pending', method: 'POST', target: `/api/apps/mail/${id}`, tile: 'apps/mail', contentType: 'application/json',
  body: '{"a":1}', bodyShown: true, bodySize: 7, created: at(`10:0${id.length % 10}:00`), expires: at('23:00:00'), session: 'h1',
  preview: { class: 'tile-write', reversible: false, tile: 'apps/mail', owner: 'user:ada', level: 'write', role: 'writer', standing: { call: 'x', tile: 'y' } }, ...o });

test('what a row may be selected for: its own Allow once all of it is on screen, Deny for any row that decides', () => {
  const store = { state: { workspace: true }, requests: [call('r1'), call('r2', { preview: { ...call('r2').preview, warnings: ['PUBLIC'] } })], failed: [], changesets: [], sessions: [] };
  const [a, b] = R.rows(store);
  assert.equal(D.pickable(a, 'send'), 'allow');
  assert.equal(D.pickable(a, 'show'), '', 'its text not shown whole yet: not selectable');
  assert.equal(D.pickable(b, 'none'), 'deny', 'no Allow on its row (a warning): Deny selected only');
  assert.equal(D.pickable({ kind: 'session', deny: '' }, 'none'), '', 'decides nothing');
  assert.equal(D.pickable({ ...a, stopped: 'paused' }, 'send'), 'deny', 'stopped: no Allow, Deny still');
  // a selection is held to what its row sends: another body, or no Allow, drops it
  assert.notEqual(D.pickSig(a), D.pickSig({ ...a, allow: { ...a.allow, body: { grant: 'once', x: 1 } } }));
  assert.equal(D.pickSig(b), 'deny');
});

test('the bar: two or more selected; Allow selected only where every one offers its own Allow', () => {
  const rows = [{ id: 'a' }, { id: 'b' }, { id: 'c' }];
  assert.equal(D.barFor(rows, new Set(['a']), new Map([['a', 'allow']])), null);
  assert.deepEqual(D.barFor(rows, new Set(['a', 'b']), new Map([['a', 'allow'], ['b', 'allow']])), { count: 2, allow: 'Allow selected (2)', deny: 'Deny selected (2)', why: '', signin: null });
  assert.deepEqual(D.barFor(rows, new Set(['a', 'b', 'c']), new Map([['a', 'allow'], ['b', 'deny'], ['c', 'allow']])),
    { count: 3, allow: '', deny: 'Deny selected (3)', why: 'One selected is not allowed from the list: Deny, or Review…', signin: null });
  assert.equal(D.barFor(rows, new Set(['a', 'gone']), new Map([['a', 'allow']])), null, 'a row that left the list is no longer selected');
  noDot(D.GROUP.notAll(2), 'the bar');
});

// a tile agent's start in the shape this xbind files it: its Start accepts the saved sign-in it names (D268)
const HS = [{ id: 'claude', name: 'Claude Code', defaultMode: 'auto', modelsKnown: false, net: 'none', signIn: 'connector',
  modes: [{ id: 'default', name: 'Default', asks: true }, { id: 'auto', name: 'Auto', asks: false }], models: [{ id: '' }, { id: 'sonnet', from: 'connector' }] }];
const start = (id, sid, s = {}) => ({ id, kind: 'session', state: 'pending', method: 'POST', target: '/api/xbin/term/sessions', tile: `apps/${id}`, bodyShown: true, session: 'h1',
  body: JSON.stringify({ cwd: `apps/${id}`, kind: 'agent', prompt: 'Goal: one more export.' }), created: at(`10:1${id.length % 10}:00`), expires: at('23:00:00'),
  preview: { class: 'session', tile: `apps/${id}`, session: { tile: `apps/${id}`, provider: 'claude', providerName: 'Claude Code', mode: 'auto', asks: false, model: 'sonnet', net: 'none', api: true,
    signIn: 'connector', ...(sid ? { signInId: sid } : {}), signInWithStart: true, prompt: 'Goal: one more export.', choices: { harnesses: HS }, from: { harness: 'default', model: 'default', mode: 'default' }, ...s } } });

test('"accepting 6 times is not great": Select all and Select these take the starts on the person\'s sign-in like any row that offers its Allow', () => {
  const reqs = [call('c1'), ...['s1', 's2', 's3', 's4', 's5', 's6'].map((id, i) => start(id, i === 5 ? 'si_2' : 'si_1')), start('n0', ''), call('w1', { preview: { ...call('w1').preview, warnings: ['PUBLIC'] } })];
  const list = R.rows({ state: { workspace: true }, requests: reqs, failed: [], changesets: [], sessions: [] });
  const kinds = new Map(list.map((r) => [r.id, D.pickable(r, 'send')]));
  assert.deepEqual(D.selectAll(list, kinds).map((r) => r.id), ['c1', 's1', 's2', 's3', 's4', 's5', 's6', 'n0'], 'every row that offers its own Allow, the six on the sign-in among them');
  assert.deepEqual(D.selectThese({ ids: ['s1', 's2', 'w1'] }, list, kinds).map((r) => r.id), ['w1', 's1', 's2'], 'a conversation\'s run: every row of it that decides, in the list\'s order');
  // what each row's Allow carries: the sign-in it names, by id — a call, a start that names none: nothing
  assert.deepEqual(Object.fromEntries(list.map((r) => [r.id, D.carries(r)])), { c1: '', w1: '', s1: 'si_1', s2: 'si_1', s3: 'si_1', s4: 'si_1', s5: 'si_1', s6: 'si_2', n0: '' });
  assert.equal(D.carries({ ...list.find((r) => r.id === 's1'), stopped: 'paused' }), '', 'stopped: no Allow, nothing carried');
  // a start an older xbind filed: its row's own tick, only while ticked (D267)
  const old = R.rows({ state: { workspace: true }, requests: [start('o1', 'si_1', { signInWithStart: undefined })], failed: [], changesets: [], sessions: [] })[0];
  assert.ok(old.allow && old.allow.tick, 'an older xbind\'s start: its row has the tick');
  assert.equal(D.carries(old), '');
  assert.equal(D.carries(old, true), 'si_1');
});

test('the bar\'s warning: how many of the selection run on the person\'s sign-in, which sign-ins, the risk — only beside Allow selected', () => {
  const reqs = [call('c1'), start('s1', 'si_1'), start('s2', 'si_1'), start('s3', 'si_2'), call('w1', { preview: { ...call('w1').preview, warnings: ['PUBLIC'] } })];
  const list = R.rows({ state: { workspace: true }, requests: reqs, failed: [], changesets: [], sessions: [] });
  const kinds = new Map(list.map((r) => [r.id, D.pickable(r, 'send')]));
  const of = (id) => D.carries(list.find((r) => r.id === id));
  const bar = D.barFor(list, new Set(['c1', 's1', 's2', 's3']), kinds, of);
  assert.equal(bar.allow, 'Allow selected (4)');
  assert.deepEqual(bar.signin, { count: 3, ids: ['si_1', 'si_2'], fact: '3 of these run on your sign-in',
    risk: 'Your workspace agent directs these sessions and reads what they print, so what it tells their coding agents could expose your sign-in.', key: '3\nsi_1 si_2' });
  const one = D.barFor(list, new Set(['c1', 's2']), kinds, of).signin;
  assert.deepEqual([one.count, one.ids, one.fact, one.risk], [1, ['si_1'], '1 of these runs on your sign-in',
    'Your workspace agent directs it and reads what it prints, so what it tells the coding agent could expose your sign-in.'], 'one: the sheet\'s and the row\'s own words');
  assert.equal(D.barFor(list, new Set(['c1', 's1', 'w1']), kinds, of).signin, null, 'no Allow selected (a row its list can\'t allow): no warning — Deny selected carries nothing');
  assert.equal(D.barFor(list, new Set(['c1', 's1']), kinds).signin, null, 'told of no sign-in: none said');
  assert.notEqual(D.barFor(list, new Set(['s1', 's2']), kinds, of).signin.key, bar.signin.key, 'its key moves with its count and its sign-ins: the bar waits again');
  noDot(bar, 'the bar with its warning');
});

test('groups: consecutive requests of one conversation, said as that and no more', () => {
  const rows = [{ kind: 'request', id: '1' }, { kind: 'request', id: '2' }, { kind: 'request', id: '3' }, { kind: 'changeset', id: 'c' }, { kind: 'request', id: '4' }, { kind: 'request', id: '5' }, { kind: 'request', id: '6' }];
  const sess = { 1: 'h1', 2: 'h1', 3: 'h1', 4: 'h2', 5: 'h1', 6: 'h1' };
  assert.deepEqual(D.groupsOf(rows, (id) => sess[id] || ''), [{ start: 0, count: 3, ids: ['1', '2', '3'] }, { start: 5, count: 2, ids: ['5', '6'] }]);
  assert.deepEqual(D.groupsOf(rows, () => ''), [], 'no conversation known: no group');
  assert.equal(D.GROUP.from(3), '3 from one conversation');
});

test('the outcome of a group decision: what was decided, and each one that was not, by name', () => {
  const parts = D.outcome([{ verb: 'allow', title: 'Start a tile agent in apps/a', ok: true }, { verb: 'allow', title: 'Start a tile agent in apps/b', ok: false, changed: true, error: 'the network changed since your list showed it' },
    { verb: 'allow', title: 'c', ok: true }, { verb: 'allow', title: 'd', ok: false, gone: true }]);
  assert.deepEqual(parts, ['2 allowed', 'Not decided: Start a tile agent in apps/b — the network changed since your list showed it', '1 already decided elsewhere or withdrawn']);
  assert.deepEqual(D.outcome([{ verb: 'deny', title: 'x', ok: true }, { verb: 'deny', title: 'y', ok: false, stopped: 'paused' }]), ['1 denied', '1 not decided: your agent is stopped']);
  noDot(parts, 'the outcome');
});
