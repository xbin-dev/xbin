// native/convs.js — Chats, the first of the view's four places (D424): the
// conversation list. What waits for the person stands first, answerable from
// its row; then their conversations, pinned ones before the rest, newest
// first — a row says when, the last thing said and what it is at now
// (native/conv-row.js) — read a page at a time and kept current by the stream
// (model/conv-list.js). Above them the filters (a chip that would show
// nothing isn't there), under the title the search: words, and tokens for a
// person, files, a kind (model/conv-search.js); a pasted invite link joins.
// What was here the last time is drawn at once, from the app's store
// (model/conv-kept.js), and brought up to date. What a row does is
// native/conv-acts.js. An app from before the places gets the list it had
// (native/convs-before.js). The web draws the same model in sidebar.js.
import { html, repeat, nothing, native } from '/vendor/xb-native.js';
import { ui, ctx, guard, push } from './ui.js';
import { modern, wideNow, waitingTpl } from './caps.js';
import { newChat, wide } from './nav.js';
import { placesTpl } from './places.js';
import { waiting, needKey, hasAgents } from '../model/places.js';
import { rowView, stateOf, hitText, placeOf } from '../model/conv-row.js';
import { rowShared } from '../model/rules.js';
import { tokenOf, withToken, byOf, peopleOf, suggest } from '../model/conv-search.js';
import { pack, unpack } from '../model/conv-kept.js';
import { sharing, appNotices } from '../model/partition.js';
import { convRow } from './conv-row.js';
import { nativeTraceReady } from './debug.js';
import { openHit } from './find.js';
import { actionsTpl, menuTpl, archive, mark, remove, answer, answering, goOn } from './conv-acts.js';
import { mainMenu } from './home.js';
import { openSettings } from './settings.js';
import { listBefore } from './convs-before.js';

/** listScreen(): the first screen of Chats. */
export const listScreen = () => (modern() ? chatsScreen() : listBefore());

// --- the filters -------------------------------------------------------------------------------

// a box: the part of the list a chip shows (the view's own word; ConvList.view reads it)
const BOXES = {
  all: { label: 'All', view: ['mine', false, ''], none: 'No conversations yet' },
  unread: { label: 'Unread', view: ['mine', false, 'unread'], none: 'Nothing unread', has: (r) => r.unread },
  working: { label: 'Working', view: ['mine', false, 'working'], none: 'Nothing at work', has: (r) => stateOf(r) === 'works' },
  waiting: { label: 'Waiting', view: null, none: 'Nothing waits for you' },
  shared: { label: 'Shared', view: ['shared', false, ''], none: 'Nothing shared yet', has: (r) => !!rowShared(r) },
  archived: { label: 'Archived', view: ['mine', true, ''], none: 'Nothing archived', has: () => false },
};

const FEW = 8; // as many conversations as a phone shows at once need no filter

// chips: the filters there is something behind, and the one chosen; none at all while there is only All.
function chips(needs) {
  const list = ctx.app.convs;
  const t = list.tally();
  const n = { unread: t.unread, working: t.working, waiting: needs.length };
  const there = { all: true, unread: t.unread > 0, working: t.working > 0, waiting: needs.length > 0, shared: sharing() && t.shared > 0, archived: t.archived > 0 };
  const keys = Object.keys(BOXES).filter((k) => there[k] || k === ui.box);
  if (keys.length < 2 || (ui.box === 'all' && !t.shared && !t.archived && !list.next && list.all().length < FEW)) return nothing;
  return html`<picker style="chips" value=${ui.box} options=${keys.map((k) => ({ value: k, label: BOXES[k].label, ...(n[k] ? { badge: String(n[k]) } : {}) }))}
    @change=${(e) => openBox(String(e.value))}/>`;
}

// openBox: a chip chosen — what is known of it at once, then the backend's (every page of it).
let turning = null; // the box whose first page is on its way, with the rows it shows meanwhile
export function openBox(key) {
  const app = ctx.app, list = app.convs;
  if (!BOXES[key] || key === ui.box) return;
  const from = ui.box;
  ui.box = key;
  ui.pick = null;
  clearSearch();
  const b = BOXES[key];
  if (b.view && !(from === 'waiting' && key === 'all' && list.scope === 'mine' && !list.archived && !list.filter)) {
    const mine = { key, rows: b.has ? [...list.pinned, ...list.items].filter(b.has) : [] };
    turning = mine;
    Promise.resolve(list.view(...b.view)).finally(() => { if (turning === mine) turning = null; ctx.paint(); });
  }
  ctx.paint();
}

// --- the search ---------------------------------------------------------------------------------

let searchT = null;
const look = () => ctx.app.convs.search(ui.q, byOf(ui.tokens)).catch(() => {});
function clearSearch() {
  clearTimeout(searchT);
  ui.q = '';
  ui.tokens = [];
  ctx.app.convs.search('').catch(() => {});
}
// typed: searched for once the typing pauses; a pasted invite link joins instead.
function typed(e) {
  ui.q = e.value || '';
  clearTimeout(searchT);
  if (ui.q.includes('#join=')) {
    const text = ui.q;
    ui.q = '';
    ctx.app.join(text);
    return;
  }
  searchT = setTimeout(look, 200);
  ctx.paint(); // (what narrows it follows the words)
}
// submit: Return, or a suggestion chosen (its value is a token's).
function submit(e) {
  const t = tokenOf(e.value);
  if (!t) { typed(e); clearTimeout(searchT); if (ui.q) look(); return; }
  ui.tokens = withToken(ui.tokens, t);
  ui.q = '';
  clearTimeout(searchT);
  look();
  ctx.paint();
}
function dropToken(e) {
  ui.tokens = ui.tokens.filter((t) => t.id !== e.id);
  look();
  ctx.paint();
}

// --- what waits for the person --------------------------------------------------------------------

// needRow: one of Needs you — what would run, with Approve and Deny while the row says all of it; what is asked; why a
// turn stopped, with Go on. A tap opens it where it waits.
export function needRow(n, word = '') {
  const app = ctx.app;
  const key = needKey(n);
  const v = withChip(rowView(n.run, { me: app.me, need: n, brief: true }), word); // word: where it is from, in a list of several places
  const busy = answering(key);
  const both = v.run && v.run.whole;
  const yes = () => answer(key, n, v.run, true), no = () => answer(key, n, v.run, false);
  const body = both ? html`<stack axis="h" gap="s">
      <button size="s" style="filled" ?disabled=${busy} ?busy=${busy} @tap=${yes}>Approve</button>
      <button size="s" style="bordered" ?disabled=${busy} @tap=${no}>Deny</button>
    </stack>`
    : n.reason === 'unfinished' ? html`<stack axis="h" gap="s"><button size="s" style="tinted" ?disabled=${busy} ?busy=${busy} @tap=${() => goOn(key, n)}>Go on</button></stack>` : nothing;
  const actions = both ? html`<actions edge="leading" menu="press"><button icon="check" tone="ok" @tap=${yes}>Approve</button></actions>
      <actions menu="press"><button icon="xmark" tone="danger" @tap=${no}>Deny</button>${menuTpl(n.run)}</actions>`
    : n.reason === 'unfinished' ? html`<actions menu="press"><button icon="check" tone="ok" @tap=${guard(async () => { await app.actions.dismissUnfinished(n.run.id); app.loadNeeds(); })}>Mark as finished</button>${menuTpl(n.run, ['unfinished'])}</actions>`
    : actionsTpl(n.run);
  return convRow(n.run, { view: v, need: n, actions, body, selected: wide() && app.sel != null && app.sel === (n.subRun || n.run.id) });
}

// --- the screen ----------------------------------------------------------------------------------

// built: a row's template as it was last built — the same again until the row changes (ConvList.fix), so a list of four
// hundred costs a paint what has changed in it (the list lies under an open conversation, and is drawn with each token).
const built = new WeakMap();
function row(r, hit = false) {
  const stamp = `${r.rev} ${hit} ${wide() && ctx.app.root === r.id} ${ctx.app.me.user} ${nativeTraceReady()}`;
  const b = built.get(r);
  if (b && b.stamp === stamp) return b.tpl;
  const tpl = buildRow(r, hit);
  built.set(r, { stamp, tpl });
  return tpl;
}

// buildRow: one of the list's; hit: found by a search — where, with it marked, and a tap that opens it there.
function buildRow(r, hit) {
  const app = ctx.app;
  const selected = wide() && app.root === r.id;
  if (!hit || !r.match) return convRow(r, { actions: actionsTpl(r), selected, ...(hit && placeOf(r) ? { view: withChip(rowView(r, { me: app.me }), placeOf(r)) } : {}) });
  const v = { ...rowView(r, { me: app.me }), sub: '', text: '', live: '' };
  return convRow(r, { view: withChip(v, placeOf(r)), actions: actionsTpl(r), selected, body: html`<markdown source=${hitText(r.match.snippet)}/>`,
    tap: () => openHit(r, ui.q) });
}
const withChip = (v, word) => (word ? { ...v, chips: [{ text: word }] } : v);

const MOST = 3; // of what waits, over the rest: more are a tap away (the Waiting filter), and in their place in the list

function chatsScreen() {
  const app = ctx.app, list = app.convs;
  const needs = waiting(app.needs);
  const pick = ui.pick;
  const looking = !!(ui.tokens.length || list.results || list.searching);
  const rows = looking ? list.results || [] : turning ? turning.rows : ui.box === 'waiting' ? [] : list.items;
  const pinned = looking || turning || ui.box === 'waiting' ? [] : list.pinned;
  // one that waits is said once, at the top: not again among the rest
  const waits = pick || looking ? [] : needs;
  const first = ui.box === 'waiting' ? waits : waits.slice(0, MOST);
  const said = new Set(first.map((n) => n.run.id));
  const left = (xs) => (said.size && ui.box !== 'archived' ? xs.filter((r) => !said.has(r.id)) : xs);
  const shown = [...left(pinned), ...left(rows)];
  const any = !!(first.length || shown.length), failed = !!list.err && !list.loading && !looking;
  const grey = !any && !failed && !!(looking ? list.searching : turning || !list.loaded); // rows on their way: in the list they come in, which stays the same one
  const n = pick ? pick.keys.length : 0;
  const people = () => peopleOf([...list.pinned, ...list.items, ...(list.results || [])], app.me.user);
  return html`<screen title=${pick ? (n ? `${n} selected` : 'Select') : 'Chats'} subtitle=${(!pick && app.HOME.tagline) || nothing} style="list" large
      search=${ui.q} searchPlaceholder="Search" searchTokens=${ui.tokens} suggestions=${suggest(ui.q, { people: people(), tokens: ui.tokens, agents: hasAgents(app) })}
      @search=${typed} @submit=${submit} @remove-token=${dropToken} refreshable refreshing=${ui.refreshing} @refresh=${refresh}>
    ${pick ? picking(shown) : html`<toolbar>
      <button icon="compose" style="filled" shortcut="cmd+n" @tap=${newChat}>New chat</button>
      <menu icon="ellipsis" label="More">
        ${shown.length ? html`<button icon="check-circle" @tap=${() => { ui.pick = { keys: [] }; ctx.paint(); }}>Select chats</button><divider/>` : nothing}
        ${mainMenu()}
      </menu>
    </toolbar>`}
    ${pick ? nothing : placesTpl()}
    ${ui.err && !ui.stack.length ? html`<notice tone="danger" text=${ui.err} @dismiss=${() => { ui.err = ''; ctx.paint(); }}/>` : nothing}
    ${ui.note ? html`<notice tone="ok" text=${ui.note}/>` : nothing}
    ${app.halted ? html`<notice tone="warn" title="Stopped" text="Every agent is stopped until a manager resumes them.">
      ${app.me.manager ? html`<button @tap=${guard(() => app.setHalt(false))}>Resume</button>` : nothing}</notice>` : nothing}
    ${appNotices(app).map((x) => html`<notice tone=${x.kind === 'sandbox' ? 'warn' : 'info'} text=${x.text}/>`)}
    ${failed && any ? html`<notice tone="danger" text=${`Not up to date: ${list.err}`}><button @tap=${refresh}>Try again</button></notice>` : nothing}
    ${looking || pick ? nothing : chips(needs)}
    ${any || grey ? html`<list style="plain" density="compact" ?selecting=${!!pick} selected=${pick ? pick.keys : []}
          @selecting=${(e) => { ui.pick = e.value ? ui.pick || { keys: [] } : null; ctx.paint(); }}
          @select=${(e) => { ui.pick = { keys: e.keys || [] }; ctx.paint(); }}
          @more=${list.next && !looking && !turning && ui.box !== 'waiting' ? () => list.more().catch(() => {}) : nothing}>
        ${grey ? html`<section>${waitingTpl(7)}</section>` : nothing}
        ${first.length ? html`<section title="Needs you" more=${waits.length > first.length ? `All ${waits.length}` : nothing} @more=${() => openBox('waiting')}>${repeat(first, (x) => 'need:' + needKey(x), needRow)}</section>` : nothing}
        ${ui.box === 'shared' && !looking && !pick ? sharedTpl(shown)
          : shown.length ? html`<section title=${first.length ? (ui.box === 'all' ? 'Recent' : BOXES[ui.box].label) : nothing}>${repeat(shown, (r) => String(r.id), (r) => row(r, looking))}</section>` : nothing}
      </list>`
    : failed ? html`<empty icon="warning" title="The conversations can't be read" text=${list.err[0].toUpperCase() + list.err.slice(1)}><button @tap=${refresh}>Try again</button></empty>`
    : emptyTpl(looking)}
  </screen>`;
}

// sharedTpl: sharing both ways, apart: another's says whose it is.
function sharedTpl(rows) {
  const theirs = rows.filter((r) => !(rowShared(r) || {}).byMe), yours = rows.filter((r) => (rowShared(r) || {}).byMe);
  const sel = (r) => wide() && ctx.app.root === r.id;
  return html`${theirs.length ? html`<section title="Shared with you">${repeat(theirs, (r) => String(r.id), (r) => convRow(r, { actions: actionsTpl(r), selected: sel(r), owner: true }))}</section>` : nothing}
    ${yours.length ? html`<section title="Shared by you">${repeat(yours, (r) => String(r.id), (r) => convRow(r, { actions: actionsTpl(r), selected: sel(r) }))}</section>` : nothing}`;
}

// emptyTpl: nothing to show, and the one thing to do about it.
function emptyTpl(looking) {
  const app = ctx.app;
  if (looking) return html`<empty icon="search" title="Nothing found"/>`;
  if (ui.box !== 'all') return html`<empty icon="inbox" title=${BOXES[ui.box].none}><button @tap=${() => openBox('all')}>Show all</button></empty>`;
  const cat = app.catalog;
  if (cat && !(cat.data || []).length && !(cat.providers || []).length && !hasAgents(app)) { // nobody could answer yet
    return html`<empty icon="cpu" title="No model connected">${app.me.manager ? html`<button @tap=${() => { openSettings(); push({ kind: 'set-models' }); }}>Models</button>` : nothing}</empty>`;
  }
  return html`<empty icon="chat" title=${BOXES.all.none}><button @tap=${newChat}>New chat</button></empty>`;
}

// picking: the bars while conversations are picked: all or none, Done; what is done to them at the bottom.
function picking(shown) {
  const app = ctx.app;
  const keys = new Set(ui.pick.keys);
  const rows = shown.filter((r) => keys.has(String(r.id)));
  const none = !rows.length;
  const done = (fn) => () => { const x = rows; ui.pick = null; ctx.paint(); return fn(x); };
  const own = rows.every((r) => r.access === 'owner' || r.access === 'system');
  const back = ui.box === 'archived';
  const all = keys.size >= shown.length && shown.length > 0;
  const unread = rows.some((r) => r.unread);
  return html`<toolbar place="leading"><button @tap=${() => { ui.pick = { keys: all ? [] : shown.map((r) => String(r.id)) }; ctx.paint(); }}>${all ? 'None' : 'All'}</button></toolbar>
    <toolbar><button style="filled" @tap=${() => { ui.pick = null; ctx.paint(); }}>Done</button></toolbar>
    <toolbar place="bottom">
      <button icon="archive" ?disabled=${none} @tap=${done((x) => archive(x, !back))}>${back ? 'Unarchive' : 'Archive'}</button>
      <button icon=${none || unread ? 'mail-open' : 'mail'} ?disabled=${none} @tap=${done((x) => mark(x, !unread))}>${none || unread ? 'Mark as read' : 'Mark as unread'}</button>
      <button icon="trash" role="destructive" ?disabled=${none || !own} confirm=${{ title: rows.length === 1 ? 'Delete this conversation and its history?' : `Delete ${rows.length} conversations and their history?`, label: 'Delete', destructive: true }}
        @tap=${done(guard((x) => remove(x)))}>Delete</button>
    </toolbar>`;
}

// refresh: the list and what waits read again; the app's spinner stays until both are back.
async function refresh() {
  const app = ctx.app;
  ui.refreshing = true;
  ctx.paint();
  await Promise.allSettled([app.convs.load(), Promise.resolve(app.loadNeeds())]);
  ui.refreshing = false;
  ctx.paint();
}

// --- kept between two runs ------------------------------------------------------------------------

const KEEP = 'chats';
let keptT = null, keptAs = '';

/** paintKept(): the list as it was the last time, in the model before anything is read (native/main.js, at the start). */
export async function paintKept() {
  const app = ctx.app;
  try {
    const k = unpack(await native.store.get(KEEP));
    if (!k || !app.convs.keep(k)) return;
    if (!app.needs.length) app.needs = k.needs;
    // (kept by somebody else who was signed in here: not theirs to see)
    const off = app.on('me', () => { off(); if (k.user && app.me.user && k.user !== app.me.user && app.convs.drop()) app.needs = []; });
  } catch { /* an app without a store */ }
}

/** keepList(): what the list says now, kept a moment later (the model's 'list' and 'needs' events). */
export function keepList() {
  if (keptT || !modern()) return;
  keptT = setTimeout(() => {
    keptT = null;
    const p = pack(ctx.app.convs, ctx.app.needs, ctx.app.me);
    const as = p && JSON.stringify(p);
    if (!p || as === keptAs) return;
    keptAs = as;
    try { native.store.set(KEEP, p).catch(() => {}); } catch { /* no store */ }
  }, 1500);
  keptT.unref?.();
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
  f.was ??= f.title;
  const same = !f.title.trim() || f.title.trim() === f.was;
  return html`<sheet open title="Rename" detents=${modern() ? 'fit' : 'medium'} @dismiss=${done}>
    <screen title="Rename" style="form">
      <toolbar><button role="primary" ?disabled=${same} @tap=${save}>Save</button></toolbar>
      <section><field label="Title" value=${f.title} submit="done" focus=${`rename-${f.id}`} caret="all" @input=${(e) => { f.title = e.value; ctx.paint(); }} @submit=${save}/></section>
    </screen>
  </sheet>`;
}
