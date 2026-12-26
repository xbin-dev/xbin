// The admin console's live-usage charts in a browser (D389): the
// resources view (runtime-resources.js: the active sandboxes, the totals,
// every tile's cells and its opened row) drawn from a routed /runtime
// snapshot — as <bx-chart>s of one group where xbind serves
// /vendor/bx-chart.js (hovering one moves the cursor on every other chart
// of the tab, each saying its value), and as before where it answers 404
// (the FALLBACK drawing, no <bx-chart> at all).
//
//   node --test hack/admin-charts-page.test.mjs
//   ADMIN_CHARTS_SHOTS=<dir> node --test hack/admin-charts-page.test.mjs   also keep screenshots
//
// Needs Playwright with Chromium (PLAYWRIGHT_DIR, default ~/lcad-wasm);
// without it the tests skip. ADMIN_CHARTS_PORT (else PORT) picks the port it serves on
// (default: any); its own name lets two such files run at once in `make js-test`.
process.env.TZ = 'UTC'; // the page's clock (its context's timezoneId) and this one agree

import { test, before, after } from 'node:test';
import assert from 'node:assert/strict';
import { createServer } from 'node:http';
import { readFileSync, existsSync, statSync, mkdirSync } from 'node:fs';
import { join, extname } from 'node:path';
import { playwright } from '../native/tools/shots.mjs';
import { formatTime } from '../web/bx-chart-model.js';
import { pointAt } from '../workspace-template/tiles/admin/tabs/chart-model.js';

const ROOT = new URL('..', import.meta.url).pathname;
const WEB = join(ROOT, 'web');
const ADMIN = join(ROOT, 'workspace-template/tiles/admin');
const SHOTS = process.env.ADMIN_CHARTS_SHOTS || '';
const TYPES = { '.js': 'text/javascript', '.css': 'text/css', '.html': 'text/html', '.woff2': 'font/woff2', '.svg': 'image/svg+xml' };

let pw = null;
try { pw = playwright(); } catch { /* skipped below */ }
const skip = pw ? false : 'Playwright not found (set PLAYWRIGHT_DIR)';

// three tiles sampled every 2 s for 3 minutes (one started a minute late),
// the active sandboxes on the same clock
const NOW = 1766253600000, N = 90;
const at = (i) => NOW - (N - 1 - i) * 2000 + (i % 3) * 7; // a sampler's jitter
const tile = (path, owner, from, k) => {
  const series = [];
  for (let i = from; i < N; i++) {
    series.push({ t: at(i), cpu: 5 * k + 4 * Math.sin(i / (5 + k)), mem: (60 + 20 * k + 8 * Math.sin(i / 9)) * 2 ** 20,
      rbps: 4096 * (1 + Math.sin(i / 4)), wbps: 2048 * k, riops: 3 + (i % 5), wiops: k, pids: 4 + k });
  }
  return { path, owner, cur: series.at(-1), series };
};
const TILES = [tile('apps/crawler', 'org:sales', 0, 1), tile('apps/leads', 'org:sales', 0, 2), tile('apps/late', 'org:ops', 30, 3)];
const ACTIVE = { intervalSec: 2, cur: { t: at(N - 1), apps: 3, terminals: 1, sub: 0 },
  series: Array.from({ length: N }, (_, i) => ({ t: at(i), apps: i < 30 ? 2 : 3, terminals: i % 20 < 10 ? 1 : 0, sub: i % 45 === 0 ? 1 : 0 })) };
const RT = { host: { version: 'test', kernel: '6.1', pid: 1, uid: 1000, numCPU: 8, goroutines: 40, heapMB: 12, uptimeSec: 3600 },
  stats: { cgroup: true, tiles: TILES, active: ACTIVE }, resources: [] };

const PAGE = `<!doctype html>
<html lang="en" data-bx-theme="auto">
<head><meta charset="utf-8"><link rel="stylesheet" href="/vendor/theme.css">
<script type="importmap">{"imports": {"lit": "/vendor/lit-all.min.js"}}</script>
<style>body { margin: 0; padding: 16px; }</style>
</head>
<body class="bx">
<x-resources></x-resources>
<script type="module">
import { LitElement, html } from 'lit';
import { base, runtimeCss, activeCss } from '/admin/admin-css.js';
import { ResourcesView } from '/admin/tabs/runtime-resources.js';
import { chartReady } from '/admin/tabs/charts.js';
const RT = ${JSON.stringify(RT)};
// the view on its own: the state runtime.js keeps for it
class X extends ResourcesView(LitElement) {
  static properties = { _rt: { state: true }, _stSort: { state: true }, _stTotOrg: { state: true }, _stFilter: { state: true }, _stGroup: { state: true }, _stOpen: { state: true } };
  static styles = [base, runtimeCss, activeCss];
  constructor() { super(); this._rt = RT; this._rs = { tab: 'usage', type: '', sort: '', range: '3m' }; this._stSort = { col: 'cpu', dir: -1 };
    this._stFilter = ''; this._stGroup = false; this._stOpen = 'apps/leads'; this._stTotOrg = false; }
  _emit() {} _writeHash() {} load() {}
  render() { return this._usageView(this._rt); }
}
customElements.define('x-resources', X);
window.chartLoaded = await chartReady;
window.ready = true;
</script>
</body></html>`;

let srv, base, browser;
before(async () => {
  if (skip) return;
  srv = createServer((req, res) => {
    const path = decodeURIComponent(new URL(req.url, 'http://x').pathname);
    if (path === '/page.html') { res.writeHead(200, { 'Content-Type': 'text/html' }); res.end(PAGE); return; }
    const from = path.startsWith('/vendor/') ? [join(WEB, path.slice(8)), join(WEB, 'vendor', path.slice(8))]
      : path.startsWith('/admin/') ? [join(ADMIN, path.slice(7))] : [];
    for (const f of from) {
      if (!f.includes('..') && existsSync(f) && statSync(f).isFile()) {
        res.writeHead(200, { 'Content-Type': TYPES[extname(f)] || 'application/octet-stream' });
        res.end(readFileSync(f));
        return;
      }
    }
    res.writeHead(404); res.end('not found');
  });
  await new Promise((ok, no) => { srv.once('error', no); srv.listen(Number(process.env.ADMIN_CHARTS_PORT || process.env.PORT) || 0, '127.0.0.1', ok); }); // (a port that is taken fails here)
  base = `http://127.0.0.1:${srv.address().port}`;
  browser = await pw.chromium.launch();
  if (SHOTS) mkdirSync(SHOTS, { recursive: true });
});
after(async () => { await browser?.close(); srv?.close(); });

async function open({ module, width = 1440, scheme = 'dark' }) {
  const ctx = await browser.newContext({ viewport: { width, height: 1100 }, colorScheme: scheme, timezoneId: 'UTC', locale: 'en-US', reducedMotion: 'reduce' });
  const page = await ctx.newPage();
  const problems = [];
  page.on('pageerror', (e) => problems.push(`page error: ${e.message}`));
  page.on('console', (m) => { if (m.type() === 'error' && !/404/.test(m.text())) problems.push(`console: ${m.text()}`); });
  // an xbind from before the chart component: the module is a 404
  if (!module) await page.route('**/vendor/bx-chart.js', (r) => r.fulfill({ status: 404, body: 'not found' }));
  await page.goto(`${base}/page.html`);
  await page.waitForFunction(() => window.ready);
  await page.evaluate(() => document.fonts.ready);
  return { ctx, page, problems };
}

// every chart of the view: its name, cursor, and whether it draws one
const charts = (page) => page.evaluate(() => {
  const out = [];
  const walk = (root) => {
    for (const el of root.querySelectorAll('*')) {
      if (el.localName === 'bx-chart') out.push({ id: el.dataset.stChart || el.dataset.activeChart, cursor: el.cursor, on: el.hasAttribute('data-cursor'), group: el.group,
        values: [...el.shadowRoot.querySelectorAll('.head .v')].map((e) => e.textContent) });
      if (el.shadowRoot) walk(el.shadowRoot);
    }
  };
  walk(document);
  return out;
});

test('with /vendor/bx-chart.js: every chart of the tab is a <bx-chart> of one group, and one cursor runs through them', { skip }, async () => {
  const { ctx, page, problems } = await open({ module: true });
  assert.equal(await page.evaluate(() => window.chartLoaded), true);
  await page.waitForFunction(() => document.querySelector('x-resources').shadowRoot.querySelectorAll('bx-chart').length > 0);
  const all = await charts(page);
  // the active sandboxes, 4 totals, 4 cells a tile, the opened row's 4
  assert.equal(all.length, 1 + 4 + 4 * TILES.length + 4, JSON.stringify(all.map((c) => c.id)));
  assert.deepEqual([...new Set(all.map((c) => c.group))], ['admin-resources'], 'one group: the tab');
  assert.equal(await page.locator('x-resources svg.spark').count(), 0, 'no old sparkline');
  assert.equal(await page.locator('bx-admin-active [data-active-chart="series"] .s path.area').evaluateAll((els) => els.filter((e) => e.getAttribute('d')).length), 3,
    'the active sandboxes: three stacked series');
  // at rest each cell says the tile's latest sample
  const cell = all.find((c) => c.id === 'mem' && c.values.length);
  assert.ok(cell && cell.values[0] !== '—', JSON.stringify(cell));
  if (SHOTS) await page.screenshot({ path: join(SHOTS, 'admin-charts-module-rest.png'), fullPage: true });
  // hover the cpu total in its middle: every chart of the tab moves there
  const tot = page.locator('[data-st-chart="total cpu"]');
  const box = await tot.evaluate((el) => { const r = el.shadowRoot.querySelector('.plot').getBoundingClientRect(); return { x: r.left, y: r.top, w: r.width, h: r.height }; });
  await page.mouse.move(box.x + box.w * 0.75, box.y + box.h / 2);
  await page.waitForFunction(() => document.querySelector('x-resources').shadowRoot.querySelector('[data-st-chart="total mem"]').hasAttribute('data-cursor'));
  const moved = await charts(page);
  const t = moved.find((c) => c.id === 'total cpu').cursor;
  assert.ok(t > 0);
  for (const c of moved) assert.equal(c.cursor, t, `${c.id}: the same cursor`);
  // the cells of a tile sampled then draw the line there; the late tile's
  // too (three quarters in is after it started)
  const lit = moved.filter((c) => c.on).map((c) => c.id);
  for (const id of ['total cpu', 'total mem', 'total i/o r+w', 'total iops r+w', 'apps/leads cpu', 'apps/leads mem', 'series']) assert.ok(lit.includes(id), `${id} draws the cursor (${lit})`);
  assert.equal(lit.filter((id) => id === 'cpu').length, TILES.length, 'every tile\'s cpu cell');
  // each says its own value at that time: a mem cell differs from the total
  const memCells = moved.filter((c) => c.id === 'mem').map((c) => c.values[0]);
  assert.equal(new Set(memCells).size, TILES.length, `each tile its own value (${memCells})`);
  // the active sandboxes' heading is the readout: the three numbers of the
  // sample at that time, exactly; no readout line under it
  const act = await page.locator('bx-admin-active [data-active-chart="series"]').evaluate((el) => ({ t0: el.t0, step: el.step,
    series: el.series.map((x) => ({ label: x.label, values: x.values })),
    heads: [...el.shadowRoot.querySelectorAll('.head .sv')].map((e) => [e.querySelector('.l')?.textContent, e.querySelector('.v').textContent]) }));
  const i = Math.floor((t + 1 - act.t0) / act.step); // the bucket holding the middle of the CPU total's (2 s)
  const sample = ACTIVE.series[pointAt(ACTIVE.series, t, 2)];
  assert.ok(sample, 'a sample at the cursor');
  assert.deepEqual(act.series.map((x) => x.values[i]), [sample.apps, sample.terminals, sample.sub], 'the bucket under the cursor holds that sample');
  assert.deepEqual(act.heads, [['apps', String(sample.apps)], ['terminals', String(sample.terminals)], ['sub-sandboxes', String(sample.sub)]]);
  assert.equal(await page.locator('bx-admin-active [data-active-read]').count(), 0, 'no readout line: the heading is it');
  // one clock: the peak's time is the chart's (its axis and tooltip)
  const peakT = Number(await page.locator('bx-admin-active [data-active-peak]').getAttribute('data-active-peak-t'));
  assert.equal((await page.locator('bx-admin-active [data-active-peak] .w').last().textContent()).trim(), `at ${formatTime(peakT / 1000, 2)}`);
  assert.match(formatTime(peakT / 1000, 2), /^\d\d:\d\d:\d\d$/);
  if (SHOTS) await page.screenshot({ path: join(SHOTS, 'admin-charts-module-cursor.png'), fullPage: true });
  // leaving clears it on every chart
  await page.mouse.move(2, 1090);
  await page.waitForFunction(() => !document.querySelector('x-resources').shadowRoot.querySelector('[data-st-chart="total mem"]').hasAttribute('data-cursor'));
  assert.deepEqual((await charts(page)).filter((c) => c.on || c.cursor !== null).map((c) => c.id), []);
  assert.match(await page.locator('bx-admin-active [data-active-caption]').textContent(), /^last 3 minutes, a point every 2 s$/);
  assert.deepEqual(problems, []);
  await ctx.close();
});

test('without it (an older xbind): the charts are drawn as before', { skip }, async () => {
  const { ctx, page, problems } = await open({ module: false });
  assert.equal(await page.evaluate(() => window.chartLoaded), false);
  await page.waitForFunction(() => document.querySelector('x-resources').shadowRoot.querySelectorAll('svg.spark').length > 0);
  assert.deepEqual(await charts(page), [], 'no <bx-chart>');
  // the old drawing: 4 totals, 4 cells a tile, the opened row's 4; the active chart's three polygons
  assert.equal(await page.locator('x-resources svg.spark').count(), 4 + 4 * TILES.length + 4);
  assert.equal(await page.locator('bx-admin-active [data-active-chart="series"] svg polygon').count(), 3);
  assert.equal(await page.locator('x-resources .stcell .stval').count(), 4 * TILES.length, 'each cell its value over its sparkline');
  // its own cursor, by the keyboard, as it always had
  await page.locator('bx-admin-active [data-active-chart="series"]').focus();
  await page.keyboard.press('End');
  const read = (await page.locator('bx-admin-active [data-active-read]').textContent()).replace(/\s+/g, ' ');
  for (const re of [/apps 3/, /terminals 1/, /sub-sandboxes 0/, /total 4/]) assert.match(read, re);
  // and the locale's clock, as before (en-US here)
  assert.match(read, /^\s*\d{1,2}:\d{2}:\d{2}\s[AP]M /, read);
  assert.match((await page.locator('bx-admin-active [data-active-peak] .w').last().textContent()).trim(), /^at \d{1,2}:\d{2}:\d{2}\s[AP]M$/);
  if (SHOTS) await page.screenshot({ path: join(SHOTS, 'admin-charts-fallback.png'), fullPage: true });
  assert.deepEqual(problems, []);
  await ctx.close();
});
