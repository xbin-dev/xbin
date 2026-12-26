/**
 * xb/render-lists.js — rows and lists beyond the plain row (D419;
 * docs/native-patterns.md "Rows and lists"), as the app draws them:
 *
 *   - `separator`: a line with a word on it, a day in the reader's own;
 *   - a row with a person (`avatar`, `unread`, `text`, `marks`, `chips`, the
 *     time on the title's line): rowBody, for a row that uses one of them;
 *   - a row's small picture (`picture`, rev 7) in the place of its icon;
 *   - a row's gestures: a swipe either way with a pointer, a right click or a
 *     long press for the menu, a drag to another place where the list has
 *     `reorder`, a tap or a drag down the circles while it is `selecting`;
 *   - a swiped `menu`'s choices as a sheet of actions, and the strip of
 *     letters of a list whose sections carry an `index`.
 *
 * list(), row() and section() themselves are in xb/render-structure.js; the
 * rules a drop and a pick follow are xb/rt-lists.js, the runtime's own.
 */
import { css } from '/vendor/lit-all.min.js';
import { html, svg, nothing, P, cls, tone, icon, markTpl, str } from '/vendor/xb/render-base.js';
import { atMs, dayText, initials } from '/vendor/xb/kit-format.js';
import { liveOf } from '/vendor/xb/steps-rules.js';
import { press } from '/vendor/xb/render-controls.js';
import { dropBefore, groupsOf, moveRow, pick } from '/vendor/xb/rt-lists.js';

const LONG_PRESS = 450; // ms held before a menu opens or a row lifts
const SWIPE_BUTTON = 76; // px, one swipe button
const TONES = ['muted', 'accent', 'ok', 'warn', 'danger'];

// ── separator ───────────────────────────────────────────────────────────────
function separator(n, cx) {
  const p = P(n);
  const day = atMs(p.at) !== null;
  const words = str(p.text) || (day ? dayText(p.at, cx.v.clock(), cx.v.locale || undefined) : '');
  return html`<xb-separator data-k=${n.k} class=${cls('sep', tone(p.tone), cx.place === 'group' && 'in-list')} data-ticks=${day && !p.text ? '' : nothing}
    role="separator" aria-label=${words || nothing}><i></i>${words ? html`<span>${words}</span><i></i>` : nothing}</xb-separator>`;
}

// ── actions: what swipes, what the menu holds ───────────────────────────────
const edgeOf = (a) => (P(a).edge === 'leading' ? 'leading' : 'trailing');
const placed = (n, where) => n.t !== 'button' || !P(n).place || P(n).place === 'both' || P(n).place === where;

/** menuOf(row, acts) → the menu of a row's (a message's) `actions` as one node: the leading edge's first, without what only swipes; null when it is empty. */
export function menuOf(row, acts) {
  const order = [...acts.filter((a) => edgeOf(a) === 'leading'), ...acts.filter((a) => edgeOf(a) !== 'leading')];
  const groups = order.map((a) => tidy((a.c || []).filter((c) => placed(c, 'menu')))).filter((g) => g.length);
  if (!groups.length) return null;
  if (acts.length === 1 && groups[0].length === (acts[0].c || []).length) return acts[0];
  return { k: `${row.k}#actions`, t: 'actions', c: groups.flatMap((g, i) => (i ? [{ k: `${row.k}#sep${i}`, t: 'divider' }, ...g] : g)) };
}
// no divider first, last or beside another
const tidy = (c) => c.filter((x, i) => x.t !== 'divider' || (c.slice(0, i).some((y) => y.t !== 'divider') && c[i + 1] && c[i + 1].t !== 'divider'));

/** opensByPress(acts) → whether the menu has no ⋯ (`menu="press"`). */
export const opensByPress = (acts) => acts.some((a) => P(a).menu === 'press');

// swipesOf(acts, edge) → {items, first}: from the row's middle to its edge as
// the app lays them out (the last outermost, or with `full` the first)
function swipesOf(acts, edge) {
  const mine = acts.filter((a) => edgeOf(a) === edge);
  const items = mine.flatMap((a) => (a.c || []).filter((c) => (c.t === 'button' || c.t === 'menu') && placed(c, 'swipe')));
  const full = mine.some((a) => P(a).full === true);
  return { items: edge === 'trailing' && full ? [...items.slice(1), items[0]].filter(Boolean) : items, first: full ? items[0] : null };
}

function runSwipe(n, cx) {
  if (n.t !== 'menu') { press(n, cx.v); return; }
  cx.v._overlay = { kind: 'choices', n };
  cx.update();
}

// swipeStrip(n, acts, cx): the buttons a swiped row uncovers
export function swipeStrip(n, acts, cx) {
  const sw = cx.ui(n.k).swipe;
  if (!sw) return nothing;
  const edge = sw.dx < 0 ? 'trailing' : 'leading';
  const { items } = swipesOf(acts, edge);
  if (!items.length) return nothing;
  const run = (c) => (e) => { e.stopPropagation(); cx.ui(n.k).swipe = null; cx.update(); runSwipe(c, cx); };
  return html`<div class=${`row-swipes ${edge}`} style=${`width:${Math.max(Math.abs(sw.dx), 1)}px`}>${items.map((c) => {
    const p = P(c);
    const t = p.role === 'destructive' ? 'danger' : TONES.includes(p.tone) ? p.tone : edge === 'leading' ? 'accent' : 'plain';
    return html`<button class=${`sw sw-${t}`} ?disabled=${!!p.disabled || !!p.busy} data-act=${c.k} @click=${run(c)}>${p.icon ? icon(p.icon) : nothing}<span>${str(p.label)}</span></button>`;
  })}</div>`;
}

// choicesOf(menu) → a swiped menu's buttons, those of a menu inside it under its name
const choicesOf = (menu, under = '') => (menu.c || []).flatMap((c) => (c.t === 'menu' ? choicesOf(c, `${under}${str(P(c).label)}: `)
  : c.t === 'button' ? [{ n: c, label: under + str(P(c).label) }] : []));

/** choicesTpl(view, o): the sheet of actions of a swiped `menu` (the view's overlay `choices`). */
export function choicesTpl(view, o) {
  const n = view.find(o.n.k) || o.n;
  return html`<div class="ov"><div class="ov-scrim" @click=${() => view.closeOverlay()}></div>
    <div class="as choices" role="dialog" aria-label=${str(P(n).label) || 'Choose'}>
      <div class="as-group">${P(n).label ? html`<div class="as-head"><div class="as-t">${P(n).label}</div></div>` : nothing}
        ${choicesOf(n).map(({ n: b, label }) => html`<button class=${cls('as-btn', P(b).role === 'destructive' && 'danger')} ?disabled=${!!P(b).disabled || !!P(b).busy}
          data-act=${b.k} @click=${() => { view.closeOverlay(); press(b, view); }}>${label}</button>`)}</div>
      <button class="as-btn as-cancel" @click=${() => view.closeOverlay()}>Cancel</button></div></div>`;
}

// ── picking and dragging: what a list tells its rows (cx.x.list) ────────────
/** listState(n, cx) → {n, picking, picked, reorder} for the rows of list `n` (dragged only where the tile hears `move`). */
export function listState(n, cx) {
  const sel = cx.val(n, 'selected', []);
  return { n, picking: cx.val(n, 'selecting', false) === true, picked: new Set(Array.isArray(sel) ? sel : []), reorder: P(n).reorder === true && cx.on(n, 'move') };
}

function setPicked(state, keys, on, cx) {
  const now = cx.val(state.n, 'selected', []);
  const next = pick(state.n, Array.isArray(now) ? now : [], keys, on);
  cx.emit(state.n, 'select', { keys: next });
}
export const togglePick = (row, state, cx) => setPicked(state, [row.k], !state.picked.has(row.k), cx);

// sweep: from one circle down (or up) the others — each one passed takes the state the first one got
function sweep(row, state, cx) {
  return (e) => {
    if (e.button) return;
    e.preventDefault();
    e.stopPropagation();
    const on = !state.picked.has(row.k);
    const view = cx.v.renderRoot;
    const at = (y) => [...view.querySelectorAll(`[data-k="${CSS.escape(state.n.k)}"] xb-row.picking`)].findIndex((el) => { const r = el.getBoundingClientRect(); return y >= r.top && y < r.bottom; });
    const rows = [...view.querySelectorAll(`[data-k="${CSS.escape(state.n.k)}"] xb-row.picking`)].map((el) => el.dataset.k);
    const from = rows.indexOf(row.k);
    let last = -1;
    const go = (y) => {
      const i = at(y);
      if (i < 0 || i === last) return;
      last = i;
      setPicked(state, rows.slice(Math.min(from, i), Math.max(from, i) + 1), on, cx);
    };
    go(e.clientY);
    const move = (m) => go(m.clientY);
    const up = () => { window.removeEventListener('pointermove', move); window.removeEventListener('pointerup', up); window.removeEventListener('pointercancel', up); };
    window.addEventListener('pointermove', move);
    window.addEventListener('pointerup', up);
    window.addEventListener('pointercancel', up);
  };
}

/** pickCircle(n, state, cx): the circle before a row while its list is `selecting`. */
export function pickCircle(n, state, cx) {
  const on = state.picked.has(n.k);
  return html`<button class=${cls('row-pick', on && 'on')} role="checkbox" aria-checked=${String(on)} aria-label=${str(P(n).title) || 'row'}
    @pointerdown=${sweep(n, state, cx)} @keydown=${(e) => { if (e.key === ' ' || e.key === 'Enter') { e.preventDefault(); togglePick(n, state, cx); } }}>${icon(on ? 'check-circle' : 'circle')}</button>`;
}

/** dragHandle(n, state, cx): the handle at a row's end while its list is `selecting` and takes `reorder`. */
export const dragHandle = (n, state, cx) => html`<span class="row-grip" aria-hidden="true" @pointerdown=${(e) => { if (!e.button) { e.preventDefault(); e.stopPropagation(); drag(n, state, cx, e.clientY); } }}><svg class="ic" viewBox="0 0 24 24"
  stroke="currentColor" stroke-width="2" stroke-linecap="round">${svg`<path d="M5 8h14M5 12h14M5 16h14"/>`}</svg></span>`;

// drag(n, state, cx, y0): the row follows the pointer; let go, it stands
// where the line shows (its list's copy of the order at once, `move` to the tile)
function drag(n, state, cx, y0) {
  const u = cx.ui(n.k);
  const group = groupsOf(state.n).find((g) => (g.c || []).some((c) => c.k === n.k));
  if (!group) return;
  const root = cx.v.renderRoot;
  const boxes = group.c.map((c) => root.querySelector(`[data-k="${CSS.escape(c.k)}"]`)?.getBoundingClientRect());
  u.drag = { dy: 0 };
  let to = -1;
  const move = (e) => {
    const i = boxes.findIndex((b) => b && e.clientY < b.top + b.height / 2);
    to = i < 0 ? group.c.length : i;
    u.drag = { dy: e.clientY - y0 };
    cx.ui(state.n.k).dropAt = group.c[to]?.k ?? null;
    cx.update();
  };
  const up = () => {
    window.removeEventListener('pointermove', move);
    window.removeEventListener('pointerup', up);
    window.removeEventListener('pointercancel', up);
    u.drag = null;
    u.swallow = true;
    setTimeout(() => { u.swallow = false; }, 0);
    cx.ui(state.n.k).dropAt = undefined;
    if (to >= 0) shift(n, state, cx, dropBefore(group, n.k, to));
    cx.update();
  };
  window.addEventListener('pointermove', move);
  window.addEventListener('pointerup', up);
  window.addEventListener('pointercancel', up);
  cx.update();
}

// shift(n, state, cx, before): the row moves in the view's copy, and the tile hears where
function shift(n, state, cx, before) {
  if (before === undefined || !moveRow(state.n, n.k, before)) return;
  cx.emit(state.n, 'move', { key: n.k, before });
}

/**
 * gestures(n, cx, {acts, menu, state}) → the pointer handlers of a row: a
 * swipe uncovers its buttons (all the way: the first, with `full`), a right
 * click or a long press opens the menu, held and moved it is dragged. `tap`
 * wraps the row's own click: one that ended a gesture is none.
 */
export function gestures(n, cx, { acts, menu, state }) {
  const u = cx.ui(n.k);
  const picking = !!state?.picking;
  const reorder = !!state?.reorder;
  const open = (x, y) => { const at = { left: x, right: x, bottom: y }; cx.v.openMenu(menu, { getBoundingClientRect: () => at }); };
  const context = menu && !picking ? (e) => { e.preventDefault(); e.stopPropagation(); clearTimeout(u.hold); open(e.clientX, e.clientY); } : null;
  const swipes = picking ? [] : acts;
  const can = { trailing: swipesOf(swipes, 'trailing'), leading: swipesOf(swipes, 'leading') };
  const width = (edge) => can[edge].items.length * SWIPE_BUTTON;
  const down = (e) => {
    if (e.button || picking || (!width('trailing') && !width('leading') && !menu && !reorder)) return;
    const x0 = e.clientX, y0 = e.clientY, wide = e.currentTarget.getBoundingClientRect().width;
    const base = u.swipe?.dx ?? 0;
    let mode = null, lifted = false;
    const swallow = () => { u.swallow = true; setTimeout(() => { u.swallow = false; }, 0); };
    const end = () => { clearTimeout(u.hold); window.removeEventListener('pointermove', move); window.removeEventListener('pointerup', up); window.removeEventListener('pointercancel', up); };
    clearTimeout(u.hold);
    u.hold = setTimeout(() => {
      if (mode) return;
      lifted = true;
      if (reorder) return; // held: a move drags it, letting go opens the menu
      if (menu) { end(); swallow(); open(x0, y0); }
    }, LONG_PRESS);
    const move = (m) => {
      const dx = m.clientX - x0, dy = m.clientY - y0;
      if (lifted && reorder && Math.abs(dy) > 4) { end(); drag(n, state, cx, y0); return; }
      if (!mode && Math.abs(dy) > 8 && Math.abs(dy) > Math.abs(dx)) { end(); return; } // the list scrolls
      if (!mode && Math.abs(dx) > 8 && (width('trailing') || width('leading'))) { mode = 'swipe'; clearTimeout(u.hold); }
      if (mode !== 'swipe') return;
      const to = base + dx;
      u.swipe = { dx: width(to < 0 ? 'trailing' : 'leading') ? to : 0 };
      cx.update();
    };
    const up = () => {
      end();
      if (lifted && menu && !mode) { swallow(); open(x0, y0); return; }
      if (mode !== 'swipe') return;
      swallow();
      const dx = u.swipe?.dx ?? 0, edge = dx < 0 ? 'trailing' : 'leading';
      const { first } = can[edge];
      const far = first && Math.abs(dx) > Math.max(wide * 0.55, width(edge) + 30);
      u.swipe = !far && Math.abs(dx) > width(edge) / 2 && dx ? { dx: Math.sign(dx) * width(edge) } : null;
      cx.update();
      if (far) runSwipe(first, cx);
    };
    window.addEventListener('pointermove', move);
    window.addEventListener('pointerup', up);
    window.addEventListener('pointercancel', up);
  };
  const tap = (act) => (e) => {
    if (u.swallow) return;
    if (u.swipe) { u.swipe = null; cx.update(); return; }
    if (picking) { togglePick(n, state, cx); return; }
    act?.(e);
  };
  const shiftBy = u.swipe ? `transform:translateX(${u.swipe.dx}px);` : '';
  return { context, down, tap, shiftBy };
}

// ── the strip of letters ────────────────────────────────────────────────────
/** indexStrip(n, cx): one letter for each section of the list that has an `index`; a tap goes there. */
export function indexStrip(n, cx) {
  const marks = (n.c || []).filter((c) => c.t === 'section' && str(P(c).index));
  if (!marks.length) return nothing;
  const go = (k) => () => cx.v.renderRoot.querySelector(`[data-k="${CSS.escape(k)}"]`)?.scrollIntoView({ block: 'start' });
  return html`<nav class="index-strip" aria-label="Sections">${marks.map((s) => html`<button aria-label=${str(P(s).title) || str(P(s).index)} @click=${go(s.k)}>${str(P(s).index)}</button>`)}</nav>`;
}

// ── a row with a person ─────────────────────────────────────────────────────
/** isFull(p) → whether a row uses any of rev 5's parts, and is drawn by rowBody. */
export const isFull = (p) => !!(p.avatar || p.unread || liveOf(p.live) || p.text || p.detailPlace === 'title' || (Array.isArray(p.marks) && p.marks.length) || (Array.isArray(p.chips) && p.chips.length));

function avatarTpl(a, cx) {
  const letters = initials(a.name);
  const url = a.src ? cx.v.image(a.src) : '';
  return html`<span class=${cls('row-av', TONES.includes(a.tone) && `av-${a.tone}`)} role="img" aria-label=${str(a.name) || nothing}>${letters ? html`<span>${letters}</span>` : icon('person')}${
    url ? html`<img src=${url} alt="" @error=${(e) => e.currentTarget.setAttribute('data-failed', '')}>` : nothing}</span>`;
}

/**
 * pictureOf(p) → {lines, side, from} | null: a row's `picture` — how many
 * lines its words stand in (1 to 3), the side of the square, and where the
 * picture is tried in turn (its small copy first).
 */
export function pictureOf(p) {
  const v = p.picture;
  if (p.avatar || !v || typeof v !== 'object' || Array.isArray(v)) return null;
  const lines = p.text || (Array.isArray(p.chips) && p.chips.length) ? 3 : p.subtitle || (p.detailPlace === 'title' && p.badge) ? 2 : 1;
  return { lines, side: `var(--xb-pic-${lines})`, from: [str(v.low), str(v.src)].filter(Boolean) };
}

/** pictureLead(n, pic, caret, cx): the square: grey until the picture is there; the row's icon in it when there is none, or none can be loaded. */
export function pictureLead(n, pic, caret, cx) {
  const p = P(n), u = cx.ui(n.k);
  const from = pic.from.find((s) => !u.gone?.has(s) && !cx.v.imageFailed(s));
  const url = from ? cx.v.image(from) : '';
  const gone = () => { (u.gone ??= new Set()).add(from); cx.update(); };
  return html`<span class=${cls('row-ic', 'has-pic', tone(p.tone || 'accent'))}>${inMargin(p)}${caret}<span class=${`row-pic l${pic.lines}`} style=${`width:${pic.side};height:${pic.side}`} aria-hidden="true">${
    url ? html`<img src=${url} alt="" @error=${gone}>` : from ? nothing : icon(p.icon || 'photo')}</span></span>`;
}

/** inMargin(p): what stands in a row's margin: its live mark (rev 6), else the dot of an unread one. */
export const inMargin = (p) => (liveOf(p.live) ? markTpl(p.live, p.unread ? 'unread' : '') : p.unread ? unreadDot() : nothing);

/** avatarLead(p, cx): the avatar of a row, what its margin holds before it. */
export const avatarLead = (p, cx) => html`<span class="row-lead">${inMargin(p)}${avatarTpl(p.avatar, cx)}</span>`;
const unreadDot = () => html`<span class="row-unread" role="img" aria-label="unread"></span>`;

/**
 * rowBody(p, {title, detail, when, tl, sl, mono, badge, clamp}) → the words of a
 * row that isFull: the title with its marks, and with detailPlace="title" the
 * time (and the chevron) at the end of that line; the subtitle, with the badge
 * at its end there; the text; the chips.
 */
export function rowBody(p, { title, detail, tl, sl, mono, badge, clamp }) {
  const onTitle = p.detailPlace === 'title';
  const marks = (Array.isArray(p.marks) ? p.marks : []).slice(0, 4);
  const chips = (Array.isArray(p.chips) ? p.chips : []).filter((c) => c && str(c.text));
  const xl = typeof p.textLines === 'number' && Number.isFinite(p.textLines) ? Math.min(4, Math.max(1, Math.round(p.textLines))) : 2;
  return html`<div class="row-text">
    <div class="row-line">${p.avatar || p.icon || pictureOf(p) ? nothing : inMargin(p)}
      <div class=${cls('row-title', p.unread && 'unread', mono('title') && 'mono', tl && 'clamp')} style=${clamp(tl)}>${title}</div>
      ${marks.length ? html`<span class="row-marks">${marks.map((m) => html`<span class=${tone(m.tone)} role=${m.label ? 'img' : nothing} aria-label=${m.label || nothing}>${icon(m.icon)}</span>`)}</span>` : nothing}
      ${onTitle && detail ? html`<span class=${cls('row-when', mono('detail') && 'mono')}>${detail}</span>` : nothing}
      ${onTitle && p.nav ? html`<span class="row-chev">${icon('forward')}</span>` : nothing}</div>
    ${p.subtitle || (onTitle && p.badge) ? html`<div class="row-line sub"><div class=${cls('row-sub', p.text && 'strong', mono('subtitle') && 'mono', sl && 'clamp')} style=${clamp(sl)}>${p.subtitle ?? ''}</div>${onTitle ? badge : nothing}</div>` : nothing}
    ${p.text ? html`<div class="row-body clamp" style=${clamp(xl)}>${p.text}</div>` : nothing}
    ${chips.length ? html`<div class="row-chips">${chips.map((c) => html`<span class=${cls('pill small', TONES.includes(c.tone) && `pill-${c.tone}`)}>${c.text}</span>`)}</div>` : nothing}
  </div>`;
}

export const LISTS = { separator };

export const LISTS_CSS = css`
  xb-separator { display: flex; align-items: center; gap: 10px; padding: 6px 0; font: var(--xb-font-footnote); font-weight: 600; color: var(--xb-muted); }
  xb-separator.in-list { padding: 6px 16px; }
  .plain > xb-separator::before, .plain > xb-separator + *::before { display: none; }
  xb-separator > i { flex: 1 1 0; min-width: 12px; border-top: 1px solid var(--xb-separator); }
  xb-separator > span { flex: 0 1 auto; text-align: center; overflow-wrap: anywhere; }
  xb-separator.tone-accent > i, xb-separator.tone-ok > i, xb-separator.tone-warn > i, xb-separator.tone-danger > i { border-top-color: currentColor; }
  xb-separator.tone-accent { color: var(--xb-accent-text); }

  /* a row's words keep the line breaks a tile puts in them */
  .row-sub, .row-body { white-space: pre-line; }

  /* a row with a person: lead | words | detail | badge | check | chevron */
  .row-main.full { grid-template-columns: auto minmax(0, 1fr) auto auto auto auto auto; grid-template-areas: "lead text detail badge check chev more"; }
  .row-main.full.top { align-items: start; }
  .row-main.full.top > .row-more, .row-main.full.top > .row-check { align-self: center; }
  .row-lead { grid-area: lead; position: relative; display: flex; margin-right: 12px; }
  .row-av { position: relative; display: inline-flex; flex: none; align-items: center; justify-content: center; overflow: hidden; width: 40px; height: 40px; border-radius: 50%;
    font-size: 16px; font-weight: 600; line-height: 1; --av: var(--xb-accent); background: color-mix(in srgb, var(--av) 16%, var(--xb-surface)); color: var(--xb-accent-text); }
  .av-muted { --av: var(--xb-muted); color: var(--xb-muted); } .av-ok { --av: var(--xb-ok); color: var(--xb-ok); }
  .av-warn { --av: var(--xb-warn); color: var(--xb-warn); } .av-danger { --av: var(--xb-danger); color: var(--xb-danger); }
  .row-av img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }
  .row-av img[data-failed] { display: none; }
  .row-av .ic { width: 60%; height: 60%; }
  .row-unread { position: absolute; left: -13px; top: 50%; width: 10px; height: 10px; margin-top: -5px; border-radius: 50%; background: var(--xb-accent); }
  /* a small picture where the icon stands: as wide as its column, larger beside two or three lines */
  xb-list, xb-section, .body, xb-row { --xb-pic-1: var(--xb-icon); --xb-pic-2: 40px; --xb-pic-3: 56px; }
  .dense { --xb-pic-2: 32px; --xb-pic-3: 44px; }
  .row-pic { position: relative; display: flex; flex: none; align-items: center; justify-content: center; overflow: hidden; border-radius: var(--xb-radius); background: var(--xb-fill); }
  .row-pic.l1 { box-sizing: content-box; padding: 3px; margin: -3px; }
  .row-pic img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }
  .row-ic.has-pic { position: relative; align-items: center; }
  :host([text="large"]) .has-sub > .row-ic.has-pic { margin-top: 2px; }
  .row-ic.has-pic > .mark { top: 50%; height: 20px; margin-top: -10px; } .row-ic.has-pic > .row-unread { top: 50%; margin-top: -5px; }
  .row-lead > .mark, .row-ic > .mark, .row-line > .mark { left: -10px; }
  .row-lead > .mark { height: 20px; margin-top: -10px; }
  .row-ic > .mark, .row-line > .mark { margin-top: 0; top: calc((var(--xb-line-body) - 16px) / 2); }
  .row-ic > .row-unread, .row-line > .row-unread { margin-top: 0; top: calc((var(--xb-line-body) - 10px) / 2); }
  .row-main.full > .row-ic { position: relative; }
  .row-line { position: relative; display: flex; align-items: baseline; gap: 6px; min-width: 0; }
  .row-line > .row-title { flex: 0 1 auto; min-width: 0; }
  .row-title.unread { font-weight: 700; }
  .row-marks { flex: none; align-self: center; display: inline-flex; gap: 4px; color: var(--xb-muted); }
  .row-marks > span { display: flex; } .row-marks .ic { width: calc(var(--xb-icon) - 6px); height: calc(var(--xb-icon) - 6px); }
  .row-when { flex: none; margin-left: auto; padding-left: 6px; white-space: nowrap; font: var(--xb-font-footnote); font-variant-numeric: tabular-nums; color: var(--xb-muted); }
  .row-line > .row-chev { flex: none; align-self: center; margin: 0 -8px 0 -4px; }
  .row-line > .row-chev .ic { width: calc(var(--xb-icon) - 5px); height: calc(var(--xb-icon) - 5px); }
  .row-when + .row-chev { margin-left: -4px; } .row-line:not(:has(> .row-when)) > .row-chev { margin-left: auto; }
  .row-line.sub { justify-content: space-between; align-items: flex-start; }
  .row-line.sub > .row-sub { flex: 1 1 auto; min-width: 0; }
  .row-sub.strong { color: var(--xb-text); }
  .row-body { font: var(--xb-font-subheadline); color: var(--xb-muted); margin-top: 1px; overflow-wrap: anywhere; display: -webkit-box; -webkit-box-orient: vertical; overflow: hidden; }
  .row-chips { display: flex; flex-wrap: wrap; gap: 4px 6px; margin-top: 5px; }
  .pill.small { font: var(--xb-font-caption); font-weight: 600; padding: 1px 7px; }
  :host([text="large"]) .row-main.full.has-sub { grid-template-columns: auto minmax(0, 1fr) auto auto auto; grid-template-areas: "lead text check chev more" "lead detail check chev more" "lead badge check chev more"; }

  /* density */
  .dense .row-main { padding-top: 5px; padding-bottom: 5px; }
  .dense xb-row.still:not(:only-child), .dense xb-row.still:not(:only-child) > .row-main { min-height: 30px; } /* (nothing to tap: its words' height; one that is a section by itself keeps a row's) */
  .dense .row-av { width: 32px; height: 32px; font-size: 13px; }

  /* selecting: a circle before the row, a handle after it */
  xb-row.picking { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: center; }
  xb-row.picking > .row-main { grid-column: 2; padding-left: 4px; cursor: pointer; }
  xb-row.picking > .row-main:has(> .row-lead), xb-row.picking:has(.row-unread, .row-main .mark) > .row-main { padding-left: 14px; } /* (a column of pictures: read or not, one line) */
  xb-row.picking > .row-content { grid-column: 2; padding-left: 4px; }
  xb-row.picked { background: color-mix(in srgb, var(--xb-accent) 9%, var(--xb-surface)); }
  .row-pick { grid-column: 1; grid-row: 1; display: flex; align-items: center; justify-content: center; width: 44px; min-height: 44px; align-self: stretch; color: var(--xb-muted); touch-action: none; }
  .row-pick.on { color: var(--xb-accent-text); }
  .row-pick .ic { width: 24px; height: 24px; }
  .row-grip { grid-column: 3; grid-row: 1; display: flex; align-items: center; justify-content: center; width: 44px; align-self: stretch; color: var(--xb-muted); cursor: grab; touch-action: none; }
  xb-row.dragging { position: relative; z-index: 4; background: var(--xb-surface); box-shadow: var(--xb-shadow); opacity: 0.94; }
  xb-row.drop-here { box-shadow: inset 0 2px 0 var(--xb-accent); }

  /* swipes: the buttons a row uncovers, white on the day's tones in both schemes (4.5:1) */
  xb-row { position: relative; }
  xb-row:has(> xb-actions) > .row-main { touch-action: pan-y; user-select: none; -webkit-user-select: none; }
  .row-swipes { position: absolute; top: 0; bottom: 0; display: flex; overflow: hidden; }
  .row-swipes.trailing { right: 0; justify-content: flex-end; } .row-swipes.leading { left: 0; }
  .sw { flex: 1 1 0; min-width: 0; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 3px; overflow: hidden; font: var(--xb-font-caption); font-weight: 600; color: var(--xb-on-plate); background: var(--xb-plate-muted); }
  .sw > span { white-space: nowrap; }
  .sw-accent { background: var(--xb-plate-accent); } .sw-ok { background: var(--xb-plate-ok); } .sw-warn { background: var(--xb-plate-warn); } .sw-danger { background: var(--xb-plate-danger); }
  xb-row:has(> .row-swipes) { overflow: hidden; }
  xb-row:has(> .row-swipes) > .row-main { background: var(--xb-surface); position: relative; }

  /* a plain list: edge to edge, its sections' headers staying at the top */
  xb-list.list-plain { gap: 0; }
  .list-plain > xb-section, .flat > xb-section { margin: 0 calc(-1 * var(--xb-margin)); }
  .list-plain > xb-section > .group, .flat > xb-section > .group, .body.free .list-plain > xb-section > .group { border-radius: 0; overflow: visible; }
  .list-plain > xb-section > .sec-head, .flat > xb-section > .sec-head { position: sticky; top: 0; z-index: 2; padding: 8px 16px 6px; background: var(--xb-bg); }
  .list-plain > xb-section > .sec-foot { padding-bottom: 10px; }
  .body.grouped.flat { gap: 0; padding-bottom: 0; scroll-padding-top: 44px; }
  .body.grouped.flat > .search-wrap, .body.grouped.flat > .lt-block { margin-bottom: 8px; }
  /* (a large title scrolls away under the bar, which then lies over the list; a small one's bar stands above it) */
  .body:has(.lt-block) .list-plain > xb-section > .sec-head, .body.flat:has(.lt-block) > xb-section > .sec-head { top: 44px; }

  .sec-more { margin-left: auto; font: var(--xb-font-footnote); font-weight: 600; color: var(--xb-accent-text); min-height: 28px; }
  .index-strip { position: sticky; top: 30%; height: 0; align-self: flex-end; z-index: 3; display: flex; flex-direction: column; align-items: center; margin-right: calc(-1 * var(--xb-margin)); }
  .index-strip button { width: 18px; flex: none; font: var(--xb-font-caption-2); font-weight: 700; color: var(--xb-accent-text); }
`;
