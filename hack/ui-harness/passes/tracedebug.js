// hack/ui-harness/passes/tracedebug.js — the "Diagnose context" debugger kit
// (web/trace/, D355, kit revision 2) mounted on a synthetic 5,000-call
// trajectory inside a real page of the instance (/xbin/devices, its own CSP
// and theme), as a host mounts it: createDebugger({el, source, host}).
//
// Asserting: the budgets (the grey layout painted ≤ 100 ms after open;
// interactive ≤ 1 s on 5,000 calls; the inspector open on a 200k-token
// request ≤ 150 ms; a diff ≤ 50 ms; the JS heap ≤ 150 MB; pan and zoom
// frames drawn in a frame's time), every planted scenario findable — its
// finding listed, and selecting it brings what the graph draws for it into
// view (a fold, a loop's bracket, an approval's bar, a sub-run's lane, a
// session, a switch) — the keyboard paths, reduced motion, a refusal's
// words, extensions (a view added, one refused), a deep link's state in
// and out. Screenshots of every scenario at 2560×1440 (×1.5) and 1440×900
// in both themes go to OUT/tracedebug/ (and TRACE_SHOTS, when set, as well).
// Two parts (HARNESS_PART; unset: both, as by hand): [budget] — the
// budgets on 5,000 calls, the planted scenarios (the diff across the
// compaction is timed), the keys, the 200k-token request — and [views], the
// rest. --all runs [budget] alone (needs.js alone): a budget timed beside 31
// other instances is theirs, not the debugger's. [views] also holds the
// prompt cache (D366: the planted break and misses marked, read from the
// two requests; the miss's span drawn in caution stripes, by its pixels;
// the head's new input, the inspector's boundary and verdict), the token
// axis's own zoom (Shift+wheel, the buttons, h and Fit) and the Why form's
// element (a call's answer, a part's words) and a failed Why said once,
// with screenshots at 430 px in both themes.
const fs = require('fs');
const path = require('path');
const { URL, OUT, login, closeCtx, checker, log, sleep } = require('../lib');

const PAGE = '/xbin/devices';
const PART = process.env.HARNESS_PART || ''; // budget | views (unset: both, as by hand)

// mount(page, opts): the debugger on a synthetic source, in a page of the instance; resolves to the open's timings
async function mount(page, o = {}) {
  return page.evaluate(async (o) => {
    document.body.innerHTML = '<div id="dbg" style="position:fixed;inset:0;z-index:50"></div>';
    const { SynthSource } = await import('/vendor/trace/sources/synth.js');
    const kit = await import('/vendor/trace/kit.js');
    let t = performance.now();
    const src = SynthSource({ seed: 7, calls: o.calls || 5000, budget: o.budget || 40000, scale: o.scale || 1, fail: o.fail || {}, flavor: o.flavor || 'engine' });
    const synthMs = performance.now() - t;
    if (o.whyFails) { // a Why that fails once started (the synthetic analyst never finishes one): what the backend stores, drawn once
      const an = src.analysis;
      src.analysis = async (req) => { const a = await an(req); return a.kind === 'why' && a.status === 'queued' ? { ...a, status: 'error', error: 'the analyst could not reach the model: the connector answered 429 three times' } : a; };
    }
    if (o.noFindings) { // a source that runs no detectors itself: the kit runs the built-in ones
      const head = src.head;
      src.head = async () => { const h = await head(); return { ...h, caps: { ...h.caps, findings: false } }; };
      src.caps = { ...src.caps, findings: false };
    }
    try { src.sync.parts({ hashes: [src.sync.call({ n: 1 }).request.recipe.find((e) => e.h).h] }); } catch { /* a refusing source */ } // the synthetic source's own index, built before the clock starts
    window.__state = [];
    const host = { id: 'xbind', me: 'admin', role: 'owner', close() { window.__closed = true; }, link: (r) => `#sel=${r}`, copy: (s) => { window.__copied = s; },
      onState: (st, text) => window.__state.push(text), openInHost: (r) => { window.__opened = r; } };
    const exts = (o.exts || []).map((e) => (e === 'good' ? { id: 'mine', views: [{ id: 'x.jobs', title: 'Jobs', load: async () => ({ mount(el) { el.textContent = 'my own view'; return { select() {}, update() {}, destroy() {} }; } }) }],
      kinds: [{ kind: 'x.job', label: 'Job', token: '--bx-term-green' }], menus: [{ id: 'm', where: 'call', label: 'My own menu item', run: (ref) => { window.__menu = ref; } }] }
      : { id: 'broken', views: [{ id: 'v', title: '' }] }));
    const el = document.getElementById('dbg');
    t = performance.now();
    window.__dbg = kit.createDebugger({ el, source: src, host, extensions: exts, state: o.state });
    const openMs = performance.now() - t;
    const paint = await new Promise((r) => requestAnimationFrame(() => setTimeout(() => r(performance.now() - t), 0)));
    const skeleton = !!el.querySelector('bx-trace [data-bxt-skeleton]');
    window.__t0 = t;
    return { synthMs, openMs, paint, skeleton, TRACE: (await import('/vendor/trace/rev.js')).TRACE };
  }, o);
}
// the page's CSP has no 'unsafe-eval' (and Playwright polls a string predicate through one): a function's source travels as an
// expression evaluated over CDP, the debugger's test surface as `t`, and waits poll from here
const api = (page, fn, arg) => page.evaluate(`(${fn.toString()})(document.querySelector('bx-trace')?.testApi?.(), ${JSON.stringify(arg ?? null)})`);
const run = (page, js) => page.evaluate(`(() => { const t = document.querySelector('bx-trace'); const g = () => t.testApi().view('graph'); ${js} })()`);
async function until(page, fn, arg, label, timeout = 10000) {
  const t0 = Date.now();
  let last = null;
  for (;;) {
    try { if (await page.evaluate(`(() => { const t = document.querySelector('bx-trace')?.testApi?.(); return !!t && (${fn.toString()})(t, ${JSON.stringify(arg ?? null)}); })()`)) return; } catch (e) { last = e.message.split('\n')[0]; }
    if (Date.now() - t0 > timeout) {
      const st = await api(page, (t) => t && { phase: t.phase, sel: t.sel, cur: t.cur, error: t.error, views: t.views }).catch(() => null);
      throw new Error(`waiting for ${label}: ${timeout} ms${last ? ` (${last})` : ''}; the debugger: ${JSON.stringify(st)}`);
    }
    await sleep(20);
  }
}
const frames = (page, n = 2) => page.evaluate((n) => new Promise((r) => { let k = 0; const f = () => (++k >= n ? r() : requestAnimationFrame(f)); requestAnimationFrame(f); }), n);

// the scenarios as a person finds them: [name, what to select, what the graph shows for it, the view beside it]
const SCENARIOS = [
  ['loop', `t.select('finding:' + t.dbg.findings.find((f) => f.detector === 'tool-loop').id);`, 'loop', 'inspector'],
  ['cut', `t.select('finding:' + t.dbg.findings.find((f) => f.detector === 'result-cut').id);`, 'tool', 'inspector'],
  ['dropInstruction', `t.select('finding:' + t.dbg.findings.find((f) => f.detector === 'compaction-lost').id);`, 'cmp', 'inspector', 'diff'],
  ['approvalWait', `g().mode('time'); t.select('finding:' + t.dbg.findings.find((f) => f.detector === 'waited').id);`, 'step', 'findings'],
  ['retryStorm', `g().mode('calls'); t.select('finding:' + t.dbg.findings.find((f) => f.detector === 'retry-storm').id);`, 'step', 'inspector', 'attempts'],
  ['subRuns', `t.select('run:r2');`, 'run', 'inspector'],
  ['session', `t.select('session:' + t.dbg.head.sessions[0].id);`, 'session', 'findings'],
  ['cacheCollapse', `t.select('finding:' + t.dbg.findings.find((f) => f.detector === 'cache-collapse').id);`, 'cache', 'inspector', 'tokens'],
  ['cacheMiss', `t.select('finding:' + t.dbg.findings.find((f) => f.detector === 'cache-miss').id);`, 'cache', 'inspector', 'parts'],
  ['modelSwitch', `t.select('finding:' + t.dbg.findings.find((f) => f.detector === 'switch').id);`, null, 'inspector'],
  ['stepCap', `t.select('finding:' + t.dbg.findings.find((f) => f.detector === 'step-cap').id);`, 'step', 'findings'],
];

async function scenarioShots(browser, dir, size, theme, c) {
  const [w, h, scale] = size;
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: w, height: h }, deviceScaleFactor: scale, colorScheme: theme });
  await page.goto(`${URL}${PAGE}`);
  await mount(page);
  await until(page, (t) => t.phase === 'ready' && t.views.graph && !t.views.graph.loading && t.steps === 8760, null, 'ready');
  await sleep(400);
  const tag = `${w}x${h}-${theme}`;
  const shoot = async (name) => { await frames(page, 3); await page.screenshot({ path: path.join(dir, `${tag}-${name}.png`) }); };
  await shoot('overview');
  for (const [name, js, , view, tab] of SCENARIOS) {
    await run(page, `${js} t.show('${view}');`);
    if (tab) { await until(page, (t) => t.view('inspector')?.loaded, null, `the call of ${name}`); await run(page, `t.testApi().view('inspector').tabs('${tab}')`); }
    await sleep(350);
    await shoot(name);
  }
  await run(page, `g().mode('calls'); t.show('prompts'); t.show('inspector'); t.select('call:3632');`);
  await sleep(500);
  await shoot('prompts');
  await run(page, `t.show('graph'); t.show('analyses');`);
  await sleep(500);
  await shoot('analyses');
  await run(page, `g().center(1235, 48); t.select('call:1235'); t.show('inspector');`);
  await sleep(900);
  await shoot('parts-lod');
  c.check(true, `screenshots ${tag}: ${SCENARIOS.length + 4} states`);
  await closeCtx(ctx, page);
}

async function traceDebug(browser) {
  const c = checker('traceDebug');
  const dir = path.join(OUT, 'tracedebug');
  fs.mkdirSync(dir, { recursive: true });

  // [budget] — the timed part: the open, interactive, pan and zoom, the inspector, the diffs — runs alone in --all
  // (needs.js alone); [views] the rest; unset: both
  if (PART !== 'views') {
    // ---- the budgets, on 5,000 calls at 1440×900 --------------------------------------------
    const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
    const errors = [];
    page.on('pageerror', (e) => errors.push(e.message));
    page.on('console', (m) => { if (m.type() === 'error' && !/favicon|ERR_ABORTED|Failed to load resource/.test(m.text())) errors.push(m.text()); });
    page.on('response', (r) => { if (r.status() >= 400 && r.url().includes('/vendor/') && !/\/trace\/views3d\/index\.js/.test(r.url())) errors.push(`${r.status()} ${r.url()}`); }); // the kit's own files (the page's own calls are its own; the 3D views are looked for where this xbind may have none)
    await page.goto(`${URL}${PAGE}`);
    const m = await mount(page);
    c.check(m.TRACE >= 2, `the kit's revision: ${m.TRACE}`);
    c.check(m.skeleton, 'createDebugger puts the grey layout in the page at once');
    c.check(m.paint <= 100, `the grey layout painted ${m.paint.toFixed(0)} ms after open (≤ 100; createDebugger itself ${m.openMs.toFixed(1)} ms; the synthetic source took ${m.synthMs.toFixed(0)} ms before it)`);
    await until(page, (t) => t.phase === 'ready' && t.views.graph && !t.views.graph.loading && t.view('graph')?.frames > 0, null, 'the graph drawn');
    const tm = await page.evaluate(() => ({ ...document.querySelector('bx-trace').testApi().timings, graph: performance.now() - window.__t0 }));
    c.check(tm.graph <= 1000, `interactive on 5,000 calls ${tm.graph.toFixed(0)} ms after open (≤ 1000): head ${tm.head} ms, the index ${tm.index} ms, ready ${tm.ready} ms`);
    await until(page, (t) => t.steps === 8760 && t.findings >= 8, null, 'the timeline and the findings', 15000);
    const all = await api(page, (t) => ({ ...t.timings, calls: t.calls, steps: t.steps, findings: t.findings, analyses: t.analyses }));
    c.check(all.calls === 5000 && all.steps === 8760, `the whole trajectory read: ${all.calls} calls, ${all.steps} steps by ${all.all} ms`);

    // pan and zoom: real wheel and drag gestures over the canvas, frame by frame
    const box = await page.locator('bx-trace .vw[data-view=graph]').boundingBox();
    await page.evaluate(() => document.querySelector('bx-trace').testApi().view('graph').reset());
    await page.evaluate(() => { window.__iv = []; let last = performance.now(); window.__ivOn = true; const f = (t) => { window.__iv.push(t - last); last = t; if (window.__ivOn) requestAnimationFrame(f); }; requestAnimationFrame(f); });
    const cx = box.x + box.width / 2, cy = box.y + box.height * 0.4;
    await page.mouse.move(cx, cy);
    for (let i = 0; i < 24; i++) { await page.mouse.wheel(0, -120); await frames(page, 1); }
    await page.mouse.down();
    for (let i = 0; i < 40; i++) { await page.mouse.move(cx - i * 9, cy); await frames(page, 1); }
    await page.mouse.up();
    for (let i = 0; i < 24; i++) { await page.mouse.wheel(0, 120); await frames(page, 1); }
    for (let i = 0; i < 20; i++) { await page.mouse.wheel(90, 0); await frames(page, 1); }
    const pz = await page.evaluate(() => { window.__ivOn = false; const g = document.querySelector('bx-trace').testApi().view('graph'); const iv = window.__iv.slice(2).sort((a, b) => a - b); return { ...g, iv: iv[Math.floor(iv.length / 2)], iv95: iv[Math.floor(iv.length * 0.95)] }; });
    c.check(pz.frames >= 60 && pz.p95 <= 16, `pan and zoom on 5,000 calls: ${pz.frames} frames drawn, ${pz.avg.toFixed(1)} ms each on average, ${pz.p95.toFixed(1)} ms at the 95th percentile (≤ 16: 60 fps), the longest ${pz.max.toFixed(1)} ms; frames ${pz.iv.toFixed(1)} ms apart (median), ${pz.iv95.toFixed(1)} ms (95th)`);

    // the inspector on a call of the 5,000, and the heap with all of it open
    await run(page, `t.show('inspector'); t.select('call:1235');`);
    await until(page, (t) => t.view('inspector')?.n === 1235 && t.view('inspector')?.openMs !== null, null, 'call 1235 in the inspector');
    const i1 = await api(page, (t) => t.view('inspector'));
    c.check(i1.openMs <= 150 && i1.shown > 10, `the inspector opened call 1235 (40k tokens, ${i1.rows} parts) in ${i1.openMs.toFixed(0)} ms, ${i1.shown} rows drawn of them`);
    const cdp = await page.context().newCDPSession(page);
    await cdp.send('HeapProfiler.collectGarbage');
    const heap = await cdp.send('Runtime.getHeapUsage');
    c.check(heap.usedSize <= 150 * 1048576, `the JS heap with 5,000 calls open, the synthetic source's own included: ${(heap.usedSize / 1048576).toFixed(0)} MB (≤ 150)`);

    // ---- every planted scenario: its finding, and what the graph shows for it --------------
    const planted = await page.evaluate(() => window.__dbg && document.querySelector('bx-trace').dbg.findings.map((f) => f.detector));
    for (const d of ['tool-loop', 'result-cut', 'compaction-lost', 'waited', 'retry-storm', 'cache-collapse', 'cache-miss', 'switch', 'step-cap']) c.check(planted.includes(d), `the finding of the planted ${d} is listed`);
    await until(page, (t) => !!t.view('graph')?.cache && t.view('graph').cache.notable.every((v) => v.exact), null, 'the cache\'s drops read', 15000); // a 'cache' mark is a verdict's
    for (const [name, js, kind] of SCENARIOS) {
      await run(page, js);
      await frames(page, 3);
      const seen = await page.evaluate((kind) => {
        const t = document.querySelector('bx-trace');
        const g = t.testApi().view('graph');
        const want = kind;
        // what the graph drew for the selection, inside the plot: a hit box of that kind, or the selected call's column
        const hits = g.hitsNow ? g.hitsNow() : [];
        const cur = t.dbg.cur;
        const x = cur ? g.xOf(cur) : null;
        return { kind: want, any: want ? hits.some((h) => h.kind === want && h.x1 >= 92 && h.x0 <= g.W) : true, x, W: g.W, cur, sel: t.dbg.sel };
      }, kind);
      c.check(seen.any && (seen.x === null || (seen.x >= 92 && seen.x <= seen.W)), `${name}: selected (${seen.sel}), its call ${seen.cur} in view${kind ? `, a ${kind} drawn` : ''}`);
    }
    // the dropped instruction: the diff across the compaction names the summary that replaced it
    await run(page, `g().mode('calls'); const f = t.dbg.findings.find((f) => f.detector === 'compaction-lost'); t.select('finding:' + f.id); t.show('inspector');`);
    await until(page, (t) => t.view('inspector')?.loaded, null, 'the call after the compaction');
    await run(page, `t.testApi().view('inspector').tabs('diff')`);
    await until(page, (t) => t.view('inspector')?.diff && t.view('inspector').diff.need === 0, null, 'the diff across the compaction', 15000);
    const df = await api(page, (t) => t.view('inspector'));
    c.check(df.diff.summarised >= 1 && df.diffMs <= 50, `the diff across the dropping compaction: ${df.diff.summarised} summary, ${df.diff.masked} masked, ${df.diff.entered} entered, ${df.diff.left} left, in ${df.diffMs.toFixed(1)} ms (≤ 50)`);

    // ---- keys ------------------------------------------------------------------------------
    await run(page, `t.show('graph'); t.select('call:100');`);
    await page.locator('bx-trace .vw[data-view=graph]').click({ position: { x: 300, y: 8 } }).catch(() => {});
    await run(page, `t.testApi().view('graph'); t.shadowRoot.querySelector('.vw[data-view=graph]').shadowRoot.querySelector('canvas').focus(); t.select('call:100');`);
    const key = async (k) => { await page.keyboard.press(k); await frames(page, 2); return api(page, (t) => ({ sel: t.sel, cur: t.cur, active: t.active })); };
    let s = await key('ArrowRight');
    c.check(s.sel === 'call:101', `→ the next call: ${s.sel}`);
    s = await key('ArrowLeft');
    c.check(s.sel === 'call:100', `← the call before: ${s.sel}`);
    s = await key(']');
    c.check(/^cmp:/.test(s.sel), `] the next compaction: ${s.sel}`);
    s = await key('[');
    c.check(/^cmp:/.test(s.sel), `[ the compaction before: ${s.sel}`);
    s = await key('n');
    c.check(/^finding:/.test(s.sel), `n the next finding: ${s.sel}`);
    s = await key('Shift+ArrowRight');
    c.check(/^call:/.test(s.sel), `Shift+→ the next turn: ${s.sel}`);
    s = await key('End');
    c.check(s.sel === 'call:5000', `End the last call: ${s.sel}`);
    s = await key('p');
    c.check(s.active.main === 'prompts', `p the prompts: ${s.active.main}`);
    s = await key('g');
    c.check(s.active.main === 'graph', `g the graph: ${s.active.main}`);
    s = await key('f');
    c.check(s.active.side === 'findings', `f the findings: ${s.active.side}`);
    s = await key('i');
    c.check(s.active.side === 'inspector', `i the request: ${s.active.side}`);
    await page.keyboard.press('/');
    const findFocused = await page.evaluate(() => !!document.querySelector('bx-trace').shadowRoot.activeElement?.closest?.('.find'));
    c.check(findFocused, '/ the search box');
    await page.keyboard.type('TestUploadResume');
    await page.keyboard.press('Enter');
    await until(page, (t) => t.search && !t.search.busy && t.search.hits > 0, null, 'the search');
    const sr = await api(page, (t) => t.search);
    c.check(sr.hits > 0, `a search over every part: ${sr.hits} hits for "${sr.q}"`);
    await page.keyboard.press('Escape');
    await page.keyboard.press('Tab');
    await page.keyboard.press('?');
    const keysShown = await page.evaluate(() => !!document.querySelector('bx-trace').shadowRoot.querySelector('.keys'));
    c.check(keysShown, '? lists the keys');
    await page.keyboard.press('Escape');
    // the parts list by keyboard
    await run(page, `t.select('call:1235'); t.show('inspector'); t.testApi().view('inspector').tabs('parts');`);
    await until(page, (t) => t.view('inspector')?.n === 1235 && t.view('inspector')?.loaded, null, 'call 1235');
    await frames(page, 2);
    await page.evaluate(() => document.querySelector('bx-trace').shadowRoot.querySelector('.vw[data-view=inspector]').shadowRoot.querySelector('.pl').focus());
    await page.keyboard.press('ArrowDown');
    await page.keyboard.press('ArrowDown');
    await page.keyboard.press('Enter');
    await frames(page, 3);
    const ins = await api(page, (t) => t.view('inspector'));
    c.check(ins.expanded.length === 1 && ins.n === 1235, `↓ ↓ Enter opens the request's third part: ${JSON.stringify(ins.expanded)}`);

    // the deep-link state, out
    for (let i = 0; i < 40 && !/call=1235/.test(await page.evaluate(() => window.__state.at(-1) || '')); i++) await sleep(25); // the state is told 150 ms after it settles
    const st = await page.evaluate(() => window.__state.at(-1) || '');
    c.check(/call=1235/.test(st), `the host hears the deep-link state: ${st}`);
    c.check(!errors.length, `no page errors: ${errors.slice(0, 3).join(' | ')}`);
    await closeCtx(ctx, page);

    // ---- a 200k-token request: the inspector and the diff ------------------------------------
    {
      const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
      await page.goto(`${URL}${PAGE}`);
      await mount(page, { calls: 400, budget: 200000, scale: 4 });
      await until(page, (t) => t.phase === 'ready' && t.views.inspector && !t.views.inspector.loading, null, 'ready (200k)');
      const n = await page.evaluate(() => { const c = document.querySelector('bx-trace').dbg.calls; let b = 1; for (let i = 1; i <= c.count; i++) if (c.num('in', i) > c.num('in', b)) b = i; return b; });
      const inTok = await page.evaluate((n) => document.querySelector('bx-trace').dbg.calls.num('in', n), n);
      await run(page, `t.select('call:${n}')`);
      await until(page, (t, n) => t.view('inspector')?.n === n && t.view('inspector')?.openMs !== null, n, 'the 200k-token request');
      const ins2 = await api(page, (t) => t.view('inspector'));
      c.check(inTok >= 190000 && ins2.openMs <= 150, `the inspector opened a ${inTok}-token request (${ins2.rows} parts) in ${ins2.openMs.toFixed(0)} ms (≤ 150), ${ins2.shown} rows drawn`);
      await run(page, `t.testApi().view('inspector').tabs('diff')`);
      await until(page, (t) => t.view('inspector')?.diff, null, 'the diff (200k)', 15000);
      await until(page, (t) => t.view('inspector')?.diff?.need === 0, null, 'the diff refined (200k)', 15000);
      const d2 = await api(page, (t) => t.view('inspector'));
      c.check(d2.diffMs <= 50, `the diff of two 200k-token requests in ${d2.diffMs.toFixed(1)} ms (≤ 50): ${d2.diff.entered} entered, ${d2.diff.left} left`);
      await closeCtx(ctx, page);
    }
  }

  if (PART !== 'budget') {
    // ---- reduced motion, a refusal's words, extensions, a deep link in ------------------------
    {
      const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 }, reducedMotion: 'reduce' });
      await page.goto(`${URL}${PAGE}`);
      await mount(page, { calls: 300, exts: ['good', 'bad'], state: 'view=prompts&call=12' });
      await until(page, (t) => t.phase === 'ready', null, 'ready (reduced motion)');
      await frames(page, 4);
      const rm = await page.evaluate(() => { const r = document.querySelector('bx-trace').shadowRoot; const tab = r.querySelector('.tab'); return getComputedStyle(tab).transitionDuration; });
      c.check(/^0s/.test(rm), `reduced motion: no transitions (${rm})`);
      const t1 = await api(page, (t) => ({ active: t.active, cur: t.cur, banners: t.banners.map((b) => b.id) }));
      c.check(t1.active.main === 'prompts' && t1.cur === 12, `a deep link's state in: the ${t1.active.main} view at call ${t1.cur}`);
      c.check(t1.banners.includes('broken') && !t1.banners.includes('mine'), `an extension with problems is refused and named (${t1.banners.join(', ')}); a good one loads`);
      const tabs = await page.evaluate(() => [...document.querySelector('bx-trace').shadowRoot.querySelectorAll('.tab')].map((b) => b.textContent.trim()));
      c.check(tabs.some((x) => /Jobs/.test(x)), `an extension's view has its tab: ${tabs.join(', ')}`);
      await closeCtx(ctx, page);
    }
    {
      const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
      await page.goto(`${URL}${PAGE}`);
      await mount(page, { calls: 50, fail: { head: 'forbidden' } });
      await until(page, (t) => t.phase === 'error', null, 'the refusal');
      const words = await page.evaluate(() => document.querySelector('bx-trace').shadowRoot.querySelector('.err')?.textContent || '');
      c.check(/may not read this trajectory/.test(words) && /Try again/.test(words), `a refused head says what it means and what to do: "${words.replace(/\s+/g, ' ').slice(0, 120)}"`);
      await page.screenshot({ path: path.join(dir, 'error-forbidden.png') });
      await closeCtx(ctx, page);
    }

    // ---- the built-in detectors in the browser; the event log only; Why? on a source that does not analyse ----
    {
      const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
      await page.goto(`${URL}${PAGE}`);
      await mount(page, { calls: 1200, noFindings: true });
      await until(page, (t) => t.phase === 'ready' && t.findings > 0 && !document.querySelector('bx-trace').dbg.detecting, null, 'the detectors run in the browser', 20000);
      const kf = await page.evaluate(() => document.querySelector('bx-trace').dbg.findings.map((f) => `${f.from}:${f.detector}`));
      c.check(kf.length > 0 && kf.every((x) => x.startsWith('kit:')) && kf.some((x) => x === 'kit:tool-loop'), `a source that runs no detectors: the kit ran the built-in ones (${kf.length} findings: ${[...new Set(kf)].slice(0, 6).join(', ')})`);
      await run(page, `t.show('findings');`);
      await sleep(400);
      await page.screenshot({ path: path.join(dir, 'detectors-in-browser.png') });
      await closeCtx(ctx, page);
    }
    {
      const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
      await page.goto(`${URL}${PAGE}`);
      await mount(page, { calls: 600, flavor: 'acp', noFindings: true });
      await until(page, (t) => t.phase === 'ready' && document.querySelector('bx-trace').dbg.skipped.length > 0 && !document.querySelector('bx-trace').dbg.detecting, null, 'the event log only', 20000);
      const ac = await page.evaluate(() => { const d = document.querySelector('bx-trace').dbg; return { calls: d.calls.count, steps: d.steps.list.length, skipped: d.skipped.length, why: d.skipped[0]?.why, truth: d.head.truth }; });
      c.check(ac.calls === 0 && ac.steps > 0 && ac.skipped > 0, `an event-log-only trajectory: ${ac.steps} steps, no calls, ${ac.skipped} detectors not run ("${ac.why}"), truth ${ac.truth}`);
      await run(page, `t.show('findings');`);
      await sleep(500);
      const words = await page.evaluate(() => document.querySelector('bx-trace').shadowRoot.querySelector('.vw[data-view=findings]').shadowRoot.textContent);
      c.check(/Not run here/.test(words), 'the Findings view says which detectors could not know here');
      await page.screenshot({ path: path.join(dir, 'event-log-only.png') });
      await run(page, `t.show('inspector');`);
      await sleep(300);
      const iw = await page.evaluate(() => document.querySelector('bx-trace').shadowRoot.querySelector('.vw[data-view=inspector]').shadowRoot.textContent);
      c.check(/No request was seen/.test(iw), 'the Request view says no request was seen');
      await closeCtx(ctx, page);
    }
    {
      const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
      await page.goto(`${URL}${PAGE}`);
      await mount(page, { calls: 200, fail: { analyse: 'unsupported' } });
      await until(page, (t) => t.phase === 'ready' && t.views.inspector && !t.views.inspector.loading && t.view('inspector')?.loaded, null, 'ready (analyse refused)');
      const why = page.locator('bx-trace .vw[data-view=inspector] .hd button', { hasText: 'Why?' });
      await why.click();
      await until(page, (t) => t.active.side === 'analyses' && t.views.analyses && !t.views.analyses.loading, null, 'the Analyses view');
      await sleep(300);
      const box = page.locator('bx-trace .vw[data-view=analyses] textarea');
      await box.fill('Why did it run the whole suite?');
      await page.locator('bx-trace .vw[data-view=analyses] button', { hasText: 'Ask why' }).click();
      await sleep(500);
      const aw = await page.evaluate(() => document.querySelector('bx-trace').shadowRoot.querySelector('.vw[data-view=analyses]').shadowRoot.textContent.replace(/\s+/g, ' '));
      c.check(/About call 200/.test(aw) && /Analyses are not served for this trajectory: analyse: refused/.test(aw), `Why? from the request: the question is about its call, and a source that does not analyse says so, in its words ("${(aw.match(/Analyses are not served[^)]*\)?/) || [''])[0]}")`);
      // the element under "About": the call's answer, as the source holds it
      // the element under "About": the call's answer as the source holds it — its text, else the tool calls it asked for
      const el = await page.evaluate(async () => {
        const t = document.querySelector('bx-trace'), r = (await t.dbg.src.whole(200)).response;
        const tool = r.toolCalls?.[0] ? t.dbg.steps.tools.get(r.toolCalls[0]) : null;
        let args = tool?.argsPreview || ''; try { args = JSON.stringify(JSON.parse(args), null, 2); } catch { /* as it is */ }
        return { want: r.part ? (await t.dbg.src.parts({ hashes: [r.part] })).parts[0].text : args, block: r.part ? 'ca:200' : `ct:${tool?.id}`, got: t.testApi().view('analyses').element.ask };
      });
      c.check(el.want && el.got.some((b) => b.block === el.block && b.text === el.want), `the ask form shows the element it is about: call 200's ${el.block.startsWith('ca') ? 'answer' : 'tool call'} "${el.want.replace(/\s+/g, ' ').slice(0, 60)}" (${el.got.map((b) => b.block.split(':')[0]).join(', ')})`);
      await page.screenshot({ path: path.join(dir, 'why-unsupported.png') });
      await closeCtx(ctx, page);
    }

    // ---- the prompt cache, the token axis's zoom, the Why's element (D366) ----------------------
    {
      const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
      const errors = [];
      page.on('pageerror', (e) => errors.push(e.message));
      await page.goto(`${URL}${PAGE}`);
      await mount(page, { calls: 5000, whyFails: true });
      await until(page, (t) => t.phase === 'ready' && t.views.graph && !t.views.graph.loading && t.findings >= 8 && t.view('graph')?.cache?.notable.length && t.view('graph').cache.notable.every((v) => v.exact), null, 'the cache\'s verdicts', 20000);
      const cg = await api(page, (t) => t.view('graph').cache);
      const misses = cg.notable.filter((v) => v.kind === 'miss'), breaks = cg.notable.filter((v) => v.kind === 'break');
      c.check(misses.length === 2 && breaks.length === 1 && cg.totals.misses === 2 && cg.totals.unread === 0, `the cache's marks: ${misses.map((v) => `a miss at call ${v.n} (${v.cause})`).join(', ')}, ${breaks.map((v) => `a break at call ${v.n} (${v.cause})`).join(', ')}; ${Math.round(cg.totals.missed)} tokens missed`);
      c.check(misses.some((v) => v.cause === 'gap') && misses.some((v) => v.cause === 'unknown') && breaks[0].part, 'a miss after a long gap says the gap, one without a known cause says so; the break names its part');
      // the miss's span drawn in caution stripes across its column (pixels: the warn colour and the background, alternating); a cached column beside it is not striped
      const n = misses.find((v) => v.cause === 'unknown').n;
      await page.evaluate((n) => { const t = document.querySelector('bx-trace'); t.select('call:1'); t.testApi().view('graph').center(n, 40); }, n); // not selected: the selection's tint would change its colours
      await frames(page, 3);
      const px = await page.evaluate((n) => {
        const t = document.querySelector('bx-trace'), g = t.testApi().view('graph');
        const cv = t.shadowRoot.querySelector('.vw[data-view=graph]').shadowRoot.querySelector('canvas');
        const x2 = cv.getContext('2d'), dpr = cv.width / g.W;
        const rgb = (tok) => { const q = document.createElement('canvas').getContext('2d'); q.fillStyle = getComputedStyle(t).getPropertyValue(tok).trim(); q.fillRect(0, 0, 1, 1); return [...q.getImageData(0, 0, 1, 1).data].slice(0, 3); };
        const warn = rgb('--bx-warn'), bg = rgb('--bx-bg');
        const near = (d, i, c) => Math.abs(d[i] - c[0]) + Math.abs(d[i + 1] - c[1]) + Math.abs(d[i + 2] - c[2]) < 30;
        const share = (col, y0, y1) => { // the inner half of a column between two heights: shares of warn and of the background
          const x0 = col.x0 + (col.x1 - col.x0) * 0.25, w = (col.x1 - col.x0) * 0.5;
          const d = x2.getImageData(Math.round(x0 * dpr), Math.round(y0 * dpr), Math.max(1, Math.round(w * dpr)), Math.max(1, Math.round((y1 - y0) * dpr))).data;
          let a = 0, b = 0;
          for (let i = 0; i < d.length; i += 4) { if (near(d, i, warn)) a++; else if (near(d, i, bg)) b++; }
          return [a / (d.length / 4), b / (d.length / 4)];
        };
        const m = g.colOf(n), o = g.colOf(n - 2);
        return { miss: share(m, m.yCould + 4, m.yCached - 4), other: share(o, m.yCould + 4, m.yCached - 4), col: m };
      }, n);
      c.check(px.miss[0] >= 0.25 && px.miss[1] >= 0.25 && px.other[0] < 0.1 && px.other[1] < 0.1, `call ${n}'s missed span is striped in the warn colour and the background (${Math.round(px.miss[0] * 100)}% and ${Math.round(px.miss[1] * 100)}% of its pixels), call ${n - 2}'s cached part beside it is not (${Math.round(px.other[0] * 100)}%, ${Math.round(px.other[1] * 100)}%)`);
      const head = await page.evaluate(() => document.querySelector('bx-trace').shadowRoot.querySelector('.fact[data-cache]')?.textContent.replace(/\s+/g, ' ').trim() || '');
      c.check(/New input/.test(head) && /missed/.test(head) && /after a break/.test(head), `the head says the new input and what was missed: "${head}"`);
      // the inspector: the Parts list's boundary and its words, the Tokens tab's verdict
      await page.evaluate((n) => { const t = document.querySelector('bx-trace'); t.select(`call:${n}`); t.show('inspector'); t.testApi().view('inspector').tabs('parts'); }, n);
      await until(page, (t, n) => t.view('inspector')?.n === n && t.view('inspector')?.loaded, n, 'the miss in the inspector');
      await sleep(300);
      const ip = await page.evaluate(() => { const r = document.querySelector('bx-trace').shadowRoot.querySelector('.vw[data-view=inspector]').shadowRoot; return { bound: [...r.querySelectorAll('[data-cache-bound]')].map((b) => b.textContent), words: [...new Set([...r.querySelectorAll('.pr .cz')].map((x) => x.textContent))] }; });
      c.check(ip.bound.some((b) => /cache ends here/.test(b) && /sent before unchanged, not read from the cache/.test(b)) && ip.words.includes('cached') && ip.words.includes('missed'), `the parts list draws where the cache ends and what was sent before unchanged (${ip.words.join(', ')})`);
      await page.screenshot({ path: path.join(dir, 'cache-parts-1440-dark.png') });
      await run(page, `t.testApi().view('inspector').tabs('tokens')`);
      await sleep(300);
      const tk = await page.evaluate(() => { const r = document.querySelector('bx-trace').shadowRoot.querySelector('.vw[data-view=inspector]').shadowRoot; const sec = r.querySelector('[data-cache]'); return { kind: sec?.dataset.cache, text: sec?.textContent.replace(/\s+/g, ' ') || '' }; });
      c.check(tk.kind === 'miss' && /A cache miss/.test(tk.text) && /cause not known/.test(tk.text) && /estimate/.test(tk.text), `the Tokens tab says the miss, its cause and what is estimated: "${tk.text.slice(0, 140)}…"`);
      // the token axis's own zoom: Shift+wheel around the pointer, the buttons, h and Fit; the horizontal view stays
      await run(page, `t.show('graph');`);
      const g0 = await api(page, (t) => { const g = t.view('graph'); return { k: g.k, u0: g.u0, vz: g.vz, main: g.main }; });
      const box = await page.locator('bx-trace .vw[data-view=graph]').boundingBox();
      await page.mouse.move(box.x + box.width / 2, box.y + g0.main.y + g0.main.h * 0.3);
      await page.keyboard.down('Shift');
      for (let i = 0; i < 4; i++) { await page.mouse.wheel(0, -120); await frames(page, 1); }
      await page.keyboard.up('Shift');
      const g1 = await api(page, (t) => { const g = t.view('graph'); return { k: g.k, u0: g.u0, vz: g.vz }; });
      c.check(g1.vz.k > 2 && g1.vz.v0 > 0 && g1.k === g0.k && g1.u0 === g0.u0, `Shift+wheel zooms the token axis around the pointer: ×${g1.vz.k.toFixed(2)}, its bottom at ${(g1.vz.v0 * 100).toFixed(0)}% of the axis; the calls' axis kept (shift+wheel panned it sideways before: drag, the minimap and a sideways scroll do)`);
      const bt = async (which) => { await page.locator(`bx-trace .vw[data-view=graph] [data-vz=${which}]`).click(); await frames(page, 2); return (await api(page, (t) => t.view('graph').vz)).k; };
      const kTall = await bt('taller'), kShort = await bt('shorter'), kFit = await bt('fit');
      c.check(Math.abs(kTall / g1.vz.k - 1.5) < 0.01 && Math.abs(kShort - g1.vz.k) < 0.01 && kFit === 1, `the buttons: Taller ×${kTall.toFixed(2)}, Shorter ×${kShort.toFixed(2)}, Fit the height ×${kFit}`);
      await page.locator('bx-trace .vw[data-view=graph] canvas').focus();
      await page.keyboard.press('Shift+ArrowUp');
      await frames(page, 2);
      const kKey = (await api(page, (t) => t.view('graph').vz)).k;
      await page.keyboard.press('h');
      await frames(page, 2);
      c.check(kKey > 1 && (await api(page, (t) => t.view('graph').vz)).k === 1, `Shift+↑ taller (×${kKey.toFixed(2)}), h fits the height`);
      // a Why that fails: said once, in its detail, beside its element, with Ask again
      await page.evaluate((n) => { const t = document.querySelector('bx-trace'); t.why({ call: n }); }, n);
      await until(page, (t) => t.active.side === 'analyses' && t.views.analyses && !t.views.analyses.loading, null, 'the Analyses view (why fails)');
      await page.locator('bx-trace .vw[data-view=analyses] textarea').fill('Why did it run the tests again?');
      await page.locator('bx-trace .vw[data-view=analyses] button', { hasText: 'Ask why' }).click();
      await until(page, (t) => t.view('analyses')?.detail?.status === 'error', null, 'the failed Why');
      await sleep(300);
      const fw = await page.evaluate(() => { const r = document.querySelector('bx-trace').shadowRoot.querySelector('.vw[data-view=analyses]').shadowRoot; const v = document.querySelector('bx-trace').testApi().view('analyses'); return { text: r.textContent.replace(/\s+/g, ' '), err: v.err, el: v.element.detail, again: [...r.querySelectorAll('button')].some((b) => b.textContent.trim() === 'Ask again') }; });
      const times = fw.text.split('connector answered 429').length - 1;
      c.check(times === 1 && !fw.err && fw.again && fw.el.length > 0 && !/Why it failed|The answer failed/.test(fw.text), `a failed Why says its error once, in its detail, beside the element it is about (${fw.el.map((b) => b.block.split(':')[0]).join(', ')}), with Ask again`);
      await page.screenshot({ path: path.join(dir, 'why-failed-1440-dark.png') });
      c.check(!errors.length, `no page errors (cache, zoom, why): ${errors.slice(0, 3).join(' | ')}`);
      await closeCtx(ctx, page);
    }
    // the same at 430 px (the app's web view), both themes: the graph with its marks, the parts' boundary, the Why form's element
    for (const theme of ['dark', 'light']) {
      const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 430, height: 932 }, deviceScaleFactor: 2, colorScheme: theme });
      await page.goto(`${URL}${PAGE}`);
      await mount(page, { calls: 5000 });
      await until(page, (t) => t.phase === 'ready' && t.view('graph')?.cache?.notable.length && t.view('graph').cache.notable.every((v) => v.exact), null, `ready at 430 px (${theme})`, 20000);
      await sleep(300);
      await page.screenshot({ path: path.join(dir, `430-${theme}-graph.png`) });
      const miss = await api(page, (t) => t.view('graph').cache.notable.find((v) => v.kind === 'miss' && v.cause === 'unknown').n);
      await page.evaluate((n) => { const t = document.querySelector('bx-trace'); t.select(`call:${n}`); t.testApi().view('graph').center(n, 24); t.show('inspector'); }, miss);
      await until(page, (t, n) => t.view('inspector')?.n === n && t.view('inspector')?.loaded, miss, 'the miss at 430 px');
      await sleep(400);
      await page.screenshot({ path: path.join(dir, `430-${theme}-miss.png`) });
      await page.evaluate(async () => { const t = document.querySelector('bx-trace'); const c = await t.dbg.src.whole(150); const e = c.request.recipe.find((x) => x.kind === 'sys.base'); t.why({ call: 150, part: e.h, start: 40, end: 120 }); });
      await until(page, (t) => t.active.side === 'analyses' && t.view('analyses')?.element?.ask?.length, null, 'the Why form at 430 px');
      await sleep(300);
      const ew = await api(page, (t) => t.view('analyses').element.ask);
      const want = await page.evaluate(async () => { const t = document.querySelector('bx-trace'); const c = await t.dbg.src.whole(150); const h = c.request.recipe.find((x) => x.kind === 'sys.base').h; return (await t.dbg.src.parts({ hashes: [h] })).parts[0].text.slice(40, 120); });
      c.check(ew.length === 1 && ew[0].text === want, `at 430 px (${theme}) the Why form shows the words it is about: "${want.slice(0, 50)}…"`);
      await page.screenshot({ path: path.join(dir, `430-${theme}-why.png`) });
      await closeCtx(ctx, page);
    }

    // ---- the screenshot set ------------------------------------------------------------------
    for (const size of [[2560, 1440, 1.5], [1440, 900, 1]]) for (const theme of ['dark', 'light']) await scenarioShots(browser, dir, size, theme, c);
    if (process.env.TRACE_SHOTS) { // a passing --all run's directory is removed: the evidence is copied out
      fs.mkdirSync(process.env.TRACE_SHOTS, { recursive: true });
      for (const f of fs.readdirSync(dir)) fs.copyFileSync(path.join(dir, f), path.join(process.env.TRACE_SHOTS, f));
      fs.copyFileSync(path.join(OUT, 'traceDebug.txt'), path.join(process.env.TRACE_SHOTS, 'traceDebug.txt'));
    }
    log(`traceDebug: screenshots in ${dir}`);
  }
  c.done();
}

module.exports = { traceDebug };
