// hack/ui-harness/passes/firstrun.js — the first-run sheet (D237, D276) and a
// new workspace's first screen (D277), asserted on xbinds of their own
// booted as an install boots one (journey.js boot: no --dev, --isolate, the
// owner-token login), in the states the sheet has:
//
//   A  the installer's default — manual vault, the host's model
//      (XBIN_LLM_CONFIG: what a hosted workspace starts with): page 1 alone,
//      never page 2. A username that starts as "admin", selected; its rule
//      said only when the value breaks it; keyboard-first (Enter moves on,
//      a weak password said in place); Generate (both fields, in clear
//      text, a line to keep it) and Copy (what it copied is the field's);
//      a repeat edited by hand that no longer matches (nothing made); no
//      "Not now" — a browser that said it before D276 sees the sheet; the
//      shell framed by another page (no sheet there); the phone (390 wide,
//      touch): 16 px fields, 44 px targets, Generate and Copy by touch, the
//      button above a keyboard; then the whole of it: signed in as the
//      account, the vault unsealed, the agent on for them alone — and the
//      dock closed; the first screen Tiled, the welcome tile alone, the
//      Tile Manager, API docs and admin console in the sidebar and in Open
//      tile; a second browser gets no sheet, and the swap route refuses
//      everyone outside the bootstrap state
//   B  no model (no host file), the host unseals: page 1 without vault
//      fields; POST /users's answer lost (the sheet finds the account);
//      page 2 in place: the presets, no skip; a reload brings page 2 back
//      as the new account; Other — an address that answers nothing, a key
//      the provider refuses (hack/fakeopenai -key), each said in place and
//      the upstream taken out again; the right key: the models listed, one
//      preselected; a reload there keeps the choice open; Continue: the
//      default model set, the agent on, no mark left
//   C  the host's preset {"workspaceAgent": {"enabled": true, "who":
//      "admins"}}: on for the new admin with no click, the host's locks on
//      the API; the vault's setup fails (answered 500 by the pass): the
//      account is made, the person signed in, the sheet says what is left
//   D  the host's "workspaceAgent": false: the sheet says the host turned
//      agents off; and a vault that is set up and sealed (its status and
//      the unseal answered by the pass): one field to unlock it, tried
//      first, a wrong passphrase said in place with nothing made
//   E  an older workspace scaffold (the last release's shell/ and root/,
//      HARNESS_PREV_SCAFFOLD, default v0.3.89: its hook) on this xbind, no
//      model, manual vault whose setup fails once: the old hook mounts
//      this sheet; page 2 asks the vault again first; a second tab — the
//      old shell, which doesn't bring page 2 back — is the workspace as
//      ever, nothing blocked; then Connect and Continue; no dock; the old
//      root page's first screen (Canvas, four tiles)
//   F  no vault (--insecure-vault), no model, on a phone (390 wide,
//      touch): both pages by touch, page 2 saying where the key is kept,
//      then on to the app: settings → add a device, whose code a tap
//      opens in the xbin app on this phone
//   G  a temporary demo (XBIN_TEMP_DEMO, D304) with the host's model, what
//      a hosted try-it instance is: the login URL ends in the workspace,
//      reloaded, as the account "admin" — the sheet drew its demo state and
//      never page 1's form nor page 2 (WATCH, from the first byte of every
//      document); the vault unsealed, the agent on for admin alone, one
//      account; a second browser lands as admin and never mounts the
//      sheet; a browser whose cookie the link set before the account
//      existed (the token itself) gets the sheet's demo state and ends as
//      admin, no second account; after a restart the link is admin again,
//      the vault opened by xbind; then the link's sessions end with the
//      link: rotating the owner token from the link's browser (or turning
//      token sign-in off) is refused, as a bearer it is done — that browser
//      is signed out at once, a reload lands on /login, the old link is
//      refused and the new one signs in as admin
//   H  a temporary demo without a model: the login URL leads to page 2,
//      signed in as admin, page 1's form never drawn, no vault field
//   I  a temporary demo whose one call fails (answered 500 by the pass,
//      after it held the call for the screenshots of "Making the demo's
//      account…", at 1280 and on a phone, its status under the words, the
//      sheet's layer over the phone drawer's): said in place, Try again
//      has focus, no form; Try again completes it. Then the call's other
//      ends, each in a browser holding the cookie the link set before the
//      account existed: another tab signs it in while the sheet asks (the
//      sheet reloads), the answer lost after xbind signed it in (the sheet
//      finds it signed in), a 409 (the page reloads, the next call is
//      made) — never an error view, never a form, always admin, one account
//   J  a demo whose vault was set up before it was one (the host's
//      passphrase, then booted again as a demo without it): the vault stays
//      sealed; the link → the demo's sheet → what is left: the vault is
//      locked → Continue → the workspace as admin
//
// A screenshot of each state at 1280 and 390 wide, dark and light, and at
// 200 % zoom (FIRSTRUN_SHOTS, default out/firstrun-shots). Passwords, keys
// and passphrases are made per run and never logged; the login URL's token
// is redacted from every error. Needs HARNESS_ISOLATE=1 and `make sealed`,
// like the journey passes; it uses nothing of the seeded workspace, and
// boots on the journey's port ($PORT+3), its scripted model on $PORT+4.
'use strict';
const path = require('path');
const crypto = require('crypto');
const { spawnSync } = require('child_process');
const { fs, OUT, log, checker } = require('../lib');
const J0 = require('./journey');

const SHOTS = process.env.FIRSTRUN_SHOTS || path.join(OUT, 'firstrun-shots');
const PREV = process.env.HARNESS_PREV_SCAFFOLD || 'v0.3.89';
const S = 'bx-first-run';
const OWED = 'xbin-first-run-model';
const secret = () => crypto.randomBytes(12).toString('base64url');
const redact = (e) => String(e && e.message || e).replace(/token=[0-9a-f]+/g, 'token=…');
const PASS = /^[a-hjkmnp-z2-9]{4}(-[a-hjkmnp-z2-9]{4}){4}$/;
const PHONE = { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true };

async function newPage(browser, theme = 'dark', o = {}) {
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 }, deviceScaleFactor: 1, colorScheme: theme, ...o });
  const page = await ctx.newPage();
  page.on('pageerror', (e) => log('firstRun: PAGE ERROR', redact(e)));
  return { ctx, page };
}
async function open(page, X) {
  try { await page.goto(`${X.url}/login?token=${X.token}`); } catch (e) { throw new Error(`open the login URL: ${redact(e)}`); }
  await J0.shellUp(page);
}
const api = (page, p, method = 'GET', body) => page.evaluate(async ([p2, m, b]) => {
  const r = await fetch('/api/xbin' + p2, { method: m, headers: b ? { 'Content-Type': 'application/json' } : {}, body: b ? JSON.stringify(b) : undefined });
  return { status: r.status, body: await r.json().catch(() => null) };
}, [p, method, body]);
const bearer = async (X, p, method = 'GET', body) => {
  const r = await fetch(`${X.url}/api/xbin${p}`, { method, headers: { Authorization: `Bearer ${X.token}`, ...(body ? { 'Content-Type': 'application/json' } : {}) }, body: body ? JSON.stringify(body) : undefined });
  return { status: r.status, body: await r.json().catch(() => null) };
};
const sheetUp = (page) => page.waitForSelector(`${S} [data-state="form"] #bxfr-id`, { timeout: 30000 });
const page2Up = (page, phase = 'provider') => page.waitForSelector(`${S} [data-page="model"][data-phase="${phase}"]:not([data-state="left"])`, { timeout: 60000 });
const activeId = (page) => page.evaluate(() => (document.activeElement && document.activeElement.id) || '');
const sheetApi = (page) => page.evaluate((s) => { const el = document.querySelector(s); return el && el.testApi ? el.testApi() : null; }, S);
const text = (page, sel) => page.locator(`${S} ${sel}`).innerText().catch(() => '');
const count = (page, sel) => page.locator(`${S} ${sel}`).count();
const owed = (page) => page.evaluate((k) => localStorage.getItem(k), OWED);
const upstreams = async (X) => ((await bearer(X, '/llm/config')).body.upstreams || []).filter((u) => u.source !== 'host').map((u) => u.name);
// pagesSeen(page): from now on, every page the sheet shows is written down in this tab (it survives the reload)
const watchPages = (page) => page.evaluate(() => {
  sessionStorage.setItem('fr-pages', '');
  new MutationObserver(() => { const p = document.querySelector('bx-first-run [data-page]'); if (p) sessionStorage.setItem('fr-pages', `${sessionStorage.getItem('fr-pages')} ${p.dataset.page}`); })
    .observe(document.body, { subtree: true, childList: true, attributes: true, attributeFilter: ['data-page'] });
});

// WATCH — an init script (addInitScript): from the first byte of every
// document of the context's tabs, a MutationObserver on the whole document
// writes down, in the tab's sessionStorage (so across the sheet's reload),
// each document (loads), each sheet mounted (sheet), the id of every one of
// the sheet's fields (ids), each Try again it drew (retry) and each state
// and page its plate shows. Records
// reach an observer before the browser paints again (microtasks run before
// rendering) and hold the inserted nodes themselves, with what is inside
// them — so a field drawn for one frame, or added and taken away before
// the observer ran, is still written down.
const WATCH_KEY = 'fr-watch';
function WATCH() {
  if (window.top !== window.self || !/^https?:$/.test(location.protocol)) return;
  const KEY = 'fr-watch', SEL = 'bx-first-run, [id^="bxfr-"], .plate[data-state], [data-retry]';
  let w = {};
  try { w = JSON.parse(sessionStorage.getItem(KEY) || '{}') || {}; } catch { /* none yet */ }
  w = { loads: (w.loads || 0) + 1, sheet: w.sheet || 0, retry: w.retry || 0, ids: w.ids || [], states: w.states || [], pages: w.pages || [] };
  const save = () => { try { sessionStorage.setItem(KEY, JSON.stringify(w)); } catch { /* no storage */ } };
  const add = (k, v) => { if (v && !w[k].includes(v)) w[k].push(v); };
  const note = (el) => {
    if (el.localName === 'bx-first-run') w.sheet++;
    if (el.hasAttribute('data-retry')) w.retry++;
    if (el.id && el.id.startsWith('bxfr-')) add('ids', el.id);
    if (el.classList.contains('plate') && el.closest('bx-first-run')) { add('states', el.dataset.state); add('pages', el.dataset.page); }
  };
  save();
  new MutationObserver((recs) => {
    for (const r of recs) {
      if (r.type === 'attributes') { if (r.target.matches(SEL)) note(r.target); continue; }
      for (const n of r.addedNodes) if (n.nodeType === 1) { if (n.matches(SEL)) note(n); n.querySelectorAll(SEL).forEach(note); }
    }
    save();
  }).observe(document, { subtree: true, childList: true, attributes: true, attributeFilter: ['data-state', 'data-page', 'id'] });
}
const PAGE1 = ['bxfr-id', 'bxfr-pw', 'bxfr-vault', 'bxfr-repeat']; // page 1's fields: the form a demo never draws
const watched = (page) => page.evaluate((k) => JSON.parse(sessionStorage.getItem(k) || 'null'), WATCH_KEY).catch(() => null);
/** untilWatched(page, pred, what): WATCH's notes once pred holds (polled from here: the tab navigates meanwhile). */
async function untilWatched(page, pred, what, timeout = 60000) {
  const end = Date.now() + timeout;
  for (;;) {
    const w = await watched(page);
    if (w && pred(w)) return w;
    if (Date.now() > end) throw new Error(`${what}: not within ${timeout / 1000} s (${JSON.stringify(w)})`);
    await new Promise((r) => setTimeout(r, 100));
  }
}
const seenForm = (w) => (w ? w.ids.filter((id) => PAGE1.includes(id)) : ['(nothing watched)']);
/** watchedPage(browser, theme, o): newPage, WATCH on every document of it from now on. */
async function watchedPage(browser, theme, o) {
  const p = await newPage(browser, theme, o);
  await p.ctx.addInitScript(WATCH);
  return p;
}
/** link(page, X): the login URL, without waiting for its page to load (the demo's sheet may reload it before it does). */
async function link(page, X) {
  try { await page.goto(`${X.url}/login?token=${X.token}`, { waitUntil: 'commit' }); } catch (e) { throw new Error(`open the login URL: ${redact(e)}`); }
}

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

/** phoneChecks(page, check, tag): at 390 wide — fields at 16 px (iOS zooms into a smaller one), targets 44 px tall, the page's button above a keyboard (the visible part 450 tall), nothing sideways. */
async function phoneChecks(page, check, tag) {
  const m = await page.evaluate((s) => {
    const el = document.querySelector(s);
    const fields = [...el.querySelectorAll('input:not([hidden]), select')].map((x) => parseFloat(getComputedStyle(x).fontSize));
    const targets = [...el.querySelectorAll('button:not(.link), input:not([hidden]), select')].filter((x) => x.offsetParent).map((x) => Math.round(x.getBoundingClientRect().height));
    return { fields, targets, wide: el.scrollWidth > el.clientWidth + 1 };
  }, S);
  check(m.fields.length > 0 && m.fields.every((n) => n >= 16), `${tag}: every field at 16 px or more on a phone (${m.fields.join(' ')})`);
  check(m.targets.every((n) => n >= 44), `${tag}: every button and field 44 px tall or more (${m.targets.join(' ')})`);
  check(!m.wide, `${tag}: nothing scrolls sideways at 390`);
  await page.setViewportSize({ width: 390, height: 450 }); // a keyboard up: the part of the screen it leaves
  await page.waitForTimeout(200);
  const b = await page.locator(`${S} [data-primary]`).boundingBox();
  check(!!b && b.y >= 0 && b.y + b.height <= 450, `${tag}: with a keyboard's worth of the screen gone, the page's button is still in view (${b && Math.round(b.y)}–${b && Math.round(b.y + b.height)} of 450)`);
  await page.setViewportSize(PHONE.viewport);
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

async function stateA(browser, check) {
  const X = await J0.boot('firstrun-a');
  const P = { id: 'ada', password: secret() };
  const ctxs = [];
  try {
    // ---- page 1, as the login URL opens it ----
    let { ctx, page } = await newPage(browser);
    ctxs.push(ctx);
    await ctx.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: X.url });
    await open(page, X);
    await sheetUp(page);
    // a browser that said "Not now" before D276 is asked like any other: the mark is read by no hook of today's, and the sheet takes it away
    await page.evaluate(() => localStorage.setItem('xbin-first-run-skipped', '1'));
    await page.reload();
    await J0.shellUp(page);
    await sheetUp(page);
    check(await page.evaluate(() => localStorage.getItem('xbin-first-run-skipped')) === null, 'A: a browser that said "Not now" before is asked again, and the old mark is gone');
    const boot = await api(page, '/first-run');
    check(boot.status === 200 && boot.body.bootstrap === true, 'A: GET /first-run — the owner token\'s browser session, no accounts: bootstrap');
    check((await bearer(X, '/first-run')).body.bootstrap === false, 'A: bx\'s bearer is no browser: not the bootstrap state');
    const t = await sheetApi(page);
    check(t && t.plan.vault === 'new' && t.plan.model === false && t.plan.agent.kind === 'offer', `A: the plan — two vault fields, the host's model (no page 2), the agent turned on at the end (${JSON.stringify(t && t.plan)})`);
    const labels = await page.evaluate((s) => [...document.querySelectorAll(`${s} label`)].map((l) => l.textContent.trim()), S);
    check(labels.join('|') === 'Username|Password|A passphrase for the vault|The passphrase again', `A: the fields — a username, no name, no sign-in name made from one (${labels.join(' | ')})`);
    check(await page.evaluate(() => { const a = document.activeElement; return a.id === 'bxfr-id' && a.value === 'admin' && a.selectionStart === 0 && a.selectionEnd === 5; }), 'A: focus starts in the username, "admin" in it and selected');
    check(await count(page, '[data-id-rule]') === 0, 'A: "admin" breaks no rule: no rule said');
    check(await text(page, '[data-primary]') === 'Create my account' && await count(page, '[data-quiet]') === 0 && await count(page, '[data-skip]') === 0
      && await count(page, '[data-agent]') === 0, 'A: one button, "Create my account" — no quiet one, no "Not now", no agent box');
    check(/cannot be recovered/.test(await text(page, '#bxfr-vault-hint')) && /bxfr-vault-hint/.test(await page.getAttribute(`${S} #bxfr-vault`, 'aria-describedby')),
      'A: the vault\'s "cannot be recovered" line, over its two fields (and the passphrase\'s description)');
    check(/admin console, user management → sign-in\./.test(await text(page, '[data-token]')), 'A: the sign-in link keeps working until it is turned off — said, with the admin console\'s real place');
    check(await page.evaluate(() => document.querySelector('bx-shell').inert === true), 'A: the shell behind the sheet is inert');
    check(await page.evaluate(() => !document.querySelector('bx-shell').shadowRoot.querySelector('.alerts')), 'A: no first-run hint under the sheet (no card, no alert)');
    const ac = await page.evaluate((s) => [...document.querySelectorAll(`${s} input`)].map((i) => `${i.name}:${i.autocomplete}`).join(' '), S);
    check(/username:username/.test(ac) && /password:new-password/.test(ac) && /vault-passphrase:off/.test(ac), `A: a password manager is offered the new credential, not the vault's (${ac})`);
    check(await page.evaluate((s) => document.querySelector(`${s} #bxfr-vault`).form.id !== document.querySelector(`${s} #bxfr-pw`).form.id, S), 'A: the vault\'s fields are not the sign-up form\'s');
    const wide = await shots(page, 'a-sheet');
    check(wide.length === 0, `A: the sheet never scrolls sideways — 1280, 390, 200 % (${wide.join(' ') || 'none'})`);

    // the shell framed by another page of the same site (a tile origin can): no sheet there, nothing said
    const fr = await newPage(browser);
    ctxs.push(fr.ctx);
    await open(fr.page, X);
    await sheetUp(fr.page);
    await fr.page.evaluate(() => { const f = document.createElement('iframe'); f.id = 'framed-shell'; f.src = '/c/root/'; f.style.cssText = 'position:fixed;inset:0;z-index:2000;width:100%;height:100%'; document.body.append(f); });
    const inner = await (await fr.page.waitForSelector('#framed-shell')).contentFrame();
    await inner.waitForFunction(() => { const x = document.querySelector('bx-shell')?.testApi?.(); return !!x && x.screens.length > 0; }, null, { timeout: 30000 });
    await inner.waitForFunction(async () => (await (await fetch('/api/xbin/first-run')).json()).bootstrap === true, null, { timeout: 10000 });
    let mounted = false;
    for (let i = 0; i < 12 && !mounted; i++) { mounted = (await inner.locator('bx-first-run').count()) > 0; if (!mounted) await fr.page.waitForTimeout(250); }
    check(!mounted && await inner.evaluate(() => document.querySelector('bx-shell').inert === false), 'A: the shell framed by another page: no sheet inside the frame, the shell as it is');
    await fr.ctx.close();

    // ---- keyboard-first, and errors in place ----
    await page.keyboard.type('Ada Smith'); // over the selected "admin"
    check((await sheetApi(page)).fields.id === 'ada smith' && await count(page, '[data-id-rule]') === 1
      && await page.getAttribute(`${S} #bxfr-id`, 'aria-invalid') === 'true', 'A: typing replaces "admin" (lowercase); a value that breaks the rule says the rule');
    await shots(page, 'a-username-rule');
    await page.fill(`${S} #bxfr-id`, P.id);
    check(await count(page, '[data-id-rule]') === 0, 'A: …and says nothing once it is right');
    await page.keyboard.press('Enter');
    check(await activeId(page) === 'bxfr-pw', 'A: Enter in the username moves on to the password');
    await page.keyboard.type('short');
    await page.keyboard.press('Enter');
    check(await count(page, '[data-err="password"]') === 1 && await activeId(page) === 'bxfr-pw', 'A: a weak password — said under it, and the cursor stays');
    check(await page.getAttribute(`${S} #bxfr-pw`, 'aria-invalid') === 'true' && /bxfr-pw-err/.test(await page.getAttribute(`${S} #bxfr-pw`, 'aria-describedby')), 'A: the error is the field\'s (aria-invalid, aria-describedby)');
    await shots(page, 'a-weak-password');
    await page.fill(`${S} #bxfr-pw`, P.password);
    await page.press(`${S} #bxfr-pw`, 'Enter');
    check(await activeId(page) === 'bxfr-vault', 'A: Enter moves on to the vault\'s passphrase');
    check(await count(page, '[data-copy]') === 0 && await count(page, '[data-keep]') === 0, 'A: before Generate: no Copy, no line to keep it');
    await page.click(`${S} [data-generate]`);
    const pass = await page.inputValue(`${S} #bxfr-vault`);
    check(PASS.test(pass) && await page.inputValue(`${S} #bxfr-repeat`) === pass, 'A: Generate fills both fields with one passphrase — five groups of four unambiguous letters');
    check(await page.getAttribute(`${S} #bxfr-vault`, 'type') === 'text' && await page.getAttribute(`${S} #bxfr-repeat`, 'type') === 'text', 'A: …shown in clear text');
    check(/you type it again each time xbin restarts/.test(await text(page, '[data-keep]')) && /cannot be recovered/.test(await text(page, '#bxfr-vault-hint')),
      'A: …a line says to keep it and that it is typed after each restart; the "cannot be recovered" warning stays');
    await page.click(`${S} [data-copy]`);
    await page.waitForFunction((s) => /Copied/.test(document.querySelector(`${s} [data-copy]`).textContent), S, { timeout: 5000 }).catch(() => {});
    const clip = await page.evaluate(() => navigator.clipboard.readText()).catch(() => '');
    check(/Copied/.test(await text(page, '[data-copy]')) && clip === pass, 'A: Copy puts the passphrase on the clipboard, and says it copied');
    await shots(page, 'a-generated');
    const again = await page.click(`${S} [data-generate]`).then(() => page.inputValue(`${S} #bxfr-vault`));
    check(PASS.test(again) && again !== pass && /Copy/.test(await text(page, '[data-copy]')) && !/Copied/.test(await text(page, '[data-copy]')), 'A: Generate again: another passphrase, to copy again');
    await page.fill(`${S} #bxfr-repeat`, `${again}x`); // edited by hand: allowed, and checked
    await page.press(`${S} #bxfr-repeat`, 'Enter'); // the last field: the primary button
    await page.waitForSelector(`${S} [data-err="repeat"]`, { timeout: 5000 });
    check(/don't match/.test(await text(page, '[data-err="repeat"]')), 'A: a repeat edited so it doesn\'t match — said under it');
    check(((await bearer(X, '/users')).body.users || []).length === 0, 'A: …and nothing was made');
    await shots(page, 'a-repeat-mismatch');
    await page.fill(`${S} #bxfr-repeat`, again);

    // ---- the phone: 390 wide, touch ----
    const ph = await newPage(browser, 'dark', PHONE);
    ctxs.push(ph.ctx);
    await ph.ctx.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: X.url });
    await open(ph.page, X);
    await sheetUp(ph.page);
    await ph.page.locator(`${S} [data-generate]`).tap();
    await ph.page.locator(`${S} [data-copy]`).tap();
    await ph.page.waitForTimeout(300);
    check(PASS.test(await ph.page.inputValue(`${S} #bxfr-vault`)) && /Cop/.test(await text(ph.page, '[data-copy]')), 'A (phone): Generate and Copy by touch');
    await phoneChecks(ph.page, check, 'A (phone)');
    await shots(ph.page, 'a-phone', { phone: true });
    await ph.ctx.close();

    // ---- the whole of it ----
    await watchPages(page);
    const t0 = Date.now();
    await Promise.all([page.waitForNavigation({ timeout: 60000 }), page.click(`${S} [data-primary]`)]);
    await J0.shellUp(page);
    const seen = await page.evaluate(() => sessionStorage.getItem('fr-pages'));
    check(!/model/.test(seen || ''), `A: the host's model: page 2 never showed (${(seen || '').trim().split(' ').filter((x, i, a) => a.indexOf(x) === i).join(' ')})`);
    const who = await api(page, '/whoami');
    check(who.body.kind === 'user' && who.body.id === 'ada' && who.body.role === 'admin' && who.body.name === 'ada', `A: this browser is signed in as the new admin account, named by its username (${who.body.kind} ${who.body.id} "${who.body.name}"; ${Date.now() - t0} ms)`);
    check((await bearer(X, '/vault-status')).body.mode === 'unsealed', 'A: the vault is set up and unsealed');
    check((await upstreams(X)).length === 0, 'A: nothing of the connector touched: the host\'s model is the one');
    const ws = await api(page, '/delegate/workspace');
    check(ws.body.enabled === true && ws.body.by === 'user:ada' && ws.body.who && ws.body.who.everyone === false && ws.body.who.entries === 1, `A: workspace agents on, by ada, for ada alone — never "everyone" (${JSON.stringify(ws.body.who)})`);
    await page.waitForTimeout(2000);
    check(await page.locator('bx-agent-dock[open]').count() === 0, 'A: the dock stays closed: nothing opens by itself (D276)');
    check(await owed(page) === null && await page.evaluate(() => sessionStorage.getItem('xbin-first-run')) === null, 'A: no mark left in this browser');
    check(await page.evaluate(() => !document.querySelector('bx-shell').shadowRoot.querySelector('.alerts .alert.warn')), 'A: after the sheet, no first-run hint stacks on top (no setup card, no vault alert)');
    // ---- the first screen (D277) ----
    await page.locator('.item[data-path="tiles/manager"]').first().waitFor({ state: 'attached', timeout: 20000 }).catch(() => {});
    const fs1 = await firstScreen(page);
    check(fs1.screens.length === 1 && fs1.screens[0].name === 'Home' && fs1.screens[0].mode === 'tiled' && fs1.screens[0].tiles.join(' ') === 'apps/welcome',
      `A: the first screen is Tiled, the welcome tile alone (${JSON.stringify(fs1.screens)})`);
    check(['tiles/manager', 'tiles/apidocs', 'tiles/admin'].every((p) => fs1.side.includes(p) && fs1.openTile.includes(p)),
      `A: the Tile Manager, API docs and the admin console stay a click away — the sidebar and Open tile (${['tiles/manager', 'tiles/apidocs', 'tiles/admin'].map((p) => `${p}:${fs1.side.includes(p) ? 'side' : '-'}/${fs1.openTile.includes(p) ? 'open' : '-'}`).join(' ')})`);
    await page.waitForSelector('.card[data-path="apps/welcome"] bx-frame', { state: 'attached', timeout: 20000 });
    await page.screenshot({ path: path.join(SHOTS, 'a-first-screen-desktop-dark.png') });
    await page.emulateMedia({ colorScheme: 'light' });
    await page.screenshot({ path: path.join(SHOTS, 'a-first-screen-desktop-light.png') });
    await page.emulateMedia({ colorScheme: 'dark' });
    await page.setViewportSize({ width: 390, height: 844 });
    await page.waitForTimeout(400);
    await page.screenshot({ path: path.join(SHOTS, 'a-first-screen-phone-dark.png') });
    await page.setViewportSize({ width: 1280, height: 900 });

    // ---- afterwards: no sheet, and the swap refused outside the bootstrap state ----
    const late = await newPage(browser);
    ctxs.push(late.ctx);
    await open(late.page, X);
    await late.page.waitForTimeout(2500);
    check(await late.page.locator(S).count() === 0 && (await api(late.page, '/first-run')).body.bootstrap === false, 'A: a second browser, once an account exists: no sheet');
    const swap = { id: 'ada', password: P.password };
    check((await api(late.page, '/first-run/session', 'POST', swap)).status === 409, 'A: the swap, from the token\'s browser session once the account signed in: 409');
    check((await api(page, '/first-run/session', 'POST', swap)).status === 403, 'A: …from the account\'s own session: 403');
    check((await bearer(X, '/first-run/session', 'POST', swap)).status === 403, 'A: …with bx\'s bearer token: 403');
    check((await bearer(X, '/whoami')).body.kind === 'root', 'A: the owner token stays the bootstrap credential');
  } finally {
    for (const c of ctxs) await c.close().catch(() => {});
    await X.stop();
  }
}

/** connect(page, {url, key}): page 2's provider phase — Other, its base URL and a key — and Connect. */
async function connect(page, { url, key }) {
  if (!(await page.locator(`${S} [data-provider="other"][aria-pressed="true"]`).count())) await page.click(`${S} [data-provider="other"]`);
  await page.fill(`${S} #bxfr-url`, url);
  await page.fill(`${S} #bxfr-key`, key);
  await page.click(`${S} [data-primary]`);
  await page.waitForFunction((s) => { const t = document.querySelector(s)?.testApi(); return !!t && !t.busy; }, S, { timeout: 60000 });
}

async function stateB(browser, check) {
  const KEY = `sk-fake-${secret()}`;
  const X = await J0.boot('firstrun-b', { llm: false, vault: secret(), fakeKey: KEY });
  const { ctx, page } = await newPage(browser);
  try {
    await open(page, X);
    await sheetUp(page);
    const t = await sheetApi(page);
    check(t.plan.vault === '' && await count(page, '#bxfr-vault') === 0, 'B: the host unseals: no vault field');
    check(t.plan.model === true && await count(page, '[data-agent]') === 0 && await text(page, '[data-primary]') === 'Create my account', 'B: no model: page 2 follows; page 1 says nothing of the agent');
    const wide = await shots(page, 'b-account');
    check(wide.length === 0, `B: never sideways (${wide.join(' ') || 'none'})`);
    // the answer to POST /users is lost — the account is made, the page hears a network error: the
    // sheet looks for it before saying anything, and goes on with it; never a second admin
    let lost = false;
    await page.route('**/api/xbin/users', async (r) => {
      if (r.request().method() !== 'POST' || lost) return r.continue();
      lost = true;
      await r.fetch();
      return r.abort('failed');
    });
    await page.fill(`${S} #bxfr-id`, 'bo');
    await page.fill(`${S} #bxfr-pw`, secret());
    await page.press(`${S} #bxfr-pw`, 'Enter');
    await page2Up(page);
    const who = await api(page, '/whoami');
    check(who.body.id === 'bo' && who.body.role === 'admin', `B: Enter in the last field is the button: signed in as bo (${who.body.id})`);
    const accounts = ((await bearer(X, '/users')).body.users || []).map((u) => u.id);
    check(lost && accounts.join(' ') === 'bo', `B: POST /users answered nothing, the account was made: the sheet went on with it, one admin (${accounts.join(' ')})`);
    check(await owed(page) === 'bo', 'B: this browser owes bo page 2 (its mark)');
    // ---- page 2 ----
    check(await text(page, 'h1') === 'Connect a language model', 'B: page 2 — "Connect a language model", in place');
    const btns = await page.evaluate((s) => [...document.querySelectorAll(`${s} button`)].map((b) => b.textContent.trim()).join('|'), S);
    check(btns === 'OpenAI|OpenRouter|Other|Connect', `B: the presets and Connect — no skip, no "not now" (${btns})`);
    check(await page.getAttribute(`${S} [data-provider="openai"]`, 'aria-pressed') === 'true' && /xbin calls https:\/\/api\.openai\.com\/v1\./.test(await text(page, '[data-calls]')),
      'B: OpenAI to start, saying where calls go');
    check(/vault/.test(await text(page, '[data-key-hint]')) && await activeId(page) === 'bxfr-key', 'B: the key — kept in the vault, said — has the keys');
    check(await page.evaluate(() => document.querySelector('bx-shell').inert === true), 'B: the shell behind page 2 is inert');
    await shots(page, 'b-model');
    // a reload during page 2: page 2 again, as bo
    await page.reload();
    await J0.shellUp(page);
    await page2Up(page);
    check((await api(page, '/whoami')).body.id === 'bo' && (await sheetApi(page)).page === 'model', 'B: a reload during page 2 shows page 2 again, as the new account');
    check(!/doesn’t exist any more/.test(await page.locator('bx-shell').evaluate((el) => (el.shadowRoot || el).textContent || '')),
      'B: …and the shell behind it does not complain about the token’s screen while the sheet is up');
    await page.click(`${S} [data-provider="other"]`);
    check(await activeId(page) === 'bxfr-url' && /OpenAI-compatible/.test(await text(page, '#bxfr-url-hint')) && await page.getAttribute(`${S} #bxfr-url`, 'placeholder') === 'https://api.example.com/v1',
      'B: Other: the base URL, with what it is and an example');
    await shots(page, 'b-model-other');
    await page.click(`${S} [data-primary]`);
    check(await count(page, '[data-err="url"]') === 1, 'B: no address: said under it');
    // an address that answers nothing
    await connect(page, { url: 'http://127.0.0.1:1/v1', key: 'sk-anything' });
    check(/couldn't reach 127\.0\.0\.1:1 \(/.test(await text(page, '[data-err="url"]')) && (await sheetApi(page)).phase === 'provider', `B: an address that answers nothing — said under the address (${await text(page, '[data-err="url"]')})`);
    check((await upstreams(X)).length === 0, 'B: …and the provider it put in is taken out again');
    await shots(page, 'b-unreachable');
    // a key the provider refuses
    await connect(page, { url: X.fake, key: 'sk-wrong' });
    check(/refused this key/.test(await text(page, '[data-err="key"]')) && await page.inputValue(`${S} #bxfr-key`) === '' && await activeId(page) === 'bxfr-key',
      `B: a refused key — said under the key, the field emptied for the right one (${await text(page, '[data-err="key"]')})`);
    check((await upstreams(X)).length === 0, 'B: …and nothing of it kept');
    await shots(page, 'b-refused-key');
    // the right key
    await connect(page, { url: X.fake, key: KEY });
    await page2Up(page, 'pick');
    const p = await sheetApi(page);
    check(/answered: it lists 3 models/.test(await text(page, '[data-connected]')) && [...p.models].sort().join(' ') === 'local/fake-chat local/fake-think local/gpt-5-fake' && p.fields.model === 'local/fake-chat',
      `B: the right key: its models listed, one preselected (${p.models.join(' ')} → ${p.fields.model})`);
    check(await page.inputValue(`${S} #bxfr-model`) === 'local/fake-chat' && await activeId(page) === 'bxfr-model', 'B: …in a picker that has the keys');
    const cfg = (await bearer(X, '/llm/config')).body;
    const up = (cfg.upstreams || []).find((u) => u.name === 'local');
    check(up && up.baseURL === X.fake && up.key && up.key.set && up.key.source === 'vault' && !cfg.defaults.model, `B: the provider is in, its key in the vault; no default yet (${JSON.stringify(up && up.key)})`);
    await shots(page, 'b-pick');
    // a reload while choosing: the choice is open again
    await page.reload();
    await J0.shellUp(page);
    await page2Up(page, 'pick');
    check((await sheetApi(page)).fields.model === 'local/fake-chat', 'B: a reload while choosing: page 2 again, the model to choose');
    await page.selectOption(`${S} #bxfr-model`, 'local/gpt-5-fake');
    await watchPages(page);
    await Promise.all([page.waitForNavigation({ timeout: 60000 }), page.click(`${S} [data-primary]`)]);
    await J0.shellUp(page);
    const llm = (await api(page, '/llm')).body;
    check(llm.configured === true && llm.defaults.model === 'local/gpt-5-fake', `B: Continue — the default model set (${llm.defaults.model})`);
    check((await upstreams(X)).join(' ') === 'local', 'B: one provider, the one that worked');
    const ws = await api(page, '/delegate/workspace');
    check(ws.body.enabled === true && ws.body.who && ws.body.who.entries === 1 && ws.body.who.everyone === false, 'B: then the agent, turned on for bo alone');
    await page.waitForTimeout(2000);
    check(await page.locator(S).count() === 0 && await owed(page) === null && await page.locator('bx-agent-dock[open]').count() === 0, 'B: the workspace: no sheet, no mark, the dock closed');
    await page.reload();
    await J0.shellUp(page);
    await page.waitForTimeout(1500);
    check(await page.locator(S).count() === 0, 'B: …and none after a reload');
  } finally {
    await ctx.close().catch(() => {});
    await X.stop();
  }
}

async function stateC(browser, check) {
  const X = await J0.boot('firstrun-c', { host: { workspaceAgent: { enabled: true, who: 'admins' } } });
  const { ctx, page } = await newPage(browser);
  try {
    await open(page, X);
    await sheetUp(page);
    const t = await sheetApi(page);
    check(t.plan.agent.kind === 'host-on' && /Your host has turned on your workspace agent: it is in the top bar once you are in\./.test(await text(page, '[data-agent]')),
      'C: the host\'s preset: the sheet says the agent is on for them, and where');
    check(await text(page, '[data-primary]') === 'Create my account', 'C: …and the button needs to turn nothing on');
    const ws0 = await bearer(X, '/delegate/workspace');
    check(ws0.body.enabled === true && ws0.body.by === 'host' && ws0.body.locks && ws0.body.locks.enabled.locked && ws0.body.locks.who.locked, `C: on by the host, enabled and who locked (${JSON.stringify(ws0.body.locks)})`);
    check((await bearer(X, '/delegate/workspace', 'PUT', { enabled: false })).status === 409, 'C: the host\'s switch can\'t be turned off through the API (409)');
    await shots(page, 'c-host-on');
    // the vault's setup fails (answered by the pass): the account is made anyway, and what is left is said
    await page.route('**/api/xbin/vault-unseal', (r) => r.fulfill({ status: 500, contentType: 'application/json', body: '{"error":"the disk is full"}' }));
    await page.fill(`${S} #bxfr-id`, 'cy');
    await page.fill(`${S} #bxfr-pw`, secret());
    await page.fill(`${S} #bxfr-vault`, 'v');
    await page.fill(`${S} #bxfr-repeat`, 'v');
    await page.click(`${S} [data-primary]`);
    await page.waitForSelector(`${S} [data-state="left"]`, { timeout: 30000 });
    check(/The vault isn't set up \(the disk is full\)\. Set it up in the admin console: vault\./.test(await text(page, '[data-left]')), 'C: the vault failed: the sheet says what is left, and where');
    check((await api(page, '/whoami')).body.id === 'cy', 'C: …and the person is signed in as their account all the same, not locked out');
    await shots(page, 'c-vault-left');
    await page.unroute('**/api/xbin/vault-unseal');
    await Promise.all([page.waitForNavigation({ timeout: 60000 }), page.click(`${S} [data-continue]`)]);
    await J0.shellUp(page);
    const st = await api(page, '/delegate/state');
    check(st.body.access === true && st.body.locks && st.body.locks.who, 'C: the host gave the new admin an agent of their own, with no click');
    check((await bearer(X, '/vault-status')).body.mode === 'unconfigured', 'C: the vault is left for the admin console, as the sheet said');
    await page.waitForTimeout(1500);
    check(await page.locator('bx-agent-dock[open]').count() === 0, 'C: the dock stays closed');
    await page.goto(`${X.url}/xbin/system`);
    await page.waitForSelector('[data-host]', { timeout: 20000 }).catch(() => {});
    check(/Set by your host/.test(await page.locator('[data-host]').first().innerText().catch(() => ''))
      && await page.locator('button', { hasText: /^Remove$/ }).count() === 0 && await page.locator('button', { hasText: 'Give access' }).count() === 0,
      'C: /xbin/system shows who has an agent as the host\'s — read-only, no Remove, no Give access');
    await page.screenshot({ path: path.join(SHOTS, 'c-system-page-desktop-dark.png') });
  } finally {
    await ctx.close().catch(() => {});
    await X.stop();
  }
}

async function stateD(browser, check) {
  const X = await J0.boot('firstrun-d', { host: { workspaceAgent: false }, vault: secret() });
  const { ctx, page } = await newPage(browser);
  try {
    await open(page, X);
    await sheetUp(page);
    const t = await sheetApi(page);
    check(t.plan.agent.kind === 'host-off' && /turned workspace agents off/.test(await text(page, '[data-agent]')), 'D: the host locked agents off: the sheet says so');
    check(await text(page, '[data-primary]') === 'Create my account' && await count(page, '[data-quiet]') === 0, 'D: …and offers no agent');
    await shots(page, 'd-host-off');
    // a vault set up and sealed (after a restart without the host's passphrase): answered by the pass —
    // one field, to unlock it, tried before anything is made: a wrong passphrase is said in place
    await page.route('**/api/xbin/vault-status', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: '{"initialized":true,"sealed":true,"mode":"sealed","insecure":false}' }));
    await page.route('**/api/xbin/vault-unseal', (r) => r.fulfill({ status: 403, contentType: 'application/json', body: '{"error":"bad passphrase"}' }));
    await page.reload();
    await J0.shellUp(page);
    await sheetUp(page);
    check((await sheetApi(page)).plan.vault === 'unlock' && await count(page, '#bxfr-repeat') === 0 && await count(page, '[data-generate]') === 0, 'D: a sealed vault: one field, to unlock it (nothing to generate)');
    await page.fill(`${S} #bxfr-id`, 'di');
    await page.fill(`${S} #bxfr-pw`, secret());
    await page.fill(`${S} #bxfr-vault`, 'not-the-passphrase');
    await page.press(`${S} #bxfr-vault`, 'Enter');
    await page.waitForSelector(`${S} [data-err="vault"]`, { timeout: 10000 });
    check(/isn't the vault's passphrase/.test(await text(page, '[data-err="vault"]')) && ((await bearer(X, '/users')).body.users || []).length === 0,
      'D: …a wrong passphrase is said under it, and nothing was made');
    await shots(page, 'd-unlock-wrong');
  } finally {
    await ctx.close().catch(() => {});
    await X.stop();
  }
}

// prevScaffold(ws): the last release's shell/ and root/ in place of this tree's — a workspace whose scaffold is older than its xbind
function prevScaffold(ws) {
  for (const d of ['shell', 'root']) {
    fs.rmSync(path.join(ws, d), { recursive: true, force: true });
    fs.mkdirSync(path.join(ws, d), { recursive: true });
    const r = spawnSync('sh', ['-c', 'git -C "$0" archive "$1" "workspace-template/$2" | tar -x --strip-components=2 -C "$3"', J0.REPO, PREV, d, path.join(ws, d)], { encoding: 'utf8' });
    if (r.status !== 0 || !fs.existsSync(path.join(ws, d, 'index.html'))) throw new Error(`the ${PREV} scaffold's ${d}/: ${r.stderr}`);
  }
}

async function stateE(browser, check) {
  const KEY = `sk-fake-${secret()}`;
  const X = await J0.boot('firstrun-e', { llm: false, fakeKey: KEY, prepare: prevScaffold });
  const ctxs = [];
  try {
    const { ctx, page } = await newPage(browser);
    ctxs.push(ctx);
    await open(page, X);
    check(!/seed-mode/.test(fs.readFileSync(path.join(X.ws, 'root', 'index.html'), 'utf8')) && /bx-first-run-skip/.test(fs.readFileSync(path.join(X.ws, 'shell', 'shell-first-run.js'), 'utf8')),
      `E: the workspace's shell and root page are ${PREV}'s`);
    await sheetUp(page);
    const t = await sheetApi(page);
    check(t.plan.vault === 'new' && t.plan.model === true && await text(page, '[data-primary]') === 'Create my account', `E: ${PREV}'s hook mounts this sheet: page 1 as today's`);
    // the vault's setup fails once: page 2 asks for it again, before the key needs it
    let failed = false;
    await page.route('**/api/xbin/vault-unseal', (r) => { if (failed) return r.continue(); failed = true; return r.fulfill({ status: 500, contentType: 'application/json', body: '{"error":"the disk is full"}' }); });
    await page.fill(`${S} #bxfr-id`, 'eve');
    await page.fill(`${S} #bxfr-pw`, secret());
    await page.click(`${S} [data-generate]`);
    const pass = await page.inputValue(`${S} #bxfr-vault`);
    await page.click(`${S} [data-primary]`);
    await page2Up(page);
    check(failed && /The vault couldn't be set up \(the disk is full\)\. Try again here/.test(await text(page, '[data-err="vault"]')) && await page.inputValue(`${S} #bxfr-vault`) === pass
      && await page.inputValue(`${S} #bxfr-repeat`) === pass, 'E: the vault failed on page 1: page 2 asks for it first, the passphrase as it was, the failure said');
    check(/isn't set up yet: choose its passphrase here/.test(await text(page, 'fieldset[data-vault="new"]')), 'E: …saying why: the key is kept in it');
    await shots(page, 'e-model-vault');
    // a second tab: the old shell doesn't bring page 2 back — the workspace is as ever, nothing blocked
    const tab = await ctx.newPage();
    await tab.goto(`${X.url}/`);
    await J0.shellUp(tab);
    await tab.waitForTimeout(2500);
    check(await tab.locator(S).count() === 0 && await tab.evaluate(() => document.querySelector('bx-shell').inert === false), `E: another tab, ${PREV}'s shell: no sheet — no gate; the workspace as ever`);
    await tab.waitForFunction(() => /No LLM is set up/.test(document.querySelector('bx-shell').shadowRoot.querySelector('.alerts')?.innerText || ''), null, { timeout: 25000 }).catch(() => {});
    check(/No LLM is set up/.test(await tab.evaluate(() => document.querySelector('bx-shell').shadowRoot.querySelector('.alerts')?.innerText || '')), 'E: …its nudge for the missing model is the admin alert, as before');
    await tab.close();
    await page.unroute('**/api/xbin/vault-unseal');
    await connect(page, { url: X.fake, key: KEY });
    await page2Up(page, 'pick');
    check((await bearer(X, '/vault-status')).body.mode === 'unsealed', 'E: Connect set the vault up first, then the key');
    await Promise.all([page.waitForNavigation({ timeout: 60000 }), page.click(`${S} [data-primary]`)]);
    await J0.shellUp(page);
    check((await api(page, '/llm')).body.defaults.model === 'local/fake-chat' && (await api(page, '/delegate/workspace')).body.enabled === true, 'E: the model and the agent, as with today\'s shell');
    await page.waitForTimeout(2000);
    check(await page.locator('bx-agent-dock[open]').count() === 0, `E: ${PREV}'s shell opens no dock either (the sheet leaves it nothing to open)`);
    const fs1 = await firstScreen(page);
    check(fs1.screens.length === 1 && fs1.screens[0].mode === 'canvas' && fs1.screens[0].tiles.join(' ') === 'tiles/manager apps/welcome tiles/apidocs tiles/admin',
      `E: ${PREV}'s root page: the first screen as ever — Canvas, its four tiles (${JSON.stringify(fs1.screens)})`);
    await page.screenshot({ path: path.join(SHOTS, 'e-old-shell-done-desktop-dark.png') });
  } finally {
    for (const c of ctxs) await c.close().catch(() => {});
    await X.stop();
  }
}

async function stateF(browser, check) {
  const KEY = `sk-fake-${secret()}`;
  const X = await J0.boot('firstrun-f', { llm: false, insecure: true, fakeKey: KEY });
  const { ctx, page } = await newPage(browser, 'dark', PHONE);
  try {
    await open(page, X);
    await sheetUp(page);
    const t = await sheetApi(page);
    check(t.plan.vault === '' && t.plan.plain === true && t.plan.model === true, 'F: no vault (plaintext): no vault field; no model: page 2 follows');
    await phoneChecks(page, check, 'F page 1');
    await page.locator(`${S} #bxfr-id`).tap();
    await page.fill(`${S} #bxfr-id`, 'fay');
    await page.fill(`${S} #bxfr-pw`, secret());
    await page.locator(`${S} [data-primary]`).tap();
    await page2Up(page);
    check(/without a vault: the key is kept unencrypted/.test(await text(page, '[data-key-hint]')), 'F: page 2 says where the key is kept without a vault');
    await page.locator(`${S} [data-provider="other"]`).tap();
    await phoneChecks(page, check, 'F page 2');
    await shots(page, 'f-phone-model', { phone: true });
    await page.fill(`${S} #bxfr-url`, X.fake);
    await page.fill(`${S} #bxfr-key`, KEY);
    await page.locator(`${S} [data-primary]`).tap();
    await page2Up(page, 'pick');
    await phoneChecks(page, check, 'F page 2, the model');
    await shots(page, 'f-phone-pick', { phone: true });
    await Promise.all([page.waitForNavigation({ timeout: 60000 }), page.locator(`${S} [data-primary]`).tap()]);
    await J0.shellUp(page);
    const cfg = (await bearer(X, '/llm/config')).body;
    check(cfg.vault === 'plaintext' && (cfg.upstreams || []).some((u) => u.name === 'local' && u.key && u.key.set) && cfg.defaults.model === 'local/fake-chat', `F: the key kept without a vault, the default set (${cfg.vault})`);
    await page.waitForTimeout(1000);
    await page.screenshot({ path: path.join(SHOTS, 'f-first-screen-phone-dark.png') });
    const fs1 = await firstScreen(page);
    check(fs1.screens[0].mode === 'tiled' && fs1.screens[0].tiles.join(' ') === 'apps/welcome', 'F: the phone\'s first screen: the welcome tile');
    // on to the app, from this phone: settings → add a device — its code is for this phone, so a tap opens the app with it
    await page.locator('bx-shell .top button.chip.settings').tap();
    await page.locator('bx-shell .wsmenu [data-add-device]').tap();
    const app = page.locator('bx-devices a[data-open-app]').first();
    await app.waitFor({ state: 'visible', timeout: 20000 }).catch(() => {});
    const href = (await app.getAttribute('href').catch(() => '')) || '';
    const box = await app.boundingBox().catch(() => null);
    check(/^xbin:\/\/enroll\?u=.+&c=/.test(href) && !!box && box.height >= 44 && /Open the xbin app on this phone/.test(await app.innerText().catch(() => '')),
      `F: on to the app — settings, add a device: on a phone, "Open the xbin app on this phone" carries the code (${href.replace(/c=[^&]+/, 'c=…')})`);
    check(!(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth + 1)), 'F: …and the page doesn\'t scroll sideways');
    await page.screenshot({ path: path.join(SHOTS, 'f-add-device-phone-dark.png') });
  } finally {
    await ctx.close().catch(() => {});
    await X.stop();
  }
}

// ---- a temporary demo workspace (XBIN_TEMP_DEMO, D304): nothing asked, the link signs in as the account xbind made ----

const accountsOf = async (X) => ((await bearer(X, '/users')).body.users || []).map((u) => `${u.id}:${u.role}`).join(' ');
const demoFile = (X) => path.join(X.ws, '.xbin', 'demo.json');
const isAdmin = (who) => who.body && who.body.kind === 'user' && who.body.id === 'admin' && who.body.role === 'admin';
const whoSaid = (who) => `${who.body && who.body.kind} ${who.body && who.body.id}`;

async function stateG(browser, check) {
  let X = await J0.boot('firstrun-g', { demo: true });
  const ctxs = [];
  try {
    // a browser that opened the login URL before the demo's account existed: the cookie the link set then (its answer alone, no page)
    const stale = await newPage(browser);
    ctxs.push(stale.ctx);
    const r0 = await stale.ctx.request.get(`${X.url}/login?token=${X.token}`, { maxRedirects: 0 });
    const c0 = (await stale.ctx.cookies(X.url)).filter((c) => c.value === X.token);
    check(r0.status() === 302 && c0.length === 1 && c0[0].httpOnly, `G: before the demo's account exists, the login URL sets the token itself as the browser's cookie (${r0.status()}; ${c0.map((c) => c.name).join(' ') || 'no such cookie'})`);
    const f0 = (await bearer(X, '/first-run')).body;
    check(f0.demo === true && f0.bootstrap === false, `G: GET /first-run says demo — to bx's bearer too, which is no browser: not the bootstrap state (${JSON.stringify(f0)})`);
    check((await bearer(X, '/vault-status')).body.mode === 'unsealed', 'G: the vault is open before anyone came: xbind made its passphrase');
    const kept0 = JSON.parse(fs.readFileSync(demoFile(X), 'utf8'));
    const mode = fs.statSync(demoFile(X)).mode & 0o777;
    check(typeof kept0.vaultPassphrase === 'string' && kept0.vaultPassphrase.length >= 32 && !kept0.account && mode === 0o600, `G: …and keeps it in .xbin/demo.json (0${mode.toString(8)}), no account recorded yet`);

    // ---- the login URL: nothing asked, the workspace as admin ----
    const { ctx, page } = await watchedPage(browser);
    ctxs.push(ctx);
    const t0 = Date.now();
    await link(page, X);
    await untilWatched(page, (x) => x.loads >= 2, 'G: the sheet\'s reload into the workspace');
    await J0.shellUp(page);
    const who = await api(page, '/whoami');
    check(isAdmin(who), `G: the login URL ends in the workspace, reloaded, signed in as the account "admin" (${whoSaid(who)}; ${Date.now() - t0} ms)`);
    await page.waitForTimeout(2000);
    const w = await watched(page);
    check(!!w && w.loads === 2 && w.sheet === 1 && w.states.join(' ') === 'demo' && await page.locator(S).count() === 0,
      `G: the sheet was mounted once, in its demo state alone, and is gone after the reload (${w && w.loads} loads, ${w && w.sheet} sheet(s), states: ${w && w.states.join(' ')})`);
    check(seenForm(w).length === 0 && w.ids.includes('bxfr-h'), `G: page 1's form never existed — no username, password or vault field, in any frame; the watch saw the sheet's heading (${seenForm(w).join(' ') || 'none'}; seen: ${w && w.ids.join(' ')})`);
    check(!!w && !w.pages.includes('model') && !w.ids.some((id) => /^bxfr-(url|key|model)$/.test(id)), `G: the host's model: page 2 never showed (pages: ${w && w.pages.join(' ')})`);
    check((await api(page, '/vault-status')).body.mode === 'unsealed', 'G: the vault, asked as admin: unsealed');
    const ws = await api(page, '/delegate/workspace');
    check(ws.body.enabled === true && ws.body.by === 'user:admin' && ws.body.who && ws.body.who.everyone === false && ws.body.who.entries === 1,
      `G: workspace agents on, by admin, for admin alone — never "everyone" (${JSON.stringify(ws.body.who)})`);
    check(await page.locator('bx-agent-dock[open]').count() === 0 && await owed(page) === null, 'G: the dock stays closed, no mark left in this browser');
    const kept1 = JSON.parse(fs.readFileSync(demoFile(X), 'utf8'));
    check(await accountsOf(X) === 'admin:admin' && kept1.account === 'admin' && typeof kept1.accountUid === 'string' && kept1.accountUid.length >= 16,
      `G: one account, the admin "admin", recorded as the demo's by id and uid (${await accountsOf(X)}; uid ${kept1.accountUid ? 'kept' : 'missing'})`);
    const fs1 = await firstScreen(page);
    check(fs1.screens.length === 1 && fs1.screens[0].mode === 'tiled' && fs1.screens[0].tiles.join(' ') === 'apps/welcome', `G: the first screen as after any first run: Tiled, the welcome tile (${JSON.stringify(fs1.screens)})`);
    await page.screenshot({ path: path.join(SHOTS, 'g-workspace-desktop-dark.png') });

    // ---- a second browser: the same link, the same person, no sheet ----
    const other = await watchedPage(browser);
    ctxs.push(other.ctx);
    await link(other.page, X);
    await J0.shellUp(other.page);
    // the shell's hook has decided once it has the sheet's words (a person's session asks nothing more)
    await other.page.waitForFunction(() => performance.getEntriesByType('resource').some((e) => e.name.includes('/vendor/first-run-words.js')), null, { timeout: 20000 }).catch(() => {});
    await other.page.waitForTimeout(1500);
    const oWho = await api(other.page, '/whoami');
    const ow = await watched(other.page);
    check(isAdmin(oWho), `G: a second browser opening the link lands signed in as admin (${whoSaid(oWho)})`);
    check(!!ow && ow.loads === 1 && ow.sheet === 0 && await other.page.locator(S).count() === 0, `G: …and the sheet is never mounted there (${ow && ow.sheet} sheet(s), ${ow && ow.loads} page load(s))`);

    // ---- the cookie the link set before the account existed: the sheet, in its demo state, then admin ----
    await stale.ctx.addInitScript(WATCH);
    try { await stale.page.goto(`${X.url}/`, { waitUntil: 'commit' }); } catch (e) { throw new Error(`G: open / with the earlier cookie: ${redact(e)}`); }
    const sw = await untilWatched(stale.page, (x) => x.loads >= 2, 'G: the earlier cookie\'s sheet and its reload');
    await J0.shellUp(stale.page);
    check(sw.sheet === 1 && sw.states.join(' ') === 'demo' && seenForm(sw).length === 0, `G: a browser whose cookie is the token from before the account: the sheet mounts in its demo state, never the form (states: ${sw.states.join(' ')}; fields: ${seenForm(sw).join(' ') || 'none'})`);
    const sWho = await api(stale.page, '/whoami');
    check(isAdmin(sWho) && (await stale.ctx.cookies(X.url)).every((c) => c.value !== X.token), `G: …and ends signed in as admin, the token no longer its cookie (${whoSaid(sWho)})`);
    check(await accountsOf(X) === 'admin:admin', `G: …and no second account (${await accountsOf(X)})`);

    // ---- a restart: same workspace, same environment ----
    for (const c of ctxs.splice(0)) await c.close().catch(() => {});
    await X.stop();
    X = await J0.boot('firstrun-g', { demo: true, keep: true });
    const re = await watchedPage(browser);
    ctxs.push(re.ctx);
    await link(re.page, X);
    await J0.shellUp(re.page);
    await re.page.waitForTimeout(1500);
    const rWho = await api(re.page, '/whoami');
    const rw = await watched(re.page);
    check(isAdmin(rWho) && !!rw && rw.sheet === 0, `G: after a restart the login URL signs in as admin, no sheet (${whoSaid(rWho)}; ${rw && rw.sheet} sheet(s))`);
    check((await api(re.page, '/vault-status')).body.mode === 'unsealed' && JSON.parse(fs.readFileSync(demoFile(X), 'utf8')).vaultPassphrase === kept0.vaultPassphrase,
      'G: …the vault unsealed by xbind, with the passphrase it kept');
    const kept2 = JSON.parse(fs.readFileSync(demoFile(X), 'utf8'));
    check(await accountsOf(X) === 'admin:admin' && kept2.account === 'admin' && kept2.accountUid === kept1.accountUid, `G: …one account still, the same one recorded (${await accountsOf(X)})`);

    // ---- the link's sessions end with the link: rotating the owner token ends them at once ----
    // from the browser the link signed in: refused, it would sign itself out
    const self = await api(re.page, '/auth-rotate-token', 'POST');
    check(self.status === 409 && /signed in through the sign-in link/.test((self.body && self.body.error) || ''), `G: rotating the owner token from a browser the link signed in: 409, saying why (${self.status})`);
    const off = await api(re.page, '/auth-settings', 'PATCH', { tokenLoginDisabled: true });
    check(off.status === 409 && (await bearer(X, '/auth-settings')).body.tokenLoginDisabled === false, `G: …and turning token sign-in off from there: 409, left on (${off.status})`);
    // the owner token as a bearer, from no browser (bx's way): rotated
    const old = X.token;
    const rot = await bearer(X, '/auth-rotate-token', 'POST');
    const tok = (rot.body && rot.body.token) || '';
    check(rot.status === 200 && tok.length >= 16 && tok !== old, `G: the owner token rotated, the token as a bearer (${rot.status})`);
    const dead = await re.page.evaluate(async () => (await fetch('/api/xbin/whoami')).status);
    check(dead === 401, `G: the browser the link signed in is signed out at once: its next /api/xbin/whoami answers ${dead}`);
    await re.page.waitForTimeout(3000); // the open page, its sign-in ended under it (no reload): what it shows
    await re.page.screenshot({ path: path.join(SHOTS, 'g-rotated-open-page-desktop-dark.png') });
    await re.page.reload();
    const landed = await re.page.evaluate(() => ({ path: location.pathname, shell: !!document.querySelector('bx-shell'), password: !!document.querySelector('input[type="password"]'), text: document.body.innerText }));
    check(landed.path === '/login' && !landed.shell && landed.password,
      `G: …a reload lands on the sign-in page, not a broken shell (${landed.path}; shell: ${landed.shell}; a password field: ${landed.password}; "${landed.text.replace(/\s+/g, ' ').trim().slice(0, 160)}")`);
    await re.page.screenshot({ path: path.join(SHOTS, 'g-rotated-reload-desktop-dark.png') });
    const oldLink = await fetch(`${X.url}/login?token=${old}`, { redirect: 'manual' });
    check(oldLink.status === 403, `G: the old link is refused (${oldLink.status})`);
    X.token = tok;
    await link(re.page, X);
    await J0.shellUp(re.page);
    const nWho = await api(re.page, '/whoami');
    check(isAdmin(nWho) && await accountsOf(X) === 'admin:admin', `G: the new link signs in as admin (${whoSaid(nWho)}; ${await accountsOf(X)})`);
  } finally {
    for (const c of ctxs) await c.close().catch(() => {});
    await X.stop();
  }
}

async function stateH(browser, check) {
  const X = await J0.boot('firstrun-h', { demo: true, llm: false });
  const { ctx, page } = await watchedPage(browser);
  try {
    await link(page, X);
    await page2Up(page);
    const who = await api(page, '/whoami');
    check(isAdmin(who), `H: a demo without a model: the login URL leads to page 2, the browser already signed in as admin (${whoSaid(who)})`);
    check(await text(page, 'h1') === 'Connect a language model' && (await sheetApi(page)).page === 'model' && await owed(page) === 'admin',
      'H: …the same page 2 ("Connect a language model"), which this browser owes admin');
    const w = await watched(page);
    check(!!w && w.loads === 1 && w.states.join(' ') === 'demo model' && seenForm(w).length === 0 && w.ids.includes('bxfr-key'),
      `H: page 1's form never showed: the demo state, then page 2 — whose key field the watch saw (states: ${w && w.states.join(' ')}; fields: ${w && w.ids.join(' ')})`);
    check(await count(page, 'fieldset[data-vault]') === 0 && (await api(page, '/vault-status')).body.mode === 'unsealed', 'H: page 2 asks no passphrase either: the demo\'s vault is open');
    await page.screenshot({ path: path.join(SHOTS, 'h-demo-model-desktop-dark.png') });
  } finally {
    await ctx.close().catch(() => {});
    await X.stop();
  }
}

async function stateI(browser, check) {
  const X = await J0.boot('firstrun-i', { demo: true });
  const { ctx, page } = await watchedPage(browser, 'light');
  const ph = await watchedPage(browser, 'light', PHONE); // a phone of its own beside it (390 wide, touch): the state as a phone draws it
  const ROUTE = '**/api/xbin/first-run/demo';
  // three more browsers, each with the cookie the link set before the account existed (the token):
  // each meets the sheet later, in one of the ways its one call can go
  const early = {};
  for (const k of ['tab', 'lost', 'conflict']) {
    early[k] = await watchedPage(browser);
    await early[k].ctx.request.get(`${X.url}/login?token=${X.token}`, { maxRedirects: 0 });
  }
  try {
    // the demo's one call, in each: held while the screenshots are taken, then answered 500
    let release = () => {};
    const calls = { desk: 0, phone: 0 };
    const held = new Promise((r) => { release = r; });
    const fail = (who) => async (r) => { calls[who]++; await held; return r.fulfill({ status: 500, contentType: 'application/json', body: '{"error":"the disk is full"}' }); };
    await page.route(ROUTE, fail('desk'));
    await ph.page.route(ROUTE, fail('phone'));
    await link(page, X);
    await link(ph.page, X);
    for (const p of [page, ph.page]) await p.waitForSelector(`${S} .plate[data-state="demo"]`, { timeout: 30000 });
    for (let i = 0; i < 100 && !(calls.desk && calls.phone); i++) await page.waitForTimeout(100);
    check(calls.desk === 1 && await text(page, 'h1') === 'Setting up your demo workspace' && await text(page, '[data-demo-status]') === "Making the demo's account…" && await count(page, 'button') === 0,
      `I: while its one call is out: "Setting up your demo workspace", its status line "Making the demo's account…", nothing to press (${calls.desk} call(s); "${await text(page, '[data-demo-status]')}")`);
    check(await page.evaluate(() => document.querySelector('bx-shell').inert === true), 'I: the shell behind it is inert');
    const wide = await shots(page, 'i-demo-busy');
    check(wide.length === 0, `I: the demo state never scrolls sideways — 1280, 390, 200 % (${wide.join(' ') || 'none'})`);
    check(calls.phone === 1 && await text(ph.page, '[data-demo-status]') === "Making the demo's account…", 'I (phone): the same, on a phone');
    const gap = await ph.page.evaluate((s) => Math.round(document.querySelector(`${s} [data-demo-status]`).getBoundingClientRect().top - document.querySelector(`${s} h1`).getBoundingClientRect().bottom), S);
    check(gap >= 0 && gap <= 160, `I (phone): the status line is under the words, not pinned to the bottom — ${gap} px below the heading`);
    // the sheet's layer is above the shell's: the closed phone drawer's shadow is not painted over it
    const layers = await ph.page.evaluate((s) => {
      const d = document.querySelector('bx-shell').shadowRoot.querySelector('bx-side.drawer');
      return { sheet: Number(getComputedStyle(document.querySelector(s)).zIndex), drawer: d ? Number(getComputedStyle(d).zIndex) : null };
    }, S);
    check(layers.drawer !== null && layers.sheet > layers.drawer, `I (phone): the sheet's layer is above the shell's drawer (${layers.sheet} over ${layers.drawer})`);
    await ph.page.screenshot({ path: path.join(SHOTS, 'i-demo-busy-realphone-light.png') });
    release();
    await ph.page.waitForSelector(`${S} [data-retry]`, { timeout: 30000 });
    const pb = await ph.page.locator(`${S} [data-retry]`).boundingBox();
    check(!!pb && pb.height >= 44 && pb.y >= 0 && pb.y + pb.height <= PHONE.viewport.height && await ph.page.evaluate(() => !!document.activeElement && document.activeElement.hasAttribute('data-retry')),
      `I (phone): Try again, focused, 44 px tall or more, on screen (${pb && Math.round(pb.y)}–${pb && Math.round(pb.y + pb.height)} of ${PHONE.viewport.height})`);
    await ph.page.screenshot({ path: path.join(SHOTS, 'i-demo-failed-realphone-light.png') });
    await ph.ctx.close();
    await page.waitForSelector(`${S} [data-retry]`, { timeout: 30000 });
    check(await text(page, '[data-err="form"]') === "The demo couldn't be set up (the disk is full).", `I: the failure is said in place (${await text(page, '[data-err="form"]')})`);
    check(await page.evaluate(() => !!document.activeElement && document.activeElement.hasAttribute('data-retry')) && await text(page, '[data-retry]') === 'Try again', 'I: …with Try again, which has focus');
    const w = await watched(page);
    check(seenForm(w).length === 0 && !!w && w.ids.includes('bxfr-h') && w.states.join(' ') === 'demo' && await count(page, 'input') === 0,
      `I: …and no form, then or before (states: ${w && w.states.join(' ')}; fields: ${seenForm(w).join(' ') || 'none'})`);
    check(((await bearer(X, '/users')).body.users || []).length === 0, 'I: nothing was made');
    const wide2 = await shots(page, 'i-demo-failed');
    check(wide2.length === 0, `I: the failure never scrolls sideways (${wide2.join(' ') || 'none'})`);
    await page.unroute(ROUTE);
    await Promise.all([page.waitForNavigation({ timeout: 60000 }), page.click(`${S} [data-retry]`)]);
    await J0.shellUp(page);
    const who = await api(page, '/whoami');
    const w2 = await watched(page);
    check(isAdmin(who) && await accountsOf(X) === 'admin:admin', `I: Try again completes it: the workspace, as admin, one account (${whoSaid(who)}; ${await accountsOf(X)})`);
    check(!!w2 && w2.loads === 2 && seenForm(w2).length === 0, `I: …never a form on the way (${w2 && w2.loads} loads; fields: ${seenForm(w2).join(' ') || 'none'})`);
    const settled = async (p, n, what) => { const x = await untilWatched(p, (y) => y.loads >= n, what, 30000).catch(() => null); if (x) await J0.shellUp(p); await p.waitForTimeout(1500); return watched(p); };
    const ended = async (p) => isAdmin(await api(p, '/whoami')) && await p.locator(S).count() === 0 && await accountsOf(X) === 'admin:admin';
    const said = (x) => `${x && x.loads} loads, ${x && x.sheet} sheet(s), Try again drawn ${x && x.retry}×, fields: ${seenForm(x).join(' ') || 'none'}`;

    // ---- another tab signed this browser in while the sheet was asking: the sheet's GET /first-run says so ----
    const A = early.tab;
    let frCalls = 0, releaseA = () => {};
    const heldA = new Promise((r) => { releaseA = r; });
    await A.page.route('**/api/xbin/first-run', async (r) => { // the shell's hook asks first, the sheet second
      if (++frCalls !== 2) return r.continue();
      await heldA;
      return r.fulfill({ status: 200, contentType: 'application/json', body: '{"bootstrap":false,"demo":true}' });
    });
    await A.page.goto(`${X.url}/`, { waitUntil: 'commit' });
    for (let i = 0; i < 200 && frCalls < 2; i++) await A.page.waitForTimeout(100);
    const tab2 = await A.ctx.newPage(); // the other tab: the link, in this browser
    await link(tab2, X);
    await J0.shellUp(tab2);
    check(frCalls === 2 && isAdmin(await api(tab2, '/whoami')), `I: another tab of a browser whose sheet is asking opens the link: signed in as admin (the sheet's question held: ${frCalls === 2})`);
    await tab2.close();
    releaseA();
    const wa = await settled(A.page, 2, 'I: the sheet\'s reload after another tab signed in');
    check(!!wa && wa.loads === 2 && wa.sheet === 1 && wa.retry === 0 && seenForm(wa).length === 0 && await ended(A.page),
      `I: …the sheet, told so, reloads into the workspace as admin — no page-1 field, no error, no sheet after (${said(wa)})`);

    // ---- the answer to the demo's call is lost after xbind signed the browser in ----
    const B = early.lost;
    let lost = 0;
    await B.page.route(ROUTE, async (r) => { if (++lost > 1) return r.continue(); await r.fetch(); return r.abort('failed'); });
    await B.page.goto(`${X.url}/`, { waitUntil: 'commit' });
    const wb = await settled(B.page, 2, 'I: the reload after a lost answer');
    check(lost === 1 && !!wb && wb.loads === 2 && wb.sheet === 1 && wb.retry === 0 && seenForm(wb).length === 0 && await ended(B.page),
      `I: the demo's call reached xbind and its answer was lost: the sheet finds the browser signed in and goes on — no error view, admin, one account (${lost} call(s); ${said(wb)})`);

    // ---- a 409 once (the workspace's accounts aren't the demo's): the workspace as it is, then the real call ----
    const C = early.conflict;
    let conflict = 0;
    await C.page.route(ROUTE, async (r) => (++conflict > 1 ? r.continue()
      : r.fulfill({ status: 409, contentType: 'application/json', body: '{"error":"this workspace\'s accounts were not made by the demo: sign in at /login"}' })));
    await C.page.goto(`${X.url}/`, { waitUntil: 'commit' });
    const wc = await settled(C.page, 3, 'I: the reloads after a 409');
    check(conflict === 2 && !!wc && wc.loads === 3 && wc.sheet === 2 && wc.retry === 0 && seenForm(wc).length === 0 && await ended(C.page),
      `I: a 409 reloads the page (no error left up, no form); the sheet there makes the call again and ends as admin (${conflict} call(s); ${said(wc)})`);
  } finally {
    for (const k of Object.keys(early)) await early[k].ctx.close().catch(() => {});
    await ph.ctx.close().catch(() => {});
    await ctx.close().catch(() => {});
    await X.stop();
  }
}

async function stateJ(browser, check) {
  // a vault set up before the workspace was a demo: one boot with the host's passphrase, nobody visiting; then a demo without it
  let X = await J0.boot('firstrun-j', { vault: secret() });
  const ctxs = [];
  try {
    check((await bearer(X, '/vault-status')).body.mode === 'unsealed' && await accountsOf(X) === '', 'J: a workspace whose vault the host set up, no account');
    await X.stop();
    X = await J0.boot('firstrun-j', { demo: true, keep: true });
    const kept = fs.existsSync(demoFile(X)) ? JSON.parse(fs.readFileSync(demoFile(X), 'utf8')) : {};
    check((await bearer(X, '/vault-status')).body.mode === 'sealed' && !kept.vaultPassphrase, 'J: booted again as a demo, without the passphrase: the vault stays sealed, xbind made no passphrase for it');
    const { ctx, page } = await watchedPage(browser, 'light');
    ctxs.push(ctx);
    await link(page, X);
    await page.waitForSelector(`${S} [data-state="left"]`, { timeout: 30000 });
    const who = await api(page, '/whoami');
    check(isAdmin(who), `J: the link: the demo's sheet signs the browser in as admin (${whoSaid(who)})`);
    check(/The vault is locked\. Open it in the admin console, under vault\./.test(await text(page, '[data-left]')) && await page.evaluate(() => !!document.activeElement && document.activeElement.hasAttribute('data-continue')),
      `J: …and says what is left: "The vault is locked. Open it in the admin console, under vault." — Continue focused (${(await text(page, '[data-left]')).replace(/\s+/g, ' ')})`);
    const w = await watched(page);
    check(!!w && w.states.join(' ') === 'demo left' && seenForm(w).length === 0 && !w.ids.includes('bxfr-vault'), `J: no form and no passphrase field on the way (states: ${w && w.states.join(' ')}; fields: ${seenForm(w).join(' ') || 'none'})`);
    await page.screenshot({ path: path.join(SHOTS, 'j-demo-vault-locked-desktop-light.png') });
    await Promise.all([page.waitForNavigation({ timeout: 60000 }), page.click(`${S} [data-continue]`)]);
    await J0.shellUp(page);
    await page.waitForTimeout(1500);
    const after = await api(page, '/whoami');
    check(isAdmin(after) && await page.locator(S).count() === 0 && await accountsOf(X) === 'admin:admin' && (await api(page, '/vault-status')).body.mode === 'sealed',
      `J: Continue: the workspace as admin, no sheet, one account; the vault left sealed for its admin (${whoSaid(after)})`);
  } finally {
    for (const c of ctxs) await c.close().catch(() => {});
    await X.stop();
  }
}

async function firstRun(browser) {
  const { check, skip, done } = checker('first-run');
  const why = J0.noJourney();
  if (why) { skip(`the first-run sheet: ${why}`); done(); return; }
  // HARNESS_PART=A…J: that state alone (all.js runs them apart: each boots
  // xbinds of its own and leaves nothing to the next)
  for (const [name, fn] of [['A', stateA], ['B', stateB], ['C', stateC], ['D', stateD], ['E', stateE], ['F', stateF], ['G', stateG], ['H', stateH], ['I', stateI], ['J', stateJ]]) {
    if (process.env.HARNESS_PART && process.env.HARNESS_PART !== name) continue;
    const t = Date.now();
    try { await fn(browser, check); } catch (e) { check(false, `${name}: ${redact(e).split('\n').slice(0, 3).join(' ')}`); }
    log(`firstRun: state ${name} in ${((Date.now() - t) / 1000).toFixed(1)} s`);
  }
  log(`firstRun: screenshots in ${SHOTS}`);
  done();
}

module.exports = { firstRun };
