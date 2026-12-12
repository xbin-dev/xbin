/**
 * intro.js — the welcome tile's tour (D278): twelve short scenes of using
 * the workspace, played once on the stage intro-stage.js draws, each with a
 * caption that names the control it teaches. It starts on an empty screen:
 * the person opens their agent, asks for a tile, and reviews the one plan
 * that makes it in xbin's own dialog; the tile then builds itself on the
 * screen part by part, the person connects it in its own Configure tab
 * half-way, and only near the end opens its tile agent's session. Then a
 * second tile that uses the first: its plan binds its slots ahead, xbin
 * applies those bindings once the tile declares them, and Send now shows
 * the data move — pulled from new-users, pushed through slack-bridge — on
 * the tile's Monday schedule. Then the menus and the layout.
 *
 * The workspace's one teaching animation, and it keeps to that: it plays
 * once, by itself, when the stage is mostly in view; it pauses while the
 * tile or the tab is hidden; it never loops. It gives the eye time (PACE):
 * the pointer travels and the scenes pause between their steps at half the
 * tempo they were composed at, so each step can be taken in before the next;
 * what the drawing itself does — typing, a part appearing, a transition, a
 * press — keeps its own speed. The person can pause it, play
 * it, jump to a scene (the step markers, or the arrow keys) and replay it.
 * Every scene ends on a still that says what the scene taught, so the
 * markers work as a slideshow; with reduced motion the tour is only that —
 * stills, stepped by hand, nothing moving. Nothing it does moves the page
 * around it: it shows once its fonts are in, the caption keeps the height
 * of the tallest caption, the buttons the width of their longest word.
 *
 * Its end frame offers "Open my workspace agent": the message
 * xbin:open-agent asks the shell to open the person's dock, as its chip
 * does (docs/protocol.md, tile ↔ shell messaging). The words beside it
 * always name the other ways in, so a shell that doesn't know the message
 * is no dead end.
 */
import { Stage, ASK, ASK2, ADDR, KEYLEN, NEEDS, PARTS, LAID, FILLED, ROWS, BOT, SHEET, RESULTS } from './intro-stage.js';
import { iconSvg } from '/vendor/bx-icons.js';

const CANCEL = Symbol('cancelled');

// PACE: how much longer than composed the tour lets the eye have. The times
// in the scenes below are the tempo the tour was composed at, which was too
// quick to follow. Two kinds of time are told apart there:
//
//   t.wait(ms), t.move(k, ms)   a pause between steps, the pointer's travel:
//                               times PACE — time for a person to see what
//                               happened and where the pointer goes next
//   t.tick(ms), press, hold     what the drawing itself does — a character
//                               typed, a part appearing, a pulse on its way,
//                               the click: as composed, like intro.css's
//                               transitions, which nothing stretches
const PACE = 2;

// Clock: the scenes' time — sleeps that stop while the tour is paused and
// end (rejecting with CANCEL) when it jumps elsewhere. rate stretches a
// sleep (the tour's pace) unless it is exact; setRate changes it for the
// sleeps under way too.
class Clock {
  constructor(rate = 1) { this.timers = new Set(); this.paused = false; this.rate = rate; }
  setRate(rate) {
    if (!(rate > 0) || rate === this.rate) return;
    const paused = this.paused;
    this.pause();
    for (const t of this.timers) if (!t.exact) t.left = t.left * rate / this.rate;
    this.rate = rate;
    if (!paused) this.resume();
  }
  sleep(ms, exact = false) {
    return new Promise((res, rej) => {
      const t = { left: exact ? ms : ms * this.rate, exact, at: 0, id: 0, res, rej };
      t.go = () => { t.at = performance.now(); t.id = setTimeout(() => { this.timers.delete(t); res(); }, t.left); };
      this.timers.add(t);
      if (!this.paused) t.go();
    });
  }
  pause() {
    if (this.paused) return;
    this.paused = true;
    for (const t of this.timers) { if (t.id) { clearTimeout(t.id); t.id = 0; t.left = Math.max(0, t.left - (performance.now() - t.at)); } }
  }
  resume() { if (!this.paused) return; this.paused = false; for (const t of this.timers) t.go(); }
  cancel() { for (const t of this.timers) { clearTimeout(t.id); t.rej(CANCEL); } this.timers.clear(); }
}

// ---- the states: where each scene ends ----
// how long a plan's results stay up before its review closes itself (agent-plan-words.js PLAN_CLOSE_MS)
const PLAN_CLOSE_MS = 1800;
const U1 = { id: 'u1', kind: 'user' };
const A1 = { id: 'a1', kind: 'agent' };
const U2 = { id: 'u2', kind: 'user' };
const A2 = { id: 'a2', kind: 'agent' };
// a plan's card: proposed (no results), or decided — each line's outcome, and what its head says: how many of the
// lines chosen were applied when the person decided, said again once the lines that waited are applied
// (builtin-templates/agent/_backend/ws_notify.go "%d of %d changes applied")
const PLAN = (id, res, applied) => ({ id, kind: 'plan', plan: id, ...(res ? { res, head: `${applied ?? res.filter((r) => r === 'applied').length} of ${res.length} changes applied` } : {}) });
const P1 = PLAN('p1', RESULTS('p1'));
const P2 = (res = RESULTS('p2')) => PLAN('p2', res, res.includes('waiting') ? RESULTS('p2').filter((r) => r === 'applied').length : undefined);
const RUN = (status, time = '', last = '') => ({ id: 't1', kind: 'run', status, time, last });
const RUN2 = (status, time = '', last = '') => ({ id: 't2', kind: 'run', status, time, last });
const ASKED = [U1, A1, P1];
const BUILT = [...ASKED, RUN('finished')];
const ASKED2 = [...BUILT, U2, A2];
const ALL = PARTS.length;

// the start: an empty screen — no tiles, the dock closed, nothing named; slack-bridge already the person's own
const BASE = Object.freeze({ layout: 'tiled', tiles: [], front: '', made: [], dock: false, chip: false,
  comp: '', focus: false, convo: [], plan: null, win: false, rows: 0, menu: null, drawer: false, callouts: [], ptr: null,
  page: 0, note: false, pane: 'dash', fld: '', addr: '', key: 0, linked: false, bot: 0, bound: 0, sheet: 0, sent: false });
const TILE = { tiles: ['crm'], front: 'crm' };
const TWO = { tiles: ['crm', 'wbr'], front: 'wbr' };

function endStates(phone) {
  const e = [];
  e[0] = { ...BASE, dock: true, chip: true, ptr: 'chip' };
  e[1] = { ...e[0], convo: [U1], ptr: 'send' };
  // a tile a plan made opens on the screen by itself once the review has closed (a phone: in front, under the agent's page)
  e[2] = { ...e[1], convo: ASKED, made: ['crm'], ...TILE, ptr: null };
  e[3] = { ...e[2], ...TILE, page: LAID, note: true, convo: [...ASKED, RUN('working', '0:24', NEEDS)], ptr: null,
    ...(phone ? { dock: false, chip: false } : {}) };
  e[4] = { ...e[3], page: FILLED, note: false, addr: ADDR, key: KEYLEN, linked: true, convo: [...ASKED, RUN('working', '0:36', 'Drawing the chart')], ptr: 'tab-dash' };
  e[5] = { ...e[4], page: ALL, convo: BUILT, ptr: phone ? null : 'open-run' };
  // the second example: asked, its plan applied (its two bindings wait), wbr-bot opened beside new-users by itself
  // (a phone: in front, once the agent's page is closed)
  e[6] = { ...e[5], ...TWO, made: ['crm', 'wbr'], convo: [...ASKED2, P2(), RUN2('starting')], ptr: null, ...(phone ? { dock: false, chip: false } : {}) };
  e[7] = { ...e[6], bot: BOT.length, bound: 2, convo: [...ASKED2, P2(RESULTS('p2').map(() => 'applied')), RUN2('finished')], ptr: null };
  e[8] = { ...e[7], dock: false, chip: false, sheet: SHEET, sent: true, ptr: 'bp-send' };
  e[9] = { ...e[8], menu: { kind: 'tile', at: 'th-wbr', hot: 'm-ask' }, ptr: 'm-ask' };
  e[10] = phone ? { ...e[9], menu: null, tiles: ['crm', 'wbr', 'mgr'], front: 'mgr', ptr: 'sw-mgr' }
    : { ...e[9], menu: null, layout: 'canvas', ptr: 'tab' };
  e[11] = phone ? { ...e[10], front: 'wbr', callouts: ['switch'], ptr: 'sw-wbr' }
    : { ...e[10], tiles: ['crm', 'wbr', 'mgr'], ptr: 'th-mgr' };
  return e;
}

// The slideshow's picture of a scene: its end, except where the control it
// teaches is gone by then — a plan's review, the Configure tab, the tile
// agent's window, the tab's Layout lines, Open tile ▸, the sidebar.
function stillStates(phone, e) {
  const s = [...e];
  s[2] = { ...e[1], convo: [U1, A1, PLAN('p1')], plan: { id: 'p1', view: 'review' }, ptr: 'plan-apply' };
  s[3] = { ...e[3] }; // the page half built, all layout: "Not connected"
  s[4] = { ...e[3], pane: 'cfg', addr: ADDR, key: KEYLEN, linked: true, ptr: 'cfg-connect' };
  s[5] = { ...e[5], win: true, rows: ROWS, ptr: phone ? 'win-x' : 'open-run' };
  s[6] = { ...e[5], dock: true, chip: true, convo: [...ASKED2, PLAN('p2')], plan: { id: 'p2', view: 'review' }, ptr: 'plan-apply' };
  if (phone) {
    s[10] = { ...e[9], menu: null, drawer: true, ptr: 'row-manager:l' };
  } else {
    s[10] = { ...e[9], menu: { kind: 'tab', at: 'tab', hot: 'm-canvas' }, ptr: 'm-canvas' };
    s[11] = { ...e[10], menu: { kind: 'canvas', at: 'bg', hot: 'm-open', sub: 'open', subOf: 'm-open', subHot: 's-manager' }, ptr: 's-manager' };
  }
  return s;
}

// ---- the scenes: a title, a caption in the words of the device in hand, and how it plays ----
// c: {phone (the phone's drawing), narrow (the desktop's, sidebar folded), touch (no hover: a tap is the click)}
const tapOr = (c) => (c.phone || c.touch ? 'Tap' : 'Click');
// the tile menu button in a tile's title bar, drawn as the shell draws it
const MORE = `<span class="gl">${iconSvg('ellipsis', { size: 16, label: 'tile menu' })}</span>`;

// a plan reviewed: its card's marker opens xbin's review over everything; the pointer rests on the lines it
// teaches, then Apply; the results show in place and the review closes itself
async function review(t, c, id, rest, after, closed) {
  await t.move(`rev-${id}`, 550);
  await t.press(`rev-${id}`, tapOr(c));
  t.set({ plan: { id, view: 'review' } });
  t.untag();
  await t.wait(450);
  for (const [k, ms, hold] of rest) { await t.move(k, ms, 'l'); await t.wait(hold); }
  await t.move('plan-apply', 450);
  await t.press('plan-apply', tapOr(c));
  t.set({ plan: { id, view: 'results' }, ...after });
  await t.wait(PLAN_CLOSE_MS);
  t.set({ plan: null, ...closed }); // (a tile the plan made opens on the screen as the review closes, listed under mine)
}
// a phone closes the agent's page with its button: the tile in front shows
async function closeAgent(t) {
  await t.move('chip', 550);
  await t.press('chip', 'Tap');
  t.set({ dock: false, chip: false });
  t.ptrHide();
}

const SCENES = [
  {
    title: 'Open your agent',
    cap: (c) => (c.phone
      ? 'The agent’s button in the top bar opens your workspace agent. On a phone it is the whole page; the same button closes it.'
      : 'The workspace agent chip in the top bar opens your agent beside the screen. Ctrl+J (⌘J on a Mac) does the same.'),
    async run(t, c) {
      await t.wait(800); // the empty screen, at rest
      t.ptrAt('main');
      await t.wait(350);
      await t.move('chip', 900);
      await t.press('chip', tapOr(c));
      t.set({ chip: true, dock: true, ptr: 'chip' });
      await t.wait(1400);
    },
  },
  {
    title: 'Ask for an outcome',
    cap: () => 'Ask for an outcome in plain words: what you want, and how you will know it is done. The agent works out the steps.',
    async run(t, c) {
      await t.move('composer', 700, 'l');
      await t.press('composer', tapOr(c));
      t.set({ focus: true });
      for (let i = 1; i <= ASK.length; i++) { t.set({ comp: ASK.slice(0, i) }); await t.tick(22); }
      await t.wait(450);
      await t.move('send', 500);
      await t.press('send', tapOr(c));
      t.set({ comp: '', focus: false, convo: [U1], ptr: 'send' });
      await t.wait(1100);
    },
  },
  {
    title: 'One plan, your review',
    cap: (c) => (c.phone
      ? 'Work that creates or connects comes as one plan, each line in xbin’s words and already ticked. Nothing happens before Apply.'
      : 'Work that creates or connects comes as one plan. xbin writes every line, not the agent, and has them ticked: press Apply, or untick what you don’t want first. Then the new tile opens on your screen.'),
    async run(t, c) {
      await t.wait(400);
      t.set({ convo: [U1, A1] });
      await t.wait(1400);
      t.set({ convo: [U1, A1, PLAN('p1')] });
      await t.wait(650);
      await review(t, c, 'p1', [['plan-l1', 500, 450], ['plan-l2', 450, 650]], { convo: ASKED }, { made: ['crm'], ...TILE });
      t.ptrHide();
      await t.wait(1100);
    },
  },
  {
    title: 'The tile takes shape',
    cap: (c) => (c.phone
      ? 'The agent’s button closes its page, and the new tile is in front. Its own coding agent builds it, part by part.'
      : 'The new tile’s own coding agent builds it: the page fills in part by part as it saves, and its card in the dock says what it is doing.'),
    async run(t, c) {
      t.set({ convo: [...ASKED, RUN('starting')] });
      if (c.phone) {
        t.ptrAt('pg-body');
        await t.wait(450);
        await closeAgent(t);
        await t.wait(600);
      } else {
        t.ptrHide(); // nothing to click while it builds
        await t.wait(900);
      }
      // the page, as its code would make it: the heading and tabs, the stat cards, the chart's frame, the legend, the owners' rows
      const run = (time, last) => ({ convo: [...ASKED, RUN('working', time, last)] });
      t.set(run('0:04', 'Laying out the page'));
      for (const [n, ms, time] of [[1, 240], [2, 550, '0:07'], [3, 170], [4, 170], [5, 550, '0:11'], [6, 450], [7, 400, '0:15'], [8, 240], [9, 160], [10, 160], [11, 450, '0:19']]) {
        t.set({ page: n, ...(time ? run(time, 'Laying out the page') : {}) });
        await t.tick(ms);
      }
      t.set({ note: true });
      await t.wait(450);
      t.set(run('0:24', NEEDS));
      await t.wait(1900);
    },
  },
  {
    title: 'Connect it',
    cap: () => 'Half-way, the tile asks for what only you have: its own Configure tab takes the CRM’s address and API key, and the numbers come in.',
    async run(t, c) {
      t.ptrAt('pg-body');
      await t.wait(300);
      await t.move('tab-cfg', 700);
      await t.press('tab-cfg', tapOr(c));
      t.set({ pane: 'cfg' });
      await t.wait(550);
      await t.move('cfg-addr', 500, 'l');
      await t.press('cfg-addr', tapOr(c));
      t.set({ fld: 'addr' });
      for (let i = 1; i <= ADDR.length; i++) { t.set({ addr: ADDR.slice(0, i) }); await t.tick(28); }
      await t.wait(250);
      await t.move('cfg-key', 400, 'l');
      await t.press('cfg-key', tapOr(c));
      t.set({ fld: 'key' });
      for (let i = 1; i <= KEYLEN; i++) { t.set({ key: i }); await t.tick(30); }
      await t.wait(250);
      await t.move('cfg-connect', 450);
      await t.press('cfg-connect', tapOr(c));
      t.set({ fld: '', linked: true });
      await t.wait(900);
      await t.move('tab-dash', 600);
      await t.press('tab-dash', tapOr(c));
      t.set({ pane: 'dash', note: false, convo: [...ASKED, RUN('working', '0:33', 'Drawing the chart')] });
      await t.wait(350);
      // the numbers: the bars grow from the baseline, the values replace "—", the meters fill
      for (let n = LAID + 1; n <= FILLED; n++) { t.set({ page: n }); await t.tick(n <= LAID + 6 ? 70 : 130); }
      t.set({ convo: [...ASKED, RUN('working', '0:36', 'Drawing the chart')] });
      await t.wait(1300);
    },
  },
  {
    title: 'Its own agent, live',
    cap: (c) => (c.phone
      ? 'The agent’s button again, and Open on its card: the tile agent’s session, live, as it finishes the page.'
      : 'Open, on the tile agent’s card, shows its session live in the tile’s window: each step as it happens, while it finishes the page. The window’s close button closes it.'),
    async run(t, c) {
      if (c.phone) {
        t.ptrAt('main');
        await t.wait(250);
        await t.move('chip', 600);
        await t.press('chip', 'Tap');
        t.set({ dock: true, chip: true });
        await t.wait(700);
      }
      await t.move('open-run', 700);
      await t.press('open-run', tapOr(c));
      // (on a phone the shell closes the agent's page as it lands on the session)
      t.set({ win: true, rows: 0, ...(c.phone ? { dock: false, chip: false } : {}) });
      if (c.phone) t.ptrHide();
      await t.wait(350);
      for (let r = 1; r <= ROWS - 2; r++) { t.set({ rows: r }); await t.tick(150); } // what it did so far
      await t.wait(600);
      t.set({ rows: ROWS - 1, convo: [...ASKED, RUN('working', '0:52', 'Running go build')] });
      await t.wait(700);
      t.set({ page: FILLED + 1 });
      await t.tick(220);
      t.set({ page: ALL });
      await t.wait(600);
      t.set({ rows: ROWS, convo: BUILT });
      await t.wait(1600);
      if (c.phone) t.ptrAt('pg-body');
      await t.move('win-x', 600);
      await t.press('win-x', tapOr(c));
      t.set({ win: false, rows: 0, ptr: c.phone ? null : 'open-run' });
      await t.wait(700);
    },
  },
  {
    title: 'Ask for the next one',
    cap: () => 'A second tile that uses the first: ask the same way, review its plan, and its own agent builds it.',
    async run(t, c) {
      if (c.phone) {
        t.ptrAt('pg-body');
        await t.wait(200);
        await t.move('chip', 550);
        await t.press('chip', 'Tap');
        t.set({ dock: true, chip: true });
        await t.wait(500);
      }
      await t.move('composer', 600, 'l');
      await t.press('composer', tapOr(c));
      t.set({ focus: true });
      for (let i = 3; i < ASK2.length; i += 3) { t.set({ comp: ASK2.slice(0, i) }); await t.tick(18); } // (the viewer knows typing by now)
      t.set({ comp: ASK2 });
      await t.wait(300);
      await t.move('send', 400);
      await t.press('send', tapOr(c));
      t.set({ comp: '', focus: false, convo: [...BUILT, U2] });
      await t.wait(500);
      t.set({ convo: ASKED2 });
      await t.wait(1300);
      t.set({ convo: [...ASKED2, PLAN('p2')] });
      await t.wait(500);
      // the bindings are lines of the same plan, ahead of the slots they bind: they wait
      await review(t, c, 'p2', [['plan-l3', 500, 450], ['plan-l4', 350, 650]], { convo: [...ASKED2, P2(), RUN2('starting')] }, { made: ['crm', 'wbr'], ...TWO });
      if (c.phone) {
        await t.wait(500);
        await closeAgent(t);
      } else t.ptrHide();
      await t.wait(900);
    },
  },
  {
    title: 'Tiles use each other',
    cap: (c) => (c.phone
      ? 'A tile reaches another only through a binding you approved: these two, ahead in the plan, apply once the tile declares the slots.'
      : 'A tile reaches another only through a binding you approved. You approved these two ahead, in the plan; xbin applies them by itself once the new tile declares exactly those slots.'),
    async run(t, c) {
      t.ptrHide();
      const run = (time, last) => RUN2('working', time, last);
      const card = (res, r) => ({ convo: [...ASKED2, P2(res), r] });
      t.set(card(undefined, run('0:03', 'Laying out the page')));
      await t.wait(450);
      // its page, as its code makes it: the heading, the schedule, a row per slot it declares ("not bound"), the PDF's frame, Send now
      for (let n = 1; n <= BOT.length; n++) { t.set({ bot: n }); await t.tick(n === 3 || n === 4 ? 280 : 200); }
      t.set(card(undefined, run('0:19', 'Declared the crm and slack slots')));
      await t.wait(900);
      // xbin applies the two bindings that waited, by itself, one after the other: the rows say so, and so does the plan's card
      const res = RESULTS('p2');
      t.set({ bound: 1, ...card(res.map((r, i) => (i === 2 ? 'applied' : r)), run('0:21', 'Declared the crm and slack slots')) });
      await t.wait(750);
      t.set({ bound: 2, ...card(res.map(() => 'applied'), run('0:22', 'Declared the crm and slack slots')) });
      await t.wait(900);
      t.set(card(res.map(() => 'applied'), RUN2('finished')));
      await t.wait(1500);
    },
  },
  {
    title: 'On a schedule',
    cap: () => 'The bot reads the numbers from new-users, makes the PDF and sends it through slack-bridge, every Monday. Send now tries it.',
    async run(t, c) {
      if (c.phone) {
        t.ptrAt('bp');
        await t.wait(250);
      } else {
        await t.move('chip', 700);
        await t.press('chip', 'Click');
        t.set({ dock: false, chip: false }); // the tiles get the room
        await t.wait(750);
      }
      await t.move('bp-send', 600);
      await t.press('bp-send', tapOr(c));
      // pulled: new-users' numbers, through the crm binding (a phone shows one tile: the row lights)
      if (!c.phone) { t.pulse('pg-chart', 'bp-crm', 650); await t.tick(560); }
      t.flash('bp-crm');
      await t.wait(300);
      for (let i = 1; i <= SHEET; i++) { t.set({ sheet: i }); await t.tick(90); } // the PDF, made
      await t.wait(250);
      // pushed: through the slack binding, to slack-bridge (not open: its row in the sidebar answers)
      t.flash('bp-slack');
      if (!c.phone && !c.narrow) { t.pulse('bp-slack', 'row-slack', 700); await t.tick(620); t.flash('row-slack'); }
      await t.wait(380);
      t.set({ sent: true, ptr: 'bp-send' });
      await t.wait(1700);
    },
  },
  {
    title: 'Right-click for controls',
    titlePhone: 'Hold for controls',
    cap: (c) => (c.phone
      ? `Press and hold a tile’s title bar, or tap ${MORE} in it: terminal, logs, source, proposals, Ask my agent about this tile.`
      : c.touch
        ? `Tap ${MORE} in a tile’s title bar for the tile’s menu: terminal, logs, source, proposals, Open full page, Ask my agent about this tile.`
        : `Right-click a tile (or ${MORE} in its title bar) for its controls: terminal, logs, source, proposals, Open full page, Ask my agent about this tile.`),
    async run(t, c) {
      const at = c.touch && !c.phone ? 'more-wbr' : 'th-wbr'; // a tablet: the tile menu button (no long-press on a wide screen)
      await t.move(at, 700, at === 'th-wbr' ? 'l' : undefined);
      if (c.phone) await t.hold(at); else await t.press(at, c.touch ? 'Tap' : 'Right-click');
      t.set({ menu: { kind: 'tile', at: 'th-wbr' } });
      await t.wait(650);
      for (const q of ['m-terminal', 'm-logs', 'm-source', 'm-proposals']) { await t.move(q, 240); t.hot(q); await t.wait(220); }
      await t.move('m-ask', 600);
      t.hot('m-ask');
      t.set({ ptr: 'm-ask' });
      await t.wait(1500);
    },
  },
  {
    title: 'Change the layout',
    titlePhone: 'Open another tile',
    cap: (c) => (c.phone
      ? 'The menu button opens the sidebar, with every tile you can open: tap one to open it on this screen.'
      : 'Right-click the screen’s tab to change its layout: Canvas, Fixed width, Document or Tiled. A new screen starts Tiled.'),
    async run(t, c) {
      t.set({ menu: null });
      await t.wait(450);
      if (c.phone) {
        await t.move('ham', 650);
        await t.press('ham', 'Tap');
        t.set({ drawer: true });
        await t.wait(900);
        await t.move('row-manager', 550, 'l');
        await t.press('row-manager', 'Tap');
        t.set({ drawer: false, tiles: ['crm', 'wbr', 'mgr'], front: 'mgr', ptr: 'sw-mgr' });
        t.ptrHide(); // (a finger lifts: nothing points at the drawer gone)
        await t.wait(1500);
        return;
      }
      await t.move('tab', 750);
      await t.press('tab', 'Right-click');
      t.set({ menu: { kind: 'tab', at: 'tab' } });
      await t.wait(850);
      await t.move('m-canvas', 550);
      t.hot('m-canvas');
      await t.wait(500);
      await t.press('m-canvas', 'Click');
      t.set({ menu: null, layout: 'canvas', ptr: 'tab' });
      await t.wait(500);
      await t.move('tab', 450);
      await t.wait(1000);
    },
  },
  {
    title: 'Open another tile',
    titlePhone: 'Switch tiles',
    cap: (c) => (c.phone
      ? 'A phone shows one tile of a screen at a time: switch between them in the strip above the tile.'
      : 'Right-click the background to open another tile, create one or start a new screen. A tile’s menu has the same lines under “workspace”.'),
    async run(t, c) {
      if (c.phone) {
        await t.move('sw-crm', 650);
        await t.press('sw-crm', 'Tap');
        t.set({ front: 'crm' });
        await t.wait(900);
        await t.move('sw-mgr', 450);
        await t.press('sw-mgr', 'Tap');
        t.set({ front: 'mgr' });
        await t.wait(800);
        await t.move('sw-wbr', 450);
        await t.press('sw-wbr', 'Tap');
        t.set({ front: 'wbr', callouts: ['switch'], ptr: 'sw-wbr' });
        await t.wait(1700);
        return;
      }
      await t.move('bg', 850);
      await t.press('bg', 'Right-click');
      t.set({ menu: { kind: 'canvas', at: 'bg' } });
      await t.wait(850);
      await t.move('m-open', 500);
      t.set({ menu: { kind: 'canvas', at: 'bg', hot: 'm-open', sub: 'open', subOf: 'm-open' } });
      await t.wait(850);
      await t.move('s-manager', 550);
      t.set({ menu: { ...t.S().menu, subHot: 's-manager' } });
      await t.wait(450);
      await t.press('s-manager', 'Click');
      t.set({ menu: null, tiles: ['crm', 'wbr', 'mgr'], ptr: 'th-mgr' });
      await t.wait(500);
      await t.move('th-mgr', 500, 'l');
      await t.wait(1200);
    },
  },
];

const framed = window.parent !== window;

// the theme's faces the stage and the caption use, loaded (at most 3 s: a font that never comes doesn't hold the tour)
function fontsIn() {
  const f = document.fonts;
  if (!f) return Promise.resolve();
  const cs = getComputedStyle(document.documentElement), v = (n) => cs.getPropertyValue(n).trim();
  const faces = [`400 12px ${v('--bx-sans')}`, `600 12px ${v('--bx-sans')}`, `600 14px ${v('--bx-display')}`, `400 12px ${v('--bx-mono')}`];
  const all = Promise.all(faces.map((x) => f.load(x).catch(() => null))).then(() => f.ready);
  return Promise.race([all, new Promise((r) => setTimeout(r, 3000))]);
}

class Tour {
  constructor(root) {
    this.root = root;
    root.innerHTML = `<div class="tour-stage"></div>
      <div class="tour-cap" aria-live="polite"><span class="step"></span><div class="caps"><p></p>${SCENES.map(() => '<p class="ghost" aria-hidden="true"></p>').join('')}</div></div>
      <div class="tour-ctl">
        <button type="button" class="play" data-play><span class="ic"></span><span class="lbl"><span></span></span></button>
        <div class="steps" role="group" aria-label="Steps of the tour">${SCENES.map((s, i) => `<button type="button" class="st" data-step="${i}">${i + 1}</button>`).join('')}</div>
        <button type="button" class="quiet next" data-next>Next step${iconSvg('chevron-right', { size: 16 })}</button>
      </div>
      <div class="tour-end" hidden>
        ${framed ? '<div class="row"><button type="button" class="primary" data-open-agent>Open my workspace agent</button></div>' : ''}
        <p data-ways></p>
      </div>`;
    this.stage = new Stage(root.querySelector('.tour-stage'));
    this.ptr = this.stage.el.querySelector('.s-ptr');
    this.tagEl = this.stage.el.querySelector('.s-tag');
    this.clock = new Clock(PACE);
    this.i = 0;
    this.seen = new Set();
    this.mode = 'still'; // still | playing | paused (by the person) | ended
    this.held = false; // out of sight (the stage scrolled away, another screen, the tab hidden): a playing tour waits, still "playing"
    this.started = false;
    this.visible = false;
    this.reduced = matchMedia('(prefers-reduced-motion: reduce)');
    this.coarse = matchMedia('(hover: none)');
    this._layout();
    this._first();
    this._reserve();
    // it shows once the fonts are in (its caption's height measured in them), and starts only once that first frame is painted
    this.ready = fontsIn().then(() => {
      this._reserve();
      root.classList.add('ready');
      return new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
    });
    document.fonts?.addEventListener?.('loadingdone', () => { this._reserve(); this.stage.refit(); }); // (a face later than the 3 s wait)
    this._wire();
  }

  ctx() { return { phone: this.stage.phone, narrow: this.stage.narrow, touch: this.coarse.matches }; }

  // what the welcome harness pass drives (docs/maintenance.md, UI harness): a scene's end drawn as it is, and back;
  // the tour's pace — read, or set (the pass plays most of the tour at the tempo it was composed at: its waits are that tempo's)
  testApi() {
    return { end: (i) => this._ends[i], draw: (S) => this.stage.render(S, true), back: () => this.still(this.i, false),
      pace: (x) => { if (x !== undefined) this.setPace(x); return this.clock.rate; } };
  }

  // setPace: the pauses and the pointer's travel from now on (the pauses under way too)
  setPace(x) { this.clock.setRate(x); }

  // the first frame, until the person or the tour moves on: scene 1's start (an empty screen) where the
  // tour will play by itself — its first frame then is the one already shown; scene 1's still under reduced motion
  _first() {
    if (this.reduced.matches) { this.still(0, false); return; }
    this.i = 0;
    this.stage.render(BASE, true);
    this._ptrAt(null);
    this._caption();
  }

  // Which drawing: the phone's on a phone — a touch screen of a phone's size,
  // where the shell is its phone layout — or a narrow tile on a touch screen
  // or a small one (the xbin app's page, a tablet's split); the desktop's
  // everywhere else, its sidebar collapsed in a narrow tile (a Canvas card).
  _layout() {
    const w = this.root.clientWidth || 0, small = screen.width <= 820; // (a laptop's 1280 × 800 is no phone)
    const phone = (this.coarse.matches && small) || (w < 520 && (this.coarse.matches || small));
    const narrow = !phone && w < 640;
    if (phone === this.stage.phone && narrow === this.stage.narrow && this._ends) return false;
    this.stage.setPhone(phone);
    this.stage.setNarrow(narrow);
    this._ends = endStates(phone);
    this._stills = stillStates(phone, this._ends);
    return true;
  }

  // ---- what the scenes call (t) ----
  get t() {
    const tour = this, st = this.stage;
    return {
      S: () => st.S,
      set: (patch) => st.render({ ...st.S, ...patch }),
      hot: (k) => st.render({ ...st.S, menu: { ...st.S.menu, hot: k } }),
      wait: (ms) => tour.clock.sleep(ms), // a pause: at the tour's pace
      tick: (ms) => tour.clock.sleep(ms, true), // the drawing's own rhythm: as composed
      ptrAt: (k) => tour._ptrAt(k),
      ptrHide: () => tour.ptr.classList.remove('on'), // it fades out where it is
      untag() { // a dialog opened over where it was: the word goes at once
        const el = tour.tagEl;
        clearTimeout(tour._tagT);
        el.style.transition = 'none'; el.classList.remove('on'); void el.offsetWidth; el.style.transition = '';
      },
      pulse: (from, to, ms) => st.pulse(from, to, ms),
      flash: (k) => st.flash(k),
      async move(k, ms = 600, at) {
        const to = st.point(k, at), from = tour._ptr || to;
        tour.ptr.classList.add('on');
        tour._ptr = to;
        const a = `translate(${from.x}px, ${from.y}px)`, b = `translate(${to.x}px, ${to.y}px)`;
        tour.ptr.style.transform = b;
        tour.ptr.animate([{ transform: a }, { transform: b }], { duration: ms * tour.clock.rate, easing: 'cubic-bezier(0.45, 0, 0.2, 1)' });
        await tour.clock.sleep(ms);
      },
      async press(k, tag) {
        const el = st.k(k), right = el ? el.getBoundingClientRect().right - st.el.getBoundingClientRect().left : null;
        tour._tag(tag, /right-click/i.test(tag), right); // a menu opens below-right of a right-click: its word goes the other way
        tour.ptr.classList.add('down');
        el?.classList.add('press');
        await tour.clock.sleep(220, true);
        el?.classList.remove('press');
        tour.ptr.classList.remove('down');
      },
      async hold(k) {
        tour._tag('Press and hold');
        tour.ptr.classList.add('hold');
        st.k(k)?.classList.add('press');
        await tour.clock.sleep(560, true);
        st.k(k)?.classList.remove('press');
        tour.ptr.classList.remove('hold');
      },
    };
  }

  // the pointer at a part — it fades in there; one that is showing elsewhere goes out first, so it never jumps
  _ptrAt(k) {
    const el = this.ptr;
    if (!k) { el.classList.remove('on'); this._ptr = null; return; }
    const [key, at] = k.split(':'); // 'row-manager:l': a spot in it, not its centre
    const p = this.stage.point(key, at);
    if (el.classList.contains('on')) { el.style.transition = 'none'; el.classList.remove('on'); void el.offsetWidth; el.style.transition = ''; }
    this._ptr = p;
    el.getAnimations().forEach((a) => a.cancel());
    el.style.transform = `translate(${p.x}px, ${p.y}px)`;
    el.classList.add('on');
  }

  // the word for what the pointer does, beside it, inside the stage
  _tag(text, away = false, right = null) {
    const p = this._ptr || { x: 0, y: 0 }, el = this.tagEl, W = this.stage.el.clientWidth, H = this.stage.el.clientHeight;
    el.textContent = text;
    const w = el.offsetWidth || 80, h = el.offsetHeight || 18;
    let x = away ? p.x - w - 10 : p.x + 14, y = away ? p.y - h - 6 : p.y + 14;
    if (x + w > W - 4) x = p.x - w - 10;
    if (x < 4) x = Math.min(W - w - 4, p.x + 14);
    if (y + h > H - 4) y = p.y - h - 8;
    if (y < 4 && away) { y = 2; x = Math.min(W - w - 4, (right ?? p.x + 10) + 6); } // at the top edge (a tab): beside it, clear of the menu below
    else if (y < 4) y = p.y + 14;
    Object.assign(el.style, { left: `${x}px`, top: `${y}px` });
    el.classList.add('on');
    clearTimeout(this._tagT);
    this._tagT = setTimeout(() => el.classList.remove('on'), 900 * this.clock.rate);
  }

  // ---- showing a scene ----
  _caption() {
    const s = SCENES[this.i], c = this.ctx();
    const title = (c.phone && s.titlePhone) || s.title;
    this.root.querySelector('.tour-cap .step').textContent = `Step ${this.i + 1} of ${SCENES.length}`;
    this.root.querySelector('.tour-cap p').innerHTML = `<b>${title}.</b> ${s.cap(c)}`; // (its height is reserved: _reserve)
    this.root.querySelectorAll('.steps .st').forEach((b, j) => {
      const sj = SCENES[j];
      b.setAttribute('aria-label', `Step ${j + 1}: ${(c.phone && sj.titlePhone) || sj.title}`);
      b.classList.toggle('seen', this.seen.has(j));
      if (j === this.i) b.setAttribute('aria-current', 'step'); else b.removeAttribute('aria-current');
    });
    this._controls();
  }

  // The caption block keeps one height from the first frame to the last: the
  // tallest caption of this drawing — every caption sits, unseen, in the same
  // grid cell as the one shown, so the height follows the width in the same
  // frame (measured by script, a new width showed the old height for a frame).
  _reserve() {
    const c = this.ctx();
    this.root.querySelectorAll('.tour-cap .ghost').forEach((g, i) => {
      const s = SCENES[i];
      g.innerHTML = `<b>${(c.phone && s.titlePhone) || s.title}.</b> ${s.cap(c)}`;
    });
  }

  _controls() {
    const play = this.root.querySelector('[data-play]');
    const reduced = this.reduced.matches;
    play.hidden = reduced;
    const [icon, word] = this.mode === 'playing' ? ['pause', 'Pause'] : this.mode === 'ended' ? ['refresh', 'Replay'] : ['play', 'Play'];
    // (the button keeps the width of its longest word: the markers beside it never move)
    play.querySelector('.ic').innerHTML = iconSvg(icon, { size: 16 });
    play.querySelector('.lbl > span').textContent = word;
    play.setAttribute('aria-label', word); // (a phone shows the glyph alone)
    const next = this.root.querySelector('[data-next]'), off = this.mode === 'playing' || this.i >= SCENES.length - 1;
    next.style.visibility = off ? 'hidden' : '';
    next.tabIndex = off ? -1 : 0;
    const end = this.root.querySelector('.tour-end');
    end.hidden = !(this.i === SCENES.length - 1 && this.mode !== 'playing');
    const c = this.ctx();
    end.querySelector('[data-ways]').innerHTML = framed
      ? (c.phone
        ? 'Or tap its button in the top bar — the agent’s glyph, beside settings. No button there? Workspace agents aren’t set up for you yet: an admin turns them on.'
        : 'Or use the <b>workspace agent</b> chip in the top bar, or <kbd>Ctrl+J</kbd> (<kbd>⌘J</kbd> on a Mac). No chip there? Workspace agents aren’t set up for you yet: an admin turns them on.')
      : 'Open it from your workspace: the <b>workspace agent</b> chip in the top bar, or <kbd>Ctrl+J</kbd> (<kbd>⌘J</kbd> on a Mac). In the xbin app, it has a button of its own at the end of each bar.';
  }

  // still(i): scene i's end, as a picture (the slideshow, reduced motion, a jump while paused)
  still(i, mark = true) {
    this._stop();
    this.i = Math.max(0, Math.min(SCENES.length - 1, i));
    if (mark) this.seen.add(this.i);
    const end = this.mode === 'ended' && this.i === SCENES.length - 1; // the end frame: the workspace at rest
    const S = end ? this._ends[this.i] : this._stills[this.i];
    this.stage.render(S, true);
    this.stage.el.classList.add('instant'); // a still: the pointer lands, it doesn't fade in
    this._ptrAt(end ? null : S.ptr);
    void this.stage.el.offsetWidth;
    this.stage.el.classList.remove('instant');
    if (!(this.mode === 'ended' && this.i === SCENES.length - 1)) this.mode = 'still';
    this._caption();
  }

  _stop() {
    this.clock.cancel();
    this.clock = new Clock(this.clock.rate); // a new clock for the scene, at the tour's pace
    for (const a of this.stage.el.getAnimations({ subtree: true })) a.cancel();
  }

  // play(from): the scenes from `from` to the end, each going on from where the one before it ended
  async play(from = 0) {
    if (this.reduced.matches) return this.still(from);
    this._stop();
    this.started = true;
    this.mode = 'playing';
    const run = this.clock;
    this.held = !this.visible || document.hidden;
    this._sync();
    try {
      for (let i = from; i < SCENES.length; i++) {
        this.i = i;
        this.seen.add(i);
        if (i === from) { // a start or a jump: that scene's first frame, the pointer fading in at its place
          const start = i ? this._ends[i - 1] : BASE;
          this.stage.render(start, true);
          this._ptrAt(i ? start.ptr : null);
        }
        this._caption();
        await SCENES[i].run(this.t, this.ctx());
        if (run !== this.clock) return; // jumped away meanwhile
        this.stage.render(this._ends[i]); // where it ends, exactly
      }
      this.mode = 'ended';
      this.ptr.classList.remove('on');
      this._caption();
    } catch (e) {
      if (e !== CANCEL) throw e;
    }
  }

  // by itself, once: when the fonts are in and the first frame is painted, if it is still in sight and untouched
  _autostart() {
    if (this._auto) return;
    this._auto = this.ready.then(() => {
      this._auto = null;
      if (this.visible && !this.started && !this.reduced.matches && !document.hidden) this.play(0);
    });
  }

  // the person's Pause and Play
  pause() { if (this.mode === 'playing') { this.mode = 'paused'; this._sync(); this._controls(); } }
  resume() { if (this.mode === 'paused') { this.mode = 'playing'; this._sync(); this._controls(); } }

  // out of sight (the tile, the tab, the stage scrolled away): the tour waits and goes on when it is
  // seen again — its own hold, apart from the person's Pause, so their button never changes under them
  _autoPause(hidden) { this.held = !!hidden; this._sync(); }

  // time and motion run only while the tour plays and is seen
  _sync() {
    const run = this.mode === 'playing' && !this.held;
    if (run === !this.clock.paused) return;
    if (run) {
      for (const a of this.stage.el.getAnimations({ subtree: true })) if (a.playState === 'paused') a.play();
      this.clock.resume();
    } else {
      this.clock.pause();
      for (const a of this.stage.el.getAnimations({ subtree: true })) a.pause();
    }
  }

  // a step marker, an arrow key: that scene — played when the tour is playing, else its still
  jump(i) {
    i = Math.max(0, Math.min(SCENES.length - 1, i));
    this.started = true; // the person took the tour in hand: it never starts again by itself
    if (this.mode === 'playing') { this.play(i); return; }
    this.mode = 'still';
    this.still(i);
  }

  _wire() {
    const r = this.root;
    r.querySelector('[data-play]').addEventListener('click', () => {
      if (this.mode === 'playing') this.pause();
      else if (this.mode === 'paused') this.resume();
      else if (this.mode === 'ended') this.play(0);
      else this.play(this.i);
    });
    r.querySelector('[data-next]').addEventListener('click', () => this.jump(this.i + 1));
    r.querySelectorAll('.steps .st').forEach((b) => b.addEventListener('click', () => this.jump(Number(b.dataset.step))));
    r.addEventListener('keydown', (e) => {
      if (e.target.closest('.tour-end')) return;
      const k = e.key, n = SCENES.length;
      const to = k === 'ArrowRight' ? this.i + 1 : k === 'ArrowLeft' ? this.i - 1 : k === 'Home' ? 0 : k === 'End' ? n - 1 : null;
      if (to == null || e.altKey || e.ctrlKey || e.metaKey) return;
      e.preventDefault();
      this.started = true;
      if (this.mode === 'playing') this.pause();
      this.mode = 'still';
      this.still(to);
      r.querySelector(`.steps .st[data-step="${this.i}"]`)?.focus();
    });
    r.querySelector('[data-open-agent]')?.addEventListener('click', () => {
      // the shell opens the dock as its chip would: nothing is typed or granted (D278)
      window.parent.postMessage({ type: 'xbin:open-agent' }, '*');
    });
    // plays once, by itself, when the stage is mostly in view
    // (a frame that isn't shown — another screen, a closed tile — reports no intersection at all)
    const io = new IntersectionObserver((es) => {
      for (const e of es) {
        const ratio = e.isIntersecting ? e.intersectionRatio : 0;
        this.visible = ratio >= 0.55;
        if (this.visible && !this.started && !this.reduced.matches && !document.hidden) this._autostart();
        else if (ratio < 0.25) this._autoPause(true);
        else if (this.visible) this._autoPause(document.hidden);
      }
    }, { threshold: [0, 0.25, 0.55, 0.8] });
    io.observe(this.stage.el);
    document.addEventListener('visibilitychange', () => this._autoPause(document.hidden || !this.visible));
    this.reduced.addEventListener?.('change', () => { if (this.reduced.matches) { this.mode = 'still'; this.still(this.i); } else this._controls(); });
    // a new width: the other drawing (phone ↔ desktop), or the same one placed again
    let width = this.root.clientWidth;
    new ResizeObserver(() => {
      if (this.root.clientWidth === width) return;
      width = this.root.clientWidth;
      const swapped = this._layout();
      this._reserve();
      if (this.mode === 'playing' && swapped) this.play(this.i);
      else if (!this.started && this.mode === 'still') this._first();
      else if (swapped || (this.mode !== 'playing' && this.mode !== 'paused')) this.still(this.i, false); // paused mid-scene in the other drawing: its still
    }).observe(this.root);
  }
}

export const tour = new Tour(document.querySelector('#tour'));

// The way on to the app, for a phone's browser inside the shell: settings → add a device there has "Open the xbin
// app on this phone" (D276). Never in the app itself, which shows this page bare, and not on a desk (D278).
const onPhone = document.getElementById('onphone');
if (onPhone) {
  const mq = matchMedia('(pointer: coarse) and (max-width: 820px)');
  const show = () => { onPhone.hidden = !(framed && mq.matches); };
  mq.addEventListener('change', show);
  show();
}
