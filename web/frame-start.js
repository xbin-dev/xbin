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
 * beside the grid from about 700 px, below it in anything narrower. The
 * screen starts at its top at every size and scrolls down only.
 *
 * A click is answered at once (begin): the cell wears the working mark and
 * nothing else can be started until it is a tab — or the person turned the
 * home question down, and the screen is as it was.
 *
 * What a cell does is its `run`. A cell that leads to a step of its own
 * (not a start) draws that step in place of startBody(f), under the same
 * heading: the one place a view is chosen is launcher().
 */
import { html, css, nothing, unsafeCSS } from 'lit';
import '/vendor/bx-icons.js';
import '/vendor/bx-agent-jobs.js'; // the start page's Scheduled table (D346)
import { liveCssText } from '/vendor/bx-live.js';
import { prettyLink } from '/vendor/agent-pretty.js'; // Show Pretty (D364)
import { DRAFT_FROM } from '/vendor/agent-chrome-words.js';
import { splitHidden, openHarnessSettings, HIDDEN } from '/vendor/harness-hidden.js';
import { launchBanner, launchTarget } from '/vendor/frame-deploy.js';
import { recentMenu, openSessionTrace, TRACE_WORDS } from '/vendor/agent-trace.js'; // a recent session's Diagnose context (D355)
import { startCells, gridStep, kindKey } from '/vendor/start-cells.js';
import { notOffered, loadProviders, lastKind, wantVM, rememberVM, recentRows, rowTitle, providerName, ago, openHistory, resumeHistory, begin } from '/vendor/frame-launcher.js';

// ---- the screen ----

/** launcher(f, focus): an empty pane's start screen; focus() makes that pane the one a start opens in. */
export function launcher(f, focus = () => {}) {
  return html`<div class="launcher" data-start>${startBody(f, focus)}</div>`;
}

function startBody(f, focus) {
  const vm = wantVM(f), target = launchTarget(f); // what a new session calls (10-ux §2.7); '' in the zero state
  const opts = { vm, target, last: kindKey(lastKind()) };
  const run = (c) => { focus(); begin(f, c.key, () => (c.provider ? f._startKind('agent', c.provider) : f._startKind('shell'))); };
  const recent = recentRows(f), asking = !f._history;
  return html`<div class="lgrid">
    <div class="lstart">
      <div class="ltop"><div class="lhead" role="heading" aria-level="2" title=${`Start a session in ${f.src}`}>Start a session<span class="lin"> in ${f.src}</span></div>${target ? html`<span class="lsub ltarget" data-target title=${`What a new session’s tile API calls: ${target}`}>${target}</span>` : nothing}${vmSwitch(f, vm)}</div>
      ${agentGrid(f, opts, run)}
      <div class="lnotes">${baseNotice(f)}${launchBanner(f)}</div>
    </div>
    <div class=${`lside${recent.length || asking ? '' : ' bare'}`}>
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
 * size of the window takes it out of sight.
 */
export function handoff(f) {
  const h = f._handoff;
  if (!h) return nothing;
  // the words stay until the session is there: Cancel on the home question gives this screen back
  const run = (c) => begin(f, c.key, async () => {
    const ok = await f._startKind('agent', c.provider, { draft: h.draft });
    if (ok && f._handoff === h) f._handoff = null;
    return ok;
  });
  const title = `A new session of ${f.src}’s own agent`;
  return html`<div class="launcher lhandoff" role="dialog" aria-label=${title} data-handoff>
    <div class="lfixed">
      <div class="ltop"><div class="lhead" role="heading" aria-level="2" title=${title}>${title}</div>
        <button class="lresume" data-handoff-cancel @click=${() => { f._handoff = null; }}>Not now</button></div>
      ${h.draft ? html`<div class="lsub lfrom" data-draft-from><b>${DRAFT_FROM.label}.</b> ${DRAFT_FROM.text}</div>` : nothing}
    </div>
    <div class="lscroll"><div class=${`lgrid${h.draft ? '' : ' one'}`}>
      ${h.draft ? html`<div class="ldraft"><div class="ltext" data-draft tabindex="0" role="group" aria-label=${DRAFT_FROM.label}>${h.draft}</div>
        <div class="lsub">${prettyLink(() => h.draft, DRAFT_FROM.label, 'lpretty')}</div></div>` : nothing}
      <div class="lstart">${agentGrid(f, { shell: false, last: kindKey(lastKind()) }, run)}</div>
    </div></div>
  </div>`;
}

// ---- the grid ----

const GREYS = [0, 1, 2, 3, 4];

// the cells, what can't be listed or isn't there said in their place, and the fold of those the person hid (D340)
function agentGrid(f, opts, run) {
  const asking = !f._providers && !f._provFail;
  const { shown, hidden } = splitHidden(f._providers || []);
  const off = notOffered(f.src);
  const cells = startCells(shown, off, { ...opts, lines: asking });
  const none = !!f._providers && !f._providers.length && !off.length;
  return html`<div class="lcards" data-start-cells role="group" aria-label=${opts.shell === false ? 'Coding agents' : 'Start a session'} aria-busy=${asking ? 'true' : nothing} @keydown=${gridKey}>
      ${cells.map((c) => cell(f, c, run))}
      ${asking ? html`${GREYS.map(() => html`<div class="lghost" aria-hidden="true"><i></i><i></i></div>`)}<span class="lvh" role="status">Loading the coding agents</span>` : nothing}
      ${!f._providers && f._provFail ? html`<div class="lsay" role="alert" data-agents-failed><span>The coding agents couldn’t be listed</span><button class="lresume" data-again @click=${() => { f._provFail = false; f.requestUpdate(); loadProviders(f); }}>Try again</button></div>` : nothing}
      ${none ? html`<div class="lsay" data-agents-none>No coding agent is offered on this tile</div>` : nothing}
    </div>
    ${hidden.length ? html`<details class="lhidden" data-hidden-by-you><summary title=${HIDDEN.tip}><bx-icon name="eye-slash"></bx-icon>${HIDDEN.fold}<span class="lcount">${hidden.length}</span></summary>
      <div class="lfold"><div class="lcards" role="group" aria-label=${HIDDEN.fold} @keydown=${gridKey}>${startCells(hidden, [], { ...opts, shell: false }).map((c) => cell(f, c, run))}</div>
        <button class="lresume" data-hidden-settings @click=${() => openHarnessSettings()}><bx-icon name="settings"></bx-icon>${HIDDEN.settings}</button></div></details>` : nothing}`;
}

// one cell. What can't be pressed is aria-disabled, not disabled: the arrows and a screen reader still reach it, and why.
function cell(f, c, run) {
  const starting = f._starting === c.key, no = !!c.off || (!!f._starting && !starting);
  const fact = starting && c.fact ? 'starting' : c.fact, hint = starting && !c.fact ? 'starting' : c.last ? 'last' : ''; // (said where there is room: nothing moves)
  return html`<button class=${`lcard${c.off ? ' lnot' : ''}${starting ? ` bx-working${c.provider ? ' agent' : ''}` : ''}`} title=${c.title}
      data-provider=${c.provider && !c.off ? c.provider : nothing} data-not-offered=${c.off ? c.provider : nothing}
      aria-disabled=${no || starting ? 'true' : nothing} aria-busy=${starting ? 'true' : nothing}
      @click=${() => { if (!c.off && !f._starting) run(c); }}>
    <span class="lhd"><span class="lname"><bx-icon name=${c.icon}></bx-icon><span class="lt">${c.name}</span></span>${hint ? html`<span class="lhint" data-hint=${hint}>${hint}</span>` : nothing}</span>
    ${fact ? html`<span class="lsub lf">${fact}</span>` : nothing}</button>`;
}

// the arrow keys (Home, End) move in the grid; Tab goes through it as through any buttons
function gridKey(e) {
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
  const resume = (r) => { if (f._starting) return; focus(); resumeHistory(f, r); };
  return html`<div class="lrecent">
    <div class="lsec" role="heading" aria-level="2">Recent sessions</div>
    <div class="lrows">${rows.map((r) => {
      const agent = providerName(f, r.provider), turns = `${r.turns} turn${r.turns === 1 ? '' : 's'}`, when = ago(r.ended), by = r.origin === 'agent';
      return html`<div class="lrow" @contextmenu=${(e) => recentMenu(f, e, r, { open, resume })}>
        <button class="lopen" title=${`${rowTitle(r)}\n${[agent, turns, when, by ? 'started by your agent' : ''].filter(Boolean).join(', ')}\nOpen the transcript (read-only)`} @click=${() => open(r)}>
          <span class="lname">${rowTitle(r)}</span><span class="lsub la">${agent}</span><span class="lsub ln">${turns}</span><span class="lsub lg">${when}</span></button>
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
  .launcher .lhead { flex: 1 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-weight: 600; }
  .launcher .lsec { display: flex; align-items: center; min-height: 24px; color: var(--bx-muted, #A3A6B6);
    font: var(--bx-font-micro, 800 13px/14px system-ui, sans-serif); letter-spacing: var(--bx-tracking-micro, 0.09em); text-transform: uppercase; }
  .launcher .lsub { color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
  .launcher .lvh { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }

  /* the grid: equal cells; the columns by the width it has itself */
  .launcher .lcards { display: grid; grid-template-columns: minmax(0, 1fr); grid-auto-rows: 1fr; gap: 8px; }
  @container cells (min-width: 290px) { .launcher .lcards { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
  @container cells (min-width: 510px) { .launcher .lcards { grid-template-columns: repeat(3, minmax(0, 1fr)); } }
  @container cells (min-width: 700px) { .launcher .lcards { grid-template-columns: repeat(4, minmax(0, 1fr)); } }
  .launcher .lcard, .launcher .lghost { display: flex; flex-direction: column; justify-content: center; gap: 2px; box-sizing: border-box; min-width: 0; padding: 5px 9px;
    border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); background: var(--bx-panel, #1F2028); color: var(--bx-text, #E9EAF0); text-align: left; }
  .launcher .lcard { cursor: pointer; }
  .launcher .lcard:focus-visible { z-index: 1; position: relative; } /* its ring over its neighbours */
  .launcher .lcard:hover { background: var(--bx-hover, #2A2B34); }
  .launcher .lcard[aria-disabled] { cursor: default; background: var(--bx-panel, #1F2028); }
  .launcher .lcard[aria-disabled]:not([aria-busy]) { border-color: var(--bx-border, #33353F); color: var(--bx-subtle, #8E91A2); }
  .launcher .lcard.lnot { background: var(--bx-panel-2, #262730); }
  .launcher .lhd { display: flex; align-items: center; gap: 8px; min-width: 0; }
  .launcher .lcard .lname { flex: 1; display: flex; align-items: center; gap: 6px; min-width: 0; font-weight: 600; }
  .launcher .lcard .lt { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .launcher .lcard .lname bx-icon { color: var(--bx-muted, #A3A6B6); }
  .launcher .lf { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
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
  .launcher .lnote.paused { border-color: var(--bx-warn, #F2994A); background: var(--bx-warn-bg, #382F2C); }
  .launcher .lnote.paused > bx-icon { color: var(--bx-warn, #F2994A); }
  .launcher .lact { flex: none; display: inline-flex; align-items: center; gap: 6px; box-sizing: border-box; height: 22px; padding: 0 8px; cursor: pointer; font-weight: 600; white-space: nowrap;
    color: var(--bx-accent-ink, #0B0C12); background: var(--bx-accent, #8C9BFF); border: 1px solid var(--bx-accent, #8C9BFF); border-radius: var(--bx-radius, 2px); }
  .launcher .lact:hover { background: var(--bx-accent-hover, #A9B4FF); border-color: var(--bx-accent-hover, #A9B4FF); }

  /* the VM sandbox switch, beside the heading */
  .launcher .lvm { flex: none; display: inline-flex; align-items: center; gap: 6px; height: 24px; padding: 0 2px 0 6px; border: 0; border-radius: var(--bx-radius, 2px);
    background: none; color: var(--bx-muted, #A3A6B6); cursor: pointer; white-space: nowrap; }
  .launcher .lvm:hover, .launcher .lvm.on { color: var(--bx-text, #E9EAF0); }
  .launcher .lvm .lslow { display: none; }
  .launcher .ltrack { position: relative; flex: none; box-sizing: border-box; width: 28px; height: 16px; background: var(--bx-panel-2, #262730);
    border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); }
  .launcher .ltrack::before { content: ''; position: absolute; top: 2px; left: 2px; width: 10px; height: 10px; background: var(--bx-muted, #A3A6B6);
    transition: transform var(--bx-dur-ui, 120ms) var(--bx-ease-out, cubic-bezier(0.16, 1, 0.3, 1)); }
  .launcher .lvm.on .ltrack { background: var(--bx-accent, #8C9BFF); border-color: var(--bx-accent, #8C9BFF); }
  .launcher .lvm.on .ltrack::before { transform: translateX(12px); background: var(--bx-accent-ink, #0B0C12); }

  /* the recent sessions: rows of one list, every row's columns the list's (subgrid). In a narrow one the turns give
     way first, then the agent, the diagnose button and the age: the title and Resume stay */
  .lrecent { container: recent / inline-size; min-width: 0; }
  .launcher .lrows { display: grid; grid-template-columns: minmax(0, 1fr) repeat(5, auto); font-variant-numeric: tabular-nums; }
  .launcher .lrow { display: grid; grid-template-columns: subgrid; grid-column: 1 / -1; align-items: center; min-height: var(--bx-row, 28px); border-top: 1px solid var(--bx-border, #33353F); }
  .launcher .lrow:hover { background: var(--bx-hover, #2A2B34); }
  .launcher .lopen { display: grid; grid-template-columns: subgrid; grid-column: 1 / span 4; align-items: baseline; align-content: center; align-self: stretch; min-width: 0; padding: 0; border: 0; background: none;
    color: var(--bx-text, #E9EAF0); cursor: pointer; text-align: left; }
  .launcher .lopen .lname { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .launcher .lopen .lsub { padding-left: 12px; white-space: nowrap; }
  .launcher .lopen .la { max-width: 132px; overflow: hidden; text-overflow: ellipsis; }
  .launcher .lopen .ln, .launcher .lopen .lg { text-align: right; }
  .launcher .lr { display: flex; justify-content: flex-end; padding-left: 8px; white-space: nowrap; }
  .launcher .lresume { display: inline-flex; align-items: center; gap: 6px; flex: none; box-sizing: border-box; height: 24px; padding: 0 8px; cursor: pointer; font-weight: 600; white-space: nowrap;
    color: var(--bx-text, #E9EAF0); background: none; border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); }
  .launcher .lresume:hover:not(:disabled) { background: var(--bx-control-hover, #33353F); }
  .launcher .lresume:disabled { cursor: default; color: var(--bx-subtle, #8E91A2); }
  .launcher .lrow .lresume { border-color: transparent; }
  .launcher .ldiag { padding: 0 6px; color: var(--bx-muted, #A3A6B6); }
  .launcher .lgrey i { grid-column: 1 / -1; width: 72%; height: 10px; border-radius: var(--bx-radius, 2px); background: var(--bx-border, #33353F); }
  .launcher .lgrey:nth-child(2) i { width: 54%; }
  @container recent (max-width: 520px) { .launcher .lopen .ln { display: none; } }
  @container recent (max-width: 440px) { .launcher .lopen .la { display: none; } }
  @container recent (max-width: 290px) { .launcher .ldiag { display: none; } }
  @container recent (max-width: 230px) { .launcher .lopen .lg { display: none; } }

  /* the hand-off: whose words these are stands above what scrolls */
  .launcher.lhandoff { container: none; display: flex; flex-direction: column; position: absolute; inset: 0; z-index: 25; overflow: hidden; scrollbar-gutter: auto; }
  .launcher .lfixed { flex: none; display: grid; grid-template-columns: minmax(0, 1fr); gap: 4px; padding: 8px 12px 6px; border-bottom: 1px solid var(--bx-border, #33353F); }
  .launcher .lfrom b { color: var(--bx-text, #E9EAF0); }
  .launcher .lscroll { flex: 1; min-height: 0; }
  .launcher .ldraft { display: grid; grid-template-columns: minmax(0, 1fr); gap: 4px; min-width: 0; }
  .launcher .ltext { box-sizing: border-box; max-height: clamp(30px, 36cqh, 240px); overflow: hidden auto; padding: 6px 9px; white-space: pre-wrap; overflow-wrap: anywhere;
    border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); background: var(--bx-panel-2, #262730); color: var(--bx-text, #E9EAF0); }
  .launcher .lpretty { border: 0; background: none; padding: 0; cursor: pointer; color: var(--bx-link, #8C9BFF); font: inherit; letter-spacing: inherit; }
  .launcher .lpretty:hover { text-decoration: underline; }

  /* the pane's size: two columns from about 720 px (the default window's, 697 px, holds it all in one); a low pane's edges are thinner, a narrow one's buttons their icon */
  @container start (min-width: 714px) {
    .lgrid:not(.one):not(:has(> .lside.bare > bx-agent-jobs[empty])) { grid-template-columns: minmax(0, 1.2fr) minmax(0, 1fr); }
    .launcher .ltext { max-height: max(48px, calc(100cqh - 40px)); }
    .launcher .lvm .lslow { display: inline; }
  }
  @container start (max-width: 300px) { .launcher .lin, .launcher .lvm bx-icon { display: none; } .launcher .ltop { flex-wrap: wrap; gap: 0 8px; } .launcher .lhead { flex-basis: 0; } .launcher .ltarget { order: 1; flex-basis: 100%; max-width: 100%; } }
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
    .launcher .lcard, .launcher .lghost { padding-top: 2px; padding-bottom: 2px; }
  }
  /* a finger's rows */
  @media (pointer: coarse) {
    .launcher .lrow { min-height: 40px; }
    .launcher .lresume, .launcher .lvm, .launcher .lact { height: 32px; }
    .launcher .lhidden > summary { min-height: 32px; }
  }
`;
