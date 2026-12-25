// hack/ui-harness/passes/agentmedia.js — the images an agent read (D398)
// and small calls laid out in place (D399), in the Agent tab, the scripted
// agent answering in each adapter's shape (hack/fakeacp `media`):
//   desk   Claude Code's and OpenCode's reads: a thumbnail and the size on
//          the line, a click opens the card on the picture (≤ 260 px) with
//          its facts, a click on it the large view: newer and older by
//          button and arrow, actual size, Esc, Go to the call. The second
//          copy (rawOutput) is not in the log. Codex's and xbin Agent's: no
//          picture, the words that say so, and the tile's file as it is now
//          once asked. An SVG said to be a PNG is never drawn. Recent media:
//          newest first, All / This agent / Sub-agents, the keyboard, a past
//          session's too; none while there is none; a sub-agent's own
//          session (D345) in its parent's. D399: a small JSON answer laid
//          out, Raw and back; a long one keeps Show Pretty; a read's source
//          is never markdown.
//   phone  430 px by touch: the gallery and the large view fit.
//   big    thirty screenshots of 2 MB: what is decoded, how long the page
//          is blocked, what it holds of them (references), what the ring and
//          the kept log hold, Load older. (What it costs on a slow link, and
//          that nothing moves: agentSlowLink.)
// Screenshots: OUT/agentmedia/.
const fs = require('fs');
const path = require('path');
const { URL, OUT, THEME, login, closeCtx, openShell, usePersonalScreen, openTile, settle, sleep, fr, checker, log } = require('../lib');

const TILE = 'apps/crawler';
const FRAME = `bx-frame[src="${TILE}"]`;
const API = `${URL}/api/xbin`;
const enc = encodeURIComponent;
const PART = process.env.HARNESS_PART || '';

async function until(fn, label, timeout = 20000) {
  const end = Date.now() + timeout;
  let err = null;
  for (;;) {
    const v = await Promise.resolve().then(fn).catch((e) => { err = e; return null; });
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out: ${label}${err ? ` (${err.message})` : ''}`);
    await sleep(50);
  }
}

// one page's hands: the active Agent tab, its cards by the call's title
function hands(page, ctx) {
  const ag = (fn, arg) => fr(page, TILE, (f, t, a) => new Function('g', 'a', `return (${a.src})(g, a)`)(f.agent(), a.arg), { src: fn.toString(), arg: arg ?? null });
  const tab = `${FRAME} bx-agent:visible`;
  return {
    ag, tab,
    card: (title) => page.locator(`${tab} .bxc-tool:has(> summary:has-text("${title}"))`).last(),
    row: page.locator(`${tab} .status button[data-media]`),
    gal: page.locator('[data-bx-media] dialog.gallery[open]'),
    big: page.locator('[data-bx-media] dialog.large[open]'),
    sessions: async () => (await ctx.request.get(`${API}/term/sessions?cwd=${enc(TILE)}`)).json(),
    async end() { for (const s of await this.sessions()) await ctx.request.delete(`${URL}/ws/term?session=${enc(s.id)}`); },
    async open(box) {
      await openShell(page);
      await usePersonalScreen(page);
      await openTile(page, TILE);
      await page.locator(`.card[data-path="${TILE}"]`).evaluate((el) => el.scrollIntoView({ block: 'start' })).catch(() => {});
      await fr(page, TILE, (f) => f.open('term'));
      if (box) await fr(page, TILE, (f, t, b) => f.setPop(b), box);
    },
    async start(provider = 'fake') {
      await fr(page, TILE, (f, t, p) => f.startKind('agent', p), provider);
      const id = await until(() => ag((g, p) => (g.provider === p && g.sessionId) || null, provider), `a ${provider} session`);
      await until(() => ag((g) => g.status === 'idle'), 'it idles');
      return id;
    },
    async say(text, timeout = 60000) {
      const n = await ag((g) => g.blocks.filter((b) => b.kind === 'turn').length);
      await ag((g, t) => { g.send(t); return true; }, text);
      await until(() => ag((g, was) => g.blocks.filter((b) => b.kind === 'turn').length > was, n), `"${text}" answered`, timeout);
      await settle(page); // (folded; on the page with the next frame: a turn's last picture and its end may come in one)
    },
  };
}
// a canvas (or an img) holds a picture: more than one colour, in a small sample of it
const painted = (loc) => loc.evaluate((el) => {
  const c = document.createElement('canvas'); c.width = c.height = 16;
  const src = el.matches('canvas, img') ? el : el.querySelector('canvas, img');
  if (!src || !(src.width || src.naturalWidth)) return false;
  const g = c.getContext('2d'); g.drawImage(src, 0, 0, 16, 16);
  return new Set(new Uint32Array(g.getImageData(0, 0, 16, 16).data.buffer)).size > 2;
});

async function desk(browser, check, dir) {
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1920, height: 1080 } });
  const errs = [];
  page.on('pageerror', (e) => errs.push(e.message));
  const h = hands(page, ctx);
  const keep = async (name) => { await settle(page); await page.screenshot({ path: path.join(dir, `${THEME}-${name}.png`) }); };
  const wsdir = process.env.WS ? path.join(process.env.WS, TILE) : '';
  try {
    await h.end();
    await h.open({ x: 420, y: 40, w: 1000, h: 1000 });
    const sid = await h.start();
    check(await h.row.count() === 0, 'no image read yet: no Recent media');
    await h.say('media');

    // ---- the lines ----
    const claude = h.card('board-before.png'), oc = h.card('board-after.jpg');
    await until(() => painted(claude.locator('summary bx-chat-image')), 'Claude\'s thumbnail drawn');
    await until(() => painted(oc.locator('summary bx-chat-image')), 'OpenCode\'s thumbnail drawn');
    const size = (c) => c.locator('summary .bxc-imsize').innerText();
    check(await size(claude) === '1600 × 900' && await size(oc) === '1280 × 800', `each line ends with the picture's size (${await size(claude)}, ${await size(oc)})`);
    const lineH = await claude.locator('summary').evaluate((e) => e.getBoundingClientRect().height);
    const plainH = await h.card('trap.png').locator('summary').evaluate((e) => e.getBoundingClientRect().height);
    check(lineH === plainH, `a line with a picture is no taller than one without (${lineH}, ${plainH})`);
    check(await claude.getAttribute('open') === null, 'calls stay closed');
    await keep('lines');

    // ---- the log: said once ----
    const evs = (await (await ctx.request.get(`${API}/term/sessions/${enc(sid)}/events`)).json()).events; // (as it is kept: without images=ref)
    const up = evs.find((e) => e.type === 'tool.update' && e.data.id === 'm-claude').data;
    const again = up.rawOutput?.[0]?.source;
    check(up.content[0].content.data.length > 1000 && again?.data === '(the bytes in content)' && again.media_type === 'image/png', `the picture is in the log once; the rest of rawOutput stays (${JSON.stringify(up.rawOutput).slice(0, 120)})`);

    // ---- the preview ----
    await claude.locator('summary').click();
    const shot = claude.locator('.bxc-shotb');
    await until(() => painted(shot.locator('bx-chat-image')), 'the preview drawn');
    const box = await shot.boundingBox();
    check(box.height <= 264 && Math.abs(box.width / box.height - 1600 / 900) < 0.05, `the preview: at most 260 px tall, its own shape (${Math.round(box.width)}×${Math.round(box.height)})`);
    const facts = await claude.locator('.bxc-imfacts > span').allInnerTexts();
    check(facts[0] === 'PNG' && facts[1] === '1600 × 900' && /^\d+(\.\d)? (KB|MB|B)$/.test(facts[2]) && facts[3].trim() === 'As the agent saw it', `its facts (${facts.join(' | ')})`);
    await keep('preview');

    // ---- Codex, xbin Agent: a path alone ----
    for (const [name, what] of [['logo.png', 'Codex'], ['icon.png', 'xbin Agent']]) {
      const c = h.card(name);
      check(await c.locator('summary bx-chat-image').count() === 0, `${what}: no picture on the line`);
      await c.locator('summary').click();
      const t = await c.locator('[data-standing="path"]').innerText();
      check(/Only the path was reported, not the picture\./.test(t) && await c.locator('.bxc-seen').count() === 0, `${what}: says only the path was reported (${t.replace(/\s+/g, ' ')})`);
    }
    if (wsdir && fs.existsSync(wsdir)) {
      fs.mkdirSync(path.join(wsdir, 'design'), { recursive: true });
      fs.writeFileSync(path.join(wsdir, 'design/logo.png'), Buffer.from(up.content[0].content.data, 'base64'));
      await h.card('logo.png').locator('[data-now]').click();
      const now = h.card('logo.png').locator('.bxc-shot[data-standing="now"]');
      await until(() => painted(now.locator('bx-chat-image')), 'the file as it is now, drawn');
      check(/The file as it is now/.test(await now.innerText()) && await now.locator('.bxc-seen').count() === 0, 'asked for, the file as it is now, under those words');
      await h.card('icon.png').locator('[data-now]').click();
      await until(async () => /not there now/.test(await h.card('icon.png').locator('[data-standing="path"]').innerText()), 'a file that is gone says so');
      await keep('path-only');
    } else check(false, `the workspace's directory (${wsdir})`);

    // ---- an SVG said to be a PNG ----
    await h.card('trap.png').locator('summary').click();
    await settle(page);
    check(/of a type not drawn here/.test(await h.card('trap.png').innerText()) && await h.card('trap.png').locator('bx-chat-image').count() === 0 && !(await page.evaluate(() => window.__pwned)), 'an SVG said to be a PNG is not drawn');

    // ---- the large view from the card ----
    await shot.click();
    await h.big.waitFor();
    const itself = () => until(() => h.big.locator('.stage img[data-whole="true"]').count(), 'the picture itself, in the place of its copy');
    await itself();
    const nw = await h.big.locator('.stage img').evaluate((i) => [i.naturalWidth, i.naturalHeight, Math.round(i.getBoundingClientRect().width), i.src.slice(0, 22)]);
    check(nw[0] === 1600 && nw[1] === 900 && nw[3] === 'data:image/png;base64,', `the picture itself, whole, as a data: URL (${nw})`);
    const place = () => h.big.locator('[data-place]').innerText();
    const title = () => h.big.locator('.ti').innerText();
    check(await title() === 'shots/board-before.png', `its name, from the tile (${await title()})`);
    const p0 = await place();
    await keep('large');
    await h.big.locator('[data-newer]').click();
    check(await title() === 'shots/board-after.jpg', `Newer: the next one read (${await title()}, ${p0} → ${await place()})`);
    await page.keyboard.press('ArrowRight');
    check(await title() === 'shots/board-before.png', '→ is older');
    await h.big.locator('[data-actual]').click();
    await itself();
    const aw = await h.big.locator('.stage img').evaluate((i) => Math.round(i.getBoundingClientRect().width));
    check(Math.abs(aw - 1600) <= 1, `actual size: a pixel a pixel (${aw})`);
    await page.keyboard.press('Escape');
    await h.big.waitFor({ state: 'detached' });

    // ---- Recent media ----
    const n = Number(await h.row.locator('.n').innerText());
    check(n === 6 && /Recent media/.test(await h.row.innerText()), `Recent media 6: four of its own (two of them a path), two of its sub-agent's (${n})`);
    const pos = await page.evaluate((sel) => { const g = (s) => { let r = null; const w = (x) => { for (const e of x.querySelectorAll('*')) { if (!r && e.matches(s) && e.getClientRects().length) r = e.getBoundingClientRect(); if (e.shadowRoot) w(e.shadowRoot); } }; w(document); return r; }; const a = g('button[data-media]'), b = g('.status button[data-diagnose]'); return [a.right, b.left, a.top, b.top]; });
    check(pos[1] >= pos[0] && pos[1] - pos[0] < 24 && Math.abs(pos[2] - pos[3]) < 3, `it is right beside Diagnose (${pos.map(Math.round)})`);
    await h.row.click();
    await h.gal.waitFor();
    const names = () => h.gal.locator('.it .nm').allInnerTexts();
    const first = await names();
    check(first[0] === 'shots/minimized.png' && first.at(-1) === 'shots/board-before.png', `newest first (${first.join(', ')})`);
    const segs = (await h.gal.locator('.seg button').allInnerTexts()).join(' | ');
    check(segs === 'All 6 | This agent 4 | Sub-agents 2', `its filters (${segs})`);
    await until(async () => { for (const i of await h.gal.locator('.it bx-chat-image').all()) if (!(await painted(i))) return false; return true; }, 'every picture in the gallery drawn');
    await keep('gallery');
    await h.gal.locator('[data-filter=sub]').click();
    const subs = await h.gal.locator('.it').allInnerTexts();
    check(subs.length === 2 && subs.every((t) => /Sub-agent: check floats/.test(t)), `Sub-agents: hers alone, and who (${subs.map((t) => t.replace(/\s+/g, ' ')).join(' ; ')})`);
    await h.gal.locator('[data-filter=own]').click();
    check((await names()).length === 4, 'This agent: its own');
    check(!(await h.gal.innerText()).includes('·'), 'no middot');
    await h.gal.locator('[data-filter=all]').click();
    await h.gal.locator('.it .pic').first().focus();
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('Enter');
    await h.big.waitFor();
    check(await title() === 'shots/float.png', `the keyboard: → and Enter open the next (${await title()})`);
    await page.keyboard.press('Escape');
    await h.big.waitFor({ state: 'detached' });
    check(await h.gal.count() === 1, 'Esc goes back to the gallery');
    await page.keyboard.press('Enter');
    await h.big.waitFor();
    await h.big.locator('[data-goto]').click();
    await h.big.waitFor({ state: 'detached' });
    const at = await until(() => h.card('shots/float.png').evaluate((d) => { const r = d.getBoundingClientRect(); return d.open && r.top > 0 && r.bottom < innerHeight + 400 && d.parentElement.closest('details')?.open ? 'shown' : null; }), 'the call shown, its sub-agent\'s card open');
    check(at === 'shown' && await h.gal.count() === 0, 'Go to the call: the pop-ups close, the call is open in view');
    await keep('goto');

    // ---- D399 ----
    await h.say('media json');
    const small = h.card('crm_get_account');
    await small.locator('summary').click();
    const pv = small.locator('[data-inline]');
    await pv.waitFor();
    const said = (await pv.locator('.pv').allInnerTexts()).join(' ').replace(/\s+/g, ' ');
    check(/account brightwell/.test(said) && /stage renewal/.test(said) && await pv.locator('.pv').count() === 2 && await pv.locator('strong').innerText() === 'Renewal call', `a small JSON answer is laid out in the card (${said})`);
    check(await small.locator('[data-pretty]').count() === 0 && await small.locator('.bxc-raw').count() === 0, 'no Show Pretty, no raw input beside it');
    await small.evaluate((e) => e.scrollIntoView({ block: 'center' }));
    await keep('inline-pretty');
    await small.locator('[data-raw]').click();
    const raw = await small.locator('[data-rawtext]').innerText();
    check(JSON.parse(raw).result.startsWith('{"name":"Brightwell"') && await pv.count() === 0, 'Raw: the arguments and the answer as sent');
    await keep('inline-raw');
    await small.locator('[data-raw]').click();
    await pv.waitFor();
    check(await small.locator('[data-raw]').innerText() === 'Raw', '…and back');
    const long = h.card('crm_list_accounts');
    await long.locator('summary').click();
    await long.locator('.bxc-body').waitFor();
    check(await long.locator('[data-pretty]').count() === 1 && await long.locator('[data-inline]').count() === 0, 'a long answer keeps the Show Pretty button');
    const src = h.card('notes.py');
    await src.locator('summary').click();
    await src.locator('.bxc-body').waitFor();
    check(await src.locator('h1, strong, li, [data-inline]').count() === 0 && /# a comment, not a heading\n\*\*kwargs/.test(await src.locator('.bxc-res').innerText()), 'a read\'s source is verbatim: no heading, no bold');

    // ---- a past session's, read-only ----
    await h.end();
    await until(async () => (await (await ctx.request.get(`${API}/agent/history?cwd=${enc(TILE)}`)).json()).some((r) => r.id === sid), 'its history');
    await fr(page, TILE, (f) => { for (let n = f.tabs.length; n > 0; n--) f.closeTab(0); });
    await until(async () => !(await h.row.count()), 'the window closed with its last tab');
    await fr(page, TILE, (f) => f.open('term'));
    await until(() => fr(page, TILE, (f, t, id) => f.history.some((r) => r.id === id), sid), 'Recent sessions');
    await fr(page, TILE, (f, t, id) => f.openHistory(id), sid);
    await until(async () => (await h.row.count()) === 1 && (await h.row.locator('.n').innerText()) === '6', 'a past session\'s Recent media');
    check(true, 'a past session has them too');

    await kids(h, ctx, check, keep, page);
    check(errs.length === 0, `no page error (${errs.join(' ; ')})`);
  } finally {
    await h.end().catch(() => {});
    await closeCtx(ctx, page).catch(() => {});
  }
}

// a sub-agent that is a session of its own (D345): its pictures in its parent's gallery
async function kids(h, ctx, check, keep, page) {
  const fake = process.env.FAKEOPENAI_ADDR;
  if (!fake) { check(false, 'FAKEOPENAI_ADDR (run.sh sets it): xbin Agent runs on the workspace\'s models'); return; }
  const put = (p, data) => ctx.request.put(API + p, { data });
  await put('/llm/upstreams/agentmedia', { baseURL: `http://${fake}/v1`, key: 'sk-fake-AGENTMEDIA-pass-0000' });
  await put('/llm/config', { defaults: { model: 'agentmedia/fake-chat' } });
  await put('/agent/prefs', { subagents: { on: true, harness: 'fake' } });
  try {
    const pid = await h.start('xbin');
    await h.say('media');
    await h.ag((g) => { g.send('mcp agent_spawn {"task":"media","label":"Look at them","wait":false}'); return true; });
    await until(() => h.ag((g) => g.blocks.some((b) => b.sub && b.sub.state === 'done')), 'the sub-agent is done', 60000);
    await fr(page, TILE, (f, t, id) => f.setActiveTab(f.tabs.findIndex((x) => x.id === id)), pid);
    await h.row.click();
    await h.gal.waitFor();
    await until(async () => /Sub-agents 8/.test(await h.gal.innerText()), 'the sub-agent\'s session read');
    await h.gal.locator('[data-filter=sub]').click();
    const t = (await h.gal.locator('.it').allInnerTexts()).filter((x) => /Sub-agent: Look at them/.test(x)).length;
    check(t === 4, `a sub-agent's own session: its images are in its parent's gallery, by its name (${t}; two more are its own sub-agent's)`);
    await keep('gallery-session-children');
    await page.keyboard.press('Escape');

    // a parent that read none itself: the button is there, without a number, and finds them
    await h.end();
    const p2 = await h.start('xbin');
    check(await h.row.count() === 0, 'nothing read and no sub-agent: no Recent media');
    await h.ag((g) => { g.send('mcp agent_spawn {"task":"media","label":"The only one","wait":false}'); return true; });
    await until(() => h.ag((g) => g.blocks.some((b) => b.sub && b.sub.state === 'done')), 'the second sub-agent is done', 60000);
    await fr(page, TILE, (f, t, id) => f.setActiveTab(f.tabs.findIndex((x) => x.id === id)), p2);
    await h.row.waitFor();
    const bare = (await h.row.innerText()).trim();
    await h.row.click();
    await h.gal.waitFor();
    await until(async () => (await h.gal.locator('.it').count()) === 6, 'its sub-agent\'s pictures');
    check(bare === 'Recent media' && (await h.row.locator('.n').innerText()) === '6', `only its sub-agent's own session has pictures: "${bare}", then 6 once read`);
    await page.keyboard.press('Escape');
  } finally {
    await put('/agent/prefs', { subagents: null });
    await ctx.request.delete(`${API}/llm/upstreams/agentmedia`).catch(() => {});
  }
}

async function phone(browser, check, dir) {
  const D = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 900 } });
  const d = hands(D.page, D.ctx);
  await d.end();
  await d.open();
  const sid = await d.start();
  await d.say('media');
  await closeCtx(D.ctx, D.page);
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 430, height: 932 }, isMobile: true, hasTouch: true });
  const h = hands(page, ctx);
  try {
    await openShell(page);
    await usePersonalScreen(page);
    await openTile(page, TILE);
    await fr(page, TILE, (f, t, id) => f.open({ session: id }), sid);
    await until(async () => (await h.row.count()) === 1, 'Recent media at 430 px');
    await h.row.tap();
    await h.gal.waitFor();
    const fits = async (loc) => { const b = await loc.boundingBox(); return b && b.x >= 0 && b.x + b.width <= 430 && b.y >= 0 && b.y + b.height <= 932; };
    check(await fits(h.gal), 'the gallery fits 430 px');
    const over = await h.gal.locator('.bd').evaluate((e) => e.scrollWidth - e.clientWidth);
    check(over <= 0, `…with nothing to scroll sideways (${over})`);
    await until(() => painted(h.gal.locator('.it bx-chat-image').first()), 'drawn');
    await page.screenshot({ path: path.join(dir, `${THEME}-phone-gallery.png`) });
    await h.gal.locator('.it .pic:not(.none)').first().tap();
    await h.big.waitFor();
    await until(() => painted(h.big.locator('.stage img')), 'large');
    check(await fits(h.big) && await fits(h.big.locator('.stage img')), 'so does the large view, its picture whole');
    await page.screenshot({ path: path.join(dir, `${THEME}-phone-large.png`) });
  } finally {
    await h.end().catch(() => {});
    await closeCtx(ctx, page).catch(() => {});
  }
}

// thirty screenshots of 2 MB
async function big(browser, check, dir) {
  const N = 30;
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1920, height: 1080 } });
  const h = hands(page, ctx);
  try {
    await h.end();
    await h.open({ x: 420, y: 40, w: 1000, h: 1000 });
    await page.evaluate(() => { window.__long = []; new PerformanceObserver((l) => { for (const e of l.getEntries()) window.__long.push(Math.round(e.duration)); }).observe({ entryTypes: ['longtask'] }); });
    const sid = await h.start();
    const t0 = Date.now();
    await h.say(`media big ${N} 2048`, 180000);
    log(`agent-media big: ${N} reads of 2 MB in ${Date.now() - t0} ms`);
    const stats = () => page.evaluate(async () => { const { mediaStats } = await import('/vendor/chat/media.js'); return { decodes: mediaStats.decodes, drawn: [...mediaStats.drawn].reduce((s, e) => s + e.canvas.width * e.canvas.height * 4, 0), pics: mediaStats.drawn.size }; });
    const live = { n: Number(await h.row.locator('.n').innerText()), ...(await stats()), long: await page.evaluate(() => window.__long.splice(0)), heap: await page.evaluate(() => Math.round(performance.memory.usedJSHeapSize / 1e6)) };
    // (a page too slow for the burst misses events the ring has dropped by the time it asks: its transcript has a gap
    // there, and Load older reads them from the kept log — below. The gap may have held no picture, a call's start alone:
    // what must not be is a picture missing with nothing said)
    const gap = await h.ag((g) => g.blocks.some((b) => b.kind === 'gap'));
    check(live.n === N || (gap && live.n < N), `the page that watched it live has all ${N}, but for what a gap in its transcript says it missed (${live.n}${gap ? ', a gap' : ''})`);
    check(live.heap < 200, `…and holds references: ${live.heap} MB of heap, not ${N} × 2.8 MB`);
    check(live.drawn < 4e6, `the transcript's thumbnails hold ${Math.round(live.drawn / 1024)} KB of pixels (${live.pics} drawn, ${live.decodes} decodes)`);
    // what the ring and the kept log still hold
    const tail = await (await ctx.request.get(`${API}/term/sessions/${enc(sid)}/events?limit=200`)).body();
    const p = JSON.parse(tail);
    const pics = (e) => e.data?.content?.[0]?.content?.type === 'image';
    const ring = await (await ctx.request.get(`${API}/term/sessions/${enc(sid)}/events`)).json();
    // the gallery: only what is near the view is decoded
    await h.row.click();
    await h.gal.waitFor();
    await until(() => painted(h.gal.locator('.it bx-chat-image').first()), 'the first drawn', 20000);
    await settle(page);
    const g0 = await stats();
    check(g0.pics < N * 2, `the gallery draws what is near the view: ${g0.pics} pictures, ${(g0.drawn / 1e6).toFixed(1)} MB of pixels, not ${N} × 2.8 MB`);
    await page.screenshot({ path: path.join(dir, `${THEME}-big-gallery.png`) });
    await h.gal.locator('.it').last().scrollIntoViewIfNeeded();
    await until(() => painted(h.gal.locator('.it bx-chat-image').last()), 'the last one, scrolled to', 20000);
    const g1 = await stats();
    check(g1.drawn < 25e6, `scrolled to the end, the ones far above are let go (${(g1.drawn / 1e6).toFixed(1)} MB drawn)`);
    const long = await page.evaluate(() => window.__long.splice(0));
    // what the kept log holds of them, read as a client pages it: with Load older, the gallery has every one
    const press = () => h.gal.evaluate((d) => { const b = d.querySelector('[data-older]:not([disabled])'); b?.click(); return !!b; });
    const still = () => until(async () => !(await h.gal.locator('[data-older][disabled]').count()), 'older read', 30000); // (it reads some by itself as it opens)
    const readAll = async () => { let k = 0; await still(); while (k < 40 && await press()) { k++; await still(); } return k; };
    const kept = new Set();
    for (let before = 0, k = 0; k < 40; k++) {
      const q = JSON.parse(await (await ctx.request.get(`${API}/term/sessions/${enc(sid)}/events?limit=200${before ? `&before=${before}` : ''}`)).body());
      for (const e of q.events) if (pics(e)) kept.add(`shots/${e.data.id}.png`);
      if (!q.hasOlder) break;
      before = q.nextBefore;
    }
    await readAll();
    const has = new Set(await h.gal.locator('.it .nm').allInnerTexts());
    const lost = [...kept].filter((x) => !has.has(x));
    check(kept.size >= 20 && !lost.length, `every picture the kept log holds is in the gallery, a gap's too (${kept.size} kept, ${has.size} shown${lost.length ? `, without ${lost}` : ''})`);
    await h.gal.locator('.it').last().scrollIntoViewIfNeeded();
    // an image whose event the ring dropped is read from the kept log: the oldest it has, large; one that log let go too
    // (over 64 MiB) keeps the copy the page has, and says so
    const large = async (name) => { await h.gal.locator(`.it:has(.nm:text-is("${name}")) .pic`).click(); await h.big.waitFor(); };
    const shown = await h.gal.locator('.it .nm').allInnerTexts(), oldest = shown.filter((x) => kept.has(x)).at(-1);
    await large(oldest);
    await until(() => h.big.locator('.stage img[data-whole="true"]').count(), 'the oldest that is kept, large', 20000);
    check((await h.big.locator('.ti').innerText()) === oldest, `the oldest kept (${oldest}) opens large though the ring let it go`);
    await page.keyboard.press('Escape');
    if (!kept.has(shown.at(-1))) {
      await large(shown.at(-1));
      await until(() => h.big.locator('[data-bad]').count(), 'a picture that is gone says so', 20000);
      check(/no longer kept/.test(await h.big.locator('[data-bad]').innerText()) && await painted(h.big.locator('.stage img')), `one that is no longer kept (${shown.at(-1)}) says so, under the copy the page has`);
      await page.keyboard.press('Escape');
    }
    await page.keyboard.press('Escape');

    // a page opened later: the tail, then Load older (its live events can be held back: the burst below)
    let away = false;
    await page.routeWebSocket(/\/ws\/events/, (ws) => { const s = ws.connectToServer(); s.onMessage((m) => { if (!away) ws.send(m); }); });
    await page.route(/\/events\?since=/, (r) => (away ? r.abort() : r.continue()));
    await page.reload();
    await h.open({ x: 420, y: 40, w: 1000, h: 1000 });
    await fr(page, TILE, (f, t, id) => f.open({ session: id }), sid);
    await until(async () => (await h.row.count()) === 1, 'the tail read again', 30000);
    const tailN = Number(await h.row.locator('.n').innerText());
    await h.row.click();
    await h.gal.waitFor();
    const loads = await readAll();
    const all = await h.gal.locator('.it').count();
    check(all >= 20 && all <= N, `reopened: ${tailN} in the tail, ${all} of ${N} after ${loads} × Load older (the kept log holds 64 MiB)`);
    await page.keyboard.press('Escape');

    // a page that was away for a burst: its transcript has a gap where the ring had moved on; Load older fills it
    await h.end();
    const s2 = await h.start();
    await h.say('media');
    away = true;
    await ctx.request.post(`${API}/term/sessions/${enc(s2)}/prompt`, { data: { text: 'media big 8 2048' } });
    await until(async () => (await (await ctx.request.get(`${API}/term/sessions/${enc(s2)}/events?limit=5`)).json()).events.some((e) => e.type === 'turn.end' && e.data.turn === 2), 'the burst it did not see', 60000);
    away = false;
    await h.say('hello'); // (the next event it hears of says it missed some)
    await until(() => h.ag((g) => g.blocks.some((b) => b.kind === 'gap')), 'back, with a gap', 60000);
    const missed = Number(await h.row.locator('.n').innerText());
    await h.row.click();
    await h.gal.waitFor();
    await readAll();
    const filled = await h.gal.locator('.it').count();
    check(missed < 14 && filled === 14, `a gap's pictures come with Load older (${missed} of 14, then ${filled})`);
    await page.keyboard.press('Escape');
    const out = { live, tailPage: { bytes: tail.length, events: p.events.length, pictures: p.events.filter(pics).length, hasOlder: p.hasOlder }, ring: { events: ring.events.length, pictures: ring.events.filter(pics).length, truncated: ring.truncated },
      gallery: g0, scrolled: g1, longTasks: long, reopened: { tail: tailN, all, loads } };
    fs.writeFileSync(path.join(dir, 'big.json'), JSON.stringify(out, null, 1));
    log(`agent-media big: ${JSON.stringify(out)}`);
    check(Math.max(0, ...live.long, ...long) < 500, `no single stall of half a second (longest ${Math.max(0, ...live.long, ...long)} ms; ${live.long.length + long.length} long tasks)`);
  } finally {
    await h.end().catch(() => {});
    await closeCtx(ctx, page).catch(() => {});
  }
}

async function agentMedia(browser) {
  const { check, skip, done } = checker('agent-media');
  if (process.env.HARNESS_ISOLATE === '1') { skip('the agent passes run unisolated (run.sh): the scripted agent is a host path'); return done(); }
  const dir = process.env.AGENTMEDIA_OUT || path.join(OUT, 'agentmedia'); // (a passing run's own directory is removed: a place to keep its pictures)
  fs.mkdirSync(dir, { recursive: true });
  if (!PART || PART === 'desk') await desk(browser, check, dir);
  if (!PART || PART === 'phone') await phone(browser, check, dir);
  if (!PART || PART === 'big') await big(browser, check, dir);
  return done();
}

module.exports = { agentMedia };
