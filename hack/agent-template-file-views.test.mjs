// hack/agent-template-file-views.test.mjs — how a session file is looked at
// (builtin-templates/agent/model/file-views.js), and a sheet as a grid
// (model/sheet.js): places, colours in either theme, texts that run on, what
// a copied range is (D442).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { both, fileIcon, pictureType, said, scaled, viewOf } from '../builtin-templates/agent/model/file-views.js';
import { axis, colours, copied, letters, place, room, step } from '../builtin-templates/agent/model/sheet.js';

const bin = (path, mime = '', bytes = 9) => ({ path, mime, bytes, binary: true }), txt = (path, mime = '') => ({ path, mime, bytes: 9 });

test('every kind has its view, by its type and else its name', () => {
  for (const [f, want] of [
    [bin('a.xlsx', 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'), 'sheet'], [bin('a.XLSM', 'application/octet-stream'), 'sheet'], [bin('book', 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'), 'sheet'],
    [txt('a.csv', 'text/csv'), 'sheet'], [bin('large.tsv', 'text/tab-separated-values'), 'sheet'], [txt('a.csv'), 'sheet'],
    [bin('a.pdf', 'application/pdf'), 'pages'], [bin('a.docx'), 'drawn'], [bin('a.pptx', 'application/vnd.openxmlformats-officedocument.presentationml.presentation'), 'drawn'],
    [bin('a.png', 'image/png'), 'picture'], [bin('a.heic', 'image/heic'), 'picture'], [bin('a.bmp'), 'picture'], [txt('a.svg', 'image/svg+xml'), 'picture'],
    [bin('a.mp3', 'audio/mpeg'), 'sound'], [bin('a.mp4', 'video/mp4'), 'film'],
    [txt('a.md', 'text/markdown'), 'prose'], [bin('long.md', 'text/markdown'), 'words'], [bin('a.log', 'text/plain', 1 << 20), 'words'], [bin('a.log', 'text/plain', 3 << 20), ''],
    [txt('a.js', 'text/javascript'), ''], [txt('a.txt'), ''], [bin('a.xls', 'application/vnd.ms-excel'), ''], [bin('a.zip', 'application/zip'), ''], [bin('x'), ''], [null, ''],
    // a text by that name is no workbook, and no picture
    [txt('a.xlsx'), ''], [txt('a.png'), ''],
  ]) assert.equal(viewOf(f), want, JSON.stringify(f));
});

test('a text that has a view opens as the one people come for', () => {
  assert.deepEqual([both(txt('a.csv')), both(txt('a.svg')), both(txt('a.md')), both(txt('a.js')), both(bin('a.xlsx')), both(null)], ['view', 'view', 'text', '', '', '']);
  assert.deepEqual([scaled(bin('a.png', 'image/png')), scaled(bin('a.bmp', 'image/bmp')), scaled(txt('a.svg', 'image/svg+xml'))], [true, false, false]);
  assert.deepEqual([pictureType(txt('a.svg', 'text/plain')), pictureType(bin('a.bmp')), pictureType(bin('a.avif', 'image/avif'))], ['image/svg+xml', 'image/bmp', 'image/avif']);
  assert.deepEqual([fileIcon(bin('a.xlsx')), fileIcon(bin('a.pptx')), fileIcon(bin('a.docx')), fileIcon(txt('a.js'))], ['grid', 'chart', 'doc', '']);
  assert.equal(said(new Error('protected by a password')), 'Protected by a password');
});

test('letters', () => assert.deepEqual([1, 26, 27, 52, 703, 16384].map(letters), ['A', 'Z', 'AA', 'AZ', 'AAA', 'XFD']));

test('where rows stand, with some hidden and some of another height', () => {
  const a = axis(10, 20, [[2, 3, 0], [5, 5, 40]]);
  assert.deepEqual([a.start(1), a.start(2), a.start(4), a.start(5), a.start(6), a.start(10), a.total], [0, 20, 20, 40, 80, 160, 180]);
  assert.deepEqual([a.size(1), a.size(3), a.size(5), a.size(10)], [20, 0, 40, 20]);
  assert.deepEqual([-5, 0, 19, 20, 39, 40, 79, 80, 179, 9999].map(a.at), [1, 1, 1, 4, 4, 5, 5, 6, 10, 10]);
  // the arrow keys go past what is hidden, and stop at the ends
  assert.deepEqual([step(a, 1, 1), step(a, 4, -1), step(a, 1, -1), step(a, 10, 1), step(a, 0, 1), step(a, 11, -1), step(a, 1, 4)], [4, 1, 1, 10, 1, 10, 7]);
});

test('…of a very long sheet, and of none', () => {
  const a = axis(800000, 20, [[400000, 400000, 22]], 1.1, 20);
  assert.equal(a.total, 800000 * 22 + 2);
  for (const i of [1, 399999, 400000, 400001, 799999, 800000]) assert.equal(a.at(a.start(i)), i);
  const none = axis(0, 20);
  assert.deepEqual([none.total, none.at(50), none.size(1)], [0, 1, 20]);
  // spans past the end, and one after the other
  const b = axis(5, 10, [[1, 2, 30], [3, 9, 5], [12, 13, 1]]);
  assert.deepEqual([b.total, b.start(3), b.at(74)], [75, 60, 5]);
});

test('colours are read in both themes', () => {
  assert.deepEqual(colours({}), { ink: '', fill: '', paper: false });
  assert.deepEqual(colours({ bg: '#FFFFFF' }), { ink: '', fill: '', paper: true }); // painted white: paper
  const blue = colours({ c: '#0000FF' }).ink;
  assert.match(blue, /^light-dark\(rgb\(0 0 255\), rgb\((\d+) \1 255\)\)$/);
  assert.ok(+blue.match(/, rgb\((\d+)/)[1] > 90, blue); // (lighter where the page is dark)
  assert.equal(colours({ c: '#F2F2F2' }).ink, '');        // white on white: written to be hidden, or for a fill that isn't there
  assert.deepEqual(colours({ bg: '#1F3864', c: '#FFFFFF' }), { ink: 'rgb(255 255 255)', fill: 'rgb(31 56 100)', paper: false });
  assert.equal(colours({ bg: '#1F3864' }).ink, 'rgb(255 255 255)');
  assert.equal(colours({ bg: '#FFFF00' }).ink, 'rgb(0 0 0)');
  assert.equal(colours({ bg: '#FF0000', c: '#FF0000' }).ink, 'rgb(0 0 0)');
  assert.match(colours({ c: '#0000FF' }, '#FF0000').ink, /rgb\(255 0 0\)/); // a number format's own colour counts first
});

test('a text runs over what is empty beside it, and no further', () => {
  const cols = axis(6, 50, []);
  const t = { t: 'a long title' };
  assert.equal(room([t, null, null, { t: 'x' }], 1, {}, cols, 6, 400), 150);
  assert.equal(room([t, null, null], 1, {}, cols, 6, 120), 150);
  assert.equal(room([t, null, null], 1, {}, cols, 6, 1000), 300);
  assert.equal(room([t, { t: '', s: '4' }], 1, {}, cols, 6, 400), 50);
  assert.equal(room([{ t: '123', k: 'n' }, null], 1, {}, cols, 6, 400), 50);
  assert.equal(room([t, null], 1, { w: true }, cols, 6, 400), 50);
  assert.equal(room([t, null], 1, { h: 'center' }, cols, 6, 400), 50);
});

test('a copied range is what a spreadsheet takes', () => {
  const rows = [[{ t: 'a' }, { t: '1,5' }], [null, { t: 'two\nlines' }], [{ t: 'say "x"' }]];
  const at = (r, c) => rows[r - 1]?.[c - 1] || null;
  assert.equal(copied({ r: 1, c: 1, r2: 3, c2: 2 }, at), 'a\t1,5\n\t"two\nlines"\n"say ""x"""\t');
  assert.equal(copied({ r: 3, c: 2, r2: 1, c2: 1 }, at), copied({ r: 1, c: 1, r2: 3, c2: 2 }, at));
  assert.equal(copied({ r: 2, c: 2, r2: 2, c2: 2 }, at), 'two\nlines'); // one cell: its text as it is
  assert.deepEqual([place({ r: 4, c: 2, r2: 4, c2: 2 }), place({ r: 9, c: 28, r2: 4, c2: 2 })], ['B4', 'B4:AB9']);
});
