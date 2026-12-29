// sheet-rows.mjs — the rows of a sheet as they are asked for (D442,
// sheet-view.js, sheet-copy.js), a part for each way that was found wrong once:
// a copy of what isn't here yet, answers that don't come, rows and sheets
// nobody waits for any more, one version of the file and the next. How they
// look and how one gets about in them: sheet-grid.mjs.
//
//   node test/sheet-rows.mjs [part …]     (needs playwright + a chromium build)
import { ok, open, go, sheet, cell, bar, note, noted, asked, left, settle, to, write, copied, part, run } from './file-views-stub.mjs';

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
  await page.evaluate(() => { window.__slow = () => 5; });
  ok('a whole column: it takes a moment', (await copied(page)) === '' && await noted(page, /^Copying \d+%$/).then(() => true));
  await page.evaluate(() => { window.__slow = () => 0; });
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
  // what isn't shown goes along, and that is said
  await sheet(page, 'merged.xlsx', 1);
  await page.click('#conv .shc[data-r="1"][data-c="1"]'); await page.focus('#conv .shgrid');
  await page.keyboard.down('Shift'); for (const k of ['End', 'PageDown', 'ArrowDown']) await page.keyboard.press(k); await page.keyboard.up('Shift');
  const with2 = await copied(page); await noted(page, /^Copied/);
  const [, r2] = (await bar(page)).match(/^A1:L(\d+)/), all2 = r2 * 12, shown2 = (r2 - 1 - Math.max(0, Math.min(30, r2) - 19)) * 11;
  ok('hidden rows and columns are copied too, and said', with2.split('\n').length === +r2 && r2 > 30 && (await note(page)) === `Copied ${all2} cells, ${all2 - shown2} of them hidden`, `${r2}: ${await note(page)}`);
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
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('rows that don\'t come', async () => {
  const { ctx, page, errors } = await open();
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

part('rows nobody waits for', async () => {
  const { ctx, page, errors } = await open();
  await sheet(page, 'ledger.xlsx');
  // (some never come by themselves, so that how fast this runs doesn't matter)
  const never = (of) => page.evaluate((of) => { window.__slow = (q) => (of && new RegExp(of).test(q) ? 60000 : 0); }, of);
  await never(' (4801|5001|5201) ');
  const there = (r) => page.$eval('#conv .shgrid', (g, r) => { g.scrollTop = 22 * r; }, r), is = (r) => page.waitForFunction((r) => document.querySelector(`#conv .shc[data-r="${r}"][data-c="2"]`)?.textContent === String(r * 2 + 0.1), r);
  await there(5000); await page.waitForFunction(() => window.__asked.includes('ledger.xlsx 0 5001')); await page.waitForTimeout(80);
  await asked(page);
  await there(20000); await is(20003);
  const went = await left(page), then = await asked(page);
  ok('rows that went by before they came are given up, so that those in sight are read first', went.includes('ledger.xlsx 0 5001 v1') && !went.some((q) => / 20001 /.test(q)) && then.every((q) => / (19801|20001|20201)$/.test(q)), `${went.join('; ')} | ${then.join('; ')}`);
  ok('…that is no failure, and nothing is said', (await note(page)) === '');
  await never(''); await there(5000); await is(5003);
  ok('…back there they are asked for once more', (await asked(page)).includes('ledger.xlsx 0 5001'));
  // (those that come next are asked for before they are in sight)
  await never(' 201 '); await sheet(page, 'ledger.xlsx'); await asked(page); await left(page);
  for (const r of [120, 121, 122, 123, 124, 125]) { await there(r); await page.waitForTimeout(30); }
  const next = (await asked(page)).filter((q) => / 201$/.test(q)).length;
  ok('…the next ones once, however long they take', next === 1 && (await left(page)).length === 0, String(next));
  await never(''); await there(5000); await is(5003);
  // a range is copied whole, whatever one looks at meanwhile
  await page.evaluate(() => { window.__copies = []; window.xbin.copy = async ({ text }) => { window.__copies.push(text); return true; }; });
  await page.click('#conv .shc[data-r="5003"][data-c="2"]'); await there(6000); await is(6003); await page.click('#conv .shc[data-r="6003"][data-c="2"]', { modifiers: ['Shift'] });
  await left(page); await copied(page); await there(12000); await noted(page, /^Copied/);
  ok('…a copy that runs isn\'t given up with the rows that go by', (await page.evaluate(() => window.__copies[0].split('\n').length)) === 1001 && (await note(page)) === 'Copied 1,001 cells', await note(page));
  // another sheet
  await sheet(page, 'merged.xlsx'); await left(page); await never('^merged.xlsx 1 ');
  await page.click('#conv .shtab[data-sheet="1"]'); await page.waitForFunction(() => window.__asked.includes('merged.xlsx 1 1')); await page.click('#conv .shtab[data-sheet="2"]');
  await page.waitForFunction(() => document.querySelector('#conv .shtab[data-sheet="2"]')?.ariaSelected === 'true' && document.querySelector('#conv .shgrid:not(.shghost)'));
  await never(''); await page.click('#conv .shtab[data-sheet="1"]'); await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="2"][data-c="2"]')?.textContent === 'over a hidden column');
  ok('a sheet that was left before it came is given up too; it comes when one is back', (await left(page)).join() === 'merged.xlsx 1 1 v1' && !(await page.$('#conv .shsay')));
  await sheet(page, 'merged.xlsx', 2); await never('^merged.xlsx (1 1|2 5001) '); await left(page);
  await page.$eval('#conv .shgrid', (g) => { g.scrollTop = 22 * 5010; }); await page.waitForFunction(() => window.__asked.includes('merged.xlsx 2 5001'));
  await page.click('#conv .shtab[data-sheet="1"]'); const rows = await left(page); await page.waitForFunction(() => window.__asked.filter((q) => q === 'merged.xlsx 1 1').length > 2); await page.click('#conv .shtab[data-sheet="0"]');
  ok('…the rows of the one that was left as well, and it itself for one that is here', rows.join() === 'merged.xlsx 2 5001 v1' && (await left(page)).join() === 'merged.xlsx 1 1 v1', rows.join());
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
  await page.keyboard.press('ArrowLeft'); // (what is said of the copy is over)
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
  // (it takes longer than until the newer one is asked for once more)
  await write(page, 'book.xlsx', 2);
  await sheet(page, 'book.xlsx');
  await page.evaluate(() => { window.__fail = (q) => (/book.xlsx .* v3/.test(q) ? { status: 502 } : null); window.__slow = (q) => (/book.xlsx 1 .* v2/.test(q) ? 1700 : 0); });
  await write(page, 'book.xlsx', 3);
  await noted(page, /newer/);
  await page.click('#conv .shtab[data-sheet="1"]');
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="1"][data-c="1"]')?.textContent === 'a note', null, { timeout: 3000 }).catch(() => {});
  ok('…as is one that takes its time, however often the newer version is asked for meanwhile', (await cell(page, 1, 1)) === 'a note' && /newer/.test(await note(page)), await note(page));
  await write(page, 'book.xlsx', 2);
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
  await page.$eval('#preview .shgrid', (g) => { g.scrollTop = 22 * 20000; });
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

await run();
