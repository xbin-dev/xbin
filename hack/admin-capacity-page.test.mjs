// The admin console's gauges of the server's figures in a browser: the
// resources view (tabs/runtime-resources.js) with a routed /capacity answer
// of a small server, a busy one, one near its ends and a fresh one, in both
// themes, at a desktop's and a phone's width: what is drawn where, and that
// nothing leaves its place. An xbind without the route draws no block.
//
//   node --test hack/admin-capacity-page.test.mjs
//   ADMIN_CAPACITY_SHOTS=<dir> node --test hack/admin-capacity-page.test.mjs   also keep screenshots
//
// Needs Playwright with Chromium (PLAYWRIGHT_DIR); without it the tests skip.
process.env.TZ = 'UTC';

import { test, before, after } from 'node:test';
import assert from 'node:assert/strict';
import { createServer } from 'node:http';
import { readFileSync, existsSync, statSync, mkdirSync } from 'node:fs';
import { join, extname } from 'node:path';
import { playwright } from '../native/tools/shots.mjs';

const ROOT = new URL('..', import.meta.url).pathname;
const WEB = join(ROOT, 'web'), ADMIN = join(ROOT, 'workspace-template/tiles/admin');
const SHOTS = process.env.ADMIN_CAPACITY_SHOTS || '';
const TYPES = { '.js': 'text/javascript', '.css': 'text/css', '.html': 'text/html', '.woff2': 'font/woff2', '.svg': 'image/svg+xml' };

let pw = null;
try { pw = playwright(); } catch { /* skipped below */ }
const skip = pw ? false : 'Playwright not found (set PLAYWRIGHT_DIR)';

const GB = 2 ** 30, DAY = 86400, AT = 1767110400;
const fig = (now, today, high, more = {}) => ({ now, today: today ? { high: today, at: AT - 7000 } : { high: 0 }, days30: high ? { high, at: AT - 6 * DAY } : { high: 0 }, ...more });
const none = { today: 0, days30: 0 };
const CAPS = {
  few: { at: AT, since: AT - 80 * DAY,
    people: fig(3, 4, 6, { limit: 21, capsHit: none }), backends: fig(9, 11, 14), volumes: fig(12, 14, 16), fuseMounts: fig(13, 15, 17, { limit: 20000 }),
    requests: fig(42, 180, 410), memory: fig(0.1 * GB, 0.2 * GB, 0.3 * GB, { limit: 3.8 * GB, inUse: 1.4 * GB }) },
  many: { at: AT, since: AT - 80 * DAY,
    people: fig(96, 101, 101, { limit: 128, capsHit: none }), backends: fig(148, 156, 163), volumes: fig(2210, 2304, 2391), fuseMounts: fig(2214, 2308, 2395, { limit: 20000 }),
    requests: fig(18240, 21900, 24730), memory: fig(6.2 * GB, 6.9 * GB, 7.4 * GB, { limit: 62.7 * GB, inUse: 31 * GB }) },
  near: { at: AT, since: AT - 80 * DAY,
    people: fig(126, 128, 128, { limit: 128, near: true, capsHit: { today: 3, days30: 17, at: AT - 900 } }), backends: fig(151, 158, 163),
    volumes: fig(934, 955, 967), fuseMounts: fig(951, 972, 984, { limit: 1000, near: true }),
    requests: fig(3120, 5210, 6480), memory: fig(5.4 * GB, 6.5 * GB, 6.6 * GB, { limit: 7.8 * GB, near: true, inUse: 6.9 * GB }) },
  fresh: { at: AT, since: AT - 600,
    people: fig(0, 0, 0, { limit: 21, capsHit: none }), backends: fig(1, 1, 1), volumes: fig(0, 0, 0), fuseMounts: fig(1, 1, 1, { limit: 1000 }),
    requests: fig(0, 2, 2), memory: fig(0.01 * GB, 0.01 * GB, 0.01 * GB, { limit: 3.8 * GB, inUse: 0.7 * GB }) },
  none: null,
};
const RT = { host: { version: 'v0.3.112', kernel: '6.12.48', pid: 812, uid: 996, numCPU: 4, goroutines: 214, heapMB: 38, uptimeSec: 612345, isolate: true,
  rootfs: '/opt/xbin/rootfs', protections: { seccomp: true, landlock: true, landlockAbi: 6 }, hostKernel: { release: '6.12.48', distroName: 'Debian GNU/Linux 13 (trixie)', reboot: 'no' } },
stats: { cgroup: true, tiles: [], active: { intervalSec: 2, cur: { t: AT * 1000, apps: 9, terminals: 2, sub: 0 },
  series: Array.from({ length: 90 }, (_, i) => ({ t: AT * 1000 - (89 - i) * 2000, apps: 8 + (i > 40), terminals: 2, sub: 0 })) } }, resources: [] };

const PAGE = `<!doctype html>
<html lang="en" data-bx-theme="auto">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><link rel="stylesheet" href="/vendor/theme.css">
<script type="importmap">{"imports": {"lit": "/vendor/lit-all.min.js"}}</script>
<style>body { margin: 0; padding: 12px 16px; }</style></head>
<body class="bx"><x-resources></x-resources>
<script type="module">
import { LitElement } from 'lit';
import { base, runtimeCss, activeCss, listsCss, capacityCss } from '/admin/admin-css.js';
import { ResourcesView } from '/admin/tabs/runtime-resources.js';
import { chartReady } from '/admin/tabs/charts.js';
const CAPS = ${JSON.stringify(CAPS)};
class X extends ResourcesView(LitElement) { // the view on its own: the state runtime.js keeps for it
  static properties = { _rt: { state: true }, _cap: { state: true } };
  static styles = [base, runtimeCss, activeCss, listsCss, capacityCss];
  constructor() { super(); this._rt = ${JSON.stringify(RT)}; this._cap = CAPS[new URLSearchParams(location.search).get('cap')];
    this._vm = { status: { available: true }, policy: { terminals: true, backends: true, maxVMs: 8 }, used: { vms: 1 } };
    this._rs = { tab: 'usage', type: '', sort: '', range: '3m' }; this._stSort = { col: 'cpu', dir: -1 }; this._stFilter = ''; }
  _emit() {} _writeHash() {} load() {}
  render() { return this._usageView(this._rt); }
}
customElements.define('x-resources', X);
await chartReady; await document.querySelector('x-resources').updateComplete; await document.fonts.ready;
window.ready = true;
</script></body></html>`;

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
  await new Promise((ok, no) => { srv.once('error', no); srv.listen(Number(process.env.ADMIN_CAPACITY_PORT) || 0, '127.0.0.1', ok); });
  base = `http://127.0.0.1:${srv.address().port}`;
  browser = await pw.chromium.launch();
  if (SHOTS) mkdirSync(SHOTS, { recursive: true });
});
after(async () => { await browser?.close(); srv?.close(); });

// what of the block is drawn where
const measure = (page) => page.evaluate(() => {
  const root = document.querySelector('x-resources').shadowRoot, block = root.querySelector('[data-cap-block]');
  if (!block) return { gauges: [], heads: [...root.querySelectorAll('h4')].map((h) => h.textContent.trim()) };
  const box = (el) => { const r = el.getBoundingClientRect(); return { l: r.left, r: r.right, t: Math.round(r.top), b: r.bottom, w: r.width }; };
  return {
    heads: [...root.querySelectorAll('h4')].map((h) => h.textContent.trim()), block: box(block), wide: document.documentElement.scrollWidth,
    gauges: [...block.children].map((g) => {
      const track = box(g.querySelector('.cap-t')), mark = g.querySelector('.m'), fills = [...g.querySelectorAll('.f')].map(box);
      return { id: g.dataset.cap, tone: g.dataset.capTone, ...box(g), track, mark: mark && box(mark), fills, words: g.innerText,
        cut: [...g.querySelectorAll('.cap-h, .cap-w > span')].some((e) => e.scrollWidth > e.clientWidth + 1),
        role: g.getAttribute('role'), says: g.getAttribute('aria-valuetext'), colour: getComputedStyle(g.querySelector('.f')).backgroundColor };
    }),
  };
});

for (const width of [1280, 390]) {
  for (const scheme of ['dark', 'light']) {
    test(`${width} px, ${scheme}: five gauges in their places`, { skip }, async () => {
      const ctx = await browser.newContext({ viewport: { width, height: width > 600 ? 620 : 900 }, colorScheme: scheme, deviceScaleFactor: 2, timezoneId: 'UTC', locale: 'en-US', reducedMotion: 'reduce' });
      const page = await ctx.newPage();
      const problems = [];
      page.on('pageerror', (e) => problems.push(`page error: ${e.message}`));
      page.on('console', (m) => { if (m.type() === 'error') problems.push(`console: ${m.text()}`); });
      const colours = {};
      for (const cap of Object.keys(CAPS)) {
        await page.goto(`${base}/page.html?cap=${cap}`);
        await page.waitForFunction(() => window.ready);
        const m = await measure(page);
        if (SHOTS) await page.screenshot({ path: join(SHOTS, `capacity-${cap}-${width}-${scheme}.png`) });
        if (cap === 'none') {
          assert.deepEqual(m.gauges, []);
          assert.ok(!m.heads.includes('Capacity'), 'no block, no heading');
          continue;
        }
        assert.deepEqual(m.gauges.map((g) => g.id), ['people', 'backends', 'volumes', 'requests', 'memory']);
        assert.ok(m.wide <= width, `${cap}: the page is ${m.wide} px wide`);
        const rows = [...new Set(m.gauges.map((g) => g.t))].length;
        assert.equal(rows, width > 600 ? 1 : 3, `${cap}: rows`);
        for (const g of m.gauges) {
          const at = `${cap} ${g.id}`;
          assert.equal(g.role, 'meter');
          assert.ok(g.says.includes('today'), at);
          assert.ok(!g.cut, `${at}: its text is cut: ${g.words}`);
          assert.ok(g.l >= m.block.l - 1 && g.r <= m.block.r + 1, `${at} leaves the block`);
          assert.doesNotMatch(g.words, /·/);
          for (const f of g.fills) assert.ok(f.l >= g.track.l && f.r <= g.track.r + 1, `${at}: a fill leaves the bar`);
          assert.equal(g.fills[0].w > 0, CAPS[cap][g.id].now > 0, `${at}: nothing fills nothing, and little is seen`);
          if (g.mark) assert.ok(g.mark.l >= g.track.l - 2 && g.mark.r <= g.track.r + 2, `${at}: the mark leaves the bar`);
        }
        colours[cap] = Object.fromEntries(m.gauges.map((g) => [g.id, g.colour]));
        const tones = Object.fromEntries(m.gauges.map((g) => [g.id, g.tone]));
        if (cap === 'near') assert.deepEqual(tones, { people: 'bad', backends: 'ok', volumes: 'bad', requests: 'ok', memory: 'warn' });
        else assert.deepEqual([...new Set(Object.values(tones))], ['ok'], cap);
      }
      assert.notEqual(colours.near.people, colours.few.people, 'the fill shows how near');
      assert.notEqual(colours.near.people, colours.near.memory);
      assert.notEqual(colours.few.people, colours.few.backends, 'no limit, no verdict');
      assert.deepEqual(problems, []);
      await ctx.close();
    });
  }
}
