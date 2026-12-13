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
// real line, in the real order. A plan's review and its cards are checked
// word for word against the product: the chrome's own functions
// (agent-plan-words.js planWords, lineNotes, closingWords; agent-chrome-
// words.js kindTag, resultsWords, sessionRows; agent-decide-words.js; the
// agent page's ws/words.js), and xbind's sentences against the format
// strings in internal/broker/plan.go, changeset.go, internal/server/
// planstart.go, plan_slotwait.go and the agent's ws_notify.go and
// ws_tools_plan.go — a binding line that waits for its own tile (D279) and
// its Change… (D280) included. A tile a plan made comes on the screen by
// itself as its review closes, never after a press on the sidebar (D281). The motion
// is held to its rules from inside the page, every animation frame
// (WATCH): the stage, the caption and the controls keep their boxes from
// the first frame (the first 2.5 s of autoplay and across every still, at
// 1280 and 390); no tile named welcome is ever drawn; slack-bridge is under
// mine from the first frame; scene 1 starts on an empty screen; the tile
// agent's window shows only once 90 % of the new tile's page is in place;
// the Configure tab shows while the page is part built, its key only dots;
// a plan's review is drawn over everything, the dock too, never inside it,
// and closes itself PLAN_CLOSE_MS after its results; in the second example
// wbr-bot's rows say bound — and the plan's card says its two waiting lines
// were applied — only after the plan's results and once the page shows the
// two slots. At 390 the stage, the caption and all twelve markers (each at
// least 24 px, with a gap) are on screen without scrolling. No word of
// either example page, or of a review, is cut, outside its box or over
// another.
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
    steps: [], welcome: 0, winLow: [], cfg: [], keyBad: [], playing: false,
    noSlack: 0, planIn: 0, planBare: 0, res: [], cur: null, order: {}, boundEarly: [], presses: [], shownAt: {} };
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
      // slack-bridge: the person's own tile, listed under mine from the first frame (wherever the sidebar shows its
      // rows: a small card folds it to its rail)
      const sl = st.querySelector('.s-row[data-row="slack"]'), folded = st.classList.contains('narrow') && !st.classList.contains('drawer');
      if (!folded && (!sl || getComputedStyle(sl).display === 'none')) W.noSlack++;
      // a plan's review: xbin's dialog over everything (the dock too), never inside the dock; closed by itself after its results
      const plan = st.querySelector('.s-plan'), on = plan.classList.contains('on'), res = on && plan.classList.contains('res');
      if (plan.closest('.s-dock')) W.planIn++;
      if (on) {
        const sc = plan.querySelector('.pl-scrim').getBoundingClientRect(), dk = st.querySelector('.s-dock').getBoundingClientRect();
        if (dk.width > 1 && !(sc.left <= dk.left + 1 && sc.right >= dk.right - 1 && sc.top <= dk.top + 1 && sc.bottom >= dk.bottom - 1)) W.planBare++;
      }
      if (playing && res && !W.cur) W.cur = { id: plan.dataset.id, t0: Math.round(now) };
      if (!res && W.cur) { W.res.push({ ...W.cur, t1: Math.round(now), playing }); W.cur = null; }
      // the second example, in order: the plan's results, the page's two slots, then a binding applied (rows, card)
      if (playing) {
        const mark = (k, c) => { if (c && W.order[k] == null) W.order[k] = Math.round(now); };
        const slots = ['crm', 'slack'].every((x) => st.querySelector(`.bp [data-bp="${x}"]`)?.classList.contains('in'));
        const bound = st.querySelectorAll('.bp-slot.bound').length, card = st.querySelectorAll('.it.plan[data-plan="p2"] .pl-lines li[data-r="applied"]').length;
        mark('p2res', res && plan.dataset.id === 'p2'); mark('slots', slots); mark('bound', bound > 0); mark('card', card > 2);
        if ((bound > 0 || card > 2) && !slots) W.boundEarly.push({ bound, card });
        // a tile a plan made comes on the screen by itself as the review closes (D281): what was pressed last before it
        // shows is the plan's Apply — never a row of the sidebar
        const pr = st.querySelector('.press'), k = pr ? pr.dataset.k || '?' : '';
        if (k && W.presses.at(-1)?.[0] !== k) W.presses.push([k, Math.round(now), !!pr.closest('.s-side')]);
        if (!k && W.presses.at(-1)?.[0]) W.presses.push(['', Math.round(now)]); // (released: the same control pressed again counts again)
        for (const id of ['crm', 'wbr']) if (W.shownAt[id] == null && shown.some((x) => x.dataset.t === id)) W.shownAt[id] = { t: Math.round(now), last: W.presses.filter((x) => x[0]).at(-1) || null };
      }
    }
    requestAnimationFrame(tick);
  };
  requestAnimationFrame(tick);
};
const watched = (f) => f.evaluate(() => window.__tour);
// stepSeen is when the watcher saw a step begin (ms on the page's clock),
// waited for in the page: the step's label is in the document a frame
// before the watcher's next tick records it, and on a loaded machine that
// frame is long enough for a read of the record to come between the two
// (null: never recorded within ms).
const stepSeen = (f, label, ms = 5000) => f.evaluate(([label, ms]) => new Promise((res) => {
  const t0 = performance.now();
  const look = () => {
    const hit = window.__tour.steps.find((x) => x[0] === label);
    if (hit) return res(hit[1]);
    if (performance.now() - t0 > ms) return res(null);
    requestAnimationFrame(look);
  };
  look();
}), [label, ms]);
const kinds = (o) => Object.keys(o);
// one box per width of the page: nothing the tour did moved them
const steady = (o) => kinds(o).length === new Set(kinds(o).map((k) => k.split('|')[0])).size;

// the words drawn that don't fit their box — cut by a box that hides its overflow, outside their tile (or the open
// review), or over another word — on both example tiles' pages and in a plan's review
const clipped = (f) => f.evaluate(() => {
  const bad = [];
  // (a page's words inside the page's own box — its tile's padding is not room for them; a review's inside the dialog)
  const boxes = [...['crm', 'wbr'].map((t) => [document.querySelector(`.s-tile[data-t="${t}"]`), t === 'crm' ? '.pg' : '.bp']).filter(([t]) => !t.classList.contains('off')).map(([t, sel]) => [t.querySelector('.s-card'), sel, t.querySelector(sel)]),
    ...(document.querySelector('.s-plan.on') ? [[document.querySelector('.s-plan .pl-dlg'), '.pl-views', document.querySelector('.s-plan .pl-dlg')]] : [])];
  for (const [card, sel, own] of boxes) {
    const cr = own.getBoundingClientRect(), texts = [];
    const shown = (el) => { for (let e = el; e && e !== card; e = e.parentElement) { const cs = getComputedStyle(e); if (cs.display === 'none' || cs.visibility !== 'visible' || +cs.opacity < 0.05) return false; } return true; };
    for (const el of card.querySelectorAll(`${sel}, ${sel} *`)) {
      if (!shown(el)) continue;
      const cs = getComputedStyle(el), words = [...el.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim());
      if ((cs.overflowX !== 'visible' || cs.overflowY !== 'visible') && el.textContent.trim() && (el.scrollWidth > el.clientWidth + 1 || el.scrollHeight > el.clientHeight + 1)) bad.push(el.textContent.trim().slice(0, 40));
      if (words) {
        const r = el.getBoundingClientRect();
        if (r.right > cr.right + 1 || r.bottom > cr.bottom + 1 || r.left < cr.left - 1 || r.top < cr.top - 1) bad.push(el.textContent.trim().slice(0, 40));
        texts.push([el, r]);
      }
    }
    for (const [i, [a, ra]] of texts.entries()) for (const [b, rb] of texts.slice(i + 1)) {
      if (a.contains(b) || b.contains(a)) continue;
      const x = Math.min(ra.right, rb.right) - Math.max(ra.left, rb.left), y = Math.min(ra.bottom, rb.bottom) - Math.max(ra.top, rb.top);
      if (x > 2 && y > 2) bad.push(`${a.textContent.trim().slice(0, 20)} over ${b.textContent.trim().slice(0, 20)}`);
    }
  }
  return bad;
});
// xbin's review at a scene's still: open, over the workspace and not in the dock, every line ticked, its three
// buttons and each of its lines inside the dialog, nothing cut off its bottom (a rule of the new tile's page once
// reached the old approval sheet's footer and pushed a button out of it)
async function planOut(f, step) {
  await f.click(`.steps .st[data-step="${step}"]`);
  await sleep(200);
  return f.evaluate(() => {
    const p = document.querySelector('.stage .s-plan'), d = p.querySelector('.pl-dlg'), r = d.getBoundingClientRect(), views = p.querySelector('.pl-views');
    const out = (q) => { const x = q.getBoundingClientRect(); return x.width < 1 || x.bottom > r.bottom + 1 || x.right > r.right + 1 || x.left < r.left - 1 || x.top < r.top - 1; };
    const bs = [...p.querySelectorAll('.pl-frev .pb')], its = [...p.querySelectorAll('.pl-rev .pl-it')];
    return { on: p.classList.contains('on') && !p.classList.contains('res'), inDock: !!p.closest('.s-dock'), buttons: bs.map((b) => b.textContent.trim()), lines: its.length,
      ticked: p.querySelectorAll('.pl-rev .tick.on').length, out: [...bs, ...its].filter(out).map((e) => e.textContent.trim().slice(0, 30)), cut: views.scrollHeight > views.clientHeight + 1 };
  });
}
// each still shows the control its scene taught: the plan's review, the half-built page and its note, Configure
// connected, the session's window; the second plan's review, the slots bound by xbin, the PDF sent
async function stillsShow(f, theme, w, check) {
  const at = async (i) => { await f.click(`.steps .st[data-step="${i}"]`); await sleep(120); return f.evaluate(() => {
    const st = document.querySelector('.stage'), pg = st.querySelector('.pg'), parts = [...pg.querySelectorAll('[data-part]')], plan = st.querySelector('.s-plan');
    return { noted: pg.classList.contains('noted'), cfg: pg.classList.contains('cfg'), ok: !!st.querySelector('.cfgp .ok.on'),
      key: st.querySelector('.fld.key .v').textContent, addr: st.querySelector('.fld[data-k="cfg-addr"] .v').textContent,
      win: st.classList.contains('wined'), rows: st.querySelectorAll('.s-wrows .r.on').length, tile: !st.querySelector('.s-tile[data-t="crm"]').classList.contains('off'),
      ratio: parts.filter((p) => p.classList.contains('in')).length / parts.length,
      plan: plan.classList.contains('on') ? plan.dataset.id : '', ticks: plan.querySelectorAll('.pl-rev .tick.on').length,
      bot: !st.querySelector('.s-tile[data-t="wbr"]').classList.contains('off'), slots: st.querySelectorAll('.bp-slot.in').length, bound: st.querySelectorAll('.bp-slot.bound').length,
      card: [...st.querySelectorAll('.it.plan[data-plan="p2"] .pl-lines li')].map((l) => l.dataset.r).join(','),
      sent: st.querySelector('.bp').classList.contains('sent'), sheet: st.querySelectorAll('.bp [data-sh].in').length, dock: st.classList.contains('dock') };
  }); };
  const s3 = await at(2), s4 = await at(3), s5 = await at(4), s6 = await at(5), s7 = await at(6), s8 = await at(7), s9 = await at(8);
  check(s3.plan === 'p1' && s3.ticks === 2, `${theme} ${w}: scene 3's still: xbin's review of the first plan, its two lines ticked (${JSON.stringify(s3)})`);
  check(s4.tile && s4.noted && !s4.cfg && s4.ratio > 0.2 && s4.ratio < 0.6, `${theme} ${w}: scene 4's still: the page half built, all layout, "Not connected" (${JSON.stringify(s4)})`);
  check(s5.tile && s5.cfg && s5.ok && /^•+$/.test(s5.key) && /crm\.example\.com/.test(s5.addr), `${theme} ${w}: scene 5's still: the Configure tab filled in and connected, the key dots (${JSON.stringify(s5)})`);
  check(s6.win && s6.rows >= 5 && s6.ratio >= 0.9, `${theme} ${w}: scene 6's still: the tile agent's session open, its rows shown (${JSON.stringify(s6)})`);
  check(s7.plan === 'p2' && s7.ticks === 4 && !s7.bot, `${theme} ${w}: scene 7's still: the second plan's review, all four lines ticked, wbr-bot not made yet (${JSON.stringify(s7)})`);
  check(s8.bot && s8.slots === 2 && s8.bound === 2 && s8.card === 'applied,applied,applied,applied' && (s8.dock || /390/.test(String(w))),
    `${theme} ${w}: scene 8's still: wbr-bot's two slots bound, the plan's card says all four lines applied, the dock open on a desk (${JSON.stringify(s8)})`);
  check(s9.bot && s9.bound === 2 && s9.sent && s9.sheet > 0 && !s9.dock, `${theme} ${w}: scene 9's still: sent, the PDF made, both rows bound (${JSON.stringify(s9)})`);
  check((await clipped(f)).length === 0, `${theme} ${w}: no word of either example page cut, outside it or over another (${JSON.stringify(await clipped(f))})`);
  for (const step of [2, 6]) {
    const po = await planOut(f, step);
    check(po.on && !po.inDock && po.buttons.length === 3 && po.lines === po.ticked && po.lines >= 2 && po.out.length === 0 && !po.cut,
      `${theme} ${w}: scene ${step + 1}'s still: the review over the workspace, every line ticked, its three buttons and its lines inside it (${JSON.stringify(po)})`);
    check((await clipped(f)).length === 0, `${theme} ${w}: …no word of the review cut, outside it or over another (${JSON.stringify(await clipped(f))})`);
  }
}

// The tour's pace (intro.js PACE: how much longer than composed its pauses
// and its pointer's travel last): read, or set. The pass plays the tour at
// the tempo it was composed at (1) — its waits and the times it checks are
// that tempo's — and checks the tour's own pace once, where it loads the
// tour as a person gets it.
const pace = (f, x) => f.evaluate(async (v) => (await import('./intro.js')).tour.testApi().pace(v ?? undefined), x ?? null);
// how long a move of the drawing takes (the stage's dock opening: --t-move)
const dockMove = (f) => f.evaluate(() => getComputedStyle(document.querySelector('.stage .s-dock')).transitionDuration.split(',')[0].trim());

// a Tiled screen with the welcome tile alone; the tile's document — its tour
// at the composed tempo unless own (the tour's own pace, as a person gets it)
async function alone(page, own = false) {
  await openShell(page);
  await sh(page, (t) => t.addScreen('tiled'));
  await sh(page, (t) => { for (const o of [...t.openTiles]) t.closeTile(o.path); t.openTile('apps/welcome'); return t.flushSave(); });
  const f = await tileFrame(page, 'apps/welcome');
  await f.waitForSelector('.steps .st', { timeout: 15000 });
  if (!own) await pace(f, 1);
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

// A plan's review and its cards, word for word: what the tour draws (read from the stage, every line of both views
// and both cards) against what the product would say for the same plan — the chrome's own functions run here on a
// change set of the same lines, xbind's sentences built from the format strings in its Go sources (each must be
// there) — a binding line that waits for its own tile (D279) and its Change… (D280) among them.
const go = (fmt, ...a) => { let i = 0; return fmt.replace(/%[sqd]/g, (m) => (m === '%q' ? JSON.stringify(a[i++]) : String(a[i++]))); };
const readPlan = (f) => f.evaluate(() => {
  const p = document.querySelector('.stage .s-plan'), t = (e) => (e ? e.textContent.trim() : null), all = (r, q) => [...r.querySelectorAll(q)].map((e) => e.textContent.trim());
  const item = (li) => ({ kind: li.dataset.kind, sen: t(li.querySelector('.sen')), tags: all(li, '.ln1 .tg:not(.res)'), res: t(li.querySelector('.tg.res span')), notes: all(li, '.nt span'),
    dts: all(li, '.pl-rows dt'), mode: t(li.querySelector('.pl-rows .tg')), modeName: t(li.querySelector('.pl-rows .mono')), agent: t(li.querySelector('.pl-rows dt:nth-of-type(2) + dd')),
    sent: t(li.querySelector('.pl-rows .sm')), labels: all(li, '.ba .lb'), before: t(li.querySelector('.ba .bf .lb + span')), after: t(li.querySelector('.ba .af .lb + span')),
    change: t(li.querySelector('.ba .af .pb.q')), changeLast: !!li.querySelector('.ba .af > .pb.q:last-child'), effect: t(li.querySelector('.ef > span')), rt: t(li.querySelector('.rt')), byhand: t(li.querySelector('.bh')), ql: t(li.querySelector('.quote .ql')) });
  const rev = p.querySelector('.pl-rev'), res = p.querySelector('.pl-res');
  return { id: p.dataset.id, bar: all(p, '.pl-bar > span:not(.sp):not(.x)'), heading: t(rev.querySelector('h4')), title: t(rev.querySelector(':scope > .quote .ql')), intro: t(rev.querySelector(':scope > p')),
    items: [...rev.querySelectorAll('.pl-it')].map(item), foot: t(p.querySelector('.pl-frev .fw')), buttons: all(p, '.pl-frev .pb'),
    rHeading: t(res.querySelector('h4')), rPara: t(res.querySelector(':scope > p')), rItems: [...res.querySelectorAll('.pl-it')].map(item), closing: t(p.querySelector('.pl-fres .fw')) };
});
// the plans' cards as drawn: {plan: {marker: [...], head, lines: [[text, word]], button}}
const readCards = (f) => f.evaluate(() => Object.fromEntries([...document.querySelectorAll('.stage .it.plan')].map((c) => [c.dataset.plan, {
  marker: [...c.querySelectorAll('.mkr > span')].map((e) => e.textContent.trim()), head: c.querySelector('.ch b')?.textContent.trim() ?? null,
  lines: [...c.querySelectorAll('.pl-lines li')].map((l) => [l.querySelector('.lt').textContent.trim(), l.querySelector('.lst span').textContent.trim(), l.dataset.r]),
  button: c.querySelector(':scope > .btn')?.textContent.trim() ?? null }])));
async function planWordsCheck(f, check) {
  const PW = await import(path.join(REPO, 'web/agent-plan-words.js')), CW = await import(path.join(REPO, 'web/agent-chrome-words.js'));
  const DW = await import(path.join(REPO, 'web/agent-decide-words.js')), WS = await import(path.join(REPO, 'builtin-templates/agent/ws/words.js'));
  const changes = read('web/bx-agent-changes.js'), cards = read('builtin-templates/agent/ws/cards.js');
  const planGo = read('internal/broker/plan.go'), startGo = read('internal/server/planstart.go'), csGo = read('internal/broker/changeset.go'), notifyGo = read('builtin-templates/agent/_backend/ws_notify.go');
  const slotGo = read('internal/broker/plan_slotwait.go'), planToolGo = read('builtin-templates/agent/_backend/ws_tools_plan.go');
  const tpl = /"title":\s*"([^"]+)"/.exec(read('builtin-templates/starter/xbin.json'))[1];
  const F = { create: 'Create the tile %s from the template %s — %s', start: 'Start a tile agent in %s — %s, %s', mode: 'in its mode %q', bind: 'Bind %s to %s%s', head: '%d of %d changes applied',
    effect: 'applies once %s declares the slot %s; nothing is bound until then' }; // (a slot wait's first effect: plan_slotwait.go slotWaitWords)
  const byHand = (p) => `xbin doesn't delete tiles: deleting ${p} is yours to do, from the tile's own menu`;
  const lits = [[planGo, `"${F.create}"`], [planGo, 'whose := "yours"'], [planGo, 'BeforeText: "nothing at " + a.Path'], [planGo, '"a new tile, "+whose'],
    [planGo, 'tpl = t.Title + " (" + a.Template + ")"'], [planGo, 'UndoByHand: "xbin doesn\'t delete tiles: deleting " + a.Path + " is yours to do, from the tile\'s own menu"'],
    [startGo, `"${F.start}"`], [startGo, `"${F.mode}"`], [startGo, 'pv.Line += ", which acts without asking"'], [csGo, `"${F.bind}"`], [csGo, 'slot := body.Component + "\'s " + body.Slot'],
    [csGo, 'return "not bound"'], [notifyGo, `"${F.head}"`],
    // a binding line that waits for its own tile (D279): its after, its first effect, the card's word; its Change… at the end of the After row (D280)
    [slotGo, `"${F.effect}"`], [slotGo, 'pv.AfterText = prov + ", once " + body.Component + " declares " + body.Slot'], [planToolGo, 'return w.Component + " to declare its " + w.Slot + " slot"'],
    [changes, "${stateText(it, 'after') ?? '—'}${change}</div>"],
    [changes, '<dt>Mode</dt>'], [changes, '<dt>Coding agent</dt>'], [changes, '<dt>Network</dt>'], [changes, '<dt>What it will be told</dt>'], [changes, 'sent exactly like this'],
    [changes, '<span class="lb">Before</span>'], [changes, '<span class="lb">After</span>'], [changes, "Agent's reason — not checked by xbin"], [changes, "The agent's title — not checked by xbin"],
    [changes, '${it.undoByHand}.'], [cards, '<b>${W.marker}</b>'], [cards, '>${W.markerShow}</button>']];
  const missing = lits.filter(([src, l]) => !src.includes(l)).map(([, l]) => l);
  check(!missing.length, `the review's and the cards' fixed words and xbind's format strings the tour draws are in the product's sources (${JSON.stringify(missing)} missing)`);
  const agent = WS.harness('claude'), rows = CW.sessionRows({ preview: { session: { asks: false, mode: 'auto', providerName: agent } } });
  const line = { create: (p) => go(F.create, p, `${tpl} (starter)`, 'yours'), start: (p) => `${go(F.start, p, agent, go(F.mode, 'auto'))}, which acts without asking`,
    bind: (c, sl, to) => go(F.bind, `${c}'s ${sl}`, to, '') };
  const PLANS = {
    p1: [['tile.create', line.create('apps/new-users'), null, 'apps/new-users'], ['agent.start', line.start('apps/new-users'), [1]]],
    // (the binding lines' needs, [1, 2], are D279's: "Needs line 1 and 2 — checked again once that exists")
    p2: [['tile.create', line.create('apps/wbr-bot'), null, 'apps/wbr-bot'], ['agent.start', line.start('apps/wbr-bot'), [1]],
      ['binding.set', line.bind('apps/wbr-bot', 'crm', 'apps/new-users'), [1, 2]], ['binding.set', line.bind('apps/wbr-bot', 'slack', 'apps/slack-bridge'), [1, 2]]],
  };
  const bad = [];
  const eq = (label, got, want) => { if (got !== want) bad.push(`${label}: ${JSON.stringify(got)} ≠ ${JSON.stringify(want)}`); };
  for (const [step, id] of [[2, 'p1'], [6, 'p2']]) {
    await f.click(`.steps .st[data-step="${step}"]`);
    await sleep(150);
    const d = await readPlan(f), want = PLANS[id];
    // (a binding: a slot wait, D279 — as xbind describes it, and pickable, D280)
    const slotOf = (l) => /'s (\w+) to (\S+)$/.exec(l);
    const wait = (l) => { const [, slot, to] = slotOf(l); return { beforeText: 'not bound', afterText: `${to}, once apps/wbr-bot declares ${slot}`, effects: [go(F.effect, 'apps/wbr-bot', slot)], pickable: true,
      args: { component: 'apps/wbr-bot', slot, provider: to }, wait: { on: 'slot', component: 'apps/wbr-bot', slot, tile: to, kind: 'http', service: '', role: 'reader' } }; };
    const items = want.map(([kind, l, needs], i) => ({ n: i + 1, kind, line: l, ...(needs ? { needs, deferred: true } : {}), ...(kind === 'binding.set' ? wait(l) : {}) }));
    const cs = { plan: true, agent: 'xbin/wsagent', items }, w = PW.planWords(cs, items.map((x) => x.n));
    const done = { plan: true, items: items.map((x) => ({ ...x, result: x.kind === 'binding.set' ? 'waiting' : 'applied' })) };
    eq(`${id} plan`, d.id, id);
    eq(`${id} bar`, d.bar.join(' · '), w.bar); eq(`${id} heading`, d.heading, w.heading); eq(`${id} intro`, d.intro, w.intro);
    eq(`${id} title label`, d.title, "The agent's title — not checked by xbin");
    eq(`${id} footer`, d.foot, w.footer.split(' · ')[0]); eq(`${id} buttons`, d.buttons.join('|'), [w.reject, DW.NOTE.ask, w.apply].join('|'));
    eq(`${id} lines`, d.items.length, items.length); eq(`${id} results' lines`, d.rItems.length, items.length);
    eq(`${id} results' heading`, d.rHeading, CW.resultsWords(done).title); eq(`${id} closing`, d.closing, PW.closingWords);
    items.forEach((x, i) => {
      const it = d.items[i] || {}, r = d.rItems[i] || {}, notes = PW.lineNotes(cs, x), L = `${id} line ${x.n}`;
      for (const v of [it, r]) { eq(`${L} sentence`, v.sen, x.line); eq(`${L} tag`, (v.tags || []).join('|'), CW.kindTag(x.kind)); eq(`${L} reason's label`, v.ql, "Agent's reason — not checked by xbin"); }
      eq(`${L} notes`, (it.notes || []).join(' · '), [notes.needs, notes.neededBy].filter(Boolean).join(' · '));
      if (x.kind === 'agent.start') for (const v of [it, r]) {
        eq(`${L} rows`, (v.dts || []).join('|'), 'Mode|Coding agent|Network|What it will be told'); eq(`${L} mode`, v.mode, rows.mode.tag); eq(`${L} mode's name`, v.modeName, 'auto');
        eq(`${L} coding agent`, v.agent, rows.agent); eq(`${L} sent`, v.sent, 'sent exactly like this');
      }
      if (x.kind === 'tile.create') {
        for (const v of [it, r]) { eq(`${L} before`, v.before, `nothing at ${want[i][3]}`); eq(`${L} after`, v.after, 'a new tile, yours'); eq(`${L} labels`, (v.labels || []).join('|'), 'Before|After'); }
        eq(`${L} by hand`, r.byhand, `${byHand(want[i][3])}.`);
      }
      if (x.kind !== 'binding.set') eq(`${L} result`, r.res, CW.resultOf({ result: 'applied' }).word);
      if (x.kind === 'binding.set') { // a line that waits for its own tile (D279), and its Change… (D280)
        const res = CW.resultOf(done.items[i]);
        for (const v of [it, r]) { eq(`${L} before`, v.before, CW.stateText(x, 'before')); eq(`${L} after`, v.after, CW.stateText(x, 'after')); }
        eq(`${L} effect`, it.effect, x.effects[0]); eq(`${L} result`, r.res, res.word); eq(`${L} result's text`, r.rt, res.text);
        eq(`${L} Change…`, it.change, PW.pickable(cs, x) ? PW.PICK.change : null); eq(`${L} Change… ends the After row`, it.changeLast, true); eq(`${L} no Change… on the results`, r.change, null);
      }
    });
    if (id === 'p2') eq(`${id} results' sentence`, d.rPara, PW.waitingWords(done));
  }
  // the cards: a plan that waits — the marker; decided — how many applied (ws_notify.go), each line's sentence and outcome, Open
  const word = WS.planLines({ lines: [{ n: 1, line: 'x', result: 'applied' }] })[0].word;
  await f.click('.steps .st[data-step="2"]');
  await sleep(120);
  let c = await readCards(f);
  eq('p1 marker', (c.p1?.marker || []).join(' '), `${WS.W.marker} ${WS.W.markerShow}`);
  await f.click('.steps .st[data-step="7"]');
  await sleep(120);
  c = await readCards(f);
  for (const id of ['p1', 'p2']) {
    const n = PLANS[id].length;
    eq(`${id} card's head`, c[id]?.head, go(F.head, n, n)); eq(`${id} card's button`, c[id]?.button, WS.W.open);
    eq(`${id} card's lines`, JSON.stringify((c[id]?.lines || []).map(([t, wd]) => [t, wd])), JSON.stringify(PLANS[id].map(([, l]) => [l, word])));
  }
  // …and the second plan's card while its bindings wait: the head counts what was applied of the lines chosen
  c = await f.evaluate(async () => {
    const api = (await import('./intro.js')).tour.testApi();
    api.draw(api.end(6));
    const card = document.querySelector('.stage .it.plan[data-plan="p2"]');
    const out = { head: card.querySelector('.ch b').textContent.trim(), lines: [...card.querySelectorAll('.pl-lines li')].map((l) => [l.querySelector('.lt').textContent.trim(), l.dataset.r, l.querySelector('.lst span').textContent.trim()]) };
    api.back();
    return out;
  });
  eq("p2 card's head while two lines wait", c.head, go(F.head, 2, 4));
  eq("p2 card's lines while two wait", JSON.stringify(c.lines.map(([t]) => t)), JSON.stringify(PLANS.p2.map(([, l]) => l)));
  // …each waiting line's word as the card says it, from the backend's own words for what it waits for (ws_tools_plan.go wsWaitsFor)
  const waitWord = (l) => WS.planLines({ lines: [{ n: 1, line: l, result: 'waiting', waits: `apps/wbr-bot to declare its ${/'s (\w+) to /.exec(l)[1]} slot` }] })[0].word;
  eq("p2 card's words while two wait", JSON.stringify(c.lines.map(([, r, wd]) => [r, wd])), JSON.stringify(PLANS.p2.map(([k, l]) => (k === 'binding.set' ? ['waiting', waitWord(l)] : ['applied', word]))));
  check(!bad.length, `every word of xbin's two reviews (both views) and of the plans' cards is the product's (${JSON.stringify(bad)})`);
}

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
    // ---- the tour's own pace: scene 1 as a person gets it, timed (compared below with the composed tempo's) ----
    let own = null;
    if (theme === 'dark') {
      const fo = await alone(page, true);
      const two = `Step 2 of ${await count(fo)}`;
      own = { pace: await pace(fo), move: await dockMove(fo) };
      await until(fo, (x) => x.step === two, 25000, 'scene 1 plays into scene 2 at the tour\'s own pace');
      const twoAt = await stepSeen(fo, two), wo = await watched(fo);
      own.ms = twoAt - Math.round(wo.play0.t);
      // …and scene 2's question, from its first character to its last: what the drawing does keeps its speed
      own.typed = await fo.evaluate(async () => {
        const { ASK } = await import('./intro-stage.js');
        const el = document.querySelector('.stage .s-comp .typed');
        return new Promise((res) => {
          let t0 = 0;
          const done = (ms) => { mo.disconnect(); res({ ms, chars: ASK.length }); };
          const mo = new MutationObserver(() => {
            const now = performance.now(), tx = el.textContent;
            if (tx && !t0) t0 = now;
            if (tx === ASK) done(Math.round(now - t0));
          });
          mo.observe(el, { childList: true, characterData: true, subtree: true });
          setTimeout(() => done(-1), 20000);
        });
      });
    }
    const f = await alone(page);
    const N = await count(f), of = (i) => `Step ${i} of ${N}`;
    check(N === 12, `${theme}: twelve scenes (${N})`);
    let s = await until(f, (x) => x.play === 'Pause', 6000, 'the tour starts by itself');
    check(s.step === of(1) && !s.end, `${theme}: it starts by itself at step 1, the stage in view (${JSON.stringify(s)})`);
    s = await until(f, (x) => x.step === of(2), 9000, 'it goes on to step 2');
    check(true, `${theme}: scene 1 plays into scene 2`);
    let w = await watched(f);
    if (own) {
      const composed = { move: await dockMove(f), ms: (await stepSeen(f, of(2))) - Math.round(w.play0.t) };
      check(own.pace === 2 && own.ms / composed.ms > 1.6 && own.ms / composed.ms < 2.2,
        `the tour gives the eye time: its pauses and its pointer's travel last twice what they were composed at (pace ${own.pace}; scene 1, pauses and travel but for one click, ${own.ms} ms against ${composed.ms} ms as composed)`);
      // 22 ms a character as composed (intro.js); stretched, it would be twice that
      check(own.move === composed.move && own.typed.ms > 0 && own.typed.ms < own.typed.chars * 22 * 1.5 + 300,
        `…and what the drawing itself does keeps its speed: a move of it ${own.move} (${composed.move} as composed), scene 2's ${own.typed.chars} characters typed in ${own.typed.ms} ms`);
    }
    check(w.poster?.tiles === 0 && w.poster?.callouts === 0 && w.play0?.step === of(1) && w.play0?.tiles === 0 && w.play0?.callouts === 0,
      `${theme}: scene 1 starts on an empty screen: no tile, no callout, before and as it plays (${JSON.stringify({ poster: w.poster, play0: w.play0 })})`);
    check(kinds(w.early.stage).length === 1 && kinds(w.early.cap).length === 1 && kinds(w.early.ctl).length === 1,
      `${theme}: the stage, the caption and the controls keep their boxes through the first 2.5 s of autoplay (${JSON.stringify(w.early)})`);
    if (theme === 'dark') {
      // the first plan's review, the tile taking shape, connected, its agent shown: played through, watched every frame
      await f.click('.steps .st[data-step="2"]');
      await until(f, (x) => x.step === of(7), 60000, 'scenes 3 to 6 play through');
      w = await watched(f);
      check(w.winLow.length === 0, `the tile agent's window never shows while under 90 % of the page is in place (${JSON.stringify(w.winLow.slice(0, 5))})`);
      check(w.cfg.length > 0 && w.cfg.every((r) => r > 0 && r < 1), `the Configure tab shows while the page is part built, neither empty nor whole (${w.cfg.length} frames, ${Math.min(...w.cfg)}–${Math.max(...w.cfg)})`);
      check(w.keyBad.length === 0, `the API key field never shows anything but dots (${JSON.stringify(w.keyBad.slice(0, 3))})`);
      // the second example: its plan reviewed, wbr-bot built, its waiting bindings applied by xbin, Send now — watched every frame
      await f.evaluate(() => { const W = window.__tour; W.order = {}; W.res = []; W.boundEarly = []; });
      await until(f, (x) => x.step === of(10), 60000, 'scenes 7 to 9 play through');
      w = await watched(f);
      const o = w.order, closed = w.res.find((r) => r.id === 'p2'), PW = await import(path.join(REPO, 'web/agent-plan-words.js'));
      check(o.p2res > 0 && o.slots > o.p2res && o.bound >= o.slots && o.card >= o.slots && w.boundEarly.length === 0,
        `wbr-bot's rows say bound, and the plan's card that its waiting lines were applied, only after the plan's results and once the page shows its two slots (${JSON.stringify({ order: o, early: w.boundEarly.slice(0, 3) })})`);
      check(!!closed && closed.t1 - closed.t0 >= PW.PLAN_CLOSE_MS - 60 && closed.t1 - closed.t0 <= PW.PLAN_CLOSE_MS + 600 && read('workspace-template/apps/welcome/intro.js').includes(`const PLAN_CLOSE_MS = ${PW.PLAN_CLOSE_MS};`),
        `the review closes itself PLAN_CLOSE_MS (${PW.PLAN_CLOSE_MS} ms, agent-plan-words.js) after its results, no click (${JSON.stringify(w.res)})`);
      // D281: each tile a plan made is on the screen as its review closes — the last press before it shows is the plan's Apply, none on the sidebar
      const by = ['crm', 'wbr'].map((id) => [id, w.shownAt[id]]);
      check(by.every(([, x]) => x && x.last && x.last[0] === 'plan-apply' && !x.last[2]) && read('workspace-template/shell/shell-agent.js').includes("addEventListener('bx-agent-created'"),
        `a tile a plan made appears on the screen without a click on the sidebar, as the shell opens it (bx-agent-created, D281) — ${JSON.stringify(by)}`);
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
      await f.click('.steps .st[data-step="9"]');
      const drawnTile = await f.evaluate(() => [...document.querySelectorAll('.s-menu .mq span, .s-menu .mi .ml')].map((e) => e.textContent.trim()));
      const realTile = await sh(page, (t) => t.tileMenuItems('apps/welcome').flatMap((x) => (x.kind === 'grid' ? x.cells.map((c) => c.label) : x.label ? [x.label] : [])));
      const agentLine = 'Ask my agent about this tile';
      check(read('workspace-template/shell/shell-agent.js').includes(`label: '${agentLine}'`), 'the tile menu\'s agent line is the shell\'s own words');
      const tileOk = inOrder(drawnTile.filter((x) => x !== agentLine).map(plain), realTile.map(plain));
      check(tileOk && drawnTile.indexOf(agentLine) === drawnTile.indexOf('Open full page') + 1,
        `the drawn tile menu is the real one's lines in its order (${JSON.stringify(drawnTile)} in ${JSON.stringify(realTile)})`);
      await f.click('.steps .st[data-step="11"]');
      const drawnCanvas = await f.evaluate(() => [...document.querySelectorAll('.s-menu .mi .ml')].map((e) => e.textContent.trim()));
      const drawnOpen = await f.evaluate(() => ({ find: document.querySelector('.s-sub .minput')?.textContent.trim(), rows: [...document.querySelectorAll('.s-sub .mi .ml')].map((e) => e.textContent.trim()) }));
      const realCanvas = await sh(page, (t) => t.canvasMenuItems().map((x) => x.label).filter(Boolean));
      const realOpen = await sh(page, (t) => t.canvasMenuItems()[0].items);
      check(inOrder(drawnCanvas.map(plain), realCanvas.map(plain)), `the drawn background menu is the real one's lines in order (${JSON.stringify(drawnCanvas)} in ${JSON.stringify(realCanvas)})`);
      check(drawnOpen.find === realOpen[0].placeholder && inOrder(drawnOpen.rows, [...drawnOpen.rows].sort()),
        `Open tile ▸: the find box's words (${drawnOpen.find}) and the tiles by name`);
      await f.click('.steps .st[data-step="10"]');
      const drawnTab = await f.evaluate(() => [...document.querySelectorAll('.s-menu .mi .ml')].map((e) => e.textContent.trim()));
      const modes = await import(path.join(REPO, 'workspace-template/shell/modes.js'));
      const layout = Object.values(modes.MODE_INFO).map((m) => m.label);
      const tabs = read('workspace-template/shell/shell-tabs.js'), blocks = read('workspace-template/shell/blocks.js');
      check(inOrder(drawnTab, ['Rename…', 'Add heading', 'Add text', ...layout, 'Close']) && drawnTab.includes('Rename…') && drawnTab.includes('Close')
        && layout.every((l) => drawnTab.includes(l)) && tabs.includes("label: 'Rename…'") && tabs.includes("label: 'Close'") && blocks.includes("label: 'Add heading'") && blocks.includes("label: 'Add text'"),
        `the drawn screen-tab menu is the shell's (${JSON.stringify(drawnTab)}; Layout ${JSON.stringify(layout)})`);
      await planWordsCheck(f, check);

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
    check(w.noSlack === 0, `${theme}: slack-bridge is listed under mine from the first frame (${w.noSlack} frames without it)`);
    check(w.planIn === 0 && w.planBare === 0, `${theme}: a plan's review is never drawn inside the dock, and its scrim covers the dock (${JSON.stringify({ inDock: w.planIn, bare: w.planBare })})`);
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
      await pace(fc, 1);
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
      await fc.click('.steps .st[data-step="9"]');
      h = await fc.evaluate(() => document.querySelector('.stage').classList.contains('menued'));
      check(h, 'a marker then shows its still (scene 10: the tile menu)');
      await fc.locator('.stage').screenshot({ path: `${OUT}/welcome-dark-canvas-card-s10.png` });
      // the small card's drawing: every still, the words inside their boxes, none over another
      const cut = [];
      for (const i of [2, 3, 4, 5, 6, 7, 8, 10, 11]) {
        await fc.click(`.steps .st[data-step="${i}"]`);
        await sleep(120);
        await fc.locator('.stage').screenshot({ path: `${OUT}/welcome-dark-canvas-card-s${i + 1}.png` });
        for (const x of await clipped(fc)) cut.push(`s${i + 1}: ${x}`);
      }
      check(cut.length === 0, `the small card's drawing clips no word of either page or a review, nor puts one over another (${JSON.stringify(cut)})`);
      for (const step of [2, 6]) {
        const po = await planOut(fc, step);
        check(po.on && !po.inDock && po.buttons.length === 3 && po.lines === po.ticked && po.out.length === 0 && !po.cut,
          `the small card's drawing keeps scene ${step + 1}'s review whole: its three buttons and its lines inside it (${JSON.stringify(po)})`);
      }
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
      // a phone in the shell: the stage, the caption and every control on screen without scrolling; the twelve
      // markers at least 24 px each way, with a gap between them
      const geo = await fp.evaluate(async () => {
        scrollTo(0, 0);
        await new Promise((r) => requestAnimationFrame(r));
        const r = (q) => document.querySelector(q).getBoundingClientRect(), ms = [...document.querySelectorAll('.steps .st')].map((b) => b.getBoundingClientRect());
        let gap = Infinity;
        for (const [i, a] of ms.entries()) for (const b of ms.slice(i + 1)) {
          const dx = Math.max(b.left - a.right, a.left - b.right), dy = Math.max(b.top - a.bottom, a.top - b.bottom);
          gap = Math.min(gap, Math.max(dx, dy));
        }
        return { vh: innerHeight, vw: innerWidth, stage: Math.round(r('.stage').bottom), cap: Math.round(r('.tour-cap').bottom), ctl: Math.round(r('.tour-ctl').bottom),
          right: Math.round(Math.max(...ms.map((m) => m.right), r('.tour-ctl').right)), w: Math.round(Math.min(...ms.map((m) => m.width))), h: Math.round(Math.min(...ms.map((m) => m.height))), gap: Math.round(gap) };
      });
      check(geo.ctl <= geo.vh && geo.cap <= geo.ctl && geo.right <= geo.vw && geo.w >= 24 && geo.h >= 24 && geo.gap >= 2,
        `${theme}: at 390 the stage, the caption and all the controls are on screen unscrolled; the markers ≥ 24 px with a gap (${JSON.stringify(geo)})`);
      check((await sideways(fp)) <= 0, `${theme}: no sideways scroll at 390 in the shell`);
      const app = await fp.evaluate(() => { const b = document.getElementById('onphone'); const a = b.querySelector('a'); return { shown: !b.hidden && b.getBoundingClientRect().height > 0, href: a.getAttribute('href'), target: a.target, words: b.textContent.replace(/\s+/g, ' ') }; });
      check(app.shown && app.href === '/xbin/devices?add=1' && app.target === '_blank' && /add a device/.test(app.words) && /Open the xbin app on this phone/.test(app.words),
        `${theme}: a phone's browser in the shell is shown the way to the app (${JSON.stringify(app).slice(0, 160)})`);
      if (theme === 'dark') {
        await fp.click('.steps .st[data-step="9"]');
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
    await pace(page.mainFrame(), 1);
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
        await until(f, (x) => x.play === 'Replay', 140000, 'the recorded tour ends');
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
