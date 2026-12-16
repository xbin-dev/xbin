// hack/keep-requests.test.mjs — the words and state of "Keep my agent
// sessions' model requests" (web/keep-requests.js, D354), run by
// `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { KEEP, KEEP_WS, keepOn, keepPatch, wsKeep } from '../web/keep-requests.js';

test('the person\'s switch is on unless they said off', () => {
  assert.equal(keepOn(null), true);
  assert.equal(keepOn({}), true);
  assert.equal(keepOn({ keepRequests: true }), true);
  assert.equal(keepOn({ keepRequests: false }), false);
});

test('a patch only when it changes something; on is the default, written as null', () => {
  assert.equal(keepPatch({}, true), null);
  assert.deepEqual(keepPatch({}, false), { keepRequests: false });
  assert.deepEqual(keepPatch({ keepRequests: false }, true), { keepRequests: null });
  assert.equal(keepPatch({ keepRequests: false }, false), null);
});

test('the workspace\'s switch: said, or not by an older xbind', () => {
  assert.equal(wsKeep({ sessions: { agents: true, keep: false } }), false);
  assert.equal(wsKeep({ sessions: { agents: true, keep: true } }), true);
  assert.equal(wsKeep({ sessions: { agents: true } }), null);
  assert.equal(wsKeep(null), null);
});

test('no middot separators in the words', () => {
  for (const w of [...Object.values(KEEP), ...Object.values(KEEP_WS)]) assert.ok(!w.includes('·'), w);
});
