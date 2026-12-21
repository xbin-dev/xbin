// hack/ui-harness/passes/pushdiag.js — D393 against the real routes of
// D391 and a fake relay: where a notification went, on xbind's own pages.
// The relay is this pass's (fakeRelay below, on $PORT+8, the port run.sh
// gives the harness xbind as XBIN_PUSH_RELAY): it registers the workspace,
// knows its key, lists background pushes, accepts a push to a handle that
// starts `okok` and refuses one to a handle that starts `apap` as Apple
// does (400 apns_refused, reason BadDeviceToken: D392's reason), so
// nothing here ever reaches a real relay or APNs. It drives:
//   1. an admin's /xbin/devices#push with push off: xbind's sentence
//      verbatim, the relay Turn on uses (the fake), Turn on;
//   2. Turn on in one click (PUT {}): the relay asked for the key, on;
//   3. the admin's phones — an enrolled device (named from its sign-in
//      device) and a browser's registration — and Send a test
//      notification: each phone's answer in the 202's words, the iPhone
//      accepted, the iPad refused with Apple's reason; each phone's last
//      result, the log, the last errors (GET /push/config);
//   4. a tile's notification pushed to the iPhone, read on the web, taken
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
//      xbind's words.
// Screenshots pushdiag-<state>-<theme>-<width>.png at 1440 and 390 (run it
// in both themes); PUSHDIAG_SHOTS=<dir> also writes them there. It puts the
// workspace back: push off, its registrations and device removed.
const http = require('http');
const crypto = require('crypto');
const path = require('path');
const { URL, OUT, fs, sleep, log, THEME, login, closeCtx, settle, sh, openShell, usePersonalScreen, openTile, tileFrame, shot, checker } = require('../lib');

const RELAY_PORT = +(process.env.PORT || 8697) + 8; // all.js's block: +8 is this pass's fake relay
const OUR_RELAY = `127.0.0.1:${RELAY_PORT}`;
const SHOTS = process.env.PUSHDIAG_SHOTS || '';
const TILE = 'apps/pinned';
const SEC = 'bx-devices-page bx-push-diag';
const IPAD = 'harness-ipad';

// ---- the fake relay (relay/README.md §API, the codes xbind acts on) ----
function fakeRelay() {
  const calls = [], pushes = [], state = { refuseAll: false };
  const server = http.createServer((req, res) => {
    let raw = '';
    req.on('data', (c) => { raw += c; });
    req.on('end', () => {
      const p = new globalThis.URL(req.url, 'http://x').pathname;
      calls.push(`${req.method} ${p}`);
      const send = (code, body) => { res.writeHead(code, { 'Content-Type': 'application/json' }); res.end(JSON.stringify(body)); };
      const keyed = /^Bearer xbr_harness_/.test(req.headers.authorization || '');
      if (p === '/healthz') { res.end('ok'); return; }
      if (p === '/v1/workspaces/challenge') return send(200, { bits: 0 });
      if (p === '/v1/workspaces' && req.method === 'POST') return send(200, { workspaceId: 'w_harness', key: `xbr_harness_${crypto.randomBytes(12).toString('hex')}` });
      if (p === '/v1/workspace') return keyed ? send(200, { workspaceId: 'w_harness', features: ['background'] }) : send(401, { error: 'unknown workspace key', code: 'bad_key' });
      if (p === '/v1/push' && req.method === 'POST') {
        if (!keyed) return send(401, { error: 'unknown workspace key', code: 'bad_key' });
        let b = {};
        try { b = JSON.parse(raw || '{}'); } catch { return send(400, { error: 'bad json', code: 'bad_request' }); }
        pushes.push({ handle: b.handle, type: b.type || 'alert', at: Date.now() });
        if (/^okok/.test(b.handle || '') && !state.refuseAll) return send(200, { ok: true, apnsId: crypto.randomUUID() });
      if (state.refuseAll) return send(400, { error: 'APNs refused the notification', code: 'apns_refused', reason: 'BadDeviceToken', apnsStatus: 400 });
        if (/^apap/.test(b.handle || '')) return send(400, { error: 'APNs refused the notification', code: 'apns_refused', reason: 'BadDeviceToken', apnsStatus: 400 });
        return send(404, { error: 'unknown handle', code: 'handle_unknown' });
      }
      send(404, { error: 'no such route', code: 'bad_request' });
    });
  });
  return new Promise((resolve, reject) => {
    server.once('error', reject);
    server.listen(RELAY_PORT, '127.0.0.1', () => resolve({ calls, pushes, state, close: () => new Promise((r) => server.close(r)) }));
  });
}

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
async function inboxTrail(page, id) {
  await page.goto(`${URL}/xbin/inbox`);
  await page.waitForFunction(() => document.querySelector('bx-inbox')?.testApi().state === 'ready', null, { timeout: 15000 });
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

  // ---- the admin's phones: an enrolled iPhone the relay delivers to, a browser registration Apple refuses ----
  for (const d of (await json(R, '/devices'))?.devices || []) await R.delete(`${URL}/api/xbin/devices/${d.id}`);
  const phone = S.phone = await enrolledPhone(R, 'Harness iPhone');
  const regA = await post('/api/xbin/devices/push', pushBody(phone.deviceId, 'okok', ['tile', 'agent', 'inbox']), phone.token);
  const regB = await R.post(`${URL}/api/xbin/devices/push`, { data: pushBody(IPAD, 'apap', []) });
  check(regA.status === 200 && regB.ok(), `two phones registered (${regA.status} ${regB.status()})`);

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

  // ---- 4. a tile's notification: pushed, read on the web, taken back from the phone ----
  const sp = await A.ctx.newPage();
  await openShell(sp);
  await usePersonalScreen(sp);
  await openTile(sp, TILE);
  const n1 = await notify(sp, { title: 'Lead assigned to you', body: 'Acme Corp, 40 seats', link: '#lead/7' });
  check(n1.status === 202 && n1.body?.id, `the tile's notify made a row (${JSON.stringify(n1)})`);
  const pushed = await soft(until(async () => { const r = await rowOf(R, n1.body?.id); return r?.push?.state === 'pushed' ? r : null; }, 'pushed'));
  check(!!pushed && pushed.push.delivered >= 1, `its trail says pushed (${JSON.stringify(pushed?.push)})`);
  await R.post(`${URL}/api/xbin/notifications/read`, { data: { ids: [n1.body?.id] } });
  const cleared = await soft(until(async () => { const r = await rowOf(R, n1.body?.id); return r?.push?.cleared ? r : null; }, 'cleared', 20000));
  check(!!cleared && cleared.push.cleared.via === 'web', `read on the web, it was taken back (${JSON.stringify(cleared?.push)})`);
  check(relay.pushes.some((p) => p.type === 'background'), `through the relay's background push (${JSON.stringify(relay.pushes.map((p) => p.type))})`);
  const tr1 = await inboxTrail(sp, n1.body?.id).catch(() => null);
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
}

module.exports = { pushDiag };
