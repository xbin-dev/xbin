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
  assert.deepEqual(D.barFor(rows, new Set(['a', 'b']), new Map([['a', 'allow'], ['b', 'allow']])), { count: 2, allow: 'Allow selected (2)', deny: 'Deny selected (2)', why: '' });
  assert.deepEqual(D.barFor(rows, new Set(['a', 'b', 'c']), new Map([['a', 'allow'], ['b', 'deny'], ['c', 'allow']])),
    { count: 3, allow: '', deny: 'Deny selected (3)', why: 'One selected is not allowed from the list: Deny, or Review…' });
  assert.equal(D.barFor(rows, new Set(['a', 'gone']), new Map([['a', 'allow']])), null, 'a row that left the list is no longer selected');
  noDot(D.GROUP.notAll(2), 'the bar');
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
