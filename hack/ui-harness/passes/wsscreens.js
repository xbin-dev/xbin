// hack/ui-harness/passes/wsscreens.js — a person's workspace agent makes and
// arranges screens as lines of a plan they approve (D362), xbind writes the
// person's layout and keeps a stale save from undoing it (D363), and the
// shell shows the screen after the person's own Apply. A real xbind with
// sandboxes (the agent is a partition of xbin/wsagent); the plans are filed
// with the agent's own credential exactly as its plan_propose sends them
// (wsscreens-kit.js asAgent) — the person's review, Apply and shell are the
// real ones. Parts (HARNESS_PART; unset: all):
//
//   made  — admin. A plan of tile.create and screen.new (Tiled: the new tile
//     beside two stacked ones): xbind's lines, the new screen's line needing
//     the tile's, its outline drawn as an outline (monospace, a line a block,
//     its indents kept) — at 1280 and 430 px, both themes. One Apply: the
//     review closes, the shell shows the new screen (the new tile is not also
//     opened on the screen that was in view), and the three cards are where
//     the arrangement says (measured: side by side, stacked, 2:1). Then
//     screen.layout on the screen in view: the cards move, it stays in view
//     (proposed while the shell's own save that it shows the screen is on
//     its way, in every run: that save is no change the line was not
//     proposed on).
//     Then a phone screen: in the shell's mobile group and editor, and on
//     /xbin/mobile with its cards in order and their sizes.
//   org   — an org's screen: dev1 (the screen's editor) gets a line that
//     starts unticked with its SHARED warning; ticked and applied, the org's
//     screen has the tile and dev1's shell shows it. A member who may not
//     edit gets a line that can't be ticked, and the review says why.
//   old   — a page from before the kinds (its words without them, served in
//     place of xbind's) shows a screen line it can't tick and says why; an
//     Apply that doesn't name the kinds is refused. The person's switch off
//     ("Let my agent see and arrange my screens"): the agent's map has none of
//     their own screens and says why, and a line on one is refused.
//   agent — (isodump: the model's requests kept) the whole way through the
//     agent on the scripted model: the person asks in the dock; the model
//     looks (screens) and proposes a tile.create and a screen.new naming the
//     new tile and an existing one by NAME; the backend sends them as paths
//     (the review's lines and outline say so); the card is in the
//     conversation, the review in the dock's foot; Apply there; the shell
//     shows the screen with the tile, not also opened on the screen the
//     person was on; the decided text the backend sent the model carries the
//     screen's ref, and its next message names it (a look by name). The
//     switch off: the look the model got has none of the person's own
//     screens and names the switch; a line on one comes back refused in
//     words, and no plan is filed.
//   files — (D379) the plan the agent dry-ran, mended in its session file and
//     proposed from it, through the agent on the scripted model: an inline
//     dry run of a tile.create and a screen.new (nothing proposed; kept as
//     plan-1.json), file_edit renaming the screen in the file (the answer:
//     still valid JSON), plan_propose {from: "plan-1.json", dry_run: true}
//     (described again, under the new name), plan_propose {from:
//     "plan-1.json"} — calls that carry no plan. The review in the dock's
//     foot shows the EDITED plan (the screen's new name, never the first);
//     Apply; the shell shows the screen under its new name; one plan was
//     filed; the file is gone once the plan is decided. (Before agent when
//     all parts run: plan-1.json is the conversation's first plan.)
//   stale — (D363 as revised: who has seen a line is decided by reads) a
//     second tab held "editing" (a menu open) through the Apply saves its
//     whole stale layout: the screen the plan made stays, as made, the tab's
//     own edit stands, and the tab has the screen once it reloads. The
//     person's own edits after the Apply, in the tab that applied it (which
//     read the layout after it, with its writer id), stand: the tile the
//     line added, removed, and the screen it made, closed, stay gone after a
//     reload — the order forced by waiting for that tab's own save after it
//     showed the screen. An older shell's D281 race, its requests in its
//     order (a read without a writer id, the Apply, a read under 5 s later,
//     its whole stale layout with the plan's new tile opened on the screen
//     in view): the plan's screen and arrangement survive, the tile is kept.
//     On the rule before the revision the first two edits came back (the
//     bug it fixes).
//
// Screenshots: out/ws-screens-*.png ($WS_SCREENS_SHOTS: copied there too).
'use strict';
const fs = require('fs');
const path = require('path');
const { URL, OUT, login, shot, sh, checker, log, openShell, waitFor, settle, sideView, sleep } = require('../lib');
const W = require('./wsagentpage');
const K = require('./wsscreens-kit');

const PART = process.env.HARNESS_PART || '';
const DLG = K.DLG;
const stamp = Date.now().toString(36).slice(-5);
const near = (a, b, d) => Math.abs(a - b) <= d;

async function keep(page, name, opts) {
  await shot(page, name, { fullPage: false, ...opts });
  const to = process.env.WS_SCREENS_SHOTS;
  if (to) { fs.mkdirSync(to, { recursive: true }); fs.copyFileSync(path.join(OUT, `${name}.png`), path.join(to, `${name}.png`)); }
}

/** two static tiles of the person's own, made for the pass (nothing seeded is in no org and theirs) → their paths. */
async function ownTiles(call, names) {
  const out = [];
  for (const n of names) {
    const p = `apps/wss-${n}-${stamp}`;
    const r = await call('POST', '/create', { path: p, runtime: 'static', title: `${n} ${stamp}` });
    if (r.status !== 200) throw new Error(`creating ${p}: ${r.status} ${r.text.slice(0, 200)}`);
    out.push(p);
  }
  return out;
}

/** the admin's session, their agent on (the scripted model), their shell with the dock open → {ctx, page, call, agent}. */
async function admin(browser, width = 1280) {
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width, height: 900 } });
  const call = W.caller(ctx);
  await W.connectModel(call);
  await W.agentOn(call);
  await W.nothingWaits(call);
  await openShell(page);
  await sh(page, (t) => t.usePersonalScreen());
  const f = await K.openDock(page);
  return { ctx, page, call, f, agent: await K.asAgent('admin') };
}

async function wsScreens(browser) {
  const { check, skip, done } = checker('ws-screens');
  const why = W.noHolder();
  if (why) { skip(`screens a workspace agent arranges: ${why}`); done(); return; }
  const A = await login(browser, 'admin', 'admin');
  const found = await W.snapshot(W.caller(A.ctx));
  await A.ctx.close();
  try {
    if (!PART || PART === 'made') await made(browser, check);
    if (!PART || PART === 'org') await org(browser, check);
    if (!PART || PART === 'old') await old(browser, check);
    if (!PART || PART === 'stale') await stale(browser, check);
    if (!PART || PART === 'files') await files(browser, check);
    if (!PART || PART === 'agent') await viaAgent(browser, check, skip);
  } finally {
    await W.putBackChecked(browser, found, check);
    done();
  }
}

// ---- made: a new Tiled screen, its arrangement on the page; an arrangement of the screen in view; a phone screen ----
async function made(browser, check) {
  const { ctx, page, call, agent } = await admin(browser);
  try {
    const [a, b] = await ownTiles(call, ['a', 'b']);
    const n = `apps/wss-new-${stamp}`, name = `Sales ${stamp}`;
    const was = await K.active(page);
    const P = await K.propose(agent, 'A sales screen', [
      { kind: 'tile.create', args: { template: 'starter', path: n }, why: 'the notes the screen is for' },
      { kind: 'screen.new', args: { name, layout: { row: [{ tile: n, size: 2 }, { col: [a, b] }] } }, why: 'the new tile beside the two it goes with' }]);
    check(P.status === 200 && P.set && P.set.items.length === 2, `the plan is filed (${P.status} ${P.status === 200 ? '' : P.text.slice(0, 200)})`);
    const it = P.set.items[1];
    check(it.kind === 'screen.new' && it.line === `Add the screen “${name}” to your screens: Tiled, 3 tiles` && JSON.stringify(it.needs) === '[1]' && !it.warnings && !it.admin && !it.needsAdmin,
      `xbind's line: the person's own new screen, needing the tile's line, no warning (${it.line} ${JSON.stringify(it.needs)})`);
    const want = ['Side by side:', `${n} (size 2)`, 'One above the other:', a, b];
    const lines = String(it.afterText || '').split('\n');
    check(JSON.stringify(lines.map((l) => l.trim())) === JSON.stringify(want) && lines[1].startsWith('  ') && lines[3].startsWith('    '), `its afterText is the arrangement as an outline (${JSON.stringify(it.afterText)})`);

    await K.review(page, P.set.id);
    const l2 = await K.lineOf(page, 2);
    check(l2 === it.line && (await K.ticks(page)) === '1+ 2+', `the review: xbind's line, both lines ticked — the person's own screen, no warning (${await K.ticks(page)})`);
    const t2 = await K.itemText(page, 2);
    check(/new screen/i.test(t2) && /needs\s*1/.test(t2), `…its verb "New screen", needing line 1 (${t2.slice(0, 200)})`);
    const ol = await K.outline(page, 2);
    check(ol.length === 5 && JSON.stringify(ol.map((o) => o.text)) === JSON.stringify(want) && ol.every((o) => o.block && /Mono|monospace/i.test(o.font)),
      `the outline drawn a line a block, in the monospace face (${JSON.stringify(ol.map((o) => [o.text, o.font.split(',')[0]]))})`);
    check(ol[0].pad < ol[1].pad && ol[1].pad === ol[2].pad && ol[2].pad < ol[3].pad && ol[3].pad === ol[4].pad && ol.every((o) => o.indent < 0),
      `…its indents kept as indents, a long line hanging under its own text (${ol.map((o) => `${o.pad}/${o.indent}`).join(' ')})`);
    await K.themes(page, (s) => keep(page, `ws-screens-review-${s}`));
    // the dock's width: the review at 430 px, where a long outline line wraps under its own text
    await page.setViewportSize({ width: 430, height: 900 });
    await settle(page);
    const narrow = await K.outline(page, 2);
    check(narrow.length === 5 && narrow.every((o) => o.block) && narrow[3].pad > narrow[1].pad, `at 430 px the outline keeps its lines and indents (${narrow.map((o) => `${o.pad}:${Math.round(o.h)}`).join(' ')})`);
    await K.themes(page, (s) => keep(page, `ws-screens-review-430-${s}`));
    await page.setViewportSize({ width: 1280, height: 900 });
    await settle(page);

    // ---- one Apply: the screen appears, the shell shows it, the cards where the arrangement says ----
    // (the save that says the shell shows it stays on its way until the agent's next plan is in: an agent that proposes at once)
    const save = await K.holdSave(page, (l) => (l.screens || []).some((x) => x.id === l.active && x.name === name));
    const res = await K.apply(page, 'admin');
    check(res.results === 'applied applied', `both lines applied (${res.results}: ${res.text.slice(0, 200)})`);
    await K.closed(page);
    const sets = ((await call('GET', `/delegate/changesets/${P.set.id}`)).data) || {};
    const ref = (((sets.items || [])[1] || {}).out || {}).screen || '';
    const id = ref.replace(/^me\//, '');
    check(/^me\/[^/]+$/.test(ref), `the applied line says which screen it made (${ref})`);
    await waitFor(page, (t, i) => t.activeScreen === i, id, { timeout: 20000, label: 'the shell shows the new screen' });
    const sc = await K.screenOf(page, id);
    check(sc && sc.name === name && sc.mode === 'tiled' && JSON.stringify(sc.tiles.map((x) => x.path).sort()) === JSON.stringify([n, a, b].sort()),
      `the shell shows the screen the Apply made: "${name}", Tiled, its three tiles (${JSON.stringify(sc && { name: sc.name, mode: sc.mode, tiles: sc.tiles.map((x) => x.path) })})`);
    const prev = await K.screenOf(page, was);
    check(prev && !prev.tiles.some((x) => x.path === n), `the new tile is not also opened on the screen that was in view (D281's hook: a screen line places it) (${prev && prev.tiles.map((x) => x.path).join(',')})`);
    await waitFor(page, (t, ps) => ps.every((p) => !!t.query(`.ttile[data-path="${p}"]`)), [n, a, b], { timeout: 30000, label: 'the three cards are drawn' });
    const bx = await K.boxes(page, [n, a, b]);
    const [N, Ab, Bb] = [bx[n], bx[a], bx[b]];
    check(N.x + N.w <= Ab.x + 2 && N.x + N.w <= Bb.x + 2, `the new tile is left of the two (${JSON.stringify(bx)})`);
    check(near(Ab.x, Bb.x, 2) && near(Ab.w, Bb.w, 2) && Ab.y + Ab.h <= Bb.y + 2 && near(Ab.h, Bb.h, 4), `${a} above ${b}, the same width and height`);
    check(near(N.y, Ab.y, 2) && near(N.y + N.h, Bb.y + Bb.h, 2), 'the new tile as tall as the two together');
    check(near(N.w / Ab.w, 2, 0.15), `the size ratio 2:1 within 7 % (${(N.w / Ab.w).toFixed(2)})`);
    await K.themes(page, (s) => keep(page, `ws-screens-applied-${s}`));

    // ---- screen.layout on the screen in view, proposed before the shell's own save of it landed: the cards move, the screen stays in view ----
    await save.sent;
    const L = await K.propose(agent, 'Put the new tile under the two', [
      { kind: 'screen.layout', args: { screen: ref, layout: { col: [{ row: [a, b] }, n] } }, why: 'the notes under the two' }]);
    check(L.status === 200 && L.set && /^Arrange your screen “.+”: rearranges it$/.test(L.set.items[0].line), `screen.layout's line (${L.status} ${L.set && L.set.items[0].line})`);
    const flushed = sh(page, (t) => t.flushSave()).then(() => save.order.push('flushed'));
    await page.evaluate(() => 0); // (a flush that doesn't wait for the save has answered by now)
    save.land();
    await flushed;
    check(save.order.join(' ') === 'landed flushed', `flushSave waits for a save that is on its way already (${save.order.join(' ')})`);
    const pref = (await call('GET', '/prefs/layout')).data || {};
    const saved = (pref.screens || []).find((x) => x.id === id);
    check(saved && saved.mode === 'tiled' && pref.active === id, `the layout holds the screen, and the shell's own save after it (the screen in view) stood (${pref.active})`);
    await K.review(page, L.set.id);
    check((await K.ticks(page)) === '1+' && (await K.outline(page, 1, 'before')).length === 5 && (await K.outline(page, 1, 'after')).length === 5, 'its review: ticked, the arrangement before and after as outlines');
    await K.themes(page, (s) => keep(page, `ws-screens-layout-review-${s}`));
    const moved = await K.apply(page, 'admin');
    check(moved.results === 'applied', `applied: that the shell shows the screen is no change of it (${moved.results}: ${moved.text.slice(0, 200)})`);
    await K.closed(page);
    await waitFor(page, (t, a2) => { const r = (p) => t.query(`.ttile[data-path="${p}"]`)?.getBoundingClientRect(); const A2 = r(a2.a), N2 = r(a2.n); return A2 && N2 && N2.y >= A2.y + A2.height - 2; },
      { a, n }, { timeout: 20000, label: 'the cards move where the new arrangement says' });
    const bx2 = await K.boxes(page, [n, a, b]);
    check(near(bx2[a].y, bx2[b].y, 2) && bx2[a].x + bx2[a].w <= bx2[b].x + 2 && bx2[n].y >= bx2[a].y + bx2[a].h - 2 && near(bx2[n].w, bx2[a].w + bx2[b].w, 12) && (await K.active(page)) === id,
      `the two side by side above the new tile, the screen still in view (${JSON.stringify(bx2)})`);

    // ---- a phone screen ----
    // (the editor's module comes late, always: the layout sync has the screen well before the shell shows it — the order
    // that once let the pass read the editor too early, now every run's)
    await ctx.route('**/vendor/bx-mobile-screen.js', async (r) => { await sleep(1500); await r.continue(); });
    const ph = `On call ${stamp}`;
    const M = await K.propose(agent, 'A phone screen', [{ kind: 'screen.new', args: { name: ph, phone: true, layout: [b, { tile: a, span: 6, rows: 2 }] }, why: 'the two on the phone' }]);
    const m1 = (M.set && M.set.items[0]) || {};
    check(M.status === 200 && m1.line === `Add the phone screen “${ph}” to your screens: 2 cards`, `the phone screen's line (${M.status} ${m1.line || M.text.slice(0, 200)})`);
    await K.review(page, M.set.id);
    await K.themes(page, (s) => keep(page, `ws-screens-phone-review-${s}`));
    check((await K.apply(page, 'admin')).results === 'applied', 'applied');
    await K.closed(page);
    const mref = ((((await call('GET', `/delegate/changesets/${M.set.id}`)).data || {}).items || [])[0] || {}).out || {};
    const mid = String(mref.screen || '').replace(/^me\//, '');
    await waitFor(page, (t, i) => t.mobileScreens.some((s) => s.id === i), mid, { timeout: 20000, label: 'the shell\'s mobile group lists the phone screen' });
    await sideView(page, 'mobile');
    const row = await page.locator(`bx-shell bx-side [data-mobile="${mid}"]`).innerText().catch(() => '');
    check(row.includes(ph), `the sidebar's Mobile screens group lists it (${row})`);
    // (the layout sync has the screen as soon as xbind's event comes; the shell shows it once the review has closed and its
    // own read is in, then the editor module loads: read the editor only then — it was read too early once, 1 run in 5)
    let shown = true;
    await waitFor(page, (t, i) => t.mobileOpen === i && (t.mobileEditor()?.cards.length ?? 0) === 2, mid, { timeout: 20000, label: 'the shell shows the phone screen in its editor' }).catch(() => { shown = false; });
    check(shown && (await sh(page, (t) => t.mobileOpen)) === mid, `the shell shows the phone screen the Apply made, in its editor (${await sh(page, (t) => t.mobileOpen)})`);
    const cards = await sh(page, (t) => t.mobileEditor()?.cards.map((c) => `${c.path}:${c.span}x${c.rows}`) || []);
    const lay = (((await call('GET', '/prefs/layout')).data || {}).screens || []).find((s) => s.id === mid) || {};
    const want2 = (lay.tiles || []).slice().sort((x, y) => x.mobile.i - y.mobile.i).map((t) => `${t.path}:${t.mobile.span}x${t.mobile.rows}`);
    check(cards.length === 2 && cards[0].startsWith(`${b}:`) && cards[1].startsWith(`${a}:6x`) && JSON.stringify(cards) === JSON.stringify(want2),
      `…its cards in the plan's order with their sizes, as the layout holds them (${cards.join(' ')} / ${want2.join(' ')})`);
    await K.themes(page, (s) => keep(page, `ws-screens-phone-shell-${s}`));
    const C = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 900 } });
    try {
      await C.page.goto(`${URL}/xbin/mobile#${mid}`);
      await C.page.waitForSelector('bx-mobile-page bx-mobile-screen .card', { timeout: 20000 });
      const onPage = await C.page.$$eval('bx-mobile-page bx-mobile-screen .card', (els) => els.map((e) => e.dataset.path));
      const listed = await C.page.locator(`bx-mobile-page .list .it[data-screen="${mid}"]`).count();
      check(listed === 1 && JSON.stringify(onPage) === JSON.stringify([b, a]), `/xbin/mobile lists it, its cards in order (${onPage.join(' ')})`);
      await K.themes(C.page, (s) => keep(C.page, `ws-screens-phone-page-${s}`));
    } finally { await C.ctx.close(); }
  } finally {
    await sh(page, (t) => t.flushSave()).catch(() => {});
    await ctx.close();
  }
}

// ---- org: the screen's editor ticks and applies a line on it; a member who may not edit sees why ----

/** a person's shell, dock open, and their agent's own credential → {ctx, page, call, agent}. */
async function person(browser, user, pass) {
  const { ctx, page } = await login(browser, user, pass, { viewport: { width: 1280, height: 900 } });
  await openShell(page);
  await sh(page, (t) => t.usePersonalScreen());
  await K.openDock(page);
  return { ctx, page, call: W.caller(ctx), agent: await K.asAgent(user) };
}

async function org(browser, check) {
  const A = await login(browser, 'admin', 'admin');
  const call = W.caller(A.ctx);
  const member = `wssm${stamp}`;
  let D, M;
  try {
    await W.connectModel(call);
    await W.agentOn(call);
    const mk = await call('POST', '/users', { id: member, name: 'Screens Member', role: 'user', password: 'memberpass123', orgs: [{ org: 'sales', level: 'write' }] });
    if (mk.status !== 200) throw new Error(`making ${member}: ${mk.status} ${mk.text.slice(0, 200)}`);
    for (const u of ['dev1', member]) await call('PUT', '/access', { tile: W.AGENT, kind: 'user', id: u, level: 'read' }); // (their workspace agent)
    const scr = (await call('GET', '/screens')).data || {};
    const hq = (scr.org || []).find((x) => x.org === 'devs' && x.name === 'Devs HQ'), board = (scr.org || []).find((x) => x.org === 'sales' && x.name === 'Sales board');
    if (!hq || !board) throw new Error(`the seeded org screens: ${JSON.stringify((scr.org || []).map((x) => x.name))}`);

    // dev1 may edit Devs HQ (its edit knob: write): the line is theirs, with the warning that the org sees it
    D = await person(browser, 'dev1', 'devpass123');
    const add = 'apps/focusy';
    const P = await K.propose(D.agent, 'Focus on the Devs screen', [{ kind: 'screen.layout', args: { screen: `org/devs/${hq.id}`, layout: [...hq.tiles.map((t) => t.path), add] }, why: 'the team asked' }]);
    const it = (P.set && P.set.items[0]) || {};
    check(P.status === 200 && it.line === `Arrange the screen “Devs HQ” of Devs: adds ${add}` && (it.warnings || []).some((w) => /^SHARED: everyone in Devs sees this screen/.test(w)) && !it.needsAdmin,
      `an org screen's line: xbind's sentence, its SHARED warning, the editor's own to apply (${P.status} ${it.line || P.text.slice(0, 200)} ${JSON.stringify(it.warnings)})`);
    await K.review(D.page, P.set.id);
    check((await K.ticks(D.page)) === '1-' && await D.page.locator(`${DLG} .item[data-n="1"] [data-warning="SHARED"]`).count() === 1, `…starts unticked, its warning shown (${await K.ticks(D.page)})`);
    const notes = await D.page.$$eval(`${DLG} .item[data-n="1"] [data-note]`, (els) => els.map((e) => `${e.dataset.note}: ${e.innerText.replace(/\s+/g, ' ')}`));
    check(notes.length === 1 && /^NOTE: .*its mode places the tiles/i.test(notes[0]), `…and xbind's note that the screen's mode places the tiles, drawn as a note, not a warning (${notes.join(' | ')})`);
    await K.themes(D.page, (s) => keep(D.page, `ws-screens-org-review-${s}`));
    await D.page.check(`${DLG} .item[data-n="1"] input`);
    check((await K.ticks(D.page)) === '1+', 'the editor ticks it');
    check((await K.apply(D.page, 'devpass123')).results === 'applied', 'applied, as dev1');
    await K.closed(D.page);
    const after = (((await D.call('GET', '/screens')).data || {}).org || []).find((x) => x.id === hq.id) || {};
    check((after.tiles || []).some((t) => t.path === add) && after.rev > hq.rev, `the org's screen has ${add}, at a new revision (${(after.tiles || []).map((t) => t.path).join(',')} rev ${after.rev})`);
    await waitFor(D.page, (t, i) => t.activeScreen === i, hq.id, { timeout: 20000, label: 'dev1\'s shell shows the org screen the Apply arranged' });
    check(true, 'dev1\'s shell shows the org\'s screen the Apply arranged');

    // a member of Sales who may not edit its board (edit: admins): the line can't be ticked, and the review says why
    M = await person(browser, member, 'memberpass123');
    const Q = await K.propose(M.agent, 'Clear the Sales board', [{ kind: 'screen.layout', args: { screen: `org/sales/${board.id}`, layout: [] }, why: 'asked' }]);
    const q = (Q.set && Q.set.items[0]) || {};
    check(Q.status === 200 && q.needsAdmin === true, `a member who may not edit it: the line needs an admin (${Q.status} ${q.line || Q.text.slice(0, 200)} needsAdmin=${q.needsAdmin})`);
    await K.review(M.page, Q.set.id);
    const ml = await K.lineOf(M.page, 1);
    // (a line only an admin may apply is described to an admin; of a shared screen the person sees, they read xbind's sentence — the screen by its name, never its raw ref)
    check(ml.startsWith(`Arrange the screen “${board.name}”`) && !ml.includes(`org/sales/${board.id}`) && /Arrange/.test(await K.itemText(M.page, 1)), `…the person's review names the screen by its name, and the kind (${ml})`);
    const why = await M.page.locator(`${DLG} .item[data-n="1"] [data-admin]`).getAttribute('data-tip').catch(() => '');
    check((await K.ticks(M.page)) === '1-' && await M.page.$eval(`${DLG} .item[data-n="1"] input`, (e) => e.disabled) && /^Takes an admin’s rights/.test(why),
      `…unticked, can't be ticked, and says why (${why})`);
    await K.themes(M.page, (s) => keep(M.page, `ws-screens-org-member-${s}`));
  } finally {
    for (const X of [D, M]) if (X) { await sh(X.page, (t) => t.flushSave()).catch(() => {}); await X.ctx.close(); }
    await call('DELETE', `/users/${member}`).catch(() => {});
    await A.ctx.close();
  }
}

// ---- old: a page from before the kinds; the person's switch off ----
async function old(browser, check) {
  const { ctx, page, call, agent } = await admin(browser);
  try {
    const [a] = await ownTiles(call, ['o']);
    // a page whose words are from before the screen kinds: xbind's own module, served without them
    await ctx.route('**/vendor/agent-plan-words.js', async (route) => {
      const r = await route.fetch();
      const body = (await r.text()).replace(/,\s*'screen\.new', 'screen\.layout', 'screen\.set'/g, '');
      await route.fulfill({ response: r, body });
    });
    await page.reload();
    await page.waitForSelector('bx-shell');
    await K.openDock(page);
    const P = await K.propose(agent, 'An old page', [{ kind: 'screen.new', args: { name: `Old ${stamp}`, layout: [a] }, why: 'w' }]);
    check(P.status === 200, `filed (${P.status} ${P.text.slice(0, 160)})`);
    await K.review(page, P.set.id);
    const why = await page.locator(`${DLG} .item[data-n="1"] [data-why]`).innerText().catch(() => '');
    check((await K.ticks(page)) === '1-' && await page.$eval(`${DLG} .item[data-n="1"] input`, (e) => e.disabled) && (await page.getAttribute(`${DLG} .item[data-n="1"]`, 'data-line')) === 'unknown' && /^This page is out of date: reload it to review this/.test(why),
      `an older page shows the screen line, can't tick it, and says why (${why})`);
    await K.themes(page, (s) => keep(page, `ws-screens-old-page-${s}`));
    const oldKnows = ['access.set', 'builtin.update', 'tile.import', 'import.update', 'import.settings', 'import.attach', 'import.detach', 'tile.disable', 'tile.delete', 'notes'];
    const ap = await call('POST', `/delegate/changesets/${P.set.id}/approve`, { items: [1], knows: oldKnows });
    check(ap.status === 409, `an Apply whose knows lacks the kinds is refused (${ap.status} ${ap.text.slice(0, 160)})`);
    await call('POST', `/delegate/changesets/${P.set.id}/reject`, {});
    await ctx.unroute('**/vendor/agent-plan-words.js');

    // the person's switch off: the map has none of their own screens, and says why; a line on one is refused
    const own = (m) => ((m.data || {}).screens || []).filter((x) => x.for === 'me');
    const m0 = await agent('GET', '/delegate/map');
    check(m0.status === 200 && own(m0).length >= 1 && !(m0.data || {}).ownScreensOff, `on (the default): the agent's map has the person's own screens (${own(m0).map((x) => x.ref).join(',')})`);
    const off = await call('PUT', '/agent/prefs', { screens: false });
    check(off.status === 200, `the switch turned off (${off.status})`);
    const m1 = await agent('GET', '/delegate/map');
    check(m1.status === 200 && own(m1).length === 0 && (m1.data || {}).ownScreensOff === true && ((m1.data || {}).screens || []).some((x) => x.for !== 'me'),
      `off: none of their own screens, the map says they are switched off, the shared ones stay (${JSON.stringify(((m1.data || {}).screens || []).map((x) => x.ref))})`);
    const R = await K.propose(agent, 'Off', [{ kind: 'screen.new', args: { name: `Off ${stamp}`, layout: [a] } }]);
    check(R.status === 400 && /your person switched off "Let my agent see and arrange my screens"/.test(String((R.set && R.set.error) || (JSON.parse(R.text || '{}').error) || '')), `…a line on their screens is refused in words the agent passes on (${R.status} ${R.text.slice(0, 200)})`);
    await call('PUT', '/agent/prefs', { screens: null });
    check(own(await agent('GET', '/delegate/map')).length >= 1, 'on again: the map has them again');
  } finally {
    await call('PUT', '/agent/prefs', { screens: null }).catch(() => {});
    await ctx.close();
  }
}

// ---- stale: what xbind does to a save made in ignorance of a line (D363 as revised; workspace.md §Screens a plan writes) ----
const KNOWS = ['access.set', 'builtin.update', 'tile.import', 'import.update', 'import.settings', 'import.attach', 'import.detach', 'tile.disable', 'tile.delete', 'screen.new', 'screen.layout', 'screen.set', 'notes'];
const layoutOf = async (call) => (await call('GET', '/prefs/layout')).data || {};
const leaves = (t) => (!t ? [] : t.leaf !== undefined ? [t.leaf] : [...leaves(t.a), ...leaves(t.b)]);
// the shell's own save once it has shown the screen its Apply made (agent-follow.js): a step that edits after an Apply
// waits for it, so the tab's follow-up never races the person's edit (the order forced, not waited out)
const followed = (page) => page.waitForResponse((r) => r.url().endsWith('/api/xbin/prefs/layout') && r.request().method() === 'PUT', { timeout: 30000 });
const outOf = async (call, setId, n) => String(((((((await call('GET', `/delegate/changesets/${setId}`)).data || {}).items || [])[n - 1]) || {}).out || {}).screen || '');

async function stale(browser, check) {
  const { ctx, page, call, agent } = await admin(browser);
  page.on('dialog', (d) => d.accept()); // (closing a screen with tiles asks first)
  let B;
  try {
    const [a, b, c] = await ownTiles(call, ['sa', 'sb', 'sc']);
    const home = await K.active(page);

    // ---- 1. a second tab of the person's, held "editing" (a menu open) through the Apply, saves its whole stale layout ----
    B = await ctx.newPage();
    await B.goto(`${URL}/`);
    await B.waitForSelector('bx-shell');
    await waitFor(B, (t, h) => t.screens.length > 0 && t.activeScreen === h, home, { timeout: 15000, label: 'the second tab is up, on the same screen' });
    await sh(B, (t) => t.openCanvasMenu({ x: 300, y: 300 }));
    check(await sh(B, (t) => t.menuOpen), 'the second tab is held: a menu is open there (layout-sync.js: no reload while it is)');
    const name = `Stale ${stamp}`;
    const P = await K.propose(agent, 'A screen while another tab edits', [{ kind: 'screen.new', args: { name, layout: { row: [a, b] } }, why: 'w' }]);
    await K.review(page, P.set.id);
    const f1 = followed(page);
    check((await K.apply(page, 'admin')).results === 'applied', 'applied in the first tab');
    await K.closed(page);
    const id = (await outOf(call, P.set.id, 1)).replace(/^me\//, '');
    await waitFor(page, (t, i) => t.activeScreen === i, id, { timeout: 20000, label: 'the first tab shows the screen' });
    await f1;
    check(!(await sh(B, (t, i) => t.screens.some((x) => x.id === i), id)) && await sh(B, (t) => t.menuOpen), 'the second tab has not reloaded: the menu still holds it');
    // its edit (a tile off the screen it shows), saved while the menu holds any reload: its whole layout, without the new screen
    const gone = await sh(B, (t) => t.openTiles[t.openTiles.length - 1].path);
    const put = B.waitForResponse((r) => r.url().endsWith('/api/xbin/prefs/layout') && r.request().method() === 'PUT', { timeout: 15000 });
    await sh(B, (t) => t.setGeom((ts) => ts.slice(0, -1)));
    const sent = await put;
    const body = JSON.parse(sent.request().postData() || '{}');
    check(sent.status() === 200 && !(body.screens || []).some((x) => x.id === id), `the stale save went: its body has no ${name} (${sent.status()})`);
    let lay = await layoutOf(call);
    const made = (lay.screens || []).find((x) => x.id === id);
    const homeNow = (lay.screens || []).find((x) => x.id === home) || { tiles: [] };
    check(made && made.mode === 'tiled' && JSON.stringify(leaves(made.arrange && made.arrange.tiling)) === JSON.stringify([a, b]) && !homeNow.tiles.some((t) => t.path === gone),
      `xbind kept the screen the plan made, as it made it, and the second tab's own edit stands (${made && JSON.stringify(leaves(made.arrange && made.arrange.tiling))}; ${gone} off ${home})`);
    await sh(B, (t) => t.closeMenu());
    await waitFor(B, (t, i) => t.screens.some((x) => x.id === i), id, { timeout: 20000, label: 'the second tab, its edit over, reloads and has the screen' });
    check(true, 'the stale tab shows the screen once it reloads (among its tabs)');
    await K.themes(B, (s) => keep(B, `ws-screens-stale-tab-${s}`));
    await B.close();
    B = null;

    // ---- 2. the person's own edits after the Apply stand (in the tab that applied it, which read the layout after it) ----
    const L = await K.propose(agent, 'Add the third', [{ kind: 'screen.layout', args: { screen: `me/${id}`, layout: { row: [a, b, c] } }, why: 'w' }]);
    await K.review(page, L.set.id);
    const f2 = followed(page);
    check((await K.apply(page, 'admin')).results === 'applied', 'a line adds a tile to the screen in view');
    const t0 = Date.now();
    await K.closed(page);
    await waitFor(page, (t, p) => !!t.query(`.ttile[data-path="${p}"]`), c, { timeout: 20000, label: 'the added tile is drawn' });
    await f2;
    await sh(page, (t, p) => t.closeTile(p), c);
    await sh(page, (t) => t.flushSave());
    await page.reload();
    await waitFor(page, (t, i) => t.screens.some((x) => x.id === i), id, { timeout: 15000, label: 'the shell is back' });
    const kept = await K.screenOf(page, id);
    check(kept && !kept.tiles.some((t) => t.path === c) && kept.tiles.length === 2, `the tile the line added, removed by the person ${Math.round((Date.now() - t0) / 1000)} s after the Apply, stays gone after a reload (${kept && kept.tiles.map((t) => t.path).join(',')})`);
    await sh(page, (t, i) => t.setScreen(i), id);
    await sh(page, (t, i) => t.deleteScreen(i), id);
    await sh(page, (t) => t.flushSave());
    await page.reload();
    await waitFor(page, (t) => t.screens.length > 0, null, { timeout: 15000, label: 'the shell is back' });
    check(!(await K.screenOf(page, id)) && !((await layoutOf(call)).screens || []).some((x) => x.id === id), 'the screen the line made, deleted by the person, stays gone after a reload');

    // ---- 3. an older shell's D281 race: no writer id on its reads; it opens the plan's new tile on the screen in view and saves
    //      its whole layout in the moment of the Apply. Its requests, in its order, each sent as the one before answered ----
    await page.goto('about:blank'); // (no current shell of the person's is open meanwhile)
    const n = `apps/wss-race-${stamp}`, race = `Race ${stamp}`;
    const P2 = await K.propose(agent, 'A tile and its screen', [
      { kind: 'tile.create', args: { template: 'starter', path: n }, why: 'w' },
      { kind: 'screen.new', args: { name: race, layout: { col: [n, a] } }, why: 'w' }]);
    const L0 = await layoutOf(call); // the older shell's read (no X-Prefs-Writer)
    const ap = await call('POST', `/delegate/changesets/${P2.set.id}/approve`, { items: [1, 2], knows: KNOWS });
    check(ap.status === 200, `the Apply (${ap.status} ${ap.text.slice(0, 160)})`);
    const seenTooSoon = await layoutOf(call); // its reload on the prefs event, at once: under 5 s, not yet a read that saw the line
    const opened = JSON.parse(JSON.stringify(L0));
    const cur = (opened.screens || []).find((x) => x.id === opened.active);
    cur.tiles.push({ path: n, x: 0, y: 1920, w: 576, h: 384 });
    const pr = await ctx.request.fetch(`${URL}/api/xbin/prefs/layout`, { method: 'PUT', headers: { 'Content-Type': 'application/json', 'X-Prefs-Writer': `old-shell-${stamp}` }, data: opened, failOnStatusCode: false });
    check(pr.status() === 200 && (seenTooSoon.screens || []).some((x) => x.name === race), `its stale save went (${pr.status()})`);
    lay = await layoutOf(call);
    const rs = (lay.screens || []).find((x) => x.name === race), curNow = (lay.screens || []).find((x) => x.id === opened.active) || { tiles: [] };
    check(rs && rs.mode === 'tiled' && JSON.stringify(leaves(rs.arrange && rs.arrange.tiling)) === JSON.stringify([n, a]) && (rs.arrange.tiling.split === 'col'),
      `the plan's screen and its arrangement survive the older shell's save (${rs && JSON.stringify(rs.arrange)})`);
    check(curNow.tiles.some((t) => t.path === n), `…and the tile it opened on the screen in view is kept (${curNow.tiles.map((t) => t.path).join(',')})`);
    await openShell(page);
    await waitFor(page, (t, nm) => t.screens.some((x) => x.name === nm), race, { timeout: 15000, label: 'a current shell has both' });
    await K.themes(page, (s) => keep(page, `ws-screens-race-${s}`));
  } finally {
    if (B) await B.close().catch(() => {});
    await sh(page, (t) => t.flushSave()).catch(() => {});
    await ctx.close();
  }
}

// ---- agent: the whole way through the agent — the scripted model (hack/fakeopenai's "ws:" lines) looks at the screens and
// proposes, its backend maps the names to paths and refs, the person applies in the dock's foot, the model is told ----
const UPDATES = '[workspace updates — xbin and tile agents reporting, not your person]'; // (the backend's wsUpdatesHead)
const SWITCH = 'Let my agent see and arrange my screens';
/** sent(): what the agent's backend sent the model, request by request — each message's role and text (the isodump profile's dump). */
function sent() {
  const dir = path.join(path.dirname(OUT), 'model-requests');
  if (!fs.existsSync(dir)) return [];
  const text = (c) => (typeof c === 'string' ? c : Array.isArray(c) ? c.map((p) => (p && (p.text || p.content)) || '').join('') : '');
  return fs.readdirSync(dir).sort().map((n) => {
    const b = JSON.parse(fs.readFileSync(path.join(dir, n), 'utf8'));
    return (b.messages || b.input || []).map((m) => ({ role: m.role || m.type || '', text: text(m.content !== undefined ? m.content : m.output) }));
  });
}
/** the last request's tool results that start with `lead` (a look's answer as the model got it). */
const toolResults = (lead) => { const rs = sent(); return rs.length ? rs[rs.length - 1].filter((m) => (m.role === 'tool' || m.role === 'function_call_output') && m.text.startsWith(lead)).map((m) => m.text) : []; };
const doneRow = (f, after) => f.waitForFunction((a) => { const rows = [...document.querySelectorAll('.wsp-main .bxc-row[data-kind="assistant"]')].map((e) => e.textContent.replace(/\s+/g, ' ').trim());
  const d = rows.filter((t) => t.startsWith('Done: ') && !a.includes(t)).pop(); return d || null; }, after, { timeout: 180000, polling: 250 }).then((h) => h.jsonValue());
const doneRows = (f) => f.$$eval('.wsp-main .bxc-row[data-kind="assistant"]', (els) => els.map((e) => e.textContent.replace(/\s+/g, ' ').trim()).filter((t) => t.startsWith('Done: ')));

async function viaAgent(browser, check, skip) {
  if (!process.env.HARNESS_MODEL_DUMP) { skip('the agent part reads what the backend sent the model: the isodump profile (HARNESS_MODEL_DUMP=1)'); return; }
  const { ctx, page, call, f, agent } = await admin(browser);
  try {
    const [board] = await ownTiles(call, ['board']);
    const notes = `Notes ${stamp}`, notesPath = `apps/notes-${stamp}`, desk = `Desk ${stamp}`, boardName = `Board ${stamp}`;
    // a tile is named by its title (its manifest's: POST /create writes none), as the agent's map lists it
    fs.writeFileSync(path.join(process.env.WS, board, 'xbin.json'), JSON.stringify({ title: boardName }) + '\n');
    await W.until(async () => ((((await agent('GET', '/delegate/map')).data || {}).tiles || []).find((t) => t.tile === board) || {}).title === boardName, `the map lists ${board} as "${boardName}"`, 30000, 250);
    const was = await K.active(page);
    // ---- 1. the person asks; the model looks at the screens, then proposes the tile and its screen, both by NAME ----
    const PLAN = { title: 'A desk for the notes', changes: [
      { kind: 'tile.create', args: { template: 'starter', name: notes }, why: 'the notes' },
      { kind: 'screen.new', args: { name: desk, layout: { row: [{ tile: notes, size: 2 }, boardName] } }, why: 'the notes beside the board' }] };
    const cards = () => f.$$eval('.wsc-req[data-kind="changeset"]', (els) => els.length);
    const n0 = await cards(), d0 = await doneRows(f);
    await f.fill(W.TA, `Make me a desk screen: new notes beside my board.\nws: screens {} ;; plan_propose ${JSON.stringify(PLAN)} ;; wait your person decided ;; screens ${JSON.stringify({ screen: desk })}`);
    await f.press(W.TA, 'Enter');
    // the plan's card — or the model's summary, when the plan never came (what each tool answered: throw with it)
    const first = await f.waitForFunction((a) => document.querySelectorAll('.wsc-req[data-kind="changeset"]').length > a.n ? 'card'
      : [...document.querySelectorAll('.wsp-main .bxc-row[data-kind="assistant"]')].map((e) => e.textContent.replace(/\s+/g, ' ').trim()).filter((t) => t.startsWith('Done: ') && !a.d.includes(t)).pop() || null,
    { n: n0, d: d0 }, { timeout: 180000, polling: 250 }).then((h) => h.jsonValue());
    if (first !== 'card') {
      const me = (((await agent('GET', '/delegate/map')).data || {}).tiles || []).find((t) => t.tile === board);
      throw new Error(`no plan card: the model's summary was ${JSON.stringify(first).slice(0, 400)}; the map's ${board}: ${JSON.stringify(me)}`);
    }
    check(true, 'the plan\'s card is in the conversation');
    const look = toolResults('Screens (ref, name, whose');
    check(look.length === 1 && /me\//.test(look[0]) && !look[0].includes(SWITCH), `the screens look the model got lists the person's own screens (${(look[0] || '').split('\n').slice(0, 3).join(' / ')})`);

    // ---- 2. the review where the input is (the dock's foot, D302); Apply there ----
    await page.waitForSelector(`${DLG} [role="dialog"][data-view="review"]`, { timeout: 30000 });
    check(await page.evaluate(() => { const ft = document.querySelector('bx-shell').shadowRoot.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot'); return !!(ft && ft.shadowRoot.querySelector('bx-agent-changes')); }),
      'the review is in the dock\'s foot, where the input is, once the turn ended (D302)');
    const l1 = await K.lineOf(page, 1), l2 = await K.lineOf(page, 2), ol = (await K.outline(page, 2)).map((o) => o.text);
    check(l1.startsWith(`Create the tile ${notesPath} from the template`) && l2 === `Add the screen “${desk}” to your screens: Tiled, 2 tiles`
      && JSON.stringify(ol) === JSON.stringify(['Side by side:', `${notesPath} (size 2)`, board]) && (await K.ticks(page)) === '1+ 2+',
      `the backend sent the names as paths: the new tile's, and the board's by its title (${l1} | ${l2} | ${ol.join(' / ')})`);
    await page.locator(`${DLG} .item[data-n="2"] [data-after]`).scrollIntoViewIfNeeded();
    await K.themes(page, (sc) => keep(page, `ws-screens-foot-review-${sc}`)); // (the review at the dock's width, where the input is: the screen line's outline)
    const fw = followed(page);
    const res = await K.apply(page, 'admin');
    check(res.results === 'applied applied', `applied from the foot (${res.results})`);
    await K.closed(page);
    const cs = ((((await call('GET', '/delegate/changesets')).data || {}).changesets) || []).filter((c) => c.title === PLAN.title).pop() || {};
    const ref = String(((((cs.items || [])[1]) || {}).out || {}).screen || ''), id = ref.replace(/^me\//, '');
    await waitFor(page, (t, i) => t.activeScreen === i, id, { timeout: 30000, label: 'the shell shows the screen the plan made' });
    await fw;
    const sc = await K.screenOf(page, id), prev = await K.screenOf(page, was);
    check(sc && sc.name === desk && JSON.stringify(sc.tiles.map((t) => t.path).sort()) === JSON.stringify([notesPath, board].sort()), `the shell shows "${desk}" with the new tile on it (${sc && sc.tiles.map((t) => t.path).join(',')})`);
    check(prev && !prev.tiles.some((t) => t.path === notesPath), `the created tile is not also opened on the screen the person was on (${prev && prev.tiles.map((t) => t.path).join(',')})`);
    await waitFor(page, (t, p) => !!t.query(`.ttile[data-path="${p}"]`), notesPath, { timeout: 30000, label: 'the new tile drawn on it' });

    // ---- 3. the model is told the outcome — with the screen's ref — and its next message names the screen ----
    const done = await doneRow(f, d0);
    const told = sent().flat().filter((m) => m.role === 'user' && m.text.startsWith(UPDATES) && m.text.includes(`The screen is ${ref} `));
    check(/^me\/[^/]+$/.test(ref) && told.length >= 1, `the decided text the backend sent the model carries the new screen's ref (${ref}: ${((told[0] || {}).text || '').replace(/\s+/g, ' ').slice(0, 260)})`);
    const last = done.split(' | ').pop();
    check(last.includes(desk) && last.includes(ref), `its next message names the screen, from a look at it by name (${last.slice(0, 200)})`);

    // ---- 4. the person's switch off: the look has none of their own screens and names the switch; a line on one is refused ----
    await call('PUT', '/agent/prefs', { screens: false });
    const n1 = await cards(), sets1 = (((await call('GET', '/delegate/changesets')).data || {}).changesets || []).length;
    const off = await W.say(f, `Put my board on a screen of its own.\nws: screens {} ;; plan_propose ${JSON.stringify({ title: 'Off', changes: [{ kind: 'screen.new', args: { name: `Off ${stamp}`, layout: [boardName] }, why: 'w' }] })}`, 180000);
    const look2 = sent().pop().filter((m) => (m.role === 'tool' || m.role === 'function_call_output') && m.text.startsWith('Screens (ref, name, whose')).map((m) => m.text).pop() || '';
    check(look2.includes(`Your person switched off "${SWITCH}"`) && !/(^|\n)- [^\n]*\bme\//.test(look2) && !look2.includes(desk),
      `off: the screens look the model got has none of their own screens, and names the switch (${look2.replace(/\s+/g, ' ').slice(0, 300)})`);
    check(/Nothing was proposed — xbin refused it: .*Let my agent see and arrange my screens/.test(off), `…and the plan with a line on their screen came back refused, in words (${off.slice(0, 300)})`);
    check((await cards()) === n1 && (((await call('GET', '/delegate/changesets')).data || {}).changesets || []).length === sets1, 'no plan card, no plan filed');
  } finally {
    await call('PUT', '/agent/prefs', { screens: null }).catch(() => {});
    await sh(page, (t) => t.flushSave()).catch(() => {});
    await ctx.close();
  }
}

// ---- files: a plan dry-run, mended in its session file, proposed from it (D379) ----
async function files(browser, check) {
  const { ctx, page, call, f } = await admin(browser);
  try {
    const notes = `Notes ${stamp}`, notesPath = `apps/notes-${stamp}`, named = `Board ${stamp}`, edited = `Desk ${stamp}`, title = `A desk from a session file ${stamp}`;
    const PLAN = { title, dry_run: true, changes: [
      { kind: 'tile.create', args: { template: 'starter', name: notes }, why: 'the notes' },
      { kind: 'screen.new', args: { name: named, layout: [notes] }, why: 'a screen for them' }] };
    const EDIT = { name: 'plan-1.json', old: `"name": "${named}"`, new: `"name": "${edited}"` };
    const ours = async () => ((((await call('GET', '/delegate/changesets')).data || {}).changesets) || []).filter((c) => c.title === title);
    // ---- 1. one turn: the dry run (kept as plan-1.json), the edit, the dry run from the file, the proposal from it ----
    const done = await W.say(f, `Make me a screen with new notes. Check the plan first, then call the screen "${edited}".\nws: plan_propose ${JSON.stringify(PLAN)} ;; file_edit ${
      JSON.stringify(EDIT)} ;; plan_propose {"from":"plan-1.json","dry_run":true} ;; plan_propose {"from":"plan-1.json"}`, 180000);
    const [dry, changed, again, proposed] = done.replace(/^Done: /, '').split(' | ');
    check(/^As xbin would describe it — .*a dry run\.$/.test(dry || ''), `the dry run: xbin's description, nothing proposed (${dry})`);
    check(/^Changed plan-1\.json: 1 replacement \(now [\d.]+ K?B\)\. It is still valid JSON\.$/.test(changed || ''), `file_edit changed the kept plan, still JSON (${changed})`);
    check(/^As xbin would describe it — .*a dry run\.$/.test(again || ''), `the dry run from the file: described again, nothing proposed (${again})`);
    check(/: proposed\.$/.test(proposed || ''), `plan_propose {from: "plan-1.json"} proposed it (${proposed})`);
    // the conversation's own record: four calls, the ones after the first carrying no plan
    const sid = (await f.evaluate(() => globalThis.wsAgentPage.testApi())).sel;
    const view = (await call('GET', `/api/${W.AGENT}/runs/${sid}/view?limit=40`)).data || {};
    const calls = (view.messages || []).flatMap((m) => m.toolCalls || []) // (the view's calls, parsed: stream.go messageView)
      .map((c) => ({ name: (c.function || {}).name, args: (() => { try { return JSON.parse((c.function || {}).arguments || '{}'); } catch { return {}; } })() }))
      .filter((c) => c.name === 'plan_propose' || c.name === 'file_edit');
    const last = calls[calls.length - 1] || {};
    check(calls.length === 4 && calls[1].name === 'file_edit' && last.name === 'plan_propose' && last.args.from === 'plan-1.json' &&
      calls.slice(1).every((c) => !('changes' in c.args) && !('title' in c.args)),
    `the calls after the first carried no plan, only its file (${JSON.stringify(calls.map((c) => ({ n: c.name, k: Object.keys(c.args) })))})`);
    await keep(page, 'ws-screens-files-conversation');

    // ---- 2. the review where the input is shows the EDITED plan; one plan was filed; Apply ----
    await page.waitForSelector(`${DLG} [role="dialog"][data-view="review"]`, { timeout: 30000 });
    const l1 = await K.lineOf(page, 1), l2 = await K.lineOf(page, 2), all = await page.locator(`${DLG} [role="dialog"]`).innerText();
    check(l1.startsWith(`Create the tile ${notesPath} from the template`) && l2 === `Add the screen “${edited}” to your screens: Tiled, 1 tile` && !all.includes(named),
      `the review shows the plan as changed — the screen's new name, never the first (${l1} | ${l2})`);
    const filed = await ours();
    check(filed.length === 1 && filed[0].state === 'proposed' && (((filed[0].items || [])[1] || {}).args || {}).name === edited,
      `one plan was filed, as changed: the dry runs proposed nothing (${JSON.stringify(filed.map((c) => ({ id: c.id, state: c.state, name: ((((c.items || [])[1]) || {}).args || {}).name })))})`);
    await K.themes(page, (sc) => keep(page, `ws-screens-files-review-${sc}`));
    const res = await K.apply(page, 'admin');
    check(res.results === 'applied applied', `applied (${res.results})`);
    await K.closed(page);
    const cs = (await ours()).pop() || {};
    const id = String(((((cs.items || [])[1]) || {}).out || {}).screen || '').replace(/^me\//, '');
    await waitFor(page, (t, i) => t.activeScreen === i, id, { timeout: 30000, label: 'the shell shows the screen the plan made' });
    const sc = await K.screenOf(page, id);
    check(sc && sc.name === edited && sc.tiles.some((t) => t.path === notesPath), `the shell shows "${edited}" with the new tile (${sc && sc.name}: ${sc && sc.tiles.map((t) => t.path).join(',')})`);
    await keep(page, 'ws-screens-files-applied');

    // ---- 3. decided: the file went with its plan ----
    await f.waitForFunction(() => /Updates from xbin and your tile agents/.test(document.querySelector('.wsp-main').textContent), null, { timeout: 60000 });
    await f.waitForFunction(() => !document.querySelector('bx-chat-composer[busy]'), null, { timeout: 60000 });
    const after = await W.say(f, 'Show me the plan file again.\nws: file_read {"name":"plan-1.json"}', 120000);
    check(/^Done: error: there is no session file plan-1\.json in this conversation/.test(after), `once the plan is decided its file is gone (${after.slice(0, 160)})`);
  } finally {
    await ctx.close();
  }
}

module.exports = { wsScreens };
