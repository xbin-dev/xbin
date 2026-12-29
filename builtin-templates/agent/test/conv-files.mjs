// conv-files.mjs — going through a conversation's files (conv-files.js, D442):
// one after the other, with what the one before still asked for given up. What
// is in them: file-views.mjs; the panel around it, saving, zips: panel.mjs.
//
//   node test/conv-files.mjs [part …]     (needs playwright + a chromium build)
import { ok, open, row, files, go, cell, asked, left, part, run } from './file-views-stub.mjs';

part('one after the other', async () => {
  const { ctx, page, errors } = await open();
  await files(page);
  await page.evaluate(() => { window.__slow = () => 400; });
  for (const p of ['book.xlsx', 'paper.pdf', 'letter.docx', 'scan.tif', 'mark.svg', 'ledger.xlsx', 'numbers.xlsx']) { await go(page, p); await page.waitForTimeout(40); }
  await page.waitForFunction(() => document.querySelector('#conv .shc[data-r="2"][data-c="1"]')?.textContent.trim() === '12.5');
  const of = await left(page);
  ok('files that were clicked through are given up: the backend reads none of them for nobody', ['book.xlsx 0 1 v1', 'pages v1', 'drawn', 'ledger.xlsx 0 1 v1'].every((q) => of.includes(q)) && !of.some((q) => /^numbers/.test(q)), of.join('; '));
  ok('…and of that nothing is said: the last one is there', !(await page.$('#conv .shsay')) && (await page.textContent('#fl-name')).includes('numbers.xlsx'));
  // large, and closed while it loads
  await page.click(`#fl-back`);
  await page.click(`${row('tall.xlsx')} [data-fm]`); await page.click('.rowmenu [data-action=large]');
  await page.waitForFunction(() => window.__asked.includes('tall.xlsx 0 1'));
  await page.click('#prev-close');
  ok('…nor is a large one waited for once it is closed', (await left(page)).join() === 'tall.xlsx 0 1 v1');
  await asked(page);
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
});

await run();
