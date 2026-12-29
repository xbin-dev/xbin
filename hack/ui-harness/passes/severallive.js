// hack/ui-harness/passes/severallive.js — what a page shows once a session's
// tiles went live together (D441), over real backends and the scripted agent:
//
//   - one of two tiles doesn't start: the list behind "2 tiles", its chip and
//     the tile's own card say failed while the turn ends and after it, and the
//     list says so to a page that is loaded later; mended, all of it is live
//   - a page whose event socket was closed while a tile reloaded: once it is
//     back that tile's page loads again, once, and no other's does; a socket
//     that was only away for a moment reloads nothing
//     (docs/protocol/events.md, "Missed reloads")
const { URL, OUT, THEME, login, closeCtx, settle, sleep, fr, waitFor, waitSel, openShell, usePersonalScreen, openTile, checker } = require('../lib');

const enc = encodeURIComponent;
const [A, B] = ['golive/counter', 'golive/report'];
const SERVER = (word) => `const http = require('http');
http.createServer((q, r) => r.end('${word}')).listen(process.env.XBIN_SOCKET);
`;

async function severalLive(browser) {
  const { check, skip, done } = checker('several-live');
  if (process.env.HARNESS_ISOLATE === '1') { skip('the scripted agent (XBIN_AGENT_FAKE, a host path) can\'t start inside a tile\'s sandbox under HARNESS_ISOLATE=1: run it unisolated'); return done(); }
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 1000 } });
  const errs = []; page.on('pageerror', (e) => errs.push(e.message));
  const api = async (m, p, data) => { const r = await ctx.request.fetch(`${URL}/api/xbin${p}`, { method: m, ...(data ? { data } : {}) }); return { ok: r.ok(), status: r.status(), body: await r.json().catch(() => null) }; };
  const until = async (fn, label, ms = 30000) => { const t = Date.now(); for (;;) { const v = await fn(); if (v) return v; if (Date.now() - t > ms) throw new Error(`waited for ${label}`); await sleep(60); } };
  const serves = async (tile, word) => (await ctx.request.get(`${URL}/api/${tile}/`)).text().then((s) => s === word).catch(() => false);
  let sid = '';
  try {
    // ---- two tiles with a backend each, made by the agent ----
    for (const t of [A, B]) { const r = await api('POST', '/create', { path: t, owner: 'org:devs', runtime: 'node', title: t.split('/')[1] }); if (!r.ok) throw new Error(`create ${t}: ${r.status} ${JSON.stringify(r.body)}`); }
    const s = await api('POST', '/term/sessions', { cwd: A, tiles: [A, B], kind: 'agent', provider: 'fake', mode: 'yolo' });
    if (!s.ok) throw new Error(`a session on both: ${s.status} ${JSON.stringify(s.body)}`);
    sid = s.body.id;
    const turn = async () => (await api('GET', `/term/sessions/${enc(sid)}/events?since=0&limit=5000`)).body.events.filter((e) => e.type === 'turn.end').length;
    const write = (tile, rel, body) => `printf %s '${Buffer.from(body).toString('base64')}' | base64 -d > "$XBIN_WORKSPACE/${tile}/${rel}"`;
    // one turn that writes files, ended (turns: with the one xbind starts when something failed)
    const work = async (files, turns = 1) => {
      const was = await turn();
      await until(async () => (await api('POST', `/term/sessions/${enc(sid)}/prompt`, { text: `fakeacp-steps: ${files.map((f) => write(...f)).join('; ')}` })).ok, 'the prompt to be taken');
      await until(async () => (await turn()) >= was + turns, `${turns} turn(s) to end`);
    };
    const HTML = (n) => `<!doctype html><title>x</title><p id="n">${n}</p>`;
    await work([[A, 'backend/server.js', SERVER('v1')], [B, 'backend/server.js', SERVER('v1')], [A, 'index.html', HTML(1)], [B, 'index.html', HTML(1)]]);
    await until(async () => (await serves(A, 'v1')) && (await serves(B, 'v1')), 'both to run');

    // every event socket of the page: closed, and kept closed, while away
    const socks = new Set(); let away = false, opened = 0;
    await page.routeWebSocket(/\/ws\/events/, (ws) => {
      if (away) { ws.close(); return; }
      if (/reloads=/.test(ws.url())) opened++;
      socks.add(ws); ws.connectToServer();
    });
    const loads = { [A]: 0, [B]: 0 }; page.on('request', (r) => { const m = /\/c\/(golive\/\w+)\/(\?|$)/.exec(r.url()); if (m && r.isNavigationRequest()) loads[m[1]]++; });
    await openShell(page); await usePersonalScreen(page);
    for (const t of [A, B]) await openTile(page, t);
    const SEL = `bx-frame[src="${A}"] .pop bx-agent[session="${sid}"] bx-session-tiles`;
    const show = async () => { await fr(page, A, (f, t, id) => { f.open({ session: id }); }, sid); await waitSel(page, `${SEL} .chip`); };
    const says = async () => {
      const c = page.locator(SEL); if (!(await c.evaluate((e) => e.testApi().open))) await c.locator('.chip').click();
      await until(() => c.evaluate((e) => e.testApi().rows.length === 2), 'its list'); await settle(page);
      return { list: (await c.evaluate((e) => e.testApi().rows)).map((r) => r.word).join(' '), chip: (await c.locator('.chip.failed').count()) ? 'failed' : '',
        cards: (await Promise.all([A, B].map(async (t) => ((await page.locator(`.card[data-path="${t}"] bx-frame pre.overlay`).allInnerTexts()).join('').match(/build failed/i) ? 'failed' : 'page')))).join(' ') };
    };
    const reads = async (want, label, wait = 8000) => { let got = {}; const good = () => Object.keys(want).every((k) => got[k] === want[k]); await until(async () => { got = await says(); return good() || !wait; }, label, wait || 8000).catch(() => {}); check(good(), `${label} (${JSON.stringify(got)})`); };
    await show();

    // ---- one of the two doesn't start ----
    await work([[A, 'backend/server.js', SERVER('v2')], [B, 'backend/server.js', 'throw new Error("no table");\n']], 2);
    await until(() => serves(A, 'v2'), 'the other to go live');
    // xbind's message comes after all that was said of the builds, over the same socket: read once then, since the start is tried again after 10 s
    await until(() => fr(page, A, (f) => f.agent()?.blocks.some((b) => /no table/.test(b.text || ''))), 'xbind\'s message on the page');
    check(await serves(B, 'v1'), 'the one that failed goes on with its version from before');
    await reads({ list: 'live failed', chip: 'failed', cards: 'page failed' }, 'after the turn its list, the chip and its own card say so', 0);
    await page.screenshot({ path: `${OUT}/several-live-failed-${THEME}.png` });
    await until(async () => JSON.stringify((await api('GET', '/prefs/layout')).body || '').includes(A), 'the shell to save that they are open'); // (it does a moment after the last change: a page loaded before that has none of them)
    await page.reload(); await waitFor(page, (t) => !!t && t.screens.length > 0, null, { timeout: 15000, label: 'the shell' }); await show();
    await reads({ list: 'live failed', chip: 'failed' }, 'a page that is loaded later is told too');
    loads[B] = 0;
    await work([[B, 'backend/server.js', SERVER('v2')]]); await until(() => serves(B, 'v2'), 'it to run again');
    await until(() => loads[B] > 0, 'its page to load again'); // (a moment after its version, and counted below it would be one too many)
    await reads({ list: 'live live', chip: '', cards: 'page page' }, 'mended, all of it is live');

    // ---- its socket is closed while one of them reloads ----
    const drop = async (during) => {
      away = true; const n = opened; for (const w of socks) w.close(); socks.clear();
      loads[A] = loads[B] = 0; await during(); away = false;
      await until(() => opened > n, 'the page\'s socket to be back'); await sleep(700); await settle(page);
      return `${loads[A]} ${loads[B]}`;
    };
    const shown = (t) => page.frameLocator(`bx-frame[src="${t}"] iframe`).locator('#n').innerText().catch(() => '');
    let got = await drop(() => work([[B, 'index.html', HTML(2)], [B, 'backend/server.js', SERVER('v3')]]));
    await until(() => serves(B, 'v3'), 'its new version');
    check(got === '0 1' && (await shown(B)) === '2', `what reloaded while its socket was closed loads again once it is back, once, and no other tile does (loads: ${got}; shown: ${await shown(B)})`);
    got = await drop(async () => {});
    check(got === '0 0', `a socket that was away while nothing changed reloads nothing (${got})`);
    check(!errs.length, `no page error (${errs.slice(0, 2)})`);
  } finally {
    if (sid) await api('DELETE', `/term/sessions/${enc(sid)}`).catch(() => {});
    await closeCtx(ctx, page);
  }
  return done();
}

module.exports = { severalLive };
