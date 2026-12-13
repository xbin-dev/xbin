// hack/agent-template-sent.test.mjs — the agent template's message box after
// a send (builtin-templates/agent/model/sent.js): only what was sent leaves
// it. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { leftAfter } from '../builtin-templates/agent/model/sent.js';

test('only what was sent leaves the box', () => {
  assert.equal(leftAfter('hello', 'hello'), ''); // untouched since Send: emptied
  assert.equal(leftAfter('/compact ', '/compact '), '');
  assert.equal(leftAfter('hello', 'hello and more'), 'and more'); // typed on behind it: what was added stays
  assert.equal(leftAfter('hello', 'hello\n\nnext message'), 'next message');
  assert.equal(leftAfter('/compact ', '/mode '), null); // something else was written meanwhile: left alone
  assert.equal(leftAfter('hello', ''), null); // they emptied it themselves
  assert.equal(leftAfter('hello', 'hell'), null); // they are editing it
  assert.equal(leftAfter('', 'typed during an attachment-only send'), null);
  assert.equal(leftAfter('', ''), '');
  assert.equal(leftAfter(null, undefined), '');
});
