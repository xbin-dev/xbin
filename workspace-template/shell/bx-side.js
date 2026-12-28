/**
 * <bx-side> — the shell's sidebar (D405): sections, as an IDE has them. A
 * switcher at the top shows one at a time; any of them can be pulled out into
 * a pane of its own under it (its tab dragged into the list, or its menu),
 * with a header, a fold, a height and a scroll of its own, and put back —
 *
 *   Tiles           every tile the person can use
 *   Screens         their screens and their organisations', open as a tab or not
 *   Mobile screens  the xbin app's (D348), theirs and their organisations'
 *   System          an admin's view of the machine and xbind's build
 *
 * The first three are organised trees: the person's own folders (one list
 * for all three; side-model.js says which section shows which), then a
 * group per owner — mine, each organisation, the workspace (D24/D55) — with
 * its shared curated folders in Tiles. A–Z in a header turns that section
 * into one alphabetical list of everything in it, each row naming its owner.
 * The filter at the top narrows all of them and opens what is folded, until
 * it is cleared or a tab is picked.
 *
 * A row is a name with its icon, its marks, and one ⋯ (the right click's and
 * the long press's menu too). A click opens: a tile on the screen shown, a
 * screen as a tab. What is open is strong with a rule, what is in front is
 * the selection. The arrow keys walk a section's rows, left and right fold.
 *
 * The host element IS the aside: the shell sizes it, marks it
 * `drawer`/`open` on phones, and keeps the collapsed stub and the resize
 * handle beside it. It renders from one `state` view the shell assembles
 * (_sideState) and acts through one `actions` object (_sideActions): every
 * mutation — filing, folders, drafts, screens, opening a tile or a menu — is
 * the shell's, so the layout persistence and the draft flows have one owner.
 * Local state is what only the sidebar cares about: the filter text and the
 * drag-hover highlights.
 */
import { LitElement, html, nothing } from 'lit';
import { pathHas, dragPointer } from '/vendor/bx-kit.js';
import { LongPress, prBadge, screenIdOf, scopeOf, ownerKeyOf, worstStatus,
  followDeployments, wantDeployState, partitionMark, statusIcon } from './shell-kit.js';
import { offloaded, unlisted } from './menus.js';
import { ago } from './rev-draft.js';
import { statusCss, prbCss, partCss } from './shell-css.js';
import { sideCss } from './side-css.js';
import { flaggedIn, promptWords } from './prompts.js';
import { titleOf, iconOf, nameOf } from '/vendor/tile-meta.js';
import { hasIcon } from '/vendor/bx-icons.js';
import { screenIcon, iconText, screenMode, MODE_INFO } from './modes.js';
import { tileIcon, iconCss } from './shell-icons.js'; // the tile's icon in place of its glyph (D369)
import { GROUP } from './tab-groups.js';
import { GROUP_ICON } from './shell-icon-pick.js';
import { folderSections, groupSections, itemsFor, itemId, screenGroups, ownerLabel, byName, matches, secState, withSec, views, pullOut, putBack } from './side-model.js';

// The tree's row icons — drawn glyphs (/vendor/bx-icons.js), never emoji or
// font glyphs, so they look the same everywhere: a tile is an app (a
// window), a screen its layout's glyph, a mobile screen a phone.
const APP_ICON = html`<bx-icon name="window"></bx-icon>`;
const caret = (open) => html`<bx-icon name=${open ? 'caret-down' : 'caret-right'}></bx-icon>`;
const ICON = { tiles: 'window', screens: 'grid', mobile: 'device', sys: 'server' };
const TAB = { tiles: 'Tiles', screens: 'Screens', mobile: 'Mobile' };
const VIEW = 'application/bx-side-view'; // a section dragged: its tab out, its pane's header back
const TITLE = { tiles: 'Tiles', screens: 'Screens', mobile: 'Mobile screens' };
const NEW = { tiles: 'new tile', screens: 'new screen', mobile: 'new mobile screen' };
const base = (p) => p.slice(p.lastIndexOf('/') + 1);
// what is dragged is no <button>: Firefox starts no drag from one's padding
const press = (e) => { if (e.target === e.currentTarget && (e.key === 'Enter' || e.key === ' ')) { e.preventDefault(); e.currentTarget.click(); } };

export class BxSide extends LitElement {
  static properties = {
    state: { attribute: false },   // the shell's view: see _sideState in bx-shell.js
    actions: { attribute: false }, // the shell's handlers: see _sideActions
    _q: { state: true },           // the filter box
    _dropBefore: { state: true },  // row hovered as a drop target
    _dropFolder: { state: true },  // folder hovered as a drop target
    _out: { state: true },         // what is dragged over where it would land: a section 'split' | 'tabs', a tab group 'list'
    _grab: { state: true },        // a section's edge being dragged {key, h}
  };
  static styles = [sideCss, statusCss, prbCss, partCss, iconCss];

  constructor() {
    super();
    this.state = {}; this.actions = {};
    this._q = ''; this._dropBefore = null; this._dropFolder = null; this._grab = null; this._out = '';
    this._view = ''; // the section being dragged
    this._back = ''; // the pane whose button put it back: its tab takes the focus the button had
    this._tops = {}; // how far each list was scrolled
    this._press = new LongPress();
  }
  // Tile deployments (optional): the tree shows none of it (a pinned
  // primary is the window's and the tile menu's business); a row's state —
  // what the tile menu offers — loads when the pointer reaches the row,
  // before a menu opens from it.
  connectedCallback() {
    super.connectedCallback();
    followDeployments();
  }
  get _s() { return this.state ?? {}; }
  get _a() { return this.actions ?? {}; }
  get _filtering() { return !!this._q.trim(); }

  // ---- the data ----
  // the tiles listed: never the root, a blueprint or an archived one; a switched-off one behind "Show switched off" (D42, D351)
  get _tiles() {
    const s = this._s;
    return (s.components ?? []).filter((c) => c.path !== 'root' && !c.template && !offloaded(c) && (s.showHidden || !unlisted(c)));
  }
  // Tiles' groups (D24): mine, one per org, the workspace for the rest; a tile in one of the person's folders is
  // listed there instead. A group whose shared folders are being curated stays put even while empty.
  _tileGroups(tiles) {
    const s = this._s, filed = new Set((s.side?.folders ?? []).flatMap((f) => f.items ?? [])), by = new Map();
    const group = (key) => { if (!by.has(key)) by.set(key, { key, comps: [] }); return by.get(key); };
    if (s.myId) group('mine');
    for (const o of (s.who?.orgs ?? [])) group('org:' + o.id);
    for (const c of tiles) if (!filed.has(c.path)) group(ownerKeyOf(c, s.myId)).comps.push(c);
    return [...by.values()].filter((x) => x.comps.length || !!s.folderDrafts?.[scopeOf(x.key)]);
  }
  _ctx(key) { return this._a.folderCtx?.(key ?? 'top') ?? { key: 'top', folders: [], canEdit: false, shared: false, mutate() {} }; }
  _childFolders(parentId, ctx) { return ctx.folders.filter((f) => (f.parent ?? null) === (parentId ?? null)); }
  // _flagged(f, ctx) → how many tiles in folder f and the folders under it have decisions waiting (D195).
  _flagged(f, ctx, depth = 0) {
    if (!this._s.prompts?.size || depth > 32) return 0;
    return flaggedIn(this._s.prompts, f.items) + this._childFolders(f.id, ctx).reduce((n, c) => n + this._flagged(c, ctx, depth + 1), 0);
  }
  _isFolderOpen(f, ctx) {
    if (this._filtering) return true; // force-open while filtering
    return ctx.shared ? (this._s.side?.sharedOpen?.[f.id] ?? true) : !!f.open;
  }
  _comp(path) { return (this._s.components ?? []).find((c) => c.path === path); }
  _isActive(path) { return this._s.activePath === path && this._isOpen(path); }
  _isOpen(path) { return !!this._s.openPaths?.has(path); }
  _statusOf(path) { return this._s.status?.[path]; }
  _whoLabel(id) { return !id ? 'someone' : id === this._s.myId ? 'you' : id; }
  // What a tile calls itself (D194: its page's title, its manifest's), else its path's last part
  _nameOf(c) { return titleOf(c.path, c, this._s.metaOf?.(c.path)); }
  // rows by path → the name shown: two tiles of one name in a list show their paths
  _names(comps) {
    const n = new Map(), of = new Map(comps.map((c) => [c.path, this._nameOf(c)]));
    for (const v of of.values()) n.set(v, (n.get(v) ?? 0) + 1);
    for (const [p, v] of of) if (n.get(v) > 1 && v === nameOf(p)) of.set(p, p);
    return of;
  }
  _tileMatches(c) { return matches(this._q, c.path, this._nameOf(c)); }
  // the tab groups in the sidebar (D434), by the item a folder names one with
  get _groups() { return new Map((this._s.groups ?? []).map((g) => [GROUP + g.id, g])); }
  // a group's screens of one section: those the filter lets through, all of them where it finds the group's name
  _groupTabs(g, sec) { return g.tabs.filter((t) => (t.kind === 'mobile') === (sec === 'mobile') && (matches(this._q, g.name) || matches(this._q, t.s.name, t.s.org))); }
  // a folder's items of one section, as rows: [{item, …}], what this person can see and the filter lets through
  _folderRows(f, sec, group) {
    const s = this._s, out = [];
    if (sec !== 'tiles' && !group) for (const [it, g] of this._groups) if (f.items?.includes(it) && this._groupTabs(g, sec).length) out.push({ item: it, g });
    for (const it of itemsFor(f, sec)) {
      if (sec === 'tiles') {
        const c = this._comp(it);
        if (!c || c.template || offloaded(c) || (unlisted(c) && !s.showHidden)) continue;
        if (group && !group.has(it)) continue; // unreadable, another owner's, or filed in a folder of the person's own
        if (this._tileMatches(c)) out.push({ item: it, c });
      } else {
        const org = it.startsWith('#orgscreen:'), id = itemId(it);
        const sc = sec === 'mobile' ? this._mobileById(id) : (org ? s.orgScreens : s.screens)?.find((x) => x.id === id);
        if (sc && matches(this._q, sc.name, sc.org)) out.push({ item: it, s: sc, org: sc.org ?? '' });
      }
    }
    return out;
  }
  _folderShown(f, ctx, sec, group, secs, depth = 0) {
    if (depth > 32 || (secs && !secs.get(f.id)?.has(sec))) return false;
    if (this._folderRows(f, sec, group).length) return true;
    if (this._childFolders(f.id, ctx).some((c) => this._folderShown(c, ctx, sec, group, secs, depth + 1))) return true;
    // an empty one shows to whoever can fill it, and under a filter only by its name
    return ctx.canEdit && matches(this._q, f.name);
  }
  _mobileById(id) { const m = this._s.mobile; return [...(m?.mine ?? []), ...(m?.org ?? [])].find((x) => x.id === id); }

  // ---- gestures ----
  // A right-click on a row opens its menu; inputs, links and buttons keep
  // the native menu. Stopped either way: the shell's <main> handler must not
  // turn a sidebar right-click into a canvas menu.
  _onContextMenu(e) {
    e.stopPropagation();
    if (this._s.phone && this._s.menuOpen) { e.preventDefault(); return; }
    if (pathHas(e, 'input, textarea, select, a, button, .prb, bx-menu, bx-dialog')) return;
    const row = e.target.closest('[data-row]');
    if (!row?._menu) return;
    e.preventDefault();
    const r = row.getBoundingClientRect(), key = !e.clientX && !e.clientY; // the menu key: under the row
    row._menu({ clientX: key ? r.left + 24 : e.clientX, clientY: key ? r.bottom : e.clientY });
  }
  // whose a row is, in a list without groups: an organisation by name, the rest by glyph
  _owner(key) {
    const org = key.startsWith('org:');
    return html`<span class="own" title=${ownerLabel(key)}>${org ? ownerLabel(key) : html`<bx-icon name=${key === 'mine' ? 'person' : 'home'} label=${ownerLabel(key)}></bx-icon>`}</span>`;
  }
  // what every row has: its menu (right click, long press, ⋯), and its place for the arrow keys
  _more(menu, label, what = 'menu') {
    return html`<button class="ib more" tabindex="-1" title=${what} aria-label=${`${what}: ${label}`} @pointerdown=${(e) => e.stopPropagation()}
      @click=${(e) => { e.stopPropagation(); menu(e, e.currentTarget.getBoundingClientRect()); }}><bx-icon name="ellipsis"></bx-icon></button>`;
  }
  _rowStart(e, menu) { e.currentTarget._menu = menu; this._press.start(e, () => menu(null), this._s.phone); }
  // The arrow keys (one tab stop a section): up and down a row, right unfolds or goes in, left folds or goes out.
  _keys(e) {
    const row = e.target.closest?.('[data-row]');
    if (!row || e.target !== row || e.altKey || e.ctrlKey || e.metaKey) return;
    const rows = [...e.currentTarget.querySelectorAll('[data-row]')], i = rows.indexOf(row), depth = +row.dataset.d;
    const go = (r) => { if (r) { for (const x of rows) x.tabIndex = -1; r.tabIndex = 0; r.focus(); r.scrollIntoView({ block: 'nearest' }); } };
    const fold = row.getAttribute('aria-expanded');
    switch (e.key) {
      case 'ArrowDown': go(rows[i + 1]); break;
      case 'ArrowUp': go(rows[i - 1]); break;
      case 'Home': go(rows[0]); break;
      case 'End': go(rows.at(-1)); break;
      case 'ArrowRight': if (fold === 'false') row.click(); else if (fold) go(rows[i + 1]); break;
      case 'ArrowLeft': if (fold === 'true' && !this._filtering) row.click(); else go(rows.slice(0, i).reverse().find((r) => +r.dataset.d < depth)); break;
      case 'Enter': case ' ': row.click(); break;
      default: return;
    }
    e.preventDefault();
  }
  updated() {
    const back = this._back && this.renderRoot.querySelector(`.view[data-view="${this._back}"]`);
    if (back) { this._back = ''; back.focus(); }
    // one row a section takes the Tab key: the focused one, else the one in front, else the first
    for (const b of this.renderRoot.querySelectorAll('.secb')) {
      const rows = [...b.querySelectorAll('[data-row]')];
      const at = rows.find((r) => r === this.renderRoot.activeElement) ?? rows.find((r) => r.matches('.active, .on')) ?? rows[0];
      for (const r of rows) { r.tabIndex = r === at ? 0 : -1; }
      // the tabs share one list's element: each view comes back where it was left, a filter's list starts at its top
      if (b._at !== b.dataset.at) {
        if (b._at && this._s.phone && b.closest('.fill')) this.renderRoot.querySelector('.root').scrollTop = 0; // (the drawer scrolls as one)
        b._at = b.dataset.at;
        b.scrollTop = this._tops[b._at] ?? 0;
      }
    }
  }
  // Drop onto a row: inside a folder = reorder there; on a root row = unfile
  // from that row's context (a shared scope only while curating it).
  _dropOnItem(e, target, folderId, ctxKey) {
    if (e.dataTransfer.types.includes(VIEW)) return; // a section's tab: the list's (_viewDrop)
    e.preventDefault(); e.stopPropagation();
    this._dropBefore = null; this._out = '';
    const item = this._dragged(e);
    if (!item || item === target) return;
    if (ctxKey?.group) { const t = itemId(item); if (!item.startsWith(GROUP) && /^#/.test(item)) this._a.joinGroup?.(ctxKey.group, t, target ? itemId(target) : null); return; }
    const mine = item.startsWith(GROUP) && ctxKey !== 'top', ctx = this._ctx(mine ? 'top' : ctxKey ?? 'top'); // (a tab group is in no shared folder: onto any row, into the list)
    if (!ctx.canEdit) return;
    if (folderId && !mine) this._a.moveInto?.(folderId, item, target, ctx);
    else this._a.fileInto?.('', item, ctx);
  }
  // the folder item a drag carries: a tile's path, or a screen's reference
  _dragged(e) {
    const t = e.dataTransfer, sid = t.getData('application/bx-screen'), gid = t.getData('application/bx-tabgroup');
    if (gid) return GROUP + gid;
    if (sid) return (t.types.includes('application/bx-orgscreen') ? '#orgscreen:' : t.types.includes('application/bx-mobile') ? '#mobile:' : '#screen:') + sid;
    return t.getData('application/bx-comp');
  }
  _drags(e) { return ['application/bx-comp', 'application/bx-screen', 'application/bx-tabgroup'].some((t) => e.dataTransfer.types.includes(t)); }
  // Dropped on empty sidebar space: a folder → top level of its context, a
  // row → out of the person's folders.
  _dropOnSpace(e) {
    if (e.dataTransfer.types.includes(VIEW)) { this._viewDrop(e); return; }
    this._out = '';
    const fid = e.dataTransfer.getData('application/bx-folder');
    const fctx = e.dataTransfer.getData('application/bx-folder-ctx') || 'top';
    if (fid) { this._a.unnestFolder?.(fid, this._ctx(fctx)); return; }
    const item = this._dragged(e), from = e.dataTransfer.getData('application/bx-in-group');
    if (from) this._a.leaveGroup?.(itemId(item)); else if (item) this._a.fileInto?.('', item, this._ctx('top'));
  }

  // ---- a section ----
  _sec(key) { return secState(this._s.side, key); }
  _setSec(key, patch) { this._a.saveSide?.(withSec(this._s.side, key, patch)); }
  // a section's own buttons: its menu, A–Z, new
  _tools(key) {
    const az = this._sec(key).az;
    return html`<span class="tools" data-tools=${key}>
      <button class="ib dots" title="more" aria-label=${`${TITLE[key]}: more`} @click=${(e) => this._a.sectionMenu?.(key, e.currentTarget.getBoundingClientRect(), this._curated())}><bx-icon name="ellipsis"></bx-icon></button>
      <button class="ib az" aria-pressed=${az ? 'true' : 'false'} title=${az ? 'all of them, alphabetical: click for the tree' : 'the tree, by folder and owner: click for all of them, alphabetical'}
        aria-label=${`${TITLE[key]} in alphabetical order`} @click=${() => this._setSec(key, { az: !az })}>A–Z</button>
      <button class="ib new" title=${NEW[key]} aria-label=${NEW[key]} @click=${() => this._a.create?.(key)}><bx-icon name="plus"></bx-icon></button></span>`;
  }
  // key's section around rows (nothing: none under this filter): the switcher's, a body alone; pulled out — and while
  // the filter narrows them all — under a header of its own
  _section(key, rows, { flat = false } = {}) {
    const find = this._filtering, at = find ? `?${this._q}` : `${key}${flat ? ' az' : ''}`;
    if (find && rows === nothing) return nothing;
    const body = html`<div class="secb ${flat ? 'flat' : ''}" role="tree" aria-label=${TITLE[key]} data-at=${at} @scroll=${(e) => { if (!find) this._tops[at] = e.currentTarget.scrollTop; }}
      @keydown=${(e) => this._keys(e)}>${rows}</div>`;
    if (!find && views(this._s.side).tab === key) {
      return html`<section class="sec open fill ${{ split: 'landing', list: 'taking' }[this._out] ?? ''}" data-sec=${key} role="tabpanel" aria-label=${TITLE[key]}>${body}</section>`;
    }
    const st = this._sec(key), open = find || !st.closed, h = this._grab?.key === key ? this._grab.h : st.h, sized = open && !find && h;
    const name = html`<bx-icon class="vi" name=${ICON[key]}></bx-icon><span class="st">${TAB[key]}</span>`;
    return html`<section class="sec ${open ? 'open' : ''} ${sized ? 'sized' : ''}" data-sec=${key} aria-label=${TITLE[key]} style=${sized ? `flex-basis:${h}px` : nothing}>
      ${open && !this._s.phone && !find ? html`<div class="grab ${this._grab?.key === key ? 'on' : ''}" title="drag: this pane's height (a double click: as its rows need)"
        @pointerdown=${(e) => this._grabStart(e, key)} @dblclick=${() => this._setSec(key, { h: 0 })}></div>` : nothing}
      ${find ? html`<div class="sech"><div class="sect still">${name}</div></div>` : html`
      <div class="sech" draggable=${this._s.phone ? 'false' : 'true'} @dragstart=${(e) => this._viewDrag(e, key)} @dragend=${() => this._viewEnd()} @contextmenu=${(e) => this._viewMenu(e, key)}>
        <div class="sect" role="button" tabindex="0" aria-expanded=${open ? 'true' : 'false'} title=${`${open ? 'fold' : 'unfold'}; drag it to the tabs to put it back`}
          @click=${() => this._setSec(key, { closed: open })} @keydown=${press}><span class="tri">${caret(open)}</span>${name}</div>
        ${this._tools(key)}<button class="ib back" title="back into the tabs" aria-label=${`${TITLE[key]}: back into the tabs`} @click=${() => { this._back = key; this._a.saveSide?.(putBack(this._s.side, key)); }}><bx-icon name="chevron-up"></bx-icon></button>
      </div>`}
      ${open ? body : nothing}
    </section>`;
  }
  // ---- the switcher, and pulling a section out of it ----
  _viewDrag(e, key) { this._view = key; e.dataTransfer.setData(VIEW, key); e.dataTransfer.effectAllowed = 'move'; e.stopPropagation(); }
  _viewEnd() { this._view = ''; this._out = ''; }
  _viewMenu(e, key) { e.preventDefault(); e.stopPropagation(); this._a.viewMenu?.(key, { clientX: e.clientX, clientY: e.clientY }); }
  // what a section dropped on el does: a tab over any list, 'split' (a pane); a pane's header over the tabs, 'tabs';
  // a tab let go on the tabs is a click that moved, 'show'
  _viewTo(at) {
    const el = at.closest ? at : at.parentElement; // (Firefox: a text node)
    const tab = views(this._s.side).tabs.includes(this._view);
    return !this._view ? '' : el?.closest('.views') ? (tab ? 'show' : 'tabs') : tab && el?.closest('.sec:not(.sys)') ? 'split' : '';
  }
  _over(e) {
    const view = e.dataTransfer.types.includes(VIEW), to = view ? this._viewTo(e.target) : '';
    if (view) this._out = to === 'show' ? '' : to;
    else if (e.dataTransfer.types.includes('application/bx-tabgroup')) this._out = e.composedPath().some((x) => x.matches?.('.folder, .views')) ? '' : 'list';
    if (to || this._drags(e) || e.dataTransfer.types.includes('application/bx-folder')) e.preventDefault();
  }
  _viewDrop(e) {
    const key = this._view, to = this._viewTo(e.target), side = this._s.side;
    this._viewEnd();
    if (!to) return;
    e.preventDefault(); e.stopPropagation();
    if (to === 'show') this._show(key); else { const patch = to === 'split' ? pullOut(side, key) : putBack(side, key); if (patch) this._a.saveSide?.(patch); }
  }
  // a tab picked: its view alone, so a filter over all of them ends
  _show(key) { this._q = ''; if (views(this._s.side).tab !== key) this._a.saveSide?.({ tab: key }); }
  _switcher(counts) {
    const v = views(this._s.side), many = v.tabs.length > 1, drag = many && !this._s.phone && !this._filtering;
    const walk = (e) => {
      const d = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
      if (!d || !many) return;
      e.preventDefault();
      const k = v.tabs[(v.tabs.indexOf(v.tab) + d + v.tabs.length) % v.tabs.length];
      this._show(k);
      this.renderRoot.querySelector(`.view[data-view="${k}"]`)?.focus();
    };
    return html`<div class="views ${this._out === 'tabs' ? 'landing' : ''}" role="tablist" aria-label="the sidebar's views" @keydown=${walk}>
      ${v.tabs.map((k) => { const on = k === v.tab && !this._filtering; return html`<div class="view ${on ? 'on' : ''}" role="tab" aria-selected=${on ? 'true' : 'false'} aria-label=${TITLE[k]} tabindex=${k === v.tab ? 0 : -1} data-view=${k}
        draggable=${drag ? 'true' : 'false'} title=${`${TITLE[k]} (${counts[k]})${drag ? ': drag into the list for a pane of its own' : ''}`}
        @click=${() => this._show(k)} @keydown=${press} @contextmenu=${(e) => this._viewMenu(e, k)}
        @dragstart=${(e) => this._viewDrag(e, k)} @dragend=${() => this._viewEnd()}><bx-icon name=${ICON[k]}></bx-icon><span class="vl">${TAB[k]}</span></div>`; })}</div>`;
  }
  _grabStart(e, key) {
    if (e.button !== 0) return;
    e.preventDefault();
    const sec = e.currentTarget.closest('.sec'), y0 = e.clientY, h0 = sec.offsetHeight, max = this.offsetHeight - 240;
    dragPointer({ ev: e, cursor: 'row-resize',
      onMove: (ev) => { this._grab = { key, h: Math.round(Math.min(max, Math.max(84, h0 + y0 - ev.clientY))) }; },
      onUp: () => { const g = this._grab; this._grab = null; if (g) this._setSec(key, { h: g.h }); },
      onCancel: () => { this._grab = null; } });
  }
  // the shared folder sets this person curates (D55), for the Tiles menu
  _curated() {
    return this._tileGroups(this._tiles).map((g) => scopeOf(g.key)).filter((k) => k && this._ctx(k).curator && !this._ctx(k).draft).map((k) => ({ scope: k, label: ownerLabel(k === 'ws' ? 'workspace' : k) }));
  }

  // an owner's group: its row, then body() while it is unfolded; one group alone has no row
  _group(sec, key, body, single, extra = nothing, dnd = {}) {
    if (single) return body(0);
    const fold = sec === 'tiles' ? key : `${sec}:${key}`, editing = !!dnd.editing;
    const open = this._filtering || editing || !this._s.side?.ownerCollapsed?.[fold], label = ownerLabel(key);
    return html`<div class="br owner ${open ? 'open' : ''}"><div class="group owner ${editing ? 'editing' : ''}" data-row data-d="0" data-owner=${key} role="treeitem" aria-level="1" aria-expanded=${open ? 'true' : 'false'}
        title=${`${TITLE[sec].toLowerCase()} of ${key === 'mine' ? 'yours' : key === 'workspace' ? 'the workspace' : `the organisation ${label}`}`}
        @click=${() => { if (!this._filtering) this._a.toggleOwnerSec?.(fold); }} @dragover=${dnd.over ?? nothing} @drop=${dnd.drop ?? nothing}>
        <i></i><span class="nm">${label}</span><i class="run"></i>${extra}</div>
      ${open ? body(1) : nothing}</div>`;
  }

  // ---- Tiles ----
  _tilesSection() {
    const all = this._tiles, hit = all.filter((c) => this._tileMatches(c)), top = this._ctx('top'), s = this._s;
    if (this._sec('tiles').az) {
      const names = this._names(all);
      return this._section('tiles', hit.length || !this._filtering ? byName(hit, (c) => names.get(c.path)).map((c) => this._tileRow(c, { name: names.get(c.path), owner: true })) : nothing, { flat: true });
    }
    const secs = folderSections(top.folders, this._groups), groups = this._tileGroups(all), single = groups.length <= 1;
    const folders = this._childFolders(null, top).filter((f) => this._folderShown(f, top, 'tiles', null, secs));
    const shown = groups.map((g) => {
      const scope = scopeOf(g.key), ctx = scope ? this._ctx(scope) : null, editing = !!ctx?.draft, names = this._names(g.comps), paths = new Set(g.comps.map((c) => c.path));
      const filed = new Set(ctx ? ctx.folders.flatMap((f) => f.items ?? []) : []);
      const rows = byName(g.comps.filter((c) => !filed.has(c.path) && this._tileMatches(c)), (c) => names.get(c.path));
      const kids = ctx ? this._childFolders(null, ctx).filter((f) => this._folderShown(f, ctx, 'tiles', paths, null)) : [];
      if (this._filtering && !rows.length && !kids.length) return nothing;
      const pen = ctx?.curator && !editing ? html`<button class="ib more pen" tabindex="-1" title="curate this group's shared folders (everyone here sees them)" aria-label="curate the shared folders"
        @click=${(e) => { e.stopPropagation(); this._a.enterFolderEdit?.(scope); }}><bx-icon name="pencil"></bx-icon></button>` : nothing;
      return this._group('tiles', g.key, (d) => html`${editing ? this._editBar(ctx) : nothing}
        ${kids.map((f) => this._folderRow(f, d, ctx, 'tiles', paths, null))}${rows.map((c) => this._tileRow(c, { name: names.get(c.path), d, ctxKey: scope }))}`, single, pen,
      { editing, over: (e) => { if (ctx?.canEdit && e.dataTransfer.types.includes('application/bx-comp')) e.preventDefault(); },
        drop: (e) => { // dropped on the group while curating → unfile from this scope
          const path = e.dataTransfer.getData('application/bx-comp');
          if (ctx?.canEdit && path) { e.preventDefault(); e.stopPropagation(); this._a.fileInto?.('', path, ctx); } } });
    }).filter((x) => x !== nothing);
    if (!folders.length && !shown.length) return this._section('tiles', this._filtering ? nothing : html`<div class="empty">No tiles yet. A tile is a folder with an index.html.</div>`);
    const off = !this._filtering && s.hiddenCount && s.showHidden ? html`<div class="empty">Switched-off tiles are shown too, dimmed.</div>` : nothing;
    return this._section('tiles', html`${folders.map((f) => this._folderRow(f, 0, top, 'tiles', null, secs))}${shown}${off}`);
  }

  // While curating a shared folder set: add folders, then publish or discard.
  _editBar(ctx) {
    const d = ctx.draft, set = ctx.set;
    const newer = set && (set.rev ?? 0) > d.baseRev;
    return html`
      <div class="secbar">
        <div class="l"><bx-icon name="pencil"></bx-icon>Editing shared folders${d.dirty ? ' (unsaved)' : ''}</div>
        ${newer ? html`<div class="newer"><bx-icon name="warning" label="Warning"></bx-icon><span>rev ${set.rev} saved by ${this._whoLabel(set.updatedBy)} ${ago(set.updatedAt)} —
          <a @click=${() => { if (!d.dirty || confirm('Drop your draft and take the newer folders?')) this._a.dropFolderDraft?.(ctx.key); }}>reload theirs</a></span></div>` : nothing}
        <div class="r">
          <button class="mini" title="new shared folder" @click=${() => this._a.addFolder?.(ctx)}><bx-icon name="plus"></bx-icon>Folder</button>
          <span style="flex:1"></span>
          <button class="mini" @click=${() => this._a.discardFolderDraft?.(ctx.key)}>Discard</button>
          <button class="mini go" ?disabled=${!d.dirty} title="publish these folders to everyone in this group"
            @click=${() => this._a.saveFolderDraft?.(ctx.key)}>Save for everyone</button>
        </div>
      </div>`;
  }

  // A tile. ctxKey names the folder context a drop on this row acts in. A
  // partitioned tile's marker sits at the row's right end, before ⋯ (PD-53).
  // A tile with decisions waiting on it carries a key flag (D195): opening
  // it shows them on its window. Its path stays in the tooltip.
  _tileRow(c, { name, d = 0, folderId = null, ctxKey = null, owner = false }) {
    const st = this._statusOf(c.path), pq = this._s.prompts?.get(c.path), bp = this._s.buildOf?.(c.path) ?? ''; // D195, D196
    const meta = this._s.metaOf?.(c.path), icon = iconOf(c, meta, hasIcon);
    const title = (name !== c.path && name !== base(c.path) ? `${name} — ` : '') // (a name that isn't the path's: the row's words, whole)
      + (st ? `${c.path} — ${st.level}${st.message ? ': ' + st.message : ''}`
        : (c.manifestError ? `${c.path} — manifest error: ${c.manifestError}` : c.path)) + (pq?.n ? ` — ${promptWords(pq)}` : '');
    const menu = (e, anchor) => this._a.tileMenu?.(e, c.path, anchor);
    return html`
      <div class="item ${this._isOpen(c.path) ? 'open' : ''} ${this._isActive(c.path) ? 'active' : ''} ${this._dropBefore === c.path ? 'dropinto' : ''} ${st ? 'st-' + st.level : ''} ${unlisted(c) ? 'hid' : ''}"
           data-path=${c.path} data-row data-d=${d} role="treeitem" aria-level=${d + 1} aria-selected=${this._isActive(c.path) ? 'true' : 'false'} draggable=${this._s.phone ? 'false' : 'true'} title=${title}
           @pointerenter=${(e) => { e.currentTarget._menu = menu; wantDeployState(c.path, c); }} @focus=${(e) => { e.currentTarget._menu = menu; }}
           @pointerdown=${(e) => { wantDeployState(c.path, c); this._rowStart(e, menu); }}
           @pointermove=${(e) => this._press.move(e)}
           @pointerup=${() => this._press.cancel()} @pointercancel=${() => this._press.cancel()} @pointerleave=${() => this._press.cancel()}
           @dragstart=${(e) => { e.dataTransfer.setData('application/bx-comp', c.path);
             e.dataTransfer.setData('text/plain', c.path); e.dataTransfer.effectAllowed = 'move'; }}
           @dragover=${(e) => { if (e.dataTransfer.types.includes('application/bx-comp')) {
             e.preventDefault(); e.stopPropagation(); this._dropBefore = c.path; } }}
           @dragleave=${() => { if (this._dropBefore === c.path) this._dropBefore = null; }}
           @drop=${(e) => this._dropOnItem(e, c.path, folderId, ctxKey)}
           @click=${(e) => (unlisted(c) ? menu(e) : this._a.toggle?.(c.path))}>
        <span class="ic tic">${tileIcon(c.path, 16, icon ? html`<bx-icon name=${icon}></bx-icon>` : APP_ICON)}</span>
        <span class="nm">${name}</span>
        ${owner ? this._owner(ownerKeyOf(c, this._s.myId)) : nothing}
        ${meta?.badge ? html`<span class="tbadge">${meta.badge}</span>` : nothing}
        ${pq?.n ? html`<bx-icon class="pq" name="key" data-prompts=${pq.n} label=${promptWords(pq)}></bx-icon>` : nothing}
        ${bp ? html`<bx-icon class="bld" name="wait" data-build=${bp} label=${bp === 'starting' ? 'its backend is starting' : 'its backend is being built'}></bx-icon>` : nothing}
        ${prBadge(this._s.prs?.[c.path])}
        ${st ? statusIcon(st.level) : nothing}
        ${c.manifestError ? html`<bx-icon class="err" name="warning" label="manifest error"></bx-icon>` : nothing}
        ${unlisted(c) ? html`<span class="hidb">${c.state}</span>` : nothing}
        ${partitionMark(c)}
        ${this._more(menu, c.path, 'tile menu')}
      </div>`;
  }

  // A folder — may hold child folders and rows; the person's own hold any
  // section's (each section shows its own items). Recursive; `d` is its
  // depth; `ctx` says whose folder list this is and whether it may change;
  // `group` (shared trees) bounds the rows to that owner's readable tiles.
  _folderRow(f, d, ctx, sec, group, secs) {
    const open = this._isFolderOpen(f, ctx), rows = this._folderRows(f, sec, group);
    const children = d > 32 ? [] : this._childFolders(f.id, ctx).filter((c) => this._folderShown(c, ctx, sec, group, secs));
    const paths = sec === 'tiles' ? rows.map((r) => r.item) : rows.flatMap((r) => (r.g ? r.g.tabs.map((t) => t.s) : [r.s])).flatMap((x) => (x.tiles ?? []).map((t) => t.path));
    const fst = !open ? worstStatus(this._s.status, paths) : null;
    const fpq = !open && sec === 'tiles' ? this._flagged(f, ctx) : 0; // its tiles' and its folders' tiles' waiting decisions (D195)
    const ro = ctx.shared && !ctx.canEdit, names = sec === 'tiles' ? this._names(rows.map((r) => r.c)) : null;
    const menu = ctx.canEdit ? (e, anchor) => this._a.folderMenu?.(e, f, ctx, sec, anchor) : null;
    return html`<div class="br ${open ? 'open' : ''}">
      <div class="group folder ${this._dropFolder === f.id ? 'dropping' : ''} ${fst ? 'st-' + fst : ''} ${ro ? 'ro' : ''}" draggable=${ctx.canEdit && !this._s.phone ? 'true' : 'false'}
           data-folder=${f.id} data-row data-d=${d} role="treeitem" aria-level=${d + 1} aria-expanded=${open ? 'true' : 'false'}
           title=${ro ? `${f.name}: a shared folder, curated by its admins` : `${f.name}: drop a row or another folder in`}
           @click=${() => { if (!this._filtering) this._a.toggleFolder?.(f, ctx, open); }}
           @pointerenter=${(e) => { e.currentTarget._menu = menu; }} @focus=${(e) => { e.currentTarget._menu = menu; }}
           @pointerdown=${(e) => { if (menu) this._rowStart(e, menu); }} @pointermove=${(e) => this._press.move(e)}
           @pointerup=${() => this._press.cancel()} @pointercancel=${() => this._press.cancel()} @pointerleave=${() => this._press.cancel()}
           @dragstart=${(e) => { if (!ctx.canEdit) { e.preventDefault(); return; }
             e.dataTransfer.setData('application/bx-folder', f.id); e.dataTransfer.setData('application/bx-folder-ctx', ctx.key);
             e.dataTransfer.effectAllowed = 'move'; e.stopPropagation(); }}
           @dragover=${(e) => { if (e.dataTransfer.types.includes(VIEW)) return; e.preventDefault(); this._dropFolder = ctx.canEdit ? f.id : null; }}
           @dragleave=${() => { if (this._dropFolder === f.id) this._dropFolder = null; }}
           @drop=${(e) => { if (e.dataTransfer.types.includes(VIEW)) return; this._dropFolder = null; this._a.dropOnFolder?.(e, f, ctx); }}>
        <i></i>${f.icon ? html`<span class="ic emo" data-bx-content>${iconText(f.icon)}</span>` : nothing}<span class="nm">${f.name}</span><i class="run"></i>
        ${fst ? statusIcon(fst) : nothing}
        ${fpq ? html`<span class="pqn" data-prompts=${fpq} title=${`${fpq} ${fpq === 1 ? 'tile has' : 'tiles have'} decisions waiting for you — open the folder`}><bx-icon name="key"></bx-icon>${fpq}</span>` : nothing}
        ${menu ? this._more(menu, f.name) : nothing}
      </div>
      ${open ? html`
        ${children.map((c) => this._folderRow(c, d + 1, ctx, sec, group, secs))}
        ${rows.map((r) => (r.g ? this._tabGroup(r.g, { d: d + 1, sec, folderId: f.id }) : r.c ? this._tileRow(r.c, { name: names.get(r.item), d: d + 1, folderId: f.id, ctxKey: ctx.key })
          : this._screenRow(r.s, { d: d + 1, folderId: f.id, mobile: sec === 'mobile' })))}` : nothing}</div>`;
  }

  // ---- Screens, and Mobile screens ----
  // Every screen is here whether or not it is a tab; one in a folder of the
  // person's own is listed there (an organisation's also under its
  // organisation: a reference is no move).
  _screensSection(key) {
    const s = this._s, mobile = key === 'mobile', own = mobile ? s.mobile?.mine ?? [] : s.screens ?? [], org = mobile ? s.mobile?.org ?? [] : s.orgScreens ?? [];
    const all = [...own.map((x) => ({ s: x, org: '' })), ...org.map((x) => ({ s: x, org: x.org }))], hit = all.filter((x) => matches(this._q, x.s.name, x.org));
    if (this._sec(key).az) return this._section(key, hit.length || !this._filtering ? byName(hit, (x) => x.s.name).map((x) => this._screenRow(x.s, { mobile, owner: true })) : nothing, { flat: true });
    const top = this._ctx('top'), tabs = this._groups, secs = folderSections(top.folders, tabs);
    const folders = this._childFolders(null, top).filter((f) => this._folderShown(f, top, key, null, secs));
    const held = new Set(top.folders.flatMap((f) => f.items ?? [])), loose = [...tabs].filter(([it, g]) => !held.has(it) && this._groupTabs(g, key).length).map(([, g]) => g);
    const filed = new Set([...top.folders.flatMap((f) => itemsFor(f, key)).filter((it) => !it.startsWith('#orgscreen:')).map(screenIdOf), ...[...tabs.values()].flatMap((g) => g.tabs.map((t) => t.id))]);
    const groups = screenGroups(own, org.filter((x) => !mobile || !filed.has(x.id)), filed, (s.who?.orgs ?? []).map((o) => o.id))
      .map((g) => ({ ...g, items: g.items.filter((x) => matches(this._q, x.s.name, x.org)) })).filter((g) => g.items.length);
    const single = groups.length <= 1 && groups[0]?.key === 'mine';
    const rows = html`${folders.map((f) => this._folderRow(f, 0, top, key, null, secs))}${loose.map((g) => this._tabGroup(g, { sec: key }))}
      ${groups.map((g) => this._group(key, g.key, (d) => g.items.map((x) => this._screenRow(x.s, { d, mobile })), single))}`;
    if (!folders.length && !groups.length && !loose.length) {
      return this._section(key, this._filtering ? nothing : html`<div class="empty">None yet. Your phone's screens are built here: + makes one.</div>`);
    }
    return this._section(key, rows);
  }
  // A tab group (D434): the bracket around its screens, as a folder's, its glyph before its name; its button brings back
  // the tabs of it that are closed. A screen dropped on it joins it, one let go beside it leaves.
  _tabGroup(g, { d = 0, sec, folderId = null }) {
    const open = this._filtering || !g.shut, item = GROUP + g.id, tabs = this._groupTabs(g, sec), here = this._dropFolder === item;
    const st = !open ? worstStatus(this._s.status, tabs.flatMap((t) => (t.s.tiles ?? []).map((x) => x.path))) : null;
    const menu = (e, anchor) => this._a.groupMenu?.(e, g.id, anchor, folderId ? () => this._a.fileInto?.('', item, this._ctx('top')) : null);
    const joins = (e) => e.dataTransfer.types.includes('application/bx-screen');
    return html`<div class="br ${open ? 'open' : ''}">
      <div class="group tabgroup ${here ? 'dropping' : ''} ${st ? 'st-' + st : ''}" draggable=${this._s.phone ? 'false' : 'true'}
           data-tabgroup=${g.id} data-row data-d=${d} role="treeitem" aria-level=${d + 1} aria-expanded=${open ? 'true' : 'false'} title=${`${g.name}: a tab group${this._s.phone ? '' : '; drag it to the tabs, or a screen into it'}`}
           @click=${() => { if (!this._filtering) this._a.foldGroup?.(g.id, open); }}
           @pointerenter=${(e) => { e.currentTarget._menu = menu; }} @focus=${(e) => { e.currentTarget._menu = menu; }}
           @pointerdown=${(e) => this._rowStart(e, menu)} @pointermove=${(e) => this._press.move(e)}
           @pointerup=${() => this._press.cancel()} @pointercancel=${() => this._press.cancel()} @pointerleave=${() => this._press.cancel()}
           @dragstart=${(e) => { e.dataTransfer.setData('application/bx-tabgroup', g.id); e.dataTransfer.effectAllowed = 'move'; e.stopPropagation(); this._a.dragStart?.({ group: g.id, name: g.name }); }}
           @dragover=${(e) => { if (joins(e)) { e.preventDefault(); e.stopPropagation(); this._dropFolder = item; } }}
           @dragleave=${() => { if (here) this._dropFolder = null; }}
           @drop=${(e) => { this._dropFolder = null; if (joins(e)) this._dropOnItem(e, '', null, { group: g.id }); }}>
        <i></i><span class="ic"><bx-icon name=${GROUP_ICON}></bx-icon></span>${g.icon ? html`<span class="ic emo" data-bx-content>${iconText(g.icon)}</span>` : nothing}<span class="nm">${g.name}</span><i class="run"></i>
        ${st ? statusIcon(st) : nothing}
        ${g.closed ? html`<button class="ib more all" tabindex="-1" title="open all its tabs" aria-label=${`open all the tabs of ${g.name}`} @pointerdown=${(e) => e.stopPropagation()}
          @click=${(e) => { e.stopPropagation(); this._a.openGroup?.(g.id); }}><bx-icon name="window"></bx-icon></button>` : nothing}
        ${this._more(menu, g.name)}
      </div>
      ${open ? tabs.map((t) => this._screenRow(t.s, { d: d + 1, group: g.id, mobile: sec === 'mobile' })) : nothing}</div>`;
  }
  // A screen: its emoji, else its layout's glyph (a phone for a mobile one). Open as a tab: strong; the one shown: selected.
  // folderId, group: the folder or the tab group it stands in here.
  _screenRow(sc, { d = 0, folderId = null, group = '', mobile = false, owner = false }) {
    const s = this._s, org = sc.org ?? '', m = s.mobile, emoji = screenIcon(sc), mode = screenMode(sc);
    const shown = mobile ? m?.open === sc.id : !m?.open && s.active === sc.id;
    const open = mobile ? !!m?.tabs?.has(sc.id) : org ? !s.hiddenOrg?.[sc.id] : !sc.parked;
    const dirty = mobile ? m?.dirty?.has(sc.id) : !!(org && s.orgDrafts?.[sc.id]?.dirty), st = worstStatus(s.status, (sc.tiles ?? []).map((t) => t.path));
    const item = (mobile ? '#mobile:' : org ? '#orgscreen:' : '#screen:') + sc.id;
    const menu = (e, anchor) => this._a.screenMenu?.(e, sc, { mobile, folderId, item, anchor });
    const go = () => (mobile ? this._a.openMobile?.(sc.id) : org ? this._a.openOrgScreen?.(sc.id) : this._a.openScreen?.(sc.id));
    return html`
      <div class="item screen ${mobile ? 'mobile' : ''} ${org ? 'org' : ''} ${shown ? 'on' : ''} ${open ? 'open' : ''} ${st ? 'st-' + st : ''} ${this._dropBefore === item ? 'dropinto' : ''}" data-row data-d=${d} role="treeitem" aria-level=${d + 1} aria-selected=${shown ? 'true' : 'false'}
           data-mobile=${mobile ? sc.id : nothing} data-screen=${mobile ? nothing : sc.id} draggable=${s.phone ? 'false' : 'true'}
           title=${`${sc.name}${org ? `, shared by ${org}` : ''}: ${mobile ? 'a mobile screen' : `a ${MODE_INFO[mode].label.toLowerCase()} screen`}${open ? ', open as a tab' : ''}`}
           @pointerenter=${(e) => { e.currentTarget._menu = menu; }} @focus=${(e) => { e.currentTarget._menu = menu; }}
           @pointerdown=${(e) => this._rowStart(e, menu)} @pointermove=${(e) => this._press.move(e)}
           @pointerup=${() => this._press.cancel()} @pointercancel=${() => this._press.cancel()} @pointerleave=${() => this._press.cancel()}
           @dragstart=${(e) => { e.dataTransfer.setData('application/bx-screen', sc.id);
             if (mobile) e.dataTransfer.setData('application/bx-mobile', sc.id); else if (org) e.dataTransfer.setData('application/bx-orgscreen', sc.id);
             if (group) e.dataTransfer.setData('application/bx-in-group', group);
             e.dataTransfer.effectAllowed = 'move'; e.stopPropagation(); this._a.dragStart?.({ tab: sc.id, name: sc.name }); }}
           @dragover=${(e) => { if ((folderId || group) && e.dataTransfer.types.includes('application/bx-screen')) { e.preventDefault(); e.stopPropagation(); this._dropBefore = item; } }}
           @dragleave=${() => { if (this._dropBefore === item) this._dropBefore = null; }}
           @drop=${(e) => { if (folderId || group) this._dropOnItem(e, item, folderId, group ? { group } : 'top'); }}
           @click=${go}>
        <span class="ic">${emoji ? html`<span class="emo" data-bx-content>${iconText(emoji)}</span>` : html`<bx-icon name=${mobile ? 'device' : MODE_INFO[mode].icon}></bx-icon>`}</span>
        <span class="nm">${sc.name}</span>
        ${dirty ? html`<bx-icon class="dirty" name="pencil" label="unsaved draft"></bx-icon>` : nothing}
        ${st === 'warn' || st === 'error' ? statusIcon(st) : nothing}
        ${org && !sc.canEdit ? html`<bx-icon class="ro" name="lock" label="read-only for you"></bx-icon>` : nothing}
        ${owner || ((folderId || group) && org) ? this._owner(org ? `org:${org}` : 'mine') : nothing}
        ${this._more(menu, sc.name)}
      </div>`;
  }

  // ---- System (admin-only; the shell polls /status every 5s) ----
  _bar(label, frac, detail) {
    const pct = frac == null ? null : Math.max(0, Math.min(1, frac));
    return html`
      <div class="sysrow" title=${detail ?? ''}>
        <span class="l">${label}</span>
        <span class="v">${detail ?? (pct == null ? '—' : Math.round(pct * 100) + '%')}</span>
      </div>
      <div class="sysbar"><div class="fill" style="width:${(pct ?? 0) * 100}%"></div></div>`;
  }
  _systemSection() {
    const s = this._s.sys;
    if (!s) return nothing;
    const open = !this._sec('sys').closed, gb = (b) => (b / 1073741824).toFixed(b > 100 * 1073741824 ? 0 : 1);
    const pct = (f) => (f == null ? '—' : `${Math.round(f * 100)}%`), sealed = s.vault && s.vault !== 'unsealed';
    const dirty = s.version?.endsWith('-dirty');
    return html`<section class="sec sys ${open ? 'open' : ''}" data-sec="sys">
      <div class="sech"><button class="sect" aria-expanded=${open ? 'true' : 'false'} @click=${() => this._setSec('sys', { closed: open })}
          title=${`cpu ${pct(s.cpu)}, memory ${pct(s.mem)}, vault ${s.vault ?? 'unknown'}: ${open ? 'fold' : 'unfold'}`}>
        <span class="tri">${caret(open)}</span><bx-icon class="vi" name=${ICON.sys}></bx-icon><span class="st">System</span></button>
        ${open ? nothing : html`<span class="sum ${sealed ? 'must' : ''}">${sealed ? html`<span class="bad">vault ${s.vault}</span>` : html`<i></i><span>cpu ${pct(s.cpu)}</span><span>mem ${pct(s.mem)}</span>`}</span>`}</div>
      ${open ? html`<div class="sysfoot">
        ${this._bar('CPU', s.cpu)}
        ${this._bar('Memory', s.mem)}
        ${this._bar('Disk', s.disk, s.diskTotal ? `${gb(s.diskTotal - s.diskFree)} / ${gb(s.diskTotal)} GB` : null)}
        ${this._bar('Services', s.services ? s.running / s.services : 0, `${s.running} / ${s.services} running`)}
        <div class="sysrow"><span class="l">Components</span><span class="v">${s.components}</span></div>
        <div class="sysrow"><span class="l">Vault</span><span class="v ${s.vault === 'unsealed' ? 'ok' : s.vault ? 'bad' : ''}">${s.vault ?? '—'}</span></div>
        <div class="sysrow"><span class="l">HTTP</span>
          <span class="v facts"><span>${s.reqRate.toFixed(s.reqRate < 10 ? 1 : 0)} req/s</span> <span>${s.mbRate.toFixed(2)} MB/s</span></span></div>
        ${s.version ? html`<div class="sysrow" title=${`the running xbind daemon's build commit: ${s.version}`}><span class="l">xbind</span><span class="v ${dirty ? 'dirty' : ''}">${s.version}</span></div>` : nothing}
      </div>` : nothing}
    </section>`;
  }

  render() {
    const s = this._s, a = this._a, v = views(s.side), draw = { tiles: () => this._tilesSection(), screens: () => this._screensSection('screens'), mobile: () => (s.mobile ? this._screensSection('mobile') : nothing) };
    const counts = { tiles: this._tiles.length, screens: (s.screens?.length ?? 0) + (s.orgScreens?.length ?? 0), mobile: (s.mobile?.mine.length ?? 0) + (s.mobile?.org.length ?? 0) };
    // the filter looks everywhere: every section with a match, one under the other
    const secs = (this._filtering ? ['tiles', 'screens', 'mobile'] : [v.tab, ...v.split]).map((k) => draw[k]());
    return html`
      <div class="root ${this._filtering ? 'find' : ''}" @contextmenu=${(e) => this._onContextMenu(e)}
           @dragover=${(e) => this._over(e)} @dragleave=${(e) => { if (this._out && !e.currentTarget.contains(e.relatedTarget)) this._out = ''; }}
           @drop=${(e) => this._dropOnSpace(e)}>
        ${this._switcher(counts)}
        <div class="side-search">
          <input class="side-q" placeholder="Filter" aria-label="filter tiles and screens" title="every tile and screen, by name or path" .value=${this._q}
                 @input=${(e) => { this._q = e.target.value; }} @keydown=${(e) => { if (e.key === 'Escape' && this._q) { e.preventDefault(); this._q = ''; } }}>
          ${this._q ? html`<button class="ib qx" title="clear" aria-label="clear the filter" @click=${() => { this._q = ''; }}><bx-icon name="xmark"></bx-icon></button>` : this._tools(v.tab)}
          ${s.phone ? nothing : html`<button class="ib" title="collapse sidebar" aria-label="collapse the sidebar" @click=${() => a.saveSide?.({ collapsed: true })}><bx-icon name="chevron-left"></bx-icon></button>`}
        </div>
        ${secs}
        ${this._filtering && secs.every((x) => x === nothing) ? html`<div class="empty">No matches for “${this._q.trim()}”</div>` : nothing}
        ${this._filtering ? html`<div class="gap"></div>` : nothing}
        ${s.orgButton ? html`
          <button class="orgbtn" title="your organisations: memberships, owned tiles, sharing, approvals${s.pendingN ? ` — ${s.pendingN} pending` : ''}"
            @click=${() => a.openOrganisations?.()}>
            <bx-icon name="org"></bx-icon><span class="nm">Organisations</span>${s.pendingN ? html`<span class="n">${s.pendingN}</span>` : nothing}
          </button>` : nothing}
        ${this._systemSection()}
      </div>`;
  }
}

customElements.define('bx-side', BxSide);
