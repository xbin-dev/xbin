// hack/ui-harness/passes/agenttemplatelight.js — a day's conversation with
// the agent template on a phone's link (D417), as agentslowlink.js has it for
// the Agent tab: the seeded apps/agent against hack/fakeopenai, a long turn
// and eight screenshots of over a megabyte the agent looked at, half of them
// sent by a person, opened over 1.5 Mbit/s with a round trip of 120 ms
// (slowlink.js), the page itself loaded already. In bytes, requests and
// pixels; the times are logged and never asserted.
//   open     the last words are there for at most 120 KB, one page of the
//            conversation asked for, compressed through xbind; the message
//            box is usable before them
//   still    nothing in sight moves as the chips' and lines' pictures come
//   call     an opened call's picture: its box before a byte, a copy in it
//   gallery  Recent media: copies, at most 40 KB each
//   large    the copy at once, the picture itself in its place, in one box;
//            no picture itself asked for until here
// Parts: phone (390 px, touch), desk (1300 px). Screenshots:
// OUT/agenttemplatelight/.
const fs = require('fs');
const path = require('path');
const { URL, OUT, THEME, login, closeCtx, sleep, checker, log, noGocryptfs } = require('../lib');
const { slowLink } = require('../slowlink');

const PHONE_LINK = { kbit: 1500, delay: 60 };
const PICTURES = 8, FIRST = '/view?limit=60&bytes=131072';
const KB = (n) => `${(n / 1024).toFixed(1)} KB`;
const VIEWS = {
  phone: { viewport: { width: 390, height: 844 }, deviceScaleFactor: 3, hasTouch: true }, // (as wide as the shell's frame gives the page; a tile's page says no viewport of its own)
  desk: { viewport: { width: 1300, height: 900 } },
};

async function until(fn, label, timeout = 60000) {
  for (const end = Date.now() + timeout; ;) {
    const v = await fn();
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out: ${label}`);
    await sleep(30);
  }
}

// the conversation, made through the tile's own API by its page: → {run, bytes: what one screenshot weighs}
const make = (page) => page.evaluate(async (n) => {
  const b = `/api/${location.pathname.split('/').slice(2, -1).join('/')}`;
  const call = async (method, p, body, type = 'application/json') => {
    const r = await xbin.fetch(b + p, { method, headers: body === undefined ? {} : { 'Content-Type': type }, body: body === undefined ? undefined : type === 'application/json' ? JSON.stringify(body) : body });
    if (!r.ok) throw new Error(`${method} ${p}: ${r.status} ${await r.text()}`);
    return r.json();
  };
  const idle = async (id, words) => {
    for (let i = 0; i < 600; i++) {
      const v = await call('GET', `/runs/${id}/view?limit=2`);
      if (v.run.status === 'idle' && (v.messages.at(-1) || {}).content?.includes(words)) return;
      await new Promise((r) => setTimeout(r, 100));
    }
    throw new Error(`no "${words}"`);
  };
  await call('PUT', '/config', { ...(await call('GET', '/config')), model: 'fake/fake-chat', maxTurnSteps: 500 });
  const { id } = await call('POST', '/ask', { text: 'long 60', class: 'internal', title: 'A day on the board' });
  await idle(id, 'done: 60 units');
  let bytes = 0;
  for (let k = 1; k <= n; k++) {
    const c = document.createElement('canvas'); c.width = 2400; c.height = 1500;
    const g = c.getContext('2d'); g.fillStyle = '#262832'; g.fillRect(0, 0, 2400, 1500);
    g.fillStyle = '#AAAEBE'; for (let y = 40; y < 1460; y += 34) for (let x = 40; x < 2300; x += 60 + ((x * y * k) % 90)) g.fillRect(x, y, 20 + ((x * k + y) % 40), 14);
    const im = g.createImageData(1200, 750); // (a photograph: its grain is most of a screenshot's weight)
    for (let i = 0; i < im.data.length; i += 4) { const x = (i / 4) % 1200, s = Math.floor(Math.random() * 14); im.data[i] = 60 + x / 8 + s; im.data[i + 1] = 80 + k * 9 + s / 2; im.data[i + 2] = 140 - x / 14 + s; im.data[i + 3] = 255; }
    g.putImageData(im, 600, 375);
    const blob = await new Promise((r) => c.toBlob(r, 'image/png'));
    bytes = blob.size;
    await call('PUT', `/runs/${id}/upload?name=shot-${k}.png`, blob, 'image/png');
    await call('POST', `/runs/${id}/message`, { text: `look at shot-${k}.png`, ...(k % 2 ? {} : { files: [`shot-${k}.png`] }) });
    await idle(id, 'done with file_view');
    // (the next answer is another message)
    await call('POST', `/runs/${id}/message`, { text: `quick ${k}` });
    await idle(id, 'Quick answer.');
  }
  return { run: id, bytes };
}, PICTURES);

// in the page: when `want` stands in the chat (ms from now), and every move of what is in sight while watched
const watcher = (want) => {
  const w = window.__w = { words: 0, composer: 0, moves: [], frames: 0, watch: false };
  const t0 = performance.now();
  let last = new Map();
  w.still = (on) => { last = new Map(); w.moves = []; w.frames = 0; w.watch = on; };
  const tick = () => {
    const sc = document.getElementById('timeline'), ta = document.getElementById('msg');
    if (!w.composer && ta && !ta.disabled) w.composer = performance.now() - t0 || 1;
    if (!w.words && [...sc.querySelectorAll('.msg.assistant')].at(-1)?.textContent.includes(want) && location.hash.startsWith('#c=')) w.words = performance.now() - t0;
    if (w.watch) {
      w.frames++;
      const pops = document.querySelector('[data-bx-media]')?.shadowRoot, now = new Map(), view = sc.getBoundingClientRect();
      for (const e of [...(pops?.querySelector('dialog[open]') ? [] : sc.querySelectorAll(':scope > [data-k], bx-chat-image, .bxc-att-file')), ...(pops ? pops.querySelectorAll('.it, .it bx-chat-image, .stage img') : [])]) {
        const r = e.getBoundingClientRect();
        if (!r.width || (sc.contains(e) && (r.bottom <= view.top || r.top >= view.bottom))) continue; // (out of the reader's sight)
        now.set(e, r);
        const p = last.get(e);
        const d = p ? Math.max(Math.abs(r.x - p.x), Math.abs(r.y - p.y), Math.abs(r.width - p.width), Math.abs(r.height - p.height)) : 0;
        if (d > 0.5) w.moves.push({ at: Math.round(performance.now() - t0), what: `${e.localName}.${e.className}[${e.dataset.k || e.dataset.key || ''}]`, d: Math.round(d * 10) / 10 });
      }
      last = now;
    }
    requestAnimationFrame(tick);
  };
  tick();
};

async function part(browser, name, link, { run, bytes }, check, dir) {
  const ctx = await browser.newContext({ colorScheme: THEME, ...VIEWS[name] });
  const page = await ctx.newPage();
  const errs = [];
  page.on('pageerror', (e) => errs.push(e.message));
  const shoot = (n) => page.screenshot({ path: path.join(dir, `${THEME}-${name}-${n}.png`) });
  const press = (loc) => (name === 'phone' ? loc.tap() : loc.click());
  const still = (on) => page.evaluate((v) => window.__w.still(v), on);
  const moved = async (what) => {
    await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
    const { moves, frames } = await page.evaluate(() => window.__w);
    check(!moves.length && frames > 1, `${name}: ${what}: nothing moved (${frames} frames${moves.length ? `; ${JSON.stringify(moves.slice(0, 4))}` : ''})`);
  };
  try {
    // ---- the page loaded, at full speed, at home ----
    await page.goto(`${link.url}/login`);
    await page.fill('input[name=username]', 'admin'); await page.fill('input[name=password]', 'admin');
    await Promise.all([page.waitForNavigation(), page.click('button')]);
    await page.goto(`${link.url}/c/apps/agent/`);
    await page.waitForSelector(`#runs .run[data-id="${run}"]`, { state: 'attached', timeout: 30000 });
    await page.evaluate(() => Promise.all([import('/vendor/chat/media-view.js'), document.fonts.ready]));
    await page.waitForLoadState('networkidle').catch(() => {});
    const cdp = await ctx.newCDPSession(page);
    await cdp.send('Network.enable');
    const reqs = new Map(); // the tile's own answers (a preflight is none)
    cdp.on('Network.responseReceived', (e) => { const at = e.response.url.indexOf(`/runs/${run}/`); if (at > 0 && e.response.status !== 204) reqs.set(e.requestId, { url: e.response.url.slice(at + `/runs/${run}`.length), enc: e.response.headers['Content-Encoding'] || e.response.headers['content-encoding'] || '', bytes: 0, end: false }); });
    cdp.on('Network.loadingFinished', (e) => { const r = reqs.get(e.requestId); if (r) { r.bytes = e.encodedDataLength; r.end = true; } });
    const asked = (re) => [...reqs.values()].filter((r) => re.test(r.url)), whole = () => asked(/^\/raw\?/), copies = () => asked(/^\/thumb\?/);

    // ---- open ----
    link.slow(PHONE_LINK);
    const d0 = link.down;
    await page.evaluate(`(${watcher})('Quick answer.')`);
    await page.evaluate((id) => { location.hash = `#c=${id}`; }, run);
    const w = await until(() => page.evaluate(() => (window.__w.words ? { words: window.__w.words, composer: window.__w.composer } : null)), 'the last words');
    const down = link.down - d0;
    await still(true);
    log(`agent-template-light ${name}: the last words after ${Math.round(w.words)} ms and ${KB(down)}`);
    check(down <= 120 << 10, `${name}: the last words are there for ${KB(down)} (at most 120 KB)`);
    check(w.composer > 0 && w.composer <= w.words, `${name}: the message box can be typed in before them`);
    const first = asked(/^\/view/);
    check(first.length === 1 && first[0].url === FIRST && first[0].enc === 'gzip', `${name}: one page of it was asked for, compressed through xbind (${JSON.stringify(first)})`);
    await shoot('opened');

    // ---- still ----
    const lines = page.locator('#timeline summary bx-chat-image');
    await until(async () => (await lines.last().getAttribute('data-state')) === 'ok', 'the last screenshot\'s thumbnail');
    await until(() => page.locator('#timeline .bxc-att-file img').count(), 'a sent picture\'s chip');
    await sleep(800); // (what else opening asked for comes in; nothing of it may move the conversation)
    await moved('the pictures of the lines and the chips came');
    log(`agent-template-light ${name}: ${KB(link.down - d0)} once all is quiet, ${reqs.size} answers`);
    check(!whole().length && copies().every((r) => /&fmt=auto$/.test(r.url)), `${name}: no picture itself was asked for (${copies().length} copies)`);

    // ---- call ----
    await still(false);
    const card = page.locator('#timeline .bxc-tool:has(> summary bx-chat-image)').last();
    await press(card.locator('summary'));
    const shotb = card.locator('.bxc-shotb'), pic = shotb.locator('bx-chat-image');
    await shotb.waitFor();
    await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
    const before = await shotb.boundingBox(), empty = !(await shotb.locator('canvas').count());
    await still(true);
    await until(async () => (await pic.getAttribute('data-state')) === 'ok', 'the opened call\'s picture');
    check(empty && Math.abs(before.width / before.height - 1.6) < 0.05 && JSON.stringify(before) === JSON.stringify(await shotb.boundingBox()), `${name}: an opened call's box has the picture's shape before a byte of it, and keeps it (${Math.round(before.width)}×${Math.round(before.height)})`);
    await moved('the opened call\'s picture came');
    await shoot('call');
    await still(false);

    // ---- gallery ----
    const n0 = copies().length, G = '[data-bx-media] dialog.gallery[open]', B = '[data-bx-media] dialog.large[open]';
    await press(page.locator('#head-more'));
    await press(page.locator('[data-action="media"]'));
    await page.locator(G).waitFor();
    await still(true);
    const cells = page.locator(`${G} .it bx-chat-image`);
    await until(async () => (await cells.evaluateAll((es) => es.every((e) => e.getBoundingClientRect().top > innerHeight || e.dataset.state === 'ok'))), 'the ones in view drawn');
    await moved('the gallery\'s pictures came');
    await shoot('gallery');
    const spent = copies().slice(n0), most = Math.max(...copies().map((r) => r.bytes));
    log(`agent-template-light ${name}: gallery ${KB(spent.reduce((n, r) => n + r.bytes, 0))} for ${spent.length} copies of ${await cells.count()}`);
    check(most > 0 && most <= 40 << 10, `${name}: no copy costs more than 40 KB (${KB(most)} of a screenshot of ${KB(bytes)})`);
    check(!whole().length, `${name}: no picture itself was asked for yet`);

    // ---- large ----
    await still(false);
    await press(page.locator(`${G} .it button.pic`).first());
    const img = page.locator(`${B} .stage img`);
    await until(async () => (await img.count()) && (await img.getAttribute('src')).startsWith('data:image/jpeg'), 'the copy, enlarged');
    const early = { whole: await img.getAttribute('data-whole'), box: await img.boundingBox() };
    await still(true);
    await shoot('large-before');
    await until(async () => (await img.getAttribute('data-whole')) === 'true', 'the picture itself');
    check(early.whole === 'false' && (await img.evaluate((i) => i.naturalWidth)) === 2400 && JSON.stringify(await img.boundingBox()) === JSON.stringify(early.box), `${name}: the copy at once, then the picture itself in its place, in the same box`);
    await moved('the picture itself came');
    await shoot('large-after');
    check(whole().length === 1 && whole()[0].bytes > 1 << 20, `${name}: one picture itself was read, the one opened (${whole().map((r) => KB(r.bytes))})`);
    check(!errs.length, `${name}: no page error (${errs.join(' ; ')})`);
  } finally {
    link.slow({});
    await closeCtx(ctx, page).catch(() => {});
  }
}

async function agentTemplateLight(browser) {
  const { check, skip, done } = checker('agent-template-light');
  if (noGocryptfs()) { skip(`apps/agent is held: ${noGocryptfs()}`); return done(); }
  const dir = process.env.AGENTTEMPLATELIGHT_OUT || path.join(OUT, 'agenttemplatelight');
  fs.mkdirSync(dir, { recursive: true });
  const link = await slowLink(+new globalThis.URL(URL).port, +(process.env.PORT || 8697) + 3);
  const { ctx, page } = await login(browser, 'admin', 'admin');
  try {
    await page.goto(`${URL}/c/apps/agent/`);
    await page.waitForSelector('#msg', { timeout: 30000 });
    const made = await make(page);
    check(made.bytes > 1 << 20, `(a screenshot is ${KB(made.bytes)})`);
    for (const name of Object.keys(VIEWS)) if (!process.env.HARNESS_PART || process.env.HARNESS_PART === name) await part(browser, name, link, made, check, dir);
  } finally {
    link.close();
    await closeCtx(ctx, page).catch(() => {});
  }
  return done();
}

module.exports = { agentTemplateLight };
