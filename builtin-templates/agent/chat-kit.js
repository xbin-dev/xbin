// chat-kit.js — the chat drawn with xbind's chat kit (D224): the views of
// /vendor/chat/views.js over the fold's blocks said in the kit's block model
// (model/fold.js blockOf), and the ChatCtx they reach this page through.
//
// One renderer for a conversation whatever produced it: a coding agent's
// calls and the template's own tools are the same card, a harness's request
// and the engine's own approval the same request. What the kit does not
// know stays here, as its host's: the hook classes and data attributes a
// row carries for this page's tests and an instance's styles (rowAttrs —
// .tcard[data-tool], .msg.user, …), a journal line (the `step` kind), and
// the cards a feature module draws its own way (web-ext.js ext.block).
//
// The kit's stylesheet (`bxc-` classes) sits in the document once, beside
// index.html's own rules; SKIN below is this page's tuning of it.
import { chatCssText } from '/vendor/chat/css.js';
import { html, nothing } from '/vendor/lit-all.min.js';
import { rowView, innerView, blockView, noticeView } from '/vendor/chat/views.js';
import * as kitBlocks from '/vendor/chat/blocks.js'; // (revision 13's crowded and markCrowd: asked for, an older kit has none)
import { agentView, toolView } from '/vendor/chat/cards.js';
import { blockOf, blocksOf, busy, ownApproval } from './model/fold.js';
import { cancelTree } from './model/actions.js';
import { traceReady, onTraceReady, openDebug } from './debug-open.js'; // the context debugger (D355): kit revision 8's Diagnose, Inspect request, Why?
import { ENTRIES } from './model/debug-menu.js';
import { isAcp, isSubagentCall } from './model/harness-heads.js';
import { parkBlock, ownerOf } from './model/harness-ask.js';
import { nameOf } from './model/harness.js';
import { access, grantAsk, compactionWords } from './model/rules.js';
import { copyAnswer, copyText } from './chat-copy.js'; // a message's Copy as Markdown: its source as plain text, through xbin.copy
import { docStepTpl } from './doc-cards.js'; // a document the agent wrote (D201)
import { givenWords, givenTitle } from './model/given.js'; // the session files a subagent was given (D358)
import { loadImage, imageNow } from './page-media.js'; // the pictures a call showed (D398)
import { didView, COMPACTED_CSS } from './compacted-line.js'; // what a compaction did to the context, and its undo
import { undoKey } from './model/compacted.js';
import { toldView, TOLD_CSS } from './told-line.js'; // what notify_user told: is it done?
import { toldKey } from './model/told.js';
import { ctx as page } from './web-ext.js';

const SKIN = `
/* the kit's rows in this page's timeline */
#timeline { --bxc-gap: 8px; --bxc-top: -12px; }
#timeline .bxc-tool { margin: 4px 0; background: var(--bx-code-bg); }
#timeline .bxc-tool .bxc-body { padding: 4px 12px 8px 32px; }
#timeline .bxc-tool.bxc-agent { background: var(--bx-panel); }
#timeline .bxc-tool.bxc-agent > .bxc-body { padding: 0 12px 8px 16px; border-top-style: dashed; }
#timeline .bxc-tool.bxc-agent > .bxc-body > .bxc-task { margin-top: 8px; }
#timeline .bxc-tool.bxc-agent .bxc-children { border-left: 0; padding-left: 0; }
#timeline .bxc-tool.bxc-wf { background: var(--bx-panel); }
#timeline .bxc-tool.bxc-wf > .bxc-body { padding: 0; }
/* an answer's Copy says how it went (chat-copy.js copyAnswer, on a kit before revision 7) */
.bxc-act.done { color: var(--bx-ok); }
/* a file sent with a message: its glyph has the room of the picture that takes its place, so the row stays as tall */
#timeline .bxc-att-file > bx-icon:first-child { margin: 2px; }
/* a refused verdict, said under the card it was about */
.anote { display: flex; align-items: center; gap: 4px; }
/* what a subagent was given of the session files (D358): an item each */
.agiven { display: flex; flex-wrap: wrap; align-items: center; gap: 2px 10px; margin: -2px 0 6px; padding: 0 2px; }
.agiven bx-icon { margin-right: -6px; }
`;
{
  const style = document.createElement('style');
  style.dataset.of = 'chat-kit';
  style.textContent = chatCssText + SKIN + COMPACTED_CSS + TOLD_CSS;
  document.head.append(style);
}

// ---- the host's hooks on a row -------------------------------------------------------------

// what a block's element carries beside the kit's own: the classes and data
// attributes this page's cards always had (b: the fold's block)
function hooksOf(b, open, kb = null) {
  switch (b.k) {
    case 'tool': {
      // (a failed call opens by itself; a subagent's while it works)
      const dflt = b.state === 'error' || (isSubagentCall(b) && !['done', 'stopped'].includes(b.state));
      return { class: `tcard ${b.acp || isAcp(b.name) ? 'hcard ' : ''}${b.state || ''}${open(b.id, dflt) ? ' on' : ''}`,
        'data-fam': b.fam || '', 'data-tool': b.name || '', 'data-status': (b.acp && b.acp.status) || '' };
    }
    case 'user': return { class: `msg user${b.sender && page.app && b.sender !== meOf() ? ' other' : ''}` };
    case 'assistant': return { class: 'msg assistant' };
    case 'draft': return { class: 'msg assistant live' };
    case 'think': return { class: `think${b.live ? ' live' : ''}${open(b.id, b.live) ? ' on' : ''}` };
    case 'notice': return { class: `notice${open(b.id, false) ? ' on' : ''}` };
    case 'step': return b.kind === 'render' && b.detail && b.detail.doc ? null // (a document's line is doc-cards.js's own element)
      : { class: `step ${b.kind}${b.kind === 'finish' && b.detail && b.detail.result ? ' md-step' : ''}` };
    case 'agent': return { class: `acard ${b.state || ''}${open(b.id, ((b.state === 'running' || b.state === 'approval') && !crowded(kb)) || b.state === 'error') ? ' on' : ''}`, 'data-child': b.childId || '' };
  }
  return null;
}

// one of several subagents started together: a line each while they work (kit revision 13)
const crowded = (kb) => !!(kb && kitBlocks.crowded && kitBlocks.crowded(kb));
/** markRows(blocks): the conversation's rows about to be drawn (the fold's blocks): which subagents were started together. */
export const markRows = (blocks) => { if (kitBlocks.markCrowd) kitBlocks.markCrowd(blocks.map((b) => blockOf(b))); };

// who reads: the id a message's sender is compared with
const meOf = () => { const ui = page.app && page.app.session.ui; return ui && ui.me ? ui.me() : ''; };

// ---- a journal line (the fold's `step` kind) as the kit's notice ------------------------------------

// finish's result is markdown (a model often puts its whole answer there); a
// render or a live page is a button that shows it again (the ChatCtx's act)
const lines = new WeakMap(); // a step's kit block → its notice
function lineOf(kb) {
  let n = lines.get(kb);
  if (n) return n;
  const d = kb.detail || {};
  // (what the line has behind it — a refusal as it came, answers nobody was told of: folded under it)
  const say = (icon, text, more = {}) => ({ k: kb.k, v: kb.v, kind: 'notice', icon, text: d.more ? `${text}\n${d.more}` : text, ...(d.more ? { fold: true, title: text } : {}), ...more });
  switch (kb.step) {
    case 'error': n = say('warning', d.error || d.text || '', { tone: 'bad' }); break;
    case 'yield': n = say('pause', `slept ${d.seconds ?? ''}s`); break;
    case 'finish': n = d.result ? say('check', d.result, { md: true }) : say('check', 'finished'); break;
    case 'state_changed': n = say('info', `state changed${d.summary ? ': ' + d.summary : ''}`); break;
    case 'cancel': n = say('stop', `cancelled${d.reason ? ': ' + d.reason : ''}`); break;
    case 'ask': n = say('question', `asked: ${d.question || ''}`); break;
    case 'render': n = say('photo', '', { action: { label: `rendered ${d.path || ''} v${d.version || ''}`, title: 'Show it in the preview pane' } }); break;
    case 'older': n = say('', '', { action: { label: d.text } }); break;
    case 'live': n = say('signal', '', { action: { label: `showing ${d.name || d.sandbox || 'the sandbox'}:${d.port || ''}${d.path || '/'} live`, title: 'Show it live in the preview pane' } }); break;
    default: n = d.more ? say('agent', d.text || '', { md: true }) : say('', d.text || '');
  }
  Object.defineProperty(n, '$step', { value: kb });
  lines.set(kb, n);
  return n;
}

// a compaction's: why it ran, what the context came to and, on the newest, Undo (compacted-line.js)
const compactionLine = (b) => html`<div class="bxc-notice bxc-line cmp-line" data-compaction=${String(b.id).replace(/^s/, '')}><bx-icon class="bxc-ng" name="compact"></bx-icon><div class="cmp-l"><span>${compactionWords(b.detail)}</span> ${didView(page.app.session, b.run, String(b.id).replace(/^s/, ''), b.detail || {})}</div></div>`;

// ---- the ChatCtx -----------------------------------------------------------------------------

const slotKey = (b, slot) => (slot === 'body' ? b.k : `${b.k}:${slot}`);
const made = new WeakMap(); // ui → its ChatCtx

/**
 * kitCtx(ui): the ChatCtx of this page's chat, over the Session's ui
 * (model/session.js: what is open, the page's actions) and the app.
 */
export function kitCtx(ui) {
  let c = made.get(ui);
  if (c) return c;
  // rev moves when the reader folds or unfolds anything (whoever asks: a row is drawn again)
  let rev = 0;
  const bags = new Map(); // a block's key → what is typed into its card (a form's values, a word with a rejection)
  const toggle = ui.toggle;
  ui.toggle = (id, dflt) => { rev++; toggle(id, dflt); };
  const run = () => (page.app && page.app.session.current() ? page.app.session.current().run : null) || {};
  // the context debugger's window (D355) about a block: a sub-agent's card on its own run; a call, a message on the
  // conversation in view, that node selected first — an agent message's request in the inspector, or "why" asked
  const diagnose = (b, o = {}) => {
    const cur = run();
    if (b.kind === 'agent') return b.ref && ENTRIES.card ? openDebug({ run: b.ref, title: b.title || '' }) : null;
    if (!cur.id) return null;
    if (b.kind === 'tool') return ENTRIES.card ? openDebug({ run: cur.id, at: `tool:${(b.rec && b.rec.id) || ''}`, title: cur.title || '' }) : null;
    const msg = (b.$src && b.$src.msgId) || String(b.k).replace(/^m(?=\d+$)/, ''); // (a message's block is keyed m<its row id>)
    return ENTRIES.message ? openDebug({ run: cur.id, at: `msg:${msg}`, view: o.at === 'why' ? 'why' : 'inspector', title: cur.title || '' }) : null;
  };
  onTraceReady(() => { rev++; page.paint(); }); // the entries show once this xbind is known to serve the debugger
  c = {
    get running() { return busy(run().status); },
    ended: false,
    readonly: false,
    isOpen: (b, slot, dflt) => ui.isOpen(slotKey(b, slot), !!dflt),
    setOpen: (b, slot, open, dflt) => { if (ui.isOpen(slotKey(b, slot), !!dflt) !== !!open) ui.toggle(slotKey(b, slot), !!dflt); },
    // (…or the host's state for the block moved: a file's picture arrived, a subagent could not be read)
    rev: (b) => (b.step === 'compaction' && b.$src ? `${rev}:${undoKey(page.app.session, b.$src.run)}` : b.kind === 'user' && b.files && b.files.length && ui.file ? rev + ':' + b.files.map((f) => { const st = ui.file(b.ref, f); return `${st.linked ? 1 : 0}${st.thumb || ''}`; }).join()
      : b.kind === 'agent' ? `${rev}:${ui.readError && b.ref ? ui.readError(b.ref) : ''}:${ui.approveNote && b.ref ? ui.approveNote(b.ref) : ''}` : b.workflow ? `${rev}:${page.app.session.flows.rev}` : b.$src && b.$src.notice ? `${rev}:${toldKey(page.app.session, b.$src)}` : rev),
    state: (b) => { let bag = bags.get(b.k); if (!bag) { if (bags.size > 40) bags.delete(bags.keys().next().value); bags.set(b.k, (bag = {})); } return bag; },
    copy: (text) => copyText(text), // (a tile's frame has no clipboard of its own: the embedding page writes it)
    repaint: () => page.paint(),
    get me() { return ui.me ? ui.me() : ''; },
    // a message's files: still there, with a picture? (model/session.js fileState) — open one in the Files tab
    fileState: (b, f) => (ui.file ? ui.file(b.ref, f) : null),
    openFile: (b, f) => ui.act.openFile(f.path),
    // a message's Copy as Markdown: its source as plain text (kit revision 7: every message's; an older kit's answers'
    // Copy calls copyMessage)
    copyText: (text) => copyText(text),
    copyMessage: (b, e) => copyAnswer(e, b.text),
    // a call's pictures (kit revision 12): the version it showed, from the run's own routes; one large beside the others
    loadImage: (img, b, want) => loadImage(img, want),
    imageNow: (b) => imageNow(b),
    imageRead: () => { rev++; page.paint(); },
    openImage: (b, img) => page.media?.openImage(b, img),
    // a journal line that shows something again
    act: (n) => {
      const kb = n.$step, d = (kb && kb.detail) || {};
      if (kb && kb.step === 'older') page.app.session.loadOlder(kb.run);
      else if (kb && kb.step === 'render') ui.act.openPreview?.(d.path, d.version, kb.run, d.links);
      else if (kb && kb.step === 'live') ui.act.openLive?.(d, kb.run);
    },
    // a subagent's card: its full session, its steps (read once it is open), why they could not be read
    openAgent: (b) => ui.act.select(b.ref),
    // kit revision 8's entries: drawn only where the debugger can open (debug-open.js; an older xbind draws none)
    get diagnose() { return traceReady() && (ENTRIES.card || ENTRIES.message) ? diagnose : undefined; },
    loadAgent: (b, again) => (again ? ui.act.retryRead(b.ref) : ui.act.loadChild(b.ref)),
    agentError: (b) => (b.ref && ui.readError ? ui.readError(b.ref) : ''),
    // a workflow's card (kit revision 13): Stop cancels it and every agent it runs, for who may talk here; the answers
    // and the script of its detail; an agent's transcript, read as a subagent's is; an approval one of them waits on
    get stopWorkflow() { const v = page.app && page.app.session.current(); return v && access(v).talk ? (b) => cancelTree(b.$src.childId) : undefined; },
    loadWorkflow: (b, again) => page.app.session.flows.load(b.$src.childId, again),
    workflowError: (b) => page.app.session.flows.why(b.$src.childId),
    agentBlocks: (run) => { const bs = page.app.session.flows.blocks(run); return bs ? blocksOf(bs, `w${run}/`) : null; },
    agentTail: (run) => { const r = page.app.session.flows.waits(run); return r ? [Object.defineProperty(ownApproval(`w${run}:park`, r.pendingState.park || '', r.pendingState.toolCalls), '$run', { value: r })] : []; },
    rowAttrs: (kb) => (kb.$src ? hooksOf(kb.$src, ui.isOpen, kb) : null),
    // what the kit leaves to this page: a feature module's own way with a block inside a card (web-ext.js
    // ext.block; a row of the timeline was asked before it came here), a journal line, a document the agent
    // wrote, the request of a subagent (answered on its run), and the note under a subagent's card
    other: (kb, depth) => {
      if (kb.$run) return kitPark(kb.$run, ui) || nothing;
      const b = kb.$src;
      if (!b) return null;
      const x = depth ? ui.ext?.block(b, ui, depth) : null;
      if (x) return x;
      if (b.notice) return html`${toolView(kb, c, depth, innerView)}${toldView(page.app.session, b)}`;
      if (kb.step === 'compaction') return compactionLine(b);
      if (kb.kind === 'step') return kb.step === 'render' && kb.detail && kb.detail.doc ? docStepTpl(b, ui.act || {}) : noticeView(lineOf(kb), c);
      if (kb.kind === 'agent') {
        const note = kb.ref && ui.approveNote ? ui.approveNote(kb.ref) : '';
        const files = b.link && b.link.files, given = givenWords(files);
        return html`${agentView(kb, c, depth, innerView)}${given.length ? html`<div class="agiven muted small" data-given data-tip=${givenTitle(files)}><bx-icon name="file"></bx-icon>${given.map((w) => html`<span>${w}</span>`)}</div>` : nothing}${note ? html`<div class="anote muted small" role="status"><bx-icon name="warning"></bx-icon><span>${note}</span></div>` : nothing}`;
      }
      return null;
    },
  };
  made.set(ui, c);
  return c;
}

/**
 * kitRow(b, ui, depth): a fold block drawn by the kit — a row of the
 * timeline (`.bxc-row[data-k]`), or inside another block's card.
 */
export function kitRow(b, ui, depth = 0) {
  const kb = blockOf(b);
  return depth ? innerView(kb, kitCtx(ui), depth) : rowView(kb, kitCtx(ui));
}

// ---- what a run waits on a person for ------------------------------------------------------

const parks = new WeakMap(); // a run's pendingState → its request's block (the same while the park is)

// the fold's block of a stored call id, searched in the held blocks (and under a subagent's call)
function callBlock(blocks, callId) {
  for (const b of blocks || []) {
    if (b.k === 'tool' && b.id === 'c' + callId) return b;
    if (b.kids) { const x = callBlock(b.kids, callId); if (x) return x; }
  }
  return null;
}

/**
 * kitPark(run, ui, blocks): what a run is parked on, as the kit's request
 * card — a coding agent's permission request, plan approval or question
 * (answered through app.harness, by who may: a viewer sees it without its
 * answers, an option that stops the agent asking is the owner's), the
 * engine's own approval of the calls it wants to run (Approve / Deny; a
 * capability only the conversation's owner may grant: once, or here for an
 * hour) and its question (the next message answers it). run may be a child's
 * (its card in the parent's chat answers on the child); blocks: the run's
 * held blocks, for the diff of the call a request is about. null: not one of
 * these (a sign-in is signin.js's). who: {talk, owner} when the run is not
 * the open conversation's (a card on the board: its parent's view says).
 *
 * The card keeps this page's hooks on its element: .ask — .hask for a
 * coding agent's (.hplan a plan, .hq a question), .approve for the engine's
 * own (.grant a capability) — and data-park.
 */
export function kitPark(run, ui, blocks = null, who = null) {
  const ps = run && run.status === 'waiting_input' ? run.pendingState : null;
  if (!ps) return null;
  let kb = parks.get(ps);
  if (!kb) {
    // a park nothing else answers (a kind this page does not know) still shows what the run says
    kb = parkBlock(run) || (run.result ? { k: 'park:' + (ps.park || ''), v: 0, kind: 'ask', eid: '', park: ps.park || '', callId: '', message: run.result, mode: 'text', schema: null, action: null, by: null, content: null } : null);
    if (!kb) return null;
    parks.set(ps, kb);
  }
  if (kb.kind !== 'perm' && kb.kind !== 'ask') return null;
  const app = page.app;
  const hs = ps.harness && (ps.kind === 'approval' || ps.kind === 'question') ? ps.harness : null;
  const v = app.session.current();
  let cls = 'ask', own;
  if (hs) {
    cls += ` hask${kb.plan ? ' hplan' : ''}${kb.kind === 'ask' ? ' hq' : ''}`;
    own = {
      agentName: nameOf(run.harness), rejectWord: true,
      can: who ? { answer: !!who.talk, raise: !!who.owner } : { answer: access(v).talk, raise: ownerOf(v, app.me) },
      callOf: () => { const b = hs.callId ? callBlock(blocks, hs.callId) : null; return b ? blockOf(b).rec : null; },
      permit: (b, a) => app.harness.permit(run.id, { option: a.optionId, park: b.park, ...(a.feedback ? { feedback: a.feedback } : {}) }),
      answer: (b, a) => app.harness.answer(run.id, a.action, a.content, b.park),
    };
  } else if (kb.kind === 'perm') {
    // the engine's own approval; a capability's grant is its owner's to allow (model/rules.js grantAsk)
    const grant = grantAsk(run, ui.who ? ui.who() : null);
    cls += ` approve${grant ? ' grant' : ''}`;
    if (grant) asGrant(kb, grant);
    own = {
      agentName: run.id !== app.session.sel ? 'The subagent' : 'The agent', can: { answer: true, raise: false },
      permit: (b, a) => ui.act.approve(run.id, a.verdict === 'allow', howOf(a), b.park),
    };
  } else {
    own = { agentName: 'The agent', can: { answer: access(v).talk, raise: false } };
  }
  const c = Object.create(kitCtx(ui), Object.getOwnPropertyDescriptors(own));
  return html`<div class=${cls} data-park=${kb.park || ''}>${blockView(kb, c)}</div>`;
}

// a capability's grant on the engine's approval: what it asks, whose it is to allow, once or for an hour
function asGrant(kb, grant) {
  kb.lead = grant.lead;
  kb.description = grant.note;
  kb.options = [...(grant.canAllow ? [{ optionId: 'once', name: 'Allow once', kind: 'allow_once', explicit: false }, { optionId: 'hour', name: 'Allow here for 1 hour', kind: 'allow_once', explicit: false }] : []),
    { optionId: 'deny', name: 'Deny', kind: 'reject_once', explicit: false }];
}
const howOf = (a) => (a.optionId === 'once' || a.optionId === 'hour' ? a.optionId : undefined);

/**
 * approvalTpl(calls, decide, lead, grant): the calls a run wants to run, as
 * the kit's request card, for a caller that holds the calls and takes the
 * verdict itself — decide(yes, how) with how 'once' | 'hour' for a grant
 * (model/rules.js grantAsk). The signature chat-cards.js always exported;
 * the page itself draws a run's park with kitPark.
 */
export function approvalTpl(calls, decide, lead = 'The agent wants to run', grant = null) {
  const kb = ownApproval('approve:' + (calls || []).map((c) => (c.function ? c.function.name : String(c))).join(','), '', calls);
  kb.lead = lead;
  if (grant) asGrant(kb, grant);
  const c = Object.create(kitCtx(page.app.session.ui), Object.getOwnPropertyDescriptors({
    agentName: 'The agent', can: { answer: true, raise: false }, permit: (b, a) => decide(a.verdict === 'allow', howOf(a)),
  }));
  return html`<div class="ask approve ${grant ? 'grant' : ''}">${blockView(kb, c)}</div>`;
}
