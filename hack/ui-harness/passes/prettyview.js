// hack/ui-harness/passes/prettyview.js — "Show Pretty" (D364): the chat
// kit's viewer (/vendor/chat/pretty.js) opened from the debugger kit
// (web/trace/, mounted on a synthetic trajectory inside a real page of the
// instance, as tracedebug.js mounts it) and from the kit's tool card (the
// card the Agent tab draws; agentTab opens it in the tab itself).
//
// Asserting, at 1440×900 and at 430×900 (the iOS app's web view: taps, no
// hover), in both themes: from a request's part (an instruction file whose
// text starts "# AGENTS.md") the pop-up shows a real heading element, Raw
// shows the text as sent, Esc closes it and focus is back on the button;
// from the Prompts view's tool definition, the tool's name as a heading
// and its parameters as a table; from a tool card, the arguments' JSON in
// a string laid out and the result's markdown rendered; a hostile string
// reaches the page as text (no script, no image, no unsafe link).
// [budget] (alone in --all, needs.js): the open of the largest synthetic
// request — a 200k-token body, as tracedebug's — painted ≤ 250 ms.
// Screenshots: OUT/prettyview/.
const fs = require('fs');
const path = require('path');
const { URL, OUT, login, closeCtx, checker, log, sleep } = require('../lib');

const PAGE = '/xbin/devices';
const PART = process.env.HARNESS_PART || ''; // 1440 | 430 | budget (unset: all, as by hand)

// the debugger kit on a synthetic source, in a page of the instance (tracedebug.js mount, without its timings)
async function mount(page, o = {}) {
  await page.evaluate(async (o) => {
    document.body.innerHTML = '<div id="dbg" style="position:fixed;inset:0;z-index:50"></div>';
    const { SynthSource } = await import('/vendor/trace/sources/synth.js');
    const kit = await import('/vendor/trace/kit.js');
    const src = SynthSource({ seed: 7, calls: o.calls || 60, budget: o.budget || 40000, scale: o.scale || 1 });
    window.__src = src;
    const host = { id: 'xbind', me: 'admin', role: 'owner', close() {}, link: (r) => `#sel=${r}`, copy: (s) => { window.__copied = s; } };
    window.__dbg = kit.createDebugger({ el: document.getElementById('dbg'), source: src, host });
  }, o);
}
const run = (page, js) => page.evaluate(`(() => { const t = document.querySelector('bx-trace'); ${js} })()`);
async function until(page, expr, label, timeout = 15000) {
  const t0 = Date.now();
  for (;;) {
    if (await page.evaluate(`(() => { try { return !!(${expr}); } catch { return false; } })()`)) return;
    if (Date.now() - t0 > timeout) throw new Error(`waiting for ${label}: ${timeout} ms`);
    await sleep(25);
  }
}
const frames = (page, n = 2) => page.evaluate((n) => new Promise((r) => { let k = 0; const f = () => (++k >= n ? r() : requestAnimationFrame(f)); requestAnimationFrame(f); }), n);
// the element focus is on, through shadow roots: does it carry data-pretty?
const focusOnPretty = (page) => page.evaluate(() => { let a = document.activeElement; while (a && a.shadowRoot && a.shadowRoot.activeElement) a = a.shadowRoot.activeElement; return !!a && a.hasAttribute('data-pretty'); });
// what the pop-up holds that must never be there: live markup from the text, a fetched image, an unsafe link
const unsafeIn = (page) => page.evaluate(() => {
  const r = document.querySelector('[data-bx-pretty]')?.shadowRoot;
  if (!r) return 'no pop-up';
  const bad = [...r.querySelectorAll('script, img, iframe, object, embed, svg, form, input')].map((e) => e.tagName);
  for (const a of r.querySelectorAll('a[href]')) if (!/^(https?:|mailto:|#|\/)/i.test(a.getAttribute('href').replace(/[\t\n\r]/g, '').trim()) && /:/.test(a.getAttribute('href'))) bad.push(`a ${a.getAttribute('href')}`);
  for (const e of r.querySelectorAll('*')) for (const at of e.getAttributeNames()) if (/^on/i.test(at)) bad.push(`${e.tagName} ${at}`);
  return bad.join(', ');
});

// a part of a kind in some call of the synthetic trajectory: {n, h}
const partOf = (page, kind) => page.evaluate((kind) => {
  for (let n = 1; n <= 60; n++) {
    const c = window.__src.sync.call({ n });
    const e = c && c.request.recipe.find((x) => x.kind === kind);
    if (e) return { n, h: e.h };
  }
  return null;
}, kind);

// the kit's tool card (what the Agent tab draws) with a call whose arguments hold JSON in a string, a markdown
// result and a hostile string, rendered into the page the way a host renders it
async function card(page, long) {
  await page.evaluate(async (long) => {
    const { html, render } = await import('/vendor/lit-all.min.js');
    const { toolView } = await import('/vendor/chat/cards.js');
    const { chatCssText } = await import('/vendor/chat/css.js');
    const st = document.createElement('style');
    st.textContent = chatCssText;
    document.head.append(st);
    document.body.innerHTML = '<div id="card" style="position:fixed;inset:0;padding:16px;overflow:auto;background:var(--bx-bg)"></div>';
    const open = new Map();
    const el = document.getElementById('card');
    const b = {
      kind: 'tool', id: 'c1', name: 'write_note', state: 'done',
      args: { path: 'notes/plan.md', options: '{"mode":"append","tags":["design","d364"]}', body: '# Plan\n\nRead **first**.\n\n<script>window.__pwned = 1</script> ![x](https://example.invalid/x.png) [bad](<java\tscript:alert(1)>)', short: '**bold** <img src=x onerror="window.__pwned = 1"> [bad](javascript:alert(1))',
        ...(long ? { log: 'a line\n'.repeat(20) } : {}) }, // (past D399's 16 lines: the card keeps its Show Pretty)
      result: long ? '## Done\n\n- wrote `notes/plan.md`\n- 2 tags' : 'done',
      rec: { id: 'c1', kind: 'other', title: 'Write a note', status: 'completed' },
    };
    const ctx = { isOpen: (x, s, d) => (open.has(x.id + s) ? open.get(x.id + s) : d), setOpen: (x, s, v) => { open.set(x.id + s, v); paint(); }, copy: () => {} };
    const paint = () => render(toolView(b, ctx), el);
    open.set('c1body', true);
    paint();
  }, long);
}

async function views(browser, c, dir, [w, h], theme) {
  const tag = `${w}-${theme}`;
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: w, height: h }, colorScheme: theme, hasTouch: w < 600 });
  await page.goto(`${URL}${PAGE}`);
  await mount(page);
  await until(page, "document.querySelector('bx-trace')?.testApi?.().phase === 'ready'", 'the debugger ready');
  const tap = (loc) => (w < 600 ? loc.tap() : loc.click());
  const dlg = page.locator('[data-bx-pretty] dialog[open]');

  // ---- a request's part: an instruction file, "# AGENTS.md" ----
  const p = await partOf(page, 'instr.file');
  c.check(!!p, `${tag}: the synthetic trajectory has an instruction file (${JSON.stringify(p)})`);
  await run(page, `t.select('call:${p.n}'); t.dbg.cur = ${p.n}; t.select('part:${p.h}'); t.show('inspector');`);
  const btn = page.locator(`.vw[data-view=inspector] .pr[data-h="${p.h}"] .acts [data-pretty]`).first();
  await btn.waitFor({ timeout: 10000 });
  c.check((await btn.innerText()).trim() === 'Show Pretty', `${tag}: the part's button says "Show Pretty", beside Copy text`);
  await tap(btn);
  await dlg.waitFor({ timeout: 5000 });
  await page.locator('[data-bx-pretty] .pv .md h1').first().waitFor({ timeout: 5000 }).catch(() => {});
  const h1 = await page.locator('[data-bx-pretty] .pv .md h1').allInnerTexts();
  c.check(h1.includes('AGENTS.md'), `${tag}: a "# AGENTS.md" in the prompt is a real heading element in the pop-up (${JSON.stringify(h1)})`);
  const box = await dlg.boundingBox();
  c.check(box && box.width <= w && box.x >= 0 && box.height <= h, `${tag}: the pop-up fits the viewport (${JSON.stringify(box)})`);
  await frames(page, 3);
  await page.screenshot({ path: path.join(dir, `${tag}-part.png`) });
  await tap(dlg.locator('button.vr'));
  const raw = await dlg.locator('pre.raw').innerText();
  c.check(raw.startsWith('# AGENTS.md'), `${tag}: Raw shows the text as sent (${JSON.stringify(raw.slice(0, 40))})`);
  c.check((await dlg.locator('button.vr').getAttribute('aria-pressed')) === 'true', `${tag}: …and says it is pressed`);
  await page.screenshot({ path: path.join(dir, `${tag}-raw.png`) });
  await page.keyboard.press('Escape');
  await page.locator('[data-bx-pretty]').waitFor({ state: 'detached', timeout: 3000 }).catch(() => {});
  c.check(await page.locator('[data-bx-pretty]').count() === 0, `${tag}: Esc closes it`);
  c.check(await focusOnPretty(page), `${tag}: …and focus is back on the button that opened it`);

  // ---- a tool definition in the Prompts view ----
  const td = await partOf(page, 'tool.def');
  await run(page, `t.show('prompts'); t.select('call:${td.n}');`);
  const row = page.locator(`.vw[data-view=prompts] .sec2[data-h="${td.h}"] > .ln`).first();
  await row.waitFor({ timeout: 10000 });
  await tap(row); // the section opens
  const tb = page.locator(`.vw[data-view=prompts] .sec2[data-h="${td.h}"] .body2 [data-pretty]`).first();
  await tb.waitFor({ timeout: 10000 });
  await tap(tb);
  await dlg.waitFor({ timeout: 5000 });
  await page.locator('[data-bx-pretty] table.sc').first().waitFor({ timeout: 5000 }).catch(() => {});
  const rows = await page.locator('[data-bx-pretty] table.sc tr').count();
  const name = (await page.locator('[data-bx-pretty] .pv .h').first().innerText().catch(() => '')).trim();
  c.check(rows >= 2 && !!name, `${tag}: a tool definition: its name (${name}) as the heading, its parameters as a table (${rows - 1} rows)`);
  await page.screenshot({ path: path.join(dir, `${tag}-tool.png`) });
  await tap(dlg.locator('button.x'));
  c.check(await page.locator('[data-bx-pretty]').count() === 0, `${tag}: Close closes it`);

  // ---- the kit's tool card: arguments with JSON in a string, a markdown result, a hostile string ----
  // small, it is laid out in the card itself (D399): the same hostile strings, the same hardened renderer
  await card(page, false);
  const inl = page.locator('#card [data-inline] .pv').first();
  await inl.waitFor({ timeout: 5000 });
  const live = await inl.evaluate((e) => [...e.querySelectorAll('script, img, iframe, a[href^="java"]')].map((x) => x.tagName).join(','));
  c.check(live === '' && (await inl.locator('strong').allInnerTexts()).includes('bold') && !(await page.evaluate(() => window.__pwned)), `${tag}: a small call laid out in its card: a hostile argument is text there too (${live || 'none'})`);
  await page.screenshot({ path: path.join(dir, `${tag}-inline.png`) });
  await card(page, true);
  const cb = page.locator('#card .bxc-metarow [data-pretty]').first();
  await cb.waitFor({ timeout: 5000 });
  await tap(cb);
  await dlg.waitFor({ timeout: 5000 });
  const chips = await page.locator('[data-bx-pretty] .pv .chip').allInnerTexts();
  c.check(chips.some((x) => /json in a string/i.test(x)), `${tag}: a tool call's argument that is JSON in a string is laid out and marked (${JSON.stringify(chips)})`);
  const h2 = await page.locator('[data-bx-pretty] .pv .md h2').allInnerTexts();
  c.check(h2.includes('Done'), `${tag}: its result's markdown rendered (${JSON.stringify(h2)})`);
  const bad = await unsafeIn(page);
  c.check(bad === '' && !(await page.evaluate(() => window.__pwned)), `${tag}: a hostile argument is text: no script, no image, no unsafe link (${bad || 'none'})`);
  await page.screenshot({ path: path.join(dir, `${tag}-card.png`) });
  await page.keyboard.press('Escape');
  c.check(await page.locator('[data-bx-pretty]').count() === 0 && await focusOnPretty(page), `${tag}: Esc closes the card's pop-up, focus back on its button`);
  await closeCtx(ctx, page);
}

async function budget(browser, c, dir) {
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
  await page.goto(`${URL}${PAGE}`);
  await mount(page, { calls: 400, budget: 200000, scale: 4 });
  await until(page, "document.querySelector('bx-trace')?.testApi?.().phase === 'ready'", 'the debugger ready (200k)', 30000);
  const r = await page.evaluate(async () => {
    const src = window.__src;
    let best = null;
    for (let n = 1; n <= 400; n++) { const s = src.sync.call({ n }); if (s && (!best || s.request.bodyLen > best.len)) best = { n, len: s.request.bodyLen }; }
    const b = { text: '' }; // the body as sent, read a range at a time as the Wire tab reads it
    for (let off = 0, total = Infinity; off < total;) { const a = src.sync.body({ n: best.n, offset: off, limit: 1 << 20 }); if (a.end <= off) break; b.text += a.text; off = a.end; total = a.total; }
    const { openPretty } = await import('/vendor/chat/pretty.js');
    openPretty('{}').close(); // the module and its CSS once, as a page that has opened one before
    const t = performance.now();
    const h = openPretty(b.text, { title: 'The largest request' });
    const sync = performance.now() - t;
    await new Promise((res) => requestAnimationFrame(() => setTimeout(res, 0)));
    const painted = performance.now() - t;
    const root = document.querySelector('[data-bx-pretty]').shadowRoot;
    const out = { n: best.n, bytes: b.text.length, sync, painted, folds: root.querySelectorAll('details').length, open: root.querySelectorAll('details[open]').length, mds: root.querySelectorAll('.md').length };
    h.close();
    return out;
  });
  c.check(r.bytes > 500000, `the largest synthetic request is a big one: call ${r.n}, ${r.bytes} bytes`);
  c.check(r.painted <= 250, `Show Pretty on it painted in ${r.painted.toFixed(1)} ms (≤ 250; ${r.sync.toFixed(1)} ms to return): ${r.folds} folds, ${r.open} open, ${r.mds} markdown blocks drawn`);
  fs.writeFileSync(path.join(dir, 'budget.json'), JSON.stringify(r, null, 1));
  await closeCtx(ctx, page);
}

async function prettyView(browser) {
  const c = checker('prettyView');
  const dir = path.join(OUT, 'prettyview');
  fs.mkdirSync(dir, { recursive: true });
  if (!PART || PART === '1440') for (const theme of ['dark', 'light']) await views(browser, c, dir, [1440, 900], theme);
  if (!PART || PART === '430') for (const theme of ['dark', 'light']) await views(browser, c, dir, [430, 900], theme);
  if (!PART || PART === 'budget') await budget(browser, c, dir);
  if (process.env.PRETTY_SHOTS) { // a passing --all run's directory is removed: the evidence is copied out
    fs.mkdirSync(process.env.PRETTY_SHOTS, { recursive: true });
    for (const f of fs.readdirSync(dir)) fs.copyFileSync(path.join(dir, f), path.join(process.env.PRETTY_SHOTS, f));
  }
  log(`prettyView: screenshots in ${dir}`);
  c.done();
}

module.exports = { prettyView };
