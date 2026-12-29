/**
 * frame-ide-view.js — the tile window's body as an IDE (D202). `f` is the
 * BxFrame; this reads its state (f._ide, the layout — web/frame-ide.js —
 * and f._sessions) and sets it.
 *
 * Down the left, the tool strip: Files, Changes and PRs open their list in
 * the side panel beside the panes (one at a time; again closes it); Assist
 * opens the tile's Assistant (D287) as a tab, split to the right of the pane
 * in focus the first time (openAssist; also a file's head and Ctrl/Cmd+L in
 * the editor, which adds the selection to the next message), and a tab a
 * list or the assistant opens goes beside it, never over it (openAway);
 * Deploy opens the tile's Deployments as a tab (on an xbind with tile
 * deployments); Runtime, at the bottom, opens the tile's Runtime as a tab
 * (D388: <bx-tile-runtime>, its picks kept in the window pref as
 * `runtime`); Logs, under it, opens the logs dock along the bottom.
 * Each tool is its glyph and one word under it (the glyph alone in a narrow
 * window, where the side panel opens over the panes).
 *
 * The panes fill the rest: each its own tab strip — sessions (shells and
 * coding agents), files, changes, change proposals, Deployments — with +
 * for a new session there, and split right / split down / close. A tab
 * from a list (a file, a commit, a proposal) opens in the focused pane: the
 * one last clicked or typed in; a tab already open shows where it is.
 * Tabs drag: onto another pane's middle to move there, onto a pane's right
 * or bottom edge to split it. Dividers drag (and take the arrow keys);
 * a double-click evens them. An empty pane shows the start screen
 * (frame-start.js).
 *
 * The sessions never move in the DOM: a <bx-terminal> or <bx-agent> lives
 * in one layer over the panes (the stage), keyed by session, in an order
 * that never changes (by key), and is placed over the body of the pane
 * whose active tab it is — hidden otherwise. A tab moved to another pane, a
 * split, a divider dragged: the element only changes its box, so a shell
 * keeps its scrollback and an agent its scroll position. The logs dock's
 * <bx-logs> is mounted once and hidden while the dock is shut.
 *
 * The status bar under it all is frame-status.js. The lists and views the
 * tools open are their own modules, loaded when first wanted:
 * code-tree.js (<bx-code-tree>, <bx-code-changes>), code-view.js
 * (<bx-code-view>, <bx-code-diff>), pr-panels.js (<bx-pr-list>,
 * <bx-pr-view>), assist/panel.js (<bx-assist>), bx-tile-runtime.js
 * (<bx-tile-runtime>); a list asks for a tab with
 * `bx-open-tab` {ref}. The code tools read the tile's files (codeTileOf):
 * a deployment's frame (src "apps/x+dev") reads its tile's work tree, as a
 * window showing a deployment does.
 */
import { html, css, nothing, repeat } from 'lit';
import '/vendor/bx-icons.js';
import { dragPointer, clampBox } from '/vendor/bx-kit.js';
import { resumeHistory, restartAgent, goesOnTab, openPast } from '/vendor/frame-launcher.js';
import { launcher, handoff, messageAgain } from '/vendor/frame-start.js';
import { hasLayout } from '/vendor/frame-deploy.js';
import { sessionTarget } from '/vendor/deploy-state.js';
import { layoutToPref, uid, standsFor } from '/vendor/term-sessions.js';
import * as M from '/vendor/frame-ide.js';
import { statusBar, labelOf } from '/vendor/frame-status.js';
import { homeRefused } from '/vendor/frame-home.js';
import { buffersFor } from '/vendor/code-buffers.js';
import { assistHost, registerInline } from '/vendor/frame-assist.js';
import { infoFor } from '/vendor/frame-info.js';
import { importEditable } from '/vendor/frame-import.js';
import { tabNeeds } from '/vendor/frame-agent-note.js';
import { isSeveral, listWords } from '/vendor/several.js';
import { tileWindow, addTilesTo } from '/vendor/frame-several.js';
import { tabMenu, isMenuKey } from '/vendor/agent-trace.js'; // a tab's menu: Rename, Diagnose context (D355), End session or Close

const SHEET = typeof matchMedia === 'function' ? matchMedia('(max-width: 820px)') : { matches: false };
const TAB_H = 29; // a pane's tab strip: 28 px and its edge

// ---- the panels' modules, loaded when first wanted ----
const MODS = { tree: '/vendor/code-tree.js', view: '/vendor/code-view.js', prs: '/vendor/pr-panels.js', assist: '/vendor/assist/panel.js', jobs: '/vendor/bx-agent-jobs.js', runtime: '/vendor/bx-tile-runtime.js' };
const loaded = new Set();
function need(f, m) {
  if (m === 'view') registerInline(); // the editor's Ctrl/Cmd+K, once a page (frame-assist.js)
  if (loaded.has(m)) return;
  loaded.add(m);
  import(MODS[m]).then(() => f.requestUpdate(), () => setTimeout(() => loaded.delete(m), 30000)); // failed: asked again later, not on every render
}
const modOf = (ref) => (ref === 'assist' ? 'assist' : ref === 'jobs' ? 'jobs' : ref === 'runtime' ? 'runtime' : ref.startsWith('pr:') ? 'prs' : /^[fwc]:/.test(ref) ? 'view' : null);
const ASSIST = 'assist';

// codeTileOf(f): the tile the window's code tools read — f.src, or for a
// deployment's frame (<bx-frame src="apps/x+dev">) its tile, whose work tree
// the window's code is (docs/tile-deployments.md: a window showing a
// deployment keeps the tile's terminal, code, logs and proposals); null
// while a src with a '+' is still being resolved.
export function codeTileOf(f) {
  const src = f.src || '';
  if (!src.includes('+')) return src;
  if (f._codeFor !== src) {
    f._codeFor = src;
    f._codeTile = null;
    infoFor(src).then((i) => (i?.deployment ? i.path : src), () => src).then((t) => {
      if (f._codeFor === src) { f._codeTile = t; f.requestUpdate(); }
    });
  }
  return f._codeTile;
}

// ---- the layout's state on the frame ----
const set = (f, ide) => { if (ide !== f._ide) f._ide = ide; };
const refOf = (t) => `s:${t.ref}`;
const sessionAt = (f, ref) => f._sessions.findIndex((t) => refOf(t) === ref);
// other tabs than sessions: they keep the window open when its last session goes
export const ideHasTabs = (f) => M.allTabs(f._ide).some((r) => !M.isSession(r));

// ideSync(f): before each render where the sessions or the session in view
// changed — every session has a ref, the layout holds every session (a new
// one in the focused pane), and the session in view shows in its pane.
export function ideSync(f) {
  if (f._sessions.some((t) => !t.ref)) f._sessions = f._sessions.map((t) => (t.ref ? t : { ...t, ref: uid() }));
  const refById = new Map(f._sessions.filter((t) => t.id).map((t) => [t.id, refOf(t)]));
  const after = {}; // a sub-agent's tab goes after its parent's (D345)
  for (const t of f._sessions) if (t.parent && refById.has(t.parent)) after[refOf(t)] = refById.get(t.parent);
  let ide = M.sync(f._ide, f._sessions.map(refOf), undefined, after);
  const cur = f._sessions[f._active];
  if (cur && cur.key !== f._ideShown) {
    f._ideShown = cur.key;
    const r = refOf(cur), at = M.paneOf(ide, r);
    if (at && ide.panes[at].active !== r) ide = { ...M.activate(ide, at, r), focus: ide.focus };
  }
  set(f, ide);
}

// ideRestore(f, w): the window pref's layout (its `ide`, else an older
// frame's fields), fitted to the sessions the server lists now.
export function ideRestore(f, w) {
  const ide = M.fromPref(w?.ide, (id) => f._sessions.find((t) => standsFor(t, id))?.ref ?? null) ?? M.fromLegacy(w);
  f._ide = M.sync(ide, f._sessions.filter((t) => t.ref).map(refOf));
  f._ideShown = f._sessions[f._active]?.key;
  f._rtPref = M.runtimePref(w?.runtime); // the Runtime tab's picks (D388)
}

// idePref(f): the layout part of the window pref — the fields older frames
// read, and `ide` (sessions by server id; one without an id isn't saved).
export function idePref(f) {
  const idOf = (r) => f._sessions.find((t) => refOf(t) === r)?.id || null;
  const rt = M.runtimePref(f._rtPref);
  return { ...layoutToPref(M.legacyOf(f._ide)), ide: M.toPref(f._ide, idOf), ...(rt ? { runtime: rt } : {}) };
}

// ---- what the frame and its menus do ----

// a session chosen in a pane is the session in view (the status bar's)
function choose(f, ref) {
  const i = sessionAt(f, ref);
  if (i >= 0 && i !== f._active) f._setActive(i);
}
// a narrow window's side panel lies over the panes: a click in a pane shuts it
const unveil = (f) => { if (f._narrow && f._ide.side) set(f, M.setSide(f._ide, null)); };
export function focusPane(f, id) {
  unveil(f);
  set(f, M.focusPane(f._ide, id));
  const a = f._ide.panes[id]?.active;
  if (a && M.isSession(a)) choose(f, a);
}
export function activateTab(f, id, ref) {
  unveil(f);
  set(f, M.activate(f._ide, id, ref));
  if (M.isSession(ref)) choose(f, ref);
}
// openRef(f, ref, pane?): a tab opens (or shows where it is) — in `pane`, or
// the one in focus unless that shows the Assistant: then beside it.
export function openRef(f, ref, pane) {
  const m = modOf(ref);
  if (m) need(f, m);
  set(f, pane || M.isSession(ref) || ref === ASSIST ? M.openTab(f._ide, ref, pane) : M.openAway(f._ide, ref, ASSIST));
  if (M.isSession(ref)) choose(f, ref);
}

// openAssist(f, {path, selection}): the Assistant (D287) — split to the
// right of the pane in focus the first time, shown and focused after; a
// selection (Ctrl/Cmd+L in the editor) goes with the next message.
export function openAssist(f, detail = {}) {
  unveil(f);
  need(f, 'assist');
  set(f, M.openBeside(f._ide, ASSIST));
  const sel = detail?.selection, path = detail?.path, t0 = Date.now();
  customElements.whenDefined('bx-assist').then(() => f.updateComplete).then(() => {
    const el = f.renderRoot?.querySelector('bx-assist');
    if (!el) return;
    // the message box takes the keyboard — unless the panel took long to load
    // the first time, and the person has typed on meanwhile
    const focus = Date.now() - t0 < FOCUS_WITHIN;
    if (path && sel && String(sel.text || '').trim()) el.addContext({ path, selection: sel }, { focus });
    else if (focus) el.focus();
  });
}
const FOCUS_WITHIN = 1500;
function closeRef(f, ref) {
  if (M.isSession(ref)) { const i = sessionAt(f, ref); if (i >= 0) f._closeTerm(i); return; }
  set(f, M.closeTab(f._ide, ref));
  if (!f._sessions.length && !ideHasTabs(f)) f._termOpen = false;
}
export function splitPane(f, id, dir) { set(f, M.split(f._ide, id, dir)); }
export function closePane(f, id) { set(f, M.closePane(f._ide, id)); }
export function dropTab(f, ref, to, zone) { set(f, M.drop(f._ide, ref, to, zone)); }

// a narrow window widens when a panel opens beside the panes (as before
// D202): one at its default width (bx-frame's 784 px) is narrow
function widen(f) {
  if (SHEET.matches || !f._pop || f._pop.w >= 800) return;
  const box = { ...f._popBox(), w: 960 };
  f._setPopBox(f._bounds() ? box : clampBox(box));
  f._saveTerm(); f._popChanged();
}
export function sideTool(f, tool, force = false) {
  const side = force || f._ide.side !== tool ? tool : null;
  if (side) { need(f, side === 'prs' ? 'prs' : 'tree'); widen(f); }
  set(f, M.setSide(f._ide, side));
}
export function dock(f, open) {
  if (open) f._dockMounted = true;
  set(f, M.setDock(f._ide, open));
}
function tool(f, id) {
  if (id === ASSIST) openAssist(f);
  else if (id === 'deploy') openRef(f, 'deploy');
  else if (id === 'jobs') openRef(f, 'jobs');
  else if (id === 'runtime') openRef(f, 'runtime');
  else if (id === 'logs') dock(f, !f._ide.dock.open);
  else sideTool(f, id);
}

// openLayout(f, layout): what open(layout) shows — the values the shell's
// tile menu has always passed: 'term' the session in view, 'code' (and
// 'split') the Files list, 'logs' the dock, 'prs' the proposals and the
// newest open one, 'deployments' the Deployments tab, 'runtime' the Runtime tab.
export function openLayout(f, layout) {
  const l = layout === 'split' ? 'code' : layout;
  if (l === 'code') sideTool(f, 'files', true);
  else if (l === 'logs') dock(f, true);
  else if (l === 'deployments') openRef(f, 'deploy');
  else if (l === 'jobs') openRef(f, 'jobs'); // the person's scheduled jobs (D346)
  else if (l === 'runtime') openRef(f, 'runtime'); // the tile's Runtime (D388)
  else if (l === 'prs') {
    sideTool(f, 'prs', true);
    fetch(`/api/xbin/code/prs?target=${encodeURIComponent(codeTileOf(f) || f.src)}&state=open`).then((r) => (r.ok ? r.json() : {}))
      .then((d) => { const n = Math.max(0, ...(d.prs || []).filter((p) => !p.state || p.state === 'open').map((p) => p.number | 0)); if (n) openRef(f, `pr:${n}`); }).catch(() => { });
  } else if (l === 'term') {
    const cur = f._sessions[f._active], r = cur && refOf(cur), at = r && M.paneOf(f._ide, r);
    if (at) activateTab(f, at, r);
  }
}

// ideLayout(f): the layout as the names open() takes (the test surface's
// `layout`): the Deployments tab in view, else the side panel's, the dock,
// or the terminal.
export function ideLayout(f) {
  const ide = f._ide, a = ide.panes[ide.focus]?.active;
  if (a === 'deploy') return 'deployments';
  if (a === 'jobs') return 'jobs';
  if (a === 'runtime') return 'runtime';
  if (ide.side === 'files' || ide.side === 'changes') return 'code';
  if (ide.side === 'prs') return 'prs';
  return ide.dock.open ? 'logs' : 'term';
}

// ---- drawing ----

const pct = (v) => `${(v * 100).toFixed(4)}%`;
// a pane's box in the panes' area: a pixel's gap to the pane before it
function box(r, top = 0) {
  const gx = r.x > 1e-6 ? 1 : 0, gy = r.y > 1e-6 ? 1 : 0;
  return `left:calc(${pct(r.x)} + ${gx}px); top:calc(${pct(r.y)} + ${gy + top}px); width:calc(${pct(r.w)} - ${gx}px); height:calc(${pct(r.h)} - ${gy + top}px)`;
}
const base = (p) => p.slice(p.lastIndexOf('/') + 1) || p;

// what a tab says: its glyph, its words, its tooltip
function tabInfo(f, ref) {
  if (M.isSession(ref)) {
    const t = f._sessions[sessionAt(f, ref)];
    const name = !t ? '…' : labelOf(f, t);
    const byAgent = t?.origin === 'agent'; // the person's workspace agent opened it (D229)
    // a sub-agent (D345) leads with ↳ after its parent's tab; what waits for the person — it, or a sub-agent of it — says so
    const sub = !!t?.parent, needs = t?.id && !t.ended ? tabNeeds(f, t.id) : '';
    return { label: name, icon: t?.kind === 'agent' ? 'agent' : 'terminal', ended: !!t?.ended, sub,
      note: needs ? 'needs you' : byAgent ? 'your agent' : undefined, mark: needs ? 'bx-needs-you' : '',
      title: `${name}${t?.ended ? ' (ended)' : ''}${byAgent ? ' — started by your agent' : ''}${sub ? ' — a sub-agent of another session here' : ''}${needs === 'child' ? ' — a sub-agent of it needs you' : needs ? ' — it needs you' : ''} — double-click to rename, right-click for its menu; drag to another pane, or to a pane's edge to split${isSeveral(t) ? `\n${listWords(t.tiles)}` : ''}` };
  }
  if (ref.startsWith('f:')) {
    // the editor's word for a file that needs a look: unsaved, saving, conflict, not saved, proposed (D286);
    // a proposal still waiting for its editor to open is proposed too
    const reg = buffersFor(codeTileOf(f) || f.src), p = ref.slice(2);
    const note = reg.get(p)?.info().note || (reg.waiting(p) ? 'proposed' : undefined);
    return { label: base(p), icon: 'file', note, title: note ? `${p} — ${note}` : p };
  }
  if (ref === ASSIST) return { label: 'Assistant', icon: 'chat', title: 'Assistant: ask about this tile\'s code, or for a change you accept in the editor' };
  if (ref.startsWith('w:')) return { label: base(ref.slice(2)), icon: 'diff', note: 'changes', title: `${ref.slice(2)} — changes not yet committed` };
  if (ref.startsWith('c:')) return { label: ref.slice(2, 9), icon: 'diff', title: `commit ${ref.slice(2)}` };
  if (ref.startsWith('pr:')) return { label: `#${ref.slice(3)}`, icon: 'branch', title: `change proposal #${ref.slice(3)}` };
  if (ref === 'jobs') return { label: 'Scheduled', icon: 'clock', title: 'your scheduled jobs on this tile: prompts xbin Agent runs here on a schedule' };
  if (ref === 'runtime') return { label: 'Runtime', icon: 'gauge', title: "this tile's runtime: its use over time, its processes, who calls it and its limits" };
  return { label: 'Deployments', icon: 'deploy', title: "this tile's deployments" };
}

// a non-session tab's view
function view(f, ref) {
  // the active session's target as a property, so the panel's Dev API tag follows it
  if (ref === 'deploy') return html`<bx-deployments component=${f.src} .frame=${f} .target=${sessionTarget(f._sessions[f._active])}></bx-deployments>`;
  const src = codeTileOf(f);
  if (ref === 'jobs' && src) {
    // a run's session — live, or in history — opens here, as a tab (D346)
    return html`<bx-agent-jobs tile=${src} open=${f._jobOpen || ''} @bx-agent-jobs-session=${(e) => {
      if (e.detail?.tile === src && e.detail?.session) { e.preventDefault(); f.open({ session: e.detail.session }); }
    }}></bx-agent-jobs>`;
  }
  if (!src) return nothing; // a deployment's frame, its tile not known yet
  // the tile's Runtime (D388): a pick of its range or unit is kept in the window pref
  if (ref === 'runtime') {
    return html`<bx-tile-runtime tile=${src} .pref=${f._rtPref || null} @bx-runtime-pref=${(e) => {
      e.stopPropagation();
      f._rtPref = M.runtimePref(e.detail);
      f._saveTerm();
    }}></bx-tile-runtime>`;
  }
  if (ref.startsWith('f:')) return html`<bx-code-view component=${src} path=${ref.slice(2)} assist></bx-code-view>`;
  if (ref.startsWith('w:')) return html`<bx-code-diff component=${src} rev="" path=${ref.slice(2)}></bx-code-diff>`;
  if (ref.startsWith('c:')) return html`<bx-code-diff component=${src} rev=${ref.slice(2)}></bx-code-diff>`;
  if (ref.startsWith('pr:')) return html`<bx-pr-view target=${src} n=${ref.slice(3)} .ask=${(spec) => f._ask(spec)}></bx-pr-view>`;
  if (ref === ASSIST) return html`<bx-assist component=${src} .host=${assistHost(src)}></bx-assist>`;
  return nothing;
}

function tabTpl(f, id, p, ref, on = p.active === ref) {
  const info = tabInfo(f, ref);
  const i = M.isSession(ref) ? sessionAt(f, ref) : -1;
  return html`<div class=${`ptab${on ? ' on' : ''}${info.ended ? ' ended' : ''}${info.sub ? ' sub' : ''}${info.mark ? ' ' + info.mark : ''}`} role="tab" aria-selected=${on ? 'true' : 'false'}
      tabindex=${on ? '0' : '-1'} draggable="true" title=${info.title} data-ref=${ref}
      @click=${() => activateTab(f, id, ref)}
      @keydown=${(e) => tabKey(f, e, id, p, ref)}
      @dblclick=${() => { if (i >= 0) f._renameTerm(i); }}
      @contextmenu=${(e) => tabMenu(f, e, ref, tabActs(f, info))}
      @auxclick=${(e) => { if (e.button === 1) { e.preventDefault(); closeRef(f, ref); } }}
      @dragstart=${(e) => dragStart(f, e, ref, id)} @dragend=${() => dragEnd(f)}>
    ${info.sub ? html`<span class="sublead" aria-hidden="true">↳</span>` : nothing}<bx-icon name=${info.icon}></bx-icon><span class="lbl">${info.label}</span>${info.note ? html`<span class="note" data-note=${info.mark ? 'needs' : nothing}>${info.note}</span>` : nothing}
    <button class="tabx" aria-label=${`close ${info.label}`} title=${i >= 0 ? (info.ended ? 'dismiss (the session has ended)' : 'end this session') : 'close'}
      @click=${(e) => { e.stopPropagation(); closeRef(f, ref); }}><bx-icon name="xmark"></bx-icon></button>
  </div>`;
}

// what a tab's menu does (agent-trace.js tabMenu): the window's own rename and close
const tabActs = (f, info) => ({ rename: (i) => f._renameTerm(i), close: (r) => closeRef(f, r), label: info.label, addTiles: (i, at) => addTilesTo(f, i, at) });

// a tab strip's keys (the ARIA tabs pattern): ←/→, Home and End move along
// it, choosing as they go; Enter or Space chooses; the menu key (Shift+F10) opens the tab's menu
function tabKey(f, e, id, p, ref) {
  if (isMenuKey(e)) return tabMenu(f, e, ref, tabActs(f, tabInfo(f, ref)));
  const i = p.tabs.indexOf(ref);
  const to = { ArrowLeft: i - 1, ArrowRight: i + 1, Home: 0, End: p.tabs.length - 1 }[e.key];
  if (e.key === 'Enter' || e.key === ' ') activateTab(f, id, ref);
  else if (to !== undefined && p.tabs[to]) {
    activateTab(f, id, p.tabs[to]);
    f.updateComplete.then(() => [...f.renderRoot.querySelectorAll(`.pane[data-pane="${id}"] .ptab`)].find((el) => el.dataset.ref === p.tabs[to])?.focus());
  } else return;
  e.preventDefault();
}

function paneTpl(f, r, n) {
  const id = r.id, p = f._ide.panes[id], focus = f._ide.focus === id, sheet = SHEET.matches;
  const a = p.active;
  // the phone sheet shows the focused pane alone (ideBody): its strip holds
  // every pane's tabs, each choosing its own pane, so none is out of reach
  const tabs = sheet && n === 1 && M.leaves(f._ide.tree).length > 1
    ? M.leaves(f._ide.tree).flatMap((pid) => f._ide.panes[pid].tabs.map((ref) => tabTpl(f, pid, f._ide.panes[pid], ref, pid === id && a === ref)))
    : p.tabs.map((ref) => tabTpl(f, id, p, ref));
  return html`<section class=${`pane${focus ? ' focus' : ''}`} style=${box(r)} data-pane=${id} @pointerdown=${() => focusPane(f, id)}>
    <div class="ptabs" @dragover=${(e) => over(f, e, id, 'c')} @drop=${(e) => dropOn(f, e, id, 'c')}>
      <div class="strip" role="tablist" aria-label="tabs" @wheel=${scrollStrip}>${tabs}</div>
      <button class="ib" title="new session here: Bash or a coding agent" aria-label="new session"
        @click=${(e) => { focusPane(f, id); f._openLauncher(e); }}><bx-icon name="plus"></bx-icon></button>
      <span class="grow"></span>
      ${sheet ? nothing : html`
        <button class="ib" title="split right" aria-label="split right" @click=${() => splitPane(f, id, 'row')}><bx-icon name="split"></bx-icon></button>
        <button class="ib down" title="split down" aria-label="split down" @click=${() => splitPane(f, id, 'col')}><bx-icon name="split"></bx-icon></button>`}
      ${n > 1 ? html`<button class="ib" title="close this pane (its tabs move to the pane beside it)" aria-label="close this pane"
        @click=${() => closePane(f, id)}><bx-icon name="minus"></bx-icon></button>` : nothing}
    </div>
    <div class="pbody" @bx-import-editable=${(e) => { e.stopPropagation(); importEditable(f); }}>${!a ? launcher(f, id, () => focusPane(f, id)) : M.isSession(a) ? nothing : view(f, a)}</div>
  </section>`;
}

// the session a tab's element is told: never a listing's guess (term-sessions.js
// tabsFrom) — it is starting its own, and says which (bx-session)
const told = (t) => (t.id && !t.guess ? t.id : nothing);

// the stage: every session, in one stable order, over its pane's body
function stage(f, placed) {
  const order = [...f._sessions].sort((a, b) => (a.key < b.key ? -1 : a.key > b.key ? 1 : 0));
  return html`<div class="stage">${repeat(order, (t) => t.key, (t) => {
    const at = placed.get(refOf(t));
    const style = at ? `${box(at, TAB_H)}; display:${t.kind === 'agent' ? 'flex' : 'block'}` : 'display:none';
    const focus = () => { const id = M.paneOf(f._ide, refOf(t)); if (id) activateTab(f, id, refOf(t)); };
    return t.kind === 'agent'
      ? html`<bx-agent style=${style} data-key=${t.key} .ask=${(spec) => f._ask(spec)} @pointerdown=${focus} @focusin=${focus}
          component=${f.src} .tiles=${t.tiles || null} session=${told(t)} provider=${t.history ? nothing : (t.provider || nothing)} ?ended=${!!t.ended} ?restarting=${!!t.restarting} ?vm=${!!t.vm} ?home-ask=${!!t.homeAsk} .home=${t.home || null} ?by-agent=${t.origin === 'agent'}
          history=${t.history || nothing} resume=${t.resume || nothing} .draft=${t.draft || ''}
          @bx-session=${(ev) => f._gotSession(t.key, ev)}
          @bx-resume=${(ev) => resumeHistory(f, ev.detail, t.key)} @bx-new-agent=${(ev) => { ev.preventDefault(); const from = ev.detail.replace ? t.key : ''; f._startKind('agent', ev.detail.provider, { tiles: t.tiles }).then((ok) => { if (ok && from) f._closeTerm(from); }); }}
          @bx-open-terminal=${(ev) => f._signIn(ev)} @bx-agent-open=${(ev) => (ev.detail.past ? openPast(f, ev.detail.id) : f.open({ session: ev.detail.id }))}
          @bx-agent-restart=${(ev) => restartAgent(f, f._sessions.findIndex((s) => s.key === t.key), ev.detail?.tiles ? { tiles: ev.detail.tiles } : {}, { ...ev.detail, asked: () => messageAgain(f, t.key) })}
          @bx-agent-goes-on=${(ev) => goesOnTab(f, t.key, ev.detail.to)}
          @bx-session-tile-open=${(ev) => tileWindow(f, ev.detail.tile)}
          @bx-home-refused=${(ev) => homeRefused(f, t.key, ev)}
          @bx-exit=${() => f._endTab(t.key)}></bx-agent>`
      : html`<bx-terminal style=${style} data-key=${t.key} @pointerdown=${focus} @focusin=${focus}
          cwd=${f.src} session=${told(t)} net=${t.net || nothing} gpu=${t.gpu || 'none'} deployment=${t.deployment || nothing} api=${t.api === false ? '0' : '1'} vm=${t.vm ? '1' : '0'} run=${t.run || nothing} tiles=${t.tiles ? t.tiles.join('\n') : nothing} home=${t.homeAsk ? 'ask' : nothing} for=${t.for || nothing}
          @bx-session=${(ev) => f._gotSession(t.key, ev)}
          @bx-home-refused=${(ev) => homeRefused(f, t.key, ev)}
          @bx-exit=${() => f._closeTerm(t.key, true)}></bx-terminal>`;
  })}</div>`;
}

// ---- tab drag: the middle of a pane moves, its right or bottom edge splits ----
function dragStart(f, e, ref, from) {
  try { e.dataTransfer.setData('application/x-bx-tab', ref); e.dataTransfer.effectAllowed = 'move'; } catch { /* a synthetic event */ }
  // the drop zones appear after the drag began: a DOM change in dragstart itself ends it in Chrome
  setTimeout(() => { f._ideDrag = { ref, from }; f._ideOver = null; f.requestUpdate(); }, 0);
}
function dragEnd(f) { f._ideDrag = null; f._ideOver = null; f.requestUpdate(); }
function over(f, e, id, zone) {
  if (!f._ideDrag) return;
  e.preventDefault();
  const o = f._ideOver;
  if (!o || o.id !== id || o.zone !== zone) { f._ideOver = { id, zone }; f.requestUpdate(); }
}
function dropOn(f, e, id, zone) {
  const d = f._ideDrag;
  if (!d) return;
  e.preventDefault();
  dragEnd(f);
  dropTab(f, d.ref, id, zone);
}
function dropLayer(f, rs) {
  const o = f._ideOver, sheet = SHEET.matches;
  return html`<div class="dzl">${rs.map((r) => html`<div class="dzp" style=${box(r, TAB_H)}>
    ${o?.id === r.id ? html`<div class=${`dzhot ${o.zone}`}></div>` : nothing}
    <div class=${sheet ? 'dz all' : 'dz c'} @dragover=${(e) => over(f, e, r.id, 'c')} @drop=${(e) => dropOn(f, e, r.id, 'c')}></div>
    ${sheet ? nothing : html`<div class="dz r" @dragover=${(e) => over(f, e, r.id, 'r')} @drop=${(e) => dropOn(f, e, r.id, 'r')}></div>
      <div class="dz b" @dragover=${(e) => over(f, e, r.id, 'b')} @drop=${(e) => dropOn(f, e, r.id, 'b')}></div>`}
  </div>`)}</div>`;
}

// ---- dividers ----
function nodeAt(tree, path) { let n = tree; for (const c of path) n = n?.[c]; return n; }
function divTpl(f, d) {
  const r = nodeAt(f._ide.tree, d.path)?.r ?? 0.5, row = d.dir === 'row';
  const style = row ? `left:calc(${pct(d.x)} - 3px); top:${pct(d.y)}; width:7px; height:${pct(d.h)}`
    : `left:${pct(d.x)}; top:calc(${pct(d.y)} - 3px); width:${pct(d.w)}; height:7px`;
  return html`<div class=${`vd ${d.dir}`} style=${style} role="separator" tabindex="0" aria-orientation=${row ? 'vertical' : 'horizontal'}
    aria-label="resize the panes" aria-valuemin="10" aria-valuemax="90" aria-valuenow=${Math.round(r * 100)}
    title="drag to resize; double-click for half and half"
    @pointerdown=${(e) => divStart(f, e, d)} @keydown=${(e) => divKey(f, e, d, r)}
    @dblclick=${() => set(f, M.setRatio(f._ide, d.path, 0.5))}></div>`;
}
// The drag starts once the pointer moves (a shield up between a click's
// press and release would take the release, and the double-click would
// never reach the divider); until then the divider holds the pointer.
function divStart(f, e, d) {
  if (e.button !== 0) return;
  e.preventDefault();
  const bar = e.currentTarget, area = bar.parentElement.getBoundingClientRect(), x0 = e.clientX, y0 = e.clientY;
  const r0 = nodeAt(f._ide.tree, d.path)?.r ?? 0.5;
  const to = (ev) => {
    const v = d.dir === 'row' ? ((ev.clientX - area.left) / area.width - d.box.x) / d.box.w : ((ev.clientY - area.top) / area.height - d.box.y) / d.box.h;
    set(f, M.setRatio(f._ide, d.path, v));
  };
  try { bar.setPointerCapture(e.pointerId); } catch { /* not an active pointer */ }
  const done = () => { bar.removeEventListener('pointermove', move); bar.removeEventListener('pointerup', done); bar.removeEventListener('pointercancel', done); };
  const move = (ev) => {
    if (Math.abs(ev.clientX - x0) < 3 && Math.abs(ev.clientY - y0) < 3) return;
    done(); to(ev);
    dragPointer({ ev, cursor: d.dir === 'row' ? 'col-resize' : 'row-resize', onMove: to, onCancel: () => set(f, M.setRatio(f._ide, d.path, r0)) });
  };
  bar.addEventListener('pointermove', move);
  bar.addEventListener('pointerup', done);
  bar.addEventListener('pointercancel', done);
}
// ←/→ (↑/↓ for a horizontal one) move it 2 % (10 % with Shift), Home and End to either end
function divKey(f, e, d, r) {
  const step = e.shiftKey ? 0.1 : 0.02;
  const k = d.dir === 'row' ? { ArrowLeft: -step, ArrowRight: step } : { ArrowUp: -step, ArrowDown: step };
  let v;
  if (k[e.key] !== undefined) v = r + k[e.key];
  else if (e.key === 'Home') v = 0;
  else if (e.key === 'End') v = 1;
  else return;
  e.preventDefault();
  set(f, M.setRatio(f._ide, d.path, v));
}

// ---- the dock ----
function dockStart(f, e) {
  if (e.button !== 0) return;
  e.preventDefault();
  const y0 = e.clientY, h0 = f._ide.dock.h, max = Math.max(120, (e.currentTarget.parentElement.getBoundingClientRect().height || 600) - 120);
  dragPointer({ ev: e, cursor: 'row-resize', onMove: (ev) => set(f, M.setDock(f._ide, true, Math.min(max, h0 - (ev.clientY - y0)))),
    onCancel: () => set(f, M.setDock(f._ide, true, h0)) });
}
function dockTpl(f) {
  if (!f._dockMounted && !f._ide.dock.open) return nothing;
  f._dockMounted = true;
  const open = f._ide.dock.open;
  return html`<div class="hdiv" style=${open ? '' : 'display:none'} role="separator" aria-orientation="horizontal" aria-label="resize the logs"
      title="drag to resize" @pointerdown=${(e) => dockStart(f, e)}></div>
    <div class="dock" ?inert=${!!f._handoff} style=${open ? `height:${f._ide.dock.h}px` : 'display:none'}>
      <div class="dhead"><bx-icon name="list"></bx-icon><span>Logs</span><span class="sub">the backend's output, read-only</span><span class="grow"></span>
        <button class="ib" title="hide the logs" aria-label="hide the logs" @click=${() => dock(f, false)}><bx-icon name="chevron-down"></bx-icon></button></div>
      <bx-logs component=${f.src}></bx-logs>
    </div>`;
}

// ---- the tool strip and the side panel ----
const SIDE_TITLE = { files: 'Files', changes: 'Changes', prs: 'Change proposals' };
function toolsTpl(f) {
  const ide = f._ide, focusA = ide.panes[ide.focus]?.active;
  const t = (id, label, icon, title, on, badge) => html`<button class=${`tool${on ? ' on' : ''}`} title=${title}
      aria-label=${badge ? `${label} (${badge})` : label} aria-pressed=${on ? 'true' : 'false'} @click=${() => tool(f, id)}>
    <bx-icon name=${icon}></bx-icon><span class="tl">${label}</span>${badge ? html`<span class="badge">${badge}</span>` : nothing}</button>`;
  return html`<nav class="tools" aria-label="tools">
    ${t('files', 'Files', 'folder', "Files — the tile's code; a file opens in the focused pane", ide.side === 'files')}
    ${t('changes', 'Changes', 'diff', 'Changes — not yet committed, and the history', ide.side === 'changes')}
    ${t('prs', 'PRs', 'branch', "Change proposals — patches other tiles' agents suggested for this one", ide.side === 'prs', f._prCount || 0)}
    ${t(ASSIST, 'Assist', 'chat', 'Assistant — ask about the code, or for a change you accept in the editor', focusA === ASSIST)}
    ${hasLayout(f) ? t('deploy', 'Deploy', 'deploy', "Deployments — this tile's", focusA === 'deploy') : nothing}
    ${t('jobs', 'Scheduled', 'clock', 'Scheduled — your prompts xbin Agent runs here on a schedule', focusA === 'jobs')}
    <span class="grow"></span>
    ${t('runtime', 'Runtime', 'gauge', "Runtime — this tile's use over time, its processes, who calls it and its limits", focusA === 'runtime')}
    ${t('logs', 'Logs', 'list', "Logs — the backend's output, along the bottom", ide.dock.open)}
  </nav>`;
}
function sideTpl(f) {
  const s = f._ide.side;
  if (!s) return nothing;
  const onOpen = (e) => {
    e.stopPropagation();
    const ref = e.detail?.ref;
    if (typeof ref !== 'string' || !/^(?:[fwc]:.|pr:\d)/.test(ref)) return;
    openRef(f, ref);
    if (f._narrow) sideTool(f, null, true);
  };
  return html`<aside class=${`side${f._narrow ? ' over' : ''}`} aria-label=${SIDE_TITLE[s]} @bx-open-tab=${onOpen}
      @bx-pr-count=${(e) => { f._prCount = e.detail?.n | 0; }}>
    <div class="shead"><span>${SIDE_TITLE[s]}</span><span class="grow"></span>
      <button class="ib" title="hide the panel" aria-label="hide the panel" @click=${() => sideTool(f, null, true)}><bx-icon name="chevron-left"></bx-icon></button></div>
    <div class="sbody">${!codeTileOf(f) ? nothing : s === 'files' ? html`<bx-code-tree component=${codeTileOf(f)}></bx-code-tree>`
      : s === 'changes' ? html`<bx-code-changes component=${codeTileOf(f)}></bx-code-changes>`
      : html`<bx-pr-list target=${codeTileOf(f)}></bx-pr-list>`}</div>
  </aside>`;
}

// revealTabs(f): after a render, each pane's strip scrolls its active tab
// into view — only when that pane's active tab changed (or the pane is new),
// so a strip the person scrolled by hand stays where they put it: a press on
// a tab scrolled into view must land on it (the window re-renders on every
// press, as it comes to the front).
export function revealTabs(f) {
  const shown = (f._ideRevealed ??= new Map());
  for (const pane of f.renderRoot?.querySelectorAll('.pane[data-pane]') ?? []) {
    const id = pane.dataset.pane, strip = pane.querySelector('.ptabs .strip'), on = strip?.querySelector('.ptab.on');
    if (!on || shown.get(id) === on.dataset.ref) continue;
    shown.set(id, on.dataset.ref);
    const s = strip.getBoundingClientRect(), t = on.getBoundingClientRect();
    if (t.left < s.left) strip.scrollLeft -= s.left - t.left;
    else if (t.right > s.right) strip.scrollLeft += t.right - s.right;
  }
}

const scrollStrip = (e) => {
  const s = e.currentTarget;
  if (s.scrollWidth <= s.clientWidth + 1 || Math.abs(e.deltaX) >= Math.abs(e.deltaY)) return;
  s.scrollLeft += e.deltaY;
  e.preventDefault();
};

// The window's open files (code-buffers.js, D286): a proposal for a file
// opens its tab here, the tabs' words follow the editor's, and a file whose
// tab closed is written out and let go once no view shows it.
function bindBuffers(f) {
  const tile = codeTileOf(f);
  if (!tile) return;
  const reg = buffersFor(tile);
  if (f._bufReg !== reg) {
    f._bufOff?.();
    f._bufReg = reg;
    // a proposal's file opens beside the Assistant (openRef); false: it couldn't (the window has no room)
    reg.setOpener((path) => {
      if (!f.isConnected || f._bufReg !== reg) return false;
      openRef(f, `f:${path}`);
      return !!M.paneOf(f._ide, `f:${path}`);
    });
    const off = reg.on('change', () => { if (!f.isConnected || f._bufReg !== reg) off(); else f.requestUpdate(); });
    f._bufOff = off;
  }
  reg.hold(M.allTabs(f._ide).filter((r) => r.startsWith('f:')).map((r) => r.slice(2)));
}

// ideBody(f): everything under the title bar. The hand-off (a new session's
// start screen with somebody else's words) lies over the panes and the dock,
// which can't be reached under it; where a side panel would lie over the
// hand-off (a narrow window) it waits, whole, until the panel is shut.
export function ideBody(f) {
  const ide = f._ide;
  bindBuffers(f);
  for (const ref of M.allTabs(ide)) { const m = modOf(ref); if (m) need(f, m); }
  if (ide.side) need(f, ide.side === 'prs' ? 'prs' : 'tree');
  let { panes, dividers } = M.rects(ide.tree);
  // the phone sheet has no splits: a layout split on a wider screen shows its
  // focused pane alone, the whole width (the layout itself is kept)
  if (SHEET.matches && panes.length > 1) { panes = [{ id: ide.focus, x: 0, y: 0, w: 1, h: 1 }]; dividers = []; }
  const placed = new Map();
  for (const r of panes) { const a = ide.panes[r.id]?.active; if (a && M.isSession(a)) placed.set(a, r); }
  const ordered = [...panes].sort((a, b) => Number(a.id.slice(1)) - Number(b.id.slice(1))); // a stable DOM order: a pane's view never moves
  // the editor's Ctrl/Cmd+L and a file's Assistant button (bx-assist-open)
  return html`<div class=${`ide${f._narrow ? ' narrow' : ''}`} @bx-assist-open=${(e) => openAssist(f, e.detail || {})}>
      ${toolsTpl(f)}${sideTpl(f)}
      <div class="center" @pointerdown=${() => { if (f._handoff) unveil(f); }}>
        <div class="panes" ?inert=${!!f._handoff}>
          ${repeat(ordered, (r) => r.id, (r) => paneTpl(f, r, panes.length))}
          ${stage(f, placed)}
          ${dividers.map((d) => divTpl(f, d))}
          ${f._ideDrag ? dropLayer(f, panes) : nothing}
        </div>
        ${dockTpl(f)}
        ${f._narrow && ide.side ? nothing : handoff(f)}
      </div>
    </div>
    ${statusBar(f)}`;
}

// the test surface's `ide` (frame-testapi.js)
export function ideTestApi(f) {
  return {
    get panes() {
      const { panes } = M.rects(f._ide.tree);
      return panes.map((r) => ({ id: r.id, tabs: [...f._ide.panes[r.id].tabs], active: f._ide.panes[r.id].active, focus: f._ide.focus === r.id, rect: { x: r.x, y: r.y, w: r.w, h: r.h } }));
    },
    get focus() { return f._ide.focus; },
    focusPane: (id) => focusPane(f, id),
    get side() { return f._ide.side; },
    get dock() { return { ...f._ide.dock }; },
    get tree() { return JSON.parse(JSON.stringify(f._ide.tree)); },
    get runtimePref() { return M.runtimePref(f._rtPref); }, // the Runtime tab's picks, as the window pref keeps them (D388)
    openTool: (id) => tool(f, id),
    openFile: (path) => openRef(f, `f:${path}`),
    openAssist: (detail) => openAssist(f, detail || {}),
    open: (ref, pane) => openRef(f, ref, pane),
    close: (ref) => closeRef(f, ref),
    split: (dir = 'row', pane = f._ide.focus) => splitPane(f, pane, dir),
    closePane: (id) => closePane(f, id),
    move: (ref, pane, zone = 'c') => dropTab(f, ref, pane, zone),
    setRatio: (path, r) => set(f, M.setRatio(f._ide, path, r)),
    setDock: (open, h) => { if (open) f._dockMounted = true; set(f, M.setDock(f._ide, open, h)); },
    // the tab ref of session tab i (the frame's tab list)
    sessionRef: (i = f._active) => (f._sessions[i] ? refOf(f._sessions[i]) : null),
    get status() {
      const el = f.renderRoot?.querySelector('.status');
      const home = el?.querySelector('.home'); // the session in view's home (D255): own (yours), trusted (yours, a tile you trust), or fresh
      return { folded: !!el?.querySelector('button.fold'), pickers: [...(el?.querySelectorAll('select.scope, button.vm') ?? [])].map((x) => x.className),
        home: home ? { mode: home.dataset.home, text: home.textContent.trim(), title: home.title, link: home.getAttribute('href') || '' } : null };
    },
  };
}

// The body's styles (adopted by bx-frame).
export const ideCss = css`
  .ide { display: flex; flex: 1; min-height: 0; position: relative; background: var(--bx-panel, #1F2028); }
  .ide .grow { flex: 1; min-width: 0; }
  /* the tool strip: a glyph and one word, down the left — as wide as its
     longest word ("Changes") and a little air either side, never narrower
     than it was (D305: the words are wider than the 56 px it had). A
     window shorter than its tools scrolls the strip: it never spills over
     the status bar below (eight tools need about 410 px) */
  .tools {
    display: flex; flex-direction: column; gap: 2px; flex: none; box-sizing: border-box; min-width: 56px; padding: 6px 4px;
    min-height: 0; overflow: hidden auto; scrollbar-width: none;
    background: var(--bx-panel-2, #262730); border-right: 1px solid var(--bx-pane-edge, #41434E);
  }
  .tools .grow { flex: 1; }
  .tool {
    flex: none;
    position: relative; display: flex; flex-direction: column; align-items: center; gap: 2px; padding: 6px 3px 5px;
    border: 0; border-radius: var(--bx-radius, 2px); background: transparent; color: var(--bx-muted, #A3A6B6); cursor: pointer;
  }
  .tool .tl { font: var(--bx-font-micro, 800 13px/14px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); white-space: nowrap; }
  .tool:hover { color: var(--bx-text, #E9EAF0); background: var(--bx-control-hover, #33353F); }
  .tool.on { color: var(--bx-selection-text, #E9EAF0); background: var(--bx-selection, #262C5C); box-shadow: inset 2px 0 0 var(--bx-accent, #8C9BFF); }
  .tool .badge {
    position: absolute; top: 1px; right: 4px; min-width: 14px; box-sizing: border-box; padding: 0 3px;
    font: var(--bx-font-micro, 800 13px/14px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); text-align: center;
    color: var(--bx-accent-ink, #0B0C12); background: var(--bx-accent, #8C9BFF); border-radius: var(--bx-radius, 2px);
  }
  .ide.narrow .tools { width: 38px; min-width: 0; }
  .ide.narrow .tool .tl { display: none; }
  .ide.narrow .tool .badge { right: 1px; }
  /* the side panel: a tool's list beside the panes (over them in a narrow window) */
  .side { display: flex; flex-direction: column; flex: none; box-sizing: border-box; width: 248px; min-height: 0;
    background: linear-gradient(to bottom, var(--bx-pane-nav, #15161D), var(--bx-pane-nav-to, #1A1B23) var(--bx-pane-run, 240px)); border-right: 1px solid var(--bx-pane-edge, #41434E); }
  .side.over { position: absolute; left: 38px; top: 0; bottom: 0; z-index: 30; box-shadow: var(--bx-shadow-pop, 0 12px 32px rgba(0, 0, 0, 0.6)); }
  .shead, .dhead {
    display: flex; align-items: center; gap: 6px; flex: none; box-sizing: border-box; height: var(--bx-titlebar-h, 28px); padding: 0 0 0 10px;
    border-bottom: 1px solid var(--bx-border, #33353F); color: var(--bx-muted, #A3A6B6);
    font: var(--bx-font-micro, 800 13px/14px system-ui, sans-serif); letter-spacing: var(--bx-tracking-micro, 0.09em); text-transform: uppercase;
  }
  .dhead { background: var(--bx-titlebar, #181921); }
  .dhead .sub { text-transform: none; letter-spacing: 0; font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); }
  .sbody { flex: 1; min-height: 0; overflow: auto; }
  /* a tool's list is drawn on the panel's own shade, not on a surface of its own */
  .sbody > * { display: block; min-height: 100%; background: transparent; }
  .center { position: relative; display: flex; flex-direction: column; flex: 1; min-width: 0; min-height: 0; }
  /* the panes: their gaps are the area's colour */
  .panes { position: relative; flex: 1; min-height: 0; background: var(--bx-border, #33353F); }
  .pane { position: absolute; display: flex; flex-direction: column; box-sizing: border-box; min-width: 0; background: var(--bx-panel, #1F2028); }
  .ptabs { display: flex; align-items: stretch; flex: none; box-sizing: border-box; height: ${TAB_H}px; min-width: 0;
    background: var(--bx-panel-2, #262730); border-bottom: 1px solid var(--bx-border, #33353F); }
  .ptabs .strip { display: flex; align-items: stretch; min-width: 0; flex: 0 1 auto; overflow-x: auto; overflow-y: hidden; scrollbar-width: none; }
  .ptabs .strip::-webkit-scrollbar { display: none; }
  .ptab {
    display: inline-flex; align-items: center; gap: 6px; flex: none; box-sizing: border-box; max-width: 240px; padding: 0 2px 0 10px;
    border-right: 1px solid var(--bx-border, #33353F); color: var(--bx-muted, #A3A6B6); cursor: pointer; user-select: none;
  }
  .ptab .lbl { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  /* a tab's note ("your agent") stays whole on its line: the label gives way (the tab's tooltip has it) */
  .ptab .note { flex: none; white-space: nowrap; color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
  .ptab:hover { color: var(--bx-text, #E9EAF0); }
  .ptab.on { color: var(--bx-text, #E9EAF0); background: var(--bx-panel, #1F2028); box-shadow: inset 0 -2px 0 var(--bx-border-strong, #666A7E); }
  .pane.focus .ptab.on { box-shadow: inset 0 -2px 0 var(--bx-accent, #8C9BFF); }
  .ptab.ended { opacity: 0.6; }
  .ptab.sub { padding-left: 4px; }
  .ptab .sublead { flex: none; margin-right: -2px; color: var(--bx-muted, #A3A6B6); }
  .ptab .note[data-note="needs"] { color: var(--bx-warn, #F2994A); }
  .ptab.ended .lbl { text-decoration: line-through; }
  .ptab .tabx { display: inline-flex; align-items: center; justify-content: center; width: 20px; height: 20px; padding: 0; border: 0;
    border-radius: var(--bx-radius, 2px); background: transparent; color: inherit; cursor: pointer; opacity: 0; }
  .ptab:hover .tabx, .ptab.on .tabx, .ptab .tabx:focus-visible { opacity: 0.7; }
  .ptab .tabx:hover { opacity: 1; color: var(--bx-close-hover-ink, #0B0C12); background: var(--bx-close-hover, #FF7A7A); }
  .ide button.ib { display: inline-flex; align-items: center; justify-content: center; flex: none; box-sizing: border-box;
    width: 28px; height: 28px; padding: 0; border: 0; border-radius: 0; background: transparent; color: var(--bx-muted, #A3A6B6); cursor: pointer; }
  .ide button.ib:hover { color: var(--bx-text, #E9EAF0); background: var(--bx-control-hover, #33353F); }
  .ide button.ib.down bx-icon { transform: rotate(90deg); }
  .ide button:focus-visible, .ptab:focus-visible { outline-offset: calc(-1 * var(--bx-focus-width, 3px)); box-shadow: none; }
  .pbody { position: relative; display: flex; flex-direction: column; flex: 1; min-height: 0; overflow: hidden; }
  .pbody > * { flex: 1; min-height: 0; }
  /* the stage: the sessions, over their panes' bodies */
  .stage { position: absolute; inset: 0; pointer-events: none; }
  .stage > * { position: absolute; box-sizing: border-box; pointer-events: auto; background: var(--bx-term-bg, #0B0C12); }
  /* the dividers: a wider grab zone than the pixel they sit on */
  .vd { position: absolute; z-index: 5; touch-action: none; }
  .vd.row { cursor: col-resize; }
  .vd.col { cursor: row-resize; }
  .vd:hover { background: var(--bx-border-strong, #666A7E); }
  .vd:focus-visible { background: var(--bx-focus, #3DD6F5); outline: none; box-shadow: none; }
  /* a tab being dragged: where it lands */
  .dzl { position: absolute; inset: 0; z-index: 20; }
  .dzp { position: absolute; }
  .dz { position: absolute; }
  .dz.c { left: 0; top: 0; right: 28%; bottom: 28%; }
  .dz.all { inset: 0; }
  .dz.r { right: 0; top: 0; bottom: 0; width: 28%; }
  .dz.b { left: 0; right: 28%; bottom: 0; height: 28%; }
  .dzhot { position: absolute; pointer-events: none; background: var(--bx-selection, #262C5C); opacity: 0.6;
    outline: 2px solid var(--bx-accent, #8C9BFF); outline-offset: -2px; }
  .dzhot.c { inset: 0; }
  .dzhot.r { left: 50%; top: 0; right: 0; bottom: 0; }
  .dzhot.b { left: 0; right: 0; top: 50%; bottom: 0; }
  /* the logs dock */
  .hdiv { flex: none; height: 5px; cursor: row-resize; touch-action: none; background: var(--bx-border, #33353F); }
  .hdiv:hover { background: var(--bx-border-strong, #666A7E); }
  .dock { display: flex; flex-direction: column; flex: none; min-height: 0; background: var(--bx-panel, #1F2028); }
  .dock bx-logs { flex: 1; min-height: 0; }
`;
