/**
 * intro-stage.js — the tour's stage (D278): an abstract workspace, blocks
 * and lines in the theme's tokens, with the real names of the controls it
 * teaches. It knows how to draw one state of the tour (render) and where
 * each part of the drawing is (point), nothing about time: intro.js plays
 * the scenes.
 *
 * Every word drawn here is a control's real label, in the order the shell
 * shows it (workspace-template/shell/menus.js, shell-tabs.js, shell-agent.js;
 * the agent's chrome in /vendor/agent-chrome-words.js and its page's words).
 * A line of a long menu may be left out on a small stage (`minor`), never
 * moved. What is not taught is a block, not a word. The one exception is
 * the new tile's own page: it is invented (it is what a tile agent might
 * build), so it keeps to a few words and is blocks and lines otherwise.
 *
 * That page builds itself part by part (PARTS, in the order code would make
 * them): every part has its box from the start and only fades and scales in
 * place, so nothing moves when one appears; the Configure pane takes the
 * same box as the dashboard.
 *
 * Two drawings of the same states: the desktop's (top bar, sidebar, canvas,
 * the dock beside it) and a phone's (the tab row under the top bar, one tile
 * at a time, the dock as the page, menus as bottom sheets, the sidebar as a
 * drawer) — `phone` picks one.
 */
import { iconSvg } from '/vendor/bx-icons.js';

const I = (name, size = 12) => iconSvg(name, { size });

// what a person types to their agent, and what it answers (an example)
export const ASK = 'Make a tile that connects to our CRM and charts new users per week, by owner.';
const PLAN = 'Plan: create apps/new-users, then brief its tile agent to connect to the CRM and draw the chart. Each step waits for your approval.';
export const LAST = 'Connected to the CRM. The chart shows the last six weeks.';
export const NEEDS = 'Needs the CRM’s address and API key: the tile’s Configure tab';
// what the person types into the tile's Configure tab (the key is only ever dots)
export const ADDR = 'https://crm.example.com';
export const KEYLEN = 16;

// the example chart: six weeks, three owners (stacked; arbitrary)
const WEEKS = [[3, 2, 1], [4, 2, 2], [3, 3, 2], [5, 3, 2], [4, 4, 3], [6, 4, 3]];
const OWNERS = ['Ana', 'Ben', 'Chen'];
const PEAK = Math.max(...WEEKS.map((w) => w[0] + w[1] + w[2]));
const PER = OWNERS.map((_, j) => WEEKS.reduce((n, w) => n + w[j], 0)); // each owner's six weeks
const TOTAL = PER.reduce((a, b) => a + b, 0);
const STATS = [String(TOTAL), String(WEEKS[5].reduce((a, b) => a + b, 0)), '+18%'];

// The new tile's page, part by part, in the order its code would make them:
// the layout (heading, tabs, stat cards, the chart's frame, legend, the
// owners' table and its rows), then what the CRM's numbers fill in (bars, values,
// meters), then the last touches (the table's total, "Updated just now").
export const PARTS = ['head', 'tabs', 'st0', 'st1', 'st2', 'chart', 'legend', 'owners', 'row0', 'row1', 'row2',
  'bar0', 'bar1', 'bar2', 'bar3', 'bar4', 'bar5', 'val0', 'val1', 'val2', 'met0', 'met1', 'met2',
  'total', 'foot'];
export const LAID = PARTS.indexOf('bar0'); // all layout, no data
export const FILLED = PARTS.indexOf('total'); // the numbers in: all but the last touches

const lines = (n, cls = '') => Array.from({ length: n }, (_, i) => `<i class="ln ${cls} w${i % 4}"></i>`).join('');

function tileHTML(id, name, path, body) {
  return `<div class="s-tile off" data-t="${id}"><div class="s-card">
    <div class="s-th" data-k="th-${id}"><i class="live"></i><b>${name}</b><span class="path">${path}</span><span class="sp"></span>
      <span class="g">${I('terminal')}</span><span class="g" data-k="more-${id}">${I('ellipsis')}</span></div>
    <div class="s-tb">${body}</div></div></div>`;
}

// the new tile's page: a dashboard and its Configure tab, in one box
const pageHTML = () => `<div class="pg" data-k="pg">
    <div class="pg-h" data-part="head"><b>New users</b></div>
    <div class="pg-tabs" data-part="tabs"><span class="on" data-k="tab-dash">Dashboard</span><span data-k="tab-cfg">Configure</span></div>
    <div class="pg-body" data-k="pg-body">
      <div class="dash">
        <div class="stats">${STATS.map((v, i) => `<div class="stat" data-part="st${i}"><i class="ln lb w${i + 1}"></i><span class="v"><span class="none">—</span><b data-part="val${i}">${v}</b></span></div>`).join('')}</div>
        <div class="main">
          <div class="chart" data-part="chart">
            <div class="ch-t">Per week, by owner</div>
            <div class="plot"><i class="gl" style="top:25%"></i><i class="gl" style="top:50%"></i><i class="gl" style="top:75%"></i>
              <div class="bars">${WEEKS.map((w, i) => `<span class="bar" data-part="bar${i}" style="height:${Math.round((w[0] + w[1] + w[2]) / PEAK * 88)}%">${w.map((v, j) => `<i class="o${j}" style="flex-grow:${v}"></i>`).join('')}</span>`).join('')}</div>
              <div class="note" data-k="note">${I('plug')}<span>Not connected. Add the CRM in Configure.</span></div></div>
            <div class="ticks">${WEEKS.map(() => '<i></i>').join('')}</div>
            <div class="legend" data-part="legend">${OWNERS.map((o, j) => `<span><i class="o${j}"></i>${o}</span>`).join('')}</div>
          </div>
          <div class="owners" data-part="owners"><i class="ln lb w3"></i>
            ${OWNERS.map((o, j) => `<div class="orow" data-part="row${j}"><span>${o}</span><span class="trk"><i class="o${j}" data-part="met${j}" style="width:${Math.round(PER[j] / PER[0] * 100)}%"></i></span></div>`).join('')}
            <div class="orow tot" data-part="total"><span>Total</span><b>${TOTAL}</b></div>
          </div>
        </div>
        <div class="foot" data-part="foot">Updated just now</div>
      </div>
      <div class="cfgp" data-k="cfg">
        <div class="f"><span>CRM address</span><span class="fld" data-k="cfg-addr"><span class="v"></span><i class="caret"></i></span></div>
        <div class="f"><span>API key</span><span class="fld key" data-k="cfg-key"><span class="v"></span><i class="caret"></i></span></div>
        <div class="go"><span class="btn primary" data-k="cfg-connect">Connect</span><span class="ok" data-k="cfg-ok">${I('check')}<span>Connected</span></span></div>
      </div>
    </div>
  </div>`;

function stageHTML() {
  return `<div class="stage" aria-hidden="true">
  <div class="s-top" data-k="top">
    <span class="s-ham" data-k="ham">${I('menu')}</span>
    <span class="s-brand"></span>
    <span class="s-tabs"><span class="s-tab on" data-k="tab"><span class="mode">${I('tiling')}</span><span>Home</span></span></span>
    <span class="sp"></span>
    <span class="s-chips" data-k="chips"><span class="s-chip agent" data-k="chip">${I('agent')}<span class="lbl">workspace agent</span></span>
    <span class="s-chip">settings</span><span class="s-chip blank"></span><span class="s-chip blank wide"></span></span>
  </div>
  <div class="s-tabrow"><span class="s-tab on" data-k="tab-p"><span class="mode">${I('tiling')}</span><span>Home</span></span></div>
  <div class="s-body" data-k="body">
    <div class="s-side" data-k="side">
      <div class="s-filter"></div>
      <div class="s-sec mine">mine</div><div class="s-row mine" data-k="row-crm">new-users</div>
      <div class="s-sec">workspace</div>
      ${['admin', 'apidocs', 'manager', 'organisations', 'welcome'].map((n) => `<div class="s-row" data-k="row-${n}">${n}</div>`).join('')}
    </div>
    <div class="s-main" data-k="main">
      <svg class="s-dots" aria-hidden="true"><defs><pattern id="s-dot" width="24" height="24" patternUnits="userSpaceOnUse">
        <path d="M12 9.5v5M9.5 12h5" stroke="currentColor" stroke-width="1"/></pattern></defs><rect width="100%" height="100%" fill="url(#s-dot)"/></svg>
      <div class="s-switch" data-k="switch">
        <span data-sw="crm" data-k="sw-crm">new-users</span><span data-sw="mgr" data-k="sw-mgr">manager</span>
      </div>
      <div class="s-tiles">
        ${tileHTML('crm', 'new-users', 'apps/new-users', pageHTML())}
        ${tileHTML('mgr', 'manager', 'tiles/manager', `<div class="mg"><div class="mg-tabs"><i></i><i></i><i></i><i></i></div>${lines(1, 'f')}${lines(1, 'f')}${lines(1, 'f')}<i class="mg-btn"></i></div>`)}
      </div>
      <i class="s-bg" data-k="bg"></i>
      <div class="s-win" data-k="win">
        <div class="s-wh"><b>new-users</b><span class="path">apps/new-users</span><span class="sp"></span><span class="g" data-k="win-x">${I('xmark')}</span></div>
        <div class="s-wtabs"><span class="on">${I('agent')}<span>Claude Code</span></span></div>
        <div class="s-wrows">
          <div class="r">${I('doc')}<span>Read API.md</span></div>
          <div class="r">${I('pencil')}<span>Edit index.html</span><em class="add">+64</em></div>
          <div class="r">${I('pencil')}<span>Edit backend/crm.go</span><em class="add">+48</em></div>
          <div class="r">${I('pencil')}<span>Edit backend/main.go</span><em class="add">+31</em></div>
          <div class="r">${I('terminal')}<span>Run go build</span><em>exit 0</em></div>
          <div class="r said"><p>${LAST}</p></div>
        </div>
      </div>
    </div>
    <div class="s-dock" data-k="dock"><div class="s-dk">
      <div class="s-dh"><b>Workspace agent</b><span class="sp"></span><span class="s-wait">Waiting for you<i class="n">1</i></span></div>
      <div class="s-convo"><div class="s-empty"><b class="hd">Ask for an outcome</b>
        <p>The workspace agent plans the work, hands building to each tile's own agent, and asks you before it changes anything itself.</p>${lines(2)}</div>
        <div class="s-items"></div></div>
      <div class="s-comp" data-k="composer"><span class="tx"><span class="typed"></span><i class="caret"></i></span><span class="ph">Ask for an outcome…</span><span class="send" data-k="send">${I('send')}</span></div>
      <div class="s-sheet" data-k="sheet"></div>
    </div></div>
  </div>
  <div class="s-scrim"></div>
  <div class="s-menu" data-k="menu"></div>
  <div class="s-sub" data-k="sub"></div>
  <div class="s-cos"></div>
  <div class="s-ptr"><svg class="arrow" width="16" height="20" viewBox="0 0 16 20"><path d="M1.5 1.5v14.75l4-3.75 2.75 6.25 2.5-1.1-2.75-6.15h5.5z"/></svg><span class="touch"><i></i></span></div>
  <div class="s-tag"></div>
</div>`;
}

// the tile agent's session: its rows, as many as S.rows shows
export const ROWS = 6;

// ---- the menus, as the shell builds them (menus.js, shell-tabs.js, shell-agent.js) ----
// grid: the tile menu's four squares; sep; header; a line {icon, label, hint, sub, off, minor, key}
const TILE_MENU = [
  { grid: [['terminal', 'terminal'], ['list', 'logs'], ['code', 'source'], ['diff', 'proposals']] },
  { sep: 1 },
  { icon: 'xmark', label: 'Close on this screen', minor: 1 },
  { icon: 'restore', label: 'Unpin into a window', minor: 1 },
  { icon: 'tiling', label: 'Rotate split', minor: 2 },
  { icon: 'split', label: 'Swap with sibling', minor: 2 },
  { icon: 'popout', label: 'Open full page' },
  { icon: 'agent', label: 'Ask my agent about this tile', key: 'm-ask' },
  { sep: 1 }, { header: 'workspace' },
  { icon: 'window', label: 'Open tile', sub: 1 },
  { icon: 'plus', label: 'Create a new tile', sub: 1 },
  { icon: 'doc', label: 'Add heading or text', hint: 'not in Tiled', off: 1, sub: 1, minor: 2 },
  { icon: 'grid', label: 'New screen' },
  { sep: 1, minor: 1 }, { icon: 'settings', label: 'Admin', sub: 1, minor: 1 },
];
// the screen tab's menu on a Tiled screen, its only screen (Close needs another)
const TAB_MENU = [
  { icon: 'pencil', label: 'Rename…' },
  { icon: 'doc', label: 'Add heading', hint: 'not in Tiled', off: 1, minor: 1 },
  { icon: 'list', label: 'Add text', hint: 'not in Tiled', off: 1, minor: 1 },
  { sep: 1 }, { header: 'Layout' },
  { icon: 'grid', label: 'Canvas', key: 'm-canvas' },
  { icon: 'columns', label: 'Fixed width' },
  { icon: 'doc', label: 'Document' },
  { icon: 'tiling', label: 'Tiled', checked: 1 },
  { sep: 1 }, { icon: 'xmark', label: 'Close', off: 1 },
];
// the background's menu on a Canvas screen
const CANVAS_MENU = [
  { icon: 'window', label: 'Open tile', sub: 1, key: 'm-open' },
  { icon: 'plus', label: 'Create a new tile', sub: 1 },
  { icon: 'doc', label: 'Add heading or text', sub: 1 },
  { icon: 'grid', label: 'New screen' },
  { sep: 1 },
  { icon: 'doc', label: 'Layout', hint: 'Canvas', sub: 1 },
  { icon: 'restore', label: 'Bring windows on-screen', hint: 'pop-ups, floats', minor: 1 },
];
// Open tile ▸: the find box, then every tile — the one on this screen quiet, "open"
const OPEN_SUB = [
  { input: 'find a tile…' },
  { label: 'admin', mono: 1 }, { label: 'apidocs', mono: 1 }, { label: 'manager', mono: 1, key: 's-manager' },
  { label: 'new-users', mono: 1, hint: 'open', off: 1 }, { label: 'organisations', mono: 1 }, { label: 'welcome', mono: 1 },
];
const MENUS = { tile: TILE_MENU, tab: TAB_MENU, canvas: CANVAS_MENU };
const TITLES = { tile: 'new-users', tab: 'Home', canvas: 'Home' }; // a phone's sheet names what it is about

const slug = (s) => 'm-' + s.toLowerCase().replace(/[^a-z]+/g, '-').replace(/-+$/, '');

function menuHTML(items, { small, phone, title }) {
  const out = phone && title ? [`<div class="mt"><b>${title}</b><span class="g">${I('xmark')}</span></div>`] : [];
  let lastSep = true;
  for (const it of items) {
    if (it.minor && (small >= it.minor)) continue;
    if (it.sep) { if (!lastSep) out.push('<i class="msep"></i>'); lastSep = true; continue; }
    lastSep = false;
    if (it.header) { out.push(`<div class="mh">${it.header}</div>`); continue; }
    if (it.grid) { out.push(`<div class="mgrid">${it.grid.map(([g, l]) => `<span class="mq" data-k="m-${l}">${I(g, 14)}<span>${l}</span></span>`).join('')}</div>`); continue; }
    if (it.input) { out.push(`<div class="minput">${it.input}</div>`); continue; }
    out.push(`<div class="mi${it.off ? ' off' : ''}${it.mono ? ' mono' : ''}" data-k="${it.key || slug(it.label)}">
      <span class="ck">${it.checked ? I('check') : ''}</span>${it.icon ? I(it.icon) : ''}<span class="ml">${it.label}</span>
      ${it.hint ? `<span class="mhint">${it.hint}</span>` : ''}${it.sub ? `<span class="mch">${I('chevron-right')}</span>` : ''}</div>`);
  }
  return out.join('');
}

// ---- the agent's conversation and xbin's sheets ----
function itemHTML(it) {
  switch (it.kind) {
    case 'user': return `<div class="it user"><p>${ASK}</p></div>`;
    case 'agent': return `<div class="it said"><p>${PLAN}</p></div>`;
    case 'req': return `<div class="it card"><div class="ch">${I('plus')}<b>Create a tile</b></div>
      ${it.done ? `<div class="mk ok">${I('check')}<span>Allowed once by you</span></div>`
        : `<div class="mk warn">${I('shield')}<span>Waiting for your approval</span></div><span class="btn" data-k="rev-r1">Review…</span>`}</div>`;
    case 'brief': return `<div class="it card"><div class="ch"><b>Brief for new-users’ agent</b></div>
      <dl><dt>Goal</dt><dd>Chart new users per week, by owner, from the CRM</dd><dt>Done when</dt><dd>The last six weeks show</dd></dl>
      ${it.done ? `<div class="mk ok">${I('check')}<span>Started</span></div>` : '<span class="btn" data-k="rev-b1">Review and start…</span>'}</div>`;
    case 'run': {
      const [g, word, tone] = it.status === 'finished' ? ['check', 'finished', 'ok'] : it.status === 'starting' ? ['clock', 'starting', ''] : ['clock', `working ${it.time}`, ''];
      return `<div class="it card run"><div class="ch ${tone}">${I(g)}<b class="word">${word}</b></div>
        <div class="who"><b>Claude Code</b><span>new-users</span></div>
        <div class="last">${it.status === 'finished' ? LAST : it.last || ''}</div><span class="btn" data-k="open-run">Open</span></div>`;
    }
  }
  return '';
}

function sheetHTML(kind) {
  const bar = `<div class="xbar">${I('shield')}<span>xbin</span><span>approval</span></div>`;
  const foot = (allow) => `<div class="foot"><span class="b">Deny</span><span class="b">Ask for changes…</span><span class="b primary" data-k="allow">${allow}</span></div>`;
  if (kind === 'create') {
    return `${bar}<div class="in"><h4>Your agent wants to create a tile</h4><dl>
      <dt>Template</dt><dd class="mono">(the default)</dd><dt>Name and place</dt><dd class="mono">apps/new-users</dd><dt>Owner</dt><dd>you</dd></dl></div>${foot('Create the tile')}`;
  }
  return `${bar}<div class="in"><h4>Start a tile agent in <b>new-users</b>?</h4><dl>
    <dt>Coding agent</dt><dd><span class="pick">Claude Code</span></dd><dt>Mode</dt><dd><span class="pick">acts without asking</span></dd>
    <dt>What it will be told</dt><dd class="brief">Chart new users per week, by owner, from the CRM.</dd></dl></div>${foot('Start')}`;
}

// ---- where the tiles sit (% of the tile area), per layout ----
// (Open tile ▸ on a Canvas opens the tile where the background was right-clicked: .s-bg)
const BOXES = {
  tiled: (on) => (on.length < 2 ? { crm: [0, 0, 100, 100], mgr: [0, 0, 100, 100] } : { crm: [0, 0, 50, 100], mgr: [50, 0, 50, 100] }),
  canvas: (on, narrow) => (narrow ? { crm: [0, 0, 62, 98], mgr: [64, 42, 35, 56] } : { crm: [0, 0, 58, 68], mgr: [60, 50, 38, 48] }),
};

// the parts a callout can name, and its words
const CALLOUTS = {
  switch: { k: 'switch', label: 'tiles on this screen', at: 'inright' },
};

export class Stage {
  constructor(host) {
    host.innerHTML = stageHTML();
    this.el = host.querySelector('.stage');
    this.S = null;
    this.phone = false;
    this.narrow = false;
    this._items = new Map();
    this._parts = PARTS.map((p) => this.el.querySelector(`[data-part="${p}"]`));
  }

  k(key) { return this.el.querySelector(`[data-k="${key}"]`); }

  // point(key, at) → {x, y} in the stage's px: where the pointer goes for that part (its centre, or a spot in it)
  point(key, at = 'c') {
    const r0 = this.el.getBoundingClientRect();
    const el = this.k(key);
    if (!el) return { x: r0.width / 2, y: r0.height / 2 };
    const r = el.getBoundingClientRect();
    const x = at === 'l' ? r.left + Math.min(28, r.width / 3) : r.left + r.width / 2;
    return { x: Math.round(x - r0.left), y: Math.round(r.top + r.height / 2 - r0.top) };
  }

  setPhone(v) { this.phone = !!v; this.el.classList.toggle('phone', this.phone); }
  setNarrow(v) { this.narrow = !!v; this.el.classList.toggle('narrow', this.narrow); }

  // render(S, instant): show state S; with instant, no transition (a still, a jump)
  render(S, instant = false) {
    const el = this.el, prev = this.S || {};
    if (instant) el.classList.add('instant');
    this.S = S;
    const c = el.classList;
    c.toggle('dock', !!S.dock); c.toggle('drawer', !!S.drawer); c.toggle('sheeted', !!S.sheet);
    c.toggle('canvas', S.layout === 'canvas'); c.toggle('menued', !!S.menu); c.toggle('wined', !!S.win);
    c.toggle('empty', !S.tiles.length);
    this.k('chip').classList.toggle('on', !!S.chip);
    for (const t of el.querySelectorAll('.s-tab .mode')) t.style.display = S.layout === 'canvas' ? 'none' : '';
    el.querySelector('.s-row.mine').classList.toggle('on', !!S.mine);
    el.querySelector('.s-sec.mine').classList.toggle('on', !!S.mine);
    for (const n of ['crm', 'mgr']) this.k(`row-${n === 'crm' ? 'crm' : 'manager'}`)?.classList.toggle('open', S.tiles.includes(n));
    this._tiles(S);
    this._page(S);
    // the dock: count, conversation, composer, sheet
    const wait = el.querySelector('.s-wait');
    wait.classList.toggle('on', S.wait > 0);
    el.querySelector('.s-empty').style.display = S.convo.length ? 'none' : '';
    this._convo(S.convo);
    el.querySelector('.s-comp .typed').textContent = S.comp || '';
    this.k('composer').classList.toggle('typing', !!S.comp || !!S.focus);
    const sheet = this.k('sheet');
    if (S.sheet && S.sheet !== prev.sheet) sheet.innerHTML = sheetHTML(S.sheet);
    // the tile's window: its session's steps so far
    el.querySelectorAll('.s-wrows .r').forEach((r, i) => r.classList.toggle('on', i < (S.rows || 0)));
    // the phone's tile switcher
    for (const sw of el.querySelectorAll('[data-sw]')) {
      sw.style.display = S.tiles.includes(sw.dataset.sw) ? '' : 'none';
      sw.classList.toggle('on', sw.dataset.sw === S.front);
    }
    this._menu(S.menu, prev.menu);
    this._callouts(S.callouts || []);
    if (instant) { void el.offsetWidth; el.classList.remove('instant'); }
  }

  // the new tile's page: its first S.page parts in place, the note, the tab shown, the Configure form
  _page(S) {
    const n = S.page || 0;
    this._parts.forEach((p, i) => p.classList.toggle('in', i < n));
    const pg = this.k('pg');
    pg.classList.toggle('cfg', S.pane === 'cfg');
    pg.classList.toggle('noted', !!S.note);
    this.k('tab-dash').classList.toggle('on', S.pane !== 'cfg');
    this.k('tab-cfg').classList.toggle('on', S.pane === 'cfg');
    this.k('cfg-addr').querySelector('.v').textContent = S.addr || '';
    this.k('cfg-key').querySelector('.v').textContent = '•'.repeat(S.key || 0);
    this.k('cfg-addr').classList.toggle('on', S.fld === 'addr');
    this.k('cfg-key').classList.toggle('on', S.fld === 'key');
    this.k('cfg-ok').classList.toggle('on', !!S.linked);
  }

  _tiles(S) {
    const boxes = (BOXES[S.layout] || BOXES.tiled)(S.tiles, this.narrow);
    for (const t of this.el.querySelectorAll('.s-tile')) {
      const id = t.dataset.t, on = S.tiles.includes(id);
      const front = this.phone ? id === S.front : true;
      const b = this.phone ? [0, 0, 100, 100] : boxes[id] || [0, 0, 100, 100];
      const box = { left: b[0] + '%', top: b[1] + '%', width: b[2] + '%', height: b[3] + '%' };
      // a tile that comes onto the screen appears where it lands (it fades in there; the others make room)
      if (on && t.classList.contains('off')) { t.style.transition = 'none'; Object.assign(t.style, box); void t.offsetWidth; t.style.transition = ''; }
      else if (on || !t.style.left) Object.assign(t.style, box);
      t.classList.toggle('off', !on || !front);
    }
  }

  _convo(items) {
    const box = this.el.querySelector('.s-items');
    const seen = new Set();
    for (const it of items) {
      seen.add(it.id);
      const sig = JSON.stringify(it);
      const had = this._items.get(it.id);
      if (had && had.sig === sig) continue;
      const tmp = document.createElement('div');
      tmp.innerHTML = itemHTML(it);
      const node = tmp.firstElementChild;
      if (had) had.node.replaceWith(node); else { node.classList.add('new'); box.appendChild(node); requestAnimationFrame(() => node.classList.remove('new')); }
      this._items.set(it.id, { sig, node });
    }
    for (const [id, v] of this._items) if (!seen.has(id)) { v.node.remove(); this._items.delete(id); }
  }

  _menu(m, prev) {
    const menu = this.k('menu'), sub = this.k('sub');
    if (!m) { menu.classList.remove('on'); sub.classList.remove('on'); return; }
    const small = this.phone ? 2 : this.el.clientHeight < 400 ? 2 : this.el.clientHeight < 520 ? 1 : 0;
    if (!prev || prev.kind !== m.kind || this._small !== small) {
      menu.innerHTML = menuHTML(MENUS[m.kind], { small, phone: this.phone, title: TITLES[m.kind] });
      this._small = small;
    }
    menu.dataset.kind = m.kind;
    menu.classList.add('on');
    for (const x of menu.querySelectorAll('[data-k]')) x.classList.toggle('hot', x.dataset.k === m.hot);
    if (!this.phone) this._place(menu, this.point(m.at, m.kind === 'tab' ? 'c' : 'l'), m.kind === 'tab' ? 4 : 2);
    if (m.sub && !this.phone) {
      if (!sub.innerHTML || sub.dataset.for !== m.sub) { sub.innerHTML = menuHTML(OPEN_SUB, { small: 0 }); sub.dataset.for = m.sub; }
      sub.classList.add('on');
      for (const x of sub.querySelectorAll('[data-k]')) x.classList.toggle('hot', x.dataset.k === m.subHot);
      const row = menu.querySelector(`[data-k="${m.subOf}"]`);
      const r0 = this.el.getBoundingClientRect(), rr = row.getBoundingClientRect(), mr = menu.getBoundingClientRect();
      const w = sub.offsetWidth, h = sub.offsetHeight;
      let x = mr.right - r0.left - 2, y = rr.top - r0.top - 5;
      if (x + w > r0.width - 4) x = Math.max(4, mr.left - r0.left - w + 2);
      y = Math.max(4, Math.min(y, r0.height - h - 4));
      Object.assign(sub.style, { left: x + 'px', top: y + 'px' });
    } else sub.classList.remove('on');
  }

  // a menu at a point, kept inside the stage (flipped up or left when it would leave it)
  _place(menu, p, dy) {
    const W = this.el.clientWidth, H = this.el.clientHeight, w = menu.offsetWidth, h = menu.offsetHeight;
    let x = p.x + 2, y = p.y + dy;
    if (x + w > W - 4) x = Math.max(4, p.x - w - 2);
    if (y + h > H - 4) y = Math.max(4, H - h - 4);
    Object.assign(menu.style, { left: x + 'px', top: y + 'px' });
  }

  _callouts(list) {
    const box = this.el.querySelector('.s-cos');
    const want = list.map((n) => CALLOUTS[n]).filter(Boolean);
    const key = want.map((c) => c.k).join(',') + (this.phone ? 'p' : 'd') + this.el.clientWidth;
    if (box.dataset.key === key) return;
    box.dataset.key = key;
    const r0 = this.el.getBoundingClientRect();
    box.innerHTML = want.map((c) => {
      const el = this.k(c.k);
      if (!el) return '';
      const r = el.getBoundingClientRect();
      // drawn 2px inside its part, so an outline never meets the stage's edge or its neighbour's
      const x = r.left - r0.left + 2, y = r.top - r0.top + 2;
      return `<div class="s-co ${c.at}" style="left:${x}px;top:${y}px;width:${r.width - 4}px;height:${r.height - 4}px"><span>${c.label}</span></div>`;
    }).join('');
  }
}
