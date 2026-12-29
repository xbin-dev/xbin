// file-views-stub.mjs — the session files that file-views.mjs, conv-files.mjs,
// sheet-grid.mjs and sheet-rows.mjs look at, in the page over the stubbed
// backend: made-up workbooks (of each sheet its layout, and what a cell holds
// in a version), a table, a PDF, a Word document and texts. How the page asks
// for them is noted, and what it gives up; an answer can be made slow or to
// fail. And what the scripts do in the page: open one, scroll, read a cell and
// the line over the grid.
import { ORIGIN, STUB, serveTile, launch, checker } from './backend.mjs';

const { ok, done } = checker();
export { ok };
const now = Math.floor(Date.now() / 1000);
const XLSX = 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet';
const seed = {
  runs: [{ id: 1, title: 'plan the quarter', status: 'idle', parentId: 0, rootId: 1, activityMs: 3000 }],
  views: { 1: { access: 'owner', run: { id: 1, title: 'plan the quarter', status: 'idle', parentId: 0, rootId: 1 }, memory: {}, files: [{ path: 'a' }],
    messages: [{ id: 1, runId: 1, seq: 1, role: 'user', content: 'go', created: now - 900 }, { id: 2, runId: 1, seq: 4, role: 'assistant', content: 'done', created: now - 800 }],
    steps: [{ id: 9, runId: 1, seq: 3, kind: 'render', created: now - 850, detail: JSON.stringify({ path: 'out.xlsx.html', version: 1, doc: 'out.xlsx', docVersion: 2, docBytes: 90, docMime: XLSX }) }] } },
  me: { kind: 'user', user: 'admin', level: 'terminal', manager: true, epochMs: 0 },
};

const browser = await launch();
export async function open(viewport = { width: 1300, height: 800 }, before = null, more = {}) {
  const ctx = await browser.newContext({ viewport, permissions: [], colorScheme: 'light', ...more });
  await serveTile(ctx);
  await ctx.addInitScript(STUB, seed);
  await ctx.addInitScript((mime) => {
    const x = (version = 1) => ({ bytes: 70, version, mime, binary: true });
    const F = window.__files = {
      'book.xlsx': x(), 'locked.xlsx': x(), 'out.xlsx': x(2),
      'table.csv': { bytes: 8, version: 1, mime: 'text/csv', content: 'a,b\n1,2\n' }, 'paper.pdf': { bytes: 900, version: 1, mime: 'application/pdf', binary: true },
      'letter.docx': { bytes: 900, version: 1, mime: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document', binary: true },
      'mark.svg': { bytes: 90, version: 1, mime: 'image/svg+xml', content: '<svg xmlns="http://www.w3.org/2000/svg" width="40" height="20"><script>window.top.__ran = 1</script><rect width="40" height="20" fill="red"/></svg>' },
      'white.svg': { bytes: 90, version: 1, mime: 'image/svg+xml', content: '<svg xmlns="http://www.w3.org/2000/svg" width="40" height="20"><rect x="10" y="5" width="20" height="10" fill="white"/><rect x="2" y="8" width="6" height="4" fill="#1F3DFF"/></svg>' }, // (a white logo with a mark in a dark colour)
      'zero.png': { bytes: 0, version: 1, mime: 'image/png', binary: true, w: 8, h: 4 }, 'bad.png': { bytes: 9, version: 1, mime: 'image/png', binary: true, w: 8, h: 4 }, 'zero.mp3': { bytes: 0, version: 1, mime: 'audio/mpeg', binary: true },
      'broken.svg': { bytes: 9, version: 1, mime: 'image/svg+xml', content: '<svg xmlns="http://www.w3.org/2000/svg"><rect' },
      'logo.png': { bytes: 90, version: 1, mime: 'image/png', binary: true, w: 8, h: 4 }, 'pale.png': { bytes: 90, version: 1, mime: 'image/png', binary: true, w: 8, h: 4 },
      'notes.md': { bytes: 9, version: 1, mime: 'text/markdown', content: '# Title' }, 'call.mp3': { bytes: 9, version: 1, mime: 'audio/mpeg', binary: true }, 'old.doc': { bytes: 5, version: 1, mime: 'application/msword', binary: true }, 'pack.zip': { bytes: 5, version: 1, mime: 'application/zip', binary: true }, 'empty.txt': { bytes: 0, version: 1, mime: 'text/plain', content: '' }, 'empty.csv': { bytes: 0, version: 1, mime: 'text/csv', content: '' },
      'scan.tif': { bytes: 9e6, version: 3, mime: 'image/tiff', binary: true }, 'odd.tif': { bytes: 9e6, version: 3, mime: 'image/tiff', binary: true },
    };
    const j = window.__json, ask = window.__asked = [];
    window.__slow = () => 0; window.__fail = () => null; // of a question (its path and what it asks): ms until it is answered; {status, error} or 'net' instead of an answer
    window.__kept = {};                                  // path → the earliest version still kept (a table's own: what each of its versions was)
    const wav = Uint8Array.from(atob('UklGRiwAAABXQVZFZm10IBAAAAABAAEAQB8AAEAfAAABAAgAZGF0YQgAAACAgICAgICAgA=='), (c) => c.charCodeAt(0));
    const png = Uint8Array.from(atob('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='), (c) => c.charCodeAt(0));
    window.__left = [];                                  // the questions that were given up before they were answered: that ends them, as it does a fetch
    const late = (ms, q, s) => new Promise((ok, no) => { const go = () => { clearTimeout(t); window.__left.push(q); no(s.reason); }, t = setTimeout(() => { s?.removeEventListener('abort', go); ok(); }, ms); s?.addEventListener('abort', go); });
    const wait = async (q, o) => { const ms = window.__slow(q); if (ms) await late(ms, q, o?.signal); const f = window.__fail(q); if (f === 'net') throw new TypeError('Failed to fetch'); return f ? j({ error: f.error || 'the backend is not there' }, f.status || 502) : null; };
    window.__route('GET', /\/runs\/1\/files$/, () => j(Object.entries(F).map(([path, { content, ...f }]) => ({ path, ...f }))));
    window.__route('GET', /\/runs\/1\/view\?limit=1$/, () => j({ run: { id: 1 }, messages: [], steps: [], links: [], memory: {}, files: Object.keys(F).map((path) => ({ path })) }));
    window.__route('GET', /\/runs\/1\/file\?path=([^&]*)/, async (m, o) => { const p = decodeURIComponent(m[1]); return await wait(`file ${p}`, o) || (F[p] ? j({ path: p, ...F[p], content: F[p].content || undefined }) : j({ error: 'no such file' }, 404)); }); // (an empty text comes without its content)
    window.__route('PUT', /\/runs\/1\/file$/, (m, o) => { const b = JSON.parse(o.body), f = F[b.path] ||= { version: 0, bytes: 0, mime: '' }; f.content = b.content; f.version++; return j({ path: b.path, version: f.version, bytes: b.content.length }); });

    window.__route('GET', /\/runs\/1\/raw\?(.*)$/, async (m, o) => { const q = new URLSearchParams(m[1]), what = `raw ${q.get('path')} v${q.get('v') || ''}`; ask.push(what); return await wait(what, o) || (q.get('path') === 'call.mp3' ? new Response(wav, { headers: { 'Content-Type': 'audio/wav' } }) : new Response(q.get('path') === 'zero.mp3' ? '' : 'x')); });
    // (a black bar and a white one, on nothing)
    const bars = { 'logo.png': 'iVBORw0KGgoAAAANSUhEUgAAAAgAAAAECAYAAACzzX7wAAAAFUlEQVR42mNgIAAYkdj/sckxMVAKAFhbAQR+e457AAAAAElFTkSuQmCC', 'pale.png': 'iVBORw0KGgoAAAANSUhEUgAAAAgAAAAECAYAAACzzX7wAAAAIElEQVR42mNgIAAYYYz/////R5FgZGRkYGBgYGKgFAAAYzoEBLDdr6AAAAAASUVORK5CYII=' };
    // (the black one is written white)
    window.__route('GET', /\/runs\/1\/thumb\?(.*)$/, async (m, o) => { const q = new URLSearchParams(m[1]), p = q.get('path'), v = +(q.get('v') || F[p].version), a = bars[p === 'logo.png' && v > 1 ? 'pale.png' : p]; return await wait(`thumb ${p} v${v}`, o) || new Response(a ? Uint8Array.from(atob(a), (c) => c.charCodeAt(0)) : F[p].bytes ? 'no picture' : '', { headers: { 'Content-Type': 'image/png' } }); });
    const LONG = 'long '.repeat(300), n = (t, more) => ({ t: String(t), k: 'n', ...more }), page = 200, many = (k, f) => Array.from({ length: k }, (_, i) => f(i + 1));
    // the workbooks: of each sheet its layout, and what a cell holds in version v (null: nothing)
    const B = window.__books = {
      // 1000 rows of four columns, a merged title, sheets of their own for a note and what is hidden
      'book.xlsx': [
        { name: 'Data', layout: { rows: 1000, cols: 4, width: 64, widths: [[4, 4, 200]], height: 20, heights: [[1, 1, 40], [10, 10, 0]], freeze: [0, 2], merges: [[1, 1, 4, 1]] },
          cell: (r, c, v) => (r === 1 ? (c === 1 ? { t: `The title, v${v}`, s: '1' } : null) : r === 2 ? { t: ['n', 'twice', 'when', 'text'][c - 1], s: '2' } : [n(r), n(r * 2, { f: `A${r}*2` }), n('2026-01-02', { v: '2026-01-02 10:00:00' }), r === 3 ? { t: 'long long long…', m: true } : { t: `row ${r}` }][c - 1]) },
        { name: 'Notes', layout: { rows: 1, cols: 1, width: 64, height: 20, charts: 2 }, cell: () => ({ t: 'a note' }) },
        { name: 'Old', hidden: true, layout: { rows: 1, cols: 1, width: 64, height: 20 }, cell: () => ({ t: 'old' }) }],
      // a long one with a frozen heading and a frozen column; a note in a hundred is longer than a page has of it
      'ledger.xlsx': [{ name: 'Ledger', layout: { rows: 30000, cols: 5, width: 90, height: 20, freeze: [1, 1] }, cell: (r, c, v) => (r === 1 ? { t: ['No', 'Debit', 'Credit', 'Note', 'By'][c - 1] } : c === 4 ? (r % 100 === 7 ? { t: `v${v} note ${r}…`, m: true } : { t: `note ${r}` }) : n(r * c + v / 10)) }],
      // columns too narrow for what is in them
      'numbers.xlsx': [{ name: 'Numbers', layout: { rows: 12, cols: 6, width: 90, height: 20, widths: [[1, 1, 50], [3, 3, 50], [5, 5, 50]], merges: [[1, 9, 2, 9], [1, 10, 1, 11]] },
        cell: (r, c) => ({ 1: [n('1250000.5'), { t: 'x' }, { t: '1250000.5' }, { t: 'x' }, { t: 'a long word here' }], 2: [n('12.5'), null, { t: '1250000.5' }], 3: [n('-1,250,000.50', { s: '1' }), null, { t: '4400 1250 0000', s: '2' }], 4: [n('1250000.5', { s: '2' }), null, n('2026-01-02')], 5: [n('0.5'), null, n('1,250', { s: '3' })],
          9: [n('123456789012')], 10: [n('1250000.5')] })[r]?.[c - 1] || null, styles: { 1: { b: true }, 2: { w: true }, 3: { z: 24 } } }],
      // numbers of every length, some less than nothing, in more columns than are in sight; a row of short texts that may wrap
      'wide.xlsx': [{ name: 'Wide', layout: { rows: 40, cols: 30, width: 90, height: 20, freeze: [1, 0] }, cell: (r, c) => (c === 1 ? { t: `row ${r}` } : r === 12 ? { t: 'ok', s: 'w' } : n(`${r % 3 ? '' : '-'}${(r * 7919 * c) % 10 ** (1 + r % 9)}`, c === 3 ? { f: `SUM(D${r}:AD${r})*1.0000001` } : {})), styles: { w: { w: true } } }],
      // …with lines of its own around some, a total among them that is filled
      'lines.xlsx': [{ name: 'Lines', layout: { rows: 6, cols: 4, width: 90, height: 20 }, cell: (r, c) => n(r * c, r === 3 && c > 1 ? { s: String(c) } : r === 5 ? { s: c < 3 ? 'p' : 'd' } : {}), styles: { 2: { e: 'tB' }, 3: { e: 'TRBL' }, 4: { e: 'b' }, p: { e: 'tB', bg: '#FFF2CC' }, d: { e: 'tB', bg: '#1F3864' } } }],
      // more in the file than was read: rows, columns, both; and of one row alone (as it was said before it said which)
      'part.xlsx': [{ name: 'Rows', layout: { rows: 187500, cols: 3, width: 90, height: 20, cut: 'rows' }, cell: (r, c) => n(r * c) }, { name: 'Columns', layout: { rows: 4, cols: 1024, width: 60, height: 20, freeze: [0, 1], cut: 'cols' }, cell: (r, c) => n(r * c) },
        { name: 'Both', layout: { rows: 300000, cols: 1024, width: 60, height: 20, cut: 'rows cols' }, cell: (r, c) => n(r * c) }, { name: 'One', layout: { rows: 1, cols: 2, width: 60, height: 20, cut: true }, cell: (r, c) => n(r * c) }, { name: 'All', layout: { rows: 9, cols: 2, width: 60, height: 20, charts: 1 }, cell: (r, c) => n(r * c) },
        { name: 'Much', layout: { rows: 900, cols: 20, width: 60, height: 20, cut: 'rows', filter: true, heights: [[4, 9, 0]], widths: [[2, 2, 0]], charts: 1, pictures: 2, shapes: 3, comments: 4 }, cell: (r, c) => n(r * c) }],
      // two sheets of short names with much to say of them, and one with a name of its own
      'two.xlsx': ['Q1', 'Q2', 'Costs 2026', 'Income statement, as planned'].map((name) => ({ name, layout: { rows: 60, cols: 4, width: 60, height: 20, filter: true, heights: [[4, 32, 0]], widths: [[2, 2, 0]], charts: 1, pictures: 2, shapes: 3, comments: 12 }, cell: (r, c) => n(r * c) })),
      // what a bank writes before its table, whose headings are the 17th row
      'bank.xlsx': [{ name: 'Bank', layout: { rows: 900, cols: 4, width: 120, height: 20, head: 17 }, cell: (r, c) => (r < 17 ? (c === 1 && r % 3 ? { t: `before ${r}` } : null) : r === 17 ? { t: ['Date', 'What', 'Sum', 'Left'][c - 1], s: 'h' } : c < 3 ? { t: `${'ab'[c - 1]} ${r}` } : n(r * c)), styles: { h: { b: true, t: true } } }, { name: 'Long', layout: { rows: 700000, cols: 4, width: 120, height: 20, head: 17, cut: 'rows', heights: [[699980, 700000, 0]] }, cell: (r, c) => (r === 17 ? { t: 'ABCD'[c - 1] } : n(r * c)) }],
      // rows a filter leaves out, and a column somebody hid; both by hand; and marks for what isn't shown
      'orders.xlsx': [{ name: 'Orders', layout: { rows: 60, cols: 4, width: 90, height: 20, filter: true, heights: many(29, (i) => [i * 2 + 1, i * 2 + 1, 0]), widths: [[3, 3, 0]] }, cell: (r, c) => (r === 1 ? { t: ['No', 'Region', 'Old', 'Sum'][c - 1] } : c === 2 ? { t: r % 2 ? 'South' : 'North' } : n(r * c)) },
        { name: 'By hand', layout: { rows: 60, cols: 4, width: 90, height: 20, heights: [[5, 9, 0]], widths: [[2, 3, 0]] }, cell: (r, c) => n(r * c) }, { name: 'Marks', layout: { rows: 3, cols: 2, width: 90, height: 20, comments: 12, pictures: 1 }, cell: (r, c) => n(r * c) }],
      // texts with nothing beside them but paper: a list in one column; a title and a note longer than their table; and in a sheet that has more columns
      'list.xlsx': [{ name: 'List', layout: { rows: 400, cols: 1, width: 64, height: 20 }, cell: (r) => ({ t: `somebody.${r}@a-long-domain.example.org${r === 350 ? ' and a great deal more that is said of the one in row three hundred and fifty, to its very end' : ''}` }) },
        { name: 'Table', layout: { rows: 9, cols: 3, width: 64, height: 20, merges: [[1, 9, 3, 9]] }, cell: (r, c) => ({ '1 1': { t: 'Exchange rates used for the annual report, as they were published on the last day of the year' }, '3 3': { t: 'the last column has long ones as well' }, '4 3': { t: 'this one is in the middle of it', s: 'm' }, '5 1': { t: 'here something stands beside it' }, '5 3': { t: 'x' }, '6 3': n('1234567890123'), '7 1': { t: 'one that has an edge of its own after it' }, '7 2': { t: '', s: 'e' }, '9 1': { t: 'in a merged cell a text goes no further than it' } })[`${r} ${c}`] || null, styles: { m: { h: 'center' }, e: { e: 'r' } } },
        { name: 'Cut', layout: { rows: 3, cols: 1, width: 64, height: 20, cut: 'cols' }, cell: () => ({ t: 'what comes after it isn’t known' }) },
        { name: 'Filled', layout: { rows: 3, cols: 1, width: 64, height: 20 }, cell: (r) => ({ t: 'on a fill that ends long before it does '.repeat(r === 3 ? 6 : 1), s: r === 2 ? 'p' : 'd' }), styles: { d: { bg: '#1F3864', c: '#FFFFFF' }, p: { bg: '#FFF2CC' } } }],
      // …none that needs that: in a row that is hidden, in a merged cell; and one that is longer than there is of it
      'sides.xlsx': [{ name: 'Hidden', layout: { rows: 5, cols: 1, width: 64, height: 20, heights: [[3, 3, 0]] }, cell: (r) => ({ t: r === 3 ? 'nobody sees this one, however long it is, and it is very long indeed, as such a text may well be when nobody looks at it' : 'x' }) },
        { name: 'Merged', layout: { rows: 4, cols: 2, width: 64, height: 20, merges: [[1, 2, 2, 2]] }, cell: (r, c) => (r === 2 && c === 1 ? { t: 'in a merged cell a text goes no further than it, and this one is a good deal longer than two columns of the usual width' } : null) },
        { name: 'Endless', layout: { rows: 2, cols: 1, width: 64, height: 20 }, cell: () => ({ t: 'and so on, '.repeat(600) }) }],
      // a filter that leaves some rows here and there of four thousand
      'sparse.xlsx': [{ name: 'Sparse', layout: { rows: 4000, cols: 2, width: 90, height: 20, filter: true, heights: [[3, 1990, 0], [2201, 3990, 0]] }, cell: (r, c) => n(r * c) }],
      // …and one that is merged over the edge of what is frozen
      'edge.xlsx': [{ name: 'Edge', layout: { rows: 40, cols: 12, width: 60, height: 20, freeze: [2, 1], merges: [[1, 3, 4, 3], [2, 5, 5, 5]] }, cell: (r, c) => (r === 3 && c === 1 ? n('123456789012') : r === 5 && c === 2 ? n('1234567890123') : c === 12 ? n(r) : null) }],
      // merged cells: over the frozen heading and its column, groups in a frozen column, some that begin in what is hidden
      'merged.xlsx': [
        { name: 'Groups', layout: { rows: 300, cols: 8, width: 80, height: 20, freeze: [2, 1], merges: [[1, 1, 1, 2], [5, 1, 5, 3], [2, 1, 3, 1], ...many(20, (i) => [1, 3 + (i - 1) * 6, 1, 2 + i * 6]), ...many(60, (i) => [2, 1 + i * 2, 2, 2 + i * 2])] }, cell: (r, c) => ((c === 1 && r > 2 && (r - 3) % 6) || (c === 2 && r > 2 && !(r % 2)) ? null : { t: r <= 2 && c === 1 ? 'Region' : c === 1 ? `Group ${1 + (r - 3) / 6}` : c === 5 && r === 1 ? 'Sum' : `${'ABCDEFGH'[c - 1]}${r}`, ...(c === 1 ? { s: '1' } : {}) }), styles: { 1: { v: 'center' } } },
        { name: 'Hidden', layout: { rows: 100, cols: 12, width: 60, height: 20, widths: [[2, 2, 0]], heights: [[5, 5, 0], [20, 30, 0]], merges: [[2, 2, 5, 2], [7, 5, 7, 9], [10, 10, 11, 60]] }, cell: (r, c) => ({ '2 2': { t: 'over a hidden column' }, '5 7': { t: 'from a hidden row' }, '10 10': { t: 'with hidden rows in it' } })[`${r} ${c}`] || (c === 12 ? { t: String(r) } : null) },
        { name: 'Label', layout: { rows: 9000, cols: 3, width: 90, height: 20, merges: [[1, 380, 1, 640], [2, 1, 2, 9000]] }, cell: (r, c) => ({ '380 1': { t: 'a label', s: '1' }, '1 2': { t: 'all the way', s: '1' } })[`${r} ${c}`] || (c === 3 ? n(r) : null), styles: { 1: { bg: '#FFE699', v: 'top' } } }],
      // long texts beside empty cells
      'titles.xlsx': [{ name: 'Titles', layout: { rows: 60, cols: 30, width: 64, height: 20 }, cell: (r, c) => (r === 1 && c === 1 ? { t: 'A title that is far longer than its own column and goes on over the cells beside it' } : r === 3 && c === 1 ? { t: 'one line\nand another' } : c === 30 ? n(r) : null) },
        { name: 'Frozen', layout: { rows: 60, cols: 30, width: 64, height: 20, freeze: [1, 0] }, cell: (r, c) => (r === 1 && c === 1 ? { t: 'A title that is far longer than its own column and goes on over the cells beside it' } : c === 1 || c === 30 ? n(r) : null) }],
      // rows of many heights, one taller than the grid
      'tall.xlsx': [{ name: 'Tall', layout: { rows: 60, cols: 2, width: 90, height: 20, heights: [[11, 14, 300], [20, 20, 1500], [31, 31, 400]] }, cell: (r, c) => ({ t: `${r}/${c}` }) }],
      'sheets.xlsx': many(40, (i) => ({ name: i === 7 ? 'WWWWWWWWWW MMMMMMMMMM WWWWWWWWW' : `Region ${i}`, layout: { rows: 3, cols: 2, width: 64, height: 20 }, cell: (r, c) => ({ t: `${i} ${r} ${c}` }) })),
      // more rows than an element can be high
      'huge.xlsx': [{ name: 'Huge', layout: { rows: 800000, cols: 2, width: 90, height: 40 }, cell: (r, c) => n(r * c) }],
      'filtered.xlsx': [{ name: 'None', layout: { rows: 20, cols: 3, width: 64, height: 20, heights: [[1, 20, 0]] }, cell: (r, c) => n(r * c) }],
      // formulas: calculated here, as the file was saved, without a result
      'sums.xlsx': [{ name: 'Sums', layout: { rows: 400, cols: 4, width: 90, height: 20 }, cell: (r, c) => (c === 1 ? n(r) : c === 2 ? n(r * 2, { f: `A${r}*2`, e: 'c' }) : c === 3 ? n(r * 3, { f: `A${r}*3`, e: 'o', ...(r === 6 ? { c: '#FF0000' } : {}) }) : { t: `=A${r}*4`, f: `A${r}*4`, q: true }) }],
    };
    B['locked.xlsx'] = B['out.xlsx'] = B['book.xlsx'];
    for (const path of Object.keys(B)) F[path] ||= x();
    window.__route('GET', /\/runs\/1\/sheet\?(.*)$/, async (m, o) => {
      const q = new URLSearchParams(m[1]), path = q.get('path'), i = +(q.get('sheet') || window.__opens || 0), from = +(q.get('from') || 1), v = +(q.get('v') || F[path]?.version || 0);
      const what = `${path} ${i} ${q.get('cell') || from}`;
      ask.push(what); (window.__versions ||= []).push(v);
      const no = await wait(`${what} v${v}`, o);
      if (no) return no;
      if (path === 'locked.xlsx') return j({ error: 'protected by a password' }, 422);
      if (!F[path]) return j({ error: 'no such file' }, 404);
      if (v < (window.__kept[path] || 1)) return j({ error: `${path} v${v} is not kept (it is at v${F[path].version})` }, 410);
      if (q.get('cell')) return j({ t: path === 'ledger.xlsx' ? `v${v} the whole note of ${q.get('cell')} ${'word '.repeat(200)}` : LONG });
      const rows = path.endsWith('.csv') ? (F[path].was?.[v] ?? F[path].content).trim().split('\n').filter(Boolean).map((l) => l.split(',')) : null;
      const book = rows ? [{ name: path, layout: { rows: rows.length, cols: 2, width: 64, height: 20 }, cell: (r, c) => ({ t: rows[r - 1][c - 1] }) }] : typeof B[path] === 'function' ? B[path](v) : B[path], s = book[i];
      if (!s) return j({ error: 'there is no such sheet' }, 404);
      const late = window.__late && window.__late(what);
      return j({ version: v, sheets: book.map(({ name, hidden }) => ({ name, hidden })), sheet: i, from, ...(from === 1 ? { layout: { page, ...s.layout } } : {}), ...(late ? { late } : {}),
        cells: many(Math.max(0, Math.min(page, s.layout.rows + 1 - from)), (k) => many(s.layout.cols, (c) => s.cell(from + k - 1, c, v, late))), styles: s.styles || { 1: { b: true, z: 18 }, 2: { b: true, bg: '#1F3864', c: '#FFFFFF' } } });
    });
    window.__route('GET', /\/runs\/1\/pages\?(.*)$/, async (m, o) => {
      const p = new URLSearchParams(m[1]).get('path'), v = F[p].version, no = await wait(`pages${p === 'paper.pdf' ? '' : ` ${p}`} v${v}`, o);
      if (no) return no;
      // (scans: a contract of three pages, one a slip of paper; and one of a kind that isn't read)
      if (/tif$/.test(p)) { ask.push(`pages ${p} v${v}`); return p === 'odd.tif' ? j({ error: 'this kind of TIFF can\'t be shown' }, 415) : j({ version: v, pages: 3, sizes: [[595, 842], [595, 842], [120, 60]] }); }
      return j({ version: v, pages: window.__pages || 40, sizes: many(40, (k) => (k === 2 ? [792, 612] : window.__wide ? [792, 300] : [612, 792])) });
    });
    window.__route('GET', /\/runs\/1\/page\?(.*)$/, async (m, o) => { const q = new URLSearchParams(m[1]); ask.push(`page ${q.get('n')} ${q.get('w')}`); return await wait(`page ${q.get('n')} v${q.get('v')}`, o) || (+q.get('n') === 3 && q.get('path') === 'paper.pdf' ? j({ error: 'this page can’t be drawn' }, 422) : new Response(png, { headers: { 'Content-Type': 'image/png' } })); });
    window.__route('GET', /\/runs\/1\/drawn\?(.*)$/, async (m, o) => await wait('drawn', o) || (/old\.doc/.test(m[1]) ? j({ error: 'an older .doc document: save it as .docx to see it here' }, 422) : null) || j({ version: 1, kind: 'docx', html: `<!doctype html><html><body><p id="p">Dear Ada</p><script>window.top.__ran = 1</script><img src="https://x.test/beacon"><p style="height:3000px">v${F['letter.docx'].version}</p>${F['letter.docx'].version > 1 ? '<p>and a great deal more</p>'.repeat(15000) : ''}</body></html>` })); // (a long one takes a moment to be laid out)
    window.__downloads = [];
    window.xbin.download = (name) => { window.__downloads.push(name); };
    window.confirm = () => true;
    window.__alerts = []; window.alert = (t) => { window.__alerts.push(t); };
    // what a copy put on the clipboard: null when it wasn't answered
    document.addEventListener('copy', (e) => { window.__clip = e.defaultPrevented ? e.clipboardData.getData('text/plain') : null; });
  }, XLSX);
  if (before) await ctx.addInitScript(before);
  const page = await ctx.newPage(), errors = [], out = [];
  page.setDefaultTimeout(8000);
  page.on('pageerror', (e) => errors.push(e.message));
  page.on('request', (r) => { if (!r.url().startsWith(ORIGIN) && !/^(data|blob|about):/.test(r.url()) && !r.url().includes('/vendor/')) out.push(r.url()); });
  page.on('requestfailed', (r) => { if (/csp/i.test(r.failure()?.errorText || '')) out.splice(out.indexOf(r.url()), 1); else out.push(`${r.url()}: ${r.failure()?.errorText}`); }); // (told of, and stopped by the frame's policy before it left)
  await page.goto(`${ORIGIN}/#c=1`);
  await page.waitForSelector('#head-more', { timeout: 40000 }); // (several load at once, beside those of other scripts)
  return { ctx, page, errors, out };
}
export const row = (p) => `#conv .frow[data-path="${p}"]`;
export const files = async (page) => { if (await page.$eval('#conv', (e) => e.hidden)) await page.click('#top [data-key=files]'); if (await page.$('#fl-back')) await page.click('#fl-back'); await page.waitForSelector('#conv .frow'); };
export const go = async (page, p) => { await files(page); await page.click(`${row(p)} [data-fe]`); };
export const sheet = async (page, p, i = 0) => { await go(page, p); await page.waitForSelector('#conv .shgrid:not(.shghost)'); if (i) { await page.click(`#conv .shtab[data-sheet="${i}"]`); await page.waitForFunction((i) => document.querySelector(`#conv .shtab[data-sheet="${i}"]`).ariaSelected === 'true' && document.querySelector('#conv .shgrid:not(.shghost) .shc'), i); } };
export const cell = (page, r, c, at = '') => page.$eval(`${at} .shc[data-r="${r}"][data-c="${c}"]`, (e) => e.textContent.trim()).catch(() => null);
export const bar = (page, at = '#conv') => page.$eval(`${at} .shbar`, (e) => [...e.children].filter((x) => !x.matches('.shnote:empty')).map((x) => x.textContent.trim()).join('|'));
export const note = (page, at = '#conv') => page.$eval(`${at} .shnote`, (e) => e.textContent.trim()).catch(() => '');
export const noted = (page, re) => page.waitForFunction((re) => new RegExp(re).test(document.querySelector('.shnote')?.textContent || ''), re.source);
export const asked = (page) => page.evaluate(() => window.__asked.splice(0));
export const left = (page) => page.evaluate(() => window.__left.splice(0));
export const settle = (page) => page.evaluate(() => new Promise((ok) => { let n = 0; const f = () => (++n > 3 && !document.querySelector('.shrow.shwait') ? ok() : n < 200 ? requestAnimationFrame(f) : ok()); f(); }));
export const to = async (page, y, x = null) => { await page.$eval('.shgrid', (g, [x, y]) => { if (x != null) g.scrollLeft = x; if (y != null) g.scrollTop = y; }, [x, y]); await settle(page); };
// what lies at a point of a cell's box, from its top left corner: whose it is
export const at = (page, r, c, dx, dy) => page.evaluate(([r, c, dx, dy]) => { const b = document.querySelector(`.shc[data-r="${r}"][data-c="${c}"]:not([aria-hidden])`).getBoundingClientRect(), e = document.elementFromPoint(b.left + dx, b.top + dy)?.closest('.shc, .shn, .shl'); return e ? e.dataset.r ? `${e.dataset.r},${e.dataset.c}` : e.dataset.n || e.dataset.l : ''; }, [r, c, dx, dy]);
// how much what is drawn in a box of the window stands out from its first pixel (0 to 255)
export const ink = async (page, box) => { const b = (await page.screenshot({ clip: { x: box[0], y: box[1], width: box[2], height: box[3] } })).toString('base64'); return page.evaluate(async (b) => { const i = await createImageBitmap(await (await fetch(`data:image/png;base64,${b}`)).blob()), c = new OffscreenCanvas(i.width, i.height).getContext('2d'); c.drawImage(i, 0, 0); const d = c.getImageData(0, 0, i.width, i.height).data; let most = 0; for (let k = 0; k < d.length; k += 4) most = Math.max(most, Math.abs(d[k] + d[k + 1] + d[k + 2] - d[0] - d[1] - d[2]) / 3); return Math.round(most); }, b); };
export const again = async (page) => { await page.click('#conv .cvtab[data-conv=memory]'); await page.click('#conv .cvtab[data-conv=files]'); }; // (the list of files is read again, as it is when the agent did something)
export const write = async (page, p, v) => { await page.evaluate(([p, v]) => { window.__files[p].version = v; }, [p, v]); await again(page); };
export const copied = async (page) => { await page.evaluate(() => { window.__clip = undefined; }); await page.keyboard.press('Control+c'); return page.evaluate(() => window.__clip); };

// Each part has a page of its own, and they run beside each other.
const parts = [];
export const part = (name, fn) => parts.push([name, fn]);

/** run(): the parts that were named (none: all), some at a time; the script ends with it. */
export async function run() {
  const wanted = process.argv.slice(2), todo = parts.filter(([name]) => !wanted.length || wanted.includes(name));
  await Promise.all(Array.from({ length: 6 }, async () => {
    while (todo.length) { const [name, fn] = todo.shift(); await fn().catch((e) => ok(`${name} got to its end`, false, e.stack.split('\n').slice(0, 9).join('\n'))); }
  }));
  await browser.close();
  done('file view');
}
