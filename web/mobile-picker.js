/**
 * mobile-picker.js — the mobile screen editor's tile picker (D348), for a
 * host without one of its own (the /xbin/mobile page; the shell hands the
 * editor its "Open tile" picker instead): the rows of the shell's picker —
 * a find box, the recently opened tiles, then every readable tile by what
 * it calls itself — in a popover under Add tiles. It stays open: each pick
 * adds a card and greys its row ("on this screen"), so a screen fills in
 * one visit. The arrow keys move, Enter picks, Esc closes.
 *
 *   pickerRows(el) → [{path, title, dir, on, recent}]   (el: <bx-mobile-screen>)
 *   pickerTpl(el)  the popover
 *   pickerKey(el, e) its keys, from the element's keydown
 */
import { html, nothing } from '/vendor/lit-all.min.js';

const base = (p) => p.slice(p.lastIndexOf('/') + 1);
const dir = (p) => (p.includes('/') ? p.slice(0, p.lastIndexOf('/')) : '');
const listed = (c) => c?.path && c.path !== 'root' && !c.template && c.state !== 'offloaded' && c.state !== 'offloaded-full' && c.state !== 'hidden';

export function pickerRows(el) {
  const comps = (el.data?.components ?? []).filter(listed);
  const by = new Map(comps.map((c) => [c.path, c]));
  const on = new Set((el.data?.screen?.tiles ?? []).map((t) => t.path));
  const title = (p) => by.get(p)?.title || base(p);
  const recent = (el.data?.recent ?? []).filter((p) => by.has(p) && !on.has(p)).slice(0, 5);
  const rest = comps.filter((c) => !recent.includes(c.path)).sort((a, b) => title(a.path).localeCompare(title(b.path)));
  const q = String(el._pick?.q ?? '').trim().toLowerCase();
  const rows = [...recent.map((p) => ({ path: p, recent: true })), ...rest.map((c) => ({ path: c.path, recent: false }))]
    .map((r) => ({ ...r, title: title(r.path), dir: dir(r.path), on: on.has(r.path) }));
  return q ? rows.filter((r) => `${r.title} ${r.path}`.toLowerCase().includes(q)) : rows;
}

const close = (el) => { el._pick = null; el.updateComplete.then(() => el.renderRoot.querySelector('.bar .add')?.focus()); };
const pick = (el, r) => { if (r && !r.on) el._addPath(r.path); };

export function pickerKey(el, e) {
  const rows = pickerRows(el), p = el._pick;
  if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); close(el); return; }
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault();
    el._pick = { ...p, at: Math.max(0, Math.min(rows.length - 1, (p.at ?? 0) + (e.key === 'ArrowDown' ? 1 : -1))) };
    el.updateComplete.then(() => el.renderRoot.querySelector('.pick .it[aria-selected=true]')?.scrollIntoView({ block: 'nearest' }));
    return;
  }
  if (e.key === 'Enter') { e.preventDefault(); pick(el, rows[p.at ?? 0]); }
}

export function pickerTpl(el) {
  const p = el._pick, rows = pickerRows(el);
  const x = Math.max(8, Math.min(p.x, innerWidth - 368)), y = Math.max(8, Math.min(p.y, innerHeight - 200));
  let head = '';
  return html`<div class="scrim" @pointerdown=${() => close(el)}></div>
    <div class="pick" role="dialog" aria-label="Add tiles" style="left:${x}px;top:${y}px">
      <input type="search" placeholder="find a tile…" aria-label="find a tile" .value=${p.q}
        @input=${(e) => { el._pick = { ...el._pick, q: e.target.value, at: 0 }; }}>
      <div class="list" role="listbox" aria-label="tiles">
        ${rows.length ? rows.map((r, i) => {
          const h = r.recent ? 'recent' : 'all tiles', sep = h !== head;
          head = h;
          return html`${sep && !p.q ? html`<div class="hd">${h}</div>` : nothing}
            <button class="it" role="option" data-path=${r.path} aria-selected=${i === (p.at ?? 0) ? 'true' : 'false'} ?disabled=${r.on} tabindex="-1"
              title=${r.path} @click=${() => { el._pick = { ...el._pick, at: i }; pick(el, r); }}>
              <span>${r.title}</span><span class="h">${r.on ? 'on this screen' : r.dir}</span></button>`;
        }) : html`<div class="none">No tile matches.</div>`}
      </div>
    </div>`;
}
