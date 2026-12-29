// sheet-grid.mjs — a sheet as a grid (D442, sheet-view.js), a part for each
// way it was found wrong once: numbers that have no room or are cut at an
// edge, results of formulas, frozen parts, headings below other rows, merged
// cells, long texts, also past the last column, the keys and the pointer, many
// sheets, very long ones, those the file has more of, rows a filter leaves out,
// copying what isn't here yet, answers that don't come, versions of the file.
// How one gets to it: file-views.mjs.
//
//   node test/sheet-grid.mjs [part …]     (needs playwright + a chromium build)
import { ok, open, go, sheet, cell, bar, note, noted, asked, left, settle, to, at, write, copied, part, run } from './file-views-stub.mjs';

part('numbers', async () => {
  const { ctx, page, errors } = await open();
  await sheet(page, 'numbers.xlsx');
  // (every number in sight is whole, or it is none at all: nothing of one lies outside its cell)
  const cutOnes = await page.$$eval('#conv .shc', (es) => es.filter((e) => /\d/.test(e.textContent) && !/[a-z]/i.test(e.textContent)).filter((e) => { const s = e.querySelector('span').getBoundingClientRect(), b = e.getBoundingClientRect(), t = getComputedStyle(e.querySelector('span')); return (s.width < e.querySelector('span').scrollWidth - 1 && t.textOverflow === 'ellipsis') || (!e.classList.contains('shov') && (s.left < b.left - 0.5 || s.right > b.right + 0.5)); }).map((e) => `${e.dataset.r},${e.dataset.c} ${e.textContent}`));
  const c = async (r, k) => (await cell(page, r, k)) || '';
  ok('a number without room is ####, as in a spreadsheet, never the beginning of one', /^#+$/.test(await c(1, 1)) && /^#+$/.test(await c(3, 1)) && /^#+$/.test(await c(4, 3)) && cutOnes.length === 0, `${await c(1, 1)} ${await c(3, 1)} ${await c(4, 3)} | ${cutOnes.join('; ')}`);
  ok('…one that has room is itself; in larger letters it may have none', (await c(2, 1)) === '12.5' && (await c(5, 1)) === '0.5' && /^#+$/.test(await c(5, 3)), `${await c(2, 1)} ${await c(5, 3)}`);
  ok('…a text of digits too, but where it can go on over an empty cell', /^#+$/.test(await c(1, 3)) && (await c(2, 3)) === '1250000.5', `${await c(1, 3)} ${await c(2, 3)}`);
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
  await sheet(page, 'titles.xlsx', 1);
  const title = await page.$eval('#conv .shc[data-r="1"][data-c="1"] > span', (e) => [Math.round(e.getBoundingClientRect().right - document.querySelector('#conv .shgrid').getBoundingClientRect().right), getComputedStyle(e).maskImage]);
  ok('…a title that runs on from a frozen column, while nothing is scrolled, too', title[0] > 20 && title[1] !== 'none', title.join());
  await sheet(page, 'wide.xlsx');
  // the keys go by whole columns, as in a spreadsheet
  await page.focus('#conv .shgrid'); await page.keyboard.press('Control+Home');
  const gaps = [];
  for (let i = 0; i < 14; i++) { await page.keyboard.press('ArrowRight'); gaps.push(await page.evaluate(() => { const a = document.querySelector('#conv .shfix').getBoundingClientRect().right; const first = [...document.querySelectorAll('#conv .shtop > .shrow > .shl')].map((e) => e.getBoundingClientRect()).filter((b) => b.right > a + 1).sort((p, q) => p.left - q.left)[0]; return Math.round(first.left - a); })); }
  ok('going right with the keys the first column in sight is a whole one, and the one gone to is in sight', gaps.every((g) => g === 0) && (await bar(page)).startsWith('O1|') && await page.evaluate(() => { const g = document.querySelector('#conv .shgrid'), b = g.querySelector('.shc.shat').getBoundingClientRect(); return b.right <= g.getBoundingClientRect().left + g.clientWidth + 1; }), gaps.join());
  // …and in the line over the grid a number is whole, whatever is said beside it
  await page.setViewportSize({ width: 940, height: 700 });
  await page.evaluate(() => { window.__fail = (q) => (/wide.* v2/.test(q) ? { status: 502 } : null); });
  await write(page, 'wide.xlsx', 2);
  await noted(page, /newer/);
  const room = [];
  for (const c of [2, 3]) { await page.focus('#conv .shgrid'); await page.keyboard.press('Control+Home'); await page.click(`#conv .shc[data-r="8"][data-c="${c}"]`); room.push(await page.evaluate(() => { const e = document.querySelector('#conv .shbar .shfig'), b = document.querySelector('#conv .shbar [data-way]').getBoundingClientRect(); return `${e.textContent} ${e.scrollWidth <= e.clientWidth} ${b.right <= document.querySelector('#conv .shbar').getBoundingClientRect().right + 1}`; })); }
  ok('…in the line over the grid too: what is said beside it gives way', room.every((r) => /^\d{6,} true true$/.test(r)), room.join('; '));
  await page.evaluate(() => { window.__fail = () => null; });
  await page.setViewportSize({ width: 1300, height: 800 });
  // lines of the workbook's own take no room from what is in the cell
  await page.addStyleTag({ content: ':root { --bx-font-meta: 450 14px/16px sans-serif; }' }); // (the theme's own: web/theme.css)
  await sheet(page, 'lines.xlsx');
  const feet = await page.evaluate(() => { const foot = (e) => { const r = document.createRange(); r.selectNodeContents(e); return r.getBoundingClientRect().bottom; }; const r = [...document.querySelectorAll('#conv .shc[data-r="3"] > span')]; return [...r, document.querySelector('#conv .shn[data-n="3"]')].map(foot); });
  ok('a row\'s numbers stand on one line, its own number too, whatever lines are around them', feet.length === 5 && Math.max(...feet) - Math.min(...feet) < 0.6, feet.join());
  // …and are seen on a cell that is filled, in either theme
  const inks = async (r) => page.$$eval(`#conv .shc[data-r="${r}"]`, (es) => es.slice(1, 3).map((e) => [...new Set(getComputedStyle(e).boxShadow.match(/rgba?\([^)]*\) 0px -?[1-9]/g).map((x) => x.replace(/ 0px.*/, '')))].join('+')).join(' '));
  const light = await inks(5); await page.evaluate(() => { document.documentElement.style.cssText = 'color-scheme: dark; --bx-text: rgb(233, 234, 240)'; });
  const dark = [await inks(5), await inks(3)];
  await page.evaluate(() => { document.documentElement.style.cssText = ''; });
  ok('…the lines of a filled total are seen in the dark theme: black on a pale fill, white on a dark one', light === 'rgb(0, 0, 0) rgb(0, 0, 0)' && dark[0] === 'rgb(0, 0, 0) rgb(255, 255, 255)' && dark[1].startsWith('rgb(233, 234, 240)'), `${light} | ${dark.join(' | ')}`);
  await page.emulateMedia({ forcedColors: 'active' });
  ok('…with the colours of the system, which draw no shadow, there are lines all the same', await page.$eval('#conv .shc[data-r="1"][data-c="1"]', (e) => { const s = getComputedStyle(e); return s.borderRightWidth === '1px' && s.borderRightStyle === 'solid' && s.boxShadow === 'none'; }));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('results', async () => {
  const { ctx, page, errors } = await open({ width: 1300, height: 800 }, () => { window.__late = (q) => /sums/.test(q) && window.__lates > 0 && !!window.__lates--; window.__lates = 0; });
  await sheet(page, 'sums.xlsx');
  const how = async (c) => { await page.click(`#conv .shc[data-r="4"][data-c="${c}"]`); return page.$eval('#conv .shbar', (e) => [e.querySelector('.shval').textContent, e.querySelector('.shex')?.textContent || '', e.querySelector('.shex')?.dataset.tip || ''].join('|')); };
  ok('a result that was calculated here says so in a tip', (await how(2)) === '=A4*2|8|Calculated here', await how(2));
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
  // …nor is it copied before that: a formula counts other cells where it is pasted
  await page.evaluate(() => { window.__lates = 3; window.__copies = []; window.xbin.copy = async ({ text }) => { window.__copies.push(text); return true; }; });
  await write(page, 'sums.xlsx', 3);
  await noted(page, /Calculating/);
  await page.click('#conv .shc[data-r="2"][data-c="1"]'); await page.click('#conv .shc[data-r="4"][data-c="2"]', { modifiers: ['Shift'] });
  const none = await copied(page);
  await noted(page, /^Copied/);
  ok('what isn\'t calculated yet is copied once it is', none === '' && (await page.evaluate(() => window.__copies.join('|'))) === '2\t4\n3\t6\n4\t8', JSON.stringify([none, await page.evaluate(() => window.__copies)]));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('frozen', async () => {
  const { ctx, page, errors } = await open();
  await sheet(page, 'ledger.xlsx');
  await to(page, 22 * 300);
  await page.click('#conv .shc[data-r="305"][data-c="2"]');
  const value = await bar(page);
  // (more pages of rows than are kept, in steps that aren't taken for a drag of the bar, in which nothing is asked for)
  await page.evaluate(async () => { const g = document.querySelector('#conv .shgrid'), wait = () => new Promise((ok) => setTimeout(ok, 8)); for (let r = 1; r < 11000; r += 90) { g.scrollTop = r * 22; for (let n = 0; n < 40 && (n < 1 || document.querySelector('#conv .shrow.shwait')); n++) await wait(); } });
  const pages = new Set((await asked(page)).filter((q) => /^ledger/.test(q))).size;
  await to(page, 1e9);
  ok('the frozen heading stays through thousands of rows, and at the end', pages > 50 && (await cell(page, 1, 2)) === 'Debit' && (await cell(page, 30000, 2)) === '60000.1' && (await cell(page, 1, 3)) === 'Credit', `${pages} ${await cell(page, 1, 2)} ${await cell(page, 30000, 2)}`);
  ok('…and so does the value of the cell you are on, in the line over the grid', value === 'B305|610.1' && (await bar(page)) === value, `${value} then ${await bar(page)}`);
  // in a frozen column one goes down without the rest going back to its beginning
  await to(page, 0, 90);
  await page.click('#conv .shc[data-r="6"][data-c="1"]');
  await page.keyboard.press('ArrowDown');
  ok('going down a frozen column leaves the rest where it is scrolled to; Home takes it to its beginning', (await page.$eval('#conv .shgrid', (g) => g.scrollLeft)) === 90 && (await page.keyboard.press('Home'), await page.$eval('#conv .shgrid', (g) => g.scrollLeft)) === 0);
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('headings below other rows', async () => {
  const { ctx, page, errors } = await open();
  await sheet(page, 'bank.xlsx');
  const row = (r) => page.evaluate((r) => { const e = document.querySelector(`#conv .shrow[aria-rowindex="${r}"]`), g = document.querySelector('#conv .shgrid').getBoundingClientRect(); return e && Math.round(e.getBoundingClientRect().top - g.top - 1); }, r); // (from the top of the letters: they are 22 high)
  const stands = async () => page.evaluate(() => { const g = document.querySelector('#conv .shgrid').getBoundingClientRect(), e = document.elementFromPoint(g.left + 80, g.top + 34).closest('.shrow'); return +e.ariaRowIndex; }); // whose cell is under the letters
  ok('what a bank writes over its table is there, the headings under it', (await row(1)) === 22 && (await row(17)) === 22 * 17 && (await cell(page, 17, 1)) === 'Date');
  // (looked at in each frame, drawn or not: they don't jump there)
  await page.evaluate(() => { const g = document.querySelector('#conv .shgrid'), t = () => (document.querySelector('#conv .shrow[aria-rowindex="17"]') || g).getBoundingClientRect().top - g.getBoundingClientRect().top - 1; window.__at = []; g.addEventListener('scroll', () => window.__at.push([g.scrollTop, Math.round(t())]), { capture: true }); });
  for (const y of [100, 330, 351, 352, 353, 400, 9000, 353, 351, 200]) await to(page, y);
  const at = await page.evaluate(() => window.__at.splice(0));
  ok('…they come up with the rest, and stay once they are under the letters', at.length > 8 && at.every(([y, t]) => t === Math.max(22, 22 * 17 - y)), at.map((x) => x.join(':')).join(' '));
  await to(page, 22 * 300);
  ok('…over three hundred rows on, the rows before them are gone', (await stands()) === 17 && (await cell(page, 17, 3)) === 'Sum' && !(await page.$('#conv .shrow[aria-rowindex="16"]')) && (await page.$$('#conv .shrow.shfz[aria-rowindex="17"]')).length === 1 && (await page.$$('#conv .shrow[aria-rowindex="17"]')).length === 1);
  // the keys: from below up to them, over them, to the first row; none of the rows gone to is under them
  await page.click('#conv .shc[data-r="305"][data-c="2"]');
  const seen = async () => page.evaluate(() => { const c = document.querySelector('#conv .shc.shat').getBoundingClientRect(), g = document.querySelector('#conv .shgrid').getBoundingClientRect(), h = document.querySelector('#conv .shrow[aria-rowindex="17"]'), b = h.getBoundingClientRect(); return c.top >= g.top + 22 && c.bottom <= g.bottom + 1 && (h.contains(document.querySelector('#conv .shc.shat')) || c.top >= b.bottom - 1 || c.bottom <= b.top + 1); });
  const under = [];
  for (let i = 0; i < 20; i++) { await page.keyboard.press('PageUp'); if (!(await seen())) under.push(await bar(page)); }
  const first = await bar(page);
  await page.keyboard.press('Control+End'); await page.keyboard.press('PageUp');
  for (let i = 0; i < 40; i++) { await page.keyboard.press(i % 9 ? 'ArrowUp' : 'PageUp'); if (!(await seen())) under.push(await bar(page)); }
  await to(page, 22 * 24); await page.click('#conv .shc[data-r="26"][data-c="2"]');
  for (let i = 0; i < 14; i++) { await page.keyboard.press('ArrowUp'); if (!(await seen())) under.push(await bar(page)); }
  ok('…with the keys every row is in sight when one is on it, before and after them', under.length === 0 && first.startsWith('B1|') && (await bar(page)).startsWith('B12|'), `${under.join('; ')} | ${first} ${await bar(page)}`);
  await to(page, 22 * 300);
  const p = await page.$eval('#conv .shc[data-r="17"][data-c="3"]', (e) => { const b = e.getBoundingClientRect(); return [b.x + 20, b.y + 10, b.x + 20, b.bottom + 34, b.x + 140]; });
  await page.mouse.click(p[0], p[1]); const on = await bar(page), still = await page.$eval('#conv .shgrid', (g) => g.scrollTop);
  await page.mouse.move(p[0], p[1]); await page.mouse.down(); await page.mouse.move(p[4], p[1], { steps: 3 }); await page.mouse.up(); const along = await bar(page);
  await page.mouse.move(p[2], p[3]); await page.mouse.down(); await page.mouse.move(p[2], p[3] + 44, { steps: 3 }); await page.mouse.up();
  ok('…a click and a drag on them are on them, one under them on the rows there', on.startsWith('C17|Sum') && still === 22 * 300 && along.startsWith('C17:D17|') && /^C3\d\d:C3\d\d\|/.test(await bar(page)), `${on}; ${along}; ${await bar(page)}`);
  // of a sheet longer than an element can be, whose last rows are hidden
  await page.click('#conv .shtab[data-sheet="1"]'); await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="17"][data-c="1"]')?.textContent === 'A');
  const tall = []; for (const y of [100, 1e6, 4e6, 1e9]) { await to(page, y); tall.push([await row(17), await stands()].join()); }
  ok('…also where the sheet is longer than an element can be; its end says that there is more', /^1\d\d,(8|9|10) 22,17 22,17 22,17$/.test(tall.join(' ')) && await page.evaluate(() => { const e = document.querySelector('#conv .shrow.shrest').getBoundingClientRect(), g = document.querySelector('#conv .shgrid'), b = g.getBoundingClientRect(); return Math.abs(e.bottom - b.top - g.clientHeight - 1) < 1.5 && !!document.querySelector('#conv .shrow[aria-rowindex="699979"]'); }), tall.join(' '));
  await page.click('#conv .shtab[data-sheet="0"]'); await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="17"][data-c="3"]')?.textContent === 'Sum');
  await page.setViewportSize({ width: 1300, height: 230 }); await to(page, 22 * 300);
  ok('…in a grid too low for them they scroll away as the rest', (await stands()) > 290);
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

part('beside the sheet', async () => {
  const { ctx, page, errors } = await open();
  await page.addStyleTag({ content: ':root { --bx-font-meta: 450 14px/16px sans-serif; }' }); // (the theme's own: web/theme.css)
  await sheet(page, 'list.xlsx');
  const span = (r, c) => page.evaluate(([r, c]) => { const e = document.querySelector(`#conv .shc[data-r="${r}"][data-c="${c}"]:not([aria-hidden]) span`); if (!e) return null; const b = e.getBoundingClientRect(), g = document.querySelector('#conv .shgrid').getBoundingClientRect(); return { left: Math.round(b.left - g.left), right: Math.round(b.right - g.left), whole: e.scrollWidth <= e.clientWidth + 1, text: e.textContent }; }, [r, c]);
  const wide = () => page.$eval('#conv .shgrid', (g) => [g.scrollWidth, g.clientWidth]);
  const one = await span(3, 1);
  ok('a list in one column is read: its texts go on over the empty paper beside it', one.right > 250 && one.whole && one.text === 'somebody.3@a-long-domain.example.org', JSON.stringify(one));
  const early = await wide();
  await to(page, 22 * 100); const mid = await wide();
  await to(page, 22 * 345); const late = await wide(), last = await span(350, 1);
  ok('…as far as the longest that was read needs: the bar moves only when a longer one comes, and never back', mid[0] === early[0] && late[0] > late[1] && last.whole && (await to(page, 0), (await wide())[0]) === late[0], `${early} ${mid} ${late}`);
  await to(page, 22 * 345, 1e4);
  const end = await page.evaluate(() => { const s = [...document.querySelectorAll('#conv .shc[data-r="350"][data-c="1"] span')].at(-1).getBoundingClientRect(), g = document.querySelector('#conv .shgrid'), b = g.getBoundingClientRect(); return Math.round(b.left + g.clientWidth - s.right); });
  ok('…all the way there is its end', end >= 0 && end < 20, String(end));
  await to(page, 0, 0);
  await page.click('#conv .shtab[data-sheet="1"]'); await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="3"][data-c="3"]')); await settle(page);
  const title = await span(1, 1), lastOf = await span(3, 3), mid3 = await span(4, 3), x = await span(5, 1), edge = await span(7, 1), box = await span(9, 1);
  ok('a title longer than its table, and a text in its last column', title.whole && title.right > 500 && lastOf.whole && lastOf.right > 300, JSON.stringify([title, lastOf]));
  ok('…not one that something stands beside, one in the middle of its cell or in a merged one; and a number is #### there', [mid3, x, edge, box].every((s) => !s.whole || s.text.length < 3) && /^#+$/.test(await cell(page, 6, 3)), JSON.stringify([mid3, x, edge, box]));
  const at = await page.evaluate(() => { const l = document.querySelector('#conv .shl[data-l="3"]').getBoundingClientRect(); return [l.right + 40, l.bottom + 10]; });
  await page.click('#conv .shc[data-r="3"][data-c="1"]'); await page.mouse.click(...at);
  const on = await bar(page);
  await page.click('#conv .shc[data-r="3"][data-c="1"]'); await page.mouse.click(at[0], at[1] + 22 * 7);
  ok('a click on it there is on its own cell; one on the paper on none', on.startsWith('A1|') && (await bar(page)).startsWith('A3|'), `${on}; ${await bar(page)}`);
  await page.click('#conv .shtab[data-sheet="2"]'); await page.waitForFunction(() => document.querySelector('#conv .shtab[data-sheet="2"]').ariaSelected === 'true' && document.querySelector('#conv .shrest')); await settle(page);
  ok('where the file has more columns nothing goes on over what isn\'t known', !(await span(2, 1)).whole);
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
  // tabs that just fit, until something is said beside them
  await page.evaluate(() => { window.__opens = 0; });
  await sheet(page, 'part.xlsx', 4);
  const room = await page.evaluate(() => { const t = document.querySelector('#conv .shtabs'); return [t.scrollWidth, t.clientWidth, document.querySelector('#conv').offsetWidth]; });
  await page.addStyleTag({ content: `#conv { width: ${room[2] - room[1] + room[0] + 2}px !important; flex: none !important; }` }); await settle(page);
  const fits = !(await page.$('#conv .shlist'));
  await page.click('#conv .shtab[data-sheet="0"]'); await page.waitForFunction(() => /First/.test(document.querySelector('#conv .shleft')?.textContent || '')); await settle(page);
  const listed = !!(await page.$('#conv .shlist')) && await page.$eval('#conv .shtabs', (t) => t.scrollWidth > t.clientWidth);
  await page.click('#conv .shtab[data-sheet="4"]'); await page.waitForFunction(() => document.querySelector('#conv .shleft')?.textContent.trim() === '1'); await settle(page);
  ok('…tabs that no longer fit, now that more is said beside them, have their list, and only then', fits && listed && !(await page.$('#conv .shlist')), `${room.join()} ${fits} ${listed}`);
  await sheet(page, 'sheets.xlsx', 6);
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

part('more in the file', async () => {
  const { ctx, page, errors } = await open();
  await sheet(page, 'part.xlsx');
  const foot = () => page.$$eval('#conv .shleft > span', (e) => e.map((x) => `${x.dataset.left}: ${x.textContent.trim()}`).join('; '));
  const go = async (i) => { await page.click(`#conv .shtab[data-sheet="${i}"]`); await page.waitForFunction((i) => document.querySelector(`#conv .shtab[data-sheet="${i}"]`).ariaSelected === 'true' && document.querySelector('#conv .shgrid:not(.shghost)'), i); await settle(page); };
  const warn = await page.evaluate(() => { document.documentElement.style.setProperty('--bx-warn', 'rgb(1, 2, 3)'); return getComputedStyle(document.querySelector('#conv [data-left=cut]')).color; });
  ok('a sheet that is cut says so in words, in the colour of a warning', (await foot()) === 'cut: First 187,500 rows' && warn === 'rgb(1, 2, 3)', `${await foot()} ${warn}`);
  const rest = () => page.evaluate(() => { const g = document.querySelector('#conv .shgrid'), b = g.getBoundingClientRect(), e = [...g.querySelectorAll('.shrest')].map((x) => x.getBoundingClientRect()).filter((r) => r.top >= b.top - 1 && r.bottom <= b.top + g.clientHeight + 1 && r.right <= b.left + g.clientWidth + 1); return e.length; });
  const before = await page.$$eval('#conv .shrest', (e) => e.length);
  await page.focus('#conv .shgrid'); await page.keyboard.press('Control+End'); await settle(page);
  ok('…and at its end stands a row that isn\'t one: Ctrl+End brings it into sight', before === 0 && (await bar(page)).startsWith('C187500|') && (await rest()) === 1 && await page.$eval('#conv .shgrid', (g) => g.ariaRowCount === '-1' && g.ariaColCount === '3'), `${before} ${await rest()}`);
  await page.click('#conv .shrow.shrest', { position: { x: 60, y: 10 } });
  ok('…a click on it changes nothing', (await bar(page)).startsWith('C187500|'));
  await go(1);
  ok('columns that are cut are what is counted, not the rows, all of which are there', (await foot()) === 'cut: First 1,024 columns', await foot());
  await page.focus('#conv .shgrid'); await page.keyboard.press('End'); await settle(page);
  const tops = await page.$$eval('#conv .shrest', (e) => e.map((x) => Math.round(x.getBoundingClientRect().left)));
  ok('…with a column after the last, under the letters and the frozen row alike', (await bar(page)).startsWith('AMJ1|') && tops.length === 3 && new Set(tops).size === 1 && await page.evaluate(() => { const g = document.querySelector('#conv .shgrid'), r = document.querySelector('#conv .shrest').getBoundingClientRect(); return r.right <= g.getBoundingClientRect().left + g.clientWidth + 1; }), `${tops.join()} ${await bar(page)}`);
  // more to say than there is room for: the tabs keep some, and what is said is whole or isn't there
  await go(5);
  const room = async (width) => { await page.setViewportSize({ width, height: 700 }); await settle(page); return page.evaluate(() => { const t = document.querySelector('#conv .shtabs'), l = document.querySelector('#conv .shleft').getBoundingClientRect(), e = [...document.querySelectorAll('#conv .shleft > span')].map((x) => [x.dataset.left, x.getBoundingClientRect(), x.scrollWidth <= x.clientWidth + 1]).filter(([, r]) => r.top < l.bottom - 2); return { tabs: t.clientWidth, list: !!document.querySelector('#conv .shlist'), said: e.map((x) => x[0]).join(), whole: e.every(([, r, w]) => w && r.left >= l.left && r.right <= l.right + 1 && r.bottom <= l.bottom + 1) }; }); };
  const wide = await room(1500), small = await room(950);
  ok('…with more to say than there is room for the tabs stay, and what is said is whole', [wide, small].every((x) => x.tabs >= 72 && x.list && x.said.startsWith('cut')) && wide.whole && wide.said.length > small.said.length, JSON.stringify([wide, small]));
  await page.setViewportSize({ width: 1300, height: 800 });
  await go(2); const both = await foot(); await go(3); const one = await foot(); await go(4);
  ok('both, and one row alone', both === 'cut: First 300,000 rows, 1,024 columns' && one === 'cut: First row' && (await foot()) === 'chart: 1' && !(await page.$('#conv .shrest')), `${both}; ${one}; ${await foot()}`);
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

part('a filter', async () => {
  const { ctx, page, errors } = await open();
  await sheet(page, 'orders.xlsx');
  const foot = () => page.$$eval('#conv .shleft > span', (e) => e.map((x) => `${x.querySelector('bx-icon')?.getAttribute('name')} ${x.textContent.trim()} (${x.dataset.tip})`).join('; '));
  ok('rows a filter leaves out are counted under the sheet, and a hidden column', (await foot()) === 'filter 29 rows (Left out by a filter); eye-slash 1 column (Hidden in the workbook)', await foot());
  await page.click('#conv .shc[data-r="2"][data-c="1"]'); await page.click('#conv .shc[data-r="8"][data-c="2"]', { modifiers: ['Shift'] });
  const some = await copied(page); await noted(page, /^Copied/);
  ok('a copy has the rows that are seen, not those the filter leaves out', some === '2\tNorth\n4\tNorth\n6\tNorth\n8\tNorth' && (await note(page)) === 'Copied 8 cells', `${JSON.stringify(some)} ${await note(page)}`);
  await page.focus('#conv .shgrid'); await page.keyboard.press('Control+a');
  const all = await copied(page); await noted(page, /^Copied 1/);
  ok('…all of it too; a column somebody hid goes along, and is said', all.split('\n').length === 31 && !/South/.test(all) && all.split('\n').every((l) => l.split('\t').length === 4) && (await note(page)) === 'Copied 124 cells, 31 of them hidden', await note(page));
  await page.click('#conv .shtab[data-sheet="1"]'); await page.waitForFunction(() => /5 rows/.test(document.querySelector('#conv .shleft')?.textContent || ''));
  const hand = await foot();
  await page.click('#conv .shc[data-r="4"][data-c="1"]'); await page.click('#conv .shc[data-r="10"][data-c="1"]', { modifiers: ['Shift'] });
  ok('…rows somebody hid are copied along, as in a spreadsheet', hand === 'eye-slash 5 rows, 2 columns (Hidden in the workbook)' && (await copied(page)) === '4\n5\n6\n7\n8\n9\n10' && (await noted(page, /hidden/), await note(page)) === 'Copied 7 cells, 5 of them hidden', `${hand}; ${await note(page)}`);
  await page.click('#conv .shtab[data-sheet="2"]'); await page.waitForFunction(() => /12/.test(document.querySelector('#conv .shleft')?.textContent || ''));
  ok('comments are counted as pictures are', (await foot()) === 'photo 1 (1 picture not shown); chat 12 (12 comments not shown)', await foot());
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
