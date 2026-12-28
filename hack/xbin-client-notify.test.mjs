// hack/xbin-client-notify.test.mjs — how a tile's page notifies the person
// using it (web/xbin-client.js, D438; docs/elements.md §Status &
// notifications), run by `make js-test`: the level and the key each word
// sends, that nobody is named (xbind knows whose page it is), a Blob as a
// picture, the answer given back and a refusal thrown.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

// a fresh instance in a stub document, as hack/xbin-client-partition.test.mjs loads one
const src = readFileSync(new URL('../web/xbin-client.js', import.meta.url), 'utf8')
  .replace("'/vendor/bx-theme.js'", JSON.stringify(new URL('../web/bx-theme.js', import.meta.url).href));
async function load(answer) {
  const calls = [];
  const metas = { 'xbin-component': 'apps/mail', 'xbin-frame-token': 'T' };
  globalThis.WebSocket = class { };
  globalThis.location = new URL('https://ws.example/c/apps/mail/');
  globalThis.window = globalThis;
  globalThis.parent = globalThis;
  globalThis.document = {
    querySelector: (sel) => { const name = /meta\[name="([^"]+)"\]/.exec(sel)?.[1]; return name in metas ? { content: metas[name] } : null; },
    addEventListener() {},
  };
  globalThis.fetch = async (url, init) => { calls.push([String(url), init.method, JSON.parse(init.body)]); return answer(); };
  delete globalThis.xbin;
  const realInterval = globalThis.setInterval;
  globalThis.setInterval = () => 0; // the token refresher would hold the test open
  try {
    await import(`data:text/javascript,${encodeURIComponent(`${src}\n// notify ${Math.random()}`)}`);
  } finally {
    globalThis.setInterval = realInterval;
  }
  return { xbin: globalThis.xbin, calls };
}

test('the four words', async () => {
  const { xbin, calls } = await load(() => new Response('{"ok":true,"id":"n_1","hint":"names no place to act"}', { status: 202 }));
  assert.deepEqual(await xbin.notifyFinished('Your export is ready', { body: '4 MB', link: '#exports/9' }), { ok: true, id: 'n_1', hint: 'names no place to act' });
  await xbin.notifyNeeds('approval-17', 'Approve v2.3?', { link: '#a/17', actions: [{ id: 'no', label: 'Reject', call: { path: 'a/17/no' } }] });
  await xbin.notifyKnow('Your card was declined');
  await xbin.notifyDone('approval-17');
  assert.deepEqual(calls, [
    ['/api/xbin/notify', 'POST', { title: 'Your export is ready', body: '4 MB', link: '#exports/9', level: 'quiet' }],
    ['/api/xbin/notify', 'POST', { title: 'Approve v2.3?', link: '#a/17', actions: [{ id: 'no', label: 'Reject', call: { path: 'a/17/no' } }], level: 'important', needs: true, collapseId: 'approval-17' }],
    ['/api/xbin/notify', 'POST', { title: 'Your card was declined', level: 'normal' }],
    ['/api/xbin/notify/resolve', 'POST', { ref: 'approval-17' }],
  ]);
  await assert.rejects(xbin.notifyNeeds('', 'Approve?'), /notifyDone names the key/);
  assert.equal(calls.length, 4, 'nothing sent without a key');
});

test('a picture and whom it shows', async () => {
  const { xbin, calls } = await load(() => new Response('{"ok":true}', { status: 202 }));
  const bytes = Uint8Array.from({ length: 70000 }, (_, i) => i & 255);
  await xbin.notifyKnow('Ann: lunch?', { picture: new Blob([bytes], { type: 'image/png' }), person: { name: 'Ann' } });
  await xbin.notifyKnow('Ann: lunch?', { picture: 'faces/ann' });
  assert.deepEqual(calls[0][2].person, { name: 'Ann' });
  const [head, data] = calls[0][2].picture.split(',');
  assert.equal(head, 'data:image/png;base64');
  assert.deepEqual(new Uint8Array(Buffer.from(data, 'base64')), bytes);
  assert.equal(calls[1][2].picture, 'faces/ann');
});

test('a refusal is thrown with xbind\'s words', async () => {
  const { xbin } = await load(() => new Response('{"error":"past the bound"}', { status: 429 }));
  await assert.rejects(xbin.notifyFinished('x'), /429 .*past the bound/);
});
