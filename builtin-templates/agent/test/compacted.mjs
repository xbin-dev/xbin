// compacted.mjs — a compaction's line on both pages (compacted-line.js, model/compacted.js): what it did to the context
// ("41.2k tokens → 14.1k tokens") and Undo — the workspace agent's (ws/page.js) and the template's (chat-kit.js) —
// against the stubbed backends: undone from the line, the dimmed turns are whole again without a reload and the line has
// the figures the other way; disabled where the whole conversation doesn't fit, with why; queued while a turn runs; a
// refusal said on the line; an old step as it was; nothing overflows on a phone.
//
//   node test/compacted.mjs        (needs playwright + a chromium build; SHOTS=<dir> draws the pictures)
import { ORIGIN, STUB, serveTile, launch, checker } from './backend.mjs';
import { openWs, fresh, SESSIONS, FULL, EMPTY } from './ws-stub.mjs';
import { SCENES } from './compacted-seeds.mjs';

const { ok, done } = checker();
const browser = await launch();
const SHOTS = process.env.SHOTS || '';
const until = async (f, ms = 4000) => { for (const t0 = Date.now(); Date.now() - t0 < ms;) { if (await f()) return true; await new Promise((r) => setTimeout(r, 40)); } return false; };
const posts = (page) => page.evaluate(() => window.__calls.filter((c) => c.method === 'POST' && /\/runs\/1\/compact$/.test(c.url)).map((c) => JSON.parse(c.body)));
const shot = async (page, name) => {
  if (!SHOTS) return;
  for (const scheme of ['light', 'dark']) { await page.emulateMedia({ colorScheme: scheme }); await page.waitForTimeout(150); await page.screenshot({ path: `${SHOTS}/${name}-${scheme}.png` }); }
};
// the line: its words, its figures, its button (disabled, its tip) and what else it says
const lineOf = (page) => page.$eval('[data-compaction="5"]', (e) => {
  const q = (s) => e.querySelector(s), b = q('[data-undo]'), t = q('[data-tokens]');
  return { t: e.innerText.replace(/\s+/g, ' ').trim(), figures: t ? t.textContent : '', exact: t ? t.dataset.tip : '', undo: b ? (b.disabled ? 'off' : 'on') : '', why: b ? b.parentElement.dataset.tip || '' : '',
    icon: b ? b.querySelector('bx-icon').getAttribute('name') : '', queued: q('[data-undo-queued]') ? q('[data-undo-queued]').textContent : '', err: q('[role="alert"]') ? q('[role="alert"]').textContent : '',
    wide: e.scrollWidth > e.clientWidth || document.documentElement.scrollWidth > innerWidth, dot: e.textContent.includes('·') };
}).catch(() => null);

// ---- the workspace agent's page -------------------------------------------------------------------

const none = { requests: [], agents: [], briefs: [], plan: [], refusals: [] };
const ws = async (name, { width = 1280, over = {}, ...o } = {}) => {
  const v = SCENES[name]();
  const x = await openWs(browser, { sessions: fresh(SESSIONS).slice(0, 1).map((s) => ({ ...s, status: v.run.status, agents: 0, requests: 0 })), full: FULL, empty: EMPTY, views: { 1: v }, cards: { 1: none }, ...over }, { width, height: 844, marked: true, ...o });
  await x.page.waitForSelector('[data-compaction="5"]');
  return x;
};

for (const width of [390, 1280]) {
  const { ctx, page, errors } = await ws('idle', { width });
  let l = await lineOf(page);
  ok(`${width}: the line says why, what the context came to, and has Undo`, l.t.startsWith('Earlier turns were summarised after 9 hours without activity') && l.figures === '41.2k tokens → 14.1k tokens' && l.undo === 'on' && l.icon === 'undo', JSON.stringify(l));
  ok('…the exact figures in its tip, no middot, nothing too wide', l.exact === 'The context: 41,213 tokens before, 14,102 after' && !l.dot && !l.wide, JSON.stringify(l));
  await shot(page, `page-idle-${width}`);
  const dim = () => page.$$eval('.bxc-row.wsp-sum', (r) => r.length);
  ok('…the turns above it dimmed', (await dim()) > 0);
  await page.click('[data-undo="5"]', { clickCount: 2, delay: 5 }); // a double tap
  ok('Undo: the turns whole again, without a reload', await until(async () => (await dim()) === 0));
  const sent = await posts(page);
  ok('…asked once, by the step', JSON.stringify(sent) === '[{"undo":5}]', JSON.stringify(sent));
  l = await lineOf(page);
  ok('…the line says so, the figures the other way; no Undo, no summary to show', l.t === 'The summary of earlier turns was undone 14.1k tokens → 41.2k tokens' && l.undo === '' && !/Show the/.test(l.t), JSON.stringify(l));
  ok('…the undo\'s own step draws nothing', !(await page.$eval('.wsp-main', (e) => e.innerText)).includes('compaction_undo'));
  await shot(page, `page-undone-${width}`);
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
}
for (const [name, width] of [['asked', 1280], ['budget', 1280], ['budget', 390], ['old', 1280]]) {
  const { ctx, page } = await ws(name, { width });
  const l = await lineOf(page);
  if (name === 'old') ok('a step from before the figures: today\'s, and no Undo', l.figures === '' && l.undo === '' && l.t.includes('985k / 985k'), JSON.stringify(l));
  else ok(`${name}, ${width}: its words and the figures, once`, l.figures === '41.2k tokens → 14.1k tokens' && l.undo === 'on' && !/ \/ /.test(l.t) && !l.wide, JSON.stringify(l));
  await shot(page, `page-${name}-${width}`);
  await ctx.close();
}
for (const width of [390, 1280]) {
  const { ctx, page } = await ws('cannot', { width });
  const l = await lineOf(page);
  ok(`${width}: whole it doesn't fit: Undo is disabled and its tip says so, with the figures`, l.undo === 'off' && l.why === 'The whole conversation would be 86.2k tokens, and its context budget is 60k.', JSON.stringify(l));
  await page.hover('[data-undo="5"]', { force: true });
  await page.waitForTimeout(900);
  await shot(page, `page-disabled-${width}`);
  await ctx.close();
}
for (const width of [390, 1280]) {
  const { ctx, page } = await ws('queued', { width });
  const l = await lineOf(page);
  ok(`${width}: asked for while a turn runs: the line says when`, l.undo === '' && l.queued === 'Will be undone when the turn ends', JSON.stringify(l));
  await shot(page, `page-queued-${width}`);
  await page.evaluate(() => window.__undo(1, 5)); // the turn ended
  ok('…and at its end the turns are whole', await until(async () => (await page.$$('.bxc-row.wsp-sum')).length === 0));
  await ctx.close();
}
{
  const { ctx, page } = await ws('idle', { over: { undoAnswer: { queued: 'true', ok: 'true' } } });
  await page.click('[data-undo="5"]');
  ok('202: the line says it waits', await until(async () => (await lineOf(page)).queued !== ''));
  await ctx.close();
}
{
  const { ctx, page } = await ws('idle', { over: { undoAnswer: { status: 409, error: 'Earlier turns were summarised again since. Undo that first.', code: 'newer' } } });
  await page.click('[data-undo="5"]');
  ok('409: the line says why', await until(async () => (await lineOf(page)).err === 'Earlier turns were summarised again since. Undo that first.'));
  await shot(page, 'page-refused-1280');
  await ctx.close();
}

// ---- the template's page ---------------------------------------------------------------------------

const tile = async (name, width, { access = 'owner' } = {}) => {
  const ctx = await browser.newContext({ viewport: { width, height: 844 }, colorScheme: 'dark' });
  await serveTile(ctx, { realMarked: true });
  const v = SCENES[name]();
  const run = { id: 1, title: 'Late orders', status: v.run.status, parentId: 0, rootId: 1 };
  await ctx.addInitScript(STUB, { runs: [run], views: { 1: { ...v, access, run, config: {}, messages: v.messages.filter((m) => !m.compacted) } } });
  await ctx.addInitScript((all) => {
    let back = null; // what the view holds once it is undone
    const fetch = window.xbin.fetch;
    window.xbin.fetch = async (u, o) => { const r = await fetch(u, o); return back && /\/runs\/1\/view/.test(u) ? window.__json({ ...(await r.json()), ...back }) : r; };
    // as _backend/undo_compact.go: the rows whole, the step saying so, then the events
    window.__route('POST', /\/runs\/(\d+)\/compact$/, (m, o) => {
      const v = all, id = JSON.parse(o.body).undo, st = v.steps.find((s) => s.id === id), d = JSON.parse(st.detail);
      d.undone = { promptTokens: d.afterTokens, afterTokens: d.promptTokens };
      back = { undo: null, messages: v.messages.map((x) => ({ ...x, compacted: false })), steps: [{ ...st, detail: JSON.stringify(d) }] };
      setTimeout(() => { window.__push({ type: 'undo', run: 1, data: { undo: null } }); window.__push({ type: 'resync', run: 1 }); });
      return window.__json({ ok: 'true', undone: 'true' });
    });
  }, v);
  const page = await ctx.newPage();
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(`${ORIGIN}/#c=1`);
  await page.waitForSelector('[data-compaction="5"]');
  return { ctx, page, errors };
};
for (const width of [390, 1280]) {
  const { ctx, page, errors } = await tile('asked', width);
  let l = await lineOf(page);
  ok(`the template's page, ${width}: its words, the figures, Undo`, l.t.startsWith('compacted 4 message(s) into the summary, because you asked') && l.figures === '41.2k tokens → 14.1k tokens' && l.undo === 'on' && !l.wide && !l.dot, JSON.stringify(l));
  await shot(page, `template-asked-${width}`);
  const said = () => page.$eval('#timeline', (e) => e.innerText.includes('Which orders are late'));
  ok('…the summarised turns are not there', !(await said()));
  await page.click('[data-undo="5"]');
  ok('…undone: they are back, without a reload', await until(said));
  l = await lineOf(page);
  ok('…and the line says so', l.t === 'the summary of 4 message(s) was undone 14.1k tokens → 41.2k tokens' && l.undo === '', JSON.stringify(l));
  await shot(page, `template-undone-${width}`);
  ok('no page errors (the template)', errors.length === 0, errors.join(' | '));
  await ctx.close();
}
{
  const { ctx, page } = await tile('cannot', 1280);
  const l = await lineOf(page);
  ok('…not now: disabled, with why', l.undo === 'off' && /^The whole conversation would be 86\.2k tokens/.test(l.why) && l.t.includes('(budget 60k)') && !l.t.includes('in use'), JSON.stringify(l));
  await shot(page, 'template-disabled-1280');
  await ctx.close();
}
{
  const { ctx, page } = await tile('asked', 1280, { access: 'viewer' });
  const l = await lineOf(page);
  ok('…who may only read has the figures and no Undo', l.figures !== '' && l.undo === '', JSON.stringify(l));
  await ctx.close();
}

await browser.close();
done('compacted');
