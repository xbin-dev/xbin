// Phone notifications in a browser (D393): xbind's own pages as they ship —
// web/devices.html at /xbin/devices with its Phone notifications section,
// web/inbox.html at /xbin/inbox, <bx-inbox-prefs> — every /api/xbin call
// answered by a route from the contract's shapes (hack/fixtures/push-diag/):
// the status sentence verbatim; an admin's Turn on (one click, PUT {}) and
// Turn off (asked once, DELETE), the relay's host, the key's check, the
// counts and the last errors; the environment's relay with no button; a
// person who isn't an admin (no config asked for, no button); the phones by
// name with their last results and a stale one marked; Send a test
// notification held in flight (the working mark, Sending…) and then each
// phone's answer, and a refusal's words; the log with a taken-back alert as
// a second element; an xbind without GET /push/status (nothing drawn); the
// inbox row's facts (none, failed, cleared — never quiet, pushed or none);
// the preferences' phone notifications row in every state (D396: xbind's
// words, Turn on for an admin, a test, Phones and log); 390 px with no sideways
// scroll; both themes. web/ is served at /vendor/ as xbind serves it.
//
//   node --test hack/push-diag-page.test.mjs
//   PD_SHOTS=<dir> node --test hack/push-diag-page.test.mjs   also keep screenshots (1440 and 390, dark and light)
//
// Needs Playwright with Chromium (PLAYWRIGHT_DIR, default ~/lcad-wasm);
// without it the tests skip. PUSH_DIAG_PORT picks the port it serves on
// (default: any).
import { test, before, after } from 'node:test';
import assert from 'node:assert/strict';
import { createServer } from 'node:http';
import { readFileSync, existsSync, statSync, mkdirSync, readdirSync } from 'node:fs';
import { join, extname } from 'node:path';
import { playwright } from '../native/tools/shots.mjs';

const ROOT = new URL('..', import.meta.url).pathname;
const WEB = join(ROOT, 'web');
const FXDIR = new URL('./fixtures/push-diag/', import.meta.url).pathname;
const FX = Object.fromEntries(readdirSync(FXDIR).filter((f) => f.endsWith('.json')).map((f) => [f.slice(0, -5), JSON.parse(readFileSync(join(FXDIR, f), 'utf8'))]));
const NOW = 1797847200;
const SHOTS = process.env.PD_SHOTS || '';
const TYPES = { '.js': 'text/javascript', '.mjs': 'text/javascript', '.css': 'text/css', '.html': 'text/html', '.woff2': 'font/woff2', '.svg': 'image/svg+xml', '.png': 'image/png' };
const TITLES = [{ path: 'apps/leads', title: 'Leads' }, { path: 'apps/crawler', title: 'Crawler' }, { path: 'apps/dev1-notes', title: 'Notes' }];

let pw = null;
try { pw = playwright(); } catch { /* skipped below */ }
const skip = pw ? false : 'Playwright not found (set PLAYWRIGHT_DIR)';

const PREFS = `<!doctype html>
<html lang="en" data-bx-theme="auto"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width">
<link rel="stylesheet" href="/vendor/theme.css"><style>body { margin: 0; padding: 16px; background: var(--bx-bg, #0B0C12); }</style></head>
<body class="bx"><bx-inbox-prefs></bx-inbox-prefs>
<script type="module">import '/vendor/inbox-prefs.js'; window.ready = true;</script></body></html>`;

let srv, base, browser;
before(async () => {
  if (skip) return;
  srv = createServer((req, res) => {
    const path = decodeURIComponent(new URL(req.url, 'http://x').pathname);
    const page = { '/xbin/devices': 'devices.html', '/xbin/inbox': 'inbox.html' }[path];
    if (page) { res.writeHead(200, { 'Content-Type': 'text/html' }); res.end(readFileSync(join(WEB, page))); return; }
    if (path === '/prefs.html') { res.writeHead(200, { 'Content-Type': 'text/html' }); res.end(PREFS); return; }
    if (path.startsWith('/vendor/') && !path.includes('..')) {
      const name = path.slice('/vendor/'.length);
      for (const f of [join(WEB, name), join(WEB, 'vendor', name)]) {
        if (existsSync(f) && statSync(f).isFile()) {
          res.writeHead(200, { 'Content-Type': TYPES[extname(f)] || 'application/octet-stream' });
          res.end(readFileSync(f));
          return;
        }
      }
    }
    res.writeHead(404); res.end('not found');
  });
  await new Promise((ok, no) => { srv.once('error', no); srv.listen(Number(process.env.PUSH_DIAG_PORT) || 0, '127.0.0.1', ok); }); // (a port that is taken fails here)
  base = `http://127.0.0.1:${srv.address().port}`;
  browser = await pw.chromium.launch();
  if (SHOTS) mkdirSync(SHOTS, { recursive: true });
});
after(async () => { await browser?.close(); srv?.close(); });

// the routes, as a scenario says: status / config / test name fixtures ('' : 404, or 403 for the config); hold
// {path: promise} keeps an answer back until it settles; calls lists every request
function routes(S) {
  S.calls = [];
  return async (route) => {
    const req = route.request(), u = new URL(req.url()), path = u.pathname.replace(/^\/api\/xbin/, '');
    S.calls.push(`${req.method()} ${path}${u.search}${req.postData() ? ` ${req.postData()}` : ''}`);
    if (S.hold?.[path]) await S.hold[path];
    const json = (status, body) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) });
    if (path === '/push/status') return S.status === 'forbidden' ? json(403, { error: 'phone notifications are a signed-in person\'s own' }) : S.status ? json(200, FX[S.status]) : route.fulfill({ status: 404, body: '404 page not found' });
    if (path === '/push/config' && req.method() === 'GET') return S.config ? json(200, FX[S.config]) : json(403, { error: 'admin only' });
    if (path === '/push/config' && req.method() === 'PUT' && S.putFail) return json(...S.putFail);
    if (path === '/push/config' && req.method() === 'PUT') { S.status = S.after || 'status-admin'; S.config = 'config-admin'; return json(200, FX['config-admin']); }
    if (path === '/push/config' && req.method() === 'DELETE') { S.status = 'status-off'; S.config = 'config-off'; return route.fulfill({ status: 204 }); }
    if (path === '/push/test') return json(S.testCode || 202, FX[S.test || 'test-202']);
    if (path === '/devices') return json(200, S.devices || FX.devices);
    if (path === '/login/methods') return json(200, { password: true, tunnel: { enabled: false } });
    if (path === '/components') return json(200, TITLES);
    if (path === '/whoami') return json(200, { user: S.who || 'ada', admin: !!S.admin });
    if (path.startsWith('/notifications/prefs')) return json(200, { sources: {}, known: [{ source: 'apps/leads', sender: 'tile', tile: 'apps/leads', last: NOW - 600, rows: 4 }] });
    if (path === '/notifications' && u.searchParams.has('since')) return json(200, S.sweep || { items: [], seq: FX.rows.seq, counts: FX.rows.counts });
    if (path.startsWith('/notifications')) return json(200, S.rows || FX.rows);
    return json(404, { error: 'no such route' });
  };
}

async function open(url, S, { width = 1440, scheme = 'dark', height = 1000 } = {}) {
  const ctx = await browser.newContext({ viewport: { width, height }, deviceScaleFactor: 1, colorScheme: scheme, timezoneId: 'UTC', locale: 'en-US', reducedMotion: 'reduce' });
  const page = await ctx.newPage();
  await page.clock.setFixedTime(new Date((NOW + 2) * 1000)); // the fixtures' clock, two seconds on
  const problems = [];
  page.on('pageerror', (e) => problems.push(`page error: ${e.message}`));
  // (a refusal the scenario answers on purpose — a 403, 404 or 409 — is the browser's own console line, not the page's)
  page.on('console', (m) => { if (m.type() === 'error' && !/the server responded with a status of 40[349]/.test(m.text())) problems.push(`console: ${m.text()}`); });
  await page.route(`${base}/api/xbin/**`, routes(S));
  await page.routeWebSocket(/\/ws\/events/, (ws) => { S.ws = ws; }); // the inbox's events socket: open, silent unless a test sends on it
  await page.goto(`${base}${url}`);
  await page.evaluate(() => document.fonts.ready);
  return { ctx, page, problems };
}

const SEC = 'bx-devices-page bx-push-diag';
const KEY_GONE = 'the relay no longer knows this workspace\'s key; PUT {rotate:true} registers the workspace again (every app then renews its handle on its own)'; // xbind's 409 to PUT {}
const push = (page, fn, arg) => page.evaluate(([src, a]) => (0, eval)(src)(document.querySelector('bx-devices-page').testApi().push(), a), [fn.toString(), arg]);
const settled = (page) => page.waitForFunction(() => { const t = document.querySelector('bx-devices-page')?.testApi?.().push?.(); return t && t.state !== 'loading' && !t.busy; });
const text = async (page, sel) => ((await page.locator(sel).first().textContent()) || '').replace(/\s+/g, ' ').trim();
const texts = async (page, sel) => (await page.locator(sel).allTextContents()).map((s) => s.replace(/\s+/g, ' ').trim());
const shot = async (page, name) => { if (SHOTS) await page.screenshot({ path: join(SHOTS, `${name}.png`), fullPage: true }); };
const sideways = (page) => page.evaluate(() => document.scrollingElement.scrollWidth - innerWidth);

test('an admin, push on: the sentence, the relay, the key, the counts, the phones, the log, the last errors', { skip }, async () => {
  const S = { status: 'status-admin', config: 'config-admin' };
  const { ctx, page, problems } = await open('/xbin/devices', S);
  try {
    await settled(page);
    assert.equal(await text(page, `${SEC} [data-push-status]`), FX['status-admin'].words, 'xbind\'s sentence, verbatim');
    assert.deepEqual(await texts(page, `${SEC} [data-push-admin] > *`), ['relay notif-fwd.xbin.dev', 'key checked 6h ago', '128 sent', '6 failed', '2 held back', '4 retried', 'since Dec 20']);
    assert.equal(await page.locator(`${SEC} [data-push-off]`).count(), 1, 'Turn off… offered');
    assert.equal(await page.locator(`${SEC} [data-push-on]`).count(), 0);
    const phones = await page.evaluate(() => [...document.querySelector('bx-devices-page').shadowRoot.querySelector('bx-push-diag').shadowRoot.querySelectorAll('[data-push-phones] tbody tr')]
      .map((tr) => [tr.dataset.phone, ...[...tr.children].map((td) => [...td.querySelectorAll('.bx-facts > *')].map((e) => e.textContent.trim()).join(' | ') || td.textContent.replace(/\s+/g, ' ').trim())]));
    assert.deepEqual(phones, [
      ['dv_7Qm2', "Ada's iPhone", 'all', '5m', 'Sent to this phone.', '41', '0'],
      ['dv_k9Lx', "Ada's iPad", 'agent, tile.question, inbox', '5m', 'Not delivered: Apple refused it (BadDeviceToken).', '7', '3'],
      ['web-4c1e0b9a', 'web-4c1e0b9a', 'inbox', '2h', 'Not sent to a phone: your phone has to register again (it does when the app next opens). | needs a new handle', '2', '1'],
    ]);
    assert.equal(await page.locator(`${SEC} tr[data-phone="dv_k9Lx"].failed`).count(), 1, 'the failed phone is marked');
    assert.equal(await page.locator(`${SEC} tr[data-phone="dv_7Qm2"].failed`).count(), 0);
    // the log: when, from (tile names from GET /components), xbind's words; the taken-back alert a second element
    const log = await page.evaluate(() => [...document.querySelector('bx-devices-page').shadowRoot.querySelector('bx-push-diag').shadowRoot.querySelectorAll('[data-push-log] tbody tr')]
      .map((tr) => [...tr.children].map((td) => [...td.querySelectorAll('.bx-facts > *')].map((e) => e.textContent.trim()).join(' | ') || td.textContent.trim())));
    assert.deepEqual(log.slice(0, 4), [
      ['5m', 'xbin', "Sent to 1 phone. | Ada's iPad: Not delivered: Apple refused it (BadDeviceToken)."],
      ['30m', 'Leads', 'Sent to 1 phone. | Taken back from your phone: read on the web.'],
      ['1h', 'Your workspace agent', 'On its way to your phone.'],
      ['2h', 'Crawler', 'Not sent to a phone: you muted this tile.'],
    ]);
    assert.equal(await page.locator(`${SEC} [data-push-log] tbody tr`).count(), FX['status-admin'].log.length);
    assert.equal(await text(page, `${SEC} [data-push-log] tr[data-log="pl_0104m"] [data-words]`), 'Not sent to a phone: you muted this tile.', 'an entry without a row: its words');
    assert.equal(await page.locator(`${SEC} [data-push-log] tr[data-log="pl_0104m"]`).getAttribute('data-row'), '');
    const errs = await page.evaluate(() => [...document.querySelector('bx-devices-page').shadowRoot.querySelector('bx-push-diag').shadowRoot.querySelectorAll('[data-push-errors] tbody tr')]
      .map((tr) => [...tr.children].map((td) => td.textContent.trim())));
    assert.deepEqual(errs, FX['config-admin'].errors.map((e, i) => [['5m', '23h', '2d'][i], e.user, { dv_k9Lx: "Ada's iPad", dv_7Qm2: "Ada's iPhone" }[e.deviceId] || e.deviceId, e.words]));
    assert.ok(S.calls.includes('GET /push/config'), 'an admin reads the config');
    assert.ok(!S.calls.includes('GET /whoami'), 'xbind\'s status said admin: no whoami');
    assert.equal(await page.locator('bx-devices-page li[data-device]').count(), 2, 'the page\'s own devices are still there');
    await shot(page, 'push-admin-dark-1440');
    // one action per row at most: the phone rows and log rows have none
    assert.equal(await page.locator(`${SEC} [data-push-phones] tbody button, ${SEC} [data-push-log] tbody button`).count(), 0);
    assert.deepEqual(problems, []);
  } finally { await ctx.close(); }
});

test('Send a test notification: held in flight it is the one working mark and "Sending…"; then each phone\'s answer, verbatim', { skip }, async () => {
  let release;
  const S = { status: 'status-admin', config: 'config-admin', hold: { '/push/test': new Promise((r) => { release = r; }) } };
  const { ctx, page, problems } = await open('/xbin/devices', S);
  try {
    await settled(page);
    await page.locator(`${SEC} [data-push-test]`).click();
    await page.waitForFunction(() => document.querySelector('bx-devices-page').testApi().push().busy === 'test');
    assert.equal(await text(page, `${SEC} [data-push-test]`), 'Sending…');
    assert.equal(await page.locator(`${SEC} [data-push-test]`).isDisabled(), true);
    assert.equal(await page.locator(`${SEC} section.bx-working`).count(), 1, 'the section wears the working mark');
    assert.equal(await page.locator(`${SEC} .bx-working`).count(), 1, 'one working mark');
    const calls = S.calls.length;
    release();
    await settled(page);
    assert.equal(await text(page, `${SEC} [data-test-words]`), FX['test-202'].words);
    assert.deepEqual(await page.evaluate(() => [...document.querySelector('bx-devices-page').shadowRoot.querySelector('bx-push-diag').shadowRoot.querySelectorAll('[data-test-results] li')]
      .map((li) => [li.dataset.testDevice, li.className, ...[...li.querySelectorAll('.bx-facts > *')].map((e) => e.textContent.trim())])), [
      ['dv_7Qm2', 'ok', "Ada's iPhone", 'Sent to this phone.'],
      ['dv_k9Lx', 'bad', "Ada's iPad", 'Not delivered: Apple refused it (BadDeviceToken).'],
    ]);
    assert.ok(S.calls.slice(calls).includes('GET /push/status'), 'the status is read again after the test');
    assert.equal(S.calls.filter((c) => c.startsWith('POST /push/test')).length, 1);
    assert.equal(S.calls.find((c) => c.startsWith('POST /push/test')), 'POST /push/test {}');
    assert.equal(await page.locator(`${SEC} .bx-working`).count(), 0, 'the mark goes with the work');
    await shot(page, 'push-test-failed-phone-dark-1440');
    // a refusal (no phone registered): its words, nothing else
    S.test = 'test-409-nodevice'; S.testCode = 409;
    await page.locator(`${SEC} [data-push-test]`).click();
    await settled(page);
    assert.equal(await text(page, `${SEC} [data-test-words]`), FX['test-409-nodevice'].error, 'its code isn\'t the status\'s why: the refusal\'s own error');
    assert.equal(await page.locator(`${SEC} [data-test-results]`).count(), 0);
    // a phone with no answer within the test's bound: its words, marked as waiting, not as refused
    S.test = 'test-202-pending'; S.testCode = 202;
    await page.locator(`${SEC} [data-push-test]`).click();
    await settled(page);
    assert.deepEqual(await page.evaluate(() => [...document.querySelector('bx-devices-page').shadowRoot.querySelector('bx-push-diag').shadowRoot.querySelectorAll('[data-test-results] li')]
      .map((li) => [li.dataset.result, li.className, li.querySelector('[data-words]').textContent.trim()])), [['ok', 'ok', 'Sent to this phone.'], ['pending', 'wait', 'No answer yet: it may still arrive.']]);
    assert.deepEqual(problems, []);
  } finally { await ctx.close(); }
});

test('an admin, push off: Turn on in one click (PUT {}), the section turns on; Turn off is asked once (DELETE)', { skip }, async () => {
  const S = { status: 'status-off', config: 'config-off' };
  const { ctx, page, problems } = await open('/xbin/devices', S);
  try {
    await settled(page);
    assert.equal(await text(page, `${SEC} [data-push-status]`), FX['status-off'].words);
    assert.deepEqual(await texts(page, `${SEC} [data-push-admin] > *`), ['relay notif-fwd.xbin.dev', '0 sent', '0 failed', 'since Dec 20'], 'the relay Turn on uses; no key checked yet');
    assert.equal(await page.locator(`${SEC} [data-push-off]`).count(), 0);
    await shot(page, 'push-off-dark-1440');
    // a test while off: refused (409 off), said in the status's own sentence
    S.test = 'test-409'; S.testCode = 409;
    await page.locator(`${SEC} [data-push-test]`).click();
    await settled(page);
    assert.equal(await text(page, `${SEC} [data-test-words]`), FX['status-off'].words, 'the 409\'s code is the status\'s why: the status\'s sentence');
    await page.locator(`${SEC} [data-push-on]`).click();
    await page.waitForFunction(() => document.querySelector('bx-devices-page').testApi().push().state === 'on');
    await settled(page);
    assert.ok(S.calls.includes('PUT /push/config {}'), `Turn on is PUT {} (${S.calls})`);
    assert.equal(await page.locator(`${SEC} [data-push-off-yes]`).count(), 0, 'no confirmation for Turn on');
    // Turn off: asked once, Keep on keeps it
    await page.locator(`${SEC} [data-push-off]`).click();
    assert.equal(await push(page, (t) => t.confirming), true);
    await page.locator(`${SEC} [data-push-off-no]`).click();
    assert.equal(S.calls.filter((c) => c.startsWith('DELETE')).length, 0, 'Keep on sends nothing');
    await page.locator(`${SEC} [data-push-off]`).click();
    await page.locator(`${SEC} [data-push-off-yes]`).click();
    await page.waitForFunction(() => document.querySelector('bx-devices-page').testApi().push().state === 'off');
    assert.equal(S.calls.filter((c) => c === 'DELETE /push/config').length, 1);
    assert.deepEqual(problems, []);
  } finally { await ctx.close(); }
});

test('the environment sets the relay: xbind\'s status says admin false; an admin (whoami) still sees the relay, the key\'s error, said so, no button', { skip }, async () => {
  const S = { status: 'status-env', config: 'config-env', admin: true };
  const { ctx, page, problems } = await open('/xbin/devices', S);
  try {
    await settled(page);
    assert.equal(await page.locator(`${SEC} [data-push-on], ${SEC} [data-push-off]`).count(), 0);
    assert.match(await text(page, `${SEC} [data-push-env]`), /XBIN_PUSH_RELAY/);
    assert.equal(await text(page, `${SEC} [data-key]`), FX['config-env'].keyError);
    assert.equal(await page.locator(`${SEC} [data-key].bad`).count(), 1);
    assert.deepEqual(problems, []);
  } finally { await ctx.close(); }
});

test('a person who isn\'t an admin: their phones, test and log; no button, no relay, no errors, no config asked for', { skip }, async () => {
  const S = { status: 'status-person', config: '', devices: { devices: [{ id: 'd_5e1f', name: "Dev's Pixel", platform: 'android', created: NOW - 86400 * 20 }], limit: 1, count: 1 } };
  const { ctx, page, problems } = await open('/xbin/devices', S);
  try {
    await settled(page);
    assert.equal(await page.locator(`${SEC} [data-push-on], ${SEC} [data-push-off], ${SEC} [data-push-admin], ${SEC} [data-push-errors]`).count(), 0);
    assert.ok(!S.calls.some((c) => c.includes('/push/config')), `no config read (${S.calls})`);
    assert.deepEqual(await texts(page, `${SEC} [data-push-phones] tbody tr td:first-child`), ["Dev's Pixel"]);
    assert.deepEqual(await texts(page, `${SEC} [data-push-log] [data-words]`), FX['status-person'].log.map((e) => e.push.words));
    await shot(page, 'push-person-dark-1440');
    S.test = 'test-409'; S.testCode = 409;
    await page.locator(`${SEC} [data-push-test]`).click();
    await settled(page);
    assert.equal(await text(page, `${SEC} [data-test-words]`), FX['test-409'].error, 'the refusal\'s words');
    assert.deepEqual(problems, []);
  } finally { await ctx.close(); }
});

test('/xbin/devices#push (the preferences\' link) opens on the section', { skip }, async () => {
  let answer;
  const S = { status: 'status-off', config: 'config-off', hold: { '/devices': new Promise((r) => { answer = r; }) } };
  const { ctx, page, problems } = await open('/xbin/devices#push', S, { width: 390, height: 844 });
  await page.waitForFunction(() => document.querySelector('bx-devices-page')?.testApi?.().push?.()?.state === 'off');
  answer();
  try {
    // the page's own list answered late, after the section had read its status: the scroll waits for it
    await settled(page);
    await page.waitForFunction(() => document.querySelector('bx-devices-page').testApi().list() !== null);
    await page.evaluate(() => document.querySelector('bx-devices-page').updateComplete.then(() => document.querySelector('bx-devices-page').shadowRoot.querySelector('bx-push-diag').updateComplete));
    const at = await page.locator(`${SEC} section#push`).evaluate((e) => ({ top: Math.round(e.getBoundingClientRect().top), y: Math.round(scrollY), end: document.scrollingElement.scrollHeight - innerHeight }));
    // as high as the page lets it: at the window's top, or the page scrolled to its end
    assert.ok(at.y > 0 && ((at.top >= 0 && at.top < 20) || at.y >= at.end - 1), `the section at the top of the window (${JSON.stringify(at)})`);
    assert.deepEqual(problems, []);
  } finally { await ctx.close(); }
});

test('an xbind without GET /push/status: the section draws nothing, the devices page is as it was', { skip }, async () => {
  const S = { status: '' };
  const { ctx, page, problems } = await open('/xbin/devices', S);
  try {
    await page.waitForFunction(() => document.querySelector('bx-devices-page')?.testApi().push()?.state === 'none');
    assert.equal(await page.locator(`${SEC} section`).count(), 0);
    assert.equal(await page.locator('bx-devices-page li[data-device]').count(), 2);
    assert.deepEqual(problems, []);
  } finally { await ctx.close(); }
});

test('the inbox: a fact only where the push went wrong unexpectedly; none for push off, no phone, muted, quiet, taken back, pushed, pending', { skip }, async () => {
  const S = { status: 'status-admin' };
  const { ctx, page, problems } = await open('/xbin/inbox', S);
  try {
    await page.waitForFunction(() => document.querySelector('bx-inbox')?.testApi().state === 'ready');
    for (const more of await page.locator('bx-inbox [data-more]').all()) await more.click(); // every row of a place drawn
    const drawn = await page.evaluate(() => Object.fromEntries(document.querySelector('bx-inbox').testApi().drawn().map((d) => [d.id, d.trail])));
    const none = Object.fromEntries(['n_0050', 'n_0052', 'n_0053', 'n_0054', 'n_0055', 'n_0058', 'n_0060', 'n_0061', 'n_0062'].map((id) => [id, []]));
    assert.deepEqual(drawn, {
      ...none,
      n_0051: [{ kind: 'failed', text: 'not delivered', title: 'Not delivered: Apple refused it (BadDeviceToken).' }],
      n_0056: [{ kind: 'failed', text: 'not delivered', title: 'Not delivered: the notification relay refused it (rate_limited).' }],
      n_0057: [{ kind: 'none', text: 'not sent to a phone', title: 'Not sent to a phone: too many notifications in a short time.' }],
      n_0059: [{ kind: 'failed', text: 'not delivered', title: 'Not known: xbin restarted before it had an answer.' }],
    });
    const label = await page.locator('bx-inbox .row .open[data-id="n_0051"]').getAttribute('aria-label');
    assert.ok(label.endsWith('. Not delivered: Apple refused it (BadDeviceToken).'), `the words are read with the row: ${label}`);
    await shot(page, 'inbox-trail-dark-1440');
    assert.deepEqual(problems, []);
  } finally { await ctx.close(); }
});

test('the event\'s op push: a row shown without a fact gets it from the sweep, without a reload, and raises no popup', { skip }, async () => {
  const base0 = FX.rows.items.find((r) => r.id === 'n_0055'); // no trail yet
  const S = { status: 'status-admin', rows: { items: [{ ...base0, seq: 150 }], counts: { unread: 1, needs: 0, important: 0, badge: 1 }, seq: 150 } };
  const { ctx, page, problems } = await open('/xbin/inbox', S);
  try {
    await page.waitForFunction(() => document.querySelector('bx-inbox')?.testApi().state === 'ready');
    await page.waitForFunction(() => document.querySelector('bx-inbox').testApi().drawn().some((d) => d.id === 'n_0055'));
    assert.deepEqual(await page.evaluate(() => document.querySelector('bx-inbox').testApi().drawn()[0].trail), [], 'shown, no fact yet');
    assert.ok(S.ws, 'the events socket is open');
    const failed = FX.rows.items.find((r) => r.id === 'n_0051').push;
    S.sweep = { items: [{ ...base0, seq: 151, push: failed }], seq: 151, counts: { unread: 1, needs: 0, important: 0, badge: 1 } };
    const sweeps = S.calls.filter((c) => c.includes('since=')).length;
    S.ws.send(JSON.stringify({ type: 'notifications', data: { op: 'push', ids: ['n_0055'], counts: { unread: 1, needs: 0, important: 0, badge: 1 }, seq: 151 } }));
    await page.waitForFunction(() => (document.querySelector('bx-inbox').testApi().drawn()[0].trail || []).length === 1);
    assert.deepEqual(await page.evaluate(() => document.querySelector('bx-inbox').testApi().drawn()[0].trail), [{ kind: 'failed', text: 'not delivered', title: failed.words }]);
    assert.equal(S.calls.filter((c) => c.includes('since=150')).length, 1, `one sweep from the seq held (${S.calls.slice(sweeps)})`);
    assert.equal(S.calls.filter((c) => c.startsWith('GET /notifications?view=inbox')).length, 1, 'no reload of the list');
    assert.equal(await page.evaluate(() => document.querySelector('bx-inbox').testApi().counts.unread), 1);
    assert.deepEqual(problems, []);
  } finally { await ctx.close(); }
});

test('the inbox preferences: the phone notifications row in every state — xbind\'s words, Turn on for an admin, a test with each phone\'s answer, Phones and log (D396)', { skip }, async () => {
  const P = 'bx-inbox-prefs';
  const row = (page) => page.evaluate(() => {
    const r = document.querySelector('bx-inbox-prefs').shadowRoot.querySelector('[data-setting="push"]');
    return r && { state: r.dataset.push, words: r.querySelector('[data-push-words]')?.textContent.replace(/\s+/g, ' ').trim(), off: !!r.querySelector('[data-push-off]'),
      warn: !!r.querySelector('[data-push-words].warn bx-icon[name="warning"]'), buttons: [...r.querySelectorAll('.bxs-ctl button, .bxs-ctl a')].map((b) => b.textContent.trim()),
      link: r.querySelector('[data-push-link]')?.getAttribute('href') };
  });
  const ready = (page) => page.waitForFunction(() => document.querySelector('bx-inbox-prefs')?.testApi().prefs)
    .then(() => page.evaluate(() => document.querySelector('bx-inbox-prefs').testApi().whenPush()));
  // every state: the words verbatim, the warning only while off, the buttons for who may, the way to the page always
  for (const [status, want] of [
    ['status-off', { state: 'off', off: true, warn: true, buttons: ['Turn on', 'Phones and log'] }],
    ['status-person-off', { state: 'off', off: true, warn: true, buttons: ['Phones and log'] }],
    ['status-person-none', { state: 'on', off: false, warn: false, buttons: ['Phones and log'] }],
    ['status-admin', { state: 'on', off: false, warn: false, buttons: ['Send a test notification', 'Phones and log'] }],
    ['status-env', { state: 'on', off: false, warn: false, buttons: ['Send a test notification', 'Phones and log'] }],
  ]) {
    const S = { status };
    const { ctx, page, problems } = await open('/prefs.html', S);
    try {
      await ready(page);
      assert.deepEqual(await row(page), { ...want, words: FX[status].words, link: '/xbin/devices#push' }, status);
      assert.equal(await page.evaluate(() => document.querySelector('bx-inbox-prefs').testApi().pushWords), FX[status].words);
      assert.ok(await page.evaluate(() => document.querySelector('bx-inbox-prefs').shadowRoot.querySelector('.bxs-rows').firstElementChild.dataset.setting === 'push'), `${status}: the row comes first`);
      await shot(page, `prefs-${status}-dark-1440`);
      assert.deepEqual(problems, []);
    } finally { await ctx.close(); }
  }
  // no route, or not the person's own session: no row
  for (const S of [{ status: '' }, { status: 'forbidden' }]) {
    const { ctx, page, problems } = await open('/prefs.html', S);
    try {
      await ready(page);
      assert.equal(await row(page), null, S.status || 'no route');
      assert.equal(await page.evaluate(() => document.querySelector('bx-inbox-prefs').testApi().push), null);
      assert.deepEqual(problems, []);
    } finally { await ctx.close(); }
  }
  // Turn on: one click, PUT {}, "Turning on…" while it waits, then the on state read again
  {
    let release;
    const S = { status: 'status-off', hold: { '/push/config': new Promise((r) => { release = r; }) } };
    const { ctx, page, problems } = await open('/prefs.html', S);
    try {
      await ready(page);
      await page.locator(`${P} [data-push-on]`).click();
      await page.waitForFunction(() => document.querySelector('bx-inbox-prefs').testApi().pushBusy === 'on');
      assert.equal(await text(page, `${P} [data-push-on]`), 'Turning on…');
      assert.ok(await page.locator(`${P} [data-push-on]`).isDisabled());
      release();
      await page.waitForFunction(() => document.querySelector('bx-inbox-prefs').testApi().push?.enabled === true);
      assert.deepEqual(S.calls.filter((c) => c.startsWith('PUT') || c.startsWith('DELETE') || c.startsWith('POST')), ['PUT /push/config {}'], 'one PUT {}, no confirmation');
      assert.deepEqual(await row(page), { state: 'on', words: FX['status-admin'].words, off: false, warn: false, buttons: ['Send a test notification', 'Phones and log'], link: '/xbin/devices#push' });
      assert.equal(S.calls.filter((c) => c === 'GET /push/status').length, 2, 'the status read again');
      assert.deepEqual(problems, []);
    } finally { await ctx.close(); }
  }
  // a refusal: its error in the section's message line, the row as it was
  {
    const S = { status: 'status-off', putFail: [409, { error: KEY_GONE }] };
    const { ctx, page, problems } = await open('/prefs.html', S);
    try {
      await ready(page);
      await page.locator(`${P} [data-push-on]`).click();
      await page.waitForFunction(() => document.querySelector('bx-inbox-prefs').testApi().message);
      assert.equal(await text(page, `${P} .bxs-msg.bad[data-msg]`), KEY_GONE);
      assert.equal((await row(page)).state, 'off');
      assert.deepEqual(problems, []);
    } finally { await ctx.close(); }
  }
  // Send a test notification: each phone's answer under the row, by its sign-in device's name, verbatim; a 409's words
  for (const [name, S0, want] of [
    ['202', {}, { words: FX['test-202'].words, results: [['dv_7Qm2', 'ok', "Ada's iPhone", 'Sent to this phone.'], ['dv_k9Lx', 'bad', "Ada's iPad", 'Not delivered: Apple refused it (BadDeviceToken).']] }],
    ['409', { testCode: 409, test: 'test-409' }, { words: FX['test-409'].error, results: [] }],
  ]) {
    const S = { status: 'status-admin', ...S0 };
    const { ctx, page, problems } = await open('/prefs.html', S);
    try {
      await ready(page);
      await page.locator(`${P} [data-push-test]`).click();
      await page.waitForFunction(() => { const t = document.querySelector('bx-inbox-prefs').testApi(); return t.test() && !t.pushBusy; });
      assert.equal(await text(page, `${P} [data-test-words]`), want.words, `${name}: the test's words`);
      const got = await page.evaluate(() => [...document.querySelector('bx-inbox-prefs').shadowRoot.querySelectorAll('[data-test-results] li')]
        .map((li) => [li.dataset.testDevice, li.className, li.querySelector('.nm').textContent.trim(), li.querySelector('[data-words]').textContent.trim()]));
      assert.deepEqual(got, want.results, `${name}: each phone's answer`);
      assert.equal(await page.locator(`${P} [data-test-words].bad`).count(), name === '409' ? 1 : 0);
      if (name === '202') await shot(page, 'prefs-tested-dark-1440');
      assert.deepEqual(problems, []);
    } finally { await ctx.close(); }
  }
});

test('390 px and both themes: no sideways scroll; the review set', { skip }, async () => {
  const dev = { devices: [{ id: 'd_5e1f', name: "Dev's Pixel", platform: 'android', created: NOW - 86400 * 20 }], limit: 1, count: 1 };
  const sets = [['admin', { status: 'status-admin', config: 'config-admin' }], ['off', { status: 'status-off', config: 'config-off' }], ['person', { status: 'status-person', config: '', devices: dev }],
    ['env', { status: 'status-env', config: 'config-env', admin: true }]];
  for (const scheme of ['dark', 'light']) {
    for (const width of [390, 1440]) {
      for (const [name, S0] of sets) {
        const S = { ...S0 };
        const { ctx, page, problems } = await open('/xbin/devices', S, { width, scheme, height: width < 600 ? 844 : 1000 });
        try {
          await settled(page);
          if (name === 'admin') { await page.locator(`${SEC} [data-push-test]`).click(); await settled(page); }
          assert.ok(await sideways(page) <= 0, `${name} ${scheme} ${width}: no sideways scroll (${await sideways(page)} px)`);
          await shot(page, `push-${name === 'admin' ? 'admin-tested' : name}-${scheme}-${width}`);
          if (name === 'admin') {
            await page.locator(`${SEC} [data-push-log]`).scrollIntoViewIfNeeded();
            if (SHOTS) await page.locator(`${SEC} [data-push-log]`).screenshot({ path: join(SHOTS, `push-log-${scheme}-${width}.png`) });
          }
          assert.deepEqual(problems, []);
        } finally { await ctx.close(); }
      }
      const { ctx, page, problems } = await open('/xbin/inbox', { status: 'status-admin' }, { width, scheme, height: width < 600 ? 844 : 900 });
      try {
        await page.waitForFunction(() => document.querySelector('bx-inbox')?.testApi().state === 'ready');
        assert.ok(await sideways(page) <= 0, `inbox ${scheme} ${width}: no sideways scroll`);
        await shot(page, `inbox-trail-${scheme}-${width}`);
        assert.deepEqual(problems, []);
      } finally { await ctx.close(); }
    }
  }
});
