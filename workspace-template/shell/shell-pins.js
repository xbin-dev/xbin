/**
 * shell-pins.js — tiles pinned in the top bar (D437), in the shell `s`. A pin is
 * a tile's icon in the bar, right of the screen tabs; a click opens the tile
 * in a window over whatever tab is shown, another hides it, its page kept. The
 * window is the shell's, as a tile's pop-out is: on no screen, in no layout, and
 * there while the tabs change. Where each was put is remembered. The rules are
 * tile-pins.js's (pure); the list is the layout's `side.pins`.
 *
 *   tilePins(s)      the pins, in the top bar
 *   pinWindows(s)    their windows, after the pop-outs
 *   followPins(s)    → stop: the page's drags, clicks and windows coming to the front
 *   pinsUpdated(s)   after each render: the bar takes drags, windows of tiles that went close
 *   pinState(s), pinActions(s)  the tile menu's part (menus.js)
 *   pinsTestApi(s)   the harness's handle (bx-shell testApi)
 *
 * What is let go on the bar is pinned: a tile's row from the sidebar, or a
 * tile's window dragged up by its title bar. The canvas's drags go through
 * s._canvas.toBar (barDrag below): over the bar a drag is as if cancelled, so
 * the window stands where it was before it is let go. The pins move apart for
 * it as the tabs do (tab-drag.js), drawn on the elements: no render of the
 * shell, nothing of the open tiles.
 *
 * A pin's window stacks with the floats and pop-outs (zorder.js); the one
 * pressed last is also over the tiles' terminal windows, which start higher,
 * until one of those comes to the front.
 */
import { html, css, nothing, repeat, keyed } from 'lit';
import { dragPointer, deepActive } from '/vendor/bx-kit.js';
import { titleOf } from '/vendor/tile-meta.js';
import { resizeCorner } from '/vendor/win-resize.js';
import { liveSquare, spawnTitle, STATUS } from './shell-kit.js';
import { tileIcon } from './shell-icons.js';
import { offloaded, unlisted, openHere } from './menus.js';
import { promptWords } from './prompts.js';
import { mobileToggle } from './shell-mobile.js';
import { above, frontWindow, onWindowFront } from './zorder.js';
import { headPress, winButtons } from './win-max.js';
import { readPins, place, remove, setBox, slotAt, shifts, beforeAt, fit, covered, firstBox, DEF_W, DEF_H } from './tile-pins.js';

const TILE = 'application/bx-comp'; // a sidebar row's drag
const GAP = 2; // px between two pins (.pins)
const pins = (s) => readPins(s._side);
const rowOf = (s, path) => s._components.find((c) => c.path === path);
const there = (s, path) => { const c = rowOf(s, path); return !!c && !unlisted(c) && !offloaded(c); };
const shown = (s) => pins(s).filter((p) => there(s, p.path));
const top = (s) => s.renderRoot.querySelector('.top');
const group = (s) => s.renderRoot.querySelector('.pins');
const pinEl = (s, path) => group(s)?.querySelector(`[data-pin="${CSS.escape(path)}"]`);
const winEl = (s, path) => s.renderRoot.querySelector(`.pinw[data-pin-window="${CSS.escape(path)}"]`);

// ---- pinning ----
const keep = (s, next) => { if (next !== s._side.pins) s._saveSide({ pins: next }); };
function pin(s, path, before = null) {
  if (!there(s, path)) return;
  const was = pins(s), next = place(was, path, before);
  if (next !== was) keep(s, next);
  s.updateComplete.then(() => pinEl(s, path)?.scrollIntoView({ block: 'nearest', inline: 'nearest' }));
}
function unpin(s, path) { close(s, path); keep(s, remove(pins(s), path)); }
export const pinState = (s) => ({ topPins: new Set(pins(s).map((p) => p.path)) });
export const pinActions = (s) => ({ topPin: (path) => (pins(s).some((p) => p.path === path) ? unpin(s, path) : pin(s, path)) });

// ---- the windows: s._pinWins, {path, shown, big: maximized, n: its page's number, box, z, over} in the order they opened ----
const key = (path) => `pin:${path}`;
const wins = (s) => s._pinWins ?? [];
const winOf = (s, path) => wins(s).find((w) => w.path === path);
const zOf = (w) => w.over || w.z;
const byZ = (s) => wins(s).filter((w) => w.shown).sort((a, b) => zOf(a) - zOf(b));
// the shell's zoom (a person's font size): the pointer's px over the shell's own
const zoom = (s) => { const t = top(s); return s.currentCSSZoom || (t?.offsetWidth ? t.getBoundingClientRect().width / t.offsetWidth : 1) || 1; };
/** the page under the top bar, in the shell's px */
function area(s) {
  const z = zoom(s), y = Math.round((top(s)?.getBoundingClientRect().bottom ?? 0) / z);
  return { x: 0, y, w: Math.floor(innerWidth / z), h: Math.floor(innerHeight / z) - y };
}
const boxOf = (s, w, a) => (s._mobile || w.big ? a : fit(w.box, a));

// the tiles' terminal windows, open (bx-frame popZ; an older xbind's doesn't say: a window opens under them there)
const terms = (s) => (s._canvas?.frames() ?? []).filter((f) => f.popZ);
function raise(s, w) {
  if (w.shown && s._front === key(w.path)) return;
  const most = Math.max(0, ...terms(s).map((f) => f.popZ), ...wins(s).map((o) => o.over));
  Object.assign(w, { shown: true, z: above(s._floatTop), over: most ? most + 1 : 0 });
  if (s._mobile) for (const o of wins(s)) o.shown = o === w; // a phone shows one: another tile's is hidden, not closed
  frontWindow(key(w.path));
  s.requestUpdate();
}
const gone = (s, path) => { if (s._front === key(path)) frontWindow(''); s.requestUpdate(); };
function hide(s, w) { w.shown = false; w.over = 0; gone(s, w.path); }
function close(s, path) { if (winOf(s, path)) { s._pinWins = wins(s).filter((w) => w.path !== path); gone(s, path); } }
// a click on the pin: open, or hidden again; one that is under another window comes to the front
function press(s, path, el) {
  const a = area(s), w = winOf(s, path);
  if (w?.shown) {
    const z = zoom(s), isOver = (o) => o !== w && zOf(o) > zOf(w);
    const over = [...byZ(s).filter(isOver).map((o) => boxOf(s, o, a)), ...s._spawnWins.filter((o) => !o.min && isOver(o)),
      ...terms(s).filter((f) => f.popZ > zOf(w)).map((f) => f.popBox()).map((b) => ({ x: b.x / z, y: b.y / z, w: b.w / z, h: b.h / z }))];
    if (covered(boxOf(s, w, a), over)) raise(s, w); else hide(s, w);
    return;
  }
  if (w) { raise(s, w); return; }
  const p = pins(s).find((x) => x.path === path) ?? {}, size = p.w ? { w: p.w, h: p.h } : { w: DEF_W, h: DEF_H };
  const n = { path, shown: false, big: false, n: 0, z: 0, over: 0,
    box: 'x' in p ? { x: p.x, y: p.y, ...size } : firstBox(el.getBoundingClientRect().left / zoom(s), a, byZ(s).map((o) => fit(o.box, a)), size) };
  s._pinWins = [...wins(s), n]; // at the end: a window that moved in the DOM would load its page again
  raise(s, n);
}
const setPlace = (s, w, box) => { w.box = box; keep(s, setBox(pins(s), w.path, box)); };
const grow = (s, w) => { w.big = !w.big; raise(s, w); s.requestUpdate(); };

function move(s, w, e) {
  if (s._mobile || headPress(e, key(w.path), () => grow(s, w)) || w.big || e.button !== 0 || e.target.closest('button')) return;
  e.preventDefault();
  const el = winEl(s, w.path), a = area(s), z = zoom(s), from = fit(w.box, a), { clientX: x, clientY: y } = e;
  let at = from;
  const put = (b) => { at = b; el.style.left = `${b.x}px`; el.style.top = `${b.y}px`; };
  dragPointer({ ev: e, onMove: (m) => put(fit({ ...from, x: from.x + (m.clientX - x) / z, y: from.y + (m.clientY - y) / z }, a)),
    onUp: () => { if (at.x !== from.x || at.y !== from.y) setPlace(s, w, at); }, onCancel: () => put(from) });
}
function windowMenu(s, w, name, at) {
  const { path } = w, open = !s._mobileOpen && s._isOpen(path);
  const here = openHere(path, s._mobileOpen ? {} : s._menuState(), { openTile: () => { mobileToggle(s, path) || s._openFromMenu(path); hide(s, w); } });
  s._menu = { ...at, sheet: s._mobile, title: name, tile: path, items: [
    { ...here, disabled: open, hint: open ? 'open' : '' },
    { icon: 'refresh', label: 'Reload', action: () => { w.n++; s.requestUpdate(); } },
    { kind: 'sep' },
    { icon: 'pin', label: 'Unpin', title: 'out of the top bar', action: () => unpin(s, path) },
  ] };
}
function windowTpl(s, w, a) {
  const { path } = w, fr = winEl(s, path)?.querySelector('bx-frame'), row = rowOf(s, path), name = titleOf(path, row, fr?.tileMeta);
  const big = w.big && !s._mobile, b = boxOf(s, w, a);
  const place = big ? '' : s._mobile ? `left:0; top:${a.y}px; right:0; bottom:0; ` : `left:${b.x}px; top:${b.y}px; width:${b.w}px; height:${b.h}px; `;
  return html`
    <div class="spawn pinw ${s._front === key(path) ? 'active' : ''} ${big ? 'maxw' : ''} ${s._mobile ? 'sheet' : ''} ${w.shown ? '' : 'minned'}" data-pin-window=${path}
         role="dialog" aria-label=${name} style="${place}z-index:${zOf(w)}" @pointerdown=${() => raise(s, w)}
         @bx-contextmenu=${(e) => { e.stopPropagation(); s._openTileMenu({ clientX: e.detail.x, clientY: e.detail.y }, path, null, { selection: e.detail.selection || '', html: e.detail.html || '' }); }}>
      <div class="shead" @pointerdown=${(e) => move(s, w, e)} @contextmenu=${(e) => { e.preventDefault(); windowMenu(s, w, name, { x: e.clientX, y: e.clientY, anchor: null }); }}>
        ${spawnTitle(name, path, s._components, s._who)}
        ${liveSquare(fr?.buildState || 'live', row?.runtime, fr?.buildRetry)}
        <span class="sfrom" title=${path}>${path}</span>
        <button class="wc" title="window menu" aria-label="menu of ${name}" @click=${(e) => { const r = e.currentTarget.getBoundingClientRect(); windowMenu(s, w, name, { x: r.left, y: r.bottom, anchor: r }); }}><bx-icon name="ellipsis"></bx-icon></button>
        ${winButtons({ on: !s._mobile, max: big ? key(path) : '', toggle: () => grow(s, w) }, key(path), name)}
        <button class="wc close" title="close" aria-label="close ${name}" @click=${() => { close(s, path); pinEl(s, path)?.focus(); }}><bx-icon name="xmark"></bx-icon></button>
      </div>
      <div class="sbody">${keyed(w.n, html`<bx-frame src=${path} height="100%" no-edit style="position:absolute; inset:0"></bx-frame>`)}</div>
      ${resizeCorner({ onUp: (ww, hh) => { const c = fit(w.box, area(s)); if (ww !== c.w || hh !== c.h) setPlace(s, w, { ...c, w: ww, h: hh }); } })}
    </div>`;
}
export function pinWindows(s) {
  if (!wins(s).length) return nothing;
  const a = area(s);
  s._pinArea = JSON.stringify(a);
  return repeat(wins(s), (w) => w.path, (w) => windowTpl(s, w, a));
}

// ---- the pins ----
function pinTpl(s, { path }) {
  const row = rowOf(s, path), st = s._status?.[path], bad = st?.level === 'warn' || st?.level === 'error', pq = s._prompts?.get(path), w = winOf(s, path);
  const name = titleOf(path, row, winEl(s, path)?.querySelector('bx-frame')?.tileMeta);
  const more = [bad ? `${STATUS[st.level].word}${st.message ? `: ${st.message}` : ''}` : '', pq?.n ? promptWords(pq) : ''].filter(Boolean).map((t) => ` — ${t}`).join('');
  const menu = (e) => s._openTileMenu(e, path, e ? null : pinEl(s, path));
  return html`<button type="button" class="pin ${bad ? `st-${st.level}` : ''}" data-pin=${path} aria-pressed=${w?.shown ? 'true' : 'false'} title=${name + more} aria-label=${name + more}
      @click=${(e) => press(s, path, e.currentTarget)} @contextmenu=${menu}
      @pointerdown=${(e) => { s._pressStart(e, () => menu(null)); lift(s, path, e); }}
      @pointermove=${(e) => s._pressMove(e)} @pointerup=${() => s._pressCancel()} @pointercancel=${() => s._pressCancel()} @pointerleave=${() => s._pressCancel()}>
    ${tileIcon(path, 16, html`<bx-icon name="window"></bx-icon>`)}${pq?.n ? html`<bx-icon class="pneed" name="key" size="12" data-prompts=${pq.n}></bx-icon>` : nothing}${bad ? html`<span class="pdot"></span>` : nothing}
  </button>`;
}
// an end that has more past it fades out (.pins)
function edges(g) {
  const past = g.scrollWidth - g.clientWidth - g.scrollLeft;
  g.style.setProperty('--before', g.scrollLeft > 1 ? '16px' : '0px');
  g.style.setProperty('--after', past > 1 ? '16px' : '0px');
}
export function tilePins(s) {
  const list = shown(s);
  return html`<div class="pins" role="group" aria-label="pinned tiles" ?data-none=${!list.length} style="--least:${Math.min(2, list.length)}" @scroll=${(e) => edges(e.currentTarget)} @wheel=${(e) => {
      const el = e.currentTarget; // a mouse wheel scrolls them sideways, as it does the tabs
      if (!e.deltaX && e.deltaY && el.scrollWidth > el.clientWidth) { el.scrollLeft += e.deltaY; e.preventDefault(); }
    }}>${repeat(list, (p) => p.path, (p) => pinTpl(s, p))}</div>`;
}

// ---- dragging ----
/** hover(s, path, x): the pins make room for path at the pointer's x: s._pinDrag, {path, at}. */
function hover(s, path, x) {
  const g = group(s), list = [...g.querySelectorAll('.pin')], from = list.findIndex((el) => el.dataset.pin === path);
  g.toggleAttribute('data-hold', from < 0); // (first: it makes the group a place wider)
  g.setAttribute('data-dragging', '');
  let ghost = g.querySelector('.pinghost');
  if (from >= 0) ghost?.remove();
  else if (!ghost) {
    ghost = document.createElement('div');
    ghost.className = 'pinghost';
    if (path) { const i = document.createElement('bx-tile-icon'); i.setAttribute('tile', path); i.setAttribute('size', '16'); ghost.append(i); }
    g.append(ghost);
  }
  const z = zoom(s), r = g.getBoundingClientRect(), in_ = (x - r.left) / z, step = (list[0] ?? ghost).offsetWidth + GAP;
  if (g.scrollWidth > g.clientWidth) g.scrollLeft += in_ < step / 2 ? -step / 2 : in_ > g.clientWidth - step / 2 ? step / 2 : 0; // on to what is out of view
  const at = slotAt(list.length + (from < 0 ? 1 : 0), in_ + g.scrollLeft, step), dx = shifts(list.length, from, at);
  list.forEach((el, i) => { el.style.translate = dx[i] ? `${dx[i] * step}px 0` : ''; el.toggleAttribute('data-dragged', i === from); });
  if (from < 0) ghost.style.left = `${at * step}px`;
  s._pinDrag = { path, at };
}
function clear(s) {
  s._pinDrag = null;
  const g = group(s);
  for (const n of ['data-hold', 'data-dragging']) g?.removeAttribute(n);
  g?.querySelector('.pinghost')?.remove();
  for (const el of g?.querySelectorAll('.pin') ?? []) { el.style.translate = ''; el.removeAttribute('data-dragged'); }
}
const letGo = (s, path) => { const at = s._pinDrag?.at ?? Infinity; clear(s); pin(s, path, beforeAt(shown(s).map((p) => p.path), path, at)); };
const onBar = (s, e) => { const r = top(s)?.getBoundingClientRect(); return !!r && e.clientX >= r.left && e.clientX <= r.right && e.clientY >= r.top && e.clientY <= r.bottom; };

/** barDrag(s, path, opts) → a window's drag (dragPointer's opts) that pins the tile when it is let go on the bar, the window back where it was. */
function barDrag(s, path, o) {
  if (!there(s, path)) return o;
  let on = false, out = !onBar(s, o.ev); // (a float standing over the bar is dragged off it first)
  const off = () => { if (on) { on = false; clear(s); } };
  return { ...o,
    onMove: (e) => {
      if (out && onBar(s, e)) { if (!on) { on = true; o.onCancel(); } hover(s, path, e.clientX); return; }
      out ||= !onBar(s, e);
      off();
      o.onMove(e);
    },
    onUp: (e) => { if (on) letGo(s, path); else o.onUp(e); },
    onCancel: () => { off(); o.onCancel(); } };
}
// a pin taken by the pointer: past a few px it is a drag, and the click never comes (the drag's shield has it)
function lift(s, path, e) {
  if (e.button !== 0 || s._mobile) return;
  const stop = () => { for (const [n, f] of [['pointermove', go], ['pointerup', stop], ['pointercancel', stop]]) removeEventListener(n, f, true); };
  const go = (m) => {
    if (Math.hypot(m.clientX - e.clientX, m.clientY - e.clientY) < 5) return;
    stop();
    const at = (v) => { if (onBar(s, v)) hover(s, path, v.clientX); else clear(s); };
    dragPointer({ ev: m, onMove: at, onUp: () => { if (s._pinDrag) letGo(s, path); }, onCancel: () => clear(s) });
    at(m);
  };
  for (const [n, f] of [['pointermove', go], ['pointerup', stop], ['pointercancel', stop]]) addEventListener(n, f, true);
}
// a tile's row dragged over the bar, the tabs too. dragenter is taken as well: the pins move under the pointer, and a
// drop before the new one's first dragover would be refused (tab-drag.js)
function takeRows(s, bar) {
  const mine = (e) => !s._mobile && e.dataTransfer.types.includes(TILE);
  const over = (e) => { if (!mine(e)) return; e.preventDefault(); e.dataTransfer.dropEffect = 'move'; hover(s, s._dragTile ?? '', e.clientX); };
  bar.addEventListener('dragenter', over);
  bar.addEventListener('dragover', over);
  bar.addEventListener('dragleave', (e) => { if (s._pinDrag && !bar.contains(e.relatedTarget)) clear(s); });
  bar.addEventListener('drop', (e) => { if (!mine(e)) return; over(e); e.stopPropagation(); letGo(s, e.dataTransfer.getData(TILE)); });
}

export function followPins(s) {
  // a click into a window's page reaches the shell as its frame taking the focus (bx-canvas raiseFocusedFloat)
  const focused = () => setTimeout(() => {
    const el = deepActive(), fr = el?.tagName === 'IFRAME' ? el.getRootNode()?.host : null, win = (fr ?? el)?.closest?.('.pinw');
    if (!win || (fr?.reloading && !fr.hovered)) return;
    const w = winOf(s, win.dataset.pinWindow);
    if (w?.shown) raise(s, w);
  }, 0);
  const front = onWindowFront((k) => { // a terminal or a pop-out brought to the front is over them
    if (!/^(pop|spawn):/.test(k)) return;
    // …not a terminal that opens by itself on the tab just shown, as it was left there
    if (s._pinCalm && k.startsWith('pop:')) { queueMicrotask(() => { for (const w of byZ(s)) raise(s, w); }); return; }
    if (!wins(s).some((w) => w.over)) return;
    for (const w of wins(s)) w.over = 0;
    s.requestUpdate();
  });
  const start = (e) => { if (e.dataTransfer?.types.includes(TILE)) s._dragTile = e.dataTransfer.getData(TILE); };
  const acted = () => { s._pinCalm = false; };
  const end = () => { s._dragTile = undefined; if (s._pinDrag) clear(s); };
  const on = [['blur', focused], ['focusin', focused], ['dragstart', start], ['dragend', end]];
  for (const [n, f] of on) addEventListener(n, f);
  for (const n of ['pointerdown', 'keydown']) addEventListener(n, acted, true);
  return () => { front(); for (const [n, f] of on) removeEventListener(n, f); for (const n of ['pointerdown', 'keydown']) removeEventListener(n, acted, true); };
}
export function pinsUpdated(s) {
  const bar = top(s);
  if (bar && s._pinBar !== bar) { s._pinBar = bar; takeRows(s, bar); }
  if (group(s)) edges(group(s));
  if (s._canvas) s._canvas.toBar ??= (path, o) => barDrag(s, path, o);
  if (!wins(s).length) { s._pinTab = s._active; return; }
  if (s._compsLoaded) { const have = new Set(shown(s).map((p) => p.path)); for (const w of wins(s)) if (!have.has(w.path)) close(s, w.path); }
  if (JSON.stringify(area(s)) !== s._pinArea) s.requestUpdate(); // a banner came or went over the bar
  if (s._pinTab === s._active) return;
  s._pinTab = s._active; // another tab: its floats are under them too
  s._pinCalm = true;
  if (byZ(s).some((w) => w.z <= s._floatTop)) { for (const w of byZ(s)) w.z = above(s._floatTop); s.requestUpdate(); }
}

export const pinsTestApi = (s) => ({
  get pins() { return shown(s).map((p) => p.path); },
  get pinWindows() { return wins(s).map((w) => ({ path: w.path, shown: w.shown, big: w.big, front: s._front === key(w.path) })); },
  pinFrame: (path) => winEl(s, path)?.querySelector('bx-frame') ?? null,
});

// The pins give way before the tabs do, down to two of them, then scroll; the
// tabs keep 240 px while there is any other room to take.
export const pinsCss = css`
  .top .tabs { flex: 1 100 240px; }
  /* (.pin alone would be the pinned tabs' too, D436) */
  .pins { position: relative; flex: 0 10000 auto; min-width: calc(var(--least) * (var(--bx-control-h, 28px) + ${GAP}px)); height: 100%; display: flex; align-items: center; gap: ${GAP}px; overflow-x: auto; overflow-y: hidden; scrollbar-width: none;
    mask-image: linear-gradient(to right, transparent, currentColor var(--before, 0px), currentColor calc(100% - var(--after, 0px)), transparent); }
  .pins::-webkit-scrollbar { display: none; }
  @media (max-width: 900px) { .pins { min-width: min(var(--bx-control-h, 28px), var(--least) * 100px); } }
  .pins[data-none]:not([data-hold]) { display: none; }
  .pins[data-hold] { padding-right: calc(var(--bx-control-h, 28px) + ${GAP}px); }
  .pins :is(.pin, .pinghost) { box-sizing: border-box; flex: none; display: inline-flex; align-items: center; justify-content: center; width: var(--bx-control-h, 28px); height: var(--bx-control-h, 28px); }
  .pins .pin { position: relative; padding: 0; cursor: pointer; background: transparent; border: 0; border-radius: var(--bx-radius, 2px); color: var(--bx-muted, #A3A6B6); }
  .pins .pin:hover { background: var(--bx-hover, #2A2B34); }
  .pins .pin[aria-pressed="true"] { background: var(--bx-control-hover, #33353F); box-shadow: inset 0 -2px 0 var(--bx-accent, #8C9BFF); }
  .pins .pin:focus-visible { outline-offset: calc(-1 * var(--bx-focus-width, 3px)); box-shadow: none; }
  .pins .pin .pdot { position: absolute; right: 2px; bottom: 2px; width: 8px; height: 8px; box-sizing: border-box; background: var(--st); border: 1px solid var(--bx-pane-bar-to, #26272F); }
  .pins .pin .pneed { position: absolute; right: 1px; top: 1px; padding: 0 0 1px 1px; line-height: 0; background: var(--bx-pane-bar, #1F2028); color: var(--bx-warn, #F2994A); }
  .pins[data-dragging] .pin { transition: translate var(--bx-dur-ui, 120ms) var(--bx-ease-out, cubic-bezier(0.16, 1, 0.3, 1)); }
  .pins[data-dragging] .pin:hover { background: none; }
  .pins .pin[data-dragged], .pinghost { opacity: 0.55; outline: 1px dashed var(--bx-accent, #8C9BFF); outline-offset: -1px; }
  .pinghost { position: absolute; top: calc(50% - var(--bx-control-h, 28px) / 2); pointer-events: none; }
  .spawn.pinw { min-width: 240px; min-height: 160px; }
  .spawn.pinw.minned { visibility: hidden; translate: -200vw 0; } /* (win-max.js: out of view, so its page knows) */
  .spawn.pinw.maxw .shead { padding-left: 10px; }
  .spawn.pinw.sheet { border: 0; border-radius: 0; box-shadow: none; min-width: 0; }
  .spawn.pinw.sheet .shead { cursor: default; }
`;
