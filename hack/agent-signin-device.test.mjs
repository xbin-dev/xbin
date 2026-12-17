// hack/agent-signin-device.test.mjs — the device-code sign-in on a session's
// card (web/agent-signin-device.js; Codex's "Sign in with ChatGPT"), run by
// `make js-test`: the page is a link only when it is the provider's own,
// exactly (as sdk/acp DevicePage decides it), the code is read only when it
// is one, the calls go to the session's own route, the words carry no "·",
// and the app's vectors (device-words.json) are this module's output.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const W = (await import('../native/tools/device-words.mjs')).default; // (installs the /vendor hooks and lit's globals)
const D = await import('../web/agent-signin-device.js');

const codex = { page: 'https://auth.openai.com/codex/device', ttl: 900, warn: 'w', enable: 'e' };

test('a page is a link only when it is the provider\'s own, exactly', () => {
  const links = W.pages.filter((p) => p.link).map((p) => p.url);
  assert.deepEqual(links, ['https://auth.openai.com/codex/device']);
  assert.equal(D.devicePage(null, codex.page), false);
  assert.equal(D.devicePage({ page: '' }, ''), false);
  assert.equal(D.devicePage({ page: 'http://auth.openai.com/codex/device' }, 'http://auth.openai.com/codex/device'), false, 'a catalog page that is not https is no link either');
  assert.equal(D.deviceLink(codex, { url: codex.page, link: false }), false, 'xbind said no');
  assert.equal(D.deviceLink(codex, { url: 'https://evil.example/codex/device', link: true }), false, 'xbind said yes to another page: the card checks again');
  assert.equal(D.deviceLink(codex, { url: codex.page, link: true }), true);
});

test('the code is read from the adapter\'s words only when it is one', () => {
  assert.equal(D.deviceCodeOf('Sign in to ChatGPT and enter this code: ABCD-12345'), 'ABCD-12345');
  for (const m of ['Sign in to ChatGPT and enter this code: ', 'code: <img src=x>', 'code: ABC', 'no colon', null, 'x: ' + 'A'.repeat(25)]) assert.equal(D.deviceCodeOf(m), '', m);
});

test('the calls go to the session\'s own route', async () => {
  const seen = [];
  const api = D.deviceApi('s/1', async (url, o) => { seen.push(`${o.method} ${url}`); return { ok: true, json: async () => ({ state: 'waiting' }) }; });
  assert.deepEqual(await api.start(), { state: 'waiting' });
  await api.state();
  await api.cancel();
  assert.deepEqual(seen, ['POST /api/xbin/term/sessions/s%2F1/signin/device', 'GET /api/xbin/term/sessions/s%2F1/signin/device', 'DELETE /api/xbin/term/sessions/s%2F1/signin/device']);
  const bad = D.deviceApi('x', async () => ({ ok: false, status: 403, json: async () => ({ error: 'only the session\'s own person' }) }));
  await assert.rejects(bad.start(), (e) => e.status === 403 && /own person/.test(e.message));
});

test('the words: no middot, the lifetime in minutes, the unrecognised page named', () => {
  const all = JSON.stringify(W);
  assert.ok(!all.includes('·'));
  assert.equal(D.DEVICE.lifetime(900), 'The code works for 15 minutes.');
  assert.match(D.DEVICE.notRecognised(codex.page), /auth\.openai\.com\/codex\/device/);
});

test('the app\'s vectors are this module\'s output (node native/tools/device-words.mjs > …/device-words.json)', () => {
  const file = new URL('../native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/device-words.json', import.meta.url);
  assert.deepEqual(JSON.parse(readFileSync(file, 'utf8')), JSON.parse(JSON.stringify(W)));
});
