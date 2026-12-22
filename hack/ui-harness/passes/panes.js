// hack/ui-harness/passes/panes.js — D400, what the workspace's chrome looks
// like outside the shell, read off the screen in both themes:
//
//   - every two neighbouring panes differ, by their pixels: the tile window
//     (title bar, tool strip, side panel, status bar, pane, logs), a menu and
//     its hover, the settings window's header, navigation and page, the inbox;
//   - under prefers-contrast: more a pane is one flat colour with a strong
//     line at its edge;
//   - rows take the row token and a select is as tall as the input beside it,
//     compact and comfortable; a document that did not opt in to the themes
//     keeps the size its selects had;
//   - labels, buttons and tabs start with a capital;
//   - a running agent wears the agent colour, an idle one a hollow square;
//   - nothing loops but the live line, and a live tile's window has no square;
//   - a phone's menu sheet has the menu's shade and no sideways scroll.
//
// $OUT/panes.json holds every measured pair.
const { URL, OUT, fs, log, login, closeCtx, openShell, usePersonalScreen, openTile, waitFor, fr, sh, checker } = require('../lib');

const TILE = 'apps/crawler';
const lin = (c) => { const x = c / 255; return x <= 0.04045 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4; };
const lum = ([r, g, b]) => 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
const ratio = (a, b) => { const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
const hex = (p) => `#${p.map((c) => Math.round(c).toString(16).padStart(2, '0')).join('')}`.toUpperCase();

// the mean colour of a 4 × 2 px patch at each point of a screenshot (a gradient is dithered by one level)
async function patches(page, points) {
  const png = (await page.screenshot()).toString('base64');
  return page.evaluate(async ({ png, points }) => {
    const bytes = Uint8Array.from(atob(png), (c) => c.charCodeAt(0));
    const img = await createImageBitmap(new Blob([bytes], { type: 'image/png' }));
    const cv = new OffscreenCanvas(img.width, img.height), g = cv.getContext('2d');
    g.drawImage(img, 0, 0);
    return Object.fromEntries(Object.entries(points).map(([k, [x, y]]) => {
      const d = g.getImageData(Math.round(x), Math.round(y), 4, 2).data, m = [0, 0, 0];
      for (let i = 0; i < d.length; i += 4) for (let c = 0; c < 3; c++) m[c] += d[i + c] / (d.length / 4);
      return [k, m];
    }));
  }, { png, points });
}

// rects of elements in a (nested) shadow root: {name: [host, selector]} — host a path of selectors, each in the last's root
const rects = (page, want) => page.evaluate((want) => {
  const out = {};
  for (const [k, path] of Object.entries(want)) {
    let root = document, el = null;
    for (const s of path) { el = root.querySelector(s); if (!el) break; root = el.shadowRoot || el; }
    const r = el?.getBoundingClientRect();
    out[k] = r && r.width ? { l: r.left, t: r.top, r: r.right, b: r.bottom, w: r.width, h: r.height } : null;
  }
  return out;
}, want);

// what loops in a document, its shadow roots included
const loops = () => document.getAnimations().filter((a) => a.effect?.getComputedTiming().iterations === Infinity)
  .map((a) => `${a.animationName || a.id} on ${a.effect.target?.localName}.${a.effect.target?.className || ''}`);

// labels that start in lower case: buttons, tabs, headings and form labels drawn in the UI face. An identifier is mono, or the
// name of a permission (term-api); a name of a thing (xbin, an org's chip with its count) is written as it is.
function lowerLabels() {
  const NAMES = /^(xbin\b|term-(api|net)$|n0's|iPad|iPhone)/, out = [];
  const go = (root) => {
    for (const e of root.querySelectorAll('*')) {
      if (e.shadowRoot) go(e.shadowRoot);
      if (!e.matches('button, [role=tab], label, summary, h1, h2, h3, h4, h5, legend') || !e.checkVisibility()) continue;
      if (e.closest('[data-bx-content], .chips') || root.host?.localName === 'bx-multiselect') continue; // (its control shows the values picked)
      const w = document.createTreeWalker(e, NodeFilter.SHOW_TEXT);
      let n, t = '';
      while (!t && (n = w.nextNode())) if (!n.parentElement.closest('style, script, bx-icon')) t = n.textContent.trim();
      if (!t || !/^[a-z]/.test(t) || NAMES.test(t)) continue;
      const c = getComputedStyle(e.contains(w.currentNode) ? w.currentNode.parentElement : e);
      if (c.textTransform === 'uppercase' || /Mono/.test(c.fontFamily.split(',')[0])) continue;
      out.push(`${e.localName}: ${t.slice(0, 40)}`);
    }
  };
  go(document);
  return out;
}

async function theme(browser, scheme, check, all) {
  const T = scheme === 'dark' ? 'Night' : 'Day';
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1920, height: 1080 }, colorScheme: scheme });
  const pairs = (px, list) => {
    for (const [a, b, min] of list) {
      const r = ratio(px[a], px[b]);
      all.push({ theme: T, a, b, colours: [hex(px[a]), hex(px[b])], ratio: +r.toFixed(3) });
      check(r >= min, `[${T}] ${a} and ${b} differ: ${hex(px[a])} beside ${hex(px[b])}, ${r.toFixed(3)}:1 (at least ${min})`);
    }
  };
  try {
    await openShell(page);
    await usePersonalScreen(page);
    await openTile(page, TILE);

    // --- the tile window ---
    await fr(page, TILE, (f) => { f.open('term'); f.setPop({ x: 420, y: 90, w: 1240, h: 820 }); });
    const F = `bx-frame[src="${TILE}"]`;
    await page.locator(`${F} .tools button.tool`).first().waitFor();
    const on = (label) => page.locator(`${F} .tools button.tool[aria-label^="${label}"]`);
    if (!await page.locator(`${F} .side`).count()) await on('Files').click();
    await page.locator(`${F} bx-code-tree`).waitFor();
    if (!await page.locator(`${F} .dock`).count()) await on('Logs').click();
    await page.locator(`${F} .dock bx-logs`).waitFor();
    await page.mouse.move(1900, 1060);
    const box = async (sel) => { const b = await page.locator(`${F} ${sel}`).first().boundingBox(); return { l: b.x, t: b.y, r: b.x + b.width, b: b.y + b.height }; };
    const title = await box('.titlebar'), strip = await box('.tools'), side = await box('.side'), status = await box('.status[role=toolbar]'), dhead = await box('.dhead'), logs = await box('.dock bx-logs'), pane = await box('.pane .pbody');
    const points = {
      'title bar': [title.r - 60, title.t + 8], 'tool strip, top': [strip.r - 7, strip.t + 2], 'tool strip': [strip.r - 7, strip.b - 250], 'tool strip, foot': [strip.r - 7, strip.b - 3],
      'side panel, top': [side.l + 60, side.t + 4], 'side panel': [side.l + 60, side.b - 250], 'side panel, foot': [side.l + 60, side.b - 5], 'side panel, right': [side.r - 7, side.b - 250],
      'line over the status bar': [side.l + 60, status.t], 'status bar': [status.r - 220, status.t + 4], pane: [pane.l + 3, pane.b - 6], 'logs head': [dhead.r - 200, dhead.t + 6], logs: [logs.r - 60, logs.b - 20],
    };
    const px = await patches(page, points);
    pairs(px, [
      ['title bar', 'tool strip, top', 1.04], ['title bar', 'side panel, top', 1.04], ['tool strip', 'side panel', 1.02], ['side panel, right', 'pane', 1.04],
      ['tool strip, foot', 'status bar', 1.04], ['side panel, foot', 'status bar', 1.01], ['logs head', 'logs', 1.04], ['status bar', 'logs', 1.04],
      ['side panel, top', 'side panel, foot', 1.02],
    ]);
    // one shade beside the other: the line between them does the dividing
    const line = await page.locator(`${F} .status[role=toolbar]`).evaluate((e) => getComputedStyle(e).borderTopColor.match(/\d+/g).slice(0, 3).map(Number));
    check(ratio(line, px['side panel, foot']) >= 1.5 && ratio(line, px['status bar']) >= 1.5, `[${T}] …the side panel's foot and the status bar are divided by a line of the pane edge (${hex(line)})`);
    await page.screenshot({ path: `${OUT}/panes-window-${T}.png` });

    check(await page.locator(`${F} .titlebar .lsq`).count() === 0, `[${T}] a window whose tile is live draws no live square`);
    // a build: the square comes after the name, which stays where it was
    const name = page.locator(`${F} .titlebar .nm`), at = (await name.boundingBox()).x;
    await page.locator(F).evaluate((f) => { Object.defineProperty(f, 'buildState', { configurable: true, get: () => 'building' }); f.requestUpdate(); return f.updateComplete; });
    const sq = await page.locator(`${F} .titlebar .lsq.building`).boundingBox();
    check(!!sq && sq.x > at && (await name.boundingBox()).x === at, `[${T}] …while it builds the square stands after the name, and the name does not move (${sq?.x}, ${at})`);
    await page.locator(F).evaluate((f) => { delete f.buildState; f.requestUpdate(); return f.updateComplete; });

    // --- the agent's state square: running in the agent colour, idle hollow ---
    if (T === 'Night') {
      await fr(page, TILE, (f) => { f.startKind('agent', 'fake'); });
      await waitFor(page, (t, x) => !!t.frameFor(x)?.testApi().agent(), TILE, { timeout: 20000 });
      const dot = () => page.locator(`${F} bx-agent .status .dot:visible`).first();
      const looks = () => dot().evaluate((e) => {
        const probe = (v) => { const d = document.createElement('i'); d.style.color = `var(${v})`; document.body.append(d); const c = getComputedStyle(d).color; d.remove(); return c; };
        const c = getComputedStyle(e);
        return { cls: e.className, bg: c.backgroundColor, ring: c.boxShadow, agent: probe('--bx-part-tab-agent'), warn: probe('--bx-warn'), ok: probe('--bx-ok') };
      });
      await dot().waitFor();
      await page.locator(`${F} bx-agent .status .dot.idle:visible`).first().waitFor();
      const idle = await looks();
      check(idle.bg === 'rgba(0, 0, 0, 0)' && /inset/.test(idle.ring), `an idle agent's square is hollow (${idle.bg}, ${idle.ring})`);
      await fr(page, TILE, (f) => f.agent().send('slow one'));
      await page.locator(`${F} bx-agent .status .dot.running:visible`).first().waitFor();
      const run = await looks();
      check(run.bg === run.agent && run.bg !== run.warn, `a running agent's square is the agent colour, not the warning's (${run.bg})`);
      await page.locator(`${F} bx-agent .status .dot.idle:visible`).first().waitFor({ timeout: 30000 });
    }
    await fr(page, TILE, (f) => f.close?.());

    // --- a menu, and its row under the pointer ---
    await page.locator(`.gtile .card[data-path="${TILE}"] .head`).click({ button: 'right', position: { x: 90, y: 10 } });
    const row = page.locator('bx-menu .it:not([disabled])').nth(1);
    await row.hover();
    const menu = (await rects(page, { menu: ['bx-shell', 'bx-menu', '.panel.main'] })).menu, it = await row.boundingBox();
    // the menu against a window's body: the pixel just outside is the tile it covers, so the token says it
    const body = await page.evaluate(() => { const d = document.createElement('i'); d.style.color = 'var(--bx-panel)'; document.body.append(d); const c = getComputedStyle(d).color.match(/\d+/g).map(Number); d.remove(); return c; });
    const mpx = await patches(page, { 'menu, top': [menu.r - 8, menu.t + 1], 'menu, foot': [menu.r - 8, menu.b - 4], 'menu row under the pointer': [it.x + it.width - 40, it.y + 3], 'menu beside it': [menu.l + 1, it.y + 8] });
    mpx['the window under it'] = body.slice(0, 3);
    pairs(mpx, [['menu, foot', 'the window under it', 1.03], ['menu row under the pointer', 'menu beside it', 1.1], ...(T === 'Night' ? [['menu, top', 'the window under it', 1.1]] : [])]);
    const cells = await page.locator('bx-menu .panel.main .cell').evaluateAll((els) => els.map((e) => ({ w: Math.round(e.getBoundingClientRect().width), over: e.scrollWidth - e.clientWidth, word: e.querySelector('.lb').textContent })));
    check(cells.length === 4 && cells.every((c) => c.over <= 0 && c.w === cells[0].w), `[${T}] the menu's squares are one width, and every word fits its own (${JSON.stringify(cells)})`);
    await page.screenshot({ path: `${OUT}/panes-menu-${T}.png` });
    await sh(page, (t) => t.closeMenu());

    // --- the settings window ---
    await sh(page, (t) => t.openSettings('appearance'));
    const S = ['bx-shell', 'bx-settings'];
    await page.locator('bx-settings nav button.item').first().waitFor();
    await page.mouse.move(1900, 1060);
    const st = await rects(page, { h: [...S, 'header'], n: [...S, 'nav'], m: [...S, 'main'] });
    pairs(await patches(page, {
      'settings header': [st.h.r - 120, st.h.b - 5], 'navigation, top': [st.n.l + 150, st.n.t + 2], 'navigation, foot': [st.n.l + 150, st.n.b - 8], 'settings page': [st.m.l + 8, st.m.b - 20],
    }), [['settings header', 'navigation, top', 1.04], ['settings header', 'settings page', 1.04], ['navigation, top', 'settings page', 1.04], ['navigation, foot', 'settings page', 1.04]]);
    await page.screenshot({ path: `${OUT}/panes-settings-${T}.png` });

    // --- more contrast: flat panes, a strong line ---
    await page.emulateMedia({ contrast: 'more', colorScheme: scheme });
    const cx = await patches(page, { top: [st.n.l + 150, st.n.t + 2], foot: [st.n.l + 150, st.n.b - 8], edge: [st.n.r - 1, st.n.b - 8] });
    const edge = await page.locator('bx-settings nav').evaluate((e) => getComputedStyle(e).borderRightColor.match(/\d+/g).slice(0, 3).map(Number));
    check(hex(cx.top) === hex(cx.foot), `[${T}] more contrast: the navigation is one flat colour (${hex(cx.top)}, ${hex(cx.foot)})`);
    check(ratio(edge, cx.foot) >= 7, `[${T}] more contrast: its edge is a strong line (${hex(edge)}, ${ratio(edge, cx.foot).toFixed(1)}:1)`);
    await page.emulateMedia({ contrast: 'no-preference', colorScheme: scheme });
    await sh(page, (t) => t.closeSettings());

    // nothing loops while nothing works
    const looping = [];
    for (const f of page.frames()) if (f.url() !== 'about:blank') looping.push(...await f.evaluate(loops).catch(() => []));
    const own = looping.filter((x) => !/^bx-live-go/.test(x) && !/on .*\blsq\b/.test(x));
    check(own.length === 0, `[${T}] nothing loops but the live line (${own.join('; ') || 'nothing'})`);
  } finally { await closeCtx(ctx, page); }
}

async function sizes(browser, check) {
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1600, height: 1000 } });
  try {
    const heights = async (comfortable) => {
      await page.goto(`${URL}/c/tiles/admin/#components`);
      await page.locator('bx-admin-runtime [data-comp-ctl] select').first().waitFor();
      if (comfortable) await page.evaluate(() => { let m = document.head.querySelector('meta[name="xbin-density"]'); if (!m) { m = document.createElement('meta'); m.name = 'xbin-density'; document.head.append(m); } m.content = 'comfortable'; });
      return page.evaluate(() => {
        const r = document.querySelector('bx-admin').shadowRoot.querySelector('bx-admin-runtime').shadowRoot;
        const h = (e) => Math.round(e.getBoundingClientRect().height * 10) / 10;
        const ctl = r.querySelector('[data-comp-ctl]');
        const rows = [...r.querySelectorAll('tbody tr')].filter((tr) => tr.checkVisibility() && tr.querySelectorAll('td').length > 3).map(h);
        return { input: h(ctl.querySelector('input')), select: [...new Set([...ctl.querySelectorAll('select')].map(h))], least: Math.min(...rows), tab: h(document.querySelector('bx-admin').shadowRoot.querySelector('.groups button')) };
      });
    };
    const c = await heights(false), k = await heights(true);
    check(c.input === 28 && String(c.select) === '28', `compact: a select is as tall as the input beside it (${JSON.stringify(c)})`);
    check(c.least >= 28 && c.least < 30, `compact: a table row is the row token's 28 px (${c.least})`);
    check(k.input === 32 && String(k.select) === '32' && k.least >= 32 && k.least < 34, `comfortable: controls and rows are 32 px (${JSON.stringify(k)})`);

    // a tile's own page: opted in, its selects fit; not opted in, they are the size they were
    const own = async (attrs) => {
      await page.route('**/panes-fixture', (r) => r.fulfill({ contentType: 'text/html', body: `<!doctype html><html ${attrs}><head><link rel="stylesheet" href="/vendor/theme.css"></head><body class="bx"><select><option>One</option></select><input><select multiple><option>One</option></select></body></html>` }));
      await page.goto(`${URL}/panes-fixture`);
      const r = await page.evaluate(() => { const [s, i, m] = [...document.body.children].map((e) => ({ h: Math.round(e.getBoundingClientRect().height), pad: getComputedStyle(e).paddingTop })); return { s, i, m }; });
      await page.unroute('**/panes-fixture');
      return r;
    };
    const opted = await own('data-bx-theme="auto"'), bare = await own('');
    check(opted.s.h === 28 && opted.i.h === 28 && opted.m.pad === '4px', `an opted-in page: a select is as tall as an input, a list keeps its padding (${JSON.stringify(opted)})`);
    check(bare.s.pad === '4px' && bare.s.h > 28, `a page that did not opt in: its select is as it was (${JSON.stringify(bare)})`);
  } finally { await closeCtx(ctx, page); }
}

async function labels(browser, check) {
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1600, height: 1000 } });
  try {
    const tabs = ['components', 'resources', 'sandboxes', 'limits', 'partitions', 'backup', 'users', 'sign-in', 'sessions', 'orgs', 'permsets', 'netsets', 'map', 'vault', 'grants', 'wiring', 'expose', 'settings'];
    await page.goto(`${URL}/c/tiles/admin/#components`);
    await page.locator('bx-admin .groups button').first().waitFor();
    const seen = [];
    const read = async (where) => { for (const l of await page.evaluate(lowerLabels)) seen.push(`${where}: ${l}`); };
    for (const t of tabs) {
      await page.evaluate((h) => { location.hash = h; }, t);
      await page.waitForFunction((h) => document.querySelector('bx-admin').shadowRoot.querySelector('.tabs button.on, .groups button.on') && location.hash.slice(1).startsWith(h), t);
      await page.waitForLoadState('networkidle');
      await read(`admin ${t}`);
    }
    for (const [u, sel] of [['/c/tiles/organisations/', 'bx-organisations h3'], ['/c/tiles/manager/', '.tabs button'], ['/c/tiles/apidocs/', 'bx-apidocs h2'], ['/xbin/settings', 'bx-settings nav'], ['/xbin/inbox', 'bx-inbox header'],
      ['/xbin/devices', 'bx-devices-page button'], ['/xbin/limits', 'bx-limits-page h1'], ['/xbin/llm', 'bx-llm-page h1'], ['/xbin/partitions', 'bx-partitions-page h1']]) {
      await page.goto(URL + u);
      await page.locator(sel).first().waitFor();
      await page.waitForLoadState('networkidle');
      await read(u);
    }
    check(seen.length === 0, `labels, buttons and tabs start with a capital (${[...new Set(seen)].join('; ') || 'all'})`);
  } finally { await closeCtx(ctx, page); }
}

async function phone(browser, check) {
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true });
  try {
    await page.goto(`${URL}/xbin/settings`);
    await page.locator('bx-settings nav button.item').first().waitFor();
    const s = await page.evaluate(() => ({ bg: getComputedStyle(document.querySelector('bx-settings').shadowRoot.querySelector('nav')).backgroundImage, over: document.documentElement.scrollWidth - innerWidth }));
    check(/gradient/.test(s.bg) && s.over <= 0, `a phone: the settings list has the navigation's shade and fits the width (${JSON.stringify(s)})`);
    await page.screenshot({ path: `${OUT}/panes-phone.png` });
    await openShell(page);
    await usePersonalScreen(page);
    await openTile(page, TILE);
    await page.locator(`.card[data-path="${TILE}"] .head button[aria-label="tile menu" i]`).dispatchEvent('click'); // (on a phone another tile may lie over it)
    await page.locator('bx-menu .sheet .it').first().waitFor();
    const sheet = await page.locator('bx-menu .sheet').evaluate((e) => { const r = e.getBoundingClientRect(); return { bg: getComputedStyle(e).backgroundImage, l: r.left, w: r.width }; });
    await page.screenshot({ path: `${OUT}/panes-phone-menu.png` });
    check(/gradient/.test(sheet.bg) && sheet.l === 0 && sheet.w === 390, `a phone: a menu's sheet has the menu's shade, edge to edge (${JSON.stringify(sheet)})`);
  } finally { await closeCtx(ctx, page); }
}

async function panes(browser) {
  const { check, done } = checker('panes');
  const all = [];
  try {
    await theme(browser, 'dark', check, all);
    await theme(browser, 'light', check, all);
    await sizes(browser, check);
    await labels(browser, check);
    await phone(browser, check);
  } finally {
    fs.writeFileSync(`${OUT}/panes.json`, JSON.stringify(all, null, 1));
    log(`panes: ${all.length} pairs, the least ${Math.min(...all.map((p) => p.ratio))}:1`);
  }
  await done();
}

module.exports = { panes };
