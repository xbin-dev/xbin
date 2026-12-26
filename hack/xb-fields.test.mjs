// The rules of `field` rev 3 and `tokenfield` (D419) in web/xb, against the
// vectors the app's Swift is held to as well (MarkdownEditTests, FieldRulesTests).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { applyMark, newline, activeMarks } from '../web/xb/markdown-edit.js';
import { pasted, typed, looksWhole, fit, counter, moment, within, colour, asks, dayMarks, monthShown, inserted, indented } from '../web/xb/field-rules.js';

const vectors = (f) => JSON.parse(readFileSync(new URL(`../native/spec/${f}-vectors.json`, import.meta.url), 'utf8'));

// "one ⟦two⟧" → {text: 'one two', sel: [4, 7]}
const read = (s) => {
  const one = s.indexOf('|');
  if (one >= 0) return { text: s.slice(0, one) + s.slice(one + 1), sel: [one, one] };
  const a = s.indexOf('⟦'), b = s.indexOf('⟧') - 1;
  return { text: s.replace('⟦', '').replace('⟧', ''), sel: [a, b] };
};
const show = (r) => (r === null ? null : r.sel[0] === r.sel[1] ? `${r.text.slice(0, r.sel[0])}|${r.text.slice(r.sel[0])}`
  : `${r.text.slice(0, r.sel[0])}⟦${r.text.slice(r.sel[0], r.sel[1])}⟧${r.text.slice(r.sel[1])}`);

test('the markdown bar: marks on and off', () => {
  for (const [what, cmd, before, after] of vectors('markdown-edit').apply) {
    const { text, sel } = read(before);
    assert.equal(show(applyMark(text, sel, cmd)), after, `${cmd}: ${what}`);
  }
});

test('the markdown bar: return in a list', () => {
  for (const [what, before, after] of vectors('markdown-edit').newline) {
    const { text, sel } = read(before);
    assert.equal(show(newline(text, sel)), after, what);
  }
});

test('the markdown bar: what is on', () => {
  for (const [at, on] of vectors('markdown-edit').active) {
    const { text, sel } = read(at);
    assert.deepEqual(activeMarks(text, sel).sort(), [...on].sort(), at);
  }
});

const adds = (list) => list.map((a) => (a.name === undefined ? [a.text] : [a.text, a.name]));

test('tokens: a paste, a typed separator, what is whole', () => {
  const v = vectors('field');
  for (const [kind, text, want, rest] of v.pasted) {
    const r = pasted(text, kind);
    assert.deepEqual(r && [adds(r.add), r.rest], want && [want, rest], `${kind}: ${JSON.stringify(text)}`);
  }
  for (const [kind, text, want, rest] of v.typed) {
    const r = typed(text, kind);
    assert.deepEqual([adds(r.add), r.rest], [want, rest], `${kind}: ${JSON.stringify(text)}`);
  }
  for (const [kind, text, want] of v.whole) assert.equal(looksWhole(text, kind), want, `${kind}: ${JSON.stringify(text)}`);
});

test('max: a person\'s characters, what was put in is cut', () => {
  const v = vectors('field');
  for (const [before, after, max, text, cut] of v.limit) {
    const r = fit(before, after, max);
    assert.deepEqual([r.text, r.cut], [text, cut], JSON.stringify([before, after, max]));
  }
  for (const [text, max, want] of v.counter) {
    const c = counter(text, max);
    assert.deepEqual(c && [c.n, c.max, c.full], want, text);
  }
});

test('a calendar: the marks under its days, the month it shows', () => {
  const v = vectors('field');
  for (const [days, want] of v.days) assert.deepEqual(Object.fromEntries([...dayMarks(days)].map(([d, m]) => [d, [m.dots, m.words]])), want, JSON.stringify(days));
  assert.equal(dayMarks(undefined).size, 0);
  for (const steps of v.month) {
    let seen;
    for (const [month, day, first, want, turned] of steps) {
      const r = monthShown(seen, { month, day, first });
      seen = r.seen;
      assert.deepEqual([r.month, r.turned], [want, turned], JSON.stringify(steps));
    }
  }
});

test('code: what is put in at the caret, and Return', () => {
  const v = vectors('field');
  for (const [text, sel, put, after, want, at] of v.inserted) assert.deepEqual(inserted(text, sel, put, after), { text: want, sel: at }, JSON.stringify([text, sel, put]));
  for (const [text, sel, want] of v.indented) assert.deepEqual(indented(text, sel), want && { text: want[0], sel: want[1] }, JSON.stringify([text, sel]));
});

test('dates, their bounds, colours, and when focus asks', () => {
  const v = vectors('field');
  for (const [value, kind, want] of v.moment) assert.equal(moment(value, kind), want, value);
  for (const [value, from, to, kind, want] of v.within) assert.equal(within(value, from, to, kind), want, value);
  for (const [value, want] of v.colour) assert.equal(colour(value), want, value);
  for (const [tokens, want] of v.asks) {
    let seen;
    assert.deepEqual(tokens.map((t) => { const r = asks(seen, t); seen = r.seen; return r.ask; }), want, JSON.stringify(tokens));
  }
});
