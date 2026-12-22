// hack/ui-harness/passes/mobilecards.js — the cards of the tiles xbin ships
// (D350, the mobile screens' content phase): on a fresh instance, a copy of
// each example and template that has a card, and one mobile screen holding
// them all, drawn by the web's mobile screen editor (/xbin/mobile) — every
// card live, in its tile's runtime document (&card=), with the person's
// access. It checks that
//   1. each card draws its own card (the frame says `xbn:card` state
//      `widget`; the editor's testApi carries it), at the size the screen
//      gives it, its content inside its box;
//   2. the agent's card is the person's own — what waits for them (a
//      question the scripted model asked), what runs (a turn still going) —
//      and its tile-changed refreshes it: answering the question takes it
//      off the card with no reload of the frame;
//   3. an action reaches the tile's backend: the calendar's Hold (its next free slot in its label)
//      (a call the preview runs as the app does) adds an event, and the
//      card shows it; an event added from outside (POST /events) reaches the
//      card through the backend's TileChanged;
//   4. the other cards' own checks (TILES[].check);
// and writes the review set — a phone-width screen of every card and an
// iPad-width one, in the run's theme (HARNESS_THEME) — to $OUT and, with
// MOBILE_CARDS_SHOTS=<dir>, there too (mobile-cards-<phone|ipad>-<theme>.png).
// The layout as it was comes back at the end.
const path = require('path');
const { URL, OUT, fs, sleep, log, THEME, login, closeCtx, settle, checker, noGocryptfs } = require('../lib');

const WS = process.env.WS || '';
const REPO = path.resolve(__dirname, '../../..');
const ED = 'bx-mobile-page bx-mobile-screen';
const SCREEN = 'mcards';

// copy: a directory of the repo into the workspace (the example's files, as `bx new` from them would be)
function copyDir(from, to) {
  fs.mkdirSync(to, { recursive: true });
  for (const e of fs.readdirSync(from, { withFileTypes: true })) {
    if (e.name.startsWith('.') || e.name === 'node_modules') continue;
    const a = path.join(from, e.name), b = path.join(to, e.name);
    if (e.isDirectory()) copyDir(a, b);
    // only what differs: rewriting a file the tile already has is a save — its backend restarts (a pass
    // on a kept instance would restart them under its own checks)
    else if (!fs.existsSync(b) || !fs.readFileSync(a).equals(fs.readFileSync(b))) fs.copyFileSync(a, b);
  }
}

// The tiles and their sizes on the screen, in order (a phone's 4 columns).
// seed: how the tile comes to be (an example copied in, a template's copy);
// the screen draws each at {span, rows}.
const TILES = [
  { path: 'apps/agent', span: 4, rows: 'auto', seeded: true },
  { path: 'apps/calendar', span: 4, rows: 4, example: 'calendar' },
  { path: 'apps/email', span: 2, rows: 3, example: 'email' },
  { path: 'apps/counter-go', span: 2, rows: 3, example: 'counter-go' },
  { path: 'apps/coding-sandbox', span: 4, rows: 3, seeded: true },
  { path: 'apps/scm-github', span: 4, rows: 3, template: 'scm-github' },
  { path: 'apps/bridge', span: 2, rows: 3, seeded: true }, // the seed's copy of agent-messaging-bridge (the channels pass's)
  { path: 'apps/starter', span: 2, rows: 3, template: 'starter' },
  { path: 'tiles/admin', span: 4, rows: 3, seeded: true }, // the workspace's admin console (the scaffold, served from source)
];

const api = (ctx, method, p, data) => ctx.request.fetch(`${URL}${p}`, { method, ...(data !== undefined ? { data } : {}) });
const jsonOf = async (r) => { try { return await r.json(); } catch { return null; } };

// until: poll fn (async) until it gives a truthy value or the time is up
async function until(fn, ms, step = 400) {
  const end = Date.now() + ms;
  for (;;) {
    let v = null;
    try { v = await fn(); } catch { /* not yet */ }
    if (v) return v;
    if (Date.now() > end) return null;
    await sleep(step);
  }
}

async function seedTiles(ctx, check) {
  for (const t of TILES) {
    if (t.seeded) continue;
    if (t.template) {
      const r = await api(ctx, 'POST', '/api/xbin/templates/new', { source: t.template, path: t.path });
      if (!r.ok() && r.status() !== 409) check(false, `${t.path}: a copy of the ${t.template} template (${r.status()} ${(await r.text()).slice(0, 200)})`);
    } else if (t.example) {
      const r = await api(ctx, 'POST', '/api/xbin/create', { path: t.path, runtime: 'go', title: t.example });
      if (!r.ok() && r.status() !== 409) check(false, `${t.path}: created (${r.status()})`);
      copyDir(path.join(REPO, 'examples', t.example), path.join(WS, t.path));
    }
  }
  // email reads apps/calendar: its two grants, approved as the owner would
  for (const target of ['apps/calendar', 'res:apps/calendar/bus']) {
    await api(ctx, 'POST', '/api/xbin/grants', { from: 'apps/email', target, role: 'reader' });
  }
  // every tile listed with its native entry, or its card entry alone (the
  // starter's and the admin console's: no native view, D350's second round),
  // and its card (a Go backend builds meanwhile)
  const listed = await until(async () => {
    const cs = await jsonOf(await api(ctx, 'GET', '/api/xbin/components'));
    return TILES.every((t) => { const c = (cs || []).find((x) => x.path === t.path); return c?.native || c?.mobile?.screen; }) && cs;
  }, 60000);
  check(!!listed, `every tile of the screen is listed with a native entry or a card entry (${TILES.map((t) => t.path).join(', ')})`);
  const alone = (listed || []).filter((c) => !c.native && c.mobile?.screen).map((c) => c.path).sort().join(', ');
  check(alone === 'apps/starter, tiles/admin', `the starter and the admin console have a card alone, no native view (${alone})`);
  return listed || [];
}

// the backends the cards read, up (a Go build takes its time)
async function backendsUp(ctx, check) {
  const reads = { 'apps/agent': '/card', 'apps/calendar': '/upcoming', 'apps/email': '/card', 'apps/counter-go': '/stats' };
  for (const [tile, p] of Object.entries(reads)) {
    const ok = await until(async () => (await api(ctx, 'GET', `/api/${tile}${p}`)).ok(), 240000, 1000);
    check(!!ok, `${tile}: its backend answers GET ${p}`);
  }
}

// the agent: a question waiting for the person, a turn still running, an
// answer — through the scripted model (its "ws:" scripts), each titled as a
// person's conversation would be (a title the person gave: never renamed)
async function agentContent(ctx) {
  const ask = async (text, title) => {
    const id = (await jsonOf(await api(ctx, 'POST', '/api/apps/agent/ask', { text })))?.id ?? 0;
    if (id) await api(ctx, 'PATCH', `/api/apps/agent/runs/${id}`, { title });
    return id;
  };
  const hello = await ask('hello', 'Check that the model answers');
  const question = await ask('Release notes for v2.14\nws: ask_user {"question":"Which branch should I tag: main or release/2.14?"}', 'Release notes for v2.14');
  // a turn that goes on for four minutes (the script's sleeps add up; each is at most a minute)
  const running = await ask('ws: sleep 60000 ;; sleep 60000 ;; sleep 60000 ;; sleep 60000 ;; note {"text":"done"}', 'Summarise this week\'s incidents');
  return { hello, question, running };
}

// the other tiles' content, as a person's would be: the week's events, a count
async function tileContent(ctx) {
  const day = (await jsonOf(await api(ctx, 'GET', '/api/apps/calendar/events')))?.day;
  const plus = (n) => { const d = new Date(`${day}T12:00:00Z`); d.setUTCDate(d.getUTCDate() + n); return d.toISOString().slice(0, 10); };
  if (day) {
    for (const [d, time, title] of [[1, '09:30', 'Standup'], [1, '13:00', 'Lunch with Ana'], [1, '16:00', 'Review the PR queue'], [2, '08:15', 'Dentist']]) {
      await api(ctx, 'POST', '/api/apps/calendar/events', { day: plus(d), time, title });
    }
  }
  for (let i = 0; i < 3; i++) await api(ctx, 'POST', '/api/apps/counter-go/count', {});
}

// the mobile screen, written as the app writes one (parked, per-tile placement)
function screenOf(original) {
  return {
    id: SCREEN, name: 'Shipped cards', icon: '📱', mode: 'mobile', parked: true,
    tiles: TILES.map((t, i) => ({ path: t.path, x: (i % 2) * 576, y: Math.floor(i / 2) * 384, w: 576, h: 384, mobile: { i, span: t.span, rows: t.rows } })),
    arrange: { mobile: { v: 1 } },
    ...(original ? {} : {}),
  };
}

// the editor's handle on /xbin/mobile
const edApi = (page, fn, arg) => page.locator(ED).evaluate((el, a) => new Function('e', 'arg', `return (${a.f})(e, arg)`)(el.testApi(), a.arg), { f: fn.toString(), arg: arg ?? null });
const frameOf = (page, tile) => page.frames().find((f) => new RegExp(`/c/${tile.replace('/', '\\/')}/\\?.*card=`).test(f.url()));
const widgetJSON = async (page, tile) => { const f = frameOf(page, tile); return f ? f.evaluate(() => JSON.stringify(window.xbnPreview?.widgetTree() ?? null)) : 'null'; };
const frameWait = async (page, tile, re, ms = 15000) => {
  const f = frameOf(page, tile);
  if (!f) return false;
  try { await f.waitForFunction((src) => new RegExp(src).test(JSON.stringify(window.xbnPreview?.widgetTree() ?? null)), re.source, { timeout: ms, polling: 100 }); return true; } catch { return false; }
};

async function openEditor(browser, width, height) {
  const A = await login(browser, 'admin', 'admin', { viewport: { width, height }, deviceScaleFactor: 2 });
  await A.page.goto(`${URL}/xbin/mobile#${SCREEN}`);
  try {
    await A.page.waitForSelector(ED, { timeout: 15000 });
  } catch (e) {
    // say what the page shows instead (a screenshot, its words): a timeout alone tells nothing
    const file = `${OUT}/mobile-cards-no-editor-${THEME}.png`;
    await A.page.screenshot({ path: file }).catch(() => {});
    const said = await A.page.evaluate(() => ({ url: location.href, text: document.body?.innerText?.slice(0, 400) ?? '',
      page: !!document.querySelector('bx-mobile-page'), shadow: document.querySelector('bx-mobile-page')?.shadowRoot?.textContent?.slice(0, 400) ?? '' })).catch((x) => ({ error: String(x) }));
    throw new Error(`/xbin/mobile#${SCREEN} drew no editor in 15 s: ${JSON.stringify(said)} (${path.basename(file)}) — ${e.message.split('\n')[0]}`);
  }
  return A;
}

async function review(page, name) {
  await settle(page);
  await sleep(400);
  const file = `${OUT}/${name}-${THEME}.png`;
  await page.locator(`${ED} .device`).screenshot({ path: file });
  log('wrote', path.basename(file));
  const dir = process.env.MOBILE_CARDS_SHOTS;
  if (dir) { fs.mkdirSync(dir, { recursive: true }); fs.copyFileSync(file, path.join(dir, path.basename(file))); }
}

async function mobileCards(browser) {
  const { check, skip, done } = checker('mobile-cards');
  if (!WS) { check(false, 'WS (the workspace directory) is set by run.sh'); done(); return; }
  if (noGocryptfs()) { skip(`apps/agent is held: ${noGocryptfs()} — its card is the screen's first`); done(); return; }
  const A = await login(browser, 'admin', 'admin');
  const prefs = '/api/xbin/prefs/layout';
  const original = await jsonOf(await api(A.ctx, 'GET', prefs));
  await seedTiles(A.ctx, check);
  await backendsUp(A.ctx, check);
  const conv = await agentContent(A.ctx);
  await tileContent(A.ctx);
  check(conv.question > 0 && conv.running > 0, `the agent: a question and a running turn started (${JSON.stringify(conv)})`);
  const waiting = await until(async () => {
    const c = await jsonOf(await api(A.ctx, 'GET', '/api/apps/agent/card'));
    return c && c.needs >= 1 && c.running >= 1 && c;
  }, 30000);
  check(!!waiting, `GET /api/apps/agent/card: the question waits and the turn runs (${JSON.stringify(waiting && { needs: waiting.needs, running: waiting.running })})`);

  const put = await A.ctx.request.put(`${URL}${prefs}`, { data: { ...original, screens: [...(original?.screens ?? []).filter((s) => s.id !== SCREEN), screenOf()] }, headers: { 'X-Prefs-Writer': 'phone-app' } });
  check(put.ok(), `the mobile screen is written to the layout pref (${put.status()})`);
  await closeCtx(A.ctx, A.page);

  // ---- 1. a phone: every card draws its own ----
  const P = await openEditor(browser, 1400, 2200);
  const page = P.page;
  let drawn = await until(async () => {
    const cs = await edApi(page, (e) => e.cards);
    return cs.length === TILES.length && cs.every((c) => c.state === 'widget' || c.state === 'none' || c.state === 'error') && cs;
  }, 60000, 500);
  const cards = drawn || await edApi(page, (e) => e.cards);
  for (const t of TILES) {
    const c = cards.find((x) => x.path === t.path);
    check(c?.live && c.state === 'widget', `${t.path}: its own card draws (${c ? `${c.state}, ${c.span} × ${c.rows}` : 'not on the screen'})`);
  }
  // each card done loading: its own look (data), or the app's empty or error look — never the loading one
  const settled = await until(async () => {
    for (const c of cards) {
      const f = frameOf(page, c.path);
      if (f && await f.evaluate(() => window.xbnPreview?.widgetView?.cardState?.state === 'loading').catch(() => true)) return false;
    }
    return true;
  }, 60000, 500);
  check(!!settled, 'every card is done loading (none left in the app\'s loading look)');
  for (const c of cards) {
    const f = frameOf(page, c.path);
    // a card in the app's empty or error look is drawn by the app, not by its tree: nothing of the tile's to measure
    if (f && await f.evaluate(() => !!window.xbnPreview?.widgetView?.cardState?.state).catch(() => false)) continue;
    // what the card drew against its box (bx lint --native's measure, cmd/bx/native-probe.mjs): the extent
    // of the widget view's children, or what spills past the clipped box
    const fit = f ? await f.evaluate(() => {
      const lo = window.xbnPreview?.widgetView?.renderRoot?.querySelector('.root > .loose') ?? window.xbnPreview?.widgetView?.renderRoot?.querySelector('.root > *');
      if (!lo) return null;
      const st = getComputedStyle(lo);
      const padY = parseFloat(st.paddingTop) + parseFloat(st.paddingBottom);
      let top = Infinity, bottom = -Infinity;
      for (const k of lo.children) { const b = k.getBoundingClientRect(); if (b.width || b.height) { top = Math.min(top, b.top); bottom = Math.max(bottom, b.bottom); } }
      const spill = lo.scrollHeight > lo.clientHeight + 1 ? lo.scrollHeight - padY : 0;
      return { box: Math.round(lo.clientHeight - padY), content: Math.round(Math.max(bottom > top ? bottom - top : 0, spill)) };
    }) : null;
    const auto = TILES.find((t) => t.path === c.path)?.rows === 'auto';
    if (fit && !auto) check(fit.content <= fit.box + 1, `${c.path}: its content fits its ${c.span} × ${c.rows} box (${fit.content} of ${Math.round(fit.box)} pt)`);
  }

  // ---- 2. the agent's card: the person's own, refreshed by its tile-changed ----
  // the counts the card shows are GET /card's for this person (a kept instance may hold an earlier run's too)
  const counts = async () => (await jsonOf(await api(P.ctx, 'GET', '/api/apps/agent/card'))) ?? {};
  const shows = async (key, label) => { const c = await counts(); return new RegExp(`"label":"${label}","value":"${c[key]}"`).test(await widgetJSON(page, 'apps/agent')) && c; };
  check(await frameWait(page, 'apps/agent', /Which branch should I tag/), 'the agent\'s card shows the question that waits for the person');
  const runningNow = await until(() => shows('running', 'Running'), 15000);
  check(!!runningNow && runningNow.running >= 1, `and what runs: as many as GET /card says (${runningNow?.running})`);
  const needsBefore = (await counts()).needs ?? 0;
  await review(page, 'mobile-cards-phone');
  const answered = await api(P.ctx, 'POST', `/api/apps/agent/runs/${conv.question}/message`, { text: 'main' });
  check(answered.ok(), `the question answered (${answered.status()})`);
  check(await frameWait(page, 'apps/agent', new RegExp(`"label":"Needs you","value":"${needsBefore - 1}"`)),
    `the agent's card follows its tile-changed: one thing less needs the person (${needsBefore} → ${needsBefore - 1}), no reload`);

  // ---- 3. an action reaches the backend; tile-changed from outside ----
  // the holds of today and tomorrow, counted whole (GET /upcoming stops at 20: a reused instance holds more)
  const calDay = (await jsonOf(await api(P.ctx, 'GET', '/api/apps/calendar/events')))?.day ?? new Date().toISOString().slice(0, 10);
  const dayAfter = (d) => { const x = new Date(`${d}T12:00:00Z`); x.setUTCDate(x.getUTCDate() + 1); return x.toISOString().slice(0, 10); };
  const holds = async () => {
    let n = 0;
    for (const d of [calDay, dayAfter(calDay)]) n += ((await jsonOf(await api(P.ctx, 'GET', `/api/apps/calendar/events?day=${d}`)))?.events ?? []).filter((e) => e.title === 'Hold').length;
    return n;
  };
  const before = await holds();
  await page.frameLocator(`${ED} iframe[data-path="apps/calendar"]`).locator('xb-view').getByRole('button', { name: /^Hold / }).click(); // "Hold 14:30": the next free slot the card shows (D350's second round)
  const after = await until(async () => { const n = await holds(); return n > before && n; }, 10000);
  check(after > before, `Hold on the calendar's card: the call reached the backend (${before} → ${after} holds)`);
  check(await frameWait(page, 'apps/calendar', /Hold/), 'and the card shows the held slot (then: refresh)');
  // tile-changed from outside: an event POSTed past the cards — each open card that shows the calendar reads again
  const calBefore = await widgetJSON(page, 'apps/calendar'), emailBefore = await widgetJSON(page, 'apps/email');
  // the soonest moment the calendar can hold (the next event from now: every card that shows the calendar
  // shows it first), in the backend's zone — its offset read off an event's day, time and `at`
  const up = (await jsonOf(await api(P.ctx, 'GET', '/api/apps/calendar/upcoming')))?.events ?? [];
  const ref = up.find((e) => e.time && e.at);
  const offset = ref ? ref.at - Date.parse(`${ref.day}T${ref.time}:00Z`) : 0;
  // two minutes on: the next event of all; the zone's wall clock, as UTC fields. The email's card is today's
  // events alone, so the event must be today's when both cards have read it: in a day's last three minutes it
  // is this very minute (a card keeps an event that has just begun), and in its last one the day turns first
  const left = () => 86400000 - ((Date.now() - offset) % 86400000);
  if (left() < 60000) await until(() => left() > 60000, 70000, 500);
  const soon = new Date(Date.now() + (left() > 3 * 60000 ? 2 * 60000 : 0) - offset);
  // the cards' reads of their routes after the change (the frames' own requests): proof they read again
  const reads = [];
  const onReq = (q) => { if (/\/api\/apps\/(calendar\/upcoming|email\/card)/.test(q.url())) reads.push(q.url()); };
  page.on('request', onReq);
  const outside = await api(P.ctx, 'POST', '/api/apps/calendar/events',
    { day: soon.toISOString().slice(0, 10), time: soon.toISOString().slice(11, 16), title: 'Outside Q9' });
  check(outside.ok(), `an event added from outside (${outside.status()})`);
  const changed = (tile, was) => until(async () => (await widgetJSON(page, tile)) !== was, 20000, 300);
  check(!!await changed('apps/calendar', calBefore), `the calendar's card read again without a reload and shows the next event: its backend called TileChanged (${reads.filter((u) => /calendar/.test(u)).length} reads)`);
  check(!!await changed('apps/email', emailBefore), `apps/email's too: its backend follows the calendar's bus and calls TileChanged (${reads.filter((u) => /email/.test(u)).length} reads)`);
  page.off('request', onReq);

  // ---- 4. the other cards' own checks ----
  for (const t of TILES) if (t.check) await t.check({ page, ctx: P.ctx, check, frameOf, widgetJSON, frameWait, api, jsonOf });
  await review(page, 'mobile-cards-phone-after');

  // ---- 5. an iPad: the same screen at 820 pt ----
  await edApi(page, (e) => e.setWidth('ipad'));
  await until(async () => (await edApi(page, (e) => e.width)) === 'ipad' && (await edApi(page, (e) => e.cards)).every((c) => c.state === 'widget'), 30000, 500);
  check((await edApi(page, (e) => e.width)) === 'ipad', 'the iPad width');
  await review(page, 'mobile-cards-ipad');
  await edApi(page, (e) => e.setWidth('phone'));

  // tidy: the running turn stopped, the layout as it was
  await api(P.ctx, 'POST', `/api/apps/agent/runs/${conv.running}/cancel`, {});
  const back = await P.ctx.request.put(`${URL}${prefs}`, { data: original, headers: { 'X-Prefs-Writer': 'phone-app' } });
  check(back.ok(), `tidy: the layout as it was (${back.status()})`);
  await closeCtx(P.ctx, page);
  done();
}

module.exports = { mobileCards, TILES };
