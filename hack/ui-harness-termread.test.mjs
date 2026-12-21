// hack/ui-harness-termread.test.mjs — the UI harness's reading of a shell's
// answer off a terminal screen (hack/ui-harness/termread.js): the command a
// pass typed is never taken for its answer, whole, half echoed or wrapped.
// Run by `make js-test`.
import assert from 'node:assert/strict';
import { createRequire } from 'node:module';
import { test } from 'node:test';

const { answerAfter } = createRequire(import.meta.url)('./ui-harness/termread.js');
const MARK = 'DEP4242=[';
const TYPED = 'echo "DEP""4242=[$XBIN_DEPLOYMENT]"'; // what deployments.js types: the mark split by its quotes

test('the typed command is not the answer: whole, half echoed, or wrapped inside the variable', () => {
  assert.equal(answerAfter([`dev1@x:~/apps/deployy$ ${TYPED}`], MARK), null);
  for (let n = 1; n <= TYPED.length; n++) assert.equal(answerAfter([`$ ${TYPED.slice(0, n)}`], MARK), null, `echoed up to ${n}`);
  for (let n = 1; n < TYPED.length; n++) assert.equal(answerAfter([`$ ${TYPED.slice(0, n)}`, TYPED.slice(n)], MARK), null, `wrapped at ${n}`);
});

test('the old way took a wrapped or half-echoed command for the answer', () => {
  // the mark typed whole, and "a line without $XBIN_DEPLOYMENT" as the test for an answer:
  const old = (lines, want) => { for (const line of lines) { const at = line.lastIndexOf(want); if (at >= 0 && !line.includes('$XBIN_DEPLOYMENT')) return line.slice(at + want.length).split(']')[0]; } return null; };
  const typedWhole = 'echo "DEP4242=[$XBIN_DEPLOYMENT]"';
  assert.equal(old([`$ ${typedWhole.slice(0, 28)}`, typedWhole.slice(28)], MARK), '$XBIN_DEPLOYM', 'what a loaded pre-push run read');
  assert.equal(answerAfter([`$ ${typedWhole.slice(0, 28)}`, typedWhole.slice(28)], MARK), null, 'and with the bracket required, not even the mark typed whole is read early');
});

test('the answer is read once it is whole', () => {
  assert.equal(answerAfter([`$ ${TYPED}`, 'DEP4242=[]', '$ '], MARK), '');
  assert.equal(answerAfter([`$ ${TYPED}`, 'DEP4242=[dev]'], MARK), 'dev');
  assert.equal(answerAfter([`$ ${TYPED}`, 'DEP4242=[de'], MARK), null, 'printed in part');
  assert.equal(answerAfter(['DEP7=[old]', `$ ${TYPED}`], MARK), null, 'another mark');
});
