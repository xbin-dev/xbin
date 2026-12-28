// hack/ui-harness/passes/inbox-kit.js — what the inbox's passes share
// (inbox.js, inbox-stands.js): a tile's own page notifying its person on the
// real routes, the person's rows as xbind has them, a shell with the inbox
// read, what stands in it.
const { URL, sleep, login, sh, waitFor, openShell, usePersonalScreen, tileFrame } = require('../lib');

const API = `${URL}/api/xbin`;
const CHIP = 'bx-shell .top button.chip.inbox';
const PANEL = 'bx-shell bx-inbox';
const POPS = 'bx-shell bx-inbox-popups';

// until(fn, label): fn's truthy value; its last one in the failure's words
async function until(fn, label, timeout = 15000) {
  const end = Date.now() + timeout;
  let last;
  for (;;) {
    try { last = await fn(); } catch (e) { last = e.message; if (Date.now() > end) throw e; await sleep(100); continue; }
    if (last) return last;
    if (Date.now() > end) throw new Error(`timed out: ${label}`);
    await sleep(100);
  }
}
const soft = (p) => p.then((v) => v, () => null);

// notify(page, tile, body): the tile's own page notifies its person (a frontend's POST /notify); call(page, tile, path, body): any other call of it
async function call(page, tile, path, body) {
  const f = await tileFrame(page, tile);
  // its page's client first (a fresh instance builds and loads the tile while the pass goes on); polled, not on
  // animation frames: a frame below the fold gets none
  await f.waitForFunction(() => !!(window.xbin && window.xbin.fetch), null, { timeout: 20000, polling: 100 });
  return f.evaluate(async ([p, b]) => {
    const r = await window.xbin.fetch(`/api/xbin${p}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(b) });
    return { status: r.status, body: await r.json().catch(() => null) };
  }, [path, body]);
}
const notify = (page, tile, body) => call(page, tile, '/notify', { user: 'admin', ...body });

// rows(ctx, q): the person's rows as xbind answers their browser; row(ctx, id): one
async function rows(ctx, q = 'view=all&limit=500') {
  const r = await ctx.request.get(`${API}/notifications?${q}`);
  return r.ok() ? (await r.json()).items || [] : [];
}
const row = async (ctx, id) => (await rows(ctx)).find((x) => x.id === id) || null;
const counts = async (ctx) => (await ctx.request.get(`${API}/notifications/counts`)).json();
const clean = (ctx) => ctx.request.post(`${API}/notifications/dismiss`, { data: { all: true } });

/** shell(browser, opts): a person's shell on their own screen, their inbox read. opts.who: [name, password] (admin). */
async function shell(browser, { who = ['admin', 'admin'], ...opts } = {}) {
  const S = await login(browser, ...who, { viewport: { width: 1440, height: 900 }, ...opts });
  await openShell(S.page);
  await usePersonalScreen(S.page);
  await waitFor(S.page, (t) => t.inboxChip === 'shown' && t.inbox()?.state === 'ready', null, { timeout: 20000, label: 'the inbox read' });
  return S;
}

const ib = (page, fn, arg) => sh(page, (t, a) => new Function('i', 'arg', `return (${a.f})(i, arg)`)(t.inbox(), a.arg), { f: fn.toString(), arg: arg ?? null });
/** pops(page): the pop-ups drawn, in order: [{id, title, level, needs, whole}]. */
const pops = (page) => sh(page, (t) => t.inboxPopups()?.shown() ?? []);
const more = (page) => sh(page, (t) => t.inboxPopups()?.more ?? 0);
const has = async (page, id) => (await pops(page)).some((p) => p.id === id);
const pop = (page, id) => page.locator(`${POPS} [data-pop="${id}"]`);
const chipCount = async (page) => { const c = page.locator(`${CHIP} [data-inbox-count]`); return (await c.count()) ? Number((await c.innerText()).trim()) : 0; };
// a tile's window to the front: its title bar pressed
const toFront = async (page, p) => { await page.locator(`.card[data-path="${p}"] .head`).first().dispatchEvent('pointerdown', { button: 0, isPrimary: true, pointerId: 1 }); await page.mouse.up(); };

module.exports = { API, CHIP, PANEL, POPS, until, soft, call, notify, rows, row, counts, clean, shell, ib, pops, more, has, pop, chipCount, toFront };
