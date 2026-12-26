// <bx-tile-runtime> in a browser (D388): the Runtime tool drawn from the
// routes' fixtures (hack/fixtures/tile-runtime/, the contract's shapes)
// handed in through `.fetcher` — the five parts, one cursor across the
// charts, the range switch, the requests unit preselected and a pick sent
// for the pref, a person's answer with no action in the DOM, an admin's End
// asked in place and posted exactly, a refused kill's words in its row, the
// 403 line, one failed part beside the others, 390 and 1600 px, both themes, 350 px
// once the charts have re-fit, however late the frame they do it in.
// web/ is served at /vendor/ as xbind serves it.
//
//   node --test hack/tile-runtime-page.test.mjs
//   RT_SHOTS=<dir> node --test hack/tile-runtime-page.test.mjs   also keep screenshots
//
// Needs Playwright with Chromium (PLAYWRIGHT_DIR, default ~/lcad-wasm);
// without it the tests skip. PORT picks the port it serves on (default: any).
import { test, before, after } from 'node:test';
import assert from 'node:assert/strict';
import { createServer } from 'node:http';
import { readFileSync, existsSync, statSync, mkdirSync, readdirSync } from 'node:fs';
import { join, extname } from 'node:path';
import { playwright } from '../native/tools/shots.mjs';
import { formatValue } from '../web/bx-chart-model.js';
import { chartsOf, unitFor } from '../web/tile-runtime-model.js';
import { DENIED } from '../web/tile-runtime-words.js';

const WEB = new URL('../web/', import.meta.url).pathname;
const FXDIR = new URL('./fixtures/tile-runtime/', import.meta.url).pathname;
const SHOTS = process.env.RT_SHOTS || '';
const TYPES = { '.js': 'text/javascript', '.css': 'text/css', '.html': 'text/html', '.woff2': 'font/woff2', '.json': 'application/json' };
const FX = Object.fromEntries(readdirSync(FXDIR).filter((f) => f.endsWith('.json')).map((f) => [f.slice(0, -5), JSON.parse(readFileSync(join(FXDIR, f), 'utf8'))]));
const NOW = FX['hist-1h'].now;
const PROCS = FX['procs-admin'].sandboxes.reduce((n, s) => n + s.procs.length, 0);

let pw = null;
try { pw = playwright(); } catch { /* skipped below */ }
const skip = pw ? false : 'Playwright not found (set PLAYWRIGHT_DIR)';

const PAGE = `<!doctype html>
<html lang="en" data-bx-theme="auto">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><link rel="stylesheet" href="/vendor/theme.css">
<style>html, body { margin: 0; height: 100%; } #box { display: flex; height: 100vh; } #box > bx-tile-runtime { flex: 1; min-width: 0; }</style>
</head>
<body class="bx">
<div id="box"></div>
<script type="module">
window.xbin = { events: { on: () => () => {} } }; // <bx-limits> follows events through the shell's client
const FX = await (await fetch('/fx.json')).json();
const json = (status, body) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
// the routes, as the scenario says (window.S): procs 'admin' | 'user', deny (the history's 403), fail {part: {status, error}}, kill {status, error}
async function fetcher(url, init = {}) {
  const u = new URL(url, location.origin), S = window.S;
  const call = { path: u.pathname, q: Object.fromEntries(u.searchParams), method: init.method || 'GET', body: init.body ? JSON.parse(init.body) : undefined };
  window.calls.push(call);
  if (S.hold && S.hold[u.pathname]) await S.hold[u.pathname];
  const failed = (part) => S.fail?.[part] && json(S.fail[part].status, { error: S.fail[part].error });
  switch (u.pathname) {
    case '/api/xbin/tiles/runtime':
      if (S.deny) return json(403, { error: 'forbidden' });
      return failed('hist') || json(200, FX['hist-' + call.q.range]);
    case '/api/xbin/tiles/runtime/peers': return failed('peers') || json(200, FX['peers-' + call.q.range]);
    case '/api/xbin/tiles/runtime/procs': return failed('procs') || json(200, FX['procs-' + S.procs]);
    case '/api/xbin/tiles/runtime/kill': { // a refusal by pid (or '*'): {error, refusal, docs, stop?}; else done — a sandbox's first process is its stop
      const k = S.kill && (S.kill[call.body.pid] || S.kill['*']);
      if (k) return json(k.status, { error: k.error, refusal: k.refusal || 'moved', docs: '/docs/protocol/runtime.md#a-tiles-runtime', ...(k.stop ? { stop: k.stop } : {}) });
      const stop = (S.stops || []).includes(call.body.pid);
      return json(200, { action: stop ? 'stop' : 'signal', tile: call.body.tile, sandbox: call.body.sandbox, pid: call.body.pid, name: 'x', ...(stop ? {} : { signal: call.body.signal }) });
    }
    case '/api/xbin/tiles/runtime/backend': return json(200, { tile: call.body.tile, deployment: call.body.deployment || 'main', action: call.body.action, ...(call.body.action === 'restart' ? { gen: 4 } : { stopped: true }) });
    case '/api/xbin/limits': return json(200, FX.limits);
  }
  return json(404, { error: 'no such route' });
}
window.mount = (opts = {}) => {
  document.querySelector('bx-tile-runtime')?.remove();
  window.S = { procs: 'admin', ...opts }; window.calls = []; window.prefs = [];
  const el = document.createElement('bx-tile-runtime');
  el.fetcher = fetcher;
  if (opts.pref) el.pref = opts.pref;
  el.setAttribute('tile', 'apps/shop');
  el.addEventListener('bx-runtime-pref', (e) => window.prefs.push(e.detail));
  document.getElementById('box').append(el);
  window.rt = el;
};
// a chart re-fits to a new width in the frame after it, through its ResizeObserver; S.refit (a promise) holds those
// deliveries back until it settles: a busy machine's late frame, forced
const RO = window.ResizeObserver;
window.ResizeObserver = class extends RO { constructor(cb) { super((es, o) => (window.S?.refit ? window.S.refit.then(() => cb(es, o)) : cb(es, o))); } };
await import('/vendor/bx-tile-runtime.js');
window.ready = true;
</script>
</body></html>`;

let srv, base, browser;
before(async () => {
  if (skip) return;
  srv = createServer((req, res) => {
    const path = decodeURIComponent(new URL(req.url, 'http://x').pathname);
    if (path === '/page.html') { res.writeHead(200, { 'Content-Type': 'text/html' }); res.end(PAGE); return; }
    if (path === '/fx.json') { res.writeHead(200, { 'Content-Type': 'application/json' }); res.end(JSON.stringify(FX)); return; }
    if (path === '/api/xbin/components') { res.writeHead(200, { 'Content-Type': 'application/json' }); res.end('[]'); return; } // <bx-tile-icon>'s own read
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
  await new Promise((ok, no) => { srv.once('error', no); srv.listen(Number(process.env.PORT) || 0, '127.0.0.1', ok); }); // (a port that is taken fails here)
  base = `http://127.0.0.1:${srv.address().port}`;
  browser = await pw.chromium.launch();
  if (SHOTS) mkdirSync(SHOTS, { recursive: true });
});
after(async () => { await browser?.close(); srv?.close(); });

async function open(width, scheme = 'dark', height = 1000) {
  const ctx = await browser.newContext({ viewport: { width, height }, deviceScaleFactor: 2, colorScheme: scheme, timezoneId: 'UTC', locale: 'en-US', reducedMotion: 'reduce' });
  const page = await ctx.newPage();
  await page.clock.setFixedTime(new Date((NOW + 2) * 1000)); // the fixtures' xbind clock, two seconds on
  const problems = [];
  page.on('pageerror', (e) => problems.push(`page error: ${e.message}`));
  page.on('console', (m) => { if (m.type() === 'error') problems.push(`console: ${m.text()}`); });
  page.on('response', (r) => { if (r.status() >= 400) problems.push(`${r.status()} ${new URL(r.url()).pathname}`); });
  await page.goto(`${base}/page.html`);
  await page.waitForFunction(() => window.ready);
  await page.evaluate(() => document.fonts.ready);
  return { ctx, page, problems };
}

// mount with a scenario and wait for its parts to settle
async function mount(page, opts = {}, want = ['hist', 'procs', 'peers']) {
  await page.evaluate((o) => window.mount(o), opts);
  await page.waitForFunction((want) => {
    const r = window.rt?.shadowRoot;
    if (!r) return false;
    if (r.querySelector('.denied')) return true;
    const t = window.rt.testApi();
    return want.every((p) => t.parts[p].loaded || t.parts[p].failed);
  }, want);
  await page.waitForFunction(() => [...(window.rt.shadowRoot.querySelectorAll('bx-chart') || [])].every((c) => c.shadowRoot.querySelector('.s path')?.getAttribute('d') !== null));
}
// the tab in the window's phone sheet: the box narrowed to 350 px beside the tool strip, measured once every chart has
// re-fit, drawn at its plot's new width. A chart does that in the next frame, through its ResizeObserver, before that
// frame paints, so the old width is never on screen. Two requestAnimationFrame callbacks don't wait for that frame here:
// Playwright's clock (open's setFixedTime) makes them timers, and on a busy machine both ran before it came.
// → [the tab's width, its sideways scroll, the process table's own box's]
async function at350(page) {
  await page.evaluate(() => { document.getElementById('box').style.paddingLeft = '40px'; });
  await page.waitForFunction(() => [...window.rt.shadowRoot.querySelectorAll('bx-chart')].every((c) => Number(c.shadowRoot.querySelector('.plot > svg').getAttribute('width')) === c.shadowRoot.querySelector('.plot').clientWidth));
  return page.evaluate(() => { const t = window.rt.shadowRoot.querySelector('table.procs'); return [window.rt.clientWidth, window.rt.scrollWidth - window.rt.clientWidth, t.parentElement.scrollWidth - t.parentElement.clientWidth]; });
}
const R = (page, fn, arg) => page.evaluate(([src, a]) => (0, eval)(src)(window.rt.shadowRoot, a), [fn.toString(), arg]);
const shot = async (page, name) => { if (SHOTS) await page.screenshot({ path: join(SHOTS, `${name}.png`), fullPage: false }); };
const shotEl = async (page, sel, name) => { if (SHOTS) await page.evaluateHandle((s) => window.rt.shadowRoot.querySelector(s), sel).then((h) => h.asElement()?.screenshot({ path: join(SHOTS, `${name}.png`) })); };

test('the five parts, drawn from the fixtures, top to bottom', { skip }, async () => {
  const { ctx, page, problems } = await open(1600);
  try {
    await mount(page);
    const st = await R(page, (r) => ({
      order: [...r.querySelector('.root').children].map((e) => e.className.split(' ')[0]),
      ranges: [...r.querySelectorAll('.bar .seg')[0].querySelectorAll('button')].map((b) => [b.textContent.trim(), b.getAttribute('aria-pressed')]),
      units: [...r.querySelectorAll('.bar .seg')[1].querySelectorAll('button')].map((b) => [b.textContent.trim(), b.getAttribute('aria-pressed')]),
      facts: [...r.querySelectorAll('.bar .state > span')].map((s) => s.textContent.trim()),
      charts: [...r.querySelectorAll('bx-chart')].map((c) => [c.dataset.chart, c.heading, c.group, c.series.map((s) => s.label).join(',')]),
      bands: r.querySelector('bx-chart').bands.map((b) => b.label),
      marks: r.querySelector('bx-chart').marks.map((m) => [m.kind, m.label]),
      sandboxes: [...r.querySelectorAll('tr.sb')].map((tr) => tr.querySelector('.nt').textContent.trim()),
      procs: r.querySelectorAll('tr.pr').length,
      note: r.querySelector('tr.note')?.textContent.trim(),
      heads: [...r.querySelectorAll('table.procs thead th')].map((th) => th.textContent.trim()),
      lists: [...r.querySelectorAll('.plist')].map((l) => [l.querySelector('h3').textContent.trim(), [...l.querySelectorAll('tbody tr')].map((tr) => tr.querySelector('.nt').textContent.trim())]),
      egress: [...r.querySelectorAll('.plist[data-dir="out"] tbody tr')].filter((tr) => tr.querySelector('.tag')).map((tr) => tr.querySelector('.nt').textContent.trim()),
      errs: [...r.querySelectorAll('.plist[data-dir="in"] tbody tr')].map((tr) => tr.children[2].textContent.trim()),
      bars: [...r.querySelectorAll('.plist[data-dir="out"] .pbar > i')].map((i) => i.style.width),
    }));
    await page.waitForFunction(() => !!window.rt.shadowRoot.querySelector('bx-limits[view="section"][tile="apps/shop"]')?.shadowRoot?.querySelector('.kind'));
    st.limits = await R(page, (r) => r.querySelector('bx-limits').shadowRoot.textContent.includes('memory'));
    assert.deepEqual(st.order, ['bar', 'charts-s', 'procs', 'peers-s', 'last'], 'the bar, the charts, the processes, the peers, the limits');
    assert.deepEqual(st.ranges, [['1h', 'true'], ['24h', 'false'], ['30d', 'false']]);
    assert.deepEqual(st.units, [['per second', 'true'], ['per minute', 'false'], ['per hour', 'false']], '13/s: per second');
    assert.deepEqual(st.facts, ['Running since 17:42', '3 restarts', 'last request just now', '1 wake-up in range']);
    assert.deepEqual(st.charts, [['cpu', 'CPU', 'runtime:apps/shop', 'avg,max'], ['mem', 'Memory', 'runtime:apps/shop', 'avg,max'], ['req', 'Requests', 'runtime:apps/shop', 'ok,errors'],
      ['dur', 'Duration', 'runtime:apps/shop', 'avg'], ['io', 'I/O', 'runtime:apps/shop', 'read,write'], ['net', 'Network', 'runtime:apps/shop', 'sent,received'], ['procs', 'Processes', 'runtime:apps/shop', 'max']]);
    assert.deepEqual(st.bands, ['active']);
    assert.deepEqual(st.marks, [['stop', 'stopped for a deploy'], ['start', 'restarted by a deploy'], ['wake', 'woke by a request from CRM']], 'the peers\' name for apps/crm');
    assert.deepEqual(st.sandboxes, ['backend', 'backend', 'backend', 'shell', 'Fix the cart total', "another person's terminal", "another person's agent session", 'build-cache']);
    assert.equal(st.procs, FX['procs-admin'].sandboxes.reduce((n, s) => n + s.procs.length, 0));
    assert.equal(st.note, 'its processes run inside a VM and are not listed', "the server's note, as given");
    assert.deepEqual(st.heads, ['Name', 'PID', 'Cores', 'Memory', 'Threads', 'FDs', 'Uptime', 'Actions']);
    assert.deepEqual(st.lists, [
      ['Calls this tile', ['People', 'CRM', 'Agents', 'Mail', "a tile you can't see", 'Cron', 'Bus', 'Reports', 'xbind']],
      ['This tile calls', ['Orders DB', 'Internet', 'Mail', "a tile you can't see", 'Vault proxy', 'All others']],
    ]);
    assert.deepEqual(st.egress, ['Internet', 'Vault proxy']);
    assert.deepEqual(st.errs, ['31', '140', '', '2', '', '', '1', '', ''], 'errors only when there are some');
    assert.equal(parseFloat(st.bars[0]), 100);
    assert.equal(parseFloat(st.bars[1]), Number(((1830 / 51200) * 100).toFixed(1)));
    assert.ok(st.limits, 'the limits section, as the tile\'s settings have it');
    // the denied line and the failure lines are not there
    assert.equal(await R(page, (r) => r.querySelectorAll('.denied, .fail').length), 0);
    // a null is an em dash, never 0: convert's fds, sqlite-backup's cpu
    const cells = await R(page, (r) => Object.fromEntries([13, 15].map((pid) => [pid, [...r.querySelector(`tr[data-sb="sb-b1"] ~ tr.pr[data-pid="${pid}"]`).children].map((td) => td.textContent.trim())])));
    assert.equal(cells[13][5], '—', 'fds unknown');
    assert.equal(cells[15][2], '—', 'cpu unknown (one reading)');
    // a withheld command line: only the name, in plain text; a backend's in mono with the whole of it in the title
    const cmd = await R(page, (r) => ({
      mine: r.querySelector('tr.pr[data-pid="2"] .nt').getAttribute('title'), mono: r.querySelector('tr.pr[data-pid="2"] .nt').classList.contains('mono'),
      other: [...r.querySelectorAll('tr.pr')].filter((tr) => tr.dataset.key.startsWith('sb-t2')).map((tr) => [tr.querySelector('.nt').textContent.trim(), tr.querySelector('.nt').classList.contains('mono')]),
    }));
    assert.equal(cmd.mine, FX['procs-admin'].sandboxes[0].procs[1].cmd);
    assert.ok(cmd.mono);
    assert.deepEqual(cmd.other, [['bash', false], ['vim', false], ['psql', false]]);
    await shot(page, 'runtime-1600-dark');
    assert.deepEqual(problems, []);
  } finally { await ctx.close(); }
});

test('one cursor: hovering a chart puts it on every chart, each heading saying that time\'s values', { skip }, async () => {
  const { ctx, page, problems } = await open(1600);
  try {
    await mount(page);
    const box = await page.evaluate(() => { const p = window.rt.shadowRoot.querySelector('bx-chart[data-chart="cpu"]').shadowRoot.querySelector('.plot').getBoundingClientRect(); return { x: p.x, y: p.y, w: p.width, h: p.height }; });
    const i = 120, n = 360;
    await page.mouse.move(box.x + ((i + 0.5) / n) * box.w, box.y + box.h / 2);
    await page.waitForFunction(() => [...window.rt.shadowRoot.querySelectorAll('bx-chart')].every((c) => c.hasAttribute('data-cursor')));
    const got = await R(page, (r) => [...r.querySelectorAll('bx-chart')].map((c) => [c.dataset.chart, c.cursor, [...c.shadowRoot.querySelectorAll('.head .v')].map((v) => v.textContent)]));
    const h = FX['hist-1h'];
    const want = chartsOf(h, 'per-s').map((c) => [c.id, h.t0 + i * 10, c.series.map((s) => formatValue(s.unit, s.values[i]))]);
    assert.deepEqual(got, want);
    const tips = await R(page, (r) => [...r.querySelectorAll('bx-chart')].map((c) => !c.shadowRoot.querySelector('.tip').hidden));
    assert.deepEqual(tips, [true, false, false, false, false, false, false], 'the tooltip on the chart under the pointer only');
    await shot(page, 'runtime-cursor-dark');
    // a refresh keeps it: the same chart elements, the cursor where it was
    const marked = await R(page, (r) => { r.querySelectorAll('bx-chart').forEach((c) => { c.__mark = 1; }); return true; });
    assert.ok(marked);
    await page.evaluate(() => { window.rt.testApi().refresh('hist'); });
    await page.waitForFunction(() => window.calls.filter((c) => c.path === '/api/xbin/tiles/runtime').length >= 2);
    await page.waitForFunction(() => !window.rt.shadowRoot.querySelector('.bar.bx-working'));
    const kept = await R(page, (r) => [...r.querySelectorAll('bx-chart')].map((c) => [c.__mark === 1, c.cursor]));
    assert.ok(kept.every(([same, t]) => same && t === h.t0 + i * 10), JSON.stringify(kept));
    await page.mouse.move(box.x + box.w / 2, box.y - 60);
    await page.waitForFunction(() => [...window.rt.shadowRoot.querySelectorAll('bx-chart')].every((c) => !c.hasAttribute('data-cursor')));
    assert.deepEqual(problems, []);
  } finally { await ctx.close(); }
});

test('the range refetches and redraws the same charts; the unit is preselected per range, and a pick is sent for the pref', { skip }, async () => {
  const { ctx, page, problems } = await open(1600);
  try {
    await mount(page);
    await R(page, (r) => { r.querySelectorAll('bx-chart').forEach((c) => { c.__mark = 1; }); });
    const pressed = () => R(page, (r) => [...r.querySelectorAll('.bar .seg')].map((s) => s.querySelector('[aria-pressed="true"]').dataset.v));
    const pick = async (v) => {
      await page.evaluate((v) => window.rt.shadowRoot.querySelector(`.bar .seg button[data-v="${v}"]`).click(), v);
      await page.waitForFunction((v) => window.rt.testApi().range === v || window.rt.testApi().unit === v, v);
    };
    for (const [range, unit] of [['24h', 'per-h'], ['30d', 'per-min']]) {
      await pick(range);
      await page.waitForFunction((r) => window.rt.shadowRoot.querySelector('bx-chart').step === { '24h': 300, '30d': 7200 }[r], range);
      assert.deepEqual(await pressed(), [range, unit], `${range}: the average nearest 10 ${unit}`);
      assert.equal(unitFor(FX[`hist-${range}`]), unit);
      const ch = await R(page, (r) => [...r.querySelectorAll('bx-chart')].map((c) => [c.__mark === 1, c.t0, c.step, c.series[0].values.length]));
      const h = FX[`hist-${range}`];
      assert.ok(ch.every(([same, t0, step, n]) => same && t0 === h.t0 && step === h.step && n === h.n), `the same charts, redrawn (${JSON.stringify(ch[0])})`);
      const calls = await page.evaluate((r) => window.calls.filter((c) => c.q.range === r).map((c) => c.path), range);
      assert.deepEqual(calls.sort(), ['/api/xbin/tiles/runtime', '/api/xbin/tiles/runtime/peers'], `${range}: the history and the peers asked again`);
    }
    // the requests chart's series in the unit: per minute on the month
    const req = await R(page, (r) => r.querySelector('bx-chart[data-chart="req"]').series.map((s) => s.unit));
    assert.deepEqual(req, ['per-min', 'per-min']);
    assert.deepEqual(await page.evaluate(() => window.prefs), [{ range: '24h' }, { range: '30d' }], 'a range pick is the pref\'s, the unit left to the rule');
    await pick('per-h');
    assert.deepEqual(await pressed(), ['30d', 'per-h']);
    assert.deepEqual(await R(page, (r) => r.querySelector('bx-chart[data-chart="req"]').series.map((s) => s.unit)), ['per-h', 'per-h']);
    assert.deepEqual((await page.evaluate(() => window.prefs)).at(-1), { unit: 'per-h', range: '30d' });
    // the pref, given back: its range and unit at once
    await mount(page, { pref: { range: '24h', unit: 'per-s' } });
    assert.deepEqual(await pressed(), ['24h', 'per-s']);
    assert.equal(await page.evaluate(() => window.calls.find((c) => c.path === '/api/xbin/tiles/runtime').q.range), '24h');
    assert.deepEqual(problems, []);
  } finally { await ctx.close(); }
});

test('a person\'s answer: no action in the DOM, the others counted', { skip }, async () => {
  const { ctx, page, problems } = await open(1600);
  try {
    await mount(page, { procs: 'user' });
    const st = await R(page, (r) => ({
      acts: r.querySelectorAll('button.act, td.acts, tr.ask').length, heads: [...r.querySelectorAll('table.procs thead th')].map((th) => th.textContent.trim()),
      others: r.querySelector('tr.others')?.textContent.trim(), sbs: r.querySelectorAll('tr.sb').length,
    }));
    assert.deepEqual(st, { acts: 0, heads: ['Name', 'PID', 'Cores', 'Memory', 'Threads', 'FDs', 'Uptime'], others: "3 other people's sandboxes aren't listed", sbs: 4 });
    assert.doesNotMatch(await R(page, (r) => r.querySelector('table.procs').innerHTML), /\b(End|Kill|Restart|Stop)\b<\/button>/);
    assert.deepEqual(problems, []);
  } finally { await ctx.close(); }
});

test('an admin\'s End asks in place, posts exactly, then offers Kill; a refused one says the server\'s words in its row', { skip }, async () => {
  const { ctx, page, problems } = await open(1600);
  try {
    await mount(page);
    const node = FX['procs-admin'].sandboxes[0].procs[1]; // node, pid 2 of the main backend
    const row = (pid) => `tr.pr[data-key^="sb-b1:${pid}:"]`;
    assert.equal(await R(page, (r, s) => r.querySelector(s).querySelector('.act').textContent.trim(), row(2)), 'End');
    assert.equal(await R(page, (r) => r.querySelector('tr.pr[data-pid="1"] .act')), null, "the sandbox's first process: no End (its stop is the backend's)");
    await page.evaluate((s) => window.rt.shadowRoot.querySelector(s).querySelector('.act').click(), row(2));
    await page.waitForFunction(() => window.rt.shadowRoot.querySelector('tr.ask'));
    const asked = await R(page, (r) => { const a = r.querySelector('tr.ask'); return { text: a.querySelector('.askw > span').textContent, after: a.previousElementSibling.dataset.pid, buttons: [...a.querySelectorAll('button')].map((b) => b.textContent.trim()), focus: r.activeElement?.textContent.trim(), modal: !!r.querySelector('dialog, [role="dialog"]') }; });
    assert.deepEqual(asked, { text: 'End node (pid 2)? It gets TERM and may save its work.', after: '2', buttons: ['End', 'Cancel'], focus: 'End', modal: false });
    await shot(page, 'runtime-ask-dark');
    await shotEl(page, 'section.procs', 'runtime-tree-ask-dark');
    // a refresh meanwhile leaves the question open
    await page.evaluate(() => { window.rt.testApi().refresh('procs'); });
    await page.waitForFunction(() => window.calls.filter((c) => c.path === '/api/xbin/tiles/runtime/procs').length >= 2 && !window.rt.testApi().parts.procs.failed);
    assert.equal(await R(page, (r) => r.querySelector('tr.ask .askw > span')?.textContent), 'End node (pid 2)? It gets TERM and may save its work.');
    await page.keyboard.press('Enter');
    await page.waitForFunction(() => window.calls.some((c) => c.path === '/api/xbin/tiles/runtime/kill'));
    const posted = await page.evaluate(() => window.calls.filter((c) => c.path === '/api/xbin/tiles/runtime/kill').map((c) => [c.method, c.body]));
    assert.deepEqual(posted, [['POST', { tile: 'apps/shop', sandbox: 'sb-b1', pid: node.hostPid, start: node.start, signal: 'TERM' }]], "the host's pid, the listing's start");
    await page.waitForFunction((s) => window.rt.shadowRoot.querySelector(s)?.querySelector('.sent'), row(2));
    const after = await R(page, (r, s) => ({ sent: r.querySelector(s).querySelector('.sent').textContent.trim(), acts: [...r.querySelector(s).querySelectorAll('.act')].map((b) => b.textContent.trim()), ask: !!r.querySelector('tr.ask') }), row(2));
    assert.deepEqual(after, { sent: 'TERM sent', acts: ['Kill'], ask: false });
    assert.ok(await page.evaluate(() => { const i = window.calls.findIndex((c) => c.path === '/api/xbin/tiles/runtime/kill'); return window.calls.slice(i + 1).some((c) => c.path === '/api/xbin/tiles/runtime/procs'); }), 'the list read again after');
    // Kill, refused: the server's words in the row
    await page.evaluate(() => { window.S.kill = { '*': { status: 409, refusal: 'moved', error: 'that process is not in this sandbox any more' } }; });
    await page.evaluate((s) => window.rt.shadowRoot.querySelector(s).querySelector('.act').click(), row(2));
    await page.waitForFunction(() => window.rt.shadowRoot.querySelector('tr.ask button.go'));
    assert.equal(await R(page, (r) => r.querySelector('tr.ask .askw > span').textContent), 'Kill node (pid 2)? It gets KILL and stops at once, saving nothing.');
    await page.evaluate(() => window.rt.shadowRoot.querySelector('tr.ask button.go').click());
    await page.waitForFunction(() => window.rt.shadowRoot.querySelector('tr.ask [role="alert"]'));
    const refused = await R(page, (r) => ({ words: r.querySelector('tr.ask [role="alert"]').textContent.trim(), at: r.querySelector('tr.ask').previousElementSibling.dataset.pid }));
    assert.deepEqual(refused, { words: 'Not done: that process is not in this sandbox any more.', at: '2' });
    const kills = await page.evaluate(() => window.calls.filter((c) => c.path === '/api/xbin/tiles/runtime/kill').map((c) => c.body.signal));
    assert.deepEqual(kills, ['TERM', 'KILL']);
    await shotEl(page, 'section.procs', 'runtime-tree-refused-dark');
    await page.evaluate(() => window.rt.shadowRoot.querySelector('tr.ask button.close').click());
    // Shift on End asks Kill at once; Escape cancels, the keyboard back on the row
    await page.evaluate(() => { window.S.kill = null; });
    await page.locator('bx-tile-runtime').evaluate((el) => el.shadowRoot.querySelector('tr.pr[data-key^="sb-b1:9:"] .act').dispatchEvent(new MouseEvent('click', { bubbles: true, shiftKey: true })));
    await page.waitForFunction(() => window.rt.shadowRoot.querySelector('tr.ask'));
    assert.match(await R(page, (r) => r.querySelector('tr.ask .askw > span').textContent), /^Kill node \(pid 9\)\? It gets KILL/);
    await page.keyboard.press('Escape');
    await page.waitForFunction(() => !window.rt.shadowRoot.querySelector('tr.ask'));
    // a sandbox without a cgroup of its own: the refusal's words, and the stop it offers, asked in place
    const npm = FX['procs-admin'].sandboxes.find((x) => x.id === 'sb-t1').procs.find((x) => x.name === 'npm');
    const offer = { sandbox: 'sb-t1', pid: 40007, start: 881213 };
    await page.evaluate((a) => { window.S.kill = { [a.pid]: { status: 409, refusal: 'no-leaf', error: "this sandbox has no cgroup of its own, so xbind can't be sure a process is its: end the sandbox instead (its first process)", stop: a.offer } }; window.S.stops = [a.offer.pid]; }, { pid: npm.hostPid, offer });
    await page.evaluate(() => window.rt.shadowRoot.querySelector('tr.pr[data-key^="sb-t1:31:"] .act').click());
    await page.waitForFunction(() => window.rt.shadowRoot.querySelector('tr.ask button.go'));
    await page.evaluate(() => window.rt.shadowRoot.querySelector('tr.ask button.go').click());
    await page.waitForFunction(() => window.rt.shadowRoot.querySelector('tr.ask button.go.instead'));
    const off = await R(page, (r) => { const a = r.querySelector('tr.ask'); return { at: a.previousElementSibling.dataset.pid, words: [...a.querySelectorAll('.askw > span')].map((x) => x.textContent.trim()), buttons: [...a.querySelectorAll('button')].map((b) => b.textContent.trim()), focus: r.activeElement?.textContent.trim() }; });
    assert.deepEqual(off, { at: '31', words: ["Not done: this sandbox has no cgroup of its own, so xbind can't be sure a process is its: end the sandbox instead (its first process).", "End shell instead? The terminal's session ends, and every process in it."], buttons: ['End it', 'Cancel'], focus: 'End it' });
    await shotEl(page, 'section.procs', 'runtime-tree-offer-dark');
    await page.evaluate(() => window.rt.shadowRoot.querySelector('tr.ask button.go.instead').click());
    await page.waitForFunction(() => !window.rt.shadowRoot.querySelector('tr.ask'));
    const ends = await page.evaluate(() => window.calls.filter((c) => c.path === '/api/xbin/tiles/runtime/kill').slice(-2).map((c) => c.body));
    assert.deepEqual(ends, [{ tile: 'apps/shop', sandbox: 'sb-t1', pid: npm.hostPid, start: npm.start, signal: 'TERM' }, { tile: 'apps/shop', ...offer, signal: 'TERM' }], 'the End, then the stop it offered');
    assert.equal(await R(page, (r) => r.querySelector('tr.pr[data-key^="sb-t1:31:"] .sent')), null, 'a stop marks no process as signalled');
    // a person's partition of the backend takes stop only
    assert.deepEqual(await R(page, (r) => [...r.querySelector('tr.sb[data-sb="sb-b3"]').querySelectorAll('.act')].map((b) => b.textContent.trim())), ['Stop']);
    // a backend: Restart, asked, posted with its deployment
    await page.evaluate(() => [...window.rt.shadowRoot.querySelector('tr.sb[data-sb="sb-b2"]').querySelectorAll('.act')].find((b) => b.textContent.trim() === 'Restart').click());
    await page.waitForFunction(() => window.rt.shadowRoot.querySelector('tr.ask'));
    assert.equal(await R(page, (r) => r.querySelector('tr.ask .askw > span').textContent), 'Restart the dev backend? It stops, then starts again; requests wait for it meanwhile.');
    await page.evaluate(() => window.rt.shadowRoot.querySelector('tr.ask button.go').click());
    await page.waitForFunction(() => window.calls.some((c) => c.path === '/api/xbin/tiles/runtime/backend'));
    assert.deepEqual(await page.evaluate(() => window.calls.find((c) => c.path === '/api/xbin/tiles/runtime/backend').body), { tile: 'apps/shop', deployment: 'dev', action: 'restart' });
    assert.deepEqual(problems, []);
  } finally { await ctx.close(); }
});

test('a 403 on the history: one line, nothing else', { skip }, async () => {
  const { ctx, page, problems } = await open(1600);
  try {
    await mount(page, { deny: true });
    const st = await R(page, (r) => ({ text: r.querySelector('.root').textContent.trim(), kids: r.querySelector('.root').children.length }));
    assert.deepEqual(st, { text: DENIED, kids: 1 });
    await page.evaluate(() => window.rt.updateComplete); // nothing else is asked once it is refused: the other parts wait on the first answer
    assert.deepEqual(await page.evaluate(() => window.calls.map((c) => c.path)), ['/api/xbin/tiles/runtime']);
    await shot(page, 'runtime-403-dark');
    assert.deepEqual(problems, []);
  } finally { await ctx.close(); }
});

test('a failed part says which and offers Retry; the others stay', { skip }, async () => {
  const { ctx, page, problems } = await open(1600);
  try {
    await mount(page, { fail: { peers: { status: 500, error: 'the edge table is busy' } } });
    const st = await R(page, (r) => ({ fail: [...r.querySelectorAll('.fail')].map((f) => [f.dataset.part, f.textContent.replace(/\s+/g, ' ').trim()]), charts: r.querySelectorAll('bx-chart').length, procs: r.querySelectorAll('tr.pr').length, lists: r.querySelectorAll('.plist').length }));
    assert.deepEqual(st, { fail: [['peers', "The peers didn't load: the edge table is busy. Retry"]], charts: 7, procs: PROCS, lists: 0 });
    await shotEl(page, 'section.peers-s', 'runtime-failed-part-dark');
    await page.evaluate(() => { window.S.fail = null; window.rt.shadowRoot.querySelector('.fail[data-part="peers"] button.retry').click(); });
    await page.waitForFunction(() => window.rt.shadowRoot.querySelectorAll('.plist').length === 2);
    assert.equal(await R(page, (r) => r.querySelectorAll('.fail').length), 0);
    // the history failing leaves the processes and the peers
    await mount(page, { fail: { hist: { status: 404, error: '' } } });
    const h = await R(page, (r) => ({ fail: [...r.querySelectorAll('.fail')].map((f) => f.textContent.replace(/\s+/g, ' ').trim()), charts: r.querySelectorAll('bx-chart').length, procs: r.querySelectorAll('tr.pr').length, lists: r.querySelectorAll('.plist').length }));
    assert.deepEqual(h, { fail: ["The charts didn't load: xbind answered 404 (not found). Retry"], charts: 0, procs: PROCS, lists: 2 });
    assert.deepEqual(problems, []);
  } finally { await ctx.close(); }
});

test('loading: the grey shape of the parts, never a spinner', { skip }, async () => {
  const { ctx, page, problems } = await open(1600);
  try {
    // every part's answer is held back, so each grey shape is what is there when it is counted (holding only the
    // history let the processes and the peers answer first on a busy machine: their grey rows were gone, 0 and 0)
    await page.evaluate(() => {
      window.release = null;
      const held = new Promise((r) => { window.release = r; });
      window.mount({ hold: { '/api/xbin/tiles/runtime': held, '/api/xbin/tiles/runtime/procs': held, '/api/xbin/tiles/runtime/peers': held } });
    });
    await page.waitForFunction(() => window.rt?.shadowRoot?.querySelector('.charts'));
    const g = await R(page, (r) => ({ charts: r.querySelectorAll('.charts .gchart').length, procs: r.querySelectorAll('section.procs .grow').length, peers: r.querySelectorAll('section.peers-s .grow').length, spinner: !!r.querySelector('[role="progressbar"], .spinner') }));
    assert.deepEqual(g, { charts: 7, procs: 5, peers: 8, spinner: false });
    await page.evaluate(() => window.release());
    await page.waitForFunction(() => window.rt.shadowRoot.querySelectorAll('bx-chart').length === 7);
    // …and each part's grey shape gives way to what it loaded
    await page.waitForFunction(() => { const r = window.rt.shadowRoot; return !r.querySelector('section.procs .grow') && !r.querySelector('section.peers-s .grow') && !r.querySelector('.charts .gchart'); });
    assert.deepEqual(problems, []);
  } finally { await ctx.close(); }
});

for (const scheme of ['dark', 'light']) {
  test(`1600 px and 390 px, ${scheme}: two columns of charts, then one at 96 px; no page-wide scroll`, { skip }, async () => {
    for (const width of [1600, 390]) {
      const { ctx, page, problems } = await open(width, scheme, width < 500 ? 844 : 1000);
      try {
        await mount(page);
        const st = await R(page, (r) => {
          const cs = [...r.querySelectorAll('bx-chart')].map((c) => c.getBoundingClientRect());
          const plot = r.querySelector('bx-chart').shadowRoot.querySelector('.plot').getBoundingClientRect();
          const wide = [...r.querySelectorAll('table.procs .wide')].filter((e) => e.getBoundingClientRect().width > 0).length;
          const lists = [...r.querySelectorAll('.plist')].map((l) => l.getBoundingClientRect());
          return { tops: cs.slice(0, 2).map((b) => Math.round(b.top)), plotH: Math.round(plot.height), wide, sideBySide: lists.length === 2 && Math.round(lists[0].top) === Math.round(lists[1].top),
            bg: getComputedStyle(window.rt).backgroundColor, overflow: document.documentElement.scrollWidth - document.documentElement.clientWidth, hostOver: window.rt.scrollWidth - window.rt.clientWidth };
        });
        if (width === 1600) {
          assert.equal(st.tops[0], st.tops[1], 'CPU and Memory side by side');
          assert.equal(st.plotH, 125, 'the plot 120 px and the axis strip');
          assert.ok(st.wide > 0, 'threads and uptime shown');
          assert.ok(st.sideBySide, 'the peers lists side by side');
        } else {
          assert.ok(st.tops[1] > st.tops[0], 'one column');
          assert.equal(st.plotH, 101, 'the plot 96 px and the axis strip');
          assert.equal(st.wide, 0, 'threads and uptime dropped');
          assert.ok(!st.sideBySide, 'the peers lists stacked');
        }
        assert.equal(st.overflow, 0, 'no horizontal scroll of the page');
        assert.equal(st.hostOver, 0, 'nor of the tab: a wide process table scrolls in its own box');
        if (width < 500) { // the tab in the window's phone sheet: 350 px beside the tool strip
          assert.deepEqual(await at350(page), [350, 0, 0], 'at 350 px the tab scrolls no sideways either, and the table fits: a host backend\'s seven-digit pids, its Restart and Stop');
          await page.evaluate(() => { document.getElementById('box').style.paddingLeft = ''; });
        }
        if (scheme === 'dark') assert.equal(st.bg, 'rgb(31, 32, 40)', 'Night');
        else assert.notEqual(st.bg, 'rgb(31, 32, 40)', 'Day, not Night');
        await shot(page, `runtime-${width}-${scheme}`);
        if (width === 1600) await shotEl(page, 'section.peers-s', `runtime-peers-${scheme}`);
        if (SHOTS) { // the whole tab: the element as tall as what it holds
          await page.evaluate(() => { document.getElementById('box').style.height = 'auto'; window.rt.style.overflow = 'visible'; });
          await page.screenshot({ path: join(SHOTS, `runtime-${width}-${scheme}-whole.png`), fullPage: true });
        }
        assert.deepEqual(problems, []);
      } finally { await ctx.close(); }
    }
  });
}

// The order a busy machine gave once (a check run of 2026-12-21: [350, 28, 0]): the box narrowed, two of the page's
// frame callbacks ran, and only then came the frame in which the charts re-fit, so it was measured with each chart
// still drawn 366 px wide (its fit at 390 px, 12 px in): its plot's SVG and its last time label 28 px past the tab.
// Forced here: the charts' resize deliveries held until two frame callbacks have run.
test('at 350 px the tab is measured once its charts re-fit, however late the frame that re-fits them', { skip }, async () => {
  const { ctx, page, problems } = await open(390, 'dark', 844);
  try {
    await mount(page);
    await page.evaluate(() => { window.S.refit = new Promise((r) => { window.refitNow = r; }); });
    const at = at350(page);
    await page.waitForFunction(() => document.getElementById('box').style.paddingLeft === '40px');
    await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)))); // (the fake clock's two timers on purpose: the old wait's time)
    await page.evaluate(() => window.refitNow());
    assert.deepEqual(await at, [350, 0, 0], 'the tab scrolls no sideways once its charts have their new width');
    assert.deepEqual(problems, []);
  } finally { await ctx.close(); }
});
