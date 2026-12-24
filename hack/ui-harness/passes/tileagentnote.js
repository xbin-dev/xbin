// hack/ui-harness/passes/tileagentnote.js — D301: a tile says that a coding
// agent works on it, and that its page is loading. On a fresh tile from the
// Starter template (the owner's picture: a new person's workspace agent
// created it and put a coding agent on it), with the scripted "fake"
// provider driven over the API as the workspace agent drives one. The
// listing is served with origin "agent" on the pass's sessions (only xbind
// sets it, and the plain harness runs no workspace agent), so the strip
// says who started it. What it checks:
//   (a) the first load and a reload: a thin bar at the top edge while the
//       document is held, past 300 ms only, gone at load;
//   (b) a session that starts and idles says nothing; a turn: "‹name› is
//       working on this tile", started by your workspace agent, its last
//       line, Open — the iframe is the strip's height shorter, the strip is
//       under it and not in the tile's document;
//   (c) × hides it for that state; the turn's end shows "finished" again;
//   (d) a permission: "needs your answer", Answer — which opens the tile
//       window on that session, and the strip hides while it shows it; the
//       answer finishes the turn there, and the strip has nothing to say
//       once the window closes; nothing is asked while nothing works — the
//       turn's end said by xbind's status after a listing said it (a busy
//       machine's order, forced: the pass holds the status back) included;
//   (e) two sessions: the one that needs the person first, "2 agents"; a
//       failed turn ("failed") outranks one that works; a session waiting
//       for a sign-in says "needs you to sign in", Sign in;
//   (f) a narrow tile drops the last line, then the origin; the name, the
//       state and the button stay inside the strip;
//   (g) the tile twice on one page: both frames say it, × in one hides both;
//   (h) Document mode (an auto-height frame): the frame grows by the strip.
// Screenshots (dark and light: needs.js runs it on both) — also copied to
// $B8_SHOTS when it is set.
const path = require('path');
const { URL: Url } = require('url');
const { URL, OUT, fs, sleep, login, closeCtx, settle, sh, fr, waitFor, openShell, usePersonalScreen, tileFrame, shotEl, checker, THEME } = require('../lib');

const TILE = 'apps/notetile';
const LISTING = /\/api\/xbin\/term\/sessions\?cwd=/;
const NAME = 'Fake agent (tests)';
const VIEW = { viewport: { width: 1400, height: 1000 } };
const enc = encodeURIComponent;
const SEL = `.card[data-path="${TILE}"] bx-frame`;

const keep = (name) => {
  const dir = process.env.B8_SHOTS;
  if (!dir) return;
  fs.mkdirSync(dir, { recursive: true });
  fs.copyFileSync(`${OUT}/${name}.png`, path.join(dir, `${name}.png`));
};

async function tileAgentNote(browser) {
  const { check, skip, done } = checker(`tile-agent-note-${THEME}`);
  // the scripted agent is a host path (XBIN_AGENT_FAKE), which a tile's sandbox can't run (as agentTab)
  if (process.env.HARNESS_ISOLATE === '1') { skip('the scripted agent (XBIN_AGENT_FAKE, a host path) can\'t start inside a tile\'s sandbox under HARNESS_ISOLATE=1: run it unisolated'); return done(); }
  const { ctx, page } = await login(browser, 'admin', 'admin', VIEW);
  // the events socket, through the pass: (d) holds a session's `term` status events back while holdFor names it
  const heldEv = [];
  let holdFor = null;
  await page.routeWebSocket(/\/ws\/events(\?|$)/, (ws) => {
    const server = ws.connectToServer();
    server.onMessage((m) => {
      let d = null;
      try { const e = JSON.parse(m); if (e?.type === 'term' && e.data?.op === 'status') d = e.data; } catch { /* not ours */ }
      if (holdFor && d?.id === holdFor) heldEv.push({ ws, m, d }); else ws.send(m);
    });
  });
  const req = ctx.request;
  const api = {
    get: async (p) => (await req.get(`${URL}/api/xbin${p}`)).json().catch(() => null),
    post: async (p, data) => { const r = await req.post(`${URL}/api/xbin${p}`, { data }); return { status: r.status(), body: await r.json().catch(() => null) }; },
    patch: (p, data) => req.patch(`${URL}/api/xbin${p}`, { data }),
    del: async (p) => (await req.delete(`${URL}/api/xbin${p}`)).status(),
  };
  const until = async (fn, label, ms = 20000) => {
    for (const end = Date.now() + ms; Date.now() < end; await sleep(100)) if (await fn()) return;
    throw new Error(`timed out: ${label}`);
  };
  const statusOf = async (id) => (await api.get(`/term/sessions/${enc(id)}`))?.session?.status;
  const start = async () => {
    const r = await api.post('/term/sessions', { cwd: TILE, kind: 'agent', provider: 'fake' });
    if (!r.body?.id) throw new Error(`no fake session on ${TILE}: ${r.status} ${JSON.stringify(r.body)}`);
    await until(async () => (await statusOf(r.body.id)) === 'idle', 'the fake agent idles');
    return r.body.id;
  };
  const prompt = async (id, text) => { const r = await api.post(`/term/sessions/${enc(id)}/prompt`, { text }); if (r.status !== 200) throw new Error(`prompt ${text}: ${r.status} ${JSON.stringify(r.body)}`); };
  const note = () => fr(page, TILE, (f) => f.agentNote);
  const noteIs = (want, label) => waitFor(page, (t, a) => {
    const n = t.frameFor(a.tile)?.testApi().agentNote;
    return !!n && Object.entries(a.want).every(([k, v]) => n[k] === v);
  }, { tile: TILE, want }, { timeout: 20000, label });
  // the frame's parts, in viewport px; shows: which of the strip's parts are drawn
  const geom = (sel = SEL) => page.locator(sel).first().evaluate((f) => {
    const r = (el) => { if (!el) return null; const b = el.getBoundingClientRect(); return { x: b.x, y: b.y, w: b.width, h: b.height, bottom: b.bottom, right: b.right }; };
    const root = f.shadowRoot, n = root.querySelector('.agent-note:not(.none)');
    const vis = (s) => { const el = n?.querySelector(s); return !!el && getComputedStyle(el).display !== 'none' && el.getBoundingClientRect().width > 0; };
    return {
      host: r(f), iframe: r(root.querySelector('iframe')), note: r(n), open: r(n?.querySelector('.an-open')), x: r(n?.querySelector('.an-x')),
      shows: n ? { name: vis('.an-name'), state: vis('.an-state'), origin: vis('.an-origin'), last: vis('.an-last'), count: vis('.an-count'), open: vis('.an-open') } : null,
      overflow: n ? n.querySelector('.an-row').scrollWidth - n.querySelector('.an-row').clientWidth : 0,
      label: n?.querySelector('.an-open')?.getAttribute('aria-label') || '', role: n?.getAttribute('role') || '', live: n?.getAttribute('aria-live') || '',
      // the workspace's live marks (D313): the class, and that its rule draws (the line's animation, the waiting tint)
      mark: n ? { cls: [...n.classList].filter((c) => /^bx-|^agent$/.test(c)).join(' '), line: getComputedStyle(n, '::before').animationName,
        tint: /gradient/.test(getComputedStyle(n, '::after').backgroundImage), pulse: n.querySelector('.an-pulse') ? getComputedStyle(n.querySelector('.an-pulse')).animationName : '' } : null,
    };
  });
  const near = (a, b, d = 1.5) => Math.abs(a - b) <= d;
  const shoot = async (name) => { await settle(page); await shotEl(page, `.card[data-path="${TILE}"]`, name); keep(name); };

  // the listing as the workspace agent's sessions read: origin "agent" (but a session the person started), and a sign-in wait
  const byPerson = new Set(), signedOut = new Set();
  await page.route(LISTING, async (route) => {
    const r = await route.fetch();
    const rows = await r.json().catch(() => null);
    await route.fulfill({ response: r, json: Array.isArray(rows) ? rows.map((x) => (x.kind !== 'agent' ? x : {
      ...x, ...(byPerson.has(x.id) ? {} : { origin: 'agent' }), ...(signedOut.has(x.id) ? { needsSignin: true } : {}),
    })) : rows });
  });
  // the tile's document, held while `holding` (the loading bar)
  let holding = false;
  const held = [], release = () => { holding = false; for (const r of held.splice(0)) r(); };
  const isDoc = (u) => new Url(u).pathname === `/c/${TILE}/`;
  await page.route(isDoc, async (route) => {
    if (holding && route.request().resourceType() === 'document') await new Promise((r) => held.push(r));
    await route.continue().catch(() => { });
  });
  const barSays = () => page.locator(`${SEL} .loadbar`).evaluateAll((els) => els.map((el) => ({ opacity: getComputedStyle(el).opacity, delay: getComputedStyle(el).animationDelay, h: el.getBoundingClientRect().height })));

  // a fresh tile from the Starter template — what a new person's workspace agent makes first
  const made = await api.post('/templates/new', { source: 'starter', path: TILE });
  check(made.status < 300, `a tile from the Starter template at ${TILE} (${made.status} ${made.body?.error || ''})`);

  await openShell(page);
  const screen = await sh(page, (t) => t.usePersonalScreen());
  await settle(page);
  const before = await sh(page, (t) => ({ tiles: t.openTiles.map((o) => ({ ...o })), mode: t.screenMode, scale: t.gridScale }));

  try {
    // ---- (a) the first load, held: the bar, past 300 ms; gone at load ----
    holding = true;
    await sh(page, (t, p) => { t.setGridScale(1); t.setGeom(() => [{ path: p, x: 0, y: 0, w: 768, h: 432 }]); }, TILE);
    await waitFor(page, (t, p) => !!t.frameFor(p)?.testApi, TILE, { label: 'the tile is on the screen' });
    await sleep(450);
    let bar = await barSays();
    check(await fr(page, TILE, (f) => f.loading) && bar.length === 1 && bar[0].opacity === '1' && bar[0].delay === '0.3s' && bar[0].h <= 3,
      `while the document is held, a thin bar shows past 300 ms (${JSON.stringify(bar)})`);
    await shoot(`tileagentnote-loading-${THEME}`);
    release();
    await waitFor(page, (t, p) => t.frameFor(p)?.testApi().loading === false, TILE, { label: 'the document loaded' });
    check((await barSays()).length === 0, 'the bar is gone at load');
    // a reload, held the same way
    holding = true;
    await fr(page, TILE, (f) => f.reload());
    await waitFor(page, (t, p) => t.frameFor(p)?.testApi().loading === true, TILE, { label: 'the reload began' });
    await sleep(450);
    bar = await barSays();
    check(bar.length === 1 && bar[0].opacity === '1', `a reload shows it again (${JSON.stringify(bar)})`);
    release();
    await waitFor(page, (t, p) => t.frameFor(p)?.testApi().loading === false, TILE, { label: 'the reload loaded' });
    check((await barSays()).length === 0, 'the bar is gone after the reload');
    await tileFrame(page, TILE);

    // ---- (b) a session: nothing while it idles; a turn says it works ----
    const g0 = await geom();
    const doc0 = await tileFrame(page, TILE);
    await doc0.evaluate(() => { window.noteMark = 'before the strip'; });
    const s1 = await start();
    await sleep(600); // its open and status events land
    check(!(await note()).shown && !g0.note, `a session that started and idles says nothing (${JSON.stringify(await note())})`);
    await prompt(s1, 'stall here');
    await noteIs({ shown: true, state: 'working', session: s1, last: 'stalling' }, 'the strip says it works');
    const n1 = await note(), g1 = await geom();
    check(n1.name === NAME && n1.words === 'is working on this tile' && n1.origin === 'started by your workspace agent' && n1.button === 'Open' && n1.count === 1,
      `"${n1.name} ${n1.words}", ${n1.origin}, its last line, ${n1.button} (${JSON.stringify(n1)})`);
    check(g1.role === 'status' && g1.live === 'polite' && g1.label === `Open ${NAME} on ${TILE}`, `a status region, the button named for the tile (${g1.role}, ${g1.live}, "${g1.label}")`);
    check(g1.mark.cls === 'bx-working agent' && g1.mark.line === 'bx-live-go' && !g1.mark.tint && g1.mark.pulse === 'none',
      `working: the workspace's live line in the agent field (bx-working agent, D313) — the one loop; its square is still (${JSON.stringify(g1.mark)})`);
    check(near(g1.iframe.h, g0.iframe.h - g1.note.h) && g1.note.h >= 24 && near(g1.host.h, g0.host.h),
      `the iframe is the strip's height shorter, the frame isn't (${Math.round(g0.iframe.h)} → ${Math.round(g1.iframe.h)}, strip ${Math.round(g1.note.h)}, frame ${Math.round(g0.host.h)} → ${Math.round(g1.host.h)})`);
    check(g1.note.y >= g1.iframe.bottom - 0.5 && near(g1.note.bottom, g1.host.bottom), `the strip is under the page, at the frame's bottom edge (${Math.round(g1.iframe.bottom)} ≤ ${Math.round(g1.note.y)})`);
    const inDoc = await (await tileFrame(page, TILE)).locator('.agent-note').count();
    check(await doc0.evaluate(() => window.noteMark).catch(() => null) === 'before the strip', 'the page was not reloaded by the strip: only resized');
    const live = await page.locator(`${SEL} [role="status"].agent-note`).count();
    check(live === 1, `one live region (${live})`);
    check(inDoc === 0, `the strip is not in the tile's document (${inDoc})`);
    await shoot(`tileagentnote-working-${THEME}`);
    // its line is asked for again every few seconds while it works (and not while nothing does: (d))
    const polls = (ms) => { let n = 0; const on = (r) => { if (/[?&]compact=1/.test(r.url()) && r.url().includes(`cwd=${enc(TILE)}`)) n++; }; page.on('request', on); return sleep(ms).then(() => { page.off('request', on); return n; }); };
    const busyPolls = await polls(5000);
    check(busyPolls >= 1 && busyPolls <= 2, `while it works, the listing is asked again every few seconds (${busyPolls} in 5 s)`);

    // ---- (c) × hides it for that state; the end of the turn shows "finished" ----
    await page.locator(`${SEL} .agent-note:not(.none) .an-x`).click();
    await waitFor(page, (t, p) => t.frameFor(p)?.testApi().agentNote.shown === false, TILE, { label: 'dismissed' });
    const g2 = await geom();
    check(!g2.note && near(g2.iframe.h, g0.iframe.h), `× hides it, and the page has its height back (${Math.round(g2.iframe.h)})`);
    check((await api.post(`/term/sessions/${enc(s1)}/cancel`, {})).status === 200, 'the turn is cancelled');
    await noteIs({ shown: true, state: 'finished', session: s1 }, 'a new state shows again');
    const n2 = await note();
    check(n2.words === 'finished' && n2.button === 'Open', `"${n2.name} ${n2.words}", ${n2.button}`);
    await shoot(`tileagentnote-finished-${THEME}`);

    // ---- (d) a permission: Answer opens the window on the session ----
    await prompt(s1, 'perm');
    await noteIs({ shown: true, state: 'answer', session: s1 }, 'it needs an answer');
    const n3 = await note();
    check(n3.words === 'needs your answer' && n3.button === 'Answer', `"${n3.name} ${n3.words}", ${n3.button}`);
    const m3 = (await geom()).mark;
    check(m3.cls === 'bx-needs-you' && m3.tint && m3.line === 'none', `waiting for the person: the workspace's waiting mark (bx-needs-you, D313), not the line (${JSON.stringify(m3)})`);
    await shoot(`tileagentnote-answer-${THEME}`);
    await page.locator(`${SEL} .agent-note:not(.none) .an-open`).click();
    await waitFor(page, (t, a) => { const f = t.frameFor(a.tile)?.testApi(); return !!f && f.terminalOpen && f.tabs[f.activeTab]?.id === a.id; }, { tile: TILE, id: s1 }, { label: 'the window on the session' });
    check(true, 'Answer opens the tile window on that session');
    await waitFor(page, (t, p) => t.frameFor(p)?.testApi().agentNote.shown === false, TILE, { label: 'the strip hides while the window shows it' });
    check(!(await geom()).note, 'the strip hides while the window shows that session');
    const pid = (await api.get(`/term/sessions/${enc(s1)}`))?.permissions?.[0]?.pid;
    // The order a busy machine gave once, forced: the turn's end reaches the note by a listing first — the change's
    // other op asks for one at once (the agent's own title is a rename; here the pass's), xbind's status after a
    // burst's 40 ms — and that status comes when nothing is out. The note asked again for what it held (1 in 5 s).
    holdFor = s1;
    check((await api.post(`/term/sessions/${enc(s1)}/permissions/${enc(pid)}`, { decision: 'allow_once' })).status === 200, `the permission is answered (${pid})`);
    await until(async () => (await statusOf(s1)) === 'idle', 'the turn ends');
    await until(async () => heldEv.some((x) => x.d.status === 'idle'), 'xbind says the turn ended (held back)');
    await api.patch(`/term/sessions/${enc(s1)}`, { name: 'perm' }); // a `term` op: the note lists again
    const toldIdle = (label) => waitFor(page, (t, a) => { const n = t.frameFor(a.tile)?.testApi().agentNote; return !!n && !n.asking && n.sessions.find((x) => x.id === a.id)?.status === 'idle'; }, { tile: TILE, id: s1 }, { label });
    await toldIdle('a listing told the note the turn ended');
    await fr(page, TILE, (f) => f.closeTerminal());
    // the held statuses as they came: those before the last (a stale one is listed again: the note's to ask), then,
    // nothing out, the last — the turn's end the note holds — inside the window
    holdFor = null;
    const late = heldEv.splice(0), last = late.at(-1);
    for (const x of late.slice(0, -1)) x.ws.send(x.m);
    if (late.length > 1) await toldIdle('the note settled after the statuses before the last');
    const counting = polls(5000);
    last.ws.send(last.m);
    const idlePolls = await counting;
    check(last.d.status === 'idle' && idlePolls === 0,
      `nothing works: nothing is asked — xbind's status of the turn's end, after a listing said it, included (${idlePolls} in 5 s; held ${late.map((x) => x.d.status).join(', ')})`);
    const n4 = await note();
    check(!n4.shown, `the turn finished where the person watched it: nothing to say once the window closes (${JSON.stringify(n4.sessions)})`);

    // ---- (e) two sessions: who needs the person first; failed; a sign-in ----
    const s2 = await start();
    byPerson.add(s2);
    await prompt(s1, 'stall again');
    await noteIs({ shown: true, state: 'working', session: s1 }, 's1 works');
    await prompt(s2, 'perm');
    await noteIs({ shown: true, state: 'answer', session: s2, count: 2 }, 'the one that needs you leads');
    const n5 = await note();
    check(n5.origin === '' && n5.count === 2, `the person's own session: no origin; "2 agents" (${JSON.stringify({ origin: n5.origin, count: n5.count })})`);
    await shoot(`tileagentnote-two-${THEME}`);
    const pid2 = (await api.get(`/term/sessions/${enc(s2)}`))?.permissions?.[0]?.pid;
    await api.post(`/term/sessions/${enc(s2)}/permissions/${enc(pid2)}`, { decision: 'reject_once' });
    await until(async () => (await statusOf(s2)) === 'idle', 's2 idles');
    await prompt(s2, 'fail');
    await noteIs({ shown: true, state: 'error', session: s2 }, 'a failed turn');
    const n6 = await note();
    check(n6.words === 'failed' && n6.count === 2 && n6.last !== '', `a failed turn outranks one that works: "${n6.words}", its error as the line ("${n6.last.slice(0, 60)}")`);
    signedOut.add(s1);
    await api.patch(`/term/sessions/${enc(s1)}`, { name: 'notes' }); // a `term` event: the note lists again
    await noteIs({ shown: true, state: 'signin', session: s1 }, 'a sign-in wait');
    const n7 = await note();
    check(n7.words === 'needs you to sign in' && n7.button === 'Sign in' && (await geom()).label === `Sign in to ${NAME} on ${TILE}`, `"${n7.words}", ${n7.button}`);
    await shoot(`tileagentnote-signin-${THEME}`);
    signedOut.delete(s1);
    await api.patch(`/term/sessions/${enc(s1)}`, { name: 'notes2' });
    await noteIs({ shown: true, state: 'error', session: s2 }, 'back to the failure');

    // ---- (f) a narrow tile: the last line goes, then the origin ----
    await page.locator(`${SEL} .agent-note:not(.none) .an-x`).click(); // s2's failure: dismissed; s1 works again on top
    await noteIs({ shown: true, state: 'working', session: s1 }, 's1 on top');
    const wide = await geom();
    check(wide.shows.last && wide.shows.origin && wide.overflow <= 0, `wide: every part shows (${JSON.stringify(wide.shows)})`);
    for (const w of [624, 480, 336, 240]) {
      await sh(page, (t, a) => t.setGeom(() => [{ path: a.p, x: 0, y: 0, w: a.w, h: 336 }]), { p: TILE, w });
      await waitFor(page, (t, a) => Math.abs(t.frameFor(a.p).getBoundingClientRect().width - a.w) < 40, { p: TILE, w }, { label: `the tile at ${w}` });
      const g = await geom();
      const fits = g.open && g.x && g.open.right <= g.note.right + 0.5 && g.x.right <= g.note.right + 0.5;
      check(g.shows.name && g.shows.state && g.shows.open && !g.shows.last && (w > 600 || !g.shows.origin) && fits,
        `${Math.round(g.note.w)} px: the name, the state and the button stay, inside the strip (${JSON.stringify(g.shows)}; overflow ${g.overflow})`);
      await shoot(`tileagentnote-narrow${w}-${THEME}`);
    }
    await sh(page, (t, p) => t.setGeom(() => [{ path: p, x: 0, y: 0, w: 768, h: 432 }]), TILE);

    // ---- (g) the tile twice on one page ----
    await page.evaluate((p) => {
      const el = document.createElement('bx-frame');
      el.setAttribute('src', p); el.setAttribute('no-edit', ''); el.setAttribute('height', '100%'); el.id = 'second-frame';
      el.style.cssText = 'position:fixed; right:24px; bottom:24px; width:520px; height:260px; z-index:5000';
      document.body.appendChild(el);
    }, TILE);
    const second = () => page.evaluate(() => document.getElementById('second-frame')?.testApi?.().agentNote ?? null);
    await until(async () => (await second())?.session === s1, 'the second frame says it too', 15000);
    check(true, 'a second frame of the tile says the same');
    await page.locator('#second-frame .agent-note:not(.none) .an-x').click();
    await waitFor(page, (t, p) => t.frameFor(p)?.testApi().agentNote.shown === false && document.getElementById('second-frame').testApi().agentNote.shown === false, TILE, { label: 'both hide' });
    check(true, '× in one frame hides it in both');
    await page.evaluate(() => document.getElementById('second-frame')?.remove());

    // ---- (h) Document mode: an auto-height frame grows by the strip ----
    await api.post(`/term/sessions/${enc(s1)}/cancel`, {});
    await noteIs({ shown: true, state: 'finished', session: s1 }, 'finished, for Document mode');
    await sh(page, (t, id) => t.setScreenMode(id, 'doc'), screen);
    await page.waitForSelector(`.dcell[data-path="${TILE}"] bx-frame`, { timeout: 10000, state: 'attached' });
    const docSel = `.dcell[data-path="${TILE}"] bx-frame`;
    await waitFor(page, (t, p) => t.frameFor(p)?.testApi().agentNote.shown === true, TILE, { label: 'the strip in Document mode' });
    await sleep(500);
    const gd = await geom(docSel);
    check(gd.note && near(gd.host.h, gd.iframe.h + gd.note.h) && gd.note.y >= gd.iframe.bottom - 0.5 && gd.iframe.h > 60,
      `Document mode: the frame grows by the strip, the page keeps its height (frame ${Math.round(gd.host.h)} = page ${Math.round(gd.iframe.h)} + strip ${Math.round(gd.note?.h)})`);
    await settle(page);
    await shotEl(page, `.dcell[data-path="${TILE}"]`, `tileagentnote-doc-${THEME}`); keep(`tileagentnote-doc-${THEME}`);
    await sh(page, (t, a) => t.setScreenMode(a.id, a.mode), { id: screen, mode: before.mode });
  } finally {
    release();
    await page.unrouteAll({ behavior: 'ignoreErrors' }).catch(() => { }); // (a listing still out through the route is let go: lib unroutedAll)
    for (const s of (await api.get(`/term/sessions?cwd=${enc(TILE)}`)) || []) await api.del(`/term/sessions/${enc(s.id)}`);
    await sh(page, (t, b) => { t.setGeom(() => b.tiles); t.setGridScale(b.scale); return t.flushSave(); }, before).catch(() => { });
    await closeCtx(ctx, page);
  }
  done();
}

module.exports = { tileAgentNote };
