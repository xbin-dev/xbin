// hack/ui-harness/passes/welcome.js — the welcome tile (D278, D328), alone on
// a Tiled screen as a new workspace shows it. A first visit draws the
// showcase alone and centred — no notes board in the layout — stopped, under
// "Start the N-second showcase", N the scenes' own length (within a second of
// their sum, which the measured play agrees with); nothing starts by itself
// across what was the autoplay's wait (watched frame by frame). Each scene
// plays and stops on its last frame: Next is quiet while it plays and
// breathes only while it waits (never under reduced motion), and moves on by
// exactly one; → and Space go on, ← Home End and the markers play a scene
// from its start; after the last scene "See the working parts" replaces the
// showcase with the board, the record says so, and a reload opens on the
// board; "Watch the showcase again" plays it again; Skip records the visit;
// a note's link opens the board whatever the record says. The tour's own
// pace is checked once in real time — scene 1, pauses and pointer travel,
// takes twice as long as composed, while a transition of the drawing and
// scene 2's typing keep their speed. Reduced motion gets stills and no
// movement; a hovered note's picture moves and the others don't; deep links
// still open notes; "Open my workspace agent" (xbin:open-agent) opens the
// dock — and a page's message without the person's click doesn't; on a
// phone the dock leaves the top bar's button to close it; no sideways scroll
// at 360 and 390 px; no console error; both themes. The drawn menus are
// checked against the shell's own (tileMenuItems, canvasMenuItems, modes.js,
// the literals in shell-tabs.js and the agent's words): a line drawn must be
// a real line, in the real order. A plan's review and its cards are checked
// word for word against the product: the chrome's own functions
// (agent-plan-words.js planWords, lineNotes, closingWords; agent-chrome-
// words.js kindTag, resultsWords, sessionRows; agent-decide-words.js; the
// agent page's ws/words.js), and xbind's sentences against the format
// strings in internal/broker/plan.go, changeset.go, internal/server/
// planstart.go, plan_slotwait.go and the agent's ws_notify.go and
// ws_tools_plan.go — a binding line that waits for its own tile (D279) and
// its Change… (D280) included. A tile a plan made comes on the screen by
// itself as its review closes, never after a press on the sidebar (D281).
// The motion is held to its rules from inside the page, every animation
// frame (WATCH): the stage, the caption, the controls and the box under
// them keep their boxes from the first frame (the first 2.5 s of playing and
// across every scene's end, at 1280 and 390); no tile named welcome is ever
// drawn; slack-bridge is under mine from the first frame; scene 1 starts on
// an empty screen; the tile agent's window shows only once 90 % of the new
// tile's page is in place; the Configure tab shows while the page is part
// built, its key only dots; a plan's review is drawn over everything, the
// dock too, never inside it, and closes itself PLAN_CLOSE_MS after its
// results; in the second example wbr-bot's rows say bound — and the plan's
// card says its two waiting lines were applied — only after the plan's
// results and once the page shows the two slots. At 390 the stage, the
// caption, all twelve markers (each at least 24 px, with a gap) and the
// button are on screen without scrolling. No word of either example page,
// or of a review, is cut, outside its box or over another.
// Each scene's end, as it waits, at 1280×800, 1600×1000 and 390 px in both
// themes lands in out/welcome-<theme>-<w>-s<n>.png. WELCOME_VIDEO=1 also
// records a whole self-paced run in each theme (out/welcome-video-*), which
// takes three minutes a theme and asserts nothing but logs each scene's
// length. The click labels are welcomeClicks' (welcome-clicks.js); the
// board, the mental model and the way back from a note welcomeNotes'.
const path = require('path');
const { URL, OUT, fs, sleep, sh, login, openShell, tileFrame, checker, log } = require('../lib');
const { api, pace, record, reload, alone, tour, until, waiting, stays, startSeconds, sideways } = require('./welcome-lib');

const REPO = path.resolve(__dirname, '../../..');
const read = (p) => fs.readFileSync(path.join(REPO, p), 'utf8');
const PREFS = `${URL}/api/xbin/prefs/layout`;

// WATCH: added to a context before the tile loads, it records in the welcome
// page, every animation frame from when the tour shows (and the showcase is
// the view): each box the stage, the caption block, the controls and the box
// under them had (document coordinates), those of the first 2.5 s of playing
// apart; the first frame and the first playing frame; every change of the
// tour's state (mode, scene, when); and what the stage drew that the rules
// forbid. And a busy machine when the pass says so (window.__late, ms):
// every timer the tour sets fires that much late (window.__lateN counts them).
const WATCH = () => {
  if (!/\/c\/apps\/welcome\//.test(location.pathname)) return;
  const setT = window.setTimeout;
  window.__late = 0; window.__lateN = 0;
  window.setTimeout = function (fn, ms, ...a) {
    if (!(window.__late > 0) || !/intro\.js/.test(new Error().stack || '')) return setT.call(window, fn, ms, ...a);
    window.__lateN++;
    return setT.call(window, fn, (Number(ms) || 0) + window.__late, ...a);
  };
  const W = window.__tour = { boxes: { stage: {}, cap: {}, ctl: {}, foot: {} }, early: { stage: {}, cap: {}, ctl: {}, foot: {} }, frames: 0, play0: null, poster: null,
    modes: [], welcome: 0, winLow: [], cfg: [], keyBad: [], playing: false,
    noSlack: 0, planIn: 0, planBare: 0, res: [], cur: null, order: {}, boundEarly: [], presses: [], shownAt: {} };
  const box = (e) => { const r = e.getBoundingClientRect(); return [r.x + scrollX, r.y + scrollY, r.width, r.height].map((v) => Math.round(v)).join(','); };
  const tick = () => {
    const root = document.querySelector('.tour.ready'), st = root?.querySelector('.stage');
    if (st && document.body.dataset.view === 'showcase') {
      const now = performance.now(), q = (x) => root.querySelector(x);
      const mode = root.dataset.mode, at = Number(root.dataset.at), playing = mode === 'playing';
      const shown = [...st.querySelectorAll('.s-tile')].filter((t) => getComputedStyle(t).opacity > 0.01);
      if (!W.poster) W.poster = { mode, tiles: shown.length, callouts: st.querySelectorAll('.s-co').length };
      if (playing && !W.play0) W.play0 = { t: now, at, tiles: shown.length, callouts: st.querySelectorAll('.s-co').length };
      const last = W.modes.at(-1);
      if (!last || last[0] !== mode || last[1] !== at) W.modes.push([mode, at, Math.round(now)]);
      W.frames++;
      W.playing = playing;
      for (const [k, el] of [['stage', st], ['cap', q('.tour-cap')], ['ctl', q('.tour-ctl')], ['foot', q('.tour-foot')]]) {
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
// how late each of the tour's timers fires on the busy machine the light theme's run forces (WATCH)
const LATE = 6;
// when the watcher saw the tour go into a state (ms on the page's clock), waited for in the page: the state is in
// the document a frame before the watcher's next tick records it (null: never recorded within ms)
const seenAt = (f, mode, at, ms = 5000) => f.evaluate(([mode, at, ms]) => new Promise((res) => {
  const t0 = performance.now();
  const look = () => {
    const hit = window.__tour.modes.find((x) => x[0] === mode && x[1] === at);
    if (hit) return res(hit[2]);
    if (performance.now() - t0 > ms) return res(null);
    requestAnimationFrame(look);
  };
  look();
}), [mode, at, ms]);
// how long each scene played: from the frame it started playing to the frame it waited (ms, by scene)
const played = (modes) => {
  const out = {};
  modes.forEach(([m, at, t], i) => { if (m !== 'playing') return; const w = modes.slice(i + 1).find((x) => x[0] === 'waiting' && x[1] === at); const o = modes.slice(i + 1).find((x) => x[0] === 'playing'); if (w && (!o || o[2] >= w[2])) out[at] = w[2] - t; });
  return out;
};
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
  await api(f, 'still', step);
  return f.evaluate(() => {
    const p = document.querySelector('.stage .s-plan'), d = p.querySelector('.pl-dlg'), r = d.getBoundingClientRect(), views = p.querySelector('.pl-views');
    const out = (q) => { const x = q.getBoundingClientRect(); return x.width < 1 || x.bottom > r.bottom + 1 || x.right > r.right + 1 || x.left < r.left - 1 || x.top < r.top - 1; };
    const bs = [...p.querySelectorAll('.pl-frev .pb')], its = [...p.querySelectorAll('.pl-rev .pl-it')];
    return { on: p.classList.contains('on') && !p.classList.contains('res'), inDock: !!p.closest('.s-dock'), buttons: bs.map((b) => b.textContent.trim()), lines: its.length,
      ticked: p.querySelectorAll('.pl-rev .tick.on').length, out: [...bs, ...its].filter(out).map((e) => e.textContent.trim().slice(0, 30)), cut: views.scrollHeight > views.clientHeight + 1 };
  });
}
// each still (the slideshow's picture of a scene, reduced motion's tour) shows the control its scene taught: the plan's review, the half-built page and its note, Configure
// connected, the session's window; the second plan's review, the slots bound by xbin, the PDF sent
async function stillsShow(f, theme, w, check) {
  const at = async (i) => { await api(f, 'still', i); return f.evaluate(() => {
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

// the narrow desktop drawing (a small card's, a tile beside another): every still, the words inside their boxes, none
// over another, both plans' reviews whole; each still's picture in out/welcome-dark-<name>-s<n>.png
async function smallWhole(f, name, label, check) {
  const cut = [];
  for (const i of [2, 3, 4, 5, 6, 7, 8, 10, 11]) {
    await api(f, 'still', i);
    await f.locator('.stage').screenshot({ path: `${OUT}/welcome-dark-${name}-s${i + 1}.png` });
    for (const x of await clipped(f)) cut.push(`s${i + 1}: ${x}`);
  }
  check(cut.length === 0, `${label} clips no word of either page or a review, nor puts one over another (${JSON.stringify(cut)})`);
  for (const step of [2, 6]) {
    const po = await planOut(f, step);
    check(po.on && !po.inDock && po.buttons.length === 3 && po.lines === po.ticked && po.out.length === 0 && !po.cut,
      `${label} keeps scene ${step + 1}'s review whole: its three buttons and its lines inside it (${JSON.stringify(po)})`);
  }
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
  const F = { create: 'Create the tile %s from the template %s — %s', start: 'Start a tile agent %s — %s, %s', mode: 'in its mode %q', bind: 'Bind %s to %s%s', head: '%d of %d changes applied',
    effect: 'applies once %s declares the slot %s; nothing is bound until then' }; // (a slot wait's first effect: plan_slotwait.go slotWaitWords)
  const byHand = (p) => `xbin doesn't delete tiles: deleting ${p} is yours to do, from its tile menu (Delete…)`;
  const lits = [[planGo, `"${F.create}"`], [planGo, 'whose := "yours"'], [planGo, 'BeforeText: "nothing at " + a.Path'], [planGo, '"a new tile, "+whose'],
    [planGo, 'tpl = t.Title + " (" + a.Template + ")"'], [planGo, 'UndoByHand: "xbin doesn\'t delete tiles: deleting " + a.Path + " is yours to do, from its tile menu (Delete…)"'],
    [startGo, `"${F.start}"`], [startGo, `"${F.mode}"`], [startGo, 'pv.Line += ", which acts without asking"'], [csGo, `"${F.bind}"`], [csGo, 'slot := body.Component + "\'s " + body.Slot'],
    [csGo, 'return "not bound"'], [notifyGo, `"${F.head}"`],
    // a binding line that waits for its own tile (D279): its after, its first effect, the card's word; its Change… at the end of the After row (D280)
    [slotGo, `"${F.effect}"`], [slotGo, 'pv.AfterText = prov + ", once " + body.Component + " declares " + body.Slot'], [planToolGo, 'return w.Component + " to declare its " + w.Slot + " slot"'],
    [changes, "${outlined(stateText(it, 'after')) ?? '—'}${change}</div>"], // (outlined: a one-line state is drawn as it is; an outline a line a block, D362)
    [changes, '<dt>Mode</dt>'], [changes, '<dt>Coding agent</dt>'], [changes, '<dt>Network</dt>'], [changes, '<dt>What it will be told</dt>'], [changes, 'sent exactly like this'],
    [changes, '<span class="lb">Before</span>'], [changes, '<span class="lb">After</span>'], [changes, "The agent's reason, not checked by xbin"], [changes, "The agent's title, not checked by xbin"],
    [changes, '${it.undoByHand}.'], [cards, '<b>${W.marker}</b>'], [cards, '>${W.markerShow}</button>']];
  const missing = lits.filter(([src, l]) => !src.includes(l)).map(([, l]) => l);
  check(!missing.length, `the review's and the cards' fixed words and xbind's format strings the tour draws are in the product's sources (${JSON.stringify(missing)} missing)`);
  const agent = WS.harness('claude'), rows = CW.sessionRows({ preview: { session: { asks: false, mode: 'auto', providerName: agent } } });
  const line = { create: (p) => go(F.create, p, `${tpl} (starter)`, 'yours'), start: (p) => `${go(F.start, `in ${p}`, agent, go(F.mode, 'auto'))}, which acts without asking`,
    bind: (c, sl, to) => go(F.bind, `${c}'s ${sl}`, to, '') };
  const PLANS = {
    p1: [['tile.create', line.create('apps/new-users'), null, 'apps/new-users'], ['agent.start', line.start('apps/new-users'), [1]]],
    // (the binding lines' needs, [1, 2], are D279's: "Needs line 1 and 2, checked again once that exists")
    p2: [['tile.create', line.create('apps/wbr-bot'), null, 'apps/wbr-bot'], ['agent.start', line.start('apps/wbr-bot'), [1]],
      ['binding.set', line.bind('apps/wbr-bot', 'crm', 'apps/new-users'), [1, 2]], ['binding.set', line.bind('apps/wbr-bot', 'slack', 'apps/slack-bridge'), [1, 2]]],
  };
  const bad = [];
  const eq = (label, got, want) => { if (got !== want) bad.push(`${label}: ${JSON.stringify(got)} ≠ ${JSON.stringify(want)}`); };
  for (const [step, id] of [[2, 'p1'], [6, 'p2']]) {
    await api(f, 'still', step);
    const d = await readPlan(f), want = PLANS[id];
    // (a binding: a slot wait, D279 — as xbind describes it, and pickable, D280)
    const slotOf = (l) => /'s (\w+) to (\S+)$/.exec(l);
    const wait = (l) => { const [, slot, to] = slotOf(l); return { beforeText: 'not bound', afterText: `${to}, once apps/wbr-bot declares ${slot}`, effects: [go(F.effect, 'apps/wbr-bot', slot)], pickable: true,
      args: { component: 'apps/wbr-bot', slot, provider: to }, wait: { on: 'slot', component: 'apps/wbr-bot', slot, tile: to, kind: 'http', service: '', role: 'reader' } }; };
    const items = want.map(([kind, l, needs], i) => ({ n: i + 1, kind, line: l, ...(needs ? { needs, deferred: true } : {}), ...(kind === 'binding.set' ? wait(l) : {}) }));
    const cs = { plan: true, agent: 'xbin/wsagent', items }, w = PW.planWords(cs, items.map((x) => x.n));
    const done = { plan: true, items: items.map((x) => ({ ...x, result: x.kind === 'binding.set' ? 'waiting' : 'applied' })) };
    eq(`${id} plan`, d.id, id);
    eq(`${id} bar`, JSON.stringify(d.bar), JSON.stringify([w.bar])); eq(`${id} heading`, d.heading, w.heading); eq(`${id} intro`, d.intro, w.intro);
    eq(`${id} title label`, d.title, "The agent's title, not checked by xbin");
    eq(`${id} footer`, d.foot, w.footer.slice(0, w.footer.indexOf(', applied'))); // (the stage says the count, the review's first words) eq(`${id} buttons`, d.buttons.join('|'), [w.reject, DW.NOTE.ask, w.apply].join('|'));
    eq(`${id} lines`, d.items.length, items.length); eq(`${id} results' lines`, d.rItems.length, items.length);
    eq(`${id} results' heading`, d.rHeading, CW.resultsWords(done).title); eq(`${id} closing`, d.closing, PW.closingWords);
    items.forEach((x, i) => {
      const it = d.items[i] || {}, r = d.rItems[i] || {}, notes = PW.lineNotes(cs, x), L = `${id} line ${x.n}`;
      for (const v of [it, r]) { eq(`${L} sentence`, v.sen, x.line); eq(`${L} tag`, (v.tags || []).join('|'), CW.kindTag(x.kind)); eq(`${L} reason's label`, v.ql, "The agent's reason, not checked by xbin"); }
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
  await api(f, 'still', 2);
  let c = await readCards(f);
  eq('p1 marker', (c.p1?.marker || []).join(' '), `${WS.W.marker} ${WS.W.markerShow}`);
  await api(f, 'still', 7);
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

// how long a move of the drawing takes (the stage's dock opening: --t-move)
const dockMove = (f) => f.evaluate(() => getComputedStyle(document.querySelector('.stage .s-dock')).transitionDuration.split(',')[0].trim());
// the welcome notes' pictures: how many animations each one holds
const minis = (f) => f.evaluate(() => [...document.querySelector('welcome-notes').shadowRoot.querySelectorAll('.note.go svg.mini')]
  .map((s) => s.getAnimations({ subtree: true }).length));
const crumb = (f) => f.evaluate(() => document.querySelector('welcome-notes').shadowRoot.querySelector('nav.crumbs .here')?.textContent.trim() ?? '');
const dockOpen = (page) => page.evaluate(() => !!document.querySelector('bx-shell')?.shadowRoot?.querySelector('bx-agent-dock[open]'));
// how many scenes the tour has, read from its markers
const count = (f) => f.$$eval('.steps .st', (b) => b.length);

// The first visit as the page draws it: only the showcase in the layout (the board, the phone's note and anything
// of the notes have no box), its column centred in the tile both ways (or starting at the top where it is taller)
const firstVisit = (f) => f.evaluate(() => {
  const r = (q) => document.querySelector(q)?.getBoundingClientRect(), sc = r('.showcase .sc'), vw = document.documentElement.clientWidth, vh = innerHeight;
  const notes = r('welcome-notes'), parts = r('.view.parts');
  const left = sc.left, right = vw - sc.right, top = sc.top + scrollY, bottom = Math.max(vh, document.documentElement.scrollHeight) - (sc.bottom + scrollY);
  return { view: document.body.dataset.view, notes: notes ? notes.width * notes.height : 0, parts: parts ? parts.width * parts.height : 0,
    left: Math.round(left), right: Math.round(right), top: Math.round(top), bottom: Math.round(bottom), tall: sc.height > vh - 24 };
});
const centred = (g) => g.view === 'showcase' && g.notes === 0 && g.parts === 0 && Math.abs(g.left - g.right) <= 2 && (g.tall ? g.top <= 24 : Math.abs(g.top - g.bottom) <= 2);

// every scene's end as it waits — the frame Next leaves the person on; the boxes of the stage, the caption, the
// controls and the box under them in each
async function ends(f, theme, w) {
  const n = await count(f), seen = new Set();
  for (let i = 0; i < n; i++) {
    await api(f, 'at', i);
    await sleep(120);
    seen.add(JSON.stringify(await f.evaluate(() => ['.stage', '.tour-cap', '.tour-ctl', '.tour-foot'].map((x) => { const r = document.querySelector(x).getBoundingClientRect(); return [r.x + scrollX, r.y + scrollY, r.width, r.height].map(Math.round); }))));
    await f.locator('.tour').screenshot({ path: `${OUT}/welcome-${theme}-${w}-s${i + 1}.png` });
  }
  log('wrote', `welcome-${theme}-${w}-s1…${n}.png`);
  return { n, boxes: [...seen] };
}

// Play scenes from → to as a person does: Next when each waits. each(i, s) after scene i waits; while each plays,
// Next is quiet and doesn't breathe; as each waits, it breathes and the tour is on exactly that scene.
async function walk(f, from, to, check, label, each) {
  for (let i = from; i <= to; i++) {
    if (i > from) {
      await f.click('#tour [data-next]');
      const p = await tour(f);
      check(p.mode === 'playing' && p.at === i && p.off && !p.breathes && !p.primary, `${label}: Next plays scene ${i + 1} — exactly one on — and is quiet, not breathing, while it plays (${JSON.stringify(p)})`);
    }
    const s = await waiting(f, i, 60000);
    if (each) await each(i, s);
  }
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
    // ---- a first visit as a person gets it: the showcase alone, centred, stopped; the tour's own pace ----
    let own = null;
    if (theme === 'dark') {
      const fo = await alone(page, { own: true });
      const g = await firstVisit(fo);
      check(centred(g), `a first visit draws the showcase alone — no notes board in the layout — centred in the tile (${JSON.stringify(g)})`);
      const idle = await stays(fo, 3000, 'idle');
      check(idle.bad === 0 && idle.moving === 0 && idle.frames > 30, `it doesn't start by itself: idle on every frame for 3 s after it shows, past the old autoplay's wait, nothing moving (${JSON.stringify(idle)})`);
      const s0 = await tour(fo);
      const ls = await api(fo, 'lengths', 2), secs = await startSeconds(fo), sum = ls.reduce((a, b) => a + b, 0);
      check(await pace(fo) === 2 && /^Start the \d+-second showcase$/.test(s0.next) && s0.primary && !s0.breathes && Math.abs(secs - sum / 1000) <= 1,
        `one primary button, quiet until a scene has played: "${s0.next}" — N within a second of the scenes' own length at the tour's pace (${(sum / 1000).toFixed(1)} s: ${ls.join(' ')})`);
      own = { pace: await pace(fo), move: await dockMove(fo), scene1: ls[0] };
      await fo.click('#tour [data-next]');
      await waiting(fo, 0, 25000);
      const w0 = await watched(fo), t0 = await seenAt(fo, 'playing', 0), t1 = await seenAt(fo, 'waiting', 0);
      own.ms = t1 - t0;
      check(w0.poster?.tiles === 0 && w0.poster?.callouts === 0 && w0.play0?.at === 0 && w0.play0?.tiles === 0,
        `scene 1 starts on an empty screen: no tile, no callout, before and as it plays (${JSON.stringify({ poster: w0.poster, play0: w0.play0 })})`);
      check(own.ms >= own.scene1 - 50 && own.ms <= own.scene1 * 1.03 + 150, `scene 1 played for as long as the scenes say at the tour's pace: ${own.ms} ms against ${own.scene1} ms`);
      // …and scene 2's question, from its first character to its last: what the drawing does keeps its speed
      const typed = fo.evaluate(async () => {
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
      await fo.click('#tour [data-next]');
      own.typed = await typed;
    }
    const f = await alone(page);
    const N = await count(f);
    check(N === 12, `${theme}: twelve scenes (${N})`);
    let s = await tour(f);
    check(s.view === 'showcase' && s.mode === 'idle' && /^Start the \d+-second showcase$/.test(s.next) && !s.end, `${theme}: a first visit: the showcase, stopped, its start button (${JSON.stringify(s)})`);
    if (theme === 'light') {
      const idle = await stays(f, 2500, 'idle');
      check(idle.bad === 0 && idle.moving === 0, `${theme}: nothing starts by itself (${JSON.stringify(idle)})`);
    }
    await f.click('#tour [data-next]');
    s = await tour(f);
    check(s.mode === 'playing' && s.at === 0 && s.off && s.next === 'Next', `${theme}: Start plays scene 1, the button now a quiet Next (${JSON.stringify(s)})`);
    s = await waiting(f, 0, 15000);
    check(s.breathes > 0 && s.primary && !s.off && s.current === '0', `${theme}: scene 1 stops on its last frame and waits: Next, the accent's, breathing (${JSON.stringify(s)})`);
    const still1 = await stays(f, 1500, 'waiting');
    check(still1.bad === 0 && still1.moving === 0, `${theme}: …and stays there, nothing moving, until the person goes on (${JSON.stringify(still1)})`);
    let w = await watched(f);
    check(kinds(w.early.stage).length === 1 && kinds(w.early.cap).length === 1 && kinds(w.early.ctl).length === 1 && kinds(w.early.foot).length === 1,
      `${theme}: the stage, the caption, the controls and the box under them keep their boxes through the first 2.5 s of playing (${JSON.stringify(w.early)})`);
    if (theme === 'dark') {
      // the whole tour as a person takes it, at the composed tempo, watched every frame: the first plan's review, the
      // tile taking shape, connected, its agent shown; the second example; the menus
      await walk(f, 0, N - 1, check, theme, async (i) => {
        if (i < N - 1) { const x = await tour(f); if (!(x.breathes > 0)) check(false, `${theme}: scene ${i + 1} waits with Next breathing (${JSON.stringify(x)})`); }
      });
      // the walk ends as the document says the last scene waits — a frame before the watcher's next tick records it
      // (seenAt). Read then, the watch has no end for that scene and it has no measured length: "12:?/6690", once,
      // with 32 instances on the machine. The watch is read once the watcher has it.
      await seenAt(f, 'waiting', N - 1);
      w = await watched(f);
      check(w.winLow.length === 0, `the tile agent's window never shows while under 90 % of the page is in place (${JSON.stringify(w.winLow.slice(0, 5))})`);
      check(w.cfg.length > 0 && w.cfg.every((r) => r > 0 && r < 1), `the Configure tab shows while the page is part built, neither empty nor whole (${w.cfg.length} frames, ${Math.min(...w.cfg)}–${Math.max(...w.cfg)})`);
      check(w.keyBad.length === 0, `the API key field never shows anything but dots (${JSON.stringify(w.keyBad.slice(0, 3))})`);
      const o = w.order, closed = w.res.find((r) => r.id === 'p2'), PW = await import(path.join(REPO, 'web/agent-plan-words.js'));
      check(o.p2res > 0 && o.slots > o.p2res && o.bound >= o.slots && o.card >= o.slots && w.boundEarly.length === 0,
        `wbr-bot's rows say bound, and the plan's card that its waiting lines were applied, only after the plan's results and once the page shows its two slots (${JSON.stringify({ order: o, early: w.boundEarly.slice(0, 3) })})`);
      check(!!closed && closed.t1 - closed.t0 >= PW.PLAN_CLOSE_MS - 60 && closed.t1 - closed.t0 <= PW.PLAN_CLOSE_MS + 600 && read('workspace-template/apps/welcome/intro.js').includes(`const PLAN_CLOSE_MS = ${PW.PLAN_CLOSE_MS};`),
        `the review closes itself PLAN_CLOSE_MS (${PW.PLAN_CLOSE_MS} ms, agent-plan-words.js) after its results, no click (${JSON.stringify(w.res)})`);
      // D281: each tile a plan made is on the screen as its review closes — the last press before it shows is the plan's Apply, none on the sidebar
      const by = ['crm', 'wbr'].map((id) => [id, w.shownAt[id]]);
      check(by.every(([, x]) => x && x.last && x.last[0] === 'plan-apply' && !x.last[2]) && read('workspace-template/shell/shell-agent.js').includes("addEventListener('bx-agent-created'"),
        `a tile a plan made appears on the screen without a click on the sidebar, as the shell opens it (bx-agent-created, D281) — ${JSON.stringify(by)}`);
      // the length the button says against the play: each scene as measured, at the composed tempo, with the scenes' sum there
      // (each scene on its own: a frame either side of its start and end, and timers that fire late on a loaded machine,
      // a few ms each — while a click or a pause the count forgot would be 220 ms or more in one scene)
      const lens1 = await api(f, 'lengths', 1), took = played(w.modes), sum1 = lens1.reduce((a, b) => a + b, 0), ran = Object.values(took).reduce((a, b) => a + b, 0);
      const off = lens1.filter((l, i) => !(took[i] >= l - 50 && took[i] <= l * 1.03 + 150));
      check(Object.keys(took).length === N && off.length === 0,
        `the scenes played for as long as their lengths say: ${(ran / 1000).toFixed(1)} s measured against ${(sum1 / 1000).toFixed(1)} s at the composed tempo, each within a frame early and 3 % + 150 ms late (${lens1.map((l, i) => `${i + 1}:${took[i] ?? '?'}/${l}`).join(' ')})`);
      // the tour's own pace: scene 1 (pauses and travel but for one click) twice its composed length; typing as composed
      check(own.pace === 2 && own.ms / took[0] > 1.6 && own.ms / took[0] < 2.2,
        `the tour gives the eye time: its pauses and its pointer's travel last twice what they were composed at (pace ${own.pace}; scene 1 ${own.ms} ms against ${took[0]} ms as composed)`);
      check(own.move === await dockMove(f) && own.typed.ms > 0 && own.typed.ms < own.typed.chars * 22 * 1.5 + 300,
        `…and what the drawing itself does keeps its speed: a move of it ${own.move} (${await dockMove(f)} as composed), scene 2's ${own.typed.chars} characters typed in ${own.typed.ms} ms`);
    } else {
      // a busy machine, forced: each timer the tour sets fires LATE ms late. Scene 2 — its question typed in 77 steps,
      // 83 in all — still plays for its length: its steps are laid end to end, one late timer is all that shows (they
      // added up once, the typing slower than composed: "2:5200/4884" with 32 instances on the machine)
      await f.evaluate((ms) => { window.__late = ms; window.__lateN = 0; }, LATE);
      await walk(f, 0, 1, check, theme);
      await seenAt(f, 'waiting', 1);
      const lateN = await f.evaluate(() => { window.__late = 0; return window.__lateN; });
      const len2 = (await api(f, 'lengths', 1))[1], took2 = played((await watched(f)).modes)[1];
      check(lateN >= 83 && took2 >= len2 - 50 && took2 <= len2 * 1.03 + 150,
        `${theme}: on a busy machine — ${lateN} of the tour's timers each ${LATE} ms late, forced — scene 2 plays for its length: ${took2} ms against ${len2} ms, within a frame early and 3 % + 150 ms late`);
      // a marker plays its scene from its start, and it waits there
      await f.click(`.steps .st[data-step="${N - 1}"]`);
      s = await tour(f);
      check(s.mode === 'playing' && s.at === N - 1, `${theme}: a marker plays that scene (${JSON.stringify(s)})`);
      await waiting(f, N - 1, 30000);
    }
    // the end: the way on to the working parts, Replay, the agent — and nothing after it
    s = await tour(f);
    check(s.end && s.next === 'See the working parts' && s.breathes > 0 && s.at === N - 1, `${theme}: after the last scene the button is the way on, breathing, with the end's panel under it (${JSON.stringify(s)})`);
    await until(f, (x) => x.running === 0, 2000, 'the end frame settles (the pointer fades out)');
    const rest = await stays(f, 1500, 'waiting');
    check(rest.bad === 0 && rest.moving === 0, `${theme}: it never loops: still at the end for 1.5 s once settled, nothing running (${JSON.stringify(rest)})`);
    // the keys and the markers: ← plays the scene before, → goes on as Next, Home and End
    await page.keyboard.press('ArrowLeft');
    s = await tour(f);
    check(s.mode === 'playing' && s.at === N - 2, `${theme}: ← plays the scene before from its start (${JSON.stringify(s)})`);
    await waiting(f, N - 2, 30000);
    await page.keyboard.press('ArrowRight');
    s = await tour(f);
    check(s.mode === 'playing' && s.at === N - 1, `${theme}: → goes on as Next does (${JSON.stringify(s)})`);
    await page.keyboard.press('Home');
    check((await tour(f)).at === 0, `${theme}: Home, the first scene`);
    await page.keyboard.press('End');
    s = await tour(f);
    check(s.at === N - 1 && s.mode === 'playing', `${theme}: End, the last (${JSON.stringify(s)})`);
    const label = await f.getAttribute('.steps .st[data-step="2"]', 'aria-label');
    check(/^Step 3: /.test(label || ''), `${theme}: a marker says its step in words (${label})`);
    await waiting(f, N - 1, 30000);
    await f.click('[data-replay]');
    s = await tour(f);
    check(s.mode === 'playing' && s.at === 0 && !s.end, `${theme}: Replay plays it again from scene 1 (${JSON.stringify(s)})`);
    await api(f, 'at', N - 1);

    if (theme === 'dark') {
      // the drawn menus are the shell's own lines, in its order
      await api(f, 'still', 9);
      const drawnTile = await f.evaluate(() => [...document.querySelectorAll('.s-menu .mq span, .s-menu .mi .ml')].map((e) => e.textContent.trim()));
      const realTile = await sh(page, (t) => t.tileMenuItems('apps/welcome').flatMap((x) => (x.kind === 'grid' ? x.cells.map((c) => c.label) : x.label ? [x.label] : [])));
      const agentLine = 'Ask my agent about this tile';
      check(read('workspace-template/shell/shell-agent.js').includes(`label: '${agentLine}'`), 'the tile menu\'s agent line is the shell\'s own words');
      const tileOk = inOrder(drawnTile.filter((x) => x !== agentLine).map(plain), realTile.map(plain));
      check(tileOk && drawnTile.indexOf(agentLine) === drawnTile.indexOf('Open full page') + 1,
        `the drawn tile menu is the real one's lines in its order (${JSON.stringify(drawnTile)} in ${JSON.stringify(realTile)})`);
      await api(f, 'still', 11);
      const drawnCanvas = await f.evaluate(() => [...document.querySelectorAll('.s-menu .mi .ml')].map((e) => e.textContent.trim()));
      const drawnOpen = await f.evaluate(() => ({ find: document.querySelector('.s-sub .minput')?.textContent.trim(), rows: [...document.querySelectorAll('.s-sub .mi .ml')].map((e) => e.textContent.trim()) }));
      const realCanvas = await sh(page, (t) => t.canvasMenuItems().map((x) => x.label).filter(Boolean));
      const realOpen = await sh(page, (t) => t.canvasMenuItems()[0].items);
      check(inOrder(drawnCanvas.map(plain), realCanvas.map(plain)), `the drawn background menu is the real one's lines in order (${JSON.stringify(drawnCanvas)} in ${JSON.stringify(realCanvas)})`);
      check(drawnOpen.find === realOpen[0].placeholder && inOrder(drawnOpen.rows, [...drawnOpen.rows].sort()),
        `Open tile ▸: the find box's words (${drawnOpen.find}) and the tiles by name`);
      await api(f, 'still', 10);
      const drawnTab = await f.evaluate(() => [...document.querySelectorAll('.s-menu .mi .ml')].map((e) => e.textContent.trim()));
      const modes = await import(path.join(REPO, 'workspace-template/shell/modes.js'));
      const layout = Object.values(modes.MODE_INFO).map((m) => m.label);
      const tabs = read('workspace-template/shell/shell-tabs.js'), blocks = read('workspace-template/shell/blocks.js');
      check(inOrder(drawnTab, ['Rename…', 'Add heading', 'Add text', ...layout, 'Close']) && drawnTab.includes('Rename…') && drawnTab.includes('Close')
        && layout.every((l) => drawnTab.includes(l)) && tabs.includes("label: 'Rename…'") && tabs.includes("label: 'Close'") && blocks.includes("label: 'Add heading'") && blocks.includes("label: 'Add text'"),
        `the drawn screen-tab menu is the shell's (${JSON.stringify(drawnTab)}; Layout ${JSON.stringify(layout)})`);
      await planWordsCheck(f, check);

      // xbin:open-agent: a page's own message opens nothing — not while the person is
      // elsewhere, not once their last click in it has gone cold — and the person's click does
      await api(f, 'at', N - 1);
      // (a click in the shell, on what does nothing there: the workspace's own mark, by name. A place in the sidebar,
      // 110,660, was its figures once; when the sections became tabs (D405) it was the admin tile's row, the admin
      // tile opened beside this one, and everything after it at 1280 was measured in a tile half as wide)
      await page.click('bx-shell .top .logo');
      await f.evaluate(() => parent.postMessage({ type: 'xbin:open-agent' }, '*'));
      await sleep(600);
      check(!(await dockOpen(page)), 'a page\'s xbin:open-agent while the person works elsewhere opens nothing');
      // (Playwright's evaluate is itself a gesture: the page sends it later, by its own timer —
      // a click's activation lasts 5 s in Chromium)
      await f.click('.tour-cap');
      await f.evaluate(() => { setTimeout(() => parent.postMessage({ type: 'xbin:open-agent' }, '*'), 5600); });
      await sleep(6300);
      check(!(await dockOpen(page)), 'nor once the person\'s last click in the tile has gone cold');
      await f.click('[data-open-agent]');
      await sleep(1500);
      check(await dockOpen(page), '"Open my workspace agent" opens the dock, as the chip does');
      const about = await page.evaluate(() => document.querySelector('bx-shell').shadowRoot.querySelector('bx-agent-dock')?.context ?? null);
      check(about === null, `…about nothing: the welcome tile isn't made the next message's subject (${JSON.stringify(about)})`);
      await page.click('button.chip.agent');
      await sleep(400);
      check(!(await dockOpen(page)), 'the chip closes it again');
    }
    // what follows is measured in the tile alone, the screen's whole width its own: nothing the pass did opened another
    const beside = await sh(page, (t) => t.openTiles.map((o) => o.path));
    check(JSON.stringify(beside) === '["apps/welcome"]' && !(await dockOpen(page)), `${theme}: the tile is still alone on its screen, the dock closed (${JSON.stringify(beside)})`);
    const st1280 = await ends(f, theme, 1280);
    check(st1280.boxes.length === 1, `${theme}: at 1280 every scene's end keeps the stage, caption, controls and the box under them where they were (${JSON.stringify(st1280.boxes)})`);
    w = await watched(f);
    check(steady(w.boxes.stage) && steady(w.boxes.cap) && steady(w.boxes.ctl) && steady(w.boxes.foot),
      `${theme}: …and so does everything it did at 1280, played or stepped (${w.frames} frames: ${JSON.stringify(w.boxes)})`);
    check(w.welcome === 0, `${theme}: no tile named welcome is ever drawn on the stage (${w.welcome} frames)`);
    check(w.noSlack === 0, `${theme}: slack-bridge is listed under mine from the first frame (${w.noSlack} frames without it)`);
    check(w.planIn === 0 && w.planBare === 0, `${theme}: a plan's review is never drawn inside the dock, and its scrim covers the dock (${JSON.stringify({ inDock: w.planIn, bare: w.planBare })})`);
    await stillsShow(f, theme, 1280, check);
    check((await sideways(f)) <= 0, `${theme}: no sideways scroll at 1280`);

    // ---- the way on: the working parts replace the showcase, and stay the view; the way back ----
    await api(f, 'at', N - 1);
    const recEnded = await record.read(f);
    await f.click('#tour [data-next]');
    await sleep(300);
    const parts = await f.evaluate(() => { const r = (q) => document.querySelector(q).getBoundingClientRect(); return { view: document.body.dataset.view, showcase: r('.view.showcase').height, notes: r('welcome-notes').height, again: document.querySelector('[data-again]').innerText.trim() }; });
    const secs = await f.evaluate(async () => (await import('./intro.js')).tour.seconds);
    check(recEnded?.done === 'ended' && parts.view === 'parts' && parts.showcase === 0 && parts.notes > 0 && parts.again === `Watch the showcase again, ${secs} seconds`,
      `${theme}: the end recorded the visit (${JSON.stringify(recEnded)}); "See the working parts" puts the board in the showcase's place, with "${parts.again}" (${JSON.stringify(parts)})`);
    await reload(f);
    s = await tour(f);
    check(s.view === 'parts', `${theme}: a reload opens on the working parts (${s.view})`);
    await f.click('[data-again]');
    s = await tour(f);
    check(s.view === 'showcase' && s.mode === 'playing' && s.at === 0, `${theme}: "Watch the showcase again" plays it from scene 1 in its place (${JSON.stringify(s)})`);
    await f.click('#tour [data-skip]');
    check((await tour(f)).view === 'parts' && (await record.read(f))?.done === 'ended', `${theme}: Skip goes back to the working parts, the record still "ended"`);
    if (theme === 'dark') {
      // a skip on a first visit is recorded, and holds across a reload
      await record.clear(f);
      await reload(f);
      check((await tour(f)).view === 'showcase', 'with no record the showcase is the view again');
      await f.click('#tour [data-skip]');
      s = await tour(f);
      const rec = await record.read(f);
      await reload(f);
      const after = await tour(f);
      check(s.view === 'parts' && rec?.done === 'skipped' && after.view === 'parts', `Skip records the visit (${JSON.stringify(rec)}): the working parts now, and after a reload (${after.view})`);
      // a note's link opens the board whatever the record says
      await record.clear(f);
      await f.evaluate(() => { location.hash = 'rbac'; });
      await reload(f);
      check((await tour(f)).view === 'parts' && await crumb(f) === 'roles & grants', `a link to a note opens the working parts on it, with no record (${await crumb(f)})`);
      await f.evaluate(() => { history.replaceState(null, '', location.pathname); dispatchEvent(new HashChangeEvent('hashchange')); });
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
      await f.click('welcome-notes >> .note.featured >> nth=0');
      await f.click('welcome-notes >> .open-agent button');
      await sleep(1500);
      check(await dockOpen(page), 'the workspace agent note\'s button opens it too');
      await page.click('button.chip.agent');
      await f.evaluate(() => { history.replaceState(null, '', location.pathname); dispatchEvent(new HashChangeEvent('hashchange')); });
    }
    check(errs.length === 0, `${theme}: no console error from the page (${JSON.stringify(errs)})`);
    await sh(page, (t) => t.flushSave());
    await ctx.close();

    // ---- a wide Tiled screen ----
    {
      const w = await login(browser, 'admin', 'admin', { viewport: { width: 1600, height: 1000 }, colorScheme: theme });
      const fw = await alone(w.page);
      const g = await firstVisit(fw);
      check(centred(g), `${theme}: 1600 × 1000: the showcase alone and centred (${JSON.stringify(g)})`);
      await ends(fw, theme, 1600);
      check(!(await tour(fw)).phone && (await sideways(fw)) <= 0, `${theme}: 1600 × 1000 draws the desktop, no sideways scroll`);
      check(await fw.evaluate(() => document.getElementById('onphone').hidden), `${theme}: on a desk the page says nothing of the phone's app`);
      await sh(w.page, (t) => t.flushSave());
      await w.ctx.close();
    }

    // ---- a Canvas card at its default size (576 × 384): the desktop's drawing (the phone's is a phone's, not a
    // narrow tile's); a playing scene holds out of sight and goes on in sight ----
    if (theme === 'dark') {
      const c = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 800 }, colorScheme: theme });
      await openShell(c.page);
      await sh(c.page, (t) => t.addScreen('canvas'));
      await sh(c.page, (t) => { for (const o of [...t.openTiles]) t.closeTile(o.path); t.openTile('apps/welcome'); return t.flushSave(); });
      const fc = await tileFrame(c.page, 'apps/welcome');
      await fc.waitForFunction(() => !!document.body?.dataset.view && !!document.querySelector('.tour.ready'), null, { timeout: 20000 });
      await record.clear(fc);
      await reload(fc);
      await pace(fc, 1);
      let h = await tour(fc);
      check(h.view === 'showcase' && h.mode === 'idle' && !h.phone && h.narrow, `a Canvas card on a desktop: the showcase, stopped, in the desktop's drawing with its sidebar folded (${JSON.stringify(h)})`);
      await fc.click('#tour [data-next]');
      check((await sideways(fc)) <= 0, 'no sideways scroll in the card');
      await fc.evaluate(() => scrollTo(0, 0));
      // the tile not drawn (its frame out of the layout, the page in it still running: no intersection at all, as on
      // a screen not in front) — a playing scene holds there
      const frame = await fc.frameElement();
      await frame.evaluate((e) => { e.getRootNode().host.style.display = 'none'; });
      await fc.waitForFunction(() => document.querySelector('#tour').dataset.held === 'held', null, { timeout: 5000 });
      h = await tour(fc);
      const at0 = await api(fc, 'state');
      const frozen = await fc.evaluate(() => new Promise((r) => setTimeout(() => r(document.querySelector('.stage').getAnimations({ subtree: true }).filter((a) => a.playState === 'running').length), 600)));
      check(h.mode === 'playing' && at0.held && frozen === 0 && (await tour(fc)).mode === 'playing', `out of sight (the tile not drawn) a playing scene holds — nothing moving — and is still playing (${JSON.stringify(h)})`);
      await frame.evaluate((e) => { e.getRootNode().host.style.display = ''; });
      await fc.waitForFunction(() => document.querySelector('#tour').dataset.held === '', null, { timeout: 5000 });
      await until(fc, (x) => x.running > 0 || x.mode === 'waiting', 8000, 'back in sight, it goes on');
      check(true, 'back in sight it goes on');
      await api(fc, 'still', 9);
      h = await fc.evaluate(() => document.querySelector('.stage').classList.contains('menued'));
      check(h, 'scene 10\'s still: the tile menu');
      await fc.locator('.stage').screenshot({ path: `${OUT}/welcome-dark-canvas-card-s10.png` });
      await smallWhole(fc, 'canvas-card', 'the small card\'s drawing', check);
      await sh(c.page, (t) => t.flushSave());
      await c.ctx.close();
    }

    // ---- beside another tile on a 1280 Tiled screen, half its width each (the dock open narrows it as much): the small
    // card's drawing in a tile narrower than the card, as whole — a plan's review lost its last line's foot there ----
    if (theme === 'dark') {
      const b = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 800 }, colorScheme: theme });
      const fb = await alone(b.page);
      await sh(b.page, (t) => { t.openTile('tiles/admin'); return t.flushSave(); });
      await fb.waitForFunction(() => innerWidth < 640 && document.querySelector('.stage').classList.contains('narrow'), null, { timeout: 10000 });
      const h = await tour(fb), wide = await fb.evaluate(() => innerWidth);
      check(h.view === 'showcase' && h.narrow && !h.phone && wide > 440 && wide < 560, `beside another tile at 1280 (${wide} px): the desktop's drawing with its sidebar folded (${JSON.stringify(h)})`);
      await smallWhole(fb, 'beside', 'beside another tile, the drawing', check);
      check((await sideways(fb)) <= 0, 'no sideways scroll beside another tile');
      await sh(b.page, (t) => t.flushSave());
      await b.ctx.close();
    }

    // ---- a phone: the shell at 390 ----
    {
      const p = await login(browser, 'admin', 'admin', { viewport: { width: 390, height: 844 }, colorScheme: theme, isMobile: true, hasTouch: true });
      await p.ctx.addInitScript(WATCH);
      const fp = await alone(p.page);
      let x = await tour(fp);
      check(x.phone && x.view === 'showcase' && x.mode === 'idle', `${theme}: the phone's drawing at 390, the showcase stopped (${JSON.stringify(x)})`);
      const NP = await count(fp);
      // a phone in the shell: the stage, the caption, every control — the button too — on screen without scrolling;
      // the twelve markers at least 24 px each way, with a gap between them
      const geo = await fp.evaluate(async () => {
        scrollTo(0, 0);
        await new Promise((r) => requestAnimationFrame(r));
        const r = (q) => document.querySelector(q).getBoundingClientRect(), ms = [...document.querySelectorAll('.steps .st')].map((b) => b.getBoundingClientRect());
        let gap = Infinity;
        for (const [i, a] of ms.entries()) for (const b of ms.slice(i + 1)) {
          const dx = Math.max(b.left - a.right, a.left - b.right), dy = Math.max(b.top - a.bottom, a.top - b.bottom);
          gap = Math.min(gap, Math.max(dx, dy));
        }
        return { vh: innerHeight, vw: innerWidth, stage: Math.round(r('.stage').bottom), cap: Math.round(r('.tour-cap').bottom), ctl: Math.round(r('.tour-ctl').bottom), next: Math.round(r('#tour [data-next]').bottom),
          right: Math.round(Math.max(...ms.map((m) => m.right), r('.tour-ctl').right)), w: Math.round(Math.min(...ms.map((m) => m.width))), h: Math.round(Math.min(...ms.map((m) => m.height))), gap: Math.round(gap) };
      });
      check(geo.ctl <= geo.vh && geo.next <= geo.vh && geo.cap <= geo.ctl && geo.right <= geo.vw && geo.w >= 24 && geo.h >= 24 && geo.gap >= 2,
        `${theme}: at 390 the stage, the caption and all the controls are on screen unscrolled; the markers ≥ 24 px with a gap (${JSON.stringify(geo)})`);
      await fp.tap('#tour [data-next]');
      await fp.waitForFunction(() => window.__tour.play0 && performance.now() - window.__tour.play0.t > 2600, null, { timeout: 10000 });
      let wp = await watched(fp);
      check(wp.play0?.tiles === 0 && wp.play0?.callouts === 0 && kinds(wp.early.stage).length === 1 && kinds(wp.early.cap).length === 1 && kinds(wp.early.ctl).length === 1,
        `${theme}: at 390 it starts on an empty screen, and the stage, the caption and the controls keep their boxes through its first 2.5 s (${JSON.stringify({ play0: wp.play0, early: wp.early })})`);
      if (theme === 'dark') {
        await fp.tap('.steps .st[data-step="3"]');
        await walk(fp, 3, 5, check, 'at 390');
        wp = await watched(fp);
        check(wp.winLow.length === 0 && wp.cfg.length > 0 && wp.cfg.every((r) => r > 0 && r < 1) && wp.keyBad.length === 0,
          `at 390 the tile agent's window waits for 90 % of the page, Configure shows while it is part built, the key only dots (${JSON.stringify({ winLow: wp.winLow.slice(0, 3), cfg: wp.cfg.length && [Math.min(...wp.cfg), Math.max(...wp.cfg)], keyBad: wp.keyBad.slice(0, 2) })})`);
      }
      const st390 = await ends(fp, theme, 390);
      wp = await watched(fp);
      check(st390.boxes.length === 1 && steady(wp.boxes.stage) && steady(wp.boxes.cap) && steady(wp.boxes.ctl) && steady(wp.boxes.foot) && wp.welcome === 0,
        `${theme}: at 390 the boxes never change, played or stepped, and no welcome tile is drawn (${JSON.stringify({ ends: st390.boxes, all: wp.boxes, welcome: wp.welcome })})`);
      await stillsShow(fp, theme, 390, check);
      check((await sideways(fp)) <= 0, `${theme}: no sideways scroll at 390 in the shell`);
      if (theme === 'dark') {
        await api(fp, 'still', 9);
        const cap7 = await fp.evaluate(() => document.querySelector('.tour-cap p').textContent);
        check(/Press and hold/.test(cap7) && !/Right-click/.test(cap7), `the phone's words: press and hold, not right-click (${cap7})`);
        // the button opens the dock as a page under the top bar, and the agent's button there closes it
        await api(fp, 'at', NP - 1);
        await fp.tap('[data-open-agent]');
        await sleep(1500);
        const g2 = await p.page.evaluate(() => {
          const r = document.querySelector('bx-shell').shadowRoot;
          const top = r.querySelector('.top')?.getBoundingClientRect(), dock = r.querySelector('bx-agent-dock[open]')?.getBoundingClientRect();
          return { top: top?.bottom ?? -1, dock: dock?.top ?? null };
        });
        check(g2.dock !== null && g2.dock >= g2.top, `on a phone the dock opens under the top bar (${JSON.stringify(g2)})`);
        await p.page.tap('button.chip.agent');
        await sleep(500);
        check(!(await dockOpen(p.page)), 'and the agent\'s button in the top bar closes it');
      }
      // the working parts on a phone in the shell (the end's way on): the way to the app
      await api(fp, 'at', NP - 1);
      await fp.tap('#tour [data-next]');
      x = await tour(fp);
      const app = await fp.evaluate(() => { const b = document.getElementById('onphone'); const a = b.querySelector('a'); return { shown: !b.hidden && b.getBoundingClientRect().height > 0, href: a.getAttribute('href'), target: a.target, words: b.textContent.replace(/\s+/g, ' ') }; });
      check(x.view === 'parts' && app.shown && app.href === '/xbin/devices?add=1' && app.target === '_blank' && /Add a device/.test(app.words) && /Open the xbin app on this phone/.test(app.words),
        `${theme}: a phone's browser in the shell is shown the way to the app with the working parts (${JSON.stringify(app).slice(0, 160)})`);
      check((await sideways(fp)) <= 0, `${theme}: no sideways scroll at 390 in the shell, the working parts`);
      await sh(p.page, (t) => t.flushSave());
      await p.ctx.close();
    }
  }

  // ---- the page on its own at 360 and 390: no sideways scroll, either view ----
  for (const width of [360, 390]) {
    const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width, height: 740 }, isMobile: true, hasTouch: true });
    await page.goto(`${URL}/c/apps/welcome/`);
    await page.waitForFunction(() => !!document.body.dataset.view && !!document.querySelector('.tour.ready'));
    const f = page.mainFrame();
    await record.clear(f);
    await reload(f);
    await pace(f, 1);
    const over = await sideways(f);
    check(over <= 0 && (await tour(f)).phone && (await tour(f)).view === 'showcase', `${width} px on its own: the showcase in the phone's drawing, no sideways scroll (${over})`);
    await f.evaluate(() => scrollTo(0, 0));
    await page.tap('#tour [data-skip]');
    await page.tap('welcome-notes >> .note.featured >> nth=0');
    const over2 = await sideways(f);
    check(over2 <= 0, `${width} px on its own: a note open, no sideways scroll (${over2})`);
    check(await page.evaluate(() => document.getElementById('onphone').hidden), `${width} px on its own (as the app shows it): nothing about adding this phone`);
    await ctx.close();
  }

  // ---- reduced motion: the slideshow of stills, stepped by the same button ----
  {
    const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 800 }, reducedMotion: 'reduce' });
    const f = await alone(page);
    const n = await count(f);
    const idle = await stays(f, 2500, 'idle');
    let s = await tour(f);
    check(idle.bad === 0 && idle.moving === 0 && s.next === `Start the showcase, ${n} steps`, `reduced motion: nothing starts by itself; "${s.next}" (${JSON.stringify(idle)})`);
    await f.click('#tour [data-next]');
    s = await tour(f);
    check(s.mode === 'waiting' && s.at === 0 && s.running === 0 && s.breathes === 0 && s.next === 'Next', `reduced motion: scene 1's still, waiting, nothing moving, Next not breathing (${JSON.stringify(s)})`);
    // Next through every still, each clicked and watched from inside the page in one task: every frame after it is
    // seen, the first too — nothing moves. (A still's new message came in a frame after its instant render: a look
    // after that frame, a busy machine's, saw it, "running":2. From the fourth on, the made row slid in again and the
    // menus popped on every Next: taking .instant away started their animations from the start.)
    const steps = [];
    for (let i = 1; i < n; i++) {
      steps.push(await f.evaluate(() => new Promise((res) => {
        const t = document.querySelector('#tour'), st = t.querySelector('.stage');
        t.querySelector('[data-next]').click();
        let frames = 0, moving = 0;
        const look = () => { frames++; if (st.getAnimations({ subtree: true }).some((a) => a.playState === 'running')) moving++; if (frames < 30) requestAnimationFrame(look); else res({ at: Number(t.dataset.at), frames, moving }); };
        requestAnimationFrame(look);
      })));
    }
    s = await tour(f);
    check(s.at === n - 1 && s.mode === 'waiting' && s.running === 0 && steps.every((x, i) => x.at === i + 1 && x.moving === 0),
      `reduced motion: Next shows each next still, nothing moving on any frame after it (${JSON.stringify(steps.map((x) => `${x.at + 1}:${x.moving}/${x.frames}`))})`);
    await f.click('.steps .st[data-step="0"]'); // (the first still again: the skip is there)
    await f.click('#tour [data-skip]');
    await f.hover('welcome-notes >> .note.go >> nth=2');
    await sleep(200);
    check((await minis(f)).every((n) => n === 0), 'reduced motion: a hovered note\'s picture stays still');
    await sh(page, (t) => t.flushSave());
    await ctx.close();
  }

  // ---- a whole self-paced run on video (WELCOME_VIDEO=1): no assertion ----
  if (process.env.WELCOME_VIDEO) {
    for (const theme of ['dark', 'light']) {
      for (const [w, h, phone] of [[1280, 800, false], [390, 844, true]]) {
        const dir = path.join(OUT, `welcome-video-${theme}-${w}`);
        const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: w, height: h }, colorScheme: theme, recordVideo: { dir, size: { width: w, height: h } }, ...(phone ? { isMobile: true, hasTouch: true } : {}) });
        await ctx.addInitScript(WATCH);
        const f = await alone(page, { own: true });
        await sleep(1500);
        await f.click('#tour [data-next]');
        for (let i = 0; i < 12; i++) { await waiting(f, i, 60000); await sleep(1500); if (i < 11) await f.click('#tour [data-next]'); }
        const took = played((await watched(f)).modes);
        log('scenes', `${theme} ${w}: ${Object.entries(took).map(([i, ms]) => `${+i + 1}:${(ms / 1000).toFixed(1)}s`).join(' ')}; total ${(Object.values(took).reduce((a, b) => a + b, 0) / 1000).toFixed(1)}s`);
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
