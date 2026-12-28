// told.mjs — under a notify_user call's card on the page (told-line.js, model/told.js, D438): whether what it told is
// done, and "Mark as done" — said once, shown at once, and by the agent's own end as its event comes; nothing under a
// quiet one or one that wasn't sent; no button for who may only read, and a refusal said on the line.
//
//   node test/told.mjs        (needs playwright + a chromium build; SHOTS=<dir> draws the pictures)
import { ORIGIN, STUB, serveTile, launch, checker } from './backend.mjs';

const { ok, done } = checker();
const SHOTS = process.env.SHOTS || '';
const now = Math.floor(Date.now() / 1000);
const call = (id, args) => ({ id, type: 'function', function: { name: 'notify_user', arguments: JSON.stringify(args) } });
const msg = (id, role, content, extra = {}) => ({ id, runId: 1, seq: id, role, content, created: now - 600 + id, ...extra });
const LISTED = 'Listed in admin\'s notifications as important. Opening it opens this conversation. It stays in front of them until it is done: when you find it settled, or they say so, end it with notify_user {"key": "invoice-17", "done": true}.';
const res = (id, n, content, notice) => msg(id, 'tool', content, { toolCallId: n, name: 'notify_user', ...(notice ? { notice } : {}) });
const OPEN = { id: 9, state: 'open', level: 'important', needs: true };
const seed = (view = {}) => ({
  runs: [{ id: 1, title: 'Late invoices', status: 'idle', parentId: 0, rootId: 1, updated: now }],
  views: { 1: { access: 'owner', run: { id: 1, title: 'Late invoices', status: 'idle', parentId: 0, rootId: 1 }, messages: [
    msg(1, 'user', 'look for what is late'),
    msg(2, 'assistant', '', { toolCalls: [call('n1', { title: 'Pay invoice 17 by Friday', needs: true, key: 'invoice-17' }), call('n2', { title: 'The March report is ready', level: 'quiet' }), call('n3', { title: 'Your card was declined' }), call('n4', { key: 'rent', done: true })] }),
    res(3, 'n1', LISTED, OPEN), res(4, 'n2', 'Kept in admin\'s inbox as quiet: no sound, not counted, and gone once they looked at it. Opening it opens this conversation.'),
    res(5, 'n3', LISTED, { id: 10, state: 'again', level: 'normal', needs: false }), res(6, 'n4', 'Ended rent: it is off their screens.'),
    msg(7, 'assistant', 'Invoice 17 is 31 days late.')], ...view } },
});

const browser = await launch();
async function open(view, width = 1000) {
  const ctx = await browser.newContext({ viewport: { width, height: 800 } });
  await serveTile(ctx, { realMarked: true });
  await ctx.addInitScript(STUB, seed(view));
  const page = await ctx.newPage(), errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(`${ORIGIN}/#c=1`);
  await page.waitForSelector('.tcard[data-tool="notify_user"]');
  await page.waitForFunction(() => window.__streams() > 0);
  const lines = () => page.$$eval('.told', (els) => els.map((e) => [e.dataset.notice, e.dataset.state, e.innerText.replace(/\s+/g, ' ').trim()]));
  const posts = () => page.evaluate(() => window.__calls.filter((c) => c.method === 'POST' && /\/notices\//.test(c.url)).map((c) => c.url.replace(/^.*\/runs/, '/runs')));
  const route = (code, body) => page.evaluate(([code, body]) => window.__route('POST', /\/runs\/1\/notices\/9\/done$/, () => window.__json(body, code)), [code, body]);
  return { ctx, page, errors, lines, posts, route, push: (ev) => page.evaluate((e) => window.__push(e), ev) };
}
const shot = async (page, name) => {
  if (!SHOTS) return;
  for (const scheme of ['light', 'dark']) { await page.emulateMedia({ colorScheme: scheme }); await page.waitForTimeout(150); await page.screenshot({ path: `${SHOTS}/${name}-${scheme}.png` }); }
};

for (const width of [1000, 390]) {
  const x = await open({}, width);
  let l = await x.lines();
  ok(`${width}: what stands says so and has Mark as done; one told again since says that; a quiet one and an end have no line`,
    JSON.stringify(l) === JSON.stringify([['9', 'open', 'Not done yet Mark as done'], ['10', 'again', 'Told again since']]), JSON.stringify(l));
  const heads = await x.page.$$eval('.tcard[data-tool="notify_user"] .bxc-title', (els) => els.map((e) => e.textContent.trim()));
  ok('…an end is headed as one', heads[3] === 'Settled: rent', heads.join(' | '));
  ok('nothing is wider than the page, no middot', await x.page.evaluate(() => document.documentElement.scrollWidth <= innerWidth && !document.querySelector('.told').textContent.includes('\u00b7')));
  await shot(x.page, `web-open-${width}`);
  await x.route(200, { ok: true });
  await x.page.click('[data-notice="9"] button', { clickCount: 2, delay: 5 }); // a double press
  await x.page.waitForSelector('[data-notice="9"][data-state="done"]');
  l = await x.lines();
  ok('pressed: done, by the reader, at once', l[0][2] === 'Done, by you', JSON.stringify(l));
  const sent = await x.posts();
  ok('…said once', JSON.stringify(sent) === '["/runs/1/notices/9/done"]', JSON.stringify(sent));
  await shot(x.page, `web-done-${width}`);
  await x.push({ type: 'message', run: 1, root: 1, data: res(3, 'n1', LISTED, { ...OPEN, state: 'done', by: 'carol', at: Date.now() }) });
  await x.page.waitForFunction(() => /by carol/.test(document.querySelector('[data-notice="9"]').textContent));
  ok('another person\'s, as the event says it', (await x.lines())[0][2] === 'Done, by carol');
  await x.push({ type: 'message', run: 1, root: 1, data: res(3, 'n1', LISTED, { ...OPEN, state: 'done', by: 'agent', at: Date.now() }) });
  await x.page.waitForFunction(() => !/by carol/.test(document.querySelector('[data-notice="9"]').textContent));
  ok('the agent\'s own end', (await x.lines())[0][2] === 'Done');
  ok('no page errors', x.errors.length === 0, x.errors.join(' | '));
  await x.ctx.close();
}
{
  const x = await open({});
  await x.route(409, { error: 'it was sent again since: the newer one says how it is' });
  await x.page.click('[data-notice="9"] button');
  await x.page.waitForSelector('[data-notice="9"] [role="alert"]');
  ok('refused: said on the line, the button there again', (await x.lines())[0][2].includes('it was sent again since') && !(await x.page.$eval('[data-notice="9"] button', (b) => b.disabled)), JSON.stringify(await x.lines()));
  await x.ctx.close();
}
{
  const x = await open({ access: 'viewer' });
  ok('who may only read sees how it stands, and no button', JSON.stringify((await x.lines())[0]) === '["9","open","Not done yet"]', JSON.stringify(await x.lines()));
  await x.ctx.close();
}
await browser.close();
done('told');
