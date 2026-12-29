// file-views.mjs — a session file looked at as what it is (D442,
// file-view.js): in the panel This conversation and, large, in the pane
// beside the chat. A workbook as its sheets (sheet-view.js): only the rows
// near are asked for, the arrows, a range and its copy, a cell's whole text,
// the other sheets, the place kept when the file changes; a table in a text
// file beside its text; a PDF's pages as they come near (pages-view.js); a
// Word document in a frame that runs nothing; a drawing, a sound; what can't
// be shown, said. And the line of a workbook the agent wrote.
//
// Then each thing that was found wrong with the grid once: numbers that have no
// room, frozen parts, merged cells, long texts, copying what isn't here yet,
// answers that don't come, very long sheets, the keyboard.
//
//   node test/file-views.mjs [part …]     (needs playwright + a chromium build)
import { ORIGIN, STUB, serveTile, launch, checker } from './backend.mjs';

const { ok, done } = checker();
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
async function open(viewport = { width: 1300, height: 800 }, before = null, more = {}) {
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
      'notes.md': { bytes: 9, version: 1, mime: 'text/markdown', content: '# Title' }, 'old.doc': { bytes: 5, version: 1, mime: 'application/msword', binary: true },
    };
    const j = window.__json, ask = window.__asked = [];
    window.__slow = () => 0; window.__fail = () => null; // of a question (its path and what it asks): ms until it is answered; {status, error} or 'net' instead of an answer
    window.__kept = {};                                  // path → the earliest version still kept
    const png = Uint8Array.from(atob('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='), (c) => c.charCodeAt(0));
    const wait = async (q) => { const ms = window.__slow(q); if (ms) await new Promise((r) => setTimeout(r, ms)); const f = window.__fail(q); if (f === 'net') throw new TypeError('Failed to fetch'); return f ? j({ error: f.error || 'the backend is not there' }, f.status || 502) : null; };
    window.__route('GET', /\/runs\/1\/files$/, () => j(Object.entries(F).map(([path, { content, ...f }]) => ({ path, ...f }))));
    window.__route('GET', /\/runs\/1\/view\?limit=1$/, () => j({ run: { id: 1 }, messages: [], steps: [], links: [], memory: {}, files: Object.keys(F).map((path) => ({ path })) }));
    window.__route('GET', /\/runs\/1\/file\?path=([^&]*)/, (m) => { const p = decodeURIComponent(m[1]); return F[p] ? j({ path: p, ...F[p] }) : j({ error: 'no such file' }, 404); });
    window.__route('PUT', /\/runs\/1\/file$/, (m, o) => { const b = JSON.parse(o.body), f = F[b.path] ||= { version: 0, bytes: 0, mime: '' }; f.content = b.content; f.version++; return j({ path: b.path, version: f.version, bytes: b.content.length }); });
    window.__route('GET', /\/runs\/1\/raw\?(.*)$/, (m) => { const q = new URLSearchParams(m[1]); ask.push(`raw ${q.get('path')} v${q.get('v') || ''}`); return new Response('x'); });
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
      // numbers of every length, some less than nothing, in more columns than are in sight
      'wide.xlsx': [{ name: 'Wide', layout: { rows: 40, cols: 30, width: 90, height: 20, freeze: [1, 0] }, cell: (r, c) => (c === 1 ? { t: `row ${r}` } : n(`${r % 3 ? '' : '-'}${(r * 7919 * c) % 10 ** (1 + r % 9)}`)) }],
      // …with lines of its own around some
      'lines.xlsx': [{ name: 'Lines', layout: { rows: 6, cols: 4, width: 90, height: 20 }, cell: (r, c) => n(r * c, r === 3 && c > 1 ? { s: String(c) } : {}), styles: { 2: { e: 'tB' }, 3: { e: 'TRBL' }, 4: { e: 'b' } } }],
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
    window.__route('GET', /\/runs\/1\/sheet\?(.*)$/, async (m) => {
      const q = new URLSearchParams(m[1]), path = q.get('path'), i = +(q.get('sheet') || window.__opens || 0), from = +(q.get('from') || 1), v = +(q.get('v') || F[path]?.version || 0);
      const what = `${path} ${i} ${q.get('cell') || from}`;
      ask.push(what); (window.__versions ||= []).push(v);
      const no = await wait(`${what} v${v}`);
      if (no) return no;
      if (path === 'locked.xlsx') return j({ error: 'protected by a password' }, 422);
      if (!F[path]) return j({ error: 'no such file' }, 404);
      if (v < (window.__kept[path] || 1)) return j({ error: `${path} v${v} is not kept (it is at v${F[path].version})` }, 410);
      if (q.get('cell')) return j({ t: path === 'ledger.xlsx' ? `v${v} the whole note of ${q.get('cell')} ${'word '.repeat(200)}` : LONG });
      const rows = path.endsWith('.csv') ? F[path].content.trim().split('\n').map((l) => l.split(',')) : null;
      const book = rows ? [{ name: path, layout: { rows: rows.length, cols: 2, width: 64, height: 20 }, cell: (r, c) => ({ t: rows[r - 1][c - 1] }) }] : typeof B[path] === 'function' ? B[path](v) : B[path], s = book[i];
      if (!s) return j({ error: 'there is no such sheet' }, 404);
      const late = window.__late && window.__late(what);
      return j({ version: v, sheets: book.map(({ name, hidden }) => ({ name, hidden })), sheet: i, from, ...(from === 1 ? { layout: { page, ...s.layout } } : {}), ...(late ? { late } : {}),
        cells: many(Math.max(0, Math.min(page, s.layout.rows + 1 - from)), (k) => many(s.layout.cols, (c) => s.cell(from + k - 1, c, v, late))), styles: s.styles || { 1: { b: true, z: 18 }, 2: { b: true, bg: '#1F3864', c: '#FFFFFF' } } });
    });
    window.__route('GET', /\/runs\/1\/pages\?(.*)$/, async (m) => { const v = F['paper.pdf'].version; return await wait(`pages v${v}`) || j({ version: v, pages: 40, sizes: many(40, (k) => (k === 2 ? [792, 612] : window.__wide ? [792, 300] : [612, 792])) }); });
    window.__route('GET', /\/runs\/1\/page\?(.*)$/, async (m) => { const q = new URLSearchParams(m[1]); ask.push(`page ${q.get('n')} ${q.get('w')}`); return await wait(`page ${q.get('n')} v${q.get('v')}`) || (+q.get('n') === 3 ? j({ error: 'this page can’t be drawn' }, 422) : new Response(png, { headers: { 'Content-Type': 'image/png' } })); });
    window.__route('GET', /\/runs\/1\/drawn\?(.*)$/, () => j({ version: 1, kind: 'docx', html: '<!doctype html><html><body><p id="p">Dear Ada</p><script>window.top.__ran = 1</script><img src="https://x.test/beacon"></body></html>' }));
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
  await page.waitForSelector('#head-more');
  return { ctx, page, errors, out };
}
const row = (p) => `#conv .frow[data-path="${p}"]`;
const files = async (page) => { if (await page.$eval('#conv', (e) => e.hidden)) await page.click('#top [data-key=files]'); if (await page.$('#fl-back')) await page.click('#fl-back'); await page.waitForSelector('#conv .frow'); };
const go = async (page, p) => { await files(page); await page.click(`${row(p)} [data-fe]`); };
const sheet = async (page, p, i = 0) => { await go(page, p); await page.waitForSelector('#conv .shgrid:not(.shghost)'); if (i) { await page.click(`#conv .shtab[data-sheet="${i}"]`); await page.waitForFunction((i) => document.querySelector(`#conv .shtab[data-sheet="${i}"]`).ariaSelected === 'true' && document.querySelector('#conv .shgrid:not(.shghost) .shc'), i); } };
const cell = (page, r, c, at = '') => page.$eval(`${at} .shc[data-r="${r}"][data-c="${c}"]`, (e) => e.textContent.trim()).catch(() => null);
const bar = (page, at = '#conv') => page.$eval(`${at} .shbar`, (e) => [...e.children].filter((x) => !x.matches('.shnote:empty')).map((x) => x.textContent.trim()).join('|'));
const note = (page, at = '#conv') => page.$eval(`${at} .shnote`, (e) => e.textContent.trim()).catch(() => '');
const noted = (page, re) => page.waitForFunction((re) => new RegExp(re).test(document.querySelector('.shnote')?.textContent || ''), re.source);
const asked = (page) => page.evaluate(() => window.__asked.splice(0));
const settle = (page) => page.evaluate(() => new Promise((ok) => { let n = 0; const f = () => (++n > 3 && !document.querySelector('.shrow.shwait') ? ok() : n < 200 ? requestAnimationFrame(f) : ok()); f(); }));
const to = async (page, y, x = null) => { await page.$eval('.shgrid', (g, [x, y]) => { if (x != null) g.scrollLeft = x; if (y != null) g.scrollTop = y; }, [x, y]); await settle(page); };
// what lies at a point of a cell's box, from its top left corner: whose it is
const at = (page, r, c, dx, dy) => page.evaluate(([r, c, dx, dy]) => { const b = document.querySelector(`.shc[data-r="${r}"][data-c="${c}"]:not([aria-hidden])`).getBoundingClientRect(), e = document.elementFromPoint(b.left + dx, b.top + dy)?.closest('.shc, .shn, .shl'); return e ? e.dataset.r ? `${e.dataset.r},${e.dataset.c}` : e.dataset.n || e.dataset.l : ''; }, [r, c, dx, dy]);
const again = async (page) => { await page.click('#conv .cvtab[data-conv=memory]'); await page.click('#conv .cvtab[data-conv=files]'); }; // (the list of files is read again, as it is when the agent did something)
const write = async (page, p, v) => { await page.evaluate(([p, v]) => { window.__files[p].version = v; }, [p, v]); await again(page); };
const copied = async (page) => { await page.evaluate(() => { window.__clip = undefined; }); await page.keyboard.press('Control+c'); return page.evaluate(() => window.__clip); };

// Each part has a page of its own, and they run beside each other.
const parts = [];
const part = (name, fn) => parts.push([name, fn]);

part('panel', async () => { // --- a workbook in the panel
  const { ctx, page, errors } = await open();
  await files(page);
  const icon = (p) => page.$eval(`${row(p)} .fopen bx-icon`, (e) => e.getAttribute('name'));
  ok('its icon says what a file is', (await Promise.all(['book.xlsx', 'table.csv', 'paper.pdf', 'mark.svg', 'old.doc'].map(icon))).join() === 'grid,grid,doc,photo,file', await icon('book.xlsx'));
  await go(page, 'book.xlsx');
  await page.waitForSelector('#conv .shc[data-r="5"]');
  ok('a workbook opens as its first sheet: letters, numbers, cells', (await cell(page, 5, 1)) === '5' && (await cell(page, 2, 4)) === 'text' && (await page.$$eval('#conv .shl', (e) => e.map((x) => x.textContent).join(''))) === 'ABCD');
  ok('…its other sheets are tabs, a hidden one says so', (await page.$$eval('#conv .shtab', (e) => e.map((x) => `${x.textContent.trim()}${x.querySelector('bx-icon') ? '*' : ''}`).join())) === 'Data,Notes,Old*');
  ok('…a merged cell is one, as wide as what it covers', await page.$eval('#conv .shc[data-r="1"][data-c="1"]', (e) => e.offsetWidth === [...document.querySelectorAll('#conv .shl')].reduce((n, x) => n + x.offsetWidth, 0)) && (await page.$$('#conv .shc[data-r="1"]')).length === 1);
  ok('…a hidden row isn\'t there', !(await page.$('#conv .shc[data-r="10"]')) && !!(await page.$('#conv .shc[data-r="11"]')));
  const drawn = (await page.$$('#conv .shrow')).length, first = (await asked(page)).join();
  ok('…only the rows near are drawn and asked for', drawn > 20 && drawn < 60 && first === 'book.xlsx 0 1', `${drawn} rows; ${first}`);
  // where you are
  await page.click('#conv .shc[data-r="5"][data-c="2"]');
  ok('a cell\'s formula, and what it comes to, over the grid', (await bar(page)) === 'B5|=A5*2|10', await bar(page));
  await page.keyboard.press('ArrowRight');
  ok('→ the next one: a date says its time too', (await bar(page)) === 'C5|2026-01-02 10:00:00', await bar(page));
  await page.click('#conv .shc[data-r="3"][data-c="4"]');
  await page.waitForFunction(() => document.querySelector('#conv .shval').textContent.length > 1400);
  ok('a long text is asked for whole when you are on it', (await asked(page)).join() === 'book.xlsx 0 D3');
  const top = () => page.$eval('#conv .shgrid', (e) => Math.round(e.getBoundingClientRect().top)), was = await top();
  await page.click('#conv .shmore');
  ok('…its line opens over the grid, which stays where it is', (await top()) === was && await page.$eval('#conv .shval', (e) => e.offsetHeight > 100));
  await page.click('#conv .shmore');
  await page.click('#conv .shc[data-r="3"][data-c="4"]');
  await page.keyboard.press('Home'); // (the grid was scrolled to it)
  await page.click('#conv .shc[data-r="9"][data-c="1"]');
  await page.keyboard.press('ArrowDown');
  ok('↓ goes past a hidden row', (await bar(page)).startsWith('A11|'), await bar(page));
  await page.keyboard.down('Shift'); await page.keyboard.press('ArrowDown'); await page.keyboard.press('ArrowRight'); await page.keyboard.up('Shift');
  ok('Shift makes a range', (await bar(page)).startsWith('A11:B12|') && (await page.$$('#conv .shc.shin')).length === 4, await bar(page));
  const copy = () => page.evaluate(() => { const d = new DataTransfer(), e = new ClipboardEvent('copy', { clipboardData: d, bubbles: true, cancelable: true }); document.querySelector('#conv .shgrid').dispatchEvent(e); return d.getData('text/plain'); });
  ok('…copied as a spreadsheet takes it', (await copy()) === '11\t22\n12\t24', JSON.stringify(await copy()));
  await page.keyboard.press('Control+End');
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="1000"][data-c="4"]')?.textContent.trim() === 'row 1000');
  const at = await asked(page);
  ok('the end: its rows are asked for, not all between', at.includes('book.xlsx 0 801') && at.length <= 2, at.join());
  ok('…the frozen rows and the letters stay in sight', await page.evaluate(() => { const g = document.querySelector('#conv .shgrid').getBoundingClientRect(), h = document.querySelector('#conv .shc[data-r="2"]').getBoundingClientRect(); return h.top >= g.top && h.top < g.top + 100; }));
  // the file changes meanwhile: read again, where you were
  await page.evaluate(() => { window.__files['book.xlsx'].version = 2; });
  await page.click('#conv .cvtab[data-conv=memory]');
  await page.click('#conv .cvtab[data-conv=files]');
  await page.waitForFunction(() => /v2/.test(document.querySelector('#conv .shc[data-r="1"]')?.textContent || ''));
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="1000"][data-c="4"]')?.textContent.trim() === 'row 1000');
  ok('a new version is read where you were', (await bar(page)).startsWith('D1000|'), await bar(page));
  // another sheet
  await page.click('#conv .shtab[data-sheet="1"]');
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="1"]')?.textContent.trim() === 'a note');
  ok('another sheet; what is on it and isn\'t drawn is counted', (await page.$eval('#conv .shleft', (e) => e.textContent.trim())) === '2');
  await page.keyboard.press('ArrowLeft');
  await page.waitForFunction(() => document.querySelector('#conv .shtab[aria-selected=true]')?.textContent.trim() === 'Data');
  ok('← goes to the sheet before, and it is where it was', (await bar(page)).startsWith('D1000|') && await page.$eval('#conv .shgrid', (g) => g.scrollTop > 10000));
  // large
  await asked(page);
  await page.click('#fl-large');
  await page.waitForSelector('#preview .shc[data-r="1000"]');
  ok('large is the view that was here: the same place and cell, and nothing is asked again', (await bar(page, '#preview')).startsWith('D1000|') && await page.$eval('#preview .shgrid', (g) => g.scrollTop > 10000) && (await asked(page)).length === 0);
  ok('large: beside the chat, whose messages make room; the panel is its list again', await page.$eval('#main', (e) => e.classList.contains('prev-max')) && (await page.$$('#conv .frow')).length > 5
    && (await page.textContent('#prev-path')) === 'book.xlsx' && await page.$eval('#prevframe', (e) => e.hidden) && await page.$eval('#prev-zoom', (e) => e.hidden));
  await page.click('#prev-dl');
  await page.waitForFunction(() => window.__downloads.join() === 'book.xlsx');
  await page.click('#prev-close');
  ok('…closed: the chat has its room back', await page.$eval('#preview', (e) => e.hidden) && !(await page.$eval('#main', (e) => e.classList.contains('prev-max'))) && !(await page.$('#preview .shv')));
  await page.click(`${row('book.xlsx')} [data-fm]`);
  await page.click('.rowmenu [data-action=large]');
  await page.waitForSelector('#preview .shc');
  ok('…also from a file\'s ⋯', true);
  await page.evaluate(() => { delete window.__files['book.xlsx']; });
  await page.click(`${row('book.xlsx')} [data-fm]`);
  await page.click('.rowmenu [data-action=delete]');
  await page.waitForFunction(() => document.getElementById('preview').hidden);
  ok('…deleted: it closes', true);
  await go(page, 'locked.xlsx');
  await page.waitForSelector('#conv .shsay');
  ok('one that can\'t be shown says why; it can still be downloaded', (await page.textContent('#conv .shsay')).trim() === 'Protected by a password' && !!(await page.$('#fl-dl')));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('line', async () => { // --- the line of a workbook the agent wrote
  const { ctx, page, errors } = await open();
  await asked(page);
  await page.click('.step.doc .steplnk >> nth=0');
  await page.waitForSelector('#preview .shc[data-r="5"]');
  ok('a workbook the agent wrote opens as its sheets, at the version of the line', (await page.textContent('#prev-path')) === 'out.xlsx' && (await page.textContent('#prev-ver')) === 'v2' && !(await page.$eval('#main', (e) => e.classList.contains('prev-max'))));
  await page.click('#prev-close');
  await page.evaluate(() => { delete window.__files['out.xlsx']; window.__files['out.xlsx.html'] = { bytes: 9, version: 1, content: '<p>as it was drawn then</p>' }; });
  await page.click('.step.doc .steplnk >> nth=0');
  await page.waitForFunction(() => document.getElementById('prev-path').textContent === 'out.xlsx.html');
  ok('…one that isn\'t kept any more: the snapshot of it', !(await page.$eval('#prevframe', (e) => e.hidden)) && !(await page.$('#preview .shv')));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('texts', async () => { // --- texts that have a view too
  const { ctx, page, errors } = await open();
  await go(page, 'table.csv');
  await page.waitForSelector('#conv .shc[data-r="2"]');
  ok('a table in a text file opens as a table, with the way to its text', (await cell(page, 2, 2)) === '2' && (await page.textContent('#fl-view')).trim() === 'Edit' && !(await page.$('#fl-save')));
  await page.click('#fl-view');
  await page.fill('#fl-body', 'a,b\n1,3\n');
  await page.click('#fl-view');
  await page.waitForSelector('#conv .shc[data-r="2"][data-c="2"]');
  ok('…what is typed in it isn\'t what is shown until it is saved, and that is said', (await cell(page, 2, 2)) === '2' && (await page.textContent('#fl-draft')) === 'Not saved' && !(await page.isDisabled('#fl-save')));
  await page.click('#fl-save');
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="2"][data-c="2"]')?.textContent.trim() === '3');
  ok('…saved beside the table: the table as it is now', !(await page.$('#fl-draft')) && !(await page.$('#fl-save')));
  await page.click('#fl-view');
  await page.fill('#fl-body', 'a,b\n1,4\n');
  await page.click('#fl-save');
  await page.waitForFunction(() => window.__files['table.csv'].version === 3);
  await page.click('#fl-view');
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="2"][data-c="2"]')?.textContent.trim() === '4');
  ok('…edited and saved, and back', !(await page.$('#fl-body')));
  await go(page, 'notes.md');
  await page.waitForSelector('#fl-body');
  ok('Markdown opens to be written', (await page.inputValue('#fl-body')) === '# Title');
  await page.fill('#fl-body', '# Another');
  await page.click('#fl-view');
  await page.waitForSelector('#conv .fvmd');
  ok('…and is read as it stands, saved or not', (await page.textContent('#conv .fvmd')).includes('Another'));
  await page.click('#fl-view');
  ok('…what was typed is still there', (await page.inputValue('#fl-body')) === '# Another');
  await go(page, 'mark.svg');
  await page.waitForFunction(() => document.querySelector('#conv .fvpic img')?.naturalWidth === 40);
  ok('a drawing is a picture: nothing in it runs', !(await page.evaluate(() => window.__ran)));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('documents', async () => { // --- a PDF, a Word document, what has no view
  const { ctx, page, errors, out } = await open();
  await go(page, 'paper.pdf');
  await page.waitForFunction(() => document.querySelector('#conv .pg[data-page="1"] img')?.complete);
  await page.waitForFunction(() => /drawn/.test(document.querySelector('#conv .pg[data-page="3"]')?.textContent || '') || document.querySelector('#conv .pgs').clientHeight < 500);
  const first = await asked(page), ns = first.map((x) => +x.split(' ')[1]);
  ok('a PDF is its pages, those near drawn', (await page.$$('#conv .pg')).length === 40 && ns.includes(1) && Math.max(...ns) < 8 && first.every((x) => x.endsWith(' 512')), first.join());
  ok('…each of its own shape, before it is drawn', await page.evaluate(() => { const s = (n) => { const e = document.querySelector(`#conv .pg[data-page="${n}"]`); return e.offsetWidth / e.offsetHeight; }; return Math.abs(s(1) - 612 / 792) < 0.02 && Math.abs(s(2) - 792 / 612) < 0.02; }));
  await page.$eval('#conv .pg[data-page="30"]', (e) => e.scrollIntoView());
  await page.waitForFunction(() => document.querySelector('#conv .pg[data-page="30"] img')?.complete);
  ok('…another when it comes near; where you are is said', (await page.textContent('#conv .pgn')).trim() === '30 / 40' && !(await asked(page)).some((x) => { const n = +x.split(' ')[1]; return n > 8 && n < 24; }));
  await go(page, 'letter.docx');
  await page.waitForSelector('#conv .fvw iframe');
  const fr = await page.$eval('#conv .fvw iframe', (e) => ({ box: e.getAttribute('sandbox'), src: e.srcdoc.slice(0, 120) }));
  ok('a Word document is a page in a frame that may do nothing', fr.box === '' && fr.src.startsWith('<!doctype html><meta http-equiv="Content-Security-Policy" content="default-src \'none\''), JSON.stringify(fr));
  ok('…it is read', (await page.frameLocator('#conv .fvw iframe').locator('#p').textContent()) === 'Dear Ada');
  await page.waitForTimeout(100);
  ok('…nothing in it ran, nothing was fetched', !(await page.evaluate(() => window.__ran)) && out.length === 0, out.join());
  await go(page, 'paper.pdf');
  await page.waitForFunction(() => document.querySelector('#conv .pg[data-page="1"] img')?.complete);
  await page.click('#fl-large');
  await page.waitForFunction(() => document.querySelector('#preview .pg[data-page="1"]')?.offsetWidth > 500);
  ok('a PDF shown large before it was scrolled is at its very beginning', (await page.$eval('#preview .pgs', (e) => e.scrollTop)) === 0, String(await page.$eval('#preview .pgs', (e) => e.scrollTop)));
  await page.click('#prev-close');
  await go(page, 'old.doc');
  await page.waitForFunction(() => /application\/msword/.test(document.querySelector('#conv .cvpad')?.textContent || ''));
  ok('a file nothing shows says its type and size', !(await page.$('#fl-large')));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('phone', async () => { // --- a phone's width
  const { ctx, page, errors } = await open({ width: 390, height: 740 }, null, { hasTouch: true });
  await page.click('#head-more');
  await page.click('.rowmenu [data-action=files]');
  await page.waitForSelector(row('book.xlsx'));
  await page.click(`${row('book.xlsx')} [data-fe]`);
  await page.waitForSelector('#conv .shc[data-r="5"]');
  ok('on a phone the panel is the page: no larger view is offered, and nothing is wider than it', !(await page.isVisible('#fl-large')) && await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  await sheet(page, 'sheets.xlsx');
  await page.waitForSelector('#conv .shlist');
  await page.tap('#conv .shlist');
  await page.waitForSelector('.rowmenu [data-action=sheet-3]');
  const tip = () => page.evaluate(() => { const t = document.getElementById('bx-tip'); return t && t.checkVisibility() ? t.textContent : ''; });
  ok('a tap on the list of sheets: no tip lies over it', (await tip()) === '', await tip());
  await page.tap('.rowmenu [data-action=sheet-3]');
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="1"][data-c="1"]')?.textContent === '4 1 1');
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});
// --- what was found wrong once ---------------------------------------------------------------------

part('numbers', async () => {
  const { ctx, page, errors } = await open();
  await sheet(page, 'numbers.xlsx');
  // (every number in sight is whole, or it is none at all: nothing of one lies outside its cell)
  const cutOnes = await page.$$eval('#conv .shc', (es) => es.filter((e) => /\d/.test(e.textContent) && !/[a-z]/i.test(e.textContent)).filter((e) => { const s = e.querySelector('span').getBoundingClientRect(), b = e.getBoundingClientRect(), t = getComputedStyle(e.querySelector('span')); return (s.width < e.querySelector('span').scrollWidth - 1 && t.textOverflow === 'ellipsis') || (!e.classList.contains('shov') && (s.left < b.left - 0.5 || s.right > b.right + 0.5)); }).map((e) => `${e.dataset.r},${e.dataset.c} ${e.textContent}`));
  const c = async (r, k) => (await cell(page, r, k)) || '';
  ok('a number without room is ####, as in a spreadsheet, never the beginning of one', /^#+$/.test(await c(1, 1)) && /^#+$/.test(await c(3, 1)) && /^#+$/.test(await c(4, 3)) && cutOnes.length === 0, `${await c(1, 1)} ${await c(3, 1)} ${await c(4, 3)} | ${cutOnes.join('; ')}`);
  ok('…one that has room is itself; in larger letters it may have none', (await c(2, 1)) === '12.5' && (await c(5, 1)) === '0.5' && /^#+$/.test(await c(5, 3)), `${await c(2, 1)} ${await c(5, 3)}`);
  ok('…a text of digits too, but where it can go on over an empty cell', /^#+$/.test(await c(1, 3)) && (await c(2, 3)) === '1250000.5' && /…|shfig/.test(`${await c(1, 5)}…`), `${await c(1, 3)} ${await c(2, 3)}`);
  ok('…and one that wraps isn\'t broken in two', /^#+$/.test(await c(4, 1)) && /^#+$/.test(await c(3, 3)), `${await c(4, 1)} ${await c(3, 3)}`);
  ok('…over merged cells: the room is all of theirs', (await c(9, 1)) === '123456789012' && /^#+$/.test(await c(10, 1)), `${await c(9, 1)} ${await c(10, 1)}`);
  await sheet(page, 'edge.xlsx');
  const whole = await c(3, 1);
  await to(page, 0, 30);
  const parts = await page.$$eval('#conv .shrow:not(.shtop .shrow) .shc[data-c="1"], #conv .shc[data-c="2"]', (es) => es.map((e) => e.textContent).filter(Boolean));
  ok('…not one half of it in the frozen part and the other in the rest', whole === '123456789012' && (await c(3, 1)) === '123456789012' && parts.length === 2 && /^#+$/.test(parts[1]), `${whole}; ${parts.join(' | ')}`);
  await sheet(page, 'numbers.xlsx');
  await page.click('#conv .shc[data-r="1"][data-c="1"]');
  const low = await page.evaluate(() => { const b = document.querySelector('#conv .shc[data-r="10"][data-c="1"]').getBoundingClientRect(); return document.elementFromPoint(b.left + 20, b.bottom - 8).closest('[data-tip]')?.dataset.tip; });
  ok('…merged over several rows it has its tip in all of them', low === '1250000.5', String(low));
  ok('…the line over the grid says the number, a tip and a screen reader as well', (await bar(page)) === 'A1|1250000.5' && await page.$eval('#conv .shc[data-r="1"][data-c="1"]', (e) => e.dataset.tip === '1250000.5' && e.ariaLabel === '1250000.5'), await bar(page));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('edges', async () => {
  const { ctx, page, errors } = await open();
  await sheet(page, 'wide.xlsx');
  // of each number in sight: how much of it is out of sight at either edge, and does it fade there?
  const look = () => page.evaluate(() => {
    const g = document.querySelector('#conv .shgrid'), box = g.getBoundingClientRect(), a = document.querySelector('#conv .shfix').getBoundingClientRect().right, z = box.left + g.clientWidth, out = [];
    for (const s of g.querySelectorAll('.shall > .shrow > .shc > span')) {
      const r = document.createRange(); r.selectNodeContents(s); const b = r.getBoundingClientRect();
      if (b.right < a + 3 || b.left > z - 3) continue;
      out.push({ t: s.textContent, left: a - b.left, right: b.right - z, fades: getComputedStyle(s).maskImage });
    }
    return out;
  });
  const wrong = []; let left = 0, right = 0, whole = 0;
  for (const x of [0, 37, 74, 95, 140, 1e5]) {
    await to(page, null, x);
    for (const n of await look()) {
      const cut = Math.max(n.left, n.right) > 2, none = Math.max(n.left, n.right) < 0.5;
      if (n.left > 2) left++; else if (n.right > 2) right++; else whole++;
      if ((cut && n.fades === 'none') || (none && n.fades !== 'none')) wrong.push(`${x}: ${n.t} ${n.left.toFixed(1)} ${n.right.toFixed(1)} ${n.fades}`);
    }
  }
  ok('a number that is cut at an edge of what is in sight fades there, one that is whole doesn\'t', wrong.length === 0 && left > 20 && right > 20 && whole > 300, `${wrong.slice(0, 3).join('; ')} | ${left} ${right} ${whole}`);
  // the keys go by whole columns, as in a spreadsheet
  await page.focus('#conv .shgrid'); await page.keyboard.press('Control+Home');
  const gaps = [];
  for (let i = 0; i < 14; i++) { await page.keyboard.press('ArrowRight'); gaps.push(await page.evaluate(() => { const a = document.querySelector('#conv .shfix').getBoundingClientRect().right; const first = [...document.querySelectorAll('#conv .shtop > .shrow > .shl')].map((e) => e.getBoundingClientRect()).filter((b) => b.right > a + 1).sort((p, q) => p.left - q.left)[0]; return Math.round(first.left - a); })); }
  ok('going right with the keys the first column in sight is a whole one, and the one gone to is in sight', gaps.every((g) => g === 0) && (await bar(page)).startsWith('O1|') && await page.evaluate(() => { const g = document.querySelector('#conv .shgrid'), b = g.querySelector('.shc.shat').getBoundingClientRect(); return b.right <= g.getBoundingClientRect().left + g.clientWidth + 1; }), gaps.join());
  // lines of the workbook's own take no room from what is in the cell
  await page.addStyleTag({ content: ':root { --bx-font-meta: 450 14px/16px sans-serif; }' }); // (the theme's own: web/theme.css)
  await sheet(page, 'lines.xlsx');
  const feet = await page.evaluate(() => { const foot = (e) => { const r = document.createRange(); r.selectNodeContents(e); return r.getBoundingClientRect().bottom; }; const r = [...document.querySelectorAll('#conv .shc[data-r="3"] > span')]; return [...r, document.querySelector('#conv .shn[data-n="3"]')].map(foot); });
  ok('a row\'s numbers stand on one line, its own number too, whatever lines are around them', feet.length === 5 && Math.max(...feet) - Math.min(...feet) < 0.6, feet.join());
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('results', async () => {
  const { ctx, page, errors } = await open({ width: 1300, height: 800 }, () => { window.__late = (q) => /sums/.test(q) && window.__lates > 0 && !!window.__lates--; window.__lates = 0; });
  await sheet(page, 'sums.xlsx');
  const how = async (c) => { await page.click(`#conv .shc[data-r="4"][data-c="${c}"]`); return page.$eval('#conv .shbar', (e) => [e.querySelector('.shval').textContent, e.querySelector('.shex')?.textContent || '', e.querySelector('.shex')?.dataset.tip || ''].join('|')); };
  ok('a result that was calculated here says so in a tip', (await how(2)) === '=A4*2|8|Calculated here: the file has no result', await how(2));
  ok('…one the file had says that it may be old, and is muted', (await how(3)) === '=A4*3|12|As the file was saved: it may be out of date' && await page.evaluate(() => { const c = (k) => getComputedStyle(document.querySelector(`#conv .shc[data-r="4"][data-c="${k}"]`)).color; return c(3) !== c(2) && c(1) === c(2); }), await how(3));
  const ink = (r) => page.$eval(`#conv .shc[data-r="${r}"][data-c="3"]`, (e) => [getComputedStyle(e).color, getComputedStyle(e.querySelector('span')).opacity].join('/'));
  ok('…but keeps the red its number format gives it, which may be all that says it is less than nothing', (await ink(6)) === 'rgb(255, 0, 0)/0.7' && (await ink(4)).endsWith('/1'), `${await ink(6)} ${await ink(4)}`);
  ok('…a formula without one is shown as itself, and nothing is said to be its result', (await how(4)) === '=A4*4||', await how(4));
  // not all of them were calculated in time
  await page.evaluate(() => { window.__lates = 2; const s = window.__books['sums.xlsx'][0], full = s.cell; s.cell = (r, c, v, late) => (late && c === 2 ? { t: `=A${r}*2`, f: `A${r}*2`, q: true } : full(r, c)); });
  await write(page, 'sums.xlsx', 2);
  await noted(page, /Calculating/);
  const first = await cell(page, 5, 2);
  await asked(page);
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="5"][data-c="2"]')?.textContent === '10');
  ok('a page that came before all was calculated is asked for again, until it has the results', first === '=A5*2' && (await asked(page)).filter((x) => x === 'sums.xlsx 0 1').length === 2 && (await note(page)) === '', first);
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('frozen', async () => {
  const { ctx, page, errors } = await open();
  await sheet(page, 'ledger.xlsx');
  await to(page, 22 * 300);
  await page.click('#conv .shc[data-r="305"][data-c="2"]');
  const value = await bar(page);
  await page.evaluate(async () => { const g = document.querySelector('#conv .shgrid'), wait = () => new Promise((ok) => setTimeout(ok, 12)); for (let r = 1; r < 30000; r += 380) { g.scrollTop = r * 22; for (let n = 0; n < 40 && (n < 2 || document.querySelector('#conv .shrow.shwait')); n++) await wait(); } });
  await to(page, 1e9);
  ok('the frozen heading stays through thirty thousand rows', (await cell(page, 1, 2)) === 'Debit' && (await cell(page, 30000, 2)) === '60000.1' && (await cell(page, 1, 3)) === 'Credit', `${await cell(page, 1, 2)} ${await cell(page, 30000, 2)}`);
  ok('…and so does the value of the cell you are on, in the line over the grid', value === 'B305|610.1' && (await bar(page)) === value, `${value} then ${await bar(page)}`);
  // in a frozen column one goes down without the rest going back to its beginning
  await to(page, 0, 90);
  await page.click('#conv .shc[data-r="6"][data-c="1"]');
  await page.keyboard.press('ArrowDown');
  ok('going down a frozen column leaves the rest where it is scrolled to; Home takes it to its beginning', (await page.$eval('#conv .shgrid', (g) => g.scrollLeft)) === 90 && (await page.keyboard.press('Home'), await page.$eval('#conv .shgrid', (g) => g.scrollLeft)) === 0);
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('merged', async () => {
  const { ctx, page, errors } = await open();
  await sheet(page, 'merged.xlsx');
  const x = async (r, c, dx, dy) => at(page, r, c, dx, dy);
  const down = []; for (let r = 0; r < 6; r++) down.push(await x(3, 1, 30, r * 22 + 10)); // (the smaller groups beside it begin on its third and fifth row)
  ok('a group in a frozen column lies over all of its rows', down.every((d) => d === '3,1') && (await x(9, 1, 30, 30)) === '9,1' && (await x(5, 2, 30, 30)) === '5,2', down.join(' '));
  await to(page, 22 * 8, 60);
  // (not the frozen row's any more, once it is scrolled: the rows under it are to be read)
  const over = await page.evaluate(() => { const g = document.querySelector('#conv .shgrid').getBoundingClientRect(), t = document.querySelector('#conv .shtop').getBoundingClientRect(), of = (x, y) => { const e = document.elementFromPoint(x, y)?.closest('.shc'); return e && `${e.dataset.r},${e.dataset.c}`; }; const a = document.querySelector('#conv .shn[data-n="10"]').getBoundingClientRect(), s = document.querySelector('#conv .shl[data-l="5"]').getBoundingClientRect(); return { group: of(g.left + 60, a.top + 10), sum: of(s.left + 20, a.top + 10), top: of(s.left + 20, t.bottom - 6), low: [...document.querySelectorAll('#conv .shtop .shc')].filter((e) => !e.style.clipPath && e.getBoundingClientRect().bottom > t.bottom + 1).length }; });
  ok('one that begins in the frozen row is cut at its edge once the rest is scrolled', over.group === '9,1' && over.sum === '10,5' && over.top === '1,5' && over.low === 0, JSON.stringify(over));
  await to(page, 0, 0);
  ok('…and is drawn once while nothing is', (await page.$$('#conv .shc[data-r="1"][data-c="5"]')).length === 1 && (await page.$$('#conv .shc[data-r="1"][data-c="1"]')).length === 1);
  ok('a merged cell says how many rows and columns it has', await page.$eval('#conv .shc[data-r="1"][data-c="2"]', (e) => e.getAttribute('aria-colspan') === '2' && e.getAttribute('aria-rowspan') === '1'));
  await sheet(page, 'merged.xlsx', 1);
  ok('one whose first row or column is hidden is there', (await cell(page, 2, 2)) === 'over a hidden column' && (await cell(page, 5, 7)) === 'from a hidden row' && (await page.$eval('#conv .shc[data-r="5"][data-c="7"]', (e) => e.offsetHeight)) === 88);
  const seen = []; for (const y of [0, 340, 374, 396, 418, 440, 484, 528]) { await to(page, y, 400); seen.push(await cell(page, 10, 10)); }
  ok('…and one with hidden rows in it, wherever it is scrolled to', seen.every((t) => t === 'with hidden rows in it'), seen.join());
  await sheet(page, 'merged.xlsx', 2);
  await to(page, 22 * 520);
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="380"][data-c="1"]')?.textContent === 'a label');
  ok('one that begins on rows that weren\'t here has its text and its fill', (await cell(page, 380, 1)) === 'a label' && await page.$eval('#conv .shc[data-r="380"][data-c="1"]', (e) => getComputedStyle(e).backgroundColor === 'rgb(255, 230, 153)'));
  await to(page, 22 * 7000);
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="1"][data-c="2"]')?.textContent === 'all the way');
  ok('…over nine thousand rows too', await page.$eval('#conv .shc[data-r="1"][data-c="2"]', (e) => { const b = e.getBoundingClientRect(), g = document.querySelector('#conv .shgrid').getBoundingClientRect(); return b.top < g.top && b.bottom > g.bottom; }));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('texts that run on', async () => {
  const { ctx, page, errors } = await open();
  await sheet(page, 'titles.xlsx');
  // (the page has a .run of its own: a conversation's row, with a margin and a pointer)
  const names = await page.$$eval('#conv .shv, #conv .shv *', (es) => [...new Set(es.flatMap((e) => [...e.classList]))].filter((c) => !/^sh/.test(c)));
  ok('no name of the grid\'s is one of the page\'s', names.length === 0, names.join());
  ok('a title that runs on stands in its cell', await page.evaluate(() => { const c = document.querySelector('#conv .shc[data-r="1"][data-c="1"]'), b = c.getBoundingClientRect(), l = document.querySelector('#conv .shl[data-l="1"]').getBoundingClientRect(), r = c.parentElement.getBoundingClientRect(); return b.left === l.left && b.width === l.width && b.top === r.top && b.height === r.height && c.querySelector('span').offsetWidth > 300; }));
  ok('a text of two lines in a cell that doesn\'t wrap is on one', await page.$eval('#conv .shc[data-r="3"][data-c="1"] > span', (e) => e.textContent === 'one line and another' && e.offsetHeight < e.closest('.shrow').offsetHeight));
  const reach = () => page.evaluate(() => { const g = document.querySelector('#conv .shgrid').getBoundingClientRect(), t = [...document.querySelectorAll('#conv .shc[data-r="1"][data-c="1"] span')].at(-1); return t ? Math.round(t.getBoundingClientRect().right - g.left) : 0; });
  const whole = await reach();
  await to(page, 0, 200);
  ok('…it is there while any of it is in sight, when its column isn\'t', whole > 400 && (await reach()) === whole - 200, `${whole} then ${await reach()}`);
  await to(page, 0, 800);
  ok('…and no more than that', (await reach()) === 0);
  await sheet(page, 'titles.xlsx', 1);
  await to(page, 0, 2);
  const frozen = await page.evaluate(() => { const f = document.querySelector('#conv .shrow[aria-rowindex="1"] .shfix'), own = f.querySelector('.shc span'), rest = document.querySelector('#conv .shc[aria-hidden][data-r="1"][data-c="1"] span'), e = f.getBoundingClientRect().right; return { gap: e - own.getBoundingClientRect().right, dots: getComputedStyle(own).textOverflow, on: rest.getBoundingClientRect().right - e, id: rest.closest('.shc').id, by: own.getBoundingClientRect().left - rest.getBoundingClientRect().left }; });
  ok('a frozen cell\'s text goes on under the frozen edge, at its place in the rest', frozen.gap <= 1 && frozen.dots === 'clip' && frozen.on > 250 && frozen.by === 2 && !frozen.id, JSON.stringify(frozen));
  // the line over the grid shows all of a long one; the button stays under the pointer
  await page.click('#conv .shc[data-r="1"][data-c="1"]');
  const btn = await page.$eval('#conv .shmore', (e) => { const b = e.getBoundingClientRect(); return [b.x + b.width / 2, b.y + b.height / 2]; });
  await page.mouse.click(...btn);
  const isOpen = await page.$eval('#conv .shbar', (e) => e.classList.contains('shopen'));
  await page.mouse.click(...btn);
  ok('a second click at the same place closes the long value again', isOpen && !(await page.$eval('#conv .shbar', (e) => e.classList.contains('shopen'))));
  await page.mouse.click(...btn);
  await page.keyboard.press('Escape');
  ok('…Escape does as well, and only that', !(await page.$eval('#conv .shbar', (e) => e.classList.contains('shopen'))) && await page.isVisible('#conv .shgrid'));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('about', async () => {
  const { ctx, page, errors } = await open({ width: 1300, height: 800 });
  await page.addStyleTag({ content: '.bx :focus-visible { outline: 3px solid red; outline-offset: 2px; box-shadow: 0 0 0 2px blue; }' }); // (the theme's own: web/theme.css)
  await sheet(page, 'tall.xlsx');
  const inSight = () => page.evaluate(() => { const g = document.querySelector('#conv .shgrid'), b = g.getBoundingClientRect(); return [...g.querySelectorAll('.shrow[aria-rowindex]')].map((r) => [+r.ariaRowIndex, r.getBoundingClientRect()]).filter(([, r]) => r.top >= b.top + 22 && r.bottom <= b.bottom + 1).map(([n]) => n); });
  await page.focus('#conv .shgrid'); await page.keyboard.press('Control+Home');
  const seen = new Set(await inSight()), tops = []; let was = '';
  for (let i = 0; i < 20 && was !== (was = (await bar(page)) + await page.$eval('#conv .shgrid', (g) => g.scrollTop)); i++) { await page.keyboard.press('PageDown'); for (const r of await inSight()) seen.add(r); if (/^A20\|/.test(await bar(page))) tops.push(await page.$eval('#conv .shrow[aria-rowindex="20"]', (e) => Math.round(e.getBoundingClientRect().top - e.closest('.shgrid').getBoundingClientRect().top))); }
  const missed = Array.from({ length: 60 }, (_, i) => i + 1).filter((r) => !seen.has(r) && r !== 20);
  ok('Page Down passes over no row that wasn\'t in sight, whatever their heights', missed.length === 0 && (await bar(page)).startsWith('A60|'), `${missed.join()} | ${await bar(page)}`);
  ok('…a row taller than the grid is shown from its top and gone through', tops.length > 2 && tops[0] >= 22 && tops[0] <= 25 && tops.every((y, i) => !i || y < tops[i - 1]), tops.join());
  const ring = await page.$eval('#conv .shgrid', (e) => { const s = getComputedStyle(e); return `${s.outlineStyle} ${s.boxShadow}`; });
  await page.focus('#conv .shgrid');
  ok('the grid has no ring of its own: the cell you are on says it', ring === 'none none', ring);
  // a drag past an edge
  await sheet(page, 'ledger.xlsx');
  const hit = await page.evaluate(() => {
    const g = document.querySelector('#conv .shgrid'), b = g.getBoundingClientRect(), out = [];
    for (const [dx, dy] of [[0, 110], [60, 66], [0, 330]]) {
      g.scrollTop += dy; g.scrollLeft += dx;
      const x = b.left + 230, y = b.top + 150, e = document.elementFromPoint(x, y).closest('.shc'), o = { clientX: x, clientY: y, bubbles: true, button: 0, buttons: 1, pointerType: 'mouse', pointerId: 1 };
      e.dispatchEvent(new PointerEvent('pointerdown', o)); e.dispatchEvent(new PointerEvent('pointerup', { ...o, buttons: 0 }));
      const at = document.querySelector('#conv .shbar b').textContent; out.push(at === `${String.fromCharCode(64 + +e.dataset.c)}${e.dataset.r}` ? '' : `${at} for ${e.dataset.r},${e.dataset.c}`);
    }
    return out;
  });
  ok('a click while the grid is still scrolling is on the cell that is there', hit.every((h) => !h), hit.join('; '));
  await to(page, 0, 0);
  const box = await page.$eval('#conv .shgrid', (g) => { const b = g.getBoundingClientRect(); return { x: b.x, y: b.y, r: b.right, b: b.bottom }; });
  await page.mouse.move(box.x + 160, box.y + 100); await page.mouse.down(); await page.mouse.move(box.x + 170, box.y + 200, { steps: 3 }); await page.mouse.move(box.x + 170, box.b + 60, { steps: 3 });
  await page.waitForFunction(() => document.querySelector('#conv .shgrid').scrollTop > 400);
  const down = +(await bar(page)).match(/:\w(\d+)/)[1];
  await page.mouse.move(box.x + 170, box.y - 80, { steps: 3 });
  await page.waitForFunction(() => document.querySelector('#conv .shgrid').scrollTop === 0);
  await page.mouse.up();
  await page.waitForTimeout(50);
  const range = await bar(page);
  ok('a drag past the grid\'s edge scrolls it, and takes the range along; back up as well', down > 35 && /^B2:B4\|/.test(range), `${down}; ${range}`);
  await page.click('#conv .shl[data-l="3"]');
  ok('a letter takes its column', (await bar(page)).startsWith('C1:C30000|'), await bar(page));
  // a text that runs on over its neighbours isn't them
  await sheet(page, 'titles.xlsx');
  const p = await page.$eval('#conv .shl[data-l="4"]', (e) => { const b = e.getBoundingClientRect(); return [b.x + 20, b.bottom + 10]; });
  await page.mouse.click(...p);
  ok('a click on a text that runs on is on the cell under it', (await bar(page)).startsWith('D1'), await bar(page));
  await sheet(page, 'filtered.xlsx');
  await page.focus('#conv .shgrid');
  const rows = []; for (const k of ['ArrowDown', 'ArrowDown', 'PageDown', 'Control+End', 'ArrowUp', 'Control+Home', 'PageUp']) { await page.keyboard.press(k); rows.push(+(await bar(page)).match(/^\w(\d+)/)[1]); }
  ok('where every row is hidden the keys stay on one it has', rows.every((r) => r >= 1 && r <= 20), rows.join());
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('many sheets', async () => {
  const { ctx, page, errors } = await open({ width: 1300, height: 800 }, () => { window.__opens = 29; });
  await page.addStyleTag({ content: '.bx :focus-visible { outline: 3px solid red; outline-offset: 2px; }' });
  await sheet(page, 'sheets.xlsx');
  const seen = (i) => page.evaluate((i) => { const t = document.querySelector(`#conv .shtab[data-sheet="${i}"]`).getBoundingClientRect(), b = document.querySelector('#conv .shtabs').getBoundingClientRect(); return t.left >= b.left - 1 && t.right <= b.right + 1; }, i);
  await page.waitForSelector('#conv .shlist');
  ok('of forty sheets the open one\'s tab is in sight', (await cell(page, 1, 1)) === '30 1 1' && await seen(29));
  const box = await page.$eval('#conv .shtabs', (e) => { const b = e.getBoundingClientRect(); return [b.x + 60, b.y + 10]; }), left = () => page.$eval('#conv .shtabs', (e) => e.scrollLeft), was = await left();
  await page.mouse.move(...box); await page.mouse.wheel(0, -600);
  await page.waitForFunction((was) => document.querySelector('#conv .shtabs').scrollLeft < was - 300, was);
  ok('…the wheel goes along them', true);
  await page.focus('#conv .shtab[aria-selected=true]');
  const ends = []; for (const k of ['Home', 'End', 'ArrowRight', 'ArrowLeft']) { await page.keyboard.press(k); ends.push(await page.evaluate(() => document.activeElement.dataset.sheet)); }
  ok('…Home and End go to the first and the last, the arrows round', ends.join() === '0,39,0,39', ends.join());
  await page.keyboard.press('Home');
  for (let i = 0; i < 29; i++) await page.keyboard.press('ArrowRight');
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="1"][data-c="1"]')?.textContent === '30 1 1');
  await page.focus('#conv .shlist'); await page.keyboard.press('Enter'); await page.keyboard.press('ArrowDown');
  ok('…the list begins at the open one', (await page.evaluate(() => document.activeElement.dataset.action)) === 'sheet-30', await page.evaluate(() => document.activeElement.dataset.action));
  await page.keyboard.press('Escape');
  await page.click('#conv .shlist');
  const list = await page.$$eval('.rowmenu .mi', (e) => e.map((x) => x.textContent.trim()));
  await page.click('.rowmenu [data-action="sheet-6"]');
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="1"][data-c="1"]')?.textContent === '7 1 1');
  await settle(page);
  ok('…a list has them all, and goes to one', list.length === 40 && list[29] === 'Region 30' && await seen(6), `${list.length} ${list[29]}`);
  ok('…a name that is cut has a tip', await page.$eval('#conv .shtab[data-sheet="6"]', (e) => /^WWW/.test(e.dataset.tip)) && !(await page.$eval('#conv .shtab[data-sheet="5"]', (e) => e.dataset.tip)));
  await page.focus('#conv .shtab[data-sheet="6"]'); await page.keyboard.press('ArrowRight');
  ok('…the ring of a tab is inside it', await page.$eval('#conv .shtab[data-sheet="7"]', (e) => e === document.activeElement && parseFloat(getComputedStyle(e).outlineOffset) < 0));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('very long', async () => {
  const { ctx, page, errors } = await open();
  await sheet(page, 'huge.xlsx');
  await page.focus('#conv .shgrid');
  await page.keyboard.press('Control+End');
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="800000"][data-c="1"]')?.textContent === '800000');
  const end = await page.evaluate(() => { const g = document.querySelector('#conv .shgrid'), b = g.getBoundingClientRect(), r = [...g.querySelectorAll('.shall > .shrow')].map((e) => e.getBoundingClientRect()).sort((x, y) => x.top - y.top); return { high: document.querySelector('#conv .shall').offsetHeight, even: r.every((x, i) => !i || Math.abs(x.top - r[i - 1].bottom) < 0.6), last: Math.round(b.bottom - r.at(-1).bottom) }; });
  ok('eight hundred thousand high rows: the last is reached, with its value, and they stand evenly', (await bar(page)).startsWith('B800000|1600000') && end.high <= 8e6 && end.even && end.last >= 0 && end.last < 25, JSON.stringify(end));
  await page.keyboard.press('ArrowUp'); await page.keyboard.press('PageUp');
  const back = +(await bar(page)).match(/^B(\d+)/)[1];
  ok('…the keys go on from there row by row', back < 799999 && back > 799960 && await page.evaluate((r) => { const e = document.querySelector(`#conv .shc[data-r="${r}"][data-c="2"]`).getBoundingClientRect(), g = document.querySelector('#conv .shgrid').getBoundingClientRect(); return e.top >= g.top + 20 && e.bottom <= g.bottom + 1; }, back), String(back));
  await to(page, 4e6);
  const mid = await page.evaluate(() => { const r = [...document.querySelectorAll('#conv .shall > .shrow')].map((e) => +e.ariaRowIndex); return [Math.min(...r), r.length]; });
  ok('…and the bar\'s middle is the sheet\'s', Math.abs(mid[0] - 400000) < 100 && mid[1] < 60, mid.join());
  const spot = await page.evaluate((r) => { const e = document.querySelector(`#conv .shrow[aria-rowindex="${r}"]`), b = e.getBoundingClientRect(); return [b.x + 120, b.y + 20, r]; }, mid[0] + 9);
  await page.mouse.click(spot[0], spot[1]);
  ok('…where a click is on the row it is on', (await bar(page)).startsWith(`A${spot[2]}|`), `${spot[2]} ${await bar(page)}`);
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('copying', async () => {
  const { ctx, page, errors } = await open();
  await sheet(page, 'ledger.xlsx');
  // the page around a tile's frame writes the clipboard (xbin.copy); this one has none of its own
  await page.evaluate(() => { window.__copies = []; window.xbin.copy = async ({ text }) => { window.__copies.push(text); return true; }; });
  await page.click('#conv .shc[data-r="2"][data-c="2"]');
  ok('what is here is copied at once', (await copied(page)) === '4.1' && (await noted(page, /./), await note(page)) === 'Copied', await note(page));
  await to(page, 22 * 900);
  await page.click('#conv .shc[data-r="905"][data-c="3"]', { modifiers: ['Shift'] });
  await asked(page);
  const none = await copied(page);
  await noted(page, /Copied/);
  const text = await page.evaluate(() => window.__copies.at(-1)), lines = text.split('\n'), asks = await asked(page);
  ok('a range whose rows aren\'t all here is copied whole, once they are', none === '' && lines.length === 904 && lines.every((l, i) => l === `${(i + 2) * 2 + 0.1}\t${(i + 2) * 3 + 0.1}`) && (await note(page)) === 'Copied 1,808 cells', `${lines.length} lines; ${await note(page)}`);
  ok('…only what was missing is asked for', asks.length === new Set(asks).size && asks.length <= 4 && !asks.includes('ledger.xlsx 0 1'), asks.join('; '));
  await page.click('#conv .shc[data-r="908"][data-c="3"]');
  await page.click('#conv .shc[data-r="906"][data-c="4"]', { modifiers: ['Shift'] });
  await copied(page);
  await page.waitForFunction(() => window.__copies.length > 1);
  const long = (await page.evaluate(() => window.__copies.at(-1))).split('\n').map((l) => l.split('\t'));
  ok('…with the whole of a text a page has only the beginning of', long.length === 3 && long[1][1].startsWith('v1 the whole note of D907 word') && long[1][1].length > 1000 && long[0][1] === 'note 906', long.map((l) => String(l[1]).slice(0, 30)).join(' | '));
  // where nothing may write it for the frame
  await page.evaluate(() => { window.xbin.copy = async () => false; });
  await page.click('#conv .shl[data-l="2"]');
  await asked(page);
  ok('a whole column: it takes a moment', (await copied(page)) === '' && /^Copying \d+%$/.test((await noted(page, /^Copying/), await note(page))));
  await noted(page, /again/);
  const second = await copied(page);
  ok('…and where the page can\'t write it, the next Ctrl+C has it all', (await noted(page, /^Copied/), await note(page)) === 'Copied 30,000 cells' && second.split('\n').length === 30000 && second.split('\n').every((l, i) => (i ? l === String((i + 1) * 2 + 0.1) : l === 'Debit')), `${(second || '').split('\n').length} ${await note(page)}`);
  // a text of more than it takes would be cut there, and it doesn't say so
  await page.evaluate(() => { window.__copies = []; window.xbin.copy = async ({ text }) => { window.__copies.push(text.length); return true; }; });
  await page.keyboard.press('Control+a');
  ok('all of it', (await bar(page)).startsWith('A1:E30000|'));
  await copied(page); await noted(page, /again|Copied/);
  ok('…is more than the page around it would take: it isn\'t asked', (await page.evaluate(() => window.__copies.length)) === 0 && /again/.test(await note(page)), await note(page));
  const all = await copied(page);
  ok('…it is whole all the same', all.split('\n').length === 30000 && all.split('\n').every((l) => l.split('\t').length === 5 && l.split('\t').every(Boolean)));
  await sheet(page, 'huge.xlsx');
  await page.focus('#conv .shgrid'); await page.keyboard.press('Control+a');
  await asked(page);
  ok('more than two hundred thousand cells: nothing is copied, and that is said', (await copied(page)) === '' && (await noted(page, /./), await note(page)) === 'Too much to copy' && (await asked(page)).length === 0, await note(page));
  // some of the rows don't come
  await sheet(page, 'ledger.xlsx');
  await page.evaluate(() => { window.__copies = []; window.__fail = (q) => (/ledger.xlsx 0 12201 /.test(q) ? { status: 422, error: 'it is damaged there' } : null); });
  await page.click('#conv .shl[data-l="2"]');
  await copied(page); await noted(page, /^Not/);
  ok('rows that can\'t be read: nothing is copied, and why', (await note(page)) === 'Not copied: It is damaged there' && (await page.evaluate(() => window.__copies.length)) === 0, await note(page));
  // what was selected elsewhere before isn't what is copied
  await page.evaluate(() => { window.__fail = () => null; const t = [...document.querySelectorAll('#timeline *')].find((e) => !e.children.length && e.textContent.trim() === 'done'); getSelection().selectAllChildren(t); });
  await page.click('#conv .shc[data-r="3"][data-c="2"]');
  ok('a word selected in the chat before is not what Ctrl+C copies', (await copied(page)) === '6.1');
  await page.evaluate(() => { const t = document.querySelector('#conv .shval'); getSelection().setBaseAndExtent(t.firstElementChild || t.firstChild.nextSibling || t.firstChild, 0, t, t.childNodes.length); });
  ok('…some of the value over the grid, selected there, is', (await copied(page)) === null);
  await page.click('#conv .shc[data-r="4"][data-c="2"]');
  await copied(page); await noted(page, /^Copied/);
  await write(page, 'ledger.xlsx', 2);
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="4"][data-c="2"]')?.textContent === '8.2');
  ok('a newer version of the file doesn\'t take away what was said of a copy', (await note(page)) === 'Copied', await note(page));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('copying, with a clipboard', async () => {
  // a page that has one: it takes a promise of the text, while the key is still what asked
  const { ctx, page, errors } = await open({ width: 1300, height: 800 }, () => {
    window.__board = [];
    window.ClipboardItem = class { constructor(of) { this.of = of; } };
    let inIt = false; // (is the copy event still being answered?)
    document.addEventListener('copy', () => { inIt = true; }, true); document.addEventListener('copy', () => { inIt = false; });
    Object.defineProperty(navigator, 'clipboard', { value: { write: async ([item]) => { window.__board.push(inIt ? 'asked in it' : 'asked later'); if (window.__noPromise) throw new DOMException('no'); window.__board.push(await (await item.of['text/plain']).text()); }, writeText: async (t) => { window.__board.push(`text ${t}`); } } });
  });
  await sheet(page, 'ledger.xlsx');
  await page.evaluate(() => { window.__slow = (q) => (/ 4\d1 /.test(q) ? 60 : 0); });
  await page.click('#conv .shc[data-r="2"][data-c="1"]');
  await to(page, 22 * 600);
  await page.click('#conv .shc[data-r="605"][data-c="1"]', { modifiers: ['Shift'] });
  await copied(page);
  await noted(page, /Copied/);
  const got = await page.evaluate(() => window.__board);
  ok('the clipboard is asked in the copy itself, with a promise of the text', got.length === 2 && got[0] === 'asked in it' && got[1].split('\n').length === 604 && got[1].split('\n').every((l, i) => l === `${i + 2 + 0.1}`), `${got[0]} ${got.length}`);
  await page.evaluate(() => { window.__board.length = 0; window.__noPromise = true; });
  await page.click('#conv .shc[data-r="1"][data-c="2"]').catch(() => {});
  await to(page, 22 * 2000);
  await page.keyboard.press('Shift+Control+End'); // (from where one is to the end: too much of it, here)
  await page.keyboard.press('Control+Home'); await settle(page);
  await to(page, 22 * 1400);
  await page.click('#conv .shc[data-r="1405"][data-c="1"]', { modifiers: ['Shift'] });
  await copied(page); await noted(page, /Copied/);
  const text = await page.evaluate(() => window.__board.at(-1));
  ok('…one that takes no promise gets the text when it is there', text.startsWith('text No\n2.1\n') && text.split('\n').length === 1405, text.slice(0, 40));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('answers that don\'t come', async () => {
  const { ctx, page, errors } = await open();
  // before the first one: the grid is there, grey
  await page.evaluate(() => { window.__slow = (q) => (/ledger/.test(q) ? 700 : 0); });
  await go(page, 'ledger.xlsx');
  await page.waitForFunction(() => { const g = document.querySelector('#conv .shgrid.shghost'); return g && getComputedStyle(g.querySelector('.shall')).visibility === 'visible' && g.querySelector('.shl').offsetWidth > 40 && g.querySelector('.shl').textContent === 'A' && g.querySelectorAll('.shrow.shwait').length > 15; });
  ok('while a workbook loads: letters, numbers and grey rows', (await page.getAttribute('#conv .shv', 'aria-busy')) === 'true');
  await page.waitForSelector('#conv .shgrid:not(.shghost)');
  // the first one fails once
  await page.evaluate(() => { window.__slow = () => 0; let n = 0; window.__fail = (q) => (/sheets/.test(q) && n++ < 1 ? 'net' : null); });
  await go(page, 'sheets.xlsx');
  await page.waitForSelector('#conv .shsay [data-way=again]');
  const why = (await page.textContent('#conv .shsay span')).trim();
  await page.waitForSelector('#conv .shgrid:not(.shghost)');
  ok('a first answer that failed is asked for again by itself', why === 'No connection' && (await cell(page, 1, 1)) === '1 1 1', why);
  await page.evaluate(() => { window.__fail = (q) => (/tall/.test(q) ? { status: 503, error: 'it took too long to read' } : null); });
  await go(page, 'tall.xlsx');
  await page.waitForSelector('#conv .shsay [data-way=again]');
  await page.evaluate(() => { window.__fail = () => null; });
  await page.click('#conv [data-way=again]');
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="1"]')?.textContent === '1/1', null, { timeout: 1200 });
  ok('…or at once, with Try again', true);
  // another sheet that failed: its tab asks once more
  await sheet(page, 'merged.xlsx');
  await page.evaluate(() => { window.__fail = (q) => (/merged.xlsx 1/.test(q) ? { status: 503, error: 'it took too long to read' } : null); });
  await page.click('#conv .shtab[data-sheet="1"]'); await page.waitForSelector('#conv .shsay');
  // (back on the one that is here: all of the grid is drawn from its first frame on)
  await page.evaluate(() => { window.__short = window.__whole = 0; const f = () => { const g = document.querySelector('#conv .shgrid'); if (g) { const low = Math.max(...[...g.querySelectorAll('.shall > .shrow')].map((e) => e.getBoundingClientRect().bottom)); if (low < g.getBoundingClientRect().bottom - 1) window.__short++; else window.__whole++; } requestAnimationFrame(f); }; f(); });
  await page.click('#conv .shtab[data-sheet="0"]');
  await page.waitForFunction(() => window.__whole > 5);
  ok('a grid that takes the place of what was said is drawn to its foot at once', (await page.evaluate(() => window.__short)) === 0);
  await page.click('#conv .shtab[data-sheet="1"]'); await page.waitForSelector('#conv .shsay');
  await page.evaluate(() => { window.__fail = () => null; });
  await page.click('#conv .shtab[data-sheet="1"]');
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="2"][data-c="2"]')?.textContent === 'over a hidden column', null, { timeout: 1200 });
  ok('a click on the tab of a sheet that failed asks for it once more', true);
  // pages of rows
  await sheet(page, 'ledger.xlsx');
  await page.evaluate(() => { let n = 0; window.__fail = (q) => (/ D7 /.test(q) && n++ < 1 ? 'net' : null); });
  await page.click('#conv .shc[data-r="7"][data-c="4"]');
  await page.waitForFunction(() => window.__asked.includes('ledger.xlsx 0 D7'));
  await page.waitForTimeout(50);
  await page.$eval('#conv .shgrid', (g) => { g.scrollTop = 10; });
  await page.waitForFunction(() => /the whole note of D7/.test(document.querySelector('#conv .shval').textContent), null, { timeout: 2000 }).catch(() => {});
  ok('a long text whose rest didn\'t come is asked for once more', (await asked(page)).filter((q) => q === 'ledger.xlsx 0 D7').length === 2 && /^D7\|v1 the whole/.test(await bar(page)), (await bar(page)).slice(0, 40));
  await page.evaluate(() => { window.__fail = (q) => (/ledger/.test(q) ? { status: 502 } : null); window.__asked.length = 0; });
  await page.$eval('#conv .shgrid', (g) => { g.scrollTop = 22 * 15000; });
  await page.waitForTimeout(1200);
  const early = (await asked(page)).length, quiet = await note(page);
  await noted(page, /not there/);
  ok('rows that don\'t come are asked for later each time, and after a few times that is said', early <= 3 && quiet === '' && (await asked(page)).length <= 6 && (await note(page)) === 'The backend is not there' && !!(await page.$('#conv .shbar [data-way=again]')), `${early}, "${quiet}"`);
  await page.evaluate(() => { window.__fail = () => null; });
  await page.click('#conv .shbar [data-way=again]');
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="15003"][data-c="2"]')?.textContent === '30006.1', null, { timeout: 1500 });
  ok('…and there they are', (await note(page)) === '');
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('versions', async () => {
  const { ctx, page, errors } = await open();
  await sheet(page, 'ledger.xlsx');
  await to(page, 22 * 5000);
  await page.click('#conv .shc[data-r="5007"][data-c="4"]');
  await page.waitForFunction(() => /v1 the whole note of D5007/.test(document.querySelector('#conv .shval').textContent));
  // the agent writes it again while one looks at it: nothing turns grey, and nothing of the old one stays
  await page.evaluate(() => { window.__slow = (q) => (/ledger/.test(q) ? 120 : 0); window.__grey = 0; const f = () => { if (document.querySelector('#conv .shrow.shwait')) window.__grey++; requestAnimationFrame(f); }; f(); });
  await write(page, 'ledger.xlsx', 2);
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="5006"][data-c="2"]')?.textContent === '10012.2');
  await page.waitForFunction(() => /v2 the whole note of D5007/.test(document.querySelector('#conv .shval').textContent));
  ok('a new version takes the old one\'s place with its rows: none is grey in between', (await page.evaluate(() => window.__grey)) === 0 && (await bar(page)).startsWith('D5007|v2'), String(await page.evaluate(() => window.__grey)));
  await page.focus('#conv .shgrid');
  ok('…the long text you are on is the new one, also when it is copied', /^v2 the whole/.test(await copied(page)));
  // one that doesn't come: the old one stays, says so, and is not mixed with the new
  await page.evaluate(() => { window.__slow = () => 0; window.__fail = (q) => (/ledger.* v3/.test(q) ? { status: 502 } : null); });
  await write(page, 'ledger.xlsx', 3);
  await noted(page, /newer/);
  const said = await note(page);
  await page.evaluate(() => { window.__versions.length = 0; });
  await to(page, 22 * 9000);
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="9003"][data-c="2"]')?.textContent === '18006.2');
  const of = await page.evaluate(() => [...new Set(window.__versions)].sort().join());
  ok('a newer version that doesn\'t come: the one that is shown stays, whole, and says so', said === 'A newer version didn’t load: the backend is not there' && /^2(,3)?$/.test(of), `${said} | ${of}`);
  await page.evaluate(() => { window.__fail = () => null; });
  await page.click('#conv .shbar [data-way=again]');
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="9003"][data-c="2"]')?.textContent === '18006.3', null, { timeout: 1500 });
  ok('…until it does', (await note(page)) === '');
  // another sheet is chosen while a newer version is on its way, and that doesn't come
  await sheet(page, 'book.xlsx');
  await page.evaluate(() => { window.__versions.length = 0; let n = 0; window.__slow = (q) => (/book.xlsx 0 .* v2/.test(q) ? 80 : /book.xlsx 2 .* v1/.test(q) ? 240 : 0); window.__fail = (q) => (/book.xlsx 0 .* v2/.test(q) && n++ < 1 ? { status: 502 } : null); });
  await write(page, 'book.xlsx', 2);
  await page.click('#conv .shtab[data-sheet="2"]');
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="1"][data-c="1"]')?.textContent === 'old');
  ok('a sheet chosen while a newer version doesn\'t come is there, among its others', (await page.$$('#conv .shtab')).length === 3 && await page.$eval('#conv .shtab[data-sheet="2"]', (e) => e.ariaSelected === 'true'));
  await page.waitForFunction(() => window.__versions.filter((v) => v === 2).length > 1 && !document.querySelector('#conv .shnote').textContent);
  await page.click('#conv .shtab[data-sheet="0"]');
  await page.waitForFunction(() => /v2/.test(document.querySelector('#conv .shc[data-r="1"]')?.textContent || ''));
  ok('…and the newer version comes after all', true);
  // the sheet one is on is gone; it has another place
  await page.evaluate(() => { window.__slow = () => 0; window.__fail = () => null; const [a, b, c] = window.__books['book.xlsx']; window.__books['book.xlsx'] = (v) => (v <= 2 ? [a, b, c] : v === 3 ? [c, a, b] : [a]); });
  await sheet(page, 'book.xlsx', 1);
  await write(page, 'book.xlsx', 3);
  await page.waitForFunction(() => document.querySelector('#conv .shtab[data-sheet="2"]')?.ariaSelected === 'true');
  ok('a sheet that has moved is followed', (await cell(page, 1, 1)) === 'a note');
  await write(page, 'book.xlsx', 4);
  await page.waitForFunction(() => /v4/.test(document.querySelector('#conv .shc[data-r="1"]')?.textContent || ''));
  ok('…one that is gone gives way to the first', !(await page.$('#conv .shsay')) && !(await page.$('#conv .shtab')));
  // large: one version, which isn't kept for ever
  await sheet(page, 'ledger.xlsx');
  await page.click('#fl-large'); await page.waitForSelector('#preview .shc');
  await write(page, 'ledger.xlsx', 4);
  await page.waitForFunction(() => !document.getElementById('prev-warn').hidden);
  await asked(page);
  await page.click('#prev-dl');
  await page.waitForFunction(() => window.__downloads.length === 1);
  ok('the pane stays at its version, says that there is a newer one, and downloads what it shows', (await page.textContent('#prev-ver')) === 'v3' && (await page.textContent('#prev-warn-t')) === 'v4 is newer' && (await asked(page)).includes('raw ledger.xlsx v3'), await page.textContent('#prev-warn-t'));
  await page.evaluate(() => { window.__kept['ledger.xlsx'] = 4; });
  await to(page, 22 * 20000).catch(() => {});
  await noted(page, /kept/);
  const n = (await asked(page)).length;
  await page.waitForTimeout(1800);
  ok('a version that isn\'t kept any more: said, and not asked for again', (await note(page, '#preview')) === 'This version isn’t kept any more' && n <= 3 && (await asked(page)).length === 0, String(n));
  await page.click('#preview .shbar [data-way=current]');
  await page.waitForFunction(() => document.querySelector('#preview .shc[data-r="20003"][data-c="2"]')?.textContent === '40006.4');
  ok('…the button shows the one there is, at the same place', (await page.textContent('#prev-ver')) === 'v4' && await page.$eval('#prev-warn', (e) => e.hidden) && (await note(page, '#preview')) === '');
  await write(page, 'ledger.xlsx', 5);
  await page.waitForSelector('#prev-now:not([hidden])');
  await page.click('#prev-now');
  await page.waitForFunction(() => document.querySelector('#preview .shc[data-r="20003"][data-c="2"]')?.textContent === '40006.5');
  ok('…as does the one beside the version', (await page.textContent('#prev-ver')) === 'v5' && await page.$eval('#prev-now', (e) => e.hidden));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('the pane', async () => {
  const { ctx, page, errors } = await open();
  const pane = () => page.evaluate(() => (document.getElementById('preview').hidden ? '' : `${document.getElementById('prev-path').textContent} ${document.querySelector('#preview .shgrid') ? 'grid' : document.getElementById('prevframe').hidden ? 'view' : 'frame'}`));
  // the line of a workbook: its pane is there at once, and what is done meanwhile counts
  await page.evaluate(() => { window.__slow = (q) => (/^out/.test(q) ? 500 : 0); });
  await page.click('.step.doc .steplnk >> nth=0');
  const first = await pane();
  await page.click('#prev-close');
  await page.waitForTimeout(700);
  ok('a workbook\'s line opens its pane at once; closed while it loads it stays closed', first === 'out.xlsx grid' && (await pane()) === '', `${first} then ${await pane()}`);
  await page.click('.step.doc .steplnk >> nth=0');
  await files(page);
  await page.click(`${row('book.xlsx')} [data-fm]`); await page.click('.rowmenu [data-action=large]');
  await page.waitForTimeout(700);
  ok('…another file chosen meanwhile stays', (await pane()) === 'book.xlsx grid', await pane());
  await page.click('#prev-close');
  await page.click('.step.doc .steplnk >> nth=0');
  await page.click('#home');
  await page.waitForTimeout(700);
  ok('…as does another page', (await pane()) === '', await pane());
  await page.evaluate(() => { location.hash = '#c=1'; });
  await page.waitForSelector('.step.doc');
  await page.click('.step.doc .steplnk >> nth=1');
  await page.waitForFunction(() => window.__asked.includes('raw out.xlsx v2'));
  ok('…its Download is of the version it names', true);
  // a table shown large, saved beside it
  await page.evaluate(() => { window.__slow = () => 0; });
  await go(page, 'table.csv'); await page.waitForSelector('#conv .shc[data-r="2"][data-c="2"]'); await page.click('#fl-large'); await page.waitForSelector('#preview .shc');
  await go(page, 'table.csv'); await page.click('#fl-view'); await page.fill('#fl-body', 'a,b\n1,77\n'); await page.click('#fl-save');
  await page.waitForFunction(() => document.querySelector('#preview .shc[data-r="2"][data-c="2"]')?.textContent === '77');
  ok('a table saved in the panel is the table in the pane, as it is now', (await pane()) === 'table.csv grid' && (await page.textContent('#prev-ver')) === 'v2', await pane());
  // Markdown that isn't saved, large
  await go(page, 'notes.md'); await page.waitForSelector('#fl-body'); await page.fill('#fl-body', '# Typed only'); await page.click('#fl-view'); await page.waitForSelector('#conv .fvmd');
  await page.click('#fl-large');
  await page.waitForSelector('#preview .fvmd');
  ok('a text that isn\'t saved is the same large, and says so', (await page.textContent('#preview .fvmd')).includes('Typed only') && (await page.textContent('#prev-warn-t')) === 'Not saved');
  await go(page, 'notes.md'); await page.waitForSelector('#fl-save'); await page.click('#fl-save');
  await page.waitForFunction(() => document.getElementById('prev-ver').textContent === 'v2');
  ok('…until it is', await page.$eval('#prev-warn', (e) => e.hidden) && (await page.textContent('#preview .fvmd')).includes('Typed only'));
  // a file made here
  await files(page); await page.click('#fl-new'); await page.fill('#fl-path', 'made.csv'); await page.fill('#fl-body', 'x,y\n5,6\n'); await page.click('#fl-save');
  await page.waitForSelector('#fl-view');
  await page.click('#fl-view');
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="2"][data-c="2"]')?.textContent === '6', null, { timeout: 2000 });
  ok('Preview of a file just made shows it at the first press', true);
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('the keyboard', async () => {
  const { ctx, page, errors } = await open();
  await files(page);
  const on = () => page.evaluate(() => { const a = document.activeElement; return a.id || a.closest('.frow')?.dataset.path || [...a.classList].find((c) => /^(sh|fv|pg)/.test(c)) || a.tagName; });
  const where = () => page.evaluate(() => (document.querySelector('#preview .shgrid') === document.activeElement ? 'pane' : document.querySelector('#conv .shgrid') === document.activeElement ? 'panel' : ''));
  await page.focus(`${row('book.xlsx')} [data-fe]`); await page.keyboard.press('Enter');
  await page.waitForFunction(() => document.activeElement.matches('.shgrid:not(.shghost)'));
  await page.keyboard.press('ArrowDown'); await page.keyboard.press('ArrowRight');
  ok('Enter on a file: the keys are the grid\'s', (await bar(page)) === 'B2|twice', await bar(page));
  ok('a screen reader is told the cell they are on', await page.evaluate(() => { const g = document.querySelector('#conv .shgrid'), c = document.getElementById(g.getAttribute('aria-activedescendant')); return c && c.role === 'gridcell' && c.textContent === 'twice' && document.querySelectorAll(`#${c.id}`).length === 1; }));
  await page.focus('#fl-large'); await page.keyboard.press('Enter');
  await page.waitForSelector('#preview .shc');
  await page.keyboard.press('ArrowDown');
  ok('…Show large: the pane\'s, from the same cell on', (await where()) === 'pane' && (await bar(page, '#preview')).startsWith('B3|'), `${await where()} ${await bar(page, '#preview')}`);
  await page.click('#preview .shc[data-r="3"][data-c="4"]');
  await page.waitForSelector('#preview .shmore'); await page.click('#preview .shmore'); await page.keyboard.press('Escape');
  const still = await page.isVisible('#preview .shgrid');
  await page.focus('#preview .shgrid'); await page.keyboard.press('Escape');
  ok('Escape closes the long value first, then the pane; the keys are the panel\'s then', still && await page.$eval('#preview', (e) => e.hidden) && await page.evaluate(() => !!document.activeElement.closest('#conv')), await on());
  await page.focus(`${row('table.csv')} [data-fe]`); await page.keyboard.press('Enter');
  await page.waitForFunction(() => document.activeElement.matches('.shgrid'));
  await page.focus('#fl-back'); await page.keyboard.press('Enter');
  ok('back in the list they are on the file one comes from', (await on()) === 'table.csv', await on());
  await page.focus(`${row('old.doc')} [data-fe]`); await page.keyboard.press('Enter');
  ok('a file without a view: on the way back', (await on()) === 'fl-back', await on());
  // someone who types meanwhile keeps the keys
  await files(page);
  await page.evaluate(() => { window.__slow = () => 300; });
  await page.click(`${row('book.xlsx')} [data-fe]`); await page.focus('#msg'); await page.keyboard.type('hello');
  await page.waitForSelector('#conv .shgrid:not(.shghost)');
  await page.waitForTimeout(50);
  ok('…and who types a message meanwhile goes on typing', (await on()) === 'msg' && (await page.inputValue('#msg')) === 'hello', await on());
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('a PDF\'s pages', async () => {
  const { ctx, page, errors } = await open({ width: 1300, height: 800 }, () => { let n = 0; window.__fail = (q) => (/^page 1 /.test(q) && n++ < 1 ? { status: 503, error: 'it took too long to read' } : null); });
  await go(page, 'paper.pdf');
  await page.waitForFunction(() => /too long/.test(document.querySelector('#conv .pg[data-page="1"]')?.textContent || ''));
  await page.waitForFunction(() => document.querySelector('#conv .pg[data-page="1"] img'), null, { timeout: 4000 });
  ok('a page that failed once is asked for again', true);
  await page.waitForFunction(() => document.querySelector('#conv .pg[data-page="2"] img'));
  await page.evaluate(() => { window.__slow = (q) => (/ v2$/.test(q) ? 150 : 0); window.__blank = 0; const f = () => { if (document.querySelector('#conv .pgs') && !document.querySelector('#conv .pg[data-page="1"] img')) window.__blank++; requestAnimationFrame(f); }; f(); window.__was = document.querySelector('#conv .pg[data-page="1"] img').src; });
  await asked(page);
  await write(page, 'paper.pdf', 2);
  await page.waitForFunction(() => { const i = document.querySelector('#conv .pg[data-page="1"] img'); return i && i.src !== window.__was; });
  ok('a PDF that is written again shows its new pages without being scrolled, and none is blank in between', (await page.evaluate(() => window.__blank)) === 0 && (await asked(page)).some((x) => x.startsWith('page 2 ')));
  // a newer page that doesn't come: the older picture isn't passed off as it
  await page.evaluate(() => { window.__slow = () => 0; window.__fail = (q) => (/^page 1 v3/.test(q) ? { status: 410 } : null); });
  await write(page, 'paper.pdf', 3);
  await page.waitForFunction(() => /isn’t kept/.test(document.querySelector('#conv .pgsays')?.textContent || ''));
  ok('…one whose version is gone says so, with the way to the one there is', !(await page.$('#conv .pg[data-page="1"] img')) && (await page.textContent('#conv .pgsays button')) === 'Show the current one');
  await page.evaluate(() => { window.__fail = () => null; });
  // wide, low pages: several are whole in sight at the end
  await page.evaluate(() => { window.__wide = true; });
  await write(page, 'paper.pdf', 4);
  await page.waitForFunction(() => document.querySelector('#conv .pg[data-page="4"]').offsetHeight < 200);
  await page.$eval('#conv .pgs', (e) => { e.scrollTop = e.scrollHeight; });
  await page.waitForFunction(() => document.querySelector('#conv .pgn[data-n]').textContent.trim() === '40 / 40');
  ok('at the very end it is the last page, however many are in sight', true);
  await page.$eval('#conv .pg[data-page="12"]', (e) => { e.parentElement.scrollTop = e.offsetTop + 20; });
  await page.waitForFunction(() => document.querySelector('#conv .pg[data-page="12"] img'));
  await page.click('#fl-large');
  await page.waitForSelector('#preview .pgs');
  await page.waitForTimeout(100);
  const top = await page.$eval('#preview .pgs', (e) => +[...e.children].findLast((p) => p.offsetTop <= e.scrollTop + 1).dataset.page);
  ok('large it is at the page it was at, and has the keys', top === 12 && await page.evaluate(() => document.activeElement.matches('#preview .pgs')), String(top));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

const wanted = process.argv.slice(2), todo = parts.filter(([name]) => !wanted.length || wanted.includes(name));
await Promise.all(Array.from({ length: 6 }, async () => {
  while (todo.length) { const [name, fn] = todo.shift(); await fn().catch((e) => ok(`${name} got to its end`, false, e.stack.split('\n').slice(0, 9).join('\n'))); }
}));
await browser.close();
done();
