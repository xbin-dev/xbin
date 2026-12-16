// hack/agent-jobs.test.mjs — web/agent-jobs.js (D346): the proposal a
// transcript's tool call names, the live mark, the short times.
import test from 'node:test';
import assert from 'node:assert/strict';
import { proposalOf, liveOf, liveClass, when, firstLines, outcomeOf, openSessionHref } from '../web/agent-jobs.js';

test('proposalOf: the door\'s schedule_propose, whichever agent named it so', () => {
  const said = 'Proposed the scheduled job "N" (xbin-job:0123456789abcdef) on apps/x: every day at 07:30';
  assert.equal(proposalOf({ kind: 'tool', rec: { title: 'mcp__xbin__schedule_propose', text: said } }), '0123456789abcdef'); // Claude Code's naming
  assert.equal(proposalOf({ kind: 'tool', rec: { title: 'xbin.schedule_propose', output: said } }), '0123456789abcdef');
  assert.equal(proposalOf({ kind: 'tool', rec: { title: 'execute', name: 'schedule_propose', text: '', content: [{ text: said }] } }), '0123456789abcdef');
  assert.equal(proposalOf({ kind: 'tool', rec: { title: 'mcp__xbin__schedule_list', text: said } }), '', 'another tool');
  assert.equal(proposalOf({ kind: 'tool', rec: { title: 'mcp__xbin__schedule_propose', text: 'the job wasn\'t proposed: …' } }), '', 'a refusal names no job');
  assert.equal(proposalOf({ kind: 'assistant', text: said }), '');
  assert.equal(proposalOf(null), '');
});

test('liveOf: one mark for "needs you", one for "working"', () => {
  assert.equal(liveOf({ state: 'proposed' }), 'needs');
  assert.equal(liveOf({ state: 'on', running: { outcome: 'needs-you' } }), 'needs');
  assert.equal(liveOf({ state: 'on', running: { outcome: 'running' } }), 'agent');
  assert.equal(liveOf({ state: 'on', queued: true }), 'agent');
  assert.equal(liveOf({ state: 'off' }), '');
  assert.equal(liveClass({ state: 'proposed' }), 'bx-needs-you');
  assert.equal(liveClass({ state: 'on', running: {} }), 'bx-working agent');
});

test('when, firstLines, outcomeOf, openSessionHref', () => {
  const now = new Date(2026, 11, 16, 12, 0);
  assert.equal(when(new Date(2026, 11, 16, 9, 5).toISOString(), now), 'Today 09:05');
  assert.equal(when(new Date(2026, 11, 17, 9, 0).toISOString(), now), 'Tomorrow 09:00');
  assert.equal(when(new Date(2026, 11, 15, 23, 0).toISOString(), now), 'Yesterday 23:00');
  assert.equal(when(new Date(2026, 11, 19, 7, 30).toISOString(), now), 'Sat 07:30');
  assert.equal(when(new Date(2027, 0, 2, 7, 30).toISOString(), now), '2027-01-02 07:30');
  assert.equal(when(''), '');
  assert.equal(firstLines('a\nb\nc\nd', 3), 'a\nb\nc\n…');
  assert.equal(firstLines('a\nb', 3), 'a\nb');
  assert.deepEqual(outcomeOf('needs-you'), { word: 'Needs you', tone: 'warn' });
  assert.equal(openSessionHref('apps/x', 's1'), '/?tile=apps/x&session=s1');
});
