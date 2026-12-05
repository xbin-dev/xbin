// hack/agent-template-stream-lost.test.mjs — the agent template's stream
// (builtin-templates/agent/model/stream.js) says when the run it follows is
// no more: a 404 for a followed run calls on.lost(run) once per follow.
//
// The bug this holds down: an un-shared hosted conversation is back at the
// shared instance and moves on into its owner's own space at once. A page
// that read its view just before that move and connected its stream just
// after got 404 for a run that would never come back, retried with a
// backoff for ever, and never asked where the conversation went (the `run`
// event that names the move was sent before the stream listened). The
// harness's agentHosted pass saw it under load: "the admin's page followed
// it into their own space (#… → #0)".
import { test } from 'node:test';
import assert from 'node:assert/strict';

const calls = [];
let answer = () => ({ ok: false, status: 404, body: null });
globalThis.xbin = { fetch: async (url, opts) => { calls.push(url); if (opts?.signal?.aborted) throw new Error('aborted'); return answer(url); } };
const { Live } = await import('../builtin-templates/agent/model/stream.js');

const tick = (ms = 30) => new Promise((r) => setTimeout(r, ms));

test('a 404 for the followed run is said once per follow, and the retries go on quietly', async () => {
  const lost = [];
  const live = new Live('/api/self', { lost: (run) => lost.push(run) }, { pauseHidden: false });
  calls.length = 0;
  live.follow(2, '');
  await tick(1300); // the first try at once, the next after 400 ms, the third after 800 ms more
  assert.deepEqual(lost, [2], 'on.lost(2), once');
  assert.ok(calls.length >= 2, `it kept retrying (${calls.length} tries)`);
  assert.ok(calls.every((u) => u.includes('run=2')), 'each try named the run');
  // a new follow is a new chance to say it (the page read the run again and it was there)
  live.follow(2, '');
  await tick();
  assert.deepEqual(lost, [2, 2], 'said again for a new follow');
  live.close();
});

test('the run list (no run) and other failures are only retried', async () => {
  const lost = [];
  const live = new Live('/api/self', { lost: (run) => lost.push(run) }, { pauseHidden: false });
  live.follow(null, '');
  await tick();
  assert.deepEqual(lost, [], 'a 404 without a followed run is no lost run');
  answer = () => ({ ok: false, status: 503, body: null });
  live.follow(7, '');
  await tick();
  assert.deepEqual(lost, [], 'a 503 is a backend that is not there yet, not a lost run');
  live.close();
  answer = () => ({ ok: false, status: 404, body: null });
});

test('a follow started from on.lost ends the old loop: nothing is said for the run left behind', async () => {
  const lost = [];
  let live;
  live = new Live('/api/self', { lost: (run) => { lost.push(run); if (run === 2) { answer = () => ({ ok: false, status: 503, body: null }); live.follow(9, ''); } } }, { pauseHidden: false });
  live.follow(2, '');
  await tick(600);
  assert.deepEqual(lost, [2], 'only the lost run was said');
  assert.equal(live.run, 9, 'the stream follows where the page went');
  live.close();
  answer = () => ({ ok: false, status: 404, body: null });
});
