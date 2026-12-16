// hack/ui-harness/passes/settingswindow.js — covers D341: the settings
// window, xbind's <bx-settings> (/vendor/bx-settings.js), hooked by the
// shell (shell/shell-settings.js), with the shell's sections in it:
//   1. 2560×1440, the admin: the chip opens a dialog of 1120 × 780 in the
//      middle of the page, its filter focused; the navigation's groups —
//      You, and Workspace for an admin — and their sections in order;
//      every section draws its controls (the segmented controls, the font
//      size's stepper, the grid scale's slider, the password form, the
//      devices table's Add a device, the sign-ins list, the dismissed row,
//      this screen's rows, the admin console's link); no "·" in it anywhere;
//   2. the navigation by click, and by the arrow keys, Home and End;
//   3. a change in the window takes effect as the menu's did: the theme
//      (the page restyles, the prefs key is written, then deleted), the
//      density (32 px rows, the window's too), the font size (the shell
//      zoomed, the window still inside the page, saved, reset), the grid
//      scale (this browser's, reset), what was dismissed (the count on the
//      navigation, Show dismissed brings it all back);
//   4. the filter: "density" leaves Appearance's Density row, the other
//      sections dimmed; "password" the Account section's; a word nothing
//      has says so; Esc clears it first and the window stays;
//   5. Esc and the scrim close it, the chip has the focus again; Esc in a
//      password field with text takes the text back first; Tab stays
//      inside; the last section is remembered, over a reload too;
//      openSettings('devices') opens on that section;
//   6. dev1 (an org admin): This screen without the workspace default, no
//      Workspace group; a person who administers nothing: no This screen;
//   7. the workspace agent's Preferences (agentchrome.js's faked
//      delegation): a section of its own, the dock's element in the
//      window's layout, found by the filter;
//   8. /xbin/settings#sign-ins: the page, on that section; another section
//      shown names itself in the fragment;
//   9. 390×844: the whole page, the sections first, a section with Back;
//  10. an xbind without /vendor/bx-settings.js (a Playwright route answers
//      404): the chip opens the small menu, built from the same sections,
//      which works and closes on Esc.
// Screenshots: settings-window-*.png; SETTINGS_SHOTS=<dir> also writes the
// review set there — every section, dark and light, 2560×1440 compact and
// comfortable, 1440×900, 390×844, the filter, the small menu.
const path = require('path');
const { URL, OUT, fs, login, closeCtx, openShell, usePersonalScreen, settle, sleep, sh, shot, checker, log } = require('../lib');
const { fakeDelegation } = require('./agentchrome');

const WIN = 'bx-shell bx-settings';
const CHIP = 'bx-shell .top button.chip.settings';
const ITEM = (id) => `${WIN} nav button.item[data-id="${id}"]`;
// xbind's own sections here (no workspace agent in the seed); Notifications is xbind's joined by the shell's (D347)
const OWN = ['coding-agents', 'sign-ins', 'notifications', 'workspace-coding-agents', 'admin-console'];
const YOU = ['appearance', 'account', 'devices', 'coding-agents', 'sign-ins', 'notifications', 'screen'];
const WORKSPACE = ['workspace-coding-agents', 'admin-console'];

const tw = (page, fn, arg) => sh(page, (t, a) => new Function('w', 'arg', `return (${a.f})(w, arg)`)(t.settingsWindow(), a.arg), { f: fn.toString(), arg: arg ?? null });
const sections = (page) => tw(page, (w) => w.sections());
const current = (page) => tw(page, (w) => w.section);
const open = (page, section) => sh(page, (t, s) => t.openSettings(s), section || '');
async function until(fn, label, timeout = 10000) {
  const end = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out: ${label}`);
    await sleep(100);
  }
}
// what has the keyboard, through the shadow roots: its tag and where it is
const focused = (page) => page.evaluate(() => {
  let el = document.activeElement; const path = [];
  while (el) { path.push(el.localName + (el.className && typeof el.className === 'string' ? `.${el.className.trim().split(/\s+/).join('.')}` : '')); if (!el.shadowRoot?.activeElement) break; el = el.shadowRoot.activeElement; }
  return { path: path.join(' > '), type: el?.type || '', inWindow: path.some((p) => p.startsWith('bx-settings')) };
});
// every text the window shows, through its shadow roots
const deepText = (page) => page.evaluate(() => {
  const w = document.querySelector('bx-shell')?.shadowRoot?.querySelector('bx-settings') || document.querySelector('bx-settings');
  const out = [];
  const walk = (n) => { for (const c of n.childNodes) { if (c.nodeType === 3) out.push(c.textContent); else if (c.nodeType === 1 && c.localName !== 'style') { if (c.shadowRoot) walk(c.shadowRoot); walk(c); } } };
  if (w?.shadowRoot) walk(w.shadowRoot);
  return out.join(' ');
});
const css = (page, name) => page.evaluate((n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim(), name);
const pref = async (ctx, key) => { const r = await ctx.request.get(`${URL}/api/xbin/prefs/${key}`); return r.status() === 404 ? null : r.json().catch(() => '?'); };

async function desktop(browser, check) {
  const A = await login(browser, 'admin', 'admin', { viewport: { width: 2560, height: 1440 } });
  const { ctx, page } = A;
  const errs = [];
  page.on('pageerror', (e) => errs.push(e.message));
  for (const k of ['theme', 'density', 'settings', 'dismissed']) await ctx.request.delete(`${URL}/api/xbin/prefs/${k}`);
  await page.evaluate(() => { try { localStorage.removeItem('xbin-settings-section'); localStorage.removeItem('xbin-grid-scale'); } catch { /* none */ } });
  try {
    await openShell(page);
    await usePersonalScreen(page);
    // ---- 1. the chip opens the window ----
    await page.locator(CHIP).click();
    await page.locator(`${WIN} .win`).waitFor({ timeout: 15000 });
    await tw(page, (w) => w.whenReady());
    await settle(page);
    const box = await page.locator(`${WIN} .win`).boundingBox();
    check(box && Math.round(box.width) === 1120 && Math.round(box.height) === 780 && Math.abs(box.x - 720) <= 1 && Math.abs(box.y - 330) <= 1,
      `the window is 1120 × 780 in the middle of a 2560 × 1440 page (${JSON.stringify(box)})`);
    const aria = await page.locator(`${WIN} .win`).evaluate((w) => [w.getAttribute('role'), w.getAttribute('aria-modal'), w.getAttribute('aria-label')].join(' '));
    check(aria === 'dialog true Settings' && await page.locator(CHIP).getAttribute('aria-expanded') === 'true', `a modal dialog named Settings, the chip expanded (${aria})`);
    const f0 = await focused(page);
    check(f0.inWindow && f0.type === 'search', `the filter has the keyboard (${f0.path})`);
    const secs = await sections(page);
    check(JSON.stringify(secs.filter((s) => s.group === 'you').map((s) => s.id)) === JSON.stringify(YOU)
      && JSON.stringify(secs.filter((s) => s.group === 'workspace').map((s) => s.id)) === JSON.stringify(WORKSPACE)
      && secs.filter((s) => s.own).map((s) => s.id).join() === OWN.join(),
    `You: ${YOU.join(', ')}; Workspace: ${WORKSPACE.join(', ')}; xbind's own: ${OWN.join(', ')} (${JSON.stringify(secs.map((s) => `${s.group}:${s.id}`))})`);
    const groups = await page.locator(`${WIN} nav h2`).allInnerTexts();
    check(JSON.stringify(groups.map((g) => g.trim().toLowerCase())) === '["you","workspace"]', `the navigation's groups (${JSON.stringify(groups)})`);
    check(await current(page) === 'appearance' && await page.locator(ITEM('appearance')).getAttribute('aria-current') === 'page', 'a first opening shows the first section');
    await shot(page, 'settings-window-appearance', { fullPage: false });

    // every section draws its controls
    const has = async (id, sel, n = 1) => {
      await page.locator(ITEM(id)).click();
      await until(async () => (await current(page)) === id && await page.locator(`${WIN} ${sel}`).count() >= n, `${id}: ${sel}`).catch(() => {});
      return page.locator(`${WIN} ${sel}`).count();
    };
    check(await has('appearance', '.bxs-seg button', 8) === 8 && await page.locator(`${WIN} [data-setting="font-size"] button`).count() === 2
      && await page.locator(`${WIN} [data-setting="grid-scale"] input[type=range]`).count() === 1, 'Appearance: theme, this device, density (8 segments), the font size\'s stepper, the grid scale\'s slider');
    check(await has('account', '[data-setting="password"] input[type=password]', 3) === 3 && await page.locator(`${WIN} input[name=rmdev]`).count() === 1
      && (await page.locator(`${WIN} [data-setting="account"] .bxs-ctl`).innerText()).includes('admin'), 'Account: who, the password form with its devices box');
    check(await has('devices', 'bx-devices[inline] [data-add-device]') === 1, 'Devices: the devices, inline, with Add a device');
    check(await has('sign-ins', 'bx-agent-signin[view="manage"][bare] section[data-harness]') >= 1, 'Sign-ins: the saved sign-ins list, bare, a section per coding agent');
    check(await has('notifications', '[data-setting="dismissed"]') === 1, 'Notifications: what was dismissed');
    check(await has('screen', '[data-ws-default]') === 1 && await page.locator(`${WIN} [data-setting="share"] select`).count() === 2, 'This screen: the workspace default (an admin), the share to an organisation');
    check(await has('admin-console', 'a[data-open-admin][href="/?tile=tiles/admin"]') === 1, 'Admin console: a link to the admin console tile');
    const text = await deepText(page);
    check(!text.includes('·'), 'no "·" anywhere in the window');
    // the page behind never scrolls: a wheel over the scrim, and one at the end of the window's content
    const behind = () => page.evaluate(() => { const m = document.querySelector('bx-shell').shadowRoot.querySelector('main'); return [m.scrollTop, scrollY]; });
    await page.evaluate(() => { const m = document.querySelector('bx-shell').shadowRoot.querySelector('main'); m.scrollTop = 0; });
    const b0 = await behind();
    await page.mouse.move(300, 1300); await page.mouse.wheel(0, 900);
    await page.mouse.move(1300, 900); await page.mouse.wheel(0, 2400); await page.mouse.wheel(0, 2400);
    await sleep(300);
    check(JSON.stringify(await behind()) === JSON.stringify(b0), `the page behind the window doesn't scroll (${JSON.stringify(b0)} → ${JSON.stringify(await behind())})`);

    // ---- 2. the keyboard in the navigation ----
    await page.locator(ITEM('account')).click();
    await page.locator(ITEM('account')).focus();
    await page.keyboard.press('ArrowDown');
    const k1 = await current(page);
    await page.keyboard.press('ArrowUp'); await page.keyboard.press('ArrowUp');
    const k2 = await current(page);
    await page.keyboard.press('End');
    const k3 = await current(page);
    await page.keyboard.press('Home');
    const k4 = await current(page);
    const kf = await focused(page);
    check(k1 === 'devices' && k2 === 'appearance' && k3 === 'admin-console' && k4 === 'appearance' && /button\.item/.test(kf.path),
      `the arrows, End and Home move the selection and the focus (${[k1, k2, k3, k4].join(' → ')}; ${kf.path})`);

    // ---- 3. changes take effect ----
    const sys = await css(page, '--bx-scheme');
    const want = sys === 'light' ? 'dark' : 'light';
    await page.locator(`${WIN} [data-appearance="theme:${want}"]`).click();
    const themed = await until(async () => (await css(page, '--bx-scheme')) === want && (await pref(ctx, 'theme')) === want, 'the theme').catch(() => false);
    check(!!themed, `Theme: ${want} restyles the page and is saved`);
    await page.locator(`${WIN} [data-appearance="theme:system"]`).click();
    check(!!(await until(async () => (await css(page, '--bx-scheme')) === sys && (await pref(ctx, 'theme')) === null, 'back').catch(() => false)), 'Theme: System again deletes the key');
    await page.locator(`${WIN} [data-appearance="density:comfortable"]`).click();
    await settle(page);
    const item = await page.locator(ITEM('appearance')).boundingBox();
    check(await css(page, '--bx-row') === '32px' && Math.round(item.height) === 32, `Density: Comfortable, 32 px rows, the window's own too (${Math.round(item.height)})`);
    await shot(page, 'settings-window-comfortable', { fullPage: false });
    await page.locator(`${WIN} [data-appearance="density:compact"]`).click();
    await settle(page);
    check(await css(page, '--bx-row') === '28px', 'Density: Compact again');
    await page.locator(`${WIN} [data-setting="font-size"] button[aria-label="larger text"]`).click();
    await settle(page);
    const zoom = await page.locator('bx-shell').evaluate((s) => s.style.zoom);
    const zbox = await page.locator(`${WIN} .win`).boundingBox();
    const fsSaved = await until(async () => (await pref(ctx, 'settings'))?.fontSize === 14, 'font size saved').catch(() => false);
    check(Math.abs(Number(zoom) - 14 / 13) < 0.001 && await page.locator(`${WIN} [data-font-size]`).textContent() === '14' && !!fsSaved,
      `Font size: 14 zooms the workspace (${zoom}) and is saved`);
    check(zbox && zbox.x >= 0 && zbox.y >= 0 && zbox.x + zbox.width <= 2560 && zbox.y + zbox.height <= 1440, `…and the zoomed window stays inside the page (${JSON.stringify(zbox)})`);
    await page.locator(`${WIN} [data-reset-font]`).click();
    await settle(page);
    check(await page.locator('bx-shell').evaluate((s) => s.style.zoom) === '' && (await until(async () => (await pref(ctx, 'settings'))?.fontSize === 13, 'reset').catch(() => false)), 'Reset: 13 again');
    await page.locator(`${WIN} [data-setting="grid-scale"] input[type=range]`).fill('1.25');
    await settle(page);
    check(await sh(page, (t) => t.gridScale) === 1.25 && await page.evaluate(() => localStorage.getItem('xbin-grid-scale')) === '1.25'
      && await page.locator(`${WIN} [data-grid-scale]`).textContent() === '1.25×', 'Grid scale: 1.25, this browser\'s');
    await page.locator(`${WIN} [data-reset-scale]`).click();
    await settle(page);
    check(await sh(page, (t) => t.gridScale) === 1 && await page.evaluate(() => localStorage.getItem('xbin-grid-scale')) === null, 'Reset: 1, forgotten');
    // what was dismissed: written from another client, followed (the prefs event)
    const at = new Date().toISOString();
    await ctx.request.put(`${URL}/api/xbin/prefs/dismissed`, { data: { alerts: { 'settings-test|one': at, 'settings-test|two': at }, grants: { 'apps/x|apps/y|reader': at } },
      headers: { 'X-Prefs-Writer': 'settings-pass' } });
    await page.locator(ITEM('notifications')).click();
    const dis = await until(async () => { const r = page.locator(`${WIN} [data-restore-all]`); return (await r.count()) ? (await r.innerText()).trim() : null; }, 'the dismissed row').catch(() => '');
    const cnt = await page.locator(`${ITEM('notifications')} .cnt`).textContent().catch(() => '');
    const chips = await page.locator(`${WIN} [data-setting="dismissed"] .bxs-chip`).allInnerTexts();
    check(dis === 'Show dismissed (3)' && cnt === '3' && JSON.stringify(chips) === JSON.stringify(['1 grant request', '2 warnings']), `Notifications: 3 dismissed, counted in the navigation and by kind (${dis}; ${cnt}; ${JSON.stringify(chips)})`);
    await shot(page, 'settings-window-notifications', { fullPage: false });
    await page.locator(`${WIN} [data-restore-all]`).click();
    const none = await until(async () => (await page.locator(`${WIN} [data-setting="dismissed"] [data-none]`).count()) === 1 && !(await page.locator(`${ITEM('notifications')} .cnt`).count()), 'restored').catch(() => false);
    check(!!none, 'Show dismissed brings it all back: nothing dismissed, no count');

    // ---- 4. the filter ----
    const filter = (q) => page.locator(`${WIN} header .find input`).fill(q).then(() => settle(page)).then(() => settle(page));
    await filter('density');
    let hits = await until(async () => { const h = await tw(page, (w) => w.hits); return h && h.appearance ? h : null; }, 'hits').catch(() => null);
    const dims = await page.locator(`${WIN} nav button.item.dim[data-dim="true"]`).evaluateAll((bs) => bs.map((b) => b.dataset.id));
    const dimColor = await page.locator(`${WIN} nav button.item.dim`).first().evaluate((b) => getComputedStyle(b).color).catch(() => '');
    const litColor = await page.locator(ITEM('appearance')).evaluate((b) => getComputedStyle(b).color);
    const rows = await page.locator(`${WIN} .sec[data-sec="appearance"] .bxs-row:not([data-bxs-hide])`).evaluateAll((rs) => rs.map((r) => r.dataset.setting));
    check(dimColor && dimColor !== litColor, `a dimmed section is drawn dimmer (${dimColor} vs ${litColor})`);
    check(hits && hits.appearance === 1 && JSON.stringify(dims) === JSON.stringify(YOU.filter((x) => x !== 'appearance').concat(WORKSPACE))
      && JSON.stringify(rows) === '["density"]' && await page.locator(`${WIN} .sec[data-sec="account"]`).isHidden(),
    `"density": Appearance's Density row alone, every other section dimmed and hidden (${JSON.stringify(hits)}; dimmed ${dims}; rows ${rows})`);
    await shot(page, 'settings-window-filter', { fullPage: false });
    await filter('password');
    hits = await until(async () => { const h = await tw(page, (w) => w.hits); return h && h.account ? h : null; }, 'hits').catch(() => null);
    const prow = await page.locator(`${WIN} .sec[data-sec="account"] .bxs-row:not([data-bxs-hide])`).evaluateAll((rs) => rs.map((r) => r.dataset.setting));
    check(hits && hits.account >= 1 && JSON.stringify(prow) === '["password"]', `"password": the Account section's password row (${JSON.stringify(hits)}; ${prow})`);
    await filter('zzqx');
    check(!!(await until(async () => (await page.locator(`${WIN} main [data-nomatch]`).count()) === 1, 'nothing').catch(() => false)), 'a word nothing has: "No setting matches"');
    await page.locator(`${WIN} header .find input`).press('Escape');
    await settle(page);
    check(await tw(page, (w) => w.filter) === '' && await page.locator(`${WIN} .win`).count() === 1 && !(await page.locator(`${WIN} [data-bxs-hide]`).count()),
      'Esc clears the filter first, the window stays, every row shown again');

    // ---- 5. closing, the focus, Tab, Esc in a field, remembered ----
    await page.keyboard.press('Escape');
    await settle(page);
    const fc = await focused(page);
    check(await page.locator(`${WIN} .win`).count() === 0 && /chip\.settings/.test(fc.path) && await page.locator(CHIP).getAttribute('aria-expanded') === 'false',
      `Esc closes it, the chip has the focus (${fc.path})`);
    await page.locator(CHIP).click();
    await page.locator(`${WIN} .win`).waitFor();
    await page.locator(`${WIN} .scrim`).click({ position: { x: 10, y: 10 } });
    await settle(page);
    check(await page.locator(`${WIN} .win`).count() === 0 && /chip\.settings/.test((await focused(page)).path), 'a click on the scrim closes it, the chip has the focus');
    await open(page, 'account');
    await page.locator(`${WIN} input[name=cur]`).fill('half typed');
    await page.locator(`${WIN} input[name=cur]`).press('Escape');
    await settle(page);
    const kept = await page.locator(`${WIN} .win`).count() === 1;
    check(kept && await page.locator(`${WIN} input[name=cur]`).inputValue() === '', `Esc in a password field with text takes the text back first; the window stays (${kept})`);
    if (!kept) await open(page, 'account');
    await page.keyboard.press('Escape');
    await settle(page);
    check(await page.locator(`${WIN} .win`).count() === 0, '…a second Esc closes it');
    await page.locator(CHIP).click();
    await page.locator(`${WIN} .win`).waitFor();
    check(await current(page) === 'account', 'it opens again on the last section');
    await page.locator(`${WIN} header .find input`).focus();
    await page.keyboard.press('Shift+Tab');
    const back = await focused(page);
    await page.keyboard.press('Tab');
    const fwd = await focused(page);
    check(back.inWindow && !/find/.test(back.path) && fwd.inWindow && fwd.type === 'search', `Tab stays inside: Shift+Tab from the filter goes to the window's last control, Tab back to the filter (${back.path} / ${fwd.path})`);
    await page.locator(ITEM('notifications')).click();
    await sh(page, (t) => t.closeSettings());
    await page.reload();
    await openShell(page);
    await open(page);
    check(await current(page) === 'notifications' && await page.evaluate(() => localStorage.getItem('xbin-settings-section')) === 'notifications', 'the last section is remembered by this browser, over a reload');
    await open(page, 'devices');
    check(await current(page) === 'devices', "openSettings('devices') opens on Devices");
    // the admin console's row: the tile on the person's screen, in front (the page's URL names it), the window closed
    await open(page, 'admin-console');
    await page.locator(`${WIN} a[data-open-admin]`).click();
    const landed = await until(async () => new globalThis.URL(page.url()).searchParams.get('tile') === 'tiles/admin' && await sh(page, (t) => t.isOpen('tiles/admin')), 'the admin console').catch(() => false);
    check(!!landed && await page.locator(`${WIN} .win`).count() === 0 && new globalThis.URL(page.url()).pathname !== '/xbin/settings',
      `Open the admin console: tiles/admin in front on the screen, the window closed (${page.url()})`);
    check(errs.length === 0, `no page error (${errs.join(' | ')})`);
  } finally {
    for (const k of ['theme', 'density', 'settings', 'dismissed']) await ctx.request.delete(`${URL}/api/xbin/prefs/${k}`).catch(() => {});
    await closeCtx(ctx, page);
  }
}

// ---- 6. who sees what ----
async function people(browser, check) {
  const D = await login(browser, 'dev1', 'devpass123', { viewport: { width: 1440, height: 900 } });
  try {
    await openShell(D.page);
    await usePersonalScreen(D.page);
    await open(D.page, 'screen');
    const s = await sections(D.page);
    check(!s.some((x) => x.group === 'workspace') && s.some((x) => x.id === 'screen'), `dev1 (an org admin, not a workspace admin): no Workspace group, This screen (${s.map((x) => x.id)})`);
    check(await D.page.locator(`${WIN} [data-ws-default]`).count() === 0 && await D.page.locator(`${WIN} [data-setting="share"] select`).count() === 2, '…which shares to an organisation, and has no workspace default');
  } finally { await closeCtx(D.ctx, D.page); }
  const admin = await login(browser, 'admin', 'admin');
  const WHO = 'swplain';
  await admin.ctx.request.post(`${URL}/api/xbin/users`, { data: { id: WHO, name: 'Plain', role: 'user', password: 'swplainpass1' } });
  try {
    const P = await login(browser, WHO, 'swplainpass1', { viewport: { width: 1440, height: 900 } });
    try {
      await openShell(P.page);
      await open(P.page);
      const s = await sections(P.page);
      check(!s.some((x) => x.id === 'screen' || x.group === 'workspace') && s.some((x) => x.id === 'account'), `a person who administers nothing: no This screen, no Workspace (${s.map((x) => x.id)})`);
    } finally { await closeCtx(P.ctx, P.page); }
  } finally {
    await admin.ctx.request.delete(`${URL}/api/xbin/users/${WHO}`).catch(() => {});
    await closeCtx(admin.ctx, admin.page);
  }
}

// ---- 7. the workspace agent's Preferences ----
async function agentPrefs(browser, check) {
  const A = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
  try {
    await fakeDelegation(A.ctx);
    // a saved sign-in its provider refused: Sign-ins needs the person (the mark and its count on the navigation)
    await A.ctx.route('**/api/xbin/agent/signins', async (r) => {
      if (r.request().method() !== 'GET') return r.fallback();
      const res = await r.fetch(); const d = await res.json().catch(() => ({}));
      const hs = (d.harnesses || []).map((h, i) => (i ? h : { ...h, signins: [...(h.signins || []), { id: 'sw-refused', name: 'work account', kind: 'setup-token', createdAt: Date.now() - 864e5, refusedAt: Date.now() - 36e5, refused: 'invalid token' }] }));
      return r.fulfill({ response: res, json: { ...d, harnesses: hs } });
    });
    await openShell(A.page);
    await open(A.page, 'workspace-agent');
    const s = await sections(A.page);
    check(s.some((x) => x.id === 'workspace-agent' && x.own) && await current(A.page) === 'workspace-agent', `with a workspace agent: its own section (${s.map((x) => x.id)})`);
    const mark = await until(async () => { const b = A.page.locator(`${ITEM('sign-ins')}.bx-needs-you .cnt`); return (await b.count()) ? b.textContent() : null; }, 'the mark').catch(() => null);
    check(mark === '1', `a refused saved sign-in: Sign-ins carries the needs-you mark and a count (${mark})`);
    const prefs = `${WIN} bx-agent-prefs[layout="settings"]`;
    await A.page.locator(`${prefs} [data-idle]`).waitFor({ timeout: 10000 });
    const head = await A.page.locator(`${prefs} .ph`).isHidden();
    const cols = await A.page.locator(`${prefs} [data-modes]`).evaluate((el) => getComputedStyle(el).gridTemplateColumns.split(' ').length);
    check(head && cols === 2, `the dock's Preferences element, without its head, each part a row of two columns (${head}, ${cols})`);
    // A row the element draws after the filter matched — Admin changes, drawn from the agent's state once it is read,
    // which under load came after the filter (settingsWindow@light, 2026-12-16) — is filtered as it is drawn: no
    // reader and no frame sees it unfiltered. Made late on purpose: the state withdrawn (the row goes), the filter
    // typed, the state back. lateRow(inFrame): the state comes back, and the row is read before any frame — or, drawn
    // from inside an animation frame, read in that frame's next callback, before it paints (D341, D347)
    const lateRow = (inFrame) => A.page.evaluate(async (frame) => {
      const st = (await import('/vendor/agent-chrome-store.js')).agentStore();
      const el = document.querySelector('bx-shell').shadowRoot.querySelector('bx-settings').shadowRoot.querySelector('bx-agent-prefs');
      const row = () => el.shadowRoot.querySelector('[data-admin]');
      const read = () => ({ drawn: !!row(), hidden: !!row() && row().hasAttribute('data-bxs-hide') });
      const set = (on) => { st.state = { ...st.state, canAdminChanges: on }; st.emit(); };
      set(false);
      await el.updateComplete;
      if (row()) return { drawn: true, gone: false };
      if (!frame) { set(true); await el.updateComplete; const now = read(); await new Promise((r) => requestAnimationFrame(r)); return { ...now, afterFrame: read() }; }
      return new Promise((res) => { requestAnimationFrame(() => set(true)); requestAnimationFrame(() => res(read())); });
    }, inFrame);
    await A.page.locator(`${WIN} header .find input`).fill('web pages');
    const hit = await until(async () => { const h = await tw(A.page, (w) => w.hits); return h && h['workspace-agent'] ? h : null; }, 'hits').catch(() => null);
    const late = await lateRow(false);
    check(late.drawn && late.hidden, `a row drawn after the filter matched is filtered as it is drawn, before any frame (${JSON.stringify(late)})`);
    const inFrame = await lateRow(true);
    check(inFrame.drawn && inFrame.hidden, `…and one drawn inside an animation frame, before that frame paints (${JSON.stringify(inFrame)})`);
    const shown = await A.page.locator(`${prefs} [data-bxs-row]:not([data-bxs-hide])`).evaluateAll((rs) => rs.map((r) => Object.keys(r.dataset).find((k) => k !== 'bxsRow')));
    check(hit && hit['workspace-agent'] === 1 && JSON.stringify(shown) === '["netTools"]', `the filter finds its row: "web pages" (${JSON.stringify(hit)}; ${shown})`);
    await A.page.locator(`${WIN} header .find input`).fill('');
    await settle(A.page);
    await shot(A.page, 'settings-window-agent', { fullPage: false });
  } finally { await closeCtx(A.ctx, A.page); }
}

// ---- 8. the page ----
async function page(browser, check) {
  const A = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
  try {
    const errs = [];
    A.page.on('pageerror', (e) => errs.push(e.message));
    await A.page.goto(`${URL}/xbin/settings#sign-ins`);
    await A.page.locator('bx-settings[page] .win').waitFor({ timeout: 15000 });
    const at = () => A.page.evaluate(() => document.querySelector('bx-settings').testApi().section);
    await until(async () => (await at()) === 'sign-ins', 'the page on sign-ins').catch(() => {});
    const ids = await A.page.evaluate(() => document.querySelector('bx-settings').testApi().sections().map((s) => s.id));
    check(await at() === 'sign-ins' && JSON.stringify(ids) === JSON.stringify(OWN) && await A.page.locator('bx-settings a.home[href="/"]').count() === 1
      && await A.page.locator('bx-settings button.x').count() === 0, `/xbin/settings#sign-ins: the page on Sign-ins, xbind's own sections, a way back to the workspace, no Close (${ids})`);
    await A.page.locator('bx-settings nav button.item[data-id="admin-console"]').click();
    await until(async () => new globalThis.URL(A.page.url()).hash === '#admin-console', 'the fragment').catch(() => {});
    check(new globalThis.URL(A.page.url()).hash === '#admin-console', `another section names itself in the fragment (${A.page.url()})`);
    await A.page.keyboard.press('Escape');
    check(await A.page.locator('bx-settings .win').count() === 1, 'Esc leaves the page as it is');
    check(errs.length === 0, `no page error on the page (${errs.join(' | ')})`);
    await shot(A.page, 'settings-window-page', { fullPage: false });
  } finally { await closeCtx(A.ctx, A.page); }
}

// ---- 9. a phone ----
async function phone(browser, check) {
  const A = await login(browser, 'admin', 'admin', { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true });
  try {
    await openShell(A.page);
    await A.page.locator(CHIP).tap();
    await A.page.locator(`${WIN} .win`).waitFor();
    await tw(A.page, (w) => w.whenReady());
    await settle(A.page);
    const box = await A.page.locator(`${WIN} .win`).boundingBox();
    check(box && box.x === 0 && box.y === 0 && Math.round(box.width) === 390 && Math.round(box.height) === 844, `the whole page under 720 px (${JSON.stringify(box)})`);
    check(await tw(A.page, (w) => w.list) && await A.page.locator(`${WIN} nav`).isVisible() && await A.page.locator(`${WIN} main`).count() === 0, 'the sections first');
    await shot(A.page, 'settings-window-phone-list', { fullPage: false });
    await A.page.locator(ITEM('devices')).tap();
    await A.page.locator(`${WIN} button.back`).waitFor();
    check(await current(A.page) === 'devices' && await A.page.locator(`${WIN} nav`).count() === 0 && await A.page.locator(`${WIN} [data-add-device]`).isVisible(), 'a section, with Back');
    await shot(A.page, 'settings-window-phone-devices', { fullPage: false });
    await A.page.locator(`${WIN} button.back`).tap();
    await settle(A.page);
    check(await A.page.locator(`${WIN} nav`).isVisible() && await tw(A.page, (w) => w.list), 'Back: the sections again');
    const over = await A.page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
    check(over <= 0, `nothing scrolls sideways (${over})`);
  } finally { await closeCtx(A.ctx, A.page); }
}

// ---- 10. an xbind without the window ----
async function fallback(browser, check) {
  const A = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
  try {
    await A.ctx.route('**/vendor/bx-settings.js', (r) => r.fulfill({ status: 404, contentType: 'text/plain', body: 'not found' }));
    await openShell(A.page);
    await A.page.locator(CHIP).click();
    const menu = 'bx-shell .wsmenu[data-settings-menu]';
    const shown = await A.page.locator(menu).waitFor({ timeout: 10000 }).then(() => true, () => false);
    check(shown, 'the chip opens the small menu');
    if (!shown) return;
    const kind = await sh(A.page, (t) => t.settingsKind);
    const hds = await A.page.locator(`${menu} .hd`).allInnerTexts();
    check(kind === 'menu' && await A.page.locator(WIN).count() === 0 && JSON.stringify(hds.map((h) => h.toLowerCase())) === JSON.stringify(['settings', 'appearance', 'account', 'devices', 'notifications', 'this screen']),
      `/vendor/bx-settings.js unavailable: the small menu, its sections the window's (${kind}; ${JSON.stringify(hds)})`);
    await A.page.locator(`${menu} [data-appearance="density:comfortable"]`).click();
    await settle(A.page);
    check(await css(A.page, '--bx-row') === '32px', 'its controls work: Comfortable');
    await shot(A.page, 'settings-window-fallback', { fullPage: false });
    await A.page.locator(`${menu} [data-appearance="density:compact"]`).click();
    await A.page.keyboard.press('Escape');
    await settle(A.page);
    check(await A.page.locator(menu).count() === 0, 'Esc closes it');
  } finally {
    await A.ctx.request.delete(`${URL}/api/xbin/prefs/density`).catch(() => {});
    await closeCtx(A.ctx, A.page);
  }
}

// the review set's world: two app devices of the admin's (a scripted app's key) and three dismissals
async function stage(browser) {
  const A = await login(browser, 'admin', 'admin');
  const api = (m, p, data) => A.ctx.request.fetch(`${URL}/api/xbin${p}`, { method: m, ...(data === undefined ? {} : { data }) });
  await api('PATCH', '/users/admin', { maxDevices: 3 });
  const ids = [];
  for (const [name, platform] of [["Ana's iPhone", 'ios'], ['Studio iPad', 'ipados']]) {
    const { code } = await (await api('POST', '/devices/enroll-code')).json();
    const { publicKey } = require('crypto').generateKeyPairSync('ec', { namedCurve: 'P-256' });
    const r = await fetch(`${URL}/api/xbin/devices/enroll`, { method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ code, name, platform, publicKey: publicKey.export({ type: 'spki', format: 'der' }).toString('base64url') }) });
    const d = await r.json().catch(() => ({}));
    if (d.deviceId) ids.push(d.deviceId);
  }
  const at = new Date().toISOString();
  await api('PUT', '/prefs/dismissed', { alerts: { 'review|one': at, 'review|two': at }, grants: { 'apps/x|apps/y|reader': at } });
  return async () => {
    for (const id of ids) await api('DELETE', `/devices/${id}`).catch(() => {});
    await api('DELETE', '/prefs/dismissed').catch(() => {});
    await api('PATCH', '/users/admin', { maxDevices: null }).catch(() => {});
    await closeCtx(A.ctx, A.page);
  };
}

// ---- SETTINGS_SHOTS=<dir>: the review set ----
async function reviewShots(browser, dir) {
  fs.mkdirSync(dir, { recursive: true });
  const unstage = await stage(browser);
  const ALL = ['appearance', 'account', 'devices', 'coding-agents', 'sign-ins', 'workspace-agent', 'notifications', 'screen', 'workspace-coding-agents', 'admin-console'];
  const one = async ({ w, h, scheme, density, tag, list = ALL, filter = '', fb = false, mobile = false }) => {
    const A = await login(browser, 'admin', 'admin', { viewport: { width: w, height: h }, colorScheme: scheme, ...(mobile ? { hasTouch: true, isMobile: true } : {}) });
    try {
      await fakeDelegation(A.ctx);
      if (fb) await A.ctx.route('**/vendor/bx-settings.js', (r) => r.fulfill({ status: 404, body: '' }));
      if (density) await A.ctx.request.put(`${URL}/api/xbin/prefs/density`, { data: JSON.stringify(density), headers: { 'Content-Type': 'application/json' } });
      await openShell(A.page);
      await usePersonalScreen(A.page);
      for (const id of list) {
        await open(A.page, id);
        if (filter) await A.page.locator(`${WIN} header .find input`).fill(filter);
        await sleep(500);
        const name = `${tag}-${fb ? 'fallback' : filter ? 'filter' : id}-${scheme}${density ? `-${density}` : ''}-${w}x${h}.png`;
        await A.page.screenshot({ path: path.join(dir, name) });
      }
    } finally {
      await A.ctx.request.delete(`${URL}/api/xbin/prefs/density`).catch(() => {});
      await closeCtx(A.ctx, A.page);
    }
  };
  for (const scheme of ['dark', 'light']) {
    for (const density of ['compact', 'comfortable']) await one({ w: 2560, h: 1440, scheme, density, tag: 'w2560' });
    await one({ w: 1440, h: 900, scheme, tag: 'w1440' });
    await one({ w: 390, h: 844, scheme, tag: 'w390', mobile: true });
    await one({ w: 1440, h: 900, scheme, tag: 'w1440', list: ['appearance'], filter: 'density' });
    await one({ w: 1440, h: 900, scheme, tag: 'w1440', list: [''], fb: true });
    // the phone's section list, and the page
    const P = await login(browser, 'admin', 'admin', { viewport: { width: 390, height: 844 }, colorScheme: scheme, hasTouch: true, isMobile: true });
    try {
      await fakeDelegation(P.ctx);
      await openShell(P.page);
      await P.page.locator(CHIP).tap();
      await P.page.locator(`${WIN} nav`).waitFor();
      await sleep(500);
      await P.page.screenshot({ path: path.join(dir, `w390-list-${scheme}-390x844.png`) });
    } finally { await closeCtx(P.ctx, P.page); }
    const G = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 }, colorScheme: scheme });
    try {
      await G.page.goto(`${URL}/xbin/settings#sign-ins`);
      await G.page.locator('bx-settings[page] .win').waitFor();
      await sleep(700);
      await G.page.screenshot({ path: path.join(dir, `w1440-page-sign-ins-${scheme}-1440x900.png`) });
    } finally { await closeCtx(G.ctx, G.page); }
  }
  await unstage();
  log(`settingsWindow: the review set in ${dir}`);
}

async function settingsWindow(browser) {
  const { check, done } = checker('settings-window');
  await desktop(browser, check);
  await people(browser, check);
  await agentPrefs(browser, check);
  await page(browser, check);
  await phone(browser, check);
  await fallback(browser, check);
  if (process.env.SETTINGS_SHOTS) await reviewShots(browser, process.env.SETTINGS_SHOTS);
  log(`settingsWindow: screenshots in ${OUT}`);
  done();
}

module.exports = { settingsWindow };
