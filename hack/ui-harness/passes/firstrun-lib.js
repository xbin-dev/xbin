// hack/ui-harness/passes/firstrun-lib.js — what the first-run pass's two
// files share (firstrun.js: states A–F; firstrun-demo.js: the temporary
// demo's G–J): its constants, a page of its own, the API as the page and as
// bx, the sheet's selectors, and its screenshots.
'use strict';
const path = require('path');
const crypto = require('crypto');
const { fs, OUT, log } = require('../lib');

const SHOTS = process.env.FIRSTRUN_SHOTS || path.join(OUT, 'firstrun-shots');
const S = 'bx-first-run';
const OWED = 'xbin-first-run-model';
const secret = () => crypto.randomBytes(12).toString('base64url');
const redact = (e) => String(e && e.message || e).replace(/token=[0-9a-f]+/g, 'token=…');
const PHONE = { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true };

async function newPage(browser, theme = 'dark', o = {}) {
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 }, deviceScaleFactor: 1, colorScheme: theme, ...o });
  const page = await ctx.newPage();
  page.on('pageerror', (e) => log('firstRun: PAGE ERROR', redact(e)));
  return { ctx, page };
}
const api = (page, p, method = 'GET', body) => page.evaluate(async ([p2, m, b]) => {
  const r = await fetch('/api/xbin' + p2, { method: m, headers: b ? { 'Content-Type': 'application/json' } : {}, body: b ? JSON.stringify(b) : undefined });
  return { status: r.status, body: await r.json().catch(() => null) };
}, [p, method, body]);
const bearer = async (X, p, method = 'GET', body) => {
  const r = await fetch(`${X.url}/api/xbin${p}`, { method, headers: { Authorization: `Bearer ${X.token}`, ...(body ? { 'Content-Type': 'application/json' } : {}) }, body: body ? JSON.stringify(body) : undefined });
  return { status: r.status, body: await r.json().catch(() => null) };
};
const page2Up = (page, phase = 'provider') => page.waitForSelector(`${S} [data-page="model"][data-phase="${phase}"]:not([data-state="left"])`, { timeout: 60000 });
const sheetApi = (page) => page.evaluate((s) => { const el = document.querySelector(s); return el && el.testApi ? el.testApi() : null; }, S);
const text = (page, sel) => page.locator(`${S} ${sel}`).innerText().catch(() => '');
const count = (page, sel) => page.locator(`${S} ${sel}`).count();
const owed = (page) => page.evaluate((k) => localStorage.getItem(k), OWED);

/** shots(page, name): the state at 1280 and 390, dark and light, and at 200 % (a 640-wide viewport) — and whether any of them scrolls sideways. */
async function shots(page, name, { phone = false } = {}) {
  fs.mkdirSync(SHOTS, { recursive: true });
  const sideways = [];
  const sizes = phone ? [[390, 844, 'phone']] : [[1280, 900, 'desktop'], [390, 844, 'phone'], [640, 450, 'zoom200']];
  for (const [w, h, tag] of sizes) {
    await page.setViewportSize({ width: w, height: h });
    for (const theme of tag === 'zoom200' ? ['dark'] : ['dark', 'light']) {
      await page.emulateMedia({ colorScheme: theme });
      await page.waitForTimeout(150);
      await page.screenshot({ path: path.join(SHOTS, `${name}-${tag}-${theme}.png`) });
      const over = await page.evaluate((s) => { const el = document.querySelector(s); return !!el && (el.scrollWidth > el.clientWidth + 1 || document.documentElement.scrollWidth > innerWidth + 1); }, S);
      if (over) sideways.push(`${tag}-${theme}`);
    }
  }
  await page.setViewportSize(phone ? PHONE.viewport : { width: 1280, height: 900 });
  await page.emulateMedia({ colorScheme: 'dark' });
  return sideways;
}

/** firstScreen(page): the signed-in person's screens and open tiles, as the shell has them. */
async function firstScreen(page) {
  const o = await page.evaluate(() => {
    const t = document.querySelector('bx-shell').testApi();
    const flat = (items) => (items || []).flatMap((x) => [x.label, x.hint, x.keywords, ...(x.items ? flat(x.items) : [])]).filter((x) => typeof x === 'string');
    const open = t.canvasMenuItems().find((x) => x.label === 'Open tile');
    return { screens: t.screens.map((s) => ({ name: s.name, mode: s.mode || 'canvas', tiles: s.tiles.map((x) => x.path) })), openTile: flat(open && open.items).join('\n') };
  });
  o.side = [];
  for (const p of ['tiles/manager', 'tiles/apidocs', 'tiles/admin']) if (await page.locator(`.item[data-path="${p}"]`).count()) o.side.push(p); // the sidebar (bx-side's own shadow root)
  return o;
}

module.exports = { SHOTS, S, OWED, secret, redact, PHONE, newPage, api, bearer, page2Up, sheetApi, text, count, owed, shots, firstScreen };
