// ws/page.js — the workspace agent's own page (docs/workspace-agent.md §The
// agent's page; D235): what xbin's dock frames when it shows a person's
// workspace agent. boot.js loads it in place of agent.js when the backend
// says it is in workspace mode (GET /ws/state → mode "workspace"); the
// template's normal page is never loaded here, and nothing of this tree is
// loaded on a normal instance.
//
// What it draws: its part of the one row at the dock's top — the session in
// view and its switcher, its tile agents at work, its scope, model and
// context (ws/head.js, ws/scope.js, ws/panels.js; the row's two ends are the
// chrome's, D412) —, the banners of the page's states, the
// conversation — the template's run view folded as ever (model/session.js,
// model/fold.js) and drawn with the chat kit's rows and window, the agent's
// own cards set into it (ws/place.js, ws/cards.js), the turns a compaction
// summarised kept readable and drawn dimmed (D322) — the empty state, the
// notebook and what it can do (the chrome's ⋯ asks for those two), and the
// composer with what it was opened about. Nothing on it explains itself: a
// control has a tip, and the tip a page of the docs (D414). Until it can draw that,
// the loading state boot.js drew (ws/loading.js) stays on screen, and the
// page takes over from it in one swap (takeOver).
//
// What it never draws: a grant. A request, a tile agent's start, an admin
// change set are opened in xbin's chrome by id (ws/dock.js); the page only
// shows that something waits and what came of it.
import { html, render, nothing } from '/vendor/lit-all.min.js';
import { chatCssText } from '/vendor/chat/css.js';
import { rowsView, blockView, noticeView, copyView } from '/vendor/chat/views.js';
import '/vendor/chat/composer.js';
import { hideTip, syncTips, tipDocs } from '/vendor/chat/tip.js';
import { figures } from '/vendor/chat/gauge-model.js';
import { blockOf, blocksOf, busy } from '../model/fold.js';
import { cancelTree } from '../model/actions.js';
import { ChatWindow } from '../chat-window.js';
import { copyAnswer, copyText } from '../chat-copy.js';
import { md } from '../chat-md.js';
import { prettyBtn, onPrettyReady } from '../pretty-open.js'; // Show Pretty (D364), on an xbind that serves it
import * as dock from './dock.js';
import { W, CHOICES, aboutOf, blankAt, compactedLine, compactedNext, compactedFrom, updateMarks, updateMark, agentOfLine } from './words.js';
import { UPDATES } from './place.js';
import { hostCard, failureMarkView } from './cards.js';
import { sessionButton, usesView, contextView } from './head.js';
import { DOCS } from './head-words.js';
import { didView, COMPACTED_CSS } from '../compacted-line.js'; // what a compaction did to the context, and its undo
import { isUndone, tokensOf, undoKey } from '../model/compacted.js';
import { scopeView, modelView } from './scope.js';
import { sessionsView, emptyView, canView, notebookView, bannersView, agentsChip, agentsView } from './panels.js';
import { WS_CSS } from './css.js';
import { tileIcon } from './tile-icon.js'; // the context chip's tile, named with its icon (D369)
import { createStore } from './store.js';
import * as commands from './commands.js'; // xbin's own slash commands (D316)
try { await import('/vendor/bx-icons.js'); } catch { /* an older xbind: words without glyphs */ }

const icon = (name) => (name ? html`<bx-icon name=${name} aria-hidden="true"></bx-icon>` : nothing);

// ---- the page's state: the model both views stand on (ws/store.js) ------------------------------

let root = null;
let win = null;
// The loading state boot.js drew (ws/loading.js) stays until this page can draw what it is — the state, the sessions
// and the session in view, or the failure to say — and nothing of the page is drawn before: one swap (takeOver), and
// what the person typed meanwhile is the session's draft, with its caret and the focus.
const loading = globalThis.wsLoading || null;
let held = true;
// the chrome said what the dock was opened about before the page could draw
// its composer (the first open; the first-run sheet's hand-over): the
// composer takes the keys once it is there, unless something else has them
let contextEarly = false;
const store = createStore({
  paint: () => paint(),
  post: (msg) => dock.post(msg),
  summarised: true, // the turns a compaction summarised stay readable, dimmed (D322)
  hooks: {
    reset: () => win && win.reset(),
    // a filled composer takes the cursor: in a starter's blank, else at its end
    filled: (text) => requestAnimationFrame(() => {
      const c = composer();
      const ta = c && c.querySelector('textarea');
      if (!ta) return;
      ta.focus();
      const at = blankAt(text);
      if (at) ta.setSelectionRange(at[0], at[1]); else ta.setSelectionRange(text.length, text.length);
    }),
    context: () => requestAnimationFrame(() => { const c = composer(); if (c) c.focus(); if (!c || !c.contains(document.activeElement)) contextEarly = true; }),
    renaming: () => requestAnimationFrame(() => root.querySelector('.wsp-rename')?.select()),
    whatCan: () => requestAnimationFrame(() => root.querySelector('.wsp-whatcan')?.scrollIntoView({ block: 'nearest' })),
  },
});
const { S, session, bag, current, send, fill, offline, tileName, banners, composerNow } = store;
win = new ChatWindow(session);
let layout = { at: new Map(), head: [], tail: [], live: {}, plan: null };

// ---- the ChatCtx the kit's views reach the page through ---------------------------------------

const slotKey = (b, slot) => (slot === 'body' ? b.k : `${b.k}:${slot}`);
const act = {
  now: () => Date.now(),
  tileName,
  get offline() { return offline(); },
  bag,
  repaint: () => { S.rev++; paint(); },
  openSession: (a) => dock.showSession(a.session, a.tile),
  diagnoseSession: (a) => diagnoseSession(a.session), // a tile agent's card: xbin's debugger on its session (D355)
  review: (q) => store.review(q),
  dismiss: (q) => store.dismiss(q),
  openNeeds: () => store.openNeeds(),
  send: (text) => send(text),
  fill: (text) => fill(text),
  // a redirect's way forward: a new session of the tile's own agent, the person's own words as its draft
  handTo: (tile, draft) => dock.showSession('new', tile, globalThis.window, draft),
  briefSave: store.briefSave, briefStart: store.briefStart, startDefaults: store.startDefaults, signIn: store.signIn,
  openScope: (o) => store.openScope(o),
  whatCan: () => store.showWhatCan(),
  md: (s) => md(s),
};
const ctx = {
  get running() { const v = session.current(); return !!(v && busy(v.run.status)); },
  ended: false, readonly: false, role: 'owner', agentName: 'The agent',
  get me() { return S.state ? S.state.user : ''; },
  isOpen: (b, slot, dflt) => session.ui.isOpen(slotKey(b, slot), !!dflt),
  setOpen: (b, slot, open, dflt) => { if (session.ui.isOpen(slotKey(b, slot), !!dflt) !== !!open) { win.keepView(); S.rev++; session.ui.toggle(slotKey(b, slot), !!dflt); } },
  rev: (b) => { const e = b.$src && layout.at.get(b.$src.id); return `${S.rev}:${offline() ? 1 : 0}:${b.workflow ? session.flows.rev : b.kind === 'agent' && b.ref ? session.failed.why(b.ref) : ''}:${e ? e.rev : ''}:${e && e.after.concat(e.replace || []).some(ticking) ? Math.floor(Date.now() / CHOICES.tick) : 0}:${markKey(b)}${b.step === 'compaction' && b.$src ? undoKey(session, b.$src.run) : ''}`; },
  state: (b) => bag('kit:' + b.k),
  copy: (t) => copyText(t), // (the page is a frame: the dock writes the clipboard)
  copyText: (t) => copyText(t), // a message's Copy as Markdown: its source as plain text
  copyMessage: (b, e) => copyAnswer(e, b.text),
  repaint: () => paint(),
  // a question of the agent's: the answer is the person's next message
  answer: async (b, a) => {
    const c = a.content || {};
    const text = a.action === 'accept' ? String(c.other || c.answer || '').trim() : W.skipSent;
    if (text) await send(text);
  },
  host: (b) => hostCard(b, act),
  act: (n) => session.loadOlder(n.run), // a sub-agent's earlier steps: the one line of the kit's with an action here
  // a sub-agent's card reads its steps once it is open, as the template's page does; a workflow's (kit revision 13) its
  // agents' answers, its script, one agent's steps — and Stop stops it and every agent it runs (D409, D411)
  loadAgent: (b, again) => (again ? session.retryRead(b.ref) : session.loadChild(b.ref)),
  agentError: (b) => (b.ref ? session.failed.why(b.ref) : ''),
  stopWorkflow: (b) => cancelTree(b.$src.childId),
  loadWorkflow: (b, again) => session.flows.load(b.$src.childId, again),
  workflowError: (b) => session.flows.why(b.$src.childId),
  agentBlocks: (run) => { const bs = session.flows.blocks(run); return bs ? blocksOf(bs, `w${run}/`) : null; },
  // kit revision 8: an agent message's Inspect request and Why? — this conversation's debugger, the message first
  diagnose: (b, o = {}) => {
    const v = session.current();
    if (b.kind === 'agent' && b.ref) return diagnoseRun(b.ref); // a sub-conversation's card: its own run
    if (!v) return;
    if (b.kind === 'tool') return diagnoseRun(v.run.id, `tool:${(b.rec && b.rec.id) || ''}`);
    diagnoseRun(v.run.id, `msg:${String(b.k).replace(/^m(?=\d+$)/, '')}`, o.at === 'why' ? 'why' : 'inspector');
  },
  // a summarised turn's row is dimmed as a whole (D322): one class on it
  rowAttrs: (b, depth) => (!depth && summarised(b) ? { class: 'wsp-sum', 'data-summarised': 'true' } : null),
  other: (kb, depth) => {
    if (depth) return plainOther(kb);
    const e = kb.$src && layout.at.get(kb.$src.id);
    // (what a summarised line draws acts on no live context: a question there takes no answer — read and copied only)
    const c = summarised(kb) ? past : ctx;
    if (!e) return c === ctx ? plainOther(kb) : plainOther(kb) ?? blockView(kb, pastPlain);
    const own = e.hide ? nothing : e.replace ? e.replace.map((x) => blockView(x, c)) : plainOther(kb) ?? blockView(kb, c === ctx ? plain : pastPlain);
    return html`${own}${e.after.map((x) => blockView(x, c))}`;
  },
};
const plain = Object.create(ctx, { other: { value: (kb) => plainOther(kb) } });
// the failures' marks of the updates that told of them (D334), read once per card read: an update's row is drawn
// again when its mark moves (the kit keeps a row while its revision holds)
let marksOf = { cards: undefined, map: new Map() };
const marksNow = () => { if (marksOf.cards !== S.cards) marksOf = { cards: S.cards, map: updateMarks((S.cards && S.cards.agents) || []) }; return marksOf.map; };
const markKey = (b) => { const m = b && b.$src && marksNow().get(b.$src.msgId); return m ? m.map((x) => `${x.agent}${x.mark.word}${x.mark.at}`).join(',') : ''; };
// a summarised turn's blocks: drawn as the session's are, its controls that would answer the live conversation inert
const summarised = (kb) => !!(kb && kb.$src && kb.$src.summarised);
const past = Object.create(ctx, { ended: { value: true } });
const pastPlain = Object.create(past, { other: { value: (kb) => plainOther(kb) } });
const ticking = (x) => x.type === 'wsession' && x.data && x.data.status === 'running';

// what the kit doesn't draw this page's way: a person's message with its chip, xbin's and the tile agents' updates,
// a journal line
function plainOther(kb) {
  if (kb.kind === 'user') {
    const text = String(kb.text || '');
    if (text.startsWith(UPDATES)) {
      const nl = text.indexOf('\n');
      const marks = marksNow().get(kb.$src && kb.$src.msgId);
      if (marks) return updatesView(kb, nl >= 0 ? text.slice(nl + 1) : '', marks);
      return noticeView({ k: kb.k, v: kb.v, kind: 'notice', icon: 'info', fold: true, title: 'Updates from xbin and your tile agents', text: `updates\n${nl >= 0 ? text.slice(nl + 1) : ''}` }, ctx);
    }
    const about = aboutOf(contextOf(kb));
    if (!about) return null;
    return html`<div class="bxc-msg bxc-user"><div class="bxc-bubble">${copyView(kb, ctx)}${aboutChip(about, about.connected === false ? html` <span class="wsc-warn">not connected</span>` : nothing)}<div class="bxc-text">${text}</div></div></div>`;
  }
  if (kb.kind === 'step') {
    const d = kb.detail || {};
    // (d.more: what the line has behind it, folded under it — chat-kit.js lineOf)
    const say = (i, t, more = {}) => noticeView({ k: kb.k, v: kb.v, kind: 'notice', icon: i, text: d.more ? `${t}\n${d.more}` : t, ...(d.more ? { fold: true, title: t } : {}), ...more }, ctx);
    switch (kb.step) {
      case 'error': return say('warning', d.error || d.text || '', { tone: 'bad' });
      case 'compaction': return compactionLine(kb, d, say); // after how long, when idleness did it (D317); what it means here (D322)
      case 'finish': return d.result ? say('check', d.result, { md: true }) : say('check', 'finished');
      case 'cancel': return say('stop', `stopped${d.reason ? ': ' + d.reason : ''}`);
      case 'ask': return nothing;
      case 'older': return noticeView({ k: kb.k, v: kb.v, kind: 'notice', icon: '', text: '', action: { label: d.text }, run: kb.run }, ctx);
      case 'off': return say('pause', d.text || '', { tone: 'warn' }); // the agent's switch: answered without the model (API.md)
    }
    return d.more ? say('agent', d.text || '', { md: true }) : say('', d.text || d.summary || '');
  }
  return null;
}
// an update that told the conversation of a tile agent's failure (D334): folded as the kit folds any update, its
// folded line wearing the failure's mark (one that stands first), and the line about that tile agent the same mark
function updatesView(kb, body, marks) {
  const open = ctx.isOpen(kb, 'body', false);
  const toggle = (e) => { if (e.target.open !== open) ctx.setOpen(kb, 'body', e.target.open, false); };
  const lines = open ? body.split('\n').map((line) => ({ line, m: marks.find((x) => x.agent === agentOfLine(line)) })) : [];
  // (the kit's notice keeps white space: nothing between the elements here)
  return html`<details class="bxc-notice bxc-nfold wsp-upd" ?open=${open} @toggle=${toggle} data-failure-marks=${marks.length}><summary><bx-icon class="bxc-cr" name="caret-right"></bx-icon><bx-icon class="bxc-cd" name="caret-down"></bx-icon><bx-icon class="bxc-ng" name="info"></bx-icon><span class="wsp-ut">${W.updates}</span>${failureMarkView(updateMark(marks))}</summary>${open ? html`<div class="bxc-nbody">${lines.map((x) => html`<div class="wsp-uline">${x.line}${x.m ? failureMarkView(x.m.mark) : nothing}</div>`)}</div>` : nothing}</details>`;
}
// where a compaction happened and why (D332): the budget; a rest, after how long (D317); a person's request — with
// what the context came to ("41.2k tokens → 14.1k tokens"; a step from before says what was in use of the budget) and
// Undo on the newest (compacted-line.js) — and, where it folded turns into a summary, the summary itself folded behind
// the line (D322: the view's `summaries`, by the step's id), rendered as markdown, never as a message; the budget's
// sentence (budgetFrom) in the same fold. What the dimmed turns above it are, and where the rest's time is set, are the
// line's tip. A step from before D332 says what it said
function compactionLine(kb, d, say) {
  const id = String((kb.$src && kb.$src.id) || '').replace(/^s/, '');
  const v = session.views.get(S.sel);
  const sum = d.messages > 0 && v ? (v.summaries || []).find((x) => String(x.step) === id) : null;
  const next = compactedNext(d), text = d.tight && next ? `${compactedLine(d)}. ${next}` : compactedLine(d);
  const tip = [d.messages > 0 && !isUndone(d) ? W.summarisedNote : '', d.tight ? '' : next].filter(Boolean).join(' ');
  const did = didView(session, kb.$src && kb.$src.run, id, d);
  const fig = !tokensOf(d) && (d.reason === 'budget' || d.tight) && Number(d.budget) > 0 ? figures({ used: Number(d.promptTokens) || 0, of: Number(d.budget) }) : '', from = compactedFrom(d);
  const has = !!(sum && sum.text);
  if (!has && !from && !fig && !tip && did === nothing) return say('compact', text);
  const open = ctx.isOpen(kb, 'summary', false);
  const fold = has || from;
  return html`<div class="bxc-notice bxc-line wsp-compacted" data-compaction=${id} data-undone=${isUndone(d) ? 'true' : nothing} data-reason=${d.reason || nothing}><bx-icon class="bxc-ng" name="compact"></bx-icon>
    <div class="wsp-cl cmp-l"><span data-tip=${tip || nothing} data-tip-doc=${tip ? DOCS.context : nothing}>${text}</span>${fig ? html` <span class="wsp-fig" data-fig data-tip="The context then, and its budget">${fig}</span>` : nothing}${did === nothing ? nothing : html` ${did}`}
      ${fold ? html` <button class="quiet wsp-sumb" aria-expanded=${open ? 'true' : 'false'} aria-controls=${'wsp-sum-' + id}
        @click=${() => ctx.setOpen(kb, 'summary', !open, false)}>${has ? (open ? W.hideSummary : W.showSummary) : (open ? W.hideBudget : W.showBudget)}</button>` : nothing}
      ${open && fold ? html`<div class="wsp-summary" id=${'wsp-sum-' + id} role="region" aria-label=${has ? 'the summary your agent works from' : 'the budget'}>
        ${from ? html`<p class="wsp-from" data-from>${from}</p>` : nothing}${has ? html`<div class="bxc-md" .innerHTML=${md(sum.text)}></div>${prettyBtn(() => sum.text, 'The summary your agent works from', 'quiet')}` : nothing}</div>` : nothing}</div></div>`;
}
// the context the backend answers back on the person's message (`context`; API.md §Workspace mode, "In fields")
function contextOf(kb) {
  const id = kb.$src && kb.$src.msgId;
  const v = id != null ? session.views.get(S.sel) : null;
  const m = v && v.messages.find((x) => x.id === id);
  return (m && m.context) || null; // the run view's message: {tile, name?, connected?} | {screen}
}
const aboutChip = (a, extra = nothing) => html`<span class="wsp-about">${a.tile ? tileIcon(a.tile, icon('grid')) : icon('columns')}About ${a.tile ? '' : 'the '}<b>${a.tile ? a.name || a.tile : a.screen}</b>${a.tile ? '' : ' screen'}${extra}</span>`;

// ---- the composer ------------------------------------------------------------------------------

const composer = () => root && root.querySelector('bx-chat-composer');

// ---- what waits, docked by xbin's chrome where the input is (D302) ----------------------------------
// The chrome is told the ids of what waits here, whether the turn runs and whether the composer holds a
// draft — whenever that changes, and again whenever it says what it shows (a frame it loaded anew hears it
// so). It reads each item from xbind; while it shows one in the input's place, the composer hides.

let told = '';
function tellDock(again = false) {
  const m = dock.waitsMessage(store.dockWaits());
  const key = JSON.stringify(m);
  if (!again && key === told) return;
  told = key;
  dock.post(m);
}
function onDocked(d) {
  store.onDocked(d);
  tellDock(true);
  if (d.focus) requestAnimationFrame(() => composer()?.focus()); // set aside to write: the caret in the box
}

// ---- the context chip (xbin:agent-context) ---------------------------------------------------------

function contextChip() {
  const c = store.contextNow();
  if (!c) return nothing;
  const chip = c.not
    ? html`<button class="wsp-about not" data-tip=${c.reason || 'Open the scope'} @click=${() => store.openScope({})}>${tileIcon(c.tile, icon('grid'))}About <b>${c.name}</b> <span class="wsc-warn">not connected</span></button>`
    : aboutChip(c);
  return html`<div class="wsp-ctx">${chip}<button class="x quiet" aria-label="remove the context" data-tip="Leave it out" @click=${() => store.dropContext()}>${icon('xmark')}</button></div>`;
}

// ---- scope, model, context: the model's moves (ws/store.js), this page's keys and pop-overs -------------
// (the scope's and the model's are one state of the store's — pop 'scope', its view — and two controls here)

const usesOpen = () => (S.pop === 'scope' ? (S.scope.view === 'tree' ? 'scope' : 'model') : S.pop === 'context' ? 'context' : '');
const useToggle = (name, open) => (e) => { const was = usesOpen(); opener = e.currentTarget; if (was === name) { closePop(); return; } open(); focusPop(); };
const usesAct = {
  scope: useToggle('scope', () => store.openScope({})),
  model: useToggle('model', () => store.openScope({ models: true })),
  context: useToggle('context', () => store.openContext()),
};
const popKey = (e) => { if (e.key === 'Escape') { e.stopPropagation(); closePop(); } };
const contextAct = { close: () => closePop(), key: popKey, summarise: async () => { if (await store.summarise()) closePop(); } };
const scopeAct = {
  ...store.scope,
  close: () => closePop(),
  key: popKey,
  treeKey: (e) => treeKey(e),
  treeFocus: (e) => treeFocus(e),
};
// The focus moved in the tree — the person's click, Tab, the arrows: that row is the one a redraw keeps it on (paint:
// a redraw may draw another row in the focused element); on a control in it (a reason's button), none. A redraw once
// drew the focus back onto the row last clicked or ticked, and the keys acted there.
function treeFocus(e) {
  const it = e.target.closest('[role=treeitem]');
  S.scope.focus = it ? it.dataset.key : '';
}
// the tree's keys (the ARIA tree pattern): arrows move, right/left unfold and fold, space ticks
function treeKey(e) {
  const items = [...e.currentTarget.querySelectorAll('[role=treeitem]')];
  const i = items.indexOf(e.target.closest('[role=treeitem]'));
  if (i < 0) return;
  const el = items[i], key = el.dataset.key, isOrg = key.startsWith('o:');
  const go = (j) => { const t = items[Math.max(0, Math.min(items.length - 1, j))]; S.scope.focus = t.dataset.key; for (const x of items) x.tabIndex = x === t ? 0 : -1; t.focus(); };
  switch (e.key) {
    case 'ArrowDown': e.preventDefault(); go(i + 1); break;
    case 'ArrowUp': e.preventDefault(); go(i - 1); break;
    case 'Home': e.preventDefault(); go(0); break;
    case 'End': e.preventDefault(); go(items.length - 1); break;
    case 'ArrowRight': if (isOrg && el.getAttribute('aria-expanded') === 'false') { e.preventDefault(); scopeAct.expand(key.slice(2)); } break;
    case 'ArrowLeft':
      e.preventDefault();
      if (isOrg && el.getAttribute('aria-expanded') === 'true') scopeAct.expand(key.slice(2));
      else if (!isOrg) { const org = el.closest('.wsp-org'); go(items.indexOf(org.querySelector('[role=treeitem]'))); }
      break;
    case ' ': case 'Enter':
      e.preventDefault();
      if (el.getAttribute('aria-disabled') === 'true') break;
      if (isOrg) scopeAct.tickOrg(key.slice(2)); else scopeAct.tickTile(key.slice(2));
      break;
  }
}

// ---- sessions, the notebook: the model's (ws/store.js), with this page's keys ----------------------------

const sessAct = { ...store.sessions, key: popKey };

// the context debugger (D355): the chrome opens it — on a conversation of this agent (its debug/ page, framed by the
// chrome), or on a tile agent's session (xbin's own); this page only asks, and the request changes nothing
const diagnoseRun = (run, at = '', view = '') => dock.post(dock.traceMessage({ run: Number(run), at, view }));
const diagnoseSession = (session) => dock.post(dock.traceMessage({ session }));
addEventListener('keydown', (e) => { // Ctrl/⌘+Shift+D: the conversation on screen
  if (!((e.key === 'D' || e.key === 'd' || e.code === 'KeyD') && e.shiftKey && (e.ctrlKey || e.metaKey) && !e.altKey)) return;
  const v = session.current();
  if (v) { e.preventDefault(); diagnoseRun(v.run.id); }
});
const nbAct = { ...store.notebook, md: (s) => md(s) };

// ---- the tile agents at work, in the strip whatever the scroll (D313) ------------------------------------

// where a tile agent's card sits in what the page holds: the id of the row it follows, 'tail', 'head' (an earlier card,
// ws/place.js: above the first row, and only once no older page is left to load), or null (not held: an earlier page)
function cardAt(id) {
  const k = 'ws:agent:' + id;
  for (const [row, e] of layout.at) if ((e.replace || []).some((b) => b.k === k) || e.after.some((b) => b.k === k)) return row;
  if (layout.tail.some((b) => b.k === k)) return 'tail';
  if (!(layout.head || []).some((b) => b.k === k)) return null;
  const v = session.current();
  return v && !session.shown().hasOlder ? 'head' : null;
}
const cardEl = (id) => root.querySelector(`.wsp-main .wsc-agent[data-agent="${CSS.escape(String(id))}"]`);
const frame = () => new Promise((r) => requestAnimationFrame(() => r()));
// Show in conversation: the card scrolled into view — the rows around it rendered first when they aren't (the window), the
// newest page read again when the card is at the end and that page was let go; the caret on its button
async function showCard(a) {
  closePop(false);
  if (S.view !== 'chat') { S.view = 'chat'; paint(); await frame(); }
  let el = cardEl(a.id);
  if (!el) {
    let at = cardAt(a.id);
    // on an earlier page than the page holds: the pages before it are read until one holds its line — or none is left,
    // and it is above the first row. A read that brought nothing (one already under way) is waited out a frame at a time.
    for (let i = 0, idle = 0; at == null && i < 60 && idle < 30 && session.current() && session.shown().hasOlder; i++) {
      if (!i) store.announce(W.loadingEarlier);
      const had = session.shown().blocks.length;
      await session.loadOlder();
      if (session.shown().blocks.length === had) { idle++; await frame(); } else idle = 0;
      paint();
      at = cardAt(a.id);
    }
    // (an earlier card is above the first row: the window's start, where the page draws `head`)
    const first = at === 'head' ? session.shown().blocks[0] : null;
    if (at === 'tail') await win.latest(); else if (at === 'head') { if (first) win.reveal(first.id); } else if (at != null) win.reveal(at);
    paint();
    await frame();
    el = cardEl(a.id);
  }
  if (!el) { store.announce(W.cardNotLoaded); if (opener && opener.isConnected) opener.focus(); opener = null; return; }
  el.scrollIntoView({ block: 'center' });
  const b = el.querySelector('.wsc-open:not([disabled])');
  if (b) b.focus({ preventScroll: true }); else if (opener && opener.isConnected) opener.focus({ preventScroll: true });
  opener = null;
}
const agentsAct = {
  toggle: (e) => openPop('agents', e),
  close: () => closePop(),
  key: popKey,
  open: (a) => { closePop(); act.openSession(a); },
  show: (a) => showCard(a),
};

// ---- pop-overs ---------------------------------------------------------------------------------------

let opener = null;
const focusPop = () => requestAnimationFrame(() => root.querySelector('.wsp-pop button, .wsp-pop input')?.focus());
function openPop(name, e) { opener = e && e.currentTarget; S.pop = S.pop === name ? '' : name; paint(); if (S.pop) focusPop(); }
// (back: the focus goes back to the control that opened it — false: the caller puts it somewhere else)
function closePop(back = true) { S.pop = ''; S.ses.renaming = null; paint(); if (!back) return; if (opener && opener.isConnected) opener.focus(); opener = null; }

// ---- drawing ---------------------------------------------------------------------------------------

onPrettyReady(() => paint()); // a summary's Show Pretty shows once this xbind is known to serve it (pretty-open.js)
let painting = false;
function paint() {
  if (!root || painting || held) return;
  painting = true;
  // the last tile agent stopped working: the chip goes, and its pop-over with it; the caret, if it was there, back in the strip
  if (S.pop === 'agents' && !store.activeAgents().list.length) { S.pop = ''; opener = null; }
  const caret = !!document.activeElement?.closest?.('.wsp-agents, .wsp-agents-b');
  const sc = root.querySelector('.wsp-main');
  const chat = !!(sc && S.view === 'chat' && session.current());
  if (chat) win.attach(sc); else win.detach();
  try { render(pageTpl(), root); } finally { painting = false; }
  if (chat) win.after();
  syncTips();
  if (caret && !root.contains(document.activeElement)) root.querySelector('.wsp-sess')?.focus();
  tellDock();
  if (S.pop === 'scope' && S.scope.focus) {
    const el = root.querySelector(`.wsp-tree [data-key="${CSS.escape(S.scope.focus)}"]`);
    if (el && document.activeElement !== el && root.contains(document.activeElement) && document.activeElement.closest('.wsp-tree')) { el.tabIndex = 0; el.focus(); }
  }
}

function pageTpl() {
  const s = current();
  const counts = store.counts();
  const cs = composerNow();
  const v = session.current();
  const ag = store.activeAgents();
  return html`<div class="wsp">
    <div class="wsp-strip">
      <div class="wsp-row" role="toolbar" aria-label="this session">
        ${sessionButton(s ? s.name || (s.main ? 'Main' : 'New session') : '', S.pop === 'sessions', (e) => openPop('sessions', e))}
        ${agentsChip({ needs: ag.needs, working: ag.working, open: S.pop === 'agents' }, agentsAct)}
        ${s ? usesView({ counts, model: s.model, models: store.models(), private: store.isPrivate(), budget: store.budget(), open: usesOpen() }, usesAct) : nothing}</div>
      ${S.pop === 'agents' ? agentsView({ list: ag.list.map((x) => ({ ...x, at: cardAt(x.a.id) != null })) }, agentsAct) : nothing}
      ${S.pop === 'sessions' ? sessionsView({ list: S.sessions, current: S.sel, renaming: S.ses.renaming, err: S.ses.err }, sessAct) : nothing}
      ${usesOpen() === 'scope' ? scopeView({ ...S.scope, full: S.full, counts, reach: s && s.reach, err: S.scope.err || (S.full ? '' : S.fullErr) }, scopeAct) : nothing}
      ${usesOpen() === 'model' ? modelView({ ...S.scope, model: s && s.model, models: store.models() }, scopeAct) : nothing}
      ${usesOpen() === 'context' ? contextView({ budget: store.budget(), can: store.canSummarise(), ...S.ctx }, contextAct) : nothing}
    </div>
    ${bannersView(banners())}
    ${S.err ? html`<div class="wsp-banner bad" role="alert">${icon('warning')}<div class="wsp-bt">${S.err}</div><button @click=${() => { S.err = ''; store.boot(); }}>Try again</button></div>` : nothing}
    <main class="wsp-main" aria-label="conversation with your workspace agent" aria-busy=${v ? 'false' : 'true'}>
      ${S.view === 'notebook' ? notebookView(S.nb, nbAct) : chatTpl(v)}
    </main>
    ${S.view === 'chat' ? html`<div class="wsp-compose" ?hidden=${S.docked}>
      ${contextChip()}
      <bx-chat-composer .draft=${S.drafts.get(S.sel) || ''} .placeholder=${cs.placeholder} .label=${'Message to your workspace agent'} ?disabled=${cs.disabled || S.sel == null}
        ?sending=${S.sending || !!cs.hold} ?busy=${!!(v && busy(v.run.status))} .attach=${false} .queue=${v ? session.queued() : []}
        .queueHint=${'go in when the agent’s turn ends'}
        @bx-chat-draft=${(e) => { S.drafts.set(S.sel, e.detail.text); tellDock(); }}
        .xbinCommands=${commands.offer(store)} noun="session" @bx-chat-command=${(e) => commands.run(store, e.detail)}
        @bx-chat-send=${(e) => send(e.detail.text)}
        @bx-chat-stop=${() => store.stop()}
        @bx-chat-take-back=${(e) => store.takeBack(e.detail.id)}></bx-chat-composer>
      ${S.sendErr ? html`<p class="wsc-err" role="alert">${S.sendErr}</p>` : nothing}
      ${cs.note ? html`<p class="wsp-hint" role="status">${cs.note}</p>` : nothing}
    </div>` : nothing}
    <div id="wsp-live" class="wsp-vh" role="status" aria-live="polite">${S.said}</div>
  </div>`;
}

function chatTpl(v) {
  if (!v) return html`<div class="wsc-muted" role="status">Loading…</div>`;
  const placed = store.place();
  const s = placed.shown;
  layout = placed.layout;
  const w = win.place(s);
  const rows = w.start || w.end < s.blocks.length ? s.blocks.slice(w.start, w.end) : s.blocks;
  const atEnd = w.end >= s.blocks.length && !s.hasNewer;
  const atStart = !w.start && !s.hasOlder;
  const empty = !s.blocks.length && !s.hasOlder;
  const agents = store.activeAgents().working;
  // the earlier cards (ws/place.js `head`): above the first row while the transcript's start is on screen — else
  // nowhere, until the page that holds their line is loaded and they sit at their turn's end
  return html`
    ${!atStart ? html`<div class="wsp-earlier">… earlier messages <button class="quiet" @click=${() => w.older()}>Load earlier</button></div>` : nothing}
    ${empty ? emptyView(S.empty, { starter: (st) => fill(st.text) }) : nothing}
    ${atStart && layout.head.length ? html`<div class="wsp-head">${layout.head.map((b) => html`<div class="bxc-in" data-card=${b.k}>${blockView(b, ctx)}</div>`)}</div>` : nothing}
    ${rowsView(rows.map((b) => blockOf(b)), ctx)}
    ${atEnd && layout.tail.length ? html`<div class="wsp-tail">${layout.tail.map((b) => html`<div class="bxc-in" data-card=${b.k}>${blockView(b, ctx)}</div>`)}</div>` : nothing}
    ${atEnd && (s.activity || agents) ? html`<div class="wsp-activity" role="status"><span class="sq" aria-hidden="true"></span><span class="wsc-parts">${s.activity ? html`<span data-run>${s.activity}</span>` : nothing}${agents
      ? html`<span data-agents>${agents} tile agent${agents === 1 ? '' : 's'} working</span>` : nothing}</span></div>` : nothing}
    ${S.whatCan ? canView(S.empty, { close: () => { S.whatCan = false; paint(); } }) : nothing}
    ${w.pill ? html`<div class="wsp-jump"><button @click=${() => w.latest()}>${w.pill}</button></div>` : nothing}`;
}

// ---- start --------------------------------------------------------------------------------------

/**
 * testApi: what the browser tests read (never private state they would have to know). `sel` is the session in view:
 * none while the loading state is on screen (`loading`), whatever the boot already chose.
 */
export function testApi() {
  return { sel: held ? null : S.sel, view: S.view, pop: S.pop, context: S.context, sessions: S.sessions.map((s) => s.id), offline: !!offline(), updating: S.updating, said: S.said,
    docked: S.docked, waits: store.waits().map((w) => w.id), loading: held, sessionsErr: S.ses.err,
    // what the next message takes the place of: the person chose to write instead of deciding (D335)
    instead: store.insteadIds(),
    // the strip's tile agents (D313): how many wait for the person, how many work, and their ids (those that wait first)
    agents: (({ needs, working, list }) => ({ needs, working, ids: list.map((x) => x.a.id) }))(store.activeAgents()) };
}

export function mount(doc = document) {
  doc.title = W.title;
  const style = doc.createElement('style');
  style.dataset.of = 'ws-page';
  style.textContent = chatCssText + WS_CSS + COMPACTED_CSS;
  doc.head.append(style);
  root = doc.createElement('div');
  root.id = 'ws-page';
  doc.addEventListener('keydown', (e) => { if (e.key === 'Escape' && S.pop) closePop(); });
  doc.addEventListener('pointerdown', (e) => { if (S.pop && !e.target.closest('.wsp-pop, .wsp-strip button, #bx-tip')) closePop(); });
  if (globalThis.xbin && xbin.openDocs) tipDocs(xbin.openDocs); // a tip's Learn more: this frame opens no tab, the dock does (D414)
  dock.listen(store.onContext, globalThis.window, store.signinsChanged, onDocked, store.showConversation, // (a notification's conversation: D347)
    { onChrome: (room) => dock.makeRoom(room, doc), onShow: (view) => { hideTip(); if (view === 'notebook') store.openNotebook(); else store.showWhatCan(); } }); // (the row's room and ⋯'s two views of this page: D412)
  // xbind's own events (a request decided, a change set, the switches), and the tick of running times (ws/store.js)
  store.wire();
  globalThis.wsAgentPage = { testApi };
  store.boot()
    .catch((e) => { if (!S.err) S.err = String((e && e.message) || e || 'Your agent could not start.'); })
    .then(() => takeOver(doc))
    .then(() => {
      if (contextEarly) requestAnimationFrame(() => { contextEarly = false; const a = doc.activeElement; if (!a || a === doc.body) composer()?.focus(); });
    });
}

/**
 * takeOver(doc): the page in place of the loading state, in one task — no
 * frame and no keystroke between them. An IME composition in the loading
 * box ends first (settled); then its text, read at that moment, is the
 * session's draft, and its caret and focus move into the composer once the
 * kit's element has drawn its box (updateComplete: a microtask, before the
 * next frame), whose height follows the text.
 */
async function takeOver(doc) {
  const h = loading ? await loading.settled().then(() => loading.handOver()) : null;
  if (h && h.text && !S.drafts.get(S.sel)) S.drafts.set(S.sel, h.text);
  held = false;
  doc.body.replaceChildren(root);
  if (loading) loading.remove();
  globalThis.wsLoading = null;
  paint();
  paint(); // (the first draws the conversation's scroller, the second places its window in it: paint's `chat`)
  if (!h || !h.focused) return;
  const c = composer();
  if (c && c.updateComplete) await c.updateComplete;
  const ta = c && c.querySelector('textarea');
  if (!ta || ta.disabled) return;
  ta.focus();
  ta.setSelectionRange(h.start, h.end, h.dir);
}

if (typeof document !== 'undefined') mount(document);
