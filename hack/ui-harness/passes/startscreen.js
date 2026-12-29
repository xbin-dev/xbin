// hack/ui-harness/passes/startscreen.js — the tile window's start screen
// (D439, web/frame-start.js), measured:
//
//   1. panes of 220 to 1400 px by 150 to 700 px, with one agent, with five
//      and three recent sessions, and with everything there is at once: all
//      of it can be reached (it starts at its top, scrolls down only), equal
//      cells in one to four columns, each name on one line and whole in its
//      title, one column width — two from 800 px, where a recent session's
//      title still has its room
//   2. the default and the smallest window, a split one, a phone's
//   3. a click: the working mark at once, in its pane alone, nothing else can
//      be started, no second session from a double click, the home question
//      and its Cancel, the window shut meanwhile, the focus gone elsewhere
//   4. agents that load, couldn't be listed (Try again), aren't there, were
//      hidden; the newest listing counts; a history that comes moves no cell
//   5. the keyboard: where it is when the window opens, Tab in reading order,
//      the arrows in the grid, Enter
//   6. the hand-off: whose words these are is in sight at every size and over
//      whatever the window has open; what is under it can't be reached; Not
//      now is not now
//
// What xbind answers is routed (fixtures, below): the screen is what is
// measured. The pictures: out/start-*-<theme>.png.
const { URL, OUT, THEME, login, closeCtx, settle, fr, waitFor, waitSel, openShell, usePersonalScreen, openTile, shot, shotEl, checker } = require('../lib');

const TILE = 'apps/crawler', LONG = 'apps/quarterly-revenue-reconciliation-dashboard';
const ago = (m) => new Date(Date.now() - m * 60000).toISOString();
const P = (id, name, use, extra = {}) => ({ id, name, login: '', modes: [], llm: use ? { use, connector: true } : undefined, ...extra });
const XBIN = P('xbin', 'xbin Agent', 'connector', { default: true });
const FIVE = [XBIN, P('claude', 'Claude Code', 'own'), P('codex', 'Codex', 'own-first'), P('gemini', 'Gemini CLI', 'signin'), P('opencode', 'OpenCode', 'connector')];
const WHY = "Finance allows private models only, so a coding agent here runs on the workspace's LLM connector — and amp can't: it runs on your own sign-in";
const MANY = [...FIVE, P('qwen', 'Qwen Code', 'connector'), P('goose', 'Goose', 'own'), P('longa', 'Internal Platform Engineering Coding Assistant (staging)', 'own-first'),
  P('longb', 'InternalPlatformEngineeringCodingAssistantStaging2026', 'signin'), P('cursor', 'Cursor Agent', 'own'),
  P('amp', 'Amp', '', { unavailable: WHY }), P('droid', 'Droid', '', { unavailable: 'This workspace allows these coding agents only: claude, codex (not droid)' })];
const H = (i, preview, provider, turns, m, extra = {}) => ({ id: `h${i}`, name: '', preview, provider, turns, ended: ago(m), loadable: true, ...extra });
const THREE = [H(1, 'Add a weekly total under the chart', 'xbin', 4, 12), H(2, 'fix the login redirect', 'claude', 21, 300), H(3, 'why is /items slow', 'codex', 1, 2900)];
const EIGHT = [H(1, 'Rework the invoice importer so that a CSV with a byte order mark, or with semicolons, is read as Excel writes it', 'longa', 128, 12, { origin: 'agent' }),
  H(2, 'averylongtitlewithoutanybreakinitwhatsoeverthatgoesonandonandonandon', 'claude', 21, 300, { resumeGone: 'its files are in another home' }),
  ...[3, 4, 5, 6, 7, 8].map((i) => H(i, `follow-up number ${i} on the shared API of the reconciliation family`, i % 2 ? 'codex' : 'gemini', i, i * 700, { loadable: i % 3 !== 0 }))];
const J = (id, name, every) => ({ id, tile: LONG, name, cadence: '0 3 * * 1-5', every, state: 'on', next: ago(-600), runs: [] });
const JOBS = { on: true, jobs: [J('j1', 'Nightly dependency check', 'on weekdays at 03:00'), J('j2', 'Summarise the new errors since the last digest', 'every 6 hours')] };
const NOVM = { available: false, reason: 'x' };
const CASES = {
  few: { provs: [XBIN], hist: [], env: { exists: true, vm: NOVM } },
  typical: { provs: FIVE, hist: THREE, env: { exists: true, vm: NOVM } },
  full: { tile: LONG, provs: MANY, hist: EIGHT, jobs: JOBS, paused: true, env: { exists: true, baseOutdated: true, vm: { available: true, memMiB: 2048, vcpus: 4, emulated: true } } },
};
const WIDTHS = [220, 280, 380, 560, 784, 800, 1000, 1200, 1400], HEIGHTS = [150, 220, 400, 700];
const DRAFT = 'Please move the /items endpoint to the shared contract described in apps/leads/API.md:\n- rename "qty" to "quantity"\n- return 409 on a stale version\n'
  + `${'Then check each page that calls it. '.repeat(60)}\nhttps://example.com/${'a'.repeat(300)}`;

// what the page is asked for, by the case in force; state: the tile's deployments, as paused with three files changed since
async function fixtures(page, ctx) {
  await ctx.request.post(`${URL}/api/xbin/create`, { data: { path: LONG, owner: 'org:devs', title: 'Quarterly revenue' } });
  await ctx.request.post(`${URL}/api/xbin/deployments/live-reload/pause`, { data: { tile: LONG } });
  const st = await (await ctx.request.get(`${URL}/api/xbin/deployments?tile=${encodeURIComponent(LONG)}`)).json();
  const paused = () => ({ ...st, workTree: { ...st.workTree, changed: fx.changed } });
  const fx = { cur: CASES.typical, provGate: null, histGate: null, provs: null, asks: 0, changed: 3 };
  const got = (k, json) => (r) => (r.request().method() === 'GET' && json() ? r.fulfill({ json: json() }) : r.fallback());
  await page.route('**/api/xbin/agent/providers?**', async (r) => { fx.asks++; const gate = fx.provGate; if (fx.provs) return fx.provs(r, fx.asks); await gate; return r.fulfill({ json: fx.cur.provs }); });
  await page.route('**/api/xbin/agent/history?**', async (r) => { await fx.histGate; return r.request().method() === 'GET' ? r.fulfill({ json: fx.cur.hist }) : r.fallback(); });
  await page.route('**/ws/term/env?**', got('env', () => fx.cur.env));
  await page.route('**/api/xbin/agent/jobs?**', got('jobs', () => fx.cur.jobs || { on: true, jobs: [] }));
  await page.route('**/api/xbin/deployments?**', got('paused', () => fx.cur.paused && paused()));
  return fx;
}

// the screen as it stands (run in the page on a .launcher, or the part of the hand-off that scrolls)
function measure(L) {
  L.scrollTop = 0; L.scrollLeft = 0;
  const r = L.getBoundingClientRect(), W = L.clientWidth, H = L.clientHeight, SH = L.scrollHeight;
  const all = (root) => [...root.querySelectorAll('*')].flatMap((e) => [e, ...(e.shadowRoot && e.localName !== 'bx-icon' ? all(e.shadowRoot) : [])]);
  const at = (e) => { const b = e.getBoundingClientRect(); return { x: b.left - r.left, y: b.top - r.top, w: b.width, h: b.height, b: b.bottom - r.top, e: b.right - r.left }; };
  const shown = all(L).filter((e) => !e.closest('svg') && !e.classList.contains('lvh') && !e.classList.contains('vh') && e.checkVisibility({ visibilityProperty: true })).map((el) => ({ el, ...at(el) })).filter((b) => b.w && b.h);
  // (a word inside a line an ellipsis cuts reaches past it unseen: the line's own box is what has to be in reach)
  const cut = (e) => e.parentElement && getComputedStyle(e.parentElement).textOverflow === 'ellipsis';
  const out = shown.filter((b) => !cut(b.el)).filter((b) => b.y < -0.5 || b.b > SH + 0.5 || b.x < -0.5 || b.e > W + 0.5).map((b) => `${b.el.localName}.${b.el.className}:${[b.x, b.y, b.e, b.b].map(Math.round)}`);
  const cells = [...L.querySelectorAll('.lcards[data-start-cells] > .lcard')].map((e) => ({ ...at(e), name: e.querySelector('.lt').textContent, title: e.title, nameH: e.querySelector('.lt').getBoundingClientRect().height,
    cut: e.querySelector('.lt').scrollWidth > e.querySelector('.lt').clientWidth, last: !!e.querySelector('[data-hint="last"]'), past: [...e.querySelectorAll('.lt, .lft, .lhint')].some((x) => x.getBoundingClientRect().right > e.getBoundingClientRect().right - 2), off: e.getAttribute('aria-disabled') === 'true' }));
  const rows = [...new Set(cells.map((c) => Math.round(c.y)))].map((y) => cells.filter((c) => Math.round(c.y) === y));
  const one = (q) => { const e = L.querySelector(q); return e && e.checkVisibility() ? at(e) : null; };
  const blocks = ['.ltop', '.lcards[data-start-cells]', '.lnotes', '.lrecent', '.ljobs'].map((q) => [q, one(q)]).filter(([, b]) => b);
  const words = (e) => { const g = document.createRange(); g.selectNodeContents(e); const b = g.getBoundingClientRect(); return { e: b.right - r.left, b: b.bottom - r.top }; }; // (where its text ends, not its box)
  const recents = [...L.querySelectorAll('.lrow:not(.lgrey)')].map((e) => { const n = e.querySelector('.lname'), b = e.querySelector('.lr > *'), tw = words(n), w = words(b), lg = e.querySelector('.lg');
    return { h: at(e).h, title: at(n).w, act: at(b).w, words: b.scrollWidth <= b.clientWidth + 1 || b.localName === 'span', end: w.e, off: Math.abs(w.b - tw.b), more: ['.la', '.ln'].filter((q) => e.querySelector(q).checkVisibility()).length }; });
  const tg = L.querySelector('[data-target]'), hd = L.querySelector('.lhead');
  return { W, H, SH, SW: L.scrollWidth, headCut: !!(tg && tg.scrollWidth > tg.clientWidth) || (W < 300 && hd && hd.scrollWidth > hd.clientWidth), out: out.slice(0, 4), cols: Math.max(0, ...rows.map((x) => x.length)), cells, blocks,
    uneven: rows.filter((x) => Math.max(...x.map((c) => c.h)) - Math.min(...x.map((c) => c.h)) > 0.5).length + (Math.max(...cells.map((c) => c.w)) - Math.min(...cells.map((c) => c.w)) > 0.6 ? 1 : 0),
    inSight: cells.filter((c) => c.b <= H + 0.5).length, recentTop: one('.lrecent')?.y ?? null, recents,
    notes: [...L.querySelectorAll('.lnote')].map((e) => ({ h: at(e).h, title: e.title, w: at(e).w, btn: !!e.querySelector('button') })) };
}

// what is wrong with it by the rules, in words ('' nothing)
function wrong(m, w, side) {
  const bad = [];
  if (m.out.length) bad.push(`out of reach: ${m.out.join(' ')}`);
  if (m.SW > m.W) bad.push(`sideways ${m.SW} > ${m.W}`);
  if (m.uneven) bad.push(`${m.uneven} uneven`);
  if (m.headCut) bad.push('what a new session calls, or a short heading, is cut');
  if (m.cols < 1 || m.cols > 4) bad.push(`${m.cols} columns`);
  for (const c of m.cells) if (c.nameH > 20 || !c.title.includes(c.name) || c.past) bad.push(`cell ${c.name}: ${Math.round(c.nameH)} px, title ${c.title.slice(0, 40)}${c.past ? ', past its edge' : ''}`);
  if (m.cells.some((c, i) => c.off && m.cells.slice(i + 1).some((d) => !d.off))) bad.push('what is not offered is not last');
  for (const n of m.notes) if (n.h > 30 || !n.title) bad.push(`a notice of ${n.h} px`);
  const ends = m.recents.map((r) => r.end);
  if (ends.length && Math.max(...ends) - Math.min(...ends) > 1) bad.push(`Resume and what stands in its place end at ${ends.map(Math.round)}`);
  for (const r of m.recents) if (r.off > 0.6) bad.push(`a recent row's words are ${r.off} px off its line`);
  for (const r of m.recents) if ((w >= 800 && r.title < 180) || (r.more && r.title < 240)) bad.push(`a recent title of ${Math.round(r.title)} px beside ${r.more} more columns`);
  for (const r of m.recents) if (r.title < 56 || !r.act || !r.words || r.h > 41) bad.push(`a recent row: title ${Math.round(r.title)}, ${Math.round(r.act)}, ${r.h} px`);
  const xs = [...new Set(m.blocks.map(([, b]) => `${Math.round(b.x)}-${Math.round(b.e)}`))], want = w >= 800 && side ? 2 : 1;
  if (xs.length !== want) bad.push(`${xs.length} column widths (${xs})`);
  const y = Object.fromEntries(m.blocks.map(([q, b]) => [q, b.y]));
  if (y['.lnotes'] < y['.lcards[data-start-cells]'] || (want === 1 && y['.lrecent'] < y['.lcards[data-start-cells]'])) bad.push('something before the grid');
  if (Math.max(0, m.blocks[0][1].y) > 16) bad.push('it does not start at its top');
  return bad.join('; ');
}

async function startScreen(browser) {
  const { check, done } = checker(`startscreen-${THEME}`);
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1700, height: 1000 } });
  const gate = () => { let open; const p = new Promise((r) => { open = r; }); return { p, open }; };
  const errs = []; page.on('pageerror', (e) => errs.push(e.message));
  const fx = await fixtures(page, ctx);
  const prefs = (data) => ctx.request.put(`${URL}/api/xbin/agent/prefs`, { data });
  const FRAME = `.card[data-path="${TILE}"] bx-frame`, L = `${FRAME} .launcher:not(.lhandoff)`, cell = (id) => page.locator(`${L} .lcard[data-provider="${id}"]`).first();
  const bash = () => page.locator(`${L} .lcard`).first();

  // a tile window docked in a box of its own, its PANE of the size asked for
  const mount = (tile) => page.evaluate((tile) => {
    document.querySelector('#probe')?.remove();
    const d = Object.assign(document.createElement('div'), { id: 'probe' }); d.style.cssText = 'position:fixed;left:8px;top:8px;width:900px;height:600px;z-index:99999';
    const f = document.createElement('bx-frame'); f.setAttribute('docked', ''); f.setAttribute('no-edit', ''); f.setAttribute('src', tile);
    d.append(f); document.body.append(d);
    return f.updateComplete.then(() => { f.open('term'); return true; });
  }, tile);
  const size = async (w, h) => {
    for (let i = 0; i < 4; i++) { // (the tool strip folds under a window of 640 px: the pane's size is reached in a step or two)
      const ok = await page.evaluate(({ w, h }) => {
        const d = document.querySelector('#probe'), b = d.querySelector('bx-frame').shadowRoot.querySelector('.pbody').getBoundingClientRect();
        if (Math.abs(b.width - w) < 0.5 && Math.abs(b.height - h) < 0.5) return true;
        d.style.width = `${d.offsetWidth + w - b.width}px`; d.style.height = `${d.offsetHeight + h - b.height}px`; return false;
      }, { w, h });
      if (ok) return;
      await settle(page);
    }
  };

  try {
    await openShell(page); await usePersonalScreen(page);

    // ---- 1. every size, every load ----
    for (const [name, c] of Object.entries(CASES)) {
      fx.cur = c;
      await page.reload(); await openShell(page); // (the providers are kept per page)
      await mount(c.tile || TILE);
      await waitSel(page, '#probe .launcher .lcard[data-provider="xbin"]');
      if (c.hist.length) await waitSel(page, '#probe .lrow .lopen');
      if (c.jobs) await waitSel(page, '#probe .ljobs tr.jrow');
      if (c.paused) await waitSel(page, '#probe .ldep.paused .lreload');
      const titles = [];
      for (const w of WIDTHS) {
        const bad = [], cols = new Set();
        for (const h of HEIGHTS) {
          await size(w, h);
          const m = await page.locator('#probe .launcher').evaluate(measure), why = wrong(m, w, !!(c.hist.length || c.jobs));
          cols.add(m.cols);
          if (w >= 800 && h === 400 && m.recents.length) titles.push(Math.min(260, Math.round(m.recents[0].title)));
          if (Math.abs(m.H - h) > 1) bad.push(`${h}: the pane is ${m.H} high`);
          if (why) bad.push(`${h}: ${why}`);
          await page.locator('#probe').screenshot({ path: `${OUT}/start-${name}-${String(w).padStart(4, '0')}x${h}-${THEME}.png` });
        }
        check(!bad.length, `${name}, a pane ${w} px wide, 150 to 700 high: all of it in reach, ${[...cols].join('/')} equal columns${bad.length ? ` — ${bad.join(' | ')}` : ''}`);
      }
      if (titles.length) check(titles.every((t, i) => !i || t >= titles[i - 1]), `${name}: a wider pane never has less of a recent title, up to 260 px (${titles})`);
      if (name !== 'full') continue;
      const loud = await page.locator('#probe .launcher').evaluate((L) => { const p = document.createElement('i'); p.style.cssText = 'background:var(--bx-accent);border-color:var(--bx-warn)'; L.append(p); const c = getComputedStyle(p), acc = c.backgroundColor, warn = c.borderTopColor; p.remove();
        return { filled: [...L.querySelectorAll('button')].filter((b) => getComputedStyle(b).backgroundColor === acc).map((b) => b.className), amber: getComputedStyle(L.querySelector('.ldep')).borderTopColor === warn, stop: /\.$/.test(L.querySelector('.ldep .lw').textContent) }; });
      check(!loud.filled.length && loud.amber && !loud.stop, `no filled button on it, the grid is what one came for; files that changed are said in the colour of what waits (${JSON.stringify(loud)})`);
      fx.changed = 0; await mount(c.tile); await waitSel(page, '#probe .ldep.paused');
      check(await page.locator('#probe .ldep').evaluate((e) => getComputedStyle(e).borderTopColor === getComputedStyle(e.closest('.launcher').querySelector('.lnote.lbase')).borderTopColor), 'paused with nothing changed waits for nobody: a plain line');
      fx.changed = 3; await mount(c.tile); await waitSel(page, '#probe .ljobs tr.jrow'); await waitSel(page, '#probe .lvm'); await waitSel(page, '#probe .lcard.lnot');
      const off = await page.locator('#probe .lcard.lnot').evaluateAll((l) => l.map((e) => ({ line: e.querySelector('.lft').textContent, title: e.title, tab: e.tabIndex, dis: e.getAttribute('aria-disabled'), id: e.dataset.notOffered })));
      check(off.length === 2 && off[0].line === 'Finance: private models only' && off[0].title === `Amp isn’t offered here: ${WHY}` && off[1].line === 'not allowed here' && off.every((o) => o.dis === 'true' && o.tab === 0),
        `what isn't offered here: a cell that can't be pressed, why in a few words, all of it in its title (${JSON.stringify(off.map((o) => o.line))})`);
      const head = await page.locator('#probe .ltop').evaluate((e) => ({ target: e.querySelector('[data-target]')?.textContent, vm: e.querySelector('.lvm')?.getAttribute('role'), said: e.querySelector('.lvm')?.title }));
      check(head.target === 'target: main' && head.vm === 'switch' && /2048 MiB, 4 vCPU.*several times slower/.test(head.said), `beside the heading: what a new session calls, and the VM switch (${JSON.stringify(head)})`);
      const texts = await page.locator('#probe .launcher').evaluate((e) => e.innerText + [...e.querySelectorAll('[title]')].map((x) => x.title).join('\n'));
      check(!/·/.test(texts) && !/coding agent\b(?!s)/i.test(texts.replace(WHY, '').replace(/so a coding agent here/g, '')), 'no "·", and no "coding agent" on the cells');
    }
    await page.evaluate(() => document.querySelector('#probe').remove());

    // ---- 2. windows ----
    fx.cur = CASES.typical;
    await prefs({ lastKind: 'agent', harness: 'claude' }); // (its name is the longest that has to stand beside "last")
    await page.reload(); await openShell(page); await usePersonalScreen(page); await openTile(page, TILE);
    const open = async () => { await fr(page, TILE, (f) => f.open('term')); await waitSel(page, `${L} .lcard[data-provider="xbin"]`); await waitSel(page, `${L} .lrow .lopen`); };
    const pop = async (w, h) => { await fr(page, TILE, (f, t, a) => f.setPop(a), { x: 300, y: 60, w, h }); await settle(page); };
    const now = (i = 0) => page.locator(L).nth(i).evaluate(measure);
    await open(); await pop(784, 400);
    let m = await now();
    check(m.inSight === 6 && m.cells.length === 6 && m.recentTop + 24 + 28 <= m.H, `the default window, 784x400: Bash and the five agents in sight, and the recent sessions begin in it (${m.inSight} of ${m.cells.length}; recent at ${Math.round(m.recentTop)} of ${m.H})`);
    const lastOn = await page.locator(`${L} [data-hint="last"]`).evaluateAll((l) => l.map((e) => e.closest('.lcard').dataset.provider));
    check(JSON.stringify(lastOn) === '["claude"]' && m.cells.map((c) => c.name).join() === 'Bash,xbin Agent,Claude Code,Codex,Gemini CLI,OpenCode', `the one started last says so, in its place (${lastOn})`);
    check(await page.locator(`${L} .lhead`).first().innerText() === 'Start a session in crawler' && /apps\/crawler$/.test(await page.locator(`${L} .lhead`).first().getAttribute('title')), 'the heading says the tile\'s name, its title the path');
    await shotEl(page, `${FRAME} .pop`, `start-window-default-${THEME}`);
    await pop(380, 220); m = await now();
    const lastCut = (x) => x.cells.filter((c) => c.last && c.cut).length;
    check(m.inSight >= 4 && m.cells[0].name === 'Bash' && !m.out.length && !lastCut(m), `the smallest window, 380x220: Bash and three agents in sight, the name of the one started last whole (${m.inSight}, a pane of ${m.W}x${m.H})`);
    await shotEl(page, `${FRAME} .pop`, `start-window-smallest-${THEME}`);
    await pop(784, 400);
    await fr(page, TILE, (f) => f.ide.split('row')); await waitFor(page, (t, a) => t.frameFor(a).testApi().ide.panes.length === 2, TILE); await settle(page);
    const two = [await now(0), await now(1)];
    check(two.every((x) => !wrong(x, x.W, true) && x.cols === 2 && x.inSight === 6 && !lastCut(x)), `split: each pane by its own width, not the window's (${two.map((x) => `${x.W} px: ${x.cols} columns, ${x.inSight} in sight${wrong(x, x.W, true)}`).join('; ')})`);
    await shotEl(page, `${FRAME} .pop`, `start-window-split-${THEME}`);
    // the pane whose cell is started — by the keyboard too — is the one its session opens in
    const panes = await fr(page, TILE, (f) => f.ide.panes.map((p) => p.id)), other = panes.find((p) => p !== panes[0]);

    // ---- 3. a click ----
    let posts = 0, answer, asked, ASK = true;
    const homeAsked = () => { const p = new Promise((r, no) => { asked = r; setTimeout(() => no(new Error('xbind was not asked about the home: no start began')), 10000).unref(); }); p.catch(() => {}); return p; };
    const TRUST = { tile: TILE, name: 'crawler', basis: 'tb_start', ownerKind: 'org', owner: 'devs', ownerName: 'Devs', editors: ['dev1'], allowed: true };
    await page.route('**/api/xbin/agent/signins/home?**', async (r) => { const wait = new Promise((res) => { answer = res; }); asked?.(); await wait; await r.fulfill({ json: { home: ASK ? { ask: true, trust: TRUST } : {} } }); });
    await page.route('**/api/xbin/agent/signins/home', (r) => (r.request().method() === 'PUT' ? r.fulfill({ json: { home: {} } }) : r.fallback()));
    await page.route('**/api/xbin/term/sessions', (r) => { if (r.request().method() !== 'POST') return r.fallback(); posts++; return r.fulfill({ status: 409, json: { error: 'you have 32 terminals and agent sessions open', refusal: 'limit', cap: 'person' } }); });
    const state = () => page.locator(L).first().evaluate((e) => ({ busy: [...e.getRootNode().querySelectorAll('.lcard[aria-busy]')].map((c) => `${c.dataset.provider}: ${c.querySelector('.lft').textContent}${c.classList.contains('bx-working') && c.classList.contains('agent') ? '*' : ''}`),
      free: e.querySelectorAll('.lcard:not([aria-disabled])').length, resume: e.querySelectorAll('.lr button:not(:disabled)').length, h: Math.round(e.querySelector('.lcards').getBoundingClientRect().height) }));
    const s0 = await state();
    let at = homeAsked();
    const box = await cell('claude').boundingBox();
    await page.mouse.dblclick(box.x + 40, box.y + 20); await at; // two clicks before xbind has said anything
    const s1 = await state();
    check(JSON.stringify(s1.busy) === '["claude: starting*"]' && s1.free === 0 && s1.resume === 0 && s1.h === s0.h && s0.free === 6, `a click is answered at once: its cell wears the working mark, in its pane alone, nothing else can be started, nothing moves (${JSON.stringify(s1)})`);
    await page.locator(`${L} .lcard[data-provider="codex"]`).first().click({ force: true });
    await page.locator(`${L} .lcard[data-provider="claude"]`).first().click({ force: true });
    await shotEl(page, `${FRAME} .pop`, `start-window-starting-${THEME}`);
    answer(); await waitFor(page, (t, a) => !!t.frameFor(a).testApi().homeChoice, TILE, { label: 'the home question' });
    check((await fr(page, TILE, (f) => f.tabs.length)) === 0 && posts === 0 && (await state()).busy.length === 1, 'the home question asked: still that one start, nothing begun');
    await fr(page, TILE, (f) => f.answerHomeChoice(null)); await settle(page);
    const s2 = await state();
    check(s2.busy.length === 0 && s2.free === 6 && s2.resume === 3 && (await fr(page, TILE, (f) => f.tabs.length)) === 0 && posts === 0, `Cancel gives the screen back (${JSON.stringify(s2)})`);
    const inPane = page.locator(`${FRAME} .pane[data-pane="${other}"] .lcard[data-provider="claude"]`);
    at = homeAsked(); await inPane.focus(); await page.keyboard.press('Enter'); await page.keyboard.press('Enter'); await at;
    await page.locator(`${FRAME} .pane[data-pane="${other}"] .ptabs button[aria-label="new session"]`).click(); // …and the + menu's Bash, while it starts
    await page.locator('bx-menu[open] .it:visible', { hasText: /^\s*Bash/ }).first().click(); await settle(page);
    await page.locator(`${FRAME} .pane[data-pane="${other}"] .ptabs button[aria-label="new session"]`).click(); // …and its first entry, the last choice
    await page.locator('bx-menu[open] .it:visible', { hasText: /last/ }).first().click(); await settle(page);
    await fr(page, TILE, (f, t, p) => f.ide.focusPane(p), panes[0]); // the focus goes to the other pane meanwhile
    answer(); await waitFor(page, (t, a) => !!t.frameFor(a).testApi().homeChoice, TILE, { label: 'the home question, again' });
    await fr(page, TILE, (f) => f.answerHomeChoice('fresh'));
    await waitFor(page, (t, a) => t.frameFor(a).testApi().tabs.length > 0, TILE, { label: 'the session\'s tab' }); await settle(page);
    const got = await fr(page, TILE, (f) => ({ tabs: f.tabs.map((t) => t.provider), panes: f.ide.panes.map((p) => [p.id, p.tabs.length]) }));
    check(JSON.stringify(got.tabs) === '["claude"]' && posts === 1 && got.panes.find(([id]) => id === other)[1] === 1, `Enter twice and the + menu, one answer: one session, in the pane its cell is in, wherever the focus went (${JSON.stringify(got)}, ${posts} asked for)`);
    await fr(page, TILE, (f) => { while (f.tabs.length) f.closeTab(0); });

    // the keyboard is back on the cell after Escape; a window shut while xbind is asked starts nothing, then or later
    const on = () => page.evaluate(() => { let e = document.activeElement; while (e?.shadowRoot?.activeElement) e = e.shadowRoot.activeElement; return e?.querySelector?.('.lt, .lname')?.textContent || e?.textContent?.trim() || e?.getAttribute?.('aria-label') || ''; });
    const reopened = async () => { await fr(page, TILE, (f) => f.open('term')); await waitSel(page, `${L} .lcard[data-provider="codex"]:not([aria-disabled])`); };
    await reopened(); at = homeAsked(); await cell('codex').focus(); await page.keyboard.press('Enter'); await at; answer();
    await waitFor(page, (t, a) => !!t.frameFor(a).testApi().homeChoice, TILE, { label: 'the question before Escape' }); await page.locator(`${FRAME} bx-home-choice button:focus`).waitFor();
    await page.keyboard.press('Escape'); await waitFor(page, (t, a) => !t.frameFor(a).testApi().homeChoice, TILE); await settle(page);
    check(await on() === 'Codex', `Escape on the question: the keyboard is on the cell it came from (${await on()})`);
    ASK = false; posts = 0; at = homeAsked(); await cell('codex').click(); await at;
    await fr(page, TILE, (f) => f.closeTerminal()); await settle(page);
    const heard = page.waitForResponse('**/agent/signins/home?**'); answer(); await heard; await settle(page);
    const shut = await fr(page, TILE, (f) => ({ tabs: f.tabs.length, open: f.terminalOpen })); await reopened();
    check(!shut.tabs && !shut.open && posts === 0 && (await fr(page, TILE, (f) => f.tabs.length)) === 0, `the window shut while xbind is asked: nothing starts, nor when it opens again (${JSON.stringify(shut)}, ${posts} asked for)`);
    // a recent session opens in the pane it is chosen in, by the keyboard too; Resume waits for the start under way
    await fr(page, TILE, (f) => { if (f.ide.panes.length < 2) f.ide.split('row'); }); await waitFor(page, (t, a) => t.frameFor(a).testApi().ide.panes.length === 2, TILE); await settle(page);
    const [pa, pb] = await fr(page, TILE, (f) => f.ide.panes.map((p) => p.id)); await fr(page, TILE, (f, t, p) => f.ide.focusPane(p), pa); await settle(page);
    await page.locator(`${FRAME} .pane[data-pane="${pb}"] .lrow .lopen`).first().focus(); await page.keyboard.press('Enter');
    await waitFor(page, (t, a) => t.frameFor(a).testApi().tabs.length === 1, TILE); await settle(page);
    const where = await fr(page, TILE, (f) => f.ide.panes.map((p) => [p.id, p.tabs.length]));
    check(where.find(([id]) => id === pb)?.[1] === 1, `Enter on a recent session of a pane without the focus opens it there (${JSON.stringify(where)})`);
    await fr(page, TILE, (f) => { while (f.tabs.length) f.closeTab(0); });

    // ---- 4. loading, failed, none, hidden ----
    const until = async (cond) => { for (let i = 0; i < 100 && !cond(); i++) await page.waitForTimeout(50); return cond(); };
    const fresh = async (wait = `${L} .lcard`) => { await page.reload(); await openShell(page); await waitFor(page, (t, p) => t.frameFor(p)?.testApi().listing.n > 0, TILE, { label: 'the window has the size it was left with' }); await fr(page, TILE, (f) => { f.open('term'); if (f.ide.panes.length > 1) f.ide.closePane(f.ide.focus); }); await pop(784, 400); await waitSel(page, wait); };
    let let_go; fx.provGate = new Promise((r) => { let_go = r; });
    await fresh(`${L} .lghost`);
    const greys = await page.locator(L).evaluate((e) => ({ n: e.querySelectorAll('.lghost').length, bash: e.querySelector('.lcard .lt').textContent, h: [...e.querySelectorAll('.lcards > .lcard, .lghost')].map((c) => Math.round(c.getBoundingClientRect().height)), said: e.querySelector('[role="status"]')?.textContent, words: /loading/i.test(e.querySelector('.lcards').innerText.replace(/Loading the coding agents/, '')) }));
    check(greys.n === 5 && greys.bash === 'Bash' && new Set(greys.h).size === 1 && greys.said && !greys.words, `while they load: Bash, and grey cells of its size (${JSON.stringify(greys)})`);
    await shotEl(page, `${FRAME} .pop`, `start-window-loading-${THEME}`);
    const h0 = greys.h[0], still = async () => Math.round((await bash().boundingBox()).height) === h0;
    let_go(); fx.provGate = null; await waitSel(page, `${L} .lcard[data-provider="xbin"]`);
    m = await now();
    check(m.cells.every((c) => Math.round(c.h) === h0) && await page.locator(`${L} .lghost`).count() === 0, 'they take the grey ones\' places');
    fx.provs = (r) => r.fulfill({ status: 500, body: 'x' });
    await fresh(`${L} [data-agents-failed]`);
    check(await page.locator(`${L} .lghost`).count() === 0 && await bash().isEnabled() && await still(), 'a listing that failed says so, Bash still there, as high as it was');
    await shotEl(page, `${FRAME} .pop`, `start-window-failed-${THEME}`);
    fx.provs = null; await page.locator(`${L} [data-again]`).click(); await waitSel(page, `${L} .lcard[data-provider="xbin"]`);
    check(await page.locator(`${L} [data-agents-failed]`).count() === 0, 'Try again lists them');
    fx.cur = { ...CASES.typical, provs: [] }; await fresh(`${L} [data-agents-none]`);
    check(/^No coding agent is offered on this tile$/.test(await page.locator(`${L} [data-agents-none]`).innerText()), 'none at all says so');
    fx.cur = { ...CASES.typical, provs: FIVE.map((p) => ({ ...p, llm: undefined })) }; await fresh(`${L} .lcard[data-provider="xbin"]`);
    m = await now();
    check(await page.locator(`${L} .lcards .lf`).count() === 0 && !m.uneven && m.inSight === 6 && await still(), 'nothing to say of any: a cell is its name, as high as while it loaded');
    // a sign-in on this page asks again (D3), what is shown staying meanwhile;
    fx.cur = { ...CASES.typical, provs: FIVE.map((p) => (p.id === 'gemini' ? P('gemini', 'Gemini CLI', 'own') : p)) };
    // where an ask under way is from before it, that one doesn't do; and of two, the newest counts, whichever answers last
    const signin = () => page.evaluate(() => document.body.dispatchEvent(new CustomEvent('bx-signins-changed', { bubbles: true, composed: true })));
    const rule = () => ctx.request.put(`${URL}/api/xbin/agents/policy`, { data: { harnesses: null } }); // (its `agents` event is what asks again)
    const NEW = fx.cur.provs, was = fx.asks, held = {}, answered = [];
    fx.provs = async (r, i) => { const n = i - was, g = held[n] = gate(); await g.p; await r.fulfill({ json: n === 3 ? NEW : FIVE }); answered.push(n); };
    const asked2 = (n) => until(() => !!held[n]), line = () => cell('gemini').locator('.lft').innerText();
    await rule(); const one = await asked2(1); await rule(); const two2 = await asked2(2); await signin(); const three = await asked2(3);
    check(one && two2 && three, `a rule or a sign-in that changes while they are listed asks again (${fx.asks - was} asked)`);
    held[3].open(); await page.locator(`${L} .lcard[data-provider="gemini"] .lft`, { hasText: 'your sign-in' }).waitFor({ timeout: 10000 }).catch(() => {});
    check(await line() === 'your sign-in', 'a sign-in made: its cell says so without a reload');
    held[2].open(); held[1].open(); await until(() => answered.length === 3); await settle(page);
    check(await line() === 'your sign-in', `an older answer that comes later changes nothing (${answered})`);
    fx.provs = null;
    // …and so does a session of the tile that starts or ends (it may have signed one in): asked for beside the page, as another window would
    let n = fx.asks; const made = await (await ctx.request.post(`${URL}/api/xbin/term/sessions`, { data: { cwd: TILE, kind: 'agent', provider: 'fake' } })).json();
    const began = await until(() => fx.asks > n); await waitFor(page, (t, a) => t.frameFor(a).testApi().tabs.length === 1, TILE); n = fx.asks;
    await ctx.request.delete(`${URL}/api/xbin/term/sessions/${encodeURIComponent(made.id)}`);
    check(!!made.id && began && await until(() => fx.asks > n), `a session that starts, and one that ends, asks again (${made.id ? '' : JSON.stringify(made)})`);
    await fr(page, TILE, (f) => { while (f.tabs.length) f.closeTab(0); });
    // a history that comes, with nothing in it, moves no cell — in a wide pane it stood beside them
    const hg = gate(); fx.histGate = hg.p; fx.cur = { ...CASES.typical, hist: [] };
    await fresh(`${L} .lcard[data-provider="opencode"]`); await pop(1100, 500);
    const boxes = () => page.locator(`${L} .lcard`).evaluateAll((l) => l.map((e) => { const b = e.getBoundingClientRect(); return [b.left, b.top, b.width].map(Math.round).join(); }).join(' '));
    const b0 = await boxes(), grey = await page.locator(`${L} [data-recent-grey] .lgrey`).count();
    hg.open(); fx.histGate = null; await page.locator(`${L} [data-recent-grey]`).waitFor({ state: 'detached' }); await settle(page);
    check(grey === 3 && b0 === await boxes(), `the recent sessions are grey rows while they load, and no cell moves when there are none (${grey})`);
    fx.cur = CASES.typical;
    await prefs({ harnesses: { gemini: { hidden: true }, codex: { hidden: true } } }); await fresh(`${L} details[data-hidden-by-you]`);
    await page.locator(`${L} details[data-hidden-by-you] summary`).click(); await settle(page);
    const fold = await page.locator(`${L} details[data-hidden-by-you]`).evaluate((d) => { const b = (q) => d.querySelector(q).getBoundingClientRect(); return { tip: d.querySelector('summary').title, gap: b('[data-hidden-settings]').top - b('.lcards').bottom, w: [b('.lcard').width, d.getRootNode().querySelector('.lcards[data-start-cells] .lcard').getBoundingClientRect().width].map(Math.round) }; });
    check(/hid these/.test(fold.tip) && fold.gap >= 8 && fold.w[0] === fold.w[1], `"Hidden by you": why in its tip, its cells as the others, the settings button clear of them (${JSON.stringify(fold)})`);
    await shotEl(page, `${FRAME} .pop`, `start-window-hidden-${THEME}`);
    await prefs({ harnesses: { gemini: null, codex: null } });

    // ---- 5. the keyboard ----
    fx.cur = CASES.typical; await fresh(`${L} .lcard[data-provider="xbin"]`); await waitSel(page, `${L} .lrow .lopen`);
    await fr(page, TILE, (f) => f.closeTerminal()); await settle(page);
    const term = page.locator(`.card[data-path="${TILE}"] button[title*="terminal" i]`).first(), ring = (id) => cell(id).evaluate((e) => { const s = getComputedStyle(e); return s.outlineStyle !== 'none' && parseFloat(s.outlineWidth) >= 2; });
    const onLast = () => page.waitForFunction((a) => document.querySelector('bx-shell').testApi().frameFor(a).shadowRoot.activeElement?.dataset?.cell === 'agent:claude', TILE, { timeout: 10000 }).then(() => true, () => false);
    await term.click(); const byClick = await onLast(), quiet = !(await ring('claude'));
    await fr(page, TILE, (f) => f.closeTerminal()); await settle(page);
    ASK = false; posts = 0; await term.focus(); await page.keyboard.down('Enter'); const byKey = await onLast();
    await page.keyboard.down('Enter'); await page.keyboard.up('Enter'); await settle(page); // (the key that opened it, held)
    const idle = (await state()).busy.length === 0 && posts === 0, seen = await ring('claude');
    at = homeAsked(); await page.keyboard.press('Enter'); await at; answer();
    await waitFor(page, (t, a) => t.frameFor(a).testApi().tabs.length === 1, TILE, { label: 'the last agent\'s session' }); await settle(page);
    check(byClick && quiet && byKey && idle && seen && posts === 1 && (await fr(page, TILE, (f) => f.tabs[0].provider)) === 'claude', `opened by the person, the keyboard is on the one started last: Enter starts it, a key held down doesn't (${JSON.stringify({ byClick, quiet, byKey, idle, seen, posts })})`);
    // once it is started the keyboard is on its message line, however it was started — unless the person went on to something else
    const onLine = () => page.waitForFunction((a) => document.querySelector('bx-shell').testApi().frameFor(a).shadowRoot.querySelector('bx-agent')?.shadowRoot.activeElement?.matches('.bxc-compose textarea'), TILE, { timeout: 5000 }).then(() => true, () => false);
    const again = async () => { await fr(page, TILE, (f) => { while (f.tabs.length) f.closeTab(0); }); await reopened(); await waitSel(page, `${L} .lrow .lopen`); at = homeAsked(); };
    const enter = await onLine();
    await again(); await cell('claude').click(); await at; answer(); const mouse = await onLine();
    await again(); await page.locator(`${FRAME} .ptabs button[aria-label="new session"]`).first().click(); await page.locator('bx-menu[open] .it:visible', { hasText: 'Codex' }).first().click(); await at; answer(); const menu = await onLine();
    await again(); await page.locator(`${L} .lr button`, { hasText: 'Resume' }).first().click(); const resume = await onLine();
    await again(); await cell('claude').click(); await at; await page.locator('bx-side input').first().focus(); await page.keyboard.type('cra'); answer();
    await waitFor(page, (t, a) => !!t.frameFor(a).testApi().tabs.length && !!t.frameFor(a).shadowRoot.querySelector('bx-agent')?.shadowRoot.querySelector('.bxc-compose textarea'), TILE, { label: 'the session, started meanwhile' }); await settle(page); await page.keyboard.type('w');
    const elsewhere = await page.locator('bx-side input').first().inputValue(); await page.locator('bx-side input').first().fill('');
    check(enter && mouse && menu && resume && elsewhere === 'craw', `a coding agent that was started has the keyboard on its message line; words begun elsewhere meanwhile stay theirs (${JSON.stringify({ enter, mouse, menu, resume, elsewhere })})`);
    await fr(page, TILE, (f) => { while (f.tabs.length) f.closeTab(0); }); await reopened(); await waitSel(page, `${L} .lrow .lopen`);
    await bash().focus();
    const path = [];
    for (const k of ['ArrowRight', 'ArrowDown', 'ArrowLeft', 'ArrowUp', 'End', 'ArrowDown', 'Home']) { await page.keyboard.press(k); path.push(await on()); }
    check(path.join() === 'xbin Agent,Gemini CLI,Codex,Bash,OpenCode,OpenCode,Bash', `the arrows move in the grid (${path})`);
    const tabs = []; for (let i = 0; i < 7; i++) { await page.keyboard.press('Tab'); tabs.push(await on()); }
    check(tabs.join() === 'xbin Agent,Claude Code,Codex,Gemini CLI,OpenCode,Add a weekly total under the chart,Resume', `Tab goes through it as it is read (${tabs})`);
    await page.keyboard.press('Shift+Tab'); await page.keyboard.press('Shift+Tab');
    check(await ring('opencode') && await on() === 'OpenCode', 'the focus is seen');
    const names = await page.locator(`${L} .lcards`).first().evaluate((e) => [...e.querySelectorAll('.lcard')].map((c) => c.innerText.replace(/\s+/g, ' ')));
    check(names[0] === 'Bash shell' && names.includes('Claude Code your sign-in last'), `a screen reader hears its name and state (${names})`);

    // ---- 6. the hand-off ----
    await fr(page, TILE, (f, t, draft) => { f.open({ session: 'new', draft }); }, DRAFT);
    const HO = `${FRAME} [data-handoff]`; await waitSel(page, `${HO} .lcard[data-provider="xbin"]`);
    for (const [w, h, dock] of [[784, 400], [380, 220], [420, 600], [815, 400], [1100, 460], [380, 220, 'logs']]) { // (the dock leaves the smallest window no room for a pane: the hand-off lies over it too)
      await pop(w, h);
      if (dock) { await fr(page, TILE, (f, t, d) => f.ide.openTool(d), dock); await settle(page); }
      const from = () => page.locator(HO).evaluate((e) => { const r = e.getBoundingClientRect(), f = e.querySelector('[data-draft-from]'), b = f.getBoundingClientRect(), mid = e.getRootNode().elementFromPoint(b.left + 4, b.top + b.height / 2); return b.top >= r.top && b.bottom <= r.bottom && b.left >= r.left && b.right <= r.right + 0.5 && f.scrollWidth <= f.clientWidth && (mid === f || f.contains(mid)) && /not your words/.test(f.textContent); });
      const top = await from(), hm = await page.locator(`${HO} .lscroll`).evaluate(measure);
      const fit = await page.locator(HO).evaluate((e) => ({ lines: Math.round(e.querySelector('[data-draft-from]').getBoundingClientRect().height / 16), edge: [e.querySelector('.lhead'), e.querySelector('.ltext'), e.querySelector('.lcard')].map((x) => Math.round(x.getBoundingClientRect().left)), cut: [...e.querySelectorAll('.lcard')].filter((c) => [...c.querySelectorAll('.lt, .lft')].some((x) => x.scrollWidth > x.clientWidth)).map((c) => c.innerText) }));
      await page.locator(HO).evaluate((h) => { for (const e of [h, ...h.querySelectorAll('.lscroll, [data-draft]')]) e.scrollTop = e.scrollHeight; }); await settle(page); // (whatever of it scrolls)
      const end = await from(), last = await page.locator(`${HO} .lcard`).last().evaluate((e) => { const b = e.getBoundingClientRect(), r = e.closest('.lscroll').getBoundingClientRect(); return b.bottom <= r.bottom + 0.5; });
      const words = await page.locator(`${HO} [data-draft]`).evaluate((d) => ({ side: d.scrollWidth <= d.clientWidth, x: d.scrollHeight > d.clientHeight }));
      check(top && end && last && !hm.out.length && !hm.uneven && hm.SW <= hm.W && words.side && words.x && hm.cells.length === 5 && hm.inSight >= 2 && fit.edge[0] === fit.edge[1] && (w >= 1000 || fit.edge[1] === fit.edge[2]) && (w < 700 || !fit.cut.length) && (h > 220 || fit.lines === 1), `the hand-off at ${w}x${h}${dock ? ', the logs open' : ''}: whose words these are is in sight at the top and at the end, every cell in reach, at least two whole at once (${JSON.stringify({ top, end, last, seen: hm.inSight, ...fit, out: hm.out, cols: hm.cols, words })})`);
      await page.locator(`${HO} .lscroll`).evaluate((e) => { e.scrollTop = 0; e.querySelector('[data-draft]').scrollTop = 0; });
      await shotEl(page, `${FRAME} .pop`, `start-handoff-${w}x${h}${dock ? `-${dock}` : ''}-${THEME}`);
      if (dock) await fr(page, TILE, (f, t, d) => f.ide.openTool(d), dock);
    }
    // a side panel open over the panes in a small window: shut for the hand-off, and opened later never over a part of it
    const whole = () => page.locator(HO).count().then((n) => (!n ? 'none' : page.locator(HO).evaluate((e) => { const f = e.querySelector('[data-draft-from]').getBoundingClientRect(), root = e.getRootNode(); for (let x = f.left + 2; x < f.right - 2; x += 12) if (!e.contains(root.elementFromPoint(x, f.top + 6))) return `covered at ${Math.round(x - f.left)}`; return 'whole'; })));
    const hand = (draft) => fr(page, TILE, (f, t, d) => { f.open({ session: 'new', draft: d }); }, draft), off = async () => { await page.locator(`${HO} [data-handoff-cancel]`).click(); await settle(page); };
    await off(); check(await page.locator(HO).count() === 0, 'Not now puts it away');
    // (a panel that opens widens a small window: it lies over the panes for an instant only, and again once the window is small again)
    const small = async () => { await waitSel(page, `${FRAME} .side`); await pop(380, 220); await waitSel(page, `${FRAME} .side.over`); };
    await pop(380, 220); await fr(page, TILE, (f) => { if (f.ide.side !== 'files') f.ide.openTool('files'); }); await small();
    await hand('one line'); await waitSel(page, `${HO} .lcard`); await settle(page); const h1 = await whole();
    await page.locator(`${FRAME} .tools .tool`).first().click(); await small(); await settle(page); const h2 = await whole();
    await page.locator(`${FRAME} .side.over button[aria-label="hide the panel"]`).click(); await settle(page); const h3 = await whole();
    check(h1 === 'whole' && h2 === 'none' && h3 === 'whole', `a side panel in the smallest window: the hand-off and its line are whole, or wait together until it is shut (${h1}, ${h2}, ${h3})`);
    // the keyboard: not on it by itself, and never on what it covers
    await off(); await pop(784, 400); await bash().focus(); posts = 0; ASK = false; await hand(DRAFT); await waitSel(page, `${HO} .lcard`); await settle(page);
    await page.keyboard.press('Enter'); await settle(page);
    const inside = () => page.evaluate((a) => { const r = document.querySelector('bx-shell').testApi().frameFor(a).shadowRoot, e = r.activeElement; return !e ? 'none' : e.closest('[data-handoff]') ? 'in' : e.closest('.panes, .dock') ? 'under' : 'out'; }, TILE);
    const first = await inside(), way = []; for (let i = 0; i < 12; i++) { await page.keyboard.press('Tab'); way.push(await inside()); }
    check(first === 'none' && way[0] === 'in' && !way.includes('under') && posts === 0 && !(await fr(page, TILE, (f) => f.tabs.length)) && !!(await fr(page, TILE, (f) => f.handoff)), `the hand-off up: Enter starts nothing under it, Tab goes into it and never under it (${first}, ${way})`);
    // Not now, while a start from it waits for xbind; and newer words, which that start leaves alone
    at = homeAsked(); await page.locator(`${HO} .lcard[data-provider="claude"]`).click(); await at; await off();
    let ans = page.waitForResponse('**/agent/signins/home?**'); answer(); await ans; await settle(page);
    check(posts === 0 && !(await fr(page, TILE, (f) => f.tabs.length)) && (await state()).free === 6, `Not now while it starts: no session, and the screen is back (${posts} asked for)`);
    ASK = true; await hand('older words'); await waitSel(page, `${HO} .lcard`); at = homeAsked(); await page.locator(`${HO} .lcard[data-provider="claude"]`).click(); await at; await off();
    ans = page.waitForResponse('**/agent/signins/home?**'); answer(); await ans; await settle(page);
    check(!(await fr(page, TILE, (f) => f.homeChoice)), 'and its question isn\'t asked any more');
    ASK = false; await hand('older words'); await waitSel(page, `${HO} .lcard`); at = homeAsked(); await page.locator(`${HO} .lcard[data-provider="claude"]`).click(); await at;
    await hand('newer words'); await waitFor(page, (t, a) => t.frameFor(a).testApi().handoff?.draft === 'newer words', TILE); answer();
    await waitFor(page, (t, a) => t.frameFor(a).testApi().tabs.length === 1, TILE); await settle(page);
    check((await fr(page, TILE, (f) => f.handoff?.draft)) === 'newer words', 'words handed over while an older hand-off starts stay for the person to answer');
    await fr(page, TILE, (f) => { while (f.tabs.length) f.closeTab(0); }); ASK = true; await hand(DRAFT); await waitSel(page, `${HO} .lcard`); await pop(784, 400);
    posts = 0; at = homeAsked(); await page.locator(`${HO} .lcard[data-provider="claude"]`).dblclick({ noWaitAfter: true, force: true }); await at;
    answer(); await waitFor(page, (t, a) => !!t.frameFor(a).testApi().homeChoice, TILE, { label: 'the hand-off\'s home question' });
    await fr(page, TILE, (f) => f.answerHomeChoice(null)); await settle(page);
    check((await fr(page, TILE, (f) => f.handoff?.draft))?.startsWith('Please move') && posts === 0 && await page.locator(`${HO} .lcard[aria-busy]`).count() === 0, 'Cancel on its home question gives the hand-off back, the words with it');
    await off();
    check(errs.length === 0, `no page errors (${errs.join(' | ')})`);

    // ---- 7. a phone ----
    const ph = await login(browser, 'admin', 'admin', { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true, deviceScaleFactor: 2 });
    const pf = await fixtures(ph.page, ph.ctx);
    for (const name of ['typical', 'full']) {
      pf.cur = CASES[name]; const tile = CASES[name].tile || TILE;
      await ph.page.goto(`${URL}/?tile=${tile}`); await waitFor(ph.page, (t, a) => !!t?.frameFor(a), tile, { timeout: 15000, label: 'the tile on the phone' });
      await fr(ph.page, tile, (f) => f.open('term')); await waitSel(ph.page, '.launcher .lcard[data-provider="xbin"]'); await waitSel(ph.page, '.launcher .lrow .lopen');
      if (name === 'full') await waitSel(ph.page, '.launcher .ljobs tr.jrow');
      const pm = await ph.page.locator('.launcher').first().evaluate(measure), small = await ph.page.locator('.launcher').first().evaluate((e) => [...e.querySelectorAll('button')].filter((b) => b.getBoundingClientRect().height > 0 && b.getBoundingClientRect().height < 32).map((b) => b.className));
      check(!wrong({ ...pm, notes: pm.notes.map((n) => ({ ...n, h: n.h - 8 })) }, pm.W, true) && pm.cols === 2 && !small.length, `a phone, ${name}: ${pm.cols} equal columns, all in reach, nothing too low for a finger (${wrong(pm, pm.W, true)} ${small})`);
      await shot(ph.page, `start-phone-${name}-${THEME}`, { fullPage: false });
    }
    const tile = CASES.full.tile; await fr(ph.page, tile, (f) => { if (f.ide.side !== 'files') f.ide.openTool('files'); }); await waitSel(ph.page, '.side.over'); await fr(ph.page, tile, (f) => { f.open({ session: 'new', draft: 'one line' }); }); await waitSel(ph.page, '[data-handoff] .lcard'); await settle(ph.page);
    const seen3 = await ph.page.locator('[data-handoff]').evaluate((e) => { const b = e.querySelector('[data-draft-from]').getBoundingClientRect(), root = e.getRootNode(); return [2, b.width / 2, b.width - 4].every((x) => e.contains(root.elementFromPoint(b.left + x, b.top + 6))); });
    check(seen3, 'on a phone too the hand-off shuts the side panel that would lie over its line');
    await shot(ph.page, `start-phone-handoff-${THEME}`, { fullPage: false });
    await closeCtx(ph.ctx, ph.page);
  } finally {
    await prefs({ harness: '', lastKind: '', harnesses: { gemini: null, codex: null } }).catch(() => {});
    await closeCtx(ctx, page);
  }
  done();
}

module.exports = { startScreen };
