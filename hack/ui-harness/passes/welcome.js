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
// real line, in the real order. Stills of every scene at 1280×800,
// 1600×1000 and 390 px in both themes land in out/welcome-<theme>-<w>-s<n>.png.
// WELCOME_VIDEO=1 also records the whole tour in each theme (out/welcome-video-*),
// which takes a minute a theme and asserts nothing.
const path = require('path');
const { URL, OUT, fs, sleep, sh, login, openShell, tileFrame, checker, log } = require('../lib');

const REPO = path.resolve(__dirname, '../../..');
const read = (p) => fs.readFileSync(path.join(REPO, p), 'utf8');
const PREFS = `${URL}/api/xbin/prefs/layout`;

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

// every scene's still, as the slideshow shows it
async function stills(f, theme, w) {
  await pause(f);
  for (let i = 0; i < 8; i++) {
    await f.click(`.steps .st[data-step="${i}"]`);
    await sleep(150);
    await f.locator('.tour').screenshot({ path: `${OUT}/welcome-${theme}-${w}-s${i + 1}.png` });
  }
  log('wrote', `welcome-${theme}-${w}-s1…8.png`);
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
    const f = await alone(page);
    let s = await until(f, (x) => x.play === 'Pause', 6000, 'the tour starts by itself');
    check(s.step === 'Step 1 of 8' && !s.end, `${theme}: it starts by itself at step 1, the stage in view (${JSON.stringify(s)})`);
    s = await until(f, (x) => x.step === 'Step 2 of 8', 9000, 'it goes on to step 2');
    check(true, `${theme}: scene 1 plays into scene 2`);
    // the last scene, then the end frame — and nothing after it
    await f.click('.steps .st[data-step="7"]');
    s = await tour(f);
    check(s.play === 'Pause' && s.step === 'Step 8 of 8', `${theme}: a marker while it plays plays that scene (${JSON.stringify(s)})`);
    s = await until(f, (x) => x.play === 'Replay', 15000, 'it reaches its end frame');
    check(s.end && s.step === 'Step 8 of 8', `${theme}: it stops at its end frame, Replay and the end panel shown (${JSON.stringify(s)})`);
    await sleep(1500);
    s = await tour(f);
    check(s.play === 'Replay' && s.step === 'Step 8 of 8' && s.running === 0, `${theme}: it never loops: still at the end 1.5 s later, nothing running (${JSON.stringify(s)})`);
    // Replay, Pause
    await f.click('[data-play]');
    s = await tour(f);
    check(s.play === 'Pause' && s.step === 'Step 1 of 8' && !s.end, `${theme}: Replay plays it again from step 1 (${JSON.stringify(s)})`);
    await sleep(800);
    await f.click('[data-play]');
    await sleep(100);
    s = await tour(f);
    check(s.play === 'Play' && s.running === 0, `${theme}: Pause holds it, nothing moving (${JSON.stringify(s)})`);
    // the markers and the keyboard: a slideshow of stills
    await f.click('.steps .st[data-step="2"]');
    s = await tour(f);
    check(s.step === 'Step 3 of 8' && s.current === '2' && s.play === 'Play', `${theme}: a marker while paused shows that scene's still, marked current (${JSON.stringify(s)})`);
    const label = await f.getAttribute('.steps .st[data-step="2"]', 'aria-label');
    check(/^Step 3: /.test(label || ''), `${theme}: a marker says its step in words (${label})`);
    await page.keyboard.press('ArrowRight');
    s = await tour(f);
    check(s.step === 'Step 4 of 8' && s.current === '3', `${theme}: ArrowRight, the next scene (${s.step})`);
    await page.keyboard.press('End');
    check((await tour(f)).step === 'Step 8 of 8', `${theme}: End, the last scene`);
    await page.keyboard.press('Home');
    check((await tour(f)).step === 'Step 1 of 8', `${theme}: Home, the first`);
    await page.keyboard.press('ArrowLeft');
    check((await tour(f)).step === 'Step 1 of 8', `${theme}: ArrowLeft at the first stays there`);
    check(errs.length === 0, `${theme}: no console error from the page (${JSON.stringify(errs)})`);

    if (theme === 'dark') {
      // the drawn menus are the shell's own lines, in its order
      await f.click('.steps .st[data-step="5"]');
      const drawnTile = await f.evaluate(() => [...document.querySelectorAll('.s-menu .mq span, .s-menu .mi .ml')].map((e) => e.textContent.trim()));
      const realTile = await sh(page, (t) => t.tileMenuItems('apps/welcome').flatMap((x) => (x.kind === 'grid' ? x.cells.map((c) => c.label) : x.label ? [x.label] : [])));
      const agentLine = 'Ask my agent about this tile';
      check(read('workspace-template/shell/shell-agent.js').includes(`label: '${agentLine}'`), 'the tile menu\'s agent line is the shell\'s own words');
      const tileOk = inOrder(drawnTile.filter((x) => x !== agentLine).map(plain), realTile.map(plain));
      check(tileOk && drawnTile.indexOf(agentLine) === drawnTile.indexOf('Open full page') + 1,
        `the drawn tile menu is the real one's lines in its order (${JSON.stringify(drawnTile)} in ${JSON.stringify(realTile)})`);
      await f.click('.steps .st[data-step="7"]');
      const drawnCanvas = await f.evaluate(() => [...document.querySelectorAll('.s-menu .mi .ml')].map((e) => e.textContent.trim()));
      const drawnOpen = await f.evaluate(() => ({ find: document.querySelector('.s-sub .minput')?.textContent.trim(), rows: [...document.querySelectorAll('.s-sub .mi .ml')].map((e) => e.textContent.trim()) }));
      const realCanvas = await sh(page, (t) => t.canvasMenuItems().map((x) => x.label).filter(Boolean));
      const realOpen = await sh(page, (t) => t.canvasMenuItems()[0].items);
      check(inOrder(drawnCanvas.map(plain), realCanvas.map(plain)), `the drawn background menu is the real one's lines in order (${JSON.stringify(drawnCanvas)} in ${JSON.stringify(realCanvas)})`);
      check(drawnOpen.find === realOpen[0].placeholder && inOrder(drawnOpen.rows, [...drawnOpen.rows].sort()),
        `Open tile ▸: the find box's words (${drawnOpen.find}) and the tiles by name`);
      await f.click('.steps .st[data-step="6"]');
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
      await f.click('.steps .st[data-step="7"]');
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
    await stills(f, theme, 1280);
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
      check(s.step === 'Step 1 of 8' && !s.phone && s.narrow && (await sideways(fc)) <= 0,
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
      await fc.click('.steps .st[data-step="5"]');
      h = await fc.evaluate(() => document.querySelector('.stage').classList.contains('menued'));
      check(h, 'a marker then shows its still (scene 6: the tile menu)');
      await fc.locator('.stage').screenshot({ path: `${OUT}/welcome-dark-canvas-card-s6.png` });
      await sh(c.page, (t) => t.flushSave());
      await c.ctx.close();
    }

    // ---- a phone: the shell at 390 ----
    {
      const p = await login(browser, 'admin', 'admin', { viewport: { width: 390, height: 844 }, colorScheme: theme, isMobile: true, hasTouch: true });
      const fp = await alone(p.page);
      check((await tour(fp)).phone, `${theme}: the phone's drawing at 390`);
      await stills(fp, theme, 390);
      check((await sideways(fp)) <= 0, `${theme}: no sideways scroll at 390 in the shell`);
      const app = await fp.evaluate(() => { const b = document.getElementById('onphone'); const a = b.querySelector('a'); return { shown: !b.hidden && b.getBoundingClientRect().height > 0, href: a.getAttribute('href'), target: a.target, words: b.textContent.replace(/\s+/g, ' ') }; });
      check(app.shown && app.href === '/xbin/devices?add=1' && app.target === '_blank' && /add a device/.test(app.words) && /Open the xbin app on this phone/.test(app.words),
        `${theme}: a phone's browser in the shell is shown the way to the app (${JSON.stringify(app).slice(0, 160)})`);
      if (theme === 'dark') {
        await fp.click('.steps .st[data-step="5"]');
        const cap6 = await fp.evaluate(() => document.querySelector('.tour-cap p').textContent);
        check(/Press and hold/.test(cap6) && !/Right-click/.test(cap6), `the phone's words: press and hold, not right-click (${cap6})`);
        // the button opens the dock as a page under the top bar, and the agent's button there closes it
        await fp.click('.steps .st[data-step="7"]');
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
    check(s.step === 'Step 1 of 8' && s.playHidden && s.running === 0, `reduced motion: no autoplay, no Play, nothing moving (${JSON.stringify(s)})`);
    await f.click('[data-next]');
    s = await tour(f);
    check(s.step === 'Step 2 of 8' && s.running === 0, `reduced motion: Next step shows the next still, nothing moving (${JSON.stringify(s)})`);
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
        const f = await alone(page);
        await until(f, (x) => x.play === 'Replay', 90000, 'the recorded tour ends');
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
