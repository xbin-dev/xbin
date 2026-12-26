// The work behind an answer in the reference renderer (D425, web/xb/
// steps-rules.js, render-steps.js): the rules on the vectors the app holds
// too, and what a person does with it, in Chromium.
//   node hack/xb-steps.test.mjs   (with PLAYWRIGHT_DIR for the drawn half)
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { cutOf, footOf, lineOf, peekCount, peeked } from '../web/xb/steps-rules.js';

const V = JSON.parse(readFileSync(new URL('../native/spec/steps-vectors.json', import.meta.url)));

test('where a title is cut', () => { for (const [title, is] of V.cut) assert.equal(cutOf(title), is, title); });

test('what each child says on one line', () => {
  for (const { node, is } of V.line) assert.deepEqual(lineOf(node), is, JSON.stringify(node));
});

test('which steps show under a live line, and the room held for them', () => {
  for (const x of V.peek) {
    const n = { t: 'steps', p: x.p, c: x.titles.map((title, i) => ({ k: String(i), t: 'toolcard', p: { title } })) };
    const shown = peeked(n);
    assert.deepEqual(shown.map((c) => c.p.title), x.shown);
    assert.equal(Math.min(peekCount(x.p), Math.max(shown.length, 1)), x.room, JSON.stringify(x));
  }
});

test('which buttons stand under an answer', () => {
  for (const x of V.foot) {
    const a = { t: 'actions', p: { menu: x.menu }, c: x.buttons.map((p) => ({ t: 'button', p })) };
    assert.deepEqual(footOf(a).map((b) => b.p.label), x.is);
  }
});
