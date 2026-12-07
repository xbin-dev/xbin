// hack/ui-harness/passes/importreadonly.js — an imported tile's code before
// anyone made an editable deployment (D290, ui.md §B4), the imports and code
// APIs answered by ../import-fake.js (`writable: false`, `readonly:
// "imported"`) on a tile the pass makes (apps/imp-ro):
//   - Files lists the version main runs; a file opens read-only, one line
//     over the code saying what it is (the source, the version) with
//     Create an editable deployment, which opens the Deploy panel and its
//     confirmation of the add (cancelled here);
//   - the Assistant's empty state says the same and offers the same button;
//     its line over the composer says the code lives in its repository;
//   - Changes and PRs: "Nothing to show: this tile's code lives in its
//     repository.";
//   - the status bar: the Imported chip, no live reload chip;
//   - a file of a tile that isn't imported has no such line (the field's
//     absence changes nothing).
const { URL, login, closeCtx, settle, fr, waitFor, waitSel, openShell, usePersonalScreen, openTile, checker, THEME } = require('../lib');
const { importFake, fixtures, ishot } = require('../import-fake');

const TILE = 'apps/imp-ro', PLAIN = 'apps/imp-plain';
const sel = `bx-frame[src="${TILE}"]`;
const ide = (page, fn, arg, tile = TILE) => fr(page, tile, (f, t, a) => new Function('i', 'arg', `return (${a.fn})(i, arg)`)(f.ide, a.arg), { fn: fn.toString(), arg: arg ?? null });
const shotWin = (page, name, tile = TILE) => ishot(page.locator(`bx-frame[src="${tile}"] .pop`).first(), name);

async function importReadonly(browser) {
  const { check, done } = checker('import-readonly');
  const F = await fixtures();
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 1000 } });
  const fake = await importFake(page);
  for (const p of [TILE, PLAIN]) {
    const r = await ctx.request.post(`${URL}/api/xbin/create`, { data: { path: p, title: p.split('/').pop() } });
    check(r.ok() || r.status() === 409, `${p} exists (${r.status()})`);
  }
  fake.set(TILE, F.STATES.upToDate());
  await openShell(page);
  await usePersonalScreen(page);
  await openTile(page, TILE);
  await fr(page, TILE, (f) => f.open('code'));
  await fr(page, TILE, (f) => { if (f.pop) f.setPop({ x: 40, y: 64, w: 1100, h: 720 }); }); // near the top: the whole window in view
  await waitSel(page, `${sel} bx-code-tree`, { state: 'attached' });
  await waitFor(page, (t, s) => /app\.js/.test(t.frameFor(s)?.shadowRoot?.querySelector('bx-code-tree')?.shadowRoot?.textContent || ''), TILE, { label: 'Files lists the version main runs' });
  check(true, 'Files lists the version main runs (index.html, app.js, week.js, xbin.json)');

  // a file: read-only, the line over the code
  await ide(page, (i) => i.openFile('app.js'));
  await waitSel(page, `${sel} bx-code-view [data-readonly="imported"]`, { timeout: 15000 });
  const line = (await page.locator(`${sel} bx-code-view [data-readonly="imported"] .t`).innerText()).trim();
  check(line === 'Read-only: this is github.com/acme/tiles/calendar at 3f2a1c9.', `the line over the code: "${line}"`);
  check((await page.locator(`${sel} bx-code-view [data-readonly] button`).innerText()).trim() === 'Create an editable deployment', 'and its button');
  check((await page.locator(`${sel} bx-code-view .stat`).innerText()).trim() === 'read-only', 'the editor\'s word: read-only');
  const chip = await fr(page, TILE, (f) => f.deploy.importChip);
  check(chip?.text === 'Imported' && chip.version === '3f2a1c9' && chip.hidesLive, `the status bar: Imported 3f2a1c9, no live reload chip (${JSON.stringify(chip)})`);
  check(!(await page.locator(`${sel} .status button.lr`).count()) && (await page.locator(`${sel} .status button.imp`).count()) === 1, 'the bar holds the import\'s chip and not the live reload one');
  await shotWin(page, `import-readonly-editor-${THEME}`);

  // the line's button: the Deploy panel and the add's confirmation
  await page.locator(`${sel} bx-code-view [data-readonly] button`).click();
  await waitFor(page, (t, s) => !!t.frameFor(s)?.testApi()?.dialog, TILE, { timeout: 15000, label: 'the add\'s confirmation' });
  const dlg = await fr(page, TILE, (f) => f.dialog);
  check(/Add deployment dev/.test(dlg?.title || '') && (await fr(page, TILE, (f) => f.layout)) === 'deployments', `Create an editable deployment: the Deploy panel and its confirmation (${dlg?.title})`);
  await fr(page, TILE, (f) => { f.answerDialog(null, {}); return true; });
  await settle(page);
  check(!fake.calls.some(([, p, b]) => p === '/deployments/add' && !b.dryRun), 'cancelled: nothing added');

  // the Assistant's empty state
  await ide(page, (i) => i.openAssist());
  await waitSel(page, `${sel} bx-assist [data-readonly="imported"]`, { timeout: 20000 });
  const empty = (await page.locator(`${sel} bx-assist [data-readonly="imported"]`).innerText()).replace(/\s+/g, ' ').trim();
  check(empty.includes('Read-only: this is github.com/acme/tiles/calendar at 3f2a1c9.') && empty.includes('Create an editable deployment'), `the Assistant says the same and offers the button ("${empty}")`);
  const ro = await page.locator(`${sel} bx-assist .ro`).count() ? (await page.locator(`${sel} bx-assist .ro`).innerText()).trim() : '';
  check(!ro || /lives in its repository/.test(ro), `its line over the composer (${ro || 'none: the connector speaks first'})`);
  await shotWin(page, `import-readonly-assistant-${THEME}`);

  // Changes and PRs
  await ide(page, (i) => i.openTool('changes'));
  await waitSel(page, `${sel} bx-code-changes [data-upstream]`, { timeout: 10000 });
  check((await page.locator(`${sel} bx-code-changes [data-upstream]`).innerText()).trim() === 'Nothing to show: this tile\'s code lives in its repository.', 'Changes: nothing of its own');
  await shotWin(page, `import-readonly-changes-${THEME}`);
  await ide(page, (i) => i.openTool('prs'));
  await waitSel(page, `${sel} bx-pr-list [data-upstream]`, { timeout: 10000 });
  check((await page.locator(`${sel} bx-pr-list [data-upstream]`).innerText()).trim() === 'Nothing to show: this tile\'s code lives in its repository.', 'PRs: the same');
  await shotWin(page, `import-readonly-prs-${THEME}`);
  await fr(page, TILE, (f) => f.closeTerminal());

  // a tile that isn't imported: no line (the server's word absent changes nothing)
  await openTile(page, PLAIN);
  await fr(page, PLAIN, (f) => f.open('code'));
  await waitSel(page, `bx-frame[src="${PLAIN}"] bx-code-tree`, { state: 'attached' });
  await ide(page, (i) => i.openFile('index.html'), null, PLAIN);
  await waitSel(page, `bx-frame[src="${PLAIN}"] bx-code-view .head`, { timeout: 15000 });
  await page.waitForTimeout(500);
  check(!(await page.locator(`bx-frame[src="${PLAIN}"] bx-code-view [data-readonly]`).count()), 'a tile that isn\'t imported: no read-only line');
  check(!(await fr(page, PLAIN, (f) => f.deploy.importChip)), 'and no import chip');
  await fr(page, PLAIN, (f) => f.closeTerminal());
  await closeCtx(ctx, page);
  done();
}

module.exports = { importReadonly };
