// conv-files.mjs — going through a conversation's files (conv-files.js, D442):
// one after the other, with what the one before still asked for given up, and
// back in the list where one was; what doesn't come; a text beside its view;
// where the keys are; what a head says of a file far down in its directories;
// the large view in a low tile. What is in the files: file-views.mjs; the panel
// around them, saving, zips: panel.mjs.
//
//   node test/conv-files.mjs [part …]     (needs playwright + a chromium build)
import { ok, open, row, files, go, bar, asked, left, write, again, part, run } from './file-views-stub.mjs';

part('one after the other', async () => {
  const { ctx, page, errors } = await open();
  await files(page);
  await page.evaluate(() => { window.__slow = (q) => (/^numbers/.test(q) ? 0 : 60000); });
  for (const p of ['book.xlsx', 'paper.pdf', 'letter.docx', 'scan.tif', 'mark.svg', 'notes.md', 'call.mp3', 'ledger.xlsx', 'numbers.xlsx']) { await go(page, p); await page.waitForTimeout(40); }
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="2"][data-c="1"]')?.textContent.trim() === '12.5');
  const of = await left(page);
  // (the list is read with each: an answer that comes after that to a later question isn't taken)
  await files(page); const size = () => page.textContent(`${row('tall.xlsx')} .fsz`);
  await page.evaluate(() => { let n = 0; window.__route('GET', /\/runs\/1\/files$/, async () => { const all = Object.entries(window.__files).map(([path, { content, ...f }]) => ({ path, ...f })), first = !n++; if (first) await new Promise((ok) => setTimeout(ok, 400)); return window.__json(all); }); });
  await go(page, 'numbers.xlsx'); await page.evaluate(() => { window.__files['tall.xlsx'] = { ...window.__files['tall.xlsx'], bytes: 12000 }; }); await go(page, 'numbers.xlsx'); await files(page);
  await page.waitForFunction((at) => /12 KB/.test(document.querySelector(at).textContent), `${row('tall.xlsx')} .fsz`, { timeout: 1000 }).catch(() => {}); const soon = await size(); await page.waitForTimeout(500);
  ok('the list is the newest there is, in whatever order the answers come', soon === '12 KB' && (await size()) === soon, `${soon} then ${await size()}`);
  await go(page, 'numbers.xlsx');
  ok('files that were clicked through are given up: the backend reads none of them for nobody', of.join('; ') === 'book.xlsx 0 1 v1; pages v1; drawn; pages scan.tif v3; file mark.svg; file notes.md; raw call.mp3 v1; ledger.xlsx 0 1 v1', of.join('; '));
  ok('…and of that nothing is said: the last one is there', !(await page.$('#conv .shsay')) && (await page.textContent('#fl-name')).includes('numbers.xlsx'));
  // written by somebody else, of whom the page isn't told: it is the one there is now all the same
  await page.evaluate(() => { window.__slow = () => 0; window.__files['ledger.xlsx'].version = 2; });
  await go(page, 'ledger.xlsx');
  ok('a file that was written since the list was read is opened as it is now', await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="2"][data-c="2"]')?.textContent.trim() === '4.2', null, { timeout: 1500 }).then(() => true, () => false));
  await files(page); await page.evaluate(() => { window.__files['ledger.xlsx'].version = 3; });
  await page.click(`${row('ledger.xlsx')} [data-fm]`); await page.click('.rowmenu [data-action=large]');
  ok('…large, by its menu, it is said that there is a newer one', await page.waitForFunction(() => document.getElementById('prev-warn-t').textContent === 'v3 is newer', null, { timeout: 1500 }).then(() => true, () => false), await page.textContent('#prev-warn-t'));
  await page.click('#prev-close');
  await page.evaluate(() => { window.__slow = () => 60000; });
  await left(page); await asked(page);
  // large, and closed while it loads
  await files(page);
  await page.click(`${row('tall.xlsx')} [data-fm]`); await page.click('.rowmenu [data-action=large]');
  await page.waitForFunction(() => window.__asked.includes('tall.xlsx 0 1'));
  await page.click('#prev-close');
  ok('…nor is a large one waited for once it is closed', (await left(page)).join() === 'tall.xlsx 0 1 v1');
  await asked(page);
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('back in the list', async () => {
  const { ctx, page, errors } = await open({ width: 1300, height: 420 });
  await files(page);
  const at = () => page.evaluate(() => { const b = document.querySelector('#conv .cvbd'), a = document.activeElement.closest?.('.frow'), r = a?.getBoundingClientRect(), v = b.getBoundingClientRect(); return `${Math.round(b.scrollTop)} ${a ? a.dataset.path : document.activeElement.className.split(' ')[0]} ${r ? r.top >= v.top - 1 && r.bottom <= v.bottom + 1 : ''}`; });
  await page.$eval('#conv .cvbd', (e) => { e.scrollTop = 200; });
  const p = await page.evaluate(() => { const v = document.querySelector('#conv .cvbd').getBoundingClientRect(); return [...document.querySelectorAll('#conv .frow')].filter((e) => { const r = e.getBoundingClientRect(); return r.top > v.top && r.bottom < v.bottom && /xlsx$/.test(e.dataset.path) && e.dataset.path !== 'locked.xlsx'; })[1].dataset.path; });
  await page.focus(`${row(p)} [data-fe]`); await page.keyboard.press('Enter'); await page.waitForSelector('#conv .shgrid:not(.shghost)');
  await page.click('#fl-back');
  const back = await at();
  await page.click(`${row(p)} [data-fe]`); await page.waitForSelector('#conv .shgrid:not(.shghost)'); await page.click('#fl-large'); await page.waitForSelector('#preview .shc');
  const large = await page.$eval('#conv .cvbd', (e) => e.scrollTop);
  await page.focus('#preview .shgrid'); await page.keyboard.press('Escape');
  ok('back from a file the list is where it was, with the keys on that file; beside the large view and after it, too', back === `200 ${p} true` && large === 200 && (await at()) === back, `${back}; ${large}; ${await at()}`);
  await page.click('#conv .cvtab[data-conv=memory]'); await page.click('#conv .cvtab[data-conv=files]');
  const other = await page.$eval('#conv .cvbd', (e) => e.scrollTop);
  await page.click('#conv-close'); await page.click('#top [data-key=files]');
  ok('…and after the other tab, and when the panel is opened again', other === 200 && (await page.$eval('#conv .cvbd', (e) => e.scrollTop)) === 200, String(other));
  // (clicked while it still goes on: the page hasn't been told yet that it was scrolled)
  await page.evaluate((p) => { document.querySelector('#conv .cvbd').scrollTop = 160; document.querySelector(`#conv .frow[data-path="${p}"] [data-fe]`).click(); }, p);
  await page.waitForSelector('#conv .shgrid:not(.shghost)'); await page.click('#fl-back');
  ok('…and when a file is opened while the list still scrolls', (await page.$eval('#conv .cvbd', (e) => e.scrollTop)) === 160, String(await page.$eval('#conv .cvbd', (e) => e.scrollTop)));
  await page.$eval('#conv .cvbd', (e) => { e.scrollTop = 200; });
  // one that is deleted, from its head and from its menu: the keys go on in the list, on what is seen of it
  const on = () => page.evaluate(() => { const b = document.querySelector('#conv .cvbd').getBoundingClientRect(), r = document.activeElement.closest('.frow')?.getBoundingClientRect(); return !!r && r.top >= b.top - 1 && r.bottom <= b.bottom + 1; });
  await page.evaluate(() => { window.__route('DELETE', /\/runs\/1\/file\?path=(.*)$/, (m) => { delete window.__files[decodeURIComponent(m[1])]; return window.__json({}); }); });
  const [a, b] = await page.evaluate(() => { const v = document.querySelector('#conv .cvbd').getBoundingClientRect(); return [...document.querySelectorAll('#conv .frow')].filter((e) => { const r = e.getBoundingClientRect(); return r.top > v.top + 30 && r.bottom < v.bottom; }).slice(1, 3).map((e) => e.dataset.path); });
  await page.focus(`${row(a)} [data-fe]`); await page.keyboard.press('Enter'); await page.waitForSelector('#fl-del'); await page.focus('#fl-del'); await page.keyboard.press('Enter'); await page.waitForFunction((p) => document.querySelector('#conv .frow') && !document.querySelector(`#conv .frow[data-path="${p}"]`), a);
  const fromHead = await on();
  await page.focus(`${row(b)} [data-fm]`); await page.keyboard.press('Enter'); await page.focus('.rowmenu [data-action=delete]'); await page.keyboard.press('Enter'); await page.waitForFunction((p) => !document.querySelector(`#conv .frow[data-path="${p}"]`), b);
  ok('…and when one is deleted they go on in the list, on a row that is seen', fromHead && await page.waitForFunction(() => document.activeElement.closest('.frow'), null, { timeout: 1000 }).then(on, () => false), `${a}: ${fromHead}; ${b}`);
  // over the chat, where the panel goes when a file is shown large
  await page.setViewportSize({ width: 860, height: 420 });
  await page.click(`${row(p)} [data-fe]`); await page.waitForSelector('#conv .shgrid:not(.shghost)'); await page.click('#fl-large'); await page.waitForSelector('#preview .shc'); await page.focus('#preview .shgrid'); await page.keyboard.press('Escape');
  ok('…where the panel had to go for it, the keys are on what opens it', await page.$eval('#conv', (e) => e.hidden) && (await page.evaluate(() => document.activeElement.dataset.key)) === 'files' && (await page.keyboard.press('Enter'), await page.$eval('#conv .cvbd', (e) => e.scrollTop)) > 0);
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('back in a file', async () => {
  const { ctx, page, errors } = await open({ width: 1300, height: 420 });
  await page.evaluate(() => { window.__files['notes.md'].content = Array.from({ length: 300 }, (_, i) => `line ${i}`).join('\n\n'); });
  const memory = async () => { await page.click('#conv .cvtab[data-conv=memory]'); await page.waitForSelector('#conv .cvbd[data-conv=memory]'); await page.click('#conv .cvtab[data-conv=files]'); await page.waitForTimeout(60); };
  const again = async () => { await page.click('#conv-close'); await page.click('#top [data-key=files]'); await page.waitForTimeout(60); };
  const text = () => page.$eval('#fl-body', (e) => [Math.round(e.scrollTop), e.selectionStart, e.selectionEnd].join()), prose = () => page.$eval('#conv .fvmd', (e) => Math.round(e.scrollTop));
  await go(page, 'notes.md'); await page.waitForSelector('#fl-body');
  await page.$eval('#fl-body', (e) => { e.focus(); e.setSelectionRange(1000, 1004); e.scrollTop = 1500; });
  const got = []; for (const f of [memory, again]) { await f(); got.push(await text()); }
  await page.click('#fl-view'); await page.waitForSelector('#conv .fvmd'); await page.$eval('#conv .fvmd', (e) => { e.scrollTop = 300; }); await page.waitForTimeout(60);
  const seen = []; for (const f of [memory, again]) { await f(); seen.push(await prose()); }
  await page.click('#fl-view'); got.push(await text()); await page.click('#fl-view'); await page.waitForSelector('#conv .fvmd'); await page.waitForTimeout(60); seen.push(await prose());
  ok('a text is where one was in it, after its view, the memory and when the panel was closed', got.every((g) => g === '1500,1000,1004') && seen.every((y) => y === 300), `${got.join(' ')}; ${seen.join()}`);
  // what is typed can be undone, a document's page isn't loaded again
  await page.click('#fl-view'); await page.focus('#fl-body'); await page.keyboard.type('typed'); await memory(); await page.focus('#fl-body'); await page.keyboard.press('Control+z');
  ok('…what was typed can be undone after a look at the memory', !(await page.inputValue('#fl-body')).includes('typed'));
  await go(page, 'letter.docx'); await page.waitForSelector('#conv .fvw iframe'); await page.waitForTimeout(60);
  await page.evaluate(() => { window.__loads = 0; document.querySelector('#conv .fvw iframe').addEventListener('load', () => window.__loads++); });
  await memory();
  ok('…a document isn\'t loaded again', (await page.evaluate(() => window.__loads)) === 0);
  // another file isn't where that one was
  await go(page, 'notes.md'); await page.waitForSelector('#fl-body');
  ok('…a file opened anew is at its beginning', (await text()).startsWith('0,'), await text());
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('heads and menus', async () => {
  const { ctx, page, errors } = await open();
  const deep = 'exports/a-directory-with-a-rather-long-name/bank-statement.csv';
  await page.evaluate((p) => { window.__files[p] = { ...window.__files['table.csv'] }; }, deep);
  await go(page, deep); await page.waitForSelector('#conv .shc[data-r="2"]');
  const head = (at) => page.$eval(at, (e) => { const [n, d] = ['.fn', '.fdir'].map((q) => e.querySelector(q)), a = n.getBoundingClientRect(), b = d.getBoundingClientRect(); return `${e.textContent} | ${n.textContent} ${n.scrollWidth <= n.clientWidth ? 'whole' : 'cut'}, then ${a.right <= b.left ? d.scrollWidth <= d.clientWidth ? 'all of' : 'some of' : 'NOT'} the directory`; });
  const inPanel = await head('#fl-name');
  await page.setViewportSize({ width: 1000, height: 800 }); const narrow = await page.$eval('#fl-name .fn', (e) => e.getBoundingClientRect().width > 60);
  await page.setViewportSize({ width: 1300, height: 800 });
  await page.click('#fl-large'); await page.waitForSelector('#preview .shc');
  await page.addStyleTag({ content: '#preview { width: 460px; }' });
  const inPane = await head('#prev-path');
  ok('a head says a file\'s own name first, and cuts its directory', [inPanel, inPane].every((h) => h === `${deep} | bank-statement.csv whole, then some of the directory`) && narrow, `${inPanel}; ${inPane}`);
  await page.click('#prev-close');
  const menu = async (p) => { await page.click(`${row(p)} [data-fm]`); return page.$$eval('.rowmenu .mi', (e) => e.map((x) => x.textContent.trim()).join()); };
  const csv = await menu('table.csv');
  await page.click('.rowmenu [data-action=edit]'); await page.waitForSelector('#fl-body');
  const text = await page.inputValue('#fl-body'), keys = await page.evaluate(() => [document.activeElement.id, document.activeElement.selectionStart].join());
  await files(page);
  const md = await menu('notes.md'); await page.keyboard.press('Escape'); const book = await menu('book.xlsx'); await page.keyboard.press('Escape');
  const svg = await menu('mark.svg'); await page.click('.rowmenu [data-action=open]'); await page.waitForSelector('#conv .fvpic img');
  ok('Edit in a table\'s menu opens its text, to be typed in; Open its view', csv === 'Open,Edit,Show large,Download,Delete' && svg === csv && text === 'a,b\n1,2\n' && keys === 'fl-body,0', `${csv}; ${keys}`);
  ok('…a text that opens as one has Edit alone, a workbook Open', md === 'Edit,Show large,Download,Delete' && book === 'Open,Show large,Download,Delete', `${md}; ${book}`);
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('a low tile', async () => {
  const { ctx, page, errors } = await open({ width: 566, height: 316 }); // (as the shell opens one)
  await go(page, 'book.xlsx'); await page.waitForSelector('#conv .shc');
  const high = (at) => page.$eval(`${at} .shgrid`, (e) => e.clientHeight), was = await high('#conv');
  await page.click('#fl-large'); await page.waitForSelector('#preview .shc');
  const large = await high('#preview'), box = await page.isVisible('#msg');
  await page.setViewportSize({ width: 566, height: 700 }); const tall = await page.isVisible('#msg');
  await page.focus('#msg'); await page.setViewportSize({ width: 566, height: 316 }); const typing = await page.isVisible('#msg');
  await page.click('#prev-close');
  await page.evaluate(() => { window.__files['r.html'] = { bytes: 9, version: 1, mime: 'text/html', content: '<p>a report</p>' }; }); await files(page); await again(page); await page.click(`${row('r.html')} [data-fm]`); await page.click('.rowmenu [data-action=render]'); await page.waitForSelector('#prevframe:not([hidden])'); await page.click('#prev-max');
  ok('…of a report it stays: one looks at it and asks for a change', await page.isVisible('#msg'));
  await page.click('#prev-close');
  ok('in a low tile large is larger: the message box makes room, but while somebody writes in it', large > was + 20 && !box && tall && typing && await page.isVisible('#msg'), `${was} then ${large}; ${[box, tall, typing].join()}`);
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('what doesn\'t come', async () => {
  const { ctx, page, errors } = await open();
  await files(page);
  const saysOf = (page) => page.$$eval('#conv .shsay > *', (e) => e.map((x) => x.textContent.trim()).join(' | ')), says = () => saysOf(page);
  // away, nothing is answered; then back again, with nobody pressing anything (each in a page of its own: it takes a moment)
  const said = {}, lines = {}, there = { 'letter.docx': '.fvw iframe', 'call.mp3': '.fvw audio', 'table.csv': '.shc[data-r="2"]', 'mark.svg': '.fvpic img', 'notes.md': '#fl-body' };
  await Promise.all(Object.entries(there).map(async ([p, at]) => {
    const { ctx, page } = await open();
    await files(page); await page.evaluate(() => { window.__fail = () => 'net'; });
    await go(page, p); await page.waitForSelector('#conv .shsay [data-way=again]');
    said[p] = await saysOf(page);
    lines[p] = await page.$eval('#conv .shsay', (e) => { let n = 0; for (let x = e; !x.matches('.cvbd'); x = x.parentElement) n += parseFloat(getComputedStyle(x).borderTopWidth); return n; });
    await page.evaluate(() => { window.__fail = () => null; });
    await page.waitForSelector(`#conv ${at}`, { timeout: 4000 }).catch(() => { said[p] += ' (for good)'; });
    await ctx.close();
  }));
  ok('whatever it is, a file that didn\'t come says why, and comes by itself once it can', Object.values(said).every((s) => s === 'No connection | Try again'), JSON.stringify(said));
  ok('…under one line, not two', Object.values(lines).every((n) => n === 1), JSON.stringify(lines));
  await page.evaluate(() => { window.__fail = (q) => (q === 'drawn' ? { status: 503, error: 'other documents are being read: try again' } : null); });
  await go(page, 'letter.docx'); await page.waitForSelector('#conv .shsay');
  ok('…with the way on said once', (await says()) === 'Other documents are being read | Try again', await says());
  // whatever is said, it is all there
  await page.evaluate(() => { window.__fail = (q) => (q === 'drawn' ? { status: 502, error: `the file can't be loaded: Get "http://unix/blob/${'c281af90'.repeat(20)}"` } : null); });
  await go(page, 'letter.docx'); await page.waitForSelector('#conv .shsay');
  ok('…words that are too long for a line are broken, not cut', await page.$eval('#conv .shsay', (e) => { const b = e.getBoundingClientRect(), r = e.querySelector('span').getBoundingClientRect(); return r.left >= b.left && r.right <= b.right && r.height > 60; }));
  // a newer version that doesn't come: what is shown stays, and says so, until it does (each in a page of its own)
  const newer = {}, seen = { 'letter.docx': 'iframe', 'mark.svg': '.fvpic img', 'call.mp3': 'audio', 'notes.md': '.fvmd' };
  await Promise.all(Object.entries(seen).map(async ([p, at]) => {
    const { ctx, page } = await open();
    await go(page, p); if (p === 'notes.md') { await page.waitForSelector('#fl-body'); await page.click('#fl-view'); } await page.waitForSelector(`#conv ${at}`);
    await page.evaluate(() => { window.__fail = () => ({ status: 503, error: 'other documents are being read: try again' }); });
    await write(page, p, 2);
    const says = await page.waitForSelector('#conv .pgsays', { timeout: 1500 }).then((e) => e.textContent(), () => 'nothing'), kept = !!(await page.$(`#conv ${at}`)) && !(await page.$('#conv .shsay'));
    await page.evaluate(() => { window.__fail = () => null; });
    const went = await page.waitForFunction(() => !document.querySelector('#conv .pgsays')).then(() => true, () => false);
    // one that is damaged now isn't the file any more
    await page.evaluate(() => { window.__fail = () => ({ status: 422, error: 'damaged: it can’t be read' }); }); await write(page, p, 3); await page.waitForSelector('#conv .shsay', { timeout: 1500 }).catch(() => {});
    newer[p] = [says, kept, went, await page.textContent('#conv .shsay').catch(() => ''), !(await page.$(`#conv ${at}`))].join(' | ');
    await ctx.close();
  }));
  ok('a newer version that doesn\'t come: the one that is shown stays, and says so', Object.values(newer).every((s) => s === 'A newer version didn’t load: other documents are being readTry again | true | true | Damaged: it can’t be read | true'), JSON.stringify(newer));
  // one that is left doesn't ask any more
  await go(page, 'pack.zip'); await page.evaluate(() => { window.__n = 0; window.__fail = (q) => { if (q === 'drawn') window.__n++; return null; }; }); await page.waitForTimeout(1700);
  const drawn = await page.evaluate(() => window.__n);
  await page.evaluate(() => { window.__n = 0; window.__fail = (q) => { if (/^file notes/.test(q)) window.__n++; return 'net'; }; }); await go(page, 'notes.md'); await page.waitForSelector('#conv .shsay'); await go(page, 'pack.zip'); const before = await page.evaluate(() => window.__n); await page.waitForTimeout(1700);
  ok('…and one that was left isn\'t asked for again', drawn === 0 && before === 1 && (await page.evaluate(() => window.__n)) === 1, `${drawn}, ${before}, ${await page.evaluate(() => window.__n)}`);
  // for good: said, and no button
  await page.evaluate(() => { delete window.__files['notes.md'].content; window.__fail = (q) => (/^file notes/.test(q) ? { status: 404, error: 'no such file' } : null); });
  await go(page, 'notes.md'); await page.waitForSelector('#conv .shsay');
  ok('a text that is gone says so, with nothing to press', (await says()) === 'No such file' && !(await page.$('#fl-save')), await says());
  await page.evaluate(() => { window.__fail = () => null; });
  // the list of files itself
  await page.click('#home');
  await page.evaluate(() => { let n = 0; window.__route('GET', /\/runs\/1\/files$/, () => { if (n++ < 1) throw new TypeError('Failed to fetch'); return null; }); location.hash = '#c=1'; });
  await page.waitForSelector('#top [data-key=files]'); await page.click('#top [data-key=files]'); await page.waitForSelector('#conv .shsay');
  const list = await says();
  await page.waitForSelector(row('book.xlsx'), { timeout: 4000 });
  ok('…the list of them as well', list === 'No connection | Try again', list);
  // it is read with every file that is opened: where that doesn't come it is asked for again once, not once for each
  await page.evaluate(() => { window.__lists = 0; window.__route('GET', /\/runs\/1\/files$/, async () => { window.__lists++; await new Promise((ok) => setTimeout(ok, 200)); throw new TypeError('Failed to fetch'); }); });
  for (const p of ['pack.zip', 'numbers.xlsx', 'tall.xlsx', 'list.xlsx']) await go(page, p);
  const lists = () => page.evaluate(() => window.__lists), at = await lists(); await page.waitForTimeout(2000);
  ok('…asked for by several at once it is asked for again once', at === 4 && (await lists()) === 5, `${at}, ${await lists()}`);
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('a picture\'s preview', async () => {
  const { ctx, page, errors } = await open();
  const night = () => page.$eval('#fl-img', (e) => e.classList.contains('fvnight')).catch(() => null), fail = (v, status) => page.evaluate(([v, status]) => { window.__fail = (q) => (q === `thumb logo.png v${v}` ? { status } : null); }, [v, status]);
  // (black in its first version, white then: on a dark sheet)
  await page.evaluate(() => { window.__slow = (q) => (q === 'thumb logo.png v1' ? 500 : 0); });
  await go(page, 'logo.png'); await page.waitForTimeout(50); await write(page, 'logo.png', 2); await page.waitForSelector('#fl-img.fvnight', { timeout: 2000 }).catch(() => {}); await page.waitForTimeout(600);
  ok('an older one that comes late isn\'t taken for the newer', (await night()) === true, String(await night()));
  // (what it says is read as it is found: a second question may be answered late)
  await fail(3, 503); await write(page, 'logo.png', 3);
  const says = await page.waitForFunction(() => document.querySelector('#fl-err')?.textContent, null, { timeout: 1500 }).then((e) => e.jsonValue(), () => ''), kept = await night(); await fail(0);
  await page.waitForFunction(() => !document.querySelector('#fl-err')?.textContent, null, { timeout: 4000 }).catch(() => {});
  ok('…a newer one that doesn\'t come: what there is stays, and says so until it does', says === 'A newer version didn’t load' && kept === true && !(await page.$('#fl-err')) && (await night()) === true, `${says}, ${kept}`);
  await fail(4, 422); await write(page, 'logo.png', 4); await page.waitForFunction(() => document.querySelector('#fl-pic').textContent.trim(), null, { timeout: 1500 }).catch(() => {});
  ok('…one that can\'t be drawn isn\'t the one before it', (await night()) === null && !!(await page.textContent('#fl-pic')).trim(), `${await night()} ${await page.textContent('#fl-pic')}`);
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('a text beside its view', async () => {
  const { ctx, page, errors } = await open();
  await page.evaluate(() => { window.__texts = []; window.__fail = (q) => { if (/^file /.test(q)) window.__texts.push(q.slice(5)); return null; }; });
  const texts = () => page.evaluate(() => window.__texts.splice(0).join());
  await go(page, 'table.csv'); await page.waitForSelector('#conv .shc[data-r="2"]');
  ok('a table is there without its text being asked for first', (await texts()) === '');
  await page.evaluate(() => { window.__slow = (q) => (/^file /.test(q) ? 60000 : 0); }); await page.click('#fl-view'); await page.waitForTimeout(40); await page.click('#fl-view'); await page.waitForSelector('#conv .shc[data-r="2"]');
  ok('…asked for and not waited for, it is given up', (await left(page)).join() === 'file table.csv', (await texts()));
  const early = await page.evaluate(() => { const has = (q) => !!document.querySelector(q); window.__slow = (q) => (/^file /.test(q) ? 50 : 0); document.querySelector('#fl-view').click(); return has('#fl-body') || has('#fl-save') || !has('#fl-dl') || document.querySelector('#conv .empty').checkVisibility({ visibilityProperty: true }); });
  await page.waitForSelector('#fl-body');
  ok('…it is when one wants to edit it; nothing can be typed before it is there, nor is it said that it loads where it comes at once', !early && (await page.inputValue('#fl-body')) === 'a,b\n1,2\n' && (await texts()) === 'table.csv');
  await page.click('#fl-view'); await page.waitForSelector('#conv .shc'); await page.click('#fl-view');
  ok('…once', (await page.inputValue('#fl-body')) === 'a,b\n1,2\n' && (await texts()) === '');
  await page.fill('#fl-body', 'a,b\n1,8\n'); await page.click('#fl-save'); await page.click('#fl-view');
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="2"][data-c="2"]')?.textContent.trim() === '8');
  ok('…saved, it is the table', !(await page.$('#fl-draft')));
  // changed by the agent while one looks at the table: its text is the new one, too
  await page.evaluate(() => { Object.assign(window.__files['table.csv'], { content: 'a,b\n1,9\n', version: 3 }); }); await again(page);
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="2"][data-c="2"]')?.textContent.trim() === '9');
  await page.click('#fl-view'); await page.waitForSelector('#fl-body');
  ok('…written meanwhile, the text is the one there is now', (await page.inputValue('#fl-body')) === 'a,b\n1,9\n', await page.inputValue('#fl-body'));
  // a newer one that doesn't come: the text there is stays, and says so
  await page.evaluate(() => { Object.assign(window.__files['table.csv'], { content: 'a,b\n1,10\n', version: 4 }); window.__fail = (q) => (/^file /.test(q) ? 'net' : null); }); await again(page);
  await page.waitForFunction(() => document.querySelector('#fl-err')?.textContent);
  const why = await page.textContent('#fl-err'), kept = await page.inputValue('#fl-body');
  await page.evaluate(() => { window.__fail = () => null; });
  await page.waitForFunction(() => document.querySelector('#fl-body').value === 'a,b\n1,10\n', null, { timeout: 4000 });
  ok('…one that doesn\'t come: said beside the one there is, until it does', why === 'A newer version didn’t load: no connection' && kept === 'a,b\n1,9\n' && (await page.textContent('#fl-err')) === '', why);
  // the way to its view while it doesn't come: nothing is said of the text there
  await go(page, 'mark.svg'); await page.waitForSelector('#conv .fvpic img'); await page.evaluate(() => { window.__fail = (q) => (/^file /.test(q) ? 'net' : null); window.__files['table.csv'].version = 5; });
  await go(page, 'table.csv'); await page.waitForSelector('#conv .shc[data-r="2"]'); await page.click('#fl-view'); await page.waitForSelector('#conv .shsay'); await page.click('#fl-view'); await page.waitForSelector('#conv .shc[data-r="2"]');
  ok('…of a text that doesn\'t come nothing is said beside its view', !(await page.$('#conv .shsay')) && !(await page.$('#fl-err')) && !!(await page.$('#fl-dl')));
  // written twice while it is on its way (only the last is answered): the first answer isn't waited for, which is no failure; its head is whole meanwhile
  await page.evaluate(() => { window.__fail = () => null; window.__slow = (q) => (/^file notes/.test(q) && window.__files['notes.md'].version < 3 ? 60000 : 0); window.__says = []; new MutationObserver(() => { const t = document.querySelector('#conv #fl-err, #conv .shsay')?.textContent; if (t) window.__says.push(t); }).observe(document.querySelector('#conv'), { subtree: true, childList: true, characterData: true }); });
  await go(page, 'notes.md'); const head = !!(await page.$('#fl-dl')) && !(await page.$('#fl-body'));
  for (const v of [2, 3]) { await page.evaluate((v) => { Object.assign(window.__files['notes.md'], { version: v, content: `# v${v}` }); }, v); await again(page); }
  await page.waitForFunction(() => document.querySelector('#fl-body')?.value === '# v3');
  ok('…one that is written again while it is asked for: nothing is said of that, and its head is there at once', head && (await page.evaluate(() => window.__says.length)) === 0, `${head} ${await page.evaluate(() => window.__says.join())}`);
  await page.evaluate(() => { window.__slow = () => 0; });
  // one with nothing in it is to be written in, too
  const empty = async () => page.waitForSelector('#fl-body', { timeout: 1500 }).then(async () => (await page.inputValue('#fl-body')) === '' && page.isEditable('#fl-body') && !!(await page.$('#fl-save')), () => false);
  await go(page, 'empty.txt'); const plain = await empty();
  await go(page, 'empty.csv'); await page.waitForSelector('#conv .shsay'); const says = (await page.textContent('#conv .shsay')).trim();
  await page.click('#fl-view'); const table = await empty();
  ok('an empty text opens, and so does that of an empty table', plain && says === 'Empty' && table, `${plain} ${says} ${table}`);
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('the keys', async () => {
  const { ctx, page, errors } = await open();
  await files(page);
  const on = () => page.evaluate(() => { const a = document.activeElement; return a.id || a.dataset.way || a.closest('.frow')?.dataset.path || [...a.classList].find((c) => /^(sh|fv|pg)/.test(c)) || a.tagName; });
  const enter = async (p) => { await files(page); await page.focus(`${row(p)} [data-fe]`); await page.keyboard.press('Enter'); };
  const fail = (re, status = 503) => page.evaluate(([re, status]) => { window.__fail = re ? (q) => (new RegExp(re).test(q) ? { status, error: status === 422 ? 'damaged: it can’t be read' : 'other documents are being read: try again' } : null) : () => null; }, [re, status]);
  await fail('^book'); await enter('book.xlsx'); await page.waitForSelector('#conv .shsay');
  const failed = await on();
  await fail(''); await page.keyboard.press('Enter'); await page.waitForSelector('#conv .shgrid:not(.shghost)');
  await page.keyboard.press('ArrowDown');
  ok('a workbook that fails after Enter: the keys are on Try again; pressed, they are the grid\'s', failed === 'again' && (await on()) === 'shgrid' && (await bar(page)).startsWith('A2|'), `${failed} then ${await on()}`);
  await fail('^book'); await enter('book.xlsx'); await page.waitForSelector('#conv .shsay'); await fail('');
  await page.waitForSelector('#conv .shgrid:not(.shghost)');
  ok('…also when it comes by itself', (await on()) === 'shgrid', await on());
  await fail('^book', 422); await enter('book.xlsx'); await page.waitForSelector('#conv .shsay');
  ok('…one that can\'t be shown at all: on the way back', (await on()) === 'fl-back', await on());
  await fail('^(drawn|pages|file)');
  const got = {};
  for (const [p, at] of Object.entries({ 'letter.docx': 'iframe', 'paper.pdf': '.pg img', 'notes.md': '#fl-body' })) {
    await fail('^(drawn|pages|file)'); await enter(p); await page.waitForSelector('#conv .shsay'); await page.focus('#conv [data-way=again]');
    await fail(''); await page.keyboard.press('Enter'); await page.waitForSelector(`#conv ${at}`); got[p] = await on();
  }
  ok('Try again on any other: what takes its place, else the way back', JSON.stringify(got) === JSON.stringify({ 'letter.docx': 'fl-back', 'paper.pdf': 'pgs', 'notes.md': 'fl-back' }), JSON.stringify(got));
  // large: a newer version, by its button
  await go(page, 'ledger.xlsx'); await page.waitForSelector('#conv .shgrid:not(.shghost)'); await page.click('#fl-large'); await page.waitForSelector('#preview .shc');
  await write(page, 'ledger.xlsx', 2); await page.waitForSelector('#prev-now:not([hidden])');
  await page.focus('#prev-now'); await page.keyboard.press('Enter');
  await page.waitForFunction(() => document.getElementById('prev-ver').textContent === 'v2');
  ok('Show it: the keys are the grid\'s, as it is now', (await on()) === 'shgrid' && await page.evaluate(() => !!document.activeElement.closest('#preview')), await on());
  await fail('^ledger', 422); await write(page, 'ledger.xlsx', 3); await page.waitForSelector('#prev-now:not([hidden])'); await page.focus('#prev-now'); await page.keyboard.press('Enter');
  await page.waitForSelector('#preview .shsay');
  ok('…one that can\'t be shown: the pane\'s, where Escape closes it', (await on()) === 'preview' && (await page.keyboard.press('Escape'), await page.$eval('#preview', (e) => e.hidden)), await on());
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

await run();
