// native/convs-before.js — the conversation list as an app from before the
// four places draws it (D190; native/caps.js modern): the root of the one
// stack. What needs you heads it (GET /needs, model/home.js needWords), then
// the scope (mine, shared, archived), in Mine the seams' sections (ext.drawer:
// your active projects, D209), pinned, and by date (model/conv-groups.js);
// New chat and the main menu are in its bar. native/convs.js is the list of
// today's app; both draw model/conv-list.js.
import { html, repeat, nothing } from '/vendor/xb-native.js';
import { ui, ctx, guard } from './ui.js';
import { groupRows } from '../model/conv-groups.js';
import { rowGlyph, rowShared } from '../model/rules.js';
import { sharing, appNotices } from '../model/partition.js';
import { needWords } from '../model/home.js';
import { mainMenu } from './home.js';
import { kindOf } from '../model/harness-start.js';
import { kidsWords } from '../model/harness-child.js';
import { newChat, rev2, compact } from './nav.js';
import { itemsOf, itemTpl } from './conv-acts.js';

const GLYPH = { ask: ['waiting', 'warn'], error: ['failed', 'danger'], spin: ['working', 'muted'], unfinished: ['not finished', 'warn'] };
// the Shared view — in a person's partition, the shared space's (model/partition.js, model/homes.js)
const SCOPES = [{ value: 'mine', label: 'Mine' }, { value: 'shared', label: 'Shared' }, { value: 'archived', label: 'Archived' }]
  .filter((s) => s.value !== 'shared' || sharing());
const EMPTY_SHARED = 'Nothing shared yet';
const NEED_ICON = { failed: 'warning', approval: 'shield', login: 'key', unfinished: 'pause', action: 'shield' };
const needKey = (n) => `${n.reason}:${n.run.id}:${n.subRun || ''}`;
// uniq: an item once (GET /needs may name a run's park twice: its own and its root's)
const uniq = (list) => { const seen = new Set(); return list.filter((n) => !seen.has(needKey(n)) && seen.add(needKey(n))); };

// listBefore: the root — search (a pasted invite link joins), what needs you,
// the scope (mine, shared, archived), in Mine the seams' sections (Projects),
// pinned, then by date; pull to read again.
export function listBefore() {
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
  // an instance's own tagline: beside the title, or (a phone's bar has no room for it) at the list's head
  const narrow = compact(), line = app.HOME.tagline || nothing;
  return html`<screen title=${app.HOME.title} subtitle=${narrow ? nothing : line} style="scroll" search=${ui.q} @search=${search}
      @submit=${r2 ? submit : nothing} refreshable refreshing=${r2 ? ui.refreshing : nothing} @refresh=${refresh}>
    <toolbar>
      <button icon="pencil" @tap=${newChat}>New chat</button>
      <menu icon="ellipsis" label="More">${mainMenu()}</menu>
    </toolbar>
    <list style="inset" @more=${list.next && !results ? () => list.more().catch(() => {}) : nothing}>
      ${(ui.err && !ui.stack.length) || ui.note || app.halted || notices.length ? html`<section>
        ${ui.err && !ui.stack.length ? html`<notice tone="danger" text=${ui.err}/>` : nothing}
        ${ui.note ? html`<notice tone="ok" text=${ui.note}/>` : nothing}
        ${app.halted ? html`<notice tone="warn" title="Halted" text="Every agent is stopped until a manager resumes them."/>` : nothing}
        ${notices.map((n) => html`<notice tone=${n.kind === 'sandbox' ? 'warn' : 'info'} text=${n.text}/>`)}
      </section>` : nothing}
      ${!results && needs.length ? html`<section title="Needs you">${repeat(needs, needKey, (n) => html`
        <row title=${n.run.title || 'run ' + n.run.id} subtitle=${needWords(n)} icon=${NEED_ICON[n.reason] || 'question'}
          tone=${n.reason === 'failed' ? 'danger' : n.reason === 'unfinished' || n.reason === 'action' ? 'warn' : 'accent'} nav @tap=${() => app.select(n.subRun || n.run.id)}>
          ${n.reason === 'unfinished' ? html`<actions><button icon="check" @tap=${guard(async () => { await app.actions.dismissUnfinished(n.run.id); app.loadNeeds(); })}>Mark as finished</button></actions>` : nothing}
        </row>`)}</section>` : nothing}
      ${results ? nothing : html`<section title=${narrow ? line : nothing}><picker style="segmented" value=${scope} options=${SCOPES}
        @change=${(e) => { ui.q = ''; list.view(e.value === 'shared' ? 'shared' : 'mine', e.value === 'archived'); }}/></section>`}
      ${results
        ? (results.length ? html`<section title="Results">${rowsTpl(results, true)}</section>` : html`<empty icon="search" title="Nothing found"/>`)
        : html`
          ${extra || nothing}
          ${list.pinned.length ? html`<section title="Pinned">${rowsTpl(list.pinned)}</section>` : nothing}
          ${shared
            ? [['Shared by you', list.items.filter(byMe)], ['Shared with you', list.items.filter((r) => !byMe(r))]]
              .filter(([, rows]) => rows.length).map(([label, rows]) => html`<section title=${label}>${rowsTpl(rows)}</section>`)
            : repeat(groupRows(list.items), (g) => g.label, (g) => html`<section title=${g.label}>${rowsTpl(g.rows)}</section>`)}
          ${!list.pinned.length && !list.items.length && !list.loading ? html`<empty icon="chat"
            title=${list.archived ? 'Nothing archived' : shared ? EMPTY_SHARED : 'No conversations yet'}/>` : nothing}
          ${list.next && list.loading ? html`<progress label="Loading…"/>` : nothing}`}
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
  const items = itemsOf(r);
  if (!rev2('actions')) return html`<actions>${repeat(items, (i) => i.action, (i) => itemTpl(i, r))}</actions>`;
  const lead = items.filter((i) => i.action === 'pin');
  return html`<actions edge="leading" full>${repeat(lead, (i) => i.action, (i) => itemTpl(i, r))}</actions>
    <actions>${repeat(items.filter((i) => !lead.includes(i)), (i) => i.action, (i) => itemTpl(i, r))}</actions>`;
}
