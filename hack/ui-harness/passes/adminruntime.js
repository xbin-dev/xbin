// hack/ui-harness/passes/adminruntime.js — the admin console's runtime tabs
// for a big workspace (D323), against the real API unless a part says why it
// routes:
//   A. active sandboxes, on resources and on sandboxes: three named series
//      (words and marks), the figures equal to GET /sandboxes' rows counted
//      by class (a backend spawned, a shell opened), the numbers at a time on
//      focus; on resources a figure opens the sandboxes tab filtered; one
//      cursor across the resources tab's charts (D389): hovering the CPU
//      total puts it on every chart of the tab, a tile's cells included, and
//      leaving clears it on all; the gauges of how near the server is to its
//      ends say what GET /capacity says.
//   B. sandboxes: a figure filters the listing (said, one click clears, in
//      the hash), the isolation figure, the order, the listing folded past
//      100 rows (routed: 150 rows) with a group opened by keyboard.
//   C. components: a row opens to uses / used by with the seeded targets
//      (apps/deployy uses apps/leads), a link goes to the row; every state
//      badge one measured width, a failed-and-retrying one (routed) says its
//      retry in its title and the open row; org filter + last change order
//      as the API's data says, through a reload of the hash.
//   D. resources: the two tabs switch and deep-link; the brokered table
//      sorts numerically (routed resources).
//   E. vault: the search narrows (seeded secrets) and clears (button, Esc).
//   F. no middle dot in any of those views; the scale check (3000 routed
//      components and sandboxes: first paint and a filter keystroke timed,
//      reported, not asserted).
//   G. the chart's ranges: 1 h by default where xbind keeps the day-long
//      series, 24 h and 3 min through the control and the hash (both tabs,
//      a reload); the real long series drawn since this xbind started, said
//      so; the peak figure equal to the drawn data's — and, over a routed
//      day with a known spike, equal to the spike.
//   Shots: every view in dark and light, at 1600 and 720 px wide
//   (out/admin-rt-<view>-<theme>-<width>.png); the chart at each range in
//   both themes over the routed day (out/admin-rt-chart-<range>-<theme>.png)
//   and over the real, younger history (…-real-…).
const { URL, login, closeCtx, settle, gotoTab, shot, shotEl, checker, sleep } = require('../lib');

const DOT = /·/;
// the classes as the console counts them (sbx-model.js classOf)
const classOf = (e) => (['apps', 'terminals', 'sub'].includes(e.class) ? e.class
  : e.kind === 'backend' ? 'apps' : e.kind === 'terminal' || e.kind === 'agent' ? 'terminals' : e.kind === 'tile' ? 'sub' : e.parent ? 'sub' : 'apps');

// the text of every node under the admin element, shadow roots included, and
// every title attribute there
const DEEP = `(() => {
  const out = [];
  const walk = (n) => { for (const c of n.childNodes) {
    if (c.nodeType === 3) out.push(c.textContent);
    else if (c.nodeType === 1) { if (c.title) out.push(c.title); if (c.getAttribute('aria-label')) out.push(c.getAttribute('aria-label')); if (c.shadowRoot) walk(c.shadowRoot); walk(c); }
  } };
  const a = document.querySelector('bx-admin');
  walk(a.renderRoot.querySelector('.body'));
  return out.join(' ');
})()`;

// the active sandboxes' chart is a <bx-chart> (D389): its three stacked
// series are three area paths in it, each drawn
const drawnAreas = (p) => p.locator('bx-admin-active [data-active-chart="series"] .s path.area')
  .evaluateAll((els) => els.filter((e) => (e.getAttribute('d') || '').length > 0).length);

async function until(fn, ms = 15000, step = 200) {
  for (const end = Date.now() + ms; Date.now() < end; await sleep(step)) {
    try { if (await fn()) return true; } catch { /* the page is between renders */ }
  }
  return false;
}

async function adminRuntime(browser) {
  const { check, done } = checker('admin-runtime');
  const A = await login(browser, 'admin', 'admin', { viewport: { width: 1600, height: 1000 } });
  const p = A.page;
  const api = async (path) => (await A.ctx.request.get(`${URL}/api/xbin${path}`)).json();
  const figs = (root = '') => p.locator(`${root} bx-admin-active`).first().evaluate((el) => el.testApi().cur);

  // ---- A: active sandboxes ----
  await A.ctx.request.get(`${URL}/api/apps/crawler/`); // spawns a node backend
  const sid = await openShell(p);
  check(!!sid, `a shell was opened on apps/crawler (${sid || 'none'})`);
  const registry = async () => {
    const d = await api('/sandboxes');
    const c = { apps: 0, terminals: 0, sub: 0 };
    for (const e of d.sandboxes || []) c[classOf(e)]++;
    return { c, rows: d.sandboxes || [], classes: (d.sandboxes || []).every((e) => ['apps', 'terminals', 'sub'].includes(e.class)) };
  };
  for (const [tab, wait, where] of [['resources', 'active sandboxes', 'resources'], ['sandboxes', 'active sandboxes', 'sandboxes']]) {
    await gotoTab(p, tab, wait);
    let last = {};
    const same = await until(async () => {
      const [r, f] = [await registry(), await figs()];
      last = { r: r.c, f };
      return r.c.apps >= 1 && r.c.terminals >= 1 && f.apps === r.c.apps && f.terminals === r.c.terminals && f.sub === r.c.sub;
    }, 20000);
    check(same, `${where}: the chart's figures are GET /sandboxes' rows counted by class (${JSON.stringify(last)})`);
    const words = await p.locator('bx-admin-active [data-active-fig]').evaluateAll((els) => els.map((e) => `${e.dataset.activeFig}:${e.querySelector('.w')?.textContent}:${e.querySelector('.key-sq')?.className || ''}`));
    check(JSON.stringify(words) === JSON.stringify(['apps:apps:key-sq k0', 'terminals:terminals:key-sq k1', 'sub:sub-sandboxes:key-sq k2', 'total:total:']),
      `${where}: three series named in words beside their marks, and the total (${words.join(' | ')})`);
    check(await until(async () => await drawnAreas(p) === 3, 10000),
      `${where}: the chart draws three stacked series from xbind's history`);
    const chart = p.locator('bx-admin-active [data-active-chart="series"]');
    await chart.focus();
    await p.keyboard.press('End');
    check(await until(async () => (await chart.evaluate((el) => el.cursor)) !== null, 5000), `${where}: End puts the chart's cursor on its latest bucket`);
    // the chart's heading is the readout (D389): the three numbers of the sample at the cursor, exactly — the
    // sample the element holds (testApi().points) nearest the middle of the bucket under the cursor
    const atCursor = await p.locator('bx-admin-active').first().evaluate((el) => {
      const ch = el.shadowRoot.querySelector('[data-active-chart="series"]');
      const mid = (ch.cursor + ch.step / 2) * 1000;
      const pt = el.testApi().points.reduce((b, q) => (!b || Math.abs(q.t - mid) < Math.abs(b.t - mid) ? q : b), null);
      const fig = (id) => Number(el.shadowRoot.querySelector(`[data-active-fig="${id}"] .n`).textContent);
      return {
        want: pt && [['apps', String(pt.apps)], ['terminals', String(pt.terminals)], ['sub-sandboxes', String(pt.sub)]],
        heads: [...ch.shadowRoot.querySelectorAll('.head .sv')].map((e) => [e.querySelector('.l')?.textContent, e.querySelector('.v').textContent]),
        tip: ch.shadowRoot.querySelector('.tip').hidden ? '' : ch.shadowRoot.querySelector('.tip .tt').textContent,
        lines: el.shadowRoot.querySelectorAll('[data-active-read]').length,
        figs: [fig('apps'), fig('terminals'), fig('sub'), fig('total')],
      };
    });
    check(!!atCursor.want && JSON.stringify(atCursor.heads) === JSON.stringify(atCursor.want),
      `${where}: focused, the chart's heading says the three numbers of the sample at the cursor (${JSON.stringify(atCursor.heads)}, the sample ${JSON.stringify(atCursor.want)})`);
    check(/^\d\d:\d\d/.test(atCursor.tip) && atCursor.lines === 0, `${where}: its tooltip says the time on the chart's clock (${atCursor.tip}); no readout line under it`);
    const [fa, ft, fs, fT] = atCursor.figs;
    check(fT === fa + ft + fs, `${where}: the total figure, now, is the three summed (${atCursor.figs.join(' ')})`);
    if ((await registry()).classes) check(true, `${where}: every row of GET /sandboxes names its class`);
    else check(false, `${where}: a row of GET /sandboxes names no class`);
  }
  // resources: one cursor for the tab's charts (D389) — the CPU total
  // hovered, every chart of the tab says that time: the memory total, a
  // tile's cells, the active sandboxes
  await gotoTab(p, 'resources', 'active sandboxes');
  const total = (m) => p.locator(`[data-st-chart="total ${m}"]`);
  const tabCharts = () => p.locator('bx-chart').evaluateAll((els) => els.map((e) => ({ id: e.dataset.stChart || e.dataset.activeChart, group: e.group, cursor: e.cursor, on: e.hasAttribute('data-cursor') })));
  check(await until(async () => await total('cpu').count() === 1 &&
    await total('cpu').evaluate((el) => el.series[0].values.filter((v) => v !== null).length >= 3), 20000),
  'resources: the CPU total is a <bx-chart> with the samples of the tiles running');
  const atRest = await tabCharts();
  check(atRest.length >= 1 + 4 + 4 && atRest.every((c) => c.group === 'admin-resources' && c.cursor === null),
    `resources: every chart of the tab is of its group, no cursor yet (${atRest.length} charts)`);
  const plot = await total('cpu').evaluate((el) => { const r = el.shadowRoot.querySelector('.plot').getBoundingClientRect(); return { x: r.left, y: r.top, w: r.width, h: r.height }; });
  await p.mouse.move(plot.x + plot.w - 4, plot.y + plot.h / 2); // the latest samples: every tile running has them
  check(await until(async () => await total('mem').evaluate((el) => el.hasAttribute('data-cursor')), 5000), 'resources: hovering the CPU total puts the cursor on the memory total');
  const moved = await tabCharts();
  const t = moved.find((c) => c.id === 'total cpu').cursor;
  check(t > 0 && moved.every((c) => c.cursor === t), `resources: one cursor time on every chart of the tab (${t}: ${[...new Set(moved.map((c) => c.cursor))].join(', ')})`);
  check(['total mem', 'total i/o r+w', 'total iops r+w', 'cpu', 'mem'].every((id) => moved.some((c) => c.id === id && c.on)),
    `resources: the totals and the tiles' cells draw it (${moved.filter((c) => c.on).map((c) => c.id).join(', ')})`);
  const tipShown = await total('cpu').evaluate((el) => !el.shadowRoot.querySelector('.tip').hidden);
  const tipsElsewhere = await total('mem').evaluate((el) => !el.shadowRoot.querySelector('.tip').hidden);
  check(tipShown && !tipsElsewhere, 'resources: the tooltip on the chart under the pointer only');
  await p.mouse.move(2, 2);
  check(await until(async () => (await tabCharts()).every((c) => c.cursor === null && !c.on), 5000), 'resources: leaving clears the cursor on every chart');
  // resources: how near the server is to its ends (GET /capacity) — a gauge a
  // figure, each saying the route's own number, its limit and its highs
  const num = (n) => n.toLocaleString('en-US');
  let gauges = [], cap = {};
  const told = await until(async () => {
    cap = await api('/capacity');
    gauges = await p.locator('[data-cap-block] [data-cap]').evaluateAll((els) => els.map((e) => ({ id: e.dataset.cap, now: e.querySelector('.v b').textContent, says: e.getAttribute('aria-valuetext') })));
    const g = Object.fromEntries(gauges.map((x) => [x.id, x]));
    return gauges.length === 5 && cap.backends.now >= 1 && g.backends.now === num(cap.backends.now) && g.people.says.startsWith(`${num(cap.people.now)} of ${num(cap.people.limit)}, `)
      && g.backends.says.includes(`${num(cap.backends.today.high)} today`) && (!cap.fuseMounts.limit || g.volumes.says.startsWith(`${num(cap.volumes.now)} of ${num(cap.fuseMounts.limit)}, `));
  }, 25000);
  check(told, `resources: the gauges say GET /capacity's numbers (${JSON.stringify(gauges)}; ${JSON.stringify(cap)})`);
  check(cap.backends?.today?.high >= cap.backends?.now && cap.memory?.limit > 0 && cap.memory?.inUse > 0, 'the highs are never below what is now; the server\'s memory is known');
  // resources: a figure opens the sandboxes tab filtered by its class
  await p.locator('bx-admin-active [data-active-fig="terminals"]').click();
  check(await until(async () => /^#sandboxes\/cls=terminals$/.test(await p.evaluate(() => location.hash))), 'resources: a class figure opens runtime → sandboxes filtered by it');

  // ---- B: sandboxes: figures filter the listing ----
  await gotoTab(p, 'sandboxes', 'active sandboxes');
  const kinds = async () => p.locator('table.sbx tr[data-sbx-kind]').evaluateAll((els) => [...new Set(els.map((e) => e.dataset.sbxKind))].sort().join(','));
  const before = await kinds();
  await p.locator('bx-admin-active [data-active-fig="terminals"]').click();
  await settle(p);
  const tk = await kinds();
  check(tk && tk.split(',').every((k) => k === 'terminal' || k === 'agent') && /backend/.test(before),
    `sandboxes: the terminals figure filters the listing to terminals and agent sessions (${before} → ${tk})`);
  check(await p.locator('[data-sbx-filtered] [data-sbx-filter="cls"]').count() === 1 && /cls=terminals/.test(await p.evaluate(() => location.hash)),
    'sandboxes: the listing says it is filtered, and the hash keeps it');
  await p.reload();
  await p.locator('[data-sbx-filtered]').waitFor({ timeout: 15000 }).catch(() => {});
  check(await kinds() === tk && await p.locator('bx-admin-active [data-active-fig="terminals"][aria-pressed="true"]').count() === 1,
    'sandboxes: the filter survives a reload of the hash');
  await shot(p, 'admin-rt-sandboxes-filtered');
  await p.locator('[data-sbx-clear]').click();
  await settle(p);
  check(await kinds() === before && await p.locator('[data-sbx-filtered]').count() === 0, 'sandboxes: one click clears it');
  await p.locator('[data-sbx-fig="mode:host"]').click();
  await settle(p);
  check(await p.locator('table.sbx tr[data-sbx-kind]').evaluateAll((els) => els.length > 0 && els.every((e) => e.dataset.sbxMode === 'host')),
    'sandboxes: the isolation figure filters by it');
  await p.locator('[data-sbx-clear]').click();
  await settle(p);

  // folded past 100 rows, by a routed listing of 150
  const many = [];
  for (let i = 0; i < 150; i++) {
    many.push({ id: `backend:t${i}:g1`, kind: i % 3 ? 'backend' : 'terminal', tile: `apps/many-${String(i % 30).padStart(2, '0')}`, mode: 'namespace', gen: 1,
      owner: `org:o${i % 4}`, started: new Date().toISOString(), uptimeSec: i * 10, stats: { cpu: i % 7, mem: (i + 1) << 20, pids: 2, scope: 'sandbox' } });
  }
  const live = await api('/sandboxes');
  const routeMany = (r) => r.fulfill({ json: { ...live, sandboxes: many, active: { ...live.active, cur: { t: Date.now(), apps: 100, terminals: 50, sub: 0 } } } });
  await p.route('**/api/xbin/sandboxes', routeMany);
  await gotoTab(p, 'sandboxes', 'folded by');
  const groups = p.locator('tr.sbx-group button.grp');
  check(await groups.count() === 30 && await p.locator('table.sbx tr[data-sbx-id]').count() === 0,
    `sandboxes: 150 rows open folded, one heading a tile with its counts (${await groups.count()} headings)`);
  await groups.first().focus();
  await p.keyboard.press('Enter');
  await settle(p);
  check(await groups.first().getAttribute('aria-expanded') === 'true' && await p.locator('table.sbx tr[data-sbx-id]').count() === 5,
    'sandboxes: a heading opens from the keyboard, to its rows');
  await p.locator('th[data-sbx-sort="mem"] button').click();
  await settle(p);
  const firstTile = await p.locator('tr.sbx-group').first().getAttribute('data-sbx-tile');
  const memOf = (t) => many.filter((e) => e.tile === t).reduce((n, e) => n + e.stats.mem, 0);
  const most = [...new Set(many.map((e) => e.tile))].sort((a, b) => memOf(b) - memOf(a))[0];
  check(firstTile === most, `sandboxes: ordered by memory, the tile that uses most first (${firstTile}, want ${most})`);
  await shot(p, 'admin-rt-sandboxes-folded');
  await p.selectOption('select[data-sbx-group]', 'org');
  await settle(p);
  check(await p.locator('tr.sbx-org').count() === 4, 'sandboxes: grouped by org instead');
  await p.unroute('**/api/xbin/sandboxes', routeMany);

  // ---- C: components ----
  await gotoTab(p, 'components', 'apps/leads');
  const row = (path) => p.locator(`tr.comp-row[data-comp="${path}"]`);
  check(await p.locator('table.comps th', { hasText: /^uses$/ }).count() === 0, 'components: no uses column');
  await row('apps/leads').locator('.caret').click();
  await settle(p);
  const usedBy = await p.locator('tr[data-comp-detail="apps/leads"] [data-comp-usedby] li[data-used-by]').evaluateAll((els) => els.map((e) => e.textContent.replace(/\s+/g, ' ').trim()));
  check(usedBy.some((t) => t === 'apps/deployy reader'), `components: apps/leads opens to used by apps/deployy (reader) (${usedBy.join(' | ')})`);
  await row('apps/deployy').locator('.caret').click();
  await settle(p);
  const uses = await p.locator('tr[data-comp-detail="apps/deployy"] [data-comp-uses] li').evaluateAll((els) => els.map((e) => e.textContent.replace(/\s+/g, ' ').trim()));
  check(uses.includes('apps/leads reader'), `components: apps/deployy opens to uses apps/leads (reader) (${uses.join(' | ')})`);
  check(/nothing/.test(await p.locator('tr[data-comp-detail="apps/deployy"] [data-comp-usedby]').textContent()), 'components: an empty list says nothing');
  await row('apps/leads').locator('.caret').click(); // fold it, then reach it by the link
  await p.locator('tr[data-comp-detail="apps/deployy"] [data-comp-go="apps/leads"]').click();
  check(await until(async () => await row('apps/leads').evaluate((r) => r.classList.contains('hit')) && await p.locator('tr[data-comp-detail="apps/leads"]').count() === 1, 5000),
    'components: the link goes to apps/leads, opened');
  // state badges: one width; a failed start retrying (routed)
  await p.route('**/api/xbin/runtime', async (route) => {
    const r = await route.fetch();
    const j = await r.json();
    const b = (j.backends || []).find((x) => x.path === 'apps/racks') || (j.backends || [])[0];
    if (b) { b.state = 'failed'; b.retry = { attempt: 3, of: 3, inSec: 6, at: new Date(Date.now() + 6000).toISOString() }; b.error = 'exit status 1'; }
    const c = (j.backends || []).find((x) => x !== b && x.path === 'apps/crawler');
    if (c) c.state = 'building';
    return route.fulfill({ response: r, json: j });
  });
  await gotoTab(p, 'components', 'apps/leads');
  const failedRow = p.locator('td[data-comp-state="failed"]').first();
  await failedRow.waitFor({ timeout: 10000 }).catch(() => {});
  const widths = await p.locator('td[data-comp-state] .state').evaluateAll((els) => [...new Set(els.map((e) => Math.round(e.getBoundingClientRect().width)))]);
  const states = await p.locator('td[data-comp-state]').evaluateAll((els) => [...new Set(els.map((e) => e.dataset.compState))]);
  check(widths.length === 1 && states.length >= 3, `components: every state badge in the column has one width (${widths.join(', ')} px over ${states.join(', ')})`);
  const badge = failedRow.locator('.state');
  const title = await badge.getAttribute('title');
  check(/^failed, retrying in 6 s, try 3 of 3$/.test(title || '') && (await badge.getAttribute('aria-label')) === title && (await badge.textContent()).trim() === 'failed',
    `components: the failed badge says "failed", its title the retry in words (${title})`);
  check(await badge.locator('[data-retry-glyph]').count() === 1, 'components: a quiet retry glyph inside the badge');
  const failedPath = await failedRow.locator('xpath=..').getAttribute('data-comp');
  await p.locator(`tr.comp-row[data-comp="${failedPath}"] .caret`).click();
  await settle(p);
  const facts = await p.locator(`tr[data-comp-detail="${failedPath}"] .facts`).textContent();
  check(/retrying in 6 s/.test(facts) && /try 3 of 3/.test(facts), `components: the open row says the retry (${facts.replace(/\s+/g, ' ').trim()})`);
  await shot(p, 'admin-rt-components-failed');
  await p.unroute('**/api/xbin/runtime');
  // org filter + last change: as the API says, through a reload
  const ov = await api('/auth-overview');
  const owned = new Map();
  for (const k of ov.components) owned.set(k.owner || 'workspace', (owned.get(k.owner || 'workspace') || 0) + 1);
  const org = [...owned].filter(([o]) => o !== 'workspace').sort((a, b) => b[1] - a[1])[0]?.[0];
  check(!!org && ov.components.some((k) => k.changedAt), `the overview sends owners and last changes (${org}, ${ov.components.filter((k) => k.changedAt).length} with changedAt)`);
  await gotoTab(p, 'components', 'apps/leads');
  await p.selectOption('select[data-comp-filter="org"]', org);
  await p.selectOption('select[data-comp-order]', '-changed');
  await settle(p);
  const want = ov.components.filter((k) => (k.owner || 'workspace') === org && k.state !== 'hidden' && !/^offloaded/.test(k.state || ''))
    .sort((a, b) => { const x = a.changedAt ? Date.parse(a.changedAt) : null, y = b.changedAt ? Date.parse(b.changedAt) : null;
      if (x === null || y === null) return x === y ? (a.path < b.path ? -1 : 1) : x === null ? 1 : -1;
      return y - x || (a.path < b.path ? -1 : 1); }).map((k) => k.path);
  const got = () => p.locator('tr.comp-row').evaluateAll((els) => els.map((e) => e.dataset.comp));
  const g1 = await got();
  check(JSON.stringify(g1) === JSON.stringify(want), `components: ${org}, newest change first, as the API's data orders them (${g1.join(' ')})`);
  const hash = await p.evaluate(() => location.hash);
  check(hash === `#components/org=${encodeURIComponent(org).replace(/%20/g, '+')}&sort=-changed`, `components: the hash keeps both (${hash})`);
  await p.reload();
  await p.locator('tr.comp-row').first().waitFor({ timeout: 15000 });
  await settle(p);
  check(JSON.stringify(await got()) === JSON.stringify(want) && await p.locator('select[data-comp-filter="org"]').inputValue() === org,
    'components: a reload of the hash keeps the filter and the order');
  await shot(p, 'admin-rt-components-org');
  await p.locator('[data-comp-clear]').click();
  await settle(p);

  // ---- D: resources: two tabs, the brokered table sorts numerically ----
  const fake = [{ id: 'apps/a/kv', type: 'kv', size: 900, detail: '12 keys' }, { id: 'apps/b/kv', type: 'kv', size: 10000, detail: '3 keys' },
    { id: 'apps/c/kv', type: 'kv', size: 0, detail: '120 keys' }, { id: 'apps/d/db', type: 'sqlite', size: 4096, detail: 'notes.db' }];
  await p.route('**/api/xbin/runtime', async (route) => {
    const r = await route.fetch();
    const j = await r.json();
    j.resources = fake;
    return route.fulfill({ response: r, json: j });
  });
  await gotoTab(p, 'resources', 'active sandboxes');
  await p.locator('[data-res-tab="brokered"]').click();
  await settle(p);
  check(await p.evaluate(() => location.hash) === '#resources/tab=brokered' && await p.locator('[data-res-table]').count() === 1 &&
    await p.locator('bx-admin-active').count() === 0, 'resources: the brokered tab switches, in the hash');
  await p.reload();
  await p.locator('[data-res-table]').waitFor({ timeout: 15000 }).catch(() => {});
  check(await p.locator('[data-res-tab="brokered"][aria-selected="true"]').count() === 1, 'resources: the deep link opens the brokered tab');
  await p.locator('[data-res-type="kv"]').click();
  const order = () => p.locator('[data-res-table] tr[data-res-row]').evaluateAll((els) => els.map((e) => e.dataset.resRow).join(' '));
  check(await order() === 'apps/a/kv apps/b/kv apps/c/kv', "resources: the API's order by default");
  await p.locator('th[data-res-sort="size"] button').click();
  await settle(p);
  check(await order() === 'apps/b/kv apps/a/kv apps/c/kv', `resources: by size, most first (${await order()})`);
  await p.locator('th[data-res-sort="keys"] button').click();
  await settle(p);
  check(await order() === 'apps/c/kv apps/a/kv apps/b/kv', `resources: by keys as numbers, 120 before 12 before 3 (${await order()})`);
  await shot(p, 'admin-rt-resources-brokered');
  await p.locator('[data-res-tab="usage"]').click();
  await settle(p);
  // a link to a drill-in on the same document (a hash change, no reload) opens it
  await p.evaluate(() => { location.hash = '#resources/tab=brokered'; });
  check(await until(async () => await p.locator('[data-res-tab="brokered"][aria-selected="true"]').count() === 1, 5000) &&
    await p.evaluate(() => location.hash) === '#resources/tab=brokered', 'resources: a hash change to the brokered tab opens it, and the hash stays');
  await p.evaluate(() => { location.hash = '#sandboxes/cls=terminals'; });
  check(await until(async () => await p.locator('bx-admin-active [data-active-fig="terminals"][aria-pressed="true"]').count() === 1, 5000) &&
    await p.evaluate(() => location.hash) === '#sandboxes/cls=terminals', 'sandboxes: a hash change to a filter applies it');
  await p.evaluate(() => { location.hash = '#resources'; });
  await p.locator('[data-res-tab="usage"]').waitFor({ timeout: 5000 }).catch(() => {});
  await p.locator('[data-res-tab="usage"]').click();
  await settle(p);
  const back = await p.evaluate(() => location.hash);
  check(/^#resources(\/|$)/.test(back) && !/tab=/.test(back) && await p.locator('bx-admin-active').count() === 1,
    `resources: back to live usage, the brokered table's order kept (${back})`);
  await p.unroute('**/api/xbin/runtime');

  // ---- E: vault search ----
  const secrets = [['apps/leads', 'CRM_TOKEN'], ['apps/leads', 'SMTP_PASSWORD'], ['apps/crawler', 'CRAWL_KEY']];
  for (const [c, k] of secrets) await A.ctx.request.put(`${URL}/api/xbin/vault/${c}/${k}`, { data: { value: 'x' } });
  await gotoTab(p, 'vault', 'encryption barrier');
  const keysShown = () => p.locator('tr[data-vault-key]').count();
  const all = await keysShown();
  await p.locator('[data-vault-search] input').fill('smtp');
  await settle(p);
  check(await keysShown() === 1 && /1 of \d+ keys/.test(await p.locator('[data-vault-count]').textContent()), `vault: "smtp" narrows to one key, counted (${await p.locator('[data-vault-count]').textContent()})`);
  await p.locator('[data-vault-search] input').fill('apps/leads');
  await settle(p);
  check(await p.locator('h4[data-vault]').evaluateAll((els) => els.map((e) => e.dataset.vault).join(' ')) === 'apps/leads' && await keysShown() === 2, 'vault: a tile path keeps its vault, every key');
  await shot(p, 'admin-rt-vault-search');
  await p.locator('[data-vault-clear]').click();
  await settle(p);
  check(await keysShown() === all, 'vault: clear shows everything');
  await p.locator('[data-vault-search] input').fill('crawl');
  await p.locator('[data-vault-search] input').press('Escape');
  await settle(p);
  check(await keysShown() === all && await p.locator('[data-vault-search] input').inputValue() === '', 'vault: Escape clears the search');
  check(!/"x"|\bvalue":/.test(await p.evaluate(DEEP)), 'vault: no secret value on the page');

  // ---- F: no middle dot in the views; the screenshots ----
  for (const [tab, wait] of [['components', 'apps/leads'], ['resources', 'active sandboxes'], ['resources/tab=brokered', 'brokered'], ['sandboxes', 'active sandboxes'], ['vault', 'encryption barrier']]) {
    await gotoTab(p, tab, wait);
    if (tab === 'components') {
      for (const path of ['apps/crawler', 'apps/deployy']) await row(path).locator('.caret').click();
      await sleep(600);
    }
    const text = await p.evaluate(DEEP);
    const at = text.search(DOT);
    check(at < 0, `${tab}: no middle dot in the view${at >= 0 ? ` (…${text.slice(Math.max(0, at - 60), at + 20)}…)` : ''}`);
  }
  for (const k of secrets) await A.ctx.request.delete(`${URL}/api/xbin/vault/${k[0]}/${k[1]}`);
  if (sid) await A.ctx.request.delete(`${URL}/ws/term?session=${encodeURIComponent(sid)}`);
  await closeCtx(A.ctx, A.page);

  await ranges(browser, check);
  await shots(browser, check);
  await scale(browser, check);
  done();
}

// G: the chart's ranges, the day-long series, the peak
async function ranges(browser, check) {
  const R = await login(browser, 'admin', 'admin', { viewport: { width: 1600, height: 1000 } });
  const p = R.page;
  const chart = 'bx-admin-active';
  const api = () => p.locator(chart).first().evaluate((el) => { const t = el.testApi(); return { range: t.range, points: t.points, peak: t.peak }; });
  const shown = () => p.locator(`${chart} [data-active-chart]`).first().getAttribute('data-active-range-shown');
  const pick = async (id) => { await p.locator(`${chart} [data-active-range="${id}"]`).click(); await settle(p); };
  const rt = await (await R.ctx.request.get(`${URL}/api/xbin/runtime?long=1`)).json();
  const long = rt.stats?.active?.long;
  check(!!long && long.intervalSec === 60 && long.points >= 1 && long.series?.length === long.points && long.since > 0,
    `GET /runtime?long=1 carries the day-long series from this xbind's start (${long && `${long.points} points since ${new Date(long.since).toISOString()}`})`);
  for (const [tab, wait] of [['resources', 'active sandboxes'], ['sandboxes', 'active sandboxes']]) {
    await gotoTab(p, tab, wait);
    await p.locator(`${chart} [data-active-ranges]`).waitFor({ timeout: 10000 }).catch(() => {});
    check(await p.locator(`${chart} [data-active-range]`).evaluateAll((els) => els.map((e) => e.textContent.trim()).join('|')) === '3 min|1 h|24 h' &&
      (await api()).range === '1h' && await p.locator(`${chart} [data-active-range="1h"][aria-pressed="true"]`).count() === 1,
    `${tab}: the range control, 1 h by default where xbind keeps the long series`);
    // the real long series: drawn once it holds two points (a minute after xbind started)
    const drawn = await until(async () => (await api()).points.length >= 2 && await shown() === '1h' &&
      await drawnAreas(p) === 3, 90000, 1000);
    const a = await api();
    check(drawn, `${tab}: the hour drawn from xbind's minute series (${a.points.length} points)`);
    const cap = (await p.locator(`${chart} [data-active-caption]`).textContent().catch(() => '')).trim();
    const young = Date.now() - long.since < 3600e3;
    check(young ? /^since \d{1,2}:\d{2}.*, when this xbind started, a point a minute$/.test(cap) : cap === 'last hour, a point a minute',
      `${tab}: the x-axis says the range in words (${cap})`);
    const tot = (q) => q.apps + q.terminals + q.sub;
    const want = a.points.reduce((b, q) => (!b || tot(q) >= b.n ? { n: tot(q), t: q.t } : b), null);
    const fig = { n: +(await p.locator(`${chart} [data-active-peak]`).getAttribute('data-active-peak')), t: +(await p.locator(`${chart} [data-active-peak]`).getAttribute('data-active-peak-t')) };
    check(want && fig.n === want.n && fig.t === want.t, `${tab}: the peak figure is the drawn data's (${JSON.stringify(fig)} = ${JSON.stringify(want)})`);
    await pick('24h');
    const h = await p.evaluate(() => location.hash);
    check(await shown() === '24h' && /(^|[/&])range=24h(&|$)/.test(h), `${tab}: 24 h picked, in the hash (${h})`);
    await p.reload();
    await p.locator(`${chart} [data-active-chart]`).waitFor({ timeout: 15000 }).catch(() => {});
    check(await until(async () => await shown() === '24h', 10000) && await p.locator(`${chart} [data-active-range="24h"][aria-pressed="true"]`).count() === 1,
      `${tab}: the range survives a reload of the hash`);
    await pick('3m');
    check(await shown() === '3m' && /range=3m/.test(await p.evaluate(() => location.hash)) && // (the caption: the clock may say "10:41:22 PM")
      /^(last 3 minutes|since [^,]+), a point every 2 s$/.test((await p.locator(`${chart} [data-active-caption]`).textContent().catch(() => '')) || ''),
    `${tab}: 3 min, the 2-second series`);
    check(!/\u00b7/.test(await p.locator(chart).first().evaluate((el) => el.shadowRoot.textContent)), `${tab}: no middle dot in the chart`);
  }
  // a routed day with a known spike: the peak says it
  const now = Date.now(), MIN = 60e3, since = now - 1440 * MIN;
  const day = [];
  for (let i = 1439; i >= 0; i--) {
    const t = now - (i + 1) * MIN, hour = new Date(t).getHours();
    const busy = hour >= 9 && hour < 19;
    day.push({ t, apps: 8 + (busy ? 3 : 0) + (i % 3 === 0 ? 1 : 0), terminals: busy ? 2 + (i % 4) : i % 7 === 0 ? 1 : 0, sub: busy && i % 5 === 0 ? 2 : 0 });
  }
  const spike = day[1440 - 300]; // five hours ago
  spike.apps = 12; spike.terminals = 9; spike.sub = 3; // 24: more than any other minute
  const routeDay = async (route) => {
    const r = await route.fetch();
    const j = await r.json();
    const asked = /[?&]long=1/.test(route.request().url());
    const a = j.stats?.active || j.active;
    if (a) a.long = { intervalSec: 60, since, points: day.length, ...(asked ? { series: day } : {}) };
    return route.fulfill({ response: r, json: j });
  };
  for (const scheme of ['dark', 'light']) {
    const C = await login(browser, 'admin', 'admin', { viewport: { width: 1600, height: 1000 }, colorScheme: scheme });
    // the real history first: an xbind minutes old, said so
    await gotoTab(C.page, 'resources/range=1h', 'active sandboxes');
    await C.page.locator(`${chart} [data-active-chart="series"]`).waitFor({ timeout: 15000 }).catch(() => {});
    await shotEl(C.page, chart, `admin-rt-chart-real-1h-${scheme}`);
    await C.page.route('**/api/xbin/runtime*', routeDay);
    await gotoTab(C.page, 'resources/range=24h', 'active sandboxes');
    await C.page.locator(`${chart} [data-active-chart="series"]`).waitFor({ timeout: 15000 }).catch(() => {});
    const q = C.page.locator(chart).first();
    if (scheme === 'dark') {
      await until(async () => (await q.evaluate((el) => el.testApi().points.length)) >= 1440, 10000);
      const pk = { n: +(await q.locator('[data-active-peak]').getAttribute('data-active-peak')), t: +(await q.locator('[data-active-peak]').getAttribute('data-active-peak-t')) };
      check(pk.n === 24 && pk.t === spike.t, `24 h over a routed day: the peak is its spike, 24 five hours ago (${JSON.stringify(pk)})`);
      check(/^last 24 hours, a point a minute$/.test((await q.locator('[data-active-caption]').textContent()).trim()), 'a full day: "last 24 hours, a point a minute"');
      await q.locator('[data-active-range="1h"]').click();
      await settle(C.page);
      const hp = +(await q.locator('[data-active-peak]').getAttribute('data-active-peak'));
      check(hp < 24, `the hour's peak leaves the spike out (${hp})`);
    }
    for (const id of ['24h', '1h', '3m']) {
      await q.locator(`[data-active-range="${id}"]`).click();
      await settle(C.page);
      await q.locator('[data-active-chart="series"]').focus();
      await C.page.keyboard.press(id === '3m' ? 'End' : 'Home');
      await settle(C.page);
      await shotEl(C.page, chart, `admin-rt-chart-${id}-${scheme}`);
    }
    await closeCtx(C.ctx, C.page);
  }
  await closeCtx(R.ctx, R.page);
}

// every view, dark and light, wide and narrow — with a shell open, so the
// terminals have one
async function shots(browser, check) {
  const T = await login(browser, 'admin', 'admin');
  const sid = await openShell(T.page);
  for (const scheme of ['dark', 'light']) {
    for (const width of [1600, 720]) {
      const S = await login(browser, 'admin', 'admin', { viewport: { width, height: 1000 }, colorScheme: scheme });
      const p = S.page, tag = `${scheme}-${width}`;
      // a narrow tile reflows, never scrolls sideways (docs/design.md rule 6)
      const snap = async (page, name) => {
        if (width === 720 && scheme === 'dark') {
          const w = await page.evaluate(() => [document.documentElement.scrollWidth, innerWidth]);
          check(w[0] <= w[1], `${name}: no sideways scroll at ${width} px (${w[0]} of ${w[1]})`);
        }
        return shot(page, name);
      };
      await gotoTab(p, 'components', 'apps/leads');
      await p.locator('tr.comp-row[data-comp="apps/deployy"] .caret').click();
      await sleep(400);
      await snap(p, `admin-rt-components-${tag}`);
      await gotoTab(p, 'resources', 'active sandboxes');
      await sleep(2500);
      await p.locator('bx-admin-active [data-active-chart="series"]').focus().catch(() => {});
      await settle(p);
      await snap(p, `admin-rt-resources-${tag}`);
      await gotoTab(p, 'resources/tab=brokered', 'brokered');
      await snap(p, `admin-rt-resources-brokered-${tag}`);
      await gotoTab(p, 'sandboxes', 'active sandboxes');
      await sleep(400);
      await snap(p, `admin-rt-sandboxes-${tag}`);
      await gotoTab(p, 'sandboxes/cls=terminals', 'filtered by');
      await snap(p, `admin-rt-sandboxes-filtered-${tag}`);
      await gotoTab(p, 'vault', 'encryption barrier');
      await p.locator('[data-vault-search] input').fill('api').catch(() => {});
      await settle(p);
      await snap(p, `admin-rt-vault-${tag}`);
      await closeCtx(S.ctx, S.page);
    }
  }
  if (sid) await T.ctx.request.delete(`${URL}/ws/term?session=${encodeURIComponent(sid)}`);
  await closeCtx(T.ctx, T.page);
}

// a shell on apps/crawler, opened over the terminal socket from a signed-in
// page of xbind's own (the session cookie; a tile document has none) and
// left running; its session id
async function openShell(page) {
  await page.goto(`${URL}/docs/`);
  return page.evaluate(async () => {
    const ws = new WebSocket(`${location.origin.replace(/^http/, 'ws')}/ws/term?cwd=apps%2Fcrawler&net=none`);
    await new Promise((res) => { ws.onmessage = res; ws.onerror = res; ws.onclose = res; setTimeout(res, 5000); });
    ws.close();
    const list = await (await fetch('/api/xbin/term/sessions?cwd=apps%2Fcrawler')).json();
    return list.map((s) => s.id).pop() || '';
  });
}

// a few thousand routed rows: the first paint and a filter keystroke, timed
async function scale(browser, check) {
  const S = await login(browser, 'admin', 'admin', { viewport: { width: 1600, height: 1000 } });
  const p = S.page;
  const N = 3000;
  const ov = await (await S.ctx.request.get(`${URL}/api/xbin/auth-overview`)).json();
  const comps = Array.from({ length: N }, (_, i) => ({ path: `apps/scale/t${String(i).padStart(4, '0')}`, runtime: ['go', 'node', 'static'][i % 3],
    owner: `org:o${i % 25}`, hasVault: false, createdAt: new Date(Date.now() - i * 3600e3).toISOString(), changedAt: new Date(Date.now() - (i % 97) * 60e3).toISOString(),
    uses: [{ target: `apps/scale/t${String((i + 1) % N).padStart(4, '0')}`, role: 'reader' }] }));
  await p.route('**/api/xbin/auth-overview', (r) => r.fulfill({ json: { ...ov, components: comps, counts: { ...ov.counts, components: N } } }));
  await p.goto('about:blank'); // a whole load, never a hash change on the same document
  const t0 = Date.now();
  await p.goto(`${URL}/c/tiles/admin/#components`);
  await p.locator('tr.comp-row').nth(399).waitFor({ timeout: 30000 });
  const paint = Date.now() - t0;
  const filterMs = await p.evaluate(async () => {
    const el = document.querySelector('bx-admin').renderRoot.querySelector('bx-admin-runtime');
    const input = el.renderRoot.querySelector('[data-comp-ctl] input.q');
    const t = performance.now();
    input.value = 't12';
    input.dispatchEvent(new Event('input', { bubbles: true, composed: true }));
    await el.updateComplete;
    await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
    return performance.now() - t;
  });
  const shown = await p.locator('tr.comp-row').count();
  check(shown === comps.filter((k) => k.path.includes('t12')).length, `scale: ${N} components, the first 400 rows painted ${paint} ms after a whole load began; a filter keystroke ${filterMs.toFixed(0)} ms to paint ${shown} rows`);
  const rows = Array.from({ length: N }, (_, i) => ({ id: `s${i}`, kind: ['backend', 'terminal', 'agent', 'tile'][i % 4], class: ['apps', 'terminals', 'terminals', 'sub'][i % 4],
    tile: `apps/scale/t${String(i % 1200).padStart(4, '0')}`, mode: 'namespace', gen: 1, owner: `org:o${i % 25}`, started: new Date().toISOString(), uptimeSec: i,
    stats: { cpu: 1, mem: 1 << 20, pids: 1, scope: 'sandbox' } }));
  const live = await (await S.ctx.request.get(`${URL}/api/xbin/sandboxes`)).json();
  await p.route('**/api/xbin/sandboxes', (r) => r.fulfill({ json: { ...live, sandboxes: rows } }));
  await p.goto('about:blank');
  const t1 = Date.now();
  await p.goto(`${URL}/c/tiles/admin/#sandboxes`);
  await p.locator('tr.sbx-org').first().waitFor({ timeout: 30000 });
  const paint2 = Date.now() - t1;
  const figMs = await p.evaluate(async () => {
    const el = document.querySelector('bx-admin').renderRoot.querySelector('bx-admin-sandboxes');
    const t = performance.now();
    el.renderRoot.querySelector('[data-sbx-fig^="org:"]').click();
    await el.updateComplete;
    await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
    return performance.now() - t;
  });
  const groups = await p.locator('tr.sbx-group').count();
  check(groups > 0, `scale: ${N} sandboxes, folded by org, painted ${paint2} ms after a whole load began; a figure's filter ${figMs.toFixed(0)} ms to paint (${groups} headings)`);
  await shot(p, 'admin-rt-sandboxes-scale');
  await closeCtx(S.ctx, S.page);
}

module.exports = { adminRuntime };
