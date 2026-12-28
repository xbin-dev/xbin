// hack/xbin-client-renew.test.mjs — a page keeps its token alive
// (web/xbin-client.js): a renewal every ten minutes of a token that lives
// fifteen, one that failed tried again each minute while the token lives,
// what ends it said once. The real module over a stub document, on a clock of
// the test's; xbind's side of it: internal/server/frametoken_level_test.go.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const web = new URL('../web/', import.meta.url);
const src = readFileSync(new URL('xbin-client.js', web), 'utf8').replace("'/vendor/bx-theme.js'", JSON.stringify(new URL('bx-theme.js', web).href));
let n = 0;

// page(server) runs a page for 40 minutes; server(minute) → 'ok', a status, or 'away' (no network).
// → { calls: what xbin.fetch answered at each minute, asked: when a renewal was asked for, said: the console's lines }
async function page(server) {
  const real = { setInterval, clearTimeout, setTimeout, now: Date.now, warn: console.warn, fetch: globalThis.fetch };
  let now = 0;
  const timers = new Map(), asked = [], said = [], calls = {}, lives = { T0: 15 };
  let id = 0;
  const at = (f, ms, every) => { timers.set(++id, { f, due: now + ms / 60000, every: every ? ms / 60000 : 0 }); return id; };
  const answer = (status, body) => ({ ok: status < 300, status, headers: new Headers(), json: async () => body });
  globalThis.WebSocket = class { };
  globalThis.location = new URL('https://ws.example/c/apps/a/');
  globalThis.window = globalThis; globalThis.parent = globalThis;
  const metas = { 'xbin-component': 'apps/a', 'xbin-frame-token': 'T0', 'xbin-sandbox': 'allow-scripts allow-popups' };
  globalThis.document = { querySelector: (s) => { const k = /meta\[name="([^"]+)"\]/.exec(s)?.[1]; return k in metas ? { content: metas[k] } : null; },
    addEventListener() { }, documentElement: { dataset: {}, getAttribute() { }, setAttribute() { } } };
  globalThis.fetch = async (url, o = {}) => {
    const t = new Headers(o.headers).get('X-XBin-Frame-Token'), renews = String(url).startsWith('/api/xbin/frame-token');
    if (renews) asked.push(now);
    const s = renews ? server(now) : 'ok';
    if (s === 'away') throw new TypeError('fetch failed');
    if (!(lives[t] >= now)) return answer(401, { error: 'unauthorized' });
    if (s !== 'ok') return answer(s, { error: 'your access to apps/a ended' });
    if (!renews) return answer(200, {});
    lives[`T${now}`] = now + 15;
    return answer(200, { token: `T${now}` });
  };
  try {
    globalThis.setInterval = (f, ms) => at(f, ms, true);
    globalThis.setTimeout = (f, ms) => at(f, ms, false);
    globalThis.clearTimeout = (i) => timers.delete(i);
    Date.now = () => now * 60000;
    console.warn = (m) => said.push(m);
    await import(`data:text/javascript,${encodeURIComponent(`${src}\n// ${++n}`)}`);
    for (now = 1; now <= 40; now++) {
      for (const [i, t] of [...timers]) {
        if (t.due > now) continue;
        if (t.every) t.due += t.every; else timers.delete(i);
        await t.f();
      }
      calls[now] = (await globalThis.xbin.fetch('/api/xbin/prefs/layout', { method: 'PUT' })).status;
    }
  } finally {
    Object.assign(globalThis, { setInterval: real.setInterval, setTimeout: real.setTimeout, clearTimeout: real.clearTimeout, fetch: real.fetch });
    Date.now = real.now; console.warn = real.warn;
  }
  return { calls, asked, said };
}

const allOK = (calls) => Object.values(calls).every((s) => s === 200);

test('a page in use: a renewal every ten minutes, no call fails', async () => {
  const p = await page(() => 'ok');
  assert.deepEqual(p.asked, [10, 20, 30, 40]);
  assert.ok(allOK(p.calls));
  assert.deepEqual(p.said, []);
});

test('the network away, or the right gone, for three minutes: tried again each minute, and it goes on', async () => {
  for (const s of ['away', 403]) {
    const p = await page((m) => (m >= 9 && m < 12 ? s : 'ok'));
    assert.deepEqual(p.asked.slice(0, 4), [10, 11, 12, 20], String(s));
    assert.ok(allOK(p.calls), String(s));
    assert.equal(p.said.length, s === 403 ? 1 : 0, 'said once, and a lost network is nobody\'s news');
  }
});

test('the right gone for good: what it holds ends, and it is said once, with why', async () => {
  const p = await page((m) => (m >= 5 ? 403 : 'ok'));
  assert.equal(p.calls[15], 200);
  assert.equal(p.calls[16], 401);
  assert.equal(p.said.length, 1);
  assert.match(p.said[0], /apps\/a: this page's token isn't renewed — your access to apps\/a ended/);
  assert.deepEqual(p.asked.filter((m) => m > 16), [20, 30, 40], 'a dead token isn\'t tried every minute');
});
