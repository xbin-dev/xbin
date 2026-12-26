// The examples' native views (examples/{counter-go,email,calendar}/native.js) as a person uses them: what each tap
// sends, what Undo sends back, what is kept. What they draw is native/fixtures/tile-*. The calendar's days and times
// (examples/calendar/model.js) are here too.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { join } from 'node:path';
import { runNative } from './xbn/node.mjs';

const ROOT = new URL('..', import.meta.url).pathname;
const NOW = Date.parse('2026-09-21T14:13:20Z');
const run = (tile, { routes, ...data }, steps = [], opts = {}) => runNative({ entry: join(ROOT, 'examples', tile, 'native.js'), steps, store: true, ...opts,
  data: { self: `apps/${tile}`, now: NOW, tz: 'UTC', calls: { toast: 'action' }, ...data,
    routes: Object.fromEntries(Object.entries(routes).map(([k, v]) => [k.replace(' ', ` /api/apps/${tile}`), v])) } });
const sent = (r) => r.requests.filter((q) => q.method !== 'GET').map((q) => [q.method, q.url.replace(/^\/api\/apps\/[^/]+/, ''), q.body ?? null]);
const clean = (r) => { assert.deepEqual(r.errors, []); assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), []); assert.deepEqual(r.unmatched, []); };
const nodes = (n, t, out = []) => { if (n.t === t) out.push(n); for (const c of n.c ?? []) nodes(c, t, out); return out; };
const button = (label, inside) => ({ t: 'button', p: { label }, ...(inside ? { in: inside } : {}) });

// ── the counter ───────────────────────────────────────────────────────────
test('counter: Save sends the goal and the step once, and closes the form', async () => {
  const r = await run('counter-go', { routes: { 'GET /stats': { json: { count: 3, step: 1, goal: 100, history: [] } }, 'PUT /goal': { json: {} }, 'PUT /step': { json: {} } } },
    [{ tap: button('Goal and step') }, { event: [{ t: 'stepper' }, 'change', { value: 110 }] }, { tap: button('Save') }]);
  clean(r);
  assert.deepEqual(sent(r), [['PUT', '/goal', { value: 110 }], ['PUT', '/step', { value: 1 }]]);
  assert.equal(nodes(r.tree.root, 'sheet')[0].p.open, false);
});
test('counter: a request that failed says why, with a way to try again', async () => {
  const r = await run('counter-go', { routes: { 'GET /stats': { json: { count: 3, step: 1, goal: 100, history: [] } }, 'POST /count': { status: 502, json: { error: 'the backend is not running' } } } }, [{ tap: button('+1') }]);
  const [notice] = nodes(r.tree.root, 'notice');
  assert.equal(notice.p.text, 'the backend is not running');
  assert.equal(notice.c[0].p.label, 'Try again');
});

// ── the inbox ─────────────────────────────────────────────────────────────
const person = (name) => ({ name, email: `${name.split(' ')[0].toLowerCase()}@x.example` });
const me = person('Nora Lind');
const letter = (id, name, o = {}) => ({ id, box: 'inbox', from: person(name), to: [me], subject: `About ${id}`, preview: 'How it starts', at: NOW - 60000, unread: false, ...o });
const LETTERS = [letter('m1', 'Ada Okafor', { unread: true }), letter('m2', 'Elena Marsh'), letter('m3', 'Bram de Wit', { box: 'archive' })];
const mail = (more = {}) => ({ 'GET /letters': { json: { me, letters: LETTERS } }, 'GET /card': { json: { mail: { unread: 1, latest: [] }, imap: {}, calendar: { state: 'ok', events: [] } } },
  'GET /letters/m1': { json: { ...LETTERS[0], text: 'Hi Nora' } }, 'PATCH /letters': { status: 204 }, ...more });

test('email: archiving several is one request, and Undo sends back what each was', async () => {
  const r = await run('email', { routes: mail() }, [{ tap: button('Select') }, { event: [{ t: 'list' }, 'select', { keys: ['m1', 'm2'] }] }, { tap: button('Archive', { t: 'toolbar' }) }]);
  clean(r);
  assert.deepEqual(sent(r), [['PATCH', '/letters', { m1: { box: 'archive' }, m2: { box: 'archive' } }],
    ['PATCH', '/letters', { m1: { box: 'inbox', unread: true }, m2: { box: 'inbox', unread: false } }]]);
  assert.equal(r.calls.find((c) => c.what === 'toast').args.text, '2 archived');
  assert.equal(nodes(r.tree.root, 'list')[0].p.selecting, false);
});
test('email: opening a letter marks it read, without a word about it', async () => {
  const r = await run('email', { routes: mail(), hash: '#m=m1' }, [{ wait: 50 }]);
  clean(r);
  assert.deepEqual(sent(r), [['PATCH', '/letters', { m1: { unread: false } }]]);
  assert.deepEqual(r.calls.filter((c) => c.what === 'toast'), []);
});
test('email: an answer goes to who wrote; sent, it can be taken back into the form', async () => {
  const r = await run('email', { routes: mail({ 'POST /letters': { status: 201, json: { id: 's1' } }, 'DELETE /letters/s1': { status: 204 } }), hash: '#m=m1' },
    [{ wait: 50 }, { tap: button('Reply') }, { input: [{ t: 'field', p: { kind: 'multiline' } }, 'Of course.'] }, { tap: button('Send') }, { wait: 50 }]);
  clean(r);
  const calls = sent(r).slice(1);
  assert.deepEqual(calls[0], ['POST', '/letters', { to: [{ name: 'Ada Okafor', email: 'ada@x.example' }], subject: 'Re: About m1', text: 'Of course.' }]);
  assert.deepEqual(calls[1], ['DELETE', '/letters/s1', null]);
  assert.equal(nodes(r.tree.root, 'field').find((f) => f.p.kind === 'multiline').p.value, 'Of course.');
});
test('email: a draft left is asked about, kept, and there again', async () => {
  const r = await run('email', { routes: mail(), hash: '#new', calls: { choose: 'keep' } },
    [{ wait: 20 }, { input: [{ t: 'field', p: { label: 'Subject' } }, 'Rope'] }, { event: [{ t: 'sheet' }, 'attempt', {}] }, { wait: 20 }, { snapshot: 'left' }, { tap: button('New message') }, { wait: 20 }]);
  clean(r);
  assert.equal(nodes(r.snapshots.left.root, 'sheet')[0].p.open, false);
  assert.equal(nodes(r.tree.root, 'field').find((f) => f.p.label === 'Subject').p.value, 'Rope');
});
test('email: nobody is written to at an address that is none', async () => {
  const r = await run('email', { routes: mail(), hash: '#new' }, [{ wait: 20 }, { event: [{ t: 'tokenfield' }, 'add', { text: 'bob@' }] }]);
  assert.equal(nodes(r.tree.root, 'tokenfield')[0].p.value[0].tone, 'danger');
  assert.equal(nodes(r.tree.root, 'button').find((b) => b.p.label === 'Send').p.disabled, true);
});

// ── the calendar ──────────────────────────────────────────────────────────
const EVENTS = [{ id: '2026-09-21/1', day: '2026-09-21', time: '14:00', title: 'Design review', minutes: 60, place: 'Room 2', at: Date.parse('2026-09-21T14:00:00Z') }];
const cal = (more = {}) => ({ 'GET /events': { json: { events: EVENTS } }, 'GET /upcoming': { json: { day: '2026-09-21', days: 7, events: [], slot: 0 } }, ...more });

test('calendar: a new event is sent as the moment on this phone\'s clock', async () => {
  const r = await run('calendar', { tz: 'Europe/Warsaw', routes: cal({ 'POST /events': { json: {} } }), hash: '#new' },
    [{ wait: 20 }, { input: [{ t: 'field', p: { label: 'Title' } }, 'Lunch'] }, { event: [{ t: 'field', p: { label: 'Starts' } }, 'change', { value: '2026-09-22T12:30' }] }, { tap: button('Add', { t: 'sheet' }) }]);
  clean(r);
  assert.deepEqual(sent(r), [['POST', '/events', { title: 'Lunch', place: '', notes: '', at: Date.parse('2026-09-22T10:30:00Z'), minutes: 60 }]]);
  assert.equal(nodes(r.tree.root, 'sheet')[0].p.open, false);
});
test('calendar: a deleted event comes back as it was; one goes into the phone\'s own calendar', async () => {
  const r = await run('calendar', { routes: cal({ 'DELETE /events/2026-09-21/1': { status: 204 }, 'POST /events': { json: {} } }), hash: '#event=2026-09-21/1' },
    [{ wait: 20 }, { tap: button('Add to this phone\'s calendar', { t: 'toolbar' }) }, { tap: button('Delete', { t: 'toolbar' }) }, { wait: 20 }]);
  clean(r);
  assert.deepEqual(sent(r), [['DELETE', '/events/2026-09-21/1', null], ['POST', '/events', EVENTS[0]]]);
  assert.deepEqual({ ...r.calls.find((c) => c.what === 'addEvent').args }, { title: 'Design review', location: 'Room 2', start: EVENTS[0].at, end: EVENTS[0].at + 36e5, allDay: false });
});

test('calendar: a month turned to begins at its first day, this one at today, each with its events', async () => {
  const month = { t: 'field', p: { kind: 'date' } };
  const in10 = [{ id: '2026-10-08/1', day: '2026-10-08', time: '', title: 'Ferry' }, ...EVENTS];
  const r = await run('calendar', { routes: cal({ 'GET /events?from=2026-09-24&to=2026-11-07': { json: { events: in10 } } }) },
    [{ wait: 20 }, { event: [month, 'month', { value: '2026-10' }] }, { wait: 20 }, { snapshot: 'october' }, { event: [month, 'month', { value: '2026-09' }] }, { wait: 20 }]);
  clean(r);
  const field = (t) => nodes(t.root ?? t, 'field')[0].p;
  assert.deepEqual([field(r.snapshots.october).value, field(r.snapshots.october).days], ['2026-10-01',
    [{ day: '2026-09-21', count: 1, label: '1 event' }, { day: '2026-10-08', count: 1, label: '1 event' }]], 'an event known from both months counts once');
  assert.equal(field(r.tree).value, '2026-09-21', 'back at today');
});

test('calendar: days, weeks, months', async () => {
  const m = await import(join(ROOT, 'examples/calendar/model.js'));
  assert.deepEqual(m.weekOf('2026-09-23', 1), ['2026-09-21', '2026-09-22', '2026-09-23', '2026-09-24', '2026-09-25', '2026-09-26', '2026-09-27']);
  assert.equal(m.weekOf('2026-09-20', 1)[0], '2026-09-14', 'a Sunday ends its week where weeks begin on Monday');
  assert.deepEqual([m.firstWeekday('pl-PL'), m.firstWeekday('en-US')], [1, 0]);
  assert.equal(m.plusMonths('2026-01-31', 1), '2026-02-28');
  assert.equal(m.plusDays('2026-10-24', 2), '2026-10-26', 'over the night the clocks change');
  assert.deepEqual(m.monthSpan('2026-09-21'), { from: '2026-08-25', to: '2026-10-07' });
  const at = (s) => +new Date(s);
  assert.deepEqual(m.gaps([{ at: at('2026-09-22T09:30'), minutes: 30 }, { at: at('2026-09-22T15:00') }], '2026-09-22', at('2026-09-21T12:00')).map((g) => [new Date(g.at).getHours(), g.minutes]),
    [[8, 90], [10, 300], [16, 240]]);
  assert.deepEqual(m.gaps([], '2026-09-20', at('2026-09-21T12:00')), [], 'nothing is free on a day that is over');
  assert.deepEqual(m.marksOf([{ id: 'b', day: '2026-09-28' }, { id: 'a', day: '2026-09-22' }, { id: 'c', day: '2026-09-22' }, { id: 'a', day: '2026-09-22' }]),
    [{ day: '2026-09-22', count: 2, label: '2 events' }, { day: '2026-09-28', count: 1, label: '1 event' }]);
  const days = m.byDay([{ id: 'b', day: '2026-09-28' }, { id: 'c', at: at('2026-09-22T08:00') }, { id: 'a', day: '2026-09-22' }]);
  assert.deepEqual([...days].map(([d, l]) => [d, l.map((e) => e.id)]), [['2026-09-22', ['a', 'c']], ['2026-09-28', ['b']]]);
  assert.deepEqual(m.presets('2026-09-21', at('2026-09-21T14:13')).map((p) => p.value), ['2026-09-21T14:30', '2026-09-21T19:00', '2026-09-22T09:00', '2026-09-28T09:00']);
  assert.deepEqual(m.bodyOf(m.draftOf({ id: 'x', day: '2026-09-22', title: ' Trip ' }, 0)), { title: 'Trip', place: '', notes: '', day: '2026-09-22', time: '' });
});
