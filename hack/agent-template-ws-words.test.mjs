// hack/agent-template-ws-words.test.mjs — the workspace agent page's words
// for counts and states (builtin-templates/agent/ws/words.js), run by
// `make js-test`: a session's row, a page's slug and
// marks, the quota and the composer. The rest of the page's pure parts:
// hack/agent-template-ws-page.test.mjs.
import { test } from 'node:test';
import assert from 'node:assert/strict';

const W = await import(new URL('../builtin-templates/agent/ws/words.js', import.meta.url));

test('sessions, the notebook, the states', () => {
  assert.deepEqual(W.sessionRow({ main: true, name: 'Main', model: 'hosted/big', status: 'running', agents: 2, connection: { counts: { tiles: 14, orgs: 3 } } }),
    { name: 'Main', scope: ['14 tiles', '3 orgs', 'big'], status: { glyph: 'clock', word: 'working with 2 tile agents', tone: '' }, main: true, archived: false });
  assert.equal(W.sessionRow({ status: 'idle', requests: 1 }).status.word, 'waiting for you');
  assert.equal(W.sessionRow({ status: 'idle', activityMs: Date.UTC(2026, 11, 12, 12) }).status.word, 'idle since 12 Dec', 'one sentence, not two facts');
  assert.deepEqual(W.sessionRow({ model: 'h/big', connection: { counts: { tiles: 1, orgs: 0 } } }).scope, ['1 tile', 'big'], 'a fact that is nothing is no fact');
  assert.equal(W.slug('How Ana likes things done!'), 'how-ana-likes-things-done');
  assert.deepEqual(W.pageClosed({ locked: true, lockedWhy: 'Not available in this session: Finance isn’t connected' }), { closed: true, why: 'Not available in this session: Finance isn’t connected' });
  assert.deepEqual(W.pageClosed({ readable: false, reason: 'r' }), { closed: true, why: 'r' });
  assert.equal(W.pageTag({ orgs: [] }), 'yours');
  // quota: the state's fields
  const q = W.quotaOf({ quota: { stopped: true, resets: '2030-01-02T01:00:00Z', limitWords: 'your 2M tokens for today', raise: 'an admin of sales, or a workspace admin' } });
  assert.ok(q.until.startsWith('Sending resumes at '));
  assert.match(q.words, /^You've used your 2M tokens for today\. It resets at /);
  assert.equal(q.raise, 'An admin of sales, or a workspace admin can raise your limit.');
  assert.equal(W.quotaOf({}), null);
  assert.equal(W.quotaOf({ quota: { stopped: false } }), null);
  // the composer: paused before a quota before the connection; offline keeps the draft
  assert.deepEqual(W.composerState({ paused: true, quota: { until: 'x' } }), { placeholder: 'Resume to send a message', disabled: true, note: '' });
  assert.equal(W.composerState({ quota: { until: 'Sending resumes at 01:00' } }).placeholder, 'Sending resumes at 01:00');
  assert.equal(W.composerState({ updating: true }).placeholder, 'Reconnecting…');
  assert.deepEqual(W.composerState({ offline: true, conn: 'reconnecting', empty: false }), { placeholder: 'Reply, or ask for something else…', disabled: false, hold: true, note: W.W.keptOffline });
  assert.equal(W.composerState({ asking: true, empty: false }).placeholder, 'Or type your answer…');
  assert.equal(W.composerState({}).placeholder, 'Ask for an outcome…');
  assert.equal(W.CHOICES.starterSends, false);
  assert.equal(W.CHOICES.typeWhilePaused, false);
});
