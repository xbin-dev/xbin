// light.mjs — a conversation of pictures on a slow link (D417), on this
// agent's page: what it asks for, and that nothing moves.
//
// The real tile against backend.mjs's fake backend, whose picture routes
// wait until the test lets them. What it pins: opening asks for one page, by
// its weight, and no picture itself; a picture a person sent is asked for at
// 64 px for its chip; an opened call has its picture's box before a byte of
// it, and no row moves when it arrives (one whose size nobody knows too); a
// picture that has no light copy leaves its box a plate, and is read once it
// is opened large; the Files panel shows a preview in the picture's own box
// and the file itself only large; a subagent's card reads its newest page,
// and the one before on its first line; the older pages the chat reads are
// the transcript alone.
//
//   node test/light.mjs        (needs playwright + a chromium build)
import { deflateSync, crc32 } from 'node:zlib';
import { ORIGIN, STUB, serveTile, launch, checker } from './backend.mjs';

const { ok, done } = checker();

function png(w, h) {
  const raw = Buffer.alloc((w * 3 + 1) * h, 120);
  for (let y = 0; y < h; y++) raw[y * (w * 3 + 1)] = 0;
  const chunk = (t, d) => { const n = Buffer.alloc(4), c = Buffer.alloc(4), td = Buffer.concat([Buffer.from(t), d]); n.writeUInt32BE(d.length); c.writeUInt32BE(crc32(td)); return Buffer.concat([n, td, c]); };
  const ih = Buffer.alloc(13); ih.writeUInt32BE(w, 0); ih.writeUInt32BE(h, 4); ih[8] = 8; ih[9] = 2;
  return Buffer.concat([Buffer.from('\x89PNG\r\n\x1a\n', 'latin1'), chunk('IHDR', ih), chunk('IDAT', deflateSync(raw)), chunk('IEND', Buffer.alloc(0))]).toString('base64');
}
const now = Math.floor(Date.now() / 1000);
const call = (id, name, args) => ({ id, type: 'function', function: { name, arguments: JSON.stringify(args) } });
const msg = (id, role, content, extra = {}) => ({ id, runId: extra.runId || 1, seq: id, role, content, created: now - 6000 + id, ...extra });
const image = (path, extra = {}) => ({ path, version: 1, mime: 'image/png', bytes: 1424973, w: 1440, h: 900, ...extra });
const run = (id, title, extra = {}) => ({ id, title, status: 'idle', parentId: 0, rootId: extra.parentId || id, kind: '', updated: now, ...extra });
const looked = (id, path, img) => [msg(id, 'assistant', `Looking at ${path}.`, { toolCalls: [call('c' + id, 'file_view', { path, summary: `Look at ${path}` })] }),
  msg(id + 1, 'tool', `Showing ${path} (image/png, 1.4 MB)`, { toolCallId: 'c' + id, name: 'file_view', images: [img] })];
const seed = {
  runs: [run(1, 'a day on the board')],
  views: {
    1: { run: run(1, 'a day on the board'), hasOlder: true, nextBefore: 6, previews: 'auto', messageFiles: { 40: ['mine.png'] },
      files: [{ path: 'mine.png' }],
      messages: [...Array.from({ length: 14 }, (_, i) => msg(6 + i, 'assistant', Array(30).fill(`Paragraph of ${i}.`).join('\n\n'))),
        msg(40, 'user', 'this one\n\n[attached: mine.png (image/png, 1.4 MB)]', { pictures: [image('mine.png')] }),
        ...looked(41, 'wide.png', image('wide.png')), ...looked(43, 'odd.png', image('odd.png', { w: 0, h: 0 })), ...looked(45, 'heavy.webp', image('heavy.webp', { mime: 'image/webp', w: 800, h: 500 })),
        msg(47, 'assistant', '', { toolCalls: [call('s', 'subagent_spawn', { task: 'look', label: 'the helper' })] }), msg(48, 'tool', 'done', { toolCallId: 's', name: 'subagent_spawn' }),
        msg(49, 'assistant', 'They match.')],
      links: [{ id: 1, parentId: 1, childId: 2, toolCallId: 's', mode: 'fg', state: 'done', label: 'the helper', result: 'ok', child: { id: 2, title: 'the helper', status: 'idle', parentId: 1, llmCalls: 9 } }] },
    2: { run: run(2, 'the helper', { parentId: 1 }), hasOlder: true, nextBefore: 8, previews: 'auto', messages: [msg(8, 'assistant', 'the last step', { runId: 2 })] },
  },
};
const routes = (pic) => {
  const bytes = Uint8Array.from(atob(pic), (c) => c.charCodeAt(0)), json = window.__json;
  let gate = null, let_ = null;
  window.__hold = () => { gate = new Promise((r) => { let_ = r; }); };
  window.__let = () => let_();
  window.__hold();
  window.__pics = [];
  window.__route('GET', /\/runs\/(\d+)\/(raw|thumb)\?(.*)$/, async (m) => {
    const q = new URLSearchParams(m[3]);
    window.__pics.push([m[2], q.get('path'), q.get('w'), q.get('fmt')].filter(Boolean).join(' '));
    await gate;
    if (q.get('path') === 'heavy.webp' && m[2] === 'thumb') return json({ error: 'image too large to scale' }, 422);
    return new Response(bytes, { headers: { 'Content-Type': 'image/png' } });
  });
  window.__route('GET', /\/runs\/(\d+)\/view\?.*before=/, (m) => json({ hasOlder: false, steps: [], links: [], messages: [{ id: 1, runId: +m[1], seq: 1, role: 'user', content: 'first', created: 1 }, { id: 2, runId: +m[1], seq: 2, role: 'assistant', content: 'the first step', created: 2 }] }));
  window.__route('GET', /\/runs\/1\/files$/, () => json([{ path: 'mine.png', bytes: 1424973, version: 1, mime: 'image/png', binary: true, w: 1440, h: 900, sha256: 'ab12cd34ef567890' }]));
};

const browser = await launch();
const ctx = await browser.newContext({ viewport: { width: 1300, height: 900 }, colorScheme: 'dark' });
await serveTile(ctx, { realMarked: true });
await ctx.addInitScript(STUB, seed);
await ctx.addInitScript(routes, png(144, 90));
const page = await ctx.newPage();
const errors = [];
page.on('pageerror', (e) => errors.push(e.message));
await page.goto(`${ORIGIN}/#c=1`);
const card = (t) => page.locator(`#timeline .bxc-tool:has(> summary:has-text("${t}"))`).first();
const until = async (fn, what) => { const end = Date.now() + 8000; for (;;) { const v = await Promise.resolve().then(fn).catch(() => null); if (v) return v; if (Date.now() > end) { ok(what, false, 'timed out'); return null; } await new Promise((r) => setTimeout(r, 30)); } };
const views = (id) => page.evaluate((id) => window.__calls.filter((c) => c.url.includes(`/runs/${id}/view`)).map((c) => c.url.split('/view')[1]), id);
const pics = () => page.evaluate(() => window.__pics);
// every row's top, in the page
const rows = () => page.evaluate(() => [...document.querySelectorAll('#timeline > [data-k]')].map((r) => `${r.dataset.k} ${Math.round(r.getBoundingClientRect().top * 10) / 10}`).join('\n'));

await page.locator('#timeline .msg:has-text("They match.")').waitFor();
ok('opened with one page, by its weight', JSON.stringify(await views(1)) === '["?limit=60&bytes=131072"]', JSON.stringify(await views(1)));
await until(async () => (await pics()).some((p) => /mine\.png/.test(p)), 'the chip\'s picture asked for');
ok('the picture a person sent: 64 px for its chip', (await pics()).filter((p) => /mine/.test(p)).join() === 'thumb mine.png 64 auto', (await pics()).join(', '));
const kit = await page.evaluate(() => import('/vendor/chat/rev.js').then((m) => m.KIT));
// (a chat kit before revision 15 reads a picture of unknown size itself, to learn it)
const itself = async () => (await pics()).filter((p) => /^raw/.test(p) && (kit >= 15 || !/odd/.test(p)));
ok('no picture itself, whatever is in the conversation', !(await itself()).length, (await pics()).join(', '));
const at40 = await rows();
await page.evaluate(() => window.__let());
await page.waitForSelector('#timeline .bxc-att-file img');
await until(async () => await page.locator('#timeline summary bx-chat-image canvas').count() >= 2, 'the lines\' thumbnails are drawn');
ok('a chip\'s and a line\'s picture arrive in place', (await rows()) === at40, `${at40}\n---\n${await rows()}`);
await page.evaluate(() => window.__hold());

for (const n of ['wide.png', 'odd.png', 'heavy.webp']) { await card(`Look at ${n}`).locator('summary').click(); await card(`Look at ${n}`).locator('.bxc-shotb').waitFor(); }
const box = (n) => card(`Look at ${n}`).locator('.bxc-shotb').boundingBox();
await until(async () => (await pics()).filter((p) => / (256|512) auto$/.test(p)).length >= 1, 'the opened calls\' pictures asked for');
const b0 = await box('wide.png'), at0 = await rows();
ok('the box is the picture\'s, before a byte of it', b0.height > 200 && b0.height < 264 && Math.abs(b0.width / b0.height - 1.6) < 0.03, JSON.stringify(b0));
await page.evaluate(() => window.__let());
await until(() => card('Look at wide.png').locator('.bxc-shotb canvas').count(), 'the picture is drawn');
await until(() => card('Look at odd.png').locator('.bxc-shotb canvas').count(), 'the one of unknown size is drawn');
await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
ok('nothing moved when they arrived', (await rows()) === at0, `${at0}\n---\n${await rows()}`);
ok('previews of 512 px at most, still no picture itself', !(await itself()).length && (await pics()).every((p) => /^raw/.test(p) || +p.split(' ')[2] <= 512), (await pics()).join(', '));
ok('one without a light copy keeps its box', (await box('heavy.webp')).height > 200 && !(await card('Look at heavy.webp').locator('.bxc-shotb canvas').count()));
await card('Look at heavy.webp').locator('.bxc-shotb').click();
await until(async () => (await pics()).some((p) => p === 'raw heavy.webp'), 'opened large, it is read');
await page.locator('[data-bx-media] dialog.large[open] img').waitFor();
await page.keyboard.press('Escape');

// ---- the Files panel ----
await page.click('#top [data-key=files]');
await page.click('#conv .frow[data-path="mine.png"] [data-fe]');
await page.waitForSelector('#fl-img');
const fl = await page.locator('#fl-pic').boundingBox();
ok('a picture among the files: a preview, in a box of its shape', (await pics()).at(-1) === 'thumb mine.png 512 auto' && Math.abs(fl.width / fl.height - 1.6) < 0.03, `${(await pics()).at(-1)} ${JSON.stringify(fl)}`);
await page.click('#fl-pic');
await until(async () => (await pics()).at(-1) === 'raw mine.png', 'the file itself, once it is opened large');
await page.locator('[data-bx-media] dialog.large[open] img').waitFor();
await page.keyboard.press('Escape');

// ---- a subagent's card ----
ok('a closed card reads nothing', (await views(2)).length === 0);
await page.locator('#timeline .acard summary').click();
const kid = page.locator('#timeline .acard');
await kid.locator('text=the last step').waitFor();
await kid.locator('button:has-text("Load earlier steps")').click();
await kid.locator('text=the first step').waitFor();
ok('its newest page, and the one before on its first line', JSON.stringify(await views(2)) === '["?limit=60&bytes=131072","?limit=60&bytes=131072&before=8&part=transcript"]' && !(await kid.locator('button:has-text("Load earlier steps")').count()), JSON.stringify(await views(2)));

ok('no page errors', errors.length === 0, errors.join(' | '));
await ctx.close();
await browser.close();
done();
