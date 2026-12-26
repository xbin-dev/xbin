/**
 * xb/render-structure.js — structure and navigation primitives of the
 * reference renderer: fragment, nav, screen, toolbar, section, stack, list,
 * row, actions, disclosure, tabs, tab, sheet, split, spacer, divider.
 *
 * Phone conventions, as the app draws them with SwiftUI: a list/form screen
 * is an inset grouped list (sections are rounded cards of cells with inset
 * separators, uppercase footnote headers, footers below); the navigation bar
 * shows a large title on a stack's root screen and an inline title on pushed
 * ones; a nav shows its last screen with a back button; a sheet slides over
 * everything with a grabber. Helpers and the `cx` contract: xb/render-base.js.
 */
import { css, repeat, live } from '/vendor/lit-all.min.js';
import { html, nothing, own, P, cls, tone, icon, str, spinner } from '/vendor/xb/render-base.js';
import { atMs, timeText, fillTime } from '/vendor/xb/kit-format.js';
import { linkPlace, linkWords } from '/vendor/xb/actions.js';
import { focusFires } from '/vendor/xb/controls-model.js';
import { tipTpl } from '/vendor/xb/render-controls.js';
import { docksTpl } from '/vendor/xb/render-dock.js';
import { menuOf, opensByPress, gestures, swipeStrip, listState, pickCircle, dragHandle, indexStrip, isFull, avatarLead, inMargin, pictureOf, pictureLead, rowBody } from '/vendor/xb/render-lists.js';

// lines(v) → a row's line limit (1–4), or 0 for none (rev 3, D350)
const lines = (v) => (typeof v === 'number' && Number.isFinite(v) ? Math.min(4, Math.max(1, Math.round(v))) : 0);
const clamp = (n) => (n ? `-webkit-line-clamp:${n}` : nothing);

const backTitle = (s) => { const t = str(P(s).title); return t && t.length <= 14 ? t : 'Back'; };

function fragment(n, cx) {
  return html`<xb-fragment data-k=${n.k}>${cx.kids(n)}</xb-fragment>`;
}

// nav: every screen stays mounted (scroll positions survive a push); only the
// last is shown. Back hides the top screen at once and reports `pop` with
// the depth that remains; the tile then drops it from the tree.
function nav(n, cx) {
  const screens = n.c || [];
  const u = cx.ui(n.k);
  const sig = screens.map((s) => s.k).join('\n');
  if (u.sig !== sig) { u.sig = sig; u.popped = 0; }
  const depth = Math.max(1, screens.length - (u.popped || 0));
  const go = () => {
    u.popped = screens.length - depth + 1;
    cx.emit(n, 'pop', { depth: depth - 1 });
  };
  return html`<xb-nav data-k=${n.k} class="nav">${repeat(screens, (s) => s.k, (s, i) => html`
    <div class="nav-page" ?hidden=${i !== depth - 1}>${cx.in('free', {
      pushed: i > 0, offstage: i !== depth - 1, sheet: false, split: i === 0 ? cx.x.split : null,
      back: i > 0 && i === depth - 1 ? { title: backTitle(screens[i - 1]), go } : null,
    }).node(s)}</div>`)}</xb-nav>`;
}

// The search field (rev 2: Enter submits; scopes under it; suggestions while
// it has focus — choosing one sets the query and submits it. Rev 4: its
// words while empty, filters as tokens before the query — a tap or a
// Backspace at the start deletes one —, and `searchFocus` puts the caret in).
function searchField(n, cx) {
  const p = P(n);
  const v = str(cx.val(n, 'search', ''));
  const u = cx.ui(n.k);
  const submit = (value) => { cx.emit(n, 'search', { value }); if (cx.on(n, 'submit')) cx.emit(n, 'submit', { value }); };
  const tokens = (Array.isArray(p.searchTokens) ? p.searchTokens : []).filter((t) => t && typeof t === 'object');
  const drop = (t) => cx.emit(n, 'remove-token', { id: str(t.id) });
  const key = (e) => {
    if (e.key === 'Enter') { e.preventDefault(); submit(e.target.value); }
    if (e.key === 'Backspace' && tokens.length && !e.target.selectionStart && !e.target.selectionEnd) drop(tokens[tokens.length - 1]);
  };
  if (!cx.x.offstage) {
    if (focusFires(u.focusToken, p.searchFocus)) cx.v.updateComplete.then(() => cx.v.renderRoot.querySelector(`xb-screen[data-k="${CSS.escape(n.k)}"] .search input`)?.focus());
    u.focusToken = p.searchFocus;
  }
  const focus = (on) => { if (!!u.focus !== on) { u.focus = on; cx.update(); } };
  const scopes = Array.isArray(p.scopes) ? p.scopes : [];
  const scope = str(cx.val(n, 'scope', scopes[0]?.value ?? ''));
  const sugg = Array.isArray(p.suggestions) ? p.suggestions : [];
  return html`<div class="search-wrap">
    <div class="search">${icon('search')}${tokens.map((t) => html`<button class="s-token" aria-label=${`${str(t.label || t.id)}, remove`} @click=${() => drop(t)}>${
      t.icon ? icon(t.icon) : nothing}<span>${str(t.label || t.id)}</span></button>`)}<input type="search" placeholder=${tokens.length ? '' : str(p.searchPlaceholder) || 'Search'} aria-label=${str(p.searchPlaceholder) || nothing}
      .value=${live(v)} @input=${(e) => cx.emit(n, 'search', { value: e.target.value })} @keydown=${key}
      @focus=${() => focus(true)} @blur=${() => setTimeout(() => focus(false), 150)}></div>
    ${scopes.length ? html`<div class="seg search-scopes" role="tablist">${scopes.map((o) => html`<button role="tab"
      aria-selected=${str(o.value) === scope} class=${cls('seg-item', str(o.value) === scope && 'on')}
      @click=${() => { if (str(o.value) !== scope) cx.emit(n, 'scope', { value: str(o.value) }); }}><span>${str(o.label || o.value)}</span></button>`)}</div>` : nothing}
    ${sugg.length && u.focus ? html`<div class="group search-sugg">${sugg.map((o) => html`<button class="cell sugg"
      @mousedown=${(e) => e.preventDefault()} @click=${() => { focus(false); submit(str(o.value)); }}>
      ${icon(o.icon || 'search')}<span>${str(o.label || o.value)}</span></button>`)}</div>` : nothing}
  </div>`;
}

// A screen's toolbars by place (rev 2): trailing (the default), leading, bottom.
const toolbarAt = (all, place) => all.filter((c) => c.t === 'toolbar' && (P(c).place || 'trailing') === place);

// aloneTerminal(body): a terminal with nothing beside it but a line of chips over it (its tabs) takes the screen and is typed into where it is
const aloneTerminal = (body) => body.length > 0 && body.length <= 2 && body[body.length - 1].t === 'terminal'
  && (body.length === 1 || (body[0].t === 'picker' && P(body[0]).style === 'chips'));

// alonePager(body): a pager with nothing beside it but a line of chips over it (its days): the rest of the screen, each page scrolling itself
const alonePager = (body) => body.length > 0 && body.length <= 2 && body[body.length - 1].t === 'pager' && !P(body[body.length - 1]).height
  && (body.length === 1 || (body[0].t === 'picker' && P(body[0]).style === 'chips'));

function screen(n, cx) {
  const p = P(n);
  const style = p.style || 'scroll';
  const grouped = style === 'list' || style === 'form';
  const all = n.c || [];
  const trail = toolbarAt(all, 'trailing');
  const lead = toolbarAt(all, 'leading');
  const bottom = toolbarAt(all, 'bottom');
  // (a `request` with `dock`, rev 2 — the pending approval, D302 — docks above the composer, in the screen's order)
  const docked = all.filter((c) => c.t === 'composer' || c.t === 'dock' || (c.t === 'tabs' && P(c).style === 'bar') || (c.t === 'request' && P(c).dock === true));
  const body = all.filter((c) => c.t !== 'toolbar' && !docked.includes(c));
  const chat = body.some((c) => c.t === 'transcript');
  // a list screen whose list is `plain`: edge to edge, as the app's List is then; what stands beside the list is a row of it
  const flat = style === 'list' && body.some((c) => c.t === 'list' && P(c).style === 'plain');
  // a canvas that fills (rev 2): the screen doesn't scroll around it — the
  // island's own page does (a document reader)
  const fills = !grouped && !chat && (body.some((c) => c.t === 'canvas' && P(c).fill === true)
    || alonePager(body) // (a pager alone: one letter a page, D419; or under a line of chips: its days)
    || aloneTerminal(body));
  const large = p.large === true || (p.large !== false && !cx.x.pushed && !cx.x.sheet && style !== 'scroll');
  const u = cx.ui(n.k);
  if (!cx.x.offstage) cx.v.shown(n, cx);
  const onScroll = (e) => {
    const s = e.target.scrollTop > (large ? 40 : 1);
    if (s !== !!u.scrolled) { u.scrolled = s; cx.update(); }
  };
  const back = cx.x.back;
  const refresh = p.refreshable && cx.on(n, 'refresh');
  const title = str(p.title);
  const inner = cx.in(grouped ? 'screen' : 'free', { pushed: false, back: null, offstage: false, split: null });
  const showBar = !cx.x.sheet || back || title || lead.length;
  const tcx = cx.in('toolbar');
  const split = cx.x.split; // the detail of a collapsing split: its Back and sidebar buttons
  return html`<xb-screen data-k=${n.k} class=${cls('screen', `style-${style}`, u.scrolled && 'scrolled', large && 'has-large')}>
    ${showBar ? html`<div class=${cls('bar', (u.scrolled || !large) && 'solid')}>
      <div class="bar-lead">${back ? html`<button class="back" @click=${back.go}>${icon('back')}<span>${back.title}</span></button>` : nothing}
        ${split?.back ? html`<button class="back split-back" @click=${split.back.go}>${icon('back')}<span>${split.back.title}</span></button>` : nothing}
        ${split?.columns ? html`<button class="tb-btn split-cols" aria-label="Sidebar" @click=${split.columns}>${icon('sidebar')}</button>` : nothing}
        ${repeat(lead, (c) => c.k, (c) => tcx.node(c))}</div>
      <div class=${cls('bar-title', large && !u.scrolled && 'away')}>
        ${cx.on(n, 'title') ? html`<button class="bt" aria-haspopup="dialog" @click=${() => cx.emit(n, 'title', {})}><span>${title}</span>${icon('expand')}</button>` : html`<div class="bt">${title}</div>`}${p.subtitle && !large ? html`<div class="bs">${p.subtitle}</div>` : nothing}
      </div>
      <div class="bar-trail">
        ${refresh ? html`<button class="tb-btn" aria-label="Refresh" ?disabled=${p.refreshing === true} @click=${() => cx.emit(n, 'refresh', {})}>${p.refreshing === true ? spinner() : icon('refresh')}</button>` : nothing}
        ${repeat(trail, (c) => c.k, (c) => tcx.node(c))}
      </div>
    </div>` : nothing}
    <div class=${cls('body', grouped ? 'grouped' : 'free', chat && 'chat', fills && 'fills', flat && 'flat')} @scroll=${onScroll}>
      ${large ? html`<div class="lt-block"><h1 class="lt">${title}</h1>${p.subtitle ? html`<div class="ls">${p.subtitle}</div>` : nothing}</div>` : nothing}
      ${own(p, 'search') ? searchField(n, cx) : nothing}
      ${repeat(body, (c) => c.k, (c) => (flat && c.t !== 'list' && c.t !== 'section' ? html`<div class="plain">${inner.in('group').node(c)}</div>` : inner.node(c)))}
    </div>
    ${docked.length ? docksTpl(docked, cx.in('dock')) : nothing}
    ${bottom.length ? html`<div class="bottombar">${repeat(bottom, (c) => c.k, (c) => tcx.node(c))}</div>` : nothing}
  </xb-screen>`;
}

function toolbar(n, cx) {
  return html`<xb-toolbar data-k=${n.k} class="toolbar">${cx.kids(n, 'toolbar')}</xb-toolbar>`;
}

function section(n, cx) {
  const p = P(n);
  const collapsible = !!p.collapsible;
  const collapsed = collapsible && !!cx.val(n, 'collapsed', false);
  const toggle = () => cx.emit(n, 'toggle', { collapsed: !collapsed });
  const head = p.title || p.badge || collapsible || p.more;
  const title = html`<span class="sec-t">${str(p.title)}</span>`;
  const has = (n.c || []).length > 0;
  return html`<xb-section data-k=${n.k} class=${cls('section', cx.place === 'group' && 'cell nested')}>
    ${head ? html`<div class="sec-head">
      ${collapsible
        ? html`<button class="sec-title" aria-expanded=${!collapsed} @click=${toggle}>${title}${icon(collapsed ? 'forward' : 'expand', 'sec-chev')}</button>${tipTpl(p.tip, str(p.title), cx)}`
        : html`<div class="sec-title">${title}${tipTpl(p.tip, str(p.title), cx)}</div>`}
      ${p.badge ? html`<span class="sec-badge">${p.badge}</span>` : nothing}
      ${p.more ? html`<button class="sec-more" @click=${() => cx.emit(n, 'more', {})}>${p.more}</button>` : nothing}
    </div>` : nothing}
    ${!collapsed && has ? html`<div class="group">${(p.reorder === false && cx.x.list?.reorder ? cx.in(null, { list: { ...cx.x.list, reorder: false } }) : cx).kids(n, 'group')}</div>` : nothing}
    ${p.footer && !collapsed ? html`<div class="sec-foot">${p.footer}</div>` : nothing}
  </xb-section>`;
}

function stack(n, cx) {
  const p = P(n);
  const h = p.axis === 'h';
  const gap = p.gap ? `var(--xb-gap-${p.gap})` : h ? '8px' : '12px';
  const align = { start: 'flex-start', center: 'center', end: 'flex-end' }[p.align] || (h ? 'center' : 'stretch');
  return html`<xb-stack data-k=${n.k} class=${cls('stack', h ? 'h' : 'v', p.wrap && 'wrap', h && p.scroll === true && 'scroll', cx.place === 'group' && 'cell')}
    style=${`gap:${gap};align-items:${align}`}>${cx.kids(n, 'free')}</xb-stack>`;
}

// list: runs of rows share one card (inset/grouped) or a full-bleed plain
// list; each section is its own card.
// Rev 2 scrolling: data-anchor / data-scroll-to for the view (render.js keeps
// the anchored child in place and performs jumps), and xb-edge sentinels that
// report `edge {edge, at}` as the start or end comes into or out of view.
export const scrollAttr = (v) => (typeof v === 'string' && v ? v : nothing);
// scrollBase(n, cx): the first scrollTo a list/transcript is drawn with is
// where it starts, not a jump (the anchor, if any, places it instead).
export function scrollBase(n, cx) {
  const u = cx.ui(n.k);
  if (!own(u, 'scrolledTo')) u.scrolledTo = typeof P(n).scrollTo === 'string' ? P(n).scrollTo : '';
}
export function edges(n, cx) {
  if (!cx.on(n, 'edge')) return [nothing, nothing];
  const u = cx.ui(n.k);
  const report = (edge) => (e) => {
    const at = !!e.detail;
    if ((u.edges ||= {})[edge] === at) return;
    u.edges[edge] = at;
    cx.emit(n, 'edge', { edge, at });
  };
  return [html`<xb-edge data-edge="start" @edge=${report('start')}></xb-edge>`,
    html`<xb-edge data-edge="end" @edge=${report('end')}></xb-edge>`];
}

function list(n, cx) {
  const style = P(n).style || 'inset';
  const runs = [];
  for (const c of n.c || []) {
    if (c.t === 'section') runs.push(c);
    else if (Array.isArray(runs[runs.length - 1])) runs[runs.length - 1].push(c);
    else runs.push([c]);
  }
  const more = cx.on(n, 'more') ? html`<xb-more @more=${() => cx.emit(n, 'more', {})}></xb-more>` : nothing;
  const [edgeStart, edgeEnd] = edges(n, cx);
  scrollBase(n, cx);
  const state = { list: listState(n, cx) }; // (rev 3: what its rows are asked for)
  return html`<xb-list data-k=${n.k} class=${cls('list', `list-${style}`, P(n).density === 'compact' && 'dense')} data-anchor=${scrollAttr(P(n).anchor)} data-scroll-to=${scrollAttr(P(n).scrollTo)}>${edgeStart}${indexStrip(n, cx)}${runs.map((r) => (Array.isArray(r)
    ? html`<div class=${style === 'plain' ? 'plain' : 'group'}>${repeat(r, (c) => c.k, (c) => cx.in('group', state).node(c))}</div>`
    : cx.in('screen', state).node(r)))}${more}${edgeEnd}</xb-list>`;
}

function row(n, cx) {
  const p = P(n);
  const all = n.c || [];
  const acts = all.filter((c) => c.t === 'actions');
  const content = all.filter((c) => c.t !== 'actions');
  const busy = !!cx.ui(n.k).acting;
  const tap = (cx.on(n, 'tap') || !!p.action) && !p.disabled && !busy;
  const m = (f) => p.mono === f || p.mono === 'all';
  const t = p.tone || '';
  // rev 4: a row of a tree — stepped in, a caret (or its room) before the icon
  const level = typeof p.level === 'number' && Number.isFinite(p.level) ? Math.min(8, Math.max(0, Math.round(p.level))) : 0;
  const tree = typeof p.level === 'number' || typeof p.open === 'boolean';
  const caret = !tree ? nothing : html`<span class="row-caret">${typeof p.open === 'boolean' ? icon(p.open ? 'expand' : 'forward') : nothing}</span>`;
  const full = isFull(p); // rev 5: a row with a person, more lines, the time on the title's line
  const pic = pictureOf(p); // rev 7: a small picture in the icon's place
  const lead = p.avatar ? avatarLead(p, cx)
    : pic ? pictureLead(n, pic, caret, cx)
    : p.icon || tree ? html`<span class=${cls('row-ic', tone(t || 'accent'))}>${p.icon ? inMargin(p) : nothing}${caret}${p.icon ? icon(p.icon) : nothing}</span>`
    : t && !p.badge ? html`<span class=${cls('row-dot', `bg-${t}`)}></span>` : nothing;
  const inset = p.avatar ? '68px' : pic && pic.lines > 1 ? `calc(16px + ${pic.side} + 12px)` : p.icon || pic ? 'calc(16px + var(--xb-icon) + 14px)' : t && !p.badge ? '36px' : '16px';
  const list = ['group', 'screen'].includes(cx.place) ? cx.x.list ?? null : null; // rev 3 of its list: picking, reorder
  const picking = !!list?.picking;
  const menu = menuOf(n, acts);
  const g = gestures(n, cx, { acts, menu, state: list });
  const act = tap ? () => cx.act(n, 'tap', {}) : null;
  const click = act || picking || acts.length || list?.reorder ? g.tap(act) : null;
  const key = tap && !picking ? (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); act(); } } : null;
  // rev 3 (D350): moments the app formats — the trailing detail, the title's {time}
  const h12 = typeof p.hour12 === 'boolean' ? p.hour12 : undefined;
  const when = (at, format, dflt) => timeText({ at, format, hour12: h12 }, cx.v.clock(), cx.v.locale || undefined, undefined, dflt);
  const ticks = atMs(p.detailAt) !== null || atMs(p.titleAt) !== null;
  const title = atMs(p.titleAt) !== null ? fillTime(str(p.title), when(p.titleAt, p.titleFormat, 'time')) : str(p.title);
  const detail = atMs(p.detailAt) !== null ? when(p.detailAt, p.detailFormat, 'relative') : p.detail;
  const tl = lines(p.titleLines), sl = lines(p.subtitleLines);
  const host = linkPlace(p.action);
  const onTitle = p.detailPlace === 'title';
  const badge = p.badge ? html`<span class=${cls('pill', (p.badgeTone || t) && `pill-${p.badgeTone || t}`)}>${p.badge}</span>` : nothing;
  const dragged = cx.ui(n.k).drag;
  const at = `${level ? `padding-left:${16 + level * 20}px;` : ''}${g.shiftBy}`;
  return html`<xb-row data-k=${n.k} style=${`--sep:${inset}${dragged ? `;transform:translateY(${dragged.dy}px)` : ''}`} data-ticks=${ticks ? '' : nothing}
    class=${cls('row', cx.place === 'group' ? 'cell' : 'lone', tap && !picking && 'tap', !cx.on(n, 'tap') && !p.action && !acts.length && !picking && 'still', p.disabled && 'disabled', picking && 'picking', picking && list.picked.has(n.k) && 'picked',
      dragged && 'dragging', list && !dragged && cx.ui(list.n.k).dropAt === n.k && 'drop-here')}>
    ${picking ? pickCircle(n, list, cx) : nothing}${cx.ui(n.k).swipe ? swipeStrip(n, acts, cx) : nothing}
    <div class=${cls('row-main', (p.subtitle || p.badge) && 'has-sub', full && 'full', full && (p.text || p.chips?.length) && 'top')} style=${at || nothing} role=${tap && !picking ? 'button' : nothing} tabindex=${tap && !picking ? '0' : nothing}
      aria-expanded=${typeof p.open === 'boolean' ? String(p.open) : nothing} @click=${click} @keydown=${key} @pointerdown=${acts.length || list?.reorder ? g.down : null} @contextmenu=${g.context}
      title=${host || nothing} aria-label=${host ? `${[title, p.subtitle, detail].filter(Boolean).join(', ')}, ${linkWords(p.action)}` : nothing}>
      ${lead}
      ${full ? rowBody(p, { title, detail, tl, sl, mono: m, badge, clamp }) : html`<div class="row-text">
        <div class=${cls('row-title', m('title') && 'mono', tl && 'clamp')} style=${clamp(tl)}>${title}</div>
        ${p.subtitle ? html`<div class=${cls('row-sub', m('subtitle') && 'mono', sl && 'clamp')} style=${clamp(sl)}>${p.subtitle}</div>` : nothing}
      </div>`}
      ${detail && !onTitle ? html`<div class=${cls('row-detail', m('detail') && 'mono', atMs(p.detailAt) !== null && 'at')}>${detail}</div>` : nothing}
      ${host && !p.nav ? html`<span class="row-ext">${icon('external')}</span>` : nothing}
      ${onTitle ? nothing : badge}
      ${p.selected && !/^(check-|minus-)?square$/.test(p.icon || '') ? html`<span class="row-check">${icon('check')}</span>` : nothing}
      ${busy ? spinner() : nothing}
      ${p.nav && !onTitle ? html`<span class="row-chev">${icon('forward')}</span>` : nothing}
      ${menu && !picking && !opensByPress(acts) ? html`<button class="row-more" aria-label="Actions" aria-haspopup="menu"
        @click=${(e) => { e.stopPropagation(); cx.v.openMenu(menu, e.currentTarget); }}>${icon('ellipsis')}</button>` : nothing}
    </div>${picking && list.reorder ? dragHandle(n, list, cx) : nothing}
    ${content.length ? html`<div class="row-content">${repeat(content, (c) => c.k, (c) => cx.in('free', { list: null }).node(c))}</div>` : nothing}
    ${repeat(acts, (c) => c.k, (c) => folded(c))}
  </xb-row>`;
}

function actions(n, cx) {
  return html`<xb-actions data-k=${n.k} class="actions">${cx.kids(n, 'actions')}</xb-actions>`;
}

// A row's or a message's actions are its swipe actions and context menu on
// iOS — out of sight until asked for. Here they fold behind the row's
// trailing ⋯ (none with menu="press", rev 3), a right click, a long press and
// a swipe (render-lists.js; a message's: a right click on its bubble) and
// open as a popover; the element stays, empty, for its key.
export const folded = (n) => html`<xb-actions data-k=${n.k} class="actions folded"></xb-actions>`;

function disclosure(n, cx) {
  const open = !!cx.val(n, 'open', false);
  const toggle = () => cx.emit(n, 'toggle', { open: !open });
  const inGroup = cx.place === 'group';
  return html`<xb-disclosure data-k=${n.k} class=${cls('disc', inGroup ? 'cell' : 'free', open && 'open')}>
    <button class="disc-head" aria-expanded=${open} @click=${toggle}>
      <span class="disc-t">${str(P(n).title)}</span>${icon('forward', 'disc-chev')}
    </button>
    ${open ? html`<div class="disc-body">${cx.kids(n, inGroup ? 'group' : 'free')}</div>` : nothing}
  </xb-disclosure>`;
}

function tabs(n, cx) {
  const p = P(n);
  const list = (n.c || []).filter((c) => c.t === 'tab');
  const first = list[0] ? str(P(list[0]).key) : '';
  const sel = str(cx.val(n, 'selected', first));
  const cur = list.find((t) => str(P(t).key) === sel) || list[0];
  const choose = (key) => { if (key !== sel) cx.emit(n, 'change', { key }); };
  const bar = p.style === 'bar';
  const items = list.map((t) => { const q = P(t); return html`<button role="tab" aria-selected=${t === cur}
    class=${cls(bar ? 'tb-item' : 'seg-item', t === cur && 'on')} @click=${() => choose(str(q.key))}>
    ${bar ? icon(q.icon || 'ui-circle') : nothing}<span>${str(q.title || q.key)}</span>${q.badge ? html`<span class="tab-badge">${q.badge}</span>` : nothing}
  </button>`; });
  const panes = repeat(list, (t) => t.k, (t) => html`<xb-tab data-k=${t.k} class="tab" ?hidden=${t !== cur}>${cx.kids(t)}</xb-tab>`);
  // what a tab's nav pushes covers the bar, as in the app
  const deep = bar && ((cur && cur.c) || []).some((c) => c.t === 'nav' && (c.c || []).length > 1);
  if (bar) return html`<xb-tabs data-k=${n.k} class="tabs tabs-bar"><div class="tabs-body">${panes}</div>${deep ? nothing : html`<div class="tabbar" role="tablist">${items}</div>`}</xb-tabs>`;
  return html`<xb-tabs data-k=${n.k} class=${cls('tabs', 'tabs-seg', cx.place === 'group' && 'cell')}>
    <div class="seg" role="tablist">${items}</div>${panes}</xb-tabs>`;
}

// tab outside tabs (a child-rule violation the runtime already reported)
const tab = (n, cx) => html`<xb-tab data-k=${n.k} class="tab">${cx.kids(n)}</xb-tab>`;

function sheet(n, cx) {
  const p = P(n);
  if (!cx.val(n, 'open', true)) return html`<xb-sheet data-k=${n.k} hidden></xb-sheet>`;
  const dismiss = () => cx.emit(n, p.hold === true ? 'attempt' : 'dismiss', {}); // (rev 3: one that holds asks first)
  const det = Array.isArray(p.detents) ? p.detents : p.detents ? [p.detents] : ['large'];
  const all = n.c || [];
  const tb = all.find((c) => c.t === 'toolbar');
  const nested = all.filter((c) => c.t === 'sheet'); // rev 2: presented over this one
  const body = all.filter((c) => c !== tb && c.t !== 'sheet');
  const whole = body.length === 1 && (body[0].t === 'screen' || body[0].t === 'nav');
  const full = det.includes('full'); // a full-screen cover: no grabber, no dismissing tap
  // a plain button in the toolbar is the sheet's cancel: it takes the close
  // button's place at the leading end (as the native sheet's cancellation
  // action does) rather than sitting beside the confirm action with an ×
  const cancel = tb && (tb.c || []).find((c) => c.t === 'button' && P(c).role === 'plain');
  const tcx = cx.in('toolbar');
  const esc = (e) => { if (e.key === 'Escape') dismiss(); };
  // edge=leading: a drawer over the screen from the leading edge (no detents)
  const drawer = p.edge === 'leading';
  return html`<xb-sheet data-k=${n.k} class=${cls('sheet-layer', drawer && 'drawer')} @keydown=${esc}>
    <div class="scrim" @click=${full ? null : dismiss}></div>
    <div class=${cls('sheet', drawer ? 'edge-leading' : full ? 'd-full' : det[0] === 'fit' ? 'd-fit' : det[0] === 'medium' ? 'd-medium' : 'd-large')} role="dialog" aria-modal="true" aria-label=${str(p.title) || nothing}>
      ${drawer || full ? nothing : html`<div class="grabber"></div>`}
      ${whole ? nothing : html`<div class="sheet-bar">
        <div class="bar-lead">${cancel ? tcx.node(cancel) : html`<button class="sheet-x" aria-label="Close" @click=${dismiss}>${icon('xmark')}</button>`}</div>
        <div class="bar-title"><div class="bt">${str(p.title)}</div></div>
        <div class="bar-trail">${tb ? html`<xb-toolbar data-k=${tb.k} class="toolbar">${repeat((tb.c || []).filter((c) => c !== cancel), (c) => c.k, (c) => tcx.node(c))}</xb-toolbar>` : nothing}</div>
      </div>`}
      <div class=${cls('sheet-body', whole && 'whole')}>${repeat(body, (c) => c.k, (c) => cx.in('free', { sheet: true }).node(c))}</div>
    </div>
    ${repeat(nested, (c) => c.k, (c) => cx.node(c))}
  </xb-sheet>`;
}

// split: two columns when there is room. Rev 2: with `detail` (even false) a
// compact split collapses to a stack — the list, with the detail pushed over
// it while `detail` is true (its Back reports `close`); `columns="detail"`
// hides the list on a wide view (the detail's sidebar button reports
// `columns`). Rev 3: `halves` shares a wide view equally between the two.
function split(n, cx) {
  const p = P(n);
  const prefer = p.prefer === 'single' ? 'single' : 'auto';
  const kids = n.c || [];
  const collapse = own(p, 'detail');
  const open = collapse && cx.val(n, 'detail', false) === true;
  const cols = str(cx.val(n, 'columns', 'auto'));
  const back = collapse && kids[0] ? { title: backTitle(kids[0]), go: () => cx.emit(n, 'close', {}) } : null;
  const columns = own(p, 'columns') ? () => cx.emit(n, 'columns', { value: cols === 'detail' ? 'all' : 'detail' }) : null;
  return html`<xb-split data-k=${n.k} class=${cls('split', prefer, collapse && 'collapse', open && 'detail-open', cols === 'detail' && 'cols-detail', p.halves === true && 'halves')}>${repeat(kids, (c) => c.k, (c, i) => html`
    <div class=${i === 0 ? 'split-a' : 'split-b'}>${cx.in('free', i === 1 && (back || columns) ? { split: { back, columns } } : { split: null }).node(c)}</div>`)}</xb-split>`;
}

const spacer = (n) => html`<xb-spacer data-k=${n.k} class="spacer"></xb-spacer>`;
const divider = (n, cx) => html`<xb-divider data-k=${n.k} class=${cls('divider', cx.place === 'group' && 'cell')}></xb-divider>`;

export const STRUCTURE = { fragment, nav, screen, toolbar, section, stack, list, row, actions, disclosure, tabs, tab, sheet, split, spacer, divider };

export const STRUCTURE_CSS = css`
  xb-nav, .nav-page { display: flex; flex-direction: column; height: 100%; min-height: 0; }
  .nav-page > * { flex: 1 1 auto; min-height: 0; }

  xb-screen { display: flex; flex-direction: column; height: 100%; min-height: 0; position: relative; background: var(--xb-bg); }
  .bar {
    position: absolute; top: 0; left: 0; right: 0; z-index: 3; min-height: 44px;
    display: flex; align-items: center; gap: 4px; padding: 0 8px; transition: background 0.15s;
  }
  .bar-lead, .bar-trail { flex: 1 1 0; }
  .bar.solid { background: color-mix(in srgb, var(--xb-bg) 82%, transparent); backdrop-filter: saturate(1.6) blur(18px); -webkit-backdrop-filter: saturate(1.6) blur(18px); }
  .scrolled > .bar { box-shadow: 0 0.5px 0 var(--xb-separator); }
  .bar-lead { display: flex; align-items: center; min-width: 0; }
  /* a Back keeps its chevron: a long title (and the bar's other items) take
     its words first, then truncate — never drawn over it (iOS gives up the
     back title the same way) */
  .bar-lead:has(> .back) { min-width: calc(var(--xb-icon) + 12px); }
  .bar-trail { display: flex; align-items: center; justify-content: flex-end; gap: 4px; }
  .bar-title { flex: 0 1 auto; text-align: center; min-width: 0; padding: 4px 0; transition: opacity 0.15s; }
  .bar-title.away { opacity: 0; }
  .bt { font: var(--xb-font-headline); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  button.bt { display: inline-flex; align-items: center; gap: 4px; max-width: 100%; min-height: 36px; padding: 0 4px; color: inherit; }
  button.bt > span { overflow: hidden; text-overflow: ellipsis; } button.bt .ic { flex: none; width: 12px; height: 12px; color: var(--xb-muted); }
  /* with a line under it the two are the button, within the bar's height: what a screen starts with is not under it */
  button.bt:has(+ .bs) { position: relative; min-height: 0; } button.bt:has(+ .bs)::after { content: ''; position: absolute; inset: -4px -4px -20px; }
  .bs { font: var(--xb-font-caption); color: var(--xb-muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .back { display: flex; align-items: center; gap: 2px; color: var(--xb-accent-text); padding: 8px 8px 8px 0; font: var(--xb-font-body); min-width: 0; }
  .back .ic { width: calc(var(--xb-icon) + 6px); height: calc(var(--xb-icon) + 6px); stroke-width: 2.4; margin-right: -2px; }
  .back span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .tb-btn { display: flex; align-items: center; justify-content: center; min-width: 36px; height: 36px; color: var(--xb-accent-text); border-radius: 18px; }

  .body { flex: 1 1 auto; min-height: 0; overflow-y: auto; overflow-x: hidden; padding-top: 44px; display: flex; flex-direction: column; overscroll-behavior: contain; }
  /* scroll containers never squeeze their children (an overflow:hidden child
     would otherwise shrink to nothing) */
  .body > *, .sheet-body > *, .disc-body > *, xb-list > * { flex-shrink: 0; }
  .body.grouped { gap: 22px; padding: 62px var(--xb-margin) 40px; }
  .body.free { gap: 12px; padding: 56px var(--xb-margin) 32px; }
  .has-large > .body.grouped, .has-large > .body.free { padding-top: 44px; }
  .body.chat { overflow: hidden; padding: 44px 0 0; gap: 0; }
  :host([text="large"]) .bar:has(.bs) ~ .body.chat { padding-top: 58px; }
  .body.chat > xb-transcript { flex: 1 1 auto; min-height: 0; }
  .body.fills { overflow: hidden; padding-bottom: 0; }
  .body.fills > xb-terminal { flex: 1 1 auto; min-height: 0; margin: 0 calc(-1 * var(--xb-margin)); border-radius: 0; }
  .body.fills > xb-terminal > .term-bar { display: none; }
  .body.fills > xb-canvas.fill { flex: 1 1 auto; min-height: 0; margin: 0 calc(-1 * var(--xb-margin)); border-radius: 0; }
  .lt-block { padding: 2px 4px 0; margin-bottom: -6px; }
  .lt { margin: 0; font: var(--xb-font-large-title); letter-spacing: -0.02em; overflow-wrap: anywhere; }
  .ls { font: var(--xb-font-subheadline); color: var(--xb-muted); margin-top: 2px; }
  .search { display: flex; align-items: center; gap: 6px; height: 36px; padding: 0 10px; border-radius: 10px; background: var(--xb-fill); color: var(--xb-muted); flex: none; }
  .search input { flex: 1; min-width: 0; border: 0; outline: 0; background: none; color: var(--xb-text); font: var(--xb-font-body); }
  .search .ic { width: 18px; height: 18px; }
  .s-token { flex: 0 1 auto; min-width: 0; display: flex; align-items: center; gap: 4px; height: 26px; padding: 0 8px; border-radius: var(--xb-radius); background: var(--xb-accent); color: var(--xb-on-accent); font: var(--xb-font-footnote); font-weight: 600; }
  .s-token > span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .s-token .ic { width: 14px; height: 14px; }
  .search-wrap { display: flex; flex-direction: column; gap: 8px; flex: none; }
  .search-sugg { display: flex; flex-direction: column; }
  .sugg { display: flex; align-items: center; gap: 12px; text-align: left; color: var(--xb-text); }
  .sugg .ic { color: var(--xb-muted); width: 18px; height: 18px; }
  .bottombar { flex: none; display: flex; align-items: center; justify-content: space-between; gap: 8px; padding: 6px 12px 22px;
    border-top: 0.5px solid var(--xb-separator); background: color-mix(in srgb, var(--xb-bg) 88%, transparent); }
  .bottombar > xb-toolbar { flex: 1 1 auto; justify-content: space-around; }

  xb-toolbar { display: flex; align-items: center; gap: 2px; }
  /* rev 3: words in a bar ("Updated just now"), quiet, between its buttons in a bottom one */
  xb-toolbar > xb-text.text { font: var(--xb-font-footnote); color: var(--xb-muted); min-width: 0; flex: 0 1 auto; padding: 0 6px; }
  .bottombar > xb-toolbar:has(> xb-text) { justify-content: space-between; }
  .bottombar > xb-toolbar > xb-text.text { flex: 1 1 0; text-align: center; }
  .b-toolbar.s-filled { margin: 0 2px; }
  xb-toolbar > xb-badge { align-self: center; margin: 0 4px; }
  .toolbar > * { flex: none; }

  xb-section { display: block; }
  .sec-head { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; padding: 0 16px 7px; }
  .sec-title { display: flex; align-items: center; gap: 4px; min-width: 0; font: var(--xb-font-footnote); text-transform: uppercase; letter-spacing: 0.2px; color: var(--xb-muted); text-align: left; }
  button.sec-title { padding: 2px 0; }
  .sec-chev { width: 14px; height: 14px; stroke-width: 2.6; }
  .sec-badge { font: var(--xb-font-caption); font-weight: 600; color: var(--xb-muted); background: var(--xb-fill); border-radius: var(--xb-radius); padding: 1px 8px; font-variant-numeric: tabular-nums; }
  .sec-foot { padding: 7px 16px 0; font: var(--xb-font-footnote); color: var(--xb-muted); }
  xb-section.nested { padding-top: 12px; padding-bottom: 12px; }
  xb-section.nested .sec-head, xb-section.nested .sec-foot { padding-left: 0; padding-right: 0; }

  .group { background: var(--xb-surface); border-radius: var(--xb-radius-group); overflow: hidden; }
  /* a section on a scroll screen is a card of the app's own (Base Two: square); a list's groups are iOS's inset sections */
  .body.free xb-section > .group, xb-section.nested > .group { border-radius: var(--xb-radius); }
  .cell { position: relative; min-height: 44px; padding: 11px 16px; }
  .cell + .cell::before, .disc-body > .cell:first-child::before, .plain > * + *::before {
    content: ''; position: absolute; top: 0; left: var(--sep, 16px); right: 0; border-top: 0.5px solid var(--xb-separator);
  }
  .plain { margin: 0 calc(-1 * var(--xb-margin)); background: var(--xb-surface); }
  .plain > * { position: relative; }

  xb-stack { display: flex; min-width: 0; }
  xb-stack.v { flex-direction: column; }
  xb-stack.h { flex-direction: row; }
  xb-stack.wrap { flex-wrap: wrap; }
  /* rev 2 scroll: its children keep their size, to the screen's edges */
  xb-stack.scroll { overflow-x: auto; scrollbar-width: none; }
  xb-stack.scroll::-webkit-scrollbar { display: none; }
  xb-stack.h.scroll > * { flex: none; max-width: 85%; }
  xb-stack.h.scroll > :is(xb-button, xb-menu) .b-label { white-space: nowrap; }
  .body > xb-stack.scroll, .body.free > xb-stack.v > xb-stack.scroll { margin: 0 calc(-1 * var(--xb-margin)); padding: 0 var(--xb-margin); }
  xb-list { display: flex; flex-direction: column; gap: 22px; }

  xb-row { display: block; }
  xb-row.cell { padding: 0; }
  xb-row.lone { background: var(--xb-surface); border-radius: var(--xb-radius-group); }
  /* a row: lead | title+subtitle | (space) | detail | badge | check | chevron.
     Title and detail share the width equally until one fits (a short title
     leaves the detail room, a long detail wraps instead of the title). With
     large text a row with a subtitle stacks its detail and badge under the
     title, as iOS does, instead of squeezing three columns (so does one with
     a badge, whose title would otherwise break inside its words). */
  .row-main { display: grid; grid-template-columns: auto auto minmax(0, 1fr) auto auto auto auto auto;
    grid-template-areas: "lead text . detail badge check chev more"; align-items: center;
    min-height: 44px; padding: 10px 16px; outline-offset: -2px; }
  .row-main > .row-ic, .row-main > .row-dot { grid-area: lead; margin-right: 12px; }
  .row-ic:has(> .row-caret) { display: flex; align-items: center; }
  .row-caret { flex: none; width: 18px; color: var(--xb-muted); } .row-caret .ic { width: 14px; height: 14px; stroke-width: 2.6; }
  .row-main > .row-text { grid-area: text; }
  .row-main > .row-detail { grid-area: detail; margin-left: 12px; }
  .row-main > .pill { grid-area: badge; margin-left: 10px; justify-self: end; }
  .row-main > .row-check { grid-area: check; margin-left: 10px; }
  .row-main > .row-chev { grid-area: chev; margin-left: 8px; }
  .row-main > .row-more { grid-area: more; margin: -8px -10px -8px 4px; width: 36px; height: 36px; display: flex; align-items: center; justify-content: center; color: var(--xb-muted); border-radius: 18px; }
  .row-more .ic { width: calc(var(--xb-icon) - 2px); height: calc(var(--xb-icon) - 2px); }
  xb-actions.folded { display: none; }
  :host([text="large"]) .row-main.has-sub { grid-template-columns: auto minmax(0, 1fr) auto auto auto;
    grid-template-areas: "lead text check chev more" "lead detail check chev more" "lead badge check chev more"; }
  :host([text="large"]) .has-sub > .row-dot { align-self: start; margin-top: calc((var(--xb-line-body) - 8px) / 2); }
  :host([text="large"]) .has-sub > .row-ic { align-self: start; margin-top: calc((var(--xb-line-body) - var(--xb-icon)) / 2); }
  :host([text="large"]) .has-sub > .row-detail { margin: 2px 0 0; text-align: left; }
  :host([text="large"]) .has-sub > .pill { margin: 6px 0 0; justify-self: start; }
  .tap > .row-main { cursor: pointer; }
  .tap > .row-main:active { background: var(--xb-fill); }
  .disabled { opacity: 0.45; }
  .row-ic { display: flex; flex: none; }
  .row-dot { width: 8px; height: 8px; border-radius: 4px; flex: none; margin-left: -2px; }
  .bg-muted { background: var(--xb-muted); } .bg-accent { background: var(--xb-accent); } .bg-ok { background: var(--xb-ok); }
  .bg-warn { background: var(--xb-warn); } .bg-danger { background: var(--xb-danger); }
  .row-text { min-width: 0; }
  .row-title { overflow-wrap: anywhere; }
  .row-sub { font: var(--xb-font-subheadline); color: var(--xb-muted); margin-top: 1px; overflow-wrap: anywhere; white-space: pre-line; }
  .row-sub.mono { font-family: var(--xb-mono); font-variant-ligatures: none; font-size: calc(var(--xb-size-subheadline) * 0.94); }
  .row-detail { color: var(--xb-muted); text-align: right; min-width: 0; overflow-wrap: anywhere; }
  .row-detail.at { white-space: nowrap; font-variant-numeric: tabular-nums; }
  /* rev 3: a line limit, the last line ending in "…" (SwiftUI's lineLimit + tail truncation) */
  .row-title.clamp, .row-sub.clamp { display: -webkit-box; -webkit-box-orient: vertical; overflow: hidden; }
  .row-main > .row-ext { grid-area: chev; margin-left: 8px; color: var(--xb-muted); display: flex; }
  .row-ext .ic { width: calc(var(--xb-icon) - 4px); height: calc(var(--xb-icon) - 4px); }
  /* a row on a card (compact, D350): the app's row there — no plate, no side
     padding (it lines up with the card's other content), at least 44 pt tall,
     its text 10 pt from top and bottom: 44 pt for one line, about 62 for two */
  :host([compact]) xb-row.lone { background: none; border-radius: 0; }
  :host([compact]) xb-row.lone > .row-main { padding: 10px 0; }
  :host([compact]) xb-row.lone > .row-content { padding: 0 0 10px; }
  :host([compact]) xb-row.lone > xb-actions { padding: 0 0 10px; }
  .row-check { color: var(--xb-accent-text); display: flex; }
  .row-chev { color: var(--xb-muted); opacity: 0.6; display: flex; margin-right: -6px; }
  .row-chev .ic { width: calc(var(--xb-icon) - 2px); height: calc(var(--xb-icon) - 2px); stroke-width: 2.6; }
  .row-content { padding: 0 16px 12px; display: flex; flex-direction: column; gap: 8px; }
  .pill { flex: none; font: var(--xb-font-footnote); font-weight: 600; padding: 2px 9px; border-radius: var(--xb-radius); background: var(--xb-fill); color: var(--xb-muted); white-space: nowrap; font-variant-numeric: tabular-nums; }
  .pill-accent { background: color-mix(in srgb, var(--xb-accent) 20%, transparent); color: var(--xb-accent-text); }
  .pill-ok { background: color-mix(in srgb, var(--xb-ok) 16%, transparent); color: var(--xb-ok); }
  .pill-warn { background: color-mix(in srgb, var(--xb-warn) 18%, transparent); color: var(--xb-warn); }
  .pill-danger { background: color-mix(in srgb, var(--xb-danger) 16%, transparent); color: var(--xb-danger); }

  xb-actions { display: flex; flex-wrap: wrap; gap: 8px; padding: 0 16px 12px; }
  xb-row:has(.row-ic) > xb-actions, xb-row:has(.row-dot) > xb-actions { padding-left: var(--sep); }

  xb-disclosure { display: block; }
  xb-disclosure.cell { padding: 0; }
  .disc-head { display: flex; align-items: center; gap: 8px; width: 100%; min-height: 44px; padding: 10px 16px; text-align: left; }
  .disc-t { flex: 1; min-width: 0; overflow-wrap: anywhere; }
  .disc-chev { color: var(--xb-accent-text); transition: transform 0.15s; width: calc(var(--xb-icon) - 4px); height: calc(var(--xb-icon) - 4px); stroke-width: 2.6; }
  .open > .disc-head .disc-chev { transform: rotate(90deg); }
  .disc-body { display: block; }
  xb-disclosure.cell > .disc-body { padding-left: 12px; }
  xb-disclosure.free > .disc-head { padding: 6px 0; font: var(--xb-font-headline); }
  xb-disclosure.free > .disc-body { display: flex; flex-direction: column; gap: 12px; padding-top: 4px; }

  xb-tabs.tabs-seg { display: contents; }
  xb-tabs.tabs-seg.cell { display: block; }
  xb-tab { display: contents; }
  .seg { display: flex; padding: 2px; border-radius: 9px; background: var(--xb-fill); flex: none; }
  .seg-item { flex: 1 1 0; min-width: 0; display: flex; align-items: center; justify-content: center; gap: 6px; padding: 5px 8px; border-radius: 7px; font: var(--xb-font-subheadline); font-weight: 500; color: var(--xb-text); white-space: nowrap; }
  .seg-item.on { background: var(--xb-control-on); box-shadow: var(--xb-control-shadow); font-weight: 600; }
  .seg-item span { overflow: hidden; text-overflow: ellipsis; }
  /* in a bar the segments keep their labels whole: the bar gives the toolbar
     its full width before the title (1h 6h 2… otherwise) */
  xb-toolbar .seg-item { flex: none; }
  xb-toolbar .seg-item span { overflow: visible; }
  .tab-badge { font: var(--xb-font-caption2); font-weight: 700; background: var(--xb-danger); color: var(--xb-on-danger); border-radius: 999px; padding: 1px 6px; }
  xb-tabs.tabs-bar { display: flex; flex-direction: column; height: 100%; min-height: 0; }
  xb-tabs.tabs-bar > .tabs-body { flex: 1 1 auto; min-height: 0; display: flex; flex-direction: column; }
  xb-tabs.tabs-bar > .tabs-body > xb-tab:not([hidden]) { display: flex; flex-direction: column; flex: 1 1 auto; min-height: 0; }
  .tabbar { display: flex; flex: none; padding: 6px 8px 22px; border-top: 0.5px solid var(--xb-separator);
    background: color-mix(in srgb, var(--xb-surface) 88%, transparent); backdrop-filter: blur(18px); }
  /* tab bar labels keep their size at every text size, as on iOS
     (theme-ok: the app's tab bar idiom, 10 pt labels) */
  .tb-item { flex: 1; display: flex; flex-direction: column; align-items: center; gap: 2px; font: 500 10px/12px var(--xb-family); color: var(--xb-muted); position: relative; }
  .tb-item.on { color: var(--xb-accent-text); }
  .tb-item .ic { width: 24px; height: 24px; }
  .tb-item .tab-badge { position: absolute; top: -4px; left: calc(50% + 6px); }

  .sheet-layer { position: fixed; inset: 0; z-index: 20; display: flex; flex-direction: column; justify-content: flex-end; }
  .scrim { position: absolute; inset: 0; background: var(--xb-scrim); animation: xb-fade 0.2s ease-out; }
  .sheet { position: relative; display: flex; flex-direction: column; background: var(--xb-bg); border-radius: 14px 14px 0 0;
    box-shadow: var(--xb-shadow); animation: xb-rise 0.25s cubic-bezier(0.2, 0.9, 0.3, 1); min-height: 0; }
  .sheet.d-large { height: calc(100% - 12px); }
  .sheet.d-medium { height: 52%; }
  .sheet.d-fit { max-height: calc(100% - 12px); } /* rev 3: as tall as what it holds, scrolling past the screen */
  .sheet.d-full { height: 100%; border-radius: 0; padding-top: 6px; }
  .sheet-layer.drawer { flex-direction: row; justify-content: flex-start; }
  .sheet.edge-leading { height: 100%; width: min(86%, 400px); border-radius: 0 14px 14px 0; animation: xb-slide 0.25s cubic-bezier(0.2, 0.9, 0.3, 1); padding-top: 6px; }
  @keyframes xb-slide { from { transform: translateX(-40%); opacity: 0.4; } }
  .grabber { width: 36px; height: 5px; border-radius: 3px; background: var(--xb-border); margin: 6px auto 0; flex: none; }
  .sheet-bar { display: flex; align-items: center; gap: 4px; padding: 4px 12px 6px; flex: none; min-height: 48px; }
  .sheet-x { width: 32px; height: 32px; border-radius: 16px; background: var(--xb-fill); color: var(--xb-muted); display: flex; align-items: center; justify-content: center; }
  .sheet-x .ic { width: 16px; height: 16px; stroke-width: 2.6; }
  .sheet-body { flex: 1 1 auto; min-height: 0; overflow-y: auto; padding: 8px var(--xb-margin) 32px; display: flex; flex-direction: column; gap: 14px; }
  .sheet-body.whole { padding: 0; }
  .sheet-body.whole > * { flex: 1 1 auto; min-height: 0; }
  @keyframes xb-fade { from { opacity: 0; } }
  @keyframes xb-rise { from { transform: translateY(40%); opacity: 0.4; } }

  .root { container: xbroot / inline-size; }
  xb-split { display: flex; flex-direction: column; height: 100%; min-height: 0; }
  xb-split > div { flex: 1 1 50%; min-width: 0; min-height: 0; display: flex; flex-direction: column; }
  xb-split > div > * { flex: 1 1 auto; min-width: 0; min-height: 0; }
  xb-split > .split-a { border-bottom: 0.5px solid var(--xb-separator); }
  /* rev 2: a compact split with a detail state is a stack (the list, or the detail over it) */
  xb-split.collapse > div { flex: 1 1 auto; border: 0; }
  xb-split.collapse:not(.detail-open) > .split-b, xb-split.collapse.detail-open > .split-a { display: none; }
  .split-cols { display: none; }
  @container xbroot (min-width: 700px) {
    xb-split.collapse.auto > .split-a, xb-split.collapse.auto > .split-b { display: flex; }
    xb-split.auto .split-back { display: none; }
    xb-split.auto .split-cols { display: flex; }
    xb-split.auto.cols-detail > .split-a { display: none; }
    xb-split.auto { flex-direction: row; }
    xb-split.auto > .split-a { flex: 0 0 clamp(280px, 36%, 400px); border-bottom: 0; border-right: 0.5px solid var(--xb-separator); }
    xb-split.auto > .split-b { flex: 1 1 auto; }
    /* halves: half each while the second keeps 480px (SplitLayout.halfWidth) */
    xb-split.auto.halves > .split-a { flex: 0 0 max(280px, min(50%, calc(100% - 480px))); }
    xb-split.auto.halves > .split-b { flex: 1 1 auto; }
  }

  xb-spacer { display: block; flex: 1 1 auto; min-width: 8px; min-height: 8px; }
  xb-divider { display: block; flex: none; align-self: stretch; border-top: 0.5px solid var(--xb-separator); }
  xb-stack.h > xb-divider { border-top: 0; border-left: 0.5px solid var(--xb-separator); }
  xb-divider.cell { min-height: 0; padding: 0; border: 0; height: 8px; background: var(--xb-bg); }
`;

