// hack/agent-template-auto-list.test.mjs — the automations as one list, and
// what each row says (builtin-templates/agent/model/auto-list.js). Run by
// `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { whenWords, failed, asks, placeOf, rowView, kindsOf, groupsOf, runView, nameOf, plain } from '../builtin-templates/agent/model/auto-list.js';

const NOW = Date.UTC(2026, 11, 26, 12), now = NOW / 1000;
const sched = (id, o = {}) => ({ kind: 'schedule', id, name: `s${id}`, access: 'owner', enabled: true, config: { cron: '0 3 * * *', goal: 'x' }, ...o });
const trig = (o = {}) => ({ kind: 'trigger', id: 6, name: 'Deploys', access: 'owner', enabled: true, config: { source: 'push', sourceRef: 'apps/webhooks', match: 'deploy' }, ...o });
const chan = (o = {}, c = {}) => ({ kind: 'channel', id: 5, name: 'acme', access: 'owner', enabled: true, summary: 'Acme on Slack, via apps/bridge', config: { platform: 'slack', accountName: 'Acme', connected: true, ...c }, ...o });

test('when, or on what', () => {
  for (const [it, said] of [
    [sched(1), 'Every day at 03:00'],
    [{ ...sched(1), kind: 'watcher', config: { cron: '@every 15m' } }, 'Every 15 min'],
    [sched(1, { config: undefined, access: 'oversee', summary: '0 3 * * *' }), 'Every day at 03:00'], // a manager's view: the line alone
    [trig(), 'When webhooks sends deploy…'],
    [trig({ config: { source: 'push', sourceRef: 'apps/webhooks' } }), 'When webhooks sends anything'],
    [trig({ config: { source: 'bus', sourceRef: 'res:apps/calendar/bus', match: 'event.' } }), 'On event.… of calendar'],
    [trig({ config: { source: 'bus', sourceRef: 'res:apps/calendar/bus' } }), 'On any event of calendar'],
    [trig({ config: undefined, access: 'oversee', summary: 'a push from apps/webhooks' }), 'A push from apps/webhooks'],
    [chan(), 'Slack, Acme'],
    [chan({ config: undefined }), 'Acme on Slack, via apps/bridge'],
  ]) assert.equal(whenWords(it), said);
  assert.equal(whenWords(sched(1), { zone: 'UTC', mine: 'Europe/Warsaw' }), 'Every day at 03:00 UTC');
  assert.equal(nameOf('apps/ci/webhooks'), 'webhooks');
});

test('what it asks, and where it stands', () => {
  for (const [it, ask, place] of [
    [sched(1), '', 'next'],
    [sched(1, { enabled: false }), '', 'paused'],
    [sched(1, { state: 'waiting' }), 'A run needs you', 'needs'],
    [sched(1, { state: 'waiting', enabled: false }), 'A run needs you', 'needs'],
    [sched(1, { state: 'waiting', access: 'oversee' }), '', 'next'],
    [trig(), '', 'events'],
    [trig({ lastStatus: 'needs-grant: add it' }), 'May not read webhooks yet', 'needs'],
    [trig({ lastStatus: 'needs-grant: add it', access: 'viewer' }), '', 'events'],
    [chan({ access: 'claim', enabled: false }), 'Not claimed yet', 'needs'],
    [chan({}, { pendingPeers: 1 }), 'Someone wants to pair', 'needs'],
    [chan({}, { pendingPeers: 2, failedDeliveries: 3 }), '2 people want to pair, 3 replies were not delivered', 'needs'],
    [chan({}, { pendingPeers: 2, failedDeliveries: 1 }), '2 people want to pair, a reply was not delivered', 'needs'],
    [chan(), '', 'events'],
  ]) assert.deepEqual([asks(it), placeOf(it)], [ask, place], JSON.stringify(it));
});

test('a row: what came of the last run, else what it is at', () => {
  const row = (it) => { const v = rowView(it, {}); return [v.sub, v.text, v.live, v.tone, v.at]; };
  const last = { text: 'Three  invoices\nare overdue.', ms: NOW - 5000 };
  assert.deepEqual(row(sched(1, { next: now + 60, last })), ['Every day at 03:00', 'Three invoices are overdue.', '', '', NOW + 60000], 'its next run at the end');
  assert.deepEqual(row(sched(1, { next: now + 60, last, state: 'running' })), ['Every day at 03:00', 'Working', 'work', '', NOW + 60000]);
  assert.deepEqual(row(sched(1, { lastStatus: 'error: llm-gw 502', last })), ['Every day at 03:00', 'Failed: llm-gw 502', '', 'danger', 0], 'never what an earlier one said');
  assert.deepEqual(row(sched(1, { lastStatus: 'error', last }))[1], 'Failed');
  assert.deepEqual(row(sched(1, { enabled: false, next: 0, last })), ['Every day at 03:00', 'Three invoices are overdue.', '', 'muted', NOW - 5000], 'paused: when it last ran');
  assert.deepEqual(row(sched(1, { access: 'oversee', owner: 'bob', config: undefined, summary: '@every 1h' }))[0], "Every hour, bob's");
  assert.deepEqual(row(sched(1, { access: 'viewer', owner: 'bob' }))[0], 'Every day at 03:00, by bob');
  assert.deepEqual(row(trig({ lastRunAt: now - 60 })), ['When webhooks sends deploy…', '', '', '', NOW - 60000], 'an event: when it last came');
  assert.deepEqual(row(chan({}, { connected: false, lastSeen: now - 90 })), ['Slack, Acme', 'Not connected', '', 'warn', NOW - 90000]);
  assert.deepEqual(row(chan({}, { connected: undefined }))[1], '', 'a backend that doesn\'t say: nothing is claimed');
  assert.equal(rowView(sched(1, { unread: 2 })).unread, true);
  assert.equal(failed(sched(1, { lastStatus: 'ok' })), '');
});

test('one list by when each runs, the filters once there are two kinds', () => {
  const items = [sched(1, { next: now + 900 }), sched(2, { next: now + 60 }), sched(3, { enabled: false }), sched(4), trig({ lastRunAt: now - 60 }), chan({ id: 7 }), chan({ id: 8, access: 'claim' })];
  const say = (gs) => gs.map((g) => `${g.title}: ${g.items.map((i) => i.id)}`);
  assert.deepEqual(say(groupsOf(items)), ['Needs you: 8', 'Next: 2,1,4', 'When something happens: 6,7', 'Paused: 3']);
  assert.deepEqual(say(groupsOf(items, { kind: 'schedule' })), ['Next: 2,1,4', 'Paused: 3']);
  assert.deepEqual(say(groupsOf(items.slice(0, 2))), [': 2,1'], 'nothing to tell apart: no header');
  assert.deepEqual(groupsOf([]), []);
  assert.deepEqual(kindsOf(items).map((k) => k.label), ['Schedules', 'Triggers', 'Channels']);
  assert.deepEqual(kindsOf(items.slice(0, 4)), []);
});

test('a run is what it came to: the runs of one automation share its name', () => {
  assert.equal(plain('⏱ Morning digest'), 'Morning digest');
  assert.equal(plain('👁 prices'), 'prices');
  const v = { title: '⏱ Morning digest', sub: 'Three invoices', text: '' };
  assert.deepEqual(runView(v, 'Morning digest'), { title: 'Three invoices', sub: '', text: '' });
  assert.deepEqual(runView({ ...v, state: 'works', sub: 'Working: reading', text: 'So far' }, 'Morning digest'), { state: 'works', title: 'Working: reading', sub: 'So far', text: '' });
  assert.deepEqual(runView({ ...v, sub: 'Three pull requests wait. The contract came back, and Friday moved.' }, 'Morning digest'),
    { title: 'Three pull requests wait', sub: 'The contract came back, and Friday moved.', text: '' }, 'its first sentence, then the rest');
  assert.equal(runView({ ...v, sub: 'v2.3.1 went out, no errors in the first ten minutes' }, 'Morning digest').title, 'v2.3.1 went out, no errors in the first ten minutes');
  assert.equal(runView({ ...v, state: 'failed', sub: 'Failed: llm-gw: 502 bad gateway' }, 'Morning digest').title, 'Failed: llm-gw: 502 bad gateway', 'a state is said whole');
  assert.equal(runView({ ...v, sub: '' }, 'Morning digest').title, 'No answer');
  assert.equal(runView({ ...v, title: 'ann in general' }, 'acme').title, 'ann in general', 'a channel\'s conversations have names of their own');
});
