// hack/ui-harness/passes/pushdiag.js — D393 against the real routes of
// D391 and a fake relay: where a notification went, on xbind's own pages.
// The relay is this pass's (../fakerelay.js, on $PORT+8, the port run.sh
// gives the harness xbind as XBIN_PUSH_RELAY): it registers the workspace,
// knows its key, lists background pushes, accepts a push to a handle that
// starts `okok` and refuses one to a handle that starts `apap` as Apple
// does (400 apns_refused, reason BadDeviceToken: D392's reason), so
// nothing here ever reaches a real relay or APNs. It drives:
//   0. (D396) the admins' banner with push off and phones registered
//      (GET /alerts push-off; the shell's banner with Turn on: shot
//      pushdiag-banner-<theme>): a refusal (served) in a toast, then Turn
//      on in one click — the person's own session, a toast, the banner
//      gone — and push off again; Settings › Notifications with push off: no mark on the
//      navigation while the admin has no phone; with two, the needs-you
//      mark, and the row first — xbind's words as a warning, Turn on, Phones
//      and log (shots pushdiag-settings-off-admin-<theme>, …-nav-badge-…,
//      the top bar's gear: …-gear-…); Turn on there in one click (PUT {}),
//      the row on and the mark gone; Send a test notification there: each
//      phone's answer under the row (…-on-tested-…); push off again;
//   1. an admin's /xbin/devices#push with push off: xbind's sentence
//      verbatim, the relay Turn on uses (the fake), Turn on;
//   2. Turn on in one click (PUT {}): the relay asked for the key, on;
//   3. the admin's phones — an enrolled device (named from its sign-in
//      device) and a browser's registration — and Send a test
//      notification: each phone's answer in the 202's words, the iPhone
//      accepted, the iPad refused with Apple's reason; each phone's last
//      result, the log, the last errors (GET /push/config);
//   4. a tile's notification pushed to the iPhone, put away on the web (the
//      phone keeps its own, D438), then said done by its tile and taken
//      back (the relay's background push): its trail cleared, said in the
//      devices page's log on its row — and nothing in the inbox (the
//      normal course); one that both phones refuse (the relay refusing
//      every handle for it): the inbox row's "not delivered", xbind's
//      words its title;
//   5. Turn off, asked once (Keep on sends nothing); a tile's notification
//      then is not sent, and the inbox row says nothing of it (D393: push
//      off is said once) — Settings › Notifications' one line says it;
//   6. dev1, who isn't an admin: no button, no relay, no errors, the
//      config never asked for; Send a test notification refused in
//      xbind's words; Settings › Notifications: xbind's words as a warning,
//      no Turn on, no mark (…-off-person-…); Settings › Devices: the note
//      in xbind's words, no Turn on, with no phone registered; no banner
//      for dev1, though the admin's phones wait.
// Screenshots pushdiag-<state>-<theme>-<width>.png at 1440 and 390 (run it
// in both themes); PUSHDIAG_SHOTS=<dir> also writes them there. It puts the
// workspace back: push off, its registrations and device removed.
const crypto = require('crypto');
const path = require('path');
const { URL, OUT, fs, sleep, log, THEME, login, closeCtx, settle, sh, openShell, usePersonalScreen, openTile, tileFrame, shot, shotEl, checker } = require('../lib');
const { fakeRelay, RELAY: OUR_RELAY } = require('../fakerelay');
const SHOTS = process.env.PUSHDIAG_SHOTS || '';
const TILE = 'apps/pinned';
const SEC = 'bx-devices-page bx-push-diag';
const IPAD = 'harness-ipad';

// ---- a phone, as the app makes one (devices.js's stand-in) ----
async function post(p, body, bearer) {
  const r = await fetch(`${URL}${p}`, { method: 'POST', headers: { 'Content-Type': 'application/json', ...(bearer ? { Authorization: `Bearer ${bearer}` } : {}) }, body: JSON.stringify(body ?? {}) });
  return { status: r.status, body: await r.json().catch(() => ({})) };
}
async function enrolledPhone(request, name) {
  const { privateKey, publicKey } = crypto.generateKeyPairSync('ec', { namedCurve: 'P-256' });
  const code = (await (await request.post(`${URL}/api/xbin/devices/enroll-code`)).json()).code;
  const dev = await post('/api/xbin/devices/enroll', { code, name, platform: 'ios', publicKey: publicKey.export({ type: 'spki', format: 'der' }).toString('base64url') });
  if (dev.status !== 200 || !dev.body.deviceId) throw new Error(`enroll: ${dev.status} ${JSON.stringify(dev.body)}`);
  const ch = await post('/login/device/challenge', { deviceId: dev.body.deviceId });
  const msg = `xbin-device-login-v1\n${dev.body.origin}\n${dev.body.deviceId}\n${ch.body.nonce}`;
  const signature = crypto.sign('sha256', Buffer.from(msg), { key: privateKey, dsaEncoding: 'der' }).toString('base64url');
  const tok = await post('/login/device', { deviceId: dev.body.deviceId, nonce: ch.body.nonce, signature });
  if (!tok.body.token) throw new Error(`device login: ${tok.status} ${JSON.stringify(tok.body)}`);
  return { deviceId: dev.body.deviceId, token: tok.body.token };
}
function pushBody(deviceId, prefix, kinds) {
  const { publicKey } = crypto.generateKeyPairSync('x25519');
  return { deviceId, handle: prefix + crypto.randomBytes(15).toString('base64url'), publicKey: publicKey.export({ format: 'jwk' }).x, kinds };
}

// ---- reading ----
const json = async (request, p) => { const r = await request.get(`${URL}/api/xbin${p}`); return r.ok() ? r.json() : null; };
const flat = (s) => String(s || '').replace(/\s+/g, ' ').trim();
const txt = async (page, sel) => flat(await page.locator(sel).first().textContent().catch(() => ''));
// the section through the page's testApi() (push-diag.js): a snapshot, and a wait on its state and work. No
// string is evaluated in the page: xbind's pages forbid it (script-src 'self'), and a predicate that did threw
// there once Playwright polled it
const snap = (page) => page.evaluate(() => {
  const t = document.querySelector('bx-devices-page')?.testApi?.().push?.();
  return t ? { state: t.state, busy: t.busy, confirming: t.confirming, error: t.error, phones: t.phones() } : null;
});
const waitPush = (page, { state = '' } = {}, timeout = 15000) => page.waitForFunction((want) => {
  const t = document.querySelector('bx-devices-page')?.testApi?.().push?.();
  return !!t && t.state !== 'loading' && !t.busy && (!want || t.state === want);
}, state, { timeout, polling: 50 }).then(() => settle(page));
async function until(fn, label, timeout = 15000) {
  const end = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out: ${label}`);
    await sleep(100);
  }
}
const soft = (p) => p.then((v) => v, (e) => { log('pushDiag:', e.message); return null; });

// ---- the settings window (D396) ----
const W = 'bx-shell bx-settings';
const KEY_GONE = "the relay no longer knows this workspace's key; PUT {rotate:true} registers the workspace again (every app then renews its handle on its own)"; // xbind's 409 to PUT {}
const P = `${W} bx-inbox-prefs`;
// keep(name): a shot already in OUT copied to PUSHDIAG_SHOTS
const keep = (name) => { if (SHOTS) { fs.mkdirSync(SHOTS, { recursive: true }); fs.copyFileSync(path.join(OUT, `${name}.png`), path.join(SHOTS, `${name}.png`)); } };
// prefsOpen(page): the shell's settings window on Notifications, its row's GET /push/status answered and drawn, and
// every badge of the navigation answered
async function prefsOpen(page) {
  await sh(page, (t) => t.openSettings('notifications'));
  await until(() => sh(page, (t) => !!t.settingsWindow()?.element('notifications')?.testApi), 'the Notifications section');
  await sh(page, (t) => t.settingsWindow().element('notifications').testApi().whenPush());
  await sh(page, (t) => t.settingsWindow().whenBadges());
  await settle(page);
}
const prefs = (page) => sh(page, (t) => { const a = t.settingsWindow().element('notifications').testApi(); return { push: a.push, busy: a.pushBusy, test: a.test(), message: a.message }; });
// shellRead(page) → whether the shell, opened, had its banners' GET /alerts answered (then drawn: a banner
// absent is absent, not yet to come)
async function shellRead(page) {
  const read = page.waitForResponse((r) => new globalThis.URL(r.url()).pathname === '/api/xbin/alerts', { timeout: 20000 }).catch(() => null);
  await openShell(page);
  const resp = await read;
  if (resp) await resp.finished();
  await settle(page);
  return !!resp;
}
const navOf = (page) => sh(page, (t) => t.settingsWindow().whenBadges().then(() => t.settingsWindow().sections().find((x) => x.id === 'notifications')));
// the row as drawn: its state, xbind's words, the warning, its controls
const pushRow = (page) => page.locator(`${P} [data-setting="push"]`).evaluate((r) => ({
  state: r.dataset.push, words: r.querySelector('[data-push-words]').textContent.replace(/\s+/g, ' ').trim(),
  warn: !!r.querySelector('[data-push-words].warn bx-icon[name="warning"]'), controls: [...r.querySelectorAll('.bxs-ctl button, .bxs-ctl a')].map((b) => b.textContent.trim()),
  link: r.querySelector('[data-push-link]')?.getAttribute('href'),
})).catch(() => null);
const rowOf = async (request, id) => ((await json(request, '/notifications?view=all&limit=500'))?.items || []).find((r) => r.id === id) || null;

// the review set: 1440 and 390, this run's theme
async function shots(page, name) {
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: width < 600 ? 844 : 1000 });
    await settle(page);
    const n = `pushdiag-${name}-${THEME}-${width}`;
    await shot(page, n);
    if (SHOTS) { fs.mkdirSync(SHOTS, { recursive: true }); fs.copyFileSync(path.join(OUT, `${n}.png`), path.join(SHOTS, `${n}.png`)); }
  }
  await page.setViewportSize({ width: 1440, height: 1000 });
  await settle(page);
}

// notify(page, body): the tile's own page notifies its person (a frontend's POST /notify), as the inbox pass does
async function notify(page, body) {
  const f = await tileFrame(page, TILE);
  await f.waitForFunction(() => !!(window.xbin && window.xbin.fetch), null, { timeout: 20000, polling: 100 });
  return f.evaluate(async (b) => {
    const r = await window.xbin.fetch('/api/xbin/notify', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(b) });
    return { status: r.status, body: await r.json().catch(() => null) };
  }, { user: 'admin', ...body });
}
async function inboxTrail(page, id, history = false) {
  await page.goto(`${URL}/xbin/inbox`);
  await page.waitForFunction(() => document.querySelector('bx-inbox')?.testApi().state === 'ready', null, { timeout: 15000 });
  if (history) await page.evaluate(() => document.querySelector('bx-inbox').testApi().showHistory());
  return until(() => page.evaluate((i) => document.querySelector('bx-inbox').testApi().drawn().find((d) => d.id === i)?.trail || null, id), `the inbox draws ${id}`);
}

async function pushDiag(browser) {
  const { check: record, done } = checker('pushDiag');
  const check = (cond, msg) => { record(!!cond, msg); return !!cond; };
  const relay = await fakeRelay();
  const A = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 1000 } });
  const S = { R: A.ctx.request, phone: null, dev1: null };
  try {
    await flow(browser, A, relay, S, check);
  } finally {
    // the workspace as it was: push off, the registrations and the device gone
    const R = S.R;
    await R.delete(`${URL}/api/xbin/push/config`).catch(() => {});
    await R.delete(`${URL}/api/xbin/devices/push/${IPAD}`).catch(() => {});
    if (S.phone) await R.delete(`${URL}/api/xbin/devices/${S.phone.deviceId}`).catch(() => {});
    await R.post(`${URL}/api/xbin/notifications/dismiss`, { data: { source: TILE } }).catch(() => {});
    if (S.dev1) await closeCtx(S.dev1.ctx, S.dev1.page);
    await closeCtx(A.ctx, A.page);
    await relay.close();
  }
  done();
}

async function flow(browser, A, relay, S, check) {
  const R = S.R;
  const first = await R.get(`${URL}/api/xbin/push/status`);
  if (!check(first.status() === 200, `GET /api/xbin/push/status answers (${first.status()}): D391's routes`)) return;
  // ---- the relay is this pass's, and push starts off ----
  await R.delete(`${URL}/api/xbin/push/config`);
  const cfg0 = await json(R, '/push/config');
  if (!(cfg0?.relay || cfg0?.defaultRelay || '').includes(OUR_RELAY)) {
    // an instance from before run.sh named the fake (or a kept workspace with another relay stored): store ours, then off
    const put = await R.put(`${URL}/api/xbin/push/config`, { data: { relay: `http://${OUR_RELAY}` } });
    check(put.ok(), `the fake relay stored for Turn on (${put.status()} ${await put.text()})`);
    await R.delete(`${URL}/api/xbin/push/config`);
  }
  const cfgOff = await json(R, '/push/config');
  if (!check((cfgOff?.relay || cfgOff?.defaultRelay || '').includes(OUR_RELAY), `Turn on would reach the fake relay, never a real one (${cfgOff?.relay || cfgOff?.defaultRelay})`)) return;

  // ---- 0. no mark while the admin has no phone waiting (D396) ----
  const sp0 = await A.ctx.newPage();
  await openShell(sp0);
  if (!((await json(R, '/push/status'))?.devices || []).length) {
    await prefsOpen(sp0);
    const nav = await navOf(sp0);
    check(nav && nav.needs === false, `push off, an admin, no phone registered: Notifications carries no mark (${JSON.stringify(nav)})`);
    check((await pushRow(sp0))?.controls?.includes('Turn on'), 'the row offers Turn on all the same');
    await sh(sp0, (t) => t.closeSettings());
  } else log('pushDiag: the admin has registrations from before: the no-phone mark is not checked');

  // ---- the admin's phones: an enrolled iPhone the relay delivers to, a browser registration Apple refuses ----
  for (const d of (await json(R, '/devices'))?.devices || []) await R.delete(`${URL}/api/xbin/devices/${d.id}`);
  const phone = S.phone = await enrolledPhone(R, 'Harness iPhone');
  const regA = await post('/api/xbin/devices/push', pushBody(phone.deviceId, 'okok', ['tile', 'agent', 'inbox']), phone.token);
  const regB = await R.post(`${URL}/api/xbin/devices/push`, { data: pushBody(IPAD, 'apap', []) });
  check(regA.status === 200 && regB.ok(), `two phones registered (${regA.status} ${regB.status()})`);

  // ---- 0. the admins' banner: push off while phones are registered (D396) ----
  const offAlert = ((await json(R, '/alerts'))?.alerts || []).find((a) => a.kind === 'push-off');
  check(offAlert && offAlert.level === 'warn' && !offAlert.dismiss && offAlert.message.includes('/xbin/devices') && !/\d/.test(offAlert.message),
    `GET /alerts: one push-off warning for the admin, no number in its words, no workspace dismiss (${JSON.stringify(offAlert)})`);
  await openShell(sp0);
  const banner = sp0.locator('bx-shell .alerts .alert[data-kind="push-off"]');
  await soft(banner.waitFor({ timeout: 15000 }));
  check(await banner.count() === 1 && flat(await banner.locator('.msg').textContent().catch(() => '')) === flat(offAlert?.message)
    && flat(await banner.locator('button.achoice.primary[data-push-on]').textContent().catch(() => '')) === 'Turn on' && await banner.locator('a').count() === 0
    && await banner.locator('.dismiss').count() === 1, 'the admin\'s shell: the banner in xbind\'s words, Turn on beside them (no link), Dismiss');
  await shotEl(sp0, 'bx-shell .alerts', `pushdiag-banner-${THEME}`);
  keep(`pushdiag-banner-${THEME}`);
  const toast = (level, message) => until(async () => ((await sh(sp0, (t) => t.toasts)) || []).find((x) => x.level === level && (!message || x.message === message)), `a toast (${level})`);
  // a refusal (served: the relay forgot the key): xbind's words in a toast, the banner stays
  await sp0.route('**/api/xbin/push/config', (r) => (r.request().method() === 'PUT'
    ? r.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ error: KEY_GONE }) }) : r.continue()));
  await banner.locator('[data-push-on]').click();
  const refused = await soft(toast('error', KEY_GONE));
  check(!!refused && await shellRead(sp0) && await banner.count() === 1, `the banner's Turn on refused: xbind's words in a toast, the banner stays (${refused?.message})`);
  await sp0.unroute('**/api/xbin/push/config');
  // Turn on: one click, the person's own session (no frame token), a toast, the banner gone
  const sentOn = [];
  const onReq = (r) => { if (r.url().endsWith('/api/xbin/push/config') && r.method() === 'PUT') sentOn.push({ body: r.postData() || '', frame: !!r.headers()['x-xbin-frame-token'] }); };
  sp0.on('request', onReq);
  await banner.locator('[data-push-on]').click();
  const okToast = await soft(toast('ok', 'Phone notifications are on for this workspace.'));
  await soft(banner.waitFor({ state: 'detached', timeout: 15000 }));
  sp0.off('request', onReq);
  check(!!okToast && JSON.stringify(sentOn) === JSON.stringify([{ body: '{}', frame: false }]) && (await json(R, '/push/status'))?.enabled === true,
    `the banner's Turn on: one PUT {} with the person's own session, push on, the toast says so (${JSON.stringify(sentOn)})`);
  check(await banner.count() === 0 && !((await json(R, '/alerts'))?.alerts || []).some((a) => a.kind === 'push-off'), '…and the banner gone with its cause');
  await R.delete(`${URL}/api/xbin/push/config`); // off again: the settings window turns it on next

  // ---- 0. Settings › Notifications: off, the warning, Turn on; the navigation's mark; on from there; a test ----
  await settingsFlow(sp0, R, relay, phone, check);
  // on: the banner goes
  check(!((await json(R, '/alerts'))?.alerts || []).some((a) => a.kind === 'push-off'), 'push on: GET /alerts has no push-off');
  check(await shellRead(sp0) && await sp0.locator('bx-shell .alerts .alert[data-kind="push-off"]').count() === 0, '…and the admin\'s shell, its alerts read, no banner');
  await R.delete(`${URL}/api/xbin/push/config`); // off again: the devices page turns it on below
  await sp0.close();

  // ---- 1. push off: the sentence, the relay, Turn on ----
  const page = A.page;
  await page.goto(`${URL}/xbin/devices`);
  await waitPush(page, { state: 'off' });
  const st0 = await json(R, '/push/status');
  check(st0 && st0.enabled === false && st0.why === 'off' && st0.admin === true, `push is off, said why, and the admin may turn it on (${JSON.stringify(st0 && { enabled: st0.enabled, why: st0.why, admin: st0.admin })})`);
  check(await txt(page, `${SEC} [data-push-status]`) === flat(st0?.words), `the sentence is xbind's, verbatim (${st0?.words})`);
  check((await txt(page, `${SEC} [data-relay]`)).includes(OUR_RELAY), `the relay Turn on uses is shown (${await txt(page, `${SEC} [data-relay]`)})`);
  check(await page.locator(`${SEC} [data-push-on]`).count() === 1 && await page.locator(`${SEC} [data-push-off]`).count() === 0, 'Turn on is offered, Turn off is not');
  await shots(page, 'off');

  // ---- 2. Turn on: one click, PUT {} ----
  const puts = [];
  page.on('request', (r) => { if (r.url().endsWith('/api/xbin/push/config') && r.method() !== 'GET') puts.push(`${r.method()} ${r.postData() || ''}`); });
  await page.locator(`${SEC} [data-push-on]`).click();
  await soft(waitPush(page, { state: 'on' }, 20000));
  const on = await snap(page);
  check(on?.state === 'on', `Turn on turned push on (${on?.state} ${on?.error})`);
  check(puts.length === 1 && puts[0] === 'PUT {}', `in one click, PUT {} (${puts})`);
  check(relay.calls.includes('GET /v1/workspace'), `xbind checked its key with the relay (${relay.calls})`);
  if (!cfgOff.relay) check(relay.calls.includes('POST /v1/workspaces'), `a first Turn on registered the workspace with the relay (${relay.calls})`);
  const stOn = await json(R, '/push/status');
  check(stOn?.enabled === true && await txt(page, `${SEC} [data-push-status]`) === flat(stOn?.words), `on, in xbind's words (${stOn?.words})`);

  // ---- 3. the phones; Send a test notification: each phone's answer ----
  const phones = (await snap(page))?.phones || [];
  check(phones.find((p) => p.deviceId === phone.deviceId)?.name === 'Harness iPhone' && phones.some((p) => p.deviceId === IPAD), `the phones, the enrolled one by its name (${JSON.stringify(phones.map((p) => [p.deviceId, p.name]))})`);
  const [resp] = await Promise.all([page.waitForResponse((r) => r.url().endsWith('/api/xbin/push/test'), { timeout: 30000 }), page.locator(`${SEC} [data-push-test]`).click()]);
  const ans = await resp.json().catch(() => ({}));
  await soft(waitPush(page, {}, 20000));
  const got = (id) => (ans.results || []).find((r) => r.deviceId === id);
  check(resp.status() === 202 && (ans.results || []).length === 2, `the test waited for both phones' answers (${resp.status()} ${JSON.stringify(ans)})`);
  check(got(phone.deviceId)?.result === 'ok', `the iPhone accepted it (${JSON.stringify(got(phone.deviceId))})`);
  check(got(IPAD)?.result === 'apple' && /BadDeviceToken/.test(got(IPAD)?.words || ''), `the iPad refused, Apple's reason in xbind's words (${JSON.stringify(got(IPAD))})`);
  const shown = await page.locator(`${SEC} [data-test-results] li`).evaluateAll((lis) => lis.map((li) => [li.dataset.testDevice, li.querySelector('[data-words]')?.textContent.trim()]));
  check(JSON.stringify(shown) === JSON.stringify((ans.results || []).map((r) => [r.deviceId, r.words])), `each phone's answer, verbatim (${JSON.stringify(shown)})`);
  check(await txt(page, `${SEC} [data-test-words]`) === flat(ans.words), `the test's sentence (${ans.words})`);
  check(relay.pushes.filter((p) => p.type === 'alert').length >= 2, `the relay was handed both (${JSON.stringify(relay.pushes)})`);
  // each phone's last result and the log, as xbind has them now
  const st1 = await json(R, '/push/status');
  const ipad = (st1?.devices || []).find((d) => d.deviceId === IPAD);
  check(ipad?.lastResult === 'apple' && await txt(page, `${SEC} tr[data-phone="${IPAD}"] [data-last]`) === flat(ipad?.lastWords), `the iPad's last result in xbind's words (${ipad?.lastWords})`);
  check(await page.locator(`${SEC} tr[data-phone="${IPAD}"].failed`).count() === 1 && await page.locator(`${SEC} tr[data-phone="${phone.deviceId}"].failed`).count() === 0, 'the failed phone is marked, the other not');
  const logWords = await page.locator(`${SEC} [data-push-log] tbody tr [data-words]`).allTextContents();
  check((st1?.log || []).length > 0 && logWords.length === st1.log.length && flat(logWords[0]) === flat(st1.log[0].push?.words), `the log: ${st1?.log?.length} entries, the newest first (${flat(logWords[0])})`);
  const cfg1 = await json(R, '/push/config');
  check((cfg1?.errors || []).some((e) => e.deviceId === IPAD && e.code === 'apple') && await page.locator(`${SEC} [data-push-errors] tbody tr`).count() === cfg1.errors.length,
    `the last errors name the iPad (${JSON.stringify(cfg1?.errors)})`);
  check(typeof cfg1?.stats?.since === 'number', `the counts say since when (${cfg1?.stats?.since})`);
  await shots(page, 'admin');

  // ---- 4. a tile's notification: pushed, put away on the web, taken back from the phone once it is done ----
  const sp = await A.ctx.newPage();
  await openShell(sp);
  await usePersonalScreen(sp);
  await openTile(sp, TILE);
  const n1 = await notify(sp, { title: 'Lead assigned to you', body: 'Acme Corp, 40 seats', link: '#lead/7', collapseId: 'lead-7' });
  check(n1.status === 202 && n1.body?.id, `the tile's notify made a row (${JSON.stringify(n1)})`);
  const pushed = await soft(until(async () => { const r = await rowOf(R, n1.body?.id); return r?.push?.state === 'pushed' ? r : null; }, 'pushed'));
  check(!!pushed && pushed.push.delivered >= 1, `its trail says pushed (${JSON.stringify(pushed?.push)})`);
  await R.post(`${URL}/api/xbin/notifications/dismiss`, { data: { ids: [n1.body?.id] } });
  const kept = await rowOf(R, n1.body?.id);
  check(kept?.state === 'dismissed' && !kept.push?.cleared, `put away on the web, the phone keeps its own (${kept?.state}, ${JSON.stringify(kept?.push)})`);
  await (await tileFrame(sp, TILE)).evaluate(() => window.xbin.fetch('/api/xbin/notify/resolve', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ref: 'lead-7' }) }));
  const cleared = await soft(until(async () => { const r = await rowOf(R, n1.body?.id); return r?.push?.cleared ? r : null; }, 'cleared', 20000));
  check(!!cleared && cleared.push.cleared.via === 'source', `done, its tile says: it was taken back (${JSON.stringify(cleared?.push)})`);
  check(relay.pushes.some((p) => p.type === 'background'), `through the relay's background push (${JSON.stringify(relay.pushes.map((p) => p.type))})`);
  const tr1 = await inboxTrail(sp, n1.body?.id, true).catch(() => null);
  check(Array.isArray(tr1) && tr1.length === 0, `the inbox row says nothing of it: taken back is the normal course (${JSON.stringify(tr1)})`);
  await page.goto(`${URL}/xbin/devices`);
  await waitPush(page, { state: 'on' });
  const clearedSaid = await txt(page, `${SEC} [data-push-log] tr[data-row="${n1.body?.id}"] [data-cleared]`);
  check(!!cleared && clearedSaid === flat(cleared.push.cleared.words), `the devices page's log says it on its row, xbind's words (${clearedSaid})`);
  // one both phones refuse: the inbox row's "not delivered", xbind's words its title
  relay.state.refuseAll = true;
  await openShell(sp);
  await usePersonalScreen(sp);
  await openTile(sp, TILE);
  const n3 = await notify(sp, { title: 'Sync stalled', body: 'the CRM answered 503', link: '#sync' });
  const failed = await soft(until(async () => { const r = await rowOf(R, n3.body?.id); return r?.push?.state === 'failed' ? r : null; }, 'failed', 20000));
  relay.state.refuseAll = false;
  check(failed?.push?.why === 'apple' && /BadDeviceToken/.test(failed?.push?.words || ''), `refused by both: failed, apple, Apple's reason (${JSON.stringify(failed?.push)})`);
  const tr3 = await inboxTrail(sp, n3.body?.id).catch(() => []);
  check(tr3.length === 1 && tr3[0].kind === 'failed' && tr3[0].text === 'not delivered' && tr3[0].title === failed?.push?.words, `the inbox row: "not delivered", xbind's words its title (${JSON.stringify(tr3)})`);
  for (const width of [1440, 390]) {
    await sp.setViewportSize({ width, height: width < 600 ? 844 : 900 });
    await settle(sp);
    const n = `pushdiag-inbox-${THEME}-${width}`;
    await shot(sp, n);
    if (SHOTS) fs.copyFileSync(path.join(OUT, `${n}.png`), path.join(SHOTS, `${n}.png`));
  }
  await sp.setViewportSize({ width: 1440, height: 1000 });

  // ---- 5. Turn off, asked once; then a notification is not sent ----
  await page.goto(`${URL}/xbin/devices`);
  await waitPush(page, { state: 'on' });
  await page.locator(`${SEC} [data-push-off]`).click();
  check((await snap(page))?.confirming === true, 'Turn off asks once');
  await page.locator(`${SEC} [data-push-off-no]`).click();
  check(!puts.some((p) => p.startsWith('DELETE')), 'Keep on sends nothing');
  await page.locator(`${SEC} [data-push-off]`).click();
  await page.locator(`${SEC} [data-push-off-yes]`).click();
  await soft(waitPush(page, { state: 'off' }));
  check(puts.filter((p) => p.startsWith('DELETE')).length === 1 && (await json(R, '/push/status'))?.enabled === false, `Turn off is one DELETE, and push is off (${puts})`);
  await openShell(sp);
  await usePersonalScreen(sp);
  await openTile(sp, TILE);
  const n2 = await notify(sp, { title: 'Crawl finished', body: '40 hosts', link: '#crawl' });
  const none = await soft(until(async () => { const r = await rowOf(R, n2.body?.id); return r?.push?.state === 'none' ? r : null; }, 'not sent'));
  check(none?.push?.why === 'off', `with push off its trail is none, off (${JSON.stringify(none?.push)})`);
  const tr2 = await inboxTrail(sp, n2.body?.id).catch(() => null);
  check(Array.isArray(tr2) && tr2.length === 0, `the inbox row says nothing of push off: the preferences say it once (${JSON.stringify(tr2)})`);
  // Settings › Notifications: the one line while push is off
  await openShell(sp);
  await sh(sp, (t) => t.openSettings('notifications'));
  const W = 'bx-shell bx-settings';
  const line = await soft(until(async () => (await sp.locator(`${W} bx-inbox-prefs [data-push-off]`).count()) === 1, 'the push line'));
  const st2 = await json(R, '/push/status');
  check(!!line && await txt(sp, `${W} bx-inbox-prefs [data-push-off]`) === flat(st2?.words) && await sp.locator(`${W} bx-inbox-prefs [data-push-link]`).getAttribute('href') === '/xbin/devices#push',
    `Settings › Notifications says push is off in xbind's words, with the way to the page (${st2?.words})`);
  await sh(sp, (t) => t.closeSettings());
  await sp.close();
  // the log after it all — the test, one pushed and taken back, one both phones refused, one not sent — as
  // xbind keeps it, newest first
  await page.goto(`${URL}/xbin/devices`);
  await waitPush(page, { state: 'off' });
  const st3 = await json(R, '/push/status');
  const drawnLog = await page.locator(`${SEC} [data-push-log] tbody tr`).evaluateAll((trs) => trs.map((tr) => [tr.dataset.row || '', tr.querySelector('[data-words]')?.textContent.trim()]));
  check(JSON.stringify(drawnLog) === JSON.stringify((st3?.log || []).map((e) => [e.row || '', flat(e.push?.words)])) && drawnLog.length >= 4, `the log: every entry of GET /push/status, in its order (${JSON.stringify(drawnLog)})`);
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: width < 600 ? 844 : 1000 });
    await settle(page);
    const n = `pushdiag-log-${THEME}-${width}`;
    await page.locator(`${SEC} [data-push-log]`).screenshot({ path: path.join(OUT, `${n}.png`) });
    if (SHOTS) fs.copyFileSync(path.join(OUT, `${n}.png`), path.join(SHOTS, `${n}.png`));
  }
  await page.setViewportSize({ width: 1440, height: 1000 });

  // ---- 6. dev1, who isn't an admin ----
  const dev1 = S.dev1 = await login(browser, 'dev1', 'devpass123', { viewport: { width: 1440, height: 1000 } });
  const asked = [];
  dev1.page.on('request', (r) => { const u = new globalThis.URL(r.url()); if (u.pathname.startsWith('/api/xbin/push/')) asked.push(`${r.method()} ${u.pathname}`); });
  await dev1.page.goto(`${URL}/xbin/devices`);
  await waitPush(dev1.page);
  const ds = await json(dev1.ctx.request, '/push/status');
  check(ds?.admin === false && await txt(dev1.page, `${SEC} [data-push-status]`) === flat(ds?.words), `dev1 reads xbind's sentence, and may not turn push on (${ds?.words})`);
  check(await dev1.page.locator(`${SEC} [data-push-on], ${SEC} [data-push-off], ${SEC} [data-push-admin], ${SEC} [data-push-errors]`).count() === 0, 'no button, no relay, no errors for dev1');
  check(!asked.some((a) => a.includes('/push/config')), `the page never asks for the config (${asked})`);
  const [r2] = await Promise.all([dev1.page.waitForResponse((r) => r.url().endsWith('/api/xbin/push/test')), dev1.page.locator(`${SEC} [data-push-test]`).click()]);
  const refusal = await r2.json().catch(() => ({}));
  await soft(waitPush(dev1.page));
  // the refusal said in xbind's status sentence when the status's why is its code, else its error
  const said = ds?.why === refusal.code && ds?.words ? ds.words : refusal.error;
  check(r2.status() === 409 && ['off', 'no-device', 'stale'].includes(refusal.code) && await txt(dev1.page, `${SEC} [data-test-words]`) === flat(said),
    `dev1's test is refused in xbind's words (${r2.status()} ${JSON.stringify(refusal)}; shown ${await txt(dev1.page, `${SEC} [data-test-words]`)})`);
  await shots(dev1.page, 'person');
  // Settings › Notifications and Devices for dev1: xbind's words, no Turn on, no mark (push is off, dev1 has no phone)
  const dp = await dev1.ctx.newPage();
  const dread = await shellRead(dp);
  // the admins' banner: push is off and the admin's phones are registered — never dev1's
  check(((await json(R, '/alerts'))?.alerts || []).some((a) => a.kind === 'push-off') && !((await json(dev1.ctx.request, '/alerts'))?.alerts || []).some((a) => a.kind === 'push-off'),
    'push off with phones registered: the admin\'s GET /alerts has push-off, dev1\'s never');
  check(dread && await dp.locator('bx-shell .alerts .alert[data-kind="push-off"]').count() === 0, '…and dev1\'s shell, its alerts read, shows no banner');
  await prefsOpen(dp);
  const drow = await pushRow(dp);
  check(drow?.state === 'off' && drow.words === flat(ds?.words) && drow.warn && JSON.stringify(drow.controls) === JSON.stringify(['Phones and log']) && drow.link === '/xbin/devices#push',
    `dev1's Notifications row: xbind's words as a warning, no Turn on, Phones and log (${JSON.stringify(drow)})`);
  const dnav = await navOf(dp);
  check(dnav && dnav.needs === false, `no mark on Notifications for one who can't turn push on (${JSON.stringify(dnav)})`);
  await shotEl(dp, `${W} .win`, `pushdiag-settings-off-person-${THEME}`);
  keep(`pushdiag-settings-off-person-${THEME}`);
  await sh(dp, (t) => t.openSettings('devices'));
  const dnote = await soft(until(async () => (await dp.locator(`${W} bx-devices [data-push-off]`).count()) === 1, 'the Devices note'));
  check(!!dnote && await txt(dp, `${W} bx-devices [data-push-off] > span`) === flat(ds?.words) && await dp.locator(`${W} bx-devices [data-push-on]`).count() === 0,
    `dev1's Devices: the note in xbind's words with no phone registered, no Turn on (${await txt(dp, `${W} bx-devices [data-push-off] > span`)})`);
  await sh(dp, (t) => t.closeSettings());
  await dp.close();
}

// 0. (D396) the admin's Settings › Notifications with push off and two phones registered: the row and the mark,
// Turn on there, the mark gone, a test with each phone's answer under the row
async function settingsFlow(sp, R, relay, phone, check) {
  await sp.setViewportSize({ width: 1440, height: 1000 });
  await settle(sp);
  // the top bar's menu button: whether it carries the mark (reported, not required)
  const gear = await sp.locator('bx-shell .top button.chip.me').evaluate((b) => ({ text: b.textContent.trim(), marked: b.matches('.bx-needs-you') || !!b.querySelector('.bx-needs-you') }));
  log(`pushDiag: the top bar's menu button with Notifications waiting: ${JSON.stringify(gear)}`);
  await shotEl(sp, 'bx-shell .top', `pushdiag-gear-${THEME}`);
  keep(`pushdiag-gear-${THEME}`);
  await prefsOpen(sp);
  const st = await json(R, '/push/status');
  const row = await pushRow(sp);
  check(row?.state === 'off' && row.words === flat(st?.words) && row.warn && JSON.stringify(row.controls) === JSON.stringify(['Turn on', 'Phones and log']) && row.link === '/xbin/devices#push',
    `Settings › Notifications, first: xbind's words as a warning, Turn on, Phones and log (${JSON.stringify(row)})`);
  check(await sp.locator(`${P} .bxs-rows > :first-child`).getAttribute('data-setting') === 'push', 'the row comes first, above Sources');
  const nav = await navOf(sp);
  check(nav && nav.needs === true, `push off, an admin, a phone waiting: the navigation marks Notifications (${JSON.stringify(nav)})`);
  check(await sp.locator(`${W} nav button.item.bx-needs-you[data-id="notifications"]`).count() === 1, 'the mark is drawn on its item');
  await shotEl(sp, `${W} .win`, `pushdiag-settings-off-admin-${THEME}`);
  keep(`pushdiag-settings-off-admin-${THEME}`);
  // the mark as it reads from another section (on the section shown it sits under the selection)
  await sh(sp, (t) => t.settingsWindow().show('appearance'));
  await settle(sp);
  check(await sp.locator(`${W} nav button.item.bx-needs-you[data-id="notifications"]:not([aria-current])`).count() === 1, '…and on it from another section');
  await shotEl(sp, `${W} .win`, `pushdiag-settings-nav-badge-${THEME}`);
  keep(`pushdiag-settings-nav-badge-${THEME}`);
  await sh(sp, (t) => t.settingsWindow().show('notifications'));
  await until(() => sh(sp, (t) => !!t.settingsWindow().element('notifications')?.isConnected), 'Notifications shown again');
  await sh(sp, (t) => t.settingsWindow().element('notifications').testApi().whenPush());
  await settle(sp);
  // Turn on: one click, PUT {}; the row on, the mark gone
  const sent = [];
  sp.on('request', (r) => { if (r.url().endsWith('/api/xbin/push/config') && r.method() !== 'GET') sent.push(`${r.method()} ${r.postData() || ''}`); });
  await sp.locator(`${P} [data-push-on]`).click();
  const on = await soft(until(async () => { const v = await prefs(sp); return v.push?.enabled === true && !v.busy ? v : null; }, 'on from the row', 20000));
  check(!!on && JSON.stringify(sent) === JSON.stringify(['PUT {}']), `Turn on in the row: one PUT {}, no confirmation, push on (${JSON.stringify(sent)} ${on?.message || ''})`);
  const stOn = await json(R, '/push/status');
  const rowOn = await pushRow(sp);
  check(stOn?.enabled === true && rowOn?.state === 'on' && rowOn.words === flat(stOn.words) && !rowOn.warn && JSON.stringify(rowOn.controls) === JSON.stringify(['Send a test notification', 'Phones and log']),
    `…the row on, in xbind's words, with a test (${JSON.stringify(rowOn)})`);
  const navOn = await navOf(sp);
  check(navOn && navOn.needs === false && await sp.locator(`${W} nav button.item.bx-needs-you[data-id="notifications"]`).count() === 0, `…and the mark gone (${JSON.stringify(navOn)})`);
  // Send a test notification: each phone's answer under the row, verbatim
  const [resp] = await Promise.all([sp.waitForResponse((r) => r.url().endsWith('/api/xbin/push/test'), { timeout: 30000 }), sp.locator(`${P} [data-push-test]`).click()]);
  const ans = await resp.json().catch(() => ({}));
  await soft(until(async () => { const v = await prefs(sp); return v.test && !v.busy; }, 'the test answered', 20000));
  const shown = await sp.locator(`${P} [data-test-results] li`).evaluateAll((lis) => lis.map((li) => [li.dataset.testDevice, li.querySelector('.nm')?.textContent.trim(), li.querySelector('[data-words]')?.textContent.trim()]));
  check(resp.status() === 202 && JSON.stringify(shown.map(([d, , w]) => [d, w])) === JSON.stringify((ans.results || []).map((r) => [r.deviceId, r.words])),
    `the test in the row: each phone's answer, verbatim (${resp.status()} ${JSON.stringify(shown)})`);
  check(shown.find(([d]) => d === phone.deviceId)?.[1] === 'Harness iPhone' && /BadDeviceToken/.test(shown.find(([d]) => d === IPAD)?.[2] || ''),
    'the iPhone by its name, accepted; the iPad refused with Apple\'s reason');
  check(await txt(sp, `${P} [data-test-words]`) === flat(ans.words), `the test's sentence (${ans.words})`);
  check(relay.pushes.length > 0, 'the fake relay was handed it');
  await shotEl(sp, `${W} .win`, `pushdiag-settings-on-tested-${THEME}`);
  keep(`pushdiag-settings-on-tested-${THEME}`);
  await sh(sp, (t) => t.closeSettings());
}

module.exports = { pushDiag };
