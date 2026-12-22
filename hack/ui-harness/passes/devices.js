// hack/ui-harness/passes/devices.js — device login (docs/auth.md §Device
// login): the top bar's settings chip (a chip like docs / sign out, words
// alone) opens the settings window, whose Devices section (D341) lists the
// devices in a table and draws "Add a device"'s code in place; the panel
// (openDevices, the small settings menu's — the same element as a modal)
// starts on a code; its "address your phone uses" rebuilds the link
// and the QR code, is checked, remembered per browser and reset — and the
// enrollment still answers the server's origin, the one a device signs.
// The panel mints an enrollment
// code and draws it as a QR code; a scripted "app" (node crypto standing in
// for the Secure Enclave) enrolls with it and signs in; the panel notices
// the new device; the admin console's Users tab lists the user's devices
// and revokes one; removing the other from the panel ends its session.
// Each device row shows its push registration (GET /devices/push) with its
// own remove; registrations no enrolled device owns are listed apart.
// Signed-in Safari: the phone's device session mints a web ticket; a
// signed-out browser opening it sees "Continue as <name>" and is signed in
// only by that button (login CSRF — webticket.go).
// Step-up: a stale sign-in is asked for the password (or to sign in again)
// before a code is minted — the harness's logins are always fresh, so the
// server's answer is stubbed for those checks (the gate itself is
// TestEnrollCodeStepUp). Sign out everywhere asks the admin about devices.
// Push off (D396): the window's Devices and the panel say so in xbind's
// words (GET /push/status) with Turn on for the admin, and Turn on in the
// panel turns push on (PUT {}) against the fake relay (../fakerelay.js) —
// the note goes; push is off again at the end. DEVICES_SHOTS=<dir> also
// writes devices-window-push-off-<theme> and devices-panel-push-off-<theme>.
const crypto = require('crypto');
const fs = require('fs');
const path = require('path');
const { execFileSync } = require('child_process');
const { URL, OUT, THEME, login, closeCtx, settle, waitSel, openShell, gotoTab, shot, shotEl, checker, log, sh } = require('../lib');
const { fakeRelay, ourRelay } = require('../fakerelay');

const SHOTS = process.env.DEVICES_SHOTS || '';
const keep = (name) => { if (SHOTS) { fs.mkdirSync(SHOTS, { recursive: true }); fs.copyFileSync(path.join(OUT, `${name}.png`), path.join(SHOTS, `${name}.png`)); } };
const flat = (v) => String(v ?? '').replace(/\s+/g, ' ').trim();

// A stand-in for the app: a P-256 key, enrollment, challenge login.
function appKey() {
  const { privateKey, publicKey } = crypto.generateKeyPairSync('ec', { namedCurve: 'P-256' });
  return { privateKey, spki: publicKey.export({ type: 'spki', format: 'der' }).toString('base64url') };
}
async function post(path, body, bearer) {
  const r = await fetch(`${URL}${path}`, { method: 'POST', headers: { 'Content-Type': 'application/json',
    ...(bearer ? { Authorization: `Bearer ${bearer}` } : {}) }, body: JSON.stringify(body ?? {}) });
  return { status: r.status, body: await r.json().catch(() => ({})) };
}
async function enroll(code, name, key) {
  return post('/api/xbin/devices/enroll', { code, name, platform: 'ios', publicKey: key.spki });
}
async function deviceLogin(dev, key) {
  const ch = await post('/login/device/challenge', { deviceId: dev.deviceId });
  const msg = `xbin-device-login-v1\n${dev.origin}\n${dev.deviceId}\n${ch.body.nonce}`;
  const sig = crypto.sign('sha256', Buffer.from(msg), { key: key.privateKey, dsaEncoding: 'der' }).toString('base64url');
  return post('/login/device', { deviceId: dev.deviceId, nonce: ch.body.nonce, signature: sig });
}
// A push registration as the app makes one: the relay handle and the
// device's X25519 key (raw, base64url) — and, with liveActivities, the
// relay handle of its Live Activity push-to-start token.
async function registerPush(deviceId, kinds, { bearer, request, liveActivities } = {}) {
  const { publicKey } = crypto.generateKeyPairSync('x25519');
  const body = { deviceId, handle: crypto.randomBytes(18).toString('base64url'), publicKey: publicKey.export({ format: 'jwk' }).x, kinds };
  if (liveActivities) body.startHandle = crypto.randomBytes(18).toString('base64url');
  if (request) {
    const r = await request.post(`${URL}/api/xbin/devices/push`, { data: body });
    return { status: r.status(), body: await r.json().catch(() => ({})) };
  }
  return post('/api/xbin/devices/push', body, bearer);
}
async function whoamiStatus(bearer) {
  return (await fetch(`${URL}/api/xbin/whoami`, { headers: { Authorization: `Bearer ${bearer}` } })).status;
}

const SETTINGS = 'bx-shell .top button.chip.settings';
const linkOf = (page) => page.locator('bx-devices [data-enroll] input[data-link]').inputValue();
function qrText(name) {
  try { return execFileSync('zbarimg', ['-q', '--raw', `${OUT}/${name}.png`], { encoding: 'utf8' }).trim(); } catch (e) {
    log('devices: zbarimg unavailable or failed — QR decode not checked:', e.message.split('\n')[0]);
    return null;
  }
}

const WIN = 'bx-shell bx-settings';
const panel = (page, add = false) => page.evaluate((a) => import('/c/shell/bx-devices.js').then((m) => m.openDevices({ add: a })), add);

// The settings chip, the window's Devices and its "Add a device", and the
// phone address in the panel: custom → link + QR, refused when not an
// http(s) origin, remembered, the enrollment's origin unchanged, reset.
async function addDeviceFlow(page, ctx, check) {
  const chip = await page.locator(SETTINGS).evaluate((b) => {
    const docs = b.parentNode.querySelector('a.chip');
    const st = (e) => { const c = getComputedStyle(e); return [c.fontSize, c.padding, c.borderRadius, c.borderTopWidth, Math.round(e.getBoundingClientRect().height)].join(' '); };
    return { text: b.textContent.trim(), dots: b.parentNode.querySelectorAll('.chip .c').length, me: st(b), docs: st(docs) };
  });
  // the top bar's chips are words alone: no status-coloured dots (D184, A17)
  check(chip.text === 'Settings' && chip.dots === 0, `the settings chip reads "Settings", and no chip carries a coloured dot (${JSON.stringify(chip)})`);
  check(chip.me === chip.docs, `the settings chip is styled like the docs chip (${chip.me} vs ${chip.docs})`);
  await page.locator(SETTINGS).click();
  await page.locator(`${WIN} nav button.item[data-id="devices"]`).click();
  await waitSel(page, `${WIN} bx-devices[inline] [data-add-device]`);
  await page.locator(`${WIN} [data-add-device]`).click();
  await waitSel(page, `${WIN} bx-devices [data-enroll] svg`);
  const inl = await page.locator(`${WIN} bx-devices [data-enroll] input[data-link]`).inputValue();
  check(new globalThis.URL(inl).searchParams.get('u') === URL && await page.locator(`${WIN} bx-devices [data-addr]`).inputValue() === URL,
    `settings, Devices, "Add a device": the code in the section, at the server's address (${inl})`);
  await settle(page);
  await shotEl(page, `${WIN} .win`, 'devices-window-add');
  await sh(page, (t) => t.closeSettings());
  await panel(page, true);
  await waitSel(page, 'bx-devices [data-enroll] svg');
  const def = await linkOf(page);
  const code = new globalThis.URL(def).searchParams.get('c');
  check(new globalThis.URL(def).searchParams.get('u') === URL && await page.locator('bx-devices [data-addr]').inputValue() === URL,
    `openDevices({add: true}) opens the panel on a code, at the server's address (${def})`);
  // a custom address: normalized, into the link and the QR code, remembered
  const custom = 'https://phone.example.test:8443';
  await page.locator('bx-devices [data-addr]').fill(' HTTPS://Phone.Example.test:8443/ ');
  await page.locator('bx-devices [data-addr]').press('Enter');
  const want = `xbin://enroll?u=${encodeURIComponent(custom)}&c=${code}`;
  await page.waitForFunction((w) => document.querySelector('bx-devices')?.shadowRoot?.querySelector('input[data-link]')?.value === w, want, { timeout: 5000 }).catch(() => {});
  check(await linkOf(page) === want, `a custom address rebuilds the link (${await linkOf(page)})`);
  await settle(page);
  await shotEl(page, 'bx-devices .box', 'devices-custom-address');
  await shotEl(page, 'bx-devices .qr', 'devices-qr-custom');
  const q = qrText('devices-qr-custom');
  if (q !== null) check(q === want, `the QR code carries the custom address (${q})`);
  check(await page.evaluate(() => localStorage.getItem('xbin-phone-address')) === custom, 'the custom address is remembered for this browser');
  // not an http(s) origin: refused, the link stays
  await page.locator('bx-devices [data-addr]').fill('ftp://phone.example.test/x');
  await page.locator('bx-devices [data-addr]').press('Enter');
  await waitSel(page, 'bx-devices .hint.bad');
  check(await linkOf(page) === want, 'a non-http(s) address is refused and the link stays');
  await page.locator('bx-devices .foot button', { hasText: 'close' }).click();
  // reopened: the remembered address; the enrollment still answers the
  // server's origin (what the device signs), not the address in the link
  await panel(page, true);
  await waitSel(page, 'bx-devices [data-enroll] svg');
  const again = new globalThis.URL(await linkOf(page));
  check(again.searchParams.get('u') === custom && await page.locator('bx-devices [data-addr]').inputValue() === custom,
    `reopened, the panel uses the remembered address (${again})`);
  const dev = await enroll(again.searchParams.get('c'), 'custom-address phone', appKey());
  check(dev.status === 200 && dev.body.origin === URL, `an enrollment through a custom address answers the server's origin (${JSON.stringify(dev.body)})`);
  if (dev.body.deviceId) await ctx.request.delete(`${URL}/api/xbin/devices/${dev.body.deviceId}`);
  await page.locator('bx-devices [data-addr]').fill('');
  await page.locator('bx-devices [data-addr]').press('Enter');
  await page.waitForFunction(() => !document.querySelector('bx-devices')?.shadowRoot?.querySelector('input[data-link]')?.value.includes('phone.example'), null, { timeout: 5000 }).catch(() => {});
  const back = new globalThis.URL(await linkOf(page)).searchParams.get('u');
  check(back === URL && await page.evaluate(() => localStorage.getItem('xbin-phone-address')) === null, `emptied, it is the server's address again, forgotten (${back})`);
  await page.locator('bx-devices .foot button', { hasText: 'close' }).click();
}

async function devices(browser) {
  const { check, done } = checker('devices');
  const relay = await fakeRelay();
  try {
    await devicesFlow(browser, check);
  } finally { await relay.close(); }
  done();
}

async function devicesFlow(browser, check) {
  const { ctx, page } = await login(browser, 'admin', 'admin');
  const mine = await ourRelay(ctx.request, URL); // push off, and Turn on reaches the fake relay
  check(mine.ok, `Turn on would reach the fake relay, never a real one (${mine.cfg?.relay || mine.cfg?.defaultRelay})`);
  page.on('dialog', (d) => d.accept()); // the admin console's revoke confirm
  // Start clean: a rerun on a kept workspace may find devices from before.
  const before = (await (await ctx.request.get(`${URL}/api/xbin/devices`)).json()).devices ?? [];
  for (const d of before) await ctx.request.delete(`${URL}/api/xbin/devices/${d.id}`);
  // the admin holds two devices at once below: their own limit, over the
  // workspace's default of one (D204), put back at the end
  const lim = await ctx.request.patch(`${URL}/api/xbin/users/admin`, { data: { maxDevices: 3 } });
  check(lim.status() === 200, `the admin's own device limit for this pass (${lim.status()})`);

  // ---- the shell: settings → Devices → Add a device; the panel ----
  await openShell(page);
  await addDeviceFlow(page, ctx, check);
  await sh(page, (t) => t.openSettings('account'));
  await shotEl(page, `${WIN} .win`, 'devices-menu');
  check(await page.locator(`${WIN} [data-setting="password"] form input[name=rmdev]`).count() === 1, 'the password form offers removing app devices');
  await sh(page, (t) => t.closeSettings());
  await panel(page);
  await waitSel(page, 'bx-devices .box');
  await waitSel(page, 'bx-devices .empty');
  check((await page.locator('bx-devices .empty').textContent()).includes('No devices'), 'the panel opens on an empty list');

  // ---- step-up: "sign in again" (an account without password sign-in) ----
  const ENROLL = '**/api/xbin/devices/enroll-code';
  await page.route(ENROLL, (route) => route.fulfill({ status: 403, contentType: 'application/json',
    body: JSON.stringify({ error: 'adding a device needs a recent sign-in — sign in again, then add it within 10 minutes', stepUp: 'signin' }) }));
  await page.locator('bx-devices button', { hasText: 'add a device' }).click();
  await waitSel(page, 'bx-devices [data-stepup="signin"]');
  check(await page.locator('bx-devices [data-stepup="signin"] button', { hasText: 'sign in again' }).count() === 1
    && await page.locator('bx-devices .foot button', { hasText: 'add a device' }).count() === 0, 'a stale SSO sign-in is asked to sign in again');
  await settle(page);
  await shotEl(page, 'bx-devices .box', 'devices-stepup-signin');
  await page.locator('bx-devices [data-stepup="signin"] button', { hasText: 'not now' }).click();
  await page.unroute(ENROLL);

  // ---- step-up: the password, then the code ----
  let served = 0, sentPassword = null;
  await page.route(ENROLL, (route) => {
    if (served++ === 0) {
      return route.fulfill({ status: 403, contentType: 'application/json',
        body: JSON.stringify({ error: 'confirm your password to add a device', stepUp: 'password' }) });
    }
    try { sentPassword = JSON.parse(route.request().postData() || '{}').password ?? null; } catch { /* no body */ }
    return route.continue();
  });
  await page.locator('bx-devices button', { hasText: 'add a device' }).click();
  await waitSel(page, 'bx-devices [data-stepup="password"] input[name=pw]');
  await settle(page);
  await shotEl(page, 'bx-devices .box', 'devices-stepup');
  await page.locator('bx-devices [data-stepup="password"] input[name=pw]').fill('admin');
  await page.locator('bx-devices [data-stepup="password"] button', { hasText: 'continue' }).click();
  await waitSel(page, 'bx-devices [data-enroll] svg');
  await page.unroute(ENROLL);
  check(sentPassword === 'admin' && !(await page.locator('bx-devices [data-stepup]').count()),
    `the step-up retry carries the password and gives way to the code (${sentPassword})`);
  const link = await linkOf(page);
  const u = new globalThis.URL(link);
  const code = u.searchParams.get('c'), origin = u.searchParams.get('u');
  check(u.protocol === 'xbin:' && u.host === 'enroll' && origin === URL && /^[A-Z2-7]{26}$/.test(code),
    `the raw link is xbin://enroll?u=<origin>&c=<code> (${link})`);
  await settle(page);
  await shotEl(page, 'bx-devices .box', 'devices-enroll');
  // The drawn QR code decodes to that same link (zbarimg, when installed).
  await shotEl(page, 'bx-devices .qr', 'devices-qr');
  const got = qrText('devices-qr');
  if (got !== null) check(got === link, `the QR code decodes to the link (${got})`);

  // ---- the "app" enrolls with the code; the panel notices ----
  const keyA = appKey();
  const devA = await enroll(code, "Admin's iPhone", keyA);
  check(devA.status === 200 && devA.body.origin === URL && devA.body.user === 'admin', `enroll → ${devA.status} ${JSON.stringify(devA.body)}`);
  const again = await enroll(code, 'replay', appKey());
  check(again.status === 401, `the code works once (${again.status})`);
  await waitSel(page, 'bx-devices .ok', { timeout: 10000 });
  check((await page.locator('bx-devices .ok').textContent()).includes("Admin's iPhone"), 'the panel reports the new device');
  const loginA = await deviceLogin(devA.body, keyA);
  check(loginA.status === 200 && loginA.body.user?.id === 'admin' && loginA.body.tokenType === 'Bearer', `device login → ${loginA.status}`);
  const tokA = loginA.body.token;
  check(await whoamiStatus(tokA) === 200, 'the device session works as a bearer');

  // ---- signed-in Safari: the phone opens the workspace in a browser ----
  // A fresh (signed-out) phone-sized context stands in for
  // SFSafariViewController: opening the link shows "Continue as <name>"
  // and signs nothing in; the button does.
  const wt = await post('/api/xbin/web-ticket', { next: '/c/root/' }, tokA);
  check(wt.status === 200 && /\/login\?ticket=.+&next=%2Fc%2Froot%2F$/.test(wt.body.url ?? ''), `the phone mints a web ticket (${wt.status} ${wt.body.url})`);
  const safari = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 2 });
  const sp = await safari.newPage();
  await sp.goto(wt.body.url);
  await waitSel(sp, 'form[action="/login/web-ticket"] button');
  const heading = (await sp.locator('h1').textContent()).trim();
  check(/^Continue as /.test(heading), `the link opens a "Continue as" page (${heading})`);
  const noSession = (await safari.request.get(`${URL}/api/xbin/whoami`)).status();
  check(noSession === 401, `opening the link signed nothing in (${noSession})`);
  await shot(sp, 'devices-web-ticket', { fullPage: false });
  await sp.locator('form[action="/login/web-ticket"] button').click();
  await sp.waitForURL(/\/c\/root\/$/, { timeout: 15000 });
  const me = await (await safari.request.get(`${URL}/api/xbin/whoami`)).json().catch(() => ({}));
  check(me.kind === 'user' && me.id === 'admin', `Continue signs the browser in as the phone's user, landing on next (${me.kind}:${me.id})`);
  const replay = await (await safari.newPage()).goto(wt.body.url);
  check(replay.status() === 403, `the link works once (${replay.status()})`);
  await safari.close();

  // a second device, enrolled straight through the API (for the admin tab)
  const minted = await (await ctx.request.post(`${URL}/api/xbin/devices/enroll-code`)).json();
  const keyB = appKey();
  const devB = await enroll(minted.code, 'Admin iPad', keyB);
  const tokB = (await deviceLogin(devB.body, keyB)).body.token;

  // Push: the phone registers (as the app does after its device login);
  // the browser registers one too — a sign-in without a device key.
  const regA = await registerPush(devA.body.deviceId, ['agent', 'tile'], { bearer: tokA, liveActivities: true });
  check(regA.status === 200 && regA.body.device?.deviceId === devA.body.deviceId, `the phone registers push (${regA.status} ${JSON.stringify(regA.body)})`);
  for (const r of (await (await ctx.request.get(`${URL}/api/xbin/devices/push`)).json()).devices ?? []) {
    if (r.deviceId === 'harness-browser') await ctx.request.delete(`${URL}/api/xbin/devices/push/${r.deviceId}`);
  }
  const regW = await registerPush('harness-browser', [], { request: ctx.request });
  check(regW.status === 200, `a browser session registers push (${regW.status} ${JSON.stringify(regW.body)})`);

  // the window's Devices: a table, a row a device — platform, added, last
  // sign-in and its notifications in columns of their own
  await page.locator('bx-devices button', { hasText: 'close' }).last().click();
  await sh(page, (t) => t.openSettings('devices'));
  await page.waitForFunction(() => {
    const d = document.querySelector('bx-shell')?.shadowRoot?.querySelector('bx-settings')?.shadowRoot?.querySelector('bx-devices');
    return d?.shadowRoot?.querySelectorAll('tr[data-device]').length === 2;
  }, null, { timeout: 10000 }).catch(() => {});
  const cells = await page.locator(`${WIN} bx-devices tr[data-device]`).evaluateAll((rs) => rs.map((r) => [...r.cells].map((c) => c.innerText.replace(/\s+/g, ' ').trim())));
  const heads = await page.locator(`${WIN} bx-devices table.devs th`).allInnerTexts();
  check(cells.length === 2 && cells.every((c) => c[1] === 'iOS' && c[3].startsWith('just now')) && JSON.stringify(heads.slice(0, 5)) === JSON.stringify(['Device', 'Platform', 'Added', 'Last sign-in', 'Notifications']),
    `the window's Devices: a table with aligned columns (${JSON.stringify(heads)} ${JSON.stringify(cells)})`);
  check(cells.some((c) => /agent, tile/.test(c[4]) && /none sent yet/.test(c[4]) && /Live Activities: xbind may start one/.test(c[4])) && cells.some((c) => /^None/.test(c[4])),
    `…the phone's notifications in their column, the iPad's none (${JSON.stringify(cells.map((c) => c[4]))})`);
  check(!cells.flat().some((c) => c.includes('·')), 'no "·" anywhere in the table');
  // push off (D396): the note in xbind's words, a warning, Turn on for the admin
  const st = await (await ctx.request.get(`${URL}/api/xbin/push/status`)).json().catch(() => null);
  await page.waitForFunction(() => !!document.querySelector('bx-shell')?.shadowRoot?.querySelector('bx-settings')?.shadowRoot?.querySelector('bx-devices')?.shadowRoot?.querySelector('[data-push-off]'),
    null, { timeout: 10000 }).catch(() => {});
  check(st?.enabled === false && st?.admin === true && flat(await page.locator(`${WIN} bx-devices [data-push-off] > span`).textContent().catch(() => '')) === flat(st?.words)
    && await page.locator(`${WIN} bx-devices [data-push-off] bx-icon[name="warning"]`).count() === 1 && await page.locator(`${WIN} bx-devices [data-push-off] [data-push-on]`).count() === 1,
  `the window's Devices: push off in xbind's words, a warning, Turn on (${st?.words})`);
  check(await page.locator(`${WIN} bx-devices`).evaluate((el) => { const r = el.shadowRoot, n = r.querySelector('[data-push-off]'), t = r.querySelector('table.devs');
    return !!n && !!t && r.querySelector('.bar')?.nextElementSibling === n && !!(n.compareDocumentPosition(t) & Node.DOCUMENT_POSITION_FOLLOWING); }),
  '…first: right under Add a device, above the table');
  await settle(page);
  await shotEl(page, `${WIN} .win`, `devices-window-push-off-${THEME}`);
  keep(`devices-window-push-off-${THEME}`);
  const tops = await page.locator(`${WIN} bx-devices tr[data-device]`).evaluateAll((rs) => rs.map((r) => [...r.cells].map((c) => Math.round(c.getBoundingClientRect().top))));
  check(tops.length === 2 && tops.every((t) => t.every((y) => y === t[0])), `every cell of a row starts at the row's top: the columns line up (${JSON.stringify(tops)})`);
  await settle(page);
  await shotEl(page, `${WIN} .win`, 'devices-window-list');
  await sh(page, (t) => t.closeSettings());

  // Reopen the panel: both devices, last sign-in stamped.
  await panel(page);
  await waitSel(page, 'bx-devices li[data-device]');
  await page.waitForFunction(() => document.querySelector('bx-devices')?.shadowRoot?.querySelectorAll('li[data-device]').length === 2, null, { timeout: 10000 });
  const subs = await page.locator('bx-devices li[data-device] .sub').allTextContents();
  check(subs.length === 2 && subs.every((s) => /last sign-in just now/.test(s)), `both devices listed with a fresh sign-in (${JSON.stringify(subs)})`);
  // …each with its push registration, or none
  await waitSel(page, `bx-devices li[data-device="${devA.body.deviceId}"] [data-push]`);
  const pushA = await page.locator(`bx-devices li[data-device="${devA.body.deviceId}"] .push`).textContent();
  const pushB = await page.locator(`bx-devices li[data-device="${devB.body.deviceId}"] .push`).textContent();
  check(/Notifications: agent, tile/.test(pushA) && /none sent yet/.test(pushA), `the phone's row shows its push registration (${pushA.trim()})`);
  check(/Live Activities: xbind may start one/.test(pushA), `the phone's row shows its Live Activities (${pushA.trim()})`);
  check(/No push notifications/.test(pushB), `the iPad's row shows none (${pushB.trim()})`);
  check(await page.locator('bx-devices li[data-push-other="harness-browser"] [data-push]').count() === 1,
    'the browser\'s registration is listed apart');
  // push off (D396): the note in xbind's words, a warning, Turn on — then on in one click, and the note goes
  check(await page.locator('bx-devices [data-push-off]').count() === 1 && flat(await page.locator('bx-devices [data-push-off] > span').textContent()) === flat(st?.words)
    && await page.locator('bx-devices [data-push-off] [data-push-on]').count() === 1, `the panel says push is off in xbind's words, with Turn on (${st?.words})`);
  check(await page.locator('bx-devices').evaluate((el) => el.shadowRoot.querySelector('.lede')?.nextElementSibling === el.shadowRoot.querySelector('[data-push-off]')),
    '…first: right under the lede, above the devices');
  await settle(page);
  await shotEl(page, 'bx-devices .box', 'devices-list');
  await shotEl(page, 'bx-devices .box', `devices-panel-push-off-${THEME}`);
  keep(`devices-panel-push-off-${THEME}`);
  const puts = [];
  const onReq = (r) => { if (r.url().endsWith('/api/xbin/push/config') && r.method() !== 'GET') puts.push(`${r.method()} ${r.postData() || ''}`); };
  page.on('request', onReq);
  await page.locator('bx-devices [data-push-on]').click();
  await page.locator('bx-devices [data-push-off]').waitFor({ state: 'detached', timeout: 20000 }).catch(() => {});
  page.off('request', onReq);
  const stOn = await (await ctx.request.get(`${URL}/api/xbin/push/status`)).json().catch(() => null);
  check(stOn?.enabled === true && JSON.stringify(puts) === JSON.stringify(['PUT {}']) && await page.locator('bx-devices [data-push-off]').count() === 0 && await page.locator('bx-devices .err').count() === 0,
    `Turn on in the panel: one PUT {}, push on, the note gone (${JSON.stringify(puts)} ${stOn?.words})`);
  // remove the phone's registration from its row — the device stays
  await page.locator(`bx-devices li[data-device="${devA.body.deviceId}"] [data-push] button`, { hasText: 'remove' }).click();
  await page.waitForFunction((id) => /No push notifications/.test(document.querySelector('bx-devices')?.shadowRoot
    ?.querySelector(`li[data-device="${id}"] .push`)?.textContent ?? ''), devA.body.deviceId, { timeout: 10000 });
  const left = (await (await ctx.request.get(`${URL}/api/xbin/devices/push`)).json()).devices ?? [];
  check(!left.some((r) => r.deviceId === devA.body.deviceId) && left.some((r) => r.deviceId === 'harness-browser'),
    `removing the phone's push registration leaves the rest (${JSON.stringify(left.map((r) => r.deviceId))})`);
  check(await whoamiStatus(tokA) === 200, 'removing a push registration keeps the device signed in');
  await page.locator('bx-devices li[data-push-other="harness-browser"] [data-push] button', { hasText: 'remove' }).click();
  await page.locator('bx-devices li[data-push-other]').waitFor({ state: 'detached', timeout: 10000 });
  await settle(page);
  await shotEl(page, 'bx-devices .box', 'devices-push-removed');

  // ---- the admin console: Users → admin → devices (2)… → revoke the iPad ----
  const admin = await login(browser, 'admin', 'admin');
  const dialogs = [];
  admin.page.on('dialog', (d) => { dialogs.push(d.message()); d.accept(); });
  await gotoTab(admin.page, 'users', 'add user');
  const row = admin.page.locator('tr', { has: admin.page.locator('td.user .mono', { hasText: /^admin$/ }) }).first();
  await row.locator('button', { hasText: 'devices (2)' }).click();
  await waitSel(admin.page, '[data-devices="admin"] [data-device]');
  await settle(admin.page);
  await shot(admin.page, 'devices-admin-users');
  await admin.page.locator(`[data-devices="admin"] [data-device="${devB.body.deviceId}"] button`, { hasText: 'revoke' }).click();
  await admin.page.waitForSelector(`[data-devices="admin"] [data-device="${devB.body.deviceId}"]`, { state: 'detached', timeout: 10000 });
  check(await whoamiStatus(tokB) === 401, 'revoking in the admin console ends that device\'s session');
  check(await whoamiStatus(tokA) === 200, 'the other device is untouched');
  // sessions tab marks app sessions
  const sess = (await (await admin.ctx.request.get(`${URL}/api/xbin/sessions`)).json()).sessions ?? [];
  check(sess.some((s) => s.user === 'admin' && s.via === 'device' && s.device === devA.body.deviceId), 'sessions list the device session (via device)');

  // ---- sign out everywhere asks about devices (a throwaway user) ----
  const TU = 'devtest';
  await admin.ctx.request.delete(`${URL}/api/xbin/users/${TU}`);
  await admin.ctx.request.post(`${URL}/api/xbin/users`, { data: { id: TU, password: 'devtest-pass-1' } });
  const tu = await login(browser, TU, 'devtest-pass-1');
  const tuCode = await (await tu.ctx.request.post(`${URL}/api/xbin/devices/enroll-code`)).json();
  const keyC = appKey();
  const devC = await enroll(tuCode.code, 'Test phone', keyC);
  const tokC = (await deviceLogin(devC.body, keyC)).body.token;
  await closeCtx(tu.ctx, tu.page);
  await gotoTab(admin.page, 'users', 'add user');
  const trow = admin.page.locator('tr', { has: admin.page.locator('td.user .mono', { hasText: new RegExp(`^${TU}$`) }) }).first();
  await trow.locator('summary', { hasText: 'more' }).click();
  dialogs.length = 0;
  await trow.locator('button', { hasText: 'sign out everywhere' }).click();
  await admin.page.waitForSelector(`text=signed out ${TU}`, { timeout: 10000 });
  const gone = await trow.locator('button', { hasText: 'devices (' }).waitFor({ state: 'detached', timeout: 10000 }).then(() => true, () => false);
  check(gone, 'the users table refreshes: no devices left on the row');
  await settle(admin.page);
  await shot(admin.page, 'devices-admin-signout');
  check(dialogs.length === 2 && /1 xbin app device enrolled/.test(dialogs[1]), `sign out everywhere asks about the device (${JSON.stringify(dialogs)})`);
  check(await whoamiStatus(tokC) === 401, 'the device session ended');
  const chC = await post('/login/device/challenge', { deviceId: devC.body.deviceId });
  check(chC.status === 404, `accepting removed the device (${chC.status})`);
  await admin.ctx.request.delete(`${URL}/api/xbin/users/${TU}`);
  await closeCtx(admin.ctx, admin.page);

  // ---- remove the phone from the shell panel ----
  await page.locator('bx-devices button', { hasText: 'close' }).last().click();
  await panel(page);
  await waitSel(page, `bx-devices li[data-device="${devA.body.deviceId}"]`);
  await page.locator(`bx-devices li[data-device="${devA.body.deviceId}"] button`, { hasText: 'remove…' }).click();
  await settle(page);
  await shotEl(page, 'bx-devices .box', 'devices-remove-confirm');
  await page.locator(`bx-devices li[data-device="${devA.body.deviceId}"] button.rm`, { hasText: /^Remove$/ }).click();
  await waitSel(page, 'bx-devices .empty');
  check(await whoamiStatus(tokA) === 401, 'removing from the panel signs the device out');
  const ch = await post('/login/device/challenge', { deviceId: devA.body.deviceId });
  check(ch.status === 404, `a removed device can't ask for a challenge (${ch.status})`);
  await closeCtx(ctx, page);

  // ---- phone width: the panel with a live code fits a 390px screen ----
  const phone = await login(browser, 'admin', 'admin', { viewport: { width: 390, height: 844 } });
  await openShell(phone.page);
  await phone.page.evaluate(() => import('/c/shell/bx-devices.js').then((m) => m.openDevices()));
  await waitSel(phone.page, 'bx-devices .box');
  await phone.page.locator('bx-devices button', { hasText: 'add a device' }).click();
  await waitSel(phone.page, 'bx-devices [data-enroll] svg');
  const box = await phone.page.locator('bx-devices .box').boundingBox();
  check(box && box.x >= 0 && box.x + box.width <= 390, `the panel fits the phone width (${JSON.stringify(box)})`);
  const top = await phone.page.locator('bx-shell .top').evaluate((t) => ({ over: t.scrollWidth - t.clientWidth,
    right: Math.round(t.querySelector('button.chip.settings').getBoundingClientRect().right) }));
  check(top.over <= 0 && top.right <= 390, `the top bar with the settings chip fits the phone width (${JSON.stringify(top)})`);
  await shot(phone.page, 'devices-phone', { fullPage: false });
  await phone.ctx.request.patch(`${URL}/api/xbin/users/admin`, { data: { maxDevices: null } });
  await phone.ctx.request.delete(`${URL}/api/xbin/push/config`); // push off again, as the pass found it
  await closeCtx(phone.ctx, phone.page);
}

module.exports = { devices };
