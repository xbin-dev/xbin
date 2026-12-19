// hack/ui-harness/passes/agentkept.js — the Agent tab scrolls a long xbin
// Agent session back to its first message from the session's kept log
// (docs/protocol/agents.md §The kept log), on an instance whose ring holds
// a few dozen events (the smallring profile: XBIN_TEST_AGENT_RING) — the
// scripted xbin Agent (run.sh's stand-in, hack/fakeacp) streams `long N`
// turns that overflow it several times in seconds:
//   1. the ring dropped the session's start (the replay says truncated);
//   2. in steps (as agentLong): every page above the ring comes from the
//      kept log, the block being read never moves, the first message is
//      reached, no "log limit" line;
//   3. an older page that lands as the reader is back at the latest leaves
//      them there (forced: held until they are, then let go); older pages
//      held back (a slow disk): the grey loading row is
//      drawn where the "earlier entries" row is, nothing moves when the page
//      lands — by the wheel, the keyboard (Home/PageUp), a drag of the
//      scrollbar's thumb to the top (scrollTop 0) — and a fling (wheel
//      bursts) ends at the first message too;
//   4. "load all": everything, the first message, no gap line;
//   5. at 430 px on a touch screen: touch flings up to the first message,
//      each page landing without a jump.
// Two parts (HARNESS_PART): desk (1–4) and phone (1, 5), each on its own instance.
// Screenshots: agent-kept-*.png.
const { URL, login, closeCtx, fr, waitFor, openShell, usePersonalScreen, openTile, shotEl, checker, log, sleep } = require('../lib');

const TILE = 'apps/crawler';
const FRAME = `bx-frame[src="${TILE}"]`;
const API = `${URL}/api/xbin`;
const enc = encodeURIComponent;
const HOLD = 900; // ms an older page is held back in steps 3 and 5

// two parts on instances of their own (HARNESS_PART): desk (1–4), phone (5); unset, both
const PART = process.env.HARNESS_PART || '';

async function agentKept(browser) {
  const { check, skip, done } = checker('agent-kept');
  if (process.env.HARNESS_ISOLATE === '1') { skip('the agent passes run unisolated (run.sh): the scripted agent is a host path'); return done(); }
  const fake = process.env.FAKEOPENAI_ADDR;
  if (!fake) { skip('no FAKEOPENAI_ADDR (run.sh sets it): xbin Agent runs on the workspace\'s models alone'); return done(); }
  const A = await login(browser, 'admin', 'admin', { viewport: { width: 1400, height: 1300 } });
  const { ctx } = A;
  const put = (p, data) => ctx.request.put(API + p, { data });
  const endSessions = async (c) => {
    for (const s of await (await c.request.get(`${API}/term/sessions?cwd=${enc(TILE)}`)).json()) await c.request.delete(`${URL}/ws/term?session=${enc(s.id)}`);
  };
  await put('/llm/upstreams/agentkept', { baseURL: `http://${fake}/v1`, key: 'sk-fake-AGENTKEPT-pass-0000' });
  await put('/llm/config', { defaults: { model: 'agentkept/fake-chat' } });
  await endSessions(ctx);
  try {
    const sid = await setup(A.page, check, ctx);
    if (!PART || PART === 'desk') await desk(A.page, check, sid);
    if (!PART || PART === 'phone') {
      const P = await login(browser, 'admin', 'admin', { viewport: { width: 430, height: 932 }, isMobile: true, hasTouch: true });
      try {
        await phone(P.page, check, sid);
      } finally {
        await closeCtx(P.ctx, P.page).catch(() => {});
      }
    }
  } finally {
    await endSessions(ctx).catch(() => {});
    await ctx.request.delete(`${API}/llm/upstreams/agentkept`).catch(() => {});
    await closeCtx(ctx, A.page).catch(() => {});
  }
  return done();
}

// the Agent tab's test surface (agent-testapi.js) on the active tab
const surface = (page) => ({
  ag: (fn, arg) => fr(page, TILE, (f, t, a) => new Function('ag', 'arg', `return (${a.src})(ag, arg)`)(f.agent(), a.arg), { src: fn.toString(), arg: arg ?? null }),
  until: (fn, arg, label, timeout = 30000) => waitFor(page, (t, a) => {
    const g = t.frameFor('apps/crawler')?.testApi().agent();
    return !!g && new Function('ag', 'arg', `return (${a.src})(ag, arg)`)(g, a.arg);
  }, { src: fn.toString(), arg: arg ?? null }, { timeout, label }),
});

// toTop(page, move, label): move up until the first message is held and drawn — each page that is drawn
// loading (held back), its anchor measured before and after it lands. → {steps, loads, drift, reached}
const seen = { row: null }; // the first loading row seen: its shape (checked once)

// settled(page): the transcript's scroll position has stopped moving (two equal readings 80 ms apart)
async function settled(page) {
  const { ag } = surface(page);
  let last = null;
  for (let i = 0; i < 40; i++) {
    const st = await ag((a) => a.window.scrollTop);
    if (st === last) return;
    last = st;
    await sleep(80);
  }
}
async function toTop(page, move, label) {
  const { ag, until } = surface(page);
  let drift = 0, loads = 0, steps = 0, idle = 0;
  for (; steps < 200 && idle < 8; steps++) {
    const w = await ag((a) => a.window);
    if (w.from === 0 && !w.hasOlder) break;
    await move();
    // a page held back shows its loading row; the view is still while it waits
    const held = await until((g) => g.window.loadingRow, null, 'the loading row', 1200).then(() => true).catch(() => false);
    if (!held) {
      const w2 = await ag((a) => a.window);
      idle = w2.firstKey === w.firstKey && w2.from === w.from ? idle + 1 : 0; // nothing moved up: this hand does nothing here
      if (idle) log(`agent-kept: ${label}: a move that moved nothing up (scrollTop ${w2.scrollTop}, from ${w2.from}, first key ${w2.firstKey})`);
      continue;
    }
    idle = 0;
    if (!seen.row) {
      seen.row = await page.locator(`${FRAME} bx-agent .scroll:visible > [data-loading]`).first().evaluate((el) => ({ text: el.textContent.trim(), busy: el.getAttribute('aria-busy'),
        bars: el.querySelectorAll('i').length, working: !!el.closest('.bx-working') })).catch(() => null);
      await shotEl(page, `${FRAME} .pop`, 'agent-kept-loading').catch(() => {});
    }
    await settled(page); // a gesture's momentum ends: the place is the reader's from here
    const at = await ag((a) => { const k = a.firstVisible(); return { k, top: a.topOf(k), first: a.window.firstKey, from: a.window.from, pending: a.window.loadingOlder }; });
    await until((g) => !g.window.loadingOlder && !g.window.loadingRow, null, `${label}: the page landed`, 15000);
    await until((g, a) => g.window.firstKey !== a.first || g.window.from !== a.from || (g.window.from === 0 && !g.window.hasOlder), at, `${label}: drawn`, 8000).catch(() => {});
    await settled(page);
    if (!at.pending) continue; // it landed while the hand still moved: nothing still to measure against
    const top = await ag((a, k) => a.topOf(k), at.k);
    if (top != null && at.top != null) drift = Math.max(drift, Math.abs(top - at.top));
    loads++;
  }
  // everything is held: the same hand goes on to the very top, where the first message is in view
  for (let i = 0; i < 12 && (await ag((a) => a.window.scrollTop)) > 1; i++) { await move(); await sleep(250); }
  const w = await ag((a) => a.window);
  return { steps, loads, drift, reached: w.from === 0 && !w.hasOlder && !w.truncated && w.seqs && w.seqs[0] === 1 && w.scrollTop <= 1, w };
}

async function openWindow(page) {
  await openShell(page);
  await usePersonalScreen(page);
  await openTile(page, TILE);
  await page.locator(`.card[data-path="${TILE}"]`).evaluate((el) => el.scrollIntoView({ block: 'start' })).catch(() => {});
  await fr(page, TILE, (f) => f.open('term'));
}

// a long xbin Agent session, its ring overflowed several times (1)
async function setup(page, check, ctx) {
  const { ag, until } = surface(page);
  await openWindow(page);
  await fr(page, TILE, (f) => f.startKind('agent', 'xbin'));
  await until((g) => g.status === 'idle' && g.sessionId, null, 'xbin Agent is idle', 30000);
  const sid = await ag((a) => a.sessionId);
  for (const n of [100, 100]) {
    const had = await ag((a) => a.window.lastSeq);
    await ag((a, k) => a.send(`long ${k}`), n);
    await until((g, h) => g.status === 'idle' && g.window.lastSeq > h + 100, had, `long ${n}`, 120000);
  }
  // ---- 1. the ring dropped the start ----
  const all = await (await ctx.request.get(`${API}/term/sessions/${enc(sid)}/events?since=0`)).json();
  const lastSeq = await ag((a) => a.window.lastSeq);
  check(all.events.length && all.events[0].seq > 1 && lastSeq > 4 * all.events.length,
    `the ring holds ${all.events.length} of ${lastSeq} events, from seq ${all.events[0]?.seq}: overflowed several times`);
  await sleep(300);
  return sid;
}

async function desk(page, check, sid) {
  const { ag, until } = surface(page);
  // The session as anyone opening it now gets it — its tail page, everything older from the kept log — the same
  // start every run. The tab that followed the turns holds what the live stream gave it: on a loaded machine the hub
  // dropped some of its live events, it caught up by ?since=, and its tail never grew to the size that splits it
  // into pages — the whole session in one segment, nothing older to page: step 2 read no page from the kept log
  // ("0 older pages") and step 3 waited 15 s for older pages that weren't there (a person sees the same transcript).
  await openWindow(page);
  await fr(page, TILE, (f, t, id) => f.open({ session: id }), sid);
  await until((g, id) => g.sessionId === id && g.window.rendered > 0 && g.window.atBottom && g.window.hasOlder, sid, 'the session, opened from its tail', 30000);
  await sleep(300);

  // ---- 2. in steps: every page from the kept log, the anchor still, the first message ----
  let drift = 0, steps = 0;
  const fetched = (await ag((a) => a.fetches)).length;
  for (let i = 0; i < 400; i++) {
    const at = await ag((a) => { a.scrollTo(8); const k = a.firstVisible(); const w0 = a.window; return { k, top: a.topOf(k), first: w0.firstKey, older: w0.hasOlder, from: w0.from }; });
    if (!at.from && !at.older) break;
    await until((g, first) => g.window.firstKey !== first, at.first, `the window grows upward (from key ${at.first})`, 8000);
    await sleep(50);
    const top = await ag((a, k) => a.topOf(k), at.k);
    drift = Math.max(drift, Math.abs(top - at.top));
    steps++;
  }
  let w = await ag((a) => a.window);
  const pages = (await ag((a) => a.fetches)).slice(fetched).filter((q) => q.startsWith('before=')).length;
  check(w.from === 0 && !w.hasOlder && w.seqs && w.seqs[0] === 1 && pages > 0, `in steps: the first event is held and drawn, the pages above the tail from the kept log (${steps} steps, ${pages} older pages, from seq ${w.seqs && w.seqs[0]})`);
  check(!w.truncated && !w.gapLine, `no "dropped" line at the top (truncated ${w.truncated} ${w.truncatedBy}; "${w.gapLine}")`);
  check(drift <= 1, `the block being read never moved while pages from the kept log landed above it (max drift ${drift.toFixed(2)}px)`);
  check(/long 100/.test(await page.locator(`${FRAME} bx-agent .scroll:visible`).first().innerText()), 'the session\'s first message is on screen');
  await shotEl(page, `${FRAME} .pop`, 'agent-kept-top');

  // ---- 3a. an older page lands just as the reader went back to the latest: they stay at the latest ----
  // (forced: the page asked for at the top is held until the reader is at the bottom again, then let go)
  let held = true, letGo = () => {};
  const HELD = /\/term\/sessions\/[^/]+\/events\?before=/;
  await page.route(HELD, async (r) => { if (held) await new Promise((res) => { letGo = res; }); await r.continue(); });
  await ag((a) => a.jumpLatest());
  await until((g) => g.window.atBottom && !g.window.detached && g.window.hasOlder, null, 'back at the latest, older pages in the kept log', 15000);
  // (to the top of what is held, rows first, until the page above it is asked for)
  for (let i = 0; i < 40 && !(await ag((a) => a.window.loadingOlder)); i++) { await ag((a) => a.scrollTo(0)); await sleep(150); }
  await until((g) => g.window.loadingOlder, null, 'an older page asked for, held', 8000);
  await ag((a) => a.jumpLatest());
  await until((g) => g.window.atBottom, null, 'at the latest while it is held', 8000);
  held = false;
  letGo();
  await until((g) => !g.window.loadingOlder && !g.window.loadingRow, null, 'the held page landed', 8000);
  await settled(page);
  const back = await ag((a) => a.window);
  check(back.atBottom && !back.detached && back.scrollHeight - back.scrollTop - back.clientHeight <= 2,
    `an older page that lands as the reader is back at the latest leaves them there (${JSON.stringify({ atBottom: back.atBottom, detached: back.detached, gap: back.scrollHeight - back.scrollTop - back.clientHeight })})`);
  await page.unroute(HELD);

  // ---- 3. pages held back: the loading row, nothing moves, by every hand ----
  let release = 0;
  await page.route(/\/term\/sessions\/[^/]+\/events\?before=/, async (r) => { release++; await sleep(HOLD); await r.continue(); });
  const sc = page.locator(`${FRAME} bx-agent .scroll:visible`).first();
  const box = async () => sc.boundingBox();
  const hands = [
    ['the wheel', async () => { const b = await box(); await page.mouse.move(b.x + b.width / 2, b.y + 60); for (let i = 0; i < 6; i++) await page.mouse.wheel(0, -1200); }],
    ['the keyboard', async () => { await sc.focus(); await page.keyboard.press('Home'); }],
    ['the scrollbar dragged to the top', async () => { await surface(page).ag((a) => a.scrollTo(0)); }],
    ['a fling', async () => { const b = await box(); await page.mouse.move(b.x + b.width / 2, b.y + 60); for (let i = 0; i < 12; i++) await page.mouse.wheel(0, -8000); }],
  ];
  for (const [hand, move] of hands) {
    await ag((a) => a.jumpLatest());
    await until((g) => g.window.atBottom && !g.window.detached && g.window.hasOlder, null, `${hand}: back at the latest`, 15000);
    await sleep(300);
    const r = await toTop(page, move, hand);
    check(r.reached && !r.w.gapLine, `${hand}: up to the session's first event, in view at the top, no gap line (${r.steps} moves, ${r.loads} pages held back, from seq ${r.w.seqs && r.w.seqs[0]}, scrollTop ${r.w.scrollTop})`);
    check(r.loads > 0, `${hand}: pages came held back, drawn loading (${r.loads})`);
    check(r.drift <= 1, `${hand}: nothing moved when a held page landed (max drift ${r.drift.toFixed(2)}px)`);
  }
  const shape = seen.row || {};
  check(shape.text === 'loading earlier messages…' && shape.busy === 'true' && shape.bars === 2 && !shape.working,
    `the loading row: grey bars around its words, busy, not the working mark (${JSON.stringify(seen.row)})`);
  log(`agent-kept: ${release} older pages held back ${HOLD} ms`);
  await page.unroute(/\/term\/sessions\/[^/]+\/events\?before=/);

  // ---- 4. load all ----
  await ag((a) => a.jumpLatest());
  await until((g) => g.window.atBottom && !g.window.detached, null, 'back at the latest', 15000);
  await page.locator(`${FRAME} bx-agent .bxc-earlier button`, { hasText: 'load all' }).first().click();
  await until((g) => g.window.all && g.window.from === 0 && !g.window.hasOlder, null, 'everything loaded', 60000);
  w = await ag((a) => a.window);
  check(w.seqs && w.seqs[0] === 1 && !w.gapLine && !w.truncated, `load all: from the first event, no gap line (${w.total} blocks, seqs ${JSON.stringify(w.seqs)})`);
  await ag((a) => a.jumpLatest());
}

// ---- 5. a phone: 430 px, touch ----
async function phone(page, check, sid) {
  const { ag, until } = surface(page);
  await openWindow(page);
  await fr(page, TILE, (f, t, id) => f.open({ session: id }), sid);
  await until((g, id) => g.sessionId === id && g.window.rendered > 0 && g.window.atBottom, sid, 'the session on a phone', 30000);
  await sleep(500);
  await page.route(/\/term\/sessions\/[^/]+\/events\?before=/, async (r) => { await sleep(2 * HOLD); await r.continue(); }); // longer than a drag's momentum
  const cdp = await page.context().newCDPSession(page);
  const sc = page.locator(`${FRAME} bx-agent .scroll:visible`).first();
  // a finger dragged down the transcript, fast (Chromium's touch scrolling, as on a phone; a headless
  // Chromium ignores Input.synthesizeScrollGesture)
  const flick = async () => {
    const b = await sc.boundingBox();
    const x = Math.round(b.x + b.width / 2);
    let y = Math.round(b.y + 30);
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x, y }] });
    for (let i = 0; i < 12 && y < b.y + b.height - 70; i++) { y += 50; await cdp.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ x, y }] }); }
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
  };
  const r = await toTop(page, flick, 'touch');
  check(r.reached && !r.w.gapLine, `430 px, touch: up to the session's first event, in view at the top, no gap line (${r.steps} flicks, ${r.loads} pages held back, scrollTop ${r.w.scrollTop})`);
  check(r.loads > 0 && r.drift <= 1, `430 px, touch: nothing moved when a held page landed (${r.loads} pages, max drift ${r.drift.toFixed(2)}px)`);
  await shotEl(page, `${FRAME} .pop`, 'agent-kept-phone-top').catch(() => {});
  await page.unroute(/\/term\/sessions\/[^/]+\/events\?before=/);
}

module.exports = { agentKept };
