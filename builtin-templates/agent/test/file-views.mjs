// file-views.mjs — a session file looked at as what it is (D442,
// file-view.js): in the panel This conversation and, large, in the pane
// beside the chat. A workbook as its sheets (sheet-view.js): only the rows
// near are asked for, the arrows, a range and its copy, a cell's whole text,
// the other sheets, the place kept when the file changes; a table in a text
// file beside its text; a PDF's pages as they come near (pages-view.js); a
// Word document in a frame that runs nothing; a drawing, a sound; what can't
// be shown, said. And the line of a workbook the agent wrote.
//
//   node test/file-views.mjs     (needs playwright + a chromium build)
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
async function open(viewport = { width: 1300, height: 800 }, before = null) {
  const ctx = await browser.newContext({ viewport, permissions: [] });
  await serveTile(ctx);
  await ctx.addInitScript(STUB, seed);
  await ctx.addInitScript((mime) => {
    const F = window.__files = {
      'book.xlsx': { bytes: 70, version: 1, mime, binary: true }, 'locked.xlsx': { bytes: 70, version: 1, mime, binary: true }, 'out.xlsx': { bytes: 70, version: 2, mime, binary: true },
      'table.csv': { bytes: 8, version: 1, mime: 'text/csv', content: 'a,b\n1,2\n' }, 'paper.pdf': { bytes: 900, version: 1, mime: 'application/pdf', binary: true },
      'letter.docx': { bytes: 900, version: 1, mime: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document', binary: true },
      'mark.svg': { bytes: 90, version: 1, mime: 'image/svg+xml', content: '<svg xmlns="http://www.w3.org/2000/svg" width="40" height="20"><script>window.top.__ran = 1</script><rect width="40" height="20" fill="red"/></svg>' },
      'notes.md': { bytes: 9, version: 1, mime: 'text/markdown', content: '# Title' }, 'old.doc': { bytes: 5, version: 1, mime: 'application/msword', binary: true },
    };
    const j = window.__json, ask = window.__asked = [];
    const png = Uint8Array.from(atob('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='), (c) => c.charCodeAt(0));
    window.__route('GET', /\/runs\/1\/files$/, () => j(Object.entries(F).map(([path, { content, ...f }]) => ({ path, ...f }))));
    window.__route('GET', /\/runs\/1\/view\?limit=1$/, () => j({ run: { id: 1 }, messages: [], steps: [], links: [], memory: {}, files: Object.keys(F).map((path) => ({ path })) }));
    window.__route('GET', /\/runs\/1\/file\?path=([^&]*)/, (m) => { const p = decodeURIComponent(m[1]); return F[p] ? j({ path: p, ...F[p] }) : j({ error: 'no such file' }, 404); });
    window.__route('PUT', /\/runs\/1\/file$/, (m, o) => { const b = JSON.parse(o.body), f = F[b.path]; f.content = b.content; f.version++; return j({ path: b.path, version: f.version, bytes: b.content.length }); });
    // a workbook: 1000 rows of four columns, a merged title, a sheet of its own for a chart
    const LONG = 'long '.repeat(300);
    window.__route('GET', /\/runs\/1\/sheet\?(.*)$/, async (m) => {
      const q = new URLSearchParams(m[1]), path = q.get('path'), i = +(q.get('sheet') || 0), from = +(q.get('from') || 1);
      ask.push(`${path} ${i} ${q.get('cell') || from}`);
      if (path === 'locked.xlsx') return j({ error: 'protected by a password' }, 422);
      if (!F[path]) return j({ error: 'gone' }, 410);
      if (q.get('cell')) return j({ t: LONG });
      const v = +(q.get('v') || F[path].version), name = path === 'table.csv' ? 'table.csv' : 'Data';
      const sheets = path === 'table.csv' ? [{ name }] : [{ name }, { name: 'Notes' }, { name: 'Old', hidden: true }];
      if (i === 1) return j({ version: v, sheets, sheet: 1, from: 1, layout: { rows: 1, cols: 1, page: 200, width: 64, height: 20, charts: 2 }, cells: [[{ t: 'a note' }]], styles: {} });
      const rows = path === 'table.csv' ? F[path].content.trim().split('\n').map((l) => l.split(',').map((t) => ({ t }))) : null;
      const cells = rows || Array.from({ length: Math.min(200, 1001 - from) }, (_, k) => { const r = from + k; return r === 1 ? [{ t: `The title, v${v}`, s: '1' }] : r === 2 ? [{ t: 'n', s: '2' }, { t: 'twice', s: '2' }, { t: 'when', s: '2' }, { t: 'text', s: '2' }] : [{ t: String(r), k: 'n' }, { t: String(r * 2), k: 'n', f: `A${r}*2` }, { t: '2026-01-02', k: 'n', v: '2026-01-02 10:00:00' }, r === 3 ? { t: 'long long long…', m: true } : { t: `row ${r}` }]; });
      return j({ version: v, sheets, sheet: 0, from, ...(from === 1 ? { layout: rows ? { rows: rows.length, cols: 2, page: 200, width: 64, height: 20 } : { rows: 1000, cols: 4, page: 200, width: 64, widths: [[4, 4, 200]], height: 20, heights: [[1, 1, 40], [10, 10, 0]], freeze: [0, 2], merges: [[1, 1, 4, 1]] } } : {}), cells, styles: { 1: { b: true, z: 18 }, 2: { b: true, bg: '#1F3864', c: '#FFFFFF' } } });
    });
    window.__route('GET', /\/runs\/1\/pages\?(.*)$/, () => j({ version: 1, pages: 40, sizes: Array.from({ length: 40 }, (_, k) => (k === 1 ? [792, 612] : [612, 792])) }));
    window.__route('GET', /\/runs\/1\/page\?(.*)$/, (m) => { const q = new URLSearchParams(m[1]); ask.push(`page ${q.get('n')} ${q.get('w')}`); return +q.get('n') === 3 ? j({ error: 'this page can’t be drawn' }, 422) : new Response(png, { headers: { 'Content-Type': 'image/png' } }); });
    window.__route('GET', /\/runs\/1\/drawn\?(.*)$/, () => j({ version: 1, kind: 'docx', html: '<!doctype html><html><body><p id="p">Dear Ada</p><script>window.top.__ran = 1</script><img src="https://x.test/beacon"></body></html>' }));
    window.__downloads = [];
    window.xbin.download = (name) => { window.__downloads.push(name); };
    window.confirm = () => true;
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
const cell = (page, r, c, at = '') => page.$eval(`${at} .shc[data-r="${r}"][data-c="${c}"]`, (e) => e.textContent.trim()).catch(() => null);
const bar = (page, at = '#conv') => page.$eval(`${at} .shbar`, (e) => [...e.children].map((x) => x.textContent.trim()).join('|'));
const asked = (page) => page.evaluate(() => window.__asked.splice(0));

{ // --- a workbook in the panel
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
  ok('Shift makes a range', (await bar(page)).startsWith('A11:B12|') && (await page.$$('#conv .shc.in')).length === 4, await bar(page));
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
  await page.click('#fl-large');
  await page.waitForSelector('#preview .shc[data-r="5"]');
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
}

{ // --- the line of a workbook the agent wrote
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
}

{ // --- texts that have a view too
  const { ctx, page, errors } = await open();
  await go(page, 'table.csv');
  await page.waitForSelector('#conv .shc[data-r="2"]');
  ok('a table in a text file opens as a table, with the way to its text', (await cell(page, 2, 2)) === '2' && (await page.textContent('#fl-view')).trim() === 'Edit' && !(await page.$('#fl-save')));
  await page.click('#fl-view');
  await page.fill('#fl-body', 'a,b\n1,3\n');
  await page.click('#fl-save');
  await page.waitForFunction(() => window.__files['table.csv'].version === 2);
  await page.click('#fl-view');
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="2"][data-c="2"]')?.textContent.trim() === '3');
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
}

{ // --- a PDF, a Word document, what has no view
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
  await go(page, 'old.doc');
  await page.waitForFunction(() => /application\/msword/.test(document.querySelector('#conv .cvpad')?.textContent || ''));
  ok('a file nothing shows says its type and size', !(await page.$('#fl-large')));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

{ // --- a phone's width
  const { ctx, page, errors } = await open({ width: 390, height: 740 });
  await page.click('#head-more');
  await page.click('.rowmenu [data-action=files]');
  await page.waitForSelector(row('book.xlsx'));
  await page.click(`${row('book.xlsx')} [data-fe]`);
  await page.waitForSelector('#conv .shc[data-r="5"]');
  ok('on a phone the panel is the page: no larger view is offered, and nothing is wider than it', !(await page.isVisible('#fl-large')) && await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
}
await browser.close();
done();
