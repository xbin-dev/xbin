// commands.mjs — xbin's own slash commands on the template's page (D316:
// page-commands.js over model/commands.js and the kit's
// /vendor/chat/commands.js), in the agent's own conversations: "/" lists
// xbin's commands with its chip (one that can't run now says why); /compact
// calls the compact route and sends no message; /help draws the list here;
// /stop stops a running turn and says "nothing is running" otherwise;
// /clear goes to a new chat set like the conversation (its model) and keeps
// the old one in the list; /model names a model; "/etc/hosts …", "/foo" and
// "//compact" are sent as messages; and on an xbind whose kit has no
// commands (revision 5) a "/compact" is a message, as before.
//
//   node test/commands.mjs        (needs playwright + a chromium build)
import { ORIGIN, STUB, serveTile, launch, checker } from './backend.mjs';

const { ok, done } = checker();
const now = Math.floor(Date.now() / 1000);
const msg = (id, runId, role, content) => ({ id, runId, seq: id, role, content, created: now - 60 + id });
const seed = () => ({
  runs: [
    { id: 1, title: 'the plan', status: 'done', parentId: 0, rootId: 1, kind: '', updated: now },
    { id: 2, title: 'still going', status: 'running', parentId: 0, rootId: 2, kind: '', updated: now - 5 },
  ],
  views: {
    1: { run: { id: 1, title: 'the plan', status: 'done', parentId: 0, rootId: 1 }, config: { pick: 'p|alpha' },
      messages: [msg(1, 1, 'user', 'plan it'), msg(2, 1, 'assistant', 'Here is the plan.')] },
    2: { run: { id: 2, title: 'still going', status: 'running', parentId: 0, rootId: 2 }, messages: [msg(1, 2, 'user', 'go on')] },
  },
  models: { object: 'list', data: [{ ref: 'p|alpha', id: 'alpha', provider: 'p' }, { ref: 'p|beta', id: 'beta', provider: 'p' }], providers: [{ path: 'p', name: 'P' }] },
});

const browser = await launch();

async function open(noCommands = false) {
  const ctx = await browser.newContext();
  await serveTile(ctx);
  if (noCommands) { // an xbind whose chat kit is revision 5: no commands module
    await ctx.route('**/vendor/chat/commands.js', (r) => r.fulfill({ status: 404, body: '' }));
    await ctx.route('**/vendor/chat/rev.js', (r) => r.fulfill({ contentType: 'text/javascript', body: 'export const KIT = 5;' }));
  }
  await ctx.addInitScript(STUB, seed());
  await ctx.addInitScript(() => {
    window.__route('POST', /\/runs\/(\d+)\/(compact|resume|learn)$/, () => window.__json({ ok: 'true' }));
  });
  const page = await ctx.newPage();
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  return { ctx, page, errors };
}
const callsOf = (page, method, re) => page.evaluate(([m, s]) => window.__calls.filter((c) => c.method === m && new RegExp(s).test(c.url))
  .map((c) => ({ url: c.url, body: c.body ? JSON.parse(c.body) : null })), [method, re]);
const said = (page) => page.$eval('#cmdsaid', (e) => e.textContent.replace(/\s+/g, ' ').trim()).catch(() => '');
const type = async (page, text) => { await page.fill('#msg', ''); await page.focus('#msg'); await page.keyboard.type(text); };
// a send in flight holds the next one (app.sending): wait for Send to come back first
const enter = async (page, text) => { await page.waitForFunction(() => !document.getElementById('send').disabled); await type(page, text); await page.keyboard.press('Escape'); await page.keyboard.press('Enter'); };
const until = async (f, ms = 4000) => { for (const t0 = Date.now(); Date.now() - t0 < ms;) { if (await f()) return true; await new Promise((r) => setTimeout(r, 40)); } return false; };

{
  const { ctx, page, errors } = await open();
  await page.goto(`${ORIGIN}/#c=1`);
  await page.waitForSelector('.bxc-msg');
  await page.waitForFunction(() => window.agentCommands && window.agentCommands.testApi().kit);

  // ---- the menu ----
  await type(page, '/');
  await page.waitForSelector('#slash:not([hidden]) .hsl');
  const rows = await page.$$eval('#slash .hsl', (els) => els.map((e) => ({ cmd: e.dataset.cmd, by: e.dataset.by, chip: !!e.querySelector('.bxc-xb'), off: e.classList.contains('off'), d: e.querySelector('.hsd').textContent.trim() })));
  ok('"/" lists xbin\'s commands, each with its chip', JSON.stringify(rows.map((r) => r.cmd)) === '["compact","clear","stop","model","effort","retry","learn","help"]' && rows.every((r) => r.by === 'xbin' && r.chip), JSON.stringify(rows));
  ok('…one that can\'t run now says why', rows.find((r) => r.cmd === 'stop').off && rows.find((r) => r.cmd === 'stop').d === 'not now: nothing is running', JSON.stringify(rows.find((r) => r.cmd === 'stop')));
  ok('…its words have no middot', rows.every((r) => !r.d.includes('·')));
  await page.keyboard.type('cl');
  await page.keyboard.press('Enter');
  ok('Enter on the menu puts the command in the box (it always did), nothing sent', (await page.inputValue('#msg')) === '/clear ' && (await callsOf(page, 'POST', '/message$')).length === 0);

  // ---- /compact ----
  await enter(page, '/compact');
  await until(async () => (await callsOf(page, 'POST', '/runs/1/compact$')).length === 1);
  ok('/compact: POST /runs/1/compact', (await callsOf(page, 'POST', '/runs/1/compact$')).length === 1);
  ok('…no message sent', (await callsOf(page, 'POST', '/message$')).length === 0);
  ok('…the box empties', (await page.inputValue('#msg')) === '');
  await until(async () => (await said(page)).length > 0);
  ok('…and says so over the composer, in a live region', (await said(page)) === 'Compacting earlier turns…' && (await page.$eval('#cmdsaid', (e) => e.getAttribute('role'))) === 'status', await said(page));

  // ---- /help ----
  await enter(page, '/help');
  await page.waitForSelector('#cmdhelp:not([hidden]) dt');
  const help = await page.$$eval('#cmdhelp dt', (els) => els.map((e) => e.dataset.cmd));
  ok('/help: the commands here, drawn locally', JSON.stringify(help) === '["compact","clear","stop","model","effort","retry","learn","help"]', JSON.stringify(help));
  const helpText = await page.$eval('#cmdhelp', (e) => e.textContent.replace(/\s+/g, ' '));
  ok('…with why one can\'t run now and how to send a line as it is', helpText.includes('Not now: nothing is running.') && helpText.includes('// or a space') && helpText.includes('/new'), helpText);
  ok('…no message sent, no model asked', (await callsOf(page, 'POST', '/message$')).length === 0);
  await page.keyboard.press('Escape');
  ok('Esc closes it', await page.$eval('#cmdhelp', (e) => e.hidden));

  // ---- /stop with nothing running ----
  await enter(page, '/stop');
  ok('/stop with nothing running: says so, sends nothing, keeps the text', (await said(page)) === '/stop: nothing is running' && (await callsOf(page, 'POST', '/(message|interrupt)$')).length === 0 && (await page.inputValue('#msg')) === '/stop', await said(page));

  // ---- not commands: sent as messages ----
  for (const [text, sent] of [['/etc/hosts is broken', '/etc/hosts is broken'], ['/foo', '/foo'], ['//compact', '//compact'], ['/compact the notes, please', '/compact the notes, please']]) {
    const n = (await callsOf(page, 'POST', '/runs/1/message$')).length;
    await enter(page, text);
    await until(async () => (await callsOf(page, 'POST', '/runs/1/message$')).length > n);
    const last = (await callsOf(page, 'POST', '/runs/1/message$')).pop();
    ok(`"${text}" is a message`, last && last.body.text === sent, JSON.stringify(last));
  }
  ok('…and none of them compacted', (await callsOf(page, 'POST', '/compact$')).length === 1);

  // ---- /model ----
  await enter(page, '/model beta');
  await until(async () => (await callsOf(page, 'PATCH', '/runs/1$')).length > 0);
  ok('/model beta: the conversation\'s model from its next turn', (await callsOf(page, 'PATCH', '/runs/1$')).some((c) => c.body.model === 'p|beta'));
  await until(async () => (await said(page)).startsWith('Model set'));
  ok('…said', (await said(page)) === 'Model set to beta.', await said(page));
  await enter(page, '/model gamma');
  await until(async () => (await said(page)).startsWith('No model'));
  ok('/model with a name that names none: says so, opens the picker', (await said(page)).startsWith('No model is called ‘gamma’') && (await page.evaluate(() => document.activeElement && document.activeElement.id)) === 'msel', await said(page));
  await page.focus('#msg');

  // ---- /stop while a turn runs ----
  await page.evaluate(() => { location.hash = '#c=2'; });
  await page.waitForFunction(() => !document.getElementById('stop').hidden);
  await enter(page, '/stop');
  await until(async () => (await callsOf(page, 'POST', '/runs/2/interrupt$')).length === 1);
  ok('/stop while a turn runs: what Stop does (POST …/interrupt), nothing sent', (await callsOf(page, 'POST', '/runs/2/interrupt$')).length === 1 && (await callsOf(page, 'POST', '/runs/2/message$')).length === 0);

  // ---- /clear: a new chat like this one, the old one kept ----
  await page.evaluate(() => { location.hash = '#c=1'; });
  await page.waitForFunction(() => document.querySelector('.bxc-msg') && location.hash === '#c=1');
  await enter(page, '/new');
  await page.waitForFunction(() => location.hash === '' || location.hash === '#');
  ok('/new (as /clear): home — the new chat — at once', await page.evaluate(() => !document.querySelector('.bxc-msg')));
  // (the stub's conversation keeps alpha — it was read again on the way back — while your last pick, home's default, is beta)
  ok('…set like the conversation: its model in the picker, not your last pick', (await page.$eval('#msel', (e) => e.value)) === 'p|alpha', await page.$eval('#msel', (e) => e.value));
  ok('…the earlier one still in the list', await page.evaluate(() => [...document.querySelectorAll('.run[data-id="1"]')].some((e) => e.textContent.includes('the plan'))));
  ok('…nothing deleted', (await callsOf(page, 'DELETE', '/runs/')).length === 0);
  await until(async () => (await said(page)).startsWith('New conversation'));
  ok('…said', (await said(page)).includes('your next message starts it') && (await said(page)).includes('The earlier one stays in the list'), await said(page));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

// ---- an xbind whose kit has no commands: today's behaviour ----
{
  const { ctx, page, errors } = await open(true);
  await page.goto(`${ORIGIN}/#c=1`);
  await page.waitForSelector('.bxc-msg');
  await type(page, '/');
  await page.waitForTimeout(200);
  ok('older kit: "/" opens no menu in the agent\'s own conversation', await page.$eval('#slash', (e) => e.hidden).catch(() => true));
  await page.keyboard.type('compact');
  await page.keyboard.press('Enter');
  await until(async () => (await callsOf(page, 'POST', '/runs/1/message$')).length === 1);
  const sent = (await callsOf(page, 'POST', '/runs/1/message$')).pop();
  ok('…a typed "/compact" is a message, as before', sent && sent.body.text === '/compact' && (await callsOf(page, 'POST', '/compact$')).length === 0, JSON.stringify(sent));
  ok('…and nothing failed', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

await browser.close();
done('commands');
