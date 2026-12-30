// hack/ui-harness/passes/docmode.js — Document mode (D187): a screen
// switched to Document reads as rows (one tile each, then a 2-wide row made
// by dragging a card beside another and a 4-wide one from the tile menu); a
// row holding one tile spans the page, even the one a 2-wide row is left
// with, and the handle on the page's right edge limits its width, centred,
// kept with the screen, until two clicks lift it (D193);
// a tall tile grows to its content with no scrollbar inside it, a tile
// pinned to its viewport settles at 480 px and takes a fixed height from
// its handle; the top bar stays put on a scroll down (D247; it used to
// slide away); a phone stacks the rows in reading order; and
// switching back to Canvas shows every tile exactly where it was. The
// screen tabs sit in the top bar on a wide screen and in a row of their own
// on a phone. Run it in both themes (HARNESS_THEME=light); screenshots go
// to $OUT and, with DOC_SHOTS=dir, to that directory too.
const path = require('path');
const { URL, OUT, fs, sleep, login, settle, sh, waitFor, openShell, usePersonalScreen, tileFrame, shot, shotEl, checker, THEME } = require('../lib');

const WS = process.env.WS || '';
const TALL = 'apps/doc-tall', VH = 'apps/doc-vh';
const TILES = [TALL, VH, 'apps/pinned', 'apps/offline', 'apps/reloady', 'apps/deployy', 'apps/leads', 'apps/linky'];
const PAGES = {
  [TALL]: `<!doctype html><meta charset="utf-8"><title>doc-tall</title>
<style>body { margin: 0; padding: 16px 20px; font: 14px/1.5 system-ui, sans-serif; }</style>
<h1>A tall document</h1>
${Array.from({ length: 40 }, (_, i) => `<p>Paragraph ${i + 1}: the tile grows to its content in Document mode, so the page scrolls, not the tile.</p>`).join('\n')}
<p id="end">the end</p>`,
  [VH]: `<!doctype html><meta charset="utf-8"><title>doc-vh</title>
<style>html, body { height: 100%; margin: 0; } body { display: flex; flex-direction: column; font: 14px/1.5 system-ui, sans-serif; }
main { flex: 1; overflow: auto; padding: 12px; }</style>
<main>${Array.from({ length: 60 }, (_, i) => `<div>line ${i + 1} of a document pinned to its viewport (a terminal, a chat)</div>`).join('')}</main>`,
};

async function ensureTiles(ctx, check) {
  for (const p of [TALL, VH]) {
    const r = await ctx.request.post(`${URL}/api/xbin/create`, { data: { path: p, title: p } });
    check(r.ok() || r.status() === 409, `${p} exists (${r.status()})`);
    if (!WS) continue;
    // the create answers before the tile's folder is on disk (a fresh
    // harness workspace): wait for its scaffolded page, then replace it —
    // never write first, or the scaffold's own page could land over ours
    const page = path.join(WS, p, 'index.html');
    for (let i = 0; i < 100 && !fs.existsSync(page); i++) await new Promise((res) => setTimeout(res, 100));
    check(fs.existsSync(page), `${p}'s folder is on disk`);
    fs.writeFileSync(page, PAGES[p]);
  }
}

const copyOut = (name) => {
  const dir = process.env.DOC_SHOTS;
  if (!dir) return;
  fs.mkdirSync(dir, { recursive: true });
  fs.copyFileSync(`${OUT}/${name}.png`, path.join(dir, `${name}.png`));
};
const snap = async (page, name) => { await shot(page, name, { fullPage: false }); copyOut(name); };

const rows = (page) => sh(page, (t) => t.docRows());
const shape = (rs) => rs.map((r) => `${r.cols}:${r.paths.join(',')}`).join(' | ');
const rectIn = (page, sel) => sh(page, (t, sel) => { const r = t.query(sel)?.getBoundingClientRect(); return r ? { x: r.x, y: r.y, w: r.width, h: r.height } : null; }, sel);
const mainScroll = (page, y) => sh(page, (t, y) => { t.query('main').scrollTop = y; }, y);
// a row of one tile spans the whole page (D193)
const fullWidth = async (page, p) => {
  const d = await rectIn(page, '.doc'), c = await rectIn(page, `.dcell[data-path="${p}"]`);
  return !!(d && c && Math.abs(c.w - d.w) <= 1);
};
const rowAction = (page, p, label) => sh(page, (t, [p, label]) => {
  t.tileMenuItems(p).find((x) => x.label === 'Row').items.find((x) => x.label === label).action();
}, [p, label]);

async function docMode(browser) {
  const { check, skip, done } = checker(`doc-mode-${THEME}`);
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1400, height: 900 } });
  const prefs = `${URL}/api/xbin/prefs/layout`;
  const original = await (await ctx.request.get(prefs)).json();
  await ensureTiles(ctx, check);
  if (!WS) skip('no $WS: the tall and viewport-pinned tiles keep their scaffold pages');
  await openShell(page);
  await usePersonalScreen(page);

  // the tabs fold into the top bar on a wide screen
  check(!!(await rectIn(page, '.top .tabs')), 'the screen tabs sit in the top bar');
  const id = await sh(page, (t) => t.addScreen('canvas'));
  await settle(page);
  for (const p of TILES) await sh(page, (t, p) => t.openTile(p), p);
  await waitFor(page, (t, n) => t.openTiles.length === n, TILES.length, { label: 'tiles open' });
  await sh(page, (t) => t.flushSave());
  const canvas = await sh(page, (t) => t.openTiles.map(({ path, x, y, w, h, float }) => ({ path, x, y, w, h, float: float ?? null })));
  await snap(page, `docmode-tabs-folded-${THEME}`);
  await shotEl(page, '.top', `docmode-topbar-${THEME}`); copyOut(`docmode-topbar-${THEME}`);

  // Document mode: one tile per row, in reading order
  await sh(page, (t, id) => t.setScreenMode(id, 'doc'), id);
  await waitSel(page);
  let rs = await rows(page);
  check(rs.length === TILES.length && rs.every((r) => r.cols === 1 && r.paths.length === 1), `one tile per row (${shape(rs)})`);
  check(await fullWidth(page, rs[0].paths[0]), 'a row of one tile spans the whole page');
  check(await sh(page, (t) => t.screenMode) === 'doc', 'the screen says Document');
  check(await sh(page, BAR_SHOWN), 'the top bar stays in its place, above the page (D247: it no longer slides away)');

  // a 2-wide row: drag offline's title bar onto pinned's right edge
  const order = rs.map((r) => r.paths[0]);
  const [a, b] = [order[2], order[3]];
  const head = await rectIn(page, `.dcell[data-path="${b}"] .head`);
  // a's card goes 60 px under the pane's top edge: within 40 px of it a drag
  // scrolls the page (shell-doc.js edgeScroll), away from under the pointer
  const place = async () => {
    await sh(page, (t, a) => { const m = t.query('main'); m.scrollTop += t.query(`.dcell[data-path="${a}"]`).getBoundingClientRect().top - m.getBoundingClientRect().top - 60; }, a);
    await settle(page);
  };
  await place();
  // the rows' cards grow to their documents (Document mode) as those load:
  // measured once a's card has its page and neither moves — on a loaded
  // machine a's card was still its title bar alone (31 px) and the drop
  // landed on its window button, or a row above grew and pushed it from its
  // place (each round puts it back)
  for (const end = Date.now() + 15000; Date.now() < end;) {
    await place();
    const one = [await rectIn(page, `.dcell[data-path="${b}"] .head`), await rectIn(page, `.dcell[data-path="${a}"] .card`)];
    await settle(page);
    const two = [await rectIn(page, `.dcell[data-path="${b}"] .head`), await rectIn(page, `.dcell[data-path="${a}"] .card`)];
    if (two[1] && two[1].h > 60 && JSON.stringify(one) === JSON.stringify(two)) break;
    await sleep(100);
  }
  let head2 = await rectIn(page, `.dcell[data-path="${b}"] .head`);
  let tgt = await rectIn(page, `.dcell[data-path="${a}"] .card`);
  // the rows above can push b's title bar below the window (the passes
  // before this one grow tiles): then the drag starts off-screen — bring
  // b's title bar to the middle (not the bottom edge, where a drag scrolls
  // the page) and drop on the part of a's card still shown
  if (head2 && head2.y + head2.h > await page.evaluate(() => innerHeight) - 120) {
    await sh(page, (t, b) => t.query(`.dcell[data-path="${b}"] .head`).scrollIntoView({ block: 'center' }), b);
    await settle(page);
    head2 = await rectIn(page, `.dcell[data-path="${b}"] .head`);
    tgt = await rectIn(page, `.dcell[data-path="${a}"] .card`);
  }
  if (head2 && tgt) {
    const dropY = Math.min(Math.max(tgt.y, 0) + Math.min(tgt.h / 2, 100), tgt.y + tgt.h - 10);
    // what is under the two points the drag uses (a failure names it)
    const under = await page.evaluate(([p, q]) => [p, q].map(([x, y]) => {
      let e = document.elementFromPoint(x, y);
      while (e?.shadowRoot?.elementFromPoint(x, y) && e.shadowRoot.elementFromPoint(x, y) !== e) e = e.shadowRoot.elementFromPoint(x, y);
      return e ? `${e.localName}${e.className ? '.' + String(e.className).split(' ').join('.') : ''}` : 'nothing';
    }), [[head2.x + 60, head2.y + head2.h / 2], [tgt.x + tgt.w * 0.9, dropY]]);
    await page.mouse.move(head2.x + 60, head2.y + head2.h / 2);
    await page.mouse.down();
    await page.mouse.move(head2.x + 80, head2.y + 10, { steps: 3 });
    await page.mouse.move(tgt.x + tgt.w * 0.9, dropY, { steps: 8 });
    // (the bar is drawn on the frames after the move)
    const mark = await waitFor(page, (t) => !!t.query('.dmark.v'), null, { timeout: 3000, label: 'the drop bar' }).then(() => true, () => false);
    check(mark, `a drop bar shows beside the card while dragging (from ${under[0]} at ${JSON.stringify(head2)} to ${under[1]} at y ${Math.round(dropY)} in ${JSON.stringify(tgt)})`);
    await page.mouse.up();
    await settle(page);
  }
  rs = await rows(page);
  check(rs.some((r) => r.cols === 2 && r.paths.join() === `${a},${b}`), `dragging ${b} beside ${a} makes a 2-wide row (${shape(rs)}; head ${JSON.stringify(head)})`);

  // a 4-wide row from the tile menu: the next tiles are pulled up into it
  const four = rs[rs.findIndex((r) => r.cols === 2) + 1]?.paths[0];
  await sh(page, (t, p) => { const row = t.tileMenuItems(p).find((x) => x.label === 'Row'); row.items.find((x) => x.label === '4 columns').action(); }, four);
  await settle(page);
  rs = await rows(page);
  check(rs.some((r) => r.cols === 4 && r.paths.length === 4), `Row ▸ 4 columns pulls three tiles up (${shape(rs)})`);
  // its cards sit side by side on one line, a quarter of the page each
  const r4 = rs.find((r) => r.cols === 4);
  const rects = [];
  for (const p of r4?.paths ?? []) rects.push(await rectIn(page, `.dcell[data-path="${p}"]`));
  check(rects.length === 4 && rects.every((r) => Math.abs(r.y - rects[0].y) < 1) && rects[1].x > rects[0].x + 100, `the 4-wide row is one line (${JSON.stringify(rects.map((r) => r && [Math.round(r.x), Math.round(r.y), Math.round(r.w)]))})`);

  // the tile a 2-wide row is left with spans the page, not half of it (D193);
  // Row ▸ 2 columns pulls its partner back up
  await rowAction(page, b, 'Move down');
  await settle(page);
  rs = await rows(page);
  check(rs.some((r) => r.cols === 1 && r.paths.join() === a) && await fullWidth(page, a), `the tile left alone in a 2-wide row spans the page (${shape(rs)})`);
  await rowAction(page, a, '2 columns');
  await settle(page);
  rs = await rows(page);
  check(rs.some((r) => r.cols === 2 && r.paths.join() === `${a},${b}`), `Row ▸ 2 columns makes the pair again (${shape(rs)})`);

  // the page width (D193): the handle on the page's right edge narrows it,
  // centred, by twice the distance it moves; the limit is the screen's
  // (kept in its arrange); two clicks on the handle give the full width back
  const pg0 = await rectIn(page, '.doc'), hd = await rectIn(page, '.doc > .dwidth'), mn = await rectIn(page, 'main');
  check(!!hd, 'the page has a width handle on its right edge');
  if (hd) {
    // a point on the handle inside main's visible part, clear of the top
    // bar (fixed over main's top in Document mode): the page may be
    // scrolled, and warning banners above main (D188) push main down
    const x = hd.x + hd.w / 2, y = Math.min(Math.max(hd.y + 10, mn.y + 80), hd.y + hd.h - 10, mn.y + mn.h - 10);
    await page.mouse.move(x, y); await page.mouse.down();
    await page.mouse.move(x - 150, y, { steps: 6 }); await page.mouse.up();
    await settle(page);
    const pg1 = await rectIn(page, '.doc'), lim = await sh(page, (t) => t.arrange?.docWidth ?? 0);
    check(Math.abs(pg1.w - (pg0.w - 300)) <= 3 && Math.abs(lim - pg1.w) <= 2 && Math.abs(pg1.x - pg0.x - 150) <= 3,
      `150 px in narrows the page by 300, centred, and the screen keeps it (${Math.round(pg0.w)} → ${Math.round(pg1.w)} at +${Math.round(pg1.x - pg0.x)}; docWidth ${lim})`);
    await sh(page, (t) => t.flushSave());
    const saved = (await (await ctx.request.get(prefs)).json()).screens?.find((x) => x.id === id)?.arrange?.docWidth;
    check(saved === lim, `the limit is saved with the screen (${saved})`);
    await snap(page, `docmode-width-${THEME}`);
    const hd1 = await rectIn(page, '.doc > .dwidth');
    await page.mouse.click(hd1.x + hd1.w / 2, y); await page.mouse.click(hd1.x + hd1.w / 2, y);
    await settle(page);
    const pg2 = await rectIn(page, '.doc');
    check(!(await sh(page, (t) => t.arrange?.docWidth)) && Math.abs(pg2.w - pg0.w) <= 1, `two clicks on the handle: the full width again (${Math.round(pg2.w)})`);
  }

  // a tall tile grows: no scrollbar inside it
  await sh(page, (t, p) => t.query(`.dcell[data-path="${p}"]`).scrollIntoView({ block: 'start' }), TALL);
  let grown = null;
  try {
    await waitFor(page, (t, p) => (t.frameFor(p)?.getBoundingClientRect().height ?? 0) > 1000, TALL, { timeout: 15000, label: 'the tall tile grows' });
  } catch { /* checked below */ }
  const tf = await tileFrame(page, TALL).catch(() => null);
  if (tf) grown = await tf.evaluate(() => ({ sh: document.scrollingElement.scrollHeight, ch: document.scrollingElement.clientHeight })).catch(() => null);
  const th = await sh(page, (t, p) => Math.round(t.frameFor(p)?.getBoundingClientRect().height ?? 0), TALL);
  check(th > 1000 && grown && grown.sh <= grown.ch + 1, `the tall tile is as tall as its document (frame ${th} px; inside ${JSON.stringify(grown)})`);
  await snap(page, `docmode-grown-${THEME}`);

  // a viewport-pinned tile settles at 480 px; its handle fixes a height; a double-click fits again
  await sh(page, (t, p) => t.query(`.dcell[data-path="${p}"]`).scrollIntoView({ block: 'center' }), VH);
  await sleep(800);
  const vh0 = await sh(page, (t, p) => Math.round(t.frameFor(p)?.getBoundingClientRect().height ?? 0), VH);
  check(Math.abs(vh0 - 480) <= 2, `the viewport-pinned tile settles at 480 px (${vh0})`);
  const dh = await rectIn(page, `.dcell[data-path="${VH}"] .dh`);
  if (dh) {
    await page.mouse.move(dh.x + dh.w / 2, dh.y + dh.h / 2);
    await page.mouse.down();
    await page.mouse.move(dh.x + dh.w / 2, dh.y + dh.h / 2 + 100, { steps: 5 });
    await page.mouse.up();
    await settle(page);
  }
  const fixed = await sh(page, (t, p) => t.openTiles.find((o) => o.path === p)?.doc?.h ?? null, VH);
  const vh1 = await sh(page, (t, p) => Math.round(t.frameFor(p)?.getBoundingClientRect().height ?? 0), VH);
  check(fixed && Math.abs(fixed - 580) <= 3 && Math.abs(vh1 - fixed) <= 2, `the handle sets a fixed height (doc.h ${fixed}, frame ${vh1})`);
  // the handle sits at the cell's bottom edge, 100 px lower since the drag: bring it into
  // view as a person would before clicking it — with the top bar in place (D247) and a
  // longer page it can lie below the fold, where a click lands on nothing
  await sh(page, (t, p) => t.query(`.dcell[data-path="${p}"] .dh`)?.scrollIntoView({ block: 'center' }), VH);
  await settle(page);
  const dh2 = await rectIn(page, `.dcell[data-path="${VH}"] .dh`);
  if (dh2) await page.mouse.dblclick(dh2.x + dh2.w / 2, dh2.y + dh2.h / 2);
  let fit = false;
  for (let i = 0; i < 40 && !fit; i++) { // the fit, not a fixed wait
    fit = !(await sh(page, (t, p) => t.openTiles.find((o) => o.path === p)?.doc?.h ?? null, VH));
    if (!fit) await sleep(100);
  }
  check(fit, `a double-click on the handle fits the content again (the handle at y ${dh2 ? Math.round(dh2.y) : 'none'} of ${page.viewportSize().height})`);

  // the top bar stays put while reading (D247; it used to slide away on a scroll down)
  await page.mouse.move(700, 500);
  await mainScroll(page, 0); await sleep(150);
  await mainScroll(page, 700); await sleep(250);
  check(await sh(page, BAR_SHOWN), 'a scroll down leaves the bar where it is');
  await snap(page, `docmode-top-scrolled-${THEME}`);
  // the rows: a 2-wide and the 4-wide in one view
  const row2 = rs.find((r) => r.cols === 2);
  if (row2) await sh(page, (t, p) => t.query(`.dcell[data-path="${p}"]`).scrollIntoView({ block: 'start' }), row2.paths[0]);
  await page.mouse.move(700, 500); await sleep(300);
  await snap(page, `docmode-rows-${THEME}`);

  // a phone stacks every row, in reading order
  await page.setViewportSize({ width: 400, height: 800 });
  await sleep(400);
  const flat = (await rows(page)).flatMap((r) => r.paths);
  const ph = [];
  for (const p of flat) ph.push(await rectIn(page, `.dcell[data-path="${p}"]`));
  check(ph.every((r, i) => r && Math.abs(r.x - ph[0].x) < 1 && (i === 0 || r.y > ph[i - 1].y)), `a phone stacks the rows in reading order (${ph.map((r) => r && Math.round(r.y)).join(' < ')})`);
  check(!(await rectIn(page, '.top .tabs')) && !!(await rectIn(page, '.tabs')), 'on a phone the tabs are a row of their own');
  await snap(page, `docmode-phone-${THEME}`);
  await page.setViewportSize({ width: 1400, height: 900 });
  await sleep(300);

  // back to Canvas: every tile exactly where it was
  await sh(page, (t, id) => t.setScreenMode(id, 'canvas'), id);
  await settle(page);
  const back = await sh(page, (t) => t.openTiles.map(({ path, x, y, w, h, float }) => ({ path, x, y, w, h, float: float ?? null })));
  const key = (l) => JSON.stringify([...l].sort((p, q) => (p.path < q.path ? -1 : 1)));
  check(key(back) === key(canvas), 'Canvas shows every tile at its old place and size');
  check(!!(await rectIn(page, '.canvas')) && await sh(page, BAR_SHOWN), 'the canvas is back, the bar in its place');

  // an org screen carries its mode for every member, and switching it is
  // no new revision (the seed's Devs HQ; the admin may rename it)
  const os = await sh(page, (t) => t.orgScreens.find((x) => x.name === 'Devs HQ') ?? null);
  const srv = async (sid) => ((await (await ctx.request.get(`${URL}/api/xbin/screens`)).json()).org ?? []).find((x) => x.id === sid);
  if (os) {
    for (const m of ['fixed', 'tiled', 'doc']) { // D193's modes are the screen's too
      await sh(page, (t, [sid, m]) => t.setScreenMode(sid, m), [os.id, m]);
      const on = await srv(os.id);
      check(on?.mode === m && on.rev === os.rev, `an org screen keeps its mode on the server, at the same revision (${on?.mode}, rev ${os.rev} → ${on?.rev})`);
    }
    await sh(page, (t, sid) => t.setScreenMode(sid, 'canvas'), os.id);
    const off = await srv(os.id);
    check(off && !off.mode && off.rev === os.rev, `back to Canvas: no mode stored (${off?.mode ?? 'none'}, rev ${off?.rev})`);
  } else {
    skip('no seeded Devs HQ org screen');
  }

  // tidy: the layout as it was
  await sh(page, (t) => t.flushSave());
  const put = await ctx.request.put(prefs, { data: original, headers: { 'X-Prefs-Writer': 'harness-docmode' } });
  check(put.ok(), `tidy: the original layout back (${put.status()})`);
  await sleep(500);
  await ctx.close();
  done();
}

// the top bar drawn in the page's flow, above <main>, untransformed (D247)
const BAR_SHOWN = (t) => { const b = t.query('.top').getBoundingClientRect(), m = t.query('main').getBoundingClientRect(); return b.top >= 0 && b.height >= 30 && m.top >= b.bottom - 1 && getComputedStyle(t.query('.top')).transform === 'none'; };
// the doc view rendered (a waitSel on the shadow DOM)
async function waitSel(page) {
  await page.waitForSelector('.doc .dcell', { timeout: 10000, state: 'attached' });
  await settle(page);
}

module.exports = { docMode };
