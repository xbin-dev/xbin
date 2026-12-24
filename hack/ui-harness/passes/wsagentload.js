// hack/ui-harness/passes/wsagentload.js — the workspace agent's page while
// its backend starts (builtin-templates/agent/ws/loading.js, boot.js,
// ws/page.js takeOver; docs/workspace-agent.md §The agent's page), against
// the REAL sealed component xbin/wsagent: xbind's own injection, the page's
// own files, the person's own backend. What it holds back is the page's
// POST /api/xbin/wsagent/ws/boot — a route that waits, the honest
// equivalent of xbind holding the request while it builds and starts the
// backend — or answers it as a start that failed.
//
// It needs sandboxes (the agent is a partition per person), so it SKIPs
// without HARNESS_ISOLATE=1, said so:
//   HARNESS_ISOLATE=1 PORT=… hack/ui-harness/run.sh --keep wsAgentLoad
//
// It asserts:
//   [held]  in the dock (/xbin/agent), from the frame's first byte (an init
//           script samples every mutation and every animation frame): the
//           normal page's shell (.wrap, #msg, .side) is never visible; the
//           loading state is, with its status line (role=status, the live
//           line) and inert placeholders nothing can focus; "plan a crm"
//           typed into its box; released, the workspace agent's page
//           replaces it in one swap — its composer holds the text, the
//           caret at its end, the focus — the strip and the box where they
//           were (±1 px).
//   [late]  the page alone, on a fake clock (Playwright's): three tries
//           with no connection and three answered 503 — more than the four
//           tries the page made before it gave up and loaded the normal
//           page — each said in words with Try again (which asks at once);
//           a try held past 20 s says it takes longer than usual; released,
//           the page is the workspace agent's.
//   [look]  the loading state, empty and typed, and the frame right after
//           the swap, dark and light, at 840×1000 and 420×800 (the page
//           alone, as the dock frames it): the strip and the box do not
//           move. Shots: out/wsagent-load-*.png.
const { URL, login, shot, checker, log, sleep } = require('../lib');
const W = require('./wsagentpage');

const AGENT = W.AGENT;
// what the page asks first: POST /ws/boot, whose answer holds its state (D415)
const STATE = `**/api/${AGENT}/ws/boot`;
const TEXT = 'plan a crm';
const LOADING_TA = '#ws-loading textarea';
const PAGE_TA = '#ws-page bx-chat-composer textarea';

// the words of ws/loading.js (WORDS), as a person reads them
const SAYS = {
  starting: /^Starting your workspace agent…$/,
  slow: /^Still starting your workspace agent\. .*This page keeps trying\.$/,
  offline: /^No connection to xbind\. What you type stays here; this page keeps trying\.$/,
  refused: /^xbind could not start your workspace agent: partition caps reached\. What you type stays here; this page keeps trying\.$/,
};

/**
 * RECORDER (an init script, every frame): in the agent's own document, from
 * its first byte, whether the normal page's shell is ever on screen — at
 * every mutation (the observer's records arrive before the next paint) and
 * every animation frame. window.__shell: {seen: [{sel, why, t}], sampled,
 * inDom} — inDom: the shell's markup was there (hidden) while it sampled.
 */
const RECORDER = () => {
  if (!/^\/c\/xbin\/wsagent\//.test(location.pathname)) return;
  const rec = { seen: [], sampled: 0, inDom: false, done: false };
  window.__shell = rec;
  const mo = new MutationObserver(() => look('mutation'));
  function look(why) {
    if (rec.done) return;
    rec.sampled++;
    let any = false;
    for (const sel of ['.wrap', '#msg', '.side']) {
      const el = document.querySelector(sel);
      if (!el) continue;
      any = rec.inDom = true;
      const r = el.getBoundingClientRect();
      if (r.width > 0 && r.height > 0 && getComputedStyle(el).visibility !== 'hidden') rec.seen.push({ sel, why, t: Math.round(performance.now()) });
    }
    // the shell's markup is gone and a page drew in its place (or it was seen often enough to say so): nothing more to watch
    if ((!any && rec.inDom && document.querySelector('#ws-page, #needs-xbind')) || rec.seen.length >= 50) { rec.done = true; mo.disconnect(); }
  }
  mo.observe(document, { subtree: true, childList: true, attributes: true });
  // (real frames: [late], the one page on Playwright's clock, adds no recorder)
  const tick = () => { look('frame'); if (!rec.done) requestAnimationFrame(tick); };
  requestAnimationFrame(tick);
};

// the loading state as it is drawn: what a person sees and can reach
const loadingNow = (f) => f.evaluate(() => {
  const root = document.querySelector('#ws-loading');
  if (!root) return null;
  const box = (el) => { if (!el) return null; const b = el.getBoundingClientRect(); return [b.x, b.y, b.width, b.height].map(Math.round); };
  const st = root.querySelector('[role="status"]');
  const inert = [...root.querySelectorAll('[aria-hidden="true"]')];
  const focusable = inert.flatMap((r) => [...r.querySelectorAll('a, button, input, textarea, select, [tabindex]')]);
  const btn = st && st.querySelector('button');
  return {
    visible: !!box(root) && box(root)[3] > 0, status: st ? st.querySelector('.wsp-bt').textContent.trim() : '', working: !!(st && st.classList.contains('bx-working')),
    action: btn && !btn.hidden ? btn.textContent.trim() : '', inert: inert.length, focusable: focusable.length,
    send: (root.querySelector('.bxc-send') || {}).disabled === true, hint: (root.querySelector('#wsl-hint') || {}).textContent || '',
    strip: box(root.querySelector('.wsp-strip')), ta: box(root.querySelector('textarea')), font: getComputedStyle(root.querySelector('textarea')).font,
  };
});

// the real page after the swap
const pageNow = (f) => f.evaluate(() => {
  const ta = document.querySelector('#ws-page bx-chat-composer textarea');
  const box = (el) => { if (!el) return null; const b = el.getBoundingClientRect(); return [b.x, b.y, b.width, b.height].map(Math.round); };
  const t = globalThis.wsAgentPage ? globalThis.wsAgentPage.testApi() : {};
  return {
    ws: !!document.querySelector('#ws-page'), loading: !!document.querySelector('#ws-loading'), wrap: !!document.querySelector('.wrap'), title: document.title,
    sel: t.sel, held: t.loading, value: ta ? ta.value : null, start: ta ? ta.selectionStart : -1, end: ta ? ta.selectionEnd : -1, focus: !!ta && document.activeElement === ta,
    strip: box(document.querySelector('#ws-page .wsp-strip')), ta: box(ta), font: ta ? getComputedStyle(ta).font : '',
  };
});

const moved = (a, b) => (a && b ? Math.max(...a.map((v, i) => Math.abs(v - b[i]))) : Infinity);

async function until(fn, label, timeout = 30000, every = 100) {
  const deadline = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > deadline) return null;
    await sleep(every);
  }
}

/** hold(page): POST /ws/boot from the agent's frame waits until release(); → {release, held()} */
async function hold(page) {
  let release, n = 0;
  const gate = new Promise((r) => { release = r; });
  await page.route(STATE, async (route) => {
    if (route.request().frame() !== page.mainFrame() || /\/c\/xbin\/wsagent\//.test(page.url())) { n++; await gate; }
    await route.continue().catch(() => {});
  });
  return { release: () => release(), held: () => n };
}

async function wsAgentLoad(browser) {
  const { check, skip, done } = checker('wsagent-load');
  const why = W.noHolder();
  if (why) { skip(`the workspace agent's loading state against the real holder: ${why}`); done(); return; }
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 900 } });
  const call = W.caller(ctx);
  const ships = await W.shipped(call);
  if (ships !== AGENT) { skip(`the workspace agent's loading state: this xbind ships no ${AGENT} (GET /delegate/workspace says agent ${JSON.stringify(ships)})`); await ctx.close(); done(); return; }
  const found = await W.snapshot(call);
  try {
    await W.connectModel(call);
    await W.agentOn(call);
    // the person's backend up before the page is opened: what is held is the page's request, never a compile
    const t0 = Date.now();
    const up = await until(async () => (await call('GET', `/api/${AGENT}/ws/state`)).status === 200, `${AGENT} answers GET /ws/state`, 600000, 1000);
    log(`wsAgentLoad: the backend answered ${Math.round((Date.now() - t0) / 1000)} s after the first call`);
    if (!up) throw new Error(`${AGENT}'s backend never answered GET /ws/state`);
    await ctx.close();
    await held(browser, check);
    await late(browser, check);
    await look(browser, check);
  } finally {
    await W.putBackChecked(browser, found, check);
  }
  done();
}

// ---- [held] in the dock -----------------------------------------------------------------------------

async function held(browser, check) {
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 900 } });
  try {
    await ctx.addInitScript(RECORDER);
    const h = await hold(page);
    await page.goto(`${URL}/xbin/agent`);
    const el = await page.waitForSelector(`${W.DOCK} iframe`, { state: 'attached', timeout: 60000 });
    const f = await el.contentFrame();
    const drawn = await until(async () => h.held() > 0 && (await loadingNow(f)), 'the loading state, the request held', 20000);
    check(!!drawn && drawn.visible, `[held] while POST /ws/boot is held, the loading state is on screen (${h.held()} request held)`);
    if (!drawn) {
      const shell = await f.evaluate(() => window.__shell || null).catch(() => null);
      check(!!shell && shell.seen.length === 0, `[held] the normal page's shell was never on screen (${shell ? `seen ${JSON.stringify(shell.seen.slice(0, 3))}` : 'no recorder'})`);
      h.release();
      return;
    }
    check(SAYS.starting.test(drawn.status) && drawn.working, `[held] its status line says what happens, the live line on it (${drawn.status}; bx-working ${drawn.working})`);
    check(drawn.inert >= 2 && drawn.focusable === 0 && drawn.send && drawn.hint === 'Your message stays here while the agent starts.',
      `[held] the strip and the conversation are inert placeholders (${drawn.inert} regions, ${drawn.focusable} focusable), Send waits, the hint says the message stays`);
    await f.click(LOADING_TA);
    await page.keyboard.type(TEXT);
    const typed = await f.$eval(LOADING_TA, (t) => [t.value, t.selectionStart, document.activeElement === t]);
    check(typed[0] === TEXT && typed[1] === TEXT.length && typed[2], `[held] typing into its box works (${JSON.stringify(typed)})`);
    const before = await loadingNow(f);
    const shell0 = await f.evaluate(() => window.__shell || null);
    h.release();
    const after = await until(async () => { const p = await pageNow(f); return p.ws && !p.loading && p.ta && p.value != null ? p : null; }, 'the page in the loading state\'s place', 60000);
    const shell = await f.evaluate(() => window.__shell || null);
    check(!!shell && shell.sampled > 10 && shell.inDom && shell.seen.length === 0,
      `[held] the normal page's shell was never on screen, from the frame's first byte (${shell ? `${shell.sampled} samples, markup there ${shell.inDom}, seen ${JSON.stringify(shell.seen.slice(0, 3))}` : 'no recorder'}; before the release ${shell0 ? shell0.seen.length : '?'} sightings)`);
    check(!!after && after.ws && !after.wrap && after.title === 'Workspace agent' && after.sel != null && after.held === false,
      `[held] released, the page is the workspace agent's, the normal one gone (${after && JSON.stringify({ ws: after.ws, wrap: after.wrap, title: after.title, sel: after.sel })})`);
    check(!!after && after.value === TEXT && after.start === TEXT.length && after.end === TEXT.length && after.focus,
      `[held] its composer holds what was typed, the caret at its end, the focus in it (${after && JSON.stringify({ value: after.value, start: after.start, end: after.end, focus: after.focus })})`);
    check(!!after && moved(before.strip, after.strip) <= 1 && moved(before.ta, after.ta) <= 1 && before.font === after.font,
      `[held] the strip and the box don't move at the swap (strip ${JSON.stringify(before.strip)} → ${JSON.stringify(after && after.strip)}, box ${JSON.stringify(before.ta)} → ${JSON.stringify(after && after.ta)})`);
    await shot(page, 'wsagent-load-dock-after', { fullPage: false });
  } finally { await ctx.close(); }
}

// ---- [late] the page alone, on a fake clock: past the old budget -------------------------------------

async function late(browser, check) {
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 840, height: 1000 } });
  try {
    let n = 0, release;
    const gate = new Promise((r) => { release = r; });
    await page.route(STATE, async (route) => {
      const i = ++n;
      if (i <= 3) return route.abort('connectionrefused');
      if (i <= 6) return route.fulfill({ status: 503, contentType: 'application/json', body: JSON.stringify({ error: 'partition caps reached' }) });
      if (i === 7) await gate;
      return route.continue().catch(() => {});
    });
    await page.clock.install();
    await page.goto(`${URL}/c/${AGENT}/`);
    const status = async () => { const l = await loadingNow(page); return l || { status: '', action: '', working: false, gone: true }; };
    const normal = () => page.evaluate(() => { const w = document.querySelector('.wrap'); return !!w && w.getBoundingClientRect().height > 0; });
    // advance the page's clock until the next try came (the waits between tries), or the page gave up
    const next = (k) => until(async () => { if (n >= k || (await normal())) return true; await page.clock.fastForward(1000); return false; }, `try ${k}`, 30000, 50);

    const s1 = await until(async () => { const s = await status(); return n >= 1 && SAYS.offline.test(s.status) ? s : null; }, 'the first try said', 15000);
    check(!!s1 && s1.action === 'Try again' && !s1.working, `[late] no connection: said in words, with Try again, no live line (${s1 ? s1.status : JSON.stringify(await status())})`);
    if (s1) await shot(page, 'wsagent-load-offline', { fullPage: false });
    await next(4);
    const s4 = await until(async () => { const s = await status(); return SAYS.refused.test(s.status) ? s : null; }, 'the 503 said', s1 ? 20000 : 1000);
    check(!!s4 && s4.action === 'Try again', `[late] a start xbind refused (503): its words, with Try again (${s4 ? s4.status : JSON.stringify(await status())})`);
    if (s4) await shot(page, 'wsagent-load-refused', { fullPage: false });
    await next(5);
    const past = !(await normal()) && !!(await loadingNow(page));
    check(n >= 5 && past, `[late] after ${n} tries that decided nothing — more than the four the page made before giving up — it is still the workspace agent's (the normal page ${past ? 'never shown' : 'shown'})`);
    if (!past) { release(); return; }
    const s5 = await until(async () => SAYS.refused.test((await status()).status), 'the fifth try said', past ? 20000 : 1000);
    if (s5) await page.click('#ws-loading [role="status"] button');
    const asked = s5 && await until(async () => n >= 6, 'Try again asks at once', 5000, 50);
    check(!!asked, `[late] Try again asks at once, without the wait (${n} tries)`);
    await next(7);
    await until(async () => n >= 7, 'the seventh try (held)', 20000);
    await page.clock.fastForward(21000);
    const slow = await until(async () => { const s = await status(); return SAYS.slow.test(s.status) ? s : null; }, 'taking longer', 10000);
    check(!!slow && slow.working && !slow.action, `[late] a try held past 20 s: it says it takes longer than usual and why, the live line on (${slow ? slow.status : JSON.stringify(await status())})`);
    if (slow) await shot(page, 'wsagent-load-slow', { fullPage: false });
    release();
    const after = await until(async () => { const p = await pageNow(page); return p.ws && !p.loading ? p : null; }, 'the page', 60000);
    check(!!after && !after.wrap && after.title === 'Workspace agent', `[late] released, the page is the workspace agent's (${after ? JSON.stringify({ ws: after.ws, wrap: after.wrap, title: after.title }) : JSON.stringify(await pageNow(page).catch(() => null))})`);
  } finally { await ctx.close(); }
}

// ---- [look] dark and light, 840 and 420 --------------------------------------------------------------

async function look(browser, check) {
  for (const [scheme, width, height] of [['dark', 840, 1000], ['light', 840, 1000], ['dark', 420, 800], ['light', 420, 800]]) {
    const tag = `${scheme}-${width}`;
    const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width, height }, colorScheme: scheme });
    try {
      const h = await hold(page);
      await page.goto(`${URL}/c/${AGENT}/`);
      const l0 = await until(async () => h.held() > 0 && (await loadingNow(page)), 'the loading state', 20000);
      if (!l0) { check(false, `[look ${tag}] the loading state is drawn`); continue; }
      // (the live line mid-way along its edge for the picture: it moves on a 2.2 s loop)
      await page.waitForFunction(() => { const a = document.getAnimations().find((x) => x.animationName === 'bx-live-go'); return !a || (a.currentTime % 2200) > 900; }, null, { timeout: 5000, polling: 50 }).catch(() => {});
      await shot(page, `wsagent-load-${tag}`, { fullPage: false });
      await page.click(LOADING_TA);
      await page.keyboard.type(TEXT);
      await shot(page, `wsagent-load-typed-${tag}`, { fullPage: false });
      const before = await loadingNow(page);
      h.release();
      const after = await until(async () => { const p = await pageNow(page); return p.ws && !p.loading && p.ta ? p : null; }, 'the page', 60000);
      await shot(page, `wsagent-load-after-${tag}`, { fullPage: false });
      const scheme0 = await page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue('--bx-scheme').trim());
      check(!!after && scheme0 === scheme && after.value === TEXT && after.focus && moved(before.strip, after.strip) <= 1 && moved(before.ta, after.ta) <= 1,
        `[look ${tag}] the swap moves nothing (strip ${JSON.stringify(before.strip)} → ${JSON.stringify(after && after.strip)}, box ${JSON.stringify(before.ta)} → ${JSON.stringify(after && after.ta)}; --bx-scheme ${scheme0}; "${after && after.value}", focus ${after && after.focus})`);
    } finally { await ctx.close(); }
  }
}

module.exports = { wsAgentLoad, RECORDER };
