/**
 * xb/render-select.js — words a person selects, in the reference renderer
 * (D419): a tile's `selectionMenu` over them, before Copy, and what in plain
 * text is a link (`links`; the rules: xb/text-links.js). Used by `text`,
 * `markdown`, a `message`'s words and `canvas`.
 */
import { css } from '/vendor/lit-all.min.js';
import { html, P, str } from '/vendor/xb/render-base.js';
import { textLinks } from '/vendor/xb/text-links.js';

// The longest selection reported, in UTF-16 units.
export const SELECTION_MAX = 20000;

// linked(text, go): plain text with its links as links; a tap goes to go(href).
export function linked(text, go) {
  const out = [];
  let at = 0;
  for (const l of textLinks(text)) {
    out.push(text.slice(at, l.start), html`<a class="t-link" href=${l.href} @click=${(e) => { e.preventDefault(); e.stopPropagation(); go(l.href); }}>${text.slice(l.start, l.end)}</a>`);
    at = l.end;
  }
  out.push(text.slice(at));
  return out;
}

// menuOf(n): the tile's own items of its selection menu, at most 4
export const menuOf = (n) => (Array.isArray(P(n).selectionMenu) ? P(n).selectionMenu : [])
  .filter((x) => x && typeof x === 'object' && str(x.id) && str(x.label)).slice(0, 4);

// selecting(n, cx): the pointerup handler of what holds the words (none without a menu)
export function selecting(n, cx) {
  if (!menuOf(n).length) return undefined;
  return () => setTimeout(() => {
    const root = cx.v.renderRoot;
    offer(n, cx, root.getSelection ? root.getSelection() : document.getSelection());
  });
}

// offer(n, cx, selection, at): the menu over a selection; `at`, where the
// frame it is in stands (a canvas's page). Nothing selected: no menu.
export function offer(n, cx, selection, at = { left: 0, top: 0 }) {
  const root = cx.v.renderRoot;
  root.querySelector('.selbar')?.remove();
  const text = selection && !selection.isCollapsed && selection.rangeCount ? str(selection.toString()).slice(0, SELECTION_MAX) : '';
  if (!text.trim()) return;
  const r = selection.getRangeAt(0).getBoundingClientRect(), me = cx.v.getBoundingClientRect();
  const bar = document.createElement('div');
  bar.className = 'selbar';
  bar.setAttribute('role', 'menu');
  const add = (label, fn) => {
    const b = document.createElement('button');
    b.textContent = label;
    b.setAttribute('role', 'menuitem');
    b.addEventListener('pointerup', (e) => e.stopPropagation());
    b.addEventListener('click', () => { bar.remove(); selection.removeAllRanges(); fn(); });
    bar.append(b);
  };
  for (const m of menuOf(n)) add(str(m.label), () => cx.emit(n, 'selection', { id: str(m.id), text }));
  add('Copy', () => cx.v.copy(text));
  root.append(bar);
  const w = bar.offsetWidth, h = bar.offsetHeight, x = at.left + (r.left + r.right) / 2 - me.left, y = at.top + r.top - me.top;
  bar.style.left = `${Math.max(8, Math.min(me.width - w - 8, x - w / 2))}px`;
  bar.style.top = `${y > h + 16 ? y - h - 8 : Math.min(me.height - h - 8, y + r.height + 8)}px`;
  const away = (e) => { if (!e.composedPath().includes(bar)) { bar.remove(); document.removeEventListener('pointerdown', away, true); } };
  document.addEventListener('pointerdown', away, true);
}

export const SELECT_CSS = css`
  .t-link { color: var(--xb-accent-text); text-decoration: underline; }
  .sel { user-select: text; }
  .selbar { position: absolute; z-index: 40; display: flex; max-width: calc(100% - 16px); overflow: auto; background: var(--xb-surface); border-radius: var(--xb-radius);
    box-shadow: var(--xb-shadow), 0 0 0 0.5px var(--xb-separator); user-select: none; }
  .selbar button { flex: none; min-height: 44px; padding: 0 14px; font: var(--xb-font-subheadline); color: var(--xb-text); }
  .selbar button + button { border-left: 0.5px solid var(--xb-separator); }
`;
