// hack/ui-harness/passes/agentslash.js — xbin's own slash commands in a
// tile's Agent tab (D316: web/agent-commands.js over the chat kit's
// /vendor/chat/commands.js and <bx-chat-composer>), against the scripted
// coding agent (XBIN_AGENT_FAKE: it advertises review, compact and init;
// its "commands a,b" prompt advertises exactly those from then on):
//   - "/" lists xbin's commands beside the agent's, xbin's with its chip;
//     the agent's own /compact in xbin's place;
//   - the agent's advertised /compact wins: sent to it as a prompt, as before;
//   - without one, /compact is refused in words and nothing is sent;
//   - /clear starts a new session of the same coding agent in a new tab,
//     and the earlier one stays open in its own (nothing ended);
//   - /model names a model (the agent's option, set); /help is drawn here;
//   - a command with a file staged is refused, the file kept;
//   - "/etc/hosts …" is a message.
// Screenshots of the menu and of /help: wide dark, narrow light.
const { URL, login, closeCtx, fr, waitFor, openShell, usePersonalScreen, openTile, checker, settle, shotEl } = require('../lib');

const TILE = 'apps/crawler';
const AGENT = `bx-frame[src="${TILE}"] bx-agent`;

async function agentSlash(browser) {
  const { check, skip, done } = checker('agent-slash');
  if (process.env.HARNESS_ISOLATE === '1') { skip('the scripted agent (XBIN_AGENT_FAKE, a host path) can\'t start inside a tile\'s sandbox under HARNESS_ISOLATE=1: run it unisolated'); return done(); }
  const A = await login(browser, 'admin', 'admin', { viewport: { width: 1400, height: 1100 } });
  const page = A.page;
  for (const s of await (await A.ctx.request.get(`${URL}/api/xbin/term/sessions?cwd=apps%2Fcrawler`)).json()) {
    await A.ctx.request.delete(`${URL}/ws/term?session=${encodeURIComponent(s.id)}`); // a session an earlier pass left on the tile
  }
  let prompts = 0;
  page.on('request', (r) => { if (r.method() === 'POST' && /\/api\/xbin\/term\/sessions\/[^/]+\/(queue|prompt)$/.test(new globalThis.URL(r.url()).pathname)) prompts++; });

  await openShell(page);
  await usePersonalScreen(page);
  await openTile(page, TILE);
  await page.locator(`.card[data-path="${TILE}"]`).evaluate((el) => el.scrollIntoView({ block: 'start' }));
  await fr(page, TILE, (f) => f.open('term'));
  fr(page, TILE, (f) => { f.startKind('agent', 'fake'); }).catch(() => {}); // the launcher's pick
  await waitFor(page, (t) => { const a = t.frameFor('apps/crawler')?.testApi().agent(); return !!(a && a.sessionId && a.status === 'idle' && a.commands.includes('compact')); }, null,
    { timeout: 30000, label: 'the agent is up and advertised its commands' });
  const idx = await fr(page, TILE, (f) => f.tabs.length - 1);
  const api = (fn, arg) => fr(page, TILE, (f, t, a) => new Function('a', 'arg', `return (${a.fn})(a, arg)`)(f.agent(a.i), a.arg), { i: idx, fn: fn.toString(), arg: arg ?? null });
  const box = page.locator(`${AGENT} .bxc-compose textarea:visible`).first();
  const said = () => page.locator(`${AGENT} .bxc-said`).first().textContent().then((t) => t.replace(/\s+/g, ' ').trim()).catch(() => '');
  const enter = async (text) => { await box.fill(text); await box.press('Escape'); await box.press('Enter'); };
  const sid = await api((a) => a.sessionId);

  // ---- the menu ----
  await box.fill('/');
  await page.locator(`${AGENT} .bxc-slash .bxc-sc`).first().waitFor({ timeout: 5000 });
  const rows = await page.locator(`${AGENT} .bxc-slash .bxc-sc`).evaluateAll((els) => els.map((e) => ({ cmd: e.dataset.cmd, by: e.dataset.by, chip: !!e.querySelector('.bxc-xb') })));
  const by = (cmd) => (rows.find((r) => r.cmd === cmd) || {}).by;
  check(by('compact') === 'agent' && rows[0].cmd === 'compact' && by('clear') === 'xbin' && by('review') === 'agent' && by('init') === 'agent' && by('help') === 'xbin',
    `"/" lists xbin's commands beside the agent's, its /compact in xbin's place (${JSON.stringify(rows)})`);
  check(rows.every((r) => r.chip === (r.by === 'xbin')), 'xbin\'s rows wear its chip, the agent\'s none');
  await shotEl(page, AGENT, 'agent-slash-menu-1400-dark');
  await box.fill('');

  // ---- the agent's own /compact wins ----
  const p0 = prompts;
  await enter('/compact');
  await waitFor(page, (t, a) => (t.frameFor('apps/crawler')?.testApi().agent(a.i)?.blocks || []).some((b) => b.kind === 'msg' && b.role === 'user' && b.text === '/compact'), { i: idx },
    { timeout: 15000, label: 'its /compact went to it' });
  check(prompts === p0 + 1, `the agent's advertised /compact is sent to it as a prompt, as before (${prompts - p0} prompt)`);

  // ---- without one, /compact is refused in words ----
  await enter('commands review,init');
  await waitFor(page, (t, a) => { const g = t.frameFor('apps/crawler')?.testApi().agent(a.i); return !!g && !g.commands.includes('compact') && g.status === 'idle'; }, { i: idx },
    { timeout: 15000, label: 'the agent no longer advertises /compact' });
  const p1 = prompts;
  await enter('/compact');
  await page.waitForTimeout(300);
  const s1 = await said();
  check(/^\/compact: .+ has no \/compact$/.test(s1) && prompts === p1, `without one, /compact is refused in words and nothing is sent (${JSON.stringify(s1)}, ${prompts - p1} prompts)`);
  check((await api((a) => a.draft)) === '/compact', 'the words stay in the box');

  // ---- /model ----
  await enter('/model fake-fast');
  await waitFor(page, (t, a) => (t.frameFor('apps/crawler')?.testApi().agent(a.i)?.options || []).some((o) => o.id === 'model' && o.current === 'fake-fast'), { i: idx },
    { timeout: 10000, label: 'the model was set' });
  check((await said()) === 'Model set to Fake fast.', `/model fake-fast: the agent's model option set, and said (${await said()})`);

  // ---- a file staged ----
  await api((a) => a.attach([{ name: 'notes.txt', text: 'x' }]));
  const p2 = prompts;
  await enter('/clear');
  await page.waitForTimeout(200);
  check((await said()).startsWith('A command takes no files') && (await api((a) => a.staged.length)) === 1 && prompts === p2 && (await fr(page, TILE, (f) => f.tabs.length - 1)) === idx,
    `a command with a file staged is refused, the file kept, nothing started (${await said()})`);
  await page.locator(`${AGENT} .bxc-staged .bxc-qx`).first().click();

  // ---- not a command ----
  const p3 = prompts;
  await enter('/etc/hosts is broken');
  await waitFor(page, (t, a) => (t.frameFor('apps/crawler')?.testApi().agent(a.i)?.blocks || []).some((b) => b.kind === 'msg' && b.role === 'user' && b.text === '/etc/hosts is broken'), { i: idx },
    { timeout: 15000, label: 'the message went' });
  check(prompts === p3 + 1, '"/etc/hosts is broken" is a message');
  await waitFor(page, (t, a) => t.frameFor('apps/crawler')?.testApi().agent(a.i)?.status === 'idle', { i: idx }, { timeout: 15000, label: 'idle again' });

  // ---- /help ----
  await enter('/help');
  await page.locator(`${AGENT} .bxc-help dt`).first().waitFor({ timeout: 5000 });
  const help = await page.locator(`${AGENT} .bxc-help dt`).evaluateAll((els) => els.map((e) => `${e.dataset.by}:${e.dataset.cmd}`));
  // (the agent advertises no /compact now: xbin's row is back, saying why it can't run)
  check(help.includes('xbin:clear') && help.includes('agent:review') && help.includes('xbin:compact') && !help.includes('agent:compact') && help.includes('xbin:help'),
    `/help lists this tab's commands, whose each is (${JSON.stringify(help)})`);
  await shotEl(page, AGENT, 'agent-slash-help-1400-dark');
  // …and narrow, in the light theme (from here on: the rest reads no colour)
  await page.setViewportSize({ width: 420, height: 860 });
  await page.emulateMedia({ colorScheme: 'light' });
  await settle(page);
  await shotEl(page, AGENT, 'agent-slash-help-420-light');
  await box.press('Escape');
  await box.fill('/');
  await page.locator(`${AGENT} .bxc-slash .bxc-sc`).first().waitFor({ timeout: 5000 });
  await shotEl(page, AGENT, 'agent-slash-menu-420-light');
  await box.fill('');
  await page.setViewportSize({ width: 1400, height: 1100 });
  await settle(page);

  // ---- /clear: a new session of the same agent; the earlier one stays ----
  const before = await fr(page, TILE, (f) => f.tabs.length);
  const p4 = prompts;
  await enter('/clear');
  await waitFor(page, (t, n) => (t.frameFor('apps/crawler')?.testApi().tabs.length || 0) > n, before, { timeout: 15000, label: 'a new tab' });
  const n = await fr(page, TILE, (f) => f.tabs.length);
  await waitFor(page, (t, i) => { const a = t.frameFor('apps/crawler')?.testApi().agent(i); return !!(a && a.sessionId); }, n - 1, { timeout: 30000, label: 'the new session started' });
  const fresh = await fr(page, TILE, (f, t, i) => { const a = f.agent(i); return { id: a.sessionId, provider: a.provider, users: a.blocks.filter((b) => b.kind === 'msg' && b.role === 'user').length }; }, n - 1);
  const old = await fr(page, TILE, (f, t, i) => { const a = f.agent(i); return a && { id: a.sessionId, status: a.status }; }, idx);
  check(n === before + 1 && fresh.id && fresh.id !== sid && fresh.provider === 'fake' && fresh.users === 0, `/clear: a new session of the same coding agent in a new tab, empty (${JSON.stringify(fresh)})`);
  check(old && old.id === sid && old.status !== 'exited' && prompts === p4, `…the earlier one stays open in its tab, nothing sent or ended (${JSON.stringify(old)})`);
  const list = await (await A.ctx.request.get(`${URL}/api/xbin/term/sessions?cwd=apps%2Fcrawler`)).json();
  check(list.some((s) => s.id === sid) && list.some((s) => s.id === fresh.id), `…both sessions are on the tile (${list.map((s) => s.id).join(', ')})`);
  await fr(page, TILE, (f, t, i) => f.closeTab(i), n - 1).catch(() => {});
  await fr(page, TILE, (f, t, i) => f.closeTab(i), idx).catch(() => {});
  await settle(page);
  for (const s of list) await A.ctx.request.delete(`${URL}/ws/term?session=${encodeURIComponent(s.id)}`).catch(() => {});
  await closeCtx(A.ctx, A.page);
  done();
}

module.exports = { agentSlash };
