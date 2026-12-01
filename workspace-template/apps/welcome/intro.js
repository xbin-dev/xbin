/**
 * intro.js — the welcome tile's tour (D278): eight short scenes of using
 * the workspace, played once on the stage intro-stage.js draws, each with a
 * caption that names the control it teaches.
 *
 * The workspace's one teaching animation, and it keeps to that: it plays
 * once, by itself, when the stage is mostly in view; it pauses while the
 * tile or the tab is hidden; it never loops. The person can pause it, play
 * it, jump to a scene (the step markers, or the arrow keys) and replay it.
 * Every scene ends on a still that says what the scene taught, so the
 * markers work as a slideshow; with reduced motion the tour is only that —
 * stills, stepped by hand, nothing moving.
 *
 * Its end frame offers "Open my workspace agent": the message
 * xbin:open-agent asks the shell to open the person's dock, as its chip
 * does (docs/protocol.md, tile ↔ shell messaging). The words beside it
 * always name the other ways in, so a shell that doesn't know the message
 * is no dead end.
 */
import { Stage, ASK } from './intro-stage.js';
import { iconSvg } from '/vendor/bx-icons.js';

const CANCEL = Symbol('cancelled');

// Clock: the scenes' time — sleeps that stop while the tour is paused and
// end (rejecting with CANCEL) when it jumps elsewhere.
class Clock {
  constructor() { this.timers = new Set(); this.paused = false; }
  sleep(ms) {
    return new Promise((res, rej) => {
      const t = { left: ms, at: 0, id: 0, res, rej };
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
const U = { id: 'u', kind: 'user' };
const A1 = { id: 'a1', kind: 'agent' };
const R1 = (done) => ({ id: 'r1', kind: 'req', done });
const B1 = (done) => ({ id: 'b1', kind: 'brief', done });
const RUN = (status, time = '') => ({ id: 't1', kind: 'run', status, time });
const ASKED = [U, A1, R1(true), B1(true)];

const BASE = Object.freeze({ layout: 'tiled', tiles: ['welcome'], front: 'welcome', crm: 'none', bars: 0, mine: false, dock: false, chip: false,
  comp: '', focus: false, convo: [], wait: 0, sheet: null, win: false, rows: 0, menu: null, drawer: false, callouts: [], ptr: null });

// (a narrow desktop drawing keeps its sidebar collapsed: nothing to name there)
const CALLOUTS = (phone, narrow = false) => (phone ? ['ham', 'tabp', 'tile'] : narrow ? ['tab', 'chips', 'tile'] : ['tab', 'chips', 'side', 'tile']);

function endStates(phone, narrow) {
  const e = [];
  e[0] = { ...BASE, callouts: CALLOUTS(phone, narrow) };
  e[1] = { ...e[0], callouts: [], dock: true, chip: true, ptr: 'chip' };
  e[2] = { ...e[1], convo: [U], ptr: 'send' };
  e[3] = { ...e[2], convo: ASKED, mine: true, ptr: 'composer' };
  e[4] = { ...e[3], convo: [...ASKED, RUN('finished')], tiles: ['welcome', 'crm'], front: 'crm', crm: 'chart', bars: 6,
    ...(phone ? { dock: false, chip: false, ptr: 'sw-crm' } : { ptr: 'open-run' }) };
  e[5] = { ...e[4], dock: false, chip: false, menu: { kind: 'tile', at: 'th-crm', hot: 'm-ask' }, ptr: 'm-ask' };
  e[6] = phone ? { ...e[5], menu: null, front: 'welcome', callouts: ['switch'], ptr: 'sw-welcome' }
    : { ...e[5], menu: null, layout: 'canvas', ptr: 'tab' };
  e[7] = phone ? { ...e[6], callouts: [], tiles: ['welcome', 'crm', 'mgr'], front: 'mgr', ptr: 'sw-mgr' }
    : { ...e[6], tiles: ['welcome', 'crm', 'mgr'], ptr: 'th-mgr' };
  return e;
}

// The slideshow's picture of a scene: its end, except where the control it
// teaches is gone by then — the approval, the tab's Layout lines, Open tile ▸.
function stillStates(phone, e) {
  const s = [...e];
  s[3] = { ...e[2], convo: [U, A1, R1(false)], wait: 1, sheet: 'create', ptr: 'allow' };
  if (phone) {
    s[7] = { ...e[6], callouts: [], drawer: true, ptr: 'row-manager:l' };
  } else {
    s[6] = { ...e[5], menu: { kind: 'tab', at: 'tab', hot: 'm-canvas' }, ptr: 'm-canvas' };
    s[7] = { ...e[6], menu: { kind: 'canvas', at: 'bg', hot: 'm-open', sub: 'open', subOf: 'm-open', subHot: 's-manager' }, ptr: 's-manager' };
  }
  return s;
}

// ---- the scenes: a title, a caption in the words of the device in hand, and how it plays ----
// c: {phone (the phone's drawing), touch (no hover: a tap is the click)}
const tapOr = (c) => (c.phone || c.touch ? 'Tap' : 'Click');
// the tile menu button in a tile's title bar, drawn as the shell draws it
const MORE = `<span class="gl">${iconSvg('ellipsis', { size: 16, label: 'tile menu' })}</span>`;
const SCENES = [
  {
    title: 'Your workspace',
    cap: (c) => (c.phone
      ? 'A screen of tiles, one at a time on a phone. The menu button opens the sidebar; the screen tabs sit under the top bar.'
      : 'A screen of tiles under the top bar: the screen’s tab, the chips, and the sidebar with every tile you can open.'),
    async run(t, c) {
      await t.wait(400);
      const list = CALLOUTS(c.phone, c.narrow);
      for (let n = 1; n <= list.length; n++) { t.set({ callouts: list.slice(0, n) }); await t.wait(650); }
      await t.wait(1400);
    },
  },
  {
    title: 'Open your agent',
    cap: (c) => (c.phone
      ? 'The agent’s button in the top bar opens your workspace agent. On a phone it is the whole page; the same button closes it.'
      : 'The workspace agent chip in the top bar opens your agent beside the screen. Ctrl+J (⌘J on a Mac) does the same.'),
    async run(t, c) {
      t.set({ callouts: [] });
      t.ptrAt('main');
      await t.wait(300);
      await t.move('chip', 900);
      await t.press('chip', tapOr(c));
      t.set({ chip: true, dock: true, ptr: 'chip' });
      await t.wait(1700);
    },
  },
  {
    title: 'Ask for an outcome',
    cap: () => 'Ask for an outcome in plain words: what you want, and how you will know it is done. The agent works out the steps.',
    async run(t, c) {
      await t.move('composer', 700, 'l');
      await t.press('composer', tapOr(c));
      t.set({ focus: true });
      for (let i = 1; i <= ASK.length; i++) { t.set({ comp: ASK.slice(0, i) }); await t.wait(24); }
      await t.wait(500);
      await t.move('send', 500);
      await t.press('send', tapOr(c));
      t.set({ comp: '', focus: false, convo: [U], ptr: 'send' });
      await t.wait(1300);
    },
  },
  {
    title: 'It asks first',
    cap: () => 'It asks before it changes anything: each step opens xbin’s own approval — here Create the tile, then Start — and nothing happens until you allow it.',
    async run(t, c) {
      await t.wait(600);
      t.set({ convo: [U, A1] });
      await t.wait(1700);
      t.set({ convo: [U, A1, R1(false)], wait: 1 });
      await t.wait(900);
      await t.move('rev-r1', 700);
      await t.press('rev-r1', tapOr(c));
      t.set({ sheet: 'create' });
      await t.wait(2000);
      await t.move('allow', 600);
      await t.press('allow', tapOr(c));
      t.set({ sheet: null, convo: [U, A1, R1(true)], wait: 0, mine: true });
      await t.wait(1000);
      t.set({ convo: [U, A1, R1(true), B1(false)] });
      await t.wait(1400);
      await t.move('rev-b1', 600);
      await t.press('rev-b1', tapOr(c));
      t.set({ sheet: 'start' });
      await t.wait(2000);
      await t.move('allow', 600);
      await t.press('allow', tapOr(c));
      t.set({ sheet: null, convo: ASKED, ptr: 'composer' });
      await t.wait(1100);
    },
  },
  {
    title: 'A tile agent builds it',
    cap: () => 'The new tile’s own coding agent builds it. Open shows its session live, and the page fills in as it saves. The chart is an example.',
    async run(t, c) {
      t.set({ convo: [...ASKED, RUN('starting')] });
      await t.wait(1100);
      for (const s of ['0:03', '0:07']) { t.set({ convo: [...ASKED, RUN('working', s)] }); await t.wait(450); }
      await t.move('open-run', 600);
      await t.press('open-run', tapOr(c));
      t.set({ tiles: ['welcome', 'crm'], front: 'crm', crm: 'empty', win: true, rows: 0, convo: [...ASKED, RUN('working', '0:09')],
        ...(c.phone ? { dock: false, chip: false } : {}) });
      if (c.phone) t.ptrHide();
      await t.wait(800);
      const times = ['0:14', '0:22', '0:31', '0:38'];
      for (let r = 1; r <= 4; r++) {
        t.set({ rows: r, convo: [...ASKED, RUN('working', times[r - 1])], ...(r >= 2 ? { crm: 'chart', bars: (r - 1) * 2 } : {}) });
        await t.wait(850);
      }
      t.set({ rows: 5, bars: 6, convo: [...ASKED, RUN('finished')] });
      await t.wait(1700);
      if (c.phone) t.ptrAt('main');
      await t.move('win-x', 600);
      await t.press('win-x', tapOr(c));
      t.set({ win: false, rows: 0, ptr: c.phone ? 'sw-crm' : 'open-run' });
      await t.wait(1600);
    },
  },
  {
    title: 'Right-click for controls',
    titlePhone: 'Hold for controls',
    cap: (c) => (c.phone
      ? `Press and hold a tile’s title bar, or tap ${MORE} in it, for the tile’s menu: terminal, logs, source, proposals, Ask my agent about this tile.`
      : c.touch
        ? `Tap ${MORE} in a tile’s title bar for the tile’s menu: terminal, logs, source, proposals, Open full page, Ask my agent about this tile.`
        : `Right-click a tile (or ${MORE} in its title bar) for its controls: terminal, logs, source, proposals, Open full page, Ask my agent about this tile.`),
    async run(t, c) {
      if (!c.phone) {
        await t.move('chip', 800);
        await t.press('chip', 'Click');
        t.set({ dock: false, chip: false });
        await t.wait(900);
      }
      const at = c.touch && !c.phone ? 'more-crm' : 'th-crm'; // a tablet: the tile menu button (no long-press on a wide screen)
      await t.move(at, 700, at === 'th-crm' ? 'l' : undefined);
      if (c.phone) await t.hold(at); else await t.press(at, c.touch ? 'Tap' : 'Right-click');
      t.set({ menu: { kind: 'tile', at: 'th-crm' } });
      await t.wait(800);
      for (const q of ['m-terminal', 'm-logs', 'm-source', 'm-proposals']) { await t.move(q, 280); t.hot(q); await t.wait(260); }
      await t.move('m-ask', 700);
      t.hot('m-ask');
      t.set({ ptr: 'm-ask' });
      await t.wait(2000);
    },
  },
  {
    title: 'Change the layout',
    titlePhone: 'Switch tiles',
    cap: (c) => (c.phone
      ? 'A phone shows one tile of a screen at a time: switch between them in the strip above the tile.'
      : 'Right-click the screen’s tab to change its layout: Canvas, Fixed width, Document or Tiled. A new screen starts Tiled.'),
    async run(t, c) {
      t.set({ menu: null });
      await t.wait(600);
      if (c.phone) {
        await t.move('sw-welcome', 700);
        await t.press('sw-welcome', 'Tap');
        t.set({ front: 'welcome' });
        await t.wait(1000);
        await t.move('sw-crm', 500);
        await t.press('sw-crm', 'Tap');
        t.set({ front: 'crm' });
        await t.wait(900);
        await t.move('sw-welcome', 500);
        await t.press('sw-welcome', 'Tap');
        t.set({ front: 'welcome', callouts: ['switch'], ptr: 'sw-welcome' });
        await t.wait(1800);
        return;
      }
      await t.move('tab', 800);
      await t.press('tab', 'Right-click');
      t.set({ menu: { kind: 'tab', at: 'tab' } });
      await t.wait(1000);
      await t.move('m-canvas', 600);
      t.hot('m-canvas');
      await t.wait(600);
      await t.press('m-canvas', 'Click');
      t.set({ menu: null, layout: 'canvas', ptr: 'tab' });
      await t.wait(2100);
    },
  },
  {
    title: 'Open another tile',
    cap: (c) => (c.phone
      ? 'The menu button opens the sidebar, with every tile you can open: tap one to open it on this screen.'
      : 'Right-click the background to open another tile, create one or start a new screen. A tile’s menu has the same lines under “workspace”.'),
    async run(t, c) {
      if (c.phone) {
        t.set({ callouts: [] });
        await t.move('ham', 700);
        await t.press('ham', 'Tap');
        t.set({ drawer: true });
        await t.wait(1100);
        await t.move('row-manager', 600, 'l');
        await t.press('row-manager', 'Tap');
        t.set({ drawer: false, tiles: ['welcome', 'crm', 'mgr'], front: 'mgr', ptr: 'sw-mgr' });
        await t.wait(2000);
        return;
      }
      await t.move('bg', 900);
      await t.press('bg', 'Right-click');
      t.set({ menu: { kind: 'canvas', at: 'bg' } });
      await t.wait(900);
      await t.move('m-open', 500);
      t.set({ menu: { kind: 'canvas', at: 'bg', hot: 'm-open', sub: 'open', subOf: 'm-open' } });
      await t.wait(900);
      await t.move('s-manager', 600);
      t.set({ menu: { ...t.S().menu, subHot: 's-manager' } });
      await t.wait(500);
      await t.press('s-manager', 'Click');
      t.set({ menu: null, tiles: ['welcome', 'crm', 'mgr'], ptr: 'th-mgr' });
      await t.wait(2000);
    },
  },
];

const framed = window.parent !== window;

class Tour {
  constructor(root) {
    this.root = root;
    root.innerHTML = `<div class="tour-stage"></div>
      <div class="tour-cap" aria-live="polite"><span class="step"></span><p></p></div>
      <div class="tour-ctl">
        <button type="button" class="play" data-play></button>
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
    this.clock = new Clock();
    this.i = 0;
    this.seen = new Set();
    this.mode = 'still'; // still | playing | paused (by the person) | ended
    this.held = false; // out of sight (the stage scrolled away, another screen, the tab hidden): a playing tour waits, still "playing"
    this.started = false;
    this.visible = false;
    this.reduced = matchMedia('(prefers-reduced-motion: reduce)');
    this.coarse = matchMedia('(hover: none)');
    this._layout();
    this.still(0, false);
    this._wire();
  }

  ctx() { return { phone: this.stage.phone, narrow: this.stage.narrow, touch: this.coarse.matches }; }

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
    this._ends = endStates(phone, narrow);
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
      wait: (ms) => tour.clock.sleep(ms),
      ptrAt: (k) => tour._ptrAt(k),
      ptrHide: () => tour.ptr.classList.remove('on'),
      async move(k, ms = 600, at) {
        const to = st.point(k, at), from = tour._ptr || to;
        tour.ptr.classList.add('on');
        tour._ptr = to;
        const a = `translate(${from.x}px, ${from.y}px)`, b = `translate(${to.x}px, ${to.y}px)`;
        tour.ptr.style.transform = b;
        tour.ptr.animate([{ transform: a }, { transform: b }], { duration: ms, easing: 'cubic-bezier(0.45, 0, 0.2, 1)' });
        await tour.clock.sleep(ms);
      },
      async press(k, tag) {
        const el = st.k(k), right = el ? el.getBoundingClientRect().right - st.el.getBoundingClientRect().left : null;
        tour._tag(tag, /right-click/i.test(tag), right); // a menu opens below-right of a right-click: its word goes the other way
        tour.ptr.classList.add('down');
        el?.classList.add('press');
        await tour.clock.sleep(220);
        el?.classList.remove('press');
        tour.ptr.classList.remove('down');
      },
      async hold(k) {
        tour._tag('Press and hold');
        tour.ptr.classList.add('hold');
        st.k(k)?.classList.add('press');
        await tour.clock.sleep(560);
        st.k(k)?.classList.remove('press');
        tour.ptr.classList.remove('hold');
      },
    };
  }

  _ptrAt(k) {
    if (!k) { this.ptr.classList.remove('on'); this._ptr = null; return; }
    const [key, at] = k.split(':'); // 'row-manager:l': a spot in it, not its centre
    const p = this.stage.point(key, at);
    this._ptr = p;
    this.ptr.getAnimations().forEach((a) => a.cancel());
    this.ptr.style.transform = `translate(${p.x}px, ${p.y}px)`;
    this.ptr.classList.add('on');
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
    this._tagT = setTimeout(() => el.classList.remove('on'), 900);
  }

  // ---- showing a scene ----
  _caption() {
    const s = SCENES[this.i], c = this.ctx();
    const title = (c.phone && s.titlePhone) || s.title;
    this.root.querySelector('.tour-cap .step').textContent = `Step ${this.i + 1} of ${SCENES.length}`;
    this.root.querySelector('.tour-cap p').innerHTML = `<b>${title}.</b> ${s.cap(c)}`;
    this.root.querySelectorAll('.steps .st').forEach((b, j) => {
      const sj = SCENES[j];
      b.setAttribute('aria-label', `Step ${j + 1}: ${(c.phone && sj.titlePhone) || sj.title}`);
      b.classList.toggle('seen', this.seen.has(j));
      if (j === this.i) b.setAttribute('aria-current', 'step'); else b.removeAttribute('aria-current');
    });
    this._controls();
  }

  _controls() {
    const play = this.root.querySelector('[data-play]');
    const reduced = this.reduced.matches;
    play.hidden = reduced;
    const [icon, word] = this.mode === 'playing' ? ['pause', 'Pause'] : this.mode === 'ended' ? ['refresh', 'Replay'] : ['play', 'Play'];
    play.innerHTML = `${iconSvg(icon, { size: 16 })}<span>${word}</span>`;
    play.classList.toggle('primary', false);
    this.root.querySelector('[data-next]').hidden = this.mode === 'playing' || this.i >= SCENES.length - 1;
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
    this.clock = new Clock();
    for (const a of this.stage.el.getAnimations({ subtree: true })) a.cancel();
  }

  // play(from): the scenes from `from` to the end, each from where the one before it ended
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
        const start = i ? this._ends[i - 1] : BASE;
        this.stage.render(start, true);
        if (i === 0) this._ptrAt(null); else this._ptrAt(start.ptr || 'main');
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
        if (this.visible && !this.started && !this.reduced.matches && !document.hidden) this.play(0);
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
      if (this.mode === 'playing' && swapped) this.play(this.i);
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
