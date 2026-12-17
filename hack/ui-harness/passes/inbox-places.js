// hack/ui-harness/passes/inbox-places.js — the inbox pass's second half
// (D347, the web inbox's follow-ups; inbox.js runs these):
//   conversation  a workspace agent's row (xbin/agent#c=<id>) opens the dock
//                 ON that conversation: the dock closed and never opened, its
//                 page still loading — told once it has loaded; the dock open
//                 on another — told at once, no reload; closed again — told;
//                 /xbin/agent#c=<id>, the link as a plain page follows it;
//   job           a scheduled job's row (agent-jobs/<job>) opens the tile's
//                 Scheduled tab ON that job — open, its row scrolled into the
//                 tab's view and focused — and again after the person closed
//                 it; another job's row moves to that job;
//   door          a tile agent's notify_user row (sender tile, link and group
//                 agent/<session>) is listed under its tile, the session its
//                 place; Mute caps the tile; opening it asks for the session;
//   topBar        the phone top bar at 320, 360, 390 and 430 px: the mark
//                 alone, every chip whole, nothing clipped or overlapping
//                 (the bell at 99+, the agent chip with its count; a
//                 workspace's long title too);
//   pointer       a shell without the chip (its hook removed from the shell
//                 copy, as a scaffold from before it has none) shows xbind's
//                 one alert naming /xbin/inbox, while an important row is
//                 unread; a shell with the chip never does; Dismiss ends it
//                 for good; another person's ends when they open /xbin/inbox;
//   gone          a row of a tile switched off, and of one deleted (D351):
//                 kept and marked; the shell lands as on any row (no frame,
//                 the route strip says why); /xbin/inbox says it in one line;
//                 xbind's row about the delete opens the admin console at
//                 #deleted=<id>.
// The rows of the first three are served beside the real ones (a Playwright
// route on GET /notifications): their shape is exact, their targets real.
const path = require('path');
const { URL, OUT, fs, sleep, THEME, login, closeCtx, settle, sh, fr, waitFor, openShell, usePersonalScreen, shot } = require('../lib');
const { fakeDelegation } = require('./agentchrome');

const CHIP = 'bx-shell .top button.chip.inbox';
const PANEL = 'bx-shell bx-inbox';
const NOW = () => Math.floor(Date.now() / 1000);
const SHOTS = process.env.INBOX_SHOTS || OUT;
async function until(fn, label, timeout = 15000) {
  const end = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out: ${label}`);
    await sleep(100);
  }
}
const soft = (p) => p.then((v) => v, () => null);
// snap(page, name): the pass's screenshot, and a copy in INBOX_SHOTS when set (a green run's directory goes)
async function snap(page, name) {
  await shot(page, name, { fullPage: false });
  if (process.env.INBOX_SHOTS) { fs.mkdirSync(SHOTS, { recursive: true }); await page.screenshot({ path: path.join(SHOTS, `${name}.png`) }); }
}
let n = 0;
const row = (x) => {
  const t = NOW() - 60 * ++n;
  return { id: `n_place${String(n).padStart(4, '0')}`, ref: `place-${n}`, kind: 'tile.x', body: '', level: 'normal', state: 'unread', at: t, created: t, updated: t, count: 1, seq: 900000 + n, via: '', ...x };
};

// serve(ctx, rows, counts?): GET /notifications answers these beside the person's real rows (a list, never a sweep)
async function serve(ctx, extra, counts = null) {
  await ctx.route('**/api/xbin/notifications?*', async (r) => {
    const q = new globalThis.URL(r.request().url()).searchParams;
    const res = await r.fetch();
    const j = await res.json().catch(() => ({}));
    if (q.has('since') || q.get('view') === 'history') return r.fulfill({ response: res, json: counts ? { ...j, counts: { ...j.counts, ...counts } } : j });
    return r.fulfill({ response: res, json: { ...j, items: [...extra(), ...(j.items || [])], ...(counts ? { counts: { ...j.counts, ...counts } } : {}) } });
  });
}

async function shell(browser, opts = {}) {
  const S = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 }, ...opts });
  return S;
}
async function ready(page) {
  await openShell(page);
  await usePersonalScreen(page);
  await waitFor(page, (t) => t.inboxChip === 'shown', null, { timeout: 20000, label: 'the inbox chip' });
  await waitFor(page, (t) => t.inbox()?.state === 'ready', null, { label: 'the inbox read' });
}
// openRow(page, id): the panel open, the row clicked
async function openRow(page, id) {
  if (!(await page.locator(`${PANEL} .win`).count())) await page.locator(CHIP).click();
  await page.locator(`${PANEL} .row .open[data-id="${id}"]`).click();
}

// ---- a conversation of the workspace agent ----
// The dock frames the agent's page: here a tile's (the faked state names it as the person's agent), which records
// what the chrome tells it (an init script runs in every frame) and loads 1.5 s late — a page still starting.
const PAGE_TILE = 'apps/leads';
async function conversation(browser, check) {
  const S = await shell(browser);
  const { ctx, page } = S;
  try {
    const D = await fakeDelegation(ctx);
    D.state.agent = PAGE_TILE;
    await ctx.addInitScript(() => {
      window.__conv = [];
      window.addEventListener('message', (e) => { if (e.source === window.parent && e.data && e.data.type === 'xbin:agent-conversation') window.__conv.push(e.data.id); });
    });
    await ctx.route(`**/c/${PAGE_TILE}/**`, async (r) => { if (r.request().resourceType() === 'document') await sleep(1500); return r.fallback(); });
    const c12 = row({ sender: 'wsagent', source: 'wsagent', tile: '', group: { key: 'xbin/agent', title: 'Your workspace agent' }, kind: 'agent.done', title: 'Workspace agent finished', body: 'The report is ready.', link: 'xbin/agent#c=1099511627790' });
    const c34 = row({ sender: 'wsagent', source: 'wsagent', tile: '', group: { key: 'xbin/agent', title: 'Your workspace agent' }, kind: 'agent.ask', title: 'Question from your workspace agent', body: 'Open the agent to answer.', link: 'xbin/agent#c=34', needs: true });
    await serve(ctx, () => [c12, c34]);
    await ready(page);
    await page.waitForSelector('bx-shell button.chip.agent');
    check(await page.locator('bx-shell bx-agent-dock').count() === 0, 'the dock was never opened: no dock, no page yet');
    const dockFrame = async () => { const h = await page.locator('bx-shell bx-agent-dock iframe').elementHandle({ timeout: 10000 }); return h && h.contentFrame(); };
    const told = async (f) => (f ? f.evaluate(() => window.__conv).catch(() => null) : null);
    // closed, its page still loading: told once it has loaded
    await openRow(page, c12.id);
    const f1 = await soft(until(async () => { const f = await dockFrame(); const v = await told(f); return v && v.length ? f : null; }, 'the page told', 20000));
    const said1 = await told(f1);
    check(!!f1 && JSON.stringify(said1) === '["1099511627790"]' && await page.locator('bx-shell bx-agent-dock[open]').count() === 1,
      `a conversation's row: the dock opens and its page, once loaded, is told that conversation, once (${JSON.stringify(said1)})`);
    check(await page.locator(`${PANEL} .win`).count() === 0, '…the panel closed');
    // open on another: told at once, the same page (no reload: what it was told before is still there)
    await openRow(page, c34.id);
    const said2 = await soft(until(async () => { const v = await told(f1); return v && v.length === 2 ? v : null; }, 'told again'));
    check(JSON.stringify(said2) === '["1099511627790","34"]', `the dock open on one conversation: another's row tells the same page at once (${JSON.stringify(said2 || await told(f1))})`);
    // closed: told when it opens again
    await page.locator('bx-shell button.chip.agent').click();
    await soft(until(async () => (await page.locator('bx-shell bx-agent-dock[open]').count()) === 0, 'dock closed'));
    await openRow(page, c12.id);
    const said3 = await soft(until(async () => { const v = await told(f1); return v && v.length === 3 ? v : null; }, 'told a third time'));
    check(JSON.stringify(said3) === '["1099511627790","34","1099511627790"]' && await page.locator('bx-shell bx-agent-dock[open]').count() === 1,
      `the dock closed: the row opens it on that conversation (${JSON.stringify(said3 || await told(f1))})`);
    await snap(page, `inbox-conversation-${THEME}`);
    // the plain link: /xbin/agent#c=<id> (the row's href, and a push link opened in a browser)
    const P = await ctx.newPage();
    try {
      await P.goto(`${URL}/xbin/agent#c=56`);
      const h = await P.locator('bx-agent-dock iframe').elementHandle({ timeout: 15000 });
      const f = h && await h.contentFrame();
      const v = await soft(until(async () => { const x = f && await f.evaluate(() => window.__conv).catch(() => null); return x && x.length ? x : null; }, '/xbin/agent told'));
      check(JSON.stringify(v) === '["56"]', `/xbin/agent#c=56 tells the agent's page that conversation (${JSON.stringify(v)})`);
      const href = await page.evaluate(async () => (await import('/vendor/inbox-model.js')).targetOf({ link: 'xbin/agent#c=56' }).href);
      check(href === '/xbin/agent#c=56', `a conversation row's link as a plain page follows it: ${href}`);
    } finally { await P.close(); }
  } finally { await closeCtx(ctx, page); }
}

// ---- a scheduled job ----
const JOB_TILE = 'apps/crawler';
async function job(browser, check) {
  const S = await shell(browser, { viewport: { width: 1400, height: 900 } });
  const { ctx, page } = S;
  const API = `${URL}/api/xbin`;
  const made = [];
  try {
    // a short window (its saved box): the last of the jobs is below the tab's fold
    await ctx.request.put(`${API}/prefs/${encodeURIComponent(`term:${JOB_TILE.replace(/\//g, ':')}`)}`, { data: { open: false, pop: { dx: 24, dy: 44, w: 640, h: 260 } } });
    for (let i = 0; i < 8; i++) {
      const r = await ctx.request.post(`${API}/agent/jobs`, { data: { tile: JOB_TILE, name: `Inbox job ${String(i).padStart(2, '0')}`, cadence: '0 3 * * 1-5', prompt: `Job ${i}: report.`, state: 'off' } });
      const b = await r.json().catch(() => null);
      if (b && b.id) made.push(b);
    }
    check(made.length === 8, `eight jobs made on ${JOB_TILE} (${made.length})`);
    const [first, target] = [made[0], made[made.length - 1]];
    const jr = (j) => row({ sender: 'xbin', source: 'xbin', tile: JOB_TILE, group: { key: `agent-jobs/${j.id}`, title: j.name }, kind: 'agent.turn', title: `${j.name}: switched off`, body: 'skipped three times in a row', link: `agent-jobs/${j.id}` });
    const rT = jr(target), rF = jr(first);
    await serve(ctx, () => [rT, rF]);
    await ready(page);
    const jobs = page.locator(`bx-frame[src="${JOB_TILE}"] bx-agent-jobs:not([compact])`);
    const view = (id) => jobs.evaluate((el, id) => {
      const r = el.shadowRoot.querySelector(`tr.jrow[data-job="${id}"]`), h = el.getBoundingClientRect(), b = r && r.getBoundingClientRect();
      return { opened: el.testApi().opened, detail: !!el.shadowRoot.querySelector(`tr.jdet[data-detail="${id}"]`), inView: !!b && b.top >= h.top - 1 && b.bottom <= h.bottom + 1 && b.height > 0,
        focused: el.shadowRoot.activeElement === r, scrolled: el.scrollTop };
    }, id);
    await openRow(page, rT.id);
    const v1 = await soft(until(async () => { const v = await view(target.id); return v.opened === target.id && v.inView ? v : null; }, 'the job open, in view', 20000));
    const layout = await fr(page, JOB_TILE, (f) => f.layout);
    check(!!v1 && v1.detail && v1.scrolled > 0 && layout === 'jobs', `a job's row opens the tile's Scheduled tab ON that job: open, its row scrolled into view (${JSON.stringify(v1 || await soft(view(target.id)))}; ${layout})`);
    check(!!v1 && v1.focused, '…its row has the keyboard');
    await snap(page, `inbox-job-${THEME}`);
    // the person closes it; the same row lands on it again
    await soft(jobs.locator(`tr.jrow[data-job="${target.id}"]`).click({ timeout: 5000 }));
    await soft(until(async () => (await view(target.id)).opened === '', 'closed by hand'));
    await openRow(page, rT.id);
    const v2 = await soft(until(async () => { const v = await view(target.id); return v.opened === target.id ? v : null; }, 'open again'));
    check(!!v2 && v2.detail && v2.inView, `closed by hand, the same row opens it again (${JSON.stringify(v2 || await soft(view(target.id)))})`);
    // another job's row: that job
    await openRow(page, rF.id);
    const v3 = await soft(until(async () => { const v = await view(first.id); return v.opened === first.id && v.inView ? v : null; }, 'the other job'));
    check(!!v3, `another job's row moves to that job (${JSON.stringify(v3 || await soft(view(first.id)))})`);
    check(await sh(page, (t) => t.routeMessage) == null, 'no "can\'t be shown" strip');
  } finally {
    for (const j of made) await ctx.request.delete(`${API}/agent/jobs/${encodeURIComponent(j.id)}`).catch(() => {});
    await fr(page, JOB_TILE, (f) => f.closeTerminal()).catch(() => {});
    await sh(page, (t) => t.flushSave()).catch(() => {});
    await ctx.request.delete(`${API}/prefs/${encodeURIComponent(`term:${JOB_TILE.replace(/\//g, ':')}`)}`).catch(() => {});
    await closeCtx(ctx, page);
  }
}

// ---- a tile agent's notify_user (the door): the tile's row, opening its session ----
async function door(browser, check) {
  const S = await shell(browser);
  const { ctx, page } = S;
  const API = `${URL}/api/xbin`;
  try {
    const d = row({ sender: 'tile', source: JOB_TILE, tile: JOB_TILE, group: { key: 'agent/s_door77', title: 'fix the export' }, kind: 'tile.notify', title: 'The nightly export failed', body: '3 rows were rejected', link: 'agent/s_door77' });
    await serve(ctx, () => [d]);
    await ready(page);
    await page.locator(CHIP).click();
    await page.locator(`${PANEL} .row .open[data-id="${d.id}"]`).waitFor();
    const drawn = (await sh(page, (t) => t.inbox().drawn())).find((x) => x.id === d.id);
    check(drawn && drawn.section === JOB_TILE && drawn.group === 'agent/s_door77', `a door row is listed under its tile, the session its place (${JSON.stringify(drawn)})`);
    const place = await page.locator(`${PANEL} .gh[data-group="agent/s_door77"] .name`).innerText().catch(() => '');
    check(place === 'fix the export', `…the place named as the session (${place})`);
    await page.locator(`${PANEL} [data-mute="${JOB_TILE}"]`).click();
    const capped = await soft(until(async () => ((await (await ctx.request.get(`${API}/notifications/prefs`)).json()).sources || {})[JOB_TILE] === 'quiet', 'capped'));
    check(!!capped, 'Mute on its source caps the tile (quiet), as for any of the tile\'s rows');
    await page.locator(`${PANEL} [data-mute="${JOB_TILE}"]`).click();
    const lifted = await soft(until(async () => !((await (await ctx.request.get(`${API}/notifications/prefs`)).json()).sources || {})[JOB_TILE], 'lifted'));
    check(!!lifted, '…and Unmute lifts it');
    await page.locator(`${PANEL} .row .open[data-id="${d.id}"]`).click();
    const msg = await soft(until(async () => { const m = await sh(page, (t) => t.routeMessage); return m && m.length ? m : null; }, 'the session asked for'));
    check(!!msg && /session in this link isn.t one of yours on apps\/crawler/.test(msg.join(' ')), `opening it asks the tile's window for the session (a served one, not real: said so) (${JSON.stringify(msg)})`);
  } finally {
    await ctx.request.put(`${API}/notifications/prefs`, { data: {} }).catch(() => {});
    // nothing left for the next part: the window the session link opened, and its saved state
    await fr(page, JOB_TILE, (f) => f.closeTerminal()).catch(() => {});
    await sh(page, (t) => t.flushSave()).catch(() => {});
    await ctx.request.delete(`${API}/prefs/${encodeURIComponent(`term:${JOB_TILE.replace(/\//g, ':')}`)}`).catch(() => {});
    await closeCtx(ctx, page);
  }
}

// ---- the phone top bar ----
// every item of the bar as drawn: its box — the logo's as wide as what it draws (a squeezed logo's mark spills
// under its neighbours) — and whether its contents are cut (scroll width past its box)
const barNow = (page) => sh(page, () => {
  const top = document.querySelector('bx-shell').shadowRoot.querySelector('.top');
  const shown = (el) => { const cs = getComputedStyle(el); return cs.display !== 'none' && cs.visibility !== 'hidden' && cs.position !== 'absolute' && cs.position !== 'fixed'; };
  const items = [...top.children].filter((el) => shown(el) && (el.getBoundingClientRect().width > 0 || el.scrollWidth > 0)).map((el) => {
    let r = el.getBoundingClientRect(), l = r.left, rr = r.right;
    if (el.classList.contains('logo')) for (const c of el.children) if (shown(c)) { const b = c.getBoundingClientRect(); if (b.width) { l = Math.min(l, b.left); rr = Math.max(rr, b.right); } }
    return { what: `${el.localName}${el.className && typeof el.className === 'string' ? '.' + el.className.trim().split(/\s+/).join('.') : ''}`, l, r: rr, cut: el.scrollWidth > el.clientWidth + 1 };
  });
  const logo = top.querySelector('.logo svg.lockup, .logo img.mark, .logo svg.mark');
  const lr = logo && logo.getBoundingClientRect();
  return { width: innerWidth, items, mark: lr ? { w: Math.round(lr.width), h: Math.round(lr.height) } : null, words: [...top.querySelectorAll('.logo .ws-title, .logo svg.word')].filter((e) => getComputedStyle(e).display !== 'none').length };
});
const barProblems = (b) => {
  const out = [];
  for (const it of b.items) {
    if (it.l < -0.5 || it.r > b.width + 0.5) out.push(`${it.what} outside the bar (${Math.round(it.l)}–${Math.round(it.r)})`);
    if (it.cut) out.push(`${it.what} clipped`);
  }
  for (let i = 1; i < b.items.length; i++) if (b.items[i].l < b.items[i - 1].r - 0.5) out.push(`${b.items[i].what} overlaps ${b.items[i - 1].what}`);
  return out;
};
async function topBar(browser, check) {
  const dir = path.join(SHOTS, 'topbar');
  fs.mkdirSync(dir, { recursive: true });
  for (const width of [320, 360, 390, 430]) {
    const S = await shell(browser, { viewport: { width, height: 760 }, isMobile: true, hasTouch: true, deviceScaleFactor: 2 });
    const { ctx, page } = S;
    try {
      const D = await fakeDelegation(ctx);
      D.state.agent = PAGE_TILE;
      D.requests.push({ id: 'aaaaaaaaaaaaaaaaaaaaaaa1', user: 'admin', agent: 'system/agent', kind: 'call', method: 'POST', target: '/api/apps/crawler/x', tile: JOB_TILE, summary: 'x', state: 'pending', created: new Date().toISOString(), expires: new Date(Date.now() + 864e5).toISOString() });
      await serve(ctx, () => [], { unread: 120, needs: 2 }); // the bell at its widest: 99+, the needs-you mark
      await ready(page);
      await page.waitForSelector('bx-shell button.chip.agent');
      await sleep(400);
      const b = await barNow(page);
      const bad = barProblems(b);
      check(!bad.length && b.mark && b.mark.w === 24 && b.mark.h === 24 && b.words === 0, `${width} px: the mark alone, every chip whole, nothing clipped or overlapping (${bad.join('; ') || 'ok'}; mark ${JSON.stringify(b.mark)}, ${b.items.length} items: ${b.items.map((x) => x.what.split('.').slice(0, 3).join('.')).join(' ')})`);
      const names = await sh(page, () => [...document.querySelector('bx-shell').shadowRoot.querySelectorAll('.top a.chip.glyph, .top button.chip.glyph')].map((e) => e.textContent.trim()));
      check(JSON.stringify(names) === '["settings","docs","sign out"]', `${width} px: settings, docs and sign out drawn as their glyphs, still named for a screen reader (${JSON.stringify(names)})`);
      await page.screenshot({ path: path.join(dir, `w${width}-${THEME}.png`), clip: { x: 0, y: 0, width, height: 120 } });
      if (width === 320) { // a workspace's own long title: it goes too, the workspace's mark stays
        await ctx.request.put(`${URL}/api/xbin/branding`, { data: { title: 'Northwind Trading Company Operations Workspace' } });
        await page.reload();
        await ready(page);
        await sleep(400);
        const bb = await barNow(page);
        const bad2 = barProblems(bb);
        check(!bad2.length && bb.words === 0 && bb.mark, `320 px, a workspace's long title: its mark alone, nothing clipped (${bad2.join('; ') || 'ok'})`);
        await page.screenshot({ path: path.join(dir, `w${width}-branded-${THEME}.png`), clip: { x: 0, y: 0, width, height: 120 } });
        await ctx.request.put(`${URL}/api/xbin/branding`, { data: { title: '' } });
      }
    } finally { await closeCtx(ctx, page); }
  }
  // the desktop keeps its words: the lockup whole, the chips' labels
  const W = await shell(browser);
  try {
    await ready(W.page);
    const b = await barNow(W.page);
    const words = await sh(W.page, () => [...document.querySelector('bx-shell').shadowRoot.querySelectorAll('.top .chip.glyph')].map((e) => { const l = e.querySelector('.lbl'); return l && l.getBoundingClientRect().width > 8 && getComputedStyle(e.querySelector('bx-icon')).display === 'none'; }));
    check(b.mark && b.mark.w > 60 && words.length === 3 && words.every(Boolean), `1440 px: the mark and wordmark, the chips in words (${JSON.stringify(b.mark)}, ${JSON.stringify(words)})`);
  } finally { await closeCtx(W.ctx, W.page); }
}

// ---- the one pointer for a shell without the chip ----
const NO_CHIP = `import { nothing } from 'lit';
// shell/shell-inbox.js with its hook removed: a shell from before the inbox's chip (D347), as the harness makes one
export const followInbox = () => () => {};
export const inboxChip = () => nothing;
export const inboxLayer = () => nothing;
export const inboxTestApi = () => ({ get inboxChip() { return 'hidden'; } });
export const shownAlert = () => true;
export const openInbox = () => {};
`;
async function notifySelf(page, tile, user, body) {
  await page.goto(`${URL}/c/${tile}/`);
  await page.waitForFunction(() => !!(window.xbin && window.xbin.fetch), null, { timeout: 20000, polling: 100 });
  return page.evaluate(async (b) => {
    const r = await window.xbin.fetch('/api/xbin/notify', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(b) });
    return { status: r.status, body: await r.json().catch(() => null) };
  }, { user, ...body });
}
const pointerAlert = async (ctx) => ((await (await ctx.request.get(`${URL}/api/xbin/alerts`)).json()).alerts || []).find((a) => a.kind === 'inbox-page') || null;
async function pointer(browser, check) {
  const S = await shell(browser);
  const { ctx, page } = S;
  try {
    const n1 = await notifySelf(page, 'apps/pinned', 'admin', { title: 'Contract expires today', body: 'sign before 17:00', level: 'important', collapseId: 'pointer-1' });
    check(n1.status === 202 && n1.body?.level === 'important', `an important row for admin (${JSON.stringify(n1)})`);
    const a = await soft(until(() => pointerAlert(ctx), 'the alert raised'));
    check(!!a && a.dismiss === '/notifications/page/dismiss' && a.message.includes('/xbin/inbox') && !a.message.includes('·'), `GET /alerts carries the one alert naming /xbin/inbox, with its Dismiss (${JSON.stringify(a)})`);
    // a shell with the chip leaves it out (its first read of the alerts has answered)
    const loaded = page.waitForResponse((r) => r.url().endsWith('/api/xbin/alerts'), { timeout: 20000 });
    await ready(page);
    await loaded;
    await sleep(300);
    check(await page.locator('bx-shell .alerts .alert[data-kind="inbox-page"]').count() === 0 && await page.locator(CHIP).count() === 1, 'a shell with the chip never shows it');
    // a shell without the chip: the shell copy's hook removed
    await ctx.route('**/shell/shell-inbox.js', (r) => r.fulfill({ contentType: 'text/javascript', body: NO_CHIP }));
    await page.goto(`${URL}/`);
    await openShell(page);
    await usePersonalScreen(page);
    const banner = page.locator('bx-shell .alerts .alert[data-kind="inbox-page"]');
    await soft(banner.waitFor({ timeout: 20000 }));
    const text = (await banner.count()) ? await banner.innerText() : '';
    check(await page.locator(CHIP).count() === 0 && text.includes('/xbin/inbox'), `a shell without the chip shows it, by the code every shell has: its words name /xbin/inbox (${text.slice(0, 160)})`);
    await snap(page, `inbox-pointer-${THEME}`);
    if (await banner.count()) await banner.locator('button.dismiss').click(); // (none: said above, and the rest goes on)
    const gone = await soft(until(async () => !(await pointerAlert(ctx)) && (await banner.count()) === 0, 'dismissed'));
    check(!!gone, 'its Dismiss ends it: gone from the banner and from GET /alerts');
    await notifySelf(page, 'apps/pinned', 'admin', { title: 'Another important one', level: 'important', collapseId: 'pointer-2' });
    await sleep(300);
    check(!(await pointerAlert(ctx)), 'never again for this person, whatever arrives after');
  } finally { await closeCtx(ctx, page); }
  // another person: opening /xbin/inbox ends it
  const P = await login(browser, 'dev1', 'devpass123', { viewport: { width: 1440, height: 900 } });
  try {
    const n2 = await notifySelf(P.page, 'apps/dev1-notes', 'dev1', { title: 'Your answer is needed', needs: true, collapseId: 'pointer-3' });
    check(n2.status === 202, `dev1: a row that waits for them (${JSON.stringify(n2)})`);
    const a2 = await soft(until(() => pointerAlert(P.ctx), 'dev1 alert'));
    check(!!a2, 'dev1: the alert raised by a row that waits for them');
    await P.page.goto(`${URL}/xbin/inbox`);
    await P.page.locator('bx-inbox[page] .win').waitFor();
    const ended = await soft(until(async () => !(await pointerAlert(P.ctx)), 'ended by the page'));
    check(!!ended, 'dev1 opens /xbin/inbox: the alert ends for them, for good');
  } finally { await closeCtx(P.ctx, P.page); }
}

// ---- a tile switched off, a tile deleted (D351) ----
// Two fresh tiles notify admin; one is disabled, the other deleted (POST /tiles/delete as an admin). Their rows
// stay listed and readable, each marked beside its source — "switched off", "deleted" (an admin reads the
// record). In the shell opening one lands as any row does: no card and no frame of the tile, the route strip
// says why. On /xbin/inbox opening one says it in one line and stays on the page, the row read. xbind's row
// about a deleted tile (link c/tiles/admin/#deleted=<id>, served beside the real ones) opens the admin
// console at that fragment.
const rowsOf = async (ctx) => { const r = await ctx.request.get(`${URL}/api/xbin/notifications?view=all&limit=500`); return r.ok() ? (await r.json()).items || [] : []; };
const drawnOf = (page) => sh(page, (t) => t.inbox()?.drawn() ?? []);
async function gone(browser, check) {
  const S = await shell(browser);
  const { ctx, page } = S;
  const API = `${URL}/api/xbin`, sfx = Date.now().toString(36).slice(-5);
  const DEL = `apps/ibdel${sfx}`, OFF = `apps/iboff${sfx}`;
  let delId = '', ids = [];
  try {
    for (const [p, title] of [[DEL, 'Leaving tile'], [OFF, 'Resting tile']]) {
      const r = await ctx.request.post(`${API}/create`, { data: { path: p, owner: 'user:admin', runtime: 'static', title } });
      check(r.ok(), `${p} made (${r.status()})`);
    }
    const nD = await notifySelf(page, DEL, 'admin', { title: 'Quarterly numbers are in', body: 'the leaving tile says so', link: '#report/q4' });
    const nO = await notifySelf(page, OFF, 'admin', { title: 'Backup finished', body: 'the resting tile says so', link: '#backup/7' });
    check(nD.status === 202 && nO.status === 202, `both tiles notify admin (${nD.status}, ${nO.status})`);
    const idD = nD.body?.id, idO = nO.body?.id;
    ids = [idD, idO];
    check((await ctx.request.post(`${API}/lifecycle`, { data: { component: OFF, state: 'disabled' } })).ok(), `${OFF} disabled`);
    let del = null;
    for (let i = 0; i < 50; i++) { del = await ctx.request.post(`${API}/tiles/delete`, { data: { tile: DEL, confirm: DEL } }); if (del.status() !== 409) break; await sleep(200); }
    const dj = await del.json().catch(() => null);
    delId = dj?.id || '';
    check(del.ok() && dj?.state === 'deleted', `${DEL} deleted (${del.status()} ${JSON.stringify(dj)?.slice(0, 120)})`);
    const kept = await rowsOf(ctx);
    check([idD, idO].every((id) => kept.some((r) => r.id === id && (r.state === 'unread' || r.state === 'read'))), 'the rows are xbind\'s: both are still in the inbox');

    // the shell's panel: listed, readable, marked
    const admin = { id: 'n_gone_admin', ref: 'gone-admin', kind: 'tile.deleted', sender: 'xbin', source: 'xbin', tile: DEL, group: { key: `xbin/deleted/${delId}`, title: DEL },
      title: `${DEL} was deleted`, body: 'held for 7 days: it can be restored in place', link: `c/tiles/admin/#deleted=${delId}`, level: 'normal', state: 'unread',
      at: NOW(), created: NOW(), updated: NOW(), count: 1, seq: 990001, via: '' };
    await serve(ctx, () => [admin]);
    await page.goto(`${URL}/`);
    await ready(page);
    await page.locator(CHIP).click();
    await page.locator(`${PANEL} .win`).waitFor();
    const marked = await soft(until(async () => { const d = await drawnOf(page); const a = d.find((x) => x.id === idD), b = d.find((x) => x.id === idO); return a?.markShown === 'deleted' && b?.markShown === 'switched off' ? d : null; }, 'the marks'));
    const d0 = marked || await drawnOf(page);
    check(!!marked, `the shell's panel lists both rows: the deleted tile's marked "deleted", the switched-off one's "switched off" (${JSON.stringify(d0.filter((x) => [idD, idO].includes(x.id)))})`);
    const rowText = await page.locator(`${PANEL} .row[data-row="${idD}"]`).innerText().catch(() => '');
    check(rowText.includes('Quarterly numbers are in') && rowText.includes('the leaving tile says so'), `the deleted tile's row reads as it did (${rowText.replace(/\s+/g, ' ').slice(0, 120)})`);
    check((await page.locator(`${PANEL} .sh[data-source="${DEL}"] .path`).innerText().catch(() => '')) === DEL, 'its source heading names it by its path (no title known any more)');
    check(!(d0.find((x) => x.id === admin.id)?.mark), 'xbind\'s row about the delete leads to the admin console: no mark');
    check(!(await page.locator(`${PANEL} .win`).innerText()).includes('·'), 'no "·" in the panel');
    await snap(page, `inbox-gone-${THEME}`);
    // opening them in the shell: landed as any row; no card, no frame; the route strip says why
    const docs = [];
    const onReq = (r) => { if (r.resourceType() === 'document' && (r.url().includes(`/c/${DEL}/`) || r.url().includes(`/c/${OFF}/`))) docs.push(r.url()); };
    page.on('request', onReq);
    for (const [id, p, words] of [[idD, DEL, DEL], [idO, OFF, 'switched off (disabled)']]) {
      await openRow(page, id);
      const msg = await soft(until(async () => { const m = await sh(page, (t) => t.routeMessage); return m && m.join(' ').includes(p) ? m : null; }, 'the route strip'));
      check(!!msg && msg.join(' ').includes(words), `opening the row of ${p} in the shell: the route strip says why (${JSON.stringify(msg || await sh(page, (t) => t.routeMessage))})`);
      check(!(await sh(page, (t, q) => !!t.frameFor(q) || t.openTiles.some((o) => o.path === q), p)), `no card and no frame of ${p}`);
      check(!!(await soft(until(async () => (await rowsOf(ctx)).find((r) => r.id === id)?.state === 'read', 'read'))), 'the row is read');
    }
    await sleep(500);
    page.off('request', onReq);
    check(docs.length === 0, `no document of either tile was asked for (no 404 frame; ${docs.join(' ')})`);
    // xbind's row about the delete: the admin console at its Deleted tiles row
    await openRow(page, admin.id);
    // the console turns xbind's "deleted=<id>" into its own route for the record, "deleted/<id>", once it shows it:
    // either is the console at that record (reading only the first was a race the console usually lost — once it won)
    const atRecord = (h) => h === `deleted=${delId}` || h === `deleted/${delId}`;
    const hash = await soft(until(async () => { const h = await sh(page, (t) => t.frameFor('tiles/admin')?.hash); return atRecord(h) ? h : null; }, 'the console at the fragment'));
    check(!!hash, `xbind's row (c/tiles/admin/#deleted=<id>) opens the admin console at that fragment (${await sh(page, (t) => t.frameFor('tiles/admin')?.hash)})`);
    await sh(page, (t) => t.closeTile('tiles/admin')).catch(() => {});
    await sh(page, (t) => t.flushSave()).catch(() => {});

    // /xbin/inbox: marked; opening says it in one line, the page stays
    const P = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
    try {
      await P.page.goto(`${URL}/xbin/inbox`);
      await P.page.locator('bx-inbox[page] .win').waitFor();
      const api = (fn, arg) => P.page.evaluate(({ f, a }) => new Function('i', 'a', `return (${f})(i, a)`)(document.querySelector('bx-inbox[page]').testApi(), a), { f: fn.toString(), a: arg ?? null });
      const pm = await soft(until(async () => { const d = await api((i) => i.drawn()); return d.find((x) => x.id === idD)?.markShown === 'deleted' && d.find((x) => x.id === idO)?.markShown === 'switched off' ? d : null; }, 'the page\'s marks'));
      check(!!pm, `/xbin/inbox marks them too, from its own read of the tiles (${JSON.stringify((pm || await api((i) => i.drawn())).filter((x) => [idD, idO].includes(x.id)))})`);
      for (const [id, re] of [[idD, new RegExp(`^${DEL} was deleted on \\w{3} \\d{1,2} \\w{3} \\d{4}; it can be restored until \\w{3} \\d{1,2} \\w{3} \\d{4}\\.$`)], [idO, new RegExp(`^${OFF} is switched off \\(disabled\\): an admin enables it again`)]]) {
        await P.page.locator(`bx-inbox[page] .row .open[data-id="${id}"]`).click();
        await settle(P.page);
        const note = await api((i) => i.note);
        check(re.test(note) && new globalThis.URL(P.page.url()).pathname === '/xbin/inbox' && await P.page.locator('bx-inbox[page] [data-note]').count() === 1,
          `opening it on the page says so in one line and stays there (${note}; ${P.page.url()})`);
      }
      await snap(P.page, `inbox-gone-page-${THEME}`);
      await P.page.setViewportSize({ width: 390, height: 844 });
      await P.page.locator(`bx-inbox[page] .row .open[data-id="${idD}"]`).click();
      await settle(P.page);
      check(await P.page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), '390 px: nothing scrolls sideways');
      await snap(P.page, `inbox-gone-narrow-${THEME}`);
    } finally { await closeCtx(P.ctx, P.page); }
  } finally {
    await ctx.request.post(`${API}/lifecycle`, { data: { component: OFF, state: 'enabled' } }).catch(() => {});
    if (ids.length) await ctx.request.post(`${API}/notifications/dismiss`, { data: { ids } }).catch(() => {});
    await closeCtx(ctx, page);
  }
}

module.exports = { conversation, job, door, topBar, pointer, gone };
