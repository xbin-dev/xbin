// hack/ui-harness/passes/agentslowlink.js — a day's conversation with a
// coding agent on a phone's link (D416, D417): the scripted agent's
// `workday 40` (sdk/acp/acptest/workday.go: 40 steps, seven screenshots of
// 1.4 MB) over 1.5 Mbit/s with a round trip of 120 ms (slowlink.js),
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
const STEPS = 40, PICTURES = 7; // (every fourth step, but each twelfth is a sub-agent's)
const PHONE_LINK = { kbit: 1500, delay: 60 }, FASTER = { kbit: 20000, delay: 10 };
const KB = (n) => `${Math.round(n / 1024)} KB`;
const VIEWS = {
  phone: { viewport: { width: 390, height: 844 }, deviceScaleFactor: 3, isMobile: true, hasTouch: true },
  desk: { viewport: { width: 1600, height: 1000 }, box: { x: 300, y: 50, w: 1100, h: 900 } },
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
  const { box, ...view } = VIEWS[name];
  const ctx = await browser.newContext({ colorScheme: THEME, ...view });
  const page = await ctx.newPage();
  const errs = [];
  page.on('pageerror', (e) => errs.push(e.message));
  const [sid, other] = sids;
  const shoot = (n) => page.screenshot({ path: path.join(dir, `${THEME}-${name}-${n}.png`) });
  const still = async (on) => page.evaluate((v) => window.__w.still(v), on);
  const moved = async (what) => {
    await settle(page);
    const { moves, frames } = await page.evaluate(() => ({ moves: window.__w.moves, frames: window.__w.frames }));
    check(!moves.length && frames > 1, `${name}: ${what}: nothing moved (${frames} frames${moves.length ? `; ${moves.length} moves, ${JSON.stringify(moves.slice(0, 4))}` : ''})`);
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
    cdp.on('Network.requestWillBeSent', (e) => reqs.set(e.requestId, { url: e.request.url.replace(link.url, ''), at: Date.now(), sent: e.timestamp, got: 0, bytes: 0, end: 0 }));
    cdp.on('Network.dataReceived', (e) => { const r = reqs.get(e.requestId); if (r) r.got = e.timestamp; }); // (the browser's own clock: what came before what)
    cdp.on('Network.loadingFinished', (e) => { const r = reqs.get(e.requestId); if (r) { r.bytes = e.encodedDataLength; r.end = Date.now(); } });
    cdp.on('Network.loadingFailed', (e) => { const r = reqs.get(e.requestId); if (r) { r.failed = e.canceled ? 'given up' : e.errorText; r.end = Date.now(); } });
    const asked = (re) => [...reqs.values()].filter((r) => re.test(r.url));
    const images = () => asked(/\/image\?ref=/), whole = () => images().filter((r) => !/[?&]w=/.test(r.url)), copies = () => images().filter((r) => /[?&]w=/.test(r.url));

    // ---- open ----
    link.slow(PHONE_LINK);
    const d0 = link.down, t0 = Date.now();
    await page.evaluate(`(${watcher})(${JSON.stringify(`workday: ${STEPS} steps`)})`);
    await fr(page, TILE, (f, t, a) => { f.open({ session: a.id }); if (a.box) f.setPop(a.box); }, { id: sid, box: box || null });
    await until(() => page.evaluate(() => window.__w.words), 'the last message in the transcript');
    const down = link.down - d0, w = await page.evaluate(() => ({ composer: window.__w.composer, words: window.__w.words }));
    log(`agent-slow-link ${name}: the last message readable after ${Math.round(w.words)} ms and ${KB(down)}, the message box after ${Math.round(w.composer)} ms`);
    check(down <= 120 << 10, `${name}: the last message is readable for ${KB(down)} (at most 120 KB)`);
    check(w.composer > 0 && w.composer <= w.words, `${name}: the message box can be typed in before the conversation is there`);
    const mine = asked(new RegExp(`/term/sessions/${sid}/events`)), theirs = () => asked(new RegExp(`/term/sessions/${other}/events`));
    check(/limit=60&bytes=131072&images=ref$/.test(mine[0]?.url || ''), `${name}: its first page is small, pictures by reference (${mine[0]?.url})`);

    // ---- still: from the first words on ----
    await settle(page);
    await still(true);
    await shoot('opened');
    const thumb = pic(`bx-frame[src="${TILE}"] bx-agent:visible .bxc-thumb`).last();
    await until(async () => (await thumb.getAttribute('data-state')) === 'ok', 'the last screenshot\'s thumbnail');
    await until(() => theirs().length, 'the hidden tab\'s turn');
    check(theirs()[0].sent >= mine[0].got, `${name}: the hidden tab's conversation is asked for once this one is here (${Math.round((theirs()[0].sent - mine[0].got) * 1000)} ms after)`);
    await sleep(1000); // (what else opening asked for comes in; nothing of it may move the conversation)
    await moved('the thumbnail and all that opening asked for came');
    await shoot('thumbs');
    log(`agent-slow-link ${name}: ${KB(link.down - d0)} once all is quiet`);
    check(asked(/\/events\?/).every((r) => /images=ref/.test(r.url)), `${name}: every read of a log asks for pictures by reference`);

    // ---- call: the opened picture's box, before a byte of it and after ----
    const press = (loc) => (name === 'phone' ? loc.tap() : loc.click());
    const agent = `bx-frame[src="${TILE}"] bx-agent:visible`, card = page.locator(`${agent} .bxc-tool:has(> summary .bxc-thumb)`).last();
    await still(false);
    await press(card.locator('summary'));
    await card.locator('.bxc-shotb').waitFor();
    await settle(page);
    const before = await card.locator('.bxc-shotb').boundingBox(), empty = await card.locator('.bxc-shotb bx-chat-image').getAttribute('data-state');
    await still(true);
    await shoot('call-before');
    await until(async () => (await card.locator('.bxc-shotb bx-chat-image').getAttribute('data-state')) === 'ok', 'the opened call\'s picture');
    const after = await card.locator('.bxc-shotb').boundingBox();
    check(empty === null && Math.abs(before.width / before.height - 2880 / 1800) < 0.05 && JSON.stringify(before) === JSON.stringify(after), `${name}: an opened call's box has the picture's shape before a byte of it, and keeps it (${Math.round(before.width)}×${Math.round(before.height)})`);
    await moved('the opened call\'s picture came');
    await shoot('call-after');

    // ---- still, scrolled up: older pages land above the row being read ----
    link.slow(FASTER);
    const ag = (fn, arg) => fr(page, TILE, (f, t, x) => new Function('g', 'a', `return (${x.src})(g, a)`)(f.agent(), x.arg), { src: fn.toString(), arg: arg ?? null });
    const older = () => asked(new RegExp(`/${sid}/events\\?before=`)).filter((r) => r.end).length, had = older();
    let drift = 0, at = null;
    for (let i = 0; i < 60 && older() < had + 2; i++) {
      at = await ag((g) => { g.scrollTo(Math.max(0, g.window.scrollTop - g.window.clientHeight)); const k = g.firstVisible(); return { k, top: g.topOf(k), version: g.window.firstKey }; });
      await sleep(120);
      const top = await ag((g, k) => g.topOf(k), at.k);
      if (top !== null) drift = Math.max(drift, Math.abs(top - at.top));
    }
    check(older() >= had + 2 && drift <= 1, `${name}: reading upward, ${older() - had} older pages landed and the row being read moved ${drift.toFixed(1)} px`);
    check(asked(new RegExp(`/${sid}/events\\?before=`)).every((r) => /limit=200&bytes=262144/.test(r.url)), `${name}: older pages are bounded in bytes`);
    await ag((g) => g.jumpLatest());
    await until(() => ag((g) => g.window.atBottom), 'back at the end');

    // ---- gallery ----
    const G = '[data-bx-media] dialog.gallery[open]', B = '[data-bx-media] dialog.large[open]', n0 = images().length;
    await press(page.locator(`${agent} button[data-media]`));
    await page.locator(G).waitFor();
    const cells = page.locator(`${G} .it bx-chat-image`);
    const n1 = asked(/\/events\?before=/).length;
    await still(true);
    await until(async () => (await cells.count()) >= 3, 'pictures read back by themselves'); // (the transcript holds fewer than a view of them)
    for (const old = page.locator(`${G} [data-older]:not([disabled])`); (await cells.count()) < PICTURES;) { if (await old.count()) await press(old).catch(() => {}); await sleep(50); }
    const text = asked(/\/events\?before=/).slice(n1);
    await moved('older pictures were read back into the gallery');
    log(`agent-slow-link ${name}: ${text.length} pages of the log read for the gallery, ${KB(text.reduce((n, r) => n + r.bytes, 0))}`);
    link.slow(PHONE_LINK);
    await still(true);
    const seen = async () => (await cells.evaluateAll((es) => es.map((e) => ({ y: e.getBoundingClientRect().top, ok: e.dataset.state === 'ok' }))));
    const h = VIEWS[name].viewport.height;
    await until(async () => (await seen()).every((c) => c.y > h || c.ok), 'the ones in view drawn');
    const first = images().slice(n0), far = (await seen()).filter((c) => c.y > h + 200).length;
    if (far) check((await seen()).some((c) => c.y > h + 200 && !c.ok), `${name}: a picture far below the view is not asked for`);
    await moved('the gallery\'s pictures came');
    await shoot('gallery');
    await still(false);
    await cells.last().scrollIntoViewIfNeeded();
    await until(async () => (await cells.last().getAttribute('data-state')) === 'ok', 'the oldest drawn');
    const spent = images().slice(n0).reduce((n, r) => n + r.bytes, 0), most = Math.max(...copies().map((r) => r.bytes));
    log(`agent-slow-link ${name}: gallery ${KB(spent)} for ${images().length - n0} copies, ${first.length} of them with its first view`);
    check(spent <= PICTURES * (15 << 10), `${name}: the gallery's ${PICTURES} pictures cost ${KB(spent)} (600 KB for forty)`);
    check(most <= 40 << 10, `${name}: no copy costs more than 40 KB (${KB(most)})`);
    check(!whole().length && !asked(/\/events\?/).some((r) => r.bytes > 400 << 10), `${name}: no whole picture was asked for yet`);

    // ---- large ----
    await cells.first().scrollIntoViewIfNeeded();
    if (name === 'phone') link.slow({ kbit: 500, delay: 60 }); // (the picture is half a minute away: there is time to go on before it)
    await press(page.locator(`${G} .it button.pic`).first());
    const img = page.locator(`${B} .stage img`);
    await until(async () => (await img.count()) && (await img.getAttribute('src')).startsWith('data:image/jpeg'), 'the copy, enlarged');
    const early = { whole: await img.getAttribute('data-whole'), box: await img.boundingBox(), mark: await page.locator(`${B} .bx-working`).count(), asked: whole().filter((r) => !r.end).length + whole().filter((r) => r.end).length };
    await still(true);
    await sleep(700); // (the mark on its way across)
    await shoot('large-before');
    check(early.whole === 'false' && early.mark === 1 && Math.abs(early.box.width / early.box.height - 1.6) < 0.02, `${name}: opened large, the copy is there at once, enlarged (${Math.round(early.box.width)}×${Math.round(early.box.height)}), marked while the picture is on its way`);
    // on to the next before it came: the one left behind is given up
    if (name === 'phone') {
      await until(() => whole().length === 1, 'the picture itself asked for');
      await press(page.locator(`${B} [data-elder]`));
      await until(() => whole()[0].failed === 'given up', 'the picture left behind given up');
      check(whole()[0].bytes < 1 << 20, `${name}: gone on to the older one, the picture on its way is given up`);
      await until(async () => (await img.getAttribute('src')).startsWith('data:image/jpeg'), 'the older one\'s copy');
      await press(page.locator(`${B} [data-newer]`));
      await still(true);
    }
    link.slow(name === 'phone' ? PHONE_LINK : FASTER);
    await until(async () => (await img.getAttribute('data-whole')) === 'true', 'the picture itself');
    const late = { box: await img.boundingBox(), size: await img.evaluate((i) => [i.naturalWidth, i.naturalHeight].join('×')), mark: await page.locator(`${B} .bx-working`).count() };
    check(late.size === '2880×1800' && late.mark === 0 && JSON.stringify(late.box) === JSON.stringify(early.box), `${name}: the picture itself takes its place, in the same box (${late.size})`);
    await moved('the picture itself came');
    await shoot('large-after');
    const got = whole().filter((r) => !r.failed);
    check(got.length === 1 && got[0].bytes > 1 << 20, `${name}: one whole picture was read, the one opened (${got.map((r) => KB(r.bytes))})`);
    log(`agent-slow-link ${name}: the picture itself in ${got[0].end - got[0].at} ms`);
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
