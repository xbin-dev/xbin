// hack/chat-previews.test.mjs — small copies of pictures (web/chat/
// previews.js, D417): which width is asked for a box, that a copy is asked
// for once and kept by the picture's name up to so many bytes, that what
// scrolled away before its turn is never asked for; and where a copy is
// drawn in its box (drawnAt). What moves on a page, and what a
// picture costs there, is the UI harness's agentSlowLink pass. Run by
// `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as P from '../web/chat/previews.js';
const png = (n = 64) => { const b = new Uint8Array(n); b.set([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13, 0x49, 0x48, 0x44, 0x52, 0, 0, 1, 0, 0, 0, 0, 160]); return b; };
const shot = (ref, more = {}) => ({ mime: 'image/png', bytes: 1424988, w: 2880, h: 1800, ref, from: 's1', ...more });

test('a copy is asked for as wide as the picture is drawn, a step of the server\'s, never past 512', () => {
  assert.equal(P.widthFor(shot('1.0'), 34, 18, 2), 64, 'a line\'s thumbnail');
  assert.equal(P.widthFor(shot('1.0'), 175, 98, 3), 256, 'a gallery\'s cell on a phone: a display\'s scale counts at most twice, the box\'s height too');
  assert.equal(P.widthFor(shot('1.0'), 300, 169, 1), 256);
  assert.equal(P.widthFor(shot('1.0'), 416, 260, 1), 512, 'an opened call');
  assert.equal(P.widthFor(shot('1.0'), 416, 260, 2), 512, '…on a finer display: 1024 is over 100 KB');
  assert.equal(P.widthFor(shot('1.0'), 1400, 900, 2, 1024), 1024, 'the large view, before the picture');
  assert.equal(P.widthFor(shot('1.0', { w: 390, h: 6000 }), 300, 169, 2), 64, 'a long page is a sliver in its box');
  assert.equal(P.widthFor(shot('1.0', { w: 40, h: 40 }), 300, 169, 2), 64, 'a small picture, at its own size: all of it');
  assert.equal(P.widthFor(shot('1.0', { w: 90, h: 60 }), 300, 169, 1), 128);
  assert.equal(P.widthFor(shot('1.0', { w: 0, h: 0 }), 300, 169, 1), 256, 'its size not known: the box\'s width');
  assert.equal(P.widthFor(shot('1.0'), 0, 0, 1), 64);
});

test('where a copy is drawn: the picture\'s own shape and never past its own size, whatever the copy\'s is', () => {
  const at = (img, bw, bh, facts, asked) => { const r = P.drawnAt(img, bw, bh, facts, asked); return [Math.round(r.w), Math.round(r.h)]; };
  assert.deepEqual(at(shot('1.0'), 300, 169, { w: 256, h: 160 }, 256), [270, 169], 'a copy narrower than the box fills it');
  assert.deepEqual(at(shot('1.0', { w: 100, h: 50 }), 300, 169, { w: 100, h: 50 }, 256), [100, 50], 'a small picture stays small');
  const unknown = shot('1.0', { w: 0, h: 0 });
  assert.deepEqual(at(unknown, 300, 169, { w: 256, h: 160 }, 256), [270, 169], 'as wide as asked: it may be wider, it fills');
  assert.deepEqual(at(unknown, 300, 169, { w: 90, h: 60 }, 256), [90, 60], 'narrower than asked: that is all of it');
  assert.deepEqual(at(unknown, 300, 169, { w: 0, h: 0 }, 256), [300, 169]);
});

test('a copy is asked for once, however many ask, and found again by its place in the log', async () => {
  P.copies.clear();
  const asked = [];
  let answer;
  const load = (img, want) => { asked.push([img.ref, want]); return new Promise((ok) => { answer = () => ok(new Blob([png()])); }); };
  const a = P.copyOf(shot('7.0'), load, 256), b = P.copyOf(shot('7.0'), load, 256);
  assert.equal(P.heldCopy(shot('7.0')), null);
  answer();
  assert.equal((await a).blob, (await b).blob);
  assert.deepEqual(asked, [['7.0', { w: 256 }]]);
  assert.deepEqual((await a).facts, { mime: 'image/png', w: 256, h: 160, bytes: 64 });
  assert.equal(P.heldCopy(shot('7.0')).step, 256, 'another object of the same picture: its page read again');
  assert.equal(P.heldCopy(shot('7.0', { from: 's2' })), null, 'the same ref of another session is another picture');
  assert.equal((await P.copyOf(shot('7.0'), load, 64)).step, 256, 'a wider copy serves a narrower box');
  assert.equal(asked.length, 1);
  const file = { path: 'a.png', version: 3, run: 9 };
  assert.equal(P.nameOfPicture({ ...file }), P.nameOfPicture({ ...file }));
  for (const f of [{ path: 'a.png', version: 0, run: 9 }, { path: 'a.png', version: 3 }]) assert.notEqual(P.nameOfPicture({ ...f }), P.nameOfPicture({ ...f }), 'a file whose version or whose conversation isn\'t known is only itself');
});

test('a copy that failed is not kept: asked for again', async () => {
  P.copies.clear();
  let n = 0;
  const load = async () => { if (!n++) throw Object.assign(new Error('x'), { again: true }); return png(); };
  await assert.rejects(P.copyOf(shot('8.0'), load, 64), (e) => e.again);
  assert.equal((await P.copyOf(shot('8.0'), load, 64)).facts.w, 256);
  await assert.rejects(P.copyOf(shot('9.0'), async () => new TextEncoder().encode('<svg xmlns="http://www.w3.org/2000/svg"/>'), 64), /could not be drawn/, 'what is no picture by its bytes');
});

test('a picture that is gone keeps the copy there is', async () => {
  P.copies.clear();
  await P.copyOf(shot('8.1'), async () => png(), 64);
  const gone = async () => { throw Object.assign(new Error('410'), { word: 'The version it read is no longer kept' }); };
  assert.equal((await P.copyOf(shot('8.1'), gone, 512)).step, 64);
  await assert.rejects(P.copyOf(shot('8.2'), gone, 512), (e) => e.word === 'The version it read is no longer kept');
  await assert.rejects(P.copyOf(shot('8.1'), async () => { throw Object.assign(new Error('x'), { again: true }); }, 512), (e) => e.again, 'worth asking once more: not settled for');
});

test('copies are kept up to so many bytes, the ones looked at last', () => {
  const c = new P.Copies(300), copy = () => ({ blob: new Blob([png(100)]), facts: {} });
  for (const r of ['1.0', '2.0', '3.0']) c.put(shot(r), 64, copy());
  assert.ok(c.at(shot('1.0'), [64]));
  c.put(shot('4.0'), 64, copy());
  assert.deepEqual(['1.0', '2.0', '3.0', '4.0'].map((r) => !!c.at(shot(r), [64])), [true, false, true, true]);
  assert.equal(c.size, 300);
  c.put(shot('4.0'), 64, copy());
  assert.equal(c.size, 300, 'put again: counted once');
  c.put(shot('5.0'), 64, { blob: new Blob([png(900)]), facts: {} });
  assert.deepEqual([c.size, c.map.size], [900, 1], 'one heavier than all of it is still held: it is being drawn');
});

test('three at a time; what scrolled away before its turn is never asked for', async () => {
  const l = P.lane(3), ran = [], dropped = [], end = new Map(), away = new Set();
  const job = (n) => ({ wanted: () => !away.has(n), dropped: () => dropped.push(n), run: () => { ran.push(n); return new Promise((ok, no) => end.set(n, n === 2 ? no : ok)); } });
  for (let n = 1; n <= 6; n++) l.run(job(n));
  const turn = () => new Promise((r) => { setImmediate(r); });
  await turn();
  assert.deepEqual(ran, [1, 2, 3]);
  away.add(4); away.add(5);
  end.get(2)(new Error('one that failed frees its place'));
  await turn();
  assert.deepEqual([ran, dropped, l.waiting], [[1, 2, 3, 6], [4, 5], 0]);
});
