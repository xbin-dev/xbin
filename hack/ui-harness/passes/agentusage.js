// hack/ui-harness/passes/agentusage.js — covers D360: a person's coding
// agents' account and plan usage, as the running adapter reports it, on
// the real API with the scripted coding agent — the admin's home holds
// .fakeacp/account.json, which makes "fake" say an account and its usage
// as claude-agent-acp does (sdk/acp/acptest accountMode), unisolated:
//   1. the Agent tab's header: after a turn, the plan ("Claude Max") and
//      the meter that binds (the 5-hour window, 64%, "resets in …"); a
//      turn the plan's limit refused (quota-out) ends with the one fixed
//      sentence in the transcript, and the header says "Plan limit
//      reached" and when it resets;
//   2. Settings → You → Coding agents: the fake's Sign-in column carries
//      its binding meter; opened, its home login's line has the plan, the
//      email, the meters with their resets, "seen …"; a saved Claude
//      setup-token's row says "Claude subscription" and "usage appears
//      after the first turn" — never a blank; an API key's, "an API key
//      has no plan usage"; "Show my account's email" off hides the email;
//   3. nobody else: a second signed-in person (dev1) and another admin
//      session that isn't the admin's own (view-as dev1) see none of it —
//      the route answers their own (nothing), and no element draws.
// Both themes, 1400 wide: agent-usage-{header,exceeded,settings}-{dark,light}.png.
'use strict';
const fs = require('fs');
const path = require('path');
const { URL, login, closeCtx, openShell, usePersonalScreen, openTile, settle, sleep, sh, fr, waitFor, waitSel, shotEl, checker } = require('../lib');

const TILE = 'apps/agent-usage'; // the admin's own tile, made here: its sessions mount the admin's real home
const FRAME = `bx-frame[src="${TILE}"]`;
const HEAD = `${FRAME} bx-agent bx-agent-usage[face="header"]`;
const WIN = 'bx-shell bx-settings';
const EL = `${WIN} bx-harness-prefs`;
const ROW = (id) => `${EL} tbody[data-harness="${id}"]`;
const API = `${URL}/api/xbin`;
const TOKEN = 'sk-ant-oat01-FAKEFAKE-usage-token-0001', KEY = 'sk-ant-api03-FAKEFAKE-usage-key-0001'; // obvious fakes
const EMAIL = 'admin@example.test';
const enc = encodeURIComponent;

async function agentUsage(browser) {
  const { check, skip, done } = checker('agent-usage');
  if (process.env.HARNESS_ISOLATE === '1') { skip('the scripted agent is a host path: run it unisolated'); return done(); }
  const WS = process.env.WS;
  if (!WS) { skip('no WS (run.sh exports it)'); return done(); }
  const home = path.join(WS, 'homes', 'admin', '.fakeacp');
  fs.mkdirSync(home, { recursive: true });
  fs.writeFileSync(path.join(home, 'account.json'), JSON.stringify({ label: 'Claude Max', email: EMAIL, organization: 'Harness Org', plan: 'max' }));
  fs.writeFileSync(path.join(home, 'quota.json'), JSON.stringify({ five_hour: 64, seven_day: 41.5 }));
  const leaks = []; // every answer the others got: none may name the admin's account
  try {
    for (const scheme of ['dark', 'light']) {
      const L = `[${scheme}]`;
      const A = await login(browser, 'admin', 'admin', { viewport: { width: 1400, height: 1100 }, colorScheme: scheme });
      const { ctx, page } = A;
      const errs = [];
      page.on('pageerror', (e) => errs.push(e.message));
      const get = async (p) => (await ctx.request.get(API + p)).json().catch(() => null);
      for (const s of (await get(`/term/sessions?cwd=${enc(TILE)}`)) || []) await ctx.request.delete(`${URL}/ws/term?session=${enc(s.id)}`);
      for (const h of (await get('/agent/signins'))?.harnesses || []) for (const s of h.signins || []) await ctx.request.delete(`${API}/agent/signins/${s.id}`);
      await ctx.request.put(`${API}/agent/signins/policy`, { data: { enabled: true } });
      await ctx.request.post(`${API}/agent/signins`, { data: { harness: 'claude', secret: TOKEN, name: 'Token' } });
      await ctx.request.post(`${API}/agent/signins`, { data: { harness: 'claude', secret: KEY, name: 'Key' } });
      const made = await ctx.request.post(`${API}/create`, { data: { path: TILE, owner: 'user:admin', runtime: 'static', title: 'Agent usage' } });
      if (!made.ok() && made.status() !== 409) check(false, `${L} the admin's own tile ${TILE} is made (${made.status()} ${await made.text()})`);

      // ---- 1. the Agent tab's header ----
      await openShell(page);
      await usePersonalScreen(page);
      await openTile(page, TILE);
      await page.locator(`.card[data-path="${TILE}"]`).evaluate((el) => el.scrollIntoView({ block: 'start' }));
      // The header asks which snapshot its session reports into as soon as it
      // knows the session's id — and xbind answers "none" until the session's
      // sign-in is settled, moments later. An ask that early used to be the
      // only one: the header stayed empty for good (one run in a loaded whole
      // harness; a person who opened a session quickly). Forced here: every
      // such ask is answered "none" until the first turn is over, then a turn
      // makes the agent report its usage — the header must ask again.
      let early = true;
      await page.route(/\/api\/xbin\/agent\/usage\?session=/, (route) => (early
        ? route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ key: '', usage: null }) })
        : route.continue()));
      await fr(page, TILE, (f) => f.open('term'));
      await fr(page, TILE, (f) => f.newAgent());
      await waitSel(page, `${FRAME} bx-agent`, { timeout: 15000 });
      await waitFor(page, (t, p) => (t.frameFor(p)?.testApi().agent()?.provider) !== undefined, TILE, { timeout: 10000, label: 'providers loaded' });
      await fr(page, TILE, (f) => f.agent().setProvider('fake'));
      await fr(page, TILE, (f) => f.agent().send('hello'));
      await waitFor(page, (t, p) => t.frameFor(p)?.testApi().agent()?.status === 'idle' && !!t.frameFor(p)?.testApi().agent()?.sessionId, TILE, { timeout: 15000, label: 'the first turn ended' });
      const head = page.locator(HEAD);
      check((await head.locator('[data-usage-meter]').count()) === 0, `${L} while xbind answers "none" for the session, the header shows no meter`);
      early = false;
      await fr(page, TILE, (f) => f.agent().send('quota 64'));
      await waitFor(page, (t, p) => t.frameFor(p)?.testApi().agent()?.status === 'idle', TILE, { timeout: 15000, label: 'the turn that reports usage ended' });
      await head.locator('[data-usage-meter]').waitFor({ timeout: 10000 });
      const plan = await head.locator('[data-usage-plan]').innerText();
      const meter = await head.locator('[data-usage-meter]').innerText();
      check(plan === 'Claude Max' && /5-hour limit\s*64%\s*resets in \d/.test(meter), `${L} the header: the plan and the binding meter (${plan} | ${meter.replace(/\s+/g, ' ')})`);
      check(!(await head.innerText()).includes('·'), `${L} no middle dot in the header`);
      await shotEl(page, `${FRAME} .pop`, `agent-usage-header-${scheme}`);

      await fr(page, TILE, (f) => f.agent().send('quota-out'));
      await head.locator('[data-usage-exceeded]').waitFor({ timeout: 10000 });
      const ex = await head.locator('[data-usage-exceeded]').innerText();
      check(/Plan limit reached\s*resets in \d/.test(ex), `${L} a used-up plan: "Plan limit reached" and when it resets (${ex.replace(/\s+/g, ' ')})`);
      // the session's recorded stream (what anyone who may read the session gets): the fixed sentence, nothing of the account
      const sid = await fr(page, TILE, (f) => f.agent().sessionId);
      const evs = await (await ctx.request.get(`${API}/term/sessions/${enc(sid)}/events`)).text();
      check(evs.includes('"errorKind":"quota_exceeded"') && evs.includes("The plan's usage limit was reached") && !evs.includes(EMAIL) && !evs.includes('Harness Org') && !evs.includes('five_hour') && !evs.includes('Claude Max'),
        `${L} the session's events: the fixed sentence and errorKind, nothing of the account or its usage (${evs.length} bytes)`);
      const status = await page.locator(`${FRAME} bx-agent .status .err`).innerText().catch(() => '');
      check(status.includes("The plan's usage limit was reached"), `${L} the status line says it in the same words (${status})`);
      await shotEl(page, `${FRAME} .pop`, `agent-usage-exceeded-${scheme}`);

      // ---- 2. Settings → You → Coding agents ----
      await sh(page, (t) => t.openSettings('coding-agents'));
      await page.locator(ROW('fake')).waitFor({ timeout: 15000 });
      await settle(page);
      const chip = page.locator(`${ROW('fake')} bx-agent-usage[face="chip"]`);
      await chip.locator('[data-usage-exceeded], [data-usage-meter]').first().waitFor({ timeout: 10000 });
      const chipText = (await chip.evaluate((e) => e.shadowRoot.textContent)).replace(/\s+/g, ' ');
      check(/Plan limit reached|64%/.test(chipText), `${L} the Sign-in column carries the binding meter (${chipText})`);
      for (const id of ['fake', 'claude']) {
        if ((await page.locator(`${ROW(id)} tr.more`).count()) === 0) await page.locator(`${ROW(id)} button.x`).click();
      }
      const homeRow = page.locator(`${ROW('fake')} bx-agent-usage[data-home-usage]`);
      await homeRow.locator('[data-usage-plan]').waitFor({ timeout: 10000 });
      const homeText = (await homeRow.evaluate((e) => e.shadowRoot.textContent)).replace(/\s+/g, ' ');
      check(homeText.includes('Your own login in your home') && homeText.includes('Claude Max') && homeText.includes(EMAIL) && /Weekly limit\s*42%\s*resets in/.test(homeText) && /seen/.test(homeText),
        `${L} the home login's line: plan, email, meters with resets, seen (${homeText})`);
      const cells = await page.locator(`${ROW('claude')} tr[data-signin] bx-agent-usage`).evaluateAll((els) => els.map((e) => e.shadowRoot.textContent.replace(/\s+/g, ' ').trim()));
      check(cells.some((c) => c.includes('Claude subscription') && c.includes('usage appears after the first turn')) && cells.some((c) => c.includes('an API key has no plan usage')),
        `${L} the saved token's row is honest, and the key's (${JSON.stringify(cells)})`);
      await page.locator(ROW('fake')).evaluate((el) => el.scrollIntoView({ block: 'start' }));
      await shotEl(page, `${WIN}`, `agent-usage-settings-${scheme}`);
      const sw = page.locator(`${EL} input[data-usage-email]`);
      check((await sw.count()) === 1 && (await sw.isChecked()), `${L} "Show my account's email": one switch, on by default`);
      await sw.evaluate((el) => el.click()); // (the switch's track sits over its input)
      await waitFor(page, () => !document.querySelector('bx-shell').shadowRoot.querySelector('bx-settings').shadowRoot.querySelector('bx-harness-prefs').shadowRoot.querySelector('bx-agent-usage[data-home-usage]').shadowRoot.textContent.includes('@'), null, { timeout: 5000, label: 'the email hidden' });
      check(!(await homeRow.evaluate((e) => e.shadowRoot.textContent)).includes(EMAIL), `${L} off, the email is gone from the row`);
      await sw.evaluate((el) => el.click()); // back on, for the next run
      check(errs.length === 0, `${L} no page errors (${errs.join(' | ')})`);
      // leave nothing for the next pass: the session, the two sign-ins
      for (const s of (await get(`/term/sessions?cwd=${enc(TILE)}`)) || []) await ctx.request.delete(`${URL}/ws/term?session=${enc(s.id)}`);
      for (const h of (await get('/agent/signins'))?.harnesses || []) for (const s of h.signins || []) await ctx.request.delete(`${API}/agent/signins/${s.id}`);
      await closeCtx(ctx, page);
    }

    // ---- 3. nobody else ----
    const B = await login(browser, 'dev1', 'devpass123', { viewport: { width: 1400, height: 900 } });
    const bUsage = await (await B.ctx.request.get(`${API}/agent/usage`)).text();
    leaks.push(bUsage);
    check(/"usage":\[\]/.test(bUsage), `a second person: their own usage, none (${bUsage.slice(0, 120)})`);
    await openShell(B.page);
    await sh(B.page, (t) => t.openSettings('coding-agents'));
    await B.page.locator(`${EL}`).waitFor({ timeout: 15000 });
    await settle(B.page);
    const bText = await B.page.locator(EL).evaluate((el) => el.shadowRoot.innerHTML + [...el.shadowRoot.querySelectorAll('bx-agent-usage')].map((u) => u.shadowRoot.innerHTML).join(''));
    leaks.push(bText);
    await closeCtx(B.ctx, B.page);
    const ad = await login(browser, 'admin', 'admin', { viewport: { width: 1400, height: 900 } });
    // the admin viewing as dev1 (view-as): refused, as for saved sign-ins
    const imp = await ad.ctx.request.post(`${API}/impersonate`, { data: { user: 'dev1' } });
    if (imp.ok()) {
      const { url } = await imp.json();
      await ad.page.goto(`${URL}${url}`); // redeemed in the admin's own browser: it now views as dev1
      const r = await ad.ctx.request.get(`${API}/agent/usage`);
      const t = await r.text();
      leaks.push(t);
      check(r.status() === 403, `view-as: refused (${r.status()} ${t.slice(0, 100)})`);
    } else check(false, `the view-as ticket (${imp.status()})`);
    await closeCtx(ad.ctx, ad.page);
    check(!leaks.join('\n').includes(EMAIL) && !leaks.join('\n').includes('Harness Org'), 'nobody else got a word of the admin\'s account');
  } finally {
    fs.rmSync(path.join(home, 'account.json'), { force: true });
    fs.rmSync(path.join(home, 'quota.json'), { force: true });
  }
  return done();
}

module.exports = { agentUsage };
