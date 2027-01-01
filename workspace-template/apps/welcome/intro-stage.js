/**
 * intro-stage.js — the tour's stage (D278): an abstract workspace, blocks
 * and lines in the theme's tokens, with the real names of the controls it
 * teaches. It knows how to draw one state of the tour (render) and where
 * each part of the drawing is (point), nothing about time: intro.js plays
 * the scenes.
 *
 * Every word drawn here is a control's real label, in the order the shell
 * shows it (workspace-template/shell/menus.js, shell-tabs.js, shell-agent.js;
 * the agent's chrome in /vendor/agent-chrome-words.js, a plan's review in
 * /vendor/agent-plan-words.js and bx-agent-changes.js, the agent's page's
 * words in builtin-templates/agent/ws/words.js). A line of a plan is a
 * picture on its review (the same elements, in the same order, as
 * /vendor/agent-plan-picture.js and agent-plan-draw.js make of it) and the
 * sentence xbind writes for it on its card (internal/broker/plan.go,
 * changeset.go, internal/server/planstart.go). A line of a long menu, or a
 * part of a plan's line, may be left out on a small stage, never moved.
 * What is not taught is a block, not a word. The exception is the example
 * tiles' own pages: they are invented (what a tile agent might build), so
 * they keep to a few words and are blocks and lines otherwise.
 *
 * Those pages build themselves part by part (PARTS, BOT: in the order code
 * would make them): every part has its box from the start and only fades
 * and scales in place, so nothing moves when one appears; the Configure
 * pane takes the same box as the dashboard. Where two tiles share the
 * screen, each page has a compact form that hides parts (container queries
 * on the tile's body), never squeezes them.
 *
 * Two drawings of the same states: the desktop's (top bar, sidebar, canvas,
 * the dock beside it, a plan's review as a dialog over it all) and a
 * phone's (the tab row under the top bar, one tile at a time, the dock as
 * the page, a plan's review as the whole screen, menus as bottom sheets,
 * the sidebar as a drawer) — `phone` picks one.
 */
import { iconSvg } from '/vendor/bx-icons.js';

const I = (name, size = 12) => iconSvg(name, { size });

// ---- the example: what a person types to their agent, and what it answers (its own words) ----
export const ASK = 'Make a tile that connects to our CRM and charts new users per week, by owner.';
export const ASK2 = 'Make a tile, wbr-bot, that sends our weekly business review as a PDF to Slack every Monday. Use the numbers in new-users and send through slack-bridge.';
const SAID = {
  a1: 'One plan for you to review once: create apps/new-users and start its tile agent, to connect it to the CRM and draw the chart. Nothing changes until you apply it.',
  a2: 'One plan: create apps/wbr-bot, start its tile agent, and bind its crm and slack slots ahead. xbin applies those bindings once the tile declares the slots.',
};
export const LAST = 'Connected to the CRM. The chart shows the last six weeks.';
export const NEEDS = 'Needs the CRM’s address and API key: the tile’s Configure tab';
export const BOT_LAST = 'Built the PDF and its Monday job, and declared the crm and slack slots.';
// what the person types into the tile's Configure tab (the key is only ever dots)
export const ADDR = 'https://crm.example.com';
export const KEYLEN = 16;

const NU = 'apps/new-users', WB = 'apps/wbr-bot', SB = 'apps/slack-bridge';

// ---- xbind's sentences: each line of a plan, as xbind writes it (never the agent) — the plan's card says them ----
// a new tile: internal/broker/plan.go (the template's title: builtin-templates/starter/xbin.json); a tile agent's
// start: internal/server/planstart.go; a binding: internal/broker/changeset.go
export const LINES = Object.freeze({
  create: (p) => `Create the tile ${p} from the template Starter (starter) — yours`,
  byHand: (p) => `xbin doesn't delete tiles: deleting ${p} is yours to do, from its tile menu (Delete…).`,
  start: (p) => `Start a tile agent in ${p} — Claude Code, in its mode "auto", which acts without asking`,
  bind: (c, s, to) => `Bind ${c}'s ${s} to ${to}`,
});

// ---- a binding line that waits for its OWN tile to declare the slot (D279), and its Change… (D280) ----
// The only strings of such a line the tour draws besides its picture: the review's mark for xbind's sentences about the
// wait (agent-plan-picture.js over internal/broker/plan_slotwait.go), its results (agent-result-words.js waitText,
// agent-plan-words.js waitingWords), PICK.change, and the agent page's card (ws/words.js planLines over the backend's
// wsWaitsFor) — the welcome pass checks each against them.
export const WAITING = Object.freeze({
  mark: (tile, slot) => `waits until ${tile} declares the slot ${slot}`,
  word: 'waiting', // its result word on the review's results
  text: (tile, slot) => `Applied once ${tile} declares the slot ${slot}`,
  results: (n) => `${n} lines wait: xbin applies them once the tile declares what you approved`,
  card: (tile, slot) => `waits for ${tile} to declare its ${slot} slot`, // its word on the plan's card in the conversation
  needs: [1, 2], // the lines it needs ("needs 1 2")
  rows: 1, // its row in Approvals while it waits, as a line that waits for a provider is today (agent-start-words.js batch)
  // the quiet control at the end of a binding line on the review: bind the slot to another tile instead (the person's
  // pick of a provider, D280; never pointed at in the tour)
  change: 'Change…',
});

// The plans: the agent's title, and each line — its kind, the tile it is about (a binding: its slot, and what that is
// bound to), xbind's sentence, the lines it needs, the agent's reason (said unchecked); a start line's brief
const startOf = (goal, done) => ({ goal, done });
export const PLANS = {
  p1: { title: 'New users tile', items: [
    { kind: 'tile.create', tile: NU, line: LINES.create(NU), byHand: LINES.byHand(NU), why: 'A tile of your own for the chart' },
    { kind: 'agent.start', tile: NU, line: LINES.start(NU), needs: [1], start: startOf('Chart new users per week, by owner, from the CRM', 'The last six weeks show'), why: 'Its own agent builds the page' },
  ] },
  p2: { title: 'Weekly review bot', items: [
    { kind: 'tile.create', tile: WB, line: LINES.create(WB), byHand: LINES.byHand(WB), why: 'A tile of your own for the report' },
    { kind: 'agent.start', tile: WB, line: LINES.start(WB), needs: [1], start: startOf('A weekly review PDF from new-users, sent through slack-bridge Mondays 09:00', 'Send now posts a test'), why: 'Its own agent builds the report and its job' },
    { kind: 'binding.set', tile: WB, slot: 'crm', to: NU, line: LINES.bind(WB, 'crm', NU), needs: WAITING.needs, why: 'The review’s numbers come from new-users' },
    { kind: 'binding.set', tile: WB, slot: 'slack', to: SB, line: LINES.bind(WB, 'slack', SB), needs: WAITING.needs, why: 'It sends through slack-bridge' },
  ] },
};
// a line as a picture (agent-plan-picture.js DRAW): its glyph, its verb, and its name in the contents (a binding's: its slot)
const PIC = { 'tile.create': ['plus', 'Create', 'new'], 'agent.start': ['agent', 'Start agent', 'agent'], 'binding.set': ['link', 'Bind', ''] };
// a plan of this many lines gets its contents listed at the top (agent-plan-picture.js CONTENTS_FROM)
const CONTENTS_FROM = 3;
// what a decided plan's card says of a line (ws/words.js planLines)
const lineWord = (it, r) => (r === 'applied' ? ['check', 'ok', 'applied'] : ['clock', 'warn', WAITING.card(WB, it.slot)]);
// …and of the review's results (agent-result-words.js RESULT): a line applied, or one that waits
const resultTag = (r) => (r === 'applied' ? ['ok', 'ok', 'applied'] : ['clock', 'warn', WAITING.word]);
// the results' heading (agent-chrome-words.js resultsWords: a line that waits is not one applied, nor one chosen)
const resultsTitle = (rs) => { const a = rs.filter((r) => r === 'applied').length; return `All ${a} change${a === 1 ? '' : 's'} applied`; };
// a plan's results as the review first shows them: what waits, waits
export const RESULTS = (id) => PLANS[id].items.map((it) => (it.slot ? 'waiting' : 'applied'));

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
// The second tile's page (wbr-bot), part by part: its heading, the schedule, a row per slot it declares, the PDF's
// frame, Send now; the PDF's own parts fill in when it is made (SHEET of them)
export const BOT = ['head', 'sched', 'crm', 'slack', 'pdf', 'send'];
export const SHEET = 7;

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
          <div class="chart" data-part="chart" data-k="pg-chart">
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

// the second tile's page: the schedule, a row per slot — "not bound", then bound to its provider —, Send now, what
// was sent, and the PDF it makes (a frame, then a page of lines and a small chart)
const slotHTML = (slot, to) => `<div class="bp-r bp-slot" data-bp="${slot}" data-k="bp-${slot}"><i class="fl"></i><span class="sl">${slot}</span>
    <span class="sw"><span class="no">not bound</span><span class="yes">${I('check')}<span>bound</span></span></span><span class="to">${to}</span></div>`;
const botHTML = () => `<div class="bp" data-k="bp">
    <div class="bp-h" data-bp="head"><b>Weekly review</b></div>
    <div class="bp-r bp-sched" data-bp="sched">${I('clock')}<span>Mondays 09:00</span><span class="next n1">Next run Monday 09:00</span></div>
    ${slotHTML('crm', 'new-users')}
    ${slotHTML('slack', 'slack-bridge')}
    <div class="bp-r bp-go" data-bp="send"><span class="btn" data-k="bp-send">Send now</span><span class="sent">${I('check')}<span>Sent to #weekly-review</span></span><span class="next n2">Next run Monday 09:00</span></div>
    <div class="bp-pdf" data-bp="pdf" data-k="bp-pdf"><div class="sheet"><span class="blank">${I('file', 16)}</span>
      <i class="sh-t" data-sh="0"></i><i class="ln w0" data-sh="1"></i><i class="ln w2" data-sh="2"></i>
      <div class="sh-ch" data-sh="3">${[38, 52, 46, 70, 62, 88].map((h) => `<i style="height:${h}%"></i>`).join('')}</div>
      <i class="ln w1" data-sh="4"></i><i class="ln w3" data-sh="5"></i><i class="ln w0" data-sh="6"></i></div></div>
  </div>`;

// the sidebar: what the person owns (mine) — slack-bridge from the start, the new tiles as they are made — and the workspace's
const MINE = [['crm', 'new-users'], ['slack', 'slack-bridge'], ['wbr', 'wbr-bot']];

function stageHTML() {
  return `<div class="stage" aria-hidden="true">
  <div class="s-top" data-k="top">
    <span class="s-ham" data-k="ham">${I('menu')}</span>
    <span class="s-brand"></span>
    <span class="s-tabs"><span class="s-tab on" data-k="tab"><span class="mode">${I('tiling')}</span><span>Home</span></span></span>
    <span class="sp"></span>
    <span class="s-chips" data-k="chips"><span class="s-chip agent" data-k="chip">${I('agent')}<span class="lbl">Workspace</span><i class="cnt"></i></span>
    <span class="s-chip blank"></span></span>
  </div>
  <div class="s-tabrow"><span class="s-tab on" data-k="tab-p"><span class="mode">${I('tiling')}</span><span>Home</span></span></div>
  <div class="s-body" data-k="body">
    <div class="s-side" data-k="side">
      <div class="s-filter"></div>
      <div class="s-sec">mine</div>${MINE.map(([id, n]) => `<div class="s-row mine" data-row="${id}" data-k="row-${id}"><i class="fl"></i>${n}</div>`).join('')}
      <div class="s-sec">workspace</div>
      ${['admin', 'apidocs', 'manager', 'organisations', 'welcome'].map((n) => `<div class="s-row" data-k="row-${n}">${n}</div>`).join('')}
    </div>
    <div class="s-main" data-k="main">
      <svg class="s-dots" aria-hidden="true"><defs><pattern id="s-dot" width="24" height="24" patternUnits="userSpaceOnUse">
        <path d="M12 9.5v5M9.5 12h5" stroke="currentColor" stroke-width="1"/></pattern></defs><rect width="100%" height="100%" fill="url(#s-dot)"/></svg>
      <div class="s-switch" data-k="switch">
        <span data-sw="crm" data-k="sw-crm">new-users</span><span data-sw="wbr" data-k="sw-wbr">wbr-bot</span><span data-sw="mgr" data-k="sw-mgr">manager</span>
      </div>
      <div class="s-tiles" data-k="tiles">
        ${tileHTML('crm', 'new-users', NU, pageHTML())}
        ${tileHTML('wbr', 'wbr-bot', WB, botHTML())}
        ${tileHTML('mgr', 'manager', 'tiles/manager', `<div class="mg"><div class="mg-tabs"><i></i><i></i><i></i><i></i></div>${lines(1, 'f')}${lines(1, 'f')}${lines(1, 'f')}<i class="mg-btn"></i></div>`)}
      </div>
      <i class="s-bg" data-k="bg"></i>
      <div class="s-win" data-k="win">
        <div class="s-wh"><b>new-users</b><span class="path">${NU}</span><span class="sp"></span><span class="g" data-k="win-x">${I('xmark')}</span></div>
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
      <div class="s-dh">${I('agent')}<b>Main</b><span class="sp"></span><span class="s-wait">${I('shield')}Approvals<i class="n"></i></span></div>
      <div class="s-convo"><div class="s-empty"><b class="hd">Ask for an outcome</b>
        ${lines(2)}</div>
        <div class="s-items"></div></div>
      <div class="s-comp" data-k="composer"><span class="tx"><span class="typed"></span><i class="caret"></i></span><span class="ph">Ask for an outcome…</span><span class="send" data-k="send">${I('send')}</span></div>
    </div></div>
  </div>
  <div class="s-fx"></div>
  <div class="s-plan" data-k="plan"></div>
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
  { grid: [['terminal', 'Terminal'], ['list', 'Logs'], ['code', 'Source'], ['diff', 'Proposals']] },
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
// Open tile ▸ (menus.js openTileItems): the find box, then every tile by name — those on this screen quiet, "open"
const OPEN_SUB = [
  { input: 'Find a tile…' },
  { label: 'admin', mono: 1 }, { label: 'apidocs', mono: 1 }, { label: 'manager', mono: 1, key: 's-manager' },
  { label: 'new-users', mono: 1, hint: 'open', off: 1 }, { label: 'organisations', mono: 1 }, { label: 'slack-bridge', mono: 1 },
  { label: 'wbr-bot', mono: 1, hint: 'open', off: 1 }, { label: 'welcome', mono: 1 },
];
const MENUS = { tile: TILE_MENU, tab: TAB_MENU, canvas: CANVAS_MENU };
const TITLES = { tile: 'wbr-bot', tab: 'Home', canvas: 'Home' }; // a phone's sheet names what it is about

const slug = (s) => 'm-' + s.toLowerCase().replace(/[^a-z]+/g, '-').replace(/-+$/, '');

function menuHTML(items, { small, phone, title }) {
  const out = phone && title ? [`<div class="mt"><b>${title}</b><span class="g">${I('xmark')}</span></div>`] : [];
  let lastSep = true;
  for (const it of items) {
    if (it.minor && (small >= it.minor)) continue;
    if (it.sep) { if (!lastSep) out.push('<i class="msep"></i>'); lastSep = true; continue; }
    lastSep = false;
    if (it.header) { out.push(`<div class="mh">${it.header}</div>`); continue; }
    if (it.grid) { out.push(`<div class="mgrid">${it.grid.map(([g, l]) => `<span class="mq" data-k="m-${l.toLowerCase()}">${I(g, 14)}<span>${l}</span></span>`).join('')}</div>`); continue; }
    if (it.input) { out.push(`<div class="minput">${it.input}</div>`); continue; }
    out.push(`<div class="mi${it.off ? ' off' : ''}${it.mono ? ' mono' : ''}" data-k="${it.key || slug(it.label)}">
      <span class="ck">${it.checked ? I('check') : ''}</span>${it.icon ? I(it.icon) : ''}<span class="ml">${it.label}</span>
      ${it.hint ? `<span class="mhint">${it.hint}</span>` : ''}${it.sub ? `<span class="mch">${I('chevron-right')}</span>` : ''}</div>`);
  }
  return out.join('');
}

// ---- the agent's conversation: what the person and the agent said, a plan's card, a tile agent's card ----
// (ws/cards.js: a plan that waits is the quiet marker line "Waiting for your approval", Show it, and its title (D302); a decided one
// says how many of its changes were applied, lists each line with its outcome, and Open)
function itemHTML(it) {
  switch (it.kind) {
    case 'user': return `<div class="it user"><p>${it.id === 'u2' ? ASK2 : ASK}</p></div>`;
    case 'agent': return `<div class="it said"><p>${SAID[it.id]}</p></div>`;
    case 'plan': {
      const p = PLANS[it.plan];
      if (!it.res) {
        return `<div class="it card plan waits" data-plan="${it.plan}"><div class="mkr" data-k="rev-${it.plan}">${I('shield')}<span>Waiting for your approval</span><span class="mu">Show it</span></div>
          <div class="parts"><i class="ln w3"></i><i class="ln w1"></i></div><div class="what">${p.title}</div></div>`;
      }
      return `<div class="it card plan" data-plan="${it.plan}"><div class="ch">${I('shield')}<b>${it.head}</b><i class="ln tm"></i></div><div class="what">${p.title}</div>
        <ol class="pl-lines">${p.items.map((l, i) => { const [g, tone, word] = lineWord(l, it.res[i]); return `<li data-r="${it.res[i]}"><span class="lt">${l.line}</span> <span class="lst ${tone}">${I(g)}<span>${word}</span></span></li>`; }).join('')}</ol>
        <span class="btn" data-k="open-${it.plan}">Open</span></div>`;
    }
    case 'run': {
      const [g, word, tone] = it.status === 'finished' ? ['check', 'finished', 'ok'] : it.status === 'starting' ? ['clock', 'starting', ''] : ['clock', `working ${it.time}`, ''];
      const bot = it.id === 't2';
      return `<div class="it card run"><div class="ch ${tone}">${I(g)}<b class="word">${word}</b></div>
        <div class="who"><b>Claude Code</b><span>${bot ? 'wbr-bot' : 'new-users'}</span></div>
        <div class="last">${it.status === 'finished' ? (bot ? BOT_LAST : LAST) : it.last || ''}</div><span class="btn" data-k="${bot ? 'open-run2' : 'open-run'}">Open</span></div>`;
    }
  }
  return '';
}

// ---- a plan's review: xbin's own dialog over the workspace (bx-agent-changes.js) ----
// Its words: agent-plan-words.js (planWords, closingWords), agent-plan-picture.js (picture, contents), agent-plan-draw.js
// (the line, its marks, the contents), agent-chrome-words.js (resultsWords, sessionRows), agent-decide-words.js (Ask for
// changes…). The review and its results share one box (the larger of the two); `data-m` marks what a small stage leaves
// out, level by level, until it fits (fitPlan): first the agent's title and what is only blocks here, last what a line
// waits for and the contents.
const LEVELS = 8;
const startRows = (st) => `<dl class="pl-rows"><dt>Mode</dt><dd><span class="tg">acts without asking</span><span class="mono mu">auto</span></dd>
    <dt>Coding agent</dt><dd>Claude Code</dd>
    <dt data-m="2">Network</dt><dd data-m="2"><i class="ln w3"></i></dd>
    <dt data-m="5">What it will be told</dt><dd data-m="5"><i class="ln w2 by" data-m="2"></i><div class="brief"><i class="ln w1" data-m="2"></i><span>Goal: ${st.goal}</span><span>Done when: ${st.done}</span><i class="ln w3" data-m="2"></i></div>
      <span class="mu sm" data-m="2">sent exactly like this</span></dd></dl>`;
// one element of a line (agent-plan-draw.js el): a glyph and a name; a tile's folder is quieter than its name
const nameHTML = (path) => { const i = path.lastIndexOf('/') + 1; return `<span class="nm">${i ? `<span class="dir">${path.slice(0, i)}</span>` : ''}<b>${path.slice(i)}</b></span>`; };
const elHTML = (icon, name) => `<span class="el">${I(icon)}${nameHTML(name)}</span>`;
// the line itself: the verb, the tile, its slot, where it comes from or what it is joined to; at its end what stands
// there — Change… on the review of a binding, the outcome on the results
function pictureHTML(it, end, key) {
  const [icon, verb] = PIC[it.kind];
  return `<div class="pic"><span class="vb"${key ? ` data-k="${key}"` : ''}>${I(icon)}<span>${verb}</span></span>${elHTML('window', it.tile)}
      ${it.slot ? `<span class="slot">${it.slot}</span>` : ''}${it.kind === 'tile.create' ? `<span class="join"><span class="w">from</span>${elHTML('copy', 'Starter')}</span>` : ''}
      ${it.to ? `<span class="join"><span class="w">${I('arrow-right')}</span>${elHTML('window', it.to)}</span>` : ''}${end}</div>`;
}
// what comes with it on the review: whose the new tile is, what the line waits for, the lines it needs
function marksHTML(it) {
  const mk = (m, icon, text, more = '') => `<span class="mk" data-m="${m}">${I(icon)}<span>${text}</span>${more}</span>`;
  const ms = [it.kind === 'tile.create' ? mk(6, 'person', 'yours') : '', it.slot ? mk(7, 'clock', WAITING.mark(WB, it.slot)) : '',
    it.needs ? mk(6, 'link', 'needs', it.needs.map((n) => `<span class="ref">${n}</span>`).join('')) : ''].join('');
  return ms ? `<div class="marks">${ms}</div>` : '';
}
// the plan by tile, a button for each line (agent-plan-picture.js contents): the lines of one tile, one row
function contentsHTML(items) {
  const rows = new Map();
  for (const [i, it] of items.entries()) rows.set(it.tile, [...(rows.get(it.tile) || []), [i + 1, PIC[it.kind][0], PIC[it.kind][2] || it.slot]]);
  return `<div class="toc" data-m="8">${[...rows].map(([tile, steps]) => `<span class="who">${I('window')}${nameHTML(tile)}</span>
    <span class="sts">${steps.map(([n, icon, label]) => `<span class="st on"><span class="no">${n}</span>${I(icon)}<span>${label}</span></span>`).join('')}</span>`).join('')}</div>`;
}
// a line of the review; on the results, only what it is, what came of it and how to undo it by hand
function planItemHTML(it, n, res) {
  const li = (tick, body) => `<li class="pl-it" data-n="${n}" data-kind="${it.kind}">${tick}<span class="n">${n}</span><div class="ix">${body}</div></li>`;
  if (res) {
    const [icon, tone, word] = resultTag(res[n - 1]);
    return li('', `<div class="head">${pictureHTML(it, `<span class="res ${tone}">${I(icon)}<span>${word}</span></span>`)}</div>
      ${it.slot ? `<div class="sm mu rt" data-m="4">${WAITING.text(WB, it.slot)}</div>` : ''}${it.byHand ? `<div class="sm mu bh" data-m="2">${it.byHand}</div>` : ''}`);
  }
  return li(`<span class="tick on">${I('check', 10)}</span>`, `<div class="head">${pictureHTML(it, it.slot ? `<span class="pb q">${WAITING.change}</span>` : '', `plan-l${n}`)}${marksHTML(it)}</div>
      ${it.start ? `${startRows(it.start)}<ul class="facts" data-m="2"><li><i class="ln w0"></i></li></ul>` : ''}
      <div class="why sm" data-m="3"><span>Agent’s reason, unchecked:</span> <span class="qt">${it.why}</span></div>`);
}
function planHTML(id) {
  const p = PLANS[id], n = p.items.length, res = RESULTS(id), waits = res.filter((r) => r === 'waiting').length;
  return `<div class="pl-scrim"></div><div class="pl-dlg" data-k="plan-dlg">
    <div class="pl-bar">${I('shield')}<span>xbin: plan</span><span class="sp"></span><span class="x" data-k="plan-x">${I('xmark')}</span></div>
    <div class="pl-views">
      <div class="pl-in pl-rev"><div class="hd"><h4>Your agent proposes ${n} changes</h4><span class="mu" data-m="4">Nothing is applied yet</span></div>
        <div class="quote" data-m="1"><span class="ql">The agent's title, not checked by xbin</span><span class="qt">${p.title}</span></div>
        ${n >= CONTENTS_FROM ? contentsHTML(p.items) : ''}
        <ul class="pl-items">${p.items.map((it, i) => planItemHTML(it, i + 1, null)).join('')}</ul></div>
      <div class="pl-in pl-res"><h4>${resultsTitle(res)}</h4>
        ${waits ? `<p class="mu" data-m="8">${WAITING.results(waits)}</p>` : ''}
        <ul class="pl-items">${p.items.map((it, i) => planItemHTML(it, i + 1, res)).join('')}</ul></div>
    </div>
    <div class="pl-feet">
      <div class="pl-foot pl-frev"><span class="fw">${n} of ${n} ticked</span><span class="pb">Reject all</span><span class="pb">Ask for changes…</span><span class="pb primary" data-k="plan-apply">Apply ${n} changes…</span></div>
      <div class="pl-foot pl-fres"><span class="fw">Applied</span></div>
    </div></div>`;
}

// ---- where the tiles sit (% of the tile area), per layout ----
// Tiled (shell/tiling.js insert): the first tile fills the screen; each next one splits the space of the tile in
// focus — the one opened last — in two along its longer side, half each, the new tile second (right of it, or
// under it). The tour opens tiles on a Tiled screen with the dock open, and that pane is taller than wide at every
// stage width (intro.css: 17 + 34 cqw of sidebar and dock, or a 12 px rail and 46 cqw): the second tile goes under
// the first, and a third would split the second's space side by side.
function tiledBoxes(order, w, h) {
  const out = {};
  order.forEach((id, i) => {
    if (!i) { out[id] = [0, 0, w, h]; return; }
    const prev = order[i - 1], [x, y, bw, bh] = out[prev];
    if (bw >= bh) { out[prev] = [x, y, bw / 2, bh]; out[id] = [x + bw / 2, y, bw / 2, bh]; } else { out[prev] = [x, y, bw, bh / 2]; out[id] = [x, y + bh / 2, bw, bh / 2]; }
  });
  for (const k of Object.keys(out)) out[k] = [out[k][0] / w * 100, out[k][1] / h * 100, out[k][2] / w * 100, out[k][3] / h * 100];
  return out;
}
// Canvas: the cards where they were placed; Open tile ▸ opens one where the background was right-clicked (.s-bg)
const CANVAS = { wide: { crm: [0, 0, 47, 64], wbr: [49, 0, 51, 56], mgr: [60, 58, 39, 41] }, narrow: { crm: [0, 0, 50, 62], wbr: [52, 0, 48, 58], mgr: [56, 61, 43, 38] } };

// the parts a callout can name, and its words
const CALLOUTS = {
  switch: { k: 'switch', label: 'tiles on this screen', at: 'above' },
};

export class Stage {
  constructor(host) {
    host.innerHTML = stageHTML();
    this.el = host.querySelector('.stage');
    this.S = null;
    this.phone = false;
    this.narrow = false;
    this._items = new Map();
    this._parts = PARTS.map((p) => this.el.querySelector(`.pg [data-part="${p}"]`));
    this._bot = BOT.map((p) => this.el.querySelector(`.bp [data-bp="${p}"]`));
    this._sheet = [...this.el.querySelectorAll('.bp [data-sh]')];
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

  setPhone(v) { this.phone = !!v; this.el.classList.toggle('phone', this.phone); this._planW = 0; }
  setNarrow(v) { this.narrow = !!v; this.el.classList.toggle('narrow', this.narrow); this._planW = 0; }

  // render(S, instant): show state S; with instant, no transition (a still, a jump)
  render(S, instant = false) {
    const el = this.el, prev = this.S || {};
    if (instant) el.classList.add('instant');
    this.S = S;
    const c = el.classList;
    c.toggle('dock', !!S.dock); c.toggle('drawer', !!S.drawer); c.toggle('planned', !!S.plan);
    c.toggle('canvas', S.layout === 'canvas'); c.toggle('menued', !!S.menu); c.toggle('wined', !!S.win);
    c.toggle('empty', !S.tiles.length);
    this.k('chip').classList.toggle('on', !!S.chip);
    for (const t of el.querySelectorAll('.s-tab .mode')) t.style.display = S.layout === 'canvas' ? 'none' : '';
    for (const r of el.querySelectorAll('.s-row[data-row]')) r.classList.toggle('made', r.dataset.row === 'slack' || S.made.includes(r.dataset.row));
    for (const [n, k] of [['crm', 'row-crm'], ['wbr', 'row-wbr'], ['mgr', 'row-manager']]) this.k(k)?.classList.toggle('open', S.tiles.includes(n));
    this._tiles(S, prev);
    this._page(S);
    this._botPage(S);
    // the dock's count: what waits for the person — a plan to review, a line that waits (agent-start-words.js batch);
    // the chip's: the plans to review (agent-chrome-words.js needCount)
    const plans = S.convo.filter((it) => it.kind === 'plan'), open = plans.filter((it) => !it.res).length;
    const waiting = open + plans.reduce((n, it) => n + (it.res || []).filter((r) => r === 'waiting').length * WAITING.rows, 0);
    el.querySelector('.s-wait').classList.toggle('on', waiting > 0);
    el.querySelector('.s-wait .n').textContent = waiting || '';
    this.k('chip').classList.toggle('counts', open > 0);
    this.k('chip').querySelector('.cnt').textContent = open || '';
    el.querySelector('.s-empty').style.display = S.convo.length ? 'none' : '';
    this._convo(S.convo, instant);
    el.querySelector('.s-comp .typed').textContent = S.comp || '';
    this.k('composer').classList.toggle('typing', !!S.comp || !!S.focus);
    this._plan(S.plan, prev.plan);
    // the tile's window: its session's steps so far
    el.querySelectorAll('.s-wrows .r').forEach((r, i) => r.classList.toggle('on', i < (S.rows || 0)));
    // the phone's tile switcher
    for (const sw of el.querySelectorAll('[data-sw]')) {
      sw.style.display = S.tiles.includes(sw.dataset.sw) ? '' : 'none';
      sw.classList.toggle('on', sw.dataset.sw === S.front);
    }
    this._menu(S.menu, prev.menu);
    this._callouts(S.callouts || []);
    if (instant) this._landed();
  }

  // instantly(fn): what fn draws, at once (a still, a jump) — see _landed
  instantly(fn) {
    this.el.classList.add('instant');
    try { fn(); } finally { this._landed(); }
  }

  // The end of an instant render: .instant took the stage's transitions and animations off while it drew; taking it
  // away starts those animations again from their start (a made row coming in, a menu popping) — so each one that
  // ends is put at its end, and the frame shows where they land. Under reduced motion every still did that: the row
  // slid in again on each Next from the fourth.
  _landed() {
    const el = this.el;
    void el.offsetWidth;
    el.classList.remove('instant');
    for (const a of el.getAnimations({ subtree: true })) if (a.animationName && a.effect?.getComputedTiming().endTime !== Infinity) a.finish();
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

  // the second tile's page: its first S.bot parts, its slots bound (S.bound of them, in order), the PDF's first
  // S.sheet parts, and what was sent
  _botPage(S) {
    const n = S.bot || 0;
    this._bot.forEach((p, i) => p.classList.toggle('in', i < n));
    ['crm', 'slack'].forEach((s, i) => this.k(`bp-${s}`).classList.toggle('bound', i < (S.bound || 0)));
    this.k('bp-send').classList.toggle('live', (S.bound || 0) >= 2);
    this._sheet.forEach((p, i) => p.classList.toggle('in', i < (S.sheet || 0)));
    this.k('bp-pdf').classList.toggle('made', (S.sheet || 0) > 0);
    this.k('bp').classList.toggle('sent', !!S.sent);
  }

  _tiles(S, prev) {
    const W = this.el.clientWidth, H = this.el.clientHeight;
    // the pane with the dock open (intro.css): the stage less the sidebar (or its rail) and the dock, the top bar, the gutters
    const pw = this.narrow ? W - 12 - 0.46 * W - 12 : W * (1 - 0.17 - 0.34) - 12, ph = H - 28 - 12;
    const boxes = S.layout === 'canvas' ? CANVAS[this.narrow ? 'narrow' : 'wide'] : tiledBoxes(S.tiles, pw, ph);
    // a Tiled screen lays its tiles out again at once when one joins (no tile grows or shrinks on the way); a layout's
    // change moves them as before
    const relaid = S.layout === 'tiled' && prev.tiles && prev.tiles.length !== S.tiles.length;
    for (const t of this.el.querySelectorAll('.s-tile')) {
      const id = t.dataset.t, on = S.tiles.includes(id);
      const front = this.phone ? id === S.front : true;
      const b = this.phone ? [0, 0, 100, 100] : boxes[id] || [0, 0, 100, 100];
      const box = { left: b[0] + '%', top: b[1] + '%', width: b[2] + '%', height: b[3] + '%' };
      // a tile that comes onto the screen appears where it lands (it fades in there; the others make room)
      if ((on && t.classList.contains('off')) || (relaid && on)) { t.style.transition = 'none'; Object.assign(t.style, box); void t.offsetWidth; t.style.transition = ''; }
      else if (on || !t.style.left) Object.assign(t.style, box);
      t.classList.toggle('off', !on || !front);
    }
  }

  // (instant: a still or a jump — a new item is there, it doesn't come in a frame later, after the instant render)
  _convo(items, instant = false) {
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
      if (had) had.node.replaceWith(node);
      else if (instant) box.appendChild(node);
      else { node.classList.add('new'); box.appendChild(node); requestAnimationFrame(() => node.classList.remove('new')); }
      this._items.set(it.id, { sig, node });
    }
    for (const [id, v] of this._items) if (!seen.has(id)) { v.node.remove(); this._items.delete(id); }
    if (instant) for (const v of this._items.values()) v.node.classList.remove('new'); // (one still coming in: in place)
  }

  // a plan's review: {id, view: 'review' | 'results'}, or none. It pops in over everything; it leaves at once
  _plan(p, prev) {
    const box = this.k('plan');
    if (p && (box.dataset.id !== p.id || this._planW !== this.el.clientWidth)) {
      box.innerHTML = planHTML(p.id);
      box.dataset.id = p.id;
      this._fitPlan();
    }
    box.classList.toggle('on', !!p);
    box.classList.toggle('res', !!p && p.view === 'results');
    if (!p) box.classList.remove('res');
  }

  // a face that came late: an open review is fitted again (its lines wrap otherwise)
  refit() { this._planW = 0; if (this.S?.plan) this._plan(this.S.plan, this.S.plan); }

  // a small stage leaves parts of the review out, level by level (data-m), until both its views fit the dialog; the
  // results then keep what still fits in the box that leaves (each view's level: data-fit)
  _fitPlan() {
    const box = this.k('plan'), views = box.querySelector('.pl-views'), rev = box.querySelector('.pl-rev'), res = box.querySelector('.pl-res');
    this._planW = this.el.clientWidth;
    const set = (el, lv) => { for (let i = 1; i <= LEVELS; i++) el.classList.toggle(`f${i}`, i <= lv); el.dataset.fit = String(lv); };
    const over = () => views.scrollHeight > views.clientHeight + 1;
    let lv = 0;
    set(rev, 0); set(res, 0);
    while (lv < LEVELS && over()) { lv++; set(rev, lv); set(res, lv); }
    // then each view takes back, most needed first, every part that still fits
    for (const el of [rev, res]) {
      for (let r = lv; r >= 1; r--) { el.classList.remove(`f${r}`); if (over()) el.classList.add(`f${r}`); }
      el.dataset.fit = Array.from({ length: LEVELS }, (_, i) => i + 1).filter((i) => el.classList.contains(`f${i}`)).join('');
    }
  }

  // a pulse: a dot that travels from one part to another over everything else (only transform and opacity)
  pulse(from, to, ms) {
    const a = this.point(from), b = this.point(to), fx = this.el.querySelector('.s-fx');
    const dot = document.createElement('i');
    dot.className = 's-pulse';
    fx.appendChild(dot);
    const T = (p, s) => `translate(${p.x - 5}px, ${p.y - 5}px) scale(${s})`;
    const an = dot.animate([{ transform: T(a, 0.6), opacity: 0 }, { transform: T(a, 1), opacity: 1, offset: 0.15 },
      { transform: T(b, 1), opacity: 1, offset: 0.85 }, { transform: T(b, 1.4), opacity: 0 }], { duration: ms, easing: 'cubic-bezier(0.45, 0, 0.2, 1)' });
    const gone = () => dot.remove();
    an.onfinish = gone; an.oncancel = gone;
  }

  // a part lights for a moment (its .fl overlay's opacity)
  flash(key, ms = 700) {
    const fl = this.k(key)?.querySelector('.fl');
    fl?.animate([{ opacity: 0 }, { opacity: 1, offset: 0.25 }, { opacity: 0 }], { duration: ms, easing: 'ease-out' });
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
    const [x, y] = this._spot(p, menu.offsetWidth, menu.offsetHeight, dy);
    Object.assign(menu.style, { left: x + 'px', top: y + 'px' });
  }
  _spot(p, w, h, dy) {
    const W = this.el.clientWidth, H = this.el.clientHeight;
    let x = p.x + 2, y = p.y + dy;
    if (x + w > W - 4) x = Math.max(4, p.x - w - 2);
    if (y + h > H - 4) y = Math.max(4, H - h - 4);
    return [x, y];
  }

  // ---- where the pointer's word may go (intro.js _tag): boxes in the stage's px, {l, t, r, b} ----
  // box(el, shown): an element's box; shown: as drawn — cut by what clips it (a closed dock, a tile's card, the
  // stage), and null when nothing of it shows (hidden, faded out, clipped away)
  box(el, shown = false) {
    if (!el) return null;
    const r0 = this.el.getBoundingClientRect(), r = el.getBoundingClientRect();
    let l = r.left, t = r.top, rr = r.right, b = r.bottom;
    if (shown) {
      const gone = (e) => { const cs = getComputedStyle(e); return cs.display === 'none' || cs.visibility === 'hidden' || +cs.opacity < 0.05; };
      if (gone(el)) return null;
      for (let a = el.parentElement; a && a !== this.el; a = a.parentElement) {
        if (gone(a)) return null;
        if (getComputedStyle(a).overflow !== 'visible') { const q = a.getBoundingClientRect(); l = Math.max(l, q.left); t = Math.max(t, q.top); rr = Math.min(rr, q.right); b = Math.min(b, q.bottom); }
      }
      l = Math.max(l, r0.left); t = Math.max(t, r0.top); rr = Math.min(rr, r0.right); b = Math.min(b, r0.bottom);
      if (rr - l < 1 || b - t < 1) return null;
    }
    return { l: l - r0.left, t: t - r0.top, r: rr - r0.left, b: b - r0.top };
  }
  // what is typed into, and its caret: the agent's message box and the Configure tab's fields, wherever they show
  typedBoxes() { return [...this.el.querySelectorAll('.s-comp, .fld')].map((e) => this.box(e, true)).filter(Boolean); }

  // clearOf(hint): the box a press keeps its word clear of besides its own part — what the click makes appear, or
  // what is about to be typed:
  //   'dock'               the dock as it opens (a phone's: the whole page under the bars)
  //   ['grow', text]       the message box once text is typed into it (it grows a line at a time)
  //   ['said', text]       the message box and, above it, where the message lands once it is sent
  //   ['menu', kind, at]   the menu a press opens (a phone's: its sheet), where Stage._menu will put it
  //   ['tile', id]         a tile that opens on a Canvas screen, where it lands
  //   'drawer', 'win'      a phone's sidebar drawer; the tile's window
  //   a part's key or a selector ('.pl-views'): that part, shown or not
  clearOf(hint) {
    const [name, a, b] = Array.isArray(hint) ? hint : [hint];
    const k = (key) => this.box(this.k(key));
    switch (name) {
      case 'dock': {
        const body = k('body');
        return this.phone ? body : { ...body, l: body.r - this.el.querySelector('.s-dk').offsetWidth };
      }
      case 'grow': return { ...this._grown(a), hard: true }; // (what will be typed: kept clear like what is)
      case 'said': { // (the box, back to its one line, and the message just above it: as tall as typed, a line more at most)
        const g = this._grown(a);
        return { l: g.l, r: g.r, t: g.b - 34 - Math.round((g.b - g.t + 4) * 1.4), b: g.b };
      }
      case 'menu': return this._menuBox(a, b);
      case 'tile': {
        const area = k('tiles'), c = CANVAS[this.narrow ? 'narrow' : 'wide'][a], w = area.r - area.l, h = area.b - area.t;
        return { l: area.l + c[0] / 100 * w, t: area.t + c[1] / 100 * h, r: area.l + (c[0] + c[2]) / 100 * w, b: area.t + (c[1] + c[3]) / 100 * h };
      }
      case 'drawer': {
        const side = this.k('side'), body = k('body');
        return { l: body.l + side.offsetLeft, t: body.t + side.offsetTop, r: body.l + side.offsetLeft + side.offsetWidth, b: body.t + side.offsetTop + side.offsetHeight };
      }
      default: return name.startsWith('.') ? this.box(this.el.querySelector(name)) : k(name);
    }
  }
  // the message box as it will be with text typed in (measured in place, put back before anything is painted)
  _grown(text) {
    const c = this.k('composer'), ty = c.querySelector('.typed'), had = ty.textContent, typing = c.classList.contains('typing');
    c.classList.add('typing'); ty.textContent = text;
    const g = this.box(c);
    ty.textContent = had; c.classList.toggle('typing', typing);
    return g;
  }
  // where a menu will open: its words laid out unseen for a moment, placed as _menu places it
  _menuBox(kind, at) {
    const m = document.createElement('div'), small = this.phone ? 2 : this.el.clientHeight < 400 ? 2 : this.el.clientHeight < 520 ? 1 : 0;
    m.className = 's-menu on';
    m.dataset.kind = kind;
    m.style.cssText = 'visibility:hidden;animation:none';
    m.innerHTML = menuHTML(MENUS[kind], { small, phone: this.phone, title: TITLES[kind] });
    this.el.appendChild(m);
    let out;
    if (this.phone) out = this.box(m); // (a phone's sheet: at the bottom, by CSS)
    else {
      const w = m.offsetWidth, h = m.offsetHeight, [x, y] = this._spot(this.point(at, kind === 'tab' ? 'c' : 'l'), w, h, kind === 'tab' ? 4 : 2);
      out = { l: x, t: y, r: x + w, b: y + h };
    }
    m.remove();
    return out;
  }

  // tagSpot(p, w, h, hard, soft): where a w × h word goes beside the pointer at p. Each side — below right, below
  // left, above right, above left, right, left, in that order of preference — is tried from the pointer and pushed
  // past whatever it would cover, along its own direction, until it is clear (or has gone too far from the pointer,
  // or out of the stage); the nearest clear spot wins, the order weighing in. Hard boxes (the part pressed, what is
  // typed and its caret, the pointer itself) are kept clear with a margin; soft ones (what the click makes appear)
  // may be grazed at their edges. Where no side is clear, the spot over the least of them.
  tagSpot(p, w, h, hard, soft = []) {
    const W = this.el.clientWidth, H = this.el.clientHeight, M = 4, G = 4, FAR = 120;
    const ptr = this.phone ? { l: p.x - 13, t: p.y - 13, r: p.x + 13, b: p.y + 13 } : { l: p.x, t: p.y, r: p.x + 15, b: p.y + 21 };
    const boxes = [...[...hard, ptr].map((x) => ({ l: x.l - 2, t: x.t - 2, r: x.r + 2, b: x.b + 2, hard: 1 })),
      ...soft.map((x) => ({ l: x.l + 6, t: x.t + 6, r: x.r - 6, b: x.b - 6 })).filter((x) => x.r > x.l && x.b > x.t)];
    const hit = (x, y) => boxes.find((q) => x < q.r && x + w > q.l && y < q.b && y + h > q.t);
    const inX = (x) => Math.max(M, Math.min(W - w - M, x)), inY = (y) => Math.max(M, Math.min(H - h - M, y));
    const sides = [[p.x + 18, p.y + 12, 0, 1], [p.x - w - 6, p.y + 14, 0, 1], [p.x + 8, p.y - h - 6, 0, -1], [p.x - w - 6, p.y - h - 6, 0, -1],
      [p.x + 20, p.y - h / 2, 1, 0], [p.x - w - 8, p.y - h / 2, -1, 0]];
    const far = (x, y) => Math.hypot(Math.max(x - p.x, p.x - (x + w), 0), Math.max(y - p.y, p.y - (y + h), 0));
    let best = null;
    const search = (hit) => sides.forEach(([x0, y0, ax, ay], order) => {
      let x = ay ? inX(x0) : x0, y = ax ? inY(y0) : y0;
      for (let n = 0; n < 12; n++) {
        if (x < M || y < M || x + w > W - M || y + h > H - M || far(x, y) > FAR) return; // not this side
        const q = hit(x, y);
        if (!q) {
          const score = far(x, y) + order * 12;
          if (!best || score < best.score) best = { x, y, score };
          return;
        }
        if (ay > 0) y = q.b + G; else if (ay < 0) y = q.t - h - G; else if (ax > 0) x = q.r + G; else x = q.l - w - G;
      }
    });
    search(hit);
    // nothing clear of both near the pointer: clear of the hard ones (what the click makes appear takes the word away
    // as it shows: the scene's untagOver)
    if (!best) search((x, y) => boxes.find((q) => q.hard && x < q.r && x + w > q.l && y < q.b && y + h > q.t));
    if (!best) { // nothing clear near the pointer at all: the side over the least, hard boxes ×10
      const over = (x, y) => boxes.reduce((s, q) => s + Math.max(0, Math.min(x + w, q.r) - Math.max(x, q.l)) * Math.max(0, Math.min(y + h, q.b) - Math.max(y, q.t)) * (q.hard ? 10 : 1), 0);
      sides.forEach(([x0, y0], order) => { const x = inX(x0), y = inY(y0), score = over(x, y) + order; if (!best || score < best.score) best = { x, y, score }; });
    }
    return { x: Math.round(best.x), y: Math.round(best.y) };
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
