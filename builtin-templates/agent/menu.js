// menu.js — the page's one menu (D413): the open conversation's ⋯, a
// conversation row's, a right-click's. A list of what can be done, each with
// its icon, in groups, what destroys apart at the end.
//
//   openMenu(at, items, {label, from})
//     at     where: an element (under it, its right edge kept inside the
//            window) or a pointer event / {clientX, clientY}
//     items  in order; a falsy one is left out, SEP starts a new group:
//            {label, icon, action, run(el)}  what it does (action: its
//                    data-action, for tests and a builder's own code)
//            count   a figure after the label; tip: a word more (data-tip)
//            href    a link instead of a run, in a tab of its own
//            danger  drawn in the danger tone; off: why it can't now
//            fact    a line that is no action (a phone's: the class it runs in)
//     from   what gets the focus back when it closes (at, when an element)
//   closeMenu()
//
// Arrows, Home and End move, a letter goes to the next item it starts,
// Enter or Space chooses, Escape, Tab or a click beside it closes. The
// page's only: xbin's own menu (/vendor/bx-menu.js) is not a tile's API.
import { html, nothing, render } from '/vendor/lit-all.min.js';

/** SEP: a new group starts here (one with nothing in it draws no line). */
export const SEP = Object.freeze({ sep: true });

let open = null; // {el, back: what gets the focus}

export function closeMenu({ focus = true } = {}) {
  const m = open;
  if (!m) return;
  open = null;
  render(nothing, m.el);
  m.el.remove();
  m.back?.setAttribute?.('aria-expanded', 'false');
  if (focus) m.back?.focus?.({ preventScroll: true });
}
/** menuOpen(): is one shown? */
export const menuOpen = () => !!open;

const rowOf = (x) => html`<bx-icon name=${x.icon || nothing}></bx-icon><span class="ml">${x.label}</span>${x.count != null && x.count !== '' ? html`<span class="mn"> ${x.count}</span>` : nothing}`;

function itemTpl(x) {
  if (x.fact) return html`<div class="mi fact" data-fact data-tip=${x.tip || nothing}>${rowOf(x)}</div>`;
  const cls = `mi ${x.danger ? 'rm' : ''} ${x.tone ? 'tone-' + x.tone : ''}`;
  if (x.href) {
    return html`<a class=${cls} role="menuitem" tabindex="-1" data-action=${x.action || nothing} data-tip=${x.tip || nothing} href=${x.href} target="_blank" rel="noopener noreferrer"
      @click=${() => closeMenu()}>${rowOf(x)}<bx-icon class="ext" name="external"></bx-icon></a>`;
  }
  const go = (e) => {
    if (x.off) return;
    const el = open && open.back; // (what opened it: a pop-up the item opens gives the focus back there)
    if (!x.keep) closeMenu({ focus: false });
    x.run?.(el || e.currentTarget, e);
  };
  return html`<div class=${cls} role="menuitem" tabindex="-1" data-action=${x.action || nothing} aria-disabled=${x.off ? 'true' : nothing}
    data-tip=${x.off || x.tip || nothing} @click=${go}>${rowOf(x)}</div>`;
}

// grouped: the items without the falsy ones, a separator only between two that are there
export function grouped(items) {
  const out = [];
  for (const x of items || []) {
    if (!x) continue;
    if (x.sep) { if (out.length && !out[out.length - 1].sep) out.push(x); } else out.push(x);
  }
  if (out.length && out[out.length - 1].sep) out.pop();
  return out;
}

function onKey(e, m) {
  const its = [...m.querySelectorAll('[role=menuitem]')];
  const i = its.indexOf(m.contains(document.activeElement) ? document.activeElement : null);
  const to = (n) => { e.preventDefault(); its[(n + its.length) % its.length]?.focus(); };
  e.stopPropagation(); // the page's own keys (Escape: a preview, a pop-over) are not this menu's
  switch (e.key) {
    case 'ArrowDown': return to(i + 1);
    case 'ArrowUp': return to(i < 0 ? -1 : i - 1);
    case 'Home': return to(0);
    case 'End': return to(-1);
    case 'Enter': case ' ': e.preventDefault(); its[i]?.click(); return;
    case 'Escape': case 'Tab': e.preventDefault(); closeMenu(); return;
  }
  if (e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey) {
    const k = e.key.toLowerCase();
    for (let n = 1; n <= its.length; n++) {
      const j = (i + n) % its.length;
      if (its[j].textContent.trim().toLowerCase().startsWith(k)) return to(j);
    }
  }
}

export function openMenu(at, items, { label = 'Actions', from = null } = {}) {
  closeMenu({ focus: false });
  const list = grouped(items);
  if (!list.length) return null;
  const anchor = typeof at.getBoundingClientRect === 'function' ? at : null;
  const el = document.createElement('div');
  el.dataset.menu = '';
  // (over an open dialog the rest of the page is inert, and under it: the menu goes in the dialog)
  ((at.closest ? at : at.target)?.closest?.('dialog[open]') || document.body).append(el);
  open = { el, back: from || anchor || (document.activeElement !== document.body ? document.activeElement : null) };
  const beside = (e) => { e.preventDefault(); closeMenu(); };
  render(html`<div class="mback" @click=${beside} @contextmenu=${beside}></div>
    <div class="rowmenu" role="menu" aria-label=${label} tabindex="-1" @keydown=${(e) => onKey(e, e.currentTarget)}>${list.map((x) => (x.sep ? html`<div class="msep" role="separator"></div>` : itemTpl(x)))}</div>`, el);
  if (anchor) anchor.setAttribute('aria-expanded', 'true');
  const m = el.querySelector('.rowmenu');
  const w = m.offsetWidth, h = m.offsetHeight;
  let left, top;
  if (anchor) {
    const r = anchor.getBoundingClientRect();
    left = r.right - w; top = r.bottom + 4;
    if (top + h > innerHeight - 8 && r.top - 4 - h > 8) top = r.top - 4 - h;
  } else { left = at.clientX; top = at.clientY; }
  m.style.left = `${Math.max(8, Math.min(left, innerWidth - 8 - w))}px`;
  m.style.top = `${Math.max(8, Math.min(top, innerHeight - 8 - h))}px`;
  m.focus({ preventScroll: true });
  return el;
}
addEventListener('blur', () => { if (open && document.activeElement?.localName === 'iframe') closeMenu({ focus: false }); }); // a click into a preview
