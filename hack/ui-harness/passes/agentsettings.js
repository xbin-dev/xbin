// hack/ui-harness/passes/agentsettings.js — the agent template's settings
// (D413) on a real instance (apps/agent) and its real backend: the dialog
// over a conversation at work, whose answer goes on arriving behind it; the
// brake in its head stops it; two windows open on the settings at once
// change different ones and neither undoes the other (PATCH /config); a
// refusal in the backend's own words at the field; the system prompt and
// Undo; a phone. What is drawn and every way of closing it is
// builtin-templates/agent/test/settings-dialog.mjs's, over a stub.
const { login, shot, checker, noGocryptfs } = require('../lib');

const URL = process.env.URL || 'http://127.0.0.1:8697';
const until = (page, fn, arg, timeout = 20000) => page.waitForFunction(fn, arg ?? null, { timeout, polling: 50 });
const config = (page) => page.evaluate(async () => (await xbin.fetch(`/api/${xbin.self}/config`)).json());
const put = (page, c) => page.evaluate(async (body) => (await xbin.fetch(`/api/${xbin.self}/config`, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) })).status, c);

async function open(page, id) {
  if (!(await page.$('#setdlg[open]'))) await page.click('#gear');
  await page.click(`#setdlg nav [data-page="${id}"]`);
  await until(page, (p) => { const b = document.querySelector('#setdlg .spage'); return b?.dataset.page === p && !b.querySelector('.sgrey'); }, id);
}

async function agentSettings(browser) {
  const { check, skip, done } = checker('agent-settings');
  if (noGocryptfs()) { skip(`apps/agent is held: ${noGocryptfs()}`); return done(); }
  const errors = [];
  const window_ = async (opts) => {
    const s = await login(browser, 'admin', 'admin', opts);
    s.page.on('pageerror', (e) => errors.push(e.message));
    await s.page.goto(`${URL}/c/apps/agent/`);
    await s.page.waitForSelector('#gear:not([hidden])', { timeout: 60000 });
    return s;
  };
  const A = await window_({ viewport: { width: 1300, height: 880 } });
  const { page } = A;
  const was = await config(page);
  try {
    check((await put(page, { ...was, model: 'fake/fake-chat' })) === 200, 'the agent runs on the scripted model');

    // 1. over a conversation at work
    await page.click('#home');
    await page.fill('#msg', 'a slow tool please');
    await page.press('#msg', 'Enter');
    await until(page, () => document.querySelector('#stop') && !document.querySelector('#stop').hidden);
    await open(page, 'limits');
    await until(page, () => !!document.querySelector('#set-halt'));
    check(await page.$eval('#setdlg', (d) => d.matches(':modal')), 'the settings are a dialog over the conversation at work, the brake in its head');
    await shot(page, 'agent-settings-over', { fullPage: false });
    await until(page, () => [...document.querySelectorAll('#timeline .msg.assistant:not(.live)')].length > 0, null, 40000);
    check(await page.$eval('#setdlg', (d) => d.open), 'its answer arrived behind the open settings');
    await until(page, () => !document.querySelector('#set-halt'), null, 20000);
    check(true, 'nothing runs any more: the brake is gone from the head');

    // 2. two windows on the settings at once
    const B = await window_({ viewport: { width: 1300, height: 880 }, colorScheme: 'light' });
    await open(B.page, 'features');
    await open(page, 'limits');
    await page.fill('#sf-maxDepth', '5');
    await Promise.all([page.keyboard.press('Enter'), B.page.click('#sf-approve')]);
    await until(page, () => !!document.querySelector('[data-key="maxDepth"] .sfm.saved'));
    await until(B.page, () => !document.querySelector('[data-key="approve"] .sfm.saving'));
    await B.page.click('#sf-features-titles');
    await until(B.page, async () => (await (await xbin.fetch(`/api/${xbin.self}/config`)).json()).features?.titles === false);
    const c = await config(page);
    check(c.maxDepth === 5 && c.approve === true && c.features.titles === false && c.model === 'fake/fake-chat',
      `two windows' changes stand beside each other (${JSON.stringify({ maxDepth: c.maxDepth, approve: c.approve, titles: c.features.titles })})`);
    await shot(B.page, 'agent-settings-features-light', { fullPage: false });
    await B.ctx.close();

    // 3. refused by the backend
    await page.fill('#sf-idleCompactAfter', 'soon');
    await page.keyboard.press('Tab');
    await until(page, () => !!document.querySelector('[data-key="idleCompactAfter"] .sferr'));
    const why = (await page.textContent('[data-key="idleCompactAfter"] .sferr')).trim();
    check(/^a duration from a minute to a year/.test(why) && (await config(page)).idleCompactAfter === undefined, `a refusal in the backend's words, at the field (${why})`);
    await page.fill('#sf-idleCompactAfter', '');
    await page.keyboard.press('Tab');

    // 4. the instructions
    await open(page, 'instructions');
    const system = (await config(page)).system;
    await page.fill('#sf-system', 'Be brief.');
    await page.click('#setdlg h2');
    await until(page, () => !document.getElementById('system-undo').disabled);
    check((await config(page)).system === 'Be brief.', 'the system prompt is saved when its box is left');
    await page.click('#system-undo');
    await until(page, () => document.getElementById('system-undo').disabled);
    check((await config(page)).system === system, 'Undo: what it was');
    for (const id of ['models', 'classes', 'harnesses', 'skills', 'mcp']) {
      await open(page, id);
      await shot(page, `agent-settings-${id}`, { fullPage: false });
    }
    await page.keyboard.press('Escape');
    check(!(await page.$('#setdlg[open]')), 'Esc closes it');

    // 5. a phone
    const M = await window_({ viewport: { width: 390, height: 780 }, colorScheme: 'light' });
    await M.page.click('.navbtn');
    await M.page.click('#gear');
    check(await M.page.isVisible('#setdlg nav') && !(await M.page.isVisible('#setdlg main')), 'a phone: the list first');
    await open(M.page, 'limits');
    check(await M.page.isVisible('#set-back') && await M.page.$eval('#setdlg main', (m) => m.scrollWidth <= m.clientWidth), '…then the page, which fits');
    await shot(M.page, 'agent-settings-phone', { fullPage: false });
    await M.ctx.close();
  } finally {
    check((await put(page, was)) === 200, 'the config is put back');
  }
  check(!errors.length, `no page errors (${errors.join(' | ')})`);
  await A.ctx.close();
  return done();
}

module.exports = { agentSettings };
