/**
 * agent-dock-head.js — the one row at the top of the workspace agent's dock
 * (/vendor/agent-dock-head.js, D412):
 *
 *   [icon] [Main ▾] [2 working]     [▣ Approvals 2] … [⋯] [×]
 *   chrome  the page's own            chrome's
 *
 * While the agent's page is on screen its frame starts at the dock's top
 * edge and the chrome's parts lie OVER it, at the row's two ends: the icon;
 * Approvals (only while something is pending, with its count), ⋯, ×. They
 * are the dock's own elements in its own document, on opaque ground, in a
 * stacking context of their own above the frame: the page can draw neither
 * over them nor hear what is clicked on them. Between them the row is the
 * page's. The dock says how much of it is covered, whenever that changes
 * (HeadRoom: xbin:agent-chrome {left, right}); nothing the page says moves
 * them. In every other view — no page, Approvals, What my agent did,
 * Preferences — the row is the chrome's alone: back, the view's title, ×.
 *
 *   headView(dock, o)   the row. o: {over (the page is under it), named
 *                       (nothing of the page's is there or on its way: the
 *                       row says what the dock is), usable (there is an
 *                       agent to have approvals), waiting (how many things
 *                       are pending)}
 *   menuView(dock)      ⋯: the page's two views (asked of it:
 *                       xbin:agent-show), the chrome's three, Diagnose context
 *   HeadRoom(dock)      a lit controller: measures the covered ends and tells
 *   ClickAway(dock)     a lit controller: ⋯ closes on a press anywhere else,
 *                       the page's frame included
 *   headCss             the row's styles (chromeCss beside it)
 */
import { html, css, nothing } from '/vendor/lit-all.min.js';
import '/vendor/chat/tip.js';
import { chromeMessage } from '/vendor/agent-page-words.js';
import { dockTrace, traceItem } from '/vendor/agent-dock-trace.js';

/** The views the chrome draws in place of the page, and their titles. */
export const VIEWS = Object.freeze({ approvals: 'Approvals', activity: 'What my agent did', prefs: 'Preferences' });

export function headView(d, { over, named, usable, waiting }) {
  const title = VIEWS[d._view];
  const parts = html`${!title && usable && waiting ? html`<button data-needs class="bx-needs-you" aria-label=${`Approvals, ${waiting} pending`} data-tip="Approvals"
        @click=${() => d.show('approvals')}><bx-icon name="shield"></bx-icon><span class="lbl">Approvals</span><span class="count" data-count>${waiting}</span></button>` : nothing}
    ${!title && usable ? html`<button class="quiet ib" data-menu aria-label="Menu" aria-haspopup="menu" aria-expanded=${d._menu ? 'true' : 'false'} data-tip="Menu"
        @click=${() => { d._menu = !d._menu; if (d._menu) d.updateComplete.then(() => d.renderRoot.querySelector('.menu button')?.focus()); }}><bx-icon name="ellipsis"></bx-icon></button>` : nothing}
    ${d.full ? nothing : html`<button class="quiet ib" data-close aria-label="Close the workspace agent" data-tip="Close" @click=${() => { d.open = false; }}><bx-icon name="xmark"></bx-icon></button>`}`;
  return html`<header class=${over ? 'atop' : ''} @keydown=${(e) => d._key(e)}>
    ${title ? html`<button class="quiet ib" data-back aria-label="Back to the conversation" data-tip="Back" @click=${() => d.back()}><bx-icon name="arrow-left"></bx-icon></button><h2>${title}</h2>`
    : html`<span class="hl" data-tip="Workspace agent" data-tip-doc="/docs/workspace-agent.md"><bx-icon name="agent"></bx-icon></span>${named ? html`<h2>Workspace agent</h2>` : nothing}`}
    <span class="hr">${parts}</span></header>`;
}

const item = (view, icon, label, run, count = 0) => html`<button role="menuitem" data-view=${view} @click=${run}><bx-icon name=${icon}></bx-icon><span>${label}</span>${count ? html`<span class="count">${count}</span>` : nothing}</button>`;

export function menuView(d, { over, waiting }) {
  const trace = over ? traceItem(d) : null;
  return html`<div class="menu" role="menu" aria-label="Workspace agent" @keydown=${(e) => menuKey(d, e)}>
    ${over ? html`${item('notebook', 'doc', 'Notebook', () => d.askPage('notebook'))}${item('can', 'question', 'What can it do?', () => d.askPage('can'))}<hr>` : nothing}
    ${item('approvals', 'shield', VIEWS.approvals, () => d.show('approvals'), waiting)}
    ${item('activity', 'list', VIEWS.activity, () => d.show('activity'))}
    ${item('prefs', 'settings', VIEWS.prefs, () => d.show('prefs'))}
    ${trace ? html`<hr>${item(trace[0], 'chart', trace[1], () => dockTrace(d, { run: d._waits.run }))}` : nothing}</div>`;
}

function menuKey(d, e) {
  const all = [...e.currentTarget.querySelectorAll('button')], i = all.indexOf(d.shadowRoot.activeElement);
  const to = { ArrowDown: i + 1, ArrowUp: i < 0 ? all.length - 1 : i - 1, Home: 0, End: all.length - 1 }[e.key];
  if (to == null) { d._key(e); return; }
  e.preventDefault();
  all[(to + all.length) % all.length]?.focus();
}

/** HeadRoom: how much of the page's row the chrome's parts cover, told to the page whenever it changes. */
export class HeadRoom {
  constructor(host) { this.host = host; this.said = ''; host.addController(this); }
  hostConnected() { this.ro = new ResizeObserver(() => this.tell()); }
  hostDisconnected() { this.ro?.disconnect(); this.ro = null; this.seen = null; }
  hostUpdated() {
    const parts = [...this.host.renderRoot.querySelectorAll('header.atop > .hl, header.atop > .hr')];
    if (!this.seen || parts.length !== this.seen.length || parts.some((x, i) => x !== this.seen[i])) {
      this.ro?.disconnect();
      for (const x of parts) this.ro?.observe(x);
      this.seen = parts;
    }
    this.tell();
  }
  /** tell(again): the page, once its frame has loaded; again: a frame loaded anew hears it whether or not it moved. */
  tell(again = false) {
    if (again) this.said = ''; // (loaded while it was covered, or the dock closed: said once the row is there)
    const root = this.host.renderRoot, row = root.querySelector('header.atop'), frame = root.querySelector('iframe');
    if (!row || !frame || !frame.contentWindow || !this.host._frameLoaded) return;
    const r = row.getBoundingClientRect();
    if (!r.width) return; // (the dock is closed: nothing is measured)
    const m = chromeMessage(row.querySelector('.hl').getBoundingClientRect().right - r.left, r.right - row.querySelector('.hr').getBoundingClientRect().left);
    const key = `${m.left} ${m.right}`;
    if (key === this.said) return;
    this.said = key;
    frame.contentWindow.postMessage(m, '*');
  }
}

/** ClickAway: ⋯ closes when the person presses anywhere else — in the page's frame too, which takes the window's focus. */
export class ClickAway {
  constructor(host) { this.host = host; host.addController(this); }
  hostConnected() { window.addEventListener('pointerdown', this.down, true); window.addEventListener('blur', this.blur); }
  hostDisconnected() { window.removeEventListener('pointerdown', this.down, true); window.removeEventListener('blur', this.blur); }
  down = (e) => { if (this.host._menu && !e.composedPath().some((n) => n.matches && n.matches('.menu, [data-menu]'))) this.host._menu = false; };
  blur = () => { if (this.host._menu) this.host._menu = false; };
}

export const headCss = css`
  /* one row, 36px (D412) */
  header { flex: none; display: flex; align-items: center; gap: 4px; height: 36px; padding-right: 4px; border-bottom: 1px solid var(--bx-border, #33353F); background: var(--bx-panel, #1F2028); container-type: inline-size; }
  header h2 { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font: var(--bx-font, 14.5px/18px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); font-weight: 600; }
  header > [data-back] { margin-left: 4px; }
  header .hl, header .hr { display: flex; align-items: center; height: 100%; flex: none; }
  header .hl { padding: 0 4px 0 12px; }
  header .hr { gap: 4px; margin-left: auto; padding-left: 4px; }
  header button { height: 28px; min-height: 0; } header .ib { width: 28px; padding: 0; justify-content: center; }
  header [data-needs] { padding: 0 6px 0 8px; }
  /* over the page's frame: only the two ends are the chrome's, each opaque; what is between them is the page's, and clicks there too */
  header.atop { position: absolute; z-index: 3; top: 0; left: 0; right: 0; isolation: isolate; padding: 0; border-bottom: 0; background: none; pointer-events: none; }
  header.atop .hl, header.atop .hr { pointer-events: auto; background: var(--bx-panel, #1F2028); border-bottom: 1px solid var(--bx-border, #33353F); }
  header.atop .hr { padding-right: 4px; }
  @container (max-width: 640px) { header [data-needs] .lbl { display: none; } header [data-needs] { gap: 4px; padding: 0 6px; } }
  .menu { position: absolute; right: 4px; top: 36px; z-index: 4; display: flex; flex-direction: column; min-width: 216px; padding: 4px 0; background: var(--bx-panel-2, #262730);
    border: 1px solid var(--bx-border-strong, #666A7E); box-shadow: var(--bx-shadow-pop, 0 12px 32px rgba(0, 0, 0, 0.6)); }
  .menu button { border: 0; justify-content: flex-start; gap: 8px; border-radius: 0; background: none; font-weight: 400; }
  .menu button span:first-of-type { flex: 1; text-align: left; } .menu bx-icon { color: var(--bx-muted, #A3A6B6); }
  .menu hr { width: 100%; margin: 4px 0; border: 0; border-top: 1px solid var(--bx-border, #33353F); }
`;
