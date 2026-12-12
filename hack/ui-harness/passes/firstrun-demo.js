// hack/ui-harness/passes/firstrun-demo.js — the first-run pass's states for
// a temporary demo workspace (XBIN_TEMP_DEMO, D304; firstrun.js runs them as
// its parts G–J, on xbinds of their own booted the journeys' way):
//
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
//      is signed out at once, a reload lands on /login (whose note says
//      the demo's sign-in link gets them back in), the old link is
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
// Page 1's form never existing is observed, not sampled: WATCH (below) is
// on every document of the browsers these states open, from before its
// scripts run.
'use strict';
const path = require('path');
const { fs } = require('../lib');
const J0 = require('./journey');
const { SHOTS, S, secret, redact, PHONE, newPage, api, bearer, page2Up, sheetApi, text, count, owed, shots, firstScreen } = require('./firstrun-lib');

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
    const note = (await re.page.locator('.alert').allInnerTexts().catch(() => [])).join(' ').replace(/\s+/g, ' ').trim();
    check(/temporary demo workspace/.test(note) && /sign-in link/.test(note), `G: …which says how to get back in: a demo's note, its sign-in link ("${note.slice(0, 160)}")`);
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

module.exports = { stateG, stateH, stateI, stateJ };
