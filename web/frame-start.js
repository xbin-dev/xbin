/**
 * frame-start.js — the start screen of the tile window (D439): what an empty
 * pane shows (launcher), and what lies over the panes when the workspace
 * agent hands words over (handoff). `f` is the BxFrame; the state it reads
 * and the acts it calls are frame-launcher.js's, the cells' words
 * start-cells.js's.
 *
 * One grid of equal cells, Bash and the coding agents, 1 to 4 columns by the
 * width of the PANE (container queries: a pane is not the window); under it
 * the notices, a line each; and the recent sessions and scheduled jobs —
 * beside the grid from 800 px, where a session's title has room there, below
 * it in anything narrower. The screen starts at its top at every size and
 * scrolls down only.
 *
 * A click is answered at once (begin): the cell wears the working mark and
 * nothing else can be started until it is a tab — or the person turned the
 * home question down, and the screen is as it was, the keyboard on that cell.
 * Opened by the person, the screen has the keyboard on the cell started last
 * (focusStart); once a coding agent is started or resumed, its message line has
 * it (focusMessage), as a shell takes it by itself.
 *
 * What a cell does is its `run`. A cell that leads to a step of its own
 * (not a start) draws that step in place of startBody(f), under the same
 * heading: the one place a view is chosen is launcher().
 */
import { html, css, nothing, unsafeCSS } from 'lit';
import '/vendor/bx-icons.js';
import '/vendor/bx-agent-jobs.js'; // the start page's Scheduled table (D346)
import { liveCssText } from '/vendor/bx-live.js';
import { deepActive } from '/vendor/bx-kit.js';
import { agentPrefs } from '/vendor/agent-prefs.js';
import { prettyLink } from '/vendor/agent-pretty.js'; // Show Pretty (D364)
import { DRAFT_FROM } from '/vendor/agent-chrome-words.js';
import { splitHidden, openHarnessSettings, HIDDEN } from '/vendor/harness-hidden.js';
import { launchBanner, launchTarget } from '/vendor/frame-deploy.js';
import { recentMenu, openSessionTrace, TRACE_WORDS } from '/vendor/agent-trace.js'; // a recent session's Diagnose context (D355)
import { startCells, gridStep, kindKey } from '/vendor/start-cells.js';
import { isSeveral, tilesWord, listWords } from '/vendor/several.js';
import { startTiles, setMore, headWords, addButton, tileChips, guestRows, guestList } from '/vendor/frame-several.js';
import { notOffered, loadProviders, lastKind, wantVM, rememberVM, recentRows, rowTitle, providerName, ago, openHistory, resumeHistory, begin, dropStart } from '/vendor/frame-launcher.js';

// ---- the screen ----

/** launcher(f, pane, focus): an empty pane's start screen; focus() makes that pane the one a start opens in. */
export function launcher(f, pane, focus = () => {}) {
  return html`<div class="launcher" data-start>${startBody(f, pane, focus)}</div>`;
}

function startBody(f, pane, focus) {
  const vm = wantVM(f), target = launchTarget(f); // what a new session calls (10-ux §2.7); '' in the zero state
  const opts = { vm, target, last: kindKey(lastKind()), pane };
  const run = (c) => { focus(); press(f, c, pane, (o) => f._startKind(c.provider ? 'agent' : 'shell', c.provider || null, { ...o, tiles: startTiles(f) })); };
  const recent = recentRows(f), asking = !f._history, guests = guestRows(f).length;
  const { where, title, several } = headWords(f); // the tile's own name, and how many more (a session on several)
  return html`<div class="lgrid">
    <div class="lstart">
      <div class="ltop"><div class=${`lhead${several ? ' several' : ''}`} role="heading" aria-level="2" title=${`Start a session in ${title}`}>Start<span class="las"> a session</span><span class="lin"> in ${where}</span></div>${addButton(f)}<span class="lgrow"></span>${target ? html`<span class="lsub ltarget" data-target title=${`What a new session’s tile API calls: ${target}`}>${target}</span>` : nothing}${vmSwitch(f, vm)}</div>
      ${tileChips(f)}
      ${agentGrid(f, opts, run)}
      <div class="lnotes">${baseNotice(f)}${launchBanner(f)}</div>
    </div>
    <div class=${`lside${recent.length || asking || guests ? '' : ' bare'}`}>
      ${guestList(f)}
      ${asking ? recentGrey() : recent.length ? recentList(f, recent, focus) : nothing}
      <bx-agent-jobs class="ljobs" tile=${f.src} compact @bx-agent-jobs-open=${(e) => { f._jobOpen = e.detail?.id || ''; f.open({ layout: 'jobs' }); }}></bx-agent-jobs>
    </div>
  </div>`;
}

/**
 * handoff(f): a new session's start screen asked for over the panes
 * (frame-launcher.js openNew), while it is asked for: the coding agents, in
 * the same grid, beside the words. That the words are the agent's page's and
 * not the person's is said above what scrolls: no length of the words and no
 * size of the window takes it out of sight. Without words it is the + menu's
 * Several tiles (frame-several.js openSeveral), and Bash starts from it too.
 */
const HANDOFF = 'handoff'; // its place for begin(), as a pane's id is
export function handoff(f) {
  const h = f._handoff;
  if (!h) return nothing;
  // the words stay until the session is there: Cancel on the home question gives this screen back
  const run = (c) => press(f, c, HANDOFF, async (o) => {
    const ok = await f._startKind(c.provider ? 'agent' : 'shell', c.provider || null, { ...o, draft: h.draft, tiles: startTiles(f) });
    if (ok && f._handoff === h) f._handoff = null;
    return ok;
  });
  // turned away: a start under way with it is too. By the keyboard, that goes on at the screen below
  const away = (e) => { f._handoff = null; dropStart(f); if (h.several) setMore(f, []); if (!e.detail) focusStart(f); };
  const words = headWords(f), title = `New session in ${words.title}`;
  return html`<div class="launcher lhandoff" role="dialog" aria-label=${title} data-handoff>
    <div class="lfixed">
      <div class="ltop"><div class="lhead" role="heading" aria-level="2" title=${title}>New session in ${words.where}</div>${addButton(f)}<span class="lgrow"></span>
        <button class="lresume" data-handoff-cancel @click=${away}>Not now</button></div>
      ${h.draft ? html`<div class="lsub lfrom" data-draft-from title=${`${DRAFT_FROM.label}. ${DRAFT_FROM.text}`}><b>${DRAFT_FROM.label}</b><span class="lmore">. ${DRAFT_FROM.text}</span></div>` : nothing}
      ${tileChips(f)}
    </div>
    <div class="lscroll"><div class=${`lgrid${h.draft ? '' : ' one'}`}>
      ${h.draft ? html`<div class="ldraft"><div class="ltext" data-draft tabindex="0" role="group" aria-label=${DRAFT_FROM.label}>${h.draft}</div>
        <div class="lsub">${prettyLink(() => h.draft, DRAFT_FROM.label, 'lpretty')}</div></div>` : nothing}
      <div class="lstart">${agentGrid(f, { shell: !!h.several, last: kindKey(lastKind()), pane: HANDOFF }, run)}</div>
    </div></div>
  </div>`;
}

// ---- a press, and the keyboard ----

// one start (begin), in its pane; turned down, the keyboard is back on the cell the question took it from
async function press(f, c, pane, go) {
  const ok = await begin(f, c.key, go, pane);
  await f.updateComplete;
  if (!ok && !f._starting && deepActive() === document.body) focusCell(f, pane, c.key);
}

/** focusCells(f, from): the keyboard on the cell started last, of the screen that has `from` (the list of tiles is done: Enter starts). */
export function focusCells(f, from) {
  focusCell(f, from?.closest?.('[data-handoff]') ? HANDOFF : from?.closest?.('.pane')?.dataset.pane, kindKey(lastKind()));
}

// the keyboard on a cell of a pane's screen: that one where it is in sight, else the first. Nothing scrolls.
function focusCell(f, pane, key) {
  const L = f.renderRoot?.querySelector(pane === HANDOFF ? '[data-handoff] .lscroll' : `.pane[data-pane="${pane}"] .launcher`);
  if (!L) return;
  const end = L.getBoundingClientRect().bottom, cells = [...L.querySelectorAll('.lcard:not([aria-disabled])')];
  const seen = (c) => { const b = c.getBoundingClientRect(); return b.height > 0 && b.bottom <= end + 1; };
  (cells.find((c) => c.dataset.cell === key && seen(c)) || cells[0])?.focus({ preventScroll: true });
}

const busy = (e) => !!e?.matches?.('input, textarea, select, iframe, [contenteditable]');
const touch = typeof matchMedia === 'function' ? matchMedia('(pointer: coarse)') : { matches: false };

/**
 * focusMessage(f, key): the person started (or resumed) a coding agent, tab
 * `key`: the keyboard on its message line once that is drawn. What was pressed
 * is gone by then, so the keyboard is nowhere; where it is somewhere else, the
 * person has begun something else (it may have waited for xbind's word on the
 * home, or theirs), and it stays there. Not under a finger: a phone's keyboard
 * would come up over half the screen.
 */
export async function focusMessage(f, key) {
  if (touch.matches) return;
  await f.updateComplete;
  const el = f.renderRoot?.querySelector(`bx-agent[data-key="${key}"]`);
  await el?.updateComplete;
  const line = el?.renderRoot.querySelector('bx-chat-composer');
  await line?.updateComplete;
  const at = deepActive(), nowhere = !at || at === document.body || !at.isConnected || (at.getRootNode() === f.renderRoot && at.matches('.lcard, .lresume, [aria-label="new session"]'));
  if (!line || !nowhere || !f._termOpen || f._handoff || f._homeAsk || f._menu || f._dialog || f._sessions[f._active]?.key !== key) return;
  line.focus({ preventScroll: true });
}

/** messageAgain(f, key): what opened tab key's session again is gone from the screen: the keyboard is on its message line again, where it was before that (agent-goes-on.js keyboard). */
export function messageAgain(f, key) {
  if (f.renderRoot?.querySelector(`bx-agent[data-key="${key}"]`)?.hadLine) focusMessage(f, key);
}

/**
 * focusStart(f): the person opened the window: once its start screen is
 * there, the keyboard is on the cell started last — unless it went somewhere
 * else meanwhile, or was in a field or a page. Never for the hand-off (a page
 * asked for it, and Enter would start), nor a window that restores itself.
 */
export async function focusStart(f) {
  const had = deepActive();
  if (busy(had)) return;
  await f._restoring?.catch(() => { });
  await Promise.allSettled([loadProviders(f), agentPrefs().load()]);
  await f.updateComplete;
  const at = deepActive(), pane = f._ide.focus;
  if (!f._termOpen || f._handoff || f._homeAsk || f._starting || f._menu || f._dialog || f._ide.panes[pane]?.active) return;
  if (busy(at) || (at !== had && at !== document.body && had?.isConnected)) return;
  focusCell(f, pane, kindKey(lastKind()));
}

// ---- the grid ----

const GREYS = [0, 1, 2, 3, 4];

// the cells, what can't be listed or isn't there said in their place, and the fold of those the person hid (D340)
function agentGrid(f, opts, run) {
  const asking = !f._providers && !f._provFail;
  const { shown, hidden } = splitHidden(f._providers || []);
  const off = notOffered(f.src, startTiles(f));
  const cells = startCells(shown, off, { ...opts, lines: asking });
  const none = !!f._providers && !f._providers.length && !off.length;
  return html`<div class="lcards" data-start-cells role="group" aria-label=${opts.shell === false ? 'Coding agents' : 'Start a session'} aria-busy=${asking ? 'true' : nothing} @keydown=${gridKey}>
      ${cells.map((c) => cell(f, c, run, opts.pane))}
      ${asking ? html`${GREYS.map(() => html`<div class="lghost" aria-hidden="true"><i></i><i></i></div>`)}<span class="lvh" role="status">Loading the coding agents</span>` : nothing}
      ${!f._providers && f._provFail ? html`<div class="lsay" role="alert" data-agents-failed><span>The coding agents couldn’t be listed</span><button class="lresume" data-again @click=${() => { f._provFail = false; f.requestUpdate(); loadProviders(f); }}>Try again</button></div>` : nothing}
      ${none ? html`<div class="lsay" data-agents-none>No coding agent is offered on this tile</div>` : nothing}
    </div>
    ${hidden.length ? html`<details class="lhidden" data-hidden-by-you><summary title=${HIDDEN.tip}><bx-icon name="eye-slash"></bx-icon>${HIDDEN.fold}<span class="lcount">${hidden.length}</span></summary>
      <div class="lfold"><div class="lcards" role="group" aria-label=${HIDDEN.fold} @keydown=${gridKey}>${startCells(hidden, [], { ...opts, shell: false }).map((c) => cell(f, c, run, opts.pane))}</div>
        <button class="lresume" data-hidden-settings @click=${() => openHarnessSettings()}><bx-icon name="settings"></bx-icon>${HIDDEN.settings}</button></div></details>` : nothing}`;
}

// one cell. What can't be pressed is aria-disabled, not disabled: the arrows and a screen reader still reach it, and why.
// "last" is on the line of its fact, which gives way to it (it is whole in the title); on the name's where there is none.
function cell(f, c, run, pane) {
  const on = f._starting, starting = on?.key === c.key && on.pane === pane, no = !!c.off || (!!on && !starting);
  const fact = starting && c.fact ? 'starting' : c.fact, last = c.last ? html`<span class="lhint" data-hint="last">last</span>` : nothing;
  return html`<button class=${`lcard${c.off ? ' lnot' : ''}${starting ? ` bx-working${c.provider ? ' agent' : ''}` : ''}`} title=${c.title} data-cell=${c.key}
      data-provider=${c.provider && !c.off ? c.provider : nothing} data-not-offered=${c.off ? c.provider : nothing}
      aria-disabled=${no || starting ? 'true' : nothing} aria-busy=${starting ? 'true' : nothing}
      @click=${() => { if (!c.off && !f._starting) run(c); }}>
    <span class="lhd"><span class="lname"><bx-icon name=${c.icon}></bx-icon><span class="lt">${c.name}</span></span>${fact ? nothing : last}</span>
    ${fact ? html`<span class="lsub lf"><span class="lft">${fact}</span> ${last}</span>` : nothing}</button>`;
}

// the arrow keys (Home, End) move in the grid; Tab goes through it as through any buttons. A key held down since
// before the screen was there (the Enter that opened it) starts nothing.
function gridKey(e) {
  if (e.repeat && (e.key === 'Enter' || e.key === ' ')) { e.preventDefault(); return; }
  if (e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
  const cells = [...e.currentTarget.querySelectorAll('.lcard')], i = cells.indexOf(e.target.closest?.('.lcard'));
  if (i < 0) return;
  const to = gridStep(cells.map((c) => { const b = c.getBoundingClientRect(); return { x: b.left, y: b.top }; }), i, e.key);
  if (to < 0) return;
  e.preventDefault();
  cells[to].focus();
}

// ---- beside the heading, and the notices ----

// new sessions on the tile start in a VM sandbox: offered only where VMs can run (the status bar's says why not elsewhere)
function vmSwitch(f, on) {
  const st = f._vmStatus;
  if (!st?.available) return nothing;
  const size = st.memMiB ? ` ${st.memMiB} MiB, ${st.vcpus} vCPU.` : '';
  return html`<button class=${'lvm' + (on ? ' on' : '')} role="switch" aria-checked=${on ? 'true' : 'false'} aria-label="VM sandbox"
      title=${`Start this tile's new sessions, shells and agents, in a VM sandbox (root in its own kernel); remembered for this tile.${size}${st.emulated ? ' Emulated: several times slower.' : ''}`}
      @click=${() => rememberVM(f, !on)}>
    <bx-icon name="vm"></bx-icon><span>VM</span>${st.emulated ? html`<span class="lsub lslow">emulated, slow</span>` : nothing}<span class="ltrack" aria-hidden="true"></span></button>`;
}

// the tile's terminal layer is on an older base image: the button that moves it, or that the next start does (D175)
function baseNotice(f) {
  if (!f._envOld) return nothing;
  if (f._envAuto) {
    const all = 'A newer base image is installed: the next session here starts on it, and everything outside your files & $HOME is reset (installed packages, /etc, /var, /opt, a VM terminal’s disk).';
    return html`<div class="lnote lbase auto" title=${all}><bx-icon name="info" label="Info"></bx-icon><span class="lw">The next session moves to a newer base image: installed packages are reset</span></div>`;
  }
  return html`<div class="lnote lbase" title="This tile's terminals still run on an older base image."><bx-icon name="info" label="Info"></bx-icon><span class="lw">Older base image</span>
    <button class="lact lupdate" title="Rebuild this tile's terminal layer on the newer base (installed packages are wiped; your files & $HOME are kept)" aria-label="Base update"
      @click=${() => f._resetEnv(true)}><bx-icon name="upload"></bx-icon><span class="lbl">Base update</span></button></div>`;
}

// ---- the recent sessions ----

function recentList(f, rows, focus) {
  const open = (r) => { focus(); openHistory(f, r); };
  const resume = (r) => { if (f._starting) return; focus(); const n = f._sessions.length; resumeHistory(f, r); if (f._sessions.length > n) focusMessage(f, f._sessions[n].key); }; // (else its tab is in another tile's window)
  return html`<div class="lrecent">
    <div class="lsec" role="heading" aria-level="2">Recent sessions</div>
    <div class="lrows">${rows.map((r) => {
      const agent = providerName(f, r.provider), turns = `${r.turns} turn${r.turns === 1 ? '' : 's'}`, when = ago(r.ended), by = r.origin === 'agent';
      return html`<div class="lrow" @contextmenu=${(e) => recentMenu(f, e, r, { open, resume })}>
        <button class="lopen" title=${`${rowTitle(r)}\n${[agent, turns, when, by ? 'started by your agent' : ''].filter(Boolean).join(', ')}\nOpen the transcript (read-only)`} @click=${() => open(r)}>
          ${isSeveral(r) ? html`<span class="lnm"><span class="lname">${rowTitle(r)}</span><span class="lsub lt6" title=${listWords(r.tiles)} aria-label=${tilesWord(r.tiles.length)}><bx-icon name="grid"></bx-icon>${r.tiles.length}<span class="lw"> tiles</span></span></span>` : html`<span class="lname">${rowTitle(r)}</span>`}<span class="lsub la">${agent}</span><span class="lsub ln">${turns}</span><span class="lsub lg">${when}</span></button>
        <span class="lr">${r.loadable && !r.resumeGone
          ? html`<button class="lresume" title="Continue this conversation: the agent reopens it and replays the turns" ?disabled=${!!f._starting} @click=${() => resume(r)}>Resume</button>`
          : r.resumeGone // xbind says why its coding agent's own copy isn't where a session would run now (D271): no Resume that could only be refused
            ? html`<span class="lsub" data-resume-gone title=${r.resumeGone}>can’t resume</span>`
            : html`<span class="lsub" title="This agent cannot reopen a session">read-only</span>`}</span>
        <button class="lresume ldiag" data-diagnose title=${TRACE_WORDS.itemTitle} aria-label=${TRACE_WORDS.item}
          @click=${() => openSessionTrace({ kind: 'history', id: r.id }, { title: rowTitle(r), show: (id) => { f.open({ session: id }); return true; } })}><bx-icon name="chart"></bx-icon></button>
      </div>`;
    })}</div>
  </div>`;
}

const recentGrey = () => html`<div class="lrecent" aria-hidden="true" data-recent-grey><div class="lsec">Recent sessions</div>
  <div class="lrows">${[0, 1, 2].map(() => html`<div class="lrow lgrey"><i></i></div>`)}</div></div>`;

// ---- styles (adopted by bx-frame) ----

export const startCss = css`
  ${unsafeCSS(liveCssText)}
  /* what scrolls: down only, from its top. Its queries read the pane's size (container: a pane, not the window) */
  .launcher, .lscroll { container: start / size; overflow: hidden auto; overscroll-behavior: contain; scrollbar-gutter: stable; scroll-padding: 8px; }
  .launcher { flex: 1; min-width: 0; min-height: 0; color: var(--bx-text, #E9EAF0); background: var(--bx-panel, #1F2028);
    font: var(--bx-font-ui, 450 14.5px/18px system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); }
  .lgrid { display: grid; grid-template-columns: minmax(0, 1fr); align-items: start; gap: 12px 24px; box-sizing: border-box; padding: 8px 6px 12px 12px; }
  .lstart { container: cells / inline-size; display: grid; grid-template-columns: minmax(0, 1fr); gap: 8px; min-width: 0; }
  .lside { display: grid; grid-template-columns: minmax(0, 1fr); gap: 16px; min-width: 0; }
  .lside.bare:has(> bx-agent-jobs[empty]) { display: none; }

  .launcher .ltop { display: flex; align-items: center; gap: 12px; min-width: 0; min-height: 24px; }
  .launcher .lgrow { flex: 1 1 0; min-width: 0; margin-left: -12px; }
  .launcher .lhead { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-weight: 600; }
  .launcher .lsec { display: flex; align-items: center; min-height: 24px; color: var(--bx-muted, #A3A6B6);
    font: var(--bx-font-micro, 800 13px/14px system-ui, sans-serif); letter-spacing: var(--bx-tracking-micro, 0.09em); text-transform: uppercase; }
  .launcher .lsub { color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
  .launcher .lvh { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }

  /* the grid: equal cells; the columns by the width it has itself */
  .launcher .lcards { display: grid; grid-template-columns: minmax(0, 1fr); grid-auto-rows: 1fr; gap: 8px; }
  @container cells (min-width: 290px) { .launcher .lcards { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
  @container cells (min-width: 510px) { .launcher .lcards { grid-template-columns: repeat(3, minmax(0, 1fr)); } }
  @container cells (min-width: 790px) { .launcher .lcards { grid-template-columns: repeat(4, minmax(0, 1fr)); } }
  .launcher .lcard, .launcher .lghost { display: flex; flex-direction: column; justify-content: center; gap: 2px; box-sizing: border-box; min-width: 0; padding: 5px 9px;
    min-height: calc(1lh + 30px); /* a name and its fact, also where there is none: loading, failed and listed are one height */
    border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); background: var(--bx-panel, #1F2028); color: var(--bx-text, #E9EAF0); text-align: left; }
  .launcher .lcard { cursor: pointer; }
  .launcher .lcard:focus-visible { z-index: 1; position: relative; } /* its ring over its neighbours */
  .launcher .lcard:hover { background: var(--bx-hover, #2A2B34); }
  .launcher .lcard[aria-disabled] { cursor: default; background: var(--bx-panel, #1F2028); }
  .launcher .lcard[aria-disabled]:not([aria-busy]) { border-color: var(--bx-border, #33353F); color: var(--bx-subtle, #8E91A2); }
  .launcher .lcard[aria-disabled]:not([aria-busy]) .lname bx-icon, .launcher .lcard[aria-disabled]:not([aria-busy], .lnot) :is(.lf, .lhint) { color: inherit; }
  .launcher .lcard.lnot { background: var(--bx-panel-2, #262730); }
  .launcher .lhd { display: flex; align-items: center; gap: 8px; min-width: 0; }
  .launcher .lcard .lname { flex: 1; display: flex; align-items: center; gap: 6px; min-width: 0; font-weight: 600; }
  .launcher .lcard .lt { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .launcher .lcard .lname bx-icon { color: var(--bx-muted, #A3A6B6); }
  .launcher .lf { display: flex; gap: 8px; min-width: 0; }
  .launcher .lft { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .launcher .ltarget { flex: none; max-width: 50%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .launcher .lhint { flex: none; color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
  .launcher .lghost { border-color: var(--bx-border, #33353F); }
  .launcher .lghost i { height: 10px; margin: 4px 0; width: 62%; border-radius: var(--bx-radius, 2px); background: var(--bx-border, #33353F); }
  .launcher .lghost i + i { height: 8px; width: 84%; }
  .launcher .lsay { grid-column: 1 / -1; display: flex; align-items: center; gap: 12px; min-height: var(--bx-control-h, 28px); color: var(--bx-muted, #A3A6B6); }

  /* the coding agents the person hid (D340): one fold, its cells under it, and the way to the setting */
  .launcher .lhidden > summary { display: inline-flex; align-items: center; gap: 6px; min-height: 24px; cursor: pointer; color: var(--bx-muted, #A3A6B6); list-style: none;
    font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
  .launcher .lhidden > summary::-webkit-details-marker { display: none; }
  .launcher .lhidden > summary:hover { color: var(--bx-text, #E9EAF0); }
  .launcher .lcount { box-sizing: border-box; min-width: 20px; height: 20px; padding: 0 5px; display: inline-flex; align-items: center; justify-content: center;
    border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); font-variant-numeric: tabular-nums; }
  .launcher .lfold { display: grid; grid-template-columns: minmax(0, 1fr); justify-items: start; gap: 8px; padding-top: 4px; }
  .launcher .lfold > .lcards { justify-self: stretch; }

  /* a notice: one line and its button; what doesn't fit is in its tip */
  .launcher .lnotes { display: grid; grid-template-columns: minmax(0, 1fr); gap: 4px; }
  .launcher .lnotes:not(:has(> *)) { display: none; }
  .launcher .lnote { display: flex; align-items: center; gap: 6px; box-sizing: border-box; min-width: 0; min-height: 28px; padding: 2px 3px 2px 9px;
    border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); background: var(--bx-panel-2, #262730);
    font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
  .launcher .lnote > bx-icon { color: var(--bx-muted, #A3A6B6); }
  .launcher .lnote > .lw { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .launcher .lnote.lbase > bx-icon { color: var(--bx-info, #A9B4C6); }
  .launcher .lnote.waits { border-color: var(--bx-warn, #F2994A); background: var(--bx-warn-bg, #382F2C); }
  .launcher .lnote.waits > bx-icon { color: var(--bx-warn, #F2994A); }
  /* (not the view's primary: what one came for is the grid) */
  .launcher .lact { flex: none; display: inline-flex; align-items: center; gap: 6px; box-sizing: border-box; height: 22px; padding: 0 8px; cursor: pointer; font-weight: 600; white-space: nowrap;
    color: var(--bx-text, #E9EAF0); background: none; border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); }
  .launcher .lact:hover { background: var(--bx-control-hover, #33353F); }

  /* more tiles for the start: beside the heading, as quiet as the switch */
  .launcher .ladd { flex: none; display: inline-flex; align-items: center; gap: 4px; box-sizing: border-box; height: 24px; margin-left: -4px; padding: 0 6px; border: 0; border-radius: var(--bx-radius, 2px);
    background: none; color: var(--bx-muted, #A3A6B6); cursor: pointer; white-space: nowrap; }
  .launcher .ladd:hover:not(:disabled) { color: var(--bx-text, #E9EAF0); background: var(--bx-control-hover, #33353F); }
  .launcher .ladd:disabled { cursor: default; color: var(--bx-subtle, #8E91A2); }
  .launcher .ladd bx-icon { width: 14px; height: 14px; }

  /* the VM sandbox switch, beside the heading */
  .launcher .lvm { flex: none; display: inline-flex; align-items: center; gap: 6px; height: 24px; padding: 0 2px 0 6px; border: 0; border-radius: var(--bx-radius, 2px);
    background: none; color: var(--bx-muted, #A3A6B6); cursor: pointer; white-space: nowrap; }
  .launcher .lvm:hover, .launcher .lvm.on { color: var(--bx-text, #E9EAF0); }
  .launcher .lvm .lslow { display: none; }
  @container cells (min-width: 510px) { .launcher .lvm .lslow { display: inline; } }
  .launcher .ltrack { position: relative; flex: none; box-sizing: border-box; width: 28px; height: 16px; background: var(--bx-panel-2, #262730);
    border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); }
  .launcher .ltrack::before { content: ''; position: absolute; top: 2px; left: 2px; width: 10px; height: 10px; background: var(--bx-muted, #A3A6B6);
    transition: transform var(--bx-dur-ui, 120ms) var(--bx-ease-out, cubic-bezier(0.16, 1, 0.3, 1)); }
  .launcher .lvm.on .ltrack { background: var(--bx-accent, #8C9BFF); border-color: var(--bx-accent, #8C9BFF); }
  .launcher .lvm.on .ltrack::before { transform: translateX(12px); background: var(--bx-accent-ink, #0B0C12); }

  /* the recent sessions: rows of one list, every row's columns the list's (subgrid). The agent and the turns are there
     while the title keeps about 260 px beside them; in a narrow list the diagnose button and the age give way too: the
     title and Resume stay */
  .lrecent { container: recent / inline-size; min-width: 0; }
  .launcher .lrows { display: grid; grid-template-columns: minmax(0, 1fr) repeat(5, auto); font-variant-numeric: tabular-nums; }
  .launcher .lrow { display: grid; grid-template-columns: subgrid; grid-column: 1 / -1; align-items: center; min-height: var(--bx-row, 28px); border-top: 1px solid var(--bx-border, #33353F); }
  .launcher .lrow:hover { background: var(--bx-hover, #2A2B34); }
  .launcher .lrow.bx-needs-you > .lopen { padding-left: 8px; } /* (its rule is on the row's edge) */
  .launcher .lopen { display: grid; grid-template-columns: subgrid; grid-column: 1 / span 4; align-items: baseline; align-content: center; align-self: stretch; min-width: 0; padding: 0; border: 0; background: none;
    color: var(--bx-text, #E9EAF0); cursor: pointer; text-align: left; }
  .launcher .lopen .lname { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .launcher .lopen .lsub { padding-left: 12px; white-space: nowrap; }
  .launcher .lopen .la { max-width: 104px; overflow: hidden; text-overflow: ellipsis; }
  .launcher .lopen .ln, .launcher .lopen .lg, .launcher .lopen .lt6 { text-align: right; }
  /* a past session on several tiles: how many, beside its title */
  .launcher .lnm { display: flex; align-items: baseline; gap: 8px; min-width: 0; }
  .launcher .lnm .lt6 { flex: none; display: inline-flex; align-items: center; gap: 4px; padding: 0 5px; border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); --bx-icon-size: 12px; margin: -2px 0; } /* (its edges make the line no higher: the title stays where the row's other words are) */
  .launcher .lr { display: flex; justify-content: flex-end; padding-left: 12px; white-space: nowrap; }
  .launcher .lr > .lsub { padding-right: 9px; font: inherit; letter-spacing: inherit; } /* its words end where Resume's do */
  .launcher .lresume { display: inline-flex; align-items: center; gap: 6px; flex: none; box-sizing: border-box; height: 24px; padding: 0 8px; cursor: pointer; font-weight: 600; white-space: nowrap;
    color: var(--bx-text, #E9EAF0); background: none; border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); }
  .launcher .lresume:hover:not(:disabled) { background: var(--bx-control-hover, #33353F); }
  .launcher .lresume:disabled { cursor: default; color: var(--bx-subtle, #8E91A2); }
  /* (what repeats is quieter than the titles, until its row is the one) */
  .launcher .lrow .lresume { border-color: transparent; font-weight: inherit; }
  .launcher .lrow .lresume:not(:disabled) { color: var(--bx-muted, #A3A6B6); }
  .launcher .lrow:is(:hover, :focus-within) .lresume:not(:disabled) { color: var(--bx-text, #E9EAF0); }
  .launcher .lrow .ldiag { padding: 0 6px; }
  .launcher .lgrey i { grid-column: 1 / -1; width: 72%; height: 10px; border-radius: var(--bx-radius, 2px); background: var(--bx-border, #33353F); }
  .launcher .lgrey:nth-child(2) i { width: 54%; }
  @container recent (max-width: 660px) { .launcher .lopen .ln { display: none; } }
  @container recent (max-width: 580px) { .launcher .lopen .la { display: none; } }
  @container recent (max-width: 400px) { .launcher .lnm .lw, .launcher [data-guests] .lr { display: none; } .launcher [data-guests] .lg { padding-right: 6px; } } /* (a press on the row does it) */
  @container recent (max-width: 290px) { .launcher .ldiag { display: none; } }
  @container recent (max-width: 230px) { .launcher .lopen .lg { display: none; } }

  /* the hand-off: whose words these are stands above what scrolls */
  .launcher.lhandoff { container: hand / size; display: flex; flex-direction: column; position: absolute; inset: 0; z-index: 25; overflow: hidden; scrollbar-gutter: auto; }
  .launcher .lfixed { flex: none; display: grid; grid-template-columns: minmax(0, 1fr); gap: 4px; padding: 8px 12px 6px; border-bottom: 1px solid var(--bx-border, #33353F); }
  .launcher .lfrom b { color: var(--bx-text, #E9EAF0); }
  .launcher .lscroll { flex: 1; min-height: 0; }
  .launcher .ldraft { display: grid; grid-template-columns: minmax(0, 1fr); gap: 4px; min-width: 0; }
  /* (whole lines, however low: 10 px are its edges) */
  .launcher .ltext { box-sizing: border-box; max-height: calc(round(down, clamp(1lh, 36cqh - 10px, 13lh), 1lh) + 10px); overflow: hidden auto; padding: 6px 9px; white-space: pre-wrap; overflow-wrap: anywhere;
    border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); background: var(--bx-panel-2, #262730); color: var(--bx-text, #E9EAF0); }
  .launcher .lpretty { border: 0; background: none; padding: 0; cursor: pointer; color: var(--bx-link, #8C9BFF); font: inherit; letter-spacing: inherit; }
  .launcher .lpretty:hover { text-decoration: underline; }

  /* the pane's size: two columns from 800 px, whatever the right one turns out to hold (the cells don't move when an
     empty history arrives); the right one has the larger share, for the titles. A low pane's edges are thinner, a
     narrow one's buttons their icon */
  @container start (min-width: 792px) {
    .lgrid:not(.one) { grid-template-columns: minmax(0, min(46%, 540px)) minmax(0, 1fr); }
    .lhandoff .lgrid:not(.one) { grid-template-columns: minmax(0, 1fr) minmax(340px, 1fr); }
    .launcher .ltext { max-height: calc(round(down, max(2lh, 100cqh - 60px), 1lh) + 10px); }
  }
  @container start (max-width: 440px) { .launcher .ladd .lbl, .launcher .several .las { display: none; } }
  @container start (max-width: 300px) { .launcher .lhead:not(.several) .lin, .launcher .lvm bx-icon { display: none; } .launcher .ltop { flex-wrap: wrap; gap: 0 8px; } .launcher .lhead { flex: 0 1 auto; } .launcher .ltarget { order: 1; flex-basis: 100%; max-width: 100%; } }
  @container start (max-width: 360px) {
    .lgrid { padding-left: 8px; padding-right: 2px; }
    .launcher .lcards { gap: 4px; }
    .launcher .lcard, .launcher .lghost { padding-left: 6px; padding-right: 6px; }
    .launcher .lact .lbl { display: none; }
    .launcher .lact { padding: 0 6px; }
  }
  @container start (max-height: 200px) {
    .lgrid { padding-top: 4px; padding-bottom: 6px; }
    .lstart { gap: 4px; }
    .launcher .lcards { gap: 4px; }
    .launcher .lcard, .launcher .lghost { padding-top: 2px; padding-bottom: 2px; min-height: calc(1lh + 24px); }
    .lhandoff .lgrid { row-gap: 6px; }
    .launcher .ldraft { grid-template-columns: minmax(0, 1fr) auto; gap: 8px; }
    .launcher .ltext { max-height: calc(round(down, clamp(1lh, 46cqh - 10px, 4lh), 1lh) + 10px); }
  }
  @container hand (max-width: 360px) { .launcher .lfixed { padding-left: 8px; padding-right: 8px; } }
  @container hand (max-height: 280px) { .launcher .lfixed { gap: 2px; padding-top: 4px; padding-bottom: 4px; } .launcher .lmore { display: none; } .launcher .lfrom { letter-spacing: 0; } .launcher .lfrom b { font-weight: inherit; } } /* (one line of the smallest window's) */
  /* a finger's rows; no room is held for a bar there */
  @media (pointer: coarse) {
    .lgrid { padding-right: 8px; }
    .launcher .lrow { min-height: 40px; }
    .launcher .lresume, .launcher .lvm, .launcher .lact, .launcher .ladd { height: 32px; }
    .launcher .lhidden > summary { min-height: 32px; }
  }
`;
