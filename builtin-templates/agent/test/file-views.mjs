// file-views.mjs — a session file looked at as what it is (D442,
// file-view.js): in the panel This conversation and, large, in the pane
// beside the chat. A workbook as its sheets (sheet-view.js): only the rows
// near are asked for, the arrows, a range and its copy, a cell's whole text,
// the other sheets, the place kept when the file changes; a table in a text
// file beside its text; a PDF's pages as they come near (pages-view.js); a
// Word document in a frame that runs nothing; a drawing, a sound; what can't
// be shown, said. The line of a workbook the agent wrote, the pane, a phone,
// the keyboard alone. The grid itself: sheet-grid.mjs.
//
//   node test/file-views.mjs [part …]     (needs playwright + a chromium build)
import { ok, open, row, files, go, sheet, cell, bar, asked, left, write, again, part, run } from './file-views-stub.mjs';

part('panel', async () => { // --- a workbook in the panel
  const { ctx, page, errors } = await open();
  await files(page);
  const icon = (p) => page.$eval(`${row(p)} .fopen bx-icon`, (e) => e.getAttribute('name'));
  ok('its icon says what a file is', (await Promise.all(['book.xlsx', 'table.csv', 'paper.pdf', 'mark.svg', 'old.doc', 'pack.zip'].map(icon))).join() === 'grid,grid,doc,photo,doc,file', await icon('book.xlsx'));
  // (a bare triangle in that column is a directory that is closed)
  const framed = (at) => page.$eval(at, (e) => `${e.getAttribute('name')} ${getComputedStyle(e).boxShadow !== 'none'} ${e.offsetWidth + parseFloat(getComputedStyle(e).marginLeft) * 2}`);
  const play = [await framed(`${row('call.mp3')} .fopen bx-icon`), await framed(`${row('paper.pdf')} .fopen bx-icon`)];
  await go(page, 'call.mp3'); await page.waitForSelector('#conv .fvw audio'); await page.click('#fl-large'); await page.waitForSelector('#preview audio'); play.push(await framed('#prev-icon'));
  await page.click('#prev-close'); await asked(page); play.push((await framed('#prev-icon')).split(' ')[1]); // (the pane is a report's again)
  ok('…a sound\'s and a film\'s is the play mark in a frame, in the pane\'s head too', play.join() === 'play true 16,doc false 16,play true 16,false', play.join());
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
  await page.click('#fl-view');
  await page.fill('#fl-body', 'a,b\n1,5\n');
  await page.evaluate(() => { Object.assign(window.__files['table.csv'], { content: 'a,b\n1,9\n', version: 4, was: { 3: 'a,b\n1,4\n' } }); });
  await again(page);
  await page.waitForFunction(() => document.querySelector('#fl-body')?.value.includes('1,5'));
  await page.click('#fl-view');
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="2"][data-c="2"]')?.textContent.trim() === '9', null, { timeout: 2000 }).catch(() => {});
  ok('…written by the agent while one types: the table is the one there is now, and what is typed isn\'t lost', (await cell(page, 2, 2)) === '9' && (await page.textContent('#fl-draft')) === 'Not saved' && (await page.click('#fl-view'), await page.inputValue('#fl-body')) === 'a,b\n1,5\n', await cell(page, 2, 2));
  await page.evaluate(() => window.__route('PUT', /\/runs\/1\/file$/, () => window.__json({ error: 'version conflict: you edited v3 but the file is now v4' }, 409)));
  await page.click('#fl-save');
  await page.waitForSelector('#fl-theirs');
  const high = await page.evaluate(() => ['#fl-theirs', '#fl-save'].map((q) => document.querySelector(q).offsetHeight));
  ok('…saved then: why not, and the way on in a button of one line', /^Version conflict/.test(await page.textContent('#fl-err')) && high[0] === high[1], high.join());
  await page.click('#fl-theirs');
  await page.waitForFunction(() => document.querySelector('#fl-body').value === 'a,b\n1,9\n');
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
  // what isn't drawn in a picture is paper, whatever the page's own colour is; and a dark sheet where it would be lost on that
  const paper = async (p, at) => { await go(page, p); await page.waitForFunction((at) => document.querySelector(at)?.naturalWidth, at); return page.$eval(at, (e) => getComputedStyle(e).backgroundColor); };
  const of = [await paper('mark.svg', '#conv .fvpic img'), await paper('logo.png', '#fl-img'), await paper('white.svg', '#conv .fvpic img'), await paper('pale.png', '#fl-img')];
  ok('behind a picture without a ground of its own is white paper; behind a white logo a dark sheet', of.join(' ') === 'rgb(255, 255, 255) rgb(255, 255, 255) rgb(31, 32, 40) rgb(31, 32, 40)', of.join(' '));
  await go(page, 'broken.svg'); await page.waitForSelector('#conv .shsay');
  ok('…one with a mistake in it is damaged: it isn\'t the browser', (await page.textContent('#conv .shsay')).trim() === 'Damaged: it can’t be drawn', await page.textContent('#conv .shsay'));
  const says = async (p) => { await go(page, p); await page.waitForFunction(() => document.querySelector('#conv :is(.shsay, .fprev)')?.textContent.trim(), null, { timeout: 2000 }).catch(() => {}); return page.$eval('#conv :is(.shsay, .fprev)', (e) => e.textContent.trim()).catch(() => 'nothing'); };
  const none = [await says('bad.png'), await says('zero.png'), await says('zero.mp3')];
  ok('…a picture that is none says so in its box, one of no bytes at all is empty, as is a sound', none.join() === 'Damaged: it can’t be drawn,Empty,Empty', none.join());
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
  await page.evaluate(() => { document.documentElement.style.cssText = '--bx-bg: #0B0C12; --bx-muted: rgb(163 166 182)'; });
  await go(page, 'letter.docx');
  await page.waitForSelector('#conv .fvw iframe');
  ok('…on a desk of this page\'s own colour', (await page.$eval('#conv .fvw iframe', (e) => e.srcdoc)).includes('<style>:root{--desk:#0B0C12;--desk-ink:rgb(163 166 182)}</style>'));
  await page.evaluate(() => { document.documentElement.style.setProperty('--bx-muted', '</style><b>'); }); await go(page, 'letter.docx'); await page.waitForSelector('#conv .fvw iframe');
  ok('…which can say nothing but a colour', (await page.$eval('#conv .fvw iframe', (e) => e.srcdoc)).includes('<style>:root{--desk:#0B0C12}</style>'));
  const fr = await page.$eval('#conv .fvw iframe', (e) => ({ box: e.getAttribute('sandbox'), src: e.srcdoc.slice(0, 120) }));
  ok('a Word document is a page in a frame that may do nothing', fr.box === '' && fr.src.startsWith('<!doctype html><meta http-equiv="Content-Security-Policy" content="default-src \'none\''), JSON.stringify(fr));
  ok('…it is read', (await page.frameLocator('#conv .fvw iframe').locator('#p').textContent()) === 'Dear Ada');
  await page.waitForTimeout(100);
  ok('…nothing in it ran, nothing was fetched', !(await page.evaluate(() => window.__ran)) && out.length === 0, out.join());
  // written again while one looks at it: what one sees is a page that is there, never an empty frame
  await page.evaluate(() => { document.addEventListener('load', (e) => { if (e.target.tagName === 'IFRAME') { e.target.__there = true; window.__loads = (window.__loads || 0) + 1; } }, true); document.querySelector('#conv iframe').__there = true; window.__blank = 0; const f = () => { const e = [...document.querySelectorAll('#conv iframe')].find((x) => x.checkVisibility({ visibilityProperty: true })); if (e && !e.__there) window.__blank++; requestAnimationFrame(f); }; f(); window.__files['letter.docx'].version = 2; });
  await page.click('#conv .cvtab[data-conv=memory]'); await page.click('#conv .cvtab[data-conv=files]');
  await page.waitForFunction(() => { const e = document.querySelectorAll('#conv iframe'); return e.length === 1 && e[0].srcdoc.includes('v2'); });
  ok('…one that is written again takes the old one\'s place once it is loaded', (await page.evaluate(() => window.__blank)) === 0, String(await page.evaluate(() => window.__blank)));
  // large, where one was in it
  const inIt = (at) => page.frameLocator(`${at} .fvw iframe`).locator('html');
  const there = [];
  for (const width of [1300, 860]) { // (beside the chat; over it, where the panel goes for it)
    await page.setViewportSize({ width, height: 800 }); await go(page, 'letter.docx'); await page.waitForSelector('#conv .fvw iframe'); await page.waitForTimeout(150);
    await inIt('#conv').evaluate((e) => { e.scrollTop = 1200; }); await page.evaluate(() => { window.__loads = 0; });
    await page.click('#fl-large'); await page.waitForSelector('#preview .fvw iframe'); await page.waitForTimeout(100);
    there.push(`${(await inIt('#preview').evaluate((e) => e.scrollTop)) > 1000} ${await page.evaluate(() => window.__loads)}`); await page.click('#prev-close');
  }
  await page.setViewportSize({ width: 1300, height: 800 });
  ok('…large it is at the same place, where the browser can move it', !(await page.evaluate(() => 'moveBefore' in Element.prototype)) || there.join() === 'true 0,true 0', there.join());
  await go(page, 'paper.pdf');
  await page.waitForFunction(() => document.querySelector('#conv .pg[data-page="1"] img')?.complete);
  await page.click('#fl-large');
  await page.waitForFunction(() => document.querySelector('#preview .pg[data-page="1"]')?.offsetWidth > 500);
  ok('a PDF shown large before it was scrolled is at its very beginning', (await page.$eval('#preview .pgs', (e) => e.scrollTop)) === 0, String(await page.$eval('#preview .pgs', (e) => e.scrollTop)));
  await page.click('#prev-close');
  // a scan of several pages is pages as well
  await asked(page);
  await go(page, 'scan.tif');
  await page.waitForFunction(() => document.querySelector('#conv .pg[data-page="1"] img')?.complete);
  const count = (await page.textContent('#conv .pgn')).trim();
  await page.$eval('#conv .pgs', (e) => { e.scrollTop = e.scrollHeight; });
  await page.waitForFunction(() => [...document.querySelectorAll('#conv .pg img')].filter((i) => i.complete).length === 3);
  const wide = await page.$$eval('#conv .pg', (e) => e.map((x) => x.offsetWidth)), of = await asked(page);
  ok('a scan is its pages, the first of them and those after it; a slip of paper isn\'t blown up', of[0] === 'pages scan.tif v3' && of.filter((x) => /^page /.test(x)).length === 3 && count === '1 / 3' && wide[0] === wide[1] && wide[2] < wide[0] / 1.5, `${of.join()} ${wide.join()}`);
  await page.evaluate(() => { window.__fail = (q) => (/^pages scan/.test(q) ? { status: 503, error: 'other documents are being read: try again' } : null); });
  await go(page, 'scan.tif'); await page.waitForSelector('#conv .shsay');
  ok('…one that can\'t be read just now isn\'t one of another kind', (await page.textContent('#conv .shsay span')) === 'Other documents are being read' && !(await asked(page)).some((q) => /^raw/.test(q)));
  await page.evaluate(() => { window.__fail = () => null; }); await files(page); await asked(page);
  await go(page, 'odd.tif');
  await page.waitForFunction(() => /This kind of TIFF can’t be shown/.test(document.querySelector('#conv .pgv')?.textContent || ''));
  ok('…of a kind that isn’t read there the file itself is tried; what this browser can’t show is said, and can be downloaded', (await asked(page)).join() === 'pages odd.tif v3,raw odd.tif v3' && !(await page.$('#conv [data-way]')) && !!(await page.$('#fl-dl')));
  // (Safari does show it: here a picture this browser knows stands in for one)
  await page.evaluate(() => { window.__route('GET', /\/runs\/1\/raw\?path=odd/, () => fetch('data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==')); });
  await go(page, 'odd.tif');
  await page.waitForFunction(() => document.querySelector('#conv .pgs > img')?.naturalWidth === 1);
  ok('…and what it can is shown', !(await page.$('#conv .shsay')));
  await go(page, 'pack.zip');
  await page.waitForFunction(() => /application\/zip/.test(document.querySelector('#conv .cvpad')?.textContent || ''));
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
  await page.focus(`${row('pack.zip')} [data-fe]`); await page.keyboard.press('Enter');
  ok('a file without a view: on the way back', (await on()) === 'fl-back', await on());
  const taken = []; for (const p of ['mark.svg', 'call.mp3']) { await files(page); await page.focus(`${row(p)} [data-fe]`); await page.keyboard.press('Enter'); await page.waitForSelector('#conv .fvw[aria-busy=false]'); await page.waitForTimeout(30); taken.push(await on()); }
  ok('…one that takes them once it is there has them then', taken.join() === 'fvpic,AUDIO', taken.join());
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
  const lies = (width) => page.setViewportSize({ width, height: 800 }).then(() => page.waitForTimeout(60)).then(() => page.evaluate(() => { const [s, b, n, v] = ['.pgsays', '.pgsays button', '.pgn[data-n]', '.pgv'].map((q) => document.querySelector(`#conv ${q}`).getBoundingClientRect()), l = document.querySelector('#fl-dl').getBoundingClientRect(); return `${s.left >= v.left && s.right <= v.right} ${s.bottom <= n.top || s.right <= n.left} ${b.height <= l.height + 2} ${s.height < 80}`; }));
  const lie = [await lies(950), await lies(1300)];
  ok('…all of it to be read, over the count of the pages, in a narrow panel too', lie.every((l) => l === 'true true true true'), lie.join('; '));
  await page.evaluate(() => { window.__fail = () => null; });
  // pages that went by before they were drawn
  await page.evaluate(() => { window.__slow = (q) => (/^page (19|20|21) /.test(q) ? 60000 : 0); });
  const see = (n) => page.$eval(`#conv .pg[data-page="${n}"]`, (e) => { e.parentElement.scrollTop = e.offsetTop; });
  await left(page); await asked(page);
  await see(20); await page.waitForFunction(() => window.__asked.some((q) => q.startsWith('page 20 ')));
  await see(33); await page.waitForFunction(() => document.querySelector('#conv .pg[data-page="33"] img'));
  const went = await left(page);
  ok('a page that went by before it was drawn is given up, and those in sight come at once', went.includes('page 20 v3') && !went.some((q) => /page 3\d/.test(q)) && !(await page.$('#conv .pg:is([data-page="19"], [data-page="20"]) .pgw')), went.join());
  await page.evaluate(() => { window.__slow = () => 0; });
  await see(20); await page.waitForFunction(() => document.querySelector('#conv .pg[data-page="20"] img'));
  ok('…it comes when one is back', true);
  // wide, low pages: several are whole in sight at the end
  await page.evaluate(() => { window.__wide = true; });
  await write(page, 'paper.pdf', 4);
  await page.waitForFunction(() => document.querySelector('#conv .pg[data-page="4"]').offsetHeight < 200);
  await page.$eval('#conv .pgs', (e) => { e.scrollTop = e.scrollHeight; });
  await page.waitForFunction(() => document.querySelector('#conv .pgn[data-n]').textContent.trim() === '40 / 40');
  ok('at the very end it is the last page, however many are in sight', true);
  // (of a very long one the answer has the sizes of the first pages; one that isn't right may say that it has millions)
  const many = async (n, v) => { await page.evaluate((n) => { window.__pages = n; }, n); await write(page, 'paper.pdf', v); await page.waitForFunction((n) => document.querySelector('#conv .pgn[data-n]')?.textContent.trim().endsWith(`/ ${n}`), n, { timeout: 4000 }).catch(() => {}); return page.evaluate(() => { const e = document.querySelectorAll('#conv .pg'); return `${e.length} ${e[e.length - 1].offsetHeight === e[39].offsetHeight} ${document.querySelector('#conv .pgn[data-n]').textContent.trim().split(' ').at(-1)}`; }); };
  const long = [await many(60, 5), await many(5e6, 6)];
  ok('all pages of a long one are there, those whose size isn\'t said as large as the last that is', long.join('; ') === '60 true 60; 10000 true 5000000', long.join('; '));
  await many(40, 7);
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

await run();
