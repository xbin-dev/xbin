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
 * The workspace's one teaching animation, and it keeps to that (D278,
 * D328): it starts stopped, on scene 1's first frame, under one button —
 * "Start the N-second showcase", N the motion's own length (sceneLengths);
 * then each scene plays by itself and stops on its last frame, and the same
 * button, now Next, waits for the person (its edge breathes while it waits,
 * nowhere else and never under reduced motion). After the last scene it is
 * the way on to the working parts, with Replay beside "Open my workspace
 * agent". A playing scene holds while the tile or the tab is hidden; nothing
 * loops. It gives the eye time (PACE): the pointer travels and the scenes
 * pause between their steps at half the tempo they were composed at, so
 * each step can be taken in before the next; what the drawing itself does —
 * typing, a part appearing, a transition, a press — keeps its own speed.
 * The step markers (and ←, Home, End) play a scene from its start; → and
 * Space go on as Next does. With reduced motion the tour is stills, each
 * scene's picture of what it taught, stepped by the same button, nothing
 * moving. Nothing it does moves the page around it: it shows once its fonts
 * are in, the caption keeps the height of the tallest caption, the button
 * the width of its longest words.
 *
 * Its end offers "Open my workspace agent": the message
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
// the pointer's travel when a scene names none, a click, a press and hold (sceneLengths counts them the same way)
const MOVE_MS = 600, PRESS_MS = 220, HOLD_MS = 560;

// Clock: the scenes' time — sleeps that stop while the tour is paused and
// end (rejecting with CANCEL) when it jumps elsewhere. rate stretches a
// sleep (the tour's pace) unless it is exact; setRate changes it for the
// sleeps under way too. A scene's sleeps are laid end to end: one that
// follows another is timed from when that one was due to end, not from when
// its timer fired and the scene drew the step — so a timer late on a busy
// machine, and the drawing between two steps, don't add up over a scene
// (scene 2's question is 77 steps of typing: they made it 316 ms longer
// than its length with 32 browsers on the machine, the typing slower than
// composed). After a pause it goes on from when it goes on.
class Clock {
  constructor(rate = 1) { this.timers = new Set(); this.paused = false; this.rate = rate; this.due = 0; }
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
      const t = { left: exact ? ms : ms * this.rate, exact, end: 0, id: 0, res, rej };
      t.go = (from = performance.now()) => {
        t.end = from + t.left;
        t.id = setTimeout(() => { this.timers.delete(t); this.due = t.end; res(); }, Math.max(0, t.end - performance.now()));
      };
      const next = this.due > 0 && !this.timers.size; // (it follows the one that just ended)
      this.timers.add(t);
      if (!this.paused) t.go(next ? this.due : undefined);
    });
  }
  pause() {
    if (this.paused) return;
    this.paused = true;
    for (const t of this.timers) { if (t.id) { clearTimeout(t.id); t.id = 0; t.left = Math.max(0, t.end - performance.now()); } }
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
  t.untagOver(['.pl-views', '.pl-fres .fw']); // (a small stage's review is the whole stage: the results take the word's place)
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
      await t.press('chip', tapOr(c), ['dock']);
      t.set({ chip: true, dock: true, ptr: 'chip' });
      await t.wait(1400);
    },
  },
  {
    title: 'Ask for an outcome',
    cap: () => 'Ask for an outcome in plain words: what you want, and how you will know it is done. The agent works out the steps.',
    async run(t, c) {
      await t.move('composer', 700, 'l');
      await t.press('composer', tapOr(c), [['grow', ASK]]);
      t.set({ focus: true });
      for (let i = 1; i <= ASK.length; i++) { t.set({ comp: ASK.slice(0, i) }); await t.tick(22); }
      await t.wait(450);
      await t.move('send', 500);
      await t.press('send', tapOr(c), [['said', ASK]]);
      t.set({ comp: '', focus: false, convo: [U1], ptr: 'send' });
      t.untagOver(['.s-items > :last-child']); // (a tall message box leaves no room clear of where it lands)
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
      await t.press('tab-cfg', tapOr(c), ['pg-body']);
      t.set({ pane: 'cfg' });
      await t.wait(550);
      await t.move('cfg-addr', 500, 'l');
      await t.press('cfg-addr', tapOr(c), ['.cfgp .f:nth-child(1) > span:first-child']); // (clear of the field's label too)
      t.set({ fld: 'addr' });
      for (let i = 1; i <= ADDR.length; i++) { t.set({ addr: ADDR.slice(0, i) }); await t.tick(28); }
      await t.wait(250);
      await t.move('cfg-key', 400, 'l');
      await t.press('cfg-key', tapOr(c), ['.cfgp .f:nth-child(2) > span:first-child', 'cfg-connect']);
      t.set({ fld: 'key' });
      for (let i = 1; i <= KEYLEN; i++) { t.set({ key: i }); await t.tick(30); }
      await t.wait(250);
      await t.move('cfg-connect', 450);
      await t.press('cfg-connect', tapOr(c), ['cfg-ok']);
      t.set({ fld: '', linked: true });
      await t.wait(900);
      await t.move('tab-dash', 600);
      await t.press('tab-dash', tapOr(c), ['pg-body']);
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
        await t.press('chip', 'Tap', ['dock']);
        t.set({ dock: true, chip: true });
        await t.wait(700);
      }
      await t.move('open-run', 700);
      await t.press('open-run', tapOr(c), ['win']);
      // (on a phone the shell closes the agent's page as it lands on the session)
      t.set({ win: true, rows: 0, ...(c.phone ? { dock: false, chip: false } : {}) });
      t.untagOver(['win']); // (a phone's window is the whole page: it opens over where the word was)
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
        await t.press('chip', 'Tap', ['dock']);
        t.set({ dock: true, chip: true });
        await t.wait(500);
      }
      await t.move('composer', 600, 'l');
      await t.press('composer', tapOr(c), [['grow', ASK2]]);
      t.set({ focus: true });
      for (let i = 3; i < ASK2.length; i += 3) { t.set({ comp: ASK2.slice(0, i) }); await t.tick(18); } // (the viewer knows typing by now)
      t.set({ comp: ASK2 });
      await t.wait(300);
      await t.move('send', 400);
      await t.press('send', tapOr(c), [['said', ASK2]]);
      t.set({ comp: '', focus: false, convo: [...BUILT, U2] });
      t.untagOver(['.s-items > :last-child']);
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
      await t.press('bp-send', tapOr(c), ['.bp-go', 'bp-crm', 'bp-slack']); // (what was sent shows beside it; the slots light)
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
      const menu = [['menu', 'tile', 'th-wbr']]; // (its menu opens beside the press, or a phone's sheet comes up)
      if (c.phone) await t.hold(at, menu); else await t.press(at, c.touch ? 'Tap' : 'Right-click', menu);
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
        await t.press('ham', 'Tap', ['drawer']);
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
      await t.press('tab', 'Right-click', [['menu', 'tab', 'tab']]);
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
        await t.press('sw-crm', 'Tap', ['tiles']);
        t.set({ front: 'crm' });
        await t.wait(900);
        await t.move('sw-mgr', 450);
        await t.press('sw-mgr', 'Tap', ['tiles']);
        t.set({ front: 'mgr' });
        await t.wait(800);
        await t.move('sw-wbr', 450);
        await t.press('sw-wbr', 'Tap', ['tiles']);
        t.set({ front: 'wbr', callouts: ['switch'], ptr: 'sw-wbr' });
        await t.wait(1700);
        return;
      }
      await t.move('bg', 850);
      await t.press('bg', 'Right-click', [['menu', 'canvas', 'bg']]);
      t.set({ menu: { kind: 'canvas', at: 'bg' } });
      await t.wait(850);
      await t.move('m-open', 500);
      t.set({ menu: { kind: 'canvas', at: 'bg', hot: 'm-open', sub: 'open', subOf: 'm-open' } });
      await t.wait(850);
      await t.move('s-manager', 550);
      t.set({ menu: { ...t.S().menu, subHot: 's-manager' } });
      await t.wait(450);
      await t.press('s-manager', 'Click', [['tile', 'mgr']]);
      t.set({ menu: null, tiles: ['crm', 'wbr', 'mgr'], ptr: 'th-mgr' });
      await t.wait(500);
      await t.move('th-mgr', 500, 'l');
      await t.wait(1200);
    },
  },
];

const framed = window.parent !== window;
const LAST = SCENES.length - 1;

// the theme's faces the stage and the caption use, loaded (at most 3 s: a font that never comes doesn't hold the tour)
function fontsIn() {
  const f = document.fonts;
  if (!f) return Promise.resolve();
  const cs = getComputedStyle(document.documentElement), v = (n) => cs.getPropertyValue(n).trim();
  const faces = [`400 12px ${v('--bx-sans')}`, `600 12px ${v('--bx-sans')}`, `600 14px ${v('--bx-display')}`, `400 12px ${v('--bx-mono')}`];
  const all = Promise.all(faces.map((x) => f.load(x).catch(() => null))).then(() => f.ready);
  return Promise.race([all, new Promise((r) => setTimeout(r, 3000))]);
}

// The tour's length: how long each scene's motion takes at a pace, read from
// the scenes themselves — each runs against a t that only adds up its times
// (the same rules as the player's t below: a pause and the pointer's travel
// at the pace, what the drawing does as composed) and draws nothing. The
// start button's "N-second" is their sum at the tour's pace, so it stays
// true when PACE or a scene changes; the person's waits between scenes are
// theirs and not in it.
export async function sceneLengths(c, pace = PACE) { return (await dryRun(c, pace)).ms; }
// each scene's clicks (a press or a hold: each shows the pointer's word), counted the same way
export async function sceneClicks(c) { return (await dryRun(c, 1)).clicks; }
async function dryRun(c, pace) {
  const out = { ms: [], clicks: [] };
  let S = { ...BASE }, ms = 0, n = 0;
  const done = Promise.resolve();
  const t = {
    S: () => S, set: (p) => { S = { ...S, ...p }; }, hot: (k) => { S = { ...S, menu: { ...S.menu, hot: k } }; },
    wait: (x) => { ms += x * pace; return done; }, tick: (x) => { ms += x; return done; },
    move: (k, x = MOVE_MS) => { ms += x * pace; return done; }, press: () => { ms += PRESS_MS; n++; return done; }, hold: () => { ms += HOLD_MS; n++; return done; },
    ptrAt() {}, ptrHide() {}, untag() {}, untagOver() {}, pulse() {}, flash() {},
  };
  for (const s of SCENES) { ms = 0; n = 0; await s.run(t, c); out.ms.push(Math.round(ms)); out.clicks.push(n); }
  return out;
}

// what the showcase says before it starts, in the caption's place
const INTRO = () => `<b>What you will see.</b> You ask your workspace agent for a tile, review its plan, and watch the tile build itself; then a second tile that uses the first, and the menus. Each step plays, then waits for you.`;

class Tour {
  constructor(root) {
    this.root = root;
    root.innerHTML = `<div class="tour-stage"></div>
      <div class="tour-cap" aria-live="polite"><span class="step"></span><div class="caps"><p></p><p class="ghost" aria-hidden="true"></p>${SCENES.map(() => '<p class="ghost" aria-hidden="true"></p>').join('')}</div></div>
      <div class="tour-ctl">
        <div class="steps" role="group" aria-label="Steps of the showcase">${SCENES.map((s, i) => `<button type="button" class="st" data-step="${i}">${i + 1}</button>`).join('')}</div>
        <button type="button" class="primary next" data-next><span class="lbl"><span class="now"></span><span class="gh" aria-hidden="true"></span><span class="gh" aria-hidden="true">See the working parts</span></span></button>
      </div>
      <div class="tour-foot">
        <div class="skip"><button type="button" class="quiet" data-skip>Skip to the working parts</button></div>
        <div class="tour-end off">
          <div class="row">${framed ? '<button type="button" data-open-agent>Open my workspace agent</button>' : ''}<button type="button" class="quiet" data-replay>${iconSvg('refresh', { size: 16 })}<span>Replay</span></button></div>
          <p data-ways></p>
        </div>
      </div>`;
    this.stage = new Stage(root.querySelector('.tour-stage'));
    this.ptr = this.stage.el.querySelector('.s-ptr');
    this.tagEl = this.stage.el.querySelector('.s-tag');
    this.clock = new Clock(PACE);
    this.i = 0;
    this.seen = new Set();
    // idle (before it starts) | playing (a scene plays) | waiting (a scene has ended: Next waits for the person)
    this.mode = 'idle';
    this.held = false; // out of sight (the tile, the tab, the stage scrolled away): a playing scene waits, still "playing"
    this.reduced = matchMedia('(prefers-reduced-motion: reduce)');
    this.coarse = matchMedia('(hover: none)');
    this.lengths = [];
    this._layout();
    this._first();
    this._reserve();
    // it shows once the fonts are in (its caption's height measured in them) and its length is known
    this.ready = Promise.all([fontsIn(), this._measure()]).then(() => {
      this._reserve();
      root.classList.add('ready');
    });
    document.fonts?.addEventListener?.('loadingdone', () => { this._reserve(); this.stage.refit(); }); // (a face later than the 3 s wait)
    this._wire();
  }

  ctx() { return { phone: this.stage.phone, narrow: this.stage.narrow, touch: this.coarse.matches }; }

  // the tour's motion in whole seconds, at its pace, in the drawing in hand
  get seconds() { return Math.round(this.lengths.reduce((a, b) => a + b, 0) / 1000); }

  async _measure() {
    const c = this.ctx(), pace = this.clock.rate, ls = await sceneLengths(c, pace);
    const now = this.ctx();
    if (now.phone !== c.phone || now.narrow !== c.narrow || now.touch !== c.touch || this.clock.rate !== pace) return this._measure(); // (it changed meanwhile)
    this.lengths = ls;
    this._controls();
    this.root.dispatchEvent(new CustomEvent('welcome-tour', { bubbles: true, detail: { what: 'length', seconds: this.seconds } }));
  }

  // what the welcome harness pass drives (docs/maintenance.md, UI harness): a scene's end drawn as it is, and back;
  // the tour's pace — read, or set (the pass plays most of the tour at the tempo it was composed at); where it stands;
  // each scene's length at a pace
  testApi() {
    return { end: (i) => this._ends[i], draw: (S) => this.stage.render(S, true), back: () => this._redraw(),
      pace: (x) => { if (x !== undefined) this.setPace(x); return this.clock.rate; },
      state: () => ({ mode: this.mode, i: this.i, seen: [...this.seen].sort((a, b) => a - b), n: SCENES.length, seconds: this.seconds, lengths: [...this.lengths], held: this.held }),
      lengths: (pace) => sceneLengths(this.ctx(), pace ?? this.clock.rate), clicks: () => sceneClicks(this.ctx()),
      start: () => this.start(), next: () => this.next(), jump: (i) => this.jump(i), reset: () => this.reset(),
      // scene i's end, waiting for the person, as Next would leave it; scene i's still (the slideshow's picture)
      at: (i) => { this._stop(); this.i = i; this.seen.add(i); this.mode = 'waiting'; this._redraw(); }, still: (i) => this.still(i) };
  }

  // setPace: the pauses and the pointer's travel from now on (the pauses under way too); the start button's length follows
  setPace(x) { const was = this.clock.rate; this.clock.setRate(x); if (this.clock.rate !== was) this._measure(); }

  // the first frame, before it starts: scene 1's opening — an empty screen, no pointer
  _first() {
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
      untag: () => tour._untag(), // a dialog opened over where it was: the word goes at once
      // …and when what the click made shows where the word is (a review's results, a window over the page)
      untagOver: (keys) => { const b = st.box(tour.tagEl); if (b && keys.some((k) => overlaps(b, st.clearOf(k)))) tour._untag(); },
      pulse: (from, to, ms) => st.pulse(from, to, ms),
      flash: (k) => st.flash(k),
      async move(k, ms = MOVE_MS, at) {
        const to = st.point(k, at), from = tour._ptr || to;
        tour.ptr.classList.add('on');
        tour._ptr = to;
        const a = `translate(${from.x}px, ${from.y}px)`, b = `translate(${to.x}px, ${to.y}px)`;
        tour.ptr.style.transform = b;
        tour.ptr.animate([{ transform: a }, { transform: b }], { duration: ms * tour.clock.rate, easing: 'cubic-bezier(0.45, 0, 0.2, 1)' });
        await tour.clock.sleep(ms);
      },
      // press(k, word, clear): the click on part k, its word beside the pointer — clear of the part, of what is typed,
      // and of what the click makes appear (clear: Stage.clearOf's names)
      async press(k, tag, clear = []) {
        const el = st.k(k);
        tour._tag(tag, k, clear);
        tour.ptr.classList.add('down');
        el?.classList.add('press');
        await tour.clock.sleep(PRESS_MS, true);
        el?.classList.remove('press');
        tour.ptr.classList.remove('down');
      },
      async hold(k, clear = []) {
        tour._tag('Press and hold', k, clear);
        tour.ptr.classList.add('hold');
        st.k(k)?.classList.add('press');
        await tour.clock.sleep(HOLD_MS, true);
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

  // The word for what the pointer does, beside it, inside the stage: below
  // and right of it where that is clear, else the nearest side that is —
  // never over the part it presses, over what is typed or its caret, over
  // what the click makes appear (clear), or over the pointer (Stage.tagSpot)
  _tag(text, k, clear = []) {
    const p = this._ptr || { x: 0, y: 0 }, el = this.tagEl, st = this.stage;
    el.textContent = text;
    const w = el.offsetWidth || 80, h = el.offsetHeight || 18;
    const cl = clear.map((c) => st.clearOf(c)).filter(Boolean);
    const hard = [st.box(st.k(k), true), ...st.typedBoxes(), ...cl.filter((b) => b.hard)].filter(Boolean), soft = cl.filter((b) => !b.hard);
    const { x, y } = st.tagSpot(p, w, h, hard, soft);
    Object.assign(el.style, { left: `${x}px`, top: `${y}px` });
    el.classList.add('on');
    clearTimeout(this._tagT);
    this._tagT = setTimeout(() => el.classList.remove('on'), 900 * this.clock.rate);
  }

  _untag() {
    const el = this.tagEl;
    clearTimeout(this._tagT);
    el.style.transition = 'none'; el.classList.remove('on'); void el.offsetWidth; el.style.transition = '';
  }

  // ---- showing a scene ----
  _caption() {
    const s = SCENES[this.i], c = this.ctx(), idle = this.mode === 'idle';
    const title = (c.phone && s.titlePhone) || s.title;
    this.root.querySelector('.tour-cap .step').textContent = idle ? `${SCENES.length} steps` : `Step ${this.i + 1} of ${SCENES.length}`;
    this.root.querySelector('.tour-cap p').innerHTML = idle ? INTRO() : `<b>${title}.</b> ${s.cap(c)}`; // (its height is reserved: _reserve)
    this.root.querySelectorAll('.steps .st').forEach((b, j) => {
      const sj = SCENES[j];
      b.setAttribute('aria-label', `Step ${j + 1}: ${(c.phone && sj.titlePhone) || sj.title}`);
      b.classList.toggle('seen', this.seen.has(j));
      if (j === this.i && !idle) b.setAttribute('aria-current', 'step'); else b.removeAttribute('aria-current');
    });
    this._controls();
  }

  // The caption block keeps one height from the first frame to the last: the
  // tallest caption of this drawing — every caption sits, unseen, in the same
  // grid cell as the one shown, so the height follows the width in the same
  // frame (measured by script, a new width showed the old height for a frame).
  _reserve() {
    const c = this.ctx(), gs = this.root.querySelectorAll('.tour-cap .ghost');
    gs[0].innerHTML = INTRO();
    SCENES.forEach((s, i) => { gs[i + 1].innerHTML = `<b>${(c.phone && s.titlePhone) || s.title}.</b> ${s.cap(c)}`; });
  }

  // The one button under the stage, in the same place throughout: Start, then
  // Next — quiet while a scene plays, the accent's breathing edge while it
  // waits for the person — then the way on to the working parts. It keeps the
  // width of its longest words, so nothing beside it moves.
  _controls() {
    const r = this.root, reduced = this.reduced.matches, next = r.querySelector('[data-next]'), n = this.seconds;
    r.dataset.mode = this.mode; // (where it stands, for the page's own tests: idle | playing | waiting, at scene data-at)
    r.dataset.at = String(this.i);
    const start = reduced ? `Start the showcase, ${SCENES.length} steps` : `Start the ${n}-second showcase`;
    const word = this.mode === 'idle' ? start : this.mode === 'waiting' && this.i === LAST ? 'See the working parts' : 'Next';
    next.querySelector('.now').textContent = word;
    next.querySelector('.gh').textContent = start;
    const playing = this.mode === 'playing';
    next.classList.toggle('primary', !playing);
    if (playing) next.setAttribute('aria-disabled', 'true'); else next.removeAttribute('aria-disabled');
    // (the breathing edge: waiting for the person after a scene; not before the start, never under reduced motion — CSS)
    if (this.mode === 'waiting') next.dataset.wait = ''; else delete next.dataset.wait;
    const end = this.mode === 'waiting' && this.i === LAST;
    // (the skip and the end's panel share one box, the larger of the two: nothing under them moves at the end)
    r.querySelector('.tour-end').classList.toggle('off', !end);
    r.querySelector('.tour-foot .skip').classList.toggle('off', end);
    const c = this.ctx();
    r.querySelector('.tour-end [data-ways]').innerHTML = framed
      ? (c.phone
        ? 'Or tap its button in the top bar — the agent’s glyph, beside settings. No button there? Workspace agents aren’t set up for you yet: an admin turns them on.'
        : 'Or use the <b>workspace agent</b> chip in the top bar, or <kbd>Ctrl+J</kbd> (<kbd>⌘J</kbd> on a Mac). No chip there? Workspace agents aren’t set up for you yet: an admin turns them on.')
      : 'Open your agent from your workspace: the <b>workspace agent</b> chip in the top bar, or <kbd>Ctrl+J</kbd> (<kbd>⌘J</kbd> on a Mac). In the xbin app, it has a button of its own at the end of each bar.';
  }

  // still(i): scene i as a picture, waiting for the person (reduced motion's slideshow)
  still(i) {
    this._stop();
    this.i = Math.max(0, Math.min(LAST, i));
    this.seen.add(this.i);
    this.mode = 'waiting';
    const S = this._stills[this.i];
    this.stage.render(S, true);
    this.stage.el.classList.add('instant'); // a still: the pointer lands, it doesn't fade in
    this._ptrAt(S.ptr);
    void this.stage.el.offsetWidth;
    this.stage.el.classList.remove('instant');
    this._caption();
    if (this.i === LAST) this._said('ended');
  }

  // the frame the tour is on, drawn again (a new width, the other drawing, after the harness drew another)
  _redraw() {
    if (this.mode === 'idle') return this._first();
    if (this.mode === 'playing') return this.play(this.i);
    if (this.reduced.matches) return this.still(this.i);
    const S = this._ends[this.i];
    this.stage.render(S, true);
    this._ptrAt(this.i === LAST ? null : S.ptr);
    this._caption();
  }

  _stop() {
    this.clock.cancel();
    this.clock = new Clock(this.clock.rate); // a new clock for the scene, at the tour's pace
    for (const a of this.stage.el.getAnimations({ subtree: true })) a.cancel();
  }

  _said(what) { this.root.dispatchEvent(new CustomEvent('welcome-tour', { bubbles: true, detail: { what } })); }

  // play(i, on): scene i, and then wait for the person. On goes on from the
  // frame on the stage (Next after the scene before it ended); otherwise the
  // scene starts from its first frame, the pointer fading in at its place (a
  // jump, Back, Replay).
  async play(i, on = false) {
    if (this.reduced.matches) return this.still(i);
    if (on) { this.clock.cancel(); this.clock = new Clock(this.clock.rate); } else this._stop();
    this.i = Math.max(0, Math.min(LAST, i));
    this.seen.add(this.i);
    this.mode = 'playing';
    const run = this.clock;
    this.held = this._out();
    this._sync();
    if (!on) {
      const start = this.i ? this._ends[this.i - 1] : BASE;
      this.stage.render(start, true);
      this._ptrAt(this.i ? start.ptr : null);
    }
    this._caption();
    try {
      await SCENES[this.i].run(this.t, this.ctx());
    } catch (e) {
      if (e !== CANCEL) throw e;
      return;
    }
    if (run !== this.clock) return; // moved elsewhere meanwhile
    this.stage.render(this._ends[this.i]); // where it ends, exactly
    this.mode = 'waiting';
    if (this.i === LAST) this.ptr.classList.remove('on'); // the end frame: the workspace at rest
    this._caption();
    if (this.i === LAST) this._said('ended');
  }

  // the person's controls
  start() { if (this.mode === 'idle') this.play(0); }
  next() {
    if (this.mode === 'idle') return this.start();
    if (this.mode !== 'waiting') return; // (Next is quiet while a scene plays)
    if (this.i < LAST) return this.play(this.i + 1, true);
    this._said('on'); // after the last scene: the way on, to the working parts
  }
  // a step marker, Back, Home and End, Replay: that scene from its start
  jump(i) { this.play(Math.max(0, Math.min(LAST, i))); }
  // stopped, at its first frame (the page shows the working parts instead)
  reset() { this._stop(); this.mode = 'idle'; this._untag(); this._first(); }

  // out of sight (the tile, the tab, the stage scrolled away): a playing scene waits and goes on when it is seen again
  _out() { return document.hidden || !this.visible; }
  _autoPause() { this.held = this._out(); this._sync(); }

  // time and motion run only while a scene plays and is seen
  _sync() {
    this.root.dataset.held = this.held ? 'held' : '';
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

  _wire() {
    const r = this.root;
    r.querySelector('[data-next]').addEventListener('click', () => this.next());
    r.querySelector('[data-replay]').addEventListener('click', () => this.jump(0));
    r.querySelector('[data-skip]').addEventListener('click', () => this._said('skip'));
    r.querySelectorAll('.steps .st').forEach((b) => b.addEventListener('click', () => this.jump(Number(b.dataset.step))));
    // the keys, anywhere on the page while it shows the showcase: → and Space go on as Next does, ← back a
    // scene, Home and End; a button keeps its own Space and Enter
    document.addEventListener('keydown', (e) => {
      if (e.defaultPrevented || e.altKey || e.ctrlKey || e.metaKey || !this.root.offsetParent) return;
      const tg = e.target, onButton = tg.closest?.('button, a, input, select, textarea, [contenteditable]');
      if (tg.closest?.('welcome-notes, .tour-end')) return;
      const k = e.key;
      if (k === 'ArrowRight' || (k === ' ' && !onButton)) { e.preventDefault(); this.next(); return; }
      if (this.mode === 'idle') return;
      const to = k === 'ArrowLeft' ? this.i - 1 : k === 'Home' ? 0 : k === 'End' ? LAST : null;
      if (to == null || to < 0) return;
      e.preventDefault();
      this.jump(to);
    });
    r.querySelector('[data-open-agent]')?.addEventListener('click', () => {
      // the shell opens the dock as its chip would: nothing is typed or granted (D278)
      window.parent.postMessage({ type: 'xbin:open-agent' }, '*');
    });
    // out of sight, a scene waits: a frame that isn't shown (another screen, a closed tile, the working parts in its
    // place) reports no intersection at all
    this.visible = true;
    new IntersectionObserver((es) => {
      for (const e of es) { this.visible = e.isIntersecting && e.intersectionRatio >= 0.25; this._autoPause(); }
    }, { threshold: [0, 0.25, 0.5] }).observe(this.stage.el);
    document.addEventListener('visibilitychange', () => this._autoPause());
    this.reduced.addEventListener?.('change', () => {
      if (this.mode !== 'idle') { if (this.reduced.matches) this.still(this.i); else this._redraw(); }
      this._controls();
    });
    // a new width: the other drawing (phone ↔ desktop), or the same one placed again; a hidden tour (width 0) is left be
    let width = this.root.clientWidth;
    new ResizeObserver(() => {
      const w = this.root.clientWidth;
      if (w === width || !w) return;
      width = w;
      const swapped = this._layout();
      this._reserve();
      if (swapped) this._measure();
      if (this.mode !== 'playing' || swapped) this._redraw();
    }).observe(this.root);
  }
}

// two boxes in the stage's px overlap
const overlaps = (a, b) => !!a && !!b && a.l < b.r && a.r > b.l && a.t < b.b && a.b > b.t;

export const tour = new Tour(document.querySelector('#tour'));
