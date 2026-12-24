// hack/chat-media.test.mjs — the images an agent read (D398): what
// web/chat/media-model.js takes for an image (its bytes, never what was
// declared, never SVG), the images on a call's record in each adapter's
// shape, a read that named a path alone, the gallery's items, the shelf that
// keeps them; and the rule that lays a small call out in place (D399,
// pretty-model.js inlineCall). Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as M from '../web/chat/media-model.js';
import { records, outcome } from '../web/chat/tools.js';
import { block, newToolRecord } from '../web/chat/blocks.js';
import { inlineCall, INLINE, linesOf, bytesOf } from '../web/chat/pretty-model.js';

const b64 = (bytes) => Buffer.from(bytes).toString('base64');
const str = (s) => [...Buffer.from(s, 'latin1')];
const be32 = (n) => [n >>> 24, (n >> 16) & 255, (n >> 8) & 255, n & 255];
const pad = (a, n = 64) => [...a, ...Array(Math.max(0, n - a.length)).fill(0)];
const png = (w, h) => pad([...str('\x89PNG\r\n\x1a\n'), ...be32(13), ...str('IHDR'), ...be32(w), ...be32(h), 8, 6, 0, 0, 0]);
const sof = (w, h) => [0xff, 0xc0, 0, 17, 8, h >> 8, h & 255, w >> 8, w & 255, 3];
const exif = (o) => { const t = [...str('II'), 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 1, 3, 0, 1, 0, 0, 0, o, 0, 0, 0]; const seg = [...str('Exif\0\0'), ...t]; return [0xff, 0xe1, 0, seg.length + 2, ...seg]; };
const SVG = '<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"></svg>';

test('an image is what its bytes say: PNG, JPEG, GIF, WebP and their sizes', () => {
  const at = (a) => M.sniff(Uint8Array.from(a));
  assert.deepEqual(at(png(1600, 900)), { mime: 'image/png', w: 1600, h: 900 });
  assert.deepEqual(at(pad([...str('GIF89a'), 0x40, 1, 0xf0, 0])), { mime: 'image/gif', w: 320, h: 240 });
  assert.deepEqual(at(pad([0xff, 0xd8, 0xff, 0xe0, 0, 4, 0, 0, ...sof(1280, 800)])), { mime: 'image/jpeg', w: 1280, h: 800 });
  assert.deepEqual(at(pad([0xff, 0xd8, ...exif(6), ...sof(1280, 800)], 96)), { mime: 'image/jpeg', w: 800, h: 1280 }, 'a turned photo is as tall as it is shown');
  for (const [o, turned] of [[0, false], [1, false], [4, false], [5, true], [8, true], [9, false], [255, false]]) assert.deepEqual(at(pad([0xff, 0xd8, ...exif(o), ...sof(1280, 800)], 96)), { mime: 'image/jpeg', w: turned ? 800 : 1280, h: turned ? 1280 : 800 }, `orientation ${o}: only 5 to 8 turn it`);
  assert.deepEqual(at(pad([...str('RIFF'), 0, 0, 0, 0, ...str('WEBPVP8X'), 10, 0, 0, 0, 0, 0, 0, 0, 0x3f, 6, 0, 0x83, 3, 0])), { mime: 'image/webp', w: 1600, h: 900 });
  assert.deepEqual(at(pad([...str('RIFF'), 0, 0, 0, 0, ...str('WEBPVP8 '), 0, 0, 0, 0, 0, 0, 0, 0x9d, 1, 0x2a, 0x40, 1, 0xf0, 0])), { mime: 'image/webp', w: 320, h: 240 });
  for (const no of [str(SVG), str('<?xml version="1.0"?>' + SVG), str('%PDF-1.7 and more of it'), str('BM and a bitmap header here'), [], [0x89]]) assert.equal(at(no), null);
});

test('a truncated or hostile header reads as no size, never as a throw or a loop', () => {
  for (const a of [[0xff, 0xd8, 0xff, 0xe1, 0, 0, ...Array(40).fill(0xff)], [0xff, 0xd8, ...exif(6).slice(0, 14)], pad([0xff, 0xd8, 0xff, 0xda]), str('\x89PNG\r\n\x1a\nshort')]) {
    const r = M.sniff(Uint8Array.from(a));
    assert.ok(r && !r.w && !r.h, JSON.stringify(r));
  }
  assert.equal(M.imageOf('not base64 at all, really!'), null);
  assert.equal(M.imageOf(''), null);
  assert.equal(M.imageOf(null), null);
});

test('a JPEG whose size lies past a long preamble is still read, from its head alone', () => {
  const icc = Array(60000).fill(7);
  const i = M.imageOf(b64([0xff, 0xd8, 0xff, 0xe2, (icc.length + 2) >> 8, (icc.length + 2) & 255, ...icc, ...sof(640, 480), ...Array(64).fill(0)]));
  assert.deepEqual([i.w, i.h], [640, 480]);
  const p = M.imageOf(b64(png(10, 20)));
  assert.equal(p.bytes, png(10, 20).length);
  assert.ok(M.dataURL(p).startsWith('data:image/png;base64,iVBOR'));
});

// one read in each adapter's shape
const PIC = b64(png(1600, 900));
const read = (content, more = {}) => records([
  { seq: 1, type: 'tool.call', data: { id: 'r', kind: 'read', status: 'in_progress', title: 'Read a.png', locations: [{ path: '/w/apps/crm/shots/a.png' }], ...more } },
  { seq: 2, type: 'tool.update', data: { id: 'r', status: 'completed', content } }])[0].rec;
const image = (data, mimeType = 'image/png') => ({ type: 'content', content: { type: 'image', data, mimeType } });
const text = (t) => ({ type: 'content', content: { type: 'text', text: t } });

test('the picture a call answered with is on its record; the type declared is not believed', () => {
  const claude = read([image(PIC, 'image/svg+xml')]);
  assert.deepEqual(claude.images.map(({ data, ...x }) => x), [{ mime: 'image/png', bytes: 64, w: 1600, h: 900 }]);
  assert.equal(claude.images[0].data, PIC);
  assert.equal(outcome(claude), null);
  const opencode = read([text('Image read successfully'), image(PIC)]);
  assert.equal(opencode.images.length, 1);
  assert.equal(outcome(opencode), null, 'not "1 line"');
  assert.deepEqual(read([image(b64(str(SVG + ' '.repeat(40))), 'image/png')]).images, [], 'an SVG is never an image, whatever it says it is');
  assert.equal(M.pathOf(read([image(b64(str(SVG + ' '.repeat(40))))])), '', 'a picture came: not a path alone');
  assert.deepEqual(read([text(`![x](data:image/png;base64,${PIC})`)]).images, [], 'nor is a markdown image in a text');
});

// the same picture as xbind sends it with images=ref (docs/protocol/agents.md)
const byRef = (c) => ({ type: 'content', content: { type: 'image', ...c } });
const REF = { mimeType: 'image/png', ref: '41.0', bytes: 1424988, w: 2880, h: 1800 };

test('a picture by reference is on the record as one in base64 is, without its bytes', () => {
  const r = read([text('Image read successfully'), byRef(REF), image(PIC), byRef({ ...REF, ref: '41.2', mimeType: 'image/jpeg', w: 0, h: 0 })]);
  assert.deepEqual(r.images.map(({ data, ...x }) => x), [{ mime: 'image/png', bytes: 1424988, w: 2880, h: 1800, ref: '41.0' }, { mime: 'image/png', bytes: 64, w: 1600, h: 900 }, { mime: 'image/jpeg', bytes: 1424988, w: 0, h: 0, ref: '41.2' }]);
  assert.deepEqual([r.images[0].data, r.images[1].data], [undefined, PIC], 'both forms of an item are read');
  assert.equal(r.otherImages, undefined);
  assert.equal(M.pathOf(r), '');
  assert.deepEqual(M.factsOf(r.images[0]), ['PNG', '2880 × 1800', '1.4 MB']);
  const other = read([byRef({ mimeType: '', other: true }), byRef({ mimeType: 'image/svg+xml', ref: '41.1', bytes: 9, w: 1, h: 1 })]);
  assert.deepEqual([other.images, other.otherImages], [[], 2], 'one of no type drawn is said, never drawn');
  assert.deepEqual(read([byRef({ mimeType: 'image/png', ref: '1.0', bytes: -4, w: '9', h: NaN })]).images, [{ mime: 'image/png', bytes: 0, w: 0, h: 0, ref: '1.0' }], 'numbers that are none: not known');
});

test('a later content list without a picture keeps the one there was', () => {
  const r = records([{ seq: 1, type: 'tool.call', data: { id: 'r', kind: 'read', content: [image(PIC)] } }, { seq: 2, type: 'tool.update', data: { id: 'r', status: 'completed', content: [text('done')] } }])[0].rec;
  assert.equal(r.images.length, 1);
});

test('a read that named an image file alone says so: Codex\'s link, xbin Agent\'s words', () => {
  const codex = read([{ type: 'content', content: { type: 'resource_link', uri: 'file:///w/apps/crm/shots/a.png', name: 'a.png' } }]);
  assert.equal(M.pathOf(codex), '/w/apps/crm/shots/a.png');
  assert.equal(M.pathOf(read([text('Showing read-a.png (image/png, 3 KB) — …; the image follows.')], { locations: [], rawInput: { path: 'shots/a.PNG' } })), 'shots/a.PNG');
  assert.equal(outcome(codex), null);
  assert.equal(M.pathOf(read([image(PIC)])), '', 'not when the picture came');
  assert.equal(M.pathOf(read([text('x')], { locations: [{ path: 'a.svg' }] })), '', 'an SVG is source');
  assert.equal(M.pathOf({ ...codex, status: 'failed' }), '');
  assert.equal(M.pathOf({ ...codex, kind: 'edit' }), '');
  assert.deepEqual(M.callMedia(codex, 'apps/crm').map((x) => [x.name, x.standing, x.img]), [['shots/a.png', 'path', null]]);
});

test('a path is the tile\'s own only when its text says so, and never climbs or names a hidden file', () => {
  for (const [p, want] of [['/ws/apps/crm/shots/a.png', 'shots/a.png'], ['shots/a.png', 'shots/a.png'], ['./a.png', 'a.png'], ['/tmp/a.png', ''], ['/ws/apps/crm2/a.png', ''],
    ['../other/a.png', ''], ['/ws/apps/crm/../secret/a.png', ''], ['.git/a.png', ''], ['a//b.png', ''], ['~/a.png', ''], ['', '']]) assert.equal(M.tileFile(p, 'apps/crm'), want, p);
  assert.equal(M.tileFile('a.png', ''), '');
});

const tool = (k, images, more = {}) => block('tool', k, { rec: { ...newToolRecord('c' + k), kind: 'read', status: 'completed', rawInput: { file_path: `shots/${k}.png` }, images }, children: null, at: k * 1000, ...more });
const img = () => M.imageOf(PIC);

test('the gallery\'s items: whose each is, nested ones too, each at its row', () => {
  const task = tool(3, []);
  task.rec = { ...task.rec, kind: 'think', rawInput: { description: 'check floats' } };
  task.children = [tool(4, [img(), img()])];
  const child = block('agent', 6, { title: 'Reviewer', ref: 'x', blocks: [tool(7, [img()])] });
  const list = M.mediaOf([tool(1, [img()]), block('assistant', 2, { text: 'hi' }), task, child], { who: 'Claude Code', tile: 'apps/crm' });
  assert.deepEqual(list.map((x) => [x.key, x.row, x.who, x.sub]), [['1:0', '1', 'Claude Code', false], ['4:0', '3', 'Sub-agent: check floats', true], ['4:1', '3', 'Sub-agent: check floats', true], ['7:0', '6', 'Sub-agent: Reviewer', true]]);
  assert.deepEqual(M.counts(list), { all: 4, own: 1, sub: 3 });
  assert.equal(M.mediaOf([tool(1, [img()])], { from: 's9', sub: true, who: 'z' })[0].key, 's9/1:0');
});

test('the shelf keeps what the page let go, newest first, up to its bytes; what the transcript holds never goes', () => {
  const s = new M.Shelf(PIC.length * 3);
  const at = (...ks) => M.mediaOf(ks.map((k) => tool(k, [img()])));
  assert.equal(s.put(at(1, 2), true), true);
  s.put(at(2, 3), true); // the page with 1 went
  assert.deepEqual(s.items().map((x) => x.k), ['3', '2', '1']);
  s.put(at(3, 4, 5), true); // two the shelf alone holds, of three's room
  assert.deepEqual(s.items().map((x) => x.k), ['5', '4', '3', '2', '1']);
  s.put(at(6, 7, 8, 9, 10), true); // five of three's room: the oldest go; those of the transcript stay, past the bound too
  assert.deepEqual(s.items().map((x) => x.k), ['10', '9', '8', '7', '6', '5', '4', '3']);
  const t = new M.Shelf(PIC.length * 3); // one read back beside a transcript that holds more than the bound (a gap's picture: it was let go at once)
  t.put(at(1, 2, 3, 5, 6), true);
  t.put(at(4));
  assert.deepEqual(t.items().map((x) => x.k), ['6', '5', '4', '3', '2', '1']);
  s.put(s.items().filter((x) => Number(x.k) > 5), true);
  const same = s.items();
  const held = same.map((x) => x);
  assert.equal(s.put(held, true), false);
  assert.equal(s.items(), same, 'nothing changed: the same list');
});

test('the shelf keeps references, however many: they weigh nothing', () => {
  const s = new M.Shelf(100);
  const ref = (k) => M.mediaOf([tool(k, [{ mime: 'image/png', bytes: 3e6, w: 10, h: 10, ref: `${k}.0` }])]);
  for (let k = 1; k <= 500; k++) s.put(ref(k), true); // each page let go for the next
  assert.equal(s.items().length, 500);
});

test('an image\'s facts, one word each', () => {
  assert.deepEqual(M.factsOf({ mime: 'image/png', w: 1600, h: 900, bytes: 217088 }), ['PNG', '1600 × 900', '212 KB']);
  assert.deepEqual(M.factsOf({ mime: '', w: 0, h: 0, bytes: 0 }), []);
  for (const v of Object.values(M.MEDIA_WORDS)) assert.ok(typeof v !== 'string' || !v.includes('\u00b7'));
});

// ---- a small call laid out in place (D399) -------------------------------------------------------

test('a small call\'s arguments and JSON answer are laid out where they are', () => {
  assert.deepEqual(inlineCall({ kind: 'other', args: { account: 'brightwell' }, answers: ['{"name":"Brightwell","value":48200}'] }),
    [{ as: 'value', value: { account: 'brightwell' } }, { as: 'value', value: { name: 'Brightwell', value: 48200 } }]);
  assert.deepEqual(inlineCall({ kind: 'other', args: { a: 1 }, answers: ['# not **markdown** by this rule', ''] })[1], { as: 'text', value: '# not **markdown** by this rule' });
});

test('source is never laid out, nor a call with a view of its own', () => {
  for (const kind of ['read', 'search', 'edit', 'delete', 'move', 'execute', 'switch_mode']) assert.equal(inlineCall({ kind, args: { a: 1 }, answers: ['{"b":2}'] }), null, kind);
});

test('nothing to lay out: a text alone, nothing at all', () => {
  assert.equal(inlineCall({ kind: 'other', args: {}, answers: ['done'] }), null);
  assert.equal(inlineCall({ kind: 'other', args: null, answers: [] }), null);
  assert.equal(inlineCall(null), null);
});

test('at most 4096 bytes and 16 lines, both together, a line one more for every 100 characters', () => {
  const rows = (n) => Object.fromEntries(Array.from({ length: n }, (_, i) => [`k${i}`, i]));
  assert.ok(inlineCall({ kind: 'other', args: rows(16) }));
  assert.equal(inlineCall({ kind: 'other', args: rows(17) }), null);
  assert.equal(inlineCall({ kind: 'other', args: rows(10), answers: [JSON.stringify(rows(7))] }), null, 'the arguments and the answer count together');
  assert.equal(linesOf('x'.repeat(100)), 1);
  assert.equal(linesOf('x'.repeat(101)), 2);
  assert.equal(linesOf('a\nb\n'), 2);
  assert.equal(linesOf({ a: { b: 1, c: [1, 2] } }), 5, 'a nested value has a line of its own');
  assert.ok(inlineCall({ kind: 'other', args: { t: 'x'.repeat(1600) } }));
  assert.equal(inlineCall({ kind: 'other', args: { t: 'x'.repeat(1601) } }), null);
  // bytes, as UTF-8: few lines, but too much
  assert.equal(INLINE.bytes, 4096);
  assert.equal(bytesOf('é'), 2);
  assert.equal(bytesOf('😀'), 4);
  const wide = '漢'.repeat(1400); // 14 lines, 4200 bytes
  assert.equal(linesOf(wide), 14);
  assert.equal(inlineCall({ kind: 'other', args: { t: wide } }), null);
  assert.ok(inlineCall({ kind: 'other', args: { t: '漢'.repeat(1300) } }));
});

test('deep nesting ends, and is too much', () => {
  let v = {};
  for (let i = 0; i < 5000; i++) v = { a: v };
  assert.equal(inlineCall({ kind: 'other', args: v }), null);
});
