// hack/ui-harness/passes/welcome.js — the welcome tile (D278), alone on a
// Tiled screen as a new workspace shows it: its tour plays once by itself
// and stops at its end frame; the step markers and the keyboard move
// between scenes; Replay; reduced motion gets stills and no movement; a
// hovered note's picture moves and the others don't; deep links still open
// notes; "Open my workspace agent" (xbin:open-agent) opens the dock — and a
// page's message without the person's click doesn't; on a phone the dock
// leaves the top bar's button to close it; no sideways scroll at 360 and
// 390 px; no console error; both themes. The drawn menus are checked
// against the shell's own (tileMenuItems, canvasMenuItems, modes.js, the
// literals in shell-tabs.js and the agent's words): a line drawn must be a
// real line, in the real order. The motion is held to its rules from
// inside the page, every animation frame (WATCH): the stage, the caption
// and the controls keep their boxes from the first frame (the first 2.5 s
// of autoplay and across every still, at 1280 and 390); no tile named
// welcome is ever drawn; scene 1 starts on an empty screen; the tile
// agent's window shows only once 90 % of the new tile's page is in place;
// the Configure tab shows while the page is part built, its key only dots.
// Stills of every scene at 1280×800, 1600×1000 and 390 px in both themes
// land in out/welcome-<theme>-<w>-s<n>.png.
// WELCOME_VIDEO=1 also records the whole tour in each theme (out/welcome-video-*),
// which takes a minute a theme and asserts nothing but logs each scene's length.
const path = require('path');
const { URL, OUT, fs, sleep, sh, login, openShell, tileFrame, checker, log } = require('../lib');

const REPO = path.resolve(__dirname, '../../..');
const read = (p) => fs.readFileSync(path.join(REPO, p), 'utf8');
const PREFS = `${URL}/api/xbin/prefs/layout`;

// WATCH: added to a context before the tile loads, it records in the welcome
// page, every animation frame from when the tour shows: each box the stage,
// the caption block and the controls had (document coordinates), those of the
// first 2.5 s of playing apart; the first playing frame; when each step began;
// and what the stage drew that the rules forbid.
const WATCH = () => {
  if (!/\/c\/apps\/welcome\//.test(location.pathname)) return;
  const W = window.__tour = { boxes: { stage: {}, cap: {}, ctl: {} }, early: { stage: {}, cap: {}, ctl: {} }, frames: 0, play0: null, poster: null,
    steps: [], welcome: 0, winLow: [], cfg: [], keyBad: [], playing: false };
  const box = (e) => { const r = e.getBoundingClientRect(); return [r.x + scrollX, r.y + scrollY, r.width, r.height].map((v) => Math.round(v)).join(','); };
  const tick = () => {
    const root = document.querySelector('.tour.ready'), st = root?.querySelector('.stage');
    if (st) {
      const now = performance.now(), q = (x) => root.querySelector(x);
      const step = q('.tour-cap .step').textContent, playing = /Pause/.test(q('[data-play]').textContent);
      const shown = [...st.querySelectorAll('.s-tile')].filter((t) => getComputedStyle(t).opacity > 0.01);
      if (!W.poster) W.poster = { step, tiles: shown.length, callouts: st.querySelectorAll('.s-co').length };
      if (playing && !W.play0) W.play0 = { t: now, step, tiles: shown.length, callouts: st.querySelectorAll('.s-co').length };
      if (W.steps.at(-1)?.[0] !== step) W.steps.push([step, Math.round(now)]);
      if (W.play0 && !W.end && /Replay/.test(q('[data-play]').textContent)) W.end = Math.round(now);
      W.frames++;
      W.playing = playing;
      for (const [k, el] of [['stage', st], ['cap', q('.tour-cap')], ['ctl', q('.tour-ctl')]]) {
        const b = `${innerWidth}|${box(el)}`; // (per width of the page: the shell's dock opening narrows the tile)
        W.boxes[k][b] = (W.boxes[k][b] || 0) + 1;
        if (W.play0 && now - W.play0.t <= 2500) W.early[k][b] = (W.early[k][b] || 0) + 1;
      }
      if (st.querySelector('.s-tile[data-t="welcome"], [data-sw="welcome"]') || shown.some((t) => /welcome/.test(t.querySelector('.s-th b')?.textContent || ''))) W.welcome++;
      const parts = [...st.querySelectorAll('.pg [data-part]')], ratio = parts.filter((p) => p.classList.contains('in')).length / parts.length;
      const crm = st.querySelector('.s-tile[data-t="crm"]'), crmShown = shown.includes(crm);
      if (playing && getComputedStyle(st.querySelector('.s-win')).opacity > 0.01 && ratio < 0.9) W.winLow.push(+ratio.toFixed(3));
      const cfg = st.querySelector('.cfgp'), cs = getComputedStyle(cfg);
      if (playing && crmShown && cs.visibility === 'visible' && cs.opacity > 0.01) W.cfg.push(+ratio.toFixed(3));
      const key = st.querySelector('.fld.key .v')?.textContent ?? '';
      if (!/^•*$/.test(key)) W.keyBad.push(key);
    }
    requestAnimationFrame(tick);
  };
  requestAnimationFrame(tick);
};
const watched = (f) => f.evaluate(() => window.__tour);
const kinds = (o) => Object.keys(o);
// one box per width of the page: nothing the tour did moved them
const steady = (o) => kinds(o).length === new Set(kinds(o).map((k) => k.split('|')[0])).size;

// the words of the new tile's page that are drawn but don't fit their box (cut by a box that hides its overflow, or outside the tile)
const clipped = (f) => f.evaluate(() => {
  const card = document.querySelector('.s-tile[data-t="crm"] .s-card'), cr = card.getBoundingClientRect(), bad = [];
  const shown = (el) => { for (let e = el; e && e !== card; e = e.parentElement) { const cs = getComputedStyle(e); if (cs.display === 'none' || cs.visibility !== 'visible' || +cs.opacity < 0.05) return false; } return true; };
  for (const el of card.querySelectorAll('.pg *')) {
    if (!shown(el)) continue;
    const cs = getComputedStyle(el), words = [...el.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim());
    if ((cs.overflowX !== 'visible' || cs.overflowY !== 'visible') && el.textContent.trim() && (el.scrollWidth > el.clientWidth + 1 || el.scrollHeight > el.clientHeight + 1)) bad.push(el.textContent.trim().slice(0, 40));
    if (words) { const r = el.getBoundingClientRect(); if (r.right > cr.right + 1 || r.bottom > cr.bottom + 1 || r.left < cr.left - 1) bad.push(el.textContent.trim().slice(0, 40)); }
  }
  return bad;
});
// xbin's approval at scene 3's still: the buttons that are not inside their sheet (a rule of the new tile's page once reached the sheet's footer)
async function sheetOut(f) {
  await f.click('.steps .st[data-step="2"]');
  await sleep(200);
  return f.evaluate(() => {
    const s = document.querySelector('.stage .s-sheet'), r = s.getBoundingClientRect(), bs = [...s.querySelectorAll('.foot .b')];
    const out = bs.filter((b) => { const q = b.getBoundingClientRect(); return q.width < 1 || q.bottom > r.bottom + 1 || q.right > r.right + 1 || q.left < r.left - 1 || q.top < r.top - 1; }).map((b) => b.textContent);
    return { n: bs.length, sheeted: document.querySelector('.stage').classList.contains('sheeted'), out };
  });
}
// each still shows the control its scene taught: the half-built page and its note, Configure connected, the session's window
async function stillsShow(f, theme, w, check) {
  const at = async (i) => { await f.click(`.steps .st[data-step="${i}"]`); await sleep(120); return f.evaluate(() => {
    const st = document.querySelector('.stage'), pg = st.querySelector('.pg'), parts = [...pg.querySelectorAll('[data-part]')];
    return { noted: pg.classList.contains('noted'), cfg: pg.classList.contains('cfg'), ok: !!st.querySelector('.cfgp .ok.on'),
      key: st.querySelector('.fld.key .v').textContent, addr: st.querySelector('.fld[data-k="cfg-addr"] .v').textContent,
      win: st.classList.contains('wined'), rows: st.querySelectorAll('.s-wrows .r.on').length, tile: !st.querySelector('.s-tile[data-t="crm"]').classList.contains('off'),
      ratio: parts.filter((p) => p.classList.contains('in')).length / parts.length };
  }); };
  const s4 = await at(3), s5 = await at(4), s6 = await at(5);
  check(s4.tile && s4.noted && !s4.cfg && s4.ratio > 0.2 && s4.ratio < 0.6, `${theme} ${w}: scene 4's still: the page half built, all layout, "Not connected" (${JSON.stringify(s4)})`);
  check(s5.tile && s5.cfg && s5.ok && /^•+$/.test(s5.key) && /crm\.example\.com/.test(s5.addr), `${theme} ${w}: scene 5's still: the Configure tab filled in and connected, the key dots (${JSON.stringify(s5)})`);
  check(s6.win && s6.rows >= 5 && s6.ratio >= 0.9, `${theme} ${w}: scene 6's still: the tile agent's session open, its rows shown (${JSON.stringify(s6)})`);
  check((await clipped(f)).length === 0, `${theme} ${w}: no word of the new tile's page cut or outside it (${JSON.stringify(await clipped(f))})`);
  const so = await sheetOut(f);
  check(so.sheeted && so.n === 3 && so.out.length === 0, `${theme} ${w}: scene 3's still: the approval's three buttons sit inside its sheet (${JSON.stringify(so)})`);
}

// a Tiled screen with the welcome tile alone; the tile's document
async function alone(page) {
  await openShell(page);
  await sh(page, (t) => t.addScreen('tiled'));
  await sh(page, (t) => { for (const o of [...t.openTiles]) t.closeTile(o.path); t.openTile('apps/welcome'); return t.flushSave(); });
  const f = await tileFrame(page, 'apps/welcome');
  await f.waitForSelector('.steps .st', { timeout: 15000 });
  return f;
}

// where the tour stands, read from its page
const tour = (f) => f.evaluate(() => {
  const stage = document.querySelector('.stage');
  return {
    step: document.querySelector('.tour-cap .step')?.textContent ?? '',
    play: document.querySelector('[data-play]')?.textContent.trim() ?? '',
    playHidden: !!document.querySelector('[data-play]')?.hidden,
    end: !document.querySelector('.tour-end')?.hidden,
    current: document.querySelector('.steps .st[aria-current="step"]')?.dataset.step ?? null,
    phone: stage.classList.contains('phone'),
    narrow: stage.classList.contains('narrow'),
    running: stage.getAnimations({ subtree: true }).filter((a) => a.playState === 'running').length,
  };
});
async function until(f, pred, ms, label) {
  const end = Date.now() + ms;
  let s;
  while (Date.now() < end) { s = await tour(f); if (pred(s)) return s; await sleep(100); }
  throw new Error(`welcome: ${label} (last: ${JSON.stringify(s)})`);
}
// the page's own horizontal overflow, scrolled to its end
const sideways = (f) => f.evaluate(async () => {
  scrollTo(0, document.documentElement.scrollHeight);
  await new Promise((r) => requestAnimationFrame(r));
  const el = document.documentElement;
  return el.scrollWidth - el.clientWidth;
});
// the welcome notes' pictures: how many animations each one holds
const minis = (f) => f.evaluate(() => [...document.querySelector('welcome-notes').shadowRoot.querySelectorAll('.note.go svg.mini')]
  .map((s) => s.getAnimations({ subtree: true }).length));
const crumb = (f) => f.evaluate(() => document.querySelector('welcome-notes').shadowRoot.querySelector('nav.crumbs .here')?.textContent.trim() ?? '');
const dockOpen = (page) => page.evaluate(() => !!document.querySelector('bx-shell')?.shadowRoot?.querySelector('bx-agent-dock[open]'));
const pause = async (f) => { if ((await tour(f)).play === 'Pause') await f.click('[data-play]'); };

// how many scenes the tour has, read from its markers
const count = (f) => f.$$eval('.steps .st', (b) => b.length);
// every scene's still, as the slideshow shows it; the boxes of the stage, the caption and the controls in each
async function stills(f, theme, w) {
  await pause(f);
  const n = await count(f), seen = new Set();
  for (let i = 0; i < n; i++) {
    await f.click(`.steps .st[data-step="${i}"]`);
    await sleep(150);
    seen.add(JSON.stringify(await f.evaluate(() => ['.stage', '.tour-cap', '.tour-ctl'].map((x) => { const r = document.querySelector(x).getBoundingClientRect(); return [r.x + scrollX, r.y + scrollY, r.width, r.height].map(Math.round); }))));
    await f.locator('.tour').screenshot({ path: `${OUT}/welcome-${theme}-${w}-s${i + 1}.png` });
  }
  log('wrote', `welcome-${theme}-${w}-s1…${n}.png`);
  return { n, boxes: [...seen] };
}

// a is a subsequence of b: every drawn line is a real one, in the real order
const inOrder = (a, b) => { let j = 0; for (const x of a) { while (j < b.length && b[j] !== x) j++; if (j++ >= b.length) return false; } return true; };
const plain = (s) => String(s || '').replace(/…$/, '').trim();

async function welcome(browser) {
  const { check, done } = checker('welcome');
  const shell = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 800 } });
  const original = await (await shell.ctx.request.get(PREFS)).json();
  await shell.ctx.close();

  for (const theme of ['dark', 'light']) {
    // ---- 1280 × 800, the shell, Tiled, the tile alone ----
    const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 800 }, colorScheme: theme });
    const errs = [];
    page.on('pageerror', (e) => errs.push(e.message));
    page.on('console', (m) => { if (m.type() === 'error' && /\/c\/apps\/welcome\//.test(m.location()?.url || '')) errs.push(m.text()); });
    await ctx.addInitScript(WATCH);
    const f = await alone(page);
    const N = await count(f), of = (i) => `Step ${i} of ${N}`;
    check(N === 9, `${theme}: nine scenes (${N})`);
    let s = await until(f, (x) => x.play === 'Pause', 6000, 'the tour starts by itself');
    check(s.step === of(1) && !s.end, `${theme}: it starts by itself at step 1, the stage in view (${JSON.stringify(s)})`);
    s = await until(f, (x) => x.step === of(2), 9000, 'it goes on to step 2');
    check(true, `${theme}: scene 1 plays into scene 2`);
    let w = await watched(f);
    check(w.poster?.tiles === 0 && w.poster?.callouts === 0 && w.play0?.step === of(1) && w.play0?.tiles === 0 && w.play0?.callouts === 0,
      `${theme}: scene 1 starts on an empty screen: no tile, no callout, before and as it plays (${JSON.stringify({ poster: w.poster, play0: w.play0 })})`);
    check(kinds(w.early.stage).length === 1 && kinds(w.early.cap).length === 1 && kinds(w.early.ctl).length === 1,
      `${theme}: the stage, the caption and the controls keep their boxes through the first 2.5 s of autoplay (${JSON.stringify(w.early)})`);
    if (theme === 'dark') {
      // the tile taking shape, connected, its agent shown: played through, watched every frame
      await f.click('.steps .st[data-step="3"]');
      await until(f, (x) => x.step === of(7), 45000, 'scenes 4 to 6 play through');
      w = await watched(f);
      check(w.winLow.length === 0, `the tile agent's window never shows while under 90 % of the page is in place (${JSON.stringify(w.winLow.slice(0, 5))})`);
      check(w.cfg.length > 0 && w.cfg.every((r) => r > 0 && r < 1), `the Configure tab shows while the page is part built, neither empty nor whole (${w.cfg.length} frames, ${Math.min(...w.cfg)}–${Math.max(...w.cfg)})`);
      check(w.keyBad.length === 0, `the API key field never shows anything but dots (${JSON.stringify(w.keyBad.slice(0, 3))})`);
    }
    // the last scene, then the end frame — and nothing after it
    await f.click(`.steps .st[data-step="${N - 1}"]`);
    s = await tour(f);
    check(s.play === 'Pause' && s.step === of(N), `${theme}: a marker while it plays plays that scene (${JSON.stringify(s)})`);
    s = await until(f, (x) => x.play === 'Replay', 15000, 'it reaches its end frame');
    check(s.end && s.step === of(N), `${theme}: it stops at its end frame, Replay and the end panel shown (${JSON.stringify(s)})`);
    await sleep(1500);
    s = await tour(f);
    check(s.play === 'Replay' && s.step === of(N) && s.running === 0, `${theme}: it never loops: still at the end 1.5 s later, nothing running (${JSON.stringify(s)})`);
    // Replay, Pause
    await f.click('[data-play]');
    s = await tour(f);
    check(s.play === 'Pause' && s.step === of(1) && !s.end, `${theme}: Replay plays it again from step 1 (${JSON.stringify(s)})`);
    await sleep(800);
    await f.click('[data-play]');
    await sleep(100);
    s = await tour(f);
    check(s.play === 'Play' && s.running === 0, `${theme}: Pause holds it, nothing moving (${JSON.stringify(s)})`);
    // the markers and the keyboard: a slideshow of stills
    await f.click('.steps .st[data-step="2"]');
    s = await tour(f);
    check(s.step === of(3) && s.current === '2' && s.play === 'Play', `${theme}: a marker while paused shows that scene's still, marked current (${JSON.stringify(s)})`);
    const label = await f.getAttribute('.steps .st[data-step="2"]', 'aria-label');
    check(/^Step 3: /.test(label || ''), `${theme}: a marker says its step in words (${label})`);
    await page.keyboard.press('ArrowRight');
    s = await tour(f);
    check(s.step === of(4) && s.current === '3', `${theme}: ArrowRight, the next scene (${s.step})`);
    await page.keyboard.press('End');
    check((await tour(f)).step === of(N), `${theme}: End, the last scene`);
    await page.keyboard.press('Home');
    check((await tour(f)).step === of(1), `${theme}: Home, the first`);
    await page.keyboard.press('ArrowLeft');
    check((await tour(f)).step === of(1), `${theme}: ArrowLeft at the first stays there`);
    check(errs.length === 0, `${theme}: no console error from the page (${JSON.stringify(errs)})`);

    if (theme === 'dark') {
      // the drawn menus are the shell's own lines, in its order
      await f.click('.steps .st[data-step="6"]');
      const drawnTile = await f.evaluate(() => [...document.querySelectorAll('.s-menu .mq span, .s-menu .mi .ml')].map((e) => e.textContent.trim()));
      const realTile = await sh(page, (t) => t.tileMenuItems('apps/welcome').flatMap((x) => (x.kind === 'grid' ? x.cells.map((c) => c.label) : x.label ? [x.label] : [])));
      const agentLine = 'Ask my agent about this tile';
      check(read('workspace-template/shell/shell-agent.js').includes(`label: '${agentLine}'`), 'the tile menu\'s agent line is the shell\'s own words');
      const tileOk = inOrder(drawnTile.filter((x) => x !== agentLine).map(plain), realTile.map(plain));
      check(tileOk && drawnTile.indexOf(agentLine) === drawnTile.indexOf('Open full page') + 1,
        `the drawn tile menu is the real one's lines in its order (${JSON.stringify(drawnTile)} in ${JSON.stringify(realTile)})`);
      await f.click('.steps .st[data-step="8"]');
      const drawnCanvas = await f.evaluate(() => [...document.querySelectorAll('.s-menu .mi .ml')].map((e) => e.textContent.trim()));
      const drawnOpen = await f.evaluate(() => ({ find: document.querySelector('.s-sub .minput')?.textContent.trim(), rows: [...document.querySelectorAll('.s-sub .mi .ml')].map((e) => e.textContent.trim()) }));
      const realCanvas = await sh(page, (t) => t.canvasMenuItems().map((x) => x.label).filter(Boolean));
      const realOpen = await sh(page, (t) => t.canvasMenuItems()[0].items);
      check(inOrder(drawnCanvas.map(plain), realCanvas.map(plain)), `the drawn background menu is the real one's lines in order (${JSON.stringify(drawnCanvas)} in ${JSON.stringify(realCanvas)})`);
      check(drawnOpen.find === realOpen[0].placeholder && inOrder(drawnOpen.rows, [...drawnOpen.rows].sort()),
        `Open tile ▸: the find box's words (${drawnOpen.find}) and the tiles by name`);
      await f.click('.steps .st[data-step="7"]');
      const drawnTab = await f.evaluate(() => [...document.querySelectorAll('.s-menu .mi .ml')].map((e) => e.textContent.trim()));
      const modes = await import(path.join(REPO, 'workspace-template/shell/modes.js'));
      const layout = Object.values(modes.MODE_INFO).map((m) => m.label);
      const tabs = read('workspace-template/shell/shell-tabs.js'), blocks = read('workspace-template/shell/blocks.js');
      check(inOrder(drawnTab, ['Rename…', 'Add heading', 'Add text', ...layout, 'Close']) && drawnTab.includes('Rename…') && drawnTab.includes('Close')
        && layout.every((l) => drawnTab.includes(l)) && tabs.includes("label: 'Rename…'") && tabs.includes("label: 'Close'") && blocks.includes("label: 'Add heading'") && blocks.includes("label: 'Add text'"),
        `the drawn screen-tab menu is the shell's (${JSON.stringify(drawnTab)}; Layout ${JSON.stringify(layout)})`);
      const chrome = read('web/agent-chrome-words.js'), ws = read('builtin-templates/agent/ws/words.js');
      const words = { 'Create the tile': chrome, 'Waiting for your approval': chrome, 'Ask for changes…': read('web/agent-chrome-words.js') + read('web/bx-agent-approve.js'),
        'Ask for an outcome…': ws, 'Review and start…': ws, 'Allowed once ': ws, 'Your agent wants to create a tile': chrome, 'Start a tile agent in ': chrome,
        'acts without asking': chrome, '<dt>Coding agent</dt>': read('web/bx-agent-approve.js'), '<dt>What it will be told</dt>': read('web/bx-agent-approve.js'),
        '<dt>Name and place</dt>': read('web/bx-agent-approve.js') };
      const missing = Object.entries(words).filter(([w, src]) => !src.includes(w)).map(([w]) => w);
      check(!missing.length, `the agent's words the tour draws are xbin's (${JSON.stringify(missing)} missing)`);

      // the pictures: the hovered note's moves, the others don't
      await f.hover('welcome-notes >> .note.go >> nth=3');
      await sleep(200);
      const m = await minis(f);
      check(m[3] > 0 && m.every((n, i) => i === 3 || n === 0), `a hovered note's picture moves, no other does (${JSON.stringify(m)})`);
      // deep links to notes, as the shell's links set them
      for (const [hash, want] of [['storage/kv', 'kv'], ['rbac', 'roles & grants'], ['agent/approvals', 'it asks first'], ['building/the-button', 'the >_ button']]) {
        await f.evaluate((h) => { location.hash = h; }, hash);
        await sleep(200);
        check(await crumb(f) === want, `#${hash} opens its note (${await crumb(f)})`);
      }
      await f.evaluate(() => { history.replaceState(null, '', location.pathname); dispatchEvent(new HashChangeEvent('hashchange')); });

      // xbin:open-agent: a page's own message opens nothing — not while the person is
      // elsewhere, not once their last click in it has gone cold — and the person's click does
      await page.mouse.click(110, 660); // the sidebar's figures (inert): the shell has the click, the tile not the focus
      await f.evaluate(() => parent.postMessage({ type: 'xbin:open-agent' }, '*'));
      await sleep(600);
      check(!(await dockOpen(page)), 'a page\'s xbin:open-agent while the person works elsewhere opens nothing');
      // (Playwright's evaluate is itself a gesture: the page sends it later, by its own timer —
      // a click's activation lasts 5 s in Chromium)
      await f.click('.tour-cap');
      await f.evaluate(() => { setTimeout(() => parent.postMessage({ type: 'xbin:open-agent' }, '*'), 5600); });
      await sleep(6300);
      check(!(await dockOpen(page)), 'nor once the person\'s last click in the tile has gone cold');
      await f.click(`.steps .st[data-step="${N - 1}"]`);
      await f.click('[data-open-agent]');
      await sleep(1500);
      check(await dockOpen(page), '"Open my workspace agent" opens the dock, as the chip does');
      const about = await page.evaluate(() => document.querySelector('bx-shell').shadowRoot.querySelector('bx-agent-dock')?.context ?? null);
      check(about === null, `…about nothing: the welcome tile isn't made the next message's subject (${JSON.stringify(about)})`);
      await page.click('button.chip.agent');
      await sleep(400);
      check(!(await dockOpen(page)), 'the chip closes it again');
      await f.click('welcome-notes >> .note.featured');
      await f.click('welcome-notes >> .open-agent button');
      await sleep(1500);
      check(await dockOpen(page), 'the workspace agent note\'s button opens it too');
      await page.click('button.chip.agent');
      await f.evaluate(() => { history.replaceState(null, '', location.pathname); dispatchEvent(new HashChangeEvent('hashchange')); });
    }
    const st1280 = await stills(f, theme, 1280);
    check(st1280.boxes.length === 1, `${theme}: at 1280 every scene's still keeps the stage, caption and controls where they were (${JSON.stringify(st1280.boxes)})`);
    w = await watched(f);
    check(steady(w.boxes.stage) && steady(w.boxes.cap) && steady(w.boxes.ctl),
      `${theme}: …and so does everything it did at 1280, played or stepped (${w.frames} frames: ${JSON.stringify(w.boxes)})`);
    check(w.welcome === 0, `${theme}: no tile named welcome is ever drawn on the stage (${w.welcome} frames)`);
    await stillsShow(f, theme, 1280, check);
    check((await sideways(f)) <= 0, `${theme}: no sideways scroll at 1280`);
    await sh(page, (t) => t.flushSave());
    await ctx.close();

    // ---- a wide Tiled screen ----
    {
      const w = await login(browser, 'admin', 'admin', { viewport: { width: 1600, height: 1000 }, colorScheme: theme });
      const fw = await alone(w.page);
      await stills(fw, theme, 1600);
      check(!(await tour(fw)).phone && (await sideways(fw)) <= 0, `${theme}: 1600 × 1000 draws the desktop, no sideways scroll`);
      check(await fw.evaluate(() => document.getElementById('onphone').hidden), `${theme}: on a desk the page says nothing of the phone's app`);
      await sh(w.page, (t) => t.flushSave());
      await w.ctx.close();
    }

    // ---- a Canvas card at its default size (576 × 384): the tour starts there too, drawn
    // as the desktop it is on (the phone's drawing is a phone's, not a narrow tile's) ----
    if (theme === 'dark') {
      const c = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 800 }, colorScheme: theme });
      await openShell(c.page);
      await sh(c.page, (t) => t.addScreen('canvas'));
      await sh(c.page, (t) => { for (const o of [...t.openTiles]) t.closeTile(o.path); t.openTile('apps/welcome'); return t.flushSave(); });
      const fc = await tileFrame(c.page, 'apps/welcome');
      await fc.waitForSelector('.steps .st', { timeout: 15000 });
      const s = await until(fc, (x) => x.play === 'Pause', 6000, 'the tour starts by itself in a Canvas card');
      check(s.step === `Step 1 of ${await count(fc)}` && !s.phone && s.narrow && (await sideways(fc)) <= 0,
        `a Canvas card on a desktop: the tour starts by itself in the desktop's drawing, its sidebar folded, no sideways scroll (${JSON.stringify(s)})`);
      // (sideways() left the page scrolled to its end: the stage is out of sight)
      await sleep(400);
      let h = await tour(fc);
      check(h.play === 'Pause' && h.running === 0, `out of sight it holds — nothing moving — and its button still says Pause (${JSON.stringify(h)})`);
      await fc.click('[data-play]');
      await fc.evaluate(() => scrollTo(0, 0));
      await sleep(400);
      h = await tour(fc);
      check(h.play === 'Play' && h.running === 0, `Pause pressed while it held pauses it: back in sight it stays paused (${JSON.stringify(h)})`);
      await fc.click('.steps .st[data-step="6"]');
      h = await fc.evaluate(() => document.querySelector('.stage').classList.contains('menued'));
      check(h, 'a marker then shows its still (scene 7: the tile menu)');
      await fc.locator('.stage').screenshot({ path: `${OUT}/welcome-dark-canvas-card-s7.png` });
      // the small card's drawing: every still, the words inside their boxes
      for (const i of [3, 4, 5, 8]) {
        await fc.click(`.steps .st[data-step="${i}"]`);
        await sleep(120);
        await fc.locator('.stage').screenshot({ path: `${OUT}/welcome-dark-canvas-card-s${i + 1}.png` });
      }
      check((await clipped(fc)).length === 0, `the small card's drawing clips no word of the new tile's page (${JSON.stringify(await clipped(fc))})`);
      const so = await sheetOut(fc);
      check(so.sheeted && so.n === 3 && so.out.length === 0, `the small card's drawing keeps the approval's three buttons inside its sheet (${JSON.stringify(so)})`);
      await sh(c.page, (t) => t.flushSave());
      await c.ctx.close();
    }

    // ---- a phone: the shell at 390 ----
    {
      const p = await login(browser, 'admin', 'admin', { viewport: { width: 390, height: 844 }, colorScheme: theme, isMobile: true, hasTouch: true });
      await p.ctx.addInitScript(WATCH);
      const fp = await alone(p.page);
      check((await tour(fp)).phone, `${theme}: the phone's drawing at 390`);
      const NP = await count(fp);
      await until(fp, (x) => x.play === 'Pause', 6000, 'the tour starts by itself at 390');
      await sleep(2700);
      let wp = await watched(fp);
      check(wp.play0?.tiles === 0 && wp.play0?.callouts === 0 && kinds(wp.early.stage).length === 1 && kinds(wp.early.cap).length === 1 && kinds(wp.early.ctl).length === 1,
        `${theme}: at 390 it starts on an empty screen, and the stage, the caption and the controls keep their boxes through its first 2.5 s (${JSON.stringify({ play0: wp.play0, early: wp.early })})`);
      if (theme === 'dark') {
        // (the markers brought into view as a person would — Playwright's own scroll centres them, the stage out of sight, and the tour holds)
        await fp.evaluate(() => document.querySelector('.tour-ctl').scrollIntoView({ block: 'nearest' }));
        await fp.click('.steps .st[data-step="3"]');
        await until(fp, (x) => x.step === `Step 7 of ${NP}`, 50000, 'scenes 4 to 6 play through at 390');
        wp = await watched(fp);
        check(wp.winLow.length === 0 && wp.cfg.length > 0 && wp.cfg.every((r) => r > 0 && r < 1) && wp.keyBad.length === 0,
          `at 390 the tile agent's window waits for 90 % of the page, Configure shows while it is part built, the key only dots (${JSON.stringify({ winLow: wp.winLow.slice(0, 3), cfg: wp.cfg.length && [Math.min(...wp.cfg), Math.max(...wp.cfg)], keyBad: wp.keyBad.slice(0, 2) })})`);
      }
      const st390 = await stills(fp, theme, 390);
      wp = await watched(fp);
      check(st390.boxes.length === 1 && steady(wp.boxes.stage) && steady(wp.boxes.cap) && steady(wp.boxes.ctl) && wp.welcome === 0,
        `${theme}: at 390 the boxes never change, played or stepped, and no welcome tile is drawn (${JSON.stringify({ stills: st390.boxes, all: wp.boxes, welcome: wp.welcome })})`);
      await stillsShow(fp, theme, 390, check);
      check((await sideways(fp)) <= 0, `${theme}: no sideways scroll at 390 in the shell`);
      const app = await fp.evaluate(() => { const b = document.getElementById('onphone'); const a = b.querySelector('a'); return { shown: !b.hidden && b.getBoundingClientRect().height > 0, href: a.getAttribute('href'), target: a.target, words: b.textContent.replace(/\s+/g, ' ') }; });
      check(app.shown && app.href === '/xbin/devices?add=1' && app.target === '_blank' && /add a device/.test(app.words) && /Open the xbin app on this phone/.test(app.words),
        `${theme}: a phone's browser in the shell is shown the way to the app (${JSON.stringify(app).slice(0, 160)})`);
      if (theme === 'dark') {
        await fp.click('.steps .st[data-step="6"]');
        const cap7 = await fp.evaluate(() => document.querySelector('.tour-cap p').textContent);
        check(/Press and hold/.test(cap7) && !/Right-click/.test(cap7), `the phone's words: press and hold, not right-click (${cap7})`);
        // the button opens the dock as a page under the top bar, and the agent's button there closes it
        await fp.click(`.steps .st[data-step="${NP - 1}"]`);
        await fp.tap('[data-open-agent]');
        await sleep(1500);
        const geo = await p.page.evaluate(() => {
          const r = document.querySelector('bx-shell').shadowRoot;
          const top = r.querySelector('.top')?.getBoundingClientRect(), dock = r.querySelector('bx-agent-dock[open]')?.getBoundingClientRect();
          return { top: top?.bottom ?? -1, dock: dock?.top ?? null };
        });
        check(geo.dock !== null && geo.dock >= geo.top, `on a phone the dock opens under the top bar (${JSON.stringify(geo)})`);
        await p.page.tap('button.chip.agent');
        await sleep(500);
        check(!(await dockOpen(p.page)), 'and the agent\'s button in the top bar closes it');
      }
      await sh(p.page, (t) => t.flushSave());
      await p.ctx.close();
    }
  }

  // ---- the page on its own at 360 and 390: no sideways scroll ----
  for (const width of [360, 390]) {
    const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width, height: 740 }, isMobile: true, hasTouch: true });
    await page.goto(`${URL}/c/apps/welcome/`);
    await page.waitForSelector('.steps .st');
    await page.click('welcome-notes >> .note.featured');
    const over = await sideways(page.mainFrame());
    check(over <= 0 && (await tour(page.mainFrame())).phone, `${width} px on its own: the phone's drawing, no sideways scroll (${over})`);
    check(await page.evaluate(() => document.getElementById('onphone').hidden), `${width} px on its own (as the app shows it): nothing about adding this phone`);
    await ctx.close();
  }

  // ---- reduced motion: stills only ----
  {
    const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 800 }, reducedMotion: 'reduce' });
    const f = await alone(page);
    await sleep(2500);
    let s = await tour(f);
    const n = await count(f);
    check(s.step === `Step 1 of ${n}` && s.playHidden && s.running === 0, `reduced motion: no autoplay, no Play, nothing moving (${JSON.stringify(s)})`);
    await f.click('[data-next]');
    s = await tour(f);
    check(s.step === `Step 2 of ${n}` && s.running === 0, `reduced motion: Next step shows the next still, nothing moving (${JSON.stringify(s)})`);
    await f.hover('welcome-notes >> .note.go >> nth=2');
    await sleep(200);
    check((await minis(f)).every((n) => n === 0), 'reduced motion: a hovered note\'s picture stays still');
    await sh(page, (t) => t.flushSave());
    await ctx.close();
  }

  // ---- the whole tour on video (WELCOME_VIDEO=1): no assertion ----
  if (process.env.WELCOME_VIDEO) {
    for (const theme of ['dark', 'light']) {
      for (const [w, h, phone] of [[1280, 800, false], [390, 844, true]]) {
        const dir = path.join(OUT, `welcome-video-${theme}-${w}`);
        const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: w, height: h }, colorScheme: theme, recordVideo: { dir, size: { width: w, height: h } }, ...(phone ? { isMobile: true, hasTouch: true } : {}) });
        await ctx.addInitScript(WATCH);
        const f = await alone(page);
        await until(f, (x) => x.play === 'Replay', 100000, 'the recorded tour ends');
        const v = await watched(f), at = v.steps.filter(([st]) => /^Step/.test(st)), t0 = v.play0?.t ?? at[0][1];
        const lens = at.map(([st, a], i) => `${st.replace(/^Step (\d+).*/, '$1')}:${(((at[i + 1]?.[1] ?? v.end) - Math.max(a, t0)) / 1000).toFixed(1)}s`);
        log('scenes', `${theme} ${w}: ${lens.join(' ')}; total ${((v.end - t0) / 1000).toFixed(1)}s`);
        await sleep(1500);
        await sh(page, (t) => t.flushSave());
        await ctx.close();
        log('wrote', dir);
      }
    }
  }

  // tidy: the layout as it was
  const tidy = await login(browser, 'admin', 'admin');
  const put = await tidy.ctx.request.put(PREFS, { data: original, headers: { 'X-Prefs-Writer': 'harness-welcome' } });
  check(put.ok(), `tidy: the original layout back (${put.status()})`);
  await tidy.ctx.close();
  done();
}

module.exports = { welcome };
