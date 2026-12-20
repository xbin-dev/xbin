// hack/demo/stills.js — the demo film set's stills: the harness pass
// demoStills (hack/ui-harness/run.sh with HARNESS_SEED=demo runs it). It signs
// in as a regular person and as the admin persona (company.json personas),
// walks their seeded screens and saves 1440×900 frames at device scale 2 to
// $DEMO_STILLS (default $OUT/stills). Each still waits for the content it
// shows, so a frame is never of a loading tile.
//
// DEMO_THEME picks the theme (D184; themes.js): dark (the default, the
// stills as they always were), light, or both — a light still is
// <name>-light.png. The theme is the system's (the browser's
// prefers-color-scheme), which every document that opts in follows for a
// person who never chose one; the set seeds no one's choice, and each still
// clears a choice an earlier take may have left, as it puts their font back.
const path = require('path');
const { login, closeCtx, sh, fr, waitFor, openShell, settle, sleep, log, fs, OUT, URL } = require('../ui-harness/lib');
const { themes, suffix } = require('./themes');

const STILLS = process.env.DEMO_STILLS || path.join(OUT, 'stills');
const VIEW = { viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2 };
const company = JSON.parse(fs.readFileSync(path.join(__dirname, 'company.json'), 'utf8'));
// the set's password: random per set (hack/demo/lib.sh demo_password; run.sh
// exports it), else the file beside the harness's workspace
const PASS = process.env.DEMO_PASSWORD || (() => {
  try { return fs.readFileSync(`${process.env.WS}.password`, 'utf8').trim(); } catch { return ''; }
})();
const AGENT = company.agent.tile;

// stillFile(name, theme): a still's file name; dark keeps the plain name
const stillFile = (name, theme = 'dark') => `${name}${suffix(theme)}.png`;
// view(theme): a context's options for a still in that theme
const view = (theme) => ({ ...VIEW, colorScheme: theme });

async function still(page, name, theme = 'dark') {
  fs.mkdirSync(STILLS, { recursive: true });
  // a tile's decisions popover (D195: an interface to bind, a grant request)
  // folds to its title-bar badge: the frame shows the tiles, not the asks
  const folded = await page.evaluate(() => {
    const xs = document.querySelector('bx-shell')?._canvas?.renderRoot.querySelectorAll('.pqpop .pqx') ?? [];
    xs.forEach((x) => x.click());
    return xs.length;
  });
  if (folded) await settle(page);
  await page.mouse.move(1430, 890); // no hover state in the frame
  await sleep(300);
  await page.screenshot({ path: path.join(STILLS, stillFile(name, theme)) });
  log('still', stillFile(name, theme));
}

// tile: the Playwright Frame of a tile's document on the current screen
async function tile(page, p, timeout = 30000) {
  const end = Date.now() + timeout;
  for (;;) {
    const f = page.frames().find((x) => x.url().includes(`/c/${p}/`));
    if (f) return f;
    if (Date.now() > end) throw new Error(`no frame for ${p}`);
    await sleep(100);
  }
}
// place(page, tile, box): put a tile's window at a box of the viewport's
// own pixels. A person's font size zooms the shell (17 px on a 13 px base:
// ×1.31), and the window's box is in the zoomed pixels: measure the zoom
// from where the window lands, then set the box divided by it.
async function place(page, p, box) {
  await fr(page, p, (f, t, b) => f.setPop(b), box);
  await settle(page);
  const z = await fr(page, p, (f) => { const r = f.popElement()?.getBoundingClientRect(); return r && f.pop ? r.width / f.pop.w : 1; }) || 1;
  if (Math.abs(z - 1) < 0.01) return;
  const s = (v) => Math.round(v / z);
  await fr(page, p, (f, t, b) => f.setPop(b), { x: s(box.x), y: s(box.y), w: s(box.w), h: s(box.h) });
  await settle(page);
}
async function screen(page, id) {
  await sh(page, (t, id) => t.setScreen(id), id);
  await settle(page);
  await sleep(400);
}
const shown = (f, sel, timeout = 30000) => f.waitForSelector(sel, { timeout });
// openConversation: Merrow's conversation of that title, by its link (#c=<id>)
async function openConversation(agent, title) {
  await shown(agent, `text=${title}`);
  const id = await agent.evaluate(async (title) => {
    const d = await (await xbin.fetch(`/api/${xbin.self}/conversations`)).json();
    return [...(d.pinned || []), ...(d.items || [])].find((r) => r.title === title)?.id;
  }, title);
  if (!id) throw new Error(`no conversation "${title}"`);
  await agent.evaluate((id) => { location.hash = `c=${id}`; }, id);
}

const layouts = JSON.parse(fs.readFileSync(path.join(__dirname, 'data/layouts.json'), 'utf8'));
async function person(browser, who, theme) {
  const { ctx, page } = await login(browser, who, PASS, view(theme));
  // their font as seeded (another pass, a phone still, may have left another),
  // and no theme of their own: the still's theme is the system's
  const req = page.context().request;
  await req.put(`${URL}/api/xbin/prefs/settings`, { data: { fontSize: layouts.people[who]?.fontSize ?? 17 } });
  await req.delete(`${URL}/api/xbin/prefs/theme`);
  await openShell(page);
  await waitFor(page, (t) => t.screens.length > 1, null, { timeout: 15000, label: `${who}'s seeded screens` });
  return { ctx, page };
}

async function demoStills(browser) {
  if (process.env.HARNESS_SEED !== 'demo') { log('SKIP demoStills: the demo seed only (HARNESS_SEED=demo ./run.sh)'); return; }
  // (the harness's own HARNESS_THEME when DEMO_THEME is unset)
  for (const theme of themes(process.env.DEMO_THEME || process.env.HARNESS_THEME)) await shoot(browser, theme);
}

// shoot(browser, theme): every still, in one theme
async function shoot(browser, theme) {
  const P = company.personas.person, A = company.personas.admin;

  // ---- a regular person: Priya, customer success ----
  {
    const { ctx, page } = await person(browser, P, theme);
    // Today: Merrow with the renewal-call prep, and the day's calendar
    await screen(page, 's-today');
    const agent = await tile(page, AGENT);
    await openConversation(agent, 'Brightwell renewal call prep');
    await shown(agent, 'text=Worth raising');
    // from the top of the answer (the question is pinned above it): its
    // thinking, the CRM and ops-report calls it made, then what it found —
    // scrolling the chat only, never the shell around it
    await agent.evaluate(() => {
      const card = document.querySelector('#timeline .tcard');
      const top = card?.previousElementSibling?.classList.contains('think') ? card.previousElementSibling : card;
      let box = card?.parentElement;
      while (box && box.scrollHeight <= box.clientHeight) box = box.parentElement;
      if (top && box) box.scrollTop += top.getBoundingClientRect().top - box.getBoundingClientRect().top - 4;
    });
    await shown(await tile(page, 'apps/calendar'), '.ev');
    await sleep(800);
    await still(page, '01-person-today-agent', theme);

    // Customers: the pipeline board, then an account
    await screen(page, 's-customers');
    const crm = await tile(page, 'apps/crm');
    await shown(crm, '.card');
    await sleep(500);
    await still(page, '02-person-crm-pipeline', theme);
    await crm.locator('.card:has-text("Brightwell")').dispatchEvent('click');
    await shown(crm, 'aside .contact');
    await sleep(500);
    await still(page, '03-person-crm-account', theme);

    // Onboarding: the tracker Merrow built, one checklist open
    await screen(page, 's-onboarding');
    const ob = await tile(page, 'apps/onboarding');
    await shown(ob, '.card');
    await ob.locator('.card:has-text("Riverbend") .toggle').dispatchEvent('click');
    await shown(ob, '.step');
    await sleep(400);
    await still(page, '04-person-onboarding', theme);

    // Expenses: her own book (a partition of her own under --isolate)
    await screen(page, 's-expenses');
    await shown(await tile(page, 'apps/expenses'), '.it');
    await sleep(400);
    await still(page, '05-person-expenses', theme);

    // Inbox: the threads, and the day's meetings beside them (read through
    // the inbox's backend: on a fresh set the first read waits for its start)
    await screen(page, 's-inbox');
    const mail = await tile(page, 'apps/email');
    await shown(mail, '.msg');
    await shown(mail, '.today b', 90000);
    await sleep(400);
    await still(page, '06-person-inbox', theme);
    await sh(page, (t) => t.setScreen('s-today'));
    await closeCtx(ctx, page);
  }

  // ---- the admin persona: Tomás, CTO ----
  {
    const { ctx, page } = await person(browser, A, theme);
    // Ops: the nightly report beside live metrics (sparklines need a few scrapes)
    await screen(page, 's-ops');
    await shown(await tile(page, 'apps/ops-report'), '.k');
    await shown(await tile(page, 'apps/metrics'), '.srow');
    await sleep(Number(process.env.DEMO_METRICS_WAIT || 20000));
    await still(page, '07-admin-ops', theme);
    // the same screen Tiled (D193): the two windows fill it, side by side
    await sh(page, (t) => t.setScreenMode('s-ops', 'tiled'));
    await settle(page);
    await sleep(1500);
    await still(page, '07b-admin-ops-tiled', theme);
    await sh(page, (t) => t.setScreenMode('s-ops', 'canvas'));
    await settle(page);

    // Build: the tile Merrow built, in its window (the IDE, D202): the
    // Changes list (Merrow's commits) at the side, a source file in one pane
    // and the checklist commit's diff beside it (the tile's own code, no
    // platform call in it)
    await screen(page, 's-build');
    await shown(await tile(page, 'apps/onboarding'), '.card');
    const rev = await page.evaluate(async () => {
      const d = await (await fetch('/api/xbin/git/log?component=apps/onboarding&limit=50')).json();
      const c = (d.commits || []).find((x) => /Checklist per customer/.test(x.subject || x.message || ''));
      return c ? (c.hash || c.rev || '') : '';
    });
    if (!rev) throw new Error('no "Checklist per customer" commit in apps/onboarding');
    await fr(page, 'apps/onboarding', (f) => f.open('code'));
    await fr(page, 'apps/onboarding', (f, t, rev) => {
      f.ide.openTool('changes');
      f.ide.openFile('checklist.js');
      f.ide.split('col');
      f.ide.open('c:' + rev);
    }, rev);
    await place(page, 'apps/onboarding', { x: 330, y: 96, w: 1090, h: 784 });
    const win = page.locator('bx-frame[src="apps/onboarding"]');
    // the file drawn in its code view, whichever mode drew it: the editor's
    // content (.code .cm-content, a file the admin may write, since D285) or
    // the read-only view's pre.code; the editor passes wait on the same
    await win.locator('bx-code-view').locator('pre.code, .code .cm-content').first().waitFor({ timeout: 20000 });
    await win.locator('bx-code-diff .diff:has-text("was due")').waitFor({ timeout: 20000 });
    await win.locator('bx-code-changes .commit').first().waitFor({ timeout: 20000 });
    await sleep(800);
    await still(page, '08-admin-agent-built-app', theme);
    await fr(page, 'apps/onboarding', (f) => f.closeTerminal());

    // Merrow's automations: the schedules and the team chat channel
    await screen(page, 's-today');
    const agent = await tile(page, AGENT);
    await agent.evaluate(() => { location.hash = '#auto'; });
    await shown(agent, '.autos-page');
    await sleep(800);
    await still(page, '09-admin-agent-automations', theme);
    await agent.evaluate(() => { location.hash = ''; });
    await closeCtx(ctx, page);
  }

  // ---- the sign-in page, branded ----
  {
    const ctx = await browser.newContext(view(theme));
    const page = await ctx.newPage();
    await page.goto(`${URL}/login`);
    await page.waitForSelector('.logo img.mark');
    await still(page, '10-sign-in', theme);
    await ctx.close();
  }
}

module.exports = { demoStills, still, stillFile, view, STILLS, VIEW, PASS, company };
