// `edits` (D419): the word diff the runtime makes once for every renderer
// (web/xb/rt-edits.js; native/spec/tree.md "Edits"), held to
// native/spec/edits-vectors.json — the app's EditsModel answers `decide`,
// `words` and `next` of the same file — and, over random texts, to what must
// always hold: the parts are the two texts, and changes stand apart.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { installHooks } from './xbn/hooks.mjs';

installHooks();
const { html, createRuntime } = await import(new URL('../web/xb-native.js', import.meta.url).href);
const { editParts, decide, editWords, nextOpen, EDITS_MAX } = await import('/vendor/xb/rt-edits.js');
const V = JSON.parse(readFileSync(new URL('../native/spec/edits-vectors.json', import.meta.url), 'utf8'));

const lf = (s) => s.replace(/\r\n?/g, '\n');
const changes = (parts) => parts.filter((p) => p.same === undefined);
function holds(before, after, parts) {
  const at = JSON.stringify([before, after, parts]).slice(0, 2000);
  assert.equal(parts.map((p) => p.same ?? p.old).join(''), lf(before), at);
  assert.equal(parts.map((p) => p.same ?? p.new).join(''), lf(after), at);
  parts.forEach((p, i) => {
    assert.ok(p.same === undefined ? p.old !== p.new : p.same !== '', at);
    if (i) assert.notEqual(p.same === undefined, parts[i - 1].same === undefined, `parts take turns: ${at}`);
  });
}

test('the shared vectors', () => {
  for (const v of V.diff) { assert.deepEqual(editParts(v.before, v.after), v.parts, v.about); holds(v.before, v.after, v.parts); }
  for (const v of V.decide.cases) assert.deepEqual(decide(V.decide.parts, v.decisions), v.out);
  for (const v of V.words) assert.equal(editWords(v.part, v.decision), v.words);
  for (const v of V.next) assert.equal(nextOpen(v.decisions, v.from), v.to);
});

test('script without spaces gives small changes, with the engine\'s words and without', async () => {
  const text = [['会議は明日の午後三時からです。', '会議は明日の午後四時からです。', '三', '四'], ['我们明天下午三点开会。', '我们明天下午四点开会。', '三', '四'], ['ร้านนี้อร่อยมาก', 'ร้านนั้นอร่อยมาก', 'นี้', 'นั้น']];
  const { Segmenter } = Intl;
  delete Intl.Segmenter;
  const bare = await import(new URL('../web/xb/rt-edits.js?bare', import.meta.url).href);
  const plain = text.map(([a, b]) => bare.editParts(a, b));
  Intl.Segmenter = Segmenter;
  text.forEach(([a, b, old, now], i) => {
    for (const parts of [editParts(a, b), plain[i]]) {
      holds(a, b, parts);
      const c = changes(parts);
      assert.equal(c.length, 1, JSON.stringify(parts));
      assert.ok(c[0].old.length <= old.length + 2 && c[0].new.length <= now.length + 2, JSON.stringify(c));
    }
  });
});

// a small generator, seeded: the same texts on every run
let seed = 11;
const rnd = (n) => { seed = (Math.imul(seed, 1103515245) + 12345) & 0x7fffffff; return (seed >> 8) % n; };
const WORDS = ['the', 'a', 'cat', 'dog', 'ran', '.', ',', '\n', ' ', '  ', 'home', 'I', 'saw', '会', '議', '😀', '!', "don't", '12.5', '(', ')', '\r\n', '…', 'é', '\ud800'];
const text = (n) => Array.from({ length: rnd(n) }, () => WORDS[rnd(WORDS.length)] + (rnd(2) ? ' ' : '')).join('');

test('whatever the texts, the parts are both of them', () => {
  for (let i = 0; i < 20000; i++) {
    const a = text(18), b = rnd(3) ? a.split(' ').map((w) => (rnd(5) ? w : WORDS[rnd(WORDS.length)])).join(' ') : text(18);
    holds(a, b, editParts(a, b));
  }
  for (const [a, b] of [['the same', 'the same'], ['', ''], [' ', ''], ['', '\n']]) holds(a, b, editParts(a, b));
});

test('20,000 characters a side are quick, whatever is in them', () => {
  const names = Array.from({ length: 900 }, (_, i) => `w${(i * 7919 % 9973).toString(36)}`);
  const long = () => { let s = ''; while (s.length < EDITS_MAX) s += names[rnd(names.length)] + [' ', ' ', ' ', ', ', '. ', '.\n\n'][rnd(6)]; return s.slice(0, EDITS_MAX); };
  const a = long(), han = (n) => Array.from({ length: n }, () => String.fromCharCode(0x4e00 + rnd(400))).join('');
  const h = han(EDITS_MAX);
  const pairs = {
    'one word in twenty': [a, a.split(' ').map((w) => (rnd(20) ? w : 'edited')).join(' ').slice(0, EDITS_MAX)],
    'one word in three': [a, a.split(' ').map((w) => (rnd(3) ? w : names[rnd(names.length)])).join(' ').slice(0, EDITS_MAX)],
    'another text': [a, long()],
    'backwards': [a, a.split(' ').reverse().join(' ')],
    'script without spaces': [h, [...h].map((c) => (rnd(20) ? c : '新')).join('')],
    'other script without spaces': [h, han(EDITS_MAX)],
    'one letter': ['a '.repeat(EDITS_MAX / 2), 'b '.repeat(EDITS_MAX / 2)],
    'full stops': ['.'.repeat(EDITS_MAX), ',.'.repeat(EDITS_MAX / 2)],
    'digits': [Array.from({ length: EDITS_MAX / 2 }, () => rnd(10)).join(' '), Array.from({ length: EDITS_MAX / 2 }, () => rnd(10)).join(' ')],
  };
  for (const [name, [x, y]] of Object.entries(pairs)) {
    // the processor's time, not the clock's: on a busy machine a process waits longer than it works
    const t = process.cpuUsage(), parts = editParts(x, y), used = process.cpuUsage(t), ms = (used.user + used.system) / 1000;
    holds(x, y, parts);
    assert.ok(ms < 1500, `${name}: ${Math.round(ms)} ms`); // (4 to 60 ms: the bound is for a square of the length)
  }
});

test('the runtime sends the parts in place of the two texts; decisions are controlled; a longer text is one change', () => {
  const msgs = [];
  const rt = createRuntime({ post: (m) => msgs.push(m), schedule: () => {}, log: false });
  const show = (before, after, decisions) => { rt.render(html`<edits before=${before} after=${after} decisions=${decisions} @decide=${() => {}}/>`); return rt.flush(); };
  const m = show('one two', 'one three', []);
  assert.deepEqual(m.root, { k: 'r', t: 'edits', p: { decisions: [], parts: [{ same: 'one ' }, { old: 'two', new: 'three' }] }, e: ['decide'] });
  assert.deepEqual(show('one two', 'one three', ['accept']).ops, [['set', 'r', { decisions: ['accept'] }]], 'the same texts: only what was decided');
  assert.equal(msgs.filter((x) => x.op === 'diag').length, 0);
  const body = 'line\n'.repeat(5000);
  const long = show(`Dear all,\n${body}Ada`, `Dear all,\n${body}more\nGrace`, []);
  assert.deepEqual(long.ops[0][2].parts, [{ same: `Dear all,\n${body}` }, { old: 'Ada', new: 'more\nGrace' }]);
  assert.deepEqual(msgs.filter((x) => x.op === 'diag').map((x) => x.code), ['edits-long']);
});

test('too long: the common lines at both ends stay', () => {
  const body = 'line\n'.repeat(5000);
  for (const [a, b] of [[`A\n${body}Z`, `B\n${body}Z`], [`A\n${body}Z`, `A\n${body}`], [body, `${body}x`], [body, body + body], [`x${body}`, body], [body, ''], ['', body]]) holds(a, b, editParts(a, b));
});
