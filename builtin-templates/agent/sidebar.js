// sidebar.js — how the conversation list draws (lit, keyed by id): the views
// switch (Mine · Shared · Archived), in Mine the seams' sections (ui.listTop:
// web-ext.js listTop — projects.js's your active projects, D209), Pinned, then date groups
// (model/conv-groups.js), newest activity first — or, in Shared, what you
// shared and what was shared with you; a shared row says how (chips); search
// results with the matching line; a row menu (right-click or ⋯) to rename,
// pin, share, archive, delete or leave; "more" at the bottom as you scroll.
// The list's state is model/conv-list.js; which glyphs and menu items a row
// gets is model/rules.js; the row actions are model/actions.js.
import { html, nothing, repeat } from '/vendor/lit-all.min.js';
import { groupRows } from './model/conv-groups.js';
import { rowGlyph, unfinishedWords, rowShared, rowMenu } from './model/rules.js';
import { sharing } from './model/partition.js'; // the Shared view (in a person's partition: the shared space's)
import * as actions from './model/actions.js';
import { hostedRowChip } from './hosted-ui.js'; // a non-secure conversation's warning chip
import { kindOf } from './model/harness-start.js';
import { kidsWords } from './model/harness-child.js';
import { traceReady, openDebug } from './debug-open.js'; // Diagnose context (D355): the conversation's debugger window
import { openMenu, SEP } from './menu.js';

/**
 * @param list  ConvList (conv-list.js)
 * @param ui    {sel, renaming, select(id), openMenu(id, at),
 *               act(action, row), rename(id, title), cancelRename(), more(),
 *               view(scope, archived), listTop?() → the seams' sections atop Mine}
 */
export function sidebarTpl(list, ui) {
  const results = list.results;
  const shared = list.scope === 'shared' && !list.archived;
  const mine = list.scope === 'mine' && !list.archived;
  const byMe = (r) => (rowShared(r) || {}).byMe;
  const body = results
    ? (results.length ? rowsTpl(results, ui, true) : html`<div class="empty">Nothing found</div>`)
    : html`
      ${mine && ui.listTop ? ui.listTop() || nothing : nothing}
      ${list.pinned.length ? html`<div class="grp">Pinned</div>${rowsTpl(list.pinned, ui)}` : nothing}
      ${shared
        ? [['Shared by you', list.items.filter(byMe)], ['Shared with you', list.items.filter((r) => !byMe(r))]]
          .filter(([, rows]) => rows.length).map(([label, rows]) => html`<div class="grp">${label}</div>${rowsTpl(rows, ui)}`)
        : groupRows(list.items).map((g) => html`<div class="grp">${g.label}</div>${rowsTpl(g.rows, ui)}`)}
      ${!list.pinned.length && !list.items.length && !list.loading
        ? html`<div class="empty">${list.archived ? 'Nothing archived' : shared ? 'Nothing shared yet' : 'No conversations yet'}</div>` : nothing}
      ${list.next ? html`<button class="more btn ghost btnsm" @click=${() => ui.more()}>${list.loading ? 'Loading…' : 'More'}</button>` : nothing}`;
  return body;
}

function rowsTpl(rows, ui, withMatch = false) {
  return repeat(rows, (r) => r.id, (r) => rowTpl(r, ui, withMatch));
}

function rowTpl(r, ui, withMatch) {
  const g = rowGlyph(r);
  // the row's state (D184): a glyph with its word in the title, the live square while it works
  const glyph = g === 'ask' ? html`<span class="gl ask" data-tip="Waiting for you"><bx-icon name="question" label="waiting for you"></bx-icon></span>`
    : g === 'error' ? html`<span class="gl err" data-tip="Failed"><bx-icon name="error" label="failed"></bx-icon></span>`
    : g === 'spin' ? html`<span class="spin" role="img" aria-label="working" data-tip="Working"></span>`
    : g === 'unfinished' ? html`<span class="gl unf" data-tip=${unfinishedWords(r)}><bx-icon name="pause" label=${unfinishedWords(r)}></bx-icon></span>` : nothing;
  const shared = rowShared(r);
  const kind = kindOf(r); // a coding agent answers it (D147): its monogram
  const kids = kidsWords(r); // coding agents at work below it (D147 §4.3.8)
  if (ui.renaming === r.id) {
    return html`<div class="run on" data-id=${r.id}>
      <input class="ren" aria-label="Title" .value=${r.title || ''} @keydown=${(e) => {
        if (e.key === 'Enter') ui.rename(r.id, e.target.value);
        if (e.key === 'Escape') ui.cancelRename();
      }} @blur=${(e) => ui.rename(r.id, e.target.value)}>
    </div>`;
  }
  return html`<div class="run ${r.id === ui.sel ? 'on' : ''} ${r.unread ? 'unread' : ''}" data-id=${r.id}
      @click=${() => ui.select(r.id)} @contextmenu=${(e) => { e.preventDefault(); ui.openMenu(r.id, e); }}>
    ${kind ? html`<span class="kind" data-kind=${kind.provider} data-tip=${kind.title}>${kind.mono}</span>` : nothing}
    <div class="t" data-tip=${r.title || 'run ' + r.id}>${r.title || 'run ' + r.id}</div>
    ${hostedRowChip(r)}
    ${kids ? html`<span class="kids" data-tip=${kids.title}><bx-icon name=${kids.icon}></bx-icon>${kids.text}</span>` : nothing}
    ${glyph}
    <button class="rmenu" aria-label="More" aria-haspopup="menu" @click=${(e) => { e.stopPropagation(); ui.openMenu(r.id, e.currentTarget); }}><bx-icon name="ellipsis"></bx-icon></button>
    ${shared ? html`<div class="chips" data-tip=${shared.title}>${shared.chips.map((c) => html`<span class="chip ${c.kind}">${c.label}</span>`)}</div>` : nothing}
    ${withMatch && r.match ? html`<div class="snip">${r.match.snippet}</div>` : nothing}
  </div>`;
}

// a row's actions (model/rules.js rowMenu) as the page's menu draws them (menu.js): in groups, what ends it apart
const ICONS = { rename: 'pencil', pin: 'pin', share: 'people', archive: 'archive', unfinished: 'check', diagnose: 'chart', delete: 'trash', leave: 'xmark' };
function menuItems(r, act) {
  const items = rowMenu(r, { publish: true, trace: traceReady() });
  const one = (i) => ({ label: i.label, icon: ICONS[i.action], action: i.action, tip: i.title, danger: i.cls === 'rm', run: () => act(i.action, r) });
  const group = (...as) => items.filter((i) => as.includes(i.action)).map(one);
  return [...group('rename', 'pin', 'share', 'archive', 'unfinished'), SEP, ...group('diagnose'), SEP, ...group('delete', 'leave')];
}

// viewsTpl is the list's views switch, above it: your conversations, the
// shared ones (both ways), your archive — the one you're in stays marked.
export function viewsTpl(list, ui) {
  const at = (scope, archived) => list.scope === scope && list.archived === archived && !list.results;
  const seg = (label, scope, archived) => html`<button class=${'seg' + (at(scope, archived) ? ' on' : '')}
      aria-pressed=${at(scope, archived) ? 'true' : 'false'} @click=${() => ui.view(scope, archived)}>${label}</button>`;
  return html`${seg('Mine', 'mine', false)}${sharing() ? seg('Shared', 'shared', false) : nothing}${seg('Archived', 'mine', true)}`;
}

// makeSideUI is the list's behaviour: selection, the row menu, inline rename
// and the row actions (confirmed here, done by model/actions.js). d: {convs,
// api, selectRun, goHome, paint, current, search() → the search input,
// share(row), me() → GET /me, listTop?() → the seams' sections atop Mine}.
export function makeSideUI(d) {
  let renaming = null;
  const ui = {
    get sel() { const c = d.current(); return c ? (c.run.rootId || c.run.id) : null; },
    get renaming() { return renaming; },
    select: (id) => d.selectRun(id),
    openMenu: (id, at) => {
      const r = d.convs.find(id) || (d.convs.results || []).find((x) => x.id === id);
      if (r) openMenu(at, menuItems(r, ui.act), { label: r.title || 'Conversation' });
    },
    cancelRename: () => { renaming = null; d.paint(); },
    rename: async (id, title) => {
      if (renaming !== id) return;
      renaming = null;
      await actions.rename(d.convs, id, title).catch((e) => alert(e.message));
      d.paint();
    },
    more: () => d.convs.more(),
    listTop: () => (d.listTop ? d.listTop() : null),
    view: (scope, archived) => { d.search().value = ''; d.convs.view(scope, archived); },
    act: async (action, r) => {
      try {
        if (action === 'rename') { renaming = r.id; d.paint(); document.querySelector('#runs .ren')?.focus(); return; }
        if (action === 'pin') await actions.pin(d.convs, r);
        if (action === 'archive') await actions.archive(d.convs, r);
        if (action === 'unfinished') await actions.dismissUnfinished(r.id);
        if (action === 'share') d.share(r);
        if (action === 'diagnose') openDebug({ run: r.id, title: r.title || '' });
        if (action === 'leave' && confirm(`Leave "${r.title}"?`)) {
          await actions.leave(d.convs, r, d.me().user);
          if (ui.sel === r.id) d.goHome();
        }
        if (action === 'delete' && confirm(`Delete "${r.title}" and its history?`)) {
          await actions.deleteRun(r.id);
          if (ui.sel === r.id) d.goHome();
        }
      } catch (e) { alert(e.message); }
    },
  };
  return ui;
}

