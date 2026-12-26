// <bx-chart> in a browser (D389): the shared cursor across shadow roots, the
// keyboard, the gap, the widths, both themes. web/ is served at /vendor/ as
// xbind serves it; a page puts two charts of one group in two different
// shadow roots and a third chart of another group in the document.
//
//   node --test hack/bx-chart-page.test.mjs
//   BX_CHART_SHOTS=<dir> node --test hack/bx-chart-page.test.mjs   also keep screenshots
//
// Needs Playwright with Chromium (PLAYWRIGHT_DIR, default ~/lcad-wasm);
// without it the tests skip. BX_CHART_PORT (else PORT) picks the port it serves on
// (default: any); its own name lets two such files run at once in `make js-test`.
import { test, before, after } from 'node:test';
import assert from 'node:assert/strict';
import { createServer } from 'node:http';
import { readFileSync, existsSync, statSync, mkdirSync } from 'node:fs';
import { join, extname } from 'node:path';
import { playwright } from '../native/tools/shots.mjs';
import { bucketAt, formatValue, niceTop } from '../web/bx-chart-model.js';

const WEB = new URL('../web/', import.meta.url).pathname;
const SHOTS = process.env.BX_CHART_SHOTS || '';
const TYPES = { '.js': 'text/javascript', '.css': 'text/css', '.html': 'text/html', '.woff2': 'font/woff2' };

let pw = null;
try { pw = playwright(); } catch { /* skipped below */ }
const skip = pw ? false : 'Playwright not found (set PLAYWRIGHT_DIR)';

// the data: 2025-12-20 18:00 UTC, an hour of 10 s buckets; B starts 4 s
// later with 30 s buckets (one group still lines up by time); a gap in A
const T0 = 1766253600;
const N = 360;
const GAP = [100, 120]; // A's avg and max are null in [100, 120)
const MB = 1024 * 1024;
const wave = (i, k) => Math.round((200 + 80 * Math.sin(i / (17 + k)) + 30 * Math.sin(i / 3.1)) * MB);
const A_AVG = Array.from({ length: N }, (_, i) => (i >= GAP[0] && i < GAP[1] ? null : wave(i, 0)));
const A_MAX = A_AVG.map((v, i) => (v === null ? null : v + Math.round((40 + 20 * Math.sin(i / 5)) * MB)));
const B_T0 = T0 + 4, B_STEP = 30, B_N = 120;
const B_OK = Array.from({ length: B_N }, (_, i) => 20 + ((i * 7) % 13));
const B_ERR = Array.from({ length: B_N }, (_, i) => (i % 9 === 0 ? 3 : 0));
const C_V = Array.from({ length: N }, (_, i) => (i % 40) / 40);
// E: an hour of requests in 10 s buckets, the Runtime view's chart: 360 bars
const E_OK = Array.from({ length: N }, (_, i) => Math.round(6 + 4 * Math.sin(i / 9) + 3 * Math.sin(i / 2.3)));
const E_ERR = Array.from({ length: N }, (_, i) => (i % 23 === 0 ? 2 : 0));

const PAGE = `<!doctype html>
<html lang="en" data-bx-theme="auto">
<head><meta charset="utf-8"><link rel="stylesheet" href="/vendor/theme.css">
<style>body { margin: 0; padding: 16px; } .host { display: block; margin-bottom: 12px; } #c { --bx-chart-height: 64px; }</style>
</head>
<body class="bx">
<div id="box">
  <x-host id="ha" class="host"></x-host>
  <x-host id="hb" class="host"></x-host>
  <bx-chart id="c" group="other" heading="Elsewhere"></bx-chart>
  <bx-chart id="d" group="g1" compact style="--bx-chart-height: 18px; width: 120px"></bx-chart>
  <bx-chart id="e" group="g1" heading="Requests, 360 buckets" style="margin-top: 12px"></bx-chart>
</div>
<script type="module">
import '/vendor/bx-chart.js';
const D = ${JSON.stringify({ T0, N, A_AVG, A_MAX, B_T0, B_STEP, B_OK, B_ERR, C_V, E_OK, E_ERR })};
customElements.define('x-host', class extends HTMLElement {
  constructor() { super(); this.attachShadow({ mode: 'open' }).innerHTML = '<bx-chart group="g1"></bx-chart>'; }
  get chart() { return this.shadowRoot.querySelector('bx-chart'); }
});
const a = document.getElementById('ha').chart, b = document.getElementById('hb').chart, c = document.getElementById('c');
Object.assign(a, { heading: 'Memory', t0: D.T0, step: 10, ceiling: { value: 512 * 1048576, label: 'limit' },
  marks: [{ t: D.T0 + 1205, kind: 'wake', label: 'wake, a request' }, { t: D.T0 + 3000, kind: 'stop', label: 'stop, idle' }],
  bands: [{ values: D.A_AVG.map((v, i) => (i > 200 && i < 260 ? 1 : 0)), label: 'active' }],
  series: [{ id: 'avg', label: 'avg', unit: 'bytes', kind: 'area', tone: 0, values: D.A_AVG },
           { id: 'max', label: 'max', unit: 'bytes', kind: 'line', tone: 1, values: D.A_MAX }] });
Object.assign(b, { heading: 'Requests', t0: D.B_T0, step: D.B_STEP,
  series: [{ id: 'ok', label: 'ok', unit: 'count', kind: 'bars', stack: 'r', tone: 0, values: D.B_OK },
           { id: 'err', label: 'errors', unit: 'count', kind: 'bars', stack: 'r', tone: 5, values: D.B_ERR }] });
Object.assign(c, { t0: D.T0, step: 10, series: [{ id: 'x', label: 'x', unit: 'percent', kind: 'line', values: D.C_V.map((v) => v * 100) }] });
const d = document.getElementById('d');
Object.assign(d, { t0: D.T0, step: 10, series: [{ id: 'cpu', unit: 'cores', kind: 'line', values: D.C_V }] });
const e = document.getElementById('e');
Object.assign(e, { t0: D.T0, step: 10,
  series: [{ id: 'ok', label: 'ok', unit: 'count', kind: 'bars', stack: 'r', tone: 0, values: D.E_OK },
           { id: 'err', label: 'errors', unit: 'count', kind: 'bars', stack: 'r', tone: 5, values: D.E_ERR }] });
window.charts = { a, b, c, d, e };
window.cursorEvents = [];
document.addEventListener('bx-chart-cursor', (e) => window.cursorEvents.push({ ...e.detail, from: e.composedPath()[0].heading }));
window.ready = true;
</script>
</body></html>`;

let srv, base, browser;
before(async () => {
  if (skip) return;
  srv = createServer((req, res) => {
    const path = decodeURIComponent(new URL(req.url, 'http://x').pathname);
    if (path === '/page.html') { res.writeHead(200, { 'Content-Type': 'text/html' }); res.end(PAGE); return; }
    if (path.startsWith('/vendor/') && !path.includes('..')) {
      const name = path.slice('/vendor/'.length);
      for (const f of [join(WEB, name), join(WEB, 'vendor', name)]) {
        if (existsSync(f) && statSync(f).isFile()) {
          res.writeHead(200, { 'Content-Type': TYPES[extname(f)] || 'application/octet-stream' });
          res.end(readFileSync(f));
          return;
        }
      }
    }
    res.writeHead(404); res.end('not found');
  });
  await new Promise((ok, no) => { srv.once('error', no); srv.listen(Number(process.env.BX_CHART_PORT || process.env.PORT) || 0, '127.0.0.1', ok); }); // (a port that is taken fails here)
  base = `http://127.0.0.1:${srv.address().port}`;
  browser = await pw.chromium.launch();
  if (SHOTS) mkdirSync(SHOTS, { recursive: true });
});
after(async () => { await browser?.close(); srv?.close(); });

async function open(width, scheme) {
  const ctx = await browser.newContext({ viewport: { width, height: 900 }, deviceScaleFactor: 2, colorScheme: scheme,
    timezoneId: 'UTC', locale: 'en-US', reducedMotion: 'reduce' });
  const page = await ctx.newPage();
  const problems = [];
  page.on('pageerror', (e) => problems.push(`page error: ${e.message}`));
  page.on('console', (m) => { if (m.type() === 'error') problems.push(`console: ${m.text()}`); });
  await page.goto(`${base}/page.html`);
  await page.waitForFunction(() => window.ready && window.charts.a.shadowRoot.querySelector('.s path')?.getAttribute('d'));
  await page.evaluate(() => document.fonts.ready);
  return { ctx, page, problems };
}

// what a chart says and draws now
const state = (page, id) => page.evaluate((id) => {
  const ch = window.charts[id];
  const r = ch.shadowRoot;
  const line = r.querySelector('.cur');
  const tip = r.querySelector('.tip');
  const box = ch.getBoundingClientRect();
  const tb = tip.getBoundingClientRect();
  return {
    cursor: ch.cursor,
    marked: ch.hasAttribute('data-cursor'),
    line: line.style.display === 'none' ? null : Number(line.getAttribute('x1')),
    values: [...r.querySelectorAll('.head .v')].map((e) => e.textContent),
    tip: tip.hidden ? null : { text: tip.textContent, inside: tb.left >= box.left - 0.5 && tb.right <= box.right + 0.5 && tb.top >= box.top - 0.5 },
    plot: (() => { const p = r.querySelector('.plot').getBoundingClientRect(); return { left: p.left, top: p.top, width: p.width, height: p.height }; })(),
    svgW: Number(r.querySelector('svg').getAttribute('width')),
    head: r.querySelector('.head').getBoundingClientRect().height,
    x: [...r.querySelectorAll('.xl')].map((e) => { const b = e.getBoundingClientRect(); return { text: e.textContent, left: b.left, right: b.right }; }),
    label: r.querySelector('.plot').getAttribute('aria-label'),
    // the chart's labels a tooltip could cover: shown or stepped aside
    labels: [...r.querySelectorAll('.yl, .cl, .xl')].filter((e) => e.textContent).map((e) => {
      const b = e.getBoundingClientRect();
      return { text: e.textContent, shown: getComputedStyle(e).visibility !== 'hidden', left: b.left, right: b.right, top: b.top, bottom: b.bottom };
    }),
    tipBox: tip.hidden ? null : { left: tb.left, right: tb.right, top: tb.top, bottom: tb.bottom },
  };
}, id);

// no label is half covered: each one the tooltip touches has stepped aside
const clearOf = (st) => {
  if (!st.tipBox) return [];
  const t = st.tipBox;
  return st.labels.filter((l) => l.shown && l.left < t.right && t.left < l.right && l.top < t.bottom && t.top < l.bottom).map((l) => l.text);
};

// the x of bucket i's middle in a chart of n buckets, in the page
const xOf = (st, i, n) => st.plot.left + ((i + 0.5) / n) * st.plot.width;

test('one group: hovering a chart puts the line on both, each saying its own values; leaving clears both', { skip }, async () => {
  const { ctx, page, problems } = await open(1280, 'dark');
  const a0 = await state(page, 'a');
  const b0 = await state(page, 'b');
  assert.equal(a0.cursor, null);
  // at rest the headings say the latest values
  assert.deepEqual(a0.values, [formatValue('bytes', A_AVG[N - 1]), formatValue('bytes', A_MAX[N - 1])]);
  assert.deepEqual(b0.values, [formatValue('count', B_OK[B_N - 1]), formatValue('count', B_ERR[B_N - 1])]);
  const i = 250;
  await page.mouse.move(xOf(a0, i, N), a0.plot.top + 30);
  await page.waitForFunction(() => window.charts.a.cursor !== null && window.charts.b.hasAttribute('data-cursor'));
  const a = await state(page, 'a'), b = await state(page, 'b'), c = await state(page, 'c');
  const t = T0 + i * 10;
  assert.equal(a.cursor, t);
  assert.equal(b.cursor, t, 'the same time on the other shadow root\'s chart');
  assert.ok(a.marked && b.marked);
  // each at its own bucket of that time
  const j = bucketAt(B_T0, B_STEP, B_N, t + 5);
  assert.equal(j, 83); // B's [T0+2494, T0+2524) holds A's bucket's middle
  assert.equal(a.line, Math.round(((i + 0.5) / N) * a.plot.width) + 0.5);
  assert.equal(b.line, Math.round(((j + 0.5) / B_N) * b.plot.width) + 0.5);
  assert.ok(Math.abs((a.plot.left + a.line) - (b.plot.left + b.line)) <= b.plot.width / B_N, 'the lines stand at one time');
  assert.deepEqual(a.values, [formatValue('bytes', A_AVG[i]), formatValue('bytes', A_MAX[i])]);
  assert.deepEqual(b.values, [formatValue('count', B_OK[j]), formatValue('count', B_ERR[j])]);
  // the hovered one has the tooltip, inside its box: the time, then each value
  assert.ok(a.tip, 'a tooltip on the chart under the pointer');
  assert.ok(a.tip.inside, 'inside the chart');
  assert.ok(a.tip.text.startsWith('18:41:40'), a.tip.text);
  assert.ok(a.tip.text.includes(`${formatValue('bytes', A_AVG[i])}avg`) && a.tip.text.includes('100%active'), a.tip.text);
  assert.equal(b.tip, null, 'none on the others');
  // a compact one of the group follows too, with its value; no tooltip, no axes
  const d = await state(page, 'd');
  assert.equal(d.cursor, t);
  assert.ok(d.marked);
  assert.equal(d.line, Math.round(((i + 0.5) / N) * d.plot.width) + 0.5);
  assert.deepEqual(d.values, [formatValue('cores', C_V[i])]);
  assert.equal(d.tip, null);
  assert.deepEqual(d.x, []);
  assert.equal(d.plot.height, 18);
  // another group never moves
  assert.equal(c.cursor, null);
  assert.equal(c.marked, false);
  assert.equal(c.line, null);
  // the heading doesn't move when the cursor comes
  assert.equal(a.head, a0.head);
  assert.deepEqual(await page.evaluate(() => window.cursorEvents.at(-1)), { group: 'g1', t, from: 'Memory' });
  // hovering the other moves both again, from there
  await page.mouse.move(xOf(b, 10, B_N), b.plot.top + 20);
  await page.waitForFunction((tt) => window.charts.a.cursor === tt, B_T0 + 10 * B_STEP);
  const a2 = await state(page, 'a'), b2 = await state(page, 'b');
  assert.equal(b2.tip !== null && a2.tip === null, true, 'the tooltip follows the pointer');
  assert.equal(a2.line, Math.round(((bucketAt(T0, 10, N, B_T0 + 10 * B_STEP + 15) + 0.5) / N) * a.plot.width) + 0.5);
  // leaving clears it everywhere
  await page.mouse.move(5, 890);
  await page.waitForFunction(() => window.charts.b.cursor === null && !window.charts.a.hasAttribute('data-cursor'));
  const a3 = await state(page, 'a'), b3 = await state(page, 'b');
  assert.equal(a3.line, null);
  assert.equal(b3.line, null);
  assert.equal(b3.tip, null);
  assert.deepEqual(a3.values, a0.values, 'back to the latest');
  assert.deepEqual(await page.evaluate(() => window.cursorEvents.at(-1)), { group: 'g1', t: null, from: 'Requests' });
  assert.deepEqual(problems, []);
  await ctx.close();
});

test('the keyboard: ← → step both charts, Home and End jump, Escape clears', { skip }, async () => {
  const { ctx, page, problems } = await open(1280, 'dark');
  await page.keyboard.press('Tab'); // the first chart's plot
  await page.waitForFunction(() => window.charts.a.cursor === window.charts.a.t0 + (360 - 1) * 10);
  let a = await state(page, 'a');
  assert.ok(a.tip, 'focus shows what hover shows');
  await page.keyboard.press('ArrowLeft');
  await page.waitForFunction(() => window.charts.a.cursor === window.charts.a.t0 + 358 * 10);
  a = await state(page, 'a');
  const b = await state(page, 'b');
  assert.equal(b.cursor, T0 + 3580);
  assert.equal(b.line, Math.round(((bucketAt(B_T0, B_STEP, B_N, T0 + 3585) + 0.5) / B_N) * b.plot.width) + 0.5);
  assert.deepEqual(a.values, [formatValue('bytes', A_AVG[358]), formatValue('bytes', A_MAX[358])]);
  await page.keyboard.press('Home');
  await page.waitForFunction((t) => window.charts.b.cursor === t, T0);
  assert.equal((await state(page, 'a')).line, Math.round((0.5 / N) * a.plot.width) + 0.5);
  await page.keyboard.press('ArrowRight');
  await page.waitForFunction((t) => window.charts.b.cursor === t, T0 + 10);
  await page.keyboard.press('End');
  await page.waitForFunction((t) => window.charts.b.cursor === t, T0 + 3590);
  await page.keyboard.press('ArrowRight');
  assert.equal(await page.evaluate(() => window.charts.a.cursor), T0 + 3590, 'End is the end');
  // the screen reader hears the values at the cursor, as text, a little later
  const live = () => window.charts.a.shadowRoot.querySelector('[aria-live="polite"]').textContent;
  await page.waitForFunction(`(${live})().startsWith('18:59:50, ')`);
  assert.match(await page.evaluate(live), /^18:59:50, avg [\d.]+ MB, max [\d.]+ MB$/);
  assert.equal((await state(page, 'c')).cursor, null, 'the other group never moves');
  await page.keyboard.press('Escape');
  await page.waitForFunction(() => window.charts.a.cursor === null && window.charts.b.cursor === null);
  const aria = (await state(page, 'a')).label;
  assert.match(aria, /^Memory, 1 hour to 19:00, latest avg [\d.]+ MB, max [\d.]+ MB, limit 512 MB$/);
  assert.deepEqual(problems, []);
  await ctx.close();
});

test('a null gap is not bridged, and says no value there', { skip }, async () => {
  const { ctx, page, problems } = await open(1280, 'dark');
  // every subpath of the line stays on one side of the gap
  const runs = await page.evaluate(() => {
    const ch = window.charts.a;
    const d = ch.shadowRoot.querySelectorAll('.s')[1].querySelector('.line').getAttribute('d');
    const w = ch.shadowRoot.querySelector('.plot').clientWidth;
    return { w, subs: d.split('M').filter(Boolean).map((s) => s.split(/[LH]/).map((p) => Number(p.trim().split(' ')[0]))) };
  });
  const slot = runs.w / N;
  assert.equal(runs.subs.length, 2, 'two runs: before the gap and after it');
  const [before, after] = runs.subs;
  assert.ok(Math.max(...before) <= (GAP[0] - 0.5) * slot + 0.1, 'the first run ends before the gap');
  assert.ok(Math.min(...after) >= (GAP[1] + 0.5) * slot - 0.1, 'the second starts after it');
  const a0 = await state(page, 'a');
  await page.mouse.move(xOf(a0, 110, N), a0.plot.top + 40);
  await page.waitForFunction(() => window.charts.a.cursor !== null);
  const a = await state(page, 'a');
  assert.deepEqual(a.values, ['—', '—'], 'no value, never a zero');
  assert.ok(a.tip.text.includes('—avg'), a.tip.text);
  assert.deepEqual(problems, []);
  await ctx.close();
});

for (const width of [320, 1600]) {
  for (const scheme of ['dark', 'light']) {
    test(`${width} px, ${scheme}: crisp at its width, labels that fit, a tooltip inside the box`, { skip }, async () => {
      const { ctx, page, problems } = await open(width, scheme);
      const a = await state(page, 'a');
      assert.equal(a.svgW, Math.round(a.plot.width), 'drawn at the width it has, not stretched');
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'no sideways scroll');
      for (const id of ['a', 'b', 'c']) {
        const s = await state(page, id);
        assert.ok(s.x.length >= 2, `${id}: time labels`);
        for (let k = 1; k < s.x.length; k++) assert.ok(s.x[k].left >= s.x[k - 1].right, `${id}: ${s.x[k - 1].text} and ${s.x[k].text} overlap`);
        assert.ok(s.x[0].left >= s.plot.left - 0.5 && s.x.at(-1).right <= s.plot.left + s.plot.width + 0.5, `${id}: labels inside`);
      }
      // the tones are the theme's, and differ between the themes
      const stroke = await page.evaluate(() => getComputedStyle(window.charts.a.shadowRoot.querySelectorAll('.s')[1].querySelector('.line')).stroke);
      assert.equal(stroke, scheme === 'dark' ? 'rgb(255, 95, 176)' : 'rgb(176, 0, 92)', '--bx-term-magenta');
      if (SHOTS) await page.screenshot({ path: join(SHOTS, `bx-chart-${width}-${scheme}-rest.png`), fullPage: true });
      // near the right edge the tooltip turns to stay inside
      await page.mouse.move(xOf(a, N - 2, N), a.plot.top + 30);
      await page.waitForFunction(() => window.charts.a.cursor !== null);
      const h = await state(page, 'a');
      assert.ok(h.tip && h.tip.inside, `the tooltip inside the chart at ${width} px`);
      assert.deepEqual(clearOf(h), [], 'no label under the tooltip');
      assert.ok(h.labels.some((l) => l.text.startsWith('limit') && l.shown), 'the ceiling\'s words stay in sight');
      if (SHOTS) await page.screenshot({ path: join(SHOTS, `bx-chart-${width}-${scheme}-cursor.png`), fullPage: true });
      // every bucket of the chart, the tooltip clear of every label
      for (let k = 0; k < N; k += 7) {
        await page.mouse.move(xOf(a, k, N), a.plot.top + 30);
        await page.waitForFunction((t) => window.charts.a.cursor === t, T0 + k * 10);
        const st = await state(page, 'a');
        assert.ok(st.tip.inside, `inside at bucket ${k}`);
        assert.deepEqual(clearOf(st), [], `nothing half covered at bucket ${k}`);
      }
      await page.mouse.move(xOf(a, 1, N), a.plot.top + 30);
      await page.waitForFunction(() => window.charts.a.cursor === window.charts.a.t0 + 10);
      assert.ok((await state(page, 'a')).tip.inside, 'and at the left edge');
      assert.deepEqual(clearOf(await state(page, 'a')), []);
      // 360 bars: separate ones where a bucket has 4 px, one stepped area a series where it hasn't — the same shape
      const bars = await page.evaluate(() => [...window.charts.e.shadowRoot.querySelectorAll('.s .bars')].map((p) => p.getAttribute('d')));
      const e = await state(page, 'e');
      const subs = bars.map((d) => (d.match(/M/g) || []).length);
      if (e.plot.width / N < 4) assert.deepEqual(subs, [1, 1], `one stepped area a series at ${e.plot.width} px`);
      else assert.deepEqual(subs, [E_OK.filter((v) => v > 0).length, E_ERR.filter((v) => v > 0).length], 'a bar a bucket');
      // the tallest bar's top is where the scale puts it, at either width
      const H = e.plot.height - 5;
      const scale = niceTop(Math.max(...E_OK.map((v, k) => v + E_ERR[k])), 'count');
      const topOf = (d) => Math.min(...[...d.matchAll(/(?:M[\d.]+ |V)([\d.]+)/g)].map((m) => Number(m[1])));
      assert.equal(topOf(bars[0]), Math.round((H - 1 - (Math.max(...E_OK) / scale) * (H - 2)) * 10) / 10);
      if (SHOTS) await page.locator('#e').screenshot({ path: join(SHOTS, `bx-chart-${width}-${scheme}-bars360.png`) });
      assert.deepEqual(problems, []);
      await ctx.close();
    });
  }
}
