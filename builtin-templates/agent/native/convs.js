// native/convs.js — the conversation list, the root of the native view's
// stack (D190; native/nav.js), and the small sheets it opens: new chat with
// options, rename. The list is the model's ConvList (model/conv-list.js:
// paging, search, kept current by the stream); its groups are
// model/conv-groups.js; which glyphs and actions a row gets is
// model/rules.js — the web's sidebar.js draws the same. What needs you
// (GET /needs, model/home.js needWords) heads it; in Mine, above Pinned, the
// seams' sections (ext.drawer: native/projects.js's your active projects,
// D209); New chat and the main menu (native/home.js) are in its bar. A row
// pushes its conversation.
import { html, repeat, nothing } from '/vendor/xb-native.js';
import { ui, ctx, guard } from './ui.js';
import { groupRows } from '../model/conv-groups.js';
import { rowGlyph, rowShared, rowMenu } from '../model/rules.js';
import { sharing, appNotices } from '../model/partition.js';
import { needWords } from '../model/home.js';
import { mainMenu } from './home.js';
import { classSectionTpl } from './classes.js';
import { kindOf } from '../model/harness-start.js';
import { kidsWords } from '../model/harness-child.js';
import { newChat, rev2, compact } from './nav.js';
import { publishes } from '../model/homes.js';
import { openPublish, newShareTpl, newShareBody } from './homes.js'; // a person's partition (two homes)
import { nativeTraceReady, openTrace } from './debug.js'; // Diagnose context (D355): the row's item, the debug page's screen

const GLYPH = { ask: ['waiting for you', 'accent'], error: ['failed', 'danger'], spin: ['working', 'muted'], unfinished: ['not finished', 'warn'] };
// the Shared view — in a person's partition, the shared space's (model/partition.js, model/homes.js)
const SCOPES = [{ value: 'mine', label: 'Mine' }, { value: 'shared', label: 'Shared' }, { value: 'archived', label: 'Archived' }]
  .filter((s) => s.value !== 'shared' || sharing());
const EMPTY_SHARED = 'nothing shared yet — share a conversation from its menu, and whatever others share with you shows here too';
const NEED_ICON = { failed: 'warning', approval: 'shield', login: 'key', unfinished: 'pause', action: 'shield' };
const needKey = (n) => `${n.reason}:${n.run.id}:${n.subRun || ''}`;
// uniq: an item once (GET /needs may name a run's park twice: its own and its root's)
const uniq = (list) => { const seen = new Set(); return list.filter((n) => !seen.has(needKey(n)) && seen.add(needKey(n))); };

// listScreen: the root — search (a pasted invite link joins), what needs you,
// the scope (mine, shared, archived), in Mine the seams' sections (Projects),
// pinned, then by date; pull to read again.
export function listScreen() {
  const app = ctx.app;
  const list = app.convs;
  const results = list.results;
  const scope = list.archived ? 'archived' : list.scope;
  const shared = scope === 'shared';
  const byMe = (r) => (rowShared(r) || {}).byMe;
  const extra = !results && scope === 'mine' ? ctx.ext.drawer(() => {}) : null; // the seams' sections, atop Mine (native/ext.js)
  const notices = appNotices(app);
  const needs = uniq(app.needs || []);
  const r2 = rev2('screen'); // the refresh spinner until the list is read, Return searches at once (D189)
  // a phone's bar: the title alone (beside the app's own buttons the tagline
  // pushed it out); the tagline heads the list instead
  const narrow = compact();
  return html`<screen title=${app.HOME.title} subtitle=${narrow ? nothing : app.HOME.tagline} style="scroll" search=${ui.q} @search=${search}
      @submit=${r2 ? submit : nothing} refreshable refreshing=${r2 ? ui.refreshing : nothing} @refresh=${refresh}>
    <toolbar>
      <button icon="pencil" @tap=${newChat}>New chat</button>
      <menu icon="ellipsis" label="More">${mainMenu()}</menu>
    </toolbar>
    <list style="inset" @more=${list.next && !results ? () => list.more().catch(() => {}) : nothing}>
      ${(ui.err && !ui.stack.length) || ui.note || app.halted || notices.length ? html`<section>
        ${ui.err && !ui.stack.length ? html`<notice tone="danger" text=${ui.err}/>` : nothing}
        ${ui.note ? html`<notice tone="ok" text=${ui.note}/>` : nothing}
        ${app.halted ? html`<notice tone="warn" title="Halted" text="Every run of this agent is stopped. Resume it from More."/>` : nothing}
        ${notices.map((n) => html`<notice tone=${n.kind === 'sandbox' ? 'warn' : 'info'} text=${n.text}/>`)}
      </section>` : nothing}
      ${!results && needs.length ? html`<section title="Needs you">${repeat(needs, needKey, (n) => html`
        <row title=${n.run.title || 'run ' + n.run.id} subtitle=${needWords(n)} icon=${NEED_ICON[n.reason] || 'question'}
          tone=${n.reason === 'failed' ? 'danger' : n.reason === 'unfinished' || n.reason === 'action' ? 'warn' : 'accent'} nav @tap=${() => app.select(n.subRun || n.run.id)}>
          ${n.reason === 'unfinished' ? html`<actions><button icon="check" @tap=${guard(async () => { await app.actions.dismissUnfinished(n.run.id); app.loadNeeds(); })}>Mark as finished</button></actions>` : nothing}
        </row>`)}</section>` : nothing}
      ${results ? nothing : html`<section title=${narrow ? app.HOME.tagline : nothing}><picker style="segmented" value=${scope} options=${SCOPES}
        @change=${(e) => { ui.q = ''; list.view(e.value === 'shared' ? 'shared' : 'mine', e.value === 'archived'); }}/></section>`}
      ${results
        ? (results.length ? html`<section title="Results">${rowsTpl(results, true)}</section>` : html`<empty icon="search" title="nothing found"/>`)
        : html`
          ${extra || nothing}
          ${list.pinned.length ? html`<section title="Pinned">${rowsTpl(list.pinned)}</section>` : nothing}
          ${shared
            ? [['Shared by you', list.items.filter(byMe)], ['Shared with you', list.items.filter((r) => !byMe(r))]]
              .filter(([, rows]) => rows.length).map(([label, rows]) => html`<section title=${label}>${rowsTpl(rows)}</section>`)
            : repeat(groupRows(list.items), (g) => g.label, (g) => html`<section title=${g.label}>${rowsTpl(g.rows)}</section>`)}
          ${!list.pinned.length && !list.items.length && !list.loading ? html`<empty icon="chat"
            title=${list.archived ? 'nothing archived' : shared ? EMPTY_SHARED : 'no conversations yet — start one with New chat'}/>` : nothing}
          ${list.next && list.loading ? html`<progress label="loading…"/>` : nothing}`}
    </list>
  </screen>`;
}

// refresh: the list and what needs you read again — with an app of rev 2
// its spinner stays until both are back.
async function refresh() {
  const app = ctx.app;
  ui.refreshing = true;
  ctx.paint();
  await Promise.allSettled([app.convs.load(), Promise.resolve(app.loadNeeds())]);
  ui.refreshing = false;
  ctx.paint();
}

// submit: Return in the search field — searched at once (rev 2).
function submit(e) {
  ui.q = e.value || '';
  clearTimeout(searchT);
  if (ui.q.includes('#join=')) return search(e);
  ctx.app.convs.search(ui.q).catch(() => {});
}

// search: the list's ?q= (debounced); a pasted invite link joins instead.
let searchT = null;
function search(e) {
  const app = ctx.app;
  ui.q = e.value || '';
  clearTimeout(searchT);
  if (ui.q.includes('#join=')) {
    const text = ui.q;
    ui.q = '';
    app.join(text);
    return;
  }
  searchT = setTimeout(() => app.convs.search(ui.q).catch(() => {}), 200);
}

function rowsTpl(rows, withMatch = false) {
  return repeat(rows, (r) => r.id, (r) => rowTpl(r, withMatch));
}

// A row: its glyph (? waiting, ! failed, working) as the badge, unread as the
// accent dot, how it is shared (the chips of rowShared) and a search hit's
// line under the title; its menu as swipe actions and a context menu. A tap
// pushes its conversation (the model's select: native/nav.js).
function rowTpl(r, withMatch) {
  const app = ctx.app;
  const g = GLYPH[rowGlyph(r)];
  const shared = rowShared(r);
  const kind = kindOf(r); // a coding agent answers it (D147): its name first
  const kids = kidsWords(r); // coding agents at work below it (D147 §4.3.8)
  const sub = [kind ? kind.name : '', kids ? kids.label : '',
    ...(withMatch && r.match ? [r.match.snippet] : [r.hosted ? 'not private' : '', // a non-secure conversation (native/hosted.js)
      shared ? shared.chips.map((c) => c.label).join(', ') : ''])].filter(Boolean).join(', '); // one text: its facts said with commas
  const sel = app.root === r.id;
  return html`<row title=${r.title || 'run ' + r.id} subtitle=${sub || nothing}
      badge=${g ? g[0] : nothing} tone=${g ? g[1] : r.unread ? 'accent' : nothing} ?selected=${sel}
      @tap=${() => app.select(r.id)}>
    ${actionsTpl(r)}
  </row>`;
}

// actionsTpl: a row's menu as its swipe actions and context menu — with an
// app of rev 2, Pin swipes in from the leading edge (a full swipe pins).
function actionsTpl(r) {
  const items = rowMenu(r, { publish: true, trace: nativeTraceReady() });
  if (!rev2('actions')) return html`<actions>${repeat(items, (i) => i.action, (i) => itemTpl(i, r))}</actions>`;
  const lead = items.filter((i) => i.action === 'pin');
  return html`<actions edge="leading" full>${repeat(lead, (i) => i.action, (i) => itemTpl(i, r))}</actions>
    <actions>${repeat(items.filter((i) => !lead.includes(i)), (i) => i.action, (i) => itemTpl(i, r))}</actions>`;
}

function itemTpl(i, r) {
  const app = ctx.app;
  const title = r.title || 'run ' + r.id;
  switch (i.action) {
    case 'rename': return html`<button icon="pencil" @tap=${() => { ui.rename = { id: r.id, title: r.title || '' }; ctx.paint(); }}>${i.label}</button>`;
    case 'pin': return html`<button icon="pin" @tap=${guard(() => app.actions.pin(app.convs, r))}>${i.label}</button>`;
    case 'share': return html`<button icon="people" @tap=${() => {
      if (publishes(r.id)) return openPublish({ id: r.id, title: r.title }); // one of their own: a copy shares it
      ui.share = { run: { id: r.id, title: r.title, engine: r.engine, parentId: r.parentId } }; ctx.paint();
    }}>${i.label}</button>`;
    case 'archive': return html`<button icon="archive" @tap=${guard(() => app.actions.archive(app.convs, r))}>${i.label}</button>`;
    case 'unfinished': return html`<button icon="check" @tap=${guard(() => app.actions.dismissUnfinished(r.id))}>${i.label}</button>`;
    case 'diagnose': return html`<button icon="chart" @tap=${() => openTrace(r.id, title)}>${i.label}</button>`;
    case 'delete': return html`<button icon="trash" role="destructive" confirm=${{ title: `Delete "${title}" and its history?`, label: 'Delete', destructive: true }}
      @tap=${guard(async () => { await app.actions.deleteRun(r.id); app.convs.remove(r.id); if (app.root === r.id) app.home(); })}>${i.label}</button>`;
    case 'leave': return html`<button icon="xmark" role="destructive" confirm=${{ title: `Leave "${title}"?`, label: 'Leave', destructive: true }}
      @tap=${guard(async () => { await app.actions.leave(app.convs, r, app.me.user); if (app.root === r.id) app.home(); })}>${i.label}</button>`;
  }
  return nothing;
}

// --- new chat with options ---------------------------------------------------------

export function newChatSheet() {
  const f = ui.newChat;
  if (!f) return nothing;
  const app = ctx.app;
  const done = () => { ui.newChat = null; ctx.paint(); };
  const set = (k) => (e) => { f[k] = e.value; };
  const more = ctx.ext.newChat(f) || []; // the seams' sections (native/ext.js)
  // a coding agent answering it (f.agent, native/harness-start.js) keeps its own instructions
  const coding = !!(f.agent && f.agent !== 'agent' && app.harness.find(f.agent)?.available);
  const start = guard(async () => {
    const text = f.text.trim();
    if (!text) return;
    const share = newShareBody(f); // null: people chosen, none named (the section says so; the sheet stays)
    if (!share) return;
    await app.ask(Object.assign({ text, title: f.title.trim(), system: f.system.trim(), class: f.class }, ...more.map((x) => (x.body ? x.body() : {})), share));
    ui.newChat = null;
  });
  return html`<sheet open title="New chat" @dismiss=${done}>
    <screen title="New chat" style="form">
      <toolbar><button role="primary" @tap=${start}>Start</button></toolbar>
      ${ui.err ? html`<section><notice tone="danger" text=${ui.err}/></section>` : nothing}
      <section title="First message">
        <field kind="multiline" placeholder="what should it do?" value=${f.text} @input=${set('text')}/>
      </section>
      ${newShareTpl(f)}
      ${classSectionTpl(f)}
      ${more.map((x) => (x.tpl ? x.tpl() : nothing))}
      <section title="Optional">
        <field label="Title" placeholder="from the first message" value=${f.title} @input=${set('title')}/>
        ${coding ? nothing : html`<field label="Instructions" kind="multiline" placeholder="extra system instructions" value=${f.system} @input=${set('system')}/>`}
      </section>
    </screen>
  </sheet>`;
}

// --- rename ------------------------------------------------------------------------------

export function renameSheet() {
  const f = ui.rename;
  if (!f) return nothing;
  const app = ctx.app;
  const done = () => { ui.rename = null; ctx.paint(); };
  const save = guard(async () => {
    await app.actions.rename(app.convs, f.id, f.title);
    // the open conversation's title follows at once (the stream says so too)
    const title = f.title.trim();
    const v = app.session.views.get(f.id);
    if (v && title) v.run = { ...v.run, title };
    if (title && app.session.runs.has(f.id)) app.session.runs.set(f.id, { ...app.session.runs.get(f.id), title });
    ui.rename = null;
  });
  return html`<sheet open title="Rename" detents="medium" @dismiss=${done}>
    <screen title="Rename" style="form">
      <toolbar><button role="primary" @tap=${save}>Save</button></toolbar>
      <section><field label="Title" value=${f.title} submit="done" @input=${(e) => { f.title = e.value; }} @submit=${save}/></section>
    </screen>
  </sheet>`;
}
