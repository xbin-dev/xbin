// hack/agent-template-file-views.test.mjs — how a session file is looked at
// (builtin-templates/agent/model/file-views.js), and why it isn't; a sheet as
// a grid (model/sheet.js): places, where a key goes, merged cells, colours in
// either theme, texts that run on, what is a number, what a copied range is;
// and questions that are given up (model/asks.js) (D442).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { dropped, makeAsks } from '../builtin-templates/agent/model/asks.js';
import { both, fileIcon, gone, lasts, pale, pause, pictureType, said, scaled, scan, viewOf } from '../builtin-templates/agent/model/file-views.js';
import { axis, colours, copied, cut, figure, leap, letters, over, place, reach, room, span, step, unseen } from '../builtin-templates/agent/model/sheet.js';

const bin = (path, mime = '', bytes = 9) => ({ path, mime, bytes, binary: true }), txt = (path, mime = '') => ({ path, mime, bytes: 9 });

test('every kind has its view, by its type and else its name', () => {
  for (const [f, want] of [
    [bin('a.xlsx', 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'), 'sheet'], [bin('a.XLSM', 'application/octet-stream'), 'sheet'], [bin('book', 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'), 'sheet'],
    [txt('a.csv', 'text/csv'), 'sheet'], [bin('large.tsv', 'text/tab-separated-values'), 'sheet'], [txt('a.csv'), 'sheet'],
    [bin('a.pdf', 'application/pdf'), 'pages'], [bin('a.docx'), 'drawn'], [bin('a.pptx', 'application/vnd.openxmlformats-officedocument.presentationml.presentation'), 'drawn'],
    [bin('a.dotm', 'application/octet-stream'), 'drawn'], [bin('a.ppsx', 'application/vnd.openxmlformats-officedocument.presentationml.slideshow'), 'drawn'], [bin('a.potm'), 'drawn'],
    [bin('a.png', 'image/png'), 'picture'], [bin('a.heic', 'image/heic'), 'picture'], [bin('a.tif', 'application/octet-stream'), 'pages'], [bin('scan', 'image/tiff'), 'pages'], [bin('a.bmp'), 'picture'], [txt('a.svg', 'image/svg+xml'), 'picture'],
    [bin('a.mp3', 'audio/mpeg'), 'sound'], [bin('a.mp4', 'video/mp4'), 'film'],
    [txt('a.md', 'text/markdown'), 'prose'], [bin('long.md', 'text/markdown'), 'words'], [bin('a.log', 'text/plain', 1 << 20), 'words'], [bin('a.log', 'text/plain', 3 << 20), ''],
    [txt('a.js', 'text/javascript'), ''], [txt('a.txt'), ''], [bin('a.zip', 'application/zip'), ''], [bin('x'), ''], [null, ''],
    // the formats before 2007: the backend says what they are; a table that Windows sends as one is a table
    [bin('a.xls', 'application/vnd.ms-excel'), 'sheet'], [bin('a.XLS', 'application/octet-stream'), 'sheet'], [bin('a', 'application/msword'), 'drawn'], [bin('a.doc'), 'drawn'], [bin('a.pps'), 'drawn'], [bin('a.csv', 'application/vnd.ms-excel'), 'sheet'],
    [bin('a.xlsb', 'application/vnd.ms-excel.sheet.binary.macroenabled.12'), ''], [txt('a.doc'), ''], [txt('dot'), ''],
    // …and a text that is large by such a name: words to translate, a graph
    [bin('django.pot', 'text/x-gettext-translation-template', 1e5), 'words'], [bin('a.dot', 'text/vnd.graphviz', 1e5), 'words'], [bin('a.pot'), 'drawn'],
    // a text by that name is no workbook, and no picture
    [txt('a.xlsx'), ''], [txt('a.png'), ''],
  ]) assert.equal(viewOf(f), want, JSON.stringify(f));
});

test('a text that has a view opens as the one people come for', () => {
  assert.deepEqual([both(txt('a.csv')), both(txt('a.svg')), both(txt('a.md')), both(txt('a.js')), both(bin('a.xlsx')), both(null)], ['view', 'view', 'text', '', '', '']);
  assert.deepEqual([scaled(bin('a.png', 'image/png')), scaled(bin('a.bmp', 'image/bmp')), scaled(txt('a.svg', 'image/svg+xml'))], [true, false, false]);
  assert.deepEqual([pictureType(txt('a.svg', 'text/plain')), pictureType(bin('a.bmp')), pictureType(bin('a.avif', 'image/avif'))], ['image/svg+xml', 'image/bmp', 'image/avif']);
  assert.deepEqual([fileIcon(bin('a.xlsx')), fileIcon(bin('a.ppsm')), fileIcon(bin('a.dotm')), fileIcon(txt('a.js')), fileIcon(bin('a.tiff')), fileIcon(bin('a.pdf'))], ['grid', 'chart', 'doc', '', 'photo', 'doc']);
  assert.deepEqual([scan(bin('a.TIF')), scan(bin('a', 'image/tiff')), scan(bin('a.png', 'image/png')), scan(txt('a.tif')), scan(null)], [true, true, false, false, false]);
  assert.equal(said(new Error('protected by a password')), 'Protected by a password');
});

test('a picture that is lost on white paper is known by its pixels', () => {
  const INK = { '.': [0, 0, 0, 0], W: [255, 255, 255, 255], w: [255, 255, 255, 90], K: [0, 0, 0, 255], k: [0, 0, 0, 60], B: [31, 61, 255, 255], G: [200, 200, 204, 255], M: [150, 150, 150, 255] };
  const lost = (...rows) => pale(rows.flatMap((r) => [...r].flatMap((c) => INK[c])), rows[0].length);
  assert.equal(lost('........', '.WW..WW.', '.WW..WW.', '........'), true);      // a white logo
  assert.equal(lost('........', '.BB..WW.', '.WW..WW.', '..W..WW.'), true);      // …with a mark in a dark colour, which is seen on either
  assert.equal(lost('........', '.wWw.wW.', '.wWw.wW.', '........'), true);      // …thin, its edges half there
  assert.equal(lost('........', '.GG..GG.', '.GG..GG.', '........'), true);      // …of a grey that is next to white
  assert.equal(lost('........', '.KK..KK.', '.KK..KK.', '........'), false);     // a black one
  assert.equal(lost('........', '.MM..MM.', '.MM..MM.', '........'), false);     // one that is seen on both
  assert.equal(lost('K.K.K...', '....BB..', '.BB.BB..', 'KKKKKKKK'), false);     // a chart, its figures black
  assert.equal(lost('kkkkkkkk', 'kWWWWWWk', 'kWKWKWWk', 'kWWWWWWk'), false);     // a white window with letters in it, in its shadow
  assert.equal(lost('WWWWWWWW', 'WWWWWWWW', 'WWWWWWWW', 'WWWWWWWW'), false);     // white all over: it has a ground of its own
  assert.equal(lost('........', '........', '........', '........'), false);
});

test('why a file isn\'t shown, and whether asking again helps', () => {
  const e = (status, message = 'no') => Object.assign(new Error(message), { status });
  assert.deepEqual([404, 410, 415, 422, 403].map((s) => lasts(e(s))), [true, true, true, true, true]);
  // a backend that starts, one that took too long, no connection at all
  assert.deepEqual([500, 502, 503, 504, 408, 425, 429].map((s) => lasts(e(s))), Array(7).fill(false));
  assert.deepEqual([lasts(new TypeError('Failed to fetch')), lasts(null), gone(e(410)), gone(e(404)), gone(null)], [false, false, true, false, false]);
  assert.equal(said(e(410, 'pin.xlsx v1 is not kept (it is at v13)')), 'This version isn’t kept any more');
  assert.deepEqual(['Failed to fetch', 'Load failed', 'NetworkError when attempting to fetch resource.'].map((m) => said(new TypeError(m))), Array(3).fill('No connection'));
  assert.deepEqual(['error 502', 'HTTP 504', 'other documents are being read: try again', 'error 404'].map((m) => said(new Error(m))), ['No answer', 'No answer', 'Other documents are being read', 'Error 404']);
  // by itself it is asked for again, later each time, ten seconds later at most
  assert.deepEqual([1, 2, 3, 4, 40].map(pause), [1500, 3000, 6000, 10000, 10000]);
});

test('a question nobody waits for any more is given up, and that is no error', () => {
  const asks = makeAsks(), first = asks.one(1), other = asks.one('sizes'), again = asks.one(1);
  assert.deepEqual([first, other, again].map((s) => s.aborted), [true, false, false]); // the one before it about the same
  asks.drop('sizes'); asks.drop('what was never asked');
  assert.deepEqual([other.aborted, again.aborted], [true, false]);
  asks.end();
  assert.equal(again.aborted, true);
  assert.equal(asks.one(1).aborted, false);
  assert.deepEqual([dropped(first.reason), dropped(new TypeError('Failed to fetch')), dropped(Object.assign(new Error('no'), { status: 410 })), dropped(null)], [true, false, false, false]);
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

test('no key leads to a row the sheet doesn\'t have, or doesn\'t show', () => {
  const none = axis(20, 20, [[1, 20, 0]]);
  assert.deepEqual([step(none, 0, 1), step(none, 21, -1), step(none, 7, 1), step(none, 7, -1)], [0, 0, 7, 7]);
  const last = axis(10, 20, [[8, 10, 0]]);
  assert.deepEqual([last.at(9999), step(last, 11, -1), step(last, 7, 1)], [7, 7, 7]); // (what is past the last one shown is that one)
  const first = axis(10, 20, [[1, 3, 0]]);
  assert.deepEqual([first.at(0), step(first, 0, 1)], [4, 4]);
});

test('a page on or back passes over nothing that wasn\'t whole in sight', () => {
  const even = axis(100, 20), mixed = axis(60, 20, [[11, 14, 300], [20, 20, 1500], [31, 31, 400], [40, 45, 0]]);
  assert.deepEqual([leap(even, 1, 500, 1), leap(even, 26, 500, 1), leap(even, 100, 500, 1), leap(even, 100, 500, -1), leap(even, 1, 500, -1)], [25, 50, 100, 76, 1]);
  // from row r one sees r and all that is whole in the next `page` pixels: the next stop is never past the one after those
  for (const [ax, page] of [[even, 500], [mixed, 500], [mixed, 230]]) {
    for (const d of [1, -1]) {
      for (let r = 1; r <= ax.n; r++) {
        if (!ax.size(r)) continue;
        const to = leap(ax, r, page, d), a = Math.min(r, to), z = Math.max(r, to);
        assert.ok(to === step(ax, r, d) || ax.start(z) + ax.size(z) - ax.start(a) <= page, `${r} to ${to} by ${page * d}`);
        assert.ok(ax.size(to) > 0 && (d > 0 ? to >= r : to <= r), `${r} to ${to}`);
      }
    }
  }
});

test('merged cells: which reach into the rows in sight, and which one a cell is of', () => {
  const m = [[1, 1, 1, 9000], [2, 5, 3, 6], [4, 100, 5, 120]], by = reach(m, 4, 6);
  assert.deepEqual([...by].map(([r, l]) => [r, l.length]), [[4, 1], [5, 2], [6, 2]]);
  assert.equal(reach(m, 8000, 8001).get(8000)[0], m[0]);
  assert.equal(reach(m, 9001, 9100).size, 0);
  assert.deepEqual([over(m, 6, 3), over(m, 6, 4), over(m, 110, 4)], [m[1], undefined, m[2]]);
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
  assert.deepEqual(colours({}), { ink: '', fill: '', line: '', paper: false, past: '' });
  assert.deepEqual(colours({ bg: '#FFFFFF' }), { ink: '', fill: '', line: '', paper: true, past: '' }); // painted white: paper
  const blue = colours({ c: '#0000FF' }).ink;
  assert.match(blue, /^light-dark\(rgb\(0 0 255\), rgb\((\d+) \1 255\)\)$/);
  assert.ok(+blue.match(/, rgb\((\d+)/)[1] > 90, blue); // (lighter where the page is dark)
  assert.equal(colours({ c: '#F2F2F2' }).ink, '');        // white on white: written to be hidden, or for a fill that isn't there
  assert.deepEqual(colours({ bg: '#1F3864', c: '#FFFFFF' }), { ink: 'rgb(255 255 255)', fill: 'rgb(31 56 100)', line: 'light-dark(rgb(0 0 0), rgb(255 255 255))', paper: false, past: '' });
  assert.equal(colours({ bg: '#1F3864' }).ink, 'rgb(255 255 255)');
  assert.equal(colours({ bg: '#FFFF00' }).ink, 'rgb(0 0 0)');
  assert.match(colours({ c: '#0000FF' }, '#FF0000').ink, /rgb\(255 0 0\)/); // a number format's own colour counts first
  // what of a text runs on past its fill has the ink it would have without one
  assert.deepEqual(['#FF0000', '#FFFFFF', ''].map((c) => colours({ bg: '#FFF2CC', c }).past), ['#FF0000', '#FFFFFF', ''].map((c) => colours({ c }).ink));
});

test('the red of a number that is less than nothing is read, and is red, on the dark theme\'s own panel and on any fill', () => {
  const hex = (h) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16));
  const lum = (c) => { const [r, g, b] = c.map((v) => (v / 255 <= 0.04045 ? v / 255 / 12.92 : ((v / 255 + 0.055) / 1.055) ** 2.4)); return 0.2126 * r + 0.7152 * g + 0.0722 * b + 0.05; };
  const reads = (ink, bg, least) => { const [x, y] = [lum(ink), lum(hex(bg))]; assert.ok(Math.max(x, y) / Math.min(x, y) >= least, `${ink} on ${bg}: ${(Math.max(x, y) / Math.min(x, y)).toFixed(2)}`); };
  const panel = readFileSync(new URL('../web/theme.css', import.meta.url), 'utf8').match(/--bx-panel: (#[0-9A-F]{6});\s*\/\* windows/)[1];
  for (const c of ['#FF0000', '#C00000', '#0000FF', '#000080', '#7030A0']) reads(colours({}, c).ink.match(/, rgb\((\d+) (\d+) (\d+)\)\)$/).slice(1).map(Number), panel, 4.45);
  for (const bg of ['#C00000', '#FF0000', '#1F3864', '#FFC7CE', '#FFFF00', '#808080', '#000000']) {
    const ink = colours({ bg }, '#FF0000').ink.match(/\d+/g).map(Number);
    reads(ink, bg, 2.95);
    assert.ok(ink[0] > ink[1] + 60 && ink[0] > ink[2] + 60, `${ink} on ${bg} isn't red`);
  }
});

test('the lines of a filled cell are seen on the dark page, from the fill and from beside it', () => {
  const hex = (h) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16)), panel = '#1F2028';
  const lum = (c) => { const [r, g, b] = c.map((v) => (v / 255 <= 0.04045 ? v / 255 / 12.92 : ((v / 255 + 0.055) / 1.055) ** 2.4)); return 0.2126 * r + 0.7152 * g + 0.0722 * b + 0.05; }, off = (a, b) => Math.max(lum(a), lum(b)) / Math.min(lum(a), lum(b));
  for (const bg of ['#FFF2CC', '#E2EFDA', '#D9E2F3', '#FFFF00', '#A9D08E', '#A0A0A0', '#808080', '#C00000', '#1F3864', '#7F6000', '#000000']) {
    const { line } = colours({ bg, c: '#FF0000' }), [, day, night] = line.match(/^light-dark\((rgb\([^)]*\)), (rgb\([^)]*\))\)$/), ink = night.match(/\d+/g).map(Number); // (whatever the cell's ink)
    assert.equal(day, 'rgb(0 0 0)');                                          // as in the file
    assert.ok(off(ink, hex(bg)) >= 2.5 && off(ink, hex(panel)) >= 2.5, `${line} on ${bg}: ${off(ink, hex(bg)).toFixed(2)}, ${off(ink, hex(panel)).toFixed(2)}`);
  }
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
  // past the last column there is paper, as far as it goes; not where something stands before it
  assert.deepEqual([room([t, null, null], 1, {}, cols, 6, 1000, 5000), room([t, null, null], 1, {}, cols, 6, 1000, 200), room([t, null, null], 1, {}, cols, 6, 120, 200)], [1000, 500, 150]);
  assert.deepEqual([room([t, null, null, null, null, { t: 'x' }], 1, {}, cols, 6, 1000, 5000), room([t, null, null, null, null, { t: '', s: '4' }], 1, {}, cols, 6, 1000, 5000), room([null, null, null, null, null, t], 6, {}, cols, 6, 300, 5000), room([null, null, null, null, null, { t: '1', k: 'n' }], 6, {}, cols, 6, 300, 5000)], [250, 250, 300, 50]);
});

test('what there is of a sheet that isn\'t seen is said', () => {
  const says = (l, rows = [], cols = []) => unseen({ rows: 63, cols: 5, ...l }, axis(l.rows || 63, 20, rows), axis(l.cols || 5, 64, cols)).map((x) => [x.of, x.icon, x.say, x.tip].join('|'));
  assert.deepEqual(says({}), []);
  assert.deepEqual([{ cut: true }, { cut: 'rows' }, { cut: 'cols' }, { cut: 'rows cols' }, { cut: 'texts' }, { cut: 'cols texts' }, {}].map(cut).map((c) => Object.keys(c).filter((k) => c[k]).join(' ')), ['rows', 'rows', 'cols', 'rows cols', 'texts', 'cols texts', '']);
  assert.deepEqual([says({ rows: 187500, cut: 'rows' }), says({ rows: 4, cols: 1024, cut: 'cols' }), says({ rows: 300000, cols: 1024, cut: 'rows cols' }), says({ rows: 1, cut: true })].flat().map((s) => s.split('|')[2]),
    ['First 187,500 rows', 'First 1,024 columns', 'First 300,000 rows, 1,024 columns', 'First row']);
  assert.deepEqual(says({}, [[3, 31, 0]], [[2, 2, 0]]), ['hidden|eye-slash|29 rows, 1 column|Hidden in the workbook']);
  // all its rows are there, and some of their texts aren't: the file is damaged
  assert.deepEqual([says({ cut: 'texts' }), says({ cols: 1024, cut: 'cols texts' })], [['texts||Texts missing|The file is damaged: some cells have lost their text'], ['cut||First 1,024 columns|The file has more', 'texts||Texts missing|The file is damaged: some cells have lost their text']]);
  // a filter's rows are its own: how many it lets through, of how many; a column can only be hidden by hand
  assert.deepEqual(says({ filter: true }, [[3, 31, 0]], [[2, 3, 0]]), ['filter|filter|34 of 63 rows|A filter leaves out 29 rows', 'hidden|eye-slash|2 columns|Hidden in the workbook']);
  assert.deepEqual(says({ charts: 1, pictures: 2, shapes: 3, comments: 12 }), ['chart|chart|1|1 chart not shown', 'picture|photo|2|2 pictures not shown', 'shape|maximize|3|3 shapes not shown', 'comment|chat|12|12 comments not shown']);
});

test('how many of some rows are shown is known without going through them', () => {
  const a = axis(20, 20, [[2, 3, 0], [5, 5, 40], [9, 12, 0], [20, 20, 0]]), one = (x, z) => { let n = 0; for (let i = x; i <= z; i++) if (a.size(i)) n++; return n; };
  for (let x = 1; x <= 20; x++) for (let z = x; z <= 20; z++) assert.equal(a.shown(x, z), one(x, z), `${x} to ${z}`);
  assert.deepEqual([a.hidden, axis(5, 0, [[2, 2, 10]]).hidden, axis(5, 20).hidden, axis(0, 20).hidden], [7, 4, 0, 0]);
});

test('what is read as a number is known, so that none is ever cut', () => {
  for (const t of ['1250000.5', '-1,250,000.50', '(1 250,00)', '+48 123 456 789', '4400 1250 0000', '€ 1,250', '$5', '12 %', '1’250.00', '1250 €']) assert.equal(figure({ t }), true, t);
  for (const t of ['Q1 2026', '12 apples', 'v1.2', '2026-01-02', 'a long title', '=A1*2', '', '…', '-', '12:30']) assert.equal(figure({ t }), false, t);
  assert.equal(figure({ t: 'Jan 26', k: 'n' }), true); // a number, whatever it is written as
  assert.equal(figure({ t: '#DIV/0!', k: 'c' }), false);
  assert.equal(figure({ t: '12', q: true }), false);
});

test('a copied range is what a spreadsheet takes', () => {
  const rows = [[{ t: 'a' }, { t: '1,5' }], [null, { t: 'two\nlines' }], [{ t: 'say "x"' }]];
  const at = (r, c) => rows[r - 1]?.[c - 1] || null;
  assert.equal(copied({ r: 1, c: 1, r2: 3, c2: 2 }, at), 'a\t1,5\n\t"two\nlines"\n"say ""x"""\t');
  assert.equal(copied({ r: 3, c: 2, r2: 1, c2: 1 }, at), copied({ r: 1, c: 1, r2: 3, c2: 2 }, at));
  assert.equal(copied({ r: 2, c: 2, r2: 2, c2: 2 }, at), 'two\nlines'); // one cell: its text as it is
  assert.equal(copied({ r: 1, c: 1, r2: 3, c2: 2 }, at, (r) => r !== 2), 'a\t1,5\n"say ""x"""\t'); // without the rows a filter leaves out
  assert.deepEqual([place({ r: 4, c: 2, r2: 4, c2: 2 }), place({ r: 9, c: 28, r2: 4, c2: 2 })], ['B4', 'B4:AB9']);
  assert.deepEqual(span({ r: 9, c: 3, r2: 4, c2: 2 }), { r1: 4, r2: 9, c1: 2, c2: 3, n: 12 });
});
