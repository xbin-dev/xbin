// hack/ui-harness/passes/adminseveral.js — the sessions on several tiles
// (D441) where an admin sees what runs, with the scripted agent running for
// dev1, a member, on six tiles, another on two, and a session on one tile
// beside them:
//   A. the console's Sandboxes: their group first, by tile and by org; a row
//      says whose, on what (an icon a tile, named by its tooltip), the coding
//      agent, CPU, memory of its limit and since when; found by each of its
//      tiles; counted once in every total; Stop on every session's row and on
//      no backend's: it asks once, whose it is, and ends it — and dev1's
//      window says of it what it says of one on one tile;
//   B. Resources: their table under the live tiles, not among them and not in
//      the totals, one cursor with the other charts, a row opens, Stop;
//   C. a tile's Runtime: dev1's own row says "6 tiles", with no use and no
//      process of it there; sales1 only counts it; the admin sees the row;
//   D. an xbind that says a VM of theirs (routed: none runs here) has it in
//      the VM budget under their name;
//   E. past a hundred rows (routed) the listing folds, their group first;
//   the pictures at 1440, 1024 and 390, in both themes
//   (out/admin-several-<view>-<width>-<theme>.png).
// Unisolated: the scripted agent is a host path. Nothing has a cgroup here, so
// the pictures' memory limits and leaves are routed in, as an installed xbind
// has them; the real limit is test/limits' TestSeveralTilesMemoryOfWhat.
const { URL, login, closeCtx, settle, sleep, fr, waitFor, openShell, usePersonalScreen, openTile, shot, checker } = require('../lib');

const enc = encodeURIComponent;
const SIX = ['apps/crawler', 'apps/consumer', 'apps/deployy', 'apps/leads', 'apps/pinned', 'apps/reloady'], TWO = ['apps/crawler', 'apps/leads'], ONE = 'apps/leads';
const GiB = 2 ** 30;
const LONG = ['apps/customerloyaltyprogrammereports', 'apps/leads']; // (one word, wider than a phone's first column: it has no place of its own to break at)

async function until(fn, label, ms = 20000) {
  for (const end = Date.now() + ms; ;) {
    const v = await Promise.resolve().then(fn).catch(() => null);
    if (v) return v;
    if (Date.now() > end) throw new Error(`waited for ${label}`);
    await sleep(80);
  }
}

// every word and title of the console's body, shadow roots included
const WORDS = `(() => {
  const out = [], walk = (n) => { for (const c of n.childNodes) {
    if (c.nodeType === 3) out.push(c.textContent);
    else if (c.nodeType === 1) { if (c.title) out.push(c.title); if (c.shadowRoot) walk(c.shadowRoot); walk(c); } } };
  walk(document.querySelector('bx-admin').renderRoot.querySelector('.body')); return out.join(' '); })()`;

async function adminSeveral(browser) {
  const { check, done, skip } = checker('admin-several');
  if (process.env.HARNESS_ISOLATE === '1') { skip('the scripted agent (XBIN_AGENT_FAKE, a host path) can\'t start inside a tile\'s sandbox under HARNESS_ISOLATE=1: run it unisolated'); done(); return; }
  const D = await login(browser, 'dev1', 'devpass123', { viewport: { width: 1500, height: 950 } });
  const A = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
  const p = A.page, errs = [];
  p.on('pageerror', (e) => errs.push(e.message));
  const get = async (ctx, path) => (await ctx.request.get(`${URL}/api/xbin${path}`)).json();
  const post = async (ctx, path, data) => { const r = await ctx.request.post(`${URL}/api/xbin${path}`, { data }); if (!r.ok()) throw new Error(`POST ${path}: ${r.status()} ${await r.text()}`); return r.json(); };
  const open = async (cwd, tiles) => (await post(D.ctx, '/term/sessions', { cwd, kind: 'agent', provider: 'fake', mode: 'yolo', ...(tiles ? { tiles } : {}) })).id;
  const tab = async (id) => { await p.goto(`${URL}/c/tiles/admin/#${id}`); await p.reload(); };
  const asks = [];
  let answer = false;
  p.on('dialog', (d) => { asks.push(d.message()); (answer ? d.accept() : d.dismiss()).catch(() => { }); });
  const made = [];
  let going = true;
  const go = async () => { if (!going) return; going = false; const r = await D.ctx.request.put(`${URL}/api/xbin/code/file?component=${enc(SIX[0])}&file=go`, { data: { content: 'go\n', base: '' } }); if (!r.ok()) throw new Error(`PUT go: ${r.status()} ${await r.text()}`); };
  try {
    for (const t of ['crawler', 'consumer']) await A.ctx.request.get(`${URL}/api/apps/${t}/`); // two backends run
    const six = await open(SIX[0], SIX), two = await open(TWO[0], TWO), one = await open(ONE);
    made.push(six, two, one);
    await post(D.ctx, `/term/sessions/${six}/prompt`, { text: 'fakeacp-steps: until [ -e go ]; do :; done; rm go' }); // it works: a core of its own, until go is there (a command outlives its session here)
    await until(async () => (await get(A.ctx, '/sandboxes')).sandboxes.find((e) => e.id === six)?.stats, 'its first sample');

    // ---- A: Sandboxes ----
    await tab('sandboxes');
    const ROW = (id) => p.locator(`tr[data-sbx-id="${id}"]`);
    await ROW(six).waitFor({ timeout: 15000 });
    await until(async () => /\d/.test(await ROW(six).locator('td').nth(5).innerText()), 'its memory drawn');
    const groups = () => p.locator('tr.sbx-group').evaluateAll((els) => els.map((e) => e.querySelector('.gname').textContent));
    const inGroup = () => p.locator('table.sbx').first().evaluate((t) => { const out = {}; let g = ''; for (const r of t.rows) { if (r.classList.contains('sbx-group')) g = r.querySelector('.gname').textContent; else if (r.dataset.sbxId) (out[g] ||= []).push(r.dataset.sbxId); } return out; });
    for (const by of ['tile', 'org']) {
      await p.selectOption('select[data-sbx-group]', by); await settle(p);
      const g = await groups(), m = await inGroup();
      check(g[0] === 'Multi-tile' && g.filter((x) => x === 'Multi-tile').length === 1 && [...m['Multi-tile']].sort().join() === [six, two].sort().join() && Object.values(m).flat().filter((x) => x === six).length === 1,
        `grouped by ${by}: a group of their own, first, each session once (${g.slice(0, 4).join(', ')})`);
    }
    await p.selectOption('select[data-sbx-group]', '');
    const api = await get(A.ctx, '/sandboxes'), row = api.sandboxes.find((e) => e.id === six);
    check(JSON.stringify(row.tiles) === JSON.stringify(SIX) && !row.name && row.user === 'dev1' && row.owners.includes('org:devs') && row.owners.includes('org:sales'), `xbind says whose and on what, and not its name (${JSON.stringify({ user: row.user, name: row.name, owners: row.owners })})`);
    const said = (await ROW(six).innerText()).replace(/\s+/g, ' ');
    const names = await ROW(six).locator('.mt').evaluateAll((els) => els.map((e) => e.title));
    check(/^agent fake crawler and 5 more /.test(said) && / dev1 /.test(said) && /running/.test(said) && names.join() === SIX.join(), `its row: agent, whose, its tiles as icons by name (${said})`);
    check(/^since /.test(await ROW(six).locator('td').nth(7).getAttribute('title')), 'since when, in the tooltip of how long');
    check(await ROW(six).locator('[data-sbx-personal]').count() === 0, "it isn't said to be on a partitioned tile");
    // the search: by each of its tiles, by an org of one of them
    const shown = async (q) => { await p.locator('[data-sbx-ctl] input.q').fill(q); await settle(p); return p.locator('tr[data-sbx-id]').evaluateAll((els) => els.map((e) => e.dataset.sbxId)); };
    const found = [];
    for (const t of SIX) if ((await shown(t)).filter((x) => x === six).length === 1) found.push(t);
    check(found.length === 6, `the search finds it by each of its tiles, once (${found.length} of 6)`);
    check((await shown('org:sales')).includes(six) && !(await shown('apps/racks')).includes(six), 'and by the org of one of them, and by no other tile');
    await p.locator('[data-sbx-clear]').click(); await settle(p);
    // the totals: every one counts it once
    const t = await p.evaluate(() => {
      const r = document.querySelector('bx-admin').renderRoot.querySelector('bx-admin-sandboxes').renderRoot, n = (k) => Number(r.querySelector(`[data-sbx-fig="${k}"] .n`)?.textContent || 0);
      const rows = [...r.querySelectorAll('tr[data-sbx-id]')].map((e) => e.dataset.sbxKind), orgs = [...r.querySelectorAll('[data-sbx-fig^="org:"]')].map((b) => [b.querySelector('.w').textContent, Number(b.querySelector('.n').textContent)]);
      return { rows: rows.length, state: n('state:running') + n('state:draining'), mode: n('mode:host'), orgs, active: r.querySelector('bx-admin-active').testApi().cur, term: rows.filter((k) => k === 'agent' || k === 'terminal').length };
    });
    check(t.state === t.rows && t.mode === t.rows && t.orgs.reduce((x, [, k]) => x + k, 0) === t.rows && t.active.terminals === t.term && JSON.stringify(t.orgs.at(-1)) === '["Multi-tile",2]',
      `counted once in every total (${JSON.stringify(t)})`);
    await p.locator('[data-sbx-fig="org:*several"]').click(); await settle(p);
    check((await p.locator('tr[data-sbx-id]').count()) === 2 && (await p.locator('[data-sbx-filter="org"]').innerText()) === 'Multi-tile', 'their figure filters the listing to them');
    await p.reload(); await ROW(six).waitFor({ timeout: 15000 });
    check((await p.locator('tr[data-sbx-id]').count()) === 2, 'also after a reload'); await p.locator('[data-sbx-clear]').click(); await settle(p);
    // Stop: on every session's row, on nothing else's
    const stops = await p.locator('tr[data-sbx-id]').evaluateAll((els) => els.map((e) => [e.dataset.sbxKind, !!e.querySelector('[data-session-stop]')]));
    check(stops.every(([k, s]) => s === (k === 'agent' || k === 'terminal')) && stops.some(([k]) => k === 'backend'), `Stop on every session's row and on no backend's (${JSON.stringify(stops)})`);

    // dev1 has both sessions' tabs open: what the window says when they are stopped
    await openShell(D.page); await usePersonalScreen(D.page);
    for (const [tile, id] of [[TWO[0], two], [ONE, one]]) { await openTile(D.page, tile); await D.page.evaluate(([x, s]) => document.querySelector('bx-shell').testApi().frameFor(x).open({ session: s }), [tile, id]); }
    const ends = async (tile, id) => { await waitFor(D.page, (sh, a) => { const x = sh.frameFor(a.tile).testApi().tabs.find((s) => s.id === a.id); return !!x && x.ended; }, { tile, id }, { timeout: 20000, label: `dev1's tab of ${id} says it ended` }); return (await D.page.locator(`bx-frame[src="${tile}"] .pop bx-agent .status.ended`).first().innerText()).replace(/\s+/g, ' ').trim(); };
    const stop = async (id) => { asks.length = 0; answer = false; await ROW(id).locator('[data-session-stop]').click(); await settle(p); const no = asks.slice(); answer = true; asks.length = 0; await ROW(id).locator('[data-session-stop]').click(); await ROW(id).waitFor({ state: 'detached', timeout: 20000 }); return { no, yes: asks.slice() }; };
    const s1 = await stop(one), w1 = await ends(ONE, one);
    check(s1.no.length === 1 && s1.yes.length === 1 && s1.yes[0] === "Stop dev1's agent session (fake) on apps/leads? It ends now, with whatever runs in it. What it has written stays.", `one tile: it asks once, whose it is; no keeps it, yes ends it (${JSON.stringify(s1)})`);
    const s2 = await stop(two), w2 = await ends(TWO[0], two);
    check(s2.no.length === 1 && s2.yes.length === 1 && s2.yes[0].startsWith("Stop dev1's agent session (fake) on apps/crawler and 1 more tile? ") && TWO.every((x) => s2.yes[0].includes(`\n${x}`)), `several: the same, with its tiles by name (${JSON.stringify(s2.yes)})`);
    check(w1 && w1 === w2, `dev1's window says the same of both: "${w1}"`);
    check(!(await get(D.ctx, `/term/sessions?cwd=${enc(TWO[1])}&several=1`)).some((r) => r.id === two) && (await get(A.ctx, '/sandboxes')).sandboxes.some((e) => e.id === six), 'gone for its person, and the other runs on');
    check(!/·/.test(await p.evaluate(WORDS)), 'sandboxes: no "·"');

    // ---- B: Resources ----
    await tab('resources');
    const SR = p.locator(`tr[data-st-several="${six}"]`);
    await SR.waitFor({ timeout: 15000 });
    await until(() => SR.locator('bx-chart').first().evaluate((el) => el.series[0].values.filter((v) => v !== null).length >= 3), 'its samples');
    const rt = (await get(A.ctx, '/runtime')).stats, mine = rt.several.find((s) => s.id === six);
    check(rt.several.length === 1 && mine.user === 'dev1' && mine.label === 'fake' && JSON.stringify(mine.tiles) === JSON.stringify(SIX) && mine.series.length >= 3 && mine.cur.cpu > 20 && !rt.tiles.some((x) => x.path === undefined || x.path === six),
      `/runtime has its use beside the tiles', not as one (${JSON.stringify({ cpu: mine.cur.cpu, points: mine.series.length })})`);
    const head = (await p.locator('[data-st-several-head]').innerText()).replace(/\s+/g, ' ');
    const text = (await SR.innerText()).replace(/\s+/g, ' ');
    check(/^multi-tile 1 session, not in the workspace totals$/i.test(head) && /^crawler and 5 more fake dev1 /.test(text), `their own table under the live tiles (${head} | ${text})`);
    const sums = await p.evaluate(() => {
      const r = document.querySelector('bx-admin').renderRoot.querySelector('bx-admin-runtime').renderRoot;
      const v = r.querySelector('[data-st-chart="total cpu"]').series[0].values.filter((x) => x !== null);
      return { total: v.at(-1), max: Math.max(...v), tiles: r.querySelectorAll('tr[data-st-row]').length };
    });
    check(sums.max < mine.cur.cpu && sums.tiles === rt.tiles.length, `the totals are the tiles' alone, as they say (${JSON.stringify(sums)} beside its ${mine.cur.cpu}%)`);
    await SR.locator('bx-chart').first().scrollIntoViewIfNeeded();
    const cell = await SR.locator('bx-chart').first().boundingBox();
    await p.mouse.move(cell.x + cell.width - 12, cell.y + cell.height - 6);
    check(await until(() => p.locator('[data-st-chart="total mem"]').evaluate((el) => el.hasAttribute('data-cursor')), 'the cursor', 5000), 'one cursor with the other charts of the tab');
    await SR.locator('td').first().click(); await settle(p);
    check(await p.locator(`[data-st-chart="${six} cpu"], [data-st-chart="${six} mem"]`).count() === 2, 'a row opens to its big charts');
    const filter = async (q) => { await p.locator('input[placeholder="filter by name prefix…"]').fill(q); await settle(p); return SR.count(); };
    check(await filter('apps/rel') === 1 && await filter('apps/racks') === 0 && await filter('dev1') === 1, 'the live tiles\' filter finds it by any of its tiles, and by its person'); await filter('');
    check(!/·/.test(await p.evaluate(WORDS)), 'resources: no "·"');

    // ---- C: a tile's Runtime ----
    const runtime = async (page, tile) => {
      await fr(page, tile, (f) => f.open('runtime'));
      await waitFor(page, (sh, x) => { const r = sh.frameFor(x)?.testApi().runtime; return !!r && r.parts.procs.loaded; }, tile, { timeout: 20000, label: `the Runtime of ${tile}` });
      return page.locator(`bx-frame[src="${tile}"] bx-tile-runtime`).evaluate((el, id) => {
        const r = el.shadowRoot, tr = r.querySelector(`tr.sb[data-sb="${CSS.escape(id)}"]`), a = el.testApi().answers.procs, sb = a.sandboxes.find((s) => s.id === id);
        return { row: tr ? [...tr.cells].map((c) => c.innerText.replace(/\s+/g, ' ').trim()) : null, fold: !!tr?.querySelector('.fold'), tip: tr?.querySelector('.bx-facts span')?.title || '', why: tr?.cells[2]?.title || '', usage: sb?.usage, procs: sb?.procs.length, others: a.others.sandboxes, words: r.querySelector('tr.others')?.textContent.trim() || '' };
      }, six);
    };
    await fr(D.page, ONE, (f) => f.setPop({ x: 60, y: 60, w: 1300, h: 860 }));
    const own = await runtime(D.page, ONE);
    check(!!own.row && /6 tiles/.test(own.row[0]) && /dev1 \(you\)/.test(own.row[0]) && own.tip === SIX.join('\n') && own.row[2] === '—' && own.row[3] === '—' && !own.fold && own.procs === 0 && own.usage.cpu === null,
      `dev1's own, in another of its tiles: "6 tiles", its use and its processes not that tile's (${JSON.stringify(own)})`);
    await D.page.locator(`bx-frame[src="${ONE}"] section.procs`).scrollIntoViewIfNeeded().catch(() => { });
    await shot(D.page, 'admin-several-tile-runtime');
    const S = await login(browser, 'sales1', 'salespass123', { viewport: { width: 1500, height: 950 } });
    try {
      await openShell(S.page); await usePersonalScreen(S.page); await openTile(S.page, ONE);
      const o = await runtime(S.page, ONE);
      check(!o.row && o.others === 1 && /^1 other person's sandbox/.test(o.words), `another person of that tile: counted, not told (${JSON.stringify(o)})`);
    } finally { await closeCtx(S.ctx, S.page); }
    const adm = (await get(A.ctx, `/tiles/runtime/procs?tile=${enc(ONE)}`)).sandboxes.find((s) => s.id === six);
    check(adm?.owner === 'dev1' && !adm.name && adm.tiles.length === 6 && adm.procs.length === 0 && adm.usage.cpu === null, `an admin: whose and on what, without its name (${JSON.stringify(adm)})`);
    const hist = (await get(A.ctx, `/tiles/runtime?tile=${enc(ONE)}&range=1h`)).series || {};
    check(!(hist.cpuMax || []).some((v) => v > 0.2), 'and that tile\'s history has none of the core it uses');

    // ---- D: the VM budget, routed ----
    const vm = async (r) => {
      const x = await r.fetch(), j = await x.json(), pol = { terminals: true, backends: true, tiles: false, memMiB: 2048, vcpus: 2, maxVMs: 8, budgetMiB: 16384, diskGiB: 20, tilesBudgetMiB: 8192 };
      j.health.isolation.isolate = true;
      j.health.vm = { available: true, policy: pol, stored: {}, used: { vms: 3, memMiB: 5120 }, usedTiles: { vms: 0, memMiB: 0 }, usedBy: { 'apps/crawler': { vms: 1, memMiB: 1024 } }, usedSeveral: { vms: 2, memMiB: 4096 } };
      return r.fulfill({ response: x, json: j });
    };
    await p.route('**/api/xbin/sandboxes', vm); await tab('sandboxes');
    await p.locator('.sbx-by').waitFor({ timeout: 15000 });
    const by = (await p.locator('.sbx-by').innerText()).replace(/\s+/g, ' ').trim(), segs = await p.locator('.sbx-budget .seg').evaluateAll((els) => els.map((e) => e.title));
    check(by === 'Multi-tile 4 GiB apps/crawler 1 GiB' && segs[0] === 'Multi-tile: 2 VMs, 4 GiB', `their VMs in the budget under their name (${by} | ${segs.join(' | ')})`);
    await p.unroute('**/api/xbin/sandboxes', vm);

    // ---- E: past a hundred rows, folded (routed) ----
    const many = async (r) => {
      const x = await r.fetch(), j = await x.json();
      j.sandboxes = [...j.sandboxes.filter((e) => e.tiles), ...Array.from({ length: 130 }, (_, i) => ({ id: `b${i}`, kind: 'backend', class: 'apps', tile: `many/t${i % 26}`, gen: 1, mode: 'namespace', owner: `org:o${i % 3}`, started: new Date().toISOString(), uptimeSec: i, stats: { cpu: 1, mem: 2 ** 20, pids: 1, scope: 'sandbox' } }))];
      return r.fulfill({ response: x, json: j });
    };
    await p.route('**/api/xbin/sandboxes', many); await tab('sandboxes');
    await p.locator('[data-sbx-folded]').waitFor({ timeout: 15000 });
    const note = await p.locator('[data-sbx-count]').innerText(), first = p.locator('tr.sbx-group').first();
    check(note === '131 of 131, in 26 tiles and Multi-tile' && await first.locator('.gname').innerText() === 'Multi-tile' && await ROW(six).count() === 0, `a long listing: folded, theirs first and not taken for a tile (${note})`);
    await first.locator('button.grp').click(); await settle(p);
    check(await ROW(six).count() === 1 && await p.locator('tr[data-sbx-id]').count() === 1, 'and it opens to them');
    await p.unroute('**/api/xbin/sandboxes', many);

    // ---- the pictures ----
    made.push(await open(TWO[0], TWO));
    const limits = async (r) => { const x = await r.fetch(), j = await x.json(); for (const s of [...(j.sandboxes || []), ...(j.stats?.several || [])]) { if (s.tiles && s.id !== six) s.tiles = LONG; if (s.tiles) s.memMax = Math.min(4, s.tiles.length) * 2 * GiB; if (s.kind === 'backend') s.leaf = `${s.tile.replace('/', '~')}-0d38f4f5`; else if (s.pid) { s.leaf = `term-${s.id}`; s.mode = 'namespace'; } } return r.fulfill({ response: x, json: j }); };
    for (const theme of ['dark', 'light']) {
      for (const width of theme === 'dark' ? [1440, 1024, 720, 390] : [1440, 1024, 390]) {
        const C = await login(browser, 'admin', 'admin', { viewport: { width, height: 900 }, colorScheme: theme });
        await C.page.route('**/api/xbin/sandboxes', limits); await C.page.route('**/api/xbin/runtime', limits);
        for (const [view, sel, at] of [['sandboxes', `tr[data-sbx-id="${six}"]`, '[data-sbx-ctl]'], ['resources', `tr[data-st-several="${six}"]`, '[data-st-several-head]']]) {
          await C.page.goto(`${URL}/c/tiles/admin/#${view}`); await C.page.reload();
          await C.page.locator(sel).waitFor({ timeout: 15000 });
          await until(async () => /\d/.test(await C.page.locator(sel).innerText()), 'its figures');
          if (view === 'sandboxes') check(/of 8\.0G/.test(await C.page.locator(sel).innerText()), `${width} ${theme}: its memory, and of what`);
          await C.page.locator(at).first().evaluate((e) => { e.scrollIntoView({ block: 'start' }); scrollBy(0, -140); });
          await settle(C.page);
          await shot(C.page, `admin-several-${view}-${width}-${theme}`, { fullPage: false });
          const w = await C.page.evaluate((q) => { const a = document.querySelector('bx-admin').renderRoot, el = [...a.querySelectorAll('.body > *')].map((x) => x.renderRoot?.querySelector(q)).find(Boolean), b = el.querySelector('[data-session-stop]').getBoundingClientRect(); return [document.documentElement.scrollWidth, innerWidth, Math.round(b.right), Math.round(b.width)]; }, sel);
          if (view === 'resources') check(/customerloyaltyprogrammereports and 1 more/.test((await C.page.evaluate(WORDS)).replace(/\s+/g, ' ')), `${width} ${theme}: the long name is drawn`);
          check(w[0] <= w[1] && w[2] <= w[1] && w[3] > 0, `${view} ${width} ${theme}: nothing past the edge, Stop on the screen (${w.join(' ')})`);
        }
        await closeCtx(C.ctx, C.page);
      }
    }

    // Resources' Stop ends one too
    await go(); await until(async () => (await get(A.ctx, '/sandboxes')).sandboxes.find((e) => e.id === six)?.status === 'idle', 'its turn over');
    await tab('resources'); await SR.waitFor({ timeout: 15000 }); asks.length = 0; answer = true;
    await SR.locator('[data-session-stop]').click();
    await SR.waitFor({ state: 'detached', timeout: 20000 });
    check(asks.length === 1 && asks[0].startsWith("Stop dev1's agent session (fake) on apps/crawler and 5 more tiles? "), `Stop in the table: asked once, gone (${JSON.stringify(asks)})`);
    check(!errs.length, `no page error (${errs.slice(0, 2)})`);
  } finally {
    await go().catch(() => { });
    for (const id of made) await A.ctx.request.delete(`${URL}/api/xbin/term/sessions/${id}`).catch(() => { });
    await closeCtx(A.ctx, A.page); await closeCtx(D.ctx, D.page);
  }
  done();
}

module.exports = { adminSeveral };
