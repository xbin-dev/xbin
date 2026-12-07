// hack/ui-harness/passes/importadmin.js — the admin console's Imported
// tiles section (D290, ui.md §C), workspace → settings, the imports API and
// the `imports` key of /workspace-settings answered by ../import-fake.js:
//   - the defaults as read (Install by themselves, a day's wait, checked
//     every day); Tell tile managers saves the whole object and turns the
//     wait off; Check every → week saves too;
//   - the table: each tile's source, version and state in words (Up to
//     date, Installs in 19 hours, Waiting for a person, Held, Failed, Can't
//     reach the repository, Pinned); Check on every row; Update now where
//     the item says the admin may and a version waits; each sends its
//     request;
//   - a phone (390 px): the table as labelled lines, nothing wider than the
//     screen;
//   - an older xbind (no `imports` key, no /imports): no section, the rest
//     of the tab as before.
const { URL, login, closeCtx, settle, waitSel, gotoTab, checker, THEME } = require('../lib');
const { importFake, fixtures, ishot } = require('../import-fake');

const SEC = 'bx-admin-imports';

async function importAdmin(browser) {
  const { check, done } = checker('import-admin');
  const F = await fixtures();
  const shift = (it) => JSON.parse(JSON.stringify(it), (k, v) => (typeof v === 'string' && /^\d{4}-\d\d-\d\dT[\d:.]+Z$/.test(v) ? new Date(Date.parse(v) - F.NOW + Date.now()).toISOString() : v));
  const seed = (fake) => {
    const S = F.STATES;
    fake.set('apps/calendar', shift(S.available()));
    fake.set('apps/notes', shift(F.item({ import: { spec: 'github.com/acme/notes', url: 'https://github.com/acme/notes', folder: '', follow: { kind: 'pin', name: 'v2.0.0' },
      current: { commit: F.C.newer, tag: 'v2.0.0', subject: 'Release 2.0.0', at: F.at(-4 * 1440), by: 'user:ana' } } })));
    fake.set('apps/board', shift(S.failed()));
    fake.set('apps/wiki', shift(S.waiting()));
    fake.set('apps/chat', shift(S.checkFailed()));
    fake.set('apps/held', shift(S.held()));
    fake.set('apps/todo', shift({ ...S.upToDate(), can: { ...F.writer } }));
  };
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 1000 } });
  const fake = await importFake(page);
  seed(fake);
  await gotoTab(page, 'settings', 'Imported tiles');
  await waitSel(page, `${SEC} table[data-imports]`, { timeout: 15000 });

  const mode = () => page.locator(`${SEC} input[name="mode"]:checked`).getAttribute('value');
  check((await mode()) === 'auto', 'the defaults as read: Install by themselves');
  check((await page.locator(`${SEC} #wait`).inputValue()) === '24h' && (await page.locator(`${SEC} #every`).inputValue()) === '24h', 'a day\'s wait, checked every day');
  const rows = await page.locator(`${SEC} tr[data-import]`).evaluateAll((trs) => trs.map((tr) => [tr.dataset.import, tr.querySelector('td.st').textContent.trim(), [...tr.querySelectorAll('td.acts button')].map((b) => b.textContent.trim())]));
  const want = { 'apps/calendar': 'Installs in 19 hours', 'apps/notes': 'Pinned', 'apps/board': 'Failed', 'apps/wiki': 'Waiting for a person', 'apps/chat': 'Can\'t reach the repository', 'apps/held': 'Held', 'apps/todo': 'Up to date' };
  for (const [tile, st, acts] of rows) check(st === want[tile], `${tile}: "${st}"`);
  check(JSON.stringify(rows.find((r) => r[0] === 'apps/calendar')?.[2]) === JSON.stringify(['Check', 'Update now']), 'a version waiting: Check and Update now');
  check(JSON.stringify(rows.find((r) => r[0] === 'apps/todo')?.[2]) === JSON.stringify(['Check']), 'up to date, and not this admin\'s to update: Check alone');
  check(!/·/.test(await page.locator(SEC).innerText()), 'no middle dot in the section');
  await ishot(page, `import-admin-${THEME}`, { fullPage: true });

  await page.locator(`${SEC} input[name="mode"][value="notify"]`).check();
  await page.waitForTimeout(400);
  const put1 = fake.calls.filter(([m, p]) => m === 'PUT' && p === '/workspace-settings').pop();
  check(JSON.stringify(put1?.[2]) === JSON.stringify({ imports: { mode: 'notify', wait: '24h', every: '24h' } }), `Tell tile managers saves the whole object (${JSON.stringify(put1?.[2])})`);
  await waitSel(page, `${SEC} #wait:disabled`, { timeout: 5000, state: 'attached' });
  check(true, 'and the wait no longer applies');
  await page.locator(`${SEC} #every`).selectOption('168h');
  await page.waitForTimeout(400);
  const put2 = fake.calls.filter(([m, p]) => m === 'PUT' && p === '/workspace-settings').pop();
  check(put2?.[2]?.imports?.every === '168h' && put2[2].imports.mode === 'notify', `Check every → week (${JSON.stringify(put2?.[2])})`);
  await ishot(page, `import-admin-defaults-notify-${THEME}`, { fullPage: false });

  await page.locator(`${SEC} tr[data-import="apps/chat"] button[data-act="check"]`).click();
  await page.waitForTimeout(300);
  check(fake.calls.some(([m, p, b]) => p === '/imports/check' && b.tile === 'apps/chat'), 'Check sends POST /imports/check');
  await page.locator(`${SEC} tr[data-import="apps/calendar"] button[data-act="update"]`).click();
  await page.waitForTimeout(300);
  const u = fake.calls.find(([m, p, b]) => p === '/imports/update' && b.tile === 'apps/calendar');
  check(u && u[2].to === F.C.next && u[2].expect === F.C.cur, `Update now sends the waiting version (${JSON.stringify(u?.[2])})`);
  await closeCtx(ctx, page);

  // a phone
  // a 390 px page, as the console's frame is on a phone (the console's own document has no viewport
  // meta: a mobile browser would lay it out 980 px wide when opened by itself)
  const phone = await login(browser, 'admin', 'admin', { viewport: { width: 390, height: 844 } });
  seed(await importFake(phone.page));
  await gotoTab(phone.page, 'settings', 'Imported tiles');
  await waitSel(phone.page, `${SEC} table[data-imports]`, { timeout: 15000 });
  const wide = await phone.page.evaluate((sec) => {
    const out = [];
    const walk = (root) => { for (const el of root.querySelectorAll('*')) { const r = el.getBoundingClientRect(); if (r.width && r.right > innerWidth + 1) out.push(`${el.tagName}.${el.className}`); if (el.shadowRoot) walk(el.shadowRoot); } };
    const find = (root) => { for (const el of root.querySelectorAll('*')) { if (el.tagName.toLowerCase() === sec) return el; if (el.shadowRoot) { const f = find(el.shadowRoot); if (f) return f; } } return null; };
    const s = find(document);
    if (s) walk(s.shadowRoot);
    return s ? out : ['no section'];
  }, SEC);
  check(wide.length === 0, `390 px: nothing wider than the screen (${wide.slice(0, 4).join(', ')})`);
  await phone.page.locator(SEC).scrollIntoViewIfNeeded();
  await ishot(phone.page, `import-admin-phone-390-${THEME}`, { fullPage: true });
  await closeCtx(phone.ctx, phone.page);

  // an older xbind: no key, no route
  const old = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 900 } });
  await old.page.route('**/api/xbin/imports**', (r) => r.fulfill({ status: 404, contentType: 'text/plain', body: '404 page not found\n' }));
  // and its settings without the key (this xbind's own carry it)
  await old.page.route('**/api/xbin/workspace-settings', async (r) => {
    if (r.request().method() !== 'GET') return r.continue();
    const res = await r.fetch();
    const d = await res.json().catch(() => ({}));
    delete d.imports;
    return r.fulfill({ response: res, json: d });
  });
  await gotoTab(old.page, 'settings', 'Terminals');
  await settle(old.page);
  await old.page.waitForTimeout(500);
  check(!(await old.page.locator(SEC).count()) && !(await old.page.locator('text=Imported tiles').count()), 'an older xbind: no Imported tiles section');
  check((await old.page.locator('[data-setting-card="baseAutoUpdate"]').count()) === 1, 'the rest of the tab as before');
  await closeCtx(old.ctx, old.page);
  done();
}

module.exports = { importAdmin };
