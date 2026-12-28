// `highlights` (D433): words marked as with a highlighter. What the runtime
// finds (web/xb/rt-highlights.js, native/spec/tree.md "Highlights") — held,
// over random documents, to what must always hold: a document with marks reads
// as it does without, and what is marked is the words asked for —, what an
// older app gets, and the reference renderer by a person's clicks (Playwright,
// else that part skips). The app draws the same trees: HighlightsTests.
import { test, before, after } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { installHooks } from './xbn/hooks.mjs';
import { serve, playwright } from '../native/tools/shots.mjs';

installHooks();
const { html, createRuntime } = await import(new URL('../web/xb-native.js', import.meta.url).href);
const { textMarks, markTokens, PLACES_MAX } = await import('/vendor/xb/rt-highlights.js');
const { markdownTokens } = await import('/vendor/xb/rt-markdown.js');
const { VOCAB } = await import('/vendor/xb/vocab.js');

const words = (text, hs) => (textMarks(text, hs) ?? []).map((m) => text.slice(m.start, m.end));
// what a document says, and what of it is marked, in reading order
function read(tokens) {
  let all = '';
  const hits = [];
  const walk = (x, on) => {
    if (Array.isArray(x)) return x.forEach((y) => walk(y, on));
    if (!x || typeof x !== 'object') return undefined;
    if (x.t === 'br') { all += '\n'; return undefined; }
    if (typeof x.text === 'string') { if (on) hits.push(x.text); for (const m of x.marks ?? []) hits.push(x.text.slice(m.start, m.end)); all += x.text; return undefined; }
    for (const f of ['c', 'items', 'header', 'rows']) if (x[f]) walk(x[f], on || x.t === 'mark');
    return undefined;
  };
  walk(tokens, false);
  return { all, hits };
}
const md = (src, hs) => read(markTokens(markdownTokens(src), hs)).hits;

test('words in plain text: capitals and blanks aside, every place or the nth', () => {
  assert.deepEqual(words('Refund the refund, REFUND.', [{ text: 'refund' }]), ['Refund', 'refund', 'REFUND']);
  assert.deepEqual(words('Refund the refund, REFUND.', [{ text: 'refund', exact: true }]), ['refund']);
  assert.deepEqual(words('Refund the refund, REFUND.', [{ text: 'refund', nth: 3 }]), ['REFUND']);
  assert.deepEqual(words('Refund the refund', [{ text: 'refund', nth: 3 }]), []);
  assert.deepEqual(words('one two\n  three', [{ text: ' two three ' }]), ['two\n  three']);
  assert.deepEqual(words('a.b*c (d)', [{ text: 'b*c (' }]), ['b*c ('], 'no pattern');
  assert.deepEqual(words('aaaa', [{ text: 'aa', nth: 2 }]), ['aa']);
  for (const nothing of ['', '   ']) assert.equal(textMarks('some words', [{ text: nothing }]), undefined, 'an empty search marks nothing');
  assert.equal(textMarks('', [{ text: 'x' }, { start: 0, end: 5 }]), undefined);
});

test('a letter that grows in small letters, accents and emoji stay whole', () => {
  assert.deepEqual(words('İstanbul, İzmir', [{ text: 'izmir' }]), [], '(İ in small letters is i and a dot)');
  assert.deepEqual(words('İstanbul, İzmir', [{ text: 'İzmir' }, { text: 'stanbul' }]), ['stanbul', 'İzmir']);
  assert.deepEqual(words('İstanbul', [{ text: 'İ' }]), ['İ']);
  assert.deepEqual(words('cafe\u0301 ole', [{ text: 'cafe' }]), ['cafe\u0301']);
  assert.deepEqual(words('ok 👍 done', [{ start: 0, end: 4 }]), ['ok 👍'], 'half of a pair is no place to end');
  assert.deepEqual(words('ok 👍 done', [{ start: 4, end: 7 }]), ['👍 d']);
});

test('a stretch; the later one is on top; ids only with a listener', () => {
  assert.deepEqual(words('0123456789', [{ start: 2, end: 5 }, { start: -4, end: 1 }, { start: 8, end: 99 }, { start: 6, end: 6 }, { start: 7, end: 3 }]), ['0', '234', '89']);
  const hs = [{ start: 0, end: 10, tone: 'warn', id: 'a', label: 'why' }, { text: '45', tone: 'ok', id: 'b' }];
  assert.deepEqual(textMarks('0123456789', hs, { ids: true }), [
    { start: 0, end: 4, tone: 'warn', id: 'a', label: 'why' }, { start: 4, end: 6, tone: 'ok', id: 'b' }, { start: 6, end: 10, tone: 'warn', id: 'a', label: 'why' }]);
  assert.deepEqual(textMarks('0123456789', hs)[1], { start: 4, end: 6, tone: 'ok' });
});

test('at most a thousand places', () => {
  assert.equal(textMarks('a '.repeat(5000), [{ text: 'a' }]).length, PLACES_MAX);
  assert.equal(textMarks('a '.repeat(5000), [{ text: 'a' }, { text: 'a', nth: 4000 }]).length, PLACES_MAX);
});

test('markdown: as it is read, across bold, links, lines and paragraphs; cells and items stand apart', () => {
  assert.deepEqual(md('the **big** red [fox](https://a.b)', [{ text: 'big red fox' }]), ['big', ' red ', 'fox']);
  assert.deepEqual(md('one **two**\n\nthree', [{ text: 'two three' }]), ['two', 'three']);
  assert.deepEqual(md('a line\nand on', [{ text: 'line and' }]), ['line', 'and']);
  assert.deepEqual(md('- pay\n- rent', [{ text: 'payrent' }]), []);
  assert.deepEqual(md('| a | b |\n|---|---|\n| ab | cd |', [{ text: 'abcd' }, { text: 'cd' }]), ['cd']);
  assert.deepEqual(md('run `make x` now', [{ text: 'make' }]), ['make']);
  assert.deepEqual(md('```\nmake x\nmake y\n```', [{ text: 'make', nth: 2 }, { text: 'x\nmake' }]), ['x\nmake'], 'the later on top');
  assert.deepEqual(md('a &amp; b', [{ text: 'a & b' }]), ['a & b']);
  assert.deepEqual(md('two *two* two', [{ text: 'two', nth: 2 }]), ['two']);
  // a stretch counts in the source, which isn't what is shown: the words are used
  assert.deepEqual(md('**ab** cd', [{ start: 0, end: 4, text: 'cd' }]), ['cd']);
});

test('what is the same stays the same object: the diff passes over it', () => {
  const t = markdownTokens('one\n\ntwo\n\nthree');
  assert.equal(markTokens(t, [{ text: 'nowhere' }]), t);
  const m = markTokens(t, [{ text: 'two' }]);
  assert.ok(m[0] === t[0] && m[1] !== t[1] && m[2] === t[2]);
  assert.equal(markTokens(t, [{ text: 'two' }]), m, 'and a document drawn again isn\'t searched again');
  assert.notEqual(markTokens(t, [{ text: 'two', tone: 'ok' }]), m);
  assert.deepEqual(t, markdownTokens('one\n\ntwo\n\nthree'), 'the tokens themselves are left alone');
});

test('random documents read the same with their marks, and what is marked is what was asked for', () => {
  let seed = 7;
  const rnd = (n) => { seed = (seed * 1103515245 + 12345) % 2147483648; return Math.floor(seed / 65536) % n; };
  const W = ['ab', 'Ab', 'ba', 'a', 'é', '👍', 'İ', '`ab`', '**ab a**', '[ba ab](https://x.y)', '*a*', '~~ba~~'], S = [' ', '  ', '\n', '\n\n', '\n- ', '\n> '];
  let marked = 0;
  for (let i = 0; i < 3000; i++) {
    const src = Array.from({ length: 1 + rnd(12) }, () => W[rnd(W.length)] + S[rnd(S.length)]).join('');
    const hs = Array.from({ length: 1 + rnd(3) }, () => ({ text: Array.from({ length: 1 + rnd(3) }, () => W[rnd(7)]).join(' '), exact: !rnd(3), nth: rnd(3) || undefined, tone: ['ok', 'warn'][rnd(2)] }));
    const t = markdownTokens(src), out = markTokens(t, hs), was = read(t), now = read(out), at = JSON.stringify([src, hs]);
    assert.equal(now.all, was.all, at);
    marked += now.hits.length;
    const asked = hs.map((h) => h.text.toLowerCase().replace(/\s+/g, ' '));
    for (const h of now.hits) assert.ok(asked.some((a) => a.includes(h.trim().toLowerCase().replace(/\s+/g, ' '))), `${JSON.stringify(h)} in ${at}`);
    const plain = src.replace(/\W/g, ' '), m = textMarks(plain, hs);
    for (let j = 0; j < (m?.length ?? 0); j++) assert.ok(m[j].start < m[j].end && (!j || m[j - 1].end <= m[j].start), at);
  }
  assert.ok(marked > 2000, `${marked} marks`);
});

// one render's tree and what was said about it, in an app of these revisions
async function tree(t, caps = {}) {
  const sent = [], diags = [];
  const prims = { ...Object.fromEntries(Object.entries(VOCAB.prims).map(([k, p]) => [k, p.rev])), ...caps };
  const rt = createRuntime({ post: (m) => (m.op === 'diag' ? diags.push(`${m.code}: ${m.message}`) : sent.push(m)), caps: { v: 1, prims, features: VOCAB.features } });
  rt.render(t);
  await new Promise((r) => setTimeout(r, 20));
  return { root: sent.find((m) => m.op === 'mount')?.root, diags, unsupported: sent.filter((m) => m.op === 'unsupported') };
}

test('an older app draws the words without their marks, and nothing is reported', async () => {
  const hs = [{ text: 'refund' }], on = () => {};
  const t = html`<screen><text highlights=${hs} @highlight=${on}>a refund</text><markdown source="a refund" highlights=${hs} @highlight=${on}/><message text="a refund" highlights=${hs} @highlight=${on}/></screen>`;
  const old = await tree(t, { text: 2, markdown: 2, message: 5 });
  assert.deepEqual(old.root.c.map((n) => [n.p.marks, n.p.highlights, n.e]), [[undefined, undefined, undefined], [undefined, undefined, undefined], [undefined, undefined, undefined]]);
  assert.ok(!JSON.stringify(old.root).includes('"mark"'));
  assert.deepEqual([old.unsupported, old.diags], [[], []]);
  const now = await tree(t);
  assert.deepEqual(now.root.c.map((n) => [!!n.p.marks || JSON.stringify(n.p.tokens).includes('"mark"'), n.p.highlights, n.e]), Array(3).fill([true, undefined, ['highlight']]));
  assert.deepEqual([now.unsupported, now.diags], [[], []]);
});

test('a highlight that can mark nothing is said once; an empty search isn\'t', async () => {
  const r = await tree(html`<screen><text highlights=${[{ tone: 'ok' }]}>x</text><markdown source="x" highlights=${[{ start: 0, end: 1 }]}/><text highlights=${[{ text: '' }]}>x</text></screen>`);
  assert.equal(r.diags.length, 2, r.diags.join('\n'));
  assert.match(r.diags[0], /<text> highlights: each wants the words as text, or start and end/);
  assert.match(r.diags[1], /<markdown> highlights: each wants the words as text —/);
});

test('the words stand 4.5:1 and more on every tint', () => {
  const L = (x) => { const [r, g, b] = [1, 3, 5].map((i) => parseInt(x.slice(i, i + 2), 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)); return 0.2126 * r + 0.7152 * g + 0.0722 * b; };
  const C = (a, b) => (Math.max(L(a), L(b)) + 0.05) / (Math.min(L(a), L(b)) + 0.05);
  const js = readFileSync(new URL('../web/xb/render-theme.js', import.meta.url), 'utf8'); // (its module wants a page)
  for (const name of ['LIGHT', 'DARK']) {
    const s = Object.fromEntries([...js.split(`const ${name} = {`)[1].split('};')[0].matchAll(/'?([a-z0-9-]+)'?: '(#[0-9A-F]{6})'/g)].map((m) => [m[1], m[2]]));
    const tints = Object.entries(s).filter(([k]) => /^mark(-|$)/.test(k));
    assert.equal(tints.length, 1 + VOCAB.tokens.tone.length);
    for (const [k, v] of tints) assert.ok(C(v, s.text) >= 6 && C(v, s.surface) >= 1.25, `${k} ${v}: ${C(v, s.text)}, ${C(v, s.surface)} from the card`);
  }
});

let pw = null;
try { pw = playwright(); } catch { /* skipped below */ }
const skip = pw ? false : 'Playwright not found (set PLAYWRIGHT_DIR)';
let site, browser;
before(async () => { if (skip) return; site = await serve(); browser = await pw.chromium.launch(); });
after(async () => { await browser?.close(); site?.close(); });

test('the reference renderer: marks in all three, a tap on one with an id, a link in one stays a link', { skip }, async () => {
  const page = await browser.newPage({ viewport: { width: 390, height: 1600 } }), errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(`http://127.0.0.1:${site.address().port}/vendor/xb/fixture.html`);
  await page.waitForFunction(() => window.xbnFixture);
  await page.evaluate((t) => window.xbnFixture.load(t), JSON.parse(readFileSync(new URL('../native/fixtures/highlights/expected.json', import.meta.url), 'utf8')));
  const last = () => page.evaluate(() => window.xbnFixture.events.at(-1)?.slice(0, 3)), count = () => page.evaluate(() => window.xbnFixture.events.length);
  const at = (k) => page.locator(`[data-k="${k}"]`);
  assert.deepEqual(await at('r.1.0:l1').locator('mark').allTextContents(), ['invoice', 'INVOICE', 'by Friday we will move to another supplier.']);
  assert.equal((await at('r.1.0:l1').textContent()).trim().slice(0, 33), 'The invoice for November is wrong');
  await at('r.1.0:l1').getByRole('button').click();
  assert.deepEqual(await last(), ['r.1.0:l1', 'highlight', { id: 'threat' }]);
  const n = await count();
  await at('r.1.0:l1').locator('mark').first().click();
  assert.equal(await count(), n, 'one without an id is only marked');
  // the whole address is a link, and marked
  assert.equal(await at('r.1.0:l2').locator('a.t-link mark.hl-accent').textContent(), 'billing@example.com');
  // across bold, a line's end and the next paragraph; by the keyboard too
  assert.deepEqual(await at('r.2.0').locator('mark.hl-warn').allTextContents(), ['promised twice', 'and never booked.', 'It was promised again']);
  await at('r.2.0').locator('mark.hl-warn').last().focus();
  await page.keyboard.press('Enter');
  assert.deepEqual(await last(), ['r.2.0', 'highlight', { id: 'promise' }]);
  await at('r.2.0').locator('a mark').click();
  assert.deepEqual(await at('r.2.0').locator('pre mark, td mark').allTextContents(), ['never booked', 'CREDIT_NOTE']);
  assert.deepEqual(await at('r.3.1').locator('mark').allTextContents(), ['refund', 'on Friday']);
  await at('r.3.1').locator('mark.tap').click();
  assert.deepEqual(await last(), ['r.3.1', 'highlight', { id: 'date' }]);
  assert.deepEqual(errors, []);
  await page.close();
});
