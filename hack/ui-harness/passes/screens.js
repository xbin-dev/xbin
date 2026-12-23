// hack/ui-harness/passes/screens.js — an organisation's screens in the shell (D55), as screenshots.
const { URL, log, login, closeCtx, settle, sh, waitFor, waitSel, openShell, sideView, shot, dumpSelects } = require('../lib');

// Org screens (D55): view bar → edit layout → draft → a competing save →
// conflict dialog → reload theirs; hide an org tab and reopen it from the
// sidebar; the share menu's replace target. dev1 is a devs org admin.
async function screens(browser) {
  const { ctx, page } = await login(browser, 'dev1', 'devpass123');
  const admin = await login(browser, 'admin', 'admin'); // the competing saver
  await openShell(page);
  const orgId = await sh(page, (t) => t.orgScreens.find((s) => s.org === 'devs')?.id);
  if (!orgId) { log('no devs org screen seeded'); await closeCtx(ctx, page); await closeCtx(admin.ctx, admin.page); return; }
  // a dirty draft from an earlier pass survives reloads by design — drop it so this pass starts in view mode
  await sh(page, (t, id) => { if (t.orgDraft(id)) t.dropOrgDraft(id); t.openOrgScreen(id); }, orgId);
  await waitSel(page, 'bx-shell .orgbar');
  await shot(page, 'orgscreen-view', { fullPage: false });
  // edit layout → add a tile from the sidebar → dirty draft
  await page.locator('bx-shell .orgbar button', { hasText: 'edit layout' }).click();
  await waitFor(page, (t, id) => !!t.orgDraft(id), orgId, { label: 'edit mode' });
  await sh(page, (t) => t.toggleTile('apps/offline'));
  await waitSel(page, '.card[data-path="apps/offline"]', { state: 'attached' });
  await shot(page, 'orgscreen-edit', { fullPage: false });
  // someone else saves first (admin, against the current rev) → our save conflicts
  const cur = await sh(page, (t, id) => t.orgScreens.find((s) => s.id === id).rev, orgId);
  const r = await admin.ctx.request.put(`${URL}/api/xbin/screens/org`, { data: { id: orgId, org: 'devs',
    tiles: [{ path: 'apps/pinned', x: 0, y: 0, w: 576, h: 384 }], rev: cur } });
  log('competing save:', r.status(), (await r.text()).slice(0, 120));
  // the users event refreshes the org screens → "newer version" note
  await waitFor(page, (t, a) => (t.orgScreens.find((s) => s.id === a.id)?.rev ?? 0) > a.cur, { id: orgId, cur }, { label: 'newer revision seen' });
  await shot(page, 'orgscreen-edit-newer', { fullPage: false });
  await page.locator('bx-shell .orgbar button', { hasText: 'Save and update' }).click();
  await waitSel(page, 'bx-dialog button:has-text("Reload theirs")');
  await shot(page, 'orgscreen-conflict', { fullPage: false });
  await page.locator('bx-dialog button', { hasText: 'Reload theirs' }).click();
  await waitFor(page, (t, id) => !t.orgDraft(id), orgId, { label: 'draft dropped after reload' });
  await shot(page, 'orgscreen-after-reload', { fullPage: false });
  // edit again and save cleanly
  await page.locator('bx-shell .orgbar button', { hasText: 'edit layout' }).click();
  await waitFor(page, (t, id) => !!t.orgDraft(id), orgId, { label: 'edit mode again' });
  await sh(page, (t) => t.toggleTile('apps/crawler'));
  await settle(page);
  const before = await sh(page, (t, id) => t.orgScreens.find((s) => s.id === id).rev, orgId);
  await page.locator('bx-shell .orgbar button', { hasText: 'Save and update' }).click();
  await waitFor(page, (t, a) => !t.orgDraft(a.id) && (t.orgScreens.find((s) => s.id === a.id)?.rev ?? 0) > a.before, { id: orgId, before }, { label: 'clean save published' });
  await shot(page, 'orgscreen-saved', { fullPage: false });
  // sidebar trees: shared folders (devs: Crawling; ws: Docs) + flat roots
  await shot(page, 'sidebar-trees', { fullPage: false, clip: { x: 0, y: 70, width: 230, height: 620 } });
  // curate devs' shared folders: ✎ → draft → new folder → file a tile → save
  await page.locator('bx-shell .sec[data-sec="tiles"] .group.owner', { hasText: 'devs' }).hover();
  await page.locator('bx-shell .sec[data-sec="tiles"] .group.owner', { hasText: 'devs' }).locator('button.pen').click();
  await waitSel(page, 'bx-shell .secbar button:has-text("Save for everyone")');
  await sh(page, (t) => {
    const ctx = t.folderCtx('org:devs');
    if (!ctx.folders.some((f) => f.id === 'f2')) ctx.mutate((fs) => [...fs, { id: 'f2', name: 'Pinned', icon: '📌', items: [] }]);
    t.fileInto('f2', 'apps/pinned', t.folderCtx('org:devs'));
  });
  await settle(page);
  await shot(page, 'sidebar-folders-edit', { fullPage: false, clip: { x: 0, y: 70, width: 230, height: 620 } });
  await page.locator('bx-shell .secbar button', { hasText: 'Save for everyone' }).click();
  await waitSel(page, 'bx-shell .secbar button:has-text("Save for everyone")', { state: 'detached' });
  await shot(page, 'sidebar-folders-saved', { fullPage: false, clip: { x: 0, y: 70, width: 230, height: 620 } });
  // hide the org tab → reopen from the sidebar entry
  await sh(page, (t, id) => t.hideOrgTab(id), orgId);
  await settle(page);
  await shot(page, 'orgtab-hidden', { fullPage: false });
  await sideView(page, 'screens');
  await page.locator('bx-shell .item.screen.org').first().click();
  await waitFor(page, (t, id) => t.activeScreen === id, orgId, { label: 'org screen reopened' });
  // share menu (replace target) as dev1 on a personal screen
  await sh(page, (t) => { t.setScreen(t.screens[0].id); return t.openSettings('screen'); });
  await waitSel(page, 'bx-shell bx-settings [data-setting="share"] select');
  await shot(page, 'share-menu', { fullPage: false });
  await dumpSelects(page, 'share-menu-selects', 'bx-shell bx-settings [data-setting="share"] select');
  await closeCtx(ctx, page);
  await closeCtx(admin.ctx, admin.page);
}

module.exports = { screens };
