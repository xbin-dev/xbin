// hack/agent-did-words.test.mjs — the person's log ("What my agent did",
// web/agent-chrome-words.js did()): each decision class xbind writes has its
// own true sentence; none but an Allow says "You allowed a request". Run
// with `make js-test`.
//
// The classes, from the Go source (internal/server; TestDecisionClassesHaveWords
// there reads them out of it and fails while one has no words in the
// chrome's DECISION_WORDS):
//   delegateapi.go   "decision:" + req.State — an approve ("approved") or a deny ("denied")
//   delegateapi.go   "decision:approval" — a standing approval given (POST /delegate/approvals)
//   delegatestart.go "decision:retry" — a failed start tried again (Try again)
//   changeset.go     "decision:" + delegation.SetRejected — proposed changes rejected ("rejected"; `from`: an admin's
//                    Decline of another person's request)
//   plan.go          "decision:ask" — a plan's lines asked of the admins; "decision:retract" — taken back from them
import test from 'node:test';
import assert from 'node:assert/strict';
import * as W from '../web/agent-chrome-words.js';

const SERVER = ['approved', 'denied', 'approval', 'covered', 'voided', 'retry', 'rejected', 'ask', 'retract']; // (covered: a request a standing approval allowed — delegation/sweep.go)
const row = (what, x = {}) => ({ ts: '2026-11-30T10:15:00Z', class: `decision:${what}`, tile: 'apps/invoices', status: 200, ...x });

test('every decision class xbind writes has its own sentence in the person\'s log', () => {
  assert.deepEqual(Object.keys(W.DECISION_WORDS).sort(), [...SERVER].sort(), 'the words table names exactly the classes xbind writes');
  const said = SERVER.map((c) => W.did(row(c)).text);
  assert.deepEqual(said, ['You allowed a request', 'You denied a request', 'You gave your agent a standing approval', 'Your standing approval allowed a request that was waiting', 'Taking an approval back cancelled a request it had allowed', 'You tried a start again',
    'You rejected proposed changes', 'You asked an admin to apply lines of your plan', 'You took back what you asked of the admins']);
  assert.equal(new Set(said).size, SERVER.length, 'no two classes say the same');
  for (const c of SERVER) {
    const d = W.did(row(c));
    assert.deepEqual([d.icon, d.group], ['person', 'change'], c);
    assert.ok(!`${d.text}${d.strong}`.includes('·'), `${c}: no "·" in its sentence`);
  }
});

test('the decisions\' details: the tile, and what was given', () => {
  assert.deepEqual(W.did(row('approved', { under: 'once' })).detail, ['Invoices', 'once']);
  assert.deepEqual(W.did(row('approval', { under: 'hour tile' })).detail, ['Invoices', 'for one hour, every change']);
  assert.equal(W.did(row('covered', { under: 'approval:ab12' })).text, 'Your standing approval allowed a request that was waiting'); // (delegation/sweep.go)
  assert.equal(W.did(row('denied', { note: true })).text, 'You denied a request, with a note for your agent');
  assert.equal(W.did(row('rejected', { tile: '', note: true })).text, 'You rejected proposed changes, with a note for your agent');
  // an admin's Decline of another person's request: whose it was
  assert.equal(W.did(row('rejected', { tile: '', from: 'ana' })).text, 'You declined admin changes ana asked for');
});

test('an older log\'s verbs keep their words; a class this page doesn\'t know is never an Allow', () => {
  assert.deepEqual(['approve', 'deny', 'revoke'].map((c) => W.did(row(c)).text), ['You allowed a request', 'You denied a request', 'You took an approval back']);
  const newer = W.did(row('handed-over'));
  assert.equal(newer.text, 'You made a decision');
  assert.ok(newer.detail.includes('handed-over'), 'it says which, as xbin wrote it');
});
