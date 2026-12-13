// ws-commands.mjs — xbin's own slash commands on the workspace agent's page
// (D316: ws/commands.js through the chat kit's composer and its
// /vendor/chat/commands.js) against the stubbed backend (test/ws-stub.mjs):
// "/" lists xbin's commands with its chip (one that can't run now says why);
// /compact calls the compact route and sends no message; /help draws the
// list in the composer; /clear starts a new session like the one in view
// and keeps the earlier one; /stop stops a running turn and says "nothing is
// running" otherwise; /model opens the scope panel's models; "/etc/hosts …"
// and "/foo" are sent as messages.
//
//   node test/ws-commands.mjs        (needs playwright + a chromium build)
import { launch, checker } from './backend.mjs';
import { openWs, fresh, SESSIONS, FULL, EMPTY, msg } from './ws-stub.mjs';

const { ok, done } = checker();
const browser = await launch();
const calls = (page, method, re) => page.evaluate(([m, s]) => window.__calls.filter((c) => c.method === m && new RegExp(s).test(c.url))
  .map((c) => ({ url: c.url, body: c.body ? JSON.parse(c.body) : null })), [method, re.source]);
const until = async (f, ms = 4000) => { for (const t0 = Date.now(); Date.now() - t0 < ms;) { if (await f()) return true; await new Promise((r) => setTimeout(r, 40)); } return false; };
const BOX = 'bx-chat-composer textarea';
const said = (page) => page.$eval('bx-chat-composer .bxc-said', (e) => e.textContent.replace(/\s+/g, ' ').trim()).catch(() => '');
// (a message on its way holds the next Send — the composer's `sending` — until its answer is back: wait for that first)
const enter = async (page, text) => {
  await page.waitForFunction(() => { const c = document.querySelector('bx-chat-composer'); return c && !c.sending; });
  await page.fill(BOX, text); await page.focus(BOX); await page.keyboard.press('Escape'); await page.keyboard.press('Enter');
};
const testApi = (page) => page.evaluate(() => window.wsAgentPage.testApi());

const seed = (status = 'idle') => ({
  sessions: fresh(SESSIONS).slice(0, 2).map((s) => ({ ...s, status: s.main ? status : 'idle', agents: 0, requests: 0 })), full: FULL, empty: EMPTY,
  state: { user: 'ana', mode: 'workspace', delegation: { workspace: true, paused: false }, models: { default: 'hosted/big', models: [{ id: 'hosted/big', name: 'big' }, { id: 'local/llama', name: 'local-llama' }] } },
  views: { 1: { run: { status }, messages: [msg(1, 'user', 'What is open in Orders?'), msg(2, 'assistant', 'Three orders are open.')] } },
});
// the compact route (the stub has none): 200, recorded
const compactRoute = () => {
  const f = window.xbin.fetch;
  window.xbin.fetch = async (url, opt = {}) => (/\/runs\/\d+\/compact$/.test(url)
    ? (window.__calls.push({ method: opt.method || 'GET', url, body: opt.body }), new Response('{"ok":"true"}', { headers: { 'Content-Type': 'application/json' } }))
    : f(url, opt));
};

{
  const { ctx, page, errors } = await openWs(browser, seed(), { width: 1100 });
  await ctx.addInitScript(compactRoute);
  await page.reload();
  await page.waitForFunction(() => window.wsAgentPage && window.wsAgentPage.testApi().sel === 1);
  await page.waitForSelector('.bxc-msg');

  // ---- the menu ----
  await page.fill(BOX, '/');
  await page.waitForSelector('bx-chat-composer .bxc-slash .bxc-sc');
  const rows = await page.$$eval('bx-chat-composer .bxc-sc', (els) => els.map((e) => ({ cmd: e.dataset.cmd, by: e.dataset.by, chip: !!e.querySelector('.bxc-xb'), d: e.querySelector('.bxc-d').textContent.trim() })));
  ok('"/" lists xbin\'s commands, each with its chip', JSON.stringify(rows.map((r) => r.cmd)) === '["compact","clear","stop","model","help"]' && rows.every((r) => r.by === 'xbin' && r.chip), JSON.stringify(rows));
  ok('…one that can\'t run now says why', rows.find((r) => r.cmd === 'stop').d === 'not now: nothing is running');
  ok('…in the page\'s words for a conversation', rows.find((r) => r.cmd === 'clear').d === 'Start over in a new session with the same settings; this one is kept');

  // ---- /compact ----
  await enter(page, '/compact');
  await until(async () => (await calls(page, 'POST', /\/runs\/1\/compact$/)).length === 1);
  ok('/compact: POST /runs/1/compact, no message', (await calls(page, 'POST', /\/runs\/1\/compact$/)).length === 1 && (await calls(page, 'POST', /\/message$/)).length === 0);
  ok('…the box empties, and it says so in a live region', (await page.inputValue(BOX)) === '' && (await said(page)) === 'Compacting earlier turns…'
    && (await page.$eval('bx-chat-composer .bxc-said', (e) => e.getAttribute('role'))) === 'status', await said(page));

  // ---- /help ----
  await enter(page, '/help');
  await page.waitForSelector('bx-chat-composer .bxc-help dt');
  const help = await page.$$eval('bx-chat-composer .bxc-help dt', (els) => els.map((e) => e.dataset.cmd));
  ok('/help: the list, drawn in the composer', JSON.stringify(help) === '["compact","clear","stop","model","help"]', JSON.stringify(help));
  ok('…no message sent', (await calls(page, 'POST', /\/message$/)).length === 0);
  await page.keyboard.press('Escape');
  ok('Esc closes it', !(await page.$('bx-chat-composer .bxc-help')));

  // ---- /stop with nothing running ----
  await enter(page, '/stop');
  ok('/stop with nothing running: says so, sends nothing', (await said(page)) === '/stop: nothing is running' && (await calls(page, 'POST', /\/(interrupt|message)$/)).length === 0, await said(page));

  // ---- messages ----
  for (const t of ['/etc/hosts is broken', '/foo']) {
    const n = (await calls(page, 'POST', /\/runs\/1\/message$/)).length;
    await enter(page, t);
    await until(async () => (await calls(page, 'POST', /\/runs\/1\/message$/)).length > n);
    const last = (await calls(page, 'POST', /\/runs\/1\/message$/)).pop();
    ok(`"${t}" is a message`, last && last.body.text === t, JSON.stringify(last));
  }

  // ---- /model ----
  await enter(page, '/model');
  await until(async () => (await testApi(page)).pop === 'scope');
  ok('/model: the scope panel opens on its models', (await testApi(page)).pop === 'scope' && !!(await page.$('.wsp-pop')));
  await page.keyboard.press('Escape');
  await until(async () => (await testApi(page)).pop === '');

  // ---- /clear: a new session like this one, the earlier one kept ----
  const before = (await testApi(page)).sessions;
  await enter(page, '/clear');
  await until(async () => (await testApi(page)).sel !== 1);
  const after = await testApi(page);
  const made = (await calls(page, 'POST', /\/ws\/sessions$/)).filter((c) => c.body && c.body.from === 1);
  ok('/clear: a new session from the one in view (its scope and model), opened at once', made.length === 1 && after.sel !== 1 && after.sessions.includes(after.sel), JSON.stringify({ made, after }));
  ok('…the earlier one kept', before.every((id) => after.sessions.includes(id)) && (await calls(page, 'DELETE', /./)).length === 0 && (await calls(page, 'PATCH', /\/ws\/sessions\/1$/)).length === 0);
  await until(async () => (await said(page)).startsWith('A new session'));
  ok('…said', (await said(page)) === 'A new session was started; the earlier one is in Sessions.', await said(page));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

// ---- /stop while a turn runs ----
{
  const { ctx, page, errors } = await openWs(browser, seed('running'));
  await page.waitForSelector('.bxc-msg');
  await enter(page, '/stop');
  await until(async () => (await calls(page, 'POST', /\/runs\/1\/interrupt$/)).length === 1);
  ok('/stop while a turn runs: what Stop does, nothing sent', (await calls(page, 'POST', /\/runs\/1\/interrupt$/)).length === 1 && (await calls(page, 'POST', /\/message$/)).length === 0);
  ok('no page errors (running)', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

await browser.close();
done('workspace agent commands');
