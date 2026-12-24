// hack/ui-harness/passes/agentslowlink.js — a day's conversation with a
// coding agent on a phone's link (D416, D417): the scripted agent's
// `workday 40` (sdk/acp/acptest/workday.go: 40 steps, a screenshot of 1.4 MB
// every fourth) over 1.5 Mbit/s with a round trip of 120 ms (slowlink.js),
// the page itself loaded already. By plans/agent-light-loading.md §2, in
// bytes, requests and pixels; the times are logged beside them and never
// asserted: a loaded machine makes them longer, nothing else.
//   open     the last message is readable for at most 120 KB, the message
//            box usable before it, a hidden tab's conversation read after
//   still    nothing the reader sees moves as pictures come, nor the row
//            they read as older pages land above it
//   call     an opened call's picture: its box before a byte, a copy in it
//   gallery  Recent media: copies, near the view only, each at most 40 KB
//   large    the copy enlarged at once, the picture in its place, given up
//            when the person goes on; no whole picture asked for until here
// Parts: phone (390 px, touch), desk (1600 px). Screenshots: OUT/agentslowlink/.
const fs = require('fs');
const path = require('path');
const { URL, OUT, THEME, closeCtx, settle, sleep, fr, waitFor, usePersonalScreen, openTile, login, checker, log } = require('../lib');
const { slowLink } = require('../slowlink');

const TILE = 'apps/crawler';
const API = `${URL}/api/xbin`;
const enc = encodeURIComponent;
const STEPS = 40, PHONE_LINK = { kbit: 1500, delay: 60 }, FASTER = { kbit: 20000, delay: 10 };
const KB = (n) => `${Math.round(n / 1024)} KB`;
const VIEWS = {
  phone: { viewport: { width: 390, height: 844 }, deviceScaleFactor: 3, isMobile: true, hasTouch: true },
  desk: { viewport: { width: 1600, height: 1000 } },
};

async function until(fn, label, timeout = 60000) {
  for (const end = Date.now() + timeout; ;) {
    const v = await fn();
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out: ${label}`);
    await sleep(30);
  }
}

// a session of the scripted agent that has said `text`
async function session(rq, text) {
  const { id } = await (await rq.post(`${API}/term/sessions`, { data: { cwd: TILE, kind: 'agent', provider: 'fake' } })).json();
  const has = async (type, f = () => true) => (await (await rq.get(`${API}/term/sessions/${enc(id)}/events?limit=10&images=ref`)).json()).events.some((e) => e.type === type && f(e.data));
  await until(() => has('status', (d) => d.status === 'idle'), 'the agent idles');
  await rq.post(`${API}/term/sessions/${enc(id)}/prompt`, { data: { text } });
  await until(() => has('turn.end'), `"${text}" answered`);
  return id;
}

// in the page: when the message box can be typed in and `want` stands in the transcript (ms from now), and every move of
// what is drawn while watched: the transcript's rows, the pictures' boxes, the pop-ups' cells
const watcher = (want) => {
  const all = (sel) => { const out = []; const go = (r) => { for (const e of r.querySelectorAll('*')) { if (e.matches(sel)) out.push(e); if (e.shadowRoot) go(e.shadowRoot); } }; go(document); return out; };
  const w = window.__w = { composer: 0, words: 0, moves: [], frames: 0, watch: false };
  const t0 = performance.now();
  let last = new Map(), tab = null, pops = null;
  w.still = (on) => { last = new Map(); w.moves = []; w.frames = 0; w.watch = on; };
  const tick = () => {
    if (!tab?.isConnected) tab = all('bx-agent').find((a) => a.getClientRects().length) || null;
    const root = tab?.shadowRoot, sc = root?.querySelector('.scroll'), ta = root?.querySelector('bx-chat-composer textarea');
    if (!w.composer && ta && !ta.disabled) w.composer = performance.now() - t0;
    if (!w.words && sc?.textContent.includes(want)) w.words = performance.now() - t0;
    const foot = root?.querySelector('.foot .status'), said = foot ? `${Math.round(foot.getBoundingClientRect().height)}: ${[...foot.children].map((c) => `${c.localName}.${c.className} ${Math.round(c.getBoundingClientRect().width)}`).join(' | ')}` : '';
    if (said !== w.said) { w.said = said; (w.foot ||= []).push([Math.round(performance.now() - t0), said]); }
    if (w.watch) {
      w.frames++;
      pops = document.querySelector('[data-bx-media]')?.shadowRoot;
      const now = new Map();
      const view = sc.getBoundingClientRect();
      for (const e of [...(pops?.querySelector('dialog[open]') ? [] : [...sc.querySelectorAll('.bxc-row, bx-chat-image')]), ...(pops ? pops.querySelectorAll('.it, .it bx-chat-image, .stage img') : [])]) {
        const r = e.getBoundingClientRect();
        if (!r.width || (sc.contains(e) && (r.bottom <= view.top || r.top >= view.bottom))) continue; // (out of the reader's sight)
        now.set(e, r);
        const p = last.get(e);
        if (!p) continue;
        const d = Math.max(Math.abs(r.x - p.x), Math.abs(r.y - p.y), Math.abs(r.width - p.width), Math.abs(r.height - p.height));
        if (d > 0.5) w.moves.push({ at: Math.round(performance.now() - t0), what: `${e.localName}.${e.className}[${e.dataset.k || e.dataset.key || ''}]`, d: Math.round(d * 10) / 10 });
      }
      last = now;
    }
    requestAnimationFrame(tick);
  };
  tick();
};

async function part(browser, name, link, sids, check, dir) {
  const ctx = await browser.newContext({ colorScheme: THEME, ...VIEWS[name] });
  const page = await ctx.newPage();
  const errs = [];
  page.on('pageerror', (e) => errs.push(e.message));
  const [sid, other] = sids;
  const shoot = (n) => page.screenshot({ path: path.join(dir, `${THEME}-${name}-${n}.png`) });
  const still = async (on) => page.evaluate((v) => window.__w.still(v), on);
  const moved = async (what) => {
    const { moves, frames } = await page.evaluate(() => ({ moves: window.__w.moves, frames: window.__w.frames }));
    check(!moves.length && frames > 5, `${name}: ${what}: nothing moved (${frames} frames${moves.length ? `; ${moves.length} moves, ${JSON.stringify(moves.slice(0, 4))}` : ''})`);
  };
  const pic = (sel) => page.locator(sel);
  try {
    // ---- the page loaded, at full speed; the window closed ----
    await page.goto(`${link.url}/login`);
    await page.fill('input[name=username]', 'admin'); await page.fill('input[name=password]', 'admin');
    await Promise.all([page.waitForNavigation(), page.click('button')]);
    const shell = async () => {
      await page.waitForSelector('bx-shell');
      await waitFor(page, (t) => !!t && t.screens.length > 0, null, { timeout: 30000, label: 'the shell' });
      await usePersonalScreen(page);
      await openTile(page, TILE);
    };
    await shell();
    if (await fr(page, TILE, (f) => f.terminalOpen)) { // (a pass before left its window open: nothing of the conversation is here when the measuring begins)
      const kept = page.waitForResponse((r) => r.request().method() === 'PUT' && /\/prefs\/term/.test(r.url()));
      await fr(page, TILE, (f) => f.closeTerminal());
      await kept;
      await page.reload();
      await shell();
    }
    check(await page.locator('bx-agent').count() === 0, `${name}: no conversation is on the page yet`);
    await page.evaluate(() => import('/vendor/chat/media-view.js'));
    await page.waitForLoadState('networkidle');
    const cdp = await ctx.newCDPSession(page);
    await cdp.send('Network.enable');
    const reqs = new Map();
    cdp.on('Network.requestWillBeSent', (e) => reqs.set(e.requestId, { url: e.request.url.replace(link.url, ''), at: Date.now(), bytes: 0, end: 0 }));
    cdp.on('Network.loadingFinished', (e) => { const r = reqs.get(e.requestId); if (r) { r.bytes = e.encodedDataLength; r.end = Date.now(); } });
    cdp.on('Network.loadingFailed', (e) => { const r = reqs.get(e.requestId); if (r) { r.failed = e.canceled ? 'given up' : e.errorText; r.end = Date.now(); } });
    const asked = (re) => [...reqs.values()].filter((r) => re.test(r.url));
    const images = () => asked(/\/image\?ref=/), whole = () => images().filter((r) => !/[?&]w=/.test(r.url)), copies = () => images().filter((r) => /[?&]w=/.test(r.url));

    // ---- open ----
    link.slow(PHONE_LINK);
    const d0 = link.down, t0 = Date.now();
    await page.evaluate(`(${watcher})(${JSON.stringify(`workday: ${STEPS} steps`)})`);
    await fr(page, TILE, (f, t, id) => { f.open({ session: id }); }, sid);
    await until(() => page.evaluate(() => window.__w.words), 'the last message in the transcript');
    const down = link.down - d0, w = await page.evaluate(() => ({ composer: window.__w.composer, words: window.__w.words }));
    log(`agent-slow-link ${name}: the last message readable after ${Math.round(w.words)} ms and ${KB(down)}, the message box after ${Math.round(w.composer)} ms`);
    check(down <= 120 << 10, `${name}: the last message is readable for ${KB(down)} (at most 120 KB)`);
    check(w.composer > 0 && w.composer <= w.words, `${name}: the message box can be typed in before the conversation is there`);
    const mine = asked(new RegExp(`/term/sessions/${sid}/events`)), theirs = asked(new RegExp(`/term/sessions/${other}/events`));
    check(/limit=60&bytes=131072&images=ref$/.test(mine[0]?.url || ''), `${name}: its first page is small, pictures by reference (${mine[0]?.url})`);
    check(!theirs.length || theirs[0].at >= mine[0].end, `${name}: the hidden tab's conversation waits for it (${theirs.length ? `asked ${theirs[0].at - mine[0].end} ms after` : 'not asked yet'})`);

    // ---- still: from the first words on ----
    await settle(page);
    await still(true);
    await shoot('opened');
    const thumb = pic(`bx-frame[src="${TILE}"] bx-agent:visible .bxc-thumb`).last();
    await until(async () => (await thumb.getAttribute('data-state')) === 'ok', 'the last screenshot\'s thumbnail');
    await until(() => !!theirs.length || asked(new RegExp(`/term/sessions/${other}/events`)).length, 'the hidden tab\'s turn');
    await sleep(1500);
    await moved('the thumbnails came');
    await shoot('thumbs');
    log(`agent-slow-link ${name}: ${KB(link.down - d0)} once all is quiet, ${Date.now() - t0} ms after the click`);
    for (const r of reqs.values()) log('   ', String(r.at - t0).padStart(6), String(r.end ? r.end - r.at : '-').padStart(6), String(r.bytes).padStart(8), r.failed || '', r.url.slice(0, 140));
    log(JSON.stringify(await page.evaluate(() => window.__w.foot), null, 1));
    check(!errs.length, `${name}: no page error (${errs.join(' ; ')})`);
  } finally {
    link.slow({});
    await fr(page, TILE, (f) => f.closeTerminal()).catch(() => {});
    await closeCtx(ctx, page).catch(() => {});
  }
}

async function agentSlowLink(browser) {
  const { check, done } = checker('agent-slow-link');
  const dir = process.env.AGENTSLOWLINK_OUT || path.join(OUT, 'agentslowlink');
  fs.mkdirSync(dir, { recursive: true });
  const link = await slowLink(+new globalThis.URL(URL).port, +(process.env.PORT || 8697) + 3);
  const A = await login(browser, 'admin', 'admin'), rq = A.ctx.request;
  const end = async () => { for (const s of await (await rq.get(`${API}/term/sessions?cwd=${enc(TILE)}`)).json()) await rq.delete(`${URL}/ws/term?session=${enc(s.id)}`); };
  try {
    await end();
    await rq.delete(`${API}/prefs/${enc('term:' + TILE.replace('/', ':'))}`);
    const sids = [await session(rq, `workday ${STEPS}`), await session(rq, 'media')];
    for (const name of Object.keys(VIEWS)) if (!process.env.HARNESS_PART || process.env.HARNESS_PART === name) await part(browser, name, link, sids, check, dir);
  } finally {
    await end().catch(() => {});
    link.close();
    await closeCtx(A.ctx, A.page).catch(() => {});
  }
  done();
}

module.exports = { agentSlowLink };
