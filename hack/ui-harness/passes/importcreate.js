// hack/ui-harness/passes/importcreate.js — Create a new tile's Import from
// git tab (D290, ui.md §A), as dev1 (personal tiles, no create pattern),
// the imports API answered by ../import-fake.js:
//   1. the dialog opens on New blank tile, today's dialog (its field, its
//      intro), with the two tabs under the title; ←/→ move along them with
//      the focus on the tab; a click on Import from git puts the focus in
//      the Repository field;
//   2. a folder of a repository found: the card (title, repository, folder,
//      Follows as a choice, version, backend, asks for), the name, the
//      sentence about updates; the field kept the focus through the
//      look-up; a whole repository's card (no folder, version tags,
//      "none, pages only", a note);
//   3. a newer look-up replaces an older one's answer (the slow one never
//      shows); a Follows change looks the source up again with its ref;
//   4. every error of the table, under the field in place of the card;
//   5. Enter with a tile found imports: the dialog stays, busy, until the
//      answer; then the tile is on the screen and its window open on the
//      Deploy panel; a taken name's refusal comes back in the dialog;
//   6. Escape closes; an older xbind (the route a plain 404): no tabs, the
//      blank dialog exactly as before;
//   7. a phone (390 px): the found card inside the screen.
const { URL, login, closeCtx, settle, sh, fr, waitFor, waitSel, openShell, usePersonalScreen, closeTile, checker, THEME } = require('../lib');
const { importFake, fixtures, ishot } = require('../import-fake');

const DLG = 'bx-dialog[open]', IMP = 'bx-import-tile[open]';

// the canvas menu's Create a new tile (▸ me when it has a submenu), from the shell's own item list
const openCreate = (page) => sh(page, (t) => {
  const it = t.canvasMenuItems().find((i) => /^Create a new tile/.test(i.label || ''));
  const go = it?.items ? (it.items.find((x) => /me/.test(x.label)) || it.items[0]) : it;
  go?.action?.();
  return !!go;
});

async function importCreate(browser) {
  const { check, done } = checker('import-create');
  const F = await fixtures();
  const stamp = Date.now().toString(36);
  const fresh = `cal-${stamp}`;
  const answers = {
    'github.com/acme/tiles/calendar': { status: 200, body: F.resolveFolder() },
    'github.com/acme/notes': { status: 200, body: F.resolveRepo() },
    [`github.com/acme/tiles/${fresh}`]: { status: 200, body: F.resolveFolder({ suggestedPath: `apps/${fresh}`, source: { ...F.resolveFolder().source, spec: `github.com/acme/tiles/${fresh}`, folder: fresh } }) },
    'github.com/acme/slow': { status: 200, body: F.resolveRepo({ tile: { title: 'Slow', runtime: 'static', uses: [] } }), delay: 1500 },
    'github.com/acme/private': { status: 502, body: { error: 'Couldn\'t reach github.com/acme/private: fatal: could not read Username for \'https://github.com\'. A private repository needs this host\'s SSH key added to it.' } },
    'github.com/acme/tiles@v9': { status: 422, body: { error: 'github.com/acme/tiles has no branch or tag "v9".' } },
    'github.com/acme/tiles/nowhere': { status: 422, body: { error: 'github.com/acme/tiles has no folder nowhere on main.' } },
    'github.com/acme/tiles/docs': { status: 200, body: { ...F.resolveFolder(), tile: null, notATile: 'docs in github.com/acme/tiles isn\'t a tile: it has no xbin.json or index.html.' } },
    'github.com/acme/tiles/server': { status: 422, body: { error: 'This tile has a backend, and this host doesn\'t run tiles isolated, so it can\'t be imported here. Its pages alone could be; ask the host\'s admin to start xbind with --isolate.' } },
    'github.com/acme/tiles/needs': { status: 422, body: { error: 'It can\'t be imported: it uses apps/contacts, which doesn\'t exist in this workspace.\nIt can\'t be imported: it uses svc:mail, which doesn\'t exist in this workspace.' } },
  };
  const { ctx, page } = await login(browser, 'dev1', 'devpass123', { viewport: { width: 1400, height: 1000 } });
  const fake = await importFake(page, { resolve: async (text, ref) => {
    const a = answers[text];
    if (!a) return { status: 422, body: { error: `${text}: not in this pass's fake` } };
    if (ref && a.body?.source) return { ...a, body: { ...a.body, source: { ...a.body.source, follow: ref === 'latest' ? { kind: 'tags' } : /^v\d/.test(ref) ? { kind: 'pin', name: ref } : { kind: 'branch', name: ref } } } };
    return a;
  } });
  await openShell(page);
  await usePersonalScreen(page);
  const saved = await sh(page, (t) => t.openTiles.map((o) => ({ ...o })));
  await sh(page, (t) => { t.setGeom(() => []); return t.flushSave(); });
  await settle(page);

  // 1. the blank tab, today's dialog, with the tabs
  check(await openCreate(page), 'the canvas menu has Create a new tile');
  await waitSel(page, `${DLG} input[name="name"]`);
  await waitSel(page, `${DLG} [role="tab"]`);
  const tabs = await page.locator(`${DLG} [role="tab"]`).evaluateAll((els) => els.map((e) => [e.textContent.trim(), e.getAttribute('aria-selected')]));
  check(JSON.stringify(tabs) === JSON.stringify([['New blank tile', 'true'], ['Import from git', 'false']]), `the tabs under the title (${JSON.stringify(tabs)})`);
  check(/Creates a static tile/.test(await page.locator(`${DLG} p.msg`).textContent()), 'the blank tab is today\'s dialog: its intro');
  check(await page.evaluate(() => document.querySelector('bx-shell').shadowRoot.querySelector('bx-dialog').shadowRoot.activeElement?.name === 'name'), 'the focus is in the name field, as before');
  await ishot(page, `import-create-blank-tab-${THEME}`, { fullPage: false });
  await page.locator(`${DLG} [role="tab"][aria-selected="true"]`).focus();
  await page.keyboard.press('ArrowRight');
  await waitSel(page, `${IMP} #src`);
  await page.waitForTimeout(100);
  const focusTab = await page.evaluate(() => document.querySelector('bx-shell').shadowRoot.querySelector('bx-import-tile')?.shadowRoot.activeElement?.textContent?.trim());
  check(focusTab === 'Import from git', `→ chooses Import from git and the focus stays on the tab (${focusTab})`);
  await page.keyboard.press('ArrowLeft');
  await waitSel(page, `${DLG} input[name="name"]`);
  await page.locator(`${DLG} [role="tab"]`, { hasText: 'Import from git' }).click();
  await waitSel(page, `${IMP} #src`);
  const inField = () => page.evaluate(() => document.querySelector('bx-shell').shadowRoot.querySelector('bx-import-tile')?.shadowRoot.activeElement?.id === 'src');
  check(await inField(), 'a click on Import from git puts the focus in the Repository field');
  await ishot(page, `import-create-import-tab-empty-${THEME}`, { fullPage: false });

  // 2. a folder of a repository; a whole repository
  const field = page.locator(`${IMP} #src`);
  const found = () => waitSel(page, `${IMP} [data-found]`, { timeout: 5000 });
  const card = () => page.locator(`${IMP} [data-found]`).evaluate((c) => ({ title: c.querySelector('.ct').textContent.trim(),
    rows: [...c.querySelectorAll('.kv > .k')].map((k) => [k.textContent.trim(), k.nextElementSibling.textContent.replace(/\s+/g, ' ').trim()]) }));
  await field.fill('github.com/acme/tiles/calendar');
  await found();
  const c1 = await card();
  check(c1.title === 'Calendar', `the card's title from xbin.json (${c1.title})`);
  check(JSON.stringify(c1.rows.map((r) => r[0])) === JSON.stringify(['Repository', 'Folder', 'Follows', 'Version', 'Backend', 'Asks for']), `its rows (${c1.rows.map((r) => r[0])})`);
  check(c1.rows[0][1] === 'github.com/acme/tiles' && c1.rows[1][1] === 'calendar' && c1.rows[4][1] === 'Go' && c1.rows[5][1] === '2 grants. You approve them after the import.', `their words (${JSON.stringify(c1.rows)})`);
  check((await page.locator(`${IMP} #follow`).inputValue()) === 'branch:main', 'Follows: the default branch, preselected');
  check((await page.locator(`${IMP} #nm`).inputValue()) === 'calendar', 'the name, prefilled');
  check(/^Updates install by themselves, one day after a version is first seen\. Change this in the tile's Deploy panel\.$/.test(await page.locator(`${IMP} p.upd`).textContent()), 'the sentence follows the workspace default');
  check(await inField(), 'the field kept the focus through the look-up');
  await ishot(page, `import-create-found-folder-${THEME}`, { fullPage: false });
  await field.fill('github.com/acme/notes');
  await found();
  const c2 = await card();
  check(!c2.rows.some((r) => r[0] === 'Folder') && c2.rows.find((r) => r[0] === 'Backend')?.[1] === 'none, pages only' && c2.rows.find((r) => r[0] === 'Asks for')?.[1] === 'nothing', `a whole repository: no Folder row, pages only, nothing asked (${JSON.stringify(c2.rows)})`);
  check((await page.locator(`${IMP} #follow`).inputValue()) === 'tags', 'Follows: version tags, as the address named none and the answer follows tags');
  await ishot(page, `import-create-found-repo-${THEME}`, { fullPage: false });

  // 3. a newer look-up replaces an older one's answer; Follows looks again with its ref
  await field.fill('github.com/acme/slow');
  await page.waitForTimeout(600); // the slow one is asked
  await field.fill('github.com/acme/tiles/calendar');
  await found();
  await page.waitForTimeout(1600); // past the slow one's answer
  check((await card()).title === 'Calendar', 'the newer look-up\'s answer stands; the older one never shows');
  await page.locator(`${IMP} #follow`).selectOption('pin:v1.2.0');
  await page.waitForTimeout(300);
  check(fake.calls.some(([, p, b]) => p === '/imports/resolve' && b.ref === 'v1.2.0'), 'a Follows change looks the source up with its ref');
  await found();
  check(/^It is pinned to v1\.2\.0: it doesn't update\./.test(await page.locator(`${IMP} p.upd`).textContent()), 'pinned: the sentence says it doesn\'t update');
  await page.locator(`${IMP} #follow`).selectOption('branch:main');
  await found();

  // 4. every error, under the field in place of the card
  const errs = [['calendar', 'not-an-address', /^That isn't a repository address\. Try github\.com\/owner\/repo, or github\.com\/owner\/repo\/folder\.$/],
    ['github.com/acme/private', 'cant-reach', /^Couldn't reach github\.com\/acme\/private: .*A private repository needs this host's SSH key added to it\.$/],
    ['github.com/acme/tiles@v9', 'no-ref', /has no branch or tag "v9"/], ['github.com/acme/tiles/nowhere', 'no-folder', /has no folder nowhere on main/],
    ['github.com/acme/tiles/docs', 'not-a-tile', /isn't a tile: it has no xbin\.json or index\.html/], ['github.com/acme/tiles/server', 'backend-no-isolation', /start xbind with --isolate/],
    ['github.com/acme/tiles/needs', 'uses-missing', /apps\/contacts.*svc:mail/s]];
  // the error a look-up of this text gave (the last one's went as the field changed)
  const errorFor = async (re) => {
    for (let i = 0; i < 50; i++) {
      const el = page.locator(`${IMP} [data-lookup-error]`);
      const t = (await el.count()) ? await el.innerText() : '';
      if (re.test(t)) return t;
      await page.waitForTimeout(100);
    }
    return (await page.locator(`${IMP} [data-lookup-error]`).count()) ? page.locator(`${IMP} [data-lookup-error]`).innerText() : '(none)';
  };
  for (const [text, name, re] of errs) {
    await field.fill(text);
    const e = await errorFor(re);
    check(re.test(e) && !(await page.locator(`${IMP} [data-found]`).count()), `${name}: "${e.replace(/\n/g, ' | ')}"`);
    if (name === 'uses-missing') check((await page.locator(`${IMP} [data-lookup-error] .l`).count()) === 2, 'one line per target');
    check(await page.locator(`${IMP} button[data-act="import"]`).isDisabled(), `${name}: Import is not offered`);
    await ishot(page, `import-create-error-${name}-${THEME}`, { fullPage: false });
  }

  // 5. one act from paste to tile: Enter, busy, the tile placed, its window on Deploy
  fake.createDelay = 2500;
  await field.fill(`github.com/acme/tiles/${fresh}`);
  await found();
  await field.press('Enter');
  await page.waitForTimeout(1200);
  const busy = await page.locator(`${IMP} button[data-act="import"]`).textContent();
  check(/^Importing… 0:0\d$/.test(busy.trim()) && (await page.locator(IMP).count()) === 1, `the dialog stays, busy (${busy.trim()})`);
  await ishot(page, `import-create-busy-${THEME}`, { fullPage: false });
  await waitFor(page, (t, p) => t.isOpen(p), `apps/${fresh}`, { timeout: 15000, label: 'the imported tile on the screen' });
  check(!(await page.locator(IMP).count()) && !(await page.locator(DLG).count()), 'then the dialog is gone');
  const post = fake.calls.find(([m, p]) => m === 'POST' && p === '/imports');
  check(post && post[2].path === `apps/${fresh}` && post[2].source === `github.com/acme/tiles/${fresh}` && post[2].follow?.kind === 'branch' && post[2].owner === 'user:dev1',
    `POST /imports {source, path, follow, owner} (${JSON.stringify(post?.[2])})`);
  await waitFor(page, (t, p) => t.frameFor(p)?.testApi()?.layout === 'deployments', `apps/${fresh}`, { timeout: 15000, label: 'its window on the Deploy panel' });
  await waitFor(page, (t, p) => !!t.frameFor(p)?.testApi()?.deploy.panel()?.source()?.view, `apps/${fresh}`, { timeout: 15000, label: 'the Source section' });
  await settle(page);
  await ishot(page, `import-create-result-deploy-panel-${THEME}`, { fullPage: false });
  await fr(page, `apps/${fresh}`, (f) => f.closeTerminal());
  await closeTile(page, `apps/${fresh}`);
  fake.createDelay = 0;

  // a taken name: the blank tab's own refusal, in the dialog
  await openCreate(page);
  await waitSel(page, `${DLG} [role="tab"]`);
  await page.locator(`${DLG} [role="tab"]`, { hasText: 'Import from git' }).click();
  await waitSel(page, `${IMP} #src`);
  await page.locator(`${IMP} #src`).fill('github.com/acme/tiles/calendar');
  await waitSel(page, `${IMP} [data-found]`);
  await page.locator(`${IMP} #nm`).fill('dev1-notes');
  await page.locator(`${IMP} button[data-act="import"]`).click();
  await waitSel(page, `${IMP} [data-import-error]`, { timeout: 10000 });
  const taken = await page.locator(`${IMP} [data-import-error]`).innerText();
  check(/already exists/.test(taken), `a taken name: "${taken}"`);
  await ishot(page, `import-create-error-name-taken-${THEME}`, { fullPage: false });

  // 6. Escape closes
  await page.keyboard.press('Escape');
  await settle(page);
  check(!(await page.locator(IMP).count()) && !(await page.locator(DLG).count()), 'Escape closes the dialog');
  await sh(page, (t, tiles) => { t.setGeom(() => tiles); return t.flushSave(); }, saved);
  await closeCtx(ctx, page);

  // an older xbind: the route a plain 404 — the blank dialog exactly as before, no tabs
  const old = await login(browser, 'dev1', 'devpass123', { viewport: { width: 1400, height: 1000 } });
  await old.page.route('**/api/xbin/imports/**', (r) => r.fulfill({ status: 404, contentType: 'text/plain', body: '404 page not found\n' }));
  await openShell(old.page);
  await usePersonalScreen(old.page);
  await openCreate(old.page);
  await waitSel(old.page, `${DLG} input[name="name"]`);
  await old.page.waitForTimeout(500);
  check(!(await old.page.locator(`${DLG} [role="tab"]`).count()), 'an older xbind: no tabs, today\'s dialog');
  await ishot(old.page, `import-create-older-xbind-no-tabs-${THEME}`, { fullPage: false });
  await old.page.keyboard.press('Escape');
  await closeCtx(old.ctx, old.page);

  // 7. a phone
  const phone = await login(browser, 'dev1', 'devpass123', { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });
  await importFake(phone.page, { resolve: async (text) => answers[text] || { status: 422, body: { error: 'no' } } });
  await openShell(phone.page);
  await usePersonalScreen(phone.page);
  await openCreate(phone.page);
  await waitSel(phone.page, `${DLG} [role="tab"]`);
  await phone.page.locator(`${DLG} [role="tab"]`, { hasText: 'Import from git' }).click();
  await waitSel(phone.page, `${IMP} #src`);
  await phone.page.locator(`${IMP} #src`).fill('github.com/acme/tiles/calendar');
  await waitSel(phone.page, `${IMP} [data-found]`);
  const box = await phone.page.locator(`${IMP} .box`).boundingBox();
  check(box && box.x >= 0 && box.x + box.width <= 390, `390 px: the dialog inside the screen (${JSON.stringify(box)})`);
  await ishot(phone.page, `import-create-found-phone-390-${THEME}`, { fullPage: false });
  await phone.page.keyboard.press('Escape');
  await closeCtx(phone.ctx, phone.page);
  done();
}

module.exports = { importCreate };
