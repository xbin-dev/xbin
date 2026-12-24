// hack/ui-harness/passes/agentidle.js — "Summarise a conversation after it
// has rested" in the workspace agent's Preferences (D327; the dock's
// <bx-agent-prefs>, web/bx-agent-panels.js; the words web/agent-prefs.js
// IDLE). Two parts (HARNESS_PART; unset: both):
//
//   faked — on agentchrome.js's faked delegation, at 1280 and 430 px: six
//     hours, the default, by default and marked so, what it does said under
//     it; a pick is saved ({idleCompact} to /agent/prefs) and read back when
//     the panel opens again; a value of the API's own ("90m") is shown as it
//     is, in its place, and goes once another is picked; the control fits
//     the dock. Screenshots out/agent-idle[-custom][-430]-{dark,light}.png
//     ($IDLE_SHOTS: copied there too). And D334's switch beside it, "Let my
//     agent send its tile agents on after a failure": on by default, said
//     what it is, off saved at once ({nudge: false}) and shown so again, on
//     again armed ({nudge: null}). Screenshots out/agent-nudge[-430]-*.png.
//     And D362's "Let my agent see and arrange my screens", the same way
//     ({screens: false} / {screens: null}): out/agent-screens-pref[-430]-*.png.
//   real — the real xbind and the real holder xbin/wsagent (sandboxes:
//     HARNESS_ISOLATE=1; SKIP without): a pick reaches xbind, holds through
//     a reload of the page, and reaches the agent's backend — which says
//     what it follows (GET /ws/state idleCompact {after, afterMs, from}) and
//     makes its own /ws/prefs agree, and refuses its own API's other value;
//     a value set through xbind's API is shown as such and followed. What it
//     changes is put back as it found it.
const fs = require('fs');
const path = require('path');
const { URL, OUT, login, shot, checker, log, sleep } = require('../lib');
const { fakeDelegation } = require('./agentchrome');
const R = require('./wsagentpage'); // the real holder's plumbing

const DOCK = 'bx-agent-dock';
const PREFS = `${DOCK} bx-agent-prefs`;
const SEL = `${PREFS} select[data-idle-compact]`;
const PART = process.env.HARNESS_PART || '';

// the control as drawn: its value, its options' words (the selected one marked *), the options of the API's own
const control = (page) => page.$eval(SEL, (s) => ({ value: s.value, options: [...s.options].map((o) => `${o.selected ? '*' : ''}${o.textContent.trim()}`),
  custom: [...s.options].filter((o) => o.hasAttribute('data-custom')).map((o) => o.value) }));

// openPrefs(page): Preferences from the dock's own menu, read anew (the panel reads the preferences each time it shows)
async function openPrefs(page) {
  await page.evaluate(() => document.querySelector('bx-agent-dock').show('activity'));
  await page.waitForSelector(`${DOCK} bx-agent-activity`);
  await page.click(`${DOCK} [data-back]`); // (⋯ is the conversation's row's: D412)
  await page.click(`${DOCK} [data-menu]`);
  await page.click(`${DOCK} .menu [data-view="prefs"]`);
  await page.waitForSelector(SEL);
}

async function keepShots(page, name) {
  await page.$eval(PREFS, (el) => el.shadowRoot.querySelector('[data-idle]').scrollIntoView({ block: 'center' }));
  for (const scheme of ['dark', 'light']) {
    await page.emulateMedia({ colorScheme: scheme });
    await sleep(200);
    await shot(page, `${name}-${scheme}`, { fullPage: false });
    if (process.env.IDLE_SHOTS) { fs.mkdirSync(process.env.IDLE_SHOTS, { recursive: true }); fs.copyFileSync(path.join(OUT, `${name}-${scheme}.png`), path.join(process.env.IDLE_SHOTS, `${name}-${scheme}.png`)); }
  }
  await page.emulateMedia({ colorScheme: null });
}

async function faked(browser, check, width) {
  const tag = width < 640 ? '-430' : '';
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width, height: 900 } });
  const S = await fakeDelegation(ctx);
  // the faked route keeps idleCompact too (null takes it back), then answers as before
  await ctx.route('**/api/xbin/agent/prefs', (route) => {
    if (route.request().method() === 'PUT') {
      const p = route.request().postDataJSON() || {};
      if ('idleCompact' in p) { if (p.idleCompact === null) delete S.prefs.idleCompact; else S.prefs.idleCompact = p.idleCompact; }
      if ('nudge' in p) { if (p.nudge === null) delete S.prefs.nudge; else S.prefs.nudge = p.nudge; } // (D334)
      if ('screens' in p) { if (p.screens === null) delete S.prefs.screens; else S.prefs.screens = p.screens; } // (D362)
    }
    return route.fallback();
  });
  const sent = () => S.sent.filter((c) => c.m === 'PUT' && c.p === '/agent/prefs');
  const text = (sel) => page.textContent(sel).then((t) => (t || '').replace(/\s+/g, ' ').trim());
  await page.goto(`${URL}/xbin/agent`);
  await page.waitForSelector(`${DOCK} header`);
  await openPrefs(page);

  const c0 = await control(page);
  const words = await text(`${PREFS} [data-idle]`), tipOf = (sel) => page.$eval(`${PREFS} ${sel}`, (e) => e.dataset.tip || e.querySelector('[data-tip]')?.dataset.tip || ''); // (what it does is its tip, D414)
  check(c0.value === '6h' && c0.options.join(' | ') === '1 hour | *6 hours (default) | 1 day | 1 week | Never' && !c0.custom.length
    && /Summarise a conversation after it has rested/i.test(words) && /works from a summary of the older turns; they stay readable, dimmed\. It happens when you next open or message the conversation\./.test(await tipOf('[data-idle]')),
  `[${width}] Preferences: when a conversation that has rested is summarised — six hours, the default, marked so; what it does, its tip (${c0.options.join(' | ')})`);
  const fits = await page.$eval(SEL, (sel) => { const d = document.querySelector('bx-agent-dock').getBoundingClientRect(), r = sel.getBoundingClientRect(); return r.right <= d.right + 1 && r.left >= d.left - 1 && r.width >= 180; });
  check(fits && !/·/.test(words), `[${width}] …the control fits the dock, and no middot`);
  await keepShots(page, `agent-idle${tag}`);

  await page.selectOption(SEL, '1d');
  for (let i = 0; i < 50 && S.prefs.idleCompact !== '1d'; i++) await page.waitForTimeout(40);
  check(sent().length === 1 && JSON.stringify(sent()[0].body) === '{"idleCompact":"1d"}' && S.prefs.idleCompact === '1d',
    `[${width}] …picking a day saves it: {idleCompact: "1d"} to /agent/prefs (${JSON.stringify(sent().map((c) => c.body))})`);
  await openPrefs(page);
  const c1 = await control(page);
  check(c1.value === '1d' && c1.options.includes('*1 day'), `[${width}] …and it is what the panel shows when it opens again (${c1.options.join(' | ')})`);

  // a value of the API's own: as it is, in its place, kept until another is picked
  S.prefs.idleCompact = '90m';
  await openPrefs(page);
  const c2 = await control(page);
  check(c2.value === '90m' && c2.options.join(' | ') === '1 hour | *90 minutes (set through the API) | 6 hours (default) | 1 day | 1 week | Never' && c2.custom.join() === '90m',
    `[${width}] …a duration set through the API is shown as it is (${c2.options.join(' | ')})`);
  await keepShots(page, `agent-idle-custom${tag}`);
  await page.selectOption(SEL, '1h');
  for (let i = 0; i < 50 && S.prefs.idleCompact !== '1h'; i++) await page.waitForTimeout(40);
  const c3 = await control(page);
  check(S.prefs.idleCompact === '1h' && sent().length === 2 && c3.value === '1h' && !c3.custom.length, `[${width}] …and goes once another is picked (${c3.options.join(' | ')})`);

  // D334: whether the agent may send its tile agents on after a failure with xbin's words — on by default; off saved at
  // once; on again only a moment after the panel shows (it widens what the agent does unasked: armed like Allow)
  const BOX = `${PREFS} input[data-nudge-pref]`;
  const nudged = () => sent().filter((c) => c.body && 'nudge' in c.body).map((c) => JSON.stringify(c.body));
  await openPrefs(page);
  await page.waitForSelector(BOX);
  const n0 = await page.$eval(BOX, (b) => b.checked);
  const nw = await text(`${PREFS} [data-nudge]`);
  check(n0 && /Let my agent send its tile agents on after a failure/.test(nw) && /^In xbin’s own words: /.test(await tipOf('[data-nudge]')) && !/·/.test(nw),
    `[${width}] Preferences: sending tile agents on after a failure with xbin's words — on by default, what it is its tip (${nw})`);
  await page.$eval(PREFS, (el) => el.shadowRoot.querySelector('[data-nudge]').scrollIntoView({ block: 'center' }));
  for (const scheme of ['dark', 'light']) { await page.emulateMedia({ colorScheme: scheme }); await sleep(200); await shot(page, `agent-nudge${tag}-${scheme}`, { fullPage: false }); }
  await page.emulateMedia({ colorScheme: null });
  await page.click(BOX);
  for (let i = 0; i < 50 && S.prefs.nudge !== false; i++) await page.waitForTimeout(40);
  check(S.prefs.nudge === false && nudged().join() === '{"nudge":false}', `[${width}] …turned off at once (narrowing is never held): {nudge: false} (${nudged().join(' ')})`);
  await openPrefs(page);
  await page.waitForSelector(BOX);
  check(!(await page.$eval(BOX, (b) => b.checked)), `[${width}] …and off when the panel opens again`);
  await page.waitForTimeout(900); // (turning it on is armed like Allow: a click a moment after the panel shows)
  await page.click(BOX);
  for (let i = 0; i < 50 && 'nudge' in S.prefs; i++) await page.waitForTimeout(40);
  check(!('nudge' in S.prefs) && nudged().join(' ') === '{"nudge":false} {"nudge":null}', `[${width}] …on again, armed: {nudge: null} — the default (${nudged().join(' ')})`);
  check(await page.$eval(BOX, (b) => b.getAttribute('data-widen') === 'on'), `[${width}] …turning it on is a widening control (data-widen="on": WidenGuard's)`);

  // D362: whether the agent sees and arranges the person's own screens — the same switch's rules, its own key
  const SBOX = `${PREFS} input[data-screens-pref]`;
  const screened = () => sent().filter((c) => c.body && 'screens' in c.body).map((c) => JSON.stringify(c.body));
  await openPrefs(page);
  await page.waitForSelector(SBOX);
  const s0 = await page.$eval(SBOX, (b) => b.checked);
  const sw = await text(`${PREFS} [data-screens]`);
  check(s0 && /Let my agent see and arrange my screens/.test(sw) && /plan lines you approve\. Off, it sees only shared screens/.test(await tipOf('[data-screens]')) && !/·/.test(sw),
    `[${width}] Preferences: "Let my agent see and arrange my screens" — on by default, what it is its tip (${sw})`);
  await page.$eval(PREFS, (el) => el.shadowRoot.querySelector('[data-screens]').scrollIntoView({ block: 'center' }));
  for (const scheme of ['dark', 'light']) { await page.emulateMedia({ colorScheme: scheme }); await sleep(200); await shot(page, `agent-screens-pref${tag}-${scheme}`, { fullPage: false }); }
  await page.emulateMedia({ colorScheme: null });
  await page.click(SBOX);
  for (let i = 0; i < 50 && S.prefs.screens !== false; i++) await page.waitForTimeout(40);
  check(S.prefs.screens === false && screened().join() === '{"screens":false}', `[${width}] …turned off at once: {screens: false} (${screened().join(' ')})`);
  await openPrefs(page);
  await page.waitForSelector(SBOX);
  check(!(await page.$eval(SBOX, (b) => b.checked)), `[${width}] …and off when the panel opens again`);
  await page.waitForTimeout(900); // (turning it on widens what the agent reads: armed like Allow)
  await page.click(SBOX);
  for (let i = 0; i < 50 && 'screens' in S.prefs; i++) await page.waitForTimeout(40);
  check(!('screens' in S.prefs) && screened().join(' ') === '{"screens":false} {"screens":null}' && await page.$eval(SBOX, (b) => b.getAttribute('data-widen') === 'on'),
    `[${width}] …on again, armed: {screens: null} — the default (${screened().join(' ')})`);
  await ctx.close();
}

async function real(browser, check, skip) {
  const why = R.noHolder();
  if (why) { skip(`the real holder (${R.AGENT}): ${why} — only the faked part ran`); return; }
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 900 } });
  const call = R.caller(ctx);
  if ((await R.shipped(call)) !== R.AGENT) { skip(`the real holder: this xbind ships no ${R.AGENT} — only the faked part ran`); await ctx.close(); return; }
  const found = await R.snapshot(call);
  const was = ((await call('GET', '/agent/prefs')).data || {}).idleCompact ?? null;
  const backend = async () => ((await call('GET', `/api/${R.AGENT}/ws/state`)).data || {}).idleCompact || {};
  try {
    await R.connectModel(call);
    await R.agentOn(call);
    await call('PUT', '/agent/prefs', { idleCompact: null });
    await page.goto(`${URL}/xbin/agent`);
    await page.waitForSelector(`${DOCK} header`);
    const t0 = Date.now();
    await R.agentFrame(page); // (a --dev xbind compiles the backend on its first use)
    log(`agentIdle: the holder's page was up after ${Math.round((Date.now() - t0) / 1000)} s`);
    await openPrefs(page);
    const c0 = await control(page);
    const b0 = await R.until(async () => { const b = await backend(); return b.from === 'default' && b; }, 'the backend follows six hours, the default', 30000);
    check(c0.value === '6h' && c0.options.includes('*6 hours (default)') && b0.after === '6h' && b0.afterMs === 6 * 3600000,
      `[real] six hours by default — what the agent's backend follows too (GET /ws/state idleCompact ${JSON.stringify(b0)})`);
    await page.selectOption(SEL, '1h');
    await R.until(async () => ((await call('GET', '/agent/prefs')).data || {}).idleCompact === '1h', 'xbind keeps the pick', 10000);
    await page.reload();
    await page.waitForSelector(`${DOCK} header`);
    await openPrefs(page);
    const c1 = await control(page);
    const b1 = await R.until(async () => { const b = await backend(); return b.from === 'xbin' && b.after === '1h' && b; }, 'the backend follows the pick', 30000);
    const own = (await call('GET', `/api/${R.AGENT}/ws/prefs`)).data || {};
    check(c1.value === '1h' && b1.afterMs === 3600000 && own.idleCompact === '1h' && own.idleCompactFrom === 'xbin',
      `[real] a pick (1 hour) holds through a reload, reaches the agent's backend, which follows xbin's (${JSON.stringify(b1)}), and its own /ws/prefs agrees (${JSON.stringify({ idleCompact: own.idleCompact, from: own.idleCompactFrom })})`);
    const refused = await call('PUT', `/api/${R.AGENT}/ws/prefs`, { idleCompact: '12h' });
    check(refused.status === 409 && refused.data && refused.data.code === 'set-in-xbin', `[real] …and the backend's own API can't say otherwise (${refused.status} ${refused.text.slice(0, 160)})`);
    await call('PUT', '/agent/prefs', { idleCompact: '90m' });
    await openPrefs(page);
    const c2 = await control(page);
    const b2 = await R.until(async () => { const b = await backend(); return b.after === '90m' && b; }, "the backend follows the API's value", 30000);
    check(c2.value === '90m' && c2.options.includes('*90 minutes (set through the API)') && b2.from === 'xbin' && b2.afterMs === 90 * 60000,
      `[real] a duration set through xbind's API is shown as such and followed (${c2.options.join(' | ')}; ${JSON.stringify(b2)})`);
    await shot(page, 'agent-idle-real', { fullPage: false });
  } finally {
    await call('PUT', '/agent/prefs', { idleCompact: was });
    await ctx.close();
    if (found) await R.putBackChecked(browser, found, check);
  }
}

async function agentIdle(browser) {
  const { check, skip, done } = checker('agent-idle');
  if (!PART || PART === 'faked') for (const width of [1280, 430]) await faked(browser, check, width);
  if (!PART || PART === 'real') await real(browser, check, skip);
  done();
}

module.exports = { agentIdle };
