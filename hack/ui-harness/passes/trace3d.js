// hack/ui-harness/passes/trace3d.js — the debugger's creative views (D355):
// the context volume, the influence map and the state path, mounted on
// synth() with a stand-in ViewApi in the lab page (fixtures/trace3d.html,
// served at a URL of the instance so its modules come from this xbind's
// /vendor/trace/…). What it pins:
//   - the budgets: the 3D code ≤ 300 KB gzipped as served, ≤ 400 ms to
//     each view's first frame on a 5,000-call trajectory; nothing of it
//     loads until a view is opened;
//   - picking: a click selects the part or call under it (3D and 2D), and
//     the selection follows across the views;
//   - the keyboard paths, the visible focus, reduced motion and no WebGL2
//     (the 2D fallbacks become the default), the frame loop stopping when
//     nothing moves, the loss and restore of the GL context;
//   - the truth notes for an event-log-only and a connector trajectory;
//   - a screenshot set (TRACE3D_SHOTS=all: every view on each planted
//     scenario, at 2560×1440 ×1.5 and 1440×900, both themes; copied to
//     TRACE3D_KEEP when it is set).
// Two parts (HARNESS_PART; unset: both, as by hand): [budget] — the lazy
// load, the bytes and the first frames — and [views], the rest. --all runs
// [budget] alone (needs.js alone): a first frame timed beside 31 other
// instances is theirs, not the view's.
// Its own Chromium runs ANGLE on SwiftShader directly: headless Chromium's
// default (ANGLE on Vulkan on SwiftShader) loses the first WebGL context of
// a page about 150 ms in and gives it back a second later — the views
// survive that (the restore is checked here on purpose), but a budget
// measured through it would be the driver's.
const path = require('path');
const zlib = require('zlib');
const { launch, URL, OUT, fs, log, checker } = require('../lib');

const LAB = fs.readFileSync(path.join(__dirname, '..', 'fixtures', 'trace3d.html'), 'utf8');
const WEB = path.join(__dirname, '..', '..', '..', 'web', 'trace');
const BUDGET = { gzip: 300 * 1024, firstFrame: 400 };
const PART = process.env.HARNESS_PART || ''; // budget | views (unset: both, as by hand)

async function open(browser, q, o = {}) {
  const ctx = await browser.newContext({ viewport: o.viewport || { width: 1440, height: 900 }, deviceScaleFactor: o.scale || 1,
    colorScheme: o.theme || 'dark', reducedMotion: o.reduced ? 'reduce' : 'no-preference' });
  if (o.noGl) await ctx.addInitScript(() => { const g = HTMLCanvasElement.prototype.getContext; HTMLCanvasElement.prototype.getContext = function (t, a) { return t === 'webgl2' ? null : g.call(this, t, a); }; });
  await ctx.route(`${URL}/__trace3d/lab.html*`, (r) => r.fulfill({ status: 200, contentType: 'text/html; charset=utf-8', body: LAB }));
  const p = await ctx.newPage();
  const errors = [];
  p.on('pageerror', (e) => errors.push(e.message));
  await p.goto(`${URL}/__trace3d/lab.html?${q}`);
  await p.waitForFunction(() => document.body.dataset.ready === '1', null, { timeout: 60000 });
  return { ctx, p, errors };
}
/** Wait until a view has drawn and read what it reads. */
const ready = (p, id) => p.waitForFunction((v) => {
  const s = window.lab.handles.get(v).testApi().stats();
  return s.firstFrame != null && (v === 'volume' ? s.refined != null : s.ready);
}, id, { timeout: 90000, polling: 100 });
const stats = (p, id) => p.evaluate((v) => window.lab.handles.get(v).testApi().stats(), id);
const sel = (p) => p.evaluate(() => window.lab.api.selection());
const settle = (p) => p.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
async function stagePoint(p, id, xy) {
  const box = await p.locator(`.t3-${id} .t3-stage`).boundingBox();
  return [box.x + xy[0], box.y + xy[1]];
}

async function trace3d() {
  const { check, skip, done } = checker('trace3d');
  const browser = await launch({ args: ['--use-angle=swiftshader'] });
  try {
    // ---- WebGL2 here? ------------------------------------------------------------------
    let L = await open(browser, 'view=none');
    const gl2 = await L.p.evaluate(() => !!document.createElement('canvas').getContext('webgl2'));
    if (!gl2) skip('this Chromium has no WebGL2: the 3D drawings are not exercised, only the 2D fallbacks and the pure parts');
    // [budget] — what is weighed and timed — runs alone in --all (needs.js alone); [views] the rest; unset: both
    if (PART !== 'views') {
      // ---- lazy: the debugger's 3D code loads only with a view -----------------------------
      const res = await L.p.evaluate(() => performance.getEntriesByType('resource').map((e) => new globalThis.URL(e.name).pathname));
      check(res.includes('/vendor/trace/views3d/index.js'), 'the lab read the ViewDefs (views3d/index.js)');
      const early = res.filter((r) => r.startsWith('/vendor/trace/gl/') || (r.startsWith('/vendor/trace/views3d/') && !r.endsWith('/index.js')));
      check(!early.length, `no view or renderer module loads until a view is opened (${early.join(', ') || 'none'})`);
      // ---- the budget: bytes ------------------------------------------------------------------
      let gz = 0, raw = 0, files = 0;
      for (const dir of ['gl', 'views3d']) for (const f of fs.readdirSync(path.join(WEB, dir))) {
        const r = await L.ctx.request.get(`${URL}/vendor/trace/${dir}/${f}`);
        if (!r.ok()) { check(false, `/vendor/trace/${dir}/${f} is served (${r.status()})`); continue; }
        const b = await r.body();
        raw += b.length; gz += zlib.gzipSync(b, { level: 5 }).length; files++;
      }
      check(gz <= BUDGET.gzip, `the 3D code is ${(gz / 1024).toFixed(1)} KB gzipped at xbind's level (${(raw / 1024).toFixed(1)} KB raw, ${files} files) ≤ 300 KB`);
      await L.ctx.close();

      // ---- the budget: time to the first frame on 5,000 calls -------------------------------
      for (const id of ['volume', 'state', 'influence']) {
        L = await open(browser, `view=${id}&calls=5000&seed=7`);
        await L.p.waitForFunction((v) => window.lab.handles.get(v).testApi().stats().firstFrame != null, id, { timeout: 60000, polling: 50 });
        const s = await stats(L.p, id);
        const load = await L.p.evaluate((v) => window.lab.mounted[v].loadMs, id);
        const total = load + s.firstFrame;
        check(total <= BUDGET.firstFrame, `${id}: first frame ${Math.round(total)} ms after it was opened (module ${Math.round(load)} ms + ${Math.round(s.firstFrame)} ms), drawn ${s.mode}, on 5,000 calls ≤ 400 ms`);
        if (id === 'volume') {
          await ready(L.p, id);
          const r = await stats(L.p, id);
          log(`trace3d: the volume read ${r.loaded} requests of 5,000 calls in ${Math.round(r.refined)} ms (${r.ribbons} ribbons)`);
          const truth = await L.p.locator('.t3-volume .t3-truth').textContent();
          check(/Requests of \d+ of \d+ calls are read/.test(truth), `the volume says it reads a sample of a long lane (${truth.slice(0, 90)})`);
        }
        check(!L.errors.length, `${id}: no page errors (${L.errors.join(' | ')})`);
        await L.ctx.close();
      }

    } else await L.ctx.close();
    if (PART !== 'budget') {
      // ---- picking and the keyboard, 3D ------------------------------------------------------
      L = await open(browser, 'view=all&calls=200');
      const { p } = L;
      for (const id of ['volume', 'state', 'influence']) await ready(p, id);
      const planted = await p.evaluate(() => window.lab.planted);
      const cc = planted.find((x) => x.scenario === 'cacheCollapse');
      if (gl2) {
        check((await stats(p, 'volume')).mode === '3d' && (await stats(p, 'state')).mode === 'rec', `with WebGL2 and motion the volume opens in 3D and the state view on its recurrence plot, where a loop is found (${(await stats(p, 'state')).mode})`);
        // the projected path is one press away: the 3D checks below are of it
        await p.locator('.t3-state button[data-mode="3d"]').click();
        await p.waitForFunction(() => window.lab.handles.get('state').testApi().stats().mode === '3d', null, { timeout: 5000, polling: 50 });
        await ready(p, 'state');
        await settle(p);
        // the frame loop stops when nothing moves: once the frame the last data asked for is drawn, no other comes
        await p.waitForFunction(() => !window.lab.handles.get('volume').testApi().stats().gl.running, null, { timeout: 5000, polling: 50 });
        const f1 = (await stats(p, 'volume')).gl.frames;
        await p.waitForTimeout(600);
        const g = (await stats(p, 'volume')).gl;
        check(g.frames === f1 && !g.running, `the volume's frame loop stops when nothing moves (${f1} → ${g.frames} frames, running ${g.running})`);
        // a click selects the part under it
        const pp = await p.evaluate((n) => window.lab.handles.get('volume').testApi().partPoint(n), cc.call);
        await p.mouse.click(...(await stagePoint(p, 'volume', pp.at)));
        await settle(p);
        check(await sel(p) === `part:${pp.h}`, `3D volume: a click on call ${cc.call}'s biggest part selects it (${await sel(p)})`);
        const vs = await stats(p, 'volume');
        check(vs.part === pp.h, 'the volume marks the selected part');
        // the selection follows across the views
        await p.evaluate((n) => window.lab.api.select(`call:${n}`), cc.call);
        await settle(p);
        const ss = await stats(p, 'state');
        const want = await p.evaluate((n) => window.lab.handles.get('state').testApi().itemOf(n), cc.call);
        check(ss.sel === want, `the state path follows a selected call (item ${ss.sel}, want ${want})`);
        // state 3D: a click on a call's point selects it (one standing apart: a loop's points lie on one another by design)
        const lone = await p.evaluate(() => {
          const t = window.lab.handles.get('state').testApi();
          const N = t.stats().N, pts = [];
          for (let k = 0; k < N; k++) pts.push(t.pointOf(k));
          let best = -1, gap = 0;
          for (let k = 0; k < N; k++) {
            let nn = Infinity;
            for (let j = 0; j < N; j++) if (j !== k) nn = Math.min(nn, Math.hypot(pts[k][0] - pts[j][0], pts[k][1] - pts[j][1]));
            if (nn > gap) { gap = nn; best = k; }
          }
          return { k: best, at: pts[best], gap, n: window.lab.handles.get('state').testApi().stats().N && null };
        });
        await p.mouse.click(...(await stagePoint(p, 'state', lone.at)));
        await settle(p);
        const want3 = await p.evaluate((k) => { const t = window.lab.handles.get('state').testApi(); for (let n = 1; n < 100000; n++) if (t.itemOf(n) === k) return `call:${n}`; return null; }, lone.k);
        check(await sel(p) === want3, `3D path: a click on a call's point selects that call (${await sel(p)}, want ${want3}, ${Math.round(lone.gap)} px from the next point)`);
        // the keyboard: camera, calls, groups, change points, drawing
        await p.locator('.t3-volume button[data-mode="2d"]').focus();
        await p.keyboard.press('Shift+Tab'); // focus by keyboard: the stop before the view's first button is the view
        const ring = await p.evaluate(() => { const e = document.activeElement; return e?.classList.contains('t3-volume') ? getComputedStyle(e).boxShadow : `focus on ${e?.className}`; });
        check(ring && ring !== 'none' && !ring.startsWith('focus on'), `Tab reaches the view and it shows its focus (${ring})`);
        const yaw0 = await p.evaluate(() => window.lab.handles.get('volume').testApi().camera().state.yaw);
        await p.keyboard.press('Shift+ArrowLeft');
        const yaw1 = await p.evaluate(() => window.lab.handles.get('volume').testApi().camera().state.yaw);
        await p.keyboard.press('0');
        const yaw2 = await p.evaluate(() => window.lab.handles.get('volume').testApi().camera().state.yaw);
        check(yaw1 !== yaw0 && yaw2 === yaw0, `Shift+← turns the camera, 0 resets it (${yaw0.toFixed(2)} → ${yaw1.toFixed(2)} → ${yaw2.toFixed(2)})`);
        await p.keyboard.press('Home');
        const home = await sel(p);
        await p.keyboard.press('ArrowRight');
        const next = await sel(p);
        await p.keyboard.press('ArrowLeft');
        check(home?.startsWith('call:') && next !== home && await sel(p) === home, `Home, → and ← move the selection along the calls (${home} → ${next} → back)`);
        await p.keyboard.press(']');
        const vsk = await stats(p, 'volume');
        const firstChange = Math.min(...vsk.marks.map((m) => m.x).filter((x) => x > 0), ...vsk.callouts.map((k) => k.x));
        check(vsk.sel === firstChange, `] jumps to the first change point (lane ${vsk.sel}, want ${firstChange})`);
        await p.keyboard.press('ArrowUp');
        check((await stats(p, 'volume')).focus >= 0, '↑ picks a part group to show alone');
        await p.keyboard.press('Escape');
        await p.keyboard.press('v');
        check((await stats(p, 'volume')).mode === '2d', 'V switches the volume to its 2D heat map');
        // 2D heat map: a click picks the part under it too
        const p2 = await p.evaluate((n) => window.lab.handles.get('volume').testApi().partPoint(n), cc.call);
        await p.mouse.click(...(await stagePoint(p, 'volume', p2.at)));
        check(await sel(p) === `part:${p2.h}`, `2D heat map: a click selects the part under it (${await sel(p)})`);
        await p.locator('.t3-volume').focus();
        await p.keyboard.press('v');
        // the context is lost and comes back
        await p.evaluate(() => window.lab.handles.get('volume').testApi().renderer().loseContext());
        await p.waitForFunction(() => window.lab.handles.get('volume').testApi().stats().gl?.lost === true, null, { timeout: 10000, polling: 50 });
        const lostStatus = await p.locator('.t3-volume .t3-status').textContent();
        check(/lost/.test(lostStatus), `a lost context is said (${lostStatus})`);
        const fl = (await stats(p, 'volume')).gl.frames;
        await p.evaluate(() => window.lab.handles.get('volume').testApi().renderer().restoreContext());
        await p.waitForFunction((f) => { const g = window.lab.handles.get('volume').testApi().stats().gl; return !g.lost && g.frames > f; }, fl, { timeout: 10000, polling: 50 });
        const back = await p.evaluate((n) => window.lab.handles.get('volume').testApi().partPoint(n), cc.call);
        await p.mouse.click(...(await stagePoint(p, 'volume', back.at)));
        check(await sel(p) === `part:${back.h}`, 'after the context came back the volume draws and picks again');
      }
      // state: keys
      await p.locator('.t3-state').focus();
      await p.keyboard.press('Home');
      await p.keyboard.press(']');
      const st1 = await stats(p, 'state');
      check(st1.sel > 0, `state path: ] jumps to the first thing that stands out (item ${st1.sel})`);
      const m0 = st1.measure;
      await p.keyboard.press('ArrowDown');
      check((await stats(p, 'state')).measure !== m0, `state path: ↓ changes what "alike" means (${m0} → ${(await stats(p, 'state')).measure})`);
      // influence: a click on the top driver selects its part
      const inf = await stats(p, 'influence');
      const why = planted.find((x) => x.scenario === 'why');
      check(inf.drivers[0]?.h === why.part && inf.drivers[0].explains >= 2, `influence: the sentence the analyses cite most is the planted one, "${inf.drivers[0]?.text}" (${inf.drivers[0]?.explains} explanations)`);
      const di = await p.evaluate((h) => window.lab.handles.get('influence').testApi().graph().nodes.findIndex((x) => x.type === 'S' && x.h === h), why.part);
      const dp = await p.evaluate((k) => window.lab.handles.get('influence').testApi().pointOf(k), di);
      await p.mouse.click(...(await stagePoint(p, 'influence', dp)));
      check(await sel(p) === `part:${why.part}`, `influence: a click on a sentence selects its part (${await sel(p)})`);
      check((await stats(p, 'volume')).part === why.part, 'the volume follows a part selected in the influence map');
      await p.locator('.t3-influence').focus();
      await p.keyboard.press('ArrowUp');
      check((await stats(p, 'influence')).focus !== '', 'influence: ↑ shows one kind of node alone');
      // the head moved: every view reads again and draws on
      await p.evaluate(() => { for (const h of window.lab.handles.values()) h.update(); });
      await p.waitForTimeout(1500);
      for (const id of ['volume', 'state', 'influence']) {
        const t = await p.locator(`.t3-${id} .t3-truth`).textContent();
        check(!/could not be read/.test(t), `${id}: update() reads the trajectory again (${t.slice(0, 60) || 'no note'})`);
      }
      check(!L.errors.length, `no page errors (${L.errors.join(' | ')})`);
      await L.ctx.close();

      // ---- reduced motion and no WebGL2: the 2D fallbacks are the default ---------------------
      for (const [what, o] of [['reduced motion', { reduced: true }], ['no WebGL2', { noGl: true }]]) {
        L = await open(browser, 'view=all&calls=200', o);
        for (const id of ['volume', 'state', 'influence']) await ready(L.p, id);
        const modes = await L.p.evaluate(() => [...window.lab.handles].map(([k, h]) => `${k}:${h.testApi().stats().mode}`).join(' '));
        check(modes === 'volume:2d influence:2d state:rec', `${what}: the 2D drawings are the default (${modes})`);
        if (o.noGl) check(await L.p.locator('.t3 button[data-mode="3d"][disabled]').count() === 3, 'no WebGL2: every 3D switch is disabled and says why');
        check(!L.errors.length, `${what}: no page errors (${L.errors.join(' | ')})`);
        await L.ctx.close();
      }

      // ---- what a source lacks is said, not drawn -------------------------------------------
      L = await open(browser, 'view=all&calls=200&flavor=acp');
      for (const id of ['volume', 'state', 'influence']) await L.p.waitForFunction((v) => { const s = window.lab.handles.get(v).testApi().stats(); return s.ready || s.firstFrame != null || document.querySelector(`.t3-${v} .t3-truth`).textContent; }, id, { timeout: 60000, polling: 100 });
      await L.p.waitForTimeout(500);
      const truths = await L.p.evaluate(() => Object.fromEntries(['volume', 'state', 'influence'].map((v) => [v, document.querySelector(`.t3-${v} .t3-truth`).textContent])));
      check(/event log only/.test(truths.volume), `event log only: the volume says so (${truths.volume.slice(0, 80)})`);
      check(/each point is a tool call/.test(truths.state), `event log only: the state path says what a point is (${truths.state.slice(-60)})`);
      check(/event log only/.test(truths.influence), `event log only: the influence map says so (${truths.influence.slice(0, 80)})`);
      check(!L.errors.length, `event log only: no page errors (${L.errors.join(' | ')})`);
      await L.ctx.close();
      L = await open(browser, 'view=volume&calls=200&flavor=connector');
      await ready(L.p, 'volume');
      const ct = await L.p.locator('.t3-volume .t3-truth').textContent();
      check(/connector/.test(ct), `connector: the volume says its parts' kinds are inferred (${ct.slice(0, 90)})`);
      await L.ctx.close();

      await shots(browser, gl2);
    }
  } finally {
    await browser.close();
    // a green --all run removes its tree: the check lines go beside the screenshots when they are kept
    if (process.env.TRACE3D_KEEP) fs.copyFileSync(path.join(OUT, 'trace3d.txt'), path.join(process.env.TRACE3D_KEEP, 'trace3d.txt'));
  }
  done();
}

/** The screenshot set: TRACE3D_SHOTS=all for every view on each planted scenario, at two sizes, in both themes. */
async function shots(browser, gl2) {
  const all = process.env.TRACE3D_SHOTS === 'all';
  const keep = process.env.TRACE3D_KEEP || '';
  const dir = path.join(OUT, 'trace3d');
  fs.mkdirSync(dir, { recursive: true });
  const scenarios = all ? [['loop', 'loop'], ['cache', 'cacheCollapse'], ['dropped', 'dropInstruction'], ['retry', 'retryStorm'], ['subruns', 'subRuns'], ['all', '']] : [['all', '']];
  const sizes = all ? [['2560', { width: 2560, height: 1440 }, 1.5], ['1440', { width: 1440, height: 900 }, 1]] : [['1440', { width: 1440, height: 900 }, 1]];
  const drawings = [['volume', '3d'], ['volume', '2d'], ['state', '3d'], ['state', 'rec'], ['influence', '2d'], ...(all ? [['state', '2d'], ['influence', '3d']] : [])]
    .filter(([, m]) => gl2 || m !== '3d');
  let n = 0;
  for (const theme of ['dark', 'light']) for (const [sname, scen] of scenarios) for (const [zname, viewport, scale] of sizes) for (const view of ['volume', 'state', 'influence']) {
    const L = await open(browser, `view=${view}&calls=200${scen ? `&scenarios=${scen}` : ''}`, { viewport, scale, theme });
    await ready(L.p, view);
    for (const [v, mode] of drawings) {
      if (v !== view) continue;
      if (sname !== 'all' && v === 'influence' && mode === '3d') continue;
      await L.p.evaluate(([id, m]) => document.querySelector(`.t3-${id} button[data-mode="${m}"]`)?.click(), [v, mode]);
      await L.p.waitForFunction((id) => window.lab.handles.get(id).testApi().stats().firstFrame != null, v, { polling: 50 });
      await L.p.waitForTimeout(mode === '3d' ? 900 : 300);
      const name = `trace3d-${v}-${mode}-${sname}-${zname}-${theme}.png`;
      await L.p.screenshot({ path: path.join(dir, name) });
      if (keep) fs.copyFileSync(path.join(dir, name), path.join(keep, name));
      n++;
    }
    await L.ctx.close();
  }
  log(`trace3d: ${n} screenshots in ${dir}${keep ? ` (and ${keep})` : ''}`);
}

module.exports = { trace3d };
