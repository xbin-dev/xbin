// hack/ui-harness/passes/cachehints.js — D299: what a second load of the
// workspace costs. One browser context loads the shell twice, its network
// read over CDP (status, served from the cache, bytes on the wire):
//   1. the second load fetches no /c/shell/*.js or /vendor/* body: each is a
//      304 or the cache's (the fonts' immutable URLs); the bytes on the wire
//      of both loads are printed — by /c/shell/, /vendor/ and the rest — and
//      written to out/cache-hints-bytes.json;
//   2. one shell file changed on disk (a comment appended): the next load
//      fetches exactly that file, 200, with the new bytes, and nothing else
//      of the shell; the file is put back byte for byte.
//   3. D303: the first load's modules came compressed — every /c/shell/ and
//      /vendor/ script or sheet of a kilobyte or more is Content-Encoding:
//      gzip, and the load's bytes on the wire are under half of what they
//      decode to. With MEASURE_SLOW=1 it also times a cold and a
//      second load at 1 Mbps (40 ms), compressed and — the browser made to
//      ask for identity — not, and prints the four (a measurement: no check).
// The first load starts cold, and says so: none of its document's modules is
// a 304. It runs in a browser context of its own, signed in with the sign-in
// context's cookies: its HTTP cache and its renderer's memory cache start
// empty, and nothing the sign-in page still has out — what the shell imports
// late (dynamic import(): its inbox chrome, the agent's and the first-run's
// words…) — can reach them, whatever that is. (It used to clear the sign-in
// context's cache: answers the page was still waiting for landed after the
// clear — in the HTTP cache, or only in the renderer's memory cache, which
// then revalidates past the HTTP cache: Chrome keeps nothing of a request the
// renderer conditionalized itself — and a later load fetched the file whole.
// 2026-12-19: the second load fetched inbox-client.js and inbox-model.js, both
// asked for by the sign-in page 11 ms before the first load's navigation.)
// CACHEHINTS_HOLD=1 forces that order: the sign-in page's two inbox modules
// are held until the loads' context exists, then land in their page.
// Step 2 needs the workspace's own shell served: run.sh's default xbind
// overlays the source tree's (--dev-overlay), so there it SKIPs, said so,
// and the fixture instance (HARNESS_NO_OVERLAY=1) runs it. Live reload of a
// tile's edited file is the livereload pass's (HARNESS_ISOLATE=1).
const path = require('path');
const { URL, fs, log, login, closeCtx, openShell, settle, checker } = require('../lib');

const WS = process.env.WS || '';
const CHANGED = 'zorder.js'; // a leaf of the shell's module graph

const kind = (u) => {
  const p = new globalThis.URL(u).pathname;
  if (p.startsWith('/c/shell/')) return 'shell';
  if (p.startsWith('/vendor/')) return 'vendor';
  return 'other';
};

// netlog(cdp): every response the page's target sees, until the next reset
function netlog(cdp) {
  let rows = new Map();
  const row = (id) => { if (!rows.has(id)) rows.set(id, { id, url: '', status: 0, cached: false, bytes: 0, decoded: 0, enc: '', done: false, type: '', loader: '', inm: false }); return rows.get(id); };
  // the document it belongs to (a load's own rows: its document's loaderId), and whether it went out conditional
  cdp.on('Network.requestWillBeSent', (e) => { const r = row(e.requestId); r.url ||= e.request.url; r.type = e.type || ''; r.loader = e.loaderId || ''; });
  cdp.on('Network.requestWillBeSentExtraInfo', (e) => { row(e.requestId).inm ||= Object.keys(e.headers || {}).some((k) => k.toLowerCase() === 'if-none-match'); });
  cdp.on('Network.responseReceived', (e) => {
    const r = row(e.requestId);
    r.url = e.response.url;
    for (const [k, v] of Object.entries(e.response.headers || {})) if (k.toLowerCase() === 'content-encoding') r.enc = String(v).toLowerCase();
    r.cached ||= !!(e.response.fromDiskCache || e.response.fromPrefetchCache || e.response.fromServiceWorker);
  });
  // the status on the wire: responseReceived reports a revalidated file as
  // the cache's 200; the network's own answer (a 304) is in the extra info
  cdp.on('Network.responseReceivedExtraInfo', (e) => { row(e.requestId).status = e.statusCode; });
  cdp.on('Network.requestServedFromCache', (e) => { row(e.requestId).cached = true; });
  cdp.on('Network.dataReceived', (e) => { row(e.requestId).decoded += e.dataLength; });
  cdp.on('Network.loadingFinished', (e) => { const r = row(e.requestId); r.bytes = e.encodedDataLength; r.done = true; });
  return {
    reset: () => { rows = new Map(); },
    rows: () => [...rows.values()].filter((r) => r.url.startsWith('http')),
  };
}

const sum = (rows) => {
  const out = { shell: 0, vendor: 0, other: 0, total: 0, files: 0 };
  for (const r of rows) { out[kind(r.url)] += r.bytes; out.total += r.bytes; out.files++; }
  return out;
};
const kb = (n) => `${(n / 1024).toFixed(1)} KiB`;
const said = (s) => `${kb(s.total)} on the wire in ${s.files} responses (/c/shell/ ${kb(s.shell)}, /vendor/ ${kb(s.vendor)}, the rest ${kb(s.other)})`;

// a load of the workspace, settled: the shell up and its network quiet
async function load(page, net) {
  net.reset();
  await openShell(page);
  await page.waitForLoadState('load');
  await page.waitForLoadState('networkidle').catch(() => {});
  await settle(page);
  return net.rows();
}

// fetched: the rows of a kind that carried a body over the network: a
// status from the wire other than 304, or — no status from the wire —
// bytes on it. Blink's memory cache answers with neither (a font's
// immutable URL on a reload), the disk cache says so.
const fetched = (rows, k) => rows.filter((r) => kind(r.url) === k && !r.cached && (r.status ? r.status !== 304 : r.bytes > 0));
const named = (r) => `${r.status} ${new globalThis.URL(r.url).pathname}${r.inm ? ' (asked with If-None-Match)' : ''}`;

// kept: the modules of the load's own document (the first document the load
// asked for; a module is asked for once a document) that were revalidated —
// something of them kept from before it
function kept(rows) {
  const doc = rows.find((r) => r.type === 'Document')?.loader;
  return { doc, kept: rows.filter((r) => r.loader === doc && kind(r.url) !== 'other' && /\.js$/.test(new globalThis.URL(r.url).pathname) && (r.status === 304 || r.inm)) };
}

// signIn: login() — with hold, its page's inbox-client.js and inbox-model.js
// held (CDP Fetch at the request stage, which leaves the HTTP cache on) — →
// {ctx, page, cdp, held}
async function signIn(browser, hold) {
  if (!hold) return { ...(await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 800 } })), held: [] };
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 }, deviceScaleFactor: 1 });
  const page = await ctx.newPage();
  const cdp = await ctx.newCDPSession(page);
  await cdp.send('Network.enable');
  const held = [];
  cdp.on('Fetch.requestPaused', (e) => held.push({ id: e.requestId, net: e.networkId }));
  await cdp.send('Fetch.enable', { patterns: ['inbox-client.js', 'inbox-model.js'].map((f) => ({ urlPattern: `*/vendor/${f}`, requestStage: 'Request' })) });
  await page.goto(`${URL}/login`);
  await page.fill('input[name=username]', 'admin');
  await page.fill('input[name=password]', 'admin');
  await Promise.all([page.waitForNavigation(), page.click('button')]);
  for (let i = 0; i < 300 && held.length < 2; i++) await new Promise((r) => setTimeout(r, 50));
  if (held.length < 2) throw new Error(`CACHEHINTS_HOLD: the sign-in page asked for ${held.length} of its two inbox modules`);
  return { ctx, page, cdp, held };
}

// release: the held requests go on and land in their page (their answers, or their failures)
async function release(cdp, held) {
  const ended = new Set();
  const end = (e) => ended.add(e.requestId);
  cdp.on('Network.loadingFinished', end);
  cdp.on('Network.loadingFailed', end);
  const live = [];
  for (const h of held) if (await cdp.send('Fetch.continueRequest', { requestId: h.id }).then(() => true, () => false)) live.push(h.net); // their page gone: nothing to continue
  await cdp.send('Fetch.disable');
  for (let i = 0; i < 200 && live.some((id) => !ended.has(id)); i++) await new Promise((r) => setTimeout(r, 25));
  log(`cacheHints: CACHEHINTS_HOLD: the sign-in page's two inbox modules let go — ${live.filter((id) => ended.has(id)).length} of ${live.length} landed in it`);
}

// measureSlow times the shell's start on a slow link: from the navigation to
// <bx-shell> defined, cold and again, as the browser asks (gzip) and asking
// for identity.
async function measureSlow(page, cdp) {
  const slow = { offline: false, latency: 40, downloadThroughput: 125000, uploadThroughput: 125000 };
  const started = async () => {
    const t0 = Date.now();
    await page.goto(`${URL}/`, { waitUntil: 'commit', timeout: 180000 });
    await page.waitForFunction(() => !!customElements.get('bx-shell'), null, { timeout: 180000 });
    return ((Date.now() - t0) / 1000).toFixed(1);
  };
  for (const [name, headers] of [['gzip', {}], ['identity', { 'Accept-Encoding': 'identity' }]]) {
    await cdp.send('Network.emulateNetworkConditions', { offline: false, latency: 0, downloadThroughput: -1, uploadThroughput: -1 });
    await cdp.send('Network.setExtraHTTPHeaders', { headers });
    await cdp.send('Network.clearBrowserCache');
    await cdp.send('Network.emulateNetworkConditions', slow);
    const cold = await started();
    await page.waitForLoadState('networkidle', { timeout: 180000 }).catch(() => {});
    const again = await started();
    log(`cacheHints: at 1 Mbps (40 ms), ${name}: the shell starts ${cold} s after a cold navigation, ${again} s on the next`);
  }
  await cdp.send('Network.setExtraHTTPHeaders', { headers: {} });
  await cdp.send('Network.emulateNetworkConditions', { offline: false, latency: 0, downloadThroughput: -1, uploadThroughput: -1 });
}

async function cacheHints(browser) {
  const { check, skip, done } = checker('cache-hints');
  const signin = await signIn(browser, !!process.env.CACHEHINTS_HOLD);
  // the loads' own context, signed in: it starts cold (above)
  const ctx = await browser.newContext({ storageState: await signin.ctx.storageState(), viewport: { width: 1280, height: 800 } });
  const page = await ctx.newPage();
  page.on('pageerror', (e) => log('admin: PAGE ERROR', e.message));
  page.on('console', (m) => { if (m.type() === 'error') log('admin: console.error', m.text().slice(0, 200)); });
  const cdp = await ctx.newCDPSession(page);
  await cdp.send('Network.enable');
  const net = netlog(cdp);
  if (signin.held.length) await release(signin.cdp, signin.held);
  await closeCtx(signin.ctx, signin.page);
  const first = await load(page, net);
  const second = await load(page, net);
  const a = sum(first), b = sum(second);
  log(`cacheHints: the first load: ${said(a)}`);
  log(`cacheHints: the second load: ${said(b)}`);
  // the second load's largest answers: what a reload still costs
  const top = second.filter((r) => r.bytes > 0).sort((x, y) => y.bytes - x.bytes).slice(0, 15)
    .map((r) => `${r.status || (r.cached ? 'cache' : '?')} ${kb(r.bytes)} ${new globalThis.URL(r.url).pathname}`);
  const json = JSON.stringify({ first: a, second: b, secondLargest: top }, null, 2) + '\n';
  fs.writeFileSync(path.join(process.env.OUT || path.join(__dirname, '..', 'out'), 'cache-hints-bytes.json'), json);
  if (process.env.B8_SHOTS) { // a batch's collection
    fs.mkdirSync(process.env.B8_SHOTS, { recursive: true });
    fs.writeFileSync(path.join(process.env.B8_SHOTS, `cache-hints-bytes${process.env.HARNESS_NO_OVERLAY ? '-fixture' : ''}.json`), json);
  }
  check(first.some((r) => kind(r.url) === 'shell') && second.some((r) => kind(r.url) === 'shell'), `both loads asked for the shell's modules (${first.filter((r) => kind(r.url) === 'shell').length}, ${second.filter((r) => kind(r.url) === 'shell').length})`);
  check(fetched(first, 'shell').length === first.filter((r) => kind(r.url) === 'shell').length, 'the first load fetched every shell module (cold)');
  const cold = kept(first);
  check(cold.doc && cold.kept.length === 0, `the first load started cold: none of its document's /c/shell/ or /vendor/ modules revalidated (${cold.doc ? cold.kept.map(named).join(', ') || 'none' : 'its document not seen'})`);
  for (const k of ['shell', 'vendor']) {
    const got = fetched(second, k);
    check(got.length === 0, `the second load fetched no ${k === 'shell' ? '/c/shell/' : '/vendor/'} body (${got.map(named).join(', ') || 'all 304 or cached'})`);
  }
  check(b.total < a.total, `the first load: ${said(a)}; the second: ${said(b)}`);

  // D303: what the first load fetched came compressed
  const sheetOrScript = (r) => kind(r.url) !== 'other' && /\.(js|css)$/.test(new globalThis.URL(r.url).pathname);
  const bodies = first.filter((r) => sheetOrScript(r) && !r.cached && r.status === 200 && r.decoded >= 1024);
  const plain = bodies.filter((r) => r.enc !== 'gzip');
  check(bodies.length > 20 && plain.length === 0, `the first load's ${bodies.length} scripts and sheets of 1 KiB or more came gzip (${plain.slice(0, 5).map((r) => `${r.enc || 'plain'} ${new globalThis.URL(r.url).pathname}`).join(', ') || 'all'})`);
  const decoded = first.reduce((n, r) => n + r.decoded, 0);
  check(a.total * 2 < decoded, `the first load: ${kb(a.total)} on the wire for ${kb(decoded)} decoded`);
  if (process.env.MEASURE_SLOW) await measureSlow(page, cdp);

  if (!process.env.HARNESS_NO_OVERLAY) {
    skip('the change step: the harness xbind serves the source tree\'s shell (--dev-overlay); the fixture instance (HARNESS_NO_OVERLAY=1) runs it');
  } else {
    const file = path.join(WS, 'shell', CHANGED);
    const orig = fs.readFileSync(file);
    const mark = `// cacheHints ${Date.now()}`;
    try {
      fs.writeFileSync(file, Buffer.concat([orig, Buffer.from(`\n${mark}\n`)]));
      const third = await load(page, net);
      const shell = fetched(third, 'shell');
      const one = shell.length === 1 && shell[0].url.endsWith(`/c/shell/${CHANGED}`) && shell[0].status === 200;
      let body = '';
      if (one) body = (await cdp.send('Network.getResponseBody', { requestId: shell[0].id }).catch(() => ({ body: '' }))).body;
      check(one && body.includes(mark), `after ${CHANGED} changed on disk: exactly it came back, 200, with the new bytes (${shell.map((r) => `${r.status} ${new globalThis.URL(r.url).pathname}`).join(', ') || 'nothing'}; marker ${body.includes(mark) ? 'there' : 'missing'})`);
      check(fetched(third, 'vendor').length === 0, 'and no /vendor/ body');
      log(`cacheHints: after one change: ${said(sum(third))}`);
    } finally {
      fs.writeFileSync(file, orig);
    }
  }
  await closeCtx(ctx, page);
  done();
}

module.exports = { cacheHints };
