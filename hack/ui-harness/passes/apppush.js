// hack/ui-harness/passes/apppush.js — the admin console's phone
// notifications (D396): workspace → xbin app, between the native-runtime card
// and iroh tunneling, against the real routes (docs/protocol/devices.md §Push
// notifications) and the fake relay (../fakerelay.js, on $PORT+8, run.sh's
// XBIN_PUSH_RELAY), in this run's theme:
//   1. off: the card, the switch unchecked, the relay Turn on uses (the
//      fake), the registrations (shot apppush-off-<theme>);
//   2. on: one click, PUT {} through the console's own credential, no
//      confirmation; who turned it on ("user:admin via tiles/admin": the
//      person through the console) and when, the key's check; a test
//      notification (the admin's own session) to a phone the fake accepts
//      and one it refuses as Apple does: the counts in their words and the
//      last errors — when, who, which phone, xbind's words (shot
//      apppush-on-<theme>);
//   3. off: one click, DELETE, no confirmation; the registrations stay;
//      the console's push-off alert ("turn on…" to this tab) there while
//      off with phones registered, gone at once when on (D396);
//   4. faked: a refusal (409) puts the box back and says why; the
//      environment's relay (`source: env`): on, greyed, said so with the
//      config link; an xbind without the route (404): no card;
//   5. a phone (390 px): no sideways scroll.
// APPPUSH_SHOTS=<dir> also writes its shots there. It leaves push off and
// the registrations it made removed.
const crypto = require('crypto');
const fs = require('fs');
const path = require('path');
const { URL, OUT, THEME, login, closeCtx, settle, waitSel, gotoTab, checker, log } = require('../lib');
const { fakeRelay, ourRelay, RELAY } = require('../fakerelay');

const C = 'bx-admin-apppush';
const SHOTS = process.env.APPPUSH_SHOTS || '';
const OK_PHONE = 'harness-apppush-ok', BAD_PHONE = 'harness-apppush-bad';
const KEY_GONE = "the relay no longer knows this workspace's key; PUT {rotate:true} registers the workspace again (every app then renews its handle on its own)";
const flat = (v) => String(v ?? '').replace(/\s+/g, ' ').trim();

async function snap(page, name) {
  await settle(page);
  await page.locator(`${C} .card`).screenshot({ path: path.join(OUT, `${name}.png`) });
  log('wrote', `${name}.png`);
  if (SHOTS) { fs.mkdirSync(SHOTS, { recursive: true }); fs.copyFileSync(path.join(OUT, `${name}.png`), path.join(SHOTS, `${name}.png`)); }
}
function pushBody(deviceId, prefix) {
  const { publicKey } = crypto.generateKeyPairSync('x25519');
  return { deviceId, handle: prefix + crypto.randomBytes(15).toString('base64url'), publicKey: publicKey.export({ format: 'jwk' }).x, kinds: [] };
}
// the facts grid as drawn: key → the value's text (its facts each an element)
const facts = (page) => page.locator(`${C} [data-push-facts]`).evaluate((kv) => {
  const out = {};
  const ks = [...kv.children];
  for (let i = 0; i + 1 < ks.length; i += 2) {
    const v = ks[i + 1];
    out[ks[i].textContent.trim()] = v.classList.contains('facts') ? [...v.children].map((e) => e.textContent.replace(/\s+/g, ' ').trim()) : v.textContent.replace(/\s+/g, ' ').trim();
  }
  return out;
});
const config = async (R) => (await R.get(`${URL}/api/xbin/push/config`)).json();

async function appPush(browser) {
  const { check: record, done } = checker('appPush');
  const check = (cond, msg) => { record(!!cond, msg); return !!cond; };
  const relay = await fakeRelay();
  const A = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 1000 } });
  const R = A.ctx.request;
  try {
    await flow(A, R, check);
  } finally {
    await R.delete(`${URL}/api/xbin/push/config`).catch(() => {});
    for (const id of [OK_PHONE, BAD_PHONE]) await R.delete(`${URL}/api/xbin/devices/push/${id}`).catch(() => {});
    await closeCtx(A.ctx, A.page);
    await relay.close();
  }
  done();
}

async function flow({ page }, R, check) {
  const errs = [], dialogs = [];
  page.on('pageerror', (e) => errs.push(e.message));
  page.on('dialog', (d) => { dialogs.push(d.message()); d.dismiss(); });
  const mine = await ourRelay(R, URL);
  if (!check(mine.ok, `Turn on would reach the fake relay, never a real one (${mine.cfg?.relay || mine.cfg?.defaultRelay})`)) return;
  for (const [id, prefix] of [[OK_PHONE, 'okok'], [BAD_PHONE, 'apap']]) {
    const r = await R.post(`${URL}/api/xbin/devices/push`, { data: pushBody(id, prefix) });
    check(r.ok(), `a registration the fake ${prefix === 'okok' ? 'accepts' : 'refuses'} (${r.status()})`);
  }

  // 1. off
  await gotoTab(page, 'nativeapp', 'Phone notifications');
  await waitSel(page, `${C} [data-apppush="off"]`);
  const order = await page.locator('bx-admin-nativeapp').evaluate((el) => [...el.shadowRoot.children].map((c) => c.localName === 'div' ? c.dataset.nativeRuntime !== undefined ? 'native' : 'div' : c.localName).filter((x) => x !== 'style'));
  check(JSON.stringify(order) === JSON.stringify(['native', 'bx-admin-apppush', 'bx-admin-apptunnel']), `between the native-runtime card and iroh tunneling (${JSON.stringify(order)})`);
  const c0 = await config(R);
  check(!(await page.locator(`${C} [data-push-enable]`).isChecked()) && !(await page.locator(`${C} [data-push-enable]`).isDisabled()), 'off: the switch unchecked, open');
  const f0 = await facts(page);
  check(f0.Relay?.[0] === RELAY, `the relay Turn on uses (${JSON.stringify(f0.Relay)})`);
  check(JSON.stringify(f0.Registrations) === JSON.stringify([`${c0.devices} ${c0.devices === 1 ? 'phone' : 'phones'} registered`]) && c0.devices >= 2, `the registrations (${JSON.stringify(f0.Registrations)})`);
  check(await page.locator(`${C} a[href="/docs/protocol/devices.md"]`).count() === 1 && await page.locator(`${C} a[href="/xbin/devices#push"]`).count() === 1, 'the hint links how push works and the devices page');
  await snap(page, `apppush-off-${THEME}`);
  // the console lists the admins' alert (D396): push off while phones are registered, "turn on…" to this tab
  const row = page.locator('bx-admin .alertbar .al[data-kind="push-off"]');
  await row.waitFor({ timeout: 15000 }).catch(() => {});
  check(await row.count() === 1 && /\/xbin\/devices/.test(await row.textContent().catch(() => '')) && await row.locator('a[data-push-on][href="#nativeapp"]').count() === 1,
    'the console\'s alerts: push off, phones registered — "turn on…" to workspace → xbin app');

  // 2. on, one click
  const sent = [];
  page.on('request', (r) => { if (r.url().endsWith('/api/xbin/push/config') && r.method() !== 'GET') sent.push(`${r.method()} ${r.postData() || ''}`); });
  await page.locator(`${C} [data-push-enable]`).click();
  await waitSel(page, `${C} [data-apppush="on"]`, { timeout: 20000 });
  const c1 = await config(R);
  check(c1.enabled === true && JSON.stringify(sent) === JSON.stringify(['PUT {}']) && !dialogs.length, `on: one PUT {}, no confirmation (${JSON.stringify(sent)} ${JSON.stringify(dialogs)})`);
  check(await page.locator(`${C} [data-push-enable]`).isChecked(), '…the box checked');
  await row.waitFor({ state: 'detached', timeout: 15000 }).catch(() => {});
  check(await row.count() === 0, '…and the console\'s push-off alert gone at once');
  const test = await R.post(`${URL}/api/xbin/push/test`, { data: {} });
  check(test.status() === 202, `a test notification from the admin's own session (${test.status()})`);
  await gotoTab(page, 'nativeapp', 'Phone notifications');
  await waitSel(page, `${C} [data-apppush="on"]`);
  const c2 = await config(R);
  const f2 = await facts(page);
  check(Array.isArray(f2['turned on']) && f2['turned on'][0] === `by ${c2.by}` && c2.by === 'user:admin via tiles/admin', `who turned it on — the person, through the console — and when (${JSON.stringify(f2['turned on'])})`);
  check(/^checked /.test(f2['Relay key'] || ''), `the relay key's check (${f2['Relay key']})`);
  const words = (s) => [`${s.sent} sent`, `${s.failed} failed`, ...[['limited', 'held back'], ['dropped', 'dropped'], ['retried', 'retried'], ['queued', 'queued']].filter(([k]) => s[k]).map(([k, w]) => `${s[k]} ${w}`)];
  check(JSON.stringify((f2.Counts || []).slice(0, -1)) === JSON.stringify(words(c2.stats)) && /^since /.test((f2.Counts || []).at(-1) || ''), `the counts in their words, since when (${JSON.stringify(f2.Counts)})`);
  const rows = await page.locator(`${C} [data-push-errors] tbody tr`).evaluateAll((trs) => trs.map((tr) => [...tr.cells].map((td) => td.textContent.trim())));
  const newest = [...(c2.errors || [])].sort((a, b) => b.at - a.at);
  check(rows.length === newest.length && rows.length >= 1 && rows.some((r) => r[2] === BAD_PHONE && /BadDeviceToken/.test(r[3])), `the last errors: who, which phone, xbind's words (${JSON.stringify(rows)})`);
  check(JSON.stringify(rows.map((r) => r.slice(1))) === JSON.stringify(newest.map((e) => [e.user, e.deviceId, e.words])), '…newest first, as xbind keeps them');
  await snap(page, `apppush-on-${THEME}`);

  // 3. off, one click: the registrations stay
  sent.length = 0;
  await page.locator(`${C} [data-push-enable]`).click();
  await waitSel(page, `${C} [data-apppush="off"]`, { timeout: 20000 });
  const c3 = await config(R);
  check(c3.enabled === false && JSON.stringify(sent) === JSON.stringify(['DELETE ']) && !dialogs.length, `off: one DELETE, no confirmation (${JSON.stringify(sent)})`);
  check(c3.devices === c2.devices && (await facts(page))['turned off']?.[0] === `by ${c3.by}` && c3.by === 'user:admin via tiles/admin', `…every registration stays (${c3.devices}), who turned it off (${c3.by})`);
  await row.waitFor({ timeout: 15000 }).catch(() => {});
  check(await row.count() === 1, '…and the console\'s push-off alert back');

  // 4. faked: a refusal, the environment's relay, no route
  await page.route('**/api/xbin/push/config', (route) => (route.request().method() === 'PUT'
    ? route.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ error: KEY_GONE }) }) : route.continue()));
  await page.locator(`${C} [data-push-enable]`).click();
  await page.locator('bx-admin .err', { hasText: 'no longer knows' }).first().waitFor({ timeout: 10000 }).catch(() => {});
  check(!(await page.locator(`${C} [data-push-enable]`).isChecked()) && flat(await page.locator('bx-admin .err', { hasText: 'no longer knows' }).first().textContent().catch(() => '')) === KEY_GONE,
    'a refusal puts the box back and says why, in xbind\'s words');
  await page.unroute('**/api/xbin/push/config');
  await page.route('**/api/xbin/push/config', (route) => route.fulfill({ status: 200, contentType: 'application/json',
    body: JSON.stringify({ ...c3, enabled: true, source: 'env', relay: 'https://relay.example.test', set: 0, by: '' }) }));
  await gotoTab(page, 'nativeapp', 'Phone notifications');
  await waitSel(page, `${C} [data-push-env]`);
  check(await page.locator(`${C} [data-push-enable]`).isChecked() && await page.locator(`${C} [data-push-enable]`).isDisabled(), 'the environment\'s relay: on, greyed');
  const env = flat(await page.locator(`${C} [data-push-env]`).textContent());
  check(/XBIN_PUSH_RELAY/.test(env) && /XBIN_PUSH_RELAY_KEY/.test(env) && await page.locator(`${C} [data-push-env] a[href="/docs/config.md"]`).count() === 1, `…said so, with the config link (${env})`);
  await snap(page, `apppush-env-${THEME}`);
  await page.unroute('**/api/xbin/push/config');
  let asked = 0;
  await page.route('**/api/xbin/push/config', (route) => { asked++; return route.fulfill({ status: 404, contentType: 'text/plain', body: '404 page not found\n' }); });
  await gotoTab(page, 'nativeapp', 'Native tile UIs');
  for (const end = Date.now() + 10000; !asked && Date.now() < end;) await new Promise((r) => setTimeout(r, 50));
  await settle(page);
  check(asked > 0 && await page.locator(`${C} .card`).count() === 0 && await page.locator('bx-admin-nativeapp [data-native-runtime]').count() === 1, 'an xbind without the route: no card, the tab as before');
  await page.unroute('**/api/xbin/push/config');

  // 5. a phone
  await page.setViewportSize({ width: 390, height: 844 });
  await gotoTab(page, 'nativeapp', 'Phone notifications');
  await waitSel(page, `${C} [data-apppush]`);
  const over = await page.evaluate(() => document.scrollingElement.scrollWidth - document.scrollingElement.clientWidth);
  check(over <= 0, `no sideways scroll on a phone (${over}px over)`);
  check(!errs.length, `no page error (${errs.join(' | ')})`);
}

module.exports = { appPush };
