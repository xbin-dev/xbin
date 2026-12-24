// head.js — the page's head (D413): one row, whatever the conversation and
// however narrow the page: the title, small marks, the state when there is
// one, the few controls worth a button, and the ⋯ with the rest. Under it a
// second row, only while there is something to pin: the task when there is
// more to it than the request on screen, a coding agent's plan, a project
// task's branch and pull requests.
//
//   makeHead({app, session, convs, control, media, sbxUI, wf, panel, paint, atEnd})
//     tpl(v)      both rows (agent.js paint() draws them into #top)
//     menu(at)    the open conversation's ⋯, at an element or a pointer
//
// What is in the row is a list of HeadItems — the page's own (Files, runs)
// and the modules' (ext.head, web-ext.js):
//   {key, id?, icon, word, count?, tone?, tip?, doc? (its page of the docs), pressed?, expanded?, cls?, run(el)}
// word names what a click opens or does; a state is a mark (ext.top), never
// a button. The row never wraps and never scrolls: head-fit.js folds it —
// the words of its buttons first, then the marks' words, a warning's last,
// then the buttons into the ⋯ (what is folded is listed there, and only then: nothing is in
// both). A phone has the menu, the title, the state, Share and the ⋯.
import { html, nothing } from '/vendor/lit-all.min.js';
import { ext } from './web-ext.js';
import * as rules from './model/rules.js';
import * as actions from './model/actions.js';
import { classTip, taskPinned } from './model/head.js';
import { HOME } from './model/home.js';
import { clsIcon } from './classes.js';
import { openShare } from './share.js';
import { hostedMarkTpl, hostedItem } from './hosted-ui.js';
import { openMenu, SEP } from './menu.js';
import { fitRow, foldOf } from './head-fit.js';
import { traceReady, openDebug, ENTRIES as DEBUG_AT, DEBUG_WORDS } from './debug-open.js';
import { facts } from './facts.js';
import { when } from './model/when.js';

// one row each, whatever they hold (head-fit.js)
const rowFit = fitRow(4), pinsFit = fitRow(2);

const flat = (x) => (x || []).flat().filter(Boolean);
export const keys = (fn) => (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); fn(e); } };

/** crumbTpl(word, go, tip): the way back, before the title: its word, an arrow alone when the row is short. */
export const crumbTpl = (word, go, tip = '', id = '') => html`<a class="crumb" id=${id || nothing} role="button" tabindex="0" aria-label=${`Back to ${word}`} data-tip=${tip || nothing}
  @click=${go} @keydown=${keys(go)}><bx-icon class="ci" name="arrow-left"></bx-icon><span class="cw">${word}</span></a>`;

const STATE_ICON = { waiting: 'question', failed: 'error', stopped: 'stop' };
/** stateTpl(s): the run's state as a mark (model/head.js headState); the live one moves (bx-live.js). */
const stateTpl = (s) => (s ? html`<span class="hstate ${s.key === 'working' ? 'bx-working' : ''}" data-state=${s.key} data-tone=${s.tone} data-tip=${s.tip || nothing} role="status">${
  STATE_ICON[s.key] ? html`<bx-icon name=${STATE_ICON[s.key]}></bx-icon>` : nothing}${s.word}</span>` : nothing);

/** itemTpl(x): a HeadItem as the row's button. */
export function itemTpl(x) {
  const n = x.count != null && x.count !== '' ? x.count : '';
  return html`<button class="btn ghost btnsm hbtn ${x.cls || ''}" id=${x.id || nothing} data-key=${x.key} data-tone=${x.tone || nothing} aria-pressed=${x.pressed == null ? nothing : String(!!x.pressed)}
    aria-expanded=${x.expanded == null ? nothing : String(!!x.expanded)} aria-label=${x.name || [typeof x.word === 'string' ? x.word : x.key, n].filter((y) => y !== '').join(' ')}
    data-tip=${x.tip || nothing} data-tip-doc=${x.doc || nothing} @click=${(e) => x.run(e.currentTarget)}><bx-icon name=${x.icon || nothing}></bx-icon><span class="w">${x.word}</span>${n !== '' ? html`<span class="n"> ${n}</span>` : nothing}${x.after || nothing}</button>`;
}
// …and as an item of the ⋯, when the row had no room for it
const itemOf = (x) => ({ label: x.menuWord || x.word, icon: x.icon, action: x.key, count: x.count, tone: x.tone, tip: x.tip, run: x.run });

export function makeHead({ app, session, convs, control, media, sbxUI, wf, panel, paint, atEnd }) {
  const nav = () => html`<button class="btn ghost btnsm icon navbtn" aria-label="Conversations" @click=${() => document.querySelector('.wrap').classList.add('sideopen')}><bx-icon name="menu"></bx-icon></button>`;
  const share = (t) => openShare(t.shareRun, app.me, () => convs.load());

  // the row's buttons, as HeadItems (at home the modules' alone)
  function items(v, t) {
    const mine = v ? [
      { key: 'files', icon: 'file', word: 'Files', count: t.files || '', pressed: panel.shown && panel.tab === 'files', run: (el) => panel.toggle('files', el) },
      t.tree && { key: 'runs', icon: 'branch', word: 'Runs', count: t.runs || '', pressed: wf.shown, tip: 'What this conversation started. Its sub-agents and theirs, with what each costs.', doc: '/docs/agent-chat.md#runs', run: () => control('wf') },
    ] : [];
    return [...(v ? [sbxUI.item(v)] : []), ...flat(ext.head(v)), ...mine].filter(Boolean);
  }

  const shareTpl = (t) => (t.sharing ? html`<button class="btn ghost btnsm hbtn sharebtn ${t.share.tone}" id="head-share" data-who=${t.share.tone || 'only'} aria-label=${t.share.action} data-tip=${t.share.title}
    @click=${() => share(t)}><bx-icon name="people"></bx-icon><span class="w">${t.share.action}</span></button>` : nothing);

  const topOf = (v) => rules.topBar(v, convs.find(v.run.rootId || v.run.id), app.me);

  // --- the ⋯ ------------------------------------------------------------------------------

  function menu(at, from = null) {
    const v = session.current();
    if (!v) return;
    const t = topOf(v), r = v.run;
    const row = document.querySelector('#top .headrow');
    const folded = foldOf(row) >= 4, short = foldOf(row) >= 2, pins = foldOf(document.querySelector('#top .pins')) >= 2;
    const diag = traceReady() && (from === 'title' ? DEBUG_AT.title : DEBUG_AT.top);
    openMenu(at, [
      ...(folded ? [{ fact: true, icon: t.cls.glyph || 'tag', label: t.cls.name, tip: classTip(v, t.cls) }, SEP, ...items(v, t).map(itemOf), SEP] : []),
      t.memory != null && { label: 'Memory', icon: 'database', action: 'memory', count: t.memory || '', run: (el) => panel.open('memory', el) },
      t.compact && { label: 'Compact', icon: 'compact', action: 'compact', tip: 'Summarise the older turns. The agent goes on from the summary.', run: () => control('compact') },
      t.learn && { label: 'Learn skill', icon: 'doc', action: 'learn', tip: 'Write down how it was done as a skill the agent can use again.', run: () => control('learn') },
      media.item(v),
      ...flat(ext.menu(v, pins)),
      SEP,
      t.publish && { label: 'Share a copy…', icon: 'people', action: 'publish', run: () => share(t) },
      hostedItem(v),
      ...(short ? t.grants.filter((g) => g.revoke).map((g) => ({ label: `Revoke: ${g.label}`, icon: 'unlock', action: 'revoke', run: () => revoke(g) })) : []),
      SEP,
      diag && { label: DEBUG_WORDS.item, icon: 'chart', action: 'diagnose', tip: DEBUG_WORDS.itemTitle, run: () => openDebug({ run: r.id, title: r.title || '' }) },
      SEP,
      t.del && { label: 'Delete', icon: 'trash', action: 'delete', danger: true, run: () => control('delete') },
    ], { label: 'This conversation', from: from === 'title' ? document.getElementById('head-more') : null });
  }

  const revoke = (g) => session.revokeGrant(g.run, g.cap).catch((e) => alert(e.message));

  // --- the row ----------------------------------------------------------------------------

  const mark = (cls, icon, word, tip, w = 'w2') => html`<span class="hmark ${cls}" role="img" aria-label=${word} data-tip=${tip || nothing}><bx-icon name=${icon}></bx-icon><span class=${w}>${word}</span></span>`;

  function rowTpl(v) {
    const r = v.run, t = topOf(v);
    const its = items(v, t);
    const need = its.find((x) => x.tone === 'warn' || x.tone === 'bad');
    return html`${nav()}${t.crumb ? crumbTpl('Automations', () => app.openAutomations(t.crumb.kind, t.crumb.id)) : ext.crumb(v) || nothing}
      <span class="title" @contextmenu=${(e) => { e.preventDefault(); menu(e, 'title'); }}>${t.title}</span>
      <span class="hmark clsbadge" role="img" aria-label=${`Class: ${t.cls.name}`} data-tip=${classTip(v, t.cls)} data-tip-doc="/docs/agent-chat.md#class">${clsIcon(t.cls) === nothing ? html`<bx-icon name="tag"></bx-icon>` : clsIcon(t.cls)}</span>
      ${ext.top(v) || nothing}
      ${hostedMarkTpl(v)}
      ${t.cls.warn ? mark('clswarn', 'warning', t.cls.warn, t.cls.warnTitle, 'w3') : nothing}
      ${t.viewOnly ? mark('viewonly', 'eye', 'view only', '') : nothing}
      ${t.grants.map((g) => html`<span class="hmark grantchip" role="group" aria-label=${g.label} data-tip=${g.title + '.'}><bx-icon name=${g.icon}></bx-icon><span class="w2">${g.label}</span>${g.revoke
        ? html`<button class="linkbtn w2" @click=${() => revoke(g)}>Revoke</button>` : nothing}</span>`)}
      ${stateTpl(t.state)}
      ${t.retry ? html`<button class="btn ghost btnsm" id="head-retry" @click=${() => control('resume')}>Retry</button>` : nothing}
      <span class="hsp"></span>
      ${its.map(itemTpl)}
      ${shareTpl(t)}
      <button class="btn ghost btnsm icon hmore" id="head-more" aria-label="More" aria-haspopup="menu" aria-expanded="false" data-tone=${need ? need.tone : nothing} @click=${(e) => menu(e.currentTarget)}><bx-icon name="ellipsis"></bx-icon></button>`;
  }

  const homeRow = () => html`${nav()}<span class="title">${HOME.title}</span>${ext.top(null) || nothing}<span class="hsp"></span>${items(null).map(itemTpl)}`;
  const pageRow = () => (app.page === 'automations' ? html`${nav()}<span class="title">Automations</span>` : html`${nav()}${ext.page(app.page)?.top || nothing}`);

  // --- the second row: the pinned task (D133) ------------------------------------------------
  //
  // The current request, the latest it was given, folded to a line; unfolded
  // (the toggle, "+N"), every request: the ledger (GET /runs/{id}/asks), read-only.

  // Pinned or not is settled when a conversation opens: a row that came and went as pages are read and let go would
  // move what the reader looks at. One not pinned yet is once there is more to it, while they are at the chat's end.
  let pinned = { id: 0, on: false };
  const isPinned = (v, p, more) => {
    const want = taskPinned(v, p, more);
    if (pinned.id !== v.run.id) pinned = { id: v.run.id, on: want };
    else if (want && !pinned.on && atEnd()) pinned.on = true;
    return !!p && pinned.on;
  };

  let taskOpen = 0;    // the run whose task is unfolded
  let taskAsks = null; // {run, count, list, err}: its ledger, read when unfolded
  function taskTpl(v) {
    const p = rules.pinnedTask(v), more = ext.task(v);
    if (!isPinned(v, p, more)) return nothing;
    const id = v.run.id, open = taskOpen === id;
    if (open && !(taskAsks && taskAsks.run === id && taskAsks.count === p.count)) {
      const mine = taskAsks = { run: id, count: p.count, list: null, err: '' };
      actions.asks(id).then((list) => { mine.list = list; }).catch((e) => { mine.err = e.message; }).finally(() => paint());
    }
    return html`<div class="taskpin ${open ? 'open' : ''}">
      <button class="tasktoggle" aria-label=${`Task${p.more ? `, and ${p.more} more` : ''}`} aria-expanded=${open ? 'true' : 'false'} @click=${() => { taskOpen = open ? 0 : id; paint(); }}
        data-tip="The task. The agent always sees every request, also after a summary."><bx-icon name="pin"></bx-icon><span class="w2">Task</span>${p.more ? html`<span class="n"> +${p.more}</span>` : nothing}<bx-icon name=${open ? 'caret-down' : 'caret-right'}></bx-icon></button>
      ${open ? html`<div class="asks">${taskAsks.err ? html`<span class="err">${taskAsks.err}</span>`
        : !taskAsks.list ? html`<span class="muted">Loading…</span>`
        : taskAsks.list.map((a) => html`<div class="taskreq"><div class="askhead">${facts([`#${a.seq}`, rules.askFrom(a), when(a.at * 1000), a.live ? '' : 'compacted'])}</div>
          <div class="asktext">${a.text}</div></div>`)}${more || nothing}</div>`
      : html`<span class="taskline" data-tip=${p.text.length > p.line.length ? p.text.slice(0, 400) : nothing}>${p.line}</span>`}
    </div>`;
  }

  function pinsTpl(v) {
    const parts = [v ? taskTpl(v) : nothing, ...(ext.pin(v) || [])].filter((x) => x !== nothing); // (v null: home)
    return parts.length ? html`<div class="pins" ${pinsFit}>${parts}</div>` : nothing;
  }

  return {
    menu,
    tpl(v) {
      const row = v ? rowTpl(v) : app.page ? pageRow() : homeRow();
      return html`<div class="headrow" ${rowFit}>${row}</div>${v || !app.page ? pinsTpl(v) : nothing}${v ? sbxUI.popTpl(v) : nothing}`;
    },
  };
}
