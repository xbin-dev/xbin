/**
 * mobile-tile-dock.js — a card's tile while its screen is edited (D407):
 * the controls over the selected card, and the tile's own window — its
 * terminals and coding agents, files, changes, logs — docked beside the
 * phone, so that a widget is changed and watched in one place: a save
 * reloads the card (<bx-mobile-screen> reload()). `el` is the
 * <bx-mobile-screen>; this reads and sets its `_dock` (the docked tile's
 * path) and `_dockW`.
 *
 * The window is <bx-frame docked> (/vendor/bx-frame.js, loaded when first
 * asked for): the sessions, tabs and rights are the tile window's everywhere
 * else. It stays on its tile while another card is selected; that card's own
 * Terminal moves it.
 */
import { html, nothing, keyed } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import { dragPointer } from '/vendor/bx-kit.js';

const KEY = 'xbin-mobile-dock'; // this browser's width for it
const MIN = 380;
export const dockWidth = () => { try { return Number(localStorage.getItem(KEY)) || 0; } catch { return 0; } };

/** openDock(el, path, layout): the tile's window beside the phone, showing layout (bx-frame open(): term | code | logs | prs …). */
export async function openDock(el, path, layout = 'term') {
  try { await import('/vendor/bx-frame.js'); } catch { el._sayLine({ text: 'The tile\'s window could not be loaded: reload the page.', error: true }); return false; }
  if (el._dock !== path) el._dockSeen = ''; // (closed by its own ✕ or its last session once it has been open)
  el._dock = path;
  await el.updateComplete;
  const f = el.renderRoot.querySelector('.dock bx-frame');
  await f?.updateComplete;
  f?.open?.(layout);
  return !!f;
}

function grip(el, e) {
  if (e.button !== 0) return;
  e.preventDefault();
  const dock = el.renderRoot.querySelector('.dock'), work = dock.parentElement, x0 = e.clientX, w0 = dock.offsetWidth;
  dragPointer({ ev: e, cursor: 'col-resize',
    onMove: (ev) => { el._dockW = Math.round(Math.min(work.clientWidth - 280, Math.max(MIN, w0 + x0 - ev.clientX))); },
    onUp: () => { try { localStorage.setItem(KEY, String(el._dockW)); } catch { /* storage off: this page */ } } });
}

/** dockTpl(el): the docked window, after the stage; nothing while none is open. */
export function dockTpl(el) {
  if (!el._dock) return nothing;
  // (keyed: another tile is another window, never one whose sessions are swapped under it)
  return html`<div class="dockgrip" title="drag to resize" @pointerdown=${(e) => grip(el, e)}></div>
    <div class="dock" style=${el._dockW ? `width:${el._dockW}px` : nothing}
      @bx-pop=${(e) => { const f = e.currentTarget.querySelector('bx-frame'); if (f?.popBox?.()) el._dockSeen = el._dock; else if (el._dockSeen === el._dock) { el._dock = el._dockSeen = ''; } }}>
      ${keyed(el._dock, html`<bx-frame docked no-edit src=${el._dock}></bx-frame>`)}</div>`;
}

/** cardTools(el, path): the selected card's tile controls, over its title bar. */
export function cardTools(el, path) {
  const b = (icon, label, title, fn) => html`<button tabindex="-1" title=${title} aria-label=${label} @click=${fn}><bx-icon name=${icon}></bx-icon></button>`;
  return html`<div class="ctools" role="toolbar" aria-label="the tile's controls" @pointerdown=${(e) => e.stopPropagation()}>
    ${b('terminal', 'Terminal', 'terminal and agents on this tile, beside the phone', () => openDock(el, path))}
    ${b('code', 'Source', 'the tile\'s files', () => openDock(el, path, 'code'))}
    ${b('refresh', 'Reload the card', 'load the card again', () => el.reload(path))}
    ${el.ops?.tileMenu ? b('ellipsis', 'Tile menu', 'everything else about this tile', (e) => el.ops.tileMenu(path, e.currentTarget.getBoundingClientRect())) : nothing}
  </div>`;
}

/** tileRow(el, path, dead): the same, in words, for the inspector. */
export function tileRow(el, path, dead) {
  if (dead) return nothing;
  return html`<div data-tile-controls><div class="lbl">Tile</div>
    <div class="row"><button class=${el._dock === path ? 'on' : ''} @click=${() => openDock(el, path)}><bx-icon name="terminal"></bx-icon>Terminal</button>
      <button @click=${() => openDock(el, path, 'logs')}><bx-icon name="list"></bx-icon>Logs</button>
      ${el.ops?.tileMenu ? html`<button aria-label="tile menu" title="everything else about this tile" @click=${(e) => el.ops.tileMenu(path, e.currentTarget.getBoundingClientRect())}><bx-icon name="ellipsis"></bx-icon></button>` : nothing}</div>
    <div class="note">Its terminals and coding agents open beside the phone: a saved change reloads the card.</div></div>`;
}
