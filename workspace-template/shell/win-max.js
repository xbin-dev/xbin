// shell/win-max.js — a window that takes the whole canvas (D397): Maximize on
// every window, the screen's other windows as a switcher in its title bar,
// and Minimize on what covers others (floating tiles, tiles' pop-outs), which
// then wait in a row at the canvas's foot, still running.
//
// The window is restyled where it is: its card is put over <main>'s box
// (position: fixed) and never moved in the DOM, so the tile's page, its
// scroll and a running chat stay. What it was in — a grid cell, a Tiled
// part, a Document row, a float — keeps its place underneath, hidden with
// the others and not unmounted, so restoring finds the screen as it was.
// <main>'s box is on the shell as --max-l/-t/-w/-h, in the shell's own px (a
// person's font size zooms it), written after each render and whenever
// <main> resizes: the sidebar, the agent dock, a banner, the browser window.
//
// The state (win-state.js) is this browser tab's, per screen. s is
// <bx-shell>, c <bx-canvas>, which gets what it draws from as `win`
// (winFor); a phone, which shows one tile at a time already, has none of it.
import { html, nothing, css } from 'lit';
import { hasIcon } from '/vendor/bx-icons.js';
import { titleOf, iconOf } from '/vendor/tile-meta.js';
import { liveSquare, buildPhaseOf } from './shell-kit.js';
import { tileIcon } from './shell-icons.js';
import { promptWords } from './prompts.js';
import { frontWindow } from './zorder.js';
import { framedTile } from './partition-mode.js';
import { STORE, NONE, tileKey, pathOfKey, spawnOfKey, parseStore, storeText, maximize, restore, minimize, bringBack, prune, spawnShown,
  stepTab, folded, doublePress } from './win-state.js';

export { tileKey };

// spawnClass(s, w): a pop-out's place among the windows (bx-shell _spawnTemplate).
export const spawnClass = (s, w) => { const max = maxKey(s); return s._mobile ? '' : max === `spawn:${w.id}` ? 'maxw' : spawnShown(w, max) ? '' : w.min ? 'minned' : 'under'; };

// ---- the state ----
const all = (s) => {
  if (!s._winAll) { try { s._winAll = parseStore(sessionStorage.getItem(STORE)); } catch { s._winAll = {}; } } // storage off: this page only
  return s._winAll;
};
const view = (s) => all(s)[s._active] ?? NONE;
function put(s, v) {
  const next = { ...all(s) };
  delete next[s._active];
  if (v.max || v.min.length) next[s._active] = v; // newest last: the store keeps the latest
  s._winAll = next;
  try { sessionStorage.setItem(STORE, storeText(next)); } catch { /* storage off */ }
  s.requestUpdate();
}
const spawnOf = (s, key) => s._spawnWins.find((w) => `spawn:${w.id}` === key);
const there = (s, key) => !!key && (spawnOfKey(key) ? !!spawnOf(s, key) : s._shownTiles.some((o) => tileKey(o.path) === key));

// maxKey(s): the window that takes the canvas now, '' for none.
export const maxKey = (s) => { const k = view(s).max; return !s._mobile && !s._mobileOpen && there(s, k) ? k : ''; };
const minned = (s, key) => (spawnOfKey(key) ? !!spawnOf(s, key)?.min : !s._mobile && view(s).min.includes(key));
const toFront = (s, key) => (spawnOfKey(key) ? s._spawnFront(spawnOfKey(key)) : frontWindow(key));

// A window's element, wherever it is drawn.
const winEl = (s, key) => (spawnOfKey(key) ? s.renderRoot.querySelector(`.spawn[data-spawn="${CSS.escape(spawnOfKey(key))}"]`)
  : s._canvas?.renderRoot.querySelector(`.card[data-path="${CSS.escape(pathOfKey(key))}"]`));
// The keyboard follows the window a control acted on: the control itself is
// often gone with the bar it was in.
async function focusIn(s, key, sel) {
  await s.updateComplete; await s._canvas?.updateComplete;
  const el = winEl(s, key)?.querySelector(sel);
  el?.focus({ preventScroll: true });
}

export function maxWindow(s, key, { focus = false } = {}) {
  if (s._mobile || !there(s, key)) return;
  const w = spawnOf(s, key);
  if (w) w.min = false;
  s._winAt = performance.now();
  put(s, maximize(view(s), key));
  toFront(s, key);
  if (focus) focusIn(s, key, '.wtab[aria-selected="true"]');
}
export function restoreWindow(s, { focus = false } = {}) {
  const key = maxKey(s);
  if (!key) return;
  put(s, restore(view(s)));
  // picked in the switcher, it may be anywhere on the page: into view
  const seen = async () => {
    await s.updateComplete; await s._canvas?.updateComplete;
    const el = pathOfKey(key) && winEl(s, key), m = s.renderRoot.querySelector('main')?.getBoundingClientRect(), r = el?.getBoundingClientRect();
    if (r && m && (r.bottom <= m.top || r.top >= m.bottom || r.right <= m.left || r.left >= m.right)) el.scrollIntoView({ block: 'nearest', inline: 'nearest' });
  };
  seen();
  if (focus) focusIn(s, key, '.wc.max');
}
const toggleMax = (s, key, o) => (maxKey(s) === key ? restoreWindow(s, o) : maxWindow(s, key, o));

export function minWindow(s, key, { focus = false } = {}) {
  const w = spawnOf(s, key);
  if (s._mobile || !there(s, key) || (!w && !s._shownTiles.find((o) => tileKey(o.path) === key)?.float)) return;
  if (w) { w.min = true; if (view(s).max === key) put(s, restore(view(s))); } else put(s, minimize(view(s), key));
  s.requestUpdate();
  if (s._routeTile && s._routeTile === pathOfKey(key)) { s._routeTile = ''; s._routeReplace = true; } // the page's URL names a place in view (shell-route.js): a reload would bring it back
  if (s._front === key) frontWindow(''); // it is behind now: the topmost float takes over (bx-canvas updated)
  if (focus) s.updateComplete.then(() => s.renderRoot.querySelector(`.minrow [data-win="${CSS.escape(key)}"]`)?.focus());
}
export function backWindow(s, key, { focus = false } = {}) {
  const w = spawnOf(s, key);
  if (w) w.min = false; else put(s, bringBack(view(s), key));
  s.requestUpdate();
  toFront(s, key);
  if (pathOfKey(key)) s._canvas?._floatFront(pathOfKey(key));
  if (focus) focusIn(s, key, '.wc.min');
}
// Bring windows on-screen (the canvas menu): the minimized ones too.
export function backAll(s) {
  for (const w of s._spawnWins) w.min = false;
  if (view(s).min.length) put(s, { ...view(s), min: [] }); else s.requestUpdate();
}

// revealWindow(s, path): a tile a link, a menu or the sidebar named can be
// seen: where a window is maximized it is the one shown, minimized it comes back.
export function revealWindow(s, path) {
  const key = tileKey(path), max = maxKey(s);
  if (max && max !== key) maxWindow(s, key); else if (minned(s, key)) backWindow(s, key);
}
// openedWindow(s, path): a tile just opened on the screen — shown maximized
// where another was.
export const openedWindow = (s, path) => { if (maxKey(s)) maxWindow(s, tileKey(path)); };
// pickInSide(s, path) → whether a click on the sidebar's row showed the tile:
// one that is open but not in view is shown, not closed.
export function pickInSide(s, path) {
  const key = tileKey(path), max = maxKey(s);
  if (!there(s, key) || !((max && max !== key) || minned(s, key))) return false;
  revealWindow(s, path);
  return true;
}
// activePath(s): the tile whose window is the active one ('' none), for the
// sidebar. A tile's own terminal window or pop-out counts as the tile's.
export function activePath(s) {
  const k = s._front || '', w = spawnOf(s, k);
  if (w) return framedTile(w.src, s._components).row?.path || w.from;
  if (k.startsWith('pin:')) return k.slice(4); // a pinned tile's window (D437)
  if (k.startsWith('pop:')) return s._canvas?.frames().find((f) => f._winKey === k)?.src ?? '';
  return pathOfKey(k);
}

// ---- after each render of the shell ----
export function winUpdated(s) {
  const main = s.renderRoot.querySelector('main');
  if (main && main !== s._winMain && typeof ResizeObserver !== 'undefined') {
    s._winRO?.disconnect();
    s._winMain = main;
    s._winRO = new ResizeObserver(() => place(s));
    s._winRO.observe(main);
  }
  if (s._layoutLoaded && s._compsLoaded) {
    const v = view(s), p = prune(v, s._shownTiles, s._spawnWins);
    if (p !== v) put(s, p);
  }
  // a screen come back to with its window maximized: that window is the active one
  const max = maxKey(s), at = max && `${s._active} ${max}`;
  if (at !== (s._winSeen ?? '')) {
    s._winSeen = at;
    if (max && s._front !== max) toFront(s, max);
    if (max) s._canvas?.updateComplete.then(() => winEl(s, max)?.querySelector('.wtab[aria-selected="true"]')?.scrollIntoView({ block: 'nearest', inline: 'nearest' })); // in a strip that scrolls
  }
  place(s);
}
// <main>'s box in the shell's own px. Where the zoom can't be asked for, the
// ratio of the measured width to the laid-out one is it (1 in an engine
// whose rects are already in the element's own px).
function place(s) {
  const m = s._winMain;
  if (!m?.isConnected) return;
  const r = m.getBoundingClientRect(), z = s.currentCSSZoom || (m.offsetWidth ? r.width / m.offsetWidth : 1) || 1;
  const box = [r.left, r.top, r.width, r.height].map((v) => `${Math.round(v / z * 100) / 100}px`);
  if (box.join() === s._winBox) return;
  s._winBox = box.join();
  ['--max-l', '--max-t', '--max-w', '--max-h'].forEach((n, i) => s.style.setProperty(n, box[i]));
}
// the px a maximized window's own terminal may be placed in (bx-frame popBounds)
export const paneRect = (c) => c.closest('main')?.getBoundingClientRect() ?? null;

// ---- the switcher and the row of minimized windows ----
// Every window of the screen: its tiles in their order, then the pop-outs.
function entries(s) {
  const tile = (o) => ({ key: tileKey(o.path), path: o.path, name: '' });
  return [...s._shownTiles.map(tile), ...s._spawnWins.map((w) => ({ key: `spawn:${w.id}`, path: framedTile(w.src, s._components).row?.path ?? '', name: w.title, src: w.src }))];
}
function tab(s, e, opts) {
  const c = s._canvas, spawn = !!spawnOfKey(e.key), row = s._components.find((x) => x.path === e.path);
  const fr = spawn ? winEl(s, e.key)?.querySelector('bx-frame') : c?.frameFor(e.path);
  const meta = spawn ? null : fr?.tileMeta, name = e.name || titleOf(e.path, row, meta), glyph = iconOf(row, meta, hasIcon);
  const n = spawn ? 0 : s._prompts?.get(e.path)?.n ?? 0;
  const state = spawn ? fr?.buildState || 'live' : c?._liveOf(e.path) ?? 'live';
  const title = [name, e.src ?? e.path].filter((x, i, a) => x && a.indexOf(x) === i).join(' — ') + (n ? ` — ${promptWords(s._prompts.get(e.path))}` : '');
  return html`<button type="button" class="wtab" data-win=${e.key} title=${title} aria-label=${title} role=${opts.role ?? nothing}
      aria-selected=${opts.role ? (opts.on ? 'true' : 'false') : nothing} tabindex=${opts.role && !opts.on ? '-1' : '0'}
      @pointerdown=${(ev) => ev.stopPropagation()} @click=${opts.act} @dblclick=${opts.dbl ?? nothing}>
    ${tileIcon(e.path, 16, html`<bx-icon name=${glyph || 'window'}></bx-icon>`)}<span class="nm">${name}</span>
    ${liveSquare(state, row?.runtime, fr?.buildRetry)}
    ${meta?.badge ? html`<span class="tbadge">${meta.badge}</span>` : nothing}
    ${n ? html`<bx-icon class="wneed" name="key" data-prompts=${n}></bx-icon>` : nothing}</button>`;
}
// In the maximized window's title bar, where its name was. Arrow keys, Home
// and End move through it, showing each.
export function switcher(s, key) {
  const list = entries(s), keys = list.map((e) => e.key);
  return html`<div class="wtabs" style="--n:${list.length}" role="tablist" aria-label="Windows on this screen"
      @wheel=${(e) => { const el = e.currentTarget; if (!e.deltaX && e.deltaY && el.scrollWidth > el.clientWidth) { el.scrollLeft += e.deltaY; e.preventDefault(); } }}
      @keydown=${(e) => { const to = stepTab(keys, key, e.key); if (to) { e.preventDefault(); maxWindow(s, to, { focus: true }); } }}>
    ${list.map((e) => tab(s, e, { role: 'tab', on: e.key === key, act: () => { if (e.key !== key) maxWindow(s, e.key, { focus: true }); },
      // (two quick clicks on another window's tab only show it: the second falls on it once it is shown)
      dbl: e.key === key ? () => { if (performance.now() - (s._winAt ?? 0) > 600) restoreWindow(s, { focus: true }); } : null }))}</div>`;
}
const minEntries = (s) => (s._mobile || s._mobileOpen ? [] : entries(s).filter((e) => minned(s, e.key)));
// hasMin(s): the row is drawn (main keeps its height free). A maximized
// window's switcher holds them instead.
export const hasMin = (s) => !maxKey(s) && minEntries(s).length > 0;
export const minRow = (s) => (hasMin(s) ? html`<div class="minrow" style="--n:${minEntries(s).length}" role="group" aria-label="Minimized windows">
  ${minEntries(s).map((e) => tab(s, e, { act: () => backWindow(s, e.key, { focus: true }) }))}</div>` : nothing);

// ---- a title bar's own part ----
let last = null;
// headPress(e, key, toggle) → whether the press was the second of a double
// click on a title bar, which maximizes or restores. A drag between the two
// is none.
export function headPress(e, key, toggle) {
  if (e.button !== 0 || e.isPrimary === false || e.target.closest('button, select, a, input')) return false;
  const now = { key, t: e.timeStamp, x: e.clientX, y: e.clientY };
  if (doublePress(last, now)) { last = null; e.preventDefault(); toggle(); return true; }
  last = now;
  const moved = (m) => { if (last === now && Math.hypot(m.clientX - now.x, m.clientY - now.y) >= 5) last = null; if (last !== now) window.removeEventListener('pointermove', moved, true); };
  window.addEventListener('pointermove', moved, true);
  setTimeout(() => window.removeEventListener('pointermove', moved, true), 500);
  return false;
}
// winFor(s): what <bx-canvas> and the pop-outs draw from.
export function winFor(s) {
  const max = maxKey(s), on = !s._mobile;
  return {
    on, max,
    isMin: (key) => minned(s, key),
    switcher: (key) => switcher(s, key),
    // a press on a title bar: true when it is spent (a double click; a
    // maximized window has no place to drag to)
    press: (e, key) => on && (headPress(e, key, () => toggleMax(s, key)) || max === key),
    toggle: (key) => toggleMax(s, key), minimize: (key, o) => minWindow(s, key, o),
    reveal: (path) => revealWindow(s, path),
  };
}
// Minimize (a window that covers others) and Maximize or Restore.
export function winButtons(win, key, name, covers) {
  if (!win?.on) return nothing;
  const big = win.max === key, word = big ? 'Restore' : 'Maximize';
  return html`${covers ? html`<button class="wc min" title="Minimize: it keeps running, at the foot of the canvas" aria-label=${`Minimize ${name}`}
      @click=${() => win.minimize(key, { focus: true })}><bx-icon name="minimize"></bx-icon></button>` : nothing}
    <button class="wc max" title=${big ? 'Restore' : 'Maximize over the canvas (double click on the title bar)'} aria-label=${`${word} ${name}`}
      @click=${() => win.toggle(key)}><bx-icon name=${big ? 'restore' : 'maximize'}></bx-icon></button>`;
}

// foldHeads(c): a title bar too narrow for its name moves controls into ⋯
// (win-state.js FOLD). Read all, then written, after a render and when a
// bar's width changes.
const NAME = 240, TAB = 140, GAPS = 8; // a longer name doesn't cost the bar its controls; the shown window's tab
export function foldHeads(c) {
  if (!c._foldRO && typeof ResizeObserver !== 'undefined') {
    c._foldRO = new ResizeObserver(() => fold(c)); c._foldSeen = new WeakSet();
    document.fonts?.ready.then(() => fold(c)); // the name's width is the font's
  }
  for (const h of c.renderRoot.querySelectorAll('.card > .head')) if (c._foldRO && !c._foldSeen.has(h)) { c._foldSeen.add(h); c._foldRO.observe(h); }
  fold(c);
}
function fold(c) {
  const plan = [...c.renderRoot.querySelectorAll('.card > .head')].map((h) => {
    const w = h.clientWidth;
    if (c.mobile || !w) return [h, ''];
    let need = 10, have = [];
    for (const el of h.children) {
      if (el.classList.contains('spacer')) { have = [...h.children].slice([...h.children].indexOf(el) + 1); break; }
      need += GAPS + (el.classList.contains('t') ? Math.min(NAME, el.querySelector('.nm')?.scrollWidth ?? 0)
        : el.classList.contains('wtabs') ? TAB + 36 * (el.children.length - 1) : el.offsetWidth);
    }
    const names = have.map((b) => ['term', 'adm', 'pin', 'min'].find((n) => b.classList.contains(n)) ?? 'stays');
    return [h, folded(w - need, names).join(' ')];
  });
  for (const [h, f] of plan) if ((h.dataset.fold ?? '') !== f) h.dataset.fold = f;
}

// ---- Document mode: a card as tall as its page, while it fills the canvas ----
// Its cell keeps the height it had, so the rows and the scroll stay. A page
// pinned to its viewport reports the canvas's height meanwhile; its frame
// goes back to the height it had, any other keeps what its page last said.
export function holdDoc(c, max) {
  const was = c._docHold, path = pathOfKey(max);
  if ((was?.path ?? '') === path) return;
  if (was) {
    const fr = c.frameFor(was.path), h = fr?.style.getPropertyValue('--bx-frame-height');
    if (h && fr.offsetHeight && Math.abs(parseFloat(h) - fr.offsetHeight) <= 1) { if (was.v) fr.style.setProperty('--bx-frame-height', was.v); else fr.style.removeProperty('--bx-frame-height'); }
  }
  const cell = path && c._doc ? c._dcell(path) : null;
  c._docHold = path && c._doc ? { path, h: cell?.offsetHeight ?? 0, v: c.frameFor(path)?.style.getPropertyValue('--bx-frame-height') ?? '' } : null;
}
export const docHeld = (c, path) => (c._docHold?.path === path && c._docHold.h ? `min-height:${c._docHold.h}px` : '');

// The harness's handles (hack/ui-harness, through testApi()).
export const winTestApi = (s) => ({
  get maximized() { return maxKey(s); },
  get minimized() { return minEntries(s).map((e) => e.key); },
  maximize: (key) => maxWindow(s, key), restoreWindow: () => restoreWindow(s), minimize: (key) => minWindow(s, key),
});

// The switcher and the row are the title bar's own height; a window's tab is
// as wide as the others, gives way to its icon, then the strip scrolls. The
// shown one keeps its name.
export const winCss = css`
  .wtabs { display: flex; flex: 0 1 calc(var(--n) * 176px); align-self: stretch; min-width: 0; overflow-x: auto; overflow-y: hidden; scrollbar-width: none; }
  .wtabs::-webkit-scrollbar { display: none; }
  .wtab {
    container-type: inline-size; flex: 0 1 176px; min-width: 36px; box-sizing: border-box; height: 27px; display: inline-flex; align-items: center; gap: 6px; padding: 0 9px; margin: 0;
    cursor: pointer; overflow: hidden; border: 0; border-right: 1px solid var(--bx-border, #33353F); border-radius: 0; background: transparent; color: var(--bx-muted, #A3A6B6);
    font: inherit; letter-spacing: inherit; text-align: left;
  }
  .wtab .nm { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .wtab .wneed { color: var(--bx-warn, #F2994A); }
  .wtab .lfail { display: none; }
  .wtab:hover { background: var(--bx-control-hover, #33353F); color: var(--bx-text, #E9EAF0); }
  .wtab[aria-selected="true"] {
    flex: 0 0 176px; background: var(--bx-panel, #1F2028); color: var(--bx-text, #E9EAF0); font-weight: 600; box-shadow: inset 0 -2px 0 var(--bx-accent, #8C9BFF);
  }
  .wtab:focus-visible { outline-offset: calc(-1 * var(--bx-focus-width, 3px)); }
  @container (max-width: 44px) { .wtab > .nm { display: none; } }
  .minrow {
    position: fixed; z-index: 1900; box-sizing: border-box; left: var(--max-l, 0px); top: calc(var(--max-t, 0px) + var(--max-h, 100vh) - 29px); width: calc(var(--n) * 176px + 2px); max-width: var(--max-w, 100vw);
    display: flex; overflow-x: auto; scrollbar-width: none; background: var(--bx-titlebar, #181921); border: 1px solid var(--bx-window-border, #666A7E); border-bottom: 0;
  }
  .minrow .wtab { flex: 0 1 176px; }
  .minrow .wtab:last-child { border-right: 0; }
`;
// A maximized card: over <main>'s box, everything else on the canvas hidden
// (visibility: nothing unmounts, nothing reflows, nothing takes the focus). One put aside is moved out of view as
// well: a page can't tell that it isn't drawn, and it can see (IntersectionObserver) that it isn't in view: a chat
// left open in one would count what comes as read.
const over = css`position: fixed; left: var(--max-l, 0px); top: var(--max-t, 0px); width: var(--max-w, 100vw); height: var(--max-h, 100vh); box-sizing: border-box; border: 0; border-radius: 0; box-shadow: none; visibility: visible;`;
export const maxCardCss = css`
  :host([data-max]) .canvas, :host([data-max]) .doc, :host([data-max]) .tiled, :host([data-max]) .float, :host([data-max]) > .empty, .float.minned { visibility: hidden; }
  :host([data-max]) .empty { visibility: hidden; }
  .float.minned { translate: -200vw 0; }
  .card.maxw { ${over} z-index: 90; }
  .card.maxw .head, .card.maxw .head:active { cursor: default; padding-left: 0; }
  .card.maxw .cbody { flex: 1; overflow: hidden; position: relative; }
  .card.maxw .cbody > bx-frame { position: absolute; inset: 0; --bx-frame-height: 100% !important; }
  .card .head[data-fold~="term"] .term, .card .head[data-fold~="adm"] .adm, .card .head[data-fold~="pin"] .pin, .card .head[data-fold~="min"] .min { display: none; }
`;
export const maxSpawnCss = css`
  .spawn.under, .spawn.minned { visibility: hidden; }
  .spawn.minned { translate: -200vw 0; }
  .spawn.maxw { ${over} z-index: 90; }
  .spawn.maxw .shead, .spawn.maxw .shead:active { cursor: default; padding-left: 0; }
  .spawn.maxw > .rsz { display: none; }
  .spawn .shead .wtabs { margin-right: auto; }
  main.hasmin { padding-bottom: 43px; }
  .side-handle { z-index: 91; }
  bx-agent-dock:not([full]) { z-index: 91; }
`;
