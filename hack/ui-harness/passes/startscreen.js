// hack/ui-harness/passes/startscreen.js — the tile window's start screen
// (D439, web/frame-start.js), measured:
//
//   1. panes of 220 to 1400 px by 150 to 700 px, with one agent, with five
//      and three recent sessions, and with everything there is at once: all
//      of it can be reached (it starts at its top, scrolls down only), equal
//      cells in one to four columns, each name on one line and whole in its
//      title, one column width — two from about 700 px
//   2. the default and the smallest window, a split one, a phone's
//   3. a click: the working mark at once, nothing else can be started, no
//      second session from a double click, the home question and its Cancel
//   4. agents that load, couldn't be listed (Try again), aren't there, were
//      hidden; a sign-in asks for the list again
//   5. the keyboard: Tab in reading order, the arrows in the grid, Enter
//   6. the hand-off: whose words these are is in sight at every size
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
const WIDTHS = [220, 280, 380, 560, 784, 1000, 1400], HEIGHTS = [150, 220, 400, 700];
const DRAFT = 'Please move the /items endpoint to the shared contract described in apps/leads/API.md:\n- rename "qty" to "quantity"\n- return 409 on a stale version\n'
  + `${'Then check each page that calls it. '.repeat(60)}\nhttps://example.com/${'a'.repeat(300)}`;

// what the page is asked for, by the case in force; state: the tile's deployments, as paused with three files changed since
async function fixtures(page, ctx) {
  await ctx.request.post(`${URL}/api/xbin/create`, { data: { path: LONG, owner: 'org:devs', title: 'Quarterly revenue' } });
  await ctx.request.post(`${URL}/api/xbin/deployments/live-reload/pause`, { data: { tile: LONG } });
  const st = await (await ctx.request.get(`${URL}/api/xbin/deployments?tile=${encodeURIComponent(LONG)}`)).json();
  const paused = { ...st, workTree: { ...st.workTree, changed: 3 } };
  const fx = { cur: CASES.typical, provGate: null, provs: null, asks: 0 };
  const got = (k, json) => (r) => (r.request().method() === 'GET' && json() ? r.fulfill({ json: json() }) : r.fallback());
  await page.route('**/api/xbin/agent/providers?**', async (r) => { fx.asks++; await fx.provGate; return fx.provs ? fx.provs(r) : r.fulfill({ json: fx.cur.provs }); });
  await page.route('**/api/xbin/agent/history?**', got('hist', () => fx.cur.hist));
  await page.route('**/ws/term/env?**', got('env', () => fx.cur.env));
  await page.route('**/api/xbin/agent/jobs?**', got('jobs', () => fx.cur.jobs || { on: true, jobs: [] }));
  await page.route('**/api/xbin/deployments?**', got('paused', () => fx.cur.paused && paused));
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
    past: [...e.querySelectorAll('.lt, .lf, .lhint')].some((x) => x.getBoundingClientRect().right > e.getBoundingClientRect().right - 2), off: e.getAttribute('aria-disabled') === 'true' }));
  const rows = [...new Set(cells.map((c) => Math.round(c.y)))].map((y) => cells.filter((c) => Math.round(c.y) === y));
  const one = (q) => { const e = L.querySelector(q); return e && e.checkVisibility() ? at(e) : null; };
  const blocks = ['.ltop', '.lcards[data-start-cells]', '.lnotes', '.lrecent', '.ljobs'].map((q) => [q, one(q)]).filter(([, b]) => b);
  const recents = [...L.querySelectorAll('.lrow:not(.lgrey)')].map((e) => { const t = at(e.querySelector('.lname')), b = e.querySelector('.lr > *'); return { h: at(e).h, title: t.w, act: at(b).w, words: b.scrollWidth <= b.clientWidth + 1 || b.localName === 'span' }; });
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
  for (const r of m.recents) if (r.title < 56 || !r.act || !r.words || r.h > 41) bad.push(`a recent row: title ${Math.round(r.title)}, ${Math.round(r.act)}, ${r.h} px`);
  const xs = [...new Set(m.blocks.map(([, b]) => `${Math.round(b.x)}-${Math.round(b.e)}`))], want = w >= 720 && side ? 2 : 1;
  if (xs.length !== want) bad.push(`${xs.length} column widths (${xs})`);
  const y = Object.fromEntries(m.blocks.map(([q, b]) => [q, b.y]));
  if (y['.lnotes'] < y['.lcards[data-start-cells]'] || (want === 1 && y['.lrecent'] < y['.lcards[data-start-cells]'])) bad.push('something before the grid');
  if (Math.max(0, m.blocks[0][1].y) > 16) bad.push('it does not start at its top');
  return bad.join('; ');
}

async function startScreen(browser) {
  const { check, done } = checker(`startscreen-${THEME}`);
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1700, height: 1000 } });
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
      for (const w of WIDTHS) {
        const bad = [], cols = new Set();
        for (const h of HEIGHTS) {
          await size(w, h);
          const m = await page.locator('#probe .launcher').evaluate(measure), why = wrong(m, w, !!(c.hist.length || c.jobs));
          cols.add(m.cols);
          if (Math.abs(m.H - h) > 1) bad.push(`${h}: the pane is ${m.H} high`);
          if (why) bad.push(`${h}: ${why}`);
          await page.locator('#probe').screenshot({ path: `${OUT}/start-${name}-${String(w).padStart(4, '0')}x${h}-${THEME}.png` });
        }
        check(!bad.length, `${name}, a pane ${w} px wide, 150 to 700 high: all of it in reach, ${[...cols].join('/')} equal columns${bad.length ? ` — ${bad.join(' | ')}` : ''}`);
      }
      if (name !== 'full') continue;
      const off = await page.locator('#probe .lcard.lnot').evaluateAll((l) => l.map((e) => ({ line: e.querySelector('.lf').textContent, title: e.title, tab: e.tabIndex, dis: e.getAttribute('aria-disabled'), id: e.dataset.notOffered })));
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
    await prefs({ lastKind: 'agent', harness: 'codex' });
    await page.reload(); await openShell(page); await usePersonalScreen(page); await openTile(page, TILE);
    const open = async () => { await fr(page, TILE, (f) => f.open('term')); await waitSel(page, `${L} .lcard[data-provider="xbin"]`); await waitSel(page, `${L} .lrow .lopen`); };
    const pop = async (w, h) => { await fr(page, TILE, (f, t, a) => f.setPop(a), { x: 300, y: 60, w, h }); await settle(page); };
    const now = (i = 0) => page.locator(L).nth(i).evaluate(measure);
    await open(); await pop(784, 400);
    let m = await now();
    check(m.inSight === 6 && m.cells.length === 6 && m.recentTop + 24 + 28 <= m.H, `the default window, 784x400: Bash and the five agents in sight, and the recent sessions begin in it (${m.inSight} of ${m.cells.length}; recent at ${Math.round(m.recentTop)} of ${m.H})`);
    const lastOn = await page.locator(`${L} [data-hint="last"]`).evaluateAll((l) => l.map((e) => e.closest('.lcard').dataset.provider));
    check(JSON.stringify(lastOn) === '["codex"]' && m.cells.map((c) => c.name).join() === 'Bash,xbin Agent,Claude Code,Codex,Gemini CLI,OpenCode', `the one started last says so, in its place (${lastOn})`);
    await shotEl(page, `${FRAME} .pop`, `start-window-default-${THEME}`);
    await pop(380, 220); m = await now();
    check(m.inSight >= 4 && m.cells[0].name === 'Bash' && !m.out.length, `the smallest window, 380x220: Bash and three agents in sight (${m.inSight}, a pane of ${m.W}x${m.H})`);
    await shotEl(page, `${FRAME} .pop`, `start-window-smallest-${THEME}`);
    await pop(784, 400);
    await fr(page, TILE, (f) => f.ide.split('row')); await waitFor(page, (t, a) => t.frameFor(a).testApi().ide.panes.length === 2, TILE); await settle(page);
    const two = [await now(0), await now(1)];
    check(two.every((x) => !wrong(x, x.W, true) && x.cols === 2 && x.inSight === 6), `split: each pane by its own width, not the window's (${two.map((x) => `${x.W} px: ${x.cols} columns, ${x.inSight} in sight${wrong(x, x.W, true)}`).join('; ')})`);
    await shotEl(page, `${FRAME} .pop`, `start-window-split-${THEME}`);
    // the pane whose cell is started — by the keyboard too — is the one its session opens in
    const panes = await fr(page, TILE, (f) => f.ide.panes.map((p) => p.id)), other = panes.find((p) => p !== panes[0]);

    // ---- 3. a click ----
    let posts = 0, answer, asked;
    const homeAsked = () => new Promise((r) => { asked = r; });
    const TRUST = { tile: TILE, name: 'crawler', basis: 'tb_start', ownerKind: 'org', owner: 'devs', ownerName: 'Devs', editors: ['dev1'], allowed: true };
    await page.route('**/api/xbin/agent/signins/home?**', async (r) => { const wait = new Promise((res) => { answer = res; }); asked?.(); await wait; await r.fulfill({ json: { home: { ask: true, trust: TRUST } } }); });
    await page.route('**/api/xbin/agent/signins/home', (r) => (r.request().method() === 'PUT' ? r.fulfill({ json: { home: {} } }) : r.fallback()));
    await page.route('**/api/xbin/term/sessions', (r) => { if (r.request().method() !== 'POST') return r.fallback(); posts++; return r.fulfill({ status: 409, json: { error: 'you have 32 terminals and agent sessions open', refusal: 'limit', cap: 'person' } }); });
    const state = () => page.locator(L).first().evaluate((e) => ({ busy: [...e.querySelectorAll('.lcard[aria-busy]')].map((c) => `${c.dataset.provider}: ${c.querySelector('.lf').textContent}${c.classList.contains('bx-working') && c.classList.contains('agent') ? '*' : ''}`),
      free: e.querySelectorAll('.lcard:not([aria-disabled])').length, resume: e.querySelectorAll('.lr button:not(:disabled)').length, h: Math.round(e.querySelector('.lcards').getBoundingClientRect().height) }));
    const s0 = await state();
    let at = homeAsked();
    const box = await cell('claude').boundingBox();
    await page.mouse.dblclick(box.x + 40, box.y + 20); await at; // two clicks before xbind has said anything
    const s1 = await state();
    check(JSON.stringify(s1.busy) === '["claude: starting*"]' && s1.free === 0 && s1.resume === 0 && s1.h === s0.h && s0.free === 6, `a click is answered at once: its cell wears the working mark, nothing else can be started, nothing moves (${JSON.stringify(s1)})`);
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
    answer(); await waitFor(page, (t, a) => !!t.frameFor(a).testApi().homeChoice, TILE, { label: 'the home question, again' });
    await fr(page, TILE, (f) => f.answerHomeChoice('fresh'));
    await waitFor(page, (t, a) => t.frameFor(a).testApi().tabs.length > 0, TILE, { label: 'the session\'s tab' }); await settle(page);
    const got = await fr(page, TILE, (f) => ({ tabs: f.tabs.map((t) => t.provider), panes: f.ide.panes.map((p) => [p.id, p.tabs.length]) }));
    check(JSON.stringify(got.tabs) === '["claude"]' && posts === 1 && got.panes.find(([id]) => id === other)[1] === 1, `Enter twice and the + menu, one answer: one session, in the pane its cell is in (${JSON.stringify(got)}, ${posts} asked for)`);
    await fr(page, TILE, (f) => { while (f.tabs.length) f.closeTab(0); });

    // ---- 4. loading, failed, none, hidden ----
    const fresh = async (wait = `${L} .lcard`) => { await page.reload(); await openShell(page); await fr(page, TILE, (f) => { f.open('term'); if (f.ide.panes.length > 1) f.ide.closePane(f.ide.focus); }); await pop(784, 400); await waitSel(page, wait); };
    let let_go; fx.provGate = new Promise((r) => { let_go = r; });
    await fresh(`${L} .lghost`);
    const greys = await page.locator(L).evaluate((e) => ({ n: e.querySelectorAll('.lghost').length, bash: e.querySelector('.lcard .lt').textContent, h: [...e.querySelectorAll('.lcards > .lcard, .lghost')].map((c) => Math.round(c.getBoundingClientRect().height)), said: e.querySelector('[role="status"]')?.textContent, words: /loading/i.test(e.querySelector('.lcards').innerText.replace(/Loading the coding agents/, '')) }));
    check(greys.n === 5 && greys.bash === 'Bash' && new Set(greys.h).size === 1 && greys.said && !greys.words, `while they load: Bash, and grey cells of its size (${JSON.stringify(greys)})`);
    await shotEl(page, `${FRAME} .pop`, `start-window-loading-${THEME}`);
    const h0 = greys.h[0];
    let_go(); fx.provGate = null; await waitSel(page, `${L} .lcard[data-provider="xbin"]`);
    m = await now();
    check(m.cells.every((c) => Math.round(c.h) === h0) && await page.locator(`${L} .lghost`).count() === 0, 'they take the grey ones\' places');
    fx.provs = (r) => r.fulfill({ status: 500, body: 'x' });
    await fresh(`${L} [data-agents-failed]`);
    check(await page.locator(`${L} .lghost`).count() === 0 && await bash().isEnabled(), 'a listing that failed says so, Bash still there');
    await shotEl(page, `${FRAME} .pop`, `start-window-failed-${THEME}`);
    fx.provs = null; await page.locator(`${L} [data-again]`).click(); await waitSel(page, `${L} .lcard[data-provider="xbin"]`);
    check(await page.locator(`${L} [data-agents-failed]`).count() === 0, 'Try again lists them');
    fx.cur = { ...CASES.typical, provs: [] }; await fresh(`${L} [data-agents-none]`);
    check(/^No coding agent is offered on this tile$/.test(await page.locator(`${L} [data-agents-none]`).innerText()), 'none at all says so');
    fx.cur = { ...CASES.typical, provs: FIVE.map((p) => ({ ...p, llm: undefined })) }; await fresh(`${L} .lcard[data-provider="xbin"]`);
    m = await now();
    check(await page.locator(`${L} .lcards .lf`).count() === 0 && !m.uneven && m.inSight === 6, 'nothing to say of any: a cell is its name, all of one height');
    // a sign-in on this page asks again (D3), what is shown staying meanwhile
    fx.cur = { ...CASES.typical, provs: FIVE.map((p) => (p.id === 'gemini' ? P('gemini', 'Gemini CLI', 'own') : p)) };
    const asks = fx.asks; await page.evaluate(() => document.body.dispatchEvent(new CustomEvent('bx-signins-changed', { bubbles: true, composed: true })));
    await page.locator(`${L} .lcard[data-provider="gemini"] .lf`, { hasText: 'your sign-in' }).waitFor({ timeout: 10000 }).catch(() => {});
    check(fx.asks === asks + 1 && await cell('gemini').locator('.lf').innerText() === 'your sign-in', `a sign-in made: its cell says so without a reload (${fx.asks - asks} asked)`);
    // …and so does a session of the tile that starts or ends (it may have signed one in): asked for beside the page, as another window would
    const until = async (cond) => { for (let i = 0; i < 100 && !cond(); i++) await page.waitForTimeout(50); return cond(); };
    let n = fx.asks; const made = await (await ctx.request.post(`${URL}/api/xbin/term/sessions`, { data: { cwd: TILE, kind: 'agent', provider: 'fake' } })).json();
    const began = await until(() => fx.asks > n); await waitFor(page, (t, a) => t.frameFor(a).testApi().tabs.length === 1, TILE); n = fx.asks;
    await ctx.request.delete(`${URL}/api/xbin/term/sessions/${encodeURIComponent(made.id)}`);
    check(!!made.id && began && await until(() => fx.asks > n), `a session that starts, and one that ends, asks again (${made.id ? '' : JSON.stringify(made)})`);
    await fr(page, TILE, (f) => { while (f.tabs.length) f.closeTab(0); });
    await prefs({ harnesses: { gemini: { hidden: true }, codex: { hidden: true } } }); await fresh(`${L} details[data-hidden-by-you]`);
    await page.locator(`${L} details[data-hidden-by-you] summary`).click(); await settle(page);
    const fold = await page.locator(`${L} details[data-hidden-by-you]`).evaluate((d) => { const b = (q) => d.querySelector(q).getBoundingClientRect(); return { tip: d.querySelector('summary').title, gap: b('[data-hidden-settings]').top - b('.lcards').bottom, w: [b('.lcard').width, d.getRootNode().querySelector('.lcards[data-start-cells] .lcard').getBoundingClientRect().width].map(Math.round) }; });
    check(/hid these/.test(fold.tip) && fold.gap >= 8 && fold.w[0] === fold.w[1], `"Hidden by you": why in its tip, its cells as the others, the settings button clear of them (${JSON.stringify(fold)})`);
    await shotEl(page, `${FRAME} .pop`, `start-window-hidden-${THEME}`);
    await prefs({ harnesses: { gemini: null, codex: null } });

    // ---- 5. the keyboard ----
    fx.cur = CASES.typical; await fresh(`${L} .lcard[data-provider="xbin"]`); await waitSel(page, `${L} .lrow .lopen`);
    const on = () => page.evaluate(() => { let e = document.activeElement; while (e?.shadowRoot?.activeElement) e = e.shadowRoot.activeElement; return e?.querySelector?.('.lt, .lname')?.textContent || e?.textContent?.trim() || e?.getAttribute?.('aria-label') || ''; });
    await bash().focus();
    const path = [];
    for (const k of ['ArrowRight', 'ArrowDown', 'ArrowLeft', 'ArrowUp', 'End', 'ArrowDown', 'Home']) { await page.keyboard.press(k); path.push(await on()); }
    check(path.join() === 'xbin Agent,Gemini CLI,Codex,Bash,OpenCode,OpenCode,Bash', `the arrows move in the grid (${path})`);
    const tabs = []; for (let i = 0; i < 7; i++) { await page.keyboard.press('Tab'); tabs.push(await on()); }
    check(tabs.join() === 'xbin Agent,Claude Code,Codex,Gemini CLI,OpenCode,Add a weekly total under the chart,Resume', `Tab goes through it as it is read (${tabs})`);
    await page.keyboard.press('Shift+Tab'); await page.keyboard.press('Shift+Tab');
    const ring = await cell('opencode').evaluate((e) => { const s = getComputedStyle(e); return s.outlineStyle !== 'none' && parseFloat(s.outlineWidth) >= 2; });
    check(ring && await on() === 'OpenCode', 'the focus is seen');
    const names = await page.locator(`${L} .lcards`).first().evaluate((e) => [...e.querySelectorAll('.lcard')].map((c) => c.innerText.replace(/\s+/g, ' ')));
    check(names[0] === 'Bash shell' && names.includes('Claude Code last your sign-in'), `a screen reader hears its name and state (${names})`);

    // ---- 6. the hand-off ----
    await fr(page, TILE, (f, t, draft) => { f.open({ session: 'new', draft }); }, DRAFT);
    const HO = `${FRAME} [data-handoff]`; await waitSel(page, `${HO} .lcard[data-provider="xbin"]`);
    for (const [w, h, dock] of [[784, 400], [380, 220], [420, 600], [1100, 460], [380, 220, 'logs']]) { // (the dock leaves the smallest window no room for a pane: the hand-off lies over it too)
      await pop(w, h);
      if (dock) { await fr(page, TILE, (f, t, d) => f.ide.openTool(d), dock); await settle(page); }
      const from = () => page.locator(HO).evaluate((e) => { const r = e.getBoundingClientRect(), f = e.querySelector('[data-draft-from]'), b = f.getBoundingClientRect(), mid = e.getRootNode().elementFromPoint(b.left + 4, b.top + b.height / 2); return b.top >= r.top && b.bottom <= r.bottom && b.left >= r.left && b.right <= r.right + 0.5 && f.scrollWidth <= f.clientWidth && (mid === f || f.contains(mid)) && /not your words/.test(f.textContent); });
      const top = await from(), hm = await page.locator(`${HO} .lscroll`).evaluate(measure);
      await page.locator(HO).evaluate((h) => { for (const e of [h, ...h.querySelectorAll('.lscroll, [data-draft]')]) e.scrollTop = e.scrollHeight; }); // (whatever of it scrolls) await settle(page);
      const end = await from(), last = await page.locator(`${HO} .lcard`).last().evaluate((e) => { const b = e.getBoundingClientRect(), r = e.closest('.lscroll').getBoundingClientRect(); return b.bottom <= r.bottom + 0.5; });
      const words = await page.locator(`${HO} [data-draft]`).evaluate((d) => ({ side: d.scrollWidth <= d.clientWidth, x: d.scrollHeight > d.clientHeight }));
      check(top && end && last && !hm.out.length && !hm.uneven && hm.SW <= hm.W && words.side && words.x && hm.cells.length === 5, `the hand-off at ${w}x${h}${dock ? ', the logs open' : ''}: whose words these are is in sight at the top and at the end, every cell in reach (${JSON.stringify({ top, end, last, out: hm.out, cols: hm.cols, words })})`);
      await page.locator(`${HO} .lscroll`).evaluate((e) => { e.scrollTop = 0; e.querySelector('[data-draft]').scrollTop = 0; });
      await shotEl(page, `${FRAME} .pop`, `start-handoff-${w}x${h}${dock ? `-${dock}` : ''}-${THEME}`);
      if (dock) await fr(page, TILE, (f, t, d) => f.ide.openTool(d), dock);
    }
    await pop(784, 400);
    posts = 0; at = homeAsked(); await page.locator(`${HO} .lcard[data-provider="claude"]`).dblclick({ noWaitAfter: true, force: true }); await at;
    answer(); await waitFor(page, (t, a) => !!t.frameFor(a).testApi().homeChoice, TILE, { label: 'the hand-off\'s home question' });
    await fr(page, TILE, (f) => f.answerHomeChoice(null)); await settle(page);
    check((await fr(page, TILE, (f) => f.handoff?.draft))?.startsWith('Please move') && posts === 0 && await page.locator(`${HO} .lcard[aria-busy]`).count() === 0, 'Cancel on its home question gives the hand-off back, the words with it');
    await page.locator(`${HO} [data-handoff-cancel]`).click(); await settle(page);
    check(await page.locator(HO).count() === 0, 'Not now puts it away');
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
    await closeCtx(ph.ctx, ph.page);
  } finally {
    await prefs({ harness: '', lastKind: '', harnesses: { gemini: null, codex: null } }).catch(() => {});
    await closeCtx(ctx, page);
  }
  done();
}

module.exports = { startScreen };
