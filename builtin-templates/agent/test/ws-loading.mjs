// ws-loading.mjs — the workspace agent's page while its backend starts
// (ws/loading.js, boot.js, ws/page.js takeOver) against the stubbed backend
// in workspace mode (test/ws-stub.mjs), its GET /ws/state held back or
// failed the way xbind holds or fails it while it builds and starts the
// person's backend. What it pins:
//
//   - the normal page's shell is never on screen, from the document's first
//     byte (an init script samples every mutation and animation frame);
//   - the loading state at once: the page's strip and conversation as inert
//     placeholders, one status line with the live line, a real box to type
//     into, Send waiting, the hint that the message stays;
//   - one swap once the page can draw: the box's text, caret and focus in
//     the composer, the strip and the box where they were (840 and 432 px);
//   - the chrome's early context (xbin:agent-context) puts the keys in the
//     box, and its chip is on the page after;
//   - an IME composition in progress holds the swap until it ends, and its
//     text arrives whole;
//   - slow is not normal (Playwright's fake clock): no connection, a 503,
//     each said with Try again (which asks at once); held past 20 s, it
//     says it takes longer; then the page;
//   - ws/page.js failing to load is said, with Reload; a boot that fails
//     is the page with its banner, the text handed over and kept for the
//     session Try again opens.
//
//   node test/ws-loading.mjs        (needs playwright + a chromium build)
import { launch, checker } from './backend.mjs';
import { serveWs, WS_STUB, ORIGIN, fresh, SESSIONS, FULL, EMPTY } from './ws-stub.mjs';

const { ok, done } = checker();
const browser = await launch();
const TEXT = 'plan a crm';
const SEED = () => ({ sessions: fresh(SESSIONS).slice(0, 1).map((s) => ({ ...s, status: 'idle', agents: 0, requests: 0 })), full: FULL, empty: EMPTY });

// RECORDER: is the normal shell ever on screen (window.__shell)
const RECORDER = () => {
  const rec = { seen: [], sampled: 0, inDom: false };
  window.__shell = rec;
  const look = (why) => {
    rec.sampled++;
    for (const sel of ['.wrap', '#msg', '.side']) {
      const el = document.querySelector(sel);
      if (!el) continue;
      rec.inDom = true;
      const r = el.getBoundingClientRect();
      if (r.width > 0 && r.height > 0 && getComputedStyle(el).visibility !== 'hidden') rec.seen.push({ sel, why });
    }
  };
  new MutationObserver(() => look('mutation')).observe(document, { subtree: true, childList: true, attributes: true });
  // (real frames where __shell is read: only the slow block installs Playwright's clock, and it never reads __shell)
  const tick = () => { look('frame'); if (!document.querySelector('#ws-page') && rec.seen.length < 20) requestAnimationFrame(tick); };
  requestAnimationFrame(tick);
};

// TAKEOVER: window.__takeOverWaits once ws/page.js's takeover asks the loading box whether it is settled (an IME
// composition ended), the moment it would swap but for one: boot.js's handle, wrapped as it is published
const TAKEOVER = () => {
  let v = null;
  Object.defineProperty(window, 'wsLoading', { configurable: true, get: () => v, set: (l) => {
    if (l && !l.__watched) { const s = l.settled; l.settled = () => { window.__takeOverWaits = true; return s.call(l); }; l.__watched = true; }
    v = l;
  } });
};

// CONTROL(plan): GET /ws/state's tries, one step each — 'hold' (until window.__release()), 'throw' (no connection), a status
// (xbind's JSON error) — then answered; plan.sessions: GET/POST /ws/sessions answer 500 until window.__heal()
const CONTROL = (plan) => {
  let release; window.__gate = new Promise((r) => { release = r; }); window.__release = () => release();
  window.__tries = 0; window.__passed = false; window.__broken = !!plan.sessions; window.__heal = () => { window.__broken = false; };
  const raw = window.xbin.fetch;
  window.xbin.fetch = async (u, o = {}) => {
    if (window.__broken && /\/ws\/sessions$/.test(u)) return new Response(JSON.stringify({ error: 'the sessions could not be read' }), { status: 500, headers: { 'Content-Type': 'application/json' } });
    if (/\/ws\/state$/.test(u) && !window.__passed) {
      const step = (plan.state || [])[window.__tries++];
      if (step === 'hold') await window.__gate;
      else if (step === 'throw') throw new TypeError('Failed to fetch');
      else if (typeof step === 'number') return new Response(JSON.stringify({ error: 'partition caps reached' }), { status: step, headers: { 'Content-Type': 'application/json' } });
      window.__passed = true;
    }
    return raw(u, o);
  };
};

async function open(plan, { width = 840, height = 1000, clock = false, before } = {}) {
  const ctx = await browser.newContext({ viewport: { width, height }, colorScheme: 'dark' });
  await serveWs(ctx);
  if (before) await before(ctx);
  await ctx.addInitScript(RECORDER);
  await ctx.addInitScript(WS_STUB, SEED());
  await ctx.addInitScript(CONTROL, plan);
  const page = await ctx.newPage();
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  if (clock) await page.clock.install();
  await page.goto(`${ORIGIN}/`);
  return { ctx, page, errors };
}

const box = (el) => { if (!el) return null; const b = el.getBoundingClientRect(); return [b.x, b.y, b.width, b.height].map(Math.round); };
const loadingNow = (page) => page.evaluate((boxSrc) => {
  const bx = new Function(`return ${boxSrc}`)(); // eslint-disable-line no-new-func
  const root = document.querySelector('#ws-loading');
  if (!root) return null;
  const st = root.querySelector('[role="status"]');
  const btn = st.querySelector('button');
  return {
    status: st.querySelector('.wsp-bt').textContent.trim(), working: st.classList.contains('bx-working'), action: btn.hidden ? '' : btn.textContent.trim(),
    focusable: [...root.querySelectorAll('[aria-hidden="true"]')].flatMap((r) => [...r.querySelectorAll('a, button, input, textarea, select, [tabindex]')]).length,
    inert: root.querySelectorAll('[aria-hidden="true"]').length, send: root.querySelector('.bxc-send').disabled, hint: root.querySelector('#wsl-hint').textContent,
    strip: bx(root.querySelector('.wsp-strip')), ta: bx(root.querySelector('textarea')), focus: document.activeElement === root.querySelector('textarea'),
  };
}, box.toString());
const pageNow = (page) => page.evaluate((boxSrc) => {
  const bx = new Function(`return ${boxSrc}`)(); // eslint-disable-line no-new-func
  const ta = document.querySelector('#ws-page bx-chat-composer textarea');
  const t = window.wsAgentPage ? window.wsAgentPage.testApi() : {};
  return { ws: !!document.querySelector('#ws-page'), loading: !!document.querySelector('#ws-loading'), wrap: !!document.querySelector('.wrap'), title: document.title,
    held: t.loading, sel: t.sel, value: ta ? ta.value : null, start: ta ? ta.selectionStart : -1, end: ta ? ta.selectionEnd : -1, focus: !!ta && document.activeElement === ta,
    disabled: !!ta && ta.disabled, strip: bx(document.querySelector('#ws-page .wsp-strip')), ta: bx(ta), chip: (document.querySelector('.wsp-ctx') || {}).textContent || '',
    banner: (document.querySelector('.wsp-banner.bad') || {}).textContent || '' };
}, box.toString());
const until = async (f, ms = 5000) => { for (const t0 = Date.now(); Date.now() - t0 < ms;) { const v = await f().catch(() => null); if (v) return v; await new Promise((r) => setTimeout(r, 20)); } return null; };
const moved = (a, b) => (a && b ? Math.max(...a.map((v, i) => Math.abs(v - b[i]))) : Infinity);
const swapped = (page) => until(async () => { const p = await pageNow(page); return p.ws && !p.loading && p.value != null ? p : null; });

// ---- held: the loading state, typing, one swap -------------------------------------------------------
for (const [width, height] of [[840, 1000], [432, 800]]) {
  const { ctx, page, errors } = await open({ state: ['hold'] }, { width, height });
  const l = await until(async () => (await page.evaluate(() => window.__tries)) > 0 && loadingNow(page));
  ok(`[${width}] held: the loading state, with the status line and the live line`, !!l && l.status === 'Starting your workspace agent…' && l.working, JSON.stringify(l));
  if (!l) {
    const shell = await page.evaluate(() => window.__shell);
    ok(`[${width}] the normal shell was never on screen`, shell.seen.length === 0, JSON.stringify({ ...shell, seen: shell.seen.slice(0, 3) }));
    await ctx.close();
    continue;
  }
  ok(`[${width}] …inert placeholders nothing can focus, Send waits, the hint`, l.inert >= 2 && l.focusable === 0 && l.send && l.hint === 'Your message stays here while the agent starts.', JSON.stringify(l));
  await page.click('#ws-loading textarea');
  await page.keyboard.type(TEXT);
  await page.keyboard.press('Enter'); // nothing to send yet: no new line, nothing sent
  const before = await loadingNow(page);
  ok(`[${width}] typing works; Enter adds no line and sends nothing`, (await page.$eval('#ws-loading textarea', (t) => t.value)) === TEXT && before.focus
    && (await page.evaluate(() => window.__calls.filter((c) => c.method === 'POST' && /\/message$/.test(c.url)).length)) === 0);
  await page.evaluate(() => window.__release());
  const after = await swapped(page);
  const shell = await page.evaluate(() => window.__shell);
  ok(`[${width}] the normal shell was never on screen`, shell.sampled > 5 && shell.inDom && shell.seen.length === 0, JSON.stringify({ ...shell, seen: shell.seen.slice(0, 3) }));
  ok(`[${width}] released: the workspace agent's page in one swap`, !!after && !after.wrap && after.title === 'Workspace agent' && after.held === false && after.sel != null, JSON.stringify(after));
  ok(`[${width}] …the text, the caret at its end and the focus in its composer`, !!after && after.value === TEXT && after.start === TEXT.length && after.end === TEXT.length && after.focus, JSON.stringify(after));
  ok(`[${width}] …the strip and the box where they were`, !!after && moved(before.strip, after.strip) === 0 && moved(before.ta, after.ta) === 0, `${JSON.stringify([before.strip, before.ta])} → ${JSON.stringify(after && [after.strip, after.ta])}`);
  ok(`[${width}] no page errors`, errors.length === 0, errors.join(' | '));
  await ctx.close();
}

// ---- the chrome's early context: the keys in the box, the chip after ------------------------------------
{
  const { ctx, page, errors } = await open({ state: ['hold'] }, { width: 432, height: 800 });
  await until(async () => (await page.evaluate(() => window.__tries)) > 0 && loadingNow(page));
  await page.evaluate(() => window.postMessage({ type: 'xbin:agent-context', tile: 'apps/orders' }, '*')); // (at the top level the page frames itself)
  const l = await until(async () => { const s = await loadingNow(page); return s && s.focus ? s : null; });
  ok('the dock opened to type (xbin:agent-context): the loading box takes the keys', !!l);
  await page.keyboard.type('add a total');
  await page.evaluate(() => window.__release());
  const after = await swapped(page);
  ok('…after the swap: the chip about the tile, the text and the focus in the composer', !!after && /About/.test(after.chip) && /orders/i.test(after.chip) && after.value === 'add a total' && after.focus, JSON.stringify(after));
  ok('no page errors (context)', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

// ---- an IME composition is never cut short -----------------------------------------------------------------
{
  const { ctx, page, errors } = await open({ state: ['hold'] }, { width: 840, height: 1000, before: (c) => c.addInitScript(TAKEOVER) });
  const l0 = await until(async () => (await page.evaluate(() => window.__tries)) > 0 && loadingNow(page));
  ok('(IME) the loading state to type into', !!l0);
  if (l0) await page.click('#ws-loading textarea');
  await page.keyboard.type('crm ');
  const cdp = await ctx.newCDPSession(page);
  await page.evaluate(() => { window.__ime = []; const t = document.querySelector('#ws-loading textarea'); for (const k of ['compositionstart', 'compositionend']) t?.addEventListener(k, () => window.__ime.push(k)); });
  await cdp.send('Input.imeSetComposition', { text: 'かn', selectionStart: 2, selectionEnd: 2 });
  ok('(an IME composition runs in the loading box)', (await page.evaluate(() => window.__ime.join())) === 'compositionstart');
  await page.evaluate(() => window.__release());
  // the page is ready: its boot is through and its takeover asked the box (TAKEOVER), the point it would swap at but for
  // the composition; then two rendered frames (this context has no fake clock): still the loading state
  const waits = await until(() => page.evaluate(() => window.__takeOverWaits === true));
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
  const mid = await pageNow(page);
  ok('the page is ready but the composition runs: the loading state stays, nothing swapped under it', !!waits && mid.loading && mid.held === true, JSON.stringify({ waits, ...mid }));
  await cdp.send('Input.insertText', { text: 'かな' });
  const after = await swapped(page);
  ok('…it ended: one swap, the committed text whole in the composer, the caret after it', !!after && after.value === 'crm かな' && after.start === 'crm かな'.length && after.focus
    && (await page.evaluate(() => window.__ime.join())) === 'compositionstart,compositionend', JSON.stringify(after));
  ok('no page errors (IME)', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

// ---- slow is not normal: failures past the old budget, on a fake clock -----------------------------------
{
  const { ctx, page, errors } = await open({ state: ['throw', 'throw', 'throw', 503, 503, 503, 'hold'] }, { clock: true });
  const tries = () => page.evaluate(() => window.__tries);
  const said = (re) => until(async () => { const s = await loadingNow(page); return s && re.test(s.status) ? s : null; });
  const next = (k) => until(async () => { if ((await tries()) >= k) return true; await page.clock.fastForward(1000); return false; }, 10000);
  const off = await said(/^No connection to xbind\./);
  ok('no connection: said in words, with Try again, no live line', !!off && off.action === 'Try again' && !off.working, JSON.stringify(off));
  await next(4);
  const ref = await said(/^xbind could not start your workspace agent: partition caps reached\./);
  ok('a 503: xbind\'s words, with Try again', !!ref && ref.action === 'Try again', JSON.stringify(ref));
  await next(5);
  await said(/^xbind could not start/);
  ok('five tries that decided nothing (the old page gave up after four): still the workspace agent\'s', (await tries()) === 5 && !!(await loadingNow(page)) && !(await page.evaluate(() => { const w = document.querySelector('.wrap'); return !!w && w.getBoundingClientRect().height > 0; })));
  if (await page.$('#ws-loading [role="status"] button:not([hidden])')) await page.click('#ws-loading [role="status"] button');
  ok('Try again asks at once', !!(await until(async () => (await tries()) >= 6, 2000)));
  await next(7);
  await page.clock.fastForward(21000);
  const slow = await said(/^Still starting your workspace agent\./);
  ok('a try held past 20 s: taking longer, said with why, the live line on', !!slow && slow.working && !slow.action && /compile/.test(slow.status), JSON.stringify(slow));
  await page.evaluate(() => window.__release());
  const after = await until(async () => { const p = await pageNow(page); return p.ws && !p.loading ? p : null; });
  ok('…released: the workspace agent\'s page', !!after && !after.wrap && after.title === 'Workspace agent', JSON.stringify(after));
  ok('no page errors (slow)', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

// ---- the page's module fails to load: said, with Reload ------------------------------------------------------
{
  const { ctx, page } = await open({ state: [] }, { before: (c) => c.route(`${ORIGIN}/ws/page.js`, (r) => r.fulfill({ status: 404, body: '' })) });
  const l = await until(async () => { const s = await loadingNow(page); return s && /did not load/.test(s.status) ? s : null; });
  ok('ws/page.js did not load: the loading state says so, with Reload, no live line', !!l && l.action === 'Reload' && !l.working && /^The workspace agent’s page did not load: .*Reload to try again\.$/.test(l.status), JSON.stringify(l));
  await ctx.close();
}

// ---- a boot that fails: the page and its banner, the text handed over and kept --------------------------------
{
  const { ctx, page } = await open({ state: ['hold'], sessions: true });
  if (await until(async () => (await page.evaluate(() => window.__tries)) > 0 && loadingNow(page))) await page.click('#ws-loading textarea');
  await page.keyboard.type(TEXT);
  await page.evaluate(() => window.__release());
  const after = await swapped(page);
  ok('a failed boot: the page with its banner, the text in its (disabled) composer', !!after && /could not/.test(after.banner) && after.value === TEXT && after.disabled, JSON.stringify(after));
  await page.evaluate(() => window.__heal());
  if (await page.$('.wsp-banner.bad button')) await page.click('.wsp-banner.bad button');
  const again = await until(async () => { const p = await pageNow(page); return p.sel != null && !p.disabled && p.value === TEXT ? p : null; });
  ok('…Try again: the session opens with the text as its draft', !!again, JSON.stringify(await pageNow(page)));
  await ctx.close();
}

await browser.close();
done('ws-loading');
