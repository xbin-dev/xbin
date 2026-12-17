// hack/ui-harness/passes/codexsignin.js — Codex's "Sign in with ChatGPT" on
// a session's own card (docs/agent-signins.md → "Codex: sign in with
// ChatGPT"). The codexdevice profile runs the scripted agent as codex-acp
// 2.15.0 behaves (--require-login --codex-auth: session/new refused signed
// out; its device code is a url elicitation, "Sign in to ChatGPT and enter
// this code: FAKE-12345", the page https://example.invalid/device — the
// fake provider's own page — and a ChatGPT login written into the home
// once the code is "entered", 6 s after the card took it). No real account,
// no provider contacted.
//
// What this checks: (a) a signed-out Codex-like session's card offers the
// device sign-in first, one click, saying where the login goes; (b) the
// card shows the page as a link (the provider's own), the code, its
// lifetime and the CLI's warning, under the one working mark; (c) THE GATE:
// the code reaches only the session's person — an admin and another
// signed-in person are refused the route (403) and the code is in none of
// what they can read; it is in no event of the session, and, ended, in no
// line of its history; asked again, the person gets the same code; (d) the
// sign-in finishes by itself, the session opens on it and a turn works;
// (e) another person's sign-in, in the dark theme: Cancel ends it, the route
// says none; (f) shots of the card idle and waiting, light and dark.
const { URL, login, closeCtx, settle, fr, waitFor, openShell, usePersonalScreen, openTile, shotEl, checker } = require('../lib');

const VIEW = { viewport: { width: 1400, height: 1300 } };
const CODE = 'FAKE-12345';
const PAGE = 'https://example.invalid/device';
const WARN = 'Continue only if you started this login in Codex. If a website or another person gave you this code, cancel.';
const devRoute = (id) => `${URL}/api/xbin/term/sessions/${encodeURIComponent(id)}/signin/device`;

// opens tile's Agent tab as page's person and starts the fake: the tab's index once its card shows
async function signedOutTab(page, ctx, tile) {
  const listed = async () => (await ctx.request.get(`${URL}/api/xbin/term/sessions?cwd=${encodeURIComponent(tile)}`)).json();
  for (const s of await listed()) await ctx.request.delete(`${URL}/ws/term?session=${encodeURIComponent(s.id)}`);
  await openShell(page);
  await usePersonalScreen(page);
  await openTile(page, tile);
  await page.locator(`.card[data-path="${tile}"]`).evaluate((el) => el.scrollIntoView({ block: 'start' }));
  await fr(page, tile, (f) => f.open('term'));
  await fr(page, tile, (f) => f.startKind('agent', 'fake'));
  await waitFor(page, (t, p) => { const api = t.frameFor(p)?.testApi(); const ag = api && api.agent(api.tabs.length - 1); return !!ag && !!ag.sessionId; }, tile, { timeout: 20000, label: `the fake agent starts on ${tile}` });
  const idx = await fr(page, tile, (f) => f.tabs.length - 1);
  await waitFor(page, (t, a) => { const s = t.frameFor(a[0])?.testApi().agent(a[1])?.signin; return !!s && s.primary === 'device'; }, [tile, idx], { timeout: 20000, label: 'the signed-out session offers its device sign-in' });
  return idx;
}

const cardOf = (page, tile, idx) => fr(page, tile, (f, t, i) => { const s = f.agent(i).signin; return s && { phase: s.phase, how: s.how, primary: s.primary, label: s.label, hint: s.hint, status: s.status, device: s.device }; }, idx);

async function codexSignin(browser) {
  const { check, done } = checker('codex-signin');
  const TILE = 'apps/deployy'; // dev1 has a terminal there (the seed)
  const CARD = `bx-frame[src="${TILE}"] bx-agent-signin:not([view])`;
  const { ctx, page } = await login(browser, 'dev1', 'devpass123', { ...VIEW, colorScheme: 'light' });
  const { ctx: adminCtx } = await login(browser, 'admin', 'admin', VIEW);
  const { ctx: salesCtx } = await login(browser, 'sales1', 'salespass123', VIEW);
  try {
    // ---- (a) the card, idle ----
    const idx = await signedOutTab(page, ctx, TILE);
    let c = await cardOf(page, TILE, idx);
    check(c.primary === 'device' && c.label === 'Sign in with ChatGPT', `the card's one click is Sign in with ChatGPT (${c.primary}, "${c.label}")`);
    check(/signs in in your home on this workspace/.test(c.hint) && /xbind keeps no copy/.test(c.hint), `the card says where the login goes ("${c.hint}")`);
    await settle(page);
    await shotEl(page, CARD, 'codex-signin-idle-light');

    // ---- (b) one click: the page, the code ----
    await fr(page, TILE, (f, t, i) => f.agent(i).signin.go(), idx);
    await waitFor(page, (t, a) => { const s = t.frameFor(a[0])?.testApi().agent(a[1])?.signin; return !!s && s.phase === 'waiting' && !!s.device?.code; }, [TILE, idx], { timeout: 20000, label: 'the card shows the code' });
    c = await cardOf(page, TILE, idx);
    check(c.device.code === CODE, `the code is shown (${c.device.code})`);
    check(c.device.link === PAGE && !c.device.plain && !c.device.unrecognised, `the provider's own page is a link (${c.device.link})`);
    check(c.device.working, 'the one working mark is on while it waits');
    check(c.device.lifetime === 'The code works for 15 minutes.', `its lifetime is said (${c.device.lifetime})`);
    check(c.device.warn === WARN, 'the CLI\'s own warning is said');
    await settle(page);
    await shotEl(page, CARD, 'codex-signin-waiting-light');

    // ---- (c) the gate ----
    const id = await fr(page, TILE, (f, t, i) => f.agent(i).sessionId, idx);
    const again = await (await ctx.request.post(devRoute(id))).json();
    check(again.device?.code === CODE, 'asked again, the person gets the same code');
    for (const [who, cx] of [['an admin', adminCtx], ['another signed-in person', salesCtx]]) {
      for (const m of ['get', 'post']) {
        const r = await cx.request[m](devRoute(id));
        const t = await r.text();
        check(r.status() === 403 && !t.includes(CODE), `${who}: ${m.toUpperCase()} signin/device refused (${r.status()}), no code`);
      }
      const ev = await cx.request.get(`${URL}/api/xbin/term/sessions/${encodeURIComponent(id)}/events?since=0`);
      check(!(await ev.text()).includes(CODE), `${who}: the session's events, as far as they may read them (${ev.status()}), hold no code`);
    }
    const mine = await (await ctx.request.get(`${URL}/api/xbin/term/sessions/${encodeURIComponent(id)}/events?since=0`)).text();
    check(!mine.includes(CODE) && !mine.includes('elicitation.request'), 'the session\'s own events hold no code and no question');
    check(mine.includes('"device":{"method":"fake-device"'), 'the status offers the device sign-in (no secret in it)');

    // ---- (d) it finishes by itself, the session opens on it ----
    await waitFor(page, (t, a) => { const g = t.frameFor(a[0])?.testApi().agent(a[1]); return !!g && !g.signin && !g.login; }, [TILE, idx], { timeout: 30000, label: 'the sign-in finishes and the card goes' });
    const st = await (await ctx.request.get(devRoute(id))).json();
    check(st.state === 'done' && !st.device, `the route says done, no code (${st.state})`);
    const said = await (await ctx.request.get(`${URL}/api/xbin/term/sessions/${encodeURIComponent(id)}/events?since=0`)).text();
    check(/Signed in to Fake agent \(tests\)\. Its login is in the home this session mounts/.test(said) && !said.includes(CODE), 'the session says it signed in (a notice, no code)');
    await fr(page, TILE, (f, t, i) => f.agent(i).send('hello after the sign-in'), idx);
    await waitFor(page, (t, a) => { const g = t.frameFor(a[0])?.testApi().agent(a[1]); return !!g && (g.blocks || []).some((b) => b.kind === 'msg' && b.role === 'agent' && b.text === 'echo: hello after the sign-in'); }, [TILE, idx], { timeout: 20000, label: 'a turn works on the new login' }).then(() => check(true, 'a turn works on the new login'), (e) => check(false, `a turn works on the new login (${e.message})`));
    await ctx.request.delete(`${URL}/api/xbin/term/sessions/${encodeURIComponent(id)}`);
    let hist = '';
    for (let n = 0; n < 50 && !hist.includes('hello after the sign-in'); n++) {
      hist = await (await ctx.request.get(`${URL}/api/xbin/agent/history/${encodeURIComponent(id)}/events?since=0`)).text();
      if (!hist.includes('hello after the sign-in')) await page.waitForTimeout(200);
    }
    check(hist.includes('hello after the sign-in') && !hist.includes(CODE), 'the session\'s history holds its turn, and no code');
    const adminHist = await (await adminCtx.request.get(`${URL}/api/xbin/agent/history/${encodeURIComponent(id)}/events?since=0`)).text();
    check(!adminHist.includes(CODE), 'an admin\'s read of its history holds no code');

    // ---- step 4: Settings names the home login, and its Sign out is the CLI's own ----
    const fakeRow = async (cx) => ((await (await cx.request.get(`${URL}/api/xbin/agent/signins`)).json()).harnesses || []).find((h) => h.id === 'fake') || {};
    const own = (await fakeRow(ctx)).ownLogin;
    check(!!own && own.via === 'chatgpt' && own.wins === true && own.tile === TILE && /logout$/.test(own.logout || ''), `Settings' row names the home login (${JSON.stringify(own)})`);
    check(!(await fakeRow(adminCtx)).ownLogin, 'an admin\'s Settings shows no home login of theirs');
    const said2 = await page.evaluate(async ([tile, line]) => (await import('/vendor/agent-signin-own.js')).signOutOwn(tile, line), [own.tile, own.logout]);
    check(/Successfully logged out/.test(said2), `Sign out runs the CLI's own logout in a session of the person's (${said2})`);
    const idx2 = await signedOutTab(page, ctx, TILE);
    check((await cardOf(page, TILE, idx2)).primary === 'device', 'signed out: a new session offers the sign-in again');
  } finally {
    await closeCtx(ctx, page);
    await adminCtx.close();
  }

  // ---- (e) another person's sign-in, dark: Cancel ends it ----
  const TILE2 = 'apps/leads'; // the Sales org's: sales1 has a terminal there
  const CARD2 = `bx-frame[src="${TILE2}"] bx-agent-signin:not([view])`;
  await salesCtx.close();
  const { ctx: sctx, page: spage } = await login(browser, 'sales1', 'salespass123', { ...VIEW, colorScheme: 'dark' });
  try {
    const idx = await signedOutTab(spage, sctx, TILE2);
    await settle(spage);
    await shotEl(spage, CARD2, 'codex-signin-idle-dark');
    await fr(spage, TILE2, (f, t, i) => f.agent(i).signin.go(), idx);
    await waitFor(spage, (t, a) => { const s = t.frameFor(a[0])?.testApi().agent(a[1])?.signin; return !!s && s.phase === 'waiting' && !!s.device?.code; }, [TILE2, idx], { timeout: 20000, label: 'the dark card shows the code' });
    await settle(spage);
    await shotEl(spage, CARD2, 'codex-signin-waiting-dark');
    const id = await fr(spage, TILE2, (f, t, i) => f.agent(i).sessionId, idx);
    await fr(spage, TILE2, (f, t, i) => f.agent(i).signin.cancel(), idx);
    await waitFor(spage, (t, a) => { const s = t.frameFor(a[0])?.testApi().agent(a[1])?.signin; return !!s && s.phase === 'idle'; }, [TILE2, idx], { timeout: 10000, label: 'Cancel puts the card back' });
    let st = {};
    for (let n = 0; n < 50 && st.state !== 'none'; n++) { st = await (await sctx.request.get(devRoute(id))).json(); if (st.state !== 'none') await spage.waitForTimeout(100); }
    check(st.state === 'none' && !st.device, `Cancel ends it: the route says none, no code (${st.state})`);
    await sctx.request.delete(`${URL}/api/xbin/term/sessions/${encodeURIComponent(id)}`);
  } finally {
    await closeCtx(sctx, spage);
  }
  return done();
}

module.exports = { codexSignin };
