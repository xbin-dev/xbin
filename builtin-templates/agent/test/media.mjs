// media.mjs — the images an agent looked at (D398), on this agent's page.
//
// The real tile against backend.mjs's fake backend. What it pins: a
// file_view's line ends with the picture and its size, drawn from the
// version the call showed (?v=) though the file is another by now; the card
// opens on the picture as the agent saw it, a click shows it large; a row
// from before versions were kept says it is the file as it is now; a
// version no longer kept says so; a coding agent's read keeps its path
// alone and says so; Recent media beside Diagnose — its filters, a
// subagent's steps read when it opens, Load older, Go to the call; no
// button on a conversation without images, nor on an xbind whose chat kit
// is older, where the cards are as they were.
//
//   node test/media.mjs        (needs playwright + a chromium build)
import { deflateSync, crc32 } from 'node:zlib';
import { mkdirSync } from 'node:fs';
import { ORIGIN, STUB, serveTile, launch, checker, headMenu, headAct, headClose } from './backend.mjs';

const { ok, done } = checker();
const SHOTS = process.env.MEDIA_SHOTS || '';
if (SHOTS) mkdirSync(SHOTS, { recursive: true });

// a PNG of one colour with a stripe
function png(w, h, [r, g, b]) {
  const raw = Buffer.alloc((w * 3 + 1) * h);
  for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) { const i = y * (w * 3 + 1) + 1 + x * 3, on = (y >> 4) % 3 === 0 && x > 20 && x < w - 40; raw[i] = on ? 240 : r; raw[i + 1] = on ? 240 : g; raw[i + 2] = on ? 240 : b; }
  const chunk = (t, d) => { const n = Buffer.alloc(4), c = Buffer.alloc(4), td = Buffer.concat([Buffer.from(t), d]); n.writeUInt32BE(d.length); c.writeUInt32BE(crc32(td)); return Buffer.concat([n, td, c]); };
  const ih = Buffer.alloc(13); ih.writeUInt32BE(w, 0); ih.writeUInt32BE(h, 4); ih[8] = 8; ih[9] = 2;
  return Buffer.concat([Buffer.from('\x89PNG\r\n\x1a\n', 'latin1'), chunk('IHDR', ih), chunk('IDAT', deflateSync(raw)), chunk('IEND', Buffer.alloc(0))]).toString('base64');
}
const PICS = { 1: png(640, 360, [200, 40, 60]), 2: png(300, 300, [40, 120, 200]) };

const now = Math.floor(Date.now() / 1000);
const call = (id, name, args) => ({ id, type: 'function', function: { name, arguments: JSON.stringify(args) } });
const msg = (id, role, content, extra = {}) => ({ id, runId: extra.runId || 1, seq: id, role, content, created: now - 600 + id, ...extra });
const image = (path, version, extra = {}) => ({ path, version, mime: 'image/png', bytes: 4321, w: 640, h: 360, ...extra });
const run = (id, title, extra = {}) => ({ id, title, status: 'idle', parentId: 0, rootId: extra.parentId || id, kind: '', updated: now, ...extra });

const seed = {
  runs: [run(1, 'compare the charts'), run(4, 'only a helper looked'), run(3, 'no pictures here'), run(2, 'look at the shots', { parentId: 1 })],
  views: {
    1: { run: run(1, 'compare the charts'), hasOlder: true, nextBefore: 6,
      // (long enough above the calls that the chat itself reads no older page)
      messages: [...Array.from({ length: 14 }, (_, i) => msg(6 + i, 'assistant', Array(30).fill(`Paragraph of ${i}.`).join('\n\n'))), msg(20, 'user', 'compare them'),
        msg(21, 'assistant', '', { toolCalls: [call('a', 'file_view', { path: 'chart.png', summary: 'Look at the chart' }), call('b', 'file_view', { path: 'old.png' }), call('g', 'file_view', { path: 'gone.png' }),
          call('h1:r', 'acp:read', { file_path: '/work/shot.png', summary: 'Read shot.png' }), call('h1:k', 'acp:read', { file_path: '/work/kept.png', summary: 'Read kept.png' }), call('u', 'file_view', { path: 'many.png' }), call('s', 'subagent_spawn', { task: 'look', label: 'the shots' }), call('j', 'mcp:crm:get_account', { account: 'brightwell' })] }),
        msg(22, 'tool', 'Showing chart.png (image/png, 4 KB) — the image is attached after these tool results.', { toolCallId: 'a', name: 'file_view', images: [image('chart.png', 1)] }),
        msg(23, 'tool', 'Showing old.png (image/png, 4 KB) — the image is attached after these tool results.', { toolCallId: 'b', name: 'file_view', pictures: [{ path: 'old.png', version: 4, mime: 'image/png', bytes: 4321, w: 300, h: 300 }] }),
        msg(24, 'tool', 'Showing gone.png (image/png, 4 KB) — the image is attached after these tool results.', { toolCallId: 'g', name: 'file_view', images: [image('gone.png', 1)] }),
        msg(25, 'tool', 'done', { toolCallId: 'h1:r', name: 'acp:read', acp: { kind: 'read', title: 'Read shot.png', status: 'completed', locations: [{ path: '/work/shot.png' }], files: ['/work/shot.png'] } }),
        msg(29, 'tool', 'done', { toolCallId: 'h1:k', name: 'acp:read', acp: { kind: 'read', title: 'Read kept.png', status: 'completed' }, images: [image('seen/kept.png', 1)] }),
        msg(30, 'tool', 'Showing many.png (image/png, 4 KB)', { toolCallId: 'u', name: 'file_view', images: [image('many.png', 1, { unseen: true })] }),
        msg(26, 'tool', 'subagent #2 started', { toolCallId: 's', name: 'subagent_spawn' }),
        msg(27, 'tool', '{"name":"Brightwell","stage":"renewal"}', { toolCallId: 'j', name: 'mcp:crm:get_account' }),
        msg(28, 'assistant', 'They match.')],
      links: [{ id: 1, parentId: 1, childId: 2, toolCallId: 's', mode: 'bg', state: 'done', label: 'the shots', result: 'fine', child: { id: 2, title: 'look at the shots', status: 'idle', parentId: 1, llmCalls: 2 } }] },
    2: { run: run(2, 'look at the shots', { parentId: 1 }), chain: [{ id: 1, title: 'compare the charts' }],
      messages: [msg(1, 'user', 'look', { runId: 2 }), msg(2, 'assistant', '', { runId: 2, toolCalls: [call('k', 'file_view', { path: 'sub.png' })] }),
        msg(3, 'tool', 'Showing sub.png (image/png, 4 KB)', { runId: 2, toolCallId: 'k', name: 'file_view', images: [image('sub.png', 1)] })] },
    4: { run: run(4, 'only a helper looked'), messages: [msg(1, 'user', 'look', { runId: 4 }), msg(2, 'assistant', '', { runId: 4, toolCalls: [call('s4', 'subagent_spawn', { task: 'look', label: 'the helper' })] }), msg(3, 'tool', 'subagent #5 started', { runId: 4, toolCallId: 's4', name: 'subagent_spawn' })],
      links: [{ id: 2, parentId: 4, childId: 5, toolCallId: 's4', mode: 'bg', state: 'done', label: 'the helper', result: 'ok', child: { id: 5, title: 'the helper', status: 'idle', parentId: 4, llmCalls: 1 } }] },
    5: { run: run(5, 'the helper', { parentId: 4 }), messages: [msg(1, 'user', 'look', { runId: 5 }), msg(2, 'assistant', '', { runId: 5, toolCalls: [call('k5', 'file_view', { path: 'h.png' })] }), msg(3, 'tool', 'Showing h.png (image/png, 4 KB)', { runId: 5, toolCallId: 'k5', name: 'file_view', images: [image('h.png', 1)] })] },
    3: { run: run(3, 'no pictures here'), messages: [msg(1, 'user', 'hello', { runId: 3 }), msg(2, 'assistant', 'hi', { runId: 3 })] },
  },
};

const routes = (pics) => {
  const bytes = (s) => Uint8Array.from(atob(s), (c) => c.charCodeAt(0));
  window.__pics = [];
  // what the test holds back: the pictures of a name, or a route's ('raw'), until it lets them
  const held = new Map();
  window.__hold = (what) => { let go; held.set(what, { p: new Promise((r) => { go = r; }), go }); };
  window.__let = (what) => { held.get(what).go(); held.delete(what); };
  window.__route('GET', /\/runs\/(\d+)\/(raw|thumb)\?(.*)$/, async (m) => {
    const q = new URLSearchParams(m[3]), v = q.get('v');
    window.__pics.push(`${m[1]} ${m[2]} ${q.get('path')} v${v || ''}`);
    for (const k of [m[2], q.get('path')]) if (held.has(k)) await held.get(k).p;
    if (q.get('path') === 'gone.png') return new Response('{"error":"gone.png v1 is not kept"}', { status: 410 });
    return new Response(bytes(pics[v === '1' ? 1 : 2]), { headers: { 'Content-Type': 'image/png' } });
  });
  // the first conversation has an older page, with a picture of its own
  window.__route('GET', /\/runs\/1\/view\?(.*)$/, (m) => {
    const q = new URLSearchParams(m[1]);
    if (!q.get('before')) return null; // (the seed's: hasOlder, nextBefore)
    window.__older = (window.__older || 0) + 1;
    return new Response(JSON.stringify({ run: { id: 1 }, hasOlder: false, nextBefore: 0, steps: [], links: [], messages: [
      { id: 1, runId: 1, seq: 1, role: 'user', content: 'first', created: 1 },
      { id: 2, runId: 1, seq: 2, role: 'assistant', content: '', created: 2, toolCalls: [{ id: 'z', type: 'function', function: { name: 'file_view', arguments: '{"path":"first.png"}' } }] },
      { id: 3, runId: 1, seq: 3, role: 'tool', content: 'Showing first.png (image/png, 4 KB)', created: 2, toolCallId: 'z', name: 'file_view', images: [{ path: 'first.png', version: 1, mime: 'image/png', bytes: 4321, w: 640, h: 360 }] }] }), { headers: { 'Content-Type': 'application/json' } });
  });
};
const colour = (loc) => loc.evaluate((el) => {
  const s = el.matches('img, canvas') ? el : el.querySelector('canvas'); if (!s) return '';
  const c = document.createElement('canvas'); c.width = c.height = 1; c.getContext('2d').drawImage(s, 4, (s.naturalHeight || s.height) * 0.12, 1, 1, 0, 0, 1, 1);
  const [r, , b] = c.getContext('2d').getImageData(0, 0, 1, 1).data; return r > b ? 'red' : 'blue';
});
const until = async (fn, what) => { const end = Date.now() + 8000; for (;;) { const v = await fn().catch(() => null); if (v) return v; if (Date.now() > end) { ok(what, false, 'timed out'); return null; } await new Promise((r) => setTimeout(r, 30)); } };

const browser = await launch();
async function open(theme, prep) {
  const ctx = await browser.newContext({ colorScheme: theme, viewport: { width: 1400, height: 900 } });
  await serveTile(ctx, { realMarked: true });
  await ctx.addInitScript(STUB, seed);
  await ctx.addInitScript(routes, PICS);
  if (prep) await prep(ctx);
  await ctx.addInitScript(() => window.__hold('old.png'));
  const page = await ctx.newPage();
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(`${ORIGIN}/`);
  await page.waitForSelector('#runs .run');
  return { ctx, page, errors };
}

{
  const { ctx, page, errors } = await open('dark');
  const shot = async (n) => { if (SHOTS) await page.screenshot({ path: `${SHOTS}/agtt-${n}.png` }); };
  await page.click('#runs .run:has-text("no pictures here")');
  await page.waitForSelector('.msg.assistant');
  const recent = async () => { const m = (await headMenu(page)).find((x) => x.action === 'media'); await headClose(page); return m ? `${m.label}${m.count ? ` ${m.count}` : ''}` : ''; };
  ok('a conversation without images has no Recent media', await recent() === '');
  await page.click('#runs .run:has-text("compare the charts")');
  const card = (t) => page.locator(`#timeline .bxc-tool:has(> summary:has-text("${t}"))`).first();
  await card('Look at the chart').waitFor();
  const thumb = card('Look at the chart').locator('summary bx-chat-image');
  await until(() => colour(thumb), 'the thumbnail is drawn');
  ok('the line\'s thumbnail is the version the call showed, not the file as it is', await colour(thumb) === 'red', await colour(thumb));
  ok('…scaled by the backend', (await page.evaluate(() => window.__pics)).some((x) => x === '1 thumb chart.png v1'), (await page.evaluate(() => window.__pics.join(', '))));
  ok('the line ends with its size', (await card('Look at the chart').locator('.bxc-imsize').innerText()) === '640 × 360');
  await card('Look at the chart').locator('summary').click();
  const facts = async (t) => (await card(t).locator('.bxc-imfacts').innerText()).replace(/\s+/g, ' ');
  ok('its card: the picture and its facts, as the agent saw it', /^PNG 640 × 360 4 KB As the agent saw it$/.test(await facts('Look at the chart')), await facts('Look at the chart'));
  await card('old.png').locator('summary').click();
  const oldBox = () => card('old.png').locator('.bxc-shotb').boundingBox(), was = await oldBox();
  ok('a row from before says its picture\'s size, and has its box, before a byte of it', /PNG 300 × 300 4 KB/.test(await facts('old.png')) && Math.abs(was.width - was.height) < 1.5 && !(await card('old.png').locator('.bxc-shotb canvas').count()), `${await facts('old.png')} ${JSON.stringify(was)}`);
  await page.evaluate(() => window.__let('old.png'));
  await until(() => colour(card('old.png').locator('.bxc-shotb')), 'the picture of a row from before');
  ok('…and keeps it when it is there', JSON.stringify(await oldBox()) === JSON.stringify(was), JSON.stringify([was, await oldBox()]));
  ok('a row from before: the file as it is now, said so', /The file as it is now/.test(await facts('old.png')) && !/saw it/.test(await facts('old.png')), await facts('old.png'));
  await card('gone.png').locator('summary').click();
  await until(() => card('gone.png').locator('.bxc-shotb bx-chat-image[data-state=bad]').count(), 'a version no longer kept');
  ok('a version no longer kept says so, and is not another in its place', await card('gone.png').locator('.bxc-shotb bx-chat-image').getAttribute('data-word') === 'The version it read is no longer kept' && !(await card('gone.png').locator('.bxc-seen').isVisible()));
  await card('shot.png').locator('summary').click();
  ok('a coding agent\'s read keeps its path alone, and says so', /Only its path was reported/.test(await facts('shot.png')), await facts('shot.png'));
  await card('kept.png').locator('summary').click();
  await until(() => colour(card('kept.png').locator('.bxc-shotb bx-chat-image')), 'a coding agent\'s picture');
  ok('a coding agent\'s picture, kept as its run\'s file: as the agent saw it', /As the agent saw it/.test(await facts('kept.png')), await facts('kept.png'));
  await card('many.png').locator('summary').click();
  ok('one the request left out is not called seen', /Not shown to the agent: too many at once/.test(await facts('many.png')) && !/saw it/.test(await facts('many.png')), await facts('many.png'));
  await card('many.png').locator('.bxc-shotb').click();
  await page.locator('[data-bx-media] dialog.large[open] .stage img').waitFor();
  ok('…it opens large all the same, alone', /Not shown to the agent/.test(await page.locator('[data-bx-media] dialog.large').innerText()));
  await page.keyboard.press('Escape');
  await card('get_account').locator('summary').click();
  await card('get_account').locator('[data-inline]').waitFor();
  ok('a small call is laid out in its card (D399)', /^account\s+brightwell name\s+Brightwell\s+stage\s+renewal$/.test((await card('get_account').locator('[data-inline] .pv').allInnerTexts()).join(' ')), (await card('get_account').locator('[data-inline] .pv').allInnerTexts()).join(' '));
  await shot('cards');
  await card('get_account').locator('[data-raw]').click();
  ok('…Raw beside it, and back', !!(await until(() => card('get_account').locator('[data-rawtext]').count(), 'Raw')));
  await card('get_account').locator('[data-raw]').click();
  await card('get_account').locator('[data-inline]').waitFor();

  await page.evaluate(() => window.__hold('raw'));
  await card('Look at the chart').locator('.bxc-shotb').click();
  const big = page.locator('[data-bx-media] dialog.large[open]'), gal = page.locator('[data-bx-media] dialog.gallery[open]');
  await big.waitFor();
  const stage = big.locator('.stage img');
  await until(() => colour(stage), 'the copy, large');
  const first = { whole: await stage.getAttribute('data-whole'), box: await stage.boundingBox() };
  await page.evaluate(() => window.__let('raw'));
  await until(async () => await stage.getAttribute('data-whole') === 'true', 'the picture itself');
  ok('a click shows it large: the copy that is here, at once, then the same version, whole, in the same box', first.whole === 'false' && JSON.stringify(await stage.boundingBox()) === JSON.stringify(first.box)
    && await colour(stage) === 'red' && await stage.evaluate((i) => i.naturalWidth) === 640 && (await page.evaluate(() => window.__pics)).includes('1 raw chart.png v1'), JSON.stringify([first, await stage.boundingBox()]));
  await page.keyboard.press('Escape');

  ok('Recent media is in the ⋯, with how many', /^Recent media \d$/.test(await recent()), await recent());
  await headAct(page, 'media');
  await gal.waitFor();
  await until(async () => /Sub-agents 1/.test(await gal.innerText()), 'the subagent\'s steps are read once it opens');
  ok('its filters', /All 6\s*This agent 5\s*Sub-agents 1/.test(await gal.innerText()), (await gal.innerText()).slice(0, 80));
  await gal.locator('[data-older]').click();
  await until(async () => (await gal.locator('.it').count()) === 7, 'Load older brings the older page\'s picture');
  ok('…and there is no more', await gal.locator('[data-older]').count() === 0);
  await shot('gallery');
  await gal.locator('.it:has-text("sub.png") .pic').click();
  await big.waitFor();
  ok('a subagent\'s, by its name', /Sub-agent: the shots/.test(await big.innerText()), await big.innerText());
  await page.keyboard.press('Escape');
  await gal.locator('.it:has-text("first.png") .pic').click();
  await big.locator('[data-goto]').click();
  await until(() => page.locator('#timeline .bxc-tool[open]:has(> summary:has-text("first.png"))').count(), 'Go to the call reads its page back and opens it');
  if (SHOTS) await shot('goto');
  ok('…the pop-ups closed', await page.locator('[data-bx-media]').count() === 0);
  await page.click('#runs .run:has-text("only a helper looked")');
  await until(async () => (await recent()) === 'Recent media', 'a conversation whose subagent alone may have looked: the item, no number');
  await headAct(page, 'media');
  await until(async () => (await gal.locator('.it:has-text("h.png")').count()) === 1, 'what the subagent looked at is read once it opens');
  await page.keyboard.press('Escape');
  ok('…and counted then', (await recent()) === 'Recent media 1', await recent());
  ok('no page error', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

{ // an xbind whose chat kit is older: as before
  const { ctx, page, errors } = await open('light', (c) => c.route('**/vendor/chat/rev.js', (r) => r.fulfill({ contentType: 'text/javascript', body: 'export const KIT = 11;' })));
  await page.click('#runs .run:has-text("compare the charts")');
  await page.waitForSelector('#timeline .bxc-tool');
  await page.waitForTimeout(300);
  ok('on an older xbind: no Recent media, no error', !(await headMenu(page)).some((x) => x.action === 'media') && errors.length === 0, errors.join(' | '));
  await ctx.close();
}
{
  const { ctx, page } = await open('light');
  await page.click('#runs .run:has-text("compare the charts")');
  await headAct(page, 'media');
  await page.locator('[data-bx-media] .it bx-chat-image canvas').first().waitFor();
  if (SHOTS) await page.screenshot({ path: `${SHOTS}/agtt-gallery-light.png` });
  await ctx.close();
}
await browser.close();
done();
