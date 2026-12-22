// hack/ui-harness/passes/mediareal.js — D398 against REAL coding agents:
// each looks at one PNG made here (three squares: red, green, blue), and
// what came over the wire, what its line and card say and whether it saw
// the picture is written down. Manual, never scripted: it needs an endpoint.
//
//   MEDIA_REAL_BASE / _MODEL / _KEYFILE   an OpenAI-compatible upstream whose
//        model takes images, and a file holding its key: xbind reads it (the
//        connector's host file names the path), nothing here opens it
//   MEDIA_REAL_ONLY   a comma list of opencode, codex, xbin, agtt, fake
//
//   MEDIA_REAL_OUT=<dir> HARNESS_ISOLATE=1 HARNESS_XBIN_AGENT=own PORT=… \
//     hack/ui-harness/run.sh --keep mediaReal
//
// opencode, codex and xbin run in a tile's sandbox with no network but the
// connector; agtt is a chat of the seeded agent template on it. `fake`: the
// provider "fake" of an instance started without --isolate, whose
// XBIN_AGENT_FAKE is a real adapter (Claude Code's, on an Anthropic endpoint
// of the caller's own on this machine: the connector serves none).
const fs = require('fs');
const path = require('path');
const zlib = require('zlib');
const { URL, OUT, login, closeCtx, openShell, usePersonalScreen, openTile, settle, sleep, fr, checker, log } = require('../lib');

const TILE = 'apps/crawler';
const FRAME = `bx-frame[src="${TILE}"]`;
const API = `${URL}/api/xbin`;
const enc = encodeURIComponent;
const DIR = process.env.MEDIA_REAL_OUT || path.join(OUT, 'mediareal');
const ASK = (p) => `Look at the image file ${p} with your tool that reads or views an image file (do not use a shell command or a script). It shows three squares. Then answer with only their colours, left to right.`;
const SAW = /red[\s,;*a-z]*green[\s,;*a-z]*blue/i;

function picture() {
  const w = 640, h = 240, raw = Buffer.alloc((w * 3 + 1) * h, 255);
  for (let y = 0; y < h; y++) {
    raw[y * (w * 3 + 1)] = 0;
    for (let s = 0; s < 3; s++) if (y >= 40 && y < 200) for (let x = 40 + s * 200; x < 200 + s * 200; x++) for (let c = 0; c < 3; c++) raw[y * (w * 3 + 1) + 1 + x * 3 + c] = c === s ? 210 : 20;
  }
  const chunk = (t, d) => { const n = Buffer.alloc(4), c = Buffer.alloc(4), td = Buffer.concat([Buffer.from(t), d]); n.writeUInt32BE(d.length); c.writeUInt32BE(zlib.crc32(td)); return Buffer.concat([n, td, c]); };
  const ih = Buffer.alloc(13); ih.writeUInt32BE(w, 0); ih.writeUInt32BE(h, 4); ih[8] = 8; ih[9] = 2;
  return Buffer.concat([Buffer.from('\x89PNG\r\n\x1a\n', 'latin1'), chunk('IHDR', ih), chunk('IDAT', zlib.deflateSync(raw)), chunk('IEND', Buffer.alloc(0))]);
}
// events with their long strings cut, so what is kept shows the shape
const short = (v) => (typeof v === 'string' ? (v.length > 400 ? `${v.slice(0, 60)}… [${v.length} chars]` : v) : Array.isArray(v) ? v.map(short) : v && typeof v === 'object' ? Object.fromEntries(Object.entries(v).map(([k, x]) => [k, short(x)])) : v);
async function until(fn, label, timeout) {
  const end = Date.now() + timeout;
  for (;;) { const v = await Promise.resolve().then(fn).catch(() => null); if (v) return v; if (Date.now() > end) throw new Error(`timed out: ${label}`); await sleep(500); }
}

async function session(page, ctx, provider, check) {
  const j = async (m, p, data) => { const r = await ctx.request.fetch(API + p, { method: m, ...(data ? { data } : {}), failOnStatusCode: false }); return { status: r.status(), data: await r.json().catch(() => null) }; };
  const o = await j('POST', '/term/sessions', { cwd: TILE, kind: 'agent', provider, ...(provider === 'fake' ? {} : { net: 'none' }), ...(provider === 'codex' || provider === 'opencode' ? { llm: 'connector' } : {}) });
  if (o.status !== 200) { check(false, `${provider}: did not open: ${o.status} ${JSON.stringify(o.data).slice(0, 300)}`); return; }
  const id = o.data.id;
  const events = async () => ((await j('GET', `/term/sessions/${enc(id)}/events`)).data || {}).events || [];
  const last = (evs) => evs.filter((e) => e.type === 'status' && e.data.status).map((e) => e.data).at(-1) || {};
  const save = (evs) => fs.writeFileSync(path.join(DIR, `${provider}.json`), JSON.stringify(evs.map((e) => ({ seq: e.seq, type: e.type, data: short(e.data) })), null, 1));
  try {
    await until(async () => ['idle', 'error', 'exited'].includes(last(await events()).status), `${provider} idle`, 240000);
    const p = await j('POST', `/term/sessions/${enc(id)}/prompt`, { text: ASK('shots/squares.png') });
    if (p.status !== 200) throw new Error(`the prompt: ${p.status} ${JSON.stringify(p.data).slice(0, 300)}`);
    const answered = new Set();
    await until(async () => {
      const evs = await events();
      for (const e of evs) if (e.type === 'permission.request' && !answered.has(e.data.pid)) { answered.add(e.data.pid); const a = e.data.options.find((x) => x.kind === 'allow_once'); if (a) await j('POST', `/term/sessions/${enc(id)}/permissions/${enc(e.data.pid)}`, { optionId: a.optionId }); }
      return evs.some((e) => e.type === 'turn.end');
    }, `${provider}'s turn`, 360000);
    const evs = await events();
    save(evs);
    const end = evs.find((e) => e.type === 'turn.end').data;
    const said = evs.filter((e) => e.type === 'message.delta' && e.data.role !== 'user').map((e) => e.data.text).join('').trim();
    const calls = evs.filter((e) => e.type === 'tool.call' || e.type === 'tool.update').map((e) => ({ t: e.type, ...short(e.data) }));
    log(`media-real ${provider}: end ${JSON.stringify(short(end))}; said ${JSON.stringify(said.slice(-300))}`);
    log(`media-real ${provider}: calls ${JSON.stringify(calls).slice(0, 3500)}`);
    check(!end.error, `${provider}: its turn ended without an error (${end.error || end.stopReason})`);
    check(SAW.test(said), `${provider}: the model saw the picture (${said.slice(-120).replace(/\s+/g, ' ')})`);
    // the Agent tab on it
    await fr(page, TILE, (f, t, s) => f.open({ session: s }), id);
    await until(() => fr(page, TILE, (f, t, s) => f.agent()?.sessionId === s && f.agent().blocks.some((b) => b.kind === 'turn'), id), 'its tab', 30000);
    const card = page.locator(`${FRAME} bx-agent:visible .bxc-tool:has(> summary bx-icon[name="photo"])`).last();
    await card.waitFor({ timeout: 10000 }).catch(() => {});
    if (!(await card.count())) { check(false, `${provider}: no line of an image read (${calls.map((c) => `${c.kind || ''}:${c.title || ''}`).join(' | ').slice(0, 300)})`); return; }
    await card.locator('summary').click();
    await settle(page); await sleep(500);
    const line = (await card.locator('summary').innerText()).replace(/\s+/g, ' ').trim();
    const facts = (await card.locator('.bxc-imfacts').first().innerText().catch(() => '')).replace(/\s+/g, ' ').trim();
    const pic = await card.locator('.bxc-shotb bx-chat-image[data-state="ok"]').count();
    await page.screenshot({ path: path.join(DIR, `${provider}.png`) });
    log(`media-real ${provider}: line "${line}"; card "${facts}"; preview drawn: ${pic}`);
    const sent = calls.some((c) => (c.content || []).some((x) => x.content?.type === 'image'));
    check(sent ? pic === 1 && /As the agent saw it/.test(facts) && /640 × 240/.test(line) : pic === 0 && /Only the path was reported/.test(facts), `${provider}: ${sent ? 'the picture came: the line, the preview, "As the agent saw it"' : 'no picture came: a path alone, said so'} ("${line}"; "${facts}")`);
    check(!calls.some((c) => JSON.stringify(c.rawOutput || '').includes('iVBOR')), `${provider}: the picture is not in rawOutput too`);
  } catch (e) {
    save(await events());
    check(false, `${provider}: ${e.message}`);
  } finally { await j('DELETE', `/term/sessions/${enc(id)}`); }
}

async function agtt(page, ctx, check, model, png) {
  const post = (p, data) => ctx.request.post(API + p, { data, failOnStatusCode: false });
  const b = await post('/bindings', { component: 'apps/agent', slot: 'llm', providers: ['xbin:llm'] });
  log(`media-real agtt: the llm slot bound to xbin:llm: ${b.status()} ${(await b.text()).slice(0, 200)}`);
  await page.goto(`${URL}/c/apps/agent/`);
  await page.waitForSelector('#msg', { timeout: 60000 });
  const ref = await until(() => page.evaluate(async (m) => {
    const l = await (await xbin.fetch(`/api/${xbin.self}/models`)).json();
    const x = (l.data || []).find((y) => String(y.ref || y.id).includes(m));
    return x ? x.ref || x.id : null;
  }, model), 'the model in its list', 60000);
  await page.evaluate(async (r) => { const b = `/api/${xbin.self}/config`; const c = await (await xbin.fetch(b)).json(); c.model = r; await xbin.fetch(b, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(c) }); }, ref);
  await page.reload();
  await page.waitForSelector('#tset', { timeout: 60000 }); // (the page is up: a key pressed before is nobody's)
  await page.fill('#msg', 'Say only: ready.');
  await page.press('#msg', 'Enter');
  await until(() => page.locator('#timeline .msg.assistant:not(.live)').count(), 'its first answer', 180000);
  const up = await page.evaluate(async (b64) => {
    const run = new URLSearchParams(location.hash.slice(1)).get('c');
    const r = await xbin.fetch(`/api/${xbin.self}/runs/${run}/upload?name=squares.png`, { method: 'PUT', headers: { 'Content-Type': 'image/png' }, body: Uint8Array.from(atob(b64), (c) => c.charCodeAt(0)) });
    return { run, status: r.status };
  }, png.toString('base64'));
  const n = await page.locator('#timeline .msg.assistant:not(.live)').count();
  await page.fill('#msg', 'Look at squares.png with your file_view tool. It shows three squares. Then answer with only their colours, left to right.');
  await page.press('#msg', 'Enter');
  await until(async () => (await page.locator('#timeline .tcard[data-tool="file_view"].done').count()) && (await page.locator('#timeline .msg.assistant:not(.live)').count()) > n, 'its answer', 240000);
  await sleep(1500);
  const v = await page.evaluate(async (r) => (await xbin.fetch(`/api/${xbin.self}/runs/${r}/view`)).json(), up.run);
  fs.writeFileSync(path.join(DIR, 'agtt.json'), JSON.stringify(v.messages.map(short), null, 1));
  const row = v.messages.find((m) => m.name === 'file_view' && m.images);
  const said = v.messages.filter((m) => m.role === 'assistant' && m.content).at(-1).content;
  const card = page.locator('#timeline .tcard[data-tool="file_view"]').last();
  await card.locator('summary').click();
  await card.locator('.bxc-shotb bx-chat-image[data-state="ok"]').waitFor({ timeout: 15000 }).catch(() => {});
  const line = (await card.locator('summary').innerText()).replace(/\s+/g, ' ').trim(), facts = (await card.locator('.bxc-imfacts').first().innerText().catch(() => '')).replace(/\s+/g, ' ').trim();
  await page.screenshot({ path: path.join(DIR, 'agtt.png') });
  log(`media-real agtt: ${JSON.stringify(row && row.images)}; said "${said}"; line "${line}"; card "${facts}"`);
  check(!!row && !row.images[0].unseen && row.images[0].version === 1, `agtt: the row says what the request carried (${JSON.stringify(row && row.images)})`);
  check(/As the agent saw it/.test(facts) && /640 × 240/.test(line), `agtt: the line and the preview ("${line}"; "${facts}")`);
  check(SAW.test(said), `agtt: the model saw the picture (${said.slice(-120)})`);
}

async function mediaReal(browser) {
  const { check, skip, done } = checker('media-real');
  const real = { base: process.env.MEDIA_REAL_BASE, model: process.env.MEDIA_REAL_MODEL, keyFile: process.env.MEDIA_REAL_KEYFILE };
  const only = (process.env.MEDIA_REAL_ONLY || 'opencode,codex,xbin,agtt').split(',');
  if (!only.includes('fake') && (!real.base || !real.model || !real.keyFile)) { skip('no MEDIA_REAL_BASE/_MODEL/_KEYFILE: this run is manual'); return done(); }
  fs.mkdirSync(DIR, { recursive: true });
  if (real.base) fs.writeFileSync(process.env.LLM_HOST_FILE, JSON.stringify({ upstreams: { real: { baseURL: real.base, keyFile: path.resolve(real.keyFile), models: [real.model], private: true } }, concurrency: 4, defaults: { model: `real/${real.model}` }, quotas: { default: { tokensPerDay: 1500000 } } }));
  const png = picture();
  fs.mkdirSync(path.join(process.env.WS, TILE, 'shots'), { recursive: true });
  fs.writeFileSync(path.join(process.env.WS, TILE, 'shots/squares.png'), png);
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1920, height: 1080 } });
  try {
    if (real.base) await until(async () => JSON.stringify(await (await ctx.request.get(`${API}/llm/v1/models`)).json()).includes(real.model), 'the connector lists the model', 60000);
    await openShell(page);
    await usePersonalScreen(page);
    await openTile(page, TILE);
    await fr(page, TILE, (f) => f.open('term'));
    await fr(page, TILE, (f, t, b) => f.setPop(b), { x: 420, y: 40, w: 1000, h: 1000 });
    for (const p of only) if (p !== 'agtt') await session(page, ctx, p, check);
    if (only.includes('agtt')) await agtt(page, ctx, check, real.model, png).catch(async (e) => {
      await page.screenshot({ path: path.join(DIR, 'agtt-failed.png') }).catch(() => {});
      check(false, `agtt: ${e.message}: ${(await page.locator('#timeline').innerText().catch(() => '')).slice(-400)}`);
    });
  } finally { await closeCtx(ctx, page).catch(() => {}); }
  return done();
}

module.exports = { mediaReal };
