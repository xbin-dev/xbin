// hack/ui-harness/passes/oldscaffold.js — covers 10 §A.4 (C23; work pack
// I1): a workspace's scaffold is what `bx builtin update` last wrote, so an
// xbind with partitioned tiles meets an older shell and admin console. The
// pass puts the last release's shell/ and tiles/admin/ (git tag
// HARNESS_OLD_SCAFFOLD, default v0.3.65: before partitions) in place of the
// workspace's, and checks, as the admin:
//   - apps/opart (user + global; holds nothing, so partitioned at once) is
//     one tile, one card: the old shell renders it, its frame shows the
//     tile's own page (the admin's partition), and no marker or chip comes
//     from anywhere;
//   - apps/opend (a vault key, then its code asks for user partitions, with
//     a partitionNote) is pending: the old shell's /alerts banner names it
//     (level and message, all an old shell reads), and its frame shows
//     xbind's in-frame switch page with the tile's note;
//   - a tile limits alert (D203: an OOM at a tile's memory cap, with the
//     raise `action` an old shell knows nothing of; served — the harness
//     can't produce a hit) shows in the old shell's banner and the old
//     admin console's alert bar by its words, which name /xbin/limits;
//   - the LLM connector's setup alert (D226: no provider yet — the real
//     one, re-armed; served with the same words when this workspace's
//     connector was configured before) shows in the old shell's banner and
//     the old admin console's alert bar by its words, which name
//     /xbin/llm; the old console has no LLM tab and draws no card; and
//     /xbin/llm, xbind's own page, works beside the old scaffold;
//     /xbin/agent — the workspace agent's chrome (D232) — likewise, and the
//     old shell shows no chip for it;
//   - the notification inbox (D347): with an important notification unread,
//     the old shell (no bell) shows xbind's alert naming /xbin/inbox, and its
//     dismiss, posted by the old shell, ends it;
//   - the old admin console opens and lists both tiles;
//   - the theme (D184): with the admin's light theme on a light system the
//     old root, shell and admin console, which never opted in, stay Night;
//     a new tile that opts in is light from its first document, and the old
//     shell, which sends no xbin:appearance, leaves it so;
//   - this shell on the old root page alone (the shell updated, the root
//     not: `bx builtin update scaffold:shell` only, or a root of the
//     workspace's own): the page stays Night, and the settings window's Theme
//     and Density show the choice disabled, saying what updates the root —
//     a click changes neither the page nor the saved choice;
//   - no page error anywhere.
// The workspace's own scaffold (root/ too: an old workspace has an old root
// page) comes back at the end, byte for byte, apps/opend's request is
// withdrawn (its code asks nothing again), and the admin's theme is unset.
// It needs the workspace's own scaffold served: run.sh's default xbind
// overlays the source tree's (--dev-overlay), so the pass SKIPs there, said
// so — neither the default run nor CI covers it; run it as
//   HARNESS_NO_OVERLAY=1 hack/ui-harness/run.sh --keep oldScaffold
// (and give --shots runs against that instance HARNESS_NO_OVERLAY=1 too).
const path = require('path');
const { execFileSync } = require('child_process');
const { URL, fs, login, closeCtx, openShell, usePersonalScreen, openTile, tileFrame, settle, sleep, sh, shot, shotEl, checker } = require('../lib');

const WS = process.env.WS || '';
const HARNESS_DIR = process.env.HARNESS_DIR || '';
const REPO = process.env.REPO || path.join(__dirname, '..', '..', '..');
const OLD = process.env.HARNESS_OLD_SCAFFOLD || 'v0.3.65';
const PART = 'apps/opart', PEND = 'apps/opend';
const NOTE = 'Each person keeps their own notes here.';
const DIRS = ['root', 'shell', 'tiles/admin'];
const THEMED = 'apps/othemed'; // a new tile that opts in to the theme (D184)
// a cap hit's alert as xbind words it (broker hitMessage): an old shell
// shows its message and ignores the action (D203)
const LIMIT = {
  level: 'warn', kind: 'oom', tile: PART, dismiss: `/limits/dismiss?tile=${encodeURIComponent(PART)}&kind=memMiB`,
  message: `${PART} was OOM-killed at its 2 GiB memory limit (1 process) at Oct 27 13:20 UTC — raise it: the tile's ⚙ → Limits, /xbin/limits, or \`bx limits raise ${PART} memory\``,
  action: { action: 'raise-limit', tile: PART, kind: 'memMiB', unit: 'MiB', current: 2048, approvers: ['workspace-admin'],
    choices: [{ pct: 25, value: 2560, fits: true, approvable: true }, { pct: 50, value: 3072, fits: true, approvable: true, default: true },
      { pct: 100, value: 4096, fits: false, approvable: true, why: 'needs +2 GiB; 1 GiB free after the 10% reserve' }] },
};

// the LLM connector's setup alert as xbind words it (internal/llm
// alerts.go), for a workspace where the real one can't be armed any more
const LLM_SETUP = {
  level: 'warn', kind: 'llm-setup', system: false, dismiss: '/llm/setup/dismiss',
  message: 'No LLM is set up for this workspace: its agents, tiles and coding tools can share one provider setup, metered per person — a workspace admin adds a provider at /xbin/llm (the admin console\'s workspace → LLM, or `bx llm upstream add`). Dismiss this to leave it off',
};

// the notice that names the workspace agent's page as xbind words it
// (internal/server agentpage.go): sent once an admin has turned workspace
// agents on and this xbind has an agent to show — neither is so here
const AGENT_PAGE = {
  level: 'warn', kind: 'agent-page', system: false, dismiss: '/delegate/page/dismiss',
  message: 'Your workspace agent is on: one agent of your own that plans work across tiles and asks before anything changes. Open it at /xbin/agent — the conversation, what waits for your approval, what it did, and its pause are all there. Dismiss this once you know the way',
};

async function until(fn, label, timeout = 15000) {
  const deadline = Date.now() + timeout;
  for (;;) {
    const v = await fn();
    if (v) return v;
    if (Date.now() > deadline) throw new Error(`timed out: ${label}`);
    await sleep(200);
  }
}

function writeTile(tile, partition, note = '') {
  const dir = path.join(WS, tile);
  fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(dir, 'index.html'), `<!doctype html><h1 id="t">${tile} itself</h1>\n`);
  fs.writeFileSync(path.join(dir, 'xbin.json'), JSON.stringify({ title: tile, ...(partition ? { partition } : {}), ...(note ? { partitionNote: note } : {}) }));
}

// the tile's git repository stays as it is: never copied, never replaced
const noGit = (src) => path.basename(src) !== '.git';

// files under dir, relative, without .git
function files(dir) {
  const out = [];
  const walk = (d) => {
    for (const e of fs.readdirSync(d, { withFileTypes: true })) {
      if (e.name === '.git') continue;
      const p = path.join(d, e.name);
      if (e.isDirectory()) walk(p); else out.push(path.relative(dir, p));
    }
  };
  if (fs.existsSync(dir)) walk(dir);
  return out.sort();
}

// the scaffold swap: the workspace's own copied aside, the old release's
// written over it (files the old one lacks removed); restore undoes it
function scaffold(dirs = DIRS) {
  if (!WS.endsWith('/ws') || !HARNESS_DIR || !WS.startsWith(HARNESS_DIR)) throw new Error(`refusing to swap the scaffold of WS=${WS}`);
  const base = path.join(HARNESS_DIR, 'old-scaffold');
  const backup = path.join(base, 'backup'), old = path.join(base, 'old');
  fs.rmSync(base, { recursive: true, force: true });
  fs.mkdirSync(old, { recursive: true });
  const tar = execFileSync('git', ['-C', REPO, 'archive', OLD, ...dirs.map((d) => `workspace-template/${d}`)], { maxBuffer: 64 * 1024 * 1024 });
  execFileSync('tar', ['-x', '-C', old], { input: tar });
  const swap = () => {
    for (const d of dirs) {
      const ws = path.join(WS, d), was = path.join(old, 'workspace-template', d);
      fs.cpSync(ws, path.join(backup, d), { recursive: true, filter: noGit });
      const keep = new Set(files(was));
      for (const f of files(ws)) if (!keep.has(f)) fs.rmSync(path.join(ws, f));
      fs.cpSync(was, ws, { recursive: true, force: true });
    }
  };
  const restore = () => {
    for (const d of dirs) {
      const ws = path.join(WS, d), mine = path.join(backup, d);
      if (!fs.existsSync(mine)) continue;
      const keep = new Set(files(mine));
      for (const f of files(ws)) if (!keep.has(f)) fs.rmSync(path.join(ws, f));
      fs.cpSync(mine, ws, { recursive: true, force: true, filter: noGit });
    }
  };
  return { swap, restore, oldFiles: (d) => files(path.join(old, 'workspace-template', d)), backup };
}

async function oldScaffold(browser) {
  const { check, skip, done } = checker('old-scaffold');
  // --dev-overlay serves the repo's scaffold over the workspace's, so a
  // swap of the workspace's copies would show nothing: said so, before any
  // setup (the default run.sh is overlaid; HARNESS_NO_OVERLAY=1 is not)
  if (!process.env.HARNESS_NO_OVERLAY) {
    skip(`the harness xbind serves the source tree's scaffold (--dev-overlay): run it with HARNESS_NO_OVERLAY=1 for ${OLD}'s`);
    done();
    return;
  }
  const sc = scaffold();
  const oldShell = sc.oldFiles('shell');
  check(oldShell.length > 0 && !oldShell.includes('partition-mode.js') && !oldShell.includes('bx-part-consent.js'),
    `${OLD}'s shell predates partitions: no partition-mode.js, no bx-part-consent.js (${oldShell.length} files)`);
  const A = await login(browser, 'admin', 'admin');
  const api = (method, p, data) => A.ctx.request.fetch(`${URL}/api/xbin${p}`, { method, data });
  const comp = async (tile) => ((await (await api('GET', `/components/${tile}`)).json().catch(() => ({}))).component || {});
  const errors = [];
  let S, realAgent = null; // realAgent: xbind's own agent-page alert, when the admin has a workspace agent
  try {
    // ---- the tiles ----
    writeTile(PART, ['user', 'global']);
    writeTile(PEND, null);
    for (const t of [PART, PEND]) await until(async () => (await api('GET', `/components/${t}`)).status() === 200, `${t} registered`);
    await until(async () => (await comp(PART)).partition?.state === 'partitioned', `${PART} partitioned`);
    const v = await api('PUT', `/vault/${PEND}/token`, { value: 'kept' });
    check(v.status() === 200, `${PEND} holds data: a vault key (${v.status()})`);
    writeTile(PEND, ['user'], NOTE);
    const p = await until(async () => { const c = await comp(PEND); return c.partition?.state === 'pending' && c; }, `${PEND} pending`);
    check(p.partition.request?.user && !p.partition.user, `${PEND} asks for user partitions and is pending (${JSON.stringify(p.partition)})`);

    // ---- the theme: the admin's light, a light system (D184) ----
    fs.mkdirSync(path.join(WS, THEMED), { recursive: true });
    fs.writeFileSync(path.join(WS, THEMED, 'xbin.json'), '{"title":"opted in"}');
    fs.writeFileSync(path.join(WS, THEMED, 'index.html'), '<!doctype html><html lang="en" data-bx-theme="auto"><head><link rel="stylesheet" href="/vendor/theme.css"></head><body class="bx"><h1 id="t">opted in</h1></body></html>\n');
    await until(async () => (await api('GET', `/components/${THEMED}`)).status() === 200, `${THEMED} registered`);
    await A.ctx.request.fetch(`${URL}/api/xbin/prefs/theme`, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, data: '"light"' });

    // ---- the LLM connector's setup alert: the real one when it can be armed ----
    fs.rmSync(path.join(WS, 'data', 'llm', 'setup.json'), { force: true });
    const real = ((await (await api('GET', '/alerts')).json().catch(() => ({}))).alerts ?? []).find((x) => x.kind === 'llm-setup');
    check(!real || real.message === LLM_SETUP.message, `the setup alert's words are the ones this pass serves when it can't arm it (${real?.message ?? 'not armed: the connector was configured before'})`);

    // ---- an important notification for admin: xbind's one alert naming /xbin/inbox, for a shell without the bell (D347) ----
    await A.page.goto(`${URL}/c/apps/pinned/`);
    await A.page.waitForFunction(() => !!(window.xbin && window.xbin.fetch), null, { timeout: 20000, polling: 100 });
    const told = await A.page.evaluate(async () => (await window.xbin.fetch('/api/xbin/notify', { method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ user: 'admin', title: 'Contract expires today', body: 'sign before 17:00', level: 'important' }) })).status);
    check(told === 202, `an important notification for admin (${told})`);

    // ---- the old shell ----
    sc.swap();
    S = await login(browser, 'admin', 'admin', { colorScheme: 'light' });
    S.page.on('pageerror', (e) => errors.push(`shell: ${e.message}`));
    await S.page.route('**/api/xbin/alerts', async (route) => {
      const resp = await route.fetch();
      const j = await resp.json().catch(() => ({}));
      const llm = (j.alerts ?? []).some((x) => x.kind === 'llm-setup') ? [] : [LLM_SETUP];
      // the workspace agent's notice: xbind's own once the admin has an agent (the agentChrome pass sets one up, under
      // HARNESS_ISOLATE=1) — served with the same words where they have none
      realAgent = (j.alerts ?? []).find((x) => x.kind === 'agent-page') || realAgent;
      const agentPage = (j.alerts ?? []).some((x) => x.kind === 'agent-page') ? [] : [AGENT_PAGE];
      await route.fulfill({ response: resp, json: { ...j, alerts: [...(j.alerts ?? []), LIMIT, ...llm, ...agentPage] } });
    });
    await openShell(S.page);
    const src = await S.page.evaluate(async () => (await (await fetch('/c/shell/bx-shell.js', { cache: 'no-store' })).text()).includes('bx-part-consent'));
    // HARNESS_NO_OVERLAY=1 against an xbind that overlays anyway (a --shots
    // run on an instance started without it) fails here, not further on
    check(!src, `the shell served is ${OLD}'s (its bx-shell.js imports no bx-part-consent.js; an overlaid xbind serves the source tree's)`);
    if (src) done(); // throws: the rest would test the source tree's shell
    await usePersonalScreen(S.page);
    const alerts = S.page.locator('bx-shell .alerts .alert');
    await until(async () => (await alerts.allInnerTexts()).some((x) => x.includes(PEND)), 'the /alerts banner names the pending tile', 20000);
    const banner = (await alerts.allInnerTexts()).find((x) => x.includes(PEND)) || '';
    check(/partition mode switch/.test(banner) && banner.includes(PEND), `the old shell's /alerts banner names ${PEND}'s switch request (${banner.slice(0, 200)})`);
    const limit = (await alerts.allInnerTexts()).find((x) => x.includes('OOM-killed')) || '';
    check(limit.includes(PART) && limit.includes('/xbin/limits') && limit.includes(`bx limits raise ${PART} memory`),
      `the old shell's banner shows a tile limits alert's words, /xbin/limits in them (${limit.slice(0, 240)})`);
    check(await S.page.locator('bx-shell .alerts .achoice, bx-shell .alerts .achoices').count() === 0, '…and nothing of its action (an old shell has no raise buttons)');
    const setup = (await alerts.allInnerTexts()).find((x) => x.includes('No LLM is set up')) || '';
    check(setup.includes('/xbin/llm') && setup.includes('bx llm upstream add'), `the old shell's banner shows the LLM setup alert's words, /xbin/llm in them (${setup.slice(0, 240)})`);
    const agent = (await alerts.allInnerTexts()).find((x) => x.includes('Your workspace agent is on')) || '';
    check(await S.page.locator('bx-shell button.chip.agent').count() === 0 && agent.includes('/xbin/agent') && (!realAgent || realAgent.message === AGENT_PAGE.message),
      `${OLD}'s shell has no workspace agent chip: its banner shows the alert that names /xbin/agent — ${realAgent ? 'xbind\'s own: the admin has an agent' : 'served: nobody has an agent here'} (${agent.slice(0, 200)})`);
    // the notification inbox (D347): this shell has no bell; xbind's own alert names /xbin/inbox — shown, and ended by
    // its dismiss, with the code this shell has
    const pointer = S.page.locator('bx-shell .alerts .alert', { hasText: '/xbin/inbox' });
    await until(async () => (await pointer.count()) === 1, 'the alert naming /xbin/inbox', 20000).catch(() => {});
    const ptext = (await pointer.count()) ? await pointer.innerText() : '';
    check(await S.page.locator('bx-shell .top button.chip.inbox').count() === 0 && /Notifications wait for you/.test(ptext),
      `${OLD}'s shell has no bell: its banner shows xbind's alert naming /xbin/inbox (${ptext.slice(0, 200)})`);
    await shot(S.page, 'old-scaffold-shell');
    if (await pointer.count()) await pointer.locator('button.dismiss').click();
    const ended = await until(async () => !(((await (await api('GET', '/alerts')).json().catch(() => ({}))).alerts ?? []).some((x) => x.kind === 'inbox-page')) && (await pointer.count()) === 0,
      'the alert ended', 15000).catch(() => false);
    check(!!ended, `…its dismiss, posted by ${OLD}'s shell, ends it for good (GET /alerts no longer carries it)`);
    const scheme = (f) => f.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue('--bx-scheme').trim() || 'none');
    const rootScheme = await scheme(S.page.mainFrame());
    check(rootScheme === 'dark', `${OLD}'s root page and shell stay Night under the admin's light theme on a light system (--bx-scheme ${rootScheme})`);
    await openTile(S.page, THEMED);
    const tf = await tileFrame(S.page, THEMED);
    await tf.waitForSelector('#t', { timeout: 15000 });
    await sleep(500); // a negative to come: an old shell that relayed would have reset it by now
    const tileScheme = await scheme(tf);
    check(tileScheme === 'light', `a new tile that opts in follows the admin's light inside the old shell, which sends it nothing (--bx-scheme ${tileScheme})`);
    await shotEl(S.page, `bx-canvas .card[data-path="${THEMED}"]`, 'old-scaffold-themed');
    for (const t of [PART, PEND]) await openTile(S.page, t);
    const pf = await tileFrame(S.page, PART);
    await pf.waitForSelector('#t', { timeout: 15000 });
    check((await pf.locator('#t').innerText()).includes(`${PART} itself`), `the old shell opens ${PART} — one card, its own page`);
    const meta = await pf.evaluate(() => document.querySelector('meta[name="xbin-partition"]')?.content || '');
    check(meta === 'user:admin', `… in the admin's own partition (the document's xbin-partition: ${meta})`);
    const ef = await tileFrame(S.page, PEND);
    await until(async () => /partition mode switch is requested/.test(await ef.evaluate(() => document.body?.innerText || '').catch(() => '')), `${PEND}'s frame shows the switch page`);
    const page = await ef.evaluate(() => document.body.innerText);
    check(page.includes('All data in this tile will be deleted') && page.includes(NOTE), `${PEND}'s frame shows xbind's switch page with the tile's note (${page.slice(0, 200).replace(/\n/g, ' ')})`);
    await settle(S.page);
    check(await S.page.locator('bx-shell .pm, bx-shell .pchip, bx-shell .pover').count() === 0,
      'the old shell ignores the new fields: no marker, no chip, no card overlay');
    // system (sealed) components (D227): the listings an old shell reads
    // leave them out, so it offers no tile with a terminal that isn't there
    const sealedPaths = ((await (await api('GET', '/sealed')).json()).components ?? []).map((c) => c.path);
    if (sealedPaths.length === 0) skip('this xbind has no sealed component (a default build): what an old scaffold shows of one needs HARNESS_GO_TAGS=sealedfixture');
    // (its "interfaces to bind" prompt may name one whose declared slot is
    // unbound: binding there is what an admin may do, and works)
    if (sealedPaths.length > 0) {
      const tiles = await S.page.evaluate(() => {
        const out = [];
        const walk = (root) => root.querySelectorAll('*').forEach((el) => {
          const p = el.dataset?.path ?? el.getAttribute?.('src') ?? '';
          if (typeof p === 'string' && p.startsWith('xbin/')) out.push(`${el.tagName.toLowerCase()}[${p}]`);
          if (el.shadowRoot) walk(el.shadowRoot);
        });
        walk(document);
        return out;
      });
      check(tiles.length === 0, `the old shell has no tile, card or sidebar row for a system component: it would offer a terminal and a source view that don't exist (${tiles.join(', ')})`);
      const side = await S.page.locator('bx-shell').evaluate((sh) => {
        const names = [];
        const walk = (root) => root.querySelectorAll('*').forEach((el) => {
          if (/side/i.test(el.tagName) || el.classList?.contains('side')) names.push(el.innerText || el.shadowRoot?.textContent || '');
          if (el.shadowRoot) walk(el.shadowRoot);
        });
        walk(sh.shadowRoot ?? sh);
        return names.join('\n');
      });
      check(side.length > 0 && !/Fixture (probe|people)|xbin\//.test(side), 'its sidebar lists none');
    }
    await shotEl(S.page, `bx-canvas .card[data-path="${PEND}"]`, 'old-scaffold-pending');
    await shotEl(S.page, `bx-canvas .card[data-path="${PART}"]`, 'old-scaffold-partitioned');

    // ---- the old admin console ----
    await S.page.goto(`${URL}/c/tiles/admin/`);
    await S.page.locator('text=components').first().waitFor({ timeout: 15000 });
    await settle(S.page);
    check(await S.page.locator('text=/^\\s*partitions\\s*$/').count() === 0, `the admin console served is ${OLD}'s: no partitions tab`);
    const adminScheme = await scheme(S.page.mainFrame());
    check(adminScheme === 'dark', `${OLD}'s admin console stays Night too (--bx-scheme ${adminScheme})`);
    for (const t of [PART, PEND]) {
      // the components table fills after the tab's first paint (its rows come
      // from /components): wait for the row, not a count of the first frame
      await S.page.locator(`text=${t}`).first().waitFor({ timeout: 15000 }).catch(() => {});
      check(await S.page.locator(`text=${t}`).count() > 0, `the old admin console renders and lists ${t}`);
    }
    for (const p of sealedPaths) {
      check(await S.page.locator(`text=${p}`).count() === 0, `nor does the old admin console (${p})`);
    }
    const bar = await S.page.locator('.al', { hasText: 'OOM-killed' }).allInnerTexts();
    check(bar.length === 1 && bar[0].includes('/xbin/limits'), `the old admin console's alert bar shows the limits alert's words (${(bar[0] ?? '').slice(0, 200)})`);
    const lbar = await S.page.locator('.al', { hasText: 'No LLM is set up' }).allInnerTexts();
    check(lbar.length === 1 && lbar[0].includes('/xbin/llm'), `the old admin console's alert bar shows the LLM setup alert's words (${(lbar[0] ?? '').slice(0, 200)})`);
    check(await S.page.locator('text=/^\\s*LLM\\s*$/').count() === 0 && await S.page.locator('[data-llm-setup]').count() === 0, `${OLD}'s admin console has no LLM tab and draws no card`);
    await shot(S.page, 'old-scaffold-admin');
    if (sealedPaths.length > 0) {
      // …and the surface that is there whatever the scaffold's age
      await S.page.goto(`${URL}/xbin/system`);
      const listed = await until(async () => {
        const cs = await S.page.evaluate(() => document.querySelector('bx-system-page')?.testApi().components() ?? []);
        return cs.length === sealedPaths.length ? cs : null;
      }, '/xbin/system lists them');
      check(sealedPaths.every((p) => listed.some((c) => c.path === p)), `/xbin/system, xbind's own page, lists them beside the old scaffold (${JSON.stringify(listed)})`);
      await shot(S.page, 'old-scaffold-system');
    }
    // xbind's own page needs no scaffold: it works beside the old one
    await S.page.goto(`${URL}/xbin/llm`);
    await S.page.waitForSelector('bx-llm-page main[data-mode=admin] bx-llm-admin [data-status]', { timeout: 15000 });
    await settle(S.page);
    check(await S.page.locator('bx-llm-admin bx-llm-upstreams [data-add]').count() === 1, '/xbin/llm works beside the old scaffold: the admin\'s page, with Add a provider');
    await shot(S.page, 'old-scaffold-llm-page');
    // …and so does the workspace agent's chrome (D232): the old shell has no chip for it, /xbin/agent is the way in
    await S.page.goto(`${URL}/xbin/agent`);
    await S.page.waitForSelector('bx-agent-dock[full] header', { timeout: 15000 });
    // an admin's setup steps — or, where the admin has an agent (realAgent), the agent's own page in the dock's frame
    await S.page.waitForSelector('bx-agent-dock bx-agent-setup .st, bx-agent-dock iframe', { state: 'attached', timeout: 15000 });
    const dockShows = await S.page.locator('bx-agent-dock iframe').count() ? 'the agent\'s page' : (await S.page.locator('bx-agent-dock bx-agent-setup .st').innerText());
    check((await S.page.locator('bx-agent-dock header h2').innerText()) === 'Workspace agent' && (realAgent ? dockShows === 'the agent\'s page' : /Set up the workspace agent/.test(dockShows)),
      `/xbin/agent works beside the old scaffold: the dock as a page, ${realAgent ? 'the admin\'s agent in its frame' : 'an admin\'s setup steps'} (${dockShows.slice(0, 60)})`);
    await shot(S.page, 'old-scaffold-agent-page');
    check(errors.length === 0, `no page error in the old shell or admin console (${errors.join(' | ')})`);
  } finally {
    sc.restore();
    if (S) await closeCtx(S.ctx, S.page).catch(() => {});
    writeTile(PEND, null); // the request withdrawn
    await api('POST', '/llm/setup/dismiss').catch(() => {}); // the setup alert dismissed again, as the seed left it
    await A.ctx.request.fetch(`${URL}/api/xbin/prefs/theme`, { method: 'DELETE' }).catch(() => {});
    await until(async () => (await comp(PEND)).partition?.state !== 'pending', `${PEND}'s request withdrawn`).catch(() => {});
    await A.ctx.close();
  }
  // the workspace's own scaffold is back, byte for byte
  const restored = (s, dirs) => {
    for (const d of dirs) {
      const mine = path.join(s.backup, d), ws = path.join(WS, d);
      const same = files(mine).join('\n') === files(ws).join('\n') && files(mine).every((f) => fs.readFileSync(path.join(mine, f)).equals(fs.readFileSync(path.join(ws, f))));
      check(same, `the workspace's own ${d}/ is restored byte for byte`);
    }
  };
  restored(sc, DIRS);

  // ---- this shell on the old root page alone (D184) ----
  const sr = scaffold(['root']);
  const B = await login(browser, 'admin', 'admin', { colorScheme: 'light' });
  const errs = [];
  B.page.on('pageerror', (e) => errs.push(e.message));
  const theme = async () => (await B.ctx.request.get(`${URL}/api/xbin/prefs/theme`)).text();
  try {
    await B.ctx.request.fetch(`${URL}/api/xbin/prefs/theme`, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, data: '"light"' });
    sr.swap();
    await openShell(B.page);
    const follows = await B.page.evaluate(() => document.documentElement.getAttribute('data-bx-theme'));
    check(follows === null, `the root page served is ${OLD}'s: no data-bx-theme (${follows})`);
    const scheme = () => B.page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue('--bx-scheme').trim());
    check(await scheme() === 'dark', 'this shell on the old root page: the page stays Night under the admin\'s light on a light system');
    await sh(B.page, (t) => t.openSettings());
    await settle(B.page);
    const rows = B.page.locator('bx-shell [data-appearance^="theme:"], bx-shell [data-appearance^="density:"]');
    const states = await rows.evaluateAll((bs) => bs.map((b) => [b.dataset.appearance, b.disabled, b.getAttribute('aria-pressed'), b.title]));
    check(states.length === 5 && states.every(([, dis]) => dis), `Theme and Density are disabled (${JSON.stringify(states.map(([k, d]) => `${k}:${d}`))})`);
    check(states.some(([k, , p]) => k === 'theme:light' && p === 'true'), 'they still show the choice: Light pressed');
    check(states.every(([, , , title]) => /scaffold:root/.test(title)), 'each says what updates the root page in its tooltip');
    const hint = await B.page.locator('bx-shell [data-appearance-old]').innerText().catch(() => '');
    check(/bx builtin update scaffold:root/.test(hint), `the menu says it: "${hint.replace(/\s+/g, ' ')}"`);
    await shotEl(B.page, 'bx-shell bx-settings .win', 'old-scaffold-root-settings'); // this shell's settings: the window (D341)
    // a click that reaches the button anyway changes neither the page nor the choice
    await B.page.locator('bx-shell [data-appearance="theme:dark"]').dispatchEvent('click');
    await sleep(400);
    check(await scheme() === 'dark' && JSON.parse(await theme()) === 'light', `a click changes nothing: the page Night, the saved choice still light (${await theme()})`);
    check(errs.length === 0, `no page error with this shell on the old root (${errs.join(' | ')})`);
  } finally {
    sr.restore();
    await B.ctx.request.fetch(`${URL}/api/xbin/prefs/theme`, { method: 'DELETE' }).catch(() => {});
    await closeCtx(B.ctx, B.page).catch(() => {});
  }
  restored(sr, ['root']);
  done();
}

module.exports = { oldScaffold };
