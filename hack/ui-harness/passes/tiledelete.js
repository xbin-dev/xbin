// hack/ui-harness/passes/tiledelete.js — the shell's Admin ▸ Delete… (D351,
// phase 3), end to end on a fresh instance, the keyboard alone where a
// person would use it:
//   1. dev1 — a manager of org:devs' tiles, no workspace admin — opens a
//      provider tile's menu with the keyboard, Admin ▸ Delete…: the plan
//      before anything is typed (what stops; the consumer's binding and the
//      grant, both by name; the wipe's date; what is never held), no "Wipe
//      now" (an admin's); a partial path, Enter in the field and Enter on
//      the focused button delete nothing; the full path and Space do
//   2. the card leaves every screen it was on (its place kept), the
//      sidebar doesn't list it, the record stands, the binding is gone; a
//      notice with Undo; Undo restores it in place — the card back where it
//      was, the binding and the grant re-applied
//   2b. a manager who is no admin, once the notice is gone (nx-fix-b B1, B2):
//      the provider's llm slot bound to the LLM connector (a workspace
//      admin's binding); dev1 deletes it, dismisses the notice, finds it
//      again from xbind's inbox row (its link the deleted tiles page, never
//      the admin console), and restores it on /xbin/deleted — Restore alone
//      offered; the checklist ticks the binding and grant dev1 may re-apply
//      and lists the LLM connector's binding apart, for an admin, unticked;
//      Re-apply puts back the rest and leaves it unbound
//   3. the refusals, shown before anything can be typed: a tile holding
//      another, a system component, a delete under way (the preview
//      stubbed); an older xbind (the route answering a plain 404)
//   4. an admin is offered "Wipe now instead of in 7 days": a second typed
//      confirmation; the delete goes with wipe "now", and its notice has no
//      Undo
//   5. screenshots: 1440×900 and 2560×1440 at 1.5×, both themes, 390 px
const path = require('path');
const { URL, fs, sleep, login, closeCtx, settle, sh, waitFor, waitSel, openShell, usePersonalScreen, shot, checker } = require('../lib');

const WS = process.env.WS || '';
const PROV = 'apps/tdprov', CONS = 'apps/tdcons', NEST = 'apps/tdnest', OTHER = 'apps/tdother';

const dlg = (page) => sh(page, (t) => t.deleteDialog());
const dlgState = (page) => sh(page, (t) => t.deleteDialog()?.state ?? null);

async function fixtures(request) {
  const api = async (m, p, data) => {
    const r = await request.fetch(`${URL}/api/xbin${p}`, { method: m, data });
    return { status: r.status(), body: await r.json().catch(() => null) };
  };
  for (const [p, title] of [[PROV, 'td provider'], [CONS, 'td consumer'], [NEST, 'td nest'], [OTHER, 'td other']]) {
    const r = await api('POST', '/create', { path: p, owner: 'org:devs', title });
    if (r.status >= 300 && !/exists/.test(JSON.stringify(r.body))) throw new Error(`create ${p}: ${r.status} ${JSON.stringify(r.body)}`); // (a rerun on a kept instance: there)
  }
  // a tile inside another: made on disk (xbind's create refuses a path inside a tile), as a terminal would
  fs.mkdirSync(path.join(WS, NEST, 'inner'), { recursive: true });
  fs.writeFileSync(path.join(WS, NEST, 'inner', 'xbin.json'), '{}\n');
  fs.writeFileSync(path.join(WS, NEST, 'inner', 'index.html'), '<!doctype html><title>inner</title>\n');
  fs.writeFileSync(path.join(WS, PROV, 'xbin.json'), '{\n  "provides": { "tdsvc": { "kind": "http", "service": "tdsvc" } },\n  "interfaces": { "llm": { "kind": "http", "service": "openai" } }\n}\n');
  fs.writeFileSync(path.join(WS, CONS, 'xbin.json'), '{\n  "interfaces": { "tdsvc": { "kind": "http", "service": "tdsvc" } }\n}\n');
  const deadline = Date.now() + 30000;
  for (;;) { // the watcher reads the manifests: the consumer's slot waits to be bound
    const b = await api('GET', '/bindings');
    const has = (c, slot) => (b.body?.pending ?? []).some((p) => p.component === c && p.slot === slot) || b.body?.bindings?.[c]?.[slot];
    if (has(CONS, 'tdsvc') && has(PROV, 'llm')) break;
    if (Date.now() > deadline) throw new Error('the consumer\'s slot never showed up');
    await sleep(200);
  }
  for (;;) {
    const c = await api('GET', '/components');
    if ((c.body ?? []).some((x) => x.path === `${NEST}/inner`)) break;
    if (Date.now() > deadline) throw new Error('the nested tile never showed up');
    await sleep(200);
  }
  const bind = await api('POST', '/bindings', { component: CONS, slot: 'tdsvc', provider: PROV });
  if (bind.status >= 300) throw new Error(`bind: ${bind.status} ${JSON.stringify(bind.body)}`);
  const grant = await api('POST', '/grants', { from: CONS, target: PROV, role: 'reader' });
  if (grant.status >= 300) throw new Error(`grant: ${grant.status} ${JSON.stringify(grant.body)}`);
  await bindLLM(api);
  return api;
}

// the provider's llm slot bound to the LLM connector: a workspace admin's binding (D226), which dev1 may not make
async function bindLLM(api) {
  const r = await api('POST', '/bindings', { component: PROV, slot: 'llm', provider: 'xbin:llm', add: true });
  if (r.status >= 300 && !/duplicate/.test(JSON.stringify(r.body))) throw new Error(`bind llm: ${r.status} ${JSON.stringify(r.body)}`);
}
const llmBound = async (api) => JSON.stringify((await api('GET', '/bindings')).body?.bindings?.[PROV]?.llm ?? null).includes('xbin:llm');

const bound = async (api) => {
  const b = await api('GET', '/bindings');
  return JSON.stringify(b.body?.bindings?.[CONS]?.tdsvc ?? null).includes(PROV);
};
const granted = async (api) => {
  const g = await api('GET', '/grants');
  return (g.body?.grants ?? g.body ?? []).some?.((x) => x.from === CONS && x.target === PROV && x.role === 'reader') ?? false;
};

// the tile menu of a card, by the keyboard: its ⋯ button, End (Admin), → (into it), ↓ to a line, Enter
async function menuLine(page, p, label) {
  await page.locator(`.card[data-path="${p}"] .head button[aria-label="tile menu"]`).focus();
  await page.keyboard.press('Enter');
  await waitSel(page, 'bx-menu .it');
  await page.keyboard.press('End');
  await page.keyboard.press('ArrowRight');
  await sleep(200);
  for (let i = 0; i < 8; i++) {
    const at = await sh(page, () => document.querySelector('bx-shell').shadowRoot.querySelector('bx-menu')?.shadowRoot?.activeElement?.querySelector('.lb')?.textContent ?? '');
    if (at === label) { await page.keyboard.press('Enter'); return true; }
    await page.keyboard.press('ArrowDown');
  }
  await page.keyboard.press('Escape');
  return false;
}

async function tileDelete(browser) {
  const { check, done } = checker('tile-delete');
  const admin = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
  const api = await fixtures(admin.ctx.request);
  check(await bound(api) && await granted(api), 'fixtures: the consumer bound to the provider, and granted it');

  // ---- 1. dev1 deletes the provider, the keyboard alone ----
  const dev = await login(browser, 'dev1', 'devpass123', { viewport: { width: 1440, height: 900 } });
  const page = dev.page;
  const deletes = [];
  page.on('request', (r) => { if (r.method() === 'POST' && r.url().endsWith('/api/xbin/tiles/delete')) deletes.push(r.postDataJSON()); });
  await openShell(page);
  const s1 = await sh(page, (t) => t.usePersonalScreen());
  await sh(page, (t, p) => t.setGeom(() => [{ path: p, x: 0, y: 0, w: 576, h: 384 }]), PROV);
  // the same tile on a second screen: it leaves every one
  const s2 = await sh(page, (t) => t.addScreen('canvas'));
  await sh(page, (t, p) => t.setGeom(() => [{ path: p, x: 96, y: 48, w: 480, h: 336 }]), PROV);
  await sh(page, (t, id) => t.setScreen(id), s1);
  await waitSel(page, `.card[data-path="${PROV}"] bx-frame`, { state: 'attached' });
  const place = await sh(page, (t, p) => t.openTiles.find((o) => o.path === p), PROV);
  check(await menuLine(page, PROV, 'Delete…'), 'the tile menu, by the keyboard: Admin ▸ Delete…');
  await waitFor(page, (t) => t.deleteDialog()?.state === 'ready', null, { label: 'the dialog\'s plan', timeout: 15000 });
  const m = (await dlg(page)).model;
  check(m.consumers.some((b) => b.consumer === CONS && b.slot === 'tdsvc'), `the plan names the binding to it: ${CONS} tdsvc`);
  check(m.grants.some((g) => g.from === CONS && g.target === PROV), `…and the grant, by name`);
  check(/^\w{3} \d+ \w{3} \d{4}$/.test(await page.locator('bx-tile-delete [data-wipe-date]').innerText()), 'the wipe\'s date, absolute');
  check(await page.locator('bx-tile-delete [data-not-held] li').count() > 0, 'what is never held or wiped');
  check(!(await dlg(page)).wipeNowOffered && await page.locator('bx-tile-delete [data-wipe-now]').count() === 0, 'a manager who is no admin is not offered wipe now');
  check(await page.locator('bx-tile-delete [data-delete]').isDisabled(), 'Delete is disabled before the path is typed');
  const focused = () => page.evaluate(() => {
    let a = document.activeElement;
    while (a?.shadowRoot?.activeElement) a = a.shadowRoot.activeElement;
    return a ? (a.id || a.dataset?.delete !== undefined && 'delete' || a.dataset?.close !== undefined && 'close' || a.tagName) : '';
  });
  check(await focused() === 'typed', 'the typed field has the focus, never the destructive button');
  await shot(page, 'tile-delete-plan-1440-dark', { fullPage: false });
  await page.keyboard.type(PROV.slice(0, -1));
  await page.keyboard.press('Enter');
  await sleep(300);
  check(!(await dlg(page)).canDelete && await dlgState(page) === 'ready' && deletes.length === 0, 'a partial path and Enter: nothing');
  await page.keyboard.type(PROV.slice(-1));
  await page.keyboard.press('Enter');
  await sleep(800); // past the armed button's wait
  check((await dlg(page)).canDelete && deletes.length === 0, 'the full path typed, Enter in the field: still nothing sent');
  await page.keyboard.press('Tab'); // Cancel
  await page.keyboard.press('Tab'); // Delete
  check(await focused() === 'delete', 'Tab, Tab: the Delete button');
  await page.keyboard.press('Enter');
  await sleep(400);
  check(deletes.length === 0 && await dlgState(page) === 'ready', 'Enter on the focused Delete button: never a delete');
  await page.keyboard.press('Space');
  await waitFor(page, (t) => !t.deleteDialog(), null, { label: 'the dialog closed after the delete', timeout: 20000 });
  check(deletes.length === 1 && deletes[0].tile === PROV && deletes[0].confirm === PROV && !deletes[0].wipe, `Space deletes: ${JSON.stringify(deletes)}`);

  // ---- 2. gone from every screen; the notice; Undo ----
  await waitFor(page, (t, p) => t.goneTiles.includes(p), PROV, { label: 'the tile known gone' });
  check(await page.locator(`.card[data-path="${PROV}"]`).count() === 0, 'its card left this screen');
  check(!!(await sh(page, (t, p) => t.openTiles.find((o) => o.path === p), PROV)), '…its place kept in the screen');
  await sh(page, (t, id) => t.setScreen(id), s2);
  await settle(page); await sleep(300);
  check(await page.locator(`.card[data-path="${PROV}"]`).count() === 0, 'and from the other screen it was on');
  await sh(page, (t, id) => t.setScreen(id), s1);
  check(await page.locator(`bx-side .item[data-path="${PROV}"]`).count() === 0, 'the sidebar doesn\'t list it');
  const recs = (await api('GET', '/tiles/deleted')).body?.deleted ?? [];
  check(recs.some((r) => r.tile === PROV && r.state === 'deleted' && r.by?.user === 'dev1'), 'the record stands, by dev1');
  check(!(await bound(api)), 'the consumer\'s binding is gone');
  await waitSel(page, `[data-deleted-notice="${PROV}"]`);
  check(/was deleted\. Its data is held until .* then wiped\./.test(await page.locator(`[data-deleted-notice="${PROV}"] .txt`).innerText()), 'a notice says when its data is wiped');
  await shot(page, 'tile-delete-notice-1440-dark', { fullPage: false });
  check(!new globalThis.URL(page.url()).searchParams.get('tile'), `the page's address names no deleted tile (${page.url()})`);
  // a link to it (a bookmark, an inbox row) on a new page: the notice stands as long as the record does, and the strip says it was deleted
  await page.goto(`${URL}/?tile=${encodeURIComponent(PROV)}`);
  await waitFor(page, (t) => !!t && t.screens.length > 0, null, { timeout: 15000, label: 'shell again' });
  await waitSel(page, `[data-deleted-notice="${PROV}"] [data-undo]`);
  check(await page.locator(`.card[data-path="${PROV}"]`).count() === 0, 'a new page: still no card, the notice still there');
  await waitFor(page, (t, p) => (t.routeMessage ?? []).some((m) => m.includes(p) && / was deleted on .* by dev1\. It can be restored in place until /.test(m)), PROV,
    { label: 'the link\'s strip says it was deleted' }).then(() => check(true, 'a link to the deleted tile: the strip says it was deleted, by whom, and until when it can be restored'),
    async () => check(false, `a link to the deleted tile: ${JSON.stringify(await sh(page, (t) => t.routeMessage))}`));
  await shot(page, 'tile-delete-link-1440-dark', { fullPage: false });
  await page.locator(`[data-deleted-notice="${PROV}"] [data-undo]`).focus();
  await page.keyboard.press('Enter');
  await waitSel(page, `[data-restored="${PROV}"]`, { timeout: 20000 });
  const outcome = await page.locator(`[data-restored="${PROV}"] .txt`).innerText();
  check(/is back where it was\..*1 binding and 1 grant re-applied/.test(outcome), `Undo: back, re-applied (${outcome})`);
  await waitSel(page, `.card[data-path="${PROV}"]`, { state: 'attached', timeout: 15000 });
  const back = await sh(page, (t, p) => t.openTiles.find((o) => o.path === p), PROV);
  check(back && back.x === place.x && back.y === place.y && back.w === place.w, `the card is back where it was (${JSON.stringify(back)})`);
  check(await bound(api) && await granted(api), 'the binding and the grant are back');
  check(!(await sh(page, (t, p) => (t.routeMessage ?? []).some((m) => m.includes(p)), PROV)), 'the link\'s strip goes with Undo');
  check((((await api('GET', '/tiles/deleted')).body?.deleted) ?? []).every((r) => r.tile !== PROV), 'no record left');
  await shot(page, 'tile-delete-undone-1440-dark', { fullPage: false });
  check(!(await llmBound(api)) && /Only a workspace admin puts this back: .*xbin:llm/.test(outcome),
    `Undo left the LLM connector's binding for an admin, and said so (${outcome})`);

  // ---- 2b. a manager who is no admin, once the notice is gone: the inbox row, /xbin/deleted, Restore ----
  await bindLLM(api);
  check(await llmBound(api), 'an admin bound the provider\'s llm slot to the LLM connector again');
  let del2 = null;
  for (let i = 0; i < 50; i++) { del2 = await dev.ctx.request.post(`${URL}/api/xbin/tiles/delete`, { data: { tile: PROV, confirm: PROV } }); if (del2.status() !== 409) break; await sleep(200); }
  const id2 = (await del2.json().catch(() => null))?.id ?? '';
  check(del2.ok() && !!id2, `dev1 deletes ${PROV} again (${del2.status()})`);
  await page.goto(`${URL}/`);
  await waitFor(page, (t) => !!t && t.screens.length > 0, null, { timeout: 15000, label: 'shell again' });
  await waitSel(page, `[data-deleted-notice="${PROV}"] [data-dismiss]`);
  await page.locator(`[data-deleted-notice="${PROV}"] [data-dismiss]`).click();
  await sleep(300);
  check(await page.locator(`[data-deleted-notice="${PROV}"]`).count() === 0, 'dismissed: no notice, no Undo');
  let row = null;
  for (let i = 0; i < 75 && !row; i++) {
    const r = await dev.ctx.request.get(`${URL}/api/xbin/notifications?view=all&limit=500`);
    row = ((r.ok() ? (await r.json()).items : null) ?? []).find((x) => x.kind === 'tile.deleted' && String(x.link ?? '').includes(id2)) ?? null;
    if (!row) await sleep(200);
  }
  check(!!row && row.link === `xbin/deleted#deleted=${id2}` && !/admin console/.test(row.body ?? '') && /\/xbin\/deleted/.test(row.body ?? ''),
    `xbind's inbox row for dev1 names the deleted tiles page, never the admin console (${JSON.stringify(row && { link: row.link, body: row.body })})`);
  await page.goto(`${URL}/xbin/inbox`);
  await page.locator(`bx-inbox[page] .row .open[data-id="${row?.id}"]`).click();
  await page.waitForURL((u) => u.pathname === '/xbin/deleted', { timeout: 15000 }).catch(() => {});
  check(new globalThis.URL(page.url()).pathname === '/xbin/deleted', `the row opens /xbin/deleted (${page.url()})`);
  const dp = (fn, arg) => page.evaluate(([src, a]) => new Function('t', 'arg', `return (${src})(t, arg)`)(document.querySelector('bx-deleted-page')?.testApi?.() ?? null, a), [fn.toString(), arg ?? null]);
  const dpWait = async (fn, arg, label) => { for (let i = 0; i < 150; i++) { if (await dp(fn, arg).catch(() => false)) return true; await sleep(100); } check(false, `waited: ${label}`); return false; };
  await dpWait((t, id) => t?.list()?.state === 'ready' && t.list().hit === id, id2, 'the page, at the record');
  const acts = await dp((t) => t.list().acts);
  check(!(await dp((t) => t.admin)) && acts.filter((a) => a.startsWith(`${id2}:`)).join(',') === `${id2}:restore`,
    `the page for a manager who is no admin: the record opened, Restore alone (${acts.join(', ')})`);
  check(!(await page.locator('bx-deleted-page').innerText()).includes('·'), 'no "·" on the page');
  await shot(page, 'tile-delete-page-manager-1440-dark', { fullPage: false });
  await page.locator(`tr[data-rec="${id2}"] [data-act="restore"]`).click();
  await dpWait((t) => t.list().sheet()?.kind === 'restored', null, 'the restored sheet');
  const offer = await dp((t) => t.list().sheet().rows);
  const llmRow = offer.find((r) => r.of === 'binding' && r.line?.provider === 'xbin:llm');
  check(!!llmRow && llmRow.kind === 'admin' && llmRow.needsAdmin && !llmRow.checked, `the LLM connector's binding: apart, for an admin, never ticked (${JSON.stringify(llmRow)})`);
  check(offer.filter((r) => r.kind === 'binding' || r.kind === 'grant').length === 2 && offer.filter((r) => r.kind === 'binding' || r.kind === 'grant').every((r) => r.checked),
    `what dev1 may re-apply is ticked: the consumer's binding and the grant (${JSON.stringify(offer.map((r) => [r.kind, r.of, r.checked]))})`);
  check(await page.locator('bx-deleted-sheet [data-needs-admin-head]').count() === 1, 'the sheet says "Needs a workspace admin"');
  await shot(page, 'tile-delete-page-restored-1440-dark', { fullPage: false });
  await page.locator('bx-deleted-sheet [data-reapply-go]').click();
  await dpWait((t) => !!t.list().sheet()?.results, null, 'the re-apply');
  check(await bound(api) && await granted(api) && !(await llmBound(api)), 'Re-apply: the binding and the grant back; the LLM connector\'s binding left for an admin');
  check((((await api('GET', '/tiles/deleted')).body?.deleted) ?? []).every((r) => r.tile !== PROV), 'no record left');
  await page.goto(`${URL}/`);
  await waitFor(page, (t) => !!t && t.screens.length > 0, null, { timeout: 15000, label: 'shell again' });

  // ---- 3. refusals, before anything is typed ----
  await sh(page, (t, p) => t.openDelete(p), NEST);
  await waitFor(page, (t) => t.deleteDialog()?.state === 'refused', null, { label: 'nested: refused' });
  check(/holds other tiles/.test(await page.locator('bx-tile-delete [data-refusal]').innerText()) && await page.locator('bx-tile-delete #typed').count() === 0,
    'a tile holding another: refused, no field to type in');
  await shot(page, 'tile-delete-refused-nested', { fullPage: false });
  await page.keyboard.press('Escape');
  await waitFor(page, (t) => !t.deleteDialog(), null, { label: 'closed' });
  const previewURL = (u) => u.pathname.endsWith('/api/xbin/tiles/delete-preview');
  await page.route(previewURL, (r) => r.fulfill({ status: 200, contentType: 'application/json',
    body: JSON.stringify({ tile: OTHER, refusal: `${OTHER}: a delete or restore of it is under way (d20261216T120000Z-0123abcd)` }) }));
  await sh(page, (t, p) => t.openDelete(p), OTHER);
  await waitFor(page, (t) => t.deleteDialog()?.state === 'refused', null, { label: 'under way: refused' });
  check(/under way/.test(await page.locator('bx-tile-delete [data-refusal]').innerText()) && /Try again/.test(await page.locator('bx-tile-delete .box').innerText()),
    'a delete under way: said, with what to do (the preview stubbed)');
  await page.keyboard.press('Escape');
  await page.unroute(previewURL);
  await page.route(previewURL, (r) => r.fulfill({ status: 404, contentType: 'text/plain', body: '404 page not found\n' }));
  await sh(page, (t, p) => t.openDelete(p), OTHER);
  await waitFor(page, (t) => t.deleteDialog()?.state === 'missing', null, { label: 'an older xbind' });
  check(/does not offer deleting tiles yet/.test(await page.locator('bx-tile-delete [data-missing]').innerText()), 'an older xbind (a plain 404): "does not offer … yet"');
  await page.keyboard.press('Escape');
  await page.unroute(previewURL);
  await waitFor(page, (t) => !t.deleteDialog(), null, { label: 'closed' });

  // ---- 5a. a phone ----
  await page.setViewportSize({ width: 390, height: 844 });
  await sleep(400);
  await sh(page, (t, p) => t.openDelete(p), OTHER);
  await waitFor(page, (t) => t.deleteDialog()?.state === 'ready', null, { label: 'the plan on a phone' });
  const fits = await page.evaluate(() => {
    const box = document.querySelector('bx-shell').shadowRoot.querySelector('bx-tile-delete').shadowRoot.querySelector('.box').getBoundingClientRect();
    return box.left >= 0 && box.right <= innerWidth && document.documentElement.scrollWidth <= innerWidth;
  });
  check(fits, 'at 390 px the dialog fits, no sideways scroll');
  await shot(page, 'tile-delete-plan-390-dark', { fullPage: false });
  await page.keyboard.press('Escape');
  await closeCtx(dev.ctx, page);

  // ---- 4. an admin: wipe now, a second typed confirmation; a system component refused ----
  const ap = admin.page;
  await openShell(ap);
  await usePersonalScreen(ap);
  await sh(ap, (t) => t.openDelete('xbin/wsagent'));
  await waitFor(ap, (t) => t.deleteDialog()?.state === 'refused', null, { label: 'a system component: refused' });
  check(/system component/.test(await ap.locator('bx-tile-delete [data-refusal]').innerText()) && /Switch it off instead/.test(await ap.locator('bx-tile-delete .box').innerText()),
    'a system component: refused, "switch it off instead"');
  await ap.keyboard.press('Escape');
  await waitFor(ap, (t) => !t.deleteDialog(), null, { label: 'closed' });
  const adeletes = [];
  ap.on('request', (r) => { if (r.method() === 'POST' && r.url().endsWith('/api/xbin/tiles/delete')) adeletes.push(r.postDataJSON()); });
  await sh(ap, (t, p) => t.openDelete(p), OTHER);
  await waitFor(ap, (t) => t.deleteDialog()?.state === 'ready', null, { label: 'the admin\'s plan' });
  const box = ap.locator('bx-tile-delete');
  check(await box.locator('[data-wipe-now]').count() === 1 && !(await box.locator('[data-wipe-now]').isChecked()), 'an admin is offered "Wipe now instead of in 7 days", unticked');
  await box.locator('#typed').fill(OTHER);
  await box.locator('[data-wipe-now]').check();
  await settle(ap);
  check(/wipe it now/.test(await box.locator('[data-wipe-words]').innerText()) && /cannot be undone/.test(await box.locator('[data-wipe-words]').innerText()), 'ticked: the plain words of what it destroys');
  check(!(await sh(ap, (t) => t.deleteDialog().canDelete)), 'the path typed once is not enough');
  check(/Delete and wipe now/.test(await box.locator('[data-delete]').innerText()), 'the button says it');
  await box.locator('#typed2').fill(OTHER);
  await sleep(800);
  check(await sh(ap, (t) => t.deleteDialog().canDelete), 'typed twice: it may go');
  await shot(ap, 'tile-delete-wipenow-1440-dark', { fullPage: false });
  await box.locator('[data-delete]').click();
  await waitFor(ap, (t) => !t.deleteDialog(), null, { label: 'deleted', timeout: 20000 });
  check(adeletes.length === 1 && adeletes[0].wipe === 'now' && adeletes[0].confirmWipe === OTHER, `sent with wipe now and the second confirmation (${JSON.stringify(adeletes)})`);
  await waitSel(ap, `[data-deleted-notice="${OTHER}"]`);
  const note = ap.locator(`[data-deleted-notice="${OTHER}"]`).first(); // the newest (a kept instance's rerun holds an earlier record of the path too)
  check(await note.locator('[data-undo]').count() === 0 && /wiped now/.test(await note.innerText()),
    'a wipe asked at once: its notice has no Undo');
  await closeCtx(admin.ctx, ap);

  // ---- 5b. the dialog in both themes, on a big screen at 1.5× ----
  for (const theme of ['light', 'dark']) {
    const c = await login(browser, 'dev1', 'devpass123', { viewport: { width: 2560, height: 1440 }, deviceScaleFactor: 1.5, colorScheme: theme });
    await openShell(c.page);
    await usePersonalScreen(c.page);
    await sh(c.page, (t, p) => t.openDelete(p), PROV);
    await waitFor(c.page, (t) => t.deleteDialog()?.state === 'ready', null, { label: `plan, ${theme}` });
    await c.page.locator('bx-tile-delete #typed').fill(PROV);
    await sleep(700);
    await shot(c.page, `tile-delete-plan-2560x1.5-${theme}`, { fullPage: false });
    await c.page.keyboard.press('Escape');
    if (theme === 'light') {
      await c.page.setViewportSize({ width: 1440, height: 900 });
      await sh(c.page, (t, p) => t.openDelete(p), PROV);
      await waitFor(c.page, (t) => t.deleteDialog()?.state === 'ready', null, { label: 'plan, light, 1440' });
      await shot(c.page, 'tile-delete-plan-1440-light', { fullPage: false });
      await c.page.setViewportSize({ width: 390, height: 844 });
      await sleep(300);
      await shot(c.page, 'tile-delete-plan-390-light', { fullPage: false });
      await c.page.keyboard.press('Escape');
    }
    await closeCtx(c.ctx, c.page);
  }
  done();
}

module.exports = { tileDelete };
